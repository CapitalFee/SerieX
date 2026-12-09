package forms

import (
	"bytes"
	"context"
	"encoding/xml"
	"errors"
	"io"
	"strconv"
	"strings"

	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/model"
	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/types"
)

// XFAField is what the XFA template of a 2025-style IRS form tells about one field. Those forms
// keep their field tooltips only there (not in /TU), and their comb boxes may be spread over the
// box width minus a paragraph margin.
type XFAField struct {
	Tooltip    string  // the toolTip, or else the speak text
	CombCells  int     // number of comb cells, 0 when not a comb
	MarginLeft float64 // left paragraph margin in points
}

// readXFATemplate returns the XFA template packet of a document, or nil when it has none.
func readXFATemplate(ctx *model.Context) ([]byte, error) {
	if ctx.Form == nil {
		return nil, nil
	}
	o, ok := ctx.Form.Find("XFA")
	if !ok {
		return nil, nil
	}
	arr, err := ctx.DereferenceArray(o)
	if err != nil {
		return nil, nil // a single XFA stream; IRS forms always use packets
	}
	for i := 0; i+1 < len(arr); i += 2 {
		name, ok := stringOf(ctx, arr[i])
		if !ok || name != "template" {
			continue
		}
		ir, ok := arr[i+1].(types.IndirectRef)
		if !ok {
			continue
		}
		sd, _, err := ctx.DereferenceStreamDict(ir)
		if err != nil || sd == nil {
			return nil, errors.New("XFA template: unreadable stream")
		}
		if err := sd.Decode(); err != nil {
			return nil, err
		}
		return sd.Content, nil
	}
	return nil, nil
}

// xfaLength converts an XFA measurement ("12pt", "0.3528mm", "0.5in") to points.
func xfaLength(s string) float64 {
	s = strings.TrimSpace(s)
	unit := 1.0
	for _, u := range []struct {
		suffix string
		pt     float64
	}{{"pt", 1}, {"mm", 72 / 25.4}, {"cm", 72 / 2.54}, {"in", 72}} {
		if strings.HasSuffix(s, u.suffix) {
			s, unit = strings.TrimSuffix(s, u.suffix), u.pt
			break
		}
	}
	v, err := strconv.ParseFloat(s, 64)
	if err != nil {
		return 0
	}
	return v * unit
}

// parseXFATemplate reads the fields of an XFA template, keyed by the full name the same field has
// in the PDF form ("topmostSubform[0].Page1[0].f1_16[0]"). Named subforms, exclusion groups and
// fields make up the name, each with its position among same-named siblings; unnamed subforms
// and areas are transparent, as in XFA's scripting object model.
func parseXFATemplate(tmpl []byte) (map[string]*XFAField, error) {
	type frame struct {
		elem     string
		path     string         // full name of this node, or of the nearest named ancestor
		counters map[string]int // same-name sibling counters of a named container
		field    *XFAField
		inAssist string // "toolTip" or "speak" while reading that text
		toolTip  string // field frames: collected texts
		speak    string
		pageSet  bool
	}
	out := map[string]*XFAField{}
	dec := xml.NewDecoder(bytes.NewReader(tmpl))
	stack := []*frame{{elem: "#root", counters: map[string]int{}}}
	scope := func() *frame { // nearest named container
		for i := len(stack) - 1; i >= 0; i-- {
			if stack[i].counters != nil {
				return stack[i]
			}
		}
		return stack[0]
	}
	var fieldFrame *frame
	for {
		tok, err := dec.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return out, err
		}
		switch t := tok.(type) {
		case xml.StartElement:
			parent := stack[len(stack)-1]
			fr := &frame{elem: t.Name.Local, path: parent.path, pageSet: parent.pageSet}
			name := ""
			for _, a := range t.Attr {
				if a.Name.Local == "name" {
					name = a.Value
				}
			}
			switch t.Name.Local {
			case "pageSet":
				fr.pageSet = true
			case "subform", "exclGroup", "field", "subformSet":
				if name != "" && fieldFrame == nil && !fr.pageSet { // master pages are not part of the names
					sc := scope()
					idx := sc.counters[name]
					sc.counters[name]++
					fr.path = name + "[" + strconv.Itoa(idx) + "]"
					if sc.path != "" {
						fr.path = sc.path + "." + fr.path
					}
					if t.Name.Local != "field" {
						fr.counters = map[string]int{}
					}
				}
				if t.Name.Local == "field" && fieldFrame == nil && !fr.pageSet {
					fr.field = &XFAField{}
					fieldFrame = fr
				}
			case "comb":
				if fieldFrame != nil {
					fieldFrame.field.CombCells = 1
					for _, a := range t.Attr {
						if a.Name.Local == "numberOfCells" {
							if n, err := strconv.Atoi(a.Value); err == nil {
								fieldFrame.field.CombCells = n
							}
						}
					}
				}
			case "para":
				if fieldFrame != nil && parent == fieldFrame { // the field's own paragraph, not its caption's
					for _, a := range t.Attr {
						if a.Name.Local == "marginLeft" {
							fieldFrame.field.MarginLeft = xfaLength(a.Value)
						}
					}
				}
			case "toolTip", "speak":
				if fieldFrame != nil && parent.elem == "assist" {
					fr.inAssist = t.Name.Local
				}
			}
			stack = append(stack, fr)
		case xml.CharData:
			top := stack[len(stack)-1]
			if top.inAssist == "" || fieldFrame == nil {
				continue
			}
			text := strings.Join(strings.Fields(string(t)), " ")
			if top.inAssist == "toolTip" {
				fieldFrame.toolTip = strings.TrimSpace(fieldFrame.toolTip + " " + text)
			} else {
				fieldFrame.speak = strings.TrimSpace(fieldFrame.speak + " " + text)
			}
		case xml.EndElement:
			top := stack[len(stack)-1]
			stack = stack[:len(stack)-1]
			if top == fieldFrame {
				top.field.Tooltip = top.toolTip
				if top.field.Tooltip == "" {
					top.field.Tooltip = top.speak
				}
				out[top.path] = top.field
				fieldFrame = nil
			}
		}
	}
	return out, nil
}

// XFAFields reads the XFA template of a form PDF. It returns nil for a form without XFA, such as
// the IRS drafts.
func XFAFields(c context.Context, pdf []byte) (map[string]*XFAField, error) {
	d, err := openDoc(c, pdf)
	if err != nil {
		return nil, err
	}
	tmpl, err := readXFATemplate(d.ctx)
	if err != nil || tmpl == nil {
		return nil, err
	}
	return parseXFATemplate(tmpl)
}

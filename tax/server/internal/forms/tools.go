package forms

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"math"
	"regexp"
	"sort"
	"strings"

	"github.com/pdfcpu/pdfcpu/pkg/api"
)

// FieldInfo describes one field of a PDF form, for building and checking field maps.
type FieldInfo struct {
	Name      string     `json:"name"`
	Type      string     `json:"type"` // text, check, button, choice or signature
	Page      int        `json:"page"` // page of the PDF file, a cover sheet counted
	Rect      [4]float64 `json:"rect"`
	MaxLen    int        `json:"maxLen,omitempty"`
	Comb      bool       `json:"comb,omitempty"`
	Multiline bool       `json:"multiline,omitempty"`
	ReadOnly  bool       `json:"readOnly,omitempty"`
	Align     int        `json:"align,omitempty"` // 0 left, 1 center, 2 right
	On        string     `json:"on,omitempty"`    // check box: the checked state
	FontSize  float64    `json:"fontSize,omitempty"`
	Tooltip   string     `json:"tooltip,omitempty"` // /TU, or the XFA template's tooltip
	// CombMargin is the left paragraph margin of an XFA comb field; the cells are spread over the
	// box width minus this margin (see the combwidth option of field maps).
	CombMargin float64 `json:"combMargin,omitempty"`
}

func fieldType(f *pdfField) string {
	switch f.typ {
	case "Tx":
		return "text"
	case "Btn":
		if f.isCheckBox() {
			return "check"
		}
		return "button"
	case "Ch":
		return "choice"
	case "Sig":
		return "signature"
	}
	return f.typ
}

// ListFields describes every field of a form PDF in page order, with tooltips from /TU or, for
// 2025-style forms, from the XFA template.
func ListFields(c context.Context, pdf []byte) ([]FieldInfo, error) {
	d, err := openDoc(c, pdf)
	if err != nil {
		return nil, err
	}
	var xfa map[string]*XFAField
	if tmpl, err := readXFATemplate(d.ctx); err == nil && tmpl != nil {
		xfa, _ = parseXFATemplate(tmpl) // a broken template only costs the tooltips
	}
	out := make([]FieldInfo, 0, len(d.fields))
	for _, f := range d.fields {
		fi := FieldInfo{Name: f.name, Type: fieldType(f), MaxLen: f.maxLen, Comb: f.isComb(), Multiline: f.multiline(),
			ReadOnly: f.readOnly(), Align: f.q, FontSize: daFontSize(f.da), Tooltip: f.tooltip}
		if len(f.widgets) > 0 {
			w := f.widgets[0]
			fi.Page = w.page
			fi.Rect = [4]float64{w.rect.LL.X, w.rect.LL.Y, w.rect.UR.X, w.rect.UR.Y}
			fi.On = w.onState
		}
		if x := xfa[f.name]; x != nil {
			if fi.Tooltip == "" {
				fi.Tooltip = x.Tooltip
			}
			if fi.Comb && x.MarginLeft > 0 {
				fi.CombMargin = x.MarginLeft
			}
		}
		out = append(out, fi)
	}
	return out, nil
}

// CheckMap compares a field map with its blank PDF and returns every problem found: a mapped
// field the PDF does not have or that differs (type, page, position, length, comb, check box
// state), a PDF field without a row, a read-only field mapped as a normal box, unreviewed keys
// and a wrong checksum.
func CheckMap(c context.Context, r *Revision, pdf []byte) ([]string, error) {
	var problems []string
	add := func(format string, a ...any) { problems = append(problems, fmt.Sprintf(format, a...)) }
	if sum := sha256.Sum256(pdf); r.SHA256 != "" && hex.EncodeToString(sum[:]) != r.SHA256 {
		add("the PDF checksum is %s, the map says %s", hex.EncodeToString(sum[:]), r.SHA256)
	}
	d, err := openDoc(c, pdf)
	if err != nil {
		return nil, err
	}
	if d.ctx.PageCount != r.PDFPages {
		add("the PDF has %d pages, the map says %d", d.ctx.PageCount, r.PDFPages)
	}
	rows := map[string]*Field{}
	for _, f := range r.Fields {
		rows[f.Name] = f
		if f.Unreviewed() {
			add("key %q is not reviewed yet (field %s)", f.Key, f.Name)
		}
		pf := d.byName[f.Name]
		if pf == nil {
			add("key %s: the PDF has no field %s", f.Key, f.Name)
			continue
		}
		want := "text"
		switch f.Kind {
		case KindCheck:
			want = "check"
		case KindButton:
			want = "button"
		}
		if got := fieldType(pf); got != want {
			add("key %s: field %s is a %s field, the map says %s", f.Key, f.Name, got, f.Kind)
		}
		if len(pf.widgets) != 1 {
			add("key %s: field %s has %d widgets; the filler expects one", f.Key, f.Name, len(pf.widgets))
			continue
		}
		w := pf.widgets[0]
		if got := w.page - r.CoverPages; got != f.Page {
			add("key %s: field %s is on form page %d, the map says %d", f.Key, f.Name, got, f.Page)
		}
		got := [4]float64{w.rect.LL.X, w.rect.LL.Y, w.rect.UR.X, w.rect.UR.Y}
		for i := range got {
			if math.Abs(got[i]-f.Rect[i]) > 0.5 {
				add("key %s: field %s is at %v, the map says %v", f.Key, f.Name, got, f.Rect)
				break
			}
		}
		if f.Kind == KindButton {
			continue
		}
		if pf.typ == "Tx" && pf.maxLen != f.MaxLen {
			add("key %s: field %s allows %d characters, the map says %d", f.Key, f.Name, pf.maxLen, f.MaxLen)
		}
		if pf.isComb() != f.Comb {
			add("key %s: field %s comb is %v, the map says %v", f.Key, f.Name, pf.isComb(), f.Comb)
		}
		if f.Kind == KindCheck && w.onState != f.On {
			add("key %s: check box %s is checked with state %q, the map says %q", f.Key, f.Name, w.onState, f.On)
		}
		if pf.readOnly() && !f.Ignored() && !f.KeepEmpty && !f.Placeholder {
			add("key %s: field %s is read-only in the PDF but mapped as a box to fill (mark it keep-empty or placeholder)", f.Key, f.Name)
		}
	}
	for _, pf := range d.fields {
		if rows[pf.name] == nil {
			add("PDF field %s (page %d) has no row in the map", pf.name, firstPage(pf))
		}
	}
	return problems, nil
}

// KeyCopy fills a form with its own line keys, for checking a field map by eye: every text box
// shows its key and every check box is checked with its key printed beside it in red. The copy is
// a final copy (fields drawn into the pages) without the IRS cover sheet.
func KeyCopy(c context.Context, r *Revision, pdf []byte) ([]byte, error) {
	d, err := openDoc(c, pdf)
	if err != nil {
		return nil, err
	}
	ovs := map[int]*overlay{}
	fr, err := d.fontRef(valueFont)
	if err != nil {
		return nil, err
	}
	for _, f := range r.Fields {
		pf := d.byName[f.Name]
		if pf == nil || f.Ignored() {
			continue
		}
		switch {
		case pf.isCheckBox():
			if err := d.setCheck(pf, true); err != nil {
				return nil, err
			}
			p := pf.widgets[0].page
			if ovs[p] == nil {
				ovs[p] = newOverlay()
			}
			ov := ovs[p]
			ov.fonts[fontResName] = fr
			enc, _ := toWinAnsi(f.Key)
			rc := pf.widgets[0].rect
			fmt.Fprintf(&ov.ops, "q BT 0.85 0 0 rg /%s 5 Tf 1 0 0 1 %s %s Tm %s Tj ET Q\n", fontResName,
				ff(round2(rc.UR.X+1)), ff(round2(rc.LL.Y+1)), hexString(enc))
		case pf.typ == "Tx":
			// The field without its length limit and comb cells, so the whole key shows.
			show := *pf
			show.maxLen, show.flags = 0, pf.flags&^flagComb
			if _, err := d.setText(&show, f.Key, layout{}); err != nil {
				return nil, err
			}
		}
	}
	d.cleanForm()
	if err := d.flatten(c, ovs); err != nil {
		return nil, err
	}
	for _, p := range sortedPages(ovs) {
		if err := d.applyOverlay(c, p, ovs[p]); err != nil {
			return nil, err
		}
	}
	ctx := d.ctx
	if r.CoverPages > 0 {
		var keep []int
		for p := r.CoverPages + 1; p <= ctx.PageCount; p++ {
			keep = append(keep, p)
		}
		if ctx, err = keepPages(c, ctx, keep); err != nil {
			return nil, err
		}
	}
	var buf bytes.Buffer
	if err := api.WriteContext(c, ctx, &buf); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// StarterReport tells how StarterMap built each row.
type StarterReport struct {
	Carried  int      // keys carried over unchanged from the older map (same field, place and tooltip)
	Review   int      // keys carried over but marked for review (moved, renamed or tooltip changed)
	New      int      // fields with only a suggested key
	Ignored  int      // push buttons, mapped as "-"
	Dropped  []string // keys of the older map whose field was not found
	Messages []string // one line per row that needs a look
}

var tooltipLine = regexp.MustCompile(`^(?i:line\s+)?(\d{1,2}[a-z]?)\b`)

// StarterMap writes a first field map for a new blank form: one row per field with the field's
// facts, keys carried over from an older revision of the same form where the field clearly
// matches, and suggested keys (starting with "?", so the catalog refuses the map until someone
// checks them) for the rest. hdr gives the header values; pages, checksum and XFA are taken from
// the PDF. old and oldPDF may be nil.
func StarterMap(c context.Context, pdf []byte, hdr Revision, old *Revision, oldPDF []byte) (*Revision, *StarterReport, error) {
	fields, err := ListFields(c, pdf)
	if err != nil {
		return nil, nil, err
	}
	d, err := openDoc(c, pdf)
	if err != nil {
		return nil, nil, err
	}
	r := hdr
	r.byKey, r.pdf, r.Fields = map[string]*Field{}, nil, nil
	sum := sha256.Sum256(pdf)
	r.SHA256 = hex.EncodeToString(sum[:])
	r.PDFPages = d.ctx.PageCount
	r.Pages = r.PDFPages - r.CoverPages
	if r.Pages < 1 {
		return nil, nil, fmt.Errorf("the PDF has %d pages, not more than the %d cover pages", r.PDFPages, r.CoverPages)
	}
	if tmpl, _ := readXFATemplate(d.ctx); tmpl != nil {
		r.XFA = true
	}
	if len(r.PrintPages) == 0 {
		for p := 1; p <= r.Pages; p++ {
			r.PrintPages = append(r.PrintPages, p)
		}
	}
	if len(r.Years) == 0 {
		r.Years = []int{r.TaxYear}
	}

	type oldField struct {
		f       *Field
		tooltip string
		used    bool
	}
	var olds []*oldField
	byName := map[string]*oldField{}
	byTip := map[string][]*oldField{}
	if old != nil {
		tips := map[string]string{}
		if oldPDF != nil {
			oldInfo, err := ListFields(c, oldPDF)
			if err != nil {
				return nil, nil, fmt.Errorf("older form: %w", err)
			}
			for _, fi := range oldInfo {
				tips[fi.Name] = normTip(fi.Tooltip)
			}
		}
		for _, f := range old.Fields {
			of := &oldField{f: f, tooltip: tips[f.Name]}
			olds = append(olds, of)
			byName[f.Name] = of
			if of.tooltip != "" {
				byTip[of.tooltip] = append(byTip[of.tooltip], of)
			}
		}
	}

	rep := &StarterReport{}
	for _, fi := range fields {
		f := &Field{Name: fi.Name, Page: fi.Page - r.CoverPages, Rect: fi.Rect, MaxLen: fi.MaxLen, Comb: fi.Comb, Label: fi.Tooltip}
		if f.Page < 1 {
			rep.Messages = append(rep.Messages, fmt.Sprintf("%s is on the cover sheet; left out", fi.Name))
			continue
		}
		switch {
		case fi.Type == "check":
			f.Kind, f.On = KindCheck, fi.On
		case fi.Type == "button":
			f.Kind, f.Key, f.Label = KindButton, IgnoredKey, "push button"
			rep.Ignored++
			r.Fields = append(r.Fields, f)
			continue
		case fi.Type != "text":
			f.Kind = KindText
			rep.Messages = append(rep.Messages, fmt.Sprintf("%s is a %s field, which the filler does not support", fi.Name, fi.Type))
		case strings.Contains(strings.ToLower(fi.Tooltip), "social security"):
			f.Kind = KindSSN
		case fi.Comb:
			f.Kind = KindDigits
		case fi.Align == 2:
			f.Kind = KindAmount
		default:
			f.Kind = KindText
		}
		if fi.CombMargin > 0 {
			f.CombWidth = round2(fi.Rect[2] - fi.Rect[0] - fi.CombMargin)
		}
		tip := normTip(fi.Tooltip)
		var match *oldField
		why := ""
		if of := byName[fi.Name]; of != nil && !of.used && sameKind(of.f, f) {
			match = of
			switch {
			case !near(of.f.Rect, f.Rect, 2):
				why = "moved"
			case of.tooltip != tip:
				why = "tooltip changed"
			}
		} else if tip != "" && len(byTip[tip]) == 1 && !byTip[tip][0].used && sameKind(byTip[tip][0].f, f) {
			match, why = byTip[tip][0], "renamed from "+byTip[tip][0].f.Name
		}
		switch {
		case match != nil:
			match.used = true
			of := match.f
			f.Key, f.Label, f.Note = of.Key, of.Label, of.Note
			f.Minus, f.PrintedParens, f.KeepEmpty, f.Placeholder = of.Minus, of.PrintedParens, of.KeepEmpty, of.Placeholder
			if f.Kind != KindCheck && of.Kind != KindButton {
				f.Kind = of.Kind
			}
			if why == "" || of.Ignored() {
				rep.Carried++
			} else {
				f.Key = "?" + strings.TrimPrefix(of.Key, "?")
				rep.Review++
				rep.Messages = append(rep.Messages, fmt.Sprintf("%s: key %s carried over, %s; check it", fi.Name, of.Key, why))
			}
		default:
			guess := shortFieldName(fi.Name)
			if m := tooltipLine.FindStringSubmatch(fi.Tooltip); m != nil {
				guess = m[1]
			}
			f.Key = "?" + guess
			rep.New++
		}
		r.Fields = append(r.Fields, f)
	}
	for _, of := range olds {
		if !of.used && !of.f.Ignored() {
			rep.Dropped = append(rep.Dropped, of.f.Key)
		}
	}
	sort.Strings(rep.Dropped)
	return &r, rep, nil
}

func sameKind(a, b *Field) bool {
	return (a.Kind == KindCheck) == (b.Kind == KindCheck) && a.Kind != KindButton
}

func near(a, b [4]float64, tol float64) bool {
	for i := range a {
		if math.Abs(a[i]-b[i]) > tol {
			return false
		}
	}
	return true
}

// normTip normalizes a tooltip for comparison.
func normTip(s string) string { return strings.ToLower(strings.Join(strings.Fields(s), " ")) }

// shortFieldName returns the last part of a full field name without its index: "f1_16".
func shortFieldName(name string) string {
	if i := strings.LastIndexByte(name, '.'); i >= 0 {
		name = name[i+1:]
	}
	if i := strings.IndexByte(name, '['); i >= 0 {
		name = name[:i]
	}
	return name
}

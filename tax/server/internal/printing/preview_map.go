package printing

import (
	"bytes"
	"context"
	"fmt"
	"sort"
	"strconv"
	"strings"

	pdfapi "github.com/pdfcpu/pdfcpu/pkg/api"
	pdfmodel "github.com/pdfcpu/pdfcpu/pkg/pdfcpu/model"

	"seriextax/internal/engine"
	"seriextax/internal/forms"
	"seriextax/internal/store"
)

// PreviewMap locates the return's amounts on the very same pages Preview makes.
// Identity numbers are never included, even if a caller accidentally sends them.
// Page sizes come from the generated PDF; box positions come from the embedded,
// reviewed field maps of that year's forms. Own pages remain in the page list
// with no highlights, so page numbers never drift when a cover or statement is
// inserted. Nothing is written to the household or its saved-copy log.
func (p *Printer) PreviewMap(ctx context.Context, h *store.Household, year int, req engine.SaveRequest) (*engine.PreviewMap, error) {
	if req.Copy == "" || req.Copy == CopyFinal {
		req.Copy = CopyDraft
	}
	req.Identity = nil
	j, err := p.saveJob(ctx, h, year, req)
	if err != nil {
		return nil, err
	}
	var n *numbers
	if req.Copy == CopyDraft {
		n = j.draftNumbers()
	}
	f, err := j.build(req.File, req.Copy, n, req.Vouchers)
	if err != nil {
		return nil, err
	}
	conf := pdfmodel.NewStatelessConfiguration()
	conf.Offline = true
	conf.ValidationMode = pdfmodel.ValidationRelaxed
	dims, err := pdfapi.PageDims(ctx, bytes.NewReader(f.PDF), conf)
	if err != nil {
		return nil, pdfError(err)
	}
	m := &engine.PreviewMap{Pages: make([]engine.PreviewPage, len(dims))}
	for i, d := range dims {
		m.Pages[i] = engine.PreviewPage{Page: i + 1, Width: d.Width, Height: d.Height, Boxes: []engine.PreviewBox{}}
	}
	at := 0
	switch req.File {
	case FileIRS, FileYours:
		if req.File == FileYours {
			opt, note := j.marks(req.Copy, req.File)
			docs, e := j.yoursDocs(req.Copy, n, opt, note)
			if e != nil {
				return nil, e
			}
			at = docs[0].pages // Read me first can itself run to several pages.
		}
		for _, part := range j.formParts(n) {
			if part.standIn != nil {
				doc, e := j.standInDoc(part.standIn, part.why, j.pageOptions(req.Copy, "", ""))
				if e != nil {
					return nil, e
				}
				at += doc.Pages
				continue
			}
			for _, in := range orderedPreviewInstances(part.ins) {
				rev, e := forms.Lookup(year, in.Form)
				if e != nil {
					return nil, e
				}
				at = j.previewInstance(m, at, in, rev)
			}
		}
	case FileExtension:
		form, e := j.extension()
		if e != nil {
			return nil, e
		}
		rev, e := forms.Lookup(year, form.ID)
		if e != nil {
			return nil, e
		}
		j.previewInstance(m, 0, j.instance(form, n), rev)
	case FilePayments:
		pm, e := j.payments(n, req.Vouchers)
		if e != nil {
			return nil, e
		}
		for _, in := range orderedPreviewInstances(pm.thisYear) {
			rev, e := forms.Lookup(year, in.Form)
			if e != nil {
				return nil, e
			}
			at = j.previewInstance(m, at, in, rev)
		}
		if pm.next != nil {
			j.previewInstance(m, at, *pm.next, pm.nextRev)
		}
	}
	return m, nil
}

// Match the assembler's stable form/copy ordering, without changing its input.
func orderedPreviewInstances(ins []forms.Instance) []forms.Instance {
	order := map[string]int{}
	for i, info := range forms.Known() {
		order[info.ID] = i
	}
	out := append([]forms.Instance(nil), ins...)
	sort.SliceStable(out, func(i, k int) bool {
		if a, b := order[out[i].Form], order[out[k].Form]; a != b {
			return a < b
		}
		return out[i].Copy < out[k].Copy
	})
	return out
}

// previewInstance advances through the selected pages and records only amount
// boxes. Names, account numbers, Social Security numbers, and PINs are excluded.
func (j *job) previewInstance(m *engine.PreviewMap, at int, in forms.Instance, rev *forms.Revision) int {
	lines := map[string]engine.Line{}
	owner := ""
	for _, view := range j.run.Result.Forms {
		if view.ID == in.Form && view.Copy == in.Copy && (view.Owner == "" && in.Owner == "" || in.Owner == upperFirst(j.hh.first(view.Owner))) {
			owner = view.Owner
			for _, line := range view.Lines {
				lines[line.Key] = line
			}
			break
		}
	}
	for _, pageNr := range pagesFor(in, rev) {
		if at >= len(m.Pages) {
			return at // A missing map can never point into the next PDF page.
		}
		page := &m.Pages[at]
		page.Form, page.Copy, page.Owner = in.Form, in.Copy, owner
		for _, field := range rev.Fields {
			if field.Page != pageNr || field.Ignored() || field.KeepEmpty || field.Placeholder || (field.Kind != forms.KindAmount && field.Kind != forms.KindDigits) {
				continue
			}
			value, filled := in.Lines[field.Key]
			if !filled {
				continue
			}
			line, found := lines[field.Key]
			ref, family := line.Ref, line.Family
			if !found {
				ref, family = previewLineRef(in, owner, field.Key), "other"
				if in.Form == "f1040es" || in.Form == "f1040v" {
					family = "paid"
				}
			}
			text := previewAmount(value, field)
			r := field.Rect
			if r[2] <= r[0] || r[3] <= r[1] {
				continue
			}
			page.Boxes = append(page.Boxes, engine.PreviewBox{Ref: ref, X: r[0], Y: page.Height - r[3], W: r[2] - r[0], H: r[3] - r[1], Family: family, Text: text})
		}
		at++
	}
	return at
}

func previewLineRef(in forms.Instance, owner, key string) string {
	ref := in.Form
	if in.Copy > 0 {
		ref += fmt.Sprintf("#%d", in.Copy)
	}
	if owner != "" {
		ref += "@" + owner
	}
	return ref + ":" + key
}

// Display formatting only, following the field's printed parentheses and sign.
func previewAmount(value int64, f *forms.Field) string {
	s := strconv.FormatInt(value, 10)
	if f.Kind == forms.KindDigits {
		return s
	}
	negative := strings.HasPrefix(s, "-")
	s = strings.TrimPrefix(s, "-")
	for i := len(s) - 3; i > 0; i -= 3 {
		s = s[:i] + "," + s[i:]
	}
	if negative && !f.PrintedParens {
		if f.Minus {
			return "-" + s
		}
		return "(" + s + ")"
	}
	return s
}

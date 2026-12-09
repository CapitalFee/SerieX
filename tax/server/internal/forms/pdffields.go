package forms

import (
	"context"
	"fmt"
	"math"
	"sort"

	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/model"
	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/types"
)

// Field flags (PDF 32000-1:2008, 12.7.3.1 and 12.7.4).
const (
	flagReadOnly    = 1 << 0
	flagMultiline   = 1 << 12
	flagPassword    = 1 << 13
	flagPushButton  = 1 << 16
	flagFileSelect  = 1 << 20
	flagComb        = 1 << 24
	annotHidden     = 1 << 1 // annotation flags: Hidden
	annotNoView     = 1 << 5 // NoView
	maxFieldDepth   = 32
	widgetAnnotName = "Widget"
)

// pdfField is one terminal form field of a PDF with its widgets.
type pdfField struct {
	name    string // fully qualified, e.g. topmostSubform[0].Page1[0].f1_16[0]
	typ     string // Tx, Btn, Ch or Sig
	flags   int    // /Ff
	maxLen  int    // /MaxLen
	q       int    // 0 left, 1 center, 2 right
	da      string // default appearance
	tooltip string // /TU
	dict    types.Dict
	widgets []*widget
}

// widget is one widget annotation of a field.
type widget struct {
	dict    types.Dict
	rect    types.Rectangle
	page    int    // 1-based page of the PDF, 0 when on no page
	onState string // check box: the appearance state that means checked
	hidden  bool
}

func (f *pdfField) isCheckBox() bool { return f.typ == "Btn" && f.flags&flagPushButton == 0 }

func (f *pdfField) isComb() bool {
	return f.typ == "Tx" && f.flags&flagComb != 0 && f.maxLen > 0 &&
		f.flags&(flagMultiline|flagPassword|flagFileSelect) == 0
}

func (f *pdfField) multiline() bool { return f.typ == "Tx" && f.flags&flagMultiline != 0 }

func (f *pdfField) readOnly() bool { return f.flags&flagReadOnly != 0 }

type inherited struct {
	ft     string
	ff     int
	da     string
	q      int
	maxLen int
}

func numberOf(ctx *model.Context, o types.Object) (float64, error) {
	o, err := ctx.Dereference(o)
	if err != nil {
		return 0, err
	}
	switch v := o.(type) {
	case types.Integer:
		return float64(v.Value()), nil
	case types.Float:
		return v.Value(), nil
	}
	return 0, fmt.Errorf("expected a number, got %T", o)
}

func stringOf(ctx *model.Context, o types.Object) (string, bool) {
	o, err := ctx.Dereference(o)
	if err != nil || o == nil {
		return "", false
	}
	s, err := types.StringOrHexLiteral(o)
	if err != nil || s == nil {
		return "", false
	}
	return *s, true
}

func nameOf(ctx *model.Context, o types.Object) (string, bool) {
	o, err := ctx.Dereference(o)
	if err != nil || o == nil {
		return "", false
	}
	n, ok := o.(types.Name)
	if !ok {
		return "", false
	}
	return n.Value(), true
}

func intOf(ctx *model.Context, o types.Object) (int, bool) {
	f, err := numberOf(ctx, o)
	if err != nil {
		return 0, false
	}
	return int(f), true
}

func rectOf(ctx *model.Context, o types.Object) (types.Rectangle, error) {
	o, err := ctx.Dereference(o)
	if err != nil {
		return types.Rectangle{}, err
	}
	a, ok := o.(types.Array)
	if !ok || len(a) != 4 {
		return types.Rectangle{}, fmt.Errorf("bad Rect %v", o)
	}
	var v [4]float64
	for i := range a {
		if v[i], err = numberOf(ctx, a[i]); err != nil {
			return types.Rectangle{}, err
		}
	}
	return *types.NewRectangle(math.Min(v[0], v[2]), math.Min(v[1], v[3]), math.Max(v[0], v[2]), math.Max(v[1], v[3])), nil
}

// widgetPages maps widget object numbers to 1-based page numbers.
func widgetPages(c context.Context, ctx *model.Context) (map[int]int, error) {
	m := map[int]int{}
	for p := 1; p <= ctx.PageCount; p++ {
		d, _, _, err := ctx.PageDict(c, p, false)
		if err != nil {
			return nil, fmt.Errorf("page %d: %w", p, err)
		}
		o, found := d.Find("Annots")
		if !found {
			continue
		}
		a, err := ctx.DereferenceArray(o)
		if err != nil {
			return nil, fmt.Errorf("page %d annotations: %w", p, err)
		}
		for _, e := range a {
			if ir, ok := e.(types.IndirectRef); ok {
				m[ir.ObjectNumber.Value()] = p
			}
		}
	}
	return m, nil
}

// readFields returns the terminal fields of the document's form, in page order.
func readFields(c context.Context, ctx *model.Context) ([]*pdfField, error) {
	form := ctx.Form
	if form == nil {
		return nil, nil
	}
	pages, err := widgetPages(c, ctx)
	if err != nil {
		return nil, err
	}
	top := inherited{}
	if s, ok := stringOf(ctx, form["DA"]); ok {
		top.da = s
	}
	if q, ok := intOf(ctx, form["Q"]); ok {
		top.q = q
	}
	o, found := form.Find("Fields")
	if !found {
		return nil, nil
	}
	arr, err := ctx.DereferenceArray(o)
	if err != nil {
		return nil, fmt.Errorf("form fields: %w", err)
	}
	var out []*pdfField
	seen := map[int]bool{}
	for _, e := range arr {
		ir, ok := e.(types.IndirectRef)
		if !ok {
			continue
		}
		if err := walkField(ctx, ir, "", top, pages, seen, &out, 0); err != nil {
			return nil, err
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return firstPage(out[i]) < firstPage(out[j]) })
	return out, nil
}

func firstPage(f *pdfField) int {
	p := math.MaxInt
	for _, w := range f.widgets {
		if w.page > 0 && w.page < p {
			p = w.page
		}
	}
	return p
}

func walkField(ctx *model.Context, ir types.IndirectRef, parent string, inh inherited, pages map[int]int, seen map[int]bool, out *[]*pdfField, depth int) error {
	if depth > maxFieldDepth {
		return fmt.Errorf("field tree too deep at object %d", ir.ObjectNumber.Value())
	}
	objNr := ir.ObjectNumber.Value()
	if seen[objNr] {
		return nil
	}
	seen[objNr] = true
	d, err := ctx.DereferenceDict(ir)
	if err != nil {
		return fmt.Errorf("field object %d: %w", objNr, err)
	}
	if d == nil {
		return nil
	}
	name := parent
	if t, ok := stringOf(ctx, d["T"]); ok {
		if name != "" {
			name += "."
		}
		name += t
	}
	if s, ok := nameOf(ctx, d["FT"]); ok {
		inh.ft = s
	}
	if v, ok := intOf(ctx, d["Ff"]); ok {
		inh.ff = v
	}
	if s, ok := stringOf(ctx, d["DA"]); ok {
		inh.da = s
	}
	if v, ok := intOf(ctx, d["Q"]); ok {
		inh.q = v
	}
	if v, ok := intOf(ctx, d["MaxLen"]); ok {
		inh.maxLen = v
	}

	var kidRefs []types.IndirectRef
	if o, found := d.Find("Kids"); found {
		kids, err := ctx.DereferenceArray(o)
		if err != nil {
			return fmt.Errorf("field %s kids: %w", name, err)
		}
		for _, k := range kids {
			if kr, ok := k.(types.IndirectRef); ok {
				kidRefs = append(kidRefs, kr)
			}
		}
	}
	var widgetRefs []types.IndirectRef
	for _, kr := range kidRefs {
		kd, err := ctx.DereferenceDict(kr)
		if err != nil {
			return fmt.Errorf("field %s kid %d: %w", name, kr.ObjectNumber.Value(), err)
		}
		if _, isField := kd.Find("T"); isField {
			if err := walkField(ctx, kr, name, inh, pages, seen, out, depth+1); err != nil {
				return err
			}
			continue
		}
		widgetRefs = append(widgetRefs, kr)
	}
	if len(kidRefs) > 0 && len(widgetRefs) == 0 {
		return nil // not a terminal field
	}
	if len(kidRefs) == 0 {
		if st, _ := nameOf(ctx, d["Subtype"]); st != widgetAnnotName {
			if _, hasRect := d.Find("Rect"); !hasRect {
				return nil
			}
		}
		widgetRefs = []types.IndirectRef{ir} // field and widget share one dictionary
	}
	f := &pdfField{name: name, typ: inh.ft, flags: inh.ff, maxLen: inh.maxLen, q: inh.q, da: inh.da, dict: d}
	if s, ok := stringOf(ctx, d["TU"]); ok {
		f.tooltip = s
	}
	for _, wr := range widgetRefs {
		wd, err := ctx.DereferenceDict(wr)
		if err != nil {
			return fmt.Errorf("field %s widget: %w", name, err)
		}
		w := &widget{dict: wd, page: pages[wr.ObjectNumber.Value()]}
		if w.rect, err = rectOf(ctx, wd["Rect"]); err != nil {
			return fmt.Errorf("field %s widget rectangle: %w", name, err)
		}
		if fl, ok := intOf(ctx, wd["F"]); ok && fl&(annotHidden|annotNoView) != 0 {
			w.hidden = true
		}
		if f.typ == "Btn" {
			w.onState = onState(ctx, wd)
		}
		if f.tooltip == "" {
			if s, ok := stringOf(ctx, wd["TU"]); ok {
				f.tooltip = s
			}
		}
		f.widgets = append(f.widgets, w)
	}
	*out = append(*out, f)
	return nil
}

// onState returns the name of the widget's "on" appearance state.
func onState(ctx *model.Context, wd types.Dict) string {
	o, found := wd.Find("AP")
	if !found {
		return ""
	}
	ap, err := ctx.DereferenceDict(o)
	if err != nil || ap == nil {
		return ""
	}
	for _, key := range []string{"N", "D"} {
		o, found := ap.Find(key)
		if !found {
			continue
		}
		o, err := ctx.Dereference(o)
		if err != nil {
			continue
		}
		n, ok := o.(types.Dict)
		if !ok {
			continue
		}
		var states []string
		for k := range n {
			if k != "Off" {
				states = append(states, k)
			}
		}
		sort.Strings(states)
		if len(states) > 0 {
			return states[0]
		}
	}
	return ""
}

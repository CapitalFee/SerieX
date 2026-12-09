package forms

import (
	"bytes"
	"context"
	"fmt"
	"math"
	"sort"

	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/types"
)

// overlay collects drawing operations for one page and the resources they need.
type overlay struct {
	ops      bytes.Buffer
	xobjects map[string]types.Object
	fonts    map[string]types.Object
	gstates  map[string]types.Object
}

func newOverlay() *overlay {
	return &overlay{xobjects: map[string]types.Object{}, fonts: map[string]types.Object{}, gstates: map[string]types.Object{}}
}

// pageResources returns the page's own resource dictionary, copying inherited resources into the
// page if needed.
func (d *doc) pageResources(c context.Context, pageNr int) (types.Dict, error) {
	pd, _, inh, err := d.ctx.PageDict(c, pageNr, false)
	if err != nil {
		return nil, err
	}
	if o, found := pd.Find("Resources"); found && o != nil {
		res, err := d.ctx.DereferenceDict(o)
		if err != nil {
			return nil, err
		}
		if res != nil {
			return res, nil
		}
	}
	res := types.Dict{}
	if inh != nil && inh.Resources != nil {
		res = inh.Resources.Clone().(types.Dict)
	}
	pd["Resources"] = res
	return res, nil
}

// applyOverlay paints the overlay on top of the page. The existing content is wrapped in q ... Q
// so its graphics state cannot leak into the overlay.
func (d *doc) applyOverlay(c context.Context, pageNr int, ov *overlay) error {
	if ov.ops.Len() == 0 {
		return nil
	}
	pd, _, _, err := d.ctx.PageDict(c, pageNr, false)
	if err != nil {
		return err
	}
	res, err := d.pageResources(c, pageNr)
	if err != nil {
		return err
	}
	for key, m := range map[string]map[string]types.Object{"XObject": ov.xobjects, "Font": ov.fonts, "ExtGState": ov.gstates} {
		if len(m) == 0 {
			continue
		}
		sub, err := d.subDict(res, key)
		if err != nil {
			return err
		}
		for k, v := range m {
			sub[k] = v
		}
	}
	qRef, err := d.newStream([]byte("q\n"), nil)
	if err != nil {
		return err
	}
	ovRef, err := d.newStream(append([]byte("Q\n"), ov.ops.Bytes()...), nil)
	if err != nil {
		return err
	}
	contents := types.Array{qRef}
	if o, found := pd.Find("Contents"); found && o != nil {
		switch v := o.(type) {
		case types.IndirectRef:
			obj, err := d.ctx.Dereference(v)
			if err != nil {
				return err
			}
			if arr, ok := obj.(types.Array); ok {
				contents = append(contents, arr...)
			} else {
				contents = append(contents, v)
			}
		case types.Array:
			contents = append(contents, v...)
		default:
			return fmt.Errorf("page %d: unexpected page content %T", pageNr, o)
		}
	}
	pd["Contents"] = append(contents, ovRef)
	return nil
}

// appearanceOf returns the normal appearance stream of a widget in its current state.
func (d *doc) appearanceOf(wd types.Dict) (*types.IndirectRef, *types.StreamDict, error) {
	o, found := wd.Find("AP")
	if !found {
		return nil, nil, nil
	}
	ap, err := d.ctx.DereferenceDict(o)
	if err != nil || ap == nil {
		return nil, nil, err
	}
	n, found := ap.Find("N")
	if !found {
		return nil, nil, nil
	}
	obj, err := d.ctx.Dereference(n)
	if err != nil {
		return nil, nil, err
	}
	if states, ok := obj.(types.Dict); ok {
		as, _ := nameOf(d.ctx, wd["AS"])
		if as == "" {
			return nil, nil, nil
		}
		if n, found = states.Find(as); !found {
			return nil, nil, nil
		}
	}
	switch v := n.(type) {
	case types.IndirectRef:
		sd, _, err := d.ctx.DereferenceStreamDict(v)
		if err != nil || sd == nil {
			return nil, nil, err
		}
		return &v, sd, nil
	case types.StreamDict:
		ir, err := d.ctx.IndRefForNewObject(v)
		if err != nil {
			return nil, nil, err
		}
		return ir, &v, nil
	}
	return nil, nil, nil
}

// placeForm returns the cm operands that map an appearance stream's bounding box (after its own
// /Matrix) onto the annotation rectangle (PDF 32000-1:2008, 12.5.5).
func (d *doc) placeForm(sd *types.StreamDict, r types.Rectangle) ([6]float64, bool) {
	bb, ok := d.numbers(sd.Dict["BBox"], 4)
	if !ok {
		return [6]float64{}, false
	}
	m := []float64{1, 0, 0, 1, 0, 0}
	if mm, ok := d.numbers(sd.Dict["Matrix"], 6); ok {
		m = mm
	}
	var xs, ys []float64
	for _, p := range [][2]float64{{bb[0], bb[1]}, {bb[2], bb[1]}, {bb[0], bb[3]}, {bb[2], bb[3]}} {
		xs = append(xs, m[0]*p[0]+m[2]*p[1]+m[4])
		ys = append(ys, m[1]*p[0]+m[3]*p[1]+m[5])
	}
	sort.Float64s(xs)
	sort.Float64s(ys)
	bw, bh := xs[3]-xs[0], ys[3]-ys[0]
	if bw <= 0 || bh <= 0 || math.IsNaN(bw) || math.IsNaN(bh) {
		return [6]float64{}, false
	}
	sx, sy := r.Width()/bw, r.Height()/bh
	return [6]float64{sx, 0, 0, sy, r.LL.X - xs[0]*sx, r.LL.Y - ys[0]*sy}, true
}

// flatten paints every visible widget appearance into its page, then removes the widget
// annotations and the form, so nothing is left to edit and every viewer shows the same thing.
// Empty bordered boxes keep their printed look because their original appearance is painted too.
func (d *doc) flatten(c context.Context, ovs map[int]*overlay) error {
	for p := 1; p <= d.ctx.PageCount; p++ {
		pd, _, _, err := d.ctx.PageDict(c, p, false)
		if err != nil {
			return err
		}
		o, found := pd.Find("Annots")
		if !found {
			continue
		}
		annots, err := d.ctx.DereferenceArray(o)
		if err != nil {
			return fmt.Errorf("page %d annotations: %w", p, err)
		}
		ov := ovs[p]
		if ov == nil {
			ov = newOverlay()
			ovs[p] = ov
		}
		var keep types.Array
		n := 0
		for _, a := range annots {
			ad, err := d.ctx.DereferenceDict(a)
			if err != nil || ad == nil {
				continue
			}
			if st, _ := nameOf(d.ctx, ad["Subtype"]); st != widgetAnnotName {
				keep = append(keep, a)
				continue
			}
			if fl, ok := intOf(d.ctx, ad["F"]); ok && fl&(annotHidden|annotNoView) != 0 {
				continue
			}
			r, err := rectOf(d.ctx, ad["Rect"])
			if err != nil || r.Width() <= 0 || r.Height() <= 0 {
				continue
			}
			ir, sd, err := d.appearanceOf(ad)
			if err != nil {
				return fmt.Errorf("page %d widget appearance: %w", p, err)
			}
			if ir == nil {
				continue
			}
			cm, ok := d.placeForm(sd, r)
			if !ok {
				continue
			}
			n++
			name := fmt.Sprintf("SxP%dW%d", p, n)
			ov.xobjects[name] = *ir
			fmt.Fprintf(&ov.ops, "q %s %s %s %s %s %s cm /%s Do Q\n",
				ff(round4(cm[0])), ff(round4(cm[1])), ff(round4(cm[2])), ff(round4(cm[3])), ff(round4(cm[4])), ff(round4(cm[5])), name)
		}
		if len(keep) == 0 {
			pd.Delete("Annots")
		} else {
			pd["Annots"] = keep
		}
	}
	d.ctx.RootDict.Delete("AcroForm")
	d.ctx.Form = nil
	return nil
}

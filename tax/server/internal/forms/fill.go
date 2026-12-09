package forms

import (
	"bytes"
	"context"
	"fmt"
	"unicode/utf16"

	"github.com/pdfcpu/pdfcpu/pkg/api"
	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/model"
	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/types"
)

func init() {
	// pdfcpu would otherwise create a configuration folder (and font cache) under the user's
	// configuration directory the first time any code asks for its default configuration.
	model.ConfigPath = "disable"
}

// pdfConf returns a pdfcpu configuration that never touches files on disk or the network.
func pdfConf() *model.Configuration {
	conf := model.NewStatelessConfiguration()
	conf.Offline = true
	conf.ValidationMode = model.ValidationRelaxed
	return conf
}

// fontResName is the resource name the value appearances, the rewritten /DA strings and the form's
// default resources use for the value font.
const fontResName = "SxHelv"

// doc is one PDF form being filled.
type doc struct {
	ctx    *model.Context
	fields []*pdfField
	byName map[string]*pdfField
	fonts  map[string]types.IndirectRef // standard font dictionaries added, by base font name
}

func openDoc(c context.Context, pdf []byte) (*doc, error) {
	ctx, err := api.ReadAndValidate(c, bytes.NewReader(pdf), pdfConf())
	if err != nil {
		return nil, fmt.Errorf("read form: %w", err)
	}
	fields, err := readFields(c, ctx)
	if err != nil {
		return nil, fmt.Errorf("form fields: %w", err)
	}
	d := &doc{ctx: ctx, fields: fields, byName: make(map[string]*pdfField, len(fields)), fonts: map[string]types.IndirectRef{}}
	for _, f := range fields {
		d.byName[f.name] = f
	}
	return d, nil
}

// fontRef returns a reference to a standard Type1 font dictionary with WinAnsiEncoding.
func (d *doc) fontRef(base string) (types.IndirectRef, error) {
	if ir, ok := d.fonts[base]; ok {
		return ir, nil
	}
	ir, err := d.ctx.IndRefForNewObject(types.Dict{
		"Type":     types.Name("Font"),
		"Subtype":  types.Name("Type1"),
		"BaseFont": types.Name(base),
		"Encoding": types.Name("WinAnsiEncoding"),
	})
	if err != nil {
		return types.IndirectRef{}, err
	}
	d.fonts[base] = *ir
	return *ir, nil
}

// newStream adds a compressed stream object and returns its reference.
func (d *doc) newStream(content []byte, dict types.Dict) (types.IndirectRef, error) {
	sd, err := d.ctx.NewStreamDictForBuf(content)
	if err != nil {
		return types.IndirectRef{}, err
	}
	for k, v := range dict {
		sd.Insert(k, v)
	}
	if err := sd.Encode(); err != nil {
		return types.IndirectRef{}, err
	}
	ir, err := d.ctx.IndRefForNewObject(*sd)
	if err != nil {
		return types.IndirectRef{}, err
	}
	return *ir, nil
}

// subDict returns res[key] as a dictionary that is safe to add entries to, creating it if needed.
func (d *doc) subDict(res types.Dict, key string) (types.Dict, error) {
	o, found := res.Find(key)
	if !found || o == nil {
		sub := types.Dict{}
		res[key] = sub
		return sub, nil
	}
	sub, err := d.ctx.DereferenceDict(o)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", key, err)
	}
	if sub == nil {
		sub = types.Dict{}
		res[key] = sub
	}
	return sub, nil
}

// pdfTextString encodes s as a PDF text string: printable ASCII as is, anything else as UTF-16BE.
func pdfTextString(s string) types.HexLiteral {
	ascii := true
	for _, r := range s {
		if r < 0x20 && r != '\n' && r != '\r' && r != '\t' || r > 0x7E {
			ascii = false
			break
		}
	}
	if ascii {
		return types.NewHexLiteral([]byte(s))
	}
	u := utf16.Encode([]rune(s))
	b := make([]byte, 2, 2+2*len(u))
	b[0], b[1] = 0xFE, 0xFF
	for _, v := range u {
		b = append(b, byte(v>>8), byte(v))
	}
	return types.NewHexLiteral(b)
}

func (d *doc) numbers(o types.Object, n int) ([]float64, bool) {
	o, err := d.ctx.Dereference(o)
	if err != nil {
		return nil, false
	}
	a, ok := o.(types.Array)
	if !ok || len(a) != n {
		return nil, false
	}
	out := make([]float64, n)
	for i := range a {
		v, err := numberOf(d.ctx, a[i])
		if err != nil {
			return nil, false
		}
		out[i] = v
	}
	return out, true
}

func (d *doc) colorArray(o types.Object) ([]float64, bool) {
	if o == nil {
		return nil, false
	}
	o, err := d.ctx.Dereference(o)
	if err != nil {
		return nil, false
	}
	a, ok := o.(types.Array)
	if !ok || len(a) == 0 {
		return nil, false // an empty array means transparent
	}
	v := make([]float64, len(a))
	for i := range a {
		if v[i], err = numberOf(d.ctx, a[i]); err != nil {
			return nil, false
		}
	}
	return v, true
}

// widgetDecor reads the border and background a viewer would draw for a widget.
func (d *doc) widgetDecor(wd types.Dict) decor {
	dc := decor{width: 1, style: "S"}
	if o, ok := wd.Find("MK"); ok {
		if mk, err := d.ctx.DereferenceDict(o); err == nil && mk != nil {
			if v, ok := d.colorArray(mk["BG"]); ok {
				dc.bg = colorOp(v)
			}
			if v, ok := d.colorArray(mk["BC"]); ok {
				dc.bc = colorOp(v)
			}
		}
	}
	if o, ok := wd.Find("BS"); ok {
		if bs, err := d.ctx.DereferenceDict(o); err == nil && bs != nil {
			if w, err := numberOf(d.ctx, bs["W"]); err == nil {
				dc.width = w
			}
			if st, ok := nameOf(d.ctx, bs["S"]); ok {
				dc.style = st
			}
			if o, ok := bs.Find("D"); ok {
				if a, err := d.ctx.DereferenceArray(o); err == nil {
					for _, e := range a {
						if v, err := numberOf(d.ctx, e); err == nil {
							dc.dash = append(dc.dash, v)
						}
					}
				}
			}
		}
	} else if v, ok := d.numbers(wd["Border"], 3); ok {
		dc.width = v[2]
	}
	return dc
}

// ensureDRFont registers the value font in the form's default resources, so a viewer that redraws
// a field from its /DA (macOS Preview does) finds the same font.
func (d *doc) ensureDRFont(fr types.IndirectRef) error {
	if d.ctx.Form == nil {
		return nil
	}
	dr, err := d.subDict(d.ctx.Form, "DR")
	if err != nil {
		return err
	}
	fonts, err := d.subDict(dr, "Font")
	if err != nil {
		return err
	}
	fonts[fontResName] = fr
	return nil
}

// setText stores value in a text field and gives each widget a new appearance stream.
func (d *doc) setText(f *pdfField, value string, lay layout) (textLayout, error) {
	if f.typ != "Tx" {
		return textLayout{}, fmt.Errorf("field %s is not a text field", f.name)
	}
	f.dict["V"] = pdfTextString(value)
	fr, err := d.fontRef(valueFont)
	if err != nil {
		return textLayout{}, err
	}
	if err := d.ensureDRFont(fr); err != nil {
		return textLayout{}, err
	}
	var res textLayout
	for _, w := range f.widgets {
		wd, ht := w.rect.Width(), w.rect.Height()
		lt := layoutText(f, value, wd, ht, fontResName, lay, d.widgetDecor(w.dict))
		res.size = lt.size
		res.shrunk = res.shrunk || lt.shrunk
		res.clipped = res.clipped || lt.clipped
		res.lossy = res.lossy || lt.lossy
		ir, err := d.newStream(lt.content, types.Dict{
			"Type":      types.Name("XObject"),
			"Subtype":   types.Name("Form"),
			"FormType":  types.Integer(1),
			"BBox":      types.NewNumberArray(0, 0, round2(wd), round2(ht)),
			"Resources": types.Dict{"Font": types.Dict{fontResName: fr}},
		})
		if err != nil {
			return textLayout{}, err
		}
		w.dict["AP"] = types.Dict{"N": ir}
		w.dict.Delete("AS")
	}
	// Viewers that redraw text fields themselves (macOS Preview ignores the appearance stream of a
	// text field) then use the same font, size and color.
	f.dict["DA"] = types.StringLiteral(fmt.Sprintf("/%s %s Tf %s", fontResName, ff(round2(res.size)), valueColor))
	return res, nil
}

// setCheck turns a check box on (its own state, such as /1 or /Yes) or off.
func (d *doc) setCheck(f *pdfField, on bool) error {
	if !f.isCheckBox() {
		return fmt.Errorf("field %s is not a check box", f.name)
	}
	state := "Off"
	for _, w := range f.widgets {
		ws := "Off"
		if on {
			if w.onState == "" {
				return fmt.Errorf("check box %s has no checked appearance", f.name)
			}
			ws, state = w.onState, w.onState
		}
		w.dict["AS"] = types.Name(ws)
	}
	f.dict["V"] = types.Name(state)
	return nil
}

// cleanForm removes what makes viewers ignore or distrust the filled values: the XFA layer
// (viewers that support XFA would show its empty data instead), NeedsRendering, NeedAppearances
// (every filled field has an appearance), the usage-rights signature /Perms (Adobe Reader reports
// it as broken once the file changes), SigFlags, and the document JavaScript, which only checks
// that the viewer can show XFA forms.
func (d *doc) cleanForm() {
	root := d.ctx.RootDict
	root.Delete("NeedsRendering")
	root.Delete("Perms")
	if d.ctx.Form != nil {
		d.ctx.Form.Delete("XFA")
		d.ctx.Form.Delete("NeedAppearances")
		d.ctx.Form.Delete("SigFlags")
	}
	// pdfcpu writes name trees back from its own cache, so the tree goes from both places.
	delete(d.ctx.Names, "JavaScript")
	if o, ok := root.Find("Names"); ok {
		if names, err := d.ctx.DereferenceDict(o); err == nil && names != nil {
			names.Delete("JavaScript")
			if len(names) == 0 {
				root.Delete("Names")
			}
		}
	}
}

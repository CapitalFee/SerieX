package workpaper

import (
	"sort"
	"strconv"
	"strings"

	"seriextax/internal/calc"
)

// lineRef is one line an amount reached.
type lineRef struct {
	form     string
	key      string
	attached bool
}

// Resolve returns the boxes with the line each amount really reached, read
// from the explanations of a calculator result of this Result's input (the
// trace of final-ux 4.1): the form and line, whether that form is used on the
// return, why not ("not used: the standard deduction is larger"), and the
// other forms the amount also appears on. The line the box is meant for wins
// when the amount reached it; an amount that reached only a worksheet shows
// the printed line the worksheet feeds. An amount no explanation names counts
// when the line it is meant for has a value on an attached form. From 2026,
// cash gifts on a return that doesn't itemize show Form 1040 line 12f. Boxes
// whose amount reached no line keep their reason. The Result itself is not
// changed, so a cached Result can be resolved by several callers at once.
func (r *Result) Resolve(res *calc.Result) []BoxDestination {
	idx := map[string][]lineRef{}
	walk := func(forms []*calc.Form, attached bool) {
		for _, f := range forms {
			keys := make([]string, 0, len(f.Explain))
			for k := range f.Explain {
				keys = append(keys, k)
			}
			sort.Slice(keys, func(i, j int) bool { return lineLess(keys[i], keys[j]) })
			for _, k := range keys {
				for _, in := range f.Explain[k].Inputs {
					if in.Src != "" && in.Line == "" {
						idx[in.Src] = append(idx[in.Src], lineRef{form: f.ID, key: k, attached: attached})
					}
				}
			}
		}
	}
	walk(res.Forms, true)
	walk(res.Unused, false)
	// A box inside a sum reached the lines the sum reached (sums can nest
	// once: boxes of a document inside a sum of the household).
	for pass := 0; pass < 2; pass++ {
		for src, s := range r.Sources {
			if s.Kind != "sum" || len(idx[src]) == 0 {
				continue
			}
			for _, p := range s.Parts {
				idx[p] = mergeRefs(idx[p], idx[src])
			}
		}
	}
	attached, unused := map[string]bool{}, map[string]bool{}
	for _, f := range res.Forms {
		attached[f.ID] = true
	}
	for _, f := range res.Unused {
		unused[f.ID] = true
	}
	gifts12f := r.line12fGifts(res, attached)
	out := make([]BoxDestination, len(r.Boxes))
	for i, bx := range r.Boxes {
		out[i] = bx
		if bx.Src == "" || bx.kept == 0 {
			continue // goes nowhere, or belongs on the spouse's return: its reason stays
		}
		if a, ok := gifts12f[i]; ok {
			// Not itemizing: the cash gift counts on line 12f instead.
			out[i].Form, out[i].Line, out[i].Path = "f1040", "12f", pathText("f1040", "12f")
			out[i].Used, out[i].Why, out[i].Adds, out[i].AlsoOn = true, "", a, nil
			continue
		}
		refs := idx[bx.Src]
		if own, ok := ownLine(bx, refs, attached, res); ok {
			// The line the box is meant for adds it up (Form 1040 line 4a when
			// Form 8606 figures line 4b) though its explanation doesn't name it.
			refs = append(append([]lineRef(nil), refs...), own)
		}
		if len(refs) == 0 {
			if out[i].Why != "" {
				continue
			}
			out[i].Used = false
			switch {
			case bx.Form == "":
				out[i].Why = "It doesn't change this return."
			case attached[bx.Form] && bx.Line != "" && lineValue(res, bx.Form, bx.Line) != 0:
				// The line adds it up without naming it (line 36, a carryover).
				out[i].Used = true
			case attached[bx.Form]:
				out[i].Why = "It doesn't change this return."
			default:
				out[i].Why = notUsedWhy(bx.Form, res, unused[bx.Form])
			}
			continue
		}
		best := refs[0]
		for _, ref := range refs[1:] {
			if refBetter(ref, best, bx) {
				best = ref
			}
		}
		if !best.attached && bx.Form == "" && bx.Why != "" {
			// An amount meant for no line that reached only forms the return
			// doesn't use keeps its own words (W-2 box 12 code D sets the
			// 401(k) room in Plan; Form 8880 only checks it).
			continue
		}
		out[i].AlsoOn = nil
		seen := map[string]bool{best.form: true}
		for _, ref := range refs {
			if !seen[ref.form] && ref.attached {
				seen[ref.form] = true
				out[i].AlsoOn = append(out[i].AlsoOn, FormName(ref.form))
			}
		}
		out[i].Why = ""
		if strings.HasPrefix(best.key, "ws.") {
			if bx.Form == "" {
				// A worksheet reads an amount meant for no line (W-2 box 3
				// for the Social Security check): it keeps its own words.
				out[i].Used, out[i].Why = best.attached, bx.Why
				continue
			}
			// Show the printed line the worksheet feeds, which is the line
			// the box is meant for.
			form, line := bx.Form, bx.Line
			out[i].Form, out[i].Line, out[i].Path = form, line, pathText(form, line)
			out[i].Adds = 0
			switch {
			case !attached[form]:
				out[i].Used = false
				out[i].Why = notUsedWhy(form, res, unused[form])
			case line == "" || lineValue(res, form, line) != 0:
				out[i].Used = true
				if line != "" {
					out[i].Adds = r.adds(bx, lineRef{form: form, key: line, attached: true})
				}
			default:
				out[i].Used = false
				out[i].Why = "It doesn't change this return."
			}
			continue
		}
		out[i].Form, out[i].Line = best.form, best.key
		out[i].Path = pathText(best.form, best.key)
		out[i].Adds = r.adds(bx, best)
		out[i].Used = best.attached
		if !best.attached {
			out[i].Why = unusedWhy(best.form, res)
		}
	}
	return out
}

// ownLine is the line a box is meant for, as a line the amount reached, when
// that line adds the box up without its explanation naming it: the box adds to
// its line, the line has a value on an attached form, and the amount reached
// another printed line of that form (Form 8606 figures line 4b from an IRA's
// box 1, which line 4a adds).
func ownLine(bx BoxDestination, refs []lineRef, attached map[string]bool, res *calc.Result) (lineRef, bool) {
	if bx.sign == 0 || bx.Form == "" || bx.Line == "" || !attached[bx.Form] || lineValue(res, bx.Form, bx.Line) == 0 {
		return lineRef{}, false
	}
	other := false
	for _, ref := range refs {
		switch {
		case ref.form == bx.Form && ref.key == bx.Line:
			return lineRef{}, false
		case ref.form == bx.Form && ref.attached && !strings.HasPrefix(ref.key, "ws."):
			other = true
		}
	}
	return lineRef{form: bx.Form, key: bx.Line, attached: true}, other
}

// line12fGifts are the boxes of the cash gifts Form 1040 line 12f counts,
// with what each adds to it. From 2026 a return that doesn't itemize deducts
// cash gifts to most charities (not to donor-advised funds) up to $1,000
// ($2,000 on a joint return) on line 12f (final-ux 3.5: "Cash $1,700 → line
// 12f, because you don't itemize"). The calculator names no source on that
// line, so the gifts come from the input; when the limit cuts them, it is
// shared out in list order.
func (r *Result) line12fGifts(res *calc.Result, attached map[string]bool) map[int]int64 {
	if attached["f1040sa"] {
		return nil
	}
	v := lineValue(res, "f1040", "12f")
	if v <= 0 {
		return nil
	}
	ch := r.Input.Itemized.Charity
	not := map[string]bool{}
	for _, p := range r.partsOf(ch.NotForLine12f.Src) {
		not[p] = true
	}
	counts := map[string]bool{}
	for _, p := range r.partsOf(ch.Cash50.Src) {
		if !not[p] {
			counts[p] = true
		}
	}
	var total int64
	for _, bx := range r.Boxes {
		if counts[bx.Src] && bx.kept > 0 {
			total += bx.kept
		}
	}
	room := total
	if (total+50)/100 > v {
		room = v * 100
	}
	out := map[int]int64{}
	for i, bx := range r.Boxes {
		if !counts[bx.Src] || bx.kept <= 0 {
			continue
		}
		a := min(bx.kept, room)
		room -= a
		out[i] = a
	}
	return out
}

// partsOf expands a source into the amounts it adds up (a sum lists its
// parts; sums nest once).
func (r *Result) partsOf(src string) []string {
	if src == "" {
		return nil
	}
	s, ok := r.Sources[src]
	if !ok || s.Kind != "sum" || len(s.Parts) == 0 {
		return []string{src}
	}
	var out []string
	for _, p := range s.Parts {
		if p != src {
			out = append(out, r.partsOf(p)...)
		}
	}
	return out
}

// lineValue is a line of an attached form (any copy), 0 when it isn't there.
func lineValue(res *calc.Result, form, key string) int64 {
	for _, f := range res.Forms {
		if f.ID == form {
			if v := f.Lines[key]; v != 0 {
				return v
			}
		}
	}
	return 0
}

// adds is what a box adds to the line it reached: on a Form 8949 or Schedule
// D column of proceeds, cost or adjustments the amount as it is, on a gain or
// loss line the amount with its sign, each the part this return keeps. A
// pension's box 1 adds nothing to line 5b when box 2a gives the taxable amount.
func (r *Result) adds(bx BoxDestination, ref lineRef) int64 {
	if bx.sign == 0 {
		return 0
	}
	for _, col := range []string{".d", ".e", ".g"} {
		if strings.HasSuffix(ref.key, col) && (ref.form == "f8949" || ref.form == "f1040sd") {
			return bx.kept
		}
	}
	if ref.form == "f1040" && ref.key == "5b" && strings.HasSuffix(bx.Field, "box1") {
		for _, o := range r.Boxes {
			if o.DocumentID == bx.DocumentID && strings.HasSuffix(o.Field, "box2a") && o.Cents != 0 && strings.TrimSuffix(o.Field, "box2a") == strings.TrimSuffix(bx.Field, "box1") {
				return 0
			}
		}
	}
	return bx.sign * bx.kept
}

// figuredForms are the forms the calculator figures in this version (the core
// forms and the specialist forms of tracks B1 to B4).
var figuredForms = map[string]bool{
	"f1040": true, "f1040s1": true, "f1040s1a": true, "f1040s2": true, "f1040s3": true, "f1040sa": true,
	"f1040sb": true, "f1040sc": true, "f1040sd": true, "f1040sse": true, "f8949": true, "f1040s8": true,
	"f8995": true, "f8995a": true, "f8889": true, "f6251": true, "f8960": true, "f8959": true, "f2441": true,
	"f8863": true, "f8880": true, "f8606": true, "f5329": true, "f2210": true, "f8283": true, "f1040v": true,
	"f1040es": true, "f4868": true,
}

// notUsedWhy says why an amount meant for a form that isn't on the return
// doesn't count.
func notUsedWhy(form string, res *calc.Result, figuredUnused bool) string {
	switch {
	case figuredUnused:
		return unusedWhy(form, res)
	case !figuredForms[form]:
		return FormName(form) + " isn't figured in this version yet."
	}
	if what, ok := unusedForms[form]; ok {
		return "not used: " + what + " doesn't apply to this return"
	}
	return "not used: " + FormName(form) + " isn't needed on this return"
}

func mergeRefs(a, b []lineRef) []lineRef {
	for _, r := range b {
		dup := false
		for _, x := range a {
			if x == r {
				dup = true
				break
			}
		}
		if !dup {
			a = append(a, r)
		}
	}
	return a
}

// formRank orders forms by where an amount is shown first: Form 1040 itself,
// then the sales path, then the schedules.
func formRank(id string) int {
	switch id {
	case "f1040":
		return 0
	case "f1040sd", "f8949":
		return 1
	case "f1040s1", "f1040s1a", "f1040s2", "f1040s3":
		return 2
	case "f1040sa":
		return 3
	case "f1040sb":
		return 5
	}
	return 4
}

// refBetter reports whether a is a better destination to show for a box than
// b: a line of an attached form before one of an unused form, then the line
// the box is meant for, then another line of that form, a printed line before
// a worksheet line, then the form order and the line order.
func refBetter(a, b lineRef, bx BoxDestination) bool {
	if a.attached != b.attached {
		return a.attached
	}
	aOwn := bx.Line != "" && a.form == bx.Form && a.key == bx.Line
	bOwn := bx.Line != "" && b.form == bx.Form && b.key == bx.Line
	if aOwn != bOwn {
		return aOwn
	}
	if aOn, bOn := a.form == bx.Form, b.form == bx.Form; aOn != bOn {
		return aOn
	}
	aws, bws := strings.HasPrefix(a.key, "ws."), strings.HasPrefix(b.key, "ws.")
	if aws != bws {
		return !aws
	}
	if ra, rb := formRank(a.form), formRank(b.form); ra != rb {
		return ra < rb
	}
	return lineLess(a.key, b.key)
}

// unusedWhy says why an unused form doesn't count.
func unusedWhy(form string, res *calc.Result) string {
	if form == "f1040sa" && res.Summary.DeductionKind == "standard" {
		return "not used: the standard deduction is larger"
	}
	if what, ok := unusedForms[form]; ok {
		return "not used: " + what + " doesn't apply to this return"
	}
	return "not used: " + FormName(form) + " isn't needed on this return"
}

// unusedForms name, in plain words, the forms figured to check whether they apply.
var unusedForms = map[string]string{
	"f8880": "the saver's credit (Form 8880)", "f8863": "an education credit (Form 8863)",
	"f2441": "the credit for child and dependent care (Form 2441)", "f8959": "the 0.9% extra Medicare tax (Form 8959)",
	"f8960": "the 3.8% tax on investment income (Form 8960)", "f6251": "the alternative minimum tax (Form 6251)",
	"f1040s8": "the child tax credit (Schedule 8812)", "f1040s1a": "an extra deduction of Schedule 1-A",
	"f5329": "the extra tax on retirement payouts and accounts (Form 5329)",
	"f2210": "the penalty for paying too little tax during the year (Form 2210)",
}

// lineLess orders line keys the way the form prints them: "2b" before "11a",
// "8a" before "8b", printed lines before "ws." worksheet lines.
func lineLess(a, b string) bool {
	aws, bws := strings.HasPrefix(a, "ws."), strings.HasPrefix(b, "ws.")
	if aws != bws {
		return !aws
	}
	na, ra := leadNumber(a)
	nb, rb := leadNumber(b)
	if na != nb {
		return na < nb
	}
	return ra < rb
}

func leadNumber(s string) (int, string) {
	i := 0
	for i < len(s) && s[i] >= '0' && s[i] <= '9' {
		i++
	}
	if i == 0 {
		return 1 << 30, s
	}
	n, _ := strconv.Atoi(s[:i])
	return n, s[i:]
}

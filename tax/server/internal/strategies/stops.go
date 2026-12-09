package strategies

import (
	"context"
	"math"
	"sort"
	"strings"

	"seriextax/internal/calc"
	"seriextax/internal/engine"
)

// Slider stops are found by running the calculator, so side effects count
// (final-ux 3.7 "Sliders with meaning"): the strategy names the stops it
// knows (all the room, what the paychecks can carry, the deductible part);
// the framework runs the card at its slider's ends, at those stops and on an
// even grid, then narrows down every place where the return changes kind (a
// bracket edge, the 0% gains limit, where itemizing starts to win, the 3.8%
// tax line and where it reaches all the investment income, the alternative
// minimum tax, the 0.9% extra Medicare tax) to the dollar, and works out what
// each extra dollar saves or costs between the stops (the stretches). A stop
// sits on the first dollar of the new kind ("23,179: into the 24% bracket"),
// so the dollar before it is the most the old kind allows ("Top of the 22%
// bracket" 23,178). Each card takes about 20 to 60 runs, made in parallel
// batches and cached by input, so a slider drag repeats none of them.

const (
	gridParts  = 8  // even grid of the first pass
	maxChanges = 10 // most places a slider narrows down
	maxRounds  = 40 // most halvings per place (enough for any amount, to the dollar)
)

// features are what can make a dollar of the slider save a different amount.
type features struct {
	rate     float64 // the bracket of the last ordinary dollar
	gains    float64 // the rate on qualified dividends and long-term gains
	itemized bool
	niit     bool // income over the 3.8% tax line, with investment income to tax
	niitFull bool // ...and over it by all of the investment income: the 3.8% tax stops growing
	amt      bool // the alternative minimum tax
	medicare bool // pay or self-employment income over the 0.9% extra Medicare tax line
}

func featuresOf(r *calc.Result) features {
	f := features{rate: r.Summary.Bracket.Rate, itemized: r.Summary.DeductionKind == "itemized"}
	if r.Summary.Bracket.PreferentialIncome > 0 {
		f.gains = r.Summary.Bracket.CapitalGainRate
	}
	// Form 8960 lines 12 (net investment income), 15 (income over the line)
	// and 16 (the smaller): line 17, the tax, rounds to $0 for the first
	// dollars over the line, so the line itself places the stop
	nii, over := Line(r, "f8960", "12"), Line(r, "f8960", "15")
	f.niit = Line(r, "f8960", "16") > 0
	f.niitFull = f.niit && over >= nii
	f.amt = attached(r, "f6251") && Line(r, "f6251", "11") > 0
	// Form 8959: Medicare wages over the line (line 6), and self-employment
	// income or railroad pay over it (2025 lines 12 and 16, 2026 lines 17
	// and 10)
	se, rrta := "17", "10"
	if r.Layout == "2025" {
		se, rrta = "12", "16"
	}
	f.medicare = Line(r, "f8959", "6") > 0 || Line(r, "f8959", se) > 0 || Line(r, "f8959", rrta) > 0
	return f
}

func attached(r *calc.Result, form string) bool {
	for _, f := range r.Forms {
		if f.ID == form {
			return true
		}
	}
	return false
}

// changeWords says what changes between two amounts of a slider: "into the
// 12% bracket", "itemizing starts to win", "the 3.8% tax on investment
// income starts". kind is the stop's kind.
func changeWords(a, b features, e *Env) (words, kind string) {
	var parts []string
	kind = "threshold"
	if a.rate != b.rate {
		parts = append(parts, "into the "+RateWords(b.rate)+" bracket")
		kind = "bracket"
	}
	if a.gains != b.gains {
		switch {
		case b.gains == 0:
			parts = append(parts, "gains taxed at 0% from here")
			kind = "zeroGains"
		case a.gains == 0:
			parts = append(parts, "past the 0% limit for gains")
			kind = "zeroGains"
		default:
			parts = append(parts, "gains taxed at "+RateWords(b.gains)+" from here")
		}
	}
	if a.itemized != b.itemized {
		if b.itemized {
			parts = append(parts, "itemizing starts to win")
		} else {
			parts = append(parts, "the standard deduction wins from here")
		}
		if kind == "threshold" {
			kind = "itemizing"
		}
	}
	if a.niit != b.niit {
		line := ""
		if t := e.Amounts.NIIT[e.Status]; t > 0 {
			line = " (" + Money(t) + ")"
		}
		if b.niit {
			parts = append(parts, "the 3.8% tax on investment income starts"+line)
		} else {
			parts = append(parts, "under the 3.8% tax line"+line)
		}
	}
	if a.niitFull != b.niitFull && a.niit == b.niit {
		if b.niitFull {
			parts = append(parts, "the 3.8% tax reaches all the investment income and stops growing")
		} else {
			parts = append(parts, "the 3.8% tax no longer reaches all the investment income")
		}
	}
	if a.amt != b.amt {
		if b.amt {
			parts = append(parts, "the alternative minimum tax starts")
		} else {
			parts = append(parts, "the alternative minimum tax stops")
		}
	}
	if a.medicare != b.medicare {
		if b.medicare {
			parts = append(parts, "the 0.9% extra Medicare tax starts")
		} else {
			parts = append(parts, "the 0.9% extra Medicare tax stops")
		}
	}
	return strings.Join(parts, " and "), kind
}

type point struct {
	x   int64
	res *calc.Result
	f   features
}

// slider figures the stops and stretches of an item's main amount, the item
// applied at other amounts on the stack as it was before the item (before).
// step is the slider's step ($100, or $50 in the Tax Table range).
func slider(ctx context.Context, e *Env, it *Item, before *Stack, step int64) ([]engine.Stop, []engine.Stretch, error) {
	top := it.Max
	if it.Main == "" || it.WithAmount == nil || top <= 0 {
		return []engine.Stop{}, []engine.Stretch{}, nil
	}
	if step <= 0 {
		step = 100
	}
	round := func(x int64) int64 {
		x = (x + step/2) / step * step
		return min(max(x, 0), top)
	}
	seen := map[int64]*point{}
	var pts []*point
	want := []int64{0, top}
	for _, s := range it.Stops {
		if s.Amount > 0 && s.Amount < top {
			want = append(want, s.Amount)
		}
	}
	for i := 1; i < gridParts; i++ {
		want = append(want, round(top*int64(i)/gridParts))
	}
	run := func(xs []int64) error {
		var ins []calc.Input
		var todo []int64
		for _, x := range xs {
			if seen[x] != nil {
				continue
			}
			in, err := amountInput(before, it, x)
			if err != nil {
				return err
			}
			seen[x] = &point{x: x}
			ins = append(ins, in)
			todo = append(todo, x)
		}
		res, errs := e.Run.ComputeMany(ctx, ins)
		for i, x := range todo {
			if errs[i] != nil {
				return errs[i]
			}
			p := seen[x]
			p.res, p.f = res[i], featuresOf(res[i])
			pts = append(pts, p)
		}
		sort.Slice(pts, func(a, b int) bool { return pts[a].x < pts[b].x })
		return nil
	}
	if err := run(want); err != nil {
		return nil, nil, err
	}
	// narrow down every place where the return changes kind, to the dollar:
	// each round halves every open gap with one parallel batch of runs
	type gap struct{ lo, hi int64 }
	var gaps []gap
	for i := 1; i < len(pts); i++ {
		if pts[i-1].f != pts[i].f {
			gaps = append(gaps, gap{pts[i-1].x, pts[i].x})
		}
	}
	var found []gap
	for r := 0; r < maxRounds && len(gaps) > 0 && len(found) < maxChanges; r++ {
		var mids []int64
		var open []gap
		for _, g := range gaps {
			if g.hi-g.lo <= 1 {
				found = append(found, g)
				continue
			}
			open = append(open, g)
			mids = append(mids, g.lo+(g.hi-g.lo)/2)
		}
		if len(open) == 0 {
			gaps = nil
			break
		}
		if err := run(mids); err != nil {
			return nil, nil, err
		}
		gaps = gaps[:0]
		for i, g := range open {
			m := seen[mids[i]]
			if seen[g.lo].f != m.f {
				gaps = append(gaps, gap{g.lo, m.x})
			}
			if m.f != seen[g.hi].f {
				gaps = append(gaps, gap{m.x, g.hi})
			}
		}
	}
	found = append(found, gaps...) // places not narrowed all the way keep their best bounds
	// edges: the last amount where each test holds, narrowed to the dollar
	zero := seen[0].res
	for _, ed := range it.Edges {
		holds := func(p *point) bool { return ed.Holds(p.x, p.res, zero) }
		lo, hi := int64(0), int64(-1)
		for _, p := range pts {
			if holds(p) {
				lo = p.x
			} else {
				hi = p.x
				break
			}
		}
		if hi < 0 {
			continue // it holds all the way: the slider's top is the stop
		}
		for r := 0; r < maxRounds && hi-lo > 1; r++ {
			m := lo + (hi-lo)/2
			if err := run([]int64{m}); err != nil {
				return nil, nil, err
			}
			if holds(seen[m]) {
				lo = m
			} else {
				hi = m
			}
		}
		if lo > 0 {
			it.Stops = append(it.Stops, engine.Stop{Amount: lo, Label: Num(lo) + ": " + ed.Label, Kind: ed.Kind})
		}
	}
	stops := append([]engine.Stop{}, it.Stops...)
	breaks := []int64{0, top}
	for _, s := range it.Stops {
		breaks = append(breaks, s.Amount)
	}
	sort.Slice(found, func(a, b int) bool { return found[a].hi < found[b].hi })
	for i, g := range found {
		if i >= maxChanges {
			break
		}
		words, kind := changeWords(seen[g.lo].f, seen[g.hi].f, e)
		if words == "" {
			continue
		}
		dup := false
		for _, s := range it.Stops {
			if s.Amount >= g.lo && s.Amount <= g.hi {
				dup = true
			}
		}
		breaks = append(breaks, g.hi)
		if !dup {
			stops = append(stops, engine.Stop{Amount: g.hi, Label: Num(g.hi) + ": " + words, Kind: kind})
		}
	}
	sort.SliceStable(stops, func(a, b int) bool { return stops[a].Amount < stops[b].Amount })
	// the stretches between the stops: what each extra dollar saves
	sort.Slice(breaks, func(a, b int) bool { return breaks[a] < breaks[b] })
	var xs []int64
	for _, b := range breaks {
		if len(xs) == 0 || b != xs[len(xs)-1] {
			xs = append(xs, b)
		}
	}
	if err := run(xs); err != nil {
		return nil, nil, err
	}
	stretches := []engine.Stretch{}
	for i := 1; i < len(xs); i++ {
		a, b := seen[xs[i-1]], seen[xs[i]]
		if b.x <= a.x {
			continue
		}
		saved := TotalTax(a.res) - TotalTax(b.res)
		cents := int64(math.Round(float64(saved) * 100 / float64(b.x-a.x)))
		if n := len(stretches); n > 0 && absInt(stretches[n-1].CentsPerDollar-cents) <= 1 {
			stretches[n-1].To = b.x
			continue
		}
		stretches = append(stretches, engine.Stretch{From: a.x, To: b.x, CentsPerDollar: cents})
	}
	return stops, stretches, nil
}

// amountInput is the input with the item applied at another amount on the
// stack as it was before the item.
func amountInput(before *Stack, it *Item, x int64) (calc.Input, error) {
	st := before.Clone()
	cp := &Item{Index: it.Index, ID: it.ID, Type: it.Type, Enabled: true, Params: it.WithAmount(x), Def: it.Def}
	if err := it.Def.Apply(st, cp); err != nil {
		return calc.Input{}, err
	}
	return st.In, nil
}

func absInt(v int64) int64 {
	if v < 0 {
		return -v
	}
	return v
}

// StepFor is the slider step of a return: $50 while taxable income is under
// the Tax Table cutoff ($100,000), where the tax moves in $50 steps, else
// $100 (final-ux 3.6 and 11).
func StepFor(e *Env) int64 {
	cut := int64(100000)
	if c := e.Amounts.TD.Ordinary.TaxTableCutoff.Value.Dollars(); c > 0 {
		cut = c
	}
	if e.Calc().Summary.TaxableIncome < cut {
		return 50
	}
	return 100
}

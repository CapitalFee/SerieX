package planning

import (
	"context"
	"fmt"

	"seriextax/internal/calc"
	"seriextax/internal/engine"
	"seriextax/internal/store"
	"seriextax/internal/strategies"
)

// TwoYears is the Two years view (final-ux 8.3): a plan over this year and
// next, with and without its moves that shift amounts between years (S09,
// S12, S13), each year's deduction choice figured on its own. Next year is
// the household's own next year when it has one, otherwise this year moved
// one year on ("2027 assumes: ..."). An empty request ({}) shows your return.
func TwoYears(ctx context.Context, eng *engine.Engine, h *store.Household, year int, req engine.PlanRequest) (*engine.TwoYearsResult, error) {
	p, err := prepare(ctx, eng, h, year, &req)
	if err != nil {
		return nil, err
	}
	ny, err := loadNextYear(ctx, eng, h, p.base)
	if err != nil {
		return nil, err
	}
	out := &engine.TwoYearsResult{Years: []int{year, ny.Year}, Estimated: ny.Estimated, Moves: []engine.Card{}, Rows: []engine.TwoYearRow{},
		Deductions: []engine.DeductionBar{}}
	if p.band != nil {
		out.Plan = *p.band
	} else {
		out.Plan = engine.PlanBand{Name: "Your return", Moves: []engine.Move{}}
	}
	if out.Plan.Moves == nil {
		out.Plan.Moves = []engine.Move{}
	}
	if ny.Estimated {
		out.Note = fmt.Sprintf("%d uses SerieX estimates until the IRS publishes its amounts (Tax tables).", ny.Year)
	}

	with, without := p.run.Calc, p.run.Calc
	var items, timing []*strategies.Item
	var planIn *calc.Input
	whatIfs := 0
	if p.req != nil {
		env, its, in, err := applyMoves(ctx, eng, h, year, p)
		if err != nil {
			return nil, err
		}
		items, planIn = its, &in
		_, whatIfs = enabledMoves(p.run.Plan)
		// the plan without the moves that shift amounts between years
		st := strategies.NewStack(env)
		for _, it := range its {
			if isTiming(it) {
				timing = append(timing, it)
				continue
			}
			cp := &strategies.Item{Index: it.Index, ID: it.ID, Type: it.Type, Enabled: true, Params: it.Params, Def: it.Def}
			if err := safeApply(it.Def, st, cp); err != nil {
				return nil, err
			}
		}
		if len(timing) > 0 {
			r, err := eng.Compute(st.In)
			if err != nil {
				return nil, err
			}
			without = r
			// the timing cards as the Plan step shows them, sliders and all
			ev, err := strategies.Evaluate(ctx, eng, h, year, req)
			if err != nil {
				return nil, err
			}
			ids := map[string]bool{}
			for _, it := range timing {
				ids[it.ID] = true
			}
			for _, c := range ev.Cards {
				if ids[c.ID] {
					out.Moves = append(out.Moves, c)
				}
			}
		}
	}
	nextWithout, err := eng.Compute(ny.input(without, nil))
	if err != nil {
		return nil, err
	}
	nextWith, err := eng.Compute(ny.input(with, timing))
	if err != nil {
		return nil, err
	}

	est := ""
	if ny.Estimated {
		est = " est."
	}
	ded := func(res *calc.Result, mark string) string {
		return res.Summary.DeductionKind + " " + money(res.Summary.Deduction) + mark
	}
	out.Rows = append(out.Rows, engine.TwoYearRow{ID: "deduction", Label: "Deduction used", This: with.Summary.Deduction, Next: nextWith.Summary.Deduction,
		Words: ded(with, ""), ThisWords: ded(with, ""), NextWords: ded(nextWith, est)})
	row := func(id, label string, this, next int64, words func(int64) string) engine.TwoYearRow {
		return engine.TwoYearRow{ID: id, Label: label, This: this, Next: next, Both: this + next,
			ThisWords: words(this), NextWords: words(next) + est, BothWords: words(this + next)}
	}
	t0, t1 := strategies.TotalTax(without), strategies.TotalTax(nextWithout)
	w0, w1 := strategies.TotalTax(with), strategies.TotalTax(nextWith)
	out.Rows = append(out.Rows,
		row("without", "Total tax without these moves", t0, t1, money),
		row("with", "Total tax with these moves", w0, w1, money),
		row("difference", "Difference", w0-t0, w1-t1, signed))
	out.Sentence = twoYearSentence(p.req != nil, len(timing) > 0, year, ny.Year, w0-t0, w1-t1, nextWithout, nextWith)

	// the deductions each year, with the moves
	out.Deductions = append(out.Deductions, deductionBars(year, with, "", "")...)
	note := ""
	if _, g0 := standardWithGifts(nextWithout); g0 > 0 {
		if _, g1 := standardWithGifts(nextWith); g1 == 0 {
			note = "no cash gifts left to deduct"
		}
	}
	out.Deductions = append(out.Deductions, deductionBars(ny.Year, nextWith, est, note)...)
	var top int64
	for _, b := range out.Deductions {
		top = max(top, b.Amount)
	}
	out.BlockSize = blockSize(top)
	out.Assumes = ny.assumesWords(p.base, planIn, with, items, whatIfs)
	return out, nil
}

// twoYearSentence says what the moves do to each year and to both: "These
// moves save $241 in 2026 but cost about $374 in 2027: with no gifts left for
// 2027 you lose the $1,700 deduction for cash gifts. Over both years they
// cost $133 more."
func twoYearSentence(plan, timing bool, this, next int, d1, d2 int64, nextWithout, nextWith *calc.Result) string {
	if !timing {
		if !plan {
			return fmt.Sprintf("Your return has no moves that shift amounts between years. A plan can try them: give %d's gifts in %d, pay a deductible bill before December 31, or move income to %d.", next, this, next)
		}
		return fmt.Sprintf("This plan has no moves that shift amounts between years, so the rows with and without them are the same. Try one: give %d's gifts in %d, pay a deductible bill before December 31, or move income to %d.", next, this, next)
	}
	s := ""
	switch {
	case d1 < 0:
		s = fmt.Sprintf("These moves save %s in %d", money(-d1), this)
	case d1 > 0:
		s = fmt.Sprintf("These moves cost %s in %d", money(d1), this)
	default:
		s = fmt.Sprintf("These moves don't change your %d tax", this)
	}
	switch {
	case d2 > 0:
		if d1 < 0 {
			s += " but"
		} else {
			s += " and"
		}
		s += fmt.Sprintf(" cost about %s in %d", money(d2), next)
	case d2 < 0:
		if d1 > 0 {
			s += " but"
		} else {
			s += " and"
		}
		s += fmt.Sprintf(" save about %s in %d", money(-d2), next)
	default:
		s += fmt.Sprintf(" and don't change %d's tax", next)
	}
	if d2 != 0 {
		if why := nextYearReason(next, nextWithout, nextWith); why != "" {
			s += ": " + why
		}
	}
	s += "."
	switch d := d1 + d2; {
	case d > 0:
		s += fmt.Sprintf(" Over both years they cost %s more.", money(d))
	case d < 0:
		s += fmt.Sprintf(" Over both years they save %s.", money(-d))
	default:
		s += " Over both years they come out even."
	}
	return s
}

// nextYearReason says why next year's tax moves, from what differs between
// next year without and with the moves.
func nextYearReason(next int, without, with *calc.Result) string {
	_, g0 := standardWithGifts(without)
	_, g1 := standardWithGifts(with)
	a, b := without.Summary, with.Summary
	switch {
	case b.DeductionKind == "standard" && a.DeductionKind == "standard" && g1 < g0 && g1 == 0:
		return fmt.Sprintf("with no gifts left for %d you lose the %s deduction for cash gifts", next, money(g0))
	case b.DeductionKind == "standard" && a.DeductionKind == "standard" && g1 < g0:
		return fmt.Sprintf("with fewer gifts left for %d, the deduction for cash gifts falls by %s", next, money(g0-g1))
	case b.Deduction < a.Deduction:
		return fmt.Sprintf("your %d deduction falls by %s", next, money(a.Deduction-b.Deduction))
	case b.Deduction > a.Deduction:
		return fmt.Sprintf("your %d deduction grows by %s", next, money(b.Deduction-a.Deduction))
	case b.TotalIncome > a.TotalIncome:
		return fmt.Sprintf("%d income grows by %s", next, money(b.TotalIncome-a.TotalIncome))
	case b.TotalIncome < a.TotalIncome:
		return fmt.Sprintf("%d income falls by %s", next, money(a.TotalIncome-b.TotalIncome))
	}
	return ""
}

// deductionBars are one year's two ways to deduct: itemizing (when there is
// anything to itemize) and the standard deduction with the cash gifts of
// line 12f, the one used marked.
func deductionBars(year int, res *calc.Result, est, note string) []engine.DeductionBar {
	s := res.Summary
	std, gifts := standardWithGifts(res)
	var out []engine.DeductionBar
	if s.ItemizedDeductions > 0 {
		out = append(out, engine.DeductionBar{Year: year, Kind: "itemized", Label: "itemized" + estWords(est), Amount: s.ItemizedDeductions,
			Used: s.DeductionKind == "itemized"})
	}
	label := "standard"
	if gifts > 0 {
		label = "standard + cash gifts"
	}
	b := engine.DeductionBar{Year: year, Kind: "standard", Label: label + estWords(est), Amount: std + gifts, Used: s.DeductionKind != "itemized"}
	if b.Used {
		b.Note = note
	}
	return append(out, b)
}

func estWords(est string) string {
	if est != "" {
		return " (est.)"
	}
	return ""
}

// blockSize is the dollars one block of the bars stands for: a round amount
// that draws the largest bar in at most 20 blocks ("one block = $2,000").
func blockSize(top int64) int64 {
	for _, b := range []int64{100, 250, 500, 1000, 2000, 2500, 5000, 10000, 20000, 25000, 50000, 100000, 250000, 500000} {
		if top <= b*20 {
			return b
		}
	}
	return (top/20 + 999999) / 1000000 * 1000000
}

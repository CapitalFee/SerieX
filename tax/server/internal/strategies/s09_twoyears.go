package strategies

import (
	"context"
	"fmt"

	"seriextax/internal/appinfo"
	"seriextax/internal/calc"
	"seriextax/internal/engine"
)

// Two years for the timing cards (track B7b): S09 (gifts given a year
// early), S12 (deductible bills paid before Dec 31) and S13 (income moved to
// next year) shift amounts between two tax years, so final-ux 6 has their
// cards show both years ("Saves $66 now (your cash gift deduction rises from
// $1,700 to the $2,000 limit); costs about $374 in 2027 (no gifts left to
// deduct). Not worth it over two years: costs $308 more.") and 8.3 measures
// them the same way. Each year figures its own deduction with the same
// calculator; next year is the household's own next year when it has one,
// else a copy of this year's return labeled "2027 assumes: ...".
//
// A timing strategy sets Item.NextYear (and, for its own words,
// Item.TwoYearWords) in Apply; Evaluate then calls twoYears, and the catalog
// catalogTwoYears, so the framework files change only by those calls and the
// two Item fields. The Two years view and the optimizer's two-year goal
// (track B8) use NextYearOf and Item.NextYear the same way.

// NextYearStart is next year's return before any timing move.
type NextYearStart struct {
	Year int
	// Input is next year's calculator input and Calc its result; both are
	// empty when Missing says why the year can't be figured.
	Input calc.Input
	Calc  *calc.Result
	// Own: the household has the year, with its own documents and details.
	Own bool
	// Estimated: the year's amounts are SerieX estimates (a planning year).
	Estimated bool
	// Assumes says what next year takes from this year: "2027 assumes: the
	// same income, investments and gifts as 2026."
	Assumes string
	// Missing says why next year can't be figured: "SerieX can't figure 2028
	// yet, so only 2027 is shown."
	Missing string
}

// About reports whether next year's numbers are "about": estimated amounts
// or a year copied from this one.
func (n *NextYearStart) About() bool { return n.Estimated || !n.Own }

// NextYearOf finds next year's start for the plan of e: the household's next
// year when it has one (with the gifts planned each year in Planning details
// when that year has no cash gifts yet), else a copy of your return, without
// the plan's moves and "what if" facts, moved to the next tax year.
func NextYearOf(ctx context.Context, e *Env) (*NextYearStart, error) {
	ny := e.Year + 1
	n := &NextYearStart{Year: ny}
	if !appinfo.Supported(ny) {
		n.Missing = fmt.Sprintf("SerieX can't figure %d yet, so only %d is shown.", ny, e.Year)
		return n, nil
	}
	n.Estimated = appinfo.PlanningOnly(ny)
	base := e.Base
	eng := base.Engine()
	if eng == nil {
		return nil, fmt.Errorf("strategies: the run of %d has no engine", e.Year)
	}
	h, err := eng.Manager().Open(base.Household)
	if err != nil {
		return nil, err
	}
	has, err := h.HasYear(ctx, ny)
	if err != nil {
		return nil, err
	}
	if has {
		r, err := eng.Prepare(ctx, h, ny, nil)
		if err != nil {
			return nil, err
		}
		n.Own, n.Input = true, engine.CloneInput(r.Input)
		if planned := plannedGifts(e); planned > 0 && cashGifts(&n.Input) == 0 {
			n.Input.Itemized.Charity.Cash50 = calc.Amount{Cents: planned * 100, Src: "section:planning:plannedGifts"}
			n.Assumes = fmt.Sprintf("%d assumes the gifts you plan each year (%s, Planning details).", ny, Money(planned))
		}
	} else {
		n.Input = engine.CloneInput(base.Input)
		n.Input.Year = ny
		n.Assumes = fmt.Sprintf("%d assumes: the same income, investments and gifts as %d.", ny, e.Year)
		if planned := plannedGifts(e); planned > 0 && cashGifts(&n.Input) == 0 {
			n.Input.Itemized.Charity.Cash50 = calc.Amount{Cents: planned * 100, Src: "section:planning:plannedGifts"}
			n.Assumes += fmt.Sprintf(" The gifts you plan each year (%s, Planning details) are included.", Money(planned))
		}
	}
	if n.Calc, err = base.Compute(n.Input); err != nil {
		return nil, err
	}
	return n, nil
}

// twoYears fills Card.TwoYears and the headline of the plan's timing cards:
// the enabled ones measured in the plan, in stack order on next year's start
// (each on top of the timing moves above it), the ones that are off on
// their own. cards are in the order of ev.items.
func (ev *evaluation) twoYears(cards []engine.Card) error {
	var timing []int
	for i, it := range ev.items {
		if it.Def != nil && it.NextYear != nil && i < len(cards) {
			timing = append(timing, i)
		}
	}
	if len(timing) == 0 {
		return nil
	}
	ny, err := NextYearOf(ev.ctx, ev.env)
	if err != nil {
		return err
	}
	years := []int{ev.year, ny.Year}
	if ny.Missing != "" {
		for _, i := range timing {
			c := &cards[i]
			this := c.OnItsOwn.Tax
			if ev.items[i].Enabled {
				this = c.InPlan.Tax
			}
			t := &engine.TwoYears{Years: years, This: this, Both: this, Estimated: ny.Estimated, Missing: ny.Missing}
			t.Words = SavesWords(this, ev.year) + ". " + ny.Missing
			c.TwoYears = t
		}
		return nil
	}
	// next year's inputs: position 0 is the start; the enabled moves in
	// stack order follow, then each timing card alone
	ins := []calc.Input{ny.Input}
	inPlan := map[*Item][2]int{}
	prev := 0
	for _, it := range ev.order {
		if it.NextYear == nil {
			continue
		}
		in := engine.CloneInput(ins[prev])
		it.NextYear(&in)
		ins = append(ins, in)
		inPlan[it] = [2]int{prev, len(ins) - 1}
		prev = len(ins) - 1
	}
	alone := map[*Item]int{}
	for _, i := range timing {
		a := ev.alone[ev.items[i]]
		if a == nil || a.NextYear == nil {
			continue
		}
		in := engine.CloneInput(ny.Input)
		a.NextYear(&in)
		ins = append(ins, in)
		alone[ev.items[i]] = len(ins) - 1
	}
	res, errs := ev.start.ComputeMany(ev.ctx, ins)
	for _, err := range errs {
		if err != nil {
			return err
		}
	}
	for _, i := range timing {
		it, c := ev.items[i], &cards[i]
		var this int64
		var a, b, na, nb *calc.Result
		var words func(a, b, na, nb *calc.Result, t *engine.TwoYears) TwoYearPhrases
		if p, ok := inPlan[it]; ok && it.Enabled {
			this, a, b, na, nb, words = c.InPlan.Tax, ev.resultBefore(it), ev.res[it], res[p[0]], res[p[1]], it.TwoYearWords
		} else if j, ok := alone[it]; ok && !it.Enabled {
			this, a, b, na, nb, words = c.OnItsOwn.Tax, ev.start.Calc, ev.aloneR[it], res[0], res[j], ev.alone[it].TwoYearWords
		} else {
			continue
		}
		t := twoYearsOf(years, this, TotalTax(nb)-TotalTax(na), ny)
		var ph TwoYearPhrases
		if words != nil {
			ph = words(a, b, na, nb, t)
		}
		t.Words = twoYearWords(t, ph, ny.About())
		c.TwoYears = t
		c.Headline = ph.Headline
		if c.Headline == "" {
			c.Headline = twoYearHeadline(t, ny.About())
		}
	}
	return nil
}

func twoYearsOf(years []int, this, next int64, ny *NextYearStart) *engine.TwoYears {
	return &engine.TwoYears{Years: years, This: this, Next: next, Both: this + next, WorthIt: this+next < 0, Estimated: ny.Estimated, Assumes: ny.Assumes}
}

// catalogTwoYears is a timing offer's two years on your return, for the
// catalog (nil for a move that stays within its year): this year's change
// from res, the offer applied on your return, and next year's from a run of
// next year's start with the move.
func catalogTwoYears(ctx context.Context, env *Env, it *Item, res *calc.Result) (*engine.TwoYears, error) {
	if it == nil || it.NextYear == nil || res == nil {
		return nil, nil
	}
	ny, err := NextYearOf(ctx, env)
	if err != nil {
		return nil, err
	}
	this := TotalTax(res) - TotalTax(env.Calc())
	years := []int{env.Year, ny.Year}
	if ny.Missing != "" {
		t := &engine.TwoYears{Years: years, This: this, Both: this, Estimated: ny.Estimated, Missing: ny.Missing}
		t.Words = SavesWords(this, env.Year) + ". " + ny.Missing
		return t, nil
	}
	in := engine.CloneInput(ny.Input)
	it.NextYear(&in)
	nb, err := env.Run.Compute(in)
	if err != nil {
		return nil, err
	}
	t := twoYearsOf(years, this, TotalTax(nb)-TotalTax(ny.Calc), ny)
	var ph TwoYearPhrases
	if it.TwoYearWords != nil {
		ph = it.TwoYearWords(env.Calc(), res, ny.Calc, nb, t)
	}
	t.Words = twoYearWords(t, ph, ny.About())
	return t, nil
}

// catalogTwoYearReason is a suggested timing move's reason: "Up to $241
// less tax over 2026 and 2027." The catalog suggests a timing move only
// when it saves over both years (TwoYears.WorthIt), never when next year
// can't be figured.
func catalogTwoYearReason(env *Env, t *engine.TwoYears) string {
	return fmt.Sprintf("Up to %s less tax over %d and %d.", Money(-t.Both), t.Years[0], t.Years[1])
}

// nowWords is this year's part: "Saves $66 now", "Costs $40 now".
func nowWords(tax int64) string {
	switch {
	case tax < 0:
		return "Saves " + Money(-tax) + " now"
	case tax > 0:
		return "Costs " + Money(tax) + " now"
	}
	return "No change in tax now"
}

// nextWords is next year's part: "costs about $374 in 2027".
func nextWords(tax int64, year int, about bool) string {
	a := ""
	if about {
		a = "about "
	}
	switch {
	case tax > 0:
		return fmt.Sprintf("costs %s%s in %d", a, Money(tax), year)
	case tax < 0:
		return fmt.Sprintf("saves %s%s in %d", a, Money(-tax), year)
	}
	return fmt.Sprintf("no change in %d", year)
}

// twoYearWords writes a timing card's two years: "Saves $66 now (your cash
// gift deduction rises from $1,700 to the $2,000 limit); costs about $374
// in 2027 (no gifts left to deduct). Not worth it over two years: costs $308
// more."
func twoYearWords(t *engine.TwoYears, ph TwoYearPhrases, about bool) string {
	now := nowWords(t.This)
	if ph.This != "" {
		now += " (" + ph.This + ")"
	}
	next := nextWords(t.Next, t.Years[1], about)
	if ph.Next != "" {
		next += " (" + ph.Next + ")"
	}
	var verdict string
	switch {
	case t.Both < 0 && t.Next > 0:
		verdict = "Worth it over two years: saves " + Money(-t.Both) + "."
	case t.Both < 0:
		verdict = "Over two years it saves " + Money(-t.Both) + "."
	case t.Both > 0:
		verdict = "Not worth it over two years: costs " + Money(t.Both) + " more."
	default:
		verdict = "Over two years it comes out even."
	}
	w := now + "; " + next + ". " + verdict
	if ph.Note != "" {
		w += " " + ph.Note
	}
	return w
}

// twoYearHeadline is a timing card's headline: "Saves $66 now, costs about
// $374 in 2027: not worth it over two years".
func twoYearHeadline(t *engine.TwoYears, about bool) string {
	if t.This == 0 && t.Next == 0 {
		return fmt.Sprintf("No change in tax in %d or %d", t.Years[0], t.Years[1])
	}
	h := nowWords(t.This) + ", " + nextWords(t.Next, t.Years[1], about)
	switch {
	case t.Both < 0:
		return h + ": saves " + Money(-t.Both) + " over two years"
	case t.Both > 0:
		return h + ": not worth it over two years"
	}
	return h + ": even over two years"
}

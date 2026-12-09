package strategies

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"sort"
	"strings"
	"time"

	"seriextax/internal/calc"
	"seriextax/internal/engine"
	"seriextax/internal/model"
	"seriextax/internal/store"
	"seriextax/internal/withholding"
)

// Evaluate figures the Plan step for one plan (final-ux 3.7): its cards in
// stack order with their money moves, "on its own", slider stops and
// stretches, the result column and the waterfall. A slider sends Card to
// limit the stop runs to the card being dragged.
//
// Moves are measured in the order the plan applies them: the "what if" facts
// (S19) first, because they change the facts the moves work on, then every
// other enabled card in stack order, each on top of the cards above it. The
// cards' tax changes therefore add up exactly to the plan's change in tax.
func Evaluate(ctx context.Context, eng *engine.Engine, h *store.Household, year int, req engine.PlanRequest) (*engine.PlanResult, error) {
	t0 := time.Now()
	if err := precheck(ctx, h, year, req); err != nil {
		return nil, err
	}
	planRun, err := eng.Prepare(ctx, h, year, &req)
	if err != nil {
		return nil, err
	}
	base := planRun.Base
	if base == nil || planRun.Result.Plan == nil || planRun.Plan == nil {
		return nil, fmt.Errorf("strategies: the plan run has no return under it")
	}
	band := *planRun.Result.Plan
	its, err := items(planRun.Plan)
	if err != nil {
		return nil, err
	}
	ev := &evaluation{ctx: ctx, eng: eng, h: h, year: year, base: base, plan: planRun, band: band, items: its, req: req}
	if err := ev.whatIfs(); err != nil {
		return nil, err
	}
	env, err := NewEnv(ev.start, base, band)
	if err != nil {
		return nil, err
	}
	ev.env = env
	if err := ev.apply(); err != nil {
		return nil, err
	}
	if err := ev.compute(); err != nil {
		return nil, err
	}
	cards, err := ev.cards()
	if err != nil {
		return nil, err
	}
	// the timing cards' effect on next year (track B7b, s09_twoyears.go)
	if err := ev.twoYears(cards); err != nil {
		return nil, err
	}
	res := &engine.PlanResult{Year: year, Key: planRun.Result.Key, Plan: band, Cards: cards, Result: ev.summary(), Waterfall: ev.waterfall(),
		Pending: []string{}}
	res.Millis = float64(time.Since(t0).Microseconds()) / 1000
	return res, nil
}

// evaluation holds the runs of one Evaluate.
type evaluation struct {
	ctx  context.Context
	eng  *engine.Engine
	h    *store.Household
	year int
	req  engine.PlanRequest

	base  *engine.Run // your return
	start *engine.Run // your return with the plan's "what if" facts
	plan  *engine.Run // the plan's run (the engine's, through the hook)
	band  engine.PlanBand
	env   *Env
	items []*Item

	facts  []*Item       // the enabled "what if" facts, in stack order
	prefix []*engine.Run // prefix[j]: your return with the first j+1 facts

	order  []*Item                // enabled moves in stack order
	before map[*Item]*Stack       // the stack before each move
	after  map[*Item]calc.Input   // the input after each enabled move
	alone  map[*Item]*Item        // each card applied alone on the start
	aloneI map[*Item]calc.Input   // ...and its input
	res    map[*Item]*calc.Result // the result after each enabled move
	aloneR map[*Item]*calc.Result
	factR  map[*Item]*calc.Result // a "what if" fact alone on your return
}

// whatIfs figures the plan's "what if" facts: one run per prefix of the
// facts (the last is the start of the moves) and one per fact alone.
func (ev *evaluation) whatIfs() error {
	ev.start = ev.base
	ev.factR = map[*Item]*calc.Result{}
	for _, it := range ev.items {
		if it.Enabled && it.Type == WhatIfType {
			ev.facts = append(ev.facts, it)
		}
	}
	if len(ev.facts) == 0 {
		return nil
	}
	body := func(keep []*Item) *model.Scenario {
		s := &model.Scenario{Strategies: []model.Strategy{}}
		for _, it := range keep {
			s.Strategies = append(s.Strategies, model.Strategy{ID: it.ID, Type: it.Type, Enabled: true, Params: it.Params})
		}
		return s
	}
	for j := range ev.facts {
		r, err := ev.eng.Prepare(ev.ctx, ev.h, ev.year, &engine.PlanRequest{Name: ev.band.Name, Plan: body(ev.facts[:j+1])})
		if err != nil {
			return err
		}
		ev.prefix = append(ev.prefix, r)
	}
	ev.start = ev.prefix[len(ev.prefix)-1]
	for _, it := range ev.facts {
		if len(ev.facts) == 1 {
			ev.factR[it] = ev.start.Calc
			continue
		}
		r, err := ev.eng.Prepare(ev.ctx, ev.h, ev.year, &engine.PlanRequest{Name: ev.band.Name, Plan: body([]*Item{it})})
		if err != nil {
			return err
		}
		ev.factR[it] = r.Calc
	}
	return nil
}

func freshItem(it *Item) *Item {
	return &Item{Index: it.Index, ID: it.ID, Type: it.Type, Enabled: it.Enabled, Params: it.Params, Def: it.Def}
}

// apply applies the moves in stack order (as the engine's hook does), each
// alone on the start, and resolves the cards that are off.
func (ev *evaluation) apply() error {
	ev.before, ev.after, ev.alone, ev.aloneI = map[*Item]*Stack{}, map[*Item]calc.Input{}, map[*Item]*Item{}, map[*Item]calc.Input{}
	st := NewStack(ev.env)
	for _, it := range ev.items {
		if it.Def == nil {
			continue // an off strategy this version doesn't build yet
		}
		if it.Type == WhatIfType {
			if err := it.Def.Apply(st.Clone(), it); err != nil {
				return err
			}
			continue
		}
		ev.before[it] = st.Clone()
		if it.Enabled {
			if err := it.Def.Apply(st, it); err != nil {
				return err
			}
			ev.order = append(ev.order, it)
			ev.after[it] = engine.CloneInput(st.In)
		} else if err := it.Def.Apply(st.Clone(), it); err != nil {
			return err
		}
		one := NewStack(ev.env)
		cp := freshItem(it)
		cp.Enabled = true
		if err := it.Def.Apply(one, cp); err != nil {
			return err
		}
		ev.alone[it], ev.aloneI[it] = cp, one.In
	}
	// the last input must be the engine's own: the same moves on the same start
	if len(ev.order) > 0 && engine.InputKey(ev.after[ev.order[len(ev.order)-1]]) != engine.InputKey(ev.plan.Input) {
		return fmt.Errorf("strategies: the plan's moves gave a different return than the engine's run of the same plan")
	}
	return nil
}

// compute runs every input of the moves in parallel (cached by input).
func (ev *evaluation) compute() error {
	ev.res, ev.aloneR = map[*Item]*calc.Result{}, map[*Item]*calc.Result{}
	var ins []calc.Input
	var who []*Item
	var aloneOf []bool
	for _, it := range ev.order {
		ins, who, aloneOf = append(ins, ev.after[it]), append(who, it), append(aloneOf, false)
	}
	for _, it := range ev.items {
		if in, ok := ev.aloneI[it]; ok {
			ins, who, aloneOf = append(ins, in), append(who, it), append(aloneOf, true)
		}
	}
	res, errs := ev.start.ComputeMany(ev.ctx, ins)
	for i, it := range who {
		if errs[i] != nil {
			return errs[i]
		}
		if aloneOf[i] {
			ev.aloneR[it] = res[i]
		} else {
			ev.res[it] = res[i]
		}
	}
	return nil
}

// resultBefore is the result a move is measured on: the start or the move
// above it.
func (ev *evaluation) resultBefore(it *Item) *calc.Result {
	prev := ev.start.Calc
	for _, x := range ev.order {
		if x == it {
			return prev
		}
		prev = ev.res[x]
	}
	return prev
}

// cards builds the cards in the plan's order.
func (ev *evaluation) cards() ([]engine.Card, error) {
	out := make([]engine.Card, 0, len(ev.items))
	step := StepFor(ev.env)
	for _, it := range ev.items {
		if it.Def == nil {
			out = append(out, notBuiltCard(it))
			continue
		}
		c := it.Card
		c.ID, c.Type, c.Group, c.Enabled = it.ID, it.Type, GroupOf(it.Type), it.Enabled
		if c.Controls == nil {
			c.Controls = []engine.Control{}
		}
		if c.Details.Rules == nil {
			c.Details.Rules = []engine.RuleLink{}
		}
		if c.Fit.State == "" {
			c.Fit.State = "fits"
		}
		if it.Def.Notice != "" && c.Notice == "" {
			c.Notice = it.Def.Notice
		}
		if it.Type == WhatIfType {
			ev.whatIfMoney(it, &c)
			out = append(out, normalized(c, step))
			continue
		}
		if it.Enabled {
			c.InPlan = moneyMoves(ev.env, ev.resultBefore(it), ev.res[it], it)
		} else {
			c.InPlan = engine.MoneyMoves{Cash: []engine.CashNeed{}, Words: "Off: kept to compare."}
		}
		if a := ev.alone[it]; a != nil {
			c.OnItsOwn = moneyMoves(ev.env, ev.start.Calc, ev.aloneR[it], a)
		} else {
			c.OnItsOwn = engine.MoneyMoves{Cash: []engine.CashNeed{}}
		}
		c.Headline, c.Compare = ev.headline(it, c.InPlan, c.OnItsOwn)
		if c.DidIt == "" {
			c.DidIt = ev.didItWords(it)
		}
		if c.DidIt != "" {
			// added to the return from this plan: the room it used is gone,
			// which is no change of the papers to warn about
			c.Adjusted = ""
		}
		if it.Enabled && it.Main != "" && (ev.req.Card == "" || ev.req.Card == it.ID) {
			stops, stretches, err := slider(ev.ctx, ev.env, it, ev.before[it], step)
			if err != nil {
				return nil, err
			}
			for i := range c.Controls {
				ctl := &c.Controls[i]
				if ctl.ID != it.Main {
					continue
				}
				ctl.Stops, ctl.Stretches = stops, stretches
				if ctl.Step == 0 {
					ctl.Step = step
				}
				if it.QuickFromStops != nil {
					ctl.QuickPicks = append(ctl.QuickPicks, it.QuickFromStops(stops)...)
				}
			}
		}
		if it.Finish != nil {
			if err := it.Finish(ev.finished(it, &c, step)); err != nil {
				return nil, err
			}
		}
		out = append(out, normalized(c, step))
	}
	return out, nil
}

// normalized gives a card's lists their empty values (lists are never null
// in the JSON) and its amount sliders their step.
func normalized(c engine.Card, step int64) engine.Card {
	for i := range c.Controls {
		ctl := &c.Controls[i]
		if ctl.Stops == nil {
			ctl.Stops = []engine.Stop{}
		}
		if ctl.Stretches == nil {
			ctl.Stretches = []engine.Stretch{}
		}
		if ctl.QuickPicks == nil {
			ctl.QuickPicks = []engine.QuickPick{}
		}
		if ctl.Options == nil {
			ctl.Options = []engine.Option{}
		}
		if ctl.Step == 0 && ctl.Kind == "amount" {
			ctl.Step = step
		}
	}
	if c.InPlan.Cash == nil {
		c.InPlan.Cash = []engine.CashNeed{}
	}
	if c.OnItsOwn.Cash == nil {
		c.OnItsOwn.Cash = []engine.CashNeed{}
	}
	if c.Details.Rules == nil {
		c.Details.Rules = []engine.RuleLink{}
	}
	return c
}

// notBuiltCard is the card of an off strategy whose type this version
// doesn't build yet.
func notBuiltCard(it *Item) engine.Card {
	return engine.Card{ID: it.ID, Type: it.Type, Group: GroupOf(it.Type), Title: "A strategy that is being built", Enabled: it.Enabled,
		Fit:      engine.Fit{State: "doesntFit", Reason: "This part is being built: this version of SerieX Tax can't figure this strategy yet."},
		Controls: []engine.Control{}, InPlan: engine.MoneyMoves{Cash: []engine.CashNeed{}}, OnItsOwn: engine.MoneyMoves{Cash: []engine.CashNeed{}},
		Headline: "Being built", Details: engine.CardDetails{Rules: []engine.RuleLink{}}}
}

// whatIfMoney fills a "what if" card's money moves: measured after the facts
// above it, and alone on your return.
func (ev *evaluation) whatIfMoney(it *Item, c *engine.Card) {
	c.WhatIf = true
	c.InPlan = engine.MoneyMoves{Cash: []engine.CashNeed{}}
	c.OnItsOwn = engine.MoneyMoves{Cash: []engine.CashNeed{}}
	if !it.Enabled {
		c.InPlan.Words = "Off: kept to compare."
		c.Headline = "What if · off"
		return
	}
	prev := ev.base.Calc
	for j, f := range ev.facts {
		if f == it {
			cur := ev.prefix[j].Calc
			c.InPlan = factMoves(prev, cur)
			c.OnItsOwn = factMoves(ev.base.Calc, ev.factR[it])
			break
		}
		prev = ev.prefix[j].Calc
	}
	c.Headline = whatIfHeadline(c.InPlan.Tax, ev.year)
	c.Compare = "What if facts count before the moves, because they change the facts the moves work on."
	if c.InPlan.Tax != c.OnItsOwn.Tax {
		c.Compare += fmt.Sprintf(" Alone on your return it would change the tax by %s.", Signed(c.OnItsOwn.Tax))
	}
}

func factMoves(before, after *calc.Result) engine.MoneyMoves {
	m := engine.MoneyMoves{Cash: []engine.CashNeed{}, Tax: TotalTax(after) - TotalTax(before), Refund: Net(after) - Net(before)}
	m.Words = "tax " + Signed(m.Tax) + " · " + refundWords(m.Refund)
	return m
}

func whatIfHeadline(tax int64, year int) string {
	switch {
	case tax > 0:
		return fmt.Sprintf("Adds %s to your %d tax", Money(tax), year)
	case tax < 0:
		return fmt.Sprintf("Lowers your %d tax by %s", year, Money(-tax))
	}
	return "No change in tax"
}

// headline is a card's saving or cost and the comparison with "on its own".
func (ev *evaluation) headline(it *Item, in, alone engine.MoneyMoves) (string, string) {
	year := ev.year
	if !it.Enabled {
		h := SavesWords(alone.Tax, year)
		if alone.Tax == 0 {
			h = "No change in tax"
		}
		return h + " · kept to compare", "Off. On its own it " + verbWords(alone.Tax, year) + "."
	}
	h := SavesWords(in.Tax, year)
	cmp := "In this plan it " + verbWords(in.Tax, year) + "."
	switch {
	case in.Tax == alone.Tax:
		if in.Tax != 0 {
			cmp += " On its own it also " + verbWords(alone.Tax, year) + "."
		}
	default:
		cmp += " On its own it " + verbWords(alone.Tax, year)
		if why := ev.whyDifferent(it); why != "" {
			cmp += ", " + why
		}
		cmp += "."
	}
	return h, cmp
}

func verbWords(tax int64, year int) string {
	switch {
	case tax < 0:
		return "saves " + Money(-tax)
	case tax > 0:
		return fmt.Sprintf("costs %s in %d", Money(tax), year)
	}
	return "doesn't change the tax"
}

// whyDifferent says why a card saves a different amount in the plan than on
// its own, from what differs between the two runs.
func (ev *evaluation) whyDifferent(it *Item) string {
	a, b := ev.res[it], ev.aloneR[it]
	if a == nil || b == nil {
		return ""
	}
	fa, fb := featuresOf(a), featuresOf(b)
	switch {
	case fa.niit != fb.niit:
		line := Money(ev.env.Amounts.NIIT[ev.env.Status])
		if fb.niit {
			return "because the moves above it keep income under the " + line + " line where the 3.8% tax starts"
		}
		return "because the moves above it push income over the " + line + " line where the 3.8% tax starts"
	case fa.niitFull != fb.niitFull:
		return "because the moves above it change how much of the investment income the 3.8% tax reaches"
	case fa.rate != fb.rate:
		return "because the moves above it change the bracket its dollars fall in (" + RateWords(fa.rate) + " in this plan, " + RateWords(fb.rate) + " on its own)"
	case fa.itemized != fb.itemized:
		return "because the moves above it change whether itemizing wins"
	case fa.gains != fb.gains:
		return "because the moves above it change the rate on dividends and gains"
	}
	return "because the moves above it share the same tax brackets"
}

// moneyMoves keeps tax, refund, take-home pay and cash apart (final-ux 1.1
// principle 7) for a move measured between two results.
func moneyMoves(e *Env, before, after *calc.Result, it *Item) engine.MoneyMoves {
	m := engine.MoneyMoves{Cash: append([]engine.CashNeed{}, it.Cash...)}
	if before != nil && after != nil {
		m.Tax = TotalTax(after) - TotalTax(before)
		m.Refund = Net(after) - Net(before)
	}
	var wh, take int64
	for _, p := range it.Payroll {
		wh += p.Delta.FederalTax
		take += p.Delta.TakeHome
	}
	m.Withholding, m.TakeHome = Dollars(wh), Dollars(take)
	parts := []string{"tax " + Signed(m.Tax)}
	noStub := false
	for _, p := range it.Payroll {
		if p.NoStub {
			noStub = true
			continue
		}
		if !p.Follows {
			parts = append(parts, e.Possessive(p.Person)+" paycheck withholding stays the same")
			continue
		}
		if d := Dollars(p.Delta.FederalTax); d != 0 {
			parts = append(parts, fmt.Sprintf("%s paychecks withhold %s %s", e.Possessive(p.Person), Money(d), lessMore(d)))
		}
	}
	parts = append(parts, refundWords(m.Refund))
	if len(it.Payroll) > 0 || m.TakeHome != 0 {
		tw := "take-home " + Signed(m.TakeHome)
		if noStub {
			tw = "take-home up to " + Signed(m.TakeHome) + " (less what the paychecks then withhold less: add a pay stub to see)"
		}
		if p := mainPayroll(it.Payroll); p != nil && p.TakeHomeKnown && p.Paychecks > 0 {
			per := p.Delta.TakeHome / int64(p.Paychecks)
			each := "each of " + Plural(p.Paychecks, "paycheck", "paychecks")
			if p.Paychecks == 1 {
				each = "the last paycheck"
			}
			if per < 0 {
				tw += fmt.Sprintf(" (%s from %s, leaving %s of %s %s; state tax not counted)", CentsMoney(-per), each,
					CentsMoney(p.After), e.Possessive(p.Person), CentsMoney(p.After-per))
			} else if per > 0 {
				tw += fmt.Sprintf(" (%s more in %s, %s instead of %s; state tax not counted)", CentsMoney(per), each,
					CentsMoney(p.After), CentsMoney(p.After-per))
			}
		}
		parts = append(parts, tw)
	}
	switch len(m.Cash) {
	case 0:
		parts = append(parts, "no cash needed")
	default:
		var cw []string
		for _, c := range m.Cash {
			cw = append(cw, c.Words)
		}
		parts = append(parts, "cash "+strings.Join(cw, ", "))
	}
	m.Words = strings.Join(parts, " · ")
	return m
}

func mainPayroll(ps []PayrollEffect) *PayrollEffect {
	var best *PayrollEffect
	for i := range ps {
		if best == nil || absInt(ps[i].Delta.TakeHome) > absInt(best.Delta.TakeHome) {
			best = &ps[i]
		}
	}
	return best
}

func lessMore(d int64) string {
	if d < 0 {
		return "less"
	}
	return "more"
}

func refundWords(d int64) string {
	switch {
	case d > 0:
		return "refund +" + Money(d)
	case d < 0:
		return "refund −" + Money(-d)
	}
	return "refund +$0"
}

// didItWords says when a filing-time move was already added to the return
// from this plan ("Added Feb 20, 2027"), or from another plan ("Added Feb 20,
// 2027 from plan Max savings"; a renamed plan keeps its mark).
func (ev *evaluation) didItWords(it *Item) string {
	if it.DidIt == nil {
		return ""
	}
	at, from, ok := it.DidIt.AddedFrom(ev.env, ev.band.Name)
	switch {
	case !ok:
		return ""
	case from != ev.band.Name && from != "":
		return "Added " + DateWords(at) + " from plan " + from
	}
	return "Added " + DateWords(at)
}

// summary is the result column: at filing, the year's tax, the paychecks
// and the cash needed.
func (ev *evaluation) summary() engine.PlanSummary {
	b, p := ev.base.Calc, ev.plan.Calc
	s := engine.PlanSummary{AtFiling: ev.plan.Result.ResultBox, TotalTax: TotalTax(p), Cash: []engine.CashNeed{}}
	s.TaxChange = s.TotalTax - TotalTax(b)
	switch {
	case s.TaxChange < 0:
		s.TaxWords = fmt.Sprintf("%s · %s less", Money(s.TotalTax), Money(-s.TaxChange))
	case s.TaxChange > 0:
		s.TaxWords = fmt.Sprintf("%s · %s more", Money(s.TotalTax), Money(s.TaxChange))
	default:
		s.TaxWords = Money(s.TotalTax) + " · the same as your return"
	}
	s.AtFilingWords = atFilingWords(Net(b), Net(p))
	var take, wh, refund int64
	var biggest *Item
	var biggestPut int64
	byDate := map[string]int64{}
	upTo := false
	for _, it := range ev.order {
		for _, pe := range it.Payroll {
			upTo = upTo || pe.NoStub
			take += pe.Delta.TakeHome
			wh += pe.Delta.FederalTax
			if put := pe.Delta.BeforeTax + pe.Delta.Roth; put > biggestPut {
				biggest, biggestPut = it, put
			}
		}
		for _, c := range it.Cash {
			byDate[c.By] += c.Amount
		}
	}
	refund = Net(p) - Net(b)
	s.TakeHome = Dollars(take)
	switch {
	case s.TakeHome < 0 && upTo:
		s.TakeHomeWords = "Up to " + Money(s.TakeHome) + " less take-home"
	case s.TakeHome < 0:
		s.TakeHomeWords = Money(s.TakeHome) + " less take-home"
	case s.TakeHome > 0:
		s.TakeHomeWords = Money(s.TakeHome) + " more take-home"
	default:
		s.TakeHomeWords = "No change in take-home pay"
	}
	if biggest != nil {
		s.TakeHomeWords += fmt.Sprintf(" (%s more into %s)", Money(Dollars(biggestPut)), biggest.Short)
	}
	for _, d := range sortedKeys(byDate) {
		s.Cash = append(s.Cash, CashNeed(byDate[d], ParseDate(d)))
	}
	s.TaxOnNext100 = int64(math.Round(p.Summary.MarginalRate * 100))
	s.Sentence = ev.refundSentence(s.TaxChange, refund, Dollars(wh))
	return s
}

// atFilingWords compares the plan's bottom line with your return's: "$2,823
// more than your return".
func atFilingWords(base, plan int64) string {
	d := plan - base
	switch {
	case d == 0:
		return "The same as your return"
	case base >= 0 && plan >= 0:
		if d > 0 {
			return Money(d) + " more than your return"
		}
		return Money(-d) + " less than your return"
	case base < 0 && plan < 0:
		if d > 0 {
			return Money(d) + " less to pay than your return"
		}
		return Money(-d) + " more to pay than your return"
	case base < 0:
		return fmt.Sprintf("Your return owes %s", Money(-base))
	}
	return fmt.Sprintf("Your return gets a refund of %s", Money(base))
}

// refundSentence says why the refund moves less (or more) than the tax, when
// paychecks withhold differently.
func (ev *evaluation) refundSentence(taxChange, refundChange, withholding int64) string {
	if withholding == 0 || refundChange == -taxChange {
		return ""
	}
	type who struct {
		person string
		n      int
		cents  int64
	}
	var ws []who
	for _, it := range ev.order {
		for _, p := range it.Payroll {
			found := false
			for i := range ws {
				if ws[i].person == p.Person {
					ws[i].cents += p.Delta.FederalTax
					ws[i].n = max(ws[i].n, p.Paychecks)
					found = true
				}
			}
			if !found {
				ws = append(ws, who{p.Person, p.Paychecks, p.Delta.FederalTax})
			}
		}
	}
	var parts []string
	for _, w := range ws {
		if d := Dollars(w.cents); d != 0 {
			parts = append(parts, fmt.Sprintf("%s about %s %s", withholdWords(ev.env, w.person, w.n), Money(d), lessMore(d)))
		}
	}
	if len(parts) == 0 {
		return ""
	}
	if withholding < 0 {
		lead := "Why the refund grows less than the tax falls: "
		if taxChange > 0 {
			lead = "Why the refund falls more than the tax rises: "
		}
		return lead + JoinWords(parts) + ", so that part reaches you in pay."
	}
	if taxChange == 0 {
		// a paying move (S16): more is withheld, the tax stays the same
		return "Why the refund grows while your tax stays the same: " + JoinWords(parts) + ", which comes back to you at filing."
	}
	return "Why the refund grows more than the tax falls: " + JoinWords(parts) + ", which comes back to you at filing."
}

func e2(e *Env, p string) string { return CapFirst(e.Possessive(p)) }

// withholdWords writes "Harold's last 4 paychecks withhold" or "Harold's last
// paycheck withholds".
func withholdWords(e *Env, p string, n int) string {
	if n == 1 {
		return e2(e, p) + " last paycheck withholds"
	}
	return e2(e, p) + " last " + Plural(n, "paycheck", "paychecks") + " withhold"
}

// waterfall is each move's share of the plan's change in tax, in the order
// the plan applies them; the steps add up exactly to the change.
func (ev *evaluation) waterfall() []engine.WaterfallStep {
	out := []engine.WaterfallStep{}
	prev := ev.base.Calc
	for j, it := range ev.facts {
		cur := ev.prefix[j].Calc
		out = append(out, engine.WaterfallStep{Strategy: it.ID, Label: shortOr(it), Saving: TotalTax(prev) - TotalTax(cur)})
		prev = cur
	}
	for _, it := range ev.order {
		cur := ev.res[it]
		out = append(out, engine.WaterfallStep{Strategy: it.ID, Label: shortOr(it), Saving: TotalTax(prev) - TotalTax(cur)})
		prev = cur
	}
	return out
}

func shortOr(it *Item) string {
	if it.Short != "" {
		return it.Short
	}
	return it.Card.Title
}

// CashNeed writes money to set aside by a date: "$3,750 by Apr 15, 2027".
func CashNeed(dollars int64, by time.Time) engine.CashNeed {
	return engine.CashNeed{Amount: dollars, By: by.Format(time.DateOnly), Words: Money(dollars) + " by " + DateWords(by)}
}

// sortCash orders cash needs by date.
func sortCash(cs []engine.CashNeed) {
	sort.Slice(cs, func(a, b int) bool { return cs[a].By < cs[b].By })
}

// payrollKind names a paycheck change for the steps.
func payrollKind(k string) string {
	switch k {
	case withholding.KindRetirement:
		return "before tax"
	case withholding.KindRoth:
		return "as Roth money"
	case withholding.KindHSA:
		return "into the health savings account"
	case withholding.KindDependentCare:
		return "into the dependent care account"
	}
	return "as extra withholding"
}

// precheck reads the plan the request names and checks what the engine
// would otherwise refuse late: unknown strategy types, and "what if" facts
// the workpaper can't take (a bad kind, a spouse the household doesn't
// have), so they are refused with their path. The model's validator checks
// the rest when the engine reads the plan.
func precheck(ctx context.Context, h *store.Household, year int, req engine.PlanRequest) error {
	body := req.Plan
	if body == nil && req.Scenario > 0 {
		s, err := h.Scenario(ctx, year, req.Scenario)
		if err != nil {
			return err
		}
		var b model.Scenario
		if err := json.Unmarshal(s.Data, &b); err != nil {
			return nil // the engine says the plan can't be read
		}
		body = &b
	}
	if body == nil {
		return nil
	}
	its, err := items(body)
	if err != nil {
		return err
	}
	var people model.People
	if sec, err := h.Section(ctx, 0, model.SectionPeople); err == nil && len(sec.Data) > 0 {
		_ = json.Unmarshal(sec.Data, &people)
	}
	for _, it := range its {
		if !it.Enabled || it.Type != WhatIfType {
			continue
		}
		f, err := CheckWhatIf(nil, it)
		if err != nil {
			return err
		}
		if f.Person == model.PersonSpouse && people.Spouse == nil {
			return InvalidParam(it, "person", "the household has no spouse in People.")
		}
	}
	return nil
}

// Finished is what a card's Finish hook reads (Item.Finish): the card as
// Evaluate filled it, and the calculator results around the move. Before is
// the plan's return just above the card (the start of the plan for the
// first card); After is the return with the card's move (nil for a card
// that is off); Alone is the move on its own on the start of the plan;
// Start is the start itself (your return with the plan's "what if" facts).
type Finished struct {
	Card                        *engine.Card
	Env                         *Env
	Item                        *Item
	Start, Before, After, Alone *calc.Result
	// Stops is true when this card's slider stops are figured (every card,
	// or the card being dragged): costly extra runs belong only there.
	Stops bool
	// Step is the slider step of the return ($50 or $100).
	Step int64

	ctx    context.Context
	before *Stack
}

func (ev *evaluation) finished(it *Item, c *engine.Card, step int64) *Finished {
	f := &Finished{Card: c, Env: ev.env, Item: it, Start: ev.start.Calc, Before: ev.start.Calc, Alone: ev.aloneR[it],
		Stops: ev.req.Card == "" || ev.req.Card == it.ID, Step: step, ctx: ev.ctx, before: ev.before[it]}
	for _, x := range ev.items {
		if x == it {
			break
		}
		if r := ev.res[x]; r != nil {
			f.Before = r
		}
	}
	if it.Enabled {
		f.After = ev.res[it]
	}
	return f
}

// Stack is a copy of the plan's stack just above the card, to apply other
// versions of the move (or another strategy in its place) on it.
func (f *Finished) Stack() *Stack {
	if f.before == nil {
		return NewStack(f.Env)
	}
	return f.before.Clone()
}

// Apply applies a strategy with other params on a copy of the stack just
// above the card (typ "" is the card's own strategy) and returns the item it
// filled (card, paycheck changes, cash) and the input to figure.
func (f *Finished) Apply(typ string, params json.RawMessage) (*Item, calc.Input, error) {
	def := f.Item.Def
	if typ == "" {
		typ = f.Item.Type
	}
	if typ != f.Item.Type {
		if def = Lookup(typ); def == nil {
			return nil, calc.Input{}, fmt.Errorf("strategies: the strategy %s is not built", typ)
		}
	}
	st := f.Stack()
	it := &Item{Index: f.Item.Index, ID: f.Item.ID, Type: typ, Enabled: true, Params: params, Def: def}
	if err := def.Apply(st, it); err != nil {
		return nil, calc.Input{}, err
	}
	return it, st.In, nil
}

// Compute figures inputs in parallel (cached by input).
func (f *Finished) Compute(ins ...calc.Input) ([]*calc.Result, error) {
	res, errs := f.Env.Run.ComputeMany(f.ctx, ins)
	for _, err := range errs {
		if err != nil {
			return nil, err
		}
	}
	return res, nil
}

// Context is the evaluation's context, for the runs a hook makes itself.
func (f *Finished) Context() context.Context { return f.ctx }

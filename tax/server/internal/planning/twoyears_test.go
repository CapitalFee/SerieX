package planning

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"seriextax/internal/calc"
	"seriextax/internal/engine"
	"seriextax/internal/model"
	"seriextax/internal/strategies"
)

// maxSavings is a plan of the design without timing moves: Harold's 401(k),
// the HSA, and the Roth conversion kept off to compare.
func maxSavings() *model.Scenario {
	return plan(strategy("s1", "s01", map[string]any{"person": "taxpayer"}), strategy("s2", "s04", map[string]any{"person": "spouse"}),
		off(strategy("s3", "s06", map[string]any{"person": "spouse", "amount": 20000})))
}

// TestTwoYearsPlan: a plan whose moves all count for this year only. Next
// year is this year's return moved one year on, with 2027's estimated
// amounts, and the rows with and without timing moves are the same.
func TestTwoYearsPlan(t *testing.T) {
	fx := newFixture(t, nil)
	sid := fx.save(t, "Max savings", maxSavings())
	res, err := TwoYears(fx.ctx, fx.eng, fx.h, fx.year, engine.PlanRequest{Scenario: sid})
	if err != nil {
		t.Fatal(err)
	}
	if res.Plan.ID != sid || res.Plan.Name != "Max savings" || len(res.Years) != 2 || res.Years[1] != 2027 || !res.Estimated {
		t.Errorf("plan %+v years %v estimated %v", res.Plan, res.Years, res.Estimated)
	}
	if res.Note != "2027 uses SerieX estimates until the IRS publishes its amounts (Tax tables)." {
		t.Errorf("note %q", res.Note)
	}
	if res.Assumes != "2027 assumes: the same income, investments and gifts as 2026, and Harold's 401(k) back at $10,000 and HSA back at $6,000." {
		t.Errorf("assumes %q", res.Assumes)
	}
	if len(res.Moves) != 0 || !strings.HasPrefix(res.Sentence, "This plan has no moves that shift amounts between years") {
		t.Errorf("moves %d sentence %q", len(res.Moves), res.Sentence)
	}
	// the numbers: this year is the plan, next year this year's return moved on
	planRun, err := fx.eng.Prepare(fx.ctx, fx.h, fx.year, &engine.PlanRequest{Scenario: sid})
	if err != nil {
		t.Fatal(err)
	}
	base := fx.base(t)
	rolled, err := rollForward(base.Input, base.Calc)
	if err != nil {
		t.Fatal(err)
	}
	next, err := fx.eng.Compute(rolled)
	if err != nil {
		t.Fatal(err)
	}
	row := func(id string) engine.TwoYearRow {
		for _, r := range res.Rows {
			if r.ID == id {
				return r
			}
		}
		t.Fatalf("no row %s", id)
		return engine.TwoYearRow{}
	}
	w := row("with")
	if w.This != planRun.Calc.Summary.TotalTax || w.Next != next.Summary.TotalTax || w.Both != w.This+w.Next {
		t.Errorf("with %+v, plan %d next %d", w, planRun.Calc.Summary.TotalTax, next.Summary.TotalTax)
	}
	if wo := row("without"); wo.This != w.This || wo.Next != w.Next {
		t.Errorf("without %+v with %+v", wo, w)
	}
	if d := row("difference"); d.This != 0 || d.Next != 0 || d.Both != 0 || d.ThisWords != "$0" || d.NextWords != "$0 est." {
		t.Errorf("difference %+v", d)
	}
	if d := row("deduction"); d.ThisWords != "standard "+money(planRun.Calc.Summary.Deduction) || !strings.HasSuffix(d.NextWords, " est.") {
		t.Errorf("deduction %+v", d)
	}
	if w.ThisWords != money(w.This) || w.NextWords != money(w.Next)+" est." || w.BothWords != money(w.Both) {
		t.Errorf("with words %+v", w)
	}
	// 2027: the standard deduction with the same cash gifts (line 12f)
	var bars []string
	for _, b := range res.Deductions {
		bars = append(bars, b.Label)
	}
	if strings.Join(bars, "|") != "itemized|standard + cash gifts|itemized (est.)|standard + cash gifts (est.)" || res.BlockSize != 2000 {
		t.Errorf("bars %v block %d", bars, res.BlockSize)
	}
	if b := res.Deductions[3]; !b.Used || b.Year != 2027 || b.Amount != next.Summary.Deduction {
		t.Errorf("2027 bar %+v, deduction %d", b, next.Summary.Deduction)
	}

	// your return: no moves at all
	mine, err := TwoYears(fx.ctx, fx.eng, fx.h, fx.year, engine.PlanRequest{})
	if err != nil {
		t.Fatal(err)
	}
	if mine.Plan.Name != "Your return" || mine.Plan.Moves == nil || !strings.HasPrefix(mine.Sentence, "Your return has no moves that shift amounts between years.") ||
		mine.Assumes != "2027 assumes: the same income, investments and gifts as 2026." {
		t.Errorf("your return: %+v %q %q", mine.Plan, mine.Sentence, mine.Assumes)
	}
	if mine.Rows[2].Next != next.Summary.TotalTax || mine.Rows[2].This != base.Calc.Summary.TotalTax {
		t.Errorf("your return rows %+v", mine.Rows)
	}
}

// TestTwoYearsOwnNextYear: when the household has its 2027 year, Two years
// uses it.
func TestTwoYearsOwnNextYear(t *testing.T) {
	fx := newFixture(t, nil)
	if _, err := fx.eng.StartNextYear(fx.ctx, fx.h, fx.year, engine.NextYearRequest{RaisePercent: 0}); err != nil {
		t.Fatal(err)
	}
	sid := fx.save(t, "Max savings", maxSavings())
	res, err := TwoYears(fx.ctx, fx.eng, fx.h, fx.year, engine.PlanRequest{Scenario: sid})
	if err != nil {
		t.Fatal(err)
	}
	own, err := fx.eng.Prepare(fx.ctx, fx.h, 2027, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(res.Assumes, "2027 is this household's 2027 planning year, with its documents and details as they are now, and Harold's 401(k) back at $10,000") ||
		!strings.Contains(res.Assumes, "2027 assumes the gifts you plan each year ($1,700, Planning details).") {
		t.Errorf("assumes %q", res.Assumes)
	}
	// the household's 2027 year, with the gifts planned each year (it has no
	// cash gifts of its own yet), as the timing cards count it
	in := engine.CloneInput(own.Input)
	if in.Itemized.Charity.Cash50.Cents != 0 {
		t.Fatalf("the started 2027 year already has cash gifts: %+v", in.Itemized.Charity)
	}
	in.Itemized.Charity.Cash50 = calc.Amount{Cents: 1700_00}
	want, err := fx.eng.Compute(in)
	if err != nil {
		t.Fatal(err)
	}
	if res.Rows[2].Next != want.Summary.TotalTax {
		t.Errorf("2027 tax %d, the household's 2027 year with the planned gifts says %d", res.Rows[2].Next, want.Summary.TotalTax)
	}
}

// bunching is a stand-in timing move for the tests (final-ux 6 S09, "Give
// two years of gifts in one year"): the cash gifts planned for next year,
// given this year. It is not registered: the tests use it through the
// planning code that takes any strategy.
func bunching() *strategies.Def {
	d := &strategies.Def{Type: "s09", Title: "Give two years of gifts in one year", Optimizer: true,
		Offers: func(e *strategies.Env) []strategies.Offer {
			return []strategies.Offer{{Title: "Give 2027's gifts in 2026", Params: map[string]any{}, Fit: "fits"}}
		}}
	d.Apply = func(st *strategies.Stack, it *strategies.Item) error {
		var p struct {
			Amount *int64 `json:"amount,omitempty"`
		}
		if err := strategies.DecodeParams(it, &p); err != nil {
			return err
		}
		top := int64(st.Env.Data().Sections.Planning.PlannedGifts) / 100
		x := top
		if p.Amount != nil {
			x = min(*p.Amount, top)
		}
		it.Main, it.Max, it.Amount = "amount", top, x
		it.WithAmount = func(v int64) json.RawMessage { return strategies.Encode(map[string]any{"amount": v}) }
		it.Card.Title, it.Short, it.Words = "Give 2027's gifts in 2026 (stand-in)", "Gifts moved from 2027", "Gifts moved "+money(x)
		it.Cash = []engine.CashNeed{strategies.CashNeed(x, strategies.Day(2026, time.December, 31))}
		strategies.AddCents(&st.In.Itemized.Charity.Cash50, x*100, it)
		it.NextYear = func(next *calc.Input) {
			strategies.AddCents(&next.Itemized.Charity.Cash50, -min(x*100, next.Itemized.Charity.Cash50.Cents), it)
		}
		return nil
	}
	return d
}

// TestNextYearMoves: a timing move's next-year hook reaches next year's
// return, and the two years say what it does, with the design's numbers for
// bunching the Ferrantes' $1,700 of gifts: it saves $66 in 2026 (their cash
// gift deduction rises from $1,700 to the $2,000 limit) and costs about $374
// in 2027 (no gifts left to deduct).
func TestNextYearMoves(t *testing.T) {
	fx := newFixture(t, nil)
	base := fx.base(t)
	ny, err := loadNextYear(fx.ctx, fx.eng, fx.h, base)
	if err != nil {
		t.Fatal(err)
	}
	env, err := strategies.NewEnv(base, base, engine.PlanBand{})
	if err != nil {
		t.Fatal(err)
	}
	d := bunching()
	st := strategies.NewStack(env)
	it := &strategies.Item{ID: "g", Type: "s09", Enabled: true, Params: json.RawMessage(`{}`), Def: d}
	if err := d.Apply(st, it); err != nil {
		t.Fatal(err)
	}
	if !isTiming(it) || it.Amount != 1700 {
		t.Fatalf("timing %v amount %d", isTiming(it), it.Amount)
	}
	with, err := fx.eng.Compute(st.In)
	if err != nil {
		t.Fatal(err)
	}
	nextWithout, err := fx.eng.Compute(ny.input(base.Calc, nil))
	if err != nil {
		t.Fatal(err)
	}
	in := ny.input(with, []*strategies.Item{it})
	if in.Itemized.Charity.Cash50.Cents != ny.Base.Itemized.Charity.Cash50.Cents-1700_00 {
		t.Errorf("next year's cash gifts %d, were %d", in.Itemized.Charity.Cash50.Cents, ny.Base.Itemized.Charity.Cash50.Cents)
	}
	nextWith, err := fx.eng.Compute(in)
	if err != nil {
		t.Fatal(err)
	}
	d1 := with.Summary.TotalTax - base.Calc.Summary.TotalTax
	d2 := nextWith.Summary.TotalTax - nextWithout.Summary.TotalTax
	if d1 != -66 || d2 != 374 {
		t.Errorf("this year %+d, next year %+d; the design says -66 and +374", d1, d2)
	}
	s := twoYearSentence(true, true, 2026, 2027, d1, d2, nextWithout, nextWith)
	if s != "These moves save $66 in 2026 but cost about $374 in 2027: with no gifts left for 2027 you lose the $1,700 deduction for cash gifts. Over both years they cost $308 more." {
		t.Errorf("sentence %q", s)
	}
	bars := deductionBars(2027, nextWith, " est.", "no cash gifts left to deduct")
	last := bars[len(bars)-1]
	if last.Label != "standard (est.)" || !last.Used || last.Note != "no cash gifts left to deduct" || last.Amount != nextWith.Summary.StandardDeduction {
		t.Errorf("2027 bar %+v", last)
	}
	// the assumes line names a timing move whose effect isn't figured
	noHook := &strategies.Item{ID: "b", Type: "s12", Enabled: true, Card: engine.Card{Title: "Pay the rest of the property tax bill now"}}
	if w := ny.assumesWords(base, nil, nil, []*strategies.Item{noHook}, 1); w != "2027 assumes: the same income, investments and gifts as 2026. What pay the rest of the property tax bill now does to 2027 isn't figured yet in this version. This plan's \"what if\" facts count for 2026 only." {
		t.Errorf("assumes %q", w)
	}
}

// TestTwoYearsMatchesCards: with the real timing strategy S09 (track B7b),
// the Two years view and the card's own two years show the same numbers,
// and the design's sentence.
func TestTwoYearsMatchesCards(t *testing.T) {
	if strategies.Lookup("s09") == nil {
		t.Skip("S09 isn't built in this tree")
	}
	fx := newFixture(t, nil)
	p := plan(strategy("g", "s09", map[string]any{}))
	ev, err := strategies.Evaluate(fx.ctx, fx.eng, fx.h, fx.year, engine.PlanRequest{Name: "Bunching", Plan: p})
	if err != nil {
		t.Fatal(err)
	}
	card := ev.Cards[0]
	if card.TwoYears == nil {
		t.Fatalf("the S09 card has no two years: %+v", card)
	}
	res, err := TwoYears(fx.ctx, fx.eng, fx.h, fx.year, engine.PlanRequest{Name: "Bunching", Plan: p})
	if err != nil {
		t.Fatal(err)
	}
	diff := res.Rows[3]
	if diff.ID != "difference" || diff.This != card.TwoYears.This || diff.Next != card.TwoYears.Next || diff.Both != card.TwoYears.Both {
		t.Errorf("Two years %+v, the card %+v", diff, card.TwoYears)
	}
	if len(res.Moves) != 1 || res.Moves[0].ID != "g" || res.Moves[0].TwoYears == nil {
		t.Errorf("moves %+v", res.Moves)
	}
	if diff.This != -66 || diff.Next != 374 ||
		res.Sentence != "These moves save $66 in 2026 but cost about $374 in 2027: with no gifts left for 2027 you lose the $1,700 deduction for cash gifts. Over both years they cost $308 more." {
		t.Errorf("difference %+v sentence %q", diff, res.Sentence)
	}
	last := res.Deductions[len(res.Deductions)-1]
	if last.Year != 2027 || !last.Used || last.Note != "no cash gifts left to deduct" || last.Label != "standard (est.)" {
		t.Errorf("2027 bar %+v", last)
	}

	// and the search leaves it out: it costs more over two years
	job := fx.optimize(t, designLimits)
	for _, a := range job.Answers {
		for _, s := range a.Steps {
			if s.Type == "s09" {
				t.Errorf("%s gives next year's gifts now: %+v", a.Kind, s)
			}
		}
	}
	// only part of next year's gifts fits under this year's $2,000 limit for
	// cash gifts, and that part costs next year as much as it saves now
	if l := leftOutOf(job, "s09", ""); l == nil || l.Why != "saves nothing over two years: it only moves tax from one year to the other" {
		t.Errorf("left out %+v", l)
	}
}

// TestTimingInSearch: the search keeps a timing move out of the year's
// answers when it costs more over the two years (final-ux 7: "bunching:
// costs more over two years").
func TestTimingInSearch(t *testing.T) {
	fx := newFixture(t, nil)
	req, _ := ReadRequest([]byte(designLimits))
	b, err := newBuilder(fx.ctx, fx.eng, fx.h, fx.year, req, RunOptions{}, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	c, it, why := b.candidate(bunching(), "s09-fake", "", "Give 2027's gifts in 2026 (stand-in)", json.RawMessage(`{}`), "")
	if c == nil {
		t.Fatalf("bunching isn't a candidate: %s", why)
	}
	c.amounts = amountGrid(c.max, it.Stops, nil)
	c.idx = len(b.s.cands)
	b.s.cands = append(b.s.cands, c)
	if !c.timing || !c.cash || c.max != 1700 {
		t.Fatalf("candidate %+v", c)
	}
	b.search()
	for _, kind := range []string{"most", "simple", "twoYears"} {
		if inSol(b.results[kind], c.idx) >= 0 {
			t.Errorf("%s answer gives next year's gifts now: %+v", kind, b.results[kind])
		}
	}
	if !c.twoYears {
		t.Error("bunching should be marked as costing more over two years")
	}
	job, err := b.finish(time.Second, "")
	if err != nil {
		t.Fatal(err)
	}
	// the stand-in tries $500 steps: each gives more than fits under this
	// year's $2,000 limit for cash gifts, so each costs more over two years
	if l := leftOutOf(job, "s09", "(stand-in)"); l == nil || l.Why != "costs more over two years" {
		t.Errorf("left out %+v in %+v", l, job.LeftOut)
	}
	// the gifts cap: with no gifts planned, a giving move has no room
	b.s.lim.Gifts = 0
	if c, _, why := b.candidate(bunching(), "s09-fake", "", "Give 2027's gifts in 2026", json.RawMessage(`{}`), ""); c != nil || why != "no gifts planned (gifts you plan anyway: $0)" {
		t.Errorf("no gifts: %v %q", c, why)
	}
}

// TestRollForward: this year's return moved one year on.
func TestRollForward(t *testing.T) {
	fx := newFixture(t, nil)
	base := fx.base(t)
	in := engine.CloneInput(base.Input)
	in.Sales = append(in.Sales, calc.Sale{Owner: calc.Taxpayer, Description: "100 sh Example", Acquired: "02/29/2024", Sold: "06/15/2026",
		Proceeds: calc.Amount{Cents: 1000_00}, Basis: calc.Amount{Cents: 31000_00}, LongTerm: true, Form1099: "B", BasisReported: true})
	in.PaymentForms.Estimated.Payments = []calc.DatedPayment{{Date: "2026-09-15", Amount: calc.Amount{Cents: 500_00}}}
	in.Payments.Estimated = calc.Amount{Cents: 500_00}
	res, err := fx.eng.Compute(in)
	if err != nil {
		t.Fatal(err)
	}
	out, err := rollForward(in, res)
	if err != nil {
		t.Fatal(err)
	}
	s := out.Sales[len(out.Sales)-1]
	if out.Year != 2027 || s.Sold != "06/15/2027" || s.Acquired != "02/28/2025" || out.PaymentForms.Estimated.Payments[0].Date != "2027-09-15" {
		t.Errorf("year %d sale %s %s payment %s", out.Year, s.Acquired, s.Sold, out.PaymentForms.Estimated.Payments[0].Date)
	}
	if out.Sales[0].Sold != base.Input.Sales[0].Sold {
		t.Errorf("a sale sold on various dates: %q", out.Sales[0].Sold)
	}
	st, lt := carryLine(res, "f1040sd", "ws.cloc.8"), carryLine(res, "f1040sd", "ws.cloc.13")
	if lt == 0 || out.CapitalGains.LongTermCarryover.Cents != lt*100 || out.CapitalGains.ShortTermCarryover.Cents != st*100 {
		t.Errorf("carryovers %d %d, rolled %+v %+v", st, lt, out.CapitalGains.ShortTermCarryover, out.CapitalGains.LongTermCarryover)
	}
	p := out.PaymentForms.Prior
	if p == nil || p.AGI.Cents != res.Summary.AGI*100 || p.Tax.Cents != (res.Summary.TotalTax-res.Summary.RefundableCredits)*100 || !p.Joint {
		t.Errorf("last year's numbers %+v", p)
	}
	if _, err := fx.eng.Compute(out); err != nil {
		t.Errorf("the moved return can't be figured: %v", err)
	}
	// next year's carryovers follow the plan: a plan with $10,000 more of
	// long-term losses carries $10,000 more to next year
	ny := &nextYear{Year: 2027, Base: out, From: res}
	more := engine.CloneInput(in)
	more.Sales[len(more.Sales)-1].Basis.Cents += 10000_00
	res2, err := fx.eng.Compute(more)
	if err != nil {
		t.Fatal(err)
	}
	next := ny.input(res2, nil)
	if got := next.CapitalGains.LongTermCarryover.Cents - out.CapitalGains.LongTermCarryover.Cents; got != 10000_00 {
		t.Errorf("the plan's extra losses carry %d cents", got)
	}
	// someone who died during the year: next year can't be assumed
	dead := engine.CloneInput(in)
	dead.Spouse.DeathDate = "2026-05-01"
	if _, err := rollForward(dead, res); err == nil {
		t.Error("a return with a death rolled forward")
	}
}

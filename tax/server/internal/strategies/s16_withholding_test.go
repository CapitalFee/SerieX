package strategies

import (
	"strings"
	"testing"
	"time"

	"seriextax/internal/calc"
	"seriextax/internal/engine"
)

// owes is the Ferrante household with a larger year: a $90,000 long-term
// gain on the Meridian statement, and last year's numbers in Details (2025
// adjusted gross income $230,000, total tax $34,000). Withholding then falls
// short of the safe amount (110% of the 2025 tax), so the calculator's Form
// 2210 figures a penalty for paying too little during the year.
func owes() *fxData {
	d := ferrante()
	d.sections["prior"] = `{"agi": 23000000, "totalTax": 3400000, "fullYearReturn": true}`
	for i, doc := range d.docs {
		if doc.label != "Meridian Brokerage statement" {
			continue
		}
		d.docs[i].data = strings.Replace(doc.data,
			`"sales":[{"form8949Box":"D","description":"Long-term sales, cost reported","term":"long","proceeds":14839255,"costBasis":14338831,"basisReported":true,"summary":true}],
			       "statementProceeds":14839255,"statementCostBasis":14338831}`,
			`"sales":[{"form8949Box":"D","description":"Long-term sales, cost reported","term":"long","proceeds":14839255,"costBasis":14338831,"basisReported":true,"summary":true},
			          {"form8949Box":"D","description":"Index fund shares","term":"long","proceeds":15000000,"costBasis":6000000,"basisReported":true,"summary":true}],
			       "statementProceeds":29839255,"statementCostBasis":20338831}`, 1)
		if d.docs[i].data == doc.data {
			panic("owes: the Meridian statement changed shape")
		}
	}
	return d
}

// withExtraWithholding is your return with more federal tax withheld on
// Harold's Brightline W-2, made by hand for the tests.
func withExtraWithholding(t *testing.T, in calc.Input, cents int64) *calc.Result {
	t.Helper()
	in = engine.CloneInput(in)
	done := false
	for i := range in.W2s {
		if in.W2s[i].Employer == "Brightline Logistics" {
			in.W2s[i].FedWithheld.Cents += cents
			done = true
		}
	}
	if !done {
		t.Fatal("no Brightline W-2 in the input")
	}
	r, err := calc.Compute(in)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

// TestWithholdingEndsThePenalty: Harold's last 4 paychecks withhold enough
// to reach the safe amount (110% of the 2025 tax); the payroll method adds
// the whole extra to box 2, the total tax stays the same, the penalty ends,
// and the card's money moves agree with the same change made by hand.
func TestWithholdingEndsThePenalty(t *testing.T) {
	fx := newFixture(t, owes())
	base := fx.base(t)
	before := Penalty(base.Calc)
	short := Line(base.Calc, "f1040", "ws.es.short")
	if Line(base.Calc, "f1040", "38") != before || before <= 0 || short <= 0 {
		t.Fatalf("the fixture should owe a penalty on line 38: penalty %d, short %d", before, short)
	}
	res := fx.evaluate(t, plan(strategy("w", "s16", map[string]any{"person": "taxpayer"})))
	c := card(t, res, "w")
	if c.Title != "Change Harold's withholding (Form W-4)" || c.Fit.State != "fits" || c.Group != "filing" || c.Notice != payingNotice {
		t.Errorf("card %q fit %+v group %s notice %q", c.Title, c.Fit, c.Group, c.Notice)
	}
	amt := control(t, c, "amount")
	per := (short + 3) / 4
	if amt.Value != per || c.Start != "We started at what brings the year's payments to the safe amount. Slide to change." {
		t.Errorf("start at %d (want %d a paycheck): %q", amt.Value, per, c.Start)
	}
	if c.How != "Ask Brightline Logistics payroll to withhold $"+Num(per)+" more from each of Harold's last 4 paychecks (Form W-4, step 4(c)), Nov 6 to Dec 18. Give payroll a new Form W-4 again in January, or the extra keeps coming out in 2027." {
		t.Errorf("how %q", c.How)
	}
	if d := c.Deadline; d == nil || d.Date != "2026-11-06" || d.DaysLeft != 5 {
		t.Errorf("deadline %+v", d)
	}
	hand := withExtraWithholding(t, base.Input, per*4*100)
	m := c.InPlan
	if m.Tax != 0 || TotalTax(hand) != TotalTax(base.Calc) {
		t.Errorf("a paying move changed the tax: card %d, by hand %d", m.Tax, TotalTax(hand)-TotalTax(base.Calc))
	}
	if m.Withholding != per*4 || m.TakeHome != -per*4 || m.Refund != Net(hand)-Net(base.Calc) || m.Refund != per*4+before || Penalty(hand) != 0 {
		t.Errorf("money moves %+v; by hand refund %+d penalty %d", m, Net(hand)-Net(base.Calc), Penalty(hand))
	}
	if !contains(m.Words, "tax $0", "Harold's paychecks withhold $"+Num(per*4)+" more", "refund +$"+Num(m.Refund), "take-home −$"+Num(per*4), "no cash needed", "penalty −$"+Num(before)) {
		t.Errorf("money words %q", m.Words)
	}
	if c.Headline != "Ends the $"+Num(before)+" penalty" || !strings.HasPrefix(c.Compare, "In this plan it ends the $"+Num(before)+" penalty for paying too little during the year.") ||
		!contains(c.Compare, "An estimated payment of the same $"+Num(per*4)+" on Jan 15, 2027 would lower the penalty by $", "while withholding counts as paid evenly through the year") {
		t.Errorf("headline %q compare %q", c.Headline, c.Compare)
	}
	if len(amt.Stretches) != 0 {
		t.Errorf("a paying move has no tax stretches: %+v", amt.Stretches)
	}
	// the stop where the penalty ends is where the calculator says it ends
	var end *engine.Stop
	for i, s := range amt.Stops {
		if strings.HasSuffix(s.Label, ": ends the penalty") {
			end = &amt.Stops[i]
		}
	}
	if end == nil || end.Kind != "threshold" || amt.QuickPicks[0].Label != "End the penalty" || amt.QuickPicks[0].Amount != end.Amount {
		t.Fatalf("stops %+v quick picks %+v", amt.Stops, amt.QuickPicks)
	}
	if Penalty(withExtraWithholding(t, base.Input, end.Amount*4*100)) != 0 || Penalty(withExtraWithholding(t, base.Input, (end.Amount-1)*4*100)) == 0 {
		t.Errorf("the penalty doesn't end at %d a paycheck", end.Amount)
	}
	// the result column says why the refund grows while the tax doesn't
	r := res.Result
	if r.TaxChange != 0 || r.TakeHome != -per*4 || r.Sentence != "Why the refund grows while your tax stays the same: Harold's last 4 paychecks withhold about $"+Num(per*4)+" more, which comes back to you at filing." {
		t.Errorf("result %+v", r)
	}
	waterfallAddsUp(t, res)
	// the engine's run of the same plan puts the extra on line 25a
	yr, err := fx.eng.Year(fx.ctx, fx.h, fx.year, &engine.PlanRequest{Name: "Max savings", Plan: plan(strategy("w", "s16", map[string]any{"person": "taxpayer"}))})
	if err != nil {
		t.Fatal(err)
	}
	if got := linesOf(yr, "f1040:25a"); got != Line(base.Calc, "f1040", "25a")+per*4 {
		t.Errorf("line 25a %d", got)
	}

	// the catalog suggests it, for the penalty it avoids
	cat := fx.catalog(t)
	found := false
	for _, e := range cat.Suggested {
		if e.Type == "s16" && e.Person == "taxpayer" {
			found = e.Fit.UpTo == before && e.Fit.Reason == "Up to $"+Num(before)+" less penalty for paying too little during the year." && e.Paying
		}
	}
	if !found {
		t.Errorf("S16 isn't suggested for the penalty: %+v", cat.Suggested)
	}
}

// TestPayingInAPlan stacks the paying cards under Harold's 401(k) card on
// the same paychecks: the 401(k) money makes the paychecks withhold less, so
// the withholding card starts higher and can carry less; the cards add up to
// the plan, and the engine's run of the plan gives the same return.
func TestPayingInAPlan(t *testing.T) {
	fx := newFixture(t, owes())
	base := fx.base(t)
	p := plan(
		strategy("k", "s01", map[string]any{"person": "taxpayer"}),
		strategy("w", "s16", map[string]any{"person": "taxpayer"}),
		strategy("e", "s17", map[string]any{}),
		strategy("f", "s14", map[string]any{}),
		strategy("d", "s15", map[string]any{}),
	)
	res := fx.evaluate(t, p)
	waterfallAddsUp(t, res)
	var sum int64
	for _, c := range res.Cards {
		sum += c.InPlan.Tax
	}
	if sum != res.Result.TaxChange {
		t.Errorf("cards add up to %d, the plan changes the tax by %d", sum, res.Result.TaxChange)
	}
	k, w, e := card(t, res, "k"), card(t, res, "w"), card(t, res, "e")
	alone := card(t, fx.evaluate(t, plan(strategy("w", "s16", map[string]any{"person": "taxpayer"}))), "w")
	lost := -k.InPlan.Withholding // what the 401(k) money takes off withholding
	short := Line(base.Calc, "f1040", "ws.es.short")
	amt := control(t, w, "amount")
	if lost <= 0 || amt.Max >= control(t, alone, "amount").Max || amt.Value != min((short+lost+3)/4, amt.Max) {
		t.Errorf("withholding after the 401(k): amount %+v, alone %+v, 401(k) withholds %d less", amt, control(t, alone, "amount"), lost)
	}
	if amt.Value == amt.Max && w.Start != "We started at what Harold's paychecks can carry, keeping $1,000 a paycheck. Slide to change." {
		t.Errorf("start %q", w.Start)
	}
	if w.InPlan.Tax != 0 || e.InPlan.Tax != 0 || w.InPlan.Withholding != control(t, w, "amount").Value*4 {
		t.Errorf("paying cards changed the tax: %+v %+v", w.InPlan, e.InPlan)
	}
	// the payment starts at what is still short after both cards above
	if want := max(0, short+lost-w.InPlan.Withholding); control(t, e, "amount").Value != want {
		t.Errorf("estimated payment after the withholding card: %d, want %d", control(t, e, "amount").Value, want)
	}
	// the plan's penalty is what the engine's own run of the plan shows
	yr, err := fx.eng.Year(fx.ctx, fx.h, fx.year, &engine.PlanRequest{Name: "Max savings", Plan: p})
	if err != nil {
		t.Fatal(err)
	}
	if yr.Totals.TotalTax != res.Result.TotalTax || yr.Key != res.Key {
		t.Errorf("engine run: tax %d key %s, plan %d %s", yr.Totals.TotalTax, yr.Key, res.Result.TotalTax, res.Key)
	}
	if !strings.HasPrefix(w.Headline, "Ends the $") && !strings.HasPrefix(w.Headline, "Lowers the penalty by $") {
		t.Errorf("withholding headline %q", w.Headline)
	}
}

// TestWithholdingFits: no pay stub, no penalty, the last paycheck passed.
func TestWithholdingFits(t *testing.T) {
	fx := newFixture(t, nil)
	env, err := NewEnv(fx.base(t), fx.base(t), engine.PlanBand{})
	if err != nil {
		t.Fatal(err)
	}
	offers := s16Offers(env)
	if len(offers) != 2 || offers[0].Fit != "doesntFit" || !strings.HasPrefix(offers[0].Why, "No penalty expected: withholding and payments reach the safe amount ($") ||
		offers[1].Fit != "doesntFit" || offers[1].Why != "SerieX needs Maria's latest pay stub from Lakeview School District to know the paychecks left (Documents, W-2, Estimate from a pay stub)." {
		t.Errorf("offers %+v", offers)
	}
	// added anyway, it starts at $0 and says why it isn't needed
	c := card(t, fx.evaluate(t, plan(strategy("w", "s16", map[string]any{"person": "taxpayer"}))), "w")
	if c.Fit.State != "fits" || !strings.HasSuffix(c.Fit.Reason, "Withholding more only makes the refund bigger.") || control(t, c, "amount").Value != 0 || c.InPlan.Refund != 0 {
		t.Errorf("not needed: %+v %+v", c.Fit, c.InPlan)
	}
	// Maria has no pay stub
	m := card(t, fx.evaluate(t, plan(strategy("w", "s16", map[string]any{"person": "spouse", "amount": 500}))), "w")
	if m.Fit.State != "doesntFit" || m.InPlan.Refund != 0 || !strings.HasPrefix(m.How, "Add Maria's latest pay stub from Lakeview School District") {
		t.Errorf("no pay stub: %+v %q", m.Fit, m.How)
	}
	// after Harold's last paycheck of 2026
	late := newFixture(t, owes()).at(time.Date(2026, time.December, 20, 9, 0, 0, 0, time.Local))
	l := card(t, late.evaluate(t, plan(strategy("w", "s16", map[string]any{"person": "taxpayer", "amount": 900}))), "w")
	if l.Fit.State != "tooLate" || l.Fit.Reason != "Too late for 2026, try it for 2027. The last 2026 paycheck has passed." || l.InPlan.Refund != 0 ||
		l.How != "No paychecks are left in 2026. To pay more of the 2026 tax now, make an estimated payment by Jan 15, 2027." {
		t.Errorf("too late: %+v %+v %q", l.Fit, l.InPlan, l.How)
	}
	// refusals with their paths
	try := func(params map[string]any) error {
		_, err := Evaluate(fx.ctx, fx.eng, fx.h, fx.year, engine.PlanRequest{Plan: plan(strategy("a", "s16", params))})
		return err
	}
	mustFail(t, try(map[string]any{"amount": -5}), "scenario.strategies.0.params.amount")
	mustFail(t, try(map[string]any{"person": "taxpayer", "document": 999}), "scenario.strategies.0.params.document")
	mustFail(t, try(map[string]any{"person": "taxpayer", "extra": 1}), "scenario.strategies.0.params.extra")
}

// TestWithholdingFollowUp compares the planned extra with box 2 once the
// real W-2 comes.
func TestWithholdingFollowUp(t *testing.T) {
	fx := newFixture(t, owes())
	sid := fx.save(t, "Max savings", plan(strategy("w", "s16", map[string]any{"person": "taxpayer", "amount": 1200})))
	fu, err := FollowUp(fx.ctx, fx.eng, fx.h, fx.year, sid)
	if err != nil {
		t.Fatal(err)
	}
	if len(fu.Items) != 1 || fu.Items[0].Planned != 4800 || fu.Items[0].State != "open" ||
		!strings.HasPrefix(fu.Items[0].Words, "Withholding: planned +$4,800 · Harold's W-2 box 2 shows $24,300 · check box 2 when the real W-2 comes") {
		t.Errorf("follow-up %+v", fu.Items)
	}
}

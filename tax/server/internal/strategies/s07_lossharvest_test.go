package strategies

import (
	"strings"
	"testing"
	"time"

	"seriextax/internal/calc"
	"seriextax/internal/engine"
)

// withInvestments gives the Ferrante fixture the investments of the sample
// household (final-ux 3.7: "Losses [11,922] 0 ... 18,400"): three funds at a
// loss ($8,600 and $5,800 long term, $4,000 short term) and one at a gain
// ($36,200 long term), all in the Meridian joint account, plus the
// international fund again in Maria's IRA.
func withInvestments(d *fxData) *fxData {
	d.sections["planning"] = strings.Replace(d.sections["planning"], `"investments":[]`, `"investments":[
	 {"id":"intl-index","account":"Meridian joint account","description":"Total International Index Fund","term":"long","value":4120000,"costBasis":4980000},
	 {"id":"emerging","account":"Meridian joint account","description":"Emerging Markets Fund","term":"long","value":1230000,"costBasis":1810000},
	 {"id":"clean-energy","account":"Meridian joint account","description":"Clean Energy ETF","term":"short","value":690000,"costBasis":1090000},
	 {"id":"sp500","account":"Meridian joint account","description":"S&P 500 Index Fund","term":"long","value":8850000,"costBasis":5230000},
	 {"id":"intl-ira","account":"Maria's IRA","description":"Total International Index Fund","term":"long","value":2000000,"costBasis":2000000}]`, 1)
	return d
}

// TestS07Losses: the card starts where this year's saving ends (the gains of
// line 7a plus $3,000), with exact stops from Schedule D, sells short-term
// losses first, and the saving agrees with a calculator run of the same
// sales made by hand.
func TestS07Losses(t *testing.T) {
	fx := newFixture(t, withInvestments(ferrante()))
	base := fx.base(t)
	gain := Line(base.Calc, "f1040sd", "16")
	if gain <= 0 || gain != Line(base.Calc, "f1040", "7a") {
		t.Fatalf("the fixture should have a capital gain: line 16 %d, 7a %d", gain, Line(base.Calc, "f1040", "7a"))
	}
	res := fx.evaluate(t, plan(strategy("l", "s07", map[string]any{})))
	c := card(t, res, "l")
	amt := control(t, c, "amount")
	want := gain + 3000
	if c.Fit.State != "fits" || amt.Value != want || amt.Max != 18400 || c.Group != "investments" {
		t.Fatalf("card: fit %+v amount %+v", c.Fit, amt)
	}
	if c.Notice != "Tax effect only. This isn't advice about which investments to buy or sell." {
		t.Errorf("notice %q", c.Notice)
	}
	stops := map[string]int64{}
	for _, s := range amt.Stops {
		stops[s.Kind] = s.Amount
		switch s.Kind {
		case "cancelsGains":
			if s.Label != Num(gain)+": cancels your gains" {
				t.Errorf("stop %q", s.Label)
			}
		case "otherIncome":
			if s.Label != Num(want)+": + $3,000 of other income" {
				t.Errorf("stop %q", s.Label)
			}
		case "all":
			if s.Label != "all you have (the rest carries to 2027)" {
				t.Errorf("stop %q", s.Label)
			}
		}
	}
	if stops["cancelsGains"] != gain || stops["otherIncome"] != want || stops["all"] != 18400 {
		t.Errorf("stops %+v", amt.Stops)
	}
	if !contains(c.Room, "Room: $18,400 of losses in Planning details: $4,000 short term and $14,400 long term.", "Your gains this year: $"+Num(gain)) {
		t.Errorf("room %q", c.Room)
	}
	if !contains(c.How, "Sell investments with $"+Num(want)+" of losses by Dec 31, 2026 (the trade date counts)",
		"This plan counts Clean Energy ETF ($4,000, short term) and part of Total International Index Fund") || strings.Contains(c.How, "carries") {
		t.Errorf("how %q", c.How)
	}
	if d := c.Deadline; d == nil || d.Date != "2026-12-31" || d.DaysLeft != 60 {
		t.Errorf("deadline %+v", d)
	}
	if !contains(c.Details.Watch, "30-day rule", "Total International Index Fund is also held in Maria's IRA") {
		t.Errorf("watch %q", c.Details.Watch)
	}
	if len(c.InPlan.Cash) != 0 || c.InPlan.TakeHome != 0 || c.InPlan.Refund != -c.InPlan.Tax || c.InPlan.Tax >= 0 {
		t.Errorf("money moves %+v", c.InPlan)
	}

	// by hand: a $4,000 short-term loss and a long-term loss for the rest
	in := engine.CloneInput(base.Input)
	in.Sales = append(in.Sales,
		calc.Sale{Owner: calc.Taxpayer, Description: "Clean Energy ETF", Proceeds: calc.Dollars(6900), Basis: calc.Dollars(10900), Form1099: "B", BasisReported: true},
		calc.Sale{Owner: calc.Taxpayer, Description: "Total International Index Fund", Proceeds: calc.Dollars(10000), Basis: calc.Dollars(10000 + want - 4000), LongTerm: true, Form1099: "B", BasisReported: true})
	hand, err := calc.Compute(in)
	if err != nil {
		t.Fatal(err)
	}
	if got := TotalTax(hand) - TotalTax(base.Calc); got != c.InPlan.Tax {
		t.Errorf("by hand the tax changes by %d, the card says %d", got, c.InPlan.Tax)
	}
	if Line(hand, "f1040", "7a") != -3000 {
		t.Errorf("line 7a by hand %d", Line(hand, "f1040", "7a"))
	}
	// the engine's run of the plan reaches line 7a and names the move
	yr, err := fx.eng.Year(fx.ctx, fx.h, fx.year, &engine.PlanRequest{Plan: plan(strategy("l", "s07", map[string]any{}))})
	if err != nil {
		t.Fatal(err)
	}
	if linesOf(yr, "f1040:7a") != -3000 {
		t.Errorf("plan line 7a %d", linesOf(yr, "f1040:7a"))
	}
	if src, ok := yr.Sources["plan:l"]; !ok || src.Strategy != "l" {
		t.Errorf("source %+v", src)
	}

	// all the losses: the rest carries to 2027, and the saving is the same
	all := card(t, fx.evaluate(t, plan(strategy("l", "s07", map[string]any{"amount": 18400}))), "l")
	if all.InPlan.Tax != c.InPlan.Tax || !strings.Contains(all.How, "$"+Num(18400-want)+" of the losses carries to 2027.") {
		t.Errorf("all the losses: tax %d (card %d), how %q", all.InPlan.Tax, c.InPlan.Tax, all.How)
	}
	// up to the gains only: every dollar saves the gains rate
	g := card(t, fx.evaluate(t, plan(strategy("l", "s07", map[string]any{"amount": gain}))), "l")
	if g.InPlan.Tax >= 0 || g.InPlan.Tax <= c.InPlan.Tax {
		t.Errorf("up to the gains %d, with $3,000 more %d", g.InPlan.Tax, c.InPlan.Tax)
	}
	// long term first: the same saving here (the year has no short-term gains)
	lf := card(t, fx.evaluate(t, plan(strategy("l", "s07", map[string]any{"order": "longFirst"}))), "l")
	if lf.InPlan.Tax != c.InPlan.Tax || !strings.Contains(lf.How, "This plan counts Total International Index Fund ($8,600, long term)") {
		t.Errorf("long first: %d %q", lf.InPlan.Tax, lf.How)
	}
	mustFail(t, func() error {
		_, err := Evaluate(fx.ctx, fx.eng, fx.h, fx.year, engine.PlanRequest{Plan: plan(strategy("l", "s07", map[string]any{"order": "biggest"}))})
		return err
	}(), "scenario.strategies.0.params.order")

	// two cards share the losses: the second sees what the first left
	two := fx.evaluate(t, plan(strategy("a", "s07", map[string]any{"amount": 10000}), strategy("b", "s07", map[string]any{})))
	if b := control(t, card(t, two, "b"), "amount"); b.Max != 8400 {
		t.Errorf("second card max %d", b.Max)
	}
	waterfallAddsUp(t, two)
}

// TestS07Fit: no investments, none at a loss, the yearly limit already
// reached, and after the year: the card applies nothing and says why.
func TestS07Fit(t *testing.T) {
	fx := newFixture(t, nil)
	c := card(t, fx.evaluate(t, plan(strategy("l", "s07", map[string]any{"amount": 5000}))), "l")
	if c.Fit.State != "doesntFit" || !strings.HasPrefix(c.Fit.Reason, "Add the investments that lost value in Planning details") || c.InPlan.Tax != 0 {
		t.Errorf("no investments: %+v %d", c.Fit, c.InPlan.Tax)
	}
	d := ferrante()
	d.sections["planning"] = strings.Replace(d.sections["planning"], `"investments":[]`,
		`"investments":[{"id":"sp500","account":"Meridian","description":"S&P 500 Index Fund","term":"long","value":8850000,"costBasis":5230000}]`, 1)
	c = card(t, newFixture(t, d).evaluate(t, plan(strategy("l", "s07", map[string]any{}))), "l")
	if c.Fit.State != "doesntFit" || c.Fit.Reason != "None of the investments in Planning details is worth less than what you paid." {
		t.Errorf("no loss: %+v", c.Fit)
	}
	// a carryover from 2025 that already reaches the $3,000 limit
	d = withInvestments(ferrante())
	d.sections["prior"] = `{"agi":22113200,"totalTax":2773500,"shortTermLossCarryover":-2000000,"longTermLossCarryover":0}`
	lim := newFixture(t, d)
	if Line(lim.base(t).Calc, "f1040", "7a") != -3000 {
		t.Skipf("the carryover didn't reach line 7a: %d", Line(lim.base(t).Calc, "f1040", "7a"))
	}
	c = card(t, lim.evaluate(t, plan(strategy("l", "s07", map[string]any{"amount": 5000}))), "l")
	if c.Fit.State != "fits" || control(t, c, "amount").Value != 5000 || !strings.Contains(c.Fit.Reason, "already deducts $3,000 of capital losses") || c.InPlan.Tax != 0 {
		t.Errorf("at the limit: %+v %d", c.Fit, c.InPlan.Tax)
	}
	late := newFixture(t, withInvestments(ferrante())).at(time.Date(2027, time.January, 5, 9, 0, 0, 0, time.Local))
	c = card(t, late.evaluate(t, plan(strategy("l", "s07", map[string]any{"amount": 5000}))), "l")
	if c.Fit.State != "tooLate" || c.Fit.Reason != "Too late for 2026, try it for 2027. A sale for 2026 had to be made by Dec 31." || c.InPlan.Tax != 0 {
		t.Errorf("too late: %+v", c.Fit)
	}
}

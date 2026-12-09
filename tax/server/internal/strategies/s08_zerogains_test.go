package strategies

import (
	"strings"
	"testing"

	"seriextax/internal/calc"
	"seriextax/internal/engine"
)

// TestS08GainsAtZero: the retirees' taxable income is under the 0% limit, so
// their $25,000 long-term gain is taken with no tax; with a bigger gain the
// slider ends at the room under the limit, which the calculator confirms.
func TestS08GainsAtZero(t *testing.T) {
	fx := newFixture(t, retirees())
	base := fx.base(t)
	ti := base.Calc.Summary.TaxableIncome
	if ti >= 98900 {
		t.Fatalf("taxable income %d", ti)
	}
	res := fx.evaluate(t, plan(strategy("g", "s08", map[string]any{})))
	c := card(t, res, "g")
	amt := control(t, c, "amount")
	if c.Fit.State != "fits" || amt.Value != 25000 || amt.Max != 25000 || c.InPlan.Tax != 0 || c.Headline != "No change in tax" || c.Group != "investments" {
		t.Fatalf("card: %+v %+v tax %d %q", c.Fit, amt, c.InPlan.Tax, c.Headline)
	}
	if c.Fit.Reason != "Takes $25,000 of gains at 0%: a later sale has that much less gain to tax." || c.Start != "We started at all the long-term gains in Planning details. Slide to change." {
		t.Errorf("reason %q start %q", c.Fit.Reason, c.Start)
	}
	if !contains(c.Room, "Room: $98,900 limit for the 0% rate − $"+Num(ti)+" taxable income = $"+Num(98900-ti)+" of gains at 0%.", "Long-term gains in Planning details: $25,000.") {
		t.Errorf("room %q", c.Room)
	}
	if !contains(c.How, "Sell investments with $25,000 of long-term gains by Dec 31, 2026", "This plan counts Dividend Growth Fund ($25,000, long term).") {
		t.Errorf("how %q", c.How)
	}
	yr, err := fx.eng.Year(fx.ctx, fx.h, fx.year, &engine.PlanRequest{Plan: plan(strategy("g", "s08", map[string]any{}))})
	if err != nil {
		t.Fatal(err)
	}
	if linesOf(yr, "f1040:7a") != 25000 || yr.Totals.TotalTax != base.Calc.Summary.TotalTax {
		t.Errorf("plan 7a %d tax %d", linesOf(yr, "f1040:7a"), yr.Totals.TotalTax)
	}
	if !strings.Contains(c.Details.Watch, "Medicare premiums are set from income two years earlier") {
		t.Errorf("watch %q", c.Details.Watch)
	}

	// a $70,000 gain: the slider ends at the room under the limit; one step
	// past it the gain is taxed, at it it isn't
	d := retirees()
	d.sections["planning"] = strings.Replace(d.sections["planning"], `"value":6000000,"costBasis":3500000`, `"value":10500000,"costBasis":3500000`, 1)
	fx2 := newFixture(t, d)
	big := card(t, fx2.evaluate(t, plan(strategy("g", "s08", map[string]any{}))), "g")
	room := 98900 - ti
	ba := control(t, big, "amount")
	if ba.Max != room || ba.Value != room || big.InPlan.Tax != 0 || big.Start != "We started at all the room under the 0% limit. Slide to change." {
		t.Errorf("big gain: %+v tax %d %q", ba, big.InPlan.Tax, big.Start)
	}
	at := func(x int64) int64 {
		in := engine.CloneInput(fx2.base(t).Input)
		in.Sales = append(in.Sales, calc.Sale{Owner: calc.Taxpayer, Proceeds: calc.Dollars(x), LongTerm: true, Form1099: "B", BasisReported: true})
		r, err := calc.Compute(in)
		if err != nil {
			t.Fatal(err)
		}
		return TotalTax(r)
	}
	if at(room) != TotalTax(fx2.base(t).Calc) || at(room+100) <= at(room) {
		t.Errorf("the room %d isn't where the 0%% rate ends: %d %d", room, at(room), at(room+100))
	}
}

// TestS08Fit: the Ferrante household is over the limit (the design's words).
func TestS08Fit(t *testing.T) {
	fx := newFixture(t, withInvestments(ferrante()))
	ti := fx.base(t).Calc.Summary.TaxableIncome
	cat := fx.catalog(t)
	found := false
	for _, e := range cat.DoesntFit {
		if e.Type == "s08" {
			found = true
			if want := "Your taxable income ($" + Num(ti) + ") is above where the 0% rate ends ($98,900)."; e.Fit.Reason != want {
				t.Errorf("reason %q, want %q", e.Fit.Reason, want)
			}
		}
	}
	if !found {
		t.Error("S08 isn't in Doesn't fit you")
	}
	c := card(t, fx.evaluate(t, plan(strategy("g", "s08", map[string]any{"amount": 5000}))), "g")
	if c.Fit.State != "doesntFit" || c.InPlan.Tax != 0 || c.How != "" {
		t.Errorf("card %+v tax %d how %q", c.Fit, c.InPlan.Tax, c.How)
	}
}

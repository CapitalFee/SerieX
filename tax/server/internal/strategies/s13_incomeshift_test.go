package strategies

import (
	"strings"
	"testing"
	"time"

	"seriextax/internal/calc"
	"seriextax/internal/engine"
)

// TestS13Bonus: $10,000 of Harold's pay moved to January leaves his 2026
// W-2 (boxes 1, 3 and 5, with the 22% flat withholding and the Social
// Security and Medicare tax on it) and joins his 2027 W-2. Both years agree
// with calculator runs by hand, and the card says both years.
func TestS13Bonus(t *testing.T) {
	fx := newFixture(t, nil)
	base := fx.base(t)
	res := fx.evaluate(t, plan(strategy("i", "s13", map[string]any{"kind": "bonus", "person": "taxpayer", "amount": 10000})))
	c := card(t, res, "i")
	if c.Title != "Move Harold's bonus to 2027" || c.Group != "timing" || c.Fit.State != "fits" || control(t, c, "amount").Max != 152000 {
		t.Fatalf("card %q %+v %+v", c.Title, c.Fit, control(t, c, "amount"))
	}
	in := engine.CloneInput(base.Input)
	for i := range in.W2s {
		if in.W2s[i].Employer == "Brightline Logistics" {
			w := &in.W2s[i]
			w.Wages.Cents -= 1000000
			w.MedicareWages.Cents -= 1000000
			w.SSWages.Cents -= 1000000
			w.FedWithheld.Cents -= 220000
			w.SSTax.Cents -= 62000
			w.MedicareTax.Cents -= 14500
		}
	}
	hand, err := calc.Compute(in)
	if err != nil {
		t.Fatal(err)
	}
	if got := TotalTax(hand) - TotalTax(base.Calc); got != c.InPlan.Tax || got >= 0 {
		t.Errorf("2026 tax by hand %d, card %d", got, c.InPlan.Tax)
	}
	if got := Net(hand) - Net(base.Calc); got != c.InPlan.Refund {
		t.Errorf("2026 refund by hand %d, card %d", got, c.InPlan.Refund)
	}
	n := engine.CloneInput(base.Input)
	n.Year = 2027
	n0, _ := calc.Compute(n)
	for i := range n.W2s {
		if n.W2s[i].Employer == "Brightline Logistics" {
			w := &n.W2s[i]
			w.Wages.Cents += 1000000
			w.MedicareWages.Cents += 1000000
			w.SSWages.Cents += 1000000
			w.FedWithheld.Cents += 220000
			w.SSTax.Cents += 62000
			w.MedicareTax.Cents += 14500
		}
	}
	n1, _ := calc.Compute(n)
	tw := c.TwoYears
	if tw == nil || tw.Next != TotalTax(n1)-TotalTax(n0) || tw.Next <= 0 {
		t.Fatalf("two years %+v (2027 by hand %d)", tw, TotalTax(n1)-TotalTax(n0))
	}
	if want := "2026 tax " + Signed(tw.This) + "; 2027 tax about " + Signed(tw.Next); c.Headline != want {
		t.Errorf("headline %q, want %q", c.Headline, want)
	}
	if !contains(c.How, "Ask the employer, before it is paid, to pay $10,000 of Harold's bonus in January 2027 instead of December.") ||
		!strings.Contains(c.Details.Watch, "Your employer must agree to pay the bonus in January.") {
		t.Errorf("how %q watch %q", c.How, c.Details.Watch)
	}
	if d := c.Deadline; d == nil || d.Words != "Dec 31, before it is paid · 60 days left" {
		t.Errorf("deadline %+v", d)
	}
	waterfallAddsUp(t, res)
}

// TestS13WhatIfBonus: a December bonus tried as a "what if" is moved first:
// the plan's 2026 tax comes back to your return's.
func TestS13WhatIfBonus(t *testing.T) {
	fx := newFixture(t, nil)
	base := fx.base(t)
	res := fx.evaluate(t, plan(
		strategy("w", "s19", map[string]any{"kind": "wages", "person": "taxpayer", "amount": 500000, "label": "December bonus", "date": "2026-12-18"}),
		strategy("i", "s13", map[string]any{"kind": "bonus", "person": "taxpayer", "amount": 5000})))
	if res.Result.TotalTax != TotalTax(base.Calc) {
		t.Errorf("plan tax %d, your return %d", res.Result.TotalTax, TotalTax(base.Calc))
	}
	c := card(t, res, "i")
	if c.InPlan.Withholding != 0 || c.InPlan.Refund != -c.InPlan.Tax || c.TwoYears == nil || c.TwoYears.Next <= 0 {
		t.Errorf("moved what-if bonus: %+v %+v", c.InPlan, c.TwoYears)
	}
	waterfallAddsUp(t, res)
}

// TestS13Business: invoices of Ana's studio paid in January leave 2026's
// Schedule C line 1 and join 2027's.
func TestS13Business(t *testing.T) {
	fx := newFixture(t, freelancer())
	base := fx.base(t)
	res := fx.evaluate(t, plan(strategy("i", "s13", map[string]any{"kind": "business", "amount": 8000})))
	c := card(t, res, "i")
	if c.Title != "Move your business income to 2027" || c.Fit.State != "fits" || c.InPlan.Tax >= 0 || c.TwoYears == nil || c.TwoYears.Next <= 0 {
		t.Fatalf("card %q %+v %+v", c.Title, c.Fit, c.TwoYears)
	}
	yr, err := fx.eng.Year(fx.ctx, fx.h, fx.year, &engine.PlanRequest{Plan: plan(strategy("i", "s13", map[string]any{"kind": "business", "amount": 8000}))})
	if err != nil {
		t.Fatal(err)
	}
	if got, was := linesOf(yr, "f1040sc@taxpayer:1"), linesOf(base.Result, "f1040sc@taxpayer:1"); got != was-8000 {
		t.Errorf("Schedule C line 1 %d, was %d", got, was)
	}
	if !strings.Contains(c.Details.Watch, "Only for a business on the cash method") {
		t.Errorf("watch %q", c.Details.Watch)
	}
	// the default kind for a business owner without wages is business
	env, err := NewEnv(base, base, engine.PlanBand{})
	if err != nil {
		t.Fatal(err)
	}
	if o := Lookup("s13").Offers(env)[0]; o.Params.(s13Params).Kind != "business" || o.Fit != "fits" {
		t.Errorf("offer %+v", o)
	}
}

// TestS13Sale: gains taken by a card above (S08) move to January.
func TestS13Sale(t *testing.T) {
	fx := newFixture(t, retirees())
	res := fx.evaluate(t, plan(strategy("g", "s08", map[string]any{}), strategy("i", "s13", map[string]any{"kind": "sale", "amount": 10000})))
	c := card(t, res, "i")
	if c.Title != "Move a sale to 2027" || c.Fit.State != "fits" || control(t, c, "amount").Max != 25000 || c.TwoYears == nil {
		t.Fatalf("card %q %+v", c.Title, c.Fit)
	}
	yr, err := fx.eng.Year(fx.ctx, fx.h, fx.year, &engine.PlanRequest{Plan: plan(strategy("g", "s08", map[string]any{}), strategy("i", "s13", map[string]any{"kind": "sale", "amount": 10000}))})
	if err != nil {
		t.Fatal(err)
	}
	if linesOf(yr, "f1040:7a") != 15000 {
		t.Errorf("line 7a %d", linesOf(yr, "f1040:7a"))
	}
	// without a planned sale it doesn't fit
	none := card(t, fx.evaluate(t, plan(strategy("i", "s13", map[string]any{"kind": "sale", "amount": 1000}))), "i")
	if none.Fit.State != "doesntFit" || !strings.HasPrefix(none.Fit.Reason, "No planned sale with a gain is in this plan") || none.InPlan.Tax != 0 || none.TwoYears != nil {
		t.Errorf("no sale: %+v", none.Fit)
	}
	mustFail(t, func() error {
		_, err := Evaluate(fx.ctx, fx.eng, fx.h, fx.year, engine.PlanRequest{Plan: plan(strategy("i", "s13", map[string]any{"kind": "lottery"}))})
		return err
	}(), "scenario.strategies.0.params.kind")
	late := newFixture(t, nil).at(time.Date(2027, time.January, 4, 9, 0, 0, 0, time.Local))
	if c := card(t, late.evaluate(t, plan(strategy("i", "s13", map[string]any{"amount": 1000}))), "i"); c.Fit.State != "tooLate" || c.InPlan.Tax != 0 {
		t.Errorf("too late: %+v", c.Fit)
	}
}

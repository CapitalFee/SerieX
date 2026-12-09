package strategies

import (
	"strings"
	"testing"

	"seriextax/internal/calc"
	"seriextax/internal/engine"
)

// youngFamily is a married couple with two children under 13 in day care
// ($11,000 in 2026), both working, with no workplace dependent care account
// yet (no W-2 box 10).
func youngFamily() *fxData {
	return &fxData{
		people: `{
 "taxpayer": {"firstName":"Dana","lastName":"Reyes","birthDate":"1990-04-08","idKind":"ssn"},
 "spouse": {"firstName":"Sam","lastName":"Reyes","birthDate":"1991-11-23","idKind":"ssn"},
 "dependents": [
  {"id":"ava","firstName":"Ava","lastName":"Reyes","birthDate":"2019-06-14","idKind":"ssn","relationship":"daughter","citizenship":"usCitizen"},
  {"id":"ben","firstName":"Ben","lastName":"Reyes","birthDate":"2022-02-03","idKind":"ssn","relationship":"son","citizenship":"usCitizen"}
 ]}`,
		now: designDay,
		sections: map[string]string{
			"profile": `{"married": true, "filingStatus": "mfj",
			 "address": {"street":"88 N Russell St","apt":"","city":"Portland","state":"OR","zip":"97227","country":"","province":"","postalCode":""},
			 "dependents": [{"person":"ava","monthsLivedWithYou":12,"livedInUs":true},{"person":"ben","monthsLivedWithYou":12,"livedInUs":true}],
			 "digitalAssets": false, "deduction": "auto"}`,
			"childcare": `{"providers":[{"id":"p1","name":"Little Oaks Day Care","address":"12 NE Going St, Portland, OR 97211","ein":"93-7654321","taxExempt":false,"amountPaid":1100000}],
			 "persons":[{"person":"ava","disabledOver12":false,"amount":550000},{"person":"ben","disabledOver12":false,"amount":550000}]}`,
		},
		docs: []fxDoc{
			{"w2", "W-2 Cascade Health", "taxpayer", `{"status":"paper","issuerName":"Cascade Health","issuerTin":"93-2223334",
			  "box1":9800000,"box2":980000,"box3":9800000,"box4":607600,"box5":9800000,"box6":142100}`},
			{"w2", "W-2 Rose City Schools", "spouse", `{"status":"paper","issuerName":"Rose City Schools","issuerTin":"93-4445556",
			  "box1":5600000,"box2":420000,"box3":5600000,"box4":347200,"box5":5600000,"box6":81200}`},
		},
	}
}

// with2441 figures an input with more box 10 money on its first W-2 and
// returns Form 2441 line 21 (the most that can be excluded) and Form 1040
// line 1e (the taxable benefits).
func with2441(t *testing.T, in calc.Input, cents int64) (l21, l1e int64) {
	t.Helper()
	in = engine.CloneInput(in)
	in.W2s[0].DependentCare.Cents += cents
	r, err := calc.Compute(in)
	if err != nil {
		t.Fatal(err)
	}
	return Line(r, "f2441", "21"), Line(r, "f1040", "1e")
}

// TestDependentCareLimit checks careLimit against the calculator's own Form
// 2441 line 21. On a joint return box 10 money over the limit is already in
// box 1 (Instructions for Form 2441, line 12), so line 1e stays empty; on a
// separate return the lower limit makes the rest taxable.
func TestDependentCareLimit(t *testing.T) {
	fx := newFixture(t, youngFamily())
	base := fx.base(t)
	if l21, l1e := with2441(t, base.Input, 800000); careLimit(2026, false).Dollars != 7500 || l21 != 7500 || l1e != 0 {
		t.Errorf("2026 joint: limit %d, line 21 %d, line 1e %d", careLimit(2026, false).Dollars, l21, l1e)
	}
	sep := engine.CloneInput(base.Work.Separate.Taxpayer)
	sep.CreditForms.ChildCare.SpouseEarnedIncome = calc.Dollars(56000)
	if l21, l1e := with2441(t, sep, 400000); careLimit(2026, true).Dollars != 3750 || l21 != 3750 || l1e != 250 {
		t.Errorf("2026 separate: limit %d, line 21 %d, line 1e %d", careLimit(2026, true).Dollars, l21, l1e)
	}
	old := engine.CloneInput(base.Input)
	old.Year = 2025
	if l21, _ := with2441(t, old, 100000); careLimit(2025, false).Dollars != 5000 || l21 != 5000 {
		t.Errorf("2025: limit %d, line 21 %d", careLimit(2025, false).Dollars, l21)
	}
}

// TestDependentCareAccount: too late for a year under way; for 2027, chosen
// at open enrollment, the account takes $7,500 out of Dana's pay and the
// credit shrinks, as the calculator says with the same change made by hand.
func TestDependentCareAccount(t *testing.T) {
	fx := newFixture(t, youngFamily())
	c := card(t, fx.evaluate(t, plan(strategy("d", "s18", map[string]any{"amount": 5000}))), "d")
	if c.Fit.State != "tooLate" || c.Fit.Reason != "Too late for 2026, try it for 2027. Dependent care account money is chosen at open enrollment, before the year starts." ||
		c.InPlan.Tax != 0 || c.Group != "health" {
		t.Errorf("2026: %+v %+v", c.Fit, c.InPlan)
	}
	ferr := card(t, newFixture(t, nil).evaluate(t, plan(strategy("d", "s18", map[string]any{}))), "d")
	if ferr.Fit.State != "doesntFit" || !strings.HasPrefix(ferr.Fit.Reason, "No 2026 care costs for a child under 13") {
		t.Errorf("Ferrante: %+v", ferr.Fit)
	}

	if _, err := fx.eng.StartNextYear(fx.ctx, fx.h, 2026, engine.NextYearRequest{RaisePercent: 0}); err != nil {
		t.Fatal(err)
	}
	base, err := fx.eng.Prepare(fx.ctx, fx.h, 2027, nil)
	if err != nil {
		t.Fatal(err)
	}
	res, err := Evaluate(fx.ctx, fx.eng, fx.h, 2027, engine.PlanRequest{Name: "2027 idea", Plan: plan(strategy("d", "s18", map[string]any{"person": "taxpayer"}))})
	if err != nil {
		t.Fatal(err)
	}
	c = card(t, res, "d")
	amt := control(t, c, "amount")
	if c.Title != "Use Dana's dependent care account at work" || c.Fit.State != "fits" || amt.Value != 7500 || amt.Max != 7500 ||
		c.Room != "Room: $7,500 limit for 2027 − $0 already on the W-2s (box 10) = $7,500, up to the care costs in Details ($11,000)." ||
		c.Start != "We started at all the room: the limit or your care costs, whichever is less. Slide to change." {
		t.Errorf("2027 card %q fit %+v amount %+v room %q", c.Title, c.Fit, amt, c.Room)
	}
	if d := c.Deadline; d == nil || d.Date != "2026-12-31" || d.DaysLeft != 60 || d.Words != "Dec 31, at open enrollment, before 2027 starts · 60 days left" {
		t.Errorf("deadline %+v", d)
	}
	// the same change by hand: out of boxes 1, 3 and 5, into box 10, with
	// 6.2% and 1.45% less Social Security and Medicare tax
	in := engine.CloneInput(base.Input)
	i := -1
	for j, w := range in.W2s {
		if w.Employer == "Cascade Health" {
			i = j
		}
	}
	if i < 0 {
		t.Fatalf("no Cascade Health W-2 in 2027: %+v", in.W2s)
	}
	w := &in.W2s[i]
	w.Wages.Cents -= 750000
	w.SSWages.Cents -= 750000
	w.MedicareWages.Cents -= 750000
	w.SSTax.Cents -= 46500
	w.MedicareTax.Cents -= 10875
	w.DependentCare.Cents += 750000
	hand, err := calc.Compute(in)
	if err != nil {
		t.Fatal(err)
	}
	m := c.InPlan
	if m.Tax != TotalTax(hand)-TotalTax(base.Calc) || m.Refund != Net(hand)-Net(base.Calc) || m.TakeHome != Dollars(-750000+46500+10875) || m.Withholding != 0 {
		t.Errorf("money moves %+v; by hand tax %+d refund %+d", m, TotalTax(hand)-TotalTax(base.Calc), Net(hand)-Net(base.Calc))
	}
	creditBefore, creditAfter := Line(base.Calc, "f1040s3", "2"), Line(hand, "f1040s3", "2")
	if creditAfter >= creditBefore {
		t.Fatalf("the credit should shrink: %d to %d", creditBefore, creditAfter)
	}
	saved := TotalTax(base.Calc) - TotalTax(hand) + creditBefore - creditAfter
	if !strings.HasPrefix(c.Compare, "The account saves $"+Num(saved)+" of income tax, but the child and dependent care credit falls by $"+Num(creditBefore-creditAfter)+" (from $"+Num(creditBefore)+" to $"+Num(creditAfter)+")") ||
		!strings.Contains(c.Compare, "It also saves about $574 of Social Security and Medicare tax, in take-home pay.") {
		t.Errorf("compare %q", c.Compare)
	}
	// for this family the 34% credit beats the account on income tax, but
	// the Social Security and Medicare tax saved tips it the other way
	if d := TotalTax(hand) - TotalTax(base.Calc); d <= 0 || d >= 574 ||
		!strings.Contains(c.Compare, "For income tax alone the credit is worth $"+Num(d)+" more here; with the Social Security and Medicare tax saved, the account still comes out about $"+Num(574-d)+" ahead.") {
		t.Errorf("the credit against the account: tax %+d, compare %q", d, c.Compare)
	}
	if !contains(m.Words, "Dana's paycheck withholding stays the same", "take-home −$6,926") || res.Result.TakeHomeWords != "$6,926 less take-home ($7,500 more into Dana's dependent care account)" {
		t.Errorf("money words %q take-home %q", m.Words, res.Result.TakeHomeWords)
	}
	if Line(hand, "f2441", "25") != 7500 || Line(hand, "f1040", "1e") != 0 {
		t.Errorf("Form 2441 line 25 %d, line 1e %d", Line(hand, "f2441", "25"), Line(hand, "f1040", "1e"))
	}
	waterfallAddsUp(t, res)
	// two cards share the household limit: Sam's after Dana's has no room
	two, err := Evaluate(fx.ctx, fx.eng, fx.h, 2027, engine.PlanRequest{Name: "2027 idea", Plan: plan(
		strategy("d", "s18", map[string]any{"person": "taxpayer", "amount": 5000}), strategy("s", "s18", map[string]any{"person": "spouse"}))})
	if err != nil {
		t.Fatal(err)
	}
	if s := card(t, two, "s"); control(t, s, "amount").Value != 2500 || s.Title != "Use Sam's dependent care account at work" {
		t.Errorf("Sam after Dana: %+v", control(t, s, "amount"))
	}
	// refusals
	_, err = Evaluate(fx.ctx, fx.eng, fx.h, 2027, engine.PlanRequest{Plan: plan(strategy("d", "s18", map[string]any{"person": "taxpayer", "document": 424242}))})
	mustFail(t, err, "scenario.strategies.0.params.document")
}

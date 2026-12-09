package strategies

import (
	"strings"
	"testing"

	"seriextax/internal/calc"
	"seriextax/internal/engine"
)

// employee is a single filer covered by a workplace plan whose income sits
// in the IRA deduction phase-out: Sam Lee, born 1990, $85,000 of wages.
func employee() *fxData {
	return &fxData{
		people: `{"taxpayer":{"firstName":"Sam","lastName":"Lee","birthDate":"1990-06-01","idKind":"ssn"},"spouse":null,"dependents":[]}`,
		now:    designDay,
		sections: map[string]string{
			"profile": `{"married": false, "filingStatus": "single", "digitalAssets": false, "deduction": "auto",
			 "address": {"street":"9 Main St","apt":"","city":"Salem","state":"OR","zip":"97301","country":"","province":"","postalCode":""}}`,
		},
		docs: []fxDoc{{"w2", "W-2 Cascade Mills", "taxpayer", `{"status":"paper","issuerName":"Cascade Mills","issuerTin":"91-7654321",
			"box1":8500000,"box2":900000,"box3":8500000,"box4":527000,"box5":8500000,"box6":123250,"box12":[{"code":"D","amount":200000}],"retirementPlan":true}`}},
	}
}

// Sam is covered at work with $85,000 of income: 2026 deduction range
// $81,000 to $91,000, so 7,500 x (91,000 - 85,000) / 10,000 = $4,500 can be
// deducted. The calculator places "the deductible part" stop there, and the
// card starts at it.
func TestS03DeductiblePart(t *testing.T) {
	fx := newFixture(t, employee())
	res := fx.evaluate(t, plan(strategy("i", "s03", map[string]any{})))
	c := card(t, res, "i")
	amt := control(t, c, "amount")
	if c.Title != "Put money in your traditional IRA" || amt.Value != 4500 || amt.Max != 7500 || c.Start != "We started at the part that can be deducted. Slide to change." {
		t.Errorf("card %q amount %+v start %q", c.Title, amt, c.Start)
	}
	var part *engine.Stop
	for i, s := range amt.Stops {
		if strings.HasSuffix(s.Label, ": the deductible part") {
			part = &amt.Stops[i]
		}
	}
	if part == nil || part.Amount != 4500 || part.Label != "4,500: the deductible part" {
		t.Fatalf("stops %+v", amt.Stops)
	}
	if !strings.Contains(c.Room, "Only $4,500 can be deducted: you have a workplace plan, and the deduction shrinks between $81,000 and $91,000 of income.") {
		t.Errorf("room %q", c.Room)
	}
	// saved: the tax on $4,500 less, checked with the calculator by hand
	base := fx.base(t)
	in := engine.CloneInput(base.Input)
	in.Adjustments.IRA = append(in.Adjustments.IRA, calc.IRAContribution{Owner: calc.Taxpayer, Traditional: calc.Dollars(4500)})
	hand, err := calc.Compute(in)
	if err != nil {
		t.Fatal(err)
	}
	if got := TotalTax(hand) - TotalTax(base.Calc); got != c.InPlan.Tax || got >= 0 {
		t.Errorf("by hand %d, card %d", got, c.InPlan.Tax)
	}
	if len(c.InPlan.Cash) != 1 || c.InPlan.Cash[0].Words != "$4,500 by Apr 15, 2027" || !c.FilingTime {
		t.Errorf("cash %+v", c.InPlan.Cash)
	}
	// past the deductible part each dollar saves nothing more
	last := amt.Stretches[len(amt.Stretches)-1]
	if last.From != 4500 || last.CentsPerDollar != 0 {
		t.Errorf("stretches %+v", amt.Stretches)
	}
}

// For the Ferrante household nothing can be deducted, which the catalog
// says in numbers; in a plan, Maria's after-tax money still makes part of
// her IRA payout tax-free, with Form 8606 given an estimated Dec 31 value.
func TestS03NoDeduction(t *testing.T) {
	fx := newFixture(t, nil)
	c := card(t, fx.evaluate(t, plan(strategy("i", "s03", map[string]any{"person": "spouse"}))), "i")
	if c.Fit.State != "fits" || !strings.Contains(c.Fit.Reason, "No deduction at your income: both of you have a workplace plan and your income is over $149,000.") ||
		!strings.Contains(c.Fit.Reason, "makes part of Maria's IRA payout this year tax-free (Form 8606)") {
		t.Errorf("fit %+v", c.Fit)
	}
	if !strings.Contains(c.Details.Watch, "this plan counts $37,000 (Dec 31, 2025 in Planning details, less this year's payouts)") {
		t.Errorf("watch %q", c.Details.Watch)
	}
	// $8,600 of after-tax money against $37,000 + $8,000: about 19% of the
	// $8,000 payout is tax-free, a small saving, not the whole payout
	if c.InPlan.Tax >= 0 || c.InPlan.Tax < -500 {
		t.Errorf("saving %d", c.InPlan.Tax)
	}
	// Harold has no payout: nothing can be deducted, so it doesn't fit
	h := card(t, fx.evaluate(t, plan(strategy("i", "s03", map[string]any{"person": "taxpayer"}))), "i")
	if h.Fit.State != "doesntFit" || h.InPlan.Tax != 0 {
		t.Errorf("Harold: %+v %d", h.Fit, h.InPlan.Tax)
	}
}

// S02 moves before-tax money to Roth money: it costs tax now, and stacked
// under S01 it includes S01's extra money.
func TestS02RothShare(t *testing.T) {
	fx := newFixture(t, nil)
	alone := card(t, fx.evaluate(t, plan(strategy("r", "s02", map[string]any{"person": "taxpayer", "share": 100}))), "r")
	if alone.Fit.State != "fits" || alone.InPlan.Tax <= 0 || !strings.HasPrefix(alone.Headline, "Costs $") || alone.InPlan.Withholding <= 0 {
		t.Errorf("Roth share alone: %+v %q", alone.InPlan, alone.Headline)
	}
	// 4 paychecks of $384.62 of 401(k) money: $1,538.48 becomes Roth money
	if !strings.Contains(alone.Room, "Harold's paychecks left put $1,538.48 before tax into the 401(k).") {
		t.Errorf("room %q", alone.Room)
	}
	stacked := fx.evaluate(t, plan(strategy("k", "s01", map[string]any{"person": "taxpayer"}), strategy("r", "s02", map[string]any{"person": "taxpayer", "share": 100})))
	r := card(t, stacked, "r")
	if !strings.Contains(r.Room, "$16,038.48") || r.InPlan.Tax <= alone.InPlan.Tax {
		t.Errorf("stacked under the 401(k) card: %q %+v", r.Room, r.InPlan)
	}
	waterfallAddsUp(t, stacked)
	if half := card(t, fx.evaluate(t, plan(strategy("r", "s02", map[string]any{"person": "taxpayer", "share": 50}))), "r"); half.InPlan.Tax >= alone.InPlan.Tax || half.InPlan.Tax <= 0 {
		t.Errorf("half %d, all %d", half.InPlan.Tax, alone.InPlan.Tax)
	}
}

// Stops the calculator places are found to the dollar, not the slider's
// step: Sam at $90,240 can deduct 7,500 x (91,000 - 90,240) / 10,000 = $570
// (rounded up to $10), and the stop, the card's start and Schedule 1 line 20
// all say 570, although the slider moves in $50 steps here.
func TestS03DeductiblePartToTheDollar(t *testing.T) {
	d := employee()
	d.docs[0].data = strings.Replace(d.docs[0].data, `"box1":8500000`, `"box1":9024000`, 1)
	fx := newFixture(t, d)
	if agi := fx.base(t).Calc.Summary.AGI; agi != 90240 {
		t.Fatalf("income %d", agi)
	}
	c := card(t, fx.evaluate(t, plan(strategy("i", "s03", map[string]any{}))), "i")
	amt := control(t, c, "amount")
	found := false
	for _, s := range amt.Stops {
		found = found || (s.Amount == 570 && s.Label == "570: the deductible part")
	}
	if !found || amt.Value != 570 || amt.Step != 50 {
		t.Errorf("stops %+v value %d step %d", amt.Stops, amt.Value, amt.Step)
	}
	yr, err := fx.eng.Year(fx.ctx, fx.h, 2026, &engine.PlanRequest{Plan: plan(strategy("i", "s03", map[string]any{"amount": 571}))})
	if err != nil {
		t.Fatal(err)
	}
	if got := linesOf(yr, "f1040s1:20"); got != 570 {
		t.Errorf("Schedule 1 line 20 for $571 put in: %d", got)
	}
}

// S02 for IRA money: the Ferrantes' income for the Roth IRA limit, $242,251,
// is inside the $242,000 to $252,000 range, so a Roth IRA takes
// 8,600 x (252,000 - 242,251) / 10,000 = $8,384.14, rounded up to $8,390
// (Publication 590-A, Worksheet 2-2), and the card moves that much.
func TestS02RothIRALimit(t *testing.T) {
	fx := newFixture(t, nil)
	res := fx.evaluate(t, plan(strategy("i", "s03", map[string]any{"person": "spouse"}), strategy("r", "s02", map[string]any{"person": "spouse", "account": "ira"})))
	r := card(t, res, "r")
	if r.Fit.State != "fits" || r.Room != "A Roth IRA allows $8,390 for 2026 at your income: the limit shrinks between $242,000 and $252,000. So $8,390 of the IRA money can be Roth money." ||
		r.How != "Put $8,390 of Maria's IRA money for 2026 in a Roth IRA instead, by Apr 15, 2027." {
		t.Errorf("card %+v room %q how %q", r.Fit, r.Room, r.How)
	}
	if agi := fx.base(t).Calc.Summary.AGI; agi != 242251 || rothLimit(8600, agi, Phase{Start: 242000, Width: 10000}) != 8390 {
		t.Errorf("income %d, Roth limit %d", agi, rothLimit(8600, agi, Phase{Start: 242000, Width: 10000}))
	}
	for _, c := range []struct{ magi, want int64 }{{241000, 8600}, {242000, 8600}, {251990, 200}, {252000, 0}, {247000, 4300}} {
		if got := rothLimit(8600, c.magi, Phase{Start: 242000, Width: 10000}); got != c.want {
			t.Errorf("Roth limit at %d: %d, want %d", c.magi, got, c.want)
		}
	}
	waterfallAddsUp(t, res)
}

// Rules and sources name the document, link to it and spell out short
// forms: the 2026 Roth IRA range from Notice 2025-67, the 2027 estimate from
// the Internal Revenue Code section, linked to that section.
func TestRuleSources(t *testing.T) {
	a26, err := AmountsFor(2026)
	if err != nil {
		t.Fatal(err)
	}
	if s := a26.RothJoint.Source(); s != "Notice 2025-67, pp. 4-5; Internal Revenue Code section 408A(c)(3)" || a26.RothJoint.URL != "https://www.irs.gov/pub/irs-drop/n-25-67.pdf" {
		t.Errorf("2026 Roth IRA source %q %q", s, a26.RothJoint.URL)
	}
	if s := a26.HSACatchUp.Source(); strings.Contains(s, "IRC") || strings.Contains(s, "sec. ") {
		t.Errorf("2026 HSA source %q", s)
	}
	a27, err := AmountsFor(2027)
	if err != nil {
		t.Fatal(err)
	}
	for name, l := range map[string]Limit{"Roth IRA range": a27.RothJoint.Limit, "giving from an IRA": a27.QCD} {
		if !strings.HasPrefix(l.Title, "Internal Revenue Code section 408") || !strings.HasPrefix(l.URL, "https://uscode.house.gov/view.xhtml?req=granuleid:USC-prelim-title26-section408") ||
			strings.Contains(l.URL, " ") {
			t.Errorf("2027 %s: %+v", name, l)
		}
	}
	if l := a27.Deferral; !strings.Contains(l.URL, "section402") || l.At != "section 402(g)(4)" {
		t.Errorf("2027 deferral limit source %+v", l)
	}
}

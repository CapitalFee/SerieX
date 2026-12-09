package strategies

import (
	"encoding/json"
	"strings"
	"testing"

	"seriextax/internal/engine"
	"seriextax/internal/model"
)

func TestFilingComparisonKeepsNetRefundableCredits(t *testing.T) {
	d := apart()
	delete(d.sections, "itemized")
	for i := range d.docs {
		var body map[string]any
		json.Unmarshal([]byte(d.docs[i].data), &body)
		body["box1"] = 2000000
		body["box3"] = 2000000
		body["box5"] = 2000000
		b, _ := json.Marshal(body)
		d.docs[i].data = string(b)
	}
	fx := newFixture(t, d)
	cmp, err := compareFiling(fx.ctx, fx.base(t))
	if err != nil {
		t.Fatal(err)
	}
	sep, ok := cmp.way("mfs")
	if !ok {
		t.Fatal("separate comparison vanished when credits exceeded tax")
	}
	if sep.tax >= 0 {
		t.Fatalf("fixture must have net refundable credits, got %d", sep.tax)
	}
	c := card(t, fx.evaluate(t, plan(strategy("filing", "s14", map[string]any{}))), "filing")
	if !strings.Contains(c.How, "−$") || strings.Contains(c.Headline, "Only the joint return") {
		t.Fatalf("net credit not shown honestly: %q / %q", c.Headline, c.How)
	}
}

func TestFilingHeadOfHouseholdLastSixMonthsAndSharedItems(t *testing.T) {
	d := apart()
	d.sections["profile"] = strings.Replace(d.sections["profile"], `"livedApartAllYear": true`, `"livedApartLast6Months": true`, 1)
	d.docs = append(d.docs, fxDoc{"1099int", "Joint bank", "joint", `{"status":"paper","issuerName":"Bank","box1":1000000}`})
	fx := newFixture(t, d)
	cmp, err := compareFiling(fx.ctx, fx.base(t))
	if err != nil {
		t.Fatal(err)
	}
	hoh, ok := cmp.way("hoh")
	if !ok {
		t.Fatal("last six months answer did not allow head of household comparison")
	}
	sec, err := fx.h.Section(fx.ctx, fx.year, "profile")
	if err != nil {
		t.Fatal(err)
	}
	var pr model.Profile
	json.Unmarshal(sec.Data, &pr)
	pr.FilingStatus = "hoh"
	data, _ := json.Marshal(pr)
	if _, err = fx.h.PutSection(fx.ctx, fx.year, "profile", sec.Rev, data); err != nil {
		t.Fatal(err)
	}
	r := fx.base(t)
	if r.Calc.Summary.TotalTax-r.Calc.Summary.RefundableCredits != hoh.returns[0].tax {
		t.Errorf("head-of-household return disagrees with comparison: got %d, comparison %d", s14NetTax(r.Calc), hoh.returns[0].tax)
	}
	if len(r.Input.Interest) != 1 || r.Input.Interest[0].Interest.Cents != 500000 {
		t.Errorf("joint interest is not split: %+v", r.Input.Interest)
	}
}

func TestSeparateComparisonRequiresSpousesPapers(t *testing.T) {
	d := lee()
	d.sections["profile"] = strings.Replace(d.sections["profile"], `"mfj"`, `"mfs"`, 1)
	d.docs = d.docs[:1]
	fx := newFixture(t, d)
	c := card(t, fx.evaluate(t, plan(strategy("filing", "s14", map[string]any{}))), "filing")
	if c.Fit.State != "doesntFit" || !strings.Contains(c.Fit.Reason, "Add your spouse's income") || c.FilingTime {
		t.Fatalf("missing spouse income treated as zero: %+v", c)
	}
}

func TestAssignedChildIsOnlyOnSpousesSeparateReturn(t *testing.T) {
	d := apart()
	d.sections["profile"] = strings.Replace(d.sections["profile"], `"mfj"`, `"mfs"`, 1)
	d.sections["profile"] = strings.Replace(d.sections["profile"], `"person":"mia"`, `"person":"mia","notClaimed":true,"claimedBySpouse":true`, 1)
	fx := newFixture(t, d)
	r := fx.base(t)
	if len(r.Input.Dependents) != 0 {
		t.Fatal("child assigned to spouse is still claimed on taxpayer return")
	}
	sep := r.Work.SeparateReturns(map[string]string{"mia": "spouse"})
	if len(sep.Spouse.Dependents) != 1 || len(sep.Taxpayer.Dependents) != 0 {
		t.Fatal("assignment was lost in separate comparison")
	}
	cmp, err := compareFiling(fx.ctx, r)
	if err != nil {
		t.Fatal(err)
	}
	jointData := apart()
	joint := newFixture(t, jointData).base(t)
	if cmp.joint.tax != s14NetTax(joint.Calc) {
		t.Errorf("joint comparison lost the child: got %d want %d", cmp.joint.tax, s14NetTax(joint.Calc))
	}
}

func TestZeroRateGainsFollowCardsAbove(t *testing.T) {
	d := retirees()
	d.docs[0].data = strings.Replace(d.docs[0].data, `"box1":4000000,"box2a":4000000`, `"box1":10000000,"box2a":10000000`, 1)
	fx := newFixture(t, d)
	before := card(t, fx.evaluate(t, plan(strategy("gains", "s08", map[string]any{}))), "gains")
	if before.Fit.State != "doesntFit" {
		t.Fatal("fixture must start above 0% limit")
	}
	p := plan(strategy("giving", "s11", map[string]any{"person": "taxpayer", "amount": 50000, "replaceCash": false}), strategy("gains", "s08", map[string]any{"amount": 1000}))
	after := card(t, fx.evaluate(t, p), "gains")
	if after.Fit.State != "fits" || control(t, after, "amount").Value != 1000 {
		t.Fatalf("gains ignored deduction above: %+v", after)
	}
	yr, err := fx.eng.Year(fx.ctx, fx.h, fx.year, &engine.PlanRequest{Plan: p})
	if err != nil {
		t.Fatal(err)
	}
	if yr.Totals.TaxableIncome > 98900 {
		t.Errorf("gains exceeded zero-rate threshold: %d", yr.Totals.TaxableIncome)
	}
}

func TestNextYearIncludesPlannedGiftsWithoutCurrentGift(t *testing.T) {
	d := ferrante()
	delete(d.sections, "charity")
	fx := newFixture(t, d)
	n, err := NextYearOf(fx.ctx, mustEnv(t, fx))
	if err != nil {
		t.Fatal(err)
	}
	if n.Input.Itemized.Charity.Cash50.Cents != 170000 {
		t.Fatalf("next year lost gifts planned each year: %+v", n.Input.Itemized.Charity)
	}
}

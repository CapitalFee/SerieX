package strategies

import (
	"encoding/json"
	"strings"
	"testing"

	"seriextax/internal/apperr"
	"seriextax/internal/calc"
	"seriextax/internal/engine"
	"seriextax/internal/model"
)

// lee is a married couple with equal pay, where Jordan paid $50,000 of
// medical costs (Details, itemized, 0.01% the taxpayer's share). Filing
// separately, Jordan's medical costs clear a much lower floor (7.5% of
// Jordan's income only), and Alex must itemize too because Jordan does.
func lee() *fxData {
	return &fxData{
		people: `{
 "taxpayer": {"firstName":"Alex","lastName":"Lee","birthDate":"1975-05-05","idKind":"ssn"},
 "spouse": {"firstName":"Jordan","lastName":"Lee","birthDate":"1977-08-19","idKind":"ssn"},
 "dependents": []}`,
		now: designDay,
		sections: map[string]string{
			"profile": `{"married": true, "filingStatus": "mfj",
			 "address": {"street":"3510 SE Hawthorne Blvd","apt":"","city":"Portland","state":"OR","zip":"97214","country":"","province":"","postalCode":""},
			 "digitalAssets": false, "deduction": "auto"}`,
			"itemized": `{"medicalExpenses": 5000000, "taxpayerShare": 0.01}`,
		},
		docs: []fxDoc{
			{"w2", "W-2 Willamette Engineering", "taxpayer", `{"status":"paper","issuerName":"Willamette Engineering","issuerTin":"93-1112223",
			  "box1":10000000,"box2":1200000,"box3":10000000,"box4":620000,"box5":10000000,"box6":145000,
			  "states":[{"state":"OR","employerStateId":"","stateWages":10000000,"stateTax":700000,"localWages":0,"localTax":0,"locality":""}]}`},
			{"w2", "W-2 Hawthorne Clinic", "spouse", `{"status":"paper","issuerName":"Hawthorne Clinic","issuerTin":"93-3334445",
			  "box1":10000000,"box2":1200000,"box3":10000000,"box4":620000,"box5":10000000,"box6":145000,
			  "states":[{"state":"OR","employerStateId":"","stateWages":10000000,"stateTax":700000,"localWages":0,"localTax":0,"locality":""}]}`},
		},
	}
}

// apart is the Lee couple living apart all year: their daughter Mia lives
// with Alex, who pays more than half the cost of the home, so Alex may file
// as head of household while Jordan files separately.
func apart() *fxData {
	d := lee()
	d.people = `{
 "taxpayer": {"firstName":"Alex","lastName":"Lee","birthDate":"1975-05-05","idKind":"ssn"},
 "spouse": {"firstName":"Jordan","lastName":"Lee","birthDate":"1977-08-19","idKind":"ssn"},
 "dependents": [{"id":"mia","firstName":"Mia","lastName":"Lee","birthDate":"2015-03-09","idKind":"ssn","relationship":"daughter","citizenship":"usCitizen"}]}`
	d.sections["profile"] = `{"married": true, "filingStatus": "mfj", "livedApartAllYear": true, "paidOverHalfHomeCost": true,
	 "address": {"street":"3510 SE Hawthorne Blvd","apt":"","city":"Portland","state":"OR","zip":"97214","country":"","province":"","postalCode":""},
	 "dependents": [{"person":"mia","monthsLivedWithYou":12,"livedInUs":true}],
	 "digitalAssets": false, "deduction": "auto"}`
	delete(d.sections, "itemized")
	return d
}

func compute(t *testing.T, in calc.Input) *calc.Result {
	t.Helper()
	r, err := calc.Compute(in)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

// bestSeparate works out, independently of the card, the cheapest legal
// way to file separately: every split of the children, and only the ways to
// deduct the law allows (both itemize, or both take the standard deduction).
// mixed reports whether the calculator, left alone, would let one spouse
// itemize while the other takes the standard deduction.
func bestSeparate(t *testing.T, base *engine.Run, kids []string) (best int64, mixed bool) {
	t.Helper()
	net := func(r *calc.Result) int64 { return r.Summary.TotalTax - r.Summary.RefundableCredits }
	best = -1
	take := func(v int64) {
		if best < 0 || v < best {
			best = v
		}
	}
	for mask := 0; mask < 1<<len(kids); mask++ {
		split := map[string]string{}
		for i, k := range kids {
			split[k] = "taxpayer"
			if mask&(1<<i) != 0 {
				split[k] = "spouse"
			}
		}
		sep := base.Work.SeparateReturns(split)
		tp, sp := compute(t, sep.Taxpayer), compute(t, sep.Spouse)
		if tp.Summary.DeductionKind == sp.Summary.DeductionKind {
			take(net(tp) + net(sp))
			continue
		}
		mixed = true
		a, b := engine.CloneInput(sep.Taxpayer), engine.CloneInput(sep.Spouse)
		a.SpouseItemizes, b.SpouseItemizes = true, true
		take(net(compute(t, a)) + net(compute(t, b)))
		std := func(in calc.Input) *calc.Result {
			in = engine.CloneInput(in)
			in.Itemized = calc.ItemizedItems{Charity: calc.CharityItems{Cash50: in.Itemized.Charity.Cash50, NotForLine12f: in.Itemized.Charity.NotForLine12f}}
			return compute(t, in)
		}
		if x, y := std(sep.Taxpayer), std(sep.Spouse); x.Summary.DeductionKind == "standard" && y.Summary.DeductionKind == "standard" {
			take(net(x) + net(y))
		}
	}
	return best, mixed
}

// TestFilingJointWins: for the Ferrante household filing jointly costs
// less. Left alone the calculator would itemize on Harold's separate return
// and take the standard deduction on Maria's, which the law doesn't allow:
// the card compares with the cheapest legal way.
func TestFilingJointWins(t *testing.T) {
	fx := newFixture(t, nil)
	base := fx.base(t)
	res := fx.evaluate(t, plan(strategy("f", "s14", map[string]any{})))
	c := card(t, res, "f")
	joint := base.Calc.Summary.TotalTax - base.Calc.Summary.RefundableCredits
	sep, mixed := bestSeparate(t, base, []string{"leo", "sofia"})
	if !mixed {
		t.Fatal("the fixture should make one separate return itemize and the other not")
	}
	diff := sep - joint
	if diff <= 0 || c.Headline != "Filing separately costs $"+Num(diff)+" more for this household" || c.Fit.State != "fits" || c.Group != "filing" {
		t.Errorf("headline %q fit %+v (separate %d, joint %d)", c.Headline, c.Fit, sep, joint)
	}
	if !contains(c.How, "Joint return: $"+Num(joint)+".", "Separate returns: Harold $", " = $"+Num(sep)+" (both take the standard deduction; Harold claims Leo and Sofia)",
		"Your return already files as married filing jointly, the way that costs the least.") || c.FilingTime {
		t.Errorf("how %q filing time %v", c.How, c.FilingTime)
	}
	if c.Room != s14Rules || c.InPlan.Tax != 0 || c.InPlan.Words != "joint $"+Num(joint)+" · separate $"+Num(sep) || res.Result.TaxChange != 0 {
		t.Errorf("room %q money %+v", c.Room, c.InPlan)
	}
	if d := c.Deadline; d == nil || d.Date != "2027-04-15" {
		t.Errorf("deadline %+v", d)
	}
	waterfallAddsUp(t, res)
	// "Use on the return" has nothing to change
	sid := fx.save(t, "Max savings", plan(strategy("f", "s14", map[string]any{})))
	_, err := DidIt(fx.ctx, fx.eng, fx.h, fx.year, sid, engine.DidItRequest{Strategy: "f"})
	if ae := apperr.As(err); ae == nil || ae.Status != 409 || !strings.Contains(ae.Message, "Your return already files as married filing jointly, which costs the least.") {
		t.Errorf("did it: %v", err)
	}
	fu, err := FollowUp(fx.ctx, fx.eng, fx.h, fx.year, sid)
	if err != nil {
		t.Fatal(err)
	}
	if len(fu.Items) != 1 || fu.Items[0].State != "done" || fu.Items[0].Words != "Filing status: your return files as married filing jointly · filing separately costs $"+Num(diff)+" more for this household ✓" {
		t.Errorf("follow-up %+v", fu.Items)
	}
	_, err = Evaluate(fx.ctx, fx.eng, fx.h, fx.year, engine.PlanRequest{Plan: plan(strategy("a", "s14", map[string]any{"status": "mfs"}))})
	mustFail(t, err, "scenario.strategies.0.params.status")
}

// TestFilingSeparateWins: for the Lee couple filing separately costs less,
// with both returns itemizing; "Use on the return" sets married filing
// separately, and the return is then Alex's separate return.
func TestFilingSeparateWins(t *testing.T) {
	fx := newFixture(t, lee())
	base := fx.base(t)
	joint := base.Calc.Summary.TotalTax - base.Calc.Summary.RefundableCredits
	sep, mixed := bestSeparate(t, base, nil)
	if !mixed || sep >= joint {
		t.Fatalf("separate %d against joint %d (mixed %v)", sep, joint, mixed)
	}
	c := card(t, fx.evaluate(t, plan(strategy("f", "s14", map[string]any{}))), "f")
	if c.Headline != "Filing separately saves $"+Num(joint-sep)+" for this household" || !c.FilingTime ||
		!contains(c.How, " = $"+Num(sep)+" (both itemize, because one of you must when the other does)", "Use on the return to file as married filing separately.") {
		t.Errorf("headline %q how %q", c.Headline, c.How)
	}
	sid := fx.save(t, "Separate", plan(strategy("f", "s14", map[string]any{})))
	out, err := DidIt(fx.ctx, fx.eng, fx.h, fx.year, sid, engine.DidItRequest{Strategy: "f"})
	if err != nil {
		t.Fatal(err)
	}
	if out.Section != model.SectionProfile || out.Words != "Set in Details: Filing status: married filing separately (People and filing status) (From plan Separate, added Nov 1, 2026)" {
		t.Errorf("did it %+v", out)
	}
	sec, err := fx.h.Section(fx.ctx, fx.year, model.SectionProfile)
	if err != nil {
		t.Fatal(err)
	}
	var pr model.Profile
	if err := json.Unmarshal(sec.Data, &pr); err != nil {
		t.Fatal(err)
	}
	if pr.FilingStatus != "mfs" || !pr.SpouseItemizes || pr.Address.City != "Portland" {
		t.Errorf("profile %+v", pr)
	}
	// the return is now Alex's separate return, which itemizes
	now := fx.base(t)
	alex := now.Calc.Summary.TotalTax - now.Calc.Summary.RefundableCredits
	if now.Input.FilingStatus != "mfs" || now.Calc.Summary.DeductionKind != "itemized" || alex <= 0 || alex >= sep {
		t.Errorf("Alex's return: status %s deduction %s tax %d", now.Input.FilingStatus, now.Calc.Summary.DeductionKind, alex)
	}
	// filing separately now, the card compares with filing jointly the other way round
	c = card(t, fx.evaluate(t, plan(strategy("f", "s14", map[string]any{}))), "f")
	if c.FilingTime || c.Headline != "Filing separately saves $"+Num(joint-sep)+" for this household" ||
		!contains(c.How, "Joint return: $"+Num(joint)+".", "Your return already files as married filing separately, the way that costs the least.") {
		t.Errorf("after: headline %q how %q", c.Headline, c.How)
	}
}

// TestFilingHeadOfHousehold: a married taxpayer who lived apart all year,
// kept up the home of their child and paid over half its cost may file as
// head of household; the card figures that way too.
func TestFilingHeadOfHousehold(t *testing.T) {
	fx := newFixture(t, apart())
	base := fx.base(t)
	sep := base.Work.SeparateReturns(map[string]string{"mia": "taxpayer"})
	tp := engine.CloneInput(sep.Taxpayer)
	tp.FilingStatus, tp.Spouse = "hoh", nil
	h := compute(t, tp)
	j := compute(t, sep.Spouse)
	hoh := h.Summary.TotalTax - h.Summary.RefundableCredits
	jordan := j.Summary.TotalTax - j.Summary.RefundableCredits
	c := card(t, fx.evaluate(t, plan(strategy("f", "s14", map[string]any{}))), "f")
	want := "Head of household and a separate return: Alex as head of household $" + Num(hoh) + " + Jordan $" + Num(jordan) + " = $" + Num(hoh+jordan)
	if !strings.Contains(c.How, want) || !strings.Contains(c.InPlan.Words, " · head of household $"+Num(hoh+jordan)) {
		t.Errorf("how %q (want %q)", c.How, want)
	}
}

// TestFilingFits: a single filer has nothing to compare; a community
// property state is named on the card.
func TestFilingFits(t *testing.T) {
	single := newFixture(t, freelancer())
	c := card(t, single.evaluate(t, plan(strategy("f", "s14", map[string]any{}))), "f")
	if c.Fit.State != "doesntFit" || c.Fit.Reason != "Filing jointly or separately is for married couples, and People has no spouse." || c.InPlan.Tax != 0 {
		t.Errorf("single: %+v", c.Fit)
	}
	d := ferrante()
	d.sections["profile"] = strings.Replace(d.sections["profile"], `"state":"OR","zip":"97202"`, `"state":"WA","zip":"98101"`, 1)
	wa := newFixture(t, d)
	c = card(t, wa.evaluate(t, plan(strategy("f", "s14", map[string]any{}))), "f")
	if c.Notice != "In Washington, separate returns split income by state rules that SerieX doesn't cover." ||
		!strings.Contains(c.Details.Watch, "The comparison splits each item by whose it is, so check it with the state's rules.") {
		t.Errorf("community property: notice %q watch %q", c.Notice, c.Details.Watch)
	}
}

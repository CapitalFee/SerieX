package strategies

import (
	"strings"
	"testing"
	"time"

	"seriextax/internal/calc"
	"seriextax/internal/engine"
)

// withBill adds unpaid bills to the fixture's Planning details.
func withBill(d *fxData, bills string) *fxData {
	d.sections["planning"] = strings.Replace(d.sections["planning"], `"unpaidBills":[]`, `"unpaidBills":[`+bills+`]`, 1)
	return d
}

// itemizing gives the Ferrante fixture a larger mortgage ($20,000 of
// interest), so it itemizes in 2026 and in a copy of 2026 for 2027.
func itemizing(d *fxData) *fxData {
	for i, doc := range d.docs {
		if doc.kind == "1098" {
			d.docs[i].data = strings.Replace(doc.data, `"box1":840000`, `"box1":2000000`, 1)
		}
	}
	return d
}

const propertyBill = `{"kind":"propertyTax","description":"Rest of the 2026-27 property tax bill","amount":280000,"dueDate":"2027-02-15"}`

// TestS12PayEarly: on a return that itemizes in both years, paying the
// property tax bill due in February before Dec 31 lowers 2026 tax and raises
// 2027 tax by about as much; both years agree with calculator runs by hand.
func TestS12PayEarly(t *testing.T) {
	fx := newFixture(t, withBill(itemizing(ferrante()), propertyBill))
	base := fx.base(t)
	if !itemizes(base.Calc) {
		t.Fatalf("the fixture should itemize: %+v", base.Calc.Summary)
	}
	res := fx.evaluate(t, plan(strategy("p", "s12", map[string]any{})))
	c := card(t, res, "p")
	if c.Title != "Pay the rest of the property tax bill now" || c.Group != "timing" || c.Fit.State != "fits" || c.Fit.Reason != "" || control(t, c, "amount").Value != 2800 {
		t.Fatalf("card %q %+v", c.Title, c.Fit)
	}
	if !contains(c.How, "Pay $2,800 of property tax by Dec 31, 2026 (Rest of the 2026-27 property tax bill, due Feb 15, 2027)") {
		t.Errorf("how %q", c.How)
	}
	if !contains(c.Room, "Room: $2,800 of property tax bills already issued (Planning details).", "State and local taxes count up to $40,400 in 2026; yours are $21,100 so far.") {
		t.Errorf("room %q", c.Room)
	}
	in := engine.CloneInput(base.Input)
	in.Itemized.RealEstateTax.Cents += 280000
	hand, err := calc.Compute(in)
	if err != nil {
		t.Fatal(err)
	}
	if got := TotalTax(hand) - TotalTax(base.Calc); got != c.InPlan.Tax || got >= 0 {
		t.Errorf("2026 by hand %d, card %d", got, c.InPlan.Tax)
	}
	n := engine.CloneInput(base.Input)
	n.Year = 2027
	n0, _ := calc.Compute(n)
	n.Itemized.RealEstateTax.Cents -= 280000
	n1, _ := calc.Compute(n)
	tw := c.TwoYears
	if tw == nil || tw.Next != TotalTax(n1)-TotalTax(n0) || tw.Next <= 0 || tw.This != c.InPlan.Tax {
		t.Fatalf("two years %+v (2027 by hand %d)", tw, TotalTax(n1)-TotalTax(n0))
	}
	if !contains(tw.Words, "(itemized deductions rise from $", "(itemized deductions fall from $") {
		t.Errorf("words %q", tw.Words)
	}
	if len(c.InPlan.Cash) != 1 || c.InPlan.Cash[0].Words != "$2,800 by Dec 31, 2026" {
		t.Errorf("cash %+v", c.InPlan.Cash)
	}
	yr, err := fx.eng.Year(fx.ctx, fx.h, fx.year, &engine.PlanRequest{Plan: plan(strategy("p", "s12", map[string]any{}))})
	if err != nil {
		t.Fatal(err)
	}
	if got, was := linesOf(yr, "f1040sa:5b"), linesOf(base.Result, "f1040sa:5b"); got != was+2800 {
		t.Errorf("Schedule A line 5b %d, was %d", got, was)
	}
	waterfallAddsUp(t, res)
}

// TestS12StandardBothYears: the Ferrante household takes the standard
// deduction in both years, so the bill alone changes nothing; the card says
// it helps only when itemizing wins.
func TestS12StandardBothYears(t *testing.T) {
	fx := newFixture(t, withBill(ferrante(), propertyBill))
	base := fx.base(t)
	c := card(t, fx.evaluate(t, plan(strategy("p", "s12", map[string]any{}))), "p")
	want := "Helps only when itemizing wins: itemizing $" + Num(base.Calc.Summary.ItemizedDeductions) + " against $" + Num(base.Calc.Summary.Deduction) + " now."
	if c.Fit.State != "fits" || c.Fit.Reason != want || c.InPlan.Tax != 0 {
		t.Errorf("fit %+v (want %q) tax %d", c.Fit, want, c.InPlan.Tax)
	}
	if tw := c.TwoYears; tw == nil || tw.This != 0 || tw.Next != 0 || c.Headline != "No change in tax in 2026 or 2027" ||
		!strings.Contains(tw.Words, "(the standard deduction still wins: itemizing $") || !strings.Contains(tw.Words, "(2027 takes the standard deduction either way)") {
		t.Errorf("two years %+v %q", tw, c.Headline)
	}
	// the catalog lists it with its reason, and doesn't suggest it
	cat := fx.catalog(t)
	for _, e := range cat.Suggested {
		if e.Type == "s12" {
			t.Errorf("suggested: %+v", e)
		}
	}
}

// TestS12AtTheLimit: state and local taxes already over the $40,400 limit:
// more property tax counts for nothing.
func TestS12AtTheLimit(t *testing.T) {
	d := withBill(itemizing(ferrante()), propertyBill)
	d.sections["itemized"] = `{"stateIncomeTax":2500000}`
	fx := newFixture(t, d)
	if v, _ := LineOf(fx.base(t).Calc, "f1040sa", "", "5d"); v <= 40400 {
		t.Fatalf("state and local taxes %d", v)
	}
	c := card(t, fx.evaluate(t, plan(strategy("p", "s12", map[string]any{}))), "p")
	if c.InPlan.Tax != 0 || c.TwoYears == nil || !strings.Contains(c.TwoYears.Words, "(state and local taxes are already at the limit)") {
		t.Errorf("at the limit: %d %+v", c.InPlan.Tax, c.TwoYears)
	}
}

// TestS12Kinds: one card per kind of bill; a medical bill counts above 7.5%
// of income; a bill due this year doesn't move out of next year; the state
// payment doesn't fit with sales tax; "other" bills and no bills don't fit.
func TestS12Kinds(t *testing.T) {
	fx := newFixture(t, withBill(itemizing(ferrante()), propertyBill+`,
	 {"kind":"medical","description":"Knee surgery","amount":2500000,"dueDate":"2027-01-20"},
	 {"kind":"stateTax","description":"Oregon estimated payment","amount":150000,"dueDate":"2026-12-15"},
	 {"kind":"other","description":"Something","amount":10000,"dueDate":"2027-01-10"}`))
	base := fx.base(t)
	env, err := NewEnv(base, base, engine.PlanBand{})
	if err != nil {
		t.Fatal(err)
	}
	var kinds []string
	for _, o := range Lookup("s12").Offers(env) {
		kinds = append(kinds, o.Params.(s12Params).Kind)
	}
	if strings.Join(kinds, ",") != "propertyTax,stateTax,medical" {
		t.Errorf("offers %v", kinds)
	}
	med := card(t, fx.evaluate(t, plan(strategy("m", "s12", map[string]any{"kind": "medical"}))), "m")
	floor := base.Calc.Summary.AGI * 75 / 1000
	if med.Title != "Pay the medical bill now" || med.InPlan.Tax >= 0 || !strings.Contains(med.Room, "Medical bills count above 7.5% of income ($"+Num(floor)) {
		t.Errorf("medical: %q %d %q", med.Title, med.InPlan.Tax, med.Room)
	}
	// due Dec 15, 2026: paid this year anyway, so next year doesn't change
	st := card(t, fx.evaluate(t, plan(strategy("s", "s12", map[string]any{"kind": "stateTax"}))), "s")
	if st.Title != "Pay the January state tax payment now" || st.InPlan.Tax >= 0 || st.TwoYears != nil {
		t.Errorf("state tax: %q %d %+v", st.Title, st.InPlan.Tax, st.TwoYears)
	}
	other := card(t, fx.evaluate(t, plan(strategy("o", "s12", map[string]any{"kind": "other", "amount": 100}))), "o")
	if other.Fit.State != "doesntFit" || other.InPlan.Tax != 0 || !strings.Contains(other.Fit.Reason, "can't tell where an other bill goes") {
		t.Errorf("other: %+v", other.Fit)
	}
	none := card(t, newFixture(t, nil).evaluate(t, plan(strategy("p", "s12", map[string]any{}))), "p")
	if none.Fit.State != "doesntFit" || none.Fit.Reason != "Add bills already issued but not paid in Planning details to try this." {
		t.Errorf("no bills: %+v", none.Fit)
	}
	mustFail(t, func() error {
		_, err := Evaluate(fx.ctx, fx.eng, fx.h, fx.year, engine.PlanRequest{Plan: plan(strategy("p", "s12", map[string]any{"kind": "rent"}))})
		return err
	}(), "scenario.strategies.0.params.kind")
	late := newFixture(t, withBill(ferrante(), propertyBill)).at(time.Date(2027, time.January, 3, 9, 0, 0, 0, time.Local))
	if c := card(t, late.evaluate(t, plan(strategy("p", "s12", map[string]any{}))), "p"); c.Fit.State != "tooLate" || c.InPlan.Tax != 0 {
		t.Errorf("too late: %+v", c.Fit)
	}
}

package strategies

import (
	"strings"
	"testing"
	"time"

	"seriextax/internal/calc"
	"seriextax/internal/engine"
)

// retirees is a joint return of two retirees in Columbus, Ohio: Rosa (74 in
// 2026) takes her required withdrawal of $18,868 from her IRA ($481,134 on
// Dec 31, 2025) and a $40,000 pension; Tom (71, 70½ on Feb 20, 2026) has an
// IRA too; both get Social Security. They give $3,000 to the food bank in
// December, plan $3,000 of gifts each year, hold a fund with a $25,000 gain,
// and have the second half of the property tax bill ($2,400, due Feb 28,
// 2027) already issued. Their taxable income is under the 0% limit for
// gains.
func retirees() *fxData {
	return &fxData{
		people: `{"taxpayer":{"firstName":"Rosa","lastName":"Alvarez","birthDate":"1952-04-10","idKind":"ssn"},
		 "spouse":{"firstName":"Tom","lastName":"Alvarez","birthDate":"1955-08-20","idKind":"ssn"},"dependents":[]}`,
		now: designDay,
		sections: map[string]string{
			"profile": `{"married": true, "filingStatus": "mfj", "digitalAssets": false, "deduction": "auto",
			 "address": {"street":"85 E Gay St","apt":"","city":"Columbus","state":"OH","zip":"43215","country":"","province":"","postalCode":""}}`,
			"charity": `{"gifts": [
			 {"id":"g1","organization":"Mid-Ohio Food Collective","date":"2026-04-02","kind":"cash","amount":50000},
			 {"id":"g2","organization":"Mid-Ohio Food Collective","date":"2026-12-15","kind":"cash","amount":300000}]}`,
			"itemized": `{"realEstateTax":480000,"stateIncomeTax":120000}`,
			"planning": `{"chosenPlan":"","takeHomeFloor":0,
			 "investments":[{"id":"dg","account":"Fidelity joint","description":"Dividend Growth Fund","term":"long","value":6000000,"costBasis":3500000}],
			 "retirementBalances":[{"person":"taxpayer","kind":"traditionalIra","balance":48113400},{"person":"spouse","kind":"traditionalIra","balance":12000000}],
			 "priorSocialSecurityWages":[],"plannedGifts":300000,
			 "unpaidBills":[{"kind":"propertyTax","description":"Second half of the 2026 property tax","amount":240000,"dueDate":"2027-02-28"}],"stepsDone":{}}`,
		},
		docs: []fxDoc{
			{"1099r", "1099-R Ohio Public Employees Retirement System", "taxpayer", `{"status":"paper","issuerName":"Ohio Public Employees Retirement System","issuerTin":"31-1234567",
			  "box1":4000000,"box2a":4000000,"box4":400000,"box7":["7"],"iraSepSimple":false}`},
			{"1099r", "1099-R Fidelity IRA", "taxpayer", `{"status":"paper","issuerName":"Fidelity Investments","issuerTin":"04-3523567",
			  "box1":1886800,"box2a":1886800,"box4":188700,"box7":["7"],"iraSepSimple":true}`},
			{"ssa1099", "SSA-1099 Rosa", "taxpayer", `{"status":"paper","box3":2800000,"box5":2800000}`},
			{"ssa1099", "SSA-1099 Tom", "spouse", `{"status":"paper","box3":2200000,"box5":2200000}`},
			{"1099int", "1099-INT Buckeye Savings", "joint", `{"status":"paper","issuerName":"Buckeye Savings","box1":320000}`},
		},
	}
}

// TestS11GiftFromIRA: Rosa's gift from her IRA comes out of her required
// withdrawal (line 4b falls), replaces the December gift to the food bank,
// and agrees with a calculator run of the same change by hand.
func TestS11GiftFromIRA(t *testing.T) {
	fx := newFixture(t, retirees())
	base := fx.base(t)
	res := fx.evaluate(t, plan(strategy("q", "s11", map[string]any{"person": "taxpayer"})))
	c := card(t, res, "q")
	amt := control(t, c, "amount")
	if c.Fit.State != "fits" || c.Title != "Give from Rosa's IRA to charity" || amt.Value != 3000 || amt.Max != 111000 || c.Group != "giving" {
		t.Fatalf("card %q fit %+v amount %+v", c.Title, c.Fit, amt)
	}
	if !contains(c.How, "send $3,000 straight to the charity by Dec 31, 2026", "takes the place of $3,000 of the cash gifts", "required withdrawal for 2026: $18,868") {
		t.Errorf("how %q", c.How)
	}
	if !contains(c.Room, "up to $111,000 a year", "Rosa's traditional IRAs held $481,134 on Dec 31, 2025", "can carry the gift, so line 4b falls") {
		t.Errorf("room %q", c.Room)
	}
	stops := map[string]int64{}
	for _, s := range amt.Stops {
		stops[s.Label] = s.Amount
	}
	if stops["18,868: the required withdrawal, all of this year's payouts"] != 18868 || stops["3,000: the cash gifts still to come"] != 3000 {
		t.Errorf("stops %+v", amt.Stops)
	}
	// by hand: $3,000 of the IRA payout is a gift (4b falls) and the cash gift of Dec 15 goes
	in := engine.CloneInput(base.Input)
	for i := range in.Retirement {
		if in.Retirement[i].IRA {
			in.Retirement[i].QCD = calc.Dollars(3000)
		}
	}
	in.Itemized.Charity.Cash50.Cents -= 300000
	hand, err := calc.Compute(in)
	if err != nil {
		t.Fatal(err)
	}
	if got := TotalTax(hand) - TotalTax(base.Calc); got != c.InPlan.Tax || got >= 0 {
		t.Errorf("by hand %d, card %d", got, c.InPlan.Tax)
	}
	yr, err := fx.eng.Year(fx.ctx, fx.h, fx.year, &engine.PlanRequest{Plan: plan(strategy("q", "s11", map[string]any{"person": "taxpayer"}))})
	if err != nil {
		t.Fatal(err)
	}
	if got, was := linesOf(yr, "f1040:4b"), linesOf(base.Result, "f1040:4b"); got != was-3000 {
		t.Errorf("line 4b %d, was %d", got, was)
	}
	// on top of the gifts: 4b still falls, the cash gift stays
	extra := card(t, fx.evaluate(t, plan(strategy("q", "s11", map[string]any{"person": "taxpayer", "amount": 3000, "replaceCash": false}))), "q")
	if extra.InPlan.Tax >= c.InPlan.Tax || strings.Contains(extra.How, "takes the place") {
		t.Errorf("a gift on top saves %d (in place of cash %d): %q", extra.InPlan.Tax, c.InPlan.Tax, extra.How)
	}
	// more than this year's payouts: the rest is a payout of its own, never taxed
	big := card(t, fx.evaluate(t, plan(strategy("q", "s11", map[string]any{"person": "taxpayer", "amount": 25000, "replaceCash": false}))), "q")
	bigYr, err := fx.eng.Year(fx.ctx, fx.h, fx.year, &engine.PlanRequest{Plan: plan(strategy("q", "s11", map[string]any{"person": "taxpayer", "amount": 25000, "replaceCash": false}))})
	if err != nil {
		t.Fatal(err)
	}
	// line 4a shows the IRA's gross payouts once they differ from line 4b:
	// $18,868 of the required withdrawal plus $6,132 paid on top
	if linesOf(bigYr, "f1040:4b") != 0 || linesOf(bigYr, "f1040:4a") != 25000 || big.InPlan.Tax >= extra.InPlan.Tax {
		t.Errorf("a gift over the payouts: 4a %d 4b %d tax %d", linesOf(bigYr, "f1040:4a"), linesOf(bigYr, "f1040:4b"), big.InPlan.Tax)
	}
	// Tom has no payout: his gift doesn't lower line 4b
	tom := card(t, fx.evaluate(t, plan(strategy("q", "s11", map[string]any{"person": "spouse", "amount": 2000, "replaceCash": false}))), "q")
	if tom.Fit.State != "fits" || tom.InPlan.Tax != 0 || !strings.Contains(tom.Room, "Tom takes no payout from the IRA in 2026") {
		t.Errorf("Tom: %+v %d %q", tom.Fit, tom.InPlan.Tax, tom.Room)
	}
	if d := tom.Deadline; d == nil || d.Words != "Dec 31, the IRA must pay the charity by then · 60 days left" || !strings.Contains(tom.Details.Watch, "Tom must be 70½ on the day the IRA pays: from Feb 20, 2026.") {
		t.Errorf("Tom's deadline %+v, watch %q", d, tom.Details.Watch)
	}
	// before Tom turns 70½ the card says from when
	early := newFixture(t, retirees()).at(time.Date(2026, time.January, 15, 9, 0, 0, 0, time.Local))
	if d := card(t, early.evaluate(t, plan(strategy("q", "s11", map[string]any{"person": "spouse", "amount": 2000}))), "q").Deadline; d == nil ||
		d.Words != "Dec 31, from Feb 20, when Tom turns 70½ · 350 days left" {
		t.Errorf("Tom's deadline in January %+v", d)
	}
	waterfallAddsUp(t, res)
}

// TestS11Fit: the Ferrante household is under 70½ ("needs age 70½"), the
// year's limit, and after the year.
func TestS11Fit(t *testing.T) {
	fx := newFixture(t, nil)
	cat := fx.catalog(t)
	var harold *engine.CatalogEntry
	for i, e := range cat.DoesntFit {
		if e.Type == "s11" && e.Person == "taxpayer" {
			harold = &cat.DoesntFit[i]
		}
	}
	if harold == nil || harold.Fit.Reason != "Needs age 70½: Harold is 62 (70½ on Sep 12, 2034)." {
		t.Errorf("Harold: %+v", harold)
	}
	c := card(t, fx.evaluate(t, plan(strategy("q", "s11", map[string]any{"person": "spouse", "amount": 1000}))), "q")
	if c.Fit.State != "doesntFit" || c.InPlan.Tax != 0 || c.Fit.Reason != "Needs age 70½: Maria is 60 (70½ on Jan 20, 2037)." {
		t.Errorf("Maria: %+v %d", c.Fit, c.InPlan.Tax)
	}
	late := newFixture(t, retirees()).at(time.Date(2027, time.January, 10, 9, 0, 0, 0, time.Local))
	c = card(t, late.evaluate(t, plan(strategy("q", "s11", map[string]any{"person": "taxpayer", "amount": 1000}))), "q")
	if c.Fit.State != "tooLate" || c.InPlan.Tax != 0 {
		t.Errorf("too late: %+v", c.Fit)
	}
	mustFail(t, func() error {
		_, err := Evaluate(fx.ctx, fx.eng, fx.h, fx.year, engine.PlanRequest{Plan: plan(strategy("q", "s11", map[string]any{"person": "leo"}))})
		return err
	}(), "scenario.strategies.0.params.person")
}

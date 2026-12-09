package strategies

import (
	"strings"
	"testing"
	"time"

	"seriextax/internal/calc"
	"seriextax/internal/engine"
)

// freelancer is a single filer with a design studio (Schedule C) and no W-2:
// Ana Okafor, born 1988, Portland.
func freelancer() *fxData {
	return &fxData{
		people: `{"taxpayer":{"firstName":"Ana","lastName":"Okafor","birthDate":"1988-02-01","idKind":"ssn"},"spouse":null,"dependents":[]}`,
		now:    designDay,
		sections: map[string]string{
			"profile": `{"married": false, "filingStatus": "single", "digitalAssets": false, "deduction": "auto",
			 "address": {"street":"40 NE Alberta St","apt":"","city":"Portland","state":"OR","zip":"97211","country":"","province":"","postalCode":""}}`,
			"business": `{"businesses":[{"id":"b-studio","owner":"taxpayer","name":"Okafor Studio","description":"Graphic design","code":"541430",
			 "accountingMethod":"cash","materiallyParticipated":true,"grossReceipts":11000000,
			 "expenses":{"advertising":120000,"supplies":180000,"office":230000}}]}`,
			"planning": `{"chosenPlan":"","takeHomeFloor":0,"investments":[],
			 "retirementBalances":[{"person":"taxpayer","kind":"traditionalIra","balance":3000000}],
			 "priorSocialSecurityWages":[],"plannedGifts":0,"unpaidBills":[],"stepsDone":{}}`,
		},
	}
}

// TestSelfEmployedPlan: the room is the calculator's Publication 560
// worksheet; the move lowers Schedule 1 line 16 and saves income tax only.
func TestSelfEmployedPlan(t *testing.T) {
	fx := newFixture(t, freelancer())
	base := fx.base(t)
	var lim calc.SERetirementLimit
	for _, l := range calc.SERetirementLimits(base.Calc) {
		lim = l
	}
	if lim.SEPMax <= 0 || lim.Solo401kMax <= lim.SEPMax {
		t.Fatalf("limits %+v", lim)
	}
	res := fx.evaluate(t, plan(strategy("p", "s05", map[string]any{})))
	c := card(t, res, "p")
	amt := control(t, c, "amount")
	if c.Fit.State != "fits" || amt.Value != lim.SEPMax || amt.Max != lim.SEPMax || c.Title != "Put money in your self-employed retirement plan" {
		t.Errorf("card %q fit %+v amount %+v (SEP room %d)", c.Title, c.Fit, amt, lim.SEPMax)
	}
	if !contains(c.Room, "Room: "+Money(lim.SEPMax)+" for a SEP-IRA from net earnings of "+Money(lim.NetEarnings)) {
		t.Errorf("room %q", c.Room)
	}
	if len(c.InPlan.Cash) != 1 || c.InPlan.Cash[0].Amount != lim.SEPMax || c.InPlan.Cash[0].By != "2027-04-15" || !c.FilingTime {
		t.Errorf("cash %+v filing time %v", c.InPlan.Cash, c.FilingTime)
	}
	yr, err := fx.eng.Year(fx.ctx, fx.h, fx.year, &engine.PlanRequest{Plan: plan(strategy("p", "s05", map[string]any{}))})
	if err != nil {
		t.Fatal(err)
	}
	if got := linesOf(yr, "f1040s1:16"); got != lim.SEPMax {
		t.Errorf("Schedule 1 line 16 is %d, want %d", got, lim.SEPMax)
	}
	if a, b := linesOf(yr, "f1040sse@taxpayer:12"), linesOf(base.Result, "f1040sse@taxpayer:12"); a != b || a == 0 {
		t.Errorf("self-employment tax moved: %d against %d", a, b)
	}
	if !strings.Contains(c.Details.MoneyMoves, "self-employment tax stays the same") {
		t.Errorf("money moves %q", c.Details.MoneyMoves)
	}
	// a solo 401(k) has more room; asking for more than the room is lowered
	solo := card(t, fx.evaluate(t, plan(strategy("p", "s05", map[string]any{"plan": "solo401k", "amount": lim.Solo401kMax + 5000}))), "p")
	if control(t, solo, "amount").Value != lim.Solo401kMax || !strings.HasPrefix(solo.Adjusted, "Room left is now "+Money(lim.Solo401kMax)) {
		t.Errorf("solo 401(k): %+v %q", control(t, solo, "amount"), solo.Adjusted)
	}
	// after the due date it is too late
	late := fx.at(time.Date(2027, time.April, 20, 9, 0, 0, 0, time.Local))
	lc := card(t, late.evaluate(t, plan(strategy("p", "s05", map[string]any{}))), "p")
	if lc.Fit.State != "tooLate" || lc.InPlan.Tax != 0 {
		t.Errorf("after the due date: %+v", lc.Fit)
	}
}

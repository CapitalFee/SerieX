package findings

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"seriextax/internal/engine"
	"seriextax/internal/model"
)

// The plans of these tests sell at a loss with track B7b's strategy S07.

func TestL01WashSale(t *testing.T) {
	hh := newFerrante(t)
	hh.putSection(2026, "planning", `{"investments":[
	 {"id":"intl","account":"Meridian joint account","description":"Total International Index Fund","term":"long","value":4120000,"costBasis":4980000},
	 {"id":"ira-intl","account":"Maria's IRA","description":"Total International Index Fund","term":"long","value":1000000,"costBasis":800000},
	 {"id":"sp500","account":"Meridian joint account","description":"S&P 500 Index Fund","term":"long","value":8850000,"costBasis":5230000},
	 {"id":"ira-sp","account":"Maria's IRA","description":"S&P 500 index fund","term":"long","value":500000,"costBasis":400000}]}`)
	sell := plan1("Max savings", "s07", `{}`)
	res := hh.figurePlan(sell)
	f := wantFinding(t, res, "L01:plan:0:intl", Check, "Maria's IRA also holds Total International Index Fund.",
		"If Maria's IRA buys it within 30 days before or after a sale at a loss, reinvested dividends included, the loss doesn't count (30-day rule).")
	if f.Buttons[0].Label != "Open the strategy" || f.Target.Kind != TargetStrategy || f.Target.Strategy != "s07" || button(f, ButtonMarkChecked) == nil {
		t.Errorf("L01 %+v", f)
	}
	// the S&P 500 fund has a gain: nothing to sell at a loss
	if len(findingsOf(res, "L01")) != 1 {
		t.Errorf("L01 %s", codesOf(res))
	}
	wellFormed(t, res)
	// without a sale at a loss in the plan, and on your return: nothing
	wantNone(t, hh.figure(), "L01")
	off := sell
	off.Plan = &model.Scenario{Strategies: []model.Strategy{{ID: "m1", Type: "s07", Enabled: false, Params: json.RawMessage(`{}`)}}}
	wantNone(t, hh.figurePlan(off), "L01")
	wantNone(t, hh.figurePlan(plan1("None", "s07", `{"amount":0}`)), "L01")
	// a plan with a "what if" fact starts from your return with that fact
	withFact := engine.PlanRequest{Name: "Bonus", Plan: &model.Scenario{Strategies: []model.Strategy{
		{ID: "w1", Type: "s19", Enabled: true, Params: json.RawMessage(`{"kind":"wages","person":"taxpayer","amount":5000,"label":"Bonus"}`)},
		{ID: "m1", Type: "s07", Enabled: true, Params: json.RawMessage(`{"amount":2000}`)}}}}
	if r := hh.figurePlan(withFact); findingByID(r, "L01:plan:0:intl") == nil || len(findingsOf(r, "L01")) != 1 {
		t.Errorf("L01 with a what-if fact: %s", codesOf(r))
	}
}

func TestL01OnlyWhatThePlanSells(t *testing.T) {
	// two funds with a loss, each also held in Maria's IRA: only the ones the
	// plan's S07 amount reaches are sold (short-term losses first unless the
	// card says otherwise)
	hh := newFerrante(t)
	hh.putSection(2026, "planning", `{"investments":[
	 {"id":"clean","account":"Meridian joint account","description":"Clean Energy ETF","term":"short","value":1000000,"costBasis":1400000},
	 {"id":"intl","account":"Meridian joint account","description":"Total International Index Fund","term":"long","value":4120000,"costBasis":4980000},
	 {"id":"ira-clean","account":"Maria's IRA","description":"Clean Energy ETF","term":"short","value":300000,"costBasis":300000},
	 {"id":"ira-intl","account":"Maria's IRA","description":"Total International Index Fund","term":"long","value":1000000,"costBasis":800000}]}`)
	short := hh.figurePlan(plan1("Short", "s07", `{"amount":3000}`))
	wantFinding(t, short, "L01:plan:0:clean", Check, "Maria's IRA also holds Clean Energy ETF.",
		"If Maria's IRA buys it within 30 days before or after a sale at a loss, reinvested dividends included, the loss doesn't count (30-day rule).")
	if len(findingsOf(short, "L01")) != 1 {
		t.Errorf("L01 for a fund the plan doesn't sell: %s", codesOf(short))
	}
	long := hh.figurePlan(plan1("Long", "s07", `{"amount":3000,"order":"longFirst"}`))
	if findingByID(long, "L01:plan:0:intl") == nil || len(findingsOf(long, "L01")) != 1 {
		t.Errorf("L01 long term first: %s", codesOf(long))
	}
	// an amount past the first fund's $4,000 loss reaches both
	if both := hh.figurePlan(plan1("Both", "s07", `{"amount":5000}`)); len(findingsOf(both, "L01")) != 2 {
		t.Errorf("L01 for both funds: %s", codesOf(both))
	}
	wellFormed(t, short)

	// Olivia Park has no other sales: the moves start from her return, where
	// the $3,000 loss still has the whole yearly limit to lower (the plan's
	// own result already holds the loss)
	hp := newPark(t, 2026, 2600000)
	hp.putSection(2026, "planning", `{"investments":[
	 {"id":"bond","account":"Brokerage","description":"Bond Index Fund","term":"long","value":700000,"costBasis":1000000},
	 {"id":"k-bond","account":"Olivia's 401(k)","description":"Bond Index Fund","term":"long","value":200000,"costBasis":200000}]}`)
	wantFinding(t, hp.figurePlan(plan1("Loss", "s07", `{"amount":3000}`)), "L01:plan:0:bond", Check,
		"Olivia's 401(k) also holds Bond Index Fund.",
		"If Olivia's 401(k) buys it within 30 days before or after a sale at a loss, reinvested dividends included, the loss doesn't count (30-day rule).")
}

func TestL02TooLate(t *testing.T) {
	hh := newFerrante(t)
	ctx := context.Background()
	body, _ := json.Marshal(model.Scenario{Strategies: []model.Strategy{
		{ID: "k1", Type: "s01", Enabled: true, Params: json.RawMessage(`{"person":"taxpayer","amount":5000}`)},
		{ID: "h1", Type: "s04", Enabled: false, Params: json.RawMessage(`{}`)}}})
	sc, err := hh.h.AddScenario(ctx, 2026, "Max savings", body)
	if err != nil {
		t.Fatal(err)
	}
	req := engine.PlanRequest{Scenario: sc.ID}
	// Nov 1: Harold's paychecks are still ahead
	wantNone(t, hh.figurePlan(req), "L02")
	// Dec 20: his last 2026 paycheck (Dec 18) has passed
	res := hh.figurePlanOn(day(2026, time.December, 20), req)
	f := wantFinding(t, res, "L02:plan:"+itoa(sc.ID)+":k1", Note, "Too late for 2026: the last 2026 paycheck has passed.", "Try it for 2027.")
	if len(f.Buttons) != 1 || f.Buttons[0].ID != ButtonTryNextYear || f.Buttons[0].Label != "Try it for 2027" || f.Target.Kind != TargetStrategy ||
		f.Target.Strategy != "s01" || f.Target.Person != "taxpayer" {
		t.Errorf("L02 %+v target %+v", f, f.Target)
	}
	wellFormed(t, res)
	// your return has no moves
	wantNone(t, hh.figureOn(day(2026, time.December, 20)), "L02")
	// "Not for us" sticks to the plan's move, by id
	if _, err := SaveDecision(ctx, hh.h, 2026, res, f.ID, Dismissed, "", fixedNow()); err != nil {
		t.Fatal(err)
	}
	if g := findingByID(hh.figurePlanOn(day(2026, time.December, 20), req), f.ID); g == nil || g.Decision == nil || g.Decision.Status != Dismissed {
		t.Errorf("dismissed L02 %+v", g)
	}

	// a 2027 plan: 2028 is no year of this version, so no "Try it for 2028"
	hp := newHousehold(t, 2027, "planning")
	hp.putSection(0, "people", ferrantePeople)
	hp.putSection(2027, "profile", strings.Replace(ferranteProfile, `"you": {"usStatus": true}, "spouse": {"usStatus": true},`, ``, 1))
	hp.addDocument("w2", "W-2 Brightline Logistics", "taxpayer", `{"status":"estimate","issuerName":"Brightline Logistics","issuerTin":"12-3456789",
	 "box1":15200000,"box2":2430000,"box3":16200000,"box4":1004400,"box5":16200000,"box6":234900,"box12":[{"code":"D","amount":1000000}],"retirementPlan":true}`)
	r := hp.figurePlanOn(day(2028, time.January, 10), plan1("Later", "s01", `{"person":"taxpayer","amount":1000}`))
	f = wantFinding(t, r, "L02:plan:0:m1", Note, "Too late for 2027: the last 2027 paycheck has passed.", "")
	if len(f.Buttons) != 0 {
		t.Errorf("L02 2027 %+v", f)
	}
}

package api

// Real HTTP requests to the plan routes of track B7 (strategies), through the
// real router and request guard, on the Ferrante household entered through
// the API as the web client does.

import (
	"fmt"
	"strings"
	"testing"

	"seriextax/internal/engine"
)

func TestPlanRoutes(t *testing.T) {
	s := newEngServer(t)
	hid := s.enterFerrante()
	y := "/api/h/" + hid + "/y/2026"
	s.expect(s.call("PUT", y+"/sections/planning", map[string]any{"rev": 0, "data": engRaw(`{"chosenPlan":"","takeHomeFloor":0,"investments":[],
	 "retirementBalances":[{"person":"taxpayer","kind":"traditionalIra","balance":12000000}],
	 "priorSocialSecurityWages":[{"person":"taxpayer","employer":"Brightline Logistics","employerEin":"","amount":15840000}],
	 "plannedGifts":0,"unpaidBills":[],"stepsDone":{}}`)}), 200, nil)
	s.expect(s.call("PUT", y+"/sections/hsa", map[string]any{"rev": 0, "data": engRaw(`{"people":[{"person":"spouse",
	 "coverage":["family","family","family","family","family","family","family","family","family","family","family","family"],
	 "medicareStart":"","contributions":[{"date":"2026-03-01","amount":500000,"note":""}],"fundingDistribution":0}]}`)}), 200, nil)

	// the catalog
	var cat engine.StrategyCatalog
	s.expect(s.call("GET", y+"/strategies", nil), 200, &cat)
	if cat.Year != 2026 || len(cat.Groups) == 0 || cat.Groups[0].ID != "retirement" || len(cat.Suggested) == 0 {
		t.Fatalf("catalog %+v", cat)
	}
	var harold *engine.CatalogEntry
	for i, e := range cat.Suggested {
		if e.Type == "s01" && e.Person == "taxpayer" {
			harold = &cat.Suggested[i]
		}
	}
	if harold == nil || harold.Fit.UpTo != 3190 || len(harold.Params) == 0 {
		t.Fatalf("Harold's 401(k) in Suggested: %+v", cat.Suggested)
	}

	// a saved plan: "+ Add" uses the catalog's params
	body := map[string]any{"notes": "", "strategies": []map[string]any{
		{"id": "s1", "type": "s01", "enabled": true, "params": harold.Params},
		{"id": "s2", "type": "s04", "enabled": true, "params": map[string]any{"person": "spouse"}},
		{"id": "s3", "type": "s06", "enabled": false, "params": map[string]any{"person": "taxpayer", "amount": 20000}},
	}}
	var sc struct{ ID int64 }
	s.expect(s.call("POST", y+"/scenarios", map[string]any{"name": "Max savings", "data": body}), 201, &sc)
	var pr engine.PlanResult
	s.expect(s.call("POST", y+"/plans/evaluate", map[string]any{"scenario": sc.ID}), 200, &pr)
	if len(pr.Cards) != 3 || pr.Plan.Name != "Max savings" || pr.Plan.ID != sc.ID || pr.Key == "" {
		t.Fatalf("plan result: %d cards, plan %+v", len(pr.Cards), pr.Plan)
	}
	k := pr.Cards[0]
	if k.Headline != "Saves $3,190 in tax" || k.InPlan.Withholding != -3148 || k.InPlan.TakeHome != -11352 || k.InPlan.Refund != 42 ||
		k.How != "Ask Brightline Logistics payroll to add $3,625 to each of Harold's last 4 paychecks (Nov 6 to Dec 18)." {
		t.Errorf("401(k) card: %q %+v %q", k.Headline, k.InPlan, k.How)
	}
	var sum int64
	for _, w := range pr.Waterfall {
		sum += w.Saving
	}
	if sum != -pr.Result.TaxChange || len(pr.Waterfall) != 2 {
		t.Errorf("waterfall %+v against %d", pr.Waterfall, pr.Result.TaxChange)
	}
	// the JSON keeps lists, never null
	raw := s.call("POST", y+"/plans/evaluate", map[string]any{"scenario": sc.ID})
	if strings.Contains(string(raw.body), "null") {
		t.Errorf("a null in the plan result: %s", firstNull(raw.body))
	}
	// the plan's YearResult (the engine's run through the hook) has the same numbers
	var yr engine.YearResult
	s.expect(s.call("GET", fmt.Sprintf("%s/result?plan=%d", y, sc.ID), nil), 200, &yr)
	if yr.Totals.TotalTax != pr.Result.TotalTax || yr.Key != pr.Key || len(yr.Plan.Moves) != 2 || yr.ResultBox.Headline != pr.Result.AtFiling.Headline {
		t.Errorf("result of the plan: tax %d key %s moves %d %q; plan %d %s %q", yr.Totals.TotalTax, yr.Key, len(yr.Plan.Moves), yr.ResultBox.Headline,
			pr.Result.TotalTax, pr.Key, pr.Result.AtFiling.Headline)
	}

	// a slider drag: an edited body, stops only for the dragged card
	body["strategies"].([]map[string]any)[0]["params"] = map[string]any{"person": "taxpayer", "amount": 10000}
	var drag engine.PlanResult
	s.expect(s.call("POST", y+"/plans/evaluate", map[string]any{"scenario": sc.ID, "plan": body, "card": "s1"}), 200, &drag)
	if !drag.Plan.Unsaved || drag.Cards[0].Controls[0].Value != 10000 || len(drag.Cards[0].Controls[0].Stops) == 0 || len(drag.Cards[1].Controls[0].Stops) != 0 {
		t.Errorf("drag: unsaved %v value %d stops %d/%d", drag.Plan.Unsaved, drag.Cards[0].Controls[0].Value, len(drag.Cards[0].Controls[0].Stops), len(drag.Cards[1].Controls[0].Stops))
	}

	// "Did it? Add to my return" and the follow-up
	var did engine.DidItResult
	s.expect(s.call("POST", fmt.Sprintf("%s/plans/%d/did-it", y, sc.ID), map[string]any{"strategy": "s2"}), 200, &did)
	if did.Section != "hsa" || !strings.HasPrefix(did.Words, "Added to Details: $4,750 into Maria's health savings account for 2026 (From plan Max savings, added Nov 1, 2026)") ||
		did.Box.Key == pr.Key {
		t.Errorf("did it: %+v", did)
	}
	var fu engine.FollowUp
	s.expect(s.call("GET", fmt.Sprintf("%s/plans/%d/follow-up", y, sc.ID), nil), 200, &fu)
	if len(fu.Items) != 2 || fu.Items[1].State != "done" || fu.Items[0].State != "open" {
		t.Errorf("follow-up %+v", fu.Items)
	}

	// refusals
	s.expectError(s.call("POST", y+"/plans/evaluate", map[string]any{}), 400, "validation", "scenario")
	s.expectError(s.call("POST", y+"/plans/evaluate", map[string]any{"plan": map[string]any{"notes": "", "strategies": []map[string]any{
		{"id": "a", "type": "s01", "enabled": true, "params": map[string]any{"amount": -1}}}}}), 400, "invalid", "scenario.strategies.0.params.amount")
	s.expectError(s.call("POST", y+"/plans/evaluate", map[string]any{"plan": map[string]any{"notes": "", "strategies": []map[string]any{
		{"id": "a", "type": "s19", "enabled": true, "params": map[string]any{"kind": "lottery", "amount": 100}}}}}), 400, "invalid", "scenario.strategies.0.params.kind")
	s.expectError(s.call("POST", y+"/plans/evaluate", map[string]any{"scenario": 999}), 404, "not_found", "")
	s.expectError(s.call("POST", fmt.Sprintf("%s/plans/%d/did-it", y, sc.ID), map[string]any{"strategy": "s1"}), 400, "validation", "strategy")
	s.expectError(s.call("POST", fmt.Sprintf("%s/plans/%d/did-it", y, sc.ID), map[string]any{"strategy": "nope"}), 404, "not_found", "")
	s.expectError(s.call("POST", fmt.Sprintf("%s/plans/%d/did-it", y, sc.ID), map[string]any{"strategy": "s2", "amount": 100, "date": "2026-13-40"}), 400, "validation", "date")
	s.expectError(s.call("POST", y+"/plans/abc/did-it", map[string]any{"strategy": "s2"}), 400, "validation", "")
	s.expectError(s.call("GET", y+"/plans/999/follow-up", nil), 404, "not_found", "")
	s.expectError(s.call("GET", "/api/h/"+hid+"/y/2025/strategies", nil), 404, "not_found", "")
	// an empty plan is your return under the band
	var empty engine.PlanResult
	s.expect(s.call("POST", y+"/plans/evaluate", map[string]any{"plan": map[string]any{"notes": "", "strategies": []map[string]any{}}}), 200, &empty)
	if len(empty.Cards) != 0 || empty.Result.TaxChange != 0 || len(empty.Waterfall) != 0 || empty.Result.AtFilingWords != "The same as your return" {
		t.Errorf("empty plan %+v", empty.Result)
	}
}

// firstNull shows where a null sits in a JSON answer.
func firstNull(b []byte) string {
	i := strings.Index(string(b), "null")
	lo := max(0, i-120)
	return string(b[lo:min(len(b), i+10)])
}

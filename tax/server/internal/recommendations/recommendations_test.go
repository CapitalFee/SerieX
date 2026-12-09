package recommendations

import (
	"slices"
	"testing"
	"time"

	"seriextax/internal/calc"
	"seriextax/internal/engine"
	"seriextax/internal/model"
	"seriextax/internal/workpaper"
)

func TestRecommendationsRequireTheRelevantHouseholdFacts(t *testing.T) {
	run := &engine.Run{Year: 2026, Today: time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC), Result: &engine.YearResult{}, Calc: &calc.Result{}, Data: &workpaper.YearData{}}
	run.Result.Totals.Bracket.Rate = .32
	run.Result.Totals.TaxableIncome = 220000
	run.Data.People.Dependents = []model.Dependent{{Relationship: "daughter"}}
	answers := map[string]string{"family-role": "My child", "rental-service": "This tax year", "entity-move": "New corporation"}
	check := func(want, avoid []string) {
		t.Helper()
		res := Evaluate(run, answers)
		var ids []string
		for _, m := range res.Matches {
			if m.Topic.Title == "" || len(m.Topic.Tools) == 0 || len(m.Topic.Sources) == 0 {
				t.Fatalf("missing guidance for %s", m.ID)
			}
			ids = append(ids, m.ID)
		}
		for _, id := range want {
			if !slices.Contains(ids, id) {
				t.Fatalf("missing %s in %v", id, ids)
			}
		}
		for _, id := range avoid {
			if slices.Contains(ids, id) {
				t.Fatalf("unexpected %s in %v", id, ids)
			}
		}
	}
	check(nil, []string{"corporation", "family-child", "rental", "transition"})
	run.Data.Sections.Business.Businesses = []model.BusinessEntry{{Name: "Studio"}}
	form := &calc.Form{ID: "f1040sc", Lines: map[string]int64{"31": -5000}}
	run.Calc.Forms = []*calc.Form{form}
	check([]string{"family-child"}, []string{"corporation"})
	form.Lines["31"] = 5000
	check([]string{"corporation"}, nil)
	answers["family-role"] = "No family role"
	answers["activity-property"] = "Yes"
	answers["property-use"] = "Personal use only"
	check(nil, []string{"family-child", "rental"})
	answers["property-use"] = "Mixed personal and rental use"
	check([]string{"rental"}, nil)
	answers["rental-service"] = "Still preparing it"
	check(nil, []string{"rental"})
	run.Data.Sections.Business.Businesses = nil
	run.Calc.Forms = nil
	answers["activity-business"] = "Yes"
	answers["business-type"] = "C corporation"
	answers["profit-use"] = "Retain profits for business expansion"
	check([]string{"owner-pay"}, []string{"transition", "corporation"})
	answers["business-type"] = "S corporation"
	check([]string{"s-corp-pay", "corporation", "transition"}, nil)
	run.Result.Filed = "2026-12-01"
	run.Result.Totals.Owed = 500
	check([]string{"payments"}, []string{"corporation", "transition", "family-child", "rental"})
	if res := Evaluate(run, answers); !res.Historical || len(res.Questions) != 0 {
		t.Fatal("filed year offered prospective questions")
	}
}

func TestIRAGivingTestsAgeOfTheActualOwner(t *testing.T) {
	run := &engine.Run{Year: 2026, Today: time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC), Result: &engine.YearResult{}, Calc: &calc.Result{}, Data: &workpaper.YearData{}}
	run.Input.Taxpayer.BirthDate = "1945-01-01"
	run.Input.Spouse = &calc.Person{BirthDate: "1956-07-01"}
	run.Data.Sections.Planning.PlannedGifts = 10000
	run.Data.Sections.Planning.RetirementBalances = []model.AccountBalance{{Kind: "traditionalIra", Person: "spouse", Balance: 100000}}
	hasQCD := func() bool {
		return slices.ContainsFunc(Evaluate(run, nil).Matches, func(m Match) bool { return m.ID == "qcd" })
	}
	if hasQCD() {
		t.Fatal("older spouse cannot supply age for younger IRA owner")
	}
	run.Input.Spouse.BirthDate = "1956-06-30"
	if !hasQCD() {
		t.Fatal("qualifying IRA owner turns 70½ this year")
	}
}

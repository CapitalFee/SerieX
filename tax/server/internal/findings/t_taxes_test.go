package findings

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"seriextax/internal/engine"
	"seriextax/internal/model"
)

// lineValue reads a line of a form of the result ("f8960", "17").
func lineValue(res *engine.YearResult, form, key string) int64 {
	for _, f := range res.Forms {
		if f.ID != form {
			continue
		}
		for _, l := range f.Lines {
			if l.Key == key {
				return l.Value
			}
		}
	}
	return 0
}

func TestT01ExtraTaxes(t *testing.T) {
	// the Ferrantes with $40,000 more dividends: income over $250,000
	hh := newFerrante(t)
	hh.addDocument("1099div", "1099-DIV Summit Funds", "joint", `{"status":"paper","issuerName":"Summit Funds","box1a":4000000,"box1b":4000000}`)
	res := hh.figure()
	tax, over, thr := lineValue(res, "f8960", "17"), lineValue(res, "f8960", "15"), lineValue(res, "f8960", "14")
	if tax <= 0 || thr != 250000 || over != res.Totals.AGI-250000 {
		t.Fatalf("Form 8960: tax %d over %d threshold %d (AGI %d)", tax, over, thr, res.Totals.AGI)
	}
	f := wantFinding(t, res, "T01:investmentIncome", Note,
		fmt.Sprintf("The 3.8%% tax on investment income adds %s, because your income is %s over $250,000.", Money(tax), Money(over)), "")
	if f.Buttons[0].ID != ButtonExplain || f.Target.Line != "f8960:17" {
		t.Errorf("T01 %+v", f)
	}
	wantNone(t, res, "T01:medicare")
	wellFormed(t, res)

	// wages over $200,000 (single): the 0.9% extra Medicare tax
	ho := newPark(t, 2026, 6000000)
	ho.updateDocument(ho.docID("W-2 Cascade Mills"), `{"status":"paper","issuerName":"Cascade Mills","issuerTin":"93-7777777",
	 "box1":30000000,"box2":6000000,"box3":18450000,"box4":1143900,"box5":30000000,"box6":525000}`)
	r := ho.figure()
	f = wantFinding(t, r, "T01:medicare", Note, "The 0.9% extra Medicare tax adds $900, because your wages are $100,000 over $200,000.", "")
	if f.Target.Line != "f1040s2:17b" {
		t.Errorf("T01 %+v", f.Target)
	}
	// the same on a 2025 return (Schedule 2 line 11)
	h25 := newPark(t, 2025, 6000000)
	h25.updateDocument(h25.docID("W-2 Cascade Mills"), `{"status":"paper","issuerName":"Cascade Mills","issuerTin":"93-7777777",
	 "box1":30000000,"box2":6000000,"box3":17610000,"box4":1091820,"box5":30000000,"box6":525000}`)
	f = wantFinding(t, h25.figure(), "T01:medicare", Note, "The 0.9% extra Medicare tax adds $900, because your wages are $100,000 over $200,000.", "")
	if f.Target.Line != "f1040s2:11" {
		t.Errorf("T01 2025 %+v", f.Target)
	}
	wantNone(t, newFerrante(t).figure(), "T01")
}

func TestT02MinimumTax(t *testing.T) {
	// private activity bond interest is taxed by the alternative minimum tax
	hh := newPark(t, 2026, 6000000)
	hh.updateDocument(hh.docID("W-2 Cascade Mills"), `{"status":"paper","issuerName":"Cascade Mills","issuerTin":"93-7777777",
	 "box1":20000000,"box2":6000000,"box3":18450000,"box4":1143900,"box5":20000000,"box6":290000}`)
	hh.addDocument("1099int", "1099-INT Muni Fund", "taxpayer", `{"status":"paper","issuerName":"Muni Fund","box8":40000000,"box9":40000000}`)
	res := hh.figure()
	amt := lineValue(res, "f6251", "11")
	if amt <= 0 {
		t.Fatalf("no alternative minimum tax: %s", codesOf(res))
	}
	f := wantFinding(t, res, "T02:amt", Note, fmt.Sprintf("The alternative minimum tax adds %s (Form 6251 is included).", Money(amt)), "")
	if f.Target.Line != "f6251:11" {
		t.Errorf("T02 %+v", f.Target)
	}
	wellFormed(t, res)
	wantNone(t, newPark(t, 2026, 6000000).figure(), "T02")
}

func TestT03Separate(t *testing.T) {
	hh := newFerrante(t)
	res := hh.figure()
	run, err := hh.eng.Prepare(context.Background(), hh.h, 2026, nil)
	if err != nil {
		t.Fatal(err)
	}
	cmp, err := run.Separate(context.Background())
	if err != nil || cmp == nil || cmp.Difference <= 0 {
		t.Fatalf("comparison %+v %v", cmp, err)
	}
	f := wantFinding(t, res, "T03:separate", Note, fmt.Sprintf("Filing jointly saves %s compared with filing separately.", Money(cmp.Difference)), "")
	if f.AtStake != 0 || f.Buttons[0].Label != "See both" || f.Target.Kind != TargetStrategy || f.Target.Strategy != "s14" || len(f.Buttons) != 1 {
		t.Errorf("T03 %+v", f)
	}
	wellFormed(t, res)
	// a plan with "what if" facts only: its own comparison
	whatIf := engine.PlanRequest{Name: "Bonus", Plan: &model.Scenario{Strategies: []model.Strategy{
		{ID: "w1", Type: "s19", Enabled: true, Params: json.RawMessage(`{"kind":"wages","person":"taxpayer","amount":3000000,"label":"Bonus"}`)}}}}
	if p := hh.figurePlan(whatIf); findingByID(p, "T03:separate") == nil {
		t.Errorf("no T03 in a plan of facts")
	}
	// a plan with moves: its separate returns would need the moves too
	if p := hh.figurePlan(plan1("401k", "s01", `{"person":"taxpayer","amount":5000}`)); findingByID(p, "T03:separate") != nil {
		t.Errorf("T03 in a plan with moves")
	}

	// separate returns cost less: Maria paid $30,000 of medical costs, and
	// on her own return the 7.5% floor is on her income alone
	hs := newHousehold(t, 2026, "return")
	hs.putSection(0, "people", ferrantePeople)
	hs.putSection(2026, "profile", ferranteProfile)
	hs.addDocument("w2", "W-2 Brightline", "taxpayer", `{"status":"paper","issuerName":"Brightline Logistics","issuerTin":"12-3456789","box1":10000000,"box2":1200000,
	 "box3":10000000,"box4":620000,"box5":10000000,"box6":145000,"states":[{"state":"OR","employerStateId":"","stateWages":10000000,"stateTax":700000,"localWages":0,"localTax":0,"locality":""}]}`)
	hs.addDocument("w2", "W-2 Lakeview", "spouse", `{"status":"paper","issuerName":"Lakeview School District","issuerTin":"93-1234567","box1":10000000,"box2":1200000,
	 "box3":10000000,"box4":620000,"box5":10000000,"box6":145000,"states":[{"state":"OR","employerStateId":"","stateWages":10000000,"stateTax":700000,"localWages":0,"localTax":0,"locality":""}]}`)
	hs.addDocument("1098", "1098 Harbor Bank", "joint", `{"status":"paper","issuerName":"Harbor Bank","box1":4000000,"propertyTax":1000000}`)
	hs.putSection(2026, "itemized", `{"medicalExpenses":3000000,"taxpayerShare":1}`)
	rs := hs.figure()
	run, err = hs.eng.Prepare(context.Background(), hs.h, 2026, nil)
	if err != nil {
		t.Fatal(err)
	}
	cmp, err = run.Separate(context.Background())
	if err != nil || cmp == nil || cmp.Difference >= 0 {
		t.Fatalf("separate isn't cheaper: %+v %v", cmp, err)
	}
	f = wantFinding(t, rs, "T03:separate", Save, fmt.Sprintf("Filing separately saves %s compared with filing jointly.", Money(-cmp.Difference)), "")
	if f.AtStake != -cmp.Difference || len(f.Buttons) != 2 || f.Buttons[1].ID != ButtonNotForUs {
		t.Errorf("T03 save %+v", f)
	}

	// a single filer, and a community property state: no comparison
	wantNone(t, newPark(t, 2026, 2600000).figure(), "T03")
	hc := newFerrante(t)
	hc.putSection(2026, "profile", strings.Replace(ferranteProfile, `"state":"OR","zip":"97202"`, `"state":"WA","zip":"98101"`, 1))
	wantNone(t, hc.figure(), "T03")
}

func TestT04Carryover(t *testing.T) {
	hh := newPark(t, 2026, 2600000)
	b := hh.addDocument("1099b", "1099-B Summit", "taxpayer", `{"status":"paper","issuerName":"Summit Brokerage","sales":[
	 {"form8949Box":"D","description":"500 sh XYZ Corp","dateAcquired":"2020-01-10","dateSold":"2026-03-02","proceeds":1000000,"costBasis":2000000,"term":"long","basisReported":true}]}`)
	res := hh.figure()
	// a $10,000 loss: $3,000 is deducted, $7,000 carries to 2027
	f := wantFinding(t, res, "T04:carryover", Note, "$7,000 of losses carries to 2027, all long term.", "")
	if f.Target.Line != "f1040sd:21" {
		t.Errorf("T04 %+v", f.Target)
	}
	wellFormed(t, res)
	hh.updateDocument(b, `{"status":"paper","issuerName":"Summit Brokerage","sales":[
	 {"form8949Box":"D","description":"500 sh XYZ Corp","dateAcquired":"2020-01-10","dateSold":"2026-03-02","proceeds":1000000,"costBasis":2000000,"term":"long","basisReported":true},
	 {"form8949Box":"A","description":"10 sh New Co","dateAcquired":"2026-01-10","dateSold":"2026-05-02","proceeds":100000,"costBasis":500000,"term":"short","basisReported":true}]}`)
	wantFinding(t, hh.figure(), "T04:carryover", Note, "$11,000 of losses carries to 2027: $1,000 short term and $10,000 long term.", "")
	wantNone(t, newPark(t, 2026, 2600000).figure(), "T04")
}

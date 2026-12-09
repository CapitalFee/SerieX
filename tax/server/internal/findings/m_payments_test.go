package findings

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"seriextax/internal/calc"
)

// A single filer whose employer withheld too little: Olivia Park, a W-2 of
// $150,000 with $5,000 of federal tax withheld.
const parkPeople = `{"taxpayer": {"firstName":"Olivia","lastName":"Park","birthDate":"1985-02-11","idKind":"ssn"},"spouse": null,"dependents": []}`

const parkProfile = `{"married": false, "filingStatus": "single",
 "address": {"street":"40 Pine St","apt":"","city":"Salem","state":"OR","zip":"97301","country":"","province":"","postalCode":""},
 "you": {"usStatus": true}, "digitalAssets": false}`

func newPark(t *testing.T, year int, withheld int64) *household {
	t.Helper()
	hh := newHousehold(t, year, "return")
	hh.putSection(0, "people", parkPeople)
	profile := parkProfile
	if year < 2026 { // the citizenship question is on the forms from 2026
		profile = strings.Replace(profile, `"you": {"usStatus": true}, `, "", 1)
	}
	hh.putSection(year, "profile", profile)
	hh.addDocument("w2", "W-2 Cascade Mills", "taxpayer", fmt.Sprintf(`{"status":"paper","issuerName":"Cascade Mills","issuerTin":"93-7777777",
	 "box1":15000000,"box2":%d,"box3":15000000,"box4":930000,"box5":15000000,"box6":217500}`, withheld))
	return hh
}

func TestM01Penalty(t *testing.T) {
	hh := newPark(t, 2026, 500000)
	hh.putSection(2026, "prior", `{"agi":12000000,"totalTax":1800000,"fullYearReturn":true}`)
	res := hh.figure()
	f1040 := res.Forms[0]
	if f1040.ID != "f1040" {
		t.Fatalf("first form %s", f1040.ID)
	}
	lines := map[string]int64{}
	for _, l := range f1040.Lines {
		lines[l.Key] = l.Value
	}
	penalty := lines["38"]
	if penalty <= 0 {
		t.Fatalf("no penalty on line 38: %+v", lines)
	}
	f := wantFinding(t, res, "M01:penalty", Check, "You may owe a penalty for paying too little during the year.",
		"Payments reach $5,000; the safe amount is $18,000 (100% of your 2025 tax).")
	if f.AtStake != penalty || f.Buttons[0].Label != "See ways to fix" || f.Target == nil || f.Target.Kind != TargetPlan ||
		button(f, ButtonMarkChecked) == nil {
		t.Errorf("M01 %+v target %+v", f, f.Target)
	}
	wantNone(t, res, "M02")
	wellFormed(t, res)

	// last year's income over $150,000: 110% of last year's tax
	hh.putSection(2026, "prior", `{"agi":16000000,"totalTax":1800000,"fullYearReturn":true}`)
	wantFinding(t, hh.figure(), "M01:penalty", Check, "You may owe a penalty for paying too little during the year.",
		"Payments reach $5,000; the safe amount is $19,800 (110% of your 2025 tax).")

	// enough withheld: no penalty
	hp := newPark(t, 2026, 2000000)
	hp.putSection(2026, "prior", `{"agi":12000000,"totalTax":1800000,"fullYearReturn":true}`)
	wantNone(t, hp.figure(), "M01", "M02")

	// last year wasn't a full-year return: 90% of this year's tax ($24,734)
	// is the safe amount, with or without last year's numbers
	hn := newPark(t, 2026, 500000)
	hn.putSection(2026, "prior", `{"fullYearReturn":false}`)
	res = hn.figure()
	f = wantFinding(t, res, "M01:penalty", Check, "You may owe a penalty for paying too little during the year.",
		"Payments reach $5,000; the safe amount is $22,261 (90% of your 2026 tax).")
	run, err := hn.eng.Prepare(context.Background(), hn.h, 2026, nil)
	if err != nil {
		t.Fatal(err)
	}
	if most, _ := LineOf(run.Calc, "f1040:ws.es.penalty"); f.AtStake != most || most <= 0 {
		t.Errorf("M01 at stake %d, the penalty figured with 90%% of this year's tax %d", f.AtStake, most)
	}
	wantNone(t, res, "M02")
	hn.putSection(2026, "prior", `{"agi":12000000,"totalTax":1800000,"fullYearReturn":false}`)
	wantFinding(t, hn.figure(), "M01:penalty", Check, "You may owe a penalty for paying too little during the year.",
		"Payments reach $5,000; the safe amount is $22,261 (90% of your 2026 tax).")
}

func TestM01AfterWaiver(t *testing.T) {
	for _, c := range []struct {
		est  calc.EstimatedTax
		want int64
	}{
		{calc.EstimatedTax{}, 841},
		{calc.EstimatedTax{Waiver: "all"}, 0},
		{calc.EstimatedTax{Waiver: "part", WaiverAmount: calc.Amount{Cents: 30050}}, 540},
		{calc.EstimatedTax{Waiver: "part", WaiverAmount: calc.Amount{Cents: 100000}}, 0},
	} {
		if got := afterWaiver(c.est, 841); got != c.want {
			t.Errorf("afterWaiver(%+v) = %d, want %d", c.est, got, c.want)
		}
	}
}

func TestM02LastYear(t *testing.T) {
	hh := newPark(t, 2026, 500000)
	res := hh.figure()
	f := wantFinding(t, res, "M02:lastYear", Check, "Add 2 numbers from your 2025 return.", "They decide the penalty-free amount.")
	if f.AtStake <= 0 || f.Buttons[0].Label != "Add them" || f.Target.Kind != TargetTopic || f.Target.Topic != "lastYear" || f.Target.Field != "prior.agi" {
		t.Errorf("M02 %+v target %+v", f, f.Target)
	}
	wantNone(t, res, "M01")
	wellFormed(t, res)

	// one of the two numbers typed
	hh.putSection(2026, "prior", `{"agi":12000000}`)
	f = wantFinding(t, hh.figure(), "M02:lastYear", Check, "Add your 2025 total tax.", "It decides the penalty-free amount.")
	if f.Buttons[0].Label != "Add it" || f.Target.Field != "prior.totalTax" {
		t.Errorf("M02 %+v", f)
	}
	hh.putSection(2026, "prior", `{"totalTax":1800000}`)
	wantFinding(t, hh.figure(), "M02:lastYear", Check, "Add your 2025 adjusted gross income.", "It decides the penalty-free amount.")

	// last year wasn't a full year: the rule of last year's tax doesn't apply
	hh.putSection(2026, "prior", `{"fullYearReturn":false}`)
	wantNone(t, hh.figure(), "M02")

	// enough withheld for 90% of this year's tax: last year doesn't matter
	wantNone(t, newPark(t, 2026, 2600000).figure(), "M02", "M01")
}

func TestM03PastDue(t *testing.T) {
	hh := newPark(t, 2026, 2600000)
	wantNone(t, hh.figure(), "M03")
	// Apr 15, 2027 is the due date of the 2026 return
	wantNone(t, hh.figureOn(day(2027, time.April, 15)), "M03")
	res := hh.figureOn(day(2027, time.April, 16))
	f := wantFinding(t, res, "M03:pastDue", Check, "This return is past its due date.",
		"The IRS may charge penalties and interest for filing or paying late. SerieX doesn't work them out.")
	if f.Buttons[0].ID != ButtonMarkFiled || f.Buttons[0].Label != "Mark as filed" || f.Target.Kind != TargetPrint || button(f, ButtonMarkChecked) == nil ||
		f.Next != "file the 2026 return, or mark it as filed" {
		t.Errorf("M03 %+v", f)
	}
	wellFormed(t, res)

	// with more time to file (Form 4868): due Oct 15, 2027
	hh.putSection(2026, "print", `{"extension":{"include":true,"paying":0,"outOfCountry":false}}`)
	wantNone(t, hh.figureOn(day(2027, time.May, 1)), "M03")
	wantFinding(t, hh.figureOn(day(2027, time.October, 18)), "M03:pastDue", Check, "This return is past its due date.",
		"The IRS may charge penalties and interest for filing or paying late. SerieX doesn't work them out.")

	// marked as filed
	hh.putSection(2026, "print", `{"filed":{"date":"2027-04-10","method":"mail","note":""}}`)
	wantNone(t, hh.figureOn(day(2027, time.December, 1)), "M03")

	// a planning-only year is never filed
	hp := newHousehold(t, 2027, "planning")
	hp.putSection(0, "people", parkPeople)
	hp.putSection(2027, "profile", parkProfile)
	wantNone(t, hp.figureOn(day(2028, time.June, 1)), "M03")
}

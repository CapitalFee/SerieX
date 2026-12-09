package findings

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"seriextax/internal/calc"
	"seriextax/internal/engine"
)

func TestC01CloseToItemizing(t *testing.T) {
	// Olivia Park: state income tax $8,000 on her W-2 and $7,000 of mortgage
	// interest itemize to $15,000, $1,100 short of the $16,100 standard
	// deduction of 2026
	hh := newHousehold(t, 2026, "return")
	hh.putSection(0, "people", parkPeople)
	hh.putSection(2026, "profile", strings.Replace(parkProfile, `"digitalAssets": false`, `"digitalAssets": false, "deduction": "auto"`, 1))
	hh.addDocument("w2", "W-2 Cascade Mills", "taxpayer", `{"status":"paper","issuerName":"Cascade Mills","issuerTin":"93-7777777",
	 "box1":15000000,"box2":2600000,"box3":15000000,"box4":930000,"box5":15000000,"box6":217500,
	 "states":[{"state":"OR","employerStateId":"","stateWages":15000000,"stateTax":800000,"localWages":0,"localTax":0,"locality":""}]}`)
	hh.addDocument("1098", "1098 Harbor Bank", "taxpayer", `{"status":"paper","issuerName":"Harbor Bank","box1":700000}`)
	res := hh.figure()
	m := res.Meter
	if m.Used != "standard" || m.StandardTotal != 16100 || m.Itemized != 15000 {
		t.Fatalf("meter %+v", m)
	}
	f := wantFinding(t, res, "C01:itemizing", Save, "Itemizing is $1,100 short of the standard deduction.",
		"Giving next year's gifts now or paying a bill early might help.")
	if f.Buttons[0].Label != "See two years" || f.Target.Kind != TargetPlan || f.Target.Strategy != "twoYears" || f.Buttons[1].ID != ButtonNotForUs {
		t.Errorf("C01 %+v", f)
	}
	wellFormed(t, res)
	// cash gifts count without itemizing from 2026 (line 12f): the gap grows
	hh.putSection(2026, "charity", `{"gifts":[{"id":"g1","organization":"Food bank","date":"2026-05-01","kind":"cash","amount":80000}]}`)
	res = hh.figure()
	if res.Meter.StandardTotal != 16900 {
		t.Fatalf("meter %+v", res.Meter)
	}
	wantFinding(t, res, "C01:itemizing", Save, fmt.Sprintf("Itemizing is %s short of the standard deduction.", Money(res.Meter.StandardTotal-res.Meter.Itemized)),
		"Giving next year's gifts now or paying a bill early might help.")
	// the year over, or the standard deduction chosen
	wantNone(t, hh.figureOn(day(2027, time.January, 3)), "C01")
	hh.putSection(2026, "profile", strings.Replace(parkProfile, `"digitalAssets": false`, `"digitalAssets": false, "deduction": "standard"`, 1))
	wantNone(t, hh.figure(), "C01")
	// far from it
	wantNone(t, newPark(t, 2026, 2600000).figure(), "C01")
}

func TestC02GiftsNotCounted(t *testing.T) {
	hh := newFerrante(t)
	res := hh.figure()
	f := wantFinding(t, res, "C02:gifts", Note, "Gifts of items count only when you itemize.", "Cash gifts to charities count up to $2,000 (line 12f).")
	if f.Buttons[0].ID != ButtonExplain || f.Target.Line != "f1040:12f" {
		t.Errorf("C02 %+v", f)
	}
	hh.putSection(2026, "charity", strings.Replace(ferranteCharity, `"kind":"cash","amount":50000}`, `"kind":"cash","amount":50000,"donorAdvisedFund":true}`, 1))
	wantFinding(t, hh.figure(), "C02:gifts", Note, "Gifts to a donor-advised fund and gifts of items count only when you itemize.",
		"Cash gifts to charities count up to $2,000 (line 12f).")
	// a single filer: up to $1,000
	ha := newSingleParent(t, singleParentPeople, singleParentProfile)
	ha.putSection(2026, "charity", `{"gifts":[{"id":"g1","organization":"Goodwill","date":"2026-05-01","kind":"items","amount":30000,"description":"Toys"}]}`)
	f = wantFinding(t, ha.figure(), "C02:gifts", Note, "Gifts of items count only when you itemize.", "Cash gifts to charities count up to $1,000 (line 12f).")
	if f.Target.Kind != TargetTopic || f.Target.Topic != "charity" {
		t.Errorf("C02 without cash gifts %+v", f.Target)
	}
	// only cash: nothing to say
	ha.putSection(2026, "charity", `{"gifts":[{"id":"g1","organization":"Food bank","date":"2026-05-01","kind":"cash","amount":30000}]}`)
	wantNone(t, ha.figure(), "C02")
}

func TestC03EducationBlocked(t *testing.T) {
	hh := newFerrante(t)
	hh.putSection(2026, "education", `{"students":[{"person":"leo","credit":"auto","aotcClaimedFourYears":false,"halfTime":true,"completedFirstFourYears":false,"felonyDrugConviction":false}]}`)
	res := hh.figure()
	f := wantFinding(t, res, "C03:education", Note,
		fmt.Sprintf("Education credits aren't available: your income (%s) is over the $180,000 limit for a joint return.", Money(res.Totals.AGI)), "")
	if res.Totals.AGI <= 180000 || f.Target.Kind != TargetTopic || f.Target.Topic != "education" {
		t.Errorf("C03 %+v", f)
	}
	wellFormed(t, res)
	// married filing separately: no education credit at any income
	hm := newHousehold(t, 2026, "return")
	hm.putSection(0, "people", `{"taxpayer":{"firstName":"Walt","lastName":"Berg","birthDate":"1970-01-05","idKind":"ssn"},
	 "spouse":{"firstName":"June","lastName":"Berg","birthDate":"1972-04-05","idKind":"ssn"},
	 "dependents":[{"id":"kit","firstName":"Kit","lastName":"Berg","birthDate":"2006-02-01","idKind":"ssn","relationship":"son","citizenship":"usCitizen"}]}`)
	hm.putSection(2026, "profile", `{"married": true, "filingStatus": "mfs",
	 "address": {"street":"9 Elm St","apt":"","city":"Bend","state":"OR","zip":"97701","country":"","province":"","postalCode":""},
	 "you": {"usStatus": true}, "spouse": {"usStatus": true}, "digitalAssets": false,
	 "dependents":[{"person":"kit","monthsLivedWithYou":12,"livedInUs":true,"student":true}]}`)
	hm.addDocument("w2", "W-2 Bend Co", "taxpayer", `{"status":"paper","issuerName":"Bend Co","box1":4000000,"box2":300000,"box3":4000000,"box4":248000,"box5":4000000,"box6":58000}`)
	hm.addDocument("1098t", "1098-T Bend College", "kit", `{"status":"paper","issuerName":"Bend College","box1":400000}`)
	hm.putSection(2026, "education", `{"students":[{"person":"kit","credit":"auto","aotcClaimedFourYears":false,"halfTime":true,"completedFirstFourYears":false,"felonyDrugConviction":false}]}`)
	wantFinding(t, hm.figure(), "C03:education", Note, "Education credits aren't available when you're married filing separately.", "")

	// a lower income: the credit applies
	ha := newSingleParent(t, singleParentPeople, singleParentProfile)
	addStudent(ha)
	ha.putSection(2026, "education", `{"students":[{"person":"sam","credit":"auto","aotcClaimedFourYears":false,"halfTime":true,"completedFirstFourYears":false,"felonyDrugConviction":false}]}`)
	if r := ha.figure(); len(findingsOf(r, "C03")) != 0 || !included(r, "f8863") {
		t.Errorf("C03 at $52,000: %s", codesOf(r))
	}
}

// included reports whether the return includes a form.
func included(res *engine.YearResult, id string) bool {
	for _, f := range res.Forms {
		if f.ID == id {
			return true
		}
	}
	return false
}

// addStudent adds Sam (19, a full-time student) to the single parent's
// household, with his Form 1098-T.
func addStudent(hh *household) {
	hh.putSection(0, "people", strings.Replace(singleParentPeople, `"dependents": [`,
		`"dependents": [{"id":"sam","firstName":"Sam","lastName":"Ruiz","birthDate":"2007-03-01","idKind":"ssn","relationship":"son","citizenship":"usCitizen"},`, 1))
	hh.putSection(2026, "profile", strings.Replace(singleParentProfile, `"dependents": [`,
		`"dependents": [{"person":"sam","monthsLivedWithYou":12,"livedInUs":true,"student":true},`, 1))
	hh.addDocument("1098t", "1098-T Valley College", "sam", `{"status":"paper","issuerName":"Valley College","issuerTin":"93-5555555","box1":600000}`)
}

func TestC04AOTCYears(t *testing.T) {
	ha := newSingleParent(t, singleParentPeople, singleParentProfile)
	addStudent(ha)
	ha.putSection(2026, "education", `{"students":[{"person":"sam","credit":"auto","halfTime":true,"completedFirstFourYears":false,"felonyDrugConviction":false}]}`)
	res := ha.figure()
	f := findingByID(res, "C04:education:sam:aotcYears")
	if f == nil {
		t.Fatalf("no C04: %s", codesOf(res))
	}
	if f.Kind != Check || f.Title != "Has anyone claimed the American opportunity credit for Sam in 4 earlier years?" || f.AtStake <= 0 ||
		f.Why != fmt.Sprintf("Up to %s at stake.", Money(f.AtStake)) || f.Buttons[0].ID != ButtonAnswer || f.Target.Topic != "education" ||
		f.Target.Field != "education.students.0.aotcClaimedFourYears" || button(f, ButtonMarkChecked) == nil {
		t.Errorf("C04 %+v target %+v", f, f.Target)
	}
	// the amount at stake: the same return with "yes" (the lifetime learning credit)
	ha.putSection(2026, "education", `{"students":[{"person":"sam","credit":"auto","aotcClaimedFourYears":true,"halfTime":true,"completedFirstFourYears":false,"felonyDrugConviction":false}]}`)
	yes := ha.figure()
	if d := (yes.Totals.TotalTax - yes.Totals.Payments) - (res.Totals.TotalTax - res.Totals.Payments); d != f.AtStake {
		t.Errorf("at stake %d, the other answer changes %d", f.AtStake, d)
	}
	wantNone(t, yes, "C04")
	wellFormed(t, res)

	// at the Ferrantes' income the answer changes nothing: no question
	hh := newFerrante(t)
	hh.putSection(2026, "education", `{"students":[{"person":"leo","credit":"auto"}]}`)
	if r := hh.figure(); findingByID(r, "C04:education:leo:aotcYears") != nil {
		t.Errorf("C04 at a blocked income")
	}
}

func TestC05SeniorOutOfReach(t *testing.T) {
	hh := newFerrante(t)
	res := hh.figure()
	f := wantFinding(t, res, "C05:taxpayer", Note, "Harold turns 65 in 2029, after the extra deduction for people 65 or older ends (2025 to 2028).", "")
	if f.Buttons[0].Label != "Explain" || f.Target.Kind != TargetHelp || f.Target.Topic != HelpSeniorDeduction {
		t.Errorf("C05 %+v", f)
	}
	if findingByID(res, "C05:spouse") != nil { // Maria turns 65 in 2031
		t.Errorf("C05 for Maria")
	}
	// married filing separately at 66
	hm := newHousehold(t, 2026, "return")
	hm.putSection(0, "people", `{"taxpayer":{"firstName":"Walt","lastName":"Berg","birthDate":"1960-01-05","idKind":"ssn"},
	 "spouse":{"firstName":"June","lastName":"Berg","birthDate":"1962-04-05","idKind":"ssn"},"dependents":[]}`)
	hm.putSection(2026, "profile", `{"married": true, "filingStatus": "mfs",
	 "address": {"street":"9 Elm St","apt":"","city":"Bend","state":"OR","zip":"97701","country":"","province":"","postalCode":""},
	 "you": {"usStatus": true}, "spouse": {"usStatus": true}, "digitalAssets": false}`)
	hm.addDocument("w2", "W-2 Bend Co", "taxpayer", `{"status":"paper","issuerName":"Bend Co","box1":6000000,"box2":600000,"box3":6000000,"box4":372000,"box5":6000000,"box6":87000}`)
	wantFinding(t, hm.figure(), "C05:separate", Note, "The extra deduction for people 65 or older isn't allowed on a separate return.",
		"This deduction needs a joint return when you're married.")
	// jointly, with income past where the deduction ends ($250,000)
	hm.putSection(2026, "profile", `{"married": true, "filingStatus": "mfj",
	 "address": {"street":"9 Elm St","apt":"","city":"Bend","state":"OR","zip":"97701","country":"","province":"","postalCode":""},
	 "you": {"usStatus": true}, "spouse": {"usStatus": true}, "digitalAssets": false}`)
	hm.updateDocument(hm.docID("W-2 Bend Co"), `{"status":"paper","issuerName":"Bend Co","box1":30000000,"box2":6000000,"box3":18450000,"box4":1143900,"box5":30000000,"box6":435000}`)
	r := hm.figure()
	wantFinding(t, r, "C05:income", Note, fmt.Sprintf("The extra deduction for people 65 or older ends at $250,000 of income; yours is %s.", Money(r.Totals.AGI)),
		"It shrinks by 6% of income over $150,000.")
	// under the end of the phase-out it counts
	hm.updateDocument(hm.docID("W-2 Bend Co"), `{"status":"paper","issuerName":"Bend Co","box1":20000000,"box2":4000000,"box3":18450000,"box4":1143900,"box5":20000000,"box6":290000}`)
	wantNone(t, hm.figure(), "C05")
}

func TestC06DeductionsNeedSSN(t *testing.T) {
	hh := newPark(t, 2026, 2600000)
	hh.putSection(0, "people", strings.Replace(parkPeople, `"idKind":"ssn"`, `"idKind":"itin"`, 1))
	hh.updateDocument(hh.docID("W-2 Cascade Mills"), `{"status":"paper","issuerName":"Cascade Mills","issuerTin":"93-7777777",
	 "box1":8000000,"box2":900000,"box3":8000000,"box4":496000,"box5":8000000,"box6":116000,"box12":[{"code":"TT","amount":500000}]}`)
	res := hh.figure()
	f := findingByID(res, "C06:taxpayer")
	if f == nil || f.Kind != Check || f.Title != "The overtime deduction needs a Social Security number that allows work, issued by the due date." ||
		f.AtStake <= 0 || f.Why != fmt.Sprintf("Up to %s at stake.", Money(f.AtStake)) || f.Buttons[0].ID != ButtonAnswer || f.Target.Field != "idKind" {
		t.Fatalf("C06 %+v; findings %s", f, codesOf(res))
	}
	wantNone(t, res, "P03")
	wellFormed(t, res)
	// with a number that allows work the deduction is taken
	hh.putSection(0, "people", parkPeople)
	wantNone(t, hh.figure(), "C06")
	// without overtime, tips or age 65 nothing hangs on the number
	hn := newPark(t, 2026, 2600000)
	hn.putSection(0, "people", strings.Replace(parkPeople, `"idKind":"ssn"`, `"idKind":"itin"`, 1))
	wantNone(t, hn.figure(), "C06")
}

func TestC07EarnedIncomeBlocked(t *testing.T) {
	const w2 = `{"status":"paper","issuerName":"Rose City Clinic","issuerTin":"91-1111111","box1":2500000,"box2":100000,
	 "box3":2500000,"box4":155000,"box5":2500000,"box6":36250}`
	// Ana's number doesn't allow work
	ha := newSingleParent(t, strings.Replace(singleParentPeople, `"birthDate":"1990-04-02","idKind":"ssn"`, `"birthDate":"1990-04-02","idKind":"itin"`, 1), singleParentProfile)
	ha.updateDocument(ha.docID("W-2 Rose City Clinic"), w2)
	res := ha.figure()
	f := findingByID(res, "C07:taxpayer")
	if f == nil || f.Kind != Check || f.Title != "You may qualify for the earned income credit, but Ana needs a Social Security number that allows work." ||
		f.AtStake <= 0 || f.Buttons[0].ID != ButtonAnswer || f.Target.Person != "taxpayer" {
		t.Fatalf("C07 %+v; findings %s", f, codesOf(res))
	}
	wellFormed(t, res)
	// Mia's number doesn't allow work: the credit for no children only
	hm := newSingleParent(t, strings.Replace(singleParentPeople, `"birthDate":"2018-06-01","idKind":"ssn"`, `"birthDate":"2018-06-01","idKind":"itin"`, 1), singleParentProfile)
	hm.updateDocument(hm.docID("W-2 Rose City Clinic"), w2)
	r := hm.figure()
	f = findingByID(r, "C07:mia")
	if f == nil || f.Title != "You may qualify for a larger earned income credit, but Mia needs a Social Security number that allows work." || f.AtStake <= 0 {
		t.Fatalf("C07 for Mia %+v; findings %s", f, codesOf(r))
	}
	// everyone's number allows work: the credit is on the return
	hs := newSingleParent(t, singleParentPeople, singleParentProfile)
	hs.updateDocument(hs.docID("W-2 Rose City Clinic"), w2)
	if r := hs.figure(); len(findingsOf(r, "C07")) != 0 || r.Totals.RefundableCredits <= 0 {
		t.Errorf("C07 with valid numbers: %s", codesOf(r))
	}
}

func TestC08CareBenefits(t *testing.T) {
	ha := newSingleParent(t, singleParentPeople, singleParentProfile)
	ha.updateDocument(ha.docID("W-2 Rose City Clinic"), `{"status":"paper","issuerName":"Rose City Clinic","issuerTin":"91-1111111","box1":5200000,"box2":420000,
	 "box3":5200000,"box4":322400,"box5":5200000,"box6":75400,"box10":750000}`)
	ha.putSection(2026, "childcare", `{"providers":[{"id":"p1","name":"Little Oaks Daycare","address":"5 Oak St, Portland, OR 97201","ein":"93-4444444","taxExempt":false,"amountPaid":700000}],
	 "persons":[{"person":"mia","disabledOver12":false,"amount":700000}]}`)
	res := ha.figure()
	// $7,500 of benefits paid $7,000 of care: $500 isn't left out of income
	// (Form 2441 Part III; benefits over the plan's limit are in box 1 already)
	f := wantFinding(t, res, "C08:benefits", Note, "$500 of your dependent care benefits is taxable (line 1e).", "")
	if f.Buttons[0].ID != ButtonExplain || f.Target.Line != "f1040:1e" {
		t.Errorf("C08 %+v", f)
	}
	wellFormed(t, res)
	ha.updateDocument(ha.docID("W-2 Rose City Clinic"), anaW2)
	wantNone(t, ha.figure(), "C08")
}

func TestC09TrumpAccount(t *testing.T) {
	people := strings.Replace(singleParentPeople, `"dependents": [`,
		`"dependents": [{"id":"lily","firstName":"Lily","lastName":"Ruiz","birthDate":"2025-06-01","idKind":"ssn","relationship":"daughter","citizenship":"usCitizen"},`, 1)
	profile := strings.Replace(singleParentProfile, `"dependents": [`, `"dependents": [{"person":"lily","monthsLivedWithYou":12,"livedInUs":true},`, 1)
	ha := newSingleParent(t, people, profile)
	res := ha.figure()
	f := wantFinding(t, res, "C09:lily", Note, "Lily may get a $1,000 Treasury deposit into a Trump account if you elect it on Form 4547.",
		"It doesn't change your Form 1040, and SerieX doesn't make Form 4547.")
	if f.Buttons[0].ID != ButtonLearnMore || f.Target.Topic != HelpForm4547 {
		t.Errorf("C09 %+v", f)
	}
	if findingByID(res, "C09:mia") != nil { // born in 2018
		t.Errorf("C09 for Mia")
	}
	wellFormed(t, res)
	// not a U.S. citizen
	hn := newSingleParent(t, strings.Replace(people, `"citizenship":"usCitizen"},`, `"citizenship":"usResident"},`, 1), profile)
	wantNone(t, hn.figure(), "C09")
	// the 2025 return knows her too; a plan doesn't repeat it
	if p := ha.figurePlan(engine.PlanRequest{Name: "Gift", Plan: plan1("x", "s19", `{"kind":"gift","person":"taxpayer","amount":10000,"label":"Gift"}`).Plan}); len(findingsOf(p, "C09")) != 0 {
		t.Errorf("C09 in a plan")
	}
	_ = context.Background
	_ = calc.Taxpayer
}

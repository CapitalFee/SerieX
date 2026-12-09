package findings

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"seriextax/internal/engine"
	"seriextax/internal/model"
)

// Maria's health savings account in final-ux: family coverage all year,
// $6,000 put in directly.
const ferranteHSA = `{"people":[{"person":"spouse","coverage":["family","family","family","family","family","family","family","family","family","family","family","family"],
 "medicareStart":"","contributions":[{"date":"2026-04-10","amount":600000,"note":""}],"fundingDistribution":0}]}`

// plan1 is a plan of one strategy.
func plan1(name, typ, params string) engine.PlanRequest {
	return engine.PlanRequest{Name: name, Plan: &model.Scenario{Strategies: []model.Strategy{
		{ID: "m1", Type: typ, Enabled: true, Params: json.RawMessage(params)}}}}
}

func TestR01Workplace(t *testing.T) {
	hh := newFerrante(t)
	res := hh.figure()
	f := wantFinding(t, res, "R01:taxpayer", Save, "Harold can still put $14,500 into the 401(k) before tax for 2026: about $3,190 less tax.",
		"Ask payroll before Nov 6.")
	if f.AtStake != 3190 || len(f.Buttons) != 2 || f.Buttons[0].ID != ButtonTryInPlan || f.Buttons[0].Label != "Try it in a plan" ||
		f.Target.Kind != TargetStrategy || f.Target.Strategy != "s01" || f.Target.Person != "taxpayer" || f.Buttons[1].ID != ButtonNotForUs ||
		f.Next != "put $14,500 more into Harold's 401(k) through payroll" {
		t.Errorf("R01 %+v target %+v", f, f.Target)
	}
	// Home's "Next for this household" (engine Home) says a finding in its
	// next words when it picks it (today: the open finding with the most
	// money at stake)
	home, err := hh.eng.Home(context.Background(), hh.h)
	if err != nil {
		t.Fatal(err)
	}
	if home.Next == nil {
		t.Errorf("no next step on Home")
	} else if home.Next.ID == "R01:taxpayer" && (home.Next.Words != "Put $14,500 more into Harold's 401(k) through payroll (up to $3,190 at stake)." ||
		home.Next.Button != "Try it in a plan") {
		t.Errorf("Home's next %+v", home.Next)
	}
	// Maria's W-2 is the real one: her year's pay is settled
	if findingByID(res, "R01:spouse") != nil {
		t.Errorf("R01 for Maria: %s", codesOf(res))
	}
	wellFormed(t, res)

	// the amount at stake is the plan's: the same move through the Plan step
	plan := hh.figurePlan(plan1("401k", "s01", `{"person":"taxpayer","amount":14500}`))
	if d := res.Totals.TotalTax - plan.Totals.TotalTax; d != f.AtStake {
		t.Errorf("the plan saves %d, the finding says %d", d, f.AtStake)
	}
	// a plan's what-if doesn't repeat the ways to save of your return
	if findingByID(plan, "R01:taxpayer") != nil {
		t.Errorf("R01 in a plan")
	}

	// "Not for us" sticks by id
	if _, err := SaveDecision(context.Background(), hh.h, 2026, res, "R01:taxpayer", Dismissed, "", fixedNow()); err != nil {
		t.Fatal(err)
	}
	if f := findingByID(hh.figure(), "R01:taxpayer"); f == nil || f.Decision == nil || f.Decision.Status != Dismissed {
		t.Errorf("dismissed R01 %+v", f)
	}

	// after his last 2026 paycheck (Dec 18) nothing can go in
	wantNone(t, hh.figureOn(day(2026, time.December, 20)), "R01")
	wantNone(t, hh.figureOn(day(2027, time.February, 1)), "R01")

	// an estimated W-2 without a pay stub: the paychecks left aren't known,
	// so the room is what the pay left in the year can hold (the S01 card's
	// count, from Nov 1 to Dec 31)
	hm := newFerrante(t)
	hm.updateDocument(hm.docID("W-2 Lakeview School District"), `{"status":"estimate","estimate":{"method":"lastYear","asOf":"2026-10-01"},
	 "issuerName":"Lakeview School District","issuerTin":"93-1234567","box1":6288000,"box2":750000,"box3":6588000,"box4":408456,"box5":6588000,
	 "box6":95526,"box12":[{"code":"E","amount":300000}],"retirementPlan":true}`)
	r := hm.figure()
	f = findingByID(r, "R01:spouse")
	if f == nil || f.Why != "Ask payroll before the last paycheck of 2026." || !strings.HasPrefix(f.Title, "Maria can still put $11,010 into the 403(b) before tax for 2026: about $") {
		t.Errorf("R01 for Maria %+v; findings %s", f, codesOf(r))
	}

	// a planning year still ahead: every paycheck is left
	hp := newHousehold(t, 2027, "planning")
	hp.putSection(0, "people", ferrantePeople)
	hp.putSection(2027, "profile", strings.Replace(ferranteProfile, `"you": {"usStatus": true}, "spouse": {"usStatus": true},`, ``, 1))
	hp.addDocument("w2", "W-2 Brightline Logistics", "taxpayer", `{"status":"estimate","estimate":{"method":"lastYear","asOf":"2026-11-01"},"issuerName":"Brightline Logistics","issuerTin":"12-3456789",
	 "box1":15200000,"box2":2430000,"box3":16200000,"box4":1004400,"box5":16200000,"box6":234900,"box12":[{"code":"D","amount":1000000}],"retirementPlan":true}`)
	r = hp.figure()
	f = findingByID(r, "R01:taxpayer")
	if f == nil || f.Why != "Ask payroll before the first paycheck of 2027." || !strings.Contains(f.Title, " into the 401(k) before tax for 2027: about $") {
		t.Errorf("R01 for 2027 %+v; findings %s", f, codesOf(r))
	}
	wellFormed(t, r)
}

func TestR02RothCatchUp(t *testing.T) {
	hh := newFerrante(t)
	wantNone(t, hh.figure(), "R02") // last year's wages unknown
	hh.putSection(2026, "planning", `{"priorSocialSecurityWages":[
	 {"person":"taxpayer","employer":"Brightline Logistics","employerEin":"12-3456789","amount":15840000},
	 {"person":"spouse","employer":"Lakeview School District","employerEin":"93-1234567","amount":6442000}]}`)
	res := hh.figure()
	f := wantFinding(t, res, "R02:taxpayer", Note,
		"Harold's catch-up money must go in as Roth money in 2026, because the 2025 Social Security wages from Brightline Logistics were over $150,000.",
		"It won't lower 2026 tax.")
	if f.Buttons[0].Label != "Explain" || f.Target.Kind != TargetStrategy || f.Target.Strategy != "s01" || f.Target.Person != "taxpayer" {
		t.Errorf("R02 %+v", f)
	}
	wantNone(t, res, "R02:spouse")
	if findingByID(res, "R02:spouse") != nil {
		t.Error("R02 for Maria, whose wages were under the threshold")
	}
	// the before-tax room stays $14,500: the catch-up must be Roth
	wantFinding(t, res, "R01:taxpayer", Save, "Harold can still put $14,500 into the 401(k) before tax for 2026: about $3,190 less tax.", "Ask payroll before Nov 6.")
	wellFormed(t, res)
	// the year over: the box 12 codes say what happened
	wantNone(t, hh.figureOn(day(2027, time.January, 5)), "R02")
}

func TestR03HSARoom(t *testing.T) {
	hh := newFerrante(t)
	hh.putSection(2026, "hsa", ferranteHSA)
	res := hh.figure()
	f := wantFinding(t, res, "R03:spouse", Save, "Your health savings account has $3,750 of room left for 2026: about $825 less tax.",
		"You can add it until Apr 15, 2027.")
	if f.AtStake != 825 || f.Buttons[0].ID != ButtonTryInPlan || f.Target.Strategy != "s04" || f.Target.Person != "spouse" || f.Buttons[1].ID != ButtonNotForUs ||
		f.Next != "put $3,750 more into the health savings account by Apr 15, 2027" {
		t.Errorf("R03 %+v target %+v", f, f.Target)
	}
	plan := hh.figurePlan(plan1("HSA", "s04", `{"person":"spouse","amount":3750,"route":"direct"}`))
	if d := res.Totals.TotalTax - plan.Totals.TotalTax; d != f.AtStake {
		t.Errorf("the plan saves %d, the finding says %d", d, f.AtStake)
	}
	wellFormed(t, res)
	// all the room used: nothing left
	hh.putSection(2026, "hsa", strings.Replace(ferranteHSA, `"amount":600000`, `"amount":975000`, 1))
	wantNone(t, hh.figure(), "R03")
	// after the filing deadline the year's room is gone
	hh.putSection(2026, "hsa", ferranteHSA)
	wantNone(t, hh.figureOn(day(2027, time.April, 16)), "R03")
}

func TestR04HSAExcess(t *testing.T) {
	hh := newFerrante(t)
	// the family limit $8,750 plus Maria's $1,000 catch-up: $9,750
	hh.putSection(2026, "hsa", strings.Replace(ferranteHSA, `"amount":600000`, `"amount":1025000`, 1))
	res := hh.figure()
	f := wantFinding(t, res, "R04:spouse", Check, "You put $500 more into the health savings account than the 2026 limit.",
		"Take it out with its earnings by Apr 15, 2027, or a 6% tax applies each year.")
	if f.Buttons[0].ID != ButtonExplain || f.Target.Kind != TargetLine || !strings.HasSuffix(f.Target.Line, "@spouse:49") || button(f, ButtonMarkChecked) == nil {
		t.Errorf("R04 %+v target %+v", f, f.Target)
	}
	wantNone(t, res, "R03")
	wellFormed(t, res)
	// with more time to file the excess can come out until Oct 15
	hh.putSection(2026, "print", `{"extension":{"include":true,"paying":0,"outOfCountry":false}}`)
	wantFinding(t, hh.figure(), "R04:spouse", Check, "You put $500 more into the health savings account than the 2026 limit.",
		"Take it out with its earnings by Oct 15, 2027, or a 6% tax applies each year.")
	wantFinding(t, hh.figureOn(day(2027, time.October, 20)), "R04:spouse", Check, "You put $500 more into the health savings account than the 2026 limit.",
		"It wasn't taken out by Oct 15, 2027, so a 6% tax applies each year it stays in.")
}

func TestR05IRARoom(t *testing.T) {
	hh := newFerrante(t)
	res := hh.figure()
	// both have a workplace plan; the income ($247,251) is past the joint
	// limit for a deduction ($149,000) and inside the Roth IRA phase-out
	for _, p := range []struct{ id, name string }{{"taxpayer", "Harold"}, {"spouse", "Maria"}} {
		f := wantFinding(t, res, "R05:"+p.id, Note, p.name+" can still put up to $8,600 into an IRA for 2026 until Apr 15, 2027.",
			"At your income it can't be deducted; a Roth IRA is allowed, but less than the full amount.")
		if f.AtStake != 0 || f.Buttons[0].Label != "Explain" || f.Target.Strategy != "s03" || f.Target.Person != p.id {
			t.Errorf("R05 %+v", f)
		}
	}
	wellFormed(t, res)
	// money already put in for the year
	hh.putSection(2026, "ira", `{"people":[{"person":"spouse","contributions":[{"kind":"roth","date":"2026-03-01","amount":300000,"note":""}],"yearEndValue":0,"able":0}]}`)
	wantFinding(t, hh.figure(), "R05:spouse", Note, "Maria can still put up to $5,600 into an IRA for 2026 until Apr 15, 2027.",
		"At your income it can't be deducted; a Roth IRA is allowed, but less than the full amount.")

	// a deduction is possible: no note (S03 is then a way to save)
	ha := newSingleParent(t, singleParentPeople, singleParentProfile)
	wantNone(t, ha.figure(), "R05")

	// Harold without a workplace plan: with only his spouse covered, part of
	// his money can be deducted at $247,251 (the deduction shrinks from
	// $242,000 to $252,000); Maria, covered, can deduct none
	hp := newFerrante(t)
	hp.updateDocument(hp.docID("W-2 Brightline Logistics"), strings.Replace(strings.Replace(ferranteDocs[0].data,
		`"box12":[{"code":"D","amount":1000000}],"retirementPlan":true,`, ``, 1), `"ytdRetirement":846154,`, `"ytdRetirement":0,`, 1))
	r := hp.figure()
	if findingByID(r, "R05:taxpayer") != nil || findingByID(r, "R05:spouse") == nil {
		t.Errorf("R05 with one spouse covered: %s", codesOf(r))
	}

	// after the filing deadline
	wantNone(t, hh.figureOn(day(2027, time.April, 16)), "R05")
}

// Rosa Alvarez, 75 in 2026, single, with a traditional IRA of $500,000 on
// Dec 31, 2025.
const rosaPeople = `{"taxpayer": {"firstName":"Rosa","lastName":"Alvarez","birthDate":"1951-05-20","idKind":"ssn"},"spouse": null,"dependents": []}`

func newRosa(t *testing.T, birth string) *household {
	t.Helper()
	hh := newHousehold(t, 2026, "return")
	hh.putSection(0, "people", strings.Replace(rosaPeople, "1951-05-20", birth, 1))
	hh.putSection(2026, "profile", strings.Replace(parkProfile, `"you": {"usStatus": true}`, `"you": {"usStatus": true}`, 1))
	hh.putSection(2026, "planning", `{"retirementBalances":[{"person":"taxpayer","kind":"traditionalIra","balance":50000000}]}`)
	return hh
}

func TestR06Required(t *testing.T) {
	hh := newRosa(t, "1951-05-20")
	res := hh.figure()
	// $500,000 / 24.6 (age 75, Uniform Lifetime Table) = $20,325.20
	f := wantFinding(t, res, "R06:taxpayer", Check, "Rosa must take at least $20,325 from the IRA by Dec 31, 2026.",
		"A missed amount costs 25% of the shortfall.")
	if f.Buttons[0].Label != "Explain" || f.Target.Kind != TargetHelp || f.Target.Topic != HelpRequiredWithdrawals || button(f, ButtonMarkChecked) == nil {
		t.Errorf("R06 %+v", f)
	}
	wellFormed(t, res)

	// $5,000 already out
	hh.addDocument("1099r", "1099-R Pacific IRA", "taxpayer", `{"status":"paper","issuerName":"Pacific Trust","box1":500000,"box2a":500000,"box4":50000,"box7":["7"],"iraSepSimple":true}`)
	wantFinding(t, hh.figure(), "R06:taxpayer", Check, "Rosa must take at least $15,325 more from the IRA by Dec 31, 2026.",
		"The required withdrawal for 2026 is $20,325; $5,000 is out so far. A missed amount costs 25% of the shortfall.")
	// the year over and still short
	wantFinding(t, hh.figureOn(day(2027, time.February, 1)), "R06:taxpayer", Check, "Rosa's required withdrawal of $20,325 for 2026 wasn't taken in full by Dec 31, 2026.",
		"The $15,325 shortfall costs 25% (Form 5329), or 10% when it is taken out within the correction window.")
	// all of it out
	hh.addDocument("1099r", "1099-R Pacific IRA 2", "taxpayer", `{"status":"paper","issuerName":"Pacific Trust","box1":1600000,"box2a":1600000,"box4":0,"box7":["7"],"iraSepSimple":true}`)
	wantNone(t, hh.figure(), "R06")

	// the first year (73 in 2026, born 1953) may wait until Apr 1, 2027
	h73 := newRosa(t, "1953-08-01")
	// $500,000 / 26.5 = $18,867.92
	wantFinding(t, h73.figure(), "R06:taxpayer", Check, "Rosa must take at least $18,868 from the IRA by Apr 1, 2027.",
		"A missed amount costs 25% of the shortfall.")
	// not yet the age, or no balance known
	wantNone(t, newRosa(t, "1960-01-01").figure(), "R06")
	hn := newRosa(t, "1951-05-20")
	hn.putSection(2026, "planning", `{}`)
	wantNone(t, hn.figure(), "R06")
}

func TestR07Attach(t *testing.T) {
	hh := newFerrante(t)
	res := hh.figure()
	meridian := hh.docID("Meridian Brokerage statement")
	f := wantFinding(t, res, "R07:doc:"+itoa(meridian), Note,
		"Attach the 1099-R from Meridian Brokerage to your return: federal tax was withheld from it.", "")
	if len(f.Buttons) != 0 || f.Blocks {
		t.Errorf("R07 %+v", f)
	}
	r := newRosa(t, "1951-05-20")
	id := r.addDocument("1099r", "1099-R Pacific IRA", "taxpayer", `{"status":"paper","issuerName":"Pacific Trust","box1":500000,"box2a":500000,"box4":50000,"box7":["7"],"iraSepSimple":true}`)
	r.addDocument("1099r", "1099-R no tax", "taxpayer", `{"status":"paper","issuerName":"Harbor Annuity","box1":100000,"box2a":100000,"box4":0,"box7":["7"]}`)
	rr := r.figure()
	wantFinding(t, rr, "R07:doc:"+itoa(id), Note, "Attach the 1099-R from Pacific Trust to your return: federal tax was withheld from it.", "")
	if len(findingsOf(rr, "R07")) != 1 {
		t.Errorf("R07 for a 1099-R without tax withheld: %s", codesOf(rr))
	}
	wellFormed(t, rr)
	// a plan's what-if, and a planning-only year, file nothing
	if p := hh.figurePlan(plan1("401k", "s01", `{"person":"taxpayer","amount":1000}`)); len(findingsOf(p, "R07")) != 0 {
		t.Errorf("R07 in a plan")
	}
	hp := newHousehold(t, 2027, "planning")
	hp.putSection(0, "people", rosaPeople)
	hp.addDocument("1099r", "1099-R Pacific IRA", "taxpayer", `{"status":"estimate","issuerName":"Pacific Trust","box1":500000,"box2a":500000,"box4":50000,"box7":["7"],"iraSepSimple":true}`)
	wantNone(t, hp.figure(), "R07")
	_ = fmt.Sprint
}

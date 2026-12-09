package calc

import (
	"encoding/json"
	"errors"
	"fmt"
	"math/rand/v2"
	"reflect"
	"regexp"
	"strings"
	"testing"
)

func eicChild(first, birth, relationship string) EICChild {
	return EICChild{ID: "id-" + first, FirstName: first, LastName: "Doe", BirthDate: birth, Relationship: relationship, MonthsInUS: 12, ValidSSN: true}
}

// Credits research examples EIC-1 and EIC-2 (section 6.5) and the 2026
// examples, through the whole return.
func TestEICExamples(t *testing.T) {
	// EIC-1, 2025 single, one child, wages 28,000 = AGI: the table row
	// 28,000-28,050 gives 3,581 (4,328 - 15.98% x 4,675 = 3,580.94). Worksheet
	// A: AGI equals earned income, so line 6 = line 2. Schedule 8812 line 18a
	// takes earned income from the worksheet: 28,000. Tax: 28,000 - 15,750 =
	// 12,250, middle 12,275: 1,192.50 + 12% x 350 = 1,234.50, so 1,235; the
	// child tax credit uses it all; 16a = 965 = line 28.
	in := Input{Year: 2025, FilingStatus: "single", Taxpayer: person("1990-01-01"), Dependents: []Dependent{child("2015-05-01")}, W2s: []W2{w2(Taxpayer, 28000)}}
	in.CreditForms.EIC.Children = []EICChild{eicChild("Sam", "2015-05-01", "son")}
	res := mustCompute(t, in)
	expect(t, res, "f1040", map[string]int64{"ws.eic.children": 1, "ws.eics5.1": 28000, "ws.eics5.5": 28000, "ws.eica.1": 28000, "ws.eica.2": 3581,
		"ws.eica.3": 28000, "ws.eica.5": 0, "ws.eica.6": 3581, "27a": 3581, "19": 1235, "28": 965, "32": 4546})
	expect(t, res, "f1040s8", map[string]int64{"16a": 965, "18a": 28000, "27": 965})
	sei := res.Form("f1040sei")
	if sei == nil || sei.Text["1.child1.first"] != "Sam" || sei.Lines["3.child1"] != 2015 || sei.Text["5.child1"] != "Son" || sei.Lines["6.child1"] != 12 ||
		sei.Checks["4a.child1.yes"] || sei.Checks["4a.child1.no"] || sei.Text["ws.ref.child1"] != "id-Sam" {
		t.Fatalf("Schedule EIC: %+v", sei)
	}
	// Schedule EIC sits after Schedule 3 and before Schedule 8812 (43 between 3 and 47).
	var order []string
	for _, f := range res.Forms {
		order = append(order, f.ID)
	}
	if idx(order, "f1040sei") < idx(order, "f1040s3") || idx(order, "f1040sei") > idx(order, "f1040s8") {
		t.Errorf("form order %v", order)
	}

	// EIC-2, 2025 joint, two children, wages 40,000 and 2,000 of interest
	// (AGI 42,000): earned income gives 5,140; AGI is over the 30,470 start,
	// so it is looked up too: 4,719, the smaller.
	in = Input{Year: 2025, FilingStatus: "mfj", Taxpayer: person("1985-01-01"), Spouse: personP("1986-01-01"),
		W2s: []W2{w2(Taxpayer, 40000)}, Interest: []Interest{{Payer: "Bank", Interest: Dollars(2000)}}}
	in.CreditForms.EIC.Children = []EICChild{eicChild("Ann", "2014-01-01", "daughter"), eicChild("Ben", "2017-01-01", "son")}
	expect(t, mustCompute(t, in), "f1040", map[string]int64{"ws.eic.inv": 2000, "ws.eica.2": 5140, "ws.eica.3": 42000, "ws.eica.5": 4719, "ws.eica.6": 4719, "27a": 4719})

	// EIC-3, 2026 single, no child, 30 years old, wages 12,000: 575.
	in = Input{Year: 2026, FilingStatus: "single", Taxpayer: person("1996-03-01"), W2s: []W2{w2(Taxpayer, 12000)}}
	in.CreditForms.EIC.MainHomeInUS = true
	res = mustCompute(t, in)
	expect(t, res, "f1040", map[string]int64{"27a": 575})
	if attached(res, "f1040sei") || !res.Form("f1040").Checks["main_home_in_us"] {
		t.Error("no Schedule EIC without a child; the main home box is checked")
	}
	// EIC-4, 2026 head of household, three children, wages 15,000: 6,761.
	in = Input{Year: 2026, FilingStatus: "hoh", Taxpayer: person("1990-01-01"), W2s: []W2{w2(Taxpayer, 15000)}}
	in.CreditForms.EIC.Children = []EICChild{eicChild("A", "2012-01-01", "son"), eicChild("B", "2014-01-01", "daughter"), eicChild("C", "2016-01-01", "son"), eicChild("D", "2018-01-01", "son")}
	res = mustCompute(t, in)
	expect(t, res, "f1040", map[string]int64{"ws.eic.children": 4, "27a": 6761})
	if sei := res.Form("f1040sei"); sei == nil || sei.Text["1.child3.first"] != "C" || sei.Text["1.child4.first"] != "" {
		t.Errorf("Schedule EIC lists three children: %+v", sei)
	}
	// EIC-5, 2026 joint, one child, wages 31,170: 4,427.
	in = Input{Year: 2026, FilingStatus: "mfj", Taxpayer: person("1988-01-01"), Spouse: personP("1989-01-01"), W2s: []W2{w2(Taxpayer, 31170)}}
	in.CreditForms.EIC.Children = []EICChild{eicChild("A", "2020-01-01", "fosterChild")}
	expect(t, mustCompute(t, in), "f1040", map[string]int64{"27a": 4427})
}

func idx(list []string, s string) int {
	for i, v := range list {
		if v == s {
			return i
		}
	}
	return -1
}

// The steps that stop the credit, and line 27c.
func TestEICEligibility(t *testing.T) {
	base := func() Input {
		in := Input{Year: 2025, FilingStatus: "single", Taxpayer: person("1990-01-01"), W2s: []W2{w2(Taxpayer, 20000)}}
		in.CreditForms.EIC.Children = []EICChild{eicChild("Sam", "2015-05-01", "son")}
		return in
	}
	// One child, 20,000: on the plateau, 4,328.
	expect(t, mustCompute(t, base()), "f1040", map[string]int64{"27a": 4328})

	// Investment income of 12,000 is over 11,950.
	in := base()
	in.Dividends = []Dividends{{Payer: "Fund", Ordinary: Dollars(12000)}}
	res := mustCompute(t, in)
	expect(t, res, "f1040", map[string]int64{"ws.eic.inv": 12000, "27a": 0})
	if !hasNote(res, "Investment income of $12,000 is over the $11,950 limit") || res.Form("f1040").Checks["27c"] {
		t.Errorf("investment income stop: %v", res.Notes)
	}
	// Income from renting personal property counts less its expenses:
	// 13,000 on Schedule 1 line 8l less 1,000 on line 24b is 12,000, over
	// 11,950. Both lines are linked, so the trace reaches them.
	in = base()
	in.Income.Line8 = []LineAmount{{Line: "8l", Amount: Dollars(13000)}}
	in.Adjustments.Other = []LineAmount{{Line: "24b", Amount: Dollars(1000)}}
	res = mustCompute(t, in)
	expect(t, res, "f1040", map[string]int64{"ws.eic.inv": 12000, "27a": 0})
	if e := res.Form("f1040").Explain["ws.eic.inv"]; len(e.Inputs) != 6 || e.Inputs[4].Line != "f1040s1:8l" || e.Inputs[4].Cents != 1300000 ||
		e.Inputs[5].Line != "f1040s1:24b" || e.Inputs[5].Cents != -100000 {
		t.Errorf("investment income inputs: %+v", e.Inputs)
	}
	creditExplainRefs(t, "rental of personal property", res)
	// The filer has only an ITIN: line 27c, and finding C07's words.
	in = base()
	in.Taxpayer = Person{Name: "Ana", BirthDate: "1990-01-01", HasITIN: true}
	res = mustCompute(t, in)
	if res.Form("f1040").Lines["27a"] != 0 || !res.Form("f1040").Checks["27c"] || !hasNote(res, "but Ana needs a Social Security number that allows work") {
		t.Errorf("SSN stop: %v %v", res.Form("f1040").Checks, res.Notes)
	}
	// The filer could be another person's qualifying child.
	in = base()
	in.CreditForms.Taxpayer.QualifyingChildOfAnother = true
	res = mustCompute(t, in)
	if res.Form("f1040").Lines["27a"] != 0 || !res.Form("f1040").Checks["27c"] {
		t.Error("qualifying child of another person")
	}
	// Chosen not to claim it.
	in = base()
	in.CreditForms.EIC.NotClaimed = true
	res = mustCompute(t, in)
	if res.Form("f1040").Lines["27a"] != 0 || !res.Form("f1040").Checks["27c"] || attached(res, "f1040sei") {
		t.Error("not claimed")
	}
	// AGI at the end of the phase-out: none, and no box.
	in = base()
	in.W2s = []W2{w2(Taxpayer, 50434)}
	res = mustCompute(t, in)
	if res.Form("f1040").Lines["27a"] != 0 || res.Form("f1040").Checks["27c"] || hasNote(res, "earned income credit") {
		t.Error("above the limit the credit simply doesn't apply")
	}
	// No earned income at all: the credit doesn't apply, and line 27c stays empty.
	in = Input{Year: 2025, FilingStatus: "single", Taxpayer: person("1990-01-01"), Interest: []Interest{{Payer: "Bank", Interest: Dollars(5000)}}}
	in.CreditForms.EIC.MainHomeInUS = true
	if res := mustCompute(t, in); res.Form("f1040").Checks["27c"] || res.Form("f1040").Lines["27a"] != 0 {
		t.Error("no earned income")
	}

	// Married filing separately: only under the separated spouse rule, in the
	// single column: 25,000 with one child is 4,060.
	in = base()
	in.FilingStatus = "mfs"
	in.W2s = []W2{w2(Taxpayer, 25000)}
	mfsNote := "The earned income credit isn't allowed when married filing separately, unless a qualifying child lived with you for more than half of 2025 and you lived apart from your spouse for the last 6 months of the year"
	if res := mustCompute(t, in); res.Form("f1040").Lines["27a"] != 0 || !hasNote(res, mfsNote) || res.Form("f1040").Checks["27c"] {
		t.Errorf("married filing separately without the special rule: %v", res.Notes)
	}
	// Above the end of the range for one child (50,434) the rule wouldn't
	// help, so there is no note.
	high := in
	high.W2s = []W2{w2(Taxpayer, 51000)}
	if res := mustCompute(t, high); hasNote(res, "earned income credit") {
		t.Errorf("no note when the income is out of range: %v", res.Notes)
	}
	in.CreditForms.EIC.LivedApartLast6Months = true
	res = mustCompute(t, in)
	expect(t, res, "f1040", map[string]int64{"27a": 4060})
	if !res.Form("f1040").Checks["lived_apart_from_spouse"] || hasNote(res, mfsNote) {
		t.Error("the separated spouse box")
	}
}

// The rules for a filer without a qualifying child (with a valid SSN).
func TestEICWithoutQualifyingChild(t *testing.T) {
	base := func(birth string) Input {
		in := Input{Year: 2025, FilingStatus: "single", Taxpayer: person(birth), W2s: []W2{w2(Taxpayer, 15000)}}
		in.CreditForms.EIC.MainHomeInUS = true
		return in
	}
	// Age 35, 15,000: row 15,000-15,050, 312.
	expect(t, mustCompute(t, base("1990-01-01")), "f1040", map[string]int64{"27a": 312})
	// The age dates of the 2025 instructions: born after December 31, 1960
	// and before January 2, 2001.
	for birth, want := range map[string]int64{"1961-01-01": 312, "1960-12-31": 0, "2001-01-01": 312, "2001-01-02": 0} {
		if got := mustCompute(t, base(birth)).Form("f1040").Lines["27a"]; got != want {
			t.Errorf("born %s: %d, want %d", birth, got, want)
		}
	}
	// Main home outside the United States: no credit, line 27c.
	in := base("1990-01-01")
	in.CreditForms.EIC.MainHomeInUS = false
	res := mustCompute(t, in)
	if res.Form("f1040").Lines["27a"] != 0 || !res.Form("f1040").Checks["27c"] {
		t.Error("main home outside the United States")
	}
	// Someone can claim the filer.
	in = base("1990-01-01")
	in.TaxpayerCanBeClaimed = true
	if mustCompute(t, in).Form("f1040").Lines["27a"] != 0 {
		t.Error("a claimable filer")
	}
	// A married head of household without a qualifying child.
	in = base("1990-01-01")
	in.FilingStatus = "hoh"
	in.CreditForms.EIC.MarriedHOH = true
	if mustCompute(t, in).Form("f1040").Lines["27a"] != 0 {
		t.Error("married head of household without a child")
	}
	// A child without a valid SSN: the filer gets the credit for no children
	// (312) and still lists the child on Schedule EIC.
	in = base("1990-01-01")
	kid := eicChild("Lia", "2018-01-01", "daughter")
	kid.ValidSSN = false
	in.CreditForms.EIC.Children = []EICChild{kid}
	res = mustCompute(t, in)
	expect(t, res, "f1040", map[string]int64{"ws.eic.children": 0, "27a": 312})
	if sei := res.Form("f1040sei"); sei == nil || sei.Text["1.child1.first"] != "Lia" {
		t.Error("the child without an SSN goes on Schedule EIC")
	}
	if !hasNote(res, "Lia Doe has no Social Security number valid for work") {
		t.Errorf("notes: %v", res.Notes)
	}
}

// A married filer whose only qualifying child has no valid SSN still meets
// the separated spouse rule (2025 instructions, Step 3 question 6: "Skip Step
// 4; go to Step 5"; Publication 596, Rule 3: "you may still qualify to claim
// a self-only EIC"), so the credit for no children applies, with the age,
// home and dependent tests of filers without a qualifying child.
func TestEICSeparatedSpouseChildWithoutSSN(t *testing.T) {
	base := func(st string) Input {
		in := Input{Year: 2025, FilingStatus: st, Taxpayer: person("1995-01-01"), W2s: []W2{w2(Taxpayer, 12000)}}
		kid := eicChild("Sam", "2016-03-01", "son")
		kid.ValidSSN = false
		in.CreditForms.EIC = EIC{Children: []EICChild{kid}, MainHomeInUS: true}
		return in
	}
	// Married filing separately, lived apart the last 6 months, wages 12,000:
	// the printed 2025 EIC Table row 12,000-12,050, no children, 542 (649 -
	// 7.65% x (12,025 - 10,620) = 541.52). The standard deduction leaves no
	// tax, so all of it is refunded.
	mfs := base("mfs")
	mfs.CreditForms.EIC.LivedApartLast6Months = true
	res := mustCompute(t, mfs)
	expect(t, res, "f1040", map[string]int64{"ws.eic.children": 0, "ws.eica.1": 12000, "ws.eica.2": 542, "ws.eica.6": 542, "22": 0, "27a": 542, "32": 542, "34": 542})
	f := res.Form("f1040")
	if !f.Checks["lived_apart_from_spouse"] || f.Checks["27c"] {
		t.Errorf("boxes: %v", f.Checks)
	}
	if sei := res.Form("f1040sei"); sei == nil || sei.Text["1.child1.first"] != "Sam" || sei.Lines["6.child1"] != 12 {
		t.Error("the child without an SSN is listed on Schedule EIC")
	}
	listedNote := "Sam Doe has no Social Security number valid for work, so they don't count for the earned income credit; they are still listed on Schedule EIC."
	if hasNote(res, "isn't allowed to a married person filing separately") || hasNote(res, "isn't allowed when married filing separately") || !hasNote(res, listedNote) {
		t.Errorf("notes: %v", res.Notes)
	}
	// Without the separated spouse rule: no credit, a note that says why, and
	// no word of Schedule EIC, which isn't attached.
	res = mustCompute(t, base("mfs"))
	if res.Form("f1040").Lines["27a"] != 0 || attached(res, "f1040sei") || !hasNote(res, "isn't allowed when married filing separately, unless a qualifying child lived with you") ||
		hasNote(res, "Schedule EIC") || hasNote(res, "Sam Doe has no Social Security number") {
		t.Errorf("married filing separately without the rule: %v", res.Notes)
	}
	// The same under a decree of separate maintenance.
	sep := base("mfs")
	sep.CreditForms.EIC.LegallySeparated = true
	expect(t, mustCompute(t, sep), "f1040", map[string]int64{"27a": 542})
	// A married head of household: the same 542, as for an unmarried head of
	// household or a single filer.
	hoh := base("hoh")
	hoh.CreditForms.EIC.MarriedHOH = true
	expect(t, mustCompute(t, hoh), "f1040", map[string]int64{"27a": 542})
	expect(t, mustCompute(t, base("hoh")), "f1040", map[string]int64{"27a": 542})
	expect(t, mustCompute(t, base("single")), "f1040", map[string]int64{"27a": 542})

	// The tests for filers without a qualifying child still apply: at 22 the
	// filer is under 25...
	young := mfs
	young.Taxpayer = person("2003-06-01")
	res = mustCompute(t, young)
	if res.Form("f1040").Lines["27a"] != 0 || !hasNote(res, "Without a qualifying child who has a valid Social Security number, the earned income credit needs you (or your spouse) to be at least 25") {
		t.Errorf("age test: %d, %v", res.Form("f1040").Lines["27a"], res.Notes)
	}
	// The child's note doesn't speak of Schedule EIC when the credit stops.
	if attached(res, "f1040sei") || hasNote(res, "Schedule EIC") || !hasNote(res, "Sam Doe has no Social Security number valid for work, so they don't count for the earned income credit.") {
		t.Errorf("child note without Schedule EIC: %v", res.Notes)
	}
	// ...and the main home must be in the United States (line 27c).
	abroad := mfs
	abroad.CreditForms.EIC.MainHomeInUS = false
	res = mustCompute(t, abroad)
	if res.Form("f1040").Lines["27a"] != 0 || !res.Form("f1040").Checks["27c"] {
		t.Error("main home test")
	}
	// Married filing separately with no qualifying child at all: the separated
	// spouse rule needs one, so no credit.
	none := mfs
	none.CreditForms.EIC.Children = nil
	res = mustCompute(t, none)
	if res.Form("f1040").Lines["27a"] != 0 || !hasNote(res, "Without a qualifying child, the earned income credit isn't allowed to a married person filing separately or as head of household.") {
		t.Errorf("no qualifying child: %d, %v", res.Form("f1040").Lines["27a"], res.Notes)
	}
	// A child who fails a qualifying child test (5 months in the United
	// States) doesn't count for the rule either.
	away := base("mfs")
	away.CreditForms.EIC.LivedApartLast6Months = true
	away.CreditForms.EIC.Children[0].MonthsInUS = 5
	if mustCompute(t, away).Form("f1040").Lines["27a"] != 0 {
		t.Error("a child who isn't a qualifying child")
	}
}

// Worksheet B line 4b zero or less (a business loss larger than the wages):
// no credit, and line 27c is checked as the worksheet says. Without any
// self-employment, no earned income leaves line 27c empty.
func TestEICWorksheetBLoss(t *testing.T) {
	// 2025 single, one child, wages 8,000 and a Schedule C loss of 10,000
	// (receipts 5,000, supplies 15,000): no Schedule SE. Step 5 line 5 =
	// 8,000; Worksheet B line 2c = -10,000; 4a = 8,000; 4b = -2,000.
	in := Input{Year: 2025, FilingStatus: "single", Taxpayer: person("1990-01-01"), W2s: []W2{w2(Taxpayer, 8000)}}
	in.SelfEmployment.Businesses = []Business{seShop(Taxpayer, "Shop", 5000, BusinessExpenses{Supplies: Dollars(15000)})}
	in.CreditForms.EIC.Children = []EICChild{eicChild("Sam", "2015-05-01", "son")}
	res := mustCompute(t, in)
	expect(t, res, "f1040", map[string]int64{"11a": -2000, "ws.eics5.5": 8000, "ws.eicb.2c": -10000, "ws.eicb.4a": 8000, "ws.eicb.4b": -2000, "27a": 0})
	if !res.Form("f1040").Checks["27c"] || !hasNote(res, eicNoEarnedMessage) || attached(res, "f1040sei") {
		t.Errorf("line 27c: %v, notes %v", res.Form("f1040").Checks, res.Notes)
	}
	// Line 2c points to the Schedule C, so the trace reaches its income.
	if e := res.Form("f1040").Explain["ws.eicb.2c"]; len(e.Inputs) != 1 || e.Inputs[0].Line != "f1040sc@taxpayer:31" || e.Inputs[0].Cents != -1000000 {
		t.Errorf("line 2c inputs: %+v", e.Inputs)
	}
	creditExplainRefs(t, "Worksheet B with a loss", res)
	// The filer has only an ITIN: line 27c at Step 1, but not finding C07's
	// "you may qualify", because the credit can't apply.
	itin := in
	itin.Taxpayer = Person{Name: "Ana", BirthDate: "1990-01-01", HasITIN: true}
	res = mustCompute(t, itin)
	if !res.Form("f1040").Checks["27c"] || hasNote(res, "You may qualify for the earned income credit") || !hasNote(res, eicNoEarnedMessage) {
		t.Errorf("ITIN with a loss: %v, notes %v", res.Form("f1040").Checks, res.Notes)
	}
	// Investment income over the limit stops at Step 2, without the box.
	inv := in
	inv.Dividends = []Dividends{{Payer: "Fund", Ordinary: Dollars(12000)}}
	res = mustCompute(t, inv)
	if res.Form("f1040").Checks["27c"] || !hasNote(res, "Investment income of $12,000 is over the $11,950 limit") {
		t.Errorf("investment income with a loss: %v, notes %v", res.Form("f1040").Checks, res.Notes)
	}
	// Receipts of 18,000 instead: a 3,000 profit, so Schedule SE (3,000 x
	// 92.35% x 15.3% = 423.88, so 424; half is 212). Worksheet B: 1a =
	// 3,000; 1d = 212; 1e = 2,788; 4b = 10,788. Row 10,750-10,800, one
	// child: 34% x 10,775 = 3,663.50, so 3,664; AGI 10,788 is under the
	// start.
	in.SelfEmployment.Businesses[0].Receipts[0].Amount = Dollars(18000)
	res = mustCompute(t, in)
	expect(t, res, "f1040", map[string]int64{"ws.eicb.1a": 3000, "ws.eicb.1d": 212, "ws.eicb.1e": 2788, "ws.eicb.4b": 10788, "ws.eicb.7": 3664, "27a": 3664})
	if res.Form("f1040").Checks["27c"] {
		t.Error("line 27c with a credit")
	}
	// Line 1a points to the filer's Schedule SE line 3.
	if e := res.Form("f1040").Explain["ws.eicb.1a"]; len(e.Inputs) != 1 || e.Inputs[0].Line != "f1040sse@taxpayer:3" || e.Inputs[0].Cents != 300000 {
		t.Errorf("line 1a inputs: %+v", e.Inputs)
	}
	creditExplainRefs(t, "Worksheet B with Schedule SE", res)
}

// A statutory employee's pay (Schedule C line 1) is earned income on
// Worksheet B line 3, though it is on neither line 1z nor Schedule SE.
func TestEICStatutoryEmployee(t *testing.T) {
	// 2025 single, one child, 20,000 of statutory employee pay and no other
	// income. Step 5 line 5 = 0; Worksheet B line 3 = 20,000 = 4b; AGI
	// 20,000. Row 20,000-20,050, one child: on the plateau, 4,328. Schedule
	// 8812 line 18a takes the 20,000.
	in := Input{Year: 2025, FilingStatus: "single", Taxpayer: person("1990-01-01"), Dependents: []Dependent{child("2015-05-01")}}
	in.SelfEmployment.Businesses = []Business{seStatutory(Taxpayer, "Insurance Agency", 20000)}
	in.CreditForms.EIC.Children = []EICChild{eicChild("Sam", "2015-05-01", "son")}
	res := mustCompute(t, in)
	expect(t, res, "f1040", map[string]int64{"1z": 0, "11a": 20000, "ws.eics5.5": 0, "ws.eicb.1a": 0, "ws.eicb.2c": 0, "ws.eicb.3": 20000, "ws.eicb.4a": 0,
		"ws.eicb.4b": 20000, "ws.eicb.6": 20000, "ws.eicb.7": 4328, "ws.eicb.11": 4328, "27a": 4328})
	expect(t, res, "f1040s8", map[string]int64{"18a": 20000})
	if e := res.Form("f1040").Explain["ws.eicb.3"]; len(e.Inputs) != 1 || e.Inputs[0].Line != "f1040sc@taxpayer:1" {
		t.Errorf("line 3 inputs: %+v", e.Inputs)
	}
}

// The qualifying child tests and the Schedule EIC lines 4a and 4b.
func TestEICChildTests(t *testing.T) {
	in := Input{Year: 2025, FilingStatus: "mfj", Taxpayer: person("1970-01-01"), Spouse: personP("1972-01-01"), W2s: []W2{w2(Taxpayer, 30000)}}
	student := eicChild("Stu", "2003-06-01", "son") // 22, a full-time student
	student.FullTimeStudent = true
	disabled := eicChild("Dee", "1995-01-01", "brother") // 30, disabled
	disabled.Disabled = true
	adult := eicChild("Al", "2006-01-01", "son") // 19, not a student
	away := eicChild("Wy", "2016-01-01", "niece")
	away.MonthsInUS = 6
	parent := eicChild("Pa", "2016-01-01", "parent")
	married := eicChild("Mo", "2008-01-01", "daughter")
	married.MarriedNotDependent = true
	in.CreditForms.EIC.Children = []EICChild{student, disabled, adult, away, parent, married}
	res := mustCompute(t, in)
	// Two qualify (the student and the disabled brother): joint, two
	// children, 30,000 is under the 30,470 start: 7,152.
	expect(t, res, "f1040", map[string]int64{"ws.eic.children": 2, "27a": 7152})
	sei := res.Form("f1040sei")
	if sei.Text["1.child1.first"] != "Stu" || !sei.Checks["4a.child1.yes"] || sei.Checks["4b.child1.yes"] || sei.Checks["4b.child1.no"] ||
		sei.Text["1.child2.first"] != "Dee" || !sei.Checks["4a.child2.no"] || !sei.Checks["4b.child2.yes"] || sei.Text["5.child2"] != "Brother" || sei.Lines["3.child2"] != 1995 {
		t.Errorf("Schedule EIC: %v %v %v", sei.Text, sei.Checks, sei.Lines)
	}
	for _, msg := range []string{"Al Doe doesn't meet the age test", "Wy Doe didn't live with you in the United States for more than half of 2025",
		"Pa Doe isn't a qualifying child", "Mo Doe was married at the end of the year"} {
		if !hasNote(res, msg) {
			t.Errorf("missing note %q", msg)
		}
	}
}

// Self-employment: Worksheet B, with the deductible part of self-employment
// tax subtracted.
func TestEICWorksheetB(t *testing.T) {
	withModule(t, SlotBusinessIncome, func(r *ret) error {
		r.businessIncome += 20000
		r.businessEarned[Taxpayer] += 20000
		return nil
	})
	// 20,000 x 92.35% x 15.3% = 2,825.91, so 2,826; half is 1,413.
	withModule(t, SlotSelfEmployment, func(r *ret) error { r.seTax, r.seDeduction = 2826, 1413; return nil })
	// 2025 single, one child, no wages. Worksheet B: 1a = 20,000; 1d = 1,413;
	// 1e = 18,587 = 4b; AGI is 18,587 too. Row 18,550-18,600: 4,328.
	in := Input{Year: 2025, FilingStatus: "single", Taxpayer: person("1990-01-01")}
	in.CreditForms.EIC.Children = []EICChild{eicChild("Sam", "2015-05-01", "son")}
	res := mustCompute(t, in)
	expect(t, res, "f1040", map[string]int64{"11a": 18587, "ws.eicb.1a": 20000, "ws.eicb.1d": 1413, "ws.eicb.1e": 18587, "ws.eicb.4a": 0, "ws.eicb.4b": 18587,
		"ws.eicb.6": 18587, "ws.eicb.7": 4328, "ws.eicb.8": 18587, "ws.eicb.11": 4328, "27a": 4328})
}

// Medicaid waiver payments and combat pay, both counted only by choice.
func TestEICEarnedIncomeChoices(t *testing.T) {
	// 2025 single, one child, 10,000 of Medicaid waiver payments (line 1d),
	// excluded on Schedule 1 line 8s: AGI 0. Left out of earned income, no
	// credit; counted, 10,000 gives 3,409 (AGI 0 is under the start, so no
	// second look-up).
	in := Input{Year: 2025, FilingStatus: "single", Taxpayer: person("1990-01-01"),
		Income: OtherIncome{MedicaidWaiver: Dollars(10000), Line8: []LineAmount{{Line: "8s", Amount: Dollars(10000)}}}}
	in.CreditForms.EIC.Children = []EICChild{eicChild("Sam", "2015-05-01", "son")}
	res := mustCompute(t, in)
	expect(t, res, "f1040", map[string]int64{"1z": 10000, "11a": 0, "27a": 0})
	in.CreditForms.EIC.IncludeMedicaidWaiver = true
	expect(t, mustCompute(t, in), "f1040", map[string]int64{"ws.eics5.2": 0, "ws.eica.1": 10000, "27a": 3409})

	// Wages 15,000 and 5,000 of nontaxable combat pay (W-2 box 12 code Q),
	// with the line 1i choice: earned income 20,000, so 4,328; AGI 15,000 is
	// under the start. Schedule 8812 line 18a: 20,000 (the combat pay is
	// already in).
	w := w2(Taxpayer, 15000)
	w.Box12 = []Box12{{Code: "Q", Amount: Dollars(5000)}}
	in = Input{Year: 2025, FilingStatus: "single", Taxpayer: person("1990-01-01"), Dependents: []Dependent{child("2015-05-01")}, W2s: []W2{w},
		Income: OtherIncome{CombatPay: Dollars(5000)}}
	in.CreditForms.EIC.Children = []EICChild{eicChild("Sam", "2015-05-01", "son")}
	res = mustCompute(t, in)
	expect(t, res, "f1040", map[string]int64{"1i": 5000, "ws.eics5.5": 20000, "27a": 4328})
	expect(t, res, "f1040s8", map[string]int64{"18a": 20000, "18b": 5000})
	// Line 18a points to the credit's Step 5, not to the Earned Income
	// Worksheet, which isn't used.
	if e := res.Form("f1040s8").Explain["18a"]; len(e.Inputs) != 1 || e.Inputs[0].Line != "f1040:ws.eics5.5" || e.Inputs[0].Cents != 2000000 {
		t.Errorf("line 18a inputs with the choice: %+v", e.Inputs)
	}
	if _, ok := res.Form("f1040s8").Lines["ws.eiw.7"]; ok {
		t.Error("the Earned Income Worksheet isn't used with the earned income credit")
	}
	// Without the choice: 15,000 gives the plateau too (4,328), and line 18a
	// adds the combat pay: 15,000 + 5,000.
	in.Income.CombatPay = Amount{}
	in.W2s[0].Box12[0].Amount = Dollars(5000).From("doc:w2#box12q")
	res = mustCompute(t, in)
	expect(t, res, "f1040", map[string]int64{"ws.eics5.5": 15000, "27a": 4328})
	expect(t, res, "f1040s8", map[string]int64{"18a": 20000})
	if e := res.Form("f1040s8").Explain["18a"]; len(e.Inputs) != 2 || e.Inputs[0].Line != "f1040:ws.eics5.5" || e.Inputs[0].Cents != 1500000 ||
		e.Inputs[1].Line != "" || e.Inputs[1].Cents != 500000 || e.Inputs[1].Src != "doc:w2#box12q" {
		t.Errorf("line 18a inputs without the choice: %+v", e.Inputs)
	}
}

// With the earned income credit, Schedule 8812 takes line 18a from the
// credit's worksheets and Part II-B subtracts line 27a (credits research
// example CTC-2 with the credit).
func TestEICWithChildTaxCredit(t *testing.T) {
	// 2025 head of household, wages 32,000, two children. The credit: row
	// 32,000-32,050, two children: 5,325. Schedule 8812 as in CTC-2: line 14 =
	// 838; 16a = 3,562; 17 = 3,400; 18a = 32,000; 20 = 4,425; line 27 = 3,400.
	// Line 32 = 5,325 + 3,400 = 8,725; refund 8,725.
	in := Input{Year: 2025, FilingStatus: "hoh", Taxpayer: person("1988-01-01"),
		Dependents: []Dependent{child("2015-04-01"), child("2018-09-01")}, W2s: []W2{w2(Taxpayer, 32000)}}
	in.CreditForms.EIC.Children = []EICChild{eicChild("A", "2015-04-01", "son"), eicChild("B", "2018-09-01", "daughter")}
	res := mustCompute(t, in)
	expect(t, res, "f1040", map[string]int64{"19": 838, "27a": 5325, "28": 3400, "32": 8725, "33": 8725, "34": 8725, "35a": 8725})
	expect(t, res, "f1040s8", map[string]int64{"14": 838, "16a": 3562, "17": 3400, "18a": 32000, "20": 4425, "27": 3400})

	// Without children for the credit, but with possible qualifying children
	// among the dependents, the return says the credit may apply.
	in.CreditForms.EIC.Children = nil
	res = mustCompute(t, in)
	expect(t, res, "f1040", map[string]int64{"27a": 0, "28": 3400})
	if !hasNote(res, "The earned income credit may apply: 2 children on this return could be qualifying children.") {
		t.Errorf("hint note: %v", res.Notes)
	}
}

// Schedule 8812 Part II-B (three or more children) subtracts the earned
// income credit on line 24, although Form 1040 line 27a is written after
// Schedule 8812 (review round 2, cases E9 and E5).
func TestEICWithChildTaxCreditPartIIB(t *testing.T) {
	threeKids := func(in *Input) {
		for i, b := range []string{"2014-01-01", "2016-01-01", "2019-01-01"} {
			in.Dependents = append(in.Dependents, child(b))
			in.CreditForms.EIC.Children = append(in.CreditForms.EIC.Children, eicChild(fmt.Sprintf("Kid%d", i+1), b, "son"))
		}
	}
	// E9: 2025 head of household, wages 4,000 with 248 of social security tax
	// and 58 of Medicare tax. The credit for three children: row 4,000-4,050,
	// 45% x 4,025 = 1,811.25, so 1,811 (the printed table agrees); AGI equals
	// earned income. Schedule 8812: line 12 = 6,600; no tax, so line 14 = 0;
	// 16a = 6,600; 16b = 5,100; 17 = 5,100; 18a = 4,000; 19 = 1,500; 20 =
	// 225, below line 17 with three children: Part II-B. 21 = 306; 22 = 0; 23
	// = 306; 24 = 1,811 (line 27a); 25 = 0; 26 = 225; 27 = 225. Line 32 =
	// 1,811 + 225 = 2,036, all refunded. (Without the credit on line 24, line
	// 27 came out 306 and the refund $81 too high.)
	w := w2(Taxpayer, 4000)
	w.SSTax, w.MedicareTax = Dollars(248), Dollars(58)
	in := Input{Year: 2025, FilingStatus: "hoh", Taxpayer: person("1990-01-01"), W2s: []W2{w}}
	threeKids(&in)
	res := mustCompute(t, in)
	expect(t, res, "f1040s8", map[string]int64{"12": 6600, "14": 0, "16a": 6600, "16b": 5100, "17": 5100, "18a": 4000, "19": 1500, "20": 225,
		"21": 306, "22": 0, "23": 306, "24": 1811, "25": 0, "26": 225, "27": 225})
	expect(t, res, "f1040", map[string]int64{"ws.eica.6": 1811, "27a": 1811, "28": 225, "32": 2036, "33": 2036, "34": 2036, "35a": 2036})
	if e := res.Form("f1040s8").Explain["24"]; len(e.Inputs) != 1 || e.Inputs[0].Line != "f1040:27a" || e.Inputs[0].Cents != 181100 {
		t.Errorf("line 24 inputs: %+v", e.Inputs)
	}
	// Line 25 uses line 24, so a trace of the credit goes on to line 27.
	if e := res.Form("f1040s8").Explain["25"]; len(e.Inputs) != 2 || e.Inputs[1].Line != "f1040s8:24" || e.Inputs[1].Cents != -181100 {
		t.Errorf("line 25 inputs: %+v", e.Inputs)
	}
	if e := res.Form("f1040").Explain["27a"]; len(e.Inputs) != 1 || e.Inputs[0].Line != "f1040:ws.eica.6" || e.Inputs[0].Cents != 181100 {
		t.Errorf("line 27a inputs: %+v", e.Inputs)
	}

	// E5: 2026 head of household, wages 18,000 with 1,116 and 261 withheld.
	// The credit: row 18,000-18,050 is below the 18,290 earned income amount,
	// so 45% x 18,025 = 8,111.25, 8,111. Schedule 8812: 16b = 5,100; 17 =
	// 5,100; 18a = 18,000; 19 = 15,500; 20 = 2,325, below line 17: Part II-B.
	// 21 = 1,377; 23 = 1,377; 24 = 8,111; 25 = 0; 26 = 2,325; 27 = 2,325.
	w = w2(Taxpayer, 18000)
	w.SSTax, w.MedicareTax = Dollars(1116), Dollars(261)
	in = Input{Year: 2026, FilingStatus: "hoh", Taxpayer: person("1990-01-01"), W2s: []W2{w}}
	threeKids(&in)
	res = mustCompute(t, in)
	expect(t, res, "f1040s8", map[string]int64{"16b": 5100, "17": 5100, "18a": 18000, "19": 15500, "20": 2325, "21": 1377, "23": 1377, "24": 8111, "25": 0, "26": 2325, "27": 2325})
	expect(t, res, "f1040", map[string]int64{"27a": 8111, "28": 2325, "32a": 10436, "32c": 10436, "33": 10436})

	// Without the earned income credit (investment income over the limit)
	// line 24 stays 0, as in the core's CTC-4 example.
	in.Interest = []Interest{{Payer: "Bank", Interest: Dollars(13000)}}
	res = mustCompute(t, in)
	expect(t, res, "f1040", map[string]int64{"27a": 0})
	if f := res.Form("f1040s8"); f.Lines["24"] != 0 || len(f.Explain["24"].Inputs) != 0 {
		t.Errorf("line 24 without the credit: %d %+v", f.Lines["24"], f.Explain["24"].Inputs)
	}
}

// 2027 uses the estimated amounts, and says so.
func TestEICIn2027(t *testing.T) {
	// Single, one child, 20,000 is on the estimated plateau (13,440 to
	// 24,650): the estimated maximum, 4,570.
	in := Input{Year: 2027, FilingStatus: "single", Taxpayer: person("1990-01-01"), W2s: []W2{w2(Taxpayer, 20000)}}
	in.CreditForms.EIC.Children = []EICChild{eicChild("Sam", "2015-05-01", "son")}
	res := mustCompute(t, in)
	expect(t, res, "f1040", map[string]int64{"27a": 4570})
	if !hasNote(res, "The 2027 earned income credit uses SerieX estimates") {
		t.Error("missing estimate note")
	}
}

func TestEICInputErrors(t *testing.T) {
	in := Input{Year: 2025, FilingStatus: "single", Taxpayer: person("1990-01-01")}
	in.CreditForms.EIC.Children = []EICChild{{FirstName: "X", BirthDate: "2015-02-30"}}
	var ie *InputError
	if _, err := Compute(in); !errors.As(err, &ie) || ie.Field != "creditForms.eic.children[0].birthDate" {
		t.Errorf("bad date: %v", err)
	}
	in.CreditForms.EIC.Children = []EICChild{{FirstName: "X", BirthDate: "2015-02-01", MonthsInUS: 13}}
	if _, err := Compute(in); !errors.As(err, &ie) || ie.Field != "creditForms.eic.children[0].monthsInUS" {
		t.Errorf("months: %v", err)
	}
}

// Rows copied from the printed 2025 EIC Table (2025 Instructions for Form
// 1040, pp. 49-60): "at least" and the credit for single (head of household,
// qualifying surviving spouse) with 0, 1, 2, 3 children, then married filing
// jointly with 0, 1, 2, 3. They include the first row, the rows where the
// phase-in meets the maximum (8,450, 12,700, 17,850), the rows holding the
// phase-out starts (10,600, 23,350, 30,450) and rows near the end. During
// development every one of the table's 10,984 amounts was compared with
// tableCredit, with no difference.
var eicTable2025Rows = [][9]int64{
	{1, 2, 9, 10, 11, 2, 9, 10, 11},
	{50, 6, 26, 30, 34, 6, 26, 30, 34},
	{2450, 189, 842, 990, 1114, 189, 842, 990, 1114},
	{4950, 381, 1692, 1990, 2239, 381, 1692, 1990, 2239},
	{8450, 649, 2882, 3390, 3814, 649, 2882, 3390, 3814},
	{8500, 649, 2899, 3410, 3836, 649, 2899, 3410, 3836},
	{10000, 649, 3409, 4010, 4511, 649, 3409, 4010, 4511},
	{10600, 649, 3613, 4250, 4781, 649, 3613, 4250, 4781},
	{10650, 645, 3630, 4270, 4804, 649, 3630, 4270, 4804},
	{12700, 488, 4328, 5090, 5726, 649, 4328, 5090, 5726},
	{12750, 484, 4328, 5110, 5749, 649, 4328, 5110, 5749},
	{15000, 312, 4328, 6010, 6761, 649, 4328, 6010, 6761},
	{17850, 94, 4328, 7152, 8046, 638, 4328, 7152, 8046},
	{17900, 90, 4328, 7152, 8046, 634, 4328, 7152, 8046},
	{18550, 40, 4328, 7152, 8046, 584, 4328, 7152, 8046},
	{19050, 2, 4328, 7152, 8046, 546, 4328, 7152, 8046},
	{20000, 0, 4328, 7152, 8046, 473, 4328, 7152, 8046},
	{23300, 0, 4328, 7152, 8046, 221, 4328, 7152, 8046},
	{23350, 0, 4324, 7147, 8041, 217, 4328, 7152, 8046},
	{23400, 0, 4316, 7136, 8030, 213, 4328, 7152, 8046},
	{25000, 0, 4060, 6799, 7693, 91, 4328, 7152, 8046},
	{28000, 0, 3581, 6167, 7061, 0, 4328, 7152, 8046},
	{30450, 0, 3189, 5651, 6545, 0, 4328, 7152, 8046},
	{30500, 0, 3181, 5641, 6535, 0, 4319, 7140, 8034},
	{32000, 0, 2942, 5325, 6219, 0, 4080, 6825, 7719},
	{38500, 0, 1903, 3956, 4850, 0, 3041, 5456, 6350},
	{40000, 0, 1663, 3640, 4534, 0, 2801, 5140, 6034},
	{42000, 0, 1344, 3219, 4113, 0, 2482, 4719, 5613},
	{50350, 0, 9, 1461, 2355, 0, 1147, 2960, 3854},
	{57250, 0, 0, 7, 901, 0, 45, 1507, 2401},
	{57500, 0, 0, 0, 849, 0, 5, 1454, 2348},
	{60000, 0, 0, 0, 322, 0, 0, 928, 1822},
	{61500, 0, 0, 0, 6, 0, 0, 612, 1506},
	{64350, 0, 0, 0, 0, 0, 0, 12, 906},
	{68600, 0, 0, 0, 0, 0, 0, 0, 11},
}

func TestEICTable2025(t *testing.T) {
	y, _ := eicFor(2025)
	for _, row := range eicTable2025Rows {
		last := row[0]/50*50 + 49 // the last dollar of the row (the first row is 1 to 49)
		for c := 0; c < 8; c++ {
			kids, joint := c%4, c >= 4
			for _, amount := range []int64{row[0], last} {
				if got := y.tableCredit(amount, kids, joint); got != row[1+c] {
					t.Errorf("amount %d, %d children, joint %v: %d, want %d", amount, kids, joint, got, row[1+c])
				}
			}
		}
	}
	// The 8 footnote rows (the row cut at the end of the phase-out) and the
	// amounts at the end, where the credit stops.
	foot := []struct {
		from, end int64
		kids      int
		joint     bool
		want      int64
	}{
		{19100, 19104, 0, false, 0}, {26200, 26214, 0, true, 1}, {50400, 50434, 1, false, 3}, {57300, 57310, 2, false, 1},
		{57550, 57554, 1, true, 0}, {61550, 61555, 3, false, 1}, {64400, 64430, 2, true, 3}, {68650, 68675, 3, true, 3},
	}
	for _, f := range foot {
		if got := y.tableCredit(f.from, f.kids, f.joint); got != f.want {
			t.Errorf("footnote row %d (%d children, joint %v): %d, want %d", f.from, f.kids, f.joint, got, f.want)
		}
		if got := y.tableCredit(f.end, f.kids, f.joint); got != 0 {
			t.Errorf("at %d the credit must stop: %d", f.end, got)
		}
	}
	// The table's own example: single, one child, $2,455: $842. Nothing below $1.
	if got := y.tableCredit(2455, 1, false); got != 842 {
		t.Errorf("IRS example: %d", got)
	}
	if got := y.tableCredit(0, 1, false); got != 0 {
		t.Errorf("zero earned income: %d", got)
	}
}

// The amounts follow the law's derivation rules: the maximum is the credit
// rate times the earned income amount, and the end of the phase-out is the
// start plus the maximum divided by the phase-out rate, each rounded to the
// dollar (the published 2025 and 2026 amounts, and the 2027 estimates).
func TestEICAmounts(t *testing.T) {
	for _, year := range []int{2025, 2026, 2027} {
		y, ok := eicFor(year)
		if !ok {
			t.Fatalf("no amounts for %d", year)
		}
		for k := 0; k < 4; k++ {
			cr, pr := eicCreditRate[k], eicPhaseRate[k]
			if want := mulFrac(y.earned[k], cr.Num, cr.Den); y.max[k] != want {
				t.Errorf("%d, %d children: maximum %d, rate x earned income amount = %d", year, k, y.max[k], want)
			}
			for _, joint := range []bool{false, true} {
				start, end := y.bounds(k, joint)
				if want := start + mulFrac(y.max[k], pr.Den, pr.Num); end != want {
					t.Errorf("%d, %d children, joint %v: end %d, want %d", year, k, joint, end, want)
				}
			}
		}
		if (year == 2027) != (y.status == "estimate") || y.source == "" || (y.status == "estimate" && y.note == "") {
			t.Errorf("%d: status %q, source %q, note %q", year, y.status, y.source, y.note)
		}
	}
}

// The 2026 credits research examples EIC-3, EIC-4 and EIC-5 (section 6.5),
// from the 2026 amounts of Rev. Proc. 2025-32.
func TestEICTable2026(t *testing.T) {
	y, _ := eicFor(2026)
	// EIC-3: single, no child, 12,000: middle 12,025; 664 - 7.65% x (12,025 -
	// 10,860) = 574.88, so 575.
	if got := y.tableCredit(12000, 0, false); got != 575 {
		t.Errorf("EIC-3: %d", got)
	}
	// EIC-4: three children, 15,000, below the 18,290 plateau: 45% x 15,025 =
	// 6,761.25, so 6,761.
	if got := y.tableCredit(15000, 3, false); got != 6761 {
		t.Errorf("EIC-4: %d", got)
	}
	// EIC-5: joint, one child, 31,170: the row 31,150-31,200 holds the 31,160
	// start, so no reduction: 4,427.
	if got := y.tableCredit(31170, 1, true); got != 4427 {
		t.Errorf("EIC-5: %d", got)
	}
}

// Schedule 3-A and Form 1040 line 32b stay empty; finding D16 is raised on a
// 2026 (or 2027) return that claims one of the four refundable credits.
func TestSchedule3AFindingD16(t *testing.T) {
	eicReturn := func(year int) Input {
		in := Input{Year: year, FilingStatus: "single", Taxpayer: person("1990-01-01"), W2s: []W2{w2(Taxpayer, 20000)}}
		in.CreditForms.EIC.Children = []EICChild{eicChild("Sam", "2015-05-01", "son")}
		return in
	}
	// 2026 with the earned income credit: 20,000 with one child is on the
	// plateau, 4,427. Line 32a = 4,427, 32b empty, 32c = 32a.
	res := mustCompute(t, eicReturn(2026))
	expect(t, res, "f1040", map[string]int64{"27a": 4427, "32a": 4427, "32c": 4427})
	if _, ok := res.Form("f1040").Lines["32b"]; ok {
		t.Error("line 32b must stay empty")
	}
	if attached(res, "f1040s3a") || !res.D16Applies() || !hasNote(res, D16Message) {
		t.Errorf("finding D16: attached 3-A %v, applies %v", attached(res, "f1040s3a"), res.D16Applies())
	}
	for _, n := range res.Notes {
		if n.Message == D16Message && (n.Form != "f1040" || n.Line != "32b" || n.Kind != NoteAssumption) {
			t.Errorf("D16 note: %+v", n)
		}
	}
	// 2025 has no line 32b or Schedule 3-A.
	if res := mustCompute(t, eicReturn(2025)); res.D16Applies() {
		t.Error("no D16 in 2025")
	}
	// 2027 planning uses the 2026 layout.
	if res := mustCompute(t, eicReturn(2027)); !res.D16Applies() {
		t.Error("D16 in 2027")
	}
	// The additional child tax credit alone (2026 head of household, wages
	// 30,000, two children, no credit inputs) also raises it.
	actc := Input{Year: 2026, FilingStatus: "hoh", Taxpayer: person("1988-01-01"), Dependents: []Dependent{child("2015-04-01"), child("2018-09-01")}, W2s: []W2{w2(Taxpayer, 30000)}}
	res = mustCompute(t, actc)
	if res.Form("f1040").Lines["28"] == 0 || !res.D16Applies() {
		t.Errorf("ACTC %d, D16 %v", res.Form("f1040").Lines["28"], res.D16Applies())
	}
	// The refundable American opportunity credit alone.
	aotc := Input{Year: 2026, FilingStatus: "mfj", Taxpayer: person("1975-01-01"), Spouse: personP("1976-01-01"), W2s: []W2{w2(Taxpayer, 120000)}}
	aotc.CreditForms.Education.Students = []Student{aotcStudent("Leo Doe", 4000)}
	res = mustCompute(t, aotc)
	if res.Form("f1040").Lines["29"] != 1000 || res.Form("f1040").Lines["27a"] != 0 || res.Form("f1040").Lines["28"] != 0 || !res.D16Applies() {
		t.Errorf("refundable AOTC %d, D16 %v", res.Form("f1040").Lines["29"], res.D16Applies())
	}
	// No refundable credit: no D16.
	plain := Input{Year: 2026, FilingStatus: "single", Taxpayer: person("1980-01-01"), W2s: []W2{w2(Taxpayer, 90000)}}
	if res := mustCompute(t, plain); res.D16Applies() || hasNote(res, D16Message) {
		t.Error("no D16 without a refundable credit")
	}
}

// All four credit forms on one return, in the order their credit limit
// worksheets set: the credits research example of section 10 (2025), with
// the real tax instead of its assumed $2,800. The same numbers as the core's
// TestCreditOrderThroughSlots, which used stand-in modules.
func TestCreditFormsTogether(t *testing.T) {
	// 2025 joint, wages 40,000 and 20,000 (AGI 60,000); two children under
	// 13; the spouse a half-time student. Taxable income 60,000 - 31,500 =
	// 28,500; Tax Table middle 28,525: 2,385 + 12% x 4,675 = 2,946 = line 18.
	//
	// Form 2441: 3,000 + 3,000 of care; line 6 = 6,000; 20% = 1,200 (limit
	// 2,946). Form 8863: 4,000 of tuition: 2,500; 40% = 1,000 refundable;
	// 1,500 nonrefundable (limit 2,946 - 1,200 = 1,746). Form 8880: the
	// taxpayer's 2,000 401(k) deferral at 10% (AGI over 51,000) = 200 (limit
	// 1,746 - 1,500 = 246). Schedule 3 line 8 = 2,900. Child tax credit: limit
	// 2,946 - 2,900 = 46; 16a = 4,354; 17 = 3,400; 18a = 60,000 (from the
	// earned income credit worksheet); 20 = 15% x 57,500 = 8,625; ACTC 3,400.
	// Earned income credit: joint, two children, 60,000 = AGI: 928.
	// Payments: 928 + 3,400 + 1,000 = 5,328, all refunded.
	tp := w2(Taxpayer, 40000)
	tp.Box12 = []Box12{{Code: "D", Amount: Dollars(2000)}}
	in := Input{Year: 2025, FilingStatus: "mfj", Taxpayer: person("1985-01-01"), Spouse: personP("1986-01-01"),
		Dependents: []Dependent{child("2016-01-01"), child("2019-01-01")}, W2s: []W2{tp, w2(Spouse, 20000)}}
	in.CreditForms = CreditForms{
		ChildCare: ChildCare{Persons: []CarePerson{carePerson("Ann", "2016-01-01", 3000), carePerson("Ben", "2019-01-01", 3000)},
			Providers: []CareProvider{{Name: "Little Steps", Address: "5 Elm St", TIN: "98-7654321", Paid: Dollars(6000)}}},
		Education: Education{Students: []Student{{Name: "Kim Doe", Owner: Spouse, HalfTime: true, TuitionAndFees: Dollars(4000),
			Institutions: []School{{Name: "Metro College", EIN: "11-2223333", Received1098T: true}}}}},
		EIC: EIC{Children: []EICChild{eicChild("Ann", "2016-01-01", "daughter"), eicChild("Ben", "2019-01-01", "son")}},
	}
	res := mustCompute(t, in)
	expect(t, res, "f2441", map[string]int64{"3": 6000, "4": 40000, "5": 20000, "6": 6000, "8": 20, "9a": 1200, "10": 2946, "11": 1200})
	expect(t, res, "f8863", map[string]int64{"1": 2500, "7": 2500, "8": 1000, "9": 1500, "ws.clw.5": 1200, "ws.clw.6": 1746, "19": 1500})
	expect(t, res, "f8880", map[string]int64{"6.you": 2000, "7": 2000, "9": 1, "10": 200, "ws.clw.2": 2700, "11": 246, "12": 200})
	expect(t, res, "f1040s3", map[string]int64{"2": 1200, "3": 1500, "4": 200, "8": 2900})
	expect(t, res, "f1040s8", map[string]int64{"ws.clwa.2": 2900, "13": 46, "14": 46, "16a": 4354, "17": 3400, "18a": 60000, "20": 8625, "27": 3400})
	expect(t, res, "f1040", map[string]int64{"18": 2946, "19": 46, "20": 2900, "21": 2946, "22": 0, "27a": 928, "28": 3400, "29": 1000, "32": 5328, "33": 5328, "35a": 5328})
	for _, id := range []string{"f2441", "f8863", "f8880", "f1040sei", "f1040s3", "f1040s8"} {
		if !attached(res, id) {
			t.Errorf("%s is not attached", id)
		}
	}
	// The core lines these credits feed link to the lines they come from, so
	// a trace goes on into the credit forms.
	for ref, want := range map[string]string{"f1040:27a": "f1040:ws.eica.6", "f1040:29": "f8863:8", "f1040s3:2": "f2441:11", "f1040s3:3": "f8863:19",
		"f1040s3:4": "f8880:12", "f1040s8:18a": "f1040:ws.eics5.5"} {
		form, key, _ := strings.Cut(ref, ":")
		if e := res.Form(form).Explain[key]; len(e.Inputs) != 1 || e.Inputs[0].Line != want || e.Inputs[0].Cents != res.Form(form).Lines[key]*100 {
			t.Errorf("%s inputs: %+v, want one link to %s", ref, e.Inputs, want)
		}
	}
	// Every line the credit forms write has an explanation with a label and
	// a rule reference.
	for _, f := range res.Forms {
		if !strings.HasPrefix(f.ID, "f2441") && !strings.HasPrefix(f.ID, "f8863") && !strings.HasPrefix(f.ID, "f8880") && f.ID != "f1040sei" {
			continue
		}
		for k := range f.Lines {
			e, ok := f.Explain[k]
			if !ok || e.Label == "" || e.Ref == "" || e.Formula == "" {
				t.Errorf("%s line %s has no full explanation: %+v", f.ID, k, e)
			}
		}
	}
	// Planning: the marginal rate still works with the modules (the extra
	// $1,000 lowers the earned income credit and the saver's credit's room).
	if res.Summary.MarginalRate == 0 {
		t.Error("marginal rate missing")
	}
}

// The new Input field travels as JSON under "creditForms".
func TestCreditFormsJSON(t *testing.T) {
	var in Input
	in.CreditForms.ChildCare.Persons = []CarePerson{carePerson("Ann", "2016-01-01", 3000)}
	in.CreditForms.EIC.Children = []EICChild{eicChild("Ann", "2016-01-01", "daughter")}
	in.CreditForms.Savers.Taxpayer.ABLE = Cents(12345).From("doc:able")
	in.CreditForms.Education.Students = []Student{aotcStudent("Leo", 4000)}
	in.CreditForms.Taxpayer.FullTimeStudent = true
	raw, err := json.Marshal(in)
	if err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{`"creditForms":`, `"childCare":`, `"persons":`, `"eic":`, `"monthsInUS":12`, `"able":{"cents":12345,"src":"doc:able"}`, `"fullTimeStudent":true`} {
		if !strings.Contains(string(raw), key) {
			t.Errorf("JSON lacks %s", key)
		}
	}
	var back Input
	if err := json.Unmarshal(raw, &back); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(back.CreditForms, in.CreditForms) {
		t.Errorf("round trip changed the credit inputs:\n%+v\n%+v", back.CreditForms, in.CreditForms)
	}
}

// The explanations of the credit forms are a consistent graph: worksheet
// lines are "ws.<id>.<line>", and every input that names another line with
// an amount points to a line of the return holding that amount
// ("<form>[#copy][@owner]:<key>"). A spouse's share of a line names no line.
func TestCreditFormsExplainReferences(t *testing.T) {
	two := Input{Year: 2026, FilingStatus: "mfj", Taxpayer: person("1975-01-01"), Spouse: personP("1976-01-01"),
		Dependents: []Dependent{child("2005-01-01"), child("2016-01-01")}, W2s: []W2{w2Care(Taxpayer, 30000, 2000), w2(Spouse, 18000)}}
	two.CreditForms.Education.Students = []Student{aotcStudent("Ann Doe", 4000), aotcStudent("Ben Doe", 3000)}
	two.CreditForms.ChildCare.Persons = []CarePerson{carePerson("Cy", "2016-01-01", 5000)}
	two.CreditForms.EIC.Children = []EICChild{eicChild("Cy", "2016-01-01", "son")}
	two.CreditForms.ChildCare.PriorYear = CarePriorYear{ExpensesPaid: Dollars(400), Line3: Dollars(2000), Line6: Dollars(1500), AGI: Dollars(40000), EarnedIncome: Dollars(18000)}
	// 2026, 5,000 from each spouse's employer: line 26 = 2,500, and lines 4
	// and 5 each add half of it.
	split := Input{Year: 2026, FilingStatus: "mfj", Taxpayer: person("1980-01-01"), Spouse: personP("1981-01-01"),
		W2s: []W2{w2Care(Taxpayer, 70000, 5000), w2Care(Spouse, 50000, 5000)}}
	split.CreditForms.ChildCare.Persons = []CarePerson{carePerson("Al", "2016-01-01", 6000), carePerson("Bo", "2019-01-01", 5000)}
	// Both spouses self-employed, with benefits from both employers.
	both := Input{Year: 2025, FilingStatus: "mfj", Taxpayer: person("1980-01-01"), Spouse: personP("1981-01-01"),
		W2s: []W2{w2Care(Taxpayer, 60000, 3000), w2Care(Spouse, 20000, 3000)}}
	both.SelfEmployment.Businesses = []Business{seShop(Taxpayer, "Consulting", 20000, BusinessExpenses{}), seShop(Spouse, "Crafts", 9000, BusinessExpenses{})}
	both.CreditForms.ChildCare.Persons = []CarePerson{carePerson("Al", "2018-01-01", 7000)}
	// Earned income credit Worksheet B.
	wsb := Input{Year: 2025, FilingStatus: "single", Taxpayer: person("1990-01-01"), W2s: []W2{w2(Taxpayer, 8000)}}
	wsb.SelfEmployment.Businesses = []Business{seShop(Taxpayer, "Shop", 9000, BusinessExpenses{})}
	wsb.CreditForms.EIC.Children = []EICChild{eicChild("Sam", "2015-05-01", "son")}
	// A separated spouse whose child has no valid SSN.
	sep := Input{Year: 2026, FilingStatus: "mfs", Taxpayer: person("1995-01-01"), W2s: []W2{w2(Taxpayer, 12000)}}
	kid := eicChild("Lia", "2018-01-01", "daughter")
	kid.ValidSSN = false
	sep.CreditForms.EIC = EIC{Children: []EICChild{kid}, MainHomeInUS: true, LivedApartLast6Months: true}
	// Schedule 8812 Part II-B with the credit, and combat pay not chosen for
	// the credit on line 18a.
	partIIB := Input{Year: 2025, FilingStatus: "hoh", Taxpayer: person("1990-01-01"), W2s: []W2{w2(Taxpayer, 4000)}}
	partIIB.W2s[0].SSTax, partIIB.W2s[0].MedicareTax = Dollars(248), Dollars(58)
	partIIB.W2s[0].Box12 = []Box12{{Code: "Q", Amount: Dollars(1000)}}
	for i, b := range []string{"2014-01-01", "2016-01-01", "2019-01-01"} {
		partIIB.Dependents = append(partIIB.Dependents, child(b))
		partIIB.CreditForms.EIC.Children = append(partIIB.CreditForms.EIC.Children, eicChild(fmt.Sprintf("Kid%d", i+1), b, "son"))
	}
	for _, c := range []struct {
		name string
		in   Input
		min  int
	}{{"two students", two, 40}, {"split benefits", split, 20}, {"both self-employed", both, 30}, {"worksheet B", wsb, 10}, {"separated spouse", sep, 5}, {"Part II-B", partIIB, 10}} {
		if n := creditExplainRefs(t, c.name, mustCompute(t, c.in)); n < c.min {
			t.Errorf("%s: only %d references checked", c.name, n)
		}
	}
	if e := mustCompute(t, split).Form("f2441").Explain["4"]; len(e.Inputs) != 2 || e.Inputs[1].Line != "" || e.Inputs[1].Cents != 125000 {
		t.Errorf("line 4 inputs with half of line 1e: %+v", e.Inputs)
	}

	// Many varied households (a fixed seed, so the run repeats).
	rng := rand.New(rand.NewPCG(2441, 8863))
	total := 0
	for i := 0; i < 300; i++ {
		in := randomCreditHousehold(rng)
		res, err := Compute(in)
		if err != nil {
			t.Fatalf("household %d (%d %s): %v", i, in.Year, in.FilingStatus, err)
		}
		total += creditExplainRefs(t, fmt.Sprintf("household %d (%d %s)", i, in.Year, in.FilingStatus), res)
	}
	if total < 3000 {
		t.Errorf("only %d references checked in the varied households", total)
	}
}

// creditShortForms are short forms the wording rules (final design 1.3) never
// show without their words. Form names such as "Schedule EIC" are names.
var creditShortForms = regexp.MustCompile(`\b(SSNs?|ITINs?|ATINs?|EINs?|AGI|MAGI|AOTC|LLC|MFJ|MFS|HOH|QSS|CTC|ACTC)\b`)

// creditWords checks the notes and explanation words of the credit forms for
// short forms written without their words.
func creditWords(t *testing.T, what string, res *Result) {
	t.Helper()
	mine := func(form string) bool {
		return form == "f2441" || form == "f8863" || form == "f8880" || form == "f1040sei"
	}
	for _, n := range res.Notes {
		if mine(n.Form) || (n.Form == "f1040" && (n.Line == "27a" || n.Line == "32b")) {
			if m := creditShortForms.FindString(n.Message); m != "" {
				t.Errorf("%s: note %q uses %q without its words", what, n.Message, m)
			}
		}
	}
	for _, f := range res.Forms {
		for k, e := range f.Explain {
			if !mine(f.ID) && !strings.HasPrefix(k, "ws.eic") {
				continue
			}
			words := []string{e.Label, e.Formula}
			for _, x := range e.Inputs {
				words = append(words, x.Label)
			}
			for _, s := range words {
				if m := creditShortForms.FindString(s); m != "" {
					t.Errorf("%s: %s line %s says %q, with %q without its words", what, f.ID, k, s, m)
				}
			}
		}
	}
}

// creditExplainRefs checks the explanations of the credit forms and of the
// earned income credit worksheets on one return, and returns how many line
// references it checked. It also checks their words (creditWords).
func creditExplainRefs(t *testing.T, what string, res *Result) int {
	t.Helper()
	creditWords(t, what, res)
	lines := map[string]int64{}
	for _, f := range append(append([]*Form{}, res.Forms...), res.Unused...) {
		ref := f.ID
		if f.Copy > 0 {
			ref += fmt.Sprintf("#%d", f.Copy)
		}
		if f.Owner != "" {
			ref += "@" + f.Owner
		}
		for k, v := range f.Lines {
			lines[ref+":"+k] = v
		}
	}
	mine := map[string]bool{"f2441": true, "f8863": true, "f8880": true, "f1040sei": true}
	// The core lines these credits feed.
	fed := map[string]bool{"f1040:1e": true, "f1040:27a": true, "f1040:29": true, "f1040s3:2": true, "f1040s3:3": true, "f1040s3:4": true, "f1040s8:18a": true, "f1040s8:24": true,
		"f1040s8:25": true, "f1040s8:26": true}
	checked := 0
	for _, f := range res.Forms {
		for k, e := range f.Explain {
			if !mine[f.ID] && !strings.HasPrefix(k, "ws.eic") && !fed[f.ID+":"+k] {
				continue
			}
			if strings.HasPrefix(k, "ws.") && strings.Count(k, ".") < 2 {
				t.Errorf("%s: %s worksheet key %q has no worksheet id", what, f.ID, k)
			}
			for _, x := range e.Inputs {
				if x.Line == "" || x.Cents == 0 {
					continue
				}
				checked++
				v, ok := lines[x.Line]
				if !ok {
					t.Errorf("%s: %s line %s: input %q points to %s, which the return doesn't have", what, f.ID, k, x.Label, x.Line)
				} else if v*100 != x.Cents && -v*100 != x.Cents {
					t.Errorf("%s: %s line %s: input %q is %d cents but %s holds %d", what, f.ID, k, x.Label, x.Cents, x.Line, v)
				}
			}
		}
	}
	return checked
}

// randomCreditHousehold mixes the inputs of the credit forms at random:
// dependent care benefits from either spouse's employer, businesses with
// profits and losses, care, students, savings, distributions and children
// for the earned income credit.
func randomCreditHousehold(rng *rand.Rand) Input {
	amount := func(max int64) Amount { return Dollars(rng.Int64N(max)) }
	year := 2025 + rng.IntN(3)
	st := []string{"single", "mfj", "mfj", "mfs", "hoh", "qss"}[rng.IntN(6)]
	in := Input{Year: year, FilingStatus: st, Taxpayer: person(fmt.Sprintf("%d-%02d-%02d", 1950+rng.IntN(56), 1+rng.IntN(12), 1+rng.IntN(28)))}
	owners := []Owner{Taxpayer}
	if st == "mfj" {
		in.Spouse = personP(fmt.Sprintf("%d-%02d-01", 1950+rng.IntN(56), 1+rng.IntN(12)))
		owners = append(owners, Spouse)
	}
	for _, o := range owners {
		for j := rng.IntN(3); j > 0; j-- {
			w := w2(o, rng.Int64N(120000))
			if rng.IntN(3) == 0 {
				w.DependentCare = amount(9000)
			}
			if rng.IntN(3) == 0 {
				w.Box12 = append(w.Box12, Box12{Code: "D", Amount: amount(6000)})
			}
			if rng.IntN(15) == 0 {
				w.Box12 = append(w.Box12, Box12{Code: "Q", Amount: amount(8000)})
			}
			in.W2s = append(in.W2s, w)
		}
		if rng.IntN(3) == 0 {
			in.SelfEmployment.Businesses = append(in.SelfEmployment.Businesses,
				seShop(o, "Business of "+string(o), rng.Int64N(60000), BusinessExpenses{Supplies: amount(30000)}))
		}
		if rng.IntN(8) == 0 {
			in.SelfEmployment.Businesses = append(in.SelfEmployment.Businesses, seStatutory(o, "Agency of "+string(o), rng.Int64N(40000)))
		}
		if rng.IntN(4) == 0 {
			in.Adjustments.IRA = append(in.Adjustments.IRA, IRAContribution{Owner: o, Roth: amount(7000)})
		}
	}
	if st == "mfj" && rng.IntN(4) == 0 {
		in.CreditForms.Spouse.CareDeemedMonths = rng.IntN(13)
	}
	cc := &in.CreditForms.ChildCare
	for j := rng.IntN(4); j > 0; j-- {
		p := carePerson(fmt.Sprintf("Kid%d", j), fmt.Sprintf("%d-%02d-10", year-15+rng.IntN(16), 1+rng.IntN(12)), rng.Int64N(8000))
		p.Disabled = rng.IntN(10) == 0
		cc.Persons = append(cc.Persons, p)
	}
	if len(cc.Persons) > 0 && rng.IntN(2) == 0 {
		cc.Providers = []CareProvider{{Name: "Care Center", Address: "1 Main St", TIN: "12-3456789", Paid: amount(10000)}}
	}
	if st == "mfs" {
		cc.MFSUnmarried = rng.IntN(2) == 0
		cc.SpouseEarnedIncome = amount(50000)
	}
	if rng.IntN(8) == 0 {
		cc.PriorYear = CarePriorYear{ExpensesPaid: amount(1500), Line3: Dollars(2000), Line6: Dollars(1500), AGI: amount(90000), EarnedIncome: amount(40000)}
	}
	for j := rng.IntN(3); j > 0; j-- {
		s := aotcStudent(fmt.Sprintf("Student %d", j), rng.Int64N(12000))
		s.TaxFreeAid = amount(3000)
		if rng.IntN(3) == 0 {
			s.Credit = "llc"
		}
		in.CreditForms.Education.Students = append(in.CreditForms.Education.Students, s)
	}
	if rng.IntN(4) == 0 {
		in.CreditForms.Savers.Taxpayer.ABLE = amount(3000)
	}
	if rng.IntN(5) == 0 {
		gross := amount(4000)
		in.Retirement = append(in.Retirement, Retirement{Owner: owners[rng.IntN(len(owners))], Payer: "IRA", Gross: gross, Taxable: gross, Codes: "7", IRA: true})
		if rng.IntN(2) == 0 {
			// Part or all of it moved into a Roth IRA.
			in.OtherTaxForms.Payouts = []PayoutFacts{{Index: len(in.Retirement) - 1, ConvertedToRoth: Dollars(rng.Int64N(gross.Cents/100 + 1))}}
		}
	}
	ec := &in.CreditForms.EIC
	ec.MainHomeInUS = rng.IntN(8) != 0
	ec.LivedApartLast6Months = st == "mfs" && rng.IntN(2) == 0
	ec.MarriedHOH = st == "hoh" && rng.IntN(3) == 0
	relations := []string{"son", "daughter", "niece", "grandchild", "parent"}
	for j := rng.IntN(4); j > 0; j-- {
		k := eicChild(fmt.Sprintf("Child%d", j), fmt.Sprintf("%d-%02d-05", year-22+rng.IntN(23), 1+rng.IntN(12)), relations[rng.IntN(len(relations))])
		k.MonthsInUS = rng.IntN(13)
		k.ValidSSN = rng.IntN(5) != 0
		k.FullTimeStudent = rng.IntN(3) == 0
		ec.Children = append(ec.Children, k)
		if k.ValidSSN && rng.IntN(2) == 0 {
			in.Dependents = append(in.Dependents, child(k.BirthDate))
		}
	}
	return in
}

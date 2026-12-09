package calc

import (
	"errors"
	"testing"
)

func aotcStudent(name string, tuition int64) Student {
	return Student{ID: "id-" + name, Name: name, Dependent: true, ValidSSN: true, HasTIN: true, HalfTime: true, TuitionAndFees: Dollars(tuition),
		Institutions: []School{{Name: "State University", Address: "100 College Ave, Springfield, IL 62701", EIN: "12-3456789", Received1098T: true}}}
}

// Credits research examples EDU-1, EDU-2 and EDU-3 (section 4.5), through the
// whole return.
func TestForm8863Examples(t *testing.T) {
	// EDU-1, 2025 joint, MAGI 170,000, one student with 4,000 of expenses.
	// Part III: 27 = 4,000; 28 = 2,000; 29 = 500; 30 = 2,500. Part I: 4 =
	// 180,000 - 170,000 = 10,000; 5 = 20,000; 6 = 0.500; 7 = 1,250; 8 = 40% =
	// 500 (Form 1040 line 29); 9 = 750. The tax is far above 750, so line 19
	// = 750.
	in := Input{Year: 2025, FilingStatus: "mfj", Taxpayer: person("1975-01-01"), Spouse: personP("1976-01-01"),
		Dependents: []Dependent{child("2006-09-01")}, W2s: []W2{w2(Taxpayer, 100000), w2(Spouse, 70000)}}
	in.CreditForms.Education.Students = []Student{aotcStudent("Leo Doe", 4000)}
	res := mustCompute(t, in)
	expect(t, res, "f8863", map[string]int64{"27": 4000, "28": 2000, "29": 500, "30": 2500, "1": 2500, "2": 180000, "3": 170000, "4": 10000, "5": 20000,
		"ws.ratio.6": 500, "7": 1250, "8": 500, "9": 750, "18": 0, "ws.clw.3": 750, "19": 750})
	expect(t, res, "f1040", map[string]int64{"29": 500})
	expect(t, res, "f1040s3", map[string]int64{"3": 750})
	// Line 6 prints 0.500: 0 before the printed decimal point, 500 after it.
	f := res.Form("f8863")
	if f.Text["6.whole"] != "0" || f.Text["6.decimals"] != "500" || f.Text["20"] != "Leo Doe" || f.Text["22a.4.digit1"] != "1" || f.Text["22a.4.digit9"] != "9" ||
		!f.Checks["22a.2.yes"] || !f.Checks["22a.3.no"] || !f.Checks["23.no"] || !f.Checks["24.yes"] || !f.Checks["25.no"] || !f.Checks["26.no"] {
		t.Errorf("Part III and line 6 entries: %v %v", f.Text, f.Checks)
	}

	// EDU-2, 2026 single, MAGI 84,000, a graduate student (first 4 years done)
	// with 12,000: line 31 = 12,000; 10 = 12,000; 11 = 10,000; 12 = 2,000; 15
	// = 6,000; 17 = 0.600; 18 = 1,200 = line 19.
	llc := Input{Year: 2026, FilingStatus: "single", Taxpayer: person("1995-01-01"), W2s: []W2{w2(Taxpayer, 84000)}}
	llc.CreditForms.Education.Students = []Student{{Name: "Pat Doe", Owner: Taxpayer, HalfTime: true, Completed4Years: true, TuitionAndFees: Dollars(12000)}}
	res = mustCompute(t, llc)
	expect(t, res, "f8863", map[string]int64{"31": 12000, "1": 0, "9": 0, "10": 12000, "11": 10000, "12": 2000, "13": 90000, "14": 84000, "15": 6000, "16": 10000,
		"ws.ratio.17": 600, "18": 1200, "19": 1200})
	f = res.Form("f8863")
	if f.Text["17.whole"] != "0" || f.Text["17.decimals"] != "600" || !f.Checks["23.no"] || !f.Checks["24.yes"] || !f.Checks["25.yes"] || f.Checks["26.no"] || f.Checks["26.yes"] {
		t.Errorf("EDU-2 entries: %v %v", f.Text, f.Checks)
	}
	if res.Form("f1040").Lines["29"] != 0 {
		t.Error("the lifetime learning credit is never refundable")
	}

	// EDU-3, 2026 joint, MAGI 100,000, two students with 4,000 and 3,000:
	// 2,500 + (2,000 + 25% x 1,000 = 2,250) = 4,750; line 6 = 1.000 (80,000
	// over 20,000); 7 = 4,750; 8 = 1,900; 9 = 2,850. Taxable income 100,000 -
	// 32,200 = 67,800, middle 67,825: 2,480 + 12% x 43,025 = 7,643, so line 19
	// = 2,850. The second student is on copy 1 of the form (page 2 only).
	two := Input{Year: 2026, FilingStatus: "mfj", Taxpayer: person("1975-01-01"), Spouse: personP("1976-01-01"),
		Dependents: []Dependent{child("2005-01-01"), child("2007-01-01")}, W2s: []W2{w2(Taxpayer, 60000), w2(Spouse, 40000)}}
	two.CreditForms.Education.Students = []Student{aotcStudent("Ann Doe", 4000), aotcStudent("Ben Doe", 3000)}
	res = mustCompute(t, two)
	expect(t, res, "f8863", map[string]int64{"30": 2500, "1": 4750, "4": 80000, "ws.ratio.6": 1000, "7": 4750, "8": 1900, "9": 2850, "19": 2850})
	expect(t, res, "f1040", map[string]int64{"18": 7643, "29": 1900})
	copies := res.FormsOf("f8863")
	if len(copies) != 2 || copies[1].Copy != 1 {
		t.Fatalf("want two copies of Form 8863, got %d", len(copies))
	}
	if c := copies[1]; c.Lines["27"] != 3000 || c.Lines["28"] != 1000 || c.Lines["29"] != 250 || c.Lines["30"] != 2250 || c.Text["20"] != "Ben Doe" || c.Lines["1"] != 0 {
		t.Errorf("copy 1: %v %v", c.Lines, c.Text)
	}
	if f := res.Form("f8863"); f.Text["6.whole"] != "1" || f.Text["6.decimals"] != "000" {
		t.Errorf("line 6 of 1.000: %v", f.Text)
	}
	var found bool
	for _, x := range res.Form("f8863").Explain["1"].Inputs {
		if x.Line == "f8863#1:30" && x.Cents == 225000 {
			found = true
		}
	}
	if !found {
		t.Errorf("line 1 should point to the second student's line 30: %v", res.Form("f8863").Explain["1"].Inputs)
	}
}

// Who can claim the credits: filing status, dependency, income and the
// identification rules (2025 a TIN; 2026 a Social Security number valid for
// work).
func TestForm8863Eligibility(t *testing.T) {
	base := func(year int, st string) Input {
		in := Input{Year: year, FilingStatus: st, Taxpayer: person("1975-01-01"), W2s: []W2{w2(Taxpayer, 60000)}}
		if st == "mfj" {
			in.Spouse = personP("1976-01-01")
		}
		in.CreditForms.Education.Students = []Student{aotcStudent("Leo Doe", 4000)}
		return in
	}
	// Married filing separately: no education credit.
	res := mustCompute(t, base(2026, "mfs"))
	if attached(res, "f8863") || !hasNote(res, "aren't available when married filing separately") {
		t.Error("married filing separately must block the credit")
	}
	// Finding C03's example: joint income 241,250 is over 180,000.
	in := base(2026, "mfj")
	in.W2s = []W2{w2(Taxpayer, 241250)}
	res = mustCompute(t, in)
	if attached(res, "f8863") || !hasNote(res, "Education credits aren't available: your income ($241,250) is over the $180,000 limit for a joint return.") {
		t.Errorf("income limit note: %v", res.Notes)
	}
	// 2026: a dependent student needs a valid SSN; an ITIN is not enough.
	in = base(2026, "single")
	in.CreditForms.Education.Students[0].ValidSSN = false
	res = mustCompute(t, in)
	if attached(res, "f8863") || !hasNote(res, "which a dependent student needs for an education credit from 2026") {
		t.Error("2026 student SSN rule")
	}
	// In 2025 an ITIN was enough for the student.
	in.Year = 2025
	expect(t, mustCompute(t, in), "f8863", map[string]int64{"30": 2500, "8": 1000})
	// 2026: a claimant with only an ITIN gets no credit...
	in = base(2026, "single")
	in.Taxpayer = Person{BirthDate: "1975-01-01", HasITIN: true}
	res = mustCompute(t, in)
	if attached(res, "f8863") || !hasNote(res, "From 2026 the education credits need a Social Security number valid for work") {
		t.Error("2026 claimant SSN rule")
	}
	// ...but on a joint return one spouse with a valid SSN is enough.
	in = base(2026, "mfj")
	in.Taxpayer = Person{BirthDate: "1975-01-01", HasITIN: true}
	expect(t, mustCompute(t, in), "f8863", map[string]int64{"30": 2500, "7": 2500, "8": 1000})
	// Someone can claim the filer: no credit, unless they don't claim.
	in = base(2026, "single")
	in.TaxpayerCanBeClaimed = true
	res = mustCompute(t, in)
	if attached(res, "f8863") || !hasNote(res, "education credits go on their return") {
		t.Error("claimed dependent must block the credit")
	}
	in.CreditForms.Education.NotClaimedByAnother = true
	expect(t, mustCompute(t, in), "f8863", map[string]int64{"30": 2500})

	// 2025 identification numbers, with the words spelled out: a dependent
	// student with no number at all...
	in = base(2025, "single")
	in.CreditForms.Education.Students[0].ValidSSN = false
	in.CreditForms.Education.Students[0].HasTIN = false
	res = mustCompute(t, in)
	if attached(res, "f8863") || !hasNote(res, "Leo Doe has no Social Security number, individual taxpayer identification number or adoption taxpayer identification number issued by the due date") {
		t.Errorf("2025 dependent student without a number: %v", res.Notes)
	}
	creditWords(t, "dependent student without a number", res)
	// ...a filer who is the student and has no number...
	in = base(2025, "single")
	in.Taxpayer = Person{BirthDate: "1975-01-01"}
	in.CreditForms.Education.Students = []Student{{Name: "Pat Doe", Owner: Taxpayer, HalfTime: true, TuitionAndFees: Dollars(4000),
		Institutions: []School{{Name: "State University", EIN: "12-3456789", Received1098T: true}}}}
	res = mustCompute(t, in)
	if attached(res, "f8863") || !hasNote(res, "Pat Doe has no Social Security number or individual taxpayer identification number issued by the due date") {
		t.Errorf("2025 filer-student without a number: %v", res.Notes)
	}
	creditWords(t, "filer-student without a number", res)
	// ...and a filer without one whose dependent student has one: the
	// lifetime learning credit instead (20% of 4,000 = 800).
	in = base(2025, "single")
	in.Taxpayer = Person{BirthDate: "1975-01-01"}
	res = mustCompute(t, in)
	expect(t, res, "f8863", map[string]int64{"10": 4000, "12": 800, "18": 800})
	if !hasNote(res, "The American opportunity credit needs a Social Security number or individual taxpayer identification number for you, issued by the due date; Leo Doe gets the lifetime learning credit instead.") {
		t.Errorf("2025 filer without a number: %v", res.Notes)
	}
	creditWords(t, "filer without a number", res)
	in = base(2025, "mfj")
	in.Spouse = &Person{BirthDate: "1976-01-01"}
	if res := mustCompute(t, in); !hasNote(res, "for each of you, issued by the due date") {
		t.Errorf("2025 joint filers, one without a number: %v", res.Notes)
	}
}

// Part III paths: the American opportunity questions, expenses after
// tax-free help, course materials, and the refundable part for a young
// filer.
func TestForm8863Students(t *testing.T) {
	in := Input{Year: 2025, FilingStatus: "mfj", Taxpayer: person("1975-01-01"), Spouse: personP("1976-01-01"), W2s: []W2{w2(Taxpayer, 90000)}}
	// Claimed for 4 earlier years: line 23 Yes, then the lifetime learning
	// credit (line 31 = 5,000; 20% = 1,000).
	s := aotcStudent("Ann Doe", 5000)
	s.AOTCClaimed4Years = true
	in.CreditForms.Education.Students = []Student{s}
	res := mustCompute(t, in)
	expect(t, res, "f8863", map[string]int64{"30": 0, "31": 5000, "10": 5000, "11": 5000, "12": 1000, "ws.ratio.17": 1000, "18": 1000, "19": 1000})
	if f := res.Form("f8863"); !f.Checks["23.yes"] || f.Checks["24.yes"] || f.Checks["24.no"] {
		t.Errorf("only line 23 is answered: %v", f.Checks)
	}
	// Tuition 6,000 less 3,500 of tax-free help: 2,500 for the American
	// opportunity credit: 28 = 500; 29 = 125; 30 = 2,125. Course materials of
	// 800 bought elsewhere count too: 3,300; 28 = 1,300; 29 = 325; 30 = 2,325.
	s = aotcStudent("Ben Doe", 6000)
	s.TaxFreeAid = Dollars(3500)
	in.CreditForms.Education.Students = []Student{s}
	expect(t, mustCompute(t, in), "f8863", map[string]int64{"ws.aqee.1": 6000, "ws.aqee.3": 3500, "ws.aqee.4": 2500, "27": 2500, "28": 500, "29": 125, "30": 2125})
	s.CourseMaterials = Dollars(800)
	in.CreditForms.Education.Students = []Student{s}
	expect(t, mustCompute(t, in), "f8863", map[string]int64{"ws.aqee.1": 6800, "27": 3300, "28": 1300, "29": 325, "30": 2325})
	// The lifetime learning credit leaves the course materials out: 6,000 -
	// 3,500 = 2,500; 20% = 500.
	s.Credit = "llc"
	in.CreditForms.Education.Students = []Student{s}
	res = mustCompute(t, in)
	expect(t, res, "f8863", map[string]int64{"ws.aqee.1": 6000, "31": 2500, "12": 500, "19": 500})
	if !hasNote(res, "qualifies for the American opportunity credit, which is always at least as large") {
		t.Error("missing note on choosing the lifetime learning credit")
	}

	// A 20-year-old full-time student filing alone, a parent alive, earned
	// income under half of support: the line 7 box, no refundable part. 2025
	// single, wages 20,000: taxable income 4,250, middle 4,275 x 10% = 427.50,
	// so 428 of tax; line 9 = 2,500, line 19 = 428.
	young := Input{Year: 2025, FilingStatus: "single", Taxpayer: person("2005-03-01"), W2s: []W2{w2(Taxpayer, 20000)}}
	young.CreditForms.Taxpayer.FullTimeStudent = true
	young.CreditForms.Education.Students = []Student{{Name: "Kim Doe", Owner: Taxpayer, HalfTime: true, TuitionAndFees: Dollars(4000),
		Institutions: []School{{Name: "City College", EIN: "98-7654321", Received1098T: true}}}}
	res = mustCompute(t, young)
	expect(t, res, "f8863", map[string]int64{"7": 2500, "8": 0, "9": 2500, "19": 428})
	expect(t, res, "f1040", map[string]int64{"29": 0, "16": 428, "22": 0})
	if !res.Form("f8863").Checks["7.under_24"] {
		t.Error("line 7 box not checked")
	}
	// Earned income at least half of support: the refundable 40% is allowed.
	young.CreditForms.Taxpayer.EarnedHalfOfSupport = true
	res = mustCompute(t, young)
	expect(t, res, "f8863", map[string]int64{"8": 1000, "9": 1500, "19": 428})
	expect(t, res, "f1040", map[string]int64{"29": 1000})

	// Ages follow IRC 1(g), where a person reaches an age the day before the
	// birthday. Born January 1, 2002: 24 at the end of 2025, so the refundable
	// part is allowed; born January 2, 2002: 23, so it is not.
	young.CreditForms.Taxpayer.EarnedHalfOfSupport = false
	for birth, want := range map[string]int64{"2002-01-01": 1000, "2002-01-02": 0} {
		young.Taxpayer = person(birth)
		if got := mustCompute(t, young).Form("f8863").Lines["8"]; got != want {
			t.Errorf("born %s: line 8 = %d, want %d", birth, got, want)
		}
	}
	// Born January 1, 2008: 18 at the end of 2025, so earning half of the
	// support allows the refundable part; born January 2, 2008: under 18, so
	// it doesn't.
	young.CreditForms.Taxpayer.EarnedHalfOfSupport = true
	for birth, want := range map[string]int64{"2008-01-01": 1000, "2008-01-02": 0} {
		young.Taxpayer = person(birth)
		if got := mustCompute(t, young).Form("f8863").Lines["8"]; got != want {
			t.Errorf("born %s, earning half of the support: line 8 = %d, want %d", birth, got, want)
		}
	}

	// No EIN and no Form 1098-T: review notes.
	s = aotcStudent("Cy Doe", 4000)
	s.Institutions = []School{{Name: "Online U"}}
	in.CreditForms.Education.Students = []Student{s}
	res = mustCompute(t, in)
	if !hasNote(res, "needs the school's employer identification number") || !hasNote(res, "No Form 1098-T is marked as received for Cy Doe") {
		t.Errorf("notes: %v", res.Notes)
	}
	// A student with nothing left after tax-free help is left off.
	s = aotcStudent("Di Doe", 3000)
	s.TaxFreeAid = Dollars(3000)
	in.CreditForms.Education.Students = []Student{s}
	res = mustCompute(t, in)
	if attached(res, "f8863") || !hasNote(res, "has no education expenses left") {
		t.Error("a student with no expenses left should not get Form 8863")
	}
}

func TestForm8863InputErrors(t *testing.T) {
	in := Input{Year: 2025, FilingStatus: "single", Taxpayer: person("1980-01-01")}
	in.CreditForms.Education.Students = []Student{{Name: "X", Owner: Spouse}}
	var ie *InputError
	if _, err := Compute(in); !errors.As(err, &ie) || ie.Field != "creditForms.education.students[0].owner" {
		t.Errorf("spouse student on a single return: %v", err)
	}
	in.CreditForms.Education.Students = []Student{{Name: "X", Credit: "hope"}}
	if _, err := Compute(in); !errors.As(err, &ie) || ie.Field != "creditForms.education.students[0].credit" {
		t.Errorf("unknown credit: %v", err)
	}
}

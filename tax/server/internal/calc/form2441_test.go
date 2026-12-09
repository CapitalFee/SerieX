package calc

import (
	"errors"
	"testing"
)

func carePerson(first, birth string, expenses int64) CarePerson {
	return CarePerson{ID: "id-" + first, FirstName: first, LastName: "Doe", BirthDate: birth, Expenses: Dollars(expenses)}
}

func w2Care(o Owner, wages, box10 int64) W2 {
	w := w2(o, wages)
	w.DependentCare = Dollars(box10)
	return w
}

// The line 8 decimal against the printed tables: the 2025 Form 2441 line 8
// table and the 2026 draft Instructions for Form 2441 "2026 Phaseout
// Schedule" (the same for 2027 by law).
func TestCareRateTables(t *testing.T) {
	cases := []struct {
		year int
		st   string
		agi  int64
		want int64
	}{
		{2025, "single", 0, 35}, {2025, "single", 15000, 35}, {2025, "single", 15001, 34}, {2025, "single", 17000, 34}, {2025, "single", 17001, 33},
		{2025, "mfj", 29000, 28}, {2025, "mfj", 29001, 27}, {2025, "hoh", 43000, 21}, {2025, "hoh", 43001, 20}, {2025, "mfj", 400000, 20},
		{2026, "single", 15000, 50}, {2026, "single", 15001, 49}, {2026, "single", 17000, 49}, {2026, "single", 41001, 36}, {2026, "single", 43000, 36},
		{2026, "single", 43001, 35}, {2026, "single", 75000, 35}, {2026, "single", 75001, 34}, {2026, "single", 77000, 34}, {2026, "single", 77001, 33},
		{2026, "hoh", 89001, 27}, {2026, "hoh", 91000, 27}, {2026, "single", 101001, 21}, {2026, "single", 103000, 21}, {2026, "single", 103001, 20},
		{2026, "qss", 75001, 34}, {2026, "mfs", 76000, 34},
		{2026, "mfj", 43001, 35}, {2026, "mfj", 150000, 35}, {2026, "mfj", 150001, 34}, {2026, "mfj", 154000, 34}, {2026, "mfj", 154001, 33},
		{2026, "mfj", 160000, 32}, {2026, "mfj", 202001, 21}, {2026, "mfj", 206000, 21}, {2026, "mfj", 206001, 20}, {2026, "mfj", 1000000, 20},
		{2027, "mfj", 150001, 34}, {2027, "single", 15000, 50},
	}
	for _, c := range cases {
		if got := careRate(c.year, c.st, c.agi); got != c.want {
			t.Errorf("%d %s AGI %d: rate %d, want %d", c.year, c.st, c.agi, got, c.want)
		}
	}
}

// Credits research examples CDCC-1 and CDCC-2 (section 3.4), through the
// whole return.
func TestForm2441Credit(t *testing.T) {
	// CDCC-1: joint, wages 60,000 and 35,000 (AGI 95,000), two children under
	// 13, expenses 5,000 and 3,000. Line 3 = 6,000 (two persons); line 6 =
	// 6,000. 2025: taxable income 95,000 - 31,500 = 63,500; Tax Table row
	// 63,500-63,550, middle 63,525: 2,385 + 12% x 39,675 = 7,146 = line 10;
	// rate 20% (AGI over 43,000); credit 1,200. The child tax credit comes
	// after it: limit 7,146 - 1,200 = 5,946, so 4,400.
	in := Input{Year: 2025, FilingStatus: "mfj", Taxpayer: person("1985-01-01"), Spouse: personP("1987-01-01"),
		Dependents: []Dependent{child("2017-03-01"), child("2020-06-01")},
		W2s:        []W2{w2(Taxpayer, 60000), w2(Spouse, 35000)}}
	in.CreditForms.ChildCare.Persons = []CarePerson{carePerson("Ann", "2017-03-01", 5000), carePerson("Ben", "2020-06-01", 3000)}
	in.CreditForms.ChildCare.Providers = []CareProvider{{Name: "Sunny Day Care", Address: "1 Main St", TIN: "12-3456789", Paid: Dollars(8000)}}
	res := mustCompute(t, in)
	expect(t, res, "f2441", map[string]int64{"1.row1.e": 8000, "2.row1.d": 5000, "2.row2.d": 3000, "3": 6000, "4": 60000, "5": 35000, "6": 6000,
		"7": 95000, "8": 20, "9a": 1200, "9b": 0, "9c": 1200, "10": 7146, "11": 1200, "ws.clw.1": 7146, "ws.clw.2": 0})
	expect(t, res, "f1040s3", map[string]int64{"2": 1200, "8": 1200})
	expect(t, res, "f1040", map[string]int64{"18": 7146, "19": 4400, "20": 1200, "22": 1546})
	f := res.Form("f2441")
	if f.Text["1.row1.a"] != "Sunny Day Care" || f.Text["1.row1.c"] != "12-3456789" || !f.Checks["1.row1.d.no"] || f.Text["2.row1.a.first"] != "Ann" || f.Text["ws.ref.person1"] != "id-Ann" {
		t.Errorf("Part I or line 2 text: %v %v", f.Text, f.Checks)
	}
	if f.Checks["2.row1.c"] || f.Checks["box_A"] || f.Checks["box_B"] {
		t.Errorf("unexpected boxes: %v", f.Checks)
	}

	// 2026: rate 35% (AGI between 43,000 and 150,000 joint): 2,100. Taxable
	// income 95,000 - 32,200 = 62,800; middle 62,825: 2,480 + 12% x 38,025 =
	// 7,043.
	in.Year = 2026
	res = mustCompute(t, in)
	expect(t, res, "f2441", map[string]int64{"1a.provider1": 0, "1e.provider1": 8000, "3": 6000, "6": 6000, "8": 35, "9a": 2100, "10": 7043, "11": 2100})
	if f := res.Form("f2441"); f.Text["1a.provider1"] != "Sunny Day Care" || !f.Checks["1d.provider1.no"] {
		t.Errorf("2026 Part I keys: %v %v", f.Text, f.Checks)
	}

	// CDCC-2: head of household, AGI 90,000, one child, expenses 4,000. Line 3
	// = 3,000. 2025: 20%, 600. 2026: AGI over 75,000 by 15,000 = 7.5, so 8
	// steps: 35% - 8 = 27% (the row 89,000-91,000 of the 2026 schedule): 810.
	hoh := Input{Year: 2025, FilingStatus: "hoh", Taxpayer: person("1984-01-01"), Dependents: []Dependent{child("2018-01-01")}, W2s: []W2{w2(Taxpayer, 90000)}}
	hoh.CreditForms.ChildCare.Persons = []CarePerson{carePerson("Cy", "2018-01-01", 4000)}
	expect(t, mustCompute(t, hoh), "f2441", map[string]int64{"3": 3000, "5": 90000, "6": 3000, "8": 20, "9a": 600, "11": 600})
	hoh.Year = 2026
	expect(t, mustCompute(t, hoh), "f2441", map[string]int64{"3": 3000, "6": 3000, "8": 27, "9a": 810, "11": 810})
}

// Part III, dependent care benefits: the credits research example CDCC-3 and
// the cases around the exclusion limit.
func TestForm2441Benefits(t *testing.T) {
	// CDCC-3, 2026 joint, AGI 160,000, two children, expenses 10,000, 5,000
	// of employer benefits. Part III: 12 = 5,000; 15 = 5,000; 16 = 10,000;
	// 17 = 5,000; 20 = 5,000; 21 = 7,500; 22 = 0 (No); 25 = 5,000; 26 = 0.
	// Lines 27-31: 6,000 - 5,000 = 1,000 = line 31 = line 3. Rate: 160,000 is
	// 10,000 over 150,000; 2.5 steps of 4,000, so 3: 32%. Credit 320. Column
	// (d) leaves out the 5,000 of benefits: 6,000 - 5,000 = 1,000 and 4,000.
	in := Input{Year: 2026, FilingStatus: "mfj", Taxpayer: person("1980-01-01"), Spouse: personP("1981-01-01"),
		Dependents: []Dependent{child("2016-01-01"), child("2019-01-01")},
		W2s:        []W2{w2Care(Taxpayer, 100000, 5000), w2(Spouse, 60000)}}
	in.CreditForms.ChildCare.Persons = []CarePerson{carePerson("Al", "2016-01-01", 6000), carePerson("Bo", "2019-01-01", 4000)}
	res := mustCompute(t, in)
	expect(t, res, "f2441", map[string]int64{"12": 5000, "13": 0, "15": 5000, "16": 10000, "17": 5000, "18": 100000, "19": 60000, "20": 5000,
		"21": 7500, "22": 0, "23": 5000, "24": 0, "25": 5000, "26": 0, "27": 6000, "28": 5000, "29": 1000, "30": 5000, "31": 1000,
		"2.row1.d": 1000, "2.row2.d": 4000, "3": 1000, "4": 100000, "5": 60000, "6": 1000, "7": 160000, "8": 32, "9a": 320, "11": 320})
	expect(t, res, "f1040", map[string]int64{"1e": 0, "1z": 160000, "11a": 160000})
	if f := res.Form("f2441"); !f.Checks["22.no"] || f.Checks["22.yes"] {
		t.Errorf("line 22 boxes: %v", f.Checks)
	}
	if hasNote(res, "not figured yet") {
		t.Error("the core's 'Form 2441 not figured' note should be gone")
	}

	// The same with 7,500 of benefits: line 28 = 7,500 is over the 6,000
	// limit, so no credit is left; the form stays attached for Part III.
	in.W2s[0].DependentCare = Dollars(7500)
	res = mustCompute(t, in)
	expect(t, res, "f2441", map[string]int64{"12": 7500, "17": 7500, "20": 7500, "25": 7500, "26": 0, "28": 7500, "29": 0, "3": 0, "11": 0})
	expect(t, res, "f1040s3", map[string]int64{"2": 0})
	if !attached(res, "f2441") || !hasNote(res, "use up the $6,000 expense limit") {
		t.Errorf("benefits-only Form 2441: attached %v, notes %v", attached(res, "f2441"), res.Notes)
	}

	// Box 10 of 9,000 is over the plan's 7,500 limit: the 1,500 above it is
	// already in box 1, so line 12 = 7,500.
	in.W2s[0].DependentCare = Dollars(9000)
	res = mustCompute(t, in)
	expect(t, res, "f2441", map[string]int64{"12": 7500, "26": 0})
	if !hasNote(res, "already in box 1") {
		t.Error("missing box 1 note")
	}

	// Finding C08's example: two employers give 4,000 each in 2026 (8,000);
	// expenses 9,000. Line 17 = 8,000; 20 = 8,000; 21 = 7,500; 25 = 7,500; 26 =
	// 500 = Form 1040 line 1e, so line 1z = 80,000 + 70,000 + 500 = 150,500.
	// For the credit, line 4 and 5 add each spouse's share of the 500 (half
	// each, by their benefits): 80,250 and 70,250.
	c08 := Input{Year: 2026, FilingStatus: "mfj", Taxpayer: person("1980-01-01"), Spouse: personP("1981-01-01"),
		W2s: []W2{w2Care(Taxpayer, 80000, 4000), w2Care(Spouse, 70000, 4000)}}
	c08.CreditForms.ChildCare.Persons = []CarePerson{carePerson("Al", "2016-01-01", 5000), carePerson("Bo", "2019-01-01", 4000)}
	res = mustCompute(t, c08)
	expect(t, res, "f2441", map[string]int64{"12": 8000, "17": 8000, "18": 80000, "19": 70000, "20": 8000, "21": 7500, "25": 7500, "26": 500,
		"28": 7500, "29": 0, "4": 80250, "5": 70250, "11": 0})
	expect(t, res, "f1040", map[string]int64{"1e": 500, "1z": 150500})
	if !hasNote(res, "$500 of your dependent care benefits is taxable (line 1e).") {
		t.Errorf("missing C08 note: %v", res.Notes)
	}
	// Form 1040 line 1e points to Form 2441 line 26, so its trace reaches the
	// W-2s' box 10.
	if e := res.Form("f1040").Explain["1e"]; len(e.Inputs) != 1 || e.Inputs[0].Line != "f2441:26" || e.Inputs[0].Cents != 50000 {
		t.Errorf("line 1e inputs: %+v", e.Inputs)
	}

	// 2025, benefits over expenses: 5,000 of benefits, 3,000 of expenses.
	// Line 17 = 3,000; 25 = 3,000; 26 = 2,000 taxable. No credit: 28 = 3,000
	// uses the 3,000 limit.
	over := Input{Year: 2025, FilingStatus: "mfj", Taxpayer: person("1980-01-01"), Spouse: personP("1981-01-01"),
		W2s: []W2{w2Care(Taxpayer, 50000, 5000), w2(Spouse, 30000)}}
	over.CreditForms.ChildCare.Persons = []CarePerson{carePerson("Al", "2018-01-01", 3000)}
	res = mustCompute(t, over)
	expect(t, res, "f2441", map[string]int64{"12": 5000, "16": 3000, "17": 3000, "20": 3000, "21": 5000, "25": 3000, "26": 2000, "27": 3000, "28": 3000, "29": 0, "11": 0})
	expect(t, res, "f1040", map[string]int64{"1a": 80000, "1e": 2000, "1z": 82000})

	// Grace period carryover and a forfeit (2025): 12 = 5,000, 13 = 300, 14 =
	// (200); 15 = 5,100; expenses 6,000: 17 = 5,100; 20 = 5,100; 21 = 5,000;
	// 25 = 5,000; 26 = 100.
	grace := over
	grace.CreditForms.ChildCare.Persons = []CarePerson{carePerson("Al", "2018-01-01", 6000)}
	grace.CreditForms.ChildCare.GracePeriodCarryover = Dollars(300)
	grace.CreditForms.ChildCare.Forfeited = Dollars(200)
	expect(t, mustCompute(t, grace), "f2441", map[string]int64{"12": 5000, "13": 300, "14": -200, "15": 5100, "16": 6000, "17": 5100, "20": 5100, "25": 5000, "26": 100})

	// Benefits with no qualifying person or provider: Part I says "none".
	none := Input{Year: 2025, FilingStatus: "single", Taxpayer: person("1980-01-01"), W2s: []W2{w2Care(Taxpayer, 50000, 1000)}}
	res = mustCompute(t, none)
	expect(t, res, "f2441", map[string]int64{"12": 1000, "16": 0, "17": 0, "26": 1000})
	if res.Form("f2441").Text["1.row1.a"] != "none" {
		t.Errorf("Part I should say none: %v", res.Form("f2441").Text)
	}
}

// Married filing separately: the exclusion's lower limit and the spouse's
// earned income on line 19; the credit only with line A.
func TestForm2441MarriedSeparately(t *testing.T) {
	in := Input{Year: 2026, FilingStatus: "mfs", Taxpayer: person("1980-01-01"), W2s: []W2{w2Care(Taxpayer, 50000, 3000)}}
	in.CreditForms.ChildCare.Persons = []CarePerson{carePerson("Al", "2018-01-01", 4000)}
	in.CreditForms.ChildCare.SpouseEarnedIncome = Dollars(40000)
	// 17 = 3,000; 19 = 40,000; 21 = 3,750; 20 = 3,000; 25 = 3,000; 26 = 0.
	res := mustCompute(t, in)
	expect(t, res, "f2441", map[string]int64{"17": 3000, "18": 50000, "19": 40000, "20": 3000, "21": 3750, "25": 3000, "26": 0, "11": 0})
	if !hasNote(res, "isn't allowed when married filing separately") {
		t.Error("missing married filing separately note")
	}
	// Without the spouse's earned income, line 19 = 0, so all 3,000 is taxable.
	in.CreditForms.ChildCare.SpouseEarnedIncome = Amount{}
	res = mustCompute(t, in)
	expect(t, res, "f2441", map[string]int64{"19": 0, "20": 0, "25": 0, "26": 3000})
	expect(t, res, "f1040", map[string]int64{"1e": 3000})
	if !hasNote(res, "line 19 needs your spouse's earned income") {
		t.Error("missing line 19 note")
	}
	// Treated as unmarried (line A): line 19 = line 18, line 21 = 7,500, and
	// the credit is allowed. Expenses 6,000, benefits 2,000: 28 = 2,000; 29 =
	// 1,000; 30 = 4,000; 31 = 1,000; AGI 50,000 at 35%: 350.
	in.W2s[0].DependentCare = Dollars(2000)
	in.CreditForms.ChildCare.Persons[0].Expenses = Dollars(6000)
	in.CreditForms.ChildCare.MFSUnmarried = true
	res = mustCompute(t, in)
	expect(t, res, "f2441", map[string]int64{"19": 50000, "21": 7500, "25": 2000, "26": 0, "28": 2000, "29": 1000, "30": 4000, "31": 1000, "3": 1000, "8": 35, "9a": 350, "11": 350})
	if !res.Form("f2441").Checks["box_A"] {
		t.Error("line A not checked")
	}
}

// A spouse who was a full-time student is treated as earning $250 a month
// ($500 with two or more qualifying persons); line B is checked.
func TestForm2441DeemedIncome(t *testing.T) {
	// 2025 joint, wages 40,000; the spouse a student for 9 months with no
	// income; one child, expenses 3,000. Line 5 = 9 x 250 = 2,250 = line 6.
	// Rate: 25,000 over 15,000 is 12.5 steps, so 13: 35% - 13 = 22%; 22% x
	// 2,250 = 495. Tax: 40,000 - 31,500 = 8,500, middle 8,525 x 10% = 852.50,
	// so 853; the credit fits.
	in := Input{Year: 2025, FilingStatus: "mfj", Taxpayer: person("1990-01-01"), Spouse: personP("1992-01-01"), W2s: []W2{w2(Taxpayer, 40000)}}
	in.CreditForms.Spouse.CareDeemedMonths = 9
	in.CreditForms.ChildCare.Persons = []CarePerson{carePerson("Al", "2019-01-01", 3000)}
	res := mustCompute(t, in)
	expect(t, res, "f2441", map[string]int64{"3": 3000, "4": 40000, "5": 2250, "6": 2250, "8": 22, "9a": 495, "10": 853, "11": 495})
	if !res.Form("f2441").Checks["box_B"] {
		t.Error("line B not checked")
	}
	// Two children (3,000 each): 9 x 500 = 4,500; 22% x 4,500 = 990, but the
	// tax is 853, so the credit is 853.
	in.CreditForms.ChildCare.Persons = append(in.CreditForms.ChildCare.Persons, carePerson("Bo", "2021-01-01", 3000))
	res = mustCompute(t, in)
	expect(t, res, "f2441", map[string]int64{"3": 6000, "5": 4500, "6": 4500, "9a": 990, "10": 853, "11": 853})
	if !hasNote(res, "limited to the tax: $853 of $990") {
		t.Error("missing tax limit note")
	}
	// The spouse earned 400 a month for 12 months (4,800) and was a student
	// for 6: a twelfth is 400, below 500, so 6 x (500 - 400) = 600 more:
	// line 5 = 5,400.
	in.W2s = append(in.W2s, w2(Spouse, 4800))
	in.CreditForms.Spouse.CareDeemedMonths = 6
	expect(t, mustCompute(t, in), "f2441", map[string]int64{"5": 5400})
}

// Worksheet A: last year's expenses paid this year, at last year's rate
// (the example in the 2026 draft Instructions for Form 2441, line 9b).
func TestForm2441PriorYearExpenses(t *testing.T) {
	// 2026 single, wages 50,000, one child with 3,000 of 2026 expenses: 9a =
	// 35% x 3,000 = 1,050. In 2025 the child's care cost 2,600; 2,000 was paid
	// in 2025 (the 2025 credit used 2,000) and 600 in 2026. Worksheet A: 1 =
	// 2,000; 2 = 600; 3 = 2,600; 4 = 3,000; 5 = 0; 6 = 3,000; 7 = 30,000; 8 =
	// 2,600; 9 = 2,000; 10 = 600; 11 = 50,000; 12 = 0.20 (the 2025 table); 13
	// = 120 = line 9b. 9c = 1,170. Tax: 50,000 - 16,100 = 33,900, middle
	// 33,925: 1,240 + 12% x 21,525 = 3,823; the credit fits.
	in := Input{Year: 2026, FilingStatus: "single", Taxpayer: person("1990-01-01"), W2s: []W2{w2(Taxpayer, 50000)}}
	in.CreditForms.ChildCare.Persons = []CarePerson{carePerson("Al", "2021-01-01", 3000)}
	in.CreditForms.ChildCare.PriorYear = CarePriorYear{ExpensesPaid: Dollars(600), Line3: Dollars(2000), Line6: Dollars(2000), AGI: Dollars(50000), EarnedIncome: Dollars(30000)}
	res := mustCompute(t, in)
	expect(t, res, "f2441", map[string]int64{"9a": 1050, "ws.wsa.3": 2600, "ws.wsa.6": 3000, "ws.wsa.8": 2600, "ws.wsa.10": 600, "ws.wsa.12": 20, "ws.wsa.13": 120,
		"9b": 120, "9c": 1170, "10": 3823, "11": 1170})
	if !hasNote(res, "Attach Worksheet A") {
		t.Error("missing Worksheet A note")
	}
	// Only last year's expenses (no current-year ones): the form is still
	// figured for line 9b.
	in.CreditForms.ChildCare.Persons = nil
	expect(t, mustCompute(t, in), "f2441", map[string]int64{"3": 0, "9a": 0, "9b": 120, "11": 120})
}

// Who is a qualifying person, the column (c) box, and more than three rows.
func TestForm2441Persons(t *testing.T) {
	// 2025: born 2011 (14 at year end, not disabled) doesn't qualify; born
	// 2012 (turned 13) counts for the part of the year before the birthday; a
	// disabled 15-year-old qualifies with column (c) checked.
	in := Input{Year: 2025, FilingStatus: "mfj", Taxpayer: person("1980-01-01"), Spouse: personP("1981-01-01"), W2s: []W2{w2(Taxpayer, 70000), w2(Spouse, 50000)}}
	dis := carePerson("Cal", "2010-05-01", 2500)
	dis.Disabled = true
	in.CreditForms.ChildCare.Persons = []CarePerson{carePerson("Ann", "2011-02-01", 4000), carePerson("Ben", "2012-07-01", 1500), dis}
	res := mustCompute(t, in)
	expect(t, res, "f2441", map[string]int64{"2.row1.d": 1500, "2.row2.d": 2500, "3": 4000, "6": 4000, "8": 20, "9a": 800})
	f := res.Form("f2441")
	if f.Text["2.row1.a.first"] != "Ben" || f.Text["2.row2.a.first"] != "Cal" || f.Checks["2.row1.c"] || !f.Checks["2.row2.c"] {
		t.Errorf("rows: %v %v", f.Text, f.Checks)
	}
	if !hasNote(res, "Ann Doe was 13 or older for all of 2025") || !hasNote(res, "Ben Doe turned 13 in 2025") {
		t.Errorf("notes: %v", res.Notes)
	}

	// Four qualifying persons: the three with the largest expenses fill line 2
	// and the box for more than three is checked; line 3 = 6,000 limit.
	in.CreditForms.ChildCare.Persons = []CarePerson{carePerson("A", "2015-01-01", 1000), carePerson("B", "2016-01-01", 3000), carePerson("C", "2017-01-01", 500), carePerson("D", "2018-01-01", 2000)}
	res = mustCompute(t, in)
	expect(t, res, "f2441", map[string]int64{"2.row1.d": 3000, "2.row2.d": 2000, "2.row3.d": 1000, "3": 6000})
	if f := res.Form("f2441"); !f.Checks["2.more_than_three"] || f.Text["2.row1.a.first"] != "B" || f.Text["2.row3.a.first"] != "A" {
		t.Errorf("more than three: %v %v", f.Text, f.Checks)
	}

	// Four providers: the three highest paid, a tax-exempt one, household
	// employee boxes, 2026 keys.
	in.Year = 2026
	in.CreditForms.ChildCare.Providers = []CareProvider{
		{Name: "Small", Paid: Dollars(100)}, {Name: "Church Care", TaxExempt: true, Paid: Dollars(3000)},
		{Name: "Nanny Jo", Address: "2 Oak St", TIN: "123-45-6789", HouseholdEmployee: true, Paid: Dollars(2000)}, {Name: "Camp", Paid: Dollars(1400)}}
	res = mustCompute(t, in)
	f = res.Form("f2441")
	expect(t, res, "f2441", map[string]int64{"1e.provider1": 3000, "1e.provider2": 2000, "1e.provider3": 1400})
	if !f.Checks["1.more_than_three"] || f.Text["1c.provider1"] != "Tax-Exempt" || f.Text["1a.provider2"] != "Nanny Jo" || !f.Checks["1d.provider2.yes"] || !f.Checks["1d.provider3.no"] {
		t.Errorf("providers: %v %v", f.Text, f.Checks)
	}
}

// A spouse with self-employment: Part III waits for Schedule SE, because
// earned income subtracts the deductible part of self-employment tax.
func TestForm2441SelfEmployedSpouse(t *testing.T) {
	// 2025 joint: wages 50,000 with 5,000 in box 10; the spouse's business
	// makes 4,000 (Schedule SE: 4,000 x 92.35% x 15.3% = 565.18, so 565;
	// line 13 is half, 283). One child, expenses 6,000. Line 19 = 4,000 -
	// 283 = 3,717; 20 = 3,717; 25 = 3,717; 26 = 5,000 - 3,717 = 1,283 = line
	// 1e. No credit: line 28 = 3,717 is over the 3,000 limit.
	in := Input{Year: 2025, FilingStatus: "mfj", Taxpayer: person("1980-01-01"), Spouse: personP("1981-01-01"), W2s: []W2{w2Care(Taxpayer, 50000, 5000)}}
	in.SelfEmployment.Businesses = []Business{seShop(Spouse, "Studio", 4000, BusinessExpenses{})}
	in.CreditForms.ChildCare.Persons = []CarePerson{carePerson("Al", "2018-01-01", 6000)}
	res := mustCompute(t, in)
	seLines(t, "spouse's Schedule SE", seForm(res, "f1040sse", "spouse", 0), map[string]int64{"3": 4000, "12": 565, "13": 283})
	expect(t, res, "f2441", map[string]int64{"17": 5000, "18": 50000, "19": 3717, "20": 3717, "25": 3717, "26": 1283, "29": 0, "11": 0})
	expect(t, res, "f1040", map[string]int64{"1e": 1283, "1z": 51283})
	expect(t, res, "f1040s1", map[string]int64{"3": 4000, "15": 283})
	if e := res.Form("f2441").Explain["19"]; len(e.Inputs) != 2 || e.Inputs[0].Line != "f1040sse@spouse:3" || e.Inputs[1].Line != "f1040sse@spouse:13" || e.Inputs[1].Cents != -28300 {
		t.Errorf("line 19 inputs: %+v", e.Inputs)
	}
}

// A statutory employee's pay (Schedule C line 1) is earned income (2025
// Instructions for Form 2441, lines 4 and 5, item 3).
func TestForm2441StatutoryEmployee(t *testing.T) {
	// 2025 joint: the taxpayer's wages 40,000; the spouse's statutory
	// employee pay 15,000, not in line 1z. One child, expenses 3,000. Line 4 =
	// 40,000; line 5 = 15,000; line 6 = 3,000; AGI 55,000: 20%, so 600.
	in := Input{Year: 2025, FilingStatus: "mfj", Taxpayer: person("1980-01-01"), Spouse: personP("1981-01-01"), W2s: []W2{w2(Taxpayer, 40000)}}
	in.SelfEmployment.Businesses = []Business{seStatutory(Spouse, "Insurance Agency", 15000)}
	in.CreditForms.ChildCare.Persons = []CarePerson{carePerson("Al", "2018-01-01", 3000)}
	res := mustCompute(t, in)
	expect(t, res, "f1040", map[string]int64{"1z": 40000, "11a": 55000})
	expect(t, res, "f2441", map[string]int64{"4": 40000, "5": 15000, "6": 3000, "8": 20, "9a": 600, "11": 600})
	if in5 := res.Form("f2441").Explain["5"].Inputs; len(in5) != 1 || in5[0].Line != "f1040sc@spouse:1" || in5[0].Cents != 1500000 {
		t.Errorf("line 5 inputs: %+v", in5)
	}
}

// Both spouses self-employed: each one's earned income subtracts the
// deductible part of their own self-employment tax (their Schedule SE line
// 13), not a share of Schedule 1 line 15.
func TestForm2441BothSelfEmployed(t *testing.T) {
	// 2025 joint. The taxpayer: wages 60,000 and a business making 20,000
	// (Schedule SE: 20,000 x 92.35% = 18,470; x 15.3% = 2,825.91, so 2,826;
	// line 13 = 1,413). The spouse: a business making 350 and no wages; net
	// earnings of 323 are under 400, so no Schedule SE and nothing to
	// subtract. One child, expenses 3,000.
	//
	// Line 4 = 60,000 + 20,000 - 1,413 = 78,587; line 5 = 350; line 6 = 350.
	// AGI 60,000 + 20,350 - 1,413 = 78,937: 20%, so line 9a = 70. (Splitting
	// line 15 by profit would have taken 24 from the spouse: 326 and 65.)
	in := Input{Year: 2025, FilingStatus: "mfj", Taxpayer: person("1980-01-01"), Spouse: personP("1981-01-01"), W2s: []W2{w2(Taxpayer, 60000)}}
	in.SelfEmployment.Businesses = []Business{seShop(Taxpayer, "Consulting", 20000, BusinessExpenses{}), seShop(Spouse, "Crafts", 350, BusinessExpenses{})}
	in.CreditForms.ChildCare.Persons = []CarePerson{carePerson("Al", "2018-01-01", 3000)}
	res := mustCompute(t, in)
	expect(t, res, "f1040s1", map[string]int64{"3": 20350, "15": 1413})
	expect(t, res, "f2441", map[string]int64{"3": 3000, "4": 78587, "5": 350, "6": 350, "7": 78937, "8": 20, "9a": 70, "11": 70})
	e := res.Form("f2441").Explain
	if in4 := e["4"].Inputs; len(in4) != 3 || in4[1].Line != "f1040sse@taxpayer:3" || in4[2].Line != "f1040sse@taxpayer:13" || in4[2].Cents != -141300 {
		t.Errorf("line 4 inputs: %+v", in4)
	}
	if in5 := e["5"].Inputs; len(in5) != 1 || in5[0].Line != "f1040sse@spouse:3" || in5[0].Cents != 35000 {
		t.Errorf("line 5 inputs: %+v", in5)
	}
}

func TestForm2441InputErrors(t *testing.T) {
	in := Input{Year: 2025, FilingStatus: "single", Taxpayer: person("1980-01-01")}
	in.CreditForms.ChildCare.Persons = []CarePerson{{FirstName: "X", BirthDate: "2020-13-01"}}
	_, err := Compute(in)
	var ie *InputError
	if !errors.As(err, &ie) || ie.Field != "creditForms.childCare.persons[0].birthDate" {
		t.Errorf("bad date: %v", err)
	}
	in.CreditForms.ChildCare.Persons = []CarePerson{{FirstName: "X", BirthDate: "2020-01-01", Expenses: Dollars(-5)}}
	if _, err := Compute(in); !errors.As(err, &ie) || ie.Field != "creditForms.childCare.persons[0].expenses" {
		t.Errorf("negative expenses: %v", err)
	}
}

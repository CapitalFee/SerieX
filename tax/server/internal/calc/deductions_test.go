package calc

import (
	"testing"
)

// withModule installs a module for one test (the hook mechanism later forms
// use), here only to feed a known Schedule C result into the return.
func withModule(t *testing.T, s Slot, fn Module) {
	t.Helper()
	old := modules[s]
	modules[s] = []module{{form: "test", fn: fn}}
	t.Cleanup(func() { modules[s] = old })
}

// Standard deduction: Publication 501 (2025), "Examples" (p. 24) and
// "Standard Deduction for Dependents" examples 1-4 (p. 24), and the 2025
// Instructions for Form 1040 chart (p. 35).
func TestStandardDeductionPub501(t *testing.T) {
	std := func(in Input) int64 {
		t.Helper()
		return mustCompute(t, in).Summary.StandardDeduction
	}
	// Example 1: joint, both under 65, not blind: $31,500.
	if got := std(Input{Year: 2025, FilingStatus: "mfj", Taxpayer: person("1980-01-01"), Spouse: personP("1981-01-01"), W2s: []W2{w2(Taxpayer, 80000)}}); got != 31500 {
		t.Errorf("example 1: %d", got)
	}
	// Example 2: one spouse blind: 31,500 + 1,600 = $33,100.
	sp := person("1981-01-01")
	sp.Blind = true
	if got := std(Input{Year: 2025, FilingStatus: "mfj", Taxpayer: person("1980-01-01"), Spouse: &sp, W2s: []W2{w2(Taxpayer, 80000)}}); got != 33100 {
		t.Errorf("example 2: %d", got)
	}
	// Example 3: both over 65: 31,500 + 2 x 1,600 = $34,700.
	if got := std(Input{Year: 2025, FilingStatus: "mfj", Taxpayer: person("1955-01-01"), Spouse: personP("1957-06-01"), Retirement: []Retirement{pension(40000)}}); got != 34700 {
		t.Errorf("example 3: %d", got)
	}

	// Dependents (Table 8). Example 1: single, 16, interest $780, wages $150:
	// $150 + $450 = $600 on line 3; the larger of $600 and $1,350 = $1,350.
	in := Input{Year: 2025, FilingStatus: "single", Taxpayer: person("2009-03-01"), TaxpayerCanBeClaimed: true,
		W2s: []W2{w2(Taxpayer, 150)}, Interest: []Interest{{Payer: "Bank", Interest: Dollars(780)}}}
	res := mustCompute(t, in)
	expect(t, res, "f1040", map[string]int64{"ws.stddep.earned": 150, "ws.stddep.2": 1350, "ws.stddep.4a": 1350, "12e": 1350, "15": 0})
	// Example 2: 22, married filing separately (spouse does not itemize),
	// interest $1,500, wages $3,800: 3,800 + 450 = $4,250.
	in = Input{Year: 2025, FilingStatus: "mfs", Taxpayer: person("2003-05-01"), TaxpayerCanBeClaimed: true,
		W2s: []W2{w2(Taxpayer, 3800)}, Interest: []Interest{{Payer: "Bank", Interest: Dollars(1500)}}}
	if got := std(in); got != 4250 {
		t.Errorf("dependent example 2: %d", got)
	}
	// Example 3: single, 18, blind, interest $1,300, wages $2,900: 2,900 +
	// 450 = 3,350, plus $2,000 for one box = $5,350.
	p := person("2007-02-01")
	p.Blind = true
	in = Input{Year: 2025, FilingStatus: "single", Taxpayer: p, TaxpayerCanBeClaimed: true,
		W2s: []W2{w2(Taxpayer, 2900)}, Interest: []Interest{{Payer: "Bank", Interest: Dollars(1300)}}}
	res = mustCompute(t, in)
	expect(t, res, "f1040", map[string]int64{"ws.stddep.1": 1, "ws.stddep.4a": 3350, "ws.stddep.4b": 2000, "ws.stddep.4c": 5350, "12e": 5350})
	// Example 4: single, 18, wages $7,000, interest $500, business loss
	// $3,000: earned income 7,000 - 3,000 = 4,000; 4,000 + 450 = $4,450. The
	// business loss reaches Schedule 1 line 3 through the Schedule C slot.
	withModule(t, SlotBusinessIncome, func(r *ret) error { r.businessIncome = -3000; return nil })
	in = Input{Year: 2025, FilingStatus: "single", Taxpayer: person("2007-02-01"), TaxpayerCanBeClaimed: true,
		W2s: []W2{w2(Taxpayer, 7000)}, Interest: []Interest{{Payer: "Bank", Interest: Dollars(500)}}}
	res = mustCompute(t, in)
	expect(t, res, "f1040", map[string]int64{"ws.stddep.earned": 4000, "ws.stddep.4a": 4450, "12e": 4450, "8": -3000})
	expect(t, res, "f1040s1", map[string]int64{"3": -3000, "10": -3000})
}

// More standard deduction rules (rates research section 4.5, worked by hand).
func TestStandardDeductionRules(t *testing.T) {
	cases := []struct {
		name string
		in   Input
		want int64
	}{
		// 2026 hoh born Dec 1, 1961 (before Jan 2, 1962): 24,150 + 2,050.
		{"hoh 65", Input{Year: 2026, FilingStatus: "hoh", Taxpayer: person("1961-12-01")}, 26200},
		// 2026 qss aged 67: married amount 1,650: 32,200 + 1,650.
		{"qss 67", Input{Year: 2026, FilingStatus: "qss", Taxpayer: person("1959-04-01")}, 33850},
		// 2026 mfs whose spouse itemizes: zero even at 70.
		{"mfs spouse itemizes", Input{Year: 2026, FilingStatus: "mfs", Taxpayer: person("1956-01-01"), SpouseItemizes: true}, 0},
		// 2026 mfs, spouse 70 with no income, not filing, not a dependent: 16,100 + 1,650.
		{"mfs spouse box", Input{Year: 2026, FilingStatus: "mfs", Taxpayer: person("1976-01-01"), Spouse: personP("1956-01-01"), SpouseNoIncomeNotFiling: true}, 17750},
		// 2025 mfj, one born Mar 3, 1960, the other 1963 and blind: 31,500 + 2 x 1,600.
		{"mfj 65 and blind", Input{Year: 2025, FilingStatus: "mfj", Taxpayer: person("1960-03-03"), Spouse: &Person{BirthDate: "1963-08-01", Blind: true, ValidSSN: true}}, 34700},
		// 2026 dependent, single, 66, wages 20,000: line 2 = 20,450; line 3 =
		// 16,100; line 4a = 16,100; line 4b = 2,050; total 18,150.
		{"dependent 66", Input{Year: 2026, FilingStatus: "single", Taxpayer: person("1960-01-01"), TaxpayerCanBeClaimed: true, W2s: []W2{w2(Taxpayer, 20000)}}, 18150},
		// 2025 dependent, single, wages 4,000: 4,450.
		{"dependent wages", Input{Year: 2025, FilingStatus: "single", Taxpayer: person("2006-01-01"), TaxpayerCanBeClaimed: true, W2s: []W2{w2(Taxpayer, 4000)}}, 4450},
		// Died Feb 13, 2025, born Feb 14, 1960: 65 at death (the day before the
		// birthday), so the box counts: 15,750 + 2,000.
		{"died at 65", Input{Year: 2025, FilingStatus: "single", Taxpayer: Person{BirthDate: "1960-02-14", DeathDate: "2025-02-13", ValidSSN: true}}, 17750},
		// Died one day earlier: not 65.
		{"died before 65", Input{Year: 2025, FilingStatus: "single", Taxpayer: Person{BirthDate: "1960-02-14", DeathDate: "2025-02-12", ValidSSN: true}}, 15750},
		// 2027 planning, single under 65: the 2027 estimate 16,600.
		{"2027 estimate", Input{Year: 2027, FilingStatus: "single", Taxpayer: person("1990-01-01")}, 16600},
	}
	for _, c := range cases {
		if got := mustCompute(t, c.in).Summary.StandardDeduction; got != c.want {
			t.Errorf("%s: %d, want %d", c.name, got, c.want)
		}
	}
	// A child with $3,000 of interest and $600 of wages: $1,350; taxable
	// income 2,250; unearned income over $2,700, so Form 8615 may apply.
	res := mustCompute(t, Input{Year: 2026, FilingStatus: "single", Taxpayer: person("2012-01-01"), TaxpayerCanBeClaimed: true,
		W2s: []W2{w2(Taxpayer, 600)}, Interest: []Interest{{Payer: "Bank", Interest: Dollars(3000)}}})
	expect(t, res, "f1040", map[string]int64{"12e": 1350, "15": 2250})
	if !hasNote(res, "Form 8615") {
		t.Error("missing Form 8615 note")
	}
}

// Schedule 1-A examples (deductions research section 6), worked by hand.
func TestSchedule1A(t *testing.T) {
	// 2025 single server: W-2 tips $18,000, MAGI $162,500: excess 12,500 is 12
	// full steps, reduction 1,200, deduction 16,800 (line 38 to 1040 line 13b).
	w := w2(Taxpayer, 162500)
	w.QualifiedTips = Dollars(18000)
	res := mustCompute(t, Input{Year: 2025, FilingStatus: "single", Taxpayer: person("1990-01-01"), W2s: []W2{w}})
	expect(t, res, "f1040s1a", map[string]int64{"3": 162500, "4a": 18000, "4c": 18000, "6": 18000, "7": 18000, "9": 150000, "10": 12500, "11": 12, "12": 1200, "13": 16800, "38": 16800})
	expect(t, res, "f1040", map[string]int64{"13b": 16800, "13a": 0})

	// 2026 joint, both tipped: 18,000 + 12,000 = 30,000, limited to 25,000;
	// MAGI 340,250: 40 steps, reduction 4,000, deduction 21,000 (line 44 to
	// 1040 line 13a).
	a, b := w2(Taxpayer, 200000), w2(Spouse, 140250)
	a.QualifiedTips, b.QualifiedTips = Dollars(18000), Dollars(12000)
	res = mustCompute(t, Input{Year: 2026, FilingStatus: "mfj", Taxpayer: person("1990-01-01"), Spouse: personP("1991-01-01"), W2s: []W2{a, b}})
	expect(t, res, "f1040s1a", map[string]int64{"4a.iii": 18000, "4a.v": 18000, "4b.iii": 12000, "5": 30000, "8": 30000, "9": 25000, "10": 340250, "11": 300000, "12": 40250, "13": 40, "14": 4000, "15": 21000, "44": 21000})
	expect(t, res, "f1040", map[string]int64{"13a": 21000})

	// Overtime. 2025 single, FLSA premium $5,000, MAGI $120,000: 5,000.
	w = w2(Taxpayer, 120000)
	w.QualifiedOvertime = Dollars(5000)
	res = mustCompute(t, Input{Year: 2025, FilingStatus: "single", Taxpayer: person("1990-01-01"), W2s: []W2{w}})
	expect(t, res, "f1040s1a", map[string]int64{"14a": 5000, "14c": 5000, "15": 5000, "21": 5000, "38": 5000})
	// 2026 single, code TT $9,000, MAGI $168,400: 18 steps, deduction 7,200.
	w = w2(Taxpayer, 168400)
	w.QualifiedOvertime = Dollars(9000)
	res = mustCompute(t, Input{Year: 2026, FilingStatus: "single", Taxpayer: person("1990-01-01"), W2s: []W2{w}})
	expect(t, res, "f1040s1a", map[string]int64{"16a.iii": 9000, "17": 9000, "20": 9000, "21": 9000, "24": 18400, "25": 18, "26": 1800, "27": 7200})
	// 2026 joint, code TT $26,000 (limit 25,000), MAGI $310,999: 10.999 steps
	// round down to 10; deduction 24,000.
	w = w2(Taxpayer, 310999)
	w.QualifiedOvertime = Dollars(26000)
	res = mustCompute(t, Input{Year: 2026, FilingStatus: "mfj", Taxpayer: person("1990-01-01"), Spouse: personP("1990-01-01"), W2s: []W2{w}})
	expect(t, res, "f1040s1a", map[string]int64{"21": 25000, "25": 10, "27": 24000})

	// Car loan interest. 2025 single, $3,200, MAGI $103,500: 3.5 steps round
	// up to 4, reduction 800, deduction 2,400.
	loan := CarLoan{VIN: "1HGCM82633A004352", Interest: Dollars(3200), OriginalUse: true, USAssembly: true}
	res = mustCompute(t, Input{Year: 2025, FilingStatus: "single", Taxpayer: person("1990-01-01"), W2s: []W2{w2(Taxpayer, 103500)}, Schedule1A: Schedule1AItems{CarLoans: []CarLoan{loan}}})
	expect(t, res, "f1040s1a", map[string]int64{"22a.iii": 3200, "23": 3200, "24": 3200, "27": 3500, "28": 4, "29": 800, "30": 2400})
	// 2026 joint, $11,000 (limit 10,000), MAGI $212,400: 13 steps, deduction 7,400.
	loan.Interest = Dollars(11000)
	res = mustCompute(t, Input{Year: 2026, FilingStatus: "mfj", Taxpayer: person("1990-01-01"), Spouse: personP("1990-01-01"), W2s: []W2{w2(Taxpayer, 212400)}, Schedule1A: Schedule1AItems{CarLoans: []CarLoan{loan}}})
	expect(t, res, "f1040s1a", map[string]int64{"28a.iii": 11000, "29": 11000, "30": 10000, "34": 13, "35": 2600, "36": 7400})
	if f := res.Form("f1040s1a"); !f.Checks["28a.1.yes"] || !f.Checks["28a.2.yes"] || f.Text["28a.i"] != loan.VIN {
		t.Errorf("vehicle questions or VIN not set: %v %v", f.Checks, f.Text)
	}
	// Edges: single, $10,000. At MAGI $149,000: 49 steps, $200 left; at
	// $149,001: 50 steps, nothing.
	loan.Interest = Dollars(10000)
	for magi, want := range map[int64]int64{149000: 200, 149001: 0} {
		res = mustCompute(t, Input{Year: 2026, FilingStatus: "single", Taxpayer: person("1990-01-01"), W2s: []W2{w2(Taxpayer, magi)}, Schedule1A: Schedule1AItems{CarLoans: []CarLoan{loan}}})
		if got := res.Summary.OtherDeductions; got != want {
			t.Errorf("car loan at MAGI %d: %d, want %d", magi, got, want)
		}
	}
	// Married filing separately may claim car loan interest ($100,000 start).
	res = mustCompute(t, Input{Year: 2026, FilingStatus: "mfs", Taxpayer: person("1990-01-01"), W2s: []W2{w2(Taxpayer, 95000)}, Schedule1A: Schedule1AItems{CarLoans: []CarLoan{loan}}})
	expect(t, res, "f1040s1a", map[string]int64{"36": 10000})

	// Seniors. 2025 single, 67, MAGI $92,000: 17,000 x 6% = 1,020; 4,980.
	res = mustCompute(t, Input{Year: 2025, FilingStatus: "single", Taxpayer: person("1958-03-01"), Retirement: []Retirement{pension(92000)}})
	expect(t, res, "f1040s1a", map[string]int64{"31": 92000, "32": 75000, "33": 17000, "34": 1020, "35": 4980, "36a": 4980, "37": 4980, "38": 4980})
	// 2026 joint, both 65 or older, MAGI $171,500: 21,500 x 6% = 1,290;
	// 4,710 each; 9,420.
	res = mustCompute(t, Input{Year: 2026, FilingStatus: "mfj", Taxpayer: person("1958-03-01"), Spouse: personP("1960-12-31"), Retirement: []Retirement{pension(171500)}})
	expect(t, res, "f1040s1a", map[string]int64{"39": 21500, "40": 1290, "41": 4710, "42a": 4710, "42b": 4710, "43": 9420, "44": 9420})
	// 2026 joint, MAGI $260,000: reduction 6,600 is more than 6,000: none.
	res = mustCompute(t, Input{Year: 2026, FilingStatus: "mfj", Taxpayer: person("1958-03-01"), Spouse: personP("1958-04-01"), Retirement: []Retirement{pension(260000)}})
	if attached(res, "f1040s1a") {
		t.Error("Schedule 1-A attached with no deduction")
	}
	// Married filing separately: no tips or senior deduction.
	w = w2(Taxpayer, 50000)
	w.QualifiedTips = Dollars(8000)
	res = mustCompute(t, Input{Year: 2026, FilingStatus: "mfs", Taxpayer: person("1950-01-01"), W2s: []W2{w}})
	if attached(res, "f1040s1a") || !hasNote(res, "needs a joint return") {
		t.Error("married filing separately got the tips or senior deduction")
	}
}

// State and local tax limit (deductions research section 5.2; 2025
// Instructions for Schedule A worksheet, p. 7), worked by hand. Mortgage
// interest is added where needed so that itemizing wins.
func TestSALTLimit(t *testing.T) {
	cases := []struct {
		name            string
		year            int
		st              string
		agi, salt, mort int64
		want5e          int64
	}{
		// 40,000 - 0.30 x (550,000 - 500,000) = 25,000.
		{"2025 single", 2025, "single", 550000, 52000, 0, 25000},
		// married filing separately: half of (40,000 - 0.30 x 50,000) = 12,500.
		{"2025 mfs", 2025, "mfs", 300000, 30000, 10000, 12500},
		// 40,400 - 0.30 x 50,000 = 25,400.
		{"2026 mfj", 2026, "mfj", 555000, 48000, 20000, 25400},
		// half of (40,400 - 0.30 x 27,500 = 32,150) = 16,075.
		{"2026 mfs", 2026, "mfs", 280000, 26000, 5000, 16075},
		// the formula falls below the $10,000 floor.
		{"2026 single floor", 2026, "single", 620000, 60000, 20000, 10000},
		// 2027: 40,804 - 0.30 x (560,000 - 510,050 = 49,950) = 25,819.
		{"2027 single", 2027, "single", 560000, 45000, 0, 25819},
		// under the threshold: the full 2026 limit of 40,400.
		{"2026 under threshold", 2026, "single", 300000, 45000, 0, 40400},
	}
	for _, c := range cases {
		in := Input{Year: c.year, FilingStatus: c.st, Taxpayer: person("1975-01-01"), W2s: []W2{w2(Taxpayer, c.agi)},
			Itemized: ItemizedItems{StateLocalIncomeTax: Dollars(c.salt)}}
		if c.mort > 0 {
			in.Itemized.Mortgages = []Mortgage{{Lender: "Bank", Interest: Dollars(c.mort)}}
		}
		if c.st == "mfj" {
			in.Spouse = personP("1976-01-01")
		}
		res := mustCompute(t, in)
		expect(t, res, "f1040sa", map[string]int64{"5d": c.salt, "5e": c.want5e})
		if res.Summary.DeductionKind != "itemized" {
			t.Errorf("%s: not itemizing", c.name)
		}
	}
}

// Home mortgage interest limit (Pub. 936 Table 1) and mortgage insurance.
func TestMortgageInterest(t *testing.T) {
	// 2026 single, one 2021 loan averaging $900,000, interest $45,000: limit
	// 750,000; ratio 0.833; deductible 37,485.
	res := mustCompute(t, Input{Year: 2026, FilingStatus: "single", Taxpayer: person("1975-01-01"), W2s: []W2{w2(Taxpayer, 300000)},
		Itemized: ItemizedItems{Mortgages: []Mortgage{{Lender: "Bank", Interest: Dollars(45000), AverageBalance: Dollars(900000)}}}})
	expect(t, res, "f1040sa", map[string]int64{"ws.mortgage.11": 750000, "ws.mortgage.12": 900000, "ws.mortgage.14": 833, "8a": 37485, "8e": 37485, "10": 37485})
	// 2025 joint: a 2015 purchase loan averaging $600,000 and a 2023 home
	// equity line for an addition averaging $300,000; interest $40,500. Line 6
	// = 600,000; line 9 = 750,000; line 10 = 900,000; line 11 = 750,000;
	// ratio 0.833; 40,500 x 0.833 = 33,736.50, entered as 33,737.
	res = mustCompute(t, Input{Year: 2025, FilingStatus: "mfj", Taxpayer: person("1975-01-01"), Spouse: personP("1976-01-01"), W2s: []W2{w2(Taxpayer, 300000)},
		Itemized: ItemizedItems{Mortgages: []Mortgage{
			{Lender: "First", Interest: Dollars(27000), AverageBalance: Dollars(600000), Category: "pre2018"},
			{Lender: "Line", Interest: Dollars(13500), AverageBalance: Dollars(300000)},
		}}})
	expect(t, res, "f1040sa", map[string]int64{"ws.mortgage.11": 750000, "ws.mortgage.14": 833, "8a": 33737})

	// Mortgage insurance (2026): joint, AGI $103,400, premiums $2,400: excess
	// 3,400 rounds up to 4,000; 40% removed; 1,440.
	res = mustCompute(t, Input{Year: 2026, FilingStatus: "mfj", Taxpayer: person("1975-01-01"), Spouse: personP("1976-01-01"), W2s: []W2{w2(Taxpayer, 103400)},
		Itemized: ItemizedItems{StateLocalIncomeTax: Dollars(10000), Mortgages: []Mortgage{{Lender: "Bank", Interest: Dollars(30000), Insurance: Dollars(2400)}}}})
	expect(t, res, "f1040sa", map[string]int64{"8a": 30000, "8d": 1440, "8e": 31440, "ws.mip.4": 4000})
	// Separately, AGI $52,100, premiums $1,800: excess 2,100 rounds up to
	// 2,500 (steps of $500); 50% removed; 900.
	res = mustCompute(t, Input{Year: 2026, FilingStatus: "mfs", Taxpayer: person("1975-01-01"), W2s: []W2{w2(Taxpayer, 52100)},
		Itemized: ItemizedItems{Mortgages: []Mortgage{{Lender: "Bank", Interest: Dollars(20000), Insurance: Dollars(1800)}}}})
	expect(t, res, "f1040sa", map[string]int64{"8d": 900})
	// Edges: single, $1,500. AGI 109,000: 90% removed, 150 left; 109,001: none.
	for agi, want := range map[int64]int64{109000: 150, 109001: 0} {
		res = mustCompute(t, Input{Year: 2026, FilingStatus: "single", Taxpayer: person("1975-01-01"), W2s: []W2{w2(Taxpayer, agi)},
			Itemized: ItemizedItems{Mortgages: []Mortgage{{Lender: "Bank", Interest: Dollars(25000), Insurance: Dollars(1500)}}}})
		expect(t, res, "f1040sa", map[string]int64{"8d": want})
	}
	// 2025: not deductible.
	res = mustCompute(t, Input{Year: 2025, FilingStatus: "single", Taxpayer: person("1975-01-01"), W2s: []W2{w2(Taxpayer, 90000)},
		Itemized: ItemizedItems{Mortgages: []Mortgage{{Lender: "Bank", Interest: Dollars(25000), Insurance: Dollars(1500)}}}})
	expect(t, res, "f1040sa", map[string]int64{"8a": 25000, "8d": 0, "8e": 25000})
	if !hasNote(res, "not deductible for 2025") {
		t.Error("missing 2025 mortgage insurance note")
	}
}

// Gifts to charity: Pub. 526 (2025) example and the 2026 rules.
func TestCharity(t *testing.T) {
	// Pub. 526 (2025), p. 26: AGI $50,000; $2,000 cash to a church; land worth
	// $28,000 (basis $22,000) to the church; $5,000 cash to a private
	// nonoperating foundation. Worksheet 2: line 13 = 2,000; line 24 = 0
	// (25,000 - 30,000 is below zero; carryover 5,000); line 30 = smallest of
	// 28,000, 23,000 and 15,000 = 15,000 (carryover 13,000). Total $17,000.
	res := mustCompute(t, Input{Year: 2025, FilingStatus: "single", Taxpayer: person("1975-01-01"), W2s: []W2{w2(Taxpayer, 50000)},
		Itemized: ItemizedItems{Charity: CharityItems{Cash50: Dollars(2000), CapGain50: Dollars(28000), Cash30: Dollars(5000)}}})
	expect(t, res, "f1040sa", map[string]int64{"ws.charity.13": 2000, "ws.charity.24": 0, "ws.charity.30": 15000, "ws.charity.52": 17000,
		"11": 2000, "12": 15000, "14": 17000, "17": 17000, "ws.charity.next.thirty": 5000, "ws.charity.next.capgain30": 13000})

	// 2025, AGI $100,000, $70,000 cash to a church: 60% limit 60,000; 10,000
	// carries over.
	res = mustCompute(t, Input{Year: 2025, FilingStatus: "single", Taxpayer: person("1975-01-01"), W2s: []W2{w2(Taxpayer, 100000)},
		Itemized: ItemizedItems{Charity: CharityItems{Cash50: Dollars(70000)}}})
	expect(t, res, "f1040sa", map[string]int64{"11": 60000, "14": 60000, "ws.charity.next.cash60": 10000})

	// 2026 single, AGI $200,000, cash $6,000: floor 0.5% = 1,000; line 13 =
	// 5,000 (the $1,000 is lost: no gift went over its limit). SALT 15,000.
	res = mustCompute(t, Input{Year: 2026, FilingStatus: "single", Taxpayer: person("1975-01-01"), W2s: []W2{w2(Taxpayer, 200000)},
		Itemized: ItemizedItems{StateLocalIncomeTax: Dollars(15000), Charity: CharityItems{Cash50: Dollars(6000)}}})
	expect(t, res, "f1040sa", map[string]int64{"11": 6000, "ws.charity.floor": 1000, "13": 5000, "15": 5000, "18": 20000})
	// 2026, AGI $100,000, new cash $2,000 and a $10,000 cash carryover: line
	// 13 = 2,000 - 500 = 1,500; line 14 = 10,000 (within 60% of income); line
	// 15 = 11,500.
	res = mustCompute(t, Input{Year: 2026, FilingStatus: "single", Taxpayer: person("1975-01-01"), W2s: []W2{w2(Taxpayer, 100000)},
		Itemized: ItemizedItems{StateLocalIncomeTax: Dollars(8000), Charity: CharityItems{Cash50: Dollars(2000), CarryCash60: Dollars(10000)}}})
	expect(t, res, "f1040sa", map[string]int64{"13": 1500, "14": 10000, "15": 11500})

	// 2026 joint, not itemizing: $2,600 cash to a church and $500 to a
	// donor-advised fund; the fund gift does not count; line 12f = 2,000.
	res = mustCompute(t, Input{Year: 2026, FilingStatus: "mfj", Taxpayer: person("1975-01-01"), Spouse: personP("1976-01-01"), W2s: []W2{w2(Taxpayer, 120000)},
		Itemized: ItemizedItems{Charity: CharityItems{Cash50: Dollars(3100), NotForLine12f: Dollars(500)}}})
	expect(t, res, "f1040", map[string]int64{"12e": 32200, "12f": 2000, "14": 34200, "15": 85800})
	// Schedule A is not used here; it is returned as an unused form so the
	// screens can show the gifts went nowhere.
	if len(res.Unused) != 1 || res.Unused[0].ID != "f1040sa" || res.Unused[0].Lines["11"] != 3100 {
		t.Errorf("unused forms = %+v", res.Unused)
	}
	// 2025 has no line 12f.
	res = mustCompute(t, Input{Year: 2025, FilingStatus: "mfj", Taxpayer: person("1975-01-01"), Spouse: personP("1976-01-01"), W2s: []W2{w2(Taxpayer, 120000)},
		Itemized: ItemizedItems{Charity: CharityItems{Cash50: Dollars(3100)}}})
	expect(t, res, "f1040", map[string]int64{"12e": 31500, "12f": 0, "14": 31500})
}

// The 2026 overall limit on itemized deductions (IRC 68; deductions research
// section 5.6) with the law's 2/37 factor (the default, decision D2) and the
// 5.4% switch.
func TestOverallItemizedLimit(t *testing.T) {
	// Joint, AGI $1,000,000, itemized $100,000 (mortgage interest 90,000 and
	// SALT limited to the 10,000 floor at this income): income in the 37%
	// bracket 1,000,000 - 768,700 = 231,300; the limit applies to the smaller,
	// 100,000; 2/37 of it = 5,405.41, so 5,405; line 18 = 94,595.
	in := Input{Year: 2026, FilingStatus: "mfj", Taxpayer: person("1970-01-01"), Spouse: personP("1971-01-01"), W2s: []W2{w2(Taxpayer, 1000000)},
		Itemized: ItemizedItems{StateLocalIncomeTax: Dollars(30000), Mortgages: []Mortgage{{Lender: "Bank", Interest: Dollars(90000)}}}}
	res := mustCompute(t, in)
	expect(t, res, "f1040sa", map[string]int64{"5e": 10000, "ws.itemized.1": 100000, "ws.itemized.6": 231300, "ws.itemized.7": 100000, "ws.itemized.8": 5405, "18": 94595})
	expect(t, res, "f1040", map[string]int64{"12e": 94595})
	if f := res.Form("f1040sa"); !f.Checks["18.yes"] {
		t.Error("line 18 Yes box not checked")
	}
	if !hasNote(res, "With the 5.4% of the IRS worksheets the cut would be $5400") {
		t.Error("missing note comparing the two factors")
	}
	// The 5.4% switch: 5,400; line 18 = 94,600.
	in.ItemizedLimitWorksheetFactor = true
	res = mustCompute(t, in)
	expect(t, res, "f1040sa", map[string]int64{"ws.itemized.8": 5400, "18": 94600})
	// Single, AGI $660,000, itemized $50,000 (mortgage 40,000 and SALT 10,000):
	// excess 660,000 - 640,600 = 19,400; 2/37 = 1,048.65, so 1,049; line 18 =
	// 48,951.
	res = mustCompute(t, Input{Year: 2026, FilingStatus: "single", Taxpayer: person("1970-01-01"), W2s: []W2{w2(Taxpayer, 660000)},
		Itemized: ItemizedItems{StateLocalIncomeTax: Dollars(20000), Mortgages: []Mortgage{{Lender: "Bank", Interest: Dollars(40000)}}}})
	expect(t, res, "f1040sa", map[string]int64{"ws.itemized.6": 19400, "ws.itemized.8": 1049, "18": 48951})
	// 2025: no overall limit.
	res = mustCompute(t, Input{Year: 2025, FilingStatus: "single", Taxpayer: person("1970-01-01"), W2s: []W2{w2(Taxpayer, 900000)},
		Itemized: ItemizedItems{StateLocalIncomeTax: Dollars(20000), Mortgages: []Mortgage{{Lender: "Bank", Interest: Dollars(40000)}}}})
	expect(t, res, "f1040sa", map[string]int64{"5e": 10000, "17": 50000})
	expect(t, res, "f1040", map[string]int64{"12e": 50000})
}

// Gambling losses from 2026: 90% of losses, up to winnings.
func TestGamblingLosses(t *testing.T) {
	in := Input{Year: 2026, FilingStatus: "single", Taxpayer: person("1970-01-01"), W2s: []W2{w2(Taxpayer, 80000)},
		Income:   OtherIncome{Line8: []LineAmount{{Line: "8b", Amount: Dollars(10000)}}},
		Itemized: ItemizedItems{StateLocalIncomeTax: Dollars(10000), GamblingLosses: Dollars(10000)}}
	res := mustCompute(t, in)
	expect(t, res, "f1040s1", map[string]int64{"8b": 10000, "9": 10000, "10": 10000})
	expect(t, res, "f1040sa", map[string]int64{"17a": 9000, "17z": 9000, "18": 19000})
	in.Year = 2025
	res = mustCompute(t, in)
	expect(t, res, "f1040sa", map[string]int64{"16": 10000, "17": 20000})
}

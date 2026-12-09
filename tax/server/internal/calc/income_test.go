package calc

import (
	"testing"
)

// Publication 915 (2025), Examples 1-4 (pp. 6-10), and the same examples in
// the 2026 draft of Publication 915 (Worksheet 1). Pub. 915's worksheet has
// one extra line (exclusions, line 5), so its lines 6-19 are lines 5-18 of
// the worksheet in the Form 1040 instructions that SerieX keys use.
func TestSocialSecurityPub915(t *testing.T) {
	for _, year := range []int{2025, 2026} {
		// Example 1: single; fully taxable pension $18,600, wages $9,400,
		// taxable interest $990, net benefits $5,980. Line 3 = 28,990; line 5 =
		// 2,990 + 28,990 = 31,980; line 9 = 31,980 - 25,000 = 6,980; line 13 =
		// 6,980 x 50% = 3,490; line 14 = smaller of 2,990 or 3,490 = 2,990;
		// line 17 = 85% x 5,980 = 5,083; taxable benefits = 2,990.
		res := mustCompute(t, Input{
			Year: year, FilingStatus: "single", Taxpayer: person("1958-04-01"),
			W2s:            []W2{w2(Taxpayer, 9400)},
			Interest:       []Interest{{Payer: "Bank", Interest: Dollars(990)}},
			Retirement:     []Retirement{pension(18600)},
			SocialSecurity: []SocialSecurity{{Net: Dollars(5980)}},
		})
		expect(t, res, "f1040", map[string]int64{"6a": 5980, "6b": 2990, "ws.ssb.2": 2990, "ws.ssb.3": 28990, "ws.ssb.5": 31980,
			"ws.ssb.7": 31980, "ws.ssb.9": 6980, "ws.ssb.10": 9000, "ws.ssb.11": 0, "ws.ssb.13": 3490, "ws.ssb.14": 2990, "ws.ssb.17": 5083, "ws.ssb.18": 2990})

		// Example 2: joint; Casey's pension $15,500 and net benefits $5,600,
		// Pat's wages $14,000 and a deductible $1,000 IRA contribution (no
		// workplace plan), interest $250. Line 3 = 29,750; line 5 = 2,800 +
		// 29,750 = 32,550; line 6 = 1,000; line 7 = 31,550, not more than
		// $32,000, so nothing is taxable.
		res = mustCompute(t, Input{
			Year: year, FilingStatus: "mfj", Taxpayer: person("1955-01-01"), Spouse: personP("1960-06-01"),
			W2s:            []W2{w2(Spouse, 14000)},
			Interest:       []Interest{{Payer: "Savings", Interest: Dollars(250)}},
			Retirement:     []Retirement{pension(15500)},
			SocialSecurity: []SocialSecurity{{Net: Dollars(5600)}},
			Adjustments:    AdjustmentItems{IRA: []IRAContribution{{Owner: Spouse, Traditional: Dollars(1000)}}},
		})
		expect(t, res, "f1040", map[string]int64{"6a": 5600, "6b": 0, "ws.ssb.3": 29750, "ws.ssb.5": 32550, "ws.ssb.6": 1000, "ws.ssb.7": 31550, "11a": 28750})
		expect(t, res, "f1040s1", map[string]int64{"20": 1000})

		// Example 3: joint; tier 1 railroad benefits $10,000, pension $38,000,
		// interest $2,300 plus $200 of savings bond interest excluded on Form
		// 8815. The example puts Schedule B line 2 ($2,500) on worksheet line 3;
		// SerieX does not model Form 8815, so the interest is entered as $2,500.
		// Line 5 = 5,000 + 40,500 = 45,500; line 9 = 13,500; line 11 = 1,500;
		// line 12 = 12,000; line 13 = 6,000; line 14 = 5,000; line 15 = 85% x
		// 1,500 = 1,275; line 16 = 6,275; line 17 = 8,500; taxable = 6,275.
		res = mustCompute(t, Input{
			Year: year, FilingStatus: "mfj", Taxpayer: person("1957-01-01"), Spouse: personP("1958-01-01"),
			Interest:       []Interest{{Payer: "Bank", Interest: Dollars(2500)}},
			Retirement:     []Retirement{pension(38000)},
			SocialSecurity: []SocialSecurity{{Net: Dollars(10000)}},
		})
		expect(t, res, "f1040", map[string]int64{"6b": 6275, "ws.ssb.5": 45500, "ws.ssb.9": 13500, "ws.ssb.11": 1500, "ws.ssb.13": 6000, "ws.ssb.15": 1275, "ws.ssb.16": 6275, "ws.ssb.17": 8500})

		// Example 4: married filing separately, lived together; wages $8,000,
		// net benefits $4,000. Line 7 = 2,000 + 8,000 = 10,000; line 16 = 85% x
		// 10,000 = 8,500; line 17 = 85% x 4,000 = 3,400; taxable = 3,400.
		res = mustCompute(t, Input{
			Year: year, FilingStatus: "mfs", Taxpayer: person("1959-01-01"),
			W2s:            []W2{w2(Taxpayer, 8000)},
			SocialSecurity: []SocialSecurity{{Net: Dollars(4000)}},
		})
		expect(t, res, "f1040", map[string]int64{"6b": 3400, "ws.ssb.7": 10000, "ws.ssb.16": 8500, "ws.ssb.17": 3400})
	}
}

// More social security cases, worked by hand from the worksheet.
func TestSocialSecurityMore(t *testing.T) {
	// 2025 single: benefits 24,000; pension 30,000; interest 3,000;
	// tax-exempt interest 1,000. Line 5 = 12,000 + 33,000 + 1,000 = 46,000;
	// line 9 = 21,000; line 11 = 12,000; line 12 = 9,000; line 13 = 4,500;
	// line 14 = 4,500; line 15 = 10,200; line 16 = 14,700; line 17 = 20,400;
	// taxable = 14,700.
	res := mustCompute(t, Input{
		Year: 2025, FilingStatus: "single", Taxpayer: person("1955-01-01"),
		Interest:       []Interest{{Payer: "Bank", Interest: Dollars(3000), TaxExempt: Dollars(1000)}},
		Retirement:     []Retirement{pension(30000)},
		SocialSecurity: []SocialSecurity{{Net: Dollars(24000)}},
	})
	expect(t, res, "f1040", map[string]int64{"2a": 1000, "6b": 14700, "ws.ssb.5": 46000, "ws.ssb.16": 14700, "ws.ssb.17": 20400})

	// 2026 joint: benefits 40,000; wages 20,000; IRA distributions 50,000;
	// interest 2,000. Line 5 = 20,000 + 72,000 = 92,000; line 9 = 60,000;
	// line 11 = 48,000; line 14 = smaller of 20,000 or 6,000 = 6,000; line 15
	// = 40,800; line 16 = 46,800; line 17 = 34,000; taxable = 34,000 (the 85%
	// cap).
	res = mustCompute(t, Input{
		Year: 2026, FilingStatus: "mfj", Taxpayer: person("1958-01-01"), Spouse: personP("1959-01-01"),
		W2s:            []W2{w2(Spouse, 20000)},
		Interest:       []Interest{{Payer: "Bank", Interest: Dollars(2000)}},
		Retirement:     []Retirement{{Payer: "IRA custodian", Gross: Dollars(50000), Taxable: Dollars(50000), Codes: "7", IRA: true}},
		SocialSecurity: []SocialSecurity{{Net: Dollars(40000)}},
	})
	expect(t, res, "f1040", map[string]int64{"4b": 50000, "6b": 34000, "ws.ssb.5": 92000, "ws.ssb.16": 46800, "ws.ssb.17": 34000})

	// Repaid more than received: nothing is taxable and line 6a is 0.
	res = mustCompute(t, Input{
		Year: 2025, FilingStatus: "single", Taxpayer: person("1950-01-01"),
		Retirement:     []Retirement{pension(40000)},
		SocialSecurity: []SocialSecurity{{Paid: Dollars(1000), Repaid: Dollars(4000), Net: Dollars(-3000)}},
	})
	expect(t, res, "f1040", map[string]int64{"6a": 0, "6b": 0})
	if !hasNote(res, "Benefits repaid were more than benefits received") {
		t.Error("missing note on repaid benefits")
	}
}

// Publication 590-A (2025), Appendix B comprehensive example (pp. 57-58): a
// joint return, age 65, wages, benefits of $12,000, an $8,000 IRA
// contribution and a 401(k) at work. The worksheets use wages of $118,000
// (the example's text says $115,000 but every worksheet line uses 118,000;
// the worksheets are followed here). Worksheet 1 line 17: taxable benefits
// for the IRA limit = 10,200; line 19 MAGI = 128,200. Worksheet 2: line 3 =
// 146,000 - 128,200 = 17,800; line 4 = 17,800 x 40% = 7,120 (age 50 or
// older); deduction = 7,120. Worksheet 3: line 3 = 128,200 - 7,120 =
// 121,080... taxable benefits stay 10,200 (the 85% cap).
func TestIRADeductionWithSocialSecurity(t *testing.T) {
	res := mustCompute(t, Input{
		Year: 2025, FilingStatus: "mfj", Taxpayer: person("1960-03-01"), Spouse: personP("1962-05-01"),
		W2s:            []W2{{Owner: Taxpayer, Employer: "Employer", Wages: Dollars(118000), RetirementPlan: true}},
		SocialSecurity: []SocialSecurity{{Net: Dollars(12000)}},
		Adjustments:    AdjustmentItems{IRA: []IRAContribution{{Owner: Taxpayer, Traditional: Dollars(8000)}}},
	})
	expect(t, res, "f1040", map[string]int64{"ws.ira.ssb": 10200, "ws.ira.5": 128200, "ws.ira.you.6": 17800, "ws.ira.you.7": 7120, "ws.ira.you.12": 7120,
		"6b": 10200, "9": 128200, "10": 7120, "11a": 121080})
	expect(t, res, "f1040s1", map[string]int64{"20": 7120})
}

// Publication 590-A (2025), Worksheet 1-2 examples (pp. 17-20).
func TestIRADeductionPub590A(t *testing.T) {
	// Example 2: joint, both 39. You earn $45,500 and are covered by a plan;
	// your spouse has no pay and no plan. Each puts $7,000 in a traditional
	// IRA. MAGI $238,500 ($2,000 of interest and dividends and a large capital
	// gain). Your IRA: covered, MAGI over $146,000, nothing deductible. Spouse:
	// not covered but you are, range $236,000-$246,000: line 3 = 7,500; line
	// 4 = 7,500 x 70% = 5,250; line 5 = 45,500 - 7,000 = 38,500; deduction =
	// 5,250.
	res := mustCompute(t, Input{
		Year: 2025, FilingStatus: "mfj", Taxpayer: person("1986-01-01"), Spouse: personP("1986-02-01"),
		W2s:      []W2{{Owner: Taxpayer, Employer: "Employer", Wages: Dollars(45500), RetirementPlan: true}},
		Interest: []Interest{{Payer: "Bank", Interest: Dollars(2000)}},
		Sales:    []Sale{{Description: "Stock", Acquired: "01/02/2015", Sold: "05/01/2025", Proceeds: Dollars(291000), Basis: Dollars(100000), LongTerm: true, Form1099: "B", BasisReported: true}},
		Adjustments: AdjustmentItems{IRA: []IRAContribution{
			{Owner: Taxpayer, Traditional: Dollars(7000)},
			{Owner: Spouse, Traditional: Dollars(7000)},
		}},
	})
	expect(t, res, "f1040", map[string]int64{"ws.ira.5": 238500, "ws.ira.you.12": 0, "ws.ira.spouse.2": 246000, "ws.ira.spouse.6": 7500, "ws.ira.spouse.10": 38500, "ws.ira.spouse.12": 5250})
	expect(t, res, "f1040s1", map[string]int64{"20": 5250})

	// Example 1: joint, both 39; you are covered, your spouse is not. Wages
	// $66,000 and $51,500, MAGI $126,500 with $9,000 of interest and
	// dividends. Your IRA: line 3 = 146,000 - 126,500 = 19,500; line 4 =
	// 19,500 x 35% = 6,825, which is not a multiple of $10, so it rises to
	// 6,830 (the publication prints 6,825 without the rounding its own line 4
	// requires; IRC 219(g)(2)(C) gives 7,000 - 170 = 6,830). Spouse: not
	// covered, MAGI below $236,000, full $7,000.
	res = mustCompute(t, Input{
		Year: 2025, FilingStatus: "mfj", Taxpayer: person("1986-01-01"), Spouse: personP("1986-02-01"),
		W2s: []W2{
			{Owner: Taxpayer, Employer: "A", Wages: Dollars(66000), RetirementPlan: true},
			{Owner: Spouse, Employer: "B", Wages: Dollars(51500)},
		},
		Interest:    []Interest{{Payer: "Bank", Interest: Dollars(9000)}},
		Adjustments: AdjustmentItems{IRA: []IRAContribution{{Owner: Taxpayer, Traditional: Dollars(7000)}, {Owner: Spouse, Traditional: Dollars(7000)}}},
	})
	expect(t, res, "f1040", map[string]int64{"ws.ira.5": 126500, "ws.ira.you.6": 19500, "ws.ira.you.12": 6830, "ws.ira.spouse.12": 7000})
	expect(t, res, "f1040s1", map[string]int64{"20": 13830})

	// 2026 single, covered, under 50, MAGI $85,000 (rebuilt 2026 worksheet:
	// range $81,000-$91,000, multiplier 7,500/10,000 = 75%): line 6 = 6,000;
	// line 7 = 4,500.
	res = mustCompute(t, Input{
		Year: 2026, FilingStatus: "single", Taxpayer: person("1990-01-01"),
		W2s:         []W2{{Owner: Taxpayer, Employer: "A", Wages: Dollars(85000), RetirementPlan: true}},
		Adjustments: AdjustmentItems{IRA: []IRAContribution{{Owner: Taxpayer, Traditional: Dollars(7500)}}},
	})
	expect(t, res, "f1040s1", map[string]int64{"20": 4500})

	// 2025 single, covered, MAGI $88,990: 10 x 70% = 7, raised to 10, then the
	// $200 minimum applies.
	res = mustCompute(t, Input{
		Year: 2025, FilingStatus: "single", Taxpayer: person("1990-01-01"),
		W2s:         []W2{{Owner: Taxpayer, Employer: "A", Wages: Dollars(88990), RetirementPlan: true}},
		Adjustments: AdjustmentItems{IRA: []IRAContribution{{Owner: Taxpayer, Traditional: Dollars(7000)}}},
	})
	expect(t, res, "f1040s1", map[string]int64{"20": 200})
}

// Student Loan Interest Deduction Worksheet (2025 Instructions for Form 1040,
// p. 99), worked by hand.
func TestStudentLoanInterest(t *testing.T) {
	// 2025 single, interest $2,500, MAGI $92,500: 7,500 / 15,000 = 0.500;
	// reduction 1,250; deduction 1,250.
	res := mustCompute(t, Input{Year: 2025, FilingStatus: "single", Taxpayer: person("1995-01-01"),
		W2s: []W2{w2(Taxpayer, 92500)}, Adjustments: AdjustmentItems{StudentLoanInterest: Dollars(2500)}})
	expect(t, res, "f1040", map[string]int64{"ws.sli.4": 92500, "ws.sli.7": 500, "ws.sli.8": 1250, "ws.sli.9": 1250})
	expect(t, res, "f1040s1", map[string]int64{"21": 1250})
	// 2025 joint, interest $2,500, MAGI $181,000: 11,000 / 30,000 = 0.3667,
	// rounded to 0.367; 2,500 x 0.367 = 917.50, entered as 918; deduction 1,582.
	res = mustCompute(t, Input{Year: 2025, FilingStatus: "mfj", Taxpayer: person("1990-01-01"), Spouse: personP("1990-01-01"),
		W2s: []W2{w2(Taxpayer, 100000), w2(Spouse, 81000)}, Adjustments: AdjustmentItems{StudentLoanInterest: Dollars(2500)}})
	expect(t, res, "f1040", map[string]int64{"ws.sli.7": 367, "ws.sli.8": 918, "ws.sli.9": 1582})
	// 2026 joint, interest $1,800, MAGI $190,000 (2026 range starts at
	// $175,000): 15,000 / 30,000 = 0.500; deduction 900.
	res = mustCompute(t, Input{Year: 2026, FilingStatus: "mfj", Taxpayer: person("1990-01-01"), Spouse: personP("1990-01-01"),
		W2s: []W2{w2(Taxpayer, 190000)}, Adjustments: AdjustmentItems{StudentLoanInterest: Dollars(1800)}})
	expect(t, res, "f1040s1", map[string]int64{"21": 900})
	// Married filing separately: not allowed.
	res = mustCompute(t, Input{Year: 2026, FilingStatus: "mfs", Taxpayer: person("1990-01-01"),
		W2s: []W2{w2(Taxpayer, 50000)}, Adjustments: AdjustmentItems{StudentLoanInterest: Dollars(1800)}})
	expect(t, res, "f1040s1", map[string]int64{"21": 0})
}

// Retirement income lines 4a-5b (2025 Instructions for Form 1040, lines 4a
// and 4b, Exceptions 1 and 3; lines 5a and 5b).
func TestRetirementIncomeLines(t *testing.T) {
	res := mustCompute(t, Input{
		Year: 2026, FilingStatus: "single", Taxpayer: person("1950-01-01"),
		Retirement: []Retirement{
			// IRA $30,000 of which $10,000 went straight to charity (QCD).
			{Payer: "IRA", Gross: Dollars(30000), Taxable: Dollars(30000), Codes: "7", IRA: true, QCD: Dollars(10000)},
			// A pension fully taxable: only line 5b is used.
			pension(12000),
			// A 401(k) rolled over directly (code G): not taxable.
			{Payer: "401k", Gross: Dollars(50000), Taxable: Dollars(0), Codes: "G"},
		},
	})
	// 4a = 30,000 (shown because of the QCD); 4b = 20,000; 5a = 62,000; 5b = 12,000.
	expect(t, res, "f1040", map[string]int64{"4a": 30000, "4b": 20000, "5a": 62000, "5b": 12000})
	f := res.Form("f1040")
	if !f.Checks["4c.qcd"] || !f.Checks["5c.rollover"] {
		t.Errorf("checks = %v", f.Checks)
	}

	// Early IRA distribution with code 1 and no exception: 10% additional tax
	// straight on Schedule 2 (2025 line 8; 2026 line 5) with the box checked.
	for _, year := range []int{2025, 2026} {
		res = mustCompute(t, Input{
			Year: year, FilingStatus: "single", Taxpayer: person("1980-01-01"),
			W2s:        []W2{w2(Taxpayer, 60000)},
			Retirement: []Retirement{{Payer: "IRA", Gross: Dollars(12000), Taxable: Dollars(12000), Codes: "1", IRA: true}},
		})
		key := map[int]string{2025: "8", 2026: "5"}[year]
		expect(t, res, "f1040s2", map[string]int64{key: 1200, "21": 1200})
		if !res.Form("f1040s2").Checks[key+".no_5329"] {
			t.Errorf("%d: Form 5329 box not checked", year)
		}
	}
}

// Schedule B is needed above $1,500 of interest or dividends; rows list each
// payer and the totals go to Form 1040 lines 2b and 3b.
func TestScheduleB(t *testing.T) {
	small := mustCompute(t, Input{Year: 2025, FilingStatus: "single", Taxpayer: person("1980-01-01"),
		Interest: []Interest{{Payer: "Bank", Interest: Dollars(1500)}}})
	if attached(small, "f1040sb") {
		t.Error("Schedule B attached for $1,500 of interest")
	}
	res := mustCompute(t, Input{Year: 2026, FilingStatus: "mfj", Taxpayer: person("1980-01-01"), Spouse: personP("1981-01-01"),
		Interest: []Interest{
			{Payer: "Bank A", Interest: Cents(120040), Treasury: Cents(30010)},
			{Payer: "Bank B", Owner: Spouse, Interest: Dollars(800), BondPremium: Dollars(50)},
		},
		Dividends: []Dividends{{Payer: "Fund", Ordinary: Dollars(900), Qualified: Dollars(700)}},
	})
	// Bank A: 1,200.40 + 300.10 = 1,500.50, row 1,501; Bank B 800; ABP
	// adjustment (50); line 2 = 1,501 + 800 - 50 = 2,251 = line 4 = 1040 line 2b.
	expect(t, res, "f1040sb", map[string]int64{"1.row1.amount": 1501, "1.row2.amount": 800, "1.row3.amount": -50, "2": 2251, "4": 2251, "5.row1.amount": 900, "6": 900})
	expect(t, res, "f1040", map[string]int64{"2b": 2251, "3a": 700, "3b": 900})
}

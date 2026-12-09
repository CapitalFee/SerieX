package calc

import (
	"strings"
	"testing"
)

// Schedule 1 line 17, the self-employed health insurance deduction: the
// Form 1040 worksheet for one business (2025 Instructions for Form 1040, p.
// 94) and Form 7206 for more than one.
func TestSelfEmployedHealthInsurance(t *testing.T) {
	selfEmploymentOnly(t)
	one := func(year int, profit, premiums, sep int64) *Result {
		b := seShop(Taxpayer, "Studio", profit, BusinessExpenses{})
		b.HealthInsurance = Dollars(premiums)
		se := SelfEmploymentItems{Businesses: []Business{b}}
		if sep != 0 {
			se.Retirement = []SERetirementContribution{{Owner: Taxpayer, Plan: "sep", Amount: Dollars(sep)}}
		}
		return mustCompute(t, Input{Year: year, FilingStatus: "single", Taxpayer: person("1980-01-01"), SelfEmployment: se})
	}
	// Research example (2025): net profit 60,000, SEP 5,000, premiums
	// 14,400 for 12 months. Schedule SE line 13 = 4,239 (see the SE tests);
	// worksheet line 2 = 60,000 - 4,239 - 5,000 = 50,761; the deduction is
	// all 14,400.
	res := one(2025, 60000, 14400, 5000)
	expect(t, res, "f1040s1", map[string]int64{"15": 4239, "16": 5000, "17": 14400, "ws.sehi.1.1": 14400, "ws.sehi.1.2": 50761, "ws.sehi.1.3": 14400})
	// The same when the spouse could join a subsidized employer plan from
	// October 1: only January to September count, 10,800.
	expect(t, one(2025, 60000, 10800, 5000), "f1040s1", map[string]int64{"17": 10800})

	// Limited by the business's earned income (2025): profit 10,000;
	// Schedule SE line 4a = 9,235, line 10 = 1,145.14 (1,145), line 11 =
	// 267.815 (268), line 12 = 1,413, line 13 = 706.50 (707); line 2 =
	// 9,293, so 9,293 of the 12,000 premiums.
	res = one(2025, 10000, 12000, 0)
	expect(t, res, "f1040s1", map[string]int64{"15": 707, "17": 9293, "ws.sehi.1.2": 9293})
	if !seNote(res, NoteLimit, "$9,293 of $12,000", "$2,707 can count as a medical expense") {
		t.Errorf("missing the limit note: %v", res.Notes)
	}
	// Qualified business income is then 10,000 - 707 - 9,293 = 0: Form 8995
	// has nothing on it, so it is figured but not attached.
	if res.Form("f8995") != nil || !seNote(res, NoteLimit, "Form 8995 is not needed") {
		t.Errorf("Form 8995 should not be attached: %v", res.Notes)
	}
	seLines(t, "Form 8995 (unused)", seUnused(res, "f8995", ""), map[string]int64{"1i.c": 0, "2": 0, "4": 0, "15": 0})

	// Form 7206 (2026): two businesses, Design (profit 50,000, premiums
	// 8,000) and Repairs (profit 30,000); SEP 6,000. Schedule SE: line 2 =
	// 80,000, line 4a = 73,880, line 10 = 9,161.12 (9,161), line 11 =
	// 2,142.52 (2,143), line 12 = 11,304, line 13 = 5,652. The SEP is under
	// its 14,870 limit (74,348 x 20%) and is shared by profit: 3,750 to
	// Design. Form 7206 for Design: line 4 = 50,000; line 5 = 80,000; line 6
	// = 0.625; line 7 = 5,652 x 50,000 / 80,000 = 3,532.50, so 3,533; line 8
	// = 46,467; line 9 = 3,750; line 10 = 42,717; line 13 = 42,717; line 14
	// = 8,000.
	a := seShop(Taxpayer, "Design", 50000, BusinessExpenses{})
	a.HealthInsurance = Dollars(8000)
	b := seShop(Taxpayer, "Repairs", 30000, BusinessExpenses{})
	res = mustCompute(t, Input{Year: 2026, FilingStatus: "single", Taxpayer: person("1980-01-01"),
		SelfEmployment: SelfEmploymentItems{Businesses: []Business{a, b}, Retirement: []SERetirementContribution{{Owner: Taxpayer, Plan: "sep", Amount: Dollars(6000)}}}})
	expect(t, res, "f1040s1", map[string]int64{"15": 5652, "16": 6000, "17": 8000,
		"ws.f7206.1.1": 8000, "ws.f7206.1.3": 8000, "ws.f7206.1.4": 50000, "ws.f7206.1.5": 80000, "ws.f7206.1.6": 625, "ws.f7206.1.7": 3533,
		"ws.f7206.1.8": 46467, "ws.f7206.1.9": 3750, "ws.f7206.1.10": 42717, "ws.f7206.1.13": 42717, "ws.f7206.1.14": 8000})
	if !seNote(res, NoteUnsupported, "Form 7206 is needed") {
		t.Error("missing the Form 7206 note")
	}
	// Qualified business income: Design 50,000 - 3,533 (its share of line
	// 15) - 8,000 - 3,750 = 34,717; Repairs 30,000 - 2,119 - 2,250 = 25,631;
	// together 60,348, which here equals AGI (80,000 - 5,652 - 6,000 -
	// 8,000). Taxable income before the deduction 60,348 - 16,100 = 44,248:
	// line 5 = 12,069.60 (12,070), line 14 = 8,849.60 (8,850), so 8,850.
	expect(t, res, "f8995", map[string]int64{"1i.c": 34717, "1ii.c": 25631, "2": 60348, "5": 12070, "11": 44248, "14": 8850, "17": 8850})
	expect(t, res, "f1040", map[string]int64{"11a": 60348, "13b": 8850})

	// No deduction against statutory employee pay or for a business with a
	// loss.
	st := seStatutory(Taxpayer, "Lifeline", 40000)
	st.HealthInsurance = Dollars(5000)
	loss := seShop(Taxpayer, "Pottery", 1000, BusinessExpenses{Supplies: Dollars(4000)})
	loss.HealthInsurance = Dollars(3000)
	res = mustCompute(t, Input{Year: 2026, FilingStatus: "single", Taxpayer: person("1980-01-01"), SelfEmployment: SelfEmploymentItems{Businesses: []Business{st, loss}}})
	expect(t, res, "f1040s1", map[string]int64{"17": 0})
	if !seNote(res, NoteLimit, "statutory employee pay (Lifeline)") || !seNote(res, NoteLimit, "Pottery had no net profit") {
		t.Errorf("notes %v", res.Notes)
	}
}

// Qualified tips of a business on Forms 1099 go to Schedule 1-A Part II
// with the business's net profit less its allocable deductions, and the
// tips deducted come out of qualified business income (IRC 199A(c)(4)(D)).
func TestBusinessTips(t *testing.T) {
	selfEmploymentOnly(t)
	salon := func() Business {
		b := seShop(Taxpayer, "Hair studio", 40000, BusinessExpenses{Supplies: Dollars(4000)})
		b.EIN = "11-2223333"
		b.Tips = []PayerTip{{PayerTIN: "12-3456789", Amount: Dollars(6000)}}
		return b
	}
	// 2026: profit 36,000; Schedule SE line 4a = 33,246, line 10 =
	// 4,122.504 (4,123), line 11 = 964.134 (964), line 12 = 5,087, line 13 =
	// 2,543.50 (2,544). Schedule 1-A row 6a: net profit 36,000, other
	// deductions 2,544, net income 33,456; tips 6,000, all counted; lines 7,
	// 8 and 9 = 6,000; income 33,456 is under $150,000: deduction 6,000
	// (line 15), Form 1040 line 13a. Qualified business income = 36,000 -
	// 2,544 - 6,000 = 27,456; taxable income before it = 33,456 - 16,100 -
	// 6,000 = 11,356: line 5 = 5,491.20 (5,491), line 14 = 2,271.20 (2,271),
	// so 2,271. Taxable income = 11,356 - 2,271 = 9,085.
	in := Input{Year: 2026, FilingStatus: "single", Taxpayer: person("1990-01-01"), SelfEmployment: SelfEmploymentItems{Businesses: []Business{salon()}}}
	res := mustCompute(t, in)
	expect(t, res, "f1040s1a", map[string]int64{"6a.iii": 36000, "6a.iv": 2544, "6a.v": 33456, "6a.vii": 6000, "6a.xii": 6000, "6a.xiii": 6000, "7": 6000, "8": 6000, "9": 6000, "15": 6000})
	seText(t, "Schedule 1-A", res.Form("f1040s1a"), map[string]string{"6a.i": "Hair studio", "6a.ii": "11-2223333", "6a.vi": "12-3456789"})
	expect(t, res, "f8995", map[string]int64{"1i.c": 27456, "5": 5491, "11": 11356, "14": 2271, "17": 2271})
	expect(t, res, "f1040", map[string]int64{"11a": 33456, "13a": 6000, "13b": 2271, "15": 9085})
	if in.Schedule1A.BusinessTips != nil {
		t.Error("the caller's input was changed")
	}

	// With employee tips too, the $25,000 limit applies and the tips
	// deducted are shared: W-2 wages 50,000 with 22,000 of qualified tips
	// (code TP); the business adds 6,000: 28,000, limited to 25,000; income
	// 83,456 is under $150,000, so 25,000. The business's part: 25,000 x
	// 6,000 / 28,000 = 5,357.14, so 5,357. Schedule SE is the same (line 9 =
	// 184,500 - 50,000 = 134,500 is over line 6). Qualified business income
	// = 36,000 - 2,544 - 5,357 = 28,099; taxable income before it = 83,456
	// - 16,100 - 25,000 = 42,356: line 5 = 5,619.80 (5,620), line 14 =
	// 8,471.20 (8,471), so 5,620.
	in.W2s = []W2{{Owner: Taxpayer, Employer: "Grand Hotel", Wages: Dollars(50000), SSWages: Dollars(50000), QualifiedTips: Dollars(22000)}}
	res = mustCompute(t, in)
	expect(t, res, "f1040s1a", map[string]int64{"5": 22000, "7": 6000, "8": 28000, "9": 25000, "15": 25000})
	expect(t, res, "f8995", map[string]int64{"1i.c": 28099, "5": 5620, "11": 42356, "17": 5620})

	// Married filing separately: no tips deduction, so nothing comes out of
	// qualified business income (36,000 - 2,544 = 33,456).
	in.FilingStatus, in.W2s = "mfs", nil
	res = mustCompute(t, in)
	expect(t, res, "f8995", map[string]int64{"1i.c": 33456})
}

// Church employee income is wages, not a business: the part of the
// deductible half of self-employment tax figured on it (Schedule SE line 5b)
// comes off no business's qualified business income. Only line 13 times line
// 4c over line 6 is shared among the businesses (Treas. Reg.
// 1.199A-3(b)(1)(vi)).
func TestSelfEmployedChurchIncomeQBI(t *testing.T) {
	selfEmploymentOnly(t)
	church := W2{Owner: Taxpayer, Employer: "Grace Church", Wages: Dollars(18000)}

	// 2025 joint: church employee income 18,000 and a business with 10,000
	// of profit; the spouse's wages 60,000. Schedule SE: line 4a = 4c =
	// 9,235; line 5b = 16,623; line 6 = 25,858; line 10 = 3,206.392, so
	// 3,206; line 11 = 749.882, so 750; line 12 = 3,956; line 13 = 1,978.
	// The business's part: 1,978 x 9,235 / 25,858 = 706.43, so 706.
	// Qualified business income = 10,000 - 706 = 9,294. Adjusted gross
	// income = 60,000 + 18,000 + 10,000 - 1,978 = 86,022; taxable income
	// before the deduction = 86,022 - 31,500 = 54,522. Line 5 = 1,858.80, so
	// 1,859; line 14 = 10,904.40, so 10,904; the deduction is 1,859 and
	// taxable income 52,663.
	res := mustCompute(t, Input{Year: 2025, FilingStatus: "mfj", Taxpayer: person("1980-01-01"), Spouse: personP("1982-01-01"),
		W2s: []W2{church, w2(Spouse, 60000)},
		SelfEmployment: SelfEmploymentItems{Businesses: []Business{seShop(Taxpayer, "Bookkeeping", 10000, BusinessExpenses{})},
			ChurchEmployeeIncome: []PersonAmount{{Owner: Taxpayer, Amount: Dollars(18000)}}}})
	seLines(t, "church and a business", seForm(res, "f1040sse", "taxpayer", 0), map[string]int64{"4a": 9235, "4c": 9235, "5a": 18000, "5b": 16623, "6": 25858, "10": 3206, "11": 750, "12": 3956, "13": 1978})
	expect(t, res, "f1040s1", map[string]int64{"3": 10000, "15": 1978})
	expect(t, res, "f8995", map[string]int64{"1i.c": 9294, "2": 9294, "5": 1859, "11": 54522, "14": 10904, "15": 1859})
	expect(t, res, "f1040", map[string]int64{"11a": 86022, "13a": 1859, "15": 52663})
	f := res.Form("f8995")
	seCheckInputs(t, "church and a business", res, f, "1i.c", true, false)
	if ins := f.Explain["1i.c"].Inputs; len(ins) != 2 || ins[1].Cents != -70600 || ins[1].Line != "f1040sse@taxpayer:13" || !strings.Contains(ins[1].Label, "not the part on church employee income") {
		t.Errorf("church and a business: line 1i(c) inputs %+v", ins)
	}

	// 2025 joint: the taxpayer has church employee income 18,000 and a
	// business with 300 of profit; the spouse's catering business lost
	// 2,000. Schedule SE of the taxpayer: line 4a = 277.05, so 277, under
	// $400 with church employee income, so line 4c = 0; line 5b = line 6 =
	// 16,623; line 10 = 2,061.252, so 2,061; line 11 = 482.067, so 482; line
	// 12 = 2,543; line 13 = 1,271.50, so 1,272. None of line 13 belongs to
	// the business (line 4c is 0): its qualified business income is all
	// 300. With the catering loss the total is -1,700, which carries to
	// 2026 (line 16).
	catering := seShop(Spouse, "Catering", 1000, BusinessExpenses{Supplies: Dollars(3000)})
	res = mustCompute(t, Input{Year: 2025, FilingStatus: "mfj", Taxpayer: person("1980-01-01"), Spouse: personP("1982-01-01"),
		W2s: []W2{church},
		SelfEmployment: SelfEmploymentItems{Businesses: []Business{seShop(Taxpayer, "Tutoring", 300, BusinessExpenses{}), catering},
			ChurchEmployeeIncome: []PersonAmount{{Owner: Taxpayer, Amount: Dollars(18000)}}}})
	seLines(t, "church and a small business", seForm(res, "f1040sse", "taxpayer", 0), map[string]int64{"4a": 277, "4c": 0, "5b": 16623, "6": 16623, "12": 2543, "13": 1272})
	expect(t, res, "f8995", map[string]int64{"1i.c": 300, "1ii.c": -2000, "2": -1700, "4": 0, "15": 0, "16": -1700})
	if !seNote(res, NoteLimit, "loss of $1,700 carries to 2026") {
		t.Errorf("missing the carryforward note: %v", res.Notes)
	}
	f = res.Form("f8995")
	seCheckInputs(t, "church and a small business", res, f, "1i.c", true, false)
	if len(f.Explain["1i.c"].Inputs) != 1 {
		t.Errorf("church and a small business: nothing should come off line 1i(c): %+v", f.Explain["1i.c"].Inputs)
	}
}

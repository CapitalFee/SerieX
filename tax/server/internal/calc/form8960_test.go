package calc

import (
	"strings"
	"testing"
)

// Form 8960, the othertaxes research examples (section 3.5) and the "Terry"
// example of the 2026 draft instructions, recomputed by hand.
func TestForm8960(t *testing.T) {
	// NIIT 1, 2025 single, standard deduction. Wages 180,000; interest
	// 10,000; dividends 15,000; long-term gain 40,000; AGI 245,000. Line 8 =
	// 65,000; no deductions; 15 = 45,000; 16 = 45,000; tax 1,710 (2025
	// Schedule 2 line 12).
	res := mustCompute(t, Input{Year: 2025, FilingStatus: "single", Taxpayer: person("1980-01-01"), W2s: []W2{w2(Taxpayer, 180000)},
		Interest:  []Interest{{Payer: "Bank", Interest: Dollars(10000)}},
		Dividends: []Dividends{{Payer: "Fund", Ordinary: Dollars(15000), Qualified: Dollars(15000)}},
		Sales:     []Sale{{Description: "Shares", Acquired: "01/02/2020", Sold: "03/03/2025", Proceeds: Dollars(140000), Basis: Dollars(100000), LongTerm: true, Form1099: "B", BasisReported: true}}})
	expect(t, res, "f8960", map[string]int64{"1": 10000, "2": 15000, "5a": 40000, "5d": 40000, "8": 65000, "11": 0, "12": 65000, "13": 245000, "14": 200000, "15": 45000, "16": 45000, "17": 1710})
	expect(t, res, "f1040s2", map[string]int64{"12": 1710})

	// NIIT 2 (a variant), 2026 joint, itemizing. Wages 500,000; interest
	// 20,000; dividends 30,000; long-term gain 150,000; AGI 700,000.
	// Schedule A: state income tax 35,000 limited to the 10,000 floor
	// (income far over $505,000); investment interest 10,000; mortgage
	// 30,000; cash gifts 23,500 less the 0.5% floor (3,500) = 20,000; total
	// 70,000; 630,000 + 70,000 is under 768,700: no 2026 cut. Line 8 =
	// 200,000; 9a = 10,000; 9b = 10,000 (all income tax) x 0.286 (200,000 /
	// 700,000, rounded) = 2,860; 11 = 12,860; 12 = 187,140; 15 = 450,000;
	// 16 = 187,140; tax 7,111.32 (7,111; 2026 Schedule 2 line 6).
	res = mustCompute(t, Input{Year: 2026, FilingStatus: "mfj", Taxpayer: person("1975-01-01"), Spouse: personP("1976-01-01"),
		W2s:       []W2{w2(Taxpayer, 500000)},
		Interest:  []Interest{{Payer: "Bank", Interest: Dollars(20000)}},
		Dividends: []Dividends{{Payer: "Fund", Ordinary: Dollars(30000), Qualified: Dollars(30000)}},
		Sales:     []Sale{{Description: "Shares", Acquired: "01/02/2020", Sold: "03/03/2026", Proceeds: Dollars(250000), Basis: Dollars(100000), LongTerm: true, Form1099: "B", BasisReported: true}},
		Itemized: ItemizedItems{StateLocalIncomeTax: Dollars(35000), InvestmentInterest: Dollars(10000),
			Mortgages: []Mortgage{{Lender: "Bank", Interest: Dollars(30000), AverageBalance: Dollars(700000)}}, Charity: CharityItems{Cash50: Dollars(23500)}}})
	expect(t, res, "f1040", map[string]int64{"11a": 700000, "12e": 70000, "15": 630000})
	expect(t, res, "f8960", map[string]int64{"8": 200000, "9a": 10000, "9b": 2860, "9d": 12860, "11": 12860, "12": 187140, "15": 450000, "16": 187140, "17": 7111})
	expect(t, res, "f1040s2", map[string]int64{"6": 7111})

	// NIIT 3, 2025 joint, a capital loss offsets other investment income.
	// Wages 271,000; interest 30,000; dividends 12,000; a short-term loss of
	// 10,000 allowed as -3,000; AGI 310,000. Line 8 = 39,000; 15 = 60,000;
	// 16 = 39,000; tax 1,482.
	res = mustCompute(t, Input{Year: 2025, FilingStatus: "mfj", Taxpayer: person("1975-01-01"), Spouse: personP("1976-01-01"),
		W2s:       []W2{w2(Taxpayer, 271000)},
		Interest:  []Interest{{Payer: "Bank", Interest: Dollars(30000)}},
		Dividends: []Dividends{{Payer: "Fund", Ordinary: Dollars(12000)}},
		Sales:     []Sale{{Description: "Shares", Acquired: "01/02/2025", Sold: "06/03/2025", Proceeds: Dollars(10000), Basis: Dollars(20000), Form1099: "B", BasisReported: true}}})
	expect(t, res, "f1040", map[string]int64{"7a": -3000, "11a": 310000})
	expect(t, res, "f8960", map[string]int64{"5a": -3000, "8": 39000, "12": 39000, "15": 60000, "16": 39000, "17": 1482})

	// Other gains on Schedule 1 line 4 (Form 4797) stay investment income,
	// with a note asking about business property: 2026 single, wages
	// 240,000, other gains 20,000: 5a = 20,000; 16 = 20,000; tax 760.
	res = mustCompute(t, Input{Year: 2026, FilingStatus: "single", Taxpayer: person("1980-01-01"), W2s: []W2{w2(Taxpayer, 240000)},
		Income: OtherIncome{OtherGains: Dollars(20000)}})
	expect(t, res, "f8960", map[string]int64{"5a": 20000, "8": 20000, "16": 20000, "17": 760})
	if !hasNote(res, "Schedule 1 line 4 (Form 4797)") {
		t.Error("missing note on Form 4797 gains")
	}

	// Under the threshold: no form (2026 single, AGI 150,000).
	res = mustCompute(t, Input{Year: 2026, FilingStatus: "single", Taxpayer: person("1980-01-01"), W2s: []W2{w2(Taxpayer, 130000)},
		Interest: []Interest{{Payer: "Bank", Interest: Dollars(20000)}}})
	if attached(res, "f8960") || unused(res, "f8960") != nil {
		t.Error("Form 8960 made under the threshold")
	}

	// A qualifying surviving spouse keeps the joint threshold (250,000):
	// AGI 260,000 with 10,000 of interest: 16 = 10,000; tax 380.
	res = mustCompute(t, Input{Year: 2026, FilingStatus: "qss", Taxpayer: person("1980-01-01"), W2s: []W2{w2(Taxpayer, 250000)},
		Dependents: []Dependent{child("2015-01-01")}, Interest: []Interest{{Payer: "Bank", Interest: Dollars(10000)}}})
	expect(t, res, "f8960", map[string]int64{"14": 250000, "15": 10000, "16": 10000, "17": 380})
}

// The 2026 draft "Terry" example: the limit on itemized deductions also
// cuts the deductions that lower investment income (Lines 9 and 10 Section 68
// Limitation Worksheet).
func TestForm8960Section68(t *testing.T) {
	// 2026 single: wages 1,600,000 and interest 400,000; AGI 2,000,000.
	// Schedule A: investment interest 75,000; cash gifts 80,000 less the
	// floor 0.5% x 2,000,000 = 10,000: 70,000; state income tax 100,000
	// limited to the 10,000 floor. Total 155,000. Line 9b before the limit:
	// 10,000 x 400,000 / 2,000,000 (0.200) = 2,000.
	// Worksheet: 1 = 2,000,000 (taxable income plus itemized deductions); 2
	// = 640,600; 3 = 1,359,400; 4 = 2,000; 5e = 75,000; 6 = 77,000; 7 =
	// 155,000; 8 = 155,000; 9 = 2/37 x 155,000 = 8,378.38 (8,378, the same
	// cut as Schedule A); 10 = 77,000 / 155,000 = 0.497; 11 = 8,378 x 0.497
	// = 4,163.87 (4,164); 12 = 72,836; 13 = 72,836 x 2,000 / 77,000 =
	// 1,891.84 (1,892) to line 9b; 14 = 70,944 to line 10. Net investment
	// income 400,000 - 72,836 = 327,164; tax 12,432.23 (12,432).
	in := Input{Year: 2026, FilingStatus: "single", Taxpayer: person("1975-01-01"), W2s: []W2{w2(Taxpayer, 1600000)},
		Interest: []Interest{{Payer: "Bank", Interest: Dollars(400000)}},
		Itemized: ItemizedItems{StateLocalIncomeTax: Dollars(100000), InvestmentInterest: Dollars(75000), Charity: CharityItems{Cash50: Dollars(80000)}}}
	res := mustCompute(t, in)
	expect(t, res, "f1040sa", map[string]int64{"5e": 10000, "9": 75000, "ws.itemized.1": 155000, "ws.itemized.8": 8378, "18": 146622})
	expect(t, res, "f8960", map[string]int64{"1": 400000, "8": 400000, "9a": 0, "9b": 1892, "9c": 0, "10": 70944, "11": 72836, "12": 327164, "17": 12432,
		"ws.niit68.1": 2000000, "ws.niit68.3": 1359400, "ws.niit68.4": 2000, "ws.niit68.5e": 75000, "ws.niit68.6": 77000, "ws.niit68.7": 155000, "ws.niit68.8": 155000,
		"ws.niit68.9": 8378, "ws.niit68.10": 497, "ws.niit68.11": 4164, "ws.niit68.12": 72836, "ws.niit68.13": 1892, "ws.niit68.14": 70944})
	// Line 9b explains the reduced amount (worksheet line 13) and line 10
	// lists worksheet line 14; the worksheet's own lines list theirs, and
	// line 4 keeps the method behind line 9b before the limit.
	f := res.Form("f8960")
	sum := func(line string) (total int64) {
		for _, x := range f.Explain[line].Inputs {
			total += x.Cents
		}
		return total
	}
	for _, line := range []string{"9b", "10", "ws.niit68.3", "ws.niit68.6", "ws.niit68.12", "ws.niit68.14", "ws.niit68.15"} {
		if got := sum(line); got != f.Lines[line]*100 {
			t.Errorf("line %s = %d, its inputs add up to %d cents: %+v", line, f.Lines[line], got, f.Explain[line].Inputs)
		}
	}
	if e := f.Explain["9b"]; len(e.Inputs) != 1 || e.Inputs[0].Line != "f8960:ws.niit68.13" {
		t.Errorf("line 9b explanation = %+v", e)
	}
	if e := f.Explain["ws.niit68.4"]; !strings.Contains(e.Formula, "investment income over adjusted gross income") || len(e.Inputs) != 3 {
		t.Errorf("worksheet line 4 explanation = %+v", e)
	}
	for _, line := range []string{"3", "4", "5e", "6", "8", "9", "10", "11", "12", "13", "14", "15"} {
		if len(f.Explain["ws.niit68."+line].Inputs) == 0 {
			t.Errorf("worksheet line %s lists no inputs", line)
		}
	}

	// With the 5.4% the draft worksheet prints: 9 = 8,370; 11 = 8,370 x
	// 0.497 = 4,159.89 (4,160); 12 = 72,840; 13 = 1,892 (1,891.95); 14 =
	// 70,948; net investment income 327,160; tax 12,432.08 (12,432).
	in.ItemizedLimitWorksheetFactor = true
	res = mustCompute(t, in)
	expect(t, res, "f8960", map[string]int64{"ws.niit68.9": 8370, "ws.niit68.11": 4160, "ws.niit68.12": 72840, "9b": 1892, "10": 70948, "12": 327160, "17": 12432})
}

// Without Schedule C details (a replaced module), line 4b takes out all of
// Schedule 1 line 3 unless an amount is entered.
func TestForm8960Business(t *testing.T) {
	withModule(t, SlotBusinessIncome, func(r *ret) error { r.businessIncome = 100000; return nil })
	// 2026 single: wages 150,000, business income 100,000 (Schedule 1 line
	// 3; this test module figures no self-employment tax), interest 20,000;
	// AGI 270,000. 4a = 100,000; 4b = -100,000; 4c = 0; 8 = 20,000; 15 =
	// 70,000; 16 = 20,000; tax 760.
	in := Input{Year: 2026, FilingStatus: "single", Taxpayer: person("1980-01-01"), W2s: []W2{w2(Taxpayer, 150000)},
		Interest: []Interest{{Payer: "Bank", Interest: Dollars(20000)}}}
	res := mustCompute(t, in)
	expect(t, res, "f8960", map[string]int64{"4a": 100000, "4b": -100000, "4c": 0, "8": 20000, "13": 270000, "15": 70000, "16": 20000, "17": 760})
	// Line 4b entered as 0 (a passive business with no self-employment tax)
	// replaces the default, so the income stays: 8 = 120,000; 16 = 70,000;
	// tax 2,660.
	in.OtherTaxForms.NIIT.Lines = []LineAmount{{Line: "4b", Amount: Dollars(0)}}
	res = mustCompute(t, in)
	expect(t, res, "f8960", map[string]int64{"4a": 100000, "4b": 0, "4c": 100000, "8": 120000, "16": 70000, "17": 2660})
}

// Line 4b with real Schedules C and SE. Income counted in self-employment
// income that self-employment tax applies to is not investment income, even
// from a passive business (IRC 1411(c)(6); Instructions for Form 8960,
// "Special Rule for Self-employed Individuals" and line 4b, second bullet).
// A passive business stays investment income only when its owner owes no
// self-employment tax on it.
func TestForm8960PassiveBusiness(t *testing.T) {
	job := W2{Owner: Taxpayer, Employer: "Firm", Wages: Dollars(250000), SSWages: Dollars(184500), MedicareWages: Dollars(250000)}
	household := func(businesses ...Business) Input {
		return Input{Year: 2026, FilingStatus: "single", Taxpayer: person("1980-01-01"), W2s: []W2{job},
			Interest:       []Interest{{Payer: "Bank", Interest: Dollars(20000)}},
			SelfEmployment: SelfEmploymentItems{Businesses: businesses}}
	}
	shop := func(receipts int64, ex BusinessExpenses, participated *bool) Business {
		b := seShop(Taxpayer, "Shop", receipts, ex)
		b.MateriallyParticipated = participated
		return b
	}

	// 2026 single, wages 250,000 (social security wages at the 184,500
	// wage base), interest 20,000, and a shop the owner does not work in
	// (line G no) with 100,000 of receipts. Schedule SE: 4a = 6 = 92,350;
	// no social security part; Medicare part 2.9% x 92,350 = 2,678.15
	// (2,678); deduction 1,339. AGI = 370,000 - 1,339 = 368,661. The profit
	// is in self-employment income, so line 4b takes it out: 4a = 100,000;
	// 4b = -100,000; 8 = 20,000; 15 = 168,661; 16 = 20,000; tax 760.
	res := mustCompute(t, household(shop(100000, BusinessExpenses{}, seNo())))
	expect(t, res, "f1040sse", map[string]int64{"4a": 92350, "4c": 92350, "6": 92350, "10": 0, "11": 2678, "12": 2678, "13": 1339})
	expect(t, res, "f8960", map[string]int64{"4a": 100000, "4b": -100000, "4c": 0, "8": 20000, "13": 368661, "15": 168661, "16": 20000, "17": 760})
	e := res.Form("f8960").Explain["4b"]
	if !strings.Contains(e.Formula, "self-employment income") || len(e.Inputs) != 1 || e.Inputs[0].Line != "f1040sc@taxpayer:31" ||
		!strings.Contains(e.Inputs[0].Label, "passive, but counted in self-employment income") {
		t.Errorf("line 4b explanation = %+v", e)
	}
	// The same shop worked in (line G yes): the same lines.
	res = mustCompute(t, household(shop(100000, BusinessExpenses{}, seYes())))
	expect(t, res, "f8960", map[string]int64{"4a": 100000, "4b": -100000, "8": 20000, "16": 20000, "17": 760})

	// A passive shop with 400 of receipts: net earnings 92.35% x 400 = 369,
	// under 400, so no self-employment tax and no Schedule SE; the 400
	// stays investment income. AGI 270,400: 4a = 4c = 400; 8 = 20,400; 15 =
	// 70,400; 16 = 20,400; tax 775.20 (775).
	res = mustCompute(t, household(shop(400, BusinessExpenses{}, seNo())))
	if attached(res, "f1040sse") {
		t.Error("Schedule SE attached for net earnings under $400")
	}
	expect(t, res, "f8960", map[string]int64{"4a": 400, "4b": 0, "4c": 400, "8": 20400, "13": 270400, "15": 70400, "16": 20400, "17": 775})
	if !hasNote(res, "its income or loss stays in investment income") {
		t.Error("missing note on the passive business left in investment income")
	}

	// A passive shop with a 5,000 loss (receipts 1,000, supplies 6,000) and
	// no other business: no self-employment tax, so the loss lowers
	// investment income. AGI 265,000: 4a = 4c = -5,000; 8 = 15,000; 15 =
	// 65,000; 16 = 15,000; tax 570. Worked in, the loss is added back: 4b =
	// 5,000; 4c = 0; 8 = 20,000; tax 760.
	res = mustCompute(t, household(shop(1000, BusinessExpenses{Supplies: Dollars(6000)}, seNo())))
	expect(t, res, "f8960", map[string]int64{"4a": -5000, "4b": 0, "4c": -5000, "8": 15000, "13": 265000, "15": 65000, "16": 15000, "17": 570})
	res = mustCompute(t, household(shop(1000, BusinessExpenses{Supplies: Dollars(6000)}, nil)))
	expect(t, res, "f8960", map[string]int64{"4a": -5000, "4b": 5000, "4c": 0, "8": 20000, "16": 20000, "17": 760})

	// Statutory employee pay (50,000) is pay for work as an employee, never
	// investment income, whatever line G says: AGI 320,000; 4a = 50,000; 4b
	// = -50,000; 8 = 20,000; 16 = 20,000; tax 760.
	pay := seStatutory(Taxpayer, "Insurer", 50000)
	pay.MateriallyParticipated = seNo()
	res = mustCompute(t, household(pay))
	expect(t, res, "f8960", map[string]int64{"4a": 50000, "4b": -50000, "8": 20000, "13": 320000, "16": 20000, "17": 760})
}

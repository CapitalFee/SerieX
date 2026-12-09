package calc

import (
	"strings"
	"testing"
)

// Form 8995 (at or below the threshold). The examples are the deductions
// research's (section 7), here with whole-dollar lines.
func TestForm8995(t *testing.T) {
	selfEmploymentOnly(t)
	// 2026 single below the threshold: Schedule C net profit 80,000;
	// Schedule SE line 13 = 5,652 (line 12 = 9,161 + 2,143 = 11,304); health
	// insurance 6,000; SEP 10,000 (its limit is 74,348 x 20% = 14,870).
	// Qualified business income = 80,000 - 5,652 - 6,000 - 10,000 = 58,348
	// = AGI. Taxable income before the deduction = 58,348 - 16,100 =
	// 42,248. Line 5 = 11,669.60, so 11,670; line 14 = 8,449.60, so 8,450;
	// line 15 = 8,450; no minimum (line 15 is not under $400); line 17 =
	// 8,450 (research: 8,449.64).
	b := seShop(Taxpayer, "Studio", 80000, BusinessExpenses{})
	b.HealthInsurance = Dollars(6000)
	res := mustCompute(t, Input{Year: 2026, FilingStatus: "single", Taxpayer: person("1980-01-01"),
		SelfEmployment: SelfEmploymentItems{Businesses: []Business{b}, Retirement: []SERetirementContribution{{Owner: Taxpayer, Plan: "sep", Amount: Dollars(10000)}}}})
	expect(t, res, "f8995", map[string]int64{"1i.c": 58348, "2": 58348, "4": 58348, "5": 11670, "10": 11670, "11": 42248, "12": 0, "13": 42248, "14": 8450, "15": 8450, "16": 0, "17": 8450})
	expect(t, res, "f1040", map[string]int64{"11a": 58348, "13b": 8450, "15": 42248 - 8450})
	if !seNote(res, NoteLimit, "limited to 20% of taxable income") {
		t.Error("missing the income limitation note")
	}

	// The 2026 minimum deduction: wages 16,400 and a business with profit
	// 1,614 (line 4a = 1,490.53, so 1,491; line 12 = 185 + 43 = 228; line 13
	// = 114): qualified business income 1,500, AGI 17,900, taxable income
	// before the deduction 1,800. Line 10 = 300; line 14 = 360; line 15 =
	// 300; active qualified business income 1,500 is at least $1,000, so
	// line 16 = 400 and line 17 = 400 (research example).
	small := func(year int, mp *bool) *Result {
		b := seShop(Taxpayer, "Tutoring", 1614, BusinessExpenses{})
		b.MateriallyParticipated = mp
		return mustCompute(t, Input{Year: year, FilingStatus: "single", Taxpayer: person("1990-01-01"), W2s: []W2{w2(Taxpayer, 16400)},
			SelfEmployment: SelfEmploymentItems{Businesses: []Business{b}}})
	}
	res = small(2026, seYes())
	expect(t, res, "f8995", map[string]int64{"1i.c": 1500, "5": 300, "10": 300, "11": 1800, "14": 360, "15": 300, "16": 400, "17": 400})
	expect(t, res, "f1040", map[string]int64{"13b": 400, "15": 1400})
	// Line 17 is the larger of lines 15 and 16: its explanation lists both
	// with their own amounts (300 and 400).
	f17 := res.Form("f8995")
	seCheckInputs(t, "line 17", res, f17, "17", false, true)
	if ins := f17.Explain["17"].Inputs; len(ins) != 2 || ins[1].Label != "Line 16" || ins[1].Cents != 40000 || ins[0].Cents != 30000 {
		t.Errorf("line 17 inputs %+v", ins)
	}
	// Without material participation there is no minimum: 300.
	expect(t, small(2026, seNo()), "f8995", map[string]int64{"16": 0, "17": 300})
	// Unanswered counts as yes, with a note.
	res = small(2026, nil)
	expect(t, res, "f8995", map[string]int64{"16": 400, "17": 400})
	if !seNote(res, NoteAssumption, "material participation") {
		t.Error("missing the participation note")
	}
	// 2025 has no minimum: taxable income before the deduction = 17,900 -
	// 15,750 = 2,150; line 14 = 430; line 15 = 300 (Form 1040 line 13a).
	res = small(2025, seYes())
	expect(t, res, "f8995", map[string]int64{"11": 2150, "14": 430, "15": 300, "16": 0})
	expect(t, res, "f1040", map[string]int64{"13a": 300})

	// 2025 joint, Form 8995 with dividends: qualified business income 50,000
	// (statutory employee pay, no self-employment tax), wages 91,500,
	// dividends 10,000, all qualified: AGI 151,500, taxable income before the
	// deduction 151,500 - 31,500 = 120,000. Line 5 = 10,000; line 12 =
	// 10,000; line 13 = 110,000; line 14 = 22,000; line 15 = 10,000.
	res = mustCompute(t, Input{Year: 2025, FilingStatus: "mfj", Taxpayer: person("1975-01-01"), Spouse: personP("1977-01-01"),
		W2s:            []W2{w2(Spouse, 91500)},
		Dividends:      []Dividends{{Owner: Taxpayer, Payer: "Fund", Ordinary: Dollars(10000), Qualified: Dollars(10000)}},
		SelfEmployment: SelfEmploymentItems{Businesses: []Business{seStatutory(Taxpayer, "Route sales", 50000)}}})
	expect(t, res, "f8995", map[string]int64{"2": 50000, "4": 50000, "5": 10000, "11": 120000, "12": 10000, "13": 110000, "14": 22000, "15": 10000})
	expect(t, res, "f1040", map[string]int64{"13a": 10000})

	// A net loss with last year's carryforward (2025): a statutory Schedule
	// C with a 5,000 loss and a 2,000 carryforward: line 2 = -5,000; line 3
	// = -2,000; line 4 = 0; no deduction; line 16 = -7,000 carries to 2026.
	loss := seStatutory(Taxpayer, "Route sales", 1000)
	loss.Expenses.Travel = Dollars(6000)
	res = mustCompute(t, Input{Year: 2025, FilingStatus: "single", Taxpayer: person("1975-01-01"), W2s: []W2{w2(Taxpayer, 60000)},
		SelfEmployment: SelfEmploymentItems{Businesses: []Business{loss}, QBILossCarryforward: Dollars(2000)}})
	expect(t, res, "f8995", map[string]int64{"1i.c": -5000, "2": -5000, "3": -2000, "4": 0, "5": 0, "15": 0, "16": -7000})
	if !seNote(res, NoteLimit, "loss of $7,000 carries to 2026") {
		t.Errorf("missing the carryforward note: %v", res.Notes)
	}

	// Qualified REIT dividends only (1099-DIV box 5), 2026: wages 50,000 and
	// dividends 1,000: taxable income before the deduction 51,000 - 16,100 =
	// 34,900. Line 6 = 1,000; line 8 = 1,000; line 9 = 200; line 10 = 200;
	// line 14 = 6,980; line 15 = 200; line 17 = 200. With a 1,500 REIT
	// carryforward instead: line 7 = -1,500; line 8 = 0; line 19 = -500.
	reit := Input{Year: 2026, FilingStatus: "single", Taxpayer: person("1975-01-01"), W2s: []W2{w2(Taxpayer, 50000)},
		Dividends: []Dividends{{Owner: Taxpayer, Payer: "REIT fund", Ordinary: Dollars(1000), Section199A: Dollars(1000)}}}
	res = mustCompute(t, reit)
	expect(t, res, "f8995", map[string]int64{"6": 1000, "8": 1000, "9": 200, "10": 200, "11": 34900, "14": 6980, "15": 200, "17": 200})
	if _, ok := res.Form("f8995").Lines["2"]; ok {
		t.Error("no business, so no line 2")
	}
	reit.SelfEmployment.REITLossCarryforward = Dollars(1500)
	expect(t, mustCompute(t, reit), "f8995", map[string]int64{"6": 1000, "7": -1500, "8": 0, "9": 0, "17": 0, "19": -500})

	// Itemizing: the deduction uses taxable income figured with the
	// itemized deductions. 2026, profit 50,000: Schedule SE line 4a =
	// 46,175, line 10 = 5,725.70 (5,726), line 11 = 1,339.075 (1,339), line
	// 12 = 7,065, line 13 = 3,532.50 (3,533); AGI 46,467. Itemized: state
	// tax 10,000 and property tax 8,000 (under the $40,400 limit) and
	// mortgage interest 20,000 = 38,000. Qualified business income 46,467;
	// taxable income before the deduction 46,467 - 38,000 = 8,467: line 14
	// = 1,693.40 (1,693), line 5 = 9,293.40 (9,293), so 1,693. Taxable
	// income 6,774 itemizing beats 24,294 with the standard deduction.
	res = mustCompute(t, Input{Year: 2026, FilingStatus: "single", Taxpayer: person("1975-01-01"),
		Itemized: ItemizedItems{StateLocalIncomeTax: Dollars(10000), RealEstateTax: Dollars(8000),
			Mortgages: []Mortgage{{Lender: "Bank", Interest: Dollars(20000), AverageBalance: Dollars(500000)}}},
		SelfEmployment: SelfEmploymentItems{Businesses: []Business{seShop(Taxpayer, "Studio", 50000, BusinessExpenses{})}}})
	expect(t, res, "f8995", map[string]int64{"1i.c": 46467, "5": 9293, "11": 8467, "14": 1693, "17": 1693})
	expect(t, res, "f1040", map[string]int64{"12e": 38000, "13b": 1693, "15": 6774})
}

// Form 8995-A (above the threshold): the wage and property limit, the
// phase-in, specified service businesses and shared losses.
func TestForm8995A(t *testing.T) {
	selfEmploymentOnly(t)
	// Phase-in, joint, a business that is not a specified service, 2026
	// (research example): taxable income before the deduction 478,500
	// (statutory pay 200,000 plus the spouse's wages 310,700, less 32,200);
	// qualified business income 200,000; W-2 wages 40,000; no UBIA. Line 3
	// = 40,000; line 5 = 20,000; line 6 = 10,000; line 9 = 10,000; line 10
	// = 20,000; line 11 = 20,000. Part III: line 19 = 20,000; line 22 =
	// 478,500 - 403,500 = 75,000; line 23 = 150,000; line 24 = 50%; line 25
	// = 10,000; line 26 = 30,000 = line 12; line 13 = 30,000. Part IV: line
	// 36 = 478,500 x 20% = 95,700; line 37 = 30,000 = the deduction.
	firm := func(year int, spouseWages int64) Input {
		b := seStatutory(Taxpayer, "Firm", 200000)
		w := Dollars(40000)
		b.W2Wages = &w
		b.SpecifiedService = seNo()
		return Input{Year: year, FilingStatus: "mfj", Taxpayer: person("1975-01-01"), Spouse: personP("1977-01-01"),
			W2s: []W2{w2(Spouse, spouseWages)}, SelfEmployment: SelfEmploymentItems{Businesses: []Business{b}}}
	}
	res := mustCompute(t, firm(2026, 310700))
	f := res.Form("f8995a")
	seLines(t, "8995-A 2026", f, map[string]int64{"2.A": 200000, "3.A": 40000, "4.A": 40000, "5.A": 20000, "6.A": 10000, "9.A": 10000, "10.A": 20000,
		"11.A": 20000, "17.A": 40000, "18.A": 20000, "19.A": 20000, "20": 478500, "21": 403500, "22": 75000, "23": 150000, "25.A": 10000, "26.A": 30000,
		"12.A": 30000, "13.A": 30000, "15.A": 30000, "16.A": 30000, "27": 30000, "32": 30000, "33": 478500, "34": 0, "35": 478500, "36": 95700,
		"37": 30000, "39": 30000, "40": 0, "41": 30000})
	seText(t, "8995-A 2026", f, map[string]string{"24": "50", "1A.a": "Firm"})
	expect(t, res, "f1040", map[string]int64{"13b": 30000})
	if attached(res, "f8995") {
		t.Error("Form 8995 is for taxable income at or below the threshold")
	}
	// The same facts under 2025 rules (spouse's wages 310,000, standard
	// deduction 31,500): line 22 = 478,500 - 394,600 = 83,900; line 23 =
	// 100,000; line 24 = 83.9%; line 25 = 16,780; line 26 = 23,220 (the
	// research's 23,220); line 39 is the 2025 deduction.
	res = mustCompute(t, firm(2025, 310000))
	f = res.Form("f8995a")
	seLines(t, "8995-A 2025", f, map[string]int64{"20": 478500, "22": 83900, "23": 100000, "25.A": 16780, "26.A": 23220, "13.A": 23220, "39": 23220})
	seText(t, "8995-A 2025", f, map[string]string{"24": "83.9"})
	expect(t, res, "f1040", map[string]int64{"13a": 23220})

	// A specified service business inside the range, 2026 single
	// (research example): taxable income before the deduction 239,250
	// (statutory pay 150,000 and wages 105,350, less 16,100) is 37,500 into
	// the 75,000 range, so 50% of the business counts: line 2 = 75,000;
	// line 3 = 15,000; no W-2 wages, so line 10 = 0 and line 11 = 0; Part
	// III: line 19 = 15,000; line 24 = 50%; line 25 = 7,500; line 26 =
	// 7,500; deduction 7,500 (line 36 = 47,850).
	consult := func(wages int64, sstb *bool) Input {
		b := seStatutory(Taxpayer, "Advisors", 150000)
		zero := Dollars(0)
		b.W2Wages, b.SpecifiedService = &zero, sstb
		return Input{Year: 2026, FilingStatus: "single", Taxpayer: person("1975-01-01"), W2s: []W2{w2(Taxpayer, wages)},
			SelfEmployment: SelfEmploymentItems{Businesses: []Business{b}}}
	}
	res = mustCompute(t, consult(105350, seYes()))
	f = res.Form("f8995a")
	seLines(t, "specified service", f, map[string]int64{"ws.8995aa.A.pct": 5000, "ws.8995aa.A.qbi": 75000, "2.A": 75000, "3.A": 15000, "10.A": 0, "11.A": 0,
		"19.A": 15000, "22": 37500, "25.A": 7500, "26.A": 7500, "13.A": 7500, "33": 239250, "36": 47850, "41": 7500})
	seChecks(t, "specified service", f, "1A.b")
	// Line 2 lists the business's qualified business income (150,000) and
	// the half that does not count (-75,000).
	seCheckInputs(t, "specified service", res, f, "2.A", true, false)
	if !seNote(res, NoteUnsupported, "Schedule A (Form 8995-A) is needed for Advisors") {
		t.Error("missing the Schedule A note")
	}
	// Above the range (wages 150,000: 283,900 of taxable income before the
	// deduction, over 276,750): no deduction from the specified service
	// business.
	// Form 8995-A then has nothing on it: it is figured but not attached.
	res = mustCompute(t, consult(150000, seYes()))
	if res.Form("f8995a") != nil {
		t.Error("specified service above the range: Form 8995-A should not be attached")
	}
	seLines(t, "specified service above the range", seUnused(res, "f8995a", ""), map[string]int64{"ws.8995aa.A.pct": 0, "2.A": 0, "13.A": 0, "41": 0})
	if !seNote(res, NoteLimit, "gives no qualified business income deduction") || !seNote(res, NoteLimit, "Form 8995-A is not needed") {
		t.Errorf("missing the no-deduction notes: %v", res.Notes)
	}
	// Above the range with no W-2 wages or property, a business that is not
	// a specified service (2026 single, statutory pay 50,000, wages 250,000:
	// taxable income before the deduction 283,900): line 39 = 0, and the
	// minimum deduction of 400 applies (line 40), so line 41 = 400. Line 41
	// lists line 39 and line 40 with their own amounts.
	agency := seStatutory(Taxpayer, "Agency", 50000)
	zero := Dollars(0)
	agency.W2Wages, agency.SpecifiedService = &zero, seNo()
	res = mustCompute(t, Input{Year: 2026, FilingStatus: "single", Taxpayer: person("1975-01-01"), W2s: []W2{w2(Taxpayer, 250000)},
		SelfEmployment: SelfEmploymentItems{Businesses: []Business{agency}}})
	f = res.Form("f8995a")
	seLines(t, "minimum above the range", f, map[string]int64{"2.A": 50000, "3.A": 10000, "11.A": 0, "13.A": 0, "33": 283900, "36": 56780, "39": 0, "40": 400, "41": 400})
	expect(t, res, "f1040", map[string]int64{"13b": 400})
	if f != nil {
		seCheckInputs(t, "line 41", res, f, "41", false, true)
		if ins := f.Explain["41"].Inputs; len(ins) != 2 || ins[1].Label != "Line 40" || ins[1].Cents != 40000 {
			t.Errorf("line 41 inputs %+v", ins)
		}
	}

	// Not answered: treated as not a specified service, with a question.
	res = mustCompute(t, consult(105350, nil))
	seLines(t, "not answered", res.Form("f8995a"), map[string]int64{"2.A": 150000, "3.A": 30000})
	if !seNote(res, NoteReview, "Is Advisors a specified service business") {
		t.Error("missing the question")
	}

	// Shared losses (Schedule C of Form 8995-A), 2026 single: a business
	// with 300,000 of qualified business income and 100,000 of W-2 wages,
	// and one with a 60,000 loss; wages 26,100: AGI 266,100, taxable income
	// before the deduction 250,000. The loss comes off the first business:
	// line 2 = 240,000; line 3 = 48,000; line 5 = 50,000; line 6 = 25,000;
	// line 10 = 50,000; line 11 = 48,000; line 10 is not under line 3, so
	// no Part III; line 13 = 48,000. The loss business counts as 0, and its
	// own W-2 wages (10,000) and property (40,000) do not count: lines 4 to
	// 10 of column B are 0 (Instructions for Form 8995-A, Schedule C). Line
	// 36 = 50,000; deduction 48,000.
	big := seStatutory(Taxpayer, "Agency", 300000)
	w := Dollars(100000)
	big.W2Wages, big.SpecifiedService = &w, seNo()
	lost := seStatutory(Taxpayer, "Old route", 0)
	lost.Expenses.Travel = Dollars(60000)
	lost.SpecifiedService = seNo()
	lostWages := Dollars(10000)
	lost.W2Wages, lost.UBIA = &lostWages, Dollars(40000)
	res = mustCompute(t, Input{Year: 2026, FilingStatus: "single", Taxpayer: person("1975-01-01"), W2s: []W2{w2(Taxpayer, 26100)},
		SelfEmployment: SelfEmploymentItems{Businesses: []Business{big, lost}}})
	f = res.Form("f8995a")
	seLines(t, "shared losses", f, map[string]int64{"ws.8995ac.A.loss": -60000, "ws.8995ac.B.qbi": -60000, "2.A": 240000, "3.A": 48000, "5.A": 50000,
		"6.A": 25000, "10.A": 50000, "11.A": 48000, "12.A": 0, "13.A": 48000, "2.B": 0, "4.B": 0, "5.B": 0, "7.B": 0, "8.B": 0, "9.B": 0, "10.B": 0, "11.B": 0,
		"13.B": 0, "16.A": 48000, "33": 250000, "36": 50000, "41": 48000})
	if e := f.Explain["4.B"]; !strings.HasPrefix(e.Formula, "0: ") || !strings.HasPrefix(f.Explain["7.B"].Formula, "0: ") {
		t.Errorf("shared losses: lines 4 and 7 of the loss column should say why they are 0: %q", e.Formula)
	}
	// Line 2 of each column lists what it is figured from, adding up: the
	// first business's 300,000 less its 60,000 share of the loss; the loss
	// business's -60,000 moved to the businesses with income.
	for _, k := range []string{"2.A", "2.B"} {
		seCheckInputs(t, "shared losses", res, f, k, true, false)
	}
	seCheckInputs(t, "shared losses", res, f, "33", true, false)
	if _, ok := f.Lines["17.A"]; ok {
		t.Error("no Part III when line 10 is not under line 3")
	}
	if !seNote(res, NoteUnsupported, "Schedule C (Form 8995-A)") {
		t.Error("missing the Schedule C note")
	}

	// Four businesses need a second Form 8995-A; Part IV is on the first.
	var bs []Business
	for i, name := range []string{"A1", "A2", "A3", "A4"} {
		b := seStatutory(Taxpayer, name, int64(100000+i*10000))
		ww := Dollars(50000)
		b.W2Wages, b.SpecifiedService = &ww, seNo()
		bs = append(bs, b)
	}
	res = mustCompute(t, Input{Year: 2026, FilingStatus: "single", Taxpayer: person("1975-01-01"), SelfEmployment: SelfEmploymentItems{Businesses: bs}})
	// 460,000 of qualified business income, all over the range: each
	// business gets the smaller of 20% and the wage limit (50% of 50,000 =
	// 25,000): 20,000, 22,000, 24,000 and 25,000 = 91,000; line 36 =
	// (460,000 - 16,100) x 20% = 88,780, so 88,780.
	second := seForm(res, "f8995a", "", 1)
	seLines(t, "second copy", second, map[string]int64{"2.A": 130000, "3.A": 26000, "11.A": 25000, "13.A": 25000})
	seText(t, "second copy", second, map[string]string{"1A.a": "A4"})
	seLines(t, "first copy", seForm(res, "f8995a", "", 0), map[string]int64{"13.A": 20000, "13.B": 22000, "13.C": 24000, "16.A": 91000, "33": 443900, "36": 88780, "41": 88780})
	if _, ok := second.Lines["41"]; ok {
		t.Error("Part IV belongs on the first copy only")
	}
}

// Explanations point to the line each amount comes from: a business's
// qualified business income names its owner's Schedule SE line 13, its own
// health insurance worksheet and its owner's retirement worksheet, and the
// core's lines (Schedule 1 lines 3, 15, 16 and 17, Schedule 2 line 4, Form
// 1040 line 13b) list the lines they add up.
func TestSelfEmployedTraces(t *testing.T) {
	selfEmploymentOnly(t)
	design := seShop(Taxpayer, "Design", 100000, BusinessExpenses{})
	design.Receipts[0].Amount.Src = "doc:1/box1"
	design.HealthInsurance = Amount{Cents: 600000, Src: "doc:2/premiums"}
	res := mustCompute(t, Input{Year: 2026, FilingStatus: "mfj", Taxpayer: person("1980-01-01"), Spouse: personP("1982-01-01"),
		SelfEmployment: SelfEmploymentItems{Businesses: []Business{design, seShop(Spouse, "Repairs", 40000, BusinessExpenses{})},
			Retirement: []SERetirementContribution{{Owner: Taxpayer, Plan: "sep", Amount: Amount{Cents: 1000000, Src: "doc:3/sep"}}}}})
	// From Form 1040 the inputs lead back to the documents: the deduction
	// to the 1099-NEC, Schedule 1 line 16 to the SEP contribution, line 17
	// to the premiums.
	for _, c := range []struct{ from, src string }{{"f1040:13b", "doc:1/box1"}, {"f1040s1:16", "doc:3/sep"}, {"f1040s1:17", "doc:2/premiums"}, {"f1040s1:15", "doc:1/box1"}} {
		if !seReaches(res, c.from, c.src) {
			t.Errorf("the inputs of %s do not lead to %s", c.from, c.src)
		}
	}
	// The worksheets list the lines they are figured from; the ones that add
	// up do.
	s1w := res.Form("f1040s1")
	for k := range s1w.Lines {
		if strings.HasPrefix(k, "ws.serp.") || strings.HasPrefix(k, "ws.f7206.") {
			seCheckInputs(t, "worksheet", res, s1w, k, false, false)
		}
	}
	for _, k := range []string{"ws.serp.you.3", "ws.serp.you.sepk_pretax", "ws.serp.you.deducted", "ws.f7206.1.3", "ws.f7206.1.5", "ws.f7206.1.8", "ws.f7206.1.10", "ws.f7206.1.13"} {
		seCheckInputs(t, "worksheet", res, s1w, k, true, false)
	}
	for _, k := range []string{"ws.serp.you.1", "ws.serp.you.5", "ws.serp.you.7", "ws.serp.you.21", "ws.f7206.1.6", "ws.f7206.1.14"} {
		if len(s1w.Explain[k].Inputs) == 0 {
			t.Errorf("worksheet line %s lists no inputs", k)
		}
	}
	f := res.Form("f8995")
	if f == nil {
		t.Fatal("no Form 8995")
	}
	for _, k := range []string{"1i.c", "1ii.c"} {
		seCheckInputs(t, "qualified business income", res, f, k, true, false)
	}
	for _, ref := range []string{"f1040sc@taxpayer:31", "f1040sse@taxpayer:13", "f1040s1:ws.f7206.1.14", "f1040s1:ws.serp.you.deducted"} {
		if !seHasInput(f, "1i.c", ref) {
			t.Errorf("Design: no input from %s: %+v", ref, f.Explain["1i.c"].Inputs)
		}
	}
	if !seHasInput(f, "1ii.c", "f1040sse@spouse:13") || seHasInput(f, "1ii.c", "f1040s1:15") {
		t.Errorf("Repairs: inputs %+v", f.Explain["1ii.c"].Inputs)
	}
	s1, s2, f1040 := res.Form("f1040s1"), res.Form("f1040s2"), res.Form("f1040")
	for _, c := range []struct {
		f   *Form
		key string
	}{{s1, "3"}, {s1, "15"}, {s1, "16"}, {s1, "17"}, {s2, "4"}, {f1040, "13b"}} {
		seCheckInputs(t, "core line", res, c.f, c.key, true, true)
	}
	if !seHasInput(s1, "3", "f1040sc@spouse:31") || !seHasInput(s2, "4", "f1040sse@spouse:12") || !seHasInput(f1040, "13b", "f8995:17") {
		t.Error("core lines: missing inputs")
	}
}

package calc

import "testing"

// unused returns the first unused instance of a form, or nil.
func unused(res *Result, form string) *Form {
	for _, f := range res.Unused {
		if f.ID == form {
			return f
		}
	}
	return nil
}

// Form 6251, the othertaxes research examples A-E (section 2.7) and its
// reconciliation example (section 14.5 item 3), each recomputed by hand.
func TestForm6251(t *testing.T) {
	// Example A, 2025 joint, itemizing, incentive stock options and private
	// activity bond interest. Wages 400,000; interest 5,000 (plus 3,000
	// tax-exempt, all private activity); AGI 405,000. Schedule A: taxes
	// 40,000 (the 2025 cap, income under $500,000), mortgage 20,000, gifts
	// 10,000 = 70,000; taxable income 335,000; regular tax 35,302 + 24% x
	// 128,300 = 66,094. Form 6251: 1a = 70,000; 1b = 335,000; 2a = 40,000;
	// 2g = 3,000; 2i = 150,000; 4 = 528,000 (under 1,252,700) so 5 =
	// 137,000; 6 = 391,000; 7 = 28% x 391,000 - 4,782 = 104,698; 10 =
	// 66,094; AMT 38,604.
	res := mustCompute(t, Input{Year: 2025, FilingStatus: "mfj", Taxpayer: person("1975-01-01"), Spouse: personP("1976-01-01"),
		W2s:      []W2{w2(Taxpayer, 400000)},
		Interest: []Interest{{Payer: "Bank", Interest: Dollars(5000), TaxExempt: Dollars(3000), PrivateActivity: Dollars(3000)}},
		Itemized: ItemizedItems{StateLocalIncomeTax: Dollars(40000), Mortgages: []Mortgage{{Lender: "Bank", Interest: Dollars(20000), AverageBalance: Dollars(500000)}},
			Charity: CharityItems{Cash50: Dollars(10000)}},
		OtherTaxForms: OtherTaxForms{AMT: AMTItems{ISOSpread: Dollars(150000)}}})
	expect(t, res, "f1040", map[string]int64{"11a": 405000, "12e": 70000, "15": 335000, "16": 66094, "17": 38604, "18": 104698})
	expect(t, res, "f6251", map[string]int64{"1a": 70000, "1b": 335000, "2a": 40000, "2g": 3000, "2i": 150000, "4": 528000, "5": 137000, "6": 391000, "7": 104698, "9": 104698, "10": 66094, "11": 38604})
	expect(t, res, "f1040s2", map[string]int64{"2": 38604, "3": 38604})
	if !hasNote(res, "alternative minimum tax adds $38,604") {
		t.Error("missing AMT note")
	}

	// Example B, 2026 single, standard deduction, inside the new 50%
	// phase-out. Wages 560,000; taxable income 543,900; regular tax 58,448 +
	// 35% x 287,675 = 159,134.25 (159,134). 1a = 16,100; 1b = 543,900; 2a =
	// 16,100; 2i = 100,000; 4 = 660,000; exemption 90,100 - 50% x (660,000 -
	// 500,000) = 10,100; 6 = 649,900; 7 = 28% x 649,900 - 4,890 = 177,082;
	// AMT 177,082 - 159,134 = 17,948.
	res = mustCompute(t, Input{Year: 2026, FilingStatus: "single", Taxpayer: person("1980-01-01"), W2s: []W2{w2(Taxpayer, 560000)},
		OtherTaxForms: OtherTaxForms{AMT: AMTItems{ISOSpread: Dollars(100000)}}})
	expect(t, res, "f6251", map[string]int64{"1a": 16100, "1b": 543900, "2a": 16100, "2i": 100000, "4": 660000,
		"ws.exemption.1": 90100, "ws.exemption.4": 160000, "ws.exemption.5": 80000, "5": 10100, "6": 649900, "7": 177082, "10": 159134, "11": 17948})
	expect(t, res, "f1040", map[string]int64{"16": 159134, "17": 17948})

	// Example C, 2026 married filing separately with the addition to line 4.
	// Wages 600,000; taxable income 583,900; regular tax 103,291.75 + 37% x
	// 199,550 = 177,125.25 (177,125). Lines 1b to 2i make 700,000; the
	// addition is the smaller of 50% x (700,000 - 640,200) = 29,900 or
	// 70,100: line 4 = 729,900; exemption 0; 7 = 28% x 729,900 - 2,445 =
	// 201,927; AMT 24,802. At 25% (the switch): 714,950; 7 = 197,741; AMT
	// 20,616.
	in := Input{Year: 2026, FilingStatus: "mfs", Taxpayer: person("1980-01-01"), W2s: []W2{w2(Taxpayer, 600000)},
		OtherTaxForms: OtherTaxForms{AMT: AMTItems{ISOSpread: Dollars(100000)}}}
	res = mustCompute(t, in)
	expect(t, res, "f6251", map[string]int64{"1b": 583900, "4": 729900, "5": 0, "6": 729900, "7": 201927, "10": 177125, "11": 24802})
	if !hasNote(res, "separate-return addition") {
		t.Error("missing note on the 2026 separate-return addition")
	}
	in.OtherTaxForms.AMT.MFSAddBack25 = true
	res = mustCompute(t, in)
	expect(t, res, "f6251", map[string]int64{"4": 714950, "6": 714950, "7": 197741, "11": 20616})

	// Example D, 2026 joint, Part III. Wages 300,000; dividends 20,000 (all
	// qualified); long-term gain 80,000; AGI 400,000. Schedule A: taxes
	// 40,400 (the cap, income under $505,000) and mortgage interest 38,000 =
	// 78,400; taxable income 321,600. Regular tax: worksheet line 4 =
	// 100,000, line 5 = 221,600, tax on it 35,932 + 24% x 10,200 = 38,380,
	// 15% x 100,000 = 15,000: 53,380. Form 6251: 4 = 321,600 + 40,400 +
	// 200,000 = 562,000; 5 = 140,200; 6 = 421,800. Part III: 13 = 100,000;
	// 14 = 0; 15 = 16 = 100,000; 17 = 321,800; 18 = 28% x 321,800 - 4,890 =
	// 85,214; 19 = 98,900; 20 = 221,600; 21 = 0; 22 = 100,000; 23 = 0; 24 =
	// 100,000; 25 = 613,700; 27 = 221,600; 29 = 392,100; 30 = 100,000; 31 =
	// 15,000; 32 = 100,000; 33 = 0; 38 = 100,214; 39 = 28% x 421,800 - 4,890
	// = 113,214; 40 = 100,214 = line 7; AMT 100,214 - 53,380 = 46,834.
	res = mustCompute(t, Input{Year: 2026, FilingStatus: "mfj", Taxpayer: person("1975-01-01"), Spouse: personP("1976-01-01"),
		W2s:           []W2{w2(Taxpayer, 300000)},
		Dividends:     []Dividends{{Payer: "Fund", Ordinary: Dollars(20000), Qualified: Dollars(20000)}},
		Sales:         []Sale{{Description: "Fund shares", Acquired: "01/05/2015", Sold: "06/01/2026", Proceeds: Dollars(180000), Basis: Dollars(100000), LongTerm: true, Form1099: "B", BasisReported: true}},
		Itemized:      ItemizedItems{StateLocalIncomeTax: Dollars(40400), Mortgages: []Mortgage{{Lender: "Bank", Interest: Dollars(38000), AverageBalance: Dollars(700000)}}},
		OtherTaxForms: OtherTaxForms{AMT: AMTItems{ISOSpread: Dollars(200000)}}})
	expect(t, res, "f1040", map[string]int64{"11a": 400000, "12e": 78400, "15": 321600, "16": 53380, "17": 46834})
	expect(t, res, "f6251", map[string]int64{"1a": 78400, "1b": 321600, "2a": 40400, "2i": 200000, "4": 562000, "5": 140200, "6": 421800,
		"12": 421800, "13": 100000, "14": 0, "15": 100000, "16": 100000, "17": 321800, "18": 85214, "19": 98900, "20": 221600, "21": 0, "22": 100000, "23": 0,
		"24": 100000, "25": 613700, "26": 0, "27": 221600, "28": 221600, "29": 392100, "30": 100000, "31": 15000, "32": 100000, "33": 0, "34": 0,
		"38": 100214, "39": 113214, "40": 100214, "7": 100214, "10": 53380, "11": 46834})

	// Example E, 2025 single, 67, with the senior deduction added back.
	// Pension 150,000; standard deduction 15,750 + 2,000 = 17,750; senior
	// deduction 6,000 - 6% x 75,000 = 1,500; line 14 = 19,250; taxable income
	// 130,750; tax 17,651 + 24% x 27,400 = 24,227. 1a = 17,750; 1b =
	// 132,250; 2a = 17,750; 4 = 150,000; 5 = 88,100; 6 = 61,900; 7 = 26% =
	// 16,094, under 24,227: no AMT. The form is not attached but kept, as
	// an unused form, because line 6 is positive.
	res = mustCompute(t, Input{Year: 2025, FilingStatus: "single", Taxpayer: person("1958-03-01"), Retirement: []Retirement{pension(150000)}})
	expect(t, res, "f1040", map[string]int64{"12e": 17750, "14": 19250, "15": 130750, "16": 24227, "17": 0})
	if attached(res, "f6251") {
		t.Error("Form 6251 attached without AMT")
	}
	if u := unused(res, "f6251"); u == nil || u.Lines["1a"] != 17750 || u.Lines["1b"] != 132250 || u.Lines["4"] != 150000 || u.Lines["6"] != 61900 || u.Lines["7"] != 16094 || u.Lines["11"] != 0 {
		t.Errorf("unused Form 6251 = %+v", u)
	}

	// Reconciliation item 3, 2026 single: qualified dividends 10,000 = AGI;
	// taxable income 0, so no regular-tax worksheet; incentive stock options
	// 300,000. 1b = 10,000 - 16,100 = -6,100; 4 = 310,000; 5 = 90,100; 6 =
	// 219,900. Part III: 13 = 10,000; 17 = 209,900; 18 = 26% = 54,574; 20 =
	// Form 1040 line 15 = 0; 21 = 49,450; 23 = 10,000 at 0%; 27 = 0; 30 = 0;
	// 38 = 54,574; 39 = 26% x 219,900 = 57,174; 40 = 54,574 = the AMT.
	res = mustCompute(t, Input{Year: 2026, FilingStatus: "single", Taxpayer: person("1980-01-01"),
		Dividends:     []Dividends{{Payer: "Fund", Ordinary: Dollars(10000), Qualified: Dollars(10000)}},
		OtherTaxForms: OtherTaxForms{AMT: AMTItems{ISOSpread: Dollars(300000)}}})
	expect(t, res, "f6251", map[string]int64{"1a": 16100, "1b": -6100, "2a": 16100, "4": 310000, "5": 90100, "6": 219900,
		"13": 10000, "17": 209900, "18": 54574, "19": 49450, "20": 0, "21": 49450, "22": 10000, "23": 10000, "24": 0, "27": 0, "30": 0, "38": 54574, "39": 57174, "40": 54574, "7": 54574, "10": 0, "11": 54574})
	expect(t, res, "f1040", map[string]int64{"15": 0, "16": 0, "17": 54574, "24a": 54574})
}

// Form 6251 with the AMT refigure of Schedule D: shares from incentive stock
// options exercised in 2024 (AMT basis 40,000 higher) are sold in 2026.
func TestForm6251AMTGains(t *testing.T) {
	// 2026 single. Wages 250,000; long-term sale 300,000 - 100,000 =
	// 200,000; AGI 450,000; standard deduction 16,100; taxable income
	// 433,900. Regular tax: worksheet line 4 = 200,000, line 5 = 233,900;
	// tax on line 5: 41,024 (the tax at 201,775) + 32% x 32,125 = 51,304;
	// 15% band: 545,500 - 233,900 leaves room for all 200,000: 30,000; line
	// 23 = 81,304; line 24 (433,900 at ordinary rates: 58,448 + 35% x
	// 177,675 = 120,634.25) is larger, so 81,304. AMT gain is 40,000 smaller: AMT
	// Schedule D gain 160,000, so line 2k = -40,000; this is the only line in
	// 2c-3 and it is negative. Line 4 = 433,900 + 16,100 - 40,000 = 410,000;
	// 5 = 90,100; 6 = 319,900. Part III: 13 = 160,000 (refigured); 15 = 16
	// = 160,000; 17 = 159,900; 18 = 26% = 41,574; 19 = 49,450; 20 = 233,900;
	// 21 = 0; 22 = 160,000; 23 = 0; 24 = 160,000; 25 = 545,500; 27 = 233,900;
	// 29 = 311,600; 30 = 160,000; 31 = 24,000; 32 = 160,000; 38 = 65,574;
	// 39 = 28% x 319,900 - 4,890 = 84,682; 40 = 65,574, below 81,304: no
	// AMT. Without line 2k, line 4 would be 450,000, line 6 359,900 and
	// Part III (13 = 200,000) gives 18 = 26% x 159,900 = 41,574 + 30,000 =
	// 71,574, still below 81,304: the form is not attached.
	in := Input{Year: 2026, FilingStatus: "single", Taxpayer: person("1980-01-01"), W2s: []W2{w2(Taxpayer, 250000)},
		Sales:         []Sale{{Description: "ISO shares", Acquired: "03/01/2024", Sold: "05/01/2026", Proceeds: Dollars(300000), Basis: Dollars(100000), LongTerm: true, Form1099: "B", BasisReported: true}},
		OtherTaxForms: OtherTaxForms{AMT: AMTItems{GainLongTerm: Dollars(-40000)}}}
	res := mustCompute(t, in)
	expect(t, res, "f1040", map[string]int64{"7a": 200000, "15": 433900, "16": 81304, "17": 0})
	u := unused(res, "f6251")
	if u == nil || attached(res, "f6251") {
		t.Fatalf("Form 6251 should be an unused form: attached %v", attached(res, "f6251"))
	}
	for k, want := range map[string]int64{"2k": -40000, "4": 410000, "5": 90100, "6": 319900, "13": 160000, "15": 160000, "17": 159900, "18": 41574,
		"20": 233900, "27": 233900, "29": 311600, "30": 160000, "31": 24000, "38": 65574, "39": 84682, "40": 65574, "7": 65574, "10": 81304, "11": 0} {
		if u.Lines[k] != want {
			t.Errorf("Form 6251 line %s = %d, want %d", k, u.Lines[k], want)
		}
	}

	// A larger stock option spread this year (2i = 150,000) on top: line 4 =
	// 410,000 + 150,000 = 560,000; exemption 90,100 - 50% x 60,000 =
	// 60,100; 6 = 499,900; Part III: 17 = 339,900; 18 = 28% x 339,900 -
	// 4,890 = 90,282; 31 = 24,000; 38 = 114,282; 39 = 28% x 499,900 - 4,890
	// = 135,082; 40 = 114,282; AMT 114,282 - 81,304 = 32,978.
	in.OtherTaxForms.AMT.ISOSpread = Dollars(150000)
	res = mustCompute(t, in)
	expect(t, res, "f6251", map[string]int64{"2i": 150000, "2k": -40000, "4": 560000, "5": 60100, "6": 499900, "17": 339900, "18": 90282, "31": 24000, "38": 114282, "39": 135082, "40": 114282, "11": 32978})

	// Who Must File item 4 is tested without lines 2c through 3, so with the
	// regular Schedule D: line 2k holds the AMT gain difference. Wages
	// 470,000 and the same sale: taxable income 653,900; regular tax 127,634
	// on 453,900 + 13,740 + 21,680 = 163,054. Form 6251: 4 = 630,000; 5 =
	// 90,100 - 50% x 130,000 = 25,100; 6 = 604,900; 17 = 444,900; 18 =
	// 119,682; 31 = 13,740; 34 = 20% x 68,400 = 13,680; 7 = 147,102: no AMT.
	// Without line 2k: 4 = 670,000; 5 = 5,100; 6 = 664,900; with the regular
	// 200,000 gain, 18 = 28% x 464,900 - 4,890 = 125,282; 31 = 13,740; 34 =
	// 20% x 108,400 = 21,680; 7 = 160,702, under 163,054: not required.
	// (With the refigured 160,000 gain it would be 136,482 + 13,740 +
	// 13,680 = 163,902, over line 10.)
	in.W2s = []W2{w2(Taxpayer, 470000)}
	in.OtherTaxForms.AMT.ISOSpread = Amount{}
	res = mustCompute(t, in)
	expect(t, res, "f1040", map[string]int64{"15": 653900, "16": 163054, "17": 0})
	u = unused(res, "f6251")
	if u == nil || attached(res, "f6251") {
		t.Fatalf("Form 6251 should be an unused form: attached %v", attached(res, "f6251"))
	}
	for k, want := range map[string]int64{"2k": -40000, "4": 630000, "5": 25100, "6": 604900, "17": 444900, "18": 119682, "31": 13740, "34": 13680, "38": 147102, "7": 147102, "10": 163054, "11": 0} {
		if u.Lines[k] != want {
			t.Errorf("Form 6251 line %s = %d, want %d", k, u.Lines[k], want)
		}
	}
}

// Form 6251 details: tax refunds, the net operating loss deduction, the
// foreign tax credit, the 2026 limit on itemized deductions, credits that
// make the form required, and forms that are not kept.
func TestForm6251Details(t *testing.T) {
	// 2026 single, wages 150,000 and a state refund of 2,000 that is taxable
	// (Schedule 1 line 1): AGI 152,000, standard deduction 16,100, taxable
	// income 135,900, regular tax 17,966 (the tax at 105,700) + 24% x
	// 30,200 = 25,214. Form 6251: 1b = 135,900, 2a = 16,100, 2b = -2,000,
	// 4 = 150,000 (under the exemption's phase-out), 6 = 59,900, 7 = 26% =
	// 15,574: no AMT and nothing on lines 2c-3, but line 6 is positive, so
	// the form stays as an unused form.
	res := mustCompute(t, Input{Year: 2026, FilingStatus: "single", Taxpayer: person("1980-01-01"), W2s: []W2{w2(Taxpayer, 150000)},
		Income: OtherIncome{StateRefund: Dollars(2000)}})
	u := unused(res, "f6251")
	if u == nil || u.Lines["2b"] != -2000 || u.Lines["4"] != 150000 || u.Lines["6"] != 59900 || u.Lines["7"] != 15574 {
		t.Errorf("unused Form 6251 = %+v", u)
	}

	// Low income: no taxable excess and no adjustments: no Form 6251 at all.
	res = mustCompute(t, Input{Year: 2026, FilingStatus: "mfj", Taxpayer: person("1980-01-01"), Spouse: personP("1981-01-01"), W2s: []W2{w2(Taxpayer, 90000)}})
	if attached(res, "f6251") || unused(res, "f6251") != nil {
		t.Error("Form 6251 kept for a return far from the AMT")
	}

	// Private activity bond interest alone keeps the form (line 2g shows
	// where Form 1099-INT box 9 went) even far below the AMT.
	res = mustCompute(t, Input{Year: 2026, FilingStatus: "mfj", Taxpayer: person("1980-01-01"), Spouse: personP("1981-01-01"), W2s: []W2{w2(Taxpayer, 90000)},
		Interest: []Interest{{Payer: "Muni fund", TaxExempt: Dollars(800), PrivateActivity: Dollars(800)}}})
	if u := unused(res, "f6251"); u == nil || u.Lines["2g"] != 800 || attached(res, "f6251") {
		t.Errorf("unused Form 6251 = %+v", u)
	}

	// A credit the tentative minimum tax limits makes the form required.
	res = mustCompute(t, Input{Year: 2026, FilingStatus: "single", Taxpayer: person("1980-01-01"), W2s: []W2{w2(Taxpayer, 150000)},
		Credits: CreditItems{Lines: []LineAmount{{Line: "6b", Amount: Dollars(500)}}}})
	if !attached(res, "f6251") || !hasNote(res, "credit for prior year minimum tax") {
		t.Error("Form 6251 should be attached for the prior year minimum tax credit")
	}

	// AMT with a foreign tax credit claimed without Form 1116: the AMT
	// foreign tax credit equals it. Example B plus 5,000 of ordinary (not
	// qualified) dividends from a fund that paid 300 of foreign tax
	// (Schedule 3 line 1 = 300, within the $300 single limit). Taxable
	// income 548,900; regular tax 58,448 + 35% x 292,675 = 160,884.25
	// (160,884). Form 6251: 4 = 548,900 + 16,100 + 100,000 = 665,000;
	// exemption 90,100 - 50% x 165,000 = 7,600; 6 = 657,400; 7 = 28% x
	// 657,400 - 4,890 = 179,182; 8 = 300; 9 = 178,882; 10 = 160,884 - 300 =
	// 160,584; AMT 18,298.
	res = mustCompute(t, Input{Year: 2026, FilingStatus: "single", Taxpayer: person("1980-01-01"), W2s: []W2{w2(Taxpayer, 560000)},
		Dividends:     []Dividends{{Payer: "Intl fund", Ordinary: Dollars(5000), ForeignTax: Dollars(300)}},
		OtherTaxForms: OtherTaxForms{AMT: AMTItems{ISOSpread: Dollars(100000)}}})
	expect(t, res, "f6251", map[string]int64{"4": 665000, "5": 7600, "6": 657400, "7": 179182, "8": 300, "9": 178882, "10": 160584, "11": 18298})
	expect(t, res, "f1040s3", map[string]int64{"1": 300})

	// Line 7 over line 10 makes the form required even when the foreign
	// tax credit leaves no AMT (Instructions for Form 6251, Who Must File,
	// item 1). 2025 single: wages 200,000; qualified dividends 10,000 with
	// 300 of foreign tax (no Form 1116); stock options 30,000. Taxable
	// income 194,250; tax 37,067 on 184,250 plus 15% x 10,000 = 38,567.
	// Form 6251: 4 = 194,250 + 15,750 + 30,000 = 240,000; 5 = 88,100; 6 =
	// 151,900; Part III: 17 = 141,900, 18 = 26% = 36,894, 31 = 1,500, 38 =
	// 38,394 (39 = 39,494); 7 = 38,394; 10 = 38,567 - 300 = 38,267; 8 =
	// 300; 9 = 38,094; 11 = 0. Line 7 is over line 10: attached.
	res = mustCompute(t, Input{Year: 2025, FilingStatus: "single", Taxpayer: person("1980-01-01"), W2s: []W2{w2(Taxpayer, 200000)},
		Dividends:     []Dividends{{Payer: "Intl fund", Ordinary: Dollars(10000), Qualified: Dollars(10000), ForeignTax: Dollars(300)}},
		OtherTaxForms: OtherTaxForms{AMT: AMTItems{ISOSpread: Dollars(30000)}}})
	if !attached(res, "f6251") || unused(res, "f6251") != nil {
		t.Fatal("Form 6251 should be attached when line 7 is more than line 10")
	}
	expect(t, res, "f6251", map[string]int64{"4": 240000, "5": 88100, "6": 151900, "17": 141900, "18": 36894, "31": 1500, "38": 38394, "39": 39494,
		"7": 38394, "8": 300, "9": 38094, "10": 38267, "11": 0})
	expect(t, res, "f1040", map[string]int64{"16": 38567, "17": 0})
	if !hasNote(res, "the foreign tax credit on line 8 leaves no alternative minimum tax") {
		t.Error("missing note on why Form 6251 is included")
	}

	// The alternative tax net operating loss deduction is limited to 90% of
	// the AMT income figured without it: Example B's line 4 of 660,000 with
	// 2f = -700,000 is cut to -594,000, so line 4 = 66,000.
	res = mustCompute(t, Input{Year: 2026, FilingStatus: "single", Taxpayer: person("1980-01-01"), W2s: []W2{w2(Taxpayer, 560000)},
		OtherTaxForms: OtherTaxForms{AMT: AMTItems{ISOSpread: Dollars(100000), Lines: []LineAmount{{Line: "2f", Amount: Dollars(-700000)}}}}})
	f := res.Form("f6251")
	if f == nil {
		f = unused(res, "f6251")
	}
	if f == nil || f.Lines["2f"] != -594000 || f.Lines["4"] != 66000 || !hasNote(res, "limited to 90%") {
		t.Errorf("Form 6251 with a large 2f = %+v", f)
	}
}

// The 2026 limit on itemized deductions does not apply for the AMT
// (IRC 56(b)(1)(E)): Form 6251 takes the reduction back on line 3.
func TestForm6251Section68(t *testing.T) {
	// 2026 single, wages 1,000,000. Schedule A: state income tax 60,000 and
	// real estate tax 20,000 limited to the 10,000 floor (income far over
	// $505,000); mortgage 30,000; cash gifts 50,000 less the floor 0.5% x
	// 1,000,000 = 5,000: 45,000. Total 85,000. Limit: income 1,000,000 less
	// the 37% start 640,600 = 359,400; the smaller of 85,000 is the base;
	// 2/37 x 85,000 = 4,594.59 (4,595); itemized 80,405; taxable income
	// 919,595. Form 6251: 1a = 80,405; 1b = 919,595; 2a = 10,000; 3 =
	// -4,595; 4 = 925,000; exemption 0 (over 680,200); 7 = 28% x 925,000 -
	// 4,890 = 254,110; regular tax 192,979.25 + 37% x 278,995 = 296,207.40
	// (296,207): no AMT.
	res := mustCompute(t, Input{Year: 2026, FilingStatus: "single", Taxpayer: person("1980-01-01"), W2s: []W2{w2(Taxpayer, 1000000)},
		Itemized: ItemizedItems{StateLocalIncomeTax: Dollars(60000), RealEstateTax: Dollars(20000),
			Mortgages: []Mortgage{{Lender: "Bank", Interest: Dollars(30000), AverageBalance: Dollars(700000)}}, Charity: CharityItems{Cash50: Dollars(50000)}}})
	expect(t, res, "f1040sa", map[string]int64{"5e": 10000, "7": 10000, "ws.itemized.1": 85000, "ws.itemized.8": 4595, "18": 80405})
	expect(t, res, "f1040", map[string]int64{"12e": 80405, "15": 919595, "16": 296207, "17": 0})
	u := unused(res, "f6251")
	if u == nil || u.Lines["1b"] != 919595 || u.Lines["2a"] != 10000 || u.Lines["3"] != -4595 || u.Lines["4"] != 925000 || u.Lines["5"] != 0 || u.Lines["7"] != 254110 {
		t.Errorf("unused Form 6251 = %+v", u)
	}
	if !hasNote(res, "taken back on line 3") {
		t.Error("missing note on the line 3 reversal")
	}
}

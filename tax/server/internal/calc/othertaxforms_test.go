package calc

import (
	"encoding/json"
	"errors"
	"fmt"
	"math/rand/v2"
	"strings"
	"testing"
	"time"

	"seriextax/internal/taxdata"
)

// checkExplained fails for a line of any form (attached or unused) without a
// label, a rule and, outside worksheets, a formula.
func checkExplained(t *testing.T, name string, res *Result) {
	t.Helper()
	for _, f := range append(append([]*Form(nil), res.Forms...), res.Unused...) {
		for k := range f.Lines {
			e, ok := f.Explain[k]
			if !ok || e.Label == "" || e.Ref == "" || (e.Formula == "" && !strings.HasPrefix(k, "ws.")) {
				t.Errorf("%s: %s line %s has no complete explanation: %+v", name, f.ID, k, e)
			}
		}
	}
}

// Households that use several of the forms at once, worked out by hand from
// the forms and instructions (2027 with the SerieX estimates).
func TestOtherTaxHouseholds(t *testing.T) {
	// 2026 joint. Wages 420,000 (box 6: 1.45% plus 0.9% on the 220,000 over
	// 200,000 = 6,090 + 1,980 = 8,070; workplace plan) and 90,000 (box 6
	// 1,305); interest 6,000; dividends 14,000 (qualified); long-term gain
	// 40,000; incentive stock options 120,000; a 7,500 nondeductible IRA
	// contribution converted to a Roth IRA, no other IRA money.
	// Line 9 = AGI = 570,000 (line 4a 7,500, line 4b 0: Worksheet 1-1 ratio
	// 1.000). Schedule A: taxes 42,000 limited to 40,400 - 30% x 65,000 =
	// 20,900; mortgage 24,000; gifts 10,000 less the floor 2,850 = 7,150;
	// total 52,050; taxable income 517,950. Tax: worksheet line 4 = 54,000,
	// line 5 = 463,950 taxed 82,048 + 32% x 60,400 = 101,376, plus 15% x
	// 54,000 = 8,100: 109,476 (all ordinary: 118,821).
	// Form 6251: 4 = 517,950 + 20,900 + 120,000 = 658,850; 5 = 140,200; 6 =
	// 518,650; Part III: 17 = 464,650, 18 = 28% x 464,650 - 4,890 =
	// 125,212; 30 = 54,000, 31 = 8,100; 38 = 133,312; 39 = 28% x 518,650 -
	// 4,890 = 140,332; 7 = 133,312; AMT 133,312 - 109,476 = 23,836.
	// Form 8960: 60,000 of investment income; 9b = 20,900 x 30,000 / 42,000
	// = 14,928.57 (14,929) x 0.105 = 1,567.55 (1,568); 12 = 58,432; tax
	// 2,220.42 (2,220). Form 8959: (510,000 - 250,000) x 0.9% = 2,340;
	// withheld 9,375 - 7,395 = 1,980 (line 25c).
	// Total tax 109,476 + 23,836 + 2,220 + 2,340 = 137,872; paid 124,000 +
	// 1,980 = 125,980; owed 11,892.
	tw := W2{Owner: Taxpayer, Employer: "Tech", EIN: "11-1111111", Wages: Dollars(420000), FedWithheld: Dollars(110000), SSTax: Dollars(11439),
		MedicareWages: Dollars(420000), MedicareTax: Dollars(8070), RetirementPlan: true}
	sw := W2{Owner: Spouse, Employer: "School", EIN: "22-2222222", Wages: Dollars(90000), FedWithheld: Dollars(14000), SSTax: Dollars(5580),
		MedicareWages: Dollars(90000), MedicareTax: Dollars(1305)}
	res := mustCompute(t, Input{Year: 2026, FilingStatus: "mfj", Taxpayer: person("1982-01-01"), Spouse: personP("1984-01-01"),
		W2s:         []W2{tw, sw},
		Interest:    []Interest{{Payer: "Bank", Interest: Dollars(6000)}},
		Dividends:   []Dividends{{Payer: "Fund", Ordinary: Dollars(14000), Qualified: Dollars(14000)}},
		Sales:       []Sale{{Description: "Index fund", Acquired: "02/01/2018", Sold: "08/01/2026", Proceeds: Dollars(90000), Basis: Dollars(50000), LongTerm: true, Form1099: "B", BasisReported: true}},
		Retirement:  []Retirement{iraOut(7500, "2")},
		Adjustments: AdjustmentItems{IRA: []IRAContribution{{Owner: Taxpayer, Traditional: Dollars(7500)}}},
		Itemized: ItemizedItems{StateLocalIncomeTax: Dollars(30000), RealEstateTax: Dollars(12000),
			Mortgages: []Mortgage{{Lender: "Bank", Interest: Dollars(24000), AverageBalance: Dollars(650000)}}, Charity: CharityItems{Cash50: Dollars(10000)}},
		OtherTaxForms: OtherTaxForms{AMT: AMTItems{ISOSpread: Dollars(120000)}, Payouts: []PayoutFacts{{Index: 0, ConvertedToRoth: Dollars(7500)}}}})
	checkExplained(t, "2026 joint", res)
	expect(t, res, "f1040", map[string]int64{"1a": 510000, "2b": 6000, "3a": 14000, "3b": 14000, "4a": 7500, "4b": 0, "7a": 40000, "9": 570000, "11a": 570000,
		"12e": 52050, "15": 517950, "16": 109476, "17": 23836, "18": 133312, "22": 133312, "23": 4560, "24a": 137872, "25a": 124000, "25c": 1980, "33": 125980, "37": 11892})
	expect(t, res, "f1040sa", map[string]int64{"5e": 20900, "7": 20900, "13": 7150, "18": 52050})
	expect(t, res, "f6251", map[string]int64{"1a": 52050, "1b": 517950, "2a": 20900, "2i": 120000, "4": 658850, "5": 140200, "6": 518650,
		"13": 54000, "17": 464650, "18": 125212, "20": 463950, "27": 463950, "30": 54000, "31": 8100, "38": 133312, "39": 140332, "7": 133312, "10": 109476, "11": 23836})
	expect(t, res, "f8960", map[string]int64{"8": 60000, "9b": 1568, "12": 58432, "15": 320000, "16": 58432, "17": 2220})
	expect(t, res, "f8959", map[string]int64{"4": 510000, "6": 260000, "7": 2340, "12": 2340, "19": 9375, "21": 7395, "22": 1980, "24": 1980})
	expect(t, res, "f1040s2", map[string]int64{"2": 23836, "3": 23836, "6": 2220, "17b": 2340, "21": 4560})
	expectOwned(t, res, "f8606", Taxpayer, map[string]int64{"1": 7500, "3": 7500, "5": 7500, "13": 7500, "14": 0, "16": 7500, "17": 7500, "18": 0})
	if attached(res, "f5329") || formOf(res, "f8606", Spouse) != nil {
		t.Error("unexpected Form 5329 or spouse's Form 8606")
	}

	// 2025 joint retirees. He is 73 (born April 1, 1952), she is 70. Social
	// security 36,000 + 18,000; his IRA payouts 40,000 (8,000 straight to
	// charity; 4,000 withheld), basis 12,000, IRAs worth 360,000 on
	// December 31; her pension 24,000; interest 3,000.
	// Form 8606: 7 = 32,000; 9 = 392,000; 10 = 12,000 / 392,000 = 0.031; 12 =
	// 992; 14 = 11,008; 15c = 31,008. Social security worksheet: 27,000 +
	// 58,008 = 85,008; 85,008 - 32,000 = 53,008; 85% x 41,008 = 34,856.80
	// (34,857) + 6,000 = 40,857 (under 45,900). Line 9 = AGI = 98,865.
	// Standard deduction 31,500 + 2 x 1,600 = 34,700; senior deduction
	// 2 x 6,000 = 12,000 (income under 150,000); taxable income 52,165; Tax
	// Table row 52,150-52,200: 2,385 + 12% x 28,325 = 5,784. No AMT (line 4
	// = 98,865 under the 137,000 exemption), no 3.8% tax. His first required
	// distribution (2025) can wait until April 1, 2026: no Form 5329.
	res = mustCompute(t, Input{Year: 2025, FilingStatus: "mfj", Taxpayer: person("1952-04-01"), Spouse: personP("1955-06-01"),
		SocialSecurity: []SocialSecurity{{Owner: Taxpayer, Net: Dollars(36000)}, {Owner: Spouse, Net: Dollars(18000)}},
		Retirement: []Retirement{{Payer: "IRA", Gross: Dollars(40000), Taxable: Dollars(40000), TaxableNotDetermined: true, FedWithheld: Dollars(4000), Codes: "7", IRA: true, QCD: Dollars(8000)},
			{Owner: Spouse, Payer: "Pension", Gross: Dollars(24000), Taxable: Dollars(24000), Codes: "7"}},
		Interest:      []Interest{{Payer: "Bank", Interest: Dollars(3000)}},
		OtherTaxForms: OtherTaxForms{IRAs: []IRAFacts{{Owner: Taxpayer, Basis: Dollars(12000), YearEndValue: Dollars(360000), PriorYearEndValue: Dollars(380000)}}}})
	checkExplained(t, "2025 retirees", res)
	expectOwned(t, res, "f8606", Taxpayer, map[string]int64{"2": 12000, "3": 12000, "5": 12000, "6": 360000, "7": 32000, "9": 392000, "ws.ratio": 31, "12": 992, "13": 992, "14": 11008, "15a": 31008, "15c": 31008})
	expect(t, res, "f1040", map[string]int64{"4a": 40000, "4b": 31008, "5b": 24000, "6a": 54000, "6b": 40857, "9": 98865, "11a": 98865, "12e": 34700, "14": 46700, "15": 52165, "16": 5784, "25b": 4000, "37": 1784})
	for _, f := range []string{"f6251", "f8960", "f8959", "f5329"} {
		if attached(res, f) {
			t.Errorf("2025 retirees: %s attached", f)
		}
	}
	if unused(res, "f6251") != nil {
		t.Error("2025 retirees: Form 6251 kept although far from the AMT")
	}
	if !hasNote(res, "can wait until April 1, 2026") {
		t.Error("2025 retirees: missing the first required distribution note")
	}

	// 2027 single (estimated amounts). Wages 400,000 (box 6 5,800 + 1,800);
	// interest 10,000; stock options 200,000. Taxable income 410,000 -
	// 16,600 = 393,400; tax 60,349 + 35% x 128,850 = 105,446.50 (105,447).
	// Form 6251: 4 = 393,400 + 16,600 + 200,000 = 610,000; exemption 93,000
	// - 50% x (610,000 - 515,950) = 45,975; 6 = 564,025; 7 = 28% x 564,025
	// - 5,050 = 152,877; AMT 47,430. 3.8% x 10,000 = 380; 0.9% x 200,000 =
	// 1,800 (all withheld). Total tax 155,057; paid 120,000 + 1,800; owed
	// 33,257.
	res = mustCompute(t, Input{Year: 2027, FilingStatus: "single", Taxpayer: person("1985-01-01"),
		W2s:           []W2{{Owner: Taxpayer, Employer: "Startup", Wages: Dollars(400000), FedWithheld: Dollars(120000), MedicareWages: Dollars(400000), MedicareTax: Dollars(7600)}},
		Interest:      []Interest{{Payer: "Bank", Interest: Dollars(10000)}},
		OtherTaxForms: OtherTaxForms{AMT: AMTItems{ISOSpread: Dollars(200000)}}})
	checkExplained(t, "2027 single", res)
	expect(t, res, "f6251", map[string]int64{"4": 610000, "ws.exemption.4": 94050, "ws.exemption.5": 47025, "5": 45975, "6": 564025, "7": 152877, "10": 105447, "11": 47430})
	expect(t, res, "f1040", map[string]int64{"15": 393400, "16": 105447, "17": 47430, "23": 2180, "24a": 155057, "25c": 1800, "37": 33257})
	if !hasNote(res, "planning year") {
		t.Error("2027 single: missing the planning-year note")
	}
}

// Bad Input.OtherTaxForms values are refused with the field path.
func TestOtherTaxFormsValidation(t *testing.T) {
	base := func() Input {
		return Input{Year: 2026, FilingStatus: "single", Taxpayer: person("1980-01-01"), Retirement: []Retirement{iraOut(5000, "7"), {Payer: "Roth", Gross: Dollars(100), Codes: "Q"}}}
	}
	cases := []struct {
		field string
		set   func(*Input)
	}{
		{"otherTaxForms.amt.lines[0].line", func(in *Input) { in.OtherTaxForms.AMT.Lines = []LineAmount{{Line: "2i", Amount: Dollars(5)}} }},
		{"otherTaxForms.amt.lines[1].line", func(in *Input) {
			in.OtherTaxForms.AMT.Lines = []LineAmount{{Line: "2k", Amount: Dollars(5)}, {Line: "2K", Amount: Dollars(5)}}
		}},
		{"otherTaxForms.amt.lines[0].amount", func(in *Input) { in.OtherTaxForms.AMT.Lines = []LineAmount{{Line: "2f", Amount: Dollars(5)}} }},
		{"otherTaxForms.amt.isoSpread", func(in *Input) { in.OtherTaxForms.AMT.ISOSpread = Dollars(-1) }},
		{"otherTaxForms.niit.lines[0].line", func(in *Input) { in.OtherTaxForms.NIIT.Lines = []LineAmount{{Line: "9a", Amount: Dollars(5)}} }},
		{"otherTaxForms.niit.lines[0].amount", func(in *Input) { in.OtherTaxForms.NIIT.Lines = []LineAmount{{Line: "10", Amount: Dollars(-5)}} }},
		{"otherTaxForms.medicare.rrta[0].owner", func(in *Input) {
			in.OtherTaxForms.Medicare.RRTA = []RRTAItems{{Owner: Spouse, Compensation: Dollars(1)}}
		}},
		{"otherTaxForms.iras[1].owner", func(in *Input) {
			in.OtherTaxForms.IRAs = []IRAFacts{{Owner: Taxpayer}, {Owner: ""}}
		}},
		{"otherTaxForms.iras[0].basis", func(in *Input) { in.OtherTaxForms.IRAs = []IRAFacts{{Basis: Dollars(-3)}} }},
		{"otherTaxForms.iras[0].firstRothYear", func(in *Input) { in.OtherTaxForms.IRAs = []IRAFacts{{FirstRothYear: 1990}} }},
		{"otherTaxForms.iras[0].conversions[0].year", func(in *Input) {
			in.OtherTaxForms.IRAs = []IRAFacts{{Conversions: []ConversionYear{{Year: 2026}}}}
		}},
		{"otherTaxForms.iras[0].conversions[1].year", func(in *Input) {
			in.OtherTaxForms.IRAs = []IRAFacts{{Conversions: []ConversionYear{{Year: 2023}, {Year: 2022}}}}
		}},
		{"otherTaxForms.payouts[0].index", func(in *Input) { in.OtherTaxForms.Payouts = []PayoutFacts{{Index: 7}} }},
		{"otherTaxForms.payouts[1].index", func(in *Input) { in.OtherTaxForms.Payouts = []PayoutFacts{{Index: 0}, {Index: 0}} }},
		{"otherTaxForms.payouts[0].convertedToRoth", func(in *Input) {
			in.OtherTaxForms.Payouts = []PayoutFacts{{Index: 0, ConvertedToRoth: Dollars(4000), HSAFunding: Dollars(2000)}}
		}},
		{"otherTaxForms.payouts[0].convertedToRoth", func(in *Input) {
			in.OtherTaxForms.Payouts = []PayoutFacts{{Index: 1, ConvertedToRoth: Dollars(50)}}
		}},
	}
	for _, c := range cases {
		in := base()
		c.set(&in)
		_, err := Compute(in)
		var ie *InputError
		if !errors.As(err, &ie) || ie.Field != c.field {
			t.Errorf("%s: error %v", c.field, err)
		}
	}
	if _, err := Compute(base()); err != nil {
		t.Errorf("valid input refused: %v", err)
	}
}

// Every tax year has the form amounts, each with a status and a source;
// estimates say how they were made.
func TestFormAmounts(t *testing.T) {
	for _, y := range taxdata.Years() {
		if otherTaxYears[y] == nil {
			t.Fatalf("no form amounts for %d", y)
		}
		entries, err := FormAmounts(y)
		if err != nil || len(entries) < 20 {
			t.Fatalf("FormAmounts(%d) = %d entries, %v", y, len(entries), err)
		}
		for _, e := range entries {
			switch e.Status {
			case taxdata.Final, taxdata.Draft, taxdata.Derived, taxdata.Estimate:
			default:
				t.Errorf("%d %s: status %q", y, e.Path, e.Status)
			}
			if !strings.HasPrefix(e.Source, "https://") || !strings.HasPrefix(e.Path, "forms.") || len(e.Value) == 0 {
				t.Errorf("%d %s: source %q value %s", y, e.Path, e.Source, e.Value)
			}
			if e.Status == taxdata.Estimate && e.Note == "" {
				t.Errorf("%d %s: an estimate without a note", y, e.Path)
			}
		}
		o := otherTaxYears[y]
		// The law ties the separate-return amounts to half the joint ones and
		// the 28% subtraction to 2% of the breakpoint.
		if o.AMTExemption.V.MFS*2 != o.AMTExemption.V.MFJ || o.AMTBreakpoint.V.MFS*2 != o.AMTBreakpoint.V.MFJ ||
			o.AMTSubtraction.V.Single*50 != o.AMTBreakpoint.V.Single || o.AMTPhaseOutStart.V.Single*2 != o.AMTPhaseOutStart.V.MFJ {
			t.Errorf("%d: AMT amounts are not consistent", y)
		}
	}
	if _, err := FormAmounts(2024); err == nil {
		t.Error("FormAmounts(2024) did not fail")
	}
}

// The input keeps its JSON field names (the workpaper writes them).
func TestOtherTaxFormsJSON(t *testing.T) {
	in := OtherTaxForms{AMT: AMTItems{ISOSpread: Dollars(1), MFSAddBack25: true}, NIIT: NIITItems{OwnStateTaxShare: true},
		Medicare: MedicareItems{RRTA: []RRTAItems{{Owner: Spouse}}},
		IRAs:     []IRAFacts{{Owner: Taxpayer, Conversions: []ConversionYear{{Year: 2024}}, RMDCorrected: true}},
		Payouts:  []PayoutFacts{{Index: 2, ExceptionCode: "09"}}}
	raw, err := json.Marshal(in)
	if err != nil {
		t.Fatal(err)
	}
	for _, k := range []string{`"amt"`, `"isoSpread"`, `"mfsAddBack25":true`, `"niit"`, `"ownStateTaxShare":true`, `"medicare"`, `"rrta"`, `"iras"`, `"conversions"`,
		`"rmdCorrected":true`, `"payouts"`, `"exceptionCode":"09"`, `"yearEndValue"`, `"priorYearEndValue"`, `"convertedToRoth"`} {
		if !strings.Contains(string(raw), k) {
			t.Errorf("JSON lacks %s: %s", k, raw)
		}
	}
	var back OtherTaxForms
	if err := json.Unmarshal(raw, &back); err != nil || back.Payouts[0].Index != 2 || back.IRAs[0].Conversions[0].Year != 2024 {
		t.Errorf("round trip: %+v, %v", back, err)
	}
	full, _ := json.Marshal(Input{Year: 2026, FilingStatus: "single"})
	if !strings.Contains(string(full), `"otherTaxForms":{`) {
		t.Error("Input JSON lacks otherTaxForms")
	}
}

// Many varied households with the inputs of these forms (a fixed seed):
// no error, complete explanations, the rules every return keeps, and one run
// well under 50 ms.
func TestOtherTaxRandom(t *testing.T) {
	rng := rand.New(rand.NewPCG(2026, 1101))
	amt := func(max int64) Amount {
		if rng.IntN(3) == 0 {
			return Amount{}
		}
		return Cents(rng.Int64N(max * 100))
	}
	statuses := []string{"single", "mfj", "mfs", "hoh", "qss"}
	var slowest time.Duration
	var slowIn Input
	for i := 0; i < 300; i++ {
		year := 2025 + rng.IntN(3)
		st := statuses[rng.IntN(len(statuses))]
		in := Input{Year: year, FilingStatus: st, Taxpayer: person(fmt.Sprintf("%d-%02d-10", 1945+rng.IntN(60), 1+rng.IntN(12)))}
		owners := []Owner{Taxpayer}
		if st == "mfj" {
			in.Spouse = personP(fmt.Sprintf("%d-04-01", 1945+rng.IntN(60)))
			owners = append(owners, Spouse)
		}
		if st == "hoh" || st == "qss" {
			in.Dependents = []Dependent{child("2016-01-01")}
		}
		for j := 0; j < 1+rng.IntN(3); j++ {
			o := owners[rng.IntN(len(owners))]
			w := w2(o, rng.Int64N(500000))
			w.EIN = fmt.Sprintf("%02d-0000000", 10+rng.IntN(5))
			w.MedicareWages = w.Wages
			w.MedicareTax = Cents(w.Wages.Cents * 145 / 10000)
			w.SSTax = Cents(min64(w.Wages.Cents*62/1000, 1143900))
			w.FedWithheld = amt(80000)
			w.RetirementPlan = rng.IntN(2) == 0
			in.W2s = append(in.W2s, w)
		}
		in.Interest = []Interest{{Payer: "Bank", Interest: amt(20000), PrivateActivity: amt(3000)}}
		in.Dividends = []Dividends{{Payer: "Fund", Ordinary: Dollars(20000), Qualified: amt(20000)}}
		in.Sales = []Sale{{Description: "Lot", Acquired: "01/02/2020", Sold: "06/01/2026", Proceeds: amt(80000), Basis: amt(80000), LongTerm: rng.IntN(2) == 0, Form1099: "B", BasisReported: true}}
		codes := []string{"7", "1", "2", "S", "G", "J", "T", "Q", "4", "81", "P1", "J8", "JP"}
		for j := 0; j < rng.IntN(4); j++ {
			c := codes[rng.IntN(len(codes))]
			r := Retirement{Owner: owners[rng.IntN(len(owners))], Payer: fmt.Sprintf("Payer %d", j), Gross: Dollars(1000 + rng.Int64N(40000)), Codes: c, IRA: !strings.ContainsAny(c, "JTQ") && rng.IntN(4) != 0}
			r.Taxable = r.Gross
			if strings.ContainsAny(c, "8P") {
				// A contribution taken back: box 2a holds the earnings.
				r.Taxable = Cents(r.Gross.Cents / 50)
			}
			if r.IRA && c != "G" && rng.IntN(5) == 0 {
				r.QCD = Dollars(r.Gross.Cents / 400)
			}
			in.Retirement = append(in.Retirement, r)
			px := PayoutFacts{Index: len(in.Retirement) - 1}
			if r.IRA && c != "G" && rng.IntN(3) == 0 {
				px.ConvertedToRoth = Dollars(r.Gross.Cents / 200)
			}
			if c == "1" && rng.IntN(2) == 0 {
				if r.IRA {
					px.ExceptionCode = []string{"02", "03", "05", "08", "09", "23"}[rng.IntN(6)]
				} else {
					px.ExceptionCode = []string{"01", "02", "03", "05"}[rng.IntN(4)]
				}
				px.ExceptionAmount = amt(10000)
			}
			in.OtherTaxForms.Payouts = append(in.OtherTaxForms.Payouts, px)
		}
		for _, o := range owners {
			if rng.IntN(2) == 0 {
				in.Adjustments.IRA = append(in.Adjustments.IRA, IRAContribution{Owner: o, Traditional: amt(9000), Roth: amt(8000)})
			}
			if rng.IntN(2) == 0 {
				in.OtherTaxForms.IRAs = append(in.OtherTaxForms.IRAs, IRAFacts{Owner: o, Basis: amt(30000), YearEndValue: amt(400000),
					RothBasis: amt(20000), RothConversionBasis: amt(30000), PriorYearEndValue: amt(600000), PriorExcessTraditional: amt(2000),
					PriorExcessRoth: amt(2000), RothValue: amt(50000), FirstRothYear: []int{0, 2012, 2024}[rng.IntN(3)],
					Conversions: []ConversionYear{{Year: year - 2, Taxable: amt(10000), Nontaxable: amt(2000)}}})
			}
		}
		if rng.IntN(3) == 0 {
			in.OtherTaxForms.AMT = AMTItems{ISOSpread: amt(300000), GainLongTerm: Cents(-rng.Int64N(5000000)), Lines: []LineAmount{{Line: "2l", Amount: amt(5000)}}}
		}
		if rng.IntN(3) == 0 {
			in.Itemized = ItemizedItems{StateLocalIncomeTax: amt(40000), RealEstateTax: amt(15000), InvestmentInterest: amt(8000),
				Mortgages: []Mortgage{{Lender: "Bank", Interest: amt(30000), AverageBalance: Dollars(500000)}}, Charity: CharityItems{Cash50: amt(30000)}}
		}
		start := time.Now()
		res, err := Compute(in)
		if d := time.Since(start); d > slowest {
			slowest, slowIn = d, in
		}
		name := fmt.Sprintf("household %d (%d %s)", i, year, st)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		checkExplained(t, name, res)
		f1040 := res.Form("f1040")
		if f := res.Form("f6251"); f != nil && f.Lines["11"] != res.Form("f1040s2").Lines["2"] {
			t.Errorf("%s: Form 6251 line 11 %d, Schedule 2 line 2 %d", name, f.Lines["11"], res.Form("f1040s2").Lines["2"])
		}
		if f1040.Lines["4b"] < 0 || (f1040.Lines["4a"] != 0 && f1040.Lines["4b"] > f1040.Lines["4a"]) {
			t.Errorf("%s: line 4a %d, 4b %d", name, f1040.Lines["4a"], f1040.Lines["4b"])
		}
		for _, f := range res.FormsOf("f8606") {
			for _, k := range []string{"14", "15c", "18", "25c"} {
				if f.Lines[k] < 0 {
					t.Errorf("%s: Form 8606 (%s) line %s = %d", name, f.Owner, k, f.Lines[k])
				}
			}
		}
		for _, f := range res.FormsOf("f5329") {
			if f.Lines["2"] > f.Lines["1"] || f.Lines["4"] < 0 {
				t.Errorf("%s: Form 5329 (%s) lines 1 %d, 2 %d, 4 %d", name, f.Owner, f.Lines["1"], f.Lines["2"], f.Lines["4"])
			}
		}
		// The 10% tax goes on Schedule 2 either from Form 5329 or by the
		// shortcut with its box checked, never both.
		if s := res.Form("f1040s2"); s != nil && attached(res, "f5329") && (s.Checks["5.no_5329"] || s.Checks["8.no_5329"]) {
			t.Errorf("%s: the no-Form-5329 box is checked with Form 5329 attached", name)
		}
		if s := res.Summary; s.Payments-s.TotalTax != s.Overpaid-s.AmountOwed {
			t.Errorf("%s: payments and total tax do not match the result", name)
		}
	}
	if slowest > 50*time.Millisecond {
		// A busy machine can stall one run: time that household again and
		// keep its best of five runs, so only a return that is slow every
		// time fails.
		for j := 0; j < 5; j++ {
			start := time.Now()
			if _, err := Compute(slowIn); err != nil {
				t.Fatal(err)
			}
			slowest = min(slowest, time.Since(start))
		}
	}
	if slowest > 50*time.Millisecond {
		t.Errorf("the slowest return took %v", slowest)
	}
	t.Logf("slowest return: %v", slowest)
}

// Document box references reach the explanations of these forms, so the
// screens can light the boxes behind a line.
func TestOtherTaxTraces(t *testing.T) {
	payout := iraOut(20000, "1")
	payout.Gross = payout.Gross.From("doc:r1/box1")
	w := W2{Owner: Taxpayer, Employer: "Bank", Wages: Dollars(260000), MedicareWages: Dollars(260000).From("doc:w2/box5"), MedicareTax: Dollars(4310).From("doc:w2/box6")}
	res := mustCompute(t, Input{Year: 2026, FilingStatus: "single", Taxpayer: person("1980-01-01"), W2s: []W2{w}, Retirement: []Retirement{payout},
		Interest:      []Interest{{Payer: "Muni fund", TaxExempt: Dollars(900), PrivateActivity: Dollars(900).From("doc:int/box9")}},
		OtherTaxForms: OtherTaxForms{IRAs: []IRAFacts{{Owner: Taxpayer, Basis: Dollars(5000).From("doc:prior/8606-14"), YearEndValue: Dollars(80000)}}}})
	has := func(form, line, src string) {
		t.Helper()
		f := formOf(res, form, Taxpayer)
		if f == nil {
			f = res.Form(form)
		}
		if f == nil {
			f = unused(res, form)
		}
		if f == nil {
			t.Fatalf("%s missing", form)
		}
		for _, x := range f.Explain[line].Inputs {
			if x.Src == src {
				return
			}
		}
		t.Errorf("%s line %s does not trace to %s: %+v", form, line, src, f.Explain[line].Inputs)
	}
	has("f8606", "7", "doc:r1/box1")
	has("f8606", "2", "doc:prior/8606-14")
	has("f5329", "1", "doc:r1/box1")
	has("f8959", "1", "doc:w2/box5")
	has("f8959", "19", "doc:w2/box6")
	has("f6251", "2g", "doc:int/box9")
}

// Lines worked out from other lines list them, so the explanation can lead
// from a total back to its parts (Form 6251 lines 4, 5 and Part III; Form
// 5329 line 53b with its payouts).
func TestOtherTaxLineInputs(t *testing.T) {
	lineIn := func(f *Form, line, ref string) bool {
		for _, x := range f.Explain[line].Inputs {
			if x.Line == ref {
				return true
			}
		}
		return false
	}
	// 2026 single: wages 560,000, qualified dividends 10,000 and stock
	// options 100,000. Line 4 lists lines 1b, 2a and 2i; line 5 the
	// exemption worksheet (income over the phase-out start); Part III its
	// lines, and line 20 the regular tax worksheet.
	res := mustCompute(t, Input{Year: 2026, FilingStatus: "single", Taxpayer: person("1980-01-01"), W2s: []W2{w2(Taxpayer, 560000)},
		Dividends:     []Dividends{{Payer: "Fund", Ordinary: Dollars(10000), Qualified: Dollars(10000)}},
		OtherTaxForms: OtherTaxForms{AMT: AMTItems{ISOSpread: Dollars(100000)}}})
	f := res.Form("f6251")
	if f == nil {
		t.Fatal("Form 6251 not attached")
	}
	for line, refs := range map[string][]string{"4": {"f6251:1b", "f6251:2a", "f6251:2i"}, "5": {"f6251:ws.exemption.6"},
		"16": {"f6251:12", "f6251:15"}, "38": {"f6251:18", "f6251:31"}, "40": {"f6251:38", "f6251:39"}, "20": {"f1040:ws.qdcg.5"}} {
		for _, ref := range refs {
			if !lineIn(f, line, ref) {
				t.Errorf("Form 6251 line %s does not list %s: %+v", line, ref, f.Explain[line].Inputs)
			}
		}
	}
	// A missed required distribution: line 53b lists the payout it counts.
	payout := Retirement{Payer: "IRA", Gross: Dollars(15000).From("doc:r9/box1"), Taxable: Dollars(15000), Codes: "7", IRA: true}
	res = mustCompute(t, Input{Year: 2026, FilingStatus: "single", Taxpayer: person("1951-05-01"), Retirement: []Retirement{payout},
		OtherTaxForms: OtherTaxForms{IRAs: []IRAFacts{{Owner: Taxpayer, PriorYearEndValue: Dollars(500000)}}}})
	f = formOf(res, "f5329", Taxpayer)
	if f == nil || len(f.Explain["53b"].Inputs) != 1 || f.Explain["53b"].Inputs[0].Src != "doc:r9/box1" {
		t.Errorf("Form 5329 line 53b inputs = %+v", f)
	}
}

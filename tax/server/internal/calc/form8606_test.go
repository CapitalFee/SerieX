package calc

import "testing"

// formOf returns the attached instance of a per-person form.
func formOf(res *Result, form string, o Owner) *Form {
	for _, f := range res.FormsOf(form) {
		if f.Owner == string(o) {
			return f
		}
	}
	return nil
}

func expectOwned(t *testing.T, res *Result, form string, o Owner, want map[string]int64) {
	t.Helper()
	f := formOf(res, form, o)
	if f == nil {
		t.Errorf("%s of %s is not attached; want lines %v", form, o, want)
		return
	}
	for k, v := range want {
		if got := f.Lines[k]; got != v {
			t.Errorf("%s (%s) line %s = %d, want %d", form, o, k, got, v)
		}
	}
}

func iraOut(gross int64, codes string) Retirement {
	return Retirement{Payer: "IRA custodian", Gross: Dollars(gross), Taxable: Dollars(gross), TaxableNotDetermined: true, Codes: codes, IRA: true}
}

// Form 8606 Part I, the pro-rata rule (othertaxes research example 8606-1).
func TestForm8606ProRata(t *testing.T) {
	// 2025: basis 20,000 from earlier years; no contributions; value on
	// December 31 180,000; payout 20,000 at 65 (code 7). 3 = 5 = 20,000; 9 =
	// 200,000; 10 = 0.100; 12 = 2,000; 13 = 2,000; 14 = 18,000; 15a = 15c =
	// 18,000. Form 1040 line 4a 20,000, line 4b 18,000.
	in := Input{Year: 2025, FilingStatus: "single", Taxpayer: person("1960-01-01"),
		Retirement:    []Retirement{iraOut(20000, "7")},
		OtherTaxForms: OtherTaxForms{IRAs: []IRAFacts{{Owner: Taxpayer, Basis: Dollars(20000), YearEndValue: Dollars(180000)}}}}
	res := mustCompute(t, in)
	expectOwned(t, res, "f8606", Taxpayer, map[string]int64{"1": 0, "2": 20000, "3": 20000, "4": 0, "5": 20000, "6": 180000, "7": 20000, "8": 0, "9": 200000, "ws.ratio": 100,
		"11": 0, "12": 2000, "13": 2000, "14": 18000, "15a": 18000, "15c": 18000})
	if f := formOf(res, "f8606", Taxpayer); f.Text["10.whole"] != "0" || f.Text["10.decimal"] != "100" {
		t.Errorf("line 10 = %q.%q", f.Text["10.whole"], f.Text["10.decimal"])
	}
	expect(t, res, "f1040", map[string]int64{"4a": 20000, "4b": 18000})

	// The same payout at 50 with code 1: the 10% tax applies to the taxable
	// 18,000 only, so Form 5329 is needed (the shortcut would tax 20,000):
	// line 1 = 18,000; line 4 = 1,800 (2025 Schedule 2 line 8).
	in.Taxpayer = person("1975-01-01")
	in.Retirement = []Retirement{iraOut(20000, "1")}
	res = mustCompute(t, in)
	expectOwned(t, res, "f5329", Taxpayer, map[string]int64{"1": 18000, "3": 18000, "4": 1800})
	expect(t, res, "f1040s2", map[string]int64{"8": 1800})
	if res.Form("f1040s2").Checks["8.no_5329"] {
		t.Error("the no-Form-5329 box is checked although Form 5329 is attached")
	}
}

// Roth conversions: the "backdoor" Roth with other IRA money (othertaxes
// research example 8606-2) and the Pub. 590-B (2025) Rose Green example of
// Worksheet 1-1.
func TestForm8606Conversions(t *testing.T) {
	// 2026 single, covered by a workplace plan, wages 200,000 (no IRA
	// deduction at that income): a 7,500 nondeductible contribution
	// converted the same year; a rollover IRA worth 142,500 on December 31.
	// Worksheet 1-1 (the contribution may not be deductible): 3 = 7,500; 4
	// = 142,500; 5 = 7,500; 6 = 150,000; 7 = 0.050; 8 = 375; 9 = 7,125; 10
	// = 7,125 (all converted); 11 = 0. Form 8606: 1 = 7,500 (deduction 0);
	// 3 = 5 = 7,500, at least line 8 of the worksheet, so lines 6-12 stay
	// blank: 13 = 375; 14 = 7,125; 16 = 7,500; 17 = 375; 18 = 7,125. Line 4a
	// 7,500; line 4b 7,125.
	w := w2(Taxpayer, 200000)
	w.RetirementPlan = true
	in := Input{Year: 2026, FilingStatus: "single", Taxpayer: person("1980-01-01"), W2s: []W2{w},
		Adjustments:   AdjustmentItems{IRA: []IRAContribution{{Owner: Taxpayer, Traditional: Dollars(7500)}}},
		Retirement:    []Retirement{iraOut(7500, "2")},
		OtherTaxForms: OtherTaxForms{IRAs: []IRAFacts{{Owner: Taxpayer, YearEndValue: Dollars(142500)}}, Payouts: []PayoutFacts{{Index: 0, ConvertedToRoth: Dollars(7500)}}}}
	res := mustCompute(t, in)
	expect(t, res, "f1040s1", map[string]int64{"20": 0})
	expectOwned(t, res, "f8606", Taxpayer, map[string]int64{"1": 7500, "2": 0, "3": 7500, "5": 7500, "6": 0, "9": 0, "13": 375, "14": 7125, "16": 7500, "17": 375, "18": 7125,
		"ws.590b.3": 7500, "ws.590b.4": 142500, "ws.590b.5": 7500, "ws.590b.6": 150000, "ws.590b.7": 50, "ws.590b.8": 375, "ws.590b.9": 7125, "ws.590b.10": 7125, "ws.590b.11": 0})
	expect(t, res, "f1040", map[string]int64{"4a": 7500, "4b": 7125})
	// No other IRA money: the ratio is 1.000 and nothing is taxed.
	in.OtherTaxForms.IRAs[0].YearEndValue = Dollars(0)
	res = mustCompute(t, in)
	expectOwned(t, res, "f8606", Taxpayer, map[string]int64{"1": 7500, "13": 7500, "14": 0, "16": 7500, "17": 7500, "18": 0})
	expect(t, res, "f1040", map[string]int64{"4a": 7500, "4b": 0})

	// 30,000 converted with no after-tax money: all of it is taxable (Form
	// 8606 line 18), and line 4a still shows the total (Instructions for
	// Form 1040, lines 4a and 4b, exception 2, item 3).
	res = mustCompute(t, Input{Year: 2026, FilingStatus: "single", Taxpayer: person("1980-01-01"), W2s: []W2{w2(Taxpayer, 90000)},
		Retirement:    []Retirement{iraOut(30000, "2")},
		OtherTaxForms: OtherTaxForms{Payouts: []PayoutFacts{{Index: 0, ConvertedToRoth: Dollars(30000)}}}})
	expectOwned(t, res, "f8606", Taxpayer, map[string]int64{"16": 30000, "17": 0, "18": 30000})
	expect(t, res, "f1040", map[string]int64{"4a": 30000, "4b": 30000})

	// Rose Green, 2025: basis 300; a 2,000 contribution that may be partly
	// deductible; 5,000 converted; IRAs worth 20,000 on December 31. Wages
	// 82,320 with a workplace plan. Worksheet 1-1 (Pub. 590-B, illustrated):
	// 1 = 300; 2 = 2,000; 3 = 2,300; 4 = 20,000; 5 = 5,000; 6 = 25,000; 7 =
	// 0.092; 8 = 460; 9 = 4,540; 10 = 4,540; 11 = 0. The income for the IRA
	// limit is 82,320 + 4,540 = 86,860: 89,000 - 86,860 = 2,140 x 7,000 /
	// 10,000 = 1,498, raised to 1,500: deduction 1,500, so line 1 = 500, as
	// in the illustrated Form 8606: 2 = 300; 3 = 800; 5 = 800 (at least
	// 460): 13 = 460; 14 = 340; 16 = 5,000; 17 = 460; 18 = 4,540.
	rw := w2(Taxpayer, 82320)
	rw.RetirementPlan = true
	res = mustCompute(t, Input{Year: 2025, FilingStatus: "single", Taxpayer: person("1980-01-01"), W2s: []W2{rw},
		Adjustments: AdjustmentItems{IRA: []IRAContribution{{Owner: Taxpayer, Traditional: Dollars(2000)}}},
		Retirement:  []Retirement{iraOut(5000, "7")},
		OtherTaxForms: OtherTaxForms{IRAs: []IRAFacts{{Owner: Taxpayer, Basis: Dollars(300), YearEndValue: Dollars(20000)}},
			Payouts: []PayoutFacts{{Index: 0, ConvertedToRoth: Dollars(5000)}}}})
	expect(t, res, "f1040", map[string]int64{"ws.ira.5": 86860, "ws.ira.you.6": 2140, "ws.ira.you.12": 1500, "4a": 5000, "4b": 4540})
	expect(t, res, "f1040s1", map[string]int64{"20": 1500})
	expectOwned(t, res, "f8606", Taxpayer, map[string]int64{"ws.590b.1": 300, "ws.590b.2": 2000, "ws.590b.3": 2300, "ws.590b.4": 20000, "ws.590b.5": 5000,
		"ws.590b.6": 25000, "ws.590b.7": 92, "ws.590b.8": 460, "ws.590b.9": 4540, "ws.590b.10": 4540, "ws.590b.11": 0,
		"1": 500, "2": 300, "3": 800, "4": 0, "5": 800, "13": 460, "14": 340, "16": 5000, "17": 460, "18": 4540})
}

// Pub. 590-B steps 5 to 8: when Form 8606 line 5 is at least Worksheet 1-1
// line 8, lines 6 to 12 stay blank, line 13 takes worksheet line 8 and line
// 15a worksheet line 11 (line 9 when nothing was converted).
func TestForm8606WorksheetSteps(t *testing.T) {
	// 2026 single, 60, covered by a workplace plan, wages 120,000 (over the
	// 81,000-91,000 range: no IRA deduction); 7,500 put into a traditional
	// IRA; basis 2,000 from earlier years; a 10,000 payout (code 7); IRAs
	// worth 90,500 on December 31. Worksheet 1-1: 1 = 2,000; 2 = 7,500; 3 =
	// 9,500; 4 = 90,500; 5 = 10,000; 6 = 100,500; 7 = 9,500 / 100,500 =
	// 0.095; 8 = 950; 9 = 9,050; 10 = 0; 11 = 9,050. Form 8606: 1 = 7,500; 2
	// = 2,000; 3 = 5 = 9,500 (at least 950); 13 = 950; 14 = 8,550; 15a = 15c
	// = 9,050. Line 4a 10,000; line 4b 9,050.
	w := w2(Taxpayer, 120000)
	w.RetirementPlan = true
	res := mustCompute(t, Input{Year: 2026, FilingStatus: "single", Taxpayer: person("1966-01-01"), W2s: []W2{w},
		Adjustments:   AdjustmentItems{IRA: []IRAContribution{{Owner: Taxpayer, Traditional: Dollars(7500)}}},
		Retirement:    []Retirement{iraOut(10000, "7")},
		OtherTaxForms: OtherTaxForms{IRAs: []IRAFacts{{Owner: Taxpayer, Basis: Dollars(2000), YearEndValue: Dollars(90500)}}}})
	expect(t, res, "f1040s1", map[string]int64{"20": 0})
	expectOwned(t, res, "f8606", Taxpayer, map[string]int64{"1": 7500, "2": 2000, "3": 9500, "4": 0, "5": 9500, "13": 950, "14": 8550, "15a": 9050, "15c": 9050,
		"ws.590b.3": 9500, "ws.590b.6": 100500, "ws.590b.7": 95, "ws.590b.8": 950, "ws.590b.9": 9050, "ws.590b.11": 9050})
	expect(t, res, "f1040", map[string]int64{"4a": 10000, "4b": 9050, "11a": 129050})
	f := formOf(res, "f8606", Taxpayer)
	if f == nil {
		t.Fatal("Form 8606 not attached")
	}
	for _, k := range []string{"6", "7", "8", "9", "11", "12", "ws.ratio"} {
		if _, ok := f.Lines[k]; ok {
			t.Errorf("line %s is filled although Pub. 590-B step 5 leaves lines 6 to 12 blank", k)
		}
	}
	if in := f.Explain["15a"].Inputs; len(in) != 1 || in[0].Line != "f8606:ws.590b.11" || in[0].Cents != 905000 {
		t.Errorf("line 15a inputs = %+v", in)
	}
}

// Pub. 590-B step 4: when Form 8606 line 5 is below Worksheet 1-1 line 8,
// the form is completed in full and its taxable amount replaces the
// worksheet's, after the IRA deduction used the worksheet's.
func TestForm8606WorksheetStep4(t *testing.T) {
	// 2025 single, 60, covered by a plan, wages 60,000; contribution 7,000
	// (limit 8,000 at 50 or older); the whole IRA (no basis) paid out:
	// 10,000; nothing left on December 31. Worksheet 1-1: 3 = 7,000; 5 =
	// 10,000; 6 = 10,000; 7 = 0.700; 8 = 7,000; 9 = 11 = 3,000: the IRA
	// limit uses income 63,000 (under 79,000): deduction 7,000, so line 1 =
	// 0 and line 5 = 0, below 7,000. Form 8606 in full has no basis: all
	// 10,000 is taxable, and no Form 8606 is needed. Line 4b = 10,000; line
	// 9 = 70,000; AGI = 63,000.
	w := w2(Taxpayer, 60000)
	w.RetirementPlan = true
	res := mustCompute(t, Input{Year: 2025, FilingStatus: "single", Taxpayer: person("1965-01-01"), W2s: []W2{w},
		Adjustments: AdjustmentItems{IRA: []IRAContribution{{Owner: Taxpayer, Traditional: Dollars(7000)}}},
		Retirement:  []Retirement{iraOut(10000, "7")}})
	expect(t, res, "f1040", map[string]int64{"ws.ira.5": 63000, "4b": 10000, "9": 70000, "10": 7000, "11a": 63000})
	if attached(res, "f8606") {
		t.Error("Form 8606 attached without basis or nondeductible contributions")
	}
	if _, ok := res.Form("f1040").Lines["4a"]; ok {
		t.Error("line 4a shown although the whole payout is taxable")
	}
}

// Form 8606 Part III and the Form 5329 recapture of recent conversions.
func TestForm8606Roth(t *testing.T) {
	// Research example 8606-3, 2026, 45: regular Roth contributions 30,000;
	// a 2023 conversion of 40,000, all taxed then; payout 50,000 (code J).
	// 19 = 21 = 50,000; 22 = 30,000; 23 = 20,000; 24 = 40,000; 25a = 0: not
	// taxable. The 20,000 comes from the taxed part of the 2023 conversion,
	// inside 2022-2026: Form 5329 line 1 = 20,000; tax 2,000 (2026
	// Schedule 2 line 5).
	res := mustCompute(t, Input{Year: 2026, FilingStatus: "single", Taxpayer: person("1981-01-01"), W2s: []W2{w2(Taxpayer, 80000)},
		Retirement: []Retirement{{Payer: "Roth IRA", Gross: Dollars(50000), TaxableNotDetermined: true, Codes: "J"}},
		OtherTaxForms: OtherTaxForms{IRAs: []IRAFacts{{Owner: Taxpayer, RothBasis: Dollars(30000), RothConversionBasis: Dollars(40000),
			Conversions: []ConversionYear{{Year: 2023, Taxable: Dollars(40000)}}}}}})
	expectOwned(t, res, "f8606", Taxpayer, map[string]int64{"19": 50000, "21": 50000, "22": 30000, "23": 20000, "24": 40000, "25a": 0, "25c": 0})
	expect(t, res, "f1040", map[string]int64{"4a": 50000, "4b": 0, "5a": 0, "5b": 0})
	expectOwned(t, res, "f5329", Taxpayer, map[string]int64{"1": 20000, "3": 20000, "4": 2000})
	expect(t, res, "f1040s2", map[string]int64{"5": 2000})

	// The example of the 2026 draft Instructions for Form 5329 (line 1):
	// conversions 20,000 in 2022 (5,000 not taxed, 15,000 taxed) and 10,000
	// in 2023 (3,000 and 7,000); Roth contributions 4,000; a 33,000 payout
	// at 53. 22 = 4,000; 23 = 29,000; 24 = 30,000; 25a = 0. The 29,000 goes
	// to 2022's taxed 15,000, its 5,000, 2023's taxed 7,000 and 2,000 of its
	// 3,000: line 1 = 15,000 + 7,000 = 22,000; tax 2,200.
	res = mustCompute(t, Input{Year: 2026, FilingStatus: "single", Taxpayer: person("1973-02-01"), W2s: []W2{w2(Taxpayer, 80000)},
		Retirement: []Retirement{{Payer: "Roth IRA", Gross: Dollars(33000), Codes: "J"}},
		OtherTaxForms: OtherTaxForms{IRAs: []IRAFacts{{Owner: Taxpayer, RothBasis: Dollars(4000), RothConversionBasis: Dollars(30000),
			Conversions: []ConversionYear{{Year: 2022, Taxable: Dollars(15000), Nontaxable: Dollars(5000)}, {Year: 2023, Taxable: Dollars(7000), Nontaxable: Dollars(3000)}}}}}})
	expectOwned(t, res, "f8606", Taxpayer, map[string]int64{"19": 33000, "22": 4000, "23": 29000, "24": 30000, "25a": 0})
	expectOwned(t, res, "f5329", Taxpayer, map[string]int64{"1": 22000, "4": 2200})

	// Earnings come out last and are taxed: contributions 10,000, no
	// conversions, payout 12,000 at 40: 23 = 2,000; 24 = 0; 25a = 25c =
	// 2,000 on line 4b; Form 5329 line 1 = 2,000; tax 200.
	res = mustCompute(t, Input{Year: 2026, FilingStatus: "single", Taxpayer: person("1986-01-01"), W2s: []W2{w2(Taxpayer, 50000)},
		Retirement:    []Retirement{{Payer: "Roth IRA", Gross: Dollars(12000), Codes: "J"}},
		OtherTaxForms: OtherTaxForms{IRAs: []IRAFacts{{Owner: Taxpayer, RothBasis: Dollars(10000)}}}})
	expectOwned(t, res, "f8606", Taxpayer, map[string]int64{"19": 12000, "22": 10000, "23": 2000, "24": 0, "25a": 2000, "25c": 2000})
	expect(t, res, "f1040", map[string]int64{"4a": 12000, "4b": 2000})
	expectOwned(t, res, "f5329", Taxpayer, map[string]int64{"1": 2000, "4": 200})

	// Code T after the five-year period (first Roth year 2015): a qualified
	// distribution, not on Form 8606. Before it is met (first year 2023):
	// Part III, covered by the contribution basis.
	in := Input{Year: 2026, FilingStatus: "single", Taxpayer: person("1960-01-01"),
		Retirement:    []Retirement{{Payer: "Roth IRA", Gross: Dollars(9000), Codes: "T"}},
		OtherTaxForms: OtherTaxForms{IRAs: []IRAFacts{{Owner: Taxpayer, RothBasis: Dollars(20000), FirstRothYear: 2015}}}}
	res = mustCompute(t, in)
	if attached(res, "f8606") {
		t.Error("Form 8606 attached for a qualified Roth distribution")
	}
	expect(t, res, "f1040", map[string]int64{"4a": 9000, "4b": 0})
	in.OtherTaxForms.IRAs[0].FirstRothYear = 2023
	res = mustCompute(t, in)
	expectOwned(t, res, "f8606", Taxpayer, map[string]int64{"19": 9000, "22": 20000, "23": 0})
	if attached(res, "f5329") {
		t.Error("Form 5329 attached for a code T payout")
	}
}

// A Roth IRA contribution taken back with its earnings by the due date
// (codes J8; JP when it was last year's) is treated as never made: it is not
// on Form 8606 line 19 or 22, its earnings (box 2a) are income in the year of
// the contribution, and exception 21 keeps the 10% tax off them
// (Instructions for Form 8606, "Return of IRA Contributions" and line 19,
// item 3; Instructions for Form 5329, line 23).
func TestForm8606ReturnedRoth(t *testing.T) {
	back := func(codes string) Retirement {
		return Retirement{Payer: "Roth IRA", Gross: Dollars(7600), Taxable: Dollars(100), Codes: codes}
	}
	// 2026 single, 40, wages 200,000 (over the Roth income limit).
	base := func(contributed, withdrawn int64, payouts ...Retirement) Input {
		in := Input{Year: 2026, FilingStatus: "single", Taxpayer: person("1986-01-01"), W2s: []W2{w2(Taxpayer, 200000)}, Retirement: payouts,
			OtherTaxForms: OtherTaxForms{IRAs: []IRAFacts{{Owner: Taxpayer, ExcessRothWithdrawn: Dollars(withdrawn), RothValue: Dollars(20000)}}}}
		if contributed > 0 {
			in.Adjustments.IRA = []IRAContribution{{Owner: Taxpayer, Roth: Dollars(contributed)}}
		}
		return in
	}
	// 7,500 put in and taken back with 100 of earnings (codes J8, box 1
	// 7,600, box 2a 100), with or without the contribution and the return
	// entered: line 4a = 7,600, 4b = 100; no Form 8606; Form 5329 lines 1 =
	// 2 = 100 with exception 21, no tax and no excess contribution.
	for _, c := range []struct {
		name                   string
		contributed, withdrawn int64
	}{{"entered", 7500, 7500}, {"not listed", 0, 0}, {"return only on the 1099-R", 7500, 0}} {
		res := mustCompute(t, base(c.contributed, c.withdrawn, back("J8")))
		expect(t, res, "f1040", map[string]int64{"4a": 7600, "4b": 100})
		if attached(res, "f8606") {
			t.Errorf("%s: Form 8606 attached for a returned contribution", c.name)
		}
		expectOwned(t, res, "f5329", Taxpayer, map[string]int64{"1": 100, "2": 100, "3": 0, "4": 0, "23": 0, "24": 0, "25": 0})
		if f := formOf(res, "f5329", Taxpayer); f == nil || f.Text["2.exception"] != "21" || f.Explain["1"].Inputs[0].Cents != 10000 {
			t.Errorf("%s: Form 5329 = %+v", c.name, f)
		}
		expect(t, res, "f1040s2", map[string]int64{"5": 0, "18": 0})
	}

	// Codes JP: last year's contribution, taken back this year. Its earnings
	// belong on last year's return: line 4a = 7,600 (exception 2, item 4),
	// 4b = 0, no Form 5329 or 8606, and a note.
	res := mustCompute(t, base(0, 0, back("JP")))
	expect(t, res, "f1040", map[string]int64{"4a": 7600, "4b": 0})
	if attached(res, "f5329") || attached(res, "f8606") {
		t.Error("codes JP: Form 5329 or 8606 attached")
	}
	if !hasNote(res, "(code P) returns an excess contribution") {
		t.Error("codes JP: missing the note on last year's earnings")
	}

	// With an early Roth payout of 12,000 and 10,000 of contributions from
	// earlier years: Form 8606 line 19 = 12,000 (not the 7,600 taken back);
	// 22 = 10,000 (this year's 7,500 was taken back); 23 = 25a = 25c =
	// 2,000. Line 4b = 2,000 + 100 = 2,100. Form 5329: line 1 = 2,000 + 100;
	// 2 = 100 (exception 21); 3 = 2,000; tax 200.
	in := base(7500, 7500, back("J8"), Retirement{Payer: "Roth IRA 2", Gross: Dollars(12000), Codes: "J"})
	in.OtherTaxForms.IRAs[0].RothBasis = Dollars(10000)
	res = mustCompute(t, in)
	expectOwned(t, res, "f8606", Taxpayer, map[string]int64{"19": 12000, "21": 12000, "22": 10000, "23": 2000, "25a": 2000, "25c": 2000})
	expect(t, res, "f1040", map[string]int64{"4a": 19600, "4b": 2100})
	expectOwned(t, res, "f5329", Taxpayer, map[string]int64{"1": 2100, "2": 100, "3": 2000, "4": 200})
	if f := formOf(res, "f5329", Taxpayer); f == nil || f.Text["2.exception"] != "21" {
		t.Errorf("Form 5329 = %+v", f)
	}
	expect(t, res, "f1040s2", map[string]int64{"5": 200})

	// A traditional IRA contribution taken back the same way (codes 81) does
	// not count as an excess contribution either: 9,000 put in against the
	// 7,500 limit, 1,500 taken back with 60 of earnings (box 1 1,560, box 2a
	// 60). Line 4b = 60; Form 5329 lines 1 = 2 = 60 (exception 21); line 15
	// = 0 (no 6% tax).
	res = mustCompute(t, Input{Year: 2026, FilingStatus: "single", Taxpayer: person("1986-01-01"), W2s: []W2{w2(Taxpayer, 50000)},
		Adjustments:   AdjustmentItems{IRA: []IRAContribution{{Owner: Taxpayer, Traditional: Dollars(9000)}}},
		Retirement:    []Retirement{{Payer: "IRA custodian", Gross: Dollars(1560), Taxable: Dollars(60), Codes: "81", IRA: true}},
		OtherTaxForms: OtherTaxForms{IRAs: []IRAFacts{{Owner: Taxpayer, YearEndValue: Dollars(20000)}}}})
	expect(t, res, "f1040", map[string]int64{"4a": 1560, "4b": 60})
	expectOwned(t, res, "f5329", Taxpayer, map[string]int64{"1": 60, "2": 60, "4": 0, "15": 0, "17": 0})
	expect(t, res, "f1040s2", map[string]int64{"18": 0})
}

// Qualified charitable distributions, the HSA funding distribution and the
// spouses' separate forms.
func TestForm8606Payouts(t *testing.T) {
	// 2026 single, 72: a 130,000 IRA payout of which 120,000 went to
	// charity. Only 111,000 counts as a qualified charitable distribution
	// (the 2026 limit); line 4b = 130,000 - 111,000 = 19,000.
	res := mustCompute(t, Input{Year: 2026, FilingStatus: "single", Taxpayer: person("1954-01-01"),
		Retirement: []Retirement{{Payer: "IRA", Gross: Dollars(130000), Taxable: Dollars(130000), Codes: "7", IRA: true, QCD: Dollars(120000)}}})
	expect(t, res, "f1040", map[string]int64{"4a": 130000, "4b": 19000})
	if !hasNote(res, "$9,000 of the qualified charitable distributions") {
		t.Error("missing note on the charitable distribution over the limit")
	}
	// At 69 no payout can be a qualified charitable distribution.
	res = mustCompute(t, Input{Year: 2026, FilingStatus: "single", Taxpayer: person("1957-03-01"),
		Retirement: []Retirement{{Payer: "IRA", Gross: Dollars(10000), Taxable: Dollars(10000), Codes: "7", IRA: true, QCD: Dollars(4000)}}})
	expect(t, res, "f1040", map[string]int64{"4b": 10000})

	// A one-time HSA funding distribution of 4,400 out of a 10,000 payout:
	// line 4b = 5,600; line 4c box 3 says HFD.
	res = mustCompute(t, Input{Year: 2026, FilingStatus: "single", Taxpayer: person("1970-01-01"),
		Retirement:    []Retirement{iraOut(10000, "7")},
		OtherTaxForms: OtherTaxForms{Payouts: []PayoutFacts{{Index: 0, HSAFunding: Dollars(4400)}}}})
	expect(t, res, "f1040", map[string]int64{"4a": 10000, "4b": 5600})
	if f := res.Form("f1040"); !f.Checks["4c.other"] || f.Text["4c.other_text"] != "HFD" {
		t.Errorf("line 4c: %v %q", f.Checks, f.Text["4c.other_text"])
	}

	// 2026 joint: each spouse has basis and a payout; each gets a Form 8606.
	// Taxpayer: basis 10,000, payout 10,000, value 90,000: ratio 0.100, 9,000
	// taxable. Spouse: basis 5,000, payout 5,000, value 0: ratio 1.000,
	// nothing taxable (and a note to enter the value). Line 4b = 9,000.
	res = mustCompute(t, Input{Year: 2026, FilingStatus: "mfj", Taxpayer: person("1958-01-01"), Spouse: personP("1959-01-01"),
		Retirement: []Retirement{iraOut(10000, "7"), {Owner: Spouse, Payer: "IRA 2", Gross: Dollars(5000), Taxable: Dollars(5000), Codes: "7", IRA: true}},
		OtherTaxForms: OtherTaxForms{IRAs: []IRAFacts{{Owner: Taxpayer, Basis: Dollars(10000), YearEndValue: Dollars(90000)},
			{Owner: Spouse, Basis: Dollars(5000)}}}})
	expectOwned(t, res, "f8606", Taxpayer, map[string]int64{"7": 10000, "9": 100000, "ws.ratio": 100, "15c": 9000, "14": 9000})
	expectOwned(t, res, "f8606", Spouse, map[string]int64{"7": 5000, "9": 5000, "ws.ratio": 1000, "15c": 0, "14": 0})
	expect(t, res, "f1040", map[string]int64{"4a": 15000, "4b": 9000})
	if !hasNote(res, "counts spouse's traditional IRAs as empty on December 31") {
		t.Error("missing note on the missing year-end value")
	}
}

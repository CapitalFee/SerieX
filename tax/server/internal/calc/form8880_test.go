package calc

import (
	"errors"
	"reflect"
	"strings"
	"testing"
)

func w2Deferral(o Owner, wages int64, code string, amount int64) W2 {
	w := w2(o, wages)
	w.Box12 = []Box12{{Code: code, Amount: Dollars(amount)}}
	return w
}

// Credits research examples SAV-1 and SAV-2 (section 5.5), through the whole
// return.
func TestForm8880Examples(t *testing.T) {
	// SAV-1, 2025 joint, AGI 50,000, each spouse put 3,000 into a 401(k) (W-2
	// box 12 code D). Line 6 = 2,000 each; 7 = 4,000; AGI between 47,500 and
	// 51,000: 0.2; line 10 = 800. Tax: 50,000 - 31,500 = 18,500, middle 18,525
	// x 10% = 1,852.50, so 1,853 = line 11; line 12 = 800.
	in := Input{Year: 2025, FilingStatus: "mfj", Taxpayer: person("1985-01-01"), Spouse: personP("1986-01-01"),
		W2s: []W2{w2Deferral(Taxpayer, 25000, "D", 3000), w2Deferral(Spouse, 25000, "D", 3000)}}
	res := mustCompute(t, in)
	expect(t, res, "f8880", map[string]int64{"1.you": 0, "2.you": 3000, "2.spouse": 3000, "3.you": 3000, "4.you": 0, "4.spouse": 0, "5.you": 3000,
		"6.you": 2000, "6.spouse": 2000, "7": 4000, "8": 50000, "9": 2, "10": 800, "11": 1853, "12": 800, "ws.clw.1": 1853, "ws.clw.2": 0})
	expect(t, res, "f1040s3", map[string]int64{"4": 800})
	expect(t, res, "f1040", map[string]int64{"20": 800, "22": 1053})

	// SAV-2, 2026 single, AGI 25,000, 1,500 into a Roth IRA, a 500 IRA
	// distribution in 2024: line 5 = 1,000; 6 = 1,000; 0.2 (24,250 to 26,250);
	// credit 200. Tax: 25,000 - 16,100 = 8,900, middle 8,925 x 10% = 892.50,
	// so 893.
	single := Input{Year: 2026, FilingStatus: "single", Taxpayer: person("1990-01-01"), W2s: []W2{w2(Taxpayer, 25000)},
		Adjustments: AdjustmentItems{IRA: []IRAContribution{{Owner: Taxpayer, Roth: Dollars(1500)}}}}
	single.CreditForms.Savers.Taxpayer.OtherDistributions = Dollars(500)
	res = mustCompute(t, single)
	expect(t, res, "f8880", map[string]int64{"1.you": 1500, "3.you": 1500, "4.you": 500, "5.you": 1000, "6.you": 1000, "7": 1000, "9": 2, "10": 200, "11": 893, "12": 200})
	if f := res.Form("f8880"); len(f.Lines) > 0 {
		for k := range f.Lines {
			if len(k) > 6 && k[len(k)-6:] == "spouse" {
				t.Errorf("a single return has no spouse column: %s", k)
			}
		}
	}
}

// A deductible traditional IRA contribution lowers the AGI that picks the
// rate, and counts as a contribution.
func TestForm8880TraditionalIRA(t *testing.T) {
	// 2025 single, wages 26,000, not covered by a workplace plan: the 2,000
	// traditional IRA contribution is fully deductible, AGI 24,000: rate 0.2
	// (over 23,750); 20% x 2,000 = 400. Tax: 24,000 - 15,750 = 8,250, middle
	// 8,275 x 10% = 827.50, so 828.
	in := Input{Year: 2025, FilingStatus: "single", Taxpayer: person("1990-01-01"), W2s: []W2{w2(Taxpayer, 26000)},
		Adjustments: AdjustmentItems{IRA: []IRAContribution{{Owner: Taxpayer, Traditional: Dollars(2000)}}}}
	res := mustCompute(t, in)
	expect(t, res, "f1040s1", map[string]int64{"20": 2000})
	expect(t, res, "f8880", map[string]int64{"1.you": 2000, "6.you": 2000, "8": 24000, "9": 2, "10": 400, "11": 828, "12": 400})
}

// Distributions in the testing period: this year's Forms 1099-R count (not
// rollovers), and on a joint return both spouses' go in both columns.
func TestForm8880Distributions(t *testing.T) {
	// 2025 joint, AGI 40,000 from wages 20,000 each plus a 1,500 taxable IRA
	// distribution of the spouse: AGI 41,500, rate 0.5. Each put 2,000 into a
	// 401(k). Line 4 = 1,500 in both columns; 5 = 500 each; 7 = 1,000; credit
	// 500. A direct rollover (code G) of 9,000 doesn't count. Tax: 41,500 -
	// 31,500 = 10,000, middle 10,025 x 10% = 1,002.50, so 1,003.
	in := Input{Year: 2025, FilingStatus: "mfj", Taxpayer: person("1985-01-01"), Spouse: personP("1986-01-01"),
		W2s: []W2{w2Deferral(Taxpayer, 20000, "D", 2000), w2Deferral(Spouse, 20000, "EE", 2000)},
		Retirement: []Retirement{
			{Owner: Spouse, Payer: "IRA custodian", Gross: Dollars(1500), Taxable: Dollars(1500), Codes: "7", IRA: true},
			{Owner: Taxpayer, Payer: "Old 401(k)", Gross: Dollars(9000), Codes: "G"},
		}}
	res := mustCompute(t, in)
	expect(t, res, "f1040", map[string]int64{"4b": 1500, "11a": 41500})
	expect(t, res, "f8880", map[string]int64{"2.you": 2000, "2.spouse": 2000, "4.you": 1500, "4.spouse": 1500, "5.you": 500, "5.spouse": 500, "7": 1000, "9": 5, "10": 500, "11": 1003, "12": 500})
	// The testing period as the forms print it: "received after 2022" on the
	// 2025 form, "after 2023" on the 2026 draft.
	if e := res.Form("f8880").Explain["4.you"]; !strings.Contains(e.Formula, "Distributions received after 2022 and before the due date of the 2025 return") {
		t.Errorf("2025 line 4 formula: %q", e.Formula)
	}
	in.Year = 2026
	if e := mustCompute(t, in).Form("f8880").Explain["4.you"]; !strings.Contains(e.Formula, "Distributions received after 2023 and before the due date of the 2026 return") {
		t.Errorf("2026 line 4 formula: %q", e.Formula)
	}
}

// Money moved from a traditional IRA into a Roth IRA is not a distribution
// for the saver's credit, and neither is a rollover (2025 Form 8880
// instructions, line 4: not "rolled over or converted to your Roth IRA").
func TestForm8880RothConversion(t *testing.T) {
	// 2025 single, born 1965, wages 30,000 with a 2,000 401(k) deferral, and
	// 5,000 converted from a traditional IRA (1099-R code 7, all taxable).
	// AGI 35,000; taxable income 35,000 - 15,750 = 19,250, middle 19,275:
	// 1,192.50 + 12% x 7,350 = 2,074.50, so 2,075. Form 8880: line 4 = 0; 5
	// and 6 = 2,000; AGI over 25,500 and up to 39,500: 0.1; line 10 = 200 =
	// line 12 (Schedule 3 line 4, Form 1040 line 20).
	conversion := func() Input {
		in := Input{Year: 2025, FilingStatus: "single", Taxpayer: person("1965-06-01"), W2s: []W2{w2Deferral(Taxpayer, 30000, "D", 2000)},
			Retirement: []Retirement{{Owner: Taxpayer, Payer: "IRA custodian", Gross: Amount{Cents: 500000, Src: "1099r:box1"}, Taxable: Dollars(5000), Codes: "7", IRA: true}}}
		in.OtherTaxForms.Payouts = []PayoutFacts{{Index: 0, ConvertedToRoth: Amount{Cents: 500000, Src: "1099r:convertedToRoth"}}}
		return in
	}
	res := mustCompute(t, conversion())
	expect(t, res, "f1040", map[string]int64{"4a": 5000, "4b": 5000, "11a": 35000, "18": 2075, "20": 200})
	expect(t, res, "f1040s3", map[string]int64{"4": 200})
	expect(t, res, "f8880", map[string]int64{"2.you": 2000, "3.you": 2000, "4.you": 0, "5.you": 2000, "6.you": 2000, "7": 2000, "8": 35000, "9": 1, "10": 200,
		"11": 2075, "12": 200})
	f := res.Form("f8880")
	if f == nil {
		t.Fatal("Form 8880 is not attached")
	}
	// Line 4 shows box 1 and the conversion that takes it off, each with its
	// source, so the screens can trace both.
	want := []ExplainInput{{Label: "1099-R box 1, IRA custodian", Cents: 500000, Src: "1099r:box1"},
		{Label: "Converted to a Roth IRA, IRA custodian", Cents: -500000, Src: "1099r:convertedToRoth"}}
	if e := f.Explain["4.you"]; !reflect.DeepEqual(e.Inputs, want) || !strings.Contains(e.Formula, "without rollovers, Roth conversions") {
		t.Errorf("line 4: %q %+v", e.Formula, e.Inputs)
	}
	creditWords(t, "Roth conversion", res)

	// Without the conversion the 5,000 is a distribution: line 5 = 0, no
	// credit and no Form 8880.
	in := conversion()
	in.OtherTaxForms.Payouts = nil
	res = mustCompute(t, in)
	l4 := int64(-1)
	for _, u := range res.Unused {
		if u.ID == "f8880" {
			l4 = u.Lines["4.you"]
		}
	}
	if attached(res, "f8880") || l4 != 5000 {
		t.Errorf("a payout kept: Form 8880 attached %v, line 4 = %d", attached(res, "f8880"), l4)
	}
	expect(t, res, "f1040", map[string]int64{"11a": 35000, "20": 0})

	// 3,000 converted and 1,000 rolled over within 60 days: the other 1,000
	// counts. Taxable 4,000 (the rollover is not taxed), AGI 34,000, still
	// 0.1. Line 4 = 1,000; 5 and 6 = 1,000; line 10 = 100. Taxable income
	// 18,250, middle 18,275: 1,192.50 + 12% x 6,350 = 1,954.50, so 1,955.
	in = conversion()
	in.Retirement[0].RolledOver = Amount{Cents: 100000, Src: "1099r:rolledOver"}
	in.OtherTaxForms.Payouts[0].ConvertedToRoth = Amount{Cents: 300000, Src: "1099r:convertedToRoth"}
	res = mustCompute(t, in)
	expect(t, res, "f1040", map[string]int64{"4b": 4000, "11a": 34000, "18": 1955})
	expect(t, res, "f8880", map[string]int64{"4.you": 1000, "5.you": 1000, "6.you": 1000, "9": 1, "10": 100, "12": 100})
	if f = res.Form("f8880"); f == nil {
		t.Fatal("Form 8880 is not attached")
	}
	var sum int64
	for _, x := range f.Explain["4.you"].Inputs {
		sum += x.Cents
	}
	if sum != 100000 || len(f.Explain["4.you"].Inputs) != 3 {
		t.Errorf("line 4 inputs add up to %d cents: %+v", sum, f.Explain["4.you"].Inputs)
	}

	// A joint return: the spouse's conversion is left out of both columns.
	// 2026, each spouse deferred 1,000, wages 20,000 each, the spouse
	// converted 4,000: AGI 44,000, rate 0.5 (up to 48,500); line 4 = 0 in
	// both columns; 7 = 2,000; line 10 = 1,000.
	joint := Input{Year: 2026, FilingStatus: "mfj", Taxpayer: person("1985-01-01"), Spouse: personP("1986-01-01"),
		W2s:        []W2{w2Deferral(Taxpayer, 20000, "D", 1000), w2Deferral(Spouse, 20000, "D", 1000)},
		Retirement: []Retirement{{Owner: Spouse, Payer: "Spouse IRA", Gross: Dollars(4000), Taxable: Dollars(4000), Codes: "7", IRA: true}}}
	joint.OtherTaxForms.Payouts = []PayoutFacts{{Index: 0, ConvertedToRoth: Dollars(4000)}}
	expect(t, mustCompute(t, joint), "f8880", map[string]int64{"4.you": 0, "4.spouse": 0, "6.you": 1000, "6.spouse": 1000, "7": 2000, "8": 44000, "9": 5, "10": 1000})
}

// Who can't take the credit: a full-time student, someone under 18 at year
// end, or someone another taxpayer can claim.
func TestForm8880Eligibility(t *testing.T) {
	base := func() Input {
		return Input{Year: 2026, FilingStatus: "mfj", Taxpayer: person("1985-01-01"), Spouse: personP("1986-01-01"),
			W2s: []W2{w2Deferral(Taxpayer, 20000, "D", 1000), w2Deferral(Spouse, 20000, "D", 1000)}}
	}
	// Both eligible: 2,000 at 0.5 (AGI 40,000) = 1,000.
	expect(t, mustCompute(t, base()), "f8880", map[string]int64{"6.you": 1000, "6.spouse": 1000, "7": 2000, "9": 5, "10": 1000})
	// The spouse was a full-time student: only the taxpayer's column.
	in := base()
	in.CreditForms.Spouse.FullTimeStudent = true
	res := mustCompute(t, in)
	expect(t, res, "f8880", map[string]int64{"6.you": 1000, "6.spouse": 0, "7": 1000, "10": 500})
	if !hasNote(res, "was a full-time student, so their contributions don't count") {
		t.Errorf("student note: %v", res.Notes)
	}
	// Born after January 1, 2009 (under 18 at the end of 2026).
	in = base()
	in.Spouse = personP("2009-01-02")
	expect(t, mustCompute(t, in), "f8880", map[string]int64{"6.spouse": 0, "7": 1000})
	in.Spouse = personP("2009-01-01")
	expect(t, mustCompute(t, in), "f8880", map[string]int64{"6.spouse": 1000, "7": 2000})
	// A single filer someone can claim: no credit at all.
	solo := Input{Year: 2026, FilingStatus: "single", Taxpayer: person("2000-01-01"), TaxpayerCanBeClaimed: true, W2s: []W2{w2Deferral(Taxpayer, 20000, "D", 1000)}}
	if res := mustCompute(t, solo); attached(res, "f8880") || !hasNote(res, "can be claimed as someone else's dependent") || !hasNote(res, "If no one claims them, say so") {
		t.Error("a claimable filer gets no saver's credit")
	}
	// ...unless no one claims them: Form 8880 refuses a person who "is
	// claimed". AGI 20,000 is under 24,250: 0.5 of 1,000 = 500.
	solo.CreditForms.Savers.NotClaimedByAnother = true
	expect(t, mustCompute(t, solo), "f8880", map[string]int64{"6.you": 1000, "7": 1000, "9": 5, "10": 500})
	// Above the limit: AGI 80,501 joint in 2026.
	in = base()
	in.W2s[0].Wages = Dollars(60501)
	if res := mustCompute(t, in); attached(res, "f8880") || !hasNote(res, "above the saver's credit limit") {
		t.Error("over the income limit")
	}
}

// From 2027 only ABLE account contributions count (up to $2,100), at the
// estimated 2027 income limits; retirement contributions get the Saver's
// Match instead.
func TestForm8880In2027(t *testing.T) {
	in := Input{Year: 2027, FilingStatus: "single", Taxpayer: person("1990-01-01"), W2s: []W2{w2Deferral(Taxpayer, 24000, "D", 3000)}}
	in.CreditForms.Savers.Taxpayer.ABLE = Dollars(2500)
	res := mustCompute(t, in)
	f := res.Form("f8880")
	if f == nil {
		t.Fatal("Form 8880 not attached")
	}
	// Line 1 = 2,500 of ABLE contributions; line 2 = 0 (the 401(k) doesn't
	// count); line 6 = 2,100; AGI 24,000 is under the estimated 25,000: 0.5;
	// line 10 = 1,050; line 12 is the smaller of line 10 and the tax.
	expect(t, res, "f8880", map[string]int64{"1.you": 2500, "2.you": 0, "6.you": 2100, "7": 2100, "8": 24000, "9": 5, "10": 1050})
	if f.Lines["12"] != min64(f.Lines["10"], f.Lines["11"]) || f.Lines["12"] <= 0 {
		t.Errorf("line 12 = %d, lines 10 and 11 = %d, %d", f.Lines["12"], f.Lines["10"], f.Lines["11"])
	}
	if !hasNote(res, "Saver's Match") {
		t.Error("missing Saver's Match note")
	}
	// Each line names its own line in the 2027 reference.
	for _, line := range []string{"1", "2", "4"} {
		if ref := f.Explain[line+".you"].Ref; !strings.Contains(ref, "line "+line+" (the 2027 Form 8880 is not published") {
			t.Errorf("line %s reference: %q", line, ref)
		}
	}
	// The 401(k) deferral doesn't count in 2027, so no code G note either.
	in.W2s = []W2{w2Deferral(Taxpayer, 24000, "G", 3000)}
	if res := mustCompute(t, in); hasNote(res, "code G") {
		t.Error("no code G note in 2027")
	}
}

// W-2 box 12 code G is any 457(b) plan's; only a governmental plan's
// deferrals count, so SerieX says it counted them.
func TestForm8880CodeG(t *testing.T) {
	// 2025 single, wages 30,000, a 2,000 deferral with code G: AGI over
	// 25,500 and up to 39,500, 0.1, line 10 = 200. Tax: 30,000 - 15,750 =
	// 14,250, middle 14,275: 1,192.50 + 12% x 2,350 = 1,474.50, so 1,475;
	// line 12 = 200.
	in := Input{Year: 2025, FilingStatus: "single", Taxpayer: person("1990-01-01"), W2s: []W2{w2Deferral(Taxpayer, 30000, "G", 2000)}}
	in.W2s[0].Employer = "City of Springfield"
	res := mustCompute(t, in)
	expect(t, res, "f8880", map[string]int64{"2.you": 2000, "6.you": 2000, "9": 1, "10": 200, "11": 1475, "12": 200})
	note := "SerieX counts W-2 box 12 code G from City of Springfield as elective deferrals to a governmental 457(b) plan."
	if !hasNote(res, note) {
		t.Errorf("code G note: %v", res.Notes)
	}
	creditWords(t, "code G", res)
	// Code D (a 401(k)) needs no such note.
	in.W2s[0].Box12[0].Code = "D"
	if res := mustCompute(t, in); hasNote(res, "code G") {
		t.Error("no code G note for code D")
	}
	// No credit for a full-time student, so no note either.
	in.W2s[0].Box12[0].Code = "G"
	in.CreditForms.Taxpayer.FullTimeStudent = true
	if res := mustCompute(t, in); attached(res, "f8880") || hasNote(res, "code G") {
		t.Errorf("full-time student: %v", res.Notes)
	}
}

func TestForm8880InputErrors(t *testing.T) {
	in := Input{Year: 2025, FilingStatus: "single", Taxpayer: person("1980-01-01")}
	in.CreditForms.Savers.Spouse.ABLE = Dollars(100)
	var ie *InputError
	if _, err := Compute(in); !errors.As(err, &ie) || ie.Field != "creditForms.savers.spouse.able" {
		t.Errorf("spouse items on a single return: %v", err)
	}
}

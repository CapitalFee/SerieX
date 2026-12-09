package calc

import (
	"errors"
	"fmt"
	"strings"
	"testing"
)

// Form 5329 Part I: the 10% additional tax on early distributions and its
// exceptions (othertaxes research section 9 and the Instructions for Form
// 5329, line 2), recomputed by hand.
func TestForm5329Early(t *testing.T) {
	base := func(birth string, payouts ...Retirement) Input {
		return Input{Year: 2026, FilingStatus: "single", Taxpayer: person(birth), W2s: []W2{w2(Taxpayer, 60000)}, Retirement: payouts}
	}

	// Research example 5329-2, 2026, 40: 12,000 from a traditional IRA (no
	// basis) for a first home, exception 09 up to 10,000: line 1 = 12,000;
	// line 2 = 10,000; line 3 = 2,000; tax 200 (2026 Schedule 2 line 5).
	in := base("1986-01-01", iraOut(12000, "1"))
	in.OtherTaxForms.Payouts = []PayoutFacts{{Index: 0, ExceptionCode: "09"}}
	res := mustCompute(t, in)
	expectOwned(t, res, "f5329", Taxpayer, map[string]int64{"1": 12000, "2": 10000, "3": 2000, "4": 200})
	if f := formOf(res, "f5329", Taxpayer); f.Text["2.exception"] != "09" {
		t.Errorf("exception number %q", f.Text["2.exception"])
	}
	expect(t, res, "f1040s2", map[string]int64{"5": 200})
	if res.Form("f1040s2").Checks["5.no_5329"] {
		t.Error("the no-Form-5329 box is checked")
	}
	// 4,000 of the lifetime 10,000 used before: 6,000 left; line 2 = 6,000;
	// line 3 = 6,000; tax 600.
	in.OtherTaxForms.IRAs = []IRAFacts{{Owner: Taxpayer, FirstHomeUsed: Dollars(4000)}}
	res = mustCompute(t, in)
	expectOwned(t, res, "f5329", Taxpayer, map[string]int64{"1": 12000, "2": 6000, "3": 6000, "4": 600})

	// A SIMPLE IRA payout in the first two years (code S) is taxed at 25%:
	// 8,000 (code S) and 4,000 from a traditional IRA (code 1): line 1 =
	// 12,000; line 4 = 10% x 4,000 + 25% x 8,000 = 2,400.
	res = mustCompute(t, base("1981-01-01", iraOut(8000, "S"), iraOut(4000, "1")))
	expectOwned(t, res, "f5329", Taxpayer, map[string]int64{"1": 12000, "3": 12000, "4": 2400})

	// Two exceptions make number 99: 10,000 for disability (03, all of it)
	// and 5,000 of which 2,000 is marked an emergency expense (23, at most
	// 1,000 a year): line 2 = 11,000; line 3 = 4,000; tax 400.
	in = base("1981-01-01", iraOut(10000, "1"), iraOut(5000, "1"))
	in.OtherTaxForms.Payouts = []PayoutFacts{{Index: 0, ExceptionCode: "03"}, {Index: 1, ExceptionCode: "23", ExceptionAmount: Dollars(2000)}}
	res = mustCompute(t, in)
	expectOwned(t, res, "f5329", Taxpayer, map[string]int64{"1": 15000, "2": 11000, "3": 4000, "4": 400})
	if f := formOf(res, "f5329", Taxpayer); f.Text["2.exception"] != "99" {
		t.Errorf("exception number %q, want 99", f.Text["2.exception"])
	}

	// Medical expenses over 7.5% of income (05): AGI 60,000 + 10,000 =
	// 70,000; expenses 9,000 less 5,250 = 3,750 covered: line 2 = 3,750;
	// line 3 = 6,250; tax 625.
	in = base("1981-01-01", iraOut(10000, "1"))
	in.Itemized.Medical = Dollars(9000)
	in.OtherTaxForms.Payouts = []PayoutFacts{{Index: 0, ExceptionCode: "05"}}
	res = mustCompute(t, in)
	expectOwned(t, res, "f5329", Taxpayer, map[string]int64{"1": 10000, "2": 3750, "3": 6250, "4": 625})

	// 59 1/2 or older all year (born June 1, 1965: 59 1/2 on December 1,
	// 2024) but the payer used code 1: exception 12 covers it; no tax, and
	// Form 5329 shows the exception.
	res = mustCompute(t, base("1965-06-01", iraOut(10000, "1")))
	expectOwned(t, res, "f5329", Taxpayer, map[string]int64{"1": 10000, "2": 10000, "3": 0, "4": 0})
	if f := formOf(res, "f5329", Taxpayer); f.Text["2.exception"] != "12" || !hasNote(res, "exception 12") {
		t.Errorf("exception 12 not applied: %q", f.Text["2.exception"])
	}

	// A workplace plan payout after leaving the job at 55 (01): excepted.
	plan := Retirement{Payer: "401(k)", Gross: Dollars(20000), Taxable: Dollars(20000), Codes: "1"}
	in = base("1970-01-01", plan)
	in.OtherTaxForms.Payouts = []PayoutFacts{{Index: 0, ExceptionCode: "01"}}
	res = mustCompute(t, in)
	expectOwned(t, res, "f5329", Taxpayer, map[string]int64{"1": 20000, "2": 20000, "4": 0})
	expect(t, res, "f1040", map[string]int64{"5b": 20000})

	// Exception 13 (section 457 plans) does not cover an IRA payout: the 10%
	// tax is charged (1,000), with a note, and the return is not refused.
	in = base("1981-01-01", iraOut(10000, "1"))
	in.OtherTaxForms.Payouts = []PayoutFacts{{Index: 0, ExceptionCode: "13"}}
	res = mustCompute(t, in)
	expect(t, res, "f1040s2", map[string]int64{"5": 1000})
	if !hasNote(res, "Exception 13 applies only to workplace plans") {
		t.Error("missing the note on exception 13")
	}

	// An exception marked on the 1099-R entry without its number: excepted,
	// with a note asking for the number.
	marked := iraOut(6000, "1")
	marked.EarlyException = true
	res = mustCompute(t, base("1981-01-01", marked))
	expectOwned(t, res, "f5329", Taxpayer, map[string]int64{"1": 6000, "2": 6000, "4": 0})
	if !hasNote(res, "without its number") {
		t.Error("missing note on the exception number")
	}

	// A plain code 1 payout taxed in full needs no Form 5329: the core puts
	// 10% on Schedule 2 and checks the box.
	res = mustCompute(t, base("1981-01-01", iraOut(10000, "1")))
	if attached(res, "f5329") {
		t.Error("Form 5329 attached for a plain code 1 payout")
	}
	expect(t, res, "f1040s2", map[string]int64{"5": 1000})
	if !res.Form("f1040s2").Checks["5.no_5329"] {
		t.Error("the no-Form-5329 box is not checked")
	}
}

// The exceptions to the 10% tax also cover early Roth IRA payouts (code J):
// each payout's share of Form 5329 line 1, its recapture part included
// (Instructions for Form 5329, lines 1 and 2).
func TestForm5329RothExceptions(t *testing.T) {
	roth := func(payer string, gross int64) Retirement {
		return Retirement{Payer: payer, Gross: Dollars(gross), Codes: "J"}
	}
	base := func(facts IRAFacts, payouts ...Retirement) Input {
		facts.Owner = Taxpayer
		return Input{Year: 2026, FilingStatus: "single", Taxpayer: person("1981-01-01"), W2s: []W2{w2(Taxpayer, 80000)},
			Retirement: payouts, OtherTaxForms: OtherTaxForms{IRAs: []IRAFacts{facts}}}
	}

	// 2026 single, 45: 30,000 from a Roth IRA with 15,000 of contributions
	// not yet taken out. Form 8606: 19 = 21 = 30,000; 22 = 15,000; 23 =
	// 25a = 25c = 15,000 (no conversions). 15,000 paid for college
	// (exception 08): Form 5329 lines 1 = 2 = 15,000, number 08; no tax.
	in := base(IRAFacts{RothBasis: Dollars(15000)}, roth("Roth IRA", 30000))
	in.OtherTaxForms.Payouts = []PayoutFacts{{Index: 0, ExceptionCode: "08", ExceptionAmount: Dollars(15000)}}
	res := mustCompute(t, in)
	expectOwned(t, res, "f8606", Taxpayer, map[string]int64{"19": 30000, "21": 30000, "22": 15000, "23": 15000, "25a": 15000, "25c": 15000})
	expectOwned(t, res, "f5329", Taxpayer, map[string]int64{"1": 15000, "2": 15000, "3": 0, "4": 0})
	if f := formOf(res, "f5329", Taxpayer); f == nil || f.Text["2.exception"] != "08" {
		t.Errorf("Form 5329 = %+v", f)
	}
	expect(t, res, "f1040", map[string]int64{"4a": 30000, "4b": 15000})
	expect(t, res, "f1040s2", map[string]int64{"5": 0})
	// Only 5,000 paid for college: line 2 = 5,000; 3 = 10,000; tax 1,000.
	in.OtherTaxForms.Payouts[0].ExceptionAmount = Dollars(5000)
	res = mustCompute(t, in)
	expectOwned(t, res, "f5329", Taxpayer, map[string]int64{"1": 15000, "2": 5000, "3": 10000, "4": 1000})
	expect(t, res, "f1040s2", map[string]int64{"5": 1000})

	// The recapture of a 2023 conversion counts too: 20,000 out, with 5,000
	// of contributions and a 10,000 conversion in 2023 (all taxed then).
	// Form 8606: 22 = 5,000; 23 = 15,000; 24 = 10,000; 25c = 5,000. The
	// payout comes from the contributions, then the 2023 conversion: 10,000
	// recaptured. Line 1 = 5,000 + 10,000 = 15,000. Disability (03) covers
	// all of it: no tax.
	in = base(IRAFacts{RothBasis: Dollars(5000), RothConversionBasis: Dollars(10000), Conversions: []ConversionYear{{Year: 2023, Taxable: Dollars(10000)}}},
		roth("Roth IRA", 20000))
	in.OtherTaxForms.Payouts = []PayoutFacts{{Index: 0, ExceptionCode: "03"}}
	res = mustCompute(t, in)
	expectOwned(t, res, "f8606", Taxpayer, map[string]int64{"22": 5000, "23": 15000, "24": 10000, "25c": 5000})
	expectOwned(t, res, "f5329", Taxpayer, map[string]int64{"1": 15000, "2": 15000, "4": 0})
	// College costs of 12,000 instead: line 2 = 12,000; 3 = 3,000; tax 300.
	in.OtherTaxForms.Payouts[0] = PayoutFacts{Index: 0, ExceptionCode: "08", ExceptionAmount: Dollars(12000)}
	res = mustCompute(t, in)
	expectOwned(t, res, "f5329", Taxpayer, map[string]int64{"1": 15000, "2": 12000, "3": 3000, "4": 300})

	// Two payouts and no Roth facts entered: all 40,000 is taxed as
	// earnings (with a note). The 10,000 payout has exception 03 and takes
	// 10,000 / 40,000 of line 25c; the 30,000 payout has none. Line 1 =
	// 40,000; 2 = 10,000, number 03; 3 = 30,000; tax 3,000.
	in = base(IRAFacts{}, roth("Roth A", 10000), roth("Roth B", 30000))
	in.OtherTaxForms.Payouts = []PayoutFacts{{Index: 0, ExceptionCode: "03"}}
	res = mustCompute(t, in)
	expectOwned(t, res, "f8606", Taxpayer, map[string]int64{"19": 40000, "22": 0, "25c": 40000})
	expectOwned(t, res, "f5329", Taxpayer, map[string]int64{"1": 40000, "2": 10000, "3": 30000, "4": 3000})
	if f := formOf(res, "f5329", Taxpayer); f == nil || f.Text["2.exception"] != "03" {
		t.Errorf("Form 5329 = %+v", f)
	}
	if !hasNote(res, "no Roth contributions or conversions not yet taken out are entered") {
		t.Error("missing note on Roth payouts taxed for want of facts")
	}

	// A first-home payout (Form 8606 line 20, exception 09) with college
	// costs of 3,000 (08) on the same payout: 20,000 out, 5,000 for the
	// home, nothing else entered. 8606: 20 = 5,000; 21 = 15,000; 25c =
	// 15,000. Line 1 = 15,000 + 5,000 = 20,000; 2 = 5,000 + 3,000 = 8,000
	// with two exceptions: number 99; 3 = 12,000; tax 1,200.
	in = base(IRAFacts{FirstHomeExpenses: Dollars(5000)}, roth("Roth IRA", 20000))
	in.OtherTaxForms.Payouts = []PayoutFacts{{Index: 0, ExceptionCode: "08", ExceptionAmount: Dollars(3000)}}
	res = mustCompute(t, in)
	expectOwned(t, res, "f8606", Taxpayer, map[string]int64{"20": 5000, "21": 15000, "25c": 15000})
	expectOwned(t, res, "f5329", Taxpayer, map[string]int64{"1": 20000, "2": 8000, "3": 12000, "4": 1200})
	if f := formOf(res, "f5329", Taxpayer); f == nil || f.Text["2.exception"] != "99" {
		t.Errorf("Form 5329 = %+v", f)
	}
	// Each payout is listed on line 1 with its Form 1099-R source.
	in.Retirement[0].Gross.Src = "doc:r1#1"
	res = mustCompute(t, in)
	if f := formOf(res, "f5329", Taxpayer); f == nil || len(f.Explain["1"].Inputs) != 2 || f.Explain["1"].Inputs[1].Src != "doc:r1#1" {
		t.Errorf("line 1 inputs = %+v", f.Explain["1"].Inputs)
	}
}

// Exceptions that do not fit the payout are input errors with their path.
func TestForm5329ExceptionErrors(t *testing.T) {
	for _, c := range []struct {
		code string
		r    Retirement
		msg  string
	}{
		{"09", Retirement{Payer: "401(k)", Gross: Dollars(5000), Taxable: Dollars(5000), Codes: "1"}, "only to IRAs"},
		{"01", iraOut(5000, "1"), "only to workplace plans"},
		{"25", iraOut(5000, "1"), "unknown exception number"},
		{"9", iraOut(5000, "1"), "unknown exception number"},
	} {
		_, err := Compute(Input{Year: 2026, FilingStatus: "single", Taxpayer: person("1981-01-01"), Retirement: []Retirement{c.r},
			OtherTaxForms: OtherTaxForms{Payouts: []PayoutFacts{{Index: 0, ExceptionCode: c.code}}}})
		var ie *InputError
		if !errors.As(err, &ie) || ie.Field != "otherTaxForms.payouts[0].exceptionCode" || !strings.Contains(ie.Msg, c.msg) {
			t.Errorf("code %s: error %v", c.code, err)
		}
	}
	// Exception 24 exists only from 2026.
	_, err := Compute(Input{Year: 2025, FilingStatus: "single", Taxpayer: person("1981-01-01"),
		Retirement:    []Retirement{{Payer: "401(k)", Gross: Dollars(2000), Taxable: Dollars(2000), Codes: "1"}},
		OtherTaxForms: OtherTaxForms{Payouts: []PayoutFacts{{Index: 0, ExceptionCode: "24"}}}})
	if err == nil {
		t.Error("exception 24 accepted for 2025")
	}
}

// Form 5329 Parts III and IV: excess contributions to traditional and Roth
// IRAs (6%), with last year's excess and the room that absorbs it.
func TestForm5329ExcessIRA(t *testing.T) {
	// 2026 single, 40, wages 50,000, no workplace plan: 9,000 put into a
	// traditional IRA (limit 7,500). The deduction is 7,500; line 15 =
	// 1,500; line 16 = 1,500; tax 6% = 90 (2026 Schedule 2 line 18).
	in := Input{Year: 2026, FilingStatus: "single", Taxpayer: person("1986-01-01"), W2s: []W2{w2(Taxpayer, 50000)},
		Adjustments:   AdjustmentItems{IRA: []IRAContribution{{Owner: Taxpayer, Traditional: Dollars(9000)}}},
		OtherTaxForms: OtherTaxForms{IRAs: []IRAFacts{{Owner: Taxpayer, YearEndValue: Dollars(20000)}}}}
	res := mustCompute(t, in)
	expect(t, res, "f1040s1", map[string]int64{"20": 7500})
	expectOwned(t, res, "f5329", Taxpayer, map[string]int64{"9": 0, "10": 0, "14": 0, "15": 1500, "16": 1500, "17": 90})
	expect(t, res, "f1040s2", map[string]int64{"18": 90, "21": 90})
	// Taken out with its earnings by the due date: no excess, no form.
	in.OtherTaxForms.IRAs[0].ExcessTraditionalWithdrawn = Dollars(1500)
	res = mustCompute(t, in)
	if attached(res, "f5329") {
		t.Error("Form 5329 attached after the excess was taken out")
	}

	// Last year's excess of 1,000 with 6,000 contributed this year: room
	// 1,500 absorbs it (line 10 = 1,500; 13 = 1,500; 14 = 0); no tax, with a
	// note that the absorbed amount can be deducted.
	res = mustCompute(t, Input{Year: 2026, FilingStatus: "single", Taxpayer: person("1986-01-01"), W2s: []W2{w2(Taxpayer, 50000)},
		Adjustments:   AdjustmentItems{IRA: []IRAContribution{{Owner: Taxpayer, Traditional: Dollars(6000)}}},
		OtherTaxForms: OtherTaxForms{IRAs: []IRAFacts{{Owner: Taxpayer, PriorExcessTraditional: Dollars(1000), YearEndValue: Dollars(20000)}}}})
	expectOwned(t, res, "f5329", Taxpayer, map[string]int64{"9": 1000, "10": 1500, "13": 1500, "14": 0, "15": 0, "16": 0, "17": 0})
	if !hasNote(res, "can be deducted this year") {
		t.Error("missing note on the absorbed excess")
	}

	// Roth IRA, 2026 single, wages 160,000: Pub. 590-A Worksheet 2-2: 160,000
	// - 153,000 = 7,000 over; 7,000 / 15,000 x 7,500 = 3,500 off: limit 4,000.
	// Put in 7,500: line 23 = 3,500; line 24 = 3,500; tax 210.
	roth := func(wages, contributed int64) *Result {
		return mustCompute(t, Input{Year: 2026, FilingStatus: "single", Taxpayer: person("1986-01-01"), W2s: []W2{w2(Taxpayer, wages)},
			Adjustments:   AdjustmentItems{IRA: []IRAContribution{{Owner: Taxpayer, Roth: Dollars(contributed)}}},
			OtherTaxForms: OtherTaxForms{IRAs: []IRAFacts{{Owner: Taxpayer, RothValue: Dollars(30000)}}}})
	}
	res = roth(160000, 7500)
	expectOwned(t, res, "f5329", Taxpayer, map[string]int64{"18": 0, "19": 0, "20": 0, "22": 0, "23": 3500, "24": 3500, "25": 210})
	// 167,950: 14,950 / 15,000 x 7,500 = 7,475 off, leaving 25: raised to
	// the $200 minimum; excess 7,300; tax 438.
	res = roth(167950, 7500)
	expectOwned(t, res, "f5329", Taxpayer, map[string]int64{"23": 7300, "25": 438})
	// 168,000 and over: no Roth contribution allowed; excess 7,500; tax 450.
	res = roth(168000, 7500)
	expectOwned(t, res, "f5329", Taxpayer, map[string]int64{"23": 7500, "25": 450})
	// 150,000: under the range; 7,500 is allowed: no form.
	res = roth(150000, 7500)
	if attached(res, "f5329") {
		t.Error("Form 5329 attached for an allowed Roth contribution")
	}
	// The reduction is figured exactly and rounded down to $10 (IRC
	// 219(g)(2)(C)): 2025 joint, income 236,028, 28 over 236,000: 7,000 x
	// 28 / 10,000 = 19.60, rounded down to 10; limit 6,990; excess 10; tax
	// 0.60 (1).
	res = mustCompute(t, Input{Year: 2025, FilingStatus: "mfj", Taxpayer: person("1985-01-01"), Spouse: personP("1985-01-01"), W2s: []W2{w2(Taxpayer, 236028)},
		Adjustments:   AdjustmentItems{IRA: []IRAContribution{{Owner: Taxpayer, Roth: Dollars(7000)}}},
		OtherTaxForms: OtherTaxForms{IRAs: []IRAFacts{{Owner: Taxpayer, RothValue: Dollars(30000)}}}})
	expectOwned(t, res, "f5329", Taxpayer, map[string]int64{"19": 0, "23": 10, "24": 10, "25": 1})
}

// Form 5329 Part VII reads the person's Form 8889 (a test module here).
func TestForm5329ExcessHSA(t *testing.T) {
	withModule(t, SlotAdjustments, func(r *ret) error {
		f := r.formCopy("f8889", 0, string(Taxpayer))
		for k, v := range map[string]int64{"2": 5000, "8": 4400, "11": 0, "12": 4400, "13": 4400, "16": 0} {
			r.put(f, k, v, ex("Form 8889 line "+k, "Test module.", "test"))
		}
		r.attach(f)
		r.hsaDeduction = 4400
		return nil
	})
	// 2026 single: 5,000 put in against a 4,400 limit: line 47 = 600; line
	// 48 = 600; tax 6% x 600 = 36 (the HSA is worth 10,000).
	in := Input{Year: 2026, FilingStatus: "single", Taxpayer: person("1986-01-01"), W2s: []W2{w2(Taxpayer, 70000)},
		OtherTaxForms: OtherTaxForms{IRAs: []IRAFacts{{Owner: Taxpayer, HSAValue: Dollars(10000)}}}}
	res := mustCompute(t, in)
	expectOwned(t, res, "f5329", Taxpayer, map[string]int64{"42": 0, "43": 0, "44": 0, "46": 0, "47": 600, "48": 600, "49": 36})
	expect(t, res, "f1040s2", map[string]int64{"18": 36})
	// Line 47 lists Form 8889 lines 2 and 12 so that they add up to it.
	var sum int64
	for _, x := range formOf(res, "f5329", Taxpayer).Explain["47"].Inputs {
		sum += x.Cents
	}
	if sum != 60000 {
		t.Errorf("line 47 inputs add up to %d cents, want 60,000", sum)
	}
	// Taken out by the due date: no form.
	in.OtherTaxForms.IRAs[0].ExcessHSAWithdrawn = Dollars(600)
	res = mustCompute(t, in)
	if attached(res, "f5329") {
		t.Error("Form 5329 attached after the HSA excess was taken out")
	}
}

// Form 5329 Part IX: a required minimum distribution not taken in full
// (othertaxes research example R1).
func TestForm5329MissedRMD(t *testing.T) {
	rmdIn := func(birth string, taken int64, facts IRAFacts) Input {
		facts.Owner = Taxpayer
		in := Input{Year: 2026, FilingStatus: "single", Taxpayer: person(birth), OtherTaxForms: OtherTaxForms{IRAs: []IRAFacts{facts}}}
		if taken > 0 {
			in.Retirement = []Retirement{{Payer: "IRA", Gross: Cents(taken), Taxable: Cents(taken), Codes: "7", IRA: true}}
		}
		return in
	}
	// Born 1951, 75 in 2026, IRAs worth 500,000 on December 31, 2025: the
	// 2026 distribution is 500,000 / 24.6 = 20,325.20; 15,325.20 taken:
	// 5,000 short; 25% = 1,250 (lines 52b 20,325, 53b 15,325, 54b and 55).
	res := mustCompute(t, rmdIn("1951-05-01", 1532520, IRAFacts{PriorYearEndValue: Dollars(500000)}))
	expectOwned(t, res, "f5329", Taxpayer, map[string]int64{"52b": 20325, "53b": 15325, "54b": 1250, "55": 1250})
	expect(t, res, "f1040s2", map[string]int64{"18": 1250})
	if e := formOf(res, "f5329", Taxpayer).Explain["52b"]; !strings.Contains(e.Formula, "($500,000.00 / 24.6 at age 75)") {
		t.Errorf("line 52b formula %q", e.Formula)
	}
	// Taken within the correction window: 10%, lines 52a to 54a: 500.
	res = mustCompute(t, rmdIn("1951-05-01", 1532520, IRAFacts{PriorYearEndValue: Dollars(500000), RMDCorrected: true}))
	expectOwned(t, res, "f5329", Taxpayer, map[string]int64{"52a": 20325, "53a": 15325, "54a": 500, "55": 500})
	// All of it taken: no form.
	res = mustCompute(t, rmdIn("1951-05-01", 2032520, IRAFacts{PriorYearEndValue: Dollars(500000)}))
	if attached(res, "f5329") {
		t.Error("Form 5329 attached when the required distribution was taken")
	}
	// The custodian's figure replaces SerieX's: 18,000 required, 15,000
	// taken: 25% x 3,000 = 750.
	res = mustCompute(t, rmdIn("1951-05-01", 1500000, IRAFacts{PriorYearEndValue: Dollars(500000), RequiredDistribution: Dollars(18000)}))
	expectOwned(t, res, "f5329", Taxpayer, map[string]int64{"52b": 18000, "53b": 15000, "54b": 750})
	// The first year (born 1953, 73 in 2026) can wait until April 1, 2027:
	// nothing is due on the 2026 return.
	// 300,000 / 26.5 = 11,320.75, and the note starts with a capital letter
	// when no name is entered.
	res = mustCompute(t, rmdIn("1953-03-01", 0, IRAFacts{PriorYearEndValue: Dollars(300000)}))
	if attached(res, "f5329") || !hasNote(res, "Taxpayer's first required withdrawal from traditional IRAs ($11,320.75 for 2026) can wait until April 1, 2027") {
		t.Errorf("the first required distribution should wait until April 1: %+v", res.Notes)
	}
	// Born 1952: 2025's first distribution (15,000) was put off to April 1,
	// 2026, and 2026's is 400,000 / 25.5 (74) = 15,686.27: 30,686.27 due;
	// 30,000 taken: 25% x 686 = 171.50 (172).
	res = mustCompute(t, rmdIn("1952-02-01", 3000000, IRAFacts{PriorYearEndValue: Dollars(400000), DeferredFirstRMD: Dollars(15000)}))
	expectOwned(t, res, "f5329", Taxpayer, map[string]int64{"52b": 30686, "53b": 30000, "54b": 172})
}

// The core's shortcut (10% of a code 1 payout on Schedule 2, no Form 5329)
// takes box 1 less rollovers and charitable gifts. When part of a code 1
// payout is not income (a conversion, an HSA funding distribution, after-tax
// money, a returned contribution), Form 5329 takes over even when it has no
// line to show, so the shortcut stops (Instructions for Form 5329, Who Must
// File, Part I and line 1: the tax applies only to the part included in
// income, and not to conversions or HSA funding distributions).
func TestForm5329ShortcutBases(t *testing.T) {
	early := func(year int, payout Retirement, facts ...PayoutFacts) Input {
		return Input{Year: year, FilingStatus: "single", Taxpayer: person("1986-01-01"), W2s: []W2{w2(Taxpayer, 60000)},
			Retirement: []Retirement{payout}, OtherTaxForms: OtherTaxForms{Payouts: facts}}
	}
	// noTax checks that no 10% tax reached Schedule 2 and no Form 5329 is
	// attached.
	noTax := func(name string, res *Result) {
		t.Helper()
		line := "5"
		if res.Year == 2025 {
			line = "8"
		}
		if s := res.Form("f1040s2"); s != nil && (s.Lines[line] != 0 || s.Checks[line+".no_5329"]) {
			t.Errorf("%s: Schedule 2 line %s = %d, no-Form-5329 box %v", name, line, s.Lines[line], s.Checks[line+".no_5329"])
		}
		if attached(res, "f5329") {
			t.Errorf("%s: Form 5329 attached", name)
		}
	}
	for _, year := range []int{2025, 2026} {
		// 40 years old: a 4,000 code 1 payout moved to an HSA (the one-time
		// funding distribution): line 4a = 4,000, 4b = 0, no 10% tax.
		res := mustCompute(t, early(year, iraOut(4000, "1"), PayoutFacts{Index: 0, HSAFunding: Dollars(4000)}))
		expect(t, res, "f1040", map[string]int64{"4a": 4000, "4b": 0})
		noTax(fmt.Sprint(year, " HSA funding"), res)
		// A 10,000 code 1 payout converted to a Roth IRA (as when it is put
		// back within 60 days): taxed as income (Form 8606 line 18 = 10,000 on
		// line 4b, line 4a shown by exception 2) but not subject to the 10% tax.
		res = mustCompute(t, early(year, iraOut(10000, "1"), PayoutFacts{Index: 0, ConvertedToRoth: Dollars(10000)}))
		expectOwned(t, res, "f8606", Taxpayer, map[string]int64{"16": 10000, "17": 0, "18": 10000})
		expect(t, res, "f1040", map[string]int64{"4a": 10000, "4b": 10000})
		noTax(fmt.Sprint(year, " conversion"), res)
	}

	// An excess contribution of 7,000 returned with no earnings (codes 81,
	// box 2a 0): not income and no tax. The same with codes P1 (last year's
	// contribution), with a note that its earnings belong to last year.
	for _, codes := range []string{"81", "P1"} {
		res := mustCompute(t, early(2026, Retirement{Payer: "IRA custodian", Gross: Dollars(7000), Codes: codes, IRA: true}))
		expect(t, res, "f1040", map[string]int64{"4a": 7000, "4b": 0})
		noTax("codes "+codes, res)
	}

	// A 7,000 code 1 payout that is all after-tax money (basis 7,000, nothing
	// left on December 31): Form 8606 line 15c = 0, so line 4b = 0 and no tax.
	in := early(2026, iraOut(7000, "1"))
	in.OtherTaxForms.IRAs = []IRAFacts{{Owner: Taxpayer, Basis: Dollars(7000)}}
	res := mustCompute(t, in)
	expectOwned(t, res, "f8606", Taxpayer, map[string]int64{"7": 7000, "13": 7000, "15c": 0})
	expect(t, res, "f1040", map[string]int64{"4b": 0})
	noTax("after-tax money", res)

	// A charitable gift from the payout at 40 is not a qualified charitable
	// distribution: all 10,000 is income (line 4b) and early, so Form 5329
	// line 1 = 10,000 and the tax is 1,000 (the shortcut would take 8,000).
	gift := iraOut(10000, "1")
	gift.QCD = Dollars(2000)
	res = mustCompute(t, early(2026, gift))
	expect(t, res, "f1040", map[string]int64{"4b": 10000})
	expectOwned(t, res, "f5329", Taxpayer, map[string]int64{"1": 10000, "3": 10000, "4": 1000})
	expect(t, res, "f1040s2", map[string]int64{"5": 1000})

	// 2026 joint: the taxpayer converted a 10,000 code 1 payout and the
	// spouse took a plain 5,000 code 1 payout. Only the spouse owes the tax:
	// 500 on the spouse's Form 5329 (the taxpayer's has no line and is not
	// attached), Schedule 2 line 5 = 500 without the no-Form-5329 box.
	res = mustCompute(t, Input{Year: 2026, FilingStatus: "mfj", Taxpayer: person("1986-01-01"), Spouse: personP("1984-01-01"),
		W2s: []W2{w2(Taxpayer, 60000)}, Retirement: []Retirement{iraOut(10000, "1"), {Owner: Spouse, Payer: "Spouse's IRA", Gross: Dollars(5000), Taxable: Dollars(5000), Codes: "1", IRA: true}},
		OtherTaxForms: OtherTaxForms{Payouts: []PayoutFacts{{Index: 0, ConvertedToRoth: Dollars(10000)}}}})
	expectOwned(t, res, "f5329", Spouse, map[string]int64{"1": 5000, "3": 5000, "4": 500})
	if formOf(res, "f5329", Taxpayer) != nil {
		t.Error("the taxpayer's Form 5329 is attached without a line")
	}
	expect(t, res, "f1040", map[string]int64{"4b": 15000})
	expect(t, res, "f1040s2", map[string]int64{"5": 500})
	if res.Form("f1040s2").Checks["5.no_5329"] {
		t.Error("the no-Form-5329 box is checked although Form 5329 carries the tax")
	}

	// Control: 6,000 of a 10,000 code 1 payout converted: line 1 = 4,000;
	// tax 400 on Form 5329.
	res = mustCompute(t, early(2026, iraOut(10000, "1"), PayoutFacts{Index: 0, ConvertedToRoth: Dollars(6000)}))
	expectOwned(t, res, "f5329", Taxpayer, map[string]int64{"1": 4000, "3": 4000, "4": 400})
	expect(t, res, "f1040s2", map[string]int64{"5": 400})
}

// On a joint return each spouse files their own Form 5329; once one is
// needed, the code 1 tax of the other goes on a Form 5329 too.
func TestForm5329Spouses(t *testing.T) {
	// Taxpayer, 45: a 10,000 code 1 IRA payout: line 1 = 10,000; tax 1,000.
	// Spouse, 40, wages 50,000: 9,000 into a traditional IRA (limit 7,500):
	// 1,500 excess, 6% = 90. 2026 Schedule 2 line 5 = 1,000, line 18 = 90.
	res := mustCompute(t, Input{Year: 2026, FilingStatus: "mfj", Taxpayer: person("1981-01-01"), Spouse: personP("1986-01-01"),
		W2s: []W2{w2(Taxpayer, 80000), w2(Spouse, 50000)}, Retirement: []Retirement{iraOut(10000, "1")},
		Adjustments:   AdjustmentItems{IRA: []IRAContribution{{Owner: Spouse, Traditional: Dollars(9000)}}},
		OtherTaxForms: OtherTaxForms{IRAs: []IRAFacts{{Owner: Spouse, YearEndValue: Dollars(9000)}}}})
	expectOwned(t, res, "f5329", Taxpayer, map[string]int64{"1": 10000, "3": 10000, "4": 1000})
	expectOwned(t, res, "f5329", Spouse, map[string]int64{"15": 1500, "16": 1500, "17": 90})
	expect(t, res, "f1040s2", map[string]int64{"5": 1000, "18": 90})
	if res.Form("f1040s2").Checks["5.no_5329"] {
		t.Error("the no-Form-5329 box is checked")
	}
}

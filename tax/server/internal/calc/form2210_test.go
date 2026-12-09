package calc

import (
	"strings"
	"testing"
)

// penaltyRet is a return with only what Form 2210 reads: tax after credits
// (line 22), withholding, estimated payments and last year's numbers.
func penaltyRet(t *testing.T, year int, status string, tax, withheld int64, prior *PriorYearTax, pays ...DatedPayment) *ret {
	t.Helper()
	r := newTestRet(t, year, status)
	r.l22, r.l24, r.l25a = tax, tax, withheld
	var paid int64
	for _, p := range pays {
		paid += p.Amount.Cents
	}
	r.in.Payments.Estimated = Cents(paid)
	r.in.PaymentForms.Prior = prior
	r.in.PaymentForms.Estimated.Payments = pays
	r.l26 = dollars(paid)
	r.l37 = max0(tax - withheld - dollars(paid))
	return r
}

func pay(date string, d int64) DatedPayment { return DatedPayment{Date: date, Amount: Dollars(d)} }

func run2210(t *testing.T, r *ret) *Form {
	t.Helper()
	if err := form2210(r); err != nil {
		t.Fatal(err)
	}
	for _, f := range r.forms {
		if f.ID == "f2210" {
			return f
		}
	}
	return nil
}

func lines(f *Form, keys ...string) []int64 {
	out := make([]int64, len(keys))
	for i, k := range keys {
		out[i] = f.Lines[k]
	}
	return out
}

func eq(a, b []int64) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// The worked example 2210-1 of the other-taxes research (section 11.5),
// checked again here against the 2025 Instructions for Form 2210: 2024 AGI
// $180,000 (over $150,000, so 110%) and 2024 tax $30,000; 2025 tax $45,000;
// withholding $32,000. Line 5 = 40,500; line 8 = 33,000; line 9 = 33,000;
// installments 8,250; withholding 8,000 per due date. Underpayments (a) 250,
// (b) 500, (c) 750, (d) 1,000, each paid by the next quarter's withholding.
// Worksheet at 7%/365: (a) 250 x 61 days = 2.92; (b) 500 x 15 = 1.44 and
// x 77 = 7.38; (c) 750 x 15 = 2.16, x 92 = 13.23, x 15 = 2.16; (d) 1,000 x
// 90 = 17.26 (until April 15, 2026). Total 46.55: penalty 47.
func TestForm2210Example1(t *testing.T) {
	r := penaltyRet(t, 2025, "single", 45000, 32000, &PriorYearTax{Tax: Dollars(30000), AGI: Dollars(180000)})
	f := run2210(t, r)
	if f == nil {
		t.Fatal("no Form 2210")
	}
	if got := lines(f, "1", "4", "5", "6", "7", "8", "9"); !eq(got, []int64{45000, 45000, 40500, 32000, 13000, 33000, 33000}) {
		t.Errorf("part I = %v", got)
	}
	if got := lines(f, "10.a", "11.a", "17.a", "11.b", "14.b", "15.b", "17.b", "17.c", "17.d"); !eq(got, []int64{8250, 8000, 250, 8000, 250, 7750, 500, 750, 1000}) {
		t.Errorf("section A = %v", got)
	}
	if f.Lines["19"] != 47 || r.penalty != 47 {
		t.Errorf("penalty %d (r.penalty %d), want 47", f.Lines["19"], r.penalty)
	}
	var cents []int64
	for _, p := range f.Explain["19"].Inputs {
		cents = append(cents, p.Cents)
	}
	if !eq(cents, []int64{292, 144, 738, 216, 1323, 216, 1726}) {
		t.Errorf("worksheet pieces %v", cents)
	}
	if !strings.Contains(f.Explain["19"].Inputs[0].Label, "61 days") {
		t.Errorf("first piece %q", f.Explain["19"].Inputs[0].Label)
	}
	if !f.Checks["9.next.yes"] || r.attached[f] {
		t.Error("the form is figured but not attached (no Part II box applies)")
	}
	if r.f1040.Lines["ws.es.required"] != 33000 || r.f1040.Lines["ws.es.penalty"] != 47 || r.f1040.Text["ws.es.rule"] != "110% of your 2024 tax" || r.f1040.Lines["ws.es.short"] != 1000 {
		t.Errorf("Form 1040 worksheet lines %v %v", r.f1040.Lines, r.f1040.Text)
	}
}

// The worked example 2210-2 of the research (section 11.5 and its
// reconciliation note 15): 2025 AGI $120,000, 2025 tax $20,000, 2026 tax
// $30,000, no withholding. Line 9 = 20,000, installments 5,000.
//   - 5,000 paid on each due date: no penalty.
//   - 20,000 paid on January 15, 2027: underpayments of 5,000 from April 15,
//     June 15 and September 15 until January 15. At 6% (April 16 to June
//     30), 7% (July to December) and the 8% estimate for January 2027:
//     (a) 62.47 + 88.22 + 88.22 + 16.44; (b) 12.33 + 88.22 + 88.22 + 16.44;
//     (c) 14.38 + 88.22 + 16.44 = 579.60, penalty 580.
func TestForm2210Example2(t *testing.T) {
	prior := &PriorYearTax{Tax: Dollars(20000), AGI: Dollars(120000)}
	r := penaltyRet(t, 2026, "single", 30000, 0, prior, pay("2026-04-15", 5000), pay("2026-06-15", 5000), pay("2026-09-15", 5000), pay("2027-01-15", 5000))
	run2210(t, r)
	if r.penalty != 0 {
		t.Errorf("on-time installments: penalty %d", r.penalty)
	}
	r = penaltyRet(t, 2026, "single", 30000, 0, prior, pay("2027-01-15", 20000))
	f := run2210(t, r)
	if f == nil || f.Lines["19"] != 580 || r.penalty != 580 {
		t.Fatalf("late payment: penalty %v", f)
	}
	if got := lines(f, "17.a", "17.b", "17.c", "17.d", "16.c"); !eq(got, []int64{5000, 5000, 5000, 0, 10000}) {
		t.Errorf("section A %v", got)
	}
	var sum int64
	estimated := false
	for _, p := range f.Explain["19"].Inputs {
		sum += p.Cents
		if strings.Contains(p.Label, "estimated rate") {
			estimated = true
		}
	}
	if sum != 57960 || !estimated {
		t.Errorf("worksheet total %d cents; the January 2027 rate is marked an estimate: %v", sum, estimated)
	}
	// Filing and paying in full by February 1, 2027 takes the place of the
	// January installment (IRC 6654(h)): three on-time installments and the
	// balance paid on January 25 owe nothing. Filing in April, the January
	// installment of 5,000 is short for 90 days at 8%: 98.63, so 99.
	r = penaltyRet(t, 2026, "single", 30000, 0, prior, pay("2026-04-15", 5000), pay("2026-06-15", 5000), pay("2026-09-15", 5000))
	r.in.PaymentForms.FiledDate = "2027-01-25"
	run2210(t, r)
	if r.penalty != 0 {
		t.Errorf("filed by February 1: penalty %d", r.penalty)
	}
	r = penaltyRet(t, 2026, "single", 30000, 0, prior, pay("2026-04-15", 5000), pay("2026-06-15", 5000), pay("2026-09-15", 5000))
	run2210(t, r)
	if r.penalty != 99 {
		t.Errorf("filed in April: penalty %d, want 99", r.penalty)
	}
}

// Example 3 of the 2025 Instructions for Form 2210 (p. 6): installments of
// $4,000; payments of $2,000 on April 30, $3,000 on June 15, $4,000 on
// September 15 and $4,000 on January 15. Line 1a: (a) 4,000, (b) to (d)
// 3,000 each. Line 1b, column (a): 04/30 $2,000 and 06/15 $2,000 (Example
// 4: 15 and 61 days); column (b) paid 09/15; column (c) paid 01/15; column
// (d) unpaid until April 15. At 7%/365: (a) 5.75 + 23.40; (b) 8.63 + 44.30;
// (c) 8.63 + 52.93 + 8.63; (d) 51.78. Total 204.05: penalty 204.
func TestForm2210InstructionsExample3(t *testing.T) {
	r := penaltyRet(t, 2025, "single", 20000, 0, &PriorYearTax{Tax: Dollars(16000), AGI: Dollars(100000)},
		pay("2025-04-30", 2000), pay("2025-06-15", 3000), pay("2025-09-15", 4000), pay("2026-01-15", 4000))
	f := run2210(t, r)
	if got := lines(f, "9", "17.a", "17.b", "17.c", "17.d"); !eq(got, []int64{16000, 4000, 3000, 3000, 3000}) {
		t.Errorf("section A %v", got)
	}
	var cents []int64
	for _, p := range f.Explain["19"].Inputs {
		cents = append(cents, p.Cents)
	}
	if !eq(cents, []int64{575, 2340, 863, 4430, 863, 5293, 863, 5178}) || r.penalty != 204 {
		t.Errorf("pieces %v, penalty %d", cents, r.penalty)
	}
	if !strings.Contains(f.Explain["19"].Inputs[0].Label, "15 days") || !strings.Contains(f.Explain["19"].Inputs[1].Label, "61 days") {
		t.Errorf("days: %q, %q", f.Explain["19"].Inputs[0].Label, f.Explain["19"].Inputs[1].Label)
	}
}

// Example 2 of the instructions (p. 4): a $500 underpayment after April 15
// is paid first by the $1,200 paid on June 10, so it runs 56 days, and $700
// is left for the June installment of $1,200 (underpayment $500, paid
// September 15). At 7%: 500 x 56/365 = 5.37; 500 x 15 = 1.44 and x 77 =
// 7.38. Total 14.19: penalty 14.
func TestForm2210InstructionsExample2(t *testing.T) {
	r := penaltyRet(t, 2025, "single", 6000, 0, &PriorYearTax{Tax: Dollars(4800), AGI: Dollars(50000)},
		pay("2025-04-15", 700), pay("2025-06-10", 1200), pay("2025-09-15", 1700), pay("2026-01-15", 1200))
	f := run2210(t, r)
	if got := lines(f, "10.a", "17.a", "17.b", "17.c", "17.d"); !eq(got, []int64{1200, 500, 500, 0, 0}) {
		t.Errorf("section A %v", got)
	}
	if !strings.Contains(f.Explain["19"].Inputs[0].Label, "56 days") || r.penalty != 14 {
		t.Errorf("first piece %q, penalty %d", f.Explain["19"].Inputs[0].Label, r.penalty)
	}
}

// Line 10 is "25% (0.25) of line 9" in each column, and withholding counts
// one-fourth on each due date: every column gets the same rounded quarter.
//   - 2026: line 9 = 14,203 (last year's tax, under line 5 = 27,000), a
//     quarter 3,550.75: 3,551 in every column; withholding 6,002, a quarter
//     1,500.50: 1,501 in every column. Column (a): 3,551 - 1,501 = 2,050
//     short. Column (b): the 1,501 first pays the 2,050 (line 14), so line
//     15 is 0, line 16 549 and line 17 3,551. Column (c): line 14 = 549 +
//     3,551 = 4,100, line 16 2,599, line 17 3,551. Column (d): line 14 =
//     2,599 + 3,551 = 6,150, line 17 3,551.
//   - 2025: withholding 18,002, a quarter 4,500.50: 4,501 in every column.
func TestForm2210QuarterInEachColumn(t *testing.T) {
	r := penaltyRet(t, 2026, "single", 30000, 6002, &PriorYearTax{Tax: Dollars(14203), AGI: Dollars(100000)})
	f := run2210(t, r)
	if f == nil {
		t.Fatal("no Form 2210")
	}
	if got := lines(f, "9", "10.a", "10.b", "10.c", "10.d"); !eq(got, []int64{14203, 3551, 3551, 3551, 3551}) {
		t.Errorf("line 10 %v", got)
	}
	if got := lines(f, "11.a", "11.b", "11.c", "11.d"); !eq(got, []int64{1501, 1501, 1501, 1501}) {
		t.Errorf("line 11 %v", got)
	}
	if got := lines(f, "17.a", "14.b", "15.b", "16.b", "17.b", "14.c", "16.c", "17.c", "14.d", "15.d", "17.d"); !eq(got, []int64{2050, 2050, 0, 549, 3551, 4100, 2599, 3551, 6150, 0, 3551}) {
		t.Errorf("section A %v", got)
	}
	r = penaltyRet(t, 2025, "single", 25000, 18002, &PriorYearTax{Tax: Dollars(22000), AGI: Dollars(140000)})
	f = run2210(t, r)
	if f == nil || !eq(lines(f, "10.a", "10.d", "11.a", "11.b", "11.c", "11.d"), []int64{5500, 5500, 4501, 4501, 4501, 4501}) {
		t.Errorf("2025 withholding quarters: %v", f)
	}
}

// June 15, 2025 was a Sunday: a payment on Monday, June 16 counts as made
// on June 15 (column (b)), so on-time payments owe nothing.
func TestForm2210WeekendDueDate(t *testing.T) {
	r := penaltyRet(t, 2025, "single", 20000, 0, &PriorYearTax{Tax: Dollars(16000), AGI: Dollars(100000)},
		pay("2025-04-15", 4000), pay("2025-06-16", 4000), pay("2025-09-15", 4000), pay("2026-01-15", 4000))
	f := run2210(t, r)
	if r.penalty != 0 || f != nil && f.Lines["17.b"] != 0 {
		t.Errorf("penalty %d", r.penalty)
	}
}

// Part I exceptions and Part II boxes.
func TestForm2210Rules(t *testing.T) {
	prior := &PriorYearTax{Tax: Dollars(30000), AGI: Dollars(180000)}
	// Under $1,000 after withholding: no penalty, no form, but the worksheet
	// lines are there.
	r := penaltyRet(t, 2026, "single", 10000, 9500, prior)
	if f := run2210(t, r); f != nil || r.penalty != 0 || r.f1040.Lines["ws.es.tax"] != 10000 {
		t.Errorf("under $1,000: form %v, penalty %d", f, r.penalty)
	}
	// No tax last year (a full-year return): no penalty.
	r = penaltyRet(t, 2026, "single", 20000, 0, &PriorYearTax{Tax: Cents(0), AGI: Dollars(20000)})
	if f := run2210(t, r); f != nil || r.penalty != 0 || r.f1040.Lines["ws.es.required"] != 0 {
		t.Errorf("no prior liability: form %v, penalty %d", f, r.penalty)
	}
	// Last year unknown: figured with 90% only, kept off line 38, with a
	// note giving the most it can be, and no form. Line 9 = 40,500,
	// installments 10,125; withholding 8,000 a quarter.
	r = penaltyRet(t, 2025, "single", 45000, 32000, nil)
	if f := run2210(t, r); f != nil || r.penalty != 0 || r.f1040.Lines["ws.es.penalty"] == 0 || r.f1040.Lines["ws.es.required"] != 40500 {
		t.Errorf("unknown prior year: form %v, penalty %d, worksheet %d", f, r.penalty, r.f1040.Lines["ws.es.penalty"])
	}
	noteWith := func(r *ret, s string) bool {
		for _, n := range r.notes {
			if n.Form == "f2210" && strings.Contains(n.Message, s) {
				return true
			}
		}
		return false
	}
	if !noteWith(r, "Last year in 8 numbers") {
		t.Error("missing note about last year's numbers")
	}
	// The same with a waiver asked for (box B): still no form (its line 19
	// would show a penalty that line 38 leaves out).
	r = penaltyRet(t, 2025, "single", 45000, 32000, nil)
	r.in.PaymentForms.Estimated.Waiver, r.in.PaymentForms.Estimated.WaiverAmount = "part", Dollars(20)
	if f := run2210(t, r); f != nil || r.penalty != 0 || !noteWith(r, "The waiver you asked for goes on Form 2210 then") {
		t.Errorf("unknown prior year with box B: form %v, penalty %d", f, r.penalty)
	}
	// No return last year: the 90% rule is all there is, and the penalty is
	// figured.
	r = penaltyRet(t, 2025, "single", 45000, 32000, &PriorYearTax{NoFullYearReturn: true})
	run2210(t, r)
	if r.penalty == 0 {
		t.Error("no prior return: the penalty is figured on 90%")
	}
	// Box A, a waiver of the whole penalty: page 1 attached, and only page 1
	// is filed (ws.file.pages); nothing on line 38.
	r = penaltyRet(t, 2025, "single", 45000, 32000, prior)
	r.in.PaymentForms.Estimated.Waiver = "all"
	f := run2210(t, r)
	if r.penalty != 0 || !f.Checks["part2.box_A"] || !r.attached[f] || f.Lines["19"] != 0 || f.Lines["10.a"] != 0 || f.Text["ws.file.pages"] != "1" {
		t.Errorf("box A: penalty %d, lines %v", r.penalty, f.Lines)
	}
	// Box B, part waived: 47 less 20; the whole form is filed.
	r = penaltyRet(t, 2025, "single", 45000, 32000, prior)
	r.in.PaymentForms.Estimated.Waiver, r.in.PaymentForms.Estimated.WaiverAmount = "part", Dollars(20)
	f = run2210(t, r)
	if r.penalty != 27 || f.Lines["19"] != 27 || !f.Checks["part2.box_B"] || !r.attached[f] || f.Text["ws.file.pages"] != "" {
		t.Errorf("box B: penalty %d", r.penalty)
	}
	// Box E: joint now, not last year, and line 8 is the smaller: page 1 is
	// filed even with no penalty. Line 5 = 27,000 > line 8 = 22,000 (110%);
	// withholding 25,000 covers line 9.
	r = penaltyRet(t, 2026, "mfj", 30000, 25000, &PriorYearTax{Tax: Dollars(20000), AGI: Dollars(160000)})
	f = run2210(t, r)
	if f == nil || !f.Checks["part2.box_E"] || !f.Checks["9.next.no"] || !r.attached[f] || r.penalty != 0 || f.Lines["8"] != 22000 || f.Text["ws.file.pages"] != "1" {
		t.Errorf("box E: %v", f)
	}
	// Box E with a penalty and no other box: the penalty is figured for line
	// 38 and the household's copy, but only page 1 is filed.
	r = penaltyRet(t, 2026, "mfj", 30000, 15000, &PriorYearTax{Tax: Dollars(20000), AGI: Dollars(160000)})
	f = run2210(t, r)
	if f == nil || !f.Checks["part2.box_E"] || r.penalty == 0 || f.Lines["19"] != r.penalty || f.Text["ws.file.pages"] != "1" {
		t.Errorf("box E with a penalty: %v", f)
	}
	// Married filing separately: 110% applies above $75,000 of last year's
	// income.
	r = penaltyRet(t, 2026, "mfs", 30000, 0, &PriorYearTax{Tax: Dollars(20000), AGI: Dollars(80000)})
	if f := run2210(t, r); f == nil || f.Lines["8"] != 22000 {
		t.Errorf("separate return over $75,000: %v", f)
	}
	// Undated payments on line 26 count on the last installment date.
	r = penaltyRet(t, 2026, "single", 30000, 0, &PriorYearTax{Tax: Dollars(20000), AGI: Dollars(120000)})
	r.in.Payments.Estimated = Dollars(20000)
	run2210(t, r)
	if r.penalty != 580 {
		t.Errorf("undated payments: penalty %d, want 580 (as if paid January 15)", r.penalty)
	}
}

// A whole 2026 return: single, wages $100,000, $8,000 withheld; 2025 tax
// $10,000 on AGI $90,000. Taxable income 83,900; Tax Table row 83,900 to
// 83,950, middle 83,925: 5,800 + 22% x 33,525 = 13,175.50, so 13,176; owed
// 5,176. Form 2210: line 5 = 11,858; line 8 = 10,000 (100%); line 9 =
// 10,000; installments 2,500; withholding 2,000 a quarter. Underpayments
// 500, 1,000, 1,500 and 2,000. At 6%, 7%, 7% and the 8% estimate: (a) 500 x
// 61 x 6% = 5.01; (b) 1,000 x 15 x 6% = 2.47, x 77 x 7% = 14.77; (c) 1,500 x
// 15 x 7% = 4.32, x 92 x 7% = 26.47, x 15 x 8% = 4.93; (d) 2,000 x 90 x 8% =
// 39.45. Total 97.42: line 38 = 97, line 37 = 5,273. Form 1040-V line 3 =
// 5,273.
func TestPenaltyOnTheReturn(t *testing.T) {
	in := Input{Year: 2026, FilingStatus: "single", Taxpayer: person("1980-05-05"),
		W2s:          []W2{{Owner: Taxpayer, Employer: "Acme", Wages: Dollars(100000), FedWithheld: Dollars(8000)}},
		PaymentForms: PaymentForms{Prior: &PriorYearTax{Tax: Dollars(10000), AGI: Dollars(90000)}}}
	res := mustCompute(t, in)
	expect(t, res, "f1040", map[string]int64{"15": 83900, "16": 13176, "22": 13176, "24a": 13176, "25a": 8000, "33": 8000, "37": 5273, "38": 97})
	expect(t, res, "f1040v", map[string]int64{"3": 5273})
	if attached(res, "f2210") {
		t.Error("Form 2210 is not attached when no Part II box applies")
	}
	var f2210 *Form
	for _, f := range res.Unused {
		if f.ID == "f2210" {
			f2210 = f
		}
	}
	if f2210 == nil || f2210.Lines["19"] != 97 || f2210.Lines["9"] != 10000 {
		t.Fatalf("Form 2210 among the forms not attached: %v", f2210)
	}
	if res.Summary.AmountOwed != 5273 {
		t.Errorf("amount owed %d", res.Summary.AmountOwed)
	}
	if !hasNote(res, "penalty for paying too little during the year is on line 38") {
		t.Error("missing note")
	}
	// With a refund the penalty comes out of it: $14,000 withheld, refund
	// 824; 2025 tax $14,000 at AGI $160,000 (110% = 15,400), so line 9 =
	// min(11,858, 15,400) = 11,858 < 14,000 withheld: no penalty.
	in.W2s[0].FedWithheld = Dollars(14000)
	in.PaymentForms.Prior = &PriorYearTax{Tax: Dollars(14000), AGI: Dollars(160000)}
	res = mustCompute(t, in)
	expect(t, res, "f1040", map[string]int64{"34": 824, "35a": 824, "38": 0})
}

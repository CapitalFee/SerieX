package calc

import (
	"strings"
	"testing"
)

// The 2026 Estimated Tax Worksheet with the return as the estimate, and the
// vouchers still ahead. Single, interest of $60,000 and no withholding; 2025
// tax $6,000 on AGI $55,000; $1,500 paid on April 10; figured on May 1, 2026.
// AGI 60,000; standard deduction 16,100; taxable income 43,900; Tax Table row
// 43,900 to 43,950, middle 43,925: 1,240 + 12% x 31,525 = 5,023. Line 12a =
// 4,520.70, so 4,521; line 12b = 6,000; line 12c = 4,521; line 14a = 4,521;
// line 15 = 1,130 (a quarter, 1,130.25, rounded). Installment 1 (April 15)
// is past. Installments of 1,130 each: voucher 2 = 2 x 1,130 - 1,500 = 760,
// voucher 3 = 3 x 1,130 - 1,500 - 760 = 1,130, voucher 4 = 1,130.
//
// Form 2210 projects the penalty if nothing more is paid: installments of
// 1,130 in each column (25% of line 9, rounded); the April payment covers
// (a) and leaves 370 for (b): underpayments (b) 760 from June 15, (c) 1,130
// from September 15, (d) 1,130 from January 15, all unpaid until April 15,
// 2027. (b) 760 x 15 x 6% = 1.87, x 92 x 7% = 13.41 twice, x 105 x 8% =
// 17.49; (c) 1,130 x 15 x 7% = 3.25, x 92 x 7% = 19.94, x 105 x 8% = 26.01;
// (d) 1,130 x 90 x 8% = 22.29. Total 117.67: line 38 = 118, line 37 = 3,523
// + 118 = 3,641.
func TestForm1040ESVouchers(t *testing.T) {
	in := Input{Year: 2026, FilingStatus: "single", Taxpayer: person("1975-05-05"),
		Interest: []Interest{{Payer: "Bank", Interest: Dollars(60000)}},
		Payments: PaymentItems{Estimated: Dollars(1500)},
		PaymentForms: PaymentForms{AsOf: "2026-05-01", Prior: &PriorYearTax{Tax: Dollars(6000), AGI: Dollars(55000)},
			Estimated: EstimatedTax{Payments: []DatedPayment{{Date: "2026-04-10", Amount: Dollars(1500)}}}}}
	res := mustCompute(t, in)
	expect(t, res, "f1040", map[string]int64{"11a": 60000, "15": 43900, "16": 5023, "26": 1500, "38": 118, "37": 3641,
		"ws.es.voucher.2": 760, "ws.es.voucher.3": 1130, "ws.es.voucher.4": 1130,
		"ws.es.required": 4521, "ws.es.estimated": 1500, "ws.es.short": 3021, "ws.es.penalty": 118})
	if res.Form("f1040").Text["ws.es.rule"] != "90% of your 2026 tax" {
		t.Errorf("rule %q", res.Form("f1040").Text["ws.es.rule"])
	}
	f := res.Form("f1040es")
	if f == nil {
		t.Fatal("Form 1040-ES not attached")
	}
	expect(t, res, "f1040es", map[string]int64{"1": 60000, "2a": 16100, "2d": 16100, "3": 43900, "4": 5023, "6": 5023, "8": 5023,
		"11a": 5023, "11c": 5023, "12a": 4521, "12b": 6000, "12c": 4521, "13": 0, "14a": 4521, "14b": 5023, "15": 1130,
		"voucher1.amount": 0, "voucher2.amount": 760, "voucher3.amount": 1130, "voucher4.amount": 1130,
		"record.row1.a": 1130, "record.row1.d": 1500, "record.row1.f": 1500, "record.row2.a": 1130, "record.row3.a": 1130, "record.row4.a": 1130, "record.total.d": 1500})
	// Form 2210 asks for the same quarter in every column (line 10).
	f2210 := res.Form("f2210")
	for _, l := range res.Unused {
		if l.ID == "f2210" {
			f2210 = l
		}
	}
	if f2210 == nil || !eq(lines(f2210, "10.a", "10.b", "10.c", "10.d", "17.b"), []int64{1130, 1130, 1130, 1130, 760}) {
		t.Errorf("Form 2210 section A: %v", f2210)
	}
	if _, ok := f.Lines["voucher1.amount"]; ok {
		t.Error("no voucher for a past due date")
	}
	if f.Text["record.row1.b"] != "04/10/2026" || !f.Checks["14a.no"] || !f.Checks["14b.no"] {
		t.Errorf("record date %q, checks %v", f.Text["record.row1.b"], f.Checks)
	}
	f1040 := res.Form("f1040")
	if f1040.Text["ws.es.due.1"] != "2026-04-15" || f1040.Text["ws.es.due.4"] != "2027-01-15" {
		t.Errorf("due dates %v", f1040.Text)
	}
	if _, ok := f1040.Lines["ws.es.voucher.1"]; ok {
		t.Error("installment 1 is past")
	}
	// Next year's safe amount from this return: 100% of the 2026 tax
	// (5,023; AGI is under $150,000) with no withholding expected: four equal
	// parts of 1,256 (a quarter, 1,255.75, rounded), due April 15, June 15,
	// September 15, 2027 and January 18, 2028.
	expect(t, res, "f1040", map[string]int64{"ws.es.next.base": 5023, "ws.es.next.required": 5023, "ws.es.next.withheld": 0, "ws.es.next.topay": 5023,
		"ws.es.next.voucher.1": 1256, "ws.es.next.voucher.2": 1256, "ws.es.next.voucher.3": 1256, "ws.es.next.voucher.4": 1256})
	if f1040.Text["ws.es.next.rule"] != "100% of your 2026 tax" || f1040.Text["ws.es.next.due.4"] != "2028-01-18" {
		t.Errorf("next year texts %v", f1040.Text)
	}

	// Last year's overpayment of $500 applied (counted on April 15), figured
	// on March 1 so every installment is ahead: line 15 = 1,130 - 500 = 630;
	// vouchers 630, 2 x 1,130 - 500 - 630 = 1,130, 1,130 and 1,130.
	in.Payments.Estimated = Dollars(500)
	in.PaymentForms.AsOf = "2026-03-01"
	in.PaymentForms.Estimated = EstimatedTax{AppliedFromPriorYear: Dollars(500)}
	res = mustCompute(t, in)
	expect(t, res, "f1040es", map[string]int64{"15": 630, "voucher1.amount": 630, "voucher2.amount": 1130, "voucher3.amount": 1130, "voucher4.amount": 1130,
		"record.row1.e": 500, "record.row1.f": 500, "record.total.e": 500})

	// Figured after the year (no as-of date): no voucher of 2026 is ahead,
	// so no Form 1040-ES.
	in.PaymentForms.AsOf = ""
	res = mustCompute(t, in)
	if attached(res, "f1040es") {
		t.Error("no 2026 voucher after the year")
	}
	for _, f := range res.Unused {
		if f.ID == "f1040es" {
			t.Error("no unused Form 1040-ES either")
		}
	}
}

// Next year's safe amount above $150,000 of income (110%), with the
// overpayment applied to next year taking the place of the first payments.
// Single, wages $160,000, $30,000 withheld. Taxable income 143,900; tax by
// the 2026 rate schedule: 1,240 + 12% x 38,000 + 22% x 55,300 + 24% x
// 38,200 = 1,240 + 4,560 + 12,166 + 9,168 = 27,134. Overpaid 2,866, of which
// 1,866 applied to 2027 (line 36).
func TestForm1040ESNextYear(t *testing.T) {
	in := Input{Year: 2026, FilingStatus: "single", Taxpayer: person("1975-05-05"),
		W2s:      []W2{{Owner: Taxpayer, Employer: "Acme", Wages: Dollars(160000), FedWithheld: Dollars(30000)}},
		Payments: PaymentItems{AppliedToNextYear: Dollars(1866)}}
	res := mustCompute(t, in)
	// 110% of 27,134 = 29,847.40, so 29,847; withholding expected the same
	// as 2026 (30,000): nothing to pay.
	expect(t, res, "f1040", map[string]int64{"24a": 27134, "34": 2866, "36": 1866, "35a": 1000,
		"ws.es.next.base": 27134, "ws.es.next.required": 29847, "ws.es.next.withheld": 30000, "ws.es.next.topay": 0,
		"ws.es.next.voucher.1": 0, "ws.es.next.voucher.4": 0})
	if res.Form("f1040").Text["ws.es.next.rule"] != "110% of your 2026 tax" {
		t.Errorf("rule %q", res.Form("f1040").Text["ws.es.next.rule"])
	}
	// $20,000 of withholding expected in 2027: 9,847 to pay, in installments
	// of 2,462 (2,461.75 rounded); the 1,866 applied comes off first: 596,
	// 2,462, 2,462, 2,462.
	w := Dollars(20000)
	in.PaymentForms.Estimated.NextYearWithholding = &w
	res = mustCompute(t, in)
	expect(t, res, "f1040", map[string]int64{"ws.es.next.withheld": 20000, "ws.es.next.topay": 9847,
		"ws.es.next.voucher.1": 596, "ws.es.next.voucher.2": 2462, "ws.es.next.voucher.3": 2462, "ws.es.next.voucher.4": 2462})
	// Filed on June 1, 2027: the April 15 payment is past, so the June
	// payment catches it up: 4,924 - 1,866 = 3,058.
	in.PaymentForms.AsOf = "2027-06-01"
	res = mustCompute(t, in)
	f1040 := res.Form("f1040")
	if _, ok := f1040.Lines["ws.es.next.voucher.1"]; ok || f1040.Lines["ws.es.next.voucher.2"] != 3058 {
		t.Errorf("late filer: %v", f1040.Lines)
	}
}

// Withholding covers the year: the remaining installment says nothing is
// needed (the design's Home: "Jan 15, 2027 No estimated payment needed").
func TestForm1040ESNotNeeded(t *testing.T) {
	in := Input{Year: 2026, FilingStatus: "single", Taxpayer: person("1975-05-05"),
		W2s:          []W2{{Owner: Taxpayer, Employer: "Acme", Wages: Dollars(100000), FedWithheld: Dollars(14000)}},
		PaymentForms: PaymentForms{AsOf: "2026-11-01", Prior: &PriorYearTax{Tax: Dollars(12000), AGI: Dollars(95000)}}}
	res := mustCompute(t, in)
	f1040 := res.Form("f1040")
	v, ok := f1040.Lines["ws.es.voucher.4"]
	if !ok || v != 0 || attached(res, "f1040es") {
		t.Errorf("voucher 4 %d (%v), form attached %v", v, ok, attached(res, "f1040es"))
	}
	if e := f1040.Explain["ws.es.voucher.4"]; !strings.Contains(e.Formula, "No estimated payment is needed") || !strings.Contains(e.Label, "Jan 15, 2027") {
		t.Errorf("explanation %+v", e)
	}
	for _, k := range []string{"ws.es.voucher.1", "ws.es.voucher.2", "ws.es.voucher.3"} {
		if _, ok := f1040.Lines[k]; ok {
			t.Errorf("%s is past", k)
		}
	}
	// The 2210 lines: tax 13,176, withholding 14,000, safe amount the smaller
	// of 11,858 and 12,000.
	expect(t, res, "f1040", map[string]int64{"ws.es.tax": 13176, "ws.es.withheld": 14000, "ws.es.required": 11858, "ws.es.short": 0, "ws.es.penalty": 0})
}

// Form 4868 and Form 1040-V. The 2026 return of TestPenaltyOnTheReturn: total
// tax 13,176, payments 8,000, owed 5,176 plus the 97 penalty.
func TestForms4868And1040V(t *testing.T) {
	in := Input{Year: 2026, FilingStatus: "single", Taxpayer: person("1980-05-05"),
		W2s:          []W2{{Owner: Taxpayer, Employer: "Acme", Wages: Dollars(100000), FedWithheld: Dollars(8000)}},
		PaymentForms: PaymentForms{Prior: &PriorYearTax{Tax: Dollars(10000), AGI: Dollars(90000)}, Extension: Extension{Request: true, OutOfCountry: true}}}
	res := mustCompute(t, in)
	expect(t, res, "f4868", map[string]int64{"4": 13176, "5": 8000, "6": 5176, "7": 5176})
	f := res.Form("f4868")
	if !f.Checks["8"] || f.Text["ws.due"] != "2027-04-15" || f.Text["ws.extended"] != "2027-10-15" {
		t.Errorf("Form 4868 %v %v", f.Checks, f.Text)
	}
	expect(t, res, "f1040v", map[string]int64{"3": 5273})
	if res.Form("f1040v").Text["ws.due"] != "2027-04-15" {
		t.Error("voucher due date")
	}
	// Forms 1040-V and 4868 come last, after the attached forms.
	n := len(res.Forms)
	if res.Forms[n-2].ID != "f1040v" || res.Forms[n-1].ID != "f4868" {
		t.Errorf("order: %s, %s", res.Forms[n-2].ID, res.Forms[n-1].ID)
	}
	// $3,000 sent with the extension and already on the return (Schedule 3
	// line 10): line 5 leaves it out; line 7 is the amount chosen.
	paying := Dollars(3000)
	in.Payments.ExtensionPayment = Dollars(3000)
	in.PaymentForms.Extension.Paying = &paying
	in.PaymentForms.Prior = nil
	res = mustCompute(t, in)
	expect(t, res, "f1040", map[string]int64{"33": 11000, "37": 2176})
	expect(t, res, "f4868", map[string]int64{"4": 13176, "5": 8000, "6": 5176, "7": 3000})
	// No amount chosen: line 7 is the payment already on Schedule 3 line 10,
	// not the whole balance.
	in.PaymentForms.Extension.Paying = nil
	in.Payments.ExtensionPayment = Dollars(2500)
	res = mustCompute(t, in)
	expect(t, res, "f4868", map[string]int64{"5": 8000, "6": 5176, "7": 2500})
	in.PaymentForms.Extension.Paying = &paying
	in.Payments.ExtensionPayment = Dollars(3000)
	// A voucher for part of the amount, or none when paying online.
	part := Dollars(1000)
	in.PaymentForms.VoucherAmount = &part
	res = mustCompute(t, in)
	expect(t, res, "f1040v", map[string]int64{"3": 1000})
	zero := Dollars(0)
	in.PaymentForms.VoucherAmount = &zero
	if res = mustCompute(t, in); attached(res, "f1040v") {
		t.Error("no voucher when paying online")
	}
	// A refund: no voucher. No extension asked: no Form 4868.
	in = Input{Year: 2025, FilingStatus: "single", Taxpayer: person("1980-05-05"), W2s: []W2{{Owner: Taxpayer, Employer: "Acme", Wages: Dollars(50000), FedWithheld: Dollars(9000)}}}
	res = mustCompute(t, in)
	if attached(res, "f1040v") || attached(res, "f4868") {
		t.Error("refund: no voucher, no extension")
	}
	// 2025 uses line 24.
	in.PaymentForms.Extension.Request = true
	res = mustCompute(t, in)
	if f := res.Form("f4868"); f == nil || f.Lines["4"] != res.Form("f1040").Lines["24"] || f.Lines["6"] != 0 || f.Checks["10"] {
		t.Errorf("2025 Form 4868 %v", f)
	}
}

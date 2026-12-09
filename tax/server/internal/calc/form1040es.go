package calc

import (
	"fmt"
	"time"

	"seriextax/internal/taxdata"
)

// Form 1040-ES, Estimated Tax for Individuals. For the return's own year it
// fills the Estimated Tax Worksheet with this return as the estimate, the
// Record of Estimated Tax Payments, and the vouchers of the installments
// still ahead (final-ux 9.4). A missed installment is caught up on the next
// voucher, as Publication 505 says for amended estimated tax. The form is
// attached only when a voucher is still ahead, so it lands in the Payments
// file; the IRS has no voucher for a past due date.
//
// Each installment is 25% of the amount to pay, rounded to whole dollars
// (worksheet line 15), the same quarter as Form 2210 line 10.
//
// It also works out next year's safe amount from this return: 100% of this
// year's tax, or 110% when this year's adjusted gross income is over
// $150,000 ($75,000 married filing separately), less the withholding
// expected next year (this year's, unless given), in four equal parts, the
// first reduced by the overpayment applied to next year (line 36). Next year's
// vouchers need next year's Form 1040-ES, so these are only amounts, and
// they know nothing of payments already made for next year: when the
// household has next year as a year of its own, that year's run (with this
// return as its PriorYearTax) is the one to use.
//
// Form 1040 gets worksheet lines (whole dollars) for the screens:
// ws.es.voucher.1 to 4 (what to pay on each installment date still ahead)
// with the text ws.es.due.1 to 4 (the due dates, YYYY-MM-DD); and for next
// year ws.es.next.base (this year's tax as next year's rules count it),
// ws.es.next.required, ws.es.next.withheld, ws.es.next.topay and
// ws.es.next.voucher.1 to 4, with the texts ws.es.next.due.1 to 4 and
// ws.es.next.rule.
func init() { register(SlotAfterReturn, "f1040es", form1040ES) }

// esWorksheet is the Estimated Tax Worksheet with this return as the
// estimate.
type esWorksheet struct {
	l1, l2a, l2b, l2c, l2d, l3, l4, l5, l6, l7, l8, l9, l10  int64
	l11a, l11b, l11c, l12a, l12b, l12c, l13, l14a, l14b, l15 int64
	priorKnown, noLiable, required                           bool
	in10, in11b                                              []ExplainInput
}

// esRef cites the year's Form 1040-ES; the 2026 form is final, and 2027
// planning uses it until the IRS posts the 2027 form.
func (r *ret) esRef(what string) string {
	switch r.year {
	case 2025, 2026:
		return fmt.Sprintf("%d Form 1040-ES, %s", r.year, what)
	}
	return fmt.Sprintf("2026 Form 1040-ES, used for %d planning until the IRS posts the %d form, %s", r.year, r.year, what)
}

func (r *ret) esFigure(sh paySafeHarbor) esWorksheet {
	var w esWorksheet
	w.l1 = r.agi
	w.l2a = r.l12e + r.l12f
	w.l2b = r.qbi
	if r.y26() {
		w.l2c = r.s1aTotal
		w.l2d = w.l2a + w.l2b + w.l2c
	} else {
		// The 2025 worksheet came before the law that added Schedule 1-A, so
		// those deductions go with line 2a; its line 2c is the total.
		w.l2a += r.s1aTotal
		w.l2c = w.l2a + w.l2b
		w.l2d = w.l2c
	}
	w.l3 = max0(w.l1 - w.l2d)
	w.l4 = r.l16
	w.l5 = r.amt
	w.l6 = r.l18
	w.l7 = r.l21
	w.l8 = max0(w.l6 - w.l7)
	w.l9 = r.seTax
	// Line 10: the Schedule 2 taxes of 2025 lines 8 to 12, 14 to 17z and 19,
	// except those that may wait for the return (Exception 2), on this
	// year's line numbers.
	lines := []string{"8", "10", "11", "12", "14", "15", "16", "17a", "17c", "17d", "17e", "17f", "17g", "17h", "17i", "17j", "17l", "17o", "17p", "17q", "17z", "19"}
	household := "9"
	if r.y26() {
		lines = []string{"5", "18", "10", "11", "17b", "6", "7", "8", "9", "13a", "13c", "13d", "13e", "13f", "13g", "13h", "13i", "13j", "13l", "13o", "13z", "19a", "19b"}
		household = "17a"
	}
	for _, l := range lines {
		if d := r.s2v[l]; d != 0 {
			w.l10 += d
			w.in10 = append(w.in10, ln("Schedule 2 line "+l, "f1040s2:"+l, d))
		}
	}
	w.l13 = r.l25a + r.l25b + r.l25c + r.excessSS
	if hh := r.s2v[household]; hh != 0 && (w.l13 > 0 || w.l8+w.l9+w.l10-w.l13 >= sh.Minimum) {
		w.l10 += hh // Exception 1: household employment taxes
		w.in10 = append(w.in10, ln("Schedule 2 line "+household+", household employment taxes", "f1040s2:"+household, hh))
	}
	w.l11a = w.l8 + w.l9 + w.l10
	w.in11b = r.refundableCredits()
	for _, x := range w.in11b {
		w.l11b += x.Cents / 100
	}
	w.l11c = max0(w.l11a - w.l11b)
	w.l12a = mul(w.l11c, sh.CurrentYear)
	w.l12c = w.l12a
	if pr := r.in.PaymentForms.Prior; pr != nil && !pr.NoFullYearReturn {
		w.priorKnown = true
		limit := sh.HighAGI
		if r.st == "mfs" {
			limit = sh.HighAGIMFS
		}
		rate := sh.PriorYear
		if dollars(pr.AGI.Cents) > limit {
			rate = sh.PriorYearHigh
		}
		w.l12b = mul(dollars(pr.Tax.Cents), rate)
		w.l12c = min64(w.l12a, w.l12b)
		w.noLiable = pr.Tax.Cents == 0
	}
	w.l14a = w.l12c - w.l13
	w.l14b = w.l11c - w.l13
	w.required = w.l14a > 0 && w.l14b >= sh.Minimum && !w.noLiable
	if w.required {
		w.l15 = max0(mulFrac(w.l14a, 1, 4) - dollars(r.in.PaymentForms.Estimated.AppliedFromPriorYear.Cents))
	}
	return w
}

// esInstallments works out what to pay on each installment date still ahead:
// the installments due by then, each 25% of the amount to pay rounded to
// whole dollars (worksheet line 15, Form 2210 line 10), less the payments
// made by the as-of date and the vouchers before it. ahead[k] tells whether
// the installment is still ahead.
func esInstallments(topay int64, applied int64, paidBy func(k int) int64, ahead [4]bool) (vouchers [4]int64) {
	quarter := mulFrac(topay, 1, 4)
	var suggested int64
	for k := 0; k < 4; k++ {
		if !ahead[k] {
			continue
		}
		vouchers[k] = max0(int64(k+1)*quarter - applied - dollars(paidBy(k)) - suggested)
		suggested += vouchers[k]
	}
	return vouchers
}

func form1040ES(r *ret) error {
	if _, err := r.payForms(); err != nil {
		return err
	}
	py, err := paymentsFor(r.year)
	if err != nil {
		return err
	}
	sh := py.SafeHarbor.Value
	pf := &r.in.PaymentForms
	var asOf time.Time
	if pf.AsOf != "" {
		asOf, _ = payParseDay(pf.AsOf)
	}
	w := r.esFigure(sh)
	dd, _ := payDatesFor(r.year)
	f1040 := r.f1040
	wref := r.esRef("Estimated Tax Worksheet and Payment Due Dates")

	// This year's installments still ahead.
	var due [4]time.Time
	var ahead [4]bool
	for k := 0; k < 4; k++ {
		due[k] = payMustDay(dd.Installments[k])
		ahead[k] = !asOf.IsZero() && !due[k].Before(asOf)
		r.text(f1040, fmt.Sprintf("ws.es.due.%d", k+1), dd.Installments[k])
	}
	made := func(t time.Time) bool { return asOf.IsZero() || !t.After(asOf) }
	paidBy := func(k int) int64 {
		var c int64
		for _, x := range pf.Estimated.Payments {
			t, _ := payParseDay(x.Date)
			if made(t) && !t.After(due[k]) {
				c += x.Amount.Cents
			}
		}
		return c
	}
	applied := dollars(pf.Estimated.AppliedFromPriorYear.Cents)
	var vouchers [4]int64
	if w.required {
		vouchers = esInstallments(w.l14a, applied, paidBy, ahead)
	}
	anyVoucher := false
	for k := 0; k < 4; k++ {
		if !ahead[k] {
			continue
		}
		why := "Nothing to pay: withholding and the payments made cover the safe amount."
		if !w.required {
			why = "No estimated payment is needed this year."
		} else if vouchers[k] > 0 {
			anyVoucher = true
			why = fmt.Sprintf("The installments due by this date (%d x %s, a quarter of the %s to pay during the year), less the payments made so far and the payments planned on earlier dates.", k+1, payMoney(mulFrac(w.l14a, 1, 4)), payMoney(w.l14a))
		}
		r.put(f1040, fmt.Sprintf("ws.es.voucher.%d", k+1), vouchers[k], ex(fmt.Sprintf("Estimated payment due %s", due[k].Format("Jan 2, 2006")), why, wref))
	}

	r.esNextYear(w, sh, asOf)

	if !anyVoucher {
		return nil
	}
	r.esWrite(w, vouchers, ahead, due, made)
	return nil
}

// esWrite fills this year's Form 1040-ES.
func (r *ret) esWrite(w esWorksheet, vouchers [4]int64, ahead [4]bool, due [4]time.Time, made func(time.Time) bool) {
	f := r.form("f1040es")
	pf := &r.in.PaymentForms
	ref := func(line string) string { return r.esRef("Estimated Tax Worksheet line " + line) }
	r.put(f, "1", w.l1, ex("Adjusted gross income you expect", "This return's adjusted gross income (Form 1040 line 11a).", ref("1"), ln("Form 1040 line 11a", "f1040:11a", w.l1)))
	if r.y26() {
		r.put(f, "2a", w.l2a, ex("Deductions", "This return's deduction: itemized deductions, or the standard deduction plus the cash gifts of line 12f.", ref("2a"), ln("Form 1040 line 12e", "f1040:12e", r.l12e), ln("Form 1040 line 12f", "f1040:12f", r.l12f)))
		r.put(f, "2b", w.l2b, ex("Qualified business income deduction", "This return's deduction for qualified business income.", ref("2b")))
		r.put(f, "2c", w.l2c, ex("Additional deductions on Schedule 1-A", "This return's Schedule 1-A deductions.", ref("2c")))
		r.put(f, "2d", w.l2d, ex("Total deductions", "Add lines 2a, 2b and 2c.", ref("2d")))
	} else {
		r.put(f, "2a", w.l2a, ex("Deductions", "This return's itemized or standard deduction, plus its Schedule 1-A deductions (the 2025 worksheet came before them).", ref("2a"), ln("Form 1040 line 12e", "f1040:12e", r.l12e), ln("Schedule 1-A deductions", "", r.s1aTotal)))
		r.put(f, "2b", w.l2b, ex("Qualified business income deduction", "This return's deduction for qualified business income.", ref("2b")))
		r.put(f, "2c", w.l2c, ex("Total deductions", "Add lines 2a and 2b.", ref("2c")))
	}
	r.put(f, "3", w.l3, ex("Taxable income you expect", "Line 1 less the total deductions.", ref("3")))
	r.put(f, "4", w.l4, ex("Tax", "This return's tax (Form 1040 line 16), figured with the capital gain worksheets where they apply.", ref("4"), ln("Form 1040 line 16", "f1040:16", w.l4)))
	r.put(f, "5", w.l5, ex("Alternative minimum tax", "From Form 6251 (Schedule 2 line 2).", ref("5")))
	r.put(f, "6", w.l6, ex("Tax with the alternative minimum tax", "Add lines 4 and 5, and the other additions to tax of Schedule 2 line 1z (Form 1040 line 18).", ref("6"), ln("Form 1040 line 18", "f1040:18", w.l6)))
	r.put(f, "7", w.l7, ex("Credits", "This return's nonrefundable credits (Form 1040 line 21).", ref("7"), ln("Form 1040 line 21", "f1040:21", w.l7)))
	r.put(f, "8", w.l8, ex("Tax after credits", "Line 6 less line 7; if zero or less, 0.", ref("8")))
	r.put(f, "9", w.l9, ex("Self-employment tax", "This return's self-employment tax (Schedule 2 line 4).", ref("9")))
	r.put(f, "10", w.l10, ex("Other taxes", "The Schedule 2 taxes the instructions list, without those that may wait for the return (uncollected social security and Medicare tax on tips and group-term life insurance, and the others of Exception 2).", r.esRef("Instructions for the Estimated Tax Worksheet, line 10"), w.in10...))
	r.put(f, "11a", w.l11a, ex("Total tax", "Add lines 8 through 10.", ref("11a")))
	r.put(f, "11b", w.l11b, ex("Refundable credits", "Earned income credit, additional child tax credit, refundable education and adoption credits, net premium tax credit, fuel tax credit and the section 1341 credit of this return.", ref("11b"), w.in11b...))
	r.put(f, "11c", w.l11c, ex("Total estimated tax", "Line 11a less line 11b; if zero or less, 0.", ref("11c")))
	r.put(f, "12a", w.l12a, ex("90% of this year's tax", "Line 11c times 90%.", ref("12a")))
	if w.priorKnown {
		r.put(f, "12b", w.l12b, ex("Required annual payment based on last year's tax", "100% of last year's tax, or 110% when last year's adjusted gross income was over $150,000 ($75,000 married filing separately).", r.esRef("Instructions for the Estimated Tax Worksheet, line 12b"), in("Last year's tax", pf.Prior.Tax), in("Last year's adjusted gross income", pf.Prior.AGI)))
	}
	r.put(f, "12c", w.l12c, ex("Required annual payment to avoid a penalty", "The smaller of line 12a or line 12b.", ref("12c")))
	r.put(f, "13", w.l13, ex("Income tax withheld", "This return's withholding (Form 1040 line 25d) and excess social security tax withheld (Schedule 3 line 11).", ref("13"), ln("Form 1040 line 25d", "f1040:25d", r.l25a+r.l25b+r.l25c), ln("Schedule 3 line 11", "f1040s3:11", r.excessSS)))
	r.put(f, "14a", w.l14a, ex("Amount to pay as estimated tax", "Line 12c less line 13.", ref("14a")))
	r.check(f, "14a.yes", w.l14a <= 0)
	r.check(f, "14a.no", w.l14a > 0)
	if w.l14a > 0 {
		r.put(f, "14b", w.l14b, ex("Estimated tax less withholding", "Line 11c less line 13.", ref("14b")))
		r.check(f, "14b.yes", w.l14b < 1000)
		r.check(f, "14b.no", w.l14b >= 1000)
	}
	if w.required {
		r.put(f, "15", w.l15, ex("Each installment", "A quarter of line 14a, less last year's overpayment applied to the first installment.", ref("15"), in("Last year's overpayment applied", pf.Estimated.AppliedFromPriorYear)))
	}

	// Record of Estimated Tax Payments: the payments made in each period.
	var totD int64
	for k := 0; k < 4; k++ {
		row := fmt.Sprintf("record.row%d.", k+1)
		var c int64
		var last time.Time
		for _, x := range pf.Estimated.Payments {
			t, _ := payParseDay(x.Date)
			if !made(t) || t.After(due[k]) || (k > 0 && !t.After(due[k-1])) {
				continue
			}
			c += x.Amount.Cents
			if t.After(last) {
				last = t
			}
		}
		if w.required {
			r.put(f, row+"a", mulFrac(w.l14a, 1, 4), ex("Amount due", "A quarter of the amount to pay during the year (line 14a), rounded to whole dollars.", r.esRef("Record of Estimated Tax Payments"), ln("Line 14a", "f1040es:14a", w.l14a)))
		}
		d := dollars(c)
		if d != 0 {
			r.text(f, row+"b", last.Format("01/02/2006"))
			r.put(f, row+"d", d, ex("Amount paid", "Estimated payments made in the period.", r.esRef("Record of Estimated Tax Payments")))
			totD += d
		}
		var e int64
		if k == 0 {
			e = dollars(pf.Estimated.AppliedFromPriorYear.Cents)
			if e != 0 {
				r.put(f, row+"e", e, ex("Overpayment credit applied", "Last year's overpayment applied to this year.", r.esRef("Record of Estimated Tax Payments"), in("Last year's overpayment applied", pf.Estimated.AppliedFromPriorYear)))
			}
		}
		if d+e != 0 {
			r.put(f, row+"f", d+e, ex("Total paid and credited", "Add columns (d) and (e).", r.esRef("Record of Estimated Tax Payments")))
		}
		if ahead[k] && vouchers[k] > 0 {
			r.put(f, fmt.Sprintf("voucher%d.amount", k+1), vouchers[k], ex(fmt.Sprintf("Voucher %d: amount to pay by %s", k+1, due[k].Format("Jan 2, 2006")),
				"The installment, caught up for earlier installments paid short, less what was already paid.", r.esRef("vouchers"), ln("Form 1040 worksheet line", fmt.Sprintf("f1040:ws.es.voucher.%d", k+1), vouchers[k])))
		}
	}
	applied := dollars(pf.Estimated.AppliedFromPriorYear.Cents)
	if totD != 0 {
		r.put(f, "record.total.d", totD, ex("Total amount paid", "Column (d) added up.", r.esRef("Record of Estimated Tax Payments")))
	}
	if applied != 0 {
		r.put(f, "record.total.e", applied, ex("Total overpayment credit applied", "Column (e) added up.", r.esRef("Record of Estimated Tax Payments")))
	}
	if totD+applied != 0 {
		r.put(f, "record.total.f", totD+applied, ex("Total paid and credited", "Column (f) added up.", r.esRef("Record of Estimated Tax Payments")))
	}
	r.attach(f)
}

// esNextYear works out next year's safe amount from this return.
func (r *ret) esNextYear(w esWorksheet, sh paySafeHarbor, asOf time.Time) {
	f := r.f1040
	next := r.year + 1
	dd, status := payDatesFor(next)
	ref := fmt.Sprintf("%d Form 1040-ES, Instructions for the Estimated Tax Worksheet, line 12b (Figuring your %d tax), as the rule for %d", min(r.year, 2026), min(r.year, 2026)-1, next)
	if status != taxdata.Final {
		ref += "; the due dates follow the weekend and holiday rule (IRC 7503)"
	}
	// This year's tax as next year's rules count it: total tax less the
	// social security and Medicare tax on unreported tips and wages, the
	// excise taxes on excess contributions and accumulations, the taxes that
	// may wait for the return, and the refundable credits.
	base := r.l24
	var less []ExplainInput
	minus := func(label, line string, d int64) {
		if d != 0 {
			base -= d
			less = append(less, ln(label, line, -d))
		}
	}
	if r.y26() {
		for _, l := range []string{"16a", "16b", "18", "17c", "13b", "13k", "13m", "13n"} {
			minus("Schedule 2 line "+l, "f1040s2:"+l, r.s2v[l])
		}
	} else {
		for _, l := range []string{"5", "6", "13", "17b", "17k", "17m", "17n"} {
			minus("Schedule 2 line "+l, "f1040s2:"+l, r.s2v[l])
		}
		minus("Schedule 2 line 8, excise taxes on excess contributions", "f1040s2:8", r.form5329Excess)
	}
	for _, x := range r.refundableCredits() {
		minus(x.Label, x.Line, x.Cents/100)
	}
	base = max0(base)
	limit := sh.HighAGI
	if r.st == "mfs" {
		limit = sh.HighAGIMFS
	}
	rate, pct := sh.PriorYear, "100%"
	if r.agi > limit {
		rate, pct = sh.PriorYearHigh, "110%"
	}
	required := mul(base, rate)
	withheld := w.l13
	why13 := fmt.Sprintf("Assumed the same as this year's withholding (Form 1040 line 25d and Schedule 3 line 11). Change it in Planning details if %d's pay or withholding will differ.", next)
	if a := r.in.PaymentForms.Estimated.NextYearWithholding; a != nil {
		withheld = dollars(a.Cents)
		why13 = fmt.Sprintf("The withholding expected in %d, from Planning details.", next)
	}
	topay := max0(required - withheld)
	// The $1,000 test of line 14b, with next year's tax assumed equal to this
	// year's estimated tax.
	if w.l11c-withheld < sh.Minimum {
		topay = 0
	}
	r.put(f, "ws.es.next.base", base, ex(fmt.Sprintf("This year's tax, for %d's safe amount", next), "Total tax less the taxes on unreported tips and wages, excise taxes on excess contributions, taxes that may wait for the return, and refundable credits.", ref, less...))
	r.put(f, "ws.es.next.required", required, ex(fmt.Sprintf("Safe amount for %d", next), fmt.Sprintf("%s of this year's tax (110%% when adjusted gross income is over %s). Paying it through withholding and estimated tax avoids a penalty for %d, whatever %d's income turns out to be.", pct, payMoney(limit), next, next), ref))
	r.put(f, "ws.es.next.withheld", withheld, ex(fmt.Sprintf("Withholding expected in %d", next), why13, ref))
	r.put(f, "ws.es.next.topay", topay, ex(fmt.Sprintf("Estimated tax to pay for %d", next), "The safe amount less the expected withholding; 0 when the tax left after withholding would be under $1,000.", ref))
	r.text(f, "ws.es.next.rule", fmt.Sprintf("%s of your %d tax", pct, r.year))
	appliedNext := r.l36
	var due [4]time.Time
	var ahead [4]bool
	for k := 0; k < 4; k++ {
		due[k] = payMustDay(dd.Installments[k])
		ahead[k] = asOf.IsZero() || !due[k].Before(asOf)
		r.text(f, fmt.Sprintf("ws.es.next.due.%d", k+1), dd.Installments[k])
	}
	vouchers := esInstallments(topay, appliedNext, func(int) int64 { return 0 }, ahead)
	for k := 0; k < 4; k++ {
		if !ahead[k] {
			continue
		}
		why := "Nothing to pay on this date."
		if vouchers[k] > 0 {
			why = fmt.Sprintf("The installments due by this date (%d x %s, a quarter of the %s to pay for %d), less the overpayment applied from this return (line 36) and the earlier payments.", k+1, payMoney(mulFrac(topay, 1, 4)), payMoney(topay), next)
		}
		r.put(f, fmt.Sprintf("ws.es.next.voucher.%d", k+1), vouchers[k], ex(fmt.Sprintf("%d estimated payment due %s", next, due[k].Format("Jan 2, 2006")), why, ref, ln("Overpayment applied to next year (line 36)", "f1040:36", appliedNext)))
	}
}

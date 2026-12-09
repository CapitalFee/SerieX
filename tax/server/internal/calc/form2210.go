package calc

import (
	"fmt"
	"sort"
	"strings"
	"time"

	"seriextax/internal/taxdata"
)

// Form 2210, Underpayment of Estimated Tax by Individuals: Part I (the
// required annual payment, the smaller of 90% of this year's tax and 100% of
// last year's, 110% when last year's income was over $150,000), Part II (the
// boxes that make the form required) and Part III by the regular method:
// Section A, the underpayment of each installment, and Section B, the
// penalty worksheet of the instructions, with the IRS underpayment rate of
// each rate period. The penalty goes on Form 1040 line 38.
//
// Each required installment is 25% of line 9 and withholding counts as paid
// one quarter on each installment date (IRC 6654(g)), each rounded to whole
// dollars in every column as the form asks; every payment is credited to the
// earliest unpaid installment first (IRC 6654(b)(3)). The form is attached
// only when a Part II box applies; otherwise it is figured for the penalty
// line and kept with the records, as the instructions say. With box A, or
// box E without box B, only page 1 is filed: the text ws.file.pages is then
// "1", and the printing step leaves page 2 out of the IRS copy. Without last
// year's tax the penalty can't be known: no form is made, nothing goes on
// line 38, and a note gives the most it can be.
// The "short method" of older forms no longer exists (the 2025 form and the
// 2026 draft have only the regular and the annualized method); the
// annualized income method (Schedule AI, box C) and box D (withholding on
// its actual dates) are not figured.
//
// Form 1040 gets worksheet lines for the screens and findings (all whole
// dollars): ws.es.tax (line 4), ws.es.required (line 9, the safe amount),
// ws.es.withheld (line 6), ws.es.estimated (estimated payments counted),
// ws.es.short (what the payments are short of the safe amount),
// ws.es.penalty (the penalty figured, before a waiver, also when it is left
// off line 38), and the text ws.es.rule ("110% of your 2025 tax").
func init() { register(SlotPenalty, "f2210", form2210) }

// partI is Form 2210 Part I.
type partI struct {
	l1, l2, l3, l4, l5, l6, l7, l8, l9 int64
	priorKnown                         bool // line 8 is figured
	high                               bool // 110% of last year's tax
	l2In, l3In                         []ExplainInput
}

// est2210 is the whole Form 2210.
type est2210 struct {
	partI
	ok         bool // a penalty is possible (lines 4 and 7 are $1,000 or more)
	noLiable   bool // last year's tax was zero
	rule       string
	owe        bool // line 9 is more than line 6
	boxA, boxB bool
	boxE       bool
	l10, l11   [4]int64
	l12, l13   [4]int64
	l14, l15   [4]int64
	l16, l17   [4]int64
	l18        [4]int64
	in11       [4][]ExplainInput
	under      int64 // total of line 17
	estimated  int64 // cents of estimated payments counted
	worksheet  int64 // penalty worksheet total, cents
	pieces     []ExplainInput
	waived     int64
	penalty    int64 // line 19
}

func (r *ret) ref2210(what string) string { return r.iref("Instructions for Form 2210, " + what) }

// requiredPayment figures Part I.
func (r *ret) requiredPayment(sh paySafeHarbor) partI {
	var p partI
	p.l1 = r.l22
	v := r.s2v
	add := func(line string) {
		if d := v[line]; d != 0 {
			p.l2 += d
			p.l2In = append(p.l2In, ln("Schedule 2 line "+line, "f1040s2:"+line, d))
		}
	}
	if r.y26() {
		for _, l := range []string{"4", "5", "6", "7", "8", "9", "10", "11", "13a", "13c", "13d", "13e", "13f", "13g", "13h", "13i", "13j", "13l", "13z", "17b"} {
			add(l)
		}
	} else {
		for _, l := range []string{"4", "11", "12", "14", "15", "16", "17a", "17c", "17d", "17e", "17f", "17g", "17h", "17i", "17j", "17l", "17z", "19"} {
			add(l)
		}
		if d := v["8"] - r.form5329Excess; d != 0 { // the additional tax on distributions only
			p.l2 += d
			p.l2In = append(p.l2In, ln("Schedule 2 line 8, additional tax on distributions", "f1040s2:8", d))
		}
	}
	for _, x := range r.refundableCredits() {
		p.l3 -= x.Cents / 100
		p.l3In = append(p.l3In, x)
	}
	if r.s3v["13e"] != 0 {
		r.note(NoteUnsupported, "f2210", "3", "Form 2210 line 3: the relief for a farmland sale with the section 1062 election (Notice 2026-3) is not figured.")
	}
	p.l6 = r.l25a + r.l25b + r.l25c + r.excessSS
	// Household employment taxes count only with withholding, or when
	// estimated payments would be needed without them.
	household := r.pick("9", "17a")
	if hh := v[household]; hh != 0 && (p.l6 > 0 || p.l1+p.l2+p.l3-p.l6 >= sh.Minimum) {
		p.l2 += hh
		p.l2In = append(p.l2In, ln("Schedule 2 line "+household+", household employment taxes", "f1040s2:"+household, hh))
	}
	p.l4 = p.l1 + p.l2 + p.l3
	p.l5 = mul(p.l4, sh.CurrentYear)
	p.l7 = p.l4 - p.l6
	if pr := r.in.PaymentForms.Prior; pr != nil && !pr.NoFullYearReturn {
		p.priorKnown = true
		limit := sh.HighAGI
		if r.st == "mfs" {
			limit = sh.HighAGIMFS
		}
		p.high = dollars(pr.AGI.Cents) > limit
		rate := sh.PriorYear
		if p.high {
			rate = sh.PriorYearHigh
		}
		p.l8 = mul(dollars(pr.Tax.Cents), rate)
		p.l9 = min64(p.l5, p.l8)
	} else {
		p.l9 = p.l5
	}
	return p
}

// refundableCredits are the refundable credits of this return that the
// estimated tax rules subtract (Form 2210 line 3; Form 1040-ES line 11b).
func (r *ret) refundableCredits() []ExplainInput {
	var out []ExplainInput
	for _, x := range []struct {
		label, line string
		d           int64
	}{
		{"Earned income credit", "f1040:27a", r.l27a}, {"Additional child tax credit", "f1040:28", r.l28},
		{"Refundable American opportunity credit", "f1040:29", r.l29}, {"Refundable adoption credit", "f1040:30", r.l30},
		{"Net premium tax credit", "f1040s3:9", r.s3v["9"]}, {"Credit for federal tax on fuels", "f1040s3:12", r.s3v["12"]},
		{"Section 1341 credit", "f1040s3:13b", r.s3v["13b"]},
	} {
		if x.d != 0 {
			out = append(out, ln(x.label, x.line, x.d))
		}
	}
	return out
}

// estPayment is a payment toward the year's tax, on the date it counts.
type estPayment struct {
	date  time.Time
	cents int64
	label string
	src   string
}

// figure2210 works out the whole form; it writes nothing.
func (r *ret) figure2210(py *paymentsYear) *est2210 {
	sh := py.SafeHarbor.Value
	pf := &r.in.PaymentForms
	pr := pf.Prior
	e := &est2210{partI: r.requiredPayment(sh)}
	e.noLiable = pr != nil && !pr.NoFullYearReturn && pr.Tax.Cents == 0
	e.ok = e.l4 >= sh.Minimum && e.l7 >= sh.Minimum && !e.noLiable
	e.rule = fmt.Sprintf("90%% of your %d tax", r.year)
	if e.priorKnown && e.l8 < e.l5 {
		pct := "100%"
		if e.high {
			pct = "110%"
		}
		e.rule = fmt.Sprintf("%s of your %d tax", pct, r.year-1)
	}
	e.owe = e.ok && e.l9 > e.l6
	e.boxE = e.ok && e.priorKnown && pr.Joint != (r.st == "mfj") && e.l8 < e.l5
	e.boxA = e.owe && pf.Estimated.Waiver == "all"
	e.boxB = e.owe && pf.Estimated.Waiver == "part"

	// Payments, on the dates they count.
	nominal := payNominal(r.year)
	dd, _ := payDatesFor(r.year)
	end := payDay(r.year+1, time.April, 15)
	var pays []estPayment
	for i, x := range pf.Estimated.Payments {
		t, _ := payParseDay(x.Date)
		for k := 0; k < 4; k++ {
			// A payment made by a due date moved past a weekend or holiday
			// counts as made on the date printed in the column heading.
			if t.After(nominal[k]) && !t.After(payMustDay(dd.Installments[k])) {
				t = nominal[k]
			}
		}
		pays = append(pays, estPayment{date: t, cents: x.Amount.Cents, label: fmt.Sprintf("Estimated payment %d, %s", i+1, t.Format("Jan 2, 2006")), src: x.Amount.Src})
	}
	if a := pf.Estimated.AppliedFromPriorYear; a.Cents != 0 {
		pays = append(pays, estPayment{date: nominal[0], cents: a.Cents, label: "Last year's overpayment applied", src: a.Src})
	}
	for _, x := range pays {
		e.estimated += x.cents
	}
	// The dated payments should add up to line 26; a difference without a
	// date counts as paid on the last installment date.
	if diff := r.in.Payments.Estimated.Cents - e.estimated; diff > 0 {
		pays = append(pays, estPayment{date: nominal[3], cents: diff, label: "Estimated payments without a date (counted on the last installment date)"})
		e.estimated += diff
		if e.ok {
			r.note(NoteAssumption, "f2210", "11", fmt.Sprintf("%s of the estimated payments on line 26 has no date, so Form 2210 counts it as paid on %s, the last installment date. Add the dates in Details.", payMoney(dollars(diff)), nominal[3].Format("Jan 2, 2006")))
		}
	} else if diff < 0 && e.ok {
		r.note(NoteReview, "f2210", "11", fmt.Sprintf("The dated estimated payments are %s more than Form 1040 line 26; check the estimated payments in Details.", payMoney(dollars(-diff))))
	}
	if !e.owe {
		return e
	}
	sort.SliceStable(pays, func(i, j int) bool { return pays[i].date.Before(pays[j].date) })
	// Withholding counts as paid one quarter on each installment date, and
	// each required installment is 25% of line 9 (Form 2210 line 10): every
	// column gets the same quarter, rounded to whole dollars.
	var wq [4]int64
	for k := range wq {
		wq[k] = mulFrac(e.l6, 1, 4)
	}
	// The balance is paid with the return: on the day it is filed, or by
	// April 15. Filing and paying in full by the end of January takes the
	// place of the January installment (IRC 6654(h)): the balance, and
	// payments made since January 15, count in column (d).
	var filed time.Time
	if pf.FiledDate != "" {
		filed, _ = payParseDay(pf.FiledDate)
	}
	balance := r.l37 * 100
	skip := !filed.IsZero() && !filed.After(payMustDay(dd.SkipFourth))

	// Section A.
	for k := 0; k < 4; k++ {
		e.l10[k] = mulFrac(e.l9, 1, 4)
		var c int64
		for _, x := range pays {
			col := 4
			for j := 0; j < 4; j++ {
				if !x.date.After(nominal[j]) {
					col = j
					break
				}
			}
			if col == 4 && skip && !x.date.After(filed) {
				col = 3
			}
			if col == k {
				c += x.cents
				e.in11[k] = append(e.in11[k], ExplainInput{Label: x.label, Cents: x.cents, Src: x.src})
			}
		}
		if k == 3 && skip && balance > 0 {
			c += balance
			e.in11[k] = append(e.in11[k], ExplainInput{Label: "Balance paid with the return, filed " + filed.Format("Jan 2, 2006"), Cents: balance})
		}
		e.l11[k] = wq[k] + dollars(c)
		e.in11[k] = append(e.in11[k], ExplainInput{Label: "A quarter of the withholding", Cents: wq[k] * 100, Line: "f2210:6"})
		if k == 0 {
			e.l15[0] = e.l11[0]
		} else {
			e.l12[k] = e.l18[k-1]
			e.l13[k] = e.l11[k] + e.l12[k]
			e.l14[k] = e.l16[k-1] + e.l17[k-1]
			e.l15[k] = max0(e.l13[k] - e.l14[k])
			if e.l15[k] == 0 {
				e.l16[k] = e.l14[k] - e.l13[k]
			}
		}
		if e.l10[k] >= e.l15[k] {
			e.l17[k] = e.l10[k] - e.l15[k]
		} else {
			e.l18[k] = e.l15[k] - e.l10[k]
		}
		e.under += e.l17[k]
	}
	if e.under == 0 {
		return e
	}

	// Section B, the penalty worksheet: each underpayment runs from its due
	// date until later payments pay it, the earliest installment first, or
	// until April 15.
	var events []estPayment
	for _, x := range pays {
		if x.date.After(nominal[0]) {
			events = append(events, x)
		}
	}
	for k := 1; k < 4; k++ {
		if wq[k] != 0 {
			events = append(events, estPayment{date: nominal[k], cents: wq[k] * 100})
		}
	}
	if !filed.IsZero() && filed.Before(end) && balance > 0 {
		events = append(events, estPayment{date: filed, cents: balance})
	}
	sort.SliceStable(events, func(i, j int) bool { return events[i].date.Before(events[j].date) })
	type unpaid struct {
		col  int
		left int64 // cents
	}
	var opens []*unpaid
	for k := 0; k < 4; k++ {
		if e.l17[k] > 0 {
			opens = append(opens, &unpaid{col: k, left: e.l17[k] * 100})
		}
	}
	piece := func(col int, cents int64, to time.Time) {
		from := nominal[col]
		for _, rp := range py.RatePeriods.Value {
			a, b := payMustDay(rp.From), payMustDay(rp.To)
			if from.After(a) {
				a = from
			}
			if to.Before(b) {
				b = to
			}
			days := payDays(a, b)
			if days <= 0 {
				continue
			}
			c := taxdata.MulDiv(cents, days*rp.Rate.Num, rp.Divisor*rp.Rate.Den)
			e.worksheet += c
			est := ""
			if rp.Status == taxdata.Estimate {
				est = " (estimated rate)"
			}
			e.pieces = append(e.pieces, ExplainInput{Cents: c, Line: "f2210:17." + "abcd"[col:col+1],
				Label: fmt.Sprintf("Column (%s), due %s: %s x %d days (%s to %s) / %d x %s%s", "abcd"[col:col+1], from.Format("Jan 2, 2006"),
					centsText(cents), days, a.AddDate(0, 0, 1).Format("Jan 2, 2006"), b.Format("Jan 2, 2006"), rp.Divisor, percentText(rp.Rate), est)})
		}
	}
	for _, ev := range events {
		if ev.date.After(end) {
			break
		}
		left := ev.cents
		for _, o := range opens {
			if left == 0 || !nominal[o.col].Before(ev.date) {
				break
			}
			if o.left == 0 {
				continue
			}
			pay := min64(left, o.left)
			piece(o.col, pay, ev.date)
			o.left -= pay
			left -= pay
		}
	}
	for _, o := range opens {
		if o.left > 0 {
			piece(o.col, o.left, end)
		}
	}
	e.penalty = dollars(e.worksheet)
	switch {
	case e.boxA:
		e.waived = e.penalty
	case e.boxB:
		e.waived = min64(dollars(pf.Estimated.WaiverAmount.Cents), e.penalty)
	}
	e.penalty -= e.waived
	return e
}

func form2210(r *ret) error {
	if _, err := r.payForms(); err != nil {
		return err
	}
	py, err := paymentsFor(r.year)
	if err != nil {
		return err
	}
	e := r.figure2210(py)
	pr := r.in.PaymentForms.Prior
	known := pr != nil // the penalty can be figured: last year's tax, or no full-year return
	f1040 := r.f1040
	wref := r.ref2210("Part I and the penalty worksheet")
	if e.l4 > 0 {
		required := e.l9
		if e.noLiable {
			required = 0
		}
		r.put(f1040, "ws.es.tax", e.l4, ex("This year's tax for the estimated tax rules", "Tax after credits plus the other taxes the rules count, less refundable credits (Form 2210 lines 1 to 4).", wref))
		r.put(f1040, "ws.es.required", required, ex("Safe amount to pay during the year", "The smaller of 90% of this year's tax and 100% of last year's (110% when last year's income was over $150,000); 0 when last year's tax was zero (Form 2210 line 9).", wref))
		r.put(f1040, "ws.es.withheld", e.l6, ex("Tax withheld", "Form 1040 line 25d and Schedule 3 line 11 (Form 2210 line 6).", wref))
		r.put(f1040, "ws.es.estimated", dollars(e.estimated), ex("Estimated tax payments counted", "Dated estimated payments and last year's overpayment applied (Form 1040 line 26).", wref))
		r.put(f1040, "ws.es.short", max0(required-e.l6-dollars(e.estimated)), ex("Short of the safe amount", "The safe amount less withholding and estimated payments, when positive.", wref))
		r.put(f1040, "ws.es.penalty", e.penalty+e.waived, ex("Penalty for paying too little during the year", "The Form 2210 penalty worksheet total, before any waiver; 0 when no penalty applies.", wref))
		r.text(f1040, "ws.es.rule", e.rule)
	}
	if e.noLiable && e.l4-e.l6 >= py.SafeHarbor.Value.Minimum {
		r.note(NoteAssumption, "f2210", "", fmt.Sprintf("No penalty for paying too little during the year: last year's tax was zero (SerieX assumes you were a U.S. citizen or resident all of %d).", r.year-1))
	}
	if !e.ok {
		return nil
	}
	if !known {
		// Last year's tax sets the safe amount: without it the penalty can't
		// be known, so no form is made and nothing goes on line 38.
		if most := e.penalty + e.waived; most > 0 {
			msg := fmt.Sprintf("You may owe a penalty of up to %s for paying too little during the year. Add your %d tax and income (Last year in 8 numbers) to figure it; it stays off line 38 until then.", payMoney(most), r.year-1)
			if e.boxA || e.boxB {
				msg += " The waiver you asked for goes on Form 2210 then."
			}
			r.note(NoteReview, "f2210", "8", msg)
		}
		return nil
	}
	file := e.boxA || e.boxB || e.boxE
	if e.penalty == 0 && !file {
		return nil
	}
	r.write2210(e)
	f := r.form("f2210")
	if file {
		r.attach(f)
		// Box A, or box E without box B: only page 1 (Parts I and II) is
		// filed; the household's copy keeps the whole form.
		if !e.boxB {
			r.text(f, "ws.file.pages", "1")
		}
	}
	switch {
	case e.boxA:
		r.note(NoteReview, "f2210", "19", fmt.Sprintf("You ask the IRS to waive the whole penalty (box A); it would be about %s. Attach a statement explaining why.", payMoney(e.waived)))
	case e.boxB:
		r.note(NoteReview, "f2210", "19", fmt.Sprintf("You ask the IRS to waive %s of the penalty (box B): write it in parentheses next to line 19 and attach a statement explaining why.", payMoney(e.waived)))
	}
	if e.penalty > 0 {
		r.penalty = e.penalty
		if !file {
			r.note(NoteAssumption, "f2210", "19", fmt.Sprintf("The %s penalty for paying too little during the year is on line 38. Form 2210 isn't attached (no box in Part II applies); keep it with your records.", payMoney(e.penalty)))
		}
	}
	return nil
}

// write2210 fills the form.
func (r *ret) write2210(e *est2210) {
	f := r.form("f2210")
	ref := func(line string) string { return r.fref("Form 2210", "line "+line) }
	pr := r.in.PaymentForms.Prior
	r.put(f, "1", e.l1, ex("Tax after credits", "Form 1040 line 22.", ref("1"), ln("Form 1040 line 22", "f1040:22", e.l1)))
	if e.l2 != 0 {
		r.put(f, "2", e.l2, ex("Other taxes", "The Schedule 2 taxes the instructions list (self-employment tax, Additional Medicare Tax, the 3.8% tax on investment income and others), not the ones that may wait for the return.", r.ref2210("line 2"), e.l2In...))
	}
	if e.l3 != 0 {
		r.put(f, "3", e.l3, ex("Refundable credits", "Refundable credits on this return, subtracted (the form prints the parentheses).", r.ref2210("line 3"), e.l3In...))
	}
	r.put(f, "4", e.l4, ex("Current year tax", "Combine lines 1, 2 and 3.", ref("4"), ln("Line 1", "f2210:1", e.l1), ln("Line 2", "f2210:2", e.l2), ln("Line 3", "f2210:3", e.l3)))
	r.put(f, "5", e.l5, ex("90% of this year's tax", "Line 4 times 90%.", ref("5"), ln("Line 4", "f2210:4", e.l4)))
	r.put(f, "6", e.l6, ex("Withholding", "Federal tax withheld (Form 1040 line 25d) and excess social security tax withheld (Schedule 3 line 11).", r.ref2210("line 6"),
		ln("Form 1040 line 25d", "f1040:25d", r.l25a+r.l25b+r.l25c), ln("Schedule 3 line 11", "f1040s3:11", r.excessSS)))
	r.put(f, "7", e.l7, ex("Tax less withholding", "Line 4 less line 6.", ref("7"), ln("Line 4", "f2210:4", e.l4), ln("Line 6", "f2210:6", -e.l6)))
	if e.priorKnown {
		why := "100% of last year's tax."
		if e.high && r.st == "mfs" {
			why = "110% of last year's tax: last year's income was over $75,000 and this return is married filing separately."
		} else if e.high {
			why = "110% of last year's tax: last year's income was over $150,000."
		}
		r.put(f, "8", e.l8, ex("Required annual payment based on last year's tax", why, r.ref2210("line 8"), in("Last year's tax", pr.Tax), in("Last year's adjusted gross income", pr.AGI)))
	}
	r.put(f, "9", e.l9, ex("Required annual payment", "The smaller of line 5 or line 8 (line 5 when last year's tax can't be used).", ref("9"), ln("Line 5", "f2210:5", e.l5), ln("Line 8", "f2210:8", e.l8)))
	r.check(f, "9.next.yes", e.owe)
	r.check(f, "9.next.no", !e.owe)
	r.check(f, "part2.box_A", e.boxA)
	r.check(f, "part2.box_B", e.boxB)
	r.check(f, "part2.box_E", e.boxE)
	if !e.owe || e.boxA {
		return // box A: page 1 only
	}
	nominal := payNominal(r.year)
	// Each column's lines name the lines they use, so the trace of the
	// penalty reaches the payments behind line 11.
	col := func(line string, k int) string { return "f2210:" + line + "." + "abcd"[k:k+1] }
	for k, c := range []string{"a", "b", "c", "d"} {
		due := nominal[k].Format("Jan 2, 2006")
		r.put(f, "10."+c, e.l10[k], ex("Required installment due "+due, "25% of line 9.", ref("10"), ln("Line 9", "f2210:9", e.l9)))
		r.put(f, "11."+c, e.l11[k], ex("Estimated tax paid and tax withheld", fmt.Sprintf("Payments counted through %s (after the previous due date) and a quarter of the withholding.", due), r.ref2210("line 11"), e.in11[k]...))
		in15 := []ExplainInput{ln("Line 11", col("11", k), e.l11[k])}
		if k > 0 {
			r.put(f, "12."+c, e.l12[k], ex("Overpayment from the previous column", "Line 18 of the previous column.", ref("12"), ln("Line 18 of the previous column", col("18", k-1), e.l18[k-1])))
			r.put(f, "13."+c, e.l13[k], ex("Payments and overpayment", "Add lines 11 and 12.", ref("13"), ln("Line 11", col("11", k), e.l11[k]), ln("Line 12", col("12", k), e.l12[k])))
			earlier := []ExplainInput{ln("Line 17 of the previous column", col("17", k-1), e.l17[k-1])}
			if k > 1 {
				earlier = append([]ExplainInput{ln("Line 16 of the previous column", col("16", k-1), e.l16[k-1])}, earlier...)
			}
			r.put(f, "14."+c, e.l14[k], ex("Earlier underpayments", "Add lines 16 and 17 of the previous column.", ref("14"), earlier...))
			in15 = []ExplainInput{ln("Line 13", col("13", k), e.l13[k]), ln("Line 14", col("14", k), -e.l14[k])}
		}
		r.put(f, "15."+c, e.l15[k], ex("Payments left for this installment", "Line 13 less line 14 (column (a): line 11); if zero or less, 0.", ref("15"), in15...))
		if k == 1 || k == 2 {
			r.put(f, "16."+c, e.l16[k], ex("Earlier underpayments still unpaid", "If line 15 is zero, line 14 less line 13; otherwise 0.", ref("16"), ln("Line 14", col("14", k), e.l14[k]), ln("Line 13", col("13", k), -e.l13[k])))
		}
		r.put(f, "17."+c, e.l17[k], ex("Underpayment", "Line 10 less line 15, when line 10 is at least line 15.", ref("17"), ln("Line 10", col("10", k), e.l10[k]), ln("Line 15", col("15", k), -e.l15[k])))
		if k < 3 {
			r.put(f, "18."+c, e.l18[k], ex("Overpayment", "Line 15 less line 10, when line 15 is more than line 10.", ref("18"), ln("Line 15", col("15", k), e.l15[k]), ln("Line 10", col("10", k), -e.l10[k])))
		}
	}
	pieces := append([]ExplainInput(nil), e.pieces...)
	if e.waived > 0 {
		pieces = append(pieces, ExplainInput{Label: "Waiver requested (box B)", Cents: -e.waived * 100})
	}
	r.put(f, "19", e.penalty, ex("Penalty", "Each underpayment times the days it stayed unpaid, divided by the days in the year, times the IRS underpayment rate of each period, added up and rounded to whole dollars (less a waiver asked for).",
		r.ref2210("Worksheet for Form 2210, Part III, Section B"), pieces...))
}

// percentText writes a rate as a percent ("7%", "8.5%").
func percentText(rt taxdata.Rate) string {
	return strings.TrimSuffix(taxdata.NewRate(rt.Num*100, rt.Den).String(), ".0") + "%"
}

package calc

import "fmt"

// Form 4868, Application for Automatic Extension of Time To File: made when
// the household asks for more time (final-ux 9.6), in its own file. Line 4 is
// this return's total tax as the estimate, line 5 its payments without the
// amount paid with the extension, line 6 the balance due and line 7 what is
// paid with the form: the amount given, else the extension payment already
// on Schedule 3 line 10, else the balance. The
// texts ws.due and ws.extended are the due date of the form and the extended
// due date of the return (YYYY-MM-DD).
func init() { register(SlotAfterReturn, "f4868", form4868) }

func form4868(r *ret) error {
	if _, err := r.payForms(); err != nil {
		return err
	}
	ext := r.in.PaymentForms.Extension
	if !ext.Request {
		return nil
	}
	dd, _ := payDatesFor(r.year)
	f := r.form("f4868")
	ref := func(line string) string { return r.fref("Form 4868", "line "+line) }
	total := r.pick("24", "24a")
	l4 := r.put(f, "4", r.l24, ex("Estimate of total tax liability", fmt.Sprintf("This return's total tax, Form 1040 line %s.", total), ref("4"), ln("Form 1040 line "+total, "f1040:"+total, r.l24)))
	paidWithExtension := r.s3.Lines["10"]
	l5 := r.put(f, "5", r.l33-paidWithExtension, ex("Total payments", "This return's total payments (Form 1040 line 33) without the amount paid with this extension (Schedule 3 line 10).", ref("5"),
		ln("Form 1040 line 33", "f1040:33", r.l33), ln("Schedule 3 line 10", "f1040s3:10", -paidWithExtension)))
	l6 := r.put(f, "6", max0(l4-l5), ex("Balance due", "Line 4 less line 5; if zero or less, 0.", ref("6"), ln("Line 4", "f4868:4", l4), ln("Line 5", "f4868:5", -l5)))
	paying, why := l6, "The balance due on line 6. Paying less is allowed, but interest and a late-payment penalty run on tax not paid by the due date."
	inputs := []ExplainInput{ln("Line 6", "f4868:6", l6)}
	switch {
	case ext.Paying != nil:
		paying, why = dollars(ext.Paying.Cents), "The amount you chose to send with the extension."
		inputs = append(inputs, in("Amount to send with the extension", *ext.Paying))
	case paidWithExtension != 0:
		paying, why = paidWithExtension, "The amount paid with the extension, as entered on Schedule 3 line 10."
		inputs = []ExplainInput{ln("Schedule 3 line 10", "f1040s3:10", paidWithExtension)}
	}
	r.put(f, "7", paying, ex("Amount you're paying", why, ref("7"), inputs...))
	r.check(f, "8", ext.OutOfCountry)
	if r.y26() {
		r.check(f, "10", ext.Disaster)
	}
	r.text(f, "ws.due", dd.Return)
	r.text(f, "ws.extended", dd.Extended)
	r.attach(f)
	return nil
}

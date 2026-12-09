package calc

import "fmt"

// Form 1040-V, Payment Voucher: made when the return shows an amount owed,
// for the Payments file (never stapled to the return). Line 3 is the amount
// owed (Form 1040 line 37), or the amount the household says it will mail;
// zero means paying online, so no voucher. The names, address and Social
// Security numbers are filled from the household data when printing. The
// text ws.due is the due date of the payment (YYYY-MM-DD).
func init() { register(SlotAfterReturn, "f1040v", form1040V) }

func form1040V(r *ret) error {
	if _, err := r.payForms(); err != nil {
		return err
	}
	if r.l37 <= 0 {
		return nil
	}
	amount := r.l37
	formula := "The amount you owe, Form 1040 line 37. Make the check or money order payable to \"United States Treasury\"; you can pay online at IRS.gov/payments instead."
	inputs := []ExplainInput{ln("Form 1040 line 37", "f1040:37", r.l37)}
	if a := r.in.PaymentForms.VoucherAmount; a != nil {
		amount = dollars(a.Cents)
		formula = fmt.Sprintf("The amount you said you will mail with the voucher (you owe %s on Form 1040 line 37).", payMoney(r.l37))
		inputs = append(inputs, in("Amount to mail", *a))
	}
	if amount <= 0 {
		return nil
	}
	dd, _ := payDatesFor(r.year)
	f := r.form("f1040v")
	r.put(f, "3", amount, ex("Amount you are paying by check or money order", formula, r.fref("Form 1040-V", "line 3"), inputs...))
	r.text(f, "ws.due", dd.Return)
	r.attach(f)
	return nil
}

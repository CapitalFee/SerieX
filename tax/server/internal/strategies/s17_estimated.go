package strategies

import (
	"encoding/json"
	"fmt"
	"time"

	"seriextax/internal/apperr"
	"seriextax/internal/calc"
	"seriextax/internal/engine"
	"seriextax/internal/model"
)

// S17 · Make an estimated payment (final-ux 6 and 9.4).
//
// Params (whole dollars):
//
//	{"amount": 2317, "date": "2027-01-15"}
//
// The keys:
//   - amount: the payment; missing starts at the year's Form 1040-ES voucher
//     for the installment the date falls in (what is still due by then, from
//     the calculator's estimated tax worksheet), up to what is still owed.
//   - date: the day it is paid (YYYY-MM-DD), from Jan 1 of the year to the
//     year's last installment date (Jan 15, 2027 for 2026); missing takes the
//     next installment date still ahead.
//
// The move adds a dated payment to Form 1040 line 26 and to Form 2210. The
// total tax stays the same; the refund, the amount owed and the penalty for
// paying too little change. A payment only stops the penalty from growing
// after it is paid (the penalty is figured for each installment until it is
// paid), so the card compares itself with withholding the same money (S16),
// which counts as paid evenly through the year. "Did it? Add to my return"
// writes the payment into Details (Estimated payments) as paid.
type s17Params struct {
	Amount *int64 `json:"amount,omitempty"`
	Date   string `json:"date,omitempty"`
}

func init() {
	Register(Def{
		Type:      "s17",
		Title:     "Make an estimated payment",
		Search:    []string{"estimated", "estimated tax", "1040-es", "payment", "pay", "penalty", "voucher", "quarterly", "owe", "underpayment"},
		Optimizer: true,
		Paying:    true,
		Notice:    payingNotice,
		Offers:    s17Offers,
		Apply:     s17Apply,
	})
}

// estDates are the year's four estimated payment dates, from the
// filing package (Apr 15, Jun 15 and Sep 15 of the year and Jan 15 of the
// next, moved off weekends and holidays).
func estDates(e *Env) [4]time.Time {
	law := [4]time.Time{Day(e.Year, time.April, 15), Day(e.Year, time.June, 15), Day(e.Year, time.September, 15), Day(e.Year+1, time.January, 15)}
	var out [4]time.Time
	for k, d := range e.Dates.Estimates {
		out[k] = law[k]
		if !d.Date.IsZero() {
			out[k] = Day(d.Date.Year(), d.Date.Month(), d.Date.Day())
		}
	}
	return out
}

// estNextDate is the next installment date from today (zero when the
// last one has passed).
func estNextDate(e *Env) time.Time {
	for _, d := range estDates(e) {
		if !d.Before(e.Today) {
			return d
		}
	}
	return time.Time{}
}

// estPeriod is the installment a payment on a day counts toward first:
// the first whose due date is on or after it.
func estPeriod(ins [4]time.Time, day time.Time) int {
	for k, d := range ins {
		if !day.After(d) {
			return k
		}
	}
	return 3
}

var estOrdinals = [4]string{"first", "second", "third", "fourth"}

// esVoucher is what the year's Form 1040-ES voucher k says is still due by
// its date (the calculator's ws.es.voucher.<k+1>, figured on your return as
// of today), 0 for a date that has passed.
func esVoucher(e *Env, k int) int64 {
	return max(0, Line(e.Calc(), "f1040", fmt.Sprintf("ws.es.voucher.%d", k+1)))
}

func s17Offers(e *Env) []Offer {
	p := payingOf(&e.Run.Input, e.Calc())
	o := Offer{Title: "Make an estimated payment", Params: s17Params{}, Fit: "fits", FilingTime: true}
	last := estLastDate(e)
	next := estNextDate(e)
	switch {
	case next.IsZero():
		o.Fit, o.Why = "tooLate", TooLateWords(e, fmt.Sprintf("the last estimated payment date was %s; pay what you owe with the return, by %s", DateWords(last), DateWords(e.FileDate())))
	case p.penalty == 0 && esVoucher(e, estPeriod(estDates(e), next)) == 0:
		o.Fit, o.Why = "doesntFit", noNeedWords(e, p)
	}
	return []Offer{o}
}

func s17Apply(st *Stack, it *Item) error {
	e := st.Env
	var p s17Params
	if err := DecodeParams(it, &p); err != nil {
		return err
	}
	if err := AmountParam(it, "amount", p.Amount); err != nil {
		return err
	}
	yr := e.Year
	ins := estDates(e)
	first, last := Day(yr, time.January, 1), ins[3]
	date := estNextDate(e)
	if date.IsZero() {
		date = last
	}
	if p.Date != "" {
		date = ParseDate(p.Date)
		if date.IsZero() {
			return InvalidParam(it, "date", "enter the date as YYYY-MM-DD.")
		}
		if date.Before(first) || date.After(last) {
			return InvalidParam(it, "date", "an estimated payment for %d can be dated from %s to %s; after that, pay what you owe with the return.", yr, DateWords(first), DateWords(last))
		}
	}
	explicit := p.Amount != nil
	it.Main, it.Card.FilingTime = "amount", true
	it.WithAmount = func(x int64) json.RawMessage {
		q := p
		q.Amount = &x
		q.Date = date.Format(time.DateOnly)
		return Encode(q)
	}
	it.Card.Title = "Make an estimated payment"
	it.Card.Description = fmt.Sprintf("Pay part of the %d tax to the IRS before the return is due, online or with a Form 1040-ES voucher. It counts from the day it is paid.", yr)
	it.Short = "Estimated payment"
	k := estPeriod(ins, date)
	what := "the payment date you chose"
	if date.Equal(ins[k]) {
		what = fmt.Sprintf("the %s estimated payment date", estOrdinals[k])
	}
	it.Card.Deadline = e.Deadline(date, what)
	pastDate := DaysBetween(e.Today, date) < 0
	tooLate := pastDate || e.Today.After(last)

	pay, short, owed := payNeeds(st)
	// the voucher of your return, with what the cards above change in the
	// payments: withholding counts a quarter on each installment date, a
	// payment in full
	voucher := esVoucher(e, k)
	if wa, ea := paidAbove(st); wa != 0 || ea != 0 {
		voucher = max(0, voucher-Dollars(wa)*int64(k+1)/4-Dollars(ea))
	}
	top := max(voucher, short, owed)
	if tooLate {
		top = 0
	}
	it.Max = top
	// the voucher, but no more than still short of the safe amount (the
	// payments already planned in Details count there)
	start := min(voucher, short, top)
	asked := start
	if explicit {
		asked = *p.Amount
	} else if !tooLate && start > 0 {
		it.Card.Start = fmt.Sprintf("We started at the Form 1040-ES voucher for %s: what is still due by then. Slide to change.", DateWords(ins[k]))
	}
	// a payment of the planned amount already in Details (added with "Did
	// it?" or typed there) is this step done: it isn't counted twice
	win := Day(yr, time.January, 1)
	if k > 0 {
		win = ins[k-1].AddDate(0, 0, 1)
	}
	to := e.FileDate()
	matches := func(pm model.EstimatedPayment) bool {
		d := ParseDate(pm.Date)
		if pm.Status != "paid" || d.IsZero() || d.Before(win) || d.After(to) {
			return false
		}
		return !explicit || int64(pm.Amount) == *p.Amount*100
	}
	doneAt, doneCents, done := time.Time{}, int64(0), false
	for _, pm := range e.Data().Sections.Estimates.Payments {
		if matches(pm) {
			done = true
			doneCents += int64(pm.Amount)
			if d := ParseDate(pm.Date); d.After(doneAt) {
				doneAt = d
			}
		}
	}
	amount := int64(0)
	switch {
	case tooLate:
	case explicit && done:
	default:
		amount = Clamp(it, asked, top, "what is still owed for the year")
	}
	it.Amount = amount
	ctl := engine.Control{ID: "amount", Kind: "amount", Label: "Estimated payment", Value: amount, Min: 0, Max: top}
	if top > 0 {
		if voucher > 0 && voucher < top {
			it.Stops = append(it.Stops, engine.Stop{Amount: voucher, Label: fmt.Sprintf("%s: the voucher for %s", Num(voucher), ShortDate(ins[k])), Kind: "room"})
		}
		if voucher > 0 {
			ctl.QuickPicks = append(ctl.QuickPicks, engine.QuickPick{Label: "The Form 1040-ES voucher", Amount: voucher})
		}
		if short > 0 && short != voucher && short < top {
			it.Stops = append(it.Stops, engine.Stop{Amount: short, Label: fmt.Sprintf("%s: reaches the safe amount", Num(short)), Kind: "room"})
			ctl.QuickPicks = append(ctl.QuickPicks, engine.QuickPick{Label: "Reach the safe amount", Amount: short})
		}
		it.Stops = append(it.Stops, engine.Stop{Amount: top, Label: "covers what you'd owe for the year", Kind: "all"})
		ctl.QuickPicks = append(ctl.QuickPicks, engine.QuickPick{Label: "Everything you'd owe", Amount: top})
	}
	dateCtl := engine.Control{ID: "date", Kind: "date", Label: "Pay on", Text: date.Format(time.DateOnly)}
	for j, d := range ins {
		if !d.Before(e.Today) {
			dateCtl.Options = append(dateCtl.Options, engine.Option{Value: d.Format(time.DateOnly), Label: fmt.Sprintf("%s (%s payment)", DateWords(d), estOrdinals[j])})
		}
	}
	it.Card.Controls = []engine.Control{ctl, dateCtl}

	room := fmt.Sprintf("Up to %s: what is still owed for %d.", Money(top), yr)
	if pay.required > 0 {
		room = fmt.Sprintf("Up to %s: what is still owed for %d. The safe amount to pay during the year is %s", Money(top), yr, Money(pay.required))
		if pay.rule != "" {
			room += " (" + pay.rule + ")"
		}
		room += fmt.Sprintf("; withholding and estimated payments come to %s", Money(pay.withheld+pay.estimated))
		if short > 0 {
			room += fmt.Sprintf(", %s short", Money(short))
		}
		room += "."
	}
	if voucher > 0 {
		room += fmt.Sprintf(" The %d Form 1040-ES voucher %d says %s is due by %s.", yr, k+1, Money(voucher), DateWords(ins[k]))
	}
	it.Card.Room = room

	switch {
	case e.Today.After(last):
		it.Card.Fit = engine.Fit{State: "tooLate", Reason: TooLateWords(e, fmt.Sprintf("the last estimated payment date was %s; pay what you owe with the return, by %s", DateWords(last), DateWords(e.FileDate())))}
	case pastDate:
		it.Card.Fit = engine.Fit{State: "tooLate", Reason: fmt.Sprintf("Too late for this date: %s has passed. Choose a date from today to %s.", DateWords(date), DateWords(last))}
	case explicit && done:
		it.Card.Fit = engine.Fit{State: "fits", Reason: fmt.Sprintf("Done: Details shows %s paid on %s (Estimated payments), so this step adds nothing more.", Money(Dollars(doneCents)), DateWords(doneAt))}
	case pay.penalty == 0 && voucher == 0 && !penaltyLikely(pay, short):
		more := " A payment now only makes the refund bigger."
		if owed > 0 {
			more = fmt.Sprintf(" A payment now only lowers the %s you'd pay at filing.", Money(owed))
		}
		it.Card.Fit = engine.Fit{State: "fits", Reason: noNeedWords(e, pay) + more}
		if pay.overpaid == 0 && owed > 0 {
			it.Card.Fit.Reason = fmt.Sprintf("No penalty expected: withholding and payments reach the safe amount.%s", more)
		}
	default:
		it.Card.Fit = engine.Fit{State: "fits"}
	}
	it.Words = fmt.Sprintf("Estimated payment %s on %s", Money(amount), DateWords(date))
	form := fmt.Sprintf("the %d Form 1040-ES voucher %d (Print and file, Payments)", yr, k+1)
	if yr > 2026 {
		form = fmt.Sprintf("a %d Form 1040-ES voucher (waiting for the %d Form 1040-ES; the IRS usually posts it in January)", yr, yr)
	}
	switch {
	case tooLate:
		it.Card.How = fmt.Sprintf("Pay what you owe for %d when you file, by %s.", yr, DateWords(e.FileDate()))
		if !e.Today.After(last) {
			it.Card.How = fmt.Sprintf("Choose a date from today to %s, the last estimated payment date for %d.", DateWords(last), yr)
		}
	default:
		it.Card.How = fmt.Sprintf("Pay %s to the IRS by %s: online at IRS.gov/payments (choose estimated tax for %d), or by mail with %s.", Money(amount), DateWords(date), yr, form)
		if voucher > 0 && amount != voucher && yr <= 2026 {
			it.Card.How += fmt.Sprintf(" The voucher says %s; write %s on it.", Money(voucher), Money(amount))
		}
	}

	if amount > 0 {
		it.Cash = []engine.CashNeed{CashNeed(amount, date)}
		st.In.PaymentForms.Estimated.Payments = append(st.In.PaymentForms.Estimated.Payments, calc.DatedPayment{Date: date.Format(time.DateOnly), Amount: calc.Amount{Cents: amount * 100, Src: it.Src()}})
		AddCents(&st.In.Payments.Estimated, amount*100, it)
	}

	d := &it.Card.Details
	d.WhatHappens = "The payment goes on Form 1040 line 26 (estimated tax payments) and on Form 2210 on its date. The tax itself doesn't change."
	d.MoneyMoves = "The money comes from savings by the date, not from paychecks. It comes back at filing as a bigger refund or less to pay, together with any penalty it avoids. A payment only stops the penalty from growing after it is paid: an installment paid short keeps its penalty until then."
	d.Watch = "Keep the confirmation of an online payment, or a copy of the voucher and check. On a joint return one payment covers both of you. State estimated tax is separate."
	if yr > 2026 {
		d.Watch += fmt.Sprintf(" Each year's vouchers need that year's form: the %d Form 1040-ES isn't out yet.", yr)
	}
	d.WorthItWhen = "A penalty for paying too little is likely and withholding can't cover it (no paychecks left, or not enough), or you'd rather pay from savings than from paychecks."
	d.Rules = append(d.Rules, payingRules(e)...)

	paidBy := model.PersonTaxpayer
	if e.Joint() {
		paidBy = model.OwnerJoint
	}
	applied := amount
	it.DidIt = &DidItWrite{
		Section: model.SectionEstimates,
		From:    first,
		To:      to,
		What: func(a int64) string {
			return fmt.Sprintf("%s estimated tax payment for %d", Money(a), yr)
		},
		Add: func(e *Env, saved json.RawMessage, a int64, day time.Time, note string) (any, error) {
			if a != applied {
				return nil, apperr.Validation("amount", "This step plans a payment of %s. To add a different amount, change the step first, or type the payment in Details (Estimated payments).", Money(applied))
			}
			var s model.Estimates
			if err := decodeSection(saved, &s, "estimated payments"); err != nil {
				return nil, err
			}
			if s.Payments == nil {
				s.Payments = []model.EstimatedPayment{}
			}
			s.Payments = append(s.Payments, model.EstimatedPayment{Date: day.Format(time.DateOnly), Amount: model.Cents(a * 100), Status: "paid", PaidBy: paidBy})
			return s, nil
		},
		Find: func(e *Env, _ func(string) bool) (time.Time, int64, bool) {
			// the estimated payments in Details carry no note: a paid
			// payment of the planned amount (any amount when the step
			// pays what the voucher says) in the step's period is it
			var at time.Time
			var cents int64
			found := false
			for _, pm := range e.Data().Sections.Estimates.Payments {
				if matches(pm) {
					found = true
					cents += int64(pm.Amount)
					if d := ParseDate(pm.Date); d.After(at) {
						at = d
					}
				}
			}
			return at, Dollars(cents), found
		},
	}
	planned := asked
	it.Follow = func(fe *Env) engine.FollowItem { return s17Follow(fe, it.DidIt, planned, date, to) }
	it.Finish = s17Finish
	return nil
}

// s17Finish completes the card with calculator runs: the penalty words and
// the comparison with withholding the same money (S16).
func s17Finish(f *Finished) error {
	alt := ""
	it := f.Item
	if f.After != nil && it.Amount > 0 && Lookup("s16") != nil {
		e := f.Env
		for _, person := range e.Persons() {
			w, ok := s16W2(e, person, 0)
			if !ok || w.Paychecks == nil || w.Paychecks.PaychecksLeft == 0 || e.YearEnded() {
				continue
			}
			n := int64(w.Paychecks.PaychecksLeft)
			per := (it.Amount + n - 1) / n
			alt16, in, err := f.Apply("s16", Encode(s16Params{Person: person, Document: w.ID, Amount: &per}))
			if err != nil || alt16.Amount < per {
				break // the paychecks can't carry it
			}
			res, err := f.Compute(in)
			if err != nil {
				return err
			}
			mine := Penalty(f.Before) - Penalty(f.After)
			by := Penalty(f.Before) - Penalty(res[0])
			switch {
			case by > mine:
				alt = fmt.Sprintf("Withholding the same %s from %s last %s instead (%s more each, Form W-4) would lower the penalty by %s: withholding counts as paid evenly through the year, a payment only from the day it is paid.",
					Money(it.Amount), e.Possessive(person), Plural(int(n), "paycheck", "paychecks"), Money(per), Money(by))
			case mine > 0:
				alt = fmt.Sprintf("Withholding the same %s from %s last %s would do no more: no earlier installment is short.", Money(it.Amount), e.Possessive(person), Plural(int(n), "paycheck", "paychecks"))
			}
			break
		}
	}
	finishPaying(f, alt)
	return nil
}

// s17Follow compares the planned payment with the estimated payments in
// Details: done once one of the planned amount is paid in the step's period.
func s17Follow(e *Env, d *DidItWrite, planned int64, date, to time.Time) engine.FollowItem {
	fi := engine.FollowItem{Title: "Estimated payment", Planned: planned, State: "open"}
	if at, paid, ok := d.Find(e, nil); ok {
		fi.Actual = paid
		var mark string
		fi.State, mark = FollowState(planned, paid)
		fi.Words = fmt.Sprintf("Estimated payment: planned %s by %s · Details shows %s paid, the last on %s · %s", Money(planned), DateWords(date), Money(paid), DateWords(at), mark)
		return fi
	}
	if e.Today.After(to) {
		fi.State = "notYet"
		fi.Words = fmt.Sprintf("Estimated payment: planned %s by %s · no payment is in Details, and the return's due date (%s) passed", Money(planned), DateWords(date), DateWords(to))
		return fi
	}
	fi.DidIt = planned > 0
	fi.Words = fmt.Sprintf("Estimated payment: pay %s by %s", Money(planned), DateWords(date))
	return fi
}

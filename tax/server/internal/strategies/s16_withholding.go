package strategies

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"time"

	"seriextax/internal/calc"
	"seriextax/internal/engine"
	"seriextax/internal/filing"
	"seriextax/internal/withholding"
)

// S16 · Change withholding (Form W-4), per person with a W-2 whose pay stub
// shows paychecks left (final-ux 6).
//
// Params (whole dollars):
//
//	{"person": "taxpayer", "document": 12, "amount": 850}
//
// The keys:
//   - person: whose paychecks ("taxpayer" or "spouse"); empty takes the
//     first filer with paychecks left.
//   - document: the W-2 (employer) whose payroll withholds more; 0 takes the
//     person's W-2 with a pay stub and paychecks left.
//   - amount: extra federal income tax withheld from each paycheck left
//     (Form W-4, step 4(c)); missing starts at what brings the year's
//     payments to the safe amount when a penalty is likely, else at what
//     covers the amount owed at filing, up to what the paychecks can carry.
//
// The move adds the extra to W-2 box 2 (Form 1040 line 25a) through the
// payroll method of internal/withholding. The total tax stays the same;
// the refund, the amount owed and the penalty for paying too little change.
// Form 2210 counts withholding as paid evenly through the year (Internal
// Revenue Code 6654(g)), so more withholding in December fixes a shortfall
// from April; an estimated payment (S17) counts only from the day it is
// paid. The card finds "ends the penalty" with calculator runs and compares
// itself with an estimated payment of the same money.
type s16Params struct {
	Person   string `json:"person,omitempty"`
	Document int64  `json:"document,omitempty"`
	Amount   *int64 `json:"amount,omitempty"`
}

// payingNotice is what both paying strategies say (final-ux 6).
const payingNotice = "Your total tax stays the same. This only changes when you pay."

func init() {
	Register(Def{
		Type:      "s16",
		Title:     "Change withholding (Form W-4)",
		Search:    []string{"w-4", "w4", "withholding", "withhold", "paycheck", "penalty", "owe", "underpayment"},
		Optimizer: true,
		Paying:    true,
		Notice:    payingNotice,
		Offers:    s16Offers,
		Apply:     s16Apply,
	})
}

// ---------------------------------------------------------------------------
// Paying during the year (shared by S16 and S17)

// paying is what a return says about paying during the year: the Form 2210
// and Form 1040-ES worksheet lines the calculator puts on Form 1040, the
// penalty and the bottom line (whole dollars).
type paying struct {
	required  int64  // the safe amount to pay during the year (ws.es.required)
	withheld  int64  // ws.es.withheld
	estimated int64  // ws.es.estimated
	rule      string // what the safe amount is: "90% of your 2026 tax"
	penalty   int64  // Penalty
	known     bool   // last year's tax is known, so the penalty is on line 38
	owed      int64  // Form 1040 line 37
	overpaid  int64  // line 34
}

func payingOf(in *calc.Input, res *calc.Result) paying {
	p := paying{required: Line(res, "f1040", "ws.es.required"), withheld: Line(res, "f1040", "ws.es.withheld"),
		estimated: Line(res, "f1040", "ws.es.estimated"), penalty: Penalty(res), known: in.PaymentForms.Prior != nil}
	if res != nil {
		p.owed, p.overpaid = res.Summary.AmountOwed, res.Summary.Overpaid
		for _, f := range res.Forms {
			if f.ID == "f1040" {
				p.rule = f.Text["ws.es.rule"]
			}
		}
	}
	return p
}

// paidAbove is what the cards above changed in the payments made during the
// year (cents; positive is more paid): W-2 box 2 and estimated payments. A
// strategy can't run the calculator, so its starting amount counts these
// and not the change in tax the cards above make; the card's calculator
// runs (Finish) say the exact penalty.
func paidAbove(st *Stack) (withheld, estimated int64) {
	for _, w := range st.In.W2s {
		withheld += w.FedWithheld.Cents
	}
	for _, w := range st.Env.Run.Input.W2s {
		withheld -= w.FedWithheld.Cents
	}
	estimated = st.In.Payments.Estimated.Cents - st.Env.Run.Input.Payments.Estimated.Cents
	return withheld, estimated
}

// payNeeds is what the year still needs paid, with the cards above counted:
// short of the safe amount, and owed at filing (dollars, not below 0).
func payNeeds(st *Stack) (p paying, short, owed int64) {
	e := st.Env
	p = payingOf(&e.Run.Input, e.Calc())
	w, est := paidAbove(st)
	more := Dollars(w + est)
	if p.required > 0 {
		short = max(0, p.required-p.withheld-p.estimated-more)
	}
	owed = max(0, p.owed-p.overpaid-more)
	return p, short, owed
}

// penaltyLikely reports whether the year's payments leave a penalty: the
// return shows one, or the cards above took withholding away and left the
// payments short of the safe amount.
func penaltyLikely(p paying, short int64) bool {
	return p.penalty > 0 || (p.required > 0 && short > 0 && p.withheld+p.estimated >= p.required)
}

// penaltyWords says what a move does to the penalty for paying too little
// (before and after, whole dollars): "ends the $212 penalty", "lowers the
// penalty by $87 (to $125)".
func penaltyWords(before, after int64) string {
	switch {
	case before > 0 && after == 0:
		return fmt.Sprintf("ends the %s penalty for paying too little during the year", Money(before))
	case after < before:
		return fmt.Sprintf("lowers the penalty for paying too little by %s (to %s)", Money(before-after), Money(after))
	case after > before:
		return fmt.Sprintf("raises the penalty for paying too little by %s (to %s)", Money(after-before), Money(after))
	}
	return ""
}

// payingHeadline is a paying card's headline: what it does to the penalty,
// else to the bottom line at filing (refund is the change in Net).
func payingHeadline(before, after, refund int64) string {
	switch {
	case before > 0 && after == 0:
		return fmt.Sprintf("Ends the %s penalty", Money(before))
	case after < before:
		return fmt.Sprintf("Lowers the penalty by %s", Money(before-after))
	case after > before:
		return fmt.Sprintf("Raises the penalty by %s", Money(after-before))
	}
	switch {
	case refund > 0:
		return fmt.Sprintf("Pays %s more during the year", Money(refund))
	case refund < 0:
		return fmt.Sprintf("Pays %s less during the year", Money(-refund))
	}
	return "No change at filing"
}

// finishPaying completes a paying card (S16, S17): headline and comparison
// from the penalty before and after, the penalty in the money moves' words,
// and no "each extra dollar saves" stretches (a paying move saves no tax).
func finishPaying(f *Finished, alt string) {
	c := f.Card
	known := f.Env.Run.Input.PaymentForms.Prior != nil
	before := Penalty(f.Before)
	if f.After != nil {
		after := Penalty(f.After)
		c.Headline = payingHeadline(before, after, c.InPlan.Refund)
		if w := penaltyWords(before, after); w != "" {
			c.InPlan.Words += " · penalty " + Signed(after-before)
			c.Compare = "In this plan it " + w + "."
		} else {
			c.Compare = "In this plan it doesn't change the penalty for paying too little."
		}
	}
	if f.Alone != nil {
		start := Penalty(f.Start)
		alone := Penalty(f.Alone)
		if alone != start {
			c.OnItsOwn.Words += " · penalty " + Signed(alone-start)
		}
		if f.After != nil {
			if w := penaltyWords(start, alone); w != "" && alone-start != Penalty(f.After)-before {
				c.Compare += " On its own it " + w + "."
			}
		} else {
			c.Headline = "Off · kept to compare"
			if w := penaltyWords(start, alone); w != "" {
				c.Compare = "Off. On its own it " + w + "."
			}
		}
	}
	if !known && before > 0 {
		c.Compare += fmt.Sprintf(" Your %d tax isn't in Details (Last year in 8 numbers), so this is the most the penalty can be; with it the penalty may be smaller or none.", f.Env.Year-1)
	}
	if alt != "" {
		c.Compare += " " + alt
	}
	c.Compare += " " + payingNotice
	for i := range c.Controls {
		c.Controls[i].Stretches = []engine.Stretch{}
	}
}

// ---------------------------------------------------------------------------
// S16

func s16Title(e *Env, p string) string {
	if e.Name(p) == "you" {
		return "Change your withholding (Form W-4)"
	}
	return fmt.Sprintf("Change %s withholding (Form W-4)", e.Possessive(p))
}

// s16W2 picks the W-2 whose payroll withholds more: the one asked for, else
// the person's first W-2 with paychecks left, else one with a pay stub,
// else the first.
func s16W2(e *Env, person string, doc int64) (W2Doc, bool) {
	var pick W2Doc
	rank := -1
	for _, w := range e.W2s(person) {
		if doc != 0 {
			if w.ID == doc {
				return w, true
			}
			continue
		}
		r := 0
		switch {
		case w.Paychecks != nil && w.Paychecks.PaychecksLeft > 0:
			r = 2
		case w.Paychecks != nil:
			r = 1
		}
		if r > rank {
			pick, rank = w, r
		}
	}
	return pick, rank >= 0
}

func s16Offers(e *Env) []Offer {
	p := payingOf(&e.Run.Input, e.Calc())
	var out []Offer
	for _, person := range e.Persons() {
		w, ok := s16W2(e, person, 0)
		if !ok {
			continue
		}
		o := Offer{Person: person, Title: s16Title(e, person), Params: s16Params{Person: person, Document: w.ID}, Fit: "fits", Words: []string{w.Employer}}
		switch {
		case w.Paychecks == nil:
			o.Fit, o.Why = "doesntFit", s16NoStub(e, person, w)
		case e.YearEnded() || w.Paychecks.PaychecksLeft == 0:
			o.Fit, o.Why = "tooLate", TooLateWords(e, fmt.Sprintf("the last %d paycheck has passed", e.Year))
		case p.penalty == 0 && p.owed == 0:
			o.Fit, o.Why = "doesntFit", noNeedWords(e, p)
		}
		out = append(out, o)
	}
	if out == nil {
		out = append(out, Offer{Title: "Change withholding (Form W-4)", Fit: "doesntFit",
			Why: "No W-2 is in Documents: withholding changes go through an employer's payroll."})
	}
	return out
}

// s16NoStub says why a W-2 without a pay stub can't take the change.
func s16NoStub(e *Env, p string, w W2Doc) string {
	why := fmt.Sprintf("SerieX needs %s latest pay stub from %s to know the paychecks left (Documents, W-2, Estimate from a pay stub).", e.Possessive(p), w.Employer)
	if w.PaycheckError != "" {
		why += " The pay stub there couldn't be used: " + w.PaycheckError
	}
	return why
}

// noNeedWords says that nothing needs paying during the year.
func noNeedWords(e *Env, p paying) string {
	safe := ""
	if p.required > 0 {
		safe = fmt.Sprintf(" (%s", Money(p.required))
		if p.rule != "" {
			safe += ", " + p.rule
		}
		safe += ")"
	}
	refund := "nothing is owed at filing"
	if p.overpaid > 0 {
		refund = fmt.Sprintf("your return gets a refund of %s", Money(p.overpaid))
	}
	return fmt.Sprintf("No penalty expected: withholding and payments reach the safe amount%s, and %s.", safe, refund)
}

func s16Apply(st *Stack, it *Item) error {
	e := st.Env
	var p s16Params
	if err := DecodeParams(it, &p); err != nil {
		return err
	}
	if err := AmountParam(it, "amount", p.Amount); err != nil {
		return err
	}
	def := ""
	for _, o := range s16Offers(e) {
		if o.Person != "" && def == "" {
			def = o.Person
		}
	}
	person, err := PersonParam(st, it, p.Person, def)
	if err != nil {
		return err
	}
	whose := e.Possessive(person)
	it.Main, it.Card.Person = "amount", person
	it.WithAmount = func(x int64) json.RawMessage { q := p; q.Amount = &x; return Encode(q) }
	it.Card.Title = s16Title(e, person)
	it.Short = "Withholding"
	if e.Name(person) != "you" {
		it.Short = whose + " withholding"
	}
	it.Card.Description = "Payroll withholds more federal income tax from each paycheck left in the year (Form W-4, step 4(c)). The tax stays the same; more of it is paid during the year."
	s16Details(e, it)
	w, ok := s16W2(e, person, p.Document)
	if !ok && p.Document != 0 {
		return InvalidParam(it, "document", "this W-2 isn't one of %s W-2s.", whose)
	}
	if !ok {
		it.Card.Fit = engine.Fit{State: "doesntFit", Reason: fmt.Sprintf("No W-2 of %s is in Documents: withholding changes go through an employer's payroll.", e.Name(person))}
		it.Words = "No paychecks to withhold from"
		return nil
	}
	proj := w.Paychecks
	if proj == nil {
		it.Card.Fit = engine.Fit{State: "doesntFit", Reason: s16NoStub(e, person, w)}
		it.Card.How = fmt.Sprintf("Add %s latest pay stub from %s (Documents, W-2, Estimate from a pay stub) to see the paychecks left and what they can carry.", whose, w.Employer)
		it.Words = "No pay stub to work from"
		return nil
	}
	n := proj.PaychecksLeft
	yr := e.Year
	switch {
	case len(proj.PayDatesLeft) > 0:
		it.Card.Deadline = e.Deadline(ParseDate(proj.PayDatesLeft[0]), fmt.Sprintf("before %s next paycheck (later means fewer paychecks)", whose))
	case n == 0:
		it.Card.Deadline = e.Deadline(ParseDate(proj.PayDate), fmt.Sprintf("%s last paycheck of %d", whose, yr))
		it.Card.Deadline.Passed, it.Card.Deadline.DaysLeft = true, 0
		it.Card.Deadline.Words = strings.Replace(it.Card.Deadline.Words, DaysLeftWords(0), "passed", 1)
	default:
		it.Card.Deadline = e.Deadline(e.YearEnd(), fmt.Sprintf("before %s last paycheck of %d", whose, yr))
	}
	tooLate := e.YearEnded() || n == 0 || it.Card.Deadline.Passed

	// what each paycheck left can still pay out, with the changes above
	prior := st.PayrollChanges(w.ID)
	floor := e.Floor()
	top := int64(0)
	carryKnown := false
	if !tooLate {
		if c, err := proj.CanCarry(withholding.KindExtraWithholding, floor, prior); err == nil {
			top, carryKnown = c.PerPaycheck/100, true
		} else if r, err := proj.Change(withholding.ChangeRequest{Changes: prior, Floor: &floor}); err == nil {
			// the stub's take-home pay wasn't typed: the most a paycheck
			// can pay is what is left of it after the money taken out
			low := int64(-1)
			for _, c := range r.After {
				left := c.Gross - c.Retirement - c.Benefits - c.Roth - c.FederalTax - c.SocialSecurityTax - c.MedicareTax
				if low < 0 || left < low {
					low = left
				}
			}
			top = max(0, low) / 100
		}
	}
	it.Max = top

	// the starting amount: what the year still needs, spread over the
	// paychecks left
	pay, short, owed := payNeeds(st)
	likely := penaltyLikely(pay, short)
	target, startWords := owed, "We started at what covers the amount you'd owe at filing. Slide to change."
	if likely && short > 0 {
		target, startWords = short, "We started at what brings the year's payments to the safe amount. Slide to change."
	}
	start := int64(0)
	if n > 0 {
		start = (target + int64(n) - 1) / int64(n)
	}
	if start > top {
		start = top
		if carryKnown {
			startWords = fmt.Sprintf("We started at what %s paychecks can carry, keeping %s a paycheck. Slide to change.", whose, Money(Dollars(floor)))
		}
	}
	asked := start
	if p.Amount != nil {
		asked = *p.Amount
	} else if !tooLate && start > 0 {
		it.Card.Start = startWords
	}
	amount := int64(0)
	if !tooLate {
		from := "what the paychecks left can pay"
		if carryKnown {
			from = fmt.Sprintf("what %s paychecks can carry, keeping %s a paycheck", whose, Money(Dollars(floor)))
		}
		amount = Clamp(it, asked, top, from)
	}
	it.Amount = amount
	ctl := engine.Control{ID: "amount", Kind: "amount", Label: "Extra withholding per paycheck", Value: amount, Min: 0, Max: top}
	if !tooLate && top > 0 && n > 0 {
		if likely && short > 0 {
			if x := (short + int64(n) - 1) / int64(n); x < top {
				it.Stops = append(it.Stops, engine.Stop{Amount: x, Label: fmt.Sprintf("%s: reaches the safe amount", Num(x)), Kind: "room"})
				ctl.QuickPicks = append(ctl.QuickPicks, engine.QuickPick{Label: "Reach the safe amount", Amount: x})
			}
		}
		if owed > 0 {
			if x := (owed + int64(n) - 1) / int64(n); x < top {
				it.Stops = append(it.Stops, engine.Stop{Amount: x, Label: fmt.Sprintf("%s: covers what you'd owe at filing", Num(x)), Kind: "all"})
				ctl.QuickPicks = append(ctl.QuickPicks, engine.QuickPick{Label: "Cover what you'd owe", Amount: x})
			}
		}
		label := "what the paychecks left can pay"
		if carryKnown {
			label = fmt.Sprintf("what the paychecks can carry, keeping %s a paycheck", Money(Dollars(floor)))
		}
		it.Stops = append(it.Stops, engine.Stop{Amount: top, Label: label, Kind: "carry"})
		ctl.QuickPicks = append(ctl.QuickPicks, engine.QuickPick{Label: fmt.Sprintf("What %s paychecks can carry", whose), Amount: top})
	}
	it.Card.Controls = []engine.Control{ctl}

	room := fmt.Sprintf("Up to %s a paycheck: ", Money(top))
	if carryKnown {
		room += fmt.Sprintf("what %s %s can carry, keeping %s of take-home pay a paycheck (Planning details).", whose, Plural(n, "paycheck left", "paychecks left"), Money(Dollars(floor)))
	} else {
		room += fmt.Sprintf("what is left of %s paychecks after the money taken out now. Type the take-home pay on the pay stub to keep some of it.", whose)
	}
	if pay.required > 0 {
		room += fmt.Sprintf(" The safe amount to pay during %d is %s", yr, Money(pay.required))
		if pay.rule != "" {
			room += " (" + pay.rule + ")"
		}
		room += fmt.Sprintf("; withholding and estimated payments come to %s", Money(pay.withheld+pay.estimated))
		if short > 0 {
			room += fmt.Sprintf(", %s short", Money(short))
		}
		room += "."
	}
	it.Card.Room = room

	switch {
	case tooLate:
		it.Card.Fit = engine.Fit{State: "tooLate", Reason: TooLateWords(e, fmt.Sprintf("the last %d paycheck has passed", yr))}
		it.Card.How = fmt.Sprintf("No paychecks are left in %d. To pay more of the %d tax now, make an estimated payment by %s.", yr, yr, DateWords(estLastDate(e)))
	case pay.penalty == 0 && owed == 0 && !likely:
		it.Card.Fit = engine.Fit{State: "fits", Reason: noNeedWords(e, pay) + " Withholding more only makes the refund bigger."}
	default:
		it.Card.Fit = engine.Fit{State: "fits"}
	}
	it.Words = fmt.Sprintf("Extra withholding %s a paycheck", Money(amount))
	if !tooLate {
		it.Card.How = fmt.Sprintf("Ask %s payroll to withhold %s more from each of %s last %s (Form W-4, step 4(c))", w.Employer, Money(amount), whose, Plural(n, "paycheck", "paychecks"))
		if k := len(proj.PayDatesLeft); k > 1 {
			it.Card.How += fmt.Sprintf(", %s to %s", ShortDate(ParseDate(proj.PayDatesLeft[0])), ShortDate(ParseDate(proj.PayDatesLeft[k-1])))
		} else if k == 1 {
			it.Card.How += ", " + ShortDate(ParseDate(proj.PayDatesLeft[0]))
		}
		it.Card.How += fmt.Sprintf(". Give payroll a new Form W-4 again in January, or the extra keeps coming out in %d.", yr+1)
	}

	// the move: the payroll method adds the extra to each paycheck left
	if amount > 0 && !tooLate {
		eff, err := st.Payroll(w, person, withholding.Change{Kind: withholding.KindExtraWithholding, Amount: amount * 100}, true)
		if err != nil {
			return InvalidParam(it, "amount", "%s", err.Error())
		}
		it.Payroll = append(it.Payroll, eff)
		idx := st.W2Index(w.ID)
		if idx < 0 {
			return fmt.Errorf("strategies: %s is not in the return", w.Label)
		}
		AddCents(&st.In.W2s[idx].FedWithheld, eff.Delta.FederalTax, it)
	}
	for _, c := range proj.Sources {
		if strings.Contains(c.What, "percentage method") || strings.Contains(c.Source.Title, "15-T") {
			it.Card.Details.Rules = append(it.Card.Details.Rules, engine.RuleLink{Text: "The extra comes on top of what the percentage method for automated payroll systems withholds",
				Source: c.Source.Title + ", " + c.Source.At, URL: c.Source.URL, Checked: e.Checked})
			break
		}
	}
	planned, wDoc := amount, w
	it.Follow = func(fe *Env) engine.FollowItem { return s16Follow(fe, person, wDoc, planned, n) }
	it.Finish = func(f *Finished) error { return s16Finish(f, w, person, top) }
	return nil
}

// s16Details are the five Details parts.
func s16Details(e *Env, it *Item) {
	d := &it.Card.Details
	d.WhatHappens = "Payroll withholds the extra federal income tax from each paycheck left (Form W-4, step 4(c)). W-2 box 2 grows by it, so Form 1040 line 25a and the payments on line 33 grow; the tax itself doesn't change."
	d.MoneyMoves = "Each paycheck left takes home the extra less. It comes back at filing as a bigger refund or less to pay, together with any penalty it avoids. Withholding counts as paid evenly through the year, so more withholding in December fixes a shortfall from April; an estimated payment counts only from the day it is paid."
	d.Watch = "Ask payroll for a new Form W-4 again in January, or the extra keeps coming out of next year's paychecks. State tax isn't counted. Payroll needs the form before the pay date, often a few days before."
	d.WorthItWhen = "You'd owe a penalty for paying too little during the year, or a large amount at filing, and can live on smaller paychecks for the rest of the year."
	d.Rules = append(d.Rules, payingRules(e)...)
	d.Rules = append(d.Rules, engine.RuleLink{Text: fmt.Sprintf("Form W-4, step 4(c): extra tax to withhold from each paycheck (%d form)", min(e.Year, 2026)),
		Source: fmt.Sprintf("%d Form W-4, Employee's Withholding Certificate, step 4(c)", min(e.Year, 2026)), URL: "https://www.irs.gov/pub/irs-pdf/fw4.pdf", Checked: e.Checked})
}

// payingRules are the rules both paying cards cite: the safe amounts, the
// installment dates, and withholding counted as paid evenly.
func payingRules(e *Env) []engine.RuleLink {
	yr := min(e.Year, 2026)
	es := "https://www.irs.gov/pub/irs-pdf/f1040es.pdf"
	if e.Year == 2025 {
		es = "https://www.irs.gov/pub/irs-prior/f1040es--2025.pdf"
	}
	out := []engine.RuleLink{
		{Text: "No penalty when the year's withholding and estimated payments reach the smaller of 90% of this year's tax and 100% of last year's (110% when last year's adjusted gross income was over $150,000; $75,000 married filing separately), or when the tax less withholding is under $1,000",
			Source: fmt.Sprintf("%d Form 1040-ES, p. 1; Internal Revenue Code 6654(d) and (e)", yr), URL: es, Checked: e.Checked},
		{Text: "Withholding counts as paid in four equal parts on the installment dates, unless you choose the actual dates (Form 2210 box D); an estimated payment counts on the day it is paid",
			Source: "2025 Instructions for Form 2210, p. 3; Internal Revenue Code 6654(g)", URL: "https://www.irs.gov/pub/irs-prior/i2210--2025.pdf", Checked: e.Checked},
	}
	var dates []string
	for _, d := range e.Dates.Estimates {
		if !d.Date.IsZero() {
			dates = append(dates, DateWords(d.Date.Time))
		}
	}
	if len(dates) == 4 {
		src := e.Dates.Estimates[3].Source
		r := engine.RuleLink{Text: fmt.Sprintf("Estimated payments for %d are due %s", e.Year, JoinWords(dates)), Source: src.Title, URL: src.Link(), Checked: e.Checked}
		if src.At != "" {
			r.Source += ", " + src.At
		}
		if st := e.Dates.Estimates[3].Status; st != filing.Final && st != filing.Draft {
			r.Text += " (worked out from the weekend and holiday rule: the IRS hasn't published them yet)"
		}
		out = append(out, r)
	}
	return out
}

// estLastDate is the year's last estimated payment date (Jan 15 of the
// next year, moved off a weekend or holiday).
func estLastDate(e *Env) time.Time {
	if d := e.Dates.Estimates[3].Date; !d.IsZero() {
		return Day(d.Year(), d.Month(), d.Day())
	}
	return Day(e.Year+1, time.January, 15)
}

// sortCardStops orders a slider's stops by amount.
func sortCardStops(s []engine.Stop) {
	sort.SliceStable(s, func(a, b int) bool { return s[a].Amount < s[b].Amount })
}

// s16Finish completes the card with calculator runs: the penalty words, the
// stop where the penalty ends, and the comparison with an estimated payment
// of the same money (S17).
func s16Finish(f *Finished, w W2Doc, person string, top int64) error {
	c := f.Card
	it := f.Item
	n := 0
	if w.Paychecks != nil {
		n = w.Paychecks.PaychecksLeft
	}
	alt := ""
	if f.After != nil && it.Amount > 0 && n > 0 && Lookup("s17") != nil {
		total := it.Amount * int64(n)
		due := estNextDate(f.Env)
		if !due.IsZero() {
			if _, in, err := f.Apply("s17", Encode(s17Params{Amount: &total, Date: due.Format(time.DateOnly)})); err == nil {
				if res, err := f.Compute(in); err == nil {
					by := Penalty(f.Before) - Penalty(res[0])
					mine := Penalty(f.Before) - Penalty(f.After)
					switch {
					case by < mine:
						alt = fmt.Sprintf("An estimated payment of the same %s on %s would lower the penalty by %s instead: a payment counts only from the day it is paid, while withholding counts as paid evenly through the year.",
							Money(total), DateWords(due), Money(by))
					case mine > 0:
						alt = fmt.Sprintf("An estimated payment of the same %s on %s would do as much: no earlier installment is short.", Money(total), DateWords(due))
					}
				}
			}
		}
	}
	// the stop where the penalty ends, found by calculator runs
	if f.Stops && top > 0 && Penalty(f.Before) > 0 {
		at := func(x int64) (int64, error) {
			_, in, err := f.Apply("", it.WithAmount(x))
			if err != nil {
				return 0, err
			}
			res, err := f.Compute(in)
			if err != nil {
				return 0, err
			}
			return Penalty(res[0]), nil
		}
		p, err := at(top)
		if err != nil {
			return err
		}
		if p == 0 {
			lo, hi := int64(0), top
			for hi-lo > 1 {
				mid := (lo + hi) / 2
				pm, err := at(mid)
				if err != nil {
					return err
				}
				if pm == 0 {
					hi = mid
				} else {
					lo = mid
				}
			}
			for i := range c.Controls {
				ctl := &c.Controls[i]
				if ctl.ID != "amount" {
					continue
				}
				ctl.Stops = append(ctl.Stops, engine.Stop{Amount: hi, Label: fmt.Sprintf("%s: ends the penalty", Num(hi)), Kind: "threshold"})
				sortCardStops(ctl.Stops)
				ctl.QuickPicks = append([]engine.QuickPick{{Label: "End the penalty", Amount: hi}}, ctl.QuickPicks...)
			}
		} else if alt == "" {
			alt = fmt.Sprintf("Even %s a paycheck leaves a penalty of %s: an estimated payment can add to it.", Money(top), Money(p))
		}
	}
	finishPaying(f, alt)
	return nil
}

// s16Follow compares the planned withholding with W-2 box 2 as it is now.
func s16Follow(e *Env, person string, w W2Doc, perCheck int64, n int) engine.FollowItem {
	planned := perCheck * int64(n)
	fi := engine.FollowItem{Title: "Withholding", Planned: planned, State: "open"}
	var now *W2Doc
	for _, x := range e.W2s(person) {
		if x.ID == w.ID {
			x := x
			now = &x
		}
	}
	if now == nil {
		fi.Words = fmt.Sprintf("Withholding: planned +%s · %s W-2 from %s isn't in the return any more", Money(planned), e.Possessive(person), w.Employer)
		return fi
	}
	fi.Actual = Dollars(int64(now.Body.FederalWithheld))
	head := fmt.Sprintf("Withholding: planned +%s · %s W-2 box 2 shows %s", Money(planned), e.Possessive(person), Money(fi.Actual))
	if now.Estimate || now.Paychecks == nil || w.Paychecks == nil {
		fi.Words = head + " · check box 2 when the real W-2 comes"
		return fi
	}
	// the pay stub's projection shows what box 2 would be without the change
	baseline := Dollars(w.Paychecks.W2.Box2)
	var mark string
	fi.State, mark = FollowState(baseline+planned, fi.Actual)
	if fi.Actual <= baseline {
		fi.State, mark = "notYet", "not done"
	}
	fi.Words = head + fmt.Sprintf(" (%s expected without the change) · %s", Money(baseline), mark)
	return fi
}

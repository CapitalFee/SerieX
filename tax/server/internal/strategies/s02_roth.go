package strategies

import (
	"fmt"
	"strings"

	"seriextax/internal/calc"
	"seriextax/internal/engine"
	"seriextax/internal/model"
	"seriextax/internal/withholding"
)

// S02 · Roth or traditional? The share of a person's workplace or IRA
// contributions made as Roth money (final-ux 6). Roth money raises this
// year's tax ("Costs $X in 2026"), so the optimizer never picks it.
//
// Params:
//
//	{"person": "taxpayer", "account": "workplace", "share": 100}
//
// The keys:
//   - person: whose contributions; empty takes the first filer with a plan.
//   - account: "workplace" (the plan of the W-2 with a pay stub: the
//     before-tax money of the paychecks left, with what the cards above add)
//     or "ira" (the traditional IRA contributions for the year, with what the
//     cards above add).
//   - share: whole percent made as Roth money, 0 to 100 (missing: 100).
//
// Workplace money moved to Roth goes back into W-2 box 1 and box 12 moves
// from code D, E or G to AA, BB or EE; the paychecks then withhold more
// (internal/withholding). IRA money moved to Roth stops being deducted on
// Schedule 1 line 20; a Roth IRA needs income under the Roth IRA limits.
type s02Params struct {
	Person  string `json:"person,omitempty"`
	Account string `json:"account,omitempty"`
	Share   *int64 `json:"share,omitempty"`
}

func init() {
	Register(Def{
		Type:   "s02",
		Title:  "Roth or traditional?",
		Search: []string{"roth", "traditional", "401k", "401(k)", "ira", "after-tax"},
		Offers: s02Offers,
		Apply:  s02Apply,
	})
}

func s02Offers(e *Env) []Offer {
	var out []Offer
	for _, p := range e.Persons() {
		if w, ok := s01Plan(e, p, 0); ok {
			o := Offer{Person: p, Title: fmt.Sprintf("Roth or traditional for %s %s", e.Possessive(p), PlanName(w.Plan)),
				Params: s02Params{Person: p, Account: "workplace"}, Fit: "fits", Words: []string{w.Employer}}
			if e.YearEnded() || (w.Paychecks != nil && w.Paychecks.PaychecksLeft == 0) {
				o.Fit, o.Why = "tooLate", TooLateWords(e, fmt.Sprintf("the last %d paycheck has passed", e.Year))
			}
			out = append(out, o)
		}
	}
	if out == nil {
		out = append(out, Offer{Title: "Roth or traditional?", Fit: "doesntFit",
			Why: "No W-2 shows a workplace retirement plan, so there's no before-tax money to make Roth. For an IRA, add the IRA money to a plan first (put money in a traditional IRA)."})
	}
	return out
}

func s02Apply(st *Stack, it *Item) error {
	e := st.Env
	var p s02Params
	if err := DecodeParams(it, &p); err != nil {
		return err
	}
	switch p.Account {
	case "", "workplace", "ira":
	default:
		return InvalidParam(it, "account", "choose \"workplace\" or \"ira\".")
	}
	share := int64(100)
	if p.Share != nil {
		share = *p.Share
	}
	if share < 0 || share > 100 {
		return InvalidParam(it, "share", "the share is a whole percent from 0 to 100.")
	}
	def := ""
	for _, o := range s02Offers(e) {
		if o.Person != "" {
			def = o.Person
			break
		}
	}
	person, err := PersonParam(st, it, p.Person, def)
	if err != nil {
		return err
	}
	account := p.Account
	if account == "" {
		account = "workplace"
	}
	whose := e.Possessive(person)
	it.Card.Person = person
	if p.Share == nil {
		it.Card.Start = "We started at all of it as Roth money. Slide to change."
	}
	ctl := engine.Control{ID: "share", Kind: "percent", Label: "Made as Roth money", Value: share, Min: 0, Max: 100, Step: 10,
		QuickPicks: []engine.QuickPick{{Label: "None", Amount: 0}, {Label: "Half", Amount: 50}, {Label: "All", Amount: 100}}}
	acct := engine.Control{ID: "account", Kind: "choice", Label: "Which money", Text: account, Options: []engine.Option{
		{Value: "workplace", Label: "The workplace plan, from the paychecks left"}, {Value: "ira", Label: "The IRA money for the year"}}}
	it.Card.Controls = []engine.Control{ctl, acct}
	d := &it.Card.Details
	d.WorthItWhen = "You expect a higher tax rate when the money comes out."
	d.Watch = "Roth money must stay 5 years, and until 59½, for its earnings to come out tax-free. The choice can't be undone for money already put in."
	d.Rules = []engine.RuleLink{
		e.Amounts.Deferral.Rule(fmt.Sprintf("Roth and before-tax workplace money share one %s limit", e.Amounts.Deferral.Words()), e.Checked),
		e.Amounts.RothJoint.Rule(fmt.Sprintf("Roth IRA contributions shrink from %s of income on a joint return and %s single", Money(e.Amounts.RothJoint.Start), Money(e.Amounts.RothSingle.Start)), e.Checked),
	}
	if account == "ira" {
		return s02IRA(st, it, person, share)
	}
	w, ok := s01Plan(e, person, 0)
	it.Card.Title = fmt.Sprintf("Roth or traditional for %s workplace plan", whose)
	it.Short = whose + " Roth share"
	if !ok {
		it.Card.Fit = engine.Fit{State: "doesntFit", Reason: fmt.Sprintf("No W-2 of %s shows a workplace retirement plan.", e.Name(person))}
		it.Words = "No plan"
		return nil
	}
	plan := PlanName(w.Plan)
	pre, roth := deferralCodes(w.Plan)
	it.Card.Title = fmt.Sprintf("Roth or traditional for %s %s", whose, plan)
	it.Short = whose + " Roth " + plan
	it.Card.Description = fmt.Sprintf("The share of %s %s money put in as Roth money: taxed now, tax-free later.", whose, plan)
	proj := w.Paychecks
	var tooLate bool
	it.Card.Deadline, tooLate = e.PayDeadline(w, whose)
	if tooLate {
		it.Card.Fit = engine.Fit{State: "tooLate", Reason: TooLateWords(e, fmt.Sprintf("the last %d paycheck has passed", e.Year))}
		it.Words = "Roth share " + fmt.Sprint(share) + "%"
		return nil
	}
	idx := st.W2Index(w.ID)
	if idx < 0 {
		return fmt.Errorf("strategies: %s is not in the return", w.Label)
	}
	var movable int64 // before-tax cents that can still become Roth
	n := 0
	if proj != nil {
		n = proj.PaychecksLeft
		var perCheck int64 = proj.Average.Retirement
		for _, c := range st.PayrollChanges(w.ID) {
			if c.Kind == withholding.KindRetirement {
				perCheck += c.Amount
			}
		}
		movable = perCheck * int64(n)
	} else {
		for _, b := range st.In.W2s[idx].Box12 {
			if strings.EqualFold(b.Code, pre) {
				movable += b.Amount.Cents
			}
		}
	}
	moved := movable * share / 100
	it.Card.Fit = engine.Fit{State: "fits"}
	if movable <= 0 {
		it.Card.Fit = engine.Fit{State: "doesntFit", Reason: fmt.Sprintf("No before-tax %s money is left to go in for %d.", plan, e.Year)}
	}
	it.Words = fmt.Sprintf("Roth share %d%% (%s)", share, Money(Dollars(moved)))
	if proj != nil {
		it.Card.Room = fmt.Sprintf("%s paychecks left put %s before tax into the %s.", CapFirst(whose), CentsMoney(movable), plan)
		if typed := e.TypedPaychecks(w, whose); typed != "" {
			it.Card.Room += " " + typed
		}
		it.Card.How = fmt.Sprintf("Ask %s payroll to make %d%% of the %s money from the paychecks left Roth money.", w.Employer, share, plan)
	} else {
		it.Card.Room = fmt.Sprintf("%s W-2 shows %s before tax in the %s for %d. Without a pay stub SerieX counts the whole year's money; money already put in can't be changed.",
			CapFirst(whose), Money(Dollars(movable)), plan, e.Year)
		it.Card.How = fmt.Sprintf("Ask %s payroll to make %d%% of the %s money Roth money.", w.Employer, share, plan)
	}
	if moved <= 0 {
		return nil
	}
	if proj != nil && n > 0 {
		each := moved / int64(n)
		moved = each * int64(n)
		for _, ch := range []withholding.Change{{Kind: withholding.KindRetirement, Amount: -each}, {Kind: withholding.KindRoth, Amount: each}} {
			eff, err := st.Payroll(w, person, ch, true)
			if err != nil {
				return InvalidParam(it, "share", "%s", err.Error())
			}
			it.Payroll = append(it.Payroll, eff)
			AddCents(&st.In.W2s[idx].FedWithheld, max(eff.Delta.FederalTax, -st.In.W2s[idx].FedWithheld.Cents), it)
		}
	}
	x := &st.In.W2s[idx]
	AddCents(&x.Wages, moved, it)
	left := moved
	for i := len(x.Box12) - 1; i >= 0 && left > 0; i-- {
		if strings.EqualFold(x.Box12[i].Code, pre) {
			take := min(left, x.Box12[i].Amount.Cents)
			x.Box12[i].Amount.Cents -= take
			x.Box12[i].Amount.Src = it.Src()
			left -= take
		}
	}
	x.Box12 = append(x.Box12, calc.Box12{Code: roth, Amount: calc.Amount{Cents: moved, Src: it.Src()}})
	d.WhatHappens = fmt.Sprintf("%s of before-tax %s money becomes Roth money: it goes back into W-2 box 1 and is taxed in %d, and box 12 shows it under code %s instead of %s.",
		Money(Dollars(moved)), plan, e.Year, roth, pre)
	d.MoneyMoves = "The paychecks withhold more federal tax, so take-home pay falls a little; Social Security and Medicare tax don't change."
	return nil
}

// rothLimit is the Roth IRA limit at an income (Publication 590-A, Worksheet
// 2-2): the full limit below the range, nothing above it, and in between the
// limit times the share of the range left, rounded up to the next $10 and at
// least $200.
func rothLimit(limit, magi int64, ph Phase) int64 {
	switch {
	case magi <= ph.Start:
		return limit
	case magi >= ph.End() || ph.Width <= 0:
		return 0
	}
	l := (limit*(ph.End()-magi) + ph.Width*10 - 1) / (ph.Width * 10) * 10
	return max(l, 200)
}

// rothIn is a filer's Roth IRA money for the year in the input so far (cents).
func rothIn(in *calc.Input, p string) int64 {
	var c int64
	for _, x := range in.Adjustments.IRA {
		if x.Owner == owner(p) || (x.Owner == "" && p == model.PersonTaxpayer) {
			c += x.Roth.Cents
		}
	}
	return c
}

// s02IRA makes a share of the traditional IRA money for the year Roth money.
func s02IRA(st *Stack, it *Item, person string, share int64) error {
	e := st.Env
	whose := e.Possessive(person)
	it.Card.Title = fmt.Sprintf("Roth or traditional for %s IRA money", whose)
	it.Card.Description = fmt.Sprintf("The share of %s IRA money for %d put in a Roth IRA instead of a traditional one.", whose, e.Year)
	it.Short = whose + " Roth IRA share"
	var trad int64
	for _, x := range st.In.Adjustments.IRA {
		if x.Owner == owner(person) || (x.Owner == "" && person == model.PersonTaxpayer) {
			trad += x.Traditional.Cents
		}
	}
	due := e.FileDate()
	it.Card.Deadline = e.Deadline(due, "the filing deadline")
	f := s03Room(e, &st.In, person)
	ph := e.Amounts.RothSingle
	if e.Joint() || e.Status == "qss" {
		ph = e.Amounts.RothJoint
	} else if e.Status == "mfs" {
		ph = e.Amounts.RothMFS
	}
	moved := trad * share / 100
	// the Roth IRA limit shrinks inside its income range (Publication 590-A,
	// Worksheet 2-2): income for it leaves out Roth conversions
	magi := f.magi
	for _, q := range e.Persons() {
		if v, ok := LineOf(e.Calc(), "f8606", q, "18"); ok {
			magi -= v
		}
	}
	allowed := rothLimit(f.limit, magi, ph) - Dollars(rothIn(&st.In, person))
	if allowed < 0 {
		allowed = 0
	}
	switch {
	case e.Today.After(due):
		it.Card.Fit = engine.Fit{State: "tooLate", Reason: TooLateWords(e, fmt.Sprintf("IRA money for %d could go in until %s", e.Year, DateWords(due)))}
		moved = 0
	case trad <= 0:
		it.Card.Fit = engine.Fit{State: "doesntFit", Reason: fmt.Sprintf("No traditional IRA money for %d is on the return or in the cards above. Add \"Put money in a traditional IRA\" above this card.", e.Year)}
	case allowed <= 0 && magi >= ph.End():
		it.Card.Fit = engine.Fit{State: "doesntFit", Reason: fmt.Sprintf("A Roth IRA isn't allowed at your income: it is over %s.", Money(ph.End()))}
		moved = 0
	case allowed <= 0:
		it.Card.Fit = engine.Fit{State: "doesntFit", Reason: fmt.Sprintf("%s Roth IRA for %d is already at the limit your income allows.", CapFirst(whose), e.Year)}
		moved = 0
	default:
		it.Card.Fit = engine.Fit{State: "fits"}
		if magi > ph.Start {
			it.Card.Room = fmt.Sprintf("A Roth IRA allows %s for %d at your income: the limit shrinks between %s and %s.", Money(rothLimit(f.limit, magi, ph)), e.Year, Money(ph.Start), Money(ph.End()))
			if moved > allowed*100 {
				moved = allowed * 100
				it.Card.Room += fmt.Sprintf(" So %s of the IRA money can be Roth money.", Money(allowed))
			}
		}
	}
	it.Words = fmt.Sprintf("Roth IRA share %d%% (%s)", share, Money(Dollars(moved)))
	it.Card.How = fmt.Sprintf("Put %s of %s IRA money for %d in a Roth IRA instead, by %s.", Money(Dollars(moved)), whose, e.Year, DateWords(due))
	if moved > 0 {
		st.In.Adjustments.IRA = append(st.In.Adjustments.IRA, calc.IRAContribution{Owner: owner(person),
			Traditional: calc.Amount{Cents: -moved, Src: it.Src()}, Roth: calc.Amount{Cents: moved, Src: it.Src()}})
	}
	it.Card.Details.WhatHappens = "Roth IRA money isn't deducted, so Schedule 1 line 20 falls and this year's tax rises; it can come out tax-free later."
	it.Card.Details.MoneyMoves = "The same money goes in, so the cash needed doesn't change; the tax saved by the traditional IRA is given up."
	return nil
}

package strategies

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"seriextax/internal/calc"
	"seriextax/internal/engine"
	"seriextax/internal/model"
	"seriextax/internal/withholding"
)

// S01 · Put more into a workplace retirement plan (401(k), 403(b), 457(b));
// one card per person with a plan (final-ux 6 and 3.7 "One card, expanded").
//
// Params (whole dollars):
//
//	{"person": "taxpayer", "document": 12, "amount": 14500, "roth": 0, "withholding": "follows"}
//
// The keys:
//   - person: whose plan ("taxpayer" or "spouse"); empty takes the first
//     filer with a plan.
//   - document: the W-2 (employer) whose payroll takes the money; 0 takes
//     the person's W-2 with a plan and a pay stub, else the first with a plan.
//     When that W-2 is no longer the person's W-2 with a plan (replaced by
//     the real W-2, or deleted), the step follows the person's W-2 with a
//     plan now and says so (Card.Adjusted).
//   - amount: extra money before tax for the year; missing starts at the most
//     useful amount (all the room, or what the paychecks can carry when that
//     is less). Lowered to the room left when the papers change.
//   - roth: extra Roth catch-up money (shown when the catch-up must be Roth:
//     last year's Social Security wages from that employer were over the
//     threshold); it changes take-home pay, not the tax.
//   - withholding: "follows" (default; Preferences > "Withholding follows
//     payroll changes") or "same" (payroll keeps withholding as before).
//
// The move lowers W-2 box 1 (Form 1040 line 1a and everything below), adds
// the money to box 12 (D, E or G; AA, BB or EE for Roth) and, when
// withholding follows, lowers box 2 by what the payroll method of
// internal/withholding says the changed paychecks withhold less.
type s01Params struct {
	Person      string `json:"person,omitempty"`
	Document    int64  `json:"document,omitempty"`
	Amount      *int64 `json:"amount,omitempty"`
	Roth        *int64 `json:"roth,omitempty"`
	Withholding string `json:"withholding,omitempty"`
}

func init() {
	Register(Def{
		Type:      "s01",
		Title:     "Put more into a workplace retirement plan",
		Search:    []string{"401k", "401(k)", "403b", "403(b)", "457b", "457(b)", "retirement", "payroll", "catch-up", "deferral"},
		Optimizer: true,
		Offers:    s01Offers,
		Apply:     s01Apply,
	})
}

// Box 12 codes of workplace plans: the elective deferral limit of IRC 402(g)
// counts D, E, F, H, S, AA and BB together; a governmental 457(b) (G, EE) has
// its own equal limit.
var (
	codes402g = map[string]bool{"D": true, "E": true, "F": true, "H": true, "S": true, "AA": true, "BB": true}
	codes457b = map[string]bool{"G": true, "EE": true}
)

func deferralCodes(plan string) (pre, roth string) {
	switch plan {
	case withholding.Plan403b:
		return "E", "BB"
	case withholding.Plan457b:
		return "G", "EE"
	}
	return "D", "AA"
}

// s01Plan picks the W-2 whose payroll takes the money.
func s01Plan(e *Env, person string, doc int64) (W2Doc, bool) {
	var pick W2Doc
	found := false
	for _, w := range e.W2s(person) {
		if w.Plan == "" || w.Body.StatutoryEmployee {
			continue
		}
		if doc != 0 {
			if w.ID == doc {
				return w, true
			}
			continue
		}
		if !found || (pick.Paychecks == nil && w.Paychecks != nil) {
			pick, found = w, true
		}
	}
	return pick, found
}

func s01Offers(e *Env) []Offer {
	var out []Offer
	for _, p := range e.Persons() {
		w, ok := s01Plan(e, p, 0)
		if !ok {
			continue
		}
		o := Offer{Person: p, Title: fmt.Sprintf("Put more into %s %s", e.Possessive(p), PlanName(w.Plan)),
			Params: s01Params{Person: p, Document: w.ID}, Fit: "fits", Words: []string{w.Employer}}
		r := s01Room(e, nil, p, w)
		switch {
		case e.YearEnded() || (w.Paychecks != nil && w.Paychecks.PaychecksLeft == 0):
			o.Fit, o.Why = "tooLate", TooLateWords(e, fmt.Sprintf("the last %d paycheck has passed", e.Year))
		case r.preTax <= 0 && r.roth <= 0:
			o.Fit, o.Why = "doesntFit", fmt.Sprintf("%s no room left: %s limit − %s already.", CapFirst(e.Name(p))+" "+has(e, p), r.limit.Words(), Money(r.already))
		}
		out = append(out, o)
	}
	if out == nil {
		out = append(out, Offer{Title: "Put more into a workplace retirement plan", Fit: "doesntFit",
			Why: "No W-2 shows a workplace retirement plan (box 13 checked, or a box 12 code D, E or G)."})
	}
	return out
}

func has(e *Env, p string) string {
	if e.Name(p) == "you" {
		return "have"
	}
	return "has"
}

// s01Rooms is a person's room in a workplace plan.
type s01Rooms struct {
	limit, catchUp Limit // the elective deferral limit and the catch-up that applies (Dollars 0 when none)
	catchWords     string
	already        int64 // dollars already in for the year (box 12, projected), with the cards above
	preTax, roth   int64 // room before tax, and Roth catch-up room
	rothRequired   bool
	rothWhy        string // why the catch-up must be Roth, in numbers
	rothAssumed    bool   // last year's wages are unknown; this year's decided
	prior          PriorWages
}

func s01Room(e *Env, in *calc.Input, p string, w W2Doc) s01Rooms {
	am := e.Amounts
	r := s01Rooms{limit: am.Deferral}
	switch age := e.Age(p); {
	case age >= 60 && age <= 63:
		r.catchUp, r.catchWords = am.CatchUp6063, "ages 60 to 63"
	case age >= 50:
		r.catchUp, r.catchWords = am.CatchUp50, "50 or older"
	}
	if in == nil {
		in = &e.Run.Input
	}
	set := codes402g
	if w.Plan == withholding.Plan457b {
		set = codes457b
	}
	// for the plan follow-up, a real W-2 that kept its pay stub counts what
	// the pay stub projected (what was going in before the plan), so the
	// money the plan added doesn't use up its own room
	stubAt := -1
	if e.AsPlanned && w.Stub != nil && !w.Estimate {
		stubAt = w2IndexIn(&e.Run.Input, w.ID) // the same place in any input of the plan
	}
	var already int64
	for i, x := range in.W2s {
		if x.Owner != owner(p) && !(x.Owner == "" && p == model.PersonTaxpayer) {
			continue
		}
		for _, b := range x.Box12 {
			if set[strings.ToUpper(b.Code)] && (i != stubAt || strings.HasPrefix(b.Amount.Src, "plan:")) {
				already += b.Amount.Cents
			}
		}
		if i == stubAt {
			for _, b := range w.Stub.W2.Box12 {
				if set[b.Code] {
					already += b.Amount
				}
			}
		}
	}
	r.already = Dollars(already)
	total := max(0, r.limit.Dollars+r.catchUp.Dollars-r.already)
	r.preTax = total
	if r.catchUp.Dollars > 0 && e.Year >= 2026 {
		thr := am.RothCatchUpWages
		r.prior = e.PriorSocialSecurityWages(p, w.Employer, w.EIN)
		who := e.Possessive(p)
		switch {
		case r.prior.Known && r.prior.Cents > thr.Dollars*100:
			r.rothRequired = true
			r.rothWhy = fmt.Sprintf("because %s %d Social Security wages from %s (%s) were over %s", who, e.Year-1, w.Employer, Money(Dollars(r.prior.Cents)), thr.Words())
		case !r.prior.Known && int64(w.Body.SocialSecurityWages) > thr.Dollars*100:
			r.rothRequired, r.rothAssumed = true, true
			r.rothWhy = fmt.Sprintf("because %s %d Social Security wages from %s aren't in Planning details, and this year's (%s) are over %s", who, e.Year-1, w.Employer,
				Money(Dollars(int64(w.Body.SocialSecurityWages))), thr.Words())
		}
		if r.rothRequired {
			r.preTax = max(0, r.limit.Dollars-r.already)
			r.roth = total - r.preTax
		}
	}
	return r
}

func s01Apply(st *Stack, it *Item) error {
	e := st.Env
	var p s01Params
	if err := DecodeParams(it, &p); err != nil {
		return err
	}
	if err := AmountParam(it, "amount", p.Amount); err != nil {
		return err
	}
	if err := AmountParam(it, "roth", p.Roth); err != nil {
		return err
	}
	switch p.Withholding {
	case "", "follows", "same":
	default:
		return InvalidParam(it, "withholding", "choose \"follows\" or \"same\".")
	}
	def := ""
	if p.Person == "" {
		for _, o := range s01Offers(e) {
			if o.Person != "" {
				def = o.Person
				break
			}
		}
	}
	person, err := PersonParam(st, it, p.Person, def)
	if err != nil {
		return err
	}
	it.Main, it.Card.Person = "amount", person
	it.WithAmount = func(x int64) json.RawMessage { q := p; q.Amount = &x; return Encode(q) }
	who, whose := e.Name(person), e.Possessive(person)
	w, ok := s01Plan(e, person, p.Document)
	replaced := ""
	if !ok && p.Document != 0 {
		// plans follow the latest papers: the W-2 the step was made for was
		// replaced (the real W-2 took the estimate's place) or deleted
		if w, ok = s01Plan(e, person, 0); ok {
			replaced = fmt.Sprintf("This step was made for a W-2 that is no longer %s W-2 with a workplace plan, so it now uses %s W-2 from %s.", whose, whose, w.Employer)
		}
	}
	if p.Document < 0 {
		return InvalidParam(it, "document", "the document is a positive number.")
	}
	it.Card.Title = "Put more into " + whose + " workplace retirement plan"
	it.Short = whose + " workplace plan"
	if !ok {
		it.Card.Fit = engine.Fit{State: "doesntFit", Reason: fmt.Sprintf("No W-2 of %s shows a workplace retirement plan (box 13 checked, or a box 12 code D, E or G).", who)}
		it.Words = "No plan to put money into"
		if p.Document != 0 {
			planned := int64(0)
			if p.Amount != nil {
				planned = *p.Amount
			}
			it.Follow = func(fe *Env) engine.FollowItem {
				return engine.FollowItem{Title: "Workplace retirement plan", Planned: planned, State: "open",
					Words: fmt.Sprintf("Workplace retirement plan: planned +%s · %s W-2 with a workplace plan isn't in the return any more", Money(planned), fe.Possessive(person))}
			}
		}
		return nil
	}
	plan := PlanName(w.Plan)
	it.Card.Title = fmt.Sprintf("Put more into %s %s", whose, plan)
	it.Short = whose + " " + plan
	it.Card.Description = fmt.Sprintf("More of %s pay goes into the workplace retirement plan before tax, through payroll.", whose)
	r := s01Room(e, &st.In, person, w)
	proj := w.Paychecks
	pre, rothCode := deferralCodes(w.Plan)
	follows := p.Withholding != "same"
	yr := e.Year

	// the deadline: before the next paycheck after today, to use all that
	// are left; too late only once the last one has passed
	var tooLate bool
	it.Card.Deadline, tooLate = e.PayDeadline(w, whose)

	// what the paychecks left can pay and carry
	n := 0
	if proj != nil {
		n = proj.PaychecksLeft
	}
	prior := st.PayrollChanges(w.ID)
	floor := e.Floor()
	top := r.preTax
	limitedByPay := false
	payWords := ""
	if box1 := Dollars(int64(w.Body.Wages)); top > box1 && proj == nil {
		top, limitedByPay = box1, true
	}
	if proj == nil && !e.YearEnded() && e.Today.Year() == yr {
		// without a pay stub the paychecks left are unknown: count the pay
		// left in the year from the W-2's pay for the year, day by day
		pay := Dollars(int64(w.Body.MedicareWages))
		if pay == 0 {
			pay = Dollars(int64(w.Body.Wages))
		}
		days := DaysBetween(e.Today, e.YearEnd()) + 1
		yearDays := DaysBetween(Day(yr, time.January, 1), e.YearEnd()) + 1
		left := pay * int64(days) / int64(yearDays)
		if left < top {
			top, limitedByPay = left, true
		}
		payWords = fmt.Sprintf(" SerieX doesn't know %s paychecks left: it counts about %s of pay left in %d (W-2 box 5, %s, spread over the year, from %s to Dec 31). Add %s latest pay stub to be exact.",
			whose, Money(left), yr, Money(pay), ShortDate(e.Today), whose)
	}
	if typed := e.TypedPaychecks(w, whose); typed != "" && !tooLate {
		payWords += " " + typed
	}
	carryTotal := int64(-1)
	if proj != nil && n > 0 {
		payMax := int64(0)
		if c, err := proj.CanCarry(withholding.KindRetirement, 0, prior); err == nil {
			payMax = c.PerPaycheck * int64(n) / 100
		} else {
			payMax = proj.Average.FederalWages * int64(n) / 100
		}
		if payMax < top {
			top, limitedByPay = payMax, true
		}
		if c, err := proj.CanCarry(withholding.KindRetirement, floor, prior); err == nil {
			carryTotal = c.PerPaycheck * int64(n) / 100
		}
	}
	if tooLate {
		top = 0
	}
	it.Max = top

	// controls, stops and the starting amount
	start := top
	startWords := "We started at all the room left. Slide to change."
	if carryTotal >= 0 && carryTotal < top {
		start = carryTotal
		startWords = fmt.Sprintf("We started at what %s paychecks can carry, keeping %s a paycheck. Slide to change.", whose, Money(Dollars(floor)))
	}
	asked := start
	if p.Amount != nil {
		asked = *p.Amount
	} else if !tooLate {
		it.Card.Start = startWords
	}
	from := "from the real W-2"
	if w.Estimate {
		from = "from " + whose + " W-2 estimate"
	}
	if limitedByPay {
		from = "what the paychecks left can pay"
		if payWords != "" {
			from = "about the pay left this year"
		}
	}
	amount := asked
	if !tooLate {
		amount = Clamp(it, asked, top, from)
	} else {
		amount = 0
	}
	if replaced != "" {
		it.Card.Adjusted = strings.TrimSpace(replaced + " " + it.Card.Adjusted)
	}
	it.Amount = amount
	amountCtl := engine.Control{ID: "amount", Kind: "amount", Label: fmt.Sprintf("Extra before tax for %d", yr), Value: amount, Min: 0, Max: top}
	if !tooLate && top > 0 {
		if carryTotal >= 0 {
			amountCtl.QuickPicks = append(amountCtl.QuickPicks, engine.QuickPick{Label: fmt.Sprintf("What %s paychecks can carry", whose), Amount: min(carryTotal, top)})
			if carryTotal < top {
				it.Stops = append(it.Stops, engine.Stop{Amount: carryTotal, Label: fmt.Sprintf("%s: keeps %s a paycheck", Num(carryTotal), Money(Dollars(floor))), Kind: "carry"})
			}
		}
		amountCtl.QuickPicks = append(amountCtl.QuickPicks, engine.QuickPick{Label: "All the room", Amount: top})
		label := "all the room before tax"
		switch {
		case limitedByPay && payWords != "":
			label = "about all the pay left this year"
		case limitedByPay:
			label = "all the paychecks left can pay"
		}
		it.Stops = append(it.Stops, engine.Stop{Amount: top, Label: label, Kind: "room"})
	}
	it.Card.Controls = []engine.Control{amountCtl}

	roth := int64(0)
	rothTop := r.roth
	if r.rothRequired && rothTop > 0 {
		if p.Roth != nil {
			roth = *p.Roth
		}
		if tooLate {
			rothTop = 0
		}
		if proj != nil && n > 0 && !tooLate {
			others := append(append([]withholding.Change(nil), prior...), withholding.Change{Kind: withholding.KindRetirement, Amount: centsEach(amount, n)})
			if c, err := proj.CanCarry(withholding.KindRoth, 0, others); err == nil {
				rothTop = min(rothTop, c.PerPaycheck*int64(n)/100)
			}
		}
		roth = min(roth, rothTop)
		it.Card.Controls = append(it.Card.Controls, engine.Control{ID: "roth", Kind: "amount", Label: "Also put in Roth catch-up money", Value: roth, Min: 0, Max: rothTop})
	}

	// room, how and the rules
	room := fmt.Sprintf("Room: %s limit", r.limit.Words())
	if r.catchUp.Dollars > 0 && !r.rothRequired {
		room += fmt.Sprintf(" + %s catch-up (%s)", r.catchUp.Words(), r.catchWords)
	}
	room += fmt.Sprintf(" − %s already = %s before tax.", Money(r.already), Money(r.preTax))
	if r.rothRequired {
		room += fmt.Sprintf(" %s %s catch-up (%s) must go in as Roth money, %s; Roth money doesn't lower %d tax.", CapFirst(whose), r.catchUp.Words(), r.catchWords, r.rothWhy, yr)
		if r.rothAssumed {
			room += fmt.Sprintf(" Add last year's Social Security wages from %s in Planning details to be sure.", w.Employer)
		}
	}
	if r.catchUp.Dollars == 0 && e.Age(person) == 0 {
		room += fmt.Sprintf(" Add %s date of birth to see whether a catch-up applies.", whose)
	}
	room += payWords
	it.Card.Room = room
	switch {
	case tooLate:
		it.Card.How = fmt.Sprintf("No paychecks are left in %d. Ask %s payroll about %d before the first paycheck of the year.", yr, w.Employer, yr+1)
	case proj != nil && n > 0 && amount > 0:
		it.Card.How = fmt.Sprintf("Ask %s payroll to add %s to %s", w.Employer, CentsMoney(centsEach(amount, n)), EachOfLast(whose, n))
		if k := len(proj.PayDatesLeft); k > 1 {
			it.Card.How += fmt.Sprintf(" (%s to %s)", ShortDate(ParseDate(proj.PayDatesLeft[0])), ShortDate(ParseDate(proj.PayDatesLeft[k-1])))
		} else if k == 1 {
			it.Card.How += fmt.Sprintf(" (%s)", ShortDate(ParseDate(proj.PayDatesLeft[0])))
		}
		it.Card.How += "."
	case amount == 0 && top <= 0 && rothTop > 0:
		it.Card.How = fmt.Sprintf("The room before tax is used up. Ask %s payroll to put up to %s of Roth catch-up money into the %s from the paychecks left in %d.", w.Employer, Money(rothTop), plan, yr)
	default:
		it.Card.How = fmt.Sprintf("Ask %s payroll to put %s more into the %s before tax from the paychecks left in %d.", w.Employer, Money(amount), plan, yr)
		if proj == nil {
			it.Card.How += fmt.Sprintf(" Add %s latest pay stub (Documents, W-2, Estimate from a pay stub) to see the paychecks left and what they can carry.", whose)
		}
	}

	// fit
	switch {
	case tooLate:
		it.Card.Fit = engine.Fit{State: "tooLate", Reason: TooLateWords(e, fmt.Sprintf("the last %d paycheck has passed", yr))}
	case top <= 0 && rothTop <= 0:
		it.Card.Fit = engine.Fit{State: "doesntFit", Reason: fmt.Sprintf("%s no room left: %s limit − %s already.", CapFirst(who)+" "+has(e, person), r.limit.Words(), Money(r.already))}
	default:
		it.Card.Fit = engine.Fit{State: "fits"}
	}

	// the move: paychecks first (withholding through internal/withholding), then the W-2
	it.Words = "Extra before tax " + Money(amount)
	if roth > 0 {
		it.Words += " and Roth catch-up " + Money(roth)
	}
	idx := st.W2Index(w.ID)
	if idx < 0 {
		return fmt.Errorf("strategies: %s is not in the return", w.Label)
	}
	moneyNote := ""
	if amount > 0 {
		cents := amount * 100
		if proj != nil && n > 0 {
			each := centsEach(amount, n)
			cents = each * int64(n)
			eff, err := st.Payroll(w, person, withholding.Change{Kind: withholding.KindRetirement, Amount: each}, follows)
			if err != nil {
				return InvalidParam(it, "amount", "%s", err.Error())
			}
			it.Payroll = append(it.Payroll, eff)
			if follows {
				AddCents(&st.In.W2s[idx].FedWithheld, max(eff.Delta.FederalTax, -st.In.W2s[idx].FedWithheld.Cents), it)
			}
		} else {
			moneyNote = fmt.Sprintf(" Without a pay stub SerieX can't tell how much less %s paychecks will withhold, so the plan keeps box 2 as it is and take-home pay falls by at most the money put in.", whose)
			it.Payroll = append(it.Payroll, NoStubEffect(w, person, withholding.KindRetirement, cents))
		}
		x := &st.In.W2s[idx]
		AddCents(&x.Wages, -min(cents, x.Wages.Cents), it)
		x.Box12 = append(x.Box12, calc.Box12{Code: pre, Amount: calc.Amount{Cents: cents, Src: it.Src()}})
	}
	if roth > 0 {
		cents := roth * 100
		if proj != nil && n > 0 {
			each := centsEach(roth, n)
			cents = each * int64(n)
			eff, err := st.Payroll(w, person, withholding.Change{Kind: withholding.KindRoth, Amount: each}, follows)
			if err != nil {
				return InvalidParam(it, "roth", "%s", err.Error())
			}
			it.Payroll = append(it.Payroll, eff)
		}
		x := &st.In.W2s[idx]
		x.Box12 = append(x.Box12, calc.Box12{Code: rothCode, Amount: calc.Amount{Cents: cents, Src: it.Src()}})
	}

	// the five Details parts
	d := &it.Card.Details
	d.WhatHappens = fmt.Sprintf("%s payroll puts %s more into %s %s before tax. W-2 box 1 falls by that much, so Form 1040 line 1a and everything figured from it fall too; box 12 code %s grows by it.",
		w.Employer, Money(amount), whose, plan, pre)
	if follows {
		d.MoneyMoves = "Withholding follows the change (Preferences, \"Withholding follows payroll changes\"): SerieX works out the federal tax the changed paychecks withhold with the IRS percentage method (Publication 15-T), set to match the pay stub. Social Security and Medicare tax don't change: they are still figured on 401(k), 403(b) and 457(b) money."
	} else {
		d.MoneyMoves = "Withholding stays as it was (Preferences, \"Withholding follows payroll changes\" is off): the tax saved comes back as a bigger refund at filing, and take-home pay falls by the whole amount."
	}
	d.MoneyMoves += moneyNote
	d.Watch = "Some plans cap the share of a paycheck that can go in, or need a few days' notice before a payday. A 457(b) has its own limit, apart from a 401(k) or 403(b)."
	if r.rothRequired {
		d.Watch += fmt.Sprintf(" The catch-up must go in as Roth money for %s %s, so it doesn't lower the tax.", whose, plan)
	}
	d.WorthItWhen = "You can live on the smaller paychecks. Money in the plan usually can't come out before age 59½ without an extra 10% tax."
	d.Rules = []engine.RuleLink{
		r.limit.Rule(fmt.Sprintf("Elective deferral limit %s for %d (a governmental 457(b) has its own equal limit)", r.limit.Words(), yr), e.Checked),
		e.Amounts.CatchUp50.Rule(fmt.Sprintf("Catch-up %s at 50 or older", e.Amounts.CatchUp50.Words()), e.Checked),
		e.Amounts.CatchUp6063.Rule(fmt.Sprintf("Catch-up %s at ages 60 to 63, instead of the one at 50", e.Amounts.CatchUp6063.Words()), e.Checked),
	}
	if yr >= 2026 {
		d.Rules = append(d.Rules, e.Amounts.RothCatchUpWages.Rule(fmt.Sprintf("Catch-up money must be Roth when last year's Social Security wages from the employer (W-2 box 3) were over %s (Internal Revenue Code 414(v)(7))",
			e.Amounts.RothCatchUpWages.Words()), e.Checked))
	}
	if proj != nil {
		for _, c := range proj.Sources {
			if strings.Contains(c.What, "percentage method") || strings.Contains(c.Source.Title, "15-T") {
				d.Rules = append(d.Rules, engine.RuleLink{Text: "Federal withholding on the changed paychecks: the percentage method for automated payroll systems",
					Source: c.Source.Title + ", " + c.Source.At, URL: c.Source.URL, Checked: e.Checked})
				break
			}
		}
	}

	// follow-up: the planned money against the W-2's box 12. Without a pay
	// stub to show what was going in before the plan, a card left at its
	// starting amount is followed up as all the room before tax.
	planned, wDoc, preCode := asked, w, pre
	allRoom := proj == nil && p.Amount == nil && (e.AsPlanned || r.preTax <= 0)
	target := r.limit.Dollars
	if !r.rothRequired {
		target += r.catchUp.Dollars
	}
	it.Follow = func(fe *Env) engine.FollowItem {
		return s01Follow(fe, person, wDoc, preCode, planned, allRoom, target)
	}
	return nil
}

// centsEach splits whole dollars over n paychecks, to the cent.
func centsEach(dollars int64, n int) int64 {
	if n <= 0 {
		return dollars * 100
	}
	return (dollars*100 + int64(n)/2) / int64(n)
}

// s01Follow compares the planned money with box 12 of the W-2 as it is now:
// the W-2 the plan was made for, or the person's W-2 with a plan that took
// its place. planned is the extra money the card had while the move could
// still be made. allRoom says the card was left at its starting amount and no
// pay stub shows what was going in before the plan: it is then followed up as
// all the room before tax, target dollars in box 12 in all.
func s01Follow(e *Env, person string, w W2Doc, code string, planned int64, allRoom bool, target int64) engine.FollowItem {
	name := PlanName(w.Plan)
	fi := engine.FollowItem{Title: name, Planned: planned, State: "open"}
	whose := e.Possessive(person)
	var now *W2Doc
	for _, x := range e.W2s(person) {
		if x.ID == w.ID {
			x := x
			now = &x
		}
	}
	if now == nil {
		if x, ok := s01Plan(e, person, 0); ok {
			now = &x // the W-2 that took its place
		}
	}
	if now == nil {
		fi.Words = fmt.Sprintf("%s: planned +%s · %s W-2 from %s isn't in the return any more", name, Money(planned), whose, w.Employer)
		return fi
	}
	var actual int64
	for _, c := range now.Body.Codes {
		if strings.EqualFold(c.Code, code) {
			actual += int64(c.Amount)
		}
	}
	fi.Actual = Dollars(actual)
	plannedWords := "+" + Money(planned)
	if allRoom && now.Stub == nil {
		fi.Planned = target
		plannedWords = fmt.Sprintf("all the room before tax (%s in all)", Money(target))
	}
	head := fmt.Sprintf("%s: planned %s · %s W-2 box 12 %s shows %s", name, plannedWords, whose, code, Money(fi.Actual))
	if now.Estimate {
		fi.Words = head + " · still an estimate: check box 12 when the real W-2 comes"
		return fi
	}
	switch {
	case now.Stub != nil:
		// the pay stub the plan was made from shows what was going in before
		baseline := Dollars(now.Stub.W2.Code(code))
		mark := ""
		fi.State, mark = FollowState(baseline+planned, fi.Actual)
		if fi.Actual <= baseline {
			fi.State, mark = "notYet", "not done"
		}
		fi.Words = head + " · " + mark
	case allRoom:
		if fi.Actual >= target {
			fi.State, fi.Words = "done", head+" · done ✓"
		} else {
			fi.State, fi.Words = "notYet", head+fmt.Sprintf(" · %s short of the plan", Money(target-fi.Actual))
		}
	case fi.Actual >= e.Amounts.Deferral.Dollars:
		fi.State, fi.Words = "done", head+" · done ✓"
	default:
		fi.Words = head + fmt.Sprintf(" · check that it grew by %s", Money(planned))
	}
	return fi
}

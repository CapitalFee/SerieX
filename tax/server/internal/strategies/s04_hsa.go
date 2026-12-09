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
	"seriextax/internal/workpaper"
)

// S04 · Fill up the health savings account (HSA), per person with an
// account (final-ux 6).
//
// Params (whole dollars):
//
//	{"person": "spouse", "amount": 3750, "route": "direct"}
//
// The keys:
//   - person: whose account; empty takes the first filer with room.
//   - amount: money put in for the year; missing starts at all the room left.
//     Lowered to the room left when the papers change.
//   - route: "direct" (default: put in directly, until the filing deadline;
//     Schedule 1 line 13 through Form 8889) or "payroll" (through the
//     employer's cafeteria plan before the last paycheck: W-2 code W, which
//     also lowers Social Security and Medicare tax).
//
// Room is the calculator's own Form 8889 figure (f1040 "ws.hsa.<owner>.room":
// the limit for the months of high-deductible coverage, with the catch-up at
// 55 or older, less W-2 code W and what was already put in), less what the
// cards above put in.
type s04Params struct {
	Person string `json:"person,omitempty"`
	Amount *int64 `json:"amount,omitempty"`
	Route  string `json:"route,omitempty"`
}

func init() {
	Register(Def{
		Type:      "s04",
		Title:     "Fill up the health savings account (HSA)",
		Search:    []string{"hsa", "health savings account", "health", "medical", "8889", "high-deductible"},
		Optimizer: true,
		Offers:    s04Offers,
		Apply:     s04Apply,
	})
}

// hsaFacts finds a filer's account facts on the return.
func hsaFacts(e *Env, p string) *workpaper.HSAFacts {
	for i := range e.Work().Facts.HSA {
		if e.Work().Facts.HSA[i].Person == p {
			return &e.Work().Facts.HSA[i]
		}
	}
	return nil
}

func hdhpMonths(f *workpaper.HSAFacts) int {
	n := 0
	if f == nil {
		return 0
	}
	for _, c := range f.Coverage {
		if c == "self" || c == "family" {
			n++
		}
	}
	return n
}

func hsaRoom(e *Env, p string) int64 {
	return Line(e.Calc(), "f1040", "ws.hsa."+string(owner(p))+".room")
}

// hsaPersons are the filers with high-deductible coverage in Details.
func hsaPersons(e *Env) []string {
	var out []string
	for _, p := range e.Persons() {
		if hdhpMonths(hsaFacts(e, p)) > 0 {
			out = append(out, p)
		}
	}
	return out
}

func hsaTitle(e *Env, p string) string {
	if len(hsaPersons(e)) > 1 {
		return fmt.Sprintf("Fill up %s health savings account (HSA)", e.Possessive(p))
	}
	return "Fill up the health savings account (HSA)"
}

func s04Offers(e *Env) []Offer {
	var out []Offer
	for _, p := range hsaPersons(e) {
		o := Offer{Person: p, Title: hsaTitle(e, p), Params: s04Params{Person: p}, Fit: "fits", FilingTime: true}
		switch room := hsaRoom(e, p); {
		case e.Today.After(e.FileDate()):
			o.Fit, o.Why = "tooLate", TooLateWords(e, fmt.Sprintf("health savings account money for %d could go in until %s", e.Year, DateWords(e.FileDate())))
		case room <= 0:
			o.Fit, o.Why = "doesntFit", hsaNoRoom(e, p)
		}
		out = append(out, o)
	}
	if out == nil {
		out = append(out, Offer{Title: "Fill up the health savings account (HSA)", Fit: "doesntFit",
			Why: "No high-deductible health plan coverage is in Details (Retirement and health). A health savings account needs it."})
	}
	return out
}

func hsaNoRoom(e *Env, p string) string {
	f := hsaFacts(e, p)
	if f != nil && f.MedicareStart != "" {
		if d := ParseDate(f.MedicareStart); !d.IsZero() && d.Year() <= e.Year {
			return fmt.Sprintf("%s Medicare began %s, and no health savings account money can go in after it.", CapFirst(e.Possessive(p)), DateWords(d))
		}
	}
	return fmt.Sprintf("%s health savings account has no room left for %d.", CapFirst(e.Possessive(p)), e.Year)
}

// hsaPayrollW2 is the filer's W-2 whose pay stub can take payroll money:
// the first with paychecks still ahead today, else the first with a pay
// stub (ahead reports paychecks ahead; ok is false without a pay stub).
func hsaPayrollW2(e *Env, p string) (w W2Doc, ahead, ok bool) {
	for _, x := range e.W2s(p) {
		if x.Paychecks == nil {
			continue
		}
		if x.Paychecks.PaychecksLeft > 0 {
			return x, true, true
		}
		if !ok {
			w, ok = x, true
		}
	}
	return w, false, ok
}

// hsaMonths counts a filer's months of high-deductible coverage that count
// for the limit (before the month Medicare starts), the family months among
// them after the spouse rule (when both spouses are covered in a month and
// either has family coverage, both have the family limit), whether the
// family limit is shared with the other spouse's account, and whether the
// last-month rule applies (covered on December 1: the whole year counts).
func hsaMonths(e *Env, p string) (months, family int, shared, lastMonth bool) {
	elig := func(f *workpaper.HSAFacts) (el, fam [12]bool) {
		if f == nil || len(f.Coverage) != 12 {
			return
		}
		medicare := ParseDate(f.MedicareStart)
		for m := 0; m < 12; m++ {
			first := Day(e.Year, time.Month(m+1), 1)
			on := !medicare.IsZero() && !first.Before(medicare)
			c := f.Coverage[m]
			el[m] = (c == "self" || c == "family") && !on
			fam[m] = el[m] && c == "family"
		}
		return
	}
	mine, myFam := elig(hsaFacts(e, p))
	var otherFam int
	if e.Status == "mfj" || e.Status == "mfs" {
		other, oFam := elig(hsaFacts(e, otherOf(p)))
		for m := 0; m < 12; m++ {
			if mine[m] && other[m] && (myFam[m] || oFam[m]) {
				myFam[m], oFam[m] = true, true
			}
			if oFam[m] {
				otherFam++
			}
		}
	}
	for m := 0; m < 12; m++ {
		if mine[m] {
			months++
		}
		if myFam[m] {
			family++
		}
	}
	return months, family, family > 0 && otherFam > 0, mine[11]
}

// hsaRoomWords says where a filer's room comes from: "Room: $4,750 left for
// 2026: the $8,750 family limit plus the $1,000 catch-up at 55 or older, for
// 12 months of high-deductible coverage, less W-2 code W and what was already
// put in."
func hsaRoomWords(e *Env, p string, room int64) string {
	months, family, shared, last := hsaMonths(e, p)
	am := e.Amounts
	var limit string
	switch {
	case family == 0:
		limit = "the " + am.HSASelf.Words() + " self-only limit"
	case family == months:
		limit = "the " + am.HSAFamily.Words() + " family limit"
	default:
		limit = fmt.Sprintf("the %s family limit for %s and the %s self-only limit for %s", am.HSAFamily.Words(), Plural(family, "month", "months"),
			am.HSASelf.Words(), Plural(months-family, "month", "months"))
	}
	if shared {
		limit = fmt.Sprintf("%s share of %s (shared with %s account)", e.Possessive(p), limit, e.Possessive(otherOf(p)))
	}
	if e.Age(p) >= 55 {
		limit += fmt.Sprintf(" plus the %s catch-up at 55 or older", am.HSACatchUp.Words())
	}
	period := fmt.Sprintf("for %s of high-deductible coverage", Plural(months, "month", "months"))
	if f := hsaFacts(e, p); f != nil && months < 12 {
		if d := ParseDate(f.MedicareStart); !d.IsZero() && d.Year() == e.Year {
			period += fmt.Sprintf(" (Medicare began %s)", ShortDate(d))
		}
	}
	if last && months < 12 {
		period = "for the whole year (covered on Dec 1: the last-month rule)"
	}
	return fmt.Sprintf("Room: %s left for %d: %s, %s, less W-2 code W and what was already put in.", Money(room), e.Year, limit, period)
}

func s04Apply(st *Stack, it *Item) error {
	e := st.Env
	var p s04Params
	if err := DecodeParams(it, &p); err != nil {
		return err
	}
	if err := AmountParam(it, "amount", p.Amount); err != nil {
		return err
	}
	switch p.Route {
	case "", "direct", "payroll":
	default:
		return InvalidParam(it, "route", "choose \"direct\" or \"payroll\".")
	}
	def := ""
	if ps := hsaPersons(e); len(ps) > 0 {
		def = ps[0]
	}
	person, err := PersonParam(st, it, p.Person, def)
	if err != nil {
		return err
	}
	whose := e.Possessive(person)
	it.Main, it.Card.Person = "amount", person
	it.WithAmount = func(x int64) json.RawMessage { q := p; q.Amount = &x; return Encode(q) }
	it.Card.Title = hsaTitle(e, person)
	it.Short = "HSA"
	if len(hsaPersons(e)) > 1 {
		it.Short = whose + " HSA"
	}
	it.Card.Description = "Money put in a health savings account for the year lowers income, and it can pay medical costs tax-free at any age."
	facts := hsaFacts(e, person)
	if facts == nil {
		facts = &workpaper.HSAFacts{Person: person}
	}
	due := e.FileDate()
	afterDue := e.Today.After(due)
	w, ahead, hasStub := hsaPayrollW2(e, person)
	route := p.Route
	if route == "" {
		route = "direct"
	}
	direct := route == "direct"
	it.Card.FilingTime = direct
	// Through payroll the money must go in before the last paycheck: a plan
	// made that way is never refused when the papers change (the real W-2
	// without a pay stub, the last paycheck passed); its card says why it
	// can't be done and applies nothing.
	payTooLate, noStub := false, false
	n := 0
	if direct {
		it.Card.Deadline = e.Deadline(due, "the filing deadline (an extension doesn't add time)")
	} else {
		noStub = !hasStub
		if hasStub {
			it.Card.Deadline, payTooLate = e.PayDeadline(w, whose)
			if ahead {
				n = w.Paychecks.PaychecksLeft
			}
		} else {
			it.Card.Deadline, payTooLate = e.PayDeadline(W2Doc{}, whose)
		}
	}
	tooLate := afterDue || payTooLate
	room := max(0, hsaRoom(e, person)-st.Used("hsa:"+person))
	if e.AsPlanned && !direct && hasStub && !w.Estimate {
		// a real W-2 that kept its pay stub: the payroll money the plan
		// added (code W over what the pay stub projected) doesn't use up its
		// own room
		var paper int64
		for _, c := range w.Body.Codes {
			if strings.EqualFold(c.Code, "W") {
				paper += int64(c.Amount)
			}
		}
		room += max(0, Dollars(paper-w.Stub.W2.Code("W")))
	}
	top := room
	limitedByPay := false
	if !direct && n > 0 {
		if c, err := w.Paychecks.CanCarry(withholding.KindHSA, 0, st.PayrollChanges(w.ID)); err == nil && c.PerPaycheck*int64(n)/100 < top {
			top, limitedByPay = c.PerPaycheck*int64(n)/100, true
		}
	}
	if tooLate || hdhpMonths(facts) == 0 || (!direct && n == 0) {
		top = 0
	}
	it.Max = top
	asked := top
	if p.Amount != nil {
		asked = *p.Amount
	} else if top > 0 {
		it.Card.Start = "We started at all the room left. Slide to change."
	}
	from := "from W-2 code W and the contributions in Details"
	if limitedByPay {
		from = "what the paychecks left can pay"
	}
	amount := int64(0)
	if top > 0 {
		amount = Clamp(it, asked, top, from)
	}
	it.Amount = amount
	st.Use("hsa:"+person, amount)
	ctl := engine.Control{ID: "amount", Kind: "amount", Label: fmt.Sprintf("Health savings account money for %d", e.Year), Value: amount, Min: 0, Max: top}
	if top > 0 {
		ctl.QuickPicks = []engine.QuickPick{{Label: "All the room", Amount: top}}
		it.Stops = append(it.Stops, engine.Stop{Amount: top, Label: "all the room", Kind: "room"})
	}
	it.Card.Controls = []engine.Control{ctl, s04RouteControl(st, person, route, w, ahead, max(amount, room))}
	it.Card.Room = hsaRoomWords(e, person, room)
	directStill := fmt.Sprintf(" Directly, money for %d can still go in until %s.", e.Year, DateWords(due))
	switch {
	case afterDue:
		it.Card.Fit = engine.Fit{State: "tooLate", Reason: TooLateWords(e, fmt.Sprintf("health savings account money for %d could go in until %s", e.Year, DateWords(due)))}
	case hdhpMonths(facts) == 0:
		it.Card.Fit = engine.Fit{State: "doesntFit", Reason: fmt.Sprintf("No high-deductible health plan coverage for %s is in Details (Retirement and health). A health savings account needs it.", e.Name(person))}
	case payTooLate:
		it.Card.Fit = engine.Fit{State: "tooLate", Reason: TooLateWords(e, fmt.Sprintf("the last %d paycheck has passed", e.Year)) + directStill}
	case room <= 0:
		it.Card.Fit = engine.Fit{State: "doesntFit", Reason: hsaNoRoom(e, person)}
	case noStub:
		it.Card.Fit = engine.Fit{State: "doesntFit", Reason: fmt.Sprintf("Through payroll needs %s latest pay stub (Documents, W-2, Estimate from a pay stub) with paychecks left in %d.%s", whose, e.Year, directStill)}
	default:
		it.Card.Fit = engine.Fit{State: "fits"}
	}
	if amount > 0 && direct {
		it.Cash = []engine.CashNeed{CashNeed(amount, due)}
		it.Card.How = fmt.Sprintf("Put %s into %s health savings account directly, as a contribution for %d, by %s.", Money(amount), whose, e.Year, DateWords(due))
		it.Words = "Health savings account " + Money(amount) + " directly"
		idx := -1
		for i, h := range st.In.PaymentForms.HSA {
			if h.Owner == owner(person) || (h.Owner == "" && person == model.PersonTaxpayer) {
				idx = i
			}
		}
		if idx < 0 {
			st.In.PaymentForms.HSA = append(st.In.PaymentForms.HSA, calc.HSAPerson{Owner: owner(person), Coverage: append([]string(nil), facts.Coverage...), MedicareStart: facts.MedicareStart})
			idx = len(st.In.PaymentForms.HSA) - 1
		}
		AddCents(&st.In.PaymentForms.HSA[idx].Contributions, amount*100, it)
	}
	if amount > 0 && !direct {
		each := centsEach(amount, n)
		eff, err := st.Payroll(w, person, withholding.Change{Kind: withholding.KindHSA, Amount: each}, true)
		if err != nil {
			return InvalidParam(it, "amount", "%s", err.Error())
		}
		it.Payroll = append(it.Payroll, eff)
		idx := st.W2Index(w.ID)
		if idx < 0 {
			return fmt.Errorf("strategies: %s is not in the return", w.Label)
		}
		x := &st.In.W2s[idx]
		AddCents(&x.Wages, max(eff.Box1, -x.Wages.Cents), it)
		AddCents(&x.SSWages, max(eff.Box3, -x.SSWages.Cents), it)
		AddCents(&x.MedicareWages, max(eff.Box5, -x.MedicareWages.Cents), it)
		AddCents(&x.FedWithheld, max(eff.Delta.FederalTax, -x.FedWithheld.Cents), it)
		AddCents(&x.SSTax, max(eff.Delta.SocialSecurityTax, -x.SSTax.Cents), it)
		AddCents(&x.MedicareTax, max(eff.Delta.MedicareTax, -x.MedicareTax.Cents), it)
		x.Box12 = append(x.Box12, calc.Box12{Code: "W", Amount: calc.Amount{Cents: each * int64(n), Src: it.Src()}})
		for i := range st.In.PaymentForms.HSA {
			if st.In.PaymentForms.HSA[i].Owner == owner(person) && len(st.In.PaymentForms.HSA[i].Coverage) == 0 && len(facts.Coverage) == 12 {
				st.In.PaymentForms.HSA[i].Coverage = append([]string(nil), facts.Coverage...)
			}
		}
		it.Card.How = fmt.Sprintf("Ask %s payroll to put %s into the health savings account from %s, before tax.", w.Employer, CentsMoney(each), EachOfLast(whose, n))
		if typed := e.TypedPaychecks(w, whose); typed != "" {
			it.Card.How += " " + typed
		}
		it.Words = "Health savings account " + Money(amount) + " through payroll"
	}
	if amount == 0 {
		it.Words = "Health savings account $0"
		switch {
		case it.Card.How != "" || afterDue || room <= 0:
		case !direct && (payTooLate || noStub):
			it.Card.How = fmt.Sprintf("Choose Directly to put money into %s health savings account by %s.", whose, DateWords(due))
		default:
			it.Card.How = fmt.Sprintf("Put money into %s health savings account by %s.", whose, DateWords(due))
		}
	}
	d := &it.Card.Details
	d.WhatHappens = "Money put in directly is deducted on Schedule 1 line 13 (Form 8889). Money put in through payroll is left out of W-2 box 1 instead, and shows as code W."
	d.MoneyMoves = fmt.Sprintf("Directly, the money comes from savings by %s and the tax saved shows at filing. Through payroll, each paycheck left takes it before tax, so the paychecks withhold less and Social Security and Medicare tax are saved too; take-home pay falls by the rest.", DateWords(due))
	d.Watch = "Money over the limit costs 6% a year until it is taken out with its earnings (Form 5329). Coverage that starts late in the year counts for the whole year only if it lasts through the next year (the last-month rule). No money can go in once Medicare starts."
	d.WorthItWhen = "You have a high-deductible health plan and can set the money aside. Money in the account pays medical costs tax-free at any age."
	d.Rules = []engine.RuleLink{
		e.Amounts.HSASelf.Rule(fmt.Sprintf("Health savings account limit %s self-only, %s family for %d", e.Amounts.HSASelf.Words(), e.Amounts.HSAFamily.Words(), e.Year), e.Checked),
		e.Amounts.HSACatchUp.Rule(fmt.Sprintf("Catch-up %s at 55 or older, for each person with an account (Internal Revenue Code section 223(b)(3))", e.Amounts.HSACatchUp.Words()), e.Checked),
	}
	explicit := p.Amount != nil
	put := hsaPutIn(e, person)
	full := room <= 0 && put > 0 // what was put in used up the room
	if direct {
		it.DidIt = hsaDidIt(e, person, due)
		planned := asked
		it.Follow = func(fe *Env) engine.FollowItem {
			return contributionFollow(fe, it.DidIt, "Health savings account", person, planned, due, full, put)
		}
	} else {
		planned, wDoc := asked, w
		it.Follow = func(fe *Env) engine.FollowItem {
			return s04PayrollFollow(fe, person, wDoc, planned, explicit)
		}
	}
	return nil
}

// hsaPutIn is what a filer's account shows put in for the year (dollars):
// the contributions in Details and W-2 code W.
func hsaPutIn(e *Env, p string) int64 {
	var c int64
	if f := hsaFacts(e, p); f != nil {
		for _, d := range f.Direct {
			c += d.Amount.Cents
		}
		for _, a := range f.Payroll {
			c += a.Cents
		}
	}
	return Dollars(c)
}

// s04PayrollFollow compares health savings account money planned through
// payroll with W-2 box 12 code W: the W-2 the plan was made for, or the
// filer's W-2 that took its place (from the same employer, else the first).
// With the pay stub kept, the plan is done when code W reached what the pay
// stub projected plus the plan; without it, a card left at its starting
// amount (fill up the account) is done once the account has no room left.
func s04PayrollFollow(e *Env, person string, w W2Doc, planned int64, explicit bool) engine.FollowItem {
	fi := engine.FollowItem{Title: "Health savings account", Planned: planned, State: "open"}
	whose := e.Possessive(person)
	var now *W2Doc
	ws := e.W2s(person)
	for i := range ws {
		if ws[i].ID == w.ID && w.ID != 0 {
			now = &ws[i]
		}
	}
	for i := range ws {
		if now == nil && w.Employer != "" && strings.EqualFold(ws[i].Employer, w.Employer) {
			now = &ws[i]
		}
	}
	if now == nil && len(ws) > 0 {
		now = &ws[0]
	}
	if now == nil {
		fi.Words = fmt.Sprintf("Health savings account through payroll: planned %s · %s W-2 isn't in the return any more", Money(planned), whose)
		return fi
	}
	var actual int64
	for _, c := range now.Body.Codes {
		if strings.EqualFold(c.Code, "W") {
			actual += int64(c.Amount)
		}
	}
	fi.Actual = Dollars(actual)
	room := hsaRoom(e, person)
	plannedWords := Money(planned)
	if !explicit && now.Stub == nil {
		plannedWords = "to fill up the account"
	}
	head := fmt.Sprintf("Health savings account through payroll: planned %s · %s W-2 box 12 W shows %s", plannedWords, whose, Money(fi.Actual))
	switch {
	case now.Estimate:
		fi.Words = head + " · still an estimate: check box 12 W when the real W-2 comes"
	case now.Stub != nil:
		baseline := Dollars(now.Stub.W2.Code("W"))
		mark := ""
		fi.State, mark = FollowState(baseline+planned, fi.Actual)
		if fi.Actual <= baseline {
			fi.State, mark = "notYet", "not done"
		}
		fi.Words = head + " · " + mark
	case room <= 0:
		fi.State, fi.Words = "done", head+" · no room left · done ✓"
	case !explicit:
		fi.State = "partly"
		if fi.Actual == 0 {
			fi.State = "notYet"
		}
		fi.Words = head + fmt.Sprintf(" · %s of room left", Money(room))
		if !e.Today.After(e.FileDate()) {
			fi.Words += fmt.Sprintf(" (it can still go in directly until %s)", DateWords(e.FileDate()))
		}
	default:
		fi.Words = head + fmt.Sprintf(" · check that it grew by %s", Money(planned))
	}
	return fi
}

// s04RouteControl is the route choice, with what payroll would also save.
func s04RouteControl(st *Stack, person, route string, w W2Doc, hasPayroll bool, amount int64) engine.Control {
	e := st.Env
	due := e.FileDate()
	payroll := engine.Option{Value: "payroll", Label: "Through payroll, before the last paycheck"}
	if hasPayroll && amount > 0 {
		n := w.Paychecks.PaychecksLeft
		prior := st.PayrollChanges(w.ID)
		var r0 withholding.Delta
		if len(prior) > 0 {
			if r, err := w.Paychecks.Change(withholding.ChangeRequest{Changes: prior}); err == nil {
				r0 = r.RestOfYear
			}
		}
		ch := append(append([]withholding.Change(nil), prior...), withholding.Change{Kind: withholding.KindHSA, Amount: centsEach(amount, n)})
		if r1, err := w.Paychecks.Change(withholding.ChangeRequest{Changes: ch}); err == nil {
			if saved := -Dollars(r1.RestOfYear.SocialSecurityTax - r0.SocialSecurityTax + r1.RestOfYear.MedicareTax - r0.MedicareTax); saved > 0 {
				payroll.Words = fmt.Sprintf("Through %s payroll it would also save about %s of Social Security and Medicare tax.", e.Possessive(person), Money(saved))
			}
		}
	} else if !hasPayroll && w.Paychecks != nil {
		payroll.Words = fmt.Sprintf("No %d paychecks are left to put money in through payroll.", e.Year)
	} else if !hasPayroll {
		payroll.Words = fmt.Sprintf("Through payroll needs %s latest pay stub with paychecks left; it would also save Social Security and Medicare tax.", e.Possessive(person))
	}
	return engine.Control{ID: "route", Kind: "choice", Label: "How the money goes in", Text: route,
		Options: []engine.Option{{Value: "direct", Label: "Directly, until " + DateWords(due)}, payroll}}
}

// hsaDidIt writes a direct contribution into the hsa section.
func hsaDidIt(e *Env, person string, due time.Time) *DidItWrite {
	return &DidItWrite{
		Section: model.SectionHSA,
		From:    Day(e.Year, time.January, 1),
		To:      due,
		What: func(amount int64) string {
			return fmt.Sprintf("%s into %s health savings account for %d", Money(amount), e.Possessive(person), e.Year)
		},
		Add: func(e *Env, saved json.RawMessage, amount int64, date time.Time, note string) (any, error) {
			var s model.HSA
			if err := decodeSection(saved, &s, "health savings account"); err != nil {
				return nil, err
			}
			i := personIndex(s.People, func(x model.HSAPerson) string { return x.Person }, person)
			if i < 0 {
				s.People = append(s.People, model.HSAPerson{Person: person, Coverage: []string{}, Contributions: []model.Contribution{}})
				i = len(s.People) - 1
			}
			s.People[i].Contributions = append(s.People[i].Contributions, model.Contribution{Date: date.Format(time.DateOnly), Amount: model.Cents(amount * 100), Note: note})
			return s, nil
		},
		Find: func(e *Env, match func(string) bool) (time.Time, int64, bool) {
			var at time.Time
			var cents int64
			found := false
			for _, p := range e.Data().Sections.HSA.People {
				if p.Person != person {
					continue
				}
				for _, c := range p.Contributions {
					if match(c.Note) {
						_, at, _ = FromPlan(c.Note)
						cents += int64(c.Amount)
						found = true
					}
				}
			}
			return at, Dollars(cents), found
		},
	}
}

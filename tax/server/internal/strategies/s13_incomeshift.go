package strategies

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"

	"seriextax/internal/calc"
	"seriextax/internal/engine"
	"seriextax/internal/model"
	"seriextax/internal/taxdata"
)

// S13 · Move income to next year, final-ux 6. One card for the household:
// a bonus, business invoices or a sale paid in January instead of December.
//
// Params (whole dollars):
//
//	{"kind": "bonus", "person": "taxpayer", "amount": 10000}
//
// The keys:
//   - kind: "bonus" (pay from an employer: W-2 wages), "business" (invoices
//     of a business on the cash method: Schedule C gross receipts) or "sale"
//     (a planned sale with a gain: one of the plan's "what if" sales or the
//     gains a card above takes). Empty takes the first kind the year has.
//   - person: whose bonus or business; empty takes the first filer who has
//     one.
//   - amount: the income moved; missing starts at $0 (type the amount you
//     could move). At most that kind of income counted for the person in
//     the return so far.
//
// The move takes the income out of this year and puts it into next year's
// start (Card.TwoYears: "2026 tax −$2,200; 2027 tax about +$2,200"). A bonus
// lowers W-2 boxes 1, 3 and 5 of the person's W-2 with the most wages (a
// "what if" bonus first) and, on a real W-2, the tax withheld on it at the
// flat 22% rate employers use for bonuses (Publication 15, section 7), with
// its Social Security and Medicare tax; next year the same amounts are added.
// Business invoices lower Schedule C line 1 (income not on a form first);
// a sale's gain leaves Schedule D. Only income not paid yet can move: the
// employer must agree to pay the bonus in January.
type s13Params struct {
	Kind   string `json:"kind,omitempty"`
	Person string `json:"person,omitempty"`
	Amount *int64 `json:"amount,omitempty"`
}

func init() {
	Register(Def{
		Type:      "s13",
		Title:     "Move income to next year",
		Search:    []string{"bonus", "defer", "income", "invoices", "business", "sale", "january", "timing", "next year"},
		Optimizer: true,
		Offers:    s13Offers,
		Apply:     s13Apply,
	})
}

var s13KindList = []string{"bonus", "business", "sale"}

func s13KindWords(kind string) string {
	switch kind {
	case "bonus":
		return "A bonus"
	case "business":
		return "Business invoices"
	}
	return "A sale"
}

// s13Movable is the income of a kind counted for a person in the input so
// far (cents): W-2 box 1, Schedule C gross receipts, or the gains of
// planned sales (what-if sales and the sales of the cards above).
func s13Movable(in *calc.Input, kind, person string) int64 {
	var c int64
	switch kind {
	case "bonus":
		for _, w := range in.W2s {
			if mine(w.Owner, person) {
				c += w.Wages.Cents
			}
		}
	case "business":
		for _, b := range in.SelfEmployment.Businesses {
			if mine(b.Owner, person) && !b.Statutory {
				for _, r := range b.Receipts {
					c += r.Amount.Cents
				}
			}
		}
	case "sale":
		for _, s := range in.Sales {
			if plannedSale(s) {
				c += max(0, s.Proceeds.Cents-s.Basis.Cents+s.Adjustment.Cents)
			}
		}
	}
	return c
}

func mine(o calc.Owner, person string) bool {
	return o == owner(person) || (o == "" && person == model.PersonTaxpayer)
}

// plannedSale reports a sale that hasn't happened: a "what if" sale or one a
// card above adds.
func plannedSale(s calc.Sale) bool {
	return strings.HasPrefix(s.Proceeds.Src, "whatif:") || strings.HasPrefix(s.Proceeds.Src, "plan:")
}

// s13Default picks the first kind and person with income to move.
func s13Default(e *Env, in *calc.Input) (string, string) {
	for _, k := range s13KindList {
		if k == "sale" {
			if s13Movable(in, k, model.PersonTaxpayer) > 0 {
				return k, model.PersonTaxpayer
			}
			continue
		}
		for _, p := range e.Persons() {
			if s13Movable(in, k, p) > 0 {
				return k, p
			}
		}
	}
	return "bonus", model.PersonTaxpayer
}

func s13TooLate(e *Env) string {
	return TooLateWords(e, fmt.Sprintf("income paid in %d stays in %d", e.Year, e.Year))
}

func s13Nothing(e *Env, kind, person string) string {
	switch kind {
	case "bonus":
		return fmt.Sprintf("No wages are counted for %s in %d to move.", e.Name(person), e.Year)
	case "business":
		return fmt.Sprintf("No business income (Schedule C) is counted for %s in %d to move.", e.Name(person), e.Year)
	}
	return "No planned sale with a gain is in this plan: add one as a What if… above this card, or take gains with a card above."
}

func s13Offers(e *Env) []Offer {
	kind, person := s13Default(e, &e.Run.Input)
	o := Offer{Title: "Move income to next year", Params: s13Params{Kind: kind, Person: person}, Fit: "fits", Words: []string{"2027"}}
	switch {
	case e.YearEnded():
		o.Fit, o.Why = "tooLate", s13TooLate(e)
	case s13Movable(&e.Run.Input, kind, person) <= 0:
		o.Fit, o.Why = "doesntFit", s13Nothing(e, kind, person)
	}
	return []Offer{o}
}

func s13Apply(st *Stack, it *Item) error {
	e := st.Env
	var p s13Params
	if err := DecodeParams(it, &p); err != nil {
		return err
	}
	if err := AmountParam(it, "amount", p.Amount); err != nil {
		return err
	}
	dk, dp := s13Default(e, &st.In)
	kind := p.Kind
	switch kind {
	case "":
		kind = dk
	case "bonus", "business", "sale":
	default:
		return InvalidParam(it, "kind", "choose what moves: bonus, business or sale.")
	}
	def := ""
	if kind == dk {
		def = dp
	}
	person, err := PersonParam(st, it, p.Person, def)
	if err != nil {
		return err
	}
	if kind == "sale" {
		person = model.PersonTaxpayer
	}
	movable := s13Movable(&st.In, kind, person)
	tooLate := e.YearEnded()
	top := movable / 100
	if tooLate {
		top = 0
	}
	whose := e.Possessive(person)
	it.Main, it.Card.Person = "amount", person
	if kind == "sale" {
		it.Card.Person = ""
	}
	it.WithAmount = func(x int64) json.RawMessage {
		q := p
		q.Amount, q.Kind, q.Person = &x, kind, person
		return Encode(q)
	}
	it.Card.Title = s13Title(e, kind, person)
	it.Card.Description = fmt.Sprintf("Income paid in January counts in %d instead of %d: this year's tax falls and next year's rises, usually by about the same.", e.Year+1, e.Year)
	it.Short = "Income to " + fmt.Sprint(e.Year+1)
	it.Card.Deadline = e.Deadline(e.YearEnd(), "before it is paid")
	it.Max = top
	asked := int64(0)
	if p.Amount != nil {
		asked = *p.Amount
	} else if top > 0 {
		it.Card.Start = "Type the amount you could move. Slide to change."
	}
	amount := int64(0)
	if top > 0 {
		amount = Clamp(it, asked, top, "the income counted for this year")
	}
	it.Amount = amount
	cents := amount * 100
	if cents > 0 {
		var next func(*calc.Input)
		switch kind {
		case "bonus":
			next = s13Bonus(st, it, person, cents)
		case "business":
			next = s13Business(st, it, person, cents)
		case "sale":
			next = s13Sale(st, it, cents)
		}
		it.NextYear = next
		y0, y1 := e.Year, e.Year+1
		it.TwoYearWords = func(a, b, na, nb *calc.Result, t *engine.TwoYears) TwoYearPhrases {
			about := ""
			if t.Estimated || t.Assumes != "" {
				about = "about "
			}
			return TwoYearPhrases{Headline: fmt.Sprintf("%d tax %s; %d tax %s%s", y0, Signed(t.This), y1, about, Signed(t.Next))}
		}
	}

	ctl := engine.Control{ID: "amount", Kind: "amount", Label: fmt.Sprintf("Moved to %d", e.Year+1), Value: amount, Min: 0, Max: top}
	it.Card.Controls = []engine.Control{ctl, {ID: "kind", Kind: "choice", Label: "What moves", Text: kind, Options: []engine.Option{
		{Value: "bonus", Label: "A bonus"}, {Value: "business", Label: "Business invoices"}, {Value: "sale", Label: "A sale"}}}}
	if len(e.Persons()) > 1 && kind != "sale" {
		it.Card.Controls = append(it.Card.Controls, engine.Control{ID: "person", Kind: "choice", Label: "Whose", Text: person, Options: []engine.Option{
			{Value: model.PersonTaxpayer, Label: CapFirst(e.Name(model.PersonTaxpayer))}, {Value: model.PersonSpouse, Label: CapFirst(e.Name(model.PersonSpouse))}}})
	}
	it.Card.Room = s13Room(e, kind, person, movable)
	switch {
	case tooLate:
		it.Card.Fit = engine.Fit{State: "tooLate", Reason: s13TooLate(e)}
	case movable <= 0:
		it.Card.Fit = engine.Fit{State: "doesntFit", Reason: s13Nothing(e, kind, person)}
	default:
		it.Card.Fit = engine.Fit{State: "fits"}
	}
	it.Card.How = s13How(e, kind, whose, amount)
	howIfFits(it)
	it.Words = fmt.Sprintf("Move %s of %s to %d", Money(amount), strings.ToLower(s13KindWords(kind)), e.Year+1)

	d := &it.Card.Details
	switch kind {
	case "bonus":
		d.WhatHappens = fmt.Sprintf("The bonus is paid in January, so it is on the %d W-2 instead of the %d one: %d wages (line 1a) fall and %d's rise. The tax withheld from it moves with it.", e.Year+1, e.Year, e.Year, e.Year+1)
	case "business":
		d.WhatHappens = fmt.Sprintf("On the cash method, income counts when it is paid: invoices paid in January leave %d's Schedule C line 1 and count in %d, with their self-employment tax.", e.Year, e.Year+1)
	default:
		d.WhatHappens = fmt.Sprintf("A sale counts in the year of its trade date: selling in January moves the gain from %d's Schedule D to %d's.", e.Year, e.Year+1)
	}
	d.MoneyMoves = fmt.Sprintf("The money comes in January instead of December, so %d's cash is that much smaller. The tax falls at %d's filing and rises at %d's.", e.Year, e.Year, e.Year+1)
	watch := []string{"Income you could have had this year counts this year anyway: only income not yet earned or made available can move."}
	switch kind {
	case "bonus":
		watch = append(watch, "Your employer must agree to pay the bonus in January.")
	case "business":
		watch = append(watch, "Only for a business on the cash method; the clients pay in January.")
	default:
		watch = append(watch, "A sale held a year or less can become long term by waiting.")
	}
	watch = append(watch, fmt.Sprintf("It pays off when %d's rate is higher than %d's; %d's amounts are estimates. State tax isn't counted.", e.Year, e.Year+1, e.Year+1))
	d.Watch = strings.Join(watch, " ")
	d.WorthItWhen = fmt.Sprintf("You expect less income or a lower rate in %d, or this year's income crosses a line (a bracket, the 3.8%% tax, a credit that shrinks).", e.Year+1)
	d.Rules = []engine.RuleLink{
		{Text: "Income counts in the year it is actually or constructively received: income credited or made available to you counts then",
			Source: "Publication 538 (Rev. December 2022), Accounting Periods and Methods, Cash method: constructive receipt", URL: "https://www.irs.gov/pub/irs-pdf/p538.pdf", Checked: e.Checked},
	}
	if kind == "bonus" {
		d.Rules = append(d.Rules, engine.RuleLink{Text: "Employers may withhold federal income tax on a bonus at a flat 22%",
			Source: "Publication 15 (2026), (Circular E), Employer's Tax Guide, section 7, Supplemental Wages", URL: "https://www.irs.gov/pub/irs-pdf/p15.pdf", Checked: e.Checked})
	}
	return nil
}

func s13Title(e *Env, kind, person string) string {
	switch kind {
	case "bonus":
		return fmt.Sprintf("Move %s bonus to %d", e.Possessive(person), e.Year+1)
	case "business":
		return fmt.Sprintf("Move %s business income to %d", e.Possessive(person), e.Year+1)
	}
	return fmt.Sprintf("Move a sale to %d", e.Year+1)
}

func s13Room(e *Env, kind, person string, movable int64) string {
	switch kind {
	case "bonus":
		return fmt.Sprintf("Room: up to %s, the wages counted for %s in %d. Only pay not paid yet can move, such as a bonus your employer agrees to pay in January.",
			Money(Dollars(movable)), e.Name(person), e.Year)
	case "business":
		return fmt.Sprintf("Room: up to %s, the gross receipts counted for %s business in %d (Schedule C line 1). Only invoices not paid yet can move.",
			Money(Dollars(movable)), e.Possessive(person), e.Year)
	}
	return fmt.Sprintf("Room: up to %s, the gains of the sales this plan counts for %d (What if… and the cards above).", Money(Dollars(movable)), e.Year)
}

func s13How(e *Env, kind, whose string, amount int64) string {
	switch kind {
	case "bonus":
		return fmt.Sprintf("Ask the employer, before it is paid, to pay %s of %s bonus in January %d instead of December.", Money(amount), whose, e.Year+1)
	case "business":
		return fmt.Sprintf("Send the invoices for %s late enough that clients pay in January %d (cash method).", Money(amount), e.Year+1)
	}
	return fmt.Sprintf("Make the planned sale with %s of gain in January %d instead of December (the trade date counts).", Money(amount), e.Year+1)
}

// supplementalRate is the flat rate employers may withhold on a bonus: the
// third rate of the year's brackets (22% since 2018; Treas. Reg.
// 31.3402(g)-1, Publication 15 section 7).
func supplementalRate(e *Env) float64 {
	bs := e.Amounts.TD.Ordinary.Brackets.Value.For("single")
	if len(bs) >= 3 {
		return bs[2].Rate.Float()
	}
	return 0.22
}

// Payroll tax rates of the employee (IRC 3101(b) and 3102(f)): Medicare tax
// 1.45%, and 0.9% more withheld on an employer's wages over $200,000.
const (
	medicareRate      = 0.0145
	extraMedicareRate = 0.009
	extraMedicareFrom = 200_000_00 // cents of Medicare wages from one employer
)

func pct(cents int64, rate float64) int64 { return int64(float64(cents)*rate + 0.5) }

// extraMedicare is the 0.9% withheld on the part of Medicare wages from
// lo to hi (cents) above $200,000.
func extraMedicare(lo, hi int64) int64 {
	return pct(max(0, hi-max(lo, extraMedicareFrom)), extraMedicareRate)
}

// wageBase is the Social Security wage base of a year (cents; 0 unknown).
func wageBase(year int) int64 {
	if td, err := taxdata.For(year); err == nil {
		return td.Payroll.SSWageBase.Value.Dollars() * 100
	}
	return 0
}

// bonusMove is the part of a bonus moved out of one W-2.
type bonusMove struct {
	employer, ein string
	wages         int64 // cents of box 1 (and box 5) moved
	whatIf        bool  // a "what if" bonus: no withholding with it
	fed           int64 // federal tax withheld on it
}

// s13Bonus lowers the person's W-2s (a "what if" bonus first, then the W-2
// with the most wages) and returns next year's change, which pays the same
// bonus (with its withholding) by the same employer.
func s13Bonus(st *Stack, it *Item, person string, cents int64) func(*calc.Input) {
	e := st.Env
	src := it.Src()
	rate := supplementalRate(e)
	ssRate := e.Amounts.TD.Payroll.SSRate.Value.Float()
	base := wageBase(e.Year)
	var whatIfs, rest []int
	for i, w := range st.In.W2s {
		switch {
		case !mine(w.Owner, person):
		case strings.HasPrefix(w.Wages.Src, "whatif:"):
			whatIfs = append(whatIfs, i)
		default:
			rest = append(rest, i)
		}
	}
	sort.SliceStable(rest, func(a, b int) bool { return st.In.W2s[rest[a]].Wages.Cents > st.In.W2s[rest[b]].Wages.Cents })
	var ms []bonusMove
	left := cents
	for _, i := range append(whatIfs, rest...) {
		w := &st.In.W2s[i]
		t := min(left, w.Wages.Cents)
		if t <= 0 {
			continue
		}
		m := bonusMove{employer: w.Employer, ein: w.EIN, wages: t, whatIf: strings.HasPrefix(w.Wages.Src, "whatif:")}
		AddCents(&w.Wages, -t, it)
		m5 := min(t, w.MedicareWages.Cents)
		box5 := w.MedicareWages.Cents
		AddCents(&w.MedicareWages, -m5, it)
		if !m.whatIf {
			// Social Security wages fall only where they were under the wage base
			if base > 0 && w.SSWages.Cents < base {
				ss := min(t, w.SSWages.Cents)
				AddCents(&w.SSWages, -ss, it)
				AddCents(&w.SSTax, -min(w.SSTax.Cents, pct(ss, ssRate)), it)
			}
			m.fed = min(w.FedWithheld.Cents, pct(t, rate))
			AddCents(&w.FedWithheld, -m.fed, it)
			mt := pct(m5, medicareRate) + extraMedicare(box5-m5, box5)
			AddCents(&w.MedicareTax, -min(w.MedicareTax.Cents, mt), it)
		}
		left -= t
		ms = append(ms, m)
		if left <= 0 {
			break
		}
	}
	nextBase := wageBase(e.Year + 1)
	return func(next *calc.Input) {
		for _, m := range ms {
			idx := -1
			for i, w := range next.W2s {
				if !mine(w.Owner, person) || strings.HasPrefix(w.Wages.Src, "whatif:") {
					continue
				}
				if (m.ein != "" && normEIN(w.EIN) == normEIN(m.ein)) || (m.ein == "" && strings.EqualFold(strings.TrimSpace(w.Employer), strings.TrimSpace(m.employer))) {
					idx = i
					break
				}
			}
			if idx < 0 || m.whatIf {
				// a "what if" bonus, or an employer next year's papers
				// don't have: the bonus is a W-2 of its own
				w := calc.W2{Owner: owner(person), Employer: m.employer, EIN: m.ein}
				if m.whatIf {
					w.Employer, w.EIN = fmt.Sprintf("Bonus moved from %d", e.Year), ""
				}
				next.W2s = append(next.W2s, w)
				idx = len(next.W2s) - 1
			}
			w := &next.W2s[idx]
			box5 := w.MedicareWages.Cents
			w.Wages = calc.Amount{Cents: w.Wages.Cents + m.wages, Src: src}
			w.MedicareWages = calc.Amount{Cents: box5 + m.wages, Src: src}
			if m.whatIf {
				continue
			}
			ss := m.wages
			if nextBase > 0 {
				ss = max(0, min(nextBase, w.SSWages.Cents+m.wages)-w.SSWages.Cents)
			}
			w.SSWages = calc.Amount{Cents: w.SSWages.Cents + ss, Src: src}
			w.SSTax = calc.Amount{Cents: w.SSTax.Cents + pct(ss, ssRate), Src: src}
			w.MedicareTax = calc.Amount{Cents: w.MedicareTax.Cents + pct(m.wages, medicareRate) + extraMedicare(box5, box5+m.wages), Src: src}
			w.FedWithheld = calc.Amount{Cents: w.FedWithheld.Cents + m.fed, Src: src}
		}
	}
}

// s13Business lowers the business's gross receipts (income not on a form
// first) and returns next year's change.
func s13Business(st *Stack, it *Item, person string, cents int64) func(*calc.Input) {
	src := it.Src()
	left := cents
	var id, name string
	for bi := range st.In.SelfEmployment.Businesses {
		b := &st.In.SelfEmployment.Businesses[bi]
		if !mine(b.Owner, person) || b.Statutory || left <= 0 {
			continue
		}
		if id == "" && name == "" {
			id, name = b.ID, b.Name
		}
		for _, form := range []string{"", "1099-NEC", "1099-MISC", "1099-K"} {
			for ri := range b.Receipts {
				r := &b.Receipts[ri]
				if r.Form != form || left <= 0 {
					continue
				}
				t := min(left, r.Amount.Cents)
				AddCents(&r.Amount, -t, it)
				left -= t
			}
		}
	}
	return func(next *calc.Input) {
		for bi := range next.SelfEmployment.Businesses {
			b := &next.SelfEmployment.Businesses[bi]
			if mine(b.Owner, person) && !b.Statutory && (id == "" || b.ID == id || strings.EqualFold(b.Name, name)) {
				b.Receipts = append(b.Receipts, calc.Receipt{Payer: "Invoices moved from the year before", Amount: calc.Amount{Cents: cents, Src: src}})
				return
			}
		}
		next.SelfEmployment.Businesses = append(next.SelfEmployment.Businesses, calc.Business{ID: id, Owner: owner(person), Name: name, AccountingMethod: "cash",
			Receipts: []calc.Receipt{{Payer: "Invoices moved from the year before", Amount: calc.Amount{Cents: cents, Src: src}}}})
	}
}

// s13Sale takes the gain off the planned sales (in order) and returns next
// year's change: the same gains, short and long term apart.
func s13Sale(st *Stack, it *Item, cents int64) func(*calc.Input) {
	src := it.Src()
	left := cents
	var short, long int64
	for i := range st.In.Sales {
		s := &st.In.Sales[i]
		if !plannedSale(*s) || left <= 0 {
			continue
		}
		g := s.Proceeds.Cents - s.Basis.Cents + s.Adjustment.Cents
		if g <= 0 {
			continue
		}
		t := min(left, g)
		// the part sold later: proceeds and cost fall in proportion
		cut := mulDiv(s.Proceeds.Cents, t, g)
		AddCents(&s.Proceeds, -cut, it)
		AddCents(&s.Basis, -(cut - t), it)
		if s.LongTerm {
			long += t
		} else {
			short += t
		}
		left -= t
	}
	return func(next *calc.Input) {
		for _, x := range []struct {
			cents int64
			long  bool
		}{{short, false}, {long, true}} {
			if x.cents <= 0 {
				continue
			}
			box := "C"
			if x.long {
				box = "F"
			}
			next.Sales = append(next.Sales, calc.Sale{Owner: calc.Taxpayer, Description: "Sale moved from the year before", Acquired: "VARIOUS", Sold: "VARIOUS",
				Proceeds: calc.Amount{Cents: x.cents, Src: src}, LongTerm: x.long, Box: box})
		}
	}
}

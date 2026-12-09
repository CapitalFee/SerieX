package strategies

import (
	"encoding/json"
	"fmt"
	"strings"

	"seriextax/internal/calc"
	"seriextax/internal/engine"
	"seriextax/internal/model"
)

// S06 · Move IRA money to a Roth IRA (Roth conversion), per filer with a
// traditional IRA balance in Planning details (final-ux 6). Shown as a cost:
// it raises this year's tax and pays off, if at all, in later years, so the
// optimizer never picks it.
//
// Params (whole dollars):
//
//	{"person": "taxpayer", "amount": 20000}
//
// The keys:
//   - person: whose IRA; empty takes the first filer with a balance.
//   - amount: the money converted this year; missing starts at the room left
//     in the current tax bracket. At most the traditional IRA balance on Dec
//     31 of last year (Planning details), less what the cards above convert.
//
// The move adds a traditional IRA payout (code 7, or 2 under 59½) moved to a
// Roth IRA (Form 8606 Part II), so lines 4a and 4b rise by the taxable part:
// all of it, or less with after-tax money in the IRAs (the pro-rata rule).
type s06Params struct {
	Person string `json:"person,omitempty"`
	Amount *int64 `json:"amount,omitempty"`
}

func init() {
	Register(Def{
		Type:   "s06",
		Title:  "Move IRA money to a Roth IRA (Roth conversion)",
		Search: []string{"roth", "roth conversion", "convert", "ira", "conversion"},
		Offers: s06Offers,
		Apply:  s06Apply,
	})
}

func s06Offers(e *Env) []Offer {
	var out []Offer
	for _, p := range e.Persons() {
		o := Offer{Person: p, Title: fmt.Sprintf("Move %s IRA money to a Roth IRA", e.Possessive(p)), Params: s06Params{Person: p}, Fit: "fits"}
		bal, known := e.Balance(p, "traditionalIra")
		switch {
		case e.YearEnded():
			o.Fit, o.Why = "tooLate", TooLateWords(e, fmt.Sprintf("a conversion for %d had to be made by Dec 31", e.Year))
		case !known:
			o.Fit, o.Why = "doesntFit", fmt.Sprintf("Add the value of %s traditional IRAs on Dec 31, %d in Planning details to try this.", e.Possessive(p), e.Year-1)
		case bal <= 0:
			o.Fit, o.Why = "doesntFit", fmt.Sprintf("%s traditional IRAs held nothing on Dec 31, %d (Planning details).", CapFirst(e.Possessive(p)), e.Year-1)
		}
		out = append(out, o)
	}
	return out
}

func s06Apply(st *Stack, it *Item) error {
	e := st.Env
	var p s06Params
	if err := DecodeParams(it, &p); err != nil {
		return err
	}
	if err := AmountParam(it, "amount", p.Amount); err != nil {
		return err
	}
	def := ""
	for _, q := range e.Persons() {
		if b, ok := e.Balance(q, "traditionalIra"); ok && b > 0 {
			def = q
			break
		}
	}
	person, err := PersonParam(st, it, p.Person, def)
	if err != nil {
		return err
	}
	whose := e.Possessive(person)
	it.Main, it.Card.Person = "amount", person
	it.WithAmount = func(x int64) json.RawMessage { q := p; q.Amount = &x; return Encode(q) }
	it.Card.Title = fmt.Sprintf("Move %s IRA money to a Roth IRA (Roth conversion)", whose)
	it.Card.Description = fmt.Sprintf("Money moved from %s traditional IRA to a Roth IRA is taxed now, so later it can come out tax-free.", whose)
	it.Short = "Roth conversion"
	bal, known := e.Balance(person, "traditionalIra")
	end := e.YearEnd()
	it.Card.Deadline = e.Deadline(end, "a conversion counts in the year it is made")
	tooLate := e.YearEnded()
	top := max(0, Dollars(bal)-st.Used("conversion:"+person))
	if !known || tooLate {
		top = 0
	}
	it.Max = top
	// start at the room left in the current bracket on the start run
	room, rate := s06Room(e)
	start := min(top, max(room, 0))
	asked := start
	if p.Amount != nil {
		asked = *p.Amount
	} else if top > 0 && start > 0 {
		it.Card.Start = fmt.Sprintf("We started at the room left in the %s bracket. Slide to change.", RateWords(rate))
	}
	amount := int64(0)
	if top > 0 {
		amount = Clamp(it, asked, top, "the traditional IRA balance in Planning details")
	}
	it.Amount = amount
	st.Use("conversion:"+person, amount)
	ctl := engine.Control{ID: "amount", Kind: "amount", Label: fmt.Sprintf("Convert in %d", e.Year), Value: amount, Min: 0, Max: top}
	if top > 0 {
		it.Stops = append(it.Stops, engine.Stop{Amount: top, Label: "all of it", Kind: "all"})
	}
	it.Card.Controls = []engine.Control{ctl}
	// a stop sits on the first dollar of the new kind, so each quick pick is
	// the dollar before it: the most the old kind allows
	it.QuickFromStops = func(stops []engine.Stop) []engine.QuickPick {
		var out []engine.QuickPick
		for _, s := range stops {
			switch {
			case s.Kind == "threshold" && strings.Contains(s.Label, "3.8% tax on investment income starts") && s.Amount > 1:
				out = append(out, engine.QuickPick{Label: "Up to the 3.8% tax", Amount: s.Amount - 1})
			case s.Kind == "bracket" && len(out) < 3:
				below := RateWords(e.Calc().Summary.Bracket.Rate)
				if !hasPick(out, "Top of the") {
					out = append(out, engine.QuickPick{Label: "Top of the " + below + " bracket", Amount: max(0, s.Amount-1)})
				}
			case s.Kind == "threshold" && !hasPick(out, "Before ") && s.Amount > 1 && !strings.Contains(s.Label, "3.8%"):
				words := s.Label
				if i := strings.Index(words, ": "); i >= 0 {
					words = words[i+2:]
				}
				out = append(out, engine.QuickPick{Label: "Before " + words, Amount: s.Amount - 1})
			}
		}
		return out
	}
	if known {
		it.Card.Room = fmt.Sprintf("Room: %s traditional IRAs held %s on Dec 31, %d (Planning details)", whose, Money(Dollars(bal)), e.Year-1)
		if used := st.Used("conversion:"+person) - amount; used > 0 {
			it.Card.Room += fmt.Sprintf("; the cards above convert %s", Money(used))
		}
		it.Card.Room += "."
	}
	switch {
	case tooLate:
		it.Card.Fit = engine.Fit{State: "tooLate", Reason: TooLateWords(e, fmt.Sprintf("a conversion for %d had to be made by Dec 31", e.Year))}
	case !known:
		it.Card.Fit = engine.Fit{State: "doesntFit", Reason: fmt.Sprintf("Add the value of %s traditional IRAs on Dec 31, %d in Planning details to try this.", whose, e.Year-1)}
	case top <= 0:
		it.Card.Fit = engine.Fit{State: "doesntFit", Reason: fmt.Sprintf("%s traditional IRAs held nothing on Dec 31, %d (Planning details).", CapFirst(whose), e.Year-1)}
	default:
		it.Card.Fit = engine.Fit{State: "fits"}
	}
	it.Card.How = fmt.Sprintf("Ask the IRA's bank or brokerage to move %s from %s traditional IRA to a Roth IRA by Dec 31, %d. Pay the tax from savings.", Money(amount), whose, e.Year)
	it.Words = "Convert " + Money(amount)
	valueWords := ""
	if amount > 0 {
		code := "7"
		if e.AgeOn(person, end) < 59.5 {
			code = "2" // early, with the conversion exception
		}
		src := it.Src()
		st.In.Retirement = append(st.In.Retirement, calc.Retirement{Owner: owner(person), Payer: "Roth conversion (" + it.Card.Title + ")",
			Gross: calc.Amount{Cents: amount * 100, Src: src}, Taxable: calc.Amount{Cents: amount * 100, Src: src}, Codes: code, IRA: true})
		st.In.OtherTaxForms.Payouts = append(st.In.OtherTaxForms.Payouts, calc.PayoutFacts{Index: len(st.In.Retirement) - 1,
			ConvertedToRoth: calc.Amount{Cents: amount * 100, Src: src}})
		// with after-tax money in the IRAs the pro-rata rule needs their
		// value on Dec 31: the balance less this year's payouts and
		// conversions, when Details has none
		if hasBasis(st, person) {
			valueWords = st.IRAYearEndValue(it, person)
		}
	}
	d := &it.Card.Details
	d.WhatHappens = fmt.Sprintf("The money moved is a payout from the traditional IRA (Form 1040 lines 4a and 4b) and a conversion on Form 8606 Part II. It is taxed in %d at %s top rate; there is no income limit on conversions.", e.Year, whose)
	d.MoneyMoves = "Nothing comes out of paychecks. The extra tax shows at filing: a smaller refund or more to pay. An estimated payment by Jan 15 may avoid a penalty for paying too little during the year."
	var watch []string
	if age := e.Age(person); age >= 63 {
		watch = append(watch, fmt.Sprintf("Medicare premiums are set from income two years earlier, so a conversion in %d can raise %s premiums in %d.", e.Year, whose, e.Year+2))
	}
	if age := e.Age(person); age >= 65 && e.Year <= 2028 {
		watch = append(watch, "The extra deduction for people 65 or older shrinks as income rises (2025 to 2028).")
	}
	watch = append(watch, "Each conversion has its own 5-year wait before its money can come out without the 10% early tax (before 59½).",
		"Pay the tax from savings: paying it from the IRA adds tax, and before 59½ an extra 10%.")
	if valueWords != "" {
		watch = append(watch, valueWords)
	}
	d.Watch = strings.Join(watch, " ")
	d.WorthItWhen = "You expect a higher tax rate when the money comes out. This card shows only today's cost."
	d.Rules = []engine.RuleLink{
		{Text: "A conversion is taxed in the year it is made, with no income limit; after-tax money in any traditional IRA is spread over all of them (the pro-rata rule, Form 8606)",
			Source: "Publication 590-A (2025), Contributions to Individual Retirement Arrangements, Can You Move Retirement Plan Assets? (conversions)", URL: "https://www.irs.gov/pub/irs-prior/p590a--2025.pdf", Checked: e.Checked},
		{Text: "Medicare premium surcharges use the income tax return of two years earlier", Source: "Social Security Act section 1839(i)",
			URL: "https://www.ssa.gov/OP_Home/ssact/title18/1839.htm", Checked: e.Checked},
	}
	planned := asked
	it.Follow = func(fe *Env) engine.FollowItem { return s06Follow(fe, person, planned) }
	return nil
}

// s06Room is the room left in the bracket of the last ordinary dollar on the
// run the plan starts from, and that bracket's rate. For the plan follow-up
// (Env.AsPlanned) it is measured before the Roth conversions the papers show
// (Form 8606 line 18 of each filer): those are taken to be the plan's own, so
// a conversion that was made doesn't shrink what was planned.
func s06Room(e *Env) (int64, float64) {
	br := e.Calc().Summary.Bracket
	if !e.AsPlanned {
		return br.Room, br.Rate
	}
	var conv int64
	for _, p := range e.Persons() {
		if v, ok := LineOf(e.Calc(), "f8606", p, "18"); ok {
			conv += v
		}
	}
	if conv <= 0 {
		return br.Room, br.Rate
	}
	ord := max(0, br.OrdinaryIncome-conv)
	rows := e.Amounts.TD.Ordinary.Brackets.Value.For(e.Status)
	var rate float64
	var to int64
	for i, row := range rows {
		if ord > row.Over.Dollars() || i == 0 {
			rate, to = row.Rate.Float(), 0
			if i+1 < len(rows) {
				to = rows[i+1].Over.Dollars()
			}
		}
	}
	if to == 0 {
		return 0, rate
	}
	return max(0, to-ord), rate
}

func hasPick(qs []engine.QuickPick, prefix string) bool {
	for _, q := range qs {
		if strings.HasPrefix(q.Label, prefix) {
			return true
		}
	}
	return false
}

// s06Follow compares the planned conversion with the 1099-R payouts answered
// as moved to a Roth IRA.
func s06Follow(e *Env, person string, planned int64) engine.FollowItem {
	fi := engine.FollowItem{Title: "Roth conversion", Planned: planned}
	var moved int64
	for _, f := range e.Work().Facts.IRAs {
		if f.Person != person {
			continue
		}
		for _, d := range f.Distributions {
			moved += d.ConvertedToRoth.Cents
		}
	}
	fi.Actual = Dollars(moved)
	var mark string
	fi.State, mark = FollowState(planned, fi.Actual)
	fi.Words = fmt.Sprintf("Roth conversion: planned %s · the 1099-R payouts moved to a Roth IRA show %s · %s", Money(planned), Money(fi.Actual), mark)
	if fi.State == "notYet" && !e.YearEnded() {
		fi.State = "open"
		fi.Words = fmt.Sprintf("Roth conversion: planned %s by Dec 31, %d", Money(planned), e.Year)
	}
	return fi
}

// hasBasis reports after-tax money in a filer's traditional IRAs: last
// year's basis, or contributions this year (which may not all be deducted).
func hasBasis(st *Stack, person string) bool {
	mine := func(o calc.Owner) bool { return o == owner(person) || (o == "" && person == model.PersonTaxpayer) }
	for _, x := range st.In.OtherTaxForms.IRAs {
		if mine(x.Owner) && x.Basis.Cents > 0 {
			return true
		}
	}
	for _, x := range st.In.Adjustments.IRA {
		if mine(x.Owner) && x.Traditional.Cents > 0 {
			return true
		}
	}
	return false
}

package strategies

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
	"time"

	"seriextax/internal/calc"
	"seriextax/internal/engine"
	"seriextax/internal/model"
)

// S11 · Give from an IRA to charity at 70½ or older (a qualified charitable
// distribution), final-ux 6. One card per filer with a traditional IRA
// balance in Planning details.
//
// Params (whole dollars):
//
//	{"person": "taxpayer", "amount": 5000, "replaceCash": true}
//
// The keys:
//   - person: whose IRA; empty takes the first filer 70½ or older with a
//     balance.
//   - amount: the gift paid by the IRA straight to the charity; missing
//     starts at the cash gifts still to come this year (or the gifts planned
//     each year). At most the yearly limit ($111,000 in 2026) less the gifts
//     from the IRA already counted, and what the IRA holds: the balance on
//     Dec 31 of last year (Planning details) less this year's payouts that
//     can't hold the gift.
//   - replaceCash: the IRA's gift replaces the same amount of this year's
//     cash gifts still to come (the gifts you'd give anyway; the default);
//     false makes it a gift on top of them.
//
// The gift is part of the person's IRA payouts this year: it comes out of a
// payout already counted on line 4a (so line 4b falls) as far as one can
// hold it, and the rest is a payout of its own that is never taxed. It
// counts toward the required withdrawal. The owner must be 70½ on the gift
// date and the IRA pays the charity directly (not a donor-advised fund).
type s11Params struct {
	Person      string `json:"person,omitempty"`
	Amount      *int64 `json:"amount,omitempty"`
	ReplaceCash *bool  `json:"replaceCash,omitempty"`
}

func init() {
	Register(Def{
		Type:      "s11",
		Title:     "Give from an IRA to charity at 70½ or older",
		Search:    []string{"charity", "gifts", "giving", "ira", "qcd", "qualified charitable distribution", "required minimum distribution", "rmd", "70½", "70 1/2"},
		Optimizer: true,
		Offers:    s11Offers,
		Apply:     s11Apply,
	})
}

// halfDay is the day a filer turns 70½ (zero when the birth date is unknown).
func halfDay(e *Env, p string) time.Time {
	x := e.person(p)
	if x == nil {
		return time.Time{}
	}
	b := ParseDate(x.BirthDate)
	if b.IsZero() {
		return time.Time{}
	}
	return b.AddDate(70, 6, 0)
}

// s11Facts are one filer's room for a gift from an IRA.
type s11Facts struct {
	person    string
	half      time.Time // the day the person turns 70½
	old       bool      // 70½ by Dec 31
	balance   int64     // cents, Dec 31 of last year
	known     bool
	limit     Limit
	already   int64 // cents: gifts from the IRA already counted this year
	holdable  int64 // cents: payouts this year that a gift can come out of
	payouts   int64 // cents: every IRA payout of the person this year
	room      int64 // dollars
	rmd       calc.RMD
	rmdOK     bool
	toCome    int64 // cents of cash gifts still to come this year
	planned   int64 // dollars of gifts planned each year
	birthKnow bool
}

// ownIRA reports whether a payout is the person's traditional IRA payout
// from the documents (not a Roth IRA, not a plan move).
func ownIRA(r calc.Retirement, p string) bool {
	if !r.IRA || !(r.Owner == owner(p) || (r.Owner == "" && p == model.PersonTaxpayer)) {
		return false
	}
	return !strings.ContainsAny(strings.ToUpper(r.Codes), "JQT")
}

// convertedAt is the part of payout i moved to a Roth IRA (cents).
func convertedAt(in *calc.Input, i int) int64 {
	var c int64
	for _, x := range in.OtherTaxForms.Payouts {
		if x.Index == i {
			c += x.ConvertedToRoth.Cents
		}
	}
	return c
}

func s11Of(st *Stack, p string) s11Facts {
	e := st.Env
	f := s11Facts{person: p, half: halfDay(e, p), limit: e.Amounts.QCD}
	f.birthKnow = !f.half.IsZero()
	f.old = f.birthKnow && !f.half.After(e.YearEnd())
	f.balance, f.known = e.Balance(p, "traditionalIra")
	for i, r := range st.In.Retirement {
		if !ownIRA(r, p) {
			continue
		}
		f.payouts += r.Gross.Cents
		f.already += r.QCD.Cents
		if strings.HasPrefix(r.Gross.Src, "plan:") {
			continue
		}
		f.holdable += max(0, r.Gross.Cents-r.RolledOver.Cents-r.QCD.Cents-convertedAt(&st.In, i))
	}
	free := max(0, f.balance-f.payouts)
	f.room = max(0, min(f.limit.Dollars*100-f.already, f.holdable+free)) / 100
	if x := e.person(p); x != nil {
		f.rmd, f.rmdOK, _ = calc.RequiredDistribution(e.Year, x.BirthDate, f.balance)
	}
	f.toCome = giftsToCome(st)
	f.planned = plannedGifts(e)
	return f
}

func s11TooLate(e *Env) string {
	return TooLateWords(e, fmt.Sprintf("a gift from an IRA for %d had to be made by Dec 31", e.Year))
}

// s11Why says why a filer's card doesn't fit ("fits" and "" when it does).
func s11Why(e *Env, f s11Facts) (string, string) {
	who := CapFirst(e.Name(f.person))
	whose := e.Possessive(f.person)
	switch {
	case e.YearEnded():
		return "tooLate", s11TooLate(e)
	case !f.birthKnow:
		return "doesntFit", fmt.Sprintf("Add %s date of birth in People: a gift from an IRA needs age 70½.", whose)
	case !f.old:
		return "doesntFit", fmt.Sprintf("Needs age 70½: %s %s %d (70½ on %s).", who, isAre(e, f.person), e.Age(f.person), DateWords(f.half))
	case !f.known:
		return "doesntFit", fmt.Sprintf("Add the value of %s traditional IRAs on Dec 31, %d in Planning details to try this.", whose, e.Year-1)
	case f.room <= 0 && f.already >= f.limit.Dollars*100:
		return "doesntFit", fmt.Sprintf("%s IRA already gives %s to charity this year, the %d limit.", CapFirst(whose), Money(Dollars(f.already)), e.Year)
	case f.room <= 0:
		return "doesntFit", fmt.Sprintf("%s traditional IRAs held nothing to give on Dec 31, %d (Planning details).", CapFirst(whose), e.Year-1)
	}
	return "fits", ""
}

func isAre(e *Env, p string) string {
	if e.Name(p) == "you" {
		return "are"
	}
	return "is"
}

func s11Offers(e *Env) []Offer {
	var out []Offer
	st := NewStack(e)
	for _, p := range e.Persons() {
		f := s11Of(st, p)
		o := Offer{Person: p, Title: fmt.Sprintf("Give from %s IRA to charity", e.Possessive(p)), Params: s11Params{Person: p}}
		o.Fit, o.Why = s11Why(e, f)
		out = append(out, o)
	}
	return out
}

func s11Apply(st *Stack, it *Item) error {
	e := st.Env
	var p s11Params
	if err := DecodeParams(it, &p); err != nil {
		return err
	}
	if err := AmountParam(it, "amount", p.Amount); err != nil {
		return err
	}
	def := ""
	for _, q := range e.Persons() {
		if f := s11Of(st, q); f.old && f.known && f.balance > 0 {
			def = q
			break
		}
	}
	person, err := PersonParam(st, it, p.Person, def)
	if err != nil {
		return err
	}
	replace := p.ReplaceCash == nil || *p.ReplaceCash
	f := s11Of(st, person)
	whose := e.Possessive(person)
	state, why := s11Why(e, f)
	top := f.room
	if state != "fits" {
		top = 0
	}
	it.Main, it.Card.Person = "amount", person
	it.WithAmount = func(x int64) json.RawMessage { q := p; q.Amount = &x; return Encode(q) }
	it.Card.Title = fmt.Sprintf("Give from %s IRA to charity", whose)
	it.Card.Description = fmt.Sprintf("%s IRA pays a charity directly (a qualified charitable distribution). The gift is never counted as income, even when you don't itemize, and it counts toward the required withdrawal.", CapFirst(whose))
	it.Short = "Gift from " + whose + " IRA"
	end := e.YearEnd()
	what := "the IRA must pay the charity by then"
	if f.old && f.half.After(e.Today) {
		what = fmt.Sprintf("from %s, when %s %s 70½", ShortDate(f.half), e.Name(person), turnsWord(e, person))
	}
	it.Card.Deadline = e.Deadline(end, what)
	it.Max = top
	defAmount := min(f.room, max(Dollars(f.toCome), f.planned))
	if !replace {
		defAmount = min(f.room, f.planned)
	}
	start := min(top, defAmount)
	asked := start
	if p.Amount != nil {
		asked = *p.Amount
	} else if start > 0 {
		if replace && f.toCome >= 100 {
			it.Card.Start = fmt.Sprintf("We started at the cash gifts still to come in %d. Slide to change.", e.Year)
		} else {
			it.Card.Start = "We started at the gifts you plan each year. Slide to change."
		}
	}
	amount := int64(0)
	if top > 0 {
		amount = Clamp(it, asked, top, fmt.Sprintf("the yearly limit and %s IRA", whose))
	}
	it.Amount = amount
	cents := amount * 100
	replaced := int64(0)
	if cents > 0 {
		src := it.Src()
		left := cents
		for i := range st.In.Retirement {
			r := &st.In.Retirement[i]
			if left <= 0 || !ownIRA(*r, person) || strings.HasPrefix(r.Gross.Src, "plan:") {
				continue
			}
			t := min(left, max(0, r.Gross.Cents-r.RolledOver.Cents-r.QCD.Cents-convertedAt(&st.In, i)))
			if t <= 0 {
				continue
			}
			r.QCD = calc.Amount{Cents: r.QCD.Cents + t, Src: src}
			left -= t
		}
		if left > 0 {
			st.In.Retirement = append(st.In.Retirement, calc.Retirement{Owner: owner(person), Payer: "Gift to charity from " + whose + " IRA",
				Gross: calc.Amount{Cents: left, Src: src}, Taxable: calc.Amount{Cents: left, Src: src}, QCD: calc.Amount{Cents: left, Src: src}, Codes: "7", IRA: true})
		}
		if replace {
			ch := &st.In.Itemized.Charity
			replaced = min(cents, f.toCome, ch.Cash50.Cents)
			if replaced > 0 {
				AddCents(&ch.Cash50, -replaced, it)
				if ch.NotForLine12f.Cents > ch.Cash50.Cents {
					ch.NotForLine12f = calc.Amount{Cents: ch.Cash50.Cents, Src: src}
				}
			}
		}
	}

	ctl := engine.Control{ID: "amount", Kind: "amount", Label: fmt.Sprintf("Gift from %s IRA in %d", whose, e.Year), Value: amount, Min: 0, Max: top}
	if top > 0 {
		if r := Dollars(f.toCome); replace && r > 0 && r < top {
			it.Stops = append(it.Stops, engine.Stop{Amount: r, Label: Num(r) + ": the cash gifts still to come", Kind: "room"})
		}
		h, r := Dollars(f.holdable), int64(0)
		if f.rmdOK {
			r = Dollars(f.rmd.Required)
		}
		switch {
		case h > 0 && h == r && h < top:
			it.Stops = append(it.Stops, engine.Stop{Amount: h, Label: Num(h) + ": the required withdrawal, all of this year's payouts", Kind: "room"})
		default:
			if h > 0 && h < top {
				it.Stops = append(it.Stops, engine.Stop{Amount: h, Label: Num(h) + ": all of this year's payouts", Kind: "room"})
			}
			if r > 0 && r < top {
				it.Stops = append(it.Stops, engine.Stop{Amount: r, Label: Num(r) + ": the required withdrawal", Kind: "room"})
			}
		}
		it.Stops = append(it.Stops, engine.Stop{Amount: top, Label: "the most it can give", Kind: "all"})
	}
	it.Card.Controls = []engine.Control{ctl,
		{ID: "replaceCash", Kind: "toggle", Label: "In place of cash gifts still to come", Value: boolValue(replace), Max: 1}}
	room := fmt.Sprintf("Room: up to %s a year", f.limit.Words())
	if f.known {
		room += fmt.Sprintf("; %s traditional IRAs held %s on Dec 31, %d (Planning details)", whose, Money(Dollars(f.balance)), e.Year-1)
	}
	if f.already > 0 {
		room += fmt.Sprintf("; gifts from the IRA already counted: %s", Money(Dollars(f.already)))
	}
	room += "."
	if f.holdable > 0 {
		room += fmt.Sprintf(" This year's payouts from the IRA (%s) can carry the gift, so line 4b falls.", Money(Dollars(f.holdable)))
	} else if f.known {
		room += fmt.Sprintf(" %s takes no payout from the IRA in %d in this return, so the gift doesn't lower line 4b; it is a payout of its own that is never taxed.", CapFirst(e.Name(person)), e.Year)
	}
	it.Card.Room = room
	it.Card.Fit = engine.Fit{State: state, Reason: why}
	how := fmt.Sprintf("Ask the IRA's bank or brokerage to send %s straight to the charity by Dec 31, %d (a qualified charitable distribution, not to a donor-advised fund).",
		Money(amount), e.Year)
	if replaced > 0 {
		how += fmt.Sprintf(" It takes the place of %s of the cash gifts you planned.", Money(Dollars(replaced)))
	}
	if f.rmdOK && f.rmd.Required > 0 {
		how += fmt.Sprintf(" It counts toward %s required withdrawal for %d: %s.", whose, e.Year, Money(Dollars(f.rmd.Required)))
	}
	it.Card.How = how
	howIfFits(it)
	it.Words = fmt.Sprintf("Give %s from %s IRA to charity", Money(amount), whose)

	d := &it.Card.Details
	d.WhatHappens = fmt.Sprintf("The IRA's payout to the charity is shown on line 4a, with \"QCD\" next to line 4b, and isn't taxed. When it replaces part of a payout you would take anyway (the required withdrawal), line 4b falls by the gift. It isn't deducted as a gift: it is never income instead, up to %s a year.",
		f.limit.Words())
	d.MoneyMoves = "The IRA pays the charity, so no cash is needed. When the gift replaces cash gifts you'd give anyway, the household spends the same; the tax saved shows at filing."
	var watch []string
	if f.birthKnow && !f.half.Before(Day(e.Year, time.January, 1)) {
		watch = append(watch, fmt.Sprintf("%s must be 70½ on the day the IRA pays: from %s.", CapFirst(e.Name(person)), DateWords(f.half)))
	}
	watch = append(watch, "The IRA must pay the charity directly: a check to you, a gift to a donor-advised fund or a private foundation doesn't count.",
		"Deductible IRA contributions made at 70½ or older reduce how much counts (Publication 590-B).",
		"Keep the charity's written acknowledgment; the 1099-R shows the whole payout, and the return says which part was a gift.")
	d.Watch = strings.Join(watch, " ")
	d.WorthItWhen = "You give to charity anyway; the gift never counts as your income, even if you don't itemize."
	d.Rules = []engine.RuleLink{
		titled(f.limit).Rule(fmt.Sprintf("An IRA owner 70½ or older may give up to %s a year straight from the IRA to a charity; it isn't taxed and counts toward the required withdrawal", f.limit.Words()), e.Checked),
		{Text: "The gift must be paid by the IRA directly to a qualified charity, not a donor-advised fund or supporting organization",
			Source: "Internal Revenue Code section 408(d)(8); Publication 590-B (2025), Qualified charitable distributions", URL: "https://www.irs.gov/pub/irs-prior/p590b--2025.pdf", Checked: e.Checked},
	}
	planned := plannedAmount(p.Amount, defAmount, f.room)
	it.Follow = func(fe *Env) engine.FollowItem { return s11Follow(fe, person, planned) }
	return nil
}

func turnsWord(e *Env, p string) string {
	if e.Name(p) == "you" {
		return "turn"
	}
	return "turns"
}

// s11Follow compares the planned gift with the gifts from the IRA the
// person's 1099-R answers show.
func s11Follow(e *Env, person string, planned int64) engine.FollowItem {
	var got int64
	for _, r := range e.Run.Input.Retirement {
		if ownIRA(r, person) && strings.HasPrefix(r.QCD.Src, "doc:") {
			got += r.QCD.Cents
		}
	}
	fi := engine.FollowItem{Title: "Gift from an IRA", Planned: planned, Actual: Dollars(got)}
	var mark string
	fi.State, mark = FollowState(planned, fi.Actual)
	fi.Words = fmt.Sprintf("Gift from %s IRA: planned %s · the 1099-R answers show %s · %s", e.Possessive(person), Money(planned), Money(fi.Actual), mark)
	if fi.State != "done" && !e.YearEnded() {
		fi.State = "open"
		fi.Words = fmt.Sprintf("Gift from %s IRA: %s straight to the charity by Dec 31, %d", e.Possessive(person), Money(planned), e.Year)
	}
	return fi
}

var reNotice = regexp.MustCompile(`/n-(\d\d)-(\d+)\.pdf$`)

// titled gives a limit from the calculator's amount lists a document title
// when it has only a place ("p. 5; IRC 408(d)(8)(G)"): "IRS Notice 2025-67,
// p. 5; IRC 408(d)(8)(G)".
func titled(l Limit) Limit {
	if l.Title != "" {
		return l
	}
	if m := reNotice.FindStringSubmatch(l.URL); m != nil {
		l.Title = fmt.Sprintf("IRS Notice 20%s-%s", m[1], m[2])
	} else if strings.Contains(l.URL, "uscode") || strings.Contains(l.URL, "govinfo") {
		l.Title = "Internal Revenue Code"
	}
	return l
}

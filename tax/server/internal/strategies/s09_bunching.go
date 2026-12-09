package strategies

import (
	"encoding/json"
	"fmt"

	"seriextax/internal/calc"
	"seriextax/internal/engine"
)

// S09 · Give two years of gifts in one year (bunching), final-ux 6. One card
// for the household: next year's planned gifts (Planning details, "Gifts to
// charity you plan anyway each year") given before Dec 31 as well, so this
// year has two years of gifts and next year none.
//
// Params (whole dollars):
//
//	{"amount": 1700, "donorAdvised": false}
//
// The keys:
//   - amount: next year's gifts given this year; missing starts at all of
//     them. At most the gifts planned each year, less what the cards above
//     move.
//   - donorAdvised: the gifts go through a donor-advised fund, which counts
//     only when itemizing (not on line 12f). Its control is a "toggle": the
//     params key holds true or false, and the control's value is 1 when on.
//
// The move adds the cash gifts to this year's Schedule A (line 11) and, when
// not given through a donor-advised fund, to the cash that counts for line
// 12f when the standard deduction wins; next year loses the same gifts.
// Each year picks its own deduction (itemizing after the 0.5% floor, or the
// standard deduction plus line 12f), so the card shows both years
// (Card.TwoYears): "Saves $66 now (your cash gift deduction rises from
// $1,700 to the $2,000 limit); costs about $374 in 2027 (no gifts left to
// deduct). Not worth it over two years: costs $308 more."
type s09Params struct {
	Amount       *int64 `json:"amount,omitempty"`
	DonorAdvised bool   `json:"donorAdvised,omitempty"`
}

func init() {
	Register(Def{
		Type:      "s09",
		Title:     "Give two years of gifts in one year (bunching)",
		Search:    []string{"charity", "gifts", "giving", "bunching", "donor-advised fund", "daf", "itemize", "donation", "12f"},
		Optimizer: true,
		Offers:    s09Offers,
		Apply:     s09Apply,
	})
}

func s09Title(e *Env) string { return fmt.Sprintf("Give %d's gifts in %d", e.Year+1, e.Year) }

func s09TooLate(e *Env) string {
	return TooLateWords(e, fmt.Sprintf("a gift for %d had to be made by Dec 31", e.Year))
}

func s09Offers(e *Env) []Offer {
	o := Offer{Title: s09Title(e), Params: s09Params{}, Fit: "fits", Words: []string{"two years"}}
	switch {
	case e.YearEnded():
		o.Fit, o.Why = "tooLate", s09TooLate(e)
	case plannedGifts(e) <= 0:
		o.Fit, o.Why = "doesntFit", "Add the gifts to charity you plan each year in Planning details to try this."
	}
	return []Offer{o}
}

func s09Apply(st *Stack, it *Item) error {
	e := st.Env
	var p s09Params
	if err := DecodeParams(it, &p); err != nil {
		return err
	}
	if err := AmountParam(it, "amount", p.Amount); err != nil {
		return err
	}
	planned := plannedGifts(e)
	left := max(0, planned-st.Used("gifts:next"))
	tooLate := e.YearEnded()
	top := left
	if tooLate {
		top = 0
	}
	it.Main = "amount"
	it.WithAmount = func(x int64) json.RawMessage { q := p; q.Amount = &x; return Encode(q) }
	it.Card.Title = s09Title(e)
	it.Card.Description = fmt.Sprintf("Next year's gifts to charity are given before Dec 31 too, so %d has two years of gifts and %d none. It can help when itemizing is close to the standard deduction.",
		e.Year, e.Year+1)
	it.Short = "Gifts early"
	it.Card.Deadline = giftDeadline(e, "a gift counts when it is made")
	it.Max = top
	asked := top
	if p.Amount != nil {
		asked = *p.Amount
	} else if top > 0 {
		it.Card.Start = fmt.Sprintf("We started at all of %d's planned gifts. Slide to change.", e.Year+1)
	}
	amount := int64(0)
	if top > 0 {
		amount = Clamp(it, asked, top, "the gifts you plan each year in Planning details")
	}
	it.Amount = amount
	st.Use("gifts:next", amount)

	lim := line12fLimit(e)
	cashBefore := line12fCash(&st.In)
	if amount > 0 {
		ch := &st.In.Itemized.Charity
		AddCents(&ch.Cash50, amount*100, it)
		if p.DonorAdvised {
			AddCents(&ch.NotForLine12f, amount*100, it)
		}
		it.Cash = []engine.CashNeed{CashNeed(amount, e.YearEnd())}
		src := it.Src()
		cents := amount * 100
		it.NextYear = func(next *calc.Input) {
			c := &next.Itemized.Charity
			take := min(cents, c.Cash50.Cents)
			c.Cash50 = calc.Amount{Cents: c.Cash50.Cents - take, Src: src}
			if rest := cents - take; rest > 0 {
				t30 := min(rest, c.Cash30.Cents)
				c.Cash30 = calc.Amount{Cents: c.Cash30.Cents - t30, Src: src}
			}
			if c.NotForLine12f.Cents > c.Cash50.Cents {
				c.NotForLine12f = calc.Amount{Cents: c.Cash50.Cents, Src: src}
			}
		}
		cashAfter := line12fCash(&st.In)
		it.TwoYearWords = func(a, b, na, nb *calc.Result, t *engine.TwoYears) TwoYearPhrases {
			return s09Phrases(e, a, b, na, nb, cashBefore, cashAfter, p.DonorAdvised)
		}
	}

	ctl := engine.Control{ID: "amount", Kind: "amount", Label: fmt.Sprintf("Gifts moved from %d", e.Year+1), Value: amount, Min: 0, Max: top}
	if top > 0 {
		it.Stops = append(it.Stops, engine.Stop{Amount: top, Label: fmt.Sprintf("all of %d's gifts", e.Year+1), Kind: "all"})
		if lim > 0 && cashBefore/100 < lim && !p.DonorAdvised {
			if x := lim - cashBefore/100; x > 0 && x < top {
				it.Stops = append(it.Stops, engine.Stop{Amount: x, Label: fmt.Sprintf("%s: cash gifts reach the %s limit of line 12f", Num(x), Money(lim)), Kind: "room"})
			}
		}
	}
	it.Card.Controls = []engine.Control{ctl,
		{ID: "donorAdvised", Kind: "toggle", Label: "Through a donor-advised fund", Value: boolValue(p.DonorAdvised), Max: 1}}
	room := fmt.Sprintf("Room: %s of gifts you plan each year (Planning details) can move from %d into %d.", Money(planned), e.Year+1, e.Year)
	if used := st.Used("gifts:next") - amount; used > 0 {
		room += fmt.Sprintf(" The cards above move %s.", Money(used))
	}
	if lim > 0 {
		room += fmt.Sprintf(" Without itemizing, cash gifts count up to %s (line 12f)", Money(lim))
		if p.DonorAdvised {
			room += "; gifts to a donor-advised fund don't."
		} else {
			room += "."
		}
	}
	it.Card.Room = room
	switch {
	case tooLate:
		it.Card.Fit = engine.Fit{State: "tooLate", Reason: s09TooLate(e)}
	case planned <= 0:
		it.Card.Fit = engine.Fit{State: "doesntFit", Reason: "Add the gifts to charity you plan each year in Planning details to try this."}
	case left <= 0:
		it.Card.Fit = engine.Fit{State: "doesntFit", Reason: fmt.Sprintf("The cards above already move all of %d's planned gifts.", e.Year+1)}
	default:
		it.Card.Fit = engine.Fit{State: "fits"}
	}
	how := fmt.Sprintf("Give %s more to charity by Dec 31, %d: the gifts you would give in %d. Keep the receipts; a gift of $250 or more needs the charity's written acknowledgment.",
		Money(amount), e.Year, e.Year+1)
	if p.DonorAdvised {
		how = fmt.Sprintf("Put %s into a donor-advised fund by Dec 31, %d; the fund can pay the charities in %d. Keep the fund's receipt.", Money(amount), e.Year, e.Year+1)
	}
	it.Card.How = how
	howIfFits(it)
	it.Words = fmt.Sprintf("Give %s of %d's gifts in %d", Money(amount), e.Year+1, e.Year)
	if p.DonorAdvised {
		it.Words += " (donor-advised fund)"
	}

	d := &it.Card.Details
	d.WhatHappens = fmt.Sprintf("%d gets two years of gifts and %d none. Each year picks the larger of itemizing (gifts count after a floor of 0.5%% of income) or the standard deduction plus up to %s of cash gifts (line 12f, where gifts to a donor-advised fund don't count).",
		e.Year, e.Year+1, Money(lim))
	if lim == 0 {
		d.WhatHappens = fmt.Sprintf("%d gets two years of gifts and %d none. Gifts count only in a year you itemize.", e.Year, e.Year+1)
	}
	d.MoneyMoves = fmt.Sprintf("The gifts are paid by Dec 31, %d instead of during %d. Each year's tax change shows at its own filing.", e.Year, e.Year+1)
	d.Watch = "Gifts must go to qualified charities, with a bank record or receipt; a single gift of $250 or more needs the charity's written acknowledgment. A donor-advised fund counts only in a year you itemize. State tax isn't counted."
	d.WorthItWhen = "Itemizing is close to the standard deduction: two years of gifts in one year let you itemize that year and take the standard deduction the next."
	d.Rules = charityRules(e)
	planned2 := plannedAmount(p.Amount, left, left)
	it.Follow = func(fe *Env) engine.FollowItem { return s09Follow(fe, planned2) }
	return nil
}

func boolValue(b bool) int64 {
	if b {
		return 1
	}
	return 0
}

// s09Phrases says why each year's tax moves: this year's deduction (line
// 12f or itemizing) and next year's, with "Itemizing would still lose:
// $32,044 against $34,200." when this year still takes the standard
// deduction.
func s09Phrases(e *Env, a, b, na, nb *calc.Result, cashBefore, cashAfter int64, daf bool) TwoYearPhrases {
	var ph TwoYearPhrases
	switch {
	case itemizes(b) && !itemizes(a):
		ph.This = deductionWords(e, b, cashAfter)
	case itemizes(b):
		ph.This = fmt.Sprintf("itemized deductions rise from %s to %s", Money(a.Summary.ItemizedDeductions), Money(b.Summary.ItemizedDeductions))
	case daf:
		ph.This = "gifts to a donor-advised fund count only when you itemize"
	case line12f(b) != line12f(a):
		ph.This = fmt.Sprintf("your cash gift deduction rises from %s to %s", Money(line12f(a)), Money(line12f(b)))
		if lim := line12fLimit(e); line12f(b) == lim {
			ph.This = fmt.Sprintf("your cash gift deduction rises from %s to the %s limit", Money(line12f(a)), Money(lim))
		}
	case line12f(b) > 0:
		ph.This = fmt.Sprintf("your cash gifts already reach the %s limit", Money(line12f(b)))
	}
	switch {
	case itemizes(na) && !itemizes(nb):
		ph.Next = "the standard deduction wins without the gifts"
	case itemizes(na):
		ph.Next = fmt.Sprintf("itemized deductions fall from %s to %s", Money(na.Summary.ItemizedDeductions), Money(nb.Summary.ItemizedDeductions))
	case line12f(na) > 0 && line12f(nb) == 0:
		ph.Next = "no gifts left to deduct"
	case line12f(nb) != line12f(na):
		ph.Next = fmt.Sprintf("your cash gift deduction falls from %s to %s", Money(line12f(na)), Money(line12f(nb)))
	}
	if !itemizes(b) && b != nil {
		ph.Note = fmt.Sprintf("Itemizing would still lose: %s against %s.", Money(b.Summary.ItemizedDeductions), Money(b.Summary.Deduction))
	}
	return ph
}

// s09Follow compares the plan with this year's cash gifts in Details: the
// gifts planned for the year plus the ones moved from next year.
func s09Follow(e *Env, moved int64) engine.FollowItem {
	planned := plannedGifts(e)
	gifts := Dollars(cashGiftsInDetails(e))
	fi := engine.FollowItem{Title: "Gifts given early", Planned: moved, Actual: max(0, gifts-planned)}
	var mark string
	fi.State, mark = FollowState(moved, fi.Actual)
	fi.Words = fmt.Sprintf("Gifts given early: planned %s more · Details show %s of cash gifts for %d · %s", Money(moved), Money(gifts), e.Year, mark)
	if fi.State != "done" && !e.YearEnded() {
		fi.State = "open"
		fi.Words = fmt.Sprintf("Gifts given early: give %s of %d's gifts by Dec 31, %d", Money(moved), e.Year+1, e.Year)
	}
	return fi
}

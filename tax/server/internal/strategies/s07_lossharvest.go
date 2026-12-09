package strategies

import (
	"encoding/json"
	"fmt"
	"strings"

	"seriextax/internal/engine"
)

// S07 · Sell investments that lost value (tax-loss harvesting), final-ux 6.
// One card for the household: the investments of Planning details worth less
// than they cost, short term and long term apart.
//
// Params (whole dollars):
//
//	{"amount": 11922, "order": "shortFirst"}
//
// The keys:
//   - amount: the losses to take this year; missing starts where this year's
//     saving ends (the losses cancel the year's gains and $3,000 of other
//     income, $1,500 married filing separately), or at all the losses when
//     there are fewer. At most the losses in Planning details less what the
//     cards above take.
//   - order: which losses go first, "shortFirst" (the default: short-term
//     losses also cancel short-term gains, which are taxed like wages) or
//     "longFirst".
//
// The move adds the sales to Schedule D (lines 1a and 8a, as sales reported
// with their cost; Form 8949 when they are not), so line 7a falls: losses
// first cancel the year's gains, then lower other income up to the yearly
// limit; the rest carries to next year. Stops: "cancels your gains", "+
// $3,000 of other income" and "all you have (the rest carries to 2027)",
// placed exactly from Schedule D line 16 of the stack so far. The trade must
// be made by Dec 31 (the trade date counts); the 30-day rule (finding L01) is
// said on the card.
type s07Params struct {
	Amount *int64 `json:"amount,omitempty"`
	Order  string `json:"order,omitempty"`
}

func init() {
	Register(Def{
		Type:      "s07",
		Title:     "Sell investments that lost value",
		Search:    []string{"loss", "losses", "tax-loss harvesting", "harvest", "sell", "investments", "stocks", "funds", "capital loss", "schedule d", "wash sale"},
		Optimizer: true,
		Notice:    "Tax effect only. This isn't advice about which investments to buy or sell.",
		Offers:    s07Offers,
		Apply:     s07Apply,
	})
}

// s07Facts are the losses a card can take and where they stop saving.
type s07Facts struct {
	listed      int   // investments in Planning details
	short, long int64 // cents of losses left (short and long term)
	top         int64 // dollars: all of them
	net         int64 // Schedule D line 16 before the move (dollars)
	limit       Limit // the yearly limit for other income
	gains       int64 // gains the losses can cancel (dollars)
	room        int64 // the part of the yearly limit not used yet (dollars)
	useful      int64 // where this year's saving ends: gains + room (dollars)
}

func s07Of(st *Stack) s07Facts {
	e := st.Env
	f := s07Facts{limit: lossLimit(e)}
	for _, h := range holdingsOf(e) {
		f.listed++
		if _, g := h.left(st); g < 0 {
			if h.Long {
				f.long -= g
			} else {
				f.short -= g
			}
		}
	}
	f.top = (f.short + f.long) / 100
	f.net = netCapitalGain(st)
	f.gains = max(0, f.net)
	f.room = max(0, f.limit.Dollars-max(0, -f.net))
	f.useful = f.gains + f.room
	return f
}

func s07TooLate(e *Env) string {
	return TooLateWords(e, fmt.Sprintf("a sale for %d had to be made by Dec 31", e.Year))
}

func s07Offers(e *Env) []Offer {
	f := s07Of(NewStack(e))
	o := Offer{Title: "Sell investments that lost value", Params: s07Params{}, Fit: "fits"}
	switch {
	case e.YearEnded():
		o.Fit, o.Why = "tooLate", s07TooLate(e)
	case f.listed == 0:
		o.Fit, o.Why = "doesntFit", "Add the investments that lost value in Planning details (each with its value today and what you paid) to try this."
	case f.top <= 0:
		o.Fit, o.Why = "doesntFit", "None of the investments in Planning details is worth less than what you paid."
	case f.useful <= 0:
		o.Why = s07AtLimit(e, f)
	}
	return []Offer{o}
}

func s07AtLimit(e *Env, f s07Facts) string {
	return fmt.Sprintf("Your return already deducts %s of capital losses from other income, the most a year allows: more losses would only carry to %d.",
		f.limit.Words(), e.Year+1)
}

func s07Apply(st *Stack, it *Item) error {
	e := st.Env
	var p s07Params
	if err := DecodeParams(it, &p); err != nil {
		return err
	}
	if err := AmountParam(it, "amount", p.Amount); err != nil {
		return err
	}
	order := p.Order
	switch order {
	case "":
		order = "shortFirst"
	case "shortFirst", "longFirst":
	default:
		return InvalidParam(it, "order", "choose which losses go first: shortFirst or longFirst.")
	}
	f := s07Of(st)
	it.Main = "amount"
	it.WithAmount = func(x int64) json.RawMessage { q := p; q.Amount = &x; return Encode(q) }
	it.Card.Title = "Sell investments that lost value"
	it.Card.Description = fmt.Sprintf("Selling investments worth less than you paid counts the loss: losses cancel gains, then lower other income by up to %s a year; the rest carries to later years.",
		f.limit.Words())
	it.Short = "Losses"
	it.Card.Deadline = e.Deadline(e.YearEnd(), "the trade date counts")
	tooLate := e.YearEnded()
	top := f.top
	if tooLate {
		top = 0
	}
	it.Max = top
	start := min(top, f.useful)
	asked := start
	if p.Amount != nil {
		asked = *p.Amount
	} else if start > 0 {
		if start < top {
			it.Card.Start = fmt.Sprintf("We started where the losses stop lowering %d tax: they cancel your gains and %s of other income. Slide to change.", e.Year, Money(f.room))
		} else {
			it.Card.Start = "We started at all the losses in Planning details. Slide to change."
		}
	}
	amount := int64(0)
	if top > 0 {
		amount = Clamp(it, asked, top, "the losses in Planning details")
	}
	it.Amount = amount

	// the losses in order: short term first unless asked otherwise
	var hs []holding
	for _, long := range map[string][]bool{"shortFirst": {false, true}, "longFirst": {true, false}}[order] {
		for _, h := range holdingsOf(e) {
			if h.Long == long {
				hs = append(hs, h)
			}
		}
	}
	parts := take(st, hs, amount*100, true)
	sell(st, it, parts)

	// controls and stops
	ctl := engine.Control{ID: "amount", Kind: "amount", Label: fmt.Sprintf("Losses to take in %d", e.Year), Value: amount, Min: 0, Max: top}
	if top > 0 {
		if f.gains > 0 && f.gains < top {
			it.Stops = append(it.Stops, engine.Stop{Amount: f.gains, Label: Num(f.gains) + ": cancels your gains", Kind: "cancelsGains"})
		}
		if f.room > 0 && f.useful < top {
			label := "+ " + f.limit.Words() + " of other income"
			if f.room < f.limit.Dollars {
				label = fmt.Sprintf("+ %s of other income (the rest of the %s limit)", Money(f.room), f.limit.Words())
			}
			it.Stops = append(it.Stops, engine.Stop{Amount: f.useful, Label: Num(f.useful) + ": " + label, Kind: "otherIncome"})
		}
		all := "all you have"
		if top > f.useful {
			all = fmt.Sprintf("all you have (the rest carries to %d)", e.Year+1)
		}
		it.Stops = append(it.Stops, engine.Stop{Amount: top, Label: all, Kind: "all"})
		ctl.QuickPicks = append(ctl.QuickPicks, engine.QuickPick{Label: fmt.Sprintf("All that lowers %d tax", e.Year), Amount: min(top, f.useful)}, engine.QuickPick{Label: "All you have", Amount: top})
	}
	it.Card.Controls = []engine.Control{ctl}
	if f.short > 0 && f.long > 0 {
		it.Card.Controls = append(it.Card.Controls, engine.Control{ID: "order", Kind: "choice", Label: "Which losses first", Text: order, Options: []engine.Option{
			{Value: "shortFirst", Label: "Short term first", Words: "Short-term losses also cancel short-term gains, which are taxed like wages."},
			{Value: "longFirst", Label: "Long term first"}}})
	}

	// room, fit and how
	room := fmt.Sprintf("Room: %s of losses in Planning details: %s short term and %s long term.", Money(f.top), Money(f.short/100), Money(f.long/100))
	switch {
	case f.net > 0:
		room += fmt.Sprintf(" Your gains this year: %s; then up to %s of other income a year.", Money(f.net), f.limit.Words())
	case f.net < 0:
		room += fmt.Sprintf(" Your return already has a net loss of %s; up to %s of other income a year.", Money(-f.net), f.limit.Words())
	default:
		room += fmt.Sprintf(" Up to %s of other income a year.", f.limit.Words())
	}
	it.Card.Room = room
	switch {
	case tooLate:
		it.Card.Fit = engine.Fit{State: "tooLate", Reason: s07TooLate(e)}
	case f.listed == 0:
		it.Card.Fit = engine.Fit{State: "doesntFit", Reason: "Add the investments that lost value in Planning details (each with its value today and what you paid) to try this."}
	case f.top <= 0 && f.listed > 0 && hasLoss(e):
		it.Card.Fit = engine.Fit{State: "doesntFit", Reason: "The cards above already take all the losses in Planning details."}
	case f.top <= 0:
		it.Card.Fit = engine.Fit{State: "doesntFit", Reason: "None of the investments in Planning details is worth less than what you paid."}
	case f.useful <= 0:
		it.Card.Fit = engine.Fit{State: "fits", Reason: s07AtLimit(e, f)}
	default:
		it.Card.Fit = engine.Fit{State: "fits"}
	}
	carry := max(0, amount-f.useful)
	how := fmt.Sprintf("Sell investments with %s of losses by Dec 31, %d (the trade date counts), and check for purchases of substantially identical shares within 30 days before or after the sale, including automatic reinvestments.",
		Money(amount), e.Year)
	if len(parts) > 0 {
		how += " This plan counts " + partsWords(parts, "loss") + "."
	}
	if carry > 0 {
		how += fmt.Sprintf(" %s of the losses carries to %d.", Money(carry), e.Year+1)
	}
	it.Card.How = how
	howIfFits(it)
	it.Words = "Sell investments with " + Money(amount) + " of losses"

	d := &it.Card.Details
	d.WhatHappens = fmt.Sprintf("The sales go on Schedule D (Form 8949 when the cost isn't reported to the IRS), so line 7a falls: losses first cancel the year's gains, then lower other income by up to %s; the rest carries to %d and later years, short term and long term apart.",
		f.limit.Words(), e.Year+1)
	d.MoneyMoves = "Nothing comes out of paychecks and no cash is needed: the sale pays you what the investments are worth. The tax saved shows at filing."
	watch := []string{"The 30-day rule: purchases of substantially identical securities within 30 days before or after the sale can disallow the loss on matched shares. Check your spouse’s and retirement accounts and automatic dividend reinvestments. With taxable replacement shares the deferred loss generally increases their basis. A replacement in your own IRA or Roth IRA gives no basis adjustment."}
	for _, pt := range parts {
		if accts := heldElsewhere(e, pt.h); len(accts) > 0 {
			watch = append(watch, fmt.Sprintf("%s is also held in %s: a buy there within 30 days cancels the loss, and in an IRA the loss is lost for good.", pt.h.name(), JoinWords(accts)))
		}
	}
	watch = append(watch, "State tax isn't counted.")
	d.Watch = strings.Join(watch, " ")
	d.WorthItWhen = "You would sell anyway, or can hold something different for 31 days; this year's saving stops once the losses cancel your gains and the yearly limit, and the rest waits for later years."
	d.Rules = []engine.RuleLink{
		f.limit.Rule(fmt.Sprintf("Net capital losses lower other income by up to %s a year (%s married filing separately); the rest carries forward with no time limit",
			Money(e.Amounts.TD.CapitalGains.LossLimit.Value.Other.Dollars()), Money(e.Amounts.TD.CapitalGains.LossLimit.Value.MFS.Dollars())), e.Checked),
		{Text: "The 30-day rule: a loss is cancelled when the same or a nearly identical investment is bought within 30 days before or after the sale, also in an IRA or by your spouse",
			Source: "Internal Revenue Code section 1091(a); Publication 550 (2025), Wash Sales; Revenue Ruling 2008-5", URL: "https://www.irs.gov/pub/irs-prior/p550--2025.pdf", Checked: e.Checked},
		{Text: "Losses that carry over keep their kind, short term or long term", Source: "Internal Revenue Code section 1212(b); 2025 Instructions for Schedule D, Capital Loss Carryover Worksheet",
			URL: "https://www.irs.gov/pub/irs-prior/i1040sd--2025.pdf", Checked: e.Checked},
	}
	planned := plannedAmount(p.Amount, min(f.top, max(0, f.useful)), f.top)
	it.Follow = func(fe *Env) engine.FollowItem { return s07Follow(fe, planned) }
	return nil
}

// hasLoss reports whether Planning details lists an investment at a loss.
func hasLoss(e *Env) bool {
	for _, h := range holdingsOf(e) {
		if h.gain() < 0 {
			return true
		}
	}
	return false
}

// s07Follow compares the planned losses with the losses of the year's sales
// on the documents: "Losses: planned $11,922 · the 1099-B shows $9,300 ·
// partly done".
func s07Follow(e *Env, planned int64) engine.FollowItem {
	losses, _ := realized(e)
	fi := engine.FollowItem{Title: "Losses", Planned: planned, Actual: Dollars(losses)}
	var mark string
	fi.State, mark = FollowState(planned, fi.Actual)
	fi.Words = fmt.Sprintf("Losses: planned %s · %s shows %s · %s", Money(planned), salesPaper(e), Money(fi.Actual), mark)
	if fi.State != "done" && !e.YearEnded() {
		fi.State = "open"
		fi.Words = fmt.Sprintf("Losses: sell investments with %s of losses by Dec 31, %d", Money(planned), e.Year)
	}
	return fi
}

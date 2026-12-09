package strategies

import (
	"encoding/json"
	"fmt"
	"math"
	"sort"
	"strings"

	"seriextax/internal/calc"
	"seriextax/internal/engine"
)

// S10 · Give stock instead of cash, final-ux 6. One card for the household:
// cash gifts still to come this year are given as investments of Planning
// details held more than a year that gained, so the gift counts at its value
// when itemizing and nobody pays tax on its gain.
//
// Params (whole dollars):
//
//	{"amount": 3000, "holding": "sp500"}
//
// The keys:
//   - amount: the value of the stock given instead of cash; missing starts
//     at all the cash gifts still to come this year. At most those gifts
//     (gifts in Details dated after today, the plan's "what if" gifts and
//     the gifts the cards above add) and the value of the investments that
//     can be given.
//   - holding: the id of the investment in Planning details to give; empty
//     takes the investments that gained most for each dollar first.
//
// The move takes the amount off this year's cash gifts and adds it as a gift
// of stock held more than a year (Schedule A line 12, deducted at its value
// up to 30% of income, with a Form 8283 row). Line 12f counts only cash, so
// when the standard deduction wins the card shows the cost ("Giving stock
// instead of cash would cost about $374."). The gain on the stock given (the
// gain avoided) is never taxed; the cash kept can buy the same investment
// back at today's price.
type s10Params struct {
	Amount  *int64 `json:"amount,omitempty"`
	Holding string `json:"holding,omitempty"`
}

func init() {
	Register(Def{
		Type:      "s10",
		Title:     "Give stock instead of cash",
		Search:    []string{"charity", "gifts", "giving", "stock", "shares", "appreciated", "donation", "8283", "investments"},
		Optimizer: true,
		Notice:    "Tax effect only. This isn't advice about which investments to buy or sell.",
		Offers:    s10Offers,
		Apply:     s10Apply,
	})
}

// stockHoldings are the investments that can be given at their value: held
// more than a year, with a gain, the ones that gained most for each dollar
// first (or only the one asked).
func stockHoldings(e *Env, id string) []holding {
	var out []holding
	for _, h := range holdingsOf(e) {
		if h.Long && h.gain() > 0 && h.Value > 0 && (id == "" || h.ID == id) {
			out = append(out, h)
		}
	}
	sort.SliceStable(out, func(a, b int) bool {
		ra := float64(out[a].gain()) / float64(out[a].Value)
		rb := float64(out[b].gain()) / float64(out[b].Value)
		return ra > rb
	})
	return out
}

// giveValue takes up to want cents of value from the investments, each up to
// what the cards above left of it, and records the value used.
func giveValue(st *Stack, hs []holding, want int64) []part {
	var out []part
	for _, h := range hs {
		if want <= 0 {
			break
		}
		value, gain := h.left(st)
		if value <= 0 {
			continue
		}
		p := part{h: h, before: gain, value: min(want, value)}
		p.all = p.value == value
		p.gain = mulDiv(gain, p.value, value)
		want -= p.value
		st.Use(h.key(), p.value)
		out = append(out, p)
	}
	return out
}

// s10NotItemizing is the doesn't-fit reason of a return that takes the
// standard deduction, with the cost of losing line 12f at the return's own
// marginal rate.
func s10NotItemizing(e *Env) string {
	return s10NotItemizingResult(e, e.Calc())
}

func s10NotItemizingResult(e *Env, c *calc.Result) string {
	f := line12f(c)
	if line12fLimit(e) == 0 || f == 0 {
		return "You don't itemize, so a gift of stock isn't deducted; the deduction for people who don't itemize counts only cash."
	}
	cost := int64(math.Round(c.Summary.MarginalRate * float64(f)))
	return fmt.Sprintf("You don't itemize, and the deduction for people who don't itemize counts only cash. Giving stock instead of cash would cost about %s.", Money(cost))
}

func s10TooLate(e *Env) string {
	return TooLateWords(e, fmt.Sprintf("a gift for %d had to be made by Dec 31", e.Year))
}

func s10Offers(e *Env) []Offer {
	o := Offer{Title: "Give stock instead of cash", Params: s10Params{}, Fit: "fits"}
	st := NewStack(e)
	switch {
	case e.YearEnded():
		o.Fit, o.Why = "tooLate", s10TooLate(e)
	case len(stockHoldings(e, "")) == 0:
		o.Fit, o.Why = "doesntFit", "Add the investments that gained in Planning details (each held more than a year, with its value today and what you paid) to try this."
	case !itemizes(e.Calc()):
		o.Fit, o.Why = "doesntFit", s10NotItemizing(e)
	case giftsToCome(st) < 100:
		o.Fit, o.Why = "doesntFit", s10NoGifts(e)
	}
	return []Offer{o}
}

func s10NoGifts(e *Env) string {
	return fmt.Sprintf("No cash gifts are left to give in %d: the gifts in Details are already given. Add a gift you still plan in Details, or give next year's gifts early with the card above this one.", e.Year)
}

func s10Apply(st *Stack, it *Item) error {
	e := st.Env
	before, err := e.Run.Compute(st.In)
	if err != nil {
		return err
	}
	var p s10Params
	if err := DecodeParams(it, &p); err != nil {
		return err
	}
	if err := AmountParam(it, "amount", p.Amount); err != nil {
		return err
	}
	if p.Holding != "" {
		found := false
		for _, h := range holdingsOf(e) {
			found = found || h.ID == p.Holding
		}
		if !found {
			return InvalidParam(it, "holding", "%q isn't an investment in Planning details.", p.Holding)
		}
		if len(stockHoldings(e, p.Holding)) == 0 {
			return InvalidParam(it, "holding", "that investment can't be given at its value: it must be held more than a year and worth more than it cost.")
		}
	}
	hs := stockHoldings(e, p.Holding)
	var value, gain int64
	for _, h := range hs {
		v, g := h.left(st)
		value, gain = value+v, gain+g
	}
	toCome := giftsToCome(st)
	tooLate := e.YearEnded()
	top := min(toCome, value) / 100
	if tooLate {
		top = 0
	}
	it.Main = "amount"
	it.WithAmount = func(x int64) json.RawMessage { q := p; q.Amount = &x; return Encode(q) }
	it.Card.Title = "Give stock instead of cash"
	it.Card.Description = "Investments held more than a year that gained, given to a charity instead of cash, are deducted at their value when you itemize, and nobody pays tax on their gain. The cash you keep can buy them back at today's price."
	it.Short = "Stock gift"
	it.Card.Deadline = giftDeadline(e, "the gift counts when the shares leave your account")
	it.Max = top
	asked := top
	if p.Amount != nil {
		asked = *p.Amount
	} else if top > 0 {
		it.Card.Start = fmt.Sprintf("We started at all the cash gifts still to come in %d. Slide to change.", e.Year)
	}
	amount := int64(0)
	if top > 0 {
		amount = Clamp(it, asked, top, "the cash gifts still to come and the investments in Planning details")
	}
	it.Amount = amount
	parts := giveValue(st, hs, amount*100)
	var avoided, cost int64
	for _, pt := range parts {
		avoided += pt.gain
		cost += pt.value - pt.gain
	}
	if amount > 0 {
		src := it.Src()
		ch := &st.In.Itemized.Charity
		cents := amount * 100
		t50 := min(cents, ch.Cash50.Cents)
		AddCents(&ch.Cash50, -t50, it)
		if rest := cents - t50; rest > 0 {
			AddCents(&ch.Cash30, -min(rest, ch.Cash30.Cents), it)
		}
		if ch.NotForLine12f.Cents > ch.Cash50.Cents {
			ch.NotForLine12f = calc.Amount{Cents: ch.Cash50.Cents, Src: src}
		}
		AddCents(&ch.CapGain50, cents, it)
		for _, pt := range parts {
			st.In.PaymentForms.NoncashGifts = append(st.In.PaymentForms.NoncashGifts, calc.NoncashGift{Owner: calc.Taxpayer, Donee: "The charity of the plan's gift",
				Description: pt.h.name(), Date: e.YearEnd().Format("2006-01-02"), Acquired: "various", HowAcquired: "purchase",
				Cost: calc.Amount{Cents: pt.value - pt.gain, Src: src}, Value: calc.Amount{Cents: pt.value, Src: src}, Method: "Market price on the day given", PubliclyTraded: true})
		}
	}

	ctl := engine.Control{ID: "amount", Kind: "amount", Label: "Stock given instead of cash", Value: amount, Min: 0, Max: top}
	if top > 0 {
		label := "all the cash gifts still to come"
		if value/100 < toCome/100 {
			label = "all the stock that can be given"
		}
		it.Stops = append(it.Stops, engine.Stop{Amount: top, Label: label, Kind: "all"})
	}
	it.Card.Controls = []engine.Control{ctl}
	if len(stockHoldings(e, "")) > 1 || p.Holding != "" {
		opts := []engine.Option{{Value: "", Label: "The ones that gained most first"}}
		for _, h := range stockHoldings(e, "") {
			opts = append(opts, engine.Option{Value: h.ID, Label: h.name(), Words: fmt.Sprintf("%s held, %s of gain", Money(Dollars(int64(h.Value))), Money(Dollars(h.gain())))})
		}
		it.Card.Controls = append(it.Card.Controls, engine.Control{ID: "holding", Kind: "choice", Label: "Which investment", Text: p.Holding, Options: opts})
	}
	room := fmt.Sprintf("Room: %s of cash gifts still to come in %d; %s of investments held more than a year that gained (Planning details).",
		Money(Dollars(toCome)), e.Year, Money(Dollars(value)))
	if amount > 0 {
		room += fmt.Sprintf(" The stock given cost %s, so %s of gain is never taxed.", Money(Dollars(cost)), Money(Dollars(avoided)))
	}
	it.Card.Room = room
	switch {
	case tooLate:
		it.Card.Fit = engine.Fit{State: "tooLate", Reason: s10TooLate(e)}
	case len(hs) == 0 || value <= 0:
		it.Card.Fit = engine.Fit{State: "doesntFit", Reason: "Add the investments that gained in Planning details (each held more than a year, with its value today and what you paid) to try this."}
	case toCome < 100:
		it.Card.Fit = engine.Fit{State: "doesntFit", Reason: s10NoGifts(e)}
	case !itemizes(before):
		it.Card.Fit = engine.Fit{State: "fits", Reason: s10NotItemizingResult(e, before)}
	default:
		it.Card.Fit = engine.Fit{State: "fits"}
	}
	how := fmt.Sprintf("Ask the brokerage to move %s of shares straight to the charity by Dec 31, %d (allow a few days), instead of giving that much cash. Get the charity's written acknowledgment.",
		Money(amount), e.Year)
	if len(parts) > 0 {
		how += " This plan counts " + partsWords(parts, "gain") + "."
	}
	it.Card.How = how
	howIfFits(it)
	it.Words = fmt.Sprintf("Give %s of stock instead of cash", Money(amount))

	d := &it.Card.Details
	d.WhatHappens = "The cash gift becomes a gift of stock held more than a year: when you itemize it is deducted at its value (Schedule A line 12, with Form 8283), up to 30% of income, and the gain on it is never taxed. Line 12f, for people who don't itemize, counts only cash."
	d.MoneyMoves = fmt.Sprintf("No cash is needed: the shares replace the cash, and the %s you keep can buy the same investment back at today's price, so a later sale has less gain.", Money(amount))
	watch := []string{"Only stock held more than a year counts at its value; stock held a year or less counts at what it cost. Stock worth less than it cost is better sold first: the loss counts, then give the cash.",
		"Gifts of property over $500 need Form 8283; publicly traded stock needs no appraisal."}
	if !itemizes(before) {
		watch = append(watch, s10NotItemizingResult(e, before))
	}
	watch = append(watch, "State tax isn't counted.")
	d.Watch = strings.Join(watch, " ")
	d.WorthItWhen = "You itemize and give anyway: the more the stock has gained, the more gain you avoid."
	d.Rules = append([]engine.RuleLink{
		{Text: "Stock held more than a year, given to a public charity, is deducted at its value up to 30% of income; its gain isn't taxed",
			Source: "Publication 526 (2025), Charitable Contributions, Capital Gain Property", URL: "https://www.irs.gov/pub/irs-prior/p526--2025.pdf", Checked: e.Checked},
		{Text: "Gifts of property over $500 need Form 8283", Source: "Instructions for Form 8283 (Rev. December 2025)", URL: "https://www.irs.gov/pub/irs-pdf/i8283.pdf", Checked: e.Checked},
	}, charityRules(e)...)
	planned := plannedAmount(p.Amount, min(toCome, value)/100, max(min(toCome, value)/100, value/100))
	it.Follow = func(fe *Env) engine.FollowItem { return s10Follow(fe, planned) }
	return nil
}

// s10Follow compares the planned stock gift with the gifts of stock in
// Details.
func s10Follow(e *Env, planned int64) engine.FollowItem {
	fi := engine.FollowItem{Title: "Stock instead of cash", Planned: planned, Actual: Dollars(stockGiftsInDetails(e))}
	if planned <= 0 {
		// the plan started at the gifts still to come, which ended with the year
		fi.State, fi.Words = "notYet", "Stock instead of cash: Details show no stock given"
		if fi.Actual > 0 {
			fi.State, fi.Words = "done", fmt.Sprintf("Stock instead of cash: Details show %s of stock given · done ✓", Money(fi.Actual))
		}
		return fi
	}
	var mark string
	fi.State, mark = FollowState(planned, fi.Actual)
	fi.Words = fmt.Sprintf("Stock instead of cash: planned %s · Details show %s of stock given · %s", Money(planned), Money(fi.Actual), mark)
	if fi.State != "done" && !e.YearEnded() {
		fi.State = "open"
		fi.Words = fmt.Sprintf("Stock instead of cash: give %s of stock by Dec 31, %d", Money(planned), e.Year)
	}
	return fi
}

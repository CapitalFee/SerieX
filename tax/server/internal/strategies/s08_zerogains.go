package strategies

import (
	"encoding/json"
	"fmt"
	"strings"

	"seriextax/internal/calc"
	"seriextax/internal/engine"
)

// S08 · Take gains while they're taxed at 0%, final-ux 6. One card for the
// household: long-term gains on the investments of Planning details, sold
// (and bought back, if wanted) while taxable income stays under the top of
// the 0% rate for gains ($98,900 on a joint return in 2026).
//
// Params (whole dollars):
//
//	{"amount": 20000}
//
// The key:
//   - amount: the long-term gains to take this year; missing starts at all
//     the room under the 0% limit (or all the gains when there are fewer).
//     At most the room under the limit on your return and the long-term
//     gains in Planning details less what the cards above use.
//
// The move adds the sales to Schedule D (line 8a, sales reported with their
// cost), so line 7a rises; the gain is taxed at 0% while it fits under the
// limit, and the new cost is the price paid when buying back. Income-based
// amounts (the 3.8% tax, credits and deductions that shrink with income,
// Social Security becoming taxable) are figured by the calculator, so the
// card shows what they cost; the calculator also finds where the 0% rate
// ends ("past the 0% limit for gains").
type s08Params struct {
	Amount *int64 `json:"amount,omitempty"`
}

func init() {
	Register(Def{
		Type:      "s08",
		Title:     "Take gains while they're taxed at 0%",
		Search:    []string{"gains", "0%", "zero", "capital gains", "gain harvesting", "sell", "investments", "stocks", "funds", "basis"},
		Optimizer: true,
		Notice:    "Tax effect only. This isn't advice about which investments to buy or sell.",
		Offers:    s08Offers,
		Apply:     s08Apply,
	})
}

// s08Facts are the gains a card can take and the room under the 0% limit.
type s08Facts struct {
	listed int   // investments in Planning details
	gains  int64 // cents of long-term gains left
	limit  Limit // the top of the 0% rate for the filing status (taxable income)
	ti     int64 // taxable income of the run the plan starts from
	room   int64 // dollars of gains that fit under the limit
}

func s08Of(st *Stack, before *calc.Result) s08Facts {
	e := st.Env
	cg := e.Amounts.TD.CapitalGains.ZeroRateMax
	f := s08Facts{limit: fromMeta(cg.Meta, cg.Value.For(e.Status).Dollars()), ti: before.Summary.TaxableIncome}
	for _, h := range holdingsOf(e) {
		f.listed++
		if _, g := h.left(st); g > 0 && h.Long {
			f.gains += g
		}
	}
	f.room = max(0, f.limit.Dollars-f.ti)
	return f
}

func s08TooLate(e *Env) string {
	return TooLateWords(e, fmt.Sprintf("a sale for %d had to be made by Dec 31", e.Year))
}

// s08Why says why the card doesn't fit ("" when it fits).
func s08Why(e *Env, f s08Facts, above bool) (state, why string) {
	switch {
	case e.YearEnded():
		return "tooLate", s08TooLate(e)
	case f.room <= 0:
		return "doesntFit", fmt.Sprintf("Your taxable income (%s) is above where the 0%% rate ends (%s).", Money(f.ti), f.limit.Words())
	case f.listed == 0:
		return "doesntFit", "Add the investments that gained in Planning details (each with its value today and what you paid) to try this."
	case f.gains < 100 && above:
		return "doesntFit", "The cards above already take all the long-term gains in Planning details."
	case f.gains < 100:
		return "doesntFit", "None of the investments in Planning details has a long-term gain (held more than a year); short-term gains are taxed like wages."
	}
	return "fits", ""
}

func s08Offers(e *Env) []Offer {
	f := s08Of(NewStack(e), e.Calc())
	o := Offer{Title: "Take gains while they're taxed at 0%", Params: s08Params{}}
	o.Fit, o.Why = s08Why(e, f, false)
	return []Offer{o}
}

// longGains reports a long-term gain in Planning details.
func longGains(e *Env) bool {
	for _, h := range holdingsOf(e) {
		if h.Long && h.gain() > 0 {
			return true
		}
	}
	return false
}

func s08Apply(st *Stack, it *Item) error {
	e := st.Env
	var p s08Params
	if err := DecodeParams(it, &p); err != nil {
		return err
	}
	if err := AmountParam(it, "amount", p.Amount); err != nil {
		return err
	}
	before, err := e.Run.Compute(st.In)
	if err != nil {
		return err
	}
	f := s08Of(st, before)
	it.Main = "amount"
	it.WithAmount = func(x int64) json.RawMessage { q := p; q.Amount = &x; return Encode(q) }
	it.Card.Title = "Take gains while they're taxed at 0%"
	it.Card.Description = "Selling investments that gained, and buying them back if you want to keep them, counts the gain while it is taxed at 0%: the new cost is today's price, so a later sale has less gain to tax."
	it.Short = "Gains at 0%"
	it.Card.Deadline = e.Deadline(e.YearEnd(), "the trade date counts")
	state, why := s08Why(e, f, longGains(e))
	gains := f.gains / 100
	top := min(gains, f.room)
	if state != "fits" {
		top = 0
	}
	it.Max = top
	asked := top
	if p.Amount != nil {
		asked = *p.Amount
	} else if top > 0 {
		if top == f.room {
			it.Card.Start = "We started at all the room under the 0% limit. Slide to change."
		} else {
			it.Card.Start = "We started at all the long-term gains in Planning details. Slide to change."
		}
	}
	amount := int64(0)
	if top > 0 {
		amount = Clamp(it, asked, top, "the room under the 0% limit and the gains in Planning details")
	}
	it.Amount = amount
	var hs []holding
	for _, h := range holdingsOf(e) {
		if h.Long {
			hs = append(hs, h)
		}
	}
	parts := take(st, hs, amount*100, false)
	sell(st, it, parts)

	ctl := engine.Control{ID: "amount", Kind: "amount", Label: fmt.Sprintf("Long-term gains to take in %d", e.Year), Value: amount, Min: 0, Max: top}
	if top > 0 {
		label := "all the room at 0%"
		if top < f.room {
			label = "all your long-term gains"
		}
		it.Stops = append(it.Stops, engine.Stop{Amount: top, Label: label, Kind: "zeroGains"})
		ctl.QuickPicks = append(ctl.QuickPicks, engine.QuickPick{Label: CapFirst(label), Amount: top})
	}
	it.Card.Controls = []engine.Control{ctl}
	it.Card.Room = fmt.Sprintf("Room: %s limit for the 0%% rate − %s taxable income = %s of gains at 0%%. Long-term gains in Planning details: %s.",
		f.limit.Words(), Money(f.ti), Money(f.room), Money(gains))
	it.Card.Fit = engine.Fit{State: state, Reason: why}
	if state == "fits" && amount > 0 {
		it.Card.Fit.Reason = fmt.Sprintf("Takes %s of gains at 0%%: a later sale has that much less gain to tax.", Money(amount))
	}
	how := fmt.Sprintf("Sell investments with %s of long-term gains by Dec 31, %d (the trade date counts) and buy them back if you want to keep them: the 30-day rule is only for losses.",
		Money(amount), e.Year)
	if len(parts) > 0 {
		how += " This plan counts " + partsWords(parts, "gain") + "."
	}
	it.Card.How = how
	howIfFits(it)
	it.Words = fmt.Sprintf("Take %s of gains at 0%%", Money(amount))

	d := &it.Card.Details
	d.WhatHappens = fmt.Sprintf("The sales go on Schedule D and line 7a. Long-term gains and qualified dividends are taxed at 0%% while taxable income stays under %s, at 15%% above it. The investments bought back cost today's price, so the gain taken now is never taxed later.",
		f.limit.Words())
	d.MoneyMoves = "The sale pays you what the investments are worth, and buying back uses the same money, so no cash is needed and paychecks don't change."
	watch := []string{"More income can start the 3.8% tax on investment income, shrink credits and deductions that depend on income, and make more Social Security taxable; the card counts them where your return has them. State tax isn't counted."}
	for _, q := range e.Persons() {
		if e.Age(q) >= 63 {
			watch = append(watch, fmt.Sprintf("Medicare premiums are set from income two years earlier, so more income in %d can raise them in %d.", e.Year, e.Year+2))
			break
		}
	}
	d.Watch = strings.Join(watch, " ")
	d.WorthItWhen = "Your taxable income is under where the 0% rate ends and you hold investments that gained: each dollar of gain taken now is a dollar never taxed later."
	zr := e.Amounts.TD.CapitalGains.ZeroRateMax.Value
	d.Rules = []engine.RuleLink{
		f.limit.Rule(fmt.Sprintf("Long-term gains and qualified dividends are taxed at 0%% while taxable income is up to %s on a joint return, %s single and %s head of household",
			Money(zr.For("mfj").Dollars()), Money(zr.For("single").Dollars()), Money(zr.For("hoh").Dollars())), e.Checked),
		{Text: "The 30-day rule cancels only losses: buying back after a sale at a gain is allowed", Source: "Internal Revenue Code section 1091(a)",
			URL: "https://www.govinfo.gov/content/pkg/USCODE-2024-title26/html/USCODE-2024-title26-subtitleA-chap1-subchapO-partVII-sec1091.htm", Checked: e.Checked},
	}
	roomNow := int64(0)
	if state == "fits" || state == "tooLate" {
		roomNow = min(gains, f.room)
	}
	planned := plannedAmount(p.Amount, roomNow, roomNow)
	it.Follow = func(fe *Env) engine.FollowItem { return s08Follow(fe, planned) }
	return nil
}

// s08Follow compares the planned gains with the gains of the year's sales
// on the documents.
func s08Follow(e *Env, planned int64) engine.FollowItem {
	_, gains := realized(e)
	fi := engine.FollowItem{Title: "Gains at 0%", Planned: planned, Actual: Dollars(gains)}
	var mark string
	fi.State, mark = FollowState(planned, fi.Actual)
	fi.Words = fmt.Sprintf("Gains at 0%%: planned %s · %s shows %s · %s", Money(planned), salesPaper(e), Money(fi.Actual), mark)
	if fi.State != "done" && !e.YearEnded() {
		fi.State = "open"
		fi.Words = fmt.Sprintf("Gains at 0%%: sell investments with %s of long-term gains by Dec 31, %d", Money(planned), e.Year)
	}
	return fi
}

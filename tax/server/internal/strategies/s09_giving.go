package strategies

import (
	"fmt"

	"seriextax/internal/calc"
	"seriextax/internal/engine"
	"seriextax/internal/workpaper"
)

// Helpers for the giving and deduction strategies (S09 bunching, S10 stock
// instead of cash, S11 giving from an IRA, S12 paying bills early), track
// B7b: the gifts of Planning details and Details, the 2026 deduction for
// people who don't itemize (Form 1040 line 12f), and the words that compare
// itemizing with the standard deduction.

// plannedGifts is "Gifts to charity you plan anyway each year" from
// Planning details, in dollars.
func plannedGifts(e *Env) int64 { return Dollars(int64(e.Data().Sections.Planning.PlannedGifts)) }

// cashGifts is the cash given to charities in an input (cents).
func cashGifts(in *calc.Input) int64 {
	c := in.Itemized.Charity
	return c.Cash50.Cents + c.Cash30.Cents
}

// line12fLimit is the most cash gifts a return that doesn't itemize deducts
// (Form 1040 line 12f, from 2026; 0 before).
func line12fLimit(e *Env) int64 {
	return e.Amounts.TD.Itemized.NonItemizerCharity.Value.For(e.Status).Dollars()
}

// line12f is the deduction for cash gifts of a result that takes the
// standard deduction (0 when it itemizes).
func line12f(r *calc.Result) int64 { return Line(r, "f1040", "12f") }

// itemizes reports whether a result itemizes.
func itemizes(r *calc.Result) bool { return r != nil && r.Summary.DeductionKind == "itemized" }

// standardWithGifts is the standard deduction plus the line 12f deduction a
// result would take without itemizing: "the standard deduction with cash
// gifts". cashCents are the cash gifts that count for line 12f.
func standardWithGifts(e *Env, r *calc.Result, cashCents int64) int64 {
	if r == nil {
		return 0
	}
	return r.Summary.StandardDeduction + min(line12fLimit(e), max(0, Dollars(cashCents)))
}

// line12fCash is the cash of an input that counts for line 12f: cash to
// most charities, not gifts to donor-advised funds (cents).
func line12fCash(in *calc.Input) int64 {
	c := in.Itemized.Charity
	return max(0, c.Cash50.Cents-c.NotForLine12f.Cents)
}

// deductionWords compares the two ways a result can deduct: "itemizing
// wins: $34,995 against $34,200" or "the standard deduction with cash gifts
// wins: $33,900 against $30,344".
func deductionWords(e *Env, r *calc.Result, cashCents int64) string {
	std := standardWithGifts(e, r, cashCents)
	if itemizes(r) {
		return fmt.Sprintf("itemizing wins: %s against %s", Money(r.Summary.ItemizedDeductions), Money(std))
	}
	return fmt.Sprintf("the standard deduction with cash gifts wins: %s against %s", Money(std), Money(r.Summary.ItemizedDeductions))
}

// giftsToCome are this year's cash gifts that aren't given yet (cents): the
// gifts in Details dated after today (or with no date), the cash gifts of
// the plan's "what if" facts, and the cash the cards above add (gifts moved
// from next year).
func giftsToCome(st *Stack) int64 {
	e := st.Env
	var c int64
	for _, g := range e.Data().Sections.Charity.Gifts {
		if g.Kind != "" && g.Kind != "cash" {
			continue
		}
		if d := ParseDate(g.Date); d.IsZero() || d.After(e.Today) {
			c += int64(g.Amount)
		}
	}
	for _, w := range e.Data().WhatIf {
		if w.Kind == workpaper.WhatGift && w.Amount > 0 {
			c += w.Amount
		}
	}
	c += cashGifts(&st.In) - cashGifts(&e.Run.Input)
	return max(0, min(c, cashGifts(&st.In)))
}

// cashGiftsInDetails is this year's cash given to charities in Details
// (cents).
func cashGiftsInDetails(e *Env) int64 {
	var c int64
	for _, g := range e.Data().Sections.Charity.Gifts {
		if g.Kind == "" || g.Kind == "cash" {
			c += int64(g.Amount)
		}
	}
	return c
}

// stockGiftsInDetails is this year's gifts of stock in Details (cents of
// value).
func stockGiftsInDetails(e *Env) int64 {
	var c int64
	for _, g := range e.Data().Sections.Charity.Gifts {
		if g.Kind == "stock" {
			c += int64(g.Amount)
		}
	}
	return c
}

// giftDeadline is the year's last day for a gift: "Dec 31, a gift counts
// when it is made".
func giftDeadline(e *Env, what string) *engine.Deadline {
	return e.Deadline(e.YearEnd(), what)
}

// charityRules are the dated rules every giving card shows: line 12f for
// people who don't itemize and the 0.5% floor for those who do (2026 on),
// and the percentage limits.
func charityRules(e *Env) []engine.RuleLink {
	it := e.Amounts.TD.Itemized
	var out []engine.RuleLink
	if lim := line12fLimit(e); lim > 0 {
		l := fromMeta(it.NonItemizerCharity.Meta, lim)
		out = append(out, l.Rule(fmt.Sprintf("Without itemizing, cash gifts to charities count up to %s on a joint return and %s for others (Form 1040 line 12f); gifts to donor-advised funds don't count there",
			Money(it.NonItemizerCharity.Value.Joint.Dollars()), Money(it.NonItemizerCharity.Value.Other.Dollars())), e.Checked))
	}
	if f := it.CharityFloor.Value.Float(); f > 0 {
		l := fromMeta(it.CharityFloor.Meta, 0)
		out = append(out, l.Rule(fmt.Sprintf("When itemizing, gifts count only above %s of income", RateWords(f)), e.Checked))
	}
	out = append(out, engine.RuleLink{Text: "Cash to most charities counts up to 60% of income; stock held more than a year counts at its value up to 30%",
		Source: "Publication 526 (2025), Charitable Contributions, Limits on Deductions", URL: "https://www.irs.gov/pub/irs-prior/p526--2025.pdf", Checked: e.Checked})
	return out
}

package strategies

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"seriextax/internal/calc"
	"seriextax/internal/engine"
	"seriextax/internal/model"
)

// S15 · Itemize or take the standard deduction (final-ux 6). Automatic: the
// return always takes the larger of the two, so the card explains the
// comparison (with line 12f, cash gifts for people who don't itemize, from
// 2026) and offers "Itemize anyway" with its cost, for people who need it
// (some states let you itemize on the state return only when you itemize
// on the federal one).
//
// Params:
//
//	{"choice": "itemize"}
//
// The keys:
//   - choice: "auto" (default: the larger one) or "itemize" (itemize even
//     when it is less: Schedule A line 18, line 19 in 2026).
//
// "Use on the return" ("Did it?") sets the deduction choice in Details
// (Choices on the return).
type s15Params struct {
	Choice string `json:"choice,omitempty"`
}

func init() {
	Register(Def{
		Type:   "s15",
		Title:  "Itemize or take the standard deduction",
		Search: []string{"itemize", "itemized", "standard deduction", "deduction", "schedule a", "12f", "state return"},
		Offers: s15Offers,
		Apply:  s15Apply,
	})
}

// s15Meter compares the standard deduction with itemizing on a
// result, as the engine's deduction meter does (final-ux 3.5).
type s15Meter struct {
	standard, cashGifts, standardTotal, itemized int64
	used                                         string // "standard" or "itemized"
	hasCashGifts                                 bool   // the year's form has line 12f
}

func s15MeterOf(res *calc.Result, year int) s15Meter {
	m := s15Meter{standard: res.Summary.StandardDeduction, itemized: res.Summary.ItemizedDeductions, used: res.Summary.DeductionKind, hasCashGifts: year >= 2026}
	if m.used == "itemized" {
		// line 12e's explanation carries the standard deduction plus the
		// cash gifts line 12f would have allowed
		for _, f := range res.Forms {
			if f.ID != "f1040" {
				continue
			}
			for _, in := range f.Explain["12e"].Inputs {
				if in.Line == "f1040:ws.std" && in.Cents/100 > m.standard {
					m.cashGifts = in.Cents/100 - m.standard
				}
			}
		}
	} else {
		m.cashGifts = Line(res, "f1040", "12f")
	}
	m.standardTotal = m.standard + m.cashGifts
	return m
}

// words is the meter's sentence: "Standard deduction $32,200 + cash gifts
// for people who don't itemize $1,700 = $33,900, used · itemizing $30,339
// ($3,561 less)".
func (m s15Meter) words() string {
	std := "standard deduction " + Money(m.standard)
	if m.hasCashGifts {
		std += fmt.Sprintf(" + cash gifts for people who don't itemize %s = %s", Money(m.cashGifts), Money(m.standardTotal))
	}
	if m.used == "itemized" {
		return fmt.Sprintf("Itemizing %s, used · %s (%s less)", Money(m.itemized), std, Money(max(0, m.itemized-m.standardTotal)))
	}
	return fmt.Sprintf("%s, used · itemizing %s (%s less)", CapFirst(std), Money(m.itemized), Money(max(0, m.standardTotal-m.itemized)))
}

// headline says which wins and by how much.
func (m s15Meter) headline() string {
	std := "The standard deduction"
	if m.hasCashGifts && m.cashGifts > 0 {
		std = "The standard deduction with cash gifts"
	}
	switch {
	case m.used == "itemized":
		return fmt.Sprintf("Itemizing wins by %s", Money(max(0, m.itemized-m.standardTotal)))
	case m.itemized == m.standardTotal:
		return "Both come to the same deduction"
	}
	return fmt.Sprintf("%s wins by %s", std, Money(max(0, m.standardTotal-m.itemized)))
}

func s15Offers(e *Env) []Offer {
	m := s15MeterOf(e.Calc(), e.Year)
	return []Offer{{Title: "Itemize or take the standard deduction", Params: s15Params{}, Fit: "fits", FilingTime: true, Why: m.headline() + ": " + m.words() + "."}}
}

// s15SavedChoice is the deduction choice saved in Details ("auto" when
// none, or "standard", which the return figures as automatic).
func s15SavedChoice(e *Env) string {
	if c := e.Data().Sections.Profile.Deduction; c == "itemize" {
		return c
	}
	return "auto"
}

func s15Apply(st *Stack, it *Item) error {
	e := st.Env
	var p s15Params
	if err := DecodeParams(it, &p); err != nil {
		return err
	}
	choice := p.Choice
	switch choice {
	case "":
		choice = "auto"
	case "auto", "itemize":
	default:
		return InvalidParam(it, "choice", "choose \"auto\" or \"itemize\".")
	}
	it.Card.Title = "Itemize or take the standard deduction"
	it.Card.Description = "Your return takes the larger of the standard deduction and your itemized deductions on its own. Itemizing anyway costs tax, but some states need it."
	it.Short = "Deduction choice"
	it.Card.Fit = engine.Fit{State: "fits"}
	it.Card.Deadline = e.Deadline(e.FileDate(), "when you file")
	it.Card.Controls = []engine.Control{{ID: "choice", Kind: "choice", Label: "Deduction", Text: choice,
		Options: []engine.Option{{Value: "auto", Label: "The larger one (automatic)"}, {Value: "itemize", Label: "Itemize anyway"}}}}
	if choice == "itemize" {
		st.In.Itemized.ElectItemize = true
		it.Words = "Itemize anyway"
		it.Card.How = "Itemize on Schedule A even though it may be less, and check the box that says so (Schedule A line 18; line 19 in 2026)."
	} else {
		it.Words = "Deduction: the larger one"
		it.Card.How = "Nothing to do: the return takes the larger one every time it is figured."
	}
	saved := s15SavedChoice(e)
	it.Card.FilingTime = choice != saved
	if it.Card.FilingTime {
		it.Card.How += " Use it on the return to set the choice in Details (Choices on the return)."
	}
	d := &it.Card.Details
	d.WhatHappens = "SerieX figures both every time: Schedule A (itemized deductions) and the standard deduction for your filing status and age. The larger one goes on Form 1040 line 12e."
	if e.Year >= 2026 {
		d.WhatHappens += " From 2026 people who don't itemize also deduct cash gifts to charity on line 12f, up to $1,000 ($2,000 on a joint return), and itemized gifts count only above 0.5% of income."
	}
	d.MoneyMoves = "Automatic changes nothing. Itemizing anyway raises the tax by the difference times your tax rate, and it shows at filing."
	d.Watch = "Itemizing anyway is a choice made on each year's return. When you're married filing separately and one of you itemizes, the other must itemize too."
	d.WorthItWhen = "Itemize anyway only when your state lets you itemize on its return just when you itemize on the federal one, and the state saving is larger than the federal cost. SerieX doesn't figure state tax."
	td := e.Amounts.TD
	d.Rules = []engine.RuleLink{
		fromMeta(td.Standard.Basic.Meta, 0).Rule(fmt.Sprintf("Standard deduction for %d: %s on a joint return, %s single", e.Year,
			Money(td.Standard.Basic.Value.For("mfj").Dollars()), Money(td.Standard.Basic.Value.For("single").Dollars())), e.Checked),
	}
	if e.Year >= 2026 {
		d.Rules = append(d.Rules,
			fromMeta(td.Itemized.NonItemizerCharity.Meta, 0).Rule(fmt.Sprintf("Cash gifts for people who don't itemize (line 12f): up to %s, %s on a joint return",
				Money(td.Itemized.NonItemizerCharity.Value.For("single").Dollars()), Money(td.Itemized.NonItemizerCharity.Value.For("mfj").Dollars())), e.Checked),
			fromMeta(td.Itemized.CharityFloor.Meta, 0).Rule("Itemized gifts count only above 0.5% of income", e.Checked))
	}
	d.Rules = append(d.Rules, engine.RuleLink{Text: "You may itemize even when it is less than the standard deduction; Schedule A has a box for it",
		Source: fmt.Sprintf("%d Schedule A (Form 1040), line %s", min(e.Year, 2026), map[bool]string{true: "18", false: "19"}[e.Year <= 2025]),
		URL:    map[bool]string{true: "https://www.irs.gov/pub/irs-prior/f1040sa--2025.pdf", false: "https://www.irs.gov/pub/irs-dft/f1040sa--dft.pdf"}[e.Year <= 2025], Checked: e.Checked})

	it.DidIt = &DidItWrite{
		Section: model.SectionProfile,
		Choice:  true,
		What: func(int64) string {
			if choice == "itemize" {
				return "Deduction: itemize anyway (Choices on the return)"
			}
			return "Deduction: the larger one, automatic (Choices on the return)"
		},
		Add: func(e *Env, saved json.RawMessage, _ int64, _ time.Time, _ string) (any, error) {
			var pr model.Profile
			if err := decodeSection(saved, &pr, "profile"); err != nil {
				return nil, err
			}
			pr.Deduction = choice
			return pr, nil
		},
	}
	if choice == "itemize" || saved != choice {
		it.Follow = func(fe *Env) engine.FollowItem { return s15Follow(fe, choice) }
	}
	it.Finish = s15Finish
	return nil
}

// s15Finish explains the comparison from the return as the cards above
// leave it, and figures what itemizing anyway would cost.
func s15Finish(f *Finished) error {
	c := f.Card
	m := s15MeterOf(f.Before, f.Env.Year)
	c.Room = m.words() + "."
	choice := "auto"
	for _, ctl := range c.Controls {
		if ctl.ID == "choice" {
			choice = ctl.Text
		}
	}
	cost := int64(0)
	if m.used != "itemized" && m.itemized > 0 {
		_, in, err := f.Apply("", Encode(s15Params{Choice: "itemize"}))
		if err != nil {
			return err
		}
		res, err := f.Compute(in)
		if err != nil {
			return err
		}
		cost = TotalTax(res[0]) - TotalTax(f.Before)
	}
	for i := range c.Controls {
		ctl := &c.Controls[i]
		for j := range ctl.Options {
			if ctl.Options[j].Value != "itemize" {
				continue
			}
			switch {
			case m.used == "itemized":
				ctl.Options[j].Words = "Itemizing already wins: no change."
			case m.itemized == 0:
				ctl.Options[j].Words = "There is nothing to itemize."
			case cost > 0:
				ctl.Options[j].Words = fmt.Sprintf("Costs %s more tax in %d.", Money(cost), f.Env.Year)
			default:
				ctl.Options[j].Words = "Costs no more tax."
			}
		}
	}
	itm := fmt.Sprintf("itemized deductions (%s)", Money(m.itemized))
	std := fmt.Sprintf("the standard deduction (%s)", Money(m.standardTotal))
	if m.hasCashGifts && m.cashGifts > 0 {
		std = fmt.Sprintf("the standard deduction with cash gifts (%s)", Money(m.standardTotal))
	}
	switch {
	case choice == "itemize" && m.used != "itemized":
		c.Compare = fmt.Sprintf("Itemizing anyway costs %s: your %s are %s less than %s.", Money(cost), itm, Money(max(0, m.standardTotal-m.itemized)), std)
	case choice == "itemize":
		c.Headline = m.headline()
		c.Compare = "Itemizing already wins, so choosing it changes nothing."
	case m.used == "itemized":
		c.Headline = m.headline()
		c.Compare = fmt.Sprintf("Your return itemizes: your %s are %s more than %s.", itm, Money(max(0, m.itemized-m.standardTotal)), std)
	default:
		c.Headline = m.headline()
		c.Compare = fmt.Sprintf("Your return takes %s: it is %s more than your %s.", std, Money(max(0, m.standardTotal-m.itemized)), itm)
		if cost > 0 {
			c.Compare += fmt.Sprintf(" Itemizing anyway would cost %s more tax.", Money(cost))
		}
	}
	if !f.Item.Enabled {
		c.Headline = strings.TrimSuffix(c.Headline, " · kept to compare") + " · kept to compare"
	}
	return nil
}

// s15Follow compares the plan's choice with the one in Details.
func s15Follow(e *Env, choice string) engine.FollowItem {
	fi := engine.FollowItem{Title: "Deduction choice", State: "open"}
	want := map[string]string{"auto": "takes the larger one", "itemize": "itemizes anyway"}
	if s15SavedChoice(e) == choice {
		fi.State = "done"
		fi.Words = fmt.Sprintf("Deduction: the plan %s · your return does too ✓", want[choice])
		return fi
	}
	fi.DidIt = true
	fi.Words = fmt.Sprintf("Deduction: the plan %s · your return %s", want[choice], want[s15SavedChoice(e)])
	return fi
}

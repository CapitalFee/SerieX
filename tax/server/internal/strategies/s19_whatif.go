package strategies

import (
	"fmt"
	"strings"
	"unicode/utf8"

	"seriextax/internal/engine"
	"seriextax/internal/model"
	"seriextax/internal/workpaper"
)

// S19 · What if… A fact changed inside this plan only (a raise, a December
// bonus, a sale, an extra gift), marked "What if"; documents and details are
// untouched (final-ux 6 and 8.1).
//
// Params are the workpaper's "what if" fact (workpaper.WhatIf), which the
// engine passes to the workpaper as they are; the amount is in CENTS:
//
//	{"kind": "wages", "person": "taxpayer", "amount": 500000, "label": "December bonus", "date": "2026-12-15"}
//
// The keys:
//   - kind: wages, income, interest, dividends, qualifiedDividends,
//     shortTermGain, longTermGain, retirement, socialSecurity, unemployment,
//     gift or withholding.
//   - person: "taxpayer" or "spouse" (joint returns); empty is the taxpayer.
//   - amount: cents; a loss (negative) only for gains and other income.
//   - label: the fact in a few words (up to 80 characters); empty uses the
//     kind's words.
//   - date: when it would happen (YYYY-MM-DD), shown with the fact.
//
// The card's amount control says Cents: the client writes its dollar value
// times 100 into params.amount. The engine applies every "what if" fact
// before the moves, through the workpaper; this file only checks the fact
// and fills its card.
var whatIfKinds = []struct{ kind, label string }{
	{workpaper.WhatWages, "More pay (a raise or a bonus)"},
	{workpaper.WhatIncome, "Other income"},
	{workpaper.WhatInterest, "Interest"},
	{workpaper.WhatDividends, "Dividends (not qualified)"},
	{workpaper.WhatQualifiedDivs, "Qualified dividends"},
	{workpaper.WhatShortTermGain, "A short-term sale (gain or loss)"},
	{workpaper.WhatLongTermGain, "A long-term sale (gain or loss)"},
	{workpaper.WhatRetirement, "An IRA payout"},
	{workpaper.WhatSocialSecurity, "Social Security benefits"},
	{workpaper.WhatUnemployment, "Unemployment benefits"},
	{workpaper.WhatGift, "A cash gift to charity"},
	{workpaper.WhatWithholding, "More tax withheld from pay"},
}

func init() {
	Register(Def{
		Type:   WhatIfType,
		Title:  "What if… any amount",
		Search: []string{"what if", "bonus", "raise", "sale", "gift", "income", "try"},
		Offers: func(e *Env) []Offer {
			return []Offer{{Title: "What if… any amount", Fit: "fits", Params: workpaper.WhatIf{Kind: workpaper.WhatWages, Person: model.PersonTaxpayer, Label: "A raise or a bonus"}}}
		},
		Apply: s19Apply,
	})
}

func whatIfLabel(kind string) string {
	for _, k := range whatIfKinds {
		if k.kind == kind {
			return k.label
		}
	}
	return ""
}

// CheckWhatIf checks the params of a "what if" fact; Evaluate runs it before
// the engine, so a bad fact is refused with its path instead of failing in
// the workpaper.
func CheckWhatIf(e *Env, it *Item) (workpaper.WhatIf, error) {
	var f workpaper.WhatIf
	if err := DecodeParams(it, &f); err != nil {
		return f, err
	}
	if whatIfLabel(f.Kind) == "" {
		var ks []string
		for _, k := range whatIfKinds {
			ks = append(ks, k.kind)
		}
		return f, InvalidParam(it, "kind", "choose what the fact is: %s.", strings.Join(ks, ", "))
	}
	switch f.Person {
	case "", model.PersonTaxpayer:
	case model.PersonSpouse:
		if e != nil && !e.ValidPerson(model.PersonSpouse) {
			return f, InvalidParam(it, "person", "this return has no spouse's items (it isn't a joint return).")
		}
	default:
		return f, InvalidParam(it, "person", "%q isn't a filer of this return: use taxpayer or spouse.", f.Person)
	}
	switch f.Kind {
	case workpaper.WhatShortTermGain, workpaper.WhatLongTermGain, workpaper.WhatIncome:
	default:
		if f.Amount < 0 {
			return f, InvalidParam(it, "amount", "this kind of fact can't be negative.")
		}
	}
	if f.Amount > 100_000_000_00 || f.Amount < -100_000_000_00 {
		return f, InvalidParam(it, "amount", "the amount is too large.")
	}
	if utf8.RuneCountInString(f.Label) > 80 {
		return f, InvalidParam(it, "label", "keep the words under 80 characters.")
	}
	if f.Date != "" && ParseDate(f.Date).IsZero() {
		return f, InvalidParam(it, "date", "enter the date as YYYY-MM-DD.")
	}
	return f, nil
}

func s19Apply(st *Stack, it *Item) error {
	e := st.Env
	f, err := CheckWhatIf(e, it)
	if err != nil {
		return err
	}
	person := f.Person
	if person == "" {
		person = model.PersonTaxpayer
	}
	label := strings.TrimSpace(f.Label)
	if label == "" {
		label = whatIfLabel(f.Kind)
	}
	it.Card.Person = person
	it.Card.WhatIf = true
	it.Card.Title = "What if: " + label
	it.Card.Description = "A fact changed inside this plan only. Your documents and details don't change."
	it.Short = label
	it.Words = fmt.Sprintf("What if: %s %s", label, Signed(Dollars(f.Amount)))
	it.Card.Fit = engine.Fit{State: "fits"}
	opts := make([]engine.Option, 0, len(whatIfKinds))
	for _, k := range whatIfKinds {
		opts = append(opts, engine.Option{Value: k.kind, Label: k.label})
	}
	min := int64(0)
	switch f.Kind {
	case workpaper.WhatShortTermGain, workpaper.WhatLongTermGain, workpaper.WhatIncome:
		min = -1_000_000
	}
	it.Card.Controls = []engine.Control{
		{ID: "kind", Kind: "choice", Label: "What changes", Text: f.Kind, Options: opts},
		{ID: "amount", Kind: "amount", Label: "Amount", Value: Dollars(f.Amount), Min: min, Max: 1_000_000, Step: 100, Cents: true},
		{ID: "date", Kind: "date", Label: "When", Text: f.Date},
	}
	if len(e.Persons()) > 1 {
		it.Card.Controls = append(it.Card.Controls, engine.Control{ID: "person", Kind: "choice", Label: "Whose", Text: person, Options: []engine.Option{
			{Value: model.PersonTaxpayer, Label: CapFirst(e.Name(model.PersonTaxpayer))}, {Value: model.PersonSpouse, Label: CapFirst(e.Name(model.PersonSpouse))}}})
	}
	switch f.Kind {
	case workpaper.WhatShortTermGain, workpaper.WhatLongTermGain, workpaper.WhatDividends, workpaper.WhatQualifiedDivs:
		it.Card.Notice = "Tax effect only. This isn't advice about which investments to buy or sell."
	}
	d := &it.Card.Details
	d.WhatHappens = fmt.Sprintf("The plan counts %s of %s as if it happened%s. The return itself stays as your documents and details say.",
		Money(Dollars(f.Amount)), strings.ToLower(whatIfLabel(f.Kind)), dateWords(f.Date))
	d.MoneyMoves = "A what-if fact changes the tax and the refund of this plan only; it isn't a move you make."
	d.Watch = "Wages from a raise or a bonus also have Social Security, Medicare and state tax taken out, which this card doesn't count."
	d.WorthItWhen = "You want to see what a change in your year would do before it happens."
	d.Rules = []engine.RuleLink{}
	return nil
}

func dateWords(s string) string {
	if t := ParseDate(s); !t.IsZero() {
		return " on " + DateWords(t)
	}
	return ""
}

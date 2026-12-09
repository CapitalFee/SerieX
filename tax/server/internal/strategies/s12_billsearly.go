package strategies

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"

	"seriextax/internal/calc"
	"seriextax/internal/engine"
	"seriextax/internal/model"
)

// S12 · Pay deductible bills before December 31, final-ux 6. One card per
// kind of bill in Planning details ("Deductible bills already issued but not
// paid"): property tax installments, the state estimated tax payment due in
// January, medical bills.
//
// Params (whole dollars):
//
//	{"kind": "propertyTax", "amount": 2800}
//
// The keys:
//   - kind: "propertyTax", "stateTax" or "medical"; empty takes the first
//     kind with bills. Bills of the kind "other" can't be placed on the
//     return and don't fit.
//   - amount: what is paid before Dec 31; missing starts at all the bills of
//     the kind. At most those bills, less what the cards above pay.
//
// A deductible bill counts in the year it is paid, so paying it before Dec
// 31 moves its deduction into this year (Schedule A line 5b, 5a or 1) and,
// for a bill due next year, out of next year. It helps only in a year that
// itemizes; property and state income taxes count together up to the state
// and local tax limit ($40,400 in 2026, less above $505,000 of income). The
// card shows both years (Card.TwoYears).
type s12Params struct {
	Kind   string `json:"kind,omitempty"`
	Amount *int64 `json:"amount,omitempty"`
}

func init() {
	Register(Def{
		Type:      "s12",
		Title:     "Pay deductible bills before December 31",
		Search:    []string{"property tax", "real estate tax", "state tax", "estimated payment", "medical", "bills", "prepay", "itemize", "salt", "schedule a"},
		Optimizer: true,
		Offers:    s12Offers,
		Apply:     s12Apply,
	})
}

var s12Kinds = []string{"propertyTax", "stateTax", "medical"}

// s12Bills are the unpaid bills of a kind in Planning details, earliest due
// date first.
func s12Bills(e *Env, kind string) []model.Bill {
	var out []model.Bill
	for _, b := range e.Data().Sections.Planning.UnpaidBills {
		if b.Kind == kind && b.Amount > 0 {
			out = append(out, b)
		}
	}
	sort.SliceStable(out, func(a, b int) bool { return out[a].DueDate < out[b].DueDate })
	return out
}

func s12Title(kind string, n int) string {
	switch kind {
	case "propertyTax":
		if n == 1 {
			return "Pay the rest of the property tax bill now"
		}
		return "Pay the property tax bills now"
	case "stateTax":
		return "Pay the January state tax payment now"
	case "medical":
		if n == 1 {
			return "Pay the medical bill now"
		}
		return "Pay the medical bills now"
	}
	return "Pay a deductible bill now"
}

func s12What(kind string) string {
	switch kind {
	case "propertyTax":
		return "property tax"
	case "stateTax":
		return "state income tax"
	case "medical":
		return "medical bills"
	}
	return "bills"
}

func s12TooLate(e *Env) string {
	return TooLateWords(e, fmt.Sprintf("a bill had to be paid by Dec 31 to count in %d", e.Year))
}

func s12NoBills() string {
	return "Add bills already issued but not paid in Planning details to try this."
}

func s12Other() string {
	return "Choose the kind of each bill in Planning details (property tax, state tax or medical): SerieX can't tell where an other bill goes on the return."
}

// s12NotItemizing is the reason words of a return that takes the standard
// deduction: the bill helps only when itemizing wins.
func s12NotItemizing(e *Env) string {
	c := e.Calc()
	if itemizes(c) {
		return ""
	}
	return fmt.Sprintf("Helps only when itemizing wins: itemizing %s against %s now.", Money(c.Summary.ItemizedDeductions), Money(c.Summary.Deduction))
}

func s12Offers(e *Env) []Offer {
	var out []Offer
	for _, k := range s12Kinds {
		bills := s12Bills(e, k)
		if len(bills) == 0 {
			continue
		}
		o := Offer{Title: s12Title(k, len(bills)), Params: s12Params{Kind: k}, Fit: "fits", Why: s12NotItemizing(e), Words: []string{s12What(k)}}
		if e.YearEnded() {
			o.Fit, o.Why = "tooLate", s12TooLate(e)
		} else if k == "stateTax" && e.Run.Input.Itemized.UseSalesTax {
			o.Fit, o.Why = "doesntFit", "You deduct sales tax instead of state income tax, so paying state income tax early doesn't count."
		}
		out = append(out, o)
	}
	if len(s12Bills(e, "other")) > 0 && len(out) == 0 {
		out = append(out, Offer{Title: "Pay deductible bills before December 31", Params: s12Params{Kind: "other"}, Fit: "doesntFit", Why: s12Other()})
	}
	if len(out) == 0 {
		out = append(out, Offer{Title: "Pay deductible bills before December 31", Params: s12Params{}, Fit: "doesntFit", Why: s12NoBills()})
	}
	return out
}

// saltLimit is the state and local tax limit of the run (after its
// phase-down) and the taxes counted before the limit (dollars).
func saltLimit(e *Env) (limit, before int64) {
	c := e.Calc()
	limit, ok := LineOf(c, "f1040sa", "", "ws.salt.9")
	if !ok || limit <= 0 {
		limit = e.Amounts.TD.Itemized.SALTCap.Value.Dollars()
	}
	if e.Status == "mfs" {
		limit /= 2
	}
	before, _ = LineOf(c, "f1040sa", "", "5d")
	return limit, before
}

func s12Apply(st *Stack, it *Item) error {
	e := st.Env
	var p s12Params
	if err := DecodeParams(it, &p); err != nil {
		return err
	}
	if err := AmountParam(it, "amount", p.Amount); err != nil {
		return err
	}
	kind := p.Kind
	switch kind {
	case "":
		for _, k := range s12Kinds {
			if len(s12Bills(e, k)) > 0 {
				kind = k
				break
			}
		}
	case "propertyTax", "stateTax", "medical", "other":
	default:
		return InvalidParam(it, "kind", "choose the kind of bill: propertyTax, stateTax or medical.")
	}
	bills := s12Bills(e, kind)
	var total int64
	for _, b := range bills {
		total += int64(b.Amount)
	}
	key := "bills:" + kind
	left := max(0, total-st.Used(key))
	tooLate := e.YearEnded()
	sales := kind == "stateTax" && st.In.Itemized.UseSalesTax
	top := left / 100
	if tooLate || sales || kind == "other" || kind == "" {
		top = 0
	}
	it.Main = "amount"
	it.WithAmount = func(x int64) json.RawMessage { q := p; q.Amount = &x; q.Kind = kind; return Encode(q) }
	it.Card.Title = s12Title(kind, len(bills))
	it.Card.Description = fmt.Sprintf("A deductible bill counts in the year you pay it. Paying a bill already issued before Dec 31 moves its deduction from %d into %d; it helps only in a year you itemize.", e.Year+1, e.Year)
	it.Short = CapFirst(s12What(kind)) + " early"
	it.Card.Deadline = e.Deadline(e.YearEnd(), "paid means mailed or charged by then")
	it.Max = top
	asked := top
	if p.Amount != nil {
		asked = *p.Amount
	} else if top > 0 {
		it.Card.Start = "We started at all of the bill. Slide to change."
		if len(bills) > 1 {
			it.Card.Start = "We started at all of the bills. Slide to change."
		}
	}
	amount := int64(0)
	if top > 0 {
		amount = Clamp(it, asked, top, "the bills in Planning details")
	}
	it.Amount = amount
	// the bills paid, earliest due first: the part due next year moves out
	// of next year
	used := st.Used(key)
	st.Use(key, amount*100)
	var next int64
	want := amount * 100
	skip := used
	for _, b := range bills {
		a := int64(b.Amount)
		if skip >= a {
			skip -= a
			continue
		}
		a -= skip
		skip = 0
		t := min(a, want)
		if t <= 0 {
			break
		}
		if d := ParseDate(b.DueDate); d.IsZero() || d.After(e.YearEnd()) {
			next += t
		}
		want -= t
	}
	if amount > 0 {
		cents := amount * 100
		itm := &st.In.Itemized
		switch kind {
		case "propertyTax":
			AddCents(&itm.RealEstateTax, cents, it)
		case "stateTax":
			AddCents(&itm.StateLocalIncomeTax, cents, it)
		case "medical":
			AddCents(&itm.Medical, cents, it)
		}
		it.Cash = []engine.CashNeed{CashNeed(amount, e.YearEnd())}
		if next > 0 {
			src := it.Src()
			it.NextYear = func(n *calc.Input) {
				nt := &n.Itemized
				var a *calc.Amount
				switch kind {
				case "propertyTax":
					a = &nt.RealEstateTax
				case "stateTax":
					a = &nt.StateLocalIncomeTax
				case "medical":
					a = &nt.Medical
				}
				*a = calc.Amount{Cents: max(0, a.Cents-next), Src: src}
			}
			it.TwoYearWords = func(a, b, na, nb *calc.Result, t *engine.TwoYears) TwoYearPhrases {
				return s12Phrases(e, kind, a, b, na, nb)
			}
		}
	}

	ctl := engine.Control{ID: "amount", Kind: "amount", Label: fmt.Sprintf("Paid before Dec 31, %d", e.Year), Value: amount, Min: 0, Max: top}
	if top > 0 {
		label := "all of the bill"
		if len(bills) > 1 {
			label = "all of the bills"
		}
		it.Stops = append(it.Stops, engine.Stop{Amount: top, Label: label, Kind: "all"})
	}
	it.Card.Controls = []engine.Control{ctl}
	if n := s12KindsWithBills(e); n > 1 || p.Kind != "" {
		var opts []engine.Option
		for _, k := range s12Kinds {
			if len(s12Bills(e, k)) > 0 {
				opts = append(opts, engine.Option{Value: k, Label: CapFirst(s12What(k))})
			}
		}
		if len(opts) > 1 {
			it.Card.Controls = append(it.Card.Controls, engine.Control{ID: "kind", Kind: "choice", Label: "Which bills", Text: kind, Options: opts})
		}
	}
	it.Card.Room = s12Room(e, kind, bills, total, used)
	switch {
	case tooLate:
		it.Card.Fit = engine.Fit{State: "tooLate", Reason: s12TooLate(e)}
	case kind == "":
		it.Card.Fit = engine.Fit{State: "doesntFit", Reason: s12NoBills()}
	case kind == "other":
		it.Card.Fit = engine.Fit{State: "doesntFit", Reason: s12Other()}
	case len(bills) == 0:
		it.Card.Fit = engine.Fit{State: "doesntFit", Reason: fmt.Sprintf("Planning details has no %s bill left to pay.", s12What(kind))}
	case sales:
		it.Card.Fit = engine.Fit{State: "doesntFit", Reason: "You deduct sales tax instead of state income tax, so paying state income tax early doesn't count."}
	case left <= 0:
		it.Card.Fit = engine.Fit{State: "doesntFit", Reason: "The cards above already pay these bills."}
	default:
		it.Card.Fit = engine.Fit{State: "fits", Reason: s12NotItemizing(e)}
	}
	var names []string
	for _, b := range bills {
		n := strings.TrimSpace(b.Description)
		if n == "" {
			n = s12What(kind)
		}
		if d := ParseDate(b.DueDate); !d.IsZero() {
			n += ", due " + DateWords(d)
		}
		names = append(names, n)
	}
	how := fmt.Sprintf("Pay %s of %s by Dec 31, %d", Money(amount), s12What(kind), e.Year)
	if len(names) > 0 {
		how += " (" + strings.Join(names, "; ") + ")"
	}
	how += ". Keep the receipt with the date paid."
	it.Card.How = how
	howIfFits(it)
	it.Words = fmt.Sprintf("Pay %s of %s before Dec 31", Money(amount), s12What(kind))

	d := &it.Card.Details
	d.WhatHappens = s12Happens(e, kind)
	d.MoneyMoves = fmt.Sprintf("%s leaves your bank account by Dec 31, %d instead of when the bill is due. Each year's tax change shows at its own filing.", Money(amount), e.Year)
	watch := []string{"Only bills already issued count: property tax that hasn't been assessed isn't deductible when prepaid, and a state estimated payment counts only as a real estimate of the tax you owe.",
		fmt.Sprintf("Paying in %d leaves less to deduct in %d.", e.Year, e.Year+1)}
	if kind != "medical" {
		lim, before := saltLimit(e)
		watch = append(watch, fmt.Sprintf("State and local taxes count up to %s in %d; yours are %s so far.", Money(lim), e.Year, Money(before)))
	}
	watch = append(watch, "State tax isn't counted.")
	d.Watch = strings.Join(watch, " ")
	d.WorthItWhen = "Itemizing is close to the standard deduction and the bill is already issued."
	tdi := e.Amounts.TD.Itemized
	rules := []engine.RuleLink{
		{Text: "Real estate taxes count in the year paid, only once they are assessed; state income tax counts when paid, estimated payments included",
			Source: "2025 Instructions for Schedule A (Form 1040), lines 5a and 5b", URL: "https://www.irs.gov/pub/irs-prior/i1040sca--2025.pdf", Checked: e.Checked},
	}
	if kind == "medical" {
		l := fromMeta(tdi.MedicalFloor.Meta, 0)
		rules = append(rules, l.Rule(fmt.Sprintf("Medical bills count above %s of income, in the year paid", RateWords(tdi.MedicalFloor.Value.Float())), e.Checked))
	} else {
		cap := tdi.SALTCap.Value.Dollars()
		if e.Status == "mfs" {
			cap /= 2
		}
		l := fromMeta(tdi.SALTCap.Meta, cap)
		rules = append(rules, l.Rule(fmt.Sprintf("State and local taxes count up to %s together, less above %s of income", Money(cap),
			Money(tdi.SALTThreshold.Value.For(e.Status).Dollars())), e.Checked))
	}
	d.Rules = rules
	return nil
}

func s12KindsWithBills(e *Env) int {
	n := 0
	for _, k := range s12Kinds {
		if len(s12Bills(e, k)) > 0 {
			n++
		}
	}
	return n
}

func s12Room(e *Env, kind string, bills []model.Bill, total, used int64) string {
	if len(bills) == 0 {
		return ""
	}
	room := fmt.Sprintf("Room: %s of %s bills already issued (Planning details)", Money(Dollars(total)), s12What(kind))
	if used > 0 {
		room += fmt.Sprintf("; the cards above pay %s", Money(Dollars(used)))
	}
	room += "."
	switch kind {
	case "medical":
		agi := e.Calc().Summary.AGI
		f := e.Amounts.TD.Itemized.MedicalFloor.Value
		room += fmt.Sprintf(" Medical bills count above %s of income (%s for you).", RateWords(f.Float()), Money(f.Mul(agi*100)/100))
	default:
		lim, before := saltLimit(e)
		room += fmt.Sprintf(" State and local taxes count up to %s in %d; yours are %s so far.", Money(lim), e.Year, Money(before))
	}
	return room
}

func s12Happens(e *Env, kind string) string {
	switch kind {
	case "medical":
		return fmt.Sprintf("The bill is added to %d's medical costs on Schedule A line 1, which count above %s of income, and leaves %d's. It helps only in a year you itemize.",
			e.Year, RateWords(e.Amounts.TD.Itemized.MedicalFloor.Value.Float()), e.Year+1)
	case "stateTax":
		return fmt.Sprintf("The payment is added to %d's state income tax on Schedule A line 5a and leaves %d's. State and local taxes count together up to the limit, and only in a year you itemize.", e.Year, e.Year+1)
	}
	return fmt.Sprintf("The payment is added to %d's real estate tax on Schedule A line 5b and leaves %d's. State and local taxes count together up to the limit, and only in a year you itemize.", e.Year, e.Year+1)
}

// s12Phrases says why each year's tax moves.
func s12Phrases(e *Env, kind string, a, b, na, nb *calc.Result) TwoYearPhrases {
	var ph TwoYearPhrases
	switch {
	case itemizes(b) && !itemizes(a):
		ph.This = fmt.Sprintf("itemizing wins: %s against %s", Money(b.Summary.ItemizedDeductions), Money(a.Summary.Deduction))
	case itemizes(b) && b.Summary.ItemizedDeductions == a.Summary.ItemizedDeductions && kind != "medical":
		ph.This = "state and local taxes are already at the limit"
	case itemizes(b):
		ph.This = fmt.Sprintf("itemized deductions rise from %s to %s", Money(a.Summary.ItemizedDeductions), Money(b.Summary.ItemizedDeductions))
	default:
		ph.This = fmt.Sprintf("the standard deduction still wins: itemizing %s against %s", Money(b.Summary.ItemizedDeductions), Money(b.Summary.Deduction))
	}
	switch {
	case itemizes(na) && !itemizes(nb):
		ph.Next = "the standard deduction wins without the bill"
	case itemizes(na):
		ph.Next = fmt.Sprintf("itemized deductions fall from %s to %s", Money(na.Summary.ItemizedDeductions), Money(nb.Summary.ItemizedDeductions))
	default:
		ph.Next = fmt.Sprintf("%d takes the standard deduction either way", e.Year+1)
	}
	return ph
}

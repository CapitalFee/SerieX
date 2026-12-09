package strategies

import (
	"encoding/json"
	"fmt"
	"time"

	"seriextax/internal/calc"
	"seriextax/internal/engine"
	"seriextax/internal/model"
	"seriextax/internal/taxdata"
	"seriextax/internal/withholding"
)

// S18 · Use the dependent care account at work (a dependent care flexible
// spending arrangement, FSA), per filer with a W-2; mostly for next year's
// open enrollment (final-ux 6).
//
// Params (whole dollars):
//
//	{"person": "spouse", "document": 0, "amount": 7500}
//
// The keys:
//   - person: whose employer's account ("taxpayer" or "spouse"); empty takes
//     the first filer with a W-2.
//   - document: that person's W-2 (employer); 0 takes the first.
//   - amount: money put in for the year; missing starts at all the room:
//     the limit ($7,500 from 2026, $3,750 married filing separately; $5,000
//     and $2,500 in 2025) or the care costs in Details, whichever is less,
//     less what the W-2s already show in box 10.
//
// The money is chosen at open enrollment, before the year starts, so for a
// year already under way the card is too late (a change during the year
// needs a qualifying event). The move takes the money out of the W-2's
// boxes 1, 3 and 5 and puts it in box 10, with the Social Security and
// Medicare tax it saves (boxes 4 and 6); Form 2441 Part III keeps it
// tax-free and the credit then counts only the care costs the account
// didn't pay, so the card weighs the account against the child and
// dependent care credit with the same calculator. Federal withholding stays
// as it is: next year's paychecks have no pay stub to work from.
type s18Params struct {
	Person   string `json:"person,omitempty"`
	Document int64  `json:"document,omitempty"`
	Amount   *int64 `json:"amount,omitempty"`
}

func init() {
	Register(Def{
		Type:      "s18",
		Title:     "Use the dependent care account at work",
		Search:    []string{"dependent care", "fsa", "flexible spending", "child care", "childcare", "daycare", "day care", "2441", "box 10", "open enrollment"},
		Optimizer: true,
		Offers:    s18Offers,
		Apply:     s18Apply,
	})
}

// careLimit is the most dependent care benefits a return keeps tax-free
// (Internal Revenue Code 129(a)(2)(A); Form 2441 line 21), with its source.
// No tax table of the calculator exports it; the tests check it against the
// calculator's own Form 2441 line 1e.
func careLimit(year int, mfs bool) Limit {
	l := Limit{Dollars: 7500, Status: "final", Title: "Public Law 119-21, sec. 70404 (Internal Revenue Code 129(a)(2)(A)); 2026 Form 2441 (IRS draft), line 21",
		URL: "https://www.congress.gov/119/plaws/publ21/PLAW-119publ21.pdf", At: "139 Stat. 214"}
	if year <= 2025 {
		l = Limit{Dollars: 5000, Status: "final", Title: "2025 Form 2441, line 21 (Internal Revenue Code 129(a)(2)(A))", URL: "https://www.irs.gov/pub/irs-prior/f2441--2025.pdf", At: "p. 2"}
	}
	if mfs {
		l.Dollars /= 2
	}
	return l
}

// careCosts are the care costs on the return for the people Form 2441 can
// count: a child who is 13 or under at the end of the year (care before the
// 13th birthday), or anyone who can't care for themselves (cents).
func careCosts(in *calc.Input) int64 {
	var c int64
	for _, p := range in.CreditForms.ChildCare.Persons {
		b := ParseDate(p.BirthDate)
		if p.Disabled || (!b.IsZero() && in.Year-b.Year() <= 13) {
			c += max(0, p.Expenses.Cents)
		}
	}
	return c
}

// careBenefits are the dependent care benefits on the W-2s of the return so
// far (box 10, cents).
func careBenefits(in *calc.Input) int64 {
	var c int64
	for _, w := range in.W2s {
		c += w.DependentCare.Cents
	}
	return c
}

// careTooLate reports whether the year's open enrollment has passed: the
// money is chosen before the year starts.
func careTooLate(e *Env) bool { return !e.Today.Before(Day(e.Year, time.January, 1)) }

func s18Title(e *Env, p string) string {
	if len(e.Persons()) > 1 {
		return fmt.Sprintf("Use %s dependent care account at work", e.Possessive(p))
	}
	return "Use the dependent care account at work"
}

func s18Offers(e *Env) []Offer {
	in := &e.Run.Input
	care := careCosts(in)
	lim := careLimit(e.Year, e.Status == "mfs")
	room := max(0, min(lim.Dollars, Dollars(care))-Dollars(careBenefits(in)))
	var out []Offer
	for _, p := range e.Persons() {
		ws := e.W2s(p)
		if len(ws) == 0 {
			continue
		}
		o := Offer{Person: p, Title: s18Title(e, p), Params: s18Params{Person: p}, Fit: "fits", Words: []string{ws[0].Employer}}
		switch {
		case care == 0:
			o.Fit, o.Why = "doesntFit", noCareWords(e)
		case careTooLate(e):
			o.Fit, o.Why = "tooLate", TooLateWords(e, "dependent care account money is chosen at open enrollment, before the year starts")
		case room <= 0:
			o.Fit, o.Why = "doesntFit", fmt.Sprintf("The W-2s already show %s of dependent care benefits (box 10): the %d limit or your care costs, whichever is less.", Money(Dollars(careBenefits(in))), e.Year)
		}
		out = append(out, o)
	}
	if out == nil {
		out = append(out, Offer{Title: "Use the dependent care account at work", Fit: "doesntFit",
			Why: "No W-2 is in Documents: a dependent care account is offered by an employer."})
	}
	return out
}

func noCareWords(e *Env) string {
	return fmt.Sprintf("No %d care costs for a child under 13, or for someone who can't care for themselves, are in Details (Child care). The account pays only those.", e.Year)
}

// careRates are the Social Security and Medicare rates the employee pays
// (whole dollars and rates of the year's tax tables): the Social Security
// rate and wage base, and the Medicare rate with the 0.9% Additional
// Medicare Tax employers withhold above $200,000.
type careRates struct {
	ss, medicare, addl taxdata.Rate
	base, addlFrom     int64 // cents
}

func careRatesFor(e *Env) careRates {
	r := careRates{ss: e.Amounts.TD.Payroll.SSRate.Value, base: int64(e.Amounts.TD.Payroll.SSWageBase.Value),
		medicare: taxdata.NewRate(145, 10000), addl: taxdata.NewRate(9, 1000), addlFrom: 200000_00}
	if fa, err := calc.FormAmounts(e.Year); err == nil {
		for _, en := range fa {
			var x taxdata.Rate
			switch en.Path {
			case "forms.addlMedicare.regularRate":
				if json.Unmarshal(en.Value, &x) == nil && !x.IsZero() {
					r.medicare = x
				}
			case "forms.addlMedicare.rate":
				if json.Unmarshal(en.Value, &x) == nil && !x.IsZero() {
					r.addl = x
				}
			}
		}
	}
	return r
}

func s18Apply(st *Stack, it *Item) error {
	e := st.Env
	var p s18Params
	if err := DecodeParams(it, &p); err != nil {
		return err
	}
	if err := AmountParam(it, "amount", p.Amount); err != nil {
		return err
	}
	def := ""
	for _, q := range e.Persons() {
		if def == "" && len(e.W2s(q)) > 0 {
			def = q
		}
	}
	person, err := PersonParam(st, it, p.Person, def)
	if err != nil {
		return err
	}
	whose := e.Possessive(person)
	it.Main, it.Card.Person = "amount", person
	it.WithAmount = func(x int64) json.RawMessage { q := p; q.Amount = &x; return Encode(q) }
	it.Card.Title = s18Title(e, person)
	it.Short = "Dependent care account"
	if len(e.Persons()) > 1 {
		it.Short = whose + " dependent care account"
	}
	it.Card.Description = "Part of the pay goes into the employer's dependent care account before tax, and comes back for care bills. It is weighed against the child and dependent care credit."
	yr := e.Year
	lim := careLimit(yr, e.Status == "mfs")
	s18Details(e, it, lim)
	var w W2Doc
	found := false
	for _, x := range e.W2s(person) {
		if (p.Document == 0 && !found) || x.ID == p.Document {
			w, found = x, true
		}
	}
	if !found && p.Document != 0 {
		return InvalidParam(it, "document", "this W-2 isn't one of %s W-2s.", whose)
	}
	if !found {
		it.Card.Fit = engine.Fit{State: "doesntFit", Reason: fmt.Sprintf("No W-2 of %s is in Documents: a dependent care account is offered by an employer.", e.Name(person))}
		it.Words = "No employer account"
		return nil
	}
	it.Card.Deadline = e.Deadline(Day(yr-1, time.December, 31), fmt.Sprintf("at open enrollment, before %d starts", yr))
	care := careCosts(&st.In)
	already := Dollars(careBenefits(&st.In))
	room := max(0, min(lim.Dollars, Dollars(care))-already)
	tooLate := careTooLate(e)
	top := room
	if tooLate || care == 0 {
		top = 0
	}
	it.Max = top
	asked := top
	if p.Amount != nil {
		asked = *p.Amount
	} else if top > 0 {
		it.Card.Start = "We started at all the room: the limit or your care costs, whichever is less. Slide to change."
	}
	amount := int64(0)
	if top > 0 {
		amount = Clamp(it, asked, top, "from the care costs in Details and the W-2s' box 10")
	}
	it.Amount = amount
	ctl := engine.Control{ID: "amount", Kind: "amount", Label: fmt.Sprintf("Dependent care account money for %d", yr), Value: amount, Min: 0, Max: top}
	if top > 0 {
		ctl.QuickPicks = []engine.QuickPick{{Label: "All the room", Amount: top}}
		label := "all the room: the limit"
		if Dollars(care) < lim.Dollars {
			label = "all the room: your care costs"
		}
		it.Stops = append(it.Stops, engine.Stop{Amount: top, Label: label, Kind: "room"})
	}
	it.Card.Controls = []engine.Control{ctl}
	mfs := ""
	if e.Status == "mfs" {
		mfs = ", married filing separately"
	}
	it.Card.Room = fmt.Sprintf("Room: %s limit for %d%s − %s already on the W-2s (box 10) = %s, up to the care costs in Details (%s).",
		lim.Words(), yr, mfs, Money(already), Money(max(0, lim.Dollars-already)), Money(Dollars(care)))
	switch {
	case care == 0:
		it.Card.Fit = engine.Fit{State: "doesntFit", Reason: noCareWords(e)}
	case tooLate:
		it.Card.Fit = engine.Fit{State: "tooLate", Reason: TooLateWords(e, "dependent care account money is chosen at open enrollment, before the year starts")}
	case room <= 0:
		it.Card.Fit = engine.Fit{State: "doesntFit", Reason: fmt.Sprintf("The W-2s already show %s of dependent care benefits (box 10): the %d limit or your care costs, whichever is less.", Money(already), yr)}
	default:
		it.Card.Fit = engine.Fit{State: "fits"}
	}
	it.Words = "Dependent care account " + Money(amount)
	switch {
	case tooLate:
		it.Card.How = fmt.Sprintf("Open enrollment for %d has passed. At open enrollment for %d, ask %s about its dependent care account; a change during the year needs a qualifying event, such as a birth or a new job.", yr, yr+1, w.Employer)
	default:
		it.Card.How = fmt.Sprintf("At open enrollment, before %d starts, choose %s for the dependent care account at %s; then send it the care bills to be paid back.", yr, Money(amount), w.Employer)
	}

	// the move: out of boxes 1, 3 and 5, into box 10, with the Social
	// Security and Medicare tax it saves
	if amount > 0 {
		idx := st.W2Index(w.ID)
		if idx < 0 {
			return fmt.Errorf("strategies: %s is not in the return", w.Label)
		}
		x := &st.In.W2s[idx]
		cents := amount * 100
		r := careRatesFor(e)
		box5 := max(0, x.MedicareWages.Cents-cents)
		box3 := min(x.SSWages.Cents, box5)
		dSS := -r.ss.Mul(min(x.SSWages.Cents, r.base) - min(box3, r.base))
		dMed := -r.medicare.Mul(x.MedicareWages.Cents-box5) - (r.addl.Mul(max(0, x.MedicareWages.Cents-r.addlFrom)) - r.addl.Mul(max(0, box5-r.addlFrom)))
		dBox1 := -min(cents, x.Wages.Cents)
		dBox3 := box3 - x.SSWages.Cents
		dBox5 := box5 - x.MedicareWages.Cents
		AddCents(&x.Wages, dBox1, it)
		AddCents(&x.SSWages, dBox3, it)
		AddCents(&x.MedicareWages, dBox5, it)
		AddCents(&x.SSTax, max(dSS, -x.SSTax.Cents), it)
		AddCents(&x.MedicareTax, max(dMed, -x.MedicareTax.Cents), it)
		AddCents(&x.DependentCare, cents, it)
		it.Payroll = append(it.Payroll, PayrollEffect{Document: w.ID, Person: person, Employer: w.Employer,
			Change: withholding.Change{Kind: withholding.KindDependentCare, Amount: cents},
			Delta:  withholding.Delta{BeforeTax: cents, SocialSecurityTax: dSS, MedicareTax: dMed, TakeHome: -cents - dSS - dMed},
			Box1:   dBox1, Box3: dBox3, Box5: dBox5})
	}
	planned := asked
	it.Follow = func(fe *Env) engine.FollowItem { return s18Follow(fe, person, w, planned) }
	it.Finish = s18Finish
	return nil
}

// s18Details are the five Details parts.
func s18Details(e *Env, it *Item, lim Limit) {
	d := &it.Card.Details
	d.WhatHappens = fmt.Sprintf("The employer takes the money out of pay before tax and pays it back for care bills. It is left out of W-2 boxes 1, 3 and 5 and shows in box 10. Form 2441 Part III keeps it tax-free up to %s and the care costs, and the child and dependent care credit then counts only the care costs the account didn't pay.", lim.Words())
	d.MoneyMoves = "The money comes out of every paycheck of the year, before income tax, Social Security and Medicare tax. SerieX keeps federal withholding as it is (there is no pay stub for the year yet), so the income tax saved shows at filing and the Social Security and Medicare tax saved shows in take-home pay. The credit it replaces would show at filing."
	d.Watch = "Money not spent on care by the plan's deadline is lost, unless the plan has a grace period. A change during the year needs a qualifying event, such as a birth or a new job. The account and the credit can't count the same care costs, and both spouses' accounts share one household limit."
	d.WorthItWhen = "Your tax rate plus 7.65% for Social Security and Medicare is more than the credit rate on the same costs (from 2026 the credit is 50% down to 20% of the costs, by income)."
	if e.Year <= 2025 {
		d.WorthItWhen = "Your tax rate plus 7.65% for Social Security and Medicare is more than the credit rate on the same costs (35% down to 20% of the costs in 2025, by income)."
	}
	d.Rules = []engine.RuleLink{
		lim.Rule(fmt.Sprintf("Dependent care benefits kept tax-free: up to %s for %d (half for married filing separately), and not more than the care costs or the lower earned income of a couple", lim.Words(), e.Year), e.Checked),
	}
	if e.Year >= 2026 {
		d.Rules = append(d.Rules, engine.RuleLink{Text: "From 2026 the credit is 50% of the costs, down 1 point for each $2,000 of income over $15,000 to 35%, then down to 20% above $75,000 ($150,000 joint)",
			Source: "Public Law 119-21, sec. 70405 (Internal Revenue Code 21(a)(2)); 2026 Instructions for Form 2441 (IRS draft)", URL: "https://www.congress.gov/119/plaws/publ21/PLAW-119publ21.pdf", Checked: e.Checked})
	}
	d.Rules = append(d.Rules, engine.RuleLink{Text: "Benefits from the account lower the costs the credit can use (Form 2441 lines 27 to 31)",
		Source: fmt.Sprintf("%d Form 2441, Part III", min(e.Year, 2026)), URL: map[bool]string{true: "https://www.irs.gov/pub/irs-prior/f2441--2025.pdf", false: "https://www.irs.gov/pub/irs-dft/f2441--dft.pdf"}[e.Year <= 2025], Checked: e.Checked})
}

// s18Finish weighs the account against the credit, from the calculator: the
// income tax it saves before credits, and the credit it takes away.
func s18Finish(f *Finished) error {
	c := f.Card
	it := f.Item
	if f.After == nil || it.Amount <= 0 {
		return nil
	}
	creditBefore := Line(f.Before, "f1040s3", "2")
	creditAfter := Line(f.After, "f1040s3", "2")
	lost := creditBefore - creditAfter
	saved := TotalTax(f.Before) - TotalTax(f.After) + lost // before the credit
	var fica int64
	for _, p := range it.Payroll {
		fica -= p.Delta.SocialSecurityTax + p.Delta.MedicareTax
	}
	words := fmt.Sprintf("The account saves %s of income tax", Money(saved))
	if lost > 0 {
		words += fmt.Sprintf(", but the child and dependent care credit falls by %s (from %s to %s), because Form 2441 counts only the care costs the account didn't pay", Money(lost), Money(creditBefore), Money(creditAfter))
	}
	words += "."
	if fica > 0 {
		words += fmt.Sprintf(" It also saves about %s of Social Security and Medicare tax, in take-home pay.", Money(Dollars(fica)))
	}
	if d := TotalTax(f.After) - TotalTax(f.Before); d > 0 {
		words += fmt.Sprintf(" For income tax alone the credit is worth %s more here", Money(d))
		switch net := Dollars(fica) - d; {
		case net > 0:
			words += fmt.Sprintf("; with the Social Security and Medicare tax saved, the account still comes out about %s ahead.", Money(net))
		case net < 0:
			words += fmt.Sprintf(", even after the Social Security and Medicare tax saved: the credit comes out about %s ahead.", Money(-net))
		default:
			words += "; with the Social Security and Medicare tax saved, the two come out about even."
		}
	}
	c.Compare = words + " " + c.Compare
	return nil
}

// s18Follow compares the planned money with the W-2's box 10 as it is now.
func s18Follow(e *Env, person string, w W2Doc, planned int64) engine.FollowItem {
	fi := engine.FollowItem{Title: "Dependent care account", Planned: planned, State: "open"}
	for _, x := range e.W2s(person) {
		if x.ID != w.ID {
			continue
		}
		fi.Actual = Dollars(int64(x.Body.DependentCare))
		head := fmt.Sprintf("Dependent care account: planned %s · %s W-2 box 10 shows %s", Money(planned), e.Possessive(person), Money(fi.Actual))
		if x.Estimate || x.Body.Status == model.StatusExpected {
			fi.Words = head + " · check box 10 when the real W-2 comes"
			return fi
		}
		var mark string
		fi.State, mark = FollowState(planned, fi.Actual)
		fi.Words = head + " · " + mark
		return fi
	}
	fi.Words = fmt.Sprintf("Dependent care account: planned %s · %s W-2 from %s isn't in the return any more", Money(planned), e.Possessive(person), w.Employer)
	return fi
}

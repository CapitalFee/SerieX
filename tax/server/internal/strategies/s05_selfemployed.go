package strategies

import (
	"encoding/json"
	"fmt"
	"time"

	"seriextax/internal/calc"
	"seriextax/internal/engine"
	"seriextax/internal/model"
)

// S05 · Self-employed retirement plan (a SEP-IRA or a solo 401(k)), per
// filer with net profit from self-employment (final-ux 6).
//
// Params (whole dollars):
//
//	{"person": "taxpayer", "plan": "sep", "amount": 20000}
//
// The keys:
//   - person: whose business profit backs the plan; empty takes the first
//     filer with profit.
//   - plan: "sep" (default) or "solo401k".
//   - amount: the contribution for the year; missing starts at all the room.
//     Lowered to the room left when the papers change.
//
// Room is the calculator's own Publication 560 worksheet (calc.SERetirement
// Limits: the most a SEP or a solo 401(k) can take, from net earnings, at
// most the annual additions limit) less what was already put in and what
// the cards above put in. The move lowers Schedule 1 line 16: it saves income
// tax only, because Schedule SE is figured before it.
type s05Params struct {
	Person string `json:"person,omitempty"`
	Plan   string `json:"plan,omitempty"`
	Amount *int64 `json:"amount,omitempty"`
}

func init() {
	Register(Def{
		Type:      "s05",
		Title:     "Self-employed retirement plan (SEP-IRA or solo 401(k))",
		Search:    []string{"sep", "sep-ira", "solo 401k", "solo 401(k)", "self-employed", "business", "schedule c", "retirement"},
		Optimizer: true,
		Offers:    s05Offers,
		Apply:     s05Apply,
	})
}

func seLimit(e *Env, p string) (calc.SERetirementLimit, bool) {
	for _, l := range calc.SERetirementLimits(e.Calc()) {
		if l.Owner == owner(p) {
			return l, true
		}
	}
	return calc.SERetirementLimit{}, false
}

func planWords(plan string) string {
	if plan == "solo401k" {
		return "solo 401(k)"
	}
	return "SEP-IRA"
}

func s05Offers(e *Env) []Offer {
	var out []Offer
	for _, p := range e.Persons() {
		l, ok := seLimit(e, p)
		if !ok {
			continue
		}
		o := Offer{Person: p, Title: fmt.Sprintf("Put money in %s self-employed retirement plan", e.Possessive(p)), Params: s05Params{Person: p}, Fit: "fits", FilingTime: true,
			Words: []string{"self-employed plan"}}
		switch {
		case e.Today.After(e.FileDate()):
			o.Fit, o.Why = "tooLate", TooLateWords(e, fmt.Sprintf("the %d return's due date (%s) passed", e.Year, DateWords(e.FileDate())))
		case max(l.SEPMax, l.Solo401kMax)-l.Contributed <= 0:
			o.Fit, o.Why = "doesntFit", fmt.Sprintf("%s already put in %s, all the room net earnings of %s allow.", CapFirst(e.Name(p)), Money(l.Contributed), Money(l.NetEarnings))
		}
		out = append(out, o)
	}
	if out == nil {
		out = append(out, Offer{Title: "Self-employed retirement plan", Fit: "doesntFit",
			Why: "No profit from self-employment (Schedule C) is on the return, so there's no self-employed plan room."})
	}
	return out
}

func s05Apply(st *Stack, it *Item) error {
	e := st.Env
	var p s05Params
	if err := DecodeParams(it, &p); err != nil {
		return err
	}
	if err := AmountParam(it, "amount", p.Amount); err != nil {
		return err
	}
	switch p.Plan {
	case "", "sep", "solo401k":
	default:
		return InvalidParam(it, "plan", "choose \"sep\" or \"solo401k\".")
	}
	def := ""
	for _, o := range s05Offers(e) {
		if o.Person != "" {
			def = o.Person
			break
		}
	}
	person, err := PersonParam(st, it, p.Person, def)
	if err != nil {
		return err
	}
	plan := p.Plan
	if plan == "" {
		plan = "sep"
	}
	whose := e.Possessive(person)
	it.Main, it.Card.Person, it.Card.FilingTime = "amount", person, true
	it.WithAmount = func(x int64) json.RawMessage { q := p; q.Amount = &x; return Encode(q) }
	it.Card.Title = fmt.Sprintf("Put money in %s self-employed retirement plan", whose)
	it.Card.Description = fmt.Sprintf("A simplified employee pension (SEP-IRA) or a solo 401(k) for %s business: the money is deducted on Schedule 1 line 16.", whose)
	it.Short = whose + " " + planWords(plan)
	due := e.FileDate()
	it.Card.Deadline = e.Deadline(due, "the return's due date (a SEP can wait until an extended due date; plan set-up rules vary)")
	l, ok := seLimit(e, person)
	tooLate := e.Today.After(due)
	used := st.Used("se:" + person)
	maxOf := func(pl string) int64 {
		if pl == "solo401k" {
			return max(0, l.Solo401kMax-l.Contributed-used)
		}
		return max(0, l.SEPMax-l.Contributed-used)
	}
	top := maxOf(plan)
	if !ok || tooLate {
		top = 0
	}
	it.Max = top
	asked := top
	if p.Amount != nil {
		asked = *p.Amount
	} else if top > 0 {
		it.Card.Start = "We started at all the room. Slide to change."
	}
	amount := int64(0)
	if top > 0 {
		amount = Clamp(it, asked, top, "from the Schedule C profit and the contributions in Details")
	}
	it.Amount = amount
	st.Use("se:"+person, amount)
	ctl := engine.Control{ID: "amount", Kind: "amount", Label: fmt.Sprintf("Put in for %d", e.Year), Value: amount, Min: 0, Max: top}
	if top > 0 {
		ctl.QuickPicks = []engine.QuickPick{{Label: "All the room", Amount: top}}
		it.Stops = append(it.Stops, engine.Stop{Amount: top, Label: "all the room", Kind: "room"})
	}
	planCtl := engine.Control{ID: "plan", Kind: "choice", Label: "Plan", Text: plan, Options: []engine.Option{
		{Value: "sep", Label: "SEP-IRA", Words: fmt.Sprintf("Up to %s: 20%% of net earnings, set up and funded by the due date.", Money(maxOf("sep")))},
		{Value: "solo401k", Label: "Solo 401(k)", Words: fmt.Sprintf("Up to %s: the employee part plus 20%% of net earnings; the plan is usually set up by Dec 31.", Money(maxOf("solo401k")))},
	}}
	it.Card.Controls = []engine.Control{ctl, planCtl}
	if ok {
		it.Card.Room = fmt.Sprintf("Room: %s for a %s from net earnings of %s (profit less half the self-employment tax), at most %s in all for %d; %s already put in.",
			Money(maxOf(plan)+l.Contributed+used), planWords(plan), Money(l.NetEarnings), e.Amounts.AnnualAdditions.Words(), e.Year, Money(l.Contributed+used))
	}
	switch {
	case tooLate:
		it.Card.Fit = engine.Fit{State: "tooLate", Reason: TooLateWords(e, fmt.Sprintf("the %d return's due date (%s) passed", e.Year, DateWords(due)))}
	case !ok:
		it.Card.Fit = engine.Fit{State: "doesntFit", Reason: fmt.Sprintf("No profit from self-employment (Schedule C) for %s is on the return, so there's no self-employed plan room.", e.Name(person))}
	case top <= 0:
		it.Card.Fit = engine.Fit{State: "doesntFit", Reason: fmt.Sprintf("%s already put in all the room net earnings of %s allow.", CapFirst(e.Name(person)), Money(l.NetEarnings))}
	default:
		it.Card.Fit = engine.Fit{State: "fits"}
	}
	it.Card.How = fmt.Sprintf("Open a %s at a bank or brokerage if %s has none, and put in %s for %d by %s.", planWords(plan), e.Name(person), Money(amount), e.Year, DateWords(due))
	it.Words = fmt.Sprintf("%s %s", planWords(plan), Money(amount))
	if amount > 0 {
		it.Cash = []engine.CashNeed{CashNeed(amount, due)}
		st.In.SelfEmployment.Retirement = append(st.In.SelfEmployment.Retirement, calc.SERetirementContribution{Owner: owner(person), Plan: plan,
			Amount: calc.Amount{Cents: amount * 100, Src: it.Src()}})
	}
	d := &it.Card.Details
	d.WhatHappens = "The contribution is deducted on Schedule 1 line 16, which lowers adjusted gross income and the tax figured from it."
	d.MoneyMoves = fmt.Sprintf("It saves income tax only: self-employment tax stays the same, because Schedule SE is figured on the profit before this deduction. The money comes from savings by %s.", DateWords(due))
	d.Watch = "A SEP must give employees the same share of pay as the owner. A solo 401(k) is only for a business with no employees other than a spouse, and its employee part counts toward the same yearly limit as a 401(k) at a job."
	d.WorthItWhen = "The business made a profit and you can leave the money until age 59½."
	d.Rules = []engine.RuleLink{
		e.Amounts.AnnualAdditions.Rule(fmt.Sprintf("Contributions for one person are at most %s for %d (Internal Revenue Code 415(c))", e.Amounts.AnnualAdditions.Words(), e.Year), e.Checked),
		e.Amounts.Deferral.Rule(fmt.Sprintf("A solo 401(k)'s employee part shares the %s elective deferral limit with any job's plan", e.Amounts.Deferral.Words()), e.Checked),
		{Text: "The most a self-employed person can deduct: the Deduction Worksheet for Self-Employed (net earnings less half the self-employment tax, times 20% for a 25% plan)",
			Source: "Publication 560 (2025), Retirement Plans for Small Business, chapter 5", URL: "https://www.irs.gov/pub/irs-prior/p560--2025.pdf", Checked: e.Checked},
	}
	it.DidIt = seDidIt(e, person, plan, due)
	planned := asked
	full := ok && l.Contributed > 0 && max(l.SEPMax, l.Solo401kMax)-l.Contributed <= 0 // what Details show put in used up the room
	it.Follow = func(fe *Env) engine.FollowItem {
		return contributionFollow(fe, it.DidIt, "Self-employed retirement plan", person, planned, due, full, l.Contributed)
	}
	return nil
}

// seDidIt writes a self-employed plan contribution into the adjustments section.
func seDidIt(e *Env, person, plan string, due time.Time) *DidItWrite {
	return &DidItWrite{
		Section: model.SectionAdjustments,
		From:    Day(e.Year, time.January, 1),
		To:      e.ExtendedDate(),
		What: func(amount int64) string {
			return fmt.Sprintf("%s into %s %s for %d", Money(amount), e.Possessive(person), planWords(plan), e.Year)
		},
		Add: func(e *Env, saved json.RawMessage, amount int64, date time.Time, note string) (any, error) {
			var s model.Adjustments
			if err := decodeSection(saved, &s, "adjustments"); err != nil {
				return nil, err
			}
			s.SelfEmployedRetirement = append(s.SelfEmployedRetirement, model.SERetirement{Person: person, Plan: plan, Date: date.Format(time.DateOnly),
				Amount: model.Cents(amount * 100), Note: note})
			return fillAdjustments(s), nil
		},
		Find: func(e *Env, match func(string) bool) (time.Time, int64, bool) {
			var at time.Time
			var cents int64
			found := false
			for _, c := range e.Data().Sections.Adjustments.SelfEmployedRetirement {
				if c.Person == person && match(c.Note) {
					_, at, _ = FromPlan(c.Note)
					cents += int64(c.Amount)
					found = true
				}
			}
			return at, Dollars(cents), found
		},
	}
}

// fillAdjustments gives the adjustments section's lists their empty values,
// as the model saves them.
func fillAdjustments(s model.Adjustments) model.Adjustments {
	if s.Educator == nil {
		s.Educator = []model.PersonAmount{}
	}
	if s.AlimonyPaid == nil {
		s.AlimonyPaid = []model.AlimonyPayment{}
	}
	if s.Other == nil {
		s.Other = []model.AdjustmentItem{}
	}
	if s.CarLoans == nil {
		s.CarLoans = []model.CarLoan{}
	}
	return s
}

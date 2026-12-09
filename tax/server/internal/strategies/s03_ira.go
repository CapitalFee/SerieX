package strategies

import (
	"encoding/json"
	"fmt"
	"time"

	"seriextax/internal/calc"
	"seriextax/internal/engine"
	"seriextax/internal/model"
)

// S03 · Put money in a traditional IRA, per person (final-ux 6).
//
// Params (whole dollars):
//
//	{"person": "spouse", "amount": 8600}
//
// The keys:
//   - person: whose IRA; empty takes the first filer with room.
//   - amount: the contribution for the year; missing starts at the part that
//     can be deducted (or the limit when all of it can). Lowered to the room
//     left (the limit less what Details already shows for the year).
//
// The move adds a traditional IRA contribution: the calculator deducts what
// the income limits allow on Schedule 1 line 20 and records the rest on Form
// 8606 as after-tax money. The money can go in until the filing deadline
// (Apr 15 of the next year), so "Did it? Add to my return" writes the dated
// contribution into Details (ira section).
type s03Params struct {
	Person string `json:"person,omitempty"`
	Amount *int64 `json:"amount,omitempty"`
}

func init() {
	Register(Def{
		Type:      "s03",
		Title:     "Put money in a traditional IRA",
		Search:    []string{"ira", "traditional ira", "individual retirement account", "retirement", "deduction", "8606"},
		Optimizer: true,
		Offers:    s03Offers,
		Apply:     s03Apply,
	})
}

// s03Facts is one person's IRA room and deduction limit.
type s03Facts struct {
	limit      int64 // the year's limit for the person (with the catch-up at 50 or older)
	already    int64 // contributions for the year (traditional and Roth) so far
	comp       int64 // compensation that can back a contribution (pay, and a spouse's on a joint return)
	room       int64
	magi       int64 // income for the deduction limit (estimate before the moves above)
	deductible int64 // the most that can be deducted at that income
	covered    bool  // the person has a workplace plan
	spouseCov  bool  // the other spouse has one
	phase      *Phase
	why        string // why the deduction is smaller, in numbers
}

func coveredAtWork(in *calc.Input, p string) bool {
	for _, w := range in.W2s {
		if w.RetirementPlan && (w.Owner == owner(p) || (w.Owner == "" && p == model.PersonTaxpayer)) {
			return true
		}
	}
	if p == model.PersonSpouse && in.Spouse != nil {
		return in.Spouse.CoveredByPlan
	}
	return p == model.PersonTaxpayer && in.Taxpayer.CoveredByPlan
}

func wagesOf(in *calc.Input, p string) int64 {
	var c int64
	for _, w := range in.W2s {
		if w.Owner == owner(p) || (w.Owner == "" && p == model.PersonTaxpayer) {
			c += w.Wages.Cents
		}
	}
	return c
}

// allWages is W-2 box 1 of everyone on the return (cents).
func allWages(in *calc.Input) int64 {
	var c int64
	for _, w := range in.W2s {
		c += w.Wages.Cents
	}
	return c
}

func iraContributed(in *calc.Input, p string) int64 {
	var c int64
	for _, x := range in.Adjustments.IRA {
		if x.Owner == owner(p) || (x.Owner == "" && p == model.PersonTaxpayer) {
			c += x.Traditional.Cents + x.Roth.Cents
		}
	}
	return c
}

func s03Room(e *Env, in *calc.Input, p string) s03Facts {
	am := e.Amounts
	f := s03Facts{limit: am.IRA.Dollars}
	if e.Age(p) >= 50 {
		f.limit += am.IRACatchUp.Dollars
	}
	f.already = Dollars(iraContributed(in, p))
	// compensation: the person's pay and net earnings from self-employment;
	// on a joint return a spouse with less may use the couple's
	// (Internal Revenue Code 219(c))
	f.comp = Dollars(wagesOf(in, p)) + seEarnings(e, p)
	if e.Joint() {
		other := model.PersonSpouse
		if p == model.PersonSpouse {
			other = model.PersonTaxpayer
		}
		f.comp += max(0, Dollars(wagesOf(in, other))+seEarnings(e, other)-Dollars(iraContributed(in, other)))
	}
	f.room = max(0, min(f.limit, f.comp)-f.already)
	// income for the deduction limit: adjusted gross income without the IRA
	// and student loan deductions, less the pay the cards above set aside
	c := e.Calc()
	f.magi = c.Summary.AGI + Line(c, "f1040s1", "20") + Line(c, "f1040s1", "21") + Dollars(allWages(in)-allWages(&e.Run.Input))
	f.covered = coveredAtWork(in, p)
	if e.Joint() {
		f.spouseCov = coveredAtWork(in, otherOf(p))
	}
	switch {
	case e.Status == "mfs" && (f.covered || coveredAtWork(in, otherOf(p))):
		f.phase = &am.IRAMFS
	case (e.Status == "mfj" || e.Status == "qss") && f.covered:
		f.phase = &am.IRACoveredJoint
	case e.Status == "mfj" && f.spouseCov:
		f.phase = &am.IRASpouseCovered
	case f.covered:
		f.phase = &am.IRACoveredSingle
	}
	f.deductible = f.limit
	if f.phase != nil {
		l6 := f.phase.End() - f.magi
		switch {
		case l6 <= 0:
			f.deductible = 0
		case l6 < f.phase.Width:
			d := (l6*f.limit + f.phase.Width*10 - 1) / (f.phase.Width * 10) * 10
			f.deductible = max(d, 200)
		}
		who := ""
		switch {
		case f.covered && f.spouseCov:
			who = "both of you have a workplace plan"
		case f.covered:
			who = e.Name(p) + " " + has(e, p) + " a workplace plan"
		default:
			who = e.Name(otherOf(p)) + " " + has(e, otherOf(p)) + " a workplace plan"
		}
		if f.deductible == 0 {
			f.why = fmt.Sprintf("No deduction at your income: %s and your income is over %s.", who, Money(f.phase.End()))
		} else if f.deductible < f.limit {
			f.why = fmt.Sprintf("Only %s can be deducted: %s, and the deduction shrinks between %s and %s of income.", Money(f.deductible), who, Money(f.phase.Start), Money(f.phase.End()))
		}
	}
	return f
}

func otherOf(p string) string {
	if p == model.PersonSpouse {
		return model.PersonTaxpayer
	}
	return model.PersonSpouse
}

// seEarnings is a filer's net earnings from self-employment on the start run
// (Publication 560 worksheet step 3), 0 without a business.
func seEarnings(e *Env, p string) int64 {
	for _, l := range calc.SERetirementLimits(e.Calc()) {
		if l.Owner == owner(p) {
			return max(0, l.NetEarnings)
		}
	}
	return 0
}

// rothWords says whether a Roth IRA is allowed at the income.
func rothWords(e *Env, magi int64) string {
	ph := e.Amounts.RothSingle
	switch e.Status {
	case "mfj", "qss":
		ph = e.Amounts.RothJoint
	case "mfs":
		ph = e.Amounts.RothMFS
	}
	switch {
	case magi < ph.Start:
		return fmt.Sprintf("A Roth IRA is allowed; it starts to shrink %s above your income.", Money(ph.Start-magi))
	case magi < ph.End():
		return fmt.Sprintf("A Roth IRA is allowed, but less than the full amount: the limit shrinks between %s and %s.", Money(ph.Start), Money(ph.End()))
	}
	return fmt.Sprintf("A Roth IRA isn't allowed either: your income is over %s.", Money(ph.End()))
}

func s03Offers(e *Env) []Offer {
	var out []Offer
	for _, p := range e.Persons() {
		f := s03Room(e, &e.Run.Input, p)
		o := Offer{Person: p, Title: fmt.Sprintf("Put money in %s traditional IRA", e.Possessive(p)), Params: s03Params{Person: p}, Fit: "fits", FilingTime: true}
		switch {
		case e.Today.After(e.FileDate()):
			o.Fit, o.Why = "tooLate", TooLateWords(e, fmt.Sprintf("IRA money for %d could go in until %s", e.Year, DateWords(e.FileDate())))
		case f.comp <= 0:
			o.Fit, o.Why = "doesntFit", fmt.Sprintf("An IRA contribution needs pay from work, and %s %d shows none.", e.Possessive(p), e.Year)
		case f.room <= 0:
			o.Fit, o.Why = "doesntFit", fmt.Sprintf("%s already put in %s, the %d limit.", CapFirst(e.Name(p)), Money(f.already), e.Year)
		case f.deductible == 0:
			o.Fit, o.Why = "doesntFit", f.why+" "+rothWords(e, f.magi)
		}
		out = append(out, o)
	}
	return out
}

func s03Apply(st *Stack, it *Item) error {
	e := st.Env
	var p s03Params
	if err := DecodeParams(it, &p); err != nil {
		return err
	}
	if err := AmountParam(it, "amount", p.Amount); err != nil {
		return err
	}
	person, err := PersonParam(st, it, p.Person, "")
	if err != nil {
		return err
	}
	whose := e.Possessive(person)
	it.Main, it.Card.Person, it.Card.FilingTime = "amount", person, true
	it.WithAmount = func(x int64) json.RawMessage { q := p; q.Amount = &x; return Encode(q) }
	it.Card.Title = fmt.Sprintf("Put money in %s traditional IRA", whose)
	it.Card.Description = fmt.Sprintf("Money put in %s traditional IRA for %d, until the filing deadline, is deducted when the income limits allow.", whose, e.Year)
	it.Short = whose + " IRA"
	f := s03Room(e, &st.In, person)
	due := e.FileDate()
	it.Card.Deadline = e.Deadline(due, "the filing deadline (an extension doesn't add time)")
	tooLate := e.Today.After(due)
	top := f.room
	if tooLate {
		top = 0
	}
	it.Max = top
	start := top
	startWords := "We started at the limit. Slide to change."
	if f.deductible > 0 && f.deductible < top {
		start = f.deductible
		startWords = "We started at the part that can be deducted. Slide to change."
	}
	asked := start
	if p.Amount != nil {
		asked = *p.Amount
	} else if !tooLate {
		it.Card.Start = startWords
	}
	amount := int64(0)
	if !tooLate {
		amount = Clamp(it, asked, top, "from the IRA contributions in Details")
	}
	it.Amount = amount
	ctl := engine.Control{ID: "amount", Kind: "amount", Label: fmt.Sprintf("Traditional IRA money for %d", e.Year), Value: amount, Min: 0, Max: top}
	if top > 0 {
		ctl.QuickPicks = append(ctl.QuickPicks, engine.QuickPick{Label: "The limit", Amount: top})
		it.Stops = append(it.Stops, engine.Stop{Amount: top, Label: "the limit", Kind: "all"})
		it.Edges = append(it.Edges, Edge{Label: "the deductible part", Kind: "room", Holds: func(x int64, at, zero *calc.Result) bool {
			return Line(at, "f1040s1", "20")-Line(zero, "f1040s1", "20") >= x
		}})
	}
	it.Card.Controls = []engine.Control{ctl}
	lim := e.Amounts.IRA.Words()
	room := fmt.Sprintf("Room: %s limit", lim)
	if e.Age(person) >= 50 {
		room += fmt.Sprintf(" + %s at 50 or older", e.Amounts.IRACatchUp.Words())
	}
	room += fmt.Sprintf(" − %s already = %s for %d.", Money(f.already), Money(f.room), e.Year)
	if f.comp < f.limit {
		room += fmt.Sprintf(" It can't be more than the pay from work that backs it (%s).", Money(f.comp))
	}
	if f.why != "" {
		room += " " + f.why
		if f.deductible == 0 {
			room += " " + rothWords(e, f.magi)
		}
	}
	it.Card.Room = room
	switch {
	case tooLate:
		it.Card.Fit = engine.Fit{State: "tooLate", Reason: TooLateWords(e, fmt.Sprintf("IRA money for %d could go in until %s", e.Year, DateWords(due)))}
	case f.comp <= 0:
		it.Card.Fit = engine.Fit{State: "doesntFit", Reason: fmt.Sprintf("An IRA contribution needs pay from work, and %s %d shows none.", whose, e.Year)}
	case top <= 0:
		it.Card.Fit = engine.Fit{State: "doesntFit", Reason: fmt.Sprintf("%s already put in %s, the %d limit.", CapFirst(e.Name(person)), Money(f.already), e.Year)}
	case f.deductible == 0 && st.IRAPayouts(person) > 0:
		it.Card.Fit = engine.Fit{State: "fits", Reason: f.why + fmt.Sprintf(" The money still counts as after-tax money, which makes part of %s IRA payout this year tax-free (Form 8606).", whose)}
	case f.deductible == 0:
		it.Card.Fit = engine.Fit{State: "doesntFit", Reason: f.why + " " + rothWords(e, f.magi)}
	default:
		it.Card.Fit = engine.Fit{State: "fits"}
	}
	it.Card.How = fmt.Sprintf("Put %s into %s traditional IRA at the bank or brokerage, marked as a contribution for %d, by %s.", Money(amount), whose, e.Year, DateWords(due))
	it.Words = "Traditional IRA " + Money(amount)
	valueWords := ""
	if amount > 0 {
		it.Cash = []engine.CashNeed{CashNeed(amount, due)}
		st.In.Adjustments.IRA = append(st.In.Adjustments.IRA, calc.IRAContribution{Owner: owner(person), Traditional: calc.Amount{Cents: amount * 100, Src: it.Src()}})
		if f.deductible < amount {
			valueWords = st.IRAYearEndValue(it, person)
		}
	}
	d := &it.Card.Details
	d.WhatHappens = "The contribution is deducted on Schedule 1 line 20 as far as the income limits allow. Any part that can't be deducted stays in the IRA as after-tax money, recorded on Form 8606, so it isn't taxed again when it comes out."
	d.MoneyMoves = fmt.Sprintf("The money comes from savings by %s, not from paychecks, so take-home pay doesn't change. The tax saved shows at filing.", DateWords(due))
	d.Watch = "Keep every Form 8606 with your records: it tracks the after-tax money. When little or nothing can be deducted, a Roth IRA may be the better home for the money, if your income allows one."
	if valueWords != "" {
		d.Watch += " " + valueWords
	}
	d.WorthItWhen = "You can leave the money until age 59½."
	d.Rules = []engine.RuleLink{
		e.Amounts.IRA.Rule(fmt.Sprintf("IRA limit %s for %d, plus %s at 50 or older (traditional and Roth together)", e.Amounts.IRA.Words(), e.Year, e.Amounts.IRACatchUp.Words()), e.Checked),
		e.Amounts.IRACoveredJoint.Rule(fmt.Sprintf("The deduction shrinks for people with a workplace plan: joint return, the person covered %s to %s; only the spouse covered %s to %s; single %s to %s",
			Money(e.Amounts.IRACoveredJoint.Start), Money(e.Amounts.IRACoveredJoint.End()), Money(e.Amounts.IRASpouseCovered.Start), Money(e.Amounts.IRASpouseCovered.End()),
			Money(e.Amounts.IRACoveredSingle.Start), Money(e.Amounts.IRACoveredSingle.End())), e.Checked),
		e.Amounts.RothJoint.Rule(fmt.Sprintf("Roth IRA contributions shrink from %s (joint) and %s (single)", Money(e.Amounts.RothJoint.Start), Money(e.Amounts.RothSingle.Start)), e.Checked),
	}
	it.DidIt = iraDidIt(e, person, due)
	planned := asked
	full := f.comp > 0 && f.room <= 0 && f.already > 0 // what was put in used up the room
	it.Follow = func(fe *Env) engine.FollowItem {
		return contributionFollow(fe, it.DidIt, "IRA", person, planned, due, full, f.already)
	}
	return nil
}

// iraDidIt writes a traditional IRA contribution into the ira section.
func iraDidIt(e *Env, person string, due time.Time) *DidItWrite {
	return &DidItWrite{
		Section: model.SectionIRA,
		From:    Day(e.Year, time.January, 1),
		To:      due,
		What: func(amount int64) string {
			return fmt.Sprintf("%s into %s traditional IRA for %d", Money(amount), e.Possessive(person), e.Year)
		},
		Add: func(e *Env, saved json.RawMessage, amount int64, date time.Time, note string) (any, error) {
			var s model.IRA
			if err := decodeSection(saved, &s, "IRA"); err != nil {
				return nil, err
			}
			i := personIndex(s.People, func(x model.IRAPerson) string { return x.Person }, person)
			if i < 0 {
				s.People = append(s.People, model.IRAPerson{Person: person, Contributions: []model.IRAContribution{}})
				i = len(s.People) - 1
			}
			s.People[i].Contributions = append(s.People[i].Contributions, model.IRAContribution{Kind: "traditional", Date: date.Format(time.DateOnly),
				Amount: model.Cents(amount * 100), Note: note})
			return s, nil
		},
		Find: func(e *Env, match func(string) bool) (time.Time, int64, bool) {
			var at time.Time
			var cents int64
			found := false
			for _, p := range e.Data().Sections.IRA.People {
				if p.Person != person {
					continue
				}
				for _, c := range p.Contributions {
					if c.Kind == "traditional" && match(c.Note) {
						_, at, _ = FromPlan(c.Note)
						cents += int64(c.Amount)
						found = true
					}
				}
			}
			return at, Dollars(cents), found
		},
	}
}

// contributionFollow follows up a filing-time contribution: done once "Did
// it?" added it, or once what Details show put in for the year (put dollars)
// used up the room (full); open with "Did it? Add to my return" until the
// deadline.
func contributionFollow(e *Env, d *DidItWrite, what, person string, planned int64, due time.Time, full bool, put int64) engine.FollowItem {
	fi := engine.FollowItem{Title: what, Planned: planned, State: "open"}
	label := what
	if e.Name(person) != "you" {
		label = fmt.Sprintf("%s (%s)", what, e.Name(person))
	}
	if at, added, ok := d.Find(e, func(note string) bool { _, _, ok := FromPlan(note); return ok }); ok {
		// once added, the plan's own amount may have been lowered to the room
		// left: the money added is what was planned
		fi.State, fi.Actual = "done", added
		if fi.Planned < added {
			fi.Planned = added
		}
		fi.Words = fmt.Sprintf("%s: planned %s · added %s on %s · done ✓", what, Money(fi.Planned), Money(added), DateWords(at))
		return fi
	}
	if full {
		fi.State, fi.Actual = "done", put
		if fi.Planned == 0 {
			fi.Planned = put
		}
		fi.Words = fmt.Sprintf("%s: Details show %s put in for %d, all the room · done ✓", label, Money(put), e.Year)
		return fi
	}
	if e.Today.After(due) {
		fi.State = "notYet"
		fi.Words = fmt.Sprintf("%s: planned %s · the deadline (%s) passed", label, Money(planned), DateWords(due))
		return fi
	}
	fi.DidIt = true
	fi.Words = fmt.Sprintf("%s: add %s by %s", label, Money(planned), DateWords(due))
	return fi
}

package findings

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"

	"seriextax/internal/calc"
	"seriextax/internal/engine"
	"seriextax/internal/filing"
	"seriextax/internal/model"
	"seriextax/internal/store"
	"seriextax/internal/strategies"
)

// Helpers shared by the groups of track B6b: m_payments.go (M01 to M03),
// r_retirement.go (R01 to R07), c_credits.go (C01 to C09), t_taxes.go (T01 to
// T04), x_forms.go (X01 to X04), l_plans.go (L01, L02) and n_nothing.go
// (N00), each with its _test.go (more_helpers_test.go holds their test
// helpers). They add to the framework of track B6a without changing it.
//
// Button ids of these groups, besides those of buttons.go:
//
//	tryNextYear    open next year's Plan step with target.strategy (and
//	               target.person), offering to start that year when the
//	               household has none yet (L02 "Try it for 2027")
//	markFiled      open "Mark as filed" (D7) of the Print and file step (M03)
//	ok             decide "checked" with its note: the printed text is fine (X01)
//	useCalculated  remove the amount typed over on target.line (X04)
//
// "Try it in a plan" (tryInPlan, R01 and R03) puts the person the card is
// for in target.person, so the Plan step adds that person's card.
//
// Next (Home's "Next for this household") is filled where a title is a
// question (C04) and where the title states a fact rather than the action
// (R01 "put $14,500 more into Harold's 401(k) through payroll", R03, R04,
// M01, M03, C06, C07, a T03 that saves, X04): lower case, no period.
const (
	ButtonTryNextYear = "tryNextYear"
	ButtonMarkFiled   = "markFiled"
	ButtonOK          = "ok"
)

// Help articles these groups open (engine.Target.Topic of a help target).
const (
	HelpForm4547            = "form4547"            // the $1,000 Treasury deposit into a Trump account (C09)
	HelpSeniorDeduction     = "seniorDeduction"     // the extra deduction for people 65 or older, 2025 to 2028 (C05)
	HelpRequiredWithdrawals = "requiredWithdrawals" // required withdrawals from IRAs (R06)
)

// tryInPlanFor is "Try it in a plan" for one person's card of a strategy.
func tryInPlanFor(strategy, person string) engine.FindingButton {
	b := TryInPlan(strategy)
	b.Target.Person = person
	return b
}

// strategyFor is a strategy's card for a person.
func strategyFor(strategy, person string) *engine.Target {
	t := StrategyTarget(strategy)
	t.Person = person
	return t
}

// lineRef is the engine's reference of a line of a calculator form instance:
// "f1040:1e", "f8949#1:p1.row3.a", "f8889@spouse:13".
func lineRef(f *calc.Form, key string) string {
	ref := f.ID
	if f.Copy > 0 {
		ref += "#" + strconv.Itoa(f.Copy)
	}
	if f.Owner != "" {
		ref += "@" + f.Owner
	}
	return ref + ":" + key
}

// ownerForm is the attached instance of a per-person form that belongs to a
// filer (a form with no owner belongs to the taxpayer); nil when the return
// doesn't include it.
func (c *Context) ownerForm(id, person string) *calc.Form {
	for _, f := range c.Calc.Forms {
		if f.ID != id {
			continue
		}
		if f.Owner == person || (f.Owner == "" && person == model.PersonTaxpayer) {
			return f
		}
	}
	return nil
}

// anyForm is the first instance of a form, attached or figured only for
// comparison (nil when the calculator made none).
func (c *Context) anyForm(id string) *calc.Form {
	for _, list := range [][]*calc.Form{c.Calc.Forms, c.Calc.Unused} {
		for _, f := range list {
			if f.ID == id {
				return f
			}
		}
	}
	return nil
}

// isReturn reports a year of kind "return" (one that is filed).
func (c *Context) isReturn() bool { return c.Run.Kind == store.KindReturn }

// lineAt is a whole-dollar line of a result's first form instance (0 when
// absent).
func lineAt(res *calc.Result, form, key string) int64 {
	v, _ := LineOf(res, form+":"+key)
	return v
}

// ---------------------------------------------------------------------------
// Dates

// localDay is a date as a local calendar day, like the run's today.
func localDay(t time.Time) time.Time { return strategies.Day(t.Year(), t.Month(), t.Day()) }

// yearDates are the due dates of the year from the filing package (their
// statuses are the filing package's); ok is false for a year it lacks.
func yearDates(year int) (filing.YearDates, bool) {
	d, err := filing.Dates(year)
	return d, err == nil
}

// fileDate is the day the year's return is due (Apr 15 of the next year,
// moved off a weekend or holiday).
func (c *Context) fileDate() time.Time {
	if d, ok := yearDates(c.Year); ok && !d.File.Date.IsZero() {
		return localDay(d.File.Date.Time)
	}
	return strategies.Day(c.Year+1, time.April, 15)
}

// extendedDate is the last day to file with Form 4868 (Oct 15 of the next
// year, moved off a weekend or holiday).
func (c *Context) extendedDate() time.Time {
	if d, ok := yearDates(c.Year); ok && !d.Extended.Date.IsZero() {
		return localDay(d.Extended.Date.Time)
	}
	return strategies.Day(c.Year+1, time.October, 15)
}

// dueDate is the day this return must be filed: the extended date when the
// household asked for more time (Print and file, Form 4868), else the file
// date.
func (c *Context) dueDate() time.Time {
	if c.Data.Sections.Print.Extension.Include {
		return c.extendedDate()
	}
	return c.fileDate()
}

// yearEnded reports whether today is after December 31 of the tax year.
func (c *Context) yearEnded() bool {
	return c.Today().After(strategies.Day(c.Year, time.December, 31))
}

// ---------------------------------------------------------------------------
// Strategies

// strategyEnv is the strategies' view of the run (track B7a's Env): the
// people, W-2s with their pay stub projections, the year's limits with their
// sources, and the due dates. It is nil when the run can't give one.
func (c *Context) strategyEnv() *strategies.Env {
	base := c.Run.Base
	if base == nil {
		base = c.Run
	}
	env, err := strategies.NewEnv(c.Run, base, engine.PlanBand{})
	if err != nil {
		return nil
	}
	return env
}

// offerParams reads the person and the document an offer's params name.
type offerParams struct {
	Person   string `json:"person"`
	Document int64  `json:"document"`
}

func paramsOf(o strategies.Offer) offerParams {
	var p offerParams
	_ = json.Unmarshal(strategies.Encode(o.Params), &p)
	return p
}

// applyOffer makes the card of one offer the way the Plan step does: the
// strategy's own Apply on a fresh stack started from the run (it never runs
// the calculator). With amount set, the card's "amount" param (the slider of
// S01, S03 and S04) is set to it; a strategy lowers an amount over the room
// left to the room (its Clamp), so allTheRoom asks for all of it. It returns
// the card's item and the calculator input with the move applied, which a
// Stake then figures.
func applyOffer(env *strategies.Env, typ string, o strategies.Offer, amount *int64) (*strategies.Item, calc.Input, error) {
	def := strategies.Lookup(typ)
	if def == nil {
		return nil, calc.Input{}, fmt.Errorf("findings: strategy %s is not built", typ)
	}
	params := strategies.Encode(o.Params)
	if amount != nil {
		m := map[string]any{}
		if err := json.Unmarshal(params, &m); err != nil {
			return nil, calc.Input{}, err
		}
		m["amount"] = *amount
		params = strategies.Encode(m)
	}
	it := &strategies.Item{ID: "finding-" + typ + "-" + o.Person, Type: typ, Enabled: true, Params: params, Def: def}
	st := strategies.NewStack(env)
	if err := def.Apply(st, it); err != nil {
		return nil, calc.Input{}, err
	}
	return it, st.In, nil
}

// applyOn applies one more offer to a stack (as a plan's next card would
// be), with its "amount" param set.
func applyOn(st *strategies.Stack, typ string, o strategies.Offer, amount int64) error {
	def := strategies.Lookup(typ)
	if def == nil {
		return fmt.Errorf("findings: strategy %s is not built", typ)
	}
	m := map[string]any{}
	if err := json.Unmarshal(strategies.Encode(o.Params), &m); err != nil {
		return err
	}
	m["amount"] = amount
	it := &strategies.Item{ID: "finding-" + typ + "-" + o.Person, Type: typ, Enabled: true, Params: strategies.Encode(m), Def: def}
	return def.Apply(st, it)
}

// allTheRoom is an amount no room reaches (the strategies' largest amount
// param): asked for, a card takes all the room left.
var allTheRoom = int64(100_000_000)

// withInput is a Stake change that replaces the input with one made
// elsewhere (a strategy's move): the second run figures exactly that input.
func withInput(in calc.Input) func(*calc.Input) {
	return func(dst *calc.Input) { *dst = engine.CloneInput(in) }
}

// taxDrop is how much less total tax the other answer gives (0 when it
// gives as much or more).
func taxDrop(base, alt *calc.Result) int64 {
	return max(base.Summary.TotalTax-alt.Summary.TotalTax, 0)
}

// ---------------------------------------------------------------------------
// Words

// subject is a filer as the subject of a sentence: "Harold", "You".
func (c *Context) subject(person string) string { return Cap(c.Name(person)) }

// fromWhom names a payer in a sentence: "from Meridian Brokerage" ("" when
// the payer isn't known).
func fromWhom(issuer string) string {
	issuer = strings.TrimSpace(issuer)
	if issuer == "" {
		return ""
	}
	return " from " + issuer
}

package strategies

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"

	"seriextax/internal/apperr"
	"seriextax/internal/calc"
	"seriextax/internal/engine"
	"seriextax/internal/model"
	"seriextax/internal/withholding"
)

// Item is one strategy of a plan while the plan is applied in stack order.
// The framework fills the first block from the plan; Def.Apply fills the
// rest.
type Item struct {
	Index   int    // position in the plan (error paths: scenario.strategies.<Index>.params.<key>)
	ID      string // the strategy id inside the plan
	Type    string
	Enabled bool
	Params  json.RawMessage
	Def     *Def

	// Card is the card without its money moves, headline and comparison
	// (the framework adds those from calculator runs): title, description,
	// person, fit, controls (values, min, max, step, quick picks, options;
	// the framework adds the calculator-found stops and the stretches),
	// room, how, start, deadline, details, filing time, notice, adjusted.
	Card engine.Card
	// Short labels the card in the waterfall: "Harold's 401(k)".
	Short string
	// Words is the move in words, for the plan band: "Extra before tax $14,500".
	Words string
	// Main is the params key of the card's main amount (its slider), "" when
	// it has none. Amount is the amount applied after clamping to the room
	// (dollars); Max is the slider's top. WithAmount returns the params with
	// the main amount set to x: the framework uses it for the slider stops,
	// and the optimizer for its candidate amounts.
	Main       string
	Amount     int64
	Max        int64
	WithAmount func(x int64) json.RawMessage
	// Stops are the stops the strategy knows without running the calculator
	// (all the room, what the paychecks can carry, the deductible part); the
	// framework adds the ones calculator runs find (bracket edges, the 0%
	// gains limit, where itemizing starts to win, the 3.8% tax line).
	Stops []engine.Stop
	// Edges are stops only the calculator can place, each a test that holds
	// from the slider's start up to the stop and not after it ("the
	// deductible part": every dollar so far is deducted). The framework finds
	// the last amount where it holds, to the slider's step.
	Edges []Edge
	// QuickFromStops, when set, makes quick picks from the stops calculator
	// runs found ("Up to the 3.8% tax", "Top of the 22% bracket").
	QuickFromStops func(stops []engine.Stop) []engine.QuickPick
	// Payroll are the card's changes to paychecks, measured on top of the
	// paycheck changes of the cards above it (Stack.Payroll fills them).
	Payroll []PayrollEffect
	// Cash is money to set aside, with its date ("$3,750 by Apr 15, 2027").
	Cash []engine.CashNeed
	// DidIt says how "Did it? Add to my return" writes this move into
	// Details (filing-time moves only; nil otherwise).
	DidIt *DidItWrite
	// Follow compares the planned move with the real papers (plan
	// follow-up, final-ux 8.5); nil means the move isn't followed up.
	Follow func(e *Env) engine.FollowItem
	// Finish, when set, completes the card once Evaluate has its calculator
	// results (Finished: the return before and after the move, the move on
	// its own, extra runs of other versions of the move). A card whose words
	// need the calculator sets it: a comparison that changes nothing (S14,
	// S15), a move that changes when tax is paid and not the total tax (S16,
	// S17: the penalty), a move weighed against a credit it shrinks (S18).
	// It changes only the card's words, controls and stops, never the input;
	// the engine's plan hook doesn't run it.
	Finish func(f *Finished) error
	// NextYear (the timing cards S09, S12 and S13; added by track B7b)
	// changes next year's calculator input the way the move does: it takes
	// away the gifts given early or the bills paid early, or adds the income
	// moved. When set, Evaluate figures next year's tax without and with the
	// move on NextYearOf, in stack order with the plan's other timing cards
	// (Card.TwoYears, s09_twoyears.go). nil: the move stays within its year.
	NextYear func(next *calc.Input)
	// TwoYearWords phrases a timing card's two years (optional), from the
	// results before and after the move this year (a, b) and next year (na,
	// nb) and the figured numbers t.
	TwoYearWords func(a, b, na, nb *calc.Result, t *engine.TwoYears) TwoYearPhrases
}

// TwoYearPhrases are a timing card's own words for its two years (added by
// track B7b); empty parts are left out.
type TwoYearPhrases struct {
	// This and Next say why each year's tax moves: "your cash gift
	// deduction rises from $1,700 to the $2,000 limit", "no gifts left to
	// deduct".
	This, Next string
	// Note is a sentence after the verdict: "Itemizing would still lose:
	// $32,044 against $34,200."
	Note string
	// Headline replaces the card's headline ("" keeps "Saves $66 now, costs
	// about $374 in 2027: not worth it over two years").
	Headline string
}

// Edge is a stop the calculator places: Holds is true for every amount from
// 0 up to the stop and false after it; at is the result with the item at
// amount x, zero the result with the item at 0.
type Edge struct {
	Label string // "the deductible part"; the framework writes "7,500: the deductible part"
	Kind  string // a Stop kind ("room", "threshold"...)
	Holds func(x int64, at, zero *calc.Result) bool
}

// Src is the source key every amount the item changes carries, so the
// return's explanations name the strategy ("plan:<id>").
func (it *Item) Src() string { return "plan:" + it.ID }

// Field is the error path of one of the item's params.
func (it *Item) Field(key string) string {
	f := fmt.Sprintf("scenario.strategies.%d.params", it.Index)
	if key != "" {
		f += "." + key
	}
	return f
}

// InvalidParam refuses one of the item's params with a plain message
// (400 "invalid" with the field path).
func InvalidParam(it *Item, key, format string, args ...any) error {
	return apperr.Invalid(it.Field(key), "Strategies, row %d: %s", it.Index+1, fmt.Sprintf(format, args...))
}

// DecodeParams reads the item's params into dst strictly: an unknown key or
// a value of the wrong type is refused with its path. Empty params (null or
// {}) leave dst as it is, so a strategy added from the catalog without
// settings starts at its defaults.
func DecodeParams(it *Item, dst any) error {
	raw := bytes.TrimSpace(it.Params)
	if len(raw) == 0 || string(raw) == "null" {
		return nil
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		var ute *json.UnmarshalTypeError
		switch {
		case errors.As(err, &ute):
			return InvalidParam(it, ute.Field, "%q has the wrong kind of value.", ute.Field)
		case strings.HasPrefix(err.Error(), "json: unknown field "):
			key := strings.Trim(strings.TrimPrefix(err.Error(), "json: unknown field "), `"`)
			return InvalidParam(it, key, "%q isn't a setting of this strategy.", key)
		}
		return InvalidParam(it, "", "the settings couldn't be read.")
	}
	if dec.Decode(&struct{}{}) != io.EOF {
		return InvalidParam(it, "", "the settings couldn't be read.")
	}
	return nil
}

// Encode turns params into JSON (they are plain structs; it cannot fail).
func Encode(v any) json.RawMessage {
	b, err := json.Marshal(v)
	if err != nil {
		panic(fmt.Sprintf("strategies: params cannot be encoded: %v", err))
	}
	return b
}

// PersonParam checks a "person" param: a filer of this return. Empty takes
// def (the first offer's person).
func PersonParam(st *Stack, it *Item, p, def string) (string, error) {
	if p == "" {
		p = def
	}
	if p == "" {
		p = model.PersonTaxpayer
	}
	if !st.Env.ValidPerson(p) {
		if p == model.PersonSpouse {
			return "", InvalidParam(it, "person", "this return has no spouse's items (it isn't a joint return).")
		}
		return "", InvalidParam(it, "person", "%q isn't a filer of this return: use taxpayer or spouse.", p)
	}
	return p, nil
}

// AmountParam checks a whole-dollar amount param: not negative, not absurd.
func AmountParam(it *Item, key string, v *int64) error {
	if v == nil {
		return nil
	}
	if *v < 0 {
		return InvalidParam(it, key, "the amount can't be negative.")
	}
	if *v > 100_000_000 {
		return InvalidParam(it, key, "the amount is too large.")
	}
	return nil
}

// Clamp lowers an asked amount to the room and says so on the card ("plans
// follow the latest papers"): "Room left is now $12,000 (from the real W-2),
// so this step was lowered to $12,000." from names what the room comes from.
func Clamp(it *Item, asked, room int64, from string) int64 {
	if asked <= room {
		return asked
	}
	room = max(room, 0)
	words := "Room left is now " + Money(room)
	if from != "" {
		words += " (" + from + ")"
	}
	it.Card.Adjusted = words + ", so this step was lowered to " + Money(room) + "."
	return room
}

// Stack is the state of a plan while its strategies are applied in stack
// order: the calculator input so far, the room the cards above used, and the
// paycheck changes so far. Def.Apply changes it; the framework copies it
// before each card to figure the card at other amounts.
type Stack struct {
	Env  *Env
	In   calc.Input
	used map[string]int64
	pay  map[int64][]withholding.Change
}

// NewStack starts a plan's stack on the run its moves start from.
func NewStack(e *Env) *Stack {
	return &Stack{Env: e, In: engine.CloneInput(e.Run.Input), used: map[string]int64{}, pay: map[int64][]withholding.Change{}}
}

// Clone copies the stack, so a change to the copy never touches it.
func (st *Stack) Clone() *Stack {
	c := &Stack{Env: st.Env, In: engine.CloneInput(st.In), used: make(map[string]int64, len(st.used)), pay: make(map[int64][]withholding.Change, len(st.pay))}
	for k, v := range st.used {
		c.used[k] = v
	}
	for k, v := range st.pay {
		c.pay[k] = append([]withholding.Change(nil), v...)
	}
	return c
}

// Used is the room the cards above used under a key ("deferral:taxpayer",
// "hsa:spouse", "ira:taxpayer"), in dollars.
func (st *Stack) Used(key string) int64 { return st.used[key] }

// Use records room a card used, so the cards below it see less.
func (st *Stack) Use(key string, dollars int64) { st.used[key] += dollars }

// PayrollEffect is what one card's change to the paychecks left of one W-2
// does, measured on top of the changes of the cards above it, with the
// payroll method of internal/withholding (Publication 15-T percentage
// method, calibrated to the pay stub).
type PayrollEffect struct {
	Document  int64
	Person    string
	Employer  string
	Change    withholding.Change // per paycheck
	Paychecks int
	First     string // the first pay date left ("" when the counts were typed)
	Last      string
	// Delta is the change over the paychecks left (cents): before-tax and
	// Roth money, federal tax withheld, Social Security and Medicare tax,
	// take-home pay.
	Delta withholding.Delta
	// Follows: the federal tax withheld follows the change (Preferences >
	// "Withholding follows payroll changes", on unless turned off), so W-2
	// box 2 changes in the plan.
	Follows bool
	// After is the take-home pay of the next paycheck with every change so
	// far, and TakeHomeKnown says the stub's take-home pay was typed.
	After         int64
	TakeHomeKnown bool
	// Box1, Box3 and Box5 are what the change does to the projected W-2's
	// wages, Social Security wages and Medicare wages (cents).
	Box1, Box3, Box5 int64
	Steps            []string
	// NoStub: the W-2 has no pay stub, so only the money set aside is known
	// (Delta.BeforeTax, and Delta.TakeHome as the most take-home pay can
	// fall); what the paychecks then withhold less isn't.
	NoStub bool
}

// NoStubEffect is a paycheck change on a W-2 without a pay stub: take-home
// pay falls by at most the money set aside.
func NoStubEffect(doc W2Doc, person string, kind string, cents int64) PayrollEffect {
	return PayrollEffect{Document: doc.ID, Person: person, Employer: doc.Employer, Change: withholding.Change{Kind: kind, Amount: cents}, NoStub: true,
		Delta: withholding.Delta{BeforeTax: cents, TakeHome: -cents}}
}

// Payroll applies a change to every paycheck left of a W-2 on top of the
// changes of the cards above it, and returns what this change alone does.
// The W-2 needs a pay stub projection. follows says whether federal
// withholding follows the change.
func (st *Stack) Payroll(doc W2Doc, person string, ch withholding.Change, follows bool) (PayrollEffect, error) {
	p := doc.Paychecks
	if p == nil {
		return PayrollEffect{}, fmt.Errorf("strategies: %s has no pay stub to project", doc.Label)
	}
	floor := st.Env.Floor()
	prior := st.pay[doc.ID]
	var before withholding.Delta
	w2Before := p.W2
	if len(prior) > 0 {
		r0, err := p.Change(withholding.ChangeRequest{Changes: prior, Floor: &floor})
		if err != nil {
			return PayrollEffect{}, err
		}
		before, w2Before = r0.RestOfYear, r0.W2After
	}
	all := append(append([]withholding.Change(nil), prior...), ch)
	r1, err := p.Change(withholding.ChangeRequest{Changes: all, Floor: &floor})
	if err != nil {
		return PayrollEffect{}, err
	}
	d := r1.RestOfYear
	eff := PayrollEffect{Document: doc.ID, Person: person, Employer: doc.Employer, Change: ch, Paychecks: p.PaychecksLeft, Follows: follows,
		TakeHomeKnown: r1.TakeHomeKnown, After: r1.TakeHomeAfter,
		Delta: withholding.Delta{BeforeTax: d.BeforeTax - before.BeforeTax, Roth: d.Roth - before.Roth, FederalTax: d.FederalTax - before.FederalTax,
			SocialSecurityTax: d.SocialSecurityTax - before.SocialSecurityTax, MedicareTax: d.MedicareTax - before.MedicareTax, TakeHome: d.TakeHome - before.TakeHome}}
	eff.Box1, eff.Box3, eff.Box5 = r1.W2After.Box1-w2Before.Box1, r1.W2After.Box3-w2Before.Box3, r1.W2After.Box5-w2Before.Box5
	if n := len(p.PayDatesLeft); n > 0 {
		eff.First, eff.Last = p.PayDatesLeft[0], p.PayDatesLeft[n-1]
	}
	if !follows {
		// payroll keeps withholding the same federal tax: the take-home pay
		// moves by the whole change (and Social Security and Medicare)
		eff.Delta.TakeHome += eff.Delta.FederalTax
		eff.Delta.FederalTax = 0
	}
	for _, s := range r1.Steps {
		eff.Steps = append(eff.Steps, s.Text)
	}
	st.pay[doc.ID] = all
	return eff, nil
}

// PayrollChanges are the paycheck changes so far on a W-2.
func (st *Stack) PayrollChanges(doc int64) []withholding.Change {
	return append([]withholding.Change(nil), st.pay[doc]...)
}

// W2Index finds the calculator's W-2 of a document in the input so far (-1
// when it isn't there). It is found in the input the plan starts from, whose
// amounts carry the document's source keys ("doc:<id>:box1", or
// "doc:<id>:payStub.box1" for a W-2 figured from its pay stub): the moves
// above may have given every amount of it the source key of a plan step, and
// moves change amounts but never add or remove a W-2, so the place is the
// same in the input so far.
func (st *Stack) W2Index(doc int64) int {
	i := w2IndexIn(&st.Env.Run.Input, doc)
	if i >= len(st.In.W2s) {
		return -1
	}
	return i
}

func w2IndexIn(in *calc.Input, doc int64) int {
	prefix := fmt.Sprintf("doc:%d:", doc)
	for i, w := range in.W2s {
		for _, a := range []calc.Amount{w.Wages, w.FedWithheld, w.SSWages, w.MedicareWages, w.SSTax, w.MedicareTax} {
			if strings.HasPrefix(a.Src, prefix) {
				return i
			}
		}
	}
	return -1
}

// AddCents adds cents to an amount, which then carries the item's source
// key (the explanation names the strategy).
func AddCents(a *calc.Amount, cents int64, it *Item) {
	a.Cents += cents
	a.Src = it.Src()
}

// owner turns a person into the calculator's owner.
func owner(p string) calc.Owner {
	if p == model.PersonSpouse {
		return calc.Spouse
	}
	return calc.Taxpayer
}

// ---------------------------------------------------------------------------
// Reading a plan

// items reads a plan's strategies into items, checking their types. An
// enabled strategy whose type this version doesn't build yet answers "not
// built" (HTTP 501); a type that is no strategy at all is refused.
func items(plan *model.Scenario) ([]*Item, error) {
	out := make([]*Item, 0, len(plan.Strategies))
	seen := map[string]bool{}
	for i, s := range plan.Strategies {
		it := &Item{Index: i, ID: s.ID, Type: s.Type, Enabled: s.Enabled, Params: s.Params}
		if s.ID == "" || seen[s.ID] {
			return nil, apperr.Invalid(fmt.Sprintf("scenario.strategies.%d.id", i), "Strategies, row %d: each strategy needs its own id.", i+1)
		}
		seen[s.ID] = true
		if !reType.MatchString(s.Type) {
			return nil, apperr.Invalid(fmt.Sprintf("scenario.strategies.%d.type", i), "Strategies, row %d: %q is not a strategy SerieX knows (s01 to s19).", i+1, s.Type)
		}
		it.Def = Lookup(s.Type)
		if it.Def == nil && s.Enabled {
			return nil, &engine.ErrNotBuilt{What: fmt.Sprintf("The strategy %s (%s)", s.Type, groupTitle(s.Type))}
		}
		out = append(out, it)
	}
	return out, nil
}

func groupTitle(typ string) string {
	g := GroupOf(typ)
	for _, x := range Groups {
		if x.ID == g {
			return strings.ToLower(x.Title)
		}
	}
	return "strategy"
}

// ---------------------------------------------------------------------------
// The engine's plan hook

func init() { engine.RegisterPlan(Apply) }

// Apply is the engine's plan hook (engine.RegisterPlan): it applies every
// enabled move of a plan to the run it starts from (your return, with the
// plan's "what if" facts already in it), in stack order, and lists the moves.
// "What if" facts (s19) are applied by the engine through the workpaper
// before this hook runs, so they are skipped here.
func Apply(start *engine.Run, plan *model.Scenario) (calc.Input, []engine.Move, error) {
	env, err := NewEnv(start, start.Base, engine.PlanBand{})
	if err != nil {
		return calc.Input{}, nil, err
	}
	its, err := items(plan)
	if err != nil {
		return calc.Input{}, nil, err
	}
	st := NewStack(env)
	moves := []engine.Move{}
	for _, it := range its {
		if !it.Enabled || it.Type == WhatIfType {
			continue
		}
		if err := it.Def.Apply(st, it); err != nil {
			return calc.Input{}, nil, err
		}
		moves = append(moves, engine.Move{ID: it.ID, Type: it.Type, Title: it.Card.Title, Words: it.Words})
	}
	return st.In, moves, nil
}

// WhatIfType is the strategy type of a "what if" fact (S19).
const WhatIfType = engine.StrategyWhatIf

// IRAPayouts is a filer's traditional IRA payouts (and conversions) in the
// input so far, in cents.
func (st *Stack) IRAPayouts(person string) int64 { return iraPayoutsIn(&st.In, person) }

func iraPayoutsIn(in *calc.Input, person string) int64 {
	var c int64
	for _, r := range in.Retirement {
		if !r.IRA || !(r.Owner == owner(person) || (r.Owner == "" && person == model.PersonTaxpayer)) {
			continue
		}
		if strings.ContainsAny(strings.ToUpper(r.Codes), "JQT") {
			continue // a Roth IRA payout
		}
		c += r.Gross.Cents
	}
	return c
}

// IRAYearEndValue makes sure Form 8606 has the value of a filer's
// traditional IRAs on Dec 31 when a move gives them after-tax money or
// converts some: without it the calculator treats them as empty, and the
// after-tax money would make this year's payouts look tax-free. When Details
// has no value, the plan counts last year's balance from Planning details
// less this year's payouts and conversions. It returns the words the card
// says ("" when nothing was needed or Details has the value).
func (st *Stack) IRAYearEndValue(it *Item, person string) string {
	e := st.Env
	payouts := st.IRAPayouts(person)
	if payouts == 0 {
		return ""
	}
	idx := -1
	for i, x := range st.In.OtherTaxForms.IRAs {
		if x.Owner == owner(person) || (x.Owner == "" && person == model.PersonTaxpayer) {
			idx = i
		}
	}
	if idx >= 0 && st.In.OtherTaxForms.IRAs[idx].YearEndValue.Cents > 0 {
		return ""
	}
	whose := e.Possessive(person)
	bal, known := e.Balance(person, "traditionalIra")
	if !known {
		return fmt.Sprintf("Form 8606 needs the value of %s traditional IRAs on Dec 31, %d, which isn't in Details: without it the after-tax money makes this year's payout look tax-free, so the saving shown is too large. Add the value in Details (Retirement and health) or last year's balance in Planning details.",
			whose, e.Year)
	}
	if idx < 0 {
		st.In.OtherTaxForms.IRAs = append(st.In.OtherTaxForms.IRAs, calc.IRAFacts{Owner: owner(person)})
		idx = len(st.In.OtherTaxForms.IRAs) - 1
	}
	v := max(0, bal-payouts)
	st.In.OtherTaxForms.IRAs[idx].YearEndValue = calc.Amount{Cents: v, Src: it.Src()}
	return fmt.Sprintf("Form 8606 needs the value of %s traditional IRAs on Dec 31, %d; this plan counts %s (Dec 31, %d in Planning details, less this year's payouts). Add the real value in Details to be exact.",
		whose, e.Year, Money(Dollars(v)), e.Year-1)
}

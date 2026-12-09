package strategies

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"seriextax/internal/apperr"
	"seriextax/internal/engine"
	"seriextax/internal/store"
)

// "Did it? Add to my return" (final-ux 3.7): a filing-time move of a plan
// (an IRA or HSA contribution until Apr 15, a self-employed plan
// contribution, the filing status, an estimated payment) is written into
// Details as a dated entry with the note "From plan Max savings, added Feb
// 20, 2027". In-year moves (payroll, sales, gifts) reach the return through
// the real papers instead.

// DidItWrite says how "Did it?" writes one filing-time move into Details.
type DidItWrite struct {
	// Section is the model section the entry goes into ("ira", "hsa",
	// "adjustments", "estimates", "profile").
	Section string
	// What is the move in words: "$3,750 into the health savings account".
	What func(amount int64) string
	// Add adds the dated entry to the section's saved body (empty when the
	// section was never saved) and returns the new body to save. amount is
	// dollars.
	Add func(e *Env, saved json.RawMessage, amount int64, date time.Time, note string) (any, error)
	// Find reports the date and the amount (dollars) of the entries in the
	// year's Details whose note matches (entries a plan's "Did it?" wrote).
	Find func(e *Env, match func(note string) bool) (at time.Time, dollars int64, ok bool)
	// From and To bound the date of the move (a contribution for the year
	// counts from Jan 1 of the year to the due date).
	From, To time.Time
	// Choice: the move is a choice on the return (the filing status, the
	// deduction), not an amount: "Did it?" ("Use on the return") sets it
	// with no amount and no date, and Add gets amount 0.
	Choice bool
}

// Added reports when this move was added to the return from the named plan.
// When no entry names that plan, an entry from any plan counts: the money is
// in Details either way, and a plan renamed after "Did it?" keeps its mark.
func (d *DidItWrite) Added(e *Env, plan string) (time.Time, bool) {
	at, _, ok := d.AddedFrom(e, plan)
	return at, ok
}

// AddedFrom is Added with the name of the plan the entry was added from.
func (d *DidItWrite) AddedFrom(e *Env, plan string) (time.Time, string, bool) {
	if d == nil || d.Find == nil {
		return time.Time{}, "", false
	}
	if at, _, ok := d.Find(e, func(note string) bool {
		p, _, ok := FromPlan(note)
		return ok && p == plan
	}); ok {
		return at, plan, true
	}
	from := ""
	at, _, ok := d.Find(e, func(note string) bool {
		p, _, ok := FromPlan(note)
		if ok {
			from = p
		}
		return ok
	})
	return at, from, ok
}

// NoteFromPlan is the note "Did it?" writes: "From plan Max savings, added
// Feb 20, 2027".
func NoteFromPlan(plan string, at time.Time) string {
	return fmt.Sprintf("From plan %s, added %s", plan, DateWords(at))
}

// FromPlan reads a note NoteFromPlan wrote: the plan's name and the day.
// Apply must not depend on the plan's name (the engine's plan hook doesn't
// know it): a strategy that must not add a move twice treats an entry from
// any plan as done.
func FromPlan(note string) (plan string, at time.Time, ok bool) {
	rest, found := strings.CutPrefix(note, "From plan ")
	if !found {
		return "", time.Time{}, false
	}
	i := strings.LastIndex(rest, ", added ")
	if i < 0 {
		return "", time.Time{}, false
	}
	t, err := time.ParseInLocation("Jan 2, 2006", rest[i+len(", added "):], time.Local)
	if err != nil {
		return "", time.Time{}, false
	}
	return rest[:i], t, true
}

// DidIt writes a saved plan's filing-time move into Details and answers what
// it wrote with your return's new bottom line.
func DidIt(ctx context.Context, eng *engine.Engine, h *store.Household, year int, sid int64, req engine.DidItRequest) (*engine.DidItResult, error) {
	if strings.TrimSpace(req.Strategy) == "" {
		return nil, apperr.Validation("strategy", "Say which step of the plan you did.")
	}
	if req.Amount < 0 {
		return nil, apperr.Validation("amount", "The amount can't be negative. Type the amount you put in.")
	}
	ev, err := prepared(ctx, eng, h, year, engine.PlanRequest{Scenario: sid})
	if err != nil {
		return nil, err
	}
	var it *Item
	for _, x := range ev.items {
		if x.ID == req.Strategy {
			it = x
		}
	}
	if it == nil {
		return nil, apperr.NotFound("This step is not in the plan (it may have been removed).")
	}
	if it.Def == nil {
		return nil, &engine.ErrNotBuilt{What: "This strategy"}
	}
	if it.DidIt == nil {
		return nil, apperr.Validation("strategy", "This step reaches your return through the real papers (a W-2, a 1099 or a statement), not through \"Did it?\". When they come, enter them in Documents.")
	}
	env := ev.env
	if f := env.Data().Sections.Print.Filed; f != nil && f.Date != "" {
		return nil, apperr.Conflict("The %d return is marked as filed. Reopen it first to change it.", year)
	}
	if it.DidIt.Choice {
		return didItChoice(ctx, eng, h, year, ev, it)
	}
	amount := req.Amount
	if amount == 0 {
		amount = it.Amount
	}
	if amount <= 0 {
		return nil, apperr.Validation("amount", "Nothing to add: this step's amount is $0. Type the amount you put in.")
	}
	if amount > 100_000_000 {
		return nil, apperr.Validation("amount", "The amount is too large.")
	}
	date := env.Today
	if req.Date != "" {
		date = ParseDate(req.Date)
		if date.IsZero() {
			return nil, apperr.Validation("date", "Enter the date as YYYY-MM-DD.")
		}
	}
	if !it.DidIt.From.IsZero() && date.Before(it.DidIt.From) {
		return nil, apperr.Validation("date", "A move for %d can't be dated before %s.", year, DateWords(it.DidIt.From))
	}
	if !it.DidIt.To.IsZero() && date.After(it.DidIt.To) {
		return nil, apperr.Validation("date", "A move for %d counts only until %s.", year, DateWords(it.DidIt.To))
	}
	if date.After(env.Today) {
		return nil, apperr.Validation("date", "That date is still ahead. Add the move once you've done it.")
	}
	sec, err := h.Section(ctx, year, it.DidIt.Section)
	if err != nil {
		return nil, err
	}
	note := NoteFromPlan(ev.band.Name, env.Today)
	body, err := it.DidIt.Add(env, sec.Data, amount, date, note)
	if err != nil {
		return nil, err
	}
	raw, err := json.Marshal(body)
	if err != nil {
		return nil, err
	}
	if _, err := h.PutSection(ctx, year, it.DidIt.Section, sec.Rev, raw); err != nil {
		return nil, err
	}
	res, err := eng.Year(ctx, h, year, nil)
	if err != nil {
		return nil, err
	}
	return &engine.DidItResult{Words: fmt.Sprintf("Added to Details: %s (%s)", it.DidIt.What(amount), note), Section: it.DidIt.Section, Box: res.Box()}, nil
}

// didItChoice sets a choice on the return (DidItWrite.Choice: the filing
// status, the deduction) in Details: no amount and no date.
func didItChoice(ctx context.Context, eng *engine.Engine, h *store.Household, year int, ev *evaluation, it *Item) (*engine.DidItResult, error) {
	env := ev.env
	sec, err := h.Section(ctx, year, it.DidIt.Section)
	if err != nil {
		return nil, err
	}
	note := NoteFromPlan(ev.band.Name, env.Today)
	body, err := it.DidIt.Add(env, sec.Data, 0, env.Today, note)
	if err != nil {
		return nil, err
	}
	raw, err := json.Marshal(body)
	if err != nil {
		return nil, err
	}
	if _, err := h.PutSection(ctx, year, it.DidIt.Section, sec.Rev, raw); err != nil {
		return nil, err
	}
	res, err := eng.Year(ctx, h, year, nil)
	if err != nil {
		return nil, err
	}
	return &engine.DidItResult{Words: fmt.Sprintf("Set in Details: %s (%s)", it.DidIt.What(0), note), Section: it.DidIt.Section, Box: res.Box()}, nil
}

// prepared figures a plan's items in stack order without the calculator
// runs of Evaluate (for "Did it?" and the follow-up).
func prepared(ctx context.Context, eng *engine.Engine, h *store.Household, year int, req engine.PlanRequest) (*evaluation, error) {
	if err := precheck(ctx, h, year, req); err != nil {
		return nil, err
	}
	planRun, err := eng.Prepare(ctx, h, year, &req)
	if err != nil {
		return nil, err
	}
	if planRun.Base == nil || planRun.Result.Plan == nil || planRun.Plan == nil {
		return nil, fmt.Errorf("strategies: the plan run has no return under it")
	}
	its, err := items(planRun.Plan)
	if err != nil {
		return nil, err
	}
	ev := &evaluation{ctx: ctx, eng: eng, h: h, year: year, base: planRun.Base, plan: planRun, band: *planRun.Result.Plan, items: its, req: req}
	if err := ev.whatIfs(); err != nil {
		return nil, err
	}
	if ev.env, err = NewEnv(ev.start, ev.base, ev.band); err != nil {
		return nil, err
	}
	if err := ev.apply(); err != nil {
		return nil, err
	}
	return ev, nil
}

// personEntry finds (or adds) a person's entry in a list by its person field.
func personIndex[T any](list []T, person func(T) string, p string) int {
	for i, x := range list {
		if person(x) == p {
			return i
		}
	}
	return -1
}

// decodeSection decodes a saved section body (empty: the zero value).
func decodeSection(saved json.RawMessage, dst any, name string) error {
	if len(saved) == 0 || string(saved) == "null" {
		return nil
	}
	if err := json.Unmarshal(saved, dst); err != nil {
		return apperr.Conflict("The saved %s section could not be read. Open it in Details and save it again.", name)
	}
	return nil
}

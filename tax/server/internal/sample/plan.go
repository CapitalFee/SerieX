package sample

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"

	"seriextax/internal/model"
	"seriextax/internal/store"
)

// The "Max savings ★" plan of final-ux 3.7: the Ferrantes' plan for 2026,
// saved through the API the way the Plan step saves one, and made the chosen
// plan ★ in Planning details, so Home's year card, "Coming up" and the
// planning report follow it (final-ux 3.3, 8.1). Three cards are on and two
// are kept off to compare ("Max savings ★ · 3 on · 2 off"), in the design's
// stack order. Each card's params are the ones internal/strategies documents
// for its strategy, in whole dollars.
//
// What the calculator makes of it (plan_test.go checks every number through
// the HTTP API and works the main ones out by hand):
//   - The cards save $3,190, $1,998 and $825, so the 2026 tax is $24,919,
//     $6,013 less than the return, as the design says, and the plan's Form
//     1040 lines are the ones of final-ux 8.2 (Compare).
//   - The refund with this plan is $4,533; the design says $4,491. The design
//     takes Harold's last 4 paychecks to withhold 22% of the $14,500 less
//     ($3,190), so the refund would grow by $6,013 − $3,190 = $2,823. Payroll
//     withholds by the IRS percentage method, which figures each paycheck as
//     if the whole year were paid at that rate (Publication 15-T, Worksheet
//     1A). $3,625 more into the 401(k) takes a paycheck's taxable pay from
//     $151,999.90 a year to $57,749.90, down through the 24%, 22% and 12%
//     rows of the table Harold's pay stub fits, so each of the 4 paychecks
//     withholds $787.08 less, $3,148.32 in all, while the year's tax falls by
//     the full 22%. The refund grows by $2,865, and take-home pay falls by
//     $11,352 ($2,837.92 a paycheck), not $11,310.
//   - The losses card holds $11,923; the design types $11,922. Both mean "the
//     losses that cancel the year's gains and $3,000 of other income", the
//     card's own stop. The design's gains are $8,922, from the cents of the
//     sale (148,392.55 − 143,388.31 + 3,918.20); the return's are $8,923,
//     because Schedule D rounds each column (ferrante_test.go, scheduleD), so
//     the stop is at $11,923. With it line 7a is (3,000) and lines 9, 11a and
//     15 are the design's 221,178, 211,078 and 177,178; $11,922 would leave
//     $1 of the $3,000 unused (line 7a (2,999)). The tax is the same.
//   - The Roth conversion, kept off, says "Costs $4,828 in 2026": an off card
//     is measured on its own, where the $20,000 also brings the 3.8% tax on
//     investment income ($428). The design's off card says $4,400, its cost on
//     top of the three cards above it, which keep income under $250,000; the
//     card says both once it is on.

// PlanName is the name of the sample's plan. The screens mark the chosen
// plan with ★ ("Max savings ★"); the name has no star.
const PlanName = "Max savings"

// The ids of the plan's strategies, unique in the plan. The return's sources
// and the plan's dated steps name a card by its id ("plan:harold-401k").
const (
	PlanHarold401k = "harold-401k"
	PlanLosses     = "losses"
	PlanMariaHSA   = "maria-hsa"
	PlanGifts      = "gifts-2027"
	PlanMariaRoth  = "maria-roth"
)

func init() {
	AddStep(Step{Name: "the Max savings plan", Run: addMaxSavings})
}

// maxSavings is the body of the plan, in stack order: each card's saving is
// measured on top of the cards above it.
func maxSavings() model.Scenario {
	return model.Scenario{Strategies: []model.Strategy{
		// S01 · Put more into Harold's 401(k): "Extra before tax [14,500]",
		// all the room before tax ($24,500 limit − $10,000 already; his
		// $11,250 catch-up must go in as Roth money, which doesn't lower the
		// tax). With the take-home floor of $1,000 his paychecks can carry all
		// of it. Withholding follows the change (the default). No document
		// id: the card takes Harold's W-2 with a plan and a pay stub, so the
		// plan keeps working when the real W-2 replaces the estimate.
		strategy(PlanHarold401k, "s01", true, map[string]any{"person": model.PersonTaxpayer, "amount": 14_500}),
		// S07 · Sell investments that lost value: $11,923, where the card's
		// stop "+ $3,000 of other income" is (see above). Short-term losses
		// go first (the default): the Clean Energy ETF's $4,000, then $7,923
		// of the Total International Index Fund's $8,600.
		strategy(PlanLosses, "s07", true, map[string]any{"amount": 11_923}),
		// S04 · Fill up the health savings account: Maria's room left,
		// $3,750 ($8,750 family limit + $1,000 catch-up − $6,000 already),
		// put in directly by Apr 15, 2027 ("cash $3,750 by Apr 15").
		strategy(PlanMariaHSA, "s04", true, map[string]any{"person": model.PersonSpouse, "amount": 3_750, "route": "direct"}),
		// S09 · Give 2027's gifts in 2026, off: the $1,700 of gifts planned
		// each year. "Saves $66 now, costs about $374 in 2027: not worth it
		// over two years."
		strategy(PlanGifts, "s09", false, map[string]any{"amount": 1_700}),
		// S06 · Roth conversion · $20,000 of Maria's traditional IRA, off:
		// "kept to compare".
		strategy(PlanMariaRoth, "s06", false, map[string]any{"person": model.PersonSpouse, "amount": 20_000}),
	}}
}

// strategy is one strategy of a plan with its params.
func strategy(id, typ string, enabled bool, params map[string]any) model.Strategy {
	raw, err := json.Marshal(params)
	if err != nil {
		panic(fmt.Sprintf("sample: the params of %s cannot be encoded: %v", id, err))
	}
	return model.Strategy{ID: id, Type: typ, Enabled: enabled, Params: raw}
}

// addMaxSavings saves the plan in 2026 ("+ New plan" and its cards) and makes
// it the chosen plan ★: Planning details names it by its id.
func addMaxSavings(ctx context.Context, b *Builder) error {
	var plan store.Scenario
	if err := b.Do(ctx, http.MethodPost, b.YearPath(Year, "/scenarios"),
		map[string]any{"name": PlanName, "data": maxSavings()}, &plan); err != nil {
		return err
	}
	path := b.YearPath(Year, "/sections/"+model.SectionPlanning)
	var sec store.Section
	if err := b.Do(ctx, http.MethodGet, path, nil, &sec); err != nil {
		return err
	}
	var pl model.Planning
	if len(sec.Data) > 0 && string(sec.Data) != "null" {
		if err := json.Unmarshal(sec.Data, &pl); err != nil {
			return fmt.Errorf("read the planning details: %w", err)
		}
	}
	pl.ChosenPlan = strconv.FormatInt(plan.ID, 10)
	// The rev just read: a change made in between is refused, never lost.
	return b.Do(ctx, http.MethodPut, path, map[string]any{"rev": sec.Rev, "data": pl}, nil)
}

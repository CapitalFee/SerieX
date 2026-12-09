package engine

import (
	"encoding/json"

	"seriextax/internal/model"
)

// Plan shapes (final-ux 3.7, 6 and 8.1). The strategies track (B7) fills
// them; the engine defines them so every track and the web share one
// contract.

// PlanRequest asks for a plan: a saved one by id, or an edited body that is
// not saved yet (the dirty dot), which wins over the saved one.
type PlanRequest struct {
	Scenario int64           `json:"scenario,omitempty"` // saved plan id
	Name     string          `json:"name,omitempty"`     // name for an unsaved plan
	Plan     *model.Scenario `json:"plan,omitempty"`     // edited body
	// Card limits slider-stop runs to one card (the one being dragged); empty
	// figures every card's stops.
	Card string `json:"card,omitempty"`
}

// PlanResult is the Plan step for one plan: its cards in stack order and the
// result column (final-ux 3.7).
type PlanResult struct {
	Year      int             `json:"year"`
	Key       string          `json:"key"` // the plan's YearResult key: the same key means the same numbers
	Plan      PlanBand        `json:"plan"`
	Cards     []Card          `json:"cards"`
	Result    PlanSummary     `json:"result"`
	Waterfall []WaterfallStep `json:"waterfall"`
	Millis    float64         `json:"millis"`
	Pending   []string        `json:"pending"`
}

// Card is one strategy in a plan (final-ux 3.7 "One card, expanded").
type Card struct {
	ID          string      `json:"id"`   // the strategy id inside the plan
	Type        string      `json:"type"` // "s01"
	Group       string      `json:"group"`
	Title       string      `json:"title"`       // "Put more into Harold's 401(k)"
	Description string      `json:"description"` // "More of his pay goes into his workplace retirement plan before tax, through payroll."
	Person      string      `json:"person,omitempty"`
	Enabled     bool        `json:"enabled"`
	WhatIf      bool        `json:"whatIf"` // s19: a fact changed inside this plan only
	Fit         Fit         `json:"fit"`
	Controls    []Control   `json:"controls"`
	Room        string      `json:"room,omitempty"`  // "Room: $24,500 limit − $10,000 already = $14,500 before tax"
	How         string      `json:"how,omitempty"`   // "Ask Brightline payroll to add $3,625 to each of his last 4 paychecks"
	Start       string      `json:"start,omitempty"` // "We started at all the room left. Slide to change."
	Deadline    *Deadline   `json:"deadline,omitempty"`
	InPlan      MoneyMoves  `json:"inPlan"`   // measured on top of the cards above it
	OnItsOwn    MoneyMoves  `json:"onItsOwn"` // measured on your return alone
	Headline    string      `json:"headline"` // "Saves $3,190 in tax", "Costs $4,400 in 2026"
	Compare     string      `json:"compare"`  // "In this plan it saves $3,190. On its own it also saves $3,190."
	Details     CardDetails `json:"details"`
	FilingTime  bool        `json:"filingTime"`         // shows "Did it? Add to my return"
	DidIt       string      `json:"didIt,omitempty"`    // when already added: "Added Feb 20, 2027"
	Adjusted    string      `json:"adjusted,omitempty"` // "Room left is now $12,000 (from the real W-2), so this step was lowered to $12,000."
	Notice      string      `json:"notice,omitempty"`   // "Tax effect only. This isn't advice about which investments to buy or sell."
	// TwoYears is the effect of a move that shifts amounts between this year
	// and the next (the timing cards S09, S12 and S13, final-ux 6 and 8.3);
	// nil for a move that stays within its year. Added by track B7b.
	TwoYears *TwoYears `json:"twoYears,omitempty"`
}

// TwoYears is a timing card's effect on this year's tax and the next year's
// (final-ux 6 S09, S12, S13 and 8.3). Each year picks its own deduction. An
// enabled card is measured in the plan, on top of the timing cards above it
// in both years; an off card on its own. Signs as MoneyMoves.Tax: negative
// is less tax. Added by track B7b.
type TwoYears struct {
	Years     []int  `json:"years"`             // this year and the next: [2026, 2027]
	This      int64  `json:"this"`              // change in this year's total tax
	Next      int64  `json:"next"`              // change in next year's total tax
	Both      int64  `json:"both"`              // This + Next
	WorthIt   bool   `json:"worthIt"`           // less tax over the two years together (false when next year can't be figured)
	Estimated bool   `json:"estimated"`         // next year uses SerieX estimates (2027)
	Assumes   string `json:"assumes,omitempty"` // "2027 assumes: the same income, investments and gifts as 2026."
	// Words: "Saves $66 now (your cash gift deduction rises from $1,700 to
	// the $2,000 limit); costs about $374 in 2027 (no gifts left to deduct).
	// Not worth it over two years: costs $308 more."
	Words string `json:"words"`
	// Missing says why next year can't be figured ("SerieX can't figure 2028
	// yet, so only 2027 is shown."); Next and Both are then this year only.
	Missing string `json:"missing,omitempty"`
}

// Fit says where a strategy sits in the catalog and why.
type Fit struct {
	State  string `json:"state"`          // "suggested", "fits", "doesntFit" or "tooLate"
	Reason string `json:"reason"`         // in numbers: "Your taxable income ($207,350) is above where the 0% rate ends ($98,900)."
	UpTo   int64  `json:"upTo,omitempty"` // "up to $867" in Suggested
}

// Control is one setting of a card: an amount slider with its typed box, a
// share, a choice or a date.
type Control struct {
	ID         string      `json:"id"`   // the params key it sets
	Kind       string      `json:"kind"` // "amount", "percent", "choice", "date" or "toggle"
	Label      string      `json:"label"`
	Value      int64       `json:"value"`          // dollars for "amount", whole percent for "percent"
	Text       string      `json:"text,omitempty"` // the value of a "choice" or "date"
	Min        int64       `json:"min"`
	Max        int64       `json:"max"`
	Step       int64       `json:"step"` // 100, or 50 in the Tax Table range
	Stops      []Stop      `json:"stops"`
	Stretches  []Stretch   `json:"stretches"` // what each extra dollar saves, stretch by stretch
	QuickPicks []QuickPick `json:"quickPicks"`
	Options    []Option    `json:"options"`
	// Cents: the params key holds cents, so the client writes Value × 100
	// (the amount of a "what if" fact, S19, which is the workpaper's own
	// shape). Value, Min, Max, stops and quick picks stay in dollars.
	Cents bool `json:"cents,omitempty"`
}

// Stop is a meaningful point on a slider, found by calculator runs.
type Stop struct {
	Amount int64  `json:"amount"`
	Label  string `json:"label"` // "12,840: keeps $1,500 a paycheck", "all the room before tax"
	Kind   string `json:"kind"`  // "room", "carry", "bracket", "zeroGains", "itemizing", "cancelsGains", "otherIncome", "all", "threshold"
}

// Stretch is a part of a slider where each extra dollar saves (or costs) the
// same.
type Stretch struct {
	From           int64 `json:"from"`
	To             int64 `json:"to"`
	CentsPerDollar int64 `json:"centsPerDollar"` // 22 = each extra dollar saves 22 cents; negative costs
}

// QuickPick is a button that sets the amount.
type QuickPick struct {
	Label  string `json:"label"` // "What his paychecks can carry"
	Amount int64  `json:"amount"`
}

// Option is one choice of a "choice" control.
type Option struct {
	Value string `json:"value"`
	Label string `json:"label"`
	Words string `json:"words,omitempty"` // "Through Maria's payroll it would also save about $287 of Social Security and Medicare tax."
}

// Deadline is a date with the days left, counted from today.
type Deadline struct {
	Date     string `json:"date"` // YYYY-MM-DD
	DaysLeft int    `json:"daysLeft"`
	Passed   bool   `json:"passed"`
	Words    string `json:"words"` // "Nov 6, before his next paycheck · 5 days left"
}

// MoneyMoves keeps tax, refund, take-home pay and cash apart (final-ux 1.1
// principle 7). Signs: Tax is the change in total tax (negative is less tax);
// Refund is the change at filing (positive is a bigger refund or a smaller
// amount owed); TakeHome is the change in pay this year (negative is less).
type MoneyMoves struct {
	Tax         int64      `json:"tax"`
	Refund      int64      `json:"refund"`
	TakeHome    int64      `json:"takeHome"`
	Withholding int64      `json:"withholding"` // change in tax withheld from pay
	Cash        []CashNeed `json:"cash"`
	Words       string     `json:"words"` // "tax −$3,190 · his paychecks withhold about $3,190 less · refund +$0 · take-home −$11,310"
}

// CashNeed is money to set aside, with its date.
type CashNeed struct {
	Amount int64  `json:"amount"`
	By     string `json:"by"`    // YYYY-MM-DD
	Words  string `json:"words"` // "$3,750 by Apr 15, 2027"
}

// CardDetails are the five Details parts of a card (final-ux 6).
type CardDetails struct {
	WhatHappens string     `json:"whatHappens"`
	MoneyMoves  string     `json:"moneyMoves"`
	Watch       string     `json:"watch"`
	WorthItWhen string     `json:"worthItWhen"`
	Rules       []RuleLink `json:"rules"`
}

// RuleLink is a dated rule with its source.
type RuleLink struct {
	Text    string `json:"text"`
	Source  string `json:"source"` // "IRS Notice 2025-67, pp. 1–2"
	URL     string `json:"url,omitempty"`
	Checked string `json:"checked,omitempty"` // YYYY-MM-DD
}

// PlanSummary is the result column of the Plan step.
type PlanSummary struct {
	AtFiling      ResultBox  `json:"atFiling"`      // "Refund $4,491"
	AtFilingWords string     `json:"atFilingWords"` // "$2,823 more than your return"
	TotalTax      int64      `json:"totalTax"`
	TaxChange     int64      `json:"taxChange"`     // against your return; negative is less tax
	TaxWords      string     `json:"taxWords"`      // "$24,919 · $6,013 less"
	TakeHome      int64      `json:"takeHome"`      // change in take-home pay
	TakeHomeWords string     `json:"takeHomeWords"` // "$11,310 less take-home ($14,500 more into 401(k))"
	Cash          []CashNeed `json:"cash"`
	Sentence      string     `json:"sentence,omitempty"` // why the refund moves less than the tax
	TaxOnNext100  int64      `json:"taxOnNext100"`
}

// WaterfallStep is one card's share of the total saving; the steps add up
// exactly to the plan's change in tax, in stack order.
type WaterfallStep struct {
	Strategy string `json:"strategy"`
	Label    string `json:"label"`
	Saving   int64  `json:"saving"` // positive saves, negative costs
}

// StrategyCatalog is the left column of the Plan step for a year.
type StrategyCatalog struct {
	Year      int             `json:"year"`
	Groups    []StrategyGroup `json:"groups"`
	Suggested []CatalogEntry  `json:"suggested"`
	DoesntFit []CatalogEntry  `json:"doesntFit"`
	YearEnded bool            `json:"yearEnded"` // only the choices still open on the return are offered
}

// StrategyGroup is a group of the catalog with its strategies.
type StrategyGroup struct {
	ID      string         `json:"id"` // "retirement", "health", "investments", "giving", "timing", "filing", "whatif"
	Title   string         `json:"title"`
	Entries []CatalogEntry `json:"entries"`
}

// CatalogEntry is one strategy (for one person, when it is per person).
type CatalogEntry struct {
	Type       string   `json:"type"`
	Person     string   `json:"person,omitempty"`
	Title      string   `json:"title"`
	Fit        Fit      `json:"fit"`
	Search     []string `json:"search"` // plain words search matches: "401k", "charity", "Roth"
	FilingTime bool     `json:"filingTime"`
	Optimizer  bool     `json:"optimizer"` // the optimizer may pick it (never S02, S06)
	Paying     bool     `json:"paying"`    // S16, S17: changes only when you pay
	Notice     string   `json:"notice,omitempty"`
	// Params are the settings "+ Add" puts in the plan for this entry
	// ({"person": "spouse"}); the card then starts at its most useful amount.
	Params json.RawMessage `json:"params,omitempty"`
}

// DidItRequest adds a filing-time move to the return ("Did it? Add to my return").
type DidItRequest struct {
	Strategy string `json:"strategy"`         // the strategy id inside the plan
	Date     string `json:"date"`             // when it was done (YYYY-MM-DD)
	Amount   int64  `json:"amount,omitempty"` // dollars, when different from the plan
}

// DidItResult says what "Did it? Add to my return" wrote.
type DidItResult struct {
	Words   string  `json:"words"`   // "Added to Details: $3,750 into the health savings account (From plan Max savings, added Feb 20, 2027)"
	Section string  `json:"section"` // the section it was written to
	Box     YearBox `json:"box"`     // your return's new bottom line
}

// FollowUp compares the chosen plan with the real papers (final-ux 8.5).
type FollowUp struct {
	Plan  PlanBand     `json:"plan"`
	Items []FollowItem `json:"items"`
}

// FollowItem is one planned move and what the papers show.
type FollowItem struct {
	Strategy string `json:"strategy"`
	Title    string `json:"title"`
	Planned  int64  `json:"planned"`
	Actual   int64  `json:"actual"`
	State    string `json:"state"` // "done", "partly", "notYet", "open"
	Words    string `json:"words"` // "401(k): planned +$14,500 · Harold's W-2 box 12 D shows $24,500 · done ✓"
	DidIt    bool   `json:"didIt"` // offers "Did it? Add to my return"
}

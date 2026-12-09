package engine

import "seriextax/internal/model"

// Planning shapes (final-ux 7 and 8.2 to 8.4). The planning track (B8) fills
// them.

// OptimizeRequest starts "Find the best plan" (final-ux 7).
type OptimizeRequest struct {
	Goal            string   `json:"goal"`            // "tax" (least tax this year), "twoYears" or "keepPaychecks"
	Cash            int64    `json:"cash"`            // cash you could set aside by the deadlines
	KeepPerPaycheck int64    `json:"keepPerPaycheck"` // keep at least this take-home per paycheck
	PlannedGifts    int64    `json:"plannedGifts"`    // gifts planned anyway, each year
	SellAtLoss      bool     `json:"sellAtLoss"`
	SellAtGain      bool     `json:"sellAtGain"`
	LeaveAlone      []string `json:"leaveAlone"` // groups: "retirement", "health", "investments", "giving", "withholding"
}

// OptimizeJob is a running or finished search.
type OptimizeJob struct {
	ID      string           `json:"id"`
	State   string           `json:"state"` // "running", "done", "stopped" or "failed"
	Tried   int              `json:"tried"`
	Total   int              `json:"total"`
	Seconds float64          `json:"seconds"`
	Message string           `json:"message"` // "Tried 1,284 combinations in 2 seconds. Two plans worth a look (the two-year answer was the same):"
	Answers []OptimizeAnswer `json:"answers"`
	LeftOut []LeftOut        `json:"leftOut"`
	Notice  string           `json:"notice"` // "Suggestions, not tax advice. ..."
}

// OptimizeAnswer is one plan the search found.
type OptimizeAnswer struct {
	Kind     string         `json:"kind"`  // "simple", "most" (most for the year) or "twoYears"
	Title    string         `json:"title"` // "Simple · 2 steps"
	Steps    []AnswerStep   `json:"steps"` // in stack order
	Saving   int64          `json:"saving"`
	AtFiling ResultBox      `json:"atFiling"`
	TakeHome int64          `json:"takeHome"`
	Cash     []CashNeed     `json:"cash"`
	Words    string         `json:"words"`  // "saves $5,188 · refund $3,666 · take-home −$11,310 · cash $0"
	Plan     model.Scenario `json:"plan"`   // the body "Use this plan" saves
	Merged   []string       `json:"merged"` // other answer kinds that were the same plan
	Name     string         `json:"name"`   // the name "Use this plan" gives it: "Suggested, Nov 1" (B8)
}

// AnswerStep is one strategy of an answer.
type AnswerStep struct {
	Type   string `json:"type"`
	Person string `json:"person,omitempty"`
	Title  string `json:"title"`
	Amount int64  `json:"amount"`
	Saving int64  `json:"saving"`
	Words  string `json:"words"` // "Harold's 401(k) +$14,500 (−$3,190)"
}

// LeftOut is a strategy the search did not use, and why.
type LeftOut struct {
	Type  string `json:"type"`
	Title string `json:"title"`
	Why   string `json:"why"` // "never suggested (its payoff comes in later years)"
}

// CompareRequest compares your return with up to four plans (final-ux 8.2).
type CompareRequest struct {
	Plans    []int64 `json:"plans"`
	AllLines bool    `json:"allLines"` // false: only the lines that differ
}

// CompareResult is the Compare view. Column 0 is always your return.
type CompareResult struct {
	Year    int             `json:"year"`
	Columns []CompareColumn `json:"columns"`
	Rows    []CompareRow    `json:"rows"`  // household rows: at filing, tax, take-home, cash, penalty
	Lines   []CompareLine   `json:"lines"` // Form 1040 lines (only those that differ unless allLines)
	Best    int             `json:"best"`  // column with the lowest total tax this year
	Note    string          `json:"note"`
}

// CompareColumn is one column of Compare.
type CompareColumn struct {
	Plan  *PlanBand `json:"plan,omitempty"` // nil for your return
	Label string    `json:"label"`          // "Your return", "Max savings ★"
	Words string    `json:"words"`          // "3 steps", "Max savings + Roth"
	Key   string    `json:"key"`
}

// CompareRow is one household row of Compare.
type CompareRow struct {
	ID    string        `json:"id"`
	Label string        `json:"label"`
	Cells []CompareCell `json:"cells"`
}

// CompareCell is one value of a household row.
type CompareCell struct {
	Value  int64  `json:"value"`
	Change int64  `json:"change"`
	Words  string `json:"words"` // "$24,919 ▼6,013", "Refund $4,491"
	Best   bool   `json:"best"`
}

// CompareLine is one form line across the columns.
type CompareLine struct {
	Ref    string  `json:"ref"`
	Number string  `json:"number"`
	Label  string  `json:"label"`
	Values []int64 `json:"values"`
}

// TwoYearsResult is the Two years view (final-ux 8.3).
type TwoYearsResult struct {
	Plan       PlanBand       `json:"plan"`
	Years      []int          `json:"years"` // [2026, 2027]
	Estimated  bool           `json:"estimated"`
	Assumes    string         `json:"assumes"` // "2027 assumes: the same income, investments and gifts as 2026, ..."
	Moves      []Card         `json:"moves"`   // the timing cards
	Rows       []TwoYearRow   `json:"rows"`
	Sentence   string         `json:"sentence"`
	Deductions []DeductionBar `json:"deductions"`
	BlockSize  int64          `json:"blockSize"` // one block = $2,000
	// Note is the line under the title when next year's amounts are
	// estimates: "2027 uses SerieX estimates until the IRS publishes its
	// amounts (Tax tables)." (B8)
	Note string `json:"note,omitempty"`
}

// TwoYearRow is one row of the two-year table.
type TwoYearRow struct {
	ID    string `json:"id"` // "deduction", "without", "with", "difference"
	Label string `json:"label"`
	This  int64  `json:"this"`
	Next  int64  `json:"next"`
	Both  int64  `json:"both"`
	Words string `json:"words,omitempty"` // "itemized $34,995"
	// The cells in words (B8): "itemized $34,995", "standard $33,200 est.",
	// "$55,290", "−$241"; BothWords is empty where the row has no total.
	ThisWords string `json:"thisWords,omitempty"`
	NextWords string `json:"nextWords,omitempty"`
	BothWords string `json:"bothWords,omitempty"`
}

// DeductionBar is one bar of "Deductions each year, with the moves".
type DeductionBar struct {
	Year   int    `json:"year"`
	Kind   string `json:"kind"` // "itemized", "standard"
	Label  string `json:"label"`
	Amount int64  `json:"amount"`
	Used   bool   `json:"used"`
	Note   string `json:"note,omitempty"`
}

// IncomeSits is "Where your income sits" with the thresholds near you
// (final-ux 8.4).
type IncomeSits struct {
	Plan          *PlanBand    `json:"plan,omitempty"`
	Sentence      string       `json:"sentence"` // "Regular taxable income of $187,222 fills the brackets; ..."
	Brackets      []BracketRow `json:"brackets"` // top bracket first
	GainsSentence string       `json:"gainsSentence"`
	Thresholds    []Threshold  `json:"thresholds"`
}

// BracketRow is one tax bracket and how full it is.
type BracketRow struct {
	Rate   float64 `json:"rate"`
	Label  string  `json:"label"` // "22%", "32% and up"
	From   int64   `json:"from"`
	To     int64   `json:"to"` // 0 for the top
	Filled int64   `json:"filled"`
	State  string  `json:"state"` // "full", "here", "above"
	Words  string  `json:"words"` // "you are here", "starts $24,178 above your regular income"
}

// Threshold is a limit near the household's income.
type Threshold struct {
	ID       string `json:"id"`
	Name     string `json:"name"` // "3.8% tax on investment income"
	Distance int64  `json:"distance"`
	Words    string `json:"words"` // "starts $8,750 above your income (adjusted gross income over $250,000)"
	Rule     string `json:"rule"`
}

// NextThousand is "What the next $1,000 costs": a step chart made from about
// 40 calculator runs (final-ux 8.4).
type NextThousand struct {
	Kind   string      `json:"kind"` // "wages", "ira", "longTermGains" or "deductions"
	Step   int64       `json:"step"` // dollars between points ($50 steps in the Tax Table range)
	Points []NextPoint `json:"points"`
	Words  string      `json:"words"`
}

// NextPoint is the tax on the next $1,000 at one income.
type NextPoint struct {
	Extra int64   `json:"extra"` // dollars added before this point
	Tax   int64   `json:"tax"`   // tax on the next $1,000 here
	Rate  float64 `json:"rate"`
}

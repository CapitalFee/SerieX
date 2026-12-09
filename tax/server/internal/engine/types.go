package engine

// The JSON shapes of the engine. web/src/api/engine.ts mirrors every type in
// this file and in plan.go, planning.go and print.go field for field (checked
// by typescript_test.go). Money is whole dollars (int64) unless a field name
// ends in Cents. Lists are never null.

// YearResult is everything the screens show about one tax year: your return,
// or a plan's what-if on top of it. The browser computes nothing itself
// (final-ux 4.1 rule 6): every number, color family, line tag, trace and
// finding comes from here.
type YearResult struct {
	Household string `json:"household"`
	Year      int    `json:"year"`
	Kind      string `json:"kind"` // the year's kind: "return", "planning" or "prior"
	// Plan is set when this is a plan's what-if; nil for your return.
	Plan *PlanBand `json:"plan,omitempty"`
	// Key identifies the inputs: two results with the same key have the
	// same numbers. Clients compare keys to drop out-of-date answers.
	Key      string  `json:"key"`
	Computed string  `json:"computed"` // RFC 3339 time the numbers were figured
	Millis   float64 `json:"millis"`   // how long figuring took (load, calculator, assembly)
	Cached   bool    `json:"cached"`   // served from the cache
	Today    string  `json:"today"`    // the date days-left counts start from (YYYY-MM-DD)
	Layout   string  `json:"layout"`   // "2025" or "2026": which form revision's line numbers apply
	Filed    string  `json:"filed,omitempty"`

	Tables     TablesLine        `json:"tables"`
	ResultBox  ResultBox         `json:"resultBox"`
	Status     Status            `json:"status"`
	Totals     Totals            `json:"totals"`
	Summary    []SummaryRow      `json:"summary"`
	Forms      []FormView        `json:"forms"`
	Unused     []FormView        `json:"unused"`
	AllForms   []FormState       `json:"allForms"`
	Worksheets []Worksheet       `json:"worksheets"`
	Sources    map[string]Source `json:"sources"`
	Boxes      []BoxDestination  `json:"boxes"`
	Meter      DeductionMeter    `json:"meter"`
	Numbers    []NumberGroup     `json:"numbers"`
	Workpaper  Workpaper         `json:"workpaper"`
	Findings   []Finding         `json:"findings"`
	Counts     FindingCounts     `json:"counts"`
	Changes    *YearChanges      `json:"changes,omitempty"`
	// LastYear is "Last year in 8 numbers" as used, each with where it came
	// from (filled in from last year's return in this file, or typed).
	LastYear LastYearNumbers `json:"lastYear"`
	// LastYearDocs pairs this year's documents with last year's, box by box,
	// when last year's return is in this file (Documents: "last year
	// 146,300.00 · up 3.9% · Use", Ctrl+' copies it; final-ux 3.4, 4.2).
	LastYearDocs []LastYearDocument `json:"lastYearDocs"`
	// Separate compares filing jointly with filing separately (Details,
	// Choices on the return: "Joint saves $1,140 compared with separate";
	// final-ux 3.5). Only on your return of a married couple filing jointly;
	// nil otherwise, and in a plan (a plan's moves change the joint return
	// only).
	Separate *SeparateComparison `json:"separate,omitempty"`
	// TypedOver and LineNotes are preparer mode's "Typed over" and "Notes"
	// tabs (final-ux 2.5, 3.6; see preparer.go). Empty until the model and
	// the calculator carry typed-over amounts.
	TypedOver []TypedOverRow `json:"typedOver"`
	LineNotes []LineNote     `json:"lineNotes"`
	Notes     []Note         `json:"notes"`
	// Pending names the parts this version does not figure yet (for example
	// "findings" before the findings track lands), so screens can say so
	// instead of showing an empty list as if nothing were wrong.
	Pending []string `json:"pending"`
}

// PlanBand names the plan a what-if result belongs to (the purple band).
type PlanBand struct {
	ID      int64  `json:"id"`   // the saved plan (scenario) id; 0 for an unsaved plan
	Name    string `json:"name"` // "Max savings"
	Chosen  bool   `json:"chosen"`
	Unsaved bool   `json:"unsaved"` // figured from edits not saved yet
	Band    string `json:"band"`    // "PLAN · Max savings — a what-if, not your return."
	Moves   []Move `json:"moves"`   // the strategies applied, in stack order
}

// Move is one strategy applied in a plan's what-if.
type Move struct {
	ID    string `json:"id"`    // the strategy id inside the plan
	Type  string `json:"type"`  // "s01" ... "s19" (final-ux ids in lowercase)
	Title string `json:"title"` // "Put more into Harold's 401(k)"
	Words string `json:"words"` // "Extra before tax $14,500"
}

// TablesLine is the footer's dated sources for the year.
type TablesLine struct {
	Year      int    `json:"year"`
	Status    string `json:"status"`  // "final" or "estimate" (2027 inflation amounts)
	Amounts   string `json:"amounts"` // "2026 tax amounts published by the IRS (Revenue Procedure 2025-32, Notice 2025-67)"
	Forms     string `json:"forms"`   // "forms: IRS drafts", "forms: final", "no IRS forms yet: planning only"
	Checked   string `json:"checked"` // date the sources were last checked (YYYY-MM-DD)
	Text      string `json:"text"`    // the whole line: amounts · forms · checked Nov 1, 2026
	Estimated bool   `json:"estimated"`
}

// ResultBox is the bottom line in the household bar (final-ux 2.2).
type ResultBox struct {
	State    string `json:"state"`    // "refund", "owe", "even", or "prior" for a year filed elsewhere (its key numbers only)
	Amount   int64  `json:"amount"`   // never negative: the refund or the amount owed
	Headline string `json:"headline"` // "Refund so far $1,668", "You owe $443", "Expected refund $2,229 est.", "Refund with this plan $4,491"
	Second   string `json:"second"`   // "Total tax $30,932"
	Hover    string `json:"hover"`    // "Total tax $30,932 · paid during the year $32,600 · difference: refund $1,668. ..."
	SoFar    bool   `json:"soFar"`    // an estimate, expected document or open question is used
	Estimate bool   `json:"estimate"` // show the Estimate tag
	TotalTax int64  `json:"totalTax"`
	Paid     int64  `json:"paid"`     // paid during the year (line 33)
	Planning bool   `json:"planning"` // a planning-only year: amounts are estimates
	Filed    string `json:"filed,omitempty"`
	Plan     string `json:"plan,omitempty"` // the plan's name in a what-if
}

// Status counts what keeps the return from being final (final-ux 2.2, 9.2).
type Status struct {
	Estimates int          `json:"estimates"`
	Expected  int          `json:"expected"`
	Questions int          `json:"questions"`
	Items     []StatusItem `json:"items"`
}

// StatusItem is one estimate, expected document or open question.
type StatusItem struct {
	ID          string `json:"id"`             // stable id
	Kind        string `json:"kind"`           // "estimate", "expected" or "question"
	Code        string `json:"code,omitempty"` // the finding it belongs to: "D01", "D02", "D06", "D11"...
	DocumentID  int64  `json:"documentId,omitempty"`
	DocKind     string `json:"docKind,omitempty"` // the document kind, or "section"
	Topic       string `json:"topic,omitempty"`
	Person      string `json:"person,omitempty"`
	Field       string `json:"field,omitempty"`      // the box or entry it is about
	Title       string `json:"title"`                // "Harold's W-2 is an estimate"
	Amount      int64  `json:"amount,omitempty"`     // dollars
	Assumption  string `json:"assumption,omitempty"` // what is counted until the question is answered
	Arrives     string `json:"arrives,omitempty"`    // when an expected document usually comes
	LastYear    int64  `json:"lastYear,omitempty"`   // last year's amount, offered as an estimate (dollars)
	LastYearDoc int64  `json:"lastYearDoc,omitempty"`
}

// Totals are the return at a glance (whole dollars).
type Totals struct {
	TotalIncome       int64  `json:"totalIncome"`   // Form 1040 line 9
	Adjustments       int64  `json:"adjustments"`   // line 10
	AGI               int64  `json:"agi"`           // line 11a (2025: 11)
	DeductionKind     string `json:"deductionKind"` // "standard" or "itemized"
	Deduction         int64  `json:"deduction"`     // line 12e plus 12f (2026 on)
	Standard          int64  `json:"standard"`      // the standard deduction, figured even when not used
	Itemized          int64  `json:"itemized"`      // Schedule A total, figured even when not used
	CashGifts         int64  `json:"cashGifts"`     // 2026 line 12f
	OtherDeductions   int64  `json:"otherDeductions"`
	TaxableIncome     int64  `json:"taxableIncome"` // line 15
	Tax               int64  `json:"tax"`           // line 16
	TaxMethod         string `json:"taxMethod"`
	Credits           int64  `json:"credits"`       // line 21
	AdditionalTax     int64  `json:"additionalTax"` // line 17: the alternative minimum tax and the other additions of Schedule 2 Part I
	OtherTaxes        int64  `json:"otherTaxes"`    // line 23
	TotalTax          int64  `json:"totalTax"`      // line 24 (2026: 24a plus 24b, the 24c the refund math uses)
	Payments          int64  `json:"payments"`      // line 33
	Withheld          int64  `json:"withheld"`      // line 25d
	Estimated         int64  `json:"estimated"`     // line 26
	RefundableCredits int64  `json:"refundableCredits"`
	Overpaid          int64  `json:"overpaid"`          // line 34
	Refund            int64  `json:"refund"`            // line 35a
	AppliedToNextYear int64  `json:"appliedToNextYear"` // line 36
	Owed              int64  `json:"owed"`              // line 37
	// TaxOnNext100 is the tax on the next $100 of ordinary income, in
	// dollars (the marginal rate in dollars, final-ux 1.2).
	TaxOnNext100  int64   `json:"taxOnNext100"`
	MarginalRate  float64 `json:"marginalRate"`
	ShareOfIncome float64 `json:"shareOfIncome"` // total tax over total income
	Bracket       Bracket `json:"bracket"`
}

// Bracket is where the last dollar of taxable income falls.
type Bracket struct {
	OrdinaryIncome     int64   `json:"ordinaryIncome"`
	Rate               float64 `json:"rate"`
	From               int64   `json:"from"`
	To                 int64   `json:"to"` // 0 for the top bracket
	Room               int64   `json:"room"`
	PreferentialIncome int64   `json:"preferentialIncome"` // qualified dividends and net capital gain
	CapitalGainRate    float64 `json:"capitalGainRate"`
}

// SummaryRow is one row of the plain summary (final-ux 3.6).
type SummaryRow struct {
	ID     string `json:"id"`            // "totalIncome", "adjustments", "agi", "deductions", "taxableIncome", "tax", "credits", "otherTaxes", "totalTax", "paid", "result"
	Op     string `json:"op"`            // "", "+", "−" or "="
	Label  string `json:"label"`         // "Total income", "Refund so far"
	Amount int64  `json:"amount"`        // never negative; Op says how it counts
	Words  string `json:"words"`         // "wages, interest, dividends, IRA payout, gains"
	Line   string `json:"line"`          // the line it explains: "f1040:9"
	Tag    string `json:"tag,omitempty"` // the line number shown with it: "24a"
}

// FormView is one form instance of the return, drawn like the paper.
type FormView struct {
	ID       string `json:"id"` // IRS file stem: "f1040sb"
	Copy     int    `json:"copy"`
	Owner    string `json:"owner,omitempty"` // "taxpayer" or "spouse" on per-person forms
	Title    string `json:"title"`           // "Schedule B (Form 1040)"
	Tab      string `json:"tab"`             // "Schedule B", or "Form 8949 (page 2 of 3)"
	Name     string `json:"name"`            // "Interest and Ordinary Dividends"
	Sequence string `json:"sequence,omitempty"`
	Revision string `json:"revision,omitempty"` // "2026dft"; empty when the IRS has not posted the form
	Draft    bool   `json:"draft"`
	Missing  string `json:"missing,omitempty"` // why the year has no IRS version of the form
	Why      string `json:"why"`               // why the return includes it
	// File is the file the form prints in (final-ux 9.1, 9.3): "return" (mailed
	// with the return), "payments" (Form 1040-V and the Form 1040-ES
	// vouchers, never attached) or "extension" (Form 4868).
	File   string            `json:"file"`
	Reason string            `json:"reason,omitempty"` // on an unused form: why it does not count
	Lines  []Line            `json:"lines"`            // in paper order; lines with an amount
	Checks map[string]bool   `json:"checks"`
	Text   map[string]string `json:"text"`
}

// Line is one line of a form or worksheet.
type Line struct {
	Key      string        `json:"key"`                // the line key: "2b", "p1.row3.h", "ws.qdcg.25"
	Ref      string        `json:"ref"`                // form and key: "f1040:2b" ("f8949#1:p1.row3.h" for a later copy)
	Number   string        `json:"number"`             // the printed line number to show: "2b"; "" when the box has none
	Printed  string        `json:"printed"`            // the label printed on the form
	Label    string        `json:"label"`              // plain words: "Taxable interest"
	Value    int64         `json:"value"`              // whole dollars, losses negative
	Was      *int64        `json:"was,omitempty"`      // in a plan: the value on your return, when different
	Family   string        `json:"family"`             // trace family: wages, interest, dividends, sales, retirement, paid, answer, other
	Families []FamilyShare `json:"families,omitempty"` // when several families feed it (the stacked bar)
	Trace    []string      `json:"trace"`              // Src keys of the amounts that feed it (see Sources)
	Estimate bool          `json:"estimate,omitempty"` // fed by an estimate
	Question string        `json:"question,omitempty"` // fed by an amount with an open question (its status id)
	// TypedOver is set when a preparer typed over the amount (preparer mode:
	// the hatched corner); see preparer.go.
	TypedOver *TypedOver `json:"typedOver,omitempty"`
	Explain   Explain    `json:"explain"`
}

// FamilyShare is how much of a line's sources come from one family.
type FamilyShare struct {
	Family string `json:"family"`
	Cents  int64  `json:"cents"`
}

// Explain is "Explain this line" (P1).
type Explain struct {
	Formula string         `json:"formula"`        // in plain words, from the calculator
	Math    string         `json:"math,omitempty"` // "Line 9 total income 247,600 − line 10 adjustments 6,350 = 241,250"
	Inputs  []ExplainInput `json:"inputs"`
	Rule    string         `json:"rule"`             // the form or instruction that gives the rule
	UsedOn  []string       `json:"usedOn"`           // refs of the lines that use this one
	Change  string         `json:"change,omitempty"` // "Can you change it?"
	// How is line 16's "How it is figured" (final-ux 3.6): the rates on each
	// part of taxable income, or the Tax Table row.
	How   string `json:"how,omitempty"`
	Sheet string `json:"sheet,omitempty"` // id of the worksheet that figures it
}

// ExplainInput is one amount a line uses.
type ExplainInput struct {
	Label string `json:"label"`
	Cents int64  `json:"cents"`
	Src   string `json:"src,omitempty"`  // an amount from a document box, an answer or a plan move (see Sources)
	Line  string `json:"line,omitempty"` // another line: "f1040:11a"
}

// FormState says whether a form is in the return, and why not ("All forms").
type FormState struct {
	ID     string `json:"id"`
	Title  string `json:"title"`
	Tab    string `json:"tab"`
	State  string `json:"state"` // "included", "unused" (figured, does not count) or "notNeeded"
	Reason string `json:"reason"`
}

// Worksheet is a filled IRS worksheet, line by line.
type Worksheet struct {
	ID    string `json:"id"`   // "qdcg", "ssb", "sdtw"...
	Form  string `json:"form"` // the form whose line it figures
	Title string `json:"title"`
	Rule  string `json:"rule"`
	Note  string `json:"note,omitempty"` // "2025 worksheet with 2026 amounts; ..."
	Lines []Line `json:"lines"`
}

// Source is where one input amount came from: a document box, an answer in
// Details, or a plan move.
type Source struct {
	Src        string   `json:"src"`
	DocumentID int64    `json:"documentId,omitempty"`
	Kind       string   `json:"kind"` // document kind ("w2"), "section" for Details, "plan" for a plan move
	Section    string   `json:"section,omitempty"`
	Topic      string   `json:"topic,omitempty"`
	Field      string   `json:"field"`            // the box or field key: "box1", "b.sales.0.proceeds"
	Box        string   `json:"box,omitempty"`    // printed box number: "1", "12 D"
	Label      string   `json:"label"`            // printed label or the answer's words
	Document   string   `json:"document"`         // the document's label in the list ("W-2 Brightline")
	Form       string   `json:"form,omitempty"`   // the printed form name ("Form 1099-DIV")
	Issuer     string   `json:"issuer,omitempty"` // the payer, employer, lender or school
	Owner      string   `json:"owner,omitempty"`
	Cents      int64    `json:"cents"`
	Family     string   `json:"family"`
	Estimate   bool     `json:"estimate,omitempty"`
	WhatIf     bool     `json:"whatIf,omitempty"`   // a plan's "what if" fact
	Question   string   `json:"question,omitempty"` // id of the open question this amount waits on
	Note       string   `json:"note,omitempty"`     // how a derived amount was worked out
	Parts      []string `json:"parts,omitempty"`    // a sum's parts (Src keys); traces list the parts
	Strategy   string   `json:"strategy,omitempty"` // plan moves: the strategy id in the plan
}

// BoxDestination is where one document box with an amount goes (final-ux 4.1
// rule 3: "→ Schedule A 8a · not used: the standard deduction is larger").
type BoxDestination struct {
	DocumentID int64    `json:"documentId"`
	Field      string   `json:"field"`
	Box        string   `json:"box"`
	Label      string   `json:"label"`
	Cents      int64    `json:"cents"`
	Src        string   `json:"src,omitempty"`
	Form       string   `json:"form,omitempty"` // destination form id; empty when it goes nowhere
	Line       string   `json:"line,omitempty"` // destination line key
	Adds       int64    `json:"adds"`           // cents it adds to that line (negative for a cost; 0 when it only informs)
	Tag        string   `json:"tag"`            // "→ 3b", "→ 7a through Schedule D", "not taxed"
	Used       bool     `json:"used"`
	Why        string   `json:"why,omitempty"` // why it does not count
	AlsoOn     []string `json:"alsoOn"`        // other forms the amount also appears on ("Schedule B")
}

// DeductionMeter compares the standard deduction with itemizing (final-ux 3.5).
type DeductionMeter struct {
	Standard      int64  `json:"standard"`      // the standard deduction (line 12e when used)
	CashGifts     int64  `json:"cashGifts"`     // 2026 line 12f, counted only with the standard deduction
	HasCashGifts  bool   `json:"hasCashGifts"`  // the year's form has line 12f (2026 on)
	StandardTotal int64  `json:"standardTotal"` // standard plus cash gifts
	Itemized      int64  `json:"itemized"`      // Schedule A total (gifts after the 2026 0.5% floor)
	Used          string `json:"used"`          // "standard" or "itemized"
	Difference    int64  `json:"difference"`    // how much larger the used one is
	Choice        string `json:"choice"`        // the household's choice: "auto", "standard" or "itemize"
	Words         string `json:"words"`
}

// NumberGroup is one block of "Your numbers" (final-ux 3.5). The rows that
// are not marked compare add up to Total; the deduction group's Total is Form
// 1040 line 14 (the deduction used, line 12f, and lines 13a and 13b).
type NumberGroup struct {
	ID    string      `json:"id"`    // "income", "adjustments", "deduction", "credits", "otherTaxes", "payments"
	Title string      `json:"title"` // "Income"
	Rows  []NumberRow `json:"rows"`
	Total int64       `json:"total"`
}

// NumberRow is one row of "Your numbers".
type NumberRow struct {
	Label    string `json:"label"`
	Amount   int64  `json:"amount"`
	Line     string `json:"line"`
	Estimate bool   `json:"estimate,omitempty"`
	Question string `json:"question,omitempty"`
	Note     string `json:"note,omitempty"` // "used", "$3,556 less"
	// Compare marks a row shown only to compare: the deduction not used
	// ("Itemizing 30,344 ($3,556 less)"). It is not added to the total.
	Compare bool `json:"compare,omitempty"`
}

// Workpaper is the summary of every amount by topic with its source and
// line, and the tie-out (final-ux 3.5, printed in Your copy).
type Workpaper struct {
	Groups  []WorkpaperGroup `json:"groups"`
	TieOut  []TieOut         `json:"tieOut"`
	TiesOut bool             `json:"tiesOut"`
	Words   string           `json:"words"` // "Ties out: 1a ✓ 2b ✓ 3a ✓"
}

// WorkpaperGroup is one topic of the workpaper.
type WorkpaperGroup struct {
	ID    string         `json:"id"`
	Title string         `json:"title"`
	Rows  []WorkpaperRow `json:"rows"`
}

// WorkpaperRow is one amount with its source and line.
type WorkpaperRow struct {
	Src        string   `json:"src"`
	Label      string   `json:"label"`
	Source     string   `json:"source"` // "W-2 · Brightline Logistics · box 1"
	DocumentID int64    `json:"documentId,omitempty"`
	Cents      int64    `json:"cents"`
	Lines      []string `json:"lines"` // refs of the lines it feeds
	Tag        string   `json:"tag"`   // "→ 1a"
	Used       bool     `json:"used"`
	Why        string   `json:"why,omitempty"`
	Estimate   bool     `json:"estimate,omitempty"`
	Question   string   `json:"question,omitempty"`
}

// TieOut checks one Form 1040 line against the amounts that feed it.
type TieOut struct {
	Line    string `json:"line"`   // "f1040:1a"
	Number  string `json:"number"` // "1a"
	Label   string `json:"label"`
	Sources int64  `json:"sources"` // the amounts that feed it, added with their cents and rounded
	Value   int64  `json:"value"`   // the line
	OK      bool   `json:"ok"`
	Words   string `json:"words"` // "Wages: 214,880 from 2 amounts ✓" or what differs and why
}

// Finding is one item of the findings catalog (final-ux 5). The findings
// track fills them; the engine carries them and their counts.
type Finding struct {
	ID    string `json:"id"`   // stable id: code plus what it is about ("D01:doc:12")
	Code  string `json:"code"` // "D01"
	Kind  string `json:"kind"` // "fix", "waiting", "check", "notCovered", "save" or "note"
	Title string `json:"title"`
	Why   string `json:"why,omitempty"`
	// Next is the action in a few words, for Home's "Next for this
	// household" ("answer 2 questions about Maria's IRA payout"); Home uses
	// the title when it is empty.
	Next     string          `json:"next,omitempty"`
	AtStake  int64           `json:"atStake,omitempty"` // dollars at stake, from a second run with the other answer
	Blocks   bool            `json:"blocks"`            // blocks a final copy
	Buttons  []FindingButton `json:"buttons"`
	Target   *Target         `json:"target,omitempty"`   // where the main button puts focus
	Decision *Decision       `json:"decision,omitempty"` // "Checked" or "Not for us"
}

// FindingButton is one button of a finding; the first is the main one.
type FindingButton struct {
	ID     string  `json:"id"`    // "open", "answer", "tryInPlan", "notForUs", "markChecked", ...
	Label  string  `json:"label"` // "Open the W-2"
	Target *Target `json:"target,omitempty"`
	// Decide is the decision the button saves ("checked" or "dismissed";
	// internal/findings/buttons.go lists the button ids). Note is the note
	// saved with it; a "checked" button without one asks for a short note.
	Decide string `json:"decide,omitempty"`
	Note   string `json:"note,omitempty"`
}

// Target is a place in the app a button or link goes to.
type Target struct {
	Kind       string `json:"kind"` // "document", "topic", "line", "strategy", "print", "people", "plan", "help"
	DocumentID int64  `json:"documentId,omitempty"`
	Field      string `json:"field,omitempty"`
	Topic      string `json:"topic,omitempty"`
	Line       string `json:"line,omitempty"`
	Strategy   string `json:"strategy,omitempty"`
	Person     string `json:"person,omitempty"`
}

// Decision is what the household said about a finding.
type Decision struct {
	Status string `json:"status"` // "checked" or "dismissed" ("Not for us")
	Note   string `json:"note"`
	At     string `json:"at"`
}

// FindingCounts counts the open findings by kind.
type FindingCounts struct {
	Open       int    `json:"open"`
	Fix        int    `json:"fix"`
	Waiting    int    `json:"waiting"`
	Check      int    `json:"check"`
	NotCovered int    `json:"notCovered"`
	Save       int    `json:"save"`
	Note       int    `json:"note"`
	Checked    int    `json:"checked"`
	Dismissed  int    `json:"dismissed"`
	Blocking   int    `json:"blocking"`
	Worst      string `json:"worst"` // the worst open kind, "" when none
	Words      string `json:"words"` // "4 findings · 1 to fix"
}

// YearChanges are the lines that moved from last year (final-ux 3.6).
type YearChanges struct {
	From  int         `json:"from"`  // last year
	Short bool        `json:"short"` // only "Last year in 8 numbers" is in the file
	Rows  []ChangeRow `json:"rows"`
}

// LastYearDocument is last year's copy of one of this year's documents: the
// same kind, owner and payer, from last year's return in this household file.
type LastYearDocument struct {
	DocumentID         int64         `json:"documentId"`         // this year's document
	LastYearDocumentID int64         `json:"lastYearDocumentId"` // last year's
	Year               int           `json:"year"`               // last year
	Label              string        `json:"label"`              // last year's document label
	Boxes              []LastYearBox `json:"boxes"`              // every box of last year's document with an amount, in its order
}

// LastYearBox is one box of last year's document next to this year's.
type LastYearBox struct {
	Field string `json:"field"` // the box in last year's document ("box1", "div.box1a", "box12.0.amount")
	// ThisField is the same box in this year's document: the field "Use"
	// fills. For a row of a list (a box 12 code, a sale) it is this year's
	// row with the same box and code, "" when this year has none.
	ThisField string `json:"thisField"`
	Box       string `json:"box"`   // printed box: "1", "12 D"
	Label     string `json:"label"` // printed label
	Cents     int64  `json:"cents"` // last year's amount: what "Use" copies
	ThisCents int64  `json:"thisCents"`
	// Change compares this year's amount with last year's: "up 3.9%", "down
	// 12.0%", "same"; "" while this year's box is empty.
	Change string `json:"change"`
	Words  string `json:"words"` // "last year 146,300.00 · up 3.9%"
}

// SampleState says whether a household is the sample household (final-ux
// 3.1): inside it a banner says so and File > Start the Sample Over applies.
type SampleState struct {
	Sample bool   `json:"sample"`
	Banner string `json:"banner"` // SampleBanner; "" when not the sample
}

// SampleBanner is the banner inside the sample household (final-ux 3.1).
const SampleBanner = "This is the sample household. Changes are kept until you choose File > Start the Sample Over."

// NewSampleState answers whether a household is the sample.
func NewSampleState(sample bool) SampleState {
	if !sample {
		return SampleState{}
	}
	return SampleState{Sample: true, Banner: SampleBanner}
}

// ChangeRow is one line that moved more than 10% and $500.
type ChangeRow struct {
	ID      string  `json:"id"`
	Label   string  `json:"label"`
	Line    string  `json:"line"` // this year's ref
	Last    int64   `json:"last"`
	This    int64   `json:"this"`
	Change  int64   `json:"change"`
	Percent float64 `json:"percent"`
	Reason  string  `json:"reason"`
}

// Note is an assumption, a limit that applied, or something the calculator
// could not handle.
type Note struct {
	Kind    string `json:"kind"` // "assumption", "limit", "unsupported", "review", "estimate"
	Form    string `json:"form,omitempty"`
	Line    string `json:"line,omitempty"`
	Message string `json:"message"`
}

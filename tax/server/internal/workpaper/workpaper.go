// Package workpaper turns one tax year's saved data (the people, the year's
// sections and documents, last year's numbers and a plan's "what if" facts)
// into the calculator's input, and keeps a record of where every amount came
// from: the document box, the Details topic, last year's return, or a plan.
//
// Build returns a Result:
//   - Input is calc.Input. Every amount carries a Src string that names its
//     source ("doc:12:box1", "doc:12:div.box1a", "section:charity:gifts.0.amount",
//     "prior:shortTermLossCarryover", "lastyear:f1040sd:ws.cloc.8"); when several
//     boxes feed one calculator amount (state tax from every W-2, for example)
//     the Src is a sum ("sum:itemized.stateLocalIncomeTax") whose Source lists
//     its parts.
//   - Sources describes each Src: document, box, printed label, owner, amount,
//     trace family (the color family of final-ux 4.1).
//   - Boxes lists every document box with an amount and where it goes: the
//     form and line it is meant for, or why it goes nowhere ("not taxed: it
//     lowers what the shares cost"). Resolve fills in, from a calculator result,
//     the line each amount really reached and whether that form is used.
//   - Status lists the estimates, the expected documents and the open questions
//     (amounts counted with an assumption until a question is answered), each
//     with a stable id.
//   - Issues lists missing facts the findings report (no date of birth, the
//     digital asset question unanswered, a car loan without its vehicle number).
//   - Input also carries the specialist forms' own inputs (SelfEmployment for
//     Schedule C, SE and Form 8995; OtherTaxForms for Forms 8606, 5329, 8959;
//     CreditForms for Forms 2441, 8863, 8880 and the earned income credit;
//     PaymentForms for Forms 8889, 2210, 1040-ES, 4868 and 8283). Facts keeps
//     the same facts by person and document, with sources, for the findings
//     and the plans (pay stub projections, workplace plan contributions).
//   - Separate holds the two returns of a married couple filing separately, for
//     the comparison with filing jointly.
//
// On a return filed separately, a joint item counts with the taxpayer's share:
// its source carries that share (with a note) and its box adds only that share
// to the line, so the lines tie out; the spouse's own items name no line and
// say they belong on the spouse's return. Last year's numbers and the payment
// sent with an extension are the filer's own, in full, except last year's tax
// for the underpayment penalty after a joint year: the filer's share of it
// (Publication 505). A joint item that is all one spouse's (a share of 100%)
// is nothing on the other spouse's separate return.
//
// Last year's tax for the underpayment penalty and the safe estimated-payment
// amount (Form 2210 line 8, Form 1040-ES line 12b) is the total tax less the
// refundable credits (LastYear.PenaltyTax); LastYear.TotalTax is line 24, as
// shown.
//
// NextYear sets up the next tax year from this one (final-ux 10), and
// EstimateFromPayStub projects a W-2 from a pay stub (dialog D3).
//
// Money is int64 cents, as in the household file; nothing is rounded here (the
// calculator adds cents and rounds each form line). Losses are negative in the
// household file and are turned into the calculator's own signs here.
package workpaper

import (
	"fmt"

	"seriextax/internal/calc"
	"seriextax/internal/model"
)

// YearData is one tax year's saved data, decoded.
type YearData struct {
	Year int
	// Kind is the year's kind: "return", "planning" or "prior" (last year's
	// key numbers only).
	Kind string
	// Today is the date the household works on (YYYY-MM-DD): it decides which
	// planned estimated payments are still ahead and dates the estimates that
	// NextYear makes. Empty means the real date.
	Today     string
	People    model.People
	Sections  Sections
	Documents []Document
	// WhatIf are the "what if" facts of the plan being evaluated (strategy
	// S19). They change this run only; the household file is never touched.
	WhatIf []WhatIf
	// Prior is last year's full data when the household holds last year as a
	// return ("Add the full 2025 return"); nil otherwise. Last year's numbers
	// are then figured from that return instead of the "prior" section.
	Prior *YearData
}

// Sections are the year's sections, decoded. A section never saved is its
// zero value.
type Sections struct {
	Profile     model.Profile
	Income      model.Income
	Adjustments model.Adjustments
	Itemized    model.Itemized
	Charity     model.Charity
	Business    model.Business
	Estimates   model.Estimates
	HSA         model.HSA
	IRA         model.IRA
	Education   model.Education
	Childcare   model.Childcare
	Prior       model.Prior
	Print       model.Print
	Review      model.Review
	Planning    model.Planning
}

// Document is one saved document with its decoded body: a pointer to the model
// type of its kind (*model.FormW2, *model.CompositeStatement...). A value of
// that type, or the raw JSON body (json.RawMessage or []byte), is accepted too.
type Document struct {
	ID    int64
	Kind  string
	Label string
	// Owner is "taxpayer", "spouse", "joint" or a dependent's id.
	Owner string
	Sort  int64
	Data  any
}

// WhatIf is one "what if" fact of a plan (strategy S19): an amount added to
// this run only. Kind says what it is (the What* constants); Person is
// "taxpayer" or "spouse" where it matters ("" means the taxpayer); Amount is
// cents (a loss or a smaller amount is negative where Kind allows it).
type WhatIf struct {
	Kind   string `json:"kind"`
	Person string `json:"person"`
	Amount int64  `json:"amount"`
	Label  string `json:"label"`
	// Date is when the fact would happen (YYYY-MM-DD; "" when it doesn't
	// matter), shown with the fact.
	Date string `json:"date,omitempty"`
}

// What-if kinds.
const (
	WhatWages          = "wages"     // more W-2 pay (a raise, a bonus): Form 1040 line 1a
	WhatIncome         = "income"    // other income: Schedule 1 line 8z
	WhatInterest       = "interest"  // taxable interest: line 2b
	WhatDividends      = "dividends" // ordinary dividends that are not qualified: line 3b
	WhatQualifiedDivs  = "qualifiedDividends"
	WhatShortTermGain  = "shortTermGain"  // a sale's short-term gain (negative: a loss)
	WhatLongTermGain   = "longTermGain"   // a sale's long-term gain (negative: a loss)
	WhatRetirement     = "retirement"     // a taxable IRA payout: lines 4a and 4b
	WhatSocialSecurity = "socialSecurity" // Social Security benefits: line 6a
	WhatUnemployment   = "unemployment"   // Schedule 1 line 7
	WhatGift           = "gift"           // a cash gift to charity
	WhatWithholding    = "withholding"    // more federal tax withheld from pay
)

// Result is the calculator input with the record of where every amount came from.
type Result struct {
	Year    int
	Input   calc.Input
	Sources map[string]Source
	Boxes   []BoxDestination
	Status  Status
	Issues  []Issue
	// Notes are assumptions the workpaper made, in plain words ("Leo counts as
	// a dependent: a full-time student under 24.").
	Notes []Note
	// Facts are inputs of the specialist forms and of the plans.
	Facts Facts
	// LastYear is last year's key numbers as used ("Last year in 8 numbers"),
	// each with where it came from.
	LastYear LastYear
	// Answers are the yes/no questions printed on the form, as worked out
	// (the digital asset question is "Yes" when a Form 1099-DA is entered).
	Answers Answers
	// Separate is the two separate returns of a married couple (taxpayer and
	// spouse each filing separately), for the filing-separately comparison;
	// nil for a household with no spouse.
	Separate *Separate
	// Matches maps a document id of this year to the matching document of last
	// year (same kind, owner and issuer), when last year's return is in the file.
	Matches map[int64]int64

	ledger *ledger // kept so the separate returns can be split another way
}

// Source is where one input amount came from.
type Source struct {
	Src        string
	DocumentID int64
	// Kind is the document kind for a document box, "section" for a Details
	// entry, "prior" for last year's numbers as typed, "lastyear" for a number
	// figured from last year's return, "whatif" for a plan's what-if fact,
	// "paystub" for a W-2 box projected from its pay stub, and "sum" for an
	// amount made of several sources (Parts).
	Kind     string
	Section  string // the section name for a Details entry
	Topic    string // the Details topic (Topic* constants)
	Field    string // the JSON path inside the document or section ("div.box1a", "gifts.0.amount")
	Box      string // the printed box number ("1a"), "" for a SerieX question
	Label    string // the box's label as printed, or the entry's plain name
	Document string // the document's label in the list ("W-2 Brightline")
	Form     string // the printed form name ("Form 1099-DIV")
	Issuer   string // the payer, employer, lender or school
	Owner    string // "taxpayer", "spouse", "joint" or a dependent's id
	Cents    int64
	Family   string // trace family (Family* constants)
	Estimate bool   // the document is an estimate
	WhatIf   bool   // a plan's what-if fact
	Question string // the id of the open question this amount waits on
	Note     string // how a derived amount was worked out
	Parts    []string
}

// BoxDestination is where one document box with an amount goes.
type BoxDestination struct {
	DocumentID int64
	Field      string
	Box        string
	Label      string
	Cents      int64
	Src        string // the Src the amount travels under ("" when it does not reach the calculator)
	Form       string // the form it is meant for ("f1040", "f1040sa"); "" when none
	Line       string // that form's line key for the year ("1a", "8a")
	Path       string // the destination as shown: "→ 1a", "→ 7a through Schedule D", "→ Schedule A 8a"
	// Adds is what the amount adds to Form/Line, in cents: the amount, less
	// for a cost or an amount repaid, and 0 when it only informs or when the
	// line is figured from it rather than added up (a limited deduction). On
	// a return filed separately a joint amount adds only the taxpayer's share
	// (Cents stays the box as printed). The amounts sent to a line with Adds
	// tie out with it (the workpaper's tie-out); a tie-out must read Adds,
	// not work it out from Cents.
	Adds   int64
	Used   bool   // the amount reaches the return (Resolve sets it from a calculator result)
	Why    string // why it is not used or goes nowhere, in plain words
	AlsoOn []string
	Owner  string
	Family string
	// Section and Topic name the Details entry of an amount answered in
	// Details (DocumentID 0); "prior" is Last year in 8 numbers.
	Section string
	Topic   string

	sign int64 // what the amount does to a line it adds to: 1, -1, or 0 when it only informs
	// kept is the part of Cents this return uses: all of it, the taxpayer's
	// share of a joint item on a separate return, or nothing for an item
	// that belongs on the spouse's return.
	kept int64
}

// Status lists the estimates, expected documents and open questions.
type Status struct {
	Estimates []StatusItem
	Expected  []StatusItem
	Questions []StatusItem
}

// Count is how many estimates, expected documents and open questions the
// return uses; while it is more than zero the result is "so far".
func (s Status) Count() int { return len(s.Estimates) + len(s.Expected) + len(s.Questions) }

// StatusItem is one estimate, expected document or open question.
type StatusItem struct {
	ID         string
	DocumentID int64
	Topic      string
	Title      string
	Cents      int64
	// Code is the finding the item belongs to ("D01" estimate, "D02" expected,
	// "D06" taxable amount not determined, "D11" state refund...).
	Code   string
	Kind   string // the document kind, or "section"
	Person string
	// Section is the section of a Details item (Kind "section"): "estimates",
	// "business", "charity", "itemized" or "print"; Field is the entry's path
	// inside it ("payments.2.amount").
	Section string
	Field   string // the box or entry the item is about
	// Assumption says what is counted until the question is answered.
	Assumption string
	// Arrives says when an expected document usually comes.
	Arrives string
	// LastYearCents is last year's amount for an expected document, offered as
	// an estimate ("Use last year's $118"); 0 when there is none.
	LastYearCents int64
	LastYearDoc   int64
}

// Issue is a missing fact a finding reports. Code is the final-ux 5 finding
// it feeds (P01, P02, P03, P06, P09, Q01, Q02, Q03, D07, D08, D13, D17, C04),
// or one of the workpaper's own, which have no entry in final-ux 5:
//
//	W01  no filing status and no answer to "married?": figured as single
//	W02  a spouse's document on a return that is neither joint nor separate (left out)
//	W04  a state refund for a year other than last year (Pub. 525 needed; counted in full)
//	W06  money for a form this version doesn't figure yet (Form 4137)
//	W07  alimony without the date of the agreement (left out)
//	W08  a Form 1099-R's answers the forms can't take (amounts over box 1, an exception that doesn't fit)
//
// Open questions (Status.Questions) use D06 (a 1099-R's taxable amount not
// determined: an IRA payout, Field "afterTaxMoney", or a pension, Field
// "box2a"), D11 and W03 (is this 1099 pay for a business?) and W05 (was this
// HSA payout used for medical costs?). Estimates (Status.Estimates, D01) are
// documents, or Details amounts (DocumentID 0, Kind "section", with Section
// and Field): a planned estimated payment, the payment sent with an extension
// before the filing date, and the rough numbers of dialog D2 kept in Details.
type Issue struct {
	ID         string
	Code       string // the finding id it belongs to ("P01", "Q01", "D13"...)
	Person     string
	DocumentID int64
	Field      string
	Topic      string
	Message    string
	Values     map[string]int64
}

// Note is an assumption the workpaper made, in plain words.
type Note struct {
	Topic   string
	Person  string
	Message string
}

// Answers are the yes/no questions printed on the form.
type Answers struct {
	// DigitalAssets is the digital asset question: nil when unanswered.
	DigitalAssets *bool
	// DigitalAssetsAuto: answered "Yes" because a Form 1099-DA or digital
	// asset income is entered.
	DigitalAssetsAuto bool
}

// Trace families (final-ux 4.1).
const (
	FamilyWages      = "wages"
	FamilyInterest   = "interest"
	FamilyDividends  = "dividends"
	FamilySales      = "sales"
	FamilyRetirement = "retirement"
	FamilyPaid       = "paid"
	FamilyAnswer     = "answer"
	FamilyOther      = "other"
)

// Details topics (final-ux 3.5).
const (
	TopicPeople         = "people"
	TopicQuestions      = "questions"
	TopicLastYear       = "lastYear"
	TopicSelfEmployment = "selfEmployment"
	TopicTipsOvertime   = "tipsOvertime"
	TopicOtherIncome    = "otherIncome"
	TopicEstimates      = "estimates"
	TopicCharity        = "charity"
	TopicRetirement     = "retirementHealth"
	TopicEducator       = "educator"
	TopicMedical        = "medical"
	TopicStateLocal     = "stateLocalTaxes"
	TopicMortgage       = "mortgage"
	TopicCarLoan        = "carLoan"
	TopicChildCare      = "childCare"
	TopicEducation      = "education"
	TopicPlanning       = "planning"
	TopicChoices        = "choices"
	TopicJointItems     = "jointItems"
)

// Build turns one year's saved data (plus last year's, when the household has
// it) into calculator input. It fails only on data no screen can save (an
// unknown document kind, a year SerieX Tax does not cover); missing or odd
// facts become Issues and open questions instead.
func Build(d YearData) (*Result, error) {
	if !supportedYear(d.Year) {
		return nil, fmt.Errorf("workpaper: SerieX Tax does not cover the tax year %d", d.Year)
	}
	b, err := newBuilder(d)
	if err != nil {
		return nil, err
	}
	if err := b.run(); err != nil {
		return nil, err
	}
	return b.res, nil
}

func supportedYear(y int) bool {
	for _, t := range model.TaxYears {
		if t == y {
			return true
		}
	}
	return false
}

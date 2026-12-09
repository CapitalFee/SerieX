// Package model holds the data a household enters in SerieX Tax: the
// household-level people, the per-year sections (profile, deductions,
// business, payments...), the tax documents (W-2, 1099s, 1098s...) and the
// planning scenarios. The store saves each one as a JSON body it does not
// interpret; this package defines what goes inside, checks bodies before they
// are saved (Validator) and describes every document kind and section for the
// screens (Catalog). web/src/api/model.ts mirrors these types field for field.
//
// Conventions:
//   - Money is integer cents (Cents), sent as a JSON integer: 12345 is $123.45.
//     Nothing is rounded before the calculator, which adds cents and rounds
//     each form line. Losses are negative numbers.
//   - Dates are "YYYY-MM-DD"; "" means not entered.
//   - A yes/no question that may be unanswered is *bool: JSON null means not
//     answered yet.
//   - A choice from a list is a string; "" means not chosen yet.
//   - Missing fields mean their zero value, so a screen may save a body before
//     every box is filled; a list or group may also be null. The store keeps
//     a body exactly as it was sent. The validator refuses values that cannot
//     be right (a negative wage, an unknown code, a box that is not on that
//     year's form); missing or unusual values are left to the findings.
//   - People are referred to by id: "taxpayer", "spouse", or a dependent's id.
//   - Identity numbers are in no section or document: they never go into the
//     household file. They are the Social Security numbers (and ITINs and
//     ATINs) of the household's people and of anyone else a form prints (an
//     alimony recipient, a former spouse, a care provider or mortgage payee
//     who is a person), Identity Protection PINs and refund bank numbers.
//     They travel as an Identity, checked by ValidateIdentity, only when a
//     final copy is printed. A business's employer identification number
//     (EIN) is not an identity number and is kept.
//   - Documents use the box numbers printed on the paper form as JSON keys
//     ("box1", "box12", "box1a"); boxes without a number and SerieX questions
//     use descriptive keys ("issuerName", "retirementPlan", "qcd").
package model

import "strings"

// Cents is an amount of money in whole cents (12345 = $123.45).
type Cents int64

// Document statuses: where the amounts of a document come from.
const (
	StatusPaper     = "paper"     // typed from the paper form
	StatusEstimate  = "estimate"  // an estimate made before the paper form arrived
	StatusExpected  = "expected"  // the form is expected but not here yet; it has no amounts
	StatusNotComing = "notComing" // not coming this year; kept for next year's checklist; no amounts
)

// Person ids and owners. Dependents have their own ids (see Dependent.ID).
const (
	PersonTaxpayer = "taxpayer"
	PersonSpouse   = "spouse"
	OwnerJoint     = "joint" // a document of both spouses (joint account, shared mortgage)
)

// Document kinds. A kind is the id the store keeps with each document.
const (
	KindW2         = "w2"
	Kind1099INT    = "1099int"
	Kind1099DIV    = "1099div"
	Kind1099B      = "1099b"
	KindComposite  = "composite" // brokerage statement holding several Forms 1099
	Kind1099R      = "1099r"
	Kind1099NEC    = "1099nec"
	Kind1099MISC   = "1099misc"
	Kind1099G      = "1099g"
	KindSSA1099    = "ssa1099"
	Kind1098       = "1098"
	Kind1098E      = "1098e"
	Kind1098T      = "1098t"
	Kind1099SA     = "1099sa"
	Kind5498SA     = "5498sa"
	Kind1099K      = "1099k"
	Kind1099DA     = "1099da"
	Kind1099OID    = "1099oid"
	KindW2G        = "w2g"
	Kind1098VLI    = "1098vli"
	KindNotCovered = "notcovered" // a form this version does not cover (1099-S, K-1...); it marks the return incomplete
)

// Section names. People is the only household-level section (year 0); the
// others are saved for each tax year.
const (
	SectionPeople      = "people"
	SectionProfile     = "profile"
	SectionIncome      = "income"
	SectionAdjustments = "adjustments"
	SectionItemized    = "itemized"
	SectionCharity     = "charity"
	SectionBusiness    = "business"
	SectionEstimates   = "estimates"
	SectionHSA         = "hsa"
	SectionIRA         = "ira"
	SectionEducation   = "education"
	SectionChildcare   = "childcare"
	SectionPrior       = "prior"
	SectionPrint       = "print"
	SectionReview      = "review"
	SectionPlanning    = "planning"
)

// TaxYears are the tax years SerieX Tax prepares and plans. 2027 is for
// planning only and uses the 2026 form layout.
var TaxYears = []int{2025, 2026, 2027}

// Address is a mailing address. Country, Province and PostalCode are only for
// a foreign address (Country "" means the United States).
type Address struct {
	Street     string `json:"street"`
	Apt        string `json:"apt"`
	City       string `json:"city"`
	State      string `json:"state"`
	ZIP        string `json:"zip"`
	Country    string `json:"country"`
	Province   string `json:"province"`
	PostalCode string `json:"postalCode"`
}

// PersonAmount is an amount that belongs to one person.
type PersonAmount struct {
	Person string `json:"person"`
	Amount Cents  `json:"amount"`
}

// Digits returns only the digits of s, for numbers typed with dashes or
// spaces (Social Security numbers, EINs, routing numbers).
func Digits(s string) string {
	var b strings.Builder
	for _, r := range s {
		if r >= '0' && r <= '9' {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// isFiler reports whether id names the taxpayer or the spouse.
func isFiler(id string) bool { return id == PersonTaxpayer || id == PersonSpouse }

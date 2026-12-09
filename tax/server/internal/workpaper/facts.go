package workpaper

import (
	"seriextax/internal/calc"
	"seriextax/internal/model"
	"seriextax/internal/withholding"
)

// Facts are the inputs of the specialist forms (Schedule C, Forms 8889, 8606,
// 5329, 2441, 8863, 8880, 2210, 1040-ES and 8283) and of the plans, gathered
// from the documents and the Details with their sources. Amounts are cents
// with a Src, like the calculator's input.
type Facts struct {
	Businesses []BusinessFacts
	HSA        []HSAFacts
	IRAs       []IRAFacts
	Students   []StudentFacts
	Childcare  ChildcareFacts
	// EstimatedPayments are the dated estimated tax payments for the year
	// (Form 2210 and the Form 1040-ES vouchers), paid or planned.
	EstimatedPayments []PaymentFact
	// EarlyDistributions are Forms 1099-R with code 1 (Form 5329).
	EarlyDistributions []EarlyDistribution
	// NoncashGifts are gifts of items or stock (Form 8283 Section A).
	NoncashGifts []GiftFact
	// Deferrals are the workplace retirement plan contributions on the W-2s
	// (box 12 codes D, E, F, G, H, S, AA, BB and EE): room left in Plan and the
	// saver's credit.
	Deferrals []Deferral
	// Paychecks are the pay stub projections of the W-2s that keep a pay stub:
	// paychecks left, take-home pay and what the paychecks can carry.
	Paychecks []PaycheckFacts
	// DependentCareBenefits are W-2 box 10 amounts (Form 2441 Part III, line 1e).
	DependentCareBenefits []PersonAmount
	// StatutoryW2s are the W-2s with box 13 "Statutory employee" checked: their
	// wages belong on Schedule C line 1 (with its check box) instead of line 1a.
	StatutoryW2s []int64
	// AdditionalMedicare are W-2 boxes 5 and 6 (Form 8959).
	AdditionalMedicare []MedicareWages
}

// PersonAmount is an amount that belongs to one person, with its source.
type PersonAmount struct {
	Person     string
	DocumentID int64
	Amount     calc.Amount
}

// Dated is a dated amount (a contribution or a payment).
type Dated struct {
	Date   string
	Amount calc.Amount
	Note   string
}

// BusinessFacts is one self-employment business (Schedule C): its Details
// entry and the forms whose income belongs to it.
type BusinessFacts struct {
	ID    string
	Owner string // "taxpayer" or "spouse"
	Entry model.BusinessEntry
	// Srcs maps an amount's path in Entry ("grossReceipts",
	// "expenses.advertising", "otherExpenses.0.amount") to its Src.
	Srcs map[string]string
	// Income are the Forms 1099-NEC, 1099-MISC and 1099-K reported for this business.
	Income []FormIncome
	// Retirement are the self-employed retirement plan contributions of the
	// owner (Schedule 1 line 16).
	Retirement []SERetirement
}

// FormIncome is a business's income on one Form 1099.
type FormIncome struct {
	DocumentID  int64
	Kind        string
	Payer       string
	PayerTIN    string
	Gross       calc.Amount // 1099-NEC box 1 (1a from 2026), 1099-MISC box 3, 1099-K box 1a
	FedWithheld calc.Amount // box 4
	Tips        calc.Amount // 2026: 1099-NEC box 1b, 1099-MISC box 13a, 1099-K box 1c
	// QualifiedTips: 2025 only, the qualified tips in the income (the 2025
	// forms had no box for them).
	QualifiedTips calc.Amount
	TipCodes      []string
	Overtime      calc.Amount // 2026: 1099-NEC box 1d, 1099-MISC box 14
}

// SERetirement is one contribution to a self-employed retirement plan.
type SERetirement struct {
	Person string
	Plan   string // "sep", "simple" or "solo401k"
	Date   string
	Amount calc.Amount
}

// HSAFacts is one person's health savings account year (Form 8889).
type HSAFacts struct {
	Person        string
	BirthDate     string
	Coverage      []string // 12 months, January first: "none", "self" or "family"
	MedicareStart string
	Direct        []Dated       // put in directly, not through payroll
	Payroll       []calc.Amount // W-2 box 12 code W
	Funding       calc.Amount   // moved from an IRA (Form 8889 line 10)
	Distributions []HSADistribution
	Reported      []calc.Amount // Form 5498-SA box 2, kept to check Form 8889 line 2
}

// HSADistribution is one Form 1099-SA.
type HSADistribution struct {
	DocumentID     int64
	Gross          calc.Amount // box 1
	ExcessEarnings calc.Amount // box 2
	Code           string      // box 3
	AccountType    string      // box 5: "hsa", "archerMsa" or "maMsa"
	AllMedical     *bool       // nil: not answered yet
	MedicalAmount  calc.Amount
	RolledOver     calc.Amount
}

// IRAFacts is one person's IRA year (Forms 8606 and 5329, IRA room in Plan).
type IRAFacts struct {
	Person      string
	BirthDate   string
	Traditional []Dated
	Roth        []Dated
	// YearEndValue is the value of all traditional, SEP and SIMPLE IRAs on
	// December 31 (Form 8606 line 6).
	YearEndValue calc.Amount
	// Basis is last year's after-tax money in traditional IRAs (Form 8606
	// line 14 of last year), from last year's numbers.
	Basis             calc.Amount
	RothContributions calc.Amount
	RothConversions   calc.Amount
	// CoveredAtWork: a W-2 of this person has box 13 checked.
	CoveredAtWork bool
	Distributions []IRADistribution
	// PriorYearEndValue is the value of all traditional IRAs on December 31
	// of last year, from Planning details: the required withdrawal for Plan
	// (finding R06, strategy S11). It never reaches the return's input.
	PriorYearEndValue calc.Amount
}

// IRADistribution is one IRA Form 1099-R with the answers about it.
type IRADistribution struct {
	DocumentID           int64
	Gross                calc.Amount
	Taxable              calc.Amount
	TaxableNotDetermined bool
	Codes                string
	RolledOver           calc.Amount
	QCD                  calc.Amount
	ConvertedToRoth      calc.Amount
	AfterTaxMoney        string // "no", "yes", "unsure" or "" (not answered)
}

// StudentFacts is one student's education year (Form 8863).
type StudentFacts struct {
	Person     string
	BirthDate  string
	Entry      model.Student
	Srcs       map[string]string
	Statements []TuitionStatement
}

// TuitionStatement is one Form 1098-T.
type TuitionStatement struct {
	DocumentID       int64
	School           string
	SchoolEIN        string
	Payments         calc.Amount // box 1
	PriorYearAdjust  calc.Amount // box 4
	Scholarships     calc.Amount // box 5
	PriorYearAidDrop calc.Amount // box 6
	NextYearTerm     bool        // box 7
	HalfTime         bool        // box 8
	Graduate         bool        // box 9
}

// ChildcareFacts is the child and dependent care year (Form 2441).
type ChildcareFacts struct {
	Entry model.Childcare
	Srcs  map[string]string
}

// PaymentFact is one estimated tax payment.
type PaymentFact struct {
	Date   string
	Amount calc.Amount
	Status string // "paid" or "planned"
	PaidBy string // "taxpayer", "spouse" or "joint"
}

// EarlyDistribution is a Form 1099-R with code 1 (early, no known exception)
// and the exception chosen for it.
type EarlyDistribution struct {
	DocumentID      int64
	Person          string
	Payer           string
	Taxable         calc.Amount
	Codes           string
	IRA             bool
	ExceptionCode   string
	ExceptionAmount calc.Amount
}

// GiftFact is one gift of items or stock (Form 8283 Section A).
type GiftFact struct {
	ID                  string
	Organization        string
	OrganizationAddress string
	Date                string
	Kind                string // "items" or "stock"
	Amount              calc.Amount
	Description         string
	Vehicle             bool
	VIN                 string
	DateAcquired        string
	HowAcquired         string
	CostBasis           calc.Amount
	ValueMethod         string
}

// Deferral is a workplace retirement plan contribution on one W-2.
type Deferral struct {
	DocumentID  int64
	Person      string
	Employer    string
	EmployerEIN string
	Code        string
	Amount      calc.Amount
	Roth        bool
}

// PaycheckFacts is the projection of one W-2's pay stub to December 31.
type PaycheckFacts struct {
	DocumentID int64
	Person     string
	Employer   string
	// Plan is the workplace plan of the pay stub's retirement money ("401k",
	// "403b" or "457b"), from the W-2's box 12 codes.
	Plan       string
	Projection *withholding.Projection
	// Error says, in plain words, why the pay stub could not be projected.
	Error string
}

// MedicareWages are one W-2's Medicare wages and tax (Form 8959).
type MedicareWages struct {
	DocumentID int64
	Person     string
	Wages      calc.Amount // box 5
	Tax        calc.Amount // box 6
}

// LastYear is last year's key numbers as used ("Last year in 8 numbers").
type LastYear struct {
	Year int
	// From is "return" when the numbers come from last year's return in this
	// file, "typed" when they were typed in Last year in 8 numbers, and ""
	// when there is nothing.
	From string
	AGI  Number
	// TotalTax is last year's total tax (Form 1040 line 24; 2026: 24c), as
	// shown.
	TotalTax Number
	// PenaltyTax is last year's tax as Form 2210 line 8 and the Form 1040-ES
	// safe amount count it: the total tax less the refundable credits and
	// the Schedule 2 taxes those forms leave out (the calculator's
	// "ws.es.next.base" of last year's return in the file). On a separate
	// return after a joint year it is the filer's share of the joint tax
	// (Publication 505). Typed in Last year in 8 numbers, it is the total
	// tax typed. The calculator's PriorYearTax.Tax uses it.
	PenaltyTax        Number
	AppliedToThisYear Number
	// ShortTermLoss and LongTermLoss are capital losses carried to this year
	// (positive amounts).
	ShortTermLoss Number
	LongTermLoss  Number
	// NetOperatingLoss is a net operating loss carried to this year (positive).
	NetOperatingLoss Number
	// Charity is the charity carryover by kind (positive amounts).
	Charity []CharityCarry
	// Itemized: last year's return itemized deductions (nil: not known).
	Itemized *bool
	// StateIncomeTaxDeducted: last year's Schedule A deducted state and local
	// income tax (not sales tax). Nil when not known.
	StateIncomeTaxDeducted *bool
	// The amounts of last year's Schedule A the State and Local Income Tax
	// Refund Worksheet uses (lines 5a, 5d, 5e and 17), and the standard
	// deduction last year's return could have taken.
	StateIncomeTax    Number
	SALTBeforeLimit   Number
	SALTAfterLimit    Number
	ItemizedTotal     Number
	StandardDeduction Number
	FullYearReturn    *bool
	// IRABasis is each person's after-tax money in traditional IRAs at the end
	// of last year (Form 8606 line 14).
	IRABasis []PersonAmount
	// FilingStatus is last year's filing status, when last year's return is
	// in the file.
	FilingStatus string
}

// Number is one of last year's numbers with where it came from.
type Number struct {
	Cents int64
	Src   string
	Known bool
}

// CharityCarry is a charity carryover from one year.
type CharityCarry struct {
	FromYear int
	Kind     string // "cash", "capitalGainProperty" or "otherProperty"
	Amount   calc.Amount
}

// Separate is a married couple's two separate returns, for the comparison
// with filing jointly (final-ux 6, S14).
type Separate struct {
	Taxpayer calc.Input
	Spouse   calc.Input
	// Dependents says which return claims each dependent: dependent id ->
	// "taxpayer" or "spouse".
	Dependents map[string]string
	Notes      []Note
}

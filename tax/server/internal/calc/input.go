package calc

// Input is everything the calculator needs for one tax year, laid out the way
// the forms read it (document entries are mapped into it by a later layer).
// Amounts are in cents and may carry an opaque source reference that the
// explanations hand back, so a line can point to the document box it came from.
type Input struct {
	Year int `json:"year"`
	// FilingStatus is "single", "mfj", "mfs", "hoh" or "qss".
	FilingStatus string      `json:"filingStatus"`
	Taxpayer     Person      `json:"taxpayer"`
	Spouse       *Person     `json:"spouse,omitempty"` // required for mfj
	Dependents   []Dependent `json:"dependents,omitempty"`

	// TaxpayerCanBeClaimed and SpouseCanBeClaimed: someone else can claim
	// the person as a dependent (Form 1040 line 12a).
	TaxpayerCanBeClaimed bool `json:"taxpayerCanBeClaimed,omitempty"`
	SpouseCanBeClaimed   bool `json:"spouseCanBeClaimed,omitempty"`
	// SpouseItemizes: married filing separately and the spouse itemizes on
	// their return (line 12b), so this return's standard deduction is zero.
	SpouseItemizes  bool `json:"spouseItemizes,omitempty"`
	DualStatusAlien bool `json:"dualStatusAlien,omitempty"` // line 12c
	// LivedApartAllYear: married filing separately and the spouses lived
	// apart the whole year (social security, IRA and line 6d rules).
	LivedApartAllYear bool `json:"livedApartAllYear,omitempty"`
	// SpouseNoIncomeNotFiling: married filing separately, the spouse had no
	// income, files no return and cannot be claimed by anyone, so the
	// spouse's age and blindness boxes count (line 12d).
	SpouseNoIncomeNotFiling bool `json:"spouseNoIncomeNotFiling,omitempty"`
	// ItemizedLimitWorksheetFactor: figure the 2026 limit on itemized
	// deductions with the 5.4% the IRS worksheets print instead of the law's
	// 2/37 (the default until the 2026 Schedule A instructions settle it).
	ItemizedLimitWorksheetFactor bool `json:"itemizedLimitWorksheetFactor,omitempty"`

	W2s            []W2                 `json:"w2s,omitempty"`
	Interest       []Interest           `json:"interest,omitempty"`
	Dividends      []Dividends          `json:"dividends,omitempty"`
	Sales          []Sale               `json:"sales,omitempty"`
	CapitalGains   CapitalGainItems     `json:"capitalGains"`
	Retirement     []Retirement         `json:"retirement,omitempty"`
	SocialSecurity []SocialSecurity     `json:"socialSecurity,omitempty"`
	Unemployment   []Unemployment       `json:"unemployment,omitempty"`
	Income         OtherIncome          `json:"income"`
	Adjustments    AdjustmentItems      `json:"adjustments"`
	Schedule1A     Schedule1AItems      `json:"schedule1A"`
	Itemized       ItemizedItems        `json:"itemized"`
	Credits        CreditItems          `json:"credits"`
	OtherTaxes     OtherTaxItems        `json:"otherTaxes"`
	Payments       PaymentItems         `json:"payments"`
	ForeignAccount ForeignAccountAnswer `json:"foreignAccount"`

	// CreditForms holds the inputs of Forms 2441, 8863 and 8880 and the
	// earned income credit (form2441.go).
	CreditForms CreditForms `json:"creditForms"`

	// OtherTaxForms are the facts Forms 6251, 8959, 8960, 8606 and 5329 need
	// beyond the documents (othertaxforms.go).
	OtherTaxForms OtherTaxForms `json:"otherTaxForms"`

	// SelfEmployment: Schedule C, Schedule SE, Forms 8995 and 8995-A,
	// Schedule 1 lines 16 and 17 (selfemployed.go).
	SelfEmployment SelfEmploymentItems `json:"selfEmployment"`

	// PaymentForms holds the inputs of Forms 8889, 2210, 1040-ES, 4868,
	// 1040-V and 8283 (paymentforms.go).
	PaymentForms PaymentForms `json:"paymentForms"`
	// Explicit preparer replacements, whole dollars by public Form 1040 ref.
	Overrides map[string]int64 `json:"overrides,omitempty"`
}

// Amount is money in cents with an optional source reference.
type Amount struct {
	Cents int64  `json:"cents"`
	Src   string `json:"src,omitempty"`
}

// Dollars builds an Amount from whole dollars.
func Dollars(d int64) Amount { return Amount{Cents: d * 100} }

// Cents builds an Amount from cents.
func Cents(c int64) Amount { return Amount{Cents: c} }

// From returns a copy of a with a source reference.
func (a Amount) From(src string) Amount { a.Src = src; return a }

// Owner says whose item it is on a joint return.
type Owner string

const (
	Taxpayer Owner = "taxpayer"
	Spouse   Owner = "spouse"
)

// Person is the taxpayer or the spouse.
type Person struct {
	Name      string `json:"name,omitempty"`      // used only in explanations
	BirthDate string `json:"birthDate,omitempty"` // YYYY-MM-DD
	DeathDate string `json:"deathDate,omitempty"` // YYYY-MM-DD, when the person died during the year
	Blind     bool   `json:"blind,omitempty"`
	// ValidSSN: a social security number valid for employment, issued by
	// the due date of the return (child tax credit, Schedule 1-A).
	ValidSSN bool `json:"validSSN"`
	// HasITIN: an individual taxpayer identification number instead.
	HasITIN bool `json:"hasITIN,omitempty"`
	// CoveredByPlan: covered by a retirement plan through self-employment
	// (SEP, SIMPLE, solo 401(k)). W-2 box 13 is read from the W-2s.
	CoveredByPlan bool `json:"coveredByPlan,omitempty"`
}

// Dependent is a person claimed on the return.
type Dependent struct {
	Name      string `json:"name,omitempty"`
	BirthDate string `json:"birthDate,omitempty"` // YYYY-MM-DD
	// QualifyingChild: meets the relationship, residence, support and joint
	// return tests of a qualifying child. The age test is checked here.
	QualifyingChild bool `json:"qualifyingChild,omitempty"`
	// ValidSSN: an SSN valid for employment, issued by the due date.
	ValidSSN bool `json:"validSSN,omitempty"`
	// HasTIN: has an SSN, ITIN or ATIN issued by the due date.
	HasTIN bool `json:"hasTIN,omitempty"`
	// CitizenOrResident: U.S. citizen, U.S. national or U.S. resident alien.
	CitizenOrResident bool `json:"citizenOrResident,omitempty"`
}

// W2 is one Form W-2.
type W2 struct {
	Owner          Owner  `json:"owner"`
	Employer       string `json:"employer,omitempty"`
	EIN            string `json:"ein,omitempty"`
	Wages          Amount `json:"wages"`          // box 1
	FedWithheld    Amount `json:"fedWithheld"`    // box 2
	SSWages        Amount `json:"ssWages"`        // box 3
	SSTax          Amount `json:"ssTax"`          // box 4
	MedicareWages  Amount `json:"medicareWages"`  // box 5
	MedicareTax    Amount `json:"medicareTax"`    // box 6
	SSTips         Amount `json:"ssTips"`         // box 7
	AllocatedTips  Amount `json:"allocatedTips"`  // box 8
	DependentCare  Amount `json:"dependentCare"`  // box 10
	RetirementPlan bool   `json:"retirementPlan"` // box 13
	// Box12 holds the box 12 entries (code and amount).
	Box12 []Box12 `json:"box12,omitempty"`
	// QualifiedTips: tips that qualify for Schedule 1-A (2025: box 7 or the
	// employer's statement; 2026: box 12 code TP). TipsForm4137 are the
	// qualified tips reported on Form 4137 for this employer.
	QualifiedTips Amount `json:"qualifiedTips"`
	TipsForm4137  Amount `json:"tipsForm4137"`
	// QualifiedOvertime: the overtime premium that qualifies for Schedule 1-A
	// (2025: employer statement; 2026: box 12 code TT).
	QualifiedOvertime Amount `json:"qualifiedOvertime"`
}

// Box12 is one W-2 box 12 entry.
type Box12 struct {
	Code   string `json:"code"`
	Amount Amount `json:"amount"`
}

// Interest is one Form 1099-INT (or a similar statement).
type Interest struct {
	Owner                  Owner  `json:"owner"`
	Payer                  string `json:"payer"`
	Interest               Amount `json:"interest"`               // box 1
	EarlyWithdrawalPenalty Amount `json:"earlyWithdrawalPenalty"` // box 2
	Treasury               Amount `json:"treasury"`               // box 3
	FedWithheld            Amount `json:"fedWithheld"`            // box 4
	ForeignTax             Amount `json:"foreignTax"`             // box 6
	TaxExempt              Amount `json:"taxExempt"`              // box 8
	PrivateActivity        Amount `json:"privateActivity"`        // box 9
	BondPremium            Amount `json:"bondPremium"`            // box 11
	BondPremiumTreasury    Amount `json:"bondPremiumTreasury"`    // box 12
	BondPremiumTaxExempt   Amount `json:"bondPremiumTaxExempt"`   // box 13
	// Nominee: part of the interest that belongs to someone else.
	Nominee Amount `json:"nominee"`
	// AccruedInterest: interest paid to the seller when the bond was bought.
	AccruedInterest Amount `json:"accruedInterest"`
	// SellerFinanced: interest on a mortgage the buyer pays to you as seller.
	SellerFinanced bool `json:"sellerFinanced,omitempty"`
}

// Dividends is one Form 1099-DIV.
type Dividends struct {
	Owner            Owner  `json:"owner"`
	Payer            string `json:"payer"`
	Ordinary         Amount `json:"ordinary"`         // box 1a
	Qualified        Amount `json:"qualified"`        // box 1b
	CapitalGain      Amount `json:"capitalGain"`      // box 2a
	Unrecaptured1250 Amount `json:"unrecaptured1250"` // box 2b
	Section1202      Amount `json:"section1202"`      // box 2c
	Collectibles     Amount `json:"collectibles"`     // box 2d
	Nondividend      Amount `json:"nondividend"`      // box 3
	FedWithheld      Amount `json:"fedWithheld"`      // box 4
	Section199A      Amount `json:"section199A"`      // box 5
	ForeignTax       Amount `json:"foreignTax"`       // box 7
	ExemptInterest   Amount `json:"exemptInterest"`   // box 12
	PrivateActivity  Amount `json:"privateActivity"`  // box 13
	Nominee          Amount `json:"nominee"`          // part received for someone else
}

// Sale is one sale of a capital asset (a Form 8949 row).
type Sale struct {
	Owner       Owner  `json:"owner"`
	Description string `json:"description"`
	Acquired    string `json:"acquired"` // MM/DD/YYYY, "VARIOUS" or "INHERITED"
	Sold        string `json:"sold"`
	Proceeds    Amount `json:"proceeds"`
	Basis       Amount `json:"basis"`
	// AdjustmentCode and Adjustment are columns (f) and (g); for example "W"
	// with the disallowed wash sale loss as a positive amount.
	AdjustmentCode string `json:"adjustmentCode,omitempty"`
	Adjustment     Amount `json:"adjustment"`
	LongTerm       bool   `json:"longTerm"`
	// Box is the Form 8949 check box (A-C, G-I short-term; D-F, J-L
	// long-term). Empty: it is derived from Form1099, BasisReported and
	// LongTerm.
	Box           string `json:"box,omitempty"`
	Form1099      string `json:"form1099,omitempty"` // "B", "DA" or "" (not reported on a Form 1099)
	BasisReported bool   `json:"basisReported,omitempty"`
	// Collectible: a collectible (28% rate gain) such as art, coins or gold.
	Collectible bool   `json:"collectible,omitempty"`
	FedWithheld Amount `json:"fedWithheld"` // Form 1099-B box 4
}

// CapitalGainItems are the Schedule D amounts that are not single sales.
type CapitalGainItems struct {
	ShortTermCarryover Amount `json:"shortTermCarryover"` // line 6, a positive amount
	LongTermCarryover  Amount `json:"longTermCarryover"`  // line 14, a positive amount
	ShortTermOther     Amount `json:"shortTermOther"`     // line 4 (Forms 6252, 4684, 6781, 8824)
	ShortTermK1        Amount `json:"shortTermK1"`        // line 5
	LongTermOther      Amount `json:"longTermOther"`      // line 11 (Forms 4797, 2439, 6252, ...)
	LongTermK1         Amount `json:"longTermK1"`         // line 12
	// Collectibles28Other: collectibles gain from Forms 4684, 6252, 6781,
	// 8824, 2439 box 1d and K-1s (28% Rate Gain Worksheet lines 3-4).
	Collectibles28Other Amount `json:"collectibles28Other"`
	// Section1202Part: the part of section 1202 exclusions that counts on
	// line 2 of the 28% Rate Gain Worksheet (a positive amount).
	Section1202Part Amount `json:"section1202Part"`
	// Unrecaptured1250Other: unrecaptured section 1250 gain other than Form
	// 1099-DIV box 2b (worksheet lines 1-12).
	Unrecaptured1250Other Amount `json:"unrecaptured1250Other"`
	QOFDisposed           bool   `json:"qofDisposed,omitempty"`
	// ReportAllOn8949: list sales on Form 8949 even when lines 1a/8a could
	// hold them.
	ReportAllOn8949 bool `json:"reportAllOn8949,omitempty"`
	// Form 4952 (investment interest) when it is filed: line 4g is the
	// qualified dividends and capital gain elected as investment income and
	// line 4e the net capital gain from the sale of investment property.
	Form4952       bool   `json:"form4952,omitempty"`
	Form4952Line4g Amount `json:"form4952Line4g"`
	Form4952Line4e Amount `json:"form4952Line4e"`
}

// Retirement is one Form 1099-R.
type Retirement struct {
	Owner Owner  `json:"owner"`
	Payer string `json:"payer"`
	Gross Amount `json:"gross"` // box 1
	// Taxable is box 2a; TaxableNotDetermined is the box 2b check box.
	Taxable              Amount `json:"taxable"`
	TaxableNotDetermined bool   `json:"taxableNotDetermined,omitempty"`
	FedWithheld          Amount `json:"fedWithheld"` // box 4
	Codes                string `json:"codes"`       // box 7, e.g. "7", "1", "G", "QB"
	IRA                  bool   `json:"ira"`         // the IRA/SEP/SIMPLE box
	// RolledOver: the part rolled over within 60 days (a direct rollover,
	// code G or H, is rolled over in full unless this says less).
	RolledOver Amount `json:"rolledOver"`
	QCD        Amount `json:"qcd"` // qualified charitable distribution part
	// PSOExclusion: retired public safety officer health premiums (at most $3,000).
	PSOExclusion Amount `json:"psoExclusion"`
	// EarlyException: an exception to the 10% additional tax applies (it
	// needs Form 5329).
	EarlyException bool `json:"earlyException,omitempty"`
}

// SocialSecurity is one Form SSA-1099 or RRB-1099.
type SocialSecurity struct {
	Owner       Owner  `json:"owner"`
	Paid        Amount `json:"paid"`        // box 3
	Repaid      Amount `json:"repaid"`      // box 4
	Net         Amount `json:"net"`         // box 5
	FedWithheld Amount `json:"fedWithheld"` // box 6
}

// Unemployment is one Form 1099-G with unemployment compensation.
type Unemployment struct {
	Owner        Owner  `json:"owner"`
	Compensation Amount `json:"compensation"` // box 1
	// Repaid: an overpayment of this year's benefits repaid this year.
	Repaid      Amount `json:"repaid"`
	FedWithheld Amount `json:"fedWithheld"` // box 4
}

// OtherIncome holds Form 1040 lines 1b-1i and the Schedule 1 Part I lines
// that are entered rather than figured here.
type OtherIncome struct {
	HouseholdWages   Amount `json:"householdWages"`   // 1b
	TipsNotOnW2      Amount `json:"tipsNotOnW2"`      // 1c (Form 4137)
	MedicaidWaiver   Amount `json:"medicaidWaiver"`   // 1d
	AdoptionBenefits Amount `json:"adoptionBenefits"` // 1f (Form 8839)
	Form8919Wages    Amount `json:"form8919Wages"`    // 1g
	OtherEarned      Amount `json:"otherEarned"`      // 1h
	OtherEarnedType  string `json:"otherEarnedType,omitempty"`
	CombatPay        Amount `json:"combatPay"` // 1i, nontaxable combat pay election

	// StateRefund is the taxable part of state and local income tax refunds
	// (Schedule 1 line 1).
	StateRefund Amount `json:"stateRefund"`
	// AlimonyReceived (line 2a) is taxable only under agreements signed on
	// or before Dec 31, 2018; AlimonyDate is that date (YYYY-MM-DD).
	AlimonyReceived Amount `json:"alimonyReceived"`
	AlimonyDate     string `json:"alimonyDate,omitempty"`
	OtherGains      Amount `json:"otherGains"` // line 4 (Form 4797)
	Rental          Amount `json:"rental"`     // line 5 (Schedule E, figured elsewhere)
	Farm            Amount `json:"farm"`       // line 6 (Schedule F, figured elsewhere)
	// Line8 holds Schedule 1 lines 8a-8v and 8z ("8b" gambling, "8z" other).
	// Lines 8a, 8d and 8s are entered as positive amounts and subtracted.
	Line8         []LineAmount `json:"line8,omitempty"`
	Form1099KNote Amount       `json:"form1099KExcluded"` // the 1099-K entry above Part I
}

// LineAmount is an amount for a numbered line, with a description for "z" lines.
type LineAmount struct {
	Line   string `json:"line"`
	Amount Amount `json:"amount"`
	Type   string `json:"type,omitempty"`
}

// AdjustmentItems are the Schedule 1 Part II inputs.
type AdjustmentItems struct {
	Educator []PersonAmount `json:"educator,omitempty"` // qualified expenses per eligible educator
	// Line12 is Form 2106 business expenses of reservists, performing
	// artists and fee-basis officials.
	Line12 Amount `json:"line12"`
	// MovingArmedForces is Form 3903 (line 14); StorageOnly is its box.
	MovingArmedForces Amount            `json:"movingArmedForces"`
	StorageOnly       bool              `json:"storageOnly,omitempty"`
	AlimonyPaid       []AlimonyPayment  `json:"alimonyPaid,omitempty"`
	IRA               []IRAContribution `json:"ira,omitempty"`
	// StudentLoanInterest: interest paid (Form 1098-E box 1).
	StudentLoanInterest Amount       `json:"studentLoanInterest"`
	ArcherMSA           Amount       `json:"archerMSA"`       // line 23 (Form 8853)
	Other               []LineAmount `json:"other,omitempty"` // lines 24a-24k and 24z
}

// PersonAmount is an amount that belongs to one person.
type PersonAmount struct {
	Owner  Owner  `json:"owner"`
	Amount Amount `json:"amount"`
}

// AlimonyPayment is alimony paid under one agreement.
type AlimonyPayment struct {
	Amount        Amount `json:"amount"`
	RecipientSSN  string `json:"recipientSSN,omitempty"`
	AgreementDate string `json:"agreementDate"` // YYYY-MM-DD
}

// IRAContribution is one person's IRA contributions for the year.
type IRAContribution struct {
	Owner       Owner  `json:"owner"`
	Traditional Amount `json:"traditional"`
	Roth        Amount `json:"roth"`
}

// Schedule1AItems are Schedule 1-A inputs not read from the W-2s.
type Schedule1AItems struct {
	// BusinessTips: qualified tips received in a trade or business.
	BusinessTips []BusinessTips `json:"businessTips,omitempty"`
	// Overtime1099: qualified overtime reported on Form 1099-NEC or 1099-MISC.
	Overtime1099 []Overtime1099 `json:"overtime1099,omitempty"`
	CarLoans     []CarLoan      `json:"carLoans,omitempty"`
}

// BusinessTips are the qualified tips of one trade or business.
type BusinessTips struct {
	Owner    Owner  `json:"owner"`
	Business string `json:"business"`
	EIN      string `json:"ein,omitempty"`
	// NetProfit (Schedule C line 31) less OtherDeductions (the deductible
	// part of SE tax, SE retirement and health insurance for this business)
	// limits the tips that count.
	NetProfit       Amount     `json:"netProfit"`
	OtherDeductions Amount     `json:"otherDeductions"`
	Tips            []PayerTip `json:"tips"`
}

// PayerTip is the qualified tip amount on one Form 1099-NEC, 1099-MISC or 1099-K.
type PayerTip struct {
	PayerTIN string `json:"payerTIN,omitempty"`
	Amount   Amount `json:"amount"`
}

// Overtime1099 is qualified overtime on one Form 1099-NEC or 1099-MISC.
type Overtime1099 struct {
	Owner    Owner  `json:"owner"`
	Business string `json:"business,omitempty"`
	EIN      string `json:"ein,omitempty"`
	PayerTIN string `json:"payerTIN,omitempty"`
	Amount   Amount `json:"amount"`
}

// CarLoan is interest on one loan for a qualified passenger vehicle bought
// after 2024 (new, final assembly in the United States, personal use).
type CarLoan struct {
	VIN string `json:"vin"`
	// Interest is all interest paid on the loan; BusinessPart is the part
	// deducted on Schedule C, E or F.
	Interest     Amount `json:"interest"`
	BusinessPart Amount `json:"businessPart"`
	OriginalUse  bool   `json:"originalUse"` // the original use started with you
	USAssembly   bool   `json:"usAssembly"`  // final assembly in the United States
}

// ItemizedItems are the Schedule A inputs.
type ItemizedItems struct {
	Medical Amount `json:"medical"` // unreimbursed medical and dental expenses
	// StateLocalIncomeTax or, with UseSalesTax, SalesTax (line 5a).
	StateLocalIncomeTax Amount     `json:"stateLocalIncomeTax"`
	SalesTax            Amount     `json:"salesTax"`
	UseSalesTax         bool       `json:"useSalesTax,omitempty"`
	RealEstateTax       Amount     `json:"realEstateTax"`       // 5b
	PersonalPropertyTax Amount     `json:"personalPropertyTax"` // 5c
	OtherTaxes          Amount     `json:"otherTaxes"`          // line 6
	OtherTaxesType      string     `json:"otherTaxesType,omitempty"`
	Mortgages           []Mortgage `json:"mortgages,omitempty"`
	PointsNotOn1098     Amount     `json:"pointsNotOn1098"` // 8c
	// InvestmentInterest is the deductible amount from Form 4952 (line 9).
	InvestmentInterest Amount       `json:"investmentInterest"`
	Charity            CharityItems `json:"charity"`
	Casualty           Amount       `json:"casualty"` // Form 4684 line 18
	// GamblingLosses are deductible up to gambling winnings (Schedule 1 line
	// 8b); from 2026 only 90% of the losses count.
	GamblingLosses Amount       `json:"gamblingLosses"`
	Other          []LineAmount `json:"other,omitempty"` // 2025 line 16 (Type) or 2026 lines 17b-17j
	ElectItemize   bool         `json:"electItemize,omitempty"`
}

// Mortgage is one home loan.
type Mortgage struct {
	Lender            string `json:"lender,omitempty"`
	Interest          Amount `json:"interest"`          // Form 1098 box 1
	Points            Amount `json:"points"`            // Form 1098 box 6
	InterestNotOn1098 Amount `json:"interestNotOn1098"` // paid to a person (line 8b)
	PayeeText         string `json:"payeeText,omitempty"`
	Insurance         Amount `json:"insurance"` // Form 1098 box 5, mortgage insurance premiums
	// AverageBalance and Category feed the home mortgage interest limit
	// (Pub. 936 Table 1). Category: "post2017" (taken out after Dec 15,
	// 2017), "pre2018" (Oct 14, 1987 to Dec 15, 2017) or "grandfathered"
	// (before Oct 14, 1987). Empty means post2017.
	AverageBalance Amount `json:"averageBalance"`
	Category       string `json:"category,omitempty"`
	// NotForHome: the loan was not used to buy, build or improve the home, so
	// its interest is not home mortgage interest.
	NotForHome bool `json:"notForHome,omitempty"`
}

// CharityItems are gifts to charity by the categories the limits use.
type CharityItems struct {
	Cash50    Amount `json:"cash50"`    // cash to 50% limit organizations
	Noncash50 Amount `json:"noncash50"` // other property (not capital gain property) to them
	CapGain50 Amount `json:"capGain50"` // capital gain property to them, at fair market value
	Cash30    Amount `json:"cash30"`    // cash to other organizations
	Noncash30 Amount `json:"noncash30"` // other property to other organizations
	CapGain20 Amount `json:"capGain20"` // capital gain property to other organizations
	// NotForLine12f: the part of Cash50 given to donor-advised funds or
	// supporting organizations, which the 2026 deduction for people who do
	// not itemize leaves out.
	NotForLine12f Amount `json:"notForLine12f"`
	// Carryover of gifts from earlier years, by limit.
	CarryCash60    Amount `json:"carryCash60"`
	CarryNoncash50 Amount `json:"carryNoncash50"`
	Carry30        Amount `json:"carry30"`
	CarryCapGain30 Amount `json:"carryCapGain30"`
	CarryCapGain20 Amount `json:"carryCapGain20"`
}

// CreditItems are credits figured on forms outside this calculator, plus the
// foreign tax choice.
type CreditItems struct {
	// NoForeignTaxCredit: do not claim foreign tax shown on Forms 1099
	// (otherwise it is claimed without Form 1116 when the law allows).
	NoForeignTaxCredit bool `json:"noForeignTaxCredit,omitempty"`
	// ForeignTaxCredit1116: a credit figured on Form 1116 elsewhere.
	ForeignTaxCredit1116 Amount `json:"foreignTaxCredit1116"`
	// Lines holds Schedule 3 lines 5a, 5b (2025), 6a-6m and 6z.
	Lines []LineAmount `json:"lines,omitempty"`
	// DeclineACTC: do not claim the additional child tax credit (the 2025
	// Form 1040 line 28 box; the 2026 draft has no such box).
	DeclineACTC bool `json:"declineACTC,omitempty"`
}

// OtherTaxItems are Schedule 2 amounts figured elsewhere. Lines use the
// 2025 numbers; the calculator moves them to the 2026 numbers.
type OtherTaxItems struct {
	Lines []LineAmount `json:"lines,omitempty"` // 1a-1y, 5, 6, 9, 14-16, 17a-17z, 19, 20
	// Form1062 is the 2026 Form 1040 line 24b amount.
	Form1062 Amount `json:"form1062"`
}

// PaymentItems are payments and refundable credits figured elsewhere.
type PaymentItems struct {
	Estimated         Amount       `json:"estimated"` // line 26, including last year's overpayment applied
	FormerSpouseSSN   string       `json:"formerSpouseSSN,omitempty"`
	ExtensionPayment  Amount       `json:"extensionPayment"`  // Schedule 3 line 10
	OtherWithholding  Amount       `json:"otherWithholding"`  // line 25c (W-2G and others)
	AppliedToNextYear Amount       `json:"appliedToNextYear"` // line 36
	Form8888          bool         `json:"form8888,omitempty"`
	AdoptionCredit    Amount       `json:"adoptionCredit"`  // line 30 (Form 8839)
	Lines             []LineAmount `json:"lines,omitempty"` // Schedule 3 lines 9, 12, 13a-13z
}

// ForeignAccountAnswer is Schedule B Part III.
type ForeignAccountAnswer struct {
	HasAccount   bool   `json:"hasAccount,omitempty"`
	FBARRequired bool   `json:"fbarRequired,omitempty"`
	Countries    string `json:"countries,omitempty"`
	ForeignTrust bool   `json:"foreignTrust,omitempty"`
}

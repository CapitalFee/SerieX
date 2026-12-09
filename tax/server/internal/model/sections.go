package model

// Sections hold what is not on a tax document. "people" belongs to the whole
// household (year 0); every other section is saved once per tax year. Each
// section matches one or a few topics of the "Details" step, so two windows
// editing different topics never conflict.

// ---------------------------------------------------------------------------
// people (household level): who files and who depends on them. Facts that
// change from year to year (months lived with you, student this year,
// occupation) are in the profile of each year.

type People struct {
	Taxpayer   Person      `json:"taxpayer"`
	Spouse     *Person     `json:"spouse"` // null when there is no spouse on file
	Dependents []Dependent `json:"dependents"`
}

// Person is the taxpayer, the spouse, or (inside Dependent) a dependent. The
// Social Security number itself is not here: identity numbers never go into
// the household file (see Identity). IDKind, which kind of number the person
// has, is a tax fact and stays.
type Person struct {
	FirstName     string `json:"firstName"`
	MiddleInitial string `json:"middleInitial"`
	LastName      string `json:"lastName"`
	Suffix        string `json:"suffix"`
	BirthDate     string `json:"birthDate"`
	DeathDate     string `json:"deathDate"`
	IDKind        string `json:"idKind"` // what identifying number the person has
	Blind         bool   `json:"blind"`
	Disabled      bool   `json:"disabled"` // permanently and totally disabled
}

// Dependent is a person the household may claim. ID is chosen by the client
// (lowercase letters, digits and dashes) and never changes.
type Dependent struct {
	ID string `json:"id"`
	Person
	Relationship string `json:"relationship"`
	Citizenship  string `json:"citizenship"` // "usCitizen", "usResident", "canadaMexico" or "other"
}

// ---------------------------------------------------------------------------
// profile: the household's situation in one tax year, the yes/no questions
// printed on Form 1040 and the choices made at filing time.

type Profile struct {
	Married               *bool           `json:"married"` // married on December 31 (or the spouse died during the year)
	FilingStatus          string          `json:"filingStatus"`
	LivedApartLast6Months bool            `json:"livedApartLast6Months"`
	LivedApartAllYear     bool            `json:"livedApartAllYear"`
	SpouseItemizes        bool            `json:"spouseItemizes"`
	SpouseNoIncome        bool            `json:"spouseNoIncome"`       // married filing separately: the spouse had no income, files no return and can't be claimed by anyone
	PaidOverHalfHomeCost  *bool           `json:"paidOverHalfHomeCost"` // paid more than half the cost of keeping up the home (head of household, surviving spouse)
	QualifyingPerson      string          `json:"qualifyingPerson"`     // head of household or surviving spouse: the qualifying person's id
	TreatSpouseAsResident bool            `json:"treatSpouseAsResident"`
	DualStatusAlien       bool            `json:"dualStatusAlien"`
	Address               Address         `json:"address"`
	Phone                 string          `json:"phone"`
	Email                 string          `json:"email"`
	You                   FilerYear       `json:"you"`
	Spouse                FilerYear       `json:"spouse"`
	Dependents            []DependentYear `json:"dependents"`
	DigitalAssets         *bool           `json:"digitalAssets"`
	MainHomeInUS          *bool           `json:"mainHomeInUs"`
	ForeignAccounts       *bool           `json:"foreignAccounts"`    // Schedule B line 7a
	FBARRequired          *bool           `json:"fbarRequired"`       // Schedule B line 7a, FinCEN Form 114
	ForeignCountries      string          `json:"foreignCountries"`   // Schedule B line 7b
	ForeignTrust          *bool           `json:"foreignTrust"`       // Schedule B line 8
	Deduction             string          `json:"deduction"`          // "auto", "itemize" or "standard"
	DeclineEIC            bool            `json:"declineEic"`         // Form 1040 line 27c
	DeclineACTC           bool            `json:"declineActc"`        // 2025 Form 1040 line 28 box (the 2026 form has none)
	NoForeignTaxCredit    bool            `json:"noForeignTaxCredit"` // don't claim the foreign tax on Forms 1099 as a credit
	Refund                RefundChoice    `json:"refund"`
	Designee              Designee        `json:"designee"`
	LifeEvents            []string        `json:"lifeEvents"` // "What happened this year?" answers
	NotCovered            []string        `json:"notCovered"` // situations this version does not cover
}

// FilerYear holds the facts of the taxpayer or the spouse for one year. The
// Identity Protection PIN is an identity number (see Identity).
type FilerYear struct {
	Occupation       string `json:"occupation"`
	Student          bool   `json:"student"`
	USStatus         *bool  `json:"usStatus"` // 2026 on: U.S. citizen, U.S. national, or alien allowed to work in the U.S.
	PresidentialFund bool   `json:"presidentialFund"`
	CanBeClaimed     bool   `json:"canBeClaimed"` // someone else can claim this person as a dependent
}

// DependentYear holds the facts of one dependent for one year.
type DependentYear struct {
	Person     string `json:"person"`
	NotClaimed bool   `json:"notClaimed"`
	// ClaimedBySpouse retains the comparison's assignment when S14 changes a
	// joint household to two returns. The child is omitted from this return
	// but remains available when comparing the spouse's or a joint return.
	ClaimedBySpouse    bool   `json:"claimedBySpouse,omitempty"`
	MonthsLivedWithYou int    `json:"monthsLivedWithYou"`
	LivedInUS          bool   `json:"livedInUs"`
	Student            bool   `json:"student"`
	ProvidedOwnSupport bool   `json:"providedOwnSupport"`
	YouProvidedSupport *bool  `json:"youProvidedSupport"`
	GrossIncome        Cents  `json:"grossIncome"`
	FiledJointReturn   bool   `json:"filedJointReturn"`
	Custody            string `json:"custody"` // Form 8332: "released" or "received"
}

// RefundChoice is how a refund is paid (Form 1040 lines 35a-36). The bank
// numbers for a direct deposit are identity numbers (see Identity).
type RefundChoice struct {
	Method          string `json:"method"` // "deposit" or "check"
	ApplyToNextYear Cents  `json:"applyToNextYear"`
}

// Designee is the Third Party Designee area of Form 1040.
type Designee struct {
	Allow *bool  `json:"allow"`
	Name  string `json:"name"`
	Phone string `json:"phone"`
	PIN   string `json:"pin"`
}

// ---------------------------------------------------------------------------
// income: income that is not on a tax document.

type Income struct {
	Earned          []EarnedItem `json:"earned"` // Form 1040 lines 1b-1i
	AlimonyReceived Cents        `json:"alimonyReceived"`
	AlimonyDate     string       `json:"alimonyDate"` // date of the original divorce or separation agreement
	Other           []IncomeItem `json:"other"`       // Schedule 1 lines 8b-8z
	Sales           []OtherSale  `json:"sales"`       // sales not reported on a Form 1099-B
}

// EarnedItem is pay that is not on a W-2 (Form 1040 lines 1b-1i).
type EarnedItem struct {
	Person      string `json:"person"`
	Type        string `json:"type"`
	Description string `json:"description"`
	Amount      Cents  `json:"amount"`
}

// IncomeItem is one other income (Schedule 1, Part I, line 8).
type IncomeItem struct {
	Type        string `json:"type"`
	Description string `json:"description"`
	Amount      Cents  `json:"amount"`
}

// OtherSale is a sale with no Form 1099-B (Form 8949 box C or F).
type OtherSale struct {
	Description     string `json:"description"`
	DateAcquired    string `json:"dateAcquired"`
	DateSold        string `json:"dateSold"`
	Proceeds        Cents  `json:"proceeds"`
	CostBasis       Cents  `json:"costBasis"`
	Term            string `json:"term"`
	Collectibles    bool   `json:"collectibles"`
	DigitalAsset    bool   `json:"digitalAsset"`
	AdjustmentCodes string `json:"adjustmentCodes"`
	Adjustment      Cents  `json:"adjustment"`
}

// ---------------------------------------------------------------------------
// adjustments: adjustments to income (Schedule 1, Part II) that are not on a
// document, and the car loan interest deduction of Schedule 1-A.

type Adjustments struct {
	Educator               []PersonAmount   `json:"educator"`
	Reservist              Cents            `json:"reservist"`
	ArmedForcesMoving      Cents            `json:"armedForcesMoving"`
	SelfEmployedRetirement []SERetirement   `json:"selfEmployedRetirement"`
	AlimonyPaid            []AlimonyPayment `json:"alimonyPaid"`
	StudentLoanInterest    Cents            `json:"studentLoanInterest"` // interest not on a Form 1098-E
	Other                  []AdjustmentItem `json:"other"`
	CarLoans               []CarLoan        `json:"carLoans"`
}

// SERetirement is a contribution to a self-employed retirement plan.
type SERetirement struct {
	Person string `json:"person"`
	Plan   string `json:"plan"` // "sep", "simple" or "solo401k"
	Date   string `json:"date"`
	Amount Cents  `json:"amount"`
	Note   string `json:"note"` // for example "From plan Max savings, added Feb 20, 2027"
}

// AlimonyPayment is alimony paid under an agreement made before 2019. The
// recipient's Social Security number, which Schedule 1 prints, is an identity
// number: it is typed when a final copy is saved (Identity.Alimony, by ID).
type AlimonyPayment struct {
	ID            string `json:"id"`
	Recipient     string `json:"recipient"` // the recipient's name, so the print dialog can ask for their number
	Amount        Cents  `json:"amount"`
	AgreementDate string `json:"agreementDate"`
}

// AdjustmentItem is one other adjustment (Schedule 1 lines 24a-24z).
type AdjustmentItem struct {
	Type        string `json:"type"`
	Description string `json:"description"`
	Amount      Cents  `json:"amount"`
}

// CarLoan is a loan for a new personal car taken out after 2024 (Schedule 1-A).
type CarLoan struct {
	ID               string `json:"id"`
	VIN              string `json:"vin"`
	Lender           string `json:"lender"`
	LoanDate         string `json:"loanDate"`
	Interest         Cents  `json:"interest"`
	BusinessInterest Cents  `json:"businessInterest"` // part deducted on Schedule C instead
	OriginalUse      *bool  `json:"originalUse"`      // the car was new: its original use started with you
	AssembledInUS    *bool  `json:"assembledInUs"`    // final assembly in the United States
	PersonalUse      *bool  `json:"personalUse"`      // used for personal purposes more than half the time
}

// ---------------------------------------------------------------------------
// itemized: itemized deductions not on a document (Schedule A). Mortgage
// interest and property tax on a Form 1098, state tax withheld on W-2s and
// 1099s, and gifts (section "charity") are added by the calculator.

type Itemized struct {
	MedicalExpenses     Cents          `json:"medicalExpenses"`
	MedicalInsurance    Cents          `json:"medicalInsurance"`
	StateIncomeTax      Cents          `json:"stateIncomeTax"` // paid during the year, not withheld
	SalesTaxElect       bool           `json:"salesTaxElect"`
	SalesTax            Cents          `json:"salesTax"`
	RealEstateTax       Cents          `json:"realEstateTax"` // not on a Form 1098
	PersonalPropertyTax Cents          `json:"personalPropertyTax"`
	OtherTaxes          Cents          `json:"otherTaxes"`
	OtherTaxesType      string         `json:"otherTaxesType"`
	MortgageInterest    Cents          `json:"mortgageInterest"` // not on a Form 1098
	MortgagePayee       MortgagePayee  `json:"mortgagePayee"`
	Points              Cents          `json:"points"`            // not on a Form 1098
	MortgageInsurance   Cents          `json:"mortgageInsurance"` // not on a Form 1098
	InvestmentInterest  Cents          `json:"investmentInterest"`
	Other               []ItemizedItem `json:"other"`
	// TaxpayerShare is the share of these deductions the taxpayer paid, in
	// percent; 0 means half each. Used only when separate returns are compared.
	TaxpayerShare float64 `json:"taxpayerShare"`
}

// MortgagePayee is the person or company mortgage interest was paid to when
// there is no Form 1098 (Schedule A line 8b). A company's employer
// identification number is kept here; a person's Social Security number is an
// identity number, typed when a final copy is saved (Identity.MortgagePayeeSSN).
type MortgagePayee struct {
	Name    string `json:"name"`
	EIN     string `json:"ein"`
	Address string `json:"address"`
}

// ItemizedItem is one other itemized deduction (Schedule A lines 16-17).
type ItemizedItem struct {
	Type        string `json:"type"`
	Description string `json:"description"`
	Amount      Cents  `json:"amount"`
}

// ---------------------------------------------------------------------------
// charity: gifts to charity. Gifts of goods or stock over $500 in total add
// Form 8283; its Section A columns are the fields after Amount.

type Charity struct {
	Gifts []Gift `json:"gifts"`
}

type Gift struct {
	ID                  string `json:"id"`
	Organization        string `json:"organization"`
	OrganizationAddress string `json:"organizationAddress"`
	CharityType         string `json:"charityType"` // "public" (most charities, the 50% limit) or "other"; "" counts as public
	Date                string `json:"date"`
	Kind                string `json:"kind"`   // "cash", "items" or "stock"
	Amount              Cents  `json:"amount"` // cash given, or the fair market value of goods or stock
	DonorAdvisedFund    bool   `json:"donorAdvisedFund"`
	Description         string `json:"description"`
	Vehicle             bool   `json:"vehicle"`
	VIN                 string `json:"vin"`
	DateAcquired        string `json:"dateAcquired"`
	HowAcquired         string `json:"howAcquired"`
	CostBasis           Cents  `json:"costBasis"`
	ValueMethod         string `json:"valueMethod"`
	PaidBy              string `json:"paidBy"` // "taxpayer", "spouse" or "joint"; matters for separate returns
}

// ---------------------------------------------------------------------------
// business: self-employment businesses (Schedule C). Income on Forms
// 1099-NEC, 1099-MISC and 1099-K is linked to a business by its id; Gross
// receipts here is only income not on such a form.

type Business struct {
	Businesses []BusinessEntry `json:"businesses"`
}

type BusinessEntry struct {
	ID                     string           `json:"id"`
	Owner                  string           `json:"owner"` // "taxpayer" or "spouse"
	Name                   string           `json:"name"`
	Description            string           `json:"description"` // principal business or profession
	Code                   string           `json:"code"`        // principal business code
	EIN                    string           `json:"ein"`
	Address                Address          `json:"address"`
	AccountingMethod       string           `json:"accountingMethod"`
	AccountingMethodOther  string           `json:"accountingMethodOther"`
	MateriallyParticipated *bool            `json:"materiallyParticipated"`
	StartedThisYear        bool             `json:"startedThisYear"`
	Payments1099Required   *bool            `json:"payments1099Required"`
	Filed1099s             *bool            `json:"filed1099s"`
	StatutoryEmployee      bool             `json:"statutoryEmployee"`
	AtRisk                 string           `json:"atRisk"` // "all" or "some"
	GrossReceipts          Cents            `json:"grossReceipts"`
	Returns                Cents            `json:"returns"`
	OtherIncome            Cents            `json:"otherIncome"`
	Inventory              *Inventory       `json:"inventory"`
	Expenses               BusinessExpenses `json:"expenses"`
	OtherExpenses          []ExpenseItem    `json:"otherExpenses"`
	Vehicles               []Vehicle        `json:"vehicles"`
	HomeOffice             *HomeOffice      `json:"homeOffice"`
	HealthInsurance        Cents            `json:"healthInsurance"`  // premiums for a plan set up under this business
	SpecifiedService       *bool            `json:"specifiedService"` // Form 8995-A: a specified service trade or business
	PropertyBasis          Cents            `json:"propertyBasis"`    // Form 8995-A: unadjusted basis of qualified property (UBIA)
	SourceRef              string           `json:"sourceRef"`        // the SerieX Books company the profit was brought in from
}

// Inventory is Schedule C Part III (cost of goods sold).
type Inventory struct {
	Method           string `json:"method"`
	ValuationChanged *bool  `json:"valuationChanged"`
	Beginning        Cents  `json:"beginning"`
	Purchases        Cents  `json:"purchases"`
	Labor            Cents  `json:"labor"`
	Materials        Cents  `json:"materials"`
	OtherCosts       Cents  `json:"otherCosts"`
	Ending           Cents  `json:"ending"`
}

// BusinessExpenses are the expense lines of Schedule C Part II.
type BusinessExpenses struct {
	Advertising         Cents `json:"advertising"`
	Commissions         Cents `json:"commissions"`
	ContractLabor       Cents `json:"contractLabor"`
	Depletion           Cents `json:"depletion"`
	Depreciation        Cents `json:"depreciation"`
	EmployeeBenefits    Cents `json:"employeeBenefits"`
	Insurance           Cents `json:"insurance"`
	MortgageInterest    Cents `json:"mortgageInterest"`
	VehicleLoanInterest Cents `json:"vehicleLoanInterest"`
	OtherInterest       Cents `json:"otherInterest"`
	Legal               Cents `json:"legal"`
	Office              Cents `json:"office"`
	PensionPlans        Cents `json:"pensionPlans"`
	RentVehicles        Cents `json:"rentVehicles"`
	RentProperty        Cents `json:"rentProperty"`
	Repairs             Cents `json:"repairs"`
	Supplies            Cents `json:"supplies"`
	TaxesLicenses       Cents `json:"taxesLicenses"`
	Travel              Cents `json:"travel"`
	Meals               Cents `json:"meals"` // what was paid; the calculator applies the 50% limit
	Utilities           Cents `json:"utilities"`
	Wages               Cents `json:"wages"`
	EnergyBuildings     Cents `json:"energyBuildings"`
}

// ExpenseItem is one other expense (Schedule C Part V).
type ExpenseItem struct {
	Description string `json:"description"`
	Amount      Cents  `json:"amount"`
}

// Vehicle is a car or truck used in the business (Schedule C Part IV).
type Vehicle struct {
	Description      string `json:"description"`
	PlacedInService  string `json:"placedInService"`
	BusinessMiles    int    `json:"businessMiles"`
	CommutingMiles   int    `json:"commutingMiles"`
	OtherMiles       int    `json:"otherMiles"`
	Method           string `json:"method"` // "mileage" (standard mileage rate) or "actual"
	ActualExpenses   Cents  `json:"actualExpenses"`
	ParkingTolls     Cents  `json:"parkingTolls"`
	AvailableOffDuty *bool  `json:"availableOffDuty"`
	AnotherVehicle   *bool  `json:"anotherVehicle"`
	Evidence         *bool  `json:"evidence"`
	EvidenceWritten  *bool  `json:"evidenceWritten"`
}

// HomeOffice is the simplified method for business use of the home.
type HomeOffice struct {
	HomeSquareFeet     int `json:"homeSquareFeet"`
	BusinessSquareFeet int `json:"businessSquareFeet"`
}

// ---------------------------------------------------------------------------
// estimates: federal estimated tax payments for the year.

type Estimates struct {
	Payments             []EstimatedPayment `json:"payments"`
	AppliedFromPriorYear Cents              `json:"appliedFromPriorYear"` // last year's overpayment applied to this year
	// JointWithFormerSpouse: some payments were made jointly with a former
	// spouse. Form 1040 line 26 then prints the former spouse's Social
	// Security number, an identity number typed when a final copy is saved
	// (Identity.FormerSpouseSSN).
	JointWithFormerSpouse bool `json:"jointWithFormerSpouse"`
}

type EstimatedPayment struct {
	Date   string `json:"date"`
	Amount Cents  `json:"amount"`
	Status string `json:"status"` // "paid" or "planned"
	PaidBy string `json:"paidBy"` // "taxpayer", "spouse" or "joint"
}

// ---------------------------------------------------------------------------
// hsa: health savings account coverage and contributions made outside payroll
// (Form 8889). Payroll contributions are on the W-2 (box 12 code W).

type HSA struct {
	People []HSAPerson `json:"people"`
}

type HSAPerson struct {
	Person              string         `json:"person"`
	Coverage            []string       `json:"coverage"`            // 12 months, January first: "none", "self" or "family"
	MedicareStart       string         `json:"medicareStart"`       // when Medicare began; no HSA money can go in after it
	Contributions       []Contribution `json:"contributions"`       // money put in directly, not through payroll
	FundingDistribution Cents          `json:"fundingDistribution"` // moved from an IRA (Form 8889 line 10)
}

// Contribution is money put into an account for the tax year, with its date
// (contributions made by the April deadline of the next year count).
type Contribution struct {
	Date   string `json:"date"`
	Amount Cents  `json:"amount"`
	Note   string `json:"note"` // for example "From plan Max savings, added Feb 20, 2027"
}

// ---------------------------------------------------------------------------
// ira: contributions to individual retirement arrangements for the year and
// the year-end value of traditional IRAs (Form 8606 line 6).

type IRA struct {
	People []IRAPerson `json:"people"`
}

type IRAPerson struct {
	Person            string            `json:"person"`
	Contributions     []IRAContribution `json:"contributions"` // for the tax year; the dates show which were made after December 31
	YearEndValue      Cents             `json:"yearEndValue"`
	YearEndValueKnown bool              `json:"yearEndValueKnown,omitempty"` // confirms an entered zero is a real balance
	ABLE              Cents             `json:"able"`                        // contributions to the person's own ABLE account
}

// IRAContribution is one contribution to a traditional or Roth IRA for the year.
type IRAContribution struct {
	Kind   string `json:"kind"` // "traditional" or "roth"
	Date   string `json:"date"`
	Amount Cents  `json:"amount"`
	Note   string `json:"note"`
}

// ---------------------------------------------------------------------------
// education: students and the facts Form 8863 asks about them. Tuition
// statements are Form 1098-T documents owned by the student.

type Education struct {
	Students []Student `json:"students"`
}

type Student struct {
	Person                  string        `json:"person"`
	Institutions            []Institution `json:"institutions"`
	AOTCClaimedFourYears    *bool         `json:"aotcClaimedFourYears"`
	HalfTime                *bool         `json:"halfTime"`
	CompletedFirstFourYears *bool         `json:"completedFirstFourYears"`
	FelonyDrugConviction    *bool         `json:"felonyDrugConviction"`
	TuitionAndFees          Cents         `json:"tuitionAndFees"`
	CourseMaterials         Cents         `json:"courseMaterials"`
	TaxFreeAid              Cents         `json:"taxFreeAid"` // scholarships and other tax-free help not on a 1098-T
	Credit                  string        `json:"credit"`     // "auto", "aotc", "llc" or "none"
}

type Institution struct {
	Name                       string `json:"name"`
	Address                    string `json:"address"`
	EIN                        string `json:"ein"`
	Received1098T              *bool  `json:"received1098T"`
	Received1098TBox7PriorYear *bool  `json:"received1098TBox7PriorYear"`
}

// ---------------------------------------------------------------------------
// childcare: care providers and the people cared for (Form 2441).
// Dependent care benefits from employers are on the W-2 (box 10).

type Childcare struct {
	Providers             []Provider   `json:"providers"`
	Persons               []CarePerson `json:"persons"`
	PriorYearExpensesPaid Cents        `json:"priorYearExpensesPaid"`
	GracePeriodCarryover  Cents        `json:"gracePeriodCarryover"`
	Forfeited             Cents        `json:"forfeited"`
	MFSException          bool         `json:"mfsException"`
}

// Provider is a care provider (Form 2441 line 1). EIN is a care center's
// employer identification number; a provider who is a person has a Social
// Security number instead, an identity number typed when a final copy is
// saved (Identity.CareProviders, by ID).
type Provider struct {
	ID                string `json:"id"`
	Name              string `json:"name"`
	Address           string `json:"address"`
	EIN               string `json:"ein"`
	TaxExempt         bool   `json:"taxExempt"` // a tax-exempt organization: "Tax-exempt" is printed instead of a number
	HouseholdEmployee *bool  `json:"householdEmployee"`
	AmountPaid        Cents  `json:"amountPaid"`
}

// CarePerson is a person cared for (Form 2441 line 2) with the qualified
// expenses paid for them.
type CarePerson struct {
	Person         string `json:"person"`
	DisabledOver12 bool   `json:"disabledOver12"` // over age 12 and not able to care for themselves (column (c))
	Amount         Cents  `json:"amount"`
}

// ---------------------------------------------------------------------------
// prior: values from last year's return that this year needs: the tax and
// income for the underpayment rules, the deduction for a taxable state
// refund, carryovers and IRA basis ("Last year in 8 numbers"). They are saved
// in the year that uses them; a household that holds last year's full return
// fills them from that return.

type Prior struct {
	AGI                       Cents              `json:"agi"`
	TotalTax                  Cents              `json:"totalTax"`
	FullYearReturn            *bool              `json:"fullYearReturn"`
	Itemized                  *bool              `json:"itemized"`
	ItemizedTotal             Cents              `json:"itemizedTotal"`
	StandardDeduction         Cents              `json:"standardDeduction"`
	StateIncomeTaxDeducted    Cents              `json:"stateIncomeTaxDeducted"`
	SALTBeforeLimit           Cents              `json:"saltBeforeLimit"`
	SALTAfterLimit            Cents              `json:"saltAfterLimit"`
	SalesTaxElected           bool               `json:"salesTaxElected"`
	ShortTermLossCarryover    Cents              `json:"shortTermLossCarryover"` // a loss: zero or negative
	LongTermLossCarryover     Cents              `json:"longTermLossCarryover"`  // a loss: zero or negative
	NetOperatingLossCarryover Cents              `json:"netOperatingLossCarryover"`
	CharityCarryovers         []CharityCarryover `json:"charityCarryovers"`
	IRABasis                  []IRABasis         `json:"iraBasis"`
	CleanEnergyCarryforward   Cents              `json:"cleanEnergyCarryforward"`
}

type CharityCarryover struct {
	FromYear    int    `json:"fromYear"`
	Kind        string `json:"kind"`        // "cash", "capitalGainProperty" or "otherProperty"
	CharityType string `json:"charityType"` // as Gift.CharityType: together with Kind it sets the carryover's limit
	Amount      Cents  `json:"amount"`
}

// IRABasis is a person's after-tax money in IRAs at the end of last year.
type IRABasis struct {
	Person            string `json:"person"`
	Traditional       Cents  `json:"traditional"`       // Form 8606 line 14 of last year
	RothContributions Cents  `json:"rothContributions"` // Roth IRA contributions not yet taken out
	RothConversions   Cents  `json:"rothConversions"`
}

// ---------------------------------------------------------------------------
// print: details for the printed forms and the record of saved copies.

type Print struct {
	// RememberIdentity: remember the identity numbers on this computer. They
	// are then kept encrypted outside the household file (see Identity).
	RememberIdentity bool          `json:"rememberIdentity"`
	Copy             string        `json:"copy"` // last chosen copy: "draft" or "final"
	Vouchers         Vouchers      `json:"vouchers"`
	Extension        Extension     `json:"extension"`
	History          []PrintRecord `json:"history"`
	Filed            *Filed        `json:"filed"`
	Reopened         []Reopening   `json:"reopened"` // each time a filed year was reopened
}

// Vouchers is the choice of next year's estimated tax vouchers (Form 1040-ES)
// printed with the return (final screen design, section 9.4). The refund
// applied to next year is in the profile (RefundChoice.ApplyToNextYear), and
// this year's payments still ahead are the planned rows of "estimates".
type Vouchers struct {
	Choice string `json:"choice"` // "none", "safe" (the safe amount in four parts) or "chosen"
	// The amounts you choose, one per voucher, for "chosen".
	Amount1 Cents `json:"amount1"` // due April 15 of next year
	Amount2 Cents `json:"amount2"` // due June 15 of next year
	Amount3 Cents `json:"amount3"` // due September 15 of next year
	Amount4 Cents `json:"amount4"` // due January 15 of the year after
}

// Reopening records why a filed year was opened again.
type Reopening struct {
	At     string `json:"at"` // RFC 3339 time
	Reason string `json:"reason"`
}

// Extension is Form 4868, more time to file.
type Extension struct {
	Include      bool  `json:"include"`
	Paying       Cents `json:"paying"`
	OutOfCountry bool  `json:"outOfCountry"`
}

// PrintRecord is one saved PDF.
type PrintRecord struct {
	At         string `json:"at"`   // RFC 3339 time
	Copy       string `json:"copy"` // "draft", "final", "plan" or "report"
	ScenarioID string `json:"scenarioId"`
	FileName   string `json:"fileName"`
	Pages      int    `json:"pages"`
	TotalTax   Cents  `json:"totalTax"`
	Refund     Cents  `json:"refund"`
	Owed       Cents  `json:"owed"`
}

// Filed records that the return was filed.
type Filed struct {
	Date   string `json:"date"`
	Method string `json:"method"` // "mail", "service" or "other"
	Note   string `json:"note"`
	// Lines keeps the amounts of the return as filed, by form and line key
	// ("f1040.34"), in cents of whole dollars, so a reopened year can show the
	// corrected figures next to what was filed (final screen design, 9.6).
	Lines map[string]Cents `json:"lines"`
}

// ---------------------------------------------------------------------------
// review: the state of the "Details" topics and of the findings, so
// "Mark as checked" and "Not for us" stay after reopening.

type Review struct {
	Topics       map[string]string         `json:"topics"`   // topic id -> "open", "done" or "notApplicable"
	Findings     map[string]FindingMark    `json:"findings"` // finding id -> mark
	PreparerMode bool                      `json:"preparerMode,omitempty"`
	Overrides    map[string]ReturnOverride `json:"overrides,omitempty"`
	Notes        map[string]PreparerNote   `json:"notes,omitempty"`
	SignOff      *PreparerSignOff          `json:"signOff,omitempty"`
}

type FindingMark struct {
	Status string `json:"status"` // "checked" or "dismissed"
	Note   string `json:"note"`
	At     string `json:"at"` // RFC 3339 time
}

// ---------------------------------------------------------------------------
// planning: facts used only by plans (strategies and the optimizer), never by
// the return itself, plus the year's chosen plan and the to-do steps marked
// done. Paychecks left and take-home pay come from the W-2 pay stubs.

type Planning struct {
	ChosenPlan               string            `json:"chosenPlan"`    // id of the chosen plan ★ of the year (a scenario)
	TakeHomeFloor            Cents             `json:"takeHomeFloor"` // least take-home pay per paycheck a plan keeps; 0 means $1,000
	Investments              []Holding         `json:"investments"`
	RetirementBalances       []AccountBalance  `json:"retirementBalances"`
	PriorSocialSecurityWages []PriorWages      `json:"priorSocialSecurityWages"`
	PlannedGifts             Cents             `json:"plannedGifts"` // gifts to charity planned anyway each year
	UnpaidBills              []Bill            `json:"unpaidBills"`
	StepsDone                map[string]string `json:"stepsDone"` // to-do step id -> date it was marked done
}

// Holding is an investment that could be sold or given, with its gain or
// loss today (value minus cost).
type Holding struct {
	ID          string `json:"id"`
	Account     string `json:"account"`
	Description string `json:"description"`
	Term        string `json:"term"` // "short" or "long": held one year or less, or more
	Value       Cents  `json:"value"`
	CostBasis   Cents  `json:"costBasis"`
}

// AccountBalance is a retirement account's value on December 31 of last
// year, for required withdrawals and Roth conversions.
type AccountBalance struct {
	Person  string `json:"person"`
	Kind    string `json:"kind"` // "traditionalIra", "rothIra" or "workplacePlan"
	Balance Cents  `json:"balance"`
}

// PriorWages is last year's Social Security wages (W-2 box 3) from one
// employer: over $150,000, that employer's catch-up money must be Roth.
type PriorWages struct {
	Person      string `json:"person"`
	Employer    string `json:"employer"`
	EmployerEIN string `json:"employerEin"`
	Amount      Cents  `json:"amount"`
}

// Bill is a deductible bill already issued but not paid yet.
type Bill struct {
	Kind        string `json:"kind"` // "propertyTax", "stateTax", "medical" or "other"
	Description string `json:"description"`
	Amount      Cents  `json:"amount"`
	DueDate     string `json:"dueDate"`
}

// newSection returns a pointer to an empty body of a section (nil for an
// unknown name).
func newSection(name string) any {
	switch name {
	case SectionPeople:
		return &People{}
	case SectionProfile:
		return &Profile{}
	case SectionIncome:
		return &Income{}
	case SectionAdjustments:
		return &Adjustments{}
	case SectionItemized:
		return &Itemized{}
	case SectionCharity:
		return &Charity{}
	case SectionBusiness:
		return &Business{}
	case SectionEstimates:
		return &Estimates{}
	case SectionHSA:
		return &HSA{}
	case SectionIRA:
		return &IRA{}
	case SectionEducation:
		return &Education{}
	case SectionChildcare:
		return &Childcare{}
	case SectionPrior:
		return &Prior{}
	case SectionPrint:
		return &Print{}
	case SectionReview:
		return &Review{}
	case SectionPlanning:
		return &Planning{}
	}
	return nil
}

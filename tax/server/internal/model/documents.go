package model

// The documents of a tax year. Each kind has its own body type; the boxes use
// the numbers printed on the paper form as JSON keys. A box that exists only
// on some years' forms (for example box 1b "Cash tips" on the 2026 Form
// 1099-NEC) stays zero in the other years: the catalog says which years have
// it and the validator enforces it.

// DocBase is what every document has besides its boxes.
type DocBase struct {
	Status   string    `json:"status"`   // StatusPaper, StatusEstimate, StatusExpected or StatusNotComing
	Estimate *Estimate `json:"estimate"` // how an estimate was made; kept after the paper form arrives
	Origin   string    `json:"origin"`   // "typed", "payroll" (brought in from SerieX Payroll) or "pdf" (read from a statement)
	// SourceRef identifies what the document was brought in from, so it can
	// be refreshed; the bring-in feature sets it and nothing else reads it.
	SourceRef string `json:"sourceRef"`
	// TaxpayerShare is the taxpayer's share, in percent, of a document owned
	// jointly; 0 means half each. It matters only when separate returns are
	// compared.
	TaxpayerShare float64 `json:"taxpayerShare"`
	Note          string  `json:"note"`
}

// Estimate records how the amounts of an estimated document were made. The
// boxes always hold the amounts in use; this is only their origin.
type Estimate struct {
	Method       string  `json:"method"`       // "payStub", "lastYear", "rough", "statement" or "typed"
	AsOf         string  `json:"asOf"`         // the date the numbers are from
	RaisePercent float64 `json:"raisePercent"` // lastYear: the change applied to last year's amounts, in percent
}

// Issuer identifies who issued a 1099, 1098 or 5498 form (payer, lender,
// school, trustee or payment company), plus the account number and the
// CORRECTED box every one of these forms has. IssuerTIN takes only an
// employer identification number: a person's Social Security number is never
// kept in the household file.
type Issuer struct {
	IssuerName    string `json:"issuerName"`
	IssuerTIN     string `json:"issuerTin"`
	AccountNumber string `json:"accountNumber"`
	Corrected     bool   `json:"corrected"`
}

// StateTax is one line of the state boxes of a 1099 that has no state income box.
type StateTax struct {
	State   string `json:"state"`
	StateID string `json:"stateId"`
	Tax     Cents  `json:"tax"`
}

// StateTaxIncome is one line of the state boxes of a 1099 that also shows the
// state income (1099-NEC, 1099-MISC) or state distribution (1099-R).
type StateTaxIncome struct {
	State   string `json:"state"`
	StateID string `json:"stateId"`
	Tax     Cents  `json:"tax"`
	Income  Cents  `json:"income"`
}

// LocalTaxIncome is one line of the local boxes of a 1099-R (boxes 17-19).
type LocalTaxIncome struct {
	Locality string `json:"locality"`
	Tax      Cents  `json:"tax"`
	Income   Cents  `json:"income"`
}

// ---------------------------------------------------------------------------
// Form W-2, Wage and Tax Statement (kind "w2"). The owner is the employee.

type FormW2 struct {
	DocBase
	IssuerName          string    `json:"issuerName"` // c Employer's name
	IssuerTIN           string    `json:"issuerTin"`  // b Employer identification number (EIN)
	ControlNumber       string    `json:"controlNumber"`
	Wages               Cents     `json:"box1"`
	FederalWithheld     Cents     `json:"box2"`
	SocialSecurityWages Cents     `json:"box3"`
	SocialSecurityTax   Cents     `json:"box4"`
	MedicareWages       Cents     `json:"box5"`
	MedicareTax         Cents     `json:"box6"`
	SocialSecurityTips  Cents     `json:"box7"`
	AllocatedTips       Cents     `json:"box8"`
	DependentCare       Cents     `json:"box10"`
	NonqualifiedPlans   Cents     `json:"box11"`
	Codes               []W2Code  `json:"box12"`
	StatutoryEmployee   bool      `json:"statutoryEmployee"`
	RetirementPlan      bool      `json:"retirementPlan"`
	ThirdPartySickPay   bool      `json:"thirdPartySickPay"`
	Other               []W2Other `json:"box14"`  // box 14 (2025) or 14a (2026 on) "Other"
	TipCodes            []string  `json:"box14b"` // 2026 on: Treasury Tipped Occupation Code(s)
	States              []W2State `json:"states"` // boxes 15-20
	// 2025 only: the W-2 had no place for these yet (box 12 codes TP and TT from 2026).
	QualifiedTips     Cents           `json:"qualifiedTips"`
	QualifiedOvertime Cents           `json:"qualifiedOvertime"`
	UnreportedTips    *UnreportedTips `json:"unreportedTips"` // tips from this job not reported to the employer (Form 4137)
	PayStub           *PayStub        `json:"payStub"`        // the pay stub an estimate was projected from
}

// UnreportedTips are the tips from one job that were not all reported to the
// employer: one row of Form 4137 line 1, whose employer name and number are
// the W-2's boxes c and b. Form 1040 line 1c adds Received minus Reported of
// every job; Qualified feeds Schedule 1-A (2025 line 4b, 2026 line 4 column
// (iv)).
type UnreportedTips struct {
	Received  Cents `json:"received"`  // column (c): every cash and charge tip received, reported or not
	Reported  Cents `json:"reported"`  // column (d): the tips reported to the employer
	Under20   Cents `json:"under20"`   // line 5: not reported because they were under $20 in a month
	Qualified Cents `json:"qualified"` // the qualified tips included in column (c)
}

// W2Code is one entry of box 12: a code, its amount and, for a make-up
// contribution of military service, the year it is for.
type W2Code struct {
	Code   string `json:"code"`
	Amount Cents  `json:"amount"`
	Year   int    `json:"year"`
}

// W2Other is one entry of box 14 (14a): the employer's label and an amount.
type W2Other struct {
	Label  string `json:"label"`
	Amount Cents  `json:"amount"`
}

// W2State is one line of boxes 15-20.
type W2State struct {
	State           string `json:"state"`
	EmployerStateID string `json:"employerStateId"`
	StateWages      Cents  `json:"stateWages"`
	StateTax        Cents  `json:"stateTax"`
	LocalWages      Cents  `json:"localWages"`
	LocalTax        Cents  `json:"localTax"`
	Locality        string `json:"locality"`
}

// ---------------------------------------------------------------------------
// Form 1099-INT, Interest Income (kind "1099int").

type Form1099INT struct {
	DocBase
	Issuer
	Boxes1099INT
}

// Boxes1099INT are the boxes of a 1099-INT, alone or inside a composite statement.
type Boxes1099INT struct {
	Interest             Cents      `json:"box1"`
	EarlyWithdrawal      Cents      `json:"box2"`
	TreasuryInterest     Cents      `json:"box3"`
	FederalWithheld      Cents      `json:"box4"`
	InvestmentExpenses   Cents      `json:"box5"`
	ForeignTax           Cents      `json:"box6"`
	ForeignCountry       string     `json:"box7"`
	TaxExempt            Cents      `json:"box8"`
	PrivateActivityBond  Cents      `json:"box9"`
	MarketDiscount       Cents      `json:"box10"`
	BondPremium          Cents      `json:"box11"`
	TreasuryBondPremium  Cents      `json:"box12"`
	TaxExemptBondPremium Cents      `json:"box13"`
	CUSIP                string     `json:"box14"`
	FATCA                bool       `json:"fatca"`
	States               []StateTax `json:"states"` // boxes 15-17
	// SerieX questions: amounts subtracted on Schedule B line 1.
	Nominee         Cents `json:"nominee"`         // part of box 1 received for someone else
	AccruedInterest Cents `json:"accruedInterest"` // interest paid to the seller when a bond was bought
}

// ---------------------------------------------------------------------------
// Form 1099-DIV, Dividends and Distributions (kind "1099div").

type Form1099DIV struct {
	DocBase
	Issuer
	Boxes1099DIV
}

type Boxes1099DIV struct {
	OrdinaryDividends      Cents      `json:"box1a"`
	QualifiedDividends     Cents      `json:"box1b"`
	CapitalGainDist        Cents      `json:"box2a"`
	Unrecaptured1250       Cents      `json:"box2b"`
	Section1202            Cents      `json:"box2c"`
	Collectibles           Cents      `json:"box2d"`
	Section897Ordinary     Cents      `json:"box2e"`
	Section897Gain         Cents      `json:"box2f"`
	Nondividend            Cents      `json:"box3"`
	FederalWithheld        Cents      `json:"box4"`
	Section199A            Cents      `json:"box5"`
	InvestmentExpenses     Cents      `json:"box6"`
	ForeignTax             Cents      `json:"box7"`
	ForeignCountry         string     `json:"box8"`
	CashLiquidation        Cents      `json:"box9"`
	NoncashLiquidation     Cents      `json:"box10"`
	FATCA                  bool       `json:"fatca"` // box 11
	ExemptInterestDivs     Cents      `json:"box12"`
	PrivateActivityBondDiv Cents      `json:"box13"`
	States                 []StateTax `json:"states"`  // boxes 14-16
	Nominee                Cents      `json:"nominee"` // part of box 1a received for someone else (Schedule B line 5)
}

// ---------------------------------------------------------------------------
// Form 1099-B, Proceeds From Broker and Barter Exchange Transactions (kind "1099b").

type Form1099B struct {
	DocBase
	Issuer
	Boxes1099B
}

type Boxes1099B struct {
	Sales []Sale `json:"sales"`
	// Totals typed once from the statement's summary page, to check the rows.
	StatementProceeds  Cents `json:"statementProceeds"`
	StatementCostBasis Cents `json:"statementCostBasis"`
	// Section 1256 contracts and bartering (totals for the account).
	ClosedContracts    Cents      `json:"box8"`
	OpenContractsPrior Cents      `json:"box9"`
	OpenContractsYear  Cents      `json:"box10"`
	AggregateContracts Cents      `json:"box11"`
	Bartering          Cents      `json:"box13"`
	FATCA              bool       `json:"fatca"`
	States             []StateTax `json:"states"` // boxes 14-16
}

// Sale is one sale reported on a 1099-B (boxes 1a-7 and 12), or a total of
// several sales of one category when Summary is set. AdjustmentCodes and
// Adjustment are the person's own Form 8949 adjustments, beyond the wash
// sale and market discount the broker reported.
type Sale struct {
	Form8949Box            string `json:"form8949Box"` // "Applicable checkbox on Form 8949": A-F
	Description            string `json:"description"`
	DateAcquired           string `json:"dateAcquired"` // a date, "various" or "inherited"
	DateSold               string `json:"dateSold"`     // a date or "various"
	Proceeds               Cents  `json:"proceeds"`
	CostBasis              Cents  `json:"costBasis"`
	AccruedMarketDiscount  Cents  `json:"accruedMarketDiscount"`
	WashSaleLossDisallowed Cents  `json:"washSaleLossDisallowed"`
	Term                   string `json:"term"` // box 2: "short", "long" or "ordinary"
	Collectibles           bool   `json:"collectibles"`
	QOF                    bool   `json:"qof"`
	FederalWithheld        Cents  `json:"federalTaxWithheld"`
	Noncovered             bool   `json:"noncovered"`
	ProceedsReported       string `json:"proceedsReported"` // box 6: "gross" or "net"
	LossNotAllowed         bool   `json:"lossNotAllowed"`
	BasisReported          bool   `json:"basisReported"`
	Summary                bool   `json:"summary"`
	AdjustmentCodes        string `json:"adjustmentCodes"`
	Adjustment             Cents  `json:"adjustment"`
}

// ---------------------------------------------------------------------------
// Brokerage statement with several Forms 1099 (kind "composite"). A part is
// null when the statement does not have it.

type CompositeStatement struct {
	DocBase
	Issuer
	INT  *Boxes1099INT  `json:"int"`
	DIV  *Boxes1099DIV  `json:"div"`
	B    *Boxes1099B    `json:"b"`
	DA   *Boxes1099DA   `json:"da"`
	R    *CompositeR    `json:"r"`
	OID  *Boxes1099OID  `json:"oid"`
	MISC *Boxes1099MISC `json:"misc"`
}

// CompositeR is the Form 1099-R part of a brokerage statement. A payout from
// a retirement plan or IRA always belongs to one person, so a joint statement
// says whose it is (CheckOwner requires it then); on a statement of one
// person it is that person's.
type CompositeR struct {
	Person string `json:"person"` // "taxpayer" or "spouse"
	Boxes1099R
}

// ---------------------------------------------------------------------------
// Form 1099-R, Distributions From Pensions, Annuities, Retirement or
// Profit-Sharing Plans, IRAs, Insurance Contracts, etc. (kind "1099r").

type Form1099R struct {
	DocBase
	Issuer
	Boxes1099R
}

// Boxes1099R are the boxes of a 1099-R, alone or inside a composite
// statement, and the questions about what happened to the money.
type Boxes1099R struct {
	Gross                Cents            `json:"box1"`
	Taxable              Cents            `json:"box2a"`
	TaxableNotDetermined bool             `json:"taxableNotDetermined"` // box 2b, first box
	TotalDistribution    bool             `json:"totalDistribution"`    // box 2b, second box
	CapitalGain          Cents            `json:"box3"`
	FederalWithheld      Cents            `json:"box4"`
	EmployeeContrib      Cents            `json:"box5"`
	NUA                  Cents            `json:"box6"`
	Codes                []string         `json:"box7"` // box 7 (2025) or 7a (2026 on), one or two codes
	IRASEPSIMPLE         bool             `json:"iraSepSimple"`
	TrumpAccount         bool             `json:"trumpAccount"` // 2026 on: box 7c
	ExcessEarnings       Cents            `json:"box7d"`        // 2026 on
	Other                Cents            `json:"box8"`
	OtherPercent         float64          `json:"box8Percent"`
	PercentOfTotal       float64          `json:"box9a"`
	TotalEmployeeContrib Cents            `json:"box9b"`
	IRR                  Cents            `json:"box10"`
	FirstRothYear        int              `json:"box11"`
	FATCA                bool             `json:"fatca"` // box 12
	PaymentDate          string           `json:"box13"`
	States               []StateTaxIncome `json:"states"` // boxes 14-16
	Locals               []LocalTaxIncome `json:"locals"` // boxes 17-19
	// SerieX questions about what happened to the money.
	RolledOver      Cents  `json:"rolledOver"`      // put back into a plan or IRA within 60 days
	QCD             Cents  `json:"qcd"`             // given straight to charity from an IRA
	ConvertedToRoth Cents  `json:"convertedToRoth"` // moved into a Roth IRA
	PSOPremiums     Cents  `json:"psoPremiums"`     // insurance premiums of a retired public safety officer paid from a government plan (line 5c "PSO")
	AfterTaxMoney   string `json:"afterTaxMoney"`   // "no", "yes" or "unsure": nondeductible IRA money (Form 8606)
	ExceptionCode   string `json:"exceptionCode"`   // Form 5329 exception number to the extra 10% tax
	ExceptionAmount Cents  `json:"exceptionAmount"` // the part of the payout the exception covers
}

// ---------------------------------------------------------------------------
// Form 1099-NEC, Nonemployee Compensation (kind "1099nec").

type Form1099NEC struct {
	DocBase
	Issuer
	Compensation    Cents            `json:"box1"` // box 1 (2025) or 1a (2026 on)
	CashTips        Cents            `json:"box1b"`
	TipCodes        []string         `json:"box1c"`
	Overtime        Cents            `json:"box1d"`
	DirectSales     bool             `json:"box2"`
	GoldenParachute Cents            `json:"box3"`
	FederalWithheld Cents            `json:"box4"`
	States          []StateTaxIncome `json:"states"`     // boxes 5-7
	ReportAs        string           `json:"reportAs"`   // "business" or "other"
	BusinessID      string           `json:"businessId"` // the business (section "business") it belongs to
	// 2025 only: the form had no boxes for these yet (boxes 1b and 1d from 2026).
	QualifiedTips     Cents `json:"qualifiedTips"`     // qualified tips included in box 1
	QualifiedOvertime Cents `json:"qualifiedOvertime"` // qualified overtime pay included in box 1
}

// ---------------------------------------------------------------------------
// Form 1099-MISC, Miscellaneous Information (kind "1099misc").

type Form1099MISC struct {
	DocBase
	Issuer
	Boxes1099MISC
}

type Boxes1099MISC struct {
	Rents           Cents            `json:"box1"`
	Royalties       Cents            `json:"box2"`
	OtherIncome     Cents            `json:"box3"`
	FederalWithheld Cents            `json:"box4"`
	FishingBoat     Cents            `json:"box5"`
	Medical         Cents            `json:"box6"`
	DirectSales     bool             `json:"box7"`
	Substitute      Cents            `json:"box8"`
	CropInsurance   Cents            `json:"box9"`
	Attorney        Cents            `json:"box10"`
	FishPurchased   Cents            `json:"box11"`
	Section409A     Cents            `json:"box12"`
	CashTips        Cents            `json:"box13a"` // 2026 on
	TipCodes        []string         `json:"box13b"` // 2026 on
	Overtime        Cents            `json:"box14"`  // 2026 on
	NQDC            Cents            `json:"box15"`
	FATCA           bool             `json:"fatca"`
	States          []StateTaxIncome `json:"states"` // boxes 16-18
	ReportAs        string           `json:"reportAs"`
	BusinessID      string           `json:"businessId"`
	// 2025 only: the form had no boxes for these yet (boxes 13a and 14 from 2026).
	QualifiedTips     Cents `json:"qualifiedTips"`     // qualified tips included in box 3
	QualifiedOvertime Cents `json:"qualifiedOvertime"` // qualified overtime pay included in box 3
}

// ---------------------------------------------------------------------------
// Form 1099-G, Certain Government Payments (kind "1099g").

type Form1099G struct {
	DocBase
	Issuer
	Unemployment       Cents      `json:"box1"`
	StateRefund        Cents      `json:"box2"`
	RefundYear         int        `json:"box3"`
	FederalWithheld    Cents      `json:"box4"`
	RTAA               Cents      `json:"box5"`
	TaxableGrants      Cents      `json:"box6"`
	Agriculture        Cents      `json:"box7"`
	TradeOrBusiness    bool       `json:"box8"`
	MarketGain         Cents      `json:"box9"`
	FamilyLeave        Cents      `json:"box10"` // 2026 on
	States             []StateTax `json:"states"`
	UnemploymentRepaid Cents      `json:"unemploymentRepaid"` // paid back in the same year
}

// ---------------------------------------------------------------------------
// Form SSA-1099, Social Security Benefit Statement (kind "ssa1099"). It is
// issued by the Social Security Administration, so it has no issuer boxes.

type FormSSA1099 struct {
	DocBase
	BenefitsPaid    Cents `json:"box3"`
	BenefitsRepaid  Cents `json:"box4"`
	NetBenefits     Cents `json:"box5"` // box 3 minus box 4; negative when more was repaid
	FederalWithheld Cents `json:"box6"`
	// Medicare premiums deducted from the benefits, from "Description of
	// amount in box 3".
	MedicarePartB Cents `json:"medicarePartB"`
	MedicarePartC Cents `json:"medicarePartC"` // Medicare Advantage premium
	MedicarePartD Cents `json:"medicarePartD"` // prescription drug premium
}

// ---------------------------------------------------------------------------
// Form 1098, Mortgage Interest Statement (kind "1098").

type Form1098 struct {
	DocBase
	Issuer
	Interest           Cents  `json:"box1"`
	Principal          Cents  `json:"box2"`
	OriginationDate    string `json:"box3"`
	RefundedInterest   Cents  `json:"box4"`
	Insurance          Cents  `json:"box5"`
	Points             Cents  `json:"box6"`
	SameAddress        bool   `json:"box7"`
	PropertyAddress    string `json:"box8"`
	Properties         int    `json:"box9"`
	OtherText          string `json:"box10"`
	PropertyTax        Cents  `json:"propertyTax"` // real estate tax the lender shows in box 10
	AcquisitionDate    string `json:"box11"`
	HomeType           string `json:"homeType"`       // "main", "second" or "other"
	UsedToBuyOrImprove *bool  `json:"usedForHome"`    // all of the loan bought, built or improved the home
	AverageBalance     Cents  `json:"averageBalance"` // average balance during the year, for the loan limit (Pub. 936)
}

// ---------------------------------------------------------------------------
// Form 1098-E, Student Loan Interest Statement (kind "1098e").

type Form1098E struct {
	DocBase
	Issuer
	Interest     Cents `json:"box1"`
	FeesExcluded bool  `json:"box2"`
}

// ---------------------------------------------------------------------------
// Form 1098-T, Tuition Statement (kind "1098t"). The owner is the student.

type Form1098T struct {
	DocBase
	Issuer
	Payments            Cents `json:"box1"`
	PriorYearAdjustment Cents `json:"box4"`
	Scholarships        Cents `json:"box5"`
	PriorYearAidChange  Cents `json:"box6"`
	NextYearTerm        bool  `json:"box7"`
	HalfTime            bool  `json:"box8"`
	Graduate            bool  `json:"box9"`
	InsuranceRefund     Cents `json:"box10"`
}

// ---------------------------------------------------------------------------
// Form 1099-SA, Distributions From an HSA, Archer MSA, or Medicare Advantage
// MSA (kind "1099sa").

type Form1099SA struct {
	DocBase
	Issuer
	Gross          Cents  `json:"box1"`
	ExcessEarnings Cents  `json:"box2"`
	Code           string `json:"box3"`
	DeathValue     Cents  `json:"box4"`
	AccountType    string `json:"accountType"` // box 5: "hsa", "archerMsa" or "maMsa"
	AllMedical     *bool  `json:"allMedical"`  // all of it paid qualified medical costs
	MedicalAmount  Cents  `json:"medicalAmount"`
	RolledOver     Cents  `json:"rolledOver"`
}

// ---------------------------------------------------------------------------
// Form 5498-SA, HSA, Archer MSA, or Medicare Advantage MSA Information (kind
// "5498sa"). Kept for the checks on Form 8889; it is not needed to file.

type Form5498SA struct {
	DocBase
	Issuer
	ArcherContrib   Cents  `json:"box1"`
	Contributions   Cents  `json:"box2"`
	NextYearContrib Cents  `json:"box3"`
	Rollovers       Cents  `json:"box4"`
	Value           Cents  `json:"box5"`
	AccountType     string `json:"accountType"` // box 6
}

// ---------------------------------------------------------------------------
// Form 1099-K, Payment Card and Third Party Network Transactions (kind "1099k").

type Form1099K struct {
	DocBase
	Issuer
	PSEName         string     `json:"pseName"`
	FilerType       string     `json:"filerType"`       // "pse" or "epf"
	TransactionType string     `json:"transactionType"` // "card" or "network"
	Gross           Cents      `json:"box1a"`
	CardNotPresent  Cents      `json:"box1b"`
	CashTips        Cents      `json:"box1c"` // 2026 on
	TipCodes        []string   `json:"box1d"` // 2026 on
	MerchantCode    string     `json:"box2"`
	Transactions    int        `json:"box3"`
	FederalWithheld Cents      `json:"box4"`
	January         Cents      `json:"box5a"`
	February        Cents      `json:"box5b"`
	March           Cents      `json:"box5c"`
	April           Cents      `json:"box5d"`
	May             Cents      `json:"box5e"`
	June            Cents      `json:"box5f"`
	July            Cents      `json:"box5g"`
	August          Cents      `json:"box5h"`
	September       Cents      `json:"box5i"`
	October         Cents      `json:"box5j"`
	November        Cents      `json:"box5k"`
	December        Cents      `json:"box5l"`
	States          []StateTax `json:"states"`
	ReportAs        string     `json:"reportAs"` // "business", "other" or "personal"
	BusinessID      string     `json:"businessId"`
	QualifiedTips   Cents      `json:"qualifiedTips"` // 2025 only: qualified tips included in box 1a (box 1c from 2026)
}

// ---------------------------------------------------------------------------
// Form 1099-DA, Digital Asset Proceeds From Broker Transactions (kind
// "1099da"). One form reports one sale (or one aggregate amount); a document
// holds the forms of one broker account as rows.

type Form1099DA struct {
	DocBase
	Issuer
	Boxes1099DA
}

type Boxes1099DA struct {
	Sales              []DigitalSale `json:"sales"`
	StatementProceeds  Cents         `json:"statementProceeds"`
	StatementCostBasis Cents         `json:"statementCostBasis"`
	States             []StateTax    `json:"states"` // boxes 14-16
}

// DigitalSale is one Form 1099-DA (boxes 1a-12b). Units are kept as printed,
// because a digital asset can have fractional units.
type DigitalSale struct {
	Form8949Box            string `json:"form8949Box"` // G-L
	AssetCode              string `json:"assetCode"`
	AssetName              string `json:"assetName"`
	Units                  string `json:"units"`
	DateAcquired           string `json:"dateAcquired"`
	DateSold               string `json:"dateSold"`
	Proceeds               Cents  `json:"proceeds"`
	CostBasis              Cents  `json:"costBasis"`
	AccruedMarketDiscount  Cents  `json:"accruedMarketDiscount"`
	WashSaleLossDisallowed Cents  `json:"washSaleLossDisallowed"`
	BasisReported          bool   `json:"basisReported"`
	ProceedsReported       string `json:"proceedsReported"` // box 3a: "gross" or "net"
	QOF                    bool   `json:"qof"`
	FederalWithheld        Cents  `json:"federalTaxWithheld"`
	LossNotAllowed         bool   `json:"lossNotAllowed"`
	Term                   string `json:"term"` // box 6: "short", "long" or "ordinary"
	CashOnly               bool   `json:"cashOnly"`
	CustomerInfo           bool   `json:"customerInfo"` // the broker relied on acquisition information from the customer
	Noncovered             bool   `json:"noncovered"`
	Aggregate              string `json:"aggregate"` // box 11a: "stablecoins" or "nfts"
	AggregateTransactions  int    `json:"aggregateTransactions"`
	NFTFirstSales          Cents  `json:"nftFirstSales"`
	UnitsTransferredIn     string `json:"unitsTransferredIn"`
	TransferInDate         string `json:"transferInDate"`
	Summary                bool   `json:"summary"`
	AdjustmentCodes        string `json:"adjustmentCodes"`
	Adjustment             Cents  `json:"adjustment"`
}

// ---------------------------------------------------------------------------
// Form 1099-OID, Original Issue Discount (kind "1099oid").

type Form1099OID struct {
	DocBase
	Issuer
	Boxes1099OID
}

type Boxes1099OID struct {
	OID                Cents      `json:"box1"`
	OtherInterest      Cents      `json:"box2"`
	EarlyWithdrawal    Cents      `json:"box3"`
	FederalWithheld    Cents      `json:"box4"`
	MarketDiscount     Cents      `json:"box5"`
	AcquisitionPremium Cents      `json:"box6"`
	Description        string     `json:"box7"`
	TreasuryOID        Cents      `json:"box8"`
	InvestmentExpenses Cents      `json:"box9"`
	BondPremium        Cents      `json:"box10"`
	TaxExemptOID       Cents      `json:"box11"`
	FATCA              bool       `json:"fatca"`
	States             []StateTax `json:"states"` // boxes 12-14
}

// ---------------------------------------------------------------------------
// Form W-2G, Certain Gambling Winnings (kind "w2g"). The winner's numbers
// (boxes 9, 11 and 12) and the casino's own boxes (5, 6, 8, 10) are not kept.
// The form has no account number box, so it does not embed Issuer.

type FormW2G struct {
	DocBase
	IssuerName      string `json:"issuerName"` // PAYER'S name
	IssuerTIN       string `json:"issuerTin"`  // PAYER'S TIN
	Corrected       bool   `json:"corrected"`
	Winnings        Cents  `json:"box1"`
	DateWon         string `json:"box2"`
	WagerType       string `json:"box3"`
	FederalWithheld Cents  `json:"box4"`
	IdenticalWagers Cents  `json:"box7"`
	State           string `json:"state"`   // box 13, state part
	StateID         string `json:"stateId"` // box 13, payer's state identification number
	StateWinnings   Cents  `json:"box14"`
	StateWithheld   Cents  `json:"box15"`
	LocalWinnings   Cents  `json:"box16"`
	LocalWithheld   Cents  `json:"box17"`
	Locality        string `json:"box18"`
}

// ---------------------------------------------------------------------------
// Form 1098-VLI, Vehicle Loan Interest Statement (kind "1098vli"), new for
// 2026. For 2025 the same kind holds the lender's own statement, which has no
// box numbers; its two questions about the car are then asked here.

type Form1098VLI struct {
	DocBase
	Issuer
	Interest         Cents  `json:"box1"`
	VehicleYear      int    `json:"box2a"`
	Make             string `json:"box2b"`
	Model            string `json:"box2c"`
	VIN              string `json:"box2d"`
	OriginationDate  string `json:"box3a"`
	AcquisitionDate  string `json:"box3b"`
	Principal        Cents  `json:"box4"`
	RefundedInterest Cents  `json:"box5"`
	OriginalUseBox   bool   `json:"box6"`          // 2026 on: original use began with the payer of record
	USAssemblyBox    bool   `json:"box7"`          // 2026 on: final assembly in the United States
	OriginalUse      *bool  `json:"originalUse"`   // 2025: asked here
	AssembledInUS    *bool  `json:"assembledInUs"` // 2025: asked here
	BusinessInterest Cents  `json:"businessInterest"`
	PersonalUse      *bool  `json:"personalUse"`
}

// ---------------------------------------------------------------------------
// A form this version doesn't cover (kind "notcovered"), such as a 1099-S or
// a K-1. It has no amounts; its presence marks the return as not complete.

type FormNotCovered struct {
	DocBase
	Form       string `json:"form"`     // "1099s", "1099c", "1099q", "k1", "1095a", "rrb1099" or "other"
	FormName   string `json:"formName"` // for "other": the form's name as printed
	IssuerName string `json:"issuerName"`
}

// newDocument returns a pointer to an empty body of a document kind (nil for
// an unknown kind).
func newDocument(kind string) any {
	switch kind {
	case KindW2:
		return &FormW2{}
	case Kind1099INT:
		return &Form1099INT{}
	case Kind1099DIV:
		return &Form1099DIV{}
	case Kind1099B:
		return &Form1099B{}
	case KindComposite:
		return &CompositeStatement{}
	case Kind1099R:
		return &Form1099R{}
	case Kind1099NEC:
		return &Form1099NEC{}
	case Kind1099MISC:
		return &Form1099MISC{}
	case Kind1099G:
		return &Form1099G{}
	case KindSSA1099:
		return &FormSSA1099{}
	case Kind1098:
		return &Form1098{}
	case Kind1098E:
		return &Form1098E{}
	case Kind1098T:
		return &Form1098T{}
	case Kind1099SA:
		return &Form1099SA{}
	case Kind5498SA:
		return &Form5498SA{}
	case Kind1099K:
		return &Form1099K{}
	case Kind1099DA:
		return &Form1099DA{}
	case Kind1099OID:
		return &Form1099OID{}
	case KindW2G:
		return &FormW2G{}
	case Kind1098VLI:
		return &Form1098VLI{}
	case KindNotCovered:
		return &FormNotCovered{}
	}
	return nil
}

// SerieX Tax entry data: what goes inside the household-level section, the per-year sections, the
// documents and the plans (scenarios) that the server stores as JSON bodies, plus the catalog that
// describes every document kind and section for the screens.
//
// This file mirrors the Go package tax/server/internal/model field for field. A Go test
// (typescript_test.go) checks that every interface here has exactly the JSON fields of its Go type
// and that every choice list matches; change both sides together.
//
// Conventions:
// - Cents: money in whole cents, a JSON integer (12345 is $123.45). Losses are negative.
// - DateString: "YYYY-MM-DD", or "" when not entered.
// - boolean | null: a yes/no question; null means not answered yet.
// - A choice is a string from its list; "" means not chosen yet.
// - Missing fields mean their zero value. The server keeps a body exactly as it was sent, so a saved
//   body may lack keys and may hold null where these types say a list or group (Go writes an empty
//   list as null). Read bodies defensively (`data.box12 ?? []`); write full bodies.
// - Identity numbers (Social Security numbers, ITINs, IP PINs, bank numbers) are never in a section or
//   document: they travel as an Identity at print time. Payer and business numbers are EINs only.
// - Documents use the box numbers printed on the paper form as keys (box1, box12, box1a). A box that
//   exists only on some years' forms stays zero in the other years; the catalog says which years
//   have it (from/until) and the server refuses values in the wrong year.
// - People are referred to by id: 'taxpayer', 'spouse', or a dependent's id.

export type Cents = number;
export type DateString = string;
/** 'taxpayer', 'spouse' or a dependent's id. */
export type PersonId = string;

// ---------------------------------------------------------------------------------------------
// Kinds and section names

/** In the order of the "Add a document" dialog, by group. */
export const DOCUMENT_KINDS = [
  'w2',
  'composite',
  '1099int',
  '1099div',
  '1099b',
  '1099da',
  '1099oid',
  '1099r',
  'ssa1099',
  '1098',
  '1098vli',
  '1098t',
  '1098e',
  '1099sa',
  '5498sa',
  '1099g',
  '1099nec',
  '1099misc',
  '1099k',
  'w2g',
  'notcovered',
] as const;
export type DocumentKind = (typeof DOCUMENT_KINDS)[number];

/** Sections of the whole household (saved with year 0). */
export const HOUSEHOLD_SECTIONS = ['people'] as const;
export type HouseholdSectionName = (typeof HOUSEHOLD_SECTIONS)[number];

/** Sections saved once per tax year. */
export const YEAR_SECTIONS = [
  'profile',
  'income',
  'adjustments',
  'itemized',
  'charity',
  'business',
  'estimates',
  'hsa',
  'ira',
  'education',
  'childcare',
  'prior',
  'print',
  'review',
  'planning',
] as const;
export type YearSectionName = (typeof YEAR_SECTIONS)[number];

/** Owner of a document (kept by the store next to the body): a person, 'joint', or a dependent's id. */
export type DocumentOwner = 'taxpayer' | 'spouse' | 'joint' | string;

// ---------------------------------------------------------------------------------------------
// Choice lists (the same values as the Go lists; labels and help come from the catalog)

export type DocStatus = 'paper' | 'estimate' | 'expected' | 'notComing';
export type EstimateMethod = 'payStub' | 'lastYear' | 'rough' | 'statement' | 'typed';
export type DocOrigin = 'typed' | 'payroll' | 'pdf';
export type PayFrequency = 'weekly' | 'biweekly' | 'semimonthly' | 'monthly';
export type W2Box12Code =
  | 'A'
  | 'B'
  | 'C'
  | 'D'
  | 'E'
  | 'F'
  | 'G'
  | 'H'
  | 'J'
  | 'K'
  | 'L'
  | 'M'
  | 'N'
  | 'P'
  | 'Q'
  | 'R'
  | 'S'
  | 'T'
  | 'V'
  | 'W'
  | 'Y'
  | 'Z'
  | 'AA'
  | 'BB'
  | 'DD'
  | 'EE'
  | 'FF'
  | 'GG'
  | 'HH'
  | 'II'
  | 'TA'
  | 'TP'
  | 'TT';
export type R1099DistributionCode =
  | '1'
  | '2'
  | '3'
  | '4'
  | '5'
  | '6'
  | '7'
  | '8'
  | '9'
  | 'A'
  | 'B'
  | 'C'
  | 'D'
  | 'E'
  | 'F'
  | 'G'
  | 'H'
  | 'J'
  | 'K'
  | 'L'
  | 'M'
  | 'N'
  | 'P'
  | 'Q'
  | 'R'
  | 'S'
  | 'T'
  | 'U'
  | 'W'
  | 'Y';
export type SA1099DistributionCode = '1' | '2' | '3' | '4' | '5' | '6';
export type Form5329Exception =
  | '01'
  | '02'
  | '03'
  | '04'
  | '05'
  | '06'
  | '07'
  | '08'
  | '09'
  | '10'
  | '11'
  | '12'
  | '13'
  | '14'
  | '15'
  | '16'
  | '17'
  | '18'
  | '19'
  | '20'
  | '21'
  | '22'
  | '23'
  | '24'
  | '99';
export type SaleTerm = 'short' | 'long' | 'ordinary';
export type Form8949Box = 'A' | 'B' | 'C' | 'D' | 'E' | 'F';
/** Form 8949 boxes for digital assets. */
export type Form8949BoxDA = 'G' | 'H' | 'I' | 'J' | 'K' | 'L';
export type Aggregate1099DA = 'stablecoins' | 'nfts';
export type NotCoveredForm = '1099s' | '1099c' | '1099q' | 'k1' | '1095a' | 'rrb1099' | 'other';
export type IRAKind = 'traditional' | 'roth';
export type BalanceKind = 'traditionalIra' | 'rothIra' | 'workplacePlan';
export type BillKind = 'propertyTax' | 'stateTax' | 'medical' | 'other';
export type ProceedsReported = 'gross' | 'net';
/** Forms 1099-NEC and 1099-MISC use 'business' | 'other'; Form 1099-K also 'personal'. */
export type ReportAs = 'business' | 'other' | 'personal';
export type ReportAsWork = 'business' | 'other';
export type HSAAccountType = 'hsa' | 'archerMsa' | 'maMsa';
export type FilerType1099K = 'pse' | 'epf';
export type TransactionType1099K = 'card' | 'network';
export type HomeType = 'main' | 'second' | 'other';
export type AfterTaxMoney = 'no' | 'yes' | 'unsure';
export type IDKind = 'ssn' | 'ssnNoWork' | 'itin' | 'atin' | 'applied' | 'none';
export type Relationship =
  | 'son'
  | 'daughter'
  | 'stepson'
  | 'stepdaughter'
  | 'fosterChild'
  | 'brother'
  | 'sister'
  | 'halfBrother'
  | 'halfSister'
  | 'stepbrother'
  | 'stepsister'
  | 'grandchild'
  | 'niece'
  | 'nephew'
  | 'parent'
  | 'stepparent'
  | 'grandparent'
  | 'aunt'
  | 'uncle'
  | 'sonInLaw'
  | 'daughterInLaw'
  | 'fatherInLaw'
  | 'motherInLaw'
  | 'brotherInLaw'
  | 'sisterInLaw'
  | 'none';
export type Citizenship = 'usCitizen' | 'usResident' | 'canadaMexico' | 'other';
export type FilingStatus = 'single' | 'mfj' | 'mfs' | 'hoh' | 'qss';
export type DeductionChoice = 'auto' | 'itemize' | 'standard';
export type RefundMethod = 'deposit' | 'check';
export type BankAccountType = 'checking' | 'savings';
export type Custody = 'released' | 'received';
export type LifeEvent =
  | 'employer'
  | 'freelance'
  | 'tipsOvertime'
  | 'unemployment'
  | 'socialSecurity'
  | 'bankBrokerage'
  | 'soldInvestments'
  | 'digitalAssets'
  | 'retirementPayout'
  | 'hsa'
  | 'mortgage'
  | 'college'
  | 'studentLoan'
  | 'childCare'
  | 'carLoan'
  | 'charity'
  | 'estimatedTax'
  | 'gambling'
  | 'ira'
  | 'baby';
export type NotCoveredItem =
  | 'rental'
  | 'farm'
  | 'k1'
  | 'marketplace'
  | 'foreign'
  | 'homeSale'
  | 'cancelledDebt'
  | 'householdEmployees';
/** Tips not reported to an employer are entered on that job's W-2 (FormW2.unreportedTips). */
export type EarnedType = 'householdWages' | 'medicaidWaiver' | 'otherEarned' | 'combatPay';
export type OtherIncomeType =
  | 'gambling'
  | 'cancellationOfDebt'
  | 'alaskaDividend'
  | 'juryDuty'
  | 'prizes'
  | 'hobby'
  | 'stockOptions'
  | 'personalPropertyRental'
  | 'olympic'
  | 'able'
  | 'scholarship'
  | 'nqdc'
  | 'incarcerated'
  | 'digitalAssets'
  | 'other';
export type AdjustmentType =
  | 'juryDutyRepaid'
  | 'personalPropertyRentalExpenses'
  | 'olympicNontaxable'
  | 'reforestation'
  | 'tradeActRepayment'
  | 'plan501c18'
  | 'chaplain403b'
  | 'discriminationFees'
  | 'whistleblowerFees'
  | 'other';
export type ItemizedType =
  | 'gamblingLosses'
  | 'disasterLoss'
  | 'incomePropertyLoss'
  | 'estateTaxIRD'
  | 'bondPremium'
  | 'contingentDebtLoss'
  | 'claimOfRight'
  | 'unrecoveredPension'
  | 'impairmentWork';
export type SEPlan = 'sep' | 'simple' | 'solo401k';
export type AccountingMethod = 'cash' | 'accrual' | 'other';
export type InventoryMethod = 'cost' | 'lowerOfCostOrMarket' | 'other';
export type AtRisk = 'all' | 'some';
export type VehicleMethod = 'mileage' | 'actual';
export type GiftKind = 'cash' | 'items' | 'stock';
export type AcquiredHow = 'purchase' | 'gift' | 'inheritance' | 'exchange';
export type Coverage = 'none' | 'self' | 'family';
export type CreditChoice = 'auto' | 'aotc' | 'llc' | 'none';
export type PaymentStatus = 'paid' | 'planned';
export type PaidBy = 'taxpayer' | 'spouse' | 'joint';
export type CarryoverKind = 'cash' | 'capitalGainProperty' | 'otherProperty';
export type CopyChoice = 'draft' | 'final';
export type CopyKind = 'draft' | 'final' | 'plan' | 'report';
export type FiledMethod = 'mail' | 'service' | 'other';
export type TopicStatus = 'open' | 'done' | 'notApplicable';
export type FindingStatus = 'checked' | 'dismissed';
/** Next year's Form 1040-ES vouchers: none, the safe amount in four parts, or amounts you choose. */
export type VoucherChoice = 'none' | 'safe' | 'chosen';
/** 'public': most charities (50% limit organizations); 'other': lower limits. */
export type CharityType = 'public' | 'other';

// ---------------------------------------------------------------------------------------------
// Shared pieces

export interface Address {
  street: string;
  apt: string;
  city: string;
  /** Two-letter state or territory code. */
  state: string;
  /** 12345 or 12345-6789. */
  zip: string;
  /** Only for a foreign address ("" means the United States). */
  country: string;
  province: string;
  postalCode: string;
}

export interface PersonAmount {
  person: PersonId;
  amount: Cents;
}

// ---------------------------------------------------------------------------------------------
// Documents

/** What every document has besides its boxes. */
export interface DocBase {
  status: DocStatus | '';
  /** How an estimate was made; kept after the paper form arrives. */
  estimate: Estimate | null;
  origin: DocOrigin | '';
  /** What it was brought in from (set by the bring-in feature, so it can be refreshed). */
  sourceRef: string;
  /** A joint document: the taxpayer's share in percent; 0 means half each (separate-return comparisons only). */
  taxpayerShare: number;
  note: string;
}

export interface Estimate {
  method: EstimateMethod | '';
  /** The date the numbers are from. */
  asOf: DateString;
  /** From last year's form: the change applied, in percent (3 = 3%). */
  raisePercent: number;
}

/** Who issued a 1099, 1098 or 5498 form, the account number and the CORRECTED box. */
export interface Issuer {
  issuerName: string;
  /** An employer identification number only, 12-3456789 (never a person's Social Security number). */
  issuerTin: string;
  /** The last 4 digits are enough. */
  accountNumber: string;
  corrected: boolean;
}

export interface StateTax {
  state: string;
  stateId: string;
  tax: Cents;
}

export interface StateTaxIncome {
  state: string;
  stateId: string;
  tax: Cents;
  /** State income (1099-NEC, 1099-MISC) or state distribution (1099-R). */
  income: Cents;
}

export interface LocalTaxIncome {
  locality: string;
  tax: Cents;
  income: Cents;
}

/** Form W-2, Wage and Tax Statement (kind 'w2'). The owner is the employee. */
export interface FormW2 extends DocBase {
  /** c Employer's name. */
  issuerName: string;
  /** b Employer identification number (EIN). */
  issuerTin: string;
  /** d Control number. */
  controlNumber: string;
  /** 1 Wages, tips, other compensation. */
  box1: Cents;
  /** 2 Federal income tax withheld. */
  box2: Cents;
  /** 3 Social security wages. */
  box3: Cents;
  /** 4 Social security tax withheld. */
  box4: Cents;
  /** 5 Medicare wages and tips. */
  box5: Cents;
  /** 6 Medicare tax withheld. */
  box6: Cents;
  /** 7 Social security tips. */
  box7: Cents;
  /** 8 Allocated tips. */
  box8: Cents;
  /** 10 Dependent care benefits. */
  box10: Cents;
  /** 11 Nonqualified plans. */
  box11: Cents;
  /** 12a-12d codes and amounts (at most 4). */
  box12: W2Code[];
  /** 13 Statutory employee. */
  statutoryEmployee: boolean;
  /** 13 Retirement plan. */
  retirementPlan: boolean;
  /** 13 Third-party sick pay. */
  thirdPartySickPay: boolean;
  /** 14 (2025) or 14a (2026 on) Other. */
  box14: W2Other[];
  /** 14b Treasury Tipped Occupation Code(s), 2026 on: up to two 3-digit codes. */
  box14b: string[];
  /** 15-20 state and local lines (at most 2). */
  states: W2State[];
  /** 2025 only: qualified tips for the tips deduction. */
  qualifiedTips: Cents;
  /** 2025 only: qualified overtime pay for the overtime deduction. */
  qualifiedOvertime: Cents;
  /** Tips from this job not reported to the employer (Form 4137); null when none. */
  unreportedTips: UnreportedTips | null;
  /** The pay stub an estimate was projected from. */
  payStub: PayStub | null;
}

/**
 * One row of Form 4137 line 1: tips from this job not all reported to the employer (the employer's
 * name and number are the W-2's boxes c and b). Form 1040 line 1c adds received minus reported of
 * every job; qualified feeds Schedule 1-A.
 */
export interface UnreportedTips {
  /** Column (c): every cash and charge tip received, reported or not. */
  received: Cents;
  /** Column (d): the tips reported to the employer. */
  reported: Cents;
  /** Line 5: not reported because they were under $20 in a month. */
  under20: Cents;
  /** The qualified tips included in column (c). */
  qualified: Cents;
}

export interface W2Code {
  code: W2Box12Code | '';
  amount: Cents;
  /** Only for a make-up contribution for military service: the year printed after the code; 0 otherwise. */
  year: number;
}

export interface W2Other {
  label: string;
  amount: Cents;
}

export interface W2State {
  state: string;
  employerStateId: string;
  stateWages: Cents;
  stateTax: Cents;
  localWages: Cents;
  localTax: Cents;
  locality: string;
}

/** Year-to-date amounts of a pay stub, projected to a W-2 estimate. */
export interface PayStub {
  payDate: DateString;
  frequency: PayFrequency | '';
  ytdGross: Cents;
  ytdFederalTax: Cents;
  ytdSocialSecurityTax: Cents;
  ytdMedicareTax: Cents;
  /** Before-tax 401(k), 403(b) or 457(b) money. */
  ytdRetirement: Cents;
  /** Roth 401(k), 403(b) or 457(b) money. */
  ytdRoth: Cents;
  /** Before-tax health, dental, vision, FSA and HSA money (cafeteria plan). */
  ytdBenefits: Cents;
  /** The part of ytdBenefits that went to an HSA. */
  ytdHsa: Cents;
  takeHome: Cents;
  /** Typed by the person; 0 = worked out from the pay date. */
  paychecksSoFar: number;
  /** Used only when paychecksSoFar is typed. */
  paychecksLeft: number;
}

/** A W-2 projected to December 31 from a pay stub (model.ProjectPayStub). */
export interface PayStubProjection {
  paychecksSoFar: number;
  paychecksLeft: number;
  nextPayDates: DateString[];
  perPaycheck: Cents;
  gross: Cents;
  box1: Cents;
  box2: Cents;
  /** Before the Social Security wage limit until the server caps it (CapSocialSecurity). */
  box3: Cents;
  /** Before the Social Security wage limit until the server caps it (CapSocialSecurity). */
  box4: Cents;
  box5: Cents;
  box6: Cents;
  /** Box 12 code D, E or G. */
  retirement: Cents;
  /** Box 12 code AA, BB or EE. */
  roth: Cents;
  /** Box 12 code W. */
  hsa: Cents;
}

/** Boxes of a Form 1099-INT, alone or inside a composite statement. */
export interface Boxes1099INT {
  /** 1 Interest income. */
  box1: Cents;
  /** 2 Early withdrawal penalty. */
  box2: Cents;
  /** 3 Interest on U.S. Savings Bonds and Treasury obligations. */
  box3: Cents;
  /** 4 Federal income tax withheld. */
  box4: Cents;
  /** 5 Investment expenses. */
  box5: Cents;
  /** 6 Foreign tax paid. */
  box6: Cents;
  /** 7 Foreign country or U.S. territory. */
  box7: string;
  /** 8 Tax-exempt interest. */
  box8: Cents;
  /** 9 Specified private activity bond interest. */
  box9: Cents;
  /** 10 Market discount. */
  box10: Cents;
  /** 11 Bond premium. */
  box11: Cents;
  /** 12 Bond premium on Treasury obligations. */
  box12: Cents;
  /** 13 Bond premium on tax-exempt bond. */
  box13: Cents;
  /** 14 Tax-exempt and tax credit bond CUSIP no. */
  box14: string;
  /** FATCA filing requirement. */
  fatca: boolean;
  /** 15-17. */
  states: StateTax[];
  /** Part of box 1 received for someone else (subtracted on Schedule B). */
  nominee: Cents;
  /** Interest paid to the seller when a bond was bought (subtracted on Schedule B). */
  accruedInterest: Cents;
}

/** Form 1099-INT, Interest Income (kind '1099int'). */
export interface Form1099INT extends DocBase, Issuer, Boxes1099INT {}

/** Boxes of a Form 1099-DIV, alone or inside a composite statement. */
export interface Boxes1099DIV {
  /** 1a Total ordinary dividends. */
  box1a: Cents;
  /** 1b Qualified dividends. */
  box1b: Cents;
  /** 2a Total capital gain distr. */
  box2a: Cents;
  /** 2b Unrecap. Sec. 1250 gain. */
  box2b: Cents;
  /** 2c Section 1202 gain. */
  box2c: Cents;
  /** 2d Collectibles (28%) gain. */
  box2d: Cents;
  /** 2e Section 897 ordinary dividends. */
  box2e: Cents;
  /** 2f Section 897 capital gain. */
  box2f: Cents;
  /** 3 Nondividend distributions. */
  box3: Cents;
  /** 4 Federal income tax withheld. */
  box4: Cents;
  /** 5 Section 199A dividends. */
  box5: Cents;
  /** 6 Investment expenses. */
  box6: Cents;
  /** 7 Foreign tax paid. */
  box7: Cents;
  /** 8 Foreign country or U.S. possession. */
  box8: string;
  /** 9 Cash liquidation distributions. */
  box9: Cents;
  /** 10 Noncash liquidation distributions. */
  box10: Cents;
  /** 11 FATCA filing requirement. */
  fatca: boolean;
  /** 12 Exempt-interest dividends. */
  box12: Cents;
  /** 13 Specified private activity bond interest dividends. */
  box13: Cents;
  /** 14-16. */
  states: StateTax[];
  /** Part of box 1a received for someone else (subtracted on Schedule B). */
  nominee: Cents;
}

/** Form 1099-DIV, Dividends and Distributions (kind '1099div'). */
export interface Form1099DIV extends DocBase, Issuer, Boxes1099DIV {}

/** Boxes of a Form 1099-B, alone or inside a composite statement. */
export interface Boxes1099B {
  /** One row per sale, or one row per category total (summary). */
  sales: Sale[];
  /** Totals typed once from the statement's summary page, to check the rows. */
  statementProceeds: Cents;
  statementCostBasis: Cents;
  /** 8 Profit or (loss) realized in the year on closed contracts. */
  box8: Cents;
  /** 9 Unrealized profit or (loss) on open contracts at the end of last year. */
  box9: Cents;
  /** 10 Unrealized profit or (loss) on open contracts at the end of the year. */
  box10: Cents;
  /** 11 Aggregate profit or (loss) on contracts. */
  box11: Cents;
  /** 13 Bartering. */
  box13: Cents;
  fatca: boolean;
  /** 14-16. */
  states: StateTax[];
}

/** One sale of a Form 1099-B (boxes 1a-7 and 12), or a category total when summary is set. */
export interface Sale {
  /** Applicable checkbox on Form 8949. */
  form8949Box: Form8949Box | '';
  /** 1a Description of property. */
  description: string;
  /** 1b Date acquired: a date, 'various' or 'inherited'. */
  dateAcquired: string;
  /** 1c Date sold or disposed: a date or 'various'. */
  dateSold: string;
  /** 1d Proceeds. */
  proceeds: Cents;
  /** 1e Cost or other basis. */
  costBasis: Cents;
  /** 1f Accrued market discount. */
  accruedMarketDiscount: Cents;
  /** 1g Wash sale loss disallowed. */
  washSaleLossDisallowed: Cents;
  /** 2 Short-term, long-term or ordinary. */
  term: SaleTerm | '';
  /** 3 Collectibles. */
  collectibles: boolean;
  /** 3 QOF. */
  qof: boolean;
  /** 4 Federal income tax withheld. */
  federalTaxWithheld: Cents;
  /** 5 Noncovered security. */
  noncovered: boolean;
  /** 6 Reported to IRS: gross or net proceeds. */
  proceedsReported: ProceedsReported | '';
  /** 7 Loss is not allowed based on amount in 1d. */
  lossNotAllowed: boolean;
  /** 12 Basis reported to IRS. */
  basisReported: boolean;
  /** A total of several sales from the statement summary. */
  summary: boolean;
  /** The person's own Form 8949 column (f) codes. */
  adjustmentCodes: string;
  /** The person's own Form 8949 column (g) amount; negative lowers the gain. */
  adjustment: Cents;
}

/** Form 1099-B (kind '1099b'). */
export interface Form1099B extends DocBase, Issuer, Boxes1099B {}

/** Brokerage statement with several Forms 1099 (kind 'composite'). A part is null when absent. */
export interface CompositeStatement extends DocBase, Issuer {
  int: Boxes1099INT | null;
  div: Boxes1099DIV | null;
  b: Boxes1099B | null;
  da: Boxes1099DA | null;
  r: CompositeR | null;
  oid: Boxes1099OID | null;
  misc: Boxes1099MISC | null;
}

/**
 * The Form 1099-R part of a brokerage statement. A payout from an IRA or plan belongs to one person:
 * a joint statement must say whose (the server refuses it otherwise); on one person's statement it is
 * that person's.
 */
export interface CompositeR extends Boxes1099R {
  /** 'taxpayer' or 'spouse'. */
  person: PersonId;
}

/** Form 1099-R (kind '1099r'). */
export interface Form1099R extends DocBase, Issuer, Boxes1099R {}

/** Boxes of a Form 1099-R, alone or inside a composite statement, and the questions about the money. */
export interface Boxes1099R {
  /** 1 Gross distribution. */
  box1: Cents;
  /** 2a Taxable amount. */
  box2a: Cents;
  /** 2b Taxable amount not determined. */
  taxableNotDetermined: boolean;
  /** 2b Total distribution. */
  totalDistribution: boolean;
  /** 3 Capital gain (included in box 2a). */
  box3: Cents;
  /** 4 Federal income tax withheld. */
  box4: Cents;
  /** 5 Employee contributions/Designated Roth contributions or insurance premiums. */
  box5: Cents;
  /** 6 Net unrealized appreciation in employer's securities. */
  box6: Cents;
  /** 7 (2025) or 7a (2026 on) Distribution code(s): one or two codes. */
  box7: R1099DistributionCode[];
  /** 7 (2025) or 7b (2026 on) IRA/SEP/SIMPLE. */
  iraSepSimple: boolean;
  /** 7c Trump account (2026 on). */
  trumpAccount: boolean;
  /** 7d Earnings on excess contrib. (2026 on). */
  box7d: Cents;
  /** 8 (2025) or 8a (2026 on) Other. */
  box8: Cents;
  /** 8 percentage (2025) or 8b Percentage of annuity contract (2026 on). */
  box8Percent: number;
  /** 9a Your percentage of total distribution. */
  box9a: number;
  /** 9b Total employee contributions. */
  box9b: Cents;
  /** 10 Amount allocable to IRR within 5 years. */
  box10: Cents;
  /** 11 1st year of desig. Roth contrib. (0 when blank). */
  box11: number;
  /** 12 FATCA filing requirement. */
  fatca: boolean;
  /** 13 Date of payment. */
  box13: DateString;
  /** 14-16. */
  states: StateTaxIncome[];
  /** 17-19. */
  locals: LocalTaxIncome[];
  /** Put back into a plan or IRA within 60 days. */
  rolledOver: Cents;
  /** Given straight to charity from an IRA (qualified charitable distribution). */
  qcd: Cents;
  /** Moved into a Roth IRA. */
  convertedToRoth: Cents;
  /** Insurance premiums of a retired public safety officer paid from a government plan (Form 1040 "PSO"). */
  psoPremiums: Cents;
  /** Nondeductible (after-tax) IRA money: Form 8606. */
  afterTaxMoney: AfterTaxMoney | '';
  /** Form 5329 exception number to the extra 10% tax. */
  exceptionCode: Form5329Exception | '';
  exceptionAmount: Cents;
}

/** Form 1099-NEC, Nonemployee Compensation (kind '1099nec'). */
export interface Form1099NEC extends DocBase, Issuer {
  /** 1 (2025) or 1a (2026 on) Nonemployee compensation. */
  box1: Cents;
  /** 1b Cash tips (2026 on). */
  box1b: Cents;
  /** 1c TTOC (2026 on). */
  box1c: string[];
  /** 1d Overtime compensation (2026 on). */
  box1d: Cents;
  /** 2 Payer made direct sales totaling $5,000 or more. */
  box2: boolean;
  /** 3 Excess golden parachute payments. */
  box3: Cents;
  /** 4 Federal income tax withheld. */
  box4: Cents;
  /** 5-7. */
  states: StateTaxIncome[];
  reportAs: ReportAsWork | '';
  /** The business (section 'business') this income belongs to. */
  businessId: string;
  /** 2025 only: qualified tips included in box 1 (box 1b from 2026). */
  qualifiedTips: Cents;
  /** 2025 only: qualified overtime pay included in box 1 (box 1d from 2026). */
  qualifiedOvertime: Cents;
}

/** Boxes of a Form 1099-MISC, alone or inside a composite statement. */
export interface Boxes1099MISC {
  /** 1 Rents. */
  box1: Cents;
  /** 2 Royalties. */
  box2: Cents;
  /** 3 Other income. */
  box3: Cents;
  /** 4 Federal income tax withheld. */
  box4: Cents;
  /** 5 Fishing boat proceeds. */
  box5: Cents;
  /** 6 Medical and health care payments. */
  box6: Cents;
  /** 7 Payer made direct sales totaling $5,000 or more. */
  box7: boolean;
  /** 8 Substitute payments in lieu of dividends or interest. */
  box8: Cents;
  /** 9 Crop insurance proceeds. */
  box9: Cents;
  /** 10 Gross proceeds paid to an attorney. */
  box10: Cents;
  /** 11 Fish purchased for resale. */
  box11: Cents;
  /** 12 Section 409A deferrals. */
  box12: Cents;
  /** 13a Cash tips (2026 on). */
  box13a: Cents;
  /** 13b TTOC (2026 on). */
  box13b: string[];
  /** 14 Overtime compensation (2026 on). */
  box14: Cents;
  /** 15 Nonqualified deferred compensation. */
  box15: Cents;
  /** FATCA filing requirement (box 13 in 2025). */
  fatca: boolean;
  /** 16-18. */
  states: StateTaxIncome[];
  reportAs: ReportAsWork | '';
  businessId: string;
  /** 2025 only: qualified tips included in box 3 (box 13a from 2026). */
  qualifiedTips: Cents;
  /** 2025 only: qualified overtime pay included in box 3 (box 14 from 2026). */
  qualifiedOvertime: Cents;
}

/** Form 1099-MISC (kind '1099misc'). */
export interface Form1099MISC extends DocBase, Issuer, Boxes1099MISC {}

/** Form 1099-G, Certain Government Payments (kind '1099g'). */
export interface Form1099G extends DocBase, Issuer {
  /** 1 Unemployment compensation. */
  box1: Cents;
  /** 2 State or local income tax refunds, credits, or offsets. */
  box2: Cents;
  /** 3 Box 2 amount is for tax year (0 when blank). */
  box3: number;
  /** 4 Federal income tax withheld. */
  box4: Cents;
  /** 5 RTAA payments. */
  box5: Cents;
  /** 6 Taxable grants. */
  box6: Cents;
  /** 7 Agriculture payments. */
  box7: Cents;
  /** 8 If checked, box 2 is trade or business income. */
  box8: boolean;
  /** 9 Market gain. */
  box9: Cents;
  /** 10 Family leave benefits (2026 on). */
  box10: Cents;
  /** 10a-11 (2025) or 11a-12 (2026 on). */
  states: StateTax[];
  /** Unemployment received and paid back in the same year. */
  unemploymentRepaid: Cents;
}

/** Form SSA-1099, Social Security Benefit Statement (kind 'ssa1099'). */
export interface FormSSA1099 extends DocBase {
  /** 3 Benefits Paid in the year. */
  box3: Cents;
  /** 4 Benefits Repaid to SSA in the year. */
  box4: Cents;
  /** 5 Net Benefits (Box 3 minus Box 4); negative when more was repaid. */
  box5: Cents;
  /** 6 Voluntary Federal Income Tax Withheld. */
  box6: Cents;
  /** Medicare premiums deducted from the benefits, from "Description of amount in box 3". */
  medicarePartB: Cents;
  /** Medicare Advantage premium. */
  medicarePartC: Cents;
  /** Prescription drug premium. */
  medicarePartD: Cents;
}

/** Form 1098, Mortgage Interest Statement (kind '1098'). */
export interface Form1098 extends DocBase, Issuer {
  /** 1 Mortgage interest received from payer(s)/borrower(s). */
  box1: Cents;
  /** 2 Outstanding mortgage principal. */
  box2: Cents;
  /** 3 Mortgage origination date. */
  box3: DateString;
  /** 4 Refund of overpaid interest. */
  box4: Cents;
  /** 5 Mortgage insurance premiums. */
  box5: Cents;
  /** 6 Points paid on purchase of principal residence. */
  box6: Cents;
  /** 7 Property address is the borrower's address. */
  box7: boolean;
  /** 8 Address or description of property securing mortgage. */
  box8: string;
  /** 9 Number of properties securing the mortgage. */
  box9: number;
  /** 10 Other (text as printed). */
  box10: string;
  /** Real estate tax the lender shows in box 10. */
  propertyTax: Cents;
  /** 11 Mortgage acquisition date. */
  box11: DateString;
  homeType: HomeType | '';
  /** All of the loan bought, built or improved the home. */
  usedForHome: boolean | null;
  /** Average balance during the year, for the loan limit (Pub. 936). */
  averageBalance: Cents;
}

/** Form 1098-E, Student Loan Interest Statement (kind '1098e'). */
export interface Form1098E extends DocBase, Issuer {
  /** 1 Student loan interest received by lender. */
  box1: Cents;
  /** 2 Box 1 does not include loan origination fees and/or capitalized interest. */
  box2: boolean;
}

/** Form 1098-T, Tuition Statement (kind '1098t'). The owner is the student. */
export interface Form1098T extends DocBase, Issuer {
  /** 1 Payments received for qualified tuition and related expenses. */
  box1: Cents;
  /** 4 Adjustments made for a prior year. */
  box4: Cents;
  /** 5 Scholarships or grants. */
  box5: Cents;
  /** 6 Adjustments to scholarships or grants for a prior year. */
  box6: Cents;
  /** 7 Box 1 includes amounts for an academic period beginning January-March of next year. */
  box7: boolean;
  /** 8 At least half-time student. */
  box8: boolean;
  /** 9 Graduate student. */
  box9: boolean;
  /** 10 Ins. contract reimb./refund. */
  box10: Cents;
}

/** Form 1099-SA (kind '1099sa'). */
export interface Form1099SA extends DocBase, Issuer {
  /** 1 Gross distribution. */
  box1: Cents;
  /** 2 Earnings on excess cont. */
  box2: Cents;
  /** 3 Distribution code. */
  box3: SA1099DistributionCode | '';
  /** 4 FMV on date of death. */
  box4: Cents;
  /** 5 HSA / Archer MSA / MA MSA. */
  accountType: HSAAccountType | '';
  allMedical: boolean | null;
  medicalAmount: Cents;
  rolledOver: Cents;
}

/** Form 5498-SA (kind '5498sa'); not needed to file. */
export interface Form5498SA extends DocBase, Issuer {
  /** 1 Archer MSA contributions. */
  box1: Cents;
  /** 2 Total contributions made in the calendar year. */
  box2: Cents;
  /** 3 Contributions made in the next year for this year. */
  box3: Cents;
  /** 4 Rollover contributions. */
  box4: Cents;
  /** 5 Fair market value of HSA, Archer MSA, or MA MSA. */
  box5: Cents;
  /** 6 HSA / Archer MSA / MA MSA. */
  accountType: HSAAccountType | '';
}

/** Form 1099-K (kind '1099k'). */
export interface Form1099K extends DocBase, Issuer {
  pseName: string;
  filerType: FilerType1099K | '';
  transactionType: TransactionType1099K | '';
  /** 1a Gross amount of payment card/third party network transactions. */
  box1a: Cents;
  /** 1b Card Not Present transactions. */
  box1b: Cents;
  /** 1c Cash tips (2026 on). */
  box1c: Cents;
  /** 1d TTOC (2026 on). */
  box1d: string[];
  /** 2 Merchant category code. */
  box2: string;
  /** 3 Number of payment transactions. */
  box3: number;
  /** 4 Federal income tax withheld. */
  box4: Cents;
  /** 5a-5l January to December. */
  box5a: Cents;
  box5b: Cents;
  box5c: Cents;
  box5d: Cents;
  box5e: Cents;
  box5f: Cents;
  box5g: Cents;
  box5h: Cents;
  box5i: Cents;
  box5j: Cents;
  box5k: Cents;
  box5l: Cents;
  /** 6-8. */
  states: StateTax[];
  reportAs: ReportAs | '';
  businessId: string;
  /** 2025 only: qualified tips included in box 1a (box 1c from 2026). */
  qualifiedTips: Cents;
}

/** Form 1099-DA (kind '1099da'): one row per form, alone or inside a composite statement. */
export interface Boxes1099DA {
  sales: DigitalSale[];
  statementProceeds: Cents;
  statementCostBasis: Cents;
  /** 14-16. */
  states: StateTax[];
}

export interface Form1099DA extends DocBase, Issuer, Boxes1099DA {}

/** One Form 1099-DA (boxes 1a-12b). */
export interface DigitalSale {
  /** Applicable checkbox on Form 8949 (G-L). */
  form8949Box: Form8949BoxDA | '';
  /** 1a Code for digital asset. */
  assetCode: string;
  /** 1b Name of digital asset. */
  assetName: string;
  /** 1c Number of units, as printed (fractions are common). */
  units: string;
  /** 1d Date acquired: a date, 'various' or 'inherited'. */
  dateAcquired: string;
  /** 1e Date sold or disposed. */
  dateSold: string;
  /** 1f Proceeds. */
  proceeds: Cents;
  /** 1g Cost or other basis. */
  costBasis: Cents;
  /** 1h Accrued market discount. */
  accruedMarketDiscount: Cents;
  /** 1i Wash sale loss disallowed. */
  washSaleLossDisallowed: Cents;
  /** 2 Basis reported to IRS. */
  basisReported: boolean;
  /** 3a Gross or net proceeds. */
  proceedsReported: ProceedsReported | '';
  /** 3b QOF. */
  qof: boolean;
  /** 4 Federal income tax withheld. */
  federalTaxWithheld: Cents;
  /** 5 Loss is not allowed based on amount in 1f. */
  lossNotAllowed: boolean;
  /** 6 Short-term, long-term or ordinary. */
  term: SaleTerm | '';
  /** 7 1f is only cash. */
  cashOnly: boolean;
  /** 8 Broker relied on customer-provided acquisition information. */
  customerInfo: boolean;
  /** 9 Noncovered security. */
  noncovered: boolean;
  /** 11a Aggregate amount for qualifying stablecoins or specified NFTs. */
  aggregate: Aggregate1099DA | '';
  /** 11b Number of transactions. */
  aggregateTransactions: number;
  /** 11c Proceeds of specified NFTs from first sales by a creator or minter. */
  nftFirstSales: Cents;
  /** 12a Number of units transferred in. */
  unitsTransferredIn: string;
  /** 12b Transfer-in date. */
  transferInDate: DateString;
  summary: boolean;
  adjustmentCodes: string;
  adjustment: Cents;
}

/** Boxes of a Form 1099-OID, alone or inside a composite statement. */
export interface Boxes1099OID {
  /** 1 Original issue discount for the year. */
  box1: Cents;
  /** 2 Other periodic interest. */
  box2: Cents;
  /** 3 Early withdrawal penalty. */
  box3: Cents;
  /** 4 Federal income tax withheld. */
  box4: Cents;
  /** 5 Market discount. */
  box5: Cents;
  /** 6 Acquisition premium. */
  box6: Cents;
  /** 7 Description. */
  box7: string;
  /** 8 Original issue discount on U.S. Treasury obligations. */
  box8: Cents;
  /** 9 Investment expenses. */
  box9: Cents;
  /** 10 Bond premium. */
  box10: Cents;
  /** 11 Tax-exempt OID. */
  box11: Cents;
  fatca: boolean;
  /** 12-14. */
  states: StateTax[];
}

/** Form 1099-OID (kind '1099oid'). */
export interface Form1099OID extends DocBase, Issuer, Boxes1099OID {}

/** Form W-2G, Certain Gambling Winnings (kind 'w2g'). It has no account number box. */
export interface FormW2G extends DocBase {
  /** PAYER'S name. */
  issuerName: string;
  /** PAYER'S TIN: an employer identification number only. */
  issuerTin: string;
  corrected: boolean;
  /** 1 Reportable winnings. */
  box1: Cents;
  /** 2 Date won. */
  box2: DateString;
  /** 3 Type of wager. */
  box3: string;
  /** 4 Federal income tax withheld. */
  box4: Cents;
  /** 7 Winnings from identical wagers. */
  box7: Cents;
  /** 13 State. */
  state: string;
  /** 13 Payer's state identification no. */
  stateId: string;
  /** 14 State winnings. */
  box14: Cents;
  /** 15 State income tax withheld. */
  box15: Cents;
  /** 16 Local winnings. */
  box16: Cents;
  /** 17 Local income tax withheld. */
  box17: Cents;
  /** 18 Name of locality. */
  box18: string;
}

/** Form 1098-VLI, Vehicle Loan Interest Statement (kind '1098vli'); for 2025 the lender's own statement. */
export interface Form1098VLI extends DocBase, Issuer {
  /** 1 Vehicle loan interest received by lender. */
  box1: Cents;
  /** 2a Year (2026 on). */
  box2a: number;
  /** 2b Make (2026 on). */
  box2b: string;
  /** 2c Model (2026 on). */
  box2c: string;
  /** 2d VIN. */
  box2d: string;
  /** 3a Loan origination date. */
  box3a: DateString;
  /** 3b Loan acquisition date (2026 on). */
  box3b: DateString;
  /** 4 Outstanding principal (2026 on). */
  box4: Cents;
  /** 5 Refund of overpaid interest (2026 on). */
  box5: Cents;
  /** 6 Original use began with the payer of record (2026 on). */
  box6: boolean;
  /** 7 Final assembly in the United States (2026 on). */
  box7: boolean;
  /** 2025: asked here. */
  originalUse: boolean | null;
  /** 2025: asked here. */
  assembledInUs: boolean | null;
  businessInterest: Cents;
  personalUse: boolean | null;
}

/** A form this version doesn't cover (kind 'notcovered'); it marks the return as not complete. */
export interface FormNotCovered extends DocBase {
  form: NotCoveredForm | '';
  /** For 'other': the form's name as printed. */
  formName: string;
  issuerName: string;
}

/** The body type of each document kind. */
export interface DocumentDataByKind {
  w2: FormW2;
  composite: CompositeStatement;
  '1099int': Form1099INT;
  '1099div': Form1099DIV;
  '1099b': Form1099B;
  '1099da': Form1099DA;
  '1099oid': Form1099OID;
  '1099r': Form1099R;
  ssa1099: FormSSA1099;
  '1098': Form1098;
  '1098vli': Form1098VLI;
  '1098t': Form1098T;
  '1098e': Form1098E;
  '1099sa': Form1099SA;
  '5498sa': Form5498SA;
  '1099g': Form1099G;
  '1099nec': Form1099NEC;
  '1099misc': Form1099MISC;
  '1099k': Form1099K;
  w2g: FormW2G;
  notcovered: FormNotCovered;
}

// ---------------------------------------------------------------------------------------------
// people (household level)

export interface People {
  taxpayer: Person;
  /** null when there is no spouse on file. */
  spouse: Person | null;
  dependents: Dependent[];
}

export interface Person {
  firstName: string;
  middleInitial: string;
  lastName: string;
  suffix: string;
  birthDate: DateString;
  deathDate: DateString;
  /** Which identifying number the person has (the number itself is an Identity, never in the household file). */
  idKind: IDKind | '';
  blind: boolean;
  /** Permanently and totally disabled. */
  disabled: boolean;
}

export interface Dependent extends Person {
  /** Chosen by the client (lowercase letters, digits, dashes); never changes. */
  id: string;
  relationship: Relationship | '';
  citizenship: Citizenship | '';
}

// ---------------------------------------------------------------------------------------------
// Per-year sections

export interface Profile {
  /** Married on December 31 (or the spouse died during the year). */
  married: boolean | null;
  filingStatus: FilingStatus | '';
  livedApartLast6Months: boolean;
  livedApartAllYear: boolean;
  spouseItemizes: boolean;
  /** Married filing separately: the spouse had no income, files no return and can't be claimed by anyone. */
  spouseNoIncome: boolean;
  /** Paid more than half the cost of keeping up the home (head of household, surviving spouse). */
  paidOverHalfHomeCost: boolean | null;
  /** Head of household or surviving spouse: the qualifying person's id. */
  qualifyingPerson: PersonId;
  treatSpouseAsResident: boolean;
  dualStatusAlien: boolean;
  address: Address;
  phone: string;
  email: string;
  you: FilerYear;
  spouse: FilerYear;
  dependents: DependentYear[];
  digitalAssets: boolean | null;
  mainHomeInUs: boolean | null;
  /** Schedule B line 7a. */
  foreignAccounts: boolean | null;
  /** Schedule B line 7a, FinCEN Form 114. */
  fbarRequired: boolean | null;
  /** Schedule B line 7b. */
  foreignCountries: string;
  /** Schedule B line 8. */
  foreignTrust: boolean | null;
  deduction: DeductionChoice | '';
  /** Form 1040 line 27c. */
  declineEic: boolean;
  /** 2025 Form 1040 line 28 box (the 2026 form has none). */
  declineActc: boolean;
  /** Don't claim the foreign tax on Forms 1099 as a credit. */
  noForeignTaxCredit: boolean;
  refund: RefundChoice;
  designee: Designee;
  lifeEvents: LifeEvent[];
  notCovered: NotCoveredItem[];
}

export interface FilerYear {
  occupation: string;
  student: boolean;
  /** 2026 on: U.S. citizen, U.S. national, or alien allowed to work in the U.S. */
  usStatus: boolean | null;
  presidentialFund: boolean;
  /** Someone else can claim this person as a dependent. */
  canBeClaimed: boolean;
}

export interface DependentYear {
  person: PersonId;
  /** Used when comparing which spouse claims this dependent on separate returns. */
  claimedBySpouse?: boolean;
  notClaimed: boolean;
  /** 0 to 12. */
  monthsLivedWithYou: number;
  livedInUs: boolean;
  student: boolean;
  providedOwnSupport: boolean;
  youProvidedSupport: boolean | null;
  grossIncome: Cents;
  filedJointReturn: boolean;
  custody: Custody | '';
}

/** The bank numbers for a direct deposit are an Identity, asked at print time. */
export interface RefundChoice {
  method: RefundMethod | '';
  applyToNextYear: Cents;
}

export interface Designee {
  allow: boolean | null;
  name: string;
  phone: string;
  /** Five digits. */
  pin: string;
}

export interface Income {
  /** Form 1040 lines 1b-1i. */
  earned: EarnedItem[];
  alimonyReceived: Cents;
  /** Date of the original divorce or separation agreement. */
  alimonyDate: DateString;
  /** Schedule 1 lines 8b-8z. */
  other: IncomeItem[];
  /** Sales not reported on a Form 1099-B. */
  sales: OtherSale[];
}

export interface EarnedItem {
  person: PersonId;
  type: EarnedType | '';
  description: string;
  amount: Cents;
}

export interface IncomeItem {
  type: OtherIncomeType | '';
  description: string;
  amount: Cents;
}

export interface OtherSale {
  description: string;
  dateAcquired: string;
  dateSold: string;
  proceeds: Cents;
  costBasis: Cents;
  term: SaleTerm | '';
  collectibles: boolean;
  digitalAsset: boolean;
  adjustmentCodes: string;
  adjustment: Cents;
}

export interface Adjustments {
  educator: PersonAmount[];
  reservist: Cents;
  armedForcesMoving: Cents;
  selfEmployedRetirement: SERetirement[];
  alimonyPaid: AlimonyPayment[];
  /** Interest not on a Form 1098-E. */
  studentLoanInterest: Cents;
  other: AdjustmentItem[];
  carLoans: CarLoan[];
}

export interface SERetirement {
  person: PersonId;
  plan: SEPlan | '';
  date: DateString;
  amount: Cents;
  /** For example "From plan Max savings, added Feb 20, 2027". */
  note: string;
}

/** Alimony paid; the recipient's Social Security number is an Identity (Identity.alimony, by id). */
export interface AlimonyPayment {
  id: string;
  /** The recipient's name, so the print dialog can ask for their number. */
  recipient: string;
  amount: Cents;
  agreementDate: DateString;
}

export interface AdjustmentItem {
  type: AdjustmentType | '';
  description: string;
  amount: Cents;
}

export interface CarLoan {
  id: string;
  vin: string;
  lender: string;
  loanDate: DateString;
  interest: Cents;
  /** Part deducted on Schedule C instead. */
  businessInterest: Cents;
  originalUse: boolean | null;
  assembledInUs: boolean | null;
  personalUse: boolean | null;
}

export interface Itemized {
  medicalExpenses: Cents;
  medicalInsurance: Cents;
  /** Paid during the year, not withheld. */
  stateIncomeTax: Cents;
  salesTaxElect: boolean;
  salesTax: Cents;
  /** Not on a Form 1098. */
  realEstateTax: Cents;
  personalPropertyTax: Cents;
  otherTaxes: Cents;
  otherTaxesType: string;
  /** Not on a Form 1098. */
  mortgageInterest: Cents;
  mortgagePayee: MortgagePayee;
  points: Cents;
  mortgageInsurance: Cents;
  investmentInterest: Cents;
  other: ItemizedItem[];
  /** The share the taxpayer paid, in percent; 0 means half each (separate-return comparisons only). */
  taxpayerShare: number;
}

/** Who mortgage interest not on a Form 1098 was paid to (Schedule A line 8b). */
export interface MortgagePayee {
  name: string;
  /** A company's EIN; a person's Social Security number is an Identity (Identity.mortgagePayeeSsn). */
  ein: string;
  address: string;
}

export interface ItemizedItem {
  type: ItemizedType | '';
  description: string;
  amount: Cents;
}

export interface Charity {
  gifts: Gift[];
}

export interface Gift {
  id: string;
  organization: string;
  organizationAddress: string;
  /** '' counts as 'public'. */
  charityType: CharityType | '';
  /** In the tax year. */
  date: DateString;
  kind: GiftKind | '';
  /** Cash given, or the fair market value of goods or stock. */
  amount: Cents;
  donorAdvisedFund: boolean;
  description: string;
  vehicle: boolean;
  vin: string;
  dateAcquired: DateString;
  howAcquired: AcquiredHow | '';
  costBasis: Cents;
  valueMethod: string;
  /** Who gave it; matters only for separate returns. */
  paidBy: PaidBy | '';
}

export interface Business {
  businesses: BusinessEntry[];
}

export interface BusinessEntry {
  id: string;
  /** 'taxpayer' or 'spouse'. */
  owner: PersonId;
  name: string;
  /** Principal business or profession. */
  description: string;
  /** Principal business code (6 digits). */
  code: string;
  ein: string;
  address: Address;
  accountingMethod: AccountingMethod | '';
  accountingMethodOther: string;
  materiallyParticipated: boolean | null;
  startedThisYear: boolean;
  payments1099Required: boolean | null;
  filed1099s: boolean | null;
  statutoryEmployee: boolean;
  atRisk: AtRisk | '';
  /** Receipts not on a Form 1099 (1099 income is linked by businessId). */
  grossReceipts: Cents;
  returns: Cents;
  otherIncome: Cents;
  inventory: Inventory | null;
  expenses: BusinessExpenses;
  otherExpenses: ExpenseItem[];
  vehicles: Vehicle[];
  homeOffice: HomeOffice | null;
  /** Premiums for a plan set up under this business. */
  healthInsurance: Cents;
  /** Form 8995-A: a specified service trade or business. */
  specifiedService: boolean | null;
  /** Form 8995-A: unadjusted basis of qualified property (UBIA). */
  propertyBasis: Cents;
  /** The SerieX Books company the profit was brought in from. */
  sourceRef: string;
}

export interface Inventory {
  method: InventoryMethod | '';
  valuationChanged: boolean | null;
  beginning: Cents;
  purchases: Cents;
  labor: Cents;
  materials: Cents;
  otherCosts: Cents;
  ending: Cents;
}

export interface BusinessExpenses {
  advertising: Cents;
  commissions: Cents;
  contractLabor: Cents;
  depletion: Cents;
  depreciation: Cents;
  employeeBenefits: Cents;
  insurance: Cents;
  mortgageInterest: Cents;
  vehicleLoanInterest: Cents;
  otherInterest: Cents;
  legal: Cents;
  office: Cents;
  pensionPlans: Cents;
  rentVehicles: Cents;
  rentProperty: Cents;
  repairs: Cents;
  supplies: Cents;
  taxesLicenses: Cents;
  travel: Cents;
  /** What was paid; the calculator applies the limit. */
  meals: Cents;
  utilities: Cents;
  wages: Cents;
  energyBuildings: Cents;
}

export interface ExpenseItem {
  description: string;
  amount: Cents;
}

export interface Vehicle {
  description: string;
  placedInService: DateString;
  businessMiles: number;
  commutingMiles: number;
  otherMiles: number;
  method: VehicleMethod | '';
  actualExpenses: Cents;
  parkingTolls: Cents;
  availableOffDuty: boolean | null;
  anotherVehicle: boolean | null;
  evidence: boolean | null;
  evidenceWritten: boolean | null;
}

export interface HomeOffice {
  homeSquareFeet: number;
  businessSquareFeet: number;
}

export interface Estimates {
  payments: EstimatedPayment[];
  /** Last year's overpayment applied to this year. */
  appliedFromPriorYear: Cents;
  /** Joint payments with a former spouse; their number is an Identity (Identity.formerSpouseSsn). */
  jointWithFormerSpouse: boolean;
}

export interface EstimatedPayment {
  date: DateString;
  amount: Cents;
  status: PaymentStatus | '';
  paidBy: PaidBy | '';
}

export interface HSA {
  people: HSAPerson[];
}

export interface HSAPerson {
  person: PersonId;
  /** 12 months, January first, or empty. */
  coverage: Coverage[];
  /** When Medicare began; no HSA money can go in after it. */
  medicareStart: DateString;
  /** Money put in directly (not through payroll) for the year. */
  contributions: Contribution[];
  /** Moved from an IRA (Form 8889 line 10). */
  fundingDistribution: Cents;
}

/** Money put into an account for the tax year (by the April deadline of the next year counts). */
export interface Contribution {
  date: DateString;
  amount: Cents;
  note: string;
}

export interface IRA {
  people: IRAPerson[];
}

export interface IRAPerson {
  /** Confirms an entered zero year-end balance, rather than an unanswered balance question. */
  yearEndValueKnown?: boolean;
  person: PersonId;
  /** For the tax year; the dates show which were made after December 31. */
  contributions: IRAContribution[];
  /** Value of all traditional, SEP and SIMPLE IRAs on December 31. */
  yearEndValue: Cents;
  able: Cents;
}

export interface IRAContribution {
  kind: IRAKind | '';
  date: DateString;
  amount: Cents;
  note: string;
}

export interface Education {
  students: Student[];
}

export interface Student {
  person: PersonId;
  institutions: Institution[];
  aotcClaimedFourYears: boolean | null;
  halfTime: boolean | null;
  completedFirstFourYears: boolean | null;
  felonyDrugConviction: boolean | null;
  tuitionAndFees: Cents;
  courseMaterials: Cents;
  /** Scholarships and other tax-free help not on a 1098-T. */
  taxFreeAid: Cents;
  credit: CreditChoice | '';
}

export interface Institution {
  name: string;
  address: string;
  ein: string;
  received1098T: boolean | null;
  received1098TBox7PriorYear: boolean | null;
}

export interface Childcare {
  providers: Provider[];
  persons: CarePerson[];
  priorYearExpensesPaid: Cents;
  gracePeriodCarryover: Cents;
  forfeited: Cents;
  mfsException: boolean;
}

export interface Provider {
  id: string;
  name: string;
  address: string;
  /** A care center's EIN; a provider who is a person has an Identity number (Identity.careProviders, by id). */
  ein: string;
  /** A tax-exempt organization: "Tax-exempt" is printed instead of a number. */
  taxExempt: boolean;
  householdEmployee: boolean | null;
  amountPaid: Cents;
}

/** A person cared for (Form 2441 line 2) with the qualified expenses paid for them. */
export interface CarePerson {
  /** A dependent or the spouse, never the taxpayer. */
  person: PersonId;
  /** Over age 12 and not able to care for themselves (column (c)). */
  disabledOver12: boolean;
  amount: Cents;
}

export interface Prior {
  agi: Cents;
  totalTax: Cents;
  fullYearReturn: boolean | null;
  itemized: boolean | null;
  itemizedTotal: Cents;
  standardDeduction: Cents;
  stateIncomeTaxDeducted: Cents;
  saltBeforeLimit: Cents;
  saltAfterLimit: Cents;
  salesTaxElected: boolean;
  /** A loss: zero or negative. */
  shortTermLossCarryover: Cents;
  /** A loss: zero or negative. */
  longTermLossCarryover: Cents;
  /** A loss: zero or negative. */
  netOperatingLossCarryover: Cents;
  charityCarryovers: CharityCarryover[];
  iraBasis: IRABasis[];
  cleanEnergyCarryforward: Cents;
}

export interface CharityCarryover {
  fromYear: number;
  kind: CarryoverKind | '';
  /** With kind, it sets the carryover's limit. */
  charityType: CharityType | '';
  amount: Cents;
}

export interface IRABasis {
  person: PersonId;
  /** Form 8606 line 14 of last year. */
  traditional: Cents;
  rothContributions: Cents;
  rothConversions: Cents;
}

export interface Print {
  /** Remember the identity numbers on this computer (kept encrypted outside the household file). */
  rememberIdentity: boolean;
  copy: CopyChoice | '';
  vouchers: Vouchers;
  extension: Extension;
  history: PrintRecord[];
  filed: Filed | null;
  /** Each time a filed year was reopened. */
  reopened: Reopening[];
}

/**
 * Next year's estimated tax vouchers (Form 1040-ES) printed with the return. The refund applied to next
 * year is profile.refund.applyToNextYear; this year's payments still ahead are planned estimates rows.
 */
export interface Vouchers {
  choice: VoucherChoice | '';
  /** The amounts you choose, for 'chosen': due April 15, June 15 and September 15 of next year... */
  amount1: Cents;
  amount2: Cents;
  amount3: Cents;
  /** ...and January 15 of the year after. */
  amount4: Cents;
}

export interface Reopening {
  /** RFC 3339 time. */
  at: string;
  reason: string;
}

export interface Extension {
  include: boolean;
  paying: Cents;
  outOfCountry: boolean;
}

export interface PrintRecord {
  /** RFC 3339 time. */
  at: string;
  copy: CopyKind | '';
  scenarioId: string;
  fileName: string;
  pages: number;
  totalTax: Cents;
  refund: Cents;
  owed: Cents;
}

export interface Filed {
  date: DateString;
  method: FiledMethod | '';
  note: string;
  /** The return as filed: form and line key ('f1040.34') to whole dollars kept in cents (losses negative). */
  lines: Record<string, Cents>;
}

export interface Review {
  /** Topic id to its state. */
  topics: Record<string, TopicStatus>;
  /** Finding id to its mark. */
  findings: Record<string, FindingMark>;
  preparerMode?: boolean;
  overrides?: Record<string, ReturnOverride>;
  notes?: Record<string, PreparerNote>;
  signOff?: PreparerSignOff | null;
}

export interface ReturnOverride {
  dollars: number;
  reason: string;
  at: string;
}
export interface PreparerNote {
  text: string;
  at: string;
}
export interface PreparerSignOff {
  name: string;
  note: string;
  at: string;
}

export interface FindingMark {
  status: FindingStatus | '';
  note: string;
  /** RFC 3339 time. */
  at: string;
}

/** Facts used only by plans, the year's chosen plan and the to-do steps marked done. */
export interface Planning {
  /** Id of the chosen plan ★ of the year. */
  chosenPlan: string;
  /** Least take-home pay per paycheck a plan keeps; 0 means $1,000. */
  takeHomeFloor: Cents;
  investments: Holding[];
  retirementBalances: AccountBalance[];
  priorSocialSecurityWages: PriorWages[];
  /** Gifts to charity planned anyway each year. */
  plannedGifts: Cents;
  unpaidBills: Bill[];
  /** To-do step id to the date it was marked done. */
  stepsDone: Record<string, DateString>;
}

/** An investment a plan could sell or give: gain or loss = value - cost. */
export interface Holding {
  id: string;
  account: string;
  description: string;
  term: SaleTerm | '';
  value: Cents;
  costBasis: Cents;
}

/** A retirement account's value on December 31 of last year. */
export interface AccountBalance {
  person: PersonId;
  kind: BalanceKind | '';
  balance: Cents;
}

/** Last year's Social Security wages (W-2 box 3) from one employer. */
export interface PriorWages {
  person: PersonId;
  employer: string;
  employerEin: string;
  amount: Cents;
}

/** A deductible bill already issued but not paid. */
export interface Bill {
  kind: BillKind | '';
  description: string;
  amount: Cents;
  dueDate: DateString;
}

/** The body type of each section. */
export interface SectionDataByName {
  people: People;
  profile: Profile;
  income: Income;
  adjustments: Adjustments;
  itemized: Itemized;
  charity: Charity;
  business: Business;
  estimates: Estimates;
  hsa: HSA;
  ira: IRA;
  education: Education;
  childcare: Childcare;
  prior: Prior;
  print: Print;
  review: Review;
  planning: Planning;
}

// ---------------------------------------------------------------------------------------------
// Identity numbers: never in the household file

/**
 * The identity numbers that go only on the printed forms: each person's Social Security number (or
 * ITIN or ATIN), the Identity Protection PINs, the refund bank numbers and the Social Security numbers
 * of people outside the household that some forms print. They are in no section or document and never
 * go into the household file or its backups; the "Save final copy" dialog sends them for one print,
 * and "Remember these on this computer" keeps them encrypted outside the file.
 */
export interface Identity {
  people: PersonIdentity[];
  /** Form 1040 line 26: joint estimated payments with a former spouse (estimates.jointWithFormerSpouse). */
  formerSpouseSsn: string;
  /** Schedule 1 line 19b: each alimony recipient, by the payment's id in 'adjustments'. */
  alimony: PayeeSSN[];
  /** Schedule A line 8b: the person mortgage interest not on a Form 1098 was paid to. */
  mortgagePayeeSsn: string;
  /** Form 2441 line 1: each care provider who is a person, by the provider's id in 'childcare'. */
  careProviders: PayeeSSN[];
  refund: BankAccount;
}

export interface PersonIdentity {
  person: PersonId;
  /** 9 digits, dashes allowed; blank to write it by hand. Two people can't share a number. */
  ssn: string;
  /** Six digits; taxpayer and spouse only. */
  ipPin: string;
}

/** The Social Security number of a person outside the household, for one row of a section. */
export interface PayeeSSN {
  /** The row's id in its section. */
  id: string;
  ssn: string;
}

export interface BankAccount {
  routingNumber: string;
  accountNumber: string;
  accountType: BankAccountType | '';
}

// ---------------------------------------------------------------------------------------------
// Plans (scenarios)

export interface Scenario {
  /** In stack order. */
  strategies: Strategy[];
  notes: string;
}

export interface Strategy {
  /** Chosen by the client, unique in the plan. */
  id: string;
  /** The strategy type id (the strategy catalog comes later). */
  type: string;
  enabled: boolean;
  /** The strategy's own settings: a JSON object, or null. */
  params: Record<string, unknown> | null;
}

// ---------------------------------------------------------------------------------------------
// Catalog (model.Catalog): every document kind and section, described for the screens

export type FieldType =
  | 'money'
  | 'loss'
  | 'text'
  | 'note'
  | 'check'
  | 'yesno'
  | 'date'
  | 'saleDate'
  | 'year'
  | 'count'
  | 'months'
  | 'percent'
  | 'code'
  | 'codes'
  | 'choice'
  | 'choices'
  | 'state'
  | 'zip'
  | 'ein'
  | 'ssn'
  | 'routing'
  | 'account'
  | 'pin5'
  | 'ippin'
  | 'phone'
  | 'email'
  | 'vin'
  | 'naics'
  | 'mcc'
  | 'ttoc'
  | 'person'
  | 'id'
  | 'ref'
  | 'coverage'
  | 'time'
  | 'rows'
  | 'object'
  | 'map'
  | 'raw';

/** The whole catalog, every year (from/until say which years have a field or code). */
export interface CatalogData {
  years: number[];
  kinds: KindInfo[];
  sections: SectionInfo[];
  /** The fields of a plan body. */
  scenario: CatalogField[];
  /** The fields of an Identity. */
  identity: CatalogField[];
  lists: Record<string, CatalogChoice[]>;
}

/** The catalog of one tax year: only that year's boxes and codes, years filled into the labels. */
export interface YearCatalog {
  year: number;
  kinds: KindInfo[];
  sections: SectionInfo[];
  scenario: CatalogField[];
  identity: CatalogField[];
  lists: Record<string, CatalogChoice[]>;
}

export interface KindInfo {
  kind: DocumentKind;
  /** The form's name, as printed: "Form W-2". */
  form: string;
  /** The official title: "Wage and Tax Statement". */
  title: string;
  /** Plain words: "Wages from an employer". */
  plain: string;
  /** Who sends it. */
  issuer: string;
  group: 'work' | 'investments' | 'retirement' | 'home' | 'school' | 'health' | 'government' | 'selfEmployed' | 'other';
  /** Allowed owners: 'taxpayer', 'spouse', 'joint', 'dependent'. */
  owners: string[];
  neededToFile: boolean;
  arrives: string;
  help: string;
  fields: CatalogField[];
}

export interface SectionInfo {
  name: HouseholdSectionName | YearSectionName;
  title: string;
  level: 'household' | 'year';
  help: string;
  fields: CatalogField[];
}

/** One box of a document or one entry of a section (Go type model.Field). */
export interface CatalogField {
  /** JSON key in the body (inside a row for row fields; '*' for any key of a map). */
  key: string;
  /** The printed box number or letter; absent for unnumbered boxes and SerieX questions. */
  box?: string;
  /** As printed on the paper form, or the plain question. May hold {year}, {prior}, {next}. */
  label: string;
  type: FieldType;
  /** One line in plain words. */
  help: string;
  /** First tax year that has it. */
  from?: number;
  /** Last tax year that has it. */
  until?: number;
  /** For code and choice fields: the list in `lists`. */
  list?: string;
  /** Rows: most rows; text: most characters; count: largest number. */
  max?: number;
  /** The amount may be negative. */
  signed?: boolean;
  /** A box printed on the paper form (false: a SerieX question). */
  paper: boolean;
  /** Shown under "More boxes" until it has a value. */
  more?: boolean;
  /** For rows, groups and maps. */
  fields?: CatalogField[];
}

/** One entry of a list (Go type model.Choice). */
export interface CatalogChoice {
  value: string;
  /** For codes, the words printed on the form. */
  label: string;
  /** Plain words. */
  help?: string;
  from?: number;
  until?: number;
}

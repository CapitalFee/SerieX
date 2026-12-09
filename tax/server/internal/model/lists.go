package model

// Lists of codes and choices used by the catalog. Codes printed on IRS forms
// keep the IRS words; the sources are the recipient instructions on the
// forms themselves (2025 and 2026 Form W-2, 2025 and 2026 Form 1099-R,
// Form 1099-SA Rev. April 2025) and the 2025 and 2026 (draft) Instructions
// for Form 5329.

// List names.
const (
	ListStates            = "states"
	ListDocStatus         = "docStatus"
	ListEstimateMethods   = "estimateMethods"
	ListPayFrequencies    = "payFrequencies"
	ListW2Box12           = "w2Box12"
	List1099RBox7         = "1099rBox7"
	List1099SABox3        = "1099saBox3"
	List5329Exceptions    = "form5329Exceptions"
	ListSaleTerms         = "saleTerms"
	ListForm8949Boxes     = "form8949Boxes"
	ListProceedsReported  = "proceedsReported"
	ListReportAsWork      = "reportAsWork"
	ListReportAs1099K     = "reportAs1099K"
	ListAccountTypesHSA   = "hsaAccountTypes"
	ListFilerTypes1099K   = "filerTypes1099K"
	ListTransactions1099K = "transactionTypes1099K"
	ListHomeTypes         = "homeTypes"
	ListAfterTaxMoney     = "afterTaxMoney"
	ListIDKinds           = "idKinds"
	ListRelationships     = "relationships"
	ListCitizenship       = "citizenship"
	ListFilingStatuses    = "filingStatuses"
	ListDeductionChoices  = "deductionChoices"
	ListRefundMethods     = "refundMethods"
	ListBankAccountTypes  = "bankAccountTypes"
	ListCustody           = "custody"
	ListLifeEvents        = "lifeEvents"
	ListNotCovered        = "notCovered"
	ListEarnedTypes       = "earnedTypes"
	ListOtherIncomeTypes  = "otherIncomeTypes"
	ListAdjustmentTypes   = "adjustmentTypes"
	ListItemizedTypes     = "itemizedTypes"
	ListSEPlans           = "sePlans"
	ListAccountingMethods = "accountingMethods"
	ListInventoryMethods  = "inventoryMethods"
	ListAtRisk            = "atRisk"
	ListVehicleMethods    = "vehicleMethods"
	ListGiftKinds         = "giftKinds"
	ListAcquiredHow       = "acquiredHow"
	ListCoverage          = "coverage"
	ListCreditChoices     = "creditChoices"
	ListPaymentStatus     = "paymentStatus"
	ListPaidBy            = "paidBy"
	ListCarryoverKinds    = "charityCarryoverKinds"
	ListCopyKinds         = "copyKinds"
	ListCopyChoices       = "copyChoices"
	ListFiledMethods      = "filedMethods"
	ListTopicStatus       = "topicStatus"
	ListFindingStatus     = "findingStatus"
	ListDocOrigins        = "docOrigins"
	ListForm8949BoxesDA   = "form8949BoxesDA"
	ListAggregate1099DA   = "aggregate1099DA"
	ListNotCoveredForms   = "notCoveredForms"
	ListIRAKinds          = "iraKinds"
	ListBalanceKinds      = "balanceKinds"
	ListBillKinds         = "billKinds"
	ListVoucherChoices    = "voucherChoices"
	ListCharityTypes      = "charityTypes"
)

func choiceLists() map[string][]Choice {
	return map[string][]Choice{
		ListStates: states(),
		ListDocStatus: {
			{Value: StatusPaper, Label: "The paper form", Help: "Typed from the form you received."},
			{Value: StatusEstimate, Label: "An estimate", Help: "Your best guess until the form arrives, for example from a pay stub."},
			{Value: StatusExpected, Label: "Expected, not here yet", Help: "A form you expect. It has no amounts until you type them."},
			{Value: StatusNotComing, Label: "Not coming this year", Help: "Kept for next year's checklist; it counts nothing."},
		},
		ListEstimateMethods: {
			{Value: "payStub", Label: "From a pay stub", Help: "Year-to-date amounts projected to December 31."},
			{Value: "lastYear", Label: "From last year's form", Help: "Last year's amounts, changed by a percentage if you like."},
			{Value: "rough", Label: "From rough numbers", Help: "One of the rough numbers typed to plan before any paper came."},
			{Value: "statement", Label: "From a year-to-date statement", Help: "A bank or broker statement for the year so far, projected to December 31."},
			{Value: "typed", Label: "Typed by you", Help: "Amounts you worked out yourself."},
		},
		ListPayFrequencies: {
			{Value: FreqWeekly, Label: "Every week"},
			{Value: FreqBiweekly, Label: "Every 2 weeks"},
			{Value: FreqSemimonthly, Label: "Twice a month", Help: "On the 15th and the last day of the month."},
			{Value: FreqMonthly, Label: "Every month"},
		},
		ListW2Box12: {
			{Value: "A", Label: "Uncollected social security or RRTA tax on tips", Help: "Social Security tax on tips your employer could not take out. You pay it with your return."},
			{Value: "B", Label: "Uncollected Medicare tax on tips", Help: "Medicare tax on tips your employer could not take out. You pay it with your return."},
			{Value: "C", Label: "Taxable cost of group-term life insurance over $50,000", Help: "Already included in boxes 1, 3 and 5."},
			{Value: "D", Label: "Elective deferrals to a section 401(k) cash or deferred arrangement", Help: "401(k) money put in before tax. It is already left out of box 1."},
			{Value: "E", Label: "Elective deferrals under a section 403(b) salary reduction agreement", Help: "403(b) money put in before tax. It is already left out of box 1."},
			{Value: "F", Label: "Elective deferrals under a section 408(k)(6) salary reduction SEP", Help: "Money put into a salary reduction SEP."},
			{Value: "G", Label: "Elective deferrals and employer contributions (including nonelective deferrals) to a section 457(b) deferred compensation plan", Help: "457(b) plan money. Before-tax amounts are left out of box 1."},
			{Value: "H", Label: "Elective deferrals to a section 501(c)(18)(D) tax-exempt organization plan", Help: "Included in box 1; you may deduct it as an adjustment."},
			{Value: "J", Label: "Nontaxable sick pay", Help: "For your information only; not in boxes 1, 3 or 5."},
			{Value: "K", Label: "20% excise tax on excess golden parachute payments", Help: "An extra tax you report on your return."},
			{Value: "L", Label: "Substantiated employee business expense reimbursements (nontaxable)", Help: "Not taxed."},
			{Value: "M", Label: "Uncollected social security or RRTA tax on taxable cost of group-term life insurance over $50,000 (former employees only)", Help: "You pay it with your return."},
			{Value: "N", Label: "Uncollected Medicare tax on taxable cost of group-term life insurance over $50,000 (former employees only)", Help: "You pay it with your return."},
			{Value: "P", Label: "Excludable moving expense reimbursements paid directly to a member of the U.S. Armed Forces", Help: "Not taxed.", Until: 2025},
			{Value: "P", Label: "Excludable moving expense reimbursements paid directly to a member of the U.S. Armed Forces or intelligence community", Help: "Not taxed.", From: 2026},
			{Value: "Q", Label: "Nontaxable combat pay", Help: "Not in box 1. You may choose to count it for the earned income credit."},
			{Value: "R", Label: "Employer contributions to your Archer MSA", Help: "Reported on Form 8853."},
			{Value: "S", Label: "Employee salary reduction contributions under a section 408(p) SIMPLE plan", Help: "SIMPLE IRA money put in before tax."},
			{Value: "T", Label: "Adoption benefits (not included in box 1)", Help: "Form 8839 works out the taxable part."},
			{Value: "V", Label: "Income from exercise of nonstatutory stock option(s)", Help: "Already included in boxes 1, 3 and 5."},
			{Value: "W", Label: "Employer contributions (including amounts the employee elected to contribute using a section 125 (cafeteria) plan) to your health savings account", Help: "HSA money through your employer, including what you chose to put in from your pay."},
			{Value: "Y", Label: "Deferrals under a section 409A nonqualified deferred compensation plan", Help: "For your information."},
			{Value: "Z", Label: "Income under a nonqualified deferred compensation plan that fails to satisfy section 409A", Help: "Included in box 1 and subject to an extra 20% tax."},
			{Value: "AA", Label: "Designated Roth contributions under a section 401(k) plan", Help: "Roth 401(k) money: taxed now, so it is included in box 1."},
			{Value: "BB", Label: "Designated Roth contributions under a section 403(b) plan", Help: "Roth 403(b) money: taxed now, so it is included in box 1."},
			{Value: "DD", Label: "Cost of employer-sponsored health coverage", Help: "For your information only; not taxed."},
			{Value: "EE", Label: "Designated Roth contributions under a governmental section 457(b) plan", Help: "Roth 457(b) money: taxed now, so it is included in box 1."},
			{Value: "FF", Label: "Permitted benefits under a qualified small employer health reimbursement arrangement", Help: "Health reimbursement from a small employer."},
			{Value: "GG", Label: "Income from qualified equity grants under section 83(i)", Help: "Stock income you chose to defer."},
			{Value: "HH", Label: "Aggregate deferrals under section 83(i) elections as of the close of the calendar year", Help: "For your information."},
			{Value: "II", Label: "Medicaid waiver payments excluded from gross income under Notice 2014-7", Help: "Not taxed."},
			{Value: "TA", Label: "Employer contributions under a section 128 Trump account contribution program", Help: "Money your employer put into a Trump account.", From: 2026},
			{Value: "TP", Label: "Total amount of cash tips reported to the employer", Help: "Used for the deduction for qualified tips.", From: 2026},
			{Value: "TT", Label: "Total amount of qualified overtime compensation", Help: "Used for the deduction for qualified overtime pay.", From: 2026},
		},
		List1099RBox7: {
			{Value: "1", Label: "Early distribution, no known exception (in most cases, under age 59½)", Help: "An extra 10% tax may apply unless an exception fits."},
			{Value: "2", Label: "Early distribution, exception applies (under age 59½)"},
			{Value: "3", Label: "Disability"},
			{Value: "4", Label: "Death", Help: "Paid to a beneficiary."},
			{Value: "5", Label: "Prohibited transaction"},
			{Value: "6", Label: "Section 1035 exchange (a tax-free exchange of life insurance, annuity, qualified long-term care insurance, or endowment contracts)"},
			{Value: "7", Label: "Normal distribution", Help: "A regular payout, usually at 59½ or older."},
			{Value: "8", Label: "Excess contributions plus earnings/excess deferrals (and/or earnings) taxable in {year}"},
			{Value: "9", Label: "Cost of current life insurance protection"},
			{Value: "A", Label: "May be eligible for 10-year tax option (see Form 4972)"},
			{Value: "B", Label: "Designated Roth account distribution"},
			{Value: "C", Label: "Reportable death benefits under section 6050Y"},
			{Value: "D", Label: "Annuity payments from nonqualified annuities that may be subject to tax under section 1411"},
			{Value: "E", Label: "Distributions under Employee Plans Compliance Resolution System (EPCRS)"},
			{Value: "F", Label: "Charitable gift annuity"},
			{Value: "G", Label: "Direct rollover of a distribution to a qualified plan, a section 403(b) plan, a governmental section 457(b) plan, or an IRA", Help: "Moved straight to another plan or IRA: usually not taxed."},
			{Value: "H", Label: "Direct rollover of a designated Roth account distribution to a Roth IRA or Roth SIMPLE IRA", Help: "Moved straight to a Roth IRA: not taxed."},
			{Value: "J", Label: "Early distribution from a Roth IRA or Roth SIMPLE IRA, no known exception (in most cases, under age 59½)"},
			{Value: "K", Label: "Distribution of traditional IRA assets not having a readily available FMV"},
			{Value: "L", Label: "Loans treated as distributions"},
			{Value: "M", Label: "Qualified plan loan offset"},
			{Value: "N", Label: "Recharacterized IRA contribution made for {year} and recharacterized in {year}"},
			{Value: "P", Label: "Excess contributions plus earnings/excess deferrals (and/or earnings) taxable in {prior} or a previous year"},
			{Value: "Q", Label: "Qualified distribution from a Roth IRA or Roth SIMPLE IRA", Help: "Not taxed."},
			{Value: "R", Label: "Recharacterized IRA contribution made for {prior} or a previous year and recharacterized in {year}"},
			{Value: "S", Label: "Early distribution from a SIMPLE IRA in first 2 years, no known exception (under age 59½)"},
			{Value: "T", Label: "Roth IRA or Roth SIMPLE IRA distribution, exception applies"},
			{Value: "U", Label: "Dividend distribution from ESOP under section 404(k)"},
			{Value: "W", Label: "Charges or payments for purchasing qualified long-term care insurance contracts under combined arrangements"},
			{Value: "Y", Label: "Qualified charitable distribution (QCD) claimed by taxpayer under section 408(d)(8)", Help: "Given straight from an IRA to charity: not taxed."},
		},
		List1099SABox3: {
			{Value: "1", Label: "Normal distribution"},
			{Value: "2", Label: "Excess contributions"},
			{Value: "3", Label: "Disability"},
			{Value: "4", Label: "Death distribution other than code 6"},
			{Value: "5", Label: "Prohibited transaction"},
			{Value: "6", Label: "Death distribution after year of death to a nonspouse beneficiary"},
		},
		List5329Exceptions: {
			{Value: "01", Label: "Plan payout after leaving the employer in or after the year you turned 55 (not IRAs)"},
			{Value: "02", Label: "Series of substantially equal periodic payments"},
			{Value: "03", Label: "Total and permanent disability"},
			{Value: "04", Label: "Death"},
			{Value: "05", Label: "Unreimbursed medical expenses over 7.5% of adjusted gross income"},
			{Value: "06", Label: "Payout to an alternate payee under a qualified domestic relations order (not IRAs)"},
			{Value: "07", Label: "IRA payout to certain unemployed people for health insurance"},
			{Value: "08", Label: "IRA payout for qualified higher education expenses"},
			{Value: "09", Label: "IRA payout to buy a first home, up to $10,000"},
			{Value: "10", Label: "Payout because of an IRS levy"},
			{Value: "11", Label: "Qualified payout to a reservist on active duty"},
			{Value: "12", Label: "Payout wrongly marked as early (you were 59½ or older)"},
			{Value: "13", Label: "Section 457 plan payout not from a rollover"},
			{Value: "14", Label: "Payout under a written election made by March 1, 1986"},
			{Value: "15", Label: "Dividends on employer stock (section 404(k))"},
			{Value: "16", Label: "Annuity payout from investment before August 14, 1982"},
			{Value: "17", Label: "Phased retirement annuity payments to federal employees"},
			{Value: "18", Label: "Permissible withdrawal from an automatic enrollment plan"},
			{Value: "19", Label: "Qualified birth or adoption payout, up to $5,000"},
			{Value: "20", Label: "Payout because of terminal illness"},
			{Value: "21", Label: "Corrective payout of income on excess contributions"},
			{Value: "22", Label: "Qualified payout to a victim of domestic abuse"},
			{Value: "23", Label: "Emergency personal expense payout"},
			{Value: "24", Label: "Qualified long-term care payout", From: 2026},
			{Value: "99", Label: "More than one exception applies"},
		},
		ListSaleTerms: {
			{Value: "short", Label: "Short-term gain or loss", Help: "Held one year or less."},
			{Value: "long", Label: "Long-term gain or loss", Help: "Held more than one year."},
			{Value: "ordinary", Label: "Ordinary", Help: "Taxed like ordinary income; special rules may apply."},
		},
		ListForm8949Boxes: {
			{Value: "A", Label: "A", Help: "Short-term, basis reported to the IRS."},
			{Value: "B", Label: "B", Help: "Short-term, basis not reported to the IRS."},
			{Value: "C", Label: "C", Help: "Short-term, not reported on a Form 1099-B."},
			{Value: "D", Label: "D", Help: "Long-term, basis reported to the IRS."},
			{Value: "E", Label: "E", Help: "Long-term, basis not reported to the IRS."},
			{Value: "F", Label: "F", Help: "Long-term, not reported on a Form 1099-B."},
		},
		ListProceedsReported: {
			{Value: "gross", Label: "Gross proceeds"},
			{Value: "net", Label: "Net proceeds"},
		},
		ListReportAsWork: {
			{Value: "business", Label: "Income of a business I run", Help: "Goes on Schedule C, with self-employment tax."},
			{Value: "other", Label: "Not a business", Help: "A one-time or hobby payment: other income on Schedule 1, no self-employment tax."},
		},
		ListReportAs1099K: {
			{Value: "business", Label: "Income of a business I run", Help: "Goes on Schedule C, with self-employment tax."},
			{Value: "other", Label: "Not a business", Help: "A hobby or one-time income: other income on Schedule 1."},
			{Value: "personal", Label: "Not income", Help: "Personal things sold for less than you paid, or money from friends and family."},
		},
		ListAccountTypesHSA: {
			{Value: "hsa", Label: "HSA"},
			{Value: "archerMsa", Label: "Archer MSA"},
			{Value: "maMsa", Label: "MA MSA"},
		},
		ListFilerTypes1099K: {
			{Value: "pse", Label: "Payment settlement entity (PSE)"},
			{Value: "epf", Label: "Electronic payment facilitator (EPF)/Other third party"},
		},
		ListTransactions1099K: {
			{Value: "card", Label: "Payment card"},
			{Value: "network", Label: "Third party network"},
		},
		ListHomeTypes: {
			{Value: "main", Label: "Your main home"},
			{Value: "second", Label: "A second home"},
			{Value: "other", Label: "Other property", Help: "Not a home you live in, such as a rental. This version doesn't cover rentals."},
		},
		ListAfterTaxMoney: {
			{Value: "no", Label: "No, all of it is taxable"},
			{Value: "yes", Label: "Yes, I'll enter the amounts (Form 8606)"},
			{Value: "unsure", Label: "I'm not sure: help me check"},
		},
		ListIDKinds: {
			{Value: "ssn", Label: "Social Security number valid for work"},
			{Value: "ssnNoWork", Label: "Social Security number marked “Not valid for employment”"},
			{Value: "itin", Label: "Individual taxpayer identification number (ITIN)"},
			{Value: "atin", Label: "Adoption taxpayer identification number (ATIN)", Help: "For a child being adopted."},
			{Value: "applied", Label: "Applied for, not received yet"},
			{Value: "none", Label: "None"},
		},
		ListRelationships: relationships(),
		ListCitizenship: {
			{Value: "usCitizen", Label: "U.S. citizen or U.S. national"},
			{Value: "usResident", Label: "U.S. resident alien"},
			{Value: "canadaMexico", Label: "Resident of Canada or Mexico"},
			{Value: "other", Label: "None of these"},
		},
		ListFilingStatuses: {
			{Value: "single", Label: "Single"},
			{Value: "mfj", Label: "Married filing jointly"},
			{Value: "mfs", Label: "Married filing separately"},
			{Value: "hoh", Label: "Head of household"},
			{Value: "qss", Label: "Qualifying surviving spouse"},
		},
		ListDeductionChoices: {
			{Value: "auto", Label: "Whichever is larger", Help: "SerieX compares the standard deduction with itemizing."},
			{Value: "itemize", Label: "Itemize, even if it is smaller"},
			{Value: "standard", Label: "Take the standard deduction"},
		},
		ListRefundMethods: {
			{Value: "deposit", Label: "Direct deposit"},
			{Value: "check", Label: "Paper check"},
		},
		ListBankAccountTypes: {
			{Value: "checking", Label: "Checking"},
			{Value: "savings", Label: "Savings"},
		},
		ListCustody: {
			{Value: "released", Label: "I'm the custodial parent and released the claim to the other parent (Form 8332)"},
			{Value: "received", Label: "I'm the other parent and have the custodial parent's release (Form 8332)"},
		},
		// The "What happened in the year?" page of the first-run interview
		// (final screen design, section 3.2).
		ListLifeEvents: {
			{Value: "employer", Label: "Worked for an employer (W-2)"},
			{Value: "freelance", Label: "Freelance, gig or side business (1099-NEC)"},
			{Value: "tipsOvertime", Label: "Tips or overtime pay"},
			{Value: "unemployment", Label: "Unemployment benefits (1099-G)"},
			{Value: "socialSecurity", Label: "Social Security benefits (SSA-1099)"},
			{Value: "bankBrokerage", Label: "Bank or brokerage account (1099-INT, 1099-DIV)"},
			{Value: "soldInvestments", Label: "Sold stocks, funds or other investments (1099-B)"},
			{Value: "digitalAssets", Label: "Sold or traded crypto or other digital assets (1099-DA)"},
			{Value: "retirementPayout", Label: "Took money out of a retirement account (1099-R)"},
			{Value: "hsa", Label: "Health savings account, HSA (1099-SA, 5498-SA)"},
			{Value: "mortgage", Label: "Paid a mortgage (1098)"},
			{Value: "college", Label: "Paid for college (1098-T)"},
			{Value: "studentLoan", Label: "Paid student loan interest (1098-E)"},
			{Value: "childCare", Label: "Paid for child care"},
			{Value: "carLoan", Label: "Bought a new car with a loan"},
			{Value: "charity", Label: "Gave to charity"},
			{Value: "estimatedTax", Label: "Paid estimated tax to the IRS"},
			{Value: "gambling", Label: "Gambling winnings (W-2G)"},
			{Value: "ira", Label: "Put money into an IRA (individual retirement account)"},
			{Value: "baby", Label: "Had a baby or adopted a child"},
		},
		// Situations of the household this version doesn't cover (the
		// interview's "Not in this version" box).
		ListNotCovered: {
			{Value: "rental", Label: "Rental property or royalties"},
			{Value: "farm", Label: "Farm income"},
			{Value: "k1", Label: "Income from a partnership, S corporation or trust (K-1)"},
			{Value: "marketplace", Label: "Marketplace health insurance (1095-A)"},
			{Value: "foreign", Label: "Foreign income"},
			{Value: "homeSale", Label: "Selling your home"},
			{Value: "cancelledDebt", Label: "Cancelled debt"},
			{Value: "householdEmployees", Label: "Household employees"},
		},
		// Tips not reported to an employer (Form 1040 line 1c) are entered on
		// that job's W-2 (FormW2.UnreportedTips), as Form 4137 lists them by
		// employer.
		ListEarnedTypes: {
			{Value: "householdWages", Label: "Household employee wages not reported on Form(s) W-2", Help: "Pay for work in someone's home, such as a nanny, with no W-2."},
			{Value: "medicaidWaiver", Label: "Medicaid waiver payments not reported on Form(s) W-2", Help: "Payments for caring for someone in your home under a Medicaid program."},
			{Value: "otherEarned", Label: "Other earned income", Help: "Other pay for work, for example a disability pension before minimum retirement age."},
			{Value: "combatPay", Label: "Nontaxable combat pay election", Help: "Combat pay you choose to count for the earned income credit."},
		},
		ListOtherIncomeTypes: {
			{Value: "gambling", Label: "Gambling", Help: "Winnings, for example from a Form W-2G."},
			{Value: "cancellationOfDebt", Label: "Cancellation of debt", Help: "Debt a lender forgave, for example on a Form 1099-C."},
			{Value: "alaskaDividend", Label: "Alaska Permanent Fund dividends"},
			{Value: "juryDuty", Label: "Jury duty pay"},
			{Value: "prizes", Label: "Prizes and awards"},
			{Value: "hobby", Label: "Activity not engaged in for profit income", Help: "Income from a hobby."},
			{Value: "stockOptions", Label: "Stock options"},
			{Value: "personalPropertyRental", Label: "Income from the rental of personal property if you engaged in the rental for profit but were not in the business of renting such property"},
			{Value: "olympic", Label: "Olympic and Paralympic medals and USOC prize money"},
			{Value: "able", Label: "Taxable distributions from an ABLE account"},
			{Value: "scholarship", Label: "Scholarship and fellowship grants not reported on Form W-2", Help: "The part not spent on tuition and required fees and books."},
			{Value: "nqdc", Label: "Pension or annuity from a nonqualifed deferred compensation plan or a nongovernmental section 457 plan"},
			{Value: "incarcerated", Label: "Wages earned while incarcerated"},
			{Value: "digitalAssets", Label: "Digital assets received as ordinary income not reported elsewhere"},
			{Value: "other", Label: "Other income", Help: "Describe it; it is listed on Schedule 1 line 8z."},
		},
		ListAdjustmentTypes: {
			{Value: "juryDutyRepaid", Label: "Jury duty pay", Help: "Jury pay you gave to your employer."},
			{Value: "personalPropertyRentalExpenses", Label: "Deductible expenses related to income reported on line 8l from the rental of personal property engaged in for profit"},
			{Value: "olympicNontaxable", Label: "Nontaxable amount of the value of Olympic and Paralympic medals and USOC prize money reported on line 8m"},
			{Value: "reforestation", Label: "Reforestation amortization and expenses"},
			{Value: "tradeActRepayment", Label: "Repayment of supplemental unemployment benefits under the Trade Act of 1974"},
			{Value: "plan501c18", Label: "Contributions to section 501(c)(18)(D) pension plans"},
			{Value: "chaplain403b", Label: "Contributions by certain chaplains to section 403(b) plans"},
			{Value: "discriminationFees", Label: "Attorney fees and court costs for actions involving certain unlawful discrimination claims"},
			{Value: "whistleblowerFees", Label: "Attorney fees and court costs you paid in connection with an award from the IRS for information you provided that helped the IRS detect tax law violations"},
			{Value: "other", Label: "Other adjustments", Help: "Describe it; it is listed on Schedule 1 line 24z."},
		},
		ListItemizedTypes: {
			{Value: "gamblingLosses", Label: "Deductible gambling losses", Help: "Up to your gambling winnings (90% of losses from 2026)."},
			{Value: "disasterLoss", Label: "Casualty and theft loss(es) from a federally or state-declared disaster", Help: "From Form 4684, which this version doesn't fill in."},
			{Value: "incomePropertyLoss", Label: "Casualty and theft losses of income-producing property"},
			{Value: "estateTaxIRD", Label: "Federal estate tax on income in respect of a decedent"},
			{Value: "bondPremium", Label: "Deduction for amortizable bond premium"},
			{Value: "contingentDebtLoss", Label: "Ordinary loss attributable to a contingent payment debt instrument or an inflation-indexed debt instrument"},
			{Value: "claimOfRight", Label: "Deduction for repayment of amounts under a claim of right if over $3,000"},
			{Value: "unrecoveredPension", Label: "Certain unrecovered investment in a pension"},
			{Value: "impairmentWork", Label: "Impairment-related work expenses of a disabled person"},
		},
		ListSEPlans: {
			{Value: "sep", Label: "SEP-IRA"},
			{Value: "simple", Label: "SIMPLE IRA"},
			{Value: "solo401k", Label: "Solo 401(k) or other qualified plan"},
		},
		ListAccountingMethods: {
			{Value: "cash", Label: "Cash"},
			{Value: "accrual", Label: "Accrual"},
			{Value: "other", Label: "Other (specify)"},
		},
		ListInventoryMethods: {
			{Value: "cost", Label: "Cost"},
			{Value: "lowerOfCostOrMarket", Label: "Lower of cost or market"},
			{Value: "other", Label: "Other (attach explanation)"},
		},
		ListAtRisk: {
			{Value: "all", Label: "All investment is at risk"},
			{Value: "some", Label: "Some investment is not at risk"},
		},
		ListVehicleMethods: {
			{Value: "mileage", Label: "Standard mileage rate", Help: "A set amount for each business mile, plus parking and tolls."},
			{Value: "actual", Label: "Actual expenses", Help: "The business share of gas, repairs, insurance and other costs."},
		},
		ListGiftKinds: {
			{Value: "cash", Label: "Cash or check", Help: "Also card payments and payroll giving."},
			{Value: "items", Label: "Goods", Help: "Clothes, household items, a car or other things."},
			{Value: "stock", Label: "Stock or other securities"},
		},
		ListAcquiredHow: {
			{Value: "purchase", Label: "Purchase"},
			{Value: "gift", Label: "Gift"},
			{Value: "inheritance", Label: "Inheritance"},
			{Value: "exchange", Label: "Exchange"},
		},
		ListCoverage: {
			{Value: "none", Label: "No high-deductible plan"},
			{Value: "self", Label: "Self-only coverage"},
			{Value: "family", Label: "Family coverage"},
		},
		ListCreditChoices: {
			{Value: "auto", Label: "Whichever saves more"},
			{Value: "aotc", Label: "American opportunity credit"},
			{Value: "llc", Label: "Lifetime learning credit"},
			{Value: "none", Label: "No education credit"},
		},
		ListPaymentStatus: {
			{Value: "paid", Label: "Paid"},
			{Value: "planned", Label: "Planned", Help: "Not paid yet; counted as an estimate."},
		},
		ListPaidBy: {
			{Value: PersonTaxpayer, Label: "You"},
			{Value: PersonSpouse, Label: "Your spouse"},
			{Value: OwnerJoint, Label: "Both of you"},
		},
		ListCarryoverKinds: {
			{Value: "cash", Label: "Cash gifts"},
			{Value: "capitalGainProperty", Label: "Gifts of stock or other property that grew in value"},
			{Value: "otherProperty", Label: "Other gifts of property"},
		},
		ListCopyKinds: {
			{Value: "draft", Label: "Draft copy"},
			{Value: "final", Label: "Final copy"},
			{Value: "plan", Label: "Plan copy"},
			{Value: "report", Label: "Planning report"},
		},
		ListCopyChoices: {
			{Value: "draft", Label: "Draft copy", Help: "\"DRAFT\" across every page, for checking."},
			{Value: "final", Label: "Final copy for filing"},
		},
		ListFiledMethods: {
			{Value: "mail", Label: "Mailed to the IRS"},
			{Value: "service", Label: "Filed through a filing service"},
			{Value: "other", Label: "Other"},
		},
		ListTopicStatus: {
			{Value: "open", Label: "Not done"},
			{Value: "done", Label: "Done"},
			{Value: "notApplicable", Label: "Doesn't apply"},
		},
		ListFindingStatus: {
			{Value: "checked", Label: "Checked"},
			{Value: "dismissed", Label: "Not for us"},
		},
		ListDocOrigins: {
			{Value: "typed", Label: "Typed by you"},
			{Value: "payroll", Label: "Brought in from SerieX Payroll"},
			{Value: "pdf", Label: "Read from a PDF statement"},
		},
		// Form 8949 boxes for digital assets (2025 Form 8949, Parts I and II).
		ListForm8949BoxesDA: {
			{Value: "G", Label: "G", Help: "Short-term, reported on Form 1099-DA with basis reported to the IRS."},
			{Value: "H", Label: "H", Help: "Short-term, reported on Form 1099-DA with basis not reported to the IRS."},
			{Value: "I", Label: "I", Help: "Short-term digital asset sale not reported on a Form 1099-DA or 1099-B."},
			{Value: "J", Label: "J", Help: "Long-term, reported on Form 1099-DA with basis reported to the IRS."},
			{Value: "K", Label: "K", Help: "Long-term, reported on Form 1099-DA with basis not reported to the IRS."},
			{Value: "L", Label: "L", Help: "Long-term digital asset sale not reported on a Form 1099-DA or 1099-B."},
		},
		ListAggregate1099DA: {
			{Value: "stablecoins", Label: "Qualifying stablecoins"},
			{Value: "nfts", Label: "Specified NFTs"},
		},
		ListNotCoveredForms: {
			{Value: "1099s", Label: "Form 1099-S (sale of real estate)"},
			{Value: "1099c", Label: "Form 1099-C (cancelled debt)"},
			{Value: "1099q", Label: "Form 1099-Q (college savings or Coverdell account payout)"},
			{Value: "k1", Label: "Schedule K-1 (partnership, S corporation, trust or estate)"},
			{Value: "1095a", Label: "Form 1095-A (Marketplace health insurance)"},
			{Value: "rrb1099", Label: "Form RRB-1099 (railroad retirement)"},
			{Value: "other", Label: "Another form"},
		},
		ListIRAKinds: {
			{Value: "traditional", Label: "Traditional IRA"},
			{Value: "roth", Label: "Roth IRA"},
		},
		ListBalanceKinds: {
			{Value: "traditionalIra", Label: "Traditional, SEP or SIMPLE IRA"},
			{Value: "rothIra", Label: "Roth IRA"},
			{Value: "workplacePlan", Label: "401(k), 403(b) or other workplace plan"},
		},
		ListBillKinds: {
			{Value: "propertyTax", Label: "Property tax"},
			{Value: "stateTax", Label: "State or local income tax"},
			{Value: "medical", Label: "Medical bill"},
			{Value: "other", Label: "Other deductible bill"},
		},
		// Final screen design, section 9.4.
		ListVoucherChoices: {
			{Value: "none", Label: "None"},
			{Value: "safe", Label: "The safe amount in four parts", Help: "Enough to avoid the underpayment penalty for next year."},
			{Value: "chosen", Label: "Amounts you choose"},
		},
		// The organizations of Publication 526: gifts to "50% limit
		// organizations" have the higher limits.
		ListCharityTypes: {
			{Value: "public", Label: "A church, school, hospital or public charity (most charities)", Help: "A \"50% limit organization\", with the higher yearly limits."},
			{Value: "other", Label: "A veterans' group, fraternal society, nonprofit cemetery or some private foundations", Help: "Not a \"50% limit organization\": lower yearly limits. The charity can tell you."},
		},
	}
}

func relationships() []Choice {
	return []Choice{
		{Value: "son", Label: "Son"},
		{Value: "daughter", Label: "Daughter"},
		{Value: "stepson", Label: "Stepson"},
		{Value: "stepdaughter", Label: "Stepdaughter"},
		{Value: "fosterChild", Label: "Foster child"},
		{Value: "brother", Label: "Brother"},
		{Value: "sister", Label: "Sister"},
		{Value: "halfBrother", Label: "Half brother"},
		{Value: "halfSister", Label: "Half sister"},
		{Value: "stepbrother", Label: "Stepbrother"},
		{Value: "stepsister", Label: "Stepsister"},
		{Value: "grandchild", Label: "Grandchild"},
		{Value: "niece", Label: "Niece"},
		{Value: "nephew", Label: "Nephew"},
		{Value: "parent", Label: "Parent"},
		{Value: "stepparent", Label: "Stepparent"},
		{Value: "grandparent", Label: "Grandparent"},
		{Value: "aunt", Label: "Aunt"},
		{Value: "uncle", Label: "Uncle"},
		{Value: "sonInLaw", Label: "Son-in-law"},
		{Value: "daughterInLaw", Label: "Daughter-in-law"},
		{Value: "fatherInLaw", Label: "Father-in-law"},
		{Value: "motherInLaw", Label: "Mother-in-law"},
		{Value: "brotherInLaw", Label: "Brother-in-law"},
		{Value: "sisterInLaw", Label: "Sister-in-law"},
		{Value: "none", Label: "Not related", Help: "Lived with you all year as a member of your household."},
	}
}

func states() []Choice {
	pairs := [][2]string{
		{"AL", "Alabama"}, {"AK", "Alaska"}, {"AZ", "Arizona"}, {"AR", "Arkansas"}, {"CA", "California"},
		{"CO", "Colorado"}, {"CT", "Connecticut"}, {"DE", "Delaware"}, {"DC", "District of Columbia"},
		{"FL", "Florida"}, {"GA", "Georgia"}, {"HI", "Hawaii"}, {"ID", "Idaho"}, {"IL", "Illinois"},
		{"IN", "Indiana"}, {"IA", "Iowa"}, {"KS", "Kansas"}, {"KY", "Kentucky"}, {"LA", "Louisiana"},
		{"ME", "Maine"}, {"MD", "Maryland"}, {"MA", "Massachusetts"}, {"MI", "Michigan"}, {"MN", "Minnesota"},
		{"MS", "Mississippi"}, {"MO", "Missouri"}, {"MT", "Montana"}, {"NE", "Nebraska"}, {"NV", "Nevada"},
		{"NH", "New Hampshire"}, {"NJ", "New Jersey"}, {"NM", "New Mexico"}, {"NY", "New York"},
		{"NC", "North Carolina"}, {"ND", "North Dakota"}, {"OH", "Ohio"}, {"OK", "Oklahoma"}, {"OR", "Oregon"},
		{"PA", "Pennsylvania"}, {"RI", "Rhode Island"}, {"SC", "South Carolina"}, {"SD", "South Dakota"},
		{"TN", "Tennessee"}, {"TX", "Texas"}, {"UT", "Utah"}, {"VT", "Vermont"}, {"VA", "Virginia"},
		{"WA", "Washington"}, {"WV", "West Virginia"}, {"WI", "Wisconsin"}, {"WY", "Wyoming"},
		{"AS", "American Samoa"}, {"GU", "Guam"}, {"MP", "Northern Mariana Islands"}, {"PR", "Puerto Rico"},
		{"VI", "U.S. Virgin Islands"}, {"AA", "Armed Forces Americas"}, {"AE", "Armed Forces Europe"},
		{"AP", "Armed Forces Pacific"},
	}
	out := make([]Choice, len(pairs))
	for i, p := range pairs {
		out[i] = Choice{Value: p[0], Label: p[1]}
	}
	return out
}

package model

// The boxes of every document kind. Labels are the words printed on the
// forms: Form W-2 (2025, 2026); Forms 1099-INT and 1099-DIV (Rev. January
// 2024, used for 2025 and 2026); Form 1099-B (2025, 2026); Form 1099-R (2025,
// 2026); Forms 1099-NEC and 1099-MISC (Rev. April 2025 for 2025, Rev.
// December 2026 from 2026); Forms 1099-G and 1099-K (Rev. March 2024 for 2025,
// Rev. December 2026 from 2026); Form SSA-1099 (the sample in Publication 915,
// 2025); Form 1098 (Rev. April 2025); Forms 1098-E and 1098-T (2025, 2026);
// Form 1099-SA (Rev. April 2025); Form 5498-SA (2025, Rev. December 2026);
// Form 1099-DA (2026); Form W-2G (Rev. January 2026); Form 1098-VLI (December
// 2026).

// box is a box printed on a paper form.
func box(key, number, label, typ, help string) Field {
	return Field{Key: key, Box: number, Label: label, Type: typ, Help: help, Paper: true}
}

func money(key, number, label, help string) Field {
	return box(key, number, label, TypeMoney, help)
}

// ask is a SerieX question or entry, not a box of a paper form.
func ask(key, label, typ, help string) Field {
	return Field{Key: key, Label: label, Type: typ, Help: help}
}

// boxRows is a repeated group of boxes (box 12 codes, state lines, sales).
func boxRows(key, number, label, help string, limit int, fields ...Field) Field {
	return Field{Key: key, Box: number, Label: label, Type: TypeRows, Help: help, Max: limit, Paper: true, Fields: fields}
}

// askRows is a list of SerieX entries.
func askRows(key, label, help string, limit int, fields ...Field) Field {
	return Field{Key: key, Label: label, Type: TypeRows, Help: help, Max: limit, Fields: fields}
}

// group is a group of fields (an object; null allowed).
func group(key, label, help string, fields ...Field) Field {
	return Field{Key: key, Label: label, Type: TypeObject, Help: help, Fields: fields}
}

func (f Field) more() Field            { f.More = true; return f }
func (f Field) from(year int) Field    { f.From = year; return f }
func (f Field) until(year int) Field   { f.Until = year; return f }
func (f Field) signed() Field          { f.Signed = true; return f }
func (f Field) list(name string) Field { f.List = name; return f }
func (f Field) limit(n int) Field      { f.Max = n; return f }

// The 2026 forms changed some boxes; these mark the years of each version.
const (
	y2025 = 2025
	y2026 = 2026
)

// maxSales is the most sale rows of one Form 1099-B or 1099-DA list. The
// store keeps a document under 1 MB (store.MaxDocumentBytes): 1,200 rows with
// every box filled and the longest texts stay under it (a 1099-DA row is the
// larger). More sales than that are entered as totals by category, as Form
// 8949 allows.
const maxSales = 1200

// documentKinds lists the kinds in the order of the "Add a document" dialog
// (final screen design, section 3.4), by group.
func documentKinds() []KindInfo {
	return []KindInfo{
		{
			Kind: KindW2, Form: "Form W-2", Title: "Wage and Tax Statement", Plain: "Wages from an employer",
			Issuer: "Your employer", Group: "work", Owners: []string{PersonTaxpayer, PersonSpouse}, NeededToFile: true,
			Arrives: "Usually by the end of January.",
			Help:    "Your pay and the tax taken out of it for one job. Each job sends its own W-2.",
			Fields:  w2Fields(),
		},
		{
			Kind: KindComposite, Form: "Composite Form 1099", Title: "Brokerage statement with several Forms 1099", Plain: "Brokerage tax statement (composite 1099)",
			Issuer: "Your broker", Group: "investments", Owners: []string{PersonTaxpayer, PersonSpouse, OwnerJoint}, NeededToFile: true,
			Arrives: "Usually by mid-February; corrected statements can come in March.",
			Help:    "The most common investment form: one statement with the Forms 1099 of an account.",
			Fields:  compositeFields(),
		},
		{
			Kind: Kind1099INT, Form: "Form 1099-INT", Title: "Interest Income", Plain: "Interest",
			Issuer: "A bank, credit union or broker", Group: "investments", Owners: []string{PersonTaxpayer, PersonSpouse, OwnerJoint}, NeededToFile: true,
			Arrives: "Usually by the end of January.",
			Help:    "Interest from savings, CDs, bonds or brokerage cash.",
			Fields:  append(append(docBaseFields(), issuerFields("Payer's name", "Payer's TIN")...), int1099Boxes()...),
		},
		{
			Kind: Kind1099DIV, Form: "Form 1099-DIV", Title: "Dividends and Distributions", Plain: "Dividends",
			Issuer: "A broker or fund company", Group: "investments", Owners: []string{PersonTaxpayer, PersonSpouse, OwnerJoint}, NeededToFile: true,
			Arrives: "Usually by the end of January.",
			Help:    "Dividends and fund distributions.",
			Fields:  append(append(docBaseFields(), issuerFields("Payer's name", "Payer's TIN")...), div1099Boxes()...),
		},
		{
			Kind: Kind1099B, Form: "Form 1099-B", Title: "Proceeds From Broker and Barter Exchange Transactions", Plain: "Sales of investments",
			Issuer: "A broker", Group: "investments", Owners: []string{PersonTaxpayer, PersonSpouse, OwnerJoint}, NeededToFile: true,
			Arrives: "Usually by mid-February.",
			Help:    "Sales of stocks, bonds and funds. Enter one row per category from the summary, or each sale.",
			Fields:  append(append(docBaseFields(), issuerFields("Payer's name", "Payer's TIN")...), b1099Boxes()...),
		},
		{
			Kind: Kind1099DA, Form: "Form 1099-DA", Title: "Digital Asset Proceeds From Broker Transactions", Plain: "Sales of crypto and other digital assets",
			Issuer: "A crypto exchange or other digital asset broker", Group: "investments", Owners: []string{PersonTaxpayer, PersonSpouse, OwnerJoint}, NeededToFile: true,
			Arrives: "Usually by mid-February.",
			Help:    "Sales of crypto, stablecoins or NFTs through a broker. Enter one row per form, or one per category.",
			Fields:  append(append(docBaseFields(), issuerFieldsWith("Filer's name", "Filer's TIN", "Account number", "CORRECTED (if checked)")...), da1099Boxes()...),
		},
		{
			Kind: Kind1099OID, Form: "Form 1099-OID", Title: "Original Issue Discount", Plain: "Interest on bonds bought below face value",
			Issuer: "A broker or bond issuer", Group: "investments", Owners: []string{PersonTaxpayer, PersonSpouse, OwnerJoint}, NeededToFile: true,
			Arrives: "Usually by mid-February.",
			Help:    "Interest that builds up on bonds and CDs bought for less than they pay at the end.",
			Fields:  append(append(docBaseFields(), issuerFields("Payer's name", "Payer's TIN")...), oid1099Boxes()...),
		},
		{
			Kind: Kind1099R, Form: "Form 1099-R", Title: "Distributions From Pensions, Annuities, Retirement or Profit-Sharing Plans, IRAs, Insurance Contracts, etc.",
			Plain: "Payouts from a retirement plan, IRA or annuity", Issuer: "A plan, IRA custodian or insurer", Group: "retirement",
			Owners: []string{PersonTaxpayer, PersonSpouse}, NeededToFile: true, Arrives: "Usually by the end of January.",
			Help:   "Money paid out of a pension, 401(k), IRA or annuity, including rollovers and Roth conversions.",
			Fields: append(append(docBaseFields(), issuerFields("Payer's name", "Payer's TIN")...), r1099Boxes()...),
		},
		{
			Kind: KindSSA1099, Form: "Form SSA-1099", Title: "Social Security Benefit Statement", Plain: "Social Security benefits",
			Issuer: "The Social Security Administration", Group: "retirement", Owners: []string{PersonTaxpayer, PersonSpouse}, NeededToFile: true,
			Arrives: "Usually by the end of January.",
			Help:    "Social Security benefits paid to you. Up to 85% can be taxed, depending on your other income.",
			Fields:  ssa1099Fields(),
		},
		{
			Kind: Kind1098, Form: "Form 1098", Title: "Mortgage Interest Statement", Plain: "Mortgage interest",
			Issuer: "Your mortgage lender", Group: "home", Owners: []string{PersonTaxpayer, PersonSpouse, OwnerJoint}, NeededToFile: true,
			Arrives: "Usually by the end of January.",
			Help:    "Mortgage interest you paid. It lowers your tax only if you itemize.",
			Fields:  f1098Fields(),
		},
		{
			Kind: Kind1098VLI, Form: "Form 1098-VLI", Title: "Vehicle Loan Interest Statement", Plain: "Car loan interest",
			Issuer: "Your car loan lender", Group: "home", Owners: []string{PersonTaxpayer, PersonSpouse, OwnerJoint}, NeededToFile: true,
			Arrives: "Usually by the end of January. For 2025 the lender sends its own statement instead.",
			Help:    "Interest on a loan for a new car bought after 2024. It can be deducted whether or not you itemize.",
			Fields:  vli1098Fields(),
		},
		{
			Kind: Kind1098T, Form: "Form 1098-T", Title: "Tuition Statement", Plain: "Tuition",
			Issuer: "A college or other school", Group: "school", Owners: []string{PersonTaxpayer, PersonSpouse, "dependent"}, NeededToFile: true,
			Arrives: "Usually by the end of January.",
			Help:    "Tuition the school received and scholarships it paid. The owner is the student.",
			Fields:  f1098TFields(),
		},
		{
			Kind: Kind1098E, Form: "Form 1098-E", Title: "Student Loan Interest Statement", Plain: "Student loan interest",
			Issuer: "Your student loan servicer", Group: "school", Owners: []string{PersonTaxpayer, PersonSpouse}, NeededToFile: true,
			Arrives: "Usually by the end of January.",
			Help:    "Interest you paid on student loans; it can lower your income.",
			Fields: append(append(docBaseFields(), issuerFields("Recipient's/Lender's name", "Recipient's TIN")...),
				money("box1", "1", "Student loan interest received by lender", "Interest you paid this year. Up to $2,500 can be deducted, with an income limit."),
				box("box2", "2", "If checked, box 1 does not include loan origination fees and/or capitalized interest for loans made before September 1, 2004", TypeCheck,
					"Loan fees or added interest may also count as interest; see the instructions.").more(),
			),
		},
		{
			Kind: Kind1099SA, Form: "Form 1099-SA", Title: "Distributions From an HSA, Archer MSA, or Medicare Advantage MSA",
			Plain: "Money taken out of a health savings account (HSA)", Issuer: "Your HSA custodian", Group: "health",
			Owners: []string{PersonTaxpayer, PersonSpouse}, NeededToFile: true, Arrives: "Usually by the end of January.",
			Help:   "Money taken out of an HSA. It is not taxed when it paid medical costs.",
			Fields: sa1099Fields(),
		},
		{
			Kind: Kind5498SA, Form: "Form 5498-SA", Title: "HSA, Archer MSA, or Medicare Advantage MSA Information",
			Plain: "Money put into a health savings account (HSA)", Issuer: "Your HSA custodian", Group: "health",
			Owners: []string{PersonTaxpayer, PersonSpouse}, NeededToFile: false, Arrives: "Usually in May, after the filing deadline.",
			Help:   "What went into your HSA. You don't need it to file; SerieX uses it to check Form 8889.",
			Fields: sa5498Fields(),
		},
		{
			Kind: Kind1099G, Form: "Form 1099-G", Title: "Certain Government Payments", Plain: "Unemployment pay or a state tax refund",
			Issuer: "A state or other government agency", Group: "government", Owners: []string{PersonTaxpayer, PersonSpouse, OwnerJoint}, NeededToFile: true,
			Arrives: "Usually by the end of January.",
			Help:    "Unemployment benefits, state or local tax refunds, and other government payments.",
			Fields:  g1099Fields(),
		},
		{
			Kind: Kind1099NEC, Form: "Form 1099-NEC", Title: "Nonemployee Compensation", Plain: "Pay for contract work",
			Issuer: "A business that paid you as a contractor", Group: "selfEmployed", Owners: []string{PersonTaxpayer, PersonSpouse}, NeededToFile: true,
			Arrives: "Usually by the end of January.",
			Help:    "Pay for work you did on your own, not as an employee.",
			Fields:  nec1099Fields(),
		},
		{
			Kind: Kind1099MISC, Form: "Form 1099-MISC", Title: "Miscellaneous Information", Plain: "Other income, such as prizes, rents or royalties",
			Issuer: "A business or organization that paid you", Group: "selfEmployed", Owners: []string{PersonTaxpayer, PersonSpouse, OwnerJoint}, NeededToFile: true,
			Arrives: "Usually by the end of January or mid-February.",
			Help:    "Income that is not wages or contract pay.",
			Fields:  append(append(docBaseFields(), issuerFields("Payer's name", "Payer's TIN")...), misc1099Boxes()...),
		},
		{
			Kind: Kind1099K, Form: "Form 1099-K", Title: "Payment Card and Third Party Network Transactions", Plain: "Payments through a card processor or payment app",
			Issuer: "A payment company or online marketplace", Group: "selfEmployed", Owners: []string{PersonTaxpayer, PersonSpouse, OwnerJoint}, NeededToFile: true,
			Arrives: "Usually by the end of January.",
			Help:    "Payments you received through cards, apps or online marketplaces. Not all of it is income.",
			Fields:  k1099Fields(),
		},
		{
			Kind: KindW2G, Form: "Form W-2G", Title: "Certain Gambling Winnings", Plain: "Gambling winnings",
			Issuer: "A casino, racetrack, lottery or other gambling payer", Group: "other", Owners: []string{PersonTaxpayer, PersonSpouse}, NeededToFile: true,
			Arrives: "When you win, or by the end of January.",
			Help:    "Winnings large enough for the payer to report. All winnings are taxed, with or without a W-2G.",
			Fields:  w2gFields(),
		},
		{
			Kind: KindNotCovered, Form: "Other form", Title: "A form this version doesn't cover", Plain: "A form SerieX Tax can't use yet",
			Issuer: "Anyone", Group: "other", Owners: []string{PersonTaxpayer, PersonSpouse, OwnerJoint, "dependent"}, NeededToFile: true,
			Arrives: "Varies.",
			Help:    "Such as a 1099-S, 1099-C, 1099-Q or K-1. Listing it marks the return as not complete, so nothing is left out silently.",
			Fields:  notCoveredFields(),
		},
	}
}

// docBaseFields are the fields every document has (DocBase).
func docBaseFields() []Field {
	return []Field{
		ask("status", "Status", TypeChoice, "The paper form, an estimate made before it arrives, or a form you expect but don't have yet.").list(ListDocStatus),
		group("estimate", "How the estimate was made", "Kept with the document, so the estimate can be redone or compared with the real form.",
			ask("method", "Made from", TypeChoice, "Where the estimated amounts come from.").list(ListEstimateMethods),
			ask("asOf", "Numbers as of", TypeDate, "The date of the pay stub or other figures the estimate uses."),
			ask("raisePercent", "Change from last year (%)", TypePercent, "For an estimate from last year's form: the raise or cut applied, such as 3.").signed(),
		),
		ask("origin", "Where it came from", TypeChoice, "Typed by you, brought in from SerieX Payroll, or read from a PDF statement.").list(ListDocOrigins),
		ask("sourceRef", "Brought in from", TypeText, "Set by SerieX when the document is brought in, so it can be refreshed.").limit(200).more(),
		ask("taxpayerShare", "Your share of a joint document (%)", TypePercent, "For a joint account or loan: your share; 0 means half each. Used only to compare separate returns.").more(),
		ask("note", "Notes", TypeNote, "Anything you want to remember about this document."),
	}
}

// issuerFields are the issuer boxes of a 1099, 1098 or 5498 form (Issuer).
func issuerFields(name, tin string) []Field {
	return issuerFieldsWith(name, tin, "Account number (see instructions)", "CORRECTED (if checked)")
}

func issuerFieldsWith(name, tin, account, corrected string) []Field {
	f := []Field{issuerName(name), issuerTIN(tin)}
	if account != "" {
		f = append(f, box("accountNumber", "", account, TypeText, "The last 4 digits are enough to tell two forms from the same sender apart.").limit(40).more())
	}
	return append(f, box("corrected", "", corrected, TypeCheck, "Checked on a corrected form. It replaces the earlier one.").more())
}

func issuerName(label string) Field {
	return box("issuerName", "", label, TypeText, "Who sent the form, as printed on it.").limit(100)
}

// issuerTIN keeps only an employer identification number: a person's Social
// Security number never goes into the household file.
func issuerTIN(label string) Field {
	return box("issuerTin", "", label, TypeEIN, "The sender's 9-digit employer identification number, such as 12-3456789. Leave it blank if it is a person's Social Security number.").more()
}

func stateTaxRows(stateBox, stateLabel, idBox, idLabel, taxBox, taxLabel string) Field {
	return boxRows("states", stateBox+"-"+taxBox, "State information", "State income tax withheld can be deducted if you itemize.", 2,
		box("state", stateBox, stateLabel, TypeState, "Two-letter state code."),
		box("stateId", idBox, idLabel, TypeText, "The payer's number with the state.").limit(30),
		money("tax", taxBox, taxLabel, "State income tax taken out."),
	)
}

func stateTaxIncomeRows(taxBox, stateNoBox, incomeBox, incomeLabel string) Field {
	return boxRows("states", taxBox+"-"+incomeBox, "State information", "State income tax withheld can be deducted if you itemize.", 2,
		money("tax", taxBox, "State tax withheld", "State income tax taken out."),
		box("state", stateNoBox, "State", TypeState, "Two-letter state code (box \"State/Payer's state no.\")."),
		box("stateId", stateNoBox, "Payer's state no.", TypeText, "The payer's number with the state.").limit(30),
		money("income", incomeBox, incomeLabel, "The part of the payment the state taxes."),
	)
}

func tipCodes(key, number, label string) Field {
	return box(key, number, label, TypeTTOC, "Up to two 3-digit Treasury Tipped Occupation Codes. Code 000 alone means the tips don't count for the tips deduction.").limit(2)
}

// ---------------------------------------------------------------------------

func w2Fields() []Field {
	f := docBaseFields()
	return append(f,
		box("issuerName", "c", "Employer's name, address, and ZIP code", TypeText, "The employer's name as printed in box c; the address is not needed.").limit(100),
		box("issuerTin", "b", "Employer identification number (EIN)", TypeEIN, "The employer's 9-digit number, such as 12-3456789. It tells two W-2s apart."),
		box("controlNumber", "d", "Control number", TypeText, "A number some employers use; you can leave it blank.").limit(40).more(),
		money("box1", "1", "Wages, tips, other compensation", "Taxable pay. Money put into a 401(k) or similar plan before tax is already left out."),
		money("box2", "2", "Federal income tax withheld", "Federal income tax taken out of your pay. It counts as tax already paid."),
		money("box3", "3", "Social security wages", "Pay that Social Security tax applies to. Often more than box 1, because before-tax 401(k) money counts here."),
		money("box4", "4", "Social security tax withheld", "Social Security tax taken out. With two or more employers, any amount over the yearly limit comes back as a credit."),
		money("box5", "5", "Medicare wages and tips", "Pay that Medicare tax applies to. Above $200,000 an extra 0.9% Medicare tax can apply."),
		money("box6", "6", "Medicare tax withheld", "Medicare tax taken out, including any extra 0.9% Medicare tax."),
		money("box7", "7", "Social security tips", "Tips you reported to your employer. They are already in box 1.").more(),
		money("box8", "8", "Allocated tips", "Tips your employer assigned to you that are not in box 1. They are taxed unless you can show you got less.").more(),
		money("box10", "10", "Dependent care benefits", "Child or dependent care help from your employer. Form 2441 works out how much is taxed.").more(),
		money("box11", "11", "Nonqualified plans", "Payouts from a nonqualified deferred pay plan. They are already in box 1.").more(),
		boxRows("box12", "12a-12d", "See instructions for box 12", "Codes with amounts, such as D for 401(k) money or W for HSA money through your employer.", 4,
			box("code", "12", "Code", TypeCode, "The letter code printed next to the amount.").list(ListW2Box12),
			money("amount", "12", "Amount", "The amount next to the code."),
			box("year", "12", "Year", TypeYear, "Only for a make-up contribution for military service: the year printed after the code."),
		),
		box("statutoryEmployee", "13", "Statutory employee", TypeCheck, "Checked when you are treated as self-employed for income tax; the pay then goes on Schedule C.").more(),
		box("retirementPlan", "13", "Retirement plan", TypeCheck, "Checked when you were in a workplace retirement plan. It decides whether an IRA contribution can be deducted."),
		box("thirdPartySickPay", "13", "Third-party sick pay", TypeCheck, "Checked when sick pay came from an insurer instead of your employer.").more(),
		boxRows("box14", "14", "Other", "Other information from your employer, such as state disability tax, union dues or a clergy housing allowance.", 8,
			box("label", "14", "Description", TypeText, "The words your employer printed.").limit(40),
			money("amount", "14", "Amount", "The amount next to it."),
		).until(y2025).more(),
		boxRows("box14", "14a", "Other", "Other information from your employer, such as state disability tax, union dues or a clergy housing allowance.", 8,
			box("label", "14a", "Description", TypeText, "The words your employer printed.").limit(40),
			money("amount", "14a", "Amount", "The amount next to it."),
		).from(y2026).more(),
		tipCodes("box14b", "14b", "Treasury Tipped Occupation Code(s)").from(y2026).more(),
		boxRows("states", "15-20", "State and local information", "Up to two lines of state and local amounts. State and local income tax withheld can be deducted if you itemize.", 2,
			box("state", "15", "State", TypeState, "Two-letter state code."),
			box("employerStateId", "15", "Employer's state ID number", TypeText, "The employer's number with the state.").limit(30),
			money("stateWages", "16", "State wages, tips, etc.", "Pay the state taxes."),
			money("stateTax", "17", "State income tax", "State income tax taken out."),
			money("localWages", "18", "Local wages, tips, etc.", "Pay a city or county taxes."),
			money("localTax", "19", "Local income tax", "Local income tax taken out."),
			box("locality", "20", "Locality name", TypeText, "The city, county or school district.").limit(40),
		),
		ask("qualifiedTips", "Qualified tips for the 2025 tips deduction", TypeMoney,
			"Tips from a job on the IRS list of tipped jobs, usually the amount in box 7. Leave 0 if none.").until(y2025),
		ask("qualifiedOvertime", "Qualified overtime pay for the 2025 overtime deduction", TypeMoney,
			"Only the extra half of time-and-a-half pay that federal law requires, often shown in box 14 or a separate statement.").until(y2025),
		// Form 4137 line 1 for this employer (columns (a) and (b) are boxes c and b).
		group("unreportedTips", "Tips you didn't report to this employer (Form 4137)", "Cash and charge tips missing from boxes 1 and 7, and allocated tips in box 8 unless your records show less.",
			ask("received", "Total cash and charge tips you received (including unreported tips)", TypeMoney, "Form 4137, column (c): every tip from this job, reported to the employer or not."),
			ask("reported", "Total cash and charge tips you reported to your employer", TypeMoney, "Form 4137, column (d). The difference is added to your income (Form 1040 line 1c)."),
			ask("under20", "Cash and charge tips you received but didn't report to your employer because the total was less than $20 in a calendar month", TypeMoney,
				"Form 4137 line 5: taxed as income, but not for Social Security and Medicare.").more(),
			ask("qualified", "Qualified tips included in column (c)", TypeMoney, "Tips from a job on the IRS list of tipped jobs; they count for the tips deduction (Schedule 1-A)."),
		).more(),
		group("payStub", "Pay stub used for the estimate", "The most recent pay stub; SerieX projects it to December 31.",
			ask("payDate", "Pay date on the stub", TypeDate, "The date the paycheck was paid."),
			ask("frequency", "How often you are paid", TypeChoice, "Used to count the paychecks left in the year.").list(ListPayFrequencies),
			ask("ytdGross", "Year-to-date gross pay", TypeMoney, "Total pay this year so far, before anything is taken out."),
			ask("ytdFederalTax", "Year-to-date federal income tax", TypeMoney, "Federal income tax taken out this year so far."),
			ask("ytdSocialSecurityTax", "Year-to-date Social Security tax", TypeMoney, "Social Security tax taken out this year so far."),
			ask("ytdMedicareTax", "Year-to-date Medicare tax", TypeMoney, "Medicare tax taken out this year so far."),
			ask("ytdRetirement", "Year-to-date 401(k), 403(b) or 457(b) money put in before tax", TypeMoney, "Before-tax retirement money taken from your pay this year so far."),
			ask("ytdRoth", "Year-to-date Roth 401(k), 403(b) or 457(b) money", TypeMoney, "Roth retirement money taken from your pay this year so far."),
			ask("ytdBenefits", "Year-to-date health, dental, vision, FSA and HSA money taken out before tax", TypeMoney, "Before-tax benefit money taken from your pay this year so far."),
			ask("ytdHsa", "Part of that benefit money that went to an HSA", TypeMoney, "Health savings account money taken from your pay this year so far."),
			ask("takeHome", "Take-home pay on this stub", TypeMoney, "What was paid to you on this paycheck, after everything was taken out."),
			ask("paychecksSoFar", "Paychecks so far this year", TypeCount, "Leave 0 to let SerieX count them from the pay date.").limit(60),
			ask("paychecksLeft", "Paychecks left this year", TypeCount, "Used only when you type the paychecks so far.").limit(60),
		),
	)
}

func int1099Boxes() []Field {
	return []Field{
		money("box1", "1", "Interest income", "Taxable interest from bank accounts, CDs, bonds and brokerage cash."),
		money("box2", "2", "Early withdrawal penalty", "A penalty for taking money out of a CD early. It is subtracted from your income."),
		money("box3", "3", "Interest on U.S. Savings Bonds and Treasury obligations", "Taxed federally but not by states. Not included in box 1."),
		money("box4", "4", "Federal income tax withheld", "Backup withholding: tax already paid."),
		money("box5", "5", "Investment expenses", "Your share of a single-class REMIC's expenses. Included in box 1 and not deductible.").more(),
		money("box6", "6", "Foreign tax paid", "Tax paid to another country; you may get a credit for it.").more(),
		box("box7", "7", "Foreign country or U.S. territory", TypeText, "Where the tax in box 6 was paid.").limit(60).more(),
		money("box8", "8", "Tax-exempt interest", "Interest not taxed federally, such as from city or state bonds. It still counts for some limits."),
		money("box9", "9", "Specified private activity bond interest", "The part of box 8 that counts for the alternative minimum tax.").more(),
		money("box10", "10", "Market discount", "Bond discount you chose to include in income as it builds up.").more(),
		money("box11", "11", "Bond premium", "Amortized premium on a taxable bond; it lowers the interest that is taxed.").more(),
		money("box12", "12", "Bond premium on Treasury obligations", "Amortized premium on Treasury bonds; it lowers the box 3 interest.").more(),
		money("box13", "13", "Bond premium on tax-exempt bond", "Amortized premium on tax-exempt bonds; it lowers the box 8 interest.").more(),
		box("box14", "14", "Tax-exempt and tax credit bond CUSIP no.", TypeText, "The bond's identifying number, when there is only one bond.").limit(20).more(),
		box("fatca", "", "FATCA filing requirement", TypeCheck, "Checked when the payer reports a foreign account; you may need Form 8938.").more(),
		stateTaxRows("15", "State", "16", "State identification no.", "17", "State tax withheld"),
		ask("nominee", "Part of box 1 that belongs to someone else (nominee interest)", TypeMoney,
			"Interest you received for another person, such as a co-owner who isn't your spouse. It is subtracted on Schedule B.").more(),
		ask("accruedInterest", "Accrued interest you paid when you bought a bond", TypeMoney,
			"Interest the seller had earned before the sale; it is subtracted on Schedule B.").more(),
	}
}

func div1099Boxes() []Field {
	return []Field{
		money("box1a", "1a", "Total ordinary dividends", "All taxable dividends, including the qualified dividends in box 1b."),
		money("box1b", "1b", "Qualified dividends", "The part of box 1a taxed at the lower capital gain rates."),
		money("box2a", "2a", "Total capital gain distr.", "Long-term gains a fund passed to you; they go to Schedule D."),
		money("box2b", "2b", "Unrecap. Sec. 1250 gain", "The part of box 2a from real estate depreciation, taxed at up to 25%.").more(),
		money("box2c", "2c", "Section 1202 gain", "The part of box 2a from qualified small business stock.").more(),
		money("box2d", "2d", "Collectibles (28%) gain", "The part of box 2a from collectibles, taxed at up to 28%.").more(),
		money("box2e", "2e", "Section 897 ordinary dividends", "For foreign investors; it does not change a U.S. person's return.").more(),
		money("box2f", "2f", "Section 897 capital gain", "For foreign investors; it does not change a U.S. person's return.").more(),
		money("box3", "3", "Nondividend distributions", "A return of your own money: not taxed now, but it lowers your cost basis."),
		money("box4", "4", "Federal income tax withheld", "Backup withholding: tax already paid."),
		money("box5", "5", "Section 199A dividends", "REIT dividends that can get the qualified business income deduction."),
		money("box6", "6", "Investment expenses", "Your share of a fund's expenses; not deductible.").more(),
		money("box7", "7", "Foreign tax paid", "Tax paid to other countries; often a small credit."),
		box("box8", "8", "Foreign country or U.S. possession", TypeText, "Where the tax in box 7 was paid, or \"various\".").limit(60).more(),
		money("box9", "9", "Cash liquidation distributions", "Cash paid out when a company is wound up; it lowers your basis first.").more(),
		money("box10", "10", "Noncash liquidation distributions", "The value of property paid out when a company is wound up.").more(),
		box("fatca", "11", "FATCA filing requirement", TypeCheck, "Checked when the payer reports a foreign account; you may need Form 8938.").more(),
		money("box12", "12", "Exempt-interest dividends", "Dividends from tax-free bond funds; not taxed federally."),
		money("box13", "13", "Specified private activity bond interest dividends", "The part of box 12 that counts for the alternative minimum tax.").more(),
		stateTaxRows("14", "State", "15", "State identification no.", "16", "State tax withheld"),
		ask("nominee", "Part of box 1a that belongs to someone else (nominee dividends)", TypeMoney,
			"Dividends you received for another person, such as a co-owner who isn't your spouse. They are subtracted on Schedule B.").more(),
	}
}

func b1099Boxes() []Field {
	return []Field{
		boxRows("sales", "1a-12", "Sales", "One row per sale, or one row per category with the totals from the statement summary.", maxSales,
			box("form8949Box", "", "Applicable checkbox on Form 8949", TypeCode, "The Form 8949 box the broker says this sale belongs in.").list(ListForm8949Boxes),
			box("description", "1a", "Description of property (Example: 100 sh. XYZ Co.)", TypeText, "What was sold.").limit(200),
			box("dateAcquired", "1b", "Date acquired", TypeSaleDate, "When you bought it; \"various\" for shares bought on different dates, \"inherited\" for inherited property."),
			box("dateSold", "1c", "Date sold or disposed", TypeSaleDate, "The trade date of the sale."),
			money("proceeds", "1d", "Proceeds", "What you got for it, after commissions."),
			money("costBasis", "1e", "Cost or other basis", "What you paid, including commissions. Type it yourself if the box is blank."),
			money("accruedMarketDiscount", "1f", "Accrued market discount", "The part of a bond's gain that is taxed as interest.").more(),
			money("washSaleLossDisallowed", "1g", "Wash sale loss disallowed", "A loss you can't take now because you bought the same investment within 30 days."),
			box("term", "2", "Short-term gain or loss / Long-term gain or loss / Ordinary", TypeChoice, "Short term: held one year or less. Long term: more than one year.").list(ListSaleTerms),
			box("collectibles", "3", "If checked, proceeds from: Collectibles", TypeCheck, "Gains on collectibles are taxed at up to 28%.").more(),
			box("qof", "3", "If checked, proceeds from: QOF", TypeCheck, "A sale of a qualified opportunity fund investment.").more(),
			money("federalTaxWithheld", "4", "Federal income tax withheld", "Backup withholding: tax already paid.").more(),
			box("noncovered", "5", "If checked, noncovered security", TypeCheck, "The broker did not have to report your cost to the IRS.").more(),
			box("proceedsReported", "6", "Reported to IRS: Gross proceeds / Net proceeds", TypeChoice, "Whether box 1d was reduced for option premiums.").list(ListProceedsReported).more(),
			box("lossNotAllowed", "7", "If checked, loss is not allowed based on amount in 1d", TypeCheck, "A loss can't be taken on these proceeds; see the broker's statement.").more(),
			box("basisReported", "12", "If checked, basis reported to IRS", TypeCheck, "Checked when the broker reported your cost to the IRS. It decides the Form 8949 box."),
			ask("summary", "Total of several sales", TypeCheck, "This row is a total from the statement summary, not one sale."),
			ask("adjustmentCodes", "Adjustment codes (Form 8949 column (f))", TypeText, "Only for your own corrections, such as B when the reported basis is wrong.").limit(10).more(),
			ask("adjustment", "Adjustment amount (Form 8949 column (g))", TypeMoney, "The amount of your own correction; a negative amount lowers the gain.").signed().more(),
		),
		ask("statementProceeds", "Total proceeds on the statement's summary page", TypeMoney, "Typed once, to check that the rows add up to the statement."),
		ask("statementCostBasis", "Total cost on the statement's summary page", TypeMoney, "Typed once, to check that the rows add up to the statement."),
		money("box8", "8", "Profit or (loss) realized in {year} on closed contracts", "Section 1256 contracts, such as futures. Form 6781 is not covered in this version.").signed().more(),
		money("box9", "9", "Unrealized profit or (loss) on open contracts—12/31/{prior}", "Section 1256 contracts open at the end of last year.").signed().more(),
		money("box10", "10", "Unrealized profit or (loss) on open contracts—12/31/{year}", "Section 1256 contracts open at the end of this year.").signed().more(),
		money("box11", "11", "Aggregate profit or (loss) on contracts", "The total for section 1256 contracts.").signed().more(),
		money("box13", "13", "Bartering", "The value of goods or services you got through a barter exchange.").more(),
		box("fatca", "", "FATCA filing requirement", TypeCheck, "Checked when the payer reports a foreign account; you may need Form 8938.").more(),
		stateTaxRows("14", "State name", "15", "State identification no.", "16", "State tax withheld"),
	}
}

func misc1099Boxes() []Field {
	return []Field{
		money("box1", "1", "Rents", "Rental income goes on Schedule E, which this version doesn't cover."),
		money("box2", "2", "Royalties", "Royalties go on Schedule E, which this version doesn't cover."),
		money("box3", "3", "Other income", "Prizes, awards and other taxable income; business income if it came from your business."),
		money("box4", "4", "Federal income tax withheld", "Backup withholding: tax already paid."),
		money("box5", "5", "Fishing boat proceeds", "Pay as a fishing boat crew member; self-employment income.").more(),
		money("box6", "6", "Medical and health care payments", "Payments to a doctor or other health care provider; business income.").more(),
		box("box7", "7", "Payer made direct sales totaling $5,000 or more of consumer products to recipient for resale", TypeCheck, "Income from reselling these products goes on Schedule C.").more(),
		money("box8", "8", "Substitute payments in lieu of dividends or interest", "Paid by a broker instead of dividends while your shares were lent out; other income.").more(),
		money("box9", "9", "Crop insurance proceeds", "Farm income, which this version doesn't cover.").more(),
		money("box10", "10", "Gross proceeds paid to an attorney", "Only the taxable part is income.").more(),
		money("box11", "11", "Fish purchased for resale", "Cash received for fish you caught and sold.").more(),
		money("box12", "12", "Section 409A deferrals", "Deferred pay under a nonqualified plan; for your information.").more(),
		money("box13a", "13a", "Cash tips", "Tips included in box 3; used for the deduction for qualified tips.").from(y2026),
		tipCodes("box13b", "13b", "TTOC").from(y2026),
		money("box14", "14", "Overtime compensation", "Qualified overtime pay included in box 3; used for the overtime deduction.").from(y2026),
		money("box15", "15", "Nonqualified deferred compensation", "Taxed now and subject to an extra 20% tax.").more(),
		box("fatca", "13", "FATCA filing requirement", TypeCheck, "Checked when the payer reports a foreign account; you may need Form 8938.").until(y2025).more(),
		box("fatca", "", "FATCA filing requirement", TypeCheck, "Checked when the payer reports a foreign account; you may need Form 8938.").from(y2026).more(),
		stateTaxIncomeRows("16", "17", "18", "State income"),
		ask("reportAs", "Is this income from a business you run?", TypeChoice, "Business income goes on Schedule C with self-employment tax; other income goes on Schedule 1.").list(ListReportAsWork),
		ask("businessId", "Which business", TypeRef, "The business (Details, Self-employment) this income belongs to."),
		qualifiedTips("box 3").until(y2025),
		qualifiedOvertime("box 3").until(y2025),
	}
}

// qualifiedTips and qualifiedOvertime ask, on the 2025 Forms 1099-NEC,
// 1099-MISC and 1099-K, for the amounts that Schedule 1-A takes from them
// (2025 lines 5 and 14b); the 2026 forms print boxes for them.
func qualifiedTips(where string) Field {
	return ask("qualifiedTips", "Qualified tips included in "+where, TypeMoney,
		"Tips from a job on the IRS list of tipped jobs, for the 2025 tips deduction. Leave 0 if none.")
}

func qualifiedOvertime(where string) Field {
	return ask("qualifiedOvertime", "Qualified overtime pay included in "+where, TypeMoney,
		"Only the extra half of time-and-a-half pay that federal law requires, for the 2025 overtime deduction.")
}

func compositeFields() []Field {
	f := append(docBaseFields(), issuerFields("Payer's name", "Payer's TIN")...)
	return append(f,
		group("int", "Form 1099-INT part", "The interest section of the statement; leave it empty if there is none.", int1099Boxes()...),
		group("div", "Form 1099-DIV part", "The dividends section of the statement; leave it empty if there is none.", div1099Boxes()...),
		group("b", "Form 1099-B part", "The sales section of the statement; leave it empty if there is none.", b1099Boxes()...),
		group("da", "Form 1099-DA part", "The digital asset sales section; leave it empty if there is none.", da1099Boxes()...),
		group("r", "Form 1099-R part", "The retirement payout section; leave it empty if there is none.",
			append([]Field{ask("person", "Whose payout is this?", TypePerson,
				"A payout from an IRA or plan belongs to one person; a joint statement must say whose.")}, r1099Boxes()...)...),
		group("oid", "Form 1099-OID part", "The original issue discount section; leave it empty if there is none.", oid1099Boxes()...),
		group("misc", "Form 1099-MISC part", "The miscellaneous income section; leave it empty if there is none.", misc1099Boxes()...),
	)
}

// r1099Boxes are the boxes of a 1099-R and the questions about the money.
func r1099Boxes() []Field {
	return []Field{
		money("box1", "1", "Gross distribution", "The total paid out this year, including any rollover or Roth conversion."),
		money("box2a", "2a", "Taxable amount", "The taxed part, when the payer knows it. Often blank or the same as box 1 for an IRA."),
		box("taxableNotDetermined", "2b", "Taxable amount not determined", TypeCheck, "Checked when the payer could not work out the taxable part; SerieX asks one question."),
		box("totalDistribution", "2b", "Total distribution", TypeCheck, "Checked when the payout closed the account.").more(),
		money("box3", "3", "Capital gain (included in box 2a)", "For a lump sum from a plan; most people can ignore it.").more(),
		money("box4", "4", "Federal income tax withheld", "Tax already paid. Attach this copy to the return when there is an amount."),
		money("box5", "5", "Employee contributions/Designated Roth contributions or insurance premiums", "Your after-tax money in the payout; it is not taxed again.").until(y2025).more(),
		money("box5", "5", "Employee contrib./desig. Roth contrib. or insurance premiums", "Your after-tax money in the payout; it is not taxed again.").from(y2026).more(),
		money("box6", "6", "Net unrealized appreciation in employer's securities", "Growth in your employer's stock, taxed only when you sell it.").until(y2025).more(),
		money("box6", "6", "NUA in employer's securities", "Growth in your employer's stock, taxed only when you sell it.").from(y2026).more(),
		box("box7", "7", "Distribution code(s)", TypeCodes, "One or two codes that say what kind of payout this is, such as 7 for a normal payout.").list(List1099RBox7).limit(2).until(y2025),
		box("box7", "7a", "Dist. code(s)", TypeCodes, "One or two codes that say what kind of payout this is, such as 7 for a normal payout.").list(List1099RBox7).limit(2).from(y2026),
		box("iraSepSimple", "7", "IRA/SEP/SIMPLE", TypeCheck, "Checked for a payout from a traditional IRA, SEP or SIMPLE IRA.").until(y2025),
		box("iraSepSimple", "7b", "IRA/SEP/SIMPLE", TypeCheck, "Checked for a payout from a traditional IRA, SEP or SIMPLE IRA.").from(y2026),
		box("trumpAccount", "7c", "Trump account", TypeCheck, "Checked for a payout from a Trump account.").from(y2026).more(),
		money("box7d", "7d", "Earnings on excess contrib.", "Earnings on excess Trump account contributions; taxed at 100%.").from(y2026).more(),
		money("box8", "8", "Other", "The value of an annuity contract you received; it is not taxed now.").until(y2025).more(),
		money("box8", "8a", "Other", "The value of an annuity contract you received; it is not taxed now.").from(y2026).more(),
		box("box8Percent", "8", "Other (percentage)", TypePercent, "Your share of the annuity contract, when it went to more than one person.").until(y2025).more(),
		box("box8Percent", "8b", "Percentage of annuity contract", TypePercent, "Your share of the annuity contract, when it went to more than one person.").from(y2026).more(),
		box("box9a", "9a", "Your percentage of total distribution", TypePercent, "Your share, when a total distribution went to more than one person.").until(y2025).more(),
		box("box9a", "9a", "Percentage of total dist.", TypePercent, "Your share, when a total distribution went to more than one person.").from(y2026).more(),
		money("box9b", "9b", "Total employee contributions", "Your total after-tax money in a pension, used to work out the taxed part.").until(y2025).more(),
		money("box9b", "9b", "Total employee contrib.", "Your total after-tax money in a pension, used to work out the taxed part.").from(y2026).more(),
		money("box10", "10", "Amount allocable to IRR within 5 years", "Part of an in-plan Roth rollover; Form 5329 may apply.").more(),
		box("box11", "11", "1st year of desig. Roth contrib.", TypeYear, "The first year money went into the Roth account.").more(),
		box("fatca", "12", "FATCA filing requirement", TypeCheck, "Checked when the payer reports a foreign account; you may need Form 8938.").more(),
		box("box13", "13", "Date of payment", TypeDate, "Only for death benefits under section 6050Y.").more(),
		stateTaxIncomeRows("14", "15", "16", "State distribution"),
		boxRows("locals", "17-19", "Local information", "Local income tax taken out of the payout.", 2,
			money("tax", "17", "Local tax withheld", "Local income tax taken out."),
			box("locality", "18", "Name of locality", TypeText, "The city or county.").limit(40),
			money("income", "19", "Local distribution", "The part of the payout the locality taxes."),
		).more(),
		ask("rolledOver", "Amount rolled over within 60 days", TypeMoney, "Money you put back into an IRA or plan within 60 days. It is not taxed."),
		ask("qcd", "Amount given straight to charity (qualified charitable distribution)", TypeMoney, "From an IRA at age 70½ or older, paid directly to a charity. It is not taxed."),
		ask("convertedToRoth", "Amount converted to a Roth IRA", TypeMoney, "Moved from a traditional IRA into a Roth IRA. It is taxed now, except any after-tax money."),
		ask("psoPremiums", "Health or long-term care insurance premiums paid from this payout for a retired public safety officer", TypeMoney,
			"From a government plan, paid straight to the insurer: up to $3,000 is not taxed (Form 1040 \"PSO\").").more(),
		ask("afterTaxMoney", "Did you ever put money into a traditional IRA that you didn't deduct (after-tax money)?", TypeChoice, "After-tax money is not taxed again when it comes out (Form 8606).").list(ListAfterTaxMoney),
		ask("exceptionCode", "Exception to the extra 10% tax on early payouts", TypeChoice, "Only for a payout before age 59½ that an exception covers (Form 5329).").list(List5329Exceptions),
		ask("exceptionAmount", "Amount the exception covers", TypeMoney, "The part of the payout the exception applies to."),
	}
}

// da1099Boxes are the boxes of a 1099-DA (each row is one form), alone or
// inside a composite statement.
func da1099Boxes() []Field {
	return []Field{
		boxRows("sales", "1a-12b", "Sales", "One row per Form 1099-DA, or one row per category with the totals from the statement.", maxSales,
			box("form8949Box", "", "Applicable checkbox on Form 8949", TypeCode, "The Form 8949 box the broker says this sale belongs in (G to L for digital assets).").list(ListForm8949BoxesDA),
			box("assetCode", "1a", "Code for digital asset", TypeText, "The asset's identifier code, when the broker shows one.").limit(20).more(),
			box("assetName", "1b", "Name of digital asset", TypeText, "Such as Bitcoin or the stablecoin's name.").limit(100),
			box("units", "1c", "Number of units", TypeText, "As printed; fractions of a unit are common.").limit(40),
			box("dateAcquired", "1d", "Date acquired", TypeSaleDate, "When you got it; \"various\" for units bought on different dates."),
			box("dateSold", "1e", "Date sold or disposed", TypeSaleDate, "The date of the sale."),
			money("proceeds", "1f", "Proceeds", "What you got for it."),
			money("costBasis", "1g", "Cost or other basis", "What you paid. Type it yourself if the broker left it blank."),
			money("accruedMarketDiscount", "1h", "Accrued market discount", "Rare for digital assets.").more(),
			money("washSaleLossDisallowed", "1i", "Wash sales loss disallowed", "A loss you can't take now because of a repurchase.").until(y2025).more(),
			money("washSaleLossDisallowed", "1i", "Wash sale loss disallowed", "A loss you can't take now because of a repurchase.").from(y2026).more(),
			box("basisReported", "2", "Check if basis reported to IRS", TypeCheck, "Checked when the broker reported your cost to the IRS. It decides the Form 8949 box."),
			box("proceedsReported", "3a", "Reported to IRS: Gross proceeds / Net proceeds", TypeChoice, "How the proceeds were reported.").list(ListProceedsReported).more(),
			box("qof", "3b", "Check if proceeds from: QOF", TypeCheck, "A sale of a qualified opportunity fund investment.").more(),
			money("federalTaxWithheld", "4", "Federal income tax withheld", "Backup withholding: tax already paid.").more(),
			box("lossNotAllowed", "5", "Check if loss is not allowed based on amount in 1f", TypeCheck, "A loss can't be taken on these proceeds.").more(),
			box("term", "6", "Gain or loss: Short-term / Long-term / Ordinary", TypeChoice, "Short term: held one year or less. Long term: more than one year.").list(ListSaleTerms),
			box("cashOnly", "7", "Check if 1f is only cash", TypeCheck, "The proceeds were cash, not other digital assets or services.").more(),
			box("customerInfo", "8", "Check if broker relied on customer-provided acquisition information", TypeCheck, "The cost came from information you gave the broker.").more(),
			box("noncovered", "9", "Check if digital asset is a noncovered security", TypeCheck, "The broker did not have to report your cost to the IRS.").more(),
			box("aggregate", "11a", "Check if gross proceeds reported in 1f is an aggregate amount for:", TypeChoice, "Qualifying stablecoins or specified NFTs, reported as one total.").list(ListAggregate1099DA).more(),
			box("aggregateTransactions", "11b", "If 11a checked, number of transactions", TypeCount, "How many sales the total in box 1f covers.").more(),
			money("nftFirstSales", "11c", "For aggregate reporting of specified NFTs, aggregate gross proceeds reported in 1f that are attributable to first sales by creator or minter", "Proceeds from first sales of NFTs you created or minted.").until(y2025).more(),
			money("nftFirstSales", "11c", "Aggregate gross proceeds of specified NFTs attributable to first sales by a creator or minter", "Proceeds from first sales of NFTs you created or minted.").from(y2026).more(),
			box("unitsTransferredIn", "12a", "Number of units transferred in", TypeText, "Units moved into the account from elsewhere.").limit(40).more(),
			box("transferInDate", "12b", "If transferred in, provide transfer-in date", TypeDate, "When they were moved in.").more(),
			ask("summary", "Total of several sales", TypeCheck, "This row is a total from the statement, not one sale."),
			ask("adjustmentCodes", "Adjustment codes (Form 8949 column (f))", TypeText, "Only for your own corrections.").limit(10).more(),
			ask("adjustment", "Adjustment amount (Form 8949 column (g))", TypeMoney, "The amount of your own correction; a negative amount lowers the gain.").signed().more(),
		),
		ask("statementProceeds", "Total proceeds on the statement", TypeMoney, "Typed once, to check that the rows add up to the statement."),
		ask("statementCostBasis", "Total cost on the statement", TypeMoney, "Typed once, to check that the rows add up to the statement."),
		stateTaxRows("14", "State name", "15", "State identification no.", "16", "State tax withheld"),
	}
}

func oid1099Boxes() []Field {
	return []Field{
		money("box1", "1", "Original issue discount for the year", "Interest that built up this year on a bond bought below face value. The amount to report can differ; see the form's instructions."),
		money("box2", "2", "Other periodic interest", "Other interest paid on the bond."),
		money("box3", "3", "Early withdrawal penalty", "Subtracted from your income.").more(),
		money("box4", "4", "Federal income tax withheld", "Backup withholding: tax already paid."),
		money("box5", "5", "Market discount", "Discount you chose to include in income as it builds up.").more(),
		money("box6", "6", "Acquisition premium", "It lowers the discount that is taxed.").more(),
		box("box7", "7", "Description", TypeText, "The bond or CD.").limit(100).more(),
		money("box8", "8", "Original issue discount on U.S. Treasury obligations", "Taxed federally but not by states."),
		money("box9", "9", "Investment expenses", "Your share of a single-class REMIC's expenses; not deductible.").more(),
		money("box10", "10", "Bond premium", "It lowers the interest that is taxed.").more(),
		money("box11", "11", "Tax-exempt OID", "Discount on tax-exempt bonds; not taxed federally."),
		box("fatca", "", "FATCA filing requirement", TypeCheck, "Checked when the payer reports a foreign account; you may need Form 8938.").more(),
		stateTaxRows("12", "State", "13", "State identification no.", "14", "State tax withheld"),
	}
}

func w2gFields() []Field {
	// Form W-2G has no account number box.
	f := append(docBaseFields(), issuerFieldsWith("Payer's name", "Payer's TIN", "", "CORRECTED (if checked)")...)
	return append(f,
		money("box1", "1", "Reportable winnings", "Gambling winnings; taxed as other income."),
		box("box2", "2", "Date won", TypeDate, "The day of the win."),
		box("box3", "3", "Type of wager", TypeText, "Such as slot machine, lottery or race.").limit(40),
		money("box4", "4", "Federal income tax withheld", "Tax already paid. Attach this copy to the return when there is an amount."),
		money("box7", "7", "Winnings from identical wagers", "Winnings from identical wagers included in box 1.").more(),
		box("state", "13", "State", TypeState, "Two-letter state code (box \"State/Payer's state identification no.\").").more(),
		box("stateId", "13", "Payer's state identification no.", TypeText, "The payer's number with the state.").limit(30).more(),
		money("box14", "14", "State winnings", "Winnings the state taxes.").more(),
		money("box15", "15", "State income tax withheld", "State tax taken out; deductible if you itemize.").more(),
		money("box16", "16", "Local winnings", "Winnings the locality taxes.").more(),
		money("box17", "17", "Local income tax withheld", "Local tax taken out; deductible if you itemize.").more(),
		box("box18", "18", "Name of locality", TypeText, "The city or county.").limit(40).more(),
	)
}

func vli1098Fields() []Field {
	f := append(docBaseFields(), issuerFields("Recipient's/Lender's name", "Recipient's/Lender's TIN")...)
	return append(f,
		// 2025: the lender's own statement, with no box numbers
		ask("box1", "Interest paid on the car loan in {year}", TypeMoney, "From the lender's statement.").until(y2025),
		ask("box2d", "Vehicle identification number (VIN)", TypeVIN, "17 characters, on the statement, the registration or the dashboard.").until(y2025),
		ask("box3a", "Date the loan was taken out", TypeDate, "Only loans taken out after December 31, 2024 count.").until(y2025),
		ask("originalUse", "Was the car new, with its original use starting with you?", TypeYesNo, "Used cars don't qualify.").until(y2025),
		ask("assembledInUs", "Was its final assembly in the United States?", TypeYesNo, "Shown on the window sticker or by the VIN.").until(y2025),
		// 2026 on: Form 1098-VLI
		money("box1", "1", "Vehicle loan interest received by lender", "Interest you paid this year; deductible within limits, whether or not you itemize.").from(y2026),
		box("box2a", "2a", "Year", TypeYear, "The car's model year.").from(y2026).more(),
		box("box2b", "2b", "Make", TypeText, "The car's make.").limit(40).from(y2026).more(),
		box("box2c", "2c", "Model", TypeText, "The car's model.").limit(40).from(y2026).more(),
		box("box2d", "2d", "VIN", TypeVIN, "The vehicle identification number; the return needs it.").from(y2026),
		box("box3a", "3a", "Loan origination date", TypeDate, "When the loan started.").from(y2026),
		box("box3b", "3b", "Loan acquisition date", TypeDate, "Shown when the lender bought the loan from another lender.").from(y2026).more(),
		money("box4", "4", "Outstanding principal", "The loan balance.").from(y2026).more(),
		money("box5", "5", "Refund of overpaid interest", "Interest the lender gave back.").from(y2026).more(),
		box("box6", "6", "Check if original use of the vehicle began with the payer of record", TypeCheck, "Checked for a new car; used cars don't qualify.").from(y2026),
		box("box7", "7", "Check if final assembly of the vehicle occurred within the United States", TypeCheck, "Only cars assembled in the United States qualify.").from(y2026),
		ask("businessInterest", "Part deducted as a business expense", TypeMoney, "Interest on Schedule C can't be deducted twice."),
		ask("personalUse", "Was the car used for personal purposes more than half the time?", TypeYesNo, "A car used mainly for business doesn't qualify."),
	)
}

func notCoveredFields() []Field {
	return append(docBaseFields(),
		ask("form", "Which form", TypeChoice, "The form's name is printed on it, often in a corner.").list(ListNotCoveredForms),
		ask("formName", "Name of the form", TypeText, "Only for another form: its name as printed.").limit(60),
		ask("issuerName", "Who sent it", TypeText, "The payer, company or agency.").limit(100),
	)
}

func nec1099Fields() []Field {
	f := append(docBaseFields(), issuerFields("Payer's name", "Payer's TIN")...)
	return append(f,
		money("box1", "1", "Nonemployee compensation", "Pay for work as a contractor, not as an employee.").until(y2025),
		money("box1", "1a", "Nonemployee compensation", "Pay for work as a contractor, not as an employee.").from(y2026),
		money("box1b", "1b", "Cash tips", "Tips included in box 1a; used for the deduction for qualified tips.").from(y2026),
		tipCodes("box1c", "1c", "TTOC").from(y2026),
		money("box1d", "1d", "Overtime compensation", "Qualified overtime pay included in box 1a; used for the overtime deduction.").from(y2026),
		box("box2", "2", "Payer made direct sales totaling $5,000 or more of consumer products to recipient for resale", TypeCheck, "Income from reselling these products goes on Schedule C.").more(),
		money("box3", "3", "Excess golden parachute payments", "Subject to a 20% extra tax.").more(),
		money("box4", "4", "Federal income tax withheld", "Backup withholding: tax already paid."),
		stateTaxIncomeRows("5", "6", "7", "State income"),
		ask("reportAs", "Is this pay for work you do on your own (a business)?", TypeChoice, "Business income goes on Schedule C with self-employment tax; a one-time payment is other income.").list(ListReportAsWork),
		ask("businessId", "Which business", TypeRef, "The business (Details, Self-employment) this income belongs to."),
		qualifiedTips("box 1").until(y2025),
		qualifiedOvertime("box 1").until(y2025),
	)
}

func g1099Fields() []Field {
	f := append(docBaseFields(), issuerFields("Payer's name", "Payer's TIN")...)
	return append(f,
		money("box1", "1", "Unemployment compensation", "Unemployment benefits; taxed federally."),
		money("box2", "2", "State or local income tax refunds, credits, or offsets", "Taxed only if you itemized last year and the deduction lowered your tax."),
		box("box3", "3", "Box 2 amount is for tax year", TypeYear, "The year the refund in box 2 is for."),
		money("box4", "4", "Federal income tax withheld", "Tax taken out of unemployment benefits."),
		money("box5", "5", "RTAA payments", "Reemployment trade adjustment assistance payments; taxable.").more(),
		money("box6", "6", "Taxable grants", "Government grants that are taxable.").more(),
		money("box7", "7", "Agriculture payments", "Farm program payments; farm income is not covered in this version.").more(),
		box("box8", "8", "If checked, box 2 is trade or business income", TypeCheck, "The refund belongs on Schedule C, not Schedule 1.").more(),
		money("box9", "9", "Market gain", "Gain on a commodity loan repayment.").more(),
		money("box10", "10", "Family leave benefits", "Paid family leave benefits from a state program.").from(y2026).more(),
		boxRows("states", "10a-11", "State information", "State income tax withheld can be deducted if you itemize.", 2,
			box("state", "10a", "State", TypeState, "Two-letter state code."),
			box("stateId", "10b", "State identification no.", TypeText, "The payer's number with the state.").limit(30),
			money("tax", "11", "State income tax withheld", "State income tax taken out."),
		).until(y2025),
		boxRows("states", "11a-12", "State information", "State income tax withheld can be deducted if you itemize.", 2,
			box("state", "11a", "State", TypeState, "Two-letter state code."),
			box("stateId", "11b", "State identification no.", TypeText, "The payer's number with the state.").limit(30),
			money("tax", "12", "State income tax withheld", "State income tax taken out."),
		).from(y2026),
		ask("unemploymentRepaid", "Unemployment you paid back in {year}", TypeMoney, "Benefits received and repaid in the same year; they are subtracted."),
	)
}

// ssa1099Fields: the box labels are printed in title case on Form SSA-1099
// (Publication 915, 2025).
func ssa1099Fields() []Field {
	return append(docBaseFields(),
		money("box3", "3", "Benefits Paid in {year}", "Social Security benefits paid to you this year."),
		money("box4", "4", "Benefits Repaid to SSA in {year}", "Benefits you paid back this year."),
		money("box5", "5", "Net Benefits for {year} (Box 3 minus Box 4)", "Where the taxable benefits worksheet starts; up to 85% of it may be taxed.").signed(),
		money("box6", "6", "Voluntary Federal Income Tax Withheld", "Tax you asked Social Security to take out."),
		// The lines under "Description of amount in box 3" vary from person to
		// person, so these are SerieX entries rather than fixed boxes.
		ask("medicarePartB", "Medicare Part B premiums deducted from your benefits", TypeMoney, "Listed under \"Description of amount in box 3\". A medical expense if you itemize."),
		ask("medicarePartC", "Medicare Part C (Medicare Advantage) premiums deducted from your benefits", TypeMoney, "Listed under \"Description of amount in box 3\". A medical expense if you itemize.").more(),
		ask("medicarePartD", "Medicare Part D (prescription drug) premiums deducted from your benefits", TypeMoney, "Listed under \"Description of amount in box 3\". A medical expense if you itemize."),
	)
}

func f1098Fields() []Field {
	f := append(docBaseFields(), issuerFields("Recipient's/Lender's name", "Recipient's/Lender's TIN")...)
	return append(f,
		money("box1", "1", "Mortgage interest received from payer(s)/borrower(s)", "Interest you paid on the loan this year; deductible if you itemize, within limits."),
		money("box2", "2", "Outstanding mortgage principal", "The loan balance; used for the limit on deductible mortgage debt."),
		box("box3", "3", "Mortgage origination date", TypeDate, "When the loan started. Loans from before December 16, 2017 have a higher limit."),
		money("box4", "4", "Refund of overpaid interest", "Interest the lender gave back; taxable if you deducted it in an earlier year.").more(),
		money("box5", "5", "Mortgage insurance premiums", "Deductible in some years if you itemize; SerieX applies the rule of the year."),
		money("box6", "6", "Points paid on purchase of principal residence", "Points paid to get the loan when you bought your main home; usually deductible this year."),
		box("box7", "7", "If address of property securing mortgage is the same as PAYER'S/BORROWER'S address, the box is checked, or the address or description is entered in box 8.", TypeCheck,
			"Checked when the home that secures the loan is at your mailing address.").more(),
		box("box8", "8", "Address or description of property securing mortgage", TypeText, "The home that secures the loan.").limit(120).more(),
		box("box9", "9", "Number of properties securing the mortgage", TypeCount, "Shown when more than one property secures the loan.").limit(100).more(),
		box("box10", "10", "Other", TypeText, "Other details from the lender, such as property tax paid from your escrow account.").limit(200).more(),
		ask("propertyTax", "Real estate taxes shown in box 10", TypeMoney, "Property tax the lender paid from your escrow account, if box 10 shows it."),
		box("box11", "11", "Mortgage acquisition date", TypeDate, "Shown when the lender bought the loan from another lender.").more(),
		ask("homeType", "Which property secures this loan?", TypeChoice, "Interest on a main home and one second home can be deducted.").list(ListHomeTypes),
		ask("usedForHome", "Was all of this loan used to buy, build or improve the home?", TypeYesNo, "Interest on money used for other things, such as paying off cards, is not deductible."),
		ask("averageBalance", "Average balance of the loan during the year", TypeMoney,
			"Only when your home loans are over the limit ($750,000 for loans from after Dec. 15, 2017); Pub. 936 shows how to work it out.").more(),
	)
}

func f1098TFields() []Field {
	f := append(docBaseFields(), issuerFieldsWith("Filer's name", "Filer's employer identification no.", "Service Provider/Acct. No. (see instr.)", "CORRECTED")...)
	return append(f,
		money("box1", "1", "Payments received for qualified tuition and related expenses", "Tuition and required fees the school received this year."),
		money("box4", "4", "Adjustments made for a prior year", "A change to last year's payments; it may change last year's credit.").more(),
		money("box5", "5", "Scholarships or grants", "Scholarships and grants that paid for school; they lower the expenses that count."),
		money("box6", "6", "Adjustments to scholarships or grants for a prior year", "A change to last year's scholarships.").more(),
		box("box7", "7", "Checked if the amount in box 1 includes amounts for an academic period beginning January–March {next}", TypeCheck, "Part of box 1 is for next year's first term."),
		box("box8", "8", "Checked if at least half-time student", TypeCheck, "Needed for the American opportunity credit."),
		box("box9", "9", "Checked if a graduate student", TypeCheck, "Graduate study counts for the lifetime learning credit."),
		money("box10", "10", "Ins. contract reimb./refund", "Tuition refunds from an insurer; they lower the expenses that count.").more(),
	)
}

func sa1099Fields() []Field {
	f := append(docBaseFields(), issuerFields("Trustee's/Payer's name", "Payer's TIN")...)
	return append(f,
		money("box1", "1", "Gross distribution", "Money taken out of the account this year."),
		money("box2", "2", "Earnings on excess cont.", "Earnings on contributions over the limit that were taken back out.").more(),
		box("box3", "3", "Distribution code", TypeCode, "1 means a normal payout.").list(List1099SABox3),
		money("box4", "4", "FMV on date of death", "The account's value when the account holder died.").more(),
		box("accountType", "5", "HSA / Archer MSA / MA MSA", TypeChoice, "The kind of account.").list(ListAccountTypesHSA),
		ask("allMedical", "Was all of it used for medical costs?", TypeYesNo, "Money spent on qualified medical costs is not taxed."),
		ask("medicalAmount", "Amount used for medical costs", TypeMoney, "Only when not all of it was."),
		ask("rolledOver", "Amount rolled over to another HSA", TypeMoney, "Money moved to another HSA within 60 days; it is not taxed."),
	)
}

func sa5498Fields() []Field {
	f := append(docBaseFields(), issuerFields("Trustee's name", "Trustee's TIN")...)
	return append(f,
		money("box1", "1", "Employee's or self-employed person's Archer MSA contributions made in {year} and {next} for {year}", "Archer MSA contributions you made.").until(y2025).more(),
		money("box1", "1", "Employee's or self-employed person's Archer MSA contributions made in the calendar year and the subsequent year for the calendar year", "Archer MSA contributions you made.").from(y2026).more(),
		money("box2", "2", "Total contributions made in {year}", "All money put into the HSA during the year, including through payroll.").until(y2025),
		money("box2", "2", "Total contributions made in the calendar year", "All money put into the HSA during the year, including through payroll.").from(y2026),
		money("box3", "3", "Total HSA or Archer MSA contributions made in {next} for {year}", "Money put in by the April deadline for this year.").until(y2025),
		money("box3", "3", "Total HSA or Archer MSA contributions made in the subsequent year for the calendar year", "Money put in by the April deadline for this year.").from(y2026),
		money("box4", "4", "Rollover contributions", "Money moved in from another HSA or Archer MSA.").more(),
		money("box5", "5", "Fair market value of HSA, Archer MSA, or MA MSA", "The account's value at the end of the year."),
		box("accountType", "6", "HSA / Archer MSA / MA MSA", TypeChoice, "The kind of account.").list(ListAccountTypesHSA),
	)
}

func k1099Fields() []Field {
	f := append(docBaseFields(), issuerFields("Filer's name", "Filer's TIN")...)
	months := []string{"January", "February", "March", "April", "May", "June", "July", "August", "September", "October", "November", "December"}
	f = append(f,
		box("pseName", "", "PSE's name and telephone number", TypeText, "The payment company behind the filer, when there is one.").limit(100).more(),
		box("filerType", "", "Check to indicate if FILER is a (an):", TypeChoice, "The kind of company that sent the form.").list(ListFilerTypes1099K).more(),
		box("transactionType", "", "Check to indicate transactions reported are:", TypeChoice, "Card payments or payments through an app or marketplace.").list(ListTransactions1099K).more(),
		money("box1a", "1a", "Gross amount of payment card/third party network transactions", "Total payments before fees and refunds. Not all of it is income."),
		money("box1b", "1b", "Card Not Present transactions", "The part paid online or by phone.").more(),
		money("box1c", "1c", "Cash tips", "Tips included in box 1a; used for the deduction for qualified tips.").from(y2026),
		tipCodes("box1d", "1d", "TTOC").from(y2026),
		box("box2", "2", "Merchant category code", TypeMCC, "A 4-digit code for the kind of business.").more(),
		box("box3", "3", "Number of payment transactions", TypeCount, "How many payments, not counting refunds.").more(),
		money("box4", "4", "Federal income tax withheld", "Backup withholding: tax already paid."),
	)
	for i, m := range months {
		f = append(f, money("box5"+string(rune('a'+i)), "5"+string(rune('a'+i)), m, "Payments in "+m+".").more())
	}
	return append(f,
		boxRows("states", "6-8", "State information", "State income tax withheld can be deducted if you itemize.", 2,
			box("state", "6", "State", TypeState, "Two-letter state code."),
			box("stateId", "7", "State identification no.", TypeText, "The filer's number with the state.").limit(30),
			money("tax", "8", "State income tax withheld", "State income tax taken out."),
		).until(y2025),
		boxRows("states", "6-8", "State information", "State income tax withheld can be deducted if you itemize.", 2,
			money("tax", "6", "State income tax withheld", "State income tax taken out."),
			box("stateId", "7", "State identification no.", TypeText, "The filer's number with the state.").limit(30),
			box("state", "8", "State", TypeState, "Two-letter state code."),
		).from(y2026),
		ask("reportAs", "What is this money?", TypeChoice, "Business income goes on Schedule C; personal items sold at a loss are not income.").list(ListReportAs1099K),
		ask("businessId", "Which business", TypeRef, "The business (Details, Self-employment) this income belongs to."),
		qualifiedTips("box 1a").until(y2025),
	)
}

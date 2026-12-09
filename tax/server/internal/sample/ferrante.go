package sample

import "seriextax/internal/model"

// The Ferrante household of the final screen design (final-ux): Portland,
// Oregon, a joint return. Harold (62) works at Brightline Logistics; Maria
// (60) teaches at Lakeview School District; Leo (19) is a full-time student;
// Sofia (15). The 2026 return shows the papers as if they were in, except
// Harold's W-2, which is still an estimate from his October pay stub. 2025 is
// "Last year in 8 numbers" from a return filed elsewhere.
//
// Every amount is from the design's pictures (final-ux 3.3 to 3.7, 4.3, 8.4)
// or, where the design shows only a total, a part chosen so the total is the
// design's: each is noted. Amounts are cents written as dollars_cents, so
// 12_847_63 is $12,847.63.

// Name is the sample household's name.
const Name = "Ferrante household"

// The tax years of the sample.
const (
	Year     = 2026 // the return
	LastYear = 2025 // "Last year in 8 numbers"
)

// Dependent ids (people section).
const (
	leo   = "leo"
	sofia = "sofia"
)

func yes() *bool { t := true; return &t }
func no() *bool  { f := false; return &f }

// paper is a document typed from its paper form.
func paper() model.DocBase { return model.DocBase{Status: model.StatusPaper, Origin: "typed"} }

func people() model.People {
	return model.People{
		// 62 on Nov 1, 2026: the 401(k) catch-up for ages 60 to 63 (final-ux 3.7).
		Taxpayer: model.Person{FirstName: "Harold", LastName: "Ferrante", BirthDate: "1964-03-12", IDKind: "ssn"},
		// 60 on Nov 1, 2026; 55 or older, so her HSA takes the $1,000 catch-up.
		Spouse: &model.Person{FirstName: "Maria", LastName: "Ferrante", BirthDate: "1966-07-20", IDKind: "ssn"},
		Dependents: []model.Dependent{
			// 19 and a full-time student: a qualifying child, too old for the
			// child tax credit, so the $500 credit for other dependents.
			{ID: leo, Person: model.Person{FirstName: "Leo", LastName: "Ferrante", BirthDate: "2007-05-02", IDKind: "ssn"},
				Relationship: "son", Citizenship: "usCitizen"},
			// 15: the $2,200 child tax credit.
			{ID: sofia, Person: model.Person{FirstName: "Sofia", LastName: "Ferrante", BirthDate: "2011-09-15", IDKind: "ssn"},
				Relationship: "daughter", Citizenship: "usCitizen"},
		},
	}
}

// profile: people and filing status, the questions on the form and the
// choices on the return (final-ux 3.2, 3.5).
func profile() model.Profile {
	return model.Profile{
		Married:      yes(),
		FilingStatus: "mfj",
		Address:      model.Address{Street: "418 Alder Lane", City: "Portland", State: "OR", ZIP: "97214"},
		// Occupations as the Save final copy dialog shows them (final-ux 3.8).
		You:    model.FilerYear{Occupation: "Logistics manager", USStatus: yes()},
		Spouse: model.FilerYear{Occupation: "Teacher", USStatus: yes()},
		Dependents: []model.DependentYear{
			{Person: leo, MonthsLivedWithYou: 12, LivedInUS: true, Student: true, YouProvidedSupport: yes()},
			{Person: sofia, MonthsLivedWithYou: 12, LivedInUS: true, YouProvidedSupport: yes()},
		},
		DigitalAssets:   no(),
		MainHomeInUS:    yes(),
		ForeignAccounts: no(), // Schedule B Part III: interest and dividends are over $1,500
		ForeignTrust:    no(),
		Deduction:       "auto",
		Refund:          model.RefundChoice{Method: "deposit"},
		Designee:        model.Designee{Allow: no()},
		// "What happened in 2026?" as checked on interview page 3 (final-ux 3.2).
		LifeEvents: []string{"employer", "bankBrokerage", "soldInvestments", "retirementPayout", "hsa", "mortgage", "college", "charity"},
	}
}

// adjustments: Maria's educator costs, Schedule 1 line 11 ("Educator costs 350").
func adjustments() model.Adjustments {
	return model.Adjustments{Educator: []model.PersonAmount{{Person: model.PersonSpouse, Amount: 350_00}}}
}

// charity: the three gifts of final-ux 3.5. Cash $1,700 goes on line 12f; the
// $350 of clothes counts only when itemizing.
func charity() model.Charity {
	return model.Charity{Gifts: []model.Gift{
		{ID: "st-jude", Organization: "St. Jude's", Date: "2026-03-14", Kind: "cash", Amount: 1_200_00, PaidBy: model.OwnerJoint},
		{ID: "food-bank", Organization: "Food bank", Date: "2026-09-28", Kind: "cash", Amount: 500_00, PaidBy: model.OwnerJoint},
		{ID: "goodwill", Organization: "Goodwill", Date: "2026-06-02", Kind: "items", Amount: 350_00,
			Description: "Clothes, good condition", HowAcquired: "purchase", ValueMethod: "Thrift shop value", PaidBy: model.OwnerJoint},
	}}
}

// hsa: Maria's health savings account, family coverage all year, $6,000 put in
// directly (Schedule 1 line 13, "Health savings 6,000"). It is Maria's account:
// final-ux 6 S04 offers to add the rest "through Maria's payroll", and the room
// left, $3,750, is the $8,750 family limit plus one $1,000 catch-up less $6,000.
func hsa() model.HSA {
	family := make([]string, 12)
	for i := range family {
		family[i] = "family"
	}
	return model.HSA{People: []model.HSAPerson{{
		Person:        model.PersonSpouse,
		Coverage:      family,
		Contributions: []model.Contribution{{Date: "2026-04-10", Amount: 6_000_00}},
	}}}
}

// education: Leo at State University. The education credits don't apply at
// this income (final-ux 5 C03), but the facts are answered.
func education() model.Education {
	return model.Education{Students: []model.Student{{
		Person: leo,
		Institutions: []model.Institution{{Name: "State University", Address: "100 College Avenue, Salem, OR 97301",
			EIN: "93-6000123", Received1098T: yes(), Received1098TBox7PriorYear: no()}},
		AOTCClaimedFourYears:    no(),
		HalfTime:                yes(),
		CompletedFirstFourYears: no(),
		FelonyDrugConviction:    no(),
		Credit:                  "auto",
	}}}
}

// lastYear is "Last year in 8 numbers" for 2025, saved in the 2026 "prior"
// section (the design shows no 2025 amounts; these are the key numbers of a
// 2025 return made of the Ferrantes' 2025 papers: Harold's W-2 box 1 $146,300
// and box 3 $158,400 of final-ux 3.4 and 3.7, Maria's W-2 box 1 $60,420,
// interest $2,780, dividends $12,160 of which $10,510 qualified, gains $5,372,
// HSA $5,600, educator costs $300, the $31,500 standard deduction and $2,700
// of child credits; the test figures that return to check them):
//  1. adjusted gross income $221,132;
//  2. total tax $27,735;
//  3. refund applied to 2026: none (the estimates section stays empty);
//  4. and 5. capital losses carried over: none, short or long term;
//  6. gifts to charity carried over: none;
//  7. "Did you itemize, and deduct state income tax?" No;
//  8. after-tax money in traditional IRAs (Form 8606 line 14): left blank, so
//     Maria's IRA payout keeps its open question (final-ux 3.6 D4).
func lastYear() model.Prior {
	return model.Prior{
		AGI:            221_132_00,
		TotalTax:       27_735_00,
		FullYearReturn: yes(),
		Itemized:       no(),
	}
}

// planning: the facts only plans use (final-ux 3.5 "Planning details", 3.7, 6).
func planning() model.Planning {
	return model.Planning{
		// 0 keeps the default $1,000 a paycheck ("Keep at least per paycheck 1,000").
		TakeHomeFloor: 0,
		// "Sell investments that lost value": up to $18,400 of losses, short and
		// long term apart (3.7: "Losses [11,922] 0 ... 18,400").
		Investments: []model.Holding{
			{ID: "intl-index", Account: "Meridian joint account", Description: "Total International Index Fund", Term: "long", Value: 41_200_00, CostBasis: 49_800_00},
			{ID: "emerging", Account: "Meridian joint account", Description: "Emerging Markets Fund", Term: "long", Value: 12_300_00, CostBasis: 18_100_00},
			{ID: "clean-energy", Account: "Meridian joint account", Description: "Clean Energy ETF", Term: "short", Value: 6_900_00, CostBasis: 10_900_00},
			{ID: "sp500", Account: "Meridian joint account", Description: "S&P 500 Index Fund", Term: "long", Value: 88_500_00, CostBasis: 52_300_00},
		},
		// Maria's traditional IRA, for the Roth conversion card ("$20,000").
		RetirementBalances: []model.AccountBalance{
			{Person: model.PersonSpouse, Kind: "traditionalIra", Balance: 64_500_00},
			{Person: model.PersonTaxpayer, Kind: "workplacePlan", Balance: 412_000_00},
			{Person: model.PersonSpouse, Kind: "workplacePlan", Balance: 186_000_00},
		},
		// Last year's W-2 box 3 from each employer: Harold's $158,400 is over
		// $150,000, so his catch-up must be Roth money (3.7, finding R02).
		PriorSocialSecurityWages: []model.PriorWages{
			{Person: model.PersonTaxpayer, Employer: "Brightline Logistics", EmployerEIN: "12-3456789", Amount: 158_400_00},
			{Person: model.PersonSpouse, Employer: "Lakeview School District", EmployerEIN: "93-1234567", Amount: 64_420_00},
		},
		// "Gifts you plan anyway, each year 1,700" (final-ux 7).
		PlannedGifts: 1_700_00,
		// "Pay the rest of the property tax bill now ... $2,800 (bill issued)" (8.3).
		UnpaidBills: []model.Bill{{Kind: "propertyTax", Description: "Rest of the 2026-27 property tax bill", Amount: 2_800_00, DueDate: "2027-02-15"}},
	}
}

// review: the topic marks of the Details step (final-ux 3.5). Medical costs is
// the one topic not started ("② Details 1 left").
func review() model.Review {
	return model.Review{Topics: map[string]string{
		"people": "done", "questions": "done", "lastYear": "done",
		"selfEmployment": "notApplicable", "tipsOvertime": "notApplicable", "otherIncome": "notApplicable",
		"estimates": "notApplicable",
		"charity":   "done", "retirementHealth": "done", "educator": "done",
		"stateLocalTaxes": "notApplicable", "mortgage": "notApplicable", "carLoan": "notApplicable",
		"childCare": "notApplicable", "education": "done",
		"planning": "done", "choices": "done",
	}}
}

// section is one year section to save.
type section struct {
	name string
	body any
}

// sections2026 are the 2026 sections in the order they are saved. The profile
// comes first: the pay stub estimate reads the filing status.
func sections2026() []section {
	return []section{
		{model.SectionProfile, profile()},
		{model.SectionAdjustments, adjustments()},
		{model.SectionCharity, charity()},
		{model.SectionHSA, hsa()},
		{model.SectionEducation, education()},
		{model.SectionPrior, lastYear()},
		{model.SectionPlanning, planning()},
		{model.SectionReview, review()},
	}
}

// document is one 2026 document to save.
type document struct {
	key   string // the sample's own name for it
	kind  string
	label string
	owner string
	body  any
}

// Harold's W-2 is saved with its employer boxes, then estimated from his pay
// stub through the pay stub route (dialog D3, "Use this estimate"), which
// fills boxes 1 to 6 and 12.
const haroldW2 = "harold-w2"

// haroldEmployer: the boxes of Harold's W-2 that the pay stub doesn't give
// (final-ux 3.4: employer, box 13, box 17 Oregon tax $11,200), saved as an
// estimate before the pay stub dialog says how it was made.
func haroldEmployer() model.FormW2 {
	return model.FormW2{
		DocBase:        model.DocBase{Status: model.StatusEstimate, Origin: "typed"},
		IssuerName:     "Brightline Logistics",
		IssuerTIN:      "12-3456789",
		RetirementPlan: true,
		States:         []model.W2State{{State: "OR", EmployerStateID: "0123456-7", StateWages: 152_000_00, StateTax: 11_200_00}},
	}
}

// haroldStub is Harold's most recent pay stub (final-ux 3.4, dialog D3): paid
// every 2 weeks, Oct 23 is his 22nd paycheck of 2026, 4 are left (Nov 6 to
// Dec 18), and the year comes to box 1 $152,000, box 2 $24,300, box 3
// $162,000 and code D $10,000.
func haroldStub() model.PayStub {
	return model.PayStub{
		PayDate:       "2026-10-23",
		Frequency:     model.FreqBiweekly,
		YTDGross:      137_076_92,
		YTDFederalTax: 20_561_54,
		YTDRetirement: 8_461_54,
		TakeHome:      4_004_00,
	}
}

// documents2026 are the other 2026 documents, in the order of the design's
// list (final-ux 3.4: "5 of 5 entered", plus the 5498-SA "Not needed to file").
func documents2026() []document {
	return []document{
		// Maria's W-2. Box 1 $62,880 (with Harold's $152,000, wages are
		// $214,880); box 2 $7,500 (with his $24,300, "withheld from pay
		// $31,800"); box 5 $66,880, $4,000 more than box 1 for her 403(b), so
		// Medicare wages are $228,880, "$21,120" under the $250,000 where the
		// 0.9% Medicare tax starts (8.4); box 17 $5,650 (with Harold's $11,200
		// and the $4,250 property tax, the $21,100 of taxes of 3.4 D2).
		{"maria-w2", model.KindW2, "W-2 Lakeview School District", model.PersonSpouse, model.FormW2{
			DocBase: paper(), IssuerName: "Lakeview School District", IssuerTIN: "93-1234567",
			Wages: 62_880_00, FederalWithheld: 7_500_00,
			SocialSecurityWages: 66_880_00, SocialSecurityTax: 4_146_56, MedicareWages: 66_880_00, MedicareTax: 969_76,
			Codes:          []model.W2Code{{Code: "E", Amount: 4_000_00}},
			RetirementPlan: true,
			States:         []model.W2State{{State: "OR", EmployerStateID: "7654321-0", StateWages: 62_880_00, StateTax: 5_650_00}},
		}},
		// The Meridian brokerage statement, joint, account ending 4471, with
		// every amount of final-ux 3.4 (chips: dividends 17,177.92 = 12,847.63
		// + 3,918.20 + 412.09; interest 2,950.00; proceeds 148,392.55; IRA
		// payout 8,000.00). The 1099-R part is Maria's IRA: taxable amount not
		// determined, so all $8,000 counts until the question is answered.
		{"meridian", model.KindComposite, "Meridian Brokerage statement", model.OwnerJoint, model.CompositeStatement{
			DocBase: paper(),
			Issuer:  model.Issuer{IssuerName: "Meridian Brokerage", IssuerTIN: "98-7654321", AccountNumber: "4471"},
			DIV: &model.Boxes1099DIV{OrdinaryDividends: 12_847_63, QualifiedDividends: 11_206_44,
				CapitalGainDist: 3_918_20, Nondividend: 412_09},
			INT: &model.Boxes1099INT{Interest: 2_143_88, TreasuryInterest: 806_12},
			B: &model.Boxes1099B{
				Sales: []model.Sale{{Form8949Box: "D", Description: "Long-term sales, cost reported to the IRS",
					DateAcquired: "various", DateSold: "various", Proceeds: 148_392_55, CostBasis: 143_388_31,
					Term: "long", ProceedsReported: "gross", BasisReported: true, Summary: true}},
				StatementProceeds:  148_392_55,
				StatementCostBasis: 143_388_31,
			},
			R: &model.CompositeR{Person: model.PersonSpouse, Boxes1099R: model.Boxes1099R{
				Gross: 8_000_00, TaxableNotDetermined: true, FederalWithheld: 800_00,
				Codes: []string{"7"}, IRASEPSIMPLE: true,
			}},
		}},
		// The mortgage statement: interest $8,400 (3.4 D2 "Mortgage interest
		// 8,400"), property tax $4,250 paid from escrow.
		{"harbor-bank", model.Kind1098, "1098 Harbor Bank", model.OwnerJoint, model.Form1098{
			DocBase: paper(), Issuer: model.Issuer{IssuerName: "Harbor Bank", IssuerTIN: "91-2345678"},
			Interest: 8_400_00, Principal: 312_500_00, OriginationDate: "2019-06-14", SameAddress: true, Properties: 1,
			OtherText: "Property tax 4,250.00", PropertyTax: 4_250_00, HomeType: "main", UsedToBuyOrImprove: yes(),
		}},
		// Leo's tuition statement (boxes 1, 5 and 8 of 3.4's "shown first").
		{"tuition", model.Kind1098T, "1098-T State University", leo, model.Form1098T{
			DocBase: paper(), Issuer: model.Issuer{IssuerName: "State University", IssuerTIN: "93-6000123"},
			Payments: 12_620_00, Scholarships: 3_000_00, HalfTime: true,
		}},
		// Maria's HSA statement: it only checks Form 8889 line 2, so it is
		// "Not needed to file".
		{"hsa-bank", model.Kind5498SA, "5498-SA HSA Bank", model.PersonSpouse, model.Form5498SA{
			DocBase: paper(), Issuer: model.Issuer{IssuerName: "HSA Bank", IssuerTIN: "39-1234567"},
			Contributions: 6_000_00, Value: 15_433_00, AccountType: "hsa",
		}},
	}
}

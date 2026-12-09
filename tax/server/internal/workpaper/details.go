package workpaper

import (
	"fmt"
	"strings"
	"time"

	"seriextax/internal/calc"
	"seriextax/internal/model"
)

// Schedule 1 line 8 for each kind of other income (the same letters on the
// 2025 form and the 2026 draft).
var otherIncomeLines = map[string]string{
	"gambling": "8b", "cancellationOfDebt": "8c", "alaskaDividend": "8g", "juryDuty": "8h", "prizes": "8i",
	"hobby": "8j", "stockOptions": "8k", "personalPropertyRental": "8l", "olympic": "8m", "able": "8q",
	"scholarship": "8r", "nqdc": "8t", "incarcerated": "8u", "digitalAssets": "8v", "other": "8z",
}

// Schedule 1 line 24 for each other adjustment.
var adjustmentLines = map[string]string{
	"juryDutyRepaid": "24a", "personalPropertyRentalExpenses": "24b", "olympicNontaxable": "24c", "reforestation": "24d",
	"tradeActRepayment": "24e", "plan501c18": "24f", "chaplain403b": "24g", "discriminationFees": "24h",
	"whistleblowerFees": "24i", "other": "24z",
}

// 2026 Schedule A lines 17b-17j for the other itemized deductions (2025 lists
// them on line 16 with their type).
var itemizedLines2026 = map[string]string{
	"incomePropertyLoss": "17d", "estateTaxIRD": "17e", "bondPremium": "17f", "contingentDebtLoss": "17g",
	"claimOfRight": "17h", "unrecoveredPension": "17i", "impairmentWork": "17j",
}

// Rough numbers (dialog D2) that the engine saves as Details rows instead of
// documents: the business and the cash gift with the id "rough", the
// estimated payment dated December 31, and the state and local taxes. The
// engine finds them again by these marks (engine/rough.go), and so does the
// workpaper, to list them as estimates (finding D01).
const roughID = "rough"

func roughPaymentDate(year int) string { return fmt.Sprintf("%d-12-31", year) }

// roughInUse reports whether rough numbers are in use: a rough document, the
// rough business or the rough cash gift. While they are, the December 31
// payment and the state and local taxes are rough numbers too, the way the
// engine reads them back.
func (b *builder) roughInUse() bool {
	for _, doc := range b.docs {
		if doc.estimate() && doc.base.Estimate != nil && doc.base.Estimate.Method == roughID {
			return true
		}
	}
	for _, e := range b.d.Sections.Business.Businesses {
		if e.ID == roughID {
			return true
		}
	}
	for _, g := range b.d.Sections.Charity.Gifts {
		if g.ID == roughID {
			return true
		}
	}
	return false
}

// sectionEstimate lists a Details amount that is an estimate (finding D01)
// and marks its sources as estimates.
func (b *builder) sectionEstimate(item StatusItem, srcs ...string) {
	item.Code, item.Kind = "D01", "section"
	b.res.Status.Estimates = append(b.res.Status.Estimates, item)
	for _, s := range srcs {
		if src, ok := b.res.Sources[s]; ok {
			src.Estimate = true
			b.res.Sources[s] = src
		}
	}
}

// details maps the year's Details sections.
func (b *builder) details() {
	s := &b.d.Sections
	b.rough = b.roughInUse()
	b.income(&s.Income)
	b.adjustments(&s.Adjustments)
	b.itemized(&s.Itemized)
	b.charity(&s.Charity)
	b.estimates(&s.Estimates)
	b.hsaSection(&s.HSA)
	b.iraSection(&s.IRA)
	b.education(&s.Education)
	b.childcare(&s.Childcare)
	b.business(&s.Business)
	b.carryovers()
	b.creditFacts()
	b.selfEmployment()
	b.iraFacts()
	b.paymentForms()
	b.digitalAssets(b.hasDigitalAssets())
	b.pendingForms()
}

func (b *builder) whoPerson(person string) who {
	if person == model.PersonSpouse {
		return whoSpouse
	}
	return whoTaxpayer
}

func (b *builder) income(in *model.Income) {
	for i, e := range in.Earned {
		field := fmt.Sprintf("earned.%d.amount", i)
		name := map[string]string{
			"householdWages": "income.householdWages", "tipsNotReported": "income.tipsNotOnW2",
			"medicaidWaiver": "income.medicaidWaiver", "otherEarned": "income.otherEarned", "combatPay": "income.combatPay",
		}[e.Type]
		if name == "" {
			continue
		}
		topic := TopicOtherIncome
		if e.Type == "tipsNotReported" {
			topic = TopicTipsOvertime
		}
		line := map[string]string{"householdWages": "1b", "tipsNotReported": "1c", "medicaidWaiver": "1d", "otherEarned": "1h", "combatPay": "1i"}[e.Type]
		a := b.section(model.SectionIncome, topic, field, earnedLabel(e), e.Person, e.Amount, FamilyWages, to("f1040", line, FamilyWages))
		b.l.add(name, b.whoPerson(e.Person), a)
		if e.Type == "otherEarned" && e.Description != "" {
			b.l.otherEarnedType = e.Description
		}
	}
	if in.AlimonyReceived != 0 {
		b.l.add("income.alimonyReceived", whoTaxpayer, b.section(model.SectionIncome, TopicOtherIncome, "alimonyReceived", "Alimony received", "", in.AlimonyReceived, FamilyOther,
			to("f1040s1", "2a", FamilyOther)))
		b.l.alimonyDate = in.AlimonyDate
		if in.AlimonyDate == "" {
			b.issue("W07", "issue:income:alimonyDate", model.PersonTaxpayer, 0, "income.alimonyDate", TopicOtherIncome,
				"Add the date of the divorce or separation agreement. Alimony is income only under an agreement made before 2019.", nil)
		}
	}
	for i, o := range in.Other {
		line := otherIncomeLines[o.Type]
		if line == "" {
			line = "8z"
		}
		typ := strings.TrimSpace(o.Description)
		if typ == "" {
			typ = o.Type
		}
		a := b.section(model.SectionIncome, TopicOtherIncome, fmt.Sprintf("other.%d.amount", i), typ, "", o.Amount, FamilyOther, to("f1040s1", line, FamilyOther))
		if a.Cents != 0 {
			b.l.line8 = append(b.l.line8, tagged[calc.LineAmount]{w: whoTaxpayer, v: calc.LineAmount{Line: line, Amount: a, Type: typ}})
		}
	}
	for i, s := range in.Sales {
		f := fmt.Sprintf("sales.%d.", i)
		long, known := longTerm("", s.Term, s.DateAcquired, s.DateSold)
		desc := strings.TrimSpace(s.Description)
		if desc == "" {
			desc = "Sale not on a Form 1099-B"
		}
		if !known {
			b.note(TopicOtherIncome, "", fmt.Sprintf("The holding period of \"%s\" isn't known, so it is counted as short term. Enter the dates or the term.", desc))
		}
		box := "C"
		if long {
			box = "F"
		}
		if s.DigitalAsset {
			box = map[bool]string{false: "I", true: "L"}[long]
		}
		sale := calc.Sale{Description: desc, Acquired: saleDate(s.DateAcquired), Sold: saleDate(s.DateSold), LongTerm: long, Box: box, Collectible: s.Collectibles}
		sale.Proceeds = b.section(model.SectionIncome, TopicOtherIncome, f+"proceeds", "Proceeds, "+desc, "", s.Proceeds, FamilySales, to("f8949", "", FamilySales))
		sale.Basis = b.section(model.SectionIncome, TopicOtherIncome, f+"costBasis", "Cost, "+desc, "", s.CostBasis, FamilySales, minus("f8949", "", FamilySales))
		if s.Adjustment != 0 || s.AdjustmentCodes != "" {
			code, amt := adjust(0, 0, s.Adjustment, s.AdjustmentCodes)
			sale.AdjustmentCode = code
			sale.Adjustment = b.section(model.SectionIncome, TopicOtherIncome, f+"adjustment", "Adjustment, "+desc, "", amt, FamilySales, to("f8949", "", FamilySales))
		}
		b.l.sales = append(b.l.sales, tagged[calc.Sale]{w: whoTaxpayer, v: sale})
	}
}

func earnedLabel(e model.EarnedItem) string {
	l := map[string]string{
		"householdWages": "Household employee wages not on a W-2", "tipsNotReported": "Tips not reported to the employer",
		"medicaidWaiver": "Medicaid waiver payments not on a W-2", "otherEarned": "Other earned income", "combatPay": "Nontaxable combat pay election",
	}[e.Type]
	if e.Description != "" {
		l += ": " + e.Description
	}
	return l
}

func (b *builder) adjustments(a *model.Adjustments) {
	for i, e := range a.Educator {
		amt := b.section(model.SectionAdjustments, TopicEducator, fmt.Sprintf("educator.%d.amount", i), "Educator expenses", e.Person, e.Amount, FamilyOther,
			via("f1040s1", "11", FamilyOther))
		if amt.Cents != 0 {
			b.l.educator = append(b.l.educator, tagged[calc.PersonAmount]{w: b.whoPerson(e.Person), v: calc.PersonAmount{Amount: amt}})
		}
	}
	b.l.add("adjustments.line12", whoTaxpayer, b.section(model.SectionAdjustments, TopicOtherIncome, "reservist",
		"Business expenses of reservists, performing artists and fee-basis officials", "", a.Reservist, FamilyOther, to("f1040s1", "12", FamilyOther)))
	b.l.add("adjustments.movingArmedForces", whoTaxpayer, b.section(model.SectionAdjustments, TopicOtherIncome, "armedForcesMoving",
		"Moving expenses for members of the Armed Forces", "", a.ArmedForcesMoving, FamilyOther, to("f1040s1", "14", FamilyOther)))
	for i, p := range a.AlimonyPaid {
		d := to("f1040s1", "19a", FamilyOther)
		if p.AgreementDate == "" {
			d = nowhere("Counted once the date of the divorce or separation agreement is added.")
		}
		amt := b.section(model.SectionAdjustments, TopicOtherIncome, fmt.Sprintf("alimonyPaid.%d.amount", i), "Alimony paid", "", p.Amount, FamilyOther, d)
		if amt.Cents == 0 {
			continue
		}
		if p.AgreementDate == "" {
			b.issue("W07", fmt.Sprintf("issue:adjustments:alimonyPaid.%d", i), model.PersonTaxpayer, 0, fmt.Sprintf("adjustments.alimonyPaid.%d.agreementDate", i), TopicOtherIncome,
				"Add the date of the divorce or separation agreement. Alimony paid is deducted only under an agreement made before 2019.", nil)
			continue
		}
		b.l.alimonyPaid = append(b.l.alimonyPaid, tagged[calc.AlimonyPayment]{w: whoTaxpayer, v: calc.AlimonyPayment{Amount: amt, AgreementDate: p.AgreementDate}})
	}
	b.l.add("adjustments.studentLoanInterest", whoTaxpayer, b.section(model.SectionAdjustments, TopicOtherIncome, "studentLoanInterest",
		"Student loan interest not on a Form 1098-E", "", a.StudentLoanInterest, FamilyOther, via("f1040s1", "21", FamilyOther)))
	for i, o := range a.Other {
		line := adjustmentLines[o.Type]
		if line == "" {
			line = "24z"
		}
		typ := strings.TrimSpace(o.Description)
		if typ == "" {
			typ = o.Type
		}
		amt := b.section(model.SectionAdjustments, TopicOtherIncome, fmt.Sprintf("other.%d.amount", i), typ, "", o.Amount, FamilyOther, to("f1040s1", line, FamilyOther))
		if amt.Cents != 0 {
			b.l.adjOther = append(b.l.adjOther, tagged[calc.LineAmount]{w: whoTaxpayer, v: calc.LineAmount{Line: line, Amount: amt, Type: typ}})
		}
	}
	for i, c := range a.CarLoans {
		f := fmt.Sprintf("carLoans.%d.", i)
		if c.Interest == 0 {
			continue
		}
		vin := strings.TrimSpace(c.VIN)
		if vin == "" || c.OriginalUse == nil || c.AssembledInUS == nil {
			b.carLoanIssue(0, model.PersonTaxpayer, "issue:adjustments:"+f+"carLoan", "adjustments."+f+"vin")
			continue
		}
		if c.PersonalUse != nil && !*c.PersonalUse {
			continue
		}
		cl := calc.CarLoan{VIN: vin, OriginalUse: *c.OriginalUse, USAssembly: *c.AssembledInUS}
		cl.Interest = b.section(model.SectionAdjustments, TopicCarLoan, f+"interest", "Car loan interest, "+strings.TrimSpace(c.Lender), "", c.Interest, FamilyOther,
			via("f1040s1a", "", FamilyOther))
		cl.BusinessPart = b.section(model.SectionAdjustments, TopicCarLoan, f+"businessInterest", "Part deducted as a business expense", "", c.BusinessInterest, FamilyOther,
			nowhere("Deducted on Schedule C instead."))
		b.l.carLoans = append(b.l.carLoans, tagged[calc.CarLoan]{w: whoTaxpayer, v: cl})
	}
}

func (b *builder) itemized(it *model.Itemized) {
	w := who{owner: model.OwnerJoint, bp: shareBP(it.TaxpayerShare)}
	if !b.married {
		w = whoTaxpayer
	}
	sec := func(field, label, topic string, c model.Cents, d dest) calc.Amount {
		return b.section(model.SectionItemized, topic, field, label, "", c, FamilyOther, d)
	}
	sa := func(line string) dest { return to("f1040sa", line, FamilyOther) }
	b.l.add("itemized.medical", w, sec("medicalExpenses", "Medical and dental costs", TopicMedical, it.MedicalExpenses, sa("1")))
	b.l.add("itemized.medical", w, sec("medicalInsurance", "Health insurance premiums paid with after-tax money", TopicMedical, it.MedicalInsurance, sa("1")))
	if it.SalesTaxElect {
		b.l.useSalesTax = true
		b.l.add("itemized.salesTax", w, sec("salesTax", "General sales taxes", TopicStateLocal, it.SalesTax, sa("5a")))
		sec("stateIncomeTax", "State and local income tax paid during the year", TopicStateLocal, it.StateIncomeTax,
			nowhere("You chose to deduct sales tax instead of income tax."))
	} else {
		a := sec("stateIncomeTax", "State and local income tax paid during the year", TopicStateLocal, it.StateIncomeTax, sa("5a"))
		b.l.add("itemized.stateLocalIncomeTax", w, a)
		if b.rough && a.Cents != 0 {
			b.sectionEstimate(StatusItem{ID: "estimate:section:itemized:stateIncomeTax", Topic: TopicStateLocal, Section: model.SectionItemized,
				Field: "stateIncomeTax", Cents: a.Cents, Assumption: "from rough numbers",
				Title: fmt.Sprintf("Rough property tax and state income tax of %s is an estimate", money(a.Cents))}, a.Src)
		}
	}
	b.l.add("itemized.realEstateTax", w, sec("realEstateTax", "Real estate tax not on a Form 1098", TopicStateLocal, it.RealEstateTax, sa("5b")))
	b.l.add("itemized.personalPropertyTax", w, sec("personalPropertyTax", "Personal property taxes", TopicStateLocal, it.PersonalPropertyTax, sa("5c")))
	if a := sec("otherTaxes", "Other taxes", TopicStateLocal, it.OtherTaxes, sa("6")); a.Cents != 0 {
		b.l.add("itemized.otherTaxes", w, a)
		b.l.otherTaxesType = it.OtherTaxesType
	}
	if it.MortgageInterest != 0 || it.MortgageInsurance != 0 {
		m := calc.Mortgage{Lender: strings.TrimSpace(it.MortgagePayee.Name)}
		if m.Lender == "" {
			m.Lender = "Mortgage not on a Form 1098"
		}
		m.InterestNotOn1098 = sec("mortgageInterest", "Mortgage interest not on a Form 1098", TopicMortgage, it.MortgageInterest, sa("8b"))
		if p := it.MortgagePayee; p.Name != "" {
			m.PayeeText = strings.TrimSpace(p.Name + " " + p.Address)
		}
		if b.year >= 2026 {
			m.Insurance = sec("mortgageInsurance", "Mortgage insurance premiums not on a Form 1098", TopicMortgage, it.MortgageInsurance, sa("8d"))
		} else {
			sec("mortgageInsurance", "Mortgage insurance premiums not on a Form 1098", TopicMortgage, it.MortgageInsurance,
				nowhere("Mortgage insurance premiums can't be deducted for 2025."))
		}
		b.l.mortgages = append(b.l.mortgages, tagged[calc.Mortgage]{w: w, v: m})
	}
	b.l.add("itemized.pointsNotOn1098", w, sec("points", "Points not on a Form 1098", TopicMortgage, it.Points, sa("8c")))
	b.l.add("itemized.investmentInterest", w, sec("investmentInterest", "Investment interest (deductible part from Form 4952)", TopicStateLocal, it.InvestmentInterest, sa("9")))
	for i, o := range it.Other {
		field := fmt.Sprintf("other.%d.amount", i)
		label := strings.TrimSpace(o.Description)
		if label == "" {
			label = itemTypeLabel(b.cat, o.Type)
		}
		if o.Amount == 0 {
			continue
		}
		switch o.Type {
		case "gamblingLosses":
			b.l.add("itemized.gamblingLosses", w, sec(field, label, TopicStateLocal, o.Amount, via("f1040sa", b.pick("16", "17a"), FamilyOther)))
		case "disasterLoss":
			b.l.add("itemized.casualty", w, sec(field, label, TopicStateLocal, o.Amount, sa(b.pick("15", "16"))))
		default:
			line := "16"
			if b.year >= 2026 {
				line = itemizedLines2026[o.Type]
				if line == "" {
					sec(field, label, TopicStateLocal, o.Amount, nowhere("It has no line on the 2026 Schedule A."))
					continue
				}
			}
			a := sec(field, label, TopicStateLocal, o.Amount, sa(line))
			b.l.itemOther = append(b.l.itemOther, tagged[calc.LineAmount]{w: w, v: calc.LineAmount{Line: line, Amount: a, Type: label}})
		}
	}
}

func itemTypeLabel(yc *model.YearCatalog, t string) string {
	for _, c := range yc.Lists[model.ListItemizedTypes] {
		if c.Value == t {
			return c.Label
		}
	}
	return t
}

// paidBy turns a "taxpayer", "spouse" or "joint" choice into whose it is.
func (b *builder) paidBy(v string) who {
	switch v {
	case model.PersonSpouse:
		if b.married {
			return whoSpouse
		}
	case model.OwnerJoint, "":
		if b.married {
			return who{owner: model.OwnerJoint, bp: 5000}
		}
	}
	return whoTaxpayer
}

// charity maps the gifts to charity by kind of gift and kind of charity:
// most charities ("public", the 50% limit organizations) take cash up to 60%
// of income and other gifts up to 50%; other charities 30% (20% for stock).
// Stock held more than a year counts at its value, stock held a year or less
// at its cost.
func (b *builder) charity(c *model.Charity) {
	for i, g := range c.Gifts {
		f := fmt.Sprintf("gifts.%d.amount", i)
		label := "Gift to " + strings.TrimSpace(g.Organization)
		w := b.paidBy(g.PaidBy)
		public := g.CharityType != "other"
		cash, noncash, stock := "charity.cash50", "charity.noncash50", "charity.capGain50"
		if !public {
			cash, noncash, stock = "charity.cash30", "charity.noncash30", "charity.capGain20"
		}
		gift := via("f1040sa", b.pick("11", "11"), FamilyOther)
		switch g.Kind {
		case "cash", "":
			a := b.section(model.SectionCharity, TopicCharity, f, label, g.PaidBy, g.Amount, FamilyOther, gift)
			b.l.add(cash, w, a)
			if g.DonorAdvisedFund && public {
				b.l.add("charity.notForLine12f", w, a)
			}
			if g.ID == roughID && a.Cents != 0 {
				b.sectionEstimate(StatusItem{ID: "estimate:section:charity:rough", Topic: TopicCharity, Section: model.SectionCharity,
					Field: f, Cents: a.Cents, Assumption: "from rough numbers",
					Title: fmt.Sprintf("Rough cash gifts of %s are an estimate", money(a.Cents))}, a.Src)
			}
		case "items":
			b.l.add(noncash, w, b.section(model.SectionCharity, TopicCharity, f, label+" (items)", g.PaidBy, g.Amount, FamilyOther, via("f1040sa", "12", FamilyOther)))
			b.noncashGift(g, i)
		case "stock":
			long := false
			if acq, err1 := time.Parse(time.DateOnly, g.DateAcquired); err1 == nil {
				if given, err2 := time.Parse(time.DateOnly, g.Date); err2 == nil {
					long = given.After(acq.AddDate(1, 0, 0))
				}
			}
			if long || g.DateAcquired == "" {
				if g.DateAcquired == "" {
					b.note(TopicCharity, "", fmt.Sprintf("The date %s was bought isn't entered, so the gift to %s counts at its value, as stock held more than a year.", strings.ToLower(g.Description), g.Organization))
				}
				b.l.add(stock, w, b.section(model.SectionCharity, TopicCharity, f, label+" (stock)", g.PaidBy, g.Amount, FamilyOther, via("f1040sa", "12", FamilyOther)))
			} else {
				value := g.Amount
				if g.CostBasis > 0 && g.CostBasis < value {
					value = g.CostBasis
				}
				b.l.add(noncash, w, b.section(model.SectionCharity, TopicCharity, f, label+" (stock held a year or less, at cost)", g.PaidBy, value, FamilyOther, via("f1040sa", "12", FamilyOther)))
			}
			b.noncashGift(g, i)
		}
	}
}

func (b *builder) noncashGift(g model.Gift, i int) {
	b.res.Facts.NoncashGifts = append(b.res.Facts.NoncashGifts, GiftFact{
		ID: g.ID, Organization: g.Organization, OrganizationAddress: g.OrganizationAddress, Date: g.Date, Kind: g.Kind,
		Amount: calc.Amount{Cents: int64(g.Amount), Src: sectionSrc(model.SectionCharity, fmt.Sprintf("gifts.%d.amount", i))}, Description: g.Description,
		Vehicle: g.Vehicle, VIN: g.VIN, DateAcquired: g.DateAcquired, HowAcquired: g.HowAcquired,
		CostBasis: calc.Amount{Cents: int64(g.CostBasis)}, ValueMethod: g.ValueMethod,
	})
}

// estimates maps the estimated tax payments (Form 1040 line 26), with last
// year's overpayment applied to this year. A planned payment counts as an
// estimate until it is marked paid, and so does the rough one (dated
// December 31) while rough numbers are in use.
func (b *builder) estimates(e *model.Estimates) {
	for i, p := range e.Payments {
		f := fmt.Sprintf("payments.%d.amount", i)
		a := b.section(model.SectionEstimates, TopicEstimates, f, fmt.Sprintf("Estimated payment, %s", dateWords(p.Date)), p.PaidBy, p.Amount, FamilyPaid,
			to("f1040", "26", FamilyPaid))
		if a.Cents == 0 {
			continue
		}
		w := b.paidBy(p.PaidBy)
		b.l.add("payments.estimated", w, a)
		b.res.Facts.EstimatedPayments = append(b.res.Facts.EstimatedPayments, PaymentFact{Date: p.Date, Amount: a, Status: p.Status, PaidBy: p.PaidBy})
		date := p.Date
		if !validDate(date) {
			// Form 2210 needs a date: an undated payment counts as made on
			// the year's last installment date.
			date = fmt.Sprintf("%d-01-15", b.year+1)
			b.note(TopicEstimates, "", fmt.Sprintf("The estimated payment of %s has no date, so it counts as paid on Jan 15, %d.", money(a.Cents), b.year+1))
		}
		b.l.dated = append(b.l.dated, tagged[calc.DatedPayment]{w: w, v: calc.DatedPayment{Date: date, Amount: a}})
		item := StatusItem{ID: fmt.Sprintf("estimate:section:estimates:%d", i), Topic: TopicEstimates, Section: model.SectionEstimates,
			Field: f, Cents: a.Cents}
		switch {
		case p.Status == "planned":
			item.Title = fmt.Sprintf("The estimated payment of %s on %s is planned, not paid yet", money(a.Cents), dateWords(p.Date))
			b.sectionEstimate(item, a.Src)
		case b.rough && p.Date == roughPaymentDate(b.year):
			item.Title = fmt.Sprintf("Rough estimated tax paid of %s is an estimate", money(a.Cents))
			item.Assumption = "from rough numbers"
			b.sectionEstimate(item, a.Src)
		}
	}
	// Last year's refund applied to this year is the filer's own on a return
	// that isn't joint (returnWho).
	ly := b.res.LastYear
	switch {
	case ly.From == "return" && ly.AppliedToThisYear.Cents > 0:
		applied := calc.Amount{Cents: ly.AppliedToThisYear.Cents, Src: ly.AppliedToThisYear.Src}
		b.l.add("payments.estimated", b.returnWho(), applied)
		b.l.add("estimated.applied", b.returnWho(), applied)
		if e.AppliedFromPriorYear != 0 && int64(e.AppliedFromPriorYear) != ly.AppliedToThisYear.Cents {
			b.note(TopicEstimates, "", fmt.Sprintf("Your %d return in this file applied %s of its refund to %d; that amount is used instead of the %s typed in Estimated payments.",
				b.year-1, money(ly.AppliedToThisYear.Cents), b.year, money(int64(e.AppliedFromPriorYear))))
		}
	case e.AppliedFromPriorYear != 0:
		applied := b.section(model.SectionEstimates, TopicEstimates, "appliedFromPriorYear",
			fmt.Sprintf("Refund from %d applied to %d", b.year-1, b.year), "", e.AppliedFromPriorYear, FamilyPaid, to("f1040", "26", FamilyPaid))
		b.l.add("payments.estimated", b.returnWho(), applied)
		b.l.add("estimated.applied", b.returnWho(), applied)
	}
}

func dateWords(d string) string {
	t, err := time.Parse(time.DateOnly, d)
	if err != nil {
		return "no date"
	}
	return t.Format("Jan 2, 2006")
}

// hsaPerson returns a person's HSA facts, adding them when new.
func (b *builder) hsaPerson(person string) *HSAFacts {
	for i := range b.res.Facts.HSA {
		if b.res.Facts.HSA[i].Person == person {
			return &b.res.Facts.HSA[i]
		}
	}
	b.res.Facts.HSA = append(b.res.Facts.HSA, HSAFacts{Person: person, BirthDate: b.birthDate(person)})
	return &b.res.Facts.HSA[len(b.res.Facts.HSA)-1]
}

func (b *builder) hsaSection(h *model.HSA) {
	for _, p := range h.People {
		f := b.hsaPerson(p.Person)
		f.Coverage = append([]string(nil), p.Coverage...)
		f.MedicareStart = p.MedicareStart
		idx := b.hsaIndex(p.Person)
		for j, c := range p.Contributions {
			a := b.section(model.SectionHSA, TopicRetirement, fmt.Sprintf("people.%d.contributions.%d.amount", idx, j),
				fmt.Sprintf("HSA contribution, %s", dateWords(c.Date)), p.Person, c.Amount, FamilyOther, to("f8889", "2", FamilyOther))
			if a.Cents != 0 {
				f = b.hsaPerson(p.Person)
				f.Direct = append(f.Direct, Dated{Date: c.Date, Amount: a, Note: c.Note})
			}
		}
		f = b.hsaPerson(p.Person)
		f.Funding = b.section(model.SectionHSA, TopicRetirement, fmt.Sprintf("people.%d.fundingDistribution", idx),
			"Moved from an IRA to the HSA", p.Person, p.FundingDistribution, FamilyOther, to("f8889", "10", FamilyOther))
	}
}

func (b *builder) hsaIndex(person string) int {
	for i, p := range b.d.Sections.HSA.People {
		if p.Person == person {
			return i
		}
	}
	return 0
}

// iraPerson returns a person's IRA facts, adding them when new.
func (b *builder) iraPerson(person string) *IRAFacts {
	for i := range b.res.Facts.IRAs {
		if b.res.Facts.IRAs[i].Person == person {
			return &b.res.Facts.IRAs[i]
		}
	}
	f := IRAFacts{Person: person, BirthDate: b.birthDate(person)}
	for _, pa := range b.res.LastYear.IRABasis {
		if pa.Person == person {
			f.Basis = pa.Amount
		}
	}
	for _, ib := range b.d.Sections.Prior.IRABasis {
		if ib.Person == person {
			f.RothContributions = calc.Amount{Cents: int64(ib.RothContributions), Src: sectionSrc(model.SectionPrior, "iraBasis."+person+".rothContributions")}
			f.RothConversions = calc.Amount{Cents: int64(ib.RothConversions), Src: sectionSrc(model.SectionPrior, "iraBasis."+person+".rothConversions")}
		}
	}
	for _, w := range b.l.w2s {
		if w.w.owner == person && w.v.RetirementPlan {
			f.CoveredAtWork = true
		}
	}
	b.res.Facts.IRAs = append(b.res.Facts.IRAs, f)
	return &b.res.Facts.IRAs[len(b.res.Facts.IRAs)-1]
}

// iraSection maps IRA contributions (Schedule 1 line 20 for traditional ones,
// which the calculator limits) and the year-end value (Form 8606 line 6).
func (b *builder) iraSection(s *model.IRA) {
	for i, p := range s.People {
		f := b.iraPerson(p.Person)
		var trad, roth []calc.Amount
		for j, c := range p.Contributions {
			field := fmt.Sprintf("people.%d.contributions.%d.amount", i, j)
			label := fmt.Sprintf("%s IRA contribution, %s", map[string]string{"traditional": "Traditional", "roth": "Roth"}[c.Kind], dateWords(c.Date))
			d := via("f1040s1", "20", FamilyOther)
			if c.Kind == "roth" {
				d = nowhere("Roth IRA money doesn't lower this year's tax.")
			}
			a := b.section(model.SectionIRA, TopicRetirement, field, label, p.Person, c.Amount, FamilyOther, d)
			if a.Cents == 0 {
				continue
			}
			f = b.iraPerson(p.Person)
			if c.Kind == "roth" {
				roth = append(roth, a)
				f.Roth = append(f.Roth, Dated{Date: c.Date, Amount: a, Note: c.Note})
			} else {
				trad = append(trad, a)
				f.Traditional = append(f.Traditional, Dated{Date: c.Date, Amount: a, Note: c.Note})
			}
		}
		f = b.iraPerson(p.Person)
		f.YearEndValue = b.section(model.SectionIRA, TopicRetirement, fmt.Sprintf("people.%d.yearEndValue", i),
			fmt.Sprintf("Value of all traditional IRAs on Dec 31, %d", b.year), p.Person, p.YearEndValue, FamilyOther, via("f8606", "6", FamilyOther))
		ct := b.sectionSum(model.SectionIRA, fmt.Sprintf("people.%d.traditional", i), "Traditional IRA contributions", p.Person, trad)
		cr := b.sectionSum(model.SectionIRA, fmt.Sprintf("people.%d.roth", i), "Roth IRA contributions", p.Person, roth)
		if ct.Cents != 0 || cr.Cents != 0 {
			b.l.ira = append(b.l.ira, tagged[calc.IRAContribution]{w: b.whoPerson(p.Person), v: calc.IRAContribution{Traditional: ct, Roth: cr}})
		}
	}
}

// sectionSum is one calculator amount made of several Details entries.
func (b *builder) sectionSum(section, field, label, owner string, parts []calc.Amount) calc.Amount {
	var total int64
	var srcs []string
	for _, p := range parts {
		total += p.Cents
		srcs = append(srcs, p.Src)
	}
	switch len(srcs) {
	case 0:
		return calc.Amount{}
	case 1:
		return parts[0]
	}
	src := sectionSrc(section, field)
	b.res.Sources[src] = Source{Src: src, Kind: "sum", Section: section, Topic: TopicRetirement, Field: field, Label: label,
		Document: topicTitle(TopicRetirement), Owner: owner, Cents: total, Family: FamilyOther, Parts: srcs,
		Note: fmt.Sprintf("Added from %d entries.", len(srcs))}
	return calc.Amount{Cents: total, Src: src}
}

// studentFacts returns a student's education facts, adding them when new.
func (b *builder) studentFacts(person string) *StudentFacts {
	for i := range b.res.Facts.Students {
		if b.res.Facts.Students[i].Person == person {
			return &b.res.Facts.Students[i]
		}
	}
	b.res.Facts.Students = append(b.res.Facts.Students, StudentFacts{Person: person, BirthDate: b.birthDate(person), Srcs: map[string]string{}})
	return &b.res.Facts.Students[len(b.res.Facts.Students)-1]
}

func (b *builder) education(e *model.Education) {
	for i, s := range e.Students {
		f := b.studentFacts(s.Person)
		f.Entry = s
		for _, m := range []struct {
			field, label string
			c            model.Cents
		}{
			{"tuitionAndFees", "Tuition and fees not on a Form 1098-T", s.TuitionAndFees},
			{"courseMaterials", "Books and course materials", s.CourseMaterials},
			{"taxFreeAid", "Tax-free help not on a Form 1098-T", s.TaxFreeAid},
		} {
			field := fmt.Sprintf("students.%d.%s", i, m.field)
			if a := b.section(model.SectionEducation, TopicEducation, field, m.label, s.Person, m.c, FamilyOther, via("f8863", "", FamilyOther)); a.Src != "" {
				f = b.studentFacts(s.Person)
				f.Srcs[m.field] = a.Src
			}
		}
		if s.AOTCClaimedFourYears == nil && s.Credit != "none" && s.Credit != "llc" {
			b.issue("C04", "issue:education:"+s.Person+":aotcYears", s.Person, 0, fmt.Sprintf("education.students.%d.aotcClaimedFourYears", i), TopicEducation,
				fmt.Sprintf("Has anyone claimed the American opportunity credit for %s in 4 earlier years?", b.firstName(s.Person)), nil)
		}
	}
}

func (b *builder) childcare(c *model.Childcare) {
	b.res.Facts.Childcare.Entry = *c
	srcs := map[string]string{}
	for i, p := range c.Providers {
		if a := b.section(model.SectionChildcare, TopicChildCare, fmt.Sprintf("providers.%d.amountPaid", i), "Paid to "+strings.TrimSpace(p.Name), "", p.AmountPaid, FamilyOther, via("f2441", "1", FamilyOther)); a.Src != "" {
			srcs[fmt.Sprintf("providers.%d.amountPaid", i)] = a.Src
		}
	}
	for i, p := range c.Persons {
		if a := b.section(model.SectionChildcare, TopicChildCare, fmt.Sprintf("persons.%d.amount", i), "Care costs for "+b.firstName(p.Person), p.Person, p.Amount, FamilyOther, via("f2441", "2", FamilyOther)); a.Src != "" {
			srcs[fmt.Sprintf("persons.%d.amount", i)] = a.Src
		}
	}
	b.res.Facts.Childcare.Srcs = srcs
}

// business gathers each Schedule C business with the forms linked to it.
func (b *builder) business(s *model.Business) {
	for i, e := range s.Businesses {
		f := b.businessFacts(e.ID)
		f.Owner = e.Owner
		if f.Owner == "" {
			f.Owner = model.PersonTaxpayer
		}
		f.Entry = e
		pre := fmt.Sprintf("businesses.%d.", i)
		add := func(path, label string, c model.Cents) {
			if a := b.section(model.SectionBusiness, TopicSelfEmployment, pre+path, label+", "+strings.TrimSpace(e.Name), f.Owner, c, FamilyOther, b.scheduleCLine(path)); a.Src != "" {
				b.businessFacts(e.ID).Srcs[path] = a.Src
			}
		}
		add("grossReceipts", "Gross receipts not on a 1099", e.GrossReceipts)
		add("returns", "Returns and allowances", e.Returns)
		add("otherIncome", "Other business income", e.OtherIncome)
		add("healthInsurance", "Health insurance premiums", e.HealthInsurance)
		add("propertyBasis", "Cost of property used in the business (UBIA)", e.PropertyBasis)
		x := e.Expenses
		for _, ex := range []struct {
			key, label string
			c          model.Cents
		}{
			{"advertising", "Advertising", x.Advertising}, {"commissions", "Commissions and fees", x.Commissions},
			{"contractLabor", "Contract labor", x.ContractLabor}, {"depletion", "Depletion", x.Depletion},
			{"depreciation", "Depreciation", x.Depreciation}, {"employeeBenefits", "Employee benefit programs", x.EmployeeBenefits},
			{"insurance", "Insurance (other than health)", x.Insurance}, {"mortgageInterest", "Mortgage interest", x.MortgageInterest},
			{"vehicleLoanInterest", "Vehicle loan interest", x.VehicleLoanInterest}, {"otherInterest", "Other interest", x.OtherInterest},
			{"legal", "Legal and professional services", x.Legal}, {"office", "Office expense", x.Office},
			{"pensionPlans", "Pension and profit-sharing plans", x.PensionPlans}, {"rentVehicles", "Rent of vehicles and equipment", x.RentVehicles},
			{"rentProperty", "Rent of other business property", x.RentProperty}, {"repairs", "Repairs and maintenance", x.Repairs},
			{"supplies", "Supplies", x.Supplies}, {"taxesLicenses", "Taxes and licenses", x.TaxesLicenses}, {"travel", "Travel", x.Travel},
			{"meals", "Meals", x.Meals}, {"utilities", "Utilities", x.Utilities}, {"wages", "Wages", x.Wages},
			{"energyBuildings", "Energy efficient commercial buildings deduction", x.EnergyBuildings},
		} {
			add("expenses."+ex.key, ex.label, ex.c)
		}
		for j, o := range e.OtherExpenses {
			add(fmt.Sprintf("otherExpenses.%d.amount", j), strings.TrimSpace(o.Description), o.Amount)
		}
		if inv := e.Inventory; inv != nil {
			for _, ex := range []struct {
				key, label string
				c          model.Cents
			}{{"inventory.beginning", "Inventory at the start of the year", inv.Beginning}, {"inventory.purchases", "Purchases", inv.Purchases},
				{"inventory.labor", "Cost of labor", inv.Labor}, {"inventory.materials", "Materials and supplies", inv.Materials},
				{"inventory.otherCosts", "Other costs", inv.OtherCosts}, {"inventory.ending", "Inventory at the end of the year", inv.Ending}} {
				add(ex.key, ex.label, ex.c)
			}
		}
		for j, v := range e.Vehicles {
			add(fmt.Sprintf("vehicles.%d.actualExpenses", j), "Car and truck expenses", v.ActualExpenses)
			add(fmt.Sprintf("vehicles.%d.parkingTolls", j), "Parking fees and tolls", v.ParkingTolls)
		}
		if e.ID == roughID && e.GrossReceipts != 0 {
			var srcs []string
			for _, s := range b.businessFacts(e.ID).Srcs {
				srcs = append(srcs, s)
			}
			b.sectionEstimate(StatusItem{ID: "estimate:section:business:rough", Topic: TopicSelfEmployment, Section: model.SectionBusiness,
				Person: f.Owner, Field: pre + "grossReceipts", Cents: int64(e.GrossReceipts), Assumption: "from rough numbers",
				Title: fmt.Sprintf("Rough business profit of %s is an estimate", money(int64(e.GrossReceipts)))}, srcs...)
		}
	}
	for i, c := range b.d.Sections.Adjustments.SelfEmployedRetirement {
		a := b.section(model.SectionAdjustments, TopicSelfEmployment, fmt.Sprintf("selfEmployedRetirement.%d.amount", i),
			"Self-employed retirement plan contribution ("+strings.ToUpper(c.Plan)+")", c.Person, c.Amount, FamilyOther, via("f1040s1", "16", FamilyOther))
		if a.Cents == 0 {
			continue
		}
		// The contribution belongs to the person's business; with several
		// businesses it goes with the first, as Schedule 1 line 16 adds them.
		var target *BusinessFacts
		for k := range b.res.Facts.Businesses {
			if b.res.Facts.Businesses[k].Owner == c.Person {
				target = &b.res.Facts.Businesses[k]
				break
			}
		}
		if target == nil {
			target = b.businessFacts("")
			target.Owner = c.Person
		}
		target.Retirement = append(target.Retirement, SERetirement{Person: c.Person, Plan: c.Plan, Date: c.Date, Amount: a})
	}
}

// businessFacts returns a business's facts by id ("" collects forms linked to
// no business), adding them when new.
func (b *builder) businessFacts(id string) *BusinessFacts {
	for i := range b.res.Facts.Businesses {
		if b.res.Facts.Businesses[i].ID == id {
			return &b.res.Facts.Businesses[i]
		}
	}
	b.res.Facts.Businesses = append(b.res.Facts.Businesses, BusinessFacts{ID: id, Srcs: map[string]string{}})
	return &b.res.Facts.Businesses[len(b.res.Facts.Businesses)-1]
}

// businessIncome links a form's business income to its business.
func (b *builder) businessIncome(doc *docRef, businessID string, fi FormIncome) {
	f := b.businessFacts(businessID)
	if f.Owner == "" {
		f.Owner = doc.Owner
		if f.Owner == model.OwnerJoint {
			f.Owner = model.PersonTaxpayer
		}
	}
	f.Income = append(f.Income, fi)
}

// hasDigitalAssets reports a Form 1099-DA, a digital asset part of a
// statement, a digital asset sale or digital asset income.
func (b *builder) hasDigitalAssets() bool {
	for _, doc := range b.docs {
		if !doc.counts() {
			continue
		}
		switch x := doc.body.(type) {
		case *model.Form1099DA:
			if len(x.Sales) > 0 {
				return true
			}
		case *model.CompositeStatement:
			if x.DA != nil && len(x.DA.Sales) > 0 {
				return true
			}
		}
	}
	for _, s := range b.d.Sections.Income.Sales {
		if s.DigitalAsset {
			return true
		}
	}
	for _, o := range b.d.Sections.Income.Other {
		if o.Type == "digitalAssets" && o.Amount != 0 {
			return true
		}
	}
	return false
}

// pendingForms reports money that reaches no line because the form that
// takes it isn't figured in this version yet (finding W06).
func (b *builder) pendingForms() {
	var business int64
	for _, f := range b.res.Facts.Businesses {
		for _, fi := range f.Income {
			business += fi.Gross.Cents
		}
		business += int64(f.Entry.GrossReceipts) + int64(f.Entry.OtherIncome)
	}
	if business != 0 && !wired["f1040sc"] {
		b.issue("W06", "issue:pending:f1040sc", model.PersonTaxpayer, 0, "", TopicSelfEmployment,
			fmt.Sprintf("Schedule C isn't figured in this version yet, so %s of self-employment income isn't counted.", money(business)),
			map[string]int64{"cents": business})
	}
	var hsa int64
	for _, h := range b.res.Facts.HSA {
		for _, d := range h.Direct {
			hsa += d.Amount.Cents
		}
		for _, d := range h.Distributions {
			hsa += d.Gross.Cents
		}
	}
	if hsa != 0 && !wired["f8889"] {
		b.issue("W06", "issue:pending:f8889", model.PersonTaxpayer, 0, "", TopicRetirement,
			"Form 8889 isn't figured in this version yet, so health savings account contributions made directly and payouts aren't counted.",
			map[string]int64{"cents": hsa})
	}
}

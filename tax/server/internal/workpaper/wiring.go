package workpaper

import (
	"fmt"
	"strings"
	"time"

	"seriextax/internal/calc"
	"seriextax/internal/filing"
	"seriextax/internal/model"
)

// wired names the specialist forms whose calculator input the workpaper
// fills; money meant for a form not wired is reported by pendingForms.
var wired = map[string]bool{"f1040sc": true, "f8889": true}

// statW2 is a statutory employee's W-2: its box 1 goes on Schedule C line 1.
type statW2 struct {
	doc      *docRef
	employer string
	wages    calc.Amount
}

// selfEmployment fills the Schedule C, Schedule SE and Form 8995 input
// (calc.SelfEmploymentItems): each business with its receipts from the
// Forms 1099 and the Details, a statutory employee's W-2 pay, the expense
// groups, cars, the simplified home office, health insurance, and the
// self-employed retirement plan contributions.
func (b *builder) selfEmployment() {
	for _, s := range b.statutory {
		var target *BusinessFacts
		for i := range b.res.Facts.Businesses {
			f := &b.res.Facts.Businesses[i]
			if f.Entry.StatutoryEmployee && f.Owner == s.doc.Owner {
				target = f
				break
			}
		}
		if target == nil {
			target = b.businessFacts(fmt.Sprintf("w2-%d", s.doc.ID))
			target.Owner = s.doc.Owner
			target.Entry = model.BusinessEntry{ID: target.ID, Owner: s.doc.Owner, Name: s.employer, Description: "Statutory employee", StatutoryEmployee: true}
		}
		target.Income = append(target.Income, FormIncome{DocumentID: s.doc.ID, Kind: model.KindW2, Payer: s.employer, Gross: s.wages})
	}
	for _, f := range b.res.Facts.Businesses {
		w := b.whoPerson(f.Owner)
		for _, r := range f.Retirement {
			b.l.seRetirement = append(b.l.seRetirement, tagged[calc.SERetirementContribution]{w: b.whoPerson(r.Person),
				v: calc.SERetirementContribution{Plan: r.Plan, Amount: r.Amount}})
		}
		e := f.Entry
		if e.ID == "" && len(f.Income) == 0 {
			continue // retirement contributions only
		}
		cb := b.scheduleC(f)
		b.l.businesses = append(b.l.businesses, tagged[calc.Business]{w: w, v: cb})
	}
}

// scheduleC turns a business's facts into a Schedule C.
func (b *builder) scheduleC(f BusinessFacts) calc.Business {
	e := f.Entry
	amt := func(path string, c model.Cents) calc.Amount {
		if c == 0 {
			return calc.Amount{}
		}
		return calc.Amount{Cents: int64(c), Src: f.Srcs[path]}
	}
	name := strings.TrimSpace(e.Name)
	if name == "" && len(f.Income) > 0 {
		name = "Work for " + f.Income[0].Payer
	}
	cb := calc.Business{
		ID: f.ID, Name: name, Description: e.Description, Code: e.Code, EIN: e.EIN,
		Address:          calc.BusinessAddress{Street: e.Address.Street, Apt: e.Address.Apt, City: e.Address.City, State: e.Address.State, ZIP: e.Address.ZIP},
		AccountingMethod: e.AccountingMethod, AccountingMethodOther: e.AccountingMethodOther,
		MateriallyParticipated: e.MateriallyParticipated, StartedThisYear: e.StartedThisYear,
		Payments1099Required: e.Payments1099Required, Filed1099s: e.Filed1099s,
		Statutory: e.StatutoryEmployee, SpecifiedService: e.SpecifiedService, AtRisk: e.AtRisk,
		Returns: amt("returns", e.Returns), OtherIncome: amt("otherIncome", e.OtherIncome),
		HealthInsurance: amt("healthInsurance", e.HealthInsurance), UBIA: amt("propertyBasis", e.PropertyBasis),
	}
	if a := amt("grossReceipts", e.GrossReceipts); a.Cents != 0 {
		cb.Receipts = append(cb.Receipts, calc.Receipt{Amount: a})
	}
	for _, fi := range f.Income {
		form := map[string]string{model.Kind1099NEC: "1099-NEC", model.Kind1099MISC: "1099-MISC", model.KindComposite: "1099-MISC",
			model.Kind1099K: "1099-K", model.KindW2: "W-2"}[fi.Kind]
		if fi.Gross.Cents != 0 {
			cb.Receipts = append(cb.Receipts, calc.Receipt{Form: form, Payer: fi.Payer, Amount: fi.Gross})
		}
		tips := fi.Tips
		if tips.Cents == 0 {
			tips = fi.QualifiedTips
		}
		if tips.Cents != 0 {
			cb.Tips = append(cb.Tips, calc.PayerTip{PayerTIN: fi.PayerTIN, Amount: tips})
		}
	}
	if inv := e.Inventory; inv != nil {
		method := inv.Method
		if method == "lowerOfCostOrMarket" {
			method = "lower"
		}
		cb.Inventory = &calc.Inventory{Method: method, ValuationChanged: inv.ValuationChanged,
			Beginning: amt("inventory.beginning", inv.Beginning), Purchases: amt("inventory.purchases", inv.Purchases),
			Labor: amt("inventory.labor", inv.Labor), Materials: amt("inventory.materials", inv.Materials),
			OtherCosts: amt("inventory.otherCosts", inv.OtherCosts), Ending: amt("inventory.ending", inv.Ending)}
	}
	x := e.Expenses
	ex := func(key string, c model.Cents) calc.Amount { return amt("expenses."+key, c) }
	cb.Expenses = calc.BusinessExpenses{
		Advertising: ex("advertising", x.Advertising), Commissions: ex("commissions", x.Commissions),
		ContractLabor: ex("contractLabor", x.ContractLabor), Depletion: ex("depletion", x.Depletion),
		Depreciation: ex("depreciation", x.Depreciation), EmployeeBenefits: ex("employeeBenefits", x.EmployeeBenefits),
		Insurance: ex("insurance", x.Insurance), MortgageInterest: ex("mortgageInterest", x.MortgageInterest),
		VehicleLoanInterest: ex("vehicleLoanInterest", x.VehicleLoanInterest), OtherInterest: ex("otherInterest", x.OtherInterest),
		Legal: ex("legal", x.Legal), Office: ex("office", x.Office), PensionPlans: ex("pensionPlans", x.PensionPlans),
		RentVehicles: ex("rentVehicles", x.RentVehicles), RentProperty: ex("rentProperty", x.RentProperty),
		Repairs: ex("repairs", x.Repairs), Supplies: ex("supplies", x.Supplies), TaxesLicenses: ex("taxesLicenses", x.TaxesLicenses),
		Travel: ex("travel", x.Travel), Meals: ex("meals", x.Meals), Utilities: ex("utilities", x.Utilities),
		Wages: ex("wages", x.Wages), EnergyBuildings: ex("energyBuildings", x.EnergyBuildings),
	}
	for j, o := range e.OtherExpenses {
		if o.Amount != 0 {
			cb.OtherExpenses = append(cb.OtherExpenses, calc.OtherExpense{Description: o.Description, Amount: amt(fmt.Sprintf("otherExpenses.%d.amount", j), o.Amount)})
		}
	}
	for j, v := range e.Vehicles {
		cb.Vehicles = append(cb.Vehicles, calc.Vehicle{
			Description: v.Description, PlacedInService: v.PlacedInService, BusinessMiles: int64(v.BusinessMiles),
			CommutingMiles: int64(v.CommutingMiles), OtherMiles: int64(v.OtherMiles), Method: v.Method,
			ActualExpenses:   amt(fmt.Sprintf("vehicles.%d.actualExpenses", j), v.ActualExpenses),
			ParkingTolls:     amt(fmt.Sprintf("vehicles.%d.parkingTolls", j), v.ParkingTolls),
			AvailableOffDuty: v.AvailableOffDuty, AnotherVehicle: v.AnotherVehicle, Evidence: v.Evidence, EvidenceWritten: v.EvidenceWritten,
		})
	}
	if h := e.HomeOffice; h != nil {
		cb.HomeOffice = &calc.HomeOffice{HomeSquareFeet: int64(h.HomeSquareFeet), BusinessSquareFeet: int64(h.BusinessSquareFeet)}
	}
	return cb
}

// iraFacts fills Forms 8606 and 5329's input (calc.IRAFacts) for each person
// with IRA money: last year's after-tax money (basis), contributions made
// after December 31 for the year, the year-end value, Roth bases and the
// first Roth year printed on a Form 1099-R.
//
// Last year's year-end balance from Planning details stays out of the
// return: Planning details are used only by Plan (final-ux 3.5), and a
// required withdrawal is a check and a strategy (R06, S11), not a tax on the
// return, which the year isn't over to judge. It is kept in Facts.IRAs.
func (b *builder) iraFacts() {
	ira := map[string]*model.IRAPerson{}
	for i := range b.d.Sections.IRA.People {
		ira[b.d.Sections.IRA.People[i].Person] = &b.d.Sections.IRA.People[i]
	}
	for _, person := range []string{model.PersonTaxpayer, model.PersonSpouse} {
		if person == model.PersonSpouse && b.d.People.Spouse == nil {
			continue
		}
		var facts *IRAFacts
		for i := range b.res.Facts.IRAs {
			if b.res.Facts.IRAs[i].Person == person {
				facts = &b.res.Facts.IRAs[i]
			}
		}
		cf := calc.IRAFacts{}
		if facts != nil {
			cf.Basis, cf.YearEndValue = facts.Basis, facts.YearEndValue
			cf.RothBasis, cf.RothConversionBasis = facts.RothContributions, facts.RothConversions
			if cf.RothBasis.Cents == 0 {
				cf.RothBasis = calc.Amount{}
			}
			if cf.RothConversionBasis.Cents == 0 {
				cf.RothConversionBasis = calc.Amount{}
			}
			var late []calc.Amount
			for _, c := range facts.Traditional {
				if t, err := time.Parse(time.DateOnly, c.Date); err == nil && t.Year() > b.year {
					late = append(late, c.Amount)
				}
			}
			cf.ContributionsAfterYearEnd = b.sectionSum(model.SectionIRA, person+".afterYearEnd", fmt.Sprintf("Traditional IRA contributions for %d made in %d", b.year, b.year+1), person, late)
		}
		if p := ira[person]; p != nil && p.YearEndValue != 0 && cf.YearEndValue.Cents == 0 {
			cf.YearEndValue = calc.Amount{Cents: int64(p.YearEndValue)}
		}
		// An omitted balance is not a known zero. Until it is answered,
		// keep the payout taxable instead of silently consuming all the
		// household's after-tax basis. The D06 question blocks a final copy.
		if facts != nil && len(facts.Distributions) > 0 && cf.Basis.Cents > 0 && !b.iraValueKnown(person) {
			cf.Basis = calc.Amount{}
		}
		for _, doc := range b.docs {
			if !doc.counts() || doc.Owner != person {
				continue
			}
			var r *model.Boxes1099R
			switch x := doc.body.(type) {
			case *model.Form1099R:
				r = &x.Boxes1099R
			case *model.CompositeStatement:
				if x.R != nil && x.R.Person == person {
					r = &x.R.Boxes1099R
				}
			}
			if r != nil && r.FirstRothYear >= 1998 && r.FirstRothYear <= b.year && (cf.FirstRothYear == 0 || r.FirstRothYear < cf.FirstRothYear) {
				cf.FirstRothYear = r.FirstRothYear
			}
		}
		if cf.Basis.Cents == 0 && cf.YearEndValue.Cents == 0 && cf.RothBasis.Cents == 0 && cf.RothConversionBasis.Cents == 0 &&
			cf.ContributionsAfterYearEnd.Cents == 0 && cf.FirstRothYear == 0 {
			continue
		}
		b.l.iraFacts = append(b.l.iraFacts, tagged[calc.IRAFacts]{w: b.whoPerson(person), v: cf})
	}
	b.priorIRABalances()
}

// priorIRABalances keeps last year's December 31 traditional IRA balances of
// Planning details in Facts.IRAs, for Plan only.
func (b *builder) priorIRABalances() {
	for _, person := range []string{model.PersonTaxpayer, model.PersonSpouse} {
		var parts []calc.Amount
		for i, bal := range b.d.Sections.Planning.RetirementBalances {
			if bal.Person == person && bal.Kind == "traditionalIra" && bal.Balance != 0 {
				parts = append(parts, b.section(model.SectionPlanning, TopicPlanning, fmt.Sprintf("retirementBalances.%d.balance", i),
					fmt.Sprintf("Traditional IRAs on Dec 31, %d", b.year-1), person, bal.Balance, FamilyRetirement,
					nowhere("Used only by Plan, for the required withdrawal.")))
			}
		}
		if len(parts) > 0 {
			b.iraPerson(person).PriorYearEndValue = b.sectionSum(model.SectionPlanning, person+".retirementBalances",
				fmt.Sprintf("Traditional IRAs on Dec 31, %d", b.year-1), person, parts)
		}
	}
}

// dueDate is the day to file the year's return and pay: April 15 of the next
// year, or the next business day (filing.Dates).
func (b *builder) dueDate() time.Time {
	if y, err := filing.Dates(b.year); err == nil {
		return y.File.Date.Time
	}
	return time.Date(b.year+1, time.April, 15, 0, 0, 0, 0, time.UTC)
}

// scheduleCLine is where a business amount of the Details goes on Schedule C.
func (b *builder) scheduleCLine(path string) dest {
	lines := map[string]string{
		"grossReceipts": "1", "returns": "2", "otherIncome": "6",
		"expenses.advertising": "8", "expenses.commissions": "10", "expenses.contractLabor": "11", "expenses.depletion": "12",
		"expenses.depreciation": "13", "expenses.employeeBenefits": "14", "expenses.insurance": "15", "expenses.mortgageInterest": "16a",
		"expenses.vehicleLoanInterest": b.pick("16b", "16b"), "expenses.otherInterest": b.pick("16b", "16c"), "expenses.legal": "17",
		"expenses.office": "18", "expenses.pensionPlans": "19", "expenses.rentVehicles": "20a", "expenses.rentProperty": "20b",
		"expenses.repairs": "21", "expenses.supplies": "22", "expenses.taxesLicenses": "23", "expenses.travel": "24a",
		"expenses.utilities": "25", "expenses.wages": "26", "expenses.energyBuildings": "27a",
		"inventory.beginning": "35", "inventory.purchases": "36", "inventory.labor": "37", "inventory.materials": "38",
		"inventory.otherCosts": "39", "inventory.ending": "41",
	}
	switch {
	case path == "expenses.meals":
		return via("f1040sc", "24b", FamilyOther) // half of what was paid
	case path == "healthInsurance":
		return via("f1040s1", "17", FamilyOther)
	case path == "propertyBasis":
		return via("f8995a", "", FamilyOther)
	case strings.HasPrefix(path, "otherExpenses."):
		return via("f1040sc", "48", FamilyOther)
	case strings.HasPrefix(path, "vehicles."):
		return via("f1040sc", "9", FamilyOther)
	}
	if l, ok := lines[path]; ok {
		if b.year < 2026 && path == "expenses.vehicleLoanInterest" {
			return via("f1040sc", "16b", FamilyOther) // part of other interest on the 2025 form
		}
		return to("f1040sc", l, FamilyOther)
	}
	return via("f1040sc", "", FamilyOther)
}

// paymentForms fills the input of Forms 8889, 2210, 1040-ES, 4868 and 8283
// (calc.PaymentForms): each person's health savings account, the dated
// estimated payments, last year's tax for the penalty-free amount, the
// extension, and the gifts of items and stock.
func (b *builder) paymentForms() {
	for _, h := range b.res.Facts.HSA {
		cp := calc.HSAPerson{MedicareStart: h.MedicareStart, FundingDistribution: h.Funding}
		if len(h.Coverage) == 12 {
			cp.Coverage = append([]string(nil), h.Coverage...)
		}
		if !validDate(cp.MedicareStart) {
			cp.MedicareStart = ""
		}
		if p := b.personModel(h.Person); p != nil {
			cp.Disabled = p.Disabled
		}
		var direct []calc.Amount
		for _, d := range h.Direct {
			direct = append(direct, d.Amount)
		}
		idx := b.hsaIndex(h.Person)
		cp.Contributions = b.sectionSum(model.SectionHSA, fmt.Sprintf("people.%d.contributions", idx), "HSA contributions made directly", h.Person, direct)
		for _, d := range h.Distributions {
			hd := calc.HSADistribution{Gross: d.Gross, EarningsOnExcess: d.ExcessEarnings, RolledOver: d.RolledOver}
			switch d.Code {
			case "1", "2", "3", "4", "5", "6":
				hd.Code = d.Code
			}
			switch {
			case d.AllMedical != nil && *d.AllMedical:
				hd.Medical = calc.Amount{Cents: d.Gross.Cents - d.RolledOver.Cents, Src: d.Gross.Src}
			case d.AllMedical != nil:
				hd.Medical = d.MedicalAmount
			}
			if hd.Medical.Cents < 0 {
				hd.Medical = calc.Amount{}
			}
			for _, doc := range b.docs {
				if doc.ID == d.DocumentID {
					hd.Payer = doc.issuer
				}
			}
			cp.Distributions = append(cp.Distributions, hd)
		}
		b.l.hsa = append(b.l.hsa, tagged[calc.HSAPerson]{w: b.whoPerson(h.Person), v: cp})
	}
	if b.status == "mfs" {
		b.jointTaxShare()
	}
	ly := b.res.LastYear
	if ly.TotalTax.Known || ly.AGI.Known {
		tax := ly.PenaltyTax
		if !tax.Known {
			tax = ly.TotalTax
		}
		b.l.priorTax = &calc.PriorYearTax{
			Tax:              calc.Amount{Cents: tax.Cents, Src: tax.Src},
			AGI:              calc.Amount{Cents: ly.AGI.Cents, Src: ly.AGI.Src},
			NoFullYearReturn: ly.FullYearReturn != nil && !*ly.FullYearReturn,
			Joint:            ly.FilingStatus == "mfj",
		}
	}
	pr := b.d.Sections.Print
	if pr.Extension.Include {
		b.l.extension = calc.Extension{Request: true, OutOfCountry: pr.Extension.OutOfCountry}
		if pr.Extension.Paying > 0 {
			// The amount sent with Form 4868 (its line 7) is a payment on the
			// return, Schedule 3 line 10; Form 4868 leaves line 10 out of its
			// own line 5.
			a := b.section(model.SectionPrint, TopicChoices, "extension.paying", "Paid with the extension request (Form 4868)", "", pr.Extension.Paying, FamilyPaid,
				to("f1040s3", "10", FamilyPaid))
			b.l.extension.Paying = &a
			b.l.add("payments.extensionPayment", b.returnWho(), a)
			if due := b.dueDate(); pr.Filed == nil && b.today.Format(time.DateOnly) <= due.Format(time.DateOnly) {
				b.sectionEstimate(StatusItem{ID: "estimate:section:print:extension", Topic: TopicChoices, Section: model.SectionPrint,
					Field: "extension.paying", Cents: a.Cents, Assumption: fmt.Sprintf("Counted as paid by %s.", due.Format("Jan 2, 2006")),
					Title: fmt.Sprintf("The payment of %s with the extension request is planned, not paid yet", money(a.Cents))}, a.Src)
			}
		}
	}
	if pr.Filed != nil && validDate(pr.Filed.Date) {
		b.l.filed = pr.Filed.Date
	}
	b.l.asOf = b.today.Format(time.DateOnly)
	for i, g := range b.d.Sections.Charity.Gifts {
		if g.Kind != "items" && g.Kind != "stock" || g.Amount == 0 {
			continue
		}
		ng := calc.NoncashGift{
			Donee: g.Organization, DoneeAddress: g.OrganizationAddress, Description: g.Description, Vehicle: g.Vehicle, VIN: g.VIN,
			Date: g.Date, HowAcquired: g.HowAcquired, Method: g.ValueMethod, PubliclyTraded: g.Kind == "stock",
			Value: calc.Amount{Cents: int64(g.Amount), Src: sectionSrc(model.SectionCharity, fmt.Sprintf("gifts.%d.amount", i))},
			Cost:  calc.Amount{Cents: int64(g.CostBasis)},
		}
		if !validDate(ng.Date) {
			ng.Date = ""
		}
		if validDate(g.DateAcquired) {
			ng.Acquired = g.DateAcquired
		}
		b.l.noncash = append(b.l.noncash, tagged[calc.NoncashGift]{w: b.paidBy(g.PaidBy), v: ng})
	}
}

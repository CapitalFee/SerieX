package calc

import (
	"strings"
	"testing"
)

// seBakery is a Schedule C with every part filled, used for 2025 and 2026.
func seBakery() Business {
	late := int64(3000)
	return Business{
		Owner: Taxpayer, Name: "Rosa's Bakery", Description: "Bakery and cafe", Code: "722-515", EIN: "98-7654321",
		Address:          BusinessAddress{Street: "12 Main St", Apt: "Suite 4", City: "Springfield", State: "IL", ZIP: "62701"},
		AccountingMethod: "accrual", MateriallyParticipated: seYes(), StartedThisYear: true, Payments1099Required: seYes(), Filed1099s: seNo(),
		Receipts: []Receipt{
			{Form: "1099-NEC", Payer: "Acme Catering", Amount: Dollars(48000).From("doc:1/box1")},
			{Form: "1099-K", Payer: "Stripe", Amount: Cents(1250040).From("doc:2/box1a")},
			{Payer: "Cash sales", Amount: Cents(123456)},
		},
		Returns:     Cents(73496),
		OtherIncome: Dollars(250),
		Inventory: &Inventory{Method: "cost", ValuationChanged: seNo(), Beginning: Dollars(2000), Purchases: Dollars(5000),
			Materials: Cents(50040), OtherCosts: Cents(9960), Ending: Dollars(1600)},
		Expenses: BusinessExpenses{Advertising: Dollars(1000), Commissions: Dollars(200), ContractLabor: Dollars(3000), Depreciation: Dollars(1500),
			Insurance: Dollars(900), VehicleLoanInterest: Dollars(600), OtherInterest: Dollars(150), Legal: Dollars(800), Office: Dollars(400),
			RentProperty: Dollars(6000), Repairs: Dollars(300), Supplies: Dollars(700), TaxesLicenses: Dollars(450), Travel: Dollars(1200),
			Meals: Dollars(999), Utilities: Dollars(1100)},
		OtherExpenses: []OtherExpense{{Description: "Software subscriptions", Amount: Cents(60049)}, {Description: "Bank fees", Amount: Cents(12050)}},
		Vehicles: []Vehicle{{Description: "2023 delivery van", PlacedInService: "2023-03-15", BusinessMiles: 8000, BusinessMilesLate: &late,
			CommutingMiles: 500, OtherMiles: 2500, ParkingTolls: Cents(12050), AvailableOffDuty: seNo(), AnotherVehicle: seYes(), Evidence: seYes(), EvidenceWritten: seYes()}},
		HomeOffice: &HomeOffice{HomeSquareFeet: 2000, BusinessSquareFeet: 350},
	}
}

// Schedule C, every part, by hand (2026 Schedule C and its instructions).
func TestScheduleC2026(t *testing.T) {
	selfEmploymentOnly(t)
	res := mustCompute(t, Input{Year: 2026, FilingStatus: "single", Taxpayer: person("1975-01-01"),
		SelfEmployment: SelfEmploymentItems{Businesses: []Business{seBakery()}}})
	sc := seForm(res, "f1040sc", "taxpayer", 0)
	// Line 1: 48,000 + 12,500.40 + 1,234.56 = 61,734.96, so 61,735. Line 2:
	// 734.96, so 735; line 3 = 61,000. Part III: 2,000 + 5,000 + 500 (500.40)
	// + 100 (99.60) = 7,600 on line 40, less 1,600 = 6,000 on line 42 and
	// line 4. Line 5 = 55,000; line 6 = 250; line 7 = 55,250.
	// Line 9: 5,000 miles to June 30 at 72.5 cents = 3,625 and 3,000 miles
	// from July 1 at 76 cents = 2,280, plus 120.50 of parking and tolls:
	// 6,025.50, so 6,026. Line 24b: 999 x 50% = 499.50, so 500. Part V:
	// 600.49 (600) + 120.50 (121) = 721 on lines 48 and 27b. Line 28 =
	// 1,000 + 6,026 + 200 + 3,000 + 1,500 + 900 + 600 + 150 + 800 + 400 +
	// 6,000 + 300 + 700 + 450 + 1,200 + 500 + 1,100 + 721 = 25,547; line 29
	// = 29,703. Line 30: 350 square feet, at most 300, times $5 = 1,500;
	// line 31 = 28,203.
	seLines(t, "2026 Schedule C", sc, map[string]int64{
		"1": 61735, "2": 735, "3": 61000, "35": 2000, "36": 5000, "38": 500, "39": 100, "40": 7600, "41": 1600, "42": 6000, "4": 6000,
		"5": 55000, "6": 250, "7": 55250, "8": 1000, "9": 6026, "10": 200, "11": 3000, "13": 1500, "15": 900, "16a": 0, "16b": 600, "16c": 150,
		"17": 800, "18": 400, "20b": 6000, "21": 300, "22": 700, "23": 450, "24a": 1200, "24b": 500, "25": 1100, "partV.row1.amount": 600,
		"partV.row2.amount": 121, "48": 721, "27b": 721, "28": 25547, "29": 29703, "ws.som.1": 29703, "ws.som.2": 300, "ws.som.4": 1500,
		"ws.som.5": 1500, "30": 1500, "31": 28203,
	})
	seText(t, "2026 Schedule C", sc, map[string]string{"A": "Bakery and cafe", "B": "722515", "C": "Rosa's Bakery", "D": "98-7654321",
		"E.street": "12 Main St", "E.apt": "Suite 4", "E.city": "Springfield", "E.state": "IL", "E.zip": "62701",
		"30.a": "2000", "30.b": "350", "43.month": "03", "43.day": "15", "43.year": "2023", "44a": "8000", "44b": "500", "44c": "2500",
		"partV.row1.description": "Software subscriptions", "partV.row2.description": "Bank fees"})
	seChecks(t, "2026 Schedule C", sc, "F.accrual", "G.yes", "H", "I.yes", "J.no", "33a", "34.no", "45.no", "46.yes", "47a.yes", "47b.yes")
	if sc.Checks["32a"] || sc.Checks["32b"] || sc.Checks["1.statutory_employee"] {
		t.Errorf("unexpected checks %v", sc.Checks)
	}
	expect(t, res, "f1040s1", map[string]int64{"3": 28203})
	// Source references reach the explanations.
	e := sc.Explain["1"]
	if len(e.Inputs) != 3 || e.Inputs[0].Src != "doc:1/box1" || e.Inputs[1].Src != "doc:2/box1a" || !strings.Contains(e.Ref, "2026 Schedule C, line 1") {
		t.Errorf("line 1 explanation %+v", e)
	}
	if strings.Contains(e.Ref, "draft") {
		t.Errorf("the 2026 Schedule C is final, not a draft: %q", e.Ref)
	}
	if !seNote(res, NoteUnsupported, "Form 4562") {
		t.Error("missing the Form 4562 note for depreciation")
	}
	if l := sc.Explain["31"].Inputs; len(l) != 2 || l[0].Line != "f1040sc@taxpayer:29" {
		t.Errorf("line 31 inputs %+v", l)
	}
}

// The 2025 form: line 16b holds all other interest (vehicle loans
// included), the address has one city line, and the mileage rate is 70
// cents all year.
func TestScheduleC2025(t *testing.T) {
	selfEmploymentOnly(t)
	res := mustCompute(t, Input{Year: 2025, FilingStatus: "single", Taxpayer: person("1975-01-01"),
		SelfEmployment: SelfEmploymentItems{Businesses: []Business{seBakery()}}})
	sc := seForm(res, "f1040sc", "taxpayer", 0)
	// Line 9: 8,000 x 70 cents = 5,600 + 120.50 = 5,720.50, so 5,721.
	// Line 16b = 600 + 150 = 750. Line 28 = 25,547 - 6,026 + 5,721 =
	// 25,242; line 29 = 55,250 - 25,242 = 30,008; line 31 = 28,508.
	seLines(t, "2025 Schedule C", sc, map[string]int64{"9": 5721, "16b": 750, "16c": 0, "28": 25242, "29": 30008, "30": 1500, "31": 28508})
	if _, ok := sc.Lines["16c"]; ok {
		t.Error("the 2025 form has no line 16c")
	}
	seText(t, "2025 Schedule C", sc, map[string]string{"E.street": "12 Main St, Suite 4", "E.city_state_zip": "Springfield, IL 62701"})
	if !strings.Contains(sc.Explain["24b"].Ref, "2025 Instructions for Schedule C") {
		t.Errorf("line 24b reference %q", sc.Explain["24b"].Ref)
	}
}

// Standard mileage when the miles on each side of the July 1, 2026 rate
// change are not known: they are spread over the days of the year.
func TestScheduleCMileageSplit(t *testing.T) {
	selfEmploymentOnly(t)
	b := seShop(Taxpayer, "Courier", 30000, BusinessExpenses{})
	b.Vehicles = []Vehicle{{BusinessMiles: 12000}, {Description: "Second car", Method: "actual", ActualExpenses: Cents(80025)}}
	res := mustCompute(t, Input{Year: 2026, FilingStatus: "single", Taxpayer: person("1990-01-01"), SelfEmployment: SelfEmploymentItems{Businesses: []Business{b}}})
	// From July 1 to December 31 there are 184 of 365 days: 12,000 x 184 /
	// 365 = 6,049.3, so 6,049 miles at 76 cents (4,597.24) and 5,951 at 72.5
	// cents (4,314.475); the second car's actual costs are 800.25. Line 9 =
	// 9,711.965, so 9,712.
	seLines(t, "mileage split", seForm(res, "f1040sc", "taxpayer", 0), map[string]int64{"9": 9712})
	if !seNote(res, NoteAssumption, "6,049 of 12,000 miles", "July 1, 2026") {
		t.Errorf("missing the split note: %v", res.Notes)
	}
	if !seNote(res, NoteAssumption, "room for one vehicle") {
		t.Error("missing the note for the second vehicle")
	}
}

// Business use of the home by the simplified method: the IRS examples of
// part-year use in the 2026 Instructions for Schedule C (draft), the
// 300-square-foot limit shared by two businesses, and the gross income
// limitation.
func TestScheduleCHomeOffice(t *testing.T) {
	selfEmploymentOnly(t)
	run := func(byMonth []int64) *Form {
		b := seShop(Taxpayer, "Studio", 40000, BusinessExpenses{})
		b.HomeOffice = &HomeOffice{HomeSquareFeet: 2400, ByMonth: byMonth}
		res := mustCompute(t, Input{Year: 2026, FilingStatus: "single", Taxpayer: person("1990-01-01"), SelfEmployment: SelfEmploymentItems{Businesses: []Business{b}}})
		return seForm(res, "f1040sc", "taxpayer", 0)
	}
	// Example 1, Finley: 400 square feet from July 20 (August to December
	// count), at most 300 a month: (300 x 5) / 12 = 125 square feet, $625.
	seLines(t, "Finley", run([]int64{0, 0, 0, 0, 0, 0, 0, 400, 400, 400, 400, 400}), map[string]int64{"ws.som.2": 125, "ws.som.4": 625, "30": 625})
	// Example 2, Riley: 100 square feet May to July, 350 (so 300) from
	// August: (300 + 1,500) / 12 = 150 square feet, $750.
	seLines(t, "Riley", run([]int64{0, 0, 0, 0, 100, 100, 100, 350, 350, 350, 350, 350}), map[string]int64{"ws.som.2": 150, "ws.som.4": 750, "30": 750})
	// Example 3, Carter: 300 square feet January to July in the old home:
	// 2,100 / 12 = 175 square feet, $875 (the new home is on Form 8829).
	seLines(t, "Carter", run([]int64{300, 300, 300, 300, 300, 300, 300, 0, 0, 0, 0, 0}), map[string]int64{"ws.som.2": 175, "ws.som.4": 875, "30": 875})

	// Months: 200 square feet for the last 6 months: 1,200 / 12 = 100, $500.
	b := seShop(Taxpayer, "Studio", 40000, BusinessExpenses{})
	b.HomeOffice = &HomeOffice{HomeSquareFeet: 1500, BusinessSquareFeet: 200, Months: 6}
	res := mustCompute(t, Input{Year: 2026, FilingStatus: "single", Taxpayer: person("1990-01-01"), SelfEmployment: SelfEmploymentItems{Businesses: []Business{b}}})
	seLines(t, "six months", seForm(res, "f1040sc", "taxpayer", 0), map[string]int64{"ws.som.2": 100, "30": 500})
	// An average that is not whole: 250 square feet for the last 5 months,
	// 1,250 / 12 = 104.17 square feet, shown as 104 on line 2; line 4 uses
	// it before rounding: 1,250 x $5 / 12 = 520.83, so $521.
	b.HomeOffice = &HomeOffice{HomeSquareFeet: 1500, BusinessSquareFeet: 250, Months: 5}
	res = mustCompute(t, Input{Year: 2026, FilingStatus: "single", Taxpayer: person("1990-01-01"), SelfEmployment: SelfEmploymentItems{Businesses: []Business{b}}})
	five := seForm(res, "f1040sc", "taxpayer", 0)
	seLines(t, "five months", five, map[string]int64{"ws.som.2": 104, "ws.som.4": 521, "ws.som.5": 521, "30": 521})
	if !strings.Contains(five.Explain["ws.som.2"].Formula, "104.17 square feet, shown rounded") || !strings.Contains(five.Explain["ws.som.4"].Formula, "before rounding (104.17 square feet)") {
		t.Errorf("five months: formulas %q / %q", five.Explain["ws.som.2"].Formula, five.Explain["ws.som.4"].Formula)
	}
	for _, k := range []string{"ws.som.4", "ws.som.5"} {
		seCheckInputs(t, "five months", res, five, k, false, false)
	}

	// Two businesses of one person share the 300 square feet: the first
	// uses 250 ($1,250), the second gets the 50 left ($250).
	a := seShop(Taxpayer, "Design", 30000, BusinessExpenses{})
	a.HomeOffice = &HomeOffice{HomeSquareFeet: 2000, BusinessSquareFeet: 250}
	c := seShop(Taxpayer, "Tutoring", 20000, BusinessExpenses{})
	c.HomeOffice = &HomeOffice{HomeSquareFeet: 2000, BusinessSquareFeet: 200}
	res = mustCompute(t, Input{Year: 2026, FilingStatus: "single", Taxpayer: person("1990-01-01"), SelfEmployment: SelfEmploymentItems{Businesses: []Business{a, c}}})
	seLines(t, "first business", seForm(res, "f1040sc", "taxpayer", 0), map[string]int64{"ws.som.2": 250, "30": 1250})
	seLines(t, "second business", seForm(res, "f1040sc", "taxpayer", 1), map[string]int64{"ws.som.2": 50, "30": 250})

	// The gross income limitation: tentative profit 800 (2,000 - 1,200)
	// limits the 1,500 figured; the 700 over it is lost; line 31 = 0.
	d := seShop(Taxpayer, "Crafts", 2000, BusinessExpenses{Supplies: Dollars(1200)})
	d.HomeOffice = &HomeOffice{HomeSquareFeet: 1200, BusinessSquareFeet: 300}
	res = mustCompute(t, Input{Year: 2026, FilingStatus: "single", Taxpayer: person("1990-01-01"), SelfEmployment: SelfEmploymentItems{Businesses: []Business{d}}})
	seLines(t, "limited", seForm(res, "f1040sc", "taxpayer", 0), map[string]int64{"29": 800, "ws.som.1": 800, "ws.som.4": 1500, "ws.som.5": 800, "30": 800, "31": 0})
	if !seNote(res, NoteLimit, "$700 of the $1,500") {
		t.Errorf("missing the limitation note: %v", res.Notes)
	}
}

// A statutory employee's pay goes on its own Schedule C (line 1 box
// checked), not on Form 1040 line 1a; it owes no self-employment tax and is
// qualified business income.
func TestScheduleCStatutoryEmployee(t *testing.T) {
	selfEmploymentOnly(t)
	b := seStatutory(Taxpayer, "Lifeline Insurance", 52000)
	b.Receipts[0].Amount = Dollars(52000).From("doc:9/box1")
	b.Expenses.Travel = Dollars(2000)
	in := Input{Year: 2026, FilingStatus: "single", Taxpayer: person("1975-01-01"),
		W2s: []W2{{Owner: Taxpayer, Employer: "Lifeline Insurance", FedWithheld: Dollars(4000), SSWages: Dollars(52000), SSTax: Dollars(3224),
			MedicareWages: Dollars(52000), MedicareTax: Dollars(754)}},
		SelfEmployment: SelfEmploymentItems{Businesses: []Business{b}}}
	res := mustCompute(t, in)
	sc := seForm(res, "f1040sc", "taxpayer", 0)
	seLines(t, "statutory Schedule C", sc, map[string]int64{"1": 52000, "28": 2000, "29": 50000, "31": 50000})
	seChecks(t, "statutory Schedule C", sc, "1.statutory_employee")
	// Line 1a stays 0; the W-2's withholding is still line 25a. Qualified
	// business income 50,000; taxable income before the deduction 50,000 -
	// 16,100 = 33,900: line 5 = 10,000, line 14 = 6,780, so 6,780.
	expect(t, res, "f1040", map[string]int64{"1a": 0, "8": 50000, "25a": 4000, "13b": 6780})
	expect(t, res, "f1040s1", map[string]int64{"3": 50000, "15": 0})
	expect(t, res, "f8995", map[string]int64{"1i.c": 50000, "5": 10000, "11": 33900, "14": 6780, "17": 6780})
	if attached(res, "f1040sse") {
		t.Error("statutory employee pay needs no Schedule SE")
	}
	// Box 1 left in the W-2 as well would count the pay twice.
	in.W2s[0].Wages = Dollars(52000).From("doc:9/box1")
	seField(t, in, "w2s[0].wages")
}

// A loss: line 32a or 32b, and the notes for the limits SerieX does not
// figure.
func TestScheduleCLoss(t *testing.T) {
	selfEmploymentOnly(t)
	b := seShop(Taxpayer, "Pottery", 5000, BusinessExpenses{Supplies: Dollars(8000)})
	res := mustCompute(t, Input{Year: 2026, FilingStatus: "single", Taxpayer: person("1990-01-01"),
		W2s: []W2{w2(Taxpayer, 60000)}, SelfEmployment: SelfEmploymentItems{Businesses: []Business{b}}})
	sc := seForm(res, "f1040sc", "taxpayer", 0)
	seLines(t, "loss", sc, map[string]int64{"31": -3000})
	seChecks(t, "loss", sc, "32a")
	expect(t, res, "f1040s1", map[string]int64{"3": -3000})
	if !seNote(res, NoteAssumption, "assumed to be at risk") || !seNote(res, NoteLimit, "no net profit") {
		t.Errorf("notes %v", res.Notes)
	}
	b.AtRisk = "some"
	b.MateriallyParticipated = seNo()
	res = mustCompute(t, Input{Year: 2026, FilingStatus: "single", Taxpayer: person("1990-01-01"),
		W2s: []W2{w2(Taxpayer, 60000)}, SelfEmployment: SelfEmploymentItems{Businesses: []Business{b}}})
	seChecks(t, "loss not at risk", seForm(res, "f1040sc", "taxpayer", 0), "32b", "G.no")
	if !seNote(res, NoteUnsupported, "Form 6198") || !seNote(res, NoteUnsupported, "Form 8582") {
		t.Errorf("notes %v", res.Notes)
	}
}

// More than nine other expenses share the last row of Part V.
func TestScheduleCOtherExpenses(t *testing.T) {
	selfEmploymentOnly(t)
	b := seShop(Taxpayer, "Agency", 50000, BusinessExpenses{})
	for i := 0; i < 11; i++ {
		b.OtherExpenses = append(b.OtherExpenses, OtherExpense{Description: "Expense " + string(rune('A'+i)), Amount: Dollars(100)})
	}
	res := mustCompute(t, Input{Year: 2026, FilingStatus: "single", Taxpayer: person("1990-01-01"), SelfEmployment: SelfEmploymentItems{Businesses: []Business{b}}})
	sc := seForm(res, "f1040sc", "taxpayer", 0)
	seLines(t, "Part V", sc, map[string]int64{"partV.row8.amount": 100, "partV.row9.amount": 300, "48": 1100, "27b": 1100})
	seText(t, "Part V", sc, map[string]string{"partV.row9.description": "3 other expenses (see attached statement)"})
	if _, ok := sc.Lines["partV.row10.amount"]; ok {
		t.Error("the form has nine rows")
	}
}

// Federal tax withheld on Forms 1099-NEC, 1099-MISC and 1099-K goes on
// Form 1040 line 25b.
func TestWithheld1099(t *testing.T) {
	selfEmploymentOnly(t)
	res := mustCompute(t, Input{Year: 2026, FilingStatus: "single", Taxpayer: person("1990-01-01"),
		SelfEmployment: SelfEmploymentItems{Businesses: []Business{seShop(Taxpayer, "Studio", 20000, BusinessExpenses{})},
			Withheld1099: []FormWithholding{{Form: "1099-NEC", Payer: "Acme", Amount: Dollars(500).From("doc:4/box4")}, {Form: "1099-K", Payer: "Stripe", Amount: Cents(12040)}}}})
	// 500 + 120.40 = 620.40, so 620.
	expect(t, res, "f1040", map[string]int64{"25b": 620, "25d": 620})
	e := res.Form("f1040").Explain["25b"]
	if len(e.Inputs) != 2 || e.Inputs[0].Label != "1099-NEC box 4, Acme" || e.Inputs[0].Src != "doc:4/box4" {
		t.Errorf("line 25b inputs %+v", e.Inputs)
	}
}

// Bad self-employment input is refused at its field.
func TestSelfEmploymentInputErrors(t *testing.T) {
	base := func(mod func(*SelfEmploymentItems)) Input {
		se := SelfEmploymentItems{Businesses: []Business{seShop(Taxpayer, "Studio", 20000, BusinessExpenses{})}}
		mod(&se)
		return Input{Year: 2026, FilingStatus: "single", Taxpayer: person("1990-01-01"), SelfEmployment: se}
	}
	cases := map[string]func(*SelfEmploymentItems){
		"selfEmployment.businesses[0].owner":                     func(s *SelfEmploymentItems) { s.Businesses[0].Owner = Spouse },
		"selfEmployment.businesses[0].accountingMethod":          func(s *SelfEmploymentItems) { s.Businesses[0].AccountingMethod = "barter" },
		"selfEmployment.businesses[0].atRisk":                    func(s *SelfEmploymentItems) { s.Businesses[0].AtRisk = "none" },
		"selfEmployment.businesses[0].receipts[0].form":          func(s *SelfEmploymentItems) { s.Businesses[0].Receipts[0].Form = "1099-X" },
		"selfEmployment.businesses[0].receipts[0].amount":        func(s *SelfEmploymentItems) { s.Businesses[0].Receipts[0].Amount = Dollars(-5) },
		"selfEmployment.businesses[0].expenses.supplies":         func(s *SelfEmploymentItems) { s.Businesses[0].Expenses.Supplies = Dollars(-1) },
		"selfEmployment.businesses[0].otherExpenses[0].amount":   func(s *SelfEmploymentItems) { s.Businesses[0].OtherExpenses = []OtherExpense{{Amount: Dollars(-1)}} },
		"selfEmployment.businesses[0].inventory.ending":          func(s *SelfEmploymentItems) { s.Businesses[0].Inventory = &Inventory{Ending: Dollars(-1)} },
		"selfEmployment.businesses[0].inventory.method":          func(s *SelfEmploymentItems) { s.Businesses[0].Inventory = &Inventory{Method: "fifo"} },
		"selfEmployment.businesses[0].vehicles[0].method":        func(s *SelfEmploymentItems) { s.Businesses[0].Vehicles = []Vehicle{{Method: "lease"}} },
		"selfEmployment.businesses[0].vehicles[0].businessMiles": func(s *SelfEmploymentItems) { s.Businesses[0].Vehicles = []Vehicle{{BusinessMiles: -1}} },
		"selfEmployment.businesses[0].vehicles[0].businessMilesLate": func(s *SelfEmploymentItems) {
			late := int64(200)
			s.Businesses[0].Vehicles = []Vehicle{{BusinessMiles: 100, BusinessMilesLate: &late}}
		},
		"selfEmployment.businesses[0].vehicles[0].placedInService": func(s *SelfEmploymentItems) { s.Businesses[0].Vehicles = []Vehicle{{PlacedInService: "3/15/2023"}} },
		"selfEmployment.businesses[0].homeOffice.businessSquareFeet": func(s *SelfEmploymentItems) {
			s.Businesses[0].HomeOffice = &HomeOffice{HomeSquareFeet: 100, BusinessSquareFeet: 200}
		},
		"selfEmployment.businesses[0].homeOffice.months":  func(s *SelfEmploymentItems) { s.Businesses[0].HomeOffice = &HomeOffice{Months: 13} },
		"selfEmployment.businesses[0].homeOffice.byMonth": func(s *SelfEmploymentItems) { s.Businesses[0].HomeOffice = &HomeOffice{ByMonth: []int64{1, 2, 3}} },
		"selfEmployment.businesses[0].homeOffice.byMonth[4]": func(s *SelfEmploymentItems) {
			s.Businesses[0].HomeOffice = &HomeOffice{ByMonth: []int64{0, 0, 0, 0, -1, 0, 0, 0, 0, 0, 0, 0}}
		},
		"selfEmployment.businesses[0].tips[0]": func(s *SelfEmploymentItems) {
			s.Businesses[0] = seStatutory(Taxpayer, "Agency", 1000)
			s.Businesses[0].Tips = []PayerTip{{Amount: Dollars(10)}}
		},
		"selfEmployment.retirement[0].plan": func(s *SelfEmploymentItems) {
			s.Retirement = []SERetirementContribution{{Plan: "ira", Amount: Dollars(1)}}
		},
		"selfEmployment.retirement[0].owner": func(s *SelfEmploymentItems) {
			s.Retirement = []SERetirementContribution{{Owner: "partner", Plan: "sep"}}
		},
		"selfEmployment.retirement[0].deferral": func(s *SelfEmploymentItems) {
			s.Retirement = []SERetirementContribution{{Plan: "sep", Deferral: Dollars(1)}}
		},
		"selfEmployment.retirement[0].amount": func(s *SelfEmploymentItems) {
			s.Retirement = []SERetirementContribution{{Plan: "solo401k", Amount: Dollars(10), Deferral: Dollars(5)}}
		},
		"selfEmployment.retirement[0].roth": func(s *SelfEmploymentItems) {
			s.Retirement = []SERetirementContribution{{Plan: "solo401k", Deferral: Dollars(5), Roth: Dollars(6)}}
		},
		"selfEmployment.retirement[0].planRate": func(s *SelfEmploymentItems) {
			r := seRate("0.3")
			s.Retirement = []SERetirementContribution{{Plan: "sep", Amount: Dollars(1), PlanRate: &r}}
		},
		"selfEmployment.retirement[0].simpleGeneralLimits": func(s *SelfEmploymentItems) {
			s.Retirement = []SERetirementContribution{{Plan: "sep", Amount: Dollars(1), SimpleGeneralLimits: true}}
		},
		"selfEmployment.retirement[0].catchUp": func(s *SelfEmploymentItems) {
			s.Retirement = []SERetirementContribution{{Plan: "solo401k", CatchUp: Dollars(-1)}}
		},
		"selfEmployment.churchEmployeeIncome[0].owner": func(s *SelfEmploymentItems) {
			s.ChurchEmployeeIncome = []PersonAmount{{Owner: Spouse, Amount: Dollars(1)}}
		},
		"selfEmployment.withheld1099[0].amount": func(s *SelfEmploymentItems) {
			s.Withheld1099 = []FormWithholding{{Form: "1099-NEC", Amount: Dollars(-1)}}
		},
		"selfEmployment.qbiLossCarryforward":          func(s *SelfEmploymentItems) { s.QBILossCarryforward = Dollars(-1) },
		"selfEmployment.reitLossCarryforward":         func(s *SelfEmploymentItems) { s.REITLossCarryforward = Dollars(-1) },
		"selfEmployment.businesses[0].w2Wages":        func(s *SelfEmploymentItems) { w := Dollars(-1); s.Businesses[0].W2Wages = &w },
		"selfEmployment.businesses[0].tips[0].amount": func(s *SelfEmploymentItems) { s.Businesses[0].Tips = []PayerTip{{Amount: Dollars(-1)}} },
	}
	for field, mod := range cases {
		seField(t, base(mod), field)
	}
	// A W-2 receipt belongs only on a statutory employee's Schedule C, and
	// a statutory Schedule C holds only W-2 pay.
	seField(t, base(func(s *SelfEmploymentItems) { s.Businesses[0].Receipts[0].Form = "W-2" }), "selfEmployment.businesses[0].receipts[0].form")
	seField(t, base(func(s *SelfEmploymentItems) {
		s.Businesses[0].Statutory = true
	}), "selfEmployment.businesses[0].receipts[0].form")
}

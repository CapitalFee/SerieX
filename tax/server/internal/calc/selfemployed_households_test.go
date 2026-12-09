package calc

import "testing"

// Whole returns of self-employed households, every number worked by hand in
// the comments. Only the core and the self-employment modules run (the
// forms of other tracks, such as Form 8959 or the earned income credit, are
// left out of these hand computations).
func TestSelfEmployedHouseholds(t *testing.T) {
	selfEmploymentOnly(t)

	// 2026, single freelance designer.
	// Schedule C: line 1 = 60,000 (1099-NEC) + 25,000 (1099-K) + 5,000.50
	// (not on a form) = 90,000.50, so 90,001; returns 1,000; line 7 =
	// 89,001. Car: 6,000 miles at 72.5 cents (4,350) and 6,000 at 76 cents
	// (4,560) plus 320 of parking: line 9 = 9,230. Meals 1,234.57 x 50% =
	// 617.285, so 617. Line 28 = 1,200 + 9,230 + 1,500 + 800 + 950 + 617 =
	// 14,297; line 29 = 74,704; home office 200 square feet x $5 = 1,000;
	// line 31 = 73,704.
	// Schedule SE: line 4a = 68,065.644, so 68,066; line 10 = 8,440.184
	// (8,440); line 11 = 1,973.914 (1,974); line 12 = 10,414; line 13 =
	// 5,207.
	// SEP 10,000: the limit is (73,704 - 5,207) x 20% = 13,699.40, so 13,699:
	// all deducted. Health insurance 7,200, under 73,704 - 5,207 - 10,000 =
	// 58,497: all deducted. Schedule 1 line 26 = 5,207 + 10,000 + 7,200 =
	// 22,407; AGI = 73,704 - 22,407 = 51,297.
	// Qualified business income = 73,704 - 5,207 - 7,200 - 10,000 = 51,297.
	// Taxable income before it = 51,297 - 16,100 = 35,197: line 5 =
	// 10,259.40 (10,259); line 14 = 7,039.40 (7,039): 7,039 on line 13b.
	// Line 14 = 23,139; taxable income = 28,158. Tax Table row 28,150-
	// 28,200, middle 28,175: 1,240 + 12% x 15,775 = 3,133. Line 23 = 10,414;
	// total tax 13,547. Payments: 1099-NEC withholding 500 (line 25b) and
	// estimated tax 12,000: 12,500; owed 1,047.
	late := int64(6000)
	designer := Business{Owner: Taxpayer, Name: "Ana Design", Description: "Graphic design", Code: "541430", EIN: "12-3456789",
		AccountingMethod: "cash", MateriallyParticipated: seYes(),
		Receipts: []Receipt{{Form: "1099-NEC", Payer: "Acme", Amount: Dollars(60000)}, {Form: "1099-K", Payer: "Stripe", Amount: Dollars(25000)}, {Amount: Cents(500050)}},
		Returns:  Dollars(1000),
		Expenses: BusinessExpenses{Advertising: Dollars(1200), Office: Dollars(800), Meals: Cents(123457), Supplies: Dollars(950), Legal: Dollars(1500)},
		Vehicles: []Vehicle{{Description: "2022 hatchback", PlacedInService: "2022-05-10", BusinessMiles: 12000, BusinessMilesLate: &late,
			CommutingMiles: 1000, OtherMiles: 5000, ParkingTolls: Dollars(320), AvailableOffDuty: seYes(), AnotherVehicle: seYes(), Evidence: seYes(), EvidenceWritten: seYes()}},
		HomeOffice:      &HomeOffice{HomeSquareFeet: 1800, BusinessSquareFeet: 200},
		HealthInsurance: Dollars(7200),
	}
	res := mustCompute(t, Input{Year: 2026, FilingStatus: "single", Taxpayer: Person{Name: "Ana", BirthDate: "1985-03-01", ValidSSN: true},
		SelfEmployment: SelfEmploymentItems{Businesses: []Business{designer},
			Retirement:   []SERetirementContribution{{Owner: Taxpayer, Plan: "sep", Amount: Dollars(10000)}},
			Withheld1099: []FormWithholding{{Form: "1099-NEC", Payer: "Acme", Amount: Dollars(500)}}},
		Payments: PaymentItems{Estimated: Dollars(12000)}})
	seLines(t, "designer Schedule C", seForm(res, "f1040sc", "taxpayer", 0), map[string]int64{"1": 90001, "2": 1000, "7": 89001, "9": 9230, "24b": 617, "28": 14297, "29": 74704, "30": 1000, "31": 73704})
	seLines(t, "designer Schedule SE", seForm(res, "f1040sse", "taxpayer", 0), map[string]int64{"4a": 68066, "10": 8440, "11": 1974, "12": 10414, "13": 5207})
	expect(t, res, "f1040s1", map[string]int64{"3": 73704, "10": 73704, "15": 5207, "16": 10000, "17": 7200, "26": 22407})
	expect(t, res, "f1040s2", map[string]int64{"4": 10414, "21": 10414})
	expect(t, res, "f8995", map[string]int64{"1i.c": 51297, "5": 10259, "11": 35197, "14": 7039, "17": 7039})
	expect(t, res, "f1040", map[string]int64{"8": 73704, "9": 73704, "10": 22407, "11a": 51297, "12e": 16100, "13b": 7039, "14": 23139, "15": 28158,
		"16": 3133, "23": 10414, "24c": 13547, "25b": 500, "26": 12000, "33": 12500, "37": 1047})

	// 2025, married filing jointly: the taxpayer has a W-2 (85,000, 9,000
	// withheld); the spouse, 47, runs a business with 70,000 on Forms
	// 1099-NEC and 12,000 of expenses (line 31 = 58,000), puts 20,000 into a
	// solo 401(k) and pays 9,600 of health insurance; estimated tax 6,000.
	// Schedule SE (spouse): line 4a = 53,563; line 10 = 6,641.812 (6,642);
	// line 11 = 1,553.327 (1,553); line 12 = 8,195; line 13 = 4,097.50
	// (4,098). Publication 560: step 3 = 53,902; step 13 = 10,780 (step 5);
	// the 20,000 is all elective deferrals (room 23,500): step 21 = 10,780 +
	// 20,000 = 30,780, so all 20,000 is deducted. Health insurance limit =
	// 58,000 - 4,098 - 20,000 = 33,902: all 9,600. Schedule 1 line 26 =
	// 33,698; total income 143,000; AGI 109,302. Qualified business income
	// = 58,000 - 4,098 - 9,600 - 20,000 = 24,302: line 5 = 4,860.40 (4,860);
	// taxable income before it 109,302 - 31,500 = 77,802; line 14 =
	// 15,560.40 (15,560): 4,860 on line 13a. Taxable income = 72,942. Tax
	// Table row 72,900-72,950, middle 72,925: 2,385 + 12% x 49,075 = 8,274.
	// Total tax 8,274 + 8,195 = 16,469; payments 15,000; owed 1,469.
	shopB := seShop(Spouse, "Lee Landscaping", 70000, BusinessExpenses{Supplies: Dollars(4000), Office: Dollars(2000), Travel: Dollars(6000)})
	shopB.HealthInsurance = Dollars(9600)
	res = mustCompute(t, Input{Year: 2025, FilingStatus: "mfj", Taxpayer: person("1976-02-02"), Spouse: personP("1978-07-07"),
		W2s: []W2{{Owner: Taxpayer, Employer: "City Hospital", Wages: Dollars(85000), FedWithheld: Dollars(9000), SSWages: Dollars(85000), SSTax: Dollars(5270),
			MedicareWages: Dollars(85000), MedicareTax: Cents(123250)}},
		SelfEmployment: SelfEmploymentItems{Businesses: []Business{shopB},
			Retirement: []SERetirementContribution{{Owner: Spouse, Plan: "solo401k", Amount: Dollars(20000)}}},
		Payments: PaymentItems{Estimated: Dollars(6000)}})
	seLines(t, "joint Schedule C", seForm(res, "f1040sc", "spouse", 0), map[string]int64{"28": 12000, "31": 58000})
	seLines(t, "joint Schedule SE", seForm(res, "f1040sse", "spouse", 0), map[string]int64{"4a": 53563, "10": 6642, "11": 1553, "12": 8195, "13": 4098})
	expect(t, res, "f1040s1", map[string]int64{"3": 58000, "15": 4098, "16": 20000, "17": 9600, "26": 33698, "ws.serp.spouse.21": 30780})
	expect(t, res, "f8995", map[string]int64{"1i.c": 24302, "5": 4860, "11": 77802, "14": 15560, "15": 4860})
	expect(t, res, "f1040", map[string]int64{"1a": 85000, "9": 143000, "11a": 109302, "12e": 31500, "13a": 4860, "15": 72942, "16": 8274,
		"23": 8195, "24": 16469, "25a": 9000, "26": 6000, "33": 15000, "37": 1469})

	// 2027 planning, single consultant (a specified service business) in
	// the phase-in range. Line 31 = 340,000 - 20,000 = 320,000. Schedule SE:
	// line 4a = 295,520; line 9 = 192,300; line 10 = 23,845.20 (23,845);
	// line 11 = 8,570.08 (8,570); line 12 = 32,415; line 13 = 16,207.50
	// (16,208). SEP 30,000 (limit (320,000 - 16,208) x 20% = 60,758);
	// health insurance 10,000. AGI = 320,000 - 16,208 - 30,000 - 10,000 =
	// 263,792; taxable income before the deduction = 263,792 - 16,600 (the
	// 2027 estimate) = 247,192: 38,892 over the 208,300 estimate of the
	// threshold, 51.86% of the 75,000 range, so 48.14% of the business
	// counts: 263,792 x 48.14% = 126,989.47, so 126,989 on line 2; line 3 =
	// 25,397.80 (25,398); no W-2 wages; Part III: line 25 = 25,398 x 51.86%
	// = 13,171.40 (13,171); line 26 = 12,227. Line 36 = 49,438.40 (49,438);
	// deduction 12,227 (line 41). Taxable income = 234,965. Tax Computation
	// Worksheet: 234,965 x 32% - 24,307.00 = 50,881.80 (the 2027 schedule:
	// 1,280 + 4,707 + 12,562 + 23,808 + 32% x 26,640), so 50,882. Total tax
	// 50,882 + 32,415 = 83,297; estimated payments 80,000; owed 3,297.
	consultant := seShop(Taxpayer, "Park Advisory", 340000, BusinessExpenses{Legal: Dollars(5000), Office: Dollars(3000), Travel: Dollars(12000)})
	consultant.SpecifiedService = seYes()
	consultant.HealthInsurance = Dollars(10000)
	res = mustCompute(t, Input{Year: 2027, FilingStatus: "single", Taxpayer: person("1970-09-09"),
		SelfEmployment: SelfEmploymentItems{Businesses: []Business{consultant}, Retirement: []SERetirementContribution{{Owner: Taxpayer, Plan: "sep", Amount: Dollars(30000)}}},
		Payments:       PaymentItems{Estimated: Dollars(80000)}})
	seLines(t, "2027 Schedule SE", seForm(res, "f1040sse", "taxpayer", 0), map[string]int64{"4a": 295520, "9": 192300, "10": 23845, "11": 8570, "12": 32415, "13": 16208})
	seLines(t, "2027 Form 8995-A", res.Form("f8995a"), map[string]int64{"ws.8995aa.A.pct": 4814, "2.A": 126989, "3.A": 25398, "10.A": 0, "19.A": 25398,
		"22": 38892, "25.A": 13171, "26.A": 12227, "13.A": 12227, "33": 247192, "36": 49438, "41": 12227})
	seText(t, "2027 Form 8995-A", res.Form("f8995a"), map[string]string{"24": "51.86"})
	expect(t, res, "f1040", map[string]int64{"11a": 263792, "12e": 16600, "13b": 12227, "15": 234965, "16": 50882, "23": 32415, "24c": 83297, "37": 3297})
	if !seNote(res, NoteEstimate, "planning year") {
		t.Error("missing the 2027 estimate note")
	}
}

// A whole return with four businesses, retirement plans, health insurance
// and Form 8995-A (Compute runs the return twice, for the marginal rate).
func BenchmarkSelfEmployedReturn(b *testing.B) {
	var bs []Business
	for i := 0; i < 4; i++ {
		x := seBakery()
		x.Owner = []Owner{Taxpayer, Spouse}[i%2]
		x.Name = x.Name + string(rune('A'+i))
		x.HealthInsurance = Dollars(6000)
		x.Receipts = append(x.Receipts, Receipt{Form: "1099-NEC", Payer: "Big client", Amount: Dollars(150000)})
		bs = append(bs, x)
	}
	in := Input{Year: 2026, FilingStatus: "mfj", Taxpayer: person("1970-01-01"), Spouse: personP("1972-01-01"),
		SelfEmployment: SelfEmploymentItems{Businesses: bs, Retirement: []SERetirementContribution{
			{Owner: Taxpayer, Plan: "solo401k", Amount: Dollars(50000)}, {Owner: Spouse, Plan: "sep", Amount: Dollars(20000)}}}}
	for b.Loop() {
		if _, err := Compute(in); err != nil {
			b.Fatal(err)
		}
	}
}

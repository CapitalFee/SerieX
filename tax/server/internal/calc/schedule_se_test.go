package calc

import "testing"

// Schedule SE, line by line (2025 Schedule SE and the 2026 IRS draft, same
// lines). Each line is rounded once, half up, from the rounded lines above
// it, as on the paper form. The first four cases are the worked examples of
// the othertaxes research (section 5.3), which figures with the same rules.
func TestScheduleSE(t *testing.T) {
	selfEmploymentOnly(t)

	// SE 1, 2025, Schedule C profit 60,000 and no W-2: line 4a = 60,000 x
	// 92.35% = 55,410; line 9 = 176,100 (no wages); line 10 = 55,410 x 12.4%
	// = 6,870.84, so 6,871; line 11 = 55,410 x 2.9% = 1,606.89, so 1,607;
	// line 12 = 8,478; line 13 = 4,239.
	res := mustCompute(t, Input{Year: 2025, FilingStatus: "single", Taxpayer: person("1980-01-01"),
		SelfEmployment: SelfEmploymentItems{Businesses: []Business{seShop(Taxpayer, "Studio", 60000, BusinessExpenses{})}}})
	se := seForm(res, "f1040sse", "taxpayer", 0)
	seLines(t, "SE 1", se, map[string]int64{"2": 60000, "3": 60000, "4a": 55410, "4c": 55410, "6": 55410, "ws.se.7": 176100, "9": 176100, "10": 6871, "11": 1607, "12": 8478, "13": 4239})
	expect(t, res, "f1040s2", map[string]int64{"4": 8478})
	expect(t, res, "f1040s1", map[string]int64{"3": 60000, "15": 4239})

	// SE 2, 2026, W-2 social security wages 150,000 plus profit 90,000: line
	// 4a = 83,115; line 8a = 150,000; line 9 = 184,500 - 150,000 = 34,500;
	// line 10 = 34,500 x 12.4% = 4,278; line 11 = 83,115 x 2.9% = 2,410.335,
	// so 2,410; line 12 = 6,688; line 13 = 3,344.
	res = mustCompute(t, Input{Year: 2026, FilingStatus: "single", Taxpayer: person("1980-01-01"),
		W2s:            []W2{{Owner: Taxpayer, Employer: "Acme", Wages: Dollars(150000), SSWages: Dollars(150000), MedicareWages: Dollars(150000)}},
		SelfEmployment: SelfEmploymentItems{Businesses: []Business{seShop(Taxpayer, "Side work", 90000, BusinessExpenses{})}}})
	seLines(t, "SE 2", seForm(res, "f1040sse", "taxpayer", 0), map[string]int64{"4a": 83115, "8a": 150000, "8d": 150000, "9": 34500, "10": 4278, "11": 2410, "12": 6688, "13": 3344})

	// SE 3, 2025, profit 420: line 4a = 387.87, so 388, under $400: no
	// self-employment tax and no Schedule SE (it is figured but unused).
	res = mustCompute(t, Input{Year: 2025, FilingStatus: "single", Taxpayer: person("1980-01-01"),
		SelfEmployment: SelfEmploymentItems{Businesses: []Business{seShop(Taxpayer, "Odd jobs", 420, BusinessExpenses{})}}})
	if attached(res, "f1040sse") || attached(res, "f1040s2") {
		t.Error("SE 3: no Schedule SE or Schedule 2 should be attached")
	}
	seLines(t, "SE 3 (unused)", seUnused(res, "f1040sse", "taxpayer"), map[string]int64{"4a": 388, "4c": 388})
	if !seNote(res, NoteLimit, "$388, under $400") {
		t.Errorf("SE 3: missing the under-$400 note: %v", res.Notes)
	}
	expect(t, res, "f1040s1", map[string]int64{"3": 420, "15": 0})

	// SE 4, 2027 planning, profit 250,000: line 4a = 230,875; line 9 =
	// 192,300 (the 2027 wage base); line 10 = 23,845.20, so 23,845; line 11
	// = 6,695.375, so 6,695; line 12 = 30,540; line 13 = 15,270.
	res = mustCompute(t, Input{Year: 2027, FilingStatus: "single", Taxpayer: person("1980-01-01"),
		SelfEmployment: SelfEmploymentItems{Businesses: []Business{seShop(Taxpayer, "Firm", 250000, BusinessExpenses{})}}})
	seLines(t, "SE 4", seForm(res, "f1040sse", "taxpayer", 0), map[string]int64{"4a": 230875, "9": 192300, "10": 23845, "11": 6695, "12": 30540, "13": 15270})

	// Wages over the base, 2026: W-2 box 3 of 200,000 is over 184,500, so
	// lines 9 and 10 are skipped. Profit 50,000: line 4a = 46,175; line 11
	// = 1,339.075, so 1,339; line 12 = 1,339; line 13 = 669.50, so 670.
	res = mustCompute(t, Input{Year: 2026, FilingStatus: "single", Taxpayer: person("1980-01-01"),
		W2s:            []W2{{Owner: Taxpayer, Employer: "Big Co", Wages: Dollars(200000), SSWages: Dollars(184500), SSTips: Dollars(15500)}},
		SelfEmployment: SelfEmploymentItems{Businesses: []Business{seShop(Taxpayer, "Board fees", 50000, BusinessExpenses{})}}})
	seLines(t, "wage base reached", seForm(res, "f1040sse", "taxpayer", 0), map[string]int64{"4a": 46175, "8a": 200000, "9": 0, "10": 0, "11": 1339, "12": 1339, "13": 670})
	for _, k := range []string{"8d", "9", "10"} {
		if _, ok := seForm(res, "f1040sse", "taxpayer", 0).Lines[k]; ok {
			t.Errorf("wage base reached: line %s should be skipped", k)
		}
	}

	// Railroad retirement (tier 1) compensation counts on line 8a, 2026:
	// RRTA compensation 100,000 and profit 120,000: line 4a = 110,820; line
	// 8a = line 8d = 100,000; line 9 = 84,500; line 10 = 10,478; line 11 =
	// 3,213.78, so 3,214; line 12 = 13,692; line 13 = 6,846.
	rr := Input{Year: 2026, FilingStatus: "single", Taxpayer: person("1980-01-01"),
		SelfEmployment: SelfEmploymentItems{Businesses: []Business{seShop(Taxpayer, "Weekend work", 120000, BusinessExpenses{})}}}
	rr.OtherTaxForms.Medicare.RRTA = []RRTAItems{{Owner: Taxpayer, Compensation: Amount{Cents: 10000000, Src: "doc:9/box14a"}}}
	res = mustCompute(t, rr)
	se = seForm(res, "f1040sse", "taxpayer", 0)
	seLines(t, "railroad", se, map[string]int64{"4a": 110820, "8a": 100000, "8d": 100000, "9": 84500, "10": 10478, "11": 3214, "12": 13692, "13": 6846})
	if ins := se.Explain["8a"].Inputs; len(ins) != 1 || ins[0].Src != "doc:9/box14a" {
		t.Errorf("railroad: line 8a inputs %+v", ins)
	}

	// Joint return, 2026: one Schedule SE per spouse; a loss lowers only its
	// owner's profit. Taxpayer profit 40,000: line 4a = 36,940; line 10 =
	// 4,580.56, so 4,581; line 11 = 1,071.26, so 1,071; line 12 = 5,652;
	// line 13 = 2,826. The spouse's two businesses, +30,000 and -35,000,
	// combine to -5,000: no tax. Schedule 1 line 3 = 40,000 - 5,000.
	res = mustCompute(t, Input{Year: 2026, FilingStatus: "mfj", Taxpayer: person("1980-01-01"), Spouse: personP("1982-01-01"),
		SelfEmployment: SelfEmploymentItems{Businesses: []Business{
			seShop(Taxpayer, "Plumbing", 40000, BusinessExpenses{}),
			seShop(Spouse, "Bakery", 30000, BusinessExpenses{}),
			seShop(Spouse, "Cafe", 10000, BusinessExpenses{RentProperty: Dollars(45000)}),
		}}})
	seLines(t, "joint, taxpayer", seForm(res, "f1040sse", "taxpayer", 0), map[string]int64{"2": 40000, "4a": 36940, "10": 4581, "11": 1071, "12": 5652, "13": 2826})
	if seForm(res, "f1040sse", "spouse", 0) != nil {
		t.Error("joint: the spouse's combined loss needs no Schedule SE")
	}
	seLines(t, "joint, spouse (unused)", seUnused(res, "f1040sse", "spouse"), map[string]int64{"2": -5000, "3": -5000, "4a": -5000})
	expect(t, res, "f1040s1", map[string]int64{"3": 35000, "15": 2826})
	expect(t, res, "f1040s2", map[string]int64{"4": 5652})
	if res.Form("f1040sc") == nil || seForm(res, "f1040sc", "spouse", 1) == nil {
		t.Error("joint: each business needs its own Schedule C (the spouse's second one is copy 1)")
	}

	// Church employee income only, 2026: lines 1-4b skipped, line 4c = 0;
	// line 5a = 5,000; line 5b = 4,617.50, so 4,618; line 6 = 4,618; line 10
	// = 572.632, so 573; line 11 = 133.922, so 134; line 12 = 707; line 13 =
	// 353.50, so 354.
	res = mustCompute(t, Input{Year: 2026, FilingStatus: "single", Taxpayer: person("1970-01-01"),
		W2s:            []W2{{Owner: Taxpayer, Employer: "Grace Church", Wages: Dollars(5000)}},
		SelfEmployment: SelfEmploymentItems{ChurchEmployeeIncome: []PersonAmount{{Owner: Taxpayer, Amount: Dollars(5000)}}}})
	seLines(t, "church", seForm(res, "f1040sse", "taxpayer", 0), map[string]int64{"4c": 0, "5a": 5000, "5b": 4618, "6": 4618, "10": 573, "11": 134, "12": 707, "13": 354})
	// Church income under $108.28 is not taxed.
	res = mustCompute(t, Input{Year: 2026, FilingStatus: "single", Taxpayer: person("1970-01-01"),
		SelfEmployment: SelfEmploymentItems{ChurchEmployeeIncome: []PersonAmount{{Owner: Taxpayer, Amount: Cents(10827)}}}})
	if attached(res, "f1040sse") {
		t.Error("church income of $108.27 needs no Schedule SE")
	}
	// A small business loss with church income: line 4c is 0 and the
	// church income is still taxed. Profit 300: line 4a = 277 (277.05);
	// under $400 with church income, so line 4c = 0; church income 1,000:
	// line 5b = 923.50, so 924; line 6 = 924.
	res = mustCompute(t, Input{Year: 2026, FilingStatus: "single", Taxpayer: person("1970-01-01"),
		SelfEmployment: SelfEmploymentItems{Businesses: []Business{seShop(Taxpayer, "Tutoring", 300, BusinessExpenses{})},
			ChurchEmployeeIncome: []PersonAmount{{Owner: Taxpayer, Amount: Dollars(1000)}}}})
	seLines(t, "church and small profit", seForm(res, "f1040sse", "taxpayer", 0), map[string]int64{"4a": 277, "4c": 0, "5b": 924, "6": 924})

	// Statutory employee pay owes no self-employment tax.
	res = mustCompute(t, Input{Year: 2026, FilingStatus: "single", Taxpayer: person("1975-01-01"),
		SelfEmployment: SelfEmploymentItems{Businesses: []Business{seStatutory(Taxpayer, "Lifeline Insurance", 52000)}}})
	if attached(res, "f1040sse") || seUnused(res, "f1040sse", "taxpayer") != nil {
		t.Error("statutory employee pay needs no Schedule SE")
	}
}

// Form 8959 reads Schedule SE line 6 through seIncome; the earned income
// rules read statutory employee pay through statutoryPay.
func TestSEIncomeForForm8959(t *testing.T) {
	selfEmploymentOnly(t)
	var got [2]int64
	var pay [2]int64
	withModule(t, SlotOtherTaxes, func(r *ret) error {
		got = [2]int64{r.seIncome(Taxpayer), r.seIncome(Spouse)}
		pay = [2]int64{r.statutoryPay(Taxpayer), r.statutoryPay(Spouse)}
		return nil
	})
	// Statutory pay of 30,000 and 12,500 for the spouse (two W-2s); the
	// taxpayer has none.
	mustCompute(t, Input{Year: 2026, FilingStatus: "mfj", Taxpayer: person("1980-01-01"), Spouse: personP("1980-01-01"),
		SelfEmployment: SelfEmploymentItems{Businesses: []Business{seShop(Taxpayer, "A", 1000, BusinessExpenses{}),
			seStatutory(Spouse, "Route 1", 30000), seStatutory(Spouse, "Route 2", 12500)}}})
	if pay != [2]int64{0, 42500} {
		t.Errorf("statutoryPay = %v, want [0 42500]", pay)
	}
	// Taxpayer profit 100,000: line 6 = 92,350. The spouse's 400 of profit
	// is 369 of net earnings, under $400, so no Schedule SE and 0.
	mustCompute(t, Input{Year: 2026, FilingStatus: "mfj", Taxpayer: person("1980-01-01"), Spouse: personP("1980-01-01"),
		SelfEmployment: SelfEmploymentItems{Businesses: []Business{seShop(Taxpayer, "A", 100000, BusinessExpenses{}), seShop(Spouse, "B", 400, BusinessExpenses{})}}})
	if got != [2]int64{92350, 0} {
		t.Errorf("seIncome = %v, want [92350 0]", got)
	}
}

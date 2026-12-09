package calc

import (
	"testing"
)

// Schedule 8812: the credits research examples (section 2.9) and its rule
// check, recomputed by hand through the whole return.
func TestChildTaxCredit(t *testing.T) {
	// CTC-2, 2025 head of household, wages $32,000, two children. Taxable
	// income 32,000 - 23,625 = 8,375; Tax Table row 8,350-8,400, middle 8,375
	// x 10% = 837.50, so 838. Line 8 = 4,400; line 13 = 838; line 14 = 838;
	// line 16a = 3,562; line 16b = 2 x 1,700 = 3,400; line 17 = 3,400; line 19
	// = 29,500; line 20 = 4,425; fewer than three children, so line 27 =
	// smaller of 3,400 and 4,425 = 3,400.
	res := mustCompute(t, Input{Year: 2025, FilingStatus: "hoh", Taxpayer: person("1988-01-01"),
		Dependents: []Dependent{child("2015-04-01"), child("2018-09-01")}, W2s: []W2{w2(Taxpayer, 32000)}})
	expect(t, res, "f1040", map[string]int64{"15": 8375, "16": 838, "18": 838, "19": 838, "22": 0, "28": 3400, "32": 3400, "33": 3400, "34": 3400})
	expect(t, res, "f1040s8", map[string]int64{"4": 2, "5": 4400, "8": 4400, "12": 4400, "13": 838, "14": 838, "16a": 3562, "16b": 3400, "17": 3400, "18a": 32000, "19": 29500, "20": 4425, "27": 3400})
	if f := res.Form("f1040"); !f.Checks["dependents.1.ctc"] || !f.Checks["dependents.2.ctc"] {
		t.Errorf("dependent boxes: %v", f.Checks)
	}

	// The 2025 box to decline the additional child tax credit.
	declined := mustCompute(t, Input{Year: 2025, FilingStatus: "hoh", Taxpayer: person("1988-01-01"), Credits: CreditItems{DeclineACTC: true},
		Dependents: []Dependent{child("2015-04-01"), child("2018-09-01")}, W2s: []W2{w2(Taxpayer, 32000)}})
	expect(t, declined, "f1040", map[string]int64{"19": 838, "28": 0})
	if !declined.Form("f1040").Checks["28.decline_actc"] {
		t.Error("line 28 box not checked")
	}

	// CTC-4, 2025 joint, wages $4,000 (social security tax 248, Medicare 58),
	// taxable interest $15,000, three children. Taxable income 0; line 12 =
	// 6,600; line 14 = 0; line 16a = 6,600; line 16b = 5,100; line 17 = 5,100;
	// line 19 = 1,500; line 20 = 225; three children and line 20 < line 17, so
	// Part II-B: line 21 = 306; line 22 = 0; line 23 = 306; line 24 = 0 (no
	// earned income credit figured); line 25 = 306; line 26 = 306; line 27 = 306.
	w := w2(Taxpayer, 4000)
	w.SSTax, w.MedicareTax = Dollars(248), Dollars(58)
	res = mustCompute(t, Input{Year: 2025, FilingStatus: "mfj", Taxpayer: person("1985-01-01"), Spouse: personP("1986-01-01"),
		Dependents: []Dependent{child("2014-01-01"), child("2016-01-01"), child("2019-01-01")},
		W2s:        []W2{w}, Interest: []Interest{{Payer: "Bank", Interest: Dollars(15000)}}})
	expect(t, res, "f1040s8", map[string]int64{"12": 6600, "14": 0, "16a": 6600, "16b": 5100, "17": 5100, "19": 1500, "20": 225, "21": 306, "23": 306, "25": 306, "26": 306, "27": 306})
	expect(t, res, "f1040", map[string]int64{"28": 306})

	// 2026 joint, MAGI $401,001, one child and one other dependent: line 10 =
	// 1,001 rounded up to 2,000; line 11 = 100; line 12 = 2,700 - 100 = 2,600.
	other := child("2007-01-01") // 19 at the end of 2026
	res = mustCompute(t, Input{Year: 2026, FilingStatus: "mfj", Taxpayer: person("1975-01-01"), Spouse: personP("1976-01-01"),
		Dependents: []Dependent{child("2012-01-01"), other}, W2s: []W2{w2(Taxpayer, 401001)}})
	expect(t, res, "f1040s8", map[string]int64{"4": 1, "6": 1, "8": 2700, "10": 2000, "11": 100, "12": 2600, "14": 2600})
	if f := res.Form("f1040"); !f.Checks["dependents.2.odc"] {
		t.Error("other dependent box not checked")
	}

	// 2025 single, MAGI $244,000, one child: line 10 = 44,000; line 11 =
	// 2,200; line 8 is not more than line 11, so no credit.
	res = mustCompute(t, Input{Year: 2025, FilingStatus: "single", Taxpayer: person("1975-01-01"),
		Dependents: []Dependent{child("2012-01-01")}, W2s: []W2{w2(Taxpayer, 244000)}})
	expect(t, res, "f1040s8", map[string]int64{"11": 2200, "12": 0})
	expect(t, res, "f1040", map[string]int64{"19": 0})
	if !res.Form("f1040s8").Checks["12.no"] {
		t.Error("line 12 No box not checked")
	}

	// 2025, a filer with an ITIN only and two children with SSNs: the children
	// count for the $500 credit (IRC 24(h)(4)(C)). AGI 30,000; taxable income
	// 14,250; tax: row 14,250-14,300, middle 14,275: 1,192.50 + 12% x 2,350 =
	// 1,474.50, so 1,475. Line 6 = 2; line 7 = 1,000; line 14 = 1,000; no
	// refundable credit.
	res = mustCompute(t, Input{Year: 2025, FilingStatus: "single", Taxpayer: Person{BirthDate: "1985-01-01", HasITIN: true},
		Dependents: []Dependent{child("2015-01-01"), child("2017-01-01")}, W2s: []W2{w2(Taxpayer, 30000)}})
	expect(t, res, "f1040s8", map[string]int64{"4": 0, "6": 2, "7": 1000, "12": 1000, "14": 1000, "27": 0})
	expect(t, res, "f1040", map[string]int64{"16": 1475, "19": 1000, "22": 475})

	// 2025 Instructions for Schedule 8812, p. 2, Example 1: a child who turned
	// 17 on December 30, 2025 cannot be used for the child tax credit or the
	// additional child tax credit (it counts for the $500 credit instead).
	// Example 2: a sibling's 10-year-old child living in Mexico who is not a
	// U.S. citizen, national or resident alien cannot be used for the $500
	// credit either.
	mexico := child("2015-02-01")
	mexico.QualifyingChild = false
	mexico.CitizenOrResident = false
	res = mustCompute(t, Input{Year: 2025, FilingStatus: "single", Taxpayer: person("1975-01-01"),
		Dependents: []Dependent{child("2008-12-30"), mexico}, W2s: []W2{w2(Taxpayer, 60000)}})
	expect(t, res, "f1040s8", map[string]int64{"4": 0, "6": 1, "7": 500, "14": 500, "16a": 0, "27": 0})
	if f := res.Form("f1040"); f.Checks["dependents.1.ctc"] || !f.Checks["dependents.1.odc"] || f.Checks["dependents.2.odc"] {
		t.Errorf("dependent boxes: %v", f.Checks)
	}

	// A child who turns 17 in the year counts only for the $500 credit; a
	// dependent who is not a citizen, national or resident gets nothing.
	foreign := child("2015-01-01")
	foreign.CitizenOrResident = false
	res = mustCompute(t, Input{Year: 2026, FilingStatus: "hoh", Taxpayer: person("1980-01-01"),
		Dependents: []Dependent{child("2009-12-31"), foreign}, W2s: []W2{w2(Taxpayer, 60000)}})
	expect(t, res, "f1040s8", map[string]int64{"4": 0, "6": 1, "7": 500})
}

// Foreign tax shown on Forms 1099 is claimed without Form 1116 up to $300
// ($600 joint) (credits research section 7).
func TestForeignTaxCredit(t *testing.T) {
	res := mustCompute(t, Input{Year: 2026, FilingStatus: "mfj", Taxpayer: person("1975-01-01"), Spouse: personP("1976-01-01"),
		W2s: []W2{w2(Taxpayer, 90000)}, Dividends: []Dividends{{Payer: "Intl fund", Ordinary: Dollars(4000), Qualified: Dollars(3000), ForeignTax: Dollars(450)}}})
	expect(t, res, "f1040s3", map[string]int64{"1": 450, "8": 450})
	expect(t, res, "f1040", map[string]int64{"20": 450})
	res = mustCompute(t, Input{Year: 2026, FilingStatus: "single", Taxpayer: person("1975-01-01"),
		W2s: []W2{w2(Taxpayer, 90000)}, Dividends: []Dividends{{Payer: "Intl fund", Ordinary: Dollars(4000), ForeignTax: Dollars(350)}}})
	expect(t, res, "f1040", map[string]int64{"20": 0})
	if !hasNote(res, "needs Form 1116") {
		t.Error("missing Form 1116 note")
	}
}

// Excess social security withholding (othertaxes research section 6 and its
// rule check B4).
func TestExcessSocialSecurity(t *testing.T) {
	job := func(o Owner, ssTax int64) W2 {
		w := w2(o, ssTax*100/62)
		w.SSTax = Dollars(ssTax)
		return w
	}
	// 2025: 7,440 + 5,580 = 13,020; maximum 10,918.20; excess 2,101.80, so 2,102.
	res := mustCompute(t, Input{Year: 2025, FilingStatus: "single", Taxpayer: person("1980-01-01"), W2s: []W2{job(Taxpayer, 7440), job(Taxpayer, 5580)}})
	expect(t, res, "f1040s3", map[string]int64{"11": 2102, "15": 2102})
	expect(t, res, "f1040", map[string]int64{"31": 2102})
	// 2026: 9,300 + 3,720 = 13,020; maximum 11,439.00; 1,581.
	res = mustCompute(t, Input{Year: 2026, FilingStatus: "single", Taxpayer: person("1980-01-01"), W2s: []W2{job(Taxpayer, 9300), job(Taxpayer, 3720)}})
	expect(t, res, "f1040s3", map[string]int64{"11": 1581})
	// One employer withheld 11,600 (over the maximum): only 11,439 of it
	// counts; 11,439 + 3,100 - 11,439 = 3,100.
	res = mustCompute(t, Input{Year: 2026, FilingStatus: "single", Taxpayer: person("1980-01-01"), W2s: []W2{job(Taxpayer, 11600), job(Taxpayer, 3100)}})
	expect(t, res, "f1040s3", map[string]int64{"11": 3100})
	// Spouses are never pooled: only the spouse with two jobs has an excess.
	res = mustCompute(t, Input{Year: 2026, FilingStatus: "mfj", Taxpayer: person("1980-01-01"), Spouse: personP("1981-01-01"),
		W2s: []W2{job(Taxpayer, 9300), job(Taxpayer, 3720), job(Spouse, 5000)}})
	expect(t, res, "f1040s3", map[string]int64{"11": 1581})
	// 2027 uses the wage base SSA published ($192,300): 13,020 - 11,922.60 = 1,097.40, so 1,097.
	res = mustCompute(t, Input{Year: 2027, FilingStatus: "single", Taxpayer: person("1980-01-01"), W2s: []W2{job(Taxpayer, 9300), job(Taxpayer, 3720)}})
	expect(t, res, "f1040s3", map[string]int64{"11": 1097})
}

// The nonrefundable credits use up the tax in the order of their credit
// limit worksheets; credits from later forms come through the slots. Here
// test modules stand in for Forms 2441, 8863 and 8880 with fixed results
// (the shape of the credits research section 10 example).
func TestCreditOrderThroughSlots(t *testing.T) {
	var seen []int64
	withModule(t, SlotChildCareCredit, func(r *ret) error {
		seen = append(seen, r.creditLimit)
		r.childCareCredit = min64(1200, r.creditLimit)
		return nil
	})
	withModule(t, SlotEducationCredit, func(r *ret) error {
		seen = append(seen, r.creditLimit)
		r.educationCredit = min64(1500, r.creditLimit)
		r.refundableAOTC = 1000
		return nil
	})
	withModule(t, SlotSaversCredit, func(r *ret) error {
		seen = append(seen, r.creditLimit)
		r.saversCredit = min64(200, r.creditLimit)
		return nil
	})
	// 2025 joint, wages 60,000, two children. Taxable income 60,000 - 31,500
	// = 28,500; tax: row 28,500-28,550, middle 28,525: 2,385 + 12% x 4,675 =
	// 2,946. Child care 1,200 (limit 2,946); education 1,500 (limit 1,746);
	// saver's 200 (limit 246); child tax credit limit 46 (Credit Limit
	// Worksheet A: 2,946 - 2,900). Line 14 = 46; line 16a = 4,354; line 17 =
	// 3,400; line 20 = 15% x 57,500 = 8,625; ACTC 3,400. Line 29 = 1,000.
	res := mustCompute(t, Input{Year: 2025, FilingStatus: "mfj", Taxpayer: person("1985-01-01"), Spouse: personP("1986-01-01"),
		Dependents: []Dependent{child("2016-01-01"), child("2019-01-01")}, W2s: []W2{w2(Taxpayer, 60000)}})
	// Compute also runs the return once more for the marginal rate, so the
	// slots ran twice; the first run is the return itself.
	if len(seen) < 3 || seen[0] != 2946 || seen[1] != 1746 || seen[2] != 246 {
		t.Errorf("credit limits seen by the slots = %v, want 2946, 1746, 246 first", seen)
	}
	expect(t, res, "f1040s3", map[string]int64{"2": 1200, "3": 1500, "4": 200, "8": 2900})
	expect(t, res, "f1040s8", map[string]int64{"ws.clwa.2": 2900, "13": 46, "14": 46, "16a": 4354, "17": 3400, "20": 8625, "27": 3400})
	expect(t, res, "f1040", map[string]int64{"18": 2946, "19": 46, "20": 2900, "21": 2946, "22": 0, "28": 3400, "29": 1000, "32": 4400})
}

package calc

import "testing"

// seModule installs a Schedule SE test module that attaches one schedule per
// person with the given line 6 (self-employment income) and its tax.
func seModule(t *testing.T, income map[Owner]int64) {
	t.Helper()
	withModule(t, SlotSelfEmployment, func(r *ret) error {
		for _, o := range []Owner{Taxpayer, Spouse} {
			v, ok := income[o]
			if !ok {
				continue
			}
			f := r.formCopy("f1040sse", 0, string(o))
			r.put(f, "6", v, ex("Self-employment income", "Test module.", "test"))
			r.attach(f)
		}
		return nil
	})
}

func medicareW2(o Owner, employer string, wages, box6 int64) W2 {
	return W2{Owner: o, Employer: employer, Wages: Dollars(wages), MedicareWages: Dollars(wages), MedicareTax: Dollars(box6)}
}

// Form 8959, the othertaxes research examples (section 4.4) and the
// examples of the 2026 draft instructions.
func TestForm8959(t *testing.T) {
	// 2025 joint, two earners. A: box 5 230,000, box 6 3,335 + 270 (0.9% of
	// the 30,000 over 200,000) = 3,605; B: box 5 90,000, box 6 1,305. Line 4
	// = 320,000; line 6 = 70,000; line 7 = 630 = line 18 (2025 Schedule 2
	// line 11). Part V: 19 = 4,910; 21 = 1.45% x 320,000 = 4,640; 22 = 270 =
	// line 24, added to Form 1040 line 25c.
	res := mustCompute(t, Input{Year: 2025, FilingStatus: "mfj", Taxpayer: person("1980-01-01"), Spouse: personP("1981-01-01"),
		W2s: []W2{medicareW2(Taxpayer, "A", 230000, 3605), medicareW2(Spouse, "B", 90000, 1305)}})
	expect(t, res, "f8959", map[string]int64{"1": 320000, "4": 320000, "5": 250000, "6": 70000, "7": 630, "18": 630, "19": 4910, "20": 320000, "21": 4640, "22": 270, "24": 270})
	expect(t, res, "f1040s2", map[string]int64{"11": 630})
	expect(t, res, "f1040", map[string]int64{"25c": 270})

	// 2026 single, wages 150,000 and self-employment income 92,350 (Schedule
	// SE line 6). Wages are under 200,000: lines 6 and 7 are 0. Part IV: 13
	// = 92,350; 14 = 200,000; 15 = 150,000; 16 = 50,000; 17 = 42,350; 18 =
	// 381.15 (381), Schedule 2 line 11. Withholding: 19 = 2,175 = 21; 22 = 0.
	t.Run("wages and self-employment", func(t *testing.T) {
		seModule(t, map[Owner]int64{Taxpayer: 92350})
		res := mustCompute(t, Input{Year: 2026, FilingStatus: "single", Taxpayer: person("1980-01-01"), W2s: []W2{medicareW2(Taxpayer, "Shop", 150000, 2175)}})
		expect(t, res, "f8959", map[string]int64{"4": 150000, "6": 0, "7": 0, "12": 0, "13": 92350, "14": 200000, "15": 150000, "16": 50000, "17": 42350, "18": 381, "19": 2175, "21": 2175, "22": 0, "24": 0})
		expect(t, res, "f1040s2", map[string]int64{"11": 381, "17b": 0})
	})

	// Kathleen and Liam (2026 draft instructions, Part IV): joint; her wages
	// 130,000; his self-employment income 140,000. 15 = 130,000; 16 =
	// 120,000; 17 = 20,000; 18 = 180.
	t.Run("Kathleen and Liam", func(t *testing.T) {
		seModule(t, map[Owner]int64{Spouse: 140000})
		res := mustCompute(t, Input{Year: 2026, FilingStatus: "mfj", Taxpayer: person("1980-01-01"), Spouse: personP("1981-01-01"),
			W2s: []W2{medicareW2(Taxpayer, "Clinic", 130000, 1885)}})
		expect(t, res, "f8959", map[string]int64{"4": 130000, "7": 0, "13": 140000, "14": 250000, "15": 130000, "16": 120000, "17": 20000, "18": 180})
	})

	// Example 4 (Don): separate return, wages 200,000 and self-employment
	// income 150,000. Wages: 200,000 - 125,000 = 75,000 x 0.9% = 675 (line
	// 7 and 12, Schedule 2 line 17b). Self-employment: the threshold is used
	// up by wages (16 = 0), so all 150,000: 1,350 (line 18, Schedule 2 line
	// 11). His employer withheld nothing extra (wages not over 200,000).
	t.Run("Don", func(t *testing.T) {
		seModule(t, map[Owner]int64{Taxpayer: 150000})
		res := mustCompute(t, Input{Year: 2026, FilingStatus: "mfs", Taxpayer: person("1980-01-01"), W2s: []W2{medicareW2(Taxpayer, "Firm", 200000, 2900)}})
		expect(t, res, "f8959", map[string]int64{"5": 125000, "6": 75000, "7": 675, "12": 675, "16": 0, "17": 150000, "18": 1350, "22": 0})
		expect(t, res, "f1040s2", map[string]int64{"11": 1350, "17b": 675})
	})

	// 2026 separate return, wages 130,000 (research example 3): 6 = 5,000;
	// tax 45 (Schedule 2 line 17b).
	res = mustCompute(t, Input{Year: 2026, FilingStatus: "mfs", Taxpayer: person("1980-01-01"), W2s: []W2{medicareW2(Taxpayer, "Firm", 130000, 1885)}})
	expect(t, res, "f8959", map[string]int64{"6": 5000, "7": 45, "12": 45})
	expect(t, res, "f1040s2", map[string]int64{"17b": 45})

	// Example 6 (George and Helen): joint, his wages 190,000 and her RRTA
	// compensation 150,000. They are not combined and neither is over
	// 250,000, and no single W-2 is over 200,000: no Form 8959.
	res = mustCompute(t, Input{Year: 2026, FilingStatus: "mfj", Taxpayer: person("1980-01-01"), Spouse: personP("1981-01-01"),
		W2s:           []W2{medicareW2(Taxpayer, "Shop", 190000, 2755)},
		OtherTaxForms: OtherTaxForms{Medicare: MedicareItems{RRTA: []RRTAItems{{Owner: Spouse, Compensation: Dollars(150000)}}}}})
	if attached(res, "f8959") {
		t.Error("Form 8959 attached for George and Helen")
	}

	// 2026 single with RRTA compensation 230,000 and 270 of Additional
	// Medicare Tax withheld on it: Part II 8 = 230,000; 10 = 30,000; 11 =
	// 270; 12 = 270. Part V: 23 = 270; 24 = 270.
	res = mustCompute(t, Input{Year: 2026, FilingStatus: "single", Taxpayer: person("1980-01-01"),
		OtherTaxForms: OtherTaxForms{Medicare: MedicareItems{RRTA: []RRTAItems{{Owner: Taxpayer, Compensation: Dollars(230000), AddlWithheld: Dollars(270)}}}}})
	expect(t, res, "f8959", map[string]int64{"4": 0, "8": 230000, "9": 200000, "10": 30000, "11": 270, "12": 270, "23": 270, "24": 270})
	expect(t, res, "f1040", map[string]int64{"25c": 270})

	// One W-2 over 200,000 on a joint return under 250,000: no tax, but the
	// form claims back the 0.9% the employer withheld on 10,000 (90).
	res = mustCompute(t, Input{Year: 2026, FilingStatus: "mfj", Taxpayer: person("1980-01-01"), Spouse: personP("1981-01-01"),
		W2s: []W2{medicareW2(Taxpayer, "Bank", 210000, 3135)}})
	expect(t, res, "f8959", map[string]int64{"4": 210000, "6": 0, "7": 0, "19": 3135, "21": 3045, "22": 90, "24": 90})
	expect(t, res, "f1040", map[string]int64{"25c": 90})

	// Unreported tips and Form 8919 wages count as Medicare wages: 2026
	// single, box 5 195,000, tips not reported to the employer 4,000 (line
	// 1c, used as Form 4137 line 6), Form 8919 wages 6,000: line 4 =
	// 205,000; tax 45.
	res = mustCompute(t, Input{Year: 2026, FilingStatus: "single", Taxpayer: person("1980-01-01"), W2s: []W2{medicareW2(Taxpayer, "Diner", 195000, 2828)},
		Income: OtherIncome{TipsNotOnW2: Dollars(4000), Form8919Wages: Dollars(6000)}})
	expect(t, res, "f8959", map[string]int64{"1": 195000, "2": 4000, "3": 6000, "4": 205000, "6": 5000, "7": 45})

	// Under every threshold: no form.
	res = mustCompute(t, Input{Year: 2026, FilingStatus: "single", Taxpayer: person("1980-01-01"), W2s: []W2{medicareW2(Taxpayer, "Shop", 150000, 2175)}})
	if attached(res, "f8959") {
		t.Error("Form 8959 attached under the threshold")
	}
}

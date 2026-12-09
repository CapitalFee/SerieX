package calc

import "testing"

// Schedule 3 line 11 caps social security tax once per employer: two Forms
// W-2 from one employer (same identification number) are one employer.
func TestExcessSocialSecurityPerEmployer(t *testing.T) {
	job := func(employer, ein string, ssTax int64) W2 {
		w := w2(Taxpayer, ssTax*100/62)
		w.Employer, w.EIN, w.SSTax = employer, ein, Dollars(ssTax)
		return w
	}
	// 2026: two employers, 9,300 + 3,720 = 13,020 withheld; maximum
	// 11,439.00; credit 1,581.
	res := mustCompute(t, Input{Year: 2026, FilingStatus: "single", Taxpayer: person("1980-01-01"),
		W2s: []W2{job("Alpha", "12-3456789", 9300), job("Beta", "98-7654321", 3720)}})
	expect(t, res, "f1040s3", map[string]int64{"11": 1581})

	// The same two W-2s from one employer (same number, written two ways):
	// one employer, so no credit; it should not have withheld past the
	// maximum and must refund 1,581 itself (a note says so).
	res = mustCompute(t, Input{Year: 2026, FilingStatus: "single", Taxpayer: person("1980-01-01"),
		W2s: []W2{job("Alpha Inc", "12-3456789", 9300), job("Alpha Inc (2nd W-2)", "123456789", 3720)}})
	expect(t, res, "f1040s3", map[string]int64{"11": 0})
	if !hasNote(res, "withheld more social security tax than the yearly maximum") {
		t.Error("missing note asking the employer for a refund")
	}

	// No identification numbers but the same employer name: each W-2 still
	// counts (the credit is taken) with a note to check.
	res = mustCompute(t, Input{Year: 2026, FilingStatus: "single", Taxpayer: person("1980-01-01"),
		W2s: []W2{job("Gamma", "", 9300), job("gamma ", "", 3720)}})
	expect(t, res, "f1040s3", map[string]int64{"11": 1581})
	if !hasNote(res, "have no employer identification number") {
		t.Error("missing note on two W-2s without numbers")
	}
}

package withholding

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func TestFormatting(t *testing.T) {
	cases := map[string]string{
		money(623077): "$6,230.77", money(-3515): "-$35.15", money(5): "$0.05", money(100000000): "$1,000,000.00",
		wholeMoney(18450000): "$184,500", wholeMoney(-100): "-$1", wholeMoney(12345): "$123.45",
		rate(620): "6.2%", rate(145): "1.45%", rate(2200): "22%", rate(90): "0.9%",
		listWords(nil): "", listWords([]string{"a"}): "a", listWords([]string{"a", "b", "c"}): "a, b and c",
		plural(1, "paycheck"): "1 paycheck", plural(4, "paycheck"): "4 paychecks",
		frequencyWords("daily"): "daily", dayWords(date("2026-11-14")): "a Saturday", dayWords(date("2026-11-26")): "Thanksgiving Day",
	}
	for got, want := range cases {
		if got != want {
			t.Errorf("got %q, want %q", got, want)
		}
	}
	// halves round away from zero
	for _, c := range [][3]int64{{5, 2, 3}, {-5, 2, -3}, {4, 2, 2}, {7, 4, 2}, {-7, 4, -2}} {
		if got := divRound(c[0], c[1]); got != c[2] {
			t.Errorf("divRound(%d, %d) = %d, want %d", c[0], c[1], got, c[2])
		}
	}
	if clamp(-1, 0, 5) != 0 || clamp(9, 0, 5) != 5 || clamp(3, 0, 5) != 3 {
		t.Error("clamp")
	}
	if shortDate(time.Date(2026, 11, 6, 0, 0, 0, 0, time.UTC)) != "Nov 6" {
		t.Error("shortDate")
	}
}

// A governmental 457(b) plan reports codes G (before tax) and EE (Roth); the
// stub's own Social Security and Medicare tax are used for boxes 4 and 6, and
// a note says when they don't match the rates.
func TestPlan457bAndStubTaxes(t *testing.T) {
	in := harold()
	in.RetirementPlan = Plan457b
	in.YTDRoth = 1100_00
	in.YTDSocialSecurityTax = 8498_77 // 6.2% of 137,076.92
	in.YTDMedicareTax = 1987_62       // 1.45%
	p := mustProject(t, in)
	if p.W2.Code("G") != 10000_02 || p.W2.Code("EE") != 1300_00 || p.W2.Code("D") != 0 {
		t.Fatalf("box 12 %+v", p.W2.Box12)
	}
	// 22 x 50 = 1,100 of Roth money so far, 50.00 a paycheck: 1,100 + 4 x 50 = 1,300
	if p.W2.Box4 != 10044_01 || p.W2.Box6 != 2349_02 {
		t.Fatalf("boxes 4 and 6: %d, %d", p.W2.Box4, p.W2.Box6)
	}
	for _, n := range p.Notes {
		if strings.Contains(n, "differs") {
			t.Errorf("unexpected note %q", n)
		}
	}
	if !strings.Contains(stepText(p.Steps, "w2"), "box 12 code G $10,000.02 (before-tax 457(b) money) and box 12 code EE $1,300.00 (Roth 457(b) money)") {
		t.Errorf("w2 step %q", stepText(p.Steps, "w2"))
	}
	in.YTDSocialSecurityTax = 7000_00
	in.YTDMedicareTax = 1500_00
	p = mustProject(t, in)
	joined := strings.Join(p.Notes, " ")
	if !strings.Contains(joined, "The stub's Social Security tax ($7,000.00) differs from 6.2% of the Social Security wages so far ($8,498.77).") ||
		!strings.Contains(joined, "The stub's Medicare tax ($1,500.00) differs from the Medicare tax on the wages so far ($1,987.62)") {
		t.Errorf("notes %q", p.Notes)
	}
	// box 4 = the stub's 7,000.00 + 4 x 386.31
	if p.W2.Box4 != 7000_00+4*386_31 {
		t.Errorf("box 4 %d", p.W2.Box4)
	}
}

// Social Security wages already over the wage base and Medicare wages already
// over $200,000 at the stub: the paychecks left withhold no Social Security
// tax, and Additional Medicare Tax on all of their pay.
func TestOverTheLimitsAlready(t *testing.T) {
	p := mustProject(t, Input{
		PayStub:      PayStub{PayDate: "2026-11-30", Frequency: Monthly, YTDGross: 242000_00, YTDFederalTax: 50000_00, TakeHome: 13000_00},
		FilingStatus: "single",
	})
	// 11 paychecks of 22,000; one left, Dec 31: Social Security 0; Medicare
	// 1.45% x 22,000 = 319.00 plus 0.9% x 22,000 = 198.00.
	c := p.Paychecks[0]
	if p.PaychecksLeft != 1 || c.SocialSecurityTax != 0 || c.MedicareTax != 517_00 || c.AdditionalMedicareTax != 198_00 {
		t.Fatalf("paycheck %+v", c)
	}
	if !strings.Contains(stepText(p.Steps, "socialSecurity"), "already reach that limit, so the paychecks left withhold none") ||
		!strings.Contains(stepText(p.Steps, "medicare"), "are already over it, so the paychecks left withhold $198.00 of it in all") {
		t.Errorf("steps %q / %q", stepText(p.Steps, "socialSecurity"), stepText(p.Steps, "medicare"))
	}
	r := mustChange(t, p, ChangeRequest{Changes: []Change{{KindRetirement, 1000_00}}})
	if stepText(r.Steps, "change") != "Putting $1,000.00 more into the 401(k) before tax from the last paycheck lowers the pay that federal income tax is figured on. Social Security and Medicare tax are still figured on that money." {
		t.Errorf("change step %q", stepText(r.Steps, "change"))
	}
}

// The loader refuses broken data, so a typo can't slip into the tables.
func TestBuildYearRefusesBrokenData(t *testing.T) {
	sources := map[string]fileSource{"doc": {Title: "A document", URL: "https://example.irs.gov/doc.pdf"}}
	val := fileValue{Value: "1", Status: Final, Doc: "doc", At: "p. 1"}
	// good builds new maps each time, so one case's edit can't reach another.
	good := func() fileYear {
		rows := map[string][]fileRow{}
		for _, st := range w4Statuses {
			rows[st] = []fileRow{{"0", "0", "0"}, {"100", "0", "10"}}
		}
		cb := map[string][]fileRow{}
		for k, v := range rows {
			cb[k] = append([]fileRow{}, v...)
		}
		rules := map[string]fileRule{}
		for _, n := range ruleNames {
			rules[n] = fileRule{Doc: "doc", At: "p. 2"}
		}
		return fileYear{
			Year:               2030,
			Federal:            fileFederal{Status: Final, Doc: "doc", At: "p. 3", CopiedFrom: "here", Line1gMFJ: "12900", Line1gOther: "8600", Standard: rows, Checkbox: cb},
			SocialSecurityRate: val, SocialSecurityWageBase: val, MedicareRate: val, AdditionalMedicareRate: val, AdditionalMedicareThreshold: val,
			Rules: rules,
		}
	}
	if _, err := buildYear(ptr(good()), sources); err != nil {
		t.Fatalf("good data refused: %v", err)
	}
	broken := map[string]func(*fileYear){
		"unknown source":    func(f *fileYear) { f.MedicareRate.Doc = "nowhere" },
		"no page":           func(f *fileYear) { f.Federal.At = " " },
		"bad status":        func(f *fileYear) { f.Federal.Status = "draft" },
		"zero rate":         func(f *fileYear) { f.SocialSecurityRate.Value = "0" },
		"value status":      func(f *fileYear) { f.MedicareRate.Status = "maybe" },
		"three decimals":    func(f *fileYear) { f.AdditionalMedicareRate.Value = "0.901" },
		"a rule missing":    func(f *fileYear) { delete(f.Rules, "w2"); f.Rules["other"] = fileRule{Doc: "doc", At: "p. 1"} },
		"too few rules":     func(f *fileYear) { delete(f.Rules, "w2") },
		"no copy source":    func(f *fileYear) { f.Federal.CopiedFrom = "" },
		"bad line 1g":       func(f *fileYear) { f.Federal.Line1gMFJ = "12,900" },
		"a status missing":  func(f *fileYear) { delete(f.Federal.Standard, "hoh") },
		"rows out of order": func(f *fileYear) { f.Federal.Checkbox["single"][1].Over = "0" },
		"wrong column C": func(f *fileYear) {
			f.Federal.Checkbox["mfj"] = append(f.Federal.Checkbox["mfj"], fileRow{"200", "11", "12"})
		},
		"reuse a missing year": func(f *fileYear) {
			f.Federal = fileFederal{Status: Estimate, From: 2019, Doc: "doc", At: "p. 3", Note: "Estimate."}
		},
		"reuse with amounts": func(f *fileYear) { f.Federal.From = 2026; f.Federal.Status = Estimate; f.Federal.Note = "Estimate." },
		"reuse as final": func(f *fileYear) {
			f.Federal = fileFederal{Status: Final, From: 2026, Doc: "doc", At: "p. 3", Note: "x"}
		},
		"note source unknown": func(f *fileYear) { f.Federal.NoteDoc = "nowhere" },
	}
	for name, edit := range broken {
		f := good()
		edit(&f)
		if _, err := buildYear(&f, sources); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	// The wrong column C case is wrong only by the base: 100 + 100 x 10% would be 10.
	f := good()
	f.Federal.Checkbox["mfj"] = append(f.Federal.Checkbox["mfj"], fileRow{"200", json.Number("10"), "12"})
	if _, err := buildYear(&f, sources); err != nil {
		t.Errorf("a right column C refused: %v", err)
	}
}

func ptr[T any](v T) *T { return &v }

package calc

import (
	"errors"
	"strings"
	"testing"
)

func months(c string) []string {
	out := make([]string, 12)
	for i := range out {
		out[i] = c
	}
	return out
}

func coverage(spec ...string) []string {
	// spec: pairs of month count and coverage, for example "6", "family".
	var out []string
	for i := 0; i+1 < len(spec); i += 2 {
		n := 0
		for _, ch := range spec[i] {
			n = n*10 + int(ch-'0')
		}
		for j := 0; j < n; j++ {
			out = append(out, spec[i+1])
		}
	}
	return out
}

func hsaForm8889(t *testing.T, res *Result, owner Owner) *Form {
	t.Helper()
	for _, f := range res.Forms {
		if f.ID == "f8889" && f.Owner == string(owner) {
			return f
		}
	}
	return nil
}

// Form 8889 Part I, worked by hand from the 2026 draft and 2025 Instructions
// for Form 8889 (line 3 rules 1-6, the Line 3 Limitation Chart, lines 6, 7,
// 9 and 13) and the 2026 limits of Revenue Procedure 2025-19 ($4,400
// self-only, $8,750 family, $1,000 catch-up at 55).
func TestForm8889Contributions(t *testing.T) {
	base := func(st string) Input {
		in := Input{Year: 2026, FilingStatus: st, Taxpayer: person("1985-03-01"), W2s: []W2{{Owner: Taxpayer, Employer: "Acme", Wages: Dollars(90000), FedWithheld: Dollars(12000)}}}
		if st == "mfj" || st == "mfs" {
			in.Spouse = personP("1966-07-01") // 60 at the end of 2026
		}
		return in
	}
	// Self-only all year, age 41, $3,000 direct and $1,000 through payroll
	// (W-2 code W): line 3 4,400; line 9 1,000; line 12 3,400; line 13 3,000;
	// room 400. Schedule 1 line 13 = 3,000.
	in := base("single")
	in.W2s[0].Box12 = []Box12{{Code: "W", Amount: Dollars(1000).From("doc:w2/box12")}}
	in.PaymentForms.HSA = []HSAPerson{{Owner: Taxpayer, Coverage: months("self"), Contributions: Dollars(3000)}}
	res := mustCompute(t, in)
	f := hsaForm8889(t, res, Taxpayer)
	if f == nil || !f.Checks["1.self_only"] || f.Checks["1.family"] {
		t.Fatalf("form %v", f)
	}
	expect(t, res, "f8889", map[string]int64{"2": 3000, "3": 4400, "5": 4400, "6": 4400, "8": 4400, "9": 1000, "11": 1000, "12": 3400, "13": 3000})
	expect(t, res, "f1040s1", map[string]int64{"13": 3000, "26": 3000})
	expect(t, res, "f1040", map[string]int64{"10": 3000, "11a": 87000, "ws.hsa.taxpayer.room": 400, "ws.hsa.taxpayer.excess": 0})
	if e := f.Explain["9"]; len(e.Inputs) != 1 || e.Inputs[0].Src != "doc:w2/box12" {
		t.Errorf("line 9 sources %+v", e.Inputs)
	}

	// The Ferrante household of the design: joint, family coverage all year,
	// only Maria (60) has an account and put in $6,000. Line 3 = 8,750 (the
	// catch-up of a married person goes on line 7); line 7 = 1,000; line 8 =
	// 9,750; room left 3,750, as final-ux shows ("HSA room left $3,750").
	in = base("mfj")
	in.PaymentForms.HSA = []HSAPerson{{Owner: Spouse, Coverage: months("family"), Contributions: Dollars(6000)}}
	res = mustCompute(t, in)
	if f := hsaForm8889(t, res, Spouse); f == nil || !f.Checks["1.family"] || f.Lines["3"] != 8750 || f.Lines["6"] != 8750 || f.Lines["7"] != 1000 || f.Lines["8"] != 9750 || f.Lines["13"] != 6000 {
		t.Errorf("Ferrante 8889 %v", f)
	}
	expect(t, res, "f1040", map[string]int64{"ws.hsa.spouse.room": 3750})

	// Unmarried, 55 or older, family coverage all year: 8,750 + 1,000 on line
	// 3, no line 7.
	in = base("hoh")
	in.Taxpayer = person("1968-02-02")
	in.PaymentForms.HSA = []HSAPerson{{Owner: Taxpayer, Coverage: months("family"), Contributions: Dollars(9750)}}
	res = mustCompute(t, in)
	expect(t, res, "f8889", map[string]int64{"3": 9750, "7": 0, "13": 9750})

	// Not covered on December 1, so month by month: self-only January to
	// June at age 50: 6 x 4,400 / 12 = 2,200. $3,000 in: $800 over the limit,
	// with a note.
	in = base("single")
	in.Taxpayer = person("1976-01-01")
	in.PaymentForms.HSA = []HSAPerson{{Owner: Taxpayer, Coverage: coverage("6", "self", "6", "none"), Contributions: Dollars(3000)}}
	res = mustCompute(t, in)
	expect(t, res, "f8889", map[string]int64{"3": 2200, "12": 2200, "13": 2200})
	expect(t, res, "f1040", map[string]int64{"ws.hsa.taxpayer.excess": 800, "ws.hsa.taxpayer.room": 0})
	if !hasNote(res, "got $800 more than the 2026 limit") {
		t.Error("missing excess note")
	}

	// Medicare from August 1, 2026 (age 65): eligible January to July, self-
	// only with the catch-up: 7 x 5,400 / 12 = 3,150.
	in = base("single")
	in.Taxpayer = person("1961-08-10")
	in.PaymentForms.HSA = []HSAPerson{{Owner: Taxpayer, Coverage: months("self"), MedicareStart: "2026-08-01", Contributions: Dollars(3150)}}
	res = mustCompute(t, in)
	expect(t, res, "f8889", map[string]int64{"3": 3150, "13": 3150})
	// Medicare from the 15th: August still counts (eligibility is on the
	// first day of the month): 8 x 5,400 / 12 = 3,600.
	in.PaymentForms.HSA[0].MedicareStart = "2026-08-15"
	res = mustCompute(t, in)
	expect(t, res, "f8889", map[string]int64{"3": 3600})

	// The last-month rule, 2025: unmarried, 56, covered (family) only from
	// December 1. Treated as covered all year: 8,550 + 1,000 = 9,550; month
	// by month it would be 9,550 / 12 = 796, so $8,754 depends on the
	// testing period (a note says so).
	in = Input{Year: 2025, FilingStatus: "single", Taxpayer: person("1969-05-05"), W2s: []W2{w2(Taxpayer, 120000)}}
	in.PaymentForms.HSA = []HSAPerson{{Owner: Taxpayer, Coverage: coverage("11", "none", "1", "family"), Contributions: Dollars(9550)}}
	res = mustCompute(t, in)
	expect(t, res, "f8889", map[string]int64{"3": 9550, "13": 9550})
	if !hasNote(res, "$8,754 of it depends on staying covered") {
		t.Errorf("missing last-month note: %v", res.Notes)
	}
	// Changed coverage, still covered on December 1 (rule 4): family January
	// to November, self-only in December: the larger of the month-by-month
	// limit (11 x 8,550 + 4,300) / 12 = 8,195.83, so 8,196, and December's
	// self-only 4,300 (age 40).
	in.Taxpayer = person("1985-01-01")
	in.PaymentForms.HSA = []HSAPerson{{Owner: Taxpayer, Coverage: coverage("11", "family", "1", "self"), Contributions: Dollars(5000)}}
	res = mustCompute(t, in)
	expect(t, res, "f8889", map[string]int64{"3": 8196, "13": 5000})
	if f := hsaForm8889(t, res, Taxpayer); !f.Checks["1.family"] {
		t.Error("family coverage was in effect longer")
	}

	// Married, 58, family January to June, self-only July to November, not
	// covered in December: line 3 = (6 x 8,750 + 5 x 5,400) / 12 = 6,625;
	// line 7 = 1,000 x 6 / 12 = 500; line 8 = 7,125.
	in = base("mfj")
	in.Taxpayer = person("1968-04-04")
	in.PaymentForms.HSA = []HSAPerson{{Owner: Taxpayer, Coverage: coverage("6", "family", "5", "self", "1", "none"), Contributions: Dollars(7125)}}
	res = mustCompute(t, in)
	expect(t, res, "f8889", map[string]int64{"3": 6625, "7": 500, "8": 7125, "13": 7125})

	// Coverage not entered: self-only all year is assumed, with a note.
	in = base("single")
	in.PaymentForms.HSA = []HSAPerson{{Owner: Taxpayer, Contributions: Dollars(1000)}}
	res = mustCompute(t, in)
	expect(t, res, "f8889", map[string]int64{"3": 4400, "13": 1000})
	if !hasNote(res, "assumed self-only coverage all year") {
		t.Error("missing assumption note")
	}

	// Someone else can claim you: no deduction.
	in.TaxpayerCanBeClaimed = true
	in.PaymentForms.HSA[0].Coverage = months("self")
	res = mustCompute(t, in)
	expect(t, res, "f8889", map[string]int64{"3": 0, "13": 0})
	if !hasNote(res, "can be claimed as someone's dependent") {
		t.Error("missing dependent note")
	}
}

// Spouses who both have an account and family coverage share the family
// limit (line 6): equally unless they agree otherwise. With no stated
// share, the division moves so neither is over the limit while the other
// has room.
func TestForm8889FamilyShare(t *testing.T) {
	in := Input{Year: 2026, FilingStatus: "mfj", Taxpayer: person("1985-01-01"), Spouse: personP("1986-01-01"), W2s: []W2{w2(Taxpayer, 100000)}}
	in.PaymentForms.HSA = []HSAPerson{
		{Owner: Taxpayer, Coverage: months("family"), Contributions: Dollars(7000)},
		{Owner: Spouse, Coverage: months("family"), Contributions: Dollars(1000)},
	}
	// Equal halves (4,375) would leave the taxpayer $2,625 over while the
	// spouse has $3,375 of room: the taxpayer's share becomes 80% (7,000) and
	// the spouse's 20% (1,750).
	res := mustCompute(t, in)
	tf, sf := hsaForm8889(t, res, Taxpayer), hsaForm8889(t, res, Spouse)
	if tf == nil || sf == nil || tf.Lines["6"] != 7000 || sf.Lines["6"] != 1750 || tf.Lines["13"] != 7000 || sf.Lines["13"] != 1000 {
		t.Fatalf("shared limit: %v / %v", tf, sf)
	}
	expect(t, res, "f1040s1", map[string]int64{"13": 8000})
	expect(t, res, "f1040", map[string]int64{"ws.hsa.taxpayer.room": 0, "ws.hsa.spouse.room": 750})
	if !strings.Contains(tf.Explain["6"].Formula, "share is 80%") {
		t.Errorf("explanation %q", tf.Explain["6"].Formula)
	}
	// A stated share of 50%: the taxpayer is $2,625 over.
	half := 50
	in.PaymentForms.HSA[0].FamilyShare = &half
	res = mustCompute(t, in)
	tf = hsaForm8889(t, res, Taxpayer)
	if tf.Lines["6"] != 4375 || tf.Lines["13"] != 4375 {
		t.Errorf("stated share: %v", tf.Lines)
	}
	expect(t, res, "f1040", map[string]int64{"ws.hsa.taxpayer.excess": 2625})
	// Only one spouse has family coverage months: no sharing (the other
	// spouse, self-only, keeps the self-only limit).
	in.PaymentForms.HSA[0].FamilyShare = nil
	in.PaymentForms.HSA[1].Coverage = months("none")
	res = mustCompute(t, in)
	expect(t, res, "f8889", map[string]int64{"6": 8750, "13": 7000})
}

// Part II and Part III, and the amounts that become other income.
func TestForm8889Distributions(t *testing.T) {
	base := func(year int) Input {
		return Input{Year: year, FilingStatus: "single", Taxpayer: person("1980-01-01"), W2s: []W2{w2(Taxpayer, 80000)}}
	}
	// $2,500 distributed (code 1), $1,800 of it paid medical costs: $700
	// taxable (Schedule 1 line 8f) and a 20% additional tax of $140
	// (Schedule 2 line 13c on the 2026 draft, 17c on the 2025 form).
	for _, year := range []int{2025, 2026} {
		in := base(year)
		in.PaymentForms.HSA = []HSAPerson{{Owner: Taxpayer, Coverage: months("self"), Distributions: []HSADistribution{{Payer: "HSA Bank", Gross: Dollars(2500), Code: "1", Medical: Dollars(1800)}}}}
		res := mustCompute(t, in)
		expect(t, res, "f8889", map[string]int64{"14a": 2500, "14c": 2500, "15": 1800, "16": 700, "17b": 140})
		expect(t, res, "f1040s1", map[string]int64{"8f": 700, "9": 700})
		key := map[int]string{2025: "17c", 2026: "13c"}[year]
		expect(t, res, "f1040s2", map[string]int64{key: 140})
		if f := hsaForm8889(t, res, Taxpayer); f.Checks["17a"] {
			t.Errorf("%d: no exception applies", year)
		}
	}
	// After 65 the 20% tax does not apply (box 17a checked).
	in := base(2026)
	in.Taxpayer = person("1958-03-03")
	in.PaymentForms.HSA = []HSAPerson{{Owner: Taxpayer, Coverage: months("none"), Distributions: []HSADistribution{{Gross: Dollars(2500), Code: "1"}}}}
	res := mustCompute(t, in)
	expect(t, res, "f8889", map[string]int64{"16": 2500, "17b": 0})
	if f := hsaForm8889(t, res, Taxpayer); !f.Checks["17a"] {
		t.Error("17a: the owner is over 65")
	}
	// A disability distribution (code 3) is excepted; a normal one is not:
	// 20% of the $400 taxable normal one is $80.
	in = base(2026)
	in.PaymentForms.HSA = []HSAPerson{{Owner: Taxpayer, Coverage: months("self"), Distributions: []HSADistribution{
		{Gross: Dollars(1000), Code: "3"}, {Gross: Dollars(500), Code: "1", Medical: Dollars(100)}}}}
	res = mustCompute(t, in)
	expect(t, res, "f8889", map[string]int64{"14a": 1500, "15": 100, "16": 1400, "17b": 80})
	// An excess contribution taken out (code 2): $1,050 with $50 of
	// earnings. All of it goes on line 14b; the earnings are other income
	// (Schedule 1 line 8z).
	in = base(2026)
	in.PaymentForms.HSA = []HSAPerson{{Owner: Taxpayer, Coverage: months("self"), Distributions: []HSADistribution{{Gross: Dollars(1050), EarningsOnExcess: Dollars(50), Code: "2"}}}}
	res = mustCompute(t, in)
	expect(t, res, "f8889", map[string]int64{"14a": 1050, "14b": 1050, "14c": 0, "16": 0})
	expect(t, res, "f1040s1", map[string]int64{"8z": 50, "8f": 0})
	if s1 := res.Form("f1040s1"); !strings.Contains(s1.Text["8z.type"], "Earnings on excess HSA contributions") {
		t.Errorf("8z type %q", s1.Text["8z.type"])
	}
	// Excess employer contributions: $5,000 through payroll against the
	// $4,400 limit. Line 12 = 0, line 13 = 0, and the $600 excess is other
	// income, added to what was already on line 8z.
	in = base(2026)
	in.W2s[0].Box12 = []Box12{{Code: "W", Amount: Dollars(5000)}}
	in.Income.Line8 = []LineAmount{{Line: "8z", Amount: Dollars(300), Type: "Prize"}}
	in.PaymentForms.HSA = []HSAPerson{{Owner: Taxpayer, Coverage: months("self")}}
	res = mustCompute(t, in)
	expect(t, res, "f8889", map[string]int64{"9": 5000, "12": 0, "13": 0})
	expect(t, res, "f1040s1", map[string]int64{"8z": 900})
	expect(t, res, "f1040", map[string]int64{"ws.hsa.taxpayer.excess": 600})
	if s1 := res.Form("f1040s1"); s1.Text["8z.type"] != "Prize; Excess employer HSA contributions" || len(s1.Explain["8z"].Inputs) != 2 {
		t.Errorf("8z %q %+v", s1.Text["8z.type"], s1.Explain["8z"])
	}
	// The employer put the excess in box 1 already: not added again.
	in.PaymentForms.HSA[0].ExcessEmployerInWages = true
	res = mustCompute(t, in)
	expect(t, res, "f1040s1", map[string]int64{"8z": 300})
	// Part III: $2,000 that counted only by last year's last-month rule
	// becomes income, plus 10%: line 20 = 2,000 (Schedule 1 line 8f), line 21
	// = 200 (Schedule 2 line 13d).
	in = base(2026)
	in.PaymentForms.HSA = []HSAPerson{{Owner: Taxpayer, Coverage: coverage("3", "self", "9", "none"), LastMonthRuleIncome: Dollars(2000)}}
	res = mustCompute(t, in)
	expect(t, res, "f8889", map[string]int64{"18": 2000, "20": 2000, "21": 200})
	expect(t, res, "f1040s1", map[string]int64{"8f": 2000})
	expect(t, res, "f1040s2", map[string]int64{"13d": 200})
	// Last year's $1,000 excess (a Form 5329 fact) is absorbed by this
	// year's unused limit: $3,000 put in against $4,400, so line 13 = 3,000 +
	// 1,000 = 4,000 and the room left is 400.
	in = base(2026)
	in.PaymentForms.HSA = []HSAPerson{{Owner: Taxpayer, Coverage: months("self"), Contributions: Dollars(3000)}}
	in.OtherTaxForms.IRAs = []IRAFacts{{Owner: Taxpayer, PriorExcessHSA: Dollars(1000)}}
	res = mustCompute(t, in)
	expect(t, res, "f8889", map[string]int64{"13": 4000})
	expect(t, res, "f1040", map[string]int64{"ws.hsa.taxpayer.room": 400})
}

// Payouts after the owner's death, from the Instructions for Forms 1099-SA
// and 5498-SA (box 3 codes 4 and 6; Death of Account Holder), the 2025
// Instructions for Form 8889 (Death of Account Beneficiary) and IRC
// 223(f)(8).
func TestForm8889AfterDeath(t *testing.T) {
	// The spouse died on March 1, 2026; the taxpayer, the surviving spouse,
	// took $2,000 from the account (code 4, box 4 $50,000), all for medical
	// costs. The surviving spouse owns the account now, so box 1 goes on line
	// 14a, not the $50,000: lines 14a 2,000, 15 2,000, 16 0.
	sp := personP("1970-06-01")
	sp.DeathDate = "2026-03-01"
	in := Input{Year: 2026, FilingStatus: "mfj", Taxpayer: person("1975-05-05"), Spouse: sp, W2s: []W2{w2(Taxpayer, 80000)}}
	in.PaymentForms.HSA = []HSAPerson{{Owner: Taxpayer, Coverage: months("none"),
		Distributions: []HSADistribution{{Payer: "HSA Bank", Gross: Dollars(2000), Code: "4", DeathValue: Dollars(50000), Medical: Dollars(2000)}}}}
	res := mustCompute(t, in)
	expect(t, res, "f8889", map[string]int64{"14a": 2000, "15": 2000, "16": 0, "17b": 0})
	expect(t, res, "f1040s1", map[string]int64{"8f": 0, "8z": 0})
	if !hasNote(res, "SerieX assumed the surviving spouse") {
		t.Error("missing note on the assumed beneficiary")
	}
	// Not spent on medical costs: $2,000 taxable, and the 20% tax ($400)
	// applies because the surviving spouse (51) is neither 65 nor disabled.
	in.PaymentForms.HSA[0].Distributions[0].Medical = Cents(0)
	res = mustCompute(t, in)
	expect(t, res, "f8889", map[string]int64{"14a": 2000, "16": 2000, "17b": 400})
	expect(t, res, "f1040s2", map[string]int64{"13c": 400})
	if f := hsaForm8889(t, res, Taxpayer); f.Checks["17a"] {
		t.Error("17a: no exception for the surviving spouse")
	}

	// A son paid in the year of his mother's death (code 4; single, nobody on
	// the return died, so another person is assumed): box 1 12,300, box 4
	// 12,000, and he paid $1,000 of her medical bills within a year. Line
	// 14a 12,000 (the value on the date of death), line 15 1,000, line 16
	// 11,000, no 20% tax (17a); the $300 earned after the death is other
	// income. Part I stays empty and no room is shown.
	in = Input{Year: 2026, FilingStatus: "single", Taxpayer: person("1990-02-02"), W2s: []W2{w2(Taxpayer, 60000)}}
	in.PaymentForms.HSA = []HSAPerson{{Owner: Taxpayer, Distributions: []HSADistribution{{Payer: "HSA Bank", Gross: Dollars(12300), Code: "4", DeathValue: Dollars(12000), Medical: Dollars(1000)}}}}
	res = mustCompute(t, in)
	f := hsaForm8889(t, res, Taxpayer)
	expect(t, res, "f8889", map[string]int64{"14a": 12000, "14c": 12000, "15": 1000, "16": 11000, "17b": 0})
	if f == nil || !f.Checks["17a"] || f.Checks["1.self_only"] {
		t.Fatalf("inherited account: %v", f)
	}
	for _, k := range []string{"2", "3", "8", "12", "13"} {
		if _, ok := f.Lines[k]; ok {
			t.Errorf("Part I line %s should stay empty", k)
		}
	}
	expect(t, res, "f1040s1", map[string]int64{"8f": 11000, "8z": 300, "13": 0})
	if s1 := res.Form("f1040s1"); s1.Text["8z.type"] != hsaAfterDeathKind {
		t.Errorf("8z type %q", s1.Text["8z.type"])
	}
	if _, ok := res.Form("f1040").Lines["ws.hsa.taxpayer.room"]; ok {
		t.Error("no room without an account of one's own")
	}
	if !hasNote(res, "SerieX assumed someone other than a spouse") || !hasNote(res, "Death of HSA account beneficiary") || hasNote(res, "are not entered") {
		t.Errorf("notes %v", res.Notes)
	}
	// Stated as another person: the same, without the assumption note.
	in.PaymentForms.HSA[0].Distributions[0].Beneficiary = BeneficiaryOther
	res = mustCompute(t, in)
	expect(t, res, "f8889", map[string]int64{"14a": 12000, "16": 11000})
	if hasNote(res, "SerieX assumed") {
		t.Error("no assumption when the beneficiary is given")
	}
	// Box 4 not entered: box 1 is used until it is, with a note.
	in.PaymentForms.HSA[0].Distributions[0].DeathValue = Cents(0)
	res = mustCompute(t, in)
	expect(t, res, "f8889", map[string]int64{"14a": 12300, "16": 11300})
	expect(t, res, "f1040s1", map[string]int64{"8z": 0})
	if !hasNote(res, "enter its box 4") {
		t.Error("missing box 4 note")
	}
	// Paid only in part this year ($5,000 of a $12,000 account): the whole
	// value on the date of death is income now.
	in.PaymentForms.HSA[0].Distributions[0].Gross, in.PaymentForms.HSA[0].Distributions[0].DeathValue = Dollars(5000), Dollars(12000)
	res = mustCompute(t, in)
	expect(t, res, "f8889", map[string]int64{"14a": 12000, "16": 11000})
	if !hasNote(res, "Only part of the account was paid out this year") {
		t.Error("missing part-payout note")
	}

	// The son again, the year after the death (code 6): the $12,000 value was
	// income for the year of death, so only the $300 earned since is income
	// now (Schedule 1 line 8z), and there is no Form 8889.
	in.PaymentForms.HSA = []HSAPerson{{Owner: Taxpayer, Distributions: []HSADistribution{{Payer: "HSA Bank", Gross: Dollars(12300), Code: "6", DeathValue: Dollars(12000)}}}}
	res = mustCompute(t, in)
	if attached(res, "f8889") {
		t.Error("no Form 8889 for a code 6 payout")
	}
	expect(t, res, "f1040s1", map[string]int64{"8f": 0, "8z": 300})
	if !hasNote(res, "was worth $12,000 on the date of death") {
		t.Errorf("missing year-of-death note: %v", res.Notes)
	}
	// Without box 4 the earnings can't be told apart: nothing is added, and
	// a note asks for box 4 (never the whole payout taxed a second time).
	in.PaymentForms.HSA[0].Distributions[0].DeathValue = Cents(0)
	res = mustCompute(t, in)
	expect(t, res, "f1040s1", map[string]int64{"8f": 0, "8z": 0})
	if !hasNote(res, "Enter its box 4") {
		t.Error("missing box 4 note")
	}

	// The final return of a person who died on May 1, 2026, whose account
	// went to the estate: the $30,000 value on the date of death goes on
	// line 14a with no 20% tax; medical costs paid after the death don't
	// reduce it; the $500 earned since is the estate's income.
	in = Input{Year: 2026, FilingStatus: "single", Taxpayer: person("1950-02-02"), W2s: []W2{w2(Taxpayer, 20000)}}
	in.Taxpayer.DeathDate = "2026-05-01"
	in.PaymentForms.HSA = []HSAPerson{{Owner: Taxpayer, Distributions: []HSADistribution{{Gross: Dollars(30500), Code: "4", DeathValue: Dollars(30000), Medical: Dollars(2000), Beneficiary: BeneficiaryEstate}}}}
	res = mustCompute(t, in)
	expect(t, res, "f8889", map[string]int64{"14a": 30000, "15": 0, "16": 30000, "17b": 0})
	expect(t, res, "f1040s1", map[string]int64{"8f": 30000, "8z": 0})
	if !hasNote(res, "estate's income (Form 1041)") || !hasNote(res, "don't reduce the value of an account that went to the estate") {
		t.Errorf("estate notes %v", res.Notes)
	}

	// An account of one's own plus one received from a parent: Part I is
	// filled; Part II adds the inherited value with no 20% tax; a roll-over
	// of the inherited money doesn't count; the IRS statement forms are
	// noted as not made.
	in = Input{Year: 2026, FilingStatus: "single", Taxpayer: person("1980-01-01"), W2s: []W2{w2(Taxpayer, 80000)}}
	in.PaymentForms.HSA = []HSAPerson{{Owner: Taxpayer, Coverage: months("self"), Contributions: Dollars(1000),
		Distributions: []HSADistribution{{Gross: Dollars(5000), Code: "4", DeathValue: Dollars(5000), RolledOver: Dollars(500), Beneficiary: BeneficiaryOther}}}}
	res = mustCompute(t, in)
	expect(t, res, "f8889", map[string]int64{"3": 4400, "13": 1000, "14a": 5000, "14b": 0, "16": 5000, "17b": 0})
	if !hasNote(res, "marked \"statement\"") || !hasNote(res, "Only a surviving spouse can roll over") {
		t.Errorf("notes %v", res.Notes)
	}
}

// Age 65 for the 20% tax: a person is 65 from the day before the 65th
// birthday, as the core's other age-65 tests count it. Born January 2, 1961:
// 65 on January 1, 2026, so every 2026 payout is excepted. Born January 3:
// 65 during the year, so the tax is charged with a note to check the dates.
func TestForm8889Age65(t *testing.T) {
	in := Input{Year: 2026, FilingStatus: "single", Taxpayer: person("1961-01-02"), W2s: []W2{w2(Taxpayer, 50000)}}
	in.PaymentForms.HSA = []HSAPerson{{Owner: Taxpayer, Coverage: months("none"), Distributions: []HSADistribution{{Gross: Dollars(2500), Code: "1"}}}}
	res := mustCompute(t, in)
	expect(t, res, "f8889", map[string]int64{"16": 2500, "17b": 0})
	if f := hsaForm8889(t, res, Taxpayer); !f.Checks["17a"] || hasNote(res, "turns 65") {
		t.Error("born January 2: 65 all year")
	}
	in.Taxpayer = person("1961-01-03")
	res = mustCompute(t, in)
	expect(t, res, "f8889", map[string]int64{"16": 2500, "17b": 500})
	if !hasNote(res, "turns 65 this year") {
		t.Error("born January 3: turns 65 during the year")
	}
}

// Line 3 says what happened in plain words, with amounts written $8,750.
func TestForm8889Line3Words(t *testing.T) {
	in := Input{Year: 2026, FilingStatus: "single", Taxpayer: person("1985-03-01"), W2s: []W2{w2(Taxpayer, 90000)}}
	in.PaymentForms.HSA = []HSAPerson{{Owner: Taxpayer, Coverage: months("self"), Contributions: Dollars(3000)}}
	res := mustCompute(t, in)
	if e := hsaForm8889(t, res, Taxpayer).Explain["3"]; e.Formula != "taxpayer had self-only coverage all year: $4,400." {
		t.Errorf("line 3 %q", e.Formula)
	}
	// Payroll money only (no coverage entered) for the taxpayer, while the
	// spouse has family coverage: family coverage counts for both spouses,
	// so the taxpayer's limit is the family $8,750, and the words say so.
	in = Input{Year: 2026, FilingStatus: "mfj", Taxpayer: person("1985-03-01"), Spouse: personP("1986-01-01"),
		W2s: []W2{{Owner: Taxpayer, Employer: "Acme", Wages: Dollars(90000), Box12: []Box12{{Code: "W", Amount: Dollars(1000)}}}}}
	in.Taxpayer.Name, in.Spouse.Name = "Ann", "Bob"
	in.PaymentForms.HSA = []HSAPerson{{Owner: Spouse, Coverage: months("family"), Contributions: Dollars(3000)}}
	res = mustCompute(t, in)
	f := hsaForm8889(t, res, Taxpayer)
	if f == nil || f.Lines["3"] != 8750 {
		t.Fatalf("taxpayer's form %v", f)
	}
	if e := f.Explain["3"].Formula; !strings.Contains(e, "$8,750") || !strings.Contains(e, "Bob has family coverage, and family coverage counts for both spouses") || strings.Contains(e, "self-only") {
		t.Errorf("line 3 %q", e)
	}
	if !hasNote(res, "SerieX assumed coverage all year, family coverage in the months Bob has family coverage") {
		t.Errorf("notes %v", res.Notes)
	}
}

// Form 5329 Part VII (additional tax on excess HSA contributions) works from
// this form's lines, and the forms that are not made.
func TestForm8889For5329(t *testing.T) {
	in := Input{Year: 2026, FilingStatus: "single", Taxpayer: person("1980-01-01"), W2s: []W2{w2(Taxpayer, 80000)}}
	in.W2s[0].Box12 = []Box12{{Code: "W", Amount: Dollars(4000)}}
	in.PaymentForms.HSA = []HSAPerson{{Owner: Taxpayer, Coverage: months("self"), Contributions: Dollars(1500)}}
	in.OtherTaxForms.IRAs = []IRAFacts{{Owner: Taxpayer, PriorExcessHSA: Dollars(200), ExcessHSAWithdrawn: Dollars(300), HSAValue: Dollars(10000)}}
	res := mustCompute(t, in)
	// Limit 4,400; employer 4,000; line 12 = 400; line 13 = 400 (no room to
	// absorb last year's 200). Own excess 1,100, $300 taken out: $800 left
	// (a note). Form 5329: line 42 = 200, line 46 = 200 (nothing absorbs
	// it), line 47 = 800, line 48 = 1,000, line 49 = 6% = 60.
	expect(t, res, "f8889", map[string]int64{"2": 1500, "8": 4400, "9": 4000, "11": 4000, "12": 400, "13": 400})
	expect(t, res, "f5329", map[string]int64{"42": 200, "46": 200, "47": 800, "48": 1000, "49": 60})
	if !hasNote(res, "got $800 more than the 2026 limit") {
		t.Error("missing excess note")
	}
	// The excess the screens and findings read is what is left after the
	// $300 taken out, as Form 5329 line 47 counts it.
	expect(t, res, "f1040", map[string]int64{"ws.hsa.taxpayer.excess": 800})
	// Payroll money (code W) with no account facts given: Form 8889 is
	// still made, with self-only coverage assumed and a note. Limit 4,400,
	// employer 4,000, line 12 = 400.
	in.PaymentForms.HSA = nil
	in.OtherTaxForms.IRAs = nil
	res0 := mustCompute(t, in)
	expect(t, res0, "f8889", map[string]int64{"3": 4400, "9": 4000, "12": 400, "13": 0})
	if !attached(res0, "f8889") || !hasNote(res0, "assumed self-only coverage all year") {
		t.Error("code W alone needs Form 8889")
	}
	// Coverage but no money: no Form 8889, only the room on Form 1040.
	in.W2s[0].Box12 = nil
	in.OtherTaxForms.IRAs = nil
	in.PaymentForms.HSA = []HSAPerson{{Owner: Taxpayer, Coverage: months("self")}}
	res = mustCompute(t, in)
	if attached(res, "f8889") {
		t.Error("no Form 8889 without money")
	}
	for _, f := range res.Unused {
		if f.ID == "f8889" {
			t.Error("no unused Form 8889 either")
		}
	}
	expect(t, res, "f1040", map[string]int64{"ws.hsa.taxpayer.room": 4400})
}

func TestPaymentFormsInputErrors(t *testing.T) {
	sp := personP("1980-01-01")
	cases := map[string]Input{
		"paymentForms.hsa[0].coverage":                     {PaymentForms: PaymentForms{HSA: []HSAPerson{{Coverage: []string{"self"}}}}},
		"paymentForms.hsa[0].coverage[3]":                  {PaymentForms: PaymentForms{HSA: []HSAPerson{{Coverage: []string{"self", "self", "self", "both", "", "", "", "", "", "", "", ""}}}}},
		"paymentForms.hsa[0].owner":                        {PaymentForms: PaymentForms{HSA: []HSAPerson{{Owner: Spouse}}}},
		"paymentForms.hsa[1].owner":                        {PaymentForms: PaymentForms{HSA: []HSAPerson{{}, {Owner: Taxpayer}}}},
		"paymentForms.hsa[0].contributions":                {PaymentForms: PaymentForms{HSA: []HSAPerson{{Contributions: Dollars(-1)}}}},
		"paymentForms.hsa[0].medicareStart":                {PaymentForms: PaymentForms{HSA: []HSAPerson{{MedicareStart: "08/01/2026"}}}},
		"paymentForms.hsa[0].distributions[0].code":        {PaymentForms: PaymentForms{HSA: []HSAPerson{{Distributions: []HSADistribution{{Code: "9"}}}}}},
		"paymentForms.hsa[0].distributions[0].beneficiary": {PaymentForms: PaymentForms{HSA: []HSAPerson{{Distributions: []HSADistribution{{Code: "4", Beneficiary: "son"}}}}}},
		"paymentForms.estimated.payments[0].date":          {PaymentForms: PaymentForms{Estimated: EstimatedTax{Payments: []DatedPayment{{Amount: Dollars(100)}}}}},
		"paymentForms.estimated.waiver":                    {PaymentForms: PaymentForms{Estimated: EstimatedTax{Waiver: "some"}}},
		"paymentForms.asOf":                                {PaymentForms: PaymentForms{AsOf: "2026-13-01"}},
		"paymentForms.noncashGifts[0].acquired":            {PaymentForms: PaymentForms{NoncashGifts: []NoncashGift{{Acquired: "spring 2019"}}}},
		"paymentForms.extension.paying":                    {PaymentForms: PaymentForms{Extension: Extension{Paying: &Amount{Cents: -5}}}},
		"paymentForms.hsa[0].familyShare":                  {PaymentForms: PaymentForms{HSA: []HSAPerson{{FamilyShare: new(int)}}}},
		"paymentForms.hsa[0].distributions[0].medical":     {PaymentForms: PaymentForms{HSA: []HSAPerson{{Distributions: []HSADistribution{{Medical: Dollars(-2)}}}}}},
		"paymentForms.noncashGifts[0].owner":               {PaymentForms: PaymentForms{NoncashGifts: []NoncashGift{{Owner: "child"}}}},
		"paymentForms.estimated.appliedFromPriorYear":      {PaymentForms: PaymentForms{Estimated: EstimatedTax{AppliedFromPriorYear: Dollars(-1)}}},
		"paymentForms.estimated.payments[0].amount":        {PaymentForms: PaymentForms{Estimated: EstimatedTax{Payments: []DatedPayment{{Date: "2026-04-15", Amount: Dollars(-1)}}}}},
		"paymentForms.hsa[0].fundingDistributionIncome":    {PaymentForms: PaymentForms{HSA: []HSAPerson{{FundingDistributionIncome: Dollars(-1)}}}},
	}
	share := 120
	cases["paymentForms.hsa[0].familyShare"].PaymentForms.HSA[0].FamilyShare = &share
	cases["paymentForms.noncashGifts[0].cost"] = Input{PaymentForms: PaymentForms{NoncashGifts: []NoncashGift{{Cost: Dollars(-3), Value: Dollars(10)}}}}
	for field, in := range cases {
		in.Year, in.FilingStatus, in.Taxpayer = 2026, "single", person("1980-01-01")
		_, err := Compute(in)
		var ie *InputError
		if !errors.As(err, &ie) || ie.ValidationField() != field {
			t.Errorf("%s: error %v", field, err)
		}
	}
	// Two amounts below zero: the same field is named every time.
	for i := 0; i < 20; i++ {
		in := Input{Year: 2026, FilingStatus: "single", Taxpayer: person("1980-01-01"),
			PaymentForms: PaymentForms{HSA: []HSAPerson{{Contributions: Dollars(-1), ArcherMSA: Dollars(-1), FundingDistributionIncome: Dollars(-1)}}}}
		_, err := Compute(in)
		var ie *InputError
		if !errors.As(err, &ie) || ie.ValidationField() != "paymentForms.hsa[0].contributions" {
			t.Fatalf("run %d: error %v", i, err)
		}
	}
	// A separate return may carry the spouse's account (to share the family
	// limit); its form stays off this return.
	in := Input{Year: 2026, FilingStatus: "mfs", Taxpayer: person("1980-01-01"), Spouse: sp, W2s: []W2{w2(Taxpayer, 60000)},
		PaymentForms: PaymentForms{HSA: []HSAPerson{{Owner: Taxpayer, Coverage: months("family"), Contributions: Dollars(4000)}, {Owner: Spouse, Coverage: months("family"), Contributions: Dollars(2000)}}}}
	res := mustCompute(t, in)
	if hsaForm8889(t, res, Spouse) != nil {
		t.Error("the spouse's Form 8889 belongs on the spouse's return")
	}
	// Equal halves of 8,750 on a separate return with no stated share.
	expect(t, res, "f8889", map[string]int64{"6": 4375, "13": 4000})
}

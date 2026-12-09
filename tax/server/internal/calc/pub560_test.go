package calc

import (
	"strings"
	"testing"

	"seriextax/internal/taxdata"
)

// The Publication 560 (2025) Deduction Worksheet for Self-Employed. The
// research examples (deductions research, section 8.4) figure in cents; here
// every step is whole dollars from the whole-dollar Schedule SE, as on paper.
func TestPublication560Worksheet(t *testing.T) {
	type tc struct {
		name string
		year int
		in   Pub560Input
		want map[int]int64
		max  int64
	}
	cases := []tc{
		// 2025 SEP, net profit 120,000. Schedule SE: line 4a = 110,820; line
		// 10 = 13,741.68, so 13,742; line 11 = 3,213.78, so 3,214; line 12 =
		// 16,956; line 13 = 8,478. Step 3 = 111,522; step 5 = 111,522 x 20% =
		// 22,304.40, so 22,304; step 6 = 350,000 x 25% = 87,500; step 7 =
		// 22,304; step 8 = 70,000; the most is 22,304 (research: 22,304.45).
		{"2025 SEP", 2025, Pub560Input{NetProfit: 120000, SEDeduction: 8478}, map[int]int64{3: 111522, 5: 22304, 6: 87500, 7: 22304, 8: 70000}, 22304},
		// 2025 solo 401(k), the same person at 52, deferring 23,500 plus a
		// 7,500 catch-up: step 9 = 23,500; 10 = 46,500; 11 = 88,022; 12 =
		// 44,011; 13 = 22,304; 14 = 89,218; 15 = 23,500; 16 = 65,718; 17 =
		// 7,500; 18 = 7,500; 19 = 53,304 (research: 53,304.45).
		{"2025 solo 401(k)", 2025, Pub560Input{NetProfit: 120000, SEDeduction: 8478, Deferrals: 23500, CatchUp: 7500, DeferralRoom: 23500, CatchUpRoom: 7500},
			map[int]int64{9: 23500, 10: 46500, 11: 88022, 12: 44011, 13: 22304, 14: 89218, 15: 23500, 16: 65718, 17: 7500, 18: 7500, 19: 53304, 21: 53304}, 53304},
		// 2026, the same profit at 52: the same Schedule SE (the 184,500 base
		// is not reached); steps 6 = 90,000 and 8 = 72,000; deferrals 24,500
		// and catch-up 8,000: 22,304 + 24,500 + 8,000 = 54,804 (research:
		// 54,804.45). Step 10 = 47,500; 11 = 87,022; 12 = 43,511.
		{"2026 solo 401(k)", 2026, Pub560Input{NetProfit: 120000, SEDeduction: 8478, Deferrals: 24500, CatchUp: 8000, DeferralRoom: 24500, CatchUpRoom: 8000},
			map[int]int64{6: 90000, 8: 72000, 10: 47500, 11: 87022, 12: 43511, 13: 22304, 15: 24500, 18: 8000, 21: 54804}, 54804},
		// Publication 560 (2025) example, pp. 40-41: plan rate 8.5%, net
		// profit 200,000, deduction for self-employment tax 13,596. Step 3 =
		// 186,404. The publication rounds the self-employed rate to 0.078 and
		// gets 14,540; the worksheet allows any rounding "to at least 3
		// decimal places", and SerieX uses the exact rate 0.085 / 1.085 =
		// 17/217 (0.078341...): 186,404 x 17 / 217 = 14,603.08, so 14,603.
		// Step 6 = 350,000 x 8.5% = 29,750.
		{"Publication 560 example", 2025, Pub560Input{NetProfit: 200000, SEDeduction: 13596, PlanRate: taxdata.NewRate(85, 1000)},
			map[int]int64{3: 186404, 5: 14603, 6: 29750, 7: 14603}, 14603},
		// Limits that bind, 2026, net profit 500,000. Schedule SE: line 4a =
		// 461,750; line 10 = 184,500 x 12.4% = 22,878; line 11 = 13,390.75,
		// so 13,391; line 12 = 36,269; line 13 = 18,134.50, so 18,135. Step 3
		// = 481,865; step 5 = 96,373; step 6 = 360,000 x 25% = 90,000; step 7
		// = 90,000; step 8 = 72,000: a SEP can take 72,000.
		{"2026 SEP at the limits", 2026, Pub560Input{NetProfit: 500000, SEDeduction: 18135}, map[int]int64{3: 481865, 5: 96373, 6: 90000, 7: 90000, 8: 72000}, 72000},
		// The same at 61 with a solo 401(k): step 9 = 24,500; 10 = 47,500; 11
		// = 457,365; 12 = 228,682.50, so 228,683; 13 = 47,500; 14 = 434,365;
		// 15 = 24,500; 16 = 409,865; 17 = 11,250 (ages 60-63); 18 = 11,250;
		// 19 = 83,250.
		{"2026 solo 401(k) at 61", 2026, Pub560Input{NetProfit: 500000, SEDeduction: 18135, Deferrals: 24500, CatchUp: 11250, DeferralRoom: 24500, CatchUpRoom: 11250},
			map[int]int64{10: 47500, 11: 457365, 12: 228683, 13: 47500, 14: 434365, 15: 24500, 16: 409865, 18: 11250, 19: 83250}, 83250},
		// All the deferrals as Roth money: step 20 = 24,500; step 21 = 58,750.
		{"Roth deferrals", 2026, Pub560Input{NetProfit: 500000, SEDeduction: 18135, Deferrals: 24500, CatchUp: 11250, Roth: 24500, DeferralRoom: 24500, CatchUpRoom: 11250},
			map[int]int64{19: 83250, 20: 24500, 21: 58750}, 58750},
		// Low profit, 2026, net profit 30,000 at 40. Schedule SE: line 4a =
		// 27,705; line 10 = 3,435.42, so 3,435; line 11 = 803.445, so 803;
		// line 12 = 4,238; line 13 = 2,119. Step 3 = 27,881; step 5 = 5,576;
		// step 9 = 24,500; step 11 = 3,381; step 12 = 1,690.50, so 1,691;
		// step 13 = 1,691 (the deferrals use up most of the compensation); 14
		// = 26,190; 15 = 24,500; 19 = 26,191.
		{"low profit solo 401(k)", 2026, Pub560Input{NetProfit: 30000, SEDeduction: 2119, Deferrals: 24500, DeferralRoom: 24500},
			map[int]int64{3: 27881, 5: 5576, 9: 24500, 11: 3381, 12: 1691, 13: 1691, 14: 26190, 15: 24500, 19: 26191}, 26191},
		// Deferrals over the room left after another job's 401(k): step 9 is
		// capped at the room.
		{"deferral room", 2026, Pub560Input{NetProfit: 120000, SEDeduction: 8478, Deferrals: 24500, DeferralRoom: 4500},
			map[int]int64{9: 4500, 15: 4500, 21: 22304 + 4500}, 26804},
		// No profit, nothing.
		{"no net earnings", 2026, Pub560Input{NetProfit: 0, SEDeduction: 0, Deferrals: 5000, DeferralRoom: 24500}, map[int]int64{3: 0, 13: 0, 15: 0}, 0},
	}
	for _, c := range cases {
		res, err := Publication560(c.year, c.in)
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		for step, v := range c.want {
			if res.Step[step] != v {
				t.Errorf("%s: step %d = %d, want %d", c.name, step, res.Step[step], v)
			}
		}
		if res.Max != c.max {
			t.Errorf("%s: most deductible %d, want %d", c.name, res.Max, c.max)
		}
	}
	if _, err := Publication560(2024, Pub560Input{}); err == nil {
		t.Error("2024 should be refused")
	}
}

// Schedule 1 line 16 through the return: the limits, what is deducted, the
// room for strategy S05 and the W-2 deferrals at another job.
func TestSelfEmployedRetirementDeduction(t *testing.T) {
	selfEmploymentOnly(t)
	in := func(birth string, contribs ...SERetirementContribution) Input {
		return Input{Year: 2026, FilingStatus: "single", Taxpayer: person(birth),
			SelfEmployment: SelfEmploymentItems{Businesses: []Business{seShop(Taxpayer, "Studio", 120000, BusinessExpenses{})}, Retirement: contribs}}
	}
	// Net profit 120,000 in 2026: Schedule SE line 13 = 8,478 (as above).
	// A SEP of 30,000 is over the most, 22,304: only 22,304 is deducted.
	res := mustCompute(t, in("1980-05-05", SERetirementContribution{Owner: Taxpayer, Plan: "sep", Amount: Dollars(30000)}))
	expect(t, res, "f1040s1", map[string]int64{"16": 22304, "ws.serp.you.21": 22304, "ws.serp.you.contributed": 30000, "ws.serp.you.deducted": 22304})
	if !seNote(res, NoteLimit, "$30,000", "$22,304", "$7,696") {
		t.Errorf("missing the excess contribution note: %v", res.Notes)
	}
	// Room for S05, age 46: SEP 22,304; solo 401(k) 22,304 + 24,500 =
	// 46,804 (no catch-up before 50); SIMPLE: compensation is Schedule SE
	// line 4a, 110,820; deferrals 18,100 (the 2026 limit of a business with
	// 25 or fewer employees, Notice 2025-67) plus the 3% match 3,324.60, so
	// 3,325: 21,425.
	lim := SERetirementLimits(res)
	want := SERetirementLimit{Owner: Taxpayer, NetEarnings: 111522, SEPMax: 22304, Solo401kMax: 46804, SimpleMax: 21425, DeferralRoom: 24500, Contributed: 30000, Deducted: 22304}
	if len(lim) != 1 || lim[0] != want {
		t.Errorf("limits = %+v, want %+v", lim, want)
	}

	// A solo 401(k) amount without its parts is split: deferrals first
	// (24,500), then the age 50+ catch-up (8,000), then employer money
	// (7,500): the worksheet gives 22,304 + 24,500 + 8,000 = 54,804, so all
	// 40,000 is deducted.
	res = mustCompute(t, in("1970-05-05", SERetirementContribution{Owner: Taxpayer, Plan: "solo401k", Amount: Dollars(40000)}))
	expect(t, res, "f1040s1", map[string]int64{"16": 40000, "ws.serp.you.9": 24500, "ws.serp.you.17": 8000, "ws.serp.you.21": 54804})
	if !seNote(res, NoteAssumption, "elective deferrals first") {
		t.Error("missing the split note")
	}

	// With its parts, and a Roth part: deferral 20,000 (5,000 of it Roth)
	// and employer 25,000 (over step 13, 22,304): the most is 22,304 +
	// 20,000 - 5,000 = 37,304; put in before tax 40,000; deducted 37,304.
	res = mustCompute(t, in("1980-05-05", SERetirementContribution{Owner: Taxpayer, Plan: "solo401k", Deferral: Dollars(20000), Roth: Dollars(5000), Employer: Dollars(25000)}))
	expect(t, res, "f1040s1", map[string]int64{"16": 37304, "ws.serp.you.20": 5000, "ws.serp.you.21": 37304})

	// A 401(k) at another job (W-2 box 12 code D 20,000) leaves 4,500 of
	// deferral room. Schedule SE with 80,000 of W-2 social security wages:
	// line 9 = 104,500, under line 6, so line 10 = 104,500 x 12.4% = 12,958;
	// line 11 = 3,214; line 12 = 16,172; line 13 = 8,086. Step 3 = 111,914;
	// SEP 22,382.80, so 22,383; solo 401(k) 22,383 + 4,500 = 26,883.
	x := in("1980-05-05")
	x.W2s = []W2{{Owner: Taxpayer, Employer: "Day job", Wages: Dollars(60000), SSWages: Dollars(80000), Box12: []Box12{{Code: "D", Amount: Dollars(20000)}}}}
	res = mustCompute(t, x)
	if l := SERetirementLimits(res); len(l) != 1 || l[0].DeferralRoom != 4500 || l[0].Solo401kMax != 26883 || l[0].SEPMax != 22383 {
		t.Errorf("limits with W-2 deferrals = %+v", l)
	}

	// SIMPLE IRA, 2026, profit 50,000 at 40: compensation = line 4a =
	// 46,175; deferral 17,000; match 3% = 1,385.25, so 1,385; employer
	// 2,000 is over the match: deducted 17,000 + 1,385 = 18,385.
	res = mustCompute(t, Input{Year: 2026, FilingStatus: "single", Taxpayer: person("1986-01-01"),
		SelfEmployment: SelfEmploymentItems{Businesses: []Business{seShop(Taxpayer, "Shop", 50000, BusinessExpenses{})},
			Retirement: []SERetirementContribution{{Owner: Taxpayer, Plan: "simple", Deferral: Dollars(17000), Employer: Dollars(2000)}}}})
	expect(t, res, "f1040s1", map[string]int64{"16": 18385, "ws.serp.you.simple_deducted": 18385})
	if !seNote(res, NoteLimit, "$615 of the SIMPLE IRA") {
		t.Errorf("missing the SIMPLE excess note: %v", res.Notes)
	}

	// No profit: nothing deducted, with a note.
	res = mustCompute(t, Input{Year: 2026, FilingStatus: "single", Taxpayer: person("1980-01-01"),
		SelfEmployment: SelfEmploymentItems{Businesses: []Business{seShop(Taxpayer, "Shop", 1000, BusinessExpenses{Supplies: Dollars(3000)})},
			Retirement: []SERetirementContribution{{Owner: Taxpayer, Plan: "sep", Amount: Dollars(2000)}}}})
	expect(t, res, "f1040s1", map[string]int64{"16": 0})
	if !seNote(res, NoteLimit, "no net profit from self-employment") {
		t.Error("missing the no-profit note")
	}
}

// SIMPLE IRA limits through the return. A self-employed person's own plan
// has the higher limits of a business with 25 or fewer employees (IRC
// 408(p)(2)(E)(i)(I) and 414(v)(2)(B)(iii); Notice 2024-80 and Notice
// 2025-67, p. 2); the general limits apply only when the input says the
// business had more employees and did not elect the higher ones.
func TestSimpleIRALimits(t *testing.T) {
	selfEmploymentOnly(t)
	simple := func(year int, birth string, profit int64, c SERetirementContribution) *Result {
		t.Helper()
		c.Owner, c.Plan = Taxpayer, "simple"
		return mustCompute(t, Input{Year: year, FilingStatus: "single", Taxpayer: person(birth),
			SelfEmployment: SelfEmploymentItems{Businesses: []Business{seShop(Taxpayer, "Shop", profit, BusinessExpenses{})},
				Retirement: []SERetirementContribution{c}}})
	}
	simpleMax := func(res *Result) int64 {
		t.Helper()
		l := SERetirementLimits(res)
		if len(l) != 1 {
			t.Fatalf("limits = %+v", l)
		}
		return l[0].SimpleMax
	}

	// 2025, age 45, profit 80,000: Schedule SE line 4a = 73,880. A 17,600
	// deferral plus the 3% match, 2,216.40, so 2,216: all 19,816 deducted.
	res := simple(2025, "1980-03-03", 80000, SERetirementContribution{Deferral: Dollars(17600), Employer: Dollars(2216)})
	expect(t, res, "f1040s1", map[string]int64{"16": 19816, "ws.serp.you.simple_deducted": 19816, "ws.serp.you.simple_max": 19816})
	if seNote(res, NoteLimit, "SIMPLE IRA contributions") {
		t.Errorf("2025: no SIMPLE excess expected: %v", res.Notes)
	}
	if f := res.Form("f1040s1").Explain["ws.serp.you.simple_max"].Formula; !strings.Contains(f, "$17,600, the limit for a business with 25 or fewer employees") {
		t.Errorf("2025: simple_max formula %q", f)
	}
	// The same business with more than 25 employees that did not elect the
	// higher limits: the general $16,500, so 1,100 of the deferral is over.
	res = simple(2025, "1980-03-03", 80000, SERetirementContribution{Deferral: Dollars(17600), Employer: Dollars(2216), SimpleGeneralLimits: true})
	expect(t, res, "f1040s1", map[string]int64{"16": 18716, "ws.serp.you.simple_max": 18716})
	if !seNote(res, NoteLimit, "$1,100 of the SIMPLE IRA contributions") {
		t.Errorf("general limits: missing the excess note: %v", res.Notes)
	}
	// 2025, profit 50,153 (line 4a = 46,316): 17,600 + 1,389.48, so 1,389 =
	// 18,989. An amount of 25,000 without its parts is split deferral first:
	// 17,600, then 7,400 of employer money, of which the 1,389 match counts.
	res = simple(2025, "1980-03-03", 50153, SERetirementContribution{Amount: Dollars(25000)})
	expect(t, res, "f1040s1", map[string]int64{"16": 18989, "ws.serp.you.simple_max": 18989})
	if !seNote(res, NoteLimit, "$6,011 of the SIMPLE IRA contributions") {
		t.Errorf("2025 split: missing the excess note: %v", res.Notes)
	}
	// 2026, age 56, profit 100,000 (line 4a = 92,350): 18,100 plus the
	// 3,850 catch-up of these plans (it stays 3,850 while the general one is
	// 4,000) plus 2,770.50, so 2,771: 24,721.
	res = simple(2026, "1970-06-06", 100000, SERetirementContribution{Amount: Dollars(24721)})
	expect(t, res, "f1040s1", map[string]int64{"16": 24721, "ws.serp.you.simple_deducted": 24721})
	if got := simpleMax(res); got != 24721 {
		t.Errorf("2026 at 56: SimpleMax %d, want 24721", got)
	}
	// The general limits at 56 in 2026: 17,000 + 4,000 + 2,771 = 23,771.
	res = simple(2026, "1970-06-06", 100000, SERetirementContribution{Amount: Dollars(24721), SimpleGeneralLimits: true})
	expect(t, res, "f1040s1", map[string]int64{"16": 23771})
	if got := simpleMax(res); got != 23771 || !seNote(res, NoteLimit, "$950 of the SIMPLE IRA contributions") {
		t.Errorf("2026 general limits: SimpleMax %d, notes %v", got, res.Notes)
	}
	// Age 61 in 2026: the catch-up of ages 60 to 63 is 5,250 for every SIMPLE
	// plan: 18,100 + 5,250 + 2,771 = 26,121.
	if got := simpleMax(simple(2026, "1965-02-02", 100000, SERetirementContribution{Amount: Dollars(1000)})); got != 26121 {
		t.Errorf("2026 at 61: SimpleMax %d, want 26121", got)
	}
	// 2027 planning, age 55: the 19,100 and 3,850 estimates: 25,721.
	if got := simpleMax(simple(2027, "1972-01-01", 100000, SERetirementContribution{Amount: Dollars(1000)})); got != 25721 {
		t.Errorf("2027 at 55: SimpleMax %d, want 25721", got)
	}
}

// Solo 401(k) elective deferrals count only up to the yearly limit, which
// deferrals at other jobs share (IRC 402(g)); deferrals over the regular
// limit are catch-up at 50 or older (IRC 414(v)); what is left is an excess
// deferral, which is not deductible however much employer room is unused.
func TestSoloExcessDeferrals(t *testing.T) {
	selfEmploymentOnly(t)
	solo := func(birth string, w2s []W2, c SERetirementContribution) *Result {
		t.Helper()
		c.Owner, c.Plan = Taxpayer, "solo401k"
		return mustCompute(t, Input{Year: 2026, FilingStatus: "single", Taxpayer: person(birth), W2s: w2s,
			SelfEmployment: SelfEmploymentItems{Businesses: []Business{seShop(Taxpayer, "Consulting", 150000, BusinessExpenses{})},
				Retirement: []SERetirementContribution{c}}})
	}

	// 2026, age 46: a day job's 401(k) took 20,000 (W-2 box 12 code D), so
	// 4,500 of the 24,500 limit is left; the solo 401(k) deferral is 10,000.
	// Schedule SE: line 4a = 138,525; line 9 = 184,500 - 80,000 = 104,500;
	// line 10 = 12,958; line 11 = 4,017.225, so 4,017; line 12 = 16,975;
	// line 13 = 8,487.50, so 8,488. Worksheet: step 3 = 141,512; step 5 =
	// 28,302.40, so 28,302; step 9 = 4,500; step 13 = 28,302; step 15 =
	// 4,500; step 19 = step 21 = 32,802. Only 4,500 of the deferral counts:
	// the other 5,500 is an excess deferral. Adjusted gross income = 80,000
	// + 150,000 - 8,488 - 4,500 = 217,012; taxable income before the
	// qualified business income deduction 200,912 (under 201,750);
	// qualified business income 150,000 - 8,488 - 4,500 = 137,012, line 5 =
	// 27,402.40, so 27,402, under line 14 (40,182): taxable income 173,510.
	day := []W2{{Owner: Taxpayer, Employer: "Day job", Wages: Dollars(80000), SSWages: Dollars(80000), Box12: []Box12{{Code: "D", Amount: Dollars(20000)}}}}
	res := solo("1980-05-05", day, SERetirementContribution{Deferral: Dollars(10000)})
	seLines(t, "Schedule SE", seForm(res, "f1040sse", "taxpayer", 0), map[string]int64{"9": 104500, "10": 12958, "11": 4017, "13": 8488})
	expect(t, res, "f1040s1", map[string]int64{"16": 4500, "ws.serp.you.3": 141512, "ws.serp.you.9": 4500, "ws.serp.you.13": 28302, "ws.serp.you.21": 32802,
		"ws.serp.you.contributed": 10000, "ws.serp.you.sepk_pretax": 4500, "ws.serp.you.sepk_deducted": 4500, "ws.serp.you.deducted": 4500})
	expect(t, res, "f8995", map[string]int64{"1i.c": 137012, "11": 200912, "17": 27402})
	expect(t, res, "f1040", map[string]int64{"11a": 217012, "13b": 27402, "15": 173510})
	if !seNote(res, NoteLimit, "$10,000 of elective deferrals", "room for $4,500", "the $24,500 limit, less $20,000 deferred at other jobs", "The other $5,500 is an excess deferral", "April 15, 2027") {
		t.Errorf("missing the excess deferral note: %v", res.Notes)
	}
	if seNote(res, NoteLimit, "into a SEP or solo 401(k) before tax") {
		t.Errorf("no contribution is over step 21: %v", res.Notes)
	}
	s1 := res.Form("f1040s1")
	seCheckInputs(t, "excess", res, s1, "ws.serp.you.sepk_pretax", true, false)
	seCheckInputs(t, "excess", res, s1, "ws.serp.you.deducted", true, true)

	// A catch-up entered for someone under 50 is an excess deferral too.
	// No W-2: line 9 = 184,500; line 10 = 17,177.10, so 17,177; line 12 =
	// 21,194; line 13 = 10,597; step 3 = 139,403; step 5 = 27,880.60, so
	// 27,881; step 9 = 24,500; step 13 = 27,881; step 21 = 52,381. Deducted
	// 24,500; the 3,000 of catch-up is over the limit. Step 14 = 139,403 -
	// 27,881 = 111,522; step 16 = 111,522 - 24,500 = 87,022 (step 17 is 0).
	res = solo("1980-05-05", nil, SERetirementContribution{Deferral: Dollars(24500), CatchUp: Dollars(3000)})
	expect(t, res, "f1040s1", map[string]int64{"16": 24500, "ws.serp.you.21": 52381, "ws.serp.you.16": 87022, "ws.serp.you.17": 0, "ws.serp.you.18": 0})
	if !seNote(res, NoteLimit, "$27,500 of elective deferrals", "room for $24,500", "The other $3,000 is an excess deferral") {
		t.Errorf("under 50: missing the excess deferral note: %v", res.Notes)
	}

	// At 55, a deferral over the regular limit is catch-up: 30,000 = 24,500
	// + 5,500 of the 8,000 catch-up room. Step 16 = 111,522 - 24,500 =
	// 87,022; step 17 = step 18 = 5,500; step 19 = step 21 = 27,881 + 24,500
	// + 5,500 = 57,881: all 30,000 is deducted.
	res = solo("1971-01-01", nil, SERetirementContribution{Deferral: Dollars(30000)})
	expect(t, res, "f1040s1", map[string]int64{"16": 30000, "ws.serp.you.9": 24500, "ws.serp.you.17": 5500, "ws.serp.you.18": 5500, "ws.serp.you.21": 57881})
	if seNote(res, NoteLimit, "excess deferral") {
		t.Errorf("at 55: no excess deferral expected: %v", res.Notes)
	}
}

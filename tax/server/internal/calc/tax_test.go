package calc

import (
	"math/big"
	"testing"

	"seriextax/internal/taxdata"
)

// Rows copied from the printed Tax Tables: 2025 Instructions for Form 1040,
// pp. 68-79, and the draft 2026 Publication 1040, printed pp. 2-13. Columns:
// year, at least, less than, single, married filing jointly, married filing
// separately, head of household. (During development every row of both
// tables, 2,062 and 2,060, was compared the same way with no difference.)
var printedTaxTable = [][7]int64{
	{2025, 0, 5, 0, 0, 0, 0},
	{2025, 5, 15, 1, 1, 1, 1},
	{2025, 15, 25, 2, 2, 2, 2},
	{2025, 25, 50, 4, 4, 4, 4},
	{2025, 2450, 2475, 246, 246, 246, 246},
	{2025, 6750, 6800, 678, 678, 678, 678},
	{2025, 11900, 11950, 1193, 1193, 1193, 1193},
	{2025, 12400, 12450, 1253, 1243, 1253, 1243},
	{2025, 17000, 17050, 1805, 1703, 1805, 1703},
	{2025, 17700, 17750, 1889, 1773, 1889, 1787},
	{2025, 23850, 23900, 2627, 2388, 2627, 2525},
	{2025, 24800, 24850, 2741, 2502, 2741, 2639},
	{2025, 31000, 31050, 3485, 3246, 3485, 3383},
	{2025, 45550, 45600, 5231, 4992, 5231, 5129},
	{2025, 48450, 48500, 5579, 5340, 5579, 5477},
	{2025, 50400, 50450, 6008, 5574, 6008, 5711},
	{2025, 64850, 64900, 9187, 7308, 9187, 7448},
	{2025, 64950, 65000, 9209, 7320, 9209, 7470},
	{2025, 67450, 67500, 9759, 7620, 9759, 8020},
	{2025, 79500, 79550, 12410, 9066, 12410, 10671},
	{2025, 94050, 94100, 15611, 10812, 15611, 13872},
	{2025, 96950, 97000, 16249, 11163, 16249, 14510},
	{2025, 99950, 100000, 16909, 11823, 16909, 15170},
	{2026, 0, 5, 0, 0, 0, 0},
	{2026, 5, 15, 1, 1, 1, 1},
	{2026, 15, 25, 2, 2, 2, 2},
	{2026, 25, 50, 4, 4, 4, 4},
	{2026, 2450, 2475, 246, 246, 246, 246},
	{2026, 11900, 11950, 1193, 1193, 1193, 1193},
	{2026, 12400, 12450, 1243, 1243, 1243, 1243},
	{2026, 17700, 17750, 1879, 1773, 1879, 1773},
	{2026, 21300, 21350, 2311, 2133, 2311, 2205},
	{2026, 24800, 24850, 2731, 2483, 2731, 2625},
	{2026, 26150, 26200, 2893, 2645, 2893, 2787},
	{2026, 40700, 40750, 4639, 4391, 4639, 4533},
	{2026, 48450, 48500, 5569, 5321, 5569, 5463},
	{2026, 50400, 50450, 5806, 5555, 5806, 5697},
	{2026, 55250, 55300, 6873, 6137, 6873, 6279},
	{2026, 67450, 67500, 9557, 7601, 9557, 7746},
	{2026, 69800, 69850, 10074, 7883, 10074, 8263},
	{2026, 89200, 89250, 14342, 10211, 14342, 12531},
	{2026, 94100, 94150, 15420, 10799, 15420, 13609},
	{2026, 99000, 99050, 16498, 11387, 16498, 14687},
	{2026, 99950, 100000, 16707, 11501, 16707, 14896},
}

func TestPrintedTaxTableRows(t *testing.T) {
	for _, row := range printedTaxTable {
		y, _ := taxdata.For(int(row[0]))
		for i, st := range []string{"single", "mfj", "mfs", "hoh"} {
			want := row[3+i]
			for _, ti := range []int64{row[1], row[2] - 1} {
				if got := RegularTax(y, st, ti); got != want {
					t.Errorf("%d %s taxable income %d: tax %d, printed table %d", row[0], st, ti, got, want)
				}
			}
		}
		// A qualifying surviving spouse reads the married filing jointly column.
		if got := RegularTax(y, "qss", row[1]); got != row[4] {
			t.Errorf("%d qss at %d: %d, want the mfj column %d", row[0], row[1], got, row[4])
		}
	}
	// The worked examples printed with the tables: married filing jointly with
	// taxable income of $25,300 owes $2,562 for 2025 (2025 Instructions for
	// Form 1040, p. 68) and $2,543 for 2026 (draft 2026 Publication 1040).
	y25, _ := taxdata.For(2025)
	y26, _ := taxdata.For(2026)
	if got := RegularTax(y25, "mfj", 25300); got != 2562 {
		t.Errorf("2025 example: %d", got)
	}
	if got := RegularTax(y26, "mfj", 25300); got != 2543 {
		t.Errorf("2026 example: %d", got)
	}
}

// The Tax Computation Worksheets as printed (2025 Instructions for Form 1040,
// p. 80; draft 2026 Publication 1040, printed pp. 14-15): each row is "up to
// this taxable income, multiply by the rate and subtract this amount". They
// are copied here independently of the data files.
type tcwRow struct {
	upTo     int64 // 0 for the last row
	rate     int64 // percent
	subtract string
}

var printedTCW = map[int]map[string][]tcwRow{
	2025: {
		"single": {{103350, 22, "5086"}, {197300, 24, "7153"}, {250525, 32, "22937"}, {626350, 35, "30452.75"}, {0, 37, "42979.75"}},
		"mfj":    {{206700, 22, "10172"}, {394600, 24, "14306"}, {501050, 32, "45874"}, {751600, 35, "60905.50"}, {0, 37, "75937.50"}},
		"mfs":    {{103350, 22, "5086"}, {197300, 24, "7153"}, {250525, 32, "22937"}, {375800, 35, "30452.75"}, {0, 37, "37968.75"}},
		"hoh":    {{103350, 22, "6825"}, {197300, 24, "8892"}, {250500, 32, "24676"}, {626350, 35, "32191"}, {0, 37, "44718"}},
	},
	2026: {
		"single": {{105700, 22, "5288"}, {201775, 24, "7402"}, {256225, 32, "23544"}, {640600, 35, "31230.75"}, {0, 37, "44042.75"}},
		"mfj":    {{100800, 12, "496"}, {211400, 22, "10576"}, {403550, 24, "14804"}, {512450, 32, "47088"}, {768700, 35, "62461.50"}, {0, 37, "77835.50"}},
		"mfs":    {{105700, 22, "5288"}, {201775, 24, "7402"}, {256225, 32, "23544"}, {384350, 35, "31230.75"}, {0, 37, "38917.75"}},
		"hoh":    {{105700, 22, "7099"}, {201750, 24, "9213"}, {256200, 32, "25353"}, {640600, 35, "33039"}, {0, 37, "45851"}},
	},
}

func TestTaxComputationWorksheetIndependent(t *testing.T) {
	for year, byStatus := range printedTCW {
		y, _ := taxdata.For(year)
		for st, rows := range byStatus {
			incomes := []int64{100000, 100001}
			for _, r := range rows {
				if r.upTo > 0 {
					incomes = append(incomes, r.upTo-1, r.upTo, r.upTo+1)
				}
			}
			for ti := int64(100000); ti < 1500000; ti += 7919 {
				incomes = append(incomes, ti)
			}
			for _, ti := range incomes {
				var row tcwRow
				for _, r := range rows {
					row = r
					if r.upTo == 0 || ti <= r.upTo {
						break
					}
				}
				sub, _ := new(big.Rat).SetString(row.subtract)
				exact := new(big.Rat).Sub(new(big.Rat).SetFrac64(ti*row.rate, 100), sub)
				want := roundRat(exact)
				if got := RegularTax(y, st, ti); got != want {
					t.Errorf("%d %s %d: %d, worksheet %d", year, st, ti, got, want)
				}
			}
		}
	}
}

// The rate schedules as published (Rev. Proc. 2024-40 sec. 2.01 for 2025,
// Rev. Proc. 2025-32 sec. 4.01 for 2026; for 2027 the SerieX estimates in the
// rates research), copied here independently. Below $100,000 the Tax Table
// taxes the middle of the $25 or $50 row; the test checks a sweep of incomes
// with exact fractions.
var publishedSchedules = map[int]map[string][][2]int64{ // rows of {over, percent}
	2025: {
		"single": {{0, 10}, {11925, 12}, {48475, 22}, {103350, 24}, {197300, 32}, {250525, 35}, {626350, 37}},
		"mfj":    {{0, 10}, {23850, 12}, {96950, 22}, {206700, 24}, {394600, 32}, {501050, 35}, {751600, 37}},
		"mfs":    {{0, 10}, {11925, 12}, {48475, 22}, {103350, 24}, {197300, 32}, {250525, 35}, {375800, 37}},
		"hoh":    {{0, 10}, {17000, 12}, {64850, 22}, {103350, 24}, {197300, 32}, {250500, 35}, {626350, 37}},
	},
	2026: {
		"single": {{0, 10}, {12400, 12}, {50400, 22}, {105700, 24}, {201775, 32}, {256225, 35}, {640600, 37}},
		"mfj":    {{0, 10}, {24800, 12}, {100800, 22}, {211400, 24}, {403550, 32}, {512450, 35}, {768700, 37}},
		"mfs":    {{0, 10}, {12400, 12}, {50400, 22}, {105700, 24}, {201775, 32}, {256225, 35}, {384350, 37}},
		"hoh":    {{0, 10}, {17700, 12}, {67450, 22}, {105700, 24}, {201750, 32}, {256200, 35}, {640600, 37}},
	},
	2027: {
		"single": {{0, 10}, {12800, 12}, {52025, 22}, {109125, 24}, {208325, 32}, {264550, 35}, {661375, 37}},
		"mfj":    {{0, 10}, {25600, 12}, {104050, 22}, {218250, 24}, {416650, 32}, {529100, 35}, {793650, 37}},
		"mfs":    {{0, 10}, {12800, 12}, {52025, 22}, {109125, 24}, {208325, 32}, {264550, 35}, {396825, 37}},
		"hoh":    {{0, 10}, {18250, 12}, {69650, 22}, {109100, 24}, {208300, 32}, {264550, 35}, {661350, 37}},
	},
}

// scheduleTax is the exact rate-schedule tax on x (a fraction of dollars).
func scheduleTax(rows [][2]int64, x *big.Rat) *big.Rat {
	tax := new(big.Rat)
	for i, r := range rows {
		lo := new(big.Rat).SetInt64(r[0])
		if x.Cmp(lo) <= 0 {
			break
		}
		hi := x
		if i+1 < len(rows) {
			if next := new(big.Rat).SetInt64(rows[i+1][0]); next.Cmp(x) < 0 {
				hi = next
			}
		}
		band := new(big.Rat).Sub(hi, lo)
		tax.Add(tax, band.Mul(band, big.NewRat(r[1], 100)))
	}
	return tax
}

func roundRat(x *big.Rat) int64 {
	// half up, for non-negative amounts
	n := new(big.Int).Add(new(big.Int).Mul(x.Num(), big.NewInt(2)), x.Denom())
	n.Quo(n, new(big.Int).Mul(x.Denom(), big.NewInt(2)))
	return n.Int64()
}

func TestOrdinaryTaxFromPublishedSchedules(t *testing.T) {
	for year, byStatus := range publishedSchedules {
		y, _ := taxdata.For(year)
		for st, rows := range byStatus {
			for ti := int64(1); ti < 1200000; ti += 211 {
				var x *big.Rat
				if ti < 100000 {
					lo, hi := int64(0), int64(0)
					switch {
					case ti < 5:
						lo, hi = 0, 5
					case ti < 15:
						lo, hi = 5, 15
					case ti < 25:
						lo, hi = 15, 25
					case ti < 3000:
						lo = ti - ti%25
						hi = lo + 25
					default:
						lo = ti - ti%50
						hi = lo + 50
					}
					x = big.NewRat(lo+hi, 2)
				} else {
					x = new(big.Rat).SetInt64(ti)
				}
				want := roundRat(scheduleTax(rows, x))
				if got := RegularTax(y, st, ti); got != want {
					t.Fatalf("%d %s %d: %d, published schedule %d", year, st, ti, got, want)
				}
			}
		}
		// qss uses the mfj schedule.
		for ti := int64(1000); ti < 900000; ti += 9973 {
			if RegularTax(y, "qss", ti) != RegularTax(y, "mfj", ti) {
				t.Fatalf("%d qss differs from mfj at %d", year, ti)
			}
		}
	}
}

// newTestRet builds a return with only the year data, for worksheet tests.
func newTestRet(t *testing.T, year int, status string) *ret {
	t.Helper()
	td, err := taxdata.For(year)
	if err != nil {
		t.Fatal(err)
	}
	r := &ret{in: &Input{Year: year, FilingStatus: status}, td: td, year: year, st: status}
	r.start()
	return r
}

// The Qualified Dividends and Capital Gain Tax Worksheet with the worked
// examples of the rates research (section 5.4), each recomputed by hand here.
func TestQDCGWorksheet(t *testing.T) {
	cases := []struct {
		name               string
		year               int
		status             string
		ti, qd, gain, want int64
		lines              map[string]int64
	}{
		// Example A, 2025 single: lines 1-5 60,000; 5,000; 10,000; 15,000; 45,000.
		// Line 9 = 48,350 - 45,000 = 3,350 at 0%; line 17 = 11,650 at 15%;
		// line 18 = 1,747.50, entered as 1,748. Line 22 = Tax Table on 45,000
		// (row 45,000-45,050, middle 45,025: 1,192.50 + 12% x 33,100 = 5,164.50)
		// = 5,165. Line 23 = 6,913. Line 24 = Tax Table on 60,000 (middle
		// 60,025: 5,578.50 + 22% x 11,550 = 8,119.50) = 8,120. Line 25 = 6,913.
		{"A", 2025, "single", 60000, 5000, 10000, 6913, map[string]int64{"9": 3350, "17": 11650, "18": 1748, "22": 5165, "24": 8120}},
		// Example B, 2026 mfj: line 3 = 150,000 (smaller of lines 15 and 16);
		// line 17 = 613,700 - 510,000 = 103,700 at 15% (15,555); line 20 =
		// 190,000 - 103,700 = 86,300 at 20% (17,260); line 22 = 0.32 x 510,000 -
		// 47,088 = 116,112; line 23 = 148,927; line 24 = 0.35 x 700,000 -
		// 62,461.50 = 182,538.50, entered as 182,539. Line 25 = 148,927.
		{"B", 2026, "mfj", 700000, 40000, 150000, 148927, map[string]int64{"9": 0, "17": 103700, "20": 86300, "22": 116112, "24": 182539}},
		// Example C, 2026 hoh without Schedule D: 5,000 of qualified income all
		// at 0% (line 9). Line 22 = Tax Table on 45,000 (middle 45,025: 1,770 +
		// 12% x 27,325 = 5,049) = 5,049; line 24 = Tax Table on 50,000 (middle
		// 50,025: 1,770 + 12% x 32,325 = 5,649) = 5,649. Line 25 = 5,049.
		{"C", 2026, "hoh", 50000, 3000, 2000, 5049, map[string]int64{"9": 5000, "17": 0, "22": 5049, "24": 5649}},
	}
	for _, c := range cases {
		r := newTestRet(t, c.year, c.status)
		r.ti, r.qualifiedDivs, r.netCapitalGain = c.ti, c.qd, c.gain
		if got := r.qdcgWorksheet(); got != c.want {
			t.Errorf("example %s: line 25 = %d, want %d", c.name, got, c.want)
		}
		for k, v := range c.lines {
			if got := r.f1040.Lines["ws.qdcg."+k]; got != v {
				t.Errorf("example %s: line %s = %d, want %d", c.name, k, got, v)
			}
		}
	}
}

// The Schedule D Tax Worksheet with the rates research examples D-G
// (section 5.7), recomputed by hand.
func TestScheduleDTaxWorksheet(t *testing.T) {
	cases := []struct {
		name                       string
		year                       int
		status                     string
		ti, qd, l15, l16, l18, l19 int64
		want                       int64
		lines                      map[string]int64
	}{
		// D, 2025 single, the 25% rate applies: line 13 = 50,000 - 20,000 =
		// 30,000; line 21 = max(300,000 - 50,000, min(270,000, 197,300)) =
		// 250,000; line 30 = 30,000 at 15% (4,500); line 39 = 20,000 at 25%
		// (5,000); line 44 = 0.32 x 250,000 - 22,937 = 57,063; line 45 =
		// 66,563; line 46 = 0.35 x 300,000 - 30,452.75 = 74,547.25 (74,547).
		{"D", 2025, "single", 300000, 0, 50000, 50000, 0, 20000, 66563, map[string]int64{"13": 30000, "21": 250000, "30": 30000, "39": 20000, "44": 57063, "46": 74547}},
		// E, 2026 mfj, the 28% gain sits in the 24% bracket: line 13 = 45,000;
		// line 21 = max(245,000, 255,000) = 255,000; line 30 = 45,000 (6,750);
		// line 41 = 255,000 + 45,000 = 300,000, so line 42 = 0; line 44 =
		// 0.24 x 255,000 - 14,804 = 46,396; line 45 = 53,146; line 46 = 0.24 x
		// 300,000 - 14,804 = 57,196.
		{"E", 2026, "mfj", 300000, 0, 60000, 55000, 10000, 0, 53146, map[string]int64{"13": 45000, "21": 255000, "31": 6750, "42": 0, "44": 46396, "46": 57196}},
		// F, 2026 single, all gain is section 1250 gain taxed below 25%: line
		// 13 = 0; line 21 = 90,000; line 39 = 0; line 44 = line 46 = Tax Table
		// on 90,000 (middle 90,025: 5,800 + 22% x 39,625 = 14,517.50) = 14,518.
		{"F", 2026, "single", 90000, 0, 40000, 40000, 0, 40000, 14518, map[string]int64{"13": 0, "21": 90000, "39": 0, "44": 14518}},
		// G, 2026 single, the 28% rate applies: line 13 = 60,000; line 21 =
		// 310,000; line 31 = 9,000; line 42 = 400,000 - 370,000 = 30,000 at 28%
		// (8,400); line 44 = 0.35 x 310,000 - 31,230.75 = 77,269.25 (77,269);
		// line 45 = 94,669; line 46 = 108,769.25 (108,769).
		{"G", 2026, "single", 400000, 10000, 80000, 80000, 30000, 0, 94669, map[string]int64{"13": 60000, "21": 310000, "42": 30000, "43": 8400, "44": 77269, "46": 108769}},
	}
	for _, c := range cases {
		r := newTestRet(t, c.year, c.status)
		r.schedDRequired = true
		r.ti, r.qualifiedDivs = c.ti, c.qd
		r.sdLine15, r.sdLine16, r.sdLine18, r.sdLine19 = c.l15, c.l16, c.l18, c.l19
		if got := r.scheduleDTaxWorksheet(); got != c.want {
			t.Errorf("example %s: line 47 = %d, want %d", c.name, got, c.want)
		}
		for k, v := range c.lines {
			if got := r.sd.Lines["ws.sdtw."+k]; got != v {
				t.Errorf("example %s: line %s = %d, want %d", c.name, k, got, v)
			}
		}
	}
	// With no 25% or 28% gain and no Form 4952 the Schedule D Tax Worksheet
	// gives the same tax as the Qualified Dividends worksheet (examples A, B).
	for _, c := range []struct {
		year             int
		st               string
		ti, qd, gain, at int64
	}{{2025, "single", 60000, 5000, 10000, 6913}, {2026, "mfj", 700000, 40000, 150000, 148927}} {
		r := newTestRet(t, c.year, c.st)
		r.schedDRequired = true
		r.ti, r.qualifiedDivs = c.ti, c.qd
		r.sdLine15, r.sdLine16 = c.gain, c.gain+10000
		if got := r.scheduleDTaxWorksheet(); got != c.at {
			t.Errorf("%d %s: Schedule D Tax Worksheet %d, want %d", c.year, c.st, got, c.at)
		}
	}
}

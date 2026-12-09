package withholding

import (
	"bufio"
	"errors"
	"os"
	"strconv"
	"strings"
	"testing"
)

// Publication 15-T has no worked example of Worksheet 1A. Its wage bracket
// tables are the IRS's own results of the same method: for a row of wages
// "at least A but less than B", the amount printed is the tentative
// withholding (line 2h) of the midpoint (A + B) / 2, rounded to the nearest
// dollar as the publication's "Rounding" paragraph says (50 cents goes up).
// Every row of the 2025 and 2026 tables for weekly, every-2-weeks, twice-a-month
// and monthly pay is in testdata, six amounts each: 1,433 rows, 8,598 amounts.
func TestWageBracketTables(t *testing.T) {
	columns := []W4{
		{FilingStatus: W4MFJ}, {FilingStatus: W4MFJ, Step2: true},
		{FilingStatus: W4HOH}, {FilingStatus: W4HOH, Step2: true},
		{FilingStatus: W4Single}, {FilingStatus: W4Single, Step2: true},
	}
	for _, year := range []int{2025, 2026} {
		rows := readWageBracket(t, year)
		tb, _ := tablesFor(year)
		perFreq := map[string]int{}
		for _, r := range rows {
			perFreq[r.freq]++
			// Line 1a of the midpoint in cents: (A + B) dollars / 2.
			mid := (r.lo + r.hi) * 50
			for i, w := range columns {
				ws := tb.worksheet(w, PeriodsPerYear(r.freq), mid)
				got := divRound(ws.tentNum, ws.tentDen*100) // whole dollars, halves up
				if got != r.amounts[i] {
					t.Errorf("%d %s $%d-$%d column %d (%+v): %d, the table prints %d", year, r.freq, r.lo, r.hi, i+1, w, got, r.amounts[i])
				}
			}
		}
		for _, f := range []string{Weekly, Biweekly, Semimonthly, Monthly} {
			if perFreq[f] < 170 {
				t.Errorf("%d %s: only %d rows in testdata", year, f, perFreq[f])
			}
		}
	}
}

type bracketRow struct {
	freq    string
	lo, hi  int64
	amounts []int64
}

func readWageBracket(t *testing.T, year int) []bracketRow {
	t.Helper()
	f, err := os.Open("testdata/p15t-" + strconv.Itoa(year) + "-wage-bracket.txt")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	var out []bracketRow
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := sc.Text()
		if strings.HasPrefix(line, "#") || strings.TrimSpace(line) == "" {
			continue
		}
		parts := strings.Fields(line)
		if len(parts) != 9 {
			t.Fatalf("bad testdata line %q", line)
		}
		var v []int64
		for _, p := range parts[1:] {
			n, err := strconv.ParseInt(p, 10, 64)
			if err != nil {
				t.Fatalf("bad testdata line %q", line)
			}
			v = append(v, n)
		}
		out = append(out, bracketRow{freq: parts[0], lo: v[0], hi: v[1], amounts: v[2:]})
	}
	if err := sc.Err(); err != nil {
		t.Fatal(err)
	}
	return out
}

// Worksheet 1A by hand for each pay frequency and filing status, with the
// step 2 box and steps 3 and 4. Each expected amount is worked out in the
// comment from the Publication 15-T tables of that year.
func TestWorksheetHandChecked(t *testing.T) {
	cases := []struct {
		name  string
		year  int
		freq  string
		w     W4
		wages int64
		want  int64
	}{
		// 1,000 x 52 = 52,000 - 8,600 = 43,400; 1,240 + 12% x (43,400 - 19,900) = 4,060; / 52 = 78.0769
		{"weekly, single", 2026, Weekly, W4{FilingStatus: W4Single}, 1000_00, 78_08},
		// 3,000 x 26 = 78,000 - 12,900 = 65,100; 2,480 + 12% x 21,000 = 5,000; / 26 = 192.3077;
		// step 3 4,400 / 26 = 169.2308; 192.3077 - 169.2308 = 23.0769
		{"every 2 weeks, joint, credits", 2026, Biweekly, W4{FilingStatus: W4MFJ, Dependents: 4400_00}, 3000_00, 23_08},
		// 2,500 x 24 = 60,000 + 6,000 - (3,000 + 8,600) = 54,400; 1,770 + 12% x (54,400 - 33,250) = 4,308;
		// / 24 = 179.50; + 25.00 = 204.50
		{"twice a month, head of household, steps 4(a), 4(b), 4(c)", 2026, Semimonthly,
			W4{FilingStatus: W4HOH, OtherIncome: 6000_00, Deductions: 3000_00, ExtraWithholding: 25_00}, 2500_00, 204_50},
		// 8,000 x 12 = 96,000 (no line 1g); 5,800 + 22% x (96,000 - 66,500) = 12,290; / 12 = 1,024.1667
		{"monthly, joint, two jobs", 2026, Monthly, W4{FilingStatus: W4MFJ, Step2: true}, 8000_00, 1024_17},
		// 2025: 1,500 x 52 = 78,000; 7,956 + 24% x (78,000 - 62,925) = 11,574; / 52 = 222.5769
		{"weekly, head of household, two jobs", 2025, Weekly, W4{FilingStatus: W4HOH, Step2: true}, 1500_00, 222_58},
		// 2025: 2,000 x 26 = 52,000; 2,789.25 + 22% x (52,000 - 31,738) = 7,246.89; / 26 = 278.7265
		{"every 2 weeks, single, two jobs", 2025, Biweekly, W4{FilingStatus: W4Single, Step2: true}, 2000_00, 278_73},
		// 2025: 4,000 x 24 = 96,000 - 8,600 = 87,400; 5,578.50 + 22% x (87,400 - 54,875) = 12,734; / 24 = 530.5833
		{"twice a month, single", 2025, Semimonthly, W4{FilingStatus: W4Single}, 4000_00, 530_58},
		// 2025: 10,000 x 12 = 120,000 - 12,900 = 107,100; 2,385 + 12% x (107,100 - 40,950) = 10,323; / 12 = 860.25
		{"monthly, joint", 2025, Monthly, W4{FilingStatus: W4MFJ}, 10000_00, 860_25},
		// 2027 uses the 2026 tables: 107,100; 2,480 + 12% x (107,100 - 44,100) = 10,040; / 12 = 836.6667
		{"monthly, joint, 2027 estimate", 2027, Monthly, W4{FilingStatus: W4MFJ}, 10000_00, 836_67},
		// 400 x 52 = 20,800 - 8,600 = 12,200; 10% x 4,700 = 470; / 52 = 9.04; credits 2,200 / 52 = 42.31
		// leave 0 (never below zero); + 50.00 extra = 50.00
		{"credits larger than the tax, extra", 2026, Weekly, W4{FilingStatus: W4Single, Dependents: 2200_00, ExtraWithholding: 50_00}, 400_00, 50_00},
		{"no pay", 2026, Biweekly, W4{FilingStatus: W4Single}, 0, 0},
		// 40,000 x 26 = 1,040,000 - 12,900 = 1,027,100; 206,583.50 + 37% x (1,027,100 - 788,000) = 295,050.50;
		// / 26 = 11,348.0962
		{"top bracket", 2026, Biweekly, W4{FilingStatus: W4MFJ}, 40000_00, 11348_10},
	}
	for _, c := range cases {
		ws, err := FederalWithholding(c.year, c.freq, c.w, c.wages)
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		if ws.Withhold != c.want {
			t.Errorf("%s: withhold %s, want %s (%+v)", c.name, money(ws.Withhold), money(c.want), ws)
		}
	}
}

// The lines of the worksheet, for the "Explain this line" text.
func TestWorksheetLines(t *testing.T) {
	ws, err := FederalWithholding(2026, Biweekly, W4{FilingStatus: W4MFJ, Dependents: 4400_00}, 3000_00)
	if err != nil {
		t.Fatal(err)
	}
	want := Worksheet{
		Year: 2026, TablesYear: 2026, Wages: 3000_00, Periods: 26, AnnualWages: 78000_00, Line1g: 12900_00,
		Adjusted: 65100_00, Table: "standard", FilingStatus: W4MFJ, Over: 44100_00, Base: 2480_00, Rate: 1200,
		AnnualTax: 5000_00, Tentative: 192_31, Credits: 169_23, AfterCredits: 23_08, Withhold: 23_08,
		tentNum: ws.tentNum, tentDen: ws.tentDen,
	}
	if *ws != want {
		t.Fatalf("worksheet\n %+v\nwant\n %+v", *ws, want)
	}
	if got := ws.describe(); got != "$3,000.00 of taxable pay a paycheck is $78,000.00 a year (times 26 paychecks), minus $12,900.00 (Worksheet 1A line 1g), leaves $65,100.00. The 2026 table gives $2,480.00 plus 12% of the amount over $44,100.00: $5,000.00 for the year, $192.31 a paycheck, minus $169.23 of Step 3 credits: $23.08." {
		t.Errorf("describe() = %q", got)
	}
	est, _ := FederalWithholding(2027, Monthly, W4{FilingStatus: W4Single}, 5000_00)
	if !est.Estimate || est.TablesYear != 2026 {
		t.Errorf("2027 worksheet: estimate %v, tables of %d", est.Estimate, est.TablesYear)
	}
}

func TestFederalWithholdingErrors(t *testing.T) {
	cases := []struct {
		year  int
		freq  string
		w     W4
		wages int64
		field string
	}{
		{2024, Weekly, W4{FilingStatus: W4Single}, 100, "year"},
		{2026, "daily", W4{FilingStatus: W4Single}, 100, "frequency"},
		{2026, Weekly, W4{FilingStatus: "mfs"}, 100, "w4.filingStatus"},
		{2026, Weekly, W4{FilingStatus: W4Single, Dependents: -1}, 100, "w4.dependents"},
		{2026, Weekly, W4{FilingStatus: W4Single, ExtraWithholding: maxAmount + 1}, 100, "w4.extraWithholding"},
		{2026, Weekly, W4{FilingStatus: W4Single}, -1, "wages"},
	}
	for _, c := range cases {
		_, err := FederalWithholding(c.year, c.freq, c.w, c.wages)
		var ie *InputError
		if !errors.As(err, &ie) || ie.ValidationField() != c.field || ie.Error() == "" {
			t.Errorf("%+v: error %v, want one for field %s", c, err, c.field)
		}
	}
}

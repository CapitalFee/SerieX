package withholding

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

// These tests read the official PDFs and prove the embedded amounts come from
// them. They run when the files are named in the environment (they are not
// part of the repository):
//
//	SXT_P15T_2025, SXT_P15T_2026  Publication 15-T (2025) and (2026)
//	SXT_P15_2025, SXT_P15_2026    Publication 15 (2025) and (2026)
//
// and need pdftotext (poppler).

func pdfText(t *testing.T, env string, layout bool) string {
	t.Helper()
	file := os.Getenv(env)
	if file == "" {
		t.Skipf("set %s to the PDF to check against it", env)
	}
	bin, err := exec.LookPath("pdftotext")
	if err != nil {
		t.Skip("pdftotext (poppler) is not installed")
	}
	args := []string{file, "-"}
	if layout {
		args = append([]string{"-layout"}, args...)
	}
	out, err := exec.Command(bin, args...).Output()
	if err != nil {
		t.Fatalf("pdftotext %s: %v", file, err)
	}
	return string(out)
}

// oneLine collapses all white space, so sentences broken across lines match,
// and straightens curly apostrophes (the 2026 publications use them).
func oneLine(s string) string {
	return strings.ReplaceAll(strings.Join(strings.Fields(s), " "), "’", "'")
}

var tokenRe = regexp.MustCompile(`\$[\d,]+(?:\.\d+)?|\d+(?:\.\d+)?%`)

func parseCents(t *testing.T, s string) int64 {
	t.Helper()
	v, err := hundredths(json.Number(strings.ReplaceAll(strings.TrimPrefix(s, "$"), ",", "")))
	if err != nil {
		t.Fatalf("amount %q: %v", s, err)
	}
	return v
}

func TestPublication15T(t *testing.T) {
	for _, year := range []int{2025, 2026} {
		t.Run(strconv.Itoa(year), func(t *testing.T) {
			env := fmt.Sprintf("SXT_P15T_%d", year)
			text := pdfText(t, env, true)
			flat := oneLine(text)
			if !strings.Contains(flat, fmt.Sprintf("Publication 15-T (%d)", year)) {
				t.Fatalf("%s is not Publication 15-T (%d)", os.Getenv(env), year)
			}
			tb, _ := tablesFor(year)

			// Worksheet 1A line 1g and Table 3.
			want1g := fmt.Sprintf("If the box is not checked, enter %s if the taxpayer is married filing jointly or %s otherwise",
				wholeMoney(tb.line1gMFJ), wholeMoney(tb.line1gOther))
			if !strings.Contains(flat, want1g) {
				t.Errorf("Worksheet 1A line 1g text %q not found", want1g)
			}
			if !strings.Contains(flat, "Table 3 Semiannually Quarterly Monthly Semimonthly Biweekly Weekly Daily 2 4 12 24 26 52 260") {
				t.Error("Table 3 (pay periods a year) not found")
			}
			for f, n := range map[string]int{Monthly: 12, Semimonthly: 24, Biweekly: 26, Weekly: 52} {
				if PeriodsPerYear(f) != n {
					t.Errorf("%s: %d pay periods", f, PeriodsPerYear(f))
				}
			}

			// The annual percentage method tables: STANDARD on the left, Step 2
			// checkbox on the right, for each filing status.
			std, cb := parseAnnualTables(t, text, year)
			for _, st := range w4Statuses {
				if fmt.Sprint(std[st]) != fmt.Sprint(tb.standard[st]) {
					t.Errorf("standard %s:\n pdf  %v\n data %v", st, std[st], tb.standard[st])
				}
				if fmt.Sprint(cb[st]) != fmt.Sprint(tb.checkbox[st]) {
					t.Errorf("checkbox %s:\n pdf  %v\n data %v", st, cb[st], tb.checkbox[st])
				}
			}

			// The wage bracket rows in testdata are the publication's.
			got := parseWageBracket(text)
			want := readWageBracket(t, year)
			if len(got) != len(want) {
				t.Fatalf("%d wage bracket rows in the PDF, %d in testdata", len(got), len(want))
			}
			for i := range got {
				if fmt.Sprint(got[i]) != fmt.Sprint(want[i]) {
					t.Errorf("wage bracket row %d: pdf %v, testdata %v", i+1, got[i], want[i])
				}
			}
		})
	}
}

// parseAnnualTables reads the page "<year> Percentage Method Tables for
// Automated Payroll Systems and Withholding on Periodic Payments".
func parseAnnualTables(t *testing.T, text string, year int) (std, cb map[string][]row) {
	t.Helper()
	std, cb = map[string][]row{}, map[string][]row{}
	lines := strings.Split(text, "\n")
	start := -1
	head := fmt.Sprintf("%d Percentage Method Tables for Automated Payroll Systems and Withholding on Periodic", year)
	for i, l := range lines {
		if strings.Contains(l, head) {
			start = i
			break
		}
	}
	if start < 0 {
		t.Fatalf("the %d annual percentage method tables were not found", year)
	}
	status := ""
	isPct := func(s string) bool { return strings.HasSuffix(s, "%") }
	half := func(tok []string) (row, []string) {
		var a, c, d, e string
		switch {
		case len(tok) >= 5 && isPct(tok[3]):
			a, c, d, e, tok = tok[0], tok[2], tok[3], tok[4], tok[5:]
		case len(tok) >= 4 && isPct(tok[2]):
			a, c, d, e, tok = tok[0], tok[1], tok[2], tok[3], tok[4:]
		default:
			t.Fatalf("can't read table row %v", tok)
		}
		if a != e {
			t.Fatalf("row %v: column E %s differs from column A %s", tok, e, a)
		}
		return row{over: parseCents(t, a), base: parseCents(t, c), rate: parseCents(t, strings.TrimSuffix(d, "%"))}, tok
	}
	for _, l := range lines[start+1:] {
		switch {
		case strings.Contains(l, "Married Filing Jointly"):
			status = W4MFJ
			continue
		case strings.Contains(l, "Single or Married Filing Separately"):
			status = W4Single
			continue
		case strings.Contains(l, "Head of Household"):
			status = W4HOH
			continue
		}
		if status == "" {
			continue
		}
		tok := tokenRe.FindAllString(l, -1)
		if len(tok) == 0 {
			if status == W4HOH && len(std[W4HOH]) > 0 {
				break
			}
			continue
		}
		left, rest := half(tok)
		right, rest := half(rest)
		if len(rest) != 0 {
			t.Fatalf("extra amounts on %q", l)
		}
		std[status] = append(std[status], left)
		cb[status] = append(cb[status], right)
	}
	return std, cb
}

var (
	wbHeadRe = regexp.MustCompile(`Wage Bracket Method Tables for Manual Payroll Systems`)
	wbFreqRe = regexp.MustCompile(`\b(WEEKLY|BIWEEKLY|SEMIMONTHLY|MONTHLY|DAILY) Payroll Period`)
	wbAmtRe  = regexp.MustCompile(`\$([\d,]+(?:\.\d+)?)`)
)

// parseWageBracket reads every row of the weekly, every-2-weeks, twice-a-month
// and monthly wage bracket tables for Forms W-4 from 2020 or later.
func parseWageBracket(text string) []bracketRow {
	var out []bracketRow
	freq, in2020 := "", false
	for _, l := range strings.Split(text, "\n") {
		if wbHeadRe.MatchString(l) {
			in2020 = strings.Contains(strings.ToLower(l), "2020 or later")
			continue
		}
		if m := wbFreqRe.FindStringSubmatch(l); m != nil {
			freq = strings.ToLower(m[1])
			continue
		}
		if !in2020 || freq == "" || freq == "daily" {
			continue
		}
		m := wbAmtRe.FindAllStringSubmatch(l, -1)
		if len(m) != 8 {
			continue
		}
		var v []int64
		for _, x := range m {
			if strings.Contains(x[1], ".") {
				v = nil
				break
			}
			n, _ := strconv.ParseInt(strings.ReplaceAll(x[1], ",", ""), 10, 64)
			v = append(v, n)
		}
		if v != nil {
			out = append(out, bracketRow{freq: freq, lo: v[0], hi: v[1], amounts: v[2:]})
		}
	}
	return out
}

func TestPublication15(t *testing.T) {
	for _, year := range []int{2025, 2026} {
		t.Run(strconv.Itoa(year), func(t *testing.T) {
			env := fmt.Sprintf("SXT_P15_%d", year)
			flat := oneLine(pdfText(t, env, false))
			if !strings.Contains(flat, fmt.Sprintf("Publication 15 (%d)", year)) {
				t.Fatalf("%s is not Publication 15 (%d)", os.Getenv(env), year)
			}
			tb, _ := tablesFor(year)
			for _, want := range []string{
				fmt.Sprintf("For %d, the social security tax rate is %s (amount withheld) each for the employer and employee", year, rate(tb.ssRate.v)),
				fmt.Sprintf("The social security wage base limit is %s.", wholeMoney(tb.ssWageBase.v)),
				fmt.Sprintf("The tax rate for Medicare is %s (amount withheld) each for the employee and employer", rate(tb.medicareRate.v)),
				fmt.Sprintf("%s Additional Medicare Tax from wages you pay to an employee in excess of %s in a calendar year", rate(tb.addlRate.v), wholeMoney(tb.addlThreshold.v)),
				"HSA contributions made under a salary reduction arrangement in a section 125 cafeteria plan aren't wages and aren't subject to employment taxes or withholding.",
			} {
				if !strings.Contains(flat, want) {
					t.Errorf("not found in Publication 15 (%d): %q", year, want)
				}
			}
			// The rows of section 15 the paycheck math follows: before-tax 401(k),
			// 403(b) and 457(b) money is free of income tax withholding but taxed
			// for Social Security and Medicare.
			for _, re := range []string{
				`Elective employee contributions and deferrals to a plan containing a qualified cash or deferred compensation arrangement \(401\(k\)\)\. Generally exempt, but see section 402\(g\) for limitation\. Taxable\. Taxable\.`,
				`Employer contributions to section 403\(b\) annuities including salary reduction contributions\. Generally exempt, but see section 402\(g\) for limitation\. Exempt, except amounts contributed through a salary reduction agreement are taxable\.`,
				`Employee salary reduction contributions to a section 457\(b\) plan\. Generally exempt, but see section [^.]*limitation\. Taxable\. Taxable\.`,
				`Dependent care assistance programs\.`,
			} {
				if !regexp.MustCompile(re).MatchString(flat) {
					t.Errorf("not found in Publication 15 (%d): %s", year, re)
				}
			}
		})
	}
}

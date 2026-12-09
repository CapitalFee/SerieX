package withholding

import (
	"reflect"
	"strings"
	"testing"
	"time"
)

func date(s string) time.Time {
	d, err := time.Parse(dateLayout, s)
	if err != nil {
		panic(err)
	}
	return d
}

// The Federal Reserve's list for 2026 and 2027 (federalreserve.gov, K.8):
// July 4, 2026, June 19, 2027 and December 25, 2027 fall on a Saturday, so the
// banks stay open the Friday before; July 4, 2027 is a Sunday, so they close
// Monday, July 5.
func TestBankHolidays(t *testing.T) {
	want := map[string]string{
		"2026-01-01": "New Year's Day", "2026-01-19": "Birthday of Martin Luther King, Jr.", "2026-02-16": "Washington's Birthday",
		"2026-05-25": "Memorial Day", "2026-06-19": "Juneteenth National Independence Day", "2026-09-07": "Labor Day",
		"2026-10-12": "Columbus Day", "2026-11-11": "Veterans Day", "2026-11-26": "Thanksgiving Day", "2026-12-25": "Christmas Day",
		"2027-01-01": "New Year's Day", "2027-01-18": "Birthday of Martin Luther King, Jr.", "2027-02-15": "Washington's Birthday",
		"2027-05-31": "Memorial Day", "2027-07-05": "Independence Day", "2027-09-06": "Labor Day", "2027-10-11": "Columbus Day",
		"2027-11-11": "Veterans Day", "2027-11-25": "Thanksgiving Day",
	}
	got := map[string]string{}
	for d := date("2026-01-01"); d.Year() <= 2027; d = d.AddDate(0, 0, 1) {
		if h := bankHoliday(d); h != "" {
			got[d.Format(dateLayout)] = h
		}
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("bank holidays\n got %v\nwant %v", got, want)
	}
	for _, open := range []string{"2026-07-03", "2027-06-18", "2027-12-24", "2027-12-31"} {
		if !businessDay(date(open)) {
			t.Errorf("%s should be a business day", open)
		}
	}
}

func TestPayCalendars(t *testing.T) {
	cases := []struct {
		name   string
		pay    string
		freq   string
		early  bool
		soFar  int
		first  string
		left   []string // all of them, or the first and last when long
		count  int      // paychecks left
		in     string   // the new-year paycheck that may be paid in December
		out    string   // this year's first paycheck that may have been paid last December
		notesN int
	}{
		// The design's example: Fridays every 2 weeks from January 2, 2026.
		{"every 2 weeks, the design's stub", "2026-10-23", Biweekly, false, 22, "2026-01-02",
			[]string{"2026-11-06", "2026-11-20", "2026-12-04", "2026-12-18"}, 4, "2027-01-01", "", 1},
		// The next Friday is January 1, 2027, New Year's Day: paid on Thursday,
		// December 31, 2026 when the employer pays early.
		{"every 2 weeks, paid early at New Year", "2026-10-23", Biweekly, true, 22, "2026-01-02",
			[]string{"2026-11-06", "2026-11-20", "2026-12-04", "2026-12-18", "2026-12-31"}, 5, "2027-01-01", "", 1},
		{"every 2 weeks, the last paycheck", "2026-12-18", Biweekly, false, 26, "2026-01-02", nil, 0, "2027-01-01", "", 1},
		// Christmas 2026 is a Friday: shown on Thursday, December 24.
		{"weekly from January 9", "2026-01-09", Weekly, false, 2, "2026-01-02",
			[]string{"2026-01-16", "2026-12-24"}, 50, "2027-01-01", "", 1},
		// 2027 starts on a Friday, New Year's Day: 27 Fridays every 2 weeks.
		{"every 2 weeks in 2027", "2027-01-15", Biweekly, false, 2, "2027-01-01",
			[]string{"2027-01-29", "2027-12-31"}, 25, "", "2027-01-01", 1},
		{"every 2 weeks in 2027, paid early at New Year", "2027-01-15", Biweekly, true, 1, "2027-01-15",
			[]string{"2027-01-29", "2027-12-31"}, 25, "", "2027-01-01", 1},
		// Thursdays from January 1, 2026: 53 paydays; Thanksgiving is shown on
		// Wednesday, November 25.
		{"weekly on Thursdays", "2026-11-19", Weekly, false, 47, "2026-01-01",
			[]string{"2026-11-25", "2026-12-03", "2026-12-10", "2026-12-17", "2026-12-24", "2026-12-31"}, 6, "", "2026-01-01", 1},
		// Twice a month: October 31, 2026 is a Saturday and November 15 a Sunday,
		// so they are shown on the Friday before.
		{"twice a month, on the 15th", "2026-10-15", Semimonthly, false, 19, "2026-01-15",
			[]string{"2026-10-30", "2026-11-13", "2026-11-30", "2026-12-15", "2026-12-31"}, 5, "", "", 0},
		{"twice a month, the 15th paid a day early", "2026-10-14", Semimonthly, false, 19, "2026-01-15",
			[]string{"2026-10-30", "2026-11-13", "2026-11-30", "2026-12-15", "2026-12-31"}, 5, "", "", 0},
		{"twice a month, October 31 paid on Friday the 30th", "2026-10-30", Semimonthly, false, 20, "2026-01-15",
			[]string{"2026-11-13", "2026-11-30", "2026-12-15", "2026-12-31"}, 4, "", "", 0},
		{"monthly on the 23rd", "2026-10-23", Monthly, false, 10, "2026-01-23",
			[]string{"2026-11-23", "2026-12-23"}, 2, "", "", 0},
		// Friday, October 30, 2026 is October's last business day: pay on the
		// last day of each month.
		{"monthly, last day", "2026-10-30", Monthly, false, 10, "2026-01-30",
			[]string{"2026-11-30", "2026-12-31"}, 2, "", "", 0},
		// January 31, 2026 is a Saturday; February 28 a Saturday; May 31 a Sunday.
		{"monthly from January 30", "2026-01-30", Monthly, false, 1, "2026-01-30",
			[]string{"2026-02-27", "2026-03-31", "2026-04-30", "2026-05-29", "2026-06-30", "2026-07-31", "2026-08-31", "2026-09-30", "2026-10-30", "2026-11-30", "2026-12-31"}, 11, "", "", 0},
	}
	for _, c := range cases {
		cal := buildCalendar(date(c.pay), c.freq, c.early)
		if cal.soFar != c.soFar || len(cal.left) != c.count || cal.first.Format(dateLayout) != c.first {
			t.Errorf("%s: so far %d, left %d, first %s; want %d, %d, %s", c.name, cal.soFar, len(cal.left), cal.first.Format(dateLayout), c.soFar, c.count, c.first)
			continue
		}
		var got []string
		for _, d := range cal.left {
			got = append(got, d.Format(dateLayout))
		}
		if len(c.left) == len(got) || len(c.left) == 0 {
			if !reflect.DeepEqual(got, c.left) && !(len(got) == 0 && len(c.left) == 0) {
				t.Errorf("%s: dates %v, want %v", c.name, got, c.left)
			}
		} else if got[0] != c.left[0] || got[len(got)-1] != c.left[1] {
			t.Errorf("%s: dates %s to %s, want %s to %s", c.name, got[0], got[len(got)-1], c.left[0], c.left[1])
		}
		check := func(what string, p *time.Time, want string) {
			if (p == nil) != (want == "") || (p != nil && p.Format(dateLayout) != want) {
				t.Errorf("%s: %s = %v, want %q", c.name, what, p, want)
			}
		}
		check("newYearIn", cal.newYearIn, c.in)
		check("newYearOut", cal.newYearOut, c.out)
		if n := len(cal.notes(date(c.pay).Year())); n != c.notesN {
			t.Errorf("%s: %d notes, want %d", c.name, n, c.notesN)
		}
	}
}

func TestPayCalendarWords(t *testing.T) {
	pay := date("2026-10-23")
	cal := buildCalendar(pay, Biweekly, false)
	if got := cal.countWords(pay, Biweekly, 26); got != "Counting back every 2 weeks from the pay stub dated Oct 23, 2026, the first paycheck of 2026 was on Jan 2, so this stub is paycheck 22 of the year. 4 paychecks are left: Nov 6, Nov 20, Dec 4 and Dec 18." {
		t.Errorf("countWords = %q", got)
	}
	if got := cal.notes(2026); len(got) != 1 || got[0] != "The paycheck after Dec 18 is due Jan 1, 2027, New Year's Day. Some employers pay it early, on Dec 31, 2026; then it belongs to 2026 and adds one more paycheck to this W-2. Ask payroll." {
		t.Errorf("notes = %q", got)
	}
	thu := date("2026-11-19")
	cal = buildCalendar(thu, Weekly, false)
	if got := cal.countWords(thu, Weekly, 52); !strings.HasSuffix(got, "This year has 53 paydays; withholding still counts 52 pay periods a year (Publication 15-T, Table 3).") {
		t.Errorf("53 paydays: %q", got)
	}
	m := date("2026-10-30")
	cal = buildCalendar(m, Monthly, false)
	if got := cal.countWords(m, Monthly, 12); got != "Monthly pay is counted on the last day of each month, so the pay stub dated Oct 30, 2026 is paycheck 10 of the year. 2 paychecks are left: Nov 30 and Dec 31." {
		t.Errorf("monthly words = %q", got)
	}
	last := date("2026-12-18")
	cal = buildCalendar(last, Biweekly, false)
	if got := cal.countWords(last, Biweekly, 26); !strings.HasSuffix(got, "No paychecks are left in 2026.") {
		t.Errorf("last paycheck words = %q", got)
	}
}

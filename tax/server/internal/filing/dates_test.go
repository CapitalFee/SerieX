package filing

import (
	"slices"
	"strings"
	"testing"
	"time"
)

// The legal holidays of Washington, DC, worked out by hand from a calendar:
// fixed-date holidays on a Saturday move to the Friday before, on a Sunday
// to the Monday after (D.C. Code section 28-2701).
func TestHolidays(t *testing.T) {
	want := map[int][]string{
		// 2025: January 1 is a Wednesday. January 20 is both the third Monday
		// and Inauguration Day (2025 is 1981 + 4 x 11).
		2025: {"2025-01-01", "2025-01-20", "2025-02-17", "2025-04-16", "2025-05-26", "2025-06-19", "2025-07-04",
			"2025-09-01", "2025-10-13", "2025-11-11", "2025-11-27", "2025-12-25"},
		// 2026: July 4 is a Saturday, observed Friday July 3.
		2026: {"2026-01-01", "2026-01-19", "2026-02-16", "2026-04-16", "2026-05-25", "2026-06-19", "2026-07-03",
			"2026-09-07", "2026-10-12", "2026-11-11", "2026-11-26", "2026-12-25"},
		// 2027: June 19 and December 25 are Saturdays (observed June 18 and
		// December 24), July 4 a Sunday (observed July 5), and January 1, 2028
		// a Saturday, observed Friday December 31, 2027.
		2027: {"2027-01-01", "2027-01-18", "2027-02-15", "2027-04-16", "2027-05-31", "2027-06-18", "2027-07-05",
			"2027-09-06", "2027-10-11", "2027-11-11", "2027-11-25", "2027-12-24", "2027-12-31"},
		// 2028: New Year's Day was observed in 2027. April 16 is a Sunday
		// (observed Monday April 17) and November 11 a Saturday (observed
		// Friday November 10).
		2028: {"2028-01-17", "2028-02-21", "2028-04-17", "2028-05-29", "2028-06-19", "2028-07-04", "2028-09-04",
			"2028-10-09", "2028-11-10", "2028-11-23", "2028-12-25"},
	}
	for year, dates := range want {
		var got []string
		for _, h := range Holidays(year) {
			got = append(got, h.Date.String())
		}
		if !slices.Equal(got, dates) {
			t.Errorf("%d: %v\nwant %v", year, got, dates)
		}
	}
	names := map[string]string{}
	for _, y := range []int{2025, 2027, 2028} {
		for _, h := range Holidays(y) {
			names[h.Date.String()] = h.Name
		}
	}
	for date, name := range map[string]string{
		"2025-01-20": "Birthday of Martin Luther King, Jr./Inauguration Day",
		"2027-12-31": "New Year's Day 2028 (observed)",
		"2028-04-17": "District of Columbia Emancipation Day (observed)",
		"2027-06-18": "Juneteenth National Independence Day (observed)",
	} {
		if names[date] != name {
			t.Errorf("%s: %q, want %q", date, names[date], name)
		}
	}
}

func TestNextBusinessDay(t *testing.T) {
	cases := []struct {
		day, want string
		reasons   []string
	}{
		{"2026-04-15", "2026-04-15", nil},
		{"2025-06-15", "2025-06-16", []string{"Sunday"}},
		{"2026-01-31", "2026-02-02", []string{"Saturday", "Sunday"}},
		{"2027-01-31", "2027-02-01", []string{"Sunday"}},
		{"2028-01-15", "2028-01-18", []string{"Saturday", "Sunday", "Birthday of Martin Luther King, Jr."}},
		{"2028-04-15", "2028-04-18", []string{"Saturday", "Sunday", "District of Columbia Emancipation Day (observed)"}},
		{"2028-10-15", "2028-10-16", []string{"Sunday"}},
		// The IRS's own cases: in 2022 Emancipation Day fell on a Saturday and
		// was observed Friday April 15, so returns were due Monday April 18;
		// in 2023 it fell on a Sunday, observed Monday April 17, so Tuesday
		// April 18.
		{"2022-04-15", "2022-04-18", []string{"District of Columbia Emancipation Day (observed)", "Saturday", "Sunday"}},
		{"2023-04-15", "2023-04-18", []string{"Saturday", "Sunday", "District of Columbia Emancipation Day (observed)"}},
		{"2027-12-24", "2027-12-27", []string{"Christmas Day (observed)", "Saturday", "Sunday"}},
		{"2027-12-31", "2028-01-03", []string{"New Year's Day 2028 (observed)", "Saturday", "Sunday"}},
	}
	for _, c := range cases {
		day, _ := time.Parse(time.DateOnly, c.day)
		got, skips := NextBusinessDay(day.Add(20 * time.Hour))
		var reasons []string
		for _, s := range skips {
			reasons = append(reasons, s.Reason)
		}
		if got.Format(time.DateOnly) != c.want || !slices.Equal(reasons, c.reasons) {
			t.Errorf("%s: %s %v, want %s %v", c.day, got.Format(time.DateOnly), reasons, c.want, c.reasons)
		}
	}
	// The day counts where the caller is, not in UTC.
	pacific := time.FixedZone("PDT", -7*3600)
	if got, _ := NextBusinessDay(time.Date(2025, 6, 15, 23, 30, 0, 0, pacific)); got.Format(time.DateOnly) != "2025-06-16" {
		t.Errorf("late Sunday evening in California: %s", got.Format(time.DateOnly))
	}
}

// Every due date of every year, with its status: 2025 from final forms;
// 2026 filing dates from the IRS drafts and payments from the final 2026
// Form 1040-ES; 2027 payments from the draft 2027 Publication 509, the rest
// worked out from the law.
func TestDates(t *testing.T) {
	type due struct {
		date   string
		status Status
		moved  bool
	}
	want := map[int][]due{ // file, abroad, extended, estimates 1-4, skip fourth
		2025: {{"2026-04-15", Final, false}, {"2026-06-15", Final, false}, {"2026-10-15", Final, false},
			{"2025-04-15", Final, false}, {"2025-06-16", Final, true}, {"2025-09-15", Final, false}, {"2026-01-15", Final, false},
			{"2026-02-02", Final, true}},
		2026: {{"2027-04-15", Draft, false}, {"2027-06-15", Draft, false}, {"2027-10-15", Draft, false},
			{"2026-04-15", Final, false}, {"2026-06-15", Final, false}, {"2026-09-15", Final, false}, {"2027-01-15", Final, false},
			{"2027-02-01", Final, true}},
		2027: {{"2028-04-18", Derived, true}, {"2028-06-15", Derived, false}, {"2028-10-16", Derived, true},
			{"2027-04-15", Draft, false}, {"2027-06-15", Draft, false}, {"2027-09-15", Draft, false}, {"2028-01-18", Derived, true},
			{"2028-01-31", Derived, false}},
	}
	for year, dues := range want {
		y, err := Dates(year)
		if err != nil {
			t.Fatal(err)
		}
		got := append([]Due{y.File, y.Abroad, y.Extended}, y.Estimates[:]...)
		got = append(got, y.SkipFourth)
		for i, d := range got {
			w := dues[i]
			if d.Date.String() != w.date || d.Status != w.status || d.Moved != w.moved {
				t.Errorf("%d %s: %s %s moved=%v, want %s %s moved=%v", year, d.Kind, d.Date, d.Status, d.Moved, w.date, w.status, w.moved)
			}
			if !strings.Contains(d.Label, itoa(year)) || d.Rule.URL == "" || d.Source.URL == "" {
				t.Errorf("%d %s: label %q, rule %+v, source %+v", year, d.Kind, d.Label, d.Rule, d.Source)
			}
			if d.Moved != (len(d.Skipped) > 0) || d.Moved != (d.Why != "") || d.Moved != (len(d.MovedBy) > 0) {
				t.Errorf("%d %s: moved=%v but why %q, skipped %v, movedBy %v", year, d.Kind, d.Moved, d.Why, d.Skipped, d.MovedBy)
			}
			if d.Moved && d.Base.Equal(d.Date.Time) {
				t.Errorf("%d %s: moved, yet the base day is the due day", year, d.Kind)
			}
		}
		if len(y.Notes) < 4 {
			t.Errorf("%d: %d notes", year, len(y.Notes))
		}
		all := y.All()
		if !slices.IsSortedFunc(all, func(a, b Due) int { return a.Date.Compare(b.Date.Time) }) || len(all) != 8 {
			t.Errorf("%d: All() isn't the eight dates in order", year)
		}
	}
}

func TestWhyDatesMoved(t *testing.T) {
	y25, _ := Dates(2025)
	y27, _ := Dates(2027)
	cases := []struct {
		due  Due
		why  string
		dcOK bool // the District of Columbia's holiday list is cited
	}{
		{y25.Estimates[1], "June 15, 2025 is a Sunday, so the date moves to Monday, June 16, 2025 (Internal Revenue Code section 7503).", false},
		{y25.SkipFourth, "January 31, 2026 is a Saturday and February 1 is a Sunday, so the date moves to Monday, February 2, 2026 (Internal Revenue Code section 7503).", false},
		{y27.File, "April 15, 2028 is a Saturday, April 16 is a Sunday and April 17 is Emancipation Day (observed), a legal holiday in Washington, DC, so the date moves to Tuesday, April 18, 2028 (Internal Revenue Code section 7503).", true},
		{y27.Estimates[3], "January 15, 2028 is a Saturday, January 16 is a Sunday and January 17 is Martin Luther King Jr. Day, a legal holiday in Washington, DC, so the date moves to Tuesday, January 18, 2028 (Internal Revenue Code section 7503).", true},
		{y27.Extended, "October 15, 2028 is a Sunday, so the date moves to Monday, October 16, 2028 (Internal Revenue Code section 7503).", false},
	}
	for _, c := range cases {
		if c.due.Why != c.why {
			t.Errorf("%s:\n got %q\nwant %q", c.due.Kind, c.due.Why, c.why)
		}
		if got := hasDoc(c.due.MovedBy, "dc-28-2701"); got != c.dcOK || !hasDoc(c.due.MovedBy, "irc-7503") {
			t.Errorf("%s: moved by %+v", c.due.Kind, c.due.MovedBy)
		}
	}
}

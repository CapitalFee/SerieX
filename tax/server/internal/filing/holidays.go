package filing

import (
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"
)

// Holiday is a legal holiday in the District of Columbia, on the day it is
// observed.
type Holiday struct {
	Date Date   `json:"date"`
	Name string `json:"name"` // as Publication 509 lists it
}

type holiday struct {
	date  time.Time
	name  string // as Publication 509 lists it
	short string // for sentences
}

// Holidays lists the legal holidays observed in the District of Columbia in
// a calendar year, in date order, following D.C. Code section 28-2701: a
// holiday on a Saturday is observed the Friday before (except Inauguration
// Day) and one on a Sunday the Monday after, so New Year's Day can be
// observed on December 31 of the year before. Days a President adds by order
// aren't included. The list follows current law, which applies from 2022.
func Holidays(year int) []Holiday {
	hs := holidaysIn(year)
	out := make([]Holiday, len(hs))
	for i, h := range hs {
		out[i] = Holiday{Date: Date{h.date}, Name: h.name}
	}
	return out
}

var holidayCache sync.Map // year -> map["2006-01-02"]holiday

func holidayOn(t time.Time) (holiday, bool) {
	m, ok := holidayCache.Load(t.Year())
	if !ok {
		byDay := map[string]holiday{}
		for _, h := range holidaysIn(t.Year()) {
			byDay[h.date.Format(time.DateOnly)] = h
		}
		m, _ = holidayCache.LoadOrStore(t.Year(), byDay)
	}
	h, ok := m.(map[string]holiday)[t.Format(time.DateOnly)]
	return h, ok
}

// holidaysIn returns the holidays observed in a calendar year; two holidays
// on one day (Inauguration Day on Martin Luther King Jr. Day) become one.
func holidaysIn(year int) []holiday {
	var out []holiday
	for _, y := range []int{year, year + 1} {
		for _, h := range holidaysOf(y) {
			if h.date.Year() == year {
				out = append(out, h)
			}
		}
	}
	slices.SortStableFunc(out, func(a, b holiday) int { return a.date.Compare(b.date) })
	merged := out[:0]
	for _, h := range out {
		if n := len(merged); n > 0 && merged[n-1].date.Equal(h.date) {
			merged[n-1].name += "/" + h.name
			merged[n-1].short += " and " + h.short
			continue
		}
		merged = append(merged, h)
	}
	return merged
}

// holidaysOf returns the holidays of calendar year y on the days they are
// observed (New Year's Day can fall on December 31 of the year before).
func holidaysOf(y int) []holiday {
	var out []holiday
	fixed := func(m time.Month, d int, name, short string) {
		t := dateOf(y, m, d)
		switch t.Weekday() {
		case time.Saturday:
			t = t.AddDate(0, 0, -1)
		case time.Sunday:
			t = t.AddDate(0, 0, 1)
		default:
			out = append(out, holiday{t, name, short})
			return
		}
		if t.Year() != y {
			name = fmt.Sprintf("%s %d", name, y)
		}
		out = append(out, holiday{t, name + " (observed)", short + " (observed)"})
	}
	weekday := func(t time.Time, name, short string) { out = append(out, holiday{t, name, short}) }

	fixed(time.January, 1, "New Year's Day", "New Year's Day")
	weekday(nthWeekday(y, time.January, time.Monday, 3), "Birthday of Martin Luther King, Jr.", "Martin Luther King Jr. Day")
	weekday(nthWeekday(y, time.February, time.Monday, 3), "Washington's Birthday", "Washington's Birthday")
	fixed(time.April, 16, "District of Columbia Emancipation Day", "Emancipation Day")
	weekday(lastWeekday(y, time.May, time.Monday), "Memorial Day", "Memorial Day")
	fixed(time.June, 19, "Juneteenth National Independence Day", "Juneteenth")
	fixed(time.July, 4, "Independence Day", "Independence Day")
	weekday(nthWeekday(y, time.September, time.Monday, 1), "Labor Day", "Labor Day")
	weekday(nthWeekday(y, time.October, time.Monday, 2), "Indigenous Peoples' Day (Columbus Day)", "Indigenous Peoples' Day")
	fixed(time.November, 11, "Veterans Day", "Veterans Day")
	weekday(nthWeekday(y, time.November, time.Thursday, 4), "Thanksgiving Day", "Thanksgiving Day")
	fixed(time.December, 25, "Christmas Day", "Christmas Day")
	if y%4 == 1 {
		// Inauguration Day, every fourth year from 1981. A Sunday inauguration
		// is held on the Monday; a Saturday one isn't moved.
		t := dateOf(y, time.January, 20)
		if t.Weekday() == time.Sunday {
			t = t.AddDate(0, 0, 1)
		}
		weekday(t, "Inauguration Day", "Inauguration Day")
	}
	return out
}

func nthWeekday(y int, m time.Month, wd time.Weekday, n int) time.Time {
	t := dateOf(y, m, 1)
	for t.Weekday() != wd {
		t = t.AddDate(0, 0, 1)
	}
	return t.AddDate(0, 0, 7*(n-1))
}

func lastWeekday(y int, m time.Month, wd time.Weekday) time.Time {
	t := dateOf(y, m+1, 0)
	for t.Weekday() != wd {
		t = t.AddDate(0, 0, -1)
	}
	return t
}

// Skip is a day a due date moved past, and why.
type Skip struct {
	Date   Date   `json:"date"`
	Reason string `json:"reason"` // "Saturday", "Sunday" or the holiday's name
}

type skip struct {
	date    time.Time
	reason  string
	phrase  string // "a Sunday", "Emancipation Day (observed), a legal holiday in Washington, DC"
	holiday bool
}

// NextBusinessDay applies Internal Revenue Code section 7503: something due
// on a Saturday, Sunday or legal holiday in the District of Columbia is on
// time on the next day that is none of these. It returns t's day when that
// is a business day; otherwise the next business day and the days passed
// over, with the reason for each.
func NextBusinessDay(t time.Time) (time.Time, []Skip) {
	d, skips := nextBusinessDay(t)
	var out []Skip
	for _, s := range skips {
		out = append(out, Skip{Date: Date{s.date}, Reason: s.reason})
	}
	return d, out
}

func nextBusinessDay(t time.Time) (time.Time, []skip) {
	d := dateOf(t.Year(), t.Month(), t.Day())
	var skips []skip
	for {
		switch wd := d.Weekday(); {
		case wd == time.Saturday || wd == time.Sunday:
			skips = append(skips, skip{date: d, reason: wd.String(), phrase: "a " + wd.String()})
		default:
			h, ok := holidayOn(d)
			if !ok {
				return d, skips
			}
			skips = append(skips, skip{date: d, reason: h.name, phrase: h.short + ", a legal holiday in Washington, DC", holiday: true})
		}
		d = d.AddDate(0, 0, 1)
	}
}

// whyMoved explains in one sentence why a due date moved, for example "June
// 15, 2025 is a Sunday, so the date moves to Monday, June 16, 2025 (Internal
// Revenue Code section 7503)."
func whyMoved(due time.Time, skips []skip) string {
	parts := make([]string, len(skips))
	for i, s := range skips {
		layout := "January 2"
		if i == 0 || s.date.Year() != skips[0].date.Year() {
			layout = "January 2, 2006"
		}
		parts[i] = s.date.Format(layout) + " is " + s.phrase
	}
	sentence := fmt.Sprintf("%s, so the date moves to %s (Internal Revenue Code section 7503).",
		joinAnd(parts), due.Format("Monday, January 2, 2006"))
	return strings.ToUpper(sentence[:1]) + sentence[1:]
}

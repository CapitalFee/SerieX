package withholding

import (
	"fmt"
	"time"
)

// Pay dates. Wages count in the year they are paid. Weekly and every-2-weeks
// paychecks repeat the stub's weekday; twice a month means the two pay days the
// person gave (PayStub.PayDays), or the 15th and the last day of each month when
// they aren't known (the steps then say so); monthly pay falls on the stub's day
// of the month, or on the last day when the stub was paid on the month's last
// business day. A pay day on a weekend or a bank holiday is shown on the
// business day before, when most employers pay. A paycheck due early in January
// that would be paid in December counts in December's year only when the person
// says the employer pays early (Input.PaidEarlyAtNewYear); otherwise a note says
// it may. A job that started during the year (PayStub.FirstPayDate) counts its
// paychecks from its first pay date, so the average paycheck isn't spread over
// paydays the job never had.

func day(y int, m time.Month, d int) time.Time { return time.Date(y, m, d, 0, 0, 0, 0, time.UTC) }

// lastDay returns the last day of the month of d.
func lastDay(d time.Time) time.Time { return day(d.Year(), d.Month()+1, 0) }

// bankHoliday returns the name of the holiday when the Federal Reserve Banks
// are closed on d (they make no direct deposits then), or "": the eleven
// federal holidays; one on a Sunday is kept the next Monday, one on a Saturday
// is not moved (the banks open the Friday before). Source: Federal Reserve
// Board, Holidays Observed (K.8).
func bankHoliday(d time.Time) string {
	y := d.Year()
	same := func(h time.Time) bool { return h.Month() == d.Month() && h.Day() == d.Day() }
	for _, f := range []struct {
		m    time.Month
		d    int
		name string
	}{
		{time.January, 1, "New Year's Day"},
		{time.June, 19, "Juneteenth National Independence Day"},
		{time.July, 4, "Independence Day"},
		{time.November, 11, "Veterans Day"},
		{time.December, 25, "Christmas Day"},
	} {
		h := day(y, f.m, f.d)
		switch h.Weekday() {
		case time.Saturday:
			continue
		case time.Sunday:
			h = h.AddDate(0, 0, 1)
		}
		if same(h) {
			return f.name
		}
	}
	// nth weekday of a month; n = -1 is the last one.
	nth := func(m time.Month, wd time.Weekday, n int) time.Time {
		if n > 0 {
			first := day(y, m, 1)
			return first.AddDate(0, 0, (int(wd)-int(first.Weekday())+7)%7+7*(n-1))
		}
		last := day(y, m+1, 0)
		return last.AddDate(0, 0, -((int(last.Weekday()) - int(wd) + 7) % 7))
	}
	for _, h := range []struct {
		at   time.Time
		name string
	}{
		{nth(time.January, time.Monday, 3), "Birthday of Martin Luther King, Jr."},
		{nth(time.February, time.Monday, 3), "Washington's Birthday"},
		{nth(time.May, time.Monday, -1), "Memorial Day"},
		{nth(time.September, time.Monday, 1), "Labor Day"},
		{nth(time.October, time.Monday, 2), "Columbus Day"},
		{nth(time.November, time.Thursday, 4), "Thanksgiving Day"},
	} {
		if same(h.at) {
			return h.name
		}
	}
	return ""
}

func businessDay(d time.Time) bool {
	wd := d.Weekday()
	return wd != time.Saturday && wd != time.Sunday && bankHoliday(d) == ""
}

// onOrBefore returns d, or the last business day before it.

// dayWords says why no pay comes on a day: "New Year's Day" or "a Saturday".
func dayWords(d time.Time) string {
	if h := bankHoliday(d); h != "" {
		return h
	}
	return "a " + d.Weekday().String()
}

func onOrBefore(d time.Time) time.Time {
	for !businessDay(d) {
		d = d.AddDate(0, 0, -1)
	}
	return d
}

// payCalendar holds the paychecks of the stub's year.
type payCalendar struct {
	soFar int         // paychecks paid in the year through the stub, the stub's included
	first time.Time   // the first paycheck of the year (pay date)
	stub  time.Time   // the stub's scheduled pay day
	left  []time.Time // pay dates left in the year
	// monthDay is the monthly pay day (31 means the last day of the month).
	monthDay int
	// days are the twice-a-month pay days (31 means the last day of the
	// month); daysKnown says the person gave them.
	days      [2]int
	daysKnown bool
	// started is the job's first pay date this year when it started during the
	// year (zero when it ran all year).
	started time.Time
	// newYearIn: the first paycheck of next year is due on a weekend or a
	// holiday at the start of January and would be paid in December if the
	// employer pays early (the scheduled date). newYearOut: the same for the
	// first paycheck of this year, which may have been paid last December.
	newYearIn, newYearOut *time.Time
	early                 bool
}

// calendarOptions are what the person told about the pay dates beyond the
// stub's own date.
type calendarOptions struct {
	early bool      // Input.PaidEarlyAtNewYear
	start time.Time // the job's first pay date this year (zero: the job ran all year)
	days  [2]int    // twice-a-month pay days, the earlier first (zero: the 15th and the last day)
}

// buildCalendar works out the paychecks of the pay date's year for a job that
// ran all year, paid twice a month on the 15th and the last day.
func buildCalendar(pay time.Time, freq string, early bool) payCalendar {
	return buildCalendarWith(pay, freq, calendarOptions{early: early})
}

// semimonthlyDay is a twice-a-month pay day in a month (31 and any day past
// the month's end mean its last day).
func semimonthlyDay(m time.Time, d int) time.Time {
	return day(m.Year(), m.Month(), min(d, lastDay(m).Day()))
}

// buildCalendarWith works out the paychecks of the pay date's year.
func buildCalendarWith(pay time.Time, freq string, opt calendarOptions) payCalendar {
	year := pay.Year()
	lo, hi := day(year-1, time.December, 1), day(year+1, time.January, 31)
	c := payCalendar{early: opt.early, started: opt.start, days: [2]int{15, 31}}
	if opt.days[0] > 0 && opt.days[1] > opt.days[0] {
		c.days, c.daysKnown = opt.days, true
	}
	var sched []time.Time
	switch freq {
	case Weekly, Biweekly:
		step := 7
		if freq == Biweekly {
			step = 14
		}
		start := pay
		for start.AddDate(0, 0, -step).After(lo) {
			start = start.AddDate(0, 0, -step)
		}
		for d := start; !d.After(hi); d = d.AddDate(0, 0, step) {
			sched = append(sched, d)
		}
		c.stub = pay
	case Semimonthly:
		for m := day(year-1, time.December, 1); !m.After(hi); m = m.AddDate(0, 1, 0) {
			sched = append(sched, semimonthlyDay(m, c.days[0]), semimonthlyDay(m, c.days[1]))
		}
		// A stub paid a few days early still belongs to the pay day it was
		// paid for: the first scheduled pay day on or after its date.
		c.stub = semimonthlyDay(pay, c.days[1])
		for _, s := range sched {
			if !s.Before(pay) {
				c.stub = s
				break
			}
		}
	case Monthly:
		c.monthDay = pay.Day()
		if pay.Equal(onOrBefore(lastDay(pay))) {
			c.monthDay = 31
		}
		at := func(m time.Time) time.Time { return day(m.Year(), m.Month(), min(c.monthDay, lastDay(m).Day())) }
		for m := day(year-1, time.December, 1); !m.After(hi); m = m.AddDate(0, 1, 0) {
			sched = append(sched, at(m))
		}
		c.stub = at(pay)
	}
	for _, s := range sched {
		paid := onOrBefore(s)
		crosses := paid.Year() != s.Year()
		if crosses {
			v := s
			switch s.Year() {
			case year + 1:
				if c.newYearIn == nil {
					c.newYearIn = &v
				}
			case year:
				c.newYearOut = &v
			}
			if !opt.early {
				paid = s
			}
		}
		if paid.Year() != year {
			continue
		}
		if !c.started.IsZero() && paid.Before(c.started) {
			// the job hadn't started yet: no paycheck that day
			continue
		}
		if c.first.IsZero() {
			c.first = paid
		}
		if !s.After(c.stub) {
			c.soFar++
		} else {
			c.left = append(c.left, paid)
		}
	}
	c.soFar = max(c.soFar, 1)
	return c
}

// countWords explains how the paychecks were counted, in one or two sentences.
func (c payCalendar) countWords(pay time.Time, freq string, periods int) string {
	year := pay.Year()
	var s string
	switch freq {
	case Weekly, Biweekly:
		whose := "the first paycheck"
		if !c.started.IsZero() {
			whose = "the job's first paycheck"
		}
		s = fmt.Sprintf("Counting back %s from the pay stub dated %s, %s of %d was on %s, so this stub is paycheck %d of the year.",
			frequencyWords(freq), longDate(pay), whose, year, shortDate(c.first), c.soFar)
	case Semimonthly:
		if c.daysKnown {
			s = fmt.Sprintf("Pay twice a month is counted on %s of each month, so the pay stub dated %s is paycheck %d of the year.",
				semimonthlyWords(c.days), longDate(pay), c.soFar)
		} else {
			s = fmt.Sprintf("Pay twice a month is counted on the 15th and the last day of each month, because the pay days aren't known, so the pay stub dated %s is paycheck %d of the year. If payday falls on other days, type the paychecks so far and left from the pay stub.",
				longDate(pay), c.soFar)
		}
	case Monthly:
		when := "on the last day of each month"
		if c.monthDay != 31 {
			when = fmt.Sprintf("on day %d of each month", c.monthDay)
		}
		s = fmt.Sprintf("Monthly pay is counted %s, so the pay stub dated %s is paycheck %d of the year.", when, longDate(pay), c.soFar)
	}
	if !c.started.IsZero() && freq != Weekly && freq != Biweekly {
		s += fmt.Sprintf(" The job's first paycheck of %d was on %s, so the paydays before it don't count.", year, shortDate(c.first))
	}
	if len(c.left) == 0 {
		return s + fmt.Sprintf(" No paychecks are left in %d.", year)
	}
	dates := make([]string, len(c.left))
	for i, d := range c.left {
		dates[i] = shortDate(d)
	}
	verb := "are"
	if len(c.left) == 1 {
		verb = "is"
	}
	s += fmt.Sprintf(" %s %s left: %s.", plural(len(c.left), "paycheck"), verb, listWords(dates))
	if total := c.soFar + len(c.left); total > periods {
		s += fmt.Sprintf(" This year has %d paydays; withholding still counts %d pay periods a year (Publication 15-T, Table 3).", total, periods)
	}
	return s
}

// notes are the cautions about paychecks near New Year's Day.
func (c payCalendar) notes(year int) []string {
	var out []string
	if s := c.newYearIn; s != nil {
		paid := onOrBefore(*s)
		if c.early {
			out = append(out, fmt.Sprintf("The paycheck due %s (%s) is counted in %d because the employer pays it early, on %s.",
				longDate(*s), dayWords(*s), year, longDate(paid)))
		} else {
			after := "The next paycheck"
			if n := len(c.left); n > 0 {
				after = "The paycheck after " + shortDate(c.left[n-1])
			}
			out = append(out, fmt.Sprintf("%s is due %s, %s. Some employers pay it early, on %s; then it belongs to %d and adds one more paycheck to this W-2. Ask payroll.",
				after, longDate(*s), dayWords(*s), longDate(paid), year))
		}
	}
	if s := c.newYearOut; s != nil {
		paid := onOrBefore(*s)
		if c.early {
			out = append(out, fmt.Sprintf("The paycheck due %s (%s) was paid early, on %s, so it belongs to %d and isn't counted here.",
				longDate(*s), dayWords(*s), longDate(paid), year-1))
		} else {
			out = append(out, fmt.Sprintf("The first paycheck of %d was due %s, %s. If the employer paid it early, on %s, it belongs to %d and one fewer paycheck has been paid this year.",
				year, longDate(*s), dayWords(*s), longDate(paid), year-1))
		}
	}
	return out
}

// semimonthlyWords names twice-a-month pay days: "the 1st and the 15th",
// "the 15th and the last day".
func semimonthlyWords(days [2]int) string {
	name := func(d int) string {
		if d >= 31 {
			return "the last day"
		}
		suffix := "th"
		switch {
		case d%100 >= 11 && d%100 <= 13:
		case d%10 == 1:
			suffix = "st"
		case d%10 == 2:
			suffix = "nd"
		case d%10 == 3:
			suffix = "rd"
		}
		return fmt.Sprintf("the %d%s", d, suffix)
	}
	return name(days[0]) + " and " + name(days[1])
}

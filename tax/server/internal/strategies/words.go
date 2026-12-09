package strategies

import (
	"strconv"
	"strings"
	"time"
)

// Word helpers shared by every strategy file (final-ux 1.3: "Refund $1,668",
// "Saves $3,190 in tax", "Costs $4,400 in 2026", dates with the days left).

// Num writes whole dollars with thousands separators: 14500 -> "14,500"; a
// negative amount keeps a minus sign (−).
func Num(d int64) string {
	neg := d < 0
	if neg {
		d = -d
	}
	s := strconv.FormatInt(d, 10)
	var b strings.Builder
	for i, ch := range s {
		if i > 0 && (len(s)-i)%3 == 0 {
			b.WriteByte(',')
		}
		b.WriteRune(ch)
	}
	if neg {
		return "−" + b.String()
	}
	return b.String()
}

// Money writes "$3,190" (never a sign: the words say "saves" or "costs").
func Money(d int64) string {
	if d < 0 {
		d = -d
	}
	return "$" + Num(d)
}

// Signed writes "+$1,998", "−$3,190" or "$0".
func Signed(d int64) string {
	switch {
	case d < 0:
		return "−" + Money(-d)
	case d > 0:
		return "+" + Money(d)
	}
	return "$0"
}

// CentsMoney writes cents as dollars, with the cents only when there are
// any: 362500 -> "$3,625", 362525 -> "$3,625.25".
func CentsMoney(c int64) string {
	neg := c < 0
	if neg {
		c = -c
	}
	s := "$" + Num(c/100)
	if r := c % 100; r != 0 {
		s += "." + strconv.FormatInt(100+r, 10)[1:]
	}
	if neg {
		return "−" + s
	}
	return s
}

// Dollars rounds cents to whole dollars, half away from zero.
func Dollars(c int64) int64 {
	if c >= 0 {
		return (c + 50) / 100
	}
	return -((-c + 50) / 100)
}

// SavesWords is a card's headline: "Saves $3,190 in tax", "Costs $4,400 in
// 2026", or "No change in tax" (taxChange: negative is less tax).
func SavesWords(taxChange int64, year int) string {
	switch {
	case taxChange < 0:
		return "Saves " + Money(-taxChange) + " in tax"
	case taxChange > 0:
		return "Costs " + Money(taxChange) + " in " + strconv.Itoa(year)
	}
	return "No change in tax"
}

// DateWords writes "Nov 6, 2026"; ShortDate writes "Nov 6".
func DateWords(t time.Time) string { return t.Format("Jan 2, 2006") }

// ShortDate writes "Nov 6".
func ShortDate(t time.Time) string { return t.Format("Jan 2") }

// ParseDate reads YYYY-MM-DD in local time (zero when empty or invalid).
func ParseDate(s string) time.Time {
	t, err := time.ParseInLocation(time.DateOnly, s, time.Local)
	if err != nil {
		return time.Time{}
	}
	return t
}

// Day is a local calendar day.
func Day(y int, m time.Month, d int) time.Time { return time.Date(y, m, d, 0, 0, 0, 0, time.Local) }

// DaysBetween counts calendar days from a to b (negative when b is earlier),
// whatever the clock times and daylight saving changes.
func DaysBetween(a, b time.Time) int {
	ua := time.Date(a.Year(), a.Month(), a.Day(), 0, 0, 0, 0, time.UTC)
	ub := time.Date(b.Year(), b.Month(), b.Day(), 0, 0, 0, 0, time.UTC)
	return int(ub.Sub(ua).Hours() / 24)
}

// DaysLeftWords writes "5 days left", "1 day left", "today is the last day".
func DaysLeftWords(n int) string {
	switch {
	case n == 0:
		return "today is the last day"
	case n == 1:
		return "1 day left"
	case n > 1:
		return strconv.Itoa(n) + " days left"
	}
	return "passed"
}

// Plural writes "1 paycheck" or "4 paychecks".
func Plural(n int, one, many string) string {
	if n == 1 {
		return "1 " + one
	}
	return strconv.Itoa(n) + " " + many
}

// EachOfLast writes "each of Harold's last 4 paychecks", or "Harold's last
// paycheck" when only one is left.
func EachOfLast(whose string, n int) string {
	if n == 1 {
		return whose + " last paycheck"
	}
	return "each of " + whose + " last " + Plural(n, "paycheck", "paychecks")
}

// JoinWords joins "a", "b" and "c".
func JoinWords(ws []string) string {
	switch len(ws) {
	case 0:
		return ""
	case 1:
		return ws[0]
	}
	return strings.Join(ws[:len(ws)-1], ", ") + " and " + ws[len(ws)-1]
}

// CapFirst capitalizes the first letter ("you" -> "You").
func CapFirst(s string) string {
	if s == "" {
		return s
	}
	return strings.ToUpper(s[:1]) + s[1:]
}

// RateWords writes a rate in hundredths as "22%" or "3.8%".
func RateWords(f float64) string {
	p := f * 100
	if p == float64(int64(p)) {
		return strconv.FormatInt(int64(p), 10) + "%"
	}
	return strconv.FormatFloat(p, 'f', 1, 64) + "%"
}

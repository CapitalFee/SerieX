package printing

import (
	"strconv"
	"strings"
	"time"
)

// num writes whole dollars with thousands separators: 247600 -> "247,600"; a
// loss gets a minus sign.
func num(d int64) string {
	neg := d < 0
	if neg {
		d = -d
	}
	s := strconv.FormatInt(d, 10)
	var b strings.Builder
	if neg {
		b.WriteString("−")
	}
	pre := len(s) % 3
	if pre > 0 {
		b.WriteString(s[:pre])
	}
	for i := pre; i < len(s); i += 3 {
		if i > 0 {
			b.WriteByte(',')
		}
		b.WriteString(s[i : i+3])
	}
	return b.String()
}

// money writes "$1,668" (never a sign: the words around it say refund or owe).
func money(d int64) string {
	if d < 0 {
		d = -d
	}
	return "$" + num(d)
}

// lineAmount writes a form line as the forms print it: "1,668", a loss in
// parentheses "(3,000)".
func lineAmount(d int64) string {
	if d < 0 {
		return "(" + num(-d) + ")"
	}
	return num(d)
}

// signedChange writes a change: "+44", "−200", "0".
func signedChange(d int64) string {
	switch {
	case d > 0:
		return "+" + num(d)
	case d < 0:
		return "−" + num(-d)
	}
	return "0"
}

// centsWords writes cents as dollars and cents: 214388 -> "$2,143.88"; a
// negative amount "($2,143.88)".
func centsWords(c int64) string {
	neg := c < 0
	if neg {
		c = -c
	}
	s := "$" + num(c/100) + "." + strconv.FormatInt(100+c%100, 10)[1:]
	if neg {
		return "(" + s + ")"
	}
	return s
}

// dollarsOf rounds cents to whole dollars, half away from zero.
func dollarsOf(c int64) int64 {
	if c >= 0 {
		return (c + 50) / 100
	}
	return -((-c + 50) / 100)
}

// dateWords writes "Nov 1, 2026".
func dateWords(t time.Time) string { return t.Format("Jan 2, 2006") }

// shortDateWords writes "Nov 1" (no year).
func shortDateWords(t time.Time) string { return t.Format("Jan 2") }

// day reads YYYY-MM-DD in local time (zero when empty or invalid).
func day(s string) time.Time {
	t, err := time.ParseInLocation(time.DateOnly, s, time.Local)
	if err != nil {
		return time.Time{}
	}
	return t
}

// dayOf is the calendar day of t, as written in t's own location (a due
// date of the filing package is a UTC date, today is a local one), at
// midnight UTC so that days count without daylight saving changes.
func dayOf(t time.Time) time.Time {
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC)
}

// daysLeft counts whole days from today to d (negative when past).
func daysLeft(today, d time.Time) int {
	return int(dayOf(d).Sub(dayOf(today)).Hours() / 24)
}

// daysLeftWords writes "Dec 31, 2026 · 60 days left", "Dec 31, 2026 · today"
// or "Dec 31, 2026 · passed".
func daysLeftWords(today, d time.Time) string {
	n := daysLeft(today, d)
	switch {
	case n > 1:
		return dateWords(d) + " · " + strconv.Itoa(n) + " days left"
	case n == 1:
		return dateWords(d) + " · 1 day left"
	case n == 0:
		return dateWords(d) + " · today"
	}
	return dateWords(d) + " · passed"
}

// plural writes "1 page" or "3 pages".
func plural(n int, one, many string) string {
	if n == 1 {
		return "1 " + one
	}
	return strconv.Itoa(n) + " " + many
}

// joinAnd joins "a", "b" and "c" as "a, b and c".
func joinAnd(ws []string) string {
	switch len(ws) {
	case 0:
		return ""
	case 1:
		return ws[0]
	}
	return strings.Join(ws[:len(ws)-1], ", ") + " and " + ws[len(ws)-1]
}

// possessive writes "Harold's" ("Chris'" stays "Chris's", as the design writes names).
func possessive(name string) string { return name + "'s" }

// lowerFirst lowers a leading article, keeping names as they are.
func lowerFirst(s string) string {
	for _, art := range []string{"The ", "A ", "An "} {
		if strings.HasPrefix(s, art) {
			return strings.ToLower(art[:1]) + s[1:]
		}
	}
	return s
}

// upperFirst raises the first letter.
func upperFirst(s string) string {
	if s == "" {
		return s
	}
	r := []rune(s)
	if r[0] >= 'a' && r[0] <= 'z' {
		r[0] -= 'a' - 'A'
	}
	return string(r)
}

// notTaxAdvice is printed on SerieX's own pages.
const notTaxAdvice = "Not tax advice. SerieX Tax does the math from what you entered and fills the official IRS forms; " +
	"you are responsible for the return you file."

// noEfile is said in the Print and file step and on the first page of Your copy.
const noEfile = "SerieX doesn't file electronically. Mail the printed return, or copy these numbers into a filing service."

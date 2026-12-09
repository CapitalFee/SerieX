package withholding

import (
	"strconv"
	"strings"
	"time"
)

// divRound returns n / d rounded to the nearest integer, halves away from
// zero (d > 0).
func divRound(n, d int64) int64 {
	if n >= 0 {
		return (2*n + d) / (2 * d)
	}
	return -((-2*n + d) / (2 * d))
}

// mulDiv returns a x b / d rounded half away from zero (d > 0).
func mulDiv(a, b, d int64) int64 { return divRound(a*b, d) }

// pct returns cents times a rate in hundredths of a percent, rounded to the
// cent (6.2% of $6,230.77 is $386.31).
func pct(cents, rate int64) int64 { return mulDiv(cents, rate, 10000) }

func abs64(v int64) int64 {
	if v < 0 {
		return -v
	}
	return v
}

func clamp(v, lo, hi int64) int64 {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

// money formats cents as "$6,230.77" ("-$35.15" when negative).
func money(c int64) string {
	sign := ""
	if c < 0 {
		sign = "-"
		c = -c
	}
	return sign + "$" + groupThousands(c/100) + "." + twoDigits(c%100)
}

// wholeMoney formats cents as whole dollars, "$184,500" (amounts that have
// cents keep them).
func wholeMoney(c int64) string {
	if c%100 != 0 {
		return money(c)
	}
	sign := ""
	if c < 0 {
		sign = "-"
		c = -c
	}
	return sign + "$" + groupThousands(c/100)
}

func groupThousands(n int64) string {
	s := strconv.FormatInt(n, 10)
	var b strings.Builder
	for i, ch := range s {
		if i > 0 && (len(s)-i)%3 == 0 {
			b.WriteByte(',')
		}
		b.WriteRune(ch)
	}
	return b.String()
}

func twoDigits(n int64) string {
	if n < 10 {
		return "0" + strconv.FormatInt(n, 10)
	}
	return strconv.FormatInt(n, 10)
}

// rate formats hundredths of a percent: 620 is "6.2%", 145 "1.45%", 2200 "22%".
func rate(r int64) string {
	s := strconv.FormatInt(r/100, 10)
	if f := r % 100; f != 0 {
		s += "." + strings.TrimRight(twoDigits(f), "0")
	}
	return s + "%"
}

const dateLayout = "2006-01-02"

// shortDate is "Nov 6"; longDate is "Nov 6, 2026".
func shortDate(d time.Time) string { return d.Format("Jan 2") }
func longDate(d time.Time) string  { return d.Format("Jan 2, 2006") }

// listWords joins words as "a, b and c".
func listWords(items []string) string {
	switch len(items) {
	case 0:
		return ""
	case 1:
		return items[0]
	}
	return strings.Join(items[:len(items)-1], ", ") + " and " + items[len(items)-1]
}

// plural returns "1 paycheck" or "4 paychecks".
func plural(n int, word string) string {
	if n == 1 {
		return "1 " + word
	}
	return strconv.Itoa(n) + " " + word + "s"
}

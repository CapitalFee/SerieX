package engine

import (
	"strconv"
	"strings"
	"time"
)

// num writes whole dollars with thousands separators: 247600 -> "247,600";
// a loss keeps its minus sign.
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
		if b.Len() > 0 && !(neg && b.Len() == len("−")) {
			b.WriteByte(',')
		}
		b.WriteString(s[i : i+3])
	}
	return b.String()
}

// money writes "$1,668" (never a minus sign: callers say "refund" or "owe").
func money(d int64) string {
	if d < 0 {
		d = -d
	}
	return "$" + num(d)
}

// signedMoney writes "+$1,998" or "−$3,190".
func signedMoney(d int64) string {
	if d < 0 {
		return "−" + money(-d)
	}
	return "+" + money(d)
}

// centsWords writes cents as dollars with cents: 214388 -> "2,143.88".
func centsWords(c int64) string {
	neg := c < 0
	if neg {
		c = -c
	}
	s := num(c/100) + "." + strconv.FormatInt(100+c%100, 10)[1:]
	if neg {
		return "−" + s
	}
	return s
}

// roundDollars rounds cents to whole dollars, half away from zero, as the
// forms do (only line totals are rounded).
func roundDollars(c int64) int64 {
	if c >= 0 {
		return (c + 50) / 100
	}
	return -((-c + 50) / 100)
}

// dateWords writes "Nov 1, 2026".
func dateWords(t time.Time) string {
	return t.Format("Jan 2, 2006")
}

// parseDate reads YYYY-MM-DD (zero time when empty or invalid).
func parseDate(s string) time.Time {
	t, err := time.ParseInLocation(time.DateOnly, s, time.Local)
	if err != nil {
		return time.Time{}
	}
	return t
}

// percentWords writes a share as "12.5%".
func percentWords(f float64) string {
	return strconv.FormatFloat(f*100, 'f', 1, 64) + "%"
}

// rateWords writes a rate as "22%" (or "3.8%").
func rateWords(f float64) string {
	p := f * 100
	if p == float64(int64(p)) {
		return strconv.FormatInt(int64(p), 10) + "%"
	}
	return strconv.FormatFloat(p, 'f', 1, 64) + "%"
}

// joinWords joins "a", "b" and "c" as "a, b and c".
func joinWords(ws []string) string {
	switch len(ws) {
	case 0:
		return ""
	case 1:
		return ws[0]
	}
	return strings.Join(ws[:len(ws)-1], ", ") + " and " + ws[len(ws)-1]
}

// listWords joins with commas only: "wages, interest, dividends".
func listWords(ws []string) string { return strings.Join(ws, ", ") }

// plural writes "1 question" or "2 questions".
func plural(n int, one, many string) string {
	if n == 1 {
		return "1 " + one
	}
	return strconv.Itoa(n) + " " + many
}

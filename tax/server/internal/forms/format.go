package forms

import (
	"regexp"
	"strconv"
	"strings"
)

// reEIN is an employer identification number as written: two digits, a dash, seven digits.
var reEIN = regexp.MustCompile(`^\d{2}-\d{7}$`)

// formatAmount writes whole dollars the way the box wants them: thousands separated by commas,
// a negative amount in parentheses ("(1,234)", as the IRS instructions direct), with a minus sign
// where the instructions for the line say so, and without any sign where the form prints the
// parentheses around the box.
func formatAmount(v int64, f *Field) string {
	neg := v < 0
	s := groupThousands(absUint(v))
	switch {
	case !neg, f.PrintedParens:
		return s
	case f.Minus:
		return "-" + s
	}
	return "(" + s + ")"
}

// formatCount writes a whole number without separators (counts, years, digit boxes).
func formatCount(v int64) string { return strconv.FormatInt(v, 10) }

func absUint(v int64) uint64 {
	if v < 0 {
		return uint64(-(v + 1)) + 1 // also right for the smallest int64
	}
	return uint64(v)
}

func groupThousands(u uint64) string {
	s := strconv.FormatUint(u, 10)
	if len(s) <= 3 {
		return s
	}
	var b strings.Builder
	head := len(s) % 3
	if head > 0 {
		b.WriteString(s[:head])
	}
	for i := head; i < len(s); i += 3 {
		if b.Len() > 0 {
			b.WriteByte(',')
		}
		b.WriteString(s[i : i+3])
	}
	return b.String()
}

// formatText prepares text for a box: Social Security numbers get the shape the box needs
// (123456789 in a comb box with one cell per digit, 123-45-6789 in a plain box), and comb boxes
// drop spaces and dashes because the form prints its own separators. Other text prints as given.
func formatText(v string, f *Field) string {
	v = strings.TrimSpace(v)
	// Some boxes take a Social Security number or an employer identification number (Form 2441
	// line 1c, "SSN or EIN"): an EIN keeps its own shape, 12-3456789.
	if f.Kind == KindSSN && reEIN.MatchString(v) {
		if f.Comb {
			return digitsOnly(v)
		}
		return v
	}
	if f.Kind == KindSSN {
		if digits := digitsOnly(v); len(digits) == 9 && len(digits) == len(strings.NewReplacer("-", "", " ", "").Replace(v)) {
			if f.Comb {
				return digits
			}
			if f.MaxLen == 0 || f.MaxLen >= 11 {
				return digits[:3] + "-" + digits[3:5] + "-" + digits[5:]
			}
			return digits
		}
	}
	if f.Comb && (f.Kind == KindSSN || f.Kind == KindDigits) {
		return strings.NewReplacer("-", "", " ", "").Replace(v)
	}
	if f.Comb {
		return strings.ReplaceAll(v, " ", "")
	}
	return v
}

func digitsOnly(s string) string {
	var b strings.Builder
	for _, r := range s {
		if r >= '0' && r <= '9' {
			b.WriteRune(r)
		}
	}
	return b.String()
}

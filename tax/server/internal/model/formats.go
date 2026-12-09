package model

import (
	"regexp"
	"strconv"
	"time"
	"unicode/utf8"
)

var (
	reZIP     = regexp.MustCompile(`^\d{5}(-\d{4})?$`)
	reEIN     = regexp.MustCompile(`^\d{2}-?\d{7}$`)
	reSSN     = regexp.MustCompile(`^\d{3}-?\d{2}-?\d{4}$`)
	reAccount = regexp.MustCompile(`^[A-Za-z0-9-]{1,17}$`)
	rePIN5    = regexp.MustCompile(`^\d{5}$`)
	reIPPIN   = regexp.MustCompile(`^\d{6}$`)
	rePhone   = regexp.MustCompile(`^[0-9+().\- ]{7,25}$`)
	reEmail   = regexp.MustCompile(`^[^\s@]+@[^\s@]+\.[^\s@]+$`)
	reVIN     = regexp.MustCompile(`^[A-HJ-NPR-Za-hj-npr-z0-9]{17}$`)
	reNAICS   = regexp.MustCompile(`^\d{6}$`)
	reMCC     = regexp.MustCompile(`^\d{4}$`)
	reTTOC    = regexp.MustCompile(`^\d{3}$`)
	reID      = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,31}$`)
	reMapKey  = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.:-]{0,99}$`)
	reType    = regexp.MustCompile(`^[a-z][A-Za-z0-9]{0,47}$`)
)

// validDate reports whether s is a real date written YYYY-MM-DD between 1900 and 2100.
func validDate(s string) bool {
	t, err := time.Parse(dateLayout, s)
	return err == nil && t.Year() >= 1900 && t.Year() <= 2100
}

func parseDate(s string) (time.Time, bool) {
	t, err := time.Parse(dateLayout, s)
	return t, err == nil
}

// plainText reports whether s is text: valid UTF-8 without control
// characters (tabs allowed; line breaks only when multiline).
func plainText(s string, multiline bool) bool {
	if !utf8.ValidString(s) {
		return false
	}
	for _, r := range s {
		if r == '\t' || (multiline && (r == '\n' || r == '\r')) {
			continue
		}
		if r < 0x20 || r == 0x7f {
			return false
		}
	}
	return true
}

func allZero(s string) bool {
	d := Digits(s)
	for _, r := range d {
		if r != '0' {
			return false
		}
	}
	return true
}

// numberKind tells what a 9-digit taxpayer number can be: "ssn", "itin" or
// "atin", or "" when it cannot be any of them. Social Security numbers never
// start with 000, 666 or 9, and never have group 00 or serial 0000. IRS
// numbers start with 9: ATINs have 93 as the fourth and fifth digits, ITINs
// 50-65, 70-88, 90-92 or 94-99.
func numberKind(d string) string {
	if len(d) != 9 {
		return ""
	}
	if d[0] == '9' {
		mid, _ := strconv.Atoi(d[3:5])
		switch {
		case mid == 93:
			return "atin"
		case (mid >= 50 && mid <= 65) || (mid >= 70 && mid <= 88) || (mid >= 90 && mid <= 92) || mid >= 94:
			return "itin"
		}
		return ""
	}
	if d[0:3] == "000" || d[0:3] == "666" || d[3:5] == "00" || d[5:] == "0000" {
		return ""
	}
	return "ssn"
}

// routingProblem explains what is wrong with a refund routing number ("" when
// it is fine). Form 1040 line 35b: nine digits starting with 01 to 12 or 21
// to 32; the last digit is the ABA check digit.
func routingProblem(s string) string {
	if len(s) != 9 || Digits(s) != s {
		return "The routing number must be 9 digits."
	}
	p, _ := strconv.Atoi(s[:2])
	if !((p >= 1 && p <= 12) || (p >= 21 && p <= 32)) {
		return "A routing number for a refund starts with 01 to 12 or 21 to 32. Please check it."
	}
	w := [9]int{3, 7, 1, 3, 7, 1, 3, 7, 1}
	sum := 0
	for i := 0; i < 9; i++ {
		sum += int(s[i]-'0') * w[i]
	}
	if sum%10 != 0 {
		return "The routing number doesn't pass the banks' check-digit test. Please check it."
	}
	return ""
}

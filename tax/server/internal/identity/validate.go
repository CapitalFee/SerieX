package identity

import (
	"regexp"
	"strings"
)

// FieldError is a refused value. Message says in plain words what is wrong,
// for the screens, and never repeats the value. Field is the path of the
// value in a Record ("numbers.spouse", "bank.routing", "pins.taxpayer"); it
// is empty when a Check function looked at a lone value.
type FieldError struct {
	Field   string
	Message string
}

func (e *FieldError) Error() string { return e.Message }

// ValidationField returns the path of the refused value (the HTTP layer
// answers it as "field", as for the model's errors).
func (e *FieldError) ValidationField() string { return e.Field }

func refuse(msg string) *FieldError { return &FieldError{Message: msg} }

// at returns err (a *FieldError from a Check function) with its field set.
func at(field string, err error) error {
	if fe, ok := err.(*FieldError); ok {
		return &FieldError{Field: field, Message: fe.Message}
	}
	return err
}

// Kinds of taxpayer identification numbers. All three have 9 digits and go in
// the "Social security number" boxes of the forms.
const (
	KindSSN  = "ssn"  // Social Security number, from the Social Security Administration
	KindITIN = "itin" // individual taxpayer identification number, from the IRS
	KindATIN = "atin" // adoption taxpayer identification number, from the IRS, for a child placed for adoption
)

// Types of refund account (Form 1040 line 35c).
const (
	Checking = "checking"
	Savings  = "savings"
)

// reTIN is a 9-digit number typed plainly, as 123-45-6789 or as 123 45 6789.
var reTIN = regexp.MustCompile(`^[0-9]{3}[- ]?[0-9]{2}[- ]?[0-9]{4}$`)

// tinDigits returns the 9 digits of a taxpayer number, or "" when s is not
// written as one.
func tinDigits(s string) string {
	s = strings.TrimSpace(s)
	if !reTIN.MatchString(s) {
		return ""
	}
	return strings.NewReplacer("-", "", " ", "").Replace(s)
}

// group returns the 4th and 5th digits of a 9-digit number.
func group(d string) int { return int(d[3]-'0')*10 + int(d[4]-'0') }

// ssnProblem explains what is wrong with the 9 digits of a Social Security
// number ("" when nothing is). The Social Security Administration never
// assigns area numbers (the first 3 digits) 000, 666 or 900 to 999, group
// number (digits 4 and 5) 00 or serial number (the last 4 digits) 0000:
// "Social Security Number Randomization", questions on area numbers and on
// group and serial numbers, https://www.ssa.gov/employer/randomizationfaqs.html.
func ssnProblem(d string) string {
	switch {
	case d[0] == '9':
		return "A Social Security number never starts with 9. Numbers that start with 9 come from the IRS. Please check it."
	case d[:3] == "000" || d[:3] == "666":
		return "A Social Security number never starts with 000 or 666. Please check it."
	case d[3:5] == "00":
		return "A Social Security number never has 00 as its 4th and 5th digits. Please check it."
	case d[5:] == "0000":
		return "A Social Security number never ends in 0000. Please check it."
	}
	return ""
}

// itinGroup reports whether the 4th and 5th digits of a number that starts
// with 9 are those of an ITIN. An ITIN has nine digits, begins with 9, and has
// 50 to 65, 70 to 88, 90 to 92 or 94 to 99 as its fourth and fifth digits
// (IRS Publication 1915, Rev. 12-2025, page 5, "What is an ITIN?",
// https://www.irs.gov/pub/irs-pdf/p1915.pdf).
func itinGroup(g int) bool {
	return (g >= 50 && g <= 65) || (g >= 70 && g <= 88) || (g >= 90 && g <= 92) || (g >= 94 && g <= 99)
}

// atinGroup is the 4th and 5th digits of every ATIN: an ATIN begins with 9
// and its fourth and fifth digits are always 93 (Internal Revenue Manual
// 3.13.40.2.1, "Characteristics of the ATIN",
// https://www.irs.gov/irm/part3/irm_03-013-040).
const atinGroup = 93

const (
	msgITIN = "An individual taxpayer identification number (ITIN) starts with 9 and has 50 to 65, 70 to 88, 90 to 92 or 94 to 99 as its 4th and 5th digits. Please check it."
	msgATIN = "An adoption taxpayer identification number (ATIN) starts with 9 and has 93 as its 4th and 5th digits. Please check it."
)

// CheckSSN checks a Social Security number and returns its 9 digits. It
// accepts 123456789, 123-45-6789 and 123 45 6789.
func CheckSSN(s string) (string, error) {
	d := tinDigits(s)
	if d == "" {
		return "", refuse("A Social Security number has 9 digits, written like 123-45-6789.")
	}
	if p := ssnProblem(d); p != "" {
		return "", refuse(p)
	}
	return d, nil
}

// CheckITIN checks an individual taxpayer identification number and returns
// its 9 digits, accepting the same ways of typing it as CheckSSN.
func CheckITIN(s string) (string, error) {
	d := tinDigits(s)
	if d == "" {
		return "", refuse("An individual taxpayer identification number (ITIN) has 9 digits, written like 9XX-XX-XXXX.")
	}
	if d[0] != '9' || !itinGroup(group(d)) {
		return "", refuse(msgITIN)
	}
	return d, nil
}

// CheckATIN checks an adoption taxpayer identification number and returns
// its 9 digits, accepting the same ways of typing it as CheckSSN.
func CheckATIN(s string) (string, error) {
	d := tinDigits(s)
	if d == "" {
		return "", refuse("An adoption taxpayer identification number (ATIN) has 9 digits, written like 9XX-93-XXXX.")
	}
	if d[0] != '9' || group(d) != atinGroup {
		return "", refuse(msgATIN)
	}
	return d, nil
}

// CheckTaxpayerNumber checks the number of a person on the return, which may
// be a Social Security number, an ITIN or an ATIN, and returns its 9 digits
// and its kind (KindSSN, KindITIN or KindATIN). Numbers that start with 9 come
// from the IRS; all others must be valid Social Security numbers.
func CheckTaxpayerNumber(s string) (digits, kind string, err error) {
	d := tinDigits(s)
	if d == "" {
		return "", "", refuse("A Social Security number or individual taxpayer identification number (ITIN) has 9 digits, written like 123-45-6789.")
	}
	if d[0] == '9' {
		switch g := group(d); {
		case itinGroup(g):
			return d, KindITIN, nil
		case g == atinGroup:
			return d, KindATIN, nil
		}
		return "", "", refuse("A number that starts with 9 comes from the IRS: an individual taxpayer identification number (ITIN) has 50 to 65, 70 to 88, 90 to 92 or 94 to 99 as its 4th and 5th digits, and an adoption taxpayer identification number (ATIN) has 93. Please check it.")
	}
	if p := ssnProblem(d); p != "" {
		return "", "", refuse(p)
	}
	return d, KindSSN, nil
}

func allDigits(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return s != ""
}

func isAlnum(c byte) bool {
	return (c >= '0' && c <= '9') || (c >= 'A' && c <= 'Z') || (c >= 'a' && c <= 'z')
}

// routingWeights are the weights of the banks' check-digit test for routing
// numbers (American Bankers Association routing numbers): 3, 7 and 1 times
// the nine digits in turn must add up to a multiple of 10.
var routingWeights = [9]int{3, 7, 1, 3, 7, 1, 3, 7, 1}

// CheckRouting checks the routing number of the account a refund goes to
// (Form 1040 line 35b) and returns its 9 digits; spaces are left out. "The
// routing number must be nine digits. The first two digits must be 01 through
// 12 or 21 through 32" (2025 Form 1040 instructions, line 35b, page 63), and
// the ninth digit must pass the banks' check-digit test (routingWeights).
func CheckRouting(s string) (string, error) {
	d := strings.ReplaceAll(strings.TrimSpace(s), " ", "")
	if len(d) != 9 || !allDigits(d) {
		return "", refuse("A routing number has 9 digits.")
	}
	if p := int(d[0]-'0')*10 + int(d[1]-'0'); !((p >= 1 && p <= 12) || (p >= 21 && p <= 32)) {
		return "", refuse("A routing number for a refund starts with 01 to 12 or 21 to 32. Please check it with your bank.")
	}
	sum := 0
	for i, w := range routingWeights {
		sum += int(d[i]-'0') * w
	}
	if sum%10 != 0 {
		return "", refuse("This routing number doesn't pass the banks' check-digit test, so a digit may be mistyped. Please check it.")
	}
	return d, nil
}

// maxAccount is the number of boxes for the account number on Form 1040.
const maxAccount = 17

// CheckAccount checks the account number a refund goes to (Form 1040 line
// 35d) and returns it without spaces. It has 1 to 17 letters or digits. The
// IRS also allows hyphens, which take a box each: "The account number can be
// up to 17 characters (both numbers and letters). Include hyphens but omit
// spaces and special symbols" (2025 Form 1040 instructions, line 35d, page 63).
func CheckAccount(s string) (string, error) {
	a := strings.ReplaceAll(strings.TrimSpace(s), " ", "")
	letters := 0
	for i := 0; i < len(a); i++ {
		switch c := a[i]; {
		case isAlnum(c):
			letters++
		case c != '-':
			return "", refuse("An account number can have only letters, digits and hyphens. Please leave out other symbols.")
		}
	}
	if letters == 0 || len(a) > maxAccount {
		return "", refuse("An account number has 1 to 17 letters or digits.")
	}
	return a, nil
}

// CheckAccountType checks the type of the account a refund goes to (Form 1040
// line 35c) and returns Checking or Savings.
func CheckAccountType(s string) (string, error) {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case Checking:
		return Checking, nil
	case Savings:
		return Savings, nil
	}
	return "", refuse("Choose checking or savings.")
}

// CheckPIN checks an identity protection PIN and returns its 6 digits; spaces
// are left out. "You must correctly enter all six numbers of your IP PIN"
// (2025 Form 1040 instructions, "Identity Protection PIN", page 66).
func CheckPIN(s string) (string, error) {
	d := strings.ReplaceAll(strings.TrimSpace(s), " ", "")
	if len(d) != 6 || !allDigits(d) {
		return "", refuse("An identity protection PIN (personal identification number) has 6 digits.")
	}
	return d, nil
}

// rePerson matches person ids as the people section uses them: "taxpayer",
// "spouse" or a dependent's id (lowercase letters, digits and dashes).
var rePerson = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,31}$`)

// reHousehold matches household ids as the household store makes them; they
// are safe as file names.
var reHousehold = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,63}$`)

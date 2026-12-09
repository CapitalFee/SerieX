package identity

import (
	"errors"
	"fmt"
	"strings"
	"testing"
)

// wantRefused checks that err is a *FieldError whose message contains want and
// does not repeat the value that was checked.
func wantRefused(t *testing.T, input string, err error, want string) {
	t.Helper()
	var fe *FieldError
	if !errors.As(err, &fe) {
		t.Errorf("%q: want a refusal containing %q, got %v", input, want, err)
		return
	}
	if !strings.Contains(fe.Message, want) {
		t.Errorf("%q: message %q, want it to contain %q", input, fe.Message, want)
	}
	noValue(t, input, fe.Message)
}

// noValue checks that msg does not contain the value typed (raw or as plain
// digits). Short values are skipped: "1" is part of "1 to 17".
func noValue(t *testing.T, input, msg string) {
	t.Helper()
	for _, v := range []string{strings.TrimSpace(input), digitsOnly(input)} {
		if len(v) >= 5 && strings.Contains(msg, v) {
			t.Errorf("message %q repeats the value %q", msg, input)
		}
	}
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

func TestCheckSSN(t *testing.T) {
	good := map[string]string{
		"123456789":     "123456789",
		"123-45-6789":   "123456789",
		"123 45 6789":   "123456789",
		" 123-45-6789 ": "123456789",
		"123-456789":    "123456789",
		"001-01-0001":   "001010001", // the lowest number allowed in each part
		"665-99-9999":   "665999999",
		"667-01-0001":   "667010001",
		"899-99-9999":   "899999999", // area numbers never used before 2011 are assigned now
		"734-12-3456":   "734123456",
	}
	for in, want := range good {
		got, err := CheckSSN(in)
		if err != nil || got != want {
			t.Errorf("CheckSSN(%q) = %q, %v; want %q", in, got, err, want)
		}
	}
	bad := map[string]string{
		"":             "has 9 digits",
		"12345678":     "has 9 digits",
		"1234567890":   "has 9 digits",
		"987-65-432":   "has 9 digits",
		"12-345-6789":  "has 9 digits",
		"123--45-6789": "has 9 digits",
		"123–45–6789":  "has 9 digits", // en dashes
		"１２３４５６７８９":    "has 9 digits", // full-width digits
		"12345678a":    "has 9 digits",
		"abc-de-fghi":  "has 9 digits",
		"000-12-3456":  "never starts with 000 or 666",
		"666-12-3456":  "never starts with 000 or 666",
		"900-12-3456":  "never starts with 9",
		"912-70-1234":  "never starts with 9", // an ITIN is not an SSN
		"999-99-9999":  "never starts with 9",
		"123-00-4567":  "never has 00 as its 4th and 5th digits",
		"123-45-0000":  "never ends in 0000",
	}
	for in, want := range bad {
		_, err := CheckSSN(in)
		wantRefused(t, in, err, want)
	}
}

// itinGroups are the 4th and 5th digits of an ITIN as IRS Publication 1915
// (Rev. 12-2025, page 5) lists them, written out here separately from the code.
var itinGroups = map[int]bool{}

func init() {
	for _, r := range [][2]int{{50, 65}, {70, 88}, {90, 92}, {94, 99}} {
		for g := r[0]; g <= r[1]; g++ {
			itinGroups[g] = true
		}
	}
}

func TestCheckITINEveryGroup(t *testing.T) {
	for g := 0; g <= 99; g++ {
		in := fmt.Sprintf("912-%02d-3456", g)
		got, err := CheckITIN(in)
		if itinGroups[g] {
			if err != nil || got != fmt.Sprintf("912%02d3456", g) {
				t.Errorf("CheckITIN(%q) = %q, %v; want it accepted", in, got, err)
			}
		} else {
			wantRefused(t, in, err, "50 to 65, 70 to 88, 90 to 92 or 94 to 99")
		}
	}
	if len(itinGroups) != 16+19+3+6 {
		t.Fatalf("the test's own list has %d groups", len(itinGroups))
	}
}

func TestCheckITIN(t *testing.T) {
	for _, in := range []string{"900-50-0000", "999 99 9999", "988889999", "912-70-1234"} {
		if _, err := CheckITIN(in); err != nil {
			t.Errorf("CheckITIN(%q): %v", in, err)
		}
	}
	bad := map[string]string{
		"":            "has 9 digits",
		"912-70-123":  "has 9 digits",
		"9127012345":  "has 9 digits",
		"812-70-1234": "starts with 9", // starts with 8
		"123-45-6789": "starts with 9", // a Social Security number
		"912-93-1234": "50 to 65",      // an ATIN
		"912-49-1234": "50 to 65",
		"912-66-1234": "50 to 65",
		"912-89-1234": "50 to 65",
	}
	for in, want := range bad {
		_, err := CheckITIN(in)
		wantRefused(t, in, err, want)
	}
}

func TestCheckATIN(t *testing.T) {
	for in, want := range map[string]string{"912-93-4567": "912934567", "900 93 0000": "900930000", "999939999": "999939999"} {
		if got, err := CheckATIN(in); err != nil || got != want {
			t.Errorf("CheckATIN(%q) = %q, %v", in, got, err)
		}
	}
	bad := map[string]string{
		"":            "has 9 digits",
		"912-93-456":  "has 9 digits",
		"912-92-4567": "has 93 as its 4th and 5th digits",
		"812-93-4567": "starts with 9",
		"123-93-4567": "starts with 9",
	}
	for in, want := range bad {
		_, err := CheckATIN(in)
		wantRefused(t, in, err, want)
	}
}

func TestCheckTaxpayerNumber(t *testing.T) {
	good := []struct{ in, digits, kind string }{
		{"123-45-6789", "123456789", KindSSN},
		{"001010001", "001010001", KindSSN},
		{"912-70-1234", "912701234", KindITIN},
		{"900 50 0001", "900500001", KindITIN},
		{"999-99-9999", "999999999", KindITIN},
		{"912-93-4567", "912934567", KindATIN},
	}
	// maskedKind is the kind the screens show for a number as typed.
	maskedKind := func(in string) string { return (&Record{Numbers: Numbers{"p": in}}).Masked().Numbers["p"].Kind }
	for _, c := range good {
		d, kind, err := CheckTaxpayerNumber(c.in)
		if err != nil || d != c.digits || kind != c.kind {
			t.Errorf("CheckTaxpayerNumber(%q) = %q, %q, %v; want %q, %q", c.in, d, kind, err, c.digits, c.kind)
		}
		if got := maskedKind(c.in); got != c.kind {
			t.Errorf("masked kind of %q = %q, want %q", c.in, got, c.kind)
		}
	}
	bad := map[string]string{
		"":            "has 9 digits",
		"12345678":    "has 9 digits",
		"912-69-1234": "comes from the IRS", // neither an ITIN nor an ATIN
		"912-00-1234": "comes from the IRS",
		"000-12-3456": "never starts with 000 or 666",
		"666-12-3456": "never starts with 000 or 666",
		"123-00-4567": "never has 00",
		"123-45-0000": "never ends in 0000",
	}
	for in, want := range bad {
		_, _, err := CheckTaxpayerNumber(in)
		wantRefused(t, in, err, want)
		if got := maskedKind(in); got != "" {
			t.Errorf("masked kind of %q = %q, want none", in, got)
		}
	}
}

// withCheckDigit completes 8 digits into a routing number that passes the
// banks' check-digit test, worked out here apart from the code under test:
// 3 x (d1+d4+d7) + 7 x (d2+d5+d8) + (d3+d6+d9) is a multiple of 10.
func withCheckDigit(first8 string) string {
	d := func(i int) int { return int(first8[i] - '0') }
	sum := 3*(d(0)+d(3)+d(6)) + 7*(d(1)+d(4)+d(7)) + d(2) + d(5)
	return first8 + fmt.Sprint((10-sum%10)%10)
}

func TestCheckRouting(t *testing.T) {
	// Routing numbers in real use, each passing the check-digit test.
	good := map[string]string{
		"011000015":    "011000015",
		"021000018":    "021000018",
		"111000038":    "111000038",
		"021000021":    "021000021",
		"026009593":    "026009593",
		"121000358":    "121000358", // prefix 12, the last of the first range
		"322271627":    "322271627", // prefix 32, the last of the second range
		" 021000021 ":  "021000021",
		"0210 0002 1":  "021000021", // spaces are left out
		"02 1000 0 21": "021000021",
	}
	for in, want := range good {
		got, err := CheckRouting(in)
		if err != nil || got != want {
			t.Errorf("CheckRouting(%q) = %q, %v; want %q", in, got, err, want)
		}
	}
	// The first two digits: 01 to 12 and 21 to 32 only (2025 Form 1040
	// instructions, line 35b). Each number here passes the check-digit test.
	for p := 0; p <= 99; p++ {
		in := withCheckDigit(fmt.Sprintf("%02d000000", p))
		_, err := CheckRouting(in)
		if (p >= 1 && p <= 12) || (p >= 21 && p <= 32) {
			if err != nil {
				t.Errorf("CheckRouting(%q) with prefix %02d: %v", in, p, err)
			}
		} else {
			wantRefused(t, in, err, "starts with 01 to 12 or 21 to 32")
		}
	}
	bad := map[string]string{
		"":            "has 9 digits",
		"02100002":    "has 9 digits",
		"0210000211":  "has 9 digits",
		"02100002a":   "has 9 digits",
		"021-000-021": "has 9 digits",
		"021000022":   "check-digit test", // one digit off
		"012000021":   "check-digit test", // two digits swapped
		"250250025":   "check-digit test", // the made-up number on the sample check in the instructions
		"000000000":   "starts with 01 to 12 or 21 to 32",
		"611000003":   "starts with 01 to 12 or 21 to 32", // an electronic-only number
	}
	for in, want := range bad {
		_, err := CheckRouting(in)
		wantRefused(t, in, err, want)
	}
}

func TestCheckAccount(t *testing.T) {
	good := map[string]string{
		"1":                 "1",
		"A":                 "A",
		"12345678901234567": "12345678901234567", // 17, the number of boxes
		"ABC-123-xyz":       "ABC-123-xyz",       // the IRS says to include hyphens
		"4400 0512 34":      "4400051234",        // and to omit spaces
		" 000123456789 ":    "000123456789",
		"-1":                "-1",
		"1234-5678-90123-4": "1234-5678-90123-4", // 17 with the hyphens
	}
	for in, want := range good {
		got, err := CheckAccount(in)
		if err != nil || got != want {
			t.Errorf("CheckAccount(%q) = %q, %v; want %q", in, got, err, want)
		}
	}
	bad := map[string]string{
		"":                   "1 to 17 letters or digits",
		"   ":                "1 to 17 letters or digits",
		"---":                "1 to 17 letters or digits",
		"123456789012345678": "1 to 17 letters or digits", // 18
		"1234-5678-9012-345": "1 to 17 letters or digits", // 18 with the hyphens
		"1234/5678":          "only letters, digits and hyphens",
		"12#4567":            "only letters, digits and hyphens",
		"12.345.678":         "only letters, digits and hyphens",
		"12_345_678":         "only letters, digits and hyphens",
		"ÄBC12345":           "only letters, digits and hyphens",
		"１２３４５６":             "only letters, digits and hyphens",
		"12345\t678":         "only letters, digits and hyphens",
	}
	for in, want := range bad {
		_, err := CheckAccount(in)
		wantRefused(t, in, err, want)
	}
}

func TestCheckAccountType(t *testing.T) {
	for in, want := range map[string]string{"checking": Checking, "Savings": Savings, " CHECKING ": Checking} {
		if got, err := CheckAccountType(in); err != nil || got != want {
			t.Errorf("CheckAccountType(%q) = %q, %v", in, got, err)
		}
	}
	for _, in := range []string{"", "chequing", "money market", "checkings"} {
		_, err := CheckAccountType(in)
		wantRefused(t, in, err, "Choose checking or savings")
	}
}

func TestCheckPIN(t *testing.T) {
	for in, want := range map[string]string{"123456": "123456", "000000": "000000", " 246810 ": "246810", "24 68 10": "246810"} {
		if got, err := CheckPIN(in); err != nil || got != want {
			t.Errorf("CheckPIN(%q) = %q, %v", in, got, err)
		}
	}
	for _, in := range []string{"", "12345", "1234567", "12345a", "12-3456", "１２３４５６", "ABCDEF"} {
		_, err := CheckPIN(in)
		wantRefused(t, in, err, "has 6 digits")
	}
}

func TestFieldErrorForTheServer(t *testing.T) {
	// The server finds the field of a refused value through this method,
	// as for the model's errors.
	var err error = &FieldError{Field: "bank.routing", Message: "A routing number has 9 digits."}
	var fe interface{ ValidationField() string }
	if !errors.As(err, &fe) || fe.ValidationField() != "bank.routing" || err.Error() != "A routing number has 9 digits." {
		t.Fatalf("got %v", err)
	}
}

func TestEnding(t *testing.T) {
	cases := map[string]string{
		"123456789":         "6789",
		"4400051234":        "1234",
		"1234-5678-90":      "7890", // hyphens are skipped
		"12345678901234567": "4567",
		"246810":            "810", // never more than half of a number
		"12345":             "45",
		"AB":                "B",
		"7":                 "",
		"":                  "",
	}
	for in, want := range cases {
		if got := ending(in); got != want {
			t.Errorf("ending(%q) = %q, want %q", in, got, want)
		}
	}
}

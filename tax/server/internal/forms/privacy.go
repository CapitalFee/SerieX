package forms

import (
	"context"
	"regexp"
	"strconv"
	"strings"
)

// Identity numbers (Social Security numbers, ITINs, bank numbers, identity protection PINs) are
// printed only on the pages: they never appear in the report, whose messages reach the screens and
// the findings. A message shows at most the last 4 digits of such a number.

// identityKeys are the boxes, besides the Social Security number boxes, that hold a number of a
// person or an account.
var identityKeys = map[string]bool{
	"refund.routing": true, "refund.account": true,
	"signature.ip_pin": true, "signature.spouse_ip_pin": true, "designee.pin": true,
	"8b.payee": true, // Schedule A line 8b: the name, number and address of a person paid mortgage interest
}

// identityBox reports whether a box holds an identity number.
func identityBox(f *Field) bool {
	if f.Kind == KindSSN || identityKeys[f.Key] {
		return true
	}
	// Form 8863 prints Social Security numbers in three digit boxes ("ssn.first3", "21.last4").
	for _, s := range []string{".first3", ".mid2", ".last4"} {
		if strings.HasSuffix(f.Key, s) {
			return true
		}
	}
	return false
}

// reNumberLike finds numbers written like Social Security numbers (123-45-6789, 123 45 6789 or nine
// digits in a row) inside free text.
var reNumberLike = regexp.MustCompile(`\b\d{3}[- ]?\d{2}[- ]?\d{4}\b`)

// quoted writes a box's value for a message: quoted as typed, except that an identity number shows
// only its last 4 digits, and a number shaped like a Social Security number inside other text is
// masked the same way.
func quoted(f *Field, s string) string {
	if identityBox(f) && f.Key != "8b.payee" { // line 8b also holds the payee's name and address
		return hiddenNumber(s)
	}
	return strconv.Quote(reNumberLike.ReplaceAllStringFunc(s, maskNumber))
}

// hiddenNumber names a number without showing it: "the number ending 6789", or "the number" when
// it is too short to show any digit safely (a PIN, a few digits of a split box).
func hiddenNumber(s string) string {
	var alnum []byte
	for i := 0; i < len(s); i++ {
		if c := s[i]; c >= '0' && c <= '9' || c >= 'A' && c <= 'Z' || c >= 'a' && c <= 'z' {
			alnum = append(alnum, c)
		}
	}
	if len(alnum) >= 8 {
		return "the number ending " + string(alnum[len(alnum)-4:])
	}
	return "the number"
}

// maskNumber writes a Social Security number shape as "•••-••-6789".
func maskNumber(m string) string {
	return "•••-••-" + m[len(m)-4:]
}

// dropStructure removes the document's tag tree (the structure of a tagged PDF) from a final copy.
// The 2025 final forms keep a tree that still points at the form fields flattening removed, so the
// field dictionaries, printed values and Social Security digits included, would stay in the file
// unseen, and every later page would carry the first form's tag numbers. The flattened pages need no
// tags to print or read.
func (d *doc) dropStructure(c context.Context) {
	root := d.ctx.RootDict
	root.Delete("StructTreeRoot")
	root.Delete("MarkInfo")
	for p := 1; p <= d.ctx.PageCount; p++ {
		if pd, _, _, err := d.ctx.PageDict(c, p, false); err == nil && pd != nil {
			pd.Delete("StructParents")
		}
	}
}

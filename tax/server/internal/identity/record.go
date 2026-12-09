package identity

import (
	"fmt"
	"io"
	"log/slog"
	"maps"
	"regexp"
	"slices"
	"strings"
	"time"
)

// Record holds the identity numbers remembered for one household. Put checks
// and cleans it before saving; Get returns it as saved.
//
// A Record holds the real numbers: never log it, send it to the screens or
// put it in an error. Screens get MaskedRecord. In case a record is printed
// or logged by mistake, Record and each of its parts (Numbers, PINs, Outside,
// BankAccount, PIN) print and log without their values, whatever the format
// (String, Format, LogValue). Two ways still show them: encoding/json, which
// saves the record, and fmt printing a struct that holds a Record value in an
// unexported field, where fmt can't call these methods. Hold one there by
// pointer, which fmt prints as an address.
type Record struct {
	// Numbers holds each person's Social Security number, individual taxpayer
	// identification number (ITIN) or adoption taxpayer identification number
	// (ATIN), 9 digits without dashes, by person id: "taxpayer", "spouse" or a
	// dependent's id, as in the people section.
	Numbers Numbers `json:"numbers,omitempty"`
	// Bank is the account a refund is deposited to (Form 1040 lines 35b to
	// 35d); nil when none is remembered.
	Bank *BankAccount `json:"bank,omitempty"`
	// PINs holds the identity protection PINs of "taxpayer" and "spouse": the
	// paper return has boxes for those two only.
	PINs PINs `json:"pins,omitempty"`
	// Outside holds the numbers of people outside the household that some
	// forms print, 9 digits without dashes, by what they are for (see the
	// Outside* keys): a former spouse estimated payments were made with (Form
	// 1040 line 26), each alimony recipient (Schedule 1 line 19b), the person
	// home mortgage interest was paid to (Schedule A line 8b) and each care
	// provider who is a person (Form 2441 line 1).
	Outside Outside `json:"outside,omitempty"`
	// SavedAt is when Put saved the record.
	SavedAt time.Time `json:"savedAt"`
}

// Numbers holds identity numbers by person id (Record.Numbers).
type Numbers map[string]string

// Outside holds the numbers of people outside the household by key
// (Record.Outside).
type Outside map[string]string

// Keys of Record.Outside. An alimony recipient and a care provider are named
// by the id of their row in the year's details ("adjustments" alimony
// payments, "childcare" providers): OutsideAlimony + "f3k2".
const (
	OutsideFormerSpouse  = "formerSpouse"
	OutsideMortgagePayee = "mortgagePayee"
	OutsideAlimony       = "alimony:"
	OutsideCareProvider  = "careProvider:"
)

// reOutside matches the keys of Record.Outside; row ids are written as the
// household file writes them (lowercase letters, digits and dashes).
var reOutside = regexp.MustCompile(`^(formerSpouse|mortgagePayee|(alimony|careProvider):[a-z0-9][a-z0-9-]{0,31})$`)

// PINs holds identity protection PINs by person id (Record.PINs).
type PINs map[string]PIN

// BankAccount is the account a refund is deposited to.
type BankAccount struct {
	Routing string `json:"routing"` // 9 digits
	Account string `json:"account"` // 1 to 17 letters, digits and hyphens
	Type    string `json:"type"`    // Checking or Savings
}

// PIN is an identity protection PIN. The IRS sends a new one every year, and
// it goes on every return filed during that calendar year, prior-year returns
// included (2025 Form 1040 instructions, "Identity Protection PIN", page 66).
// So a PIN is remembered with its year, and Get leaves it out once that year
// is over.
type PIN struct {
	PIN  string `json:"pin"`  // 6 digits
	Year int    `json:"year"` // the calendar year the PIN is for; Put uses the current year when it is 0
}

// MaskedRecord is what the screens may show of a Record: the kind of each
// number and at most its last 4 letters or digits, and only the year of an
// identity protection PIN (see Record.Masked).
type MaskedRecord struct {
	Numbers map[string]MaskedNumber `json:"numbers"`
	Bank    *MaskedBank             `json:"bank"` // nil when no account is remembered
	PINs    map[string]MaskedPIN    `json:"pins"`
	Outside map[string]MaskedNumber `json:"outside"`
	SavedAt time.Time               `json:"savedAt"`
}

// MaskedNumber is a person's number as the screens show it, for example
// "ITIN ending 1234".
type MaskedNumber struct {
	// Kind is KindSSN, KindITIN or KindATIN. It is empty for a value that is
	// none of them, which only a record Put has not checked can hold.
	Kind   string `json:"kind"`
	Ending string `json:"ending"`
}

// MaskedBank is the refund account as the screens show it, for example
// "checking account ending 1234".
type MaskedBank struct {
	RoutingEnding string `json:"routingEnding"`
	AccountEnding string `json:"accountEnding"`
	Type          string `json:"type"` // Checking, Savings, or empty when it is neither
}

// MaskedPIN is an identity protection PIN as the screens show it: no digit at
// all, only the year it is for ("Remembered for 2026"). A PIN is short, so even
// a few of its digits would give away much of it.
type MaskedPIN struct {
	Year int `json:"year"` // 0 for a PIN typed without its year that Put has not checked
}

// maxPeople is the most numbers, and the most PINs, a record holds. A
// household has a few people; the limit only keeps a broken caller from
// writing a huge file.
const maxPeople = 100

// isFiler reports whether person id is one of the two people who file the
// return, as opposed to a dependent.
func isFiler(id string) bool { return id == "taxpayer" || id == "spouse" }

// Empty reports whether r remembers nothing. A nil record is empty.
func (r *Record) Empty() bool {
	return r == nil || (len(r.Numbers) == 0 && r.Bank == nil && len(r.PINs) == 0 && len(r.Outside) == 0)
}

// clean checks r and returns a cleaned copy: numbers as plain digits, the
// account type in lowercase, and each PIN with its year. A blank number or PIN
// is left out (the user writes it by hand on the printed form), and so are
// bank boxes that are all blank. The first value refused is returned as a
// *FieldError; people are checked in id order so the same record always gives
// the same error.
//
// thisYear is the current calendar year: a PIN without a year gets this one,
// and a PIN for a year other than this one or the next is refused. thisYear 0
// skips those calendar checks, to check again a record that Put saved.
// SavedAt is not copied.
func (r *Record) clean(thisYear int) (*Record, error) {
	out := &Record{}
	if len(r.Numbers) > maxPeople {
		return nil, &FieldError{Field: "numbers", Message: fmt.Sprintf("A record can hold the numbers of at most %d people.", maxPeople)}
	}
	owner := map[string]string{} // digits -> person id, to catch a number typed twice
	for _, id := range slices.Sorted(maps.Keys(r.Numbers)) {
		if !rePerson.MatchString(id) {
			return nil, &FieldError{Field: "numbers", Message: "A person is named by an id of lowercase letters, digits and dashes."}
		}
		if strings.TrimSpace(r.Numbers[id]) == "" {
			continue
		}
		field := "numbers." + id
		d, kind, err := CheckTaxpayerNumber(r.Numbers[id])
		if err != nil {
			return nil, at(field, err)
		}
		// An ATIN is for a dependent placed with the filers for legal adoption
		// whose Social Security number they don't know (2025 Form 1040
		// instructions, "Adoption taxpayer identification numbers (ATINs)",
		// page 20), never for the filers themselves.
		if kind == KindATIN && isFiler(id) {
			return nil, &FieldError{Field: field, Message: "An adoption taxpayer identification number (ATIN) is only for a child being adopted. Please check it."}
		}
		if _, dup := owner[d]; dup {
			return nil, &FieldError{Field: field, Message: "Two people have the same number. Please check them."}
		}
		owner[d] = id
		if out.Numbers == nil {
			out.Numbers = Numbers{}
		}
		out.Numbers[id] = d
	}

	if b := r.Bank; b != nil {
		routing, account, kind := strings.TrimSpace(b.Routing), strings.TrimSpace(b.Account), strings.TrimSpace(b.Type)
		if routing != "" || account != "" || kind != "" {
			var c BankAccount
			var err error
			switch {
			case routing == "":
				return nil, &FieldError{Field: "bank.routing", Message: "Type the routing number too, or leave all the bank boxes empty."}
			case account == "":
				return nil, &FieldError{Field: "bank.account", Message: "Type the account number too, or leave all the bank boxes empty."}
			case kind == "":
				return nil, &FieldError{Field: "bank.type", Message: "Choose checking or savings, or leave all the bank boxes empty."}
			}
			if c.Routing, err = CheckRouting(routing); err != nil {
				return nil, at("bank.routing", err)
			}
			if c.Account, err = CheckAccount(account); err != nil {
				return nil, at("bank.account", err)
			}
			if c.Type, err = CheckAccountType(kind); err != nil {
				return nil, at("bank.type", err)
			}
			out.Bank = &c
		}
	}

	if len(r.PINs) > maxPeople {
		return nil, &FieldError{Field: "pins", Message: fmt.Sprintf("A record can hold the PINs of at most %d people.", maxPeople)}
	}
	for _, id := range slices.Sorted(maps.Keys(r.PINs)) {
		if !rePerson.MatchString(id) {
			return nil, &FieldError{Field: "pins", Message: "A person is named by an id of lowercase letters, digits and dashes."}
		}
		p := r.PINs[id]
		if strings.TrimSpace(p.PIN) == "" {
			continue
		}
		field := "pins." + id
		// The paper Form 1040 has PIN boxes for the taxpayer and the spouse
		// only (2025 Form 1040 instructions, "Identity Protection PIN", page
		// 66), and SerieX Tax doesn't file electronically.
		if !isFiler(id) {
			return nil, &FieldError{Field: field, Message: "An identity protection PIN goes on the return only for you and your spouse."}
		}
		d, err := CheckPIN(p.PIN)
		if err != nil {
			return nil, at(field, err)
		}
		year := p.Year
		switch {
		case year == 0 && thisYear != 0:
			year = thisYear
		case year < 1:
			return nil, &FieldError{Field: field, Message: "An identity protection PIN needs the year it is for."}
		case thisYear != 0 && year < thisYear:
			return nil, &FieldError{Field: field, Message: fmt.Sprintf("This identity protection PIN was for %d. The IRS sends a new PIN every year; please type the one for %d.", year, thisYear)}
		case thisYear != 0 && year > thisYear+1:
			return nil, &FieldError{Field: field, Message: fmt.Sprintf("An identity protection PIN is for %d or %d.", thisYear, thisYear+1)}
		}
		if out.PINs == nil {
			out.PINs = PINs{}
		}
		out.PINs[id] = PIN{PIN: d, Year: year}
	}

	if len(r.Outside) > maxPeople {
		return nil, &FieldError{Field: "outside", Message: fmt.Sprintf("A record can hold the numbers of at most %d people outside the household.", maxPeople)}
	}
	for _, key := range slices.Sorted(maps.Keys(r.Outside)) {
		if !reOutside.MatchString(key) {
			return nil, &FieldError{Field: "outside", Message: "A number of someone outside the household is for a former spouse, an alimony recipient, a mortgage payee or a care provider."}
		}
		if strings.TrimSpace(r.Outside[key]) == "" {
			continue
		}
		field := "outside." + key
		d, kind, err := CheckTaxpayerNumber(r.Outside[key])
		if err != nil {
			return nil, at(field, err)
		}
		if kind == KindATIN {
			return nil, &FieldError{Field: field, Message: "An adoption taxpayer identification number (ATIN) is only for a child being adopted. Please check it."}
		}
		// The same person may be paid in two ways (alimony to the former
		// spouse estimated payments were made with), but a number of someone
		// in the household is a typing slip.
		if _, own := owner[d]; own {
			return nil, &FieldError{Field: field, Message: "This is the number of someone in your household. Please check it."}
		}
		if out.Outside == nil {
			out.Outside = Outside{}
		}
		out.Outside[key] = d
	}
	return out, nil
}

// dropOldPINs removes the PINs of calendar years before thisYear.
func (r *Record) dropOldPINs(thisYear int) {
	for id, p := range r.PINs {
		if p.Year < thisYear {
			delete(r.PINs, id)
		}
	}
	if len(r.PINs) == 0 {
		r.PINs = nil
	}
}

// ending returns what a screen may show of a number: its last 4 letters or
// digits (other characters skipped), fewer for a short number so that never
// more than half of it shows: 3 digits of a 6-digit PIN, none of a
// 1-character account.
func ending(s string) string {
	var b []byte
	for i := 0; i < len(s); i++ {
		if isAlnum(s[i]) {
			b = append(b, s[i])
		}
	}
	return string(b[len(b)-min(4, len(b)/2):])
}

// Masked returns what the screens may show of r: the kind of each number and
// at most its last 4 letters or digits (ending). Blank values are left out,
// as Put leaves them out.
//
// A record from Get is always clean, but r may also be one Put has not
// checked, such as the boxes of the Save final copy dialog. Its values are
// masked as typed: a number that is not a valid one gets an empty Kind, so a
// screen never calls it a Social Security number.
func (r *Record) Masked() *MaskedRecord {
	m := &MaskedRecord{Numbers: map[string]MaskedNumber{}, PINs: map[string]MaskedPIN{}, Outside: map[string]MaskedNumber{}}
	if r == nil {
		return m
	}
	m.SavedAt = r.SavedAt
	for id, v := range r.Numbers {
		if strings.TrimSpace(v) == "" {
			continue
		}
		_, kind, _ := CheckTaxpayerNumber(v) // "" when it is none of them
		m.Numbers[id] = MaskedNumber{Kind: kind, Ending: ending(v)}
	}
	if b := r.Bank; b != nil && strings.TrimSpace(b.Routing+b.Account+b.Type) != "" {
		typ, _ := CheckAccountType(b.Type)
		m.Bank = &MaskedBank{RoutingEnding: ending(b.Routing), AccountEnding: ending(b.Account), Type: typ}
	}
	for id, p := range r.PINs {
		if strings.TrimSpace(p.PIN) == "" {
			continue
		}
		m.PINs[id] = MaskedPIN{Year: p.Year}
	}
	for key, v := range r.Outside {
		if strings.TrimSpace(v) == "" {
			continue
		}
		_, kind, _ := CheckTaxpayerNumber(v)
		m.Outside[key] = MaskedNumber{Kind: kind, Ending: ending(v)}
	}
	return m
}

// String describes r without its numbers.
func (r Record) String() string {
	bank := "no bank account"
	if r.Bank != nil {
		bank = "a bank account"
	}
	outside := ""
	if len(r.Outside) > 0 {
		outside = fmt.Sprintf(", %d numbers of people outside the household", len(r.Outside))
	}
	return fmt.Sprintf("identity record (%d numbers, %s, %d PINs%s; values hidden)", len(r.Numbers), bank, len(r.PINs), outside)
}

func (o Outside) String() string {
	return fmt.Sprintf("numbers of people outside the household (%d, values hidden)", len(o))
}

func (n Numbers) String() string {
	return fmt.Sprintf("identity numbers (%d, values hidden)", len(n))
}

func (p PINs) String() string {
	return fmt.Sprintf("identity protection PINs (%d, values hidden)", len(p))
}

func (BankAccount) String() string { return "bank account (values hidden)" }
func (PIN) String() string         { return "identity protection PIN (value hidden)" }

// Format prints each of these as its String, whatever the verb (%v, %#v, %d,
// %x...), so that no format shows a value. LogValue does the same for
// log/slog.

func (r Record) Format(f fmt.State, _ rune)      { io.WriteString(f, r.String()) }
func (o Outside) Format(f fmt.State, _ rune)     { io.WriteString(f, o.String()) }
func (n Numbers) Format(f fmt.State, _ rune)     { io.WriteString(f, n.String()) }
func (p PINs) Format(f fmt.State, _ rune)        { io.WriteString(f, p.String()) }
func (b BankAccount) Format(f fmt.State, _ rune) { io.WriteString(f, b.String()) }
func (p PIN) Format(f fmt.State, _ rune)         { io.WriteString(f, p.String()) }

func (r Record) LogValue() slog.Value      { return slog.StringValue(r.String()) }
func (o Outside) LogValue() slog.Value     { return slog.StringValue(o.String()) }
func (n Numbers) LogValue() slog.Value     { return slog.StringValue(n.String()) }
func (p PINs) LogValue() slog.Value        { return slog.StringValue(p.String()) }
func (b BankAccount) LogValue() slog.Value { return slog.StringValue(b.String()) }
func (p PIN) LogValue() slog.Value         { return slog.StringValue(p.String()) }

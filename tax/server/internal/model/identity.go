package model

import (
	"encoding/json"
	"fmt"
)

// Identity holds the identity numbers that go only on the printed forms:
// each person's Social Security number (or ITIN or ATIN), the Identity
// Protection PINs, the bank numbers for a refund by direct deposit, and the
// Social Security numbers of people outside the household that some forms
// print. They are not needed for planning, so they never go into the
// household file or its backups (final screen design, sections 3.8 and 10).
// The "Save final copy" dialog sends them for one print; when the person asks
// SerieX to remember them, the server keeps them encrypted outside the
// household file.
type Identity struct {
	People []PersonIdentity `json:"people"`
	// FormerSpouseSSN: Form 1040 line 26, for estimated payments made jointly
	// with a former spouse (Estimates.JointWithFormerSpouse).
	FormerSpouseSSN string `json:"formerSpouseSsn"`
	// Alimony: Schedule 1 line 19b, the recipient of each alimony payment, by
	// the payment's id in the section "adjustments".
	Alimony []PayeeSSN `json:"alimony"`
	// MortgagePayeeSSN: Schedule A line 8b, the person home mortgage interest
	// was paid to when there is no Form 1098 (a company's EIN is kept in the
	// section "itemized").
	MortgagePayeeSSN string `json:"mortgagePayeeSsn"`
	// CareProviders: Form 2441 line 1, each care provider who is a person, by
	// the provider's id in the section "childcare" (a care center's EIN is kept
	// there).
	CareProviders []PayeeSSN  `json:"careProviders"`
	Refund        BankAccount `json:"refund"`
}

// PersonIdentity is one person's numbers. A blank number is written by hand
// on the printed form.
type PersonIdentity struct {
	Person string `json:"person"`
	SSN    string `json:"ssn"`   // 9 digits, dashes allowed
	IPPIN  string `json:"ipPin"` // taxpayer and spouse only
}

// PayeeSSN is the Social Security number (or ITIN) of a person outside the
// household who was paid, for one row of a section: an alimony payment or a
// care provider.
type PayeeSSN struct {
	ID  string `json:"id"` // the row's id in its section
	SSN string `json:"ssn"`
}

// BankAccount is where a refund is deposited (Form 1040 lines 35b-35d).
type BankAccount struct {
	RoutingNumber string `json:"routingNumber"`
	AccountNumber string `json:"accountNumber"`
	AccountType   string `json:"accountType"` // "checking" or "savings"
}

// identityPeopleLabel names the household's numbers in messages, as the
// catalog labels the list.
const identityPeopleLabel = "Social Security numbers and PINs"

// ValidateIdentity checks identity numbers sent for a print or to be
// remembered. Its errors carry field paths that start with "identity".
func ValidateIdentity(data json.RawMessage) error {
	cat := Catalog()
	c := &checker{cat: cat, year: firstTaxYear}
	if err := c.object("identity", "", data, cat.Identity); err != nil {
		return err
	}
	var id Identity
	if err := json.Unmarshal(data, &id); err != nil {
		return refuse("identity", "The identity numbers could not be read.")
	}
	persons := make([]string, len(id.People))
	owner := map[string]int{} // digits -> row, to catch a number typed for two people
	for i, p := range id.People {
		persons[i] = p.Person
		where := fmt.Sprintf("%s, row %d", identityPeopleLabel, i+1)
		if p.IPPIN != "" && !isFiler(p.Person) {
			return refuse(fmt.Sprintf("identity.people.%d.ipPin", i),
				"%s: an Identity Protection PIN goes on the return only for you and your spouse.", where)
		}
		if p.SSN == "" {
			continue
		}
		d := Digits(p.SSN)
		if isFiler(p.Person) && numberKind(d) == "atin" {
			return refuse(fmt.Sprintf("identity.people.%d.ssn", i),
				"%s: an adoption taxpayer identification number (ATIN) is only for a child being adopted. Please check it.", where)
		}
		if first, dup := owner[d]; dup {
			return refuse(fmt.Sprintf("identity.people.%d.ssn", i),
				"%s: this is the number of row %d too. Two people can't have the same number.", where, first+1)
		}
		owner[d] = i
	}
	return onceEach("identity.people", identityPeopleLabel, persons)
}

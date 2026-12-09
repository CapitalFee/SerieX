package model

import (
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
	"time"
)

// The rules here run after the catalog walk, on the decoded body. They only
// refuse what cannot be right; anything merely missing or unusual is left to
// the findings.

func checkDocument(kind string, year int, v any) error {
	base := reflect.ValueOf(v).Elem().FieldByName("DocBase").Interface().(DocBase)
	switch base.Status {
	case "":
		return refuse(kind+".status", "Choose whether this is the paper form, an estimate, or a form you expect.")
	case StatusExpected:
		if p := firstAmount(reflect.ValueOf(v).Elem(), kind); p != "" {
			return refuse(p, "An expected document has no amounts yet. Mark it as the paper form or as an estimate to enter amounts.")
		}
	case StatusNotComing:
		if p := firstAmount(reflect.ValueOf(v).Elem(), kind); p != "" {
			return refuse(p, "A document marked as not coming this year has no amounts. Mark it as the paper form or as an estimate to enter amounts.")
		}
	}
	if base.Estimate != nil && base.Estimate.Method == "payStub" {
		if w, ok := v.(*FormW2); !ok {
			return refuse(kind+".estimate.method", "Only a W-2 can be estimated from a pay stub.")
		} else if w.PayStub == nil {
			return refuse(kind+".estimate.method", "The estimate says it was made from a pay stub, but the pay stub is missing.")
		}
	}
	switch d := v.(type) {
	case *FormW2:
		if d.PayStub != nil && d.PayStub.PayDate != "" {
			if t, ok := parseDate(d.PayStub.PayDate); ok && t.Year() != year {
				return refuse(kind+".payStub.payDate", "The pay stub must be from %d to estimate the %d W-2.", year, year)
			}
		}
		for i, c := range d.Codes {
			if c.Year != 0 && c.Year >= year {
				return refuse(fmt.Sprintf("%s.box12.%d.year", kind, i),
					"Box 12, entry %d: a year next to the code marks a make-up contribution for an earlier year, so it must be before %d.", i+1, year)
			}
		}
	case *Form1099B:
		return checkSales(kind, "Sales", year, d.Sales)
	case *Form1099DA:
		return checkDigitalSales(kind, "Sales", year, d.Sales)
	case *CompositeStatement:
		if d.B != nil {
			if err := checkSales(kind+".b", "Form 1099-B part, sales", year, d.B.Sales); err != nil {
				return err
			}
		}
		if d.DA != nil {
			if err := checkDigitalSales(kind+".da", "Form 1099-DA part, sales", year, d.DA.Sales); err != nil {
				return err
			}
		}
		if d.R != nil {
			if d.R.Person != "" && !isFiler(d.R.Person) {
				return refuse(kind+".r.person", "Form 1099-R part: the payout must be yours or your spouse's.")
			}
			if d.R.FirstRothYear > year {
				return refuse(kind+".r.box11", "Form 1099-R part: Box 11 (1st year of desig. Roth contrib.) can't be after %d.", year)
			}
		}
	case *FormW2G:
		if t, ok := parseDate(d.DateWon); ok && t.Year() != year {
			return refuse(kind+".box2", "Box 2 (Date won) must be in %d for a %d Form W-2G.", year, year)
		}
	case *Form1098VLI:
		end := time.Date(year, time.December, 31, 0, 0, 0, 0, time.UTC)
		for _, x := range []struct{ key, date, label string }{
			{"box3a", d.OriginationDate, "The loan date"},
			{"box3b", d.AcquisitionDate, "Box 3b (Loan acquisition date)"},
		} {
			if t, ok := parseDate(x.date); ok && t.After(end) {
				return refuse(kind+"."+x.key, "%s can't be after the end of %d.", x.label, year)
			}
		}
	case *Form1099G:
		if d.RefundYear != 0 && d.RefundYear >= year {
			return refuse(kind+".box3", "Box 3 (Box 2 amount is for tax year): a refund received in %d is for an earlier tax year.", year)
		}
	case *Form1099R:
		if d.FirstRothYear > year {
			return refuse(kind+".box11", "Box 11 (1st year of desig. Roth contrib.) can't be after %d.", year)
		}
	case *Form1098:
		end := time.Date(year, time.December, 31, 0, 0, 0, 0, time.UTC)
		for _, x := range []struct{ key, date, label string }{
			{"box3", d.OriginationDate, "Box 3 (Mortgage origination date)"},
			{"box11", d.AcquisitionDate, "Box 11 (Mortgage acquisition date)"},
		} {
			if t, ok := parseDate(x.date); ok && t.After(end) {
				return refuse(kind+"."+x.key, "%s can't be after the end of %d.", x.label, year)
			}
		}
	}
	return nil
}

// checkSales refuses a sale date outside the tax year: a year's Form 1099-B
// reports only that year's sales.
func checkSales(path, label string, year int, sales []Sale) error {
	for i, s := range sales {
		if t, ok := parseDate(s.DateSold); ok && t.Year() != year {
			return refuse(fmt.Sprintf("%s.sales.%d.dateSold", path, i),
				"%s, row %d: Box 1c (Date sold or disposed) must be in %d for a %d form.", label, i+1, year, year)
		}
	}
	return nil
}

// checkDigitalSales applies the same rule to Form 1099-DA rows (box 1e).
func checkDigitalSales(path, label string, year int, sales []DigitalSale) error {
	for i, s := range sales {
		if t, ok := parseDate(s.DateSold); ok && t.Year() != year {
			return refuse(fmt.Sprintf("%s.sales.%d.dateSold", path, i),
				"%s, row %d: Box 1e (Date sold or disposed) must be in %d for a %d form.", label, i+1, year, year)
		}
	}
	return nil
}

// checkCarLoans refuses a car loan taken out before 2025 or after the tax
// year: Schedule 1-A takes only loans from after December 31, 2024.
func checkCarLoans(year int, loans []CarLoan) error {
	first := time.Date(2025, time.January, 1, 0, 0, 0, 0, time.UTC)
	end := time.Date(year, time.December, 31, 0, 0, 0, 0, time.UTC)
	for i, l := range loans {
		t, ok := parseDate(l.LoanDate)
		if !ok {
			continue
		}
		path := fmt.Sprintf("adjustments.carLoans.%d.loanDate", i)
		switch {
		case t.Before(first):
			return refuse(path, "Car loans, row %d: only loans taken out after December 31, 2024 can be deducted.", i+1)
		case t.After(end):
			return refuse(path, "Car loans, row %d: a loan taken out after %d isn't part of the %d return.", i+1, year, year)
		}
	}
	return nil
}

// checkContributionDates refuses a contribution dated outside the tax year
// and the next one: money counts for a year only when put in during that year
// or by the filing deadline in the next.
func checkContributionDates(path, label string, year int, dates []string) error {
	for i, d := range dates {
		if t, ok := parseDate(d); ok && (t.Year() < year || t.Year() > year+1) {
			return refuse(fmt.Sprintf("%s.%d.date", path, i),
				"%s, row %d: money put in on %s can't count for %d.", label, i+1, d, year)
		}
	}
	return nil
}

// firstAmount returns the path of the first amount that is not zero in a
// document body ("" when there is none).
func firstAmount(v reflect.Value, path string) string {
	switch v.Kind() {
	case reflect.Pointer:
		if v.IsNil() {
			return ""
		}
		return firstAmount(v.Elem(), path)
	case reflect.Struct:
		t := v.Type()
		for i := 0; i < t.NumField(); i++ {
			sf := t.Field(i)
			p := path
			if !sf.Anonymous {
				p = join(path, jsonName(sf))
			}
			if s := firstAmount(v.Field(i), p); s != "" {
				return s
			}
		}
	case reflect.Slice:
		for i := 0; i < v.Len(); i++ {
			if s := firstAmount(v.Index(i), fmt.Sprintf("%s.%d", path, i)); s != "" {
				return s
			}
		}
	case reflect.Int64:
		if v.Type() == reflect.TypeFor[Cents]() && v.Int() != 0 {
			return path
		}
	}
	return ""
}

// jsonName is the JSON key of a struct field.
func jsonName(sf reflect.StructField) string {
	name, _, _ := strings.Cut(sf.Tag.Get("json"), ",")
	if name == "" {
		return sf.Name
	}
	return name
}

func checkSection(name string, year int, v any) error {
	switch s := v.(type) {
	case *Review:
		return checkPreparerReview(year, s)
	case *People:
		return checkPeople(s)
	case *Profile:
		return checkProfile(s)
	case *Income:
		for i, e := range s.Earned {
			if e.Person != "" && !isFiler(e.Person) {
				return refuse(fmt.Sprintf("income.earned.%d.person", i), "Pay not on a W-2, row %d: only your own or your spouse's pay goes on this return.", i+1)
			}
		}
	case *Adjustments:
		if err := filersOnce("adjustments.educator", "Educator expenses", personsOf(s.Educator)); err != nil {
			return err
		}
		var dates []string
		for i, r := range s.SelfEmployedRetirement {
			if r.Person != "" && !isFiler(r.Person) {
				return refuse(fmt.Sprintf("adjustments.selfEmployedRetirement.%d.person", i), "Self-employed retirement plans, row %d: the plan must be yours or your spouse's.", i+1)
			}
			dates = append(dates, r.Date)
		}
		if err := checkContributionDates("adjustments.selfEmployedRetirement", "Self-employed retirement plans", year, dates); err != nil {
			return err
		}
		return checkCarLoans(year, s.CarLoans)
	case *Charity:
		// A gift counts in the year it is made.
		for i, g := range s.Gifts {
			if t, ok := parseDate(g.Date); ok && t.Year() != year {
				return refuse(fmt.Sprintf("charity.gifts.%d.date", i),
					"Gifts to charity, row %d: a gift made on %s counts for %d, not %d.", i+1, g.Date, t.Year(), year)
			}
		}
	case *Estimates:
		// Payments for a year are made from (rarely) the year before to the
		// January after it; later ones are paid with the return.
		for i, p := range s.Payments {
			if t, ok := parseDate(p.Date); ok && (t.Year() < year-1 || t.Year() > year+1) {
				return refuse(fmt.Sprintf("estimates.payments.%d.date", i),
					"Estimated tax payments, row %d: a payment made on %s can't be estimated tax for %d.", i+1, p.Date, year)
			}
		}
	case *Business:
		for i, b := range s.Businesses {
			if b.Owner != "" && !isFiler(b.Owner) {
				return refuse(fmt.Sprintf("business.businesses.%d.owner", i), "Businesses, row %d: the owner must be you or your spouse.", i+1)
			}
		}
	case *HSA:
		var ps []string
		for i, p := range s.People {
			ps = append(ps, p.Person)
			dates := make([]string, len(p.Contributions))
			for j, c := range p.Contributions {
				dates[j] = c.Date
			}
			if err := checkContributionDates(fmt.Sprintf("hsa.people.%d.contributions", i), "Money you put in yourself", year, dates); err != nil {
				return err
			}
		}
		return filersOnce("hsa.people", "Health savings accounts", ps)
	case *IRA:
		var ps []string
		for i, p := range s.People {
			ps = append(ps, p.Person)
			dates := make([]string, len(p.Contributions))
			for j, c := range p.Contributions {
				dates[j] = c.Date
			}
			if err := checkContributionDates(fmt.Sprintf("ira.people.%d.contributions", i), "Contributions for the year", year, dates); err != nil {
				return err
			}
		}
		return filersOnce("ira.people", "IRA contributions", ps)
	case *Planning:
		for i, b := range s.RetirementBalances {
			if b.Person != "" && !isFiler(b.Person) {
				return refuse(fmt.Sprintf("planning.retirementBalances.%d.person", i), "Retirement account balances, row %d: choose you or your spouse.", i+1)
			}
		}
		for i, w := range s.PriorSocialSecurityWages {
			if w.Person != "" && !isFiler(w.Person) {
				return refuse(fmt.Sprintf("planning.priorSocialSecurityWages.%d.person", i), "Last year's Social Security wages, row %d: choose you or your spouse.", i+1)
			}
		}
	case *Education:
		var ps []string
		for _, st := range s.Students {
			ps = append(ps, st.Person)
		}
		return onceEach("education.students", "Students", ps)
	case *Childcare:
		persons := make([]string, len(s.Persons))
		for i, p := range s.Persons {
			if p.Person == PersonTaxpayer {
				return refuse(fmt.Sprintf("childcare.persons.%d.person", i),
					"People cared for, row %d: choose a dependent or your spouse; you can't be your own qualifying person.", i+1)
			}
			persons[i] = p.Person
		}
		return onceEach("childcare.persons", "People cared for", persons)
	case *Prior:
		for i, c := range s.CharityCarryovers {
			if c.FromYear != 0 && (c.FromYear >= year || c.FromYear < year-5) {
				return refuse(fmt.Sprintf("prior.charityCarryovers.%d.fromYear", i),
					"Charity gifts carried over, row %d: a gift can be carried over for 5 years, so it must be from %d to %d.", i+1, year-5, year-1)
			}
		}
		var ps []string
		for _, b := range s.IRABasis {
			ps = append(ps, b.Person)
		}
		return filersOnce("prior.iraBasis", "After-tax money in IRAs", ps)
	}
	return nil
}

func personsOf(rows []PersonAmount) []string {
	out := make([]string, len(rows))
	for i, r := range rows {
		out[i] = r.Person
	}
	return out
}

// filersOnce requires each row's person to be the taxpayer or the spouse,
// each at most once.
func filersOnce(path, label string, persons []string) error {
	for i, p := range persons {
		if p != "" && !isFiler(p) {
			return refuse(fmt.Sprintf("%s.%d.person", path, i), "%s, row %d: choose you or your spouse.", label, i+1)
		}
	}
	return onceEach(path, label, persons)
}

// onceEach refuses a person listed in two rows.
func onceEach(path, label string, persons []string) error {
	seen := map[string]bool{}
	for i, p := range persons {
		if p == "" {
			continue
		}
		if seen[p] {
			return refuse(fmt.Sprintf("%s.%d.person", path, i), "%s, row %d: this person is already listed.", label, i+1)
		}
		seen[p] = true
	}
	return nil
}

func checkPeople(p *People) error {
	if err := checkPerson("people.taxpayer", "You", &p.Taxpayer, false); err != nil {
		return err
	}
	if p.Spouse != nil {
		if err := checkPerson("people.spouse", "Your spouse", p.Spouse, false); err != nil {
			return err
		}
	}
	for i := range p.Dependents {
		d := &p.Dependents[i]
		path := fmt.Sprintf("people.dependents.%d", i)
		label := fmt.Sprintf("People who depend on you, row %d", i+1)
		if isFiler(d.ID) || d.ID == OwnerJoint {
			return refuse(path+".id", "%s: %q is kept for the people who file; choose another id.", label, d.ID)
		}
		if err := checkPerson(path, label, &d.Person, true); err != nil {
			return err
		}
	}
	return nil
}

// checkPerson checks the identifying number against its kind and the dates
// against each other and today.
func checkPerson(path, label string, p *Person, dependent bool) error {
	if p.IDKind == "atin" && !dependent {
		return refuse(path+".idKind", "%s: an adoption taxpayer identification number is only for a child being adopted.", label)
	}
	today := now().UTC()
	birth, hasBirth := parseDate(p.BirthDate)
	if hasBirth && birth.After(today) {
		return refuse(path+".birthDate", "%s: the date of birth can't be in the future.", label)
	}
	if death, ok := parseDate(p.DeathDate); ok {
		if death.After(today) {
			return refuse(path+".deathDate", "%s: the date of death can't be in the future.", label)
		}
		if hasBirth && death.Before(birth) {
			return refuse(path+".deathDate", "%s: the date of death is before the date of birth.", label)
		}
	}
	return nil
}

func checkProfile(p *Profile) error {
	seen := map[string]bool{}
	for i, d := range p.Dependents {
		path := fmt.Sprintf("profile.dependents.%d.person", i)
		if isFiler(d.Person) {
			return refuse(path, "Dependents this year, row %d: you and your spouse are not your own dependents.", i+1)
		}
		if d.Person != "" && seen[d.Person] {
			return refuse(path, "Dependents this year, row %d: this person is already listed.", i+1)
		}
		seen[d.Person] = true
	}
	if isFiler(p.QualifyingPerson) {
		return refuse("profile.qualifyingPerson", "The qualifying person is a child or relative, not you or your spouse.")
	}
	return nil
}

func checkScenario(s *Scenario) error {
	for i, st := range s.Strategies {
		path := fmt.Sprintf("scenario.strategies.%d.type", i)
		if st.Type == "" {
			return refuse(path, "Strategies, row %d: choose a strategy type.", i+1)
		}
		if !reType.MatchString(st.Type) {
			return refuse(path, "Strategies, row %d: %q is not a valid strategy type (letters and digits, starting with a lowercase letter).", i+1, st.Type)
		}
	}
	return nil
}

// CheckOwner checks the owner the store keeps with a document of a kind:
// "taxpayer", "spouse", "joint" or a dependent's id, as the kind allows
// (Catalog().Kind(kind).Owners), and the rules of the body that depend on
// the owner: the Form 1099-R part of a joint brokerage statement must say
// whose payout it is. The store runs it on every document it saves, with the
// same body, through Validator.Owner. data may be nil to check the owner
// alone; a body that can't be read is left to the Validator.
func CheckOwner(kind, owner string, data json.RawMessage) error {
	info := Catalog().Kind(kind)
	if info == nil {
		return refuse("kind", "SerieX Tax doesn't know the document kind %q.", kind)
	}
	allowed := func(o string) bool {
		for _, a := range info.Owners {
			if a == o {
				return true
			}
		}
		return false
	}
	switch {
	case owner == "":
		return refuse("owner", "Choose whose %s this is.", info.Form)
	case owner == PersonTaxpayer || owner == PersonSpouse || owner == OwnerJoint:
		if !allowed(owner) {
			return refuse("owner", "A %s can't belong to %s.", info.Form, ownerWords(owner))
		}
	case reID.MatchString(owner):
		if !allowed("dependent") {
			return refuse("owner", "A %s belongs to you or your spouse, not to a dependent.", info.Form)
		}
	default:
		return refuse("owner", "%q is not a valid owner.", owner)
	}
	if kind != KindComposite || len(data) == 0 {
		return nil
	}
	var c CompositeStatement
	if json.Unmarshal(data, &c) != nil || c.R == nil {
		return nil
	}
	used := len(c.R.Codes) > 0 || firstAmount(reflect.ValueOf(c.R.Boxes1099R), "r") != ""
	switch {
	case owner == OwnerJoint && c.R.Person == "" && used:
		return refuse("composite.r.person",
			"Form 1099-R part: a payout from a retirement plan or IRA belongs to one of you. Choose whose it is.")
	case owner != OwnerJoint && isFiler(c.R.Person) && c.R.Person != owner:
		return refuse("composite.r.person",
			"Form 1099-R part: this statement is %s alone, so its payout can't be %s. Make the statement joint, or enter the payout as its own Form 1099-R.",
			possessive(owner), possessive(c.R.Person))
	}
	return nil
}

func ownerWords(o string) string {
	switch o {
	case PersonTaxpayer:
		return "you"
	case PersonSpouse:
		return "your spouse"
	}
	return "both of you together"
}

// possessive names whose something is: "yours" or "your spouse's".
func possessive(person string) string {
	if person == PersonSpouse {
		return "your spouse's"
	}
	return "yours"
}

package workpaper

import (
	"fmt"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"seriextax/internal/calc"
	"seriextax/internal/model"
)

// Relationships that can make a qualifying child (IRC 152(c)(2)): a child,
// stepchild or foster child, a brother, sister, half brother or sister,
// stepbrother or stepsister, or a descendant of any of them.
var childRelations = map[string]bool{
	"son": true, "daughter": true, "stepson": true, "stepdaughter": true, "fosterChild": true,
	"brother": true, "sister": true, "halfBrother": true, "halfSister": true, "stepbrother": true,
	"stepsister": true, "grandchild": true, "niece": true, "nephew": true,
}

// Community property states, where separate returns split income by state
// rules SerieX does not cover (finding P09).
var communityProperty = map[string]string{
	"AZ": "Arizona", "CA": "California", "ID": "Idaho", "LA": "Louisiana", "NV": "Nevada",
	"NM": "New Mexico", "TX": "Texas", "WA": "Washington", "WI": "Wisconsin",
}

// qualifyingRelativeLimit is the gross income a qualifying relative must stay
// under (IRC 152(d)(1)(B)): Rev. Proc. 2024-40 sec. 2.24 for 2025, Rev. Proc.
// 2025-32 sec. 4.23 for 2026. The 2027 amount is a SerieX estimate from the
// 2026 inflation index (research deductions.medical.dependent_gross_income_limit).
var qualifyingRelativeLimit = map[int]model.Cents{2025: 520000, 2026: 530000, 2027: 550000}

// people sets the filing status, the filers and the dependents, and the
// profile's answers that the calculator reads.
func (b *builder) people() {
	pr := b.d.Sections.Profile
	pp := b.d.People
	st := pr.FilingStatus
	switch st {
	case "single", "mfj", "mfs", "hoh", "qss":
	case "":
		st = "single"
		if pr.Married != nil && *pr.Married {
			st = "mfj"
		}
		if pr.Married == nil {
			b.issue("W01", "issue:people:filingStatus", model.PersonTaxpayer, 0, "profile.filingStatus", TopicPeople,
				"Choose how you will file. Until then the return is figured as a single filer.", nil)
		} else {
			b.note(TopicChoices, "", fmt.Sprintf("No filing status was chosen, so the return uses %s.", statusWords(st)))
		}
	default:
		st = "single"
	}
	if (st == "mfj" || st == "mfs") && pp.Spouse == nil {
		b.issue("P01", "issue:people:spouse", model.PersonSpouse, 0, "people.spouse", TopicPeople,
			"Add your spouse in People. A joint or separate return needs the spouse's name and date of birth.", nil)
	}
	b.status = st
	b.married = pp.Spouse != nil && (st == "mfj" || st == "mfs" || (st == "hoh" && pr.Married != nil && *pr.Married))

	b.l.taxpayer = b.filer(pp.Taxpayer, model.PersonTaxpayer)
	if pp.Spouse != nil {
		sp := b.filer(*pp.Spouse, model.PersonSpouse)
		b.l.spouse = &sp
	} else if st == "mfj" {
		// A joint return needs a spouse: an empty one keeps the age, blindness
		// and Social Security number tests at "no" until the spouse is added.
		b.l.spouse = &calc.Person{Name: "spouse"}
	}
	b.l.tpCanBeClaimed = pr.You.CanBeClaimed
	b.l.spCanBeClaimed = pr.Spouse.CanBeClaimed
	b.l.spouseItemizes = pr.SpouseItemizes
	b.l.dualStatus = pr.DualStatusAlien
	b.l.livedApartAllYear = pr.LivedApartAllYear
	b.l.spouseNoIncome = pr.SpouseNoIncome
	b.l.dependentClaims = map[string]string{}
	for _, d := range pr.Dependents {
		if d.ClaimedBySpouse {
			b.l.dependentClaims[d.Person] = model.PersonSpouse
		}
	}
	b.l.declineACTC = pr.DeclineACTC
	b.l.noForeignTax = pr.NoForeignTaxCredit
	b.l.electItemize = pr.Deduction == "itemize"
	if pr.ForeignAccounts != nil && *pr.ForeignAccounts {
		b.l.foreign.HasAccount = true
		b.l.foreign.FBARRequired = pr.FBARRequired != nil && *pr.FBARRequired
		b.l.foreign.Countries = pr.ForeignCountries
	}
	b.l.foreign.ForeignTrust = pr.ForeignTrust != nil && *pr.ForeignTrust
	if a := pr.Refund.ApplyToNextYear; a > 0 {
		b.l.add("payments.appliedToNextYear", whoTaxpayer,
			b.section(model.SectionProfile, TopicChoices, "refund.applyToNextYear", "Refund applied to next year's estimated tax", "", a, FamilyPaid,
				to("f1040", "36", FamilyPaid)))
	}

	b.dependents()
	b.formQuestions()
	if name, ok := communityProperty[strings.ToUpper(pr.Address.State)]; ok {
		msg := fmt.Sprintf("In %s, separate returns split income by state rules that SerieX doesn't cover.", name)
		switch {
		case st == "mfs":
			b.issue("P09", "issue:people:communityProperty", model.PersonTaxpayer, 0, "profile.address.state", TopicChoices, msg, nil)
		case b.married:
			// A joint return compared with separate ones (S14).
			b.sepNote(msg + " The comparison splits each item by whose it is, so check it with the state's rules.")
		}
	}
}

func statusWords(st string) string {
	switch st {
	case "mfj":
		return "married filing jointly"
	case "mfs":
		return "married filing separately"
	case "hoh":
		return "head of household"
	case "qss":
		return "qualifying surviving spouse"
	}
	return "single"
}

// filer is the taxpayer or the spouse for the calculator.
func (b *builder) filer(p model.Person, id string) calc.Person {
	cp := calc.Person{
		Name: b.firstName(id), BirthDate: p.BirthDate, DeathDate: p.DeathDate, Blind: p.Blind,
	}
	if !validDate(p.BirthDate) {
		cp.BirthDate = ""
		b.issue("P01", "issue:people:"+id+":birthDate", id, 0, "people."+id+".birthDate", TopicPeople,
			fmt.Sprintf("%s needs a date of birth. It decides credits and the standard deduction.", capFirst(b.firstName(id))), nil)
	}
	if !validDate(p.DeathDate) {
		cp.DeathDate = ""
	}
	switch p.IDKind {
	case "ssn":
		cp.ValidSSN = true
	case "itin", "ssnNoWork":
		// An SSN that doesn't allow work is still a taxpayer identification
		// number, which is what the calculator's HasITIN test is for.
		cp.HasITIN = true
	case "":
		cp.ValidSSN = true
		b.issue("P03", "issue:people:"+id+":idKind", id, 0, "people."+id+".idKind", TopicPeople,
			fmt.Sprintf("Does %s have a Social Security number that allows work? Some credits and deductions need one.", subject(b.firstName(id))), nil)
		b.note(TopicPeople, id, fmt.Sprintf("%s Social Security number is counted as one that allows work until you answer.", capFirst(b.possessive(id))))
	}
	for _, c := range b.d.Sections.Adjustments.SelfEmployedRetirement {
		if c.Person == id && c.Amount > 0 {
			cp.CoveredByPlan = true
		}
	}
	return cp
}

func subject(name string) string {
	if name == "you" {
		return "you"
	}
	return name
}

// capFirst capitalizes the first letter, which may be more than one byte
// ("Óscar").
func capFirst(s string) string {
	r, n := utf8.DecodeRuneInString(s)
	if n == 0 || r == utf8.RuneError {
		return s
	}
	return string(unicode.ToUpper(r)) + s[n:]
}

func validDate(s string) bool {
	if s == "" {
		return false
	}
	_, err := time.Parse(time.DateOnly, s)
	return err == nil
}

// dependents decides who the household claims: qualifying children and
// qualifying relatives (IRC 152), from People and the year's profile.
func (b *builder) dependents() {
	pr := b.d.Sections.Profile
	years := map[string]*model.DependentYear{}
	for i := range pr.Dependents {
		years[pr.Dependents[i].Person] = &pr.Dependents[i]
	}
	limit := qualifyingRelativeLimit[b.year]
	for _, dep := range b.d.People.Dependents {
		dy := years[dep.ID]
		name := b.firstName(dep.ID)
		if dy != nil && dy.NotClaimed && !dy.ClaimedBySpouse {
			continue
		}
		if dy != nil && dy.Custody == "released" {
			b.note(TopicPeople, dep.ID, fmt.Sprintf("%s is claimed by the other parent (you released the claim on Form 8332), so %s isn't on this return.", name, name))
			continue
		}
		known := validDate(dep.BirthDate)
		if !known {
			b.issue("P01", "issue:people:"+dep.ID+":birthDate", dep.ID, 0, "people.dependents."+dep.ID+".birthDate", TopicPeople,
				fmt.Sprintf("%s needs a date of birth. It decides credits and the standard deduction.", name), nil)
		}
		if dep.Relationship == "" || dy == nil {
			b.issue("P02", "issue:people:"+dep.ID+":relationship", dep.ID, 0, "profile.dependents."+dep.ID, TopicPeople,
				fmt.Sprintf("Tell us how %s is related to you and how many months %s lived with you in %d.", name, name, b.year), nil)
		}
		var months int
		var student, ownSupport, jointReturn bool
		var gross model.Cents
		var support *bool
		if dy != nil {
			months, student, ownSupport, jointReturn = dy.MonthsLivedWithYou, dy.Student, dy.ProvidedOwnSupport, dy.FiledJointReturn
			gross, support = dy.GrossIncome, dy.YouProvidedSupport
			if dy.Custody == "received" {
				b.issue("P06", "issue:people:"+dep.ID+":custody", dep.ID, 0, "profile.dependents."+dep.ID+".custody", TopicPeople,
					"SerieX can't handle a child claimed with the other parent's release (Form 8332) in this version.", nil)
			}
		}
		if dep.Citizenship == "other" {
			b.note(TopicPeople, dep.ID, fmt.Sprintf("%s isn't counted as your dependent: a dependent must be a U.S. citizen, U.S. national or resident, or live in Canada or Mexico.", name))
			continue
		}
		age := b.ageAtYearEnd(dep.BirthDate)
		// A qualifying child must be younger than you, or than either of you
		// on a joint return (IRC 152(c)(3)(A)); an unknown date doesn't count
		// against the child.
		younger := true
		if known {
			younger = false
			for _, fid := range b.filerIDs() {
				if fb := b.birthDate(fid); !validDate(fb) || fb < dep.BirthDate {
					younger = true
				}
			}
		}
		ageOK := known && ((age < 19 || (age < 24 && student)) && younger || dep.Disabled)
		residence := months > 6 || b.bornThisYearAndLivedWithYou(dep.BirthDate, months)
		qc := childRelations[dep.Relationship] && ageOK && residence && !ownSupport && !jointReturn
		if dy != nil && dy.Custody == "received" {
			qc = childRelations[dep.Relationship] && ageOK && !ownSupport && !jointReturn
		}
		if !qc {
			related := dep.Relationship != "" && dep.Relationship != "none" || dep.Relationship == "none" && months == 12
			supported := support != nil && *support
			if support == nil && related {
				supported = true
				b.note(TopicPeople, dep.ID, fmt.Sprintf("We assume you paid more than half of %s support in %d. Answer in People if you didn't.", b.possessive(dep.ID), b.year))
			}
			qr := related && gross < limit && supported && !jointReturn
			if !qr {
				b.note(TopicPeople, dep.ID, notDependentReason(name, dep, months, ageOK, gross, limit, supported, related))
				continue
			}
		}
		cd := calc.Dependent{
			Name: name, BirthDate: dep.BirthDate, QualifyingChild: qc,
			CitizenOrResident: dep.Citizenship != "canadaMexico",
		}
		if !known {
			cd.BirthDate = ""
		}
		switch dep.IDKind {
		case "ssn":
			cd.ValidSSN, cd.HasTIN = true, true
		case "ssnNoWork", "itin", "atin":
			cd.HasTIN = true
		case "":
			cd.ValidSSN, cd.HasTIN = true, true
			b.issue("P03", "issue:people:"+dep.ID+":idKind", dep.ID, 0, "people.dependents."+dep.ID+".idKind", TopicPeople,
				fmt.Sprintf("Does %s have a Social Security number that allows work? The child tax credit needs one.", name), nil)
		}
		if qc && known && age >= 19 && age < 24 && student && !dep.Disabled {
			b.note(TopicPeople, dep.ID, fmt.Sprintf("%s counts as a qualifying child: a full-time student under 24.", name))
		}
		b.l.deps = append(b.l.deps, depItem{id: dep.ID, dep: cd})
	}
}

func notDependentReason(name string, dep model.Dependent, months int, ageOK bool, gross, limit model.Cents, supported, related bool) string {
	switch {
	case !related:
		return fmt.Sprintf("%s isn't counted as your dependent: someone who isn't a relative must live with you all year.", name)
	case gross >= limit:
		return fmt.Sprintf("%s isn't counted as your dependent: %s gross income (%s) is %s or more, and %s doesn't meet the tests of a qualifying child.",
			name, possessiveOf(name), money(int64(gross)), money(int64(limit)), name)
	case !supported:
		return fmt.Sprintf("%s isn't counted as your dependent: you didn't pay more than half of %s support.", name, possessiveOf(name))
	}
	return fmt.Sprintf("%s isn't counted as your dependent.", name)
}

func possessiveOf(name string) string { return name + "'s" }

// bornThisYearAndLivedWithYou: a child born during the year counts as living
// with you more than half the year when your home was the child's home more
// than half the time the child was alive (2025 Instructions for Form 1040,
// Qualifying Child, Residency test).
func (b *builder) bornThisYearAndLivedWithYou(birth string, months int) bool {
	t, err := time.Parse(time.DateOnly, birth)
	if err != nil || t.Year() != b.year {
		return false
	}
	alive := 12 - int(t.Month()) + 1
	return months*2 > alive || months >= alive
}

// filerIDs are the people filing this return.
func (b *builder) filerIDs() []string {
	if b.status == "mfj" && b.d.People.Spouse != nil {
		return []string{model.PersonTaxpayer, model.PersonSpouse}
	}
	return []string{model.PersonTaxpayer}
}

// formQuestions checks the questions printed on Form 1040 that the return
// needs answered (findings Q02 and Q03; the digital asset question, Q01, is
// settled after the documents are read).
func (b *builder) formQuestions() {
	pr := b.d.Sections.Profile
	if b.year >= 2026 {
		for _, id := range b.filerIDs() {
			fy := pr.You
			if id == model.PersonSpouse {
				fy = pr.Spouse
			}
			if fy.USStatus == nil {
				b.issue("Q02", "issue:questions:"+id+":usStatus", id, 0, "profile."+map[string]string{model.PersonTaxpayer: "you", model.PersonSpouse: "spouse"}[id]+".usStatus", TopicQuestions,
					fmt.Sprintf("Answer the new %d question about citizenship or permission to work, for each of you.", b.year), nil)
			}
		}
	}
	a := pr.Address
	if strings.TrimSpace(a.Street) == "" || strings.TrimSpace(a.City) == "" && strings.TrimSpace(a.Country) == "" {
		b.issue("Q03", "issue:people:address", model.PersonTaxpayer, 0, "profile.address", TopicPeople,
			"Add your home address. It goes on the form and picks the IRS mailing address.", nil)
	}
}

// digitalAssets settles the digital asset question: "Yes" when a Form 1099-DA
// or digital asset income is entered, else the household's answer.
func (b *builder) digitalAssets(auto bool) {
	if auto {
		yes := true
		b.res.Answers = Answers{DigitalAssets: &yes, DigitalAssetsAuto: true}
		return
	}
	b.res.Answers.DigitalAssets = b.d.Sections.Profile.DigitalAssets
	if b.res.Answers.DigitalAssets == nil {
		b.issue("Q01", "issue:questions:digitalAssets", model.PersonTaxpayer, 0, "profile.digitalAssets", TopicQuestions,
			"Answer the digital asset question on Form 1040.", nil)
	}
}

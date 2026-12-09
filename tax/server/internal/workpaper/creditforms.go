package workpaper

import (
	"fmt"
	"strings"

	"seriextax/internal/calc"
	"seriextax/internal/model"
)

// creditLedger holds the inputs of the credits figured on their own forms
// (calc.CreditForms: Forms 2441, 8863 and 8880 and the earned income credit),
// each tagged with whom it belongs to, so the separate returns get theirs.
type creditLedger struct {
	taxpayer, spouse calc.FilerFacts
	providers        []calc.CareProvider
	carePersons      []personItem[calc.CarePerson]
	students         []personItem[calc.Student]
	children         []personItem[calc.EICChild]
	childCare        calc.ChildCare // the household-wide Form 2441 amounts (grace period, forfeited, prior year)
	savers           calc.Savers
	eic              calc.EIC // the household-wide earned income credit answers
	// Each spouse's W-2 wages: Form 2441 line 19 of a separate return needs
	// the other spouse's earned income.
	taxpayerWages, spouseWages int64
}

// personItem is an item that belongs to one person: "taxpayer", "spouse" or a
// dependent's id.
type personItem[T any] struct {
	person string
	v      T
}

// creditFacts fills the credit forms' inputs from the people, the profile,
// the Child care and Education topics and the Forms 1098-T.
func (b *builder) creditFacts() {
	pr := b.d.Sections.Profile
	pp := b.d.People
	cl := &b.l.credits
	cl.taxpayer = filerFacts(pp.Taxpayer, pr.You)
	if pp.Spouse != nil {
		cl.spouse = filerFacts(*pp.Spouse, pr.Spouse)
	}

	// Form 2441.
	cc := b.d.Sections.Childcare
	for i, p := range cc.Providers {
		cp := calc.CareProvider{ID: p.ID, Name: p.Name, Address: p.Address, TIN: p.EIN, TaxExempt: p.TaxExempt,
			HouseholdEmployee: p.HouseholdEmployee != nil && *p.HouseholdEmployee}
		if src := b.res.Facts.Childcare.Srcs[fmt.Sprintf("providers.%d.amountPaid", i)]; src != "" {
			cp.Paid = calc.Amount{Cents: int64(p.AmountPaid), Src: src}
		}
		cl.providers = append(cl.providers, cp)
	}
	for i, p := range cc.Persons {
		person := b.personModel(p.Person)
		cp := calc.CarePerson{ID: p.Person, Disabled: p.DisabledOver12}
		if person != nil {
			cp.FirstName, cp.LastName, cp.BirthDate = person.FirstName, person.LastName, person.BirthDate
			cp.Disabled = cp.Disabled || person.Disabled
		}
		if src := b.res.Facts.Childcare.Srcs[fmt.Sprintf("persons.%d.amount", i)]; src != "" {
			cp.Expenses = calc.Amount{Cents: int64(p.Amount), Src: src}
		}
		cl.carePersons = append(cl.carePersons, personItem[calc.CarePerson]{person: p.Person, v: cp})
	}
	cl.childCare = calc.ChildCare{
		GracePeriodCarryover: b.section(model.SectionChildcare, TopicChildCare, "gracePeriodCarryover", "Last year's plan money used in the grace period", "", cc.GracePeriodCarryover, FamilyOther, via("f2441", "13", FamilyOther)),
		Forfeited:            b.section(model.SectionChildcare, TopicChildCare, "forfeited", "Plan money forfeited or carried to next year", "", cc.Forfeited, FamilyOther, via("f2441", "14", FamilyOther)),
		MFSUnmarried:         cc.MFSException,
	}
	cl.childCare.PriorYear.ExpensesPaid = b.section(model.SectionChildcare, TopicChildCare, "priorYearExpensesPaid",
		fmt.Sprintf("Care costs for %d paid in %d", b.year-1, b.year), "", cc.PriorYearExpensesPaid, FamilyOther, via("f2441", "9b", FamilyOther))
	for _, w := range b.l.w2s {
		switch w.w.owner {
		case model.PersonSpouse:
			cl.spouseWages += w.v.Wages.Cents
		case model.PersonTaxpayer:
			cl.taxpayerWages += w.v.Wages.Cents
		}
	}
	if len(cl.carePersons) > 0 {
		for _, id := range []string{model.PersonTaxpayer, model.PersonSpouse} {
			facts := cl.taxpayer
			if id == model.PersonSpouse {
				facts = cl.spouse
			}
			if facts.FullTimeStudent && b.status == "mfj" && facts.CareDeemedMonths == 0 {
				b.note(TopicChildCare, id, fmt.Sprintf("Form 2441 counts a spouse at school full time as earning $250 a month ($500 with two or more people cared for) for each month of school. SerieX doesn't know %s months of school, so none are counted.", b.possessive(id)))
			}
		}
	}

	// Form 8863: the students of the Education topic and of the Forms 1098-T.
	for _, sf := range b.res.Facts.Students {
		cl.students = append(cl.students, personItem[calc.Student]{person: sf.Person, v: b.student(sf)})
	}

	// Form 8880: ABLE contributions.
	for i, p := range b.d.Sections.IRA.People {
		a := b.section(model.SectionIRA, TopicRetirement, fmt.Sprintf("people.%d.able", i), "Contributions to your ABLE account", p.Person, p.ABLE, FamilyOther,
			via("f8880", "1", FamilyOther))
		switch p.Person {
		case model.PersonTaxpayer:
			cl.savers.Taxpayer.ABLE = a
		case model.PersonSpouse:
			cl.savers.Spouse.ABLE = a
		}
	}

	// The earned income credit: the children who may qualify, dependents or not.
	years := map[string]*model.DependentYear{}
	for i := range pr.Dependents {
		years[pr.Dependents[i].Person] = &pr.Dependents[i]
	}
	for _, dep := range pp.Dependents {
		dy := years[dep.ID]
		if !childRelations[dep.Relationship] || dy == nil || dy.Custody == "received" {
			continue
		}
		months := 0
		if dy.LivedInUS || dy.MonthsLivedWithYou > 0 && pr.Address.Country == "" {
			months = dy.MonthsLivedWithYou
		}
		if b.bornThisYearAndLivedWithYou(dep.BirthDate, dy.MonthsLivedWithYou) {
			months = 12
		}
		cl.children = append(cl.children, personItem[calc.EICChild]{person: dep.ID, v: calc.EICChild{
			ID: dep.ID, FirstName: dep.FirstName, LastName: dep.LastName, BirthDate: dep.BirthDate, Relationship: dep.Relationship,
			MonthsInUS: months, FullTimeStudent: dy.Student, Disabled: dep.Disabled,
			ValidSSN: dep.IDKind == "ssn" || dep.IDKind == "", FiledJointReturn: dy.FiledJointReturn,
		}})
	}
	home := pr.MainHomeInUS == nil && pr.Address.Country == "" || pr.MainHomeInUS != nil && *pr.MainHomeInUS
	cl.eic = calc.EIC{
		MainHomeInUS: home, LivedApartLast6Months: pr.LivedApartLast6Months,
		MarriedHOH: b.status == "hoh" && pr.Married != nil && *pr.Married, NotClaimed: pr.DeclineEIC,
	}
}

func filerFacts(p model.Person, fy model.FilerYear) calc.FilerFacts {
	f := calc.FilerFacts{FullTimeStudent: fy.Student}
	if p.Disabled {
		// Not able to care for themselves the whole year (Form 2441's deemed
		// earned income).
		f.CareDeemedMonths = 12
	}
	return f
}

// personModel is a person of the household by id.
func (b *builder) personModel(id string) *model.Person {
	switch id {
	case model.PersonTaxpayer:
		return &b.d.People.Taxpayer
	case model.PersonSpouse:
		return b.d.People.Spouse
	}
	if dep := b.dependent(id); dep != nil {
		return &dep.Person
	}
	return nil
}

// student turns a student's facts into Form 8863's input: the Education
// topic's answers and amounts, plus the Forms 1098-T (box 1 payments as
// tuition, box 5 scholarships as tax-free help).
func (b *builder) student(sf StudentFacts) calc.Student {
	s := sf.Entry
	st := calc.Student{ID: sf.Person, Name: b.firstName(sf.Person), Credit: s.Credit}
	switch sf.Person {
	case model.PersonTaxpayer:
		st.Owner = calc.Taxpayer
	case model.PersonSpouse:
		st.Owner = calc.Spouse
	default:
		st.Dependent = true
	}
	if p := b.personModel(sf.Person); p != nil {
		st.ValidSSN = p.IDKind == "ssn" || p.IDKind == ""
		st.HasTIN = st.ValidSSN || p.IDKind == "ssnNoWork" || p.IDKind == "itin" || p.IDKind == "atin"
	}
	yes := func(v *bool) bool { return v != nil && *v }
	st.AOTCClaimed4Years, st.Completed4Years, st.FelonyDrug = yes(s.AOTCClaimedFourYears), yes(s.CompletedFirstFourYears), yes(s.FelonyDrugConviction)
	st.HalfTime = yes(s.HalfTime)
	var tuition, aid []calc.Amount
	if src := sf.Srcs["tuitionAndFees"]; src != "" {
		tuition = append(tuition, calc.Amount{Cents: int64(s.TuitionAndFees), Src: src})
	}
	if src := sf.Srcs["taxFreeAid"]; src != "" {
		aid = append(aid, calc.Amount{Cents: int64(s.TaxFreeAid), Src: src})
	}
	if src := sf.Srcs["courseMaterials"]; src != "" {
		st.CourseMaterials = calc.Amount{Cents: int64(s.CourseMaterials), Src: src}
	}
	for _, in := range s.Institutions {
		st.Institutions = append(st.Institutions, calc.School{Name: in.Name, Address: in.Address, EIN: in.EIN,
			Received1098T: yes(in.Received1098T), Prior1098TBox7: yes(in.Received1098TBox7PriorYear)})
	}
	for _, t := range sf.Statements {
		if t.Payments.Cents != 0 {
			tuition = append(tuition, t.Payments)
		}
		if t.Scholarships.Cents != 0 {
			aid = append(aid, t.Scholarships)
		}
		if t.HalfTime {
			st.HalfTime = true
		}
		known := false
		for i := range st.Institutions {
			if strings.EqualFold(st.Institutions[i].Name, t.School) || t.SchoolEIN != "" && model.Digits(st.Institutions[i].EIN) == model.Digits(t.SchoolEIN) {
				st.Institutions[i].Received1098T = true
				known = true
			}
		}
		if !known {
			st.Institutions = append(st.Institutions, calc.School{Name: t.School, EIN: t.SchoolEIN, Received1098T: true})
		}
	}
	st.TuitionAndFees = b.studentSum(sf.Person, "tuition", "Tuition and required fees", tuition)
	st.TaxFreeAid = b.studentSum(sf.Person, "taxFreeAid", "Scholarships and other tax-free help", aid)
	return st
}

// studentSum adds a student's amounts from the Education topic and the Forms
// 1098-T into one amount.
func (b *builder) studentSum(person, field, label string, parts []calc.Amount) calc.Amount {
	var total int64
	var srcs []string
	for _, p := range parts {
		total += p.Cents
		srcs = append(srcs, p.Src)
	}
	switch len(srcs) {
	case 0:
		return calc.Amount{}
	case 1:
		return parts[0]
	}
	src := sectionSrc(model.SectionEducation, person+"."+field)
	b.res.Sources[src] = Source{Src: src, Kind: "sum", Section: model.SectionEducation, Topic: TopicEducation, Field: person + "." + field,
		Label: label + ", " + b.firstName(person), Document: topicTitle(TopicEducation), Owner: person, Cents: total, Family: FamilyOther,
		Parts: srcs, Note: fmt.Sprintf("Added from %d amounts.", len(srcs))}
	return calc.Amount{Cents: total, Src: src}
}

// creditForms assembles the credit forms' input of a view: on a separate
// return, each spouse's own facts and the people that return claims.
func (l *ledger) creditForms(in *calc.Input, status string, v view, deps map[string]string) calc.CreditForms {
	c := l.credits
	cf := calc.CreditForms{Taxpayer: c.taxpayer, Spouse: c.spouse, Savers: c.savers, EIC: c.eic}
	cf.ChildCare = c.childCare
	claims := func(person string) bool {
		switch {
		case v == viewReturn && status != "mfs":
			return true
		case person == model.PersonTaxpayer:
			return v != viewSepSpouse
		case person == model.PersonSpouse:
			return v == viewSepSpouse
		}
		want := model.PersonTaxpayer
		if v == viewSepSpouse {
			want = model.PersonSpouse
		}
		got := model.PersonTaxpayer
		if deps != nil && deps[person] != "" {
			got = deps[person]
		}
		return got == want
	}
	if v == viewSepSpouse {
		cf.Taxpayer, cf.Spouse = c.spouse, c.taxpayer
		cf.Savers = calc.Savers{Taxpayer: c.savers.Spouse}
	} else if v == viewSepTaxpayer || status == "mfs" {
		cf.Savers = calc.Savers{Taxpayer: c.savers.Taxpayer}
	}
	carePeople := 0
	for _, p := range c.carePersons {
		if claims(p.person) {
			cf.ChildCare.Persons = append(cf.ChildCare.Persons, p.v)
			carePeople++
		}
	}
	if carePeople > 0 || len(c.carePersons) == 0 {
		cf.ChildCare.Providers = append(cf.ChildCare.Providers, c.providers...)
	} else {
		cf.ChildCare.GracePeriodCarryover, cf.ChildCare.Forfeited, cf.ChildCare.PriorYear = calc.Amount{}, calc.Amount{}, calc.CarePriorYear{}
	}
	if in.FilingStatus == "mfs" && !c.childCare.MFSUnmarried {
		other := c.spouseWages
		if v == viewSepSpouse {
			other = c.taxpayerWages
		}
		if other > 0 {
			cf.ChildCare.SpouseEarnedIncome = calc.Amount{Cents: other}
		}
	}
	separate := v != viewReturn || status == "mfs"
	for _, s := range c.students {
		if !claims(s.person) {
			continue
		}
		st := s.v
		switch {
		case separate && st.Owner != "":
			st.Owner = calc.Taxpayer // a filer's own studies go on that filer's separate return
		case st.Owner == calc.Spouse && status != "mfj":
			continue // a spouse's studies count only on a joint return
		}
		cf.Education.Students = append(cf.Education.Students, st)
	}
	for _, ch := range c.children {
		if v == viewReturn && status != "mfs" || claims(ch.person) {
			cf.EIC.Children = append(cf.EIC.Children, ch.v)
		}
	}
	return cf
}

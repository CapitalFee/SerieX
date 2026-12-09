package findings

import (
	"fmt"
	"strings"

	"seriextax/internal/calc"
	"seriextax/internal/engine"
	"seriextax/internal/model"
	"seriextax/internal/workpaper"
)

// The P group: the people on the return (final-ux 5, P01 to P09).
func init() {
	Register(Group{ID: "P", Codes: []string{"P01", "P02", "P03", "P04", "P05", "P06", "P07", "P08", "P09"}, Find: people})
}

func people(c *Context) {
	p01BirthDate(c)
	p02Relationship(c)
	p03SSNStatus(c)
	p04ITIN(c)
	p05FilerSSN(c)
	p06Form8332(c)
	p07ChildIncome(c)
	p08HeadOfHousehold(c)
	p09CommunityProperty(c)
}

// P01 (fix): a person has no date of birth; the workpaper also uses P01 for
// a joint or separate return with no spouse in People.
func p01BirthDate(c *Context) {
	for _, is := range c.Issues("P01") {
		if is.ID == "issue:people:spouse" {
			c.Add(engine.Finding{
				ID: ID("P01", model.PersonSpouse), Code: "P01", Kind: Fix,
				Title:   "Add your spouse to People.",
				Why:     "A joint or separate return needs your spouse's name and date of birth.",
				Buttons: []engine.FindingButton{Open("Add your spouse", PersonTarget(model.PersonSpouse, ""))},
			})
			continue
		}
		p := is.Person
		c.Add(engine.Finding{
			ID: ID("P01", p), Code: "P01", Kind: Fix,
			Title:   fmt.Sprintf("%s %s a date of birth.", Cap(c.Name(p)), c.Verb(p, "needs", "need")),
			Why:     "It decides credits and the standard deduction.",
			Buttons: []engine.FindingButton{Open("Add it", PersonTarget(p, "birthDate"))},
		})
	}
}

// P02 (fix): a dependent lacks the relationship or the months lived with you.
func p02Relationship(c *Context) {
	for _, is := range c.Issues("P02") {
		dep := is.Person
		d := c.Dependent(dep)
		name := c.Name(dep)
		noRelation := d == nil || d.Relationship == ""
		noMonths := c.DependentYear(dep) == nil
		var title, field string
		switch {
		case noRelation && noMonths:
			title = fmt.Sprintf("Tell us how %s is related to you and how many months %s lived with you in %d.", name, name, c.Year)
			field = "relationship"
		case noRelation:
			title = fmt.Sprintf("Tell us how %s is related to you.", name)
			field = "relationship"
		default:
			title = fmt.Sprintf("Tell us how many months %s lived with you in %d.", name, c.Year)
			field = "monthsLivedWithYou"
		}
		c.Add(engine.Finding{
			ID: ID("P02", dep), Code: "P02", Kind: Fix, Title: title,
			Why:     fmt.Sprintf("It decides whether %s counts as your dependent.", name),
			Buttons: []engine.FindingButton{Open("Add it", PersonTarget(dep, field))},
		})
	}
}

// P03 (check): a person's Social Security number status is unknown, and a
// credit or deduction depends on it. Until answered the workpaper counts the
// number as one that allows work; the finding shows only when the other
// answer changes the money.
func p03SSNStatus(c *Context) {
	for _, is := range c.Issues("P03") {
		p := is.Person
		filer := p == model.PersonTaxpayer || p == model.PersonSpouse
		idx, claimed := c.DependentIndex(p)
		if !filer && !claimed {
			continue
		}
		q := fmt.Sprintf("%s %s have a Social Security number that allows work?", c.Verb(p, "Does", "Do"), c.Name(p))
		c.Add(engine.Finding{
			ID: ID("P03", p), Code: "P03", Kind: Check, Title: q,
			Next:    fmt.Sprintf("answer a question about %s Social Security number", c.Possessive(p)),
			Buttons: []engine.FindingButton{Answer("Answer", PersonTarget(p, "idKind"))},
		}, Stake{
			Only: true,
			Change: func(in *calc.Input) {
				if filer {
					if fp := FilerInput(in, p); fp != nil {
						fp.ValidSSN, fp.HasITIN = false, true
					}
					return
				}
				if idx < len(in.Dependents) {
					in.Dependents[idx].ValidSSN, in.Dependents[idx].HasTIN = false, true
				}
			},
			Words: func(f *engine.Finding, amount int64, base, alt *calc.Result) {
				f.Why = needsSSN(base, alt, filer)
			},
		})
	}
}

// needsSSN names what needs a Social Security number that allows work: what
// changed between your return and the return without one.
func needsSSN(base, alt *calc.Result, filer bool) string {
	changed := func(refs ...string) bool {
		for _, r := range refs {
			a, _ := LineOf(base, r)
			b, _ := LineOf(alt, r)
			if a != b {
				return true
			}
		}
		return false
	}
	switch {
	case alt == nil:
		return "Some credits and deductions need one."
	case changed("f1040:19", "f1040:28"):
		return "The child tax credit needs one."
	case changed("f1040:27a", "f1040:27"):
		return "The earned income credit needs one."
	case filer && changed("f1040:13a", "f1040:13b"):
		return "The deductions for tips, overtime and people 65 or older need one."
	}
	return "Some credits and deductions need one."
}

// P04 (note): a child gets the credit for other dependents instead of the
// child tax credit, because the child's number doesn't allow work.
func p04ITIN(c *Context) {
	t := c.Tables()
	if t == nil {
		return
	}
	for _, d := range c.Data.People.Dependents {
		cd := c.ClaimedDependent(d.ID)
		if cd == nil || !cd.QualifyingChild || cd.ValidSSN || !cd.HasTIN || !cd.CitizenOrResident || cd.BirthDate == "" {
			continue
		}
		if age, ok := c.AgeAtYearEnd(d.ID); !ok || age >= t.ChildCredit.AgeLimit.Value {
			continue
		}
		var because string
		switch d.IDKind {
		case "itin":
			because = c.Name(d.ID) + " has an individual taxpayer identification number (ITIN)"
		case "ssnNoWork":
			because = c.Possessive(d.ID) + " Social Security number doesn't allow work"
		case "atin":
			because = c.Name(d.ID) + " has an adoption taxpayer identification number (ATIN)"
		default:
			continue
		}
		c.Add(engine.Finding{
			ID: ID("P04", d.ID), Code: "P04", Kind: Note,
			Title: fmt.Sprintf("%s gets the %s credit for other dependents instead of the %s child tax credit, because %s.",
				c.Name(d.ID), Money(t.ChildCredit.PerOtherDependent.Value.Dollars()), Money(t.ChildCredit.PerChild.Value.Dollars()), because),
			Buttons: []engine.FindingButton{Explain("f1040:19")},
		})
	}
}

// P05 (check): neither filer has a Social Security number that allows work,
// so a child who would get the child tax credit gets less. It shows only
// when a filer's number would change the money.
func p05FilerSSN(c *Context) {
	for _, p := range c.Filers() {
		if fp := FilerInput(&c.Input, p); fp == nil || fp.ValidSSN {
			return
		}
	}
	t := c.Tables()
	child := false
	for _, d := range c.Data.People.Dependents {
		cd := c.ClaimedDependent(d.ID)
		if cd == nil || !cd.QualifyingChild || !cd.ValidSSN || cd.BirthDate == "" || t == nil {
			continue
		}
		if age, ok := c.AgeAtYearEnd(d.ID); ok && age < t.ChildCredit.AgeLimit.Value {
			child = true
		}
	}
	if !child {
		return
	}
	who := "at least one of you needs"
	if !c.Joint() {
		who = "you need"
	}
	c.Add(engine.Finding{
		ID: ID("P05", "filers"), Code: "P05", Kind: Check,
		Title:   fmt.Sprintf("To claim the child tax credit, %s a Social Security number that allows work, issued by the due date.", who),
		Buttons: []engine.FindingButton{Answer("Answer", PersonTarget(model.PersonTaxpayer, "idKind"))},
	}, Stake{
		Only:   true,
		Change: func(in *calc.Input) { in.Taxpayer.ValidSSN, in.Taxpayer.HasITIN = true, false },
	})
}

// P06 (not covered): a child claimed with the other parent's release (Form 8332).
func p06Form8332(c *Context) {
	for _, is := range c.Issues("P06") {
		c.Add(engine.Finding{
			ID: ID("P06", is.Person), Code: "P06", Kind: NotCovered,
			Title:   "SerieX can't handle a child claimed with the other parent's release (Form 8332) in this version.",
			Buttons: []engine.FindingButton{LearnMore(HelpForm8332)},
		})
	}
}

// P07 (note): a dependent with income of their own may need a separate
// return. The household file keeps a dependent's gross income (asked for the
// income test of a qualifying relative), not the investment income alone, so
// the words say what is known: over the standard deduction a return is
// needed; for a child the kiddie-tax age, over the Form 8615 threshold it is
// needed when the income is investment income.
func p07ChildIncome(c *Context) {
	t := c.Tables()
	if t == nil {
		return
	}
	basic := t.Standard.Basic.Value.Single.Dollars()
	kiddie := t.Kiddie.UnearnedIncomeThreshold.Value.Dollars()
	for _, d := range c.Data.People.Dependents {
		dy := c.DependentYear(d.ID)
		if dy == nil || c.ClaimedDependent(d.ID) == nil {
			continue
		}
		gross := Dollars(int64(dy.GrossIncome))
		if gross <= 0 {
			continue
		}
		name := c.Name(d.ID)
		age, known := c.AgeAtYearEnd(d.ID)
		kiddieAge := known && (age < 19 || age < 24 && dy.Student)
		var title, why string
		switch {
		case gross > basic:
			title = fmt.Sprintf("%s had %s of income.", Cap(name), Money(gross))
			why = fmt.Sprintf("%s needs a separate return, which SerieX doesn't prepare.", Cap(name))
		case kiddieAge && gross > kiddie:
			title = fmt.Sprintf("%s had %s of income.", Cap(name), Money(gross))
			why = fmt.Sprintf("If it's investment income, %s may need a separate return (Form 8615), which SerieX doesn't prepare.", name)
		default:
			continue
		}
		c.Add(engine.Finding{
			ID: ID("P07", d.ID), Code: "P07", Kind: Note, Title: title, Why: why,
			Buttons: []engine.FindingButton{LearnMore(HelpForm8615)},
		})
	}
}

// P08 (check): a single filer with a person who may make them head of
// household. It shows until the household says it didn't pay more than half
// the cost of the home, and only when head of household changes the money.
func p08HeadOfHousehold(c *Context) {
	pr := c.Data.Sections.Profile
	if c.Status() != "single" || pr.Married != nil && *pr.Married {
		return
	}
	if pr.PaidOverHalfHomeCost != nil && !*pr.PaidOverHalfHomeCost {
		return
	}
	if !hasQualifyingPerson(c) {
		return
	}
	why := "Answer 2 questions."
	button := Answer("Answer", TopicTarget(workpaper.TopicPeople, "profile.paidOverHalfHomeCost"))
	if pr.PaidOverHalfHomeCost != nil {
		why = "Choose it as your filing status in People and filing status."
		button = Open("Choose it", TopicTarget(workpaper.TopicPeople, "profile.filingStatus"))
	}
	c.Add(engine.Finding{
		ID: ID("P08", "headOfHousehold"), Code: "P08", Kind: Check,
		Title:   "You may be able to file as head of household, which has a larger standard deduction.",
		Why:     why,
		Buttons: []engine.FindingButton{button},
	}, Stake{Only: true, Change: func(in *calc.Input) { in.FilingStatus = "hoh" }})
}

// hasQualifyingPerson: a claimed dependent who can make a single filer head
// of household (Pub. 501, Table 4): a qualifying child; a parent the filer
// claims; another relative the filer claims who lived with the filer more
// than half the year.
func hasQualifyingPerson(c *Context) bool {
	for _, d := range c.Data.People.Dependents {
		cd := c.ClaimedDependent(d.ID)
		if cd == nil {
			continue
		}
		if cd.QualifyingChild {
			return true
		}
		switch d.Relationship {
		case "parent", "stepparent":
			return true
		case "", "none":
			continue
		}
		if dy := c.DependentYear(d.ID); dy != nil && dy.MonthsLivedWithYou > 6 {
			return true
		}
	}
	return false
}

// P09 (not covered): married filing separately in a community property state.
func p09CommunityProperty(c *Context) {
	for range c.Issues("P09") {
		st := strings.ToUpper(strings.TrimSpace(c.Data.Sections.Profile.Address.State))
		name := communityProperty[st]
		if name == "" {
			name = "your state"
		}
		c.Add(engine.Finding{
			ID: ID("P09", st), Code: "P09", Kind: NotCovered,
			Title:   fmt.Sprintf("In %s, separate returns split income by state rules that SerieX doesn't cover.", name),
			Buttons: []engine.FindingButton{LearnMore(HelpCommunityProperty)},
		})
	}
}

// communityProperty are the community property states (P09).
var communityProperty = map[string]string{
	"AZ": "Arizona", "CA": "California", "ID": "Idaho", "LA": "Louisiana", "NV": "Nevada",
	"NM": "New Mexico", "TX": "Texas", "WA": "Washington", "WI": "Wisconsin",
}

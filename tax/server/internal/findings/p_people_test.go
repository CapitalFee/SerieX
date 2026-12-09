package findings

import (
	"strings"
	"testing"

	"seriextax/internal/engine"
)

func TestP01BirthDate(t *testing.T) {
	hh := newSingleParent(t, `{
	 "taxpayer": {"firstName":"","lastName":"Ruiz","idKind":"ssn"}, "spouse": null,
	 "dependents": [{"id":"mia","firstName":"Mia","lastName":"Ruiz","idKind":"ssn","relationship":"daughter","citizenship":"usCitizen"}]}`, singleParentProfile)
	res := hh.figure()
	f := wantFinding(t, res, "P01:taxpayer", Fix, "You need a date of birth.", "It decides credits and the standard deduction.")
	if len(f.Buttons) != 1 || f.Buttons[0].Label != "Add it" || f.Target == nil || *f.Target != (engine.Target{Kind: TargetPeople, Person: "taxpayer", Field: "birthDate"}) {
		t.Errorf("P01 buttons %+v target %+v", f.Buttons, f.Target)
	}
	wantFinding(t, res, "P01:mia", Fix, "Mia needs a date of birth.", "It decides credits and the standard deduction.")

	// a joint return with no spouse in People
	hh.putSection(0, "people", singleParentPeople)
	hh.putSection(2026, "profile", strings.Replace(singleParentProfile, `"married": false, "filingStatus": "single"`, `"married": true, "filingStatus": "mfj"`, 1))
	res = hh.figure()
	wantFinding(t, res, "P01:spouse", Fix, "Add your spouse to People.", "A joint or separate return needs your spouse's name and date of birth.")
	wantNone(t, res, "P02")
}

func TestP02Relationship(t *testing.T) {
	hh := newSingleParent(t, strings.Replace(singleParentPeople, `"relationship":"daughter",`, ``, 1),
		strings.Replace(singleParentProfile, `"dependents": [{"person":"mia","monthsLivedWithYou":12,"livedInUs":true}]`, `"dependents": []`, 1))
	res := hh.figure()
	f := wantFinding(t, res, "P02:mia", Fix, "Tell us how Mia is related to you and how many months Mia lived with you in 2026.",
		"It decides whether Mia counts as your dependent.")
	if f.Target.Field != "relationship" || f.Target.Person != "mia" {
		t.Errorf("P02 target %+v", f.Target)
	}
	hh.putSection(0, "people", singleParentPeople)
	res = hh.figure()
	f = wantFinding(t, res, "P02:mia", Fix, "Tell us how many months Mia lived with you in 2026.", "It decides whether Mia counts as your dependent.")
	if f.Target.Field != "monthsLivedWithYou" {
		t.Errorf("P02 target %+v", f.Target)
	}
	hh.putSection(2026, "profile", singleParentProfile)
	wantNone(t, hh.figure(), "P02")
}

func TestP03SSNStatus(t *testing.T) {
	hh := newFerrante(t)
	people := strings.Replace(ferrantePeople, `"birthDate":"2011-09-15","idKind":"ssn"`, `"birthDate":"2011-09-15","idKind":""`, 1)
	people = strings.Replace(people, `"birthDate":"2007-05-02","idKind":"ssn"`, `"birthDate":"2007-05-02","idKind":""`, 1)
	people = strings.Replace(people, `"birthDate":"1964-03-12","idKind":"ssn"`, `"birthDate":"1964-03-12","idKind":""`, 1)
	hh.putSection(0, "people", people)
	res := hh.figure()
	f := wantFinding(t, res, "P03:sofia", Check, "Does Sofia have a Social Security number that allows work?", "The child tax credit needs one.")
	if f.AtStake != 1700 {
		t.Errorf("P03 Sofia at stake %d, want $1,700 (the $2,200 child tax credit against the $500 credit)", f.AtStake)
	}
	if f.Buttons[0].ID != ButtonAnswer || f.Buttons[0].Target.Field != "idKind" || f.Buttons[len(f.Buttons)-1].ID != ButtonMarkChecked ||
		f.Next != "answer a question about Sofia's Social Security number" {
		t.Errorf("P03 buttons %+v next %q", f.Buttons, f.Next)
	}
	// Leo (19) gets the $500 credit with any number, and Maria's number is
	// enough for the child tax credit on a joint return: nothing at stake.
	if findingByID(res, "P03:leo") != nil || findingByID(res, "P03:taxpayer") != nil {
		t.Errorf("P03 for Leo or Harold although nothing depends on the answer")
	}

	// a single filer whose own number decides the child tax credit
	hh2 := newSingleParent(t, strings.Replace(singleParentPeople, `"birthDate":"1990-04-02","idKind":"ssn"`, `"birthDate":"1990-04-02","idKind":""`, 1), singleParentProfile)
	res = hh2.figure()
	f = wantFinding(t, res, "P03:taxpayer", Check, "Does Ana have a Social Security number that allows work?", "The child tax credit needs one.")
	if f.AtStake <= 0 {
		t.Errorf("P03 Ana at stake %d", f.AtStake)
	}
}

func TestP04ITIN(t *testing.T) {
	hh := newFerrante(t)
	hh.putSection(0, "people", strings.Replace(ferrantePeople, `"birthDate":"2011-09-15","idKind":"ssn"`, `"birthDate":"2011-09-15","idKind":"itin"`, 1))
	res := hh.figure()
	f := wantFinding(t, res, "P04:sofia", Note,
		"Sofia gets the $500 credit for other dependents instead of the $2,200 child tax credit, because Sofia has an individual taxpayer identification number (ITIN).", "")
	if f.Buttons[0].ID != ButtonExplain || f.Buttons[0].Target.Line != "f1040:19" || f.Blocks {
		t.Errorf("P04 %+v", f)
	}
	hh.putSection(0, "people", strings.Replace(ferrantePeople, `"birthDate":"2011-09-15","idKind":"ssn"`, `"birthDate":"2011-09-15","idKind":"ssnNoWork"`, 1))
	wantFinding(t, hh.figure(), "P04:sofia", Note,
		"Sofia gets the $500 credit for other dependents instead of the $2,200 child tax credit, because Sofia's Social Security number doesn't allow work.", "")
	// Leo is 19: the $500 credit is all he could get, so no note
	hh.putSection(0, "people", strings.Replace(ferrantePeople, `"birthDate":"2007-05-02","idKind":"ssn"`, `"birthDate":"2007-05-02","idKind":"itin"`, 1))
	wantNone(t, hh.figure(), "P04")
}

func TestP05FilerSSN(t *testing.T) {
	hh := newSingleParent(t, strings.Replace(singleParentPeople, `"birthDate":"1990-04-02","idKind":"ssn"`, `"birthDate":"1990-04-02","idKind":"itin"`, 1), singleParentProfile)
	res := hh.figure()
	f := wantFinding(t, res, "P05:filers", Check,
		"To claim the child tax credit, you need a Social Security number that allows work, issued by the due date.", "")
	if f.AtStake <= 0 || f.Buttons[0].Target.Person != "taxpayer" {
		t.Errorf("P05 %+v", f)
	}
	// a joint return where neither spouse has one
	hh2 := newFerrante(t)
	people := strings.Replace(ferrantePeople, `"birthDate":"1964-03-12","idKind":"ssn"`, `"birthDate":"1964-03-12","idKind":"itin"`, 1)
	people = strings.Replace(people, `"birthDate":"1966-07-20","idKind":"ssn"`, `"birthDate":"1966-07-20","idKind":"itin"`, 1)
	hh2.putSection(0, "people", people)
	wantFinding(t, hh2.figure(), "P05:filers", Check,
		"To claim the child tax credit, at least one of you needs a Social Security number that allows work, issued by the due date.", "")
	// one spouse with a number is enough
	hh2.putSection(0, "people", strings.Replace(ferrantePeople, `"birthDate":"1964-03-12","idKind":"ssn"`, `"birthDate":"1964-03-12","idKind":"itin"`, 1))
	wantNone(t, hh2.figure(), "P05")
}

func TestP06Form8332(t *testing.T) {
	hh := newSingleParent(t, singleParentPeople, strings.Replace(singleParentProfile, `"monthsLivedWithYou":12,"livedInUs":true`, `"monthsLivedWithYou":2,"livedInUs":true,"custody":"received"`, 1))
	f := wantFinding(t, hh.figure(), "P06:mia", NotCovered,
		"SerieX can't handle a child claimed with the other parent's release (Form 8332) in this version.", "")
	if f.Buttons[0].ID != ButtonLearnMore || f.Target.Kind != TargetHelp || f.Target.Topic != HelpForm8332 {
		t.Errorf("P06 %+v", f)
	}
}

func TestP07ChildIncome(t *testing.T) {
	hh := newFerrante(t)
	hh.putSection(2026, "profile", strings.Replace(ferranteProfile, `{"person":"leo","monthsLivedWithYou":12,"livedInUs":true,"student":true}`,
		`{"person":"leo","monthsLivedWithYou":12,"livedInUs":true,"student":true,"grossIncome":310000}`, 1))
	f := wantFinding(t, hh.figure(), "P07:leo", Note, "Leo had $3,100 of income.",
		"If it's investment income, Leo may need a separate return (Form 8615), which SerieX doesn't prepare.")
	if f.Target.Topic != HelpForm8615 {
		t.Errorf("P07 target %+v", f.Target)
	}
	hh.putSection(2026, "profile", strings.Replace(ferranteProfile, `{"person":"leo","monthsLivedWithYou":12,"livedInUs":true,"student":true}`,
		`{"person":"leo","monthsLivedWithYou":12,"livedInUs":true,"student":true,"grossIncome":1700000}`, 1))
	wantFinding(t, hh.figure(), "P07:leo", Note, "Leo had $17,000 of income.", "Leo needs a separate return, which SerieX doesn't prepare.")
	hh.putSection(2026, "profile", strings.Replace(ferranteProfile, `{"person":"leo","monthsLivedWithYou":12,"livedInUs":true,"student":true}`,
		`{"person":"leo","monthsLivedWithYou":12,"livedInUs":true,"student":true,"grossIncome":250000}`, 1))
	wantNone(t, hh.figure(), "P07")
}

func TestP08HeadOfHousehold(t *testing.T) {
	hh := newSingleParent(t, singleParentPeople, singleParentProfile)
	res := hh.figure()
	f := wantFinding(t, res, "P08:headOfHousehold", Check,
		"You may be able to file as head of household, which has a larger standard deduction.", "Answer 2 questions.")
	if f.AtStake <= 0 || f.Buttons[0].ID != ButtonAnswer || f.Buttons[0].Target.Field != "profile.paidOverHalfHomeCost" {
		t.Errorf("P08 %+v", f)
	}
	// answered yes: choose the status; answered no: nothing to say
	hh.putSection(2026, "profile", strings.Replace(singleParentProfile, `"married": false,`, `"married": false, "paidOverHalfHomeCost": true,`, 1))
	f = wantFinding(t, hh.figure(), "P08:headOfHousehold", Check,
		"You may be able to file as head of household, which has a larger standard deduction.", "Choose it as your filing status in People and filing status.")
	if f.Buttons[0].Target.Field != "profile.filingStatus" {
		t.Errorf("P08 target %+v", f.Buttons[0].Target)
	}
	hh.putSection(2026, "profile", strings.Replace(singleParentProfile, `"married": false,`, `"married": false, "paidOverHalfHomeCost": false,`, 1))
	wantNone(t, hh.figure(), "P08")
	// head of household already
	hh.putSection(2026, "profile", strings.Replace(singleParentProfile, `"filingStatus": "single"`, `"filingStatus": "hoh", "paidOverHalfHomeCost": true`, 1))
	wantNone(t, hh.figure(), "P08")
}

func TestP09CommunityProperty(t *testing.T) {
	hh := newFerrante(t)
	profile := strings.Replace(ferranteProfile, `"filingStatus": "mfj"`, `"filingStatus": "mfs"`, 1)
	hh.putSection(2026, "profile", strings.Replace(profile, `"state":"OR","zip":"97202"`, `"state":"AZ","zip":"85001"`, 1))
	f := wantFinding(t, hh.figure(), "P09:AZ", NotCovered, "In Arizona, separate returns split income by state rules that SerieX doesn't cover.", "")
	if f.Target.Topic != HelpCommunityProperty || !f.Blocks {
		t.Errorf("P09 %+v", f)
	}
	hh.putSection(2026, "profile", profile)
	wantNone(t, hh.figure(), "P09")
}

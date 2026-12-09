package workpaper

import (
	"fmt"
	"strings"
	"testing"

	"seriextax/internal/model"
)

func person(id, first, birth, rel, idKind, citizenship string) string {
	return fmt.Sprintf(`{"id":%q,"firstName":%q,"middleInitial":"","lastName":"Okafor","suffix":"","birthDate":%q,"deathDate":"","idKind":%q,"blind":false,"disabled":false,"relationship":%q,"citizenship":%q}`,
		id, first, birth, idKind, rel, citizenship)
}

func depYear(id string, months int, student bool, income int, support string, custody string) string {
	return fmt.Sprintf(`{"person":%q,"notClaimed":false,"monthsLivedWithYou":%d,"livedInUs":true,"student":%v,"providedOwnSupport":false,"youProvidedSupport":%s,"grossIncome":%d,"filedJointReturn":false,"custody":%q}`,
		id, months, student, support, income, custody)
}

// TestDependents decides who the household claims (IRC 152): qualifying
// children by relationship, residence, age and support, and qualifying
// relatives by gross income and support.
func TestDependents(t *testing.T) {
	deps := []string{
		person("d-ada", "Ada", "2010-02-01", "daughter", "ssn", "usCitizen"),     // 16: child tax credit
		person("d-ben", "Ben", "2005-03-01", "son", "ssn", "usCitizen"),          // 21, not a student, $4,000: qualifying relative
		person("d-cal", "Cal", "2004-04-01", "son", "ssn", "usCitizen"),          // 22, a student: qualifying child
		person("d-dee", "Dee", "1950-05-01", "parent", "ssn", "usCitizen"),       // a parent living elsewhere, $3,000: qualifying relative
		person("d-eli", "Eli", "2000-06-01", "nephew", "ssn", "usCitizen"),       // 26, $9,000: not a dependent
		person("d-fay", "Fay", "2018-07-01", "daughter", "ssn", "usCitizen"),     // released to the other parent
		person("d-gus", "Gus", "1990-08-01", "none", "ssn", "usCitizen"),         // not a relative, lived here all year
		person("d-hal", "Hal", "2026-08-01", "daughter", "applied", "usCitizen"), // born in August, home since
		person("d-ivy", "Ivy", "2012-09-01", "niece", "ssn", "other"),            // not a U.S. person: not a dependent
		person("d-jo", "Jo", "2015-10-01", "son", "", "usCitizen"),               // number kind unknown
		person("d-kim", "Kim", "2012-11-01", "", "ssn", "usCitizen"),             // relationship missing
		person("d-lu", "Lu", "2016-12-01", "son", "itin", "usCitizen"),           // claimed with the other parent's release
		person("d-max", "Max", "", "son", "ssn", "usCitizen"),                    // no date of birth: a qualifying relative until it is known
		person("d-ned", "Ned", "2014-01-15", "stepson", "ssn", "canadaMexico"),   // lives in Mexico
	}
	years := []string{
		depYear("d-ada", 12, false, 0, "true", ""), depYear("d-ben", 12, false, 400000, "true", ""),
		depYear("d-cal", 9, true, 0, "true", ""), depYear("d-dee", 0, false, 300000, "true", ""),
		depYear("d-eli", 12, false, 900000, "true", ""), depYear("d-fay", 12, false, 0, "true", "released"),
		depYear("d-gus", 12, false, 100000, "true", ""), depYear("d-hal", 5, false, 0, "true", ""),
		depYear("d-ivy", 12, false, 0, "true", ""), depYear("d-jo", 12, false, 0, "true", ""),
		depYear("d-kim", 12, false, 0, "true", ""), depYear("d-lu", 2, false, 0, "true", "received"),
		depYear("d-max", 12, false, 0, "true", ""), depYear("d-ned", 7, false, 0, "true", ""),
	}
	h := household{
		year: 2026,
		people: `{"taxpayer":{"firstName":"Chidi","middleInitial":"","lastName":"Okafor","suffix":"","birthDate":"1975-01-20","deathDate":"","idKind":"ssn","blind":false,"disabled":false},
			"spouse":null,"dependents":[` + strings.Join(deps, ",") + `]}`,
		sections: map[string]string{model.SectionProfile: `{"married":false,"filingStatus":"hoh","qualifyingPerson":"d-ada",
			"address":{"street":"9 Elm St","apt":"","city":"Austin","state":"TX","zip":"78701","country":"","province":"","postalCode":""},
			"you":{"occupation":"Nurse","student":false,"usStatus":true,"presidentialFund":false,"canBeClaimed":false},
			"dependents":[` + strings.Join(years, ",") + `],"digitalAssets":false,"deduction":"auto"}`},
	}
	wp, res := figure(t, h.yearData(t))
	got := map[string]bool{}
	for _, d := range wp.Input.Dependents {
		got[d.Name] = d.QualifyingChild
	}
	want := map[string]bool{"Ada": true, "Ben": false, "Cal": true, "Dee": false, "Gus": false, "Hal": true, "Jo": true, "Lu": true, "Ned": true, "Max": false}
	for name, qc := range want {
		g, ok := got[name]
		if !ok {
			t.Errorf("%s should be a dependent", name)
			continue
		}
		if g != qc {
			t.Errorf("%s qualifying child = %v, want %v", name, g, qc)
		}
	}
	for _, name := range []string{"Eli", "Fay", "Ivy", "Kim"} {
		if _, ok := got[name]; ok {
			t.Errorf("%s should not be a dependent", name)
		}
	}
	for _, d := range wp.Input.Dependents {
		switch d.Name {
		case "Hal":
			if d.HasTIN || d.ValidSSN {
				t.Errorf("Hal's number was applied for, not received: %+v", d)
			}
		case "Lu":
			if !d.HasTIN || d.ValidSSN {
				t.Errorf("Lu has an ITIN: %+v", d)
			}
		case "Ned":
			if d.CitizenOrResident {
				t.Errorf("Ned lives in Mexico: no child credit: %+v", d)
			}
		case "Jo":
			if !d.ValidSSN {
				t.Errorf("Jo's unknown number kind counts as one that allows work until answered")
			}
		}
	}
	for _, c := range []struct{ code, person string }{
		{"P01", "d-max"}, {"P02", "d-kim"}, {"P03", "d-jo"}, {"P06", "d-lu"},
	} {
		found := false
		for _, is := range wp.Issues {
			if is.Code == c.code && is.Person == c.person {
				found = true
			}
		}
		if !found {
			t.Errorf("missing %s for %s: %s", c.code, c.person, dump(wp.Issues))
		}
	}
	for _, n := range []string{
		"Eli isn't counted as your dependent: Eli's gross income ($9,000) is $5,300 or more",
		"Fay is claimed by the other parent",
		"Ivy isn't counted as your dependent: a dependent must be a U.S. citizen",
		"Cal counts as a qualifying child: a full-time student under 24.",
	} {
		if !hasNote(wp, n) {
			t.Errorf("missing note %q: %s", n, dump(wp.Notes))
		}
	}
	// The calculator counts the children for the child tax credit: Ada and Jo
	// (under 17 with a valid number); the rest with a number get $500.
	wantLine(t, res, "f1040s8", "4", 2)
	if v, _ := line(res, "f1040s8", "6"); v != 6 { // Ben, Cal, Dee, Gus, Lu (ITIN) and Max; Hal has no number yet, Ned isn't a U.S. person
		t.Errorf("other dependents %d, want 6", v)
	}
}

// TestFormQuestionsAndPeopleIssues: missing facts the findings report.
func TestFormQuestionsAndPeopleIssues(t *testing.T) {
	h := household{
		year: 2026,
		people: `{"taxpayer":{"firstName":"Rosa","middleInitial":"","lastName":"Diaz","suffix":"","birthDate":"","deathDate":"","idKind":"","blind":false,"disabled":false},
			"spouse":{"firstName":"Tomas","middleInitial":"","lastName":"Diaz","suffix":"","birthDate":"1955-02-02","deathDate":"","idKind":"itin","blind":true,"disabled":false},"dependents":[]}`,
		sections: map[string]string{model.SectionProfile: `{"married":true,"filingStatus":"",
			"address":{"street":"","apt":"","city":"","state":"","zip":"","country":"","province":"","postalCode":""},
			"you":{"occupation":"","student":false,"presidentialFund":false,"canBeClaimed":false},
			"spouse":{"occupation":"","student":false,"usStatus":true,"presidentialFund":false,"canBeClaimed":false},
			"deduction":"auto"}`},
	}
	wp, _ := figure(t, h.yearData(t))
	if wp.Input.FilingStatus != "mfj" {
		t.Errorf("a married couple with no status chosen files jointly: %q", wp.Input.FilingStatus)
	}
	if !wp.Input.Spouse.Blind || !wp.Input.Spouse.HasITIN || wp.Input.Spouse.ValidSSN {
		t.Errorf("Tomas: %+v", wp.Input.Spouse)
	}
	for _, c := range []struct{ code, id string }{
		{"P01", "issue:people:taxpayer:birthDate"}, {"P03", "issue:people:taxpayer:idKind"},
		{"Q01", "issue:questions:digitalAssets"}, {"Q02", "issue:questions:taxpayer:usStatus"}, {"Q03", "issue:people:address"},
	} {
		found := false
		for _, is := range wp.Issues {
			if is.Code == c.code && is.ID == c.id {
				found = true
			}
		}
		if !found {
			t.Errorf("missing %s %s: %s", c.code, c.id, dump(wp.Issues))
		}
	}
	for _, is := range wp.Issues {
		if is.ID == "issue:questions:spouse:usStatus" {
			t.Errorf("Tomas answered the citizenship question")
		}
	}
	if !hasNote(wp, "No filing status was chosen, so the return uses married filing jointly.") {
		t.Errorf("notes: %s", dump(wp.Notes))
	}
	// 2025 has no citizenship question.
	h.year = 2025
	h.sections[model.SectionProfile] = strings.Replace(h.sections[model.SectionProfile], `"usStatus":true,`, "", 1)
	wp, _ = figure(t, h.yearData(t))
	if hasIssue(wp, "Q02") != nil {
		t.Errorf("Q02 in 2025")
	}
	// No marriage answer and no status: W01.
	h.sections[model.SectionProfile] = strings.Replace(h.sections[model.SectionProfile], `"married":true,`, ``, 1)
	wp, _ = figure(t, h.yearData(t))
	if hasIssue(wp, "W01") == nil || wp.Input.FilingStatus != "single" {
		t.Errorf("W01: %s %s", wp.Input.FilingStatus, dump(wp.Issues))
	}
}

// TestYoungerThanEitherSpouse: on a joint return a qualifying child must be
// younger than either spouse, not both (IRC 152(c)(3)(A)); and a name that
// starts with an accented letter is capitalized whole in the messages.
func TestYoungerThanEitherSpouse(t *testing.T) {
	h := household{
		year: 2026,
		people: `{"taxpayer":{"firstName":"óscar","middleInitial":"","lastName":"Okafor","suffix":"","birthDate":"1980-02-02","deathDate":"","idKind":"ssn","blind":false,"disabled":false},
			"spouse":{"firstName":"Rita","middleInitial":"","lastName":"Okafor","suffix":"","birthDate":"2005-09-01","deathDate":"","idKind":"ssn","blind":false,"disabled":false},
			"dependents":[` + person("d-zoe", "Zoe", "2005-01-01", "sister", "ssn", "usCitizen") + `]}`,
		sections: map[string]string{model.SectionProfile: `{"married":true,"filingStatus":"mfj",
			"address":{"street":"9 Elm St","apt":"","city":"Portland","state":"OR","zip":"97201","country":"","province":"","postalCode":""},
			"you":{"occupation":"Nurse","student":false,"usStatus":true,"presidentialFund":false,"canBeClaimed":false},
			"spouse":{"occupation":"Student","student":true,"usStatus":true,"presidentialFund":false,"canBeClaimed":false},
			"dependents":[` + depYear("d-zoe", 12, true, 0, "true", "") + `],"digitalAssets":false,"deduction":"auto"}`},
	}
	// Zoe, Rita's sister and a 21-year-old student, is older than Rita but
	// younger than Óscar.
	wp, _ := figure(t, h.yearData(t))
	if len(wp.Input.Dependents) != 1 || !wp.Input.Dependents[0].QualifyingChild {
		t.Errorf("Zoe: %s", dump(wp.Input.Dependents))
	}
	// Older than both of them, she isn't a qualifying child.
	h.people = strings.Replace(h.people, `"birthDate":"1980-02-02"`, `"birthDate":"2005-06-01"`, 1)
	wp, _ = figure(t, h.yearData(t))
	for _, d := range wp.Input.Dependents {
		if d.QualifyingChild {
			t.Errorf("Zoe is older than both spouses: %s", dump(d))
		}
	}
	if capFirst("óscar") != "Óscar" || capFirst("") != "" || capFirst("ana") != "Ana" {
		t.Errorf("capFirst: %q %q", capFirst("óscar"), capFirst("ana"))
	}
	// Without his date of birth (P01), the message names him in full.
	h.people = strings.Replace(h.people, `"birthDate":"2005-06-01"`, `"birthDate":""`, 1)
	wp, _ = figure(t, h.yearData(t))
	found := false
	for _, is := range wp.Issues {
		if is.Code == "P01" && is.Person == model.PersonTaxpayer {
			found = is.Message == "Óscar needs a date of birth. It decides credits and the standard deduction."
		}
	}
	if !found {
		t.Errorf("P01 for Óscar: %s", dump(wp.Issues))
	}
}

package workpaper

import (
	"fmt"
	"strings"
	"testing"

	"seriextax/internal/calc"
	"seriextax/internal/model"
)

// TestCreditForms fills the inputs of Forms 2441 and 8863 and of the earned
// income credit from the Child care and Education topics, a Form 1098-T and
// the people, and the calculator figures them.
func TestCreditForms(t *testing.T) {
	h := household{
		year: 2026,
		people: `{"taxpayer":{"firstName":"Nia","middleInitial":"","lastName":"Brooks","suffix":"","birthDate":"1990-05-05","deathDate":"","idKind":"ssn","blind":false,"disabled":false},
			"spouse":null,"dependents":[
			{"id":"d-amy","firstName":"Amy","middleInitial":"","lastName":"Brooks","suffix":"","birthDate":"2020-03-01","deathDate":"","idKind":"ssn","blind":false,"disabled":false,"relationship":"daughter","citizenship":"usCitizen"},
			{"id":"d-sam","firstName":"Sam","middleInitial":"","lastName":"Brooks","suffix":"","birthDate":"2006-09-01","deathDate":"","idKind":"ssn","blind":false,"disabled":false,"relationship":"son","citizenship":"usCitizen"}]}`,
		sections: map[string]string{
			model.SectionProfile: `{"married":false,"filingStatus":"hoh","qualifyingPerson":"d-amy",
				"address":{"street":"3 Birch Rd","apt":"","city":"Boise","state":"ID","zip":"83702","country":"","province":"","postalCode":""},
				"you":{"occupation":"Nurse","student":false,"usStatus":true,"presidentialFund":false,"canBeClaimed":false},
				"dependents":[` + depYear("d-amy", 12, false, 0, "true", "") + `,` + depYear("d-sam", 12, true, 0, "true", "") + `],
				"digitalAssets":false,"mainHomeInUs":true,"deduction":"auto"}`,
			model.SectionChildcare: `{"providers":[{"id":"p1","name":"Little Oaks Daycare","address":"10 Main St, Boise ID","ein":"82-1234567","taxExempt":false,"householdEmployee":false,"amountPaid":540000}],
				"persons":[{"person":"d-amy","disabledOver12":false,"amount":540000}],"priorYearExpensesPaid":0,"gracePeriodCarryover":0,"forfeited":0,"mfsException":false}`,
			model.SectionEducation: `{"students":[{"person":"d-sam","institutions":[{"name":"Boise State University","address":"","ein":"","received1098T":true,"received1098TBox7PriorYear":false}],
				"aotcClaimedFourYears":false,"halfTime":true,"completedFirstFourYears":false,"felonyDrugConviction":false,
				"tuitionAndFees":0,"courseMaterials":60000,"taxFreeAid":0,"credit":"auto"}]}`,
		},
		docs: []rawDoc{
			{id: 1, kind: model.KindW2, label: "W-2 St. Luke's", owner: "taxpayer", body: `{"status":"paper","issuerName":"St. Luke's Health","issuerTin":"82-7654321",
				"box1":3800000,"box2":150000,"box3":3800000,"box4":235600,"box5":3800000,"box6":55100,"retirementPlan":false}`},
			{id: 2, kind: model.Kind1098T, label: "1098-T Boise State", owner: "d-sam", body: `{"status":"paper","issuerName":"Boise State University","issuerTin":"82-0000001",
				"box1":420000,"box5":100000,"box8":true}`},
		},
	}
	wp, res := figure(t, h.yearData(t))
	cf := wp.Input.CreditForms
	if len(cf.ChildCare.Providers) != 1 || cf.ChildCare.Providers[0].TIN != "82-1234567" || cf.ChildCare.Providers[0].Paid.Cents != 540000 {
		t.Errorf("providers: %+v", cf.ChildCare.Providers)
	}
	if len(cf.ChildCare.Persons) != 1 || cf.ChildCare.Persons[0].FirstName != "Amy" || cf.ChildCare.Persons[0].BirthDate != "2020-03-01" || cf.ChildCare.Persons[0].Expenses.Cents != 540000 {
		t.Errorf("care persons: %+v", cf.ChildCare.Persons)
	}
	if len(cf.Education.Students) != 1 {
		t.Fatalf("students: %+v", cf.Education.Students)
	}
	st := cf.Education.Students[0]
	if st.Name != "Sam" || !st.Dependent || !st.ValidSSN || !st.HalfTime || st.TuitionAndFees.Cents != 420000 || st.TaxFreeAid.Cents != 100000 || st.CourseMaterials.Cents != 60000 {
		t.Errorf("student: %+v", st)
	}
	if len(st.Institutions) != 1 || !st.Institutions[0].Received1098T {
		t.Errorf("schools: %+v", st.Institutions)
	}
	if len(cf.EIC.Children) != 2 || !cf.EIC.MainHomeInUS || cf.EIC.Children[0].MonthsInUS != 12 || !cf.EIC.Children[1].FullTimeStudent {
		t.Errorf("earned income credit: %+v", cf.EIC)
	}
	// The calculator figures the credits with these inputs.
	if _, ok := line(res, "f2441", "2"); !ok {
		if v, _ := line(res, "f1040s3", "2"); v == 0 {
			t.Errorf("no child care credit was figured")
		}
	}
	if v, _ := line(res, "f1040", "27a"); v == 0 {
		t.Errorf("no earned income credit for a $38,000 earner with two children")
	}
	if v, _ := line(res, "f8863", "1"); v == 0 {
		if v29, _ := line(res, "f1040", "29"); v29 == 0 {
			t.Errorf("no American opportunity credit for Sam")
		}
	}
	// Declining the earned income credit reaches the calculator.
	h.sections[model.SectionProfile] = strings.Replace(h.sections[model.SectionProfile], `"deduction":"auto"`, `"deduction":"auto","declineEic":true`, 1)
	wp, res = figure(t, h.yearData(t))
	if !wp.Input.CreditForms.EIC.NotClaimed {
		t.Errorf("declineEic didn't reach the input")
	}
	if v, _ := line(res, "f1040", "27a"); v != 0 {
		t.Errorf("earned income credit %d after declining it", v)
	}
}

// TestTieOut: for every line that amounts are sent to with Adds, the line
// equals the amounts added with their cents and rounded once (a line reached
// through Form 8949 or Schedule D may move by a dollar per amount). It holds
// for the boxes as built and as resolved, on a joint return, a return filed
// separately (joint amounts by share), with an extension payment, and with a
// pension whose taxable amount is less than its payout.
func TestTieOut(t *testing.T) {
	extension := ferrante()
	extension.sections[model.SectionPrint] = `{"extension":{"include":true,"paying":50000,"outOfCountry":false}}`
	pension := retiree2026()
	pension.docs[1].body = strings.Replace(pension.docs[1].body, `"box2a":2000000,`, `"box2a":1500000,`, 1)
	households := map[string]household{
		"Ferrante": ferrante(), "Ana": ana2026(`"box2":150000,"box3":2025`), "Ferrante separately": ferranteSeparately(),
		"Ferrante extension": extension, "pension": pension,
	}
	must := map[string][]string{
		"Ferrante":            {"f1040:1a", "f1040:2b", "f1040:3a", "f1040:3b", "f1040:25a"},
		"Ferrante separately": {"f1040:1a", "f1040:2b", "f1040:3a", "f1040:3b", "f1040:25a", "f1040sa:8a"},
		"Ferrante extension":  {"f1040s3:10"},
		"pension":             {"f1040:5a", "f1040:5b", "f1040:6a", "f1040:25b"},
	}
	for name, h := range households {
		t.Run(name, func(t *testing.T) {
			wp, res := figure(t, h.yearData(t))
			for _, view := range []struct {
				name  string
				boxes []BoxDestination
			}{{"boxes", wp.Boxes}, {"resolved", wp.Resolve(res)}} {
				sums := tieOut(t, view.name, view.boxes, res)
				for _, k := range must[name] {
					if sums[k] == 0 {
						t.Errorf("%s: %s isn't tied out", view.name, k)
					}
				}
				// Once the return is figured, the cash gifts the standard
				// deduction leaves to line 12f tie out with it.
				if v, _ := line(res, "f1040", "12f"); view.name == "resolved" && v != 0 && sums["f1040:12f"] == 0 {
					t.Errorf("resolved: f1040:12f isn't tied out")
				}
			}
		})
	}
}

// tieOut checks the lines that boxes add to and returns how many boxes each
// line has.
func tieOut(t *testing.T, view string, boxes []BoxDestination, res *calc.Result) map[string]int {
	t.Helper()
	type sum struct {
		cents   int64
		rows    int
		through bool
	}
	sums := map[string]*sum{}
	for _, bx := range boxes {
		if !bx.Used || bx.Adds == 0 || bx.Form == "" || bx.Line == "" {
			continue
		}
		k := bx.Form + ":" + bx.Line
		if sums[k] == nil {
			sums[k] = &sum{}
		}
		sums[k].cents += bx.Adds
		sums[k].rows++
		sums[k].through = sums[k].through || bx.Form == "f8949" || bx.Form == "f1040sd"
	}
	if len(sums) < 2 {
		t.Fatalf("%s: only %d lines to tie out", view, len(sums))
	}
	rows := map[string]int{}
	for k, s := range sums {
		rows[k] = s.rows
		parts := strings.SplitN(k, ":", 2)
		v, ok := line(res, parts[0], parts[1])
		if !ok {
			continue // a line the form leaves out (Form 1040 line 4a without exceptions)
		}
		got := (s.cents + 50) / 100
		if s.cents < 0 {
			got = -((-s.cents + 50) / 100)
		}
		diff := got - v
		if diff < 0 {
			diff = -diff
		}
		limit := int64(0)
		if s.through {
			limit = int64(s.rows)
		}
		if diff > limit {
			t.Errorf("%s: %s: the amounts add to %d, the line is %d", view, k, got, v)
		}
	}
	return rows
}

// TestAnswersAreListed: Details answers and last year's typed numbers are
// listed with the document boxes (DocumentID 0), with where they go.
func TestAnswersAreListed(t *testing.T) {
	wp, res := figure(t, ferrante().yearData(t))
	boxes := wp.Resolve(res)
	find := func(section, field string) *BoxDestination {
		for i := range boxes {
			if boxes[i].DocumentID == 0 && boxes[i].Section == section && boxes[i].Field == field {
				return &boxes[i]
			}
		}
		return nil
	}
	if bx := find(model.SectionAdjustments, "educator.0.amount"); bx == nil || bx.Form != "f1040s1" || bx.Line != "11" || !bx.Used || bx.Topic != TopicEducator {
		t.Errorf("educator answer: %+v", bx)
	}
	if bx := find(model.SectionCharity, "gifts.0.amount"); bx == nil || !strings.HasPrefix(bx.Path, "→ ") {
		t.Errorf("gift answer: %+v", bx)
	}
	if bx := find(model.SectionHSA, "people.0.contributions.0.amount"); bx == nil || !bx.Used || bx.Form != "f8889" || bx.Line != "2" {
		t.Errorf("HSA answer: %+v", bx)
	}
	if bx := find(model.SectionPrior, "agi"); bx == nil || bx.Why == "" || bx.Used {
		t.Errorf("last year's AGI: %+v", bx)
	}
	if s := wp.Sources["doc:101:box1"]; s.Document != "W-2 · Brightline Logistics" {
		t.Errorf("display name %q", s.Document)
	}
	keys := map[string]bool{}
	for _, b := range wp.Boxes {
		k := fmt.Sprintf("%d|%s|%s", b.DocumentID, b.Section, b.Field)
		if keys[k] {
			t.Errorf("listed twice: %s", k)
		}
		keys[k] = true
	}
	_ = calc.Amount{}
}

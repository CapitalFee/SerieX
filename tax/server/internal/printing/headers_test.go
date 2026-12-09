package printing

import (
	"encoding/json"
	"strings"
	"testing"

	"seriextax/internal/engine"
	"seriextax/internal/model"
)

// TestPeopleOnTheForms prints a final copy of a household whose forms name
// more people: a spouse's business (Schedule C and SE carry her name and
// number), a care provider who is a person and the child cared for (Form
// 2441), and a student (Form 8863 line 21).
func TestPeopleOnTheForms(t *testing.T) {
	requirePoppler(t)
	noFindings(t)
	f := newFixture2025(t, mar1)
	f.put(0, "people", `{
	 "taxpayer": {"firstName":"Harold","middleInitial":"J","lastName":"Ferrante","birthDate":"1964-03-12","idKind":"ssn"},
	 "spouse": {"firstName":"Maria","middleInitial":"L","lastName":"Ferrante","birthDate":"1966-07-20","idKind":"ssn"},
	 "dependents": [
	  {"id":"leo","firstName":"Leo","lastName":"Ferrante","birthDate":"2006-05-02","idKind":"ssn","relationship":"son","citizenship":"usCitizen"},
	  {"id":"sofia","firstName":"Sofia","lastName":"Ferrante","birthDate":"2017-09-15","idKind":"ssn","relationship":"daughter","citizenship":"usCitizen"}
	 ]}`)
	// A modest income, so the credits apply.
	for _, label := range []string{"W-2 Brightline Logistics", "W-2 Lakeview School District"} {
		f.updateDoc(label, func(m map[string]any) {
			m["box1"], m["box2"], m["box3"], m["box5"] = 3800000.0, 300000.0, 3800000.0, 3800000.0
			m["box4"], m["box6"] = 235600.0, 55100.0
			delete(m, "box12")
		})
	}
	f.updateDoc("Meridian Brokerage statement", func(m map[string]any) { delete(m, "r"); delete(m, "div") })
	if _, err := f.h.AddDocument(f.ctx, 2025, "1098t", "1098-T State University", "leo",
		json.RawMessage(`{"status":"paper","issuerName":"State University","issuerTin":"91-1111111","box1":600000}`)); err != nil {
		t.Fatal(err)
	}
	if _, err := f.h.AddDocument(f.ctx, 2025, "1099nec", "1099-NEC Willow Design", "spouse",
		json.RawMessage(`{"status":"paper","issuerName":"Willow Design","issuerTin":"92-2222222","box1":1500000,"reportAs":"business","businessId":"b1"}`)); err != nil {
		t.Fatal(err)
	}
	f.put(2025, "business", `{"businesses":[{"id":"b1","owner":"spouse","name":"Maria Ferrante Tutoring","description":"Tutoring",
	 "code":"611000","ein":"","address":{"street":"","apt":"","city":"","state":"","zip":"","country":"","province":"","postalCode":""},
	 "accountingMethod":"cash","accountingMethodOther":"","materiallyParticipated":true}]}`)
	f.put(2025, "childcare", `{"providers":[{"id":"p1","name":"Rosa Bianchi","address":"9 Elm St, Portland OR","ein":"","taxExempt":false,"householdEmployee":false,"amountPaid":420000}],
	 "persons":[{"person":"sofia","disabledOver12":false,"amount":420000}],"priorYearExpensesPaid":0,"gracePeriodCarryover":0,"forfeited":0,"mfsException":false}`)
	f.put(2025, "education", `{"students":[{"person":"leo","institutions":[],"aotcClaimedFourYears":false,"halfTime":true,"completedFirstFourYears":false,
	 "felonyDrugConviction":false,"tuitionAndFees":0,"courseMaterials":0,"taxFreeAid":0,"credit":"auto"}]}`)
	run, err := f.eng.Prepare(f.ctx, f.h, 2025, nil)
	if err != nil {
		t.Fatal(err)
	}
	have := map[string]bool{}
	for _, fm := range run.Calc.Forms {
		have[fm.ID+"@"+fm.Owner] = true
	}
	for _, want := range []string{"f1040sc@spouse", "f1040sse@spouse", "f2441@", "f8863@"} {
		if !have[want] {
			t.Fatalf("the return lacks %s: %v", want, have)
		}
	}
	id := ferranteIdentity()
	id.People[2].SSN = "345-67-8901" // Leo, the student
	id.CareProviders = []model.PayeeSSN{{ID: "p1", SSN: "567-89-0123"}}
	pk, err := f.p.Package(f.ctx, f.h, 2025, "", 0)
	if err != nil {
		t.Fatal(err)
	}
	var keys []string
	for _, a := range pk.Identity {
		keys = append(keys, a.Key)
	}
	if got := strings.Join(keys, " "); !strings.Contains(got, "careProvider:p1") {
		t.Errorf("identity rows %s", got)
	}
	for _, a := range pk.Identity {
		if a.Key == "ssn:spouse" && !contains(a.Forms, "Schedule C") {
			t.Errorf("Maria's number prints on %v", a.Forms)
		}
		if a.Key == "ssn:leo" && !contains(a.Forms, "Form 8863 line 21") {
			t.Errorf("Leo's number prints on %v", a.Forms)
		}
		if a.Key == "ssn:sofia" && !contains(a.Forms, "Form 2441 line 2") {
			t.Errorf("Sofia's number prints on %v", a.Forms)
		}
	}
	irs, err := f.p.Save(f.ctx, f.h, 2025, engine.SaveRequest{File: "irs", Copy: "final", Identity: id})
	if err != nil {
		t.Fatal(err)
	}
	pages := map[string][2]int{}
	j, _ := f.p.newJob(f.ctx, f.h, 2025, WhatReturn, 0)
	at := 1
	for _, part := range j.formParts(nil) {
		for _, in := range part.ins {
			rev, _ := j.revision(in.Form)
			n := len(pagesFor(in, rev))
			pages[in.Form] = [2]int{at, at + n - 1}
			at += n
		}
	}
	page := func(form string) string {
		p := pages[form]
		return squeeze(pdfText(t, irs.PDF, p[0], p[1]))
	}
	if sc := page("f1040sc"); !strings.Contains(sc, "Maria L Ferrante") || !strings.Contains(sc, "234-56-7890") || !strings.Contains(sc, "Tutoring") {
		t.Errorf("Schedule C header:\n%.600s", sc)
	}
	if se := page("f1040sse"); !strings.Contains(se, "Maria L Ferrante") || !strings.Contains(se, "234-56-7890") {
		t.Errorf("Schedule SE header:\n%.600s", se)
	}
	if c := page("f2441"); !strings.Contains(c, "Rosa Bianchi") || !strings.Contains(c, "567-89-0123") || !strings.Contains(c, "456-78-9012") ||
		!strings.Contains(c, "Harold J & Maria L Ferrante") {
		t.Errorf("Form 2441:\n%.900s", c)
	}
	if e := page("f8863"); !strings.Contains(e, "345") || !strings.Contains(e, "8901") || !strings.Contains(e, "Leo") {
		t.Errorf("Form 8863:\n%.900s", e)
	}
}

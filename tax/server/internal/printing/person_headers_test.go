package printing

import (
	"encoding/json"
	"strings"
	"testing"

	"seriextax/internal/forms"
)

// Every per-person form comes from a real joint household's calculator.
// Read the finished official PDF independently. C/SE/8606/5329 name their
// owner; Form8889 follows its instructions: name(s) from the tax return,
// with the HSA beneficiary's own Social Security number.
func TestPerPersonFormHeaders(t *testing.T) {
	requirePoppler(t)
	f := newFixture2025(t, mar1)
	f.put(0, "people", strings.ReplaceAll(strings.ReplaceAll(ferrantePeople, "1964-03-12", "1984-03-12"), "1966-07-20", "1986-07-20"))
	f.put(2025, "business", `{"businesses":[{"id":"harold-business","owner":"taxpayer","name":"Harold consulting","description":"Consulting","code":"541600","accountingMethod":"cash","materiallyParticipated":true,"grossReceipts":500000},{"id":"maria-business","owner":"spouse","name":"Maria consulting","description":"Consulting","code":"541600","accountingMethod":"cash","materiallyParticipated":true,"grossReceipts":500000}]}`)
	f.put(2025, "prior", `{"iraBasis":[{"person":"taxpayer","traditional":100000},{"person":"spouse","traditional":100000}]}`)
	f.put(2025, "ira", `{"people":[{"person":"taxpayer","yearEndValue":1000000},{"person":"spouse","yearEndValue":1000000}]}`)
	coverage := `["self","self","self","self","self","self","self","self","self","self","self","self"]`
	f.put(2025, "hsa", `{"people":[{"person":"taxpayer","coverage":`+coverage+`,"contributions":[{"date":"2025-03-01","amount":100000}]},{"person":"spouse","coverage":`+coverage+`,"contributions":[{"date":"2025-03-01","amount":100000}]}]}`)
	for _, owner := range []string{"taxpayer", "spouse"} {
		if _, err := f.h.AddDocument(f.ctx, 2025, "1099r", "Early payout", owner, json.RawMessage(`{"status":"paper","issuerName":"Bank","box1":500000,"box2a":500000,"box7":["1"],"iraSepSimple":true}`)); err != nil {
			t.Fatal(err)
		}
	}
	j, err := f.p.newJob(f.ctx, f.h, 2025, WhatReturn, 0)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]bool{"f1040sc": true, "f1040sse": true, "f8606": true, "f5329": true, "f8889": true}
	seen := map[string]bool{}
	for _, form := range j.run.Calc.Forms {
		if !want[form.ID] {
			continue
		}
		ownerName, otherName := "Harold J Ferrante", "Maria L Ferrante"
		if form.Owner == "spouse" {
			ownerName, otherName = otherName, ownerName
		}
		numbers := &numbers{ssn: map[string]string{"taxpayer": "123-45-6789", "spouse": "234-56-7890"}}
		in := j.instance(form, numbers)
		if form.ID == "f8889" {
			ownerName = j.hh.returnNames()
		}
		if in.Text["name"] != ownerName {
			t.Errorf("%s@%s header %q want %q", form.ID, form.Owner, in.Text["name"], ownerName)
		}
		if in.Text["ssn"] != numbers.ssnOf(form.Owner) {
			t.Errorf("%s@%s has the other person's number", form.ID, form.Owner)
		}
		fl, err := forms.Fill(f.ctx, 2025, in, forms.Options{})
		if err != nil {
			t.Fatal(err)
		}
		text := pdfText(t, fl.PDF, 1, 1)
		if !strings.Contains(text, ownerName) || (form.ID != "f8889" && (strings.Contains(text, otherName) || strings.Contains(text, "Harold J & Maria L"))) {
			t.Errorf("%s@%s PDF has the wrong name", form.ID, form.Owner)
		}
		seen[form.ID+"@"+form.Owner] = true
	}
	for form := range want {
		for _, owner := range []string{"taxpayer", "spouse"} {
			if !seen[form+"@"+owner] {
				t.Errorf("fixture did not produce %s@%s", form, owner)
			}
		}
	}
}

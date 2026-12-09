package printing

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"seriextax/internal/engine"
	"seriextax/internal/identity"
	"seriextax/internal/model"
	"seriextax/internal/store"
)

// The Ferrantes' 2025 return, every paper in: 2025 forms are final, so a
// final copy can be saved (2026 waits for the final 2026 forms).

const ferrante2025Profile = `{
 "married": true, "filingStatus": "mfj",
 "address": {"street":"1200 SE Lambert St","apt":"Unit 4","city":"Portland","state":"OR","zip":"97202","country":"","province":"","postalCode":""},
 "phone": "503-555-0142", "email": "ferrantes@example.com",
 "you": {"occupation":"Logistics manager"},
 "spouse": {"occupation":"Teacher"},
 "dependents": [
  {"person":"leo","monthsLivedWithYou":12,"livedInUs":true,"student":true},
  {"person":"sofia","monthsLivedWithYou":12,"livedInUs":true}
 ],
 "digitalAssets": false, "foreignAccounts": false, "foreignTrust": false,
 "deduction": "auto", "refund": {"method":"deposit"}, "designee": {"allow": false}}`

var ferrante2025Docs = []struct{ kind, label, owner, data string }{
	{"w2", "W-2 Brightline Logistics", "taxpayer", `{"status":"paper","issuerName":"Brightline Logistics","issuerTin":"12-3456789",
	  "box1":14800000,"box2":2300000,"box3":15800000,"box4":979600,"box5":15800000,"box6":229100,"box12":[{"code":"D","amount":1000000}],"retirementPlan":true}`},
	{"w2", "W-2 Lakeview School District", "spouse", `{"status":"paper","issuerName":"Lakeview School District","issuerTin":"93-1234567",
	  "box1":6100000,"box2":720000,"box3":6400000,"box4":396800,"box5":6400000,"box6":92800,"retirementPlan":true}`},
	{"composite", "Meridian Brokerage statement", "joint", `{"status":"paper","issuerName":"Meridian Brokerage","accountNumber":"4471",
	  "div":{"box1a":1200000,"box1b":1050000},
	  "int":{"box1":210000},
	  "r":{"person":"spouse","box1":800000,"box2a":800000,"box4":80000,"box7":["7"],"iraSepSimple":true}}`},
	{"1098", "1098 Harbor Bank", "joint", `{"status":"paper","issuerName":"Harbor Bank","box1":860000,"propertyTax":970000}`},
}

// mar1 is a day the 2025 return is printed: before it is due, with every 2026
// estimated tax voucher still ahead.
var mar1 = time.Date(2026, time.March, 1, 9, 0, 0, 0, time.Local)

// newFixture2025 saves the Ferrantes' 2025 return.
func newFixture2025(t testing.TB, now time.Time) *fixture {
	t.Helper()
	dir := t.TempDir()
	mgr, err := store.NewManager(dir)
	if err != nil {
		t.Fatal(err)
	}
	mgr.SetAutoBackups(false)
	mgr.SetValidator(model.Validator{})
	t.Cleanup(mgr.CloseAll)
	f := &fixture{year: 2025, t: t, mgr: mgr, ctx: context.Background(), now: now, data: dir}
	f.eng = engine.New(mgr, engine.Options{Now: func() time.Time { return f.now }})
	ids, err := identity.New(dir)
	if err != nil {
		t.Fatal(err)
	}
	f.p = New(f.eng, ids)
	id, err := mgr.Create(f.ctx, "Ferrante household", 2025, "return")
	if err != nil {
		t.Fatal(err)
	}
	if f.h, err = mgr.Open(id); err != nil {
		t.Fatal(err)
	}
	f.put(0, "people", ferrantePeople)
	f.put(2025, "profile", ferrante2025Profile)
	f.put(2025, "charity", `{"gifts":[{"id":"g1","organization":"St. Jude's","date":"2025-03-14","kind":"cash","amount":120000}]}`)
	for _, d := range ferrante2025Docs {
		if _, err := f.h.AddDocument(f.ctx, 2025, d.kind, d.label, d.owner, json.RawMessage(d.data)); err != nil {
			t.Fatalf("document %s: %v", d.label, err)
		}
	}
	return f
}

// noFindings stands in for the findings track in these tests: a return with
// no open finding (the engine otherwise reports findings as not figured yet,
// which stops a final copy).
func noFindings(t testing.TB) {
	t.Helper()
	engine.RegisterFindings(func(r *engine.Run) ([]engine.Finding, error) { return []engine.Finding{}, nil })
	t.Cleanup(func() { engine.RegisterFindings(nil) })
}

// numbersOf is a save request's identity for the Ferrantes.
func ferranteIdentity() *model.Identity {
	return &model.Identity{
		People: []model.PersonIdentity{
			{Person: "taxpayer", SSN: "123-45-6789", IPPIN: "246810"},
			{Person: "spouse", SSN: "234-56-7890"},
			{Person: "leo", SSN: "345-67-8901"},
			{Person: "sofia", SSN: "456-78-9012"},
		},
		Refund: model.BankAccount{RoutingNumber: "021000021", AccountNumber: "4400-0512-34", AccountType: "checking"},
	}
}

// rawFiles reads every section and document body of the household, and the
// household file itself, to check what was saved.
func (f *fixture) rawFiles() string {
	f.t.Helper()
	var out []byte
	years, _ := f.h.Years(f.ctx)
	for _, y := range append([]store.Year{{Year: 0}}, years...) {
		if y.Year != 0 {
			b, err := f.h.Bundle(f.ctx, y.Year)
			if err != nil {
				f.t.Fatal(err)
			}
			for _, s := range b.Sections {
				out = append(out, s.Data...)
			}
			for _, d := range b.Documents {
				out = append(out, d.Data...)
			}
			continue
		}
		s, _ := f.h.Section(f.ctx, 0, "people")
		out = append(out, s.Data...)
	}
	return string(out)
}

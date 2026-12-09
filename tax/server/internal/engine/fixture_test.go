package engine

import (
	"context"
	"encoding/json"
	"testing"

	"seriextax/internal/model"
	"seriextax/internal/store"
)

// The Ferrante household of final-ux, saved through the real store (with the
// model's validator on, so every body is a valid model body).

const ferrantePeople = `{
 "taxpayer": {"firstName":"Harold","lastName":"Ferrante","birthDate":"1964-03-12","idKind":"ssn"},
 "spouse": {"firstName":"Maria","lastName":"Ferrante","birthDate":"1966-07-20","idKind":"ssn"},
 "dependents": [
  {"id":"leo","firstName":"Leo","lastName":"Ferrante","birthDate":"2007-05-02","idKind":"ssn","relationship":"son","citizenship":"usCitizen"},
  {"id":"sofia","firstName":"Sofia","lastName":"Ferrante","birthDate":"2011-09-15","idKind":"ssn","relationship":"daughter","citizenship":"usCitizen"}
 ]}`

const ferranteProfile = `{
 "married": true, "filingStatus": "mfj",
 "address": {"street":"1200 SE Lambert St","apt":"","city":"Portland","state":"OR","zip":"97202","country":"","province":"","postalCode":""},
 "dependents": [
  {"person":"leo","monthsLivedWithYou":12,"livedInUs":true,"student":true},
  {"person":"sofia","monthsLivedWithYou":12,"livedInUs":true}
 ],
 "digitalAssets": false, "deduction": "auto"}`

const ferranteCharity = `{"gifts": [
 {"id":"g1","organization":"St. Jude's","date":"2026-03-14","kind":"cash","amount":120000},
 {"id":"g2","organization":"Food bank","date":"2026-09-28","kind":"cash","amount":50000},
 {"id":"g3","organization":"Goodwill","date":"2026-06-02","kind":"items","amount":35000,"description":"Clothes"}]}`

const ferranteAdjustments = `{"educator": [{"person":"spouse","amount":35000}]}`

var ferranteDocs = []struct{ kind, label, owner, data string }{
	{"w2", "W-2 Brightline Logistics", "taxpayer", `{"status":"estimate","estimate":{"method":"payStub","asOf":"2026-10-23"},
	  "payStub":{"payDate":"2026-10-23","frequency":"biweekly","ytdGross":13707692,"ytdFederalTax":2056154,"ytdRetirement":846154,"takeHome":400400},
	  "issuerName":"Brightline Logistics","issuerTin":"12-3456789","box1":15200000,"box2":2430000,"box3":16200000,"box4":1004400,
	  "box5":16200000,"box6":234900,"box12":[{"code":"D","amount":1000000}],"retirementPlan":true,
	  "states":[{"state":"OR","employerStateId":"","stateWages":15200000,"stateTax":1120000,"localWages":0,"localTax":0,"locality":""}]}`},
	{"w2", "W-2 Lakeview School District", "spouse", `{"status":"paper","issuerName":"Lakeview School District","issuerTin":"93-1234567",
	  "box1":6288000,"box2":750000,"box3":6588000,"box4":408456,"box5":6588000,"box6":95526,"box12":[{"code":"E","amount":300000}],"retirementPlan":true}`},
	{"composite", "Meridian Brokerage statement", "joint", `{"status":"paper","issuerName":"Meridian Brokerage","accountNumber":"4471",
	  "div":{"box1a":1284763,"box1b":1120644,"box2a":391820,"box3":41209},
	  "int":{"box1":214388,"box3":80612},
	  "b":{"sales":[{"form8949Box":"D","description":"Long-term sales, cost reported","term":"long","proceeds":14839255,"costBasis":14338831,"basisReported":true,"summary":true}],
	       "statementProceeds":14839255,"statementCostBasis":14338831},
	  "r":{"person":"spouse","box1":800000,"box2a":0,"taxableNotDetermined":true,"box4":80000,"box7":["7"],"iraSepSimple":true}}`},
	{"1098", "1098 Harbor Bank", "joint", `{"status":"paper","issuerName":"Harbor Bank","box1":840000,"propertyTax":990000}`},
	{"1098t", "1098-T State University", "leo", `{"status":"paper","issuerName":"State University","box1":1800000,"box5":500000}`},
}

// newStore makes a store in a temporary folder with the model's validator.
func newStore(t testing.TB) *store.Manager {
	t.Helper()
	mgr, err := store.NewManager(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	// The daily automatic backup runs in the background on the first change;
	// it would race with the removal of the temporary folder at the end.
	mgr.SetAutoBackups(false)
	mgr.SetValidator(model.Validator{})
	t.Cleanup(mgr.CloseAll)
	return mgr
}

// newFerrante saves the Ferrante household's 2026 return and returns it.
func newFerrante(t testing.TB, mgr *store.Manager) *store.Household {
	t.Helper()
	ctx := context.Background()
	id, err := mgr.Create(ctx, "Ferrante household", 2026, "return")
	if err != nil {
		t.Fatal(err)
	}
	h, err := mgr.Open(id)
	if err != nil {
		t.Fatal(err)
	}
	put := func(year int, name, data string) {
		t.Helper()
		if _, err := h.PutSection(ctx, year, name, 0, json.RawMessage(data)); err != nil {
			t.Fatalf("section %s: %v", name, err)
		}
	}
	put(0, "people", ferrantePeople)
	put(2026, "profile", ferranteProfile)
	put(2026, "charity", ferranteCharity)
	put(2026, "adjustments", ferranteAdjustments)
	for _, d := range ferranteDocs {
		if _, err := h.AddDocument(ctx, 2026, d.kind, d.label, d.owner, json.RawMessage(d.data)); err != nil {
			t.Fatalf("document %s: %v", d.label, err)
		}
	}
	return h
}

// docID returns the id of the document with a label.
func docID(t testing.TB, h *store.Household, year int, label string) int64 {
	t.Helper()
	ds, err := h.Documents(context.Background(), year)
	if err != nil {
		t.Fatal(err)
	}
	for _, d := range ds {
		if d.Label == label {
			return d.ID
		}
	}
	t.Fatalf("no document %q", label)
	return 0
}

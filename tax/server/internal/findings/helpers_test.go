package findings

// Test helpers shared by every test of this package (track B6b's group tests
// reuse them): a store on a temporary folder with the model's validator, the
// Ferrante household of final-ux saved through the real store, and a real
// engine with this package's List registered as its findings hook. Every
// result is figured by the real calculator.

import (
	"context"
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"

	"seriextax/internal/engine"
	"seriextax/internal/model"
	"seriextax/internal/store"
)

func TestMain(m *testing.M) {
	failHard = true // a panicking group fails the test instead of being logged
	engine.RegisterFindings(List)
	os.Exit(m.Run())
}

// fixedNow pins "today" to the design's planning date, Nov 1, 2026.
func fixedNow() time.Time { return time.Date(2026, time.November, 1, 10, 0, 0, 0, time.Local) }

// newStore makes a store in a temporary folder with the model's validator.
func newStore(t testing.TB) *store.Manager {
	t.Helper()
	mgr, err := store.NewManager(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	mgr.SetAutoBackups(false)
	mgr.SetValidator(model.Validator{})
	t.Cleanup(mgr.CloseAll)
	return mgr
}

// household is a saved household with an engine to figure it.
type household struct {
	t    testing.TB
	mgr  *store.Manager
	eng  *engine.Engine
	h    *store.Household
	year int
}

// newHousehold makes an empty household with one tax year of a kind
// ("return" or "planning").
func newHousehold(t testing.TB, year int, kind string) *household {
	t.Helper()
	mgr := newStore(t)
	id, err := mgr.Create(context.Background(), "Test household", year, kind)
	if err != nil {
		t.Fatal(err)
	}
	h, err := mgr.Open(id)
	if err != nil {
		t.Fatal(err)
	}
	return &household{t: t, mgr: mgr, eng: engine.New(mgr, engine.Options{Now: fixedNow}), h: h, year: year}
}

// putSection saves a section of a year (0: the household's people) over
// whatever was saved before.
func (hh *household) putSection(year int, name, data string) {
	hh.t.Helper()
	ctx := context.Background()
	cur, err := hh.h.Section(ctx, year, name)
	if err != nil {
		hh.t.Fatal(err)
	}
	if _, err := hh.h.PutSection(ctx, year, name, cur.Rev, json.RawMessage(data)); err != nil {
		hh.t.Fatalf("section %s: %v", name, err)
	}
}

// addDocument saves a document of the household's year and returns its id.
func (hh *household) addDocument(kind, label, owner, data string) int64 {
	hh.t.Helper()
	d, err := hh.h.AddDocument(context.Background(), hh.year, kind, label, owner, json.RawMessage(data))
	if err != nil {
		hh.t.Fatalf("document %s: %v", label, err)
	}
	return d.ID
}

// updateDocument replaces a document's body.
func (hh *household) updateDocument(id int64, data string) {
	hh.t.Helper()
	ctx := context.Background()
	cur, err := hh.h.Document(ctx, hh.year, id)
	if err != nil {
		hh.t.Fatal(err)
	}
	if _, err := hh.h.UpdateDocument(ctx, hh.year, id, cur.Rev, nil, nil, nil, json.RawMessage(data)); err != nil {
		hh.t.Fatalf("document %d: %v", id, err)
	}
}

// docID returns the id of the document with a label.
func (hh *household) docID(label string) int64 {
	hh.t.Helper()
	ds, err := hh.h.Documents(context.Background(), hh.year)
	if err != nil {
		hh.t.Fatal(err)
	}
	for _, d := range ds {
		if d.Label == label {
			return d.ID
		}
	}
	hh.t.Fatalf("no document %q", label)
	return 0
}

// figure returns the year's result of your return.
func (hh *household) figure() *engine.YearResult {
	hh.t.Helper()
	res, err := hh.eng.Year(context.Background(), hh.h, hh.year, nil)
	if err != nil {
		hh.t.Fatalf("figure %d: %v", hh.year, err)
	}
	return res
}

// figurePlan returns the result of a plan's what-if.
func (hh *household) figurePlan(req engine.PlanRequest) *engine.YearResult {
	hh.t.Helper()
	res, err := hh.eng.Year(context.Background(), hh.h, hh.year, &req)
	if err != nil {
		hh.t.Fatalf("figure plan: %v", err)
	}
	return res
}

// findingByID returns a finding by id (nil when absent).
func findingByID(res *engine.YearResult, id string) *engine.Finding {
	for i := range res.Findings {
		if res.Findings[i].ID == id {
			return &res.Findings[i]
		}
	}
	return nil
}

// findingsOf returns the findings with a code.
func findingsOf(res *engine.YearResult, code string) []engine.Finding {
	var out []engine.Finding
	for _, f := range res.Findings {
		if f.Code == code {
			out = append(out, f)
		}
	}
	return out
}

// wantNone fails when the result has a finding with one of the codes.
func wantNone(t testing.TB, res *engine.YearResult, codes ...string) {
	t.Helper()
	for _, code := range codes {
		for _, f := range findingsOf(res, code) {
			t.Errorf("unexpected %s %s: %q %q", f.Code, f.ID, f.Title, f.Why)
		}
	}
}

// wantFinding fails unless the result has the finding with this id, kind and
// words, and returns it.
func wantFinding(t testing.TB, res *engine.YearResult, id, kind, title, why string) *engine.Finding {
	t.Helper()
	f := findingByID(res, id)
	if f == nil {
		var ids []string
		for _, g := range res.Findings {
			ids = append(ids, g.ID)
		}
		t.Fatalf("no finding %s; findings: %s", id, strings.Join(ids, ", "))
	}
	if f.Kind != kind || f.Title != title || f.Why != why {
		t.Errorf("%s:\n kind %q title %q why %q\nwant kind %q title %q why %q", id, f.Kind, f.Title, f.Why, kind, title, why)
	}
	if f.Blocks != (Blocks(kind) && f.Decision == nil) {
		t.Errorf("%s blocks %v", id, f.Blocks)
	}
	return f
}

// The Ferrante household of final-ux (Portland, Oregon, joint return):
// Harold (62) at Brightline Logistics with a W-2 estimated from a pay stub,
// Maria (60) at Lakeview School District, Leo (19, a full-time student),
// Sofia (15), a Meridian brokerage statement with Maria's $8,000 IRA payout
// whose taxable amount is not determined.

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
 "you": {"usStatus": true}, "spouse": {"usStatus": true},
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

// newFerrante saves the Ferrante household's 2026 return.
func newFerrante(t testing.TB) *household {
	t.Helper()
	hh := newHousehold(t, 2026, "return")
	hh.putSection(0, "people", ferrantePeople)
	hh.putSection(2026, "profile", ferranteProfile)
	hh.putSection(2026, "charity", ferranteCharity)
	hh.putSection(2026, "adjustments", ferranteAdjustments)
	for _, d := range ferranteDocs {
		hh.addDocument(d.kind, d.label, d.owner, d.data)
	}
	return hh
}

// A single parent in Portland: Ana Ruiz (36), one W-2 of $52,000 from Rose
// City Clinic, and her daughter Mia (8).
const singleParentPeople = `{
 "taxpayer": {"firstName":"Ana","lastName":"Ruiz","birthDate":"1990-04-02","idKind":"ssn"},
 "spouse": null,
 "dependents": [{"id":"mia","firstName":"Mia","lastName":"Ruiz","birthDate":"2018-06-01","idKind":"ssn","relationship":"daughter","citizenship":"usCitizen"}]}`

const singleParentProfile = `{"married": false, "filingStatus": "single",
 "address": {"street":"12 Oak St","apt":"","city":"Portland","state":"OR","zip":"97201","country":"","province":"","postalCode":""},
 "you": {"usStatus": true}, "digitalAssets": false,
 "dependents": [{"person":"mia","monthsLivedWithYou":12,"livedInUs":true}]}`

const anaW2 = `{"status":"paper","issuerName":"Rose City Clinic","issuerTin":"91-1111111","box1":5200000,"box2":420000,
 "box3":5200000,"box4":322400,"box5":5200000,"box6":75400}`

// newSingleParent saves a 2026 return of the single parent with the people
// and profile given (variants of the ones above).
func newSingleParent(t testing.TB, people, profile string) *household {
	t.Helper()
	hh := newHousehold(t, 2026, "return")
	hh.putSection(0, "people", people)
	hh.putSection(2026, "profile", profile)
	hh.addDocument("w2", "W-2 Rose City Clinic", "taxpayer", anaW2)
	return hh
}

// itoa writes a document id the way finding ids do ("12").
func itoa(n int64) string {
	b, _ := json.Marshal(n)
	return string(b)
}

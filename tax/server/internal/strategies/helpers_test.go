package strategies

// Test helpers for every strategy file (tracks B7b and B7c reuse them): the
// Ferrante household of final-ux saved through the real store with the
// model's validator, a real engine with the clock on the design's planning
// day, and short ways to build plans and read cards.

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"seriextax/internal/apperr"
	"seriextax/internal/engine"
	"seriextax/internal/model"
	"seriextax/internal/store"
)

// designDay is the planning day of final-ux, Nov 1, 2026.
var designDay = time.Date(2026, time.November, 1, 10, 0, 0, 0, time.Local)

const fxPeople = `{
 "taxpayer": {"firstName":"Harold","lastName":"Ferrante","birthDate":"1964-03-12","idKind":"ssn"},
 "spouse": {"firstName":"Maria","lastName":"Ferrante","birthDate":"1966-07-20","idKind":"ssn"},
 "dependents": [
  {"id":"leo","firstName":"Leo","lastName":"Ferrante","birthDate":"2007-05-02","idKind":"ssn","relationship":"son","citizenship":"usCitizen"},
  {"id":"sofia","firstName":"Sofia","lastName":"Ferrante","birthDate":"2011-09-15","idKind":"ssn","relationship":"daughter","citizenship":"usCitizen"}
 ]}`

// fxData is the household a fixture saves; options change it first.
type fxData struct {
	people   string
	sections map[string]string // year sections by name
	docs     []fxDoc
	now      time.Time
}

type fxDoc struct{ kind, label, owner, data string }

// ferrante is the design's household: Harold's W-2 estimated from his pay
// stub of Oct 23, 2026, Maria's W-2, the Meridian statement, the mortgage,
// Leo's tuition, cash and item gifts, Maria's educator costs, the family HSA
// in Maria's name with $5,000 put in, and Planning details (Harold's 2025
// Social Security wages from Brightline, $158,400, and IRA balances).
func ferrante() *fxData {
	return &fxData{
		people: fxPeople,
		now:    designDay,
		sections: map[string]string{
			"profile": `{"married": true, "filingStatus": "mfj",
			 "address": {"street":"1200 SE Lambert St","apt":"","city":"Portland","state":"OR","zip":"97202","country":"","province":"","postalCode":""},
			 "dependents": [{"person":"leo","monthsLivedWithYou":12,"livedInUs":true,"student":true},{"person":"sofia","monthsLivedWithYou":12,"livedInUs":true}],
			 "digitalAssets": false, "deduction": "auto"}`,
			"charity": `{"gifts": [
			 {"id":"g1","organization":"St. Jude's","date":"2026-03-14","kind":"cash","amount":120000},
			 {"id":"g2","organization":"Food bank","date":"2026-09-28","kind":"cash","amount":50000},
			 {"id":"g3","organization":"Goodwill","date":"2026-06-02","kind":"items","amount":35000,"description":"Clothes"}]}`,
			"adjustments": `{"educator": [{"person":"spouse","amount":35000}]}`,
			"hsa": `{"people":[{"person":"spouse","coverage":["family","family","family","family","family","family","family","family","family","family","family","family"],
			 "medicareStart":"","contributions":[{"date":"2026-03-01","amount":500000,"note":""}],"fundingDistribution":0}]}`,
			"planning": `{"chosenPlan":"","takeHomeFloor":0,"investments":[],
			 "retirementBalances":[{"person":"taxpayer","kind":"traditionalIra","balance":12000000},{"person":"spouse","kind":"traditionalIra","balance":4500000}],
			 "priorSocialSecurityWages":[{"person":"taxpayer","employer":"Brightline Logistics","employerEin":"12-3456789","amount":15840000}],
			 "plannedGifts":170000,"unpaidBills":[],"stepsDone":{}}`,
		},
		docs: []fxDoc{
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
		},
	}
}

// fixture is a saved household with an engine.
type fixture struct {
	t    testing.TB
	mgr  *store.Manager
	eng  *engine.Engine
	h    *store.Household
	year int
	ctx  context.Context
}

// newFixture saves a household (the Ferrante household unless d is given)
// into a store in a temporary folder and starts an engine on it.
func newFixture(t testing.TB, d *fxData) *fixture {
	t.Helper()
	if d == nil {
		d = ferrante()
	}
	mgr, err := store.NewManager(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	mgr.SetValidator(model.Validator{})
	mgr.SetAutoBackups(false)
	t.Cleanup(mgr.CloseAll)
	ctx := context.Background()
	id, err := mgr.Create(ctx, "Test household", 2026, "return")
	if err != nil {
		t.Fatal(err)
	}
	h, err := mgr.Open(id)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := h.PutSection(ctx, 0, "people", 0, json.RawMessage(d.people)); err != nil {
		t.Fatalf("people: %v", err)
	}
	for _, name := range sortedKeys(d.sections) {
		if _, err := h.PutSection(ctx, 2026, name, 0, json.RawMessage(d.sections[name])); err != nil {
			t.Fatalf("section %s: %v", name, err)
		}
	}
	for _, doc := range d.docs {
		if _, err := h.AddDocument(ctx, 2026, doc.kind, doc.label, doc.owner, json.RawMessage(doc.data)); err != nil {
			t.Fatalf("document %s: %v", doc.label, err)
		}
	}
	now := d.now
	eng := engine.New(mgr, engine.Options{Now: func() time.Time { return now }})
	return &fixture{t: t, mgr: mgr, eng: eng, h: h, year: 2026, ctx: ctx}
}

// at returns an engine on the same store whose clock reads day (the cache
// is per engine, so the new day is figured afresh).
func (fx *fixture) at(day time.Time) *fixture {
	c := *fx
	c.eng = engine.New(fx.mgr, engine.Options{Now: func() time.Time { return day }})
	return &c
}

// plan builds a plan body.
func plan(ss ...model.Strategy) *model.Scenario {
	return &model.Scenario{Strategies: ss, Notes: ""}
}

// strategy is one strategy of a plan body (params any JSON value or a struct).
func strategy(id, typ string, params any) model.Strategy {
	return model.Strategy{ID: id, Type: typ, Enabled: true, Params: Encode(params)}
}

func off(s model.Strategy) model.Strategy { s.Enabled = false; return s }

// evaluate figures an unsaved plan through Evaluate.
func (fx *fixture) evaluate(t testing.TB, p *model.Scenario) *engine.PlanResult {
	t.Helper()
	res, err := Evaluate(fx.ctx, fx.eng, fx.h, fx.year, engine.PlanRequest{Name: "Max savings", Plan: p})
	if err != nil {
		t.Fatalf("evaluate: %v", err)
	}
	return res
}

// save saves a plan and returns its id.
func (fx *fixture) save(t testing.TB, name string, p *model.Scenario) int64 {
	t.Helper()
	s, err := fx.h.AddScenario(fx.ctx, fx.year, name, Encode(p))
	if err != nil {
		t.Fatal(err)
	}
	return s.ID
}

// catalog figures the catalog.
func (fx *fixture) catalog(t testing.TB) *engine.StrategyCatalog {
	t.Helper()
	c, err := Catalog(fx.ctx, fx.eng, fx.h, fx.year)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

// base is your return's run.
func (fx *fixture) base(t testing.TB) *engine.Run {
	t.Helper()
	r, err := fx.eng.Prepare(fx.ctx, fx.h, fx.year, nil)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

// card finds a card by its strategy id.
func card(t testing.TB, res *engine.PlanResult, id string) engine.Card {
	t.Helper()
	for _, c := range res.Cards {
		if c.ID == id {
			return c
		}
	}
	t.Fatalf("no card %s", id)
	return engine.Card{}
}

// control finds a card's control by its id.
func control(t testing.TB, c engine.Card, id string) engine.Control {
	t.Helper()
	for _, x := range c.Controls {
		if x.ID == id {
			return x
		}
	}
	t.Fatalf("card %s has no control %s", c.ID, id)
	return engine.Control{}
}

// mustFail checks an error is a 400 "invalid" (or "validation") answer at a field.
func mustFail(t testing.TB, err error, field string) {
	t.Helper()
	ae := apperr.As(err)
	if ae == nil || ae.Field != field {
		t.Fatalf("error %v, want a refusal at %s", err, field)
	}
}

// waterfallAddsUp checks the waterfall against the plan's change in tax.
func waterfallAddsUp(t testing.TB, res *engine.PlanResult) {
	t.Helper()
	var sum int64
	for _, w := range res.Waterfall {
		sum += w.Saving
	}
	if sum != -res.Result.TaxChange {
		t.Errorf("waterfall adds up to %d, the plan changes the tax by %d", sum, res.Result.TaxChange)
	}
}

// contains reports whether s holds every part.
func contains(s string, parts ...string) bool {
	for _, p := range parts {
		if !strings.Contains(s, p) {
			return false
		}
	}
	return true
}

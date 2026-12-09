package planning

// Test helpers: the Ferrante household of final-ux saved through the real
// store with the model's validator (the amounts of the sample household,
// internal/sample, with Harold's W-2 already estimated from his pay stub), a
// real engine with the clock on the design's planning day, and short ways to
// build and save plans.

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
	"seriextax/internal/strategies"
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
	sections map[string]string // 2026 sections by name
	docs     []fxDoc
	now      time.Time
}

type fxDoc struct{ kind, label, owner, data string }

// ferrante is the design's household as the sample builds it: Harold's W-2
// estimated from his pay stub of Oct 23, 2026 (4 paychecks left), Maria's
// W-2 with $4,000 in her 403(b), the Meridian statement (dividends, interest,
// long-term sales and Maria's IRA payout), the mortgage, Leo's tuition, cash
// and item gifts, Maria's educator costs, the family HSA in Maria's name with
// $6,000 put in, "Last year in 8 numbers" and Planning details (Harold's 2025
// Social Security wages from Brightline, $158,400; investments with losses;
// gifts planned anyway, $1,700; the rest of the property tax bill).
func ferrante() *fxData {
	return &fxData{
		people: fxPeople,
		now:    designDay,
		sections: map[string]string{
			"profile": `{"married": true, "filingStatus": "mfj",
			 "address": {"street":"418 Alder Lane","apt":"","city":"Portland","state":"OR","zip":"97214","country":"","province":"","postalCode":""},
			 "dependents": [{"person":"leo","monthsLivedWithYou":12,"livedInUs":true,"student":true},{"person":"sofia","monthsLivedWithYou":12,"livedInUs":true}],
			 "digitalAssets": false, "deduction": "auto"}`,
			"charity": `{"gifts": [
			 {"id":"st-jude","organization":"St. Jude's","date":"2026-03-14","kind":"cash","amount":120000},
			 {"id":"food-bank","organization":"Food bank","date":"2026-09-28","kind":"cash","amount":50000},
			 {"id":"goodwill","organization":"Goodwill","date":"2026-06-02","kind":"items","amount":35000,"description":"Clothes"}]}`,
			"adjustments": `{"educator": [{"person":"spouse","amount":35000}]}`,
			"hsa": `{"people":[{"person":"spouse","coverage":["family","family","family","family","family","family","family","family","family","family","family","family"],
			 "medicareStart":"","contributions":[{"date":"2026-04-10","amount":600000,"note":""}],"fundingDistribution":0}]}`,
			"prior": `{"agi": 22113200, "totalTax": 2773500, "fullYearReturn": true, "itemized": false}`,
			"planning": `{"chosenPlan":"","takeHomeFloor":0,
			 "investments":[
			  {"id":"intl-index","account":"Meridian joint account","description":"Total International Index Fund","term":"long","value":4120000,"costBasis":4980000},
			  {"id":"emerging","account":"Meridian joint account","description":"Emerging Markets Fund","term":"long","value":1230000,"costBasis":1810000},
			  {"id":"clean-energy","account":"Meridian joint account","description":"Clean Energy ETF","term":"short","value":690000,"costBasis":1090000},
			  {"id":"sp500","account":"Meridian joint account","description":"S&P 500 Index Fund","term":"long","value":8850000,"costBasis":5230000}],
			 "retirementBalances":[{"person":"spouse","kind":"traditionalIra","balance":6450000},{"person":"taxpayer","kind":"workplacePlan","balance":41200000}],
			 "priorSocialSecurityWages":[{"person":"taxpayer","employer":"Brightline Logistics","employerEin":"12-3456789","amount":15840000},
			  {"person":"spouse","employer":"Lakeview School District","employerEin":"93-1234567","amount":6442000}],
			 "plannedGifts":170000,
			 "unpaidBills":[{"kind":"propertyTax","description":"Rest of the 2026-27 property tax bill","amount":280000,"dueDate":"2027-02-15"}],
			 "stepsDone":{}}`,
		},
		docs: []fxDoc{
			{"w2", "W-2 Brightline Logistics", "taxpayer", `{"status":"estimate","estimate":{"method":"payStub","asOf":"2026-10-23"},
			  "payStub":{"payDate":"2026-10-23","frequency":"biweekly","ytdGross":13707692,"ytdFederalTax":2056154,"ytdRetirement":846154,"takeHome":400400},
			  "issuerName":"Brightline Logistics","issuerTin":"12-3456789","box1":15200000,"box2":2430000,"box3":16200000,"box4":1004400,
			  "box5":16200000,"box6":234900,"box12":[{"code":"D","amount":1000000}],"retirementPlan":true,
			  "states":[{"state":"OR","employerStateId":"0123456-7","stateWages":15200000,"stateTax":1120000,"localWages":0,"localTax":0,"locality":""}]}`},
			{"w2", "W-2 Lakeview School District", "spouse", `{"status":"paper","issuerName":"Lakeview School District","issuerTin":"93-1234567",
			  "box1":6288000,"box2":750000,"box3":6688000,"box4":414656,"box5":6688000,"box6":96976,"box12":[{"code":"E","amount":400000}],"retirementPlan":true,
			  "states":[{"state":"OR","employerStateId":"7654321-0","stateWages":6288000,"stateTax":565000,"localWages":0,"localTax":0,"locality":""}]}`},
			{"composite", "Meridian Brokerage statement", "joint", `{"status":"paper","issuerName":"Meridian Brokerage","issuerTin":"98-7654321","accountNumber":"4471",
			  "div":{"box1a":1284763,"box1b":1120644,"box2a":391820,"box3":41209},
			  "int":{"box1":214388,"box3":80612},
			  "b":{"sales":[{"form8949Box":"D","description":"Long-term sales, cost reported to the IRS","dateAcquired":"various","dateSold":"various","term":"long","proceeds":14839255,"costBasis":14338831,"basisReported":true,"summary":true}],
			       "statementProceeds":14839255,"statementCostBasis":14338831},
			  "r":{"person":"spouse","box1":800000,"box2a":0,"taxableNotDetermined":true,"box4":80000,"box7":["7"],"iraSepSimple":true}}`},
			{"1098", "1098 Harbor Bank", "joint", `{"status":"paper","issuerName":"Harbor Bank","issuerTin":"91-2345678","box1":840000,"box2":31250000,"propertyTax":425000}`},
			{"1098t", "1098-T State University", "leo", `{"status":"paper","issuerName":"State University","issuerTin":"93-6000123","box1":1262000,"box5":300000,"box8":true}`},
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
	for _, name := range sortedNames(d.sections) {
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

func sortedNames(m map[string]string) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	for i := 1; i < len(out); i++ {
		for j := i; j > 0 && out[j] < out[j-1]; j-- {
			out[j], out[j-1] = out[j-1], out[j]
		}
	}
	return out
}

// plan builds a plan body.
func plan(ss ...model.Strategy) *model.Scenario {
	return &model.Scenario{Strategies: ss, Notes: ""}
}

// strategy is one strategy of a plan body.
func strategy(id, typ string, params any) model.Strategy {
	return model.Strategy{ID: id, Type: typ, Enabled: true, Params: strategies.Encode(params)}
}

func off(s model.Strategy) model.Strategy { s.Enabled = false; return s }

// save saves a plan and returns its id.
func (fx *fixture) save(t testing.TB, name string, p *model.Scenario) int64 {
	t.Helper()
	s, err := fx.h.AddScenario(fx.ctx, fx.year, name, strategies.Encode(p))
	if err != nil {
		t.Fatal(err)
	}
	return s.ID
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

// withMariaStub gives Maria's W-2 her pay stub of Oct 30, 2026 (paid
// monthly), so her paychecks left and what they can carry are known.
func withMariaStub(d *fxData) *fxData {
	d.docs[1].data = `{"status":"estimate","estimate":{"method":"payStub","asOf":"2026-10-30"},
	  "payStub":{"payDate":"2026-10-30","frequency":"monthly","ytdGross":5573333,"ytdFederalTax":625000,"ytdRetirement":333333,"takeHome":383000},
	  "issuerName":"Lakeview School District","issuerTin":"93-1234567",
	  "box1":6288000,"box2":750000,"box3":6688000,"box4":414656,"box5":6688000,"box6":96976,"box12":[{"code":"E","amount":400000}],"retirementPlan":true}`
	return d
}

// optimize runs the search with a request body.
func (fx *fixture) optimize(t testing.TB, body string) *engine.OptimizeJob {
	t.Helper()
	req, err := ReadRequest([]byte(body))
	if err != nil {
		t.Fatalf("request %s: %v", body, err)
	}
	job, err := Optimize(fx.ctx, fx.eng, fx.h, fx.year, req, RunOptions{Budget: time.Minute})
	if err != nil {
		t.Fatalf("optimize %s: %v", body, err)
	}
	return job
}

// answerOf finds an answer by kind (also a kind merged into another answer).
func answerOf(job *engine.OptimizeJob, kind string) *engine.OptimizeAnswer {
	for i := range job.Answers {
		a := &job.Answers[i]
		if a.Kind == kind {
			return a
		}
		for _, m := range a.Merged {
			if m == kind {
				return a
			}
		}
	}
	return nil
}

// leftOutOf finds a "Left out, and why" line by strategy type and title part.
func leftOutOf(job *engine.OptimizeJob, typ, title string) *engine.LeftOut {
	for i := range job.LeftOut {
		l := &job.LeftOut[i]
		if l.Type == typ && strings.Contains(l.Title, title) {
			return l
		}
	}
	return nil
}

// mustFail checks an error is a 400 refusal ("invalid" or "validation") at a field.
func mustFail(t testing.TB, err error, field string) {
	t.Helper()
	ae := apperr.As(err)
	if ae == nil || ae.Field != field {
		t.Fatalf("error %v, want a refusal at %s", err, field)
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

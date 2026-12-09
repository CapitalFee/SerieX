package api

// Real HTTP requests to the real router with the round-2 routes registered,
// behind the request guard, backed by a store on a temporary folder with the
// model's validator. The household is entered through the API, as the web
// client does.

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"seriextax/internal/engine"
	"seriextax/internal/httpx"
	"seriextax/internal/model"
	"seriextax/internal/sample"
	"seriextax/internal/store"
)

type engServer struct {
	t      *testing.T
	url    string
	dir    string // the data folder
	engine *engine.Engine
}

func newEngServer(t *testing.T) *engServer {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "data")
	mgr, err := store.NewManager(dir)
	if err != nil {
		t.Fatal(err)
	}
	mgr.SetAutoBackups(false)
	mgr.SetValidator(model.Validator{})
	rt := httpx.NewRouter(mgr)
	Register(rt, mgr)
	eng := engine.New(mgr, engine.Options{Now: func() time.Time { return time.Date(2026, 11, 1, 10, 0, 0, 0, time.Local) }})
	RegisterEngine(rt, mgr, eng)
	srv := httptest.NewServer(httpx.Guard(rt.Mux, nil))
	t.Cleanup(func() {
		srv.Close()
		mgr.CloseAll()
	})
	return &engServer{t: t, url: srv.URL, dir: dir, engine: eng}
}

type engAnswer struct {
	status int
	header http.Header
	body   []byte
}

func (s *engServer) call(method, path string, body any) engAnswer {
	s.t.Helper()
	var rd io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			s.t.Fatal(err)
		}
		rd = bytes.NewReader(b)
	}
	req, err := http.NewRequest(method, s.url+path, rd)
	if err != nil {
		s.t.Fatal(err)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		s.t.Fatal(err)
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	return engAnswer{status: res.StatusCode, header: res.Header, body: b}
}

func (s *engServer) expect(a engAnswer, status int, v any) {
	s.t.Helper()
	if a.status != status {
		s.t.Fatalf("status %d, want %d: %s", a.status, status, a.body)
	}
	if v != nil {
		if err := json.Unmarshal(a.body, v); err != nil {
			s.t.Fatalf("answer is not JSON: %s", a.body)
		}
	}
}

func (s *engServer) expectError(a engAnswer, status int, code, field string) {
	s.t.Helper()
	var e struct{ Code, Error, Field string }
	s.expect(a, status, &e)
	if e.Code != code || e.Field != field || e.Error == "" {
		s.t.Fatalf("error %+v, want code %q field %q", e, code, field)
	}
}

func engRaw(s string) json.RawMessage { return json.RawMessage(s) }

// enterFerrante enters the Ferrante household's 2026 return through the API.
func (s *engServer) enterFerrante() string {
	s.t.Helper()
	var hh struct{ ID string }
	s.expect(s.call("POST", "/api/households", map[string]any{"name": "Ferrante household", "year": 2026}), 201, &hh)
	h := "/api/h/" + hh.ID
	s.expect(s.call("PUT", h+"/sections/people", map[string]any{"rev": 0, "data": engRaw(`{
	 "taxpayer": {"firstName":"Harold","lastName":"Ferrante","birthDate":"1964-03-12","idKind":"ssn"},
	 "spouse": {"firstName":"Maria","lastName":"Ferrante","birthDate":"1966-07-20","idKind":"ssn"},
	 "dependents": [{"id":"leo","firstName":"Leo","lastName":"Ferrante","birthDate":"2007-05-02","idKind":"ssn","relationship":"son","citizenship":"usCitizen"},
	  {"id":"sofia","firstName":"Sofia","lastName":"Ferrante","birthDate":"2011-09-15","idKind":"ssn","relationship":"daughter","citizenship":"usCitizen"}]}`)}), 200, nil)
	s.expect(s.call("PUT", h+"/y/2026/sections/profile", map[string]any{"rev": 0, "data": engRaw(`{"married":true,"filingStatus":"mfj",
	 "address":{"street":"1200 SE Lambert St","apt":"","city":"Portland","state":"OR","zip":"97202","country":"","province":"","postalCode":""},
	 "dependents":[{"person":"leo","monthsLivedWithYou":12,"livedInUs":true,"student":true},{"person":"sofia","monthsLivedWithYou":12,"livedInUs":true}]}`)}), 200, nil)
	docs := []map[string]any{
		{"kind": "w2", "label": "W-2 Brightline Logistics", "owner": "taxpayer", "data": engRaw(`{"status":"estimate","estimate":{"method":"payStub","asOf":"2026-10-23"},"payStub":{"payDate":"2026-10-23","frequency":"biweekly","ytdGross":13707692,"ytdFederalTax":2056154,"ytdRetirement":846154,"takeHome":400400},
		  "issuerName":"Brightline Logistics","box1":15200000,"box2":2430000,"box3":16200000,"box4":1004400,"box5":16200000,"box6":234900,
		  "box12":[{"code":"D","amount":1000000}],"retirementPlan":true}`)},
		{"kind": "w2", "label": "W-2 Lakeview School District", "owner": "spouse", "data": engRaw(`{"status":"paper","issuerName":"Lakeview School District",
		  "box1":6288000,"box2":750000,"box3":6588000,"box4":408456,"box5":6588000,"box6":95526,"retirementPlan":true}`)},
		{"kind": "composite", "label": "Meridian Brokerage statement", "owner": "joint", "data": engRaw(`{"status":"paper","issuerName":"Meridian Brokerage",
		  "div":{"box1a":1284763,"box1b":1120644,"box2a":391820,"box3":41209},"int":{"box1":214388,"box3":80612}}`)},
	}
	for _, d := range docs {
		s.expect(s.call("POST", h+"/y/2026/documents", d), 201, nil)
	}
	return hh.ID
}

func TestEngineRoutes(t *testing.T) {
	s := newEngServer(t)
	hid := s.enterFerrante()
	y := "/api/h/" + hid + "/y/2026"

	// your return
	var res engine.YearResult
	s.expect(s.call("GET", y+"/result", nil), 200, &res)
	if res.Year != 2026 || res.Household != hid || len(res.Forms) < 3 || res.Forms[0].ID != "f1040" || len(res.Summary) != 11 || res.Key == "" {
		t.Fatalf("result: year %d household %q forms %d summary %d key %q", res.Year, res.Household, len(res.Forms), len(res.Summary), res.Key)
	}
	if res.ResultBox.Headline == "" || !res.ResultBox.SoFar || res.Workpaper.Words == "" {
		t.Errorf("result box %+v workpaper %q", res.ResultBox, res.Workpaper.Words)
	}
	var again engine.YearResult
	s.expect(s.call("GET", y+"/result", nil), 200, &again)
	if !again.Cached || again.Key != res.Key {
		t.Errorf("second answer cached %v key %q (first %q)", again.Cached, again.Key, res.Key)
	}

	// the small view and Home's boxes
	var box engine.YearBox
	a := s.call("GET", y+"/result/box", nil)
	s.expect(a, 200, &box)
	if box.Key != res.Key || box.ResultBox != res.ResultBox || box.Totals != res.Totals {
		t.Errorf("box %+v", box)
	}
	var m map[string]json.RawMessage
	json.Unmarshal(a.body, &m)
	if _, ok := m["forms"]; ok {
		t.Error("the box carries the forms")
	}
	var boxes []engine.YearBox
	s.expect(s.call("GET", "/api/h/"+hid+"/boxes", nil), 200, &boxes)
	if len(boxes) != 1 || boxes[0].Year != 2026 {
		t.Errorf("boxes %+v", boxes)
	}

	// plans: a "what if" fact, and a strategy (the strategies track's hook)
	var planRes engine.YearResult
	s.expect(s.call("POST", y+"/result", map[string]any{"name": "Bonus idea", "plan": map[string]any{"notes": "", "strategies": []map[string]any{
		{"id": "w1", "type": "s19", "enabled": true, "params": map[string]any{"kind": "income", "amount": 500000, "label": "December bonus"}}}}}), 200, &planRes)
	if planRes.Plan == nil || planRes.Plan.Name != "Bonus idea" || planRes.Totals.TotalIncome != res.Totals.TotalIncome+5000 {
		t.Errorf("what-if plan %+v income %d", planRes.Plan, planRes.Totals.TotalIncome)
	}
	var withMove engine.YearResult
	s.expect(s.call("POST", y+"/result", map[string]any{"plan": map[string]any{"notes": "", "strategies": []map[string]any{
		{"id": "s1", "type": "s01", "enabled": true, "params": map[string]any{"amount": 14500}}}}}), 200, &withMove)
	if withMove.Plan == nil || len(withMove.Plan.Moves) != 1 || withMove.Plan.Moves[0].Type != "s01" || withMove.Totals.TotalTax >= res.Totals.TotalTax {
		t.Errorf("plan with a strategy (track B7): %+v tax %d", withMove.Plan, withMove.Totals.TotalTax)
	}
	s.expectError(s.call("POST", y+"/result", map[string]any{"plan": map[string]any{"notes": "", "strategies": []map[string]any{
		{"id": "s1", "type": "S01", "enabled": true}}}}), 400, "invalid", "scenario.strategies.0.type")
	s.expectError(s.call("POST", y+"/result", map[string]any{}), 400, "validation", "scenario")
	s.expectError(s.call("GET", y+"/result?plan=abc", nil), 400, "validation", "plan")
	s.expectError(s.call("GET", y+"/result?plan=999", nil), 404, "not_found", "")
	s.expectError(s.call("GET", "/api/h/"+hid+"/y/2025/result", nil), 404, "not_found", "")

	// D3: the pay stub of final-ux 3.4
	var est engine.PayStubEstimate
	s.expect(s.call("POST", y+"/paystub-estimate", map[string]any{"person": "taxpayer", "stub": map[string]any{"payDate": "2026-10-23",
		"frequency": "biweekly", "ytdGross": 13707692, "ytdFederalTax": 2056154, "ytdRetirement": 846154, "takeHome": 400400}}), 200, &est)
	if est.LeftWords != "Paychecks left in 2026: 4 (Nov 6 to Dec 18)" {
		t.Errorf("pay stub estimate %q", est.LeftWords)
	}
	s.expectError(s.call("POST", y+"/paystub-estimate", map[string]any{"person": "sofia"}), 400, "validation", "person")

	// D2 and D10
	var rn engine.RoughNumbers
	s.expect(s.call("GET", y+"/rough-numbers", nil), 200, &rn)
	if rn.From != "" {
		t.Errorf("rough numbers before any: %+v", rn)
	}
	s.expectError(s.call("GET", y+"/rough-numbers?from=lastYear", nil), 404, "not_found", "")
	var rough engine.RoughResult
	s.expect(s.call("POST", y+"/rough-numbers", map[string]any{"wages": []map[string]any{}, "mortgage": 8400, "cashGifts": 300}), 200, &rough)
	if len(rough.Words) != 2 || rough.Words[0] != "Rough mortgage interest $8,400" || rough.Box.Key == res.Key {
		t.Errorf("rough numbers saved: %+v", rough.Words)
	}
	s.expect(s.call("GET", y+"/rough-numbers", nil), 200, &rn)
	if rn.From != "rough" || rn.Mortgage != 8400 || rn.CashGifts != 300 {
		t.Errorf("rough numbers read back: %+v", rn)
	}
	s.expectError(s.call("POST", y+"/rough-numbers", map[string]any{"wages": []map[string]any{{"person": "leo", "amount": 100}}}), 400, "validation", "wages.0.person")
	var next engine.NextYearResult
	s.expect(s.call("POST", y+"/next-year", map[string]any{"raisePercent": 3}), 201, &next)
	if next.Year != 2027 || next.Kind != "planning" || next.Estimates != 4 {
		t.Errorf("next year %+v", next)
	}
	s.expectError(s.call("POST", y+"/next-year", map[string]any{}), 409, "conflict", "")
	s.expect(s.call("GET", "/api/h/"+hid+"/boxes", nil), 200, &boxes)
	if len(boxes) != 2 || !boxes[1].ResultBox.Planning {
		t.Errorf("boxes after next year %+v", boxes)
	}
	var rn27 engine.RoughNumbers
	s.expect(s.call("GET", "/api/h/"+hid+"/y/2027/rough-numbers?from=lastYear", nil), 200, &rn27)
	if rn27.From != "lastYear" || len(rn27.Wages) != 2 || rn27.Withheld != 31800 || rn27.Gains != 3918 {
		t.Errorf("rough numbers from 2026: %+v", rn27)
	}

	// S5
	var tables engine.TaxTables
	s.expect(s.call("GET", "/api/tax-tables/2026", nil), 200, &tables)
	if tables.Year != 2026 || len(tables.Entries) == 0 {
		t.Errorf("tax tables %d entries", len(tables.Entries))
	}
	s.expectError(s.call("GET", "/api/tax-tables/1999", nil), 404, "not_found", "")
	s.expectError(s.call("GET", "/api/tax-tables/x", nil), 400, "validation", "")

	// "Show all lines": every printed line, empty ones too
	var fl engine.FormLines
	s.expect(s.call("GET", "/api/form-lines/2026/f1040", nil), 200, &fl)
	found := false
	for _, l := range fl.Lines {
		found = found || (l.Key == "1b" && l.Number == "1b" && l.Printed != "")
	}
	if fl.Revision != "2026dft" || !fl.Draft || !found {
		t.Errorf("form lines: %s draft %v, line 1b found %v", fl.Revision, fl.Draft, found)
	}
	s.expect(s.call("GET", "/api/form-lines/2027/f1040sd", nil), 200, &fl)
	if fl.Revision != "2026dft" || fl.Missing == "" {
		t.Errorf("2027 Schedule D lines: revision %q missing %q", fl.Revision, fl.Missing)
	}
	s.expectError(s.call("GET", "/api/form-lines/2026/f9999", nil), 404, "not_found", "")
}

// TestLaterTrackRoutesAnswerNotBuilt checks every route another track owns
// (or that waits for the model and the calculator) is registered, and that
// one not built yet says so plainly with 501 not_built. A route its track has
// built answers what it answers: this test only checks it is there.
func TestLaterTrackRoutesAnswerNotBuilt(t *testing.T) {
	s := newEngServer(t)
	hid := s.enterFerrante()
	y := "/api/h/" + hid + "/y/2026"
	routes := []struct{ method, path string }{
		{"PUT", y + "/findings/D01:doc:1/decision"}, {"DELETE", y + "/findings/D01:doc:1/decision"},
		{"GET", y + "/strategies"}, {"POST", y + "/plans/evaluate"}, {"POST", y + "/plans/1/did-it"}, {"GET", y + "/plans/1/follow-up"},
		{"POST", y + "/optimize"}, {"GET", y + "/optimize/j1"}, {"POST", y + "/optimize/j1/stop"}, {"POST", y + "/compare"},
		{"POST", y + "/two-years"}, {"POST", y + "/income-sits"}, {"POST", y + "/next-1000?kind=wages"},
		{"GET", y + "/print/package?what=return"}, {"POST", y + "/print/save"}, {"POST", y + "/print/preview"}, {"GET", y + "/print/copies"},
		{"POST", y + "/print/filed"}, {"POST", y + "/print/reopen"}, {"POST", y + "/print/report"}, {"POST", y + "/print/preview/map"},
		{"GET", "/api/h/" + hid + "/identity"}, {"DELETE", "/api/h/" + hid + "/identity"},
		{"POST", "/api/households/sample"}, {"POST", "/api/households/" + hid + "/sample/reset"},
		{"POST", y + "/print/todo"},
		{"GET", y + "/bring-in"}, {"POST", y + "/bring-in"}, {"POST", y + "/bring-in/refresh"},
		{"PUT", y + "/overrides/f1040:1a"}, {"DELETE", y + "/overrides/f1040:1a"}, {"PUT", y + "/notes/f1040:1a"}, {"DELETE", y + "/notes/f1040:1a"},
		{"POST", y + "/sign-off"},
	}
	notBuilt := 0
	for _, r := range routes {
		var body any
		if r.method == "POST" || r.method == "PUT" {
			body = map[string]any{}
		}
		a := s.call(r.method, r.path, body)
		var e struct{ Code, Error string }
		if a.status == 405 || (a.status == 404 && json.Unmarshal(a.body, &e) != nil) {
			t.Errorf("%s %s is not registered: %d %s", r.method, r.path, a.status, a.body)
			continue
		}
		json.Unmarshal(a.body, &e)
		if a.status == 501 {
			notBuilt++
			t.Errorf("%s %s still answers not built: %d %s", r.method, r.path, a.status, a.body)
		}
	}
	t.Logf("%d of %d routes of other tracks answer 501 not_built", notBuilt, len(routes))
	// a household that does not exist is still a 404, not a 501
	a := s.call("GET", "/api/h/nosuchhouse/y/2026/strategies", nil)
	if a.status != 404 {
		t.Errorf("unknown household: %d %s", a.status, a.body)
	}
}

// TestHomeRoutes: Home over HTTP, and marking a to-do step done.
func TestHomeRoutes(t *testing.T) {
	s := newEngServer(t)
	hid := s.enterFerrante()
	var home engine.Home
	s.expect(s.call("GET", "/api/h/"+hid+"/home", nil), 200, &home)
	if home.Headline != "60 days left to make changes for 2026" || len(home.Cards) != 2 || home.Cards[0].Year != 2026 || home.Cards[1].State != "notSetUp" {
		t.Errorf("home %+v", home)
	}
	var file engine.PlanStep
	for _, st := range home.ComingUp.Steps {
		if st.ID == "file:2026" {
			file = st
		}
	}
	if file.Date != "2027-04-15" || file.Done != "" {
		t.Fatalf("filing step %+v", file)
	}
	s.expect(s.call("PUT", "/api/h/"+hid+"/y/2026/steps/file:2026", map[string]any{"done": true}), 200, &home)
	for _, st := range home.ComingUp.Steps {
		if st.ID == "file:2026" && st.Done != "2026-11-01" {
			t.Errorf("step not marked done: %+v", st)
		}
	}
	var after engine.Home // a fresh value: decoding into the old one keeps fields the answer leaves out
	s.expect(s.call("DELETE", "/api/h/"+hid+"/y/2026/steps/file:2026", nil), 200, &after)
	for _, st := range after.ComingUp.Steps {
		if st.ID == "file:2026" && st.Done != "" {
			t.Errorf("step still done: %+v", st)
		}
	}
	s.expectError(s.call("PUT", "/api/h/"+hid+"/y/2026/steps/Not%20a%20step", map[string]any{"done": true}), 400, "validation", "sid")
	s.expectError(s.call("GET", "/api/h/nosuchhouse/home", nil), 404, "not_found", "")
	// the year result carries last year's numbers and the preparer tabs
	var res engine.YearResult
	s.expect(s.call("GET", "/api/h/"+hid+"/y/2026/result", nil), 200, &res)
	if res.LastYear.Year != 2025 || len(res.LastYear.Rows) < 8 || res.TypedOver == nil || res.LineNotes == nil {
		t.Errorf("last year %+v typed over %v notes %v", res.LastYear, res.TypedOver, res.LineNotes)
	}
}

// TestSampleStateRoute: GET /api/h/{hid}/sample says whether the household is
// the sample household (its banner), and never makes one.
func TestSampleStateRoute(t *testing.T) {
	s := newEngServer(t)
	hid := s.enterFerrante()
	var st engine.SampleState
	s.expect(s.call("GET", "/api/h/"+hid+"/sample", nil), 200, &st)
	if st.Sample || st.Banner != "" {
		t.Errorf("an own household: %+v", st)
	}
	if id, err := sample.NewRegistry(s.dir).ID(); err != nil || id != "" {
		t.Fatalf("asking made a sample: %q %v", id, err)
	}
	// the sample household, made the way the Start screen makes it
	var sum store.Summary
	s.expect(s.call("POST", "/api/households/sample", map[string]any{}), 201, &sum)
	var ss engine.SampleState
	s.expect(s.call("GET", "/api/h/"+sum.ID+"/sample", nil), 200, &ss)
	if !ss.Sample || ss.Banner != "This is the sample household. Changes are kept until you choose File > Start the Sample Over." {
		t.Errorf("the sample: %+v", ss)
	}
	var again engine.SampleState
	s.expect(s.call("GET", "/api/h/"+hid+"/sample", nil), 200, &again)
	if again.Sample {
		t.Errorf("an own household after the sample was made: %+v", again)
	}
	s.expectError(s.call("GET", "/api/h/nosuchhouse/sample", nil), 404, "not_found", "")
}

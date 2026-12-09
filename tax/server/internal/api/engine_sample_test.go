package api

// The sample household routes, through real HTTP requests to the real router
// behind the request guard (newEngServer in engine_routes_test.go). The
// numbers of the sample's return are checked against the design in
// internal/sample (ferrante_test.go).

import (
	"encoding/json"
	"net/http"
	"sort"
	"sync"
	"testing"

	"seriextax/internal/engine"
	"seriextax/internal/store"
)

// sampleState is what a household holds, without ids, revs and times, to
// compare a household with a freshly built sample.
type sampleState struct {
	Name   string
	Years  []store.Year
	People json.RawMessage
	ByYear map[int]yearState
}

type yearState struct {
	Sections  map[string]json.RawMessage
	Documents []docState
	Plans     int
}

type docState struct {
	Kind, Label, Owner string
	Data               json.RawMessage
}

func (s *engServer) state(hid string) sampleState {
	s.t.Helper()
	var hh store.Summary
	s.expect(s.call("GET", "/api/households/"+hid, nil), 200, &hh)
	st := sampleState{Name: hh.Name, ByYear: map[int]yearState{}}
	s.expect(s.call("GET", "/api/h/"+hid+"/years", nil), 200, &st.Years)
	for i := range st.Years {
		st.Years[i].Status, st.Years[i].CreatedAt, st.Years[i].UpdatedAt = "", "", ""
	}
	var people store.Section
	s.expect(s.call("GET", "/api/h/"+hid+"/sections/people", nil), 200, &people)
	st.People = people.Data
	for _, y := range st.Years {
		var b struct {
			Sections  map[string]store.Section
			Documents []store.Document
			Scenarios []store.Scenario
		}
		s.expect(s.call("GET", "/api/h/"+hid+"/y/"+itoa(y.Year), nil), 200, &b)
		ys := yearState{Sections: map[string]json.RawMessage{}, Plans: len(b.Scenarios)}
		for name, sec := range b.Sections {
			ys.Sections[name] = sec.Data
		}
		// The chosen plan is named by its id, and starting over saves the
		// sample's plan again under a new id: compare it by the plan's name.
		if raw, ok := ys.Sections["planning"]; ok {
			ys.Sections["planning"] = s.chosenByName(raw, b.Scenarios)
		}
		for _, d := range b.Documents {
			ys.Documents = append(ys.Documents, docState{Kind: d.Kind, Label: d.Label, Owner: d.Owner, Data: d.Data})
		}
		st.ByYear[y.Year] = ys
	}
	return st
}

func itoa(n int) string { b, _ := json.Marshal(n); return string(b) }

// chosenByName writes the planning section with its chosen plan named by the
// plan's name instead of its id (added by track B10b with the sample's plan).
func (s *engServer) chosenByName(raw json.RawMessage, plans []store.Scenario) json.RawMessage {
	s.t.Helper()
	var pl map[string]json.RawMessage
	if err := json.Unmarshal(raw, &pl); err != nil {
		s.t.Fatalf("planning section: %v", err)
	}
	var id string
	if c, ok := pl["chosenPlan"]; ok && json.Unmarshal(c, &id) == nil && id != "" {
		name := "no plan with id " + id
		for _, p := range plans {
			if itoa(int(p.ID)) == id {
				name = "the plan named " + p.Name
			}
		}
		pl["chosenPlan"], _ = json.Marshal(name)
	}
	out, err := json.Marshal(pl)
	if err != nil {
		s.t.Fatal(err)
	}
	return out
}

func sameState(t *testing.T, got, want sampleState) {
	t.Helper()
	g, _ := json.Marshal(got)
	w, _ := json.Marshal(want)
	if string(g) != string(w) {
		t.Errorf("household differs from a fresh sample:\n got  %s\n want %s", g, w)
	}
}

func TestSampleRoutes(t *testing.T) {
	s := newEngServer(t)

	// The web client sends {} (engineHooks.ts createSampleHousehold).
	var hh store.Summary
	s.expect(s.call("POST", "/api/households/sample", map[string]any{}), http.StatusCreated, &hh)
	if hh.Name != "Ferrante household" || len(hh.Years) != 2 || hh.Years[0].Kind != "prior" || hh.Years[1].Kind != "return" {
		t.Fatalf("sample %+v", hh)
	}
	fresh := s.state(hh.ID)

	// The existing one, also for a request with no body.
	var again store.Summary
	s.expect(s.call("POST", "/api/households/sample", nil), http.StatusOK, &again)
	if again.ID != hh.ID {
		t.Fatalf("a second sample was made: %s then %s", hh.ID, again.ID)
	}
	var list []store.Summary
	s.expect(s.call("GET", "/api/households", nil), 200, &list)
	if len(list) != 1 || list[0].ID != hh.ID {
		t.Fatalf("list %+v", list)
	}

	// Try things in the sample, then start it over.
	h := "/api/h/" + hh.ID
	y := h + "/y/2026"
	var docs []store.Document
	s.expect(s.call("GET", y+"/documents", nil), 200, &docs)
	maria := docs[1]
	var w2 map[string]any
	if err := json.Unmarshal(maria.Data, &w2); err != nil {
		t.Fatal(err)
	}
	w2["box1"] = 6164000 // "Maria's W-2, box 1: 61,640 → 62,880" the other way round
	s.expect(s.call("PUT", y+"/documents/"+itoa(int(maria.ID)), map[string]any{"rev": maria.Rev, "data": w2}), 200, nil)
	s.expect(s.call("DELETE", y+"/documents/"+itoa(int(docs[3].ID)), nil), 204, nil)
	s.expect(s.call("POST", y+"/scenarios", map[string]any{"name": "My plan", "data": map[string]any{"strategies": []any{}}}), 201, nil)
	s.expect(s.call("POST", h+"/years", map[string]any{"year": 2027, "kind": "planning"}), 201, nil)
	s.expect(s.call("DELETE", h+"/years/2025", nil), 204, nil)
	s.expect(s.call("PATCH", h+"/years/2026", map[string]any{"status": "printed draft"}), 200, nil)
	s.expect(s.call("PATCH", "/api/households/"+hh.ID, map[string]any{"name": "Our practice household"}), 200, nil)
	var changed engine.YearBox
	s.expect(s.call("GET", y+"/result/box", nil), 200, &changed)
	if changed.ResultBox.Headline == "Refund so far $1,668" {
		t.Fatalf("the changes did not change the return: %+v", changed.ResultBox)
	}

	var reset store.Summary
	s.expect(s.call("POST", "/api/households/"+hh.ID+"/sample/reset", map[string]any{}), 200, &reset)
	if reset.ID != hh.ID || reset.Name != "Ferrante household" || len(reset.Years) != 2 || reset.Years[0].Year != 2025 || reset.Years[1].Year != 2026 {
		t.Fatalf("after starting over: %+v", reset)
	}
	sameState(t, s.state(hh.ID), fresh)
	var box engine.YearBox
	s.expect(s.call("GET", y+"/result/box", nil), 200, &box)
	if box.ResultBox.Headline != "Refund so far $1,668" || box.ResultBox.Second != "Total tax $30,932" {
		t.Errorf("result after starting over: %+v", box.ResultBox)
	}
	var years []store.Year
	s.expect(s.call("GET", h+"/years", nil), 200, &years)
	for _, yr := range years {
		if yr.Status != "" {
			t.Errorf("year %d keeps its status %q", yr.Year, yr.Status)
		}
	}
	// Again, from a household that is the sample already.
	s.expect(s.call("POST", "/api/households/"+hh.ID+"/sample/reset", nil), 200, &reset)
	sameState(t, s.state(hh.ID), fresh)

	// A household of the person's own is never started over.
	var own store.Summary
	s.expect(s.call("POST", "/api/households", map[string]any{"name": "Ferrante household", "year": 2026}), 201, &own)
	s.expect(s.call("PUT", "/api/h/"+own.ID+"/sections/people", map[string]any{"rev": 0, "data": engRaw(`{"taxpayer":{"firstName":"Ana"}}`)}), 200, nil)
	before := s.state(own.ID)
	s.expectError(s.call("POST", "/api/households/"+own.ID+"/sample/reset", map[string]any{}), http.StatusConflict, "conflict", "")
	sameState(t, s.state(own.ID), before)
	// Nor is a copy of the sample: it is the person's own household.
	var cp store.Summary
	s.expect(s.call("POST", "/api/households/"+hh.ID+"/copy", map[string]any{"name": "Ferrante household copy"}), 201, &cp)
	s.expectError(s.call("POST", "/api/households/"+cp.ID+"/sample/reset", map[string]any{}), http.StatusConflict, "conflict", "")
	// An unknown household is not found.
	s.expectError(s.call("POST", "/api/households/nosuchhous/sample/reset", map[string]any{}), http.StatusNotFound, "not_found", "")
	s.expectError(s.call("POST", "/api/households/..%2Fdata/sample/reset", map[string]any{}), http.StatusNotFound, "not_found", "")

	// The sample deleted: the next request makes a new one.
	s.expect(s.call("DELETE", "/api/households/"+hh.ID, nil), 204, nil)
	var next store.Summary
	s.expect(s.call("POST", "/api/households/sample", map[string]any{}), http.StatusCreated, &next)
	if next.ID == hh.ID || next.ID == own.ID || next.ID == cp.ID {
		t.Fatalf("the new sample reuses an id: %s", next.ID)
	}
	sameState(t, s.state(next.ID), fresh)
	s.expectError(s.call("POST", "/api/households/"+hh.ID+"/sample/reset", nil), http.StatusNotFound, "not_found", "")
}

// TestSampleOnceForManyRequests: windows asking for the sample at the same
// time get one household.
func TestSampleOnceForManyRequests(t *testing.T) {
	s := newEngServer(t)
	const n = 8
	type got struct {
		status int
		id     string
	}
	answers := make([]got, n)
	var wg sync.WaitGroup
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			req, err := http.NewRequest("POST", s.url+"/api/households/sample", nil)
			if err != nil {
				t.Error(err)
				return
			}
			res, err := http.DefaultClient.Do(req)
			if err != nil {
				t.Error(err)
				return
			}
			defer res.Body.Close()
			var hh store.Summary
			json.NewDecoder(res.Body).Decode(&hh)
			answers[i] = got{res.StatusCode, hh.ID}
		}(i)
	}
	wg.Wait()
	created := 0
	ids := map[string]bool{}
	for _, a := range answers {
		if a.status == http.StatusCreated {
			created++
		} else if a.status != http.StatusOK {
			t.Errorf("status %d", a.status)
		}
		ids[a.id] = true
	}
	var list []store.Summary
	s.expect(s.call("GET", "/api/households", nil), 200, &list)
	if created != 1 || len(ids) != 1 || len(list) != 1 {
		ks := make([]string, 0, len(ids))
		for k := range ids {
			ks = append(ks, k)
		}
		sort.Strings(ks)
		t.Errorf("%d made, ids %v, %d households", created, ks, len(list))
	}
}

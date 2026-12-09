package api

// The household routes with internal/model's validator set on the store, as
// main.go does: real requests, real bodies of the Ferrante household.

import (
	"encoding/json"
	"reflect"
	"strconv"
	"strings"
	"testing"

	"seriextax/internal/model"
	"seriextax/internal/store"
)

const (
	ferrantePeople = `{
		"taxpayer": {"firstName":"Harold","lastName":"Ferrante","birthDate":"1974-03-02","idKind":"ssn"},
		"spouse": {"firstName":"Maria","lastName":"Ferrante","birthDate":"1977-08-19","idKind":"ssn"},
		"dependents": [{"id":"d-leo","firstName":"Leo","lastName":"Ferrante","birthDate":"2014-05-11","idKind":"ssn",
			"relationship":"son","citizenship":"usCitizen"}]}`
	ferranteProfile = `{"married":true,"filingStatus":"mfj",
		"address":{"street":"418 Alder Lane","city":"Portland","state":"OR","zip":"97214"},
		"you":{"occupation":"Logistics manager"},"spouse":{"occupation":"Teacher"},
		"dependents":[{"person":"d-leo","monthsLivedWithYou":12,"livedInUs":true}],"digitalAssets":false}`
	brightlineW2 = `{"status":"paper","issuerName":"Brightline Logistics","issuerTin":"12-3456789",
		"box1":12840000,"box2":1980000,"box3":13840000,"box4":858080,"box5":13840000,"box6":200680,
		"box12":[{"code":"D","amount":1000000}],"retirementPlan":true}`
)

func rawJSON(s string) json.RawMessage { return json.RawMessage(s) }

func TestModelValidatorAnswers(t *testing.T) {
	s := newServer(t)
	s.mgr.SetValidator(model.Validator{})
	var h store.Summary
	s.want(s.do("POST", "/api/households", map[string]any{"name": "Ferrante household", "year": 2026}), 201, &h)
	hp := "/api/h/" + h.ID
	put := func(path string, rev int64, data string) answer {
		return s.do("PUT", hp+path, map[string]any{"rev": rev, "data": rawJSON(data)})
	}

	// household-level people
	var people store.Section
	s.want(put("/sections/people", 0, ferrantePeople), 200, &people)
	if people.Rev <= 0 || people.Year != 0 {
		t.Fatalf("people %+v", people)
	}
	e := s.wantError(put("/sections/people", people.Rev, strings.Replace(ferrantePeople, `"2014-05-11"`, `"2014-02-30"`, 1)),
		400, "invalid", "people.dependents.0.birthDate")
	t.Logf("a bad birth date: %s", e.Error)
	// identity numbers are never kept in the household file
	s.wantError(put("/sections/people", people.Rev, strings.Replace(ferrantePeople, `"idKind":"ssn"`, `"idKind":"ssn","ssn":"400-12-3456"`, 1)),
		400, "invalid", "people.taxpayer.ssn")
	s.wantError(put("/sections/profile", 0, ferranteProfile), 400, "invalid", "name") // a year's section at household level
	s.wantError(put("/sections/whatever", 0, `{}`), 400, "invalid", "name")

	// the year's profile
	var profile store.Section
	s.want(put("/y/2026/sections/profile", 0, ferranteProfile), 200, &profile)
	e = s.wantError(put("/y/2026/sections/profile", profile.Rev, strings.Replace(ferranteProfile, `"mfj"`, `"maybe"`, 1)),
		400, "invalid", "profile.filingStatus")
	t.Logf("a bad filing status: %s", e.Error)
	s.wantError(put("/y/2026/sections/profile", profile.Rev, `{"filingStatus":"mfj","favoriteColor":"blue"}`), 400, "invalid", "profile.favoriteColor")
	s.wantError(put("/y/2026/sections/people", 0, ferrantePeople), 400, "invalid", "name") // the household's section in a year
	e = s.wantError(put("/y/2026/sections/whatever", 0, `{}`), 400, "invalid", "name")
	if !strings.Contains(e.Error, "whatever") {
		t.Fatalf("unknown section message %q", e.Error)
	}

	// documents: kind, boxes and owner
	doc := func(kind, owner, data string) answer {
		return s.do("POST", hp+"/y/2026/documents", map[string]any{"kind": kind, "label": "W-2 Brightline", "owner": owner, "data": rawJSON(data)})
	}
	var w2 store.Document
	s.want(doc("w2", "taxpayer", brightlineW2), 201, &w2)
	e = s.wantError(doc("pay-stub", "taxpayer", `{}`), 400, "invalid", "kind")
	if !strings.Contains(e.Error, "pay-stub") {
		t.Fatalf("unknown kind message %q", e.Error)
	}
	s.wantError(doc("w2", "taxpayer", strings.Replace(brightlineW2, `"box1":12840000`, `"box1":"lots"`, 1)), 400, "invalid", "w2.box1")
	s.wantError(doc("w2", "taxpayer", `{"status":"paper","box99":1}`), 400, "invalid", "w2.box99")
	e = s.wantError(doc("w2", "joint", brightlineW2), 400, "invalid", "owner")
	t.Logf("a joint W-2: %s", e.Error)
	s.wantError(doc("w2", "", brightlineW2), 400, "invalid", "owner")
	s.wantError(doc("w2", "d-leo", brightlineW2), 400, "invalid", "owner")
	s.wantError(doc("w2", "Harold", brightlineW2), 400, "invalid", "owner")
	s.want(doc("1098t", "d-leo", `{"status":"expected","issuerName":"State University"}`), 201, nil)
	// a joint brokerage statement says whose retirement payout its Form 1099-R part is
	composite := `{"status":"paper","issuerName":"Meridian Brokerage","int":{"box1":214388},
		"r":{"person":"","box1":800000,"box2a":800000,"box7":["7"],"iraSepSimple":true}}`
	s.wantError(doc("composite", "joint", composite), 400, "invalid", "composite.r.person")
	var meridian store.Document
	s.want(doc("composite", "joint", strings.Replace(composite, `"person":""`, `"person":"spouse"`, 1)), 201, &meridian)
	s.wantError(doc("composite", "taxpayer", strings.Replace(composite, `"person":""`, `"person":"spouse"`, 1)), 400, "invalid", "composite.r.person")
	// a change that sends no owner is checked with the owner kept (joint)
	s.wantError(s.do("PUT", hp+"/y/2026/documents/"+strconv.FormatInt(meridian.ID, 10), map[string]any{"rev": meridian.Rev, "data": rawJSON(composite)}),
		400, "invalid", "composite.r.person")

	// changing a document runs the same checks, with the owner it will have
	upd := func(owner *string, data string) answer {
		body := map[string]any{"rev": w2.Rev, "data": rawJSON(data)}
		if owner != nil {
			body["owner"] = *owner
		}
		return s.do("PUT", hp+"/y/2026/documents/"+strconv.FormatInt(w2.ID, 10), body)
	}
	joint := "joint"
	s.wantError(upd(&joint, brightlineW2), 400, "invalid", "owner")
	s.wantError(upd(nil, strings.Replace(brightlineW2, `"box2":1980000`, `"box2":-5`, 1)), 400, "invalid", "w2.box2")
	var stored store.Document
	s.want(s.do("GET", hp+"/y/2026/documents/"+strconv.FormatInt(w2.ID, 10), nil), 200, &stored)
	if stored.Rev != w2.Rev || stored.Owner != "taxpayer" || string(stored.Data) != string(w2.Data) {
		t.Fatalf("a refused change was saved: %+v", stored)
	}
	spouse := "spouse"
	s.want(upd(&spouse, brightlineW2), 200, &stored)
	if stored.Owner != "spouse" || stored.Rev <= w2.Rev {
		t.Fatalf("changed owner %+v", stored)
	}

	// plans
	s.wantError(s.do("POST", hp+"/y/2026/scenarios", map[string]any{"name": "Max savings", "data": rawJSON(`{"strategies":[{"id":"s1","type":"","enabled":true}]}`)}),
		400, "invalid", "scenario.strategies.0.type")
	s.wantError(s.do("POST", hp+"/y/2026/scenarios", map[string]any{"name": "Max savings", "data": rawJSON(`{"moves":[]}`)}),
		400, "invalid", "scenario.moves")
	s.want(s.do("POST", hp+"/y/2026/scenarios", map[string]any{"name": "Max savings",
		"data": rawJSON(`{"strategies":[{"id":"s1","type":"s01","enabled":true,"params":{}}],"notes":""}`)}), 201, nil)

	// only what was accepted is in the year
	var b struct {
		Sections  map[string]store.Section `json:"sections"`
		Documents []store.Document         `json:"documents"`
		Scenarios []store.Scenario         `json:"scenarios"`
	}
	s.want(s.do("GET", hp+"/y/2026", nil), 200, &b)
	var kinds []string
	for _, d := range b.Documents {
		kinds = append(kinds, d.Kind+"/"+d.Owner)
	}
	if got := strings.Join(kinds, ","); got != "w2/spouse,1098t/d-leo,composite/joint" {
		t.Fatalf("documents saved: %s", got)
	}
	if len(b.Scenarios) != 1 || len(b.Sections) != 1 || b.Sections["profile"].Rev != profile.Rev {
		t.Fatalf("year bundle: %d plans, sections %v", len(b.Scenarios), b.Sections)
	}
}

func TestCatalog(t *testing.T) {
	s := newServer(t)
	var all map[string]any
	a := s.want(s.do("GET", "/api/catalog", nil), 200, &all)
	if ct := a.header.Get("Content-Type"); ct != "application/json; charset=utf-8" {
		t.Fatalf("content type %q", ct)
	}
	// exactly model.Catalog()
	want, err := json.Marshal(model.Catalog())
	if err != nil {
		t.Fatal(err)
	}
	var wantAll map[string]any
	json.Unmarshal(want, &wantAll)
	if !reflect.DeepEqual(all, wantAll) {
		t.Fatal("GET /api/catalog is not model.Catalog()")
	}
	var c model.CatalogData
	a.json(t, &c)
	if !reflect.DeepEqual(c.Years, []int{2025, 2026, 2027}) || c.Kind("w2") == nil || c.Section("people") == nil || len(c.Lists) == 0 {
		t.Fatalf("catalog: years %v, %d kinds, %d sections, %d lists", c.Years, len(c.Kinds), len(c.Sections), len(c.Lists))
	}
	if w2 := c.Kind("w2"); w2.Form != "Form W-2" || len(w2.Fields) == 0 {
		t.Fatalf("W-2 %+v", w2)
	}

	// one tax year: only its boxes, with the years in the labels
	box := func(yc model.YearCatalog, kind, key string) bool {
		for _, k := range yc.Kinds {
			if k.Kind == kind {
				for _, f := range k.Fields {
					if f.Key == key {
						return true
					}
				}
			}
		}
		return false
	}
	var y25, y26 model.YearCatalog
	a = s.want(s.do("GET", "/api/catalog?year=2026", nil), 200, &y26)
	s.want(s.do("GET", "/api/catalog?year=2025", nil), 200, &y25)
	if y26.Year != 2026 || len(y26.Kinds) != len(c.Kinds) || strings.Contains(string(a.body), "{year}") {
		t.Fatalf("2026 catalog: year %d, %d kinds", y26.Year, len(y26.Kinds))
	}
	// Form 1099-NEC prints tips in box 1b from 2026 on
	if !box(y26, "1099nec", "box1b") || box(y25, "1099nec", "box1b") {
		t.Fatalf("1099-NEC box 1b: 2026 %v, 2025 %v", box(y26, "1099nec", "box1b"), box(y25, "1099nec", "box1b"))
	}
	wantY, _ := json.Marshal(model.Catalog().ForYear(2026))
	var got26, want26 any
	json.Unmarshal(a.body, &got26)
	json.Unmarshal(wantY, &want26)
	if !reflect.DeepEqual(got26, want26) {
		t.Fatal("GET /api/catalog?year=2026 is not model.Catalog().ForYear(2026)")
	}

	e := s.wantError(s.do("GET", "/api/catalog?year=2024", nil), 400, "validation", "year")
	if e.Error != "SerieX Tax has no forms for 2024. Choose one of the tax years 2025, 2026 and 2027." {
		t.Fatalf("message %q", e.Error)
	}
	s.wantError(s.do("GET", "/api/catalog?year=next", nil), 400, "validation", "year")
	s.wantError(s.send("GET", "/api/catalog", "", nil, map[string]string{"Origin": "http://evil.example", "Sec-Fetch-Site": "cross-site"}), 403, "forbidden", "")
}

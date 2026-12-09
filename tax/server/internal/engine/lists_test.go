package engine

import (
	"bytes"
	"context"
	"encoding/json"
	"reflect"
	"strconv"
	"strings"
	"testing"

	"seriextax/internal/model"
	"seriextax/internal/store"
	"seriextax/internal/workpaper"
)

// nullLists returns where raw JSON holds null for a list or a map of the Go
// type it decodes into (model.ts and engine.ts type those as arrays and
// objects, never null).
func nullLists(path string, raw json.RawMessage, typ reflect.Type) []string {
	isNull := string(bytes.TrimSpace(raw)) == "null"
	if typ == reflect.TypeOf(json.RawMessage{}) {
		return nil
	}
	switch typ.Kind() {
	case reflect.Pointer:
		if isNull {
			return nil
		}
		return nullLists(path, raw, typ.Elem())
	case reflect.Slice:
		if typ.Elem().Kind() == reflect.Uint8 {
			return nil
		}
		if isNull {
			return []string{path}
		}
		var items []json.RawMessage
		if json.Unmarshal(raw, &items) != nil {
			return nil
		}
		var out []string
		for i, it := range items {
			out = append(out, nullLists(path+"."+itoa(i), it, typ.Elem())...)
		}
		return out
	case reflect.Map:
		if isNull {
			return []string{path}
		}
		var items map[string]json.RawMessage
		if json.Unmarshal(raw, &items) != nil {
			return nil
		}
		var out []string
		for k, it := range items {
			out = append(out, nullLists(path+"."+k, it, typ.Elem())...)
		}
		return out
	case reflect.Struct:
		if isNull {
			return nil
		}
		var obj map[string]json.RawMessage
		if json.Unmarshal(raw, &obj) != nil {
			return nil
		}
		var out []string
		for i := 0; i < typ.NumField(); i++ {
			f := typ.Field(i)
			if f.Anonymous && f.Tag.Get("json") == "" {
				out = append(out, nullLists(path, raw, f.Type)...)
				continue
			}
			name, _, _ := strings.Cut(f.Tag.Get("json"), ",")
			if name == "" || name == "-" || !f.IsExported() {
				continue
			}
			if v, ok := obj[name]; ok {
				out = append(out, nullLists(path+"."+name, v, f.Type)...)
			}
		}
		return out
	}
	return nil
}

func itoa(i int) string { return strconv.Itoa(i) }

// ferranteStub is Harold's pay stub of final-ux 3.4.
func ferranteStub() model.PayStub {
	return model.PayStub{PayDate: "2026-10-23", Frequency: "biweekly", YTDGross: 13707692, YTDFederalTax: 2056154, YTDRetirement: 846154, TakeHome: 400400}
}

func checkNoNullLists(t *testing.T, what string, v any) {
	t.Helper()
	raw, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	if bad := nullLists(what, raw, reflect.TypeOf(v)); len(bad) > 0 {
		t.Errorf("null lists: %v", bad)
	}
}

// checkSavedBodies decodes every saved section and document of a year into
// its model type and checks it for null lists.
func checkSavedBodies(t *testing.T, h *store.Household, year int) {
	t.Helper()
	ctx := context.Background()
	b, err := h.Bundle(ctx, year)
	if err != nil {
		t.Fatal(err)
	}
	secTypes := map[string]reflect.Type{}
	st := reflect.TypeOf(workpaper.Sections{})
	for i := 0; i < st.NumField(); i++ {
		secTypes[strings.ToLower(st.Field(i).Name)] = st.Field(i).Type
	}
	for name, s := range b.Sections {
		typ, ok := secTypes[name]
		if !ok || len(s.Data) == 0 {
			continue
		}
		if bad := nullLists(name, s.Data, typ); len(bad) > 0 {
			t.Errorf("%d section %s: null lists %v", year, name, bad)
		}
	}
	for _, d := range b.Documents {
		body, err := workpaper.DecodeDocument(d.Kind, nil)
		if err != nil {
			t.Fatal(err)
		}
		if bad := nullLists(d.Label, d.Data, reflect.TypeOf(body)); len(bad) > 0 {
			t.Errorf("%d document %s: null lists %v", year, d.Label, bad)
		}
	}
}

// TestNoNullLists: every answer and every body the engine saves keeps its
// lists as lists (CONTRACT-2 section 5).
func TestNoNullLists(t *testing.T) {
	mgr := newStore(t)
	e := newEngine(mgr)
	ctx := context.Background()
	h := newFerrante(t, mgr)
	res, err := e.Year(ctx, h, 2026, nil)
	if err != nil {
		t.Fatal(err)
	}
	checkNoNullLists(t, "Ferrante", res)
	for _, f := range []fixture{freelancer, retirees, amt, headOfHousehold} {
		fh := f.save(t, mgr)
		r, err := e.Year(ctx, fh, f.year, nil)
		if err != nil {
			t.Fatal(err)
		}
		checkNoNullLists(t, f.name, r)
	}
	home, err := e.Home(ctx, h)
	if err != nil {
		t.Fatal(err)
	}
	checkNoNullLists(t, "home", home)

	// the pay stub estimate's W-2 is saved as it is ("Use this estimate")
	harold := docID(t, h, 2026, "W-2 Brightline Logistics")
	est, err := e.PayStubEstimate(ctx, h, 2026, PayStubRequest{Person: "taxpayer", Document: harold,
		Stub: ferranteStub()})
	if err != nil {
		t.Fatal(err)
	}
	checkNoNullLists(t, "paystub", est)

	// rough numbers on a new household, then next year
	id, err := mgr.Create(ctx, "Okafor household", 2026, "return")
	if err != nil {
		t.Fatal(err)
	}
	oh, _ := mgr.Open(id)
	if _, err := oh.PutSection(ctx, 0, "people", 0, json.RawMessage(ferrantePeople)); err != nil {
		t.Fatal(err)
	}
	if _, err := oh.PutSection(ctx, 2026, "profile", 0, json.RawMessage(ferranteProfile)); err != nil {
		t.Fatal(err)
	}
	rn := RoughNumbers{Wages: []PersonDollars{{"taxpayer", 152000}}, Withheld: 24300, Interest: 2950, Gains: -1500, Retirement: 8000,
		SocialSecurity: 12000, Business: 9000, Mortgage: 8400, Taxes: 21100, CashGifts: 1700, Estimated: 2000}
	if _, err := e.SaveRoughNumbers(ctx, oh, 2026, rn); err != nil {
		t.Fatal(err)
	}
	checkSavedBodies(t, oh, 2026)
	got, err := e.RoughNumbers(ctx, oh, 2026, false)
	if err != nil {
		t.Fatal(err)
	}
	checkNoNullLists(t, "rough", got)
	if _, err := e.StartNextYear(ctx, oh, 2026, NextYearRequest{RaisePercent: 3}); err != nil {
		t.Fatal(err)
	}
	checkSavedBodies(t, oh, 2027)
}

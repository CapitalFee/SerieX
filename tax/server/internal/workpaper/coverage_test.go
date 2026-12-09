package workpaper

import (
	"encoding/json"
	"fmt"
	"reflect"
	"sort"
	"strconv"
	"strings"
	"testing"
	"time"

	"seriextax/internal/calc"
	"seriextax/internal/model"
)

var centsType = reflect.TypeOf(model.Cents(0))

// fill sets every amount in a body to a distinct value and gives every list
// one row, so each box of the kind carries an amount.
func fill(v reflect.Value, next *int64) {
	switch v.Kind() {
	case reflect.Struct:
		for i := 0; i < v.NumField(); i++ {
			f := v.Type().Field(i)
			if !f.IsExported() {
				continue
			}
			switch {
			case f.Name == "IssuerName" || f.Name == "VIN" || f.Name == "Description":
				v.Field(i).SetString("Filled " + f.Name)
			case f.Name == "Status" || f.Name == "Estimate":
				// paper, no estimate
			default:
				fill(v.Field(i), next)
			}
		}
	case reflect.Int64:
		if v.Type() == centsType {
			*next += 1001
			v.SetInt(*next)
		}
	case reflect.Slice:
		if v.Type().Elem().Kind() == reflect.Struct {
			s := reflect.MakeSlice(v.Type(), 1, 1)
			fill(s.Index(0), next)
			v.Set(s)
		}
	case reflect.Pointer:
		if v.Type().Elem().Kind() == reflect.Struct && v.Type().Elem() != reflect.TypeOf(model.PayStub{}) {
			p := reflect.New(v.Type().Elem())
			fill(p.Elem(), next)
			v.Set(p)
		}
	}
}

// moneyPaths lists the JSON paths of the non-zero amounts in a body.
func moneyPaths(v any, prefix string, out *[]string) {
	switch x := v.(type) {
	case map[string]any:
		for k, e := range x {
			moneyPaths(e, prefix+k+".", out)
		}
	case []any:
		for i, e := range x {
			moneyPaths(e, prefix+strconv.Itoa(i)+".", out)
		}
	case float64:
		if x != 0 {
			*out = append(*out, strings.TrimSuffix(prefix, "."))
		}
	}
}

// TestEveryBoxIsAccounted fills every box of every document kind and checks
// that each amount is listed in Boxes, with where it goes or why it goes
// nowhere, so no box is dropped silently (final-ux 4.1 rule 3).
func TestEveryBoxIsAccounted(t *testing.T) {
	for _, year := range []int{2025, 2026} {
		var docs []Document
		bodies := map[int64]map[string]any{}
		var n int64
		for i, kind := range model.DocumentKinds() {
			body := newBody(kind)
			fill(reflect.ValueOf(body).Elem(), &n)
			raw, _ := json.Marshal(body)
			var m map[string]any
			_ = json.Unmarshal(raw, &m)
			id := int64(i + 1)
			bodies[id] = m
			owner := model.PersonTaxpayer
			if kind == model.Kind1098T {
				owner = "d-kid"
			}
			docs = append(docs, Document{ID: id, Kind: kind, Label: kind, Owner: owner, Data: body})
		}
		d := YearData{Year: year, Kind: "return", Today: fmt.Sprintf("%d-11-01", year), Documents: docs}
		d.People.Taxpayer = model.Person{FirstName: "Pat", BirthDate: "1950-01-01", IDKind: "ssn"}
		d.People.Dependents = []model.Dependent{{ID: "d-kid", Person: model.Person{FirstName: "Kid", BirthDate: "2010-01-01", IDKind: "ssn"}, Relationship: "son", Citizenship: "usCitizen"}}
		d.Sections.Profile.FilingStatus = "single"
		wp, err := Build(d)
		if err != nil {
			t.Fatalf("%d: %v", year, err)
		}
		if _, err := calc.Compute(wp.Input); err != nil {
			t.Fatalf("%d: the filled household doesn't compute: %v", year, err)
		}
		listed := map[string]bool{}
		for _, bx := range wp.Boxes {
			listed[fmt.Sprintf("%d:%s", bx.DocumentID, bx.Field)] = true
			if bx.Why == "" && bx.Form == "" {
				t.Errorf("%d: box %d %s has neither a destination nor a reason", year, bx.DocumentID, bx.Field)
			}
		}
		var missing []string
		for id, m := range bodies {
			var paths []string
			moneyPaths(m, "", &paths)
			for _, p := range paths {
				switch {
				case strings.Contains(p, "statementProceeds"), strings.Contains(p, "statementCostBasis"):
					continue // the sales totals typed once to check the rows (finding D08)
				case year >= 2026 && (p == "qualifiedTips" || p == "qualifiedOvertime"):
					continue // 2025-only W-2 entries; 2026 uses box 12 codes TP and TT
				}
				if !listed[fmt.Sprintf("%d:%s", id, p)] {
					missing = append(missing, fmt.Sprintf("%s %s", docs[id-1].Kind, p))
				}
			}
		}
		sort.Strings(missing)
		for _, m := range missing {
			t.Errorf("%d: box not accounted for: %s", year, m)
		}
	}
}

// TestDecodeAcceptsEveryForm: a document's body may come decoded (a pointer
// or a value of its model type) or raw.
func TestDecodeAcceptsEveryForm(t *testing.T) {
	raw := json.RawMessage(`{"status":"paper","issuerName":"Bank","box1":12345}`)
	ptr := &model.Form1099INT{}
	_ = json.Unmarshal(raw, ptr)
	for name, data := range map[string]any{"pointer": ptr, "value": *ptr, "raw": raw, "bytes": []byte(raw)} {
		d := YearData{Year: 2026, Documents: []Document{{ID: 1, Kind: model.Kind1099INT, Owner: "taxpayer", Data: data}}}
		d.Sections.Profile.FilingStatus = "single"
		wp, err := Build(d)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if len(wp.Input.Interest) != 1 || wp.Input.Interest[0].Interest.Cents != 12345 {
			t.Errorf("%s: %+v", name, wp.Input.Interest)
		}
	}
	bad := YearData{Year: 2026, Documents: []Document{{ID: 1, Kind: model.Kind1099INT, Data: &model.FormW2{}}}}
	if _, err := Build(bad); err == nil {
		t.Errorf("a W-2 body under the 1099-INT kind was accepted")
	}
	if _, err := Build(YearData{Year: 2026, Documents: []Document{{ID: 1, Kind: "1099-xyz"}}}); err == nil {
		t.Errorf("an unknown kind was accepted")
	}
	if _, err := Build(YearData{Year: 2031}); err == nil {
		t.Errorf("2031 was accepted")
	}
	if _, err := Decode(2026, "return", "", json.RawMessage(`{"taxpayer":{"firstName":3}}`), nil, nil); err == nil {
		t.Errorf("a broken people body was accepted")
	}
}

// TestBuildIsQuickAndRepeatable: one Build of the Ferrante household takes a
// small part of the engine's 50 ms, and the same data gives the same input.
func TestBuildIsQuickAndRepeatable(t *testing.T) {
	d := ferrante().yearData(t)
	first, err := Build(d)
	if err != nil {
		t.Fatal(err)
	}
	a, _ := json.Marshal(first.Input)
	const runs = 200
	start := time.Now()
	for i := 0; i < runs; i++ {
		wp, err := Build(d)
		if err != nil {
			t.Fatal(err)
		}
		if i == runs-1 {
			b, _ := json.Marshal(wp.Input)
			if string(a) != string(b) {
				t.Fatalf("Build gave a different input the second time")
			}
		}
	}
	per := time.Since(start) / runs
	t.Logf("Build: %v per run", per)
	if per > 10*time.Millisecond {
		t.Errorf("Build took %v per run", per)
	}
}

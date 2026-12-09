package model

import (
	"encoding/json"
	"fmt"
	"reflect"
	"strconv"
	"strings"
	"testing"
)

// target is one kind of body the validator checks: a document kind, a section
// or the scenario, with its catalog fields and its Go type.
type target struct {
	name   string // kind or section name; "scenario" for plans, "identity" for identity numbers
	what   string // "document", "section", "scenario" or "identity"
	level  string // "household", "year" or "identity"
	fields []Field
	goType reflect.Type
}

func targets() []target {
	cat := Catalog()
	var out []target
	for _, k := range cat.Kinds {
		out = append(out, target{k.Kind, "document", "year", k.Fields, reflect.TypeOf(newDocument(k.Kind)).Elem()})
	}
	for _, s := range cat.Sections {
		out = append(out, target{s.Name, "section", s.Level, s.Fields, reflect.TypeOf(newSection(s.Name)).Elem()})
	}
	out = append(out, target{"scenario", "scenario", "year", cat.Scenario, reflect.TypeOf(Scenario{})})
	out = append(out, target{"identity", "identity", "identity", cat.Identity, reflect.TypeOf(Identity{})})
	return out
}

// yearsOf returns the tax years a target is checked in (0 for the household section).
func (t target) yearsOf() []int {
	switch t.level {
	case "household":
		return []int{0}
	case "identity":
		return []int{firstTaxYear} // identity numbers do not depend on the year
	}
	return TaxYears
}

func (t target) validate(year int, body []byte) error {
	var v Validator
	switch t.what {
	case "document":
		return v.Document(year, t.name, body)
	case "section":
		return v.Section(year, t.name, body)
	case "identity":
		return ValidateIdentity(body)
	}
	return v.Scenario(year, body)
}

// fullBody builds a body where every field available in the year has a valid,
// non-empty value.
func fullBody(t target, year int) map[string]any {
	return fullObject(t.name, t.fields, year)
}

func fullObject(path string, fields []Field, year int) map[string]any {
	out := map[string]any{}
	for _, f := range fields {
		if !f.available(year) {
			continue
		}
		out[f.Key] = fullValue(join(path, f.Key), f, year)
	}
	return out
}

// valueOverrides are values that a generic value would break: fields whose
// rules depend on other fields.
var valueOverrides = map[string]any{
	"review.overrides":            map[string]any{"f1040:16": map[string]any{"dollars": 12345, "reason": "Reviewed calculation", "at": "2026-11-16T00:00:00Z"}},
	"profile.dependents.0.person": "d1",
	"profile.qualifyingPerson":    "d1",
	"childcare.persons.0.person":  "d1",
	"scenario.strategies.0.type":  "sampleStrategy",
}

func fullValue(path string, f Field, year int) any {
	if v, ok := valueOverrides[path]; ok {
		return v
	}
	// only a W-2 is estimated from a pay stub, the first method of the list
	if strings.HasSuffix(path, ".estimate.method") && !strings.HasPrefix(path, KindW2+".") {
		return "lastYear"
	}
	dateYear := year
	if year == 0 {
		dateYear = 1980
	}
	switch f.Type {
	case TypeMoney:
		return 12345
	case TypeLoss:
		return -12345
	case TypeText:
		s := "Sample"
		if f.Max > 0 && f.Max < len(s) {
			s = s[:f.Max]
		}
		return s
	case TypeNote:
		return "A note,\nwith two lines."
	case TypeCheck, TypeYesNo:
		return true
	case TypeDate, TypeSaleDate:
		return fmt.Sprintf("%d-03-15", dateYear)
	case TypeTime:
		return "2026-11-01T12:00:00Z"
	case TypeYear:
		return year - 1
	case TypeCount:
		return 1
	case TypeMonths:
		return 6
	case TypePercent:
		return 50
	case TypeCode, TypeChoice:
		return firstChoice(f.List, year)
	case TypeCodes, TypeChoices:
		return []any{firstChoice(f.List, year)}
	case TypeTTOC:
		return []any{"101"}
	case TypeCoverage:
		v := firstChoice(f.List, year)
		return []any{v, v, v, v, v, v, v, v, v, v, v, v}
	case TypeState:
		return "OR"
	case TypeZIP:
		return "97214"
	case TypeEIN:
		return "12-3456789"
	case TypeSSN:
		return "123-45-6789"
	case TypeRouting:
		return "011000015"
	case TypeAccount:
		return "123456789"
	case TypePIN5:
		return "12345"
	case TypeIPPIN:
		return "123456"
	case TypePhone:
		return "503-555-0100"
	case TypeEmail:
		return "sample@example.com"
	case TypeVIN:
		return "1HGCM82633A004352"
	case TypeNAICS:
		return "541511"
	case TypeMCC:
		return "5812"
	case TypePerson:
		return PersonTaxpayer
	case TypeID:
		return "row1"
	case TypeRef:
		return "b1"
	case TypeRows:
		return []any{fullObject(path+".0", f.Fields, year)}
	case TypeObject:
		return fullObject(path, f.Fields, year)
	case TypeMap:
		return map[string]any{"key1": fullValue(path+".key1", f.Fields[0], year)}
	case TypeRaw:
		return map[string]any{"setting": 1}
	}
	panic("no sample value for type " + f.Type)
}

func firstChoice(list string, year int) string {
	for _, c := range Catalog().Lists[list] {
		if c.available(year) {
			return c.Value
		}
	}
	panic("empty list " + list)
}

func mustJSON(t *testing.T, v any) []byte {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// clone deep-copies a decoded JSON value.
func clone(v any) any {
	b, _ := json.Marshal(v)
	var out any
	_ = json.Unmarshal(b, &out)
	return out
}

// setPath sets a value inside a decoded JSON value; path segments are keys or
// list positions.
func setPath(root any, segs []string, v any) {
	cur := root
	for i, s := range segs {
		last := i == len(segs)-1
		switch c := cur.(type) {
		case map[string]any:
			if last {
				c[s] = v
				return
			}
			cur = c[s]
		case []any:
			n, _ := strconv.Atoi(s)
			if last {
				c[n] = v
				return
			}
			cur = c[n]
		default:
			panic("cannot set " + strings.Join(segs, "."))
		}
	}
}

// fieldPath is a field with the path of its value in a full body.
type fieldPath struct {
	path string
	f    Field
}

// allFields lists every field of a target available in the year, rows
// entered through their first row and maps through key "key1".
func allFields(path string, fields []Field, year int) []fieldPath {
	var out []fieldPath
	for _, f := range fields {
		if !f.available(year) {
			continue
		}
		p := join(path, f.Key)
		out = append(out, fieldPath{p, f})
		switch f.Type {
		case TypeRows:
			out = append(out, allFields(p+".0", f.Fields, year)...)
		case TypeObject:
			out = append(out, allFields(p, f.Fields, year)...)
		case TypeMap:
			sub := f.Fields[0]
			sub.Key = "key1"
			if p == "review.overrides" {
				sub.Key = "f1040:16"
			}
			out = append(out, fieldPath{p + "." + sub.Key, sub})
			if sub.Type == TypeObject {
				out = append(out, allFields(p+"."+sub.Key, sub.Fields, year)...)
			}
		}
	}
	return out
}

// fieldErr returns the path of a validation error ("" when err is nil or has no path).
func fieldErr(t *testing.T, err error) string {
	t.Helper()
	if err == nil {
		return ""
	}
	fe, ok := err.(*FieldError)
	if !ok {
		t.Fatalf("error %T %q is not a *FieldError", err, err)
	}
	return fe.Field
}

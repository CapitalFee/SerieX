package model

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"
)

// The validator must fit the store's interface (declared in package store,
// which this package does not import) and its errors must carry the field
// path through ValidationField.
type storeValidator interface {
	Section(year int, name string, data json.RawMessage) error
	Document(year int, kind string, data json.RawMessage) error
	Scenario(year int, data json.RawMessage) error
}

var _ storeValidator = Validator{}

func TestFieldErrorCarriesPath(t *testing.T) {
	err := Validator{}.Document(2026, KindW2, json.RawMessage(`{"status":"paper","box1":-5}`))
	var fe interface{ ValidationField() string }
	if !errors.As(fmt.Errorf("save: %w", err), &fe) {
		t.Fatalf("errors.As found no ValidationField in %v", err)
	}
	if fe.ValidationField() != "w2.box1" {
		t.Fatalf("field = %q, want w2.box1", fe.ValidationField())
	}
	if want := "Box 1 (Wages, tips, other compensation) can't be negative."; err.Error() != want {
		t.Fatalf("message = %q, want %q", err.Error(), want)
	}
}

func TestFullBodiesAreValid(t *testing.T) {
	for _, tg := range targets() {
		for _, year := range tg.yearsOf() {
			body := mustJSON(t, fullBody(tg, year))
			if err := tg.validate(year, body); err != nil {
				t.Errorf("%s %d: full body refused: %v (field %s)", tg.name, year, err, fieldErr(t, err))
			}
		}
	}
}

func TestEmptyBodies(t *testing.T) {
	for _, tg := range targets() {
		year := tg.yearsOf()[0]
		err := tg.validate(year, []byte(`{}`))
		if tg.what == "document" {
			// a document must say whether it is the paper form, an estimate or expected
			if got := fieldErr(t, err); got != tg.name+".status" {
				t.Errorf("%s: empty document: field %q, want %s.status (%v)", tg.name, got, tg.name, err)
			}
			continue
		}
		if err != nil {
			t.Errorf("%s: empty body refused: %v", tg.name, err)
		}
	}
}

// badValues are values of each type that the validator must refuse.
func badValues(f Field) []any {
	tooLong := func(n int) string { return strings.Repeat("x", n+1) }
	switch f.Type {
	case TypeMoney:
		v := []any{"12", 12.5, maxCents + 1}
		if !f.Signed {
			v = append(v, -1)
		}
		return v
	case TypeLoss:
		return []any{1, "x"}
	case TypeText:
		n := f.Max
		if n == 0 {
			n = defaultText
		}
		return []any{tooLong(n), 5, "a\nb", "tab\x01"}
	case TypeNote:
		n := f.Max
		if n == 0 {
			n = defaultNote
		}
		return []any{tooLong(n), true}
	case TypeCheck, TypeYesNo:
		return []any{"yes", 1}
	case TypeDate:
		return []any{"2026-13-01", "2026-02-30", "03/15/2026", "1899-12-31", 20260315}
	case TypeSaleDate:
		return []any{"someday", "2026-13-01"}
	case TypeTime:
		return []any{"yesterday", "2026-11-01"}
	case TypeYear:
		return []any{1800, 2026.5, "2026"}
	case TypeCount:
		v := []any{-1, 1.5}
		if f.Max > 0 {
			v = append(v, f.Max+1)
		}
		return v
	case TypeMonths:
		return []any{13, -1}
	case TypePercent:
		return []any{101, -101, "50"}
	case TypeCode, TypeChoice:
		return []any{"ZZZ-not-on-the-list", 3}
	case TypeCodes, TypeChoices:
		v := []any{[]any{"ZZZ"}, "A", []any{1}}
		if f.Max > 0 {
			many := []any{}
			for i := 0; i <= f.Max; i++ {
				many = append(many, firstChoice(f.List, 2026))
			}
			v = append(v, many)
		}
		return v
	case TypeTTOC:
		return []any{[]any{"12"}, []any{"101", "102", "103"}, []any{"101", "101"}}
	case TypeCoverage:
		return []any{[]any{"self"}, []any{"self", "self", "self", "self", "self", "self", "self", "self", "self", "self", "self", "x"}}
	case TypeState:
		return []any{"XX", "or"}
	case TypeZIP:
		return []any{"1234", "97214-12"}
	case TypeEIN:
		// a Social Security number written as one is refused too
		return []any{"123", "123-45-6789", "00-0000000"}
	case TypeSSN:
		return []any{"12345", "000-12-3456", "666-12-3456", "123-00-4567", "900-12-3456"}
	case TypeRouting:
		return []any{"011000016", "12345678", "441000015"}
	case TypeAccount:
		return []any{"has space", tooLong(17), "---"}
	case TypePIN5:
		return []any{"00000", "1234"}
	case TypeIPPIN:
		return []any{"12345", "abcdef"}
	case TypePhone:
		return []any{"abc", "12"}
	case TypeEmail:
		return []any{"nobody", "a@b"}
	case TypeVIN:
		return []any{"123", "1HGCM82633A00435O"}
	case TypeNAICS:
		return []any{"12", "abcdef"}
	case TypeMCC:
		return []any{"12345"}
	case TypePerson:
		return []any{"joint", "Not An Id"}
	case TypeID, TypeRef:
		return []any{"Bad Id", strings.Repeat("a", 33)}
	case TypeRows:
		return []any{map[string]any{}, "x"}
	case TypeObject:
		return []any{[]any{}, "x"}
	case TypeMap:
		return []any{[]any{}, map[string]any{"bad key!": nil}}
	case TypeRaw:
		return []any{[]any{1, 2}, "x"}
	}
	return nil
}

func TestEveryFieldRefusesBadValues(t *testing.T) {
	checked := 0
	for _, tg := range targets() {
		for _, year := range tg.yearsOf() {
			full := fullBody(tg, year)
			for _, fp := range allFields(tg.name, tg.fields, year) {
				for _, bad := range badValues(fp.f) {
					body := clone(full)
					setPath(body, strings.Split(fp.path, ".")[1:], bad)
					err := tg.validate(year, mustJSON(t, body))
					got := fieldErr(t, err)
					if err == nil {
						t.Errorf("%s %d: %s = %#v was accepted", tg.name, year, fp.path, bad)
						continue
					}
					// errors about one entry of a list or map point inside the field
					if got != fp.path && !strings.HasPrefix(got, fp.path+".") {
						t.Errorf("%s %d: %s = %#v refused at %q: %v", tg.name, year, fp.path, bad, got, err)
					}
					checked++
				}
			}
		}
	}
	if checked < 2000 {
		t.Fatalf("only %d bad values were checked", checked)
	}
	t.Logf("%d bad values refused at the right field", checked)
}

func TestFieldsOutsideTheirYearsAreRefused(t *testing.T) {
	checked := 0
	for _, tg := range targets() {
		if tg.level == "household" {
			continue
		}
		var walk func(path string, fields []Field)
		walk = func(path string, fields []Field) {
			for _, f := range fields {
				p := join(path, f.Key)
				for _, year := range TaxYears {
					if _, inYear := pickField(fields, f.Key, year); inYear {
						continue
					}
					// a valid value from a year that has the field
					okYear := f.From
					if okYear == 0 {
						okYear = f.Until
					}
					body := fullBody(tg, year)
					value := fullValue(p, f, okYear)
					setPath(body, strings.Split(p, ".")[1:], value)
					err := tg.validate(year, mustJSON(t, body))
					if got := fieldErr(t, err); got != p {
						t.Errorf("%s %d: %s outside its years: field %q (%v)", tg.name, year, p, got, err)
						continue
					}
					if !strings.Contains(err.Error(), "only on the forms for") {
						t.Errorf("%s %d: %s: message %q does not say which years", tg.name, year, p, err)
					}
					checked++
				}
				if f.Type == TypeObject {
					walk(p, f.Fields)
				}
				if f.Type == TypeRows && f.available(2026) {
					walk(p+".0", f.Fields)
				}
			}
		}
		walk(tg.name, tg.fields)
	}
	// 51 in all: W-2 5, 1099-NEC 7, 1099-MISC 7 (and 7 in the composite MISC
	// part), 1099-R 2 (and 2 in the composite 1099-R part), 1099-G 1, 1099-K 4,
	// profile 4, and 1098-VLI 12 (8 boxes from 2026 refused in 2025, 2
	// questions of 2025 refused in 2026 and 2027). A 2025-only question counts
	// twice (2026 and 2027), a 2026-on box once (2025).
	if checked < 51 {
		t.Fatalf("only %d out-of-year fields were checked", checked)
	}
	t.Logf("%d out-of-year values refused", checked)
}

func TestEmptyValuesOutsideTheirYearsAreAccepted(t *testing.T) {
	// a 2026 screen may send box 14b as [] in a 2025 W-2, or 0 for a 2026-only box
	if err := (Validator{}).Document(2025, KindW2, json.RawMessage(`{"status":"paper","box1":100,"box14b":[],"qualifiedTips":0}`)); err != nil {
		t.Fatalf("2025: %v", err)
	}
	if err := (Validator{}).Document(2026, Kind1099NEC, json.RawMessage(`{"status":"paper","box1b":0,"box1c":null}`)); err != nil {
		t.Fatalf("2026: %v", err)
	}
	if err := (Validator{}).Document(2025, Kind1099NEC, json.RawMessage(`{"status":"paper","box1b":0,"box1c":[]}`)); err != nil {
		t.Fatalf("2025 empty 2026 boxes: %v", err)
	}
}

func TestUnknownAndRepeatedFields(t *testing.T) {
	for _, tg := range targets() {
		year := tg.yearsOf()[0]
		full := fullBody(tg, year)
		// at the top
		body := clone(full).(map[string]any)
		body["bogusField"] = 1
		err := tg.validate(year, mustJSON(t, body))
		if got := fieldErr(t, err); got != tg.name+".bogusField" {
			t.Errorf("%s: unknown top field: %q (%v)", tg.name, got, err)
		}
		// inside every row and group
		for _, fp := range allFields(tg.name, tg.fields, year) {
			if fp.f.Type != TypeRows && fp.f.Type != TypeObject {
				continue
			}
			inner := fp.path
			if fp.f.Type == TypeRows {
				inner += ".0"
			}
			b := clone(full)
			segs := strings.Split(inner, ".")[1:]
			obj := b
			for _, s := range segs {
				switch c := obj.(type) {
				case map[string]any:
					obj = c[s]
				case []any:
					obj = c[0]
				}
			}
			obj.(map[string]any)["bogusField"] = true
			err := tg.validate(year, mustJSON(t, b))
			if got := fieldErr(t, err); got != inner+".bogusField" {
				t.Errorf("%s: unknown field in %s: %q (%v)", tg.name, inner, got, err)
			}
		}
	}
	// the same key twice is ambiguous, so it is refused
	err := Validator{}.Document(2026, KindW2, json.RawMessage(`{"status":"paper","box1":100,"box1":200}`))
	if got := fieldErr(t, err); got != "w2.box1" {
		t.Fatalf("repeated key: %q (%v)", got, err)
	}
	// not an object at all
	for _, body := range []string{`[]`, `"x"`, `12`} {
		if err := (Validator{}).Section(2026, SectionProfile, json.RawMessage(body)); err == nil {
			t.Errorf("profile %s was accepted", body)
		}
	}
}

func TestUnknownNamesYearsAndLevels(t *testing.T) {
	v := Validator{}
	cases := []struct {
		name  string
		err   error
		field string
	}{
		{"unknown kind", v.Document(2026, "1099-xyz", json.RawMessage(`{}`)), "kind"},
		{"unknown section", v.Section(2026, "secrets", json.RawMessage(`{}`)), "name"},
		{"year section at household level", v.Section(0, SectionProfile, json.RawMessage(`{}`)), "name"},
		{"household section in a year", v.Section(2026, SectionPeople, json.RawMessage(`{}`)), "name"},
		{"year before 2025", v.Document(2024, KindW2, json.RawMessage(`{"status":"paper"}`)), "year"},
		{"document without a year", v.Document(0, KindW2, json.RawMessage(`{"status":"paper"}`)), "year"},
		{"scenario without a year", v.Scenario(0, json.RawMessage(`{}`)), "year"},
	}
	for _, c := range cases {
		if got := fieldErr(t, c.err); got != c.field {
			t.Errorf("%s: field %q, want %q (%v)", c.name, got, c.field, c.err)
		}
	}
	// a later planning year uses the 2026 layout
	if err := v.Document(2028, KindW2, json.RawMessage(`{"status":"estimate","box12":[{"code":"TT","amount":100}]}`)); err != nil {
		t.Fatalf("2028 W-2 with code TT: %v", err)
	}
}

func TestDocumentRules(t *testing.T) {
	v := Validator{}
	cases := []struct {
		name, kind string
		year       int
		body       string
		field      string
		message    string // part of the message
	}{
		{"expected document with an amount", KindW2, 2026, `{"status":"expected","issuerName":"Lakeview School District","box1":100}`,
			"w2.box1", "An expected document has no amounts yet"},
		{"expected document with an amount in a row", Kind1099B, 2026, `{"status":"expected","sales":[{"description":"X","proceeds":0,"costBasis":5}]}`,
			"1099b.sales.0.costBasis", "An expected document has no amounts yet"},
		{"code TP before 2026", KindW2, 2025, `{"status":"paper","box12":[{"code":"TP","amount":50000}]}`,
			"w2.box12.0.code", `"TP" is only on the forms for 2026 and later`},
		{"box 14b before 2026", KindW2, 2025, `{"status":"paper","box14b":["101"]}`,
			"w2.box14b", "only on the forms for 2026 and later"},
		{"2025 overtime question in 2026", KindW2, 2026, `{"status":"paper","qualifiedOvertime":500000}`,
			"w2.qualifiedOvertime", "only on the forms for 2025 and earlier"},
		{"pay stub from another year", KindW2, 2026, `{"status":"estimate","payStub":{"payDate":"2025-10-23","frequency":"biweekly"}}`,
			"w2.payStub.payDate", "must be from 2026"},
		{"make-up contribution year not earlier", KindW2, 2026, `{"status":"paper","box12":[{"code":"D","amount":100,"year":2026}]}`,
			"w2.box12.0.year", "must be before 2026"},
		{"more than four box 12 codes", KindW2, 2026, `{"status":"paper","box12":[{"code":"D"},{"code":"E"},{"code":"W"},{"code":"DD"},{"code":"C"}]}`,
			"w2.box12", "4 rows at most"},
		{"sale outside the year", Kind1099B, 2026, `{"status":"paper","sales":[{"description":"100 sh XYZ","dateSold":"2025-12-31","proceeds":100}]}`,
			"1099b.sales.0.dateSold", "must be in 2026"},
		{"composite sale outside the year", KindComposite, 2026, `{"status":"paper","b":{"sales":[{"dateSold":"2027-01-04"}]}}`,
			"composite.b.sales.0.dateSold", "must be in 2026"},
		{"refund year not earlier", Kind1099G, 2026, `{"status":"paper","box2":12000,"box3":2026}`,
			"1099g.box3", "earlier tax year"},
		{"first Roth year after the tax year", Kind1099R, 2026, `{"status":"paper","box11":2027}`,
			"1099r.box11", "can't be after 2026"},
		{"distribution code repeated", Kind1099R, 2026, `{"status":"paper","box7":["7","7"]}`,
			"1099r.box7.1", "listed twice"},
		{"three distribution codes", Kind1099R, 2025, `{"status":"paper","box7":["1","D","B"]}`,
			"1099r.box7", "2 entries at most"},
		{"2026-only Trump account box in 2025", Kind1099R, 2025, `{"status":"paper","trumpAccount":true}`,
			"1099r.trumpAccount", "2026 and later"},
		{"mortgage started after the year", Kind1098, 2025, `{"status":"paper","box3":"2026-02-01"}`,
			"1098.box3", "can't be after the end of 2025"},
		{"cash tips on a 2025 Form 1099-NEC", Kind1099NEC, 2025, `{"status":"paper","box1":100000,"box1b":2000}`,
			"1099nec.box1b", "2026 and later"},
		{"family leave on a 2025 Form 1099-G", Kind1099G, 2025, `{"status":"paper","box10":100}`,
			"1099g.box10", "2026 and later"},
		{"negative proceeds", Kind1099B, 2026, `{"status":"paper","sales":[{"proceeds":-1}]}`,
			"1099b.sales.0.proceeds", "Sales, row 1: Box 1d (Proceeds) can't be negative."},
		{"exception 24 before 2026", Kind1099R, 2025, `{"status":"paper","exceptionCode":"24"}`,
			"1099r.exceptionCode", `"24" is only on the forms for 2026 and later`},
		{"unknown status", KindW2, 2026, `{"status":"maybe"}`, "w2.status", `must be one of "paper", "estimate", "expected"`},
		{"cents with a decimal point", KindW2, 2026, `{"status":"paper","box1":128400.5}`, "w2.box1", "an amount in cents (a whole number)"},
		{"not coming, with an amount", Kind1099INT, 2026, `{"status":"notComing","issuerName":"Harbor Bank","box1":1500}`,
			"1099int.box1", "marked as not coming this year has no amounts"},
		{"gambling win from another year", KindW2G, 2026, `{"status":"paper","box1":120000,"box2":"2025-12-31"}`,
			"w2g.box2", "must be in 2026"},
		{"digital asset sale outside the year", Kind1099DA, 2026, `{"status":"paper","sales":[{"assetName":"Bitcoin","dateSold":"2027-01-02","proceeds":100}]}`,
			"1099da.sales.0.dateSold", "must be in 2026"},
		{"digital asset row in a 1099-B box", Kind1099DA, 2026, `{"status":"paper","sales":[{"form8949Box":"D"}]}`,
			"1099da.sales.0.form8949Box", "not a valid code"},
		{"composite 1099-R part with a later Roth year", KindComposite, 2026, `{"status":"paper","r":{"box1":100,"box11":2030}}`,
			"composite.r.box11", "can't be after 2026"},
		{"2026 car loan box on a 2025 lender statement", Kind1098VLI, 2025, `{"status":"paper","box1":320000,"box4":1800000}`,
			"1098vli.box4", "2026 and later"},
		{"2025 car question on a 2026 Form 1098-VLI", Kind1098VLI, 2026, `{"status":"paper","box1":320000,"originalUse":true}`,
			"1098vli.originalUse", "2025 and earlier"},
		{"car loan started after the year", Kind1098VLI, 2026, `{"status":"paper","box3a":"2027-02-01"}`,
			"1098vli.box3a", "can't be after the end of 2026"},
		{"negative statement total", Kind1099B, 2026, `{"status":"paper","statementProceeds":-1}`,
			"1099b.statementProceeds", "can't be negative"},
		{"unknown not-covered form", KindNotCovered, 2026, `{"status":"paper","form":"1099-xyz"}`,
			"notcovered.form", "must be one of"},
		{"joint share over 100%", Kind1098, 2026, `{"status":"paper","taxpayerShare":120}`,
			"1098.taxpayerShare", "percentage from 0 to 100"},
		{"unknown origin", KindW2, 2026, `{"status":"paper","origin":"scanner"}`,
			"w2.origin", "must be one of"},
		{"pay stub estimate on a 1099-INT", Kind1099INT, 2026, `{"status":"estimate","estimate":{"method":"payStub","asOf":"2026-10-23"},"box1":100}`,
			"1099int.estimate.method", "Only a W-2 can be estimated from a pay stub"},
		{"pay stub estimate without the pay stub", KindW2, 2026, `{"status":"estimate","estimate":{"method":"payStub"},"box1":100,"payStub":null}`,
			"w2.estimate.method", "the pay stub is missing"},
		{"2025 tips question on a 2026 Form 1099-NEC", Kind1099NEC, 2026, `{"status":"paper","box1":500000,"qualifiedTips":40000}`,
			"1099nec.qualifiedTips", "2025 and earlier"},
		{"2025 overtime question on a 2026 Form 1099-MISC", Kind1099MISC, 2026, `{"status":"paper","box3":500000,"qualifiedOvertime":40000}`,
			"1099misc.qualifiedOvertime", "2025 and earlier"},
		{"2025 tips question on a 2027 Form 1099-K", Kind1099K, 2027, `{"status":"estimate","box1a":500000,"qualifiedTips":40000}`,
			"1099k.qualifiedTips", "2025 and earlier"},
		{"2025 overtime question in a 2026 composite MISC part", KindComposite, 2026, `{"status":"paper","misc":{"box3":100,"qualifiedOvertime":100}}`,
			"composite.misc.qualifiedOvertime", "2025 and earlier"},
		{"expected W-2 with unreported tips", KindW2, 2026, `{"status":"expected","unreportedTips":{"received":120000}}`,
			"w2.unreportedTips.received", "An expected document has no amounts yet"},
		{"unknown unreported tips field", KindW2, 2026, `{"status":"paper","unreportedTips":{"allocated":120000}}`,
			"w2.unreportedTips.allocated", "doesn't know the field"},
		{"account number on a W-2G", KindW2G, 2026, `{"status":"paper","box1":250000,"accountNumber":"4471"}`,
			"w2g.accountNumber", "doesn't know the field"},
		{"composite 1099-R part of a dependent", KindComposite, 2026, `{"status":"paper","r":{"person":"d-leo","box1":100}}`,
			"composite.r.person", "yours or your spouse's"},
	}
	for _, c := range cases {
		err := v.Document(c.year, c.kind, json.RawMessage(c.body))
		if got := fieldErr(t, err); got != c.field {
			t.Errorf("%s: field %q, want %q (%v)", c.name, got, c.field, err)
			continue
		}
		if !strings.Contains(err.Error(), c.message) {
			t.Errorf("%s: message %q does not contain %q", c.name, err.Error(), c.message)
		}
	}
}

func TestSectionRules(t *testing.T) {
	v := Validator{}
	saved := now
	now = func() time.Time { return time.Date(2026, 11, 1, 12, 0, 0, 0, time.UTC) }
	defer func() { now = saved }()
	cases := []struct {
		name, section string
		year          int
		body          string
		field         string
		message       string
	}{
		{"dependent id kept for the filers", SectionPeople, 0, `{"dependents":[{"id":"spouse","firstName":"Leo"}]}`,
			"people.dependents.0.id", "kept for the people who file"},
		{"two dependents with one id", SectionPeople, 0, `{"dependents":[{"id":"d1"},{"id":"d1"}]}`,
			"people.dependents.1.id", "used twice"},
		{"dependent without an id", SectionPeople, 0, `{"dependents":[{"firstName":"Sofia"}]}`,
			"people.dependents.0.id", "needs an id"},
		{"ATIN for the taxpayer", SectionPeople, 0, `{"taxpayer":{"idKind":"atin"}}`,
			"people.taxpayer.idKind", "only for a child being adopted"},
		{"Social Security number in the household file", SectionPeople, 0, `{"taxpayer":{"firstName":"Harold","ssn":"123-45-6789"}}`,
			"people.taxpayer.ssn", "doesn't know the field"},
		{"birth date in the future", SectionPeople, 0, `{"dependents":[{"id":"d1","birthDate":"2027-01-05"}]}`,
			"people.dependents.0.birthDate", "can't be in the future"},
		{"death before birth", SectionPeople, 0, `{"spouse":{"birthDate":"1970-05-01","deathDate":"1969-01-01"}}`,
			"people.spouse.deathDate", "before the date of birth"},
		{"filer listed as a dependent", SectionProfile, 2026, `{"dependents":[{"person":"taxpayer"}]}`,
			"profile.dependents.0.person", "not your own dependents"},
		{"dependent listed twice", SectionProfile, 2026, `{"dependents":[{"person":"d1"},{"person":"d1"}]}`,
			"profile.dependents.1.person", "already listed"},
		{"spouse as qualifying person", SectionProfile, 2026, `{"qualifyingPerson":"spouse"}`,
			"profile.qualifyingPerson", "not you or your spouse"},
		{"bank number in the household file", SectionProfile, 2026, `{"refund":{"method":"deposit","routingNumber":"011000015"}}`,
			"profile.refund.routingNumber", "doesn't know the field"},
		{"IP PIN in the household file", SectionProfile, 2026, `{"you":{"ipPin":"123456"}}`,
			"profile.you.ipPin", "doesn't know the field"},
		{"2026 citizenship question in 2025", SectionProfile, 2025, `{"you":{"usStatus":true}}`,
			"profile.you.usStatus", "2026 and later"},
		{"months over 12", SectionProfile, 2026, `{"dependents":[{"person":"d1","monthsLivedWithYou":13}]}`,
			"profile.dependents.0.monthsLivedWithYou", "from 0 to 12"},
		{"life event twice", SectionProfile, 2026, `{"lifeEvents":["employer","employer"]}`,
			"profile.lifeEvents.1", "listed twice"},
		{"dependent's own pay", SectionIncome, 2026, `{"earned":[{"person":"d1","type":"householdWages","amount":100}]}`,
			"income.earned.0.person", "only your own or your spouse's pay"},
		{"HSA for a dependent", SectionHSA, 2026, `{"people":[{"person":"d1"}]}`,
			"hsa.people.0.person", "choose you or your spouse"},
		{"HSA person twice", SectionHSA, 2026, `{"people":[{"person":"taxpayer"},{"person":"taxpayer"}]}`,
			"hsa.people.1.person", "already listed"},
		{"coverage for 11 months", SectionHSA, 2026, `{"people":[{"person":"spouse","coverage":["self","self","self","self","self","self","self","self","self","self","self"]}]}`,
			"hsa.people.0.coverage", "each of the 12 months"},
		{"IRA for a dependent", SectionIRA, 2026, `{"people":[{"person":"d2"}]}`,
			"ira.people.0.person", "choose you or your spouse"},
		{"IRA contribution two years late", SectionIRA, 2026, `{"people":[{"person":"taxpayer","contributions":[{"kind":"traditional","date":"2028-01-10","amount":100}]}]}`,
			"ira.people.0.contributions.0.date", "can't count for 2026"},
		{"HSA contribution from the year before", SectionHSA, 2026, `{"people":[{"person":"spouse","contributions":[{"date":"2025-12-30","amount":100}]}]}`,
			"hsa.people.0.contributions.0.date", "can't count for 2026"},
		{"SEP contribution two years late", SectionAdjustments, 2026, `{"selfEmployedRetirement":[{"person":"taxpayer","plan":"sep","date":"2028-04-01","amount":100}]}`,
			"adjustments.selfEmployedRetirement.0.date", "can't count for 2026"},
		{"retirement balance of a dependent", SectionPlanning, 2026, `{"retirementBalances":[{"person":"d1","kind":"rothIra","balance":100}]}`,
			"planning.retirementBalances.0.person", "choose you or your spouse"},
		{"planning investment without id", SectionPlanning, 2026, `{"investments":[{"description":"Total market fund","term":"long","value":100}]}`,
			"planning.investments.0.id", "needs an id"},
		{"step done on a bad date", SectionPlanning, 2026, `{"stepsDone":{"plan1:s1":"Nov 5"}}`,
			"planning.stepsDone.plan1:s1", "YYYY-MM-DD"},
		{"business of a dependent", SectionBusiness, 2026, `{"businesses":[{"id":"b1","owner":"d1"}]}`,
			"business.businesses.0.owner", "you or your spouse"},
		{"carryover as a positive number", SectionPrior, 2026, `{"shortTermLossCarryover":250000}`,
			"prior.shortTermLossCarryover", "enter it as a negative amount"},
		{"charity carryover too old", SectionPrior, 2026, `{"charityCarryovers":[{"fromYear":2019,"kind":"cash","amount":100}]}`,
			"prior.charityCarryovers.0.fromYear", "from 2021 to 2025"},
		{"student twice", SectionEducation, 2026, `{"students":[{"person":"d1"},{"person":"d1"}]}`,
			"education.students.1.person", "already listed"},
		{"bad review key", SectionReview, 2026, `{"topics":{"gifts to charity":"done"}}`,
			"review.topics.gifts to charity", "not a valid key"},
		{"unknown topic status", SectionReview, 2026, `{"topics":{"charity":"finished"}}`,
			"review.topics.charity", "must be one of"},
		{"gift without id", SectionCharity, 2026, `{"gifts":[{"organization":"Food bank","amount":5000}]}`,
			"charity.gifts.0.id", "needs an id"},
		{"bad VIN", SectionAdjustments, 2026, `{"carLoans":[{"id":"c1","vin":"1HGCM82633A00435I"}]}`,
			"adjustments.carLoans.0.vin", "17 letters and digits"},
		// identity numbers of people outside the household are typed at print time
		{"alimony recipient's SSN in the household file", SectionAdjustments, 2026, `{"alimonyPaid":[{"id":"a1","amount":100,"recipientSsn":"321-54-9876"}]}`,
			"adjustments.alimonyPaid.0.recipientSsn", "doesn't know the field"},
		{"alimony payment without an id", SectionAdjustments, 2026, `{"alimonyPaid":[{"recipient":"Dana Ruiz","amount":100}]}`,
			"adjustments.alimonyPaid.0.id", "needs an id"},
		{"former spouse's SSN in the household file", SectionEstimates, 2026, `{"formerSpouseSsn":"456-78-1234"}`,
			"estimates.formerSpouseSsn", "doesn't know the field"},
		{"mortgage payee's SSN in the household file", SectionItemized, 2026, `{"mortgagePayee":{"name":"Ana Ruiz","tin":"123-45-6789"}}`,
			"itemized.mortgagePayee.tin", "doesn't know the field"},
		{"care provider's SSN in the household file", SectionChildcare, 2026, `{"providers":[{"id":"p1","tin":"123-45-6789"}]}`,
			"childcare.providers.0.tin", "doesn't know the field"},
		// dates that can't belong to the year
		{"gift from another year", SectionCharity, 2026, `{"gifts":[{"id":"g1","date":"2025-12-31","kind":"cash","amount":5000}]}`,
			"charity.gifts.0.date", "counts for 2025, not 2026"},
		{"estimated payment years later", SectionEstimates, 2026, `{"payments":[{"date":"2030-01-15","amount":100,"status":"planned"}]}`,
			"estimates.payments.0.date", "can't be estimated tax for 2026"},
		{"estimated payment two years early", SectionEstimates, 2026, `{"payments":[{"date":"2024-12-15","amount":100,"status":"paid"}]}`,
			"estimates.payments.0.date", "can't be estimated tax for 2026"},
		{"car loan from 2024", SectionAdjustments, 2026, `{"carLoans":[{"id":"c1","loanDate":"2024-11-30","interest":100}]}`,
			"adjustments.carLoans.0.loanDate", "only loans taken out after December 31, 2024"},
		{"car loan after the year", SectionAdjustments, 2025, `{"carLoans":[{"id":"c1","loanDate":"2026-02-01"}]}`,
			"adjustments.carLoans.0.loanDate", "isn't part of the 2025 return"},
		{"care for yourself", SectionChildcare, 2026, `{"persons":[{"person":"taxpayer","amount":100}]}`,
			"childcare.persons.0.person", "you can't be your own qualifying person"},
		{"care person twice", SectionChildcare, 2026, `{"persons":[{"person":"d1"},{"person":"d1","disabledOver12":true}]}`,
			"childcare.persons.1.person", "already listed"},
		{"2025 ACTC box in 2026", SectionProfile, 2026, `{"declineActc":true}`,
			"profile.declineActc", "2025 and earlier"},
		{"unknown voucher choice", SectionPrint, 2026, `{"vouchers":{"choice":"monthly"}}`,
			"print.vouchers.choice", "must be one of"},
		{"negative voucher", SectionPrint, 2026, `{"vouchers":{"choice":"chosen","amount1":-100}}`,
			"print.vouchers.amount1", "can't be negative"},
		{"filed line with a bad key", SectionPrint, 2026, `{"filed":{"date":"2027-04-10","lines":{"f1040 line 34":166800}}}`,
			"print.filed.lines.f1040 line 34", "not a valid key"},
		{"filed line not in cents", SectionPrint, 2026, `{"filed":{"lines":{"f1040.34":1668.5}}}`,
			"print.filed.lines.f1040.34", "a whole number"},
		{"unknown kind of charity", SectionCharity, 2026, `{"gifts":[{"id":"g1","charityType":"church"}]}`,
			"charity.gifts.0.charityType", "must be one of"},
	}
	for _, c := range cases {
		err := v.Section(c.year, c.section, json.RawMessage(c.body))
		if got := fieldErr(t, err); got != c.field {
			t.Errorf("%s: field %q, want %q (%v)", c.name, got, c.field, err)
			continue
		}
		if !strings.Contains(err.Error(), c.message) {
			t.Errorf("%s: message %q does not contain %q", c.name, err.Error(), c.message)
		}
	}
}

// The edges of the rules above stay allowed.
func TestRulesAllowTheirEdges(t *testing.T) {
	v := Validator{}
	sections := []struct{ section, body string }{
		{SectionEstimates, `{"payments":[{"date":"2025-12-20","amount":100,"status":"paid"},{"date":"2027-01-15","amount":100,"status":"planned"}],"jointWithFormerSpouse":true}`},
		{SectionAdjustments, `{"carLoans":[{"id":"c1","loanDate":"2025-01-01"},{"id":"c2","loanDate":"2026-12-31"}],"alimonyPaid":[{"id":"a1","recipient":"Dana Ruiz","amount":1200000,"agreementDate":"2016-05-02"}]}`},
		{SectionCharity, `{"gifts":[{"id":"g1","date":"2026-01-01","kind":"cash","amount":100},{"id":"g2","date":"2026-12-31","kind":"stock","charityType":"other","amount":100}]}`},
		{SectionChildcare, `{"providers":[{"id":"p1","name":"Little Oaks Center","ein":"94-1234567","amountPaid":480000},{"id":"p-nana","name":"Rosa Diaz","amountPaid":120000}],
			"persons":[{"person":"spouse","disabledOver12":true,"amount":300000},{"person":"d-sofia","amount":300000}]}`},
		{SectionItemized, `{"mortgageInterest":640000,"mortgagePayee":{"name":"Ana Ruiz","ein":"","address":"12 Oak St, Bend, OR"}}`},
		{SectionPrint, `{"vouchers":{"choice":"chosen","amount1":150000,"amount2":150000,"amount3":150000,"amount4":150000},
			"filed":{"date":"2027-04-10","method":"mail","lines":{"f1040.34":166800,"f1040.7a":-300000,"f1040sd.16":-300000}}}`},
		{SectionPrior, `{"charityCarryovers":[{"fromYear":2024,"kind":"capitalGainProperty","charityType":"public","amount":250000}]}`},
	}
	for _, c := range sections {
		if err := v.Section(2026, c.section, json.RawMessage(c.body)); err != nil {
			t.Errorf("%s: %v (field %s)", c.section, err, fieldErr(t, err))
		}
	}
	if err := v.Section(2025, SectionProfile, json.RawMessage(`{"declineActc":true,"declineEic":true,"paidOverHalfHomeCost":true}`)); err != nil {
		t.Errorf("2025 profile: %v", err)
	}
	documents := []struct {
		kind string
		year int
		body string
	}{
		{KindW2, 2026, `{"status":"estimate","estimate":{"method":"payStub"},"box1":100,"payStub":{"payDate":"2026-10-23","frequency":"biweekly"}}`},
		{Kind1099INT, 2026, `{"status":"estimate","estimate":{"method":"lastYear","raisePercent":3},"box1":100,"nominee":20,"accruedInterest":5}`},
		{Kind1099NEC, 2025, `{"status":"paper","box1":3000000,"qualifiedTips":400000,"qualifiedOvertime":0,"reportAs":"business","businessId":"b1"}`},
		{Kind1099MISC, 2025, `{"status":"paper","box3":500000,"qualifiedTips":0,"qualifiedOvertime":120000}`},
		{Kind1099K, 2025, `{"status":"paper","box1a":2500000,"qualifiedTips":310000,"reportAs":"business"}`},
		{KindW2, 2025, `{"status":"paper","box1":3100000,"box7":900000,"box8":150000,"qualifiedTips":900000,
			"unreportedTips":{"received":1400000,"reported":900000,"under20":12000,"qualified":1400000}}`},
		{KindComposite, 2026, `{"status":"paper","r":{"person":"spouse","box1":800000,"psoPremiums":0}}`},
		{KindW2G, 2026, `{"status":"paper","issuerName":"River Casino","issuerTin":"93-1234567","corrected":true,"box1":250000}`},
	}
	for _, c := range documents {
		if err := v.Document(c.year, c.kind, json.RawMessage(c.body)); err != nil {
			t.Errorf("%s %d: %v (field %s)", c.kind, c.year, err, fieldErr(t, err))
		}
	}
}

// Identity numbers are checked on their own: they never go into the household file.
func TestIdentityRules(t *testing.T) {
	good := `{"people":[{"person":"taxpayer","ssn":"123-45-6789","ipPin":"123456"},
		{"person":"spouse","ssn":"","ipPin":""},{"person":"d-leo","ssn":"912-93-4567","ipPin":""}],
		"formerSpouseSsn":"234-56-7890","alimony":[{"id":"a1","ssn":"234-56-7890"}],
		"mortgagePayeeSsn":"345-67-8901","careProviders":[{"id":"p-nana","ssn":"456-78-9012"}],
		"refund":{"routingNumber":"011000015","accountNumber":"4471-0099","accountType":"checking"}}`
	if err := ValidateIdentity(json.RawMessage(good)); err != nil {
		t.Fatalf("good identity: %v", err)
	}
	cases := []struct{ name, body, field, message string }{
		{"invalid SSN", `{"people":[{"person":"taxpayer","ssn":"666-12-3456"}]}`, "identity.people.0.ssn", "not a valid Social Security number"},
		{"SSN with letters", `{"people":[{"person":"taxpayer","ssn":"12a-45-6789"}]}`, "identity.people.0.ssn", "9 digits"},
		{"IP PIN for a dependent", `{"people":[{"person":"d-leo","ipPin":"123456"}]}`, "identity.people.0.ipPin",
			"Social Security numbers and PINs, row 1: an Identity Protection PIN goes on the return only for you and your spouse"},
		{"IP PIN of 5 digits", `{"people":[{"person":"taxpayer","ipPin":"12345"}]}`, "identity.people.0.ipPin", "6 digits"},
		{"person twice", `{"people":[{"person":"spouse"},{"person":"spouse"}]}`, "identity.people.1.person",
			"Social Security numbers and PINs, row 2: this person is already listed"},
		{"adoption number for the taxpayer", `{"people":[{"person":"taxpayer","ssn":"912-93-4567"}]}`, "identity.people.0.ssn", "only for a child being adopted"},
		{"adoption number for the spouse", `{"people":[{"person":"spouse","ssn":"912934567"}]}`, "identity.people.0.ssn", "only for a child being adopted"},
		{"one number for two people", `{"people":[{"person":"taxpayer","ssn":"123-45-6789"},{"person":"d-leo","ssn":"123456789"}]}`,
			"identity.people.1.ssn", "the number of row 1 too"},
		{"routing check digit", `{"refund":{"routingNumber":"011000016"}}`, "identity.refund.routingNumber", "check-digit"},
		{"routing first digits", `{"refund":{"routingNumber":"501000017"}}`, "identity.refund.routingNumber", "starts with 01 to 12 or 21 to 32"},
		{"account with spaces", `{"refund":{"accountNumber":"4471 0099"}}`, "identity.refund.accountNumber", "17 letters, digits and hyphens"},
		{"account of hyphens only", `{"refund":{"accountNumber":"----"}}`, "identity.refund.accountNumber", "at least one letter or digit"},
		{"unknown field", `{"people":[],"birthDate":"1974-03-02"}`, "identity.birthDate", "doesn't know the field"},
		{"former spouse's number", `{"formerSpouseSsn":"000-12-3456"}`, "identity.formerSpouseSsn", "not a valid Social Security number"},
		{"alimony recipient without its payment", `{"alimony":[{"ssn":"234-56-7890"}]}`, "identity.alimony.0.id", "needs an id"},
		{"one alimony payment twice", `{"alimony":[{"id":"a1","ssn":"234-56-7890"},{"id":"a1","ssn":"345-67-8901"}]}`,
			"identity.alimony.1.id", "used twice"},
		{"care provider's number", `{"careProviders":[{"id":"p1","ssn":"12-3456789x"}]}`, "identity.careProviders.0.ssn", "9 digits"},
		{"mortgage payee's number", `{"mortgagePayeeSsn":"123-00-4567"}`, "identity.mortgagePayeeSsn", "not a valid Social Security number"},
	}
	for _, c := range cases {
		err := ValidateIdentity(json.RawMessage(c.body))
		if got := fieldErr(t, err); got != c.field {
			t.Errorf("%s: field %q, want %q (%v)", c.name, got, c.field, err)
			continue
		}
		if !strings.Contains(err.Error(), c.message) {
			t.Errorf("%s: message %q does not contain %q", c.name, err.Error(), c.message)
		}
	}
	// no section or document has a place for anyone's identity numbers, in any year
	for _, tg := range targets() {
		if tg.what == "identity" {
			continue
		}
		for _, year := range tg.yearsOf() {
			for _, fp := range allFields(tg.name, tg.fields, year) {
				switch fp.f.Type {
				case TypeSSN, TypeIPPIN, TypeRouting, TypeAccount:
					t.Errorf("%s %d: %s holds an identity number (%s)", tg.name, year, fp.path, fp.f.Type)
				}
			}
		}
	}
	// and a number written as a Social Security number is refused in every
	// number field they have (employer identification numbers only)
	for _, c := range []struct{ kind, section, body, field string }{
		{Kind1099INT, "", `{"status":"paper","issuerTin":"123-45-6789"}`, "1099int.issuerTin"},
		{Kind1099NEC, "", `{"status":"paper","issuerTin":"123-45-6789"}`, "1099nec.issuerTin"},
		{"", SectionChildcare, `{"providers":[{"id":"p1","ein":"123-45-6789"}]}`, "childcare.providers.0.ein"},
		{"", SectionItemized, `{"mortgagePayee":{"name":"Ana Ruiz","ein":"123-45-6789"}}`, "itemized.mortgagePayee.ein"},
	} {
		var err error
		if c.kind != "" {
			err = Validator{}.Document(2026, c.kind, json.RawMessage(c.body))
		} else {
			err = Validator{}.Section(2026, c.section, json.RawMessage(c.body))
		}
		if got := fieldErr(t, err); got != c.field || !strings.Contains(err.Error(), "employer identification number") {
			t.Errorf("Social Security number in %s: field %q (%v)", c.field, got, err)
		}
	}
}

func TestScenarioRules(t *testing.T) {
	v := Validator{}
	good := `{"strategies":[
		{"id":"s1","type":"retirement401k","enabled":true,"params":{"person":"taxpayer","extra":1450000}},
		{"id":"s2","type":"harvestLosses","enabled":false,"params":null}],
		"notes":"Max savings"}`
	if err := v.Scenario(2026, json.RawMessage(good)); err != nil {
		t.Fatalf("good scenario: %v", err)
	}
	cases := []struct{ name, body, field string }{
		{"no type", `{"strategies":[{"id":"s1","enabled":true}]}`, "scenario.strategies.0.type"},
		{"bad type", `{"strategies":[{"id":"s1","type":"Roth Conversion"}]}`, "scenario.strategies.0.type"},
		{"params not an object", `{"strategies":[{"id":"s1","type":"x","params":[1]}]}`, "scenario.strategies.0.params"},
		{"same id twice", `{"strategies":[{"id":"s1","type":"a"},{"id":"s1","type":"b"}]}`, "scenario.strategies.1.id"},
		{"no id", `{"strategies":[{"type":"a"}]}`, "scenario.strategies.0.id"},
		{"unknown field", `{"strategies":[],"chosen":true}`, "scenario.chosen"},
	}
	for _, c := range cases {
		if got := fieldErr(t, v.Scenario(2026, json.RawMessage(c.body))); got != c.field {
			t.Errorf("%s: field %q, want %q", c.name, got, c.field)
		}
	}
}

func TestCheckOwner(t *testing.T) {
	cases := []struct {
		kind, owner string
		ok          bool
	}{
		{KindW2, PersonTaxpayer, true},
		{KindW2, PersonSpouse, true},
		{KindW2, OwnerJoint, false},
		{KindW2, "d1", false},
		{KindComposite, OwnerJoint, true},
		{Kind1098T, "d1", true},
		{Kind1098T, OwnerJoint, false},
		{KindSSA1099, OwnerJoint, false},
		{Kind1099R, PersonSpouse, true},
		{Kind1099R, "", false},
		{Kind1099INT, "Bad Owner", false},
		{"nope", PersonTaxpayer, false},
	}
	for _, c := range cases {
		err := CheckOwner(c.kind, c.owner, nil)
		if (err == nil) != c.ok {
			t.Errorf("CheckOwner(%q, %q) = %v, want ok=%v", c.kind, c.owner, err, c.ok)
		}
	}
}

// A payout from an IRA or plan belongs to one person, so the Form 1099-R part
// of a joint brokerage statement must say whose it is (final-ux 3.4: "RETIREMENT
// (1099-R) · Maria's IRA" inside the joint Meridian statement).
func TestCheckOwnerCompositeRetirementPart(t *testing.T) {
	maria := `{"status":"paper","r":{"person":"spouse","box1":800000,"box7":["7"],"iraSepSimple":true}}`
	nobody := `{"status":"paper","r":{"box1":800000,"box7":["7"]}}`
	cases := []struct {
		name, owner, body, field, message string
	}{
		{"joint, the payout is Maria's", OwnerJoint, maria, "", ""},
		{"joint, whose payout not said", OwnerJoint, nobody, "composite.r.person", "belongs to one of you"},
		{"joint, an empty part needs no person", OwnerJoint, `{"status":"expected","r":{"box7":[],"states":[]}}`, "", ""},
		{"joint, only a code still needs a person", OwnerJoint, `{"status":"paper","r":{"box7":["G"]}}`, "composite.r.person", "Choose whose it is"},
		{"joint, no 1099-R part", OwnerJoint, `{"status":"paper","r":null,"int":{"box1":100}}`, "", ""},
		{"Maria's own statement", PersonSpouse, maria, "", ""},
		{"one person's statement, person left blank", PersonTaxpayer, nobody, "", ""},
		{"Harold's statement holding Maria's payout", PersonTaxpayer, maria, "composite.r.person", "this statement is yours alone, so its payout can't be your spouse's"},
		{"a body that can't be read is left to the Validator", OwnerJoint, `{"r":`, "", ""},
	}
	for _, c := range cases {
		err := CheckOwner(KindComposite, c.owner, json.RawMessage(c.body))
		if got := fieldErr(t, err); got != c.field {
			t.Errorf("%s: field %q, want %q (%v)", c.name, got, c.field, err)
			continue
		}
		if err != nil && !strings.Contains(err.Error(), c.message) {
			t.Errorf("%s: message %q does not contain %q", c.name, err.Error(), c.message)
		}
	}
	// the Validator itself refuses a payout of a dependent, whatever the owner
	err := Validator{}.Document(2026, KindComposite, json.RawMessage(`{"status":"paper","r":{"person":"d-leo","box1":100}}`))
	if got := fieldErr(t, err); got != "composite.r.person" {
		t.Errorf("payout of a dependent: field %q (%v)", got, err)
	}
}

func TestNumberKinds(t *testing.T) {
	cases := map[string]string{
		"123456789": "ssn", "001010001": "ssn", "899991234": "ssn",
		"000123456": "", "666123456": "", "123004567": "", "123450000": "",
		"912701234": "itin", "950501234": "itin", "999991234": "itin", "912931234": "atin",
		"912401234": "", "912891234": "", "12345678": "",
	}
	for in, want := range cases {
		if got := numberKind(in); got != want {
			t.Errorf("numberKind(%s) = %q, want %q", in, got, want)
		}
	}
	for _, ok := range []string{"011000015", "021000021", "121000248", "322271627"} {
		if p := routingProblem(ok); p != "" {
			t.Errorf("routing %s refused: %s", ok, p)
		}
	}
}

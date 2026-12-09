package engine

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"sort"
	"strings"
	"testing"
)

// web/src/api/engine.ts mirrors the engine's JSON. This test reads it and
// checks that every engine type reachable from the route shapes has an
// interface there with exactly its JSON fields, optional exactly where Go
// omits empty values, with matching types.
//
// The go command does not watch files outside the module: after changing
// only engine.ts, run this test with -count=1.

const engineTS = "../../../web/src/api/engine.ts"

// roots are the request and answer shapes of the routes (CONTRACT-2.md).
var roots = []any{
	YearResult{}, YearBox{}, PlanRequest{}, PlanResult{}, StrategyCatalog{}, DidItRequest{}, DidItResult{}, FollowUp{},
	OptimizeRequest{}, OptimizeJob{}, CompareRequest{}, CompareResult{}, TwoYearsResult{}, IncomeSits{}, NextThousand{},
	PrintPackage{}, SaveRequest{}, SavedCopy{}, FiledRequest{}, ReopenRequest{}, ReportRequest{}, RememberedIdentity{},
	PayStubRequest{}, PayStubEstimate{}, RoughNumbers{}, RoughResult{}, NextYearRequest{}, NextYearResult{}, TaxTables{}, FormLines{},
	Home{}, StepRequest{}, SampleState{}, OverrideRequest{}, NoteRequest{}, SignOffRequest{}, SignOff{}, PreviewMap{},
	BringInSources{}, BringInRequest{}, RefreshRequest{}, BringInResult{},
}

var (
	tsInterface = regexp.MustCompile(`(?m)^export interface (\w+) \{`)
	tsProp      = regexp.MustCompile(`^\s+(\w+)(\?)?: ([^;]+);`)
)

func readEngineTS(t *testing.T) map[string]map[string]string {
	t.Helper()
	b, err := os.ReadFile(filepath.FromSlash(engineTS))
	if err != nil {
		t.Fatalf("read %s: %v", engineTS, err)
	}
	src := string(b)
	out := map[string]map[string]string{}
	for _, m := range tsInterface.FindAllStringSubmatchIndex(src, -1) {
		name := src[m[2]:m[3]]
		body := src[m[1]:]
		body = body[:strings.Index(body, "\n}")]
		props := map[string]string{}
		for _, ln := range strings.Split(body, "\n") {
			if pm := tsProp.FindStringSubmatch(ln); pm != nil {
				props[pm[1]+pm[2]] = strings.TrimSpace(pm[3])
			}
		}
		if out[name] != nil {
			t.Fatalf("engine.ts declares %s twice", name)
		}
		out[name] = props
	}
	return out
}

// tsTypeOf is the TypeScript type a Go type is written as in engine.ts.
func tsTypeOf(t reflect.Type) string {
	if t == reflect.TypeOf(json.RawMessage{}) {
		return "unknown"
	}
	switch t.Kind() {
	case reflect.Pointer:
		return tsTypeOf(t.Elem())
	case reflect.Slice:
		inner := tsTypeOf(t.Elem())
		if strings.Contains(inner, " ") {
			inner = "(" + inner + ")"
		}
		return inner + "[]"
	case reflect.Map:
		return "Record<string, " + tsTypeOf(t.Elem()) + ">"
	case reflect.Struct:
		return t.Name()
	case reflect.String:
		return "string"
	case reflect.Bool:
		return "boolean"
	case reflect.Int, reflect.Int64, reflect.Int32, reflect.Float64:
		return "number"
	}
	return "unknown"
}

func TestEngineTypeScriptMirror(t *testing.T) {
	ts := readEngineTS(t)
	seen := map[reflect.Type]bool{}
	var visit func(rt reflect.Type)
	visit = func(rt reflect.Type) {
		for rt.Kind() == reflect.Pointer || rt.Kind() == reflect.Slice || rt.Kind() == reflect.Map {
			rt = rt.Elem()
		}
		if rt.Kind() != reflect.Struct || seen[rt] || rt == reflect.TypeOf(json.RawMessage{}) {
			return
		}
		seen[rt] = true
		if !strings.HasSuffix(rt.PkgPath(), "/engine") {
			// model types are mirrored in model.ts (checked by the model's test)
			return
		}
		props, ok := ts[rt.Name()]
		if !ok {
			t.Errorf("engine.ts has no interface %s", rt.Name())
			return
		}
		want := map[string]string{}
		for i := 0; i < rt.NumField(); i++ {
			f := rt.Field(i)
			tag := f.Tag.Get("json")
			name, opts, _ := strings.Cut(tag, ",")
			if name == "" || name == "-" || !f.IsExported() {
				continue
			}
			typ := tsTypeOf(f.Type)
			key := name
			if strings.Contains(opts, "omitempty") {
				key += "?"
			} else if f.Type.Kind() == reflect.Pointer {
				typ += " | null"
			}
			want[key] = typ
			visit(f.Type)
		}
		for k, typ := range want {
			got, ok := props[k]
			if !ok {
				t.Errorf("engine.ts %s lacks %s (want %s: %s)", rt.Name(), k, k, typ)
				continue
			}
			if got != typ {
				t.Errorf("engine.ts %s.%s is %s, want %s", rt.Name(), k, got, typ)
			}
		}
		for k := range props {
			if _, ok := want[k]; !ok {
				t.Errorf("engine.ts %s has %s, which the Go type does not", rt.Name(), k)
			}
		}
	}
	for _, r := range roots {
		visit(reflect.TypeOf(r))
	}
	// every interface in engine.ts is a Go type (nothing left over)
	var extra []string
	for name := range ts {
		found := false
		for rt := range seen {
			if rt.Name() == name && strings.HasSuffix(rt.PkgPath(), "/engine") {
				found = true
			}
		}
		if !found {
			extra = append(extra, name)
		}
	}
	sort.Strings(extra)
	if len(extra) > 0 {
		t.Errorf("engine.ts interfaces with no Go type behind them: %v", extra)
	}
}

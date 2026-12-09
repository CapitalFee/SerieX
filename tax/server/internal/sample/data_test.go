package sample

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"seriextax/internal/model"
)

// TestBodiesPassTheModel checks every body of the sample with the model's
// validator and owner rule, as the store and the API do when it is saved (the
// owner rule is checked here too, ahead of the API calling it).
func TestBodiesPassTheModel(t *testing.T) {
	var v model.Validator
	mustJSON := func(x any) json.RawMessage {
		t.Helper()
		b, err := json.Marshal(x)
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	if err := v.Section(0, model.SectionPeople, mustJSON(people())); err != nil {
		t.Errorf("people: %v", err)
	}
	for _, s := range sections2026() {
		if err := v.Section(Year, s.name, mustJSON(s.body)); err != nil {
			t.Errorf("section %s: %v", s.name, err)
		}
	}
	docs := append([]document{{key: haroldW2, kind: model.KindW2, owner: model.PersonTaxpayer, body: haroldEmployer()}}, documents2026()...)
	keys := map[string]bool{}
	for _, d := range docs {
		if keys[d.key] {
			t.Errorf("document key %q used twice", d.key)
		}
		keys[d.key] = true
		if err := v.Document(Year, d.kind, mustJSON(d.body)); err != nil {
			t.Errorf("document %s: %v", d.key, err)
		}
		if err := model.CheckOwner(d.kind, d.owner, mustJSON(d.body)); err != nil {
			t.Errorf("document %s owner %q: %v", d.key, d.owner, err)
		}
	}
	// The estimate as the pay stub dialog saves it: the pay stub with the
	// employer boxes and the projected amounts.
	w2 := haroldEmployer()
	stub := haroldStub()
	w2.PayStub, w2.Estimate = &stub, &model.Estimate{Method: "payStub", AsOf: stub.PayDate}
	w2.Wages, w2.FederalWithheld = 152_000_00, 24_300_00
	if err := v.Document(Year, model.KindW2, mustJSON(w2)); err != nil {
		t.Errorf("Harold's estimated W-2: %v", err)
	}
	// Every topic mark names a Details topic of the workpaper.
	topics := []string{"people", "questions", "lastYear", "selfEmployment", "tipsOvertime", "otherIncome", "estimates",
		"charity", "retirementHealth", "educator", "medical", "stateLocalTaxes", "mortgage", "carLoan", "childCare",
		"education", "planning", "choices", "jointItems"}
	known := map[string]bool{}
	for _, id := range topics {
		known[id] = true
	}
	for id := range review().Topics {
		if !known[id] {
			t.Errorf("review topic %q is not a Details topic", id)
		}
	}
	if _, ok := review().Topics["medical"]; ok {
		t.Errorf("medical costs is the one topic left (\"② Details 1 left\")")
	}
}

// TestWholeDollars checks the rounding of the estimated W-2 boxes.
func TestWholeDollars(t *testing.T) {
	for _, c := range []struct{ in, want model.Cents }{
		{151_999_98, 152_000_00}, {24_300_02, 24_300_00}, {10_000_49, 10_000_00}, {10_000_50, 10_001_00}, {0, 0},
	} {
		if got := wholeDollars(c.in); got != c.want {
			t.Errorf("wholeDollars(%d) = %d, want %d", c.in, got, c.want)
		}
	}
}

// TestRegistry checks the file that names the sample household.
func TestRegistry(t *testing.T) {
	dir := t.TempDir()
	r := NewRegistry(dir)
	if id, err := r.ID(); err != nil || id != "" {
		t.Fatalf("empty registry: %q %v", id, err)
	}
	if ok, _ := r.Is(""); ok {
		t.Fatal("an empty id is never the sample")
	}
	if err := r.Set("abc123defg"); err != nil {
		t.Fatal(err)
	}
	if id, err := r.ID(); err != nil || id != "abc123defg" {
		t.Fatalf("after Set: %q %v", id, err)
	}
	if ok, _ := r.Is("abc123defg"); !ok {
		t.Fatal("Is is false for the sample")
	}
	if ok, _ := r.Is("other1234x"); ok {
		t.Fatal("Is is true for another household")
	}
	info, err := os.Stat(filepath.Join(dir, RegistryFile))
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("registry file: %v %v", info, err)
	}
	entries, _ := os.ReadDir(dir)
	if len(entries) != 1 {
		t.Fatalf("temporary files left: %v", entries)
	}
	// A damaged file names no household, so a new sample is made.
	if err := os.WriteFile(filepath.Join(dir, RegistryFile), []byte("{not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	if id, err := r.ID(); err != nil || id != "" {
		t.Fatalf("damaged registry: %q %v", id, err)
	}
}

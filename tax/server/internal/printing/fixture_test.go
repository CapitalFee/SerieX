package printing

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"seriextax/internal/engine"
	"seriextax/internal/identity"
	"seriextax/internal/model"
	"seriextax/internal/store"
)

// The Ferrante household of final-ux, saved through the real store with the
// model's validator, figured by the real engine and calculator.

const ferrantePeople = `{
 "taxpayer": {"firstName":"Harold","middleInitial":"J","lastName":"Ferrante","birthDate":"1964-03-12","idKind":"ssn"},
 "spouse": {"firstName":"Maria","middleInitial":"L","lastName":"Ferrante","birthDate":"1966-07-20","idKind":"ssn"},
 "dependents": [
  {"id":"leo","firstName":"Leo","lastName":"Ferrante","birthDate":"2007-05-02","idKind":"ssn","relationship":"son","citizenship":"usCitizen"},
  {"id":"sofia","firstName":"Sofia","lastName":"Ferrante","birthDate":"2011-09-15","idKind":"ssn","relationship":"daughter","citizenship":"usCitizen"}
 ]}`

const ferranteProfile = `{
 "married": true, "filingStatus": "mfj",
 "address": {"street":"1200 SE Lambert St","apt":"","city":"Portland","state":"OR","zip":"97202","country":"","province":"","postalCode":""},
 "phone": "503-555-0142", "email": "ferrantes@example.com",
 "you": {"occupation":"Logistics manager","usStatus":true},
 "spouse": {"occupation":"Teacher","usStatus":true},
 "dependents": [
  {"person":"leo","monthsLivedWithYou":12,"livedInUs":true,"student":true},
  {"person":"sofia","monthsLivedWithYou":12,"livedInUs":true}
 ],
 "digitalAssets": false, "deduction": "auto", "refund": {"method":"deposit"},
 "designee": {"allow": false}}`

const ferranteCharity = `{"gifts": [
 {"id":"g1","organization":"St. Jude's","date":"2026-03-14","kind":"cash","amount":120000},
 {"id":"g2","organization":"Food bank","date":"2026-09-28","kind":"cash","amount":50000}]}`

const ferranteAdjustments = `{"educator": [{"person":"spouse","amount":35000}]}`

var ferranteDocs = []struct{ kind, label, owner, data string }{
	{"w2", "W-2 Brightline Logistics", "taxpayer", `{"status":"estimate","estimate":{"method":"payStub","asOf":"2026-10-23"},
	  "payStub":{"payDate":"2026-10-23","frequency":"biweekly","ytdGross":13707692,"ytdFederalTax":2056154,"ytdRetirement":846154,"takeHome":400400},
	  "issuerName":"Brightline Logistics","issuerTin":"12-3456789","box1":15200000,"box2":2430000,"box3":16200000,"box4":1004400,
	  "box5":16200000,"box6":234900,"box12":[{"code":"D","amount":1000000}],"retirementPlan":true,
	  "states":[{"state":"OR","employerStateId":"","stateWages":15200000,"stateTax":1120000,"localWages":0,"localTax":0,"locality":""}]}`},
	{"w2", "W-2 Lakeview School District", "spouse", `{"status":"paper","issuerName":"Lakeview School District","issuerTin":"93-1234567",
	  "box1":6288000,"box2":750000,"box3":6588000,"box4":408456,"box5":6588000,"box6":95526,"box12":[{"code":"E","amount":300000}],"retirementPlan":true}`},
	{"composite", "Meridian Brokerage statement", "joint", `{"status":"paper","issuerName":"Meridian Brokerage","accountNumber":"4471",
	  "div":{"box1a":1284763,"box1b":1120644,"box2a":391820,"box3":41209},
	  "int":{"box1":214388,"box3":80612},
	  "b":{"sales":[{"form8949Box":"D","description":"Long-term sales, cost reported","term":"long","proceeds":14839255,"costBasis":14338831,"basisReported":true,"summary":true}],
	       "statementProceeds":14839255,"statementCostBasis":14338831},
	  "r":{"person":"spouse","box1":800000,"box2a":0,"taxableNotDetermined":true,"box4":80000,"box7":["7"],"iraSepSimple":true}}`},
	{"1098", "1098 Harbor Bank", "joint", `{"status":"paper","issuerName":"Harbor Bank","box1":840000,"propertyTax":990000}`},
	{"1098t", "1098-T State University", "leo", `{"status":"paper","issuerName":"State University","box1":1800000,"box5":500000}`},
}

// nov1 is the day of the design's screens.
var nov1 = time.Date(2026, time.November, 1, 10, 0, 0, 0, time.Local)

type fixture struct {
	year int
	t    testing.TB
	mgr  *store.Manager
	eng  *engine.Engine
	p    *Printer
	h    *store.Household
	ctx  context.Context
	now  time.Time
	data string
}

// newFixture saves the Ferrante household's 2026 return in a new store and
// returns a printer on it, with its clock on now.
func newFixture(t testing.TB, now time.Time) *fixture {
	t.Helper()
	dir := t.TempDir()
	mgr, err := store.NewManager(dir)
	if err != nil {
		t.Fatal(err)
	}
	mgr.SetAutoBackups(false)
	mgr.SetValidator(model.Validator{})
	t.Cleanup(mgr.CloseAll)
	f := &fixture{year: 2026, t: t, mgr: mgr, ctx: context.Background(), now: now, data: dir}
	f.eng = engine.New(mgr, engine.Options{Now: func() time.Time { return f.now }})
	ids, err := identity.New(dir)
	if err != nil {
		t.Fatal(err)
	}
	f.p = New(f.eng, ids)
	id, err := mgr.Create(f.ctx, "Ferrante household", 2026, "return")
	if err != nil {
		t.Fatal(err)
	}
	if f.h, err = mgr.Open(id); err != nil {
		t.Fatal(err)
	}
	f.put(0, "people", ferrantePeople)
	f.put(2026, "profile", ferranteProfile)
	f.put(2026, "charity", ferranteCharity)
	f.put(2026, "adjustments", ferranteAdjustments)
	for _, d := range ferranteDocs {
		if _, err := f.h.AddDocument(f.ctx, 2026, d.kind, d.label, d.owner, json.RawMessage(d.data)); err != nil {
			t.Fatalf("document %s: %v", d.label, err)
		}
	}
	return f
}

// put saves a section over whatever is there.
func (f *fixture) put(year int, name, data string) {
	f.t.Helper()
	sec, err := f.h.Section(f.ctx, year, name)
	if err != nil {
		f.t.Fatal(err)
	}
	if _, err := f.h.PutSection(f.ctx, year, name, sec.Rev, json.RawMessage(data)); err != nil {
		f.t.Fatalf("section %s: %v", name, err)
	}
}

// doc returns a document by label.
func (f *fixture) doc(label string) store.Document {
	f.t.Helper()
	ds, err := f.h.Documents(f.ctx, f.year)
	if err != nil {
		f.t.Fatal(err)
	}
	for _, d := range ds {
		if d.Label == label {
			return d
		}
	}
	f.t.Fatalf("no document %q", label)
	return store.Document{}
}

// updateDoc changes a document's body with fn.
func (f *fixture) updateDoc(label string, fn func(m map[string]any)) {
	f.t.Helper()
	d := f.doc(label)
	var m map[string]any
	if err := json.Unmarshal(d.Data, &m); err != nil {
		f.t.Fatal(err)
	}
	fn(m)
	b, _ := json.Marshal(m)
	if _, err := f.h.UpdateDocument(f.ctx, f.year, d.ID, d.Rev, nil, nil, nil, b); err != nil {
		f.t.Fatalf("update %s: %v", label, err)
	}
}

// makeFinal turns the household into one whose return can print a final
// copy, as far as the household's data goes: the real W-2 replaces Harold's
// estimate and Maria's IRA payout question is answered.
func (f *fixture) makeFinal() {
	f.t.Helper()
	f.updateDoc("W-2 Brightline Logistics", func(m map[string]any) {
		m["status"] = "paper"
	})
	f.updateDoc("Meridian Brokerage statement", func(m map[string]any) {
		r := m["r"].(map[string]any)
		r["box2a"] = 800000
		r["taxableNotDetermined"] = false
	})
}

// pdfText is the text of a PDF (poppler's pdftotext, in reading layout).
func pdfText(t testing.TB, pdf []byte, first, last int) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "f.pdf")
	if err := os.WriteFile(path, pdf, 0o600); err != nil {
		t.Fatal(err)
	}
	args := []string{"-layout"}
	if first > 0 {
		args = append(args, "-f", strconv.Itoa(first), "-l", strconv.Itoa(last))
	}
	out, err := exec.Command("pdftotext", append(args, path, "-")...).Output()
	if err != nil {
		t.Fatalf("pdftotext: %v", err)
	}
	return string(out)
}

// pdfInfoPages is the page count poppler reads.
func pdfInfoPages(t testing.TB, pdf []byte) int {
	t.Helper()
	path := filepath.Join(t.TempDir(), "f.pdf")
	if err := os.WriteFile(path, pdf, 0o600); err != nil {
		t.Fatal(err)
	}
	out, err := exec.Command("pdfinfo", path).Output()
	if err != nil {
		t.Fatalf("pdfinfo: %v", err)
	}
	for _, line := range strings.Split(string(out), "\n") {
		if k, v, ok := strings.Cut(line, ":"); ok && strings.TrimSpace(k) == "Pages" {
			n, _ := strconv.Atoi(strings.TrimSpace(v))
			return n
		}
	}
	return 0
}

func requirePoppler(t testing.TB) {
	t.Helper()
	for _, tool := range []string{"pdftotext", "pdfinfo", "pdftoppm"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skipf("%s (poppler) is not installed", tool)
		}
	}
}

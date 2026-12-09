package api

// Real HTTP requests to the print routes (track B9), through the real router
// and request guard, on a store in a temporary folder with the model's
// validator. The household is entered through the API, as the web client
// does.

import (
	"encoding/json"
	"net/http/httptest"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"seriextax/internal/engine"
	"seriextax/internal/httpx"
	"seriextax/internal/identity"
	"seriextax/internal/model"
	"seriextax/internal/store"
)

// newPrintServer is newEngServer with its clock and data folder at hand.
func newPrintServer(t *testing.T, now time.Time) (*engServer, string) {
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
	RegisterEngine(rt, mgr, engine.New(mgr, engine.Options{Now: func() time.Time { return now }}))
	srv := httptest.NewServer(httpx.Guard(rt.Mux, nil))
	t.Cleanup(func() {
		srv.Close()
		mgr.CloseAll()
	})
	return &engServer{t: t, url: srv.URL}, mgr.Dir()
}

func TestPrintRoutes(t *testing.T) {
	s, dir := newPrintServer(t, time.Date(2026, 11, 1, 10, 0, 0, 0, time.Local))
	hid := s.enterFerrante()
	h := "/api/h/" + hid
	y := h + "/y/2026"

	// The package of the step.
	var pk engine.PrintPackage
	s.expect(s.call("GET", y+"/print/package", nil), 200, &pk)
	if pk.What != "return" || len(pk.Forms) < 3 || pk.Forms[0].ID != "f1040" || len(pk.Checks) != 10 || pk.FinalReady || pk.ToDo == 0 ||
		len(pk.Files) < 4 || pk.Files[0].ID != "irs" || pk.Files[0].Pages < 2 || pk.Notice == "" || len(pk.Dates) == 0 || len(pk.Identity) == 0 {
		t.Fatalf("package %+v", pk)
	}
	var raw map[string]json.RawMessage
	json.Unmarshal(s.call("GET", y+"/print/package", nil).body, &raw)
	for _, k := range []string{"forms", "checks", "files", "copies", "dates", "identity"} {
		if string(raw[k]) == "null" {
			t.Errorf("%s is null", k)
		}
	}
	s.expectError(s.call("GET", y+"/print/package?what=bogus", nil), 400, "validation", "what")
	s.expectError(s.call("GET", y+"/print/package?what=plan", nil), 400, "validation", "plan")
	s.expectError(s.call("GET", y+"/print/package?what=plan&plan=x", nil), 400, "validation", "plan")
	s.expectError(s.call("GET", y+"/print/package?what=plan&plan=99", nil), 404, "not_found", "")
	s.expectError(s.call("GET", h+"/y/2025/print/package", nil), 404, "not_found", "")
	var ext engine.PrintPackage
	s.expect(s.call("GET", y+"/print/package?what=extension", nil), 200, &ext)
	if ext.What != "extension" || len(ext.Files) != 1 || ext.Files[0].ID != "extension" || !strings.Contains(ext.Files[0].Words, "File it by Apr 15, 2027.") {
		t.Errorf("extension package %+v", ext.Files)
	}

	// A draft download: a PDF named as final-ux 9.3, with its pages.
	a := s.call("POST", y+"/print/save", map[string]any{"file": "irs", "copy": "draft"})
	if a.status != 200 || a.header.Get("Content-Type") != "application/pdf" || !strings.HasPrefix(string(a.body), "%PDF-") {
		t.Fatalf("save: %d %s", a.status, a.header)
	}
	cd := a.header.Get("Content-Disposition")
	if !strings.HasPrefix(cd, `attachment; filename="Ferrante household 2026 Form 1040 DRAFT 2026-11-01.pdf"`) ||
		!strings.Contains(cd, "filename*=UTF-8''Ferrante%20household%202026%20Form%201040%20DRAFT%202026-11-01.pdf") {
		t.Errorf("disposition %q", cd)
	}
	if a.header.Get("X-SerieX-Pages") != strconv.Itoa(pk.Files[0].Pages) || a.header.Get("X-SerieX-Identity") != "" ||
		a.header.Get("Cache-Control") != "no-store" || a.header.Get("Content-Length") != strconv.Itoa(len(a.body)) {
		t.Errorf("headers %v", a.header)
	}
	// The preview is the same draft, shown in place, and saves nothing.
	p := s.call("POST", y+"/print/preview", map[string]any{"file": "yours", "copy": "final"})
	if p.status != 200 || !strings.HasPrefix(p.header.Get("Content-Disposition"), "inline; ") || !strings.HasPrefix(string(p.body), "%PDF-") {
		t.Errorf("preview %d %v", p.status, p.header)
	}
	var copies []engine.SavedCopy
	s.expect(s.call("GET", y+"/print/copies", nil), 200, &copies)
	if len(copies) != 1 || copies[0].Copy != "draft" || copies[0].FileName != "Ferrante household 2026 Form 1040 DRAFT 2026-11-01.pdf" || copies[0].OutOfDate {
		t.Errorf("copies %+v", copies)
	}
	// A final copy of 2026 waits for the final IRS forms (and the other checks).
	s.expectError(s.call("POST", y+"/print/save", map[string]any{"file": "irs", "copy": "final"}), 409, "conflict", "finalForms")
	s.expectError(s.call("POST", y+"/print/save", map[string]any{"file": "report", "copy": "draft"}), 400, "validation", "file")
	s.expectError(s.call("POST", y+"/print/save", map[string]any{"file": "irs"}), 400, "validation", "copy")
	s.expectError(s.call("POST", y+"/print/save", map[string]any{"file": "irs", "copy": "plan"}), 400, "validation", "plan")
	s.expectError(s.call("POST", y+"/print/save", map[string]any{"file": "payments", "copy": "draft"}), 409, "conflict", "")
	s.expectError(s.call("POST", y+"/print/report", map[string]any{"plan": 0}), 400, "validation", "plan")

	// Remembered numbers: the screens see the last 4 digits, never a PIN's.
	ids, err := identity.For(dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := ids.Put(hid, identity.Record{Numbers: identity.Numbers{"taxpayer": "123-45-6789", "spouse": "234-56-7890"},
		PINs: identity.PINs{"taxpayer": {PIN: "246810"}}, Bank: &identity.BankAccount{Routing: "021000021", Account: "4400-0512-34", Type: "checking"}}); err != nil {
		t.Fatal(err)
	}
	var rem engine.RememberedIdentity
	a = s.call("GET", h+"/identity", nil)
	s.expect(a, 200, &rem)
	if !rem.Remembered || len(rem.People) != 2 || rem.People[0].SSN != "•••-••-6789" || rem.People[0].Name != "Harold Ferrante" ||
		!rem.People[0].IPPIN || !strings.HasPrefix(rem.People[0].IPPinWords, "Remembered for ") || rem.Refund != "checking account ending 1234" {
		t.Errorf("remembered %+v", rem)
	}
	for _, v := range []string{"123456789", "234567890", "246810", "021000021", "05123"} {
		if strings.Contains(string(a.body), v) {
			t.Errorf("the answer shows %q", v)
		}
	}
	// A draft prints the last 4 digits of the remembered numbers.
	a = s.call("POST", y+"/print/save", map[string]any{"file": "irs", "copy": "draft"})
	if a.status != 200 || a.header.Get("X-SerieX-Identity") != "" {
		t.Errorf("draft with remembered numbers: %d %v", a.status, a.header)
	}
	if s.call("DELETE", h+"/identity", nil).status != 204 {
		t.Error("forget")
	}
	s.expect(s.call("GET", h+"/identity", nil), 200, &rem)
	if rem.Remembered || len(rem.People) != 0 || rem.Outside == nil {
		t.Errorf("after forget %+v", rem)
	}
	if _, err := ids.Get(hid); err == nil {
		t.Error("the store still has the numbers")
	}
}

func TestPrintFiledRoutes(t *testing.T) {
	s, _ := newPrintServer(t, time.Date(2027, 4, 20, 10, 0, 0, 0, time.Local))
	hid := s.enterFerrante()
	y := "/api/h/" + hid + "/y/2026"
	s.expectError(s.call("POST", y+"/print/filed", map[string]any{"date": "2027-05-01", "method": "mail"}), 400, "validation", "date")
	s.expectError(s.call("POST", y+"/print/filed", map[string]any{"date": "2027-04-10", "method": "pigeon"}), 400, "validation", "method")
	var yr store.Year
	s.expect(s.call("POST", y+"/print/filed", map[string]any{"date": "2027-04-10", "method": "mail", "note": "Certified mail"}), 200, &yr)
	if yr.Year != 2026 || yr.Status != "filed" {
		t.Errorf("filed year %+v", yr)
	}
	var res engine.YearResult
	s.expect(s.call("GET", y+"/result", nil), 200, &res)
	if res.Filed != "2027-04-10" || !strings.Contains(res.ResultBox.Headline, "Filed Apr 10, 2027") {
		t.Errorf("result after filing: %q %q", res.Filed, res.ResultBox.Headline)
	}
	var pk engine.PrintPackage
	s.expect(s.call("GET", y+"/print/package", nil), 200, &pk)
	if pk.Filed == nil || pk.Filed.Date != "2027-04-10" || pk.StepWords != "Filed Apr 10" {
		t.Errorf("package after filing %+v", pk.Filed)
	}
	s.expectError(s.call("POST", y+"/print/filed", map[string]any{"date": "2027-04-11", "method": "mail"}), 409, "conflict", "")
	s.expectError(s.call("POST", y+"/print/reopen", map[string]any{"reason": ""}), 400, "validation", "reason")
	s.expect(s.call("POST", y+"/print/reopen", map[string]any{"reason": "Maria got a corrected W-2"}), 200, &yr)
	if yr.Status != "reopened" {
		t.Errorf("reopened year %+v", yr)
	}
	pk = engine.PrintPackage{}
	s.expect(s.call("GET", y+"/print/package", nil), 200, &pk)
	if pk.Filed != nil || pk.Reopened == nil || pk.Reopened.Filed != "2027-04-10" || pk.Reopened.Reason != "Maria got a corrected W-2" {
		t.Errorf("package after reopening %+v %+v", pk.Filed, pk.Reopened)
	}
	a := s.call("POST", y+"/print/save", map[string]any{"file": "corrected", "copy": "final"})
	if a.status != 200 || !strings.Contains(a.header.Get("Content-Disposition"), "Ferrante household 2026 corrected figures 2027-04-20.pdf") {
		t.Errorf("corrected figures %d %v %s", a.status, a.header, a.body)
	}
	s.expectError(s.call("POST", y+"/print/reopen", map[string]any{"reason": "again"}), 409, "conflict", "")
}

// The file name travels in plain ASCII and in UTF-8 (RFC 6266, RFC 5987).
func TestPDFDisposition(t *testing.T) {
	got := pdfDisposition("attachment", "Pérez household 2026 Form 1040 - Plan (A); B=1 - PLAN.pdf")
	want := `attachment; filename="P_rez household 2026 Form 1040 - Plan (A); B=1 - PLAN.pdf"; filename*=UTF-8''P%C3%A9rez%20household%202026%20Form%201040%20-%20Plan%20%28A%29%3B%20B%3D1%20-%20PLAN.pdf`
	if got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
}

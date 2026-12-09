package api

// These tests send real HTTP requests to the real router (with the request
// guard in front, as in the server) backed by a store on a temporary folder.

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"
	"time"

	"seriextax/internal/httpx"
	"seriextax/internal/store"
)

type testServer struct {
	t   *testing.T
	url string
	mgr *store.Manager
}

// newServer starts the router on a new data folder, with the automatic
// backups off so the tests that count backups see only their own.
func newServer(t *testing.T) *testServer {
	return newServerWith(t, false)
}

func newServerWith(t *testing.T, autoBackups bool) *testServer {
	t.Helper()
	mgr, err := store.NewManager(filepath.Join(t.TempDir(), "data"))
	if err != nil {
		t.Fatal(err)
	}
	mgr.SetAutoBackups(autoBackups)
	rt := httpx.NewRouter(mgr)
	Register(rt, mgr)
	srv := httptest.NewServer(httpx.Guard(rt.Mux, nil))
	t.Cleanup(func() {
		srv.Close()
		mgr.Shutdown(time.Now().Add(30 * time.Second))
		mgr.CloseAll()
	})
	return &testServer{t: t, url: srv.URL, mgr: mgr}
}

type answer struct {
	status int
	header http.Header
	body   []byte
}

func (a answer) json(t *testing.T, v any) {
	t.Helper()
	if err := json.Unmarshal(a.body, v); err != nil {
		t.Fatalf("answer %d is not JSON: %s", a.status, a.body)
	}
}

// keys returns the field names of a JSON object answer, sorted.
func (a answer) keys(t *testing.T) []string {
	t.Helper()
	var m map[string]json.RawMessage
	a.json(t, &m)
	var out []string
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

func (s *testServer) send(method, path, contentType string, body io.Reader, header map[string]string) answer {
	s.t.Helper()
	req, err := http.NewRequest(method, s.url+path, body)
	if err != nil {
		s.t.Fatal(err)
	}
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	for k, v := range header {
		req.Header.Set(k, v)
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		s.t.Fatal(err)
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	return answer{res.StatusCode, res.Header, b}
}

// do sends v as JSON (no body when v is nil), the way the web client does.
func (s *testServer) do(method, path string, v any) answer {
	s.t.Helper()
	if v == nil {
		return s.send(method, path, "", nil, nil)
	}
	b, err := json.Marshal(v)
	if err != nil {
		s.t.Fatal(err)
	}
	return s.send(method, path, "application/json", bytes.NewReader(b), map[string]string{"Origin": s.url, "Sec-Fetch-Site": "same-origin"})
}

// want checks the status of an answer and decodes it into v (when not nil).
func (s *testServer) want(a answer, status int, v any) answer {
	s.t.Helper()
	if a.status != status {
		s.t.Fatalf("status %d, want %d: %s", a.status, status, a.body)
	}
	if v != nil {
		a.json(s.t, v)
	}
	return a
}

type apiError struct {
	Code  string `json:"code"`
	Error string `json:"error"`
	Field string `json:"field"`
}

// wantError checks an error answer: status, code and field, JSON with a message.
func (s *testServer) wantError(a answer, status int, code, field string) apiError {
	s.t.Helper()
	var e apiError
	s.want(a, status, &e)
	if e.Code != code || e.Field != field || e.Error == "" {
		s.t.Fatalf("error %+v, want code %q field %q", e, code, field)
	}
	if ct := a.header.Get("Content-Type"); ct != "application/json; charset=utf-8" {
		s.t.Fatalf("error content type %q", ct)
	}
	return e
}

func TestHouseholdFiles(t *testing.T) {
	s := newServer(t)
	var list []store.Summary
	s.want(s.do("GET", "/api/households", nil), 200, &list)
	if list == nil || len(list) != 0 {
		t.Fatalf("empty list must be [], got %v", list)
	}

	var h store.Summary
	a := s.want(s.do("POST", "/api/households", map[string]any{"name": "Ferrante household", "year": 2026}), 201, &h)
	if got := strings.Join(a.keys(t), ","); got != "createdAt,id,name,sizeBytes,updatedAt,years" {
		t.Fatalf("HouseholdSummary fields: %s", got)
	}
	if h.Name != "Ferrante household" || len(h.Years) != 1 || h.Years[0] != (store.YearKind{Year: 2026, Kind: "return"}) || h.SizeBytes <= 0 {
		t.Fatalf("created %+v", h)
	}
	if a.header.Get("Cache-Control") != "no-store" {
		t.Fatal("JSON answers must not be cached")
	}
	var plan store.Summary
	s.want(s.do("POST", "/api/households", map[string]any{"name": "Okafor household", "year": 2027}), 201, &plan)
	if plan.Years[0].Kind != "planning" {
		t.Fatalf("2027 must default to planning: %+v", plan)
	}
	var last store.Summary
	s.want(s.do("POST", "/api/households", map[string]any{"name": "Lee household", "year": 2025, "yearKind": "planning"}), 201, &last)

	s.wantError(s.do("POST", "/api/households", map[string]any{"year": 2026}), 400, "validation", "name")
	s.wantError(s.do("POST", "/api/households", map[string]any{"name": "X"}), 400, "validation", "year")
	s.wantError(s.do("POST", "/api/households", map[string]any{"name": "X", "year": 2024}), 400, "validation", "year")
	s.wantError(s.do("POST", "/api/households", map[string]any{"name": "X", "year": 2027, "yearKind": "return"}), 400, "validation", "yearKind")
	s.wantError(s.do("POST", "/api/households", map[string]any{"name": "X", "year": 2026, "yearKind": "maybe"}), 400, "validation", "yearKind")
	s.wantError(s.do("POST", "/api/households", map[string]any{"name": 5, "year": 2026}), 400, "validation", "name")
	s.wantError(s.send("POST", "/api/households", "application/json", strings.NewReader(`{"name":`), nil), 400, "validation", "")

	s.want(s.do("GET", "/api/households", nil), 200, &list)
	if len(list) != 3 {
		t.Fatalf("list %+v", list)
	}
	var got store.Summary
	s.want(s.do("GET", "/api/households/"+h.ID, nil), 200, &got)
	if got.ID != h.ID || got.Name != h.Name {
		t.Fatalf("get %+v", got)
	}
	s.wantError(s.do("GET", "/api/households/missing", nil), 404, "not_found", "")
	s.wantError(s.do("GET", "/api/households/Bad%20Id", nil), 404, "not_found", "")

	s.want(s.do("PATCH", "/api/households/"+h.ID, map[string]any{"name": "The Ferrantes"}), 200, &got)
	if got.Name != "The Ferrantes" || got.ID != h.ID {
		t.Fatalf("renamed %+v", got)
	}
	s.wantError(s.do("PATCH", "/api/households/"+h.ID, map[string]any{"name": ""}), 400, "validation", "name")
	s.wantError(s.do("PATCH", "/api/households/"+h.ID, map[string]any{}), 400, "validation", "name")
	s.wantError(s.do("PATCH", "/api/households/missing", map[string]any{"name": "x"}), 404, "not_found", "")
	// the renamed household comes first: it changed last
	s.want(s.do("GET", "/api/households", nil), 200, &list)
	if list[0].ID != h.ID {
		t.Fatalf("after the rename the list starts with %+v", list[0])
	}

	// some content, to follow it through copy, download, restore and backups
	var sec store.Section
	s.want(s.do("PUT", "/api/h/"+h.ID+"/sections/people", map[string]any{"rev": 0, "data": map[string]any{"taxpayer": map[string]string{"first": "Maria"}}}), 200, &sec)
	var doc store.Document
	s.want(s.do("POST", "/api/h/"+h.ID+"/y/2026/documents", map[string]any{"kind": "w2", "label": "Brightline", "owner": "taxpayer", "data": map[string]int{"box1": 85000}}), 201, &doc)

	var cp store.Summary
	s.want(s.do("POST", "/api/households/"+h.ID+"/copy", map[string]any{"name": "Ferrante what if"}), 201, &cp)
	if cp.ID == h.ID || cp.Name != "Ferrante what if" || len(cp.Years) != 1 {
		t.Fatalf("copy %+v", cp)
	}
	var cdoc store.Document
	s.want(s.do("GET", fmt.Sprintf("/api/h/%s/y/2026/documents/%d", cp.ID, doc.ID), nil), 200, &cdoc)
	if string(cdoc.Data) != `{"box1":85000}` {
		t.Fatalf("copied document %+v", cdoc)
	}
	s.wantError(s.do("POST", "/api/households/"+h.ID+"/copy", map[string]any{"name": " "}), 400, "validation", "name")
	s.wantError(s.do("POST", "/api/households/missing/copy", map[string]any{"name": "x"}), 404, "not_found", "")

	dl := s.do("GET", "/api/households/"+h.ID+"/download", nil)
	if dl.status != 200 || !bytes.HasPrefix(dl.body, []byte("SQLite format 3\x00")) {
		t.Fatalf("download %d %q", dl.status, dl.body[:min(len(dl.body), 40)])
	}
	wantName := fmt.Sprintf(`attachment; filename="The Ferrantes %s.sxt"`, time.Now().Format("2006-01-02"))
	if cd := dl.header.Get("Content-Disposition"); cd != wantName {
		t.Fatalf("Content-Disposition %q, want %q", cd, wantName)
	}
	if dl.header.Get("Content-Type") != "application/octet-stream" || dl.header.Get("Content-Length") != fmt.Sprint(len(dl.body)) || dl.header.Get("Cache-Control") != "no-store" {
		t.Fatalf("download headers %v", dl.header)
	}
	s.wantError(s.do("GET", "/api/households/missing/download", nil), 404, "not_found", "")

	// restore: the raw file as the body (browser upload)
	var r1 store.Summary
	s.want(s.send("POST", "/api/households/restore", "application/octet-stream", bytes.NewReader(dl.body),
		map[string]string{"Origin": s.url, "Sec-Fetch-Site": "same-origin"}), 201, &r1)
	if r1.ID == h.ID || r1.Name != "The Ferrantes" {
		t.Fatalf("restored %+v", r1)
	}
	var r1doc store.Document
	s.want(s.do("GET", fmt.Sprintf("/api/h/%s/y/2026/documents/%d", r1.ID, doc.ID), nil), 200, &r1doc)
	if string(r1doc.Data) != `{"box1":85000}` {
		t.Fatalf("restored document %+v", r1doc)
	}
	// with ?name=, and from a program that sets no content type
	var r2 store.Summary
	s.want(s.send("POST", "/api/households/restore?name="+strings.ReplaceAll("Ferrante (restored)", " ", "%20"), "", bytes.NewReader(dl.body), nil), 201, &r2)
	if r2.Name != "Ferrante (restored)" {
		t.Fatalf("restored with name %+v", r2)
	}
	// as a multipart form ("file" and "name" fields), like Books and Payroll uploads
	var form bytes.Buffer
	mw := multipart.NewWriter(&form)
	fw, _ := mw.CreateFormFile("file", "The Ferrantes 2026-11-01.sxt")
	fw.Write(dl.body)
	mw.WriteField("name", "From a form")
	mw.Close()
	var r3 store.Summary
	s.want(s.send("POST", "/api/households/restore", mw.FormDataContentType(), &form, map[string]string{"Origin": s.url}), 201, &r3)
	if r3.Name != "From a form" {
		t.Fatalf("restored from a form %+v", r3)
	}
	// a browser sends a file of unknown type without a Content-Type
	var r4 store.Summary
	s.want(s.send("POST", "/api/households/restore", "", bytes.NewReader(dl.body), map[string]string{"Origin": s.url, "Sec-Fetch-Site": "same-origin"}), 201, &r4)
	if r4.Name != "The Ferrantes" {
		t.Fatalf("restored from a browser without a type %+v", r4)
	}
	s.wantError(s.send("POST", "/api/households/restore", "application/octet-stream", strings.NewReader(strings.Repeat("not a household ", 20)), nil), 400, "validation", "file")
	s.wantError(s.send("POST", "/api/households/restore", "application/octet-stream", nil, nil), 400, "validation", "file")
	s.wantError(s.send("POST", "/api/households/restore", "application/json", strings.NewReader(`{"file":"x"}`), nil), 415, "validation", "")
	var empty bytes.Buffer
	mw = multipart.NewWriter(&empty)
	mw.WriteField("name", "no file")
	mw.Close()
	s.wantError(s.send("POST", "/api/households/restore", mw.FormDataContentType(), &empty, nil), 400, "validation", "file")

	// backups
	var b1 store.Backup
	a = s.want(s.do("POST", "/api/households/"+h.ID+"/backups", nil), 201, &b1)
	if got := strings.Join(a.keys(t), ","); got != "createdAt,id,reason,sizeBytes" {
		t.Fatalf("Backup fields: %s", got)
	}
	if b1.Reason != "manual" || b1.SizeBytes <= 0 {
		t.Fatalf("backup %+v", b1)
	}
	if _, err := os.Stat(filepath.Join(s.mgr.Dir(), "backups", h.ID, h.ID+"_"+b1.ID+".sxt")); err != nil {
		t.Fatalf("backup file: %v", err)
	}
	// change the household after the backup
	s.want(s.do("PUT", fmt.Sprintf("/api/h/%s/y/2026/documents/%d", h.ID, doc.ID), map[string]any{"rev": doc.Rev, "data": map[string]int{"box1": 99}}), 200, nil)
	var restored store.Summary
	s.want(s.do("POST", "/api/households/"+h.ID+"/backups/"+b1.ID+"/restore", nil), 200, &restored)
	if restored.ID != h.ID {
		t.Fatalf("restore of a backup %+v", restored)
	}
	var back store.Document
	s.want(s.do("GET", fmt.Sprintf("/api/h/%s/y/2026/documents/%d", h.ID, doc.ID), nil), 200, &back)
	if string(back.Data) != `{"box1":85000}` {
		t.Fatalf("document after restoring the backup: %s", back.Data)
	}
	var backups []store.Backup
	s.want(s.do("GET", "/api/households/"+h.ID+"/backups", nil), 200, &backups)
	if len(backups) != 2 || backups[0].Reason != "before restore" || backups[1].ID != b1.ID {
		t.Fatalf("backups %+v", backups)
	}
	// the backup as a new household, the default in the design
	var asNew store.Summary
	s.want(s.do("POST", "/api/households/"+h.ID+"/backups/"+b1.ID+"/restore", map[string]any{"mode": "new", "name": "Ferrante from the backup"}), 201, &asNew)
	if asNew.ID == h.ID || asNew.Name != "Ferrante from the backup" {
		t.Fatalf("restore as new %+v", asNew)
	}
	s.want(s.do("POST", "/api/households/"+h.ID+"/backups/"+b1.ID+"/restore", map[string]any{"mode": "replace"}), 200, nil)
	s.wantError(s.do("POST", "/api/households/"+h.ID+"/backups/"+b1.ID+"/restore", map[string]any{"mode": "merge"}), 400, "validation", "mode")
	s.wantError(s.do("POST", "/api/households/"+h.ID+"/backups/"+b1.ID+"/restore", map[string]any{"mode": "new", "name": strings.Repeat("n", 101)}), 400, "validation", "name")
	s.want(s.do("GET", "/api/households/"+h.ID+"/backups", nil), 200, &backups)
	if len(backups) != 3 {
		t.Fatalf("backups after the second replace: %+v", backups)
	}
	s.wantError(s.do("POST", "/api/households/"+h.ID+"/backups/20990101-000000-manual/restore", nil), 404, "not_found", "")
	s.wantError(s.do("POST", "/api/households/"+h.ID+"/backups/nonsense/restore", nil), 404, "not_found", "")
	s.wantError(s.do("POST", "/api/households/missing/backups", nil), 404, "not_found", "")
	s.wantError(s.do("GET", "/api/households/missing/backups", nil), 404, "not_found", "")
	var none []store.Backup
	s.want(s.do("GET", "/api/households/"+cp.ID+"/backups", nil), 200, &none)
	if none == nil || len(none) != 0 {
		t.Fatalf("no backups must be [], got %v", none)
	}

	// delete removes the file with its journal files
	path := s.mgr.Path(h.ID)
	if _, err := os.Stat(path + "-wal"); err != nil {
		t.Fatalf("expected a -wal file before the delete: %v", err)
	}
	a = s.do("DELETE", "/api/households/"+h.ID, nil)
	if a.status != 204 || len(a.body) != 0 {
		t.Fatalf("delete %d %s", a.status, a.body)
	}
	for _, p := range []string{path, path + "-wal", path + "-shm"} {
		if _, err := os.Stat(p); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("%s still there", filepath.Base(p))
		}
	}
	s.wantError(s.do("GET", "/api/households/"+h.ID, nil), 404, "not_found", "")
	s.wantError(s.do("DELETE", "/api/households/"+h.ID, nil), 404, "not_found", "")
	s.wantError(s.do("GET", "/api/h/"+h.ID+"/years", nil), 404, "not_found", "")
	// its backups stay and can still be restored as a new household
	s.want(s.do("GET", "/api/households/"+h.ID+"/backups", nil), 200, &backups)
	if len(backups) != 3 {
		t.Fatalf("backups of the deleted household: %+v", backups)
	}
	s.wantError(s.do("POST", "/api/households/"+h.ID+"/backups/"+b1.ID+"/restore", nil), 404, "not_found", "")
	s.wantError(s.do("POST", "/api/households/"+h.ID+"/backups", nil), 404, "not_found", "")
	var revived store.Summary
	s.want(s.do("POST", "/api/households/"+h.ID+"/backups/"+b1.ID+"/restore", map[string]any{"mode": "new"}), 201, &revived)
	if !strings.HasPrefix(revived.Name, "The Ferrantes ") || revived.ID == h.ID {
		t.Fatalf("revived %+v", revived)
	}
}

func TestHouseholdContent(t *testing.T) {
	s := newServer(t)
	var h store.Summary
	s.want(s.do("POST", "/api/households", map[string]any{"name": "Patel household", "year": 2026}), 201, &h)
	hp := "/api/h/" + h.ID

	// household-level sections
	var sec store.Section
	a := s.want(s.do("GET", hp+"/sections/people", nil), 200, &sec)
	if string(a.body) != `{"name":"people","year":0,"rev":0,"data":null,"updatedAt":""}`+"\n" {
		t.Fatalf("never saved section: %s", a.body)
	}
	s.want(s.do("PUT", hp+"/sections/people", map[string]any{"rev": 0, "data": map[string]any{"taxpayer": map[string]string{"first": "Ravi"}}}), 200, &sec)
	if sec.Rev <= 0 || sec.Year != 0 || string(sec.Data) != `{"taxpayer":{"first":"Ravi"}}` {
		t.Fatalf("saved %+v", sec)
	}
	s.wantError(s.do("PUT", hp+"/sections/people", map[string]any{"rev": 0, "data": map[string]any{}}), 409, "conflict", "rev")
	s.wantError(s.do("PUT", hp+"/sections/people", map[string]any{"data": map[string]any{}}), 400, "validation", "rev")
	s.wantError(s.do("PUT", hp+"/sections/people", map[string]any{"rev": sec.Rev, "data": []int{1}}), 400, "invalid", "data")
	s.wantError(s.do("PUT", hp+"/sections/people", map[string]any{"rev": sec.Rev}), 400, "invalid", "data")
	s.wantError(s.do("PUT", hp+"/sections/people", map[string]any{"rev": "1", "data": map[string]any{}}), 400, "validation", "rev")
	s.wantError(s.do("PUT", hp+"/sections/bad%20name", map[string]any{"rev": 0, "data": map[string]any{}}), 400, "validation", "name")
	s.wantError(s.send("PUT", hp+"/sections/people", "text/plain", strings.NewReader(`{"rev":1}`), nil), 415, "validation", "")

	// tax years
	var years []store.Year
	a = s.want(s.do("GET", hp+"/years", nil), 200, &years)
	if len(years) != 1 || years[0].Year != 2026 || years[0].Kind != "return" {
		t.Fatalf("years %+v", years)
	}
	var y store.Year
	a = s.want(s.do("POST", hp+"/years", map[string]any{"year": 2027, "kind": "planning"}), 201, &y)
	if got := strings.Join(a.keys(t), ","); got != "createdAt,kind,status,updatedAt,year" {
		t.Fatalf("Year fields: %s", got)
	}
	s.wantError(s.do("POST", hp+"/years", map[string]any{"year": 2027, "kind": "planning"}), 409, "conflict", "")
	s.wantError(s.do("POST", hp+"/years", map[string]any{"year": 2031, "kind": "planning"}), 400, "validation", "year")
	s.wantError(s.do("POST", hp+"/years", map[string]any{"year": 2025, "kind": "draft"}), 400, "validation", "kind")
	s.want(s.do("PATCH", hp+"/years/2026", map[string]any{"status": "printed draft"}), 200, &y)
	if y.Status != "printed draft" || y.Kind != "return" {
		t.Fatalf("patched %+v", y)
	}
	s.want(s.do("PATCH", hp+"/years/2026", map[string]any{"kind": "planning"}), 200, &y)
	if y.Kind != "planning" || y.Status != "printed draft" {
		t.Fatalf("patched kind %+v", y)
	}
	s.wantError(s.do("PATCH", hp+"/years/2027", map[string]any{"kind": "return"}), 400, "validation", "kind")
	s.wantError(s.do("PATCH", hp+"/years/2027", map[string]any{"kind": ""}), 400, "validation", "kind")
	s.wantError(s.do("PATCH", hp+"/years/2025", map[string]any{"status": "x"}), 404, "not_found", "")
	s.wantError(s.do("PATCH", hp+"/years/abcd", map[string]any{"status": "x"}), 400, "validation", "")

	// a year's sections
	var ps store.Section
	s.want(s.do("PUT", hp+"/y/2026/sections/profile", map[string]any{"rev": 0, "data": map[string]string{"filingStatus": "single"}}), 200, &ps)
	if ps.Year != 2026 || ps.Rev <= sec.Rev {
		t.Fatalf("year section %+v", ps)
	}
	s.want(s.do("GET", hp+"/y/2026/sections/profile", nil), 200, &ps)
	if string(ps.Data) != `{"filingStatus":"single"}` {
		t.Fatalf("read back %+v", ps)
	}
	// routes of a year the household does not have answer 404
	for _, p := range []string{"/y/2025", "/y/2025/sections/profile", "/y/2025/documents", "/y/2025/scenarios", "/y/2025/documents/1"} {
		e := s.wantError(s.do("GET", hp+p, nil), 404, "not_found", "")
		if !strings.Contains(e.Error, "no 2025 tax year") {
			t.Fatalf("%s: %q", p, e.Error)
		}
	}
	s.wantError(s.do("PUT", hp+"/y/2025/sections/profile", map[string]any{"rev": 0, "data": map[string]any{}}), 404, "not_found", "")
	s.wantError(s.do("GET", hp+"/y/20x6/documents", nil), 400, "validation", "")

	// documents
	var d1, d2 store.Document
	a = s.want(s.do("POST", hp+"/y/2026/documents", map[string]any{"kind": "w2", "label": "Acme", "owner": "taxpayer", "data": map[string]any{"box1": 50000}}), 201, &d1)
	if got := strings.Join(a.keys(t), ","); got != "createdAt,data,id,kind,label,owner,rev,sort,updatedAt,year" {
		t.Fatalf("Document fields: %s", got)
	}
	s.want(s.do("POST", hp+"/y/2026/documents", map[string]any{"kind": "1099-int", "label": "Bank", "owner": "joint"}), 201, &d2)
	if d2.Sort != d1.Sort+1 || string(d2.Data) != `{}` {
		t.Fatalf("second document %+v", d2)
	}
	s.wantError(s.do("POST", hp+"/y/2026/documents", map[string]any{"label": "no kind"}), 400, "validation", "kind")
	var docs []store.Document
	s.want(s.do("GET", hp+"/y/2026/documents", nil), 200, &docs)
	if len(docs) != 2 || docs[0].ID != d1.ID {
		t.Fatalf("documents %+v", docs)
	}
	var upd store.Document
	s.want(s.do("PUT", fmt.Sprintf("%s/y/2026/documents/%d", hp, d2.ID), map[string]any{"rev": d2.Rev, "label": "Harbor Bank", "owner": "joint", "sort": 0, "data": map[string]any{"box1": 12.5}}), 200, &upd)
	if upd.Label != "Harbor Bank" || upd.Sort != 0 || upd.Rev <= d2.Rev || string(upd.Data) != `{"box1":12.5}` {
		t.Fatalf("updated %+v", upd)
	}
	s.wantError(s.do("PUT", fmt.Sprintf("%s/y/2026/documents/%d", hp, d2.ID), map[string]any{"rev": d2.Rev, "label": "x", "owner": "", "data": map[string]any{}}), 409, "conflict", "rev")
	s.want(s.do("GET", hp+"/y/2026/documents", nil), 200, &docs)
	if docs[0].ID != d2.ID {
		t.Fatalf("sort order after moving: %+v", docs)
	}
	s.want(s.do("GET", fmt.Sprintf("%s/y/2026/documents/%d", hp, d1.ID), nil), 200, &upd)
	if e := s.wantError(s.do("GET", hp+"/y/2026/documents/abc", nil), 400, "validation", ""); e.Error != `"abc" is not a valid document number.` {
		t.Fatalf("message %q", e.Error)
	}
	if e := s.wantError(s.do("PUT", fmt.Sprintf("%s/y/2026/documents/%d", hp, d1.ID), map[string]any{"rev": "x", "data": map[string]any{}}), 400, "validation", "rev"); e.Error != "The value of rev must be a whole number." {
		t.Fatalf("message %q", e.Error)
	}
	s.wantError(s.do("PUT", fmt.Sprintf("%s/y/2026/documents/%d", hp, d1.ID), map[string]any{"rev": d1.Rev, "sort": int64(1) << 60, "data": map[string]any{}}), 400, "validation", "sort")
	s.wantError(s.do("GET", fmt.Sprintf("%s/y/2027/documents/%d", hp, d1.ID), nil), 404, "not_found", "")
	a = s.do("DELETE", fmt.Sprintf("%s/y/2026/documents/%d", hp, d1.ID), nil)
	if a.status != 204 {
		t.Fatalf("delete document %d %s", a.status, a.body)
	}
	s.wantError(s.do("GET", fmt.Sprintf("%s/y/2026/documents/%d", hp, d1.ID), nil), 404, "not_found", "")
	s.wantError(s.do("DELETE", fmt.Sprintf("%s/y/2026/documents/%d", hp, d1.ID), nil), 404, "not_found", "")

	// scenarios
	var sc store.Scenario
	a = s.want(s.do("POST", hp+"/y/2026/scenarios", map[string]any{"name": "Max savings", "data": map[string]any{"strategies": []any{}, "notes": ""}}), 201, &sc)
	if got := strings.Join(a.keys(t), ","); got != "createdAt,data,id,name,rev,sort,updatedAt,year" {
		t.Fatalf("Scenario fields: %s", got)
	}
	s.wantError(s.do("POST", hp+"/y/2026/scenarios", map[string]any{"data": map[string]any{}}), 400, "validation", "name")
	var scs []store.Scenario
	s.want(s.do("GET", hp+"/y/2026/scenarios", nil), 200, &scs)
	if len(scs) != 1 {
		t.Fatalf("scenarios %+v", scs)
	}
	var sc2 store.Scenario
	s.want(s.do("PUT", fmt.Sprintf("%s/y/2026/scenarios/%d", hp, sc.ID), map[string]any{"rev": sc.Rev, "name": "Bunching", "data": map[string]any{"strategies": []any{map[string]any{"id": "a", "type": "bunching", "enabled": true, "params": map[string]any{}}}}}), 200, &sc2)
	if sc2.Name != "Bunching" || sc2.Rev <= sc.Rev {
		t.Fatalf("updated scenario %+v", sc2)
	}
	s.wantError(s.do("PUT", fmt.Sprintf("%s/y/2026/scenarios/%d", hp, sc.ID), map[string]any{"rev": sc.Rev, "name": "x", "data": map[string]any{}}), 409, "conflict", "rev")
	s.want(s.do("GET", fmt.Sprintf("%s/y/2026/scenarios/%d", hp, sc.ID), nil), 200, &sc2)
	if e := s.wantError(s.do("GET", hp+"/y/2026/scenarios/0", nil), 400, "validation", ""); e.Error != `"0" is not a valid plan number.` {
		t.Fatalf("message %q", e.Error)
	}

	// the whole year at once
	var bundle struct {
		Year      store.Year                 `json:"year"`
		Sections  map[string]json.RawMessage `json:"sections"`
		Documents []store.Document           `json:"documents"`
		Scenarios []store.Scenario           `json:"scenarios"`
	}
	a = s.want(s.do("GET", hp+"/y/2026", nil), 200, &bundle)
	if got := strings.Join(a.keys(t), ","); got != "documents,scenarios,sections,year" {
		t.Fatalf("YearBundle fields: %s", got)
	}
	if bundle.Year.Year != 2026 || len(bundle.Sections) != 1 || bundle.Sections["profile"] == nil || len(bundle.Documents) != 1 || len(bundle.Scenarios) != 1 {
		t.Fatalf("bundle %+v", bundle)
	}
	var empty map[string]json.RawMessage
	s.want(s.do("GET", hp+"/y/2027", nil), 200, &empty)
	if string(empty["sections"]) != "{}" || string(empty["documents"]) != "[]" || string(empty["scenarios"]) != "[]" {
		t.Fatalf("empty year %s", a.body)
	}

	a = s.do("DELETE", fmt.Sprintf("%s/y/2026/scenarios/%d", hp, sc.ID), nil)
	if a.status != 204 {
		t.Fatalf("delete scenario %d", a.status)
	}
	s.wantError(s.do("GET", fmt.Sprintf("%s/y/2026/scenarios/%d", hp, sc.ID), nil), 404, "not_found", "")

	// removing a year
	if a = s.do("DELETE", hp+"/years/2027", nil); a.status != 204 {
		t.Fatalf("delete year %d %s", a.status, a.body)
	}
	s.wantError(s.do("GET", hp+"/y/2027", nil), 404, "not_found", "")
	s.wantError(s.do("DELETE", hp+"/years/2026", nil), 409, "conflict", "")
	s.wantError(s.do("DELETE", hp+"/years/2027", nil), 404, "not_found", "")
	var hs store.Summary
	s.want(s.do("GET", "/api/households/"+h.ID, nil), 200, &hs)
	if len(hs.Years) != 1 || hs.Years[0].Year != 2026 {
		t.Fatalf("summary after removing 2027: %+v", hs)
	}
}

// A year can hold only last year's key numbers ("prior", final design
// section 10 "Last year in 8 numbers").
func TestPriorYears(t *testing.T) {
	s := newServer(t)
	var h store.Summary
	s.want(s.do("POST", "/api/households", map[string]any{"name": "Ferrante household", "year": 2025, "yearKind": "prior"}), 201, &h)
	if len(h.Years) != 1 || h.Years[0] != (store.YearKind{Year: 2025, Kind: "prior"}) {
		t.Fatalf("created %+v", h)
	}
	hp := "/api/h/" + h.ID
	var y store.Year
	s.want(s.do("POST", hp+"/years", map[string]any{"year": 2026, "kind": "return"}), 201, &y)
	s.want(s.do("PUT", hp+"/y/2025/sections/prior", map[string]any{"rev": 0, "data": map[string]any{"agi": 21418000, "totalTax": 2905100}}), 200, nil)
	// "Add the full 2025 return": the prior year becomes a return, and back
	s.want(s.do("PATCH", hp+"/years/2025", map[string]any{"kind": "return"}), 200, &y)
	if y.Kind != "return" {
		t.Fatalf("patched %+v", y)
	}
	s.want(s.do("PATCH", hp+"/years/2025", map[string]any{"kind": "prior"}), 200, &y)
	if y.Kind != "prior" {
		t.Fatalf("patched back %+v", y)
	}
	// a year that can only be planned cannot be last year's numbers
	s.wantError(s.do("POST", hp+"/years", map[string]any{"year": 2027, "kind": "prior"}), 400, "validation", "kind")
	s.wantError(s.do("POST", "/api/households", map[string]any{"name": "X", "year": 2027, "yearKind": "prior"}), 400, "validation", "yearKind")
	e := s.wantError(s.do("POST", hp+"/years", map[string]any{"year": 2027, "kind": "last"}), 400, "validation", "kind")
	if !strings.Contains(e.Error, `"prior"`) {
		t.Fatalf("message %q", e.Error)
	}
	var years []store.Year
	s.want(s.do("GET", hp+"/years", nil), 200, &years)
	if len(years) != 2 || years[0].Kind != "prior" || years[1].Kind != "return" {
		t.Fatalf("years %+v", years)
	}
	var list []store.Summary
	s.want(s.do("GET", "/api/households", nil), 200, &list)
	if len(list) != 1 || list[0].Years[0].Kind != "prior" {
		t.Fatalf("list %+v", list)
	}
}

// waitFor polls until ok or 10 seconds pass (automatic backups are made in
// the background).
func (s *testServer) waitFor(what string, ok func() bool) {
	s.t.Helper()
	for start := time.Now(); time.Since(start) < 10*time.Second; time.Sleep(10 * time.Millisecond) {
		if ok() {
			return
		}
	}
	s.t.Fatalf("waited 10 seconds for %s", what)
}

func (s *testServer) backupsOf(id string) []store.Backup {
	s.t.Helper()
	var list []store.Backup
	s.want(s.do("GET", "/api/households/"+id+"/backups", nil), 200, &list)
	return list
}

// The backup routes of the final design: automatic backups, every
// household's backups, and restoring one as a new household.
func TestBackupRoutes(t *testing.T) {
	s := newServerWith(t, true)
	var all []store.HouseholdBackup
	a := s.want(s.do("GET", "/api/backups", nil), 200, &all)
	if strings.TrimSpace(string(a.body)) != "[]" {
		t.Fatalf("no backups yet: %s", a.body)
	}
	var h store.Summary
	s.want(s.do("POST", "/api/households", map[string]any{"name": "Ferrante household", "year": 2026}), 201, &h)
	hp := "/api/h/" + h.ID
	if got := s.backupsOf(h.ID); len(got) != 0 {
		t.Fatalf("a new household has backups: %+v", got)
	}
	// the first change of the day: a daily backup
	var doc store.Document
	s.want(s.do("POST", hp+"/y/2026/documents", map[string]any{"kind": "w2", "label": "Brightline", "data": map[string]int{"box1": 14630000}}), 201, &doc)
	s.waitFor("the daily backup", func() bool { return len(s.backupsOf(h.ID)) == 1 })
	if b := s.backupsOf(h.ID)[0]; b.Reason != "daily" {
		t.Fatalf("first backup %+v", b)
	}
	// a change, then the household is closed: an "on close" backup
	s.want(s.do("POST", hp+"/y/2026/documents", map[string]any{"kind": "1099-int", "label": "Harbor Bank"}), 201, nil)
	a = s.want(s.do("POST", "/api/households/"+h.ID+"/backups/close", nil), 202, nil)
	if strings.TrimSpace(string(a.body)) != `{"ok":true}` {
		t.Fatalf("close answer %s", a.body)
	}
	s.waitFor("the on close backup", func() bool { return len(s.backupsOf(h.ID)) == 2 })
	if b := s.backupsOf(h.ID)[0]; b.Reason != "on close" {
		t.Fatalf("newest backup %+v", b)
	}
	s.wantError(s.do("POST", "/api/households/missing/backups/close", nil), 404, "not_found", "")
	var manual store.Backup
	s.want(s.do("POST", "/api/households/"+h.ID+"/backups", nil), 201, &manual)

	// every household's backups, newest first
	var other store.Summary
	s.want(s.do("POST", "/api/households", map[string]any{"name": "Okafor household", "year": 2025}), 201, &other)
	s.want(s.do("PUT", "/api/h/"+other.ID+"/sections/people", map[string]any{"rev": 0, "data": map[string]any{}}), 200, nil)
	s.waitFor("the second household's daily backup", func() bool { return len(s.backupsOf(other.ID)) == 1 })
	a = s.want(s.do("GET", "/api/backups", nil), 200, &all)
	var keys map[string]json.RawMessage
	var raw []json.RawMessage
	json.Unmarshal(a.body, &raw)
	json.Unmarshal(raw[0], &keys)
	var names []string
	for k := range keys {
		names = append(names, k)
	}
	sort.Strings(names)
	if got := strings.Join(names, ","); got != "createdAt,householdExists,householdId,householdName,id,reason,sizeBytes" {
		t.Fatalf("HouseholdBackup fields: %s", got)
	}
	seen := map[string]string{}
	for i, b := range all {
		seen[b.HouseholdID+" "+b.Reason] = b.HouseholdName
		if !b.HouseholdExists || b.SizeBytes <= 0 {
			t.Fatalf("backup %+v", b)
		}
		if i > 0 && b.CreatedAt > all[i-1].CreatedAt {
			t.Fatalf("not newest first: %+v", all)
		}
	}
	if len(all) != 4 || seen[h.ID+" daily"] != "Ferrante household" || seen[h.ID+" on close"] != "Ferrante household" ||
		seen[h.ID+" manual"] != "Ferrante household" || seen[other.ID+" daily"] != "Okafor household" {
		t.Fatalf("all backups %+v", all)
	}

	// the household is deleted: its backups stay in the list, under its name
	if a := s.do("DELETE", "/api/households/"+h.ID, nil); a.status != 204 {
		t.Fatalf("delete %d %s", a.status, a.body)
	}
	s.want(s.do("GET", "/api/backups", nil), 200, &all)
	gone := 0
	for _, b := range all {
		if b.HouseholdID == h.ID {
			gone++
			if b.HouseholdExists || b.HouseholdName != "Ferrante household" {
				t.Fatalf("backup of the deleted household %+v", b)
			}
		} else if !b.HouseholdExists {
			t.Fatalf("an existing household marked deleted: %+v", b)
		}
	}
	if gone != 3 {
		t.Fatalf("%d backups of the deleted household listed, want 3", gone)
	}

	// restore as a new household: without a body, with {}, with a name
	ras := "/api/backups/" + h.ID + "/" + manual.ID + "/restore-as-new"
	var n1, n2, n3 store.Summary
	s.want(s.send("POST", ras, "", nil, map[string]string{"Origin": s.url, "Sec-Fetch-Site": "same-origin"}), 201, &n1)
	backupDay := strings.Fields(n1.Name)
	if n1.ID == h.ID || len(backupDay) != 3 || backupDay[0]+" "+backupDay[1] != "Ferrante household" {
		t.Fatalf("restored without a name: %+v", n1)
	}
	s.want(s.do("POST", ras, map[string]any{}), 201, &n2)
	s.want(s.do("POST", ras, map[string]any{"name": "Ferrantes again"}), 201, &n3)
	if n3.Name != "Ferrantes again" || n1.ID == n2.ID || n2.ID == n3.ID {
		t.Fatalf("restored %+v %+v %+v", n1, n2, n3)
	}
	var docs []store.Document
	s.want(s.do("GET", "/api/h/"+n3.ID+"/y/2026/documents", nil), 200, &docs)
	if len(docs) != 2 || docs[0].Label != "Brightline" {
		t.Fatalf("documents of the restored household %+v", docs)
	}
	s.wantError(s.do("POST", ras, map[string]any{"name": strings.Repeat("n", 101)}), 400, "validation", "name")
	s.wantError(s.do("POST", ras, map[string]any{"name": 7}), 400, "validation", "name")
	s.wantError(s.send("POST", ras, "text/plain", strings.NewReader(`{"name":"x"}`), map[string]string{"Origin": s.url}), 415, "validation", "")
	s.wantError(s.do("POST", "/api/backups/"+h.ID+"/20990101-000000-manual/restore-as-new", nil), 404, "not_found", "")
	s.wantError(s.do("POST", "/api/backups/"+h.ID+"/nonsense/restore-as-new", nil), 404, "not_found", "")
	s.wantError(s.do("POST", "/api/backups/neverexisted/"+manual.ID+"/restore-as-new", nil), 404, "not_found", "")
	s.wantError(s.do("POST", "/api/backups/..%2F..%2Fetc/"+manual.ID+"/restore-as-new", nil), 404, "not_found", "")
	// a cross-site page cannot list or restore backups
	evil := map[string]string{"Origin": "http://evil.example", "Sec-Fetch-Site": "cross-site"}
	s.wantError(s.send("GET", "/api/backups", "", nil, evil), 403, "forbidden", "")
	s.wantError(s.send("POST", ras, "", nil, evil), 403, "forbidden", "")
}

type fieldErr struct{ field, msg string }

func (e fieldErr) Error() string           { return e.msg }
func (e fieldErr) ValidationField() string { return e.field }

// modelLike is a small stand-in validator whose errors name the field, the
// way internal/model's do (model_test.go runs the real one), plus an error
// without a field.
type modelLike struct{}

func (modelLike) Section(year int, name string, data json.RawMessage) error {
	if name != "profile" && name != "people" {
		return fmt.Errorf("SerieX Tax has no section named %q.", name)
	}
	if bytes.Contains(data, []byte(`"maybe"`)) {
		return fieldErr{"profile.filingStatus", "Choose a filing status."}
	}
	return nil
}

func (modelLike) Document(year int, kind string, data json.RawMessage) error {
	if kind != "w2" {
		return fieldErr{"kind", "SerieX Tax has no document of this kind."}
	}
	if bytes.Contains(data, []byte(`"box1":"`)) {
		return fieldErr{"w2.box1", "Box 1 must be an amount."}
	}
	return nil
}

func (modelLike) Scenario(year int, data json.RawMessage) error { return nil }

func TestValidatorAnswers(t *testing.T) {
	s := newServer(t)
	s.mgr.SetValidator(modelLike{})
	var h store.Summary
	s.want(s.do("POST", "/api/households", map[string]any{"name": "Kim household", "year": 2025}), 201, &h)
	hp := "/api/h/" + h.ID
	e := s.wantError(s.do("PUT", hp+"/y/2025/sections/profile", map[string]any{"rev": 0, "data": map[string]string{"filingStatus": "maybe"}}), 400, "invalid", "profile.filingStatus")
	if e.Error != "Choose a filing status." {
		t.Fatalf("message %q", e.Error)
	}
	s.wantError(s.do("PUT", hp+"/y/2025/sections/whatever", map[string]any{"rev": 0, "data": map[string]string{}}), 400, "invalid", "")
	s.wantError(s.do("POST", hp+"/y/2025/documents", map[string]any{"kind": "w2", "data": map[string]string{"box1": "lots"}}), 400, "invalid", "w2.box1")
	s.wantError(s.do("POST", hp+"/y/2025/documents", map[string]any{"kind": "pay-stub", "data": map[string]string{}}), 400, "invalid", "kind")
	s.want(s.do("POST", hp+"/y/2025/documents", map[string]any{"kind": "w2", "data": map[string]int{"box1": 1}}), 201, nil)
	var sec store.Section
	s.want(s.do("GET", hp+"/y/2025/sections/profile", nil), 200, &sec)
	if sec.Rev != 0 {
		t.Fatal("a refused section was saved")
	}
}

func TestGuard(t *testing.T) {
	s := newServer(t)
	evil := map[string]string{"Origin": "http://evil.example", "Sec-Fetch-Site": "cross-site"}
	s.wantError(s.send("GET", "/api/households", "", nil, evil), 403, "forbidden", "")
	s.wantError(s.send("POST", "/api/households", "application/json", strings.NewReader(`{"name":"x","year":2026}`), evil), 403, "forbidden", "")
	s.wantError(s.send("POST", "/api/households/restore", "multipart/form-data; boundary=x", strings.NewReader("--x--"), evil), 403, "forbidden", "")
	s.wantError(s.send("GET", "/api/households", "", nil, map[string]string{"Sec-Fetch-Site": "same-site"}), 403, "forbidden", "")
	s.wantError(s.send("POST", "/api/households", "text/plain", strings.NewReader(`{"name":"x","year":2026}`), map[string]string{"Origin": s.url}), 415, "validation", "")
	s.wantError(s.send("POST", "/api/households", "application/x-www-form-urlencoded", strings.NewReader(`name=x`), nil), 415, "validation", "")
	// file uploads only where a route takes a file
	s.wantError(s.send("POST", "/api/households", "application/octet-stream", strings.NewReader(`{"name":"x","year":2026}`), nil), 415, "validation", "")
	s.wantError(s.send("POST", "/api/households", "multipart/form-data; boundary=x", strings.NewReader("--x--"), map[string]string{"Origin": s.url}), 415, "validation", "")
	s.wantError(s.send("PUT", "/api/h/x/sections/people", "", strings.NewReader(`{"rev":0}`), map[string]string{"Origin": s.url}), 415, "validation", "")

	// DNS rebinding: a page of another name pointed at this computer
	req, _ := http.NewRequest("GET", s.url+"/api/households", nil)
	req.Host = "evil.example"
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != 403 {
		t.Fatalf("foreign host name: %d", res.StatusCode)
	}
	if res.Header.Get("X-Frame-Options") != "DENY" {
		t.Fatal("frames must be refused")
	}

	// a JSON body over the limit
	big := `{"name":"` + strings.Repeat("x", httpx.MaxJSONBody) + `","year":2026}`
	s.wantError(s.send("POST", "/api/households", "application/json", strings.NewReader(big), nil), 413, "validation", "")

	// ordinary requests of the web client and of programs pass
	s.want(s.do("POST", "/api/households", map[string]any{"name": "Fine", "year": 2026}), 201, nil)
	s.want(s.send("GET", "/api/households", "", nil, map[string]string{"Sec-Fetch-Site": "same-origin"}), 200, nil)
	s.want(s.send("POST", "/api/households", "", strings.NewReader(`{"name":"From a script","year":2026}`), nil), 415, nil)
}

func TestIDsFromRequestsAreChecked(t *testing.T) {
	s := newServer(t)
	var h store.Summary
	s.want(s.do("POST", "/api/households", map[string]any{"name": "Safe household", "year": 2026}), 201, &h)
	if !regexp.MustCompile(`^[a-z][a-z0-9]{9}$`).MatchString(h.ID) {
		t.Fatalf("id %q", h.ID)
	}
	outside := filepath.Join(filepath.Dir(s.mgr.Dir()), "outside.sxt")
	os.WriteFile(outside, []byte("x"), 0o600)
	for _, id := range []string{"..%2Foutside", "%2E%2E", "UPPER", "a.b", "-x"} {
		a := s.do("GET", "/api/households/"+id, nil)
		if a.status != 404 {
			t.Fatalf("id %q: %d %s", id, a.status, a.body)
		}
		a = s.do("DELETE", "/api/households/"+id, nil)
		if a.status != 404 {
			t.Fatalf("delete %q: %d %s", id, a.status, a.body)
		}
	}
	if _, err := os.Stat(outside); err != nil {
		t.Fatal("a file outside the data folder was touched")
	}
}

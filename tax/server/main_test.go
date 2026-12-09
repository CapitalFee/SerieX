package main

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"seriextax/internal/httpx"
	"seriextax/internal/store"
)

// TestRouterWiring sends real requests to what main serves (newRouter behind
// the request guard), including the model, calculator and preparer routes.
func TestRouterWiring(t *testing.T) {
	mgr, err := store.NewManager(filepath.Join(t.TempDir(), "data"))
	if err != nil {
		t.Fatal(err)
	}
	mgr.SetAutoBackups(false)
	srv := httptest.NewServer(httpx.Guard(newRouter(mgr, "", "", true).Mux, nil))
	t.Cleanup(func() {
		srv.Close()
		mgr.Shutdown(time.Now().Add(30 * time.Second))
		mgr.CloseAll()
	})
	call := func(method, path, body string, v any) (int, string) {
		t.Helper()
		var rd io.Reader
		if body != "" {
			rd = strings.NewReader(body)
		}
		req, err := http.NewRequest(method, srv.URL+path, rd)
		if err != nil {
			t.Fatal(err)
		}
		if body != "" {
			req.Header.Set("Content-Type", "application/json")
		}
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		b, _ := io.ReadAll(res.Body)
		if v != nil && res.StatusCode < 300 {
			if err := json.Unmarshal(b, v); err != nil {
				t.Fatalf("%s %s: %v: %s", method, path, err, b)
			}
		}
		return res.StatusCode, string(b)
	}
	want := func(method, path, body string, status int, v any) string {
		t.Helper()
		got, b := call(method, path, body, v)
		if got != status {
			t.Fatalf("%s %s: %d, want %d: %s", method, path, got, status, b)
		}
		return b
	}

	var h struct{ ID string }
	want("POST", "/api/households", `{"name":"Okafor household","year":2026}`, 201, &h)
	hp := "/api/h/" + h.ID
	// the model's checks: unknown fields, owners, kinds
	b := want("PUT", hp+"/sections/people", `{"rev":0,"data":{"taxpayer":{"firstName":"Ada","lastName":"Okafor","ssn":"400-12-3456"}}}`, 400, nil)
	if !strings.Contains(b, `"code":"invalid"`) || !strings.Contains(b, `"field":"people.taxpayer.ssn"`) {
		t.Fatalf("a Social Security number in people: %s", b)
	}
	want("PUT", hp+"/sections/people", `{"rev":0,"data":{"taxpayer":{"firstName":"Ada","lastName":"Okafor","birthDate":"1980-04-02","idKind":"ssn"}}}`, 200, nil)
	want("PUT", hp+"/y/2026/sections/profile", `{"rev":0,"data":{"filingStatus":"single"}}`, 200, nil)
	w2 := `{"status":"paper","issuerName":"Harbor Clinic","box1":12840000,"box2":1980000,"box3":12840000,"box4":796080,"box5":12840000,"box6":186180}`
	if b := want("POST", hp+"/y/2026/documents", `{"kind":"w2","label":"W-2 Harbor Clinic","owner":"joint","data":`+w2+`}`, 400, nil); !strings.Contains(b, `"field":"owner"`) {
		t.Fatalf("a joint W-2: %s", b)
	}
	if b := want("POST", hp+"/y/2026/documents", `{"kind":"paystub","label":"x","owner":"taxpayer","data":{}}`, 400, nil); !strings.Contains(b, `"field":"kind"`) {
		t.Fatalf("an unknown kind: %s", b)
	}
	want("POST", hp+"/y/2026/documents", `{"kind":"w2","label":"W-2 Harbor Clinic","owner":"taxpayer","data":`+w2+`}`, 201, nil)

	// the engine: the year's result has the W-2 on Form 1040
	var res struct {
		Forms []struct {
			ID    string `json:"id"`
			Lines []struct {
				Key   string `json:"key"`
				Value int64  `json:"value"`
			} `json:"lines"`
		} `json:"forms"`
		Totals struct {
			Withheld int64 `json:"withheld"`
		} `json:"totals"`
	}
	want("GET", hp+"/y/2026/result", "", 200, &res)
	line1a := int64(-1)
	if len(res.Forms) > 0 && res.Forms[0].ID == "f1040" {
		for _, l := range res.Forms[0].Lines {
			if l.Key == "1a" {
				line1a = l.Value
			}
		}
	}
	if line1a != 128400 || res.Totals.Withheld != 19800 {
		t.Fatalf("result: Form 1040 line 1a %d, withheld %d", line1a, res.Totals.Withheld)
	}
	if b := want("PUT", hp+"/y/2026/overrides/f1040:1a", `{"value":1,"reason":"test"}`, 400, nil); !strings.Contains(b, `"field":"ref"`) {
		t.Fatalf("override on a document-sourced line: %s", b)
	}

	want("PUT", hp+"/y/2026/overrides/f1040:25d", `{"value":25000,"reason":"Corrected withholding"}`, 200, &res)
	if res.Totals.Withheld != 25000 {
		t.Fatalf("withholding after override: %d", res.Totals.Withheld)
	}

	var cat struct {
		Years []int                   `json:"years"`
		Kinds []struct{ Kind string } `json:"kinds"`
	}
	want("GET", "/api/catalog", "", 200, &cat)
	if len(cat.Years) != 3 || len(cat.Kinds) == 0 {
		t.Fatalf("catalog: %+v", cat)
	}
	var info struct {
		App      string `json:"app"`
		TaxYears []int  `json:"taxYears"`
	}
	want("GET", "/api/info", "", 200, &info)
	if info.App != "SerieX Tax" || len(info.TaxYears) != 3 {
		t.Fatalf("info %+v", info)
	}
	if b := want("GET", "/api/health", "", 200, nil); !strings.Contains(b, `"ok":true`) {
		t.Fatalf("health %s", b)
	}
}

func TestShutdownTokenIsReadOnceAndRemoved(t *testing.T) {
	token := strings.Repeat("k", 40)
	t.Setenv(shutdownEnv, token)
	if got := shutdownToken(); got != token {
		t.Fatalf("token %q", got)
	}
	if v, ok := os.LookupEnv(shutdownEnv); ok {
		t.Fatalf("the token stays in the environment: %q", v)
	}
	t.Setenv(shutdownEnv, "too-short")
	if got := shutdownToken(); got != "" {
		t.Fatalf("a short token turned the route on: %q", got)
	}
	if _, ok := os.LookupEnv(shutdownEnv); ok {
		t.Fatal("a short token stays in the environment")
	}
}

func TestShutdownRoute(t *testing.T) {
	token := strings.Repeat("s", 32)
	stopped := 0
	rt := httpx.NewRouter(nil)
	registerShutdown(rt, token, func() { stopped++ })
	send := func(remote, tok string) int {
		r := httptest.NewRequest("POST", "/api/shutdown", nil)
		r.RemoteAddr = remote
		r.Header.Set(shutdownHeader, tok)
		rec := httptest.NewRecorder()
		rt.Mux.ServeHTTP(rec, r)
		return rec.Code
	}
	if code := send("127.0.0.1:50000", "wrong"); code != 403 || stopped != 0 {
		t.Fatalf("wrong token: %d, stopped %d", code, stopped)
	}
	if code := send("192.168.1.20:50000", token); code != 403 || stopped != 0 {
		t.Fatalf("other computer: %d, stopped %d", code, stopped)
	}
	if code := send("[::1]:50000", token); code != 202 || stopped != 1 {
		t.Fatalf("right token: %d, stopped %d", code, stopped)
	}
	off := httpx.NewRouter(nil)
	registerShutdown(off, "", func() { t.Fatal("stopped without a token") })
	rec := httptest.NewRecorder()
	off.Mux.ServeHTTP(rec, httptest.NewRequest("POST", "/api/shutdown", nil))
	if rec.Code != 404 {
		t.Fatalf("route without a token: %d", rec.Code)
	}
}

func TestWithoutAWebBuildOnlyTheAPIIsServed(t *testing.T) {
	h := spa("")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("GET", "/api/nothing", nil))
	if rec.Code != 404 || !strings.Contains(rec.Body.String(), `"code":"not_found"`) {
		t.Fatalf("api: %d %s", rec.Code, rec.Body.String())
	}
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("GET", "/", nil))
	if rec.Code != 404 || !strings.Contains(rec.Body.String(), "not built") {
		t.Fatalf("page: %d %s", rec.Code, rec.Body.String())
	}
}

func TestFindWebDirAndEnvOr(t *testing.T) {
	dir := t.TempDir()
	if got := findWebDir(dir); got != "" && got == dir {
		t.Fatalf("a folder without index.html was taken: %s", got)
	}
	os.WriteFile(filepath.Join(dir, "index.html"), []byte("<!doctype html>"), 0o600)
	if got := findWebDir(dir); got != dir {
		t.Fatalf("findWebDir = %q, want %q", got, dir)
	}
	t.Setenv("SXT_TEST_URL", "")
	if got := envOr("SXT_TEST_URL", "http://127.0.0.1:8080"); got != "" {
		t.Fatalf("a variable set to nothing must hide the app, got %q", got)
	}
	os.Unsetenv("SXT_TEST_URL")
	if got := envOr("SXT_TEST_URL", "http://127.0.0.1:8080"); got != "http://127.0.0.1:8080" {
		t.Fatalf("default %q", got)
	}
	rec := httptest.NewRecorder()
	logRequests(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(418) })).ServeHTTP(rec, httptest.NewRequest("GET", "/api/x", nil))
	if rec.Code != 418 {
		t.Fatalf("logRequests changed the status: %d", rec.Code)
	}
}

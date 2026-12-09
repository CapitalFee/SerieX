package appinfo

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"seriextax/internal/httpx"
)

// fakeApp stands in for SerieX Books or SerieX Payroll: it answers
// /api/health the way they do (or not) and records every path it was asked.
type fakeApp struct {
	*httptest.Server
	mu    sync.Mutex
	paths []string
}

func newFakeApp(t *testing.T, health http.HandlerFunc) *fakeApp {
	f := &fakeApp{}
	f.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		f.paths = append(f.paths, r.URL.Path)
		f.mu.Unlock()
		if r.URL.Path != "/api/health" {
			http.Error(w, "not here", http.StatusNotFound)
			return
		}
		health(w, r)
	}))
	t.Cleanup(f.Close)
	return f
}

func (f *fakeApp) asked() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.paths...)
}

func healthyApp(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	io.WriteString(w, `{"ok":true,"time":"2026-11-01T18:00:00-07:00"}`)
}

func info(t *testing.T, books, payroll string) (Info, []string, time.Duration) {
	t.Helper()
	rt := httpx.NewRouter(nil)
	Register(rt, books, payroll)
	srv := httptest.NewServer(rt.Mux)
	defer srv.Close()
	start := time.Now()
	res, err := http.Get(srv.URL + "/api/info")
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	took := time.Since(start)
	b, _ := io.ReadAll(res.Body)
	if res.StatusCode != 200 {
		t.Fatalf("status %d: %s", res.StatusCode, b)
	}
	var raw map[string]json.RawMessage
	json.Unmarshal(b, &raw)
	var keys []string
	for k := range raw {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var out Info
	if err := json.Unmarshal(b, &out); err != nil {
		t.Fatal(err)
	}
	return out, keys, took
}

func TestInfoReportsTheOtherApps(t *testing.T) {
	books := newFakeApp(t, healthyApp)
	payroll := newFakeApp(t, healthyApp)
	got, keys, _ := info(t, books.URL+"/", " "+payroll.URL)
	if strings.Join(keys, ",") != "app,booksReachable,booksUrl,payrollReachable,payrollUrl,taxYears,version" {
		t.Fatalf("fields %v", keys)
	}
	want := Info{App: "SerieX Tax", Version: Version, BooksURL: books.URL, BooksReachable: true,
		PayrollURL: payroll.URL, PayrollReachable: true, TaxYears: []int{2025, 2026, 2027}}
	if got.App != want.App || got.Version != want.Version || got.BooksURL != want.BooksURL || !got.BooksReachable ||
		got.PayrollURL != want.PayrollURL || !got.PayrollReachable || len(got.TaxYears) != 3 || got.TaxYears[0] != 2025 || got.TaxYears[2] != 2027 {
		t.Fatalf("info %+v, want %+v", got, want)
	}
	// only their health is asked, never their /api/info
	for _, f := range []*fakeApp{books, payroll} {
		for _, p := range f.asked() {
			if p != "/api/health" {
				t.Fatalf("asked %s", p)
			}
		}
	}
}

func TestInfoWhenTheOtherAppsAreNotThere(t *testing.T) {
	broken := newFakeApp(t, func(w http.ResponseWriter, r *http.Request) { http.Error(w, "no", 500) })
	notOK := newFakeApp(t, func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, `{"ok":false}`) })
	notJSON := newFakeApp(t, func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, `<html>`) })
	stopped := newFakeApp(t, healthyApp)
	stoppedURL := stopped.URL
	stopped.Close()

	for _, url := range []string{broken.URL, notOK.URL, notJSON.URL, stoppedURL, "not a url"} {
		got, _, _ := info(t, url, url)
		if got.BooksReachable || got.PayrollReachable || got.BooksURL != url {
			t.Errorf("%s: %+v", url, got)
		}
	}
	got, _, _ := info(t, "", "")
	if got.BooksURL != "" || got.PayrollURL != "" || got.BooksReachable || got.PayrollReachable {
		t.Fatalf("hidden apps: %+v", got)
	}
}

func TestInfoChecksBothAppsAtOnceWithinASecond(t *testing.T) {
	slow := func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-time.After(3 * time.Second):
			healthyApp(w, r)
		case <-r.Context().Done():
		}
	}
	books := newFakeApp(t, slow)
	payroll := newFakeApp(t, slow)
	got, _, took := info(t, books.URL, payroll.URL)
	if got.BooksReachable || got.PayrollReachable {
		t.Fatalf("slow apps reported reachable: %+v", got)
	}
	// one second each, checked together: about one second, never two
	if took < 900*time.Millisecond || took > 1700*time.Millisecond {
		t.Fatalf("/api/info took %s", took)
	}
}

func TestTaxYears(t *testing.T) {
	if !Supported(2025) || !Supported(2026) || !Supported(2027) || Supported(2024) || Supported(2028) {
		t.Fatal("supported years")
	}
	if PlanningOnly(2025) || PlanningOnly(2026) || !PlanningOnly(2027) || PlanningOnly(2030) {
		t.Fatal("planning-only years")
	}
	ys := TaxYears()
	ys[0] = 1999 // callers may change their copy
	if TaxYears()[0] != 2025 {
		t.Fatal("TaxYears shares its slice")
	}
}

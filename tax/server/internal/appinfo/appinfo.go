// Package appinfo serves GET /api/info: the app name and version, the tax
// years this version supports, and where SerieX Books and SerieX Payroll run
// (for the apps button).
package appinfo

import (
	"context"
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"seriextax/internal/httpx"
)

// AppName and Version identify this server to the web client and to the
// other SerieX apps. The release process bumps Version.
const (
	AppName = "SerieX Tax"
	Version = "2026.12.1"
)

// taxYears are the tax years this version prepares or plans. returnForms is
// false for a year that can only be planned: the IRS has not published its
// forms and amounts yet.
var taxYears = []struct {
	year        int
	returnForms bool
}{
	{2025, true},
	{2026, true},
	{2027, false},
}

// TaxYears lists the supported tax years, earliest first.
func TaxYears() []int {
	out := make([]int, len(taxYears))
	for i, y := range taxYears {
		out[i] = y.year
	}
	return out
}

// Supported reports whether year is a supported tax year.
func Supported(year int) bool { return slices.Contains(TaxYears(), year) }

// PlanningOnly reports a supported year that can be planned but not prepared
// as a return yet.
func PlanningOnly(year int) bool {
	for _, y := range taxYears {
		if y.year == year {
			return !y.returnForms
		}
	}
	return false
}

// Info is the response of GET /api/info.
type Info struct {
	App              string `json:"app"`
	Version          string `json:"version"`
	BooksURL         string `json:"booksUrl"`
	BooksReachable   bool   `json:"booksReachable"`
	PayrollURL       string `json:"payrollUrl"`
	PayrollReachable bool   `json:"payrollReachable"`
	TaxYears         []int  `json:"taxYears"`
}

// Register adds GET /api/info. booksURL and payrollURL are the addresses of
// SerieX Books and SerieX Payroll ("" hides them).
//
// Both apps are checked at the same time through their /api/health, with a
// 1 second limit, never through their /api/info: they check SerieX Tax the
// same way, so no two servers ever wait on each other's /api/info.
func Register(rt *httpx.Router, booksURL, payrollURL string) {
	booksURL = strings.TrimRight(strings.TrimSpace(booksURL), "/")
	payrollURL = strings.TrimRight(strings.TrimSpace(payrollURL), "/")
	// keep a few idle connections, so the frequent /api/info calls of open
	// windows reuse them instead of opening new ones each time
	tr := http.DefaultTransport.(*http.Transport).Clone()
	tr.Proxy = nil
	tr.MaxIdleConnsPerHost = 16
	client := &http.Client{Timeout: time.Second, Transport: tr}
	rt.Handle("GET", "/api/info", func(w http.ResponseWriter, r *http.Request) error {
		info := Info{App: AppName, Version: Version, BooksURL: booksURL, PayrollURL: payrollURL, TaxYears: TaxYears()}
		var wg sync.WaitGroup
		if booksURL != "" {
			wg.Add(1)
			go func() {
				defer wg.Done()
				info.BooksReachable = healthy(r.Context(), client, booksURL)
			}()
		}
		if payrollURL != "" {
			wg.Add(1)
			go func() {
				defer wg.Done()
				info.PayrollReachable = healthy(r.Context(), client, payrollURL)
			}()
		}
		wg.Wait()
		return httpx.WriteJSON(w, http.StatusOK, info)
	})
}

// healthy is true when <url>/api/health answers 200 {"ok": true} within a second.
func healthy(ctx context.Context, client *http.Client, url string) bool {
	ctx, cancel := context.WithTimeout(ctx, time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url+"/api/health", nil)
	if err != nil {
		return false
	}
	res, err := client.Do(req)
	if err != nil {
		return false
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return false
	}
	var body struct {
		OK bool `json:"ok"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(nil, res.Body, 64<<10)).Decode(&body); err != nil {
		return false
	}
	return body.OK
}

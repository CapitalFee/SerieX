package httpx

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"seriextax/internal/apperr"
	"seriextax/internal/store"
)

type answer struct {
	Code  string `json:"code"`
	Error string `json:"error"`
	Field string `json:"field"`
}

func written(t *testing.T, err error) (int, answer, string) {
	t.Helper()
	rec := httptest.NewRecorder()
	WriteError(rec, err)
	var a answer
	if err := json.Unmarshal(rec.Body.Bytes(), &a); err != nil {
		t.Fatalf("not JSON: %s", rec.Body.String())
	}
	if rec.Header().Get("Content-Type") != "application/json; charset=utf-8" {
		t.Fatalf("content type %q", rec.Header().Get("Content-Type"))
	}
	return rec.Code, a, rec.Body.String()
}

func TestWriteErrorGivesPlainAnswers(t *testing.T) {
	cases := []struct {
		err    error
		status int
		code   string
		field  string
		text   string
	}{
		{apperr.Validation("name", "Enter the household name."), 400, "validation", "name", "Enter the household name."},
		{apperr.Invalid("w2.box1", "Box 1 must be an amount."), 400, "invalid", "w2.box1", "Box 1"},
		{apperr.Stale("Changed in another window."), 409, "conflict", "rev", "another window"},
		{fmt.Errorf("wrapped: %w", apperr.NotFound("gone")), 404, "not_found", "", "gone"},
		{sql.ErrNoRows, 404, "not_found", "", "Record not found."},
		{errors.New("sql: database is closed"), 409, "conflict", "", "Open it again"},
		{context.Canceled, 499, "canceled", "", "canceled"},
		{&http.MaxBytesError{Limit: 8 << 20}, 413, "validation", "", "8 MB"},
		{errors.New("SQL logic error: no such table: secret_table (1)"), 500, "internal", "", "damaged"},
		{errors.New("database is locked (5) (SQLITE_BUSY)"), 500, "internal", "", "busy"},
		{errors.New("open /Users/someone/private/path: permission denied"), 500, "internal", "", "Something went wrong (ref "},
		// no names are unique in a household file: never "This name is already in use"
		{errors.New("constraint failed: UNIQUE constraint failed: years.year (1555)"), 500, "internal", "", "Something went wrong (ref "},
	}
	for _, c := range cases {
		status, a, raw := written(t, c.err)
		if status != c.status || a.Code != c.code || a.Field != c.field || !strings.Contains(a.Error, c.text) {
			t.Errorf("%v: got %d %+v", c.err, status, a)
		}
		// the raw Go or SQLite text never reaches the client
		if status == 500 && (strings.Contains(raw, "secret_table") || strings.Contains(raw, "/Users/") || strings.Contains(raw, "SQLITE")) {
			t.Errorf("%v: internal detail sent to the client: %s", c.err, raw)
		}
	}
}

func TestOpenError(t *testing.T) {
	cases := []struct {
		err    error
		status int
		text   string
	}{
		{fmt.Errorf("household file %q not found: %w", "x", fs.ErrNotExist), 404, "not in the list"},
		{store.ErrNotHousehold, 409, "not a SerieX Tax household file"},
		{store.ErrNewerVersion, 409, "newer SerieX Tax"},
		{store.ErrReplacing, 409, "being restored"},
		{store.ErrForeignCode, 409, "another program changed it"},
		{errors.New("file is not a database (26)"), 409, "could not be opened (ref "},
	}
	for _, c := range cases {
		e := apperr.As(OpenError(c.err))
		if e == nil || e.Status != c.status || !strings.Contains(e.Message, c.text) {
			t.Errorf("%v: got %+v", c.err, e)
		}
		if strings.Contains(e.Message, "(26)") {
			t.Errorf("%v: raw text in %q", c.err, e.Message)
		}
	}
}

func TestPanicAndUnencodableAnswersBecomeProperErrors(t *testing.T) {
	rt := NewRouter(nil)
	rt.Handle("GET", "/api/panic", func(w http.ResponseWriter, r *http.Request) error { panic("boom") })
	rt.Handle("GET", "/api/bad", func(w http.ResponseWriter, r *http.Request) error {
		return WriteJSON(w, 200, map[string]any{"f": func() {}})
	})
	for _, p := range []string{"/api/panic", "/api/bad"} {
		rec := httptest.NewRecorder()
		rt.Mux.ServeHTTP(rec, httptest.NewRequest("GET", p, nil))
		var a answer
		if err := json.Unmarshal(rec.Body.Bytes(), &a); err != nil || rec.Code != 500 || a.Code != "internal" {
			t.Errorf("%s: %d %s", p, rec.Code, rec.Body.String())
		}
	}
}

func TestHostAndCallerChecks(t *testing.T) {
	for host, ok := range map[string]bool{
		"127.0.0.1:8070": true, "localhost:8070": true, "[::1]:8070": true, "app.localhost": true,
		"192.168.1.20:8070": true, "LOCALHOST.": true,
		"evil.example": false, "evil.example:8070": false, "": false, "localhost.evil.example": false,
	} {
		if got := HostAllowed(host, nil); got != ok {
			t.Errorf("HostAllowed(%q) = %v", host, got)
		}
	}
	if !HostAllowed("tax.home.arpa:8070", []string{" tax.home.arpa "}) {
		t.Error("-allow-host name refused")
	}
	for host, ok := range map[string]bool{"127.0.0.1": true, "::1": true, "[::1]": true, "localhost": true, "0.0.0.0": false, "192.168.1.20": false, "": false} {
		if got := IsLoopbackHost(host); got != ok {
			t.Errorf("IsLoopbackHost(%q) = %v", host, got)
		}
	}
	r := httptest.NewRequest("GET", "/", nil)
	for addr, ok := range map[string]bool{"127.0.0.1:5000": true, "[::1]:5000": true, "192.168.1.20:5000": false, "garbage": false} {
		r.RemoteAddr = addr
		if got := FromThisComputer(r); got != ok {
			t.Errorf("FromThisComputer(%q) = %v", addr, got)
		}
	}
}

func TestDecodeJSONRules(t *testing.T) {
	var v struct {
		Name string `json:"name"`
	}
	r := httptest.NewRequest("POST", "/", strings.NewReader(`{"name":"x","unknown":1}`))
	r.Header.Set("Content-Type", "application/json; charset=utf-8")
	if err := DecodeJSON(r, &v); err != nil || v.Name != "x" {
		t.Fatalf("lenient decode: %v %+v", err, v)
	}
	r = httptest.NewRequest("POST", "/", strings.NewReader(`{"name":"x"}`))
	if e := apperr.As(DecodeJSON(r, &v)); e == nil || e.Status != 415 {
		t.Fatalf("body without a JSON type: %v", e)
	}
	r = httptest.NewRequest("POST", "/", strings.NewReader(`{"name":3}`))
	r.Header.Set("Content-Type", "application/json")
	if e := apperr.As(DecodeJSON(r, &v)); e == nil || e.Field != "name" || e.Message != "The value of name must be text." {
		t.Fatalf("wrong kind: %+v", e)
	}
	// the kinds of value in plain words, never a Go type name
	var all struct {
		Rev    *int64          `json:"rev"`
		Amount float64         `json:"amount"`
		On     bool            `json:"on"`
		Items  []string        `json:"items"`
		Data   map[string]bool `json:"data"`
	}
	for body, want := range map[string]string{
		`{"rev":"7"}`:    "The value of rev must be a whole number.",
		`{"rev":1.5}`:    "The value of rev must be a whole number.",
		`{"amount":"x"}`: "The value of amount must be a number.",
		`{"on":1}`:       "The value of on must be true or false.",
		`{"items":{}}`:   "The value of items must be a list.",
		`{"data":[]}`:    "The value of data must be an object ({...}).",
	} {
		r = httptest.NewRequest("POST", "/", strings.NewReader(body))
		r.Header.Set("Content-Type", "application/json")
		if e := apperr.As(DecodeJSON(r, &all)); e == nil || e.Message != want || strings.Contains(e.Message, "int64") {
			t.Errorf("%s: %+v", body, e)
		}
	}
}

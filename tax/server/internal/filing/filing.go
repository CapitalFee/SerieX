// Package filing holds the facts the Print and file step needs: where to
// mail Form 1040, Form 4868 and Form 1040-ES from each state, territory,
// military or foreign address, with and without a payment; the filing,
// extension and estimated tax due dates of each tax year; and which papers
// to attach to the return.
//
// The facts live in embedded JSON files (data/). Every value carries its
// source (an IRS document or a law, its URL and the page) and a status:
//
//   - final: printed in the IRS's final document for that tax year;
//   - draft: printed only in an IRS draft for that tax year;
//   - derived: worked out from the law (for example a due date moved past a
//     weekend or holiday by Internal Revenue Code section 7503) and not
//     printed by the IRS yet;
//   - prior-year: taken from an earlier year's IRS document because the IRS
//     hasn't published this year's; check it again when it does.
//
// Statuses are worked out from the documents, never typed into the files, so
// a value can't claim to be final when its source is a draft. The files are
// read strictly the first time a lookup runs: an unknown key or document, a
// place without an address, or a due date that doesn't follow the weekend
// and holiday rule makes every lookup fail with the reason.
package filing

import (
	"bytes"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

//go:embed data/*.json
var dataFS embed.FS

// Status says how sure a value is; see the package comment.
type Status string

const (
	Final     Status = "final"
	Draft     Status = "draft"
	Derived   Status = "derived"
	PriorYear Status = "prior-year"
)

// weaker returns the less sure of two statuses.
func weaker(a, b Status) Status {
	rank := func(s Status) int {
		switch s {
		case Final:
			return 3
		case Draft:
			return 2
		case Derived:
			return 1
		}
		return 0
	}
	if rank(b) < rank(a) {
		return b
	}
	return a
}

// Document kinds in sources.json.
const (
	kindFinal = "final" // an IRS form, instructions or publication in its final release
	kindDraft = "draft" // an IRS draft
	kindLaw   = "law"   // a statute or regulation
	kindWeb   = "web"   // a page on IRS.gov
)

// Document is one document the facts cite.
type Document struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	URL   string `json:"url"`
	Kind  string `json:"kind"` // final, draft, law or web
	// TaxYear is the tax year the document is for; 0 when it isn't tied to
	// one (laws, web pages, forms used from year to year such as Form W-2c).
	TaxYear int `json:"taxYear"`
}

// statusIn is the status of a value taken from document d for tax year
// year: prior-year when d is an earlier year's document, otherwise the
// document's own kind.
func statusIn(d Document, year int) Status {
	switch {
	case d.Kind == kindLaw:
		return Derived
	case d.TaxYear != 0 && d.TaxYear < year:
		return PriorYear
	case d.Kind == kindDraft:
		return Draft
	}
	return Final
}

// Source is where in a document a value comes from.
type Source struct {
	Doc    string `json:"doc"`
	Title  string `json:"title"`
	URL    string `json:"url"`
	At     string `json:"at"`               // section or heading
	Page   int    `json:"page,omitempty"`   // PDF page, from 1; 0 for laws and web pages
	ToPage int    `json:"toPage,omitempty"` // last page when the passage runs over several
	// Quote is the document's own words that show the value.
	Quote string `json:"quote,omitempty"`
	// Note says what a supporting document shows.
	Note string `json:"note,omitempty"`
}

// String gives the source for screens and printed pages: "URL, at, p. 126".
func (s Source) String() string {
	out := s.URL
	if s.At != "" {
		out += ", " + s.At
	}
	switch {
	case s.ToPage > s.Page:
		out += fmt.Sprintf(", pp. %d-%d", s.Page, s.ToPage)
	case s.Page > 0:
		out += fmt.Sprintf(", p. %d", s.Page)
	}
	return out
}

// Link is the URL that opens a PDF at the cited page.
func (s Source) Link() string {
	if s.Page > 0 && strings.HasSuffix(strings.ToLower(s.URL), ".pdf") {
		return s.URL + "#page=" + strconv.Itoa(s.Page)
	}
	return s.URL
}

// Note is a rule or caution printed with a value.
type Note struct {
	Text   string `json:"text"`
	Status Status `json:"status"`
	Source Source `json:"source"`
}

// Date is a calendar day, written "2026-04-15" in JSON.
type Date struct{ time.Time }

func (d *Date) UnmarshalJSON(b []byte) error {
	var s string
	if err := json.Unmarshal(b, &s); err != nil {
		return errors.New("expected a date written as YYYY-MM-DD")
	}
	t, err := time.Parse(time.DateOnly, s)
	if err != nil {
		return fmt.Errorf("invalid date %q (use YYYY-MM-DD)", s)
	}
	d.Time = t
	return nil
}

func (d Date) MarshalJSON() ([]byte, error) { return json.Marshal(d.Format(time.DateOnly)) }

func (d Date) String() string { return d.Format(time.DateOnly) }

func dateOf(y int, m time.Month, d int) time.Time { return time.Date(y, m, d, 0, 0, 0, 0, time.UTC) }

// ErrYear and ErrPlace are what lookups return, wrapped in a plain message,
// for a tax year or a place the facts don't cover.
var (
	ErrYear  = errors.New("filing: tax year not covered")
	ErrPlace = errors.New("filing: unknown place")
)

type yearError struct {
	year  int
	years []int
}

func (e yearError) Error() string {
	return fmt.Sprintf("SerieX Tax has filing facts for %s, not for %d", yearList(e.years), e.year)
}

func (e yearError) Unwrap() error { return ErrYear }

type placeError string

func (e placeError) Error() string {
	return fmt.Sprintf("%q isn't a U.S. state, territory or military mail code, or %s", string(e), Foreign)
}

func (e placeError) Unwrap() error { return ErrPlace }

func yearList(years []int) string {
	s := make([]string, len(years))
	for i, y := range years {
		s[i] = strconv.Itoa(y)
	}
	return joinAnd(s)
}

func itoa(i int) string { return strconv.Itoa(i) }

// joinAnd writes "a", "a and b" or "a, b and c".
func joinAnd(items []string) string {
	switch len(items) {
	case 0:
		return ""
	case 1:
		return items[0]
	}
	return strings.Join(items[:len(items)-1], ", ") + " and " + items[len(items)-1]
}

// facts is everything read from the data files.
type facts struct {
	checked Date
	docs    map[string]Document
	years   []int
	mail    map[int]map[string]*mailUse // tax year, form id
	dates   map[int]YearDates
	attach  map[int]Attach
}

var loadFacts = sync.OnceValues(func() (*facts, error) {
	f := &facts{}
	for _, step := range []func() error{f.loadSources, f.loadMailing, f.loadDates, f.loadAttach} {
		if err := step(); err != nil {
			return nil, err
		}
	}
	f.years = slices.Sorted(maps.Keys(f.mail))
	if !slices.Equal(f.years, slices.Sorted(maps.Keys(f.dates))) || !slices.Equal(f.years, slices.Sorted(maps.Keys(f.attach))) {
		return nil, errors.New("built-in filing facts are invalid: mailing.json, dates.json and attach.json must cover the same tax years")
	}
	return f, nil
})

// Years lists the tax years the facts cover, ascending (nil when the
// built-in facts can't be read; every lookup then returns the reason).
func Years() []int {
	f, err := loadFacts()
	if err != nil {
		return nil
	}
	return slices.Clone(f.years)
}

// Documents returns every document the facts cite, by id, for the tables and
// sources screen.
func Documents() (map[string]Document, error) {
	f, err := loadFacts()
	if err != nil {
		return nil, err
	}
	return maps.Clone(f.docs), nil
}

// Checked is the day the documents were last checked against IRS.gov.
func Checked() (Date, error) {
	f, err := loadFacts()
	if err != nil {
		return Date{}, err
	}
	return f.checked, nil
}

func (f *facts) loadSources() error {
	var raw struct {
		Checked   Date `json:"checked"`
		Documents map[string]struct {
			Title   string `json:"title"`
			URL     string `json:"url"`
			Kind    string `json:"kind"`
			TaxYear int    `json:"taxYear"`
		} `json:"documents"`
	}
	if err := decodeStrict("sources.json", &raw); err != nil {
		return err
	}
	p := &problems{file: "sources.json"}
	if raw.Checked.IsZero() {
		p.add("the date the sources were checked is missing")
	}
	f.checked = raw.Checked
	f.docs = map[string]Document{}
	for _, id := range slices.Sorted(maps.Keys(raw.Documents)) {
		d := raw.Documents[id]
		if strings.TrimSpace(d.Title) == "" || !strings.HasPrefix(d.URL, "https://") {
			p.add("%s: a document needs a title and an https URL", id)
		}
		switch d.Kind {
		case kindFinal, kindDraft:
		case kindLaw, kindWeb:
			if d.TaxYear != 0 {
				p.add("%s: a %s source isn't tied to a tax year", id, d.Kind)
			}
		default:
			p.add("%s: unknown kind %q", id, d.Kind)
		}
		if d.TaxYear != 0 && (d.TaxYear < 2000 || d.TaxYear > 2100) {
			p.add("%s: invalid tax year %d", id, d.TaxYear)
		}
		f.docs[id] = Document{ID: id, Title: d.Title, URL: d.URL, Kind: d.Kind, TaxYear: d.TaxYear}
	}
	return p.err()
}

// cite is a source as the data files write it.
type cite struct {
	Doc    string `json:"doc"`
	At     string `json:"at"`
	Page   int    `json:"page"`
	ToPage int    `json:"toPage"`
	Quote  string `json:"quote"`
	Note   string `json:"note"`
}

// source turns a cite into a Source. A cite without a document uses def's
// document, section and page (a note inside a mailing table cites the
// table's own document).
func (f *facts) source(c, def cite, p *problems, where string) (Source, Document) {
	if c.Doc == "" {
		c.Doc = def.Doc
		if c.At == "" {
			c.At = def.At
		}
		if c.Page == 0 {
			c.Page, c.ToPage = def.Page, def.ToPage
		}
	}
	d, ok := f.docs[c.Doc]
	if !ok {
		p.add("%s: unknown document %q", where, c.Doc)
		return Source{}, Document{}
	}
	if strings.TrimSpace(c.At) == "" {
		p.add("%s: the section of %s is missing", where, c.Doc)
	}
	isPDF := strings.HasSuffix(strings.ToLower(d.URL), ".pdf")
	switch {
	case isPDF && c.Page < 1:
		p.add("%s: the page of %s is missing", where, c.Doc)
	case !isPDF && (c.Page != 0 || c.ToPage != 0):
		p.add("%s: %s isn't a PDF, so it has no pages", where, c.Doc)
	case c.ToPage != 0 && c.ToPage <= c.Page:
		p.add("%s: the last page must come after the first", where)
	}
	return Source{Doc: d.ID, Title: d.Title, URL: d.URL, At: c.At, Page: c.Page, ToPage: c.ToPage,
		Quote: strings.TrimSpace(c.Quote), Note: strings.TrimSpace(c.Note)}, d
}

// problems collects what is wrong in a data file, so one run reports all of it.
type problems struct {
	file string
	list []string
}

func (p *problems) add(format string, args ...any) {
	p.list = append(p.list, fmt.Sprintf(format, args...))
}

func (p *problems) err() error {
	if len(p.list) == 0 {
		return nil
	}
	return fmt.Errorf("built-in filing facts are invalid (data/%s): %s", p.file, strings.Join(p.list, "; "))
}

// decodeStrict reads data/name into v, refusing unknown keys and trailing data.
func decodeStrict(name string, v any) error {
	raw, err := dataFS.ReadFile("data/" + name)
	if err != nil {
		return fmt.Errorf("built-in filing facts: %w", err)
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		return fmt.Errorf("built-in filing facts are invalid (data/%s): %w", name, err)
	}
	if _, err := dec.Token(); err != io.EOF {
		return fmt.Errorf("built-in filing facts are invalid (data/%s): unexpected data after the end", name)
	}
	return nil
}

// yearKeys turns the "2025"-style keys of a data file into years.
func yearKeys[V any](m map[string]V, p *problems) map[int]V {
	out := make(map[int]V, len(m))
	for k, v := range m {
		y, err := strconv.Atoi(k)
		if err != nil || y < 2000 || y > 2100 {
			p.add("%q isn't a tax year", k)
			continue
		}
		out[y] = v
	}
	return out
}

// cleanLines checks an address or similar list of printed lines.
func cleanLines(lines []string, p *problems, where string) bool {
	ok := true
	for _, l := range lines {
		if strings.TrimSpace(l) == "" || l != strings.TrimSpace(l) {
			p.add("%s: line %q is empty or has spaces around it", where, l)
			ok = false
		}
	}
	return ok
}

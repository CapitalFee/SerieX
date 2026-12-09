package withholding

import (
	"bytes"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"path"
	"sort"
	"strconv"
	"strings"
	"sync"
)

//go:embed data/*.json
var dataFS embed.FS

// Status of a value: final (published by the IRS or the Social Security
// Administration, or written in the law) or estimate (not published yet; the
// note says what is used instead).
type Status string

const (
	Final    Status = "final"
	Estimate Status = "estimate"
)

// Source is where a value comes from: a document and the place in it.
type Source struct {
	Doc   string `json:"doc"`
	Title string `json:"title"`
	URL   string `json:"url"`
	At    string `json:"at"`
}

// W-4 filing statuses (Form W-4 step 1(c)).
const (
	W4Single = "single" // single or married filing separately
	W4MFJ    = "mfj"    // married filing jointly or qualifying surviving spouse
	W4HOH    = "hoh"    // head of household
)

var w4Statuses = []string{W4Single, W4MFJ, W4HOH}

// row is one row of an annual percentage method table of Publication 15-T: an
// adjusted annual wage amount of at least over pays base plus rate of the
// amount over over. over and base are cents, rate hundredths of a percent.
type row struct {
	over, base, rate int64
}

// value is one amount (cents) or rate (hundredths of a percent) with its source.
type value struct {
	v      int64
	status Status
	source Source
}

// tables holds the amounts of one year. They never change after loading.
type tables struct {
	year      int
	fedStatus Status
	fedFrom   int // the year whose Publication 15-T tables are used
	fedSource Source
	fedNote   string
	noteDoc   *Source

	line1gMFJ, line1gOther int64
	standard, checkbox     map[string][]row

	ssRate, ssWageBase, medicareRate, addlRate, addlThreshold value

	// rules are the sources of the payroll rules (which pay each tax counts,
	// the W-2 boxes, bank holidays), by the names in ruleNames.
	rules map[string]Source
}

// ruleNames are the rule sources every year file must have.
var ruleNames = []string{"retirement", "hsa", "dependentCare", "w2", "holidays"}

// status is Estimate when any amount of the year is an estimate.
func (t *tables) status() Status {
	for _, s := range []Status{t.fedStatus, t.ssRate.status, t.ssWageBase.status, t.medicareRate.status, t.addlRate.status, t.addlThreshold.status} {
		if s == Estimate {
			return Estimate
		}
	}
	return Final
}

// ---------------------------------------------------------------------------
// loading

type fileYear struct {
	Year                        int                 `json:"year"`
	Federal                     fileFederal         `json:"federal"`
	SocialSecurityRate          fileValue           `json:"socialSecurityRate"`
	SocialSecurityWageBase      fileValue           `json:"socialSecurityWageBase"`
	MedicareRate                fileValue           `json:"medicareRate"`
	AdditionalMedicareRate      fileValue           `json:"additionalMedicareRate"`
	AdditionalMedicareThreshold fileValue           `json:"additionalMedicareThreshold"`
	Rules                       map[string]fileRule `json:"rules"`
}

type fileRule struct {
	Doc string `json:"doc"`
	At  string `json:"at"`
}

type fileFederal struct {
	Status      Status               `json:"status"`
	From        int                  `json:"from"` // reuse the tables of this earlier year (estimates)
	Doc         string               `json:"doc"`
	At          string               `json:"at"`
	Note        string               `json:"note"`
	NoteDoc     string               `json:"noteDoc"`
	CopiedFrom  string               `json:"copiedFrom"`
	Line1gMFJ   json.Number          `json:"line1gMfj"`
	Line1gOther json.Number          `json:"line1gOther"`
	Standard    map[string][]fileRow `json:"standard"`
	Checkbox    map[string][]fileRow `json:"checkbox"`
}

type fileRow struct {
	Over json.Number `json:"over"`
	Base json.Number `json:"base"`
	Rate json.Number `json:"rate"`
}

type fileValue struct {
	Value  json.Number `json:"value"`
	Status Status      `json:"status"`
	Doc    string      `json:"doc"`
	At     string      `json:"at"`
}

type fileSource struct {
	Title string `json:"title"`
	URL   string `json:"url"`
}

var (
	loaded   = map[int]*tables{}
	years    []int
	loadErr  error
	loadOnce sync.Once
)

// init loads the embedded tables once. A broken table file is logged (and
// every projection then answers with the error); TestTablesLoad fails on it,
// so it never ships.
func init() {
	ensureLoaded()
	if loadErr != nil {
		log.Printf("withholding: %v", loadErr)
	}
}

func ensureLoaded() {
	loadOnce.Do(func() { loadErr = loadAll() })
}

func loadAll() error {
	var sources map[string]fileSource
	if err := decodeStrict("data/sources.json", &sources); err != nil {
		return err
	}
	entries, err := dataFS.ReadDir("data")
	if err != nil {
		return fmt.Errorf("withholding tables: %w", err)
	}
	files := map[int]*fileYear{}
	for _, e := range entries {
		name := e.Name()
		if e.IsDir() || !strings.HasSuffix(name, ".json") || name == "sources.json" {
			continue
		}
		var fy fileYear
		if err := decodeStrict(path.Join("data", name), &fy); err != nil {
			return err
		}
		if want := strings.TrimSuffix(name, ".json"); strconv.Itoa(fy.Year) != want {
			return fmt.Errorf("data/%s: year %d does not match the file name", name, fy.Year)
		}
		files[fy.Year] = &fy
	}
	// Years that borrow an earlier year's federal tables load after it.
	var order []int
	for y := range files {
		order = append(order, y)
	}
	sort.Ints(order)
	for _, y := range order {
		t, err := buildYear(files[y], sources)
		if err != nil {
			return fmt.Errorf("data/%d.json: %w", y, err)
		}
		loaded[y] = t
		years = append(years, y)
	}
	if len(years) == 0 {
		return errors.New("no withholding tables found")
	}
	return nil
}

func decodeStrict(name string, v any) error {
	raw, err := dataFS.ReadFile(name)
	if err != nil {
		return err
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		return fmt.Errorf("%s: %w", name, err)
	}
	return nil
}

func buildYear(fy *fileYear, sources map[string]fileSource) (*tables, error) {
	src := func(doc, at string) (Source, error) {
		s, ok := sources[doc]
		if !ok {
			return Source{}, fmt.Errorf("unknown source %q", doc)
		}
		if strings.TrimSpace(at) == "" {
			return Source{}, fmt.Errorf("source %q has no page or section", doc)
		}
		return Source{Doc: doc, Title: s.Title, URL: s.URL, At: at}, nil
	}
	f := fy.Federal
	t := &tables{year: fy.Year, fedStatus: f.Status, fedFrom: fy.Year, fedNote: f.Note}
	if f.Status != Final && f.Status != Estimate {
		return nil, fmt.Errorf("federal: status %q is not final or estimate", f.Status)
	}
	var err error
	if t.fedSource, err = src(f.Doc, f.At); err != nil {
		return nil, fmt.Errorf("federal: %w", err)
	}
	if f.NoteDoc != "" {
		s, err := src(f.NoteDoc, "the whole release")
		if err != nil {
			return nil, fmt.Errorf("federal note: %w", err)
		}
		t.noteDoc = &s
	}
	if f.From != 0 {
		// An estimate: the federal tables of an earlier year, used as they are.
		prev := loaded[f.From]
		if prev == nil || f.From >= fy.Year {
			return nil, fmt.Errorf("federal: tables of %d to reuse are missing", f.From)
		}
		if f.Status != Estimate || f.Note == "" {
			return nil, errors.New("federal: reused tables must be an estimate with a note")
		}
		if f.Line1gMFJ != "" || f.Line1gOther != "" || f.Standard != nil || f.Checkbox != nil {
			return nil, errors.New("federal: reused tables can't also list amounts")
		}
		t.fedFrom = prev.fedFrom
		t.line1gMFJ, t.line1gOther = prev.line1gMFJ, prev.line1gOther
		t.standard, t.checkbox = prev.standard, prev.checkbox
	} else {
		if f.CopiedFrom == "" {
			return nil, errors.New("federal: say where the tables were copied from")
		}
		if t.line1gMFJ, err = hundredths(f.Line1gMFJ); err != nil {
			return nil, fmt.Errorf("federal line1gMfj: %w", err)
		}
		if t.line1gOther, err = hundredths(f.Line1gOther); err != nil {
			return nil, fmt.Errorf("federal line1gOther: %w", err)
		}
		if t.standard, err = buildTables(f.Standard); err != nil {
			return nil, fmt.Errorf("federal standard: %w", err)
		}
		if t.checkbox, err = buildTables(f.Checkbox); err != nil {
			return nil, fmt.Errorf("federal checkbox: %w", err)
		}
	}
	vals := []struct {
		name string
		in   fileValue
		out  *value
	}{
		{"socialSecurityRate", fy.SocialSecurityRate, &t.ssRate},
		{"socialSecurityWageBase", fy.SocialSecurityWageBase, &t.ssWageBase},
		{"medicareRate", fy.MedicareRate, &t.medicareRate},
		{"additionalMedicareRate", fy.AdditionalMedicareRate, &t.addlRate},
		{"additionalMedicareThreshold", fy.AdditionalMedicareThreshold, &t.addlThreshold},
	}
	for _, v := range vals {
		n, err := hundredths(v.in.Value)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", v.name, err)
		}
		if n <= 0 {
			return nil, fmt.Errorf("%s must be more than zero", v.name)
		}
		if v.in.Status != Final && v.in.Status != Estimate {
			return nil, fmt.Errorf("%s: status %q is not final or estimate", v.name, v.in.Status)
		}
		s, err := src(v.in.Doc, v.in.At)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", v.name, err)
		}
		*v.out = value{v: n, status: v.in.Status, source: s}
	}
	if len(fy.Rules) != len(ruleNames) {
		return nil, fmt.Errorf("rules: %d sources, want %v", len(fy.Rules), ruleNames)
	}
	t.rules = map[string]Source{}
	for _, name := range ruleNames {
		r, ok := fy.Rules[name]
		if !ok {
			return nil, fmt.Errorf("rules: %q is missing", name)
		}
		s, err := src(r.Doc, r.At)
		if err != nil {
			return nil, fmt.Errorf("rules %s: %w", name, err)
		}
		t.rules[name] = s
	}
	return t, nil
}

// buildTables converts and checks one set of tables (single, mfj, hoh).
func buildTables(in map[string][]fileRow) (map[string][]row, error) {
	if len(in) != len(w4Statuses) {
		return nil, fmt.Errorf("%d filing statuses, want %v", len(in), w4Statuses)
	}
	out := map[string][]row{}
	for _, st := range w4Statuses {
		rs, ok := in[st]
		if !ok || len(rs) == 0 {
			return nil, fmt.Errorf("table %q is missing", st)
		}
		rows := make([]row, len(rs))
		for i, r := range rs {
			var err error
			if rows[i].over, err = hundredths(r.Over); err != nil {
				return nil, fmt.Errorf("%s row %d: %w", st, i+1, err)
			}
			if rows[i].base, err = hundredths(r.Base); err != nil {
				return nil, fmt.Errorf("%s row %d: %w", st, i+1, err)
			}
			if rows[i].rate, err = hundredths(r.Rate); err != nil {
				return nil, fmt.Errorf("%s row %d: %w", st, i+1, err)
			}
		}
		if err := checkRows(rows); err != nil {
			return nil, fmt.Errorf("table %q: %w", st, err)
		}
		out[st] = rows
	}
	return out, nil
}

// checkRows verifies a Publication 15-T table: rows ascending from 0 and each
// column C (base) equal to the previous base plus its rate times the bracket
// width, within a cent. The IRS prints the half-dollar thresholds of the Step 2
// checkbox tables rounded up to the dollar (108,937.50 is printed 108,938) and
// figures column C from the unrounded amount, so a row also passes when the
// recomputation from x.50 thresholds matches.
func checkRows(rows []row) error {
	if rows[0].over != 0 || rows[0].base != 0 {
		return errors.New("row 1 must start at 0 with column C 0")
	}
	for i := 1; i < len(rows); i++ {
		p, r := rows[i-1], rows[i]
		if r.over <= p.over {
			return fmt.Errorf("row %d: thresholds are not ascending", i+1)
		}
		if r.rate < p.rate || r.rate > 10000 {
			return fmt.Errorf("row %d: rate %d is out of order", i+1, r.rate)
		}
		ok := false
		for _, dp := range []int64{0, 50} {
			for _, dr := range []int64{0, 50} {
				// base in cents: p.base + width x rate / 10,000
				want := p.base + mulDiv((r.over-dr)-(p.over-dp), p.rate, 10000)
				if abs64(want-r.base) <= 1 {
					ok = true
				}
			}
		}
		if !ok {
			return fmt.Errorf("row %d (over %s): column C %s differs from the previous row's", i+1, money(r.over), money(r.base))
		}
	}
	return nil
}

// hundredths parses a decimal with at most two decimals into hundredths:
// dollars to cents, percents to hundredths of a percent.
func hundredths(n json.Number) (int64, error) {
	s := string(n)
	if s == "" {
		return 0, errors.New("missing number")
	}
	whole, frac, _ := strings.Cut(s, ".")
	if len(frac) > 2 {
		return 0, fmt.Errorf("%s has more than two decimals", s)
	}
	for len(frac) < 2 {
		frac += "0"
	}
	w, err := strconv.ParseInt(whole, 10, 64)
	if err != nil || strings.HasPrefix(whole, "-") || strings.HasPrefix(whole, "+") {
		return 0, fmt.Errorf("%s is not a plain number", s)
	}
	f, err := strconv.ParseUint(frac, 10, 64)
	if err != nil {
		return 0, fmt.Errorf("%s is not a plain number", s)
	}
	if w > 1e12 {
		return 0, fmt.Errorf("%s is too large", s)
	}
	return w*100 + int64(f), nil
}

// tablesFor returns the tables of a year.
func tablesFor(year int) (*tables, error) {
	ensureLoaded()
	if loadErr != nil {
		return nil, loadErr
	}
	t := loaded[year]
	if t == nil {
		return nil, fmt.Errorf("SerieX Tax has paycheck tables for %s only.", yearList())
	}
	return t, nil
}

// Years lists the years that have tables, ascending.
func Years() []int {
	ensureLoaded()
	return append([]int(nil), years...)
}

func yearList() string {
	parts := make([]string, len(years))
	for i, y := range years {
		parts[i] = strconv.Itoa(y)
	}
	switch len(parts) {
	case 0:
		return "no year"
	case 1:
		return parts[0]
	}
	return strings.Join(parts[:len(parts)-1], ", ") + " and " + parts[len(parts)-1]
}

// ---------------------------------------------------------------------------
// what the screens show about the tables

// TablesInfo says how final a year's tables are.
type TablesInfo struct {
	Year int `json:"year"`
	// Status is Estimate when any amount of the year is an estimate (2027
	// until the IRS publishes its 2027 withholding tables).
	Status Status `json:"status"`
	// FederalFrom is the year of the Publication 15-T tables used.
	FederalFrom int    `json:"federalFrom"`
	Note        string `json:"note,omitempty"`
}

// Cite is one amount the paycheck math uses, with its source, for the screens
// and the planning report.
type Cite struct {
	What   string `json:"what"`
	Value  string `json:"value,omitempty"`
	Status Status `json:"status"`
	Source Source `json:"source"`
	Note   string `json:"note,omitempty"`
}

func (t *tables) info() TablesInfo {
	return TablesInfo{Year: t.year, Status: t.status(), FederalFrom: t.fedFrom, Note: t.fedNote}
}

// cites lists every amount of the year with its source.
func (t *tables) cites() []Cite {
	fedValue := fmt.Sprintf("the %d tables: standard and Step 2 checkbox, for single, married filing jointly and head of household; Worksheet 1A line 1g %s (married filing jointly) or %s",
		t.fedFrom, wholeMoney(t.line1gMFJ), wholeMoney(t.line1gOther))
	out := []Cite{
		{What: "Federal income tax withholding: percentage method for automated payroll systems", Value: fedValue,
			Status: t.fedStatus, Source: t.fedSource, Note: t.fedNote},
		{What: "Social Security tax rate (employee)", Value: rate(t.ssRate.v), Status: t.ssRate.status, Source: t.ssRate.source},
		{What: "Social Security wage base (most wages taxed in the year)", Value: wholeMoney(t.ssWageBase.v), Status: t.ssWageBase.status, Source: t.ssWageBase.source},
		{What: "Medicare tax rate (employee)", Value: rate(t.medicareRate.v), Status: t.medicareRate.status, Source: t.medicareRate.source},
		{What: "Additional Medicare Tax withheld by the employer", Value: rate(t.addlRate.v), Status: t.addlRate.status, Source: t.addlRate.source},
		{What: "Wages from one employer above which Additional Medicare Tax is withheld", Value: wholeMoney(t.addlThreshold.v), Status: t.addlThreshold.status, Source: t.addlThreshold.source},
	}
	if t.noteDoc != nil {
		out[0].Note += " Source of the note: " + t.noteDoc.Title + ", " + t.noteDoc.URL + "."
	}
	return out
}

// Info says how final the tables of a year are.
func Info(year int) (TablesInfo, error) {
	t, err := tablesFor(year)
	if err != nil {
		return TablesInfo{}, err
	}
	return t.info(), nil
}

// Cites lists every amount the paycheck math uses for a year, with its source
// and status (for the Tax tables and sources screen).
func Cites(year int) ([]Cite, error) {
	t, err := tablesFor(year)
	if err != nil {
		return nil, err
	}
	return t.cites(), nil
}

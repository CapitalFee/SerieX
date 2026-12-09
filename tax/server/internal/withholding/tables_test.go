package withholding

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"
)

func TestYearsAndStatus(t *testing.T) {
	if got := Years(); !reflect.DeepEqual(got, []int{2025, 2026, 2027}) {
		t.Fatalf("Years() = %v, want 2025, 2026 and 2027", got)
	}
	for _, c := range []struct {
		year int
		st   Status
		from int
	}{{2025, Final, 2025}, {2026, Final, 2026}, {2027, Estimate, 2026}} {
		info, err := Info(c.year)
		if err != nil {
			t.Fatal(err)
		}
		if info.Status != c.st || info.FederalFrom != c.from {
			t.Errorf("%d: status %s from %d, want %s from %d", c.year, info.Status, info.FederalFrom, c.st, c.from)
		}
	}
	// 2027 says it is an estimate in the words the screens use.
	info, _ := Info(2027)
	if !strings.HasPrefix(info.Note, "Estimate: the IRS hasn't published the 2027") {
		t.Errorf("2027 note = %q", info.Note)
	}
	if _, err := Info(2024); err == nil || !strings.Contains(err.Error(), "2025, 2026 and 2027") {
		t.Errorf("2024: error %v, want one that names the years", err)
	}
}

// 2027 reuses the 2026 Publication 15-T tables until the IRS publishes the
// 2027 ones; Social Security uses the 2027 wage base already announced.
func TestYear2027ReusesThe2026Tables(t *testing.T) {
	t26, _ := tablesFor(2026)
	t27, _ := tablesFor(2027)
	if !reflect.DeepEqual(t26.standard, t27.standard) || !reflect.DeepEqual(t26.checkbox, t27.checkbox) ||
		t26.line1gMFJ != t27.line1gMFJ || t26.line1gOther != t27.line1gOther {
		t.Fatal("2027 federal tables differ from 2026")
	}
	if t27.fedStatus != Estimate || t27.ssWageBase.status != Final {
		t.Errorf("2027 statuses: federal %s, wage base %s", t27.fedStatus, t27.ssWageBase.status)
	}
}

// The amounts the brief names, each with a source.
func TestSocialSecurityAndMedicareAmounts(t *testing.T) {
	for _, c := range []struct {
		year int
		base int64
		doc  string
	}{
		{2025, 176100_00, "p15-2025"},
		{2026, 184500_00, "p15-2026"},
		{2027, 192300_00, "fr-2026-21796"},
	} {
		tb, err := tablesFor(c.year)
		if err != nil {
			t.Fatal(err)
		}
		if tb.ssWageBase.v != c.base || tb.ssWageBase.source.Doc != c.doc {
			t.Errorf("%d wage base %s from %s, want %s from %s", c.year, money(tb.ssWageBase.v), tb.ssWageBase.source.Doc, money(c.base), c.doc)
		}
		if tb.ssRate.v != 620 || tb.medicareRate.v != 145 || tb.addlRate.v != 90 || tb.addlThreshold.v != 200000_00 {
			t.Errorf("%d rates: %d %d %d over %d", c.year, tb.ssRate.v, tb.medicareRate.v, tb.addlRate.v, tb.addlThreshold.v)
		}
	}
}

func TestCitesHaveSources(t *testing.T) {
	for _, y := range Years() {
		cites, err := Cites(y)
		if err != nil {
			t.Fatal(err)
		}
		if len(cites) != 6 {
			t.Errorf("%d: %d cites, want 6", y, len(cites))
		}
		tb, _ := tablesFor(y)
		all := append([]Cite{}, cites...)
		for name, s := range tb.rules {
			all = append(all, Cite{What: name, Status: Final, Source: s})
		}
		for _, c := range all {
			s := c.Source
			if s.Title == "" || !strings.HasPrefix(s.URL, "https://") || s.At == "" || (c.Status != Final && c.Status != Estimate) {
				t.Errorf("%d %q: incomplete source %+v (status %q)", y, c.What, s, c.Status)
			}
		}
	}
}

// The federal tables are a copy of SerieX Payroll's. When the payroll data is
// in the repository, every row and amount must be the same.
func TestTablesMatchSerieXPayroll(t *testing.T) {
	for _, year := range []int{2025, 2026} {
		file := filepath.Join("..", "..", "..", "..", "payroll", "server", "internal", "taxes", "data", strconv.Itoa(year)+".json")
		raw, err := os.ReadFile(file)
		if err != nil {
			t.Skipf("SerieX Payroll's tables are not here (%v)", err)
		}
		var pf struct {
			Federal struct {
				SSRate      json.Number `json:"ssRate"`
				SSWageBase  json.Number `json:"ssWageBase"`
				Medicare    json.Number `json:"medicareRate"`
				AddlRate    json.Number `json:"addlMedicareRate"`
				AddlThr     json.Number `json:"addlMedicareThreshold"`
				Line1gMFJ   json.Number `json:"line1gMfj"`
				Line1gOther json.Number `json:"line1gOther"`
				Standard    map[string][]struct {
					Over, Base, Rate json.Number
				} `json:"standard"`
				Checkbox map[string][]struct {
					Over, Base, Rate json.Number
				} `json:"checkbox"`
			} `json:"federal"`
		}
		dec := json.NewDecoder(bytes.NewReader(raw))
		dec.UseNumber()
		if err := dec.Decode(&pf); err != nil {
			t.Fatal(err)
		}
		tb, _ := tablesFor(year)
		num := func(n json.Number) int64 {
			// payroll writes 6.2, 184500.0 or 202154.5
			v, err := hundredths(json.Number(strings.TrimSuffix(n.String(), ".0")))
			if err != nil {
				t.Fatalf("%d: %v", year, err)
			}
			return v
		}
		f := pf.Federal
		pairs := []struct {
			name      string
			got, want int64
		}{
			{"ssRate", tb.ssRate.v, num(f.SSRate)}, {"ssWageBase", tb.ssWageBase.v, num(f.SSWageBase)},
			{"medicareRate", tb.medicareRate.v, num(f.Medicare)}, {"addlRate", tb.addlRate.v, num(f.AddlRate)},
			{"addlThreshold", tb.addlThreshold.v, num(f.AddlThr)},
			{"line1gMfj", tb.line1gMFJ, num(f.Line1gMFJ)}, {"line1gOther", tb.line1gOther, num(f.Line1gOther)},
		}
		for _, p := range pairs {
			if p.got != p.want {
				t.Errorf("%d %s: %d, payroll has %d", year, p.name, p.got, p.want)
			}
		}
		for name, mine := range map[string]map[string][]row{"standard": tb.standard, "checkbox": tb.checkbox} {
			theirs := f.Standard
			if name == "checkbox" {
				theirs = f.Checkbox
			}
			for _, st := range w4Statuses {
				if len(mine[st]) != len(theirs[st]) {
					t.Fatalf("%d %s %s: %d rows, payroll has %d", year, name, st, len(mine[st]), len(theirs[st]))
				}
				for i, r := range theirs[st] {
					want := row{num(r.Over), num(r.Base), num(r.Rate)}
					if mine[st][i] != want {
						t.Errorf("%d %s %s row %d: %+v, payroll has %+v", year, name, st, i+1, mine[st][i], want)
					}
				}
			}
		}
	}
}

func TestHundredths(t *testing.T) {
	good := map[string]int64{"0": 0, "12900": 1290000, "202154.5": 20215450, "94384.88": 9438488, "6.2": 620, "1.45": 145, "0.9": 90}
	for in, want := range good {
		if got, err := hundredths(json.Number(in)); err != nil || got != want {
			t.Errorf("hundredths(%s) = %d, %v; want %d", in, got, err, want)
		}
	}
	for _, in := range []string{"", "-5", "+5", "1.234", "1e5", "abc"} {
		if _, err := hundredths(json.Number(in)); err == nil {
			t.Errorf("hundredths(%q) accepted", in)
		}
	}
}

// checkRows catches a typo in a table: thresholds out of order, or a column C
// that doesn't follow from the row before.
func TestCheckRowsCatchesTypos(t *testing.T) {
	good := []row{{0, 0, 0}, {750000, 0, 1000}, {1990000, 124000, 1200}}
	if err := checkRows(good); err != nil {
		t.Fatalf("good rows refused: %v", err)
	}
	// the Step 2 checkbox tables print 108,937.50 as 108,938 and keep the exact column C
	half := []row{{0, 0, 0}, {6090000, 0, 2400}, {10893800, 1152900, 3200}}
	if err := checkRows(half); err != nil {
		t.Fatalf("half-dollar threshold refused: %v", err)
	}
	bad := [][]row{
		{{100, 0, 0}},
		{{0, 0, 0}, {750000, 0, 1000}, {750000, 0, 1200}},
		{{0, 0, 0}, {750000, 0, 1000}, {1990000, 124100, 1200}},
	}
	for i, rows := range bad {
		if err := checkRows(rows); err == nil {
			t.Errorf("bad rows %d accepted", i)
		}
	}
}

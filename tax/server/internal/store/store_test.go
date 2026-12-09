package store

// These tests work on real household files in a temporary folder and check
// the files themselves (headers, permissions, journal files, contents).

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"seriextax/internal/apperr"
)

var ctx = context.Background()

// newManager returns a manager on a new data folder, with the automatic
// backups off so the tests that count backups see only their own (the tests
// of the automatic backups use newAutoManager).
func newManager(t *testing.T) *Manager {
	t.Helper()
	m, err := NewManager(filepath.Join(t.TempDir(), "data"))
	if err != nil {
		t.Fatal(err)
	}
	m.SetAutoBackups(false)
	t.Cleanup(func() {
		m.Shutdown(time.Now().Add(30 * time.Second))
		m.CloseAll()
	})
	return m
}

// testClock is a clock the tests move from day to day.
type testClock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *testClock) now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.t
}

func (c *testClock) set(t time.Time) {
	c.mu.Lock()
	c.t = t
	c.mu.Unlock()
}

// newAutoManager returns a manager with the automatic backups on and its
// backup clock at start (local time).
func newAutoManager(t *testing.T, dir string, clock *testClock) *Manager {
	t.Helper()
	m, err := NewManager(dir)
	if err != nil {
		t.Fatal(err)
	}
	m.now = clock.now
	t.Cleanup(func() {
		m.Shutdown(time.Now().Add(30 * time.Second))
		m.CloseAll()
	})
	return m
}

// reasons lists the reasons of the backups of household id, newest first.
func reasons(t *testing.T, m *Manager, id string) []string {
	t.Helper()
	list, err := m.Backups(id)
	if err != nil {
		t.Fatal(err)
	}
	out := []string{}
	for _, b := range list {
		out = append(out, b.Reason)
	}
	return out
}

func create(t *testing.T, m *Manager, name string, year int, kind string) (string, *Household) {
	t.Helper()
	id, err := m.Create(ctx, name, year, kind)
	if err != nil {
		t.Fatalf("create %q: %v", name, err)
	}
	h, err := m.Open(id)
	if err != nil {
		t.Fatalf("open %s: %v", id, err)
	}
	return id, h
}

func perm(t *testing.T, path string) fs.FileMode {
	t.Helper()
	st, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	return st.Mode().Perm()
}

func wantPerm(t *testing.T, path string, want fs.FileMode) {
	t.Helper()
	if !checkPerms {
		return
	}
	if got := perm(t, path); got != want {
		t.Errorf("%s: permissions %o, want %o", filepath.Base(path), got, want)
	}
}

// wantErr checks that err is an *apperr.Error with this status, code and field.
func wantErr(t *testing.T, err error, status int, code, field string) *apperr.Error {
	t.Helper()
	e := apperr.As(err)
	if e == nil {
		t.Fatalf("want %d %s error, got %v", status, code, err)
	}
	if e.Status != status || e.Code != code || e.Field != field {
		t.Fatalf("want %d %s field %q, got %d %s field %q (%s)", status, code, field, e.Status, e.Code, e.Field, e.Message)
	}
	return e
}

func appID(t *testing.T, path string) uint32 {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(b) < 100 {
		t.Fatalf("%s is only %d bytes", path, len(b))
	}
	return binary.BigEndian.Uint32(b[68:72])
}

// dataFiles lists the names in the data folder (not the backups folder).
func dataFiles(t *testing.T, m *Manager) []string {
	t.Helper()
	entries, err := os.ReadDir(m.Dir())
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, e := range entries {
		if e.Name() != "backups" {
			out = append(out, e.Name())
		}
	}
	sort.Strings(out)
	return out
}

func openRaw(t *testing.T, path string) *sql.DB {
	t.Helper()
	db, err := sql.Open("sqlite", path+"?_pragma=busy_timeout(5000)")
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { db.Close() })
	return db
}

func TestCreateMarksFileAndKeepsItPrivate(t *testing.T) {
	m := newManager(t)
	wantPerm(t, m.Dir(), 0o700)
	id, h := create(t, m, "  Ferrante household ", 2026, KindReturn)
	if !regexp.MustCompile(`^[a-z][a-z0-9]{9}$`).MatchString(id) || !ValidID(id) {
		t.Fatalf("id %q is not a short random lowercase id", id)
	}
	path := m.Path(id)
	wantPerm(t, path, 0o600)
	if got := appID(t, path); got != ApplicationID {
		t.Fatalf("application id %#x, want %#x", got, ApplicationID)
	}
	var app, version, mode string
	h.DB().QueryRow(`SELECT value FROM meta WHERE key = 'app'`).Scan(&app)
	h.DB().QueryRow(`SELECT value FROM meta WHERE key = 'schema_version'`).Scan(&version)
	h.DB().QueryRow(`PRAGMA journal_mode`).Scan(&mode)
	if app != "SerieX Tax" || version != strconv.Itoa(SchemaVersion()) || mode != "wal" {
		t.Fatalf("meta app %q version %q journal %q", app, version, mode)
	}
	var fk int
	h.DB().QueryRow(`PRAGMA foreign_keys`).Scan(&fk)
	if fk != 1 {
		t.Fatal("foreign keys are off")
	}

	if _, err := h.PutSection(ctx, 0, "people", 0, json.RawMessage(`{"taxpayer":{"first":"Maria"}}`)); err != nil {
		t.Fatal(err)
	}
	// the write went to the write-ahead log, which must be as private as the file
	for _, p := range []string{path + "-wal", path + "-shm"} {
		if _, err := os.Stat(p); err != nil {
			t.Fatalf("%s: %v", filepath.Base(p), err)
		}
		wantPerm(t, p, 0o600)
	}
	if got := dataFiles(t, m); len(got) != 3 {
		t.Fatalf("data folder holds %v, want only the file and its two journal files", got)
	}

	s, err := h.Summary(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if s.ID != id || s.Name != "Ferrante household" || len(s.Years) != 1 || s.Years[0] != (YearKind{2026, "return"}) || s.SizeBytes <= 0 {
		t.Fatalf("summary %+v", s)
	}
	for _, ts := range []string{s.CreatedAt, s.UpdatedAt} {
		if _, err := time.Parse(time.RFC3339, ts); err != nil {
			t.Fatalf("timestamp %q: %v", ts, err)
		}
	}
}

func TestCreateRefusesBadInput(t *testing.T) {
	m := newManager(t)
	_, err := m.Create(ctx, "  ", 2026, KindReturn)
	wantErr(t, err, 400, "validation", "name")
	_, err = m.Create(ctx, strings.Repeat("x", 101), 2026, KindReturn)
	wantErr(t, err, 400, "validation", "name")
	_, err = m.Create(ctx, "Tab\tok but bell \a is not", 2026, KindReturn)
	wantErr(t, err, 400, "validation", "name")
	_, err = m.Create(ctx, "Okafor", 2026, "draft")
	wantErr(t, err, 400, "validation", "yearKind")
	_, err = m.Create(ctx, "Okafor", 1999, KindReturn)
	wantErr(t, err, 400, "validation", "year")
	if got := dataFiles(t, m); len(got) != 0 {
		t.Fatalf("a refused household left files: %v", got)
	}
}

func TestSectionRevs(t *testing.T) {
	m := newManager(t)
	_, h := create(t, m, "Okafor household", 2026, KindReturn)

	s, err := h.Section(ctx, 2026, "profile")
	if err != nil {
		t.Fatal(err)
	}
	if s.Rev != 0 || s.Data != nil || s.UpdatedAt != "" || s.Name != "profile" || s.Year != 2026 {
		t.Fatalf("never saved section: %+v", s)
	}
	b, _ := json.Marshal(s)
	if !strings.Contains(string(b), `"rev":0,"data":null`) {
		t.Fatalf("never saved section JSON: %s", b)
	}

	s1, err := h.PutSection(ctx, 2026, "profile", 0, json.RawMessage(`{ "filingStatus" : "mfj" }`))
	if err != nil {
		t.Fatal(err)
	}
	if s1.Rev <= 0 || string(s1.Data) != `{"filingStatus":"mfj"}` {
		t.Fatalf("first save: %+v", s1)
	}
	// a second window that also read rev 0 cannot overwrite it
	_, err = h.PutSection(ctx, 2026, "profile", 0, json.RawMessage(`{"filingStatus":"single"}`))
	wantErr(t, err, 409, "conflict", "rev")
	s2, err := h.PutSection(ctx, 2026, "profile", s1.Rev, json.RawMessage(`{"filingStatus":"mfs"}`))
	if err != nil {
		t.Fatal(err)
	}
	if s2.Rev <= s1.Rev {
		t.Fatalf("rev did not go up: %d then %d", s1.Rev, s2.Rev)
	}
	_, err = h.PutSection(ctx, 2026, "profile", s1.Rev, json.RawMessage(`{}`))
	wantErr(t, err, 409, "conflict", "rev")
	got, _ := h.Section(ctx, 2026, "profile")
	if got.Rev != s2.Rev || string(got.Data) != `{"filingStatus":"mfs"}` {
		t.Fatalf("stored %+v", got)
	}

	// household level (year 0) is separate from the year's sections
	hs, err := h.Section(ctx, 0, "profile")
	if err != nil || hs.Rev != 0 {
		t.Fatalf("household-level section: %+v %v", hs, err)
	}
	if _, err := h.PutSection(ctx, 0, "people", 0, json.RawMessage(`{"people":[]}`)); err != nil {
		t.Fatal(err)
	}
	// a year the household does not have
	_, err = h.PutSection(ctx, 2025, "profile", 0, json.RawMessage(`{}`))
	wantErr(t, err, 404, "not_found", "")
	_, err = h.Section(ctx, 2026, "../profile")
	wantErr(t, err, 400, "validation", "name")
}

func TestDocumentsAndScenarios(t *testing.T) {
	m := newManager(t)
	_, h := create(t, m, "Lee household", 2026, KindReturn)
	if _, err := h.AddYear(ctx, 2027, KindPlanning); err != nil {
		t.Fatal(err)
	}

	var docs []Document
	for i, kind := range []string{"w2", "1099-int", "w2"} {
		d, err := h.AddDocument(ctx, 2026, kind, fmt.Sprintf("Doc %d", i), "taxpayer", json.RawMessage(fmt.Sprintf(`{"n":%d}`, i)))
		if err != nil {
			t.Fatal(err)
		}
		if d.Sort != int64(i+1) || d.Rev <= 0 || d.Year != 2026 || d.Kind != kind {
			t.Fatalf("added %+v", d)
		}
		docs = append(docs, d)
	}
	// empty data is saved as an empty object
	empty, err := h.AddDocument(ctx, 2027, "w2", "", "", nil)
	if err != nil || string(empty.Data) != `{}` || empty.Sort != 1 {
		t.Fatalf("document without data: %+v %v", empty, err)
	}

	_, err = h.UpdateDocument(ctx, 2026, docs[1].ID, docs[1].Rev-1, nil, nil, nil, json.RawMessage(`{}`))
	wantErr(t, err, 409, "conflict", "rev")
	owner, sortTo := "spouse", int64(0)
	d, err := h.UpdateDocument(ctx, 2026, docs[1].ID, docs[1].Rev, nil, &owner, &sortTo, json.RawMessage(`{"box1": 125.5}`))
	if err != nil {
		t.Fatal(err)
	}
	if d.Label != "Doc 1" || d.Owner != "spouse" || d.Sort != 0 || string(d.Data) != `{"box1":125.5}` || d.Rev <= docs[2].Rev {
		t.Fatalf("updated %+v", d)
	}
	_, err = h.UpdateDocument(ctx, 2026, docs[1].ID, d.Rev, nil, nil, nil, nil)
	wantErr(t, err, 400, "invalid", "data")
	// a sort position beyond what a browser keeps exactly is refused, so "the
	// end of the list" (the largest position plus one) can never overflow
	tooFar := int64(MaxSort + 1)
	_, err = h.UpdateDocument(ctx, 2026, docs[1].ID, d.Rev, nil, nil, &tooFar, json.RawMessage(`{}`))
	wantErr(t, err, 400, "validation", "sort")
	_, err = h.UpdateScenario(ctx, 2026, 1, 1, nil, &tooFar, json.RawMessage(`{}`))
	wantErr(t, err, 400, "validation", "sort")

	list, err := h.Documents(ctx, 2026)
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 3 || list[0].ID != docs[1].ID || list[1].ID != docs[0].ID || list[2].ID != docs[2].ID {
		t.Fatalf("sort order: %+v", list)
	}
	// a document is only reachable through its own year
	_, err = h.Document(ctx, 2027, docs[0].ID)
	wantErr(t, err, 404, "not_found", "")

	if err := h.DeleteDocument(ctx, 2026, docs[2].ID); err != nil {
		t.Fatal(err)
	}
	wantErr(t, h.DeleteDocument(ctx, 2026, docs[2].ID), 404, "not_found", "")
	_, err = h.Document(ctx, 2026, docs[2].ID)
	wantErr(t, err, 404, "not_found", "")
	// ids are never reused, so a window holding the deleted document cannot
	// save over a new one
	again, err := h.AddDocument(ctx, 2026, "w2", "", "", nil)
	if err != nil {
		t.Fatal(err)
	}
	if again.ID <= docs[2].ID {
		t.Fatalf("id %d reused after deleting %d", again.ID, docs[2].ID)
	}

	sc, err := h.AddScenario(ctx, 2026, "Max savings", json.RawMessage(`{"strategies":[]}`))
	if err != nil {
		t.Fatal(err)
	}
	sc2, err := h.AddScenario(ctx, 2026, "Bunching", nil)
	if err != nil || sc2.Sort != 2 || string(sc2.Data) != `{}` {
		t.Fatalf("second scenario %+v %v", sc2, err)
	}
	_, err = h.AddScenario(ctx, 2026, " ", nil)
	wantErr(t, err, 400, "validation", "name")
	_, err = h.UpdateScenario(ctx, 2026, sc.ID, sc.Rev+1000, nil, nil, json.RawMessage(`{}`))
	wantErr(t, err, 409, "conflict", "rev")
	newName := "Max savings 2"
	sc3, err := h.UpdateScenario(ctx, 2026, sc.ID, sc.Rev, &newName, nil, json.RawMessage(`{"notes":"x"}`))
	if err != nil || sc3.Name != newName || sc3.Sort != 1 || sc3.Rev <= sc2.Rev {
		t.Fatalf("updated scenario %+v %v", sc3, err)
	}
	if err := h.DeleteScenario(ctx, 2026, sc2.ID); err != nil {
		t.Fatal(err)
	}
	wantErr(t, h.DeleteScenario(ctx, 2026, sc2.ID), 404, "not_found", "")

	b, err := h.Bundle(ctx, 2026)
	if err != nil {
		t.Fatal(err)
	}
	if b.Year.Year != 2026 || len(b.Documents) != 3 || len(b.Scenarios) != 1 || b.Sections == nil {
		t.Fatalf("bundle %+v", b)
	}
	_, err = h.Bundle(ctx, 2024)
	wantErr(t, err, 404, "not_found", "")
	// every rev handed out is different
	seen := map[int64]bool{}
	for _, d := range append(b.Documents, empty) {
		if seen[d.Rev] {
			t.Fatalf("rev %d used twice", d.Rev)
		}
		seen[d.Rev] = true
	}
}

type fieldErr struct{ field, msg string }

func (e fieldErr) Error() string           { return e.msg }
func (e fieldErr) ValidationField() string { return e.field }

// testValidator refuses bodies that hold "bad" the way internal/model does.
type testValidator struct{}

func (testValidator) Section(year int, name string, data json.RawMessage) error {
	if name == "unknown" {
		return errors.New("SerieX Tax has no section named unknown.")
	}
	if bytes.Contains(data, []byte(`"bad"`)) {
		return fieldErr{"profile.filingStatus", "Choose a filing status."}
	}
	return nil
}

func (testValidator) Document(year int, kind string, data json.RawMessage) error {
	if bytes.Contains(data, []byte(`"bad"`)) {
		return fmt.Errorf("W-2 from Acme: %w", fieldErr{"w2.box1", "Box 1 must be an amount."})
	}
	return nil
}

func (testValidator) Scenario(year int, data json.RawMessage) error {
	if bytes.Contains(data, []byte(`"bad"`)) {
		return fieldErr{"strategies.0.type", "Unknown strategy."}
	}
	return nil
}

func TestBodiesAndValidator(t *testing.T) {
	m := newManager(t)
	_, h := create(t, m, "Patel household", 2026, KindReturn)

	for _, data := range []string{`[1,2]`, `"text"`, `null`, `12`, `{"a":`, ``, `   `} {
		_, err := h.PutSection(ctx, 2026, "profile", 0, json.RawMessage(data))
		wantErr(t, err, 400, "invalid", "data")
	}
	big := `{"x":"` + strings.Repeat("a", MaxDocumentBytes) + `"}`
	_, err := h.AddDocument(ctx, 2026, "w2", "", "", json.RawMessage(big))
	wantErr(t, err, 400, "invalid", "data")
	// sections may be larger than documents
	if _, err := h.PutSection(ctx, 2026, "itemized", 0, json.RawMessage(big)); err != nil {
		t.Fatalf("2 MB section refused: %v", err)
	}
	huge := `{"x":"` + strings.Repeat("a", MaxSectionBytes) + `"}`
	_, err = h.PutSection(ctx, 2026, "business", 0, json.RawMessage(huge))
	wantErr(t, err, 400, "invalid", "data")
	_, err = h.AddScenario(ctx, 2026, "Huge", json.RawMessage(huge))
	wantErr(t, err, 400, "invalid", "data")

	_, err = h.AddDocument(ctx, 2026, "", "", "", nil)
	wantErr(t, err, 400, "validation", "kind")
	_, err = h.AddDocument(ctx, 2026, "w2/../x", "", "", nil)
	wantErr(t, err, 400, "validation", "kind")
	_, err = h.AddDocument(ctx, 2026, "w2", strings.Repeat("é", 201), "", nil)
	wantErr(t, err, 400, "validation", "label")
	_, err = h.AddDocument(ctx, 2026, "w2", "", "line\nbreak", nil)
	wantErr(t, err, 400, "validation", "owner")

	m.SetValidator(testValidator{})
	_, err = h.PutSection(ctx, 2026, "profile", 0, json.RawMessage(`{"filingStatus":"bad"}`))
	e := wantErr(t, err, 400, "invalid", "profile.filingStatus")
	if e.Message != "Choose a filing status." {
		t.Fatalf("message %q", e.Message)
	}
	_, err = h.PutSection(ctx, 0, "unknown", 0, json.RawMessage(`{}`))
	wantErr(t, err, 400, "invalid", "")
	_, err = h.AddDocument(ctx, 2026, "w2", "Acme", "", json.RawMessage(`{"box1":"bad"}`))
	e = wantErr(t, err, 400, "invalid", "w2.box1")
	if e.Message != "W-2 from Acme: Box 1 must be an amount." {
		t.Fatalf("message %q", e.Message)
	}
	d, err := h.AddDocument(ctx, 2026, "w2", "Acme", "", json.RawMessage(`{"box1":1000}`))
	if err != nil {
		t.Fatal(err)
	}
	_, err = h.UpdateDocument(ctx, 2026, d.ID, d.Rev, nil, nil, nil, json.RawMessage(`{"box1":"bad"}`))
	wantErr(t, err, 400, "invalid", "w2.box1")
	_, err = h.AddScenario(ctx, 2026, "Plan", json.RawMessage(`{"strategies":[{"type":"bad"}]}`))
	wantErr(t, err, 400, "invalid", "strategies.0.type")
	// a refused body changes nothing
	if s, _ := h.Section(ctx, 2026, "profile"); s.Rev != 0 {
		t.Fatalf("refused section was saved: %+v", s)
	}
	m.SetValidator(nil)
	if _, err := h.PutSection(ctx, 2026, "profile", 0, json.RawMessage(`{"filingStatus":"bad"}`)); err != nil {
		t.Fatalf("default validator refused an object: %v", err)
	}
}

func TestYears(t *testing.T) {
	m := newManager(t)
	_, h := create(t, m, "Garcia household", 2025, KindReturn)
	y, err := h.AddYear(ctx, 2026, KindReturn)
	if err != nil || y.Year != 2026 || y.Kind != "return" || y.Status != "" {
		t.Fatalf("add year: %+v %v", y, err)
	}
	_, err = h.AddYear(ctx, 2026, KindPlanning)
	wantErr(t, err, 409, "conflict", "")
	_, err = h.AddYear(ctx, 2027, "maybe")
	wantErr(t, err, 400, "validation", "kind")
	// last year's key numbers only, filed elsewhere
	prior, err := h.AddYear(ctx, 2024, KindPrior)
	if err != nil || prior.Kind != "prior" {
		t.Fatalf("add a prior year: %+v %v", prior, err)
	}
	if _, err := h.PutSection(ctx, 2024, "prior", 0, json.RawMessage(`{"agi":15000000}`)); err != nil {
		t.Fatal(err)
	}
	ret := KindReturn
	if y, err := h.UpdateYear(ctx, 2024, &ret, nil); err != nil || y.Kind != "return" {
		t.Fatalf("prior year to return: %+v %v", y, err)
	}
	priorKind := KindPrior
	if y, err := h.UpdateYear(ctx, 2024, &priorKind, nil); err != nil || y.Kind != "prior" {
		t.Fatalf("back to prior: %+v %v", y, err)
	}
	if s, _ := h.Summary(ctx); len(s.Years) != 3 || s.Years[0] != (YearKind{2024, "prior"}) {
		t.Fatalf("summary years %+v", s.Years)
	}
	if err := h.DeleteYear(ctx, 2024); err != nil {
		t.Fatal(err)
	}

	planning, status := KindPlanning, " printed draft "
	y, err = h.UpdateYear(ctx, 2026, &planning, &status)
	if err != nil || y.Kind != "planning" || y.Status != "printed draft" {
		t.Fatalf("update year: %+v %v", y, err)
	}
	_, err = h.UpdateYear(ctx, 2030, nil, &status)
	wantErr(t, err, 404, "not_found", "")
	long := strings.Repeat("s", 101)
	_, err = h.UpdateYear(ctx, 2026, nil, &long)
	wantErr(t, err, 400, "validation", "status")

	for _, year := range []int{2025, 2026} {
		if _, err := h.PutSection(ctx, year, "profile", 0, json.RawMessage(`{}`)); err != nil {
			t.Fatal(err)
		}
		if _, err := h.AddDocument(ctx, year, "w2", "", "", nil); err != nil {
			t.Fatal(err)
		}
		if _, err := h.AddScenario(ctx, year, "Plan", nil); err != nil {
			t.Fatal(err)
		}
	}
	if err := h.DeleteYear(ctx, 2026); err != nil {
		t.Fatal(err)
	}
	for _, table := range []string{"sections", "documents", "scenarios"} {
		var left, kept int
		h.DB().QueryRow(`SELECT COUNT(*) FROM ` + table + ` WHERE year = 2026`).Scan(&left)
		h.DB().QueryRow(`SELECT COUNT(*) FROM ` + table + ` WHERE year = 2025`).Scan(&kept)
		if left != 0 || kept != 1 {
			t.Fatalf("%s after removing 2026: %d left in 2026, %d in 2025", table, left, kept)
		}
	}
	wantErr(t, h.DeleteYear(ctx, 2026), 404, "not_found", "")
	wantErr(t, h.DeleteYear(ctx, 2025), 409, "conflict", "")
	ys, _ := h.Years(ctx)
	if len(ys) != 1 || ys[0].Year != 2025 {
		t.Fatalf("years %+v", ys)
	}
}

func TestListDoesNotKeepFilesOpen(t *testing.T) {
	m := newManager(t)
	a, ha := create(t, m, "Alpha household", 2026, KindReturn)
	b, _ := create(t, m, "Beta household", 2025, KindReturn)
	c, hc := create(t, m, "Gamma household", 2027, KindPlanning)
	// fixed change times give a known order
	for id, at := range map[*Household]string{ha: "2026-10-01T10:00:00.000Z", hc: "2026-10-03T10:00:00.000Z"} {
		id.DB().Exec(`UPDATE household SET updated_at = ?`, at)
	}
	hb, _ := m.Open(b)
	hb.DB().Exec(`UPDATE household SET updated_at = '2026-10-02T10:00:00.000Z'`)
	m.CloseAll()

	// files that are not households, temporary files and odd names; a file
	// that cannot be read is sorted by the time of the file
	junk := filepath.Join(m.Dir(), "junk.sxt")
	os.WriteFile(junk, []byte("not a database at all, just some text to fill 100 bytes......................................."), 0o600)
	past := time.Date(2026, 9, 1, 12, 0, 0, 0, time.UTC)
	os.Chtimes(junk, past, past)
	os.WriteFile(filepath.Join(m.Dir(), ".sxt-copy-123.tmp"), []byte("x"), 0o600)
	os.WriteFile(filepath.Join(m.Dir(), "Bad Name.sxt"), []byte("x"), 0o600)
	os.WriteFile(filepath.Join(m.Dir(), "notes.txt"), []byte("x"), 0o600)

	list, err := m.List(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, s := range list {
		ids = append(ids, s.ID)
	}
	if want := []string{c, b, a, "junk"}; strings.Join(ids, ",") != strings.Join(want, ",") {
		t.Fatalf("order %v, want %v", ids, want)
	}
	if list[0].Name != "Gamma household" || list[0].Years[0] != (YearKind{2027, "planning"}) || list[0].SizeBytes <= 0 || list[0].Error != "" {
		t.Fatalf("first %+v", list[0])
	}
	if list[3].Error == "" || list[3].Name != "junk" || list[3].Years == nil || list[3].UpdatedAt != "2026-09-01T12:00:00.000Z" {
		t.Fatalf("unreadable file %+v", list[3])
	}
	for _, id := range []string{a, b, c} {
		if m.IsOpen(id) {
			t.Fatalf("listing opened %s", id)
		}
	}
	// a remembered summary is used again until the file changes
	h, _ := m.Open(a)
	if _, err := h.PutSection(ctx, 2026, "profile", 0, json.RawMessage(`{}`)); err != nil {
		t.Fatal(err)
	}
	list, _ = m.List(ctx)
	if list[0].ID != a {
		t.Fatalf("changed household is not first: %+v", list[0])
	}
	m.CloseAll()
	h2, _ := m.Open(b)
	h2.DB().Exec(`UPDATE household SET name = 'Beta renamed', updated_at = '2026-12-31T00:00:00.000Z'`)
	m.CloseAll()
	list, _ = m.List(ctx)
	if list[0].ID != b || list[0].Name != "Beta renamed" {
		t.Fatalf("file changed while closed: %+v", list[0])
	}

	// a household saved by a newer version is listed with an explanation
	h3, _ := m.Open(c)
	h3.DB().Exec(`UPDATE meta SET value = '99' WHERE key = 'schema_version'`)
	m.CloseAll()
	list, _ = m.List(ctx)
	for _, s := range list {
		if s.ID == c && !strings.Contains(s.Error, "newer SerieX Tax") {
			t.Fatalf("newer file: %+v", s)
		}
	}
	if _, err := m.Open(c); !errors.Is(err, ErrNewerVersion) {
		t.Fatalf("open newer file: %v", err)
	}
}

func TestOpenLeavesForeignFilesAlone(t *testing.T) {
	m := newManager(t)
	path := filepath.Join(m.Dir(), "other.sxt")
	db := openRaw(t, path)
	if _, err := db.Exec(`CREATE TABLE t(x); INSERT INTO t VALUES (1)`); err != nil {
		t.Fatal(err)
	}
	db.Close()
	before, _ := os.ReadFile(path)
	if _, err := m.Open("other"); !errors.Is(err, ErrNotHousehold) {
		t.Fatalf("open foreign file: %v", err)
	}
	after, _ := os.ReadFile(path)
	if !bytes.Equal(before, after) {
		t.Fatal("opening changed a file that is not a household")
	}
	if _, err := os.Stat(path + "-wal"); err == nil {
		t.Fatal("opening put a foreign file into write-ahead log mode")
	}
	for _, id := range []string{"../x", "", "UPPER", "a/b", "-x", strings.Repeat("a", 65)} {
		if _, err := m.Open(id); !errors.Is(err, fs.ErrNotExist) {
			t.Fatalf("open %q: %v", id, err)
		}
	}
	if _, err := m.Open("missing"); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("open missing: %v", err)
	}
	if _, err := os.Stat(m.Path("missing")); err == nil {
		t.Fatal("opening a missing household created a file")
	}
}

func fillSample(t *testing.T, h *Household) {
	t.Helper()
	if _, err := h.PutSection(ctx, 0, "people", 0, json.RawMessage(`{"taxpayer":{"ssn":"123-45-6789"}}`)); err != nil {
		t.Fatal(err)
	}
	if _, err := h.PutSection(ctx, 2026, "profile", 0, json.RawMessage(`{"filingStatus":"mfj"}`)); err != nil {
		t.Fatal(err)
	}
	if _, err := h.AddDocument(ctx, 2026, "w2", "Brightline Logistics", "taxpayer", json.RawMessage(`{"box1":85000}`)); err != nil {
		t.Fatal(err)
	}
	if _, err := h.AddScenario(ctx, 2026, "Max savings", json.RawMessage(`{"strategies":[]}`)); err != nil {
		t.Fatal(err)
	}
}

// contents is everything a user entered in a household, for comparisons.
func contents(t *testing.T, m *Manager, id string) string {
	t.Helper()
	h, err := m.Open(id)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	ys, _ := h.Years(ctx)
	for _, y := range ys {
		b, err := h.Bundle(ctx, y.Year)
		if err != nil {
			t.Fatal(err)
		}
		for _, s := range b.Sections {
			out = append(out, fmt.Sprintf("section %d %s %s", y.Year, s.Name, s.Data))
		}
		for _, d := range b.Documents {
			out = append(out, fmt.Sprintf("document %d %d %s %s %s %s", y.Year, d.ID, d.Kind, d.Label, d.Owner, d.Data))
		}
		for _, s := range b.Scenarios {
			out = append(out, fmt.Sprintf("scenario %d %d %s %s", y.Year, s.ID, s.Name, s.Data))
		}
	}
	people, _ := h.Section(ctx, 0, "people")
	out = append(out, "people "+string(people.Data))
	sort.Strings(out)
	return strings.Join(out, "\n")
}

func fileUID(t *testing.T, m *Manager, id string) string {
	t.Helper()
	h, err := m.Open(id)
	if err != nil {
		t.Fatal(err)
	}
	var uid string
	h.DB().QueryRow(`SELECT value FROM meta WHERE key = 'file_uid'`).Scan(&uid)
	return uid
}

func TestCopy(t *testing.T) {
	m := newManager(t)
	id, h := create(t, m, "Ferrante household", 2026, KindReturn)
	fillSample(t, h)
	before := contents(t, m, id)

	cid, err := m.Copy(ctx, id, "Ferrante household (what if)")
	if err != nil {
		t.Fatal(err)
	}
	if cid == id || !m.Exists(cid) {
		t.Fatalf("copy id %q", cid)
	}
	wantPerm(t, m.Path(cid), 0o600)
	if got := contents(t, m, cid); got != before {
		t.Fatalf("copy differs:\n%s\nwant\n%s", got, before)
	}
	ch, _ := m.Open(cid)
	if n, _ := ch.Name(ctx); n != "Ferrante household (what if)" {
		t.Fatalf("copy name %q", n)
	}
	if n, _ := h.Name(ctx); n != "Ferrante household" {
		t.Fatalf("original renamed to %q", n)
	}
	if fileUID(t, m, cid) == fileUID(t, m, id) || fileUID(t, m, cid) == "" {
		t.Fatal("the copy kept the file identity of the original")
	}
	if got := appID(t, m.Path(cid)); got != ApplicationID {
		t.Fatalf("copy application id %#x", got)
	}
	_, err = m.Copy(ctx, "missing", "x")
	wantErr(t, err, 404, "not_found", "")
	_, err = m.Copy(ctx, id, "")
	wantErr(t, err, 400, "validation", "name")
	for _, n := range dataFiles(t, m) {
		if strings.HasSuffix(n, ".tmp") {
			t.Fatalf("temporary file left: %s", n)
		}
	}
}

// download returns the bytes of a downloaded copy of household id.
func download(t *testing.T, m *Manager, id string) []byte {
	t.Helper()
	f, name, done, err := m.DownloadCopy(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	if name == "" {
		t.Fatal("no household name for the download")
	}
	wantPerm(t, f.Name(), 0o600)
	b, err := io.ReadAll(f)
	done()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(f.Name()); !errors.Is(err, fs.ErrNotExist) {
		t.Fatal("the temporary copy was not removed")
	}
	return b
}

func restore(m *Manager, data []byte, name string) (string, error) {
	u, err := m.Receive(ctx, bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return "", err
	}
	return m.Install(ctx, u, name)
}

// alter writes a downloaded copy to a file, changes it with SQL and returns its bytes.
func alter(t *testing.T, data []byte, stmts ...string) []byte {
	t.Helper()
	p := filepath.Join(t.TempDir(), "altered.sxt")
	if err := os.WriteFile(p, data, 0o600); err != nil {
		t.Fatal(err)
	}
	db := openRaw(t, p)
	for _, s := range stmts {
		if _, err := db.Exec(s); err != nil {
			t.Fatalf("%s: %v", s, err)
		}
	}
	db.Close()
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestDownloadAndRestore(t *testing.T) {
	m := newManager(t)
	id, h := create(t, m, "Ferrante household", 2026, KindReturn)
	fillSample(t, h)
	// changes still in the write-ahead log are in the download
	if _, err := h.AddDocument(ctx, 2026, "1099-int", "Harbor Bank", "joint", json.RawMessage(`{"box1":12.5}`)); err != nil {
		t.Fatal(err)
	}
	want := contents(t, m, id)
	data := download(t, m, id)
	if !bytes.HasPrefix(data, []byte("SQLite format 3\x00")) || binary.BigEndian.Uint32(data[68:72]) != ApplicationID {
		t.Fatal("the download is not a household file")
	}

	rid, err := restore(m, data, "")
	if err != nil {
		t.Fatal(err)
	}
	if rid == id {
		t.Fatal("restore replaced the household it was made from")
	}
	if got := contents(t, m, rid); got != want {
		t.Fatalf("restored household differs:\n%s\nwant\n%s", got, want)
	}
	if got := contents(t, m, id); got != want {
		t.Fatal("the original changed")
	}
	rh, _ := m.Open(rid)
	if n, _ := rh.Name(ctx); n != "Ferrante household" {
		t.Fatalf("restored name %q", n)
	}
	if fileUID(t, m, rid) == fileUID(t, m, id) {
		t.Fatal("the restored household kept the file identity")
	}
	wantPerm(t, m.Path(rid), 0o600)
	rid2, err := restore(m, data, "Ferrante 2026-10-30")
	if err != nil {
		t.Fatal(err)
	}
	rh2, _ := m.Open(rid2)
	if n, _ := rh2.Name(ctx); n != "Ferrante 2026-10-30" || rid2 == rid {
		t.Fatalf("restore with a name: %q %s", n, rid2)
	}

	// an index SerieX Tax does not make is removed on restore
	withIndex := alter(t, data, `CREATE INDEX ix_extra ON documents(label)`)
	rid3, err := restore(m, withIndex, "")
	if err != nil {
		t.Fatal(err)
	}
	h3, _ := m.Open(rid3)
	var n int
	h3.DB().QueryRow(`SELECT COUNT(*) FROM sqlite_master WHERE name = 'ix_extra'`).Scan(&n)
	if n != 0 {
		t.Fatal("unknown index kept")
	}

	plain := filepath.Join(t.TempDir(), "plain.db")
	db := openRaw(t, plain)
	db.Exec(`CREATE TABLE company(id INTEGER PRIMARY KEY, name TEXT); INSERT INTO company VALUES(1, 'Harborview')`)
	db.Close()
	plainBytes, _ := os.ReadFile(plain)
	marked := filepath.Join(t.TempDir(), "marked.db")
	db = openRaw(t, marked)
	db.Exec(fmt.Sprintf(`PRAGMA application_id = %d; CREATE TABLE meta(key TEXT PRIMARY KEY, value TEXT)`, ApplicationID))
	db.Close()
	markedBytes, _ := os.ReadFile(marked)

	refusals := []struct {
		name   string
		data   []byte
		status int
		text   string
	}{
		{"text file", []byte("Dear IRS, this is not a database. " + strings.Repeat(".", 100)), 400, "not a SerieX Tax household file"},
		{"empty upload", nil, 400, "empty"},
		{"other SQLite file (SerieX Books)", plainBytes, 400, "not a SerieX Tax household file"},
		{"application id without the household tables", markedBytes, 400, "not a SerieX Tax household file"},
		{"trigger", alter(t, data, `CREATE TRIGGER t AFTER INSERT ON documents BEGIN DELETE FROM documents; END`), 400, "trigger"},
		{"view", alter(t, data, `CREATE VIEW v AS SELECT * FROM documents`), 400, "view"},
		{"newer version", alter(t, data, `UPDATE meta SET value = '99' WHERE key = 'schema_version'`), 400, "newer version"},
		{"missing table", alter(t, data, `DROP TABLE scenarios`), 400, "table scenarios is missing"},
		{"missing household row", alter(t, data, `DELETE FROM household`), 400, "household is missing"},
		{"damaged body", alter(t, data, `UPDATE documents SET data = '{"box1":' WHERE kind = 'w2'`), 400, "not readable"},
		{"document of a missing year", alter(t, data, `PRAGMA foreign_keys = OFF`, `INSERT INTO documents(year, kind, rev, data, created_at, updated_at) VALUES(2019, 'w2', 1, '{}', '', '')`), 400, "tax year it does not have"},
		{"cut off", data[:4096], 400, ""},
	}
	for _, r := range refusals {
		_, err := restore(m, r.data, "")
		e := apperr.As(err)
		if e == nil || e.Status != r.status || e.Field != "file" || !strings.Contains(e.Message, r.text) {
			t.Errorf("%s: got %v", r.name, err)
		}
	}
	for _, n := range dataFiles(t, m) {
		if strings.HasSuffix(n, ".tmp") {
			t.Fatalf("temporary file left: %s", n)
		}
	}
	list, _ := m.List(ctx)
	if len(list) != 4 {
		t.Fatalf("%d households after the refusals, want 4", len(list))
	}

	// too large
	big := io.MultiReader(bytes.NewReader(data), &zeros{n: MaxUploadBytes})
	_, err = m.Receive(ctx, big, -1)
	wantErr(t, err, http.StatusRequestEntityTooLarge, "validation", "")
}

// zeros reads n zero bytes.
type zeros struct{ n int64 }

func (z *zeros) Read(p []byte) (int, error) {
	if z.n <= 0 {
		return 0, io.EOF
	}
	if int64(len(p)) > z.n {
		p = p[:z.n]
	}
	clear(p)
	z.n -= int64(len(p))
	return len(p), nil
}

func TestBackups(t *testing.T) {
	m := newManager(t)
	id, h := create(t, m, "Ferrante household", 2026, KindReturn)
	fillSample(t, h)
	saved := contents(t, m, id)

	b, err := m.BackUp(ctx, id, ReasonManual)
	if err != nil {
		t.Fatal(err)
	}
	if !regexp.MustCompile(`^\d{8}-\d{6}-manual$`).MatchString(b.ID) || b.Reason != "manual" || b.SizeBytes <= 0 {
		t.Fatalf("backup %+v", b)
	}
	if _, err := time.Parse(time.RFC3339, b.CreatedAt); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(m.Dir(), "backups", id, id+"_"+b.ID+".sxt")
	wantPerm(t, path, 0o600)
	wantPerm(t, filepath.Join(m.Dir(), "backups", id), 0o700)
	wantPerm(t, filepath.Join(m.Dir(), "backups"), 0o700)
	if appID(t, path) != ApplicationID {
		t.Fatal("backup is not a household file")
	}
	list, _ := m.Backups(id)
	if len(list) != 1 || list[0] != b {
		t.Fatalf("list %+v, want %+v", list, b)
	}

	// changes after the backup, and a window that keeps a rev from before the restore
	people, _ := h.Section(ctx, 0, "people")
	changed, err := h.PutSection(ctx, 0, "people", people.Rev, json.RawMessage(`{"taxpayer":{"ssn":"987-65-4321"}}`))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := h.AddDocument(ctx, 2026, "1098", "Mortgage", "", nil); err != nil {
		t.Fatal(err)
	}
	afterChange := contents(t, m, id)
	seqBefore, _ := h.RevSeq(ctx)
	uidBefore := fileUID(t, m, id)

	if err := m.RestoreBackup(ctx, id, b.ID); err != nil {
		t.Fatal(err)
	}
	if got := contents(t, m, id); got != saved {
		t.Fatalf("restored data:\n%s\nwant\n%s", got, saved)
	}
	if fileUID(t, m, id) == uidBefore {
		t.Fatal("the restored file kept the file identity")
	}
	list, _ = m.Backups(id)
	if len(list) != 2 || list[0].Reason != "before restore" || list[1] != b {
		t.Fatalf("backups after the restore: %+v", list)
	}
	// the safety backup holds the data from just before the restore
	safety := m.backupPath(id, list[0].ID)
	sb, _ := os.ReadFile(safety)
	sid, err := restore(m, sb, "")
	if err != nil {
		t.Fatal(err)
	}
	if got := contents(t, m, sid); got != afterChange {
		t.Fatalf("safety backup:\n%s\nwant\n%s", got, afterChange)
	}
	// revs continue above every rev handed out before the restore
	h, _ = m.Open(id)
	if seq, _ := h.RevSeq(ctx); seq <= seqBefore {
		t.Fatalf("rev counter %d after the restore, %d before", seq, seqBefore)
	}
	cur, _ := h.Section(ctx, 0, "people")
	if cur.Rev >= changed.Rev {
		t.Fatalf("restored section rev %d not older than the replaced one %d", cur.Rev, changed.Rev)
	}
	_, err = h.PutSection(ctx, 0, "people", changed.Rev, json.RawMessage(`{}`))
	wantErr(t, err, 409, "conflict", "rev")
	next, err := h.PutSection(ctx, 0, "people", cur.Rev, json.RawMessage(`{"taxpayer":{}}`))
	if err != nil || next.Rev <= seqBefore {
		t.Fatalf("save after restore: %+v %v", next, err)
	}

	wantErr(t, m.RestoreBackup(ctx, id, "20990101-000000-manual"), 404, "not_found", "")
	wantErr(t, m.RestoreBackup(ctx, id, "../../x"), 404, "not_found", "")
	wantErr(t, m.RestoreBackup(ctx, "missing", b.ID), 404, "not_found", "")
	_, err = m.BackUp(ctx, "missing", ReasonManual)
	wantErr(t, err, 404, "not_found", "")

	// a damaged backup is refused and nothing changes
	bad := m.backupPath(id, "20200101-000000-manual")
	os.WriteFile(bad, []byte("SQLite format 3\x00 and then garbage"+strings.Repeat("x", 200)), 0o600)
	err = m.RestoreBackup(ctx, id, "20200101-000000-manual")
	wantErr(t, err, 400, "validation", "file")
	os.Remove(bad)
}

func TestRestoreBackupAsNewHousehold(t *testing.T) {
	m := newManager(t)
	id, h := create(t, m, "Ferrante household", 2026, KindReturn)
	fillSample(t, h)
	saved := contents(t, m, id)
	b, err := m.BackUp(ctx, id, ReasonManual)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := h.AddDocument(ctx, 2026, "1098", "Mortgage", "", nil); err != nil {
		t.Fatal(err)
	}
	current := contents(t, m, id)

	nid, err := m.RestoreBackupAsNew(ctx, id, b.ID, "")
	if err != nil {
		t.Fatal(err)
	}
	if nid == id || contents(t, m, nid) != saved {
		t.Fatal("the new household does not hold the backup")
	}
	if contents(t, m, id) != current {
		t.Fatal("restoring as a new household changed the household")
	}
	nh, _ := m.Open(nid)
	when, _, _, _ := parseBackupID(b.ID)
	if n, _ := nh.Name(ctx); n != "Ferrante household "+when.Local().Format("2006-01-02") {
		t.Fatalf("default name %q", n)
	}
	if fileUID(t, m, nid) == fileUID(t, m, id) {
		t.Fatal("the new household kept the file identity")
	}
	if list, _ := m.Backups(id); len(list) != 1 {
		t.Fatalf("restoring as new made a safety backup: %+v", list)
	}

	// the backups of a deleted household can still be restored as a new household
	if err := m.Delete(id); err != nil {
		t.Fatal(err)
	}
	if !m.HasBackups(id) || m.HasBackups(nid) || m.HasBackups("../x") {
		t.Fatal("HasBackups")
	}
	again, err := m.RestoreBackupAsNew(ctx, id, b.ID, "Ferrantes again")
	if err != nil {
		t.Fatal(err)
	}
	ah, _ := m.Open(again)
	if n, _ := ah.Name(ctx); n != "Ferrantes again" || contents(t, m, again) != saved {
		t.Fatalf("restore after delete: %q", n)
	}
	_, err = m.RestoreBackupAsNew(ctx, id, "20990101-000000-manual", "")
	wantErr(t, err, 404, "not_found", "")
	_, err = m.RestoreBackupAsNew(ctx, "../etc", b.ID, "")
	wantErr(t, err, 404, "not_found", "")
	wantErr(t, m.RestoreBackup(ctx, id, b.ID), 404, "not_found", "")
}

func TestOnlyTheNewestAutomaticBackupsAreKept(t *testing.T) {
	m := newManager(t)
	id, h := create(t, m, "Busy household", 2026, KindReturn)
	fillSample(t, h)
	clock := &testClock{t: time.Date(2026, 10, 1, 9, 0, 0, 0, time.Local)}
	m.now = clock.now
	// a month of work: each day an automatic backup, and now and then a manual one
	var auto, manual []Backup
	for day := 0; day < KeepAutomatic+4; day++ {
		clock.set(time.Date(2026, 10, 1+day, 9, 0, 0, 0, time.Local))
		reason := ReasonDaily
		if day%3 == 2 {
			reason = ReasonOnClose
		}
		b, err := m.BackUp(ctx, id, reason)
		if err != nil {
			t.Fatal(err)
		}
		auto = append(auto, b)
		if day%2 == 0 {
			clock.set(time.Date(2026, 10, 1+day, 17, 0, 0, 0, time.Local))
			b, err := m.BackUp(ctx, id, ReasonManual)
			if err != nil {
				t.Fatal(err)
			}
			manual = append(manual, b)
		}
	}
	list, _ := m.Backups(id)
	var keptAuto, keptManual []Backup
	for _, b := range list {
		if automatic(b.Reason) {
			keptAuto = append(keptAuto, b)
		} else {
			keptManual = append(keptManual, b)
		}
	}
	if len(keptAuto) != KeepAutomatic || keptAuto[0] != auto[len(auto)-1] || keptAuto[KeepAutomatic-1] != auto[len(auto)-KeepAutomatic] {
		t.Fatalf("kept %d automatic backups (%v), want the newest %d", len(keptAuto), keptAuto, KeepAutomatic)
	}
	for _, b := range auto[:len(auto)-KeepAutomatic] {
		if _, err := os.Stat(m.backupPath(id, b.ID)); !errors.Is(err, fs.ErrNotExist) {
			t.Fatalf("old automatic backup %s not removed", b.ID)
		}
	}
	// manual backups are kept until they are deleted
	if len(keptManual) != len(manual) {
		t.Fatalf("%d of %d manual backups kept", len(keptManual), len(manual))
	}

	// restoring the oldest kept automatic backup: its safety backup is kept
	// too, and neither counts against the automatic ones
	oldest := keptAuto[KeepAutomatic-1]
	clock.set(time.Date(2026, 10, 30, 9, 0, 0, 0, time.Local))
	if err := m.RestoreBackup(ctx, id, oldest.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(m.backupPath(id, oldest.ID)); err != nil {
		t.Fatalf("the backup being restored was removed: %v", err)
	}
	if got := reasons(t, m, id); got[0] != ReasonBeforeRestore || len(got) != KeepAutomatic+len(manual)+1 {
		t.Fatalf("after the restore: %v", got)
	}
	for i := 0; i < KeepAutomatic+2; i++ {
		clock.set(time.Date(2026, 11, 1+i, 9, 0, 0, 0, time.Local))
		if _, err := m.BackUp(ctx, id, ReasonDaily); err != nil {
			t.Fatal(err)
		}
	}
	if got := reasons(t, m, id); len(got) != KeepAutomatic+len(manual)+1 || !strings.Contains(strings.Join(got, ","), ReasonBeforeRestore) {
		t.Fatalf("a safety backup or a manual backup was removed: %v", got)
	}

	// a backup made after the clock was turned back still sorts as the newest
	list, _ = m.Backups(id)
	future := filepath.Join(m.BackupDir(id), id+"_20991231-235959-manual.sxt")
	if err := copyFile(m.backupPath(id, list[0].ID), future); err != nil {
		t.Fatal(err)
	}
	nb, err := m.BackUp(ctx, id, ReasonManual)
	if err != nil {
		t.Fatal(err)
	}
	if nb.ID != "20991231-235959-2-manual" {
		t.Fatalf("backup after the clock went back: %s", nb.ID)
	}
	if list, _ = m.Backups(id); list[0] != nb {
		t.Fatalf("newest backup %+v, want %+v", list[0], nb)
	}
	// files in the folder that are not backups of this household are never touched
	other := filepath.Join(m.BackupDir(id), "keep-me.sxt")
	os.WriteFile(other, []byte("x"), 0o600)
	if _, err := m.BackUp(ctx, id, ReasonDaily); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(other); err != nil {
		t.Fatal("a file that is not a backup was removed")
	}
}

func TestDelete(t *testing.T) {
	m := newManager(t)
	id, h := create(t, m, "Ferrante household", 2026, KindReturn)
	fillSample(t, h)
	path := m.Path(id)
	for _, p := range []string{path + "-wal", path + "-shm"} {
		if _, err := os.Stat(p); err != nil {
			t.Fatalf("expected %s before the delete: %v", filepath.Base(p), err)
		}
	}
	if _, err := m.BackUp(ctx, id, ReasonManual); err != nil {
		t.Fatal(err)
	}
	keep, _ := create(t, m, "Other household", 2026, KindReturn)

	if err := m.Delete(id); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{path, path + "-wal", path + "-shm"} {
		if _, err := os.Stat(p); !errors.Is(err, fs.ErrNotExist) {
			t.Fatalf("%s still there after the delete", filepath.Base(p))
		}
	}
	if list, _ := m.Backups(id); len(list) != 1 {
		t.Fatal("the backups of a deleted household must be kept")
	}
	if _, err := m.Open(id); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("open after delete: %v", err)
	}
	if err := m.Delete(id); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("second delete: %v", err)
	}
	// a request that still holds the deleted household cannot write to it
	_, err := h.PutSection(ctx, 2026, "profile", 0, json.RawMessage(`{}`))
	if err == nil || !strings.Contains(err.Error(), "database is closed") {
		t.Fatalf("write to a deleted household: %v", err)
	}
	if !m.Exists(keep) {
		t.Fatal("the other household was removed")
	}
	if list, _ := m.List(ctx); len(list) != 1 || list[0].ID != keep {
		t.Fatalf("list after delete: %+v", list)
	}
}

func TestConcurrentSavesWithTheSameRev(t *testing.T) {
	m := newManager(t)
	_, h := create(t, m, "Race household", 2026, KindReturn)
	var wg sync.WaitGroup
	var mu sync.Mutex
	ok, stale := 0, 0
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			_, err := h.PutSection(ctx, 2026, "profile", 0, json.RawMessage(fmt.Sprintf(`{"window":%d}`, i)))
			mu.Lock()
			defer mu.Unlock()
			if err == nil {
				ok++
			} else if e := apperr.As(err); e != nil && e.Field == "rev" {
				stale++
			} else {
				t.Errorf("save %d: %v", i, err)
			}
		}(i)
	}
	wg.Wait()
	if ok != 1 || stale != 19 {
		t.Fatalf("%d saves went through and %d were refused, want 1 and 19", ok, stale)
	}
}

func TestMigrationsRunOnOpenAndRestore(t *testing.T) {
	m := newManager(t)
	id, h := create(t, m, "Old household", 2026, KindReturn)
	fillSample(t, h)
	old := download(t, m, id)
	m.CloseAll()

	saved := migrations
	t.Cleanup(func() {
		migrations = saved
		refMu.Lock()
		refTables, refIndexes = nil, nil
		refMu.Unlock()
	})
	migrations = append(append([]func(context.Context, *sql.Tx) error{}, saved...), func(ctx context.Context, tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `ALTER TABLE household ADD COLUMN preparer TEXT NOT NULL DEFAULT ''`)
		return err
	})
	refMu.Lock()
	refTables, refIndexes = nil, nil
	refMu.Unlock()

	want := strconv.Itoa(SchemaVersion())
	h, err := m.Open(id)
	if err != nil {
		t.Fatal(err)
	}
	var v string
	var preparer string
	h.DB().QueryRow(`SELECT value FROM meta WHERE key = 'schema_version'`).Scan(&v)
	if err := h.DB().QueryRow(`SELECT preparer FROM household`).Scan(&preparer); err != nil || v != want {
		t.Fatalf("after open: version %s, preparer column: %v", v, err)
	}
	// an old backup is brought up to date when it is restored
	rid, err := restore(m, old, "")
	if err != nil {
		t.Fatal(err)
	}
	rh, _ := m.Open(rid)
	rh.DB().QueryRow(`SELECT value FROM meta WHERE key = 'schema_version'`).Scan(&v)
	if v != want {
		t.Fatalf("restored file version %s", v)
	}
	// a new file goes through the same migrations
	nid, nh := create(t, m, "New household", 2026, KindReturn)
	if err := nh.DB().QueryRow(`SELECT preparer FROM household`).Scan(&preparer); err != nil {
		t.Fatalf("new file %s lacks the migrated column: %v", nid, err)
	}
	// a file of version 2 without the column is incomplete
	broken := alter(t, download(t, m, nid), `ALTER TABLE household DROP COLUMN preparer`)
	_, err = restore(m, broken, "")
	if e := apperr.As(err); e == nil || !strings.Contains(e.Message, "household.preparer is missing") {
		t.Fatalf("restore of an incomplete file: %v", err)
	}
}

func TestStaleTemporaryFilesAreRemovedAtStart(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "data")
	os.MkdirAll(dir, 0o700)
	old := filepath.Join(dir, ".sxt-copy-123.tmp")
	oldWal := filepath.Join(dir, ".sxt-copy-123.tmp-wal")
	fresh := filepath.Join(dir, ".sxt-restore-456.tmp")
	notOurs := filepath.Join(dir, ".notes.tmp")
	past := time.Now().Add(-48 * time.Hour)
	for _, p := range []string{old, oldWal, fresh, notOurs} {
		os.WriteFile(p, []byte("x"), 0o600)
		if p != fresh {
			os.Chtimes(p, past, past)
		}
	}
	if _, err := NewManager(dir); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{old, oldWal} {
		if _, err := os.Stat(p); !errors.Is(err, fs.ErrNotExist) {
			t.Fatalf("%s: a day-old temporary file was kept", filepath.Base(p))
		}
	}
	if _, err := os.Stat(fresh); err != nil {
		t.Fatal("a recent temporary file (maybe in use) was removed")
	}
	if _, err := os.Stat(notOurs); err != nil {
		t.Fatal("a file SerieX Tax did not make was removed")
	}
	if _, err := NewManager(filepath.Join(t.TempDir(), "what?")); err == nil {
		t.Fatal("a data folder with a question mark was accepted")
	}
}

func TestPermissionsOfAnExistingFolderAreTightened(t *testing.T) {
	if !checkPerms {
		t.Skip("no permission bits on this system")
	}
	dir := filepath.Join(t.TempDir(), "data")
	os.MkdirAll(dir, 0o755)
	os.Chmod(dir, 0o755)
	m, err := NewManager(dir)
	if err != nil {
		t.Fatal(err)
	}
	wantPerm(t, dir, 0o700)
	id, err := m.Create(ctx, "Loose household", 2026, KindReturn)
	if err != nil {
		t.Fatal(err)
	}
	m.CloseAll()
	os.Chmod(m.Path(id), 0o644)
	if _, err := m.Open(id); err != nil {
		t.Fatal(err)
	}
	m.CloseAll()
	wantPerm(t, m.Path(id), 0o600)
}

package identity

// These tests work on real files in a temporary data folder. They check the
// files themselves (names, sizes, permissions, contents) and what the store
// answers after the files are changed, cut short, copied, replaced or deleted
// by hand.

import (
	"bytes"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	mrand "math/rand/v2"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
	"time"
)

// nov1 is the day the tests run on, as in the design: planning for 2026.
var nov1 = time.Date(2026, time.November, 1, 15, 4, 5, 123456789, time.Local)

func newStore(t *testing.T) (*Store, string) {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "data")
	return openStore(t, dir), dir
}

// openStore opens the store of a data folder, as the server does when it
// starts (again).
func openStore(t *testing.T, dir string) *Store {
	t.Helper()
	s, err := New(dir)
	if err != nil {
		t.Fatal(err)
	}
	s.now = func() time.Time { return nov1 }
	return s
}

// ferrante is the example household of the design: Harold and Maria file
// jointly, Leo has a Social Security number and Sofia an ITIN. The numbers
// are typed the ways people type them.
func ferrante() Record {
	return Record{
		Numbers: map[string]string{
			"taxpayer": "123-45-6789",
			"spouse":   "234 56 7890",
			"leo":      "345678901",
			"sofia":    "912-78-4321",
		},
		Bank: &BankAccount{Routing: "021000021", Account: "4400 051234", Type: "Checking"},
		PINs: map[string]PIN{"taxpayer": {PIN: "246810"}, "spouse": {PIN: "135790", Year: 2027}},
	}
}

// ferranteSaved is ferrante() as Put saves it on Nov 1, 2026.
func ferranteSaved() *Record {
	return &Record{
		Numbers: map[string]string{"taxpayer": "123456789", "spouse": "234567890", "leo": "345678901", "sofia": "912784321"},
		Bank:    &BankAccount{Routing: "021000021", Account: "4400051234", Type: Checking},
		PINs:    map[string]PIN{"taxpayer": {PIN: "246810", Year: 2026}, "spouse": {PIN: "135790", Year: 2027}},
		SavedAt: nov1.UTC().Truncate(time.Second),
	}
}

// ferranteValues are the full values of ferranteSaved, which must never show
// on disk, on screen, in an error or in a log.
var ferranteValues = []string{"123456789", "234567890", "345678901", "912784321", "021000021", "4400051234", "246810", "135790"}

// dump shows a record in a test failure (the test numbers are made up).
func dump(r *Record) string {
	b, _ := json.Marshal(r)
	return string(b)
}

func put(t *testing.T, s *Store, hid string, r Record) {
	t.Helper()
	if err := s.Put(hid, r); err != nil {
		t.Fatalf("put %s: %v", hid, err)
	}
}

func get(t *testing.T, s *Store, hid string) *Record {
	t.Helper()
	r, err := s.Get(hid)
	if err != nil {
		t.Fatalf("get %s: %v", hid, err)
	}
	return r
}

func wantRecord(t *testing.T, got, want *Record) {
	t.Helper()
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("record\n got %s\nwant %s", dump(got), dump(want))
	}
}

// wantNotRemembered checks that err is a "not remembered" answer for this reason.
func wantNotRemembered(t *testing.T, err error, reason string) {
	t.Helper()
	var nr *NotRemembered
	if !errors.Is(err, ErrNotRemembered) || !errors.As(err, &nr) {
		t.Fatalf("want not remembered (%s), got %v", reason, err)
	}
	if nr.Reason != reason {
		t.Fatalf("not remembered because %q, want %q", nr.Reason, reason)
	}
	if nr.Unreadable() != (reason != ReasonNone) {
		t.Fatalf("Unreadable() = %v for %q", nr.Unreadable(), reason)
	}
}

func wantPerm(t *testing.T, path string, want fs.FileMode) {
	t.Helper()
	if !checkPerms {
		return
	}
	st, err := os.Lstat(path)
	if err != nil {
		t.Fatal(err)
	}
	if got := st.Mode().Perm(); got != want {
		t.Errorf("%s: permissions %o, want %o", filepath.Base(path), got, want)
	}
}

func readFile(t *testing.T, path string) []byte {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func writeFile(t *testing.T, path string, b []byte) {
	t.Helper()
	if err := os.WriteFile(path, b, 0o600); err != nil {
		t.Fatal(err)
	}
}

func keyFile(dir string) string         { return filepath.Join(dir, "identity.key") }
func recordFile(dir, hid string) string { return filepath.Join(dir, "identity", hid+".json") }

func exists(path string) bool {
	_, err := os.Lstat(path)
	return err == nil
}

func noValues(t *testing.T, what, s string) {
	t.Helper()
	noValuesIn(t, what, []byte(s))
}

func noValuesIn(t *testing.T, what string, b []byte) {
	t.Helper()
	for _, v := range ferranteValues {
		if bytes.Contains(b, []byte(v)) {
			t.Errorf("%s shows the value %s", what, v)
		}
	}
}

func TestRoundTrip(t *testing.T) {
	s, dir := newStore(t)
	_, err := s.Get("h1")
	wantNotRemembered(t, err, ReasonNone)
	if exists(dir) {
		t.Fatal("New or Get made the data folder; only the first Put should")
	}

	put(t, s, "h1", ferrante())
	wantRecord(t, get(t, s, "h1"), ferranteSaved())

	key := readFile(t, keyFile(dir))
	if len(key) != 32 {
		t.Fatalf("key file has %d bytes, want 32", len(key))
	}
	if !exists(recordFile(dir, "h1")) {
		t.Fatal("no record file identity/h1.json")
	}

	// The server starts again: a new Store reads the same numbers.
	s2 := openStore(t, dir)
	wantRecord(t, get(t, s2, "h1"), ferranteSaved())

	// Put replaces what was remembered; it doesn't merge.
	put(t, s2, "h1", Record{Numbers: map[string]string{"taxpayer": "123-45-6789"}})
	wantRecord(t, get(t, s, "h1"), &Record{Numbers: map[string]string{"taxpayer": "123456789"}, SavedAt: nov1.UTC().Truncate(time.Second)})

	// Saving again keeps the key; another data folder gets its own key.
	if !bytes.Equal(key, readFile(t, keyFile(dir))) {
		t.Fatal("the key changed on the second save")
	}
	other, otherDir := newStore(t)
	put(t, other, "h1", ferrante())
	if bytes.Equal(key, readFile(t, keyFile(otherDir))) {
		t.Fatal("two data folders got the same key")
	}
}

func TestMasked(t *testing.T) {
	s, _ := newStore(t)
	put(t, s, "h1", ferrante())
	m, err := s.Masked("h1")
	if err != nil {
		t.Fatal(err)
	}
	want := &MaskedRecord{
		Numbers: map[string]MaskedNumber{
			"taxpayer": {Kind: KindSSN, Ending: "6789"},
			"spouse":   {Kind: KindSSN, Ending: "7890"},
			"leo":      {Kind: KindSSN, Ending: "8901"},
			"sofia":    {Kind: KindITIN, Ending: "4321"},
		},
		Bank:    &MaskedBank{RoutingEnding: "0021", AccountEnding: "1234", Type: Checking},
		PINs:    map[string]MaskedPIN{"taxpayer": {Year: 2026}, "spouse": {Year: 2027}},
		Outside: map[string]MaskedNumber{},
		SavedAt: nov1.UTC().Truncate(time.Second),
	}
	if !reflect.DeepEqual(m, want) {
		t.Fatalf("masked\n got %+v\nwant %+v", m, want)
	}
	b, err := json.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	noValuesIn(t, "the masked record", b)
	if !strings.Contains(string(b), `"accountEnding":"1234"`) || !strings.Contains(string(b), `"kind":"itin"`) {
		t.Fatalf("masked JSON: %s", b)
	}

	// An adoption number shows as one.
	put(t, s, "h2", Record{Numbers: map[string]string{"baby": "912-93-4567"}})
	m, err = s.Masked("h2")
	if err != nil || m.Numbers["baby"] != (MaskedNumber{Kind: KindATIN, Ending: "4567"}) || m.Bank != nil || len(m.PINs) != 0 {
		t.Fatalf("masked h2: %+v, %v", m, err)
	}

	_, err = s.Masked("h3")
	wantNotRemembered(t, err, ReasonNone)
}

// TestMaskedUncheckedRecord masks records that Put has not checked, as the
// Save final copy dialog may hold them: blank, short, badly typed or invalid
// values never crash Masked, never get a kind they are not, and show at most
// their ending.
func TestMaskedUncheckedRecord(t *testing.T) {
	// what the review found crashing: a blank or 1-digit number, and a
	// 4-digit one shown as a Social Security number
	for _, v := range []string{"", "9", "1234"} {
		m := (&Record{Numbers: map[string]string{"taxpayer": v}}).Masked()
		if n, ok := m.Numbers["taxpayer"]; n.Kind != "" || (v == "") == ok {
			t.Errorf("number %q masked as %+v (shown: %v)", v, n, ok)
		}
	}

	r := &Record{
		Numbers: Numbers{
			"taxpayer": "123-45-6789", // typed with dashes
			"spouse":   "",            // left blank, to write by hand
			"leo":      "  ",
			"sofia":    "912 78 4321",
			"baby":     "912-93-4567",
			"one":      "9",
			"four":     "1234",
			"bad":      "666-12-3456",   // never a Social Security number
			"odd":      "\x00\xff٣٤٥٦٧", // no plain letters or digits at all
			"long":     strings.Repeat("123456789", 1<<17),
		},
		Bank: &BankAccount{Routing: "0210 0002 1", Account: "4400-0512-34", Type: " Checking "},
		PINs: PINs{"taxpayer": {PIN: "246810"}, "spouse": {PIN: " "}, "leo": {PIN: "12"}},
	}
	want := &MaskedRecord{
		Numbers: map[string]MaskedNumber{
			"taxpayer": {Kind: KindSSN, Ending: "6789"},
			"sofia":    {Kind: KindITIN, Ending: "4321"},
			"baby":     {Kind: KindATIN, Ending: "4567"},
			"one":      {},
			"four":     {Ending: "34"},
			"bad":      {Ending: "3456"},
			"odd":      {},
			"long":     {Ending: "6789"},
		},
		Bank:    &MaskedBank{RoutingEnding: "0021", AccountEnding: "1234", Type: Checking},
		PINs:    map[string]MaskedPIN{"taxpayer": {}, "leo": {}},
		Outside: map[string]MaskedNumber{},
	}
	if got := r.Masked(); !reflect.DeepEqual(got, want) {
		t.Fatalf("masked\n got %+v\nwant %+v", got, want)
	}

	// Masking the boxes as typed and masking what Put saved from them agree.
	s, _ := newStore(t)
	valid := &Record{
		Numbers: Numbers{"taxpayer": r.Numbers["taxpayer"], "sofia": r.Numbers["sofia"], "baby": r.Numbers["baby"]},
		Bank:    r.Bank,
	}
	put(t, s, "h1", *valid)
	saved, err := s.Masked("h1")
	if err != nil {
		t.Fatal(err)
	}
	typed := valid.Masked()
	if !reflect.DeepEqual(saved.Numbers, typed.Numbers) || !reflect.DeepEqual(saved.Bank, typed.Bank) {
		t.Fatalf("masked as typed %+v %+v, as saved %+v %+v", typed.Numbers, typed.Bank, saved.Numbers, saved.Bank)
	}

	// Bank boxes all blank are no account; a type that is neither shows none.
	for _, b := range []*BankAccount{{}, {Routing: " ", Account: "\t", Type: " "}} {
		if m := (&Record{Bank: b}).Masked(); m.Bank != nil {
			t.Errorf("blank bank boxes %+v masked as %+v", *b, *m.Bank)
		}
	}
	if m := (&Record{Bank: &BankAccount{Account: "1", Type: "brokerage"}}).Masked(); m.Bank == nil || *m.Bank != (MaskedBank{}) {
		t.Errorf("odd bank boxes masked as %+v", m.Bank)
	}

	// No record at all: nothing remembered, no crash.
	var none *Record
	if m := none.Masked(); len(m.Numbers) != 0 || m.Bank != nil || len(m.PINs) != 0 || !none.Empty() {
		t.Fatalf("a nil record masked as %+v", m)
	}
}

func TestFilesHoldNoValues(t *testing.T) {
	s, dir := newStore(t)
	put(t, s, "h1", ferrante())
	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		b := readFile(t, path)
		noValuesIn(t, path, b)
		// the record's own JSON keys and words (the file's format marker,
		// "SerieX Tax identity numbers", is not one of them)
		for _, word := range []string{"taxpayer", "spouse", "sofia", "checking", `"numbers"`, `"routing"`, `"pins"`} {
			if bytes.Contains(b, []byte(word)) {
				t.Errorf("%s holds the word %q: the record is not encrypted", path, word)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestFreshNonceEveryWrite(t *testing.T) {
	s, dir := newStore(t)
	seen := map[string]bool{}
	var last []byte
	for range 40 {
		put(t, s, "h1", ferrante())
		b := readFile(t, recordFile(dir, "h1"))
		var f sealedFile
		if err := json.Unmarshal(b, &f); err != nil {
			t.Fatal(err)
		}
		nonce, err := b64.DecodeString(f.Nonce)
		if err != nil || len(nonce) != 12 {
			t.Fatalf("nonce %q: %v", f.Nonce, err)
		}
		if seen[f.Nonce] {
			t.Fatal("a nonce was used twice")
		}
		seen[f.Nonce] = true
		if bytes.Equal(b, last) {
			t.Fatal("the same record saved twice gave the same file")
		}
		last = b
		if f.Format != fileFormat || f.Version != 1 || len(f.KeyID) != 16 {
			t.Fatalf("file header %+v", f)
		}
	}
}

func TestDelete(t *testing.T) {
	s, dir := newStore(t)
	put(t, s, "h1", ferrante())
	put(t, s, "h2", ferrante())
	// a temporary file a crash left two hours ago, and one that another
	// process is saving right now
	leftover := filepath.Join(dir, "identity", ".h1.json.tmp-123456")
	writeFile(t, leftover, []byte("left by a crash"))
	dateFile(t, leftover, -2*staleTemp)
	saving := filepath.Join(dir, "identity", ".h1.json.tmp-654321")
	writeFile(t, saving, []byte("being saved"))

	if err := s.Delete("h1"); err != nil {
		t.Fatal(err)
	}
	if exists(recordFile(dir, "h1")) || exists(leftover) {
		t.Fatal("Delete left files of h1 behind")
	}
	if !exists(saving) {
		t.Fatal("Delete removed the file of a save in progress")
	}
	_, err := s.Get("h1")
	wantNotRemembered(t, err, ReasonNone)
	wantRecord(t, get(t, s, "h2"), ferranteSaved())
	if !exists(keyFile(dir)) {
		t.Fatal("Delete removed the key")
	}
	if err := s.Delete("h1"); err != nil {
		t.Fatalf("deleting twice: %v", err)
	}
	fresh, freshDir := newStore(t)
	if err := fresh.Delete("h1"); err != nil || exists(freshDir) {
		t.Fatalf("delete with nothing saved: %v (folder made: %v)", err, exists(freshDir))
	}
}

// TestStaleTemps checks that the temporary files of saves a crash cut short
// are removed when a store opens, saves or forgets, once they are older than
// staleTemp. Younger ones (a save another process is making) and every other
// file are left alone.
func TestStaleTemps(t *testing.T) {
	ops := map[string]func(t *testing.T, s *Store, dir string){
		"New":    func(t *testing.T, s *Store, dir string) { openStore(t, dir) },
		"Put":    func(t *testing.T, s *Store, dir string) { put(t, s, "h1", ferrante()) },
		"Delete": func(t *testing.T, s *Store, dir string) { s.Delete("h3") },
	}
	for name, op := range ops {
		t.Run(name, func(t *testing.T) {
			// The data folder's own name holds pattern characters: only its
			// files are looked at, never those of the folder "dx" next to it.
			parent := t.TempDir()
			dir := filepath.Join(parent, "d[x]")
			s := openStore(t, dir)
			put(t, s, "h1", ferrante())
			put(t, s, "h2", ferrante())
			next := filepath.Join(parent, "dx")
			if err := os.Mkdir(next, 0o700); err != nil {
				t.Fatal(err)
			}
			at := func(age time.Duration, parts ...string) string {
				p := filepath.Join(parts...)
				writeFile(t, p, []byte("x"))
				dateFile(t, p, -age)
				return p
			}
			old := 2 * staleTemp
			stale := []string{
				at(old, dir, ".identity.key.tmp-111"),                   // a key being made
				at(old, dir, "identity", ".h1.json.tmp-222"),            // a record being saved
				at(old, dir, "identity", ".gone.json.tmp-333"),          // of a household never saved again
				at(staleTemp+time.Minute, dir, ".identity.key.tmp-444"), // just over the age
			}
			kept := []string{
				at(time.Minute, dir, ".identity.key.tmp-555"),        // a save in progress
				at(time.Minute, dir, "identity", ".h1.json.tmp-666"), // a save in progress
				at(old, dir, ".sxt-copy-777.tmp"),                    // the household store's
				at(old, dir, "identity.key.tmp-888"),                 // not a name the store makes
				at(old, dir, "identity", "notes.json.tmp-999"),
				at(old, next, ".identity.key.tmp-000"), // another folder
			}
			dateFile(t, recordFile(dir, "h2"), -old) // records are never swept
			dateFile(t, keyFile(dir), -old)
			kept = append(kept, recordFile(dir, "h2"), keyFile(dir))
			folder := filepath.Join(dir, "identity", ".h4.json.tmp-123") // a folder, not a file
			if err := os.Mkdir(folder, 0o700); err != nil {
				t.Fatal(err)
			}
			dateFile(t, folder, -old)
			kept = append(kept, folder)

			op(t, s, dir)
			for _, p := range stale {
				if exists(p) {
					t.Errorf("%s: left %s", name, p)
				}
			}
			for _, p := range kept {
				if !exists(p) {
					t.Errorf("%s: removed %s", name, p)
				}
			}
			wantRecord(t, get(t, s, "h2"), ferranteSaved())
		})
	}
}

func TestBlankValues(t *testing.T) {
	s, dir := newStore(t)
	r := ferrante()
	r.Numbers["leo"] = "  "           // written by hand on the printed form
	r.PINs["taxpayer"] = PIN{PIN: ""} // no PIN from the IRS
	r.PINs["leo"] = PIN{}             // a blank box for a dependent is no PIN either
	put(t, s, "h1", r)
	want := ferranteSaved()
	delete(want.Numbers, "leo")
	delete(want.PINs, "taxpayer")
	wantRecord(t, get(t, s, "h1"), want)

	// Nothing left to remember: the household is forgotten.
	put(t, s, "h1", Record{Numbers: map[string]string{"taxpayer": ""}, Bank: &BankAccount{Type: " "}, PINs: map[string]PIN{"spouse": {}}})
	if exists(recordFile(dir, "h1")) {
		t.Fatal("an empty record was saved")
	}
	_, err := s.Get("h1")
	wantNotRemembered(t, err, ReasonNone)

	// An empty record on a fresh folder makes no key.
	fresh, freshDir := newStore(t)
	put(t, fresh, "h1", Record{})
	if exists(freshDir) {
		t.Fatal("an empty record made files")
	}
}

func TestPutRefuses(t *testing.T) {
	many := func(r *Record) {
		for i := range 101 {
			r.Numbers[fmt.Sprintf("p%d", i)] = fmt.Sprintf("100-10-%04d", i+1)
		}
	}
	cases := []struct {
		name  string
		edit  func(*Record)
		field string
		msg   string
	}{
		{"bad Social Security number", func(r *Record) { r.Numbers["spouse"] = "666-12-3456" }, "numbers.spouse", "never starts with 000 or 666"},
		{"9 digits only", func(r *Record) { r.Numbers["leo"] = "34567890" }, "numbers.leo", "has 9 digits"},
		{"bad ITIN", func(r *Record) { r.Numbers["sofia"] = "912-69-4321" }, "numbers.sofia", "comes from the IRS"},
		{"same number twice", func(r *Record) { r.Numbers["leo"] = "123456789" }, "numbers.taxpayer", "same number"},
		{"person id with capitals", func(r *Record) { r.Numbers["Leo"] = "345678902" }, "numbers", "lowercase letters"},
		{"person id with a path", func(r *Record) { r.Numbers["../x"] = "345678902" }, "numbers", "lowercase letters"},
		{"too many people", many, "numbers", "at most 100 people"},
		{"routing number missing", func(r *Record) { r.Bank.Routing = "" }, "bank.routing", "Type the routing number too"},
		{"account number missing", func(r *Record) { r.Bank.Account = " " }, "bank.account", "Type the account number too"},
		{"account type missing", func(r *Record) { r.Bank.Type = "" }, "bank.type", "Choose checking or savings"},
		{"bad routing number", func(r *Record) { r.Bank.Routing = "021000022" }, "bank.routing", "check-digit test"},
		{"routing prefix", func(r *Record) { r.Bank.Routing = "611000003" }, "bank.routing", "starts with 01 to 12 or 21 to 32"},
		{"bad account number", func(r *Record) { r.Bank.Account = "4400/051234" }, "bank.account", "only letters, digits and hyphens"},
		{"account too long", func(r *Record) { r.Bank.Account = "440005123444000512" }, "bank.account", "1 to 17"},
		{"bad account type", func(r *Record) { r.Bank.Type = "brokerage" }, "bank.type", "Choose checking or savings"},
		{"bad PIN", func(r *Record) { r.PINs["taxpayer"] = PIN{PIN: "24681"} }, "pins.taxpayer", "has 6 digits"},
		{"last year's PIN", func(r *Record) { r.PINs["taxpayer"] = PIN{PIN: "246810", Year: 2025} }, "pins.taxpayer", "was for 2025"},
		{"PIN two years ahead", func(r *Record) { r.PINs["spouse"] = PIN{PIN: "135790", Year: 2028} }, "pins.spouse", "is for 2026 or 2027"},
		{"PIN with a negative year", func(r *Record) { r.PINs["spouse"] = PIN{PIN: "135790", Year: -1} }, "pins.spouse", "needs the year"},
		{"PIN person id", func(r *Record) { r.PINs["Harold"] = PIN{PIN: "246811"} }, "pins", "lowercase letters"},
		{"PIN for a dependent", func(r *Record) { r.PINs["leo"] = PIN{PIN: "246812"} }, "pins.leo", "only for you and your spouse"},
		{"ATIN for the spouse", func(r *Record) { r.Numbers["spouse"] = "912-93-4567" }, "numbers.spouse", "only for a child being adopted"},
		{"ATIN for the taxpayer", func(r *Record) { r.Numbers["taxpayer"] = "900930001" }, "numbers.taxpayer", "only for a child being adopted"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			s, dir := newStore(t)
			r := ferrante()
			c.edit(&r)
			err := s.Put("h1", r)
			var fe *FieldError
			if !errors.As(err, &fe) {
				t.Fatalf("want a refusal, got %v", err)
			}
			if fe.Field != c.field || !strings.Contains(fe.Message, c.msg) {
				t.Fatalf("refused %q: %q; want %q: %q", fe.Field, fe.Message, c.field, c.msg)
			}
			noValues(t, "the error", err.Error())
			for _, v := range []string{"666123456", "34567890", "912694321", "4400/051234", "440005123444000512", "24681", "246812", "912934567", "900930001"} {
				if strings.Contains(err.Error(), v) {
					t.Errorf("the error repeats the value %s", v)
				}
			}
			if exists(dir) {
				t.Fatal("a refused record made files")
			}

			// A refused save leaves what was remembered as it was.
			put(t, s, "h1", ferrante())
			if err := s.Put("h1", r); err == nil {
				t.Fatal("refused once, accepted the second time")
			}
			wantRecord(t, get(t, s, "h1"), ferranteSaved())
		})
	}
}

func TestBadHouseholdIDs(t *testing.T) {
	s, dir := newStore(t)
	for _, hid := range []string{"", "../escape", "..", "ABC", "a/b", `a\b`, "a.json", ".hidden", "-lead", "with space", "a\x00b", strings.Repeat("a", 65)} {
		if err := s.Put(hid, ferrante()); !errors.Is(err, ErrBadHousehold) {
			t.Errorf("Put(%q): %v", hid, err)
		}
		if _, err := s.Get(hid); !errors.Is(err, ErrBadHousehold) || errors.Is(err, ErrNotRemembered) {
			t.Errorf("Get(%q): %v", hid, err)
		}
		if _, err := s.Masked(hid); !errors.Is(err, ErrBadHousehold) {
			t.Errorf("Masked(%q): %v", hid, err)
		}
		if err := s.Delete(hid); !errors.Is(err, ErrBadHousehold) {
			t.Errorf("Delete(%q): %v", hid, err)
		}
	}
	if entries, _ := os.ReadDir(filepath.Dir(dir)); len(entries) != 0 || exists(dir) {
		t.Fatalf("bad ids made files: %v", entries)
	}
	put(t, s, strings.Repeat("a", 64), ferrante()) // the longest id the household store allows
	put(t, s, "k7mq2xw9ab", ferrante())            // an id as the household store makes them
}

func TestEveryChangedByte(t *testing.T) {
	s, dir := newStore(t)
	put(t, s, "h1", ferrante())
	path := recordFile(dir, "h1")
	orig := readFile(t, path)
	for i := range orig {
		b := bytes.Clone(orig)
		b[i] ^= 0x01
		writeFile(t, path, b)
		_, err := s.Get("h1")
		var nr *NotRemembered
		if !errors.As(err, &nr) || nr.Reason == ReasonNone {
			t.Fatalf("byte %d of %d changed: got %v", i, len(orig), err)
		}
	}
	writeFile(t, path, orig)
	wantRecord(t, get(t, s, "h1"), ferranteSaved())
}

func TestCutShortAndGarbage(t *testing.T) {
	s, dir := newStore(t)
	put(t, s, "h1", ferrante())
	path := recordFile(dir, "h1")
	orig := readFile(t, path)
	for n := range len(orig) {
		writeFile(t, path, orig[:n])
		_, err := s.Get("h1")
		wantNotRemembered(t, err, ReasonDamaged)
	}
	junk := make([]byte, 2000)
	rand.Read(junk)
	for _, b := range [][]byte{append(bytes.Clone(orig), 'x'), append(bytes.Clone(orig), orig...), []byte("not json"), []byte("null"), []byte("{}"), []byte(`{"format":"SerieX Tax identity numbers","version":1}`), junk} {
		writeFile(t, path, b)
		_, err := s.Get("h1")
		wantNotRemembered(t, err, ReasonDamaged)
	}

	// Parts of two saves of the same record mixed together.
	put(t, s, "h1", ferrante())
	var a, b sealedFile
	json.Unmarshal(orig, &a)
	json.Unmarshal(readFile(t, path), &b)
	a.Data = b.Data
	mixed, _ := json.Marshal(a)
	writeFile(t, path, mixed)
	_, err := s.Get("h1")
	wantNotRemembered(t, err, ReasonDamaged)
}

// TestRandomDamage changes random bits, in up to four places at once: every
// changed file reads as not remembered, even a change JSON itself would not
// notice (it reads "Nonce" as "nonce").
func TestRandomDamage(t *testing.T) {
	s, dir := newStore(t)
	put(t, s, "h1", ferrante())
	path := recordFile(dir, "h1")
	orig := readFile(t, path)
	rng := mrand.New(mrand.NewPCG(2026, 11))
	for i := range 3000 {
		b := bytes.Clone(orig)
		for range 1 + rng.IntN(4) {
			b[rng.IntN(len(b))] ^= byte(1 << rng.IntN(8))
		}
		writeFile(t, path, b)
		r, err := s.Get("h1")
		if bytes.Equal(b, orig) { // two changes undid each other
			wantRecord(t, r, ferranteSaved())
			continue
		}
		var nr *NotRemembered
		if !errors.As(err, &nr) || nr.Reason == ReasonNone {
			t.Fatalf("damaged file %d: got %v", i, err)
		}
	}
	// Spaces and the case of names matter too.
	for _, b := range [][]byte{append(bytes.Clone(orig), '\n'), bytes.Replace(orig, []byte(`"nonce"`), []byte(`"Nonce"`), 1), bytes.Replace(orig, []byte(`,`), []byte(`, `), 1)} {
		writeFile(t, path, b)
		_, err := s.Get("h1")
		wantNotRemembered(t, err, ReasonDamaged)
	}
}

func TestRecordMovedToAnotherHousehold(t *testing.T) {
	s, dir := newStore(t)
	put(t, s, "h1", ferrante())
	orig := readFile(t, recordFile(dir, "h1"))

	writeFile(t, recordFile(dir, "h2"), orig)
	_, err := s.Get("h2")
	wantNotRemembered(t, err, ReasonDamaged)
	wantRecord(t, get(t, s, "h1"), ferranteSaved())

	if err := os.Rename(recordFile(dir, "h1"), recordFile(dir, "h3")); err != nil {
		t.Fatal(err)
	}
	_, err = s.Get("h3")
	wantNotRemembered(t, err, ReasonDamaged)
	_, err = s.Get("h1")
	wantNotRemembered(t, err, ReasonNone)
}

func TestWrongKey(t *testing.T) {
	s, dir := newStore(t)
	put(t, s, "h1", ferrante())
	newKey := make([]byte, 32)
	rand.Read(newKey)
	writeFile(t, keyFile(dir), newKey)
	_, err := s.Get("h1")
	wantNotRemembered(t, err, ReasonOtherKey)

	// Writing the new key's id into the record doesn't help: the encryption
	// itself checks the key.
	var f sealedFile
	json.Unmarshal(readFile(t, recordFile(dir, "h1")), &f)
	f.KeyID = keyID(newKey)
	b, _ := json.Marshal(f)
	writeFile(t, recordFile(dir, "h1"), b)
	_, err = s.Get("h1")
	wantNotRemembered(t, err, ReasonDamaged)

	put(t, s, "h1", ferrante())
	wantRecord(t, get(t, s, "h1"), ferranteSaved())
	if !bytes.Equal(readFile(t, keyFile(dir)), newKey) {
		t.Fatal("a good key was replaced")
	}
}

func TestMissingKey(t *testing.T) {
	s, dir := newStore(t)
	put(t, s, "h1", ferrante())
	put(t, s, "h2", ferrante())
	oldKey := readFile(t, keyFile(dir))
	if err := os.Remove(keyFile(dir)); err != nil {
		t.Fatal(err)
	}
	_, err := s.Get("h1")
	wantNotRemembered(t, err, ReasonNoKey)
	_, err = s.Masked("h1")
	wantNotRemembered(t, err, ReasonNoKey)

	// The next save makes a new key. Numbers saved with the old one stay
	// unreadable until they are typed again.
	put(t, s, "h2", ferrante())
	if newKey := readFile(t, keyFile(dir)); len(newKey) != 32 || bytes.Equal(newKey, oldKey) {
		t.Fatal("no new key")
	}
	wantPerm(t, keyFile(dir), 0o600)
	wantRecord(t, get(t, s, "h2"), ferranteSaved())
	_, err = s.Get("h1")
	wantNotRemembered(t, err, ReasonOtherKey)
	put(t, s, "h1", ferrante())
	wantRecord(t, get(t, s, "h1"), ferranteSaved())
}

// dateFile sets the modification time of path to now plus d (d < 0: in the
// past).
func dateFile(t *testing.T, path string, d time.Duration) {
	t.Helper()
	when := time.Now().Add(d)
	if err := os.Chtimes(path, when, when); err != nil {
		t.Fatal(err)
	}
}

// damagedEarlier writes b to the key file and dates it an hour back: a key
// damaged some time ago, not one another process is writing right now.
func damagedEarlier(t *testing.T, path string, b []byte) {
	t.Helper()
	writeFile(t, path, b)
	dateFile(t, path, -time.Hour)
}

func TestDamagedKey(t *testing.T) {
	cases := map[string]func(t *testing.T, path string){
		"31 bytes": func(t *testing.T, path string) { damagedEarlier(t, path, readFile(t, path)[:31]) },
		"31 bytes dated ahead": func(t *testing.T, path string) {
			// the clock was set back an hour after the key was damaged
			writeFile(t, path, readFile(t, path)[:31])
			dateFile(t, path, time.Hour)
		},
		"33 bytes": func(t *testing.T, path string) { writeFile(t, path, append(readFile(t, path), 0)) },
		"empty":    func(t *testing.T, path string) { damagedEarlier(t, path, nil) },
		"a folder": func(t *testing.T, path string) {
			os.Remove(path)
			if err := os.Mkdir(path, 0o700); err != nil {
				t.Fatal(err)
			}
		},
		"a link to a key": func(t *testing.T, path string) {
			if runtime.GOOS == "windows" {
				t.Skip("links need administrator rights on Windows")
			}
			other := filepath.Join(filepath.Dir(path), "elsewhere.key")
			writeFile(t, other, readFile(t, path))
			os.Remove(path)
			if err := os.Symlink(other, path); err != nil {
				t.Fatal(err)
			}
		},
	}
	for name, damage := range cases {
		t.Run(name, func(t *testing.T) {
			s, dir := newStore(t)
			put(t, s, "h1", ferrante())
			damage(t, keyFile(dir))
			began := time.Now()
			_, err := s.Get("h1")
			wantNotRemembered(t, err, ReasonBadKey)
			if waited := time.Since(began); waited > s.keyWait/2 {
				t.Fatalf("Get waited %v for a key damaged earlier", waited)
			}

			// Saving again replaces the damaged key with a new one.
			put(t, s, "h1", ferrante())
			st, err := os.Lstat(keyFile(dir))
			if err != nil || !st.Mode().IsRegular() || st.Size() != 32 {
				t.Fatalf("key after the save: %v %v", st, err)
			}
			wantPerm(t, keyFile(dir), 0o600)
			wantRecord(t, get(t, s, "h1"), ferranteSaved())
			if other := filepath.Join(dir, "elsewhere.key"); exists(other) && len(readFile(t, other)) != 32 {
				t.Fatal("the file a link pointed to was changed")
			}
		})
	}
}

// TestKeyBeingWritten covers a file system without hard links, where another
// process creates the key file first and writes the key into it right after.
func TestKeyBeingWritten(t *testing.T) {
	// The other process finishes: Get waits for the key and opens the record.
	s, dir := newStore(t)
	put(t, s, "h1", ferrante())
	key := readFile(t, keyFile(dir))
	writeFile(t, keyFile(dir), nil)
	done := make(chan struct{})
	go func() {
		defer close(done)
		time.Sleep(150 * time.Millisecond)
		os.WriteFile(keyFile(dir), key, 0o600)
	}()
	wantRecord(t, get(t, s, "h1"), ferranteSaved())
	<-done

	// The other process never finishes (it stopped): after keyWait the key
	// counts as damaged, and a save replaces it.
	s.keyWait = 300 * time.Millisecond
	writeFile(t, keyFile(dir), key[:10])
	began := time.Now()
	_, err := s.Get("h1")
	wantNotRemembered(t, err, ReasonBadKey)
	if waited := time.Since(began); waited < 250*time.Millisecond || waited > 2*time.Second {
		t.Fatalf("Get waited %v for a key being written, want about %v", waited, s.keyWait)
	}
	put(t, s, "h1", ferrante())
	if newKey := readFile(t, keyFile(dir)); len(newKey) != 32 || bytes.Equal(newKey, key) {
		t.Fatal("the damaged key was not replaced")
	}
	wantRecord(t, get(t, s, "h1"), ferranteSaved())

	// A key file dated a moment ahead is still one being written (FAT rounds
	// file times up to 2 seconds); one dated an hour ahead is not waited for
	// (TestDamagedKey).
	key = readFile(t, keyFile(dir))
	writeFile(t, keyFile(dir), key[:10])
	dateFile(t, keyFile(dir), 2*time.Second)
	began = time.Now()
	_, err = s.Get("h1")
	wantNotRemembered(t, err, ReasonBadKey)
	if waited := time.Since(began); waited < 250*time.Millisecond {
		t.Fatalf("Get waited only %v for a key dated a moment ahead", waited)
	}
}

func TestUnreadableKey(t *testing.T) {
	if !checkPerms || os.Geteuid() == 0 {
		t.Skip("needs permission bits and a user other than root")
	}
	s, dir := newStore(t)
	put(t, s, "h1", ferrante())
	key := readFile(t, keyFile(dir))
	if err := os.Chmod(keyFile(dir), 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(keyFile(dir), 0o600) })

	_, err := s.Get("h1")
	wantNotRemembered(t, err, ReasonBadKey)
	err = s.Put("h1", ferrante())
	var fe *FieldError
	if err == nil || errors.As(err, &fe) || !errors.Is(err, fs.ErrPermission) {
		t.Fatalf("saving with an unreadable key: %v", err)
	}
	noValues(t, "the error", err.Error())

	// The key was left alone: once readable again, the numbers come back.
	os.Chmod(keyFile(dir), 0o600)
	if !bytes.Equal(readFile(t, keyFile(dir)), key) {
		t.Fatal("an unreadable key was replaced")
	}
	wantRecord(t, get(t, s, "h1"), ferranteSaved())
}

func TestUnusualRecordFiles(t *testing.T) {
	s, dir := newStore(t)
	put(t, s, "h1", ferrante())
	orig := readFile(t, recordFile(dir, "h1"))

	// a newer SerieX Tax saved it
	var f sealedFile
	json.Unmarshal(orig, &f)
	f.Version = 2
	newer, _ := json.Marshal(f)
	writeFile(t, recordFile(dir, "h1"), newer)
	_, err := s.Get("h1")
	wantNotRemembered(t, err, ReasonNewer)
	f.Version = 0
	zero, _ := json.Marshal(f)
	writeFile(t, recordFile(dir, "h1"), zero)
	_, err = s.Get("h1")
	wantNotRemembered(t, err, ReasonDamaged)

	// too big to be a record
	writeFile(t, recordFile(dir, "h1"), bytes.Repeat([]byte(" "), maxRecordFile+1))
	_, err = s.Get("h1")
	wantNotRemembered(t, err, ReasonDamaged)

	// a folder in its place
	os.Remove(recordFile(dir, "h1"))
	os.Mkdir(recordFile(dir, "h1"), 0o700)
	_, err = s.Get("h1")
	wantNotRemembered(t, err, ReasonDamaged)
	os.Remove(recordFile(dir, "h1"))

	// a link to a good record: links are not followed
	if runtime.GOOS != "windows" {
		target := filepath.Join(dir, "elsewhere.json")
		writeFile(t, target, orig)
		if err := os.Symlink(target, recordFile(dir, "h1")); err != nil {
			t.Fatal(err)
		}
		_, err = s.Get("h1")
		wantNotRemembered(t, err, ReasonDamaged)
		// a save replaces the link, not the file it points to
		put(t, s, "h1", ferrante())
		if st, _ := os.Lstat(recordFile(dir, "h1")); !st.Mode().IsRegular() || !bytes.Equal(readFile(t, target), orig) {
			t.Fatal("the save wrote through the link")
		}
	}
	wantRecord(t, get(t, s, "h1"), ferranteSaved())
}

// TestBlockedPaths puts a file where the store needs a folder, or a folder
// that can't be removed where it needs a file: saving fails with an error
// (no crash, no values in it) and reading answers "not remembered".
func TestBlockedPaths(t *testing.T) {
	wantFailure := func(t *testing.T, err error, words string) {
		t.Helper()
		var fe *FieldError
		if err == nil || errors.As(err, &fe) || errors.Is(err, ErrNotRemembered) || !strings.Contains(err.Error(), words) {
			t.Fatalf("want an error about %q, got %v", words, err)
		}
		noValues(t, "the error", err.Error())
	}
	fullFolder := func(t *testing.T, path string) {
		t.Helper()
		os.Remove(path)
		if err := os.MkdirAll(filepath.Join(path, "inside"), 0o700); err != nil {
			t.Fatal(err)
		}
	}

	t.Run("record folder is a file", func(t *testing.T) {
		s, dir := newStore(t)
		put(t, s, "h1", ferrante())
		os.RemoveAll(filepath.Join(dir, "identity"))
		writeFile(t, filepath.Join(dir, "identity"), []byte("not a folder"))
		wantFailure(t, s.Put("h1", ferrante()), "making the folder for remembered numbers")
		_, err := s.Get("h1")
		wantNotRemembered(t, err, ReasonDamaged)
	})
	t.Run("key is a folder with files in it", func(t *testing.T) {
		s, dir := newStore(t)
		put(t, s, "h1", ferrante())
		fullFolder(t, keyFile(dir))
		_, err := s.Get("h1")
		wantNotRemembered(t, err, ReasonBadKey)
		wantFailure(t, s.Put("h1", ferrante()), "replacing the damaged key file")
	})
	t.Run("record is a folder with files in it", func(t *testing.T) {
		s, dir := newStore(t)
		put(t, s, "h1", ferrante())
		fullFolder(t, recordFile(dir, "h1"))
		_, err := s.Get("h1")
		wantNotRemembered(t, err, ReasonDamaged)
		wantFailure(t, s.Put("h1", ferrante()), "saving the remembered numbers")
		wantFailure(t, s.Delete("h1"), "forgetting the remembered numbers")
		if l := leftovers(t, dir); len(l) > 0 {
			t.Fatalf("a failed save left temporary files: %v", l)
		}
	})
}

func TestOldPINsLeftOut(t *testing.T) {
	s, _ := newStore(t)
	put(t, s, "h1", ferrante()) // Harold's PIN for 2026, Maria's for 2027
	put(t, s, "h2", Record{PINs: map[string]PIN{"taxpayer": {PIN: "246810"}}})

	s.now = func() time.Time { return time.Date(2027, time.January, 15, 9, 0, 0, 0, time.Local) }
	want := ferranteSaved()
	delete(want.PINs, "taxpayer")
	wantRecord(t, get(t, s, "h1"), want)
	m, err := s.Masked("h1")
	if err != nil || len(m.PINs) != 1 || m.PINs["spouse"].Year != 2027 {
		t.Fatalf("masked in 2027: %+v, %v", m, err)
	}
	_, err = s.Get("h2")
	wantNotRemembered(t, err, ReasonNone)

	s.now = func() time.Time { return time.Date(2028, time.January, 2, 9, 0, 0, 0, time.Local) }
	want.PINs = nil
	wantRecord(t, get(t, s, "h1"), want)
}

func TestPermissions(t *testing.T) {
	if !checkPerms {
		t.Skip("no permission bits on this system")
	}
	s, dir := newStore(t)
	put(t, s, "h1", ferrante())
	wantPerm(t, dir, 0o700)
	wantPerm(t, keyFile(dir), 0o600)
	wantPerm(t, filepath.Join(dir, "identity"), 0o700)
	wantPerm(t, recordFile(dir, "h1"), 0o600)

	// Files and folders that others can read (made by hand, or by a copy) are
	// made private again.
	os.Chmod(filepath.Join(dir, "identity"), 0o755)
	os.Chmod(keyFile(dir), 0o644)
	os.Chmod(recordFile(dir, "h1"), 0o644)
	get(t, s, "h1")
	wantPerm(t, keyFile(dir), 0o600)
	put(t, s, "h1", ferrante())
	wantPerm(t, filepath.Join(dir, "identity"), 0o700)
	wantPerm(t, recordFile(dir, "h1"), 0o600)
	wantPerm(t, keyFile(dir), 0o600)

	// A data folder made earlier by the household store keeps its own permissions.
	other := filepath.Join(t.TempDir(), "data")
	os.Mkdir(other, 0o700)
	put(t, openStore(t, other), "h1", ferrante())
	wantPerm(t, other, 0o700)
	wantPerm(t, keyFile(other), 0o600)
}

func TestPrintingHidesValues(t *testing.T) {
	r := ferranteSaved()
	parts := []any{r, *r, r.Numbers, &r.Numbers, r.PINs, r.Bank, *r.Bank, r.PINs["spouse"]}
	var log bytes.Buffer
	for _, h := range []slog.Handler{slog.NewJSONHandler(&log, nil), slog.NewTextHandler(&log, nil)} {
		l := slog.New(h)
		for _, p := range parts {
			l.Info("saving", "value", p)
		}
		l.Info("saving", slog.Group("g", "numbers", r.Numbers, "pins", r.PINs))
	}
	out := []string{log.String(), fmt.Sprint(parts...), fmt.Sprintln(parts...)}
	// every verb, even those meant for numbers, and the parts inside other values
	for _, verb := range []string{"%v", "%+v", "%#v", "%s", "%q", "%d", "%x", "%X", "%o", "%b", "%t", "%e", "%U", "%c", "%08v", "%-30s"} {
		for _, p := range parts {
			out = append(out, fmt.Sprintf(verb, p))
		}
		out = append(out, fmt.Sprintf(verb, []Record{*r}), fmt.Sprintf(verb, map[string]*Record{"h1": r}),
			fmt.Sprintf(verb, struct{ R Record }{*r}), fmt.Sprintf(verb, []Numbers{r.Numbers}))
	}
	out = append(out, fmt.Errorf("saving %v: %w", r, errors.New("disk full")).Error())
	for _, s := range out {
		noValues(t, "printing a record", s)
	}
	if s := fmt.Sprint(*r); s != "identity record (4 numbers, a bank account, 2 PINs; values hidden)" {
		t.Fatalf("String() = %q", s)
	}
	if s := fmt.Sprint(r.Numbers); s != "identity numbers (4, values hidden)" {
		t.Fatalf("Numbers prints as %q", s)
	}
}

func TestNotRememberedMessages(t *testing.T) {
	for _, reason := range []string{ReasonNone, ReasonNoKey, ReasonBadKey, ReasonOtherKey, ReasonDamaged, ReasonNewer} {
		err := notRemembered(reason)
		if !strings.HasPrefix(err.Error(), "identity numbers are not remembered on this computer (") || !strings.Contains(err.Error(), reason) {
			t.Errorf("message %q", err.Error())
		}
	}
}

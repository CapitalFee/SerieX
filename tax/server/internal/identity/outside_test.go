package identity

import (
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// Round 2: the numbers of people outside the household that some forms print (decision 4 of the
// round-2 brief), identity protection PINs shown without a digit (decision 3), one Store per data
// folder, and forgetting a deleted household.

func TestOutsideNumbers(t *testing.T) {
	s, dir := newStore(t)
	rec := ferrante()
	rec.Outside = Outside{
		OutsideFormerSpouse:        "456-78-9012",
		OutsideAlimony + "pay1":    "456 78 9012", // the same former spouse, paid alimony
		OutsideMortgagePayee:       "567890123",
		OutsideCareProvider + "c2": "978-81-2345", // an ITIN
		OutsideCareProvider + "c3": "  ",          // left blank to write by hand
	}
	put(t, s, "h1", rec)
	got := get(t, s, "h1")
	want := Outside{"formerSpouse": "456789012", "alimony:pay1": "456789012", "mortgagePayee": "567890123", "careProvider:c2": "978812345"}
	if !reflect.DeepEqual(got.Outside, want) {
		t.Fatalf("outside numbers %v, want %v", dump(got), want)
	}
	// They are encrypted like the rest: no value in the file.
	file := readFile(t, recordFile(dir, "h1"))
	for _, v := range []string{"456789012", "567890123", "978812345", "9012", "2345"} {
		if strings.Contains(string(file), v) {
			t.Fatalf("the record file shows %q", v)
		}
	}
	m, err := s.Masked("h1")
	if err != nil {
		t.Fatal(err)
	}
	wantMasked := map[string]MaskedNumber{
		"formerSpouse":    {Kind: KindSSN, Ending: "9012"},
		"alimony:pay1":    {Kind: KindSSN, Ending: "9012"},
		"mortgagePayee":   {Kind: KindSSN, Ending: "0123"},
		"careProvider:c2": {Kind: KindITIN, Ending: "2345"},
	}
	if !reflect.DeepEqual(m.Outside, wantMasked) {
		t.Fatalf("masked outside %+v", m.Outside)
	}
	b, _ := json.Marshal(m)
	noValuesIn(t, "the masked record", b)
	for _, v := range []string{"456789012", "567890123", "978812345"} {
		if strings.Contains(string(b), v) {
			t.Fatalf("masked JSON shows %q", v)
		}
	}
	// A record holding only outside numbers is still a record.
	put(t, s, "h2", Record{Outside: Outside{OutsideFormerSpouse: "456-78-9012"}})
	if r := get(t, s, "h2"); r.Outside[OutsideFormerSpouse] != "456789012" {
		t.Fatalf("h2 %s", dump(r))
	}
	// Printing a record never shows them.
	for _, out := range []string{fmt.Sprint(got), fmt.Sprintf("%+v", got.Outside), fmt.Sprintf("%#v", *got)} {
		if strings.Contains(out, "456789012") {
			t.Fatalf("printed record shows a number: %s", out)
		}
	}
}

func TestOutsideNumbersRefused(t *testing.T) {
	s, _ := newStore(t)
	for _, c := range []struct {
		key, value, field, words string
	}{
		{"neighbor", "456-78-9012", "outside", "former spouse, an alimony recipient"},
		{"alimony:", "456-78-9012", "outside", "former spouse"},
		{"alimony:Bad_Id", "456-78-9012", "outside", "former spouse"},
		{OutsideFormerSpouse, "45-6789012", "outside.formerSpouse", "9 digits"},
		{OutsideMortgagePayee, "666-12-3456", "outside.mortgagePayee", "never starts with 000 or 666"},
		{OutsideCareProvider + "c1", "912-93-4567", "outside.careProvider:c1", "only for a child being adopted"},
		{OutsideAlimony + "p1", "123-45-6789", "outside.alimony:p1", "someone in your household"}, // Harold's own number
	} {
		rec := ferrante()
		rec.Outside = Outside{c.key: c.value}
		err := s.Put("h1", rec)
		var fe *FieldError
		if !errors.As(err, &fe) || fe.Field != c.field || !strings.Contains(fe.Message, c.words) {
			t.Errorf("%s=%q: %v (field %q)", c.key, c.value, err, fieldOf(err))
			continue
		}
		if strings.Contains(fe.Message, strings.ReplaceAll(c.value, "-", "")) || strings.Contains(fe.Message, c.value) {
			t.Errorf("message repeats the value: %s", fe.Message)
		}
	}
	too := Outside{}
	for i := 0; i <= maxPeople; i++ {
		too[fmt.Sprintf("careProvider:c%d", i)] = ""
	}
	if err := s.Put("h1", Record{Outside: too}); fieldOf(err) != "outside" {
		t.Errorf("too many outside numbers: %v", err)
	}
}

func fieldOf(err error) string {
	var fe *FieldError
	if errors.As(err, &fe) {
		return fe.Field
	}
	return ""
}

// Identity protection PINs show no digit on screen, only their year.
func TestMaskedPINHasNoDigits(t *testing.T) {
	s, _ := newStore(t)
	put(t, s, "h1", ferrante())
	m, err := s.Masked("h1")
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(m.PINs, map[string]MaskedPIN{"taxpayer": {Year: 2026}, "spouse": {Year: 2027}}) {
		t.Fatalf("PINs %+v", m.PINs)
	}
	b, _ := json.Marshal(m.PINs)
	for _, d := range []string{"810", "790", "246", "135"} {
		if strings.Contains(string(b), d) {
			t.Fatalf("masked PINs show %q: %s", d, b)
		}
	}
}

// For returns one Store per data folder, and Forget removes a household's numbers from it.
func TestForAndForget(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "data")
	a, err := For(dir)
	if err != nil {
		t.Fatal(err)
	}
	b, err := For(dir + string(filepath.Separator) + ".")
	if err != nil || a != b {
		t.Fatalf("For gave two stores for one folder (%v)", err)
	}
	other, err := For(filepath.Join(t.TempDir(), "other"))
	if err != nil || other == a {
		t.Fatalf("For gave one store for two folders (%v)", err)
	}
	if err := a.Put("h1", ferrante()); err != nil {
		t.Fatal(err)
	}
	if err := a.Put("h2", ferrante()); err != nil {
		t.Fatal(err)
	}
	if err := Forget(dir, "h1"); err != nil {
		t.Fatal(err)
	}
	if _, err := a.Get("h1"); !errors.Is(err, ErrNotRemembered) {
		t.Fatalf("h1 still remembered: %v", err)
	}
	if exists(recordFile(dir, "h1")) {
		t.Fatal("h1's record file is still there")
	}
	if _, err := a.Get("h2"); err != nil {
		t.Fatalf("h2 forgotten too: %v", err)
	}
	if err := Forget(dir, "h1"); err != nil {
		t.Fatalf("forgetting twice: %v", err)
	}
	if err := Forget(dir, "../h2"); !errors.Is(err, ErrBadHousehold) {
		t.Fatalf("bad id: %v", err)
	}
}

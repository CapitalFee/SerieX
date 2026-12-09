package forms

import (
	"bytes"
	"context"
	"errors"
	"math"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

func revisions(t *testing.T) []*Revision {
	t.Helper()
	revs, err := Revisions()
	if err != nil {
		t.Fatal(err)
	}
	return revs
}

// Every embedded map must match its PDF: each mapped field exists with the same type, page,
// position, length, comb and check box state; keys are unique; every PDF field has a row (mapped
// or "-"); read-only fields are never mapped as boxes to fill; the checksum is the one recorded.
func TestMapsMatchTheirPDFs(t *testing.T) {
	revs := revisions(t)
	if len(revs) != 55 {
		t.Errorf("%d revisions embedded, want 55 (28 for 2025, 2 final and 25 draft for 2026)", len(revs))
	}
	fields := 0
	for _, r := range revs {
		problems, err := CheckMap(context.Background(), r, r.PDF())
		if err != nil {
			t.Fatalf("%s: %v", r.ID(), err)
		}
		for _, p := range problems {
			t.Errorf("%s: %s", r.ID(), p)
		}
		keys := map[string]bool{}
		for _, f := range r.Fields {
			fields++
			if f.Ignored() {
				continue
			}
			if keys[f.Key] {
				t.Errorf("%s: key %s twice", r.ID(), f.Key)
			}
			keys[f.Key] = true
			if f.Label == "" {
				t.Errorf("%s: key %s has no label", r.ID(), f.Key)
			}
		}
	}
	t.Logf("%d revisions, %d fields checked against their PDFs", len(revs), fields)
}

// Writing a parsed map gives back the same bytes, so cmd/formtool writes exactly the format the
// catalog reads.
func TestMapRoundTrip(t *testing.T) {
	for _, r := range revisions(t) {
		orig, err := irsFS.ReadFile("irs/" + r.Revision + "/" + r.Form + ".tsv")
		if err != nil {
			t.Fatal(err)
		}
		var buf bytes.Buffer
		if err := r.WriteMap(&buf); err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(buf.Bytes(), orig) {
			t.Errorf("%s: written map differs from the embedded file", r.ID())
		}
	}
}

func TestParseMapErrors(t *testing.T) {
	head := "@form\tf1040\n@revision\t2025\n@title\tForm 1040\n@status\tfinal\n@taxYear\t2025\n@years\t2025\n" +
		"@sha256\tx\n@pages\t2\n@pdfPages\t2\n@coverPages\t0\n@printPages\t1 2\n" + strings.Join(mapColumns, "\t") + "\n"
	row := func(cols ...string) string { return strings.Join(cols, "\t") + "\n" }
	ok := row("1a", "A[0].f1[0]", "amount", "1", "1 2 3 4", "0", "", "", "", "Wages", "")
	if _, err := ParseMap([]byte(head + ok)); err != nil {
		t.Fatalf("good map refused: %v", err)
	}
	cases := map[string]string{
		"duplicate key":     ok + row("1a", "A[0].f2[0]", "amount", "1", "1 2 3 4", "0", "", "", "", "x", ""),
		"duplicate field":   ok + row("1b", "A[0].f1[0]", "amount", "1", "1 2 3 4", "0", "", "", "", "x", ""),
		"unknown kind":      row("1a", "A[0].f1[0]", "money", "1", "1 2 3 4", "0", "", "", "", "x", ""),
		"check without on":  row("c", "A[0].c1[0]", "check", "1", "1 2 3 4", "0", "", "", "", "x", ""),
		"on for text":       row("t", "A[0].t1[0]", "text", "1", "1 2 3 4", "0", "", "1", "", "x", ""),
		"comb without max":  row("s", "A[0].s1[0]", "ssn", "1", "1 2 3 4", "0", "comb", "", "", "x", ""),
		"unknown option":    row("1a", "A[0].f1[0]", "amount", "1", "1 2 3 4", "0", "", "", "bold", "x", ""),
		"page past the end": row("1a", "A[0].f1[0]", "amount", "3", "1 2 3 4", "0", "", "", "", "x", ""),
		"short row":         "1a\tA[0].f1[0]\tamount\n",
		"bad rect":          row("1a", "A[0].f1[0]", "amount", "1", "1 2 3", "0", "", "", "", "x", ""),
		"minus and parens":  row("1a", "A[0].f1[0]", "amount", "1", "1 2 3 4", "0", "", "", "minus printed-parens", "x", ""),
	}
	for name, body := range cases {
		if _, err := ParseMap([]byte(head + body)); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	if _, err := ParseMap([]byte(strings.Replace(head, "@status\tfinal", "@status\tmaybe", 1) + ok)); err == nil {
		t.Error("bad status accepted")
	}
	if _, err := ParseMap([]byte(strings.Replace(head, "@printPages\t1 2", "@printPages\t2 1", 1) + ok)); err == nil {
		t.Error("print pages out of order accepted")
	}
	// A formtool suggestion parses, but the catalog refuses the map.
	r, err := ParseMap([]byte(head + row("?1a", "A[0].f1[0]", "amount", "1", "1 2 3 4", "0", "", "", "", "Wages", "")))
	if err != nil {
		t.Fatalf("map with a suggested key refused by the parser: %v", err)
	}
	if u := r.Unreviewed(); len(u) != 1 || u[0] != "?1a" {
		t.Errorf("unreviewed keys %v", u)
	}
}

func TestKnownFormsAreInAttachmentOrder(t *testing.T) {
	if len(knownForms) != 28 {
		t.Errorf("%d known forms, want the 28 of the brief", len(knownForms))
	}
	if knownForms[0].ID != "f1040" {
		t.Fatal("Form 1040 must come first")
	}
	type seq struct {
		n      int
		suffix string
	}
	parse := func(s string) seq {
		i := 0
		for i < len(s) && s[i] >= '0' && s[i] <= '9' {
			i++
		}
		n, _ := strconv.Atoi(s[:i])
		return seq{n, s[i:]}
	}
	prev := seq{-1, ""}
	attached := true
	for _, f := range knownForms[1:] {
		if !f.Attached {
			attached = false
			if f.Sequence != "" {
				t.Errorf("%s is not attached but has sequence %s", f.ID, f.Sequence)
			}
			continue
		}
		if !attached {
			t.Errorf("%s is attached but listed after forms that are not", f.ID)
		}
		s := parse(f.Sequence)
		if s.n < prev.n || s.n == prev.n && s.suffix <= prev.suffix {
			t.Errorf("%s (sequence %s) is out of order", f.ID, f.Sequence)
		}
		prev = s
	}
}

// Each embedded file is a real IRS form: the printed page shows the form name, its subtitle, the
// tax year (or revision date) and the attachment sequence number; drafts start with the IRS cover
// sheet when the map says so and print the draft marks.
func TestEmbeddedFilesAreTheIRSForms(t *testing.T) {
	requirePoppler(t)
	space := regexp.MustCompile(`\s+`)
	norm := func(s string) string {
		s = strings.NewReplacer("—", "-", "–", "-", "’", "'").Replace(s)
		return strings.ToLower(space.ReplaceAllString(s, " "))
	}
	for _, r := range revisions(t) {
		info, _ := Info(r.Form)
		path := writeTemp(t, r.Form+".pdf", r.PDF())
		first := r.CoverPages + 1
		if r.Form == "f1040es" {
			first = r.PrintPages[0] // the instructions come first; check the worksheet page
		}
		text := norm(pageText(t, path, first))
		if r.Form == "f1040es" {
			text += norm(pageText(t, path, 1))
		}
		year := strconv.Itoa(r.TaxYear)
		if r.Form == "f8283" {
			year = "rev. december 2025"
		}
		if !strings.Contains(text, year) {
			t.Errorf("%s: page %d does not show %q", r.ID(), first, year)
		}
		name := strings.ToLower(info.Title)
		if strings.HasPrefix(name, "schedule ") { // printed as "SCHEDULE D (Form 1040)", often on two lines
			name = strings.Fields(name)[0] + " " + strings.Fields(name)[1]
		}
		if r.Form == "f1040es" || r.Form == "f1040v" || r.Form == "f4868" || r.Form == "f1040" {
			name = strings.TrimPrefix(name, "form ")
		}
		if !strings.Contains(text, name) {
			t.Errorf("%s: page %d does not show the form name %q", r.ID(), first, name)
		}
		squeeze := func(s string) string { return strings.ReplaceAll(norm(s), " ", "") }
		if !strings.Contains(squeeze(pageRawText(t, path, first)), squeeze(info.Name)) && r.Form != "f1040v" && r.Form != "f1040es" {
			t.Errorf("%s: page %d does not show the subtitle %q", r.ID(), first, info.Name)
		}
		if info.Sequence != "" && !strings.Contains(text, "sequence no. "+strings.ToLower(info.Sequence)) {
			t.Errorf("%s: page %d does not show attachment sequence %s", r.ID(), first, info.Sequence)
		}
		if r.Draft() {
			if !strings.Contains(text, "draft") {
				t.Errorf("%s: draft page does not show the IRS draft mark", r.ID())
			}
			if r.CoverPages > 0 && !strings.Contains(norm(pageText(t, path, 1)), "the draft you are looking for begins on the next page") {
				t.Errorf("%s: page 1 is not the IRS draft cover sheet", r.ID())
			}
		} else if strings.Contains(text, "do not file") {
			t.Errorf("%s: a final revision prints a draft mark", r.ID())
		}
	}
}

func TestLookup(t *testing.T) {
	for _, info := range Known() {
		r, err := Lookup(2025, info.ID)
		if err != nil {
			t.Fatalf("2025 %s: %v", info.ID, err)
		}
		if r.Revision != "2025" || r.Draft() {
			t.Errorf("2025 %s: got %s", info.ID, r.ID())
		}
	}
	want2026 := map[string]string{"f1040": "2026dft", "f1040sd": "2026dft", "f8949": "2026dft", "f1040s8": "2026dft",
		"f1040sc": "2026", "f1040es": "2026", "f8283": "2025"}
	for form, rev := range want2026 {
		r, err := Lookup(2026, form)
		if err != nil {
			t.Fatalf("2026 %s: %v", form, err)
		}
		if r.Revision != rev {
			t.Errorf("2026 %s: got revision %s, want %s", form, r.Revision, rev)
		}
		if r.Draft() != strings.HasSuffix(rev, "dft") {
			t.Errorf("2026 %s: draft is %v", form, r.Draft())
		}
	}
	entries, err := ForYear(2026)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if e.Missing != "" || e.Revision == "" {
			t.Errorf("2026 %s: %+v", e.ID, e)
		}
	}
	// 2027 is for planning only: no form, and the reason says so.
	entries, err = ForYear(2027)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if e.Revision != "" || !strings.Contains(e.Missing, "can only be planned") {
			t.Errorf("2027 %s: %+v", e.ID, e)
		}
	}
	_, err = Lookup(2027, "f1040")
	var missing *MissingError
	if !errors.As(err, &missing) || !missing.NoForms || missing.Year != 2027 {
		t.Errorf("2027 Form 1040: %v", err)
	}
	if _, err := Lookup(2026, "f9999"); !errors.Is(err, ErrUnknownForm) {
		t.Errorf("unknown form: %v", err)
	}
}

// The selection rules, on revision lists built for the test: a final revision beats a draft,
// another year's form is never used, and a form missing in a year that has others is reported.
func TestLookupRules(t *testing.T) {
	rev := func(form, revision, status string, taxYear int, years ...int) *Revision {
		return &Revision{Form: form, Revision: revision, Status: status, TaxYear: taxYear, Years: years}
	}
	c, err := newCatalog([]*Revision{
		rev("f1040", "2025", StatusFinal, 2025, 2025),
		rev("f1040", "2026dft", StatusDraft, 2026, 2026),
		rev("f1040", "2026", StatusFinal, 2026, 2026),
		rev("f1040sd", "2025", StatusFinal, 2025, 2025),
		rev("f8283", "2025", StatusFinal, 2025, 2025, 2026),
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		year       int
		form, want string
	}{{2025, "f1040", "2025"}, {2026, "f1040", "2026"}, {2026, "f8283", "2025"}, {2025, "f8283", "2025"}} {
		r, err := c.lookup(tc.year, tc.form)
		if err != nil || r.Revision != tc.want {
			t.Errorf("%d %s: got %v %v, want %s", tc.year, tc.form, r, err, tc.want)
		}
	}
	_, err = c.lookup(2026, "f1040sd")
	var missing *MissingError
	if !errors.As(err, &missing) || missing.NoForms {
		t.Errorf("2026 Schedule D must be missing, not substituted: %v", err)
	} else if !strings.Contains(err.Error(), "not released") {
		t.Errorf("message: %v", err)
	}
	if _, err := newCatalog([]*Revision{rev("f9999", "2025", StatusFinal, 2025, 2025)}); !errors.Is(err, ErrUnknownForm) {
		t.Errorf("unknown form accepted: %v", err)
	}
}

// The comb geometry in the maps matches the XFA templates of the 2025 forms, and the XFA reader
// finds a tooltip for every mapped field of a 2025-style form (this is what cmd/formtool relies on
// for the 2026 final forms).
func TestXFATemplates(t *testing.T) {
	for _, r := range revisions(t) {
		xfa, err := XFAFields(context.Background(), r.PDF())
		if err != nil {
			t.Fatalf("%s: %v", r.ID(), err)
		}
		if r.XFA != (xfa != nil) {
			t.Errorf("%s: map says xfa=%v, PDF has an XFA template: %v", r.ID(), r.XFA, xfa != nil)
		}
		for _, f := range r.Fields {
			if xfa == nil {
				if f.CombWidth > 0 { // the 2026 drafts reuse the 2025 geometry of the same box
					old, err := Lookup(2025, r.Form)
					if err != nil {
						t.Fatal(err)
					}
					of, ok := old.Field(f.Key)
					if !ok || of.CombWidth != f.CombWidth || math.Abs((of.Rect[2]-of.Rect[0])-(f.Rect[2]-f.Rect[0])) > 0.5 {
						t.Errorf("%s %s: combwidth %v has no matching 2025 box", r.ID(), f.Key, f.CombWidth)
					}
				}
				continue
			}
			x := xfa[f.Name]
			if x == nil {
				t.Errorf("%s: field %s is not in the XFA template", r.ID(), f.Name)
				continue
			}
			if x.Tooltip == "" && !f.Ignored() {
				t.Errorf("%s: field %s has no XFA tooltip", r.ID(), f.Name)
			}
			want := 0.0
			if f.Comb && x.MarginLeft > 0 {
				want = round2(f.Rect[2] - f.Rect[0] - x.MarginLeft)
			}
			if math.Abs(want-f.CombWidth) > 0.05 {
				t.Errorf("%s %s: combwidth %v, the XFA template gives %v", r.ID(), f.Key, f.CombWidth, want)
			}
		}
	}
}

func TestFormatAmount(t *testing.T) {
	plain, minusF, parens := &Field{}, &Field{Minus: true}, &Field{PrintedParens: true}
	for _, tc := range []struct {
		v    int64
		f    *Field
		want string
	}{
		{0, plain, "0"}, {7, plain, "7"}, {999, plain, "999"}, {1000, plain, "1,000"}, {152340, plain, "152,340"},
		{1234567, plain, "1,234,567"}, {-1250, plain, "(1,250)"}, {-1250, minusF, "-1,250"}, {-1250, parens, "1,250"},
		{1250, parens, "1,250"}, {1250, minusF, "1,250"}, {-9223372036854775808, plain, "(9,223,372,036,854,775,808)"},
	} {
		if got := formatAmount(tc.v, tc.f); got != tc.want {
			t.Errorf("formatAmount(%d, %+v) = %q, want %q", tc.v, *tc.f, got, tc.want)
		}
	}
}

func TestFormatText(t *testing.T) {
	combSSN := &Field{Kind: KindSSN, Comb: true, MaxLen: 9}
	plainSSN := &Field{Kind: KindSSN, MaxLen: 11}
	shortSSN := &Field{Kind: KindSSN, MaxLen: 3}
	combDigits := &Field{Kind: KindDigits, Comb: true, MaxLen: 9}
	combText := &Field{Kind: KindText, Comb: true, MaxLen: 17}
	text := &Field{Kind: KindText}
	for _, tc := range []struct {
		v    string
		f    *Field
		want string
	}{
		{"123-45-6789", combSSN, "123456789"}, {"123 45 6789", combSSN, "123456789"}, {"123456789", plainSSN, "123-45-6789"},
		{"123-45-6789", plainSSN, "123-45-6789"}, {"Applied for", plainSSN, "Applied for"}, {"123", shortSSN, "123"},
		{"021-000-021", combDigits, "021000021"}, {"1234 5678-9", combText, "12345678-9"}, {"  O'Neil & Sons  ", text, "O'Neil & Sons"},
	} {
		if got := formatText(tc.v, tc.f); got != tc.want {
			t.Errorf("formatText(%q, %+v) = %q, want %q", tc.v, *tc.f, got, tc.want)
		}
	}
}

func TestToWinAnsi(t *testing.T) {
	for _, tc := range []struct {
		in, out string
		lossy   bool
	}{
		{"JOHN O'NEIL", "JOHN O'NEIL", false},
		{"JOSÉ MUÑOZ", "JOSÉ MUÑOZ", false}, // Latin-1 letters print as they are
		{"NGUYỄN THỊ", "NGUYEN THI", true},
		{"ŁUKASZ ŻÓŁW", "LUKASZ ZÓLW", true},
		{"Nguyễn", "Nguyen", true}, // combining accents dropped
		{"李 Ω", "? ?", true},
		{"1–2 − 3", "1–2 - 3", true}, // en dash is in WinAnsi, the minus sign is not
	} {
		b, lossy := toWinAnsi(tc.in)
		if got := winAnsiString(b); got != tc.out || lossy != tc.lossy {
			t.Errorf("toWinAnsi(%q) = %q %v, want %q %v", tc.in, got, lossy, tc.out, tc.lossy)
		}
	}
	if len(latinExtA) != 0x80 || len(vietnamese) != 0x1EF9-0x1EA0+1 {
		t.Fatalf("fold tables have %d and %d letters", len(latinExtA), len(vietnamese))
	}
}

package forms

import (
	"context"
	"fmt"
	"strings"
	"testing"
)

// sampleInstance gives every fillable box of a revision a value made from its row number (unique
// on the form) and returns the text each box must show. Check boxes map to "check".
func sampleInstance(r *Revision) (Instance, map[*Field]string) {
	in := Instance{Form: r.Form, Lines: map[string]int64{}, Text: map[string]string{}, Checks: map[string]bool{}}
	for p := 1; p <= r.Pages; p++ {
		in.Pages = append(in.Pages, p)
	}
	digits := func(n, l int) string {
		s := fmt.Sprintf("%09d", n*7919+12345)
		return s[len(s)-l:]
	}
	want := map[*Field]string{}
	for i, f := range r.Fields {
		if f.Ignored() || f.KeepEmpty || f.Placeholder {
			continue
		}
		n := i + 1
		var s string
		switch f.Kind {
		case KindCheck:
			in.Checks[f.Key] = true
			want[f] = "check"
			continue
		case KindAmount:
			v := int64(1000 + n*37)
			if n%3 == 0 {
				v = -v // shows the three ways of writing a negative amount
			}
			in.Lines[f.Key] = v
			want[f] = formatAmount(v, f)
			continue
		case KindSSN:
			if f.MaxLen > 0 && f.MaxLen < 9 {
				s = digits(n, f.MaxLen)
			} else {
				s = fmt.Sprintf("%03d-%02d-%04d", 100+n%800, 10+n%89, 1000+n)
			}
		case KindDigits:
			s = digits(n, max(1, min(f.MaxLen, 6)))
			if f.MaxLen == 0 {
				s = digits(n, 3)
			}
		case KindDate:
			s = fmt.Sprintf("%02d/%02d/2026", 1+n%12, 1+n%28)
			if f.MaxLen > 0 && f.MaxLen < len(s) {
				s = digits(n, f.MaxLen)
			}
		default:
			s = fmt.Sprintf("T%d", n)
			if f.MaxLen > 0 && f.MaxLen < len(s) {
				s = digits(n, f.MaxLen)
			}
		}
		in.Text[f.Key] = s
		want[f] = formatText(s, f)
	}
	return in, want
}

// checkOnlyConflicts fails on any warning except the one for boxes of a "check only one" group,
// which the sample instance checks all at once on purpose.
func checkOnlyConflicts(t *testing.T, r *Revision, res *Result) {
	t.Helper()
	for _, is := range res.Issues {
		if is.Warning && is.Code != IssueConflictingChecks {
			t.Errorf("%s: unexpected warning %+v", r.ID(), is)
		}
	}
}

// Every box of every embedded form is filled by its line key; the final copy, read back with
// pdftotext, shows each value inside its own box (and nothing in the boxes that must stay empty).
func TestFillEveryFormFinal(t *testing.T) {
	requirePoppler(t)
	c := context.Background()
	total := 0
	for _, r := range revisions(t) {
		in, want := sampleInstance(r)
		res, err := r.Fill(c, in, Options{Meta: Meta{Title: r.ID()}})
		if err != nil {
			t.Fatalf("%s: %v", r.ID(), err)
		}
		checkOnlyConflicts(t, r, res)
		if res.Pages != r.Pages || len(res.Parts) != 1 || res.Parts[0].Pages != r.Pages {
			t.Errorf("%s: %d pages, parts %+v; want %d", r.ID(), res.Pages, res.Parts, r.Pages)
		}
		if res.Draft != r.Draft() {
			t.Errorf("%s: draft stamp %v", r.ID(), res.Draft)
		}
		out := bboxPages(t, writeTemp(t, "filled.pdf", res.PDF))
		blank := bboxPages(t, writeTemp(t, "blank.pdf", r.PDF()))
		if len(out) != r.Pages {
			t.Fatalf("%s: pdftotext sees %d pages, want %d", r.ID(), len(out), r.Pages)
		}
		filled := 0
		for _, f := range r.Fields {
			if f.Ignored() {
				continue
			}
			got := valueText(out[f.Page-1].charsIn(f.Rect), blank[f.Page-1+r.CoverPages].charsIn(f.Rect))
			w, ok := want[f]
			switch {
			case !ok: // keep-empty and placeholder boxes
				if got != "" {
					t.Errorf("%s %s: box that must stay empty shows %q", r.ID(), f.Key, got)
				}
			case w == "check":
				if got == "" {
					t.Errorf("%s %s: check box shows no mark", r.ID(), f.Key)
				}
			case got != strings.ReplaceAll(w, " ", ""):
				t.Errorf("%s %s (%s, page %d): shows %q, want %q", r.ID(), f.Key, f.Kind, f.Page, got, w)
			}
			if ok {
				filled++
			}
		}
		if res.Parts[0].Filled != filled {
			t.Errorf("%s: report says %d boxes filled, want %d", r.ID(), res.Parts[0].Filled, filled)
		}
		total += filled
	}
	t.Logf("%d boxes filled and read back", total)
}

// The editable copy keeps the fields: each filled field holds its value, has its own appearance,
// and each check box is set to its checked state.
func TestFillEveryFormEditable(t *testing.T) {
	c := context.Background()
	for _, r := range revisions(t) {
		in, want := sampleInstance(r)
		res, err := r.Fill(c, in, Options{Mode: Editable})
		if err != nil {
			t.Fatalf("%s: %v", r.ID(), err)
		}
		checkOnlyConflicts(t, r, res)
		d, err := openDoc(c, res.PDF)
		if err != nil {
			t.Fatalf("%s: %v", r.ID(), err)
		}
		if d.ctx.PageCount != r.Pages {
			t.Errorf("%s: %d pages, want %d", r.ID(), d.ctx.PageCount, r.Pages)
		}
		if _, xfa := d.ctx.Form.Find("XFA"); xfa {
			t.Errorf("%s: the XFA layer is still there", r.ID())
		}
		if _, perms := d.ctx.RootDict.Find("Perms"); perms {
			t.Errorf("%s: the usage-rights signature is still there", r.ID())
		}
		for f, w := range want {
			pf := d.byName[f.Name]
			if pf == nil {
				t.Errorf("%s %s: field %s missing from the editable copy", r.ID(), f.Key, f.Name)
				continue
			}
			if w == "check" {
				v, _ := nameOf(d.ctx, pf.dict["V"])
				as, _ := nameOf(d.ctx, pf.widgets[0].dict["AS"])
				if v != f.On || as != f.On {
					t.Errorf("%s %s: check box V=%q AS=%q, want %q", r.ID(), f.Key, v, as, f.On)
				}
				continue
			}
			v, _ := stringOf(d.ctx, pf.dict["V"])
			if v != w {
				t.Errorf("%s %s: value %q, want %q", r.ID(), f.Key, v, w)
			}
			if _, ok := pf.widgets[0].dict.Find("AP"); !ok {
				t.Errorf("%s %s: no appearance", r.ID(), f.Key)
			}
		}
		// Boxes that were not given a value stay empty.
		for _, f := range r.Fields {
			if _, filled := want[f]; filled || f.Kind == KindCheck || f.Ignored() {
				continue
			}
			if pf := d.byName[f.Name]; pf != nil {
				if v, ok := stringOf(d.ctx, pf.dict["V"]); ok && v != "" {
					t.Errorf("%s %s: box left empty holds %q", r.ID(), f.Key, v)
				}
			}
		}
	}
}

func fill1040(t *testing.T, year int, in Instance, opt Options) *Result {
	t.Helper()
	in.Form = "f1040"
	res, err := Fill(context.Background(), year, in, opt)
	if err != nil {
		t.Fatal(err)
	}
	return res
}

func issueCodes(res *Result) map[string]Issue {
	m := map[string]Issue{}
	for _, is := range res.Issues {
		m[is.Key+" "+is.Code] = is
	}
	return m
}

// The report tells about every value that was not printed as given.
func TestIssues(t *testing.T) {
	in := Instance{
		Lines: map[string]int64{
			"1a":                1000,
			"99z":               5,     // no such line
			"filing_status.mfj": 1,     // a number for a check box
			"ws.agi_worksheet":  12345, // worksheet value: ignored without a word
		},
		Text: map[string]string{
			"1a":              "SEE STATEMENT",                                       // given twice
			"name.first_mi":   "NGUYỄN 李",                                            // replaced characters
			"name.last":       "WOLFESCHLEGELSTEINHAUSENBERGERDORFF-VONHOHENZOLLERN", // shrinks to fit
			"address.street":  strings.Repeat("VERY LONG STREET NAME ", 8),           // too long even when shrunk
			"ssn":             "1234567890",                                          // one digit too many for the 9 cells
			"tax_year.end_yy": "2027",                                                // the box allows 2 characters
		},
		Checks: map[string]bool{"1a": true}, // a check for an amount box
	}
	res := fill1040(t, 2025, in, Options{})
	got := issueCodes(res)
	r1040, err := Lookup(2025, "f1040")
	if err != nil {
		t.Fatal(err)
	}
	if m := got["name.first_mi "+IssueCharsReplaced].Message; !strings.HasPrefix(m, `The box "Your first name and middle initial"`) {
		t.Errorf("message does not name the box by its label: %s", m)
	}
	for _, want := range []struct {
		key, code string
		warning   bool
	}{
		{"99z", IssueUnknownKey, true},
		{"filing_status.mfj", IssueWrongKind, true},
		{"1a", IssueWrongKind, true},
		{"1a", IssueDuplicateKey, true},
		{"name.first_mi", IssueCharsReplaced, true},
		{"name.last", IssueFontShrunk, false},
		{"address.street", IssueTooLong, true},
		{"ssn", IssueTooLong, true},
		{"tax_year.end_yy", IssueTooLong, true},
	} {
		is, ok := got[want.key+" "+want.code]
		if !ok {
			t.Errorf("no %s issue for %s; issues: %+v", want.code, want.key, res.Issues)
			continue
		}
		if is.Warning != want.warning || is.Label != "Form 1040" || is.Form != "f1040" || is.Message == "" {
			t.Errorf("issue %+v", is)
		}
		if f, ok := r1040.Field(want.key); ok && is.Box != f.Label {
			t.Errorf("issue %+v: box label should be %q", is, f.Label)
		}
	}
	for _, is := range res.Issues {
		if strings.HasPrefix(is.Key, "ws.") {
			t.Errorf("worksheet key reported: %+v", is)
		}
	}
	if m := got["name.first_mi "+IssueCharsReplaced].Message; !strings.Contains(m, `"NGUYEN ?"`) {
		t.Errorf("message does not say what was printed: %s", m)
	}
	if m := got["tax_year.end_yy "+IssueTooLong].Message; !strings.Contains(m, `"20"`) {
		t.Errorf("message does not say what was printed: %s", m)
	}

	// Boxes the form says to check only one of.
	both := fill1040(t, 2026, Instance{Checks: map[string]bool{"filing_status.mfj": true, "filing_status.hoh": true,
		"digital_assets.yes": true, "digital_assets.no": true, "us_status.you_yes": true, "us_status.you_no": true,
		"dependents.1.ctc": true, "dependents.2.ctc": true}}, Options{})
	conflicts := 0
	for _, is := range both.Issues {
		if is.Code == IssueConflictingChecks && is.Warning {
			conflicts++
		}
	}
	if conflicts != 3 || len(both.Issues) != 3 {
		t.Errorf("conflicting checks: %+v", both.Issues)
	}
	if _, err := Fill(context.Background(), 2026, Instance{Form: "f1040", Checks: map[string]bool{"refund.type_checking": true, "refund.type_savings": true}},
		Options{Strict: true}); err == nil || !strings.Contains(err.Error(), `"35c Type: Checking" (refund.type_checking), "35c Type: Savings" (refund.type_savings)`) {
		t.Errorf("strict mode with two refund types: %v", err)
	}

	// Strict mode refuses the mapping mistakes.
	if _, err := Fill(context.Background(), 2025, Instance{Form: "f1040", Lines: map[string]int64{"99z": 5}}, Options{Strict: true}); err == nil ||
		!strings.Contains(err.Error(), `"99z"`) {
		t.Errorf("strict mode: %v", err)
	}

	// Boxes the paper form shades, or whose amount it prints, are never filled.
	sse, err := Fill(context.Background(), 2025, Instance{Form: "f1040sse", Lines: map[string]int64{"7": 176100, "2": 5000}}, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := issueCodes(sse)["7 "+IssuePreprinted]; !ok || sse.Parts[0].Filled != 1 {
		t.Errorf("Schedule SE line 7: %+v filled %d", sse.Issues, sse.Parts[0].Filled)
	}
	sd, err := Fill(context.Background(), 2026, Instance{Form: "f1040sd", Lines: map[string]int64{"1a.g": 10}}, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := issueCodes(sd)["1a.g "+IssueKeepEmpty]; !ok || sd.Parts[0].Filled != 0 {
		t.Errorf("Schedule D line 1a column g: %+v", sd.Issues)
	}

	// A value on a page that is not printed is reported.
	v, err := Fill(context.Background(), 2025, Instance{Form: "f8880", Lines: map[string]int64{"worksheet.1": 500, "1.you": 2000}}, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := issueCodes(v)["worksheet.1 "+IssuePageNotPrinted]; !ok || v.Pages != 1 {
		t.Errorf("Form 8880 worksheet on page 2: pages %d, %+v", v.Pages, v.Issues)
	}
	if _, err := Fill(context.Background(), 2025, Instance{Form: "f8880", Pages: []int{3}}, Options{}); err == nil {
		t.Error("page 3 of a 2-page form accepted")
	}
}

// Awkward values print correctly: PDF string specials, Latin-1 accents, a two-line description
// that wraps onto the form's second line, and amounts in each sign style.
func TestAwkwardValues(t *testing.T) {
	requirePoppler(t)
	c := context.Background()
	desc := "100 SH ABC INC CLASS A COMMON STOCK HELD IN BROKERAGE ACCOUNT"
	res, err := Fill(c, 2025, Instance{Form: "f8949",
		Text:  map[string]string{"name": `O'NEIL (JR) \ JOSÉ & ÉMILE`, "p1.row1.a": desc, "p1.row1.b": "VARIOUS", "p1.row1.c": "12/01/2025"},
		Lines: map[string]int64{"p1.row1.d": 10000, "p1.row1.e": 12500, "p1.row1.h": -2500},
	}, Options{Strict: true, Mode: Final})
	if err != nil {
		t.Fatal(err)
	}
	r, _ := Lookup(2025, "f8949")
	pages := bboxPages(t, writeTemp(t, "awkward.pdf", res.PDF))
	blank := bboxPages(t, writeTemp(t, "blank.pdf", r.PDF()))
	check := func(key, want string) {
		f, _ := r.Field(key)
		got := valueText(pages[f.Page-1].charsIn(f.Rect), blank[f.Page-1].charsIn(f.Rect))
		if got != strings.ReplaceAll(want, " ", "") {
			t.Errorf("%s shows %q, want %q", key, got, want)
		}
	}
	check("name", `O'NEIL (JR) \ JOSÉ & ÉMILE`)
	check("p1.row1.a", desc)
	check("p1.row1.h", "(2,500)")
	check("p1.row1.b", "VARIOUS")
	// The description takes the two printed lines of the box.
	f, _ := r.Field("p1.row1.a")
	lines := map[int]bool{}
	for _, ch := range pages[0].charsIn(f.Rect) {
		lines[int(ch.y)] = true
	}
	if len(lines) != 2 {
		t.Errorf("description on %d lines, want 2", len(lines))
	}
	for _, is := range res.Issues {
		if is.Warning {
			t.Errorf("unexpected warning %+v", is)
		}
	}
}

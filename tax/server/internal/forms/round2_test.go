package forms

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"image/png"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/pdfcpu/pdfcpu/pkg/api"
	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/types"
)

// Round 2 additions to the forms package: spaces that pdfcpu measures wrong, the stamp's color and
// replacement text, the margin note's place, identity numbers kept out of the report, final copies
// without the hidden field tree, employer numbers in "SSN or EIN" boxes, and the review's smaller
// points (copy labels per person, more "check only one" groups, the message for a year not covered).

// TestLowestMarks renders every page of every embedded blank form again and checks the lowest
// printed mark that bottoms.go records for it, so the margin note can never land on a form's text.
func TestLowestMarks(t *testing.T) {
	requirePoppler(t)
	for _, r := range revisions(t) {
		marks := lowestMark[r.ID()]
		if len(marks) != r.Pages {
			t.Errorf("%s: %d pages in bottoms.go, the form has %d", r.ID(), len(marks), r.Pages)
			continue
		}
		dir := t.TempDir()
		pdf := filepath.Join(dir, "blank.pdf")
		if err := os.WriteFile(pdf, r.PDF(), 0o600); err != nil {
			t.Fatal(err)
		}
		for p := 1; p <= r.Pages; p++ {
			fp := fmt.Sprint(p + r.CoverPages)
			base := filepath.Join(dir, fmt.Sprintf("p%d", p))
			run(t, "pdftoppm", "-gray", "-r", "144", "-png", "-singlefile", "-f", fp, "-l", fp, pdf, base)
			got := lowestInk(t, base+".png")
			if d := got - marks[p-1]; d > 0.6 || d < -0.6 {
				t.Errorf("%s page %d: lowest mark %.1f points, bottoms.go says %.1f", r.ID(), p, got, marks[p-1])
			}
		}
	}
}

// lowestInk returns the lowest dark pixel row of a 144 dpi page picture, in points above the bottom.
func lowestInk(t *testing.T, path string) float64 {
	t.Helper()
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	img, err := png.Decode(f)
	if err != nil {
		t.Fatal(err)
	}
	b := img.Bounds()
	gray := func(x, y int) uint8 {
		switch g := img.(type) {
		case *image.Gray:
			return g.GrayAt(x, y).Y
		}
		r, _, _, _ := img.At(x, y).RGBA()
		return uint8(r >> 8)
	}
	for y := b.Max.Y - 1; y >= b.Min.Y; y-- {
		for x := b.Min.X; x < b.Max.X; x++ {
			if gray(x, y) < 160 {
				return float64(b.Max.Y-1-y) / 2
			}
		}
	}
	return float64(b.Dy()) / 2
}

// A no-break space prints as a space and a soft hyphen is left out, before anything is measured:
// pdfcpu gives both the width of a whole em, which made values look too long for their boxes.
func TestNoBreakSpaceAndSoftHyphen(t *testing.T) {
	enc, lossy := toWinAnsi("MERIDIAN TOTAL MKT­IDX")
	if string(enc) != "MERIDIAN TOTAL MKTIDX" || lossy {
		t.Errorf("toWinAnsi gave %q (lossy %v)", enc, lossy)
	}
	if w, want := textWidth(enc, 10), textWidth([]byte("MERIDIAN TOTAL MKTIDX"), 10); w != want {
		t.Errorf("width %v, want %v", w, want)
	}
	f := &Field{Key: "p1.row1.a", Kind: KindText}
	r, err := Lookup(2025, "f8949")
	if err != nil {
		t.Fatal(err)
	}
	if fd, ok := r.Field("p1.row1.a"); ok {
		f = fd
	}
	res, err := r.Fill(context.Background(), Instance{Form: "f8949", Text: map[string]string{"p1.row1.a": "100 sh­ares XYZ"}}, Options{})
	if err != nil {
		t.Fatal(err)
	}
	for _, is := range res.Issues {
		if is.Key == f.Key {
			t.Errorf("issue for a short value: %+v", is)
		}
	}
}

// A plan copy is stamped in the purple of plans; a draft stays red. Both stamps are hidden from the
// page's text.
func TestPlanStampColor(t *testing.T) {
	c := context.Background()
	plan, err := Assemble(c, 2025, sampleReturn(2025)[:1], Options{Draft: true, StampText: "PLAN · NOT FOR FILING · Max savings", StampColor: PlanPurple})
	if err != nil {
		t.Fatal(err)
	}
	content := pageContents(t, plan.PDF)[0]
	if !strings.Contains(content, "/Span <</ActualText ()>> BDC q /"+stampGS+" gs 0.486 0.227 0.929 rg 0.486 0.227 0.929 RG") {
		t.Errorf("plan stamp is not purple inside an empty replacement text:\n%s", tail(content, 400))
	}
	enc, _ := toWinAnsi("PLAN · NOT FOR FILING · Max savings")
	if !strings.Contains(content, hexString(enc)) {
		t.Error("plan stamp text missing")
	}
	draft, err := Assemble(c, 2025, sampleReturn(2025)[:1], Options{Draft: true})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(pageContents(t, draft.PDF)[0], "gs 0.8 0 0 rg 0.8 0 0 RG") {
		t.Error("draft stamp is not red")
	}
	if requirePopplerOK() {
		path := writeTemp(t, "plan.pdf", plan.PDF)
		if text := pageText(t, path, 1); strings.Contains(text, "PLAN") || strings.Contains(text, "FILING") {
			t.Error("the plan stamp's letters are in the page text")
		}
	}
}

func requirePopplerOK() bool {
	for _, tool := range []string{"pdftotext", "pdftoppm", "pdfinfo"} {
		if _, err := exec.LookPath(tool); err != nil {
			return false
		}
	}
	return true
}

func tail(s string, n int) string {
	if len(s) > n {
		return s[len(s)-n:]
	}
	return s
}

// The report never repeats an identity number: a Social Security number, bank number or PIN that
// is cut, or whose characters are replaced, shows at most its last 4 digits; a number shaped like a
// Social Security number inside other text is masked too.
func TestReportHidesIdentityNumbers(t *testing.T) {
	c := context.Background()
	in := Instance{Form: "f1040", Text: map[string]string{
		"ssn":              "4120078951",          // one digit too many: cut
		"refund.routing":   "0210000210",          // one digit too many
		"refund.account":   "123456789012345678x", // too long
		"signature.ip_pin": "1234567",             // too long
		"name.last":        "Pérez 123-45-6789 Ŧ", // replaced characters around a number
	}}
	res, err := Fill(c, 2025, in, Options{})
	if err != nil {
		t.Fatal(err)
	}
	digits := regexp.MustCompile(`\d{5,}`)
	seen := map[string]bool{}
	for _, is := range res.Issues {
		seen[is.Key] = true
		if m := digits.FindString(is.Message); m != "" {
			t.Errorf("%s: message shows %q: %s", is.Key, m, is.Message)
		}
		if strings.Contains(is.Message, "45-6789") && !strings.Contains(is.Message, "•••-••-6789") {
			t.Errorf("%s: message shows the number: %s", is.Key, is.Message)
		}
	}
	for _, k := range []string{"ssn", "refund.routing", "refund.account", "signature.ip_pin", "name.last"} {
		if !seen[k] {
			t.Errorf("no issue for %s: %+v", k, res.Issues)
		}
	}
	for _, is := range res.Issues {
		if is.Key == "ssn" && !strings.Contains(is.Message, "the number ending 8951") {
			t.Errorf("ssn message %q", is.Message)
		}
		if is.Key == "signature.ip_pin" && strings.Contains(is.Message, "ending") {
			t.Errorf("a PIN shows digits: %q", is.Message)
		}
	}
}

// A final copy keeps no form field, tag tree or printed value outside its pages: the 2025 forms'
// tag tree used to keep the removed fields, Social Security digits included, in the file.
func TestFinalCopyKeepsNoHiddenFields(t *testing.T) {
	c := context.Background()
	for _, year := range []int{2025, 2026} {
		res, err := Assemble(c, year, sampleReturn(year), Options{Strict: true})
		if err != nil {
			t.Fatal(err)
		}
		ctx, err := api.ReadAndValidate(c, bytes.NewReader(res.PDF), pdfConf())
		if err != nil {
			t.Fatal(err)
		}
		if _, ok := ctx.RootDict.Find("StructTreeRoot"); ok {
			t.Errorf("%d: the final copy keeps a tag tree", year)
		}
		if _, ok := ctx.RootDict.Find("AcroForm"); ok {
			t.Errorf("%d: the final copy keeps a form", year)
		}
		fields := 0
		for nr, e := range ctx.XRefTable.Table {
			if e == nil || e.Free || e.Object == nil {
				continue
			}
			d, ok := e.Object.(types.Dict)
			if !ok {
				continue
			}
			_, ft := d.Find("FT")
			_, v := d.Find("V")
			_, sp := d.Find("StructParents")
			if ft || (v && d["T"] != nil) || sp {
				fields++
				if fields < 4 {
					t.Errorf("%d: object %d is a form field or tagged page: %v", year, nr, d)
				}
			}
		}
		if fields > 0 {
			t.Errorf("%d: %d hidden field dictionaries in the final copy", year, fields)
		}
		// The Social Security digits are only in the page content, drawn as text.
		raw := string(res.PDF)
		if strings.Contains(raw, "(123-45-6789)") || strings.Contains(raw, "(123456789)") {
			t.Errorf("%d: a Social Security number is in the file as a plain string", year)
		}
	}
}

// Boxes for "SSN or EIN" keep an employer identification number in its own shape.
func TestEmployerNumberInNumberBox(t *testing.T) {
	plain := &Field{Kind: KindSSN, MaxLen: 11}
	comb := &Field{Kind: KindSSN, MaxLen: 9, Comb: true}
	for _, c := range []struct {
		f    *Field
		in   string
		want string
	}{
		{plain, "12-3456789", "12-3456789"},
		{comb, "12-3456789", "123456789"},
		{plain, "123456789", "123-45-6789"},
		{plain, "123-45-6789", "123-45-6789"},
		{plain, "Tax-Exempt", "Tax-Exempt"},
		{comb, "XXX-XX-6789", "XXXXX6789"},
	} {
		if got := formatText(c.in, c.f); got != c.want {
			t.Errorf("formatText(%q, comb %v) = %q, want %q", c.in, c.f.Comb, got, c.want)
		}
	}
	// Form 2441 line 1c of 2026 is such a box.
	r, err := Lookup(2026, "f2441")
	if err != nil {
		t.Fatal(err)
	}
	f, ok := r.Field("1c.provider1")
	if !ok || f.Kind != KindSSN || f.Comb {
		t.Fatalf("2026 Form 2441 line 1c is %+v", f)
	}
	if got := formatText("94-1234567", f); got != "94-1234567" {
		t.Errorf("care center EIN printed as %q", got)
	}
}

// A year SerieX Tax doesn't cover is said so; a year whose forms are still to come can be planned.
func TestMissingYearWords(t *testing.T) {
	_, err := Lookup(2024, "f1040")
	var me *MissingError
	if !errors.As(err, &me) || !strings.Contains(err.Error(), "doesn't cover the 2024 tax year") {
		t.Errorf("2024: %v", err)
	}
	if _, err := Lookup(2027, "f1040"); err == nil || !strings.Contains(err.Error(), "so 2027 can only be planned") {
		t.Errorf("2027: %v", err)
	}
}

// "Check only one" covers the coverage boxes of Form 8889 and the boxes of Schedule 2 lines 1e and
// 1f; copies of one form are counted per person.
func TestReviewPoints(t *testing.T) {
	c := context.Background()
	res, err := Fill(c, 2026, Instance{Form: "f8889", Checks: map[string]bool{"1.self_only": true, "1.family": true}}, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if !hasIssue(res.Issues, IssueConflictingChecks) {
		t.Errorf("Form 8889 line 1 both checked: %+v", res.Issues)
	}
	res, err = Fill(c, 2025, Instance{Form: "f1040s2", Checks: map[string]bool{"1e.i": true, "1e.iv": true}}, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if !hasIssue(res.Issues, IssueConflictingChecks) {
		t.Errorf("Schedule 2 line 1e two boxes: %+v", res.Issues)
	}
	ins := []Instance{
		{Form: "f8889", Owner: "Daniel", Lines: map[string]int64{"2": 1000}},
		{Form: "f8889", Owner: "Maria", Lines: map[string]int64{"2": 2000}},
		{Form: "f8949", Copy: 0, Text: map[string]string{"p1.row1.a": "A"}, Pages: []int{1}},
		{Form: "f8949", Copy: 1, Text: map[string]string{"p1.row1.a": "B"}, Pages: []int{1}},
	}
	out, err := Assemble(c, 2026, ins, Options{Strict: true})
	if err != nil {
		t.Fatal(err)
	}
	var labels []string
	for _, p := range out.Parts {
		labels = append(labels, p.Label)
	}
	want := "Form 8949 (1 of 2)|Form 8949 (2 of 2)|Form 8889, Daniel|Form 8889, Maria"
	if got := strings.Join(labels, "|"); got != want {
		t.Errorf("labels %q, want %q", got, want)
	}
}

func hasIssue(is []Issue, code string) bool {
	for _, i := range is {
		if i.Code == code {
			return true
		}
	}
	return false
}

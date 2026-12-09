package forms

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/pdfcpu/pdfcpu/pkg/api"
	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu"
)

// sampleReturn is a married couple's return with wages, interest, dividends, stock sales on three
// Form 8949 pages, a side business taxed on Schedule SE, itemized deductions, children, an HSA and
// a qualified business income deduction. The numbers are sample values for the forms, not a tax
// computation. Instances come out of order on purpose: Assemble must sort them.
func sampleReturn(year int) []Instance {
	draft := year == 2026
	head := func(m map[string]string) map[string]string {
		m["name"], m["ssn"] = "JOHN A & JANE B SAMPLE", "123-45-6789"
		return m
	}
	f1040 := Instance{Form: "f1040",
		Text: map[string]string{
			"name.first_mi": "JOHN A", "name.last": "SAMPLE", "ssn": "123-45-6789",
			"spouse.first_mi": "JANE B", "spouse.last": "SAMPLE", "spouse.ssn": "987-65-4321",
			"address.street": "1234 MAIN STREET", "address.apt": "5B", "address.city": "SPRINGFIELD", "address.state": "IL", "address.zip": "62704",
			"dependents.1.first_name": "EMMA", "dependents.1.last_name": "SAMPLE", "dependents.1.ssn": "111-22-3333", "dependents.1.relationship": "DAUGHTER",
			"dependents.2.first_name": "NOAH", "dependents.2.last_name": "SAMPLE", "dependents.2.ssn": "444-55-6666", "dependents.2.relationship": "SON",
			"refund.routing": "021000021", "refund.account": "12345678901234567",
			"signature.occupation": "SOFTWARE ENGINEER", "signature.spouse_occupation": "ARCHITECT", "signature.ip_pin": "123456",
		},
		Lines: map[string]int64{"1a": 152340, "1z": 152340, "2a": 400, "2b": 1250, "3a": 2410, "3b": 2980, "7a": 8450,
			"8": 13400, "9": 178420, "10": 4300, "11a": 174120, "11b": 174120, "12e": 31500, "14": 31500, "15": 142620,
			"16": 21470, "18": 21470, "19": 4400, "21": 4400, "22": 17070, "23": 2980, "25a": 19880, "25d": 19880, "33": 19880, "34": 2810, "35a": 2810},
		Checks: map[string]bool{"filing_status.mfj": true, "digital_assets.no": true, "refund.type_checking": true,
			"dependents.1.lived_with_you": true, "dependents.1.lived_in_us": true, "dependents.1.ctc": true,
			"dependents.2.lived_with_you": true, "dependents.2.lived_in_us": true, "dependents.2.ctc": true},
	}
	if draft { // 2026 draft line numbers
		f1040.Lines["24a"], f1040.Lines["24c"] = 20050, 20050
		f1040.Checks["us_status.you_yes"], f1040.Checks["us_status.spouse_yes"] = true, true
	} else {
		f1040.Lines["24"] = 20050
	}
	s1 := Instance{Form: "f1040s1", Text: head(map[string]string{"8z.type": "PRIZE FROM LOCAL RADIO STATION CONTEST"}),
		Lines: map[string]int64{"3": 11550, "8z": 1000, "9": 1000, "10": 13400, "15": 816, "26": 4300}}
	s2 := Instance{Form: "f1040s2", Text: head(map[string]string{}), Lines: map[string]int64{"4": 1632, "21": 1632}}
	s3 := Instance{Form: "f1040s3", Text: head(map[string]string{}), Lines: map[string]int64{"1": 120, "8": 120}}
	sa := Instance{Form: "f1040sa", Text: head(map[string]string{}), Lines: map[string]int64{"5a": 9800, "5b": 4200, "5d": 14000, "5e": 14000, "7": 14000, "8a": 12400, "8e": 12400, "10": 12400, "11": 5100}}
	if draft {
		sa.Lines["15"], sa.Lines["18"] = 5100, 31500
	} else {
		sa.Lines["14"], sa.Lines["17"] = 5100, 31500
	}
	sb := Instance{Form: "f1040sb", Text: head(map[string]string{"1.row1.payer": "FIRST NATIONAL BANK", "1.row2.payer": "CITY CREDIT UNION", "5.row1.payer": "VANGUARD TOTAL STOCK INDEX"}),
		Lines:  map[string]int64{"1.row1.amount": 950, "1.row2.amount": 300, "2": 1250, "4": 1250, "5.row1.amount": 2980, "6": 2980},
		Checks: map[string]bool{"7a.no": true, "8.no": true}}
	sd := Instance{Form: "f1040sd", Text: head(map[string]string{}),
		Lines:  map[string]int64{"1b.d": 16100, "1b.e": 15700, "1b.h": 400, "2.d": 9000, "2.e": 7800, "2.h": 1200, "7": 1600, "8b.d": 40000, "8b.e": 34750, "8b.h": 5250, "15": 6850, "16": 8450},
		Checks: map[string]bool{"qof.no": true, "17.yes": true}}
	f8949 := func(copyNr int, part int, box string, desc string, proc, cost int64) Instance {
		p := fmt.Sprintf("p%d.", part)
		in := Instance{Form: "f8949", Copy: copyNr, Pages: []int{part},
			Text:   map[string]string{p + "row1.a": desc, p + "row1.b": "03/15/" + strconv.Itoa(year-1), p + "row1.c": "09/10/" + strconv.Itoa(year)},
			Lines:  map[string]int64{p + "row1.d": proc, p + "row1.e": cost, p + "row1.h": proc - cost, p + "2.d": proc, p + "2.e": cost, p + "2.h": proc - cost},
			Checks: map[string]bool{p + "box_" + box: true}}
		if part == 1 {
			in.Text["name"], in.Text["ssn"] = "JOHN A & JANE B SAMPLE", "123-45-6789"
		} else {
			in.Text["p2.name"], in.Text["p2.ssn"] = "JOHN A & JANE B SAMPLE", "123-45-6789"
		}
		return in
	}
	sse := Instance{Form: "f1040sse", Owner: "spouse", Text: map[string]string{"name": "JANE B SAMPLE", "ssn": "987-65-4321"},
		Lines: map[string]int64{"2": 11550, "3": 11550, "4a": 10666, "4c": 10666, "6": 10666, "10": 1323, "11": 309, "12": 1632, "13": 816}}
	s8 := Instance{Form: "f1040s8", Text: head(map[string]string{"4": "2", "16b.count": "2"}), Lines: map[string]int64{"1": 174120, "3": 174120, "5": 4400, "8": 4400, "16a": 0, "16b": 3400}}
	f8889 := Instance{Form: "f8889", Owner: "taxpayer", Text: map[string]string{"name": "JOHN A SAMPLE", "ssn": "123-45-6789"},
		Lines: map[string]int64{"2": 4300, "3": 8550, "6": 8550, "8": 8550, "9": 4250, "11": 4250, "13": 4300}, Checks: map[string]bool{"1.family": true}}
	f8995 := Instance{Form: "f8995", Text: head(map[string]string{"1i.a": "JANE SAMPLE DESIGN STUDIO", "1i.b": "98-7654321"}),
		Lines: map[string]int64{"1i.c": 10734, "2": 10734, "4": 10734, "5": 2147, "10": 2147, "11": 142620, "12": 8450, "13": 134170, "14": 26834, "15": 2147}}
	return []Instance{s8, f8949(2, 2, "D", "200 SH LMN CORP (COPY 3)", 40000, 34750), f1040, sd,
		f8949(0, 1, "A", "100 SH XYZ CORP (COPY 1)", 16100, 15700), f8995, s3, sse, s1, sb,
		f8949(1, 1, "B", "50 SH ABC INC (COPY 2)", 9000, 7800), f8889, sa, s2}
}

var sampleOrder = []string{"f1040", "f1040s1", "f1040s2", "f1040s3", "f1040sa", "f1040sb", "f1040sd", "f8949", "f8949", "f8949", "f1040sse", "f1040s8", "f8889", "f8995"}

func pageContents(t *testing.T, pdf []byte) []string {
	t.Helper()
	c := context.Background()
	ctx, err := api.ReadAndValidate(c, bytes.NewReader(pdf), pdfConf())
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for p := 1; p <= ctx.PageCount; p++ {
		d, _, _, err := ctx.PageDict(c, p, false)
		if err != nil {
			t.Fatal(err)
		}
		bb, err := ctx.PageContent(d, p)
		if err != nil {
			t.Fatal(err)
		}
		out = append(out, string(bb))
	}
	return out
}

func wordSet(s string) map[string]bool {
	m := map[string]bool{}
	for _, w := range strings.Fields(s) {
		m[w] = true
	}
	return m
}

// A whole return: Form 1040 first, then the attachment sequence, three Form 8949 pages together in
// copy order, the right pages of each form, bookmarks and document information; the DRAFT stamp
// on every page of the 2026 return (IRS drafts) and on no page of the 2025 return.
func TestAssembleReturn(t *testing.T) {
	requirePoppler(t)
	c := context.Background()
	for _, year := range []int{2025, 2026} {
		t.Run(strconv.Itoa(year), func(t *testing.T) {
			meta := Meta{Title: fmt.Sprintf("%d Form 1040 - John A and Jane B Sample", year), Author: "John A and Jane B Sample",
				Subject: fmt.Sprintf("U.S. Individual Income Tax Return %d", year), Created: time.Date(2026, 11, 1, 12, 0, 0, 0, time.UTC)}
			t0 := time.Now()
			res, err := Assemble(c, year, sampleReturn(year), Options{Strict: true, Meta: meta})
			if err != nil {
				t.Fatal(err)
			}
			t.Logf("%d pages, %d bytes, %v", res.Pages, len(res.PDF), time.Since(t0).Round(time.Millisecond))
			for _, is := range res.Issues {
				t.Errorf("issue %+v", is)
			}
			var forms []string
			want := 0
			for i, p := range res.Parts {
				forms = append(forms, p.Form)
				r, err := Lookup(year, p.Form)
				if err != nil {
					t.Fatal(err)
				}
				if p.FirstPage != want+1 || p.Revision != r.Revision {
					t.Errorf("part %d %+v: first page %d, want %d", i, p, p.FirstPage, want+1)
				}
				want += p.Pages
			}
			if !slices.Equal(forms, sampleOrder) {
				t.Fatalf("order %v\nwant  %v", forms, sampleOrder)
			}
			wantPages := 20
			if year == 2026 {
				wantPages = 21 // the 2026 Schedule A draft has 2 pages
			}
			if res.Pages != wantPages || want != wantPages {
				t.Errorf("%d pages, want %d", res.Pages, wantPages)
			}
			if res.Parts[7].Label != "Form 8949 (1 of 3)" || res.Parts[9].Label != "Form 8949 (3 of 3)" || res.Parts[10].Label != "Schedule SE (Form 1040), spouse" {
				t.Errorf("labels: %q %q %q", res.Parts[7].Label, res.Parts[9].Label, res.Parts[10].Label)
			}

			path := writeTemp(t, "return.pdf", res.PDF)
			info := pdfInfo(t, path)
			if info["Pages"] != strconv.Itoa(wantPages) || info["Title"] != meta.Title || info["Author"] != meta.Author ||
				info["Subject"] != meta.Subject || info["Creator"] != "SerieX Tax" || !strings.Contains(info["Producer"], "pdfcpu") ||
				info["Metadata Stream"] != "no" || info["JavaScript"] != "no" || info["Form"] != "none" {
				t.Errorf("pdfinfo: %v", info)
			}

			// Each output page is the right page of the right form: the words of the blank page
			// are all on it. The DRAFT stamp is drawn on every 2026 page (checked in the page
			// contents below) but is not part of the page's text: its empty replacement text keeps
			// its letters out of what a reader copies or extracts.
			outBoxes := bboxPages(t, path)
			for _, p := range res.Parts {
				r, _ := Lookup(year, p.Form)
				blank := writeTemp(t, "blank.pdf", r.PDF())
				blankBoxes := bboxPages(t, blank)
				var pages []int
				if p.Form == "f8949" {
					pages = sampleReturn(year)[[]int{4, 10, 1}[p.Copy]].Pages
				} else if pages, err = r.printPages(nil); err != nil {
					t.Fatal(err)
				}
				for i, fp := range pages {
					out := wordSet(pageText(t, path, p.FirstPage+i))
					words := wordSet(pageText(t, blank, fp+r.CoverPages))
					missing := 0
					for w := range words {
						if !out[w] {
							missing++
						}
					}
					if missing*20 > len(words) {
						t.Errorf("output page %d is not page %d of %s: %d of %d words missing", p.FirstPage+i, fp, p.Label, missing, len(words))
					}
					if stamp := stampText(outBoxes[p.FirstPage+i-1], blankBoxes[fp+r.CoverPages-1], stampHeight); stamp != "" {
						t.Errorf("output page %d: the stamp's letters %q are in the page text", p.FirstPage+i, stamp)
					}
				}
			}
			// The three Form 8949 pages hold their own copies, in copy order.
			for i, part := range res.Parts[7:10] {
				text := pageText(t, path, part.FirstPage)
				if !strings.Contains(text, fmt.Sprintf("(COPY %d)", i+1)) {
					t.Errorf("Form 8949 page %d does not hold copy %d", part.FirstPage, i+1)
				}
			}

			contents := pageContents(t, res.PDF)
			enc, _ := toWinAnsi(DefaultStampText)
			drawn := "/Span <</ActualText ()>> BDC q /" + stampGS + " gs 0.8 0 0 rg 0.8 0 0 RG"
			for i, content := range contents {
				stamped := strings.Contains(content, "/"+stampGS+" gs")
				if stamped != (year == 2026) {
					t.Errorf("page %d: DRAFT stamp %v", i+1, stamped)
				}
				if stamped && (!strings.Contains(content, drawn) || !strings.Contains(content, hexString(enc)+" Tj ET Q EMC")) {
					t.Errorf("page %d: the stamp is not the red DRAFT text inside an empty replacement text", i+1)
				}
			}
			if res.Draft != (year == 2026) {
				t.Errorf("draft %v", res.Draft)
			}

			ctx, err := api.ReadAndValidate(c, bytes.NewReader(res.PDF), pdfConf())
			if err != nil {
				t.Fatal(err)
			}
			marks, err := pdfcpu.Bookmarks(c, ctx)
			if err != nil {
				t.Fatal(err)
			}
			if len(marks) != len(res.Parts) {
				t.Fatalf("%d bookmarks for %d parts", len(marks), len(res.Parts))
			}
			for i, m := range marks {
				if m.Title != res.Parts[i].Label || m.PageFrom != res.Parts[i].FirstPage {
					t.Errorf("bookmark %d: %q page %d, want %q page %d", i, m.Title, m.PageFrom, res.Parts[i].Label, res.Parts[i].FirstPage)
				}
			}
		})
	}
}

// The stamp can be asked for on final forms, with another text (a plan copy).
func TestDraftOnRequest(t *testing.T) {
	requirePoppler(t)
	in := Instance{Form: "f1040", Lines: map[string]int64{"1a": 50000}}
	res, err := Fill(context.Background(), 2025, in, Options{Draft: true, StampText: "PLAN · NOT FOR FILING · Max savings"})
	if err != nil {
		t.Fatal(err)
	}
	if !res.Draft {
		t.Error("draft not reported")
	}
	plain, err := Fill(context.Background(), 2025, in, Options{})
	if err != nil {
		t.Fatal(err)
	}
	// The stamp is drawn on every page with the asked text, inside an empty replacement text, so it
	// is not part of the page's text.
	pages := bboxPages(t, writeTemp(t, "planning.pdf", res.PDF))
	base := bboxPages(t, writeTemp(t, "plain.pdf", plain.PDF))
	enc, _ := toWinAnsi("PLAN · NOT FOR FILING · Max savings")
	for i, content := range pageContents(t, res.PDF) {
		if !strings.Contains(content, "/Span <</ActualText ()>> BDC q /"+stampGS) || !strings.Contains(content, hexString(enc)+" Tj ET Q EMC") {
			t.Errorf("page %d: the stamp is not drawn with its text", i+1)
		}
		if got := stampText(pages[i], base[i], 0); got != "" {
			t.Errorf("page %d: the stamp's letters %q are in the page text", i+1, got)
		}
	}
	if plain.Draft || strings.Contains(strings.Join(pageContents(t, plain.PDF), ""), stampGS) {
		t.Error("final 2025 form stamped without being asked")
	}
}

// The editable copy of a whole return keeps every field, with unique names, so the three Form 8949
// copies keep their own values.
func TestAssembleEditable(t *testing.T) {
	c := context.Background()
	res, err := Assemble(c, 2026, sampleReturn(2026), Options{Mode: Editable, Strict: true})
	if err != nil {
		t.Fatal(err)
	}
	d, err := openDoc(c, res.PDF)
	if err != nil {
		t.Fatal(err)
	}
	if d.ctx.PageCount != res.Pages {
		t.Errorf("%d pages, want %d", d.ctx.PageCount, res.Pages)
	}
	r, _ := Lookup(2026, "f8949")
	desc, _ := r.Field("p1.row1.a")
	seen := map[string]bool{}
	var copies []string
	for _, f := range d.fields {
		if seen[f.name] {
			t.Errorf("field name %s twice", f.name)
		}
		seen[f.name] = true
		if strings.HasSuffix(f.name, desc.Name) {
			v, _ := stringOf(d.ctx, f.dict["V"])
			copies = append(copies, v)
		}
	}
	if !slices.Equal(copies, []string{"100 SH XYZ CORP (COPY 1)", "50 SH ABC INC (COPY 2)"}) {
		t.Errorf("Form 8949 descriptions: %q", copies)
	}
	if len(d.fields) < 900 {
		t.Errorf("only %d fields in the editable return", len(d.fields))
	}
}

// A form the tax year has no version of is left out with a warning, never replaced by another
// year's form; in strict mode it is an error; with nothing left it is an error that says why.
func TestAssembleMissingForm(t *testing.T) {
	c := context.Background()
	f1040, err := Lookup(2026, "f1040")
	if err != nil {
		t.Fatal(err)
	}
	sd2025, err := Lookup(2025, "f1040sd")
	if err != nil {
		t.Fatal(err)
	}
	cat, err := newCatalog([]*Revision{f1040, sd2025}) // a catalog where 2026 has no Schedule D
	if err != nil {
		t.Fatal(err)
	}
	ins := []Instance{{Form: "f1040", Lines: map[string]int64{"1a": 1000}}, {Form: "f1040sd", Lines: map[string]int64{"16": 500}}}
	res, err := cat.assemble(c, 2026, ins, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Parts) != 1 || res.Parts[0].Form != "f1040" || res.Pages != 2 {
		t.Errorf("parts %+v", res.Parts)
	}
	if len(res.Issues) != 1 || res.Issues[0].Code != IssueMissingForm || !res.Issues[0].Warning ||
		!strings.Contains(res.Issues[0].Message, "Schedule D (Form 1040) for 2026 is not available yet") {
		t.Errorf("issues %+v", res.Issues)
	}
	if _, err := cat.assemble(c, 2026, ins, Options{Strict: true}); err == nil {
		t.Error("strict mode accepted a missing form")
	}
	_, err = Assemble(c, 2027, []Instance{{Form: "f1040"}}, Options{})
	var missing *MissingError
	if !errors.As(err, &missing) || !strings.Contains(err.Error(), "can only be planned") {
		t.Errorf("2027: %v", err)
	}
	if _, err := Assemble(c, 2026, nil, Options{}); err == nil {
		t.Error("empty return accepted")
	}
	if _, err := Assemble(c, 2026, []Instance{{Form: "f1040x"}}, Options{}); !errors.Is(err, ErrUnknownForm) {
		t.Errorf("unknown form: %v", err)
	}
}

// Returns can be filled at the same time (run the tests with -race), and pdfcpu never creates its
// configuration folder in the user's home.
func TestConcurrentAndStateless(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	c := context.Background()
	var wg sync.WaitGroup
	results := make([]*Result, 4)
	errs := make([]error, 4)
	for i := range results {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			mode := Final
			if i%2 == 1 {
				mode = Editable
			}
			results[i], errs[i] = Assemble(c, 2025+i%2, sampleReturn(2025+i%2), Options{Mode: mode, Strict: true})
		}(i)
	}
	wg.Wait()
	for i, err := range errs {
		if err != nil {
			t.Fatal(err)
		}
		if want := 20 + i%2; results[i].Pages != want {
			t.Errorf("run %d: %d pages, want %d", i, results[i].Pages, want)
		}
	}
	entries, err := os.ReadDir(home)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		t.Errorf("files created in the home folder: %v", entries)
	}
}

// The margin note prints at the bottom of every page: 20 points above the bottom edge where the form
// leaves room there, else as high as the form allows and never lower than the 7-point strip every
// embedded form leaves empty. No word of a form touches the note.
func TestMarginNote(t *testing.T) {
	requirePoppler(t)
	capH := noteSize * helvCapHeight / 1000
	const lowStrip = noteBottom + noteSize*helvCapHeight/1000 + 0.5
	for _, r := range revisions(t) {
		blank := bboxPages(t, writeTemp(t, "blank.pdf", r.PDF()))
		for p := 1; p <= r.Pages; p++ {
			bp := blank[p+r.CoverPages-1]
			base := noteBaseline(r.lowest(p))
			if r.lowest(p) == 0 {
				t.Errorf("%s page %d has no lowest mark in bottoms.go", r.ID(), p)
			}
			for _, w := range bp.words {
				// The word's box reaches the font's full descent, a little below its ink:
				// TestLowestMarks checks the ink itself, which stays 2 points above the note.
				bottom := bp.height - w.y1
				if bottom < lowStrip {
					t.Errorf("%s page %d: the form prints %q in the bottom strip", r.ID(), p, w.text)
				}
				if bottom < base+capH-1 {
					t.Errorf("%s page %d: the form prints %q where the margin note goes (%.1f points up)", r.ID(), p, w.text, base)
				}
			}
		}
	}
	footer := "Your copy · don't mail · draft saved Nov 1, 2026 · 2 open findings"
	in := sampleReturn(2026)[:3]
	res, err := Assemble(context.Background(), 2026, in, Options{MarginNote: footer})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Issues) != 0 {
		for _, is := range res.Issues {
			if is.Form == "" {
				t.Errorf("document issue %+v", is)
			}
		}
	}
	pages := bboxPages(t, writeTemp(t, "footer.pdf", res.PDF))
	for i, p := range pages {
		part := res.Parts[0]
		for _, pt := range res.Parts {
			if i+1 >= pt.FirstPage && i+1 < pt.FirstPage+pt.Pages {
				part = pt
			}
		}
		rev, _ := Lookup(2026, part.Form)
		printed, _ := rev.printPages(nil)
		base := noteBaseline(rev.lowest(printed[i+1-part.FirstPage]))
		var note []string
		for _, w := range p.words {
			if bottom := p.height - w.y1; bottom > base-3 && bottom < base+1.5 && w.y1-w.y0 < stampHeight {
				note = append(note, w.text)
			}
		}
		if got := strings.Join(note, " "); got != footer {
			t.Errorf("page %d (%s): the margin note %.1f points up reads %q", i+1, part.Label, base, got)
		}
	}
	// Form 1040 page 1 prints its footer down to 18.5 points, so the note goes just below it; Schedule
	// 1 leaves room at 20 points.
	if b := noteBaseline(lowestMark["f1040/2026dft"][0]); b >= 20 || b < noteBottom {
		t.Errorf("Form 1040 page 1 note at %.2f points", b)
	}
	if b := noteBaseline(lowestMark["f1040s1/2026dft"][0]); b != 20 {
		t.Errorf("Schedule 1 note at %.2f points, want 20", b)
	}
	if b := noteBaseline(lowestMark["f5329/2026dft"][0]); b != noteBottom {
		t.Errorf("2026 Form 5329 note at %.2f points, want %v", b, noteBottom)
	}
}

// A margin note too long for the page is set smaller, then cut with an ellipsis, and the report says
// so; characters the font lacks in the stamp or the note are reported too.
func TestMarginNoteTooLong(t *testing.T) {
	long := strings.Repeat("Your copy · don't mail · ", 60)
	res, err := Assemble(context.Background(), 2025, sampleReturn(2025)[:1], Options{MarginNote: long, Draft: true, StampText: "PLAN · NOT FOR FILING · Plan ★"})
	if err != nil {
		t.Fatal(err)
	}
	codes := map[string]string{}
	for _, is := range res.Issues {
		if is.Form == "" {
			codes[is.Code] = is.Label
		}
	}
	if codes[IssueTooLong] != "Margin note" || codes[IssueCharsReplaced] != "Stamp" {
		t.Errorf("document issues %+v", res.Issues)
	}
	enc, _ := toWinAnsi(long)
	cut, size := fitNote(enc, noteWidth)
	if size != noteMinSize || len(cut) >= len(enc) || cut[len(cut)-1] != 0x85 || textWidth(cut, size) > noteWidth {
		t.Errorf("cut note: size %v, %d of %d bytes", size, len(cut), len(enc))
	}
	if _, err := Assemble(context.Background(), 2025, sampleReturn(2025)[:1], Options{MarginNote: long, Strict: true}); err == nil {
		t.Error("strict mode accepted a margin note that doesn't fit")
	}
}

// Finished PDFs join in order; the return keeps its form bookmarks under its own title.
func TestMerge(t *testing.T) {
	requirePoppler(t)
	c := context.Background()
	voucher, err := Fill(c, 2025, Instance{Form: "f1040v", Text: map[string]string{"1": "123-45-6789"}, Lines: map[string]int64{"3": 1250}}, Options{Strict: true})
	if err != nil {
		t.Fatal(err)
	}
	ret, err := Assemble(c, 2025, sampleReturn(2025), Options{Strict: true})
	if err != nil {
		t.Fatal(err)
	}
	r8949, _ := Lookup(2025, "f8949")
	keys, err := KeyCopy(c, r8949, r8949.PDF())
	if err != nil {
		t.Fatal(err)
	}
	out, err := Merge(c, []Document{{Title: "Payment voucher", PDF: voucher.PDF}, {Title: "Your return", PDF: ret.PDF}, {PDF: keys}},
		Meta{Title: "Merged"})
	if err != nil {
		t.Fatal(err)
	}
	path := writeTemp(t, "merged.pdf", out)
	if info := pdfInfo(t, path); info["Pages"] != "23" || info["Title"] != "Merged" {
		t.Errorf("pdfinfo %v", info)
	}
	if !strings.Contains(pageText(t, path, 1), "1040-V") || !strings.Contains(pageText(t, path, 2), "U.S. Individual Income Tax Return") ||
		!strings.Contains(pageText(t, path, 22), "p1.row1.a") {
		t.Error("pages are not in order")
	}
	ctx, err := api.ReadAndValidate(c, bytes.NewReader(out), pdfConf())
	if err != nil {
		t.Fatal(err)
	}
	marks, err := pdfcpu.Bookmarks(c, ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(marks) != 2 || marks[0].Title != "Payment voucher" || marks[1].Title != "Your return" || marks[1].PageFrom != 2 ||
		len(marks[1].Kids) != len(ret.Parts) {
		t.Fatalf("bookmarks %+v", marks)
	}
	for i, k := range marks[1].Kids {
		if k.Title != ret.Parts[i].Label || k.PageFrom != ret.Parts[i].FirstPage+1 {
			t.Errorf("bookmark %q page %d, want %q page %d", k.Title, k.PageFrom, ret.Parts[i].Label, ret.Parts[i].FirstPage+1)
		}
	}
	if _, err := Merge(c, nil, Meta{}); err == nil {
		t.Error("empty merge accepted")
	}
}

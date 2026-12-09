package pages

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"testing"

	"github.com/pdfcpu/pdfcpu/pkg/api"
	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu"
	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/form"
	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/model"
)

// TestMergeRaw joins three of our documents with pdfcpu's merge and checks the result page by page.
func TestMergeRaw(t *testing.T) {
	needPoppler(t)
	readme := render(t, readMeFirst(true))
	table := render(t, salesStatement(sales(60)))
	report := render(t, planningReport(true))
	var buf bytes.Buffer
	rs := []io.ReadSeeker{bytes.NewReader(readme.PDF), bytes.NewReader(table.PDF), bytes.NewReader(report.PDF)}
	if err := api.MergeRaw(context.Background(), rs, &buf, false, pdfConf(model.ValidationRelaxed)); err != nil {
		t.Fatal(err)
	}
	validate(t, buf.Bytes())
	path := save(t, "merged-ours.pdf", buf.Bytes())
	total := readme.Pages + table.Pages + report.Pages
	if got := pdfInfo(t, path)["Pages"]; got != strconv.Itoa(total) {
		t.Fatalf("merged file has %s pages, want %d", got, total)
	}
	wantText(t, "page 1", flat(rawText(t, path, 1)), "Read me first", "don’t mail it", "Ferrante household · 2026 return")
	contents := pageContents(t, buf.Bytes())
	wantStamp(t, "merged page 1", contents[0], "DRAFT — NOT FOR FILING")
	wantText(t, "page 2", flat(rawText(t, path, 2)), "Statement 1: sales of investments in 2026", "Page 1 of 3")
	first := 1 + table.Pages + 1
	wantText(t, "report", flat(rawText(t, path, first)), "Your 2026 tax plan: Max savings",
		fmt.Sprintf("Page 1 of %d", report.Pages))
	for p := first; p < first+report.Pages; p++ {
		wantStamp(t, fmt.Sprintf("merged page %d", p), contents[p-1], "PLAN · NOT FOR FILING · Max savings")
	}
	if n := len(renderPNG(t, path, 40, true)); n != total {
		t.Errorf("%d pictures for %d pages", n, total)
	}
}

// irsForm returns an official blank IRS Form 1040: $SXT_IRS_DIR/f1040.pdf, else the 2025 form the
// forms package embeds.
func irsForm(t *testing.T) []byte {
	t.Helper()
	var paths []string
	if d := os.Getenv("SXT_IRS_DIR"); d != "" {
		paths = append(paths, filepath.Join(d, "f1040.pdf"))
	}
	paths = append(paths, filepath.Join("..", "forms", "irs", "2025", "f1040.pdf"))
	for _, p := range paths {
		if b, err := os.ReadFile(p); err == nil {
			return b
		}
	}
	t.Skip("no IRS Form 1040 PDF found: set SXT_IRS_DIR to a folder that has f1040.pdf")
	return nil
}

// fillForm fills text fields of a PDF form with pdfcpu's own form filler (the forms package isn't
// used here: it belongs to another part of the server).
func fillForm(t *testing.T, pdf []byte, vals map[string]string) []byte {
	t.Helper()
	c := context.Background()
	conf := pdfConf(model.ValidationRelaxed)
	conf.Cmd = model.FILLFORMFIELDS
	ctx, err := api.ReadValidateAndOptimize(c, bytes.NewReader(pdf), conf, nil)
	if err != nil {
		t.Fatal(err)
	}
	ctx.RemoveSignature() // the 2025 forms carry a usage-rights signature that any change breaks
	seen := map[string]bool{}
	fd := func(id, name string, ft form.FieldType, format form.DataFormat) ([]string, bool, bool) {
		if v, ok := vals[name]; ok && ft == form.FTText {
			seen[name] = true
			return []string{v}, false, true
		}
		return nil, false, false
	}
	if ok, _, err := form.FillForm(c, ctx, fd, nil, form.JSON); err != nil || !ok {
		t.Fatalf("fill: %v %v", ok, err)
	}
	for name := range vals {
		if !seen[name] {
			t.Fatalf("no field %s", name)
		}
	}
	var buf bytes.Buffer
	if err := api.Write(c, ctx, &buf, conf); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// TestMergeWithIRSForm merges our pages with a filled official IRS form the way the forms package joins
// a return: both read into pdfcpu contexts, cross-reference tables joined, optimized, written once.
func TestMergeWithIRSForm(t *testing.T) {
	needPoppler(t)
	p1 := "topmostSubform[0].Page1[0]."
	irs := fillForm(t, irsForm(t), map[string]string{
		p1 + "f1_14[0]":                      "HAROLD",
		p1 + "f1_15[0]":                      "FERRANTE",
		p1 + "f1_17[0]":                      "MARIA",
		p1 + "f1_18[0]":                      "FERRANTE",
		p1 + "Address_ReadOrder[0].f1_20[0]": "1428 NE ALBERTA ST",
		p1 + "Address_ReadOrder[0].f1_22[0]": "PORTLAND",
		p1 + "Address_ReadOrder[0].f1_23[0]": "OR",
		p1 + "Address_ReadOrder[0].f1_24[0]": "97211",
	})
	c := context.Background()
	conf := pdfConf(model.ValidationRelaxed)
	read := func(b []byte) *model.Context {
		ctx, err := api.ReadAndValidate(c, bytes.NewReader(b), conf)
		if err != nil {
			t.Fatal(err)
		}
		return ctx
	}
	join := func(name string, parts ...[]byte) string {
		dest := read(parts[0])
		dest.EnsureVersionForWriting()
		for i, p := range parts[1:] {
			if err := pdfcpu.MergeXRefTables(c, fmt.Sprintf("part %d", i+2), read(p), dest, false, false); err != nil {
				t.Fatalf("%s: %v", name, err)
			}
		}
		if err := api.OptimizeContext(c, dest); err != nil {
			t.Fatalf("%s: optimize: %v", name, err)
		}
		var buf bytes.Buffer
		if err := api.WriteContext(c, dest, &buf); err != nil {
			t.Fatalf("%s: write: %v", name, err)
		}
		// the IRS's own files only pass the relaxed check (their tag tree breaks the strict one)
		if err := api.Validate(c, bytes.NewReader(buf.Bytes()), conf, nil); err != nil {
			t.Fatalf("%s: validation: %v", name, err)
		}
		return save(t, name, buf.Bytes())
	}
	readme := render(t, readMeFirst(true))
	statement := render(t, dependentsStatement())
	alone := words(t, save(t, "read-me-first-alone.pdf", readme.PDF))

	// "Your copy" starts with Read me first; "Mail to the IRS" ends with a supporting statement
	yourCopy := join("merged-your-copy.pdf", readme.PDF, irs)
	mail := join("merged-mail.pdf", irs, statement.PDF)
	for _, path := range []string{yourCopy, mail} {
		if got := pdfInfo(t, path)["Pages"]; got != "3" {
			t.Errorf("%s: %s pages, want 3", filepath.Base(path), got)
		}
	}
	irsText := func(path string, page int) string {
		n := strconv.Itoa(page)
		return flat(tool(t, false, "pdftotext", "-raw", "-f", n, "-l", n, path, "-"))
	}
	wantText(t, "your copy page 1", irsText(yourCopy, 1), "Read me first", "This page is not an IRS form: don’t mail it.",
		"“Where Do You File?”", "Ferrante household · 2026 return", "Your copy · don’t mail", "Page 1 of 1")
	yourCopyPDF, err := os.ReadFile(yourCopy)
	if err != nil {
		t.Fatal(err)
	}
	wantStamp(t, "your copy page 1", pageContents(t, yourCopyPDF)[0], "DRAFT — NOT FOR FILING")
	// the form reads exactly as the IRS file does on its own
	form := irsText(save(t, "irs-f1040.pdf", irs), 1)
	if form == "" || irsText(yourCopy, 2) != form || irsText(mail, 1) != form {
		t.Errorf("the IRS form's first page reads differently after the merge")
	}
	wantText(t, "your copy page 2", irsText(yourCopy, 2), "Form1040 2025 U.S. Individual Income Tax Return",
		"Department of the Treasury—Internal Revenue Service", "HAROLD", "FERRANTE", "MARIA", "1428 NE ALBERTA ST",
		"PORTLAND", "97211")
	wantText(t, "mail page 3", irsText(mail, 3), "Statement 2: Form 1040, Dependents (continued)",
		"Rosa Bianchi ___-__-____ Mother x")

	// our page is set exactly as before the merge: same words at the same places
	merged := words(t, yourCopy)
	var page1 []word
	for _, w := range merged {
		if w.page == 1 {
			page1 = append(page1, w)
		}
	}
	if len(page1) != len(alone) {
		t.Fatalf("page 1 has %d words after the merge, %d before", len(page1), len(alone))
	}
	for i := range alone {
		a, b := alone[i], page1[i]
		if a.text != b.text || abs(a.x0-b.x0) > 0.01 || abs(a.y0-b.y0) > 0.01 || abs(a.x1-b.x1) > 0.01 {
			t.Errorf("word moved in the merge: %v became %v", a, b)
		}
	}
	for _, path := range []string{yourCopy, mail} {
		if n := len(renderPNG(t, path, 40, false)); n != 3 {
			t.Errorf("%s: %d pictures", filepath.Base(path), n)
		}
	}
}

func abs(v float64) float64 {
	if v < 0 {
		return -v
	}
	return v
}

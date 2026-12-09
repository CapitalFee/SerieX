package pages

import (
	"bytes"
	"fmt"
	"math"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"
)

// rawText is the text of one page (1-based) in the order it was drawn.
func rawText(t *testing.T, path string, page int) string {
	t.Helper()
	n := strconv.Itoa(page)
	return tool(t, true, "pdftotext", "-raw", "-f", n, "-l", n, path, "-")
}

func wantText(t *testing.T, what, text string, want ...string) {
	t.Helper()
	for _, w := range want {
		if !strings.Contains(text, w) {
			t.Errorf("%s: missing %q", what, w)
		}
	}
}

// TestSamplesRender renders every sample document, validates it and renders its pages to pictures.
// With SXT_PAGES_OUT set, the PDFs and pictures stay there to be looked at.
func TestSamplesRender(t *testing.T) {
	needPoppler(t)
	docs := []struct {
		name string
		doc  *Document
	}{
		{"read-me-first.pdf", readMeFirst(true)},
		{"sales-statement.pdf", salesStatement(sales(60))},
		{"checklist.pdf", checklistDoc()},
		{"charts.pdf", chartDoc()},
		{"amount-summary.pdf", amountSummary()},
		{"planning-report.pdf", planningReport(true)},
		{"corrected-figures.pdf", correctedFigures()},
		{"stand-in.pdf", standIn()},
		{"dependents.pdf", dependentsStatement()},
	}
	for _, s := range docs {
		t.Run(strings.TrimSuffix(s.name, ".pdf"), func(t *testing.T) {
			res := render(t, s.doc)
			validate(t, res.PDF)
			path := save(t, s.name, res.PDF)
			if files := renderPNG(t, path, 50, true); len(files) != res.Pages {
				t.Errorf("%d pictures for %d pages", len(files), res.Pages)
			}
			if len(res.Warnings) > 0 {
				t.Errorf("warnings: %q", res.Warnings)
			}
		})
	}
}

func TestReadMeFirst(t *testing.T) {
	needPoppler(t)
	res := render(t, readMeFirst(true))
	validate(t, res.PDF)
	if res.Pages != 1 || len(res.Replacements) != 0 || len(res.Warnings) != 0 {
		t.Fatalf("pages %d, replacements %v, warnings %v", res.Pages, res.Replacements, res.Warnings)
	}
	path := save(t, "read-me-first.pdf", res.PDF)

	info := pdfInfo(t, path)
	for k, v := range map[string]string{
		"Title":        "Ferrante household 2026 return - your copy",
		"Subject":      "Read me first: how to sign, attach and mail the 2026 return",
		"Keywords":     "SerieX Tax, 2026, Form 1040",
		"Author":       "SerieX Tax",
		"Creator":      "SerieX Tax",
		"Producer":     "SerieX Tax",
		"CreationDate": "2026-11-01T09:30:00-07",
		"ModDate":      "2026-11-01T09:30:00-07",
		"Pages":        "1",
		"Page size":    "612 x 792 pts (letter)",
		"PDF version":  "1.7",
		"Encrypted":    "no",
	} {
		if info[k] != v {
			t.Errorf("pdfinfo %s = %q, want %q", k, info[k], v)
		}
	}

	// the two standard fonts, WinAnsi encoded, not embedded
	fonts := strings.Split(strings.TrimSpace(tool(t, true, "pdffonts", path)), "\n")
	if len(fonts) != 4 || !regexp.MustCompile(`^Helvetica\s+Type 1\s+WinAnsi\s+no\s+no\s+no`).MatchString(fonts[2]) ||
		!regexp.MustCompile(`^Helvetica-Bold\s+Type 1\s+WinAnsi\s+no\s+no\s+no`).MatchString(fonts[3]) {
		t.Errorf("fonts:\n%s", strings.Join(fonts, "\n"))
	}

	text := flat(rawText(t, path, 1))
	wantText(t, "read me first", text,
		"Ferrante household · 2026 return Your copy · draft of Nov 1, 2026 Read me first",
		"This page is not an IRS form: don’t mail it.",
		"1. Check every page. You are responsible for the return you file.",
		"2. Sign and date Form 1040, page 2, in ink. Both of you sign.",
		"3. Attach to the front of page 1: Copy B of the W-2s from Brightline Logistics and Lakeview School District, "+
			"and the 1099-R page of the Meridian statement (federal tax was withheld from it).",
		"4. Keep the pages in this order: Form 1040, Schedule 1, Schedule B, Schedule D, Schedule 8812, Form 8889.",
		"Department of the Treasury Internal Revenue Service Ogden, UT 84201-0002 Address from the 2025 instructions, page 125",
		"6. File by Apr 15, 2027. Your refund of $1,668 comes by direct deposit to the account ending 1234.",
		"SerieX doesn’t file electronically: to file online, copy these numbers into a filing service.",
		"• Pages 2 to 11: the forms you mail, in the same order, each marked “Your copy · don’t mail”.",
		"Refund (line 34) $1,668",
		"It is not tax advice.", "Page 1 of 1", "Your copy · don’t mail",
	)
	// the stamp is drawn last, translucent, diagonal from the lower left to the upper right corner
	content := streams(t, res.PDF)[0]
	wantStamp(t, "read me first", content, "DRAFT — NOT FOR FILING")
	angle := math.Atan2(PageHeight, PageWidth)
	tm := fmt.Sprintf("%.4f %.4f %.4f %.4f", math.Cos(angle), math.Sin(angle), -math.Sin(angle), math.Cos(angle))
	if i := strings.Index(content, "q /GS1 gs "+DraftRed.fill()); i < 0 || !strings.Contains(content[i:], tm) {
		t.Errorf("stamp not drawn in red at %s:\n%s", tm, content[max(0, len(content)-300):])
	}
	// The stamp stays out of the page's text: poppler, in its usual reading order, reads the stamped page
	// exactly as it reads the page without the stamp.
	stamped := readMeFirst(true)
	stamped.opt.MarginNote = ""
	unstamped := readMeFirst(false)
	if a, b := tool(t, true, "pdftotext", save(t, "read-me-first-stamp.pdf", render(t, stamped).PDF), "-"),
		tool(t, true, "pdftotext", save(t, "read-me-first-unstamped.pdf", render(t, unstamped).PDF), "-"); a != b {
		t.Errorf("the stamp changes the page's text:\n%s\nwithout the stamp:\n%s", a, b)
	}
	// the address lines are separate lines, in order
	lines := strings.Split(rawText(t, path, 1), "\n")
	at := func(s string) int {
		for i, ln := range lines {
			if strings.TrimSpace(ln) == s {
				return i
			}
		}
		return -1
	}
	if a, b, c := at("Department of the Treasury"), at("Internal Revenue Service"), at("Ogden, UT 84201-0002"); a < 0 || b != a+1 || c != b+1 {
		t.Errorf("address lines at %d, %d, %d", a, b, c)
	}

	// nothing outside the margins, nothing overlapping (checked without the diagonal stamp)
	plain := render(t, readMeFirst(false))
	checkLayout(t, words(t, save(t, "read-me-first-plain.pdf", plain.PDF)), DefaultMargins, "")
}

// cells finds the words of a table row: the words on the given page whose tops are within a band.
func band(ws []word, page int, y0, y1, x0, x1 float64) []word {
	var out []word
	for _, w := range ws {
		if w.page == page && w.y0 >= y0-0.5 && w.y0 < y1-0.5 && w.x0 >= x0-0.5 && w.x1 <= x1+0.5 {
			out = append(out, w)
		}
	}
	return out
}

func join(ws []word) string {
	var s []string
	for _, w := range ws {
		s = append(s, w.text)
	}
	return strings.Join(s, " ")
}

var dateRE = regexp.MustCompile(`^\d\d/\d\d/\d{4}$`)

func TestThreePageTable(t *testing.T) {
	needPoppler(t)
	lots := sales(60)
	res := render(t, salesStatement(lots))
	validate(t, res.PDF)
	if res.Pages != 3 || len(res.Warnings) != 0 {
		t.Fatalf("pages %d, warnings %v", res.Pages, res.Warnings)
	}
	path := save(t, "three-page-table.pdf", res.PDF)
	ws := words(t, path)
	checkLayout(t, ws, DefaultMargins, "")

	// column edges: left margin 54, fixed widths 56+56+70+70+72+34 = 358, the description takes 504-358
	edges := []float64{54, 200, 256, 312, 382, 452, 524, 558}
	for p := 1; p <= 3; p++ {
		text := flat(rawText(t, path, p))
		wantText(t, fmt.Sprintf("page %d", p), text, "Investment Bought Sold Proceeds Cost Gain or (loss) Term",
			fmt.Sprintf("Page %d of 3", p), "Harold and Maria Ferrante · 2026 Form 1040")
		if p > 1 {
			wantText(t, fmt.Sprintf("page %d", p), text, "Sales reported on Form 1099-B (continued)")
		}
	}

	// Each row starts with its date of purchase. Every row is whole: all of its description lines sit on
	// the page of its dates, between it and the next row. Amounts end at their column's right edge less
	// the 5-point cell padding.
	type start struct {
		page int
		y    float64
	}
	var starts []start
	for _, w := range ws {
		if dateRE.MatchString(w.text) && w.x0 >= edges[1]-0.5 && w.x1 <= edges[2]+0.5 {
			starts = append(starts, start{w.page, w.y0})
		}
	}
	if len(starts) != len(lots) {
		t.Fatalf("found %d rows, want %d", len(starts), len(lots))
	}
	perPage := map[int]int{}
	var proceeds, cost int64
	for i, s := range starts {
		lot := lots[i]
		proceeds += lot.proceeds
		cost += lot.cost
		perPage[s.page]++
		end := 1e9
		if i+1 < len(starts) && starts[i+1].page == s.page {
			end = starts[i+1].y
		}
		end = math.Min(end, s.y+4*tableLH) // the totals row or the page end is further down
		if got := join(band(ws, s.page, s.y, end, edges[0], edges[1])); got != lot.desc {
			t.Errorf("row %d: description on its page is %q, want %q", i+1, got, lot.desc)
		}
		line := band(ws, s.page, s.y, s.y+tableLH, edges[1], edges[7])
		want := []string{lot.acquired, lot.sold, money(lot.proceeds), money(lot.cost), money(lot.proceeds - lot.cost)}
		if got := join(line); !strings.HasPrefix(got, strings.Join(want, " ")) {
			t.Errorf("row %d: %q, want %q", i+1, got, want)
		}
		for _, w := range line {
			for c, right := range map[int]float64{3: edges[4] - cellPadX, 4: edges[5] - cellPadX, 5: edges[6] - cellPadX} {
				if w.x0 > edges[c]-0.5 && w.x1 < edges[c+1]+0.5 && math.Abs(w.x1-right) > 0.05 {
					t.Errorf("row %d: amount %v does not end at %.2f", i+1, w, right)
				}
			}
		}
	}
	if perPage[3] < 2 {
		t.Errorf("the last page has %d rows; the last two rows and the totals should stay together", perPage[3])
	}
	last := flat(rawText(t, path, 3))
	wantText(t, "totals", last, fmt.Sprintf("Total of 60 sales %s %s %s", money(proceeds), money(cost), money(proceeds-cost)))

	// every other row is shaded: 30 of 60 rows get the stripe color
	stripes := strings.Count(strings.Join(streams(t, res.PDF), "\n"), stripe.fill())
	if stripes != 30 {
		t.Errorf("%d shaded rows, want 30", stripes)
	}
}

func TestChecklist(t *testing.T) {
	needPoppler(t)
	res := render(t, checklistDoc())
	validate(t, res.PDF)
	path := save(t, "checklist.pdf", res.PDF)
	text := flat(rawText(t, path, 1))
	for _, it := range todo {
		wantText(t, "checklist", text, it.Lead+" "+it.Text)
	}
	if strings.ContainsAny(text, "☐☑✓?") {
		t.Errorf("box characters in the text: %s", text)
	}
	// boxes are drawn: one stroked 9-point square per step, one check mark for the step that is done
	content := strings.Join(streams(t, res.PDF), "\n")
	if n := strings.Count(content, " 9 9 re S"); n != len(todo) {
		t.Errorf("%d boxes, want %d", n, len(todo))
	}
	if n := strings.Count(content, "1.3 w 1 J 1 j"); n != 1 {
		t.Errorf("%d check marks, want 1", n)
	}
	checkLayout(t, words(t, path), DefaultMargins, "")
	// each box sits beside the first line of its step: the box's top is level with the capital letters
	boxRE := regexp.MustCompile(`([\d.]+) ([\d.]+) 9 9 re S`)
	var boxTops []float64
	for _, m := range boxRE.FindAllStringSubmatch(content, -1) {
		y, _ := strconv.ParseFloat(m[2], 64)
		boxTops = append(boxTops, PageHeight-(y+9))
	}
	ws := words(t, path)
	for i, it := range todo {
		lead := strings.Fields(it.Lead)[0]
		found := false
		for _, w := range ws {
			if w.text == lead && w.x0 > 70 && w.x0 < 75 && math.Abs(w.y0-boxTops[i]) < 1.5 {
				found = true
			}
		}
		if !found {
			t.Errorf("step %d: no %q level with its box (top %.1f)", i+1, lead, boxTops[i])
		}
	}
}

// fills reads the filled rectangles of a content stream, with their color.
type fill struct {
	color      string
	x, y, w, h float64
}

var fillRE = regexp.MustCompile(`([\d.]+ [\d.]+ [\d.]+) rg ([\d.-]+) ([\d.-]+) ([\d.-]+) ([\d.-]+) re f`)

func fills(content string) []fill {
	var out []fill
	for _, m := range fillRE.FindAllStringSubmatch(content, -1) {
		f := func(s string) float64 { v, _ := strconv.ParseFloat(s, 64); return v }
		out = append(out, fill{m[1], f(m[2]), f(m[3]), f(m[4]), f(m[5])})
	}
	return out
}

func TestBarChart(t *testing.T) {
	needPoppler(t)
	res := render(t, chartDoc())
	validate(t, res.PDF)
	path := save(t, "bar-chart.pdf", res.PDF)
	text := flat(rawText(t, path, 1))
	wantText(t, "chart", text,
		"Where your income sits · 2026 · joint return",
		"10% $0 to $24,800 full", "12% $24,800 to $100,800 full", "22% $100,800 to $211,400 you are here",
		"24% $211,400 to $403,550 starts $24,178 above your regular income",
		"0% on gains ends: $98,900", "Regular income $187,222", "Taxable income $207,350",
		"$0", "$100,000", "$400,000", "so yours pay 15%.",
		"Put more into Harold’s 401(k) $3,190", "Sell investments that lost value $1,998",
		"Fill up the health savings account $825", "they add up to $6,013.")
	checkLayout(t, words(t, path), DefaultMargins, "")

	content := strings.Join(streams(t, res.PDF), "\n")
	purple, slate, gray := PlanPurple.ops(), Neutral.colors().strong.ops(), track.ops()
	var bars, tracks []fill
	for _, f := range fills(content) {
		switch f.color {
		case purple, slate:
			bars = append(bars, f)
		case gray:
			tracks = append(tracks, f)
		}
	}
	// income chart: 3 filled bars (the 24% bracket is empty) and 4 tracks; savings chart: 3 bars
	if len(bars) != 6 || len(tracks) != 4 {
		t.Fatalf("%d bars and %d tracks, want 6 and 4", len(bars), len(tracks))
	}
	// one scale: x(v) = x0 + v*k, read from the 10% bar's start and the 24% track's end (the content keeps
	// two decimals, so positions agree to a few hundredths of a point)
	x0 := bars[0].x
	k := (tracks[3].x + tracks[3].w - x0) / 403_550
	scale := func(v float64) float64 { return x0 + v*k }
	near := func(what string, got, want float64) {
		if math.Abs(got-want) > 0.03 {
			t.Errorf("%s at %.2f, want %.2f", what, got, want)
		}
	}
	near("10% bar end", bars[0].x+bars[0].w, scale(24_800))
	near("12% bar start", bars[1].x, scale(24_800))
	near("12% bar end", bars[1].x+bars[1].w, scale(100_800))
	near("22% bar start", bars[2].x, scale(100_800))
	near("22% bar end (income)", bars[2].x+bars[2].w, scale(187_222))
	near("22% track end", tracks[2].x+tracks[2].w, scale(211_400))
	near("24% track start", tracks[3].x, scale(211_400))
	if bars[2].color != purple {
		t.Errorf("the bracket you are in is %s, want plan purple", bars[2].color)
	}
	// marker lines are at their values on the same scale
	markRE := regexp.MustCompile(`\[2\.5 1\.8\] 0 d ([\d.]+) [\d.]+ m ([\d.]+) [\d.]+ l S`)
	var marks []float64
	for _, m := range markRE.FindAllStringSubmatch(content, -1) {
		x, _ := strconv.ParseFloat(m[1], 64)
		marks = append(marks, x)
	}
	if len(marks) != 3 {
		t.Fatalf("%d marker lines, want 3", len(marks))
	}
	near("0% gains marker", marks[0], scale(98_900))
	near("regular income marker", marks[1], scale(187_222))
	near("taxable income marker", marks[2], scale(207_350))
	// savings chart: bars start together and are as long as their savings
	sv := bars[3:]
	for _, b := range sv[1:] {
		near("savings bar start", b.x, sv[0].x)
	}
	if r := sv[1].w / sv[0].w; math.Abs(r-1998.0/3190) > 1e-3 {
		t.Errorf("bar ratio %.4f, want %.4f", r, 1998.0/3190)
	}
	if r := sv[2].w / sv[0].w; math.Abs(r-825.0/3190) > 1e-3 {
		t.Errorf("bar ratio %.4f, want %.4f", r, 825.0/3190)
	}
}

func TestPlanningReport(t *testing.T) {
	needPoppler(t)
	res := render(t, planningReport(true))
	validate(t, res.PDF)
	path := save(t, "planning-report.pdf", res.PDF)
	if res.Pages < 4 || len(res.Warnings) != 0 {
		t.Fatalf("pages %d, warnings %v", res.Pages, res.Warnings)
	}
	// the report's minus signs and stars aren't in WinAnsi: they print as - and * and are reported
	got := map[string]string{}
	for _, r := range res.Replacements {
		got[r.Char] = fmt.Sprintf("%s %s %d", r.Code, r.With, r.Count)
	}
	if len(got) != 2 || got["−"] != "U+2212 - 7" || got["★"] != "U+2605 * 2" {
		t.Errorf("replacements = %+v", res.Replacements)
	}

	var all strings.Builder
	for p := 1; p <= res.Pages; p++ {
		text := flat(rawText(t, path, p))
		wantText(t, fmt.Sprintf("page %d", p), text, "Ferrante household · 2026 tax plan Max savings * · Nov 1, 2026",
			fmt.Sprintf("Page %d of %d", p, res.Pages), "It is not tax advice.")
		wantStamp(t, fmt.Sprintf("page %d", p), streams(t, res.PDF)[p-1], "PLAN · NOT FOR FILING · Max savings")
		all.WriteString(text + " ")
	}
	text := all.String()
	prev := -1
	for _, h := range []string{"1. At a glance", "What to do and when", "2. Each step explained", "3. Investments to sell",
		"4. Plans compared", "5. This year and next", "6. Where your income sits", "7. What this plan leaves out",
		"8. Assumptions, estimates and sources"} {
		i := strings.Index(text, h)
		if i <= prev {
			t.Errorf("section %q missing or out of order", h)
		}
		prev = i
	}
	wantText(t, "report", text,
		"Your 2026 tax $24,919 $6,013 less than your return ($30,932)",
		"At filing Refund $4,491 $2,823 more than your return’s refund of $1,668",
		"Cash needed $3,750 by Apr 15, 2027, for the health savings account",
		"Before Nov 6: Ask Brightline payroll to add $3,625 to each of Harold’s last 4 paychecks",
		"Room left $14,500 $24,500 limit - $10,000 already put in",
		"Total $22,156.75 $34,078.75 (11,922.00)",
		"Your 2026 tax $30,932 $24,919 $24,052 (best) $29,319",
		"Difference -$241 +$374 +$133",
		"22% $100,800 to $211,400 you are here",
		"3.8% tax on investment income $8,750 away starts at adjusted gross income over $250,000",
		"https://www.irs.gov/ pub/irs-drop/rp-25-32.pdf")

	// without the stamp: nothing overlaps, and no heading is left at the bottom of a page
	plain := render(t, planningReport(false))
	ppath := save(t, "planning-report-plain.pdf", plain.PDF)
	ws := words(t, ppath)
	checkLayout(t, ws, DefaultMargins, "")
	headings := regexp.MustCompile(`^[1-8]\.$`)
	for _, w := range ws {
		if !headings.MatchString(w.text) || w.x0 > 55 {
			continue
		}
		below := 0
		for _, o := range ws {
			if o.page == w.page && o.y0 > w.y1+4 && o.y1 < PageHeight-DefaultMargins.Bottom-30 {
				below++
			}
		}
		if below < 10 {
			t.Errorf("heading %v has only %d words under it on its page", w, below)
		}
	}
}

func TestOtherPages(t *testing.T) {
	needPoppler(t)
	cases := []struct {
		name string
		doc  *Document
		want []string
	}{
		{"corrected-figures.pdf", correctedFigures(), []string{"Corrected figures, not an IRS form",
			"Line What it is As filed Corrected Change", "34 Refund 1,668 1,712 +44",
			"SerieX can’t make Form 1040-X yet. Use these figures with the IRS form or a tax professional."}},
		{"stand-in.pdf", standIn(), []string{"Not an IRS form: Schedule D figures for checking",
			"The IRS hasn’t posted a 2027 Schedule D yet", "16 Total (3,000)"}},
		{"dependents.pdf", dependentsStatement(), []string{"Statement 2: Form 1040, Dependents (continued)",
			"First name Last name Social Security number Relationship Child tax credit Credit for other",
			"Rosa Bianchi ___-__-____ Mother x", "Attach this statement behind the last schedule. Page 1 of 1"}},
	}
	for _, c := range cases {
		res := render(t, c.doc)
		validate(t, res.PDF)
		path := save(t, c.name, res.PDF)
		wantText(t, c.name, flat(rawText(t, path, 1)), c.want...)
		if c.name == "stand-in.pdf" {
			wantStamp(t, c.name, streams(t, res.PDF)[0], "DRAFT — NOT FOR FILING")
		}
		if res.Pages != 1 {
			t.Errorf("%s: %d pages", c.name, res.Pages)
		}
	}
}

// filler makes a document whose first page has exactly room points left after a first line.
func filler(o Options, room float64) *Document {
	d := New(o)
	d.Paragraph(T("Filler."))
	full := PageHeight - DefaultMargins.Top - DefaultMargins.Bottom // no header or footer
	d.Space(full - bodyLH - 7 - room)
	return d
}

func pagesOf(t *testing.T, d *Document, name string) []string {
	t.Helper()
	res := render(t, d)
	validate(t, res.PDF)
	path := save(t, name, res.PDF)
	var out []string
	for p := 1; p <= res.Pages; p++ {
		out = append(out, flat(rawText(t, path, p)))
	}
	return out
}

func TestPageBreaks(t *testing.T) {
	needPoppler(t)
	o := Options{NoPageNumbers: true, Created: sampleTime}
	five := "Line one\nLine two\nLine three\nLine four\nLine five"

	// room for one line: a paragraph never leaves a single line at the bottom of a page
	d := filler(o, 21)
	d.Paragraph(T(five))
	if got := pagesOf(t, d, "orphan.pdf"); len(got) != 2 || got[0] != "Filler." || got[1] != flat(five) {
		t.Errorf("orphan: %q", got)
	}
	// room for four lines of five: three go on the first page, so the next page starts with two
	d = filler(o, 60)
	d.Paragraph(T(five))
	if got := pagesOf(t, d, "widow.pdf"); len(got) != 2 || got[0] != "Filler. Line one Line two Line three" ||
		got[1] != "Line four Line five" {
		t.Errorf("widow: %q", got)
	}
	// room for four lines: four lines fit exactly
	d = filler(o, 56)
	d.Paragraph(T("Line one\nLine two\nLine three\nLine four"))
	if got := pagesOf(t, d, "fits.pdf"); len(got) != 1 {
		t.Errorf("fits: %q", got)
	}
	// a heading goes to the next page with the start of its paragraph
	d = filler(o, 40)
	d.Heading(2, "Each step explained")
	d.Paragraph(T("One\nTwo\nThree"))
	if got := pagesOf(t, d, "heading.pdf"); len(got) != 2 || got[0] != "Filler." ||
		got[1] != "Each step explained One Two Three" {
		t.Errorf("heading: %q", got)
	}
	// a short table stays on one page
	tb := Table{Caption: "Plans compared", Columns: []Column{{Header: "Plan"}, {Header: "Tax", Align: Right}}}
	for i := range 10 {
		tb.Rows = append(tb.Rows, R(fmt.Sprintf("Plan %d", i+1), commas(int64(24_000+i*100))))
	}
	d = filler(o, 150)
	d.Table(tb)
	if got := pagesOf(t, d, "short-table.pdf"); len(got) != 2 || got[0] != "Filler." {
		t.Errorf("short table: %q", got)
	}
	// a short key-value block and a short list stay whole too
	d = filler(o, 40)
	d.KeyValues(KeyValues{Rows: []KeyValue{{Key: "A", Value: "1"}, {Key: "B", Value: "2"}, {Key: "C", Value: "3"}}})
	if got := pagesOf(t, d, "short-kv.pdf"); len(got) != 2 || got[1] != "A 1 B 2 C 3" {
		t.Errorf("short key-value block: %q", got)
	}
	d = filler(o, 40)
	d.Bullets(Items("First", "Second", "Third")...)
	if got := pagesOf(t, d, "short-list.pdf"); len(got) != 2 || got[1] != "• First • Second • Third" {
		t.Errorf("short list: %q", got)
	}
	// page breaks: one in the middle starts a page, one at the end adds nothing, two in a row add one page
	d = New(o)
	d.Paragraph(T("First page"))
	d.PageBreak()
	d.PageBreak()
	d.Paragraph(T("Second page"))
	d.PageBreak()
	if got := pagesOf(t, d, "breaks.pdf"); len(got) != 2 || got[0] != "First page" || got[1] != "Second page" {
		t.Errorf("page breaks: %q", got)
	}
	// space at the top of a page is dropped
	d = filler(o, 30)
	d.Space(100)
	d.Paragraph(T("After the space"))
	res := render(t, d)
	ws := words(t, save(t, "space.pdf", res.PDF))
	for _, w := range ws {
		if w.text == "After" && (w.page != 2 || w.y0 > DefaultMargins.Top+3) {
			t.Errorf("text after a space that ran off the page: %v", w)
		}
	}
}

// pageWith returns the page (1-based) whose content draws a text starting with s, or 0.
func pageWith(contents []string, s string) int {
	for i, c := range contents {
		if strings.Contains(c, "("+s) {
			return i + 1
		}
	}
	return 0
}

// TestHeadingsStayWithWhatFollows moves a heading and the block after it down the first page, two points
// at a time, and checks that the heading always shares a page with the start of that block: a three-line
// paragraph (which can't break), blank space between them, a second heading, long lists, a long check
// list, key-value block and table, tiles, a chart and a callout taller than a page, and a chart and a
// callout that fit on a page alone but not together with their heading.
func TestHeadingsStayWithWhatFollows(t *testing.T) {
	o := Options{NoPageNumbers: true, Created: sampleTime}
	three := "Alpha one\nline two\nline three"
	items := Items(three)
	steps := []CheckItem{{Lead: "Alpha", Text: "one\nline two\nline three"}}
	kv := KeyValues{Rows: []KeyValue{{Key: "Alpha", Value: "1"}}}
	tb := Table{Caption: "Alpha table", Columns: []Column{{Header: "Line"}, {Header: "Amount", Align: Right}}}
	tall := BarChart{Title: "Alpha chart"}
	page := BarChart{Title: "Alpha chart"} // 40 rows of 17 points and its title: 697 of the page's 718 points
	for i := range 60 {
		items = append(items, Item{T(fmt.Sprintf("Item %d", i+2))})
		steps = append(steps, CheckItem{Text: fmt.Sprintf("Step %d", i+2)})
		kv.Rows = append(kv.Rows, KeyValue{Key: fmt.Sprintf("Key %d", i+2), Value: "2"})
		tb.Rows = append(tb.Rows, R(fmt.Sprintf("Row %d", i+1), "1,000"))
		tall.Bars = append(tall.Bars, Bar{Label: fmt.Sprintf("Bar %d", i+1), Value: float64(i + 1)})
		if i < 40 {
			page.Bars = append(page.Bars, Bar{Label: fmt.Sprintf("Bar %d", i+1), Value: float64(i + 1)})
		}
	}
	lines := func(n int) string {
		var s []string
		for i := range n {
			s = append(s, fmt.Sprintf("Callout line %d", i+1))
		}
		return strings.Join(s, "\n")
	}
	cases := []struct {
		name string
		add  func(d *Document)
	}{
		{"paragraph", func(d *Document) { d.Paragraph(T(three)) }},
		{"space", func(d *Document) { d.Space(6); d.Paragraph(T(three)) }},
		{"second heading", func(d *Document) { d.Space(4); d.Heading(3, "Sub heading"); d.Paragraph(T(three)) }},
		{"bullets", func(d *Document) { d.Bullets(items...) }},
		{"numbered", func(d *Document) { d.Numbered(items...) }},
		{"checklist", func(d *Document) { d.Checklist(steps...) }},
		{"key-values", func(d *Document) { d.KeyValues(kv) }},
		{"table", func(d *Document) { d.Table(tb) }},
		{"tiles", func(d *Document) { d.Tiles(Tile{Label: "Alpha", Value: "$24,919", Detail: "less than your return"}) }},
		{"tall chart", func(d *Document) { d.BarChart(tall) }},
		{"tall callout", func(d *Document) { d.Callout(Neutral, "Alpha callout", T(lines(80))) }},
		{"page-high chart", func(d *Document) { d.BarChart(page) }},
		// 48 lines, the title and the padding: 708.5 points
		{"page-high callout", func(d *Document) { d.Callout(Plan, "Alpha callout", T(lines(48))) }},
	}
	_, err := exec.LookPath("pdftotext")
	poppler := err == nil
	for _, c := range cases {
		for room := 20.0; room <= 160; room += 2 {
			d := filler(o, room)
			d.Heading(2, "Zephyr section")
			c.add(d)
			res := render(t, d)
			contents := streams(t, res.PDF)
			if hp, bp := pageWith(contents, "Zephyr"), pageWith(contents, "Alpha"); hp == 0 || hp != bp {
				t.Errorf("%s, %v points left: the heading is on page %d and what follows it on page %d", c.name, room,
					hp, bp)
			}
			// a chart that breaks never leaves one bar alone on its last page
			if n := strings.Count(contents[len(contents)-1], "(Bar "); strings.HasSuffix(c.name, "chart") && n < 2 {
				t.Errorf("%s, %v points left: %d bar on the last page", c.name, room, n)
			}
			// once per case, poppler reads the pages too: the block's start follows the heading on its page,
			// after at most a list marker or the second heading
			if room == 76 && poppler {
				path := save(t, "heading-"+strings.ReplaceAll(c.name, " ", "-")+".pdf", res.PDF)
				for i, text := range strings.Split(tool(t, true, "pdftotext", "-raw", path, "-"), "\f") {
					text = flat(text)
					if _, after, ok := strings.Cut(text, "Zephyr section"); ok {
						if j := strings.Index(after, "Alpha"); j < 0 || j > len(" Sub heading ") {
							t.Errorf("%s: page %d reads %q", c.name, i+1, text)
						}
					}
				}
			}
		}
	}
}

// TestPageBreakSweep moves a document of every kind of block down the first page, six points at a time,
// and checks every page break: every line prints once, a paragraph leaves at least two lines on each
// page it spans, table rows never break and each page of rows starts with the header, and each heading
// shares a page with what follows it.
func TestPageBreakSweep(t *testing.T) {
	_, err := exec.LookPath("pdftotext")
	poppler := err == nil
	o := Options{NoPageNumbers: true, Created: sampleTime}
	numbered := func(prefix string, n int) []string {
		var s []string
		for i := range n {
			s = append(s, fmt.Sprintf("%s %d", prefix, i+1))
		}
		return s
	}
	tb := Table{Columns: []Column{{Header: "Hdr line", Width: 60}, {Header: "Hdr detail"},
		{Header: "Hdr amount", Width: 70, Align: Right}}}
	var lines []string // every line of text, each drawn once
	for i := range 14 {
		detail := numbered(fmt.Sprintf("Row %d detail", i+1), 2+i%4)
		tb.Rows = append(tb.Rows, R(fmt.Sprintf("Row %d", i+1), strings.Join(detail, "\n"), commas(int64(1000*(i+1)))))
		lines = append(lines, detail...)
	}
	var steps []CheckItem
	for _, s := range numbered("Check", 6) {
		steps = append(steps, CheckItem{Text: s})
	}
	kv := KeyValues{ValueAlign: Right}
	for _, k := range numbered("KV key", 5) {
		kv.Rows = append(kv.Rows, KeyValue{Key: k, Value: "$1,000"})
	}
	chart := BarChart{Title: "Chart title", Markers: []Marker{{Value: 3, Label: "Marker"}}}
	for i, s := range numbered("Bar label", 6) {
		chart.Bars = append(chart.Bars, Bar{Label: s, Value: float64(i + 1)})
	}
	para5, para9 := numbered("Para5 line", 5), numbered("Para9 line", 9)
	lines = append(lines, para5...)
	lines = append(lines, para9...)
	lines = append(lines, numbered("Check", 6)...)
	lines = append(lines, numbered("KV key", 5)...)
	lines = append(lines, numbered("Bar label", 6)...)
	lines = append(lines, numbered("Callout line", 4)...)

	for room := 0.0; room <= 660; room += 6 {
		d := filler(o, room)
		d.Heading(2, "Sweep heading A")
		d.Paragraph(T(strings.Join(para5, "\n")))
		d.Table(tb)
		d.Heading(3, "Sweep heading B")
		d.Checklist(steps...)
		d.KeyValues(kv)
		d.Heading(2, "Sweep heading C")
		d.BarChart(chart)
		d.Paragraph(T(strings.Join(para9, "\n")))
		d.Heading(2, "Sweep heading D")
		d.Callout(Neutral, "Callout title", T(strings.Join(numbered("Callout line", 4), "\n")))
		res := render(t, d)
		if len(res.Warnings) > 0 {
			t.Errorf("%v points left: warnings %q", room, res.Warnings)
		}
		contents := streams(t, res.PDF)
		where := func(s string) int { // the page of a line drawn once
			at := 0
			for i, c := range contents {
				if n := strings.Count(c, "("+s+")"); n > 0 {
					if n > 1 || at > 0 {
						t.Errorf("%v points left: %q is drawn more than once", room, s)
					}
					at = i + 1
				}
			}
			if at == 0 {
				t.Errorf("%v points left: %q is missing", room, s)
			}
			return at
		}
		for _, s := range lines {
			where(s)
		}
		for _, para := range [][]string{para5, para9} {
			per := map[int]int{}
			for _, s := range para {
				per[where(s)]++
			}
			for p, n := range per {
				if n < 2 && len(per) > 1 {
					t.Errorf("%v points left: page %d has %d line of %q", room, p, n, para[0])
				}
			}
		}
		rowPages := map[int]bool{}
		for i, r := range tb.Rows {
			p := where(r.Cells[0])
			rowPages[p] = true
			for _, s := range strings.Split(r.Cells[1], "\n") {
				if where(s) != p {
					t.Errorf("%v points left: row %d breaks across pages", room, i+1)
				}
			}
		}
		for p := range rowPages {
			if !strings.Contains(contents[p-1], "(Hdr line)") {
				t.Errorf("%v points left: page %d has rows but no header", room, p)
			}
		}
		for h, next := range map[string]string{"Sweep heading A": "Para5 line 1", "Sweep heading B": "Check 1",
			"Sweep heading C": "Chart title", "Sweep heading D": "Callout title"} {
			if hp, np := where(h), where(next); hp != np {
				t.Errorf("%v points left: %q is on page %d, %q on page %d", room, h, hp, next, np)
			}
		}
		// every tenth position, poppler checks that no word leaves the margins or overlaps another
		if poppler && int(room)%60 == 0 {
			checkLayout(t, words(t, save(t, fmt.Sprintf("sweep-%03d.pdf", int(room)), res.PDF)), DefaultMargins, "")
		}
	}
}

func TestLongRowsAndWideTables(t *testing.T) {
	needPoppler(t)
	// a row taller than a page is split between lines (with a warning) instead of running off the page
	long := strings.TrimSpace(strings.Repeat("A long explanation that goes on. ", 400))
	d := New(Options{Created: sampleTime})
	d.Table(Table{Caption: "Notes", Columns: []Column{{Header: "Line", Width: 40}, {Header: "Note"}},
		Rows: []Row{R("1", "Short."), R("2", long), R("3", "After.")}})
	res := render(t, d)
	validate(t, res.PDF)
	if res.Pages < 2 || len(res.Warnings) != 1 || !strings.Contains(res.Warnings[0], "taller than a page") {
		t.Errorf("pages %d, warnings %q", res.Pages, res.Warnings)
	}
	path := save(t, "long-row.pdf", res.PDF)
	ws := words(t, path)
	checkLayout(t, ws, DefaultMargins, "")
	n := 0
	for _, w := range ws {
		if w.text == "explanation" {
			n++
		}
	}
	if n != 400 {
		t.Errorf("%d of 400 repeats printed", n)
	}
	// columns wider than the page are narrowed, with a warning
	d = New(Options{Created: sampleTime})
	d.Table(Table{Caption: "Wide", Columns: []Column{{Header: "A", Width: 400}, {Header: "B", Width: 300},
		{Header: "C"}}, Rows: []Row{R("one", "two", "three")}})
	res = render(t, d)
	if len(res.Warnings) != 1 || !strings.Contains(res.Warnings[0], "narrowed") {
		t.Errorf("warnings %q", res.Warnings)
	}
	checkLayout(t, words(t, save(t, "wide-table.pdf", res.PDF)), DefaultMargins, "")

	// a long right header is shortened with an ellipsis instead of running into the left one
	d = New(Options{Created: sampleTime, HeaderLeft: "Ferrante household · 2026 return",
		HeaderRight: strings.Repeat("A very long header on the right side. ", 6)})
	d.Paragraph(T("Body"))
	path = save(t, "long-header.pdf", render(t, d).PDF)
	checkLayout(t, words(t, path), DefaultMargins, "")
	wantText(t, "long header", flat(rawText(t, path, 1)), "Ferrante household · 2026 return", "…")

	// a value past the end of a chart's scale is drawn at the end, with a warning
	d = New(Options{Created: sampleTime})
	d.BarChart(BarChart{Title: "Capped", Max: 100, Bars: []Bar{{Label: "Over", Value: 150, Text: "150"}}})
	if res = render(t, d); len(res.Warnings) != 1 || !strings.Contains(res.Warnings[0], "past the end of its scale") {
		t.Errorf("warnings %q", res.Warnings)
	}
	checkLayout(t, words(t, save(t, "capped-chart.pdf", res.PDF)), DefaultMargins, "")
}

// TestPageNumbersInBiggerFile numbers pages as part of "Your copy": Read me first is page 1 of 14, and
// the summary at the end takes pages 13 and 14.
func TestPageNumbersInBiggerFile(t *testing.T) {
	needPoppler(t)
	d := readMeFirst(false)
	d.opt.TotalPages = 14
	path := save(t, "numbered-first.pdf", render(t, d).PDF)
	wantText(t, "read me first", flat(rawText(t, path, 1)), "Page 1 of 14")
	d = amountSummary()
	d.opt.FirstPage, d.opt.TotalPages = 13, 14
	res := render(t, d)
	path = save(t, "numbered-last.pdf", res.PDF)
	if res.Pages != 2 {
		t.Fatalf("summary has %d pages", res.Pages)
	}
	wantText(t, "summary 1", flat(rawText(t, path, 1)), "Page 13 of 14")
	wantText(t, "summary 2", flat(rawText(t, path, 2)), "Page 14 of 14")
}

func TestReplacementsInDocument(t *testing.T) {
	needPoppler(t)
	d := New(Options{Title: "Nguyễn household → plan", Created: sampleTime, HeaderLeft: "Nguyễn household",
		HeaderRight: "Plan ★", Stamp: "PLAN · NOT FOR FILING · Ahorro ①", MarginNote: "Copia → no enviar"})
	d.Paragraph(T("Đặng → 401(k) ≥ $0"))
	d.Table(Table{Columns: []Column{{Header: "Who ★"}, {Header: "Amount", Align: Right}},
		Rows: []Row{R("Łukasz", "−$1,500")}})
	d.BarChart(BarChart{Bars: []Bar{{Label: "Ștefan", Value: 5, Text: "5 ✓"}}})
	d.Tiles(Tile{Label: "Tax ★", Value: "−$300", Detail: "less →"})
	res := render(t, d)
	validate(t, res.PDF)
	got := map[string]int{}
	with := map[string]string{}
	for _, r := range res.Replacements {
		got[r.Char] = r.Count
		with[r.Char] = r.With
	}
	want := map[string]int{"ễ": 1, "→": 3, "★": 3, "①": 1, "Đ": 1, "ặ": 1, "≥": 1, "Ł": 1, "−": 2, "Ș": 1, "✓": 1}
	for c, n := range want {
		if got[c] != n {
			t.Errorf("%s replaced %d times, want %d (all: %+v)", c, got[c], n, res.Replacements)
		}
	}
	if len(got) != len(want) {
		t.Errorf("replacements %+v", res.Replacements)
	}
	if with["→"] != "->" || with["①"] != "(1)" || with["−"] != "-" {
		t.Errorf("replacement spellings %v", with)
	}
	path := save(t, "replacements.pdf", res.PDF)
	text := flat(rawText(t, path, 1))
	wantText(t, "replacements", text, "Nguyên household Plan *", "Dang -> 401(k) >= $0", "Lukasz -$1,500",
		"Stefan 5 [x]", "Tax * -$300 less ->", "Copia -> no enviar")
	if content := streams(t, res.PDF)[0]; !strings.HasSuffix(strings.TrimSpace(content),
		`(PLAN \267 NOT FOR FILING \267 Ahorro \(1\)) Tj ET Q EMC`) {
		t.Errorf("stamp: %s", content[max(0, len(content)-200):])
	}
	// the document information keeps the real characters
	if info := pdfInfo(t, path); info["Title"] != "Nguyễn household → plan" {
		t.Errorf("title %q", info["Title"])
	}
	// rendering twice reports the same counts
	again := render(t, d)
	if fmt.Sprint(again.Replacements) != fmt.Sprint(res.Replacements) {
		t.Errorf("second render reported %v", again.Replacements)
	}
}

func TestDeterministicAndDefaults(t *testing.T) {
	a, b := render(t, planningReport(true)), render(t, planningReport(true))
	if !bytes.Equal(a.PDF, b.PDF) {
		t.Error("the same document with the same time made different bytes")
	}
	d := New(Options{Title: "Defaults"})
	d.Paragraph(T("Hello"))
	before := time.Now().Add(-time.Second)
	res := render(t, d)
	if !bytes.Contains(res.PDF, []byte("/Author (SerieX Tax)")) {
		t.Error("the author is not SerieX Tax")
	}
	m := regexp.MustCompile(`/CreationDate \(D:(\d{14})`).FindSubmatch(res.PDF)
	if m == nil {
		t.Fatal("no creation date")
	}
	created, err := time.ParseInLocation("20060102150405", string(m[1]), time.Local)
	if err != nil || created.Before(before.Truncate(time.Second)) || created.After(time.Now().Add(time.Second)) {
		t.Errorf("creation date %s is not now", m[1])
	}
	if got := pdfDate(time.Date(2027, 4, 15, 23, 59, 58, 0, time.UTC)); got != "D:20270415235958Z" {
		t.Errorf("UTC date %s", got)
	}
	if got := pdfDate(time.Date(2027, 1, 2, 3, 4, 5, 0, time.FixedZone("", 5*3600+30*60))); got != "D:20270102030405+05'30'" {
		t.Errorf("offset date %s", got)
	}
}

func TestChartSplitsAcrossPages(t *testing.T) {
	needPoppler(t)
	c := BarChart{Title: "Every sale, by gain", Markers: []Marker{{Value: 3_000, Label: "Loss limit $3,000"}},
		Ticks: []Tick{{0, "$0"}, {5_000, "$5,000"}, {10_000, "$10,000"}}, Note: "One bar per sale."}
	for i := range 60 {
		c.Bars = append(c.Bars, Bar{Label: fmt.Sprintf("Sale %d", i+1), Value: float64(500 + i*150),
			Text: "$" + commas(int64(500+i*150))})
	}
	d := New(Options{Created: sampleTime, FooterNote: notTaxAdvice})
	d.Heading(2, "Sales")
	d.BarChart(c)
	res := render(t, d)
	validate(t, res.PDF)
	if res.Pages != 2 || len(res.Warnings) != 1 || !strings.Contains(res.Warnings[0], "was split") {
		t.Fatalf("pages %d, warnings %q", res.Pages, res.Warnings)
	}
	path := save(t, "long-chart.pdf", res.PDF)
	ws := words(t, path)
	checkLayout(t, ws, DefaultMargins, "")
	p1, p2 := flat(rawText(t, path, 1)), flat(rawText(t, path, 2))
	wantText(t, "page 1", p1, "Sales Every sale, by gain Loss limit $3,000", "Sale 1 $500", "$10,000")
	wantText(t, "page 2", p2, "Every sale, by gain (continued) Loss limit $3,000", "Sale 60 $9,350", "$10,000",
		"One bar per sale.")
	for i := range 60 {
		label := fmt.Sprintf("Sale %d $%s", i+1, commas(int64(500+i*150)))
		if n := strings.Count(p1+" "+p2+" ", label+" "); n != 1 {
			t.Errorf("%q printed %d times", label, n)
		}
	}
}

func TestTilesAndCallouts(t *testing.T) {
	needPoppler(t)
	d := New(Options{Created: sampleTime})
	d.Tiles(
		Tile{Label: "Total tax", Value: "$24,919", Tone: Plan},
		Tile{Label: "Refund", Value: "$4,491", Tone: Refund},
		Tile{Label: "Owed", Value: "$443", Tone: Owe},
		Tile{Label: "To fix", Value: "2 findings", Tone: Alert},
		Tile{Label: "Very long value", Value: "$1,234,567,890,123 and more words", Detail: "shrinks, then wraps"},
	)
	d.Callout(Neutral, "A very long callout", T(strings.Repeat("Words that go on and on. ", 300)))
	res := render(t, d)
	validate(t, res.PDF)
	if res.Pages != 2 || len(res.Warnings) != 0 {
		t.Errorf("pages %d, warnings %q", res.Pages, res.Warnings)
	}
	path := save(t, "tiles-callout.pdf", res.PDF)
	ws := words(t, path)
	checkLayout(t, ws, DefaultMargins, "")
	// The callout breaks between lines, with a box of its own on each page: every word of it sits inside
	// the box on its page. A box is found by its accent stripe, 3 points wide down its left edge.
	stripeRE := regexp.MustCompile(regexp.QuoteMeta(Neutral.colors().strong.fill()) + ` 54 ([\d.]+) 3 ([\d.]+) re f`)
	contents := streams(t, res.PDF)
	calloutWords := map[string]bool{"Words": true, "that": true, "go": true, "on": true, "on.": true, "very": true,
		"callout": true} // words the tiles don't have
	for p := 1; p <= res.Pages; p++ {
		boxes := stripeRE.FindAllStringSubmatch(contents[p-1], -1)
		if len(boxes) != 1 {
			t.Fatalf("page %d has %d callout boxes, want 1", p, len(boxes))
		}
		y, _ := strconv.ParseFloat(boxes[0][1], 64)
		h, _ := strconv.ParseFloat(boxes[0][2], 64)
		top, bottom := PageHeight-(y+h), PageHeight-y
		n := 0
		for _, w := range ws {
			if w.page == p && calloutWords[w.text] {
				n++
				if w.y0 < top+calloutPad-0.5 || w.y1 > bottom-calloutPad+3 {
					t.Errorf("page %d: %v is outside its box (%.1f to %.1f)", p, w, top, bottom)
				}
			}
		}
		if n == 0 {
			t.Errorf("page %d has a callout box but none of its words", p)
		}
	}
	text := flat(rawText(t, path, 1))
	wantText(t, "tiles", text, "Total tax $24,919", "To fix 2 findings", "Very long value $1,234,567,890,123 and more words")
	content := strings.Join(streams(t, res.PDF), "\n")
	// five tiles make two rows (three and two); the first row's boxes are three across
	for _, tone := range []Tone{Plan, Refund, Owe, Alert} {
		if !strings.Contains(content, tone.colors().light.fill()) || !strings.Contains(content, tone.colors().text.fill()) {
			t.Errorf("tone %d colors not used", tone)
		}
	}
	var totalY, ownedY, longY float64
	for _, w := range ws {
		switch w.text {
		case "$24,919":
			totalY = w.y0
		case "$443":
			ownedY = w.y0
		case "$1,234,567,890,123":
			longY = w.y0
		}
	}
	if math.Abs(totalY-ownedY) > 0.01 || longY <= ownedY {
		t.Errorf("tile rows: total %.1f, owed %.1f, long %.1f", totalY, ownedY, longY)
	}
	n := 0
	for p := 1; p <= res.Pages; p++ {
		n += strings.Count(rawText(t, path, p), "Words that go on and on.")
	}
	if n != 300 {
		t.Errorf("%d of 300 callout sentences printed", n)
	}

	// a value too long for its tile even at the smallest size wraps inside the tile
	d = New(Options{Created: sampleTime})
	d.Tiles(
		Tile{Label: "At filing", Value: "Refund $4,491 if every step is done before the end of the year", Tone: Refund},
		Tile{Label: "Total tax", Value: "$24,919", Tone: Plan},
		Tile{Label: "Cash needed", Value: "$3,750", Tone: Owe},
	)
	d.Paragraph(T("After the tiles."))
	res = render(t, d)
	if len(res.Warnings) != 0 {
		t.Errorf("warnings %q", res.Warnings)
	}
	path = save(t, "long-tile.pdf", res.PDF)
	ws = words(t, path)
	checkLayout(t, ws, DefaultMargins, "")
	wantText(t, "long tile", flat(rawText(t, path, 1)), "At filing Refund $4,491 if every step is done before the end of "+
		"the year", "Total tax $24,919", "After the tiles.")
	// the first tile ends before the second begins: every word of its value is left of $24,919
	var second word
	for _, w := range ws {
		if w.text == "$24,919" {
			second = w
		}
	}
	lines := map[float64]bool{}
	for _, w := range ws {
		if w.text == "year" || w.text == "Refund" || w.text == "before" {
			lines[w.y0] = true
			if w.x1 > second.x0-tileGap-2*tilePad+0.5 {
				t.Errorf("%v runs into the next tile (%v)", w, second)
			}
		}
	}
	if len(lines) < 2 {
		t.Errorf("the long value is on %d line, want it wrapped", len(lines))
	}
}

// TestConcurrentRender renders documents in parallel, as the server does for several requests at once;
// run it with -race. The package's shared tables are read-only.
func TestConcurrentRender(t *testing.T) {
	want := render(t, planningReport(true)).PDF
	errs := make(chan error, 8)
	for range 8 {
		go func() {
			res, err := planningReport(true).Render()
			if err == nil && !bytes.Equal(res.PDF, want) {
				err = fmt.Errorf("a parallel render made different bytes")
			}
			errs <- err
		}()
	}
	for range 8 {
		if err := <-errs; err != nil {
			t.Error(err)
		}
	}
}

func TestRenderErrors(t *testing.T) {
	cases := map[string]func(d *Document){
		"heading level 4": func(d *Document) { d.Heading(4, "x") },
		"row 1 has 1 cells for 2 columns": func(d *Document) {
			d.Table(Table{Caption: "T", Columns: []Column{{Header: "a"}, {Header: "b"}}, Rows: []Row{R("only")}})
		},
		"totals row has 3 cells": func(d *Document) {
			d.Table(Table{Columns: []Column{{Header: "a"}, {Header: "b"}}, Total: []string{"a", "b", "c"}})
		},
		"no columns":                func(d *Document) { d.Table(Table{}) },
		"negative or missing width": func(d *Document) { d.Table(Table{Columns: []Column{{Header: "a", Width: -1}}}) },
		`table "NaN": column 1 has`: func(d *Document) {
			d.Table(Table{Caption: "NaN", Columns: []Column{{Header: "a", Width: math.NaN()}}})
		},
		`table "Inf": column 2 has`: func(d *Document) {
			d.Table(Table{Caption: "Inf", Columns: []Column{{Header: "a"}, {Header: "b", Flex: math.Inf(1)}}})
		},
		"key and value widths must be numbers": func(d *Document) { d.KeyValues(KeyValues{KeyWidth: math.NaN()}) },
		"space of +Inf points":                 func(d *Document) { d.Space(math.Inf(1)) },
		"negative or missing value":            func(d *Document) { d.BarChart(BarChart{Bars: []Bar{{Value: math.NaN()}}}) },
		"no bars":                              func(d *Document) { d.BarChart(BarChart{}) },
		"marker 1 has":                         func(d *Document) { d.BarChart(BarChart{Bars: []Bar{{Value: 1}}, Markers: []Marker{{Value: -1}}}) },
		"tiles: none":                          func(d *Document) { d.Tiles() },
	}
	for want, add := range cases {
		d := New(Options{})
		add(d)
		d.Paragraph(T("after"))
		if _, err := d.Render(); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: got error %v", want, err)
		}
	}
	for _, m := range []Margins{{Top: -1}, {Top: 400, Bottom: 300, Left: 54, Right: 54}, {Left: 250, Right: 250, Top: 40, Bottom: 40},
		{Top: math.NaN(), Right: 54, Bottom: 34, Left: 54}, {Top: 40, Right: math.Inf(1), Bottom: 34, Left: 54}} {
		d := New(Options{Margins: m})
		d.Paragraph(T("x"))
		if _, err := d.Render(); err == nil {
			t.Errorf("margins %+v: no error", m)
		}
	}
	// numbering beyond the file's end is refused
	d := New(Options{FirstPage: 14, TotalPages: 14})
	d.Paragraph(T("one"))
	d.PageBreak()
	d.Paragraph(T("two"))
	if _, err := d.Render(); err == nil || !strings.Contains(err.Error(), "more than the 14 pages") {
		t.Errorf("page numbers past the end: %v", err)
	}
	// an empty document is one valid page with its footer
	res := render(t, New(Options{}))
	validate(t, res.PDF)
	if res.Pages != 1 {
		t.Errorf("empty document has %d pages", res.Pages)
	}
}

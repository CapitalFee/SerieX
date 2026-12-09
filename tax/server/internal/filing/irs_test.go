package filing

import (
	"cmp"
	"fmt"
	"html"
	"maps"
	"math"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
	"unicode"
)

// These tests read the IRS PDFs the facts cite and check every mailing table
// row, territory address, quote, printed due date and holiday list against
// the text pdftotext finds on the cited pages. They need SXT_IRS_DIR, a
// folder holding those PDFs, each named as the last part of its URL in
// data/sources.json (i1040gi--2025.pdf, f4868--dft.pdf, ...). Without it
// they skip.

func irsPDF(t *testing.T, docID string) string {
	t.Helper()
	dir := os.Getenv("SXT_IRS_DIR")
	if dir == "" {
		t.Skip("SXT_IRS_DIR isn't set: the facts aren't checked against the IRS PDFs")
	}
	if _, err := exec.LookPath("pdftotext"); err != nil {
		t.Skip("pdftotext (poppler) is not installed; skipping the check against the IRS PDFs")
	}
	docs, err := Documents()
	if err != nil {
		t.Fatal(err)
	}
	d, ok := docs[docID]
	if !ok {
		t.Fatalf("unknown document %q", docID)
	}
	file := filepath.Join(dir, path.Base(d.URL))
	if _, err := os.Stat(file); err != nil {
		t.Fatalf("SXT_IRS_DIR is set but %s is missing; download it from %s", path.Base(d.URL), d.URL)
	}
	return file
}

var textCache = map[string]string{}

// pageText is the text of pages first to last in reading order.
func pageText(t *testing.T, pdf string, first, last int) string {
	t.Helper()
	key := fmt.Sprintf("%s#%d-%d", pdf, first, last)
	if s, ok := textCache[key]; ok {
		return s
	}
	out, err := exec.Command("pdftotext", "-q", "-enc", "UTF-8", "-raw", "-f", strconv.Itoa(first), "-l", strconv.Itoa(last), pdf, "-").Output()
	if err != nil {
		t.Fatalf("pdftotext %s pages %d-%d: %v", filepath.Base(pdf), first, last, err)
	}
	textCache[key] = string(out)
	return string(out)
}

func sourceText(t *testing.T, s Source) string {
	t.Helper()
	last := s.Page
	if s.ToPage > 0 {
		last = s.ToPage
	}
	return pageText(t, irsPDF(t, s.Doc), s.Page, last)
}

var ligatures = strings.NewReplacer("ﬁ", "fi", "ﬂ", "fl", "ﬀ", "ff", "ﬃ", "ffi", "ﬄ", "ffl")

// squash keeps what matters when comparing printed text with the facts: it
// drops spaces, line breaks, hyphens, dashes, periods and commas, joins
// words a soft hyphen split at a line break, and makes typographic quotes
// plain. Letters, digits and every other sign stay, in order.
func squash(s string) string {
	s = ligatures.Replace(strings.ReplaceAll(s, "­\n", ""))
	var b strings.Builder
	for _, r := range s {
		switch {
		case unicode.IsSpace(r), r == '­', r == '-', r == '‐', r == '‑', r == '–', r == '—', r == '.', r == ',':
		case r == '‘' || r == '’':
			b.WriteByte('\'')
		case r == '“' || r == '”':
			b.WriteByte('"')
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}

type pdfWord struct {
	x0, y0, x1, y1 float64
	text           string
}

var wordRe = regexp.MustCompile(`<word xMin="([0-9.]+)" yMin="([0-9.]+)" xMax="([0-9.]+)" yMax="([0-9.]+)">([^<]*)</word>`)

// pageWords is every word of a page with its box, in points from the top left.
func pageWords(t *testing.T, pdf string, page int) []pdfWord {
	t.Helper()
	out, err := exec.Command("pdftotext", "-q", "-enc", "UTF-8", "-bbox", "-f", strconv.Itoa(page), "-l", strconv.Itoa(page), pdf, "-").Output()
	if err != nil {
		t.Fatalf("pdftotext -bbox %s page %d: %v", filepath.Base(pdf), page, err)
	}
	var words []pdfWord
	for _, m := range wordRe.FindAllStringSubmatch(string(out), -1) {
		var v [4]float64
		for i := range v {
			v[i], _ = strconv.ParseFloat(m[i+1], 64)
		}
		if v[3]-v[1] > 30 {
			continue // text turned sideways, such as the DRAFT marks in the margins of IRS drafts
		}
		words = append(words, pdfWord{v[0], v[1], v[2], v[3], html.UnescapeString(m[5])})
	}
	return words
}

type textBlock struct {
	y0, y1 float64
	lines  []string
}

func (b textBlock) text() string { return strings.Join(b.lines, " ") }

// blocksIn groups the words that lie between x0 and x1 (and above yMax, when
// set) into lines, and the lines into blocks. A gap of 3 points or more, or
// a line that starts at one of splits, begins a new block.
func blocksIn(words []pdfWord, x0, x1, yMax float64, splits []float64) []textBlock {
	var ws []pdfWord
	for _, w := range words {
		if w.x0 >= x0-0.5 && w.x1 <= x1+0.5 && (yMax == 0 || w.y1 <= yMax) {
			ws = append(ws, w)
		}
	}
	slices.SortFunc(ws, func(a, b pdfWord) int { return cmp.Or(cmp.Compare(a.y0, b.y0), cmp.Compare(a.x0, b.x0)) })
	type line struct {
		y0, y1 float64
		words  []pdfWord
	}
	var lines []line
	for _, w := range ws {
		if n := len(lines); n > 0 && math.Abs(lines[n-1].y0-w.y0) < 2 {
			lines[n-1].words = append(lines[n-1].words, w)
			lines[n-1].y1 = max(lines[n-1].y1, w.y1)
			continue
		}
		lines = append(lines, line{w.y0, w.y1, []pdfWord{w}})
	}
	var blocks []textBlock
	for _, l := range lines {
		slices.SortFunc(l.words, func(a, b pdfWord) int { return cmp.Compare(a.x0, b.x0) })
		var parts []string
		for _, w := range l.words {
			parts = append(parts, w.text)
		}
		txt := strings.Join(parts, " ")
		split := slices.ContainsFunc(splits, func(s float64) bool { return math.Abs(s-l.y0) < 2 })
		if n := len(blocks); n > 0 && l.y0-blocks[n-1].y1 < 3 && !split {
			blocks[n-1].lines = append(blocks[n-1].lines, txt)
			blocks[n-1].y1 = max(blocks[n-1].y1, l.y1)
			continue
		}
		blocks = append(blocks, textBlock{l.y0, l.y1, []string{txt}})
	}
	return blocks
}

// beside finds the block of an address column that belongs to a row: the one
// that overlaps it most, or the nearest when none overlaps.
func beside(row textBlock, column []textBlock) string {
	best, bestScore := -1, math.Inf(-1)
	for i, c := range column {
		score := min(row.y1, c.y1) - max(row.y0, c.y0)
		if score <= 0 {
			score = -math.Abs((row.y0+row.y1)/2 - (c.y0+c.y1)/2)
		}
		if score > bestScore {
			best, bestScore = i, score
		}
	}
	if best < 0 {
		return ""
	}
	return column[best].text()
}

type column struct{ x0, x1 float64 }

// tablePart is one table on a page (Form 1040-ES prints two side by side).
type tablePart struct {
	who, noPay, pay column  // noPay is zero when the table has one address column
	yMax            float64 // ignore what lies below, such as a footnote touching the last row
	split           bool    // rows sit flush, so a new address starts a new row
}

// tableLayout says where an IRS mailing table sits on its page, measured
// with pdftotext -bbox.
type tableLayout struct {
	doc   string
	page  int
	parts []tablePart
	// Address lines a column heading prints once for every row (Form 4868).
	noPayHead, payHead []string
}

var form4868 = func(doc string, page int) tableLayout {
	return tableLayout{doc: doc, page: page,
		parts:     []tablePart{{who: column{30, 250}, pay: column{260, 440}, noPay: column{450, 580}}},
		payHead:   []string{"Internal Revenue Service"},
		noPayHead: []string{"Department of the Treasury", "Internal Revenue Service Center"}}
}

var tableLayouts = map[string]tableLayout{
	"f1040-i2025": {doc: "i1040gi-2025", page: 126,
		parts: []tablePart{{who: column{40, 282}, noPay: column{284, 420}, pay: column{430, 560}, yMax: 495}}},
	"f4868-2025":  form4868("f4868-2025", 4),
	"f4868-2026d": form4868("f4868-2026d", 5),
	"f1040es-2025": {doc: "f1040es-2025", page: 5, parts: []tablePart{
		{who: column{40, 190}, pay: column{195, 315}, yMax: 381, split: true},
		{who: column{318, 450}, pay: column{452, 580}, yMax: 381, split: true}}},
	"f1040es-2026": {doc: "f1040es-2026", page: 7, parts: []tablePart{
		{who: column{40, 190}, pay: column{195, 316}, yMax: 565, split: true},
		{who: column{318, 448}, pay: column{448, 580}, yMax: 565, split: true}}},
}

type pdfRow struct{ who, noPay, pay string }

func readTable(t *testing.T, l tableLayout) []pdfRow {
	t.Helper()
	words := pageWords(t, irsPDF(t, l.doc), l.page)
	var rows []pdfRow
	for _, part := range l.parts {
		pay := blocksIn(words, part.pay.x0, part.pay.x1, part.yMax, nil)
		var noPay []textBlock
		if part.noPay.x1 > 0 {
			noPay = blocksIn(words, part.noPay.x0, part.noPay.x1, part.yMax, nil)
		}
		var splits []float64
		if part.split {
			for _, b := range pay {
				splits = append(splits, b.y0)
			}
		}
		for _, w := range blocksIn(words, part.who.x0, part.who.x1, part.yMax, splits) {
			rows = append(rows, pdfRow{who: w.text(), pay: beside(w, pay), noPay: beside(w, noPay)})
		}
	}
	return rows
}

// cellIs reports whether a printed cell holds an address, given the lines
// the column heading prints once for every row.
func cellIs(cell string, addr Address, head []string) bool {
	if len(addr) <= len(head) || !slices.Equal([]string(addr[:len(head)]), head) {
		return false
	}
	return squash(cell) == squash(strings.Join(addr[len(head):], " "))
}

// namesIn finds the states and territories a table row names, longest names
// first so "West Virginia" isn't also read as "Virginia".
func namesIn(who string) map[string]bool {
	found := map[string]bool{}
	ps := Places()
	slices.SortStableFunc(ps, func(a, b Place) int { return cmp.Compare(len(b.Name), len(a.Name)) })
	letter := func(i int) bool { return i >= 0 && i < len(who) && unicode.IsLetter(rune(who[i])) }
	for _, p := range ps {
		if p.Kind != PlaceState && p.Kind != PlaceTerritory {
			continue
		}
		for start := 0; ; {
			i := strings.Index(who[start:], p.Name)
			if i < 0 {
				break
			}
			i += start
			end := i + len(p.Name)
			if !letter(i-1) && !letter(end) {
				found[p.Code] = true
				who = who[:i] + strings.Repeat("#", len(p.Name)) + who[end:]
			}
			start = end
		}
	}
	return found
}

// checkNames compares the places a printed row names with the places the
// facts put in that row.
func checkNames(t *testing.T, where, who string, places []string) {
	t.Helper()
	want := map[string]bool{}
	allTerritories := strings.Contains(who, "U.S. territory")
	for _, c := range places {
		switch p := placeIndex[c]; {
		case p.Kind == PlaceForeign:
			if !strings.Contains(who, "foreign country") {
				t.Errorf("%s: the row doesn't say \"foreign country\"", where)
			}
		case p.Kind == PlaceMilitary:
			if !strings.Contains(who, "APO or FPO") {
				t.Errorf("%s: the row doesn't name APO or FPO addresses", where)
			}
		case p.Kind == PlaceTerritory && allTerritories:
		default:
			want[c] = true
		}
	}
	if got := namesIn(who); !maps.Equal(got, want) {
		t.Errorf("%s: the IRS row names %v, mailing.json has %v", where, slices.Sorted(maps.Keys(got)), slices.Sorted(maps.Keys(want)))
	}
}

func mailTables(t *testing.T) []*mailTable {
	t.Helper()
	f, err := loadFacts()
	if err != nil {
		t.Fatal(err)
	}
	byID := map[string]*mailTable{}
	for _, uses := range f.mail {
		for _, u := range uses {
			byID[u.table.id] = u.table
		}
	}
	var out []*mailTable
	for _, id := range slices.Sorted(maps.Keys(byID)) {
		out = append(out, byID[id])
	}
	return out
}

// Every row of every mailing table the facts use, read from the IRS page: the
// row's words, its addresses with and without a payment, and the places it
// names. Every printed row that names a place must be in the facts.
func TestMailingTablesMatchIRS(t *testing.T) {
	checked := 0
	for _, mt := range mailTables(t) {
		l, ok := tableLayouts[mt.id]
		if !ok {
			t.Errorf("table %s: add its page layout to tableLayouts so it is checked", mt.id)
			continue
		}
		if l.doc != mt.doc.ID || l.page != mt.src.Page {
			t.Errorf("table %s: the layout is for %s p. %d, the facts cite %s p. %d", mt.id, l.doc, l.page, mt.doc.ID, mt.src.Page)
		}
		rows := readTable(t, l)
		text := squash(sourceText(t, mt.src))
		for _, h := range append(slices.Clone(l.payHead), l.noPayHead...) {
			if !strings.Contains(text, squash(h)) {
				t.Errorf("table %s: the column heading %q isn't on the page", mt.id, h)
			}
		}
		matched := make([]bool, len(rows))
		check := func(what string, places []string, who string, noPay, pay Address) {
			where := fmt.Sprintf("table %s, %s", mt.id, what)
			for i, r := range rows {
				if squash(r.who) != squash(who) {
					continue
				}
				matched[i] = true
				if !cellIs(r.pay, pay, l.payHead) {
					t.Errorf("%s: with a payment the IRS prints %q, mailing.json has %q", where, r.pay, pay.OneLine())
				}
				if hasNoPay := slices.ContainsFunc(l.parts, func(p tablePart) bool { return p.noPay.x1 > 0 }); hasNoPay && !cellIs(r.noPay, noPay, l.noPayHead) {
					t.Errorf("%s: without a payment the IRS prints %q, mailing.json has %q", where, r.noPay, noPay.OneLine())
				}
				checkNames(t, where, r.who, places)
				checked++
				return
			}
			t.Errorf("%s: no printed row reads %q", where, who)
		}
		for i, r := range mt.rows {
			if !r.borrowed {
				check(fmt.Sprintf("row %d", i+1), r.places, r.who, r.noPay, r.pay)
			}
		}
		for i, a := range mt.alts {
			if a.who != "" {
				check(fmt.Sprintf("alternative %d", i+1), a.places, a.who, nil, a.address)
			}
		}
		for i, r := range rows {
			if !matched[i] && (len(namesIn(r.who)) > 0 || strings.Contains(r.who, "foreign country")) {
				t.Errorf("table %s: the printed row %q isn't in mailing.json", mt.id, r.who)
			}
		}
	}
	if checked < 20 {
		t.Errorf("only %d rows checked", checked)
	}
	t.Logf("%d printed rows checked", checked)
}

// Rows and alternatives taken from another document than the table's
// (Publication 570 for the territories) must print the same addresses on the
// cited pages, and the pages that confirm a row must print its addresses.
func TestBorrowedAddressesMatchIRS(t *testing.T) {
	checked := 0
	expect := func(where string, src Source, addrs ...Address) {
		text := squash(sourceText(t, src))
		for _, a := range addrs {
			if len(a) > 0 && !strings.Contains(text, squash(strings.Join(a, " "))) {
				t.Errorf("%s: %q isn't on %s", where, a.OneLine(), src)
			}
			checked++
		}
	}
	for _, mt := range mailTables(t) {
		for i, r := range mt.rows {
			if r.borrowed {
				expect(fmt.Sprintf("table %s row %d", mt.id, i+1), r.src, r.noPay, r.pay)
			}
		}
		for i, a := range mt.alts {
			if a.src.Doc != mt.doc.ID {
				expect(fmt.Sprintf("table %s alternative %d", mt.id, i+1), a.src, a.address)
			}
		}
		for i, a := range mt.also {
			for _, code := range a.places {
				r := mt.byPlace[code]
				expect(fmt.Sprintf("table %s also %d (%s)", mt.id, i+1, code), a.src, r.noPay, r.pay)
			}
		}
	}
	t.Logf("%d addresses checked", checked)
}

// Every quote any answer carries is on its cited page.
func TestQuotesMatchIRS(t *testing.T) {
	seen := map[string]bool{}
	for _, s := range allSources(t) {
		if s.Quote == "" {
			continue
		}
		key := fmt.Sprintf("%s#%d-%d#%s", s.Doc, s.Page, s.ToPage, s.Quote)
		if seen[key] {
			continue
		}
		seen[key] = true
		if !strings.Contains(squash(sourceText(t, s)), squash(s.Quote)) {
			t.Errorf("%q isn't on %s", s.Quote, s)
		}
	}
	if len(seen) < 40 {
		t.Errorf("only %d quotes checked", len(seen))
	}
	t.Logf("%d quotes checked", len(seen))
}

var irsMonth = map[time.Month]string{time.January: "Jan.", time.February: "Feb.", time.August: "Aug.",
	time.September: "Sept.", time.October: "Oct.", time.November: "Nov.", time.December: "Dec."}

// Every due date printed in an IRS document is on the cited page: written out
// ("April 15, 2026"), shortened the IRS way ("Sept. 15, 2025"), or, in the
// Publication 509 calendar, as the day's heading ("June 16").
func TestDatesMatchIRS(t *testing.T) {
	checked := 0
	for _, year := range Years() {
		y, err := Dates(year)
		if err != nil {
			t.Fatal(err)
		}
		for _, d := range y.All() {
			for _, s := range append([]Source{d.Source}, d.Also...) {
				if s.Page == 0 {
					continue // the law, for a date the IRS hasn't printed yet
				}
				text := sourceText(t, s)
				forms := []string{d.Date.Format("January 2, 2006")}
				if m, ok := irsMonth[d.Date.Month()]; ok {
					forms = append(forms, fmt.Sprintf("%s %d, %d", m, d.Date.Day(), d.Date.Year()))
				}
				found := slices.ContainsFunc(forms, func(f string) bool { return strings.Contains(squash(text), squash(f)) })
				if !found && strings.HasPrefix(s.Doc, "p509-") {
					heading := d.Date.Format("January 2")
					found = slices.ContainsFunc(strings.Split(text, "\n"), func(l string) bool { return strings.TrimSpace(l) == heading })
				}
				if !found {
					t.Errorf("%d %s: %s isn't printed on %s", year, d.Kind, d.Date, s)
				}
				checked++
			}
		}
	}
	t.Logf("%d printed dates checked", checked)
}

// The legal holidays Publication 509 lists for 2025, 2026 and 2027 are the
// ones Holidays works out.
func TestHolidaysMatchPublication509(t *testing.T) {
	lists := []struct {
		year int
		doc  string
		page int
	}{{2025, "p509-2025", 3}, {2026, "p509-2026", 3}, {2027, "p509-2027d", 4}}
	item := regexp.MustCompile(`•\s*(January|February|March|April|May|June|July|August|September|October|November|December)\s+(\d{1,2})\s*—([^•]*)`)
	for _, l := range lists {
		text := pageText(t, irsPDF(t, l.doc), l.page, l.page)
		start := strings.Index(text, "Legal holidays. Legal holidays occurring")
		end := strings.Index(text, "Statewide legal holidays")
		if start < 0 || end < start {
			t.Fatalf("%d: no list of legal holidays on %s page %d", l.year, l.doc, l.page)
		}
		var got []string
		printed := map[string]string{}
		for _, m := range item.FindAllStringSubmatch(text[start:end], -1) {
			month, _ := time.Parse("January", m[1])
			day, _ := strconv.Atoi(m[2])
			date := dateOf(l.year, month.Month(), day).Format(time.DateOnly)
			got = append(got, date)
			printed[date] = strings.Join(strings.Fields(m[3]), " ")
		}
		var want []string
		for _, h := range Holidays(l.year) {
			want = append(want, h.Date.String())
		}
		if !slices.Equal(got, want) {
			t.Errorf("%d: Publication 509 lists %v\nHolidays gives %v", l.year, got, want)
		}
		if e := printed[fmt.Sprintf("%d-04-16", l.year)]; !strings.Contains(e, "Emancipa") {
			t.Errorf("%d: April 16 reads %q", l.year, e)
		}
	}
}

// The also-source of 2026 and 2027: every state's address for a return mailed
// with a payment is the one Form 1040-V prints (2025 form for 2025, 2026
// draft for 2026 and 2027).
func TestPaymentVoucherAgrees(t *testing.T) {
	vouchers := []struct {
		doc   string
		page  int
		years []int
	}{{"f1040v-2025", 2, []int{2025}}, {"f1040v-2026d", 3, []int{2026, 2027}}}
	for _, v := range vouchers {
		rows := readTable(t, tableLayout{doc: v.doc, page: v.page, parts: []tablePart{{who: column{30, 330}, pay: column{340, 580}}}})
		covered := map[string]bool{}
		for _, r := range rows {
			codes := namesIn(r.who)
			if strings.Contains(r.who, "foreign country") {
				codes[Foreign] = true
			}
			if strings.Contains(r.who, "APO or FPO") {
				codes["AA"], codes["AE"], codes["AP"] = true, true, true
			}
			for code := range codes {
				covered[code] = true
				for _, year := range v.years {
					m, err := MailingAddress(year, code, true)
					if err != nil {
						t.Fatal(err)
					}
					if squash(strings.Join(m.Address, " ")) != squash(r.pay) {
						t.Errorf("%s, %d %s: the voucher prints %q, the return address is %q", v.doc, year, code, r.pay, m.Address.OneLine())
					}
				}
			}
		}
		for _, p := range Places() {
			if p.Kind == PlaceState && !covered[p.Code] {
				t.Errorf("%s: %s isn't in the voucher's table", v.doc, p.Name)
			}
		}
	}
}

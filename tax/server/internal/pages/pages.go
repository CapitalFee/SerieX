// Package pages lays out SerieX Tax's own PDF pages: the "Read me first" page, supporting
// statements, stand-in pages for forms the IRS hasn't posted, the summary of every amount with its
// sources, corrected figures and the planning report. The forms package merges them with the filled
// IRS forms.
//
// A Document is a list of blocks (headings, paragraphs, lists, check lists, key-value blocks, tiles,
// tables, bar charts) that Render places on US Letter pages, with a header and a footer ("Page n of
// m") on every page and, when asked, a stamp across every page and a note in the bottom margin. Text
// is set in the standard Helvetica and Helvetica-Bold fonts with WinAnsi encoding and measured with
// Adobe's font metrics; characters outside WinAnsi are replaced with the closest printable ones and
// listed in the result.
package pages

import (
	"errors"
	"fmt"
	"math"
	"time"
)

// Page size: US Letter, in points (1/72 inch).
const (
	PageWidth  = 612.0
	PageHeight = 792.0
)

// Margins are the blank edges of a page, in points. The header and footer sit inside them; only the
// margin note is printed below the bottom margin.
type Margins struct{ Top, Right, Bottom, Left float64 }

// DefaultMargins leave 3/4 inch at the sides and a little over 1/2 inch above the header and below
// the footer.
var DefaultMargins = Margins{Top: 40, Right: 54, Bottom: 34, Left: 54}

// Options describe the whole document: its information and the marks on every page.
type Options struct {
	// Document information shown by PDF viewers. Author is "SerieX Tax" when empty; Created is the
	// time of Render when zero.
	Title    string
	Subject  string
	Author   string
	Keywords string
	Created  time.Time

	Margins Margins // DefaultMargins when zero

	HeaderLeft    string // small bold text at the top left of every page, e.g. "Ferrante household · 2026"
	HeaderRight   string // small text at the top right, e.g. "Planning report · Max savings"
	FooterNote    string // small text at the bottom of every page, e.g. the not-tax-advice notice
	NoPageNumbers bool   // leaves out "Page n of m"
	// FirstPage and TotalPages number the pages as part of a bigger file, such as "Your copy" where the
	// forms come between these pages: FirstPage is the number of this document's first page (1 when
	// zero) and TotalPages the file's page count (this document's when zero).
	FirstPage  int
	TotalPages int

	Stamp      string // large diagonal text across every page, e.g. "PLAN · NOT FOR FILING · Max savings"
	StampColor Color  // DraftRed when zero
	MarginNote string // one line of small text in the bottom margin, e.g. "Your copy · don't mail"
}

// Span is a piece of text in one weight.
type Span struct {
	Text string
	Bold bool
}

// T is plain text.
func T(text string) Span { return Span{Text: text} }

// B is bold text.
func B(text string) Span { return Span{Text: text, Bold: true} }

// Item is one item of a bullet or numbered list.
type Item []Span

// Items makes plain list items.
func Items(texts ...string) []Item {
	items := make([]Item, len(texts))
	for i, t := range texts {
		items[i] = Item{T(t)}
	}
	return items
}

// CheckItem is one step of a check list: a box to tick, an optional bold lead such as a date, and the
// text.
type CheckItem struct {
	Lead string // e.g. "Before Nov 6:"
	Text string
	Done bool // draws a check mark in the box
}

// KeyValue is one row of a key-value block.
type KeyValue struct {
	Key   string
	Value string
	Note  string // optional explanation in a third column, in small print
	Bold  bool   // a total: key and value in bold
	Line  bool   // a thin line above the row, before a total
}

// KeyValues is a block of labels and values, such as the plain summary of a return.
type KeyValues struct {
	Rows       []KeyValue
	ValueAlign Align   // Left, or Right for amounts
	KeyWidth   float64 // 0 = the widest key, up to 45% of the width
	ValueWidth float64 // 0 = the widest value, up to 30% of the width (left-aligned values without notes take the rest of the line)
	Leaders    bool    // a dotted line from each key to its value
}

// Tile is one "at a glance" box: a label, a big value and a detail line.
type Tile struct {
	Label  string // e.g. "Total tax"
	Value  string // e.g. "$24,919"
	Detail string // e.g. "$6,013 less than your return"
	Tone   Tone
}

// Result is a finished PDF.
type Result struct {
	PDF          []byte
	Pages        int
	Replacements []Replacement // characters the fonts can't print, and what was printed instead
	Warnings     []string      // layout problems, such as a table row taller than a page
}

// Document is a PDF made of SerieX's own pages. Add blocks in reading order, then call Render (more
// than once if needed). A document belongs to one goroutine; separate documents render in parallel.
type Document struct {
	opt    Options
	enc    encoder
	blocks []block
	err    error
}

// New starts a document.
func New(opt Options) *Document {
	return &Document{opt: opt}
}

func (d *Document) add(b block) { d.blocks = append(d.blocks, b) }

func (d *Document) fail(format string, a ...any) {
	if d.err == nil {
		d.err = fmt.Errorf(format, a...)
	}
}

// Heading adds a title (level 1), a section heading (2) or a sub-heading (3). A heading always stays
// on the same page as the start of what follows it.
func (d *Document) Heading(level int, text string) {
	if level < 1 || level > 3 {
		d.fail("heading level %d: use 1, 2 or 3", level)
		return
	}
	d.add(&heading{level: level, runs: spansToRuns(&d.enc, []Span{B(text)})})
}

// Paragraph adds wrapped text.
func (d *Document) Paragraph(spans ...Span) {
	d.add(&paragraph{runs: spansToRuns(&d.enc, spans), size: bodySize, lh: bodyLH, color: ink, after: 7})
}

// Small adds small gray print, for sources, assumptions and notices.
func (d *Document) Small(spans ...Span) {
	d.add(&paragraph{runs: spansToRuns(&d.enc, spans), size: smallSize, lh: smallLH, color: muted, after: 6})
}

// Callout adds text in a shaded box, such as "This page is not an IRS form: don't mail it." A box that
// doesn't fit on one page, or can't share one with the heading above it, breaks between lines of its
// text, with a box of its own on each page.
func (d *Document) Callout(tone Tone, title string, spans ...Span) {
	d.add(&callout{tone: tone, title: spansToRuns(&d.enc, []Span{B(title)}), runs: spansToRuns(&d.enc, spans)})
}

// Bullets adds a bullet list.
func (d *Document) Bullets(items ...Item) { d.list(items, false) }

// Numbered adds a numbered list.
func (d *Document) Numbered(items ...Item) { d.list(items, true) }

func (d *Document) list(items []Item, numbered bool) {
	ls := &list{numbered: numbered}
	for _, it := range items {
		ls.items = append(ls.items, spansToRuns(&d.enc, it))
	}
	d.add(ls)
}

// Checklist adds steps with drawn boxes to tick.
func (d *Document) Checklist(items ...CheckItem) {
	c := &checklist{items: items}
	for _, it := range items {
		var spans []Span
		if it.Lead != "" {
			spans = append(spans, B(it.Lead+" "))
		}
		spans = append(spans, T(it.Text))
		c.runs = append(c.runs, spansToRuns(&d.enc, spans))
	}
	d.add(c)
}

// KeyValues adds a block of labels and values. Rows never break across pages.
func (d *Document) KeyValues(kv KeyValues) {
	for _, w := range []float64{kv.KeyWidth, kv.ValueWidth} {
		if math.IsNaN(w) || math.IsInf(w, 0) {
			d.fail("key-value block: the key and value widths must be numbers")
			return
		}
	}
	k := &keyValues{kv: kv}
	for _, row := range kv.Rows {
		k.keys = append(k.keys, spansToRuns(&d.enc, []Span{{Text: row.Key, Bold: row.Bold}}))
		k.vals = append(k.vals, spansToRuns(&d.enc, []Span{{Text: row.Value, Bold: row.Bold}}))
		k.notes = append(k.notes, spansToRuns(&d.enc, []Span{T(row.Note)}))
	}
	d.add(k)
}

// Tiles adds a row of "at a glance" boxes, up to four across (more go on further rows). A value too
// long for its box is set smaller, down to 9 points, and wraps if it still doesn't fit.
func (d *Document) Tiles(ts ...Tile) {
	if len(ts) == 0 {
		d.fail("tiles: none given")
		return
	}
	t := &tiles{tiles: ts}
	for _, tl := range ts {
		t.labels = append(t.labels, spansToRuns(&d.enc, []Span{T(tl.Label)}))
		t.values = append(t.values, oneLine(d.enc.encode(tl.Value)))
		t.notes = append(t.notes, spansToRuns(&d.enc, []Span{T(tl.Detail)}))
	}
	d.add(t)
}

// Table adds a table. Every row needs one cell per column.
func (d *Document) Table(t Table) {
	if len(t.Columns) == 0 {
		d.fail("table %q: no columns", t.Caption)
		return
	}
	n := len(t.Columns)
	cells := func(row []string, bold bool) [][]run {
		out := make([][]run, n)
		for i, c := range row {
			out[i] = spansToRuns(&d.enc, []Span{{Text: c, Bold: bold}})
		}
		return out
	}
	tb := &table{t: t}
	if t.Caption != "" {
		tb.caption = spansToRuns(&d.enc, []Span{B(t.Caption)})
		tb.cont = append(append([]run(nil), tb.caption...), run{[]byte(" (continued)"), regular})
	}
	header := make([]string, n)
	for i, c := range t.Columns {
		if bad(c.Width) || bad(c.Flex) {
			d.fail("table %q: column %d has a negative or missing width", t.Caption, i+1)
			return
		}
		header[i] = c.Header
	}
	tb.header = cells(header, true)
	for i, r := range t.Rows {
		if len(r.Cells) != n {
			d.fail("table %q: row %d has %d cells for %d columns", t.Caption, i+1, len(r.Cells), n)
			return
		}
		tb.rows = append(tb.rows, cells(r.Cells, r.Bold))
	}
	if t.Total != nil {
		if len(t.Total) != n {
			d.fail("table %q: the totals row has %d cells for %d columns", t.Caption, len(t.Total), n)
			return
		}
		tb.total = cells(t.Total, true)
	}
	d.add(tb)
}

// BarChart adds a horizontal bar chart. Values must be zero or more.
func (d *Document) BarChart(c BarChart) {
	if len(c.Bars) == 0 {
		d.fail("bar chart %q: no bars", c.Title)
		return
	}
	if bad(c.Max) {
		d.fail("bar chart %q: Max must be zero or more", c.Title)
		return
	}
	ch := &chart{c: c}
	if c.Title != "" {
		ch.title = spansToRuns(&d.enc, []Span{B(c.Title)})
		ch.cont = append(append([]run(nil), ch.title...), run{[]byte(" (continued)"), regular})
	}
	for i, b := range c.Bars {
		if bad(b.Start) || bad(b.Value) || bad(b.Track) {
			d.fail("bar chart %q: bar %d has a negative or missing value", c.Title, i+1)
			return
		}
		ch.labels = append(ch.labels, spansToRuns(&d.enc, []Span{T(b.Label)}))
		ch.texts = append(ch.texts, spansToRuns(&d.enc, []Span{T(b.Text)}))
	}
	for i, m := range c.Markers {
		if bad(m.Value) {
			d.fail("bar chart %q: marker %d has a negative or missing value", c.Title, i+1)
			return
		}
		ch.marks = append(ch.marks, oneLine(d.enc.encode(m.Label)))
	}
	for i, t := range c.Ticks {
		if bad(t.Value) {
			d.fail("bar chart %q: tick %d has a negative or missing value", c.Title, i+1)
			return
		}
		ch.ticks = append(ch.ticks, oneLine(d.enc.encode(t.Label)))
	}
	ch.note = spansToRuns(&d.enc, []Span{T(c.Note)})
	d.add(ch)
}

// Space adds blank vertical space (dropped at the top of a page).
func (d *Document) Space(points float64) {
	if math.IsNaN(points) || math.IsInf(points, 0) {
		d.fail("space of %v points: use a number", points)
		return
	}
	if points > 0 {
		d.add(&space{h: points})
	}
}

// bad reports a size or value that is negative or not a number.
func bad(v float64) bool { return v < 0 || math.IsNaN(v) || math.IsInf(v, 0) }

// PageBreak starts a new page, unless the current page is still empty.
func (d *Document) PageBreak() { d.add(pageBreak{}) }

// oneLine turns line feeds into spaces, for text that must stay on one line.
func oneLine(b []byte) []byte {
	for i, c := range b {
		if c == '\n' {
			b[i] = ' '
		}
	}
	return b
}

// Footer and header text.
const (
	headSize = 8.0
	footSize = 7.5
	footLH   = 9.5
	noteSize = 6.5
)

// Render lays out the document and returns the PDF.
func (d *Document) Render() (*Result, error) {
	if d.err != nil {
		return nil, d.err
	}
	o := d.opt
	m := o.Margins
	if m == (Margins{}) {
		m = DefaultMargins
	}
	if bad(m.Top) || bad(m.Right) || bad(m.Bottom) || bad(m.Left) {
		return nil, errors.New("margins must be numbers, zero or more")
	}
	if o.FirstPage < 0 || o.TotalPages < 0 {
		return nil, errors.New("page numbers can't be negative")
	}
	// The header and footer texts are encoded here, once, so their replacements are counted once.
	enc := d.enc
	enc.index = make(map[rune]int, len(d.enc.index))
	for r, i := range d.enc.index {
		enc.index[r] = i
	}
	enc.reps = append([]Replacement(nil), d.enc.reps...)
	headL := oneLine(enc.encode(o.HeaderLeft))
	headR := oneLine(enc.encode(o.HeaderRight))
	foot := spansToRuns(&enc, []Span{T(o.FooterNote)})
	stamp := oneLine(enc.encode(o.Stamp))
	note := oneLine(enc.encode(o.MarginNote))

	l := &layouter{left: m.Left, right: PageWidth - m.Right, top: PageHeight - m.Top, bottom: m.Bottom}
	headBase := 0.0
	if len(headL)+len(headR) > 0 {
		headBase = l.top - headSize*capHeight/1000
		l.top = headBase - 5 - 14
	}
	numW := regular.width([]byte("Page 999 of 999"), footSize)
	footLines := wrap(foot, footSize, l.width()-numW-14)
	nFoot := len(footLines)
	if nFoot == 0 && !o.NoPageNumbers {
		nFoot = 1
	}
	footRule := 0.0
	if nFoot > 0 {
		footRule = l.bottom + float64(nFoot)*footLH + 2
		l.bottom = footRule + 12
	}
	if l.width() < 144 || l.top-l.bottom < 144 {
		return nil, errors.New("the margins, header and footer leave less than 2 inches for the page body")
	}

	l.addPage()
	glue(d.blocks, l)
	for _, b := range d.blocks {
		b.place(l)
	}
	if len(l.pages) > 1 && l.fresh {
		l.pages = l.pages[:len(l.pages)-1] // a page break at the very end
	}

	first, total := max(o.FirstPage, 1), o.TotalPages
	if total == 0 {
		total = first + len(l.pages) - 1
	}
	if total < first+len(l.pages)-1 {
		return nil, fmt.Errorf("the document has %d pages from page %d, more than the %d pages in total", len(l.pages),
			first, total)
	}
	for i, body := range l.pages {
		// the header goes before the body and the rest after it, so text is read in page order
		p := &pageOut{}
		if headBase > 0 {
			right := fitText(headR, regular, headSize, 0.6*l.width())
			rw := regular.width(right, headSize)
			left := fitText(headL, bold, headSize, l.width()-rw-16)
			p.text(left, bold, l.left, headBase, headSize, inkSoft)
			p.text(right, regular, l.right-rw, headBase, headSize, faint)
			p.hline(l.left, l.right, headBase-5, 0.5, rule)
		}
		p.ops.Write(body.ops.Bytes())
		if footRule > 0 {
			p.hline(l.left, l.right, footRule, 0.5, rule)
			ft := textBlock{lines: footLines, size: footSize, lh: footLH, color: faint, width: l.width()}
			ft.draw(p, l.left, footRule-2, 0, len(footLines))
			if !o.NoPageNumbers {
				pn := []byte(fmt.Sprintf("Page %d of %d", first+i, total))
				p.text(pn, regular, l.right-regular.width(pn, footSize), footRule-2-baseline(footSize, footLH), footSize, faint)
			}
		}
		if len(note) > 0 {
			drawMarginNote(p, note, m.Bottom)
		}
		if len(stamp) > 0 {
			c := o.StampColor
			if c == (Color{}) {
				c = DraftRed
			}
			drawStamp(p, stamp, c)
		}
		l.pages[i] = p
	}

	in := info{title: o.Title, subject: o.Subject, author: o.Author, keywords: o.Keywords, created: o.Created}
	if in.author == "" {
		in.author = "SerieX Tax"
	}
	if in.created.IsZero() {
		in.created = time.Now()
	}
	pdf, err := writePDF(in, l.pages)
	if err != nil {
		return nil, err
	}
	res := &Result{PDF: pdf, Pages: len(l.pages), Replacements: enc.reps, Warnings: l.warnings}
	if res.Replacements == nil {
		res.Replacements = []Replacement{}
	}
	if res.Warnings == nil {
		res.Warnings = []string{}
	}
	return res, nil
}

// fitText shortens text with an ellipsis to fit width points.
func fitText(b []byte, f *face, size, width float64) []byte {
	if f.width(b, size) <= width {
		return b
	}
	ell := []byte{0x85}
	for n := len(b) - 1; n > 0; n-- {
		if f.width(b[:n], size)+f.width(ell, size) <= width {
			return append(append([]byte(nil), b[:n]...), ell...)
		}
	}
	return nil
}

// drawMarginNote prints one line of small gray text, centered below the footer: 20 points above the
// bottom edge, which home printers still print.
func drawMarginNote(p *pageOut, b []byte, bottomMargin float64) {
	size := noteSize
	if w, avail := regular.width(b, size), PageWidth-72; w > avail {
		size *= avail / w
	}
	y := math.Max(6, math.Min(20, bottomMargin-12))
	x := (PageWidth - regular.width(b, size)) / 2
	p.text(b, regular, x, y, size, Color{0x4d, 0x4d, 0x4d})
}

// drawStamp prints large translucent text from the lower left to the upper right corner, centered on
// the page, like the DRAFT stamp the forms package puts on the IRS forms.
func drawStamp(p *pageOut, b []byte, c Color) {
	unit := bold.width(b, 1)
	if unit == 0 {
		return
	}
	angle := math.Atan2(PageHeight, PageWidth)
	size := math.Min(0.5*math.Hypot(PageWidth, PageHeight)/unit, 200)
	tw := unit * size
	capH := capHeight * size / 1000
	cos, sin := math.Cos(angle), math.Sin(angle)
	// the start point that puts the middle of the text on the middle of the page
	x := PageWidth/2 - (tw/2)*cos + (capH/2)*sin
	y := PageHeight/2 - (tw/2)*sin - (capH/2)*cos
	r4 := func(v float64) string { return fmt.Sprintf("%.4f", v) }
	// The empty replacement text keeps the stamp out of the page's text in poppler, which would otherwise
	// read the diagonal letters into the lines they cross. PDFium still lists it after the page's text.
	p.printf("/Span <</ActualText ()>> BDC q /GS1 gs %s %s 1.5 w BT 2 Tr /%s %s Tf %s %s %s %s %s %s Tm %s Tj ET Q EMC\n",
		c.fill(), c.stroke(), bold.res, num(size), r4(cos), r4(sin), r4(-sin), r4(cos), num(x), num(y), pdfString(b))
}

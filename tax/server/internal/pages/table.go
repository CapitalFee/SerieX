package pages

import "math"

// Table is a table whose header row repeats on every page it spans. Rows never break across pages,
// and the totals row stays with the last row.
type Table struct {
	Caption   string // bold line above the table, repeated with "(continued)" on later pages
	Columns   []Column
	Rows      []Row
	Total     []string // optional totals row, in bold below a line
	NoShading bool     // turns off the shading of every other row
}

// Column is one column of a table.
type Column struct {
	Header string
	Width  float64 // fixed width in points; 0 shares out the width left over, by Flex
	Flex   float64 // share of the left-over width (1 when 0)
	Align  Align   // Right for amounts
}

// Row is one row of a table.
type Row struct {
	Cells []string
	Bold  bool
}

// R makes a table row.
func R(cells ...string) Row { return Row{Cells: cells} }

const (
	tableSize  = 9.0
	tableLH    = 12.0
	cellPadX   = 5.0
	cellPadY   = 3.5
	captionLH  = 15.0
	captionGap = 2.0
	minColumn  = 24.0 // narrowest column a fixed width may squeeze a flexible one to
	// A table up to this share of a page body is kept on one page; a longer one breaks between rows,
	// with at least tableOrphans rows before the first break and two rows after the last.
	tableWhole   = 0.45
	tableOrphans = 3
)

type table struct {
	keepable
	t       Table
	caption []run
	cont    []run // caption on later pages
	header  [][]run
	rows    [][][]run
	total   [][]run
}

type rowSet struct {
	cells [][]line
	lines int // lines in the tallest cell
}

func (r rowSet) height() float64 { return float64(max(r.lines, 1))*tableLH + 2*cellPadY }

type tableSet struct {
	xs, ws  []float64
	width   float64
	caption []line
	cont    []line
	header  rowSet
	rows    []rowSet
	total   *rowSet
}

func (s *tableSet) captionHeight(cont bool) float64 {
	c := s.caption
	if cont {
		c = s.cont
	}
	if len(c) == 0 {
		return 0
	}
	return float64(len(c))*captionLH + captionGap
}

func (t *table) set(l *layouter) *tableSet {
	s := &tableSet{}
	w := l.width()
	fixed, flex, nflex := 0.0, 0.0, 0
	for _, c := range t.t.Columns {
		if c.Width > 0 {
			fixed += c.Width
		} else {
			flex += flexOf(c)
			nflex++
		}
	}
	scale := 1.0
	if limit := w - minColumn*float64(nflex); fixed > limit {
		scale = limit / fixed
		l.warn("The columns of table %q were wider than the page and were narrowed.", t.t.Caption)
	}
	free := math.Max(0, w-fixed*scale)
	x := l.left
	for _, c := range t.t.Columns {
		cw := c.Width * scale
		if c.Width <= 0 {
			cw = free * flexOf(c) / flex
		}
		s.xs = append(s.xs, x)
		s.ws = append(s.ws, cw)
		x += cw
	}
	s.width = x - l.left
	s.caption = wrap(t.caption, bodySize, s.width)
	s.cont = wrap(t.cont, bodySize, s.width)
	setRow := func(cells [][]run) rowSet {
		var r rowSet
		for i, c := range cells {
			lines := wrap(c, tableSize, math.Max(1, s.ws[i]-2*cellPadX))
			r.cells = append(r.cells, lines)
			r.lines = max(r.lines, len(lines))
		}
		return r
	}
	s.header = setRow(t.header)
	for _, cells := range t.rows {
		s.rows = append(s.rows, setRow(cells))
	}
	if t.total != nil {
		r := setRow(t.total)
		s.total = &r
	}
	return s
}

func flexOf(c Column) float64 {
	if c.Flex > 0 {
		return c.Flex
	}
	return 1
}

func (t *table) before() float64 { return 4 }

// rowRoom is the height a continuation page has for rows, below the caption and the header.
func (s *tableSet) rowRoom(l *layouter) float64 {
	return l.full() - s.captionHeight(true) - s.header.height()
}

// splitRow is the start a row taller than a page needs: it is split anyway, so a few lines will do.
const splitRow = 2*cellPadY + 3*tableLH

// lead is the whole table when it is short, else its caption, header and first rows.
func (t *table) lead(l *layouter) float64 {
	s := t.set(l)
	h := s.captionHeight(false) + s.header.height()
	whole := h
	for i, r := range s.rows {
		whole += r.height()
		if i < tableOrphans {
			if r.height() > s.rowRoom(l) {
				h += splitRow
				break
			}
			h += r.height()
		}
	}
	if s.total != nil {
		whole += s.total.height()
		if len(s.rows) <= tableOrphans {
			h += s.total.height()
		}
	}
	if !t.split && whole <= tableWhole*l.full() {
		return whole
	}
	return math.Min(h, l.full())
}

func (t *table) place(l *layouter) {
	s := t.set(l)
	l.start(t.before(), t.lead(l))
	drawn := 0 // data rows (or parts of rows) on this page
	top := func(cont bool) {
		c := s.caption
		if cont {
			c = s.cont
		}
		if len(c) > 0 {
			tb := textBlock{lines: c, size: bodySize, lh: captionLH, color: ink, width: s.width}
			tb.draw(l.page, l.left, l.y, 0, len(c))
			l.take(tb.height() + captionGap)
		}
		t.drawRow(l, s, s.header, 0, s.header.lines, headBg)
		l.page.hline(l.left, l.left+s.width, l.y, 0.6, ruleDark)
		drawn = 0
	}
	newPage := func() {
		l.page.hline(l.left, l.left+s.width, l.y, 0.6, rule)
		l.addPage()
		top(true)
	}
	top(false)
	warned := false
	last := len(s.rows) - 1
	for i, r := range s.rows {
		need := r.height()
		if i == last && s.total != nil {
			need += s.total.height()
		}
		if i == last-1 && drawn >= tableOrphans {
			// the last two rows (and the totals) go together
			need += s.rows[last].height()
			if s.total != nil {
				need += s.total.height()
			}
		}
		// a row taller than a whole page is split anyway: it starts here when a few lines fit
		if !l.fits(need) && drawn > 0 && !(r.height() > s.rowRoom(l) && l.fits(splitRow)) {
			newPage()
		}
		shade := Color{}
		if i%2 == 1 && !t.t.NoShading {
			shade = stripe
		}
		n := max(r.lines, 1)
		for from := 0; from < n; {
			to := n
			if fit := int((l.room() - 2*cellPadY + eps) / tableLH); from+fit < n {
				// a row taller than a page: split it between lines
				if fit < 1 && drawn > 0 {
					newPage()
					continue
				}
				to = from + max(fit, 1)
				if !warned {
					l.warn("A row of table %q is taller than a page and was split.", t.t.Caption)
					warned = true
				}
			}
			t.drawRow(l, s, r, from, to, shade)
			drawn++
			from = to
			if from < n {
				newPage()
			}
		}
	}
	if s.total != nil {
		if !l.fits(s.total.height()) {
			newPage()
		}
		l.page.hline(l.left, l.left+s.width, l.y, 0.9, ink)
		t.drawRow(l, s, *s.total, 0, s.total.lines, Color{})
	} else {
		l.page.hline(l.left, l.left+s.width, l.y, 0.6, rule)
	}
	l.end(10)
}

// drawRow draws lines from to to of each cell of a row at the cursor, on a background when bg is set.
func (t *table) drawRow(l *layouter, s *tableSet, r rowSet, from, to int, bg Color) {
	h := float64(max(to-from, 1))*tableLH + 2*cellPadY
	if bg != (Color{}) {
		l.page.fillRect(l.left, l.y-h, s.width, h, bg)
	}
	for i, lines := range r.cells {
		tb := textBlock{lines: lines, size: tableSize, lh: tableLH, color: ink, align: t.t.Columns[i].Align,
			width: s.ws[i] - 2*cellPadX}
		if end := min(to, len(lines)); from < end {
			tb.draw(l.page, s.xs[i]+cellPadX, l.y-cellPadY, from, end)
		}
	}
	l.take(h)
}

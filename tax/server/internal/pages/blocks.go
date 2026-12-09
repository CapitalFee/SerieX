package pages

import (
	"math"
	"strconv"
)

// block is one element of a document.
type block interface {
	// place draws the block from the cursor down, adding pages as needed.
	place(l *layouter)
	// before is the space the block wants above it.
	before() float64
	// lead is the height of the block's first part that can't break across pages.
	lead(l *layouter) float64
}

// keepWhole is the share of a page body below which a list, check list, key-value block or table
// is kept on one page instead of breaking between its items or rows.
const keepWhole = 0.3

// keeper is a block that stays whole on one page when it can: a short table, list, check list or
// key-value block, a chart or a callout.
type keeper interface {
	block
	setSplit(on bool)
}

// keepable is embedded in the blocks that stay whole on one page when they can.
type keepable struct {
	// split makes the block break across pages like a long one. glue sets it when the headings above
	// the block and the whole block don't fit on one page, so that the headings go with its first part.
	split bool
}

func (k *keepable) setSplit(on bool) { k.split = on }

// glue works out, before the blocks are placed, the room each heading keeps below it on its page: the
// first part of what follows it, with the space between them, blank space included. A block that
// would stay whole on one page breaks like a long block instead when it can't share a page with the
// headings above it, so that the headings stay with its first part.
func glue(blocks []block, l *layouter) {
	for _, b := range blocks {
		if k, ok := b.(keeper); ok {
			k.setSplit(false)
		}
	}
	keeps := func(from, to int) { // the headings in blocks[from:to], from the bottom up
		for i := to - 1; i >= from; i-- {
			if h, ok := blocks[i].(*heading); ok {
				h.keep = 0
				if next, gap := following(blocks, i); next != nil {
					h.keep = gap + next.lead(l)
				}
			}
		}
	}
	keeps(0, len(blocks))
	for i, b := range blocks {
		if h, ok := b.(*heading); !ok || h.lead(l) <= l.full()+eps {
			continue
		}
		j := i + 1 // the block this run of headings leads to
		for j < len(blocks) && leadsOn(blocks[j]) {
			j++
		}
		if j < len(blocks) {
			if k, ok := blocks[j].(keeper); ok {
				k.setSplit(true)
				keeps(i, j)
			}
		}
	}
}

// following returns the first block after heading i that isn't blank space, and the space between the
// heading's last line and that block's top. It returns nil when a page break or the end comes first.
func following(blocks []block, i int) (block, float64) {
	after := headingStyles[blocks[i].(*heading).level].after
	gap, blank := after, false
	for _, b := range blocks[i+1:] {
		switch b := b.(type) {
		case *space:
			gap += b.h // blank space adds to the heading's own space below it
			blank = true
		case pageBreak:
			return nil, 0
		default:
			if blank {
				return b, gap + b.before()
			}
			return b, math.Max(after, b.before())
		}
	}
	return nil, 0
}

// leadsOn reports the blocks that go with the block after them: headings and blank space.
func leadsOn(b block) bool {
	switch b.(type) {
	case *heading, *space:
		return true
	}
	return false
}

// Text sizes and line heights, in points.
const (
	bodySize  = 10.0
	bodyLH    = 14.0
	smallSize = 8.5
	smallLH   = 11.5
)

func spansToRuns(e *encoder, spans []Span) []run {
	rs := make([]run, 0, len(spans))
	for _, s := range spans {
		f := regular
		if s.Bold {
			f = bold
		}
		if b := e.encode(s.Text); len(b) > 0 {
			rs = append(rs, run{b, f})
		}
	}
	return rs
}

// heading is a title (level 1), section heading (2) or sub-heading (3).
type heading struct {
	level int
	runs  []run
	keep  float64 // room the start of what follows needs on the same page; set by glue
}

var headingStyles = [4]struct{ size, lh, before, after float64 }{
	1: {17, 21.5, 20, 8},
	2: {12.5, 16.5, 18, 6},
	3: {10, 14, 12, 3},
}

func (h *heading) text(l *layouter) textBlock {
	st := headingStyles[h.level]
	c := ink
	if h.level == 3 {
		c = inkSoft
	}
	return textBlock{lines: wrap(h.runs, st.size, l.width()), size: st.size, lh: st.lh, color: c, width: l.width()}
}

func (h *heading) before() float64 { return headingStyles[h.level].before }

// lead is the heading and the room it keeps below it.
func (h *heading) lead(l *layouter) float64 { return h.text(l).height() + h.keep }

func (h *heading) place(l *layouter) {
	t := h.text(l)
	l.start(h.before(), t.height()+h.keep)
	l.flow(t, nil)
	l.end(headingStyles[h.level].after)
}

// paragraph is wrapped text that may break across pages between lines.
type paragraph struct {
	runs         []run
	size, lh     float64
	color        Color
	align        Align
	space, after float64
}

func (p *paragraph) text(l *layouter) textBlock {
	return textBlock{lines: wrap(p.runs, p.size, l.width()), size: p.size, lh: p.lh, color: p.color, align: p.align,
		width: l.width()}
}

func (p *paragraph) before() float64          { return p.space }
func (p *paragraph) lead(l *layouter) float64 { return p.text(l).lead() }

func (p *paragraph) place(l *layouter) {
	t := p.text(l)
	l.start(p.space, t.lead())
	l.flow(t, nil)
	l.end(p.after)
}

// list is a bullet list or a numbered list. Each item wraps with a hanging indent.
type list struct {
	keepable
	items    [][]run
	numbered bool
}

const itemGap = 3.0

func (ls *list) markers() ([][]byte, float64) {
	var ms [][]byte
	w := 0.0
	for i := range ls.items {
		m := []byte{0x95} // bullet
		if ls.numbered {
			m = []byte(strconv.Itoa(i+1) + ".")
		}
		ms = append(ms, m)
		w = math.Max(w, regular.width(m, bodySize))
	}
	return ms, w
}

func (ls *list) indent() (float64, float64) {
	_, mw := ls.markers()
	if !ls.numbered {
		return 3, 15 // bullet position, text indent
	}
	return 0, math.Max(15, mw+6)
}

func (ls *list) item(l *layouter, i int) textBlock {
	_, ind := ls.indent()
	return textBlock{lines: wrap(ls.items[i], bodySize, l.width()-ind), size: bodySize, lh: bodyLH, color: ink,
		indent: ind, width: l.width() - ind}
}

func (ls *list) before() float64 { return 0 }

func (ls *list) lead(l *layouter) float64 {
	if len(ls.items) == 0 {
		return 0
	}
	h := 0.0
	for i := range ls.items {
		h += ls.item(l, i).height()
	}
	h += itemGap * float64(len(ls.items)-1)
	if !ls.split && h <= keepWhole*l.full() {
		return h
	}
	return ls.item(l, 0).lead()
}

func (ls *list) place(l *layouter) {
	ms, mw := ls.markers()
	bx, _ := ls.indent()
	for i := range ls.items {
		t := ls.item(l, i)
		before, need := itemGap, t.lead()
		if i == 0 {
			before, need = 0, ls.lead(l)
		}
		l.start(before, need)
		m := ms[i]
		l.flow(t, func(p *pageOut, top float64) {
			x := l.left + bx
			if ls.numbered {
				x = l.left + mw - regular.width(m, bodySize)
			}
			p.text(m, regular, x, top-baseline(bodySize, bodyLH), bodySize, ink)
		})
		l.end(itemGap)
	}
	l.end(8)
}

// checklist is a list of steps, each with a drawn box to tick.
type checklist struct {
	keepable
	items []CheckItem
	runs  [][]run
}

const (
	checkBoxSize = 9.0
	checkIndent  = 18.0
	checkGap     = 5.0
)

func (c *checklist) item(l *layouter, i int) textBlock {
	w := l.width() - checkIndent
	return textBlock{lines: wrap(c.runs[i], bodySize, w), size: bodySize, lh: bodyLH, color: ink, indent: checkIndent,
		width: w}
}

func (c *checklist) before() float64 { return 2 }

func (c *checklist) lead(l *layouter) float64 {
	if len(c.items) == 0 {
		return 0
	}
	h := 0.0
	for i := range c.items {
		h += c.item(l, i).height()
	}
	h += checkGap * float64(len(c.items)-1)
	if !c.split && h <= keepWhole*l.full() {
		return h
	}
	return c.item(l, 0).lead()
}

func (c *checklist) place(l *layouter) {
	for i, it := range c.items {
		t := c.item(l, i)
		before, need := checkGap, t.lead()
		if i == 0 {
			before, need = c.before(), c.lead(l)
		}
		l.start(before, need)
		done := it.Done
		l.flow(t, func(p *pageOut, top float64) {
			base := top - baseline(bodySize, bodyLH)
			p.checkBox(l.left+1, base-1.6, checkBoxSize, done)
		})
		l.end(checkGap)
	}
	l.end(9)
}

// keyValues is a block of labels with their values, and optional notes in a third column.
type keyValues struct {
	keepable
	kv                KeyValues
	keys, vals, notes [][]run
	// the layout, for the body width it was made for
	width                         float64
	keyW, valW, noteW             float64
	hasNotes                      bool
	keyLines, valLines, noteLines [][]line
}

const (
	kvGap     = 16.0 // between the key and value columns
	kvNoteGap = 14.0 // between the value and note columns
	kvRowGap  = 3.0
	kvRuleGap = 4.0 // extra space above a row with a line
)

func (k *keyValues) layout(l *layouter) {
	w := l.width()
	if k.width == w {
		return
	}
	k.width = w
	maxKey, maxVal := 0.0, 0.0
	for i, row := range k.kv.Rows {
		maxKey = math.Max(maxKey, runsWidth(k.keys[i], bodySize))
		maxVal = math.Max(maxVal, runsWidth(k.vals[i], bodySize))
		if row.Note != "" {
			k.hasNotes = true
		}
	}
	k.keyW = k.kv.KeyWidth
	if k.keyW <= 0 {
		k.keyW = math.Min(math.Max(maxKey, 60), 0.45*w)
	}
	k.valW = k.kv.ValueWidth
	switch {
	case k.valW > 0:
	case !k.hasNotes && k.kv.ValueAlign == Left:
		k.valW = w - k.keyW - kvGap // text values take the rest of the line
	default:
		k.valW = math.Min(math.Max(maxVal, 40), 0.3*w)
	}
	if k.hasNotes {
		k.noteW = w - k.keyW - kvGap - k.valW - kvNoteGap
		if k.noteW < 100 {
			k.keyW = math.Max(60, k.keyW-(100-k.noteW))
			k.noteW = w - k.keyW - kvGap - k.valW - kvNoteGap
		}
	} else if k.keyW+kvGap+k.valW > w {
		k.keyW = w - kvGap - k.valW
	}
	k.keyLines = make([][]line, len(k.kv.Rows))
	k.valLines = make([][]line, len(k.kv.Rows))
	k.noteLines = make([][]line, len(k.kv.Rows))
	for i := range k.kv.Rows {
		k.keyLines[i] = wrap(k.keys[i], bodySize, k.keyW)
		k.valLines[i] = wrap(k.vals[i], bodySize, k.valW)
		if k.hasNotes {
			k.noteLines[i] = wrap(k.notes[i], smallSize, k.noteW)
		}
	}
}

func (k *keyValues) rowHeight(i int) float64 {
	h := math.Max(float64(len(k.keyLines[i])), float64(len(k.valLines[i]))) * bodyLH
	h = math.Max(h, float64(len(k.noteLines[i]))*smallLH)
	if k.kv.Rows[i].Line {
		h += kvRuleGap
	}
	return math.Max(h, bodyLH)
}

func (k *keyValues) before() float64 { return 2 }

func (k *keyValues) lead(l *layouter) float64 {
	if len(k.kv.Rows) == 0 {
		return 0
	}
	k.layout(l)
	h := 0.0
	for i := range k.kv.Rows {
		h += k.rowHeight(i)
	}
	h += kvRowGap * float64(len(k.kv.Rows)-1)
	if !k.split && h <= keepWhole*l.full() {
		return h
	}
	return k.rowHeight(0)
}

func (k *keyValues) place(l *layouter) {
	k.layout(l)
	valX := l.left + k.keyW + kvGap
	noteX := valX + k.valW + kvNoteGap
	for i, row := range k.kv.Rows {
		h := k.rowHeight(i)
		before, need := kvRowGap, h
		if i == 0 {
			before, need = k.before(), k.lead(l)
		}
		l.start(before, need)
		if !l.fits(h) {
			l.warn("A row of a key-value block is taller than the page and was cut off.")
		}
		top := l.y
		if row.Line {
			l.page.hline(l.left, valX+k.valW, top-1, 0.6, ruleDark)
			top -= kvRuleGap
		}
		key := textBlock{lines: k.keyLines[i], size: bodySize, lh: bodyLH, color: ink, width: k.keyW}
		val := textBlock{lines: k.valLines[i], size: bodySize, lh: bodyLH, color: ink, width: k.valW, align: k.kv.ValueAlign}
		key.draw(l.page, l.left, top, 0, len(key.lines))
		val.draw(l.page, valX, top, 0, len(val.lines))
		if k.kv.Leaders && len(key.lines) > 0 && len(val.lines) > 0 {
			x0 := l.left + key.lines[0].width + 4
			x1 := alignX(valX, k.valW, val.lines[0].width, k.kv.ValueAlign) - 4
			if x1-x0 > 8 {
				y := top - baseline(bodySize, bodyLH) + 1
				l.page.dashLine(x0, y, x1, y, 0.9, rule, 0.01, 2.6, true)
			}
		}
		if k.hasNotes {
			note := textBlock{lines: k.noteLines[i], size: smallSize, lh: smallLH, color: muted, width: k.noteW}
			// the note's first baseline lines up with the key's
			off := baseline(bodySize, bodyLH) - baseline(smallSize, smallLH)
			note.draw(l.page, noteX, top-off, 0, len(note.lines))
		}
		l.take(h)
		l.end(kvRowGap)
	}
	l.end(8)
}

// tiles is a row (or rows) of "at a glance" boxes.
type tiles struct {
	tiles         []Tile
	labels, notes [][]run
	values        [][]byte
}

const (
	tileGap      = 10.0
	tilePad      = 10.0
	tileAccent   = 3.0
	tileValue    = 17.0
	tileValueMin = 9.0
	tilesPer     = 4
)

type tileSet struct {
	label, value, detail []line
	valueSize, valueLH   float64
	h                    float64
}

// rows splits the tiles into rows of at most four, as even as possible, and sets each tile.
func (t *tiles) rows(l *layouter) (perRow int, w float64, sets []tileSet) {
	n := len(t.tiles)
	nrows := (n + tilesPer - 1) / tilesPer
	perRow = (n + nrows - 1) / nrows
	w = (l.width() - float64(perRow-1)*tileGap) / float64(perRow)
	inner := w - 2*tilePad
	for i := range t.tiles {
		s := tileSet{label: wrap(t.labels[i], smallSize, inner), detail: wrap(t.notes[i], smallSize, inner)}
		// a long value shrinks to fit, down to the smallest size; one still too long wraps
		s.valueSize, s.valueLH = tileValue, tileValue*1.25
		if vw := bold.width(t.values[i], tileValue); vw > inner {
			s.valueSize = math.Max(tileValueMin, tileValue*inner/vw)
		}
		s.value = wrap([]run{{t.values[i], bold}}, s.valueSize, inner)
		if len(s.value) > 1 {
			s.valueLH = s.valueSize * 1.25
		}
		s.h = tilePad + tileAccent + float64(len(s.label))*smallLH + 2 + float64(max(1, len(s.value)))*s.valueLH + 2 +
			float64(len(s.detail))*smallLH + tilePad - 2
		sets = append(sets, s)
	}
	return perRow, w, sets
}

func (t *tiles) before() float64 { return 4 }

func (t *tiles) lead(l *layouter) float64 {
	perRow, _, sets := t.rows(l)
	h := 0.0
	for _, s := range sets[:min(perRow, len(sets))] {
		h = math.Max(h, s.h)
	}
	return h
}

func (t *tiles) place(l *layouter) {
	perRow, w, sets := t.rows(l)
	for r := 0; r*perRow < len(sets); r++ {
		row := sets[r*perRow : min((r+1)*perRow, len(sets))]
		h := 0.0
		for _, s := range row {
			h = math.Max(h, s.h)
		}
		before := tileGap
		if r == 0 {
			before = t.before()
		}
		l.start(before, h)
		for j, s := range row {
			tone := t.tiles[r*perRow+j].Tone.colors()
			x := l.left + float64(j)*(w+tileGap)
			l.page.box(x, l.y-h, w, h, tone.light, rule, tone.strong, tileAccent, true)
			y := l.y - tileAccent - tilePad + 2
			label := textBlock{lines: s.label, size: smallSize, lh: smallLH, color: muted, width: w - 2*tilePad}
			label.draw(l.page, x+tilePad, y, 0, len(s.label))
			y -= float64(len(s.label))*smallLH + 2
			value := textBlock{lines: s.value, size: s.valueSize, lh: s.valueLH, color: tone.text, width: w - 2*tilePad}
			value.draw(l.page, x+tilePad, y, 0, len(s.value))
			y -= float64(max(1, len(s.value)))*s.valueLH + 2
			detail := textBlock{lines: s.detail, size: smallSize, lh: smallLH, color: inkSoft, width: w - 2*tilePad}
			detail.draw(l.page, x+tilePad, y, 0, len(s.detail))
		}
		l.take(h)
		l.end(tileGap)
	}
	l.end(12)
}

// callout is text in a shaded box with an accent stripe, such as "This page is not an IRS form".
type callout struct {
	keepable
	tone  Tone
	title []run
	runs  []run
}

const (
	calloutPad    = 10.0
	calloutAccent = 3.0
	calloutTitle  = 10.5
)

// set wraps the title and the text; head is the height of the title with the space below it.
func (c *callout) set(l *layouter) (title, body textBlock, head float64) {
	w := l.width() - 2*calloutPad - calloutAccent
	title = textBlock{lines: wrap(c.title, calloutTitle, w), size: calloutTitle, lh: 14.5, color: c.tone.colors().text,
		width: w}
	body = textBlock{lines: wrap(c.runs, bodySize, w), size: bodySize, lh: bodyLH, color: ink, width: w}
	head = title.height()
	if len(title.lines) > 0 && len(body.lines) > 0 {
		head += 2
	}
	return title, body, head
}

func (c *callout) before() float64 { return 4 }

// lead is the whole box when it fits on a page; a box that breaks across pages keeps its title with
// the first lines of its text.
func (c *callout) lead(l *layouter) float64 {
	_, body, head := c.set(l)
	if h := 2*calloutPad + head + body.height(); !c.split && h <= l.full()+eps {
		return h
	}
	return 2*calloutPad + head + body.lead()
}

func (c *callout) place(l *layouter) {
	title, body, head := c.set(l)
	l.start(c.before(), c.lead(l))
	tone := c.tone.colors()
	tx := l.left + calloutAccent + calloutPad
	// A box that doesn't fit breaks between lines of its text, as a paragraph does: each page gets a box
	// of its own, and the title stays with the first lines.
	for i := 0; ; {
		frame := 2 * calloutPad // the box's padding, and the title in the first box
		if i == 0 {
			frame += head
		}
		k := len(body.lines) - i
		if k > 0 && frame+float64(k)*body.lh > l.room()+eps {
			if k = l.linesHere(k, body.lh, l.room()-frame); k == 0 {
				l.addPage()
				continue
			}
		}
		h := frame + float64(k)*body.lh
		l.page.box(l.left, l.y-h, l.width(), h, tone.light, rule, tone.strong, calloutAccent, false)
		y := l.y - calloutPad
		if i == 0 {
			title.draw(l.page, tx, y, 0, len(title.lines))
			y -= head
		}
		body.draw(l.page, tx, y, i, i+k)
		l.take(h)
		if i += k; i >= len(body.lines) {
			break
		}
		l.addPage()
	}
	l.end(10)
}

// space is blank vertical space; it is dropped at the top of a page.
type space struct{ h float64 }

func (s *space) before() float64        { return 0 }
func (s *space) lead(*layouter) float64 { return 0 }
func (s *space) place(l *layouter) {
	l.start(0, 0)
	if l.fresh {
		return
	}
	l.y -= math.Min(s.h, l.room())
}

// pageBreak starts a new page unless the current one is still empty.
type pageBreak struct{}

func (pageBreak) before() float64        { return 0 }
func (pageBreak) lead(*layouter) float64 { return 0 }
func (pageBreak) place(l *layouter) {
	if !l.fresh {
		l.addPage()
	}
}

package pages

import (
	"bytes"
	"fmt"
	"math"
	"strconv"
)

// Color is an RGB color, each part from 0 to 255.
type Color struct{ R, G, B uint8 }

func (c Color) ops() string {
	f := func(v uint8) string { return strconv.FormatFloat(math.Round(float64(v)/255*1000)/1000, 'f', -1, 64) }
	return f(c.R) + " " + f(c.G) + " " + f(c.B)
}

func (c Color) fill() string   { return c.ops() + " rg" }
func (c Color) stroke() string { return c.ops() + " RG" }

// The palette. The tones follow the SerieX Tax screens: purple for plans, green for refunds, amber for
// amounts owed, red only for things to fix.
var (
	ink      = Color{0x11, 0x18, 0x27}
	inkSoft  = Color{0x37, 0x41, 0x51}
	muted    = Color{0x4b, 0x55, 0x63}
	faint    = Color{0x6b, 0x72, 0x80}
	ruleDark = Color{0x6b, 0x72, 0x80}
	rule     = Color{0xd1, 0xd5, 0xdb}
	track    = Color{0xe5, 0xe7, 0xeb}
	headBg   = Color{0xec, 0xee, 0xf1}
	stripe   = Color{0xf5, 0xf6, 0xf8}
	white    = Color{0xff, 0xff, 0xff}
	// DraftRed is the default stamp color, the same red as the DRAFT stamp on the filled forms.
	DraftRed = Color{0xcc, 0x00, 0x00}
	// PlanPurple is the purple of plans, for a "PLAN · NOT FOR FILING" stamp.
	PlanPurple = Color{0x7c, 0x3a, 0xed}
)

// Tone colors a tile, callout or bar.
type Tone int

const (
	Neutral Tone = iota
	Plan         // purple: plans and what-ifs
	Refund       // green: refunds, savings
	Owe          // amber: amounts owed, things to wait for
	Alert        // red: things to fix
)

type toneColors struct {
	strong Color // bars, accent stripes
	text   Color // big numbers
	light  Color // backgrounds
}

func (t Tone) colors() toneColors {
	switch t {
	case Plan:
		return toneColors{PlanPurple, Color{0x5b, 0x21, 0xb6}, Color{0xf5, 0xf3, 0xff}}
	case Refund:
		return toneColors{Color{0x15, 0x80, 0x3d}, Color{0x15, 0x80, 0x3d}, Color{0xf0, 0xfd, 0xf4}}
	case Owe:
		return toneColors{Color{0xb4, 0x53, 0x09}, Color{0xb4, 0x53, 0x09}, Color{0xff, 0xfb, 0xeb}}
	case Alert:
		return toneColors{Color{0xb9, 0x1c, 0x1c}, Color{0xb9, 0x1c, 0x1c}, Color{0xfe, 0xf2, 0xf2}}
	}
	return toneColors{Color{0x47, 0x55, 0x69}, ink, Color{0xf3, 0xf4, 0xf6}}
}

// Align places text in its column.
type Align int

const (
	Left Align = iota
	Right
	Center
)

func alignX(left, width, textWidth float64, a Align) float64 {
	switch a {
	case Right:
		return left + width - textWidth
	case Center:
		return left + (width-textWidth)/2
	}
	return left
}

// num formats a coordinate for page content: at most two decimals, no "-0".
func num(v float64) string {
	v = math.Round(v*100) / 100
	if v == 0 {
		return "0"
	}
	return strconv.FormatFloat(v, 'f', -1, 64)
}

// baseline is how far below the top of a line box of height lh the baseline of size-point text sits:
// the glyphs (ascent to descent) are centered in the box.
func baseline(size, lh float64) float64 {
	return (lh-float64(ascent-descent)*size/1000)/2 + float64(ascent)*size/1000
}

// pageOut collects the drawing operators of one page.
type pageOut struct {
	ops bytes.Buffer
}

func (p *pageOut) printf(format string, a ...any) { fmt.Fprintf(&p.ops, format, a...) }

// text draws WinAnsi text with its left end at x and its baseline at y.
func (p *pageOut) text(b []byte, f *face, x, y, size float64, c Color) {
	if len(b) == 0 {
		return
	}
	p.printf("BT %s /%s %s Tf 1 0 0 1 %s %s Tm %s Tj ET\n", c.fill(), f.res, num(size), num(x), num(y), pdfString(b))
}

// textLine draws a set line with its left end at x and its baseline at y.
func (p *pageOut) textLine(ln line, x, y, size float64, c Color) {
	if len(ln.segs) == 0 {
		return
	}
	p.printf("BT %s", c.fill())
	var cur *face
	for _, s := range ln.segs {
		if s.f != cur {
			p.printf(" /%s %s Tf", s.f.res, num(size))
			cur = s.f
		}
		p.printf(" 1 0 0 1 %s %s Tm %s Tj", num(x+s.x), num(y), pdfString(s.b))
	}
	p.printf(" ET\n")
}

func (p *pageOut) fillRect(x, y, w, h float64, c Color) {
	p.printf("%s %s %s %s %s re f\n", c.fill(), num(x), num(y), num(w), num(h))
}

func (p *pageOut) strokeRect(x, y, w, h, lw float64, c Color) {
	p.printf("%s %s w %s %s %s %s re S\n", c.stroke(), num(lw), num(x), num(y), num(w), num(h))
}

func (p *pageOut) hline(x0, x1, y, lw float64, c Color) {
	p.printf("%s %s w 0 J %s %s m %s %s l S\n", c.stroke(), num(lw), num(x0), num(y), num(x1), num(y))
}

// dashLine strokes a dashed line; with round caps and a tiny dash it makes a dotted line.
func (p *pageOut) dashLine(x0, y0, x1, y1, lw float64, c Color, on, off float64, round bool) {
	caps := 0
	if round {
		caps = 1
	}
	p.printf("q %s %s w %d J [%s %s] 0 d %s %s m %s %s l S Q\n", c.stroke(), num(lw), caps, num(on), num(off),
		num(x0), num(y0), num(x1), num(y1))
}

// roundRect adds the path of a rectangle with rounded corners; the caller paints or clips it.
func (p *pageOut) roundRect(x, y, w, h, r float64) {
	r = math.Min(r, math.Min(w, h)/2)
	k := r * 0.5523 // control point distance for a quarter circle
	p.printf("%s %s m %s %s l %s %s %s %s %s %s c %s %s l %s %s %s %s %s %s c %s %s l %s %s %s %s %s %s c %s %s l %s %s %s %s %s %s c h\n",
		num(x+r), num(y),
		num(x+w-r), num(y), num(x+w-r+k), num(y), num(x+w), num(y+r-k), num(x+w), num(y+r),
		num(x+w), num(y+h-r), num(x+w), num(y+h-r+k), num(x+w-r+k), num(y+h), num(x+w-r), num(y+h),
		num(x+r), num(y+h), num(x+r-k), num(y+h), num(x), num(y+h-r+k), num(x), num(y+h-r),
		num(x), num(y+r), num(x), num(y+r-k), num(x+r-k), num(y), num(x+r), num(y))
}

// box draws a rounded box with a background and border, and an accent stripe on its left or top
// edge (clipped to the rounded shape).
func (p *pageOut) box(x, y, w, h float64, bg, border Color, accent Color, accentW float64, top bool) {
	const radius = 4
	p.printf("q %s ", bg.fill())
	p.roundRect(x, y, w, h, radius)
	p.printf("f Q\n")
	if accentW > 0 {
		p.printf("q ")
		p.roundRect(x, y, w, h, radius)
		p.printf("W n ")
		if top {
			p.fillRect(x, y+h-accentW, w, accentW, accent)
		} else {
			p.fillRect(x, y, accentW, h, accent)
		}
		p.printf("Q\n")
	}
	p.printf("q %s 0.6 w ", border.stroke())
	p.roundRect(x, y, w, h, radius)
	p.printf("S Q\n")
}

// checkBox draws an empty square box with its lower left corner at x, y, and a check mark in it when
// done.
func (p *pageOut) checkBox(x, y, s float64, done bool) {
	p.strokeRect(x, y, s, s, 0.8, inkSoft)
	if done {
		p.printf("q %s 1.3 w 1 J 1 j %s %s m %s %s l %s %s l S Q\n", ink.stroke(),
			num(x+s*0.2), num(y+s*0.52), num(x+s*0.42), num(y+s*0.24), num(x+s*0.82), num(y+s*0.8))
	}
}

// pdfString writes WinAnsi bytes as a PDF literal string.
func pdfString(b []byte) string {
	var sb bytes.Buffer
	sb.Grow(len(b) + 2)
	sb.WriteByte('(')
	for _, c := range b {
		switch {
		case c == 0xA0: // a no-break space prints as a space; it only matters for line breaks
			sb.WriteByte(' ')
		case c == '(' || c == ')' || c == '\\':
			sb.WriteByte('\\')
			sb.WriteByte(c)
		case c < 0x20 || c >= 0x7F:
			fmt.Fprintf(&sb, "\\%03o", c)
		default:
			sb.WriteByte(c)
		}
	}
	sb.WriteByte(')')
	return sb.String()
}

// layouter places blocks on pages, top to bottom.
type layouter struct {
	pages    []*pageOut
	page     *pageOut
	left     float64 // body edges, in points from the lower left corner of the page
	right    float64
	top      float64
	bottom   float64
	y        float64 // top of the free space on the current page
	fresh    bool    // nothing placed on this page yet
	gap      float64 // space owed below the last block
	warnings []string
}

func (l *layouter) width() float64 { return l.right - l.left }

// room is the height left on the current page.
func (l *layouter) room() float64 { return l.y - l.bottom }

// full is the height of an empty page body.
func (l *layouter) full() float64 { return l.top - l.bottom }

func (l *layouter) addPage() {
	l.page = &pageOut{}
	l.pages = append(l.pages, l.page)
	l.y = l.top
	l.fresh = true
	l.gap = 0
}

// start begins a block that wants before points of space above it (the larger of that and the space
// owed by the block above counts; none at the top of a page) and need points of room for its first
// part that can't break. It starts a new page when that part doesn't fit.
func (l *layouter) start(before, need float64) {
	gap := math.Max(before, l.gap)
	l.gap = 0
	if l.fresh {
		return
	}
	if gap+need > l.room()+eps {
		l.addPage()
		return
	}
	l.y -= gap
}

// end finishes a block that wants after points of space below it.
func (l *layouter) end(after float64) { l.gap = after }

// take uses h points of height.
func (l *layouter) take(h float64) {
	l.y -= h
	l.fresh = false
}

// fits reports whether h points fit on the current page.
func (l *layouter) fits(h float64) bool { return h <= l.room()+eps }

// warn notes a layout problem once, however often the block is measured.
func (l *layouter) warn(format string, a ...any) {
	msg := fmt.Sprintf(format, a...)
	for _, w := range l.warnings {
		if w == msg {
			return
		}
	}
	l.warnings = append(l.warnings, msg)
}

// textBlock is wrapped text ready to place: lines with their font size, line height, color and
// alignment, at an indent from the body's left edge.
type textBlock struct {
	lines  []line
	size   float64
	lh     float64
	color  Color
	align  Align
	indent float64
	width  float64
}

func (t textBlock) height() float64 { return float64(len(t.lines)) * t.lh }

// lead is the height of the first lines that must stay together at the bottom of a page: two lines, or
// all of them when there are three or fewer, since flow never leaves one line alone on either page.
func (t textBlock) lead() float64 {
	n := len(t.lines)
	if n > 3 {
		n = 2
	}
	return float64(n) * t.lh
}

// draw draws lines i to j with the top of line i at y.
func (t textBlock) draw(p *pageOut, x0, y float64, i, j int) {
	for k := i; k < j; k++ {
		ln := t.lines[k]
		x := alignX(x0+t.indent, t.width, ln.width, t.align)
		p.textLine(ln, x, y-float64(k-i)*t.lh-baseline(t.size, t.lh), t.size, t.color)
	}
}

// linesHere is how many of n lines, lh points each, go on the current page when room points are free
// for them: as many as fit, but never one line alone at the bottom of the page or at the top of the
// next. It is 0 when the lines must start on a new page. On an empty page it is at least 1: a line
// taller than the page is drawn anyway.
func (l *layouter) linesHere(n int, lh, room float64) int {
	k := min(int((room+eps)/lh), n)
	if k < n && n-k == 1 && k > 1 {
		k-- // keep two lines together on the next page
	}
	if k < n && k < 2 && !l.fresh {
		return 0
	}
	if k < 1 {
		l.warn("A line of text is taller than the page and was cut off.")
		return 1
	}
	return k
}

// flow places the lines of t from the cursor down, breaking across pages between lines: at least two
// lines stay together at the bottom of a page, and one line is never left alone at the top of the
// next. mark, when not nil, draws the bullet, number or box beside the first line, given that line's
// top. The caller has already made room for the first part with start.
func (l *layouter) flow(t textBlock, mark func(p *pageOut, top float64)) {
	i := 0
	for i < len(t.lines) {
		k := l.linesHere(len(t.lines)-i, t.lh, l.room())
		if k == 0 {
			l.addPage()
			continue
		}
		if i == 0 && mark != nil {
			mark(l.page, l.y) // first, so the marker comes before the text when the text is copied
		}
		t.draw(l.page, l.left, l.y, i, i+k)
		l.take(float64(k) * t.lh)
		i += k
		if i < len(t.lines) {
			l.addPage()
		}
	}
}

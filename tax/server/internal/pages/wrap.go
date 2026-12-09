package pages

// run is encoded text in one face.
type run struct {
	b []byte
	f *face
}

// seg is the part of a set line in one face.
type seg struct {
	b []byte
	f *face
	x float64 // from the start of the line, in points
}

// line is one set line of text.
type line struct {
	segs  []seg
	width float64
}

// eps absorbs rounding when widths are compared.
const eps = 0.001

func runsWidth(rs []run, size float64) float64 {
	w := 0.0
	for _, r := range rs {
		w += r.f.width(r.b, size)
	}
	return w
}

// wrap breaks runs into lines at most width points wide, set at size points. Lines break at spaces
// and line feeds; a word that doesn't fit breaks after a hyphen, slash or dash inside it, and a word
// wider than a whole line breaks where it must. Runs of spaces count as one, and no line starts or
// ends with a space.
func wrap(runs []run, size, width float64) []line {
	w := wrapper{size: size, width: width}
	for _, r := range runs {
		start := 0
		for i := 0; i <= len(r.b); i++ {
			if i < len(r.b) && r.b[i] != ' ' && r.b[i] != '\n' {
				continue
			}
			if i > start {
				w.word = append(w.word, run{r.b[start:i], r.f})
			}
			if i < len(r.b) {
				w.place()
				if r.b[i] == ' ' {
					if len(w.cur.segs) > 0 && w.space == nil {
						w.space = r.f
					}
				} else {
					w.endLine(true)
				}
			}
			start = i + 1
		}
	}
	w.place()
	w.endLine(false)
	return w.lines
}

type wrapper struct {
	size, width float64
	lines       []line
	cur         line
	word        []run // the word being read
	space       *face // a space is due between cur and the next word, in this face
}

func (w *wrapper) endLine(empty bool) {
	if len(w.cur.segs) > 0 || empty {
		w.lines = append(w.lines, w.cur)
	}
	w.cur = line{}
	w.space = nil
}

// place sets the word that was just read.
func (w *wrapper) place() {
	word := w.word
	w.word = nil
	if len(word) == 0 {
		return
	}
	sw := 0.0
	if w.space != nil {
		sw = w.space.width([]byte{' '}, w.size)
	}
	if w.cur.width+sw+runsWidth(word, w.size) <= w.width+eps {
		w.add(word)
		return
	}
	if len(w.cur.segs) > 0 {
		if head, tail, ok := splitWord(word, w.width-w.cur.width-sw, w.size, false); ok {
			w.add(head)
			word = tail
		}
		w.endLine(false)
	}
	for runsWidth(word, w.size) > w.width+eps {
		head, tail, _ := splitWord(word, w.width, w.size, true)
		w.add(head)
		w.endLine(false)
		word = tail
	}
	w.add(word)
}

// add puts the due space and a word at the end of the current line.
func (w *wrapper) add(word []run) {
	if w.space != nil && len(w.cur.segs) > 0 {
		w.appendSeg(w.space, []byte{' '})
	}
	w.space = nil
	for _, r := range word {
		w.appendSeg(r.f, r.b)
	}
}

func (w *wrapper) appendSeg(f *face, b []byte) {
	if n := len(w.cur.segs); n > 0 && w.cur.segs[n-1].f == f {
		w.cur.segs[n-1].b = append(w.cur.segs[n-1].b, b...)
	} else {
		// a copy, so that appending never writes into the caller's text
		w.cur.segs = append(w.cur.segs, seg{b: append([]byte(nil), b...), f: f, x: w.cur.width})
	}
	w.cur.width += f.width(b, w.size)
}

// splitWord splits a word so that its head is at most avail points wide. It breaks after a slash, a
// dash, or a hyphen between two letters (so "1099-INT" and "W-2" stay whole). With force it breaks
// anywhere when no such place fits, keeping at least one character in the head.
func splitWord(word []run, avail, size float64, force bool) (head, tail []run, ok bool) {
	type glyph struct {
		c byte
		f *face
	}
	var gs []glyph
	for _, r := range word {
		for _, c := range r.b {
			gs = append(gs, glyph{c, r.f})
		}
	}
	cut, hard := -1, 1
	wd := 0.0
	for i, g := range gs {
		wd += g.f.width([]byte{g.c}, size)
		if wd > avail+eps {
			break
		}
		hard = i + 1
		if i+1 == len(gs) {
			break
		}
		switch g.c {
		case '/', 0x96, 0x97:
			cut = i + 1
		case '-':
			if i > 0 && isLetter(gs[i-1].c) && isLetter(gs[i+1].c) {
				cut = i + 1
			}
		}
	}
	if cut < 0 {
		if !force {
			return nil, word, false
		}
		cut = min(hard, len(gs))
	}
	group := func(part []glyph) []run {
		var rs []run
		for _, g := range part {
			if n := len(rs); n > 0 && rs[n-1].f == g.f {
				rs[n-1].b = append(rs[n-1].b, g.c)
			} else {
				rs = append(rs, run{[]byte{g.c}, g.f})
			}
		}
		return rs
	}
	return group(gs[:cut]), group(gs[cut:]), true
}

func isLetter(c byte) bool {
	return c >= 'A' && c <= 'Z' || c >= 'a' && c <= 'z' || c >= 0xC0 && c != 0xD7 && c != 0xF7
}

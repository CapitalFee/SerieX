package pages

import (
	"context"

	"github.com/pdfcpu/pdfcpu/pkg/font"
)

// face is one of the two standard PDF fonts the pages are set in. Standard fonts are never embedded:
// every PDF viewer has them, and their WinAnsi encoding covers the characters SerieX prints.
type face struct {
	name   string      // PostScript name
	res    string      // resource name in the page content
	widths [256]uint16 // advance width of each WinAnsi code in 1/1000 of the font size; 0 = no character
	// font descriptor values from Adobe's metrics (Helvetica.afm, Helvetica-Bold.afm)
	stemV, stemH, xHeight int
	bbox                  [4]int
}

// Metrics both faces share, in 1/1000 of the font size (Adobe's AFM files).
const (
	ascent    = 718
	descent   = -207
	capHeight = 718
)

var (
	regular = newFace("Helvetica", "F1", 88, 76, 523, [4]int{-166, -225, 1000, 931})
	bold    = newFace("Helvetica-Bold", "F2", 140, 118, 532, [4]int{-170, -228, 1003, 962})
)

// newFace reads the character widths from the Adobe metrics built into pdfcpu.
func newFace(name, res string, stemV, stemH, xHeight int, bbox [4]int) *face {
	f := &face{name: name, res: res, stemV: stemV, stemH: stemH, xHeight: xHeight, bbox: bbox}
	for c := 0x20; c <= 0xFF; c++ {
		if !definedCode(byte(c)) {
			continue
		}
		code := c
		switch c {
		case 0xA0: // pdfcpu's WinAnsi table lacks the no-break space and the soft hyphen
			code = ' '
		case 0xAD:
			code = '-'
		}
		w, err := font.CharWidth(context.Background(), name, rune(code))
		if err != nil {
			w = 556 // cannot happen for a standard font; 556 is the width of a Helvetica digit
		}
		f.widths[c] = uint16(w)
	}
	return f
}

// width returns the width of WinAnsi text set at size points.
func (f *face) width(b []byte, size float64) float64 {
	w := 0
	for _, c := range b {
		w += int(f.widths[c])
	}
	return float64(w) * size / 1000
}

// The WinAnsi codes 0x80 to 0x9F, where WinAnsi differs from Latin-1.
var cp1252 = map[rune]byte{
	'€': 0x80, '‚': 0x82, 'ƒ': 0x83, '„': 0x84, '…': 0x85, '†': 0x86, '‡': 0x87, 'ˆ': 0x88, '‰': 0x89,
	'Š': 0x8A, '‹': 0x8B, 'Œ': 0x8C, 'Ž': 0x8E, '‘': 0x91, '’': 0x92, '“': 0x93, '”': 0x94, '•': 0x95,
	'–': 0x96, '—': 0x97, '˜': 0x98, '™': 0x99, 'š': 0x9A, '›': 0x9B, 'œ': 0x9C, 'ž': 0x9E, 'Ÿ': 0x9F,
}

var cp1252Rune = func() map[byte]rune {
	m := make(map[byte]rune, len(cp1252))
	for r, b := range cp1252 {
		m[b] = r
	}
	return m
}()

// winAnsi returns the WinAnsi code of a printable character.
func winAnsi(r rune) (byte, bool) {
	switch {
	case r >= 0x20 && r <= 0x7E, r >= 0xA0 && r <= 0xFF:
		return byte(r), true
	}
	b, ok := cp1252[r]
	return b, ok
}

// codeRune is the character a WinAnsi code stands for.
func codeRune(c byte) rune {
	if c >= 0x80 && c <= 0x9F {
		return cp1252Rune[c]
	}
	return rune(c)
}

// definedCode reports whether WinAnsi has a character for code c.
func definedCode(c byte) bool {
	switch {
	case c < 0x20, c == 0x7F:
		return false
	case c >= 0x80 && c <= 0x9F:
		_, ok := cp1252Rune[c]
		return ok
	}
	return true
}

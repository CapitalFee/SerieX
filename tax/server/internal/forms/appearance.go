package forms

import (
	"bytes"
	"context"
	"fmt"
	"strconv"
	"strings"
	"unicode"

	"github.com/pdfcpu/pdfcpu/pkg/font"
)

// Values are drawn with the standard Helvetica font (one of the 14 fonts every PDF viewer has, so
// nothing is embedded), in black, at the size the form asks for.
const (
	valueFont     = "Helvetica"
	valueColor    = "0 g"
	helvCapHeight = 718.0  // Adobe core font metrics, glyph space units
	helvDescender = -207.0 //
	padX          = 2.0    // horizontal inset, as Acrobat uses for borderless fields
	minFontSize   = 4.0    // shrinking stops here; longer text is cut off
	lineSpacing   = 1.15   // line height as a multiple of the font size
)

// cp1252 maps the Windows-1252 characters 0x80-0x9F to runes; WinAnsiEncoding uses the same codes.
var cp1252 = map[rune]byte{
	'€': 0x80, '‚': 0x82, 'ƒ': 0x83, '„': 0x84, '…': 0x85, '†': 0x86, '‡': 0x87, 'ˆ': 0x88, '‰': 0x89,
	'Š': 0x8A, '‹': 0x8B, 'Œ': 0x8C, 'Ž': 0x8E, '‘': 0x91, '’': 0x92, '“': 0x93, '”': 0x94, '•': 0x95,
	'–': 0x96, '—': 0x97, '˜': 0x98, '™': 0x99, 'š': 0x9A, '›': 0x9B, 'œ': 0x9C, 'ž': 0x9E, 'Ÿ': 0x9F,
}

// latinExtA gives the base letter of every character from U+0100 to U+017F (Latin Extended-A).
const latinExtA = "AaAaAa" + "CcCcCcCc" + "DdDd" + "EeEeEeEeEe" + "GgGgGgGg" + "HhHh" + "IiIiIiIiIi" + "Ii" +
	"Jj" + "Kkk" + "LlLlLlLlLl" + "NnNnNnnNn" + "OoOoOo" + "Oo" + "RrRrRr" + "SsSsSsSs" + "TtTtTt" +
	"UuUuUuUuUuUu" + "Ww" + "YyY" + "ZzZzZz" + "s"

// vietnamese gives the base letter of every character from U+1EA0 to U+1EF9.
const vietnamese = "AaAaAaAaAaAaAaAaAaAaAaAa" + "EeEeEeEeEeEeEeEe" + "IiIi" + "OoOoOoOoOoOoOoOoOoOoOoOo" +
	"UuUuUuUuUuUuUu" + "YyYyYyYy"

// foldMore covers other letters and punctuation that have a close WinAnsi equivalent.
var foldMore = map[rune]string{
	'Ĳ': "IJ", 'ĳ': "ij", 'Ơ': "O", 'ơ': "o", 'Ư': "U", 'ư': "u",
	'Ǎ': "A", 'ǎ': "a", 'Ǐ': "I", 'ǐ': "i", 'Ǒ': "O", 'ǒ': "o", 'Ǔ': "U", 'ǔ': "u",
	'Ș': "S", 'ș': "s", 'Ț': "T", 'ț': "t",
	'‐': "-", '‑': "-", '‒': "-", '−': "-", '′': "'", '″': "\"",
	' ': " ", ' ': " ", ' ': " ", ' ': " ",
}

func winAnsiByte(r rune) (byte, bool) {
	switch {
	case r >= 0x20 && r <= 0x7E, r >= 0xA0 && r <= 0xFF:
		return byte(r), true
	}
	b, ok := cp1252[r]
	return b, ok
}

// fold returns a printable replacement for a character outside WinAnsi, or "" if there is none.
func fold(r rune) string {
	switch {
	case r >= 0x100 && r <= 0x17F:
		return latinExtA[r-0x100 : r-0x100+1]
	case r >= 0x1EA0 && r <= 0x1EF9:
		return vietnamese[r-0x1EA0 : r-0x1EA0+1]
	}
	return foldMore[r]
}

// toWinAnsi encodes s for a standard font with WinAnsiEncoding. Accented letters outside WinAnsi
// lose their accent (ễ -> e), combining marks are dropped and anything else becomes "?". It reports
// whether anything had to be replaced. Line feeds are kept for multiline fields.
//
// A no-break space (U+00A0) is written as a plain space and a soft hyphen (U+00AD) is left out,
// before anything is measured: both are WinAnsi characters, but pdfcpu v0.16.4 gives each of them
// the width 1000, which would make a value look too long for its box. Neither change is a loss.
func toWinAnsi(s string) ([]byte, bool) {
	out := make([]byte, 0, len(s))
	lossy := false
	for _, r := range s {
		switch r {
		case '\t', '\r', ' ':
			r = ' '
		case '­':
			continue
		case '\n':
			out = append(out, '\n')
			continue
		}
		if b, ok := winAnsiByte(r); ok {
			out = append(out, b)
			continue
		}
		lossy = true
		if unicode.Is(unicode.Mn, r) {
			continue // a combining accent: the letter before it stays
		}
		if f := fold(r); f != "" {
			out = append(out, f...)
			continue
		}
		out = append(out, '?')
	}
	return out, lossy
}

// charWidth returns the width of a WinAnsi character of a standard font in glyph space units.
func charWidth(fontName string, ch byte) int {
	cw, err := font.CharWidth(context.Background(), fontName, rune(ch))
	if err != nil {
		return 556 // average Helvetica width
	}
	return cw
}

// textWidth returns the width of WinAnsi-encoded text in the value font, in points.
func textWidth(b []byte, size float64) float64 {
	w := 0
	for _, ch := range b {
		w += charWidth(valueFont, ch)
	}
	return float64(w) * size / 1000
}

// daFontSize returns the font size of a /DA string (0 means automatic).
func daFontSize(da string) float64 {
	tok := strings.Fields(da)
	for i, t := range tok {
		if t == "Tf" && i >= 1 {
			if v, err := strconv.ParseFloat(tok[i-1], 64); err == nil {
				return v
			}
		}
	}
	return 0
}

// layout overrides the automatic placement of one field.
type layout struct {
	combWidth  float64 // spread comb cells over this width from the left edge instead of the whole box
	combOffset float64
}

// decor is the widget border and background, read from /MK and /BS as viewers do.
type decor struct {
	bg, bc string  // fill and stroke color operators, empty for none
	width  float64 // border width
	style  string  // S solid, D dashed, B beveled, I inset, U underline
	dash   []float64
}

// textLayout is one value laid out in one widget box.
type textLayout struct {
	content []byte  // content stream drawing the value in box coordinates (0,0)-(w,h)
	size    float64 // font size used
	shrunk  bool    // the font was made smaller to fit
	clipped bool    // the value did not fit even at the smallest size, or had more characters than cells
	lossy   bool    // characters were replaced
}

// layoutText draws value in a w x h box for field f. fontRes is the resource name of the font.
func layoutText(f *pdfField, value string, w, h float64, fontRes string, lay layout, dc decor) textLayout {
	enc, lossy := toWinAnsi(value)
	res := textLayout{lossy: lossy}
	multiline := f.multiline()
	if !multiline {
		enc = bytes.ReplaceAll(enc, []byte{'\n'}, []byte{' '})
	}
	size := daFontSize(f.da)
	if size <= 0 { // automatic size: as large as the box allows, at most 12 pt
		size = (h - 2) / lineSpacing
		if multiline || size > 12 {
			size = 12
		}
		if size < minFontSize {
			size = minFontSize
		}
	}

	var buf bytes.Buffer
	writeDecor(&buf, f, w, h, dc, lay)
	bw := 0.0
	if dc.bc != "" {
		bw = dc.width
	}
	buf.WriteString("/Tx BMC\nq\n")
	fmt.Fprintf(&buf, "%s %s %s %s re W n\n", ff(round2(bw)), ff(round2(bw)), ff(round2(w-2*bw)), ff(round2(h-2*bw)))
	buf.WriteString("BT\n")

	switch {
	case f.isComb():
		n := len(enc)
		if n > f.maxLen {
			enc, n, res.clipped = enc[:f.maxLen], f.maxLen, true
		}
		combW := w
		if lay.combWidth > 0 {
			combW = lay.combWidth
		}
		cell := combW / float64(f.maxLen)
		for _, ch := range enc { // shrink when a character is wider than its cell
			if cw := textWidth([]byte{ch}, size); cw > cell-1 && size > minFontSize {
				ns := size * (cell - 1) / cw
				if ns < minFontSize {
					ns = minFontSize
				}
				size, res.shrunk = ns, true
			}
		}
		start := 0
		switch f.q {
		case 1:
			start = (f.maxLen - n) / 2
		case 2:
			start = f.maxLen - n
		}
		y := (h - helvCapHeight*size/1000) / 2
		fmt.Fprintf(&buf, "/%s %s Tf\n%s\n", fontRes, ff(round2(size)), valueColor)
		for i, ch := range enc {
			cw := textWidth([]byte{ch}, size)
			x := lay.combOffset + float64(start+i)*cell + (cell-cw)/2
			fmt.Fprintf(&buf, "1 0 0 1 %s %s Tm %s Tj\n", ff(round2(x)), ff(round2(y)), hexString([]byte{ch}))
		}

	case multiline:
		// Lines go into equal slots (box height / lines that fit). IRS multiline boxes are drawn as
		// stacked writing lines, so this keeps each text line on its own printed line.
		avail := w - 2*padX
		slots := func(sz float64) int { return max(1, int(h/(sz*lineSpacing))) }
		lines := wrap(enc, size, avail)
		for len(lines) > slots(size) && size > minFontSize {
			size = max(minFontSize, size-0.25)
			res.shrunk = true
			lines = wrap(enc, size, avail)
		}
		n := slots(size)
		if len(lines) > n {
			lines, res.clipped = lines[:n], true
		}
		slot := h / float64(n)
		fmt.Fprintf(&buf, "/%s %s Tf\n%s\n", fontRes, ff(round2(size)), valueColor)
		for i, ln := range lines {
			y := h - float64(i+1)*slot + (slot-helvCapHeight*size/1000)/2
			x := alignX(f.q, textWidth(ln, size), w)
			fmt.Fprintf(&buf, "1 0 0 1 %s %s Tm %s Tj\n", ff(round2(x)), ff(round2(y)), hexString(ln))
		}

	default:
		avail := w - 2*padX
		tw := textWidth(enc, size)
		if tw > avail && tw > 0 {
			ns := size * avail / tw
			if ns < minFontSize {
				ns, res.clipped = minFontSize, true
			}
			size, res.shrunk = ns, true
			tw = textWidth(enc, size)
		}
		x := alignX(f.q, tw, w)
		if res.clipped {
			x = padX // keep the start of the text visible
		}
		y := (h - helvCapHeight*size/1000) / 2
		if y+helvDescender*size/1000 < 0 { // keep descenders inside very low boxes
			y = -helvDescender * size / 1000
		}
		fmt.Fprintf(&buf, "/%s %s Tf\n%s\n1 0 0 1 %s %s Tm %s Tj\n", fontRes, ff(round2(size)), valueColor, ff(round2(x)), ff(round2(y)), hexString(enc))
	}
	buf.WriteString("ET\nQ\nEMC\n")
	res.content = buf.Bytes()
	res.size = size
	return res
}

func alignX(q int, tw, w float64) float64 {
	switch q {
	case 1:
		return (w - tw) / 2
	case 2:
		return w - padX - tw
	}
	return padX
}

// wrap breaks WinAnsi text into lines no wider than avail; a word longer than a line is split.
func wrap(b []byte, size, avail float64) [][]byte {
	var lines [][]byte
	for _, para := range bytes.Split(b, []byte{'\n'}) {
		words := bytes.Fields(para)
		var cur []byte
		for _, wd := range words {
			cand := wd
			if len(cur) > 0 {
				cand = append(append(append([]byte{}, cur...), ' '), wd...)
			}
			if textWidth(cand, size) <= avail {
				cur = cand
				continue
			}
			if len(cur) > 0 {
				lines = append(lines, cur)
				cur = nil
			}
			for textWidth(wd, size) > avail && len(wd) > 1 {
				k := len(wd)
				for k > 1 && textWidth(wd[:k], size) > avail {
					k--
				}
				lines = append(lines, wd[:k])
				wd = wd[k:]
			}
			cur = append([]byte{}, wd...)
		}
		if len(cur) > 0 || len(words) == 0 {
			lines = append(lines, cur)
		}
	}
	return lines
}

// writeDecor paints the widget background and border (and comb cell dividers) the way viewers build
// them from /MK and /BS, so bordered boxes such as the Identity Protection PIN keep their look.
func writeDecor(buf *bytes.Buffer, f *pdfField, w, h float64, dc decor, lay layout) {
	if dc.bg != "" {
		fmt.Fprintf(buf, "q %s 0 0 %s %s re f Q\n", dc.bg, ff(round2(w)), ff(round2(h)))
	}
	if dc.bc == "" || dc.width <= 0 {
		return
	}
	bw := dc.width
	fmt.Fprintf(buf, "q %s %s w\n", strokeColor(dc.bc), ff(bw))
	if dc.style == "D" {
		dash := dc.dash
		if len(dash) == 0 {
			dash = []float64{3}
		}
		parts := make([]string, len(dash))
		for i, v := range dash {
			parts[i] = ff(v)
		}
		fmt.Fprintf(buf, "[%s] 0 d\n", strings.Join(parts, " "))
	}
	if dc.style == "U" {
		fmt.Fprintf(buf, "0 %s m %s %s l S\n", ff(bw/2), ff(round2(w)), ff(bw/2))
	} else {
		fmt.Fprintf(buf, "%s %s %s %s re S\n", ff(bw/2), ff(bw/2), ff(round2(w-bw)), ff(round2(h-bw)))
		if f.isComb() {
			combW := w
			if lay.combWidth > 0 {
				combW = lay.combWidth
			}
			cell := combW / float64(f.maxLen)
			for i := 1; i < f.maxLen; i++ {
				x := round2(lay.combOffset + float64(i)*cell)
				fmt.Fprintf(buf, "%s %s m %s %s l\n", ff(x), ff(round2(h-bw/2)), ff(x), ff(bw/2))
			}
			buf.WriteString("S\n")
		}
	}
	buf.WriteString("Q\n")
}

// strokeColor turns a fill color operator ("0.2 g", "0 0 1 rg", "0 0 0 1 k") into its stroke form.
func strokeColor(fill string) string {
	t := strings.Fields(fill)
	if len(t) == 0 {
		return "0 G"
	}
	switch t[len(t)-1] {
	case "g":
		t[len(t)-1] = "G"
	case "rg":
		t[len(t)-1] = "RG"
	case "k":
		t[len(t)-1] = "K"
	}
	return strings.Join(t, " ")
}

// colorOp builds a fill color operator from a /MK color array (1 gray, 3 RGB or 4 CMYK numbers).
func colorOp(v []float64) string {
	parts := make([]string, len(v))
	for i, x := range v {
		parts[i] = ff(round4(x))
	}
	switch len(v) {
	case 1:
		return parts[0] + " g"
	case 3:
		return strings.Join(parts, " ") + " rg"
	case 4:
		return strings.Join(parts, " ") + " k"
	}
	return ""
}

func hexString(b []byte) string {
	const hx = "0123456789ABCDEF"
	var sb strings.Builder
	sb.Grow(len(b)*2 + 2)
	sb.WriteByte('<')
	for _, c := range b {
		sb.WriteByte(hx[c>>4])
		sb.WriteByte(hx[c&15])
	}
	sb.WriteByte('>')
	return sb.String()
}

func ff(v float64) string { return strconv.FormatFloat(v, 'f', -1, 64) }

func round2(v float64) float64 {
	if v < 0 {
		return -round2(-v)
	}
	return float64(int64(v*100+0.5)) / 100
}

func round4(v float64) float64 {
	if v < 0 {
		return -round4(-v)
	}
	return float64(int64(v*10000+0.5)) / 10000
}

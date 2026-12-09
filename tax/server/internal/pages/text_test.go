package pages

import (
	"context"
	"math"
	"strings"
	"testing"

	"github.com/pdfcpu/pdfcpu/pkg/font"
)

func TestFontWidths(t *testing.T) {
	// Adobe's widths from Helvetica.afm and Helvetica-Bold.afm, in 1/1000 of the font size
	cases := []struct {
		f    *face
		c    byte
		want uint16
	}{
		{regular, ' ', 278}, {regular, 'A', 667}, {regular, 'W', 944}, {regular, 'i', 222}, {regular, 'm', 833},
		{regular, '1', 556}, {regular, '$', 556}, {regular, ',', 278}, {regular, '-', 333}, {regular, 0x96, 556},
		{regular, 0x97, 1000}, {regular, 0x95, 350}, {regular, 0xB7, 278}, {regular, 0x92, 222}, {regular, 0x80, 556},
		{regular, 0xE9, 556}, {regular, 0xA0, 278}, {regular, 0xAD, 333},
		{bold, ' ', 278}, {bold, 'A', 722}, {bold, 'W', 944}, {bold, 'i', 278}, {bold, 'm', 889}, {bold, '1', 556},
		{bold, 0x97, 1000}, {bold, 0x95, 350}, {bold, 0xB7, 278}, {bold, 0x92, 278}, {bold, 0xA0, 278},
	}
	for _, c := range cases {
		if got := c.f.widths[c.c]; got != c.want {
			t.Errorf("%s width of 0x%02X = %d, want %d", c.f.name, c.c, got, c.want)
		}
	}
	for c := 0x20; c <= 0xFF; c++ {
		defined := definedCode(byte(c))
		for _, f := range []*face{regular, bold} {
			if defined == (f.widths[c] == 0) {
				t.Errorf("%s code 0x%02X: defined %v, width %d", f.name, c, defined, f.widths[c])
			}
		}
	}
	// pdfcpu has no entry for the no-break space and the soft hyphen; every other code matches it
	for c := 0x20; c <= 0xFF; c++ {
		if !definedCode(byte(c)) || c == 0xA0 || c == 0xAD {
			continue
		}
		w, err := font.CharWidth(context.Background(), "Helvetica", rune(c))
		if err != nil || uint16(w) != regular.widths[c] {
			t.Errorf("code 0x%02X: pdfcpu %d (%v), ours %d", c, w, err, regular.widths[c])
		}
	}
	if w, _ := font.CharWidth(context.Background(), "Helvetica", 0xA0); w == 278 {
		t.Log("pdfcpu now knows the no-break space; the special case in newFace can go")
	}
	// "Refund $1,668" at 10 points: R 722 e 556 f 278 u 556 n 556 d 556 space 278 $ 556 1 556 , 278 6 556 6 556
	// 8 556 = 6,560 thousandths of 10 points
	if got, want := regular.width([]byte("Refund $1,668"), 10), 65.6; math.Abs(got-want) > 1e-9 {
		t.Errorf("width of \"Refund $1,668\" = %v, want %v", got, want)
	}
}

func TestEncode(t *testing.T) {
	cases := []struct {
		in, out string // out is what prints, as Unicode
		reps    string // the replaced characters, each as "char>with"
	}{
		{"Café Ñandú · 50% — “ok” ’s € ½", "Café Ñandú · 50% — “ok” ’s € ½", ""},
		{"PLAN · NOT FOR FILING · Max savings", "PLAN · NOT FOR FILING · Max savings", ""},
		{"Nguyễn Łukasz Đặng Gödöllő Ștefan", "Nguyên Lukasz Dang Gödöllö Stefan", "ễ>ê Ł>L Đ>D ặ>a ő>ö Ș>S"},
		{"−$1,500 → 401(k) ≥ $0", "-$1,500 -> 401(k) >= $0", "−>- →>-> ≥>>="},
		{"Max savings ★ ① ✓ ☐", "Max savings * (1) [x] [ ]", "★>* ①>(1) ✓>[x] ☐>[ ]"},
		{"été q́", "été q", "́>"},
		{"zero​width­soft", "zerowidthsoft", "​>"},
		{"line\r\nnext\ttab", "line\nnext tab", ""},
		{"李 Ω ∞", "? Ohm infinity", "李>? Ω>Ohm ∞>infinity"},
		{"ＡＢＣ１２３", "ABC123", "Ａ>A Ｂ>B Ｃ>C １>1 ２>2 ３>3"},
		{"bad \xff byte", "bad ? byte", "�>?"},
		{"❶ ➀ ➊ H₂O x⁴ a b　c", "(1) (1) (1) H2O x4 a b c", "❶>(1) ➀>(1) ➊>(1) ₂>2 ⁴>4  >  　> "},
		{"\u0007bell️", "bell", "\u0007> ️>"},
		// Windows text read as Latin-1: the control codes print as the Windows characters they stood for
		{"It\u0092s \u0093ok\u0094 \u0080 5\u0081x", "It’s “ok” € 5x", "\u0092>’ \u0093>“ \u0094>” \u0080>€ \u0081>"},
	}
	for _, c := range cases {
		var e encoder
		b := e.encode(c.in)
		var got []rune
		for _, ch := range b {
			got = append(got, codeRune(ch))
		}
		if string(got) != c.out {
			t.Errorf("encode(%q) prints %q, want %q", c.in, string(got), c.out)
		}
		var reps []string
		for _, r := range e.reps {
			reps = append(reps, r.Char+">"+r.With)
			if r.Count < 1 || !strings.HasPrefix(r.Code, "U+") || r.Example == "" {
				t.Errorf("encode(%q): incomplete replacement %+v", c.in, r)
			}
		}
		if strings.Join(reps, " ") != c.reps {
			t.Errorf("encode(%q) replaced %q, want %q", c.in, strings.Join(reps, " "), c.reps)
		}
	}

	// each character is listed once, with its count and the first text it was in
	var e encoder
	e.encode("Harold → 401(k)")
	e.encode("Maria → HSA → done")
	if len(e.reps) != 1 || e.reps[0].Count != 3 || e.reps[0].Code != "U+2192" || e.reps[0].Example != "Harold → 401(k)" {
		t.Errorf("replacements = %+v", e.reps)
	}
	long := strings.Repeat("a", 80) + "→"
	e = encoder{}
	e.encode(long)
	if ex := e.reps[0].Example; len([]rune(ex)) != 60 || !strings.HasSuffix(ex, "…") {
		t.Errorf("example %q is not shortened to 60 characters", ex)
	}
}

func TestPDFString(t *testing.T) {
	var e encoder
	got := pdfString(e.encode("a(b)c\\d é— x"))
	if want := `(a\(b\)c\\d \351\227 x)`; got != want {
		t.Errorf("pdfString = %s, want %s", got, want)
	}
	if got := textString("Ferrante (2026)"); got != `(Ferrante \(2026\))` {
		t.Errorf("textString ASCII = %s", got)
	}
	if got := textString("Nguyễn"); got != "<FEFF004E0067007500791EC5006E>" {
		t.Errorf("textString Unicode = %s", got)
	}
}

// texts returns the printed text of set lines.
func texts(lines []line) []string {
	var out []string
	for _, ln := range lines {
		var b strings.Builder
		for _, s := range ln.segs {
			for _, c := range s.b {
				b.WriteRune(codeRune(c))
			}
		}
		out = append(out, b.String())
	}
	return out
}

func TestWrap(t *testing.T) {
	var e encoder
	plain := func(s string) []run { return []run{{e.encode(s), regular}} }

	// lines never pass the width, and no word is lost or cut
	para := "Attach to the front of page 1: Copy B of the W-2s from Brightline Logistics and Lakeview School " +
		"District, and the 1099-R page of the Meridian statement (federal tax was withheld from it)."
	for _, width := range []float64{60, 120, 200, 333.3, 504} {
		lines := wrap(plain(para), 10, width)
		for i, ln := range lines {
			if ln.width > width+eps {
				t.Errorf("width %v: line %d is %v wide", width, i, ln.width)
			}
			if got := regular.width([]byte(texts([]line{ln})[0]), 10); math.Abs(got-ln.width) > 1e-6 {
				t.Errorf("width %v: line %d measured %v, set %v", width, i, got, ln.width)
			}
		}
		if got := strings.Join(texts(lines), " "); got != para {
			t.Errorf("width %v: text changed:\n%s", width, got)
		}
	}

	// a narrow column breaks long words after a slash or between letters at a hyphen, never inside
	// a form name such as 1099-INT or W-2
	lines := wrap(plain("https://www.irs.gov/pub/irs-drop/rp-25-32.pdf"), 9, 90)
	if got := texts(lines); len(got) < 2 || !strings.HasSuffix(got[0], "/") {
		t.Errorf("URL lines = %q, want breaks after a slash", got)
	}
	lines = wrap(plain("1099-INT W-2 year-to-date"), 10, 50)
	for _, s := range texts(lines) {
		if s == "1099-" || s == "W-" {
			t.Errorf("form name broken: %q", texts(lines))
		}
	}
	if got := strings.Join(texts(lines), "|"); got != "1099-INT|W-2 year-|to-date" {
		t.Errorf("hyphen breaks = %q", got)
	}

	// a word wider than the line is broken where it must be, and nothing is lost
	lines = wrap(plain("AAAAAAAAAAAAAAAAAAAA"), 10, 40)
	if got := strings.Join(texts(lines), ""); got != "AAAAAAAAAAAAAAAAAAAA" || len(lines) < 3 {
		t.Errorf("forced break = %q", texts(lines))
	}
	for _, ln := range lines {
		if ln.width > 40+eps {
			t.Errorf("forced line too wide: %v", ln.width)
		}
	}

	// line feeds break lines, blank lines stay, spaces collapse
	lines = wrap(plain("Department of the Treasury\nInternal Revenue Service\n\nOgden,   UT  84201-0002"), 10, 400)
	want := []string{"Department of the Treasury", "Internal Revenue Service", "", "Ogden, UT 84201-0002"}
	if got := texts(lines); strings.Join(got, "|") != strings.Join(want, "|") {
		t.Errorf("hard breaks = %q, want %q", got, want)
	}

	// bold and regular pieces keep their faces and positions, even inside one word
	runs := []run{{e.encode("Before Nov 6:"), bold}, {e.encode(" ask payroll ("), regular}, {e.encode("now"), bold},
		{e.encode(")"), regular}}
	lines = wrap(runs, 10, 500)
	if len(lines) != 1 {
		t.Fatalf("got %d lines", len(lines))
	}
	x := 0.0
	var faces []string
	for _, s := range lines[0].segs {
		if math.Abs(s.x-x) > 1e-9 {
			t.Errorf("segment %q starts at %v, want %v", s.b, s.x, x)
		}
		x += s.f.width(s.b, 10)
		faces = append(faces, s.f.res+":"+string(s.b))
	}
	if got := strings.Join(faces, " "); got != "F2:Before Nov 6: F1: ask payroll ( F2:now F1:)" {
		t.Errorf("segments = %s", got)
	}
	if math.Abs(x-lines[0].width) > 1e-9 {
		t.Errorf("line width %v, segments add to %v", lines[0].width, x)
	}

	// a no-break space keeps two words together
	lines = wrap(plain("due Apr 15, 2027"), 10, 60)
	for _, s := range texts(lines) {
		if strings.HasSuffix(s, "Apr") {
			t.Errorf("broke at a no-break space: %q", texts(lines))
		}
	}
	if len(wrap(nil, 10, 100)) != 0 {
		t.Error("empty text made lines")
	}
}

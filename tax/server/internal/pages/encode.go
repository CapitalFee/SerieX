package pages

import (
	"fmt"
	"strconv"
	"strings"
	"unicode"
)

// Replacement is a character the standard fonts can't print and what was printed instead.
type Replacement struct {
	Char    string `json:"char"`    // the character as given, e.g. "→"
	Code    string `json:"code"`    // its Unicode code point, e.g. "U+2192"
	With    string `json:"with"`    // what was printed instead, e.g. "->"; empty when it was left out
	Count   int    `json:"count"`   // how many times it was replaced
	Example string `json:"example"` // the first text it was found in, shortened
}

// encoder turns text into WinAnsi codes and lists every character it had to replace.
type encoder struct {
	index map[rune]int
	reps  []Replacement
}

// encode returns s in WinAnsi codes. Line feeds stay (they break lines), tabs become spaces, carriage
// returns and soft hyphens are dropped. A letter followed by a combining accent becomes one letter
// when WinAnsi has it. Any other character outside WinAnsi becomes its closest printable spelling
// (see closest) and is noted.
func (e *encoder) encode(s string) []byte {
	out := make([]byte, 0, len(s))
	for _, r := range s {
		switch r {
		case '\n', 0x85, 0x2028, 0x2029:
			out = append(out, '\n')
			continue
		case '\t':
			out = append(out, ' ')
			continue
		case '\r', 0xAD:
			continue
		}
		if b, ok := winAnsi(r); ok {
			out = append(out, b)
			continue
		}
		if r >= 0x80 && r <= 0x9F {
			// A control code from U+0080 to U+009F is nearly always Windows text read as Latin-1: it prints
			// as the WinAnsi character with the same code (U+0092 as ’), or nothing when there is none.
			with := ""
			if c, ok := cp1252Rune[byte(r)]; ok {
				out = append(out, byte(r))
				with = string(c)
			}
			e.note(r, with, s)
			continue
		}
		if r >= 0x300 && r <= 0x36F {
			if n := len(out); n > 0 {
				if c, ok := accentPairs[[2]rune{codeRune(out[n-1]), r}]; ok {
					out[n-1], _ = winAnsi(c)
					continue
				}
			}
			e.note(r, "", s)
			continue
		}
		with := closest(r)
		for _, c := range with {
			b, _ := winAnsi(c) // every spelling closest returns is printable
			out = append(out, b)
		}
		e.note(r, with, s)
	}
	return out
}

func (e *encoder) note(r rune, with, text string) {
	if i, ok := e.index[r]; ok {
		e.reps[i].Count++
		return
	}
	if e.index == nil {
		e.index = map[rune]int{}
	}
	e.index[r] = len(e.reps)
	e.reps = append(e.reps, Replacement{Char: string(r), Code: fmt.Sprintf("U+%04X", r), With: with, Count: 1,
		Example: shorten(text, 60)})
}

// shorten returns the first n characters of s on one line.
func shorten(s string, n int) string {
	s = strings.Join(strings.Fields(s), " ")
	if r := []rune(s); len(r) > n {
		return string(r[:n-1]) + "…"
	}
	return s
}

// closest returns the closest WinAnsi spelling of a character outside WinAnsi: the letter without the
// accents WinAnsi lacks, the ASCII form of a symbol, a space for other spaces, nothing for invisible
// characters, and "?" when there is no close spelling.
func closest(r rune) string {
	if s, ok := letterFold[r]; ok {
		return s
	}
	if s, ok := symbolFold[r]; ok {
		return s
	}
	switch {
	case r >= 0xFF01 && r <= 0xFF5E: // full-width forms of ASCII
		return string(r - 0xFEE0)
	case r >= 0x2460 && r <= 0x2473: // ① to ⑳
		return "(" + strconv.Itoa(int(r-0x2460+1)) + ")"
	case r >= 0x2776 && r <= 0x277F: // ❶ to ❿
		return "(" + strconv.Itoa(int(r-0x2776+1)) + ")"
	case r >= 0x2780 && r <= 0x2789: // ➀ to ➉
		return "(" + strconv.Itoa(int(r-0x2780+1)) + ")"
	case r >= 0x278A && r <= 0x2793: // ➊ to ➓
		return "(" + strconv.Itoa(int(r-0x278A+1)) + ")"
	case r >= 0x2080 && r <= 0x2089: // subscript digits
		return string('0' + r - 0x2080)
	case r >= 0x2074 && r <= 0x2079: // superscript 4 to 9
		return string('4' + r - 0x2074)
	case unicode.IsSpace(r):
		return " "
	case invisible(r):
		return ""
	}
	return "?"
}

// invisible reports characters that print nothing: controls, zero-width marks, direction marks and
// variation selectors (such as the one that asks for an emoji picture).
func invisible(r rune) bool {
	switch {
	case unicode.IsControl(r),
		r >= 0x200B && r <= 0x200F,
		r >= 0x202A && r <= 0x202E,
		r >= 0x2060 && r <= 0x2069,
		r >= 0xFE00 && r <= 0xFE0F,
		r >= 0xE0100 && r <= 0xE01EF,
		r == 0xFEFF:
		return true
	}
	return false
}

// symbolFold spells symbols outside WinAnsi with WinAnsi characters.
var symbolFold = map[rune]string{
	// dashes and minus signs
	'‐': "-", '‑': "-", '‒': "–", '―': "—", '−': "-", '⁃': "-", '﹘': "—", '﹣': "-",
	// quotes and primes
	'‛': "‘", '‟': "“", '′': "'", '″': "\"", '‴': "'''", '‵': "`", 'ʹ': "'", 'ʺ': "\"", 'ʻ': "‘", 'ʼ': "’",
	'ʽ': "‘", '˝': "\"", '〝': "“", '〞': "”",
	// bullets and shapes
	'‣': "•", '∙': "·", '●': "•", '◦': "o", '○': "o", '▪': "•", '■': "•", '◆': "•", '◇': "o", '⦁': "•",
	'・': "·", '‧': "·", '□': "[ ]",
	// boxes and check marks
	'☐': "[ ]", '☑': "[x]", '☒': "[x]", '✓': "[x]", '✔': "[x]", '✅': "[x]", '✗': "x", '✘': "x", '❌': "x",
	// stars
	'★': "*", '☆': "*", '✦': "*", '✧': "*", '✱': "*", '✳': "*", '⭐': "*", '∗': "*",
	// arrows and pointers
	'←': "<-", '→': "->", '↑': "^", '↓': "v", '↔': "<->", '⇐': "<=", '⇒': "=>", '⇔': "<=>", '➔': "->",
	'➜': "->", '➝': "->", '➞': "->", '⟶': "->", '⟵': "<-", '▶': ">", '▸': ">", '►': ">", '▹': ">",
	'◀': "<", '◂': "<", '◄': "<", '▲': "^", '▴': "^", '▼': "v", '▾': "v",
	// math
	'≤': "<=", '≥': ">=", '≠': "!=", '≈': "~", '∼': "~", '∕': "/", '⁄': "/", '∶': ":",
	// fractions and small figures
	'⅓': "1/3", '⅔': "2/3", '⅕': "1/5", '⅖': "2/5", '⅗': "3/5", '⅘': "4/5", '⅙': "1/6", '⅚': "5/6",
	'⅛': "1/8", '⅜': "3/8", '⅝': "5/8", '⅞': "7/8", '⅐': "1/7", '⅑': "1/9", '⅒': "1/10",
	'⁰': "0", '⁺': "+", '⁻': "-", 'ⁿ': "n",
	// ligatures
	'ﬀ': "ff", 'ﬁ': "fi", 'ﬂ': "fl", 'ﬃ': "ffi", 'ﬄ': "ffl", 'ﬅ': "st", 'ﬆ': "st",
	// other
	'℅': "c/o", '№': "No.", '℃': "°C", '℉': "°F", 'μ': "µ", '‥': "..", 'Ω': "Ohm", '∞': "infinity",
}

package forms

import (
	"html"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"testing"
)

// The output checks read the produced PDFs back with poppler (pdftotext, pdftoppm, pdfinfo), an
// independent PDF engine, so they test what a viewer really shows.

func requirePoppler(t *testing.T) {
	t.Helper()
	for _, tool := range []string{"pdftotext", "pdftoppm", "pdfinfo"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skipf("%s (poppler) is not installed; skipping the check of the produced PDF", tool)
		}
	}
}

func writeTemp(t *testing.T, name string, data []byte) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(p, data, 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func run(t *testing.T, name string, args ...string) string {
	t.Helper()
	out, err := exec.Command(name, args...).Output()
	if err != nil {
		msg := ""
		if ee, ok := err.(*exec.ExitError); ok {
			msg = string(ee.Stderr)
		}
		t.Fatalf("%s %v: %v %s", name, args, err, msg)
	}
	return string(out)
}

// pageText returns the text of one page (1-based) in reading layout.
func pageText(t *testing.T, path string, page int) string {
	t.Helper()
	p := strconv.Itoa(page)
	return run(t, "pdftotext", "-f", p, "-l", p, "-layout", path, "-")
}

// pageRawText returns the text of one page in content order (titles stay in one piece).
func pageRawText(t *testing.T, path string, page int) string {
	t.Helper()
	p := strconv.Itoa(page)
	return run(t, "pdftotext", "-f", p, "-l", p, "-raw", path, "-")
}

// pdfInfo returns the pdfinfo lines as a map.
func pdfInfo(t *testing.T, path string) map[string]string {
	t.Helper()
	m := map[string]string{}
	for _, line := range strings.Split(run(t, "pdfinfo", path), "\n") {
		if k, v, ok := strings.Cut(line, ":"); ok {
			m[strings.TrimSpace(k)] = strings.TrimSpace(v)
		}
	}
	return m
}

// word is one word of pdftotext -bbox output, in points from the top left of its page.
type word struct {
	x0, y0, x1, y1 float64
	text           string
}

type bboxPage struct {
	height float64
	words  []word
}

var (
	pageRe = regexp.MustCompile(`<page width="([0-9.]+)" height="([0-9.]+)">`)
	wordRe = regexp.MustCompile(`<word xMin="([0-9.]+)" yMin="([0-9.]+)" xMax="([0-9.]+)" yMax="([0-9.]+)">([^<]*)</word>`)
)

// bboxPages returns the words of every page of a PDF file.
func bboxPages(t *testing.T, path string) []bboxPage {
	t.Helper()
	var pages []bboxPage
	for _, line := range strings.Split(run(t, "pdftotext", "-bbox", path, "-"), "\n") {
		if m := pageRe.FindStringSubmatch(line); m != nil {
			h, _ := strconv.ParseFloat(m[2], 64)
			pages = append(pages, bboxPage{height: h})
			continue
		}
		if m := wordRe.FindStringSubmatch(line); m != nil && len(pages) > 0 {
			var v [4]float64
			for i := range v {
				v[i], _ = strconv.ParseFloat(m[i+1], 64)
			}
			p := &pages[len(pages)-1]
			p.words = append(p.words, word{v[0], v[1], v[2], v[3], html.UnescapeString(m[5])})
		}
	}
	return pages
}

// stampHeight separates the pieces of the diagonal stamp, which pdftotext gives as words taller
// than this, from values in boxes (at most 12 points high).
const stampHeight = 15

// pchar is one character of a page with its estimated center, in points from the top left.
type pchar struct {
	x, y float64
	r    rune
}

// charsIn returns the characters of the page whose estimated center lies inside rect (PDF
// coordinates, origin bottom left). Characters of a word are placed evenly over the word's box,
// which is exact for digits and close enough for short text; it splits words that pdftotext
// joined across neighboring boxes. Words taller than stampHeight points (the stamp) are skipped.
func (p bboxPage) charsIn(rect [4]float64) []pchar {
	var found []pchar
	top, bottom := p.height-rect[3], p.height-rect[1]
	for _, w := range p.words {
		if w.y1-w.y0 > stampHeight {
			continue
		}
		runes := []rune(w.text)
		cy := (w.y0 + w.y1) / 2
		if cy < top-0.5 || cy > bottom+0.5 {
			continue
		}
		step := (w.x1 - w.x0) / float64(len(runes))
		for i, r := range runes {
			cx := w.x0 + (float64(i)+0.5)*step
			if cx >= rect[0]-0.5 && cx <= rect[2]+0.5 {
				found = append(found, pchar{cx, cy, r})
			}
		}
	}
	return found
}

// valueText removes the characters the blank form already prints at the same place, then returns
// the rest in reading order (top to bottom, left to right) without spaces.
func valueText(filled, blank []pchar) string {
	var rest []pchar
	for _, c := range filled {
		printed := false
		for _, b := range blank {
			if b.r == c.r && b.x-c.x < 1.5 && c.x-b.x < 1.5 && b.y-c.y < 1.5 && c.y-b.y < 1.5 {
				printed = true
				break
			}
		}
		if !printed {
			rest = append(rest, c)
		}
	}
	sort.SliceStable(rest, func(i, j int) bool {
		if d := rest[i].y - rest[j].y; d < -2 || d > 2 {
			return rest[i].y < rest[j].y
		}
		return rest[i].x < rest[j].x
	})
	var b strings.Builder
	for _, c := range rest {
		if c.r != ' ' {
			b.WriteRune(c.r)
		}
	}
	return b.String()
}

// stampText returns the diagonal stamp of a page: the words of filled that base does not have at
// the same place and that are taller than minHeight, put back in order along the diagonal
// (pdftotext gives rotated text in pieces). base is the blank page, or the same page without the
// stamp.
func stampText(filled, base bboxPage, minHeight float64) string {
	var big []word
	seen := map[word]bool{}
	for _, w := range filled.words {
		if w.y1-w.y0 <= minHeight || seen[w] {
			continue
		}
		seen[w] = true
		printed := false
		for _, b := range base.words {
			if b.text == w.text && b.x0-w.x0 < 1 && w.x0-b.x0 < 1 && b.y0-w.y0 < 1 && w.y0-b.y0 < 1 {
				printed = true
			}
		}
		if !printed {
			big = append(big, w)
		}
	}
	sort.Slice(big, func(i, j int) bool { return big[i].x0 < big[j].x0 })
	var b strings.Builder
	for _, w := range big {
		b.WriteString(w.text)
	}
	return b.String()
}

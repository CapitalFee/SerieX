package pages

import (
	"bytes"
	"compress/zlib"
	"context"
	"fmt"
	"image/png"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"testing"

	"github.com/pdfcpu/pdfcpu/pkg/api"
	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu"
	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/model"
)

func init() {
	// pdfcpu must never create its configuration folder in the user's home
	model.ConfigPath = "disable"
}

// pdfConf is the stateless pdfcpu configuration the forms package reads PDFs with.
func pdfConf(mode int) *model.Configuration {
	conf := model.NewStatelessConfiguration()
	conf.Offline = true
	conf.ValidationMode = mode
	return conf
}

// outDir is where the tests write their PDFs and page pictures: $SXT_PAGES_OUT when it is set (to
// look at them afterwards), else a temporary folder that is removed after the test.
func outDir(t *testing.T) string {
	t.Helper()
	if d := os.Getenv("SXT_PAGES_OUT"); d != "" {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
		return d
	}
	return t.TempDir()
}

func save(t *testing.T, name string, pdf []byte) string {
	t.Helper()
	path := filepath.Join(outDir(t), name)
	if err := os.WriteFile(path, pdf, 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func render(t *testing.T, d *Document) *Result {
	t.Helper()
	res, err := d.Render()
	if err != nil {
		t.Fatalf("Render: %v", err)
	}
	if !bytes.HasPrefix(res.PDF, []byte("%PDF-1.7")) {
		t.Fatalf("output does not start with a PDF header")
	}
	return res
}

func needPoppler(t *testing.T) {
	t.Helper()
	for _, tool := range []string{"pdftotext", "pdfinfo", "pdftoppm", "pdffonts"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skipf("%s (poppler) is not installed: skipping the checks that read the PDF back", tool)
		}
	}
}

// tool runs a poppler program. When quiet is set, any message on standard error fails the test:
// poppler reports damaged or doubtful PDF structure there.
func tool(t *testing.T, quiet bool, name string, args ...string) string {
	t.Helper()
	cmd := exec.Command(name, args...)
	var out, errb bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errb
	if err := cmd.Run(); err != nil {
		t.Fatalf("%s %s: %v\n%s", name, strings.Join(args, " "), err, errb.String())
	}
	if quiet && errb.Len() > 0 {
		t.Fatalf("%s %s printed warnings:\n%s", name, strings.Join(args, " "), errb.String())
	}
	return out.String()
}

// pageText is the text of one page (1-based), in reading layout.
func pageText(t *testing.T, path string, page int) string {
	t.Helper()
	n := strconv.Itoa(page)
	return tool(t, true, "pdftotext", "-layout", "-f", n, "-l", n, path, "-")
}

// flat joins the words of a text with single spaces, so phrases can be found across line ends.
func flat(s string) string { return strings.Join(strings.Fields(s), " ") }

func pdfInfo(t *testing.T, path string) map[string]string {
	t.Helper()
	m := map[string]string{}
	for _, ln := range strings.Split(tool(t, true, "pdfinfo", "-isodates", path), "\n") {
		if k, v, ok := strings.Cut(ln, ":"); ok {
			m[strings.TrimSpace(k)] = strings.TrimSpace(v)
		}
	}
	return m
}

// validate checks a PDF with pdfcpu in both the relaxed and the strict mode.
func validate(t *testing.T, pdf []byte) {
	t.Helper()
	for _, mode := range []int{model.ValidationRelaxed, model.ValidationStrict} {
		if err := api.Validate(context.Background(), bytes.NewReader(pdf), pdfConf(mode), nil); err != nil {
			t.Fatalf("pdfcpu validation (mode %d): %v", mode, err)
		}
	}
}

// word is one word as poppler places it: page number and box in points from the top left corner.
type word struct {
	page           int
	x0, y0, x1, y1 float64
	text           string
}

func (w word) String() string {
	return fmt.Sprintf("%q p%d [%.1f %.1f %.1f %.1f]", w.text, w.page, w.x0, w.y0, w.x1, w.y1)
}

var (
	pageRE = regexp.MustCompile(`<page width="([\d.]+)" height="([\d.]+)">`)
	wordRE = regexp.MustCompile(`<word xMin="([\d.-]+)" yMin="([\d.-]+)" xMax="([\d.-]+)" yMax="([\d.-]+)">([^<]*)</word>`)
)

// words reads every word's box with pdftotext -bbox.
func words(t *testing.T, path string) []word {
	t.Helper()
	var ws []word
	page := 0
	for _, ln := range strings.Split(tool(t, true, "pdftotext", "-bbox", path, "-"), "\n") {
		if m := pageRE.FindStringSubmatch(ln); m != nil {
			page++
			if m[1] != "612.000000" || m[2] != "792.000000" {
				t.Errorf("page %d is %s x %s points, want US Letter 612 x 792", page, m[1], m[2])
			}
			continue
		}
		if m := wordRE.FindStringSubmatch(ln); m != nil {
			f := func(s string) float64 { v, _ := strconv.ParseFloat(s, 64); return v }
			text := strings.NewReplacer("&amp;", "&", "&lt;", "<", "&gt;", ">", "&quot;", `"`, "&apos;", "'").Replace(m[5])
			ws = append(ws, word{page, f(m[1]), f(m[2]), f(m[3]), f(m[4]), text})
		}
	}
	return ws
}

// checkLayout fails when a word sits outside the page margins or two words overlap. Words of the
// margin note (below the footer) are allowed below the bottom margin.
func checkLayout(t *testing.T, ws []word, m Margins, note string) {
	t.Helper()
	noteWords := map[string]bool{}
	for _, w := range strings.Fields(note) {
		noteWords[w] = true
	}
	for _, w := range ws {
		if w.x0 < m.Left-0.5 || w.x1 > PageWidth-m.Right+0.5 || w.y0 < m.Top-0.5 {
			t.Errorf("word outside the margins: %v", w)
		}
		if w.y1 > PageHeight-m.Bottom+0.5 && !(noteWords[w.text] && w.y0 > PageHeight-m.Bottom) {
			t.Errorf("word below the bottom margin: %v", w)
		}
	}
	byPage := map[int][]word{}
	for _, w := range ws {
		byPage[w.page] = append(byPage[w.page], w)
	}
	for _, list := range byPage {
		sort.Slice(list, func(i, j int) bool { return list[i].y0 < list[j].y0 })
		for i, a := range list {
			for _, b := range list[i+1:] {
				if b.y0 >= a.y1 {
					break
				}
				ox := min(a.x1, b.x1) - max(a.x0, b.x0)
				oy := min(a.y1, b.y1) - max(a.y0, b.y0)
				if ox > 0.3 && oy > 0.3 {
					t.Errorf("words overlap: %v and %v", a, b)
				}
			}
		}
	}
}

// renderPNG renders every page with pdftoppm and checks each picture has something on it. It returns
// the picture files.
func renderPNG(t *testing.T, path string, dpi int, quiet bool) []string {
	t.Helper()
	prefix := strings.TrimSuffix(path, ".pdf")
	tool(t, quiet, "pdftoppm", "-png", "-r", strconv.Itoa(dpi), path, prefix)
	files, err := filepath.Glob(prefix + "-*.png")
	if err != nil || len(files) == 0 {
		t.Fatalf("pdftoppm made no pictures for %s", path)
	}
	sort.Strings(files)
	for _, f := range files {
		if !inked(t, f) {
			t.Errorf("%s is blank", f)
		}
	}
	return files
}

// inked reports whether a picture has dark pixels.
func inked(t *testing.T, file string) bool {
	t.Helper()
	fh, err := os.Open(file)
	if err != nil {
		t.Fatal(err)
	}
	defer fh.Close()
	img, err := png.Decode(fh)
	if err != nil {
		t.Fatal(err)
	}
	b := img.Bounds()
	dark := 0
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			if r, g, bl, _ := img.At(x, y).RGBA(); r+g+bl < 3*0x8000 {
				dark++
			}
		}
	}
	return dark > (b.Dx()*b.Dy())/2000
}

// streams returns every content stream of a PDF made by this package, decompressed.
func streams(t *testing.T, pdf []byte) []string {
	t.Helper()
	var out []string
	rest := pdf
	for {
		i := bytes.Index(rest, []byte(">>\nstream\n"))
		if i < 0 {
			return out
		}
		rest = rest[i+len(">>\nstream\n"):]
		j := bytes.Index(rest, []byte("\nendstream"))
		if j < 0 {
			t.Fatal("a stream has no end")
		}
		out = append(out, inflate(t, rest[:j]))
		rest = rest[j:]
	}
}

func inflate(t *testing.T, b []byte) string {
	t.Helper()
	zr, err := zlib.NewReader(bytes.NewReader(b))
	if err != nil {
		t.Fatal(err)
	}
	out, err := io.ReadAll(zr)
	if err != nil {
		t.Fatal(err)
	}
	return string(out)
}

// pageContents returns the drawing operators of every page of any PDF, merged files included, as pdfcpu
// reads them.
func pageContents(t *testing.T, pdf []byte) []string {
	t.Helper()
	c := context.Background()
	ctx, err := api.ReadAndValidate(c, bytes.NewReader(pdf), pdfConf(model.ValidationRelaxed))
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for p := 1; p <= ctx.PageCount; p++ {
		r, err := pdfcpu.ExtractPageContent(c, ctx, p)
		if err != nil {
			t.Fatal(err)
		}
		b, err := io.ReadAll(r)
		if err != nil {
			t.Fatal(err)
		}
		out = append(out, string(b))
	}
	return out
}

// wantStamp checks that a page's content draws the stamp last, translucent, inside the empty replacement
// text that keeps it out of the page's text. Text extraction doesn't see the stamp, so it is checked here.
func wantStamp(t *testing.T, what, content, stamp string) {
	t.Helper()
	var e encoder
	end := pdfString(e.encode(stamp)) + " Tj ET Q EMC"
	if !strings.Contains(content, "/Span <</ActualText ()>> BDC q /GS1 gs ") ||
		!strings.HasSuffix(strings.TrimSpace(content), end) {
		t.Errorf("%s: the stamp %q is not drawn last:\n%s", what, stamp, content[max(0, len(content)-300):])
	}
}

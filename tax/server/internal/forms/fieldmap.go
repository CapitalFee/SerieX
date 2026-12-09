package forms

import (
	"bufio"
	"bytes"
	"fmt"
	"io"
	"slices"
	"strconv"
	"strings"
)

// A field map file describes one revision of a blank form. It is plain UTF-8 text:
//
//	# comment lines start with "#"
//	@form	f1040            header lines: "@name", a tab, the value
//	@revision	2025
//	...
//	key	field	kind	page	rect	maxLen	comb	on	opts	label	note
//	1a	topmostSubform[0].Page1[0].f1_47[0]	amount	1	504 528 576 540	0				Total amount from Form(s) W-2, box 1	...
//
// After the header comes the column line, then one row per PDF form field, columns separated by
// tabs. Every field of the PDF has a row: key "-" marks a field that stays empty on purpose, and a
// key starting with "?" is a suggestion of cmd/formtool that nobody has checked yet (such a map
// is refused by the catalog).
//
// Columns: key (line key), field (full PDF field name), kind (amount, text, check, ssn, digits,
// date; button only for an ignored push button), page (form page from 1, IRS cover sheet not
// counted), rect (lower-left x, lower-left y, upper-right x, upper-right y in points), maxLen (0
// for none), comb ("comb" when one character goes in each printed cell), on (the state name of a
// checked check box), opts (space-separated options below), label (the printed line text) and note.
//
// Options: "minus" writes negative amounts with a minus sign instead of parentheses;
// "printed-parens" means the form prints parentheses around the box, so the number is written
// without a sign; "keep-empty" marks a box that is shaded or reserved on the paper form;
// "placeholder" marks a 1-point field whose value the form prints itself; "combwidth=95"
// spreads the comb cells over that width instead of the whole box.

// Field kinds.
const (
	KindAmount = "amount"
	KindText   = "text"
	KindCheck  = "check"
	KindSSN    = "ssn"
	KindDigits = "digits"
	KindDate   = "date"
	KindButton = "button" // only for ignored push buttons
)

// Revision statuses.
const (
	StatusFinal = "final"
	StatusDraft = "draft"
)

// IgnoredKey is the key of a form field that stays empty on purpose.
const IgnoredKey = "-"

// mapColumns is the column line of every field map.
var mapColumns = []string{"key", "field", "kind", "page", "rect", "maxLen", "comb", "on", "opts", "label", "note"}

// Field is one row of a field map: a line key and the PDF form field it fills.
type Field struct {
	Key    string     `json:"key"`
	Name   string     `json:"name"` // full PDF field name
	Kind   string     `json:"kind"`
	Page   int        `json:"page"`
	Rect   [4]float64 `json:"rect"`
	MaxLen int        `json:"maxLen,omitempty"`
	Comb   bool       `json:"comb,omitempty"`
	On     string     `json:"on,omitempty"`
	Label  string     `json:"label"`
	Note   string     `json:"note,omitempty"`

	Minus         bool    `json:"minus,omitempty"`
	PrintedParens bool    `json:"printedParens,omitempty"`
	KeepEmpty     bool    `json:"keepEmpty,omitempty"`
	Placeholder   bool    `json:"placeholder,omitempty"`
	CombWidth     float64 `json:"combWidth,omitempty"`
}

// Ignored reports whether the field stays empty on purpose.
func (f *Field) Ignored() bool { return f.Key == IgnoredKey }

// Unreviewed reports whether the key is a formtool suggestion nobody has checked yet.
func (f *Field) Unreviewed() bool { return strings.HasPrefix(f.Key, "?") }

// Revision is one revision of a blank form with its field map.
type Revision struct {
	Form       string   `json:"form"`
	Revision   string   `json:"revision"`
	Title      string   `json:"title"`
	Status     string   `json:"status"`
	TaxYear    int      `json:"taxYear"` // the tax year the edition was made for
	Years      []int    `json:"years"`   // tax years it is used for
	Created    string   `json:"created,omitempty"`
	Source     string   `json:"source,omitempty"` // address the file was published at
	SHA256     string   `json:"sha256"`
	Pages      int      `json:"pages"`    // form pages, cover sheet not counted
	PDFPages   int      `json:"pdfPages"` // pages in the file
	CoverPages int      `json:"coverPages"`
	PrintPages []int    `json:"printPages"` // pages printed when an instance does not choose
	XFA        bool     `json:"xfa"`
	Fields     []*Field `json:"fields"`

	byKey map[string]*Field
	pdf   []byte
}

// Draft reports whether the revision is an IRS draft.
func (r *Revision) Draft() bool { return r.Status == StatusDraft }

// Field returns the mapped field with a line key.
func (r *Revision) Field(key string) (*Field, bool) {
	f, ok := r.byKey[key]
	return f, ok
}

// PDF returns the embedded blank form (nil for a map that is not in the catalog). Callers must not
// change the bytes.
func (r *Revision) PDF() []byte { return r.pdf }

// ID is "<form>/<revision>", e.g. "f1040/2026dft".
func (r *Revision) ID() string { return r.Form + "/" + r.Revision }

// ParseMap reads a field map file. Keys starting with "?" are accepted (cmd/formtool checks them);
// the catalog refuses maps that still have any.
func ParseMap(data []byte) (*Revision, error) {
	r := &Revision{byKey: map[string]*Field{}}
	sc := bufio.NewScanner(bytes.NewReader(data))
	sc.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	header := map[string]bool{}
	lineNr := 0
	columns := false
	names := map[string]bool{}
	for sc.Scan() {
		lineNr++
		line := strings.TrimRight(sc.Text(), "\r")
		if strings.TrimSpace(line) == "" || strings.HasPrefix(line, "#") {
			continue
		}
		fail := func(format string, a ...any) error {
			return fmt.Errorf("line %d: %s", lineNr, fmt.Sprintf(format, a...))
		}
		if strings.HasPrefix(line, "@") {
			if columns {
				return nil, fail("header line after the column line")
			}
			name, value, _ := strings.Cut(line[1:], "\t")
			if header[name] {
				return nil, fail("header %q appears twice", name)
			}
			header[name] = true
			if err := r.setHeader(name, strings.TrimSpace(value)); err != nil {
				return nil, fail("%v", err)
			}
			continue
		}
		cols := strings.Split(line, "\t")
		if !columns {
			if !slices.Equal(cols, mapColumns) {
				return nil, fail("expected the column line %q", strings.Join(mapColumns, " "))
			}
			columns = true
			continue
		}
		f, err := parseRow(cols)
		if err != nil {
			return nil, fail("%v", err)
		}
		if names[f.Name] {
			return nil, fail("field %s has two rows", f.Name)
		}
		names[f.Name] = true
		if !f.Ignored() && !f.Unreviewed() {
			if _, dup := r.byKey[f.Key]; dup {
				return nil, fail("key %q is used twice", f.Key)
			}
			r.byKey[f.Key] = f
		}
		r.Fields = append(r.Fields, f)
	}
	if err := sc.Err(); err != nil {
		return nil, err
	}
	for _, h := range []string{"form", "revision", "title", "status", "taxYear", "years", "sha256", "pages", "pdfPages", "coverPages", "printPages"} {
		if !header[h] {
			return nil, fmt.Errorf("missing header @%s", h)
		}
	}
	if !columns {
		return nil, fmt.Errorf("missing the column line")
	}
	if err := r.check(); err != nil {
		return nil, err
	}
	return r, nil
}

func (r *Revision) setHeader(name, v string) error {
	var err error
	switch name {
	case "form":
		r.Form = v
	case "revision":
		r.Revision = v
	case "title":
		r.Title = v
	case "status":
		if v != StatusFinal && v != StatusDraft {
			return fmt.Errorf("status must be %q or %q, not %q", StatusFinal, StatusDraft, v)
		}
		r.Status = v
	case "taxYear":
		r.TaxYear, err = strconv.Atoi(v)
	case "years":
		r.Years, err = parseInts(v)
	case "created":
		r.Created = v
	case "source":
		r.Source = v
	case "sha256":
		r.SHA256 = v
	case "pages":
		r.Pages, err = strconv.Atoi(v)
	case "pdfPages":
		r.PDFPages, err = strconv.Atoi(v)
	case "coverPages":
		r.CoverPages, err = strconv.Atoi(v)
	case "printPages":
		r.PrintPages, err = parseInts(v)
	case "xfa":
		r.XFA, err = strconv.ParseBool(v)
	default:
		return fmt.Errorf("unknown header @%s", name)
	}
	if err != nil {
		return fmt.Errorf("@%s: %v", name, err)
	}
	return nil
}

func parseInts(s string) ([]int, error) {
	var out []int
	for _, t := range strings.Fields(s) {
		n, err := strconv.Atoi(t)
		if err != nil {
			return nil, err
		}
		out = append(out, n)
	}
	return out, nil
}

func parseRow(cols []string) (*Field, error) {
	if len(cols) != len(mapColumns) {
		return nil, fmt.Errorf("expected %d tab-separated columns, found %d", len(mapColumns), len(cols))
	}
	f := &Field{Key: cols[0], Name: cols[1], Kind: cols[2], On: cols[7], Label: cols[9], Note: cols[10]}
	if f.Key == "" || strings.ContainsAny(f.Key, " \t") {
		return nil, fmt.Errorf("bad key %q", f.Key)
	}
	if f.Name == "" {
		return nil, fmt.Errorf("key %s: empty field name", f.Key)
	}
	switch f.Kind {
	case KindAmount, KindText, KindCheck, KindSSN, KindDigits, KindDate:
	case KindButton:
		if !f.Ignored() {
			return nil, fmt.Errorf("key %s: kind button is only for ignored fields", f.Key)
		}
	default:
		return nil, fmt.Errorf("key %s: unknown kind %q", f.Key, f.Kind)
	}
	var err error
	if f.Page, err = strconv.Atoi(cols[3]); err != nil || f.Page < 1 {
		return nil, fmt.Errorf("key %s: bad page %q", f.Key, cols[3])
	}
	rect := strings.Fields(cols[4])
	if len(rect) != 4 {
		return nil, fmt.Errorf("key %s: rect needs 4 numbers", f.Key)
	}
	for i, t := range rect {
		if f.Rect[i], err = strconv.ParseFloat(t, 64); err != nil {
			return nil, fmt.Errorf("key %s: bad rect %q", f.Key, cols[4])
		}
	}
	if f.MaxLen, err = strconv.Atoi(cols[5]); err != nil || f.MaxLen < 0 {
		return nil, fmt.Errorf("key %s: bad maxLen %q", f.Key, cols[5])
	}
	switch cols[6] {
	case "":
	case "comb":
		f.Comb = true
		if f.MaxLen == 0 {
			return nil, fmt.Errorf("key %s: a comb field needs maxLen", f.Key)
		}
	default:
		return nil, fmt.Errorf("key %s: comb column must be empty or \"comb\"", f.Key)
	}
	if (f.Kind == KindCheck) != (f.On != "") {
		return nil, fmt.Errorf("key %s: the on column is required for check boxes and only for them", f.Key)
	}
	for _, o := range strings.Fields(cols[8]) {
		switch {
		case o == "minus":
			f.Minus = true
		case o == "printed-parens":
			f.PrintedParens = true
		case o == "keep-empty":
			f.KeepEmpty = true
		case o == "placeholder":
			f.Placeholder = true
		case strings.HasPrefix(o, "combwidth="):
			if f.CombWidth, err = strconv.ParseFloat(strings.TrimPrefix(o, "combwidth="), 64); err != nil || f.CombWidth <= 0 {
				return nil, fmt.Errorf("key %s: bad option %q", f.Key, o)
			}
		default:
			return nil, fmt.Errorf("key %s: unknown option %q", f.Key, o)
		}
	}
	if f.Minus && f.PrintedParens {
		return nil, fmt.Errorf("key %s: minus and printed-parens exclude each other", f.Key)
	}
	return f, nil
}

func (r *Revision) check() error {
	if r.Form == "" || r.Revision == "" {
		return fmt.Errorf("@form and @revision are required")
	}
	if len(r.Years) == 0 {
		return fmt.Errorf("@years is empty")
	}
	if r.Pages < 1 || r.CoverPages < 0 || r.PDFPages < r.Pages+r.CoverPages {
		return fmt.Errorf("@pages %d, @coverPages %d and @pdfPages %d do not fit together", r.Pages, r.CoverPages, r.PDFPages)
	}
	if len(r.PrintPages) == 0 {
		return fmt.Errorf("@printPages is empty")
	}
	for i, p := range r.PrintPages {
		if p < 1 || p > r.Pages || i > 0 && p <= r.PrintPages[i-1] {
			return fmt.Errorf("@printPages must be increasing form pages from 1 to %d", r.Pages)
		}
	}
	for _, f := range r.Fields {
		if f.Page > r.Pages {
			return fmt.Errorf("key %s: page %d is past the last form page %d", f.Key, f.Page, r.Pages)
		}
	}
	return nil
}

// Unreviewed lists the keys that are formtool suggestions nobody has checked yet.
func (r *Revision) Unreviewed() []string {
	var out []string
	for _, f := range r.Fields {
		if f.Unreviewed() {
			out = append(out, f.Key)
		}
	}
	return out
}

// WriteMap writes the revision in the field map format.
func (r *Revision) WriteMap(w io.Writer) error {
	bw := bufio.NewWriter(w)
	fmt.Fprintln(bw, "# SerieX Tax field map: line key -> field of the official blank form next to this file.")
	fmt.Fprintln(bw, "# Key \"-\" marks a form field that stays empty on purpose. Columns are separated by tabs.")
	put := func(name, v string) { fmt.Fprintf(bw, "@%s\t%s\n", name, clean(v)) }
	put("form", r.Form)
	put("revision", r.Revision)
	put("title", r.Title)
	put("status", r.Status)
	put("taxYear", strconv.Itoa(r.TaxYear))
	put("years", joinInts(r.Years))
	put("created", r.Created)
	put("source", r.Source)
	put("sha256", r.SHA256)
	put("pages", strconv.Itoa(r.Pages))
	put("pdfPages", strconv.Itoa(r.PDFPages))
	put("coverPages", strconv.Itoa(r.CoverPages))
	put("printPages", joinInts(r.PrintPages))
	put("xfa", strconv.FormatBool(r.XFA))
	fmt.Fprintln(bw, strings.Join(mapColumns, "\t"))
	for _, f := range r.Fields {
		comb := ""
		if f.Comb {
			comb = "comb"
		}
		var opts []string
		if f.Minus {
			opts = append(opts, "minus")
		}
		if f.PrintedParens {
			opts = append(opts, "printed-parens")
		}
		if f.KeepEmpty {
			opts = append(opts, "keep-empty")
		}
		if f.Placeholder {
			opts = append(opts, "placeholder")
		}
		if f.CombWidth > 0 {
			opts = append(opts, "combwidth="+num(f.CombWidth))
		}
		rect := num(f.Rect[0]) + " " + num(f.Rect[1]) + " " + num(f.Rect[2]) + " " + num(f.Rect[3])
		fmt.Fprintln(bw, strings.Join([]string{clean(f.Key), clean(f.Name), f.Kind, strconv.Itoa(f.Page), rect,
			strconv.Itoa(f.MaxLen), comb, clean(f.On), strings.Join(opts, " "), clean(f.Label), clean(f.Note)}, "\t"))
	}
	return bw.Flush()
}

// clean makes s safe for one tab-separated column.
func clean(s string) string {
	return strings.Join(strings.Fields(s), " ")
}

func joinInts(v []int) string {
	s := make([]string, len(v))
	for i, n := range v {
		s[i] = strconv.Itoa(n)
	}
	return strings.Join(s, " ")
}

// num formats a coordinate with at most 3 decimals.
func num(v float64) string {
	s := strconv.FormatFloat(v, 'f', 3, 64)
	s = strings.TrimRight(strings.TrimRight(s, "0"), ".")
	if s == "-0" || s == "" {
		return "0"
	}
	return s
}

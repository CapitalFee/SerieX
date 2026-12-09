package forms

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"runtime"
	"slices"
	"sort"
	"strings"
	"sync"
	"unicode/utf8"

	"github.com/pdfcpu/pdfcpu/pkg/api"
	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu"
	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/model"
)

// item is one form instance with the revision it is filled on.
type item struct {
	rev   *Revision
	in    Instance
	index int    // position in the caller's list
	label string // e.g. "Form 8949 (2 of 3)"
}

// Fill fills one form with the revision the tax year uses.
func Fill(c context.Context, year int, in Instance, opt Options) (*Result, error) {
	return Assemble(c, year, []Instance{in}, opt)
}

// Fill fills one form on this revision, whatever the tax year.
func (r *Revision) Fill(c context.Context, in Instance, opt Options) (*Result, error) {
	if r.pdf == nil {
		return nil, fmt.Errorf("%s has no embedded blank form", r.ID())
	}
	if in.Form != r.Form {
		return nil, fmt.Errorf("instance of %s filled on %s", in.Form, r.ID())
	}
	return assemble(c, []item{{rev: r, in: in}}, opt, nil)
}

// Assemble fills every instance with the revision the tax year uses and joins them into one PDF:
// Form 1040 first, then by attachment sequence number, copies of one form together in Copy order,
// and the forms that are not attached to the return (1040-V, 1040-ES, 4868) last. A form the year
// has no version of is left out with a warning (an error in strict mode); another year's form is
// never used instead.
func Assemble(c context.Context, year int, ins []Instance, opt Options) (*Result, error) {
	cat, err := loadedCatalog()
	if err != nil {
		return nil, err
	}
	return cat.assemble(c, year, ins, opt)
}

func (cat *catalog) assemble(c context.Context, year int, ins []Instance, opt Options) (*Result, error) {
	var items []item
	var issues []Issue
	var firstMissing error
	for i, in := range ins {
		rev, err := cat.lookup(year, in.Form)
		var missing *MissingError
		switch {
		case errors.As(err, &missing) && !opt.Strict:
			if firstMissing == nil {
				firstMissing = err
			}
			issues = append(issues, Issue{Form: in.Form, Copy: in.Copy, Label: missing.Title, Code: IssueMissingForm,
				Message: missing.Error() + ". It was left out.", Warning: true})
			continue
		case err != nil:
			return nil, err
		}
		items = append(items, item{rev: rev, in: in, index: i})
	}
	if len(items) == 0 {
		if firstMissing != nil {
			return nil, fmt.Errorf("nothing to print: %w", firstMissing)
		}
		return nil, errors.New("nothing to print: no forms were given")
	}
	return assemble(c, items, opt, issues)
}

// assemble fills the items (in parallel) and merges them in return order.
func assemble(c context.Context, items []item, opt Options, issues []Issue) (*Result, error) {
	sort.SliceStable(items, func(i, j int) bool {
		a, b := items[i], items[j]
		if oa, ob := formOrder[a.rev.Form], formOrder[b.rev.Form]; oa != ob {
			return oa < ob
		}
		if a.in.Copy != b.in.Copy {
			return a.in.Copy < b.in.Copy
		}
		return a.index < b.index
	})
	// Copies are counted per person: two spouses' Forms 8889 are "Form 8889, Daniel" and "Form
	// 8889, Maria", not "1 of 2" and "2 of 2".
	counts := map[string]int{}
	for _, it := range items {
		counts[it.rev.Form+"@"+it.in.Owner]++
	}
	nth := map[string]int{}
	draft := opt.Draft
	for i := range items {
		it := &items[i]
		k := it.rev.Form + "@" + it.in.Owner
		nth[k]++
		info, _ := Info(it.rev.Form)
		it.label = info.Title
		if n := counts[k]; n > 1 {
			it.label += fmt.Sprintf(" (%d of %d)", nth[k], n)
		}
		if it.in.Owner != "" {
			it.label += ", " + it.in.Owner
		}
		draft = draft || it.rev.Draft()
	}
	stamp := opt.StampText
	if stamp == "" {
		stamp = DefaultStampText
	}
	docIssues, err := documentIssues(opt, draft, stamp)
	if err != nil {
		return nil, err
	}
	issues = append(issues, docIssues...)

	type filled struct {
		ctx    *model.Context
		pages  int
		count  int
		issues []Issue
		err    error
	}
	out := make([]filled, len(items))
	sem := make(chan struct{}, max(1, min(runtime.GOMAXPROCS(0), len(items))))
	var wg sync.WaitGroup
	for i := range items {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			f := &out[i]
			f.ctx, f.pages, f.count, f.issues, f.err = fillItem(c, items[i], opt, draft, stamp)
		}(i)
	}
	wg.Wait()
	for i := range out {
		if out[i].err != nil {
			return nil, fmt.Errorf("%s: %w", items[i].label, out[i].err)
		}
	}

	res := &Result{Draft: draft}
	var dest *model.Context
	var marks []pdfcpu.Bookmark
	page := 1
	for i, it := range items {
		f := out[i]
		res.Parts = append(res.Parts, Part{Form: it.rev.Form, Copy: it.in.Copy, Owner: it.in.Owner, Label: it.label,
			Revision: it.rev.Revision, Status: it.rev.Status, FirstPage: page, Pages: f.pages, Filled: f.count})
		marks = append(marks, pdfcpu.Bookmark{Title: it.label, PageFrom: page})
		page += f.pages
		issues = append(issues, f.issues...)
		if dest == nil {
			dest = f.ctx
			dest.EnsureVersionForWriting()
			continue
		}
		if err := pdfcpu.MergeXRefTables(c, it.label, f.ctx, dest, false, false); err != nil {
			return nil, fmt.Errorf("%s: join: %w", it.label, err)
		}
	}
	res.Pages = page - 1
	if len(items) > 1 {
		if err := pdfcpu.AddBookmarks(c, dest, marks, true); err != nil {
			return nil, fmt.Errorf("bookmarks: %w", err)
		}
	}
	// The optimizer shares the fonts the forms embed, so a whole return stays small.
	if err := api.OptimizeContext(c, dest); err != nil {
		return nil, fmt.Errorf("optimize: %w", err)
	}
	if err := setInfo(dest, opt.Meta); err != nil {
		return nil, err
	}
	var buf bytes.Buffer
	if err := api.WriteContext(c, dest, &buf); err != nil {
		return nil, fmt.Errorf("write: %w", err)
	}
	res.PDF = buf.Bytes()
	res.Issues = issues
	if res.Issues == nil {
		res.Issues = []Issue{}
	}
	return res, nil
}

// issueList collects the issues of one form instance.
type issueList struct {
	it     *item
	list   []Issue
	strict []string // problems that are errors in strict mode
}

func (l *issueList) add(key, code string, warning bool, format string, a ...any) {
	is := Issue{Form: l.it.rev.Form, Copy: l.it.in.Copy, Label: l.it.label, Key: key, Code: code,
		Message: fmt.Sprintf(format, a...), Warning: warning}
	if f, ok := l.it.rev.byKey[key]; ok {
		is.Box = f.Label
	}
	l.list = append(l.list, is)
}

// mistake records a problem that strict mode turns into an error.
func (l *issueList) mistake(key, code, format string, a ...any) {
	l.add(key, code, true, format, a...)
	l.strict = append(l.strict, l.list[len(l.list)-1].Message)
}

// boxName names a box in messages: "Line 1a" for a numbered line, else the box's printed label.
func boxName(f *Field) string {
	if f.Key != "" && f.Key[0] >= '0' && f.Key[0] <= '9' || f.Label == "" {
		return "Line " + f.Key
	}
	return fmt.Sprintf("The box %q", shortLabel(f.Label))
}

// shortLabel cuts a printed label to 60 characters for messages.
func shortLabel(s string) string {
	if r := []rune(s); len(r) > 60 {
		return string(r[:57]) + "..."
	}
	return s
}

// printPages returns the form pages to print: the instance's choice or the revision's usual pages.
func (r *Revision) printPages(chosen []int) ([]int, error) {
	if len(chosen) == 0 {
		return slices.Clone(r.PrintPages), nil
	}
	pages := slices.Clone(chosen)
	slices.Sort(pages)
	pages = slices.Compact(pages)
	if pages[0] < 1 || pages[len(pages)-1] > r.Pages {
		return nil, fmt.Errorf("pages %v: the form has pages 1 to %d", chosen, r.Pages)
	}
	return pages, nil
}

// values turns the instance's line values into the text of each box and the state of each check box.
func (r *Revision) values(in Instance, printed []int, l *issueList) (map[*Field]string, map[*Field]bool) {
	texts := map[*Field]string{}
	fromLines := map[*Field]bool{}
	checks := map[*Field]bool{}
	field := func(key string) *Field {
		if strings.HasPrefix(key, "ws.") {
			return nil // worksheet value: no form prints it
		}
		f, ok := r.byKey[key]
		if !ok {
			l.mistake(key, IssueUnknownKey, "This form (revision %s) has no box for the line key %q; the value was not printed.", r.Revision, key)
			return nil
		}
		return f
	}
	place := func(f *Field, s string) bool {
		switch {
		case f.Placeholder:
			l.mistake(f.Key, IssuePreprinted, "%s has its amount printed on the form, so %s was not printed.", boxName(f), quoted(f, s))
			return false
		case f.KeepEmpty:
			l.mistake(f.Key, IssueKeepEmpty, "%s is shaded or reserved on the paper form, so %s was not printed.", boxName(f), quoted(f, s))
			return false
		case !slices.Contains(printed, f.Page):
			l.add(f.Key, IssuePageNotPrinted, true, "%s is on page %d of the form, which is not printed; %s was left out.", boxName(f), f.Page, quoted(f, s))
			return false
		}
		if f.MaxLen > 0 && utf8.RuneCountInString(s) > f.MaxLen {
			cut := string([]rune(s)[:f.MaxLen])
			if identityBox(f) {
				l.add(f.Key, IssueTooLong, true, "%s allows %d characters; %s was cut to its first %d.", boxName(f), f.MaxLen, quoted(f, s), f.MaxLen)
			} else {
				l.add(f.Key, IssueTooLong, true, "%s allows %d characters; %s was cut to %s.", boxName(f), f.MaxLen, quoted(f, s), quoted(f, cut))
			}
			s = cut
		}
		texts[f] = s
		return true
	}
	for _, key := range sortedKeys(in.Lines) {
		v := in.Lines[key]
		f := field(key)
		if f == nil {
			continue
		}
		var s string
		switch f.Kind {
		case KindAmount:
			s = formatAmount(v, f)
		case KindDigits, KindText:
			s = formatCount(v)
		default:
			l.mistake(key, IssueWrongKind, "%s is %s, not an amount; %d was not printed.", boxName(f), boxWords(f.Kind), v)
			continue
		}
		if place(f, s) {
			fromLines[f] = true
		}
	}
	for _, key := range sortedKeys(in.Text) {
		v := in.Text[key]
		f := field(key)
		if f == nil {
			continue
		}
		if f.Kind == KindCheck {
			l.mistake(key, IssueWrongKind, "%s is a check box; the text %q was not printed.", boxName(f), v)
			continue
		}
		s := formatText(v, f)
		if s == "" {
			continue // empty text leaves the box as it is
		}
		if fromLines[f] {
			l.mistake(key, IssueDuplicateKey, "%s was given both as an amount and as text; the text was printed.", boxName(f))
		}
		place(f, s)
	}
	for _, key := range sortedKeys(in.Checks) {
		on := in.Checks[key]
		f := field(key)
		if f == nil {
			continue
		}
		if f.Kind != KindCheck {
			l.mistake(key, IssueWrongKind, "%s is %s, not a check box; the check was not printed.", boxName(f), boxWords(f.Kind))
			continue
		}
		if on && !slices.Contains(printed, f.Page) {
			l.add(key, IssuePageNotPrinted, true, "%s is a check box on page %d of the form, which is not printed; it was left out.", boxName(f), f.Page)
			continue
		}
		checks[f] = on
	}
	for _, group := range r.conflicts(checks) {
		l.mistake(group[0], IssueConflictingChecks, "Only one of these boxes may be checked, but all were: %s.", r.boxList(group))
	}
	return texts, checks
}

// exclusiveGroups lists check boxes of which the forms say to check only one, besides every
// "<line>.yes"/"<line>.no" (and "_yes"/"_no") pair.
var exclusiveGroups = [][]string{
	{"filing_status.single", "filing_status.mfj", "filing_status.mfs", "filing_status.hoh", "filing_status.qss"},
	{"refund.type_checking", "refund.type_savings"},
	{"dependents.1.ctc", "dependents.1.odc"}, {"dependents.2.ctc", "dependents.2.odc"},
	{"dependents.3.ctc", "dependents.3.odc"}, {"dependents.4.ctc", "dependents.4.odc"},
	{"F.cash", "F.accrual", "F.other"},                                       // Schedule C accounting method
	{"p1.box_A", "p1.box_B", "p1.box_C", "p1.box_G", "p1.box_H", "p1.box_I"}, // Form 8949, one box per page
	{"p2.box_D", "p2.box_E", "p2.box_F", "p2.box_J", "p2.box_K", "p2.box_L"},
	{"1.self_only", "1.family"},          // Form 8889 line 1, the coverage
	{"1e.i", "1e.ii", "1e.iii", "1e.iv"}, // Schedule 2 line 1e, check the applicable box
	{"1f.i", "1f.ii", "1f.iii", "1f.iv"}, // Schedule 2 line 1f
}

// conflicts returns the groups of mutually exclusive check boxes that have more than one box checked.
func (r *Revision) conflicts(checks map[*Field]bool) [][]string {
	on := map[string]bool{}
	for f, v := range checks {
		if v {
			on[f.Key] = true
		}
	}
	var out [][]string
	for _, g := range exclusiveGroups {
		var hit []string
		for _, k := range g {
			if on[k] {
				hit = append(hit, k)
			}
		}
		if len(hit) > 1 {
			out = append(out, hit)
		}
	}
	for _, k := range sortedKeys(on) {
		for _, suffix := range [][2]string{{".yes", ".no"}, {"_yes", "_no"}} {
			if base, ok := strings.CutSuffix(k, suffix[0]); ok && on[base+suffix[1]] {
				out = append(out, []string{k, base + suffix[1]})
			}
		}
	}
	return out
}

// boxList names the boxes of a group for messages, with their keys: "Single (filing_status.single)".
func (r *Revision) boxList(keys []string) string {
	parts := make([]string, len(keys))
	for i, k := range keys {
		parts[i] = k
		if f, ok := r.byKey[k]; ok && f.Label != "" {
			parts[i] = fmt.Sprintf("%q (%s)", shortLabel(f.Label), k)
		}
	}
	return strings.Join(parts, ", ")
}

// boxWords names a kind of box for messages: "an amount box".
func boxWords(kind string) string {
	switch kind {
	case KindAmount:
		return "an amount box"
	case KindCheck:
		return "a check box"
	case KindSSN:
		return "a Social Security number box"
	case KindDigits:
		return "a number box"
	case KindDate:
		return "a date box"
	}
	return "a text box"
}

func sortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// fillItem fills one form instance and returns the document with only its printed pages.
func fillItem(c context.Context, it item, opt Options, draft bool, stamp string) (*model.Context, int, int, []Issue, error) {
	r := it.rev
	l := &issueList{it: &it}
	pages, err := r.printPages(it.in.Pages)
	if err != nil {
		return nil, 0, 0, nil, err
	}
	texts, checks := r.values(it.in, pages, l)
	if opt.Strict && len(l.strict) > 0 {
		return nil, 0, 0, nil, errors.New(strings.Join(l.strict, " "))
	}
	d, err := openDoc(c, r.pdf)
	if err != nil {
		return nil, 0, 0, nil, err
	}
	if d.ctx.PageCount != r.PDFPages {
		return nil, 0, 0, nil, fmt.Errorf("the blank form has %d pages, its field map says %d", d.ctx.PageCount, r.PDFPages)
	}
	count := 0
	for _, f := range r.Fields { // field map order keeps the output stable
		s, ok := texts[f]
		if !ok {
			continue
		}
		pf := d.byName[f.Name]
		if pf == nil {
			return nil, 0, 0, nil, fmt.Errorf("line %q: the blank form has no field %s", f.Key, f.Name)
		}
		if pf.readOnly() {
			l.add(f.Key, IssueReadOnly, false, "%s is read-only on the official form; it was filled anyway.", boxName(f))
		}
		lt, err := d.setText(pf, s, layout{combWidth: f.CombWidth})
		if err != nil {
			return nil, 0, 0, nil, fmt.Errorf("line %q: %w", f.Key, err)
		}
		if lt.lossy {
			enc, _ := toWinAnsi(s)
			l.add(f.Key, IssueCharsReplaced, true, "%s: some characters cannot be printed with the form font, so %s was printed as %s.", boxName(f), quoted(f, s), quoted(f, winAnsiString(enc)))
		}
		switch {
		case lt.clipped:
			l.add(f.Key, IssueTooLong, true, "%s: %s does not fit in the box and was cut off.", boxName(f), quoted(f, s))
		case lt.shrunk:
			l.add(f.Key, IssueFontShrunk, false, "%s: %s was printed in a smaller font (%s points) to fit.", boxName(f), quoted(f, s), ff(round2(lt.size)))
		}
		count++
	}
	for _, f := range r.Fields {
		on, ok := checks[f]
		if !ok {
			continue
		}
		pf := d.byName[f.Name]
		if pf == nil {
			return nil, 0, 0, nil, fmt.Errorf("line %q: the blank form has no field %s", f.Key, f.Name)
		}
		if err := d.setCheck(pf, on); err != nil {
			return nil, 0, 0, nil, fmt.Errorf("line %q: %w", f.Key, err)
		}
		if on {
			count++
		}
	}
	d.cleanForm()
	if opt.Mode == Final {
		d.dropStructure(c)
	}

	keep := make([]int, len(pages)) // pages of the PDF file
	for i, p := range pages {
		keep[i] = p + r.CoverPages
	}
	ovs := map[int]*overlay{}
	if opt.Mode == Final {
		if err := d.flatten(c, ovs); err != nil {
			return nil, 0, 0, nil, err
		}
	}
	for _, p := range keep {
		if !draft && opt.MarginNote == "" {
			break
		}
		if ovs[p] == nil {
			ovs[p] = newOverlay()
		}
		if draft {
			if err := d.stampDraft(c, p, ovs[p], stamp, opt.StampColor); err != nil {
				return nil, 0, 0, nil, err
			}
		}
		if opt.MarginNote != "" {
			if err := d.marginNote(c, p, ovs[p], opt.MarginNote, r.lowest(p-r.CoverPages)); err != nil {
				return nil, 0, 0, nil, err
			}
		}
	}
	for _, p := range sortedPages(ovs) {
		if err := d.applyOverlay(c, p, ovs[p]); err != nil {
			return nil, 0, 0, nil, fmt.Errorf("page %d: %w", p, err)
		}
	}
	ctx := d.ctx
	if len(keep) != ctx.PageCount {
		if ctx, err = keepPages(c, ctx, keep); err != nil {
			return nil, 0, 0, nil, err
		}
	}
	return ctx, len(keep), count, l.list, nil
}

// keepPages returns a new document with only the given pages (1-based, in order), with their
// fields. pdfcpu builds that document in memory without what it needs to join it to others, so it
// is written out and read back, as pdfcpu's own page removal does.
func keepPages(c context.Context, ctx *model.Context, pages []int) (*model.Context, error) {
	out, err := pdfcpu.ExtractPages(c, ctx, pages, false)
	if err != nil {
		return nil, fmt.Errorf("keep pages %v: %w", pages, err)
	}
	var buf bytes.Buffer
	if err := api.WriteContext(c, out, &buf); err != nil {
		return nil, fmt.Errorf("keep pages %v: %w", pages, err)
	}
	if out, err = api.ReadAndValidate(c, bytes.NewReader(buf.Bytes()), pdfConf()); err != nil {
		return nil, fmt.Errorf("keep pages %v: %w", pages, err)
	}
	return out, nil
}

func sortedPages(m map[int]*overlay) []int {
	pages := make([]int, 0, len(m))
	for p := range m {
		pages = append(pages, p)
	}
	sort.Ints(pages)
	return pages
}

// winAnsiString turns WinAnsi bytes back into a Go string, for messages.
func winAnsiString(b []byte) string {
	var sb strings.Builder
	for _, ch := range b {
		r := rune(ch)
		if ch >= 0x80 && ch <= 0x9F {
			for k, v := range cp1252 {
				if v == ch {
					r = k
					break
				}
			}
		}
		sb.WriteRune(r)
	}
	return sb.String()
}

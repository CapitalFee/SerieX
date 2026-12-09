package engine

import (
	"context"
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"seriextax/internal/calc"
	"seriextax/internal/forms"
	"seriextax/internal/model"
	"seriextax/internal/store"
	"seriextax/internal/workpaper"
)

// Trace families (final-ux 4.1). A line gets the family its sources share;
// a line fed by several families (or by none) is "other".
const (
	FamilyWages      = "wages"
	FamilyInterest   = "interest"
	FamilyDividends  = "dividends"
	FamilySales      = "sales"
	FamilyRetirement = "retirement"
	FamilyPaid       = "paid"
	FamilyOther      = "other"
)

// assemble builds run.Result from the workpaper and the calculator result.
func assemble(ctx context.Context, run *Run) error {
	res := run.Result
	res.Household = run.Household
	res.Year = run.Year
	res.Kind = run.Kind
	res.Today = run.Today.Format("2006-01-02")
	res.Layout = run.Calc.Layout
	if f := run.Data.Sections.Print.Filed; f != nil && f.Date != "" {
		res.Filed = f.Date
	}

	a := newAssembler(run)
	res.Totals = a.totals()
	a.forms()
	a.trace()
	a.sources()
	a.boxes()
	a.worksheets()
	a.unusedReasons()
	a.allForms()
	a.wasValues()
	res.Status = a.status()
	res.Tables = tablesLine(run.Year)
	res.Summary = a.summary()
	res.ResultBox = a.resultBox()
	res.Meter = a.meter()
	res.Numbers = a.numbers()
	res.Workpaper = a.workpaper()
	a.priorYear()
	res.Changes = a.changes()
	res.LastYear = a.lastYearNumbers()
	res.LastYearDocs = a.lastYearDocs()
	if run.Base == nil {
		// your return only: a plan's moves change the joint return alone
		res.Separate = a.separate(ctx)
	}
	res.TypedOver, res.LineNotes = a.preparerRows()
	res.Notes = notes(run.Calc.Notes)
	if run.Kind == store.KindPrior {
		a.priorOnly()
	}
	res.Pending = []string{}
	res.Findings = []Finding{}
	if fn := findingsHook(); fn != nil {
		// A rule that fails must not take the numbers down with it: the
		// result keeps everything else, says the findings couldn't be checked,
		// and lists them as pending so no screen says "No findings".
		fs, err := runFindings(fn, run)
		switch {
		case err != nil:
			res.Pending = append(res.Pending, "findings")
			res.Notes = append(res.Notes, Note{Kind: "unsupported", Message: "SerieX couldn't check this return for findings (" + err.Error() + "). The numbers are figured; the check runs again after the next change."})
		case fs != nil:
			res.Findings = fs
		}
	} else {
		res.Pending = append(res.Pending, "findings")
	}
	res.Counts = countFindings(res.Findings)
	return nil
}

// runFindings calls the findings hook, turning a panic into an error.
func runFindings(fn FindingsFunc, run *Run) (fs []Finding, err error) {
	defer func() {
		if r := recover(); r != nil {
			fs, err = nil, fmt.Errorf("a findings rule stopped: %v", r)
		}
	}()
	return fn(run)
}

// assembler holds the indexes one assembly needs.
type assembler struct {
	run   *Run
	res   *YearResult
	calc  *calc.Result
	work  *workpaper.Result
	f1040 *calc.Form

	lines   map[string]*Line // by ref ("f1040:2b", "f8949#1:p1.row3.h")
	explain map[string]calc.Explain
	order   []string       // refs in result order
	pos     map[string]int // position of each ref in order
	leaves  map[string]map[string]bool
	usedOn  map[string][]string
	used    map[string]bool // Src keys that feed a line of an attached form
	unused  map[string]bool // Src keys that feed only lines of unused forms

	priorResult *calc.Result      // last year's return, when the household has it in full
	priorWork   *workpaper.Result // last year's workpaper (its boxes), the same
	adds        map[string]int64  // what each box adds to its line, by Src
	graph       *lineGraph        // which lines and amounts each line uses (deps.go)
	partsOf     map[string][]string
}

// priorYear figures last year's return (cached by input) when the household
// has it in full, for "Changes from last year".
func (a *assembler) priorYear() {
	p := a.run.Data.Prior
	if p == nil || p.Kind != "return" {
		return
	}
	work, err := workpaper.Build(*p)
	if err != nil {
		return
	}
	a.priorWork = work
	if res, err := a.run.e.Compute(work.Input); err == nil {
		a.priorResult = res
	}
}

func newAssembler(run *Run) *assembler {
	a := &assembler{run: run, res: run.Result, calc: run.Calc, work: run.Work,
		lines: map[string]*Line{}, explain: map[string]calc.Explain{}, leaves: map[string]map[string]bool{}, pos: map[string]int{},
		usedOn: map[string][]string{}, used: map[string]bool{}, unused: map[string]bool{}}
	a.f1040 = run.Calc.Form("f1040")
	a.adds = map[string]int64{}
	a.partsOf = map[string][]string{}
	for _, b := range run.Work.Boxes {
		if adds := boxAdds(b); b.Src != "" && adds != 0 {
			a.adds[b.Src] += adds
		}
	}
	return a
}

// formRef is the reference prefix of a form instance: "f1040", "f8949#1"
// for a later copy, "f1040sse@spouse" for a per-person form.
func formRef(f *calc.Form) string {
	ref := f.ID
	if f.Copy > 0 {
		ref += "#" + strconv.Itoa(f.Copy)
	}
	if f.Owner != "" {
		ref += "@" + f.Owner
	}
	return ref
}

// revisionFor returns the field map whose labels a year uses: the year's own
// revision, or the 2026 one for a planning year with no IRS forms.
func revisionFor(year int, form string) (*forms.Revision, string) {
	r, err := forms.Lookup(year, form)
	if err == nil {
		return r, ""
	}
	missing := err.Error()
	if year > 2026 {
		if r2, err2 := forms.Lookup(2026, form); err2 == nil {
			return r2, missing
		}
	}
	return nil, missing
}

var (
	reNumbered = regexp.MustCompile(`^(\d+[a-z]?)$`)
	reColumn   = regexp.MustCompile(`^(\d+[a-z]?)\.([a-z])$`)
	reRow      = regexp.MustCompile(`^(\d+[a-z]?)\.row\d+`)
	reWS       = regexp.MustCompile(`^ws\.([a-z0-9]+)(?:\.(.+))?$`)
)

// lineNumber is the line number to show for a key.
func lineNumber(key string) string {
	if m := reNumbered.FindStringSubmatch(key); m != nil {
		return m[1]
	}
	if m := reColumn.FindStringSubmatch(key); m != nil {
		return m[1] + " (" + m[2] + ")"
	}
	if m := reRow.FindStringSubmatch(key); m != nil {
		return m[1]
	}
	if m := reWS.FindStringSubmatch(key); m != nil && m[2] != "" {
		parts := strings.Split(m[2], ".")
		return parts[len(parts)-1]
	}
	return ""
}

// forms builds the form views of the attached and the unused forms.
func (a *assembler) forms() {
	a.res.Forms = a.formViews(a.calc.Forms, false)
	a.res.Unused = a.formViews(a.calc.Unused, true)
}

func (a *assembler) formViews(fs []*calc.Form, unused bool) []FormView {
	out := []FormView{}
	copies := map[string]int{}
	for _, f := range fs {
		copies[f.ID+"@"+f.Owner]++
	}
	for _, f := range fs {
		info, _ := formInfo(f.ID)
		v := FormView{ID: f.ID, Copy: f.Copy, Owner: f.Owner, Title: info.Title, Name: info.Name, Sequence: info.Sequence,
			Checks: map[string]bool{}, Text: map[string]string{}, Lines: []Line{}}
		if v.Title == "" {
			v.Title = f.ID
		}
		v.Tab = tabName(v.Title)
		v.File = fileOf(f.ID)
		if n := copies[f.ID+"@"+f.Owner]; n > 1 {
			v.Tab += fmt.Sprintf(" (page %d of %d)", f.Copy+1, n)
		}
		if f.Owner != "" {
			v.Tab += " (" + a.personName(f.Owner) + ")"
		}
		rev, missing := revisionFor(a.run.Year, f.ID)
		if rev != nil && missing == "" {
			v.Revision = rev.Revision
			v.Draft = rev.Draft()
		}
		v.Missing = missing
		if !unused {
			v.Why = whyIncluded(f.ID, a)
		}
		for k, on := range f.Checks {
			v.Checks[k] = on
		}
		for k, s := range f.Text {
			v.Text[k] = s
		}
		prefix := formRef(f)
		var order []string
		if rev != nil {
			for _, fd := range rev.Fields {
				order = append(order, fd.Key)
			}
		}
		seen := map[string]bool{}
		add := func(key string, printed string) {
			if seen[key] || strings.HasPrefix(key, "ws.") {
				return
			}
			val, ok := f.Lines[key]
			if !ok {
				return
			}
			seen[key] = true
			ref := prefix + ":" + key
			ex := withImplied(f, prefix, order, f.Explain[key])
			ln := Line{Key: key, Ref: ref, Number: lineNumber(key), Printed: printed, Label: ex.Label, Value: val, Trace: []string{}}
			v.Lines = append(v.Lines, ln)
			a.explain[ref] = ex
		}
		if rev != nil {
			for _, fd := range rev.Fields {
				add(fd.Key, fd.Label)
			}
		}
		rest := make([]string, 0, len(f.Lines))
		for k := range f.Lines {
			if !seen[k] && !strings.HasPrefix(k, "ws.") {
				rest = append(rest, k)
			}
		}
		sort.Slice(rest, func(i, j int) bool { return naturalLess(rest[i], rest[j]) })
		for _, k := range rest {
			add(k, "")
		}
		out = append(out, v)
	}
	// index the lines once the slices stop growing
	for i := range out {
		for j := range out[i].Lines {
			ln := &out[i].Lines[j]
			a.lines[ln.Ref] = ln
			a.pos[ln.Ref] = len(a.order)
			a.order = append(a.order, ln.Ref)
		}
	}
	return out
}

// tabName is the short name for a form's tab: "Schedule B (Form 1040)" -> "Schedule B".
func tabName(title string) string {
	return strings.TrimSuffix(title, " (Form 1040)")
}

// naturalLess orders keys with their numbers compared as numbers ("2" < "10").
func naturalLess(a, b string) bool {
	for a != "" && b != "" {
		da, ra := leadingNumber(a)
		db, rb := leadingNumber(b)
		if da >= 0 && db >= 0 {
			if da != db {
				return da < db
			}
			a, b = ra, rb
			continue
		}
		if a[0] != b[0] {
			return a[0] < b[0]
		}
		a, b = a[1:], b[1:]
	}
	return len(a) < len(b)
}

func leadingNumber(s string) (int, string) {
	i := 0
	for i < len(s) && s[i] >= '0' && s[i] <= '9' {
		i++
	}
	if i == 0 {
		return -1, s
	}
	n, _ := strconv.Atoi(s[:i])
	return n, s[i:]
}

// trace links every line to the amounts that feed it, through the lines it
// uses (deps.go), and gives it its family.
func (a *assembler) trace() {
	g := newLineGraph(a)
	a.graph = g
	a.leaves = g.leaves()
	attached := map[string]bool{}
	for _, f := range a.calc.Forms {
		attached[formRef(f)] = true
	}
	refs := make([]string, 0, len(g.nodes))
	for ref := range g.nodes {
		refs = append(refs, ref)
	}
	sort.Strings(refs)
	for _, ref := range refs {
		// a line that comes to 0 still uses the lines it names ("Also used
		// on: line 22" under lines 18 and 21 when the credits take all the tax)
		for _, d := range g.nodes[ref].deps {
			a.usedOn[d] = append(a.usedOn[d], ref)
		}
	}
	for _, ref := range a.order {
		ln := a.lines[ref]
		raw := a.leaves[ref]
		form := ref[:strings.Index(ref, ":")]
		for s := range raw {
			for _, p := range append(a.parts(s), s) {
				if attached[form] {
					a.used[p] = true
				} else {
					a.unused[p] = true
				}
			}
		}
		ln.Explain = a.explainView(ref, a.explainOf(ref), ln.Value)
		ln.Trace = a.expand(raw)
		a.family(ln, raw)
	}
	for ref, ln := range a.lines {
		ln.Explain.UsedOn = a.usedOnOf(ref)
	}
	for s := range a.used {
		delete(a.unused, s)
	}
}

// explainOf is the explanation a line shows: the calculator's, or, when the
// calculator listed nothing, the lines and boxes its formula names.
func (a *assembler) explainOf(ref string) calc.Explain {
	ex, ok := a.explain[ref]
	n := a.graph.nodes[ref]
	if !ok && n != nil {
		ex = n.ex
	}
	if n == nil {
		return ex
	}
	if len(ex.Inputs) > 0 {
		// amounts the calculator added up without naming them ("Cash gifts
		// that count"): list the amounts the graph found instead
		for _, in := range ex.Inputs {
			if in.Src != "" || in.Line != "" {
				return ex
			}
		}
		if len(n.srcs) == 0 || len(n.deps) > 0 {
			return ex
		}
		ex.Inputs = nil
	}
	out := ex
	out.Inputs = nil // never append into the cached calculator result
	out.Formula = formulaOf(n.key, ex)
	for _, d := range n.deps {
		if dn := a.graph.nodes[d]; dn != nil && dn.value != 0 {
			out.Inputs = append(out.Inputs, calc.ExplainInput{Label: lineLabel(d, n), Cents: dn.value * 100, Line: d})
		}
	}
	for _, s := range n.srcs {
		if src, ok := a.work.Sources[s]; ok {
			out.Inputs = append(out.Inputs, calc.ExplainInput{Label: sourceWords(src), Cents: src.Cents, Src: s})
		}
	}
	return out
}

// usedOnOf lists the lines that use a line, in result order.
func (a *assembler) usedOnOf(ref string) []string {
	used := append([]string{}, a.usedOn[ref]...)
	sort.Slice(used, func(i, j int) bool { return a.refLess(used[i], used[j]) })
	return used
}

// lineLabel names a line for an explanation: "Line 12" on the same form or
// worksheet, "Schedule C line 31" on another form.
func lineLabel(ref string, from *gnode) string {
	i := strings.Index(ref, ":")
	form, key := ref[:i], ref[i+1:]
	num := lineNumberOr(key)
	if form == from.fref {
		if strings.HasPrefix(key, "ws.") && !strings.HasPrefix(from.key, "ws.") {
			if m := reWS.FindStringSubmatch(key); m != nil {
				if t, ok := worksheetTitles[m[1]]; ok {
					return t + " line " + num
				}
			}
			return "Worksheet line " + num
		}
		return "Line " + num
	}
	id := form
	if j := strings.IndexAny(id, "#@"); j >= 0 {
		id = id[:j]
	}
	if t := formTab(id); t != "" {
		return t + " line " + num
	}
	return "Line " + num
}

// sourceWords names an amount for an explanation: "SSA-1099 Walt · box 5".
func sourceWords(s workpaper.Source) string {
	w := s.Document
	if s.Box != "" {
		w += " · box " + s.Box
	}
	if w == "" {
		w = s.Label
	}
	return w
}

// refLess orders references the way the forms come in the result.
func (a *assembler) refLess(x, y string) bool {
	return a.position(x) < a.position(y)
}

func (a *assembler) position(ref string) int {
	if i, ok := a.pos[ref]; ok {
		return i
	}
	return len(a.order)
}

// expand lists the amounts behind a line's sources, a sum replaced by its
// parts, sorted.
func (a *assembler) expand(raw map[string]bool) []string {
	set := map[string]bool{}
	for s := range raw {
		for _, p := range a.parts(s) {
			set[p] = true
		}
	}
	out := make([]string, 0, len(set))
	for s := range set {
		out = append(out, s)
	}
	sort.Strings(out)
	return out
}

// family gives a line its trace family and flags from its sources: each
// source counts with what it adds (a sum with its total, not its parts).
func (a *assembler) family(ln *Line, raw map[string]bool) {
	covered := map[string]bool{}
	for s := range raw {
		if src, ok := a.work.Sources[s]; ok && src.Kind == "sum" {
			for _, p := range a.parts(s) {
				if p != s {
					covered[p] = true
				}
			}
		}
	}
	shares := map[string]int64{}
	var estimate bool
	var question string
	leaves := make([]string, 0, len(raw))
	for s := range raw {
		// an amount that is part of another box of the same document the
		// line also uses counts once, in that box (line 16 uses both
		// dividends, 1a, and the qualified part of them, 1b)
		if !covered[s] && !raw[a.containerOf(s)] {
			leaves = append(leaves, s)
		}
	}
	sort.Strings(leaves)
	for _, s := range leaves {
		src, ok := a.work.Sources[s]
		fam := FamilyOther
		if ok && src.Family != "" {
			fam = src.Family
		}
		// what the amount adds to its line (a cost subtracts), when known
		c := src.Cents
		if adds, ok := a.adds[s]; ok {
			c = adds
		}
		if c == 0 {
			continue
		}
		shares[fam] += c
		// a sum carries the flags of its parts
		for _, p := range append(a.parts(s), s) {
			ps, ok := a.work.Sources[p]
			if !ok {
				continue
			}
			if ps.Estimate {
				estimate = true
			}
			if ps.Question != "" && question == "" {
				question = ps.Question
			}
		}
	}
	for f, c := range shares {
		if c < 0 {
			shares[f] = -c
		}
		if c == 0 {
			delete(shares, f)
		}
	}
	ln.Family = FamilyOther
	if len(shares) == 1 {
		for f := range shares {
			ln.Family = f
		}
	}
	if strings.HasPrefix(ln.Ref, "f1040:") && !strings.HasPrefix(ln.Key, "ws.") {
		// Form 1040's lines have the family final-ux 4.1 gives them (6b is
		// retirement even though other income changes how much of it is
		// taxed; totals and credits are "other")
		ln.Family = form1040Family(ln.Key)
	}
	if len(shares) > 1 {
		fams := make([]string, 0, len(shares))
		for f := range shares {
			fams = append(fams, f)
		}
		sort.Strings(fams)
		for _, f := range fams {
			ln.Families = append(ln.Families, FamilyShare{Family: f, Cents: shares[f]})
		}
	}
	// Totals that mix families get no flags: only the lines an amount
	// lands on directly show "Estimate" or the answer style.
	if ln.Family != FamilyOther {
		ln.Estimate = estimate
		ln.Question = question
	}
}

// partOfBox lists, per kind of document, the boxes that are a part of
// another box of the same document: qualified dividends (1b) and section
// 199A dividends (5) are part of the ordinary dividends (1a), the special
// capital gain distributions (2b to 2f) part of the total (2a), private
// activity bond interest (9) part of the tax-exempt interest (8), and an IRA
// payout's taxable amount (2a) part of the gross payout (1).
var partOfBox = map[string]map[string]string{
	model.Kind1099DIV: {"box1b": "box1a", "box5": "box1a", "box2b": "box2a", "box2c": "box2a", "box2d": "box2a", "box2f": "box2a"},
	model.Kind1099INT: {"box9": "box8"},
	model.Kind1099R:   {"box2a": "box1"},
}

// containerOf is the source key of the box an amount is a part of (""
// when it is part of none).
func (a *assembler) containerOf(src string) string {
	s, ok := a.work.Sources[src]
	if !ok || s.DocumentID == 0 {
		return ""
	}
	kind, field, prefix := s.Kind, s.Field, ""
	if s.Kind == model.KindComposite {
		kind = partKind(s.Kind, s.Field)
		if i := strings.Index(field, "."); i >= 0 {
			prefix, field = field[:i+1], field[i+1:]
		}
	}
	whole, ok := partOfBox[kind][field]
	if !ok {
		return ""
	}
	return fmt.Sprintf("doc:%d:%s%s", s.DocumentID, prefix, whole)
}

// form1040Family is the trace family final-ux 4.1 gives a Form 1040 line:
// wages 1a to 1z, interest 2a and 2b, dividends 3a and 3b, retirement 4a to
// 6b, sales 7a (2025: 7), tax paid 25a to 26 and 31, everything else other.
func form1040Family(key string) string {
	switch key {
	case "2a", "2b":
		return FamilyInterest
	case "3a", "3b":
		return FamilyDividends
	case "4a", "4b", "5a", "5b", "6a", "6b":
		return FamilyRetirement
	case "7", "7a":
		return FamilySales
	case "25a", "25b", "25c", "25d", "26", "31":
		return FamilyPaid
	}
	if len(key) == 2 && key[0] == '1' && key[1] >= 'a' && key[1] <= 'z' {
		return FamilyWages
	}
	return FamilyOther
}

// explainView turns the calculator's explanation into "Explain this line".
func (a *assembler) explainView(ref string, ex calc.Explain, value int64) Explain {
	v := Explain{Formula: ex.Formula, Rule: ex.Ref, Inputs: []ExplainInput{}, UsedOn: []string{}}
	for _, in := range ex.Inputs {
		if in.Line != "" && a.graph != nil && a.graph.nodes[in.Line] == nil {
			// the calculator names a per-person form's line without its
			// owner: point at the copy that has it
			if refs := a.graph.resolve(in.Line, a.graph.nodes[ref]); len(refs) > 0 {
				in.Line = refs[0]
			}
		}
		label := in.Label
		if title := a.moveTitle(in.Src); title != "" && !strings.Contains(label, title) {
			// an amount a plan move changed names the move
			label += " (" + title + ")"
		}
		v.Inputs = append(v.Inputs, ExplainInput{Label: label, Cents: in.Cents, Src: in.Src, Line: in.Line})
		if v.Sheet == "" && in.Line != "" {
			if m := reWS.FindStringSubmatch(in.Line[strings.Index(in.Line, ":")+1:]); m != nil {
				v.Sheet = m[1]
			}
		}
	}
	key := ref[strings.Index(ref, ":")+1:]
	form := ref[:strings.Index(ref, ":")]
	if form == "f1040" && key == "16" {
		switch a.calc.Summary.TaxMethod {
		case calc.MethodQDCG:
			v.Sheet = "qdcg"
		case calc.MethodSDTW:
			v.Sheet = "sdtw"
		}
	}
	v.Math = mathWords(ex.Inputs, value)
	if form == "f1040" {
		v.Change = canChange[key]
		if key == "16" {
			v.How = a.howTaxIsFigured()
		}
	}
	return v
}

// howTaxIsFigured is line 16's "How it is figured" (final-ux 3.6): "Regular
// rates on $187,222 = $30,613; 15% on $20,128 of qualified dividends and
// long-term gains = $3,019; total $33,632. ..." or the Tax Table row.
func (a *assembler) howTaxIsFigured() string {
	ws := func(k string) int64 { return a.line("ws." + k) }
	ti := a.line("15")
	tax := a.line("16")
	switch a.calc.Summary.TaxMethod {
	case calc.MethodTable:
		from, to := taxTableRow(ti)
		return fmt.Sprintf("From the Tax Table: the row for taxable income of at least %s but less than %s.", money(from), money(to))
	case calc.MethodWorksheet:
		return fmt.Sprintf("Taxable income is $100,000 or more, so the Tax Computation Worksheet is used: %s.", money(tax))
	case calc.MethodQDCG:
		parts := []string{fmt.Sprintf("Regular rates on %s = %s", money(ws("qdcg.5")), money(ws("qdcg.22")))}
		if v := ws("qdcg.9"); v > 0 {
			parts = append(parts, fmt.Sprintf("0%% on %s of qualified dividends and long-term gains", money(v)))
		}
		if v := ws("qdcg.17"); v > 0 {
			parts = append(parts, fmt.Sprintf("15%% on %s of qualified dividends and long-term gains = %s", money(v), money(ws("qdcg.18"))))
		}
		if v := ws("qdcg.20"); v > 0 {
			parts = append(parts, fmt.Sprintf("20%% on %s = %s", money(v), money(ws("qdcg.21"))))
		}
		w := strings.Join(parts, "; ") + fmt.Sprintf("; total %s.", money(ws("qdcg.23")))
		if ws("qdcg.24") < ws("qdcg.23") {
			w += fmt.Sprintf(" Regular rates on all of it come to less, %s, so that is used.", money(ws("qdcg.24")))
		}
		if ws("qdcg.5") >= 100000 {
			w += " Taxable income is $100,000 or more, so the Tax Computation Worksheet is used."
		} else {
			from, to := taxTableRow(ws("qdcg.5"))
			w += fmt.Sprintf(" The regular part comes from the Tax Table row for at least %s but less than %s.", money(from), money(to))
		}
		return w
	case calc.MethodSDTW:
		return fmt.Sprintf("The Schedule D Tax Worksheet taxes each part of taxable income at its own rate (0%%, 15%%, 20%%, 25%% or 28%%) and ordinary income at regular rates: %s. Open the worksheet for each part.", money(tax))
	}
	return ""
}

// taxTableRow is the Tax Table row of a taxable income: $25 rows up to
// $3,000 (after the first three), then $50 rows up to $100,000.
func taxTableRow(ti int64) (from, to int64) {
	switch {
	case ti < 5:
		return 0, 5
	case ti < 15:
		return 5, 15
	case ti < 25:
		return 15, 25
	case ti < 3000:
		from = ti / 25 * 25
		return from, from + 25
	}
	from = ti / 50 * 50
	return from, from + 50
}

// mathWords writes an addition in words when the line is the sum of its
// inputs: "Line 9 247,600 − Line 10 6,350 = 241,250".
func mathWords(ins []calc.ExplainInput, value int64) string {
	var parts []calc.ExplainInput
	var total int64
	for _, in := range ins {
		if in.Cents == 0 {
			continue
		}
		parts = append(parts, in)
		total += in.Cents
	}
	if len(parts) < 2 || len(parts) > 8 || roundDollars(total) != value {
		return ""
	}
	var b strings.Builder
	for i, in := range parts {
		d := in.Cents
		switch {
		case i == 0 && d < 0:
			b.WriteString("−")
			d = -d
		case i > 0 && d < 0:
			b.WriteString(" − ")
			d = -d
		case i > 0:
			b.WriteString(" + ")
		}
		if in.Line != "" {
			b.WriteString(in.Label + " " + num(roundDollars(d)))
		} else {
			b.WriteString(in.Label + " " + centsWords(d))
		}
	}
	b.WriteString(" = " + num(value))
	return b.String()
}

// canChange answers "Can you change it?" for the main Form 1040 lines.
var canChange = map[string]string{
	"1a":  "Not by a choice for income already paid: wages count in the year you are paid. Money put into a 401(k) or 403(b) before tax through payroll lowers it (see Plan).",
	"2b":  "Not by a choice: interest is taxed in the year it is paid.",
	"3a":  "Not by a choice: dividends are taxed in the year they are paid.",
	"3b":  "Not by a choice: dividends are taxed in the year they are paid.",
	"4b":  "Partly: answering the questions about the payout can lower it, and a Roth conversion or a gift from an IRA at 70½ or older changes it (see Plan).",
	"7a":  "Yes, by what you sell and when: selling investments that lost value lowers it (see Plan).",
	"10":  "Yes: money put into a health savings account or a traditional IRA until the filing deadline can raise it (see Plan).",
	"12e": "Yes: SerieX uses the larger of the standard deduction and itemizing. You can choose in Details, under Choices on the return.",
	"12f": "Yes: cash gifts to charities count here up to $1,000 ($2,000 on a joint return) when you don't itemize.",
	"16":  "Only through the lines above it.",
	"25a": "Not for this year's paychecks already paid. A new Form W-4 changes what the next paychecks withhold (see Plan).",
	"26":  "Yes: an estimated payment made by the last due date counts for this year (see Plan).",
	"8":   "For business income, yes: business costs paid by Dec 31 lower it. Other income counts in the year it is paid.",
	"9":   "Only through the income lines above it.",
	"11a": "Only through income and adjustments (lines 9 and 10).",
	"11b": "Only through income and adjustments (lines 9 and 10).",
	"14":  "Through the deductions that make it up (lines 12e to 13b).",
	"15":  "Only through income, adjustments and deductions.",
	"19":  "Not by a choice: it follows your dependents, their ages and your income.",
	"21":  "Through the credits that make it up; some follow choices, such as paying for child care or education (see Plan).",
	"23":  "Through what causes them, such as self-employment profit or investment income (see Plan).",
	"24":  "Only through the lines above it.",
	"24a": "Only through the lines above it.",
	"33":  "Yes, by paying: a new Form W-4 for the next paychecks, or an estimated payment by its due date (see Plan).",
	"34":  "Through the tax and the payments. You choose how to get it (check or direct deposit) and how much goes to next year's estimated tax (line 36).",
	"37":  "Through the tax and the payments. Paying by the due date avoids interest and penalties.",
}

// sources fills the sources of every amount a line or a box uses.
func (a *assembler) sources() {
	out := map[string]Source{}
	add := func(src, label string, cents int64) {
		if src == "" {
			return
		}
		if _, ok := out[src]; ok {
			return
		}
		if s, ok := a.work.Sources[src]; ok {
			out[src] = sourceOf(s)
			return
		}
		if strings.HasPrefix(src, "plan:") {
			// One key stands for every amount a move changes (a 401(k) move
			// changes W-2 boxes 1 and 2), so the source names the move and
			// carries no amount: each line's explanation input has its own.
			id := strings.TrimPrefix(src, "plan:")
			title := a.moveTitle(src)
			if title == "" {
				title = label
			}
			out[src] = Source{Src: src, Kind: "plan", Field: id, Label: title, Document: a.planName(), Family: FamilyOther, Strategy: id,
				Note: "This move changes several amounts; each line's explanation shows the amount it uses."}
			return
		}
		out[src] = Source{Src: src, Kind: "other", Label: label, Cents: cents, Family: FamilyOther}
	}
	for _, f := range append(append([]*calc.Form{}, a.calc.Forms...), a.calc.Unused...) {
		for _, ex := range f.Explain {
			for _, in := range ex.Inputs {
				add(in.Src, in.Label, in.Cents)
			}
		}
	}
	for src, s := range a.work.Sources {
		if _, ok := out[src]; !ok {
			out[src] = sourceOf(s)
		}
	}
	a.res.Sources = out
}

func (a *assembler) planName() string {
	if a.res.Plan != nil {
		return "Plan · " + a.res.Plan.Name
	}
	return "Plan"
}

func sourceOf(s workpaper.Source) Source {
	return Source{Src: s.Src, DocumentID: s.DocumentID, Kind: s.Kind, Section: s.Section, Topic: s.Topic, Field: s.Field, Box: s.Box,
		Label: s.Label, Document: s.Document, Form: s.Form, Issuer: s.Issuer, Owner: s.Owner, Cents: s.Cents, Family: familyOr(s.Family),
		Estimate: s.Estimate, WhatIf: s.WhatIf, Question: s.Question, Note: s.Note, Parts: append([]string(nil), s.Parts...)}
}

func familyOr(f string) string {
	if f == "" {
		return FamilyOther
	}
	return f
}

// boxes completes the workpaper's box destinations: whether each amount
// counts on the return, and why not.
func (a *assembler) boxes() {
	attached, unused := map[string]bool{}, map[string]bool{}
	for _, f := range a.calc.Forms {
		attached[f.ID] = true
	}
	for _, f := range a.calc.Unused {
		unused[f.ID] = true
	}
	// the workpaper reads which line each amount really reached from the
	// calculator's explanations; the trace also counts an amount that a line
	// adds up without naming it
	resolved := a.work.Resolve(a.calc)
	// cash gifts reach line 12f when the return doesn't itemize (final-ux
	// 3.5: "Cash $1,700 → line 12f, because you don't itemize")
	cash12f := a.graph.cashGiftSources()
	out := make([]BoxDestination, 0, len(a.work.Boxes))
	for i, b := range a.work.Boxes {
		d := BoxDestination{DocumentID: b.DocumentID, Field: b.Field, Box: b.Box, Label: b.Label, Cents: b.Cents, Src: b.Src,
			Form: b.Form, Line: b.Line, Adds: boxAdds(b), Why: b.Why, AlsoOn: []string{}}
		d.Tag = a.destinationTag(b)
		if cash12f[b.Src] && !attached["f1040sa"] {
			d.Form, d.Line, d.Tag = "f1040", "12f", "→ 12f"
		}
		var r workpaper.BoxDestination
		if i < len(resolved) {
			r = resolved[i]
			d.AlsoOn = append(d.AlsoOn, r.AlsoOn...)
		}
		switch {
		case b.Src != "" && (a.used[b.Src] || r.Used):
			d.Used, d.Why = true, ""
		case b.Src != "" && r.Why != "":
			d.Why = r.Why
		case b.Form == "":
			// an amount that informs a check or a later year: no destination
		case unused[b.Form] && !attached[b.Form]:
			d.Why = unusedReasonShort(b.Form, a)
		case !attached[b.Form]:
			d.Why = "not used: " + formTab(b.Form) + " isn't needed on this return"
		case d.Why == "":
			d.Why = "not used on this return"
		}
		out = append(out, d)
	}
	a.res.Boxes = out
}

// boxAdds is what an amount adds to its destination line: the amount, less
// for a cost, nothing when it only informs.
func boxAdds(b workpaper.BoxDestination) int64 {
	if b.Form == "" || b.Line == "" || b.Src == "" {
		return 0
	}
	if strings.HasSuffix(b.Field, "costBasis") || strings.HasSuffix(b.Field, "CostBasis") {
		return -b.Cents
	}
	return b.Cents
}

// parts expands a source that adds several amounts ("sum:...") into the
// amounts it is made of, so a trace lights each box.
func (a *assembler) parts(src string) []string {
	if src == "" {
		return nil
	}
	if p, ok := a.partsOf[src]; ok {
		return p
	}
	s, ok := a.work.Sources[src]
	var out []string
	if !ok || s.Kind != "sum" || len(s.Parts) == 0 {
		out = []string{src}
	} else {
		for _, p := range s.Parts {
			if ps, ok := a.work.Sources[p]; ok && ps.Kind == "sum" && len(ps.Parts) > 0 {
				out = append(out, ps.Parts...)
				continue
			}
			out = append(out, p)
		}
	}
	// callers only read it (and append to a copy: cap == len)
	out = out[:len(out):len(out)]
	a.partsOf[src] = out
	return out
}

// unusedReasons says why each figured form does not count (after the totals
// are known).
func (a *assembler) unusedReasons() {
	for i := range a.res.Unused {
		a.res.Unused[i].Reason = unusedReason(a.res.Unused[i].ID, a)
	}
}

// destinationTag is the "→ 3b" text of a box.
func (a *assembler) destinationTag(b workpaper.BoxDestination) string {
	if b.Path != "" {
		return b.Path
	}
	if b.Form == "" || b.Line == "" {
		if b.Why != "" {
			return b.Why
		}
		return ""
	}
	if b.Form == "f1040" {
		return "→ " + b.Line
	}
	info, _ := formInfo(b.Form)
	return "→ " + tabName(info.Title) + " " + b.Line
}

// personName is the first name of a person id.
func (a *assembler) personName(id string) string {
	p := a.run.Data.People
	switch id {
	case "taxpayer":
		if p.Taxpayer.FirstName != "" {
			return p.Taxpayer.FirstName
		}
		return "You"
	case "spouse":
		if p.Spouse != nil && p.Spouse.FirstName != "" {
			return p.Spouse.FirstName
		}
		return "Spouse"
	case "joint":
		return "Joint"
	}
	for _, d := range p.Dependents {
		if d.ID == id && d.FirstName != "" {
			return d.FirstName
		}
	}
	return id
}

// worksheets groups the worksheet lines ("ws.<id>.<line>") of every form.
func (a *assembler) worksheets() {
	type group struct {
		ws   *Worksheet
		keys []string
		f    *calc.Form
	}
	var groups []*group
	byID := map[string]*group{}
	for _, f := range a.calc.Forms {
		for k := range f.Lines {
			m := reWS.FindStringSubmatch(k)
			if m == nil {
				continue
			}
			id := m[1]
			gk := formRef(f) + ":" + id
			g := byID[gk]
			if g == nil {
				title, ok := worksheetTitles[id]
				if !ok {
					title = "Worksheet " + id
				}
				g = &group{ws: &Worksheet{ID: id, Form: f.ID, Title: title, Lines: []Line{}}, f: f}
				byID[gk] = g
				groups = append(groups, g)
			}
			g.keys = append(g.keys, k)
		}
	}
	out := []Worksheet{}
	for _, g := range groups {
		sort.Slice(g.keys, func(i, j int) bool { return naturalLess(g.keys[i], g.keys[j]) })
		prefix := formRef(g.f)
		for _, k := range g.keys {
			ref := prefix + ":" + k
			ex := a.explainOf(ref)
			ln := Line{Key: k, Ref: ref, Number: lineNumber(k), Label: ex.Label, Value: g.f.Lines[k]}
			ln.Trace = a.expand(a.leaves[ref])
			ln.Explain = a.explainView(ref, ex, ln.Value)
			ln.Explain.UsedOn = a.usedOnOf(ref)
			a.family(&ln, a.leaves[ref])
			if g.ws.Rule == "" {
				g.ws.Rule = ex.Ref
			}
			g.ws.Lines = append(g.ws.Lines, ln)
		}
		if a.run.Year >= 2026 && strings.Contains(g.ws.Rule, "latest published") {
			g.ws.Note = fmt.Sprintf("2025 worksheet with %d amounts; the IRS hasn't published the %d instructions (checked %s).",
				a.run.Year, a.run.Year, dateWords(checkedDate()))
		}
		out = append(out, *g.ws)
	}
	sort.SliceStable(out, func(i, j int) bool { return worksheetOrder(out[i].ID) < worksheetOrder(out[j].ID) })
	a.res.Worksheets = out
}

// worksheetTitles names the worksheets the calculator fills.
var worksheetTitles = map[string]string{
	"ssb":      "Social Security Benefits Worksheet",
	"ira":      "IRA Deduction Worksheet",
	"sli":      "Student Loan Interest Deduction Worksheet",
	"stddep":   "Standard Deduction Worksheet for Dependents",
	"qdcg":     "Qualified Dividends and Capital Gain Tax Worksheet",
	"sdtw":     "Schedule D Tax Worksheet",
	"r28":      "28% Rate Gain Worksheet",
	"u1250":    "Unrecaptured Section 1250 Gain Worksheet",
	"cloc":     "Capital Loss Carryover Worksheet",
	"itemized": "Itemized Deductions Limit Worksheet",
	"charity":  "Charitable Contributions Worksheet",
	"salt":     "State and Local Tax Deduction Worksheet",
	"mortgage": "Home Mortgage Interest Worksheet (Publication 936)",
	"mip":      "Mortgage Insurance Premiums Worksheet",
	"clwa":     "Credit Limit Worksheet A",
	"eiw":      "Earned Income Worksheet",
	"tax":      "Tax on taxable income",
	"std":      "Standard deduction",
	// the worksheets of the calculator's specialist forms
	"som":       "Simplified Method Worksheet (business use of your home)",
	"se":        "Schedule SE amounts",
	"sehi":      "Self-Employed Health Insurance Deduction Worksheet",
	"f7206":     "Self-employed health insurance deduction (Form 7206)",
	"serp":      "Deduction Worksheet for Self-Employed (Publication 560)",
	"8995aa":    "Specified service trades or businesses (Schedule A of Form 8995-A)",
	"8995ac":    "Loss netting and carryforward (Schedule C of Form 8995-A)",
	"exemption": "Exemption Worksheet (Form 6251)",
	"niit68":    "Lines 9 and 10 Section 68 Limitation Worksheet (Form 8960)",
	"590b":      "Publication 590-B Worksheet 1-1 (the taxable part of an IRA payout)",
	"ratio":     "Shares the credits and Form 8606 use",
	"wsa":       "Worksheet A, last year's care costs paid this year (Form 2441)",
	"clw":       "Credit Limit Worksheet (Form 2441)",
	"aqee":      "Adjusted Qualified Education Expenses Worksheet (Form 8863)",
	"eic":       "Earned income credit: qualifying children and investment income",
	"eics5":     "Earned income credit, Step 5: earned income",
	"eica":      "EIC Worksheet A",
	"eicb":      "EIC Worksheet B",
	"hsa":       "Health savings account room",
	"es":        "Estimated tax and the penalty for paying too little (Form 2210, Form 1040-ES)",
}

func worksheetOrder(id string) int {
	for i, w := range []string{"ssb", "ira", "sli", "stddep", "std", "salt", "mortgage", "mip", "charity", "itemized", "tax", "qdcg", "sdtw", "r28", "u1250", "cloc", "clwa", "eiw",
		"som", "se", "sehi", "f7206", "serp", "8995aa", "8995ac", "exemption", "niit68", "590b", "ratio", "wsa", "clw", "aqee", "eic", "eics5", "eica", "eicb", "hsa", "es"} {
		if w == id {
			return i
		}
	}
	return 100
}

// wasValues gives every line of a plan's what-if the value it has on your
// return, when that is different.
func (a *assembler) wasValues() {
	if a.run.Base == nil || a.run.Base.Calc == nil {
		return
	}
	baseLines := map[string]int64{}
	for _, f := range a.run.Base.Calc.Forms {
		p := formRef(f)
		for k, v := range f.Lines {
			baseLines[p+":"+k] = v
		}
	}
	mark := func(ln *Line) {
		old, ok := baseLines[ln.Ref]
		if !ok || old != ln.Value {
			was := old
			ln.Was = &was
			a.planMath(ln)
		}
	}
	for i := range a.res.Forms {
		for j := range a.res.Forms[i].Lines {
			mark(&a.res.Forms[i].Lines[j])
		}
	}
	for i := range a.res.Worksheets {
		for j := range a.res.Worksheets[i].Lines {
			mark(&a.res.Worksheets[i].Lines[j])
		}
	}
	a.emptiedLines()
}

// planMath writes a changed line's math in a plan with the strategies that
// changed it (final-ux 3.6): "214,880 − 14,500 (Put more into Harold's
// 401(k)) = 200,380". The plan's moves come in stack order, then its "what
// if" facts.
func (a *assembler) planMath(ln *Line) {
	if ln.Was == nil || a.res.Plan == nil {
		return
	}
	leaves := a.leaves[ln.Ref]
	var names []string
	for _, m := range a.res.Plan.Moves {
		if leaves["plan:"+m.ID] && m.Title != "" {
			names = append(names, m.Title)
		}
	}
	var facts []string
	for s := range leaves {
		if src, ok := a.work.Sources[s]; ok && src.WhatIf && src.Label != "" && !containsString(facts, src.Label) {
			facts = append(facts, src.Label)
		}
	}
	sort.Strings(facts)
	names = append(names, facts...)
	if len(names) == 0 {
		return
	}
	d, op := ln.Value-*ln.Was, "+"
	if d < 0 {
		d, op = -d, "−"
	}
	ln.Explain.Math = fmt.Sprintf("%s %s %s (%s) = %s", num(*ln.Was), op, num(d), joinWords(names), num(ln.Value))
}

// moveTitle is the title of the plan move a source key names ("plan:s1"),
// "" for any other source.
func (a *assembler) moveTitle(src string) string {
	id, ok := strings.CutPrefix(src, "plan:")
	if !ok || a.res.Plan == nil {
		return ""
	}
	for _, m := range a.res.Plan.Moves {
		if m.ID == id {
			return m.Title
		}
	}
	return ""
}

// emptiedLines adds, to each form of a plan's what-if, the lines your return
// has and the plan leaves empty (a refund that turns into an amount owed
// empties lines 34 and 35a), with value 0 and their old value, so the screen
// strikes them through instead of dropping them (final-ux 3.6).
func (a *assembler) emptiedLines() {
	base := a.run.Base.Result
	if base == nil {
		return
	}
	baseViews := map[string]*FormView{}
	for i := range base.Forms {
		f := &base.Forms[i]
		baseViews[viewRef(*f)] = f
	}
	for i := range a.res.Forms {
		v := &a.res.Forms[i]
		bv := baseViews[viewRef(*v)]
		if bv == nil {
			continue
		}
		have := map[string]bool{}
		for _, ln := range v.Lines {
			have[ln.Key] = true
		}
		added := false
		for _, old := range bv.Lines {
			if have[old.Key] || old.Value == 0 {
				continue
			}
			was := old.Value
			v.Lines = append(v.Lines, Line{Key: old.Key, Ref: old.Ref, Number: old.Number, Printed: old.Printed, Label: old.Label,
				Value: 0, Was: &was, Family: old.Family, Trace: []string{},
				Explain: Explain{Formula: fmt.Sprintf("Empty with this plan; on your return it is %s.", num(old.Value)), Rule: old.Explain.Rule,
					Inputs: []ExplainInput{}, UsedOn: []string{}}})
			added = true
		}
		if added {
			order := paperOrder(a.run.Year, v.ID)
			sort.SliceStable(v.Lines, func(x, y int) bool {
				px, okx := order[v.Lines[x].Key]
				py, oky := order[v.Lines[y].Key]
				switch {
				case okx && oky:
					return px < py
				case okx != oky:
					return okx
				}
				return naturalLess(v.Lines[x].Key, v.Lines[y].Key)
			})
			// the slice moved: point the index at the lines the plan has
			for j := range v.Lines {
				if have[v.Lines[j].Key] {
					a.lines[v.Lines[j].Ref] = &v.Lines[j]
				}
			}
		}
	}
}

// viewRef is the reference prefix of a form view ("f8949#1", "f1040sc@spouse").
func viewRef(v FormView) string {
	ref := v.ID
	if v.Copy > 0 {
		ref += "#" + strconv.Itoa(v.Copy)
	}
	if v.Owner != "" {
		ref += "@" + v.Owner
	}
	return ref
}

// paperOrder is the position of each line key on a form's paper.
func paperOrder(year int, form string) map[string]int {
	out := map[string]int{}
	if rev, _ := revisionFor(year, form); rev != nil {
		for i, f := range rev.Fields {
			out[f.Key] = i
		}
	}
	return out
}

// notes copies the calculator's notes.
func notes(ns []calc.Note) []Note {
	out := make([]Note, 0, len(ns))
	for _, n := range ns {
		out = append(out, Note{Kind: n.Kind, Form: n.Form, Line: n.Line, Message: n.Message})
	}
	return out
}

// countFindings counts the open findings by kind.
func countFindings(fs []Finding) FindingCounts {
	var c FindingCounts
	rank := map[string]int{"fix": 6, "waiting": 5, "check": 4, "notCovered": 3, "save": 2, "note": 1}
	worst := 0
	for _, f := range fs {
		if f.Decision != nil {
			switch f.Decision.Status {
			case "checked":
				c.Checked++
			case "dismissed":
				c.Dismissed++
			}
			continue
		}
		c.Open++
		if f.Blocks {
			c.Blocking++
		}
		switch f.Kind {
		case "fix":
			c.Fix++
		case "waiting":
			c.Waiting++
		case "check":
			c.Check++
		case "notCovered":
			c.NotCovered++
		case "save":
			c.Save++
		case "note":
			c.Note++
		}
		if r := rank[f.Kind]; r > worst {
			worst = r
			c.Worst = f.Kind
		}
	}
	switch {
	case c.Open == 0:
		c.Words = "No findings"
	case c.Open == 1:
		c.Words = "1 finding"
	default:
		c.Words = fmt.Sprintf("%d findings", c.Open)
	}
	worstWords := map[string]string{"fix": "to fix", "waiting": "waiting", "check": "to check", "notCovered": "not covered", "save": "to save", "note": "note"}
	if c.Worst != "" {
		n := map[string]int{"fix": c.Fix, "waiting": c.Waiting, "check": c.Check, "notCovered": c.NotCovered, "save": c.Save, "note": c.Note}[c.Worst]
		w := worstWords[c.Worst]
		if c.Worst == "note" && n > 1 {
			w = "notes"
		}
		c.Words += fmt.Sprintf(" · %d %s", n, w)
	}
	return c
}

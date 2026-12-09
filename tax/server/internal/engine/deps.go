package engine

import (
	"fmt"
	"regexp"
	"sort"
	"strings"
	"sync"

	"seriextax/internal/calc"
)

// The dependency graph of a return's lines. The calculator explains most
// lines with the lines and amounts they use. Some explanations say it only in
// words ("From Schedule C line 31.", "The smaller of line 12 or line 13.",
// "Box 5 of all Forms SSA-1099"), name a form without a line ("From Form
// 8995 or Form 8995-A."), or name a per-person form's line without its owner
// ("f1040sc:31" for "f1040sc@taxpayer:31"). The graph reads all of these, so
// every line traces down to the document boxes and answers it comes from
// (final-ux 4.1 rule 6), on form lines and worksheet lines alike.

// gnode is one line of a form or worksheet.
type gnode struct {
	ref   string // "f1040sc@taxpayer:31", "f1040:ws.ssb.18"
	f     *calc.Form
	fref  string // the form instance part of ref
	key   string
	value int64
	ex    calc.Explain
	deps  []string // the lines it uses
	srcs  []string // the amounts it uses directly (source keys)
	// implied is true when deps come only from the formula's words: the
	// calculator listed no inputs, so "Explain this line" lists these.
	implied bool
}

type lineGraph struct {
	a      *assembler
	nodes  map[string]*gnode
	byForm map[string][]*calc.Form // form id -> its instances, attached and unused
}

// newLineGraph links every line of the attached and the unused forms. A form
// line is linked from the explanation it shows (withImplied: "Line 33 less
// the total tax." lists lines 33 and 24c), so its trace, "Also used on" and
// "Explain this line" agree.
func newLineGraph(a *assembler) *lineGraph {
	g := &lineGraph{a: a, nodes: map[string]*gnode{}, byForm: map[string][]*calc.Form{}}
	for _, f := range append(append([]*calc.Form{}, a.calc.Forms...), a.calc.Unused...) {
		g.byForm[f.ID] = append(g.byForm[f.ID], f)
		p := formRef(f)
		for k, v := range f.Lines {
			ref := p + ":" + k
			ex, shown := a.explain[ref]
			if !shown {
				ex = f.Explain[k]
			}
			g.nodes[ref] = &gnode{ref: ref, f: f, fref: p, key: k, value: v, ex: ex}
		}
	}
	for _, n := range g.nodes {
		g.link(n)
	}
	g.linkBoxes()
	g.linkCashGifts()
	for _, n := range g.nodes {
		n.deps = uniqueStrings(n.deps, n.ref)
		n.srcs = uniqueStrings(n.srcs, "")
	}
	return g
}

// link reads the lines and amounts a line uses from its explanation.
func (g *lineGraph) link(n *gnode) {
	var lumps []calc.ExplainInput
	listed := false
	for _, in := range n.ex.Inputs {
		// an amount shown only to compare ("Itemized deductions for
		// comparison") does not feed the line
		if strings.Contains(strings.ToLower(in.Label), "for comparison") {
			continue
		}
		if in.Src != "" {
			n.srcs = append(n.srcs, in.Src)
			listed = true
		}
		if in.Line != "" {
			n.deps = append(n.deps, g.resolve(in.Line, n)...)
			listed = true
		}
		if in.Src == "" && in.Line == "" && in.Cents != 0 {
			lumps = append(lumps, in)
		}
	}
	toks := formulaTokens(formulaOf(n.key, n.ex))
	fromWords := g.fromFormula(n, toks)
	fromWords = uniqueStrings(fromWords, n.ref) // "Worksheet line 13." on line 13 itself
	if len(fromWords) > 0 {
		n.deps = append(n.deps, fromWords...)
		if len(n.ex.Inputs) == 0 {
			n.implied = true
		}
	}
	for _, t := range toks {
		if t.kind == tokBox {
			n.srcs = append(n.srcs, g.boxSources(t.doc, t.box)...)
		}
	}
	g.estimatedTaxUses(n)
	if len(n.deps) > 0 || len(n.srcs) > 0 || n.value == 0 {
		return
	}
	// Lines whose explanation names nothing, by what the IRS worksheet or
	// form says they use.
	switch {
	case strings.HasPrefix(n.key, "ws.charity.") && !strings.HasSuffix(n.key, ".floor"):
		// the charitable contribution limits work on this year's gifts
		n.deps = append(n.deps, g.items("", "", "11", n)...)
		n.deps = append(n.deps, g.items("", "", "12", n)...)
	case n.key == "ws.qdcg.22":
		// "Tax Table or Tax Computation Worksheet on the ordinary income" (line 5)
		n.deps = append(n.deps, g.items("", "ws.qdcg.", "5", n)...)
	case strings.HasPrefix(n.key, "ws.tax."):
		n.deps = append(n.deps, g.resolve("f1040:15", n)...)
	case n.f.ID == "f1040sd" && reSDColumn.MatchString(n.key):
		n.srcs = append(n.srcs, g.columnSources(n)...)
	}
	if len(n.deps) > 0 || len(n.srcs) > 0 {
		return
	}
	// Nothing named a line: a form or worksheet named without a line ("From
	// Form 8959.", "From the earned income credit worksheets.") gives the
	// line of it that carries the same amount.
	for _, t := range toks {
		switch t.kind {
		case tokForm:
			n.deps = append(n.deps, g.sameAmountOnForm(t.form, n)...)
		case tokSheet:
			n.deps = append(n.deps, g.sameAmountOnSheet(t.sheet, n)...)
		}
	}
	if len(n.deps) > 0 {
		n.implied = len(n.ex.Inputs) == 0
		return
	}
	// Amounts the calculator added up without naming them: the line of the
	// same form that carries the same amount.
	if !listed {
		for _, in := range lumps {
			if r := g.sameAmountLine(n, roundDollars(in.Cents)); r != "" {
				n.deps = append(n.deps, r)
			}
		}
	}
}

// estimatedTaxUses links the estimated tax lines (the Form 2210 worksheet
// lines on Form 1040, and Form 1040-ES) to what they use. Their formulas name
// Form 2210's lines, which the return has only when a penalty is figured, or
// say it only in words ("The safe amount less withholding and estimated
// payments, when positive.").
func (g *lineGraph) estimatedTaxUses(n *gnode) {
	sheet := func(keys ...string) {
		for _, k := range keys {
			n.deps = append(n.deps, g.sheetLine(k, n)...)
		}
	}
	f1040 := func(keys ...string) {
		for _, k := range keys {
			n.deps = append(n.deps, g.onForm("f1040", k, nil)...)
		}
	}
	src := func(srcs ...string) {
		for _, s := range srcs {
			if s != "" {
				n.srcs = append(n.srcs, s)
			}
		}
	}
	y26 := g.a.y26()
	pf := g.a.run.Input.PaymentForms
	k := n.key
	switch {
	case k == "ws.es.tax":
		// Form 2210 lines 1 to 4: the tax after credits and the other taxes
		// the rules count, less the refundable credits
		f1040("22", "23", refundableKey(y26))
	case k == "ws.es.required":
		// 90% of this year's tax or 100% (110%) of last year's
		sheet("ws.es.tax")
		if pf.Prior != nil {
			src(pf.Prior.Tax.Src, pf.Prior.AGI.Src)
		}
	case k == "ws.es.short", k == "ws.es.penalty", strings.HasPrefix(k, "ws.es.voucher."):
		sheet("ws.es.required", "ws.es.withheld", "ws.es.estimated")
	case k == "ws.es.next.base":
		// this year's total tax, less what the rules leave out
		f1040(g.a.totalTaxKey())
	case k == "ws.es.next.required":
		sheet("ws.es.next.base")
		f1040("11a", "11") // 110% when adjusted gross income is over the limit
	case k == "ws.es.next.withheld":
		if a := pf.Estimated.NextYearWithholding; a != nil {
			src(a.Src)
		}
	case k == "ws.es.next.topay", strings.HasPrefix(k, "ws.es.next.voucher."):
		sheet("ws.es.next.required", "ws.es.next.withheld")
	case n.f.ID == "f1040es":
		g.formESUses(n)
	}
}

// formESUses links the Form 1040-ES lines whose words name no line: the
// deductions taken from Form 1040, and the record of payments.
func (g *lineGraph) formESUses(n *gnode) {
	y26 := g.a.y26()
	own := func(keys ...string) {
		for _, k := range keys {
			if r := n.fref + ":" + k; g.nodes[r] != nil {
				n.deps = append(n.deps, r)
			}
		}
	}
	f1040 := func(key string) { n.deps = append(n.deps, g.onForm("f1040", key, nil)...) }
	k := n.key
	switch {
	case k == "2a" && !y26:
		f1040("13b") // the 2025 worksheet adds the Schedule 1-A deductions
	case k == "2b" && y26:
		f1040("13b") // qualified business income deduction
	case k == "2b":
		f1040("13a")
	case k == "2c" && y26:
		f1040("13a") // Schedule 1-A deductions
	case strings.HasPrefix(k, "record.row") && strings.HasSuffix(k, ".d"):
		g.paymentsInPeriod(n, k)
	case strings.HasPrefix(k, "record.row") && strings.HasSuffix(k, ".f"):
		row := strings.TrimSuffix(k, "f")
		own(row+"d", row+"e")
	case k == "record.total.d", k == "record.total.e":
		col := k[len(k)-1:]
		for i := 1; i <= 4; i++ {
			own(fmt.Sprintf("record.row%d.%s", i, col))
		}
	case k == "record.total.f":
		own("record.total.d", "record.total.e")
	}
}

// paymentsInPeriod links a row of the Record of Estimated Tax Payments to
// the estimated payments made in its period (after the earlier due date, up
// to its own).
func (g *lineGraph) paymentsInPeriod(n *gnode, key string) {
	var row int
	if _, err := fmt.Sscanf(key, "record.row%d.d", &row); err != nil || row < 1 || row > 4 {
		return
	}
	f := g.a.f1040
	if f == nil {
		return
	}
	due := func(i int) string { return f.Text[fmt.Sprintf("ws.es.due.%d", i)] }
	to := due(row)
	from := ""
	if row > 1 {
		from = due(row - 1)
	}
	if to == "" {
		return
	}
	for _, p := range g.a.run.Input.PaymentForms.Estimated.Payments {
		// dates are YYYY-MM-DD, so they compare as text
		if p.Amount.Src != "" && p.Date <= to && (from == "" || p.Date > from) {
			n.srcs = append(n.srcs, p.Amount.Src)
		}
	}
}

// linkBoxes adds the document boxes and answers the workpaper sends to a
// line, even when the calculator adds them up without naming them.
func (g *lineGraph) linkBoxes() {
	for _, b := range g.a.work.Boxes {
		if b.Src == "" || b.Form == "" || b.Line == "" {
			continue
		}
		refs := g.resolve(b.Form+":"+b.Line, nil)
		if len(refs) > 1 && b.Owner != "" {
			// a per-person form: the box belongs to its owner's copy
			var own []string
			for _, r := range refs {
				if g.nodes[r].f.Owner == b.Owner {
					own = append(own, r)
				}
			}
			if len(own) > 0 {
				refs = own
			}
		}
		for _, r := range refs {
			g.nodes[r].srcs = append(g.nodes[r].srcs, b.Src)
		}
	}
}

// linkCashGifts gives line 12f (2026, cash gifts for people who don't
// itemize) the gifts it counts: the cash gifts, less the ones to donor-advised
// funds and supporting organizations.
func (g *lineGraph) linkCashGifts() {
	n := g.nodes["f1040:12f"]
	if n == nil || n.value == 0 {
		return
	}
	ch := g.a.run.Input.Itemized.Charity
	not := map[string]bool{}
	for _, p := range g.a.parts(ch.NotForLine12f.Src) {
		not[p] = true
	}
	for _, p := range g.a.parts(ch.Cash50.Src) {
		if !not[p] {
			n.srcs = append(n.srcs, p)
		}
	}
}

// cashGiftSources are the gifts line 12f counts (empty when the line is).
func (g *lineGraph) cashGiftSources() map[string]bool {
	out := map[string]bool{}
	if n := g.nodes["f1040:12f"]; n != nil && n.value != 0 {
		for _, s := range n.srcs {
			out[s] = true
		}
	}
	return out
}

// resolve finds the lines a reference names: the exact line, or the same line
// on every instance of the form (per-person forms and later copies),
// preferring the instance the reference is used from.
func (g *lineGraph) resolve(ref string, from *gnode) []string {
	if _, ok := g.nodes[ref]; ok {
		return []string{ref}
	}
	i := strings.Index(ref, ":")
	if i < 0 {
		return nil
	}
	form := ref[:i]
	if j := strings.IndexAny(form, "#@"); j >= 0 {
		form = form[:j]
	}
	return g.onForm(form, ref[i+1:], from)
}

// onForm returns the refs of a line key on a form: on the instance the line
// is used from when it is the same form, else on every instance. A 2025 line
// number in words on a 2026 form ("line 11") falls back to its "a" line.
func (g *lineGraph) onForm(form, key string, from *gnode) []string {
	try := func(key string) []string {
		if from != nil && from.f.ID == form {
			if r := from.fref + ":" + key; g.nodes[r] != nil {
				return []string{r}
			}
		}
		var out []string
		for _, f := range g.byForm[form] {
			if r := formRef(f) + ":" + key; g.nodes[r] != nil {
				out = append(out, r)
			}
		}
		return out
	}
	if out := try(key); len(out) > 0 {
		return out
	}
	if reDigits.MatchString(key) {
		return try(key + "a")
	}
	return nil
}

var reDigits = regexp.MustCompile(`^\d+$`)

// fromFormula resolves the line lists of a formula. An unqualified "line 12"
// means the line's own worksheet; else the form or worksheet the formula
// named last before it, or the line's own form when it named none.
func (g *lineGraph) fromFormula(n *gnode, toks []ftoken) []string {
	var out []string
	ctxForm, ctxSheet := "", ""
	sheetPrefix := ""
	if strings.HasPrefix(n.key, "ws.") {
		sheetPrefix = n.key[:strings.LastIndex(n.key, ".")+1]
	}
	for _, t := range toks {
		switch t.kind {
		case tokForm:
			ctxForm, ctxSheet = t.form, ""
			continue
		case tokSheet:
			ctxSheet, ctxForm = t.sheet, ""
			continue
		case tokTotal:
			// "the total tax": Form 1040 line 24c (2025: line 24)
			refs := g.onForm("f1040", "24c", nil)
			if len(refs) == 0 {
				refs = g.onForm("f1040", "24", nil)
			}
			out = append(out, refs...)
			continue
		case tokLines:
		default:
			continue
		}
		for _, item := range t.items {
			var refs []string
			switch {
			case t.form != "":
				refs = g.items(t.form, "", item, n)
			case t.sheet != "":
				refs = g.items("", "ws."+t.sheet+".", item, n)
			default:
				// After a form or worksheet is named, "line 21" belongs to it
				// ("Schedule D line 16 if a gain, line 21 if a loss"), even
				// when it has no amount there.
				if sheetPrefix != "" {
					refs = g.items("", sheetPrefix, item, n)
				}
				switch {
				case len(refs) > 0:
				case ctxSheet != "":
					refs = g.items("", "ws."+ctxSheet+".", item, n)
				case ctxForm != "":
					refs = g.items(ctxForm, "", item, n)
				default:
					refs = g.items("", "", item, n)
				}
			}
			out = append(out, refs...)
		}
		if t.form != "" {
			ctxForm, ctxSheet = t.form, ""
		}
		if t.sheet != "" {
			ctxSheet, ctxForm = t.sheet, ""
		}
	}
	return out
}

// items resolves one item of a line list ("12", or a range "1b..3") on a
// form (form id, "" for the line's own form instance), or on a worksheet
// (prefix "ws.ssb.").
func (g *lineGraph) items(form, prefix, item string, n *gnode) []string {
	from, to, isRange := strings.Cut(item, "..")
	if !isRange {
		if prefix != "" {
			return g.sheetLine(prefix+item, n)
		}
		if form == "" {
			if r := n.fref + ":" + item; g.nodes[r] != nil {
				return []string{r}
			}
			if reDigits.MatchString(item) {
				if r := n.fref + ":" + item + "a"; g.nodes[r] != nil {
					return []string{r}
				}
			}
			return g.rowAmounts(n.f, item)
		}
		return g.onForm(form, item, n)
	}
	// a range: every numbered line from..to that has an amount
	var fs []*calc.Form
	switch {
	case prefix != "":
		fs = g.formsWithKeyPrefix(prefix)
		for _, f := range fs {
			if f == n.f {
				fs = []*calc.Form{n.f}
				break
			}
		}
	case form == "" || form == n.f.ID:
		fs = []*calc.Form{n.f}
	default:
		fs = g.byForm[form]
	}
	var out []string
	for _, f := range fs {
		p := formRef(f)
		for k := range f.Lines {
			rest, ok := strings.CutPrefix(k, prefix)
			if !ok || !reNumbered.MatchString(rest) {
				continue
			}
			if (rest == from || naturalLess(from, rest)) && (rest == to || naturalLess(rest, to)) {
				out = append(out, p+":"+k)
			}
		}
	}
	sort.Strings(out)
	return out
}

var reSDColumn = regexp.MustCompile(`^(\d+[ab])\.([de])$`)

// columnSources are the sales behind a Schedule D total of proceeds (column
// d) or cost (column e): the parts of the same row's gain (column h) that
// are proceeds or cost.
func (g *lineGraph) columnSources(n *gnode) []string {
	m := reSDColumn.FindStringSubmatch(n.key)
	h := g.nodes[n.fref+":"+m[1]+".h"]
	if h == nil {
		return nil
	}
	want := "proceeds"
	if m[2] == "e" {
		want = "costbasis"
	}
	var out []string
	for _, in := range h.ex.Inputs {
		for _, p := range g.a.parts(in.Src) {
			if src, ok := g.a.work.Sources[p]; ok && strings.HasSuffix(strings.ToLower(src.Field), want) {
				out = append(out, p)
			}
		}
	}
	return out
}

// rowAmounts are the amounts of a line made of rows ("Add the amounts on
// line 1" of Schedule B: "1.row1.amount", "1.row2.amount"...).
func (g *lineGraph) rowAmounts(f *calc.Form, line string) []string {
	var out []string
	p := formRef(f)
	for k := range f.Lines {
		if strings.HasPrefix(k, line+".row") && strings.HasSuffix(k, ".amount") {
			out = append(out, p+":"+k)
		}
	}
	sort.Slice(out, func(i, j int) bool { return naturalLess(out[i], out[j]) })
	return out
}

// sheetLine finds a worksheet line: on the line's own form first, else on
// any form that has it.
func (g *lineGraph) sheetLine(key string, n *gnode) []string {
	if r := n.fref + ":" + key; g.nodes[r] != nil {
		return []string{r}
	}
	var out []string
	for _, f := range g.formsWithKeyPrefix(key) {
		if _, ok := f.Lines[key]; ok {
			out = append(out, formRef(f)+":"+key)
		}
	}
	return out
}

func (g *lineGraph) formsWithKeyPrefix(prefix string) []*calc.Form {
	var out []*calc.Form
	for _, fs := range g.byForm {
		for _, f := range fs {
			for k := range f.Lines {
				if strings.HasPrefix(k, prefix) {
					out = append(out, f)
					break
				}
			}
		}
	}
	sort.Slice(out, func(i, j int) bool { return formRef(out[i]) < formRef(out[j]) })
	return out
}

// sameAmountOnForm is the line of a form named without a line ("From Form
// 8959.") that carries the line's amount: the last such line in paper order,
// on every instance (added up across instances). When none does, every line
// of the form with an amount.
func (g *lineGraph) sameAmountOnForm(form string, n *gnode) []string {
	fs := g.byForm[form]
	if len(fs) == 0 {
		return nil
	}
	sums := map[string]int64{}
	for _, f := range fs {
		for k, v := range f.Lines {
			if !strings.HasPrefix(k, "ws.") {
				sums[k] += v
			}
		}
	}
	var keys []string
	for k, v := range sums {
		if v == n.value && !(f0(fs).ID == n.f.ID && k == n.key) {
			keys = append(keys, k)
		}
	}
	if len(keys) > 0 {
		sort.Slice(keys, func(i, j int) bool { return naturalLess(keys[i], keys[j]) })
		return g.onForm(form, keys[len(keys)-1], nil)
	}
	var out []string
	for _, f := range fs {
		for k, v := range f.Lines {
			if v != 0 && !strings.HasPrefix(k, "ws.") {
				out = append(out, formRef(f)+":"+k)
			}
		}
	}
	sort.Strings(out)
	return out
}

func f0(fs []*calc.Form) *calc.Form { return fs[0] }

// sameAmountOnSheet is the last line of a worksheet (an id, or a prefix
// ending in "*") that carries the line's amount.
func (g *lineGraph) sameAmountOnSheet(sheet string, n *gnode) []string {
	prefix := "ws." + sheet + "."
	if strings.HasSuffix(sheet, "*") {
		prefix = "ws." + strings.TrimSuffix(sheet, "*")
	}
	var refs []string
	for r, m := range g.nodes {
		if m != n && m.value == n.value && strings.HasPrefix(m.key, prefix) {
			refs = append(refs, r)
		}
	}
	if len(refs) == 0 {
		return nil
	}
	sort.Slice(refs, func(i, j int) bool { return naturalLess(refs[i], refs[j]) })
	return refs[len(refs)-1:]
}

// sameAmountLine is a line of the same form instance with a given amount.
func (g *lineGraph) sameAmountLine(n *gnode, dollars int64) string {
	if dollars == 0 {
		return ""
	}
	var keys []string
	for k, v := range n.f.Lines {
		if v == dollars && k != n.key && !strings.HasPrefix(k, "ws.") {
			keys = append(keys, k)
		}
	}
	if len(keys) == 0 {
		return ""
	}
	sort.Slice(keys, func(i, j int) bool { return naturalLess(keys[i], keys[j]) })
	return n.fref + ":" + keys[len(keys)-1]
}

// boxSources are the amounts of one box of a kind of document ("box 5 of
// all Forms SSA-1099"), the parts of brokerage statements included.
func (g *lineGraph) boxSources(kind, box string) []string {
	var out []string
	for src, s := range g.a.work.Sources {
		if partKind(s.Kind, s.Field) == kind && strings.EqualFold(s.Box, box) {
			out = append(out, src)
		}
	}
	sort.Strings(out)
	return out
}

// edges are the lines a line uses that have an amount: a line with no
// amount adds nothing to the lines that use it.
func (g *lineGraph) edges(n *gnode) []string {
	out := make([]string, 0, len(n.deps))
	for _, d := range n.deps {
		if dn := g.nodes[d]; dn != nil && dn.value != 0 {
			out = append(out, d)
		}
	}
	return out
}

// leaves returns, for every line, the amounts that feed it through the
// lines it uses. Lines that use each other (a loop in the explanations)
// share their amounts: the graph is split into strongly connected parts
// (Tarjan), so a loop never cuts a trace short. The sets are shared between
// lines: callers only read them.
func (g *lineGraph) leaves() map[string]map[string]bool {
	refs := make([]string, 0, len(g.nodes))
	for r := range g.nodes {
		refs = append(refs, r)
	}
	sort.Strings(refs)
	index, low := map[string]int{}, map[string]int{}
	onStack := map[string]bool{}
	comp := map[string]int{}
	var stack []string
	var comps [][]string
	var strong func(v string)
	strong = func(v string) {
		index[v], low[v] = len(index), len(index)
		stack = append(stack, v)
		onStack[v] = true
		for _, w := range g.edges(g.nodes[v]) {
			if _, seen := index[w]; !seen {
				strong(w)
				low[v] = min(low[v], low[w])
			} else if onStack[w] {
				low[v] = min(low[v], index[w])
			}
		}
		if low[v] != index[v] {
			return
		}
		var members []string
		for {
			w := stack[len(stack)-1]
			stack = stack[:len(stack)-1]
			onStack[w] = false
			comp[w] = len(comps)
			members = append(members, w)
			if w == v {
				break
			}
		}
		comps = append(comps, members)
	}
	for _, r := range refs {
		if _, seen := index[r]; !seen {
			strong(r)
		}
	}
	// Tarjan completes a part after every part it reaches, so the parts a
	// part uses are done before it.
	sets := make([]map[string]bool, len(comps))
	for id, members := range comps {
		set := map[string]bool{}
		for _, v := range members {
			for _, s := range g.nodes[v].srcs {
				set[s] = true
			}
			for _, w := range g.edges(g.nodes[v]) {
				if c := comp[w]; c != id {
					for s := range sets[c] {
						set[s] = true
					}
				}
			}
		}
		sets[id] = set
	}
	out := make(map[string]map[string]bool, len(g.nodes))
	for v, id := range comp {
		out[v] = sets[id]
	}
	return out
}

// uniqueStrings drops duplicates and one value to skip, keeping the order.
func uniqueStrings(in []string, skip string) []string {
	if len(in) == 0 {
		return in
	}
	seen := map[string]bool{skip: true}
	out := in[:0]
	for _, s := range in {
		if !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	return out
}

// ---------------------------------------------------------------------------
// Formula words

const (
	tokLines = iota // a list of lines: "lines 11 through 23 and 25"
	tokForm         // a form name: "Form 8995", "Schedule SE"
	tokSheet        // a worksheet name: "Social Security Benefits Worksheet"
	tokBox          // a document box: "box 5 of all Forms SSA-1099"
	tokTotal        // "the total tax": Form 1040's total tax line
)

// reTotalTax finds "the total tax" in a formula ("Line 33 less the total
// tax.", "The total tax less line 33.").
var reTotalTax = regexp.MustCompile(`(?i)\bthe total tax\b`)

// ftoken is one reference in a formula, in the order it is written.
type ftoken struct {
	kind  int
	pos   int
	form  string   // tokForm, or the form a tokLines names first ("Schedule C line 31")
	sheet string   // tokSheet, or the worksheet a tokLines names after ("line 18 of the ... Worksheet")
	items []string // tokLines: keys, and ranges written "from..to"
	box   string   // tokBox: the printed box number
	doc   string   // tokBox: the document kind
}

const lineKeyPat = `\d+[a-z]?`

var (
	formNamePat = `form \d{4}(?:-[a-z]{1,3})?|schedule (?:\d+-a|\d{4}|\d|[a-z]{1,3})`
	reLineList  = regexp.MustCompile(`(?i)\b(?:(` + formNamePat + `)\s+)?lines?\s+(` + lineKeyPat +
		`(?:\s*(?:,\s*and|,\s*or|,|and|or|through|to|-|–)\s*` + lineKeyPat + `\b)*)`)
	reFormName = regexp.MustCompile(`(?i)\b(` + formNamePat + `)\b`)
	reDocBox   = regexp.MustCompile(`(?i)\bbox(?:es)?\s+(\d+[a-z]?)\s+of\s+(?:all\s+|every\s+|each\s+|the\s+)?(?:forms?\s+)?` +
		`(w-2g|w-2|ssa-1099|rrb-1099|1099-[a-z]{1,3}|1098-[a-z]{1,3}|1098|5498-sa)\b`)
	reListSep  = regexp.MustCompile(`(?i)\s*(?:,\s*and|,\s*or|,|\band\b|\bor\b)\s*`)
	reRangeSep = regexp.MustCompile(`(?i)\s*(?:through|to|-|–)\s*`)
)

// sheetNames maps worksheet names, as formulas write them, to worksheet ids
// ("eic*": every worksheet whose id starts with "eic").
var sheetNames = []struct{ phrase, id string }{
	{"social security benefits worksheet", "ssb"},
	{"qualified dividends and capital gain tax worksheet", "qdcg"},
	{"schedule d tax worksheet", "sdtw"},
	{"28% rate gain worksheet", "r28"},
	{"unrecaptured section 1250 gain worksheet", "u1250"},
	{"capital loss carryover worksheet", "cloc"},
	{"credit limit worksheet a", "clwa"},
	{"earned income credit worksheet", "eic*"},
	{"earned income worksheet", "eiw"},
	{"ira deduction worksheet", "ira"},
	{"student loan interest deduction worksheet", "sli"},
	{"standard deduction worksheet for dependents", "stddep"},
	{"tax computation worksheet", "tax"},
	{"charitable contribution limitation worksheet", "charity"},
	{"exemption worksheet", "exemption"},
	{"simplified method worksheet", "som"},
	{"self-employed health insurance deduction worksheet", "sehi"},
	{"deduction worksheet for self-employed", "serp"},
}

// docKinds maps the form names of documents to document kinds.
var docKinds = map[string]string{
	"w-2": "w2", "w-2g": "w2g", "ssa-1099": "ssa1099", "rrb-1099": "rrb1099", "1099-int": "1099int", "1099-div": "1099div",
	"1099-b": "1099b", "1099-r": "1099r", "1099-nec": "1099nec", "1099-misc": "1099misc", "1099-g": "1099g", "1099-k": "1099k",
	"1099-da": "1099da", "1099-oid": "1099oid", "1099-sa": "1099sa", "1098": "1098", "1098-t": "1098t", "1098-e": "1098e",
	"1098-vli": "1098vli", "5498-sa": "5498sa",
}

// formIDs maps form names, lower case ("schedule se"), to form ids.
var formIDs = sync.OnceValue(func() map[string]string {
	m := map[string]string{"schedule eic": "f1040sei"}
	for _, info := range knownForms() {
		m[strings.ToLower(tabName(info.Title))] = info.ID
	}
	return m
})

var tokenCache sync.Map // formula -> []ftoken

// formulaTokens reads the references of a formula, in the order written
// (cached: formulas repeat across runs).
func formulaTokens(formula string) []ftoken {
	if formula == "" {
		return nil
	}
	if v, ok := tokenCache.Load(formula); ok {
		return v.([]ftoken)
	}
	key := formula
	// "...; it goes on Schedule 2 line 4." names where the line goes, not
	// what it uses
	if i := strings.Index(strings.ToLower(formula), "it goes on"); i >= 0 {
		formula = formula[:i]
	}
	var toks []ftoken
	lower := strings.ToLower(formula)
	covered := make([]bool, len(formula))
	for _, m := range reLineList.FindAllStringSubmatchIndex(formula, -1) {
		t := ftoken{kind: tokLines, pos: m[0]}
		if m[2] >= 0 {
			t.form = formIDs()[strings.ToLower(formula[m[2]:m[3]])]
			if t.form == "" {
				continue // a form this version doesn't know
			}
		}
		for _, item := range reListSep.Split(formula[m[4]:m[5]], -1) {
			if item == "" {
				continue
			}
			if parts := reRangeSep.Split(item, 2); len(parts) == 2 {
				t.items = append(t.items, strings.ToLower(parts[0])+".."+strings.ToLower(parts[1]))
				continue
			}
			t.items = append(t.items, strings.ToLower(item))
		}
		// "line 18 of the Social Security Benefits Worksheet"
		after := lower[m[1]:]
		if strings.HasPrefix(after, " of the ") {
			for _, s := range sheetNames {
				if strings.HasPrefix(after[len(" of the "):], s.phrase) && !strings.HasSuffix(s.id, "*") {
					t.sheet = s.id
				}
			}
		}
		for i := m[0]; i < m[1]; i++ {
			covered[i] = true
		}
		toks = append(toks, t)
	}
	for _, m := range reFormName.FindAllStringSubmatchIndex(formula, -1) {
		if covered[m[0]] {
			continue
		}
		if id := formIDs()[strings.ToLower(formula[m[2]:m[3]])]; id != "" {
			toks = append(toks, ftoken{kind: tokForm, pos: m[0], form: id})
		}
	}
	for _, s := range sheetNames {
		for from := 0; ; {
			i := strings.Index(lower[from:], s.phrase)
			if i < 0 {
				break
			}
			toks = append(toks, ftoken{kind: tokSheet, pos: from + i, sheet: s.id})
			from += i + len(s.phrase)
		}
	}
	for _, m := range reDocBox.FindAllStringSubmatchIndex(formula, -1) {
		if kind := docKinds[strings.ToLower(formula[m[4]:m[5]])]; kind != "" {
			toks = append(toks, ftoken{kind: tokBox, pos: m[0], box: strings.ToLower(formula[m[2]:m[3]]), doc: kind})
		}
	}
	for _, m := range reTotalTax.FindAllStringIndex(formula, -1) {
		toks = append(toks, ftoken{kind: tokTotal, pos: m[0]})
	}
	sort.SliceStable(toks, func(i, j int) bool { return toks[i].pos < toks[j].pos })
	tokenCache.Store(key, toks)
	return toks
}

// formulaOf is a line's formula in words: the calculator's, or the IRS
// worksheet's own words where the calculator gives none.
func formulaOf(key string, ex calc.Explain) string {
	if ex.Formula == "" && len(ex.Inputs) == 0 {
		if f, ok := sheetFormulas[key]; ok {
			return f
		}
		// worksheet lines often say it in their label ("Smaller of line 1
		// or line 6")
		return ex.Label
	}
	return ex.Formula
}

// sheetFormulas are the words of worksheet lines the calculator fills
// without a formula (2025 Instructions for Form 1040, Qualified Dividends
// and Capital Gain Tax Worksheet—Line 16).
var sheetFormulas = map[string]string{
	"ws.qdcg.1":  "Form 1040 line 15.",
	"ws.qdcg.2":  "Form 1040 line 3a.",
	"ws.qdcg.4":  "Add lines 2 and 3.",
	"ws.qdcg.5":  "Line 1 less line 4; if zero or less, 0.",
	"ws.qdcg.7":  "The smaller of line 1 or line 6.",
	"ws.qdcg.8":  "The smaller of line 5 or line 7.",
	"ws.qdcg.9":  "Line 7 less line 8. This amount is taxed at 0%.",
	"ws.qdcg.10": "The smaller of line 1 or line 4.",
	"ws.qdcg.11": "The amount from line 9.",
	"ws.qdcg.12": "Line 10 less line 11.",
	"ws.qdcg.14": "The smaller of line 1 or line 13.",
	"ws.qdcg.15": "Add lines 5 and 9.",
	"ws.qdcg.16": "Line 14 less line 15; if zero or less, 0.",
	"ws.qdcg.17": "The smaller of line 12 or line 16.",
	"ws.qdcg.18": "Line 17 times 15%.",
	"ws.qdcg.19": "Add lines 9 and 17.",
	"ws.qdcg.20": "Line 10 less line 19.",
	"ws.qdcg.21": "Line 20 times 20%.",
	"ws.qdcg.23": "Add lines 18, 21 and 22.",
	"ws.qdcg.25": "The smaller of line 23 or line 24.",
}

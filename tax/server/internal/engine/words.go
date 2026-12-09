package engine

import (
	"fmt"
	"math"
	"sort"
	"strings"
	"time"

	"seriextax/internal/calc"
	"seriextax/internal/model"
	"seriextax/internal/workpaper"
)

// line returns a Form 1040 line in whole dollars (0 when absent).
func (a *assembler) line(key string) int64 {
	if a.f1040 == nil {
		return 0
	}
	return a.f1040.Lines[key]
}

// formLine returns a line of the first instance of a form.
func (a *assembler) formLine(form, key string) int64 {
	if f := a.calc.Form(form); f != nil {
		return f.Lines[key]
	}
	return 0
}

func (a *assembler) y26() bool { return a.run.Year >= 2026 }

// totalTaxKey is the line the plain summary calls "Total tax".
func (a *assembler) totalTaxKey() string {
	if a.y26() {
		return "24a"
	}
	return "24"
}

// totals builds the numbers at a glance.
func (a *assembler) totals() Totals {
	s := a.calc.Summary
	t := Totals{
		TotalIncome: s.TotalIncome, Adjustments: a.line("10"), AGI: s.AGI, DeductionKind: s.DeductionKind,
		Deduction: s.Deduction, Standard: s.StandardDeduction, Itemized: s.ItemizedDeductions, CashGifts: a.line("12f"),
		OtherDeductions: s.OtherDeductions, TaxableIncome: s.TaxableIncome, Tax: s.Tax, TaxMethod: s.TaxMethod,
		Credits: s.Credits, AdditionalTax: a.line("17"), OtherTaxes: s.OtherTaxes, TotalTax: s.TotalTax, Payments: s.Payments,
		Withheld: a.line("25d"), Estimated: a.line("26"), RefundableCredits: s.RefundableCredits,
		Overpaid: s.Overpaid, Refund: s.Refund, AppliedToNextYear: s.AppliedToNextYear, Owed: s.AmountOwed,
		MarginalRate: s.MarginalRate,
		Bracket: Bracket{OrdinaryIncome: s.Bracket.OrdinaryIncome, Rate: s.Bracket.Rate, From: s.Bracket.From, To: s.Bracket.To,
			Room: s.Bracket.Room, PreferentialIncome: s.Bracket.PreferentialIncome, CapitalGainRate: s.Bracket.CapitalGainRate},
	}
	t.TaxOnNext100 = int64(math.Round(s.MarginalRate * 100))
	if s.TotalIncome > 0 {
		t.ShareOfIncome = float64(s.TotalTax) / float64(s.TotalIncome)
	}
	return t
}

// status copies the workpaper's estimates, expected documents and questions.
func (a *assembler) status() Status {
	st := Status{Items: []StatusItem{}}
	add := func(kind string, items []workpaper.StatusItem) int {
		for _, it := range items {
			st.Items = append(st.Items, StatusItem{ID: it.ID, Kind: kind, Code: it.Code, DocumentID: it.DocumentID, DocKind: it.Kind,
				Topic: it.Topic, Person: it.Person, Field: it.Field, Title: it.Title, Amount: roundDollars(it.Cents),
				Assumption: it.Assumption, Arrives: it.Arrives, LastYear: roundDollars(it.LastYearCents), LastYearDoc: it.LastYearDoc})
		}
		return len(items)
	}
	st.Estimates = add("estimate", a.work.Status.Estimates)
	st.Expected = add("expected", a.work.Status.Expected)
	st.Questions = add("question", a.work.Status.Questions)
	return st
}

// soFar says why the bottom line is not final yet, in words.
func (a *assembler) soFarWords() string {
	st := a.res.Status
	var parts []string
	for _, it := range st.Items {
		if it.Kind == "estimate" && len(parts) < 2 {
			title := it.Title
			if len(parts) > 0 {
				// mid-sentence: "Harold's W-2 is an estimate, the 1099-INT ..."
				title = lowerFirst(title)
			}
			parts = append(parts, title)
		}
	}
	if extra := st.Estimates - len(parts); extra > 0 {
		parts = append(parts, plural(extra, "more estimate is used", "more estimates are used"))
	}
	if st.Questions > 0 {
		parts = append(parts, plural(st.Questions, "question is open", "questions are open"))
	}
	if st.Expected > 0 {
		parts = append(parts, plural(st.Expected, "expected document isn't entered", "expected documents aren't entered"))
	}
	return joinWords(parts)
}

// creditsUsed is the part of the nonrefundable credits (line 21) the tax
// before credits (line 18) can take: line 22 is never below zero.
func (a *assembler) creditsUsed() int64 {
	return min(a.res.Totals.Credits, max(a.line("18"), 0))
}

// otherTaxesTotal is what the plain summary calls "Other taxes": line 17
// (the alternative minimum tax and the additions of Schedule 2 Part I) plus
// line 23 (the other taxes of Schedule 2 Part II), so that tax − credits +
// other taxes = total tax.
func (a *assembler) otherTaxesTotal() int64 {
	return a.res.Totals.AdditionalTax + a.res.Totals.OtherTaxes
}

// summary builds the plain summary (final-ux 3.6). The rows add up: line 16
// − the credits used + lines 17 and 23 = the total tax.
func (a *assembler) summary() []SummaryRow {
	t := a.res.Totals
	tt := a.totalTaxKey()
	other := SummaryRow{ID: "otherTaxes", Op: "+", Label: "Other taxes", Amount: a.otherTaxesTotal(), Words: a.otherTaxWords(), Line: "f1040:23"}
	switch {
	case t.AdditionalTax != 0 && t.OtherTaxes != 0:
		other.Tag = "17 + 23"
	case t.AdditionalTax != 0:
		other.Line, other.Tag = "f1040:17", "17"
	}
	credits := SummaryRow{ID: "credits", Op: "−", Label: "Credits", Amount: a.creditsUsed(), Words: a.creditWords(), Line: "f1040:21"}
	if used := a.creditsUsed(); used < t.Credits {
		credits.Words = strings.TrimPrefix(credits.Words+fmt.Sprintf("; only %s of %s can be used, as much as the tax", money(used), money(t.Credits)), "; ")
	}
	rows := []SummaryRow{
		{ID: "totalIncome", Label: "Total income", Amount: t.TotalIncome, Words: a.incomeWords(), Line: "f1040:9"},
		{ID: "adjustments", Op: "−", Label: "Adjustments", Amount: t.Adjustments, Words: a.adjustmentWords(), Line: "f1040:10"},
		{ID: "agi", Op: "=", Label: "Adjusted gross income", Amount: t.AGI, Words: "many limits use this number", Line: "f1040:11a"},
		{ID: "deductions", Op: "−", Label: "Deductions", Amount: a.line("14"), Words: a.deductionWords(), Line: "f1040:14"},
		{ID: "taxableIncome", Op: "=", Label: "Taxable income", Amount: t.TaxableIncome, Line: "f1040:15"},
		{ID: "tax", Label: "Tax", Amount: t.Tax, Words: a.taxWords(), Line: "f1040:16"},
		credits,
		other,
		{ID: "totalTax", Op: "=", Label: "Total tax", Amount: a.line(tt), Words: a.totalTaxWords(), Line: "f1040:" + tt, Tag: tt},
		{ID: "paid", Op: "−", Label: "Paid during the year", Amount: t.Payments, Words: a.paidWords(), Line: "f1040:33"},
	}
	box := a.resultLabel()
	result := SummaryRow{ID: "result", Op: "=", Label: box.label, Amount: box.amount, Line: box.line}
	if box.soFar {
		result.Words = "“so far”: " + a.soFarWords()
	}
	rows = append(rows, result)
	for i := range rows {
		// a line the return leaves empty has nothing to explain
		if _, ok := a.lines[rows[i].Line]; !ok {
			rows[i].Line = ""
		}
	}
	return rows
}

// SoFar reports whether an estimate, expected document or open question is used.
func (s Status) SoFar() bool { return s.Estimates+s.Expected+s.Questions > 0 }

type resultLabel struct {
	state  string
	amount int64
	label  string
	line   string
	soFar  bool // the label says "so far"
}

// resultLabel names the bottom line: refund, amount owed or even. "So far"
// applies to your return while an estimate, expected document or open
// question is used; a planning year's amounts are all estimates and say so
// with "Expected" instead.
func (a *assembler) resultLabel() resultLabel {
	t := a.res.Totals
	soFar := a.res.Status.SoFar() && a.res.Plan == nil && a.run.Kind != "planning" && a.res.Filed == ""
	suffix := ""
	if soFar {
		suffix = " so far"
	}
	switch {
	case t.Owed > 0:
		return resultLabel{"owe", t.Owed, "You owe" + suffix, "f1040:37", soFar}
	case t.Overpaid > 0:
		return resultLabel{"refund", t.Overpaid, "Refund" + suffix, "f1040:34", soFar}
	}
	return resultLabel{"even", 0, "Nothing to pay or get back" + suffix, "f1040:33", soFar}
}

// incomeWords lists the kinds of income in total income.
func (a *assembler) incomeWords() string {
	var w []string
	add := func(key, word string) {
		if a.line(key) != 0 {
			w = append(w, word)
		}
	}
	add("1z", "wages")
	add("2b", "interest")
	add("3b", "dividends")
	if a.line("4b") != 0 {
		if n := a.countSources("1099r", true); n > 1 {
			w = append(w, "IRA payouts")
		} else {
			w = append(w, "IRA payout")
		}
	}
	add("5b", "pensions")
	add("6b", "Social Security")
	if v := a.line("7a"); v > 0 {
		w = append(w, "gains")
	} else if v < 0 {
		w = append(w, "losses")
	}
	if a.line("8") != 0 {
		s1 := a.calc.Form("f1040s1")
		switch {
		case s1 != nil && s1.Lines["3"] != 0 && s1.Lines["9"] == 0 && s1.Lines["7"] == 0:
			w = append(w, "business profit")
		case s1 != nil && s1.Lines["7"] != 0 && s1.Lines["3"] == 0 && s1.Lines["9"] == 0:
			w = append(w, "unemployment")
		default:
			w = append(w, "other income")
		}
	}
	return listWords(w)
}

// countSources counts the documents of a kind (or the parts of that kind
// of a brokerage statement) that feed the return.
func (a *assembler) countSources(kind string, usedOnly bool) int {
	docs := map[int64]bool{}
	for src, s := range a.work.Sources {
		if partKind(s.Kind, s.Field) == kind && (!usedOnly || a.used[src]) {
			docs[s.DocumentID] = true
		}
	}
	return len(docs)
}

// partKind is the kind of form an amount is on: a brokerage statement's
// part counts as its own form ("r.box4" of a composite is a 1099-R box).
func partKind(kind, field string) string {
	if kind != model.KindComposite {
		return kind
	}
	part, _, _ := strings.Cut(field, ".")
	switch part {
	case "int":
		return model.Kind1099INT
	case "div":
		return model.Kind1099DIV
	case "b":
		return model.Kind1099B
	case "da":
		return model.Kind1099DA
	case "r":
		return model.Kind1099R
	case "oid":
		return model.Kind1099OID
	case "misc":
		return model.Kind1099MISC
	}
	return kind
}

// adjustmentWords lists the adjustments to income.
func (a *assembler) adjustmentWords() string {
	s1 := a.calc.Form("f1040s1")
	if s1 == nil || a.line("10") == 0 {
		return ""
	}
	names := []struct{ key, word string }{
		{"13", "health savings account"}, {"11", "teacher costs"}, {"15", "half of self-employment tax"},
		{"16", "self-employed retirement plan"}, {"17", "self-employed health insurance"}, {"18", "early withdrawal penalty"},
		{"19a", "alimony paid"}, {"20", "traditional IRA"}, {"21", "student loan interest"}, {"12", "business expenses of reservists and artists"},
		{"14", "moving costs (Armed Forces)"}, {"23", "Archer MSA"},
	}
	var w []string
	for _, n := range names {
		if s1.Lines[n.key] != 0 {
			w = append(w, n.word)
		}
	}
	if s1.Lines["25"] != 0 {
		w = append(w, "other adjustments")
	}
	return listWords(w)
}

// deductionWords explains the deduction used against the other choice.
func (a *assembler) deductionWords() string {
	m := a.meterValues()
	var w string
	if m.Used == "itemized" {
		w = fmt.Sprintf("itemized %s; %s more than the standard deduction", money(m.Itemized), money(m.Difference))
	} else {
		w = "standard " + money(m.Standard)
		if m.CashGifts > 0 {
			w += " + cash gifts " + money(m.CashGifts)
		}
		if m.Itemized > 0 {
			w += fmt.Sprintf("; %s more than itemizing", money(m.Difference))
		}
	}
	if other := a.res.Totals.OtherDeductions; other > 0 {
		w += fmt.Sprintf("; plus %s of other deductions", money(other))
	}
	return w
}

// taxWords says how line 16 was figured, in one line.
func (a *assembler) taxWords() string {
	t := a.res.Totals
	switch t.TaxMethod {
	case calc.MethodQDCG, calc.MethodSDTW:
		w := rateWords(t.Bracket.Rate) + " on regular income"
		if t.Bracket.PreferentialIncome > 0 {
			w += fmt.Sprintf("; %s on %s of dividends and gains", rateWords(t.Bracket.CapitalGainRate), money(t.Bracket.PreferentialIncome))
		}
		return w
	case calc.MethodTable:
		return "from the Tax Table, " + rateWords(t.Bracket.Rate) + " bracket"
	case calc.MethodWorksheet:
		return rateWords(t.Bracket.Rate) + " on the top part of taxable income"
	}
	return ""
}

// creditWords names the credits taken.
func (a *assembler) creditWords() string {
	var w []string
	if a.line("19") > 0 {
		ctc, odc := a.childCreditNames()
		switch {
		case len(ctc) > 0 && len(odc) > 0:
			w = append(w, "child tax credit ("+joinWords(ctc)+") and credit for other dependents")
		case len(ctc) > 0:
			w = append(w, "child tax credit ("+joinWords(ctc)+")")
		case len(odc) > 0:
			w = append(w, "credit for other dependents ("+joinWords(odc)+")")
		default:
			w = append(w, "child tax credit")
		}
	}
	if s3 := a.calc.Form("f1040s3"); s3 != nil {
		for _, n := range []struct{ key, word string }{{"1", "foreign tax credit"}, {"2", "child and dependent care credit"},
			{"3", "education credit"}, {"4", "saver's credit"}, {"5a", "clean energy credit"}, {"5b", "home energy credit"}, {"7", "other credits"}} {
			if s3.Lines[n.key] != 0 {
				w = append(w, n.word)
			}
		}
	}
	return listWords(w)
}

// childCreditNames splits the dependents between the child tax credit and
// the credit for other dependents, as Form 1040's dependent boxes do.
func (a *assembler) childCreditNames() (ctc, odc []string) {
	deps := a.run.Input.Dependents
	for i, d := range deps {
		k := fmt.Sprintf("dependents.%d.", i+1)
		name := d.Name
		if name == "" {
			name = fmt.Sprintf("dependent %d", i+1)
		}
		switch {
		case a.f1040 != nil && a.f1040.Checks[k+"ctc"]:
			ctc = append(ctc, name)
		case a.f1040 != nil && a.f1040.Checks[k+"odc"]:
			odc = append(odc, name)
		}
	}
	return
}

// niitStart is where the 3.8% tax on investment income starts (Internal
// Revenue Code 1411(b); not indexed for inflation).
func niitStart(status string) int64 {
	switch status {
	case "mfj", "qss":
		return 250000
	case "mfs":
		return 125000
	}
	return 200000
}

// otherTaxWords names the other taxes (lines 17 and 23), or how far the
// nearest one is.
func (a *assembler) otherTaxWords() string {
	s2 := a.calc.Form("f1040s2")
	if a.otherTaxesTotal() == 0 || s2 == nil {
		start := niitStart(a.run.Input.FilingStatus)
		invest := a.line("2b") + a.line("3b") + max(a.line("7a"), 0)
		gap := start - a.res.Totals.AGI
		if invest > 0 && gap > 0 && gap <= 50000 {
			return fmt.Sprintf("%s below where the 3.8%% investment income tax starts", money(gap))
		}
		return ""
	}
	keys := []struct{ key, word string }{{"2", "alternative minimum tax"}, {"1z", "repayments and other additions to tax"}, {"4", "self-employment tax"}}
	if a.y26() {
		keys = append(keys, []struct{ key, word string }{{"5", "extra tax on retirement or health accounts"}, {"6", "3.8% tax on investment income"},
			{"11", "0.9% extra Medicare tax"}, {"17b", "0.9% extra Medicare tax"}, {"13c", "extra tax on health savings account payouts"}}...)
	} else {
		keys = append(keys, []struct{ key, word string }{{"8", "extra tax on retirement or health accounts"}, {"12", "3.8% tax on investment income"},
			{"11", "0.9% extra Medicare tax"}, {"17c", "extra tax on health savings account payouts"}}...)
	}
	var w []string
	seen := map[string]bool{}
	for _, k := range keys {
		if s2.Lines[k.key] != 0 && !seen[k.word] {
			w = append(w, k.word)
			seen[k.word] = true
		}
	}
	if len(w) == 0 {
		w = append(w, "other taxes")
	}
	return listWords(w)
}

func (a *assembler) totalTaxWords() string {
	t := a.res.Totals
	if t.TotalIncome <= 0 || t.TotalTax <= 0 {
		return ""
	}
	return percentWords(t.ShareOfIncome) + " of total income"
}

// paidWords says where the payments came from: "withheld from pay $31,800
// and from the IRA payout $800".
func (a *assembler) paidWords() string {
	type part struct {
		word  string
		cents int64
	}
	var parts []part
	add := func(word string, cents int64) {
		if cents == 0 {
			return
		}
		for i := range parts {
			if parts[i].word == word {
				parts[i].cents += cents
				return
			}
		}
		parts = append(parts, part{word, cents})
	}
	for _, key := range []string{"25a", "25b", "25c"} {
		ln := a.lines["f1040:"+key]
		if ln == nil {
			continue
		}
		for _, src := range ln.Trace {
			s, ok := a.work.Sources[src]
			if !ok || s.Family != FamilyPaid {
				continue
			}
			add(withheldWord(partKind(s.Kind, s.Field), a), s.Cents)
		}
	}
	var w []string
	for i, p := range parts {
		if i == 0 {
			w = append(w, "withheld "+p.word+" "+money(roundDollars(p.cents)))
		} else {
			w = append(w, p.word+" "+money(roundDollars(p.cents)))
		}
	}
	if v := a.line("26"); v != 0 {
		w = append(w, "estimated payments "+money(v))
	}
	if v := a.res.Totals.RefundableCredits; v != 0 {
		w = append(w, "refundable credits "+money(v))
	}
	return joinWords(w)
}

func withheldWord(kind string, a *assembler) string {
	switch kind {
	case model.KindW2:
		return "from pay"
	case model.Kind1099R:
		if a.countSources(model.Kind1099R, true) > 1 {
			return "from the retirement payouts"
		}
		return "from the IRA payout"
	case model.KindSSA1099:
		return "from Social Security"
	case model.KindW2G:
		return "from gambling winnings"
	case model.Kind1099G:
		return "from government payments"
	case model.KindComposite, model.Kind1099INT, model.Kind1099DIV, model.Kind1099B, model.Kind1099OID, model.Kind1099DA:
		return "from investments"
	}
	return "from other payments"
}

// priorBox is the bottom line of a year filed elsewhere (final-ux 3.3:
// "2025 · last year · 8 numbers from the return filed elsewhere"): it shows
// the key numbers kept for it, never an empty return's "Total tax $0".
func (a *assembler) priorBox() ResultBox {
	b := ResultBox{State: "prior", Headline: "8 numbers from the return filed elsewhere"}
	p := a.run.lastYearNumbers
	if p == nil || (p.TotalTax == 0 && p.AGI == 0) {
		b.Hover = fmt.Sprintf("Your %d return was filed elsewhere. Type its key numbers in %d, Details, Last year in 8 numbers.", a.run.Year, a.run.Year+1)
		return b
	}
	b.TotalTax = roundDollars(int64(p.TotalTax))
	b.Second = "Total tax " + money(b.TotalTax)
	b.Hover = fmt.Sprintf("Your %d return was filed elsewhere: adjusted gross income %s, total tax %s (from %d, Last year in 8 numbers).",
		a.run.Year, money(roundDollars(int64(p.AGI))), money(b.TotalTax), a.run.Year+1)
	return b
}

// priorOnly empties what a year filed elsewhere doesn't have in this file. It
// holds only the key numbers typed in the next year's "Last year in 8
// numbers", so it shows no forms, worksheets, summary or workpaper of an empty
// return, and its totals carry only the adjusted gross income and the total
// tax kept for it (the same total tax as its result box).
func (a *assembler) priorOnly() {
	res := a.res
	res.Totals = Totals{}
	if p := a.run.lastYearNumbers; p != nil {
		res.Totals.AGI = roundDollars(int64(p.AGI))
		res.Totals.TotalTax = roundDollars(int64(p.TotalTax))
	}
	res.Summary = []SummaryRow{}
	res.Forms, res.Unused, res.AllForms, res.Worksheets = []FormView{}, []FormView{}, []FormState{}, []Worksheet{}
	res.Sources, res.Boxes = map[string]Source{}, []BoxDestination{}
	res.Meter = DeductionMeter{Choice: "auto"}
	res.Numbers = []NumberGroup{}
	res.Workpaper = Workpaper{Groups: []WorkpaperGroup{}, TieOut: []TieOut{}, TiesOut: true}
	res.LastYearDocs, res.Separate = []LastYearDocument{}, nil
	res.Notes = []Note{}
}

// resultBox builds the household bar's bottom line (final-ux 2.2).
func (a *assembler) resultBox() ResultBox {
	if a.run.Kind == "prior" {
		return a.priorBox()
	}
	t := a.res.Totals
	rl := a.resultLabel()
	b := ResultBox{State: rl.state, Amount: rl.amount, TotalTax: t.TotalTax, Paid: t.Payments, Filed: a.res.Filed,
		Planning: a.run.Kind == "planning"}
	// a planning year's amounts are all estimates: it says "Expected", never
	// "so far" (the same rule as resultLabel)
	b.SoFar = a.res.Status.SoFar() && a.res.Plan == nil && b.Filed == "" && !b.Planning
	b.Estimate = b.SoFar || b.Planning
	b.Second = "Total tax " + money(t.TotalTax)
	est := ""
	if a.res.Tables.Estimated {
		est = " est."
	}
	switch {
	case a.res.Plan != nil:
		b.Plan = a.res.Plan.Name
		switch rl.state {
		case "owe":
			b.Headline = "You owe with this plan " + money(rl.amount)
		case "refund":
			b.Headline = "Refund with this plan " + money(rl.amount)
		default:
			b.Headline = "Nothing to pay or get back with this plan"
		}
	case b.Planning:
		switch rl.state {
		case "owe":
			b.Headline = "Expected to owe " + money(rl.amount) + est
		case "refund":
			b.Headline = "Expected refund " + money(rl.amount) + est
		default:
			b.Headline = "Expected: nothing to pay or get back" + est
		}
	default:
		b.Headline = rl.label
		if rl.state != "even" {
			b.Headline += " " + money(rl.amount)
		}
		if b.Filed != "" {
			b.Headline += " · Filed " + dateWords(parseDate(b.Filed))
		}
	}
	diff := "nothing to pay or get back"
	switch rl.state {
	case "owe":
		diff = "you owe " + money(rl.amount)
	case "refund":
		diff = "refund " + money(rl.amount)
	}
	b.Hover = fmt.Sprintf("Total tax %s · paid during the year %s · difference: %s.", money(t.TotalTax), money(t.Payments), diff)
	if b.SoFar {
		b.Hover += " “So far” because " + lowerFirst(a.soFarWords()) + "."
	}
	if b.Planning {
		b.Hover += " A planning year: the amounts are estimates."
	}
	return b
}

func lowerFirst(s string) string {
	// names stay capitalized ("Harold's W-2"); only a leading article is lowered
	for _, art := range []string{"The ", "A ", "An "} {
		if strings.HasPrefix(s, art) {
			return strings.ToLower(art[:1]) + s[1:]
		}
	}
	return s
}

// meterValues compares the standard deduction with itemizing.
func (a *assembler) meterValues() DeductionMeter {
	t := a.res.Totals
	m := DeductionMeter{Standard: t.Standard, Itemized: t.Itemized, HasCashGifts: a.y26(), Used: t.DeductionKind,
		Choice: a.run.Data.Sections.Profile.Deduction}
	if m.Choice == "" {
		m.Choice = "auto"
	}
	if m.Used == "itemized" {
		// line 12e's explanation carries the standard deduction plus the
		// cash gifts line 12f would have allowed
		if ex, ok := a.explain["f1040:12e"]; ok {
			for _, in := range ex.Inputs {
				if in.Line == "f1040:ws.std" && in.Cents/100 > m.Standard {
					m.CashGifts = in.Cents/100 - m.Standard
				}
			}
		}
	} else {
		m.CashGifts = t.CashGifts
	}
	m.StandardTotal = m.Standard + m.CashGifts
	if m.Used == "itemized" {
		m.Difference = m.Itemized - m.StandardTotal
	} else {
		m.Difference = m.StandardTotal - m.Itemized
	}
	if m.Difference < 0 {
		m.Difference = 0
	}
	return m
}

// meter builds the deduction meter with its sentence.
func (a *assembler) meter() DeductionMeter {
	m := a.meterValues()
	std := "Standard deduction " + money(m.Standard)
	if m.HasCashGifts {
		std += fmt.Sprintf(" + cash gifts for people who don't itemize %s = %s", money(m.CashGifts), money(m.StandardTotal))
	}
	itm := "itemizing " + money(m.Itemized)
	if m.Used == "itemized" {
		m.Words = fmt.Sprintf("Itemizing %s, used · %s (%s less)", money(m.Itemized), lowerFirst(std), money(m.Difference))
		m.Words = strings.Replace(m.Words, "· Standard", "· standard", 1)
	} else {
		m.Words = fmt.Sprintf("%s, used · %s (%s less)", std, itm, money(m.Difference))
	}
	return m
}

// numbers builds "Your numbers", the short workpaper of Details.
func (a *assembler) numbers() []NumberGroup {
	t := a.res.Totals
	row := func(label, key string) NumberRow {
		r := NumberRow{Label: label, Amount: a.line(key), Line: "f1040:" + key}
		if ln := a.lines["f1040:"+key]; ln != nil {
			r.Estimate, r.Question = ln.Estimate, ln.Question
		}
		return r
	}
	var groups []NumberGroup
	income := NumberGroup{ID: "income", Title: "Income", Total: t.TotalIncome}
	for _, r := range []struct{ label, key string }{{"Wages", "1z"}, {"Interest", "2b"}, {"Dividends", "3b"}, {"IRA payouts", "4b"},
		{"Pensions", "5b"}, {"Social Security", "6b"}, {"Capital gain or loss", "7a"}, {"Other income", "8"}} {
		if a.line(r.key) != 0 {
			income.Rows = append(income.Rows, row(r.label, r.key))
		}
	}
	groups = append(groups, income)
	adj := NumberGroup{ID: "adjustments", Title: "Adjustments", Total: t.Adjustments}
	if s1 := a.calc.Form("f1040s1"); s1 != nil {
		for _, r := range []struct{ label, key string }{{"Health savings", "13"}, {"Educator costs", "11"}, {"Half of self-employment tax", "15"},
			{"Self-employed retirement", "16"}, {"Self-employed health insurance", "17"}, {"Early withdrawal penalty", "18"},
			{"Alimony paid", "19a"}, {"IRA deduction", "20"}, {"Student loan interest", "21"}, {"Other adjustments", "25"}} {
			if v := s1.Lines[r.key]; v != 0 {
				adj.Rows = append(adj.Rows, NumberRow{Label: r.label, Amount: v, Line: "f1040s1:" + r.key})
			}
		}
	}
	groups = append(groups, adj)
	groups = append(groups, a.deductionNumbers())
	// Credits that lower the tax; refundable credits are payments (line 32
	// is part of line 33), so they are counted there, once.
	cr := NumberGroup{ID: "credits", Title: "Credits", Total: a.creditsUsed(), Rows: []NumberRow{}}
	if used := a.creditsUsed(); used > 0 {
		r := NumberRow{Label: "Credits", Amount: used, Line: "f1040:21"}
		if used < t.Credits {
			r.Note = fmt.Sprintf("%s of %s; limited to the tax", money(used), money(t.Credits))
		}
		cr.Rows = append(cr.Rows, r)
	}
	groups = append(groups, cr)
	if other := a.otherTaxesTotal(); other != 0 {
		g := NumberGroup{ID: "otherTaxes", Title: "Other taxes", Total: other}
		if t.AdditionalTax != 0 {
			label := "Alternative minimum tax"
			if s2 := a.calc.Form("f1040s2"); s2 != nil && s2.Lines["1z"] != 0 {
				label = "Alternative minimum tax and other additions"
				if s2.Lines["2"] == 0 {
					label = "Additions to tax"
				}
			}
			g.Rows = append(g.Rows, NumberRow{Label: label, Amount: t.AdditionalTax, Line: "f1040:17"})
		}
		if t.OtherTaxes != 0 {
			g.Rows = append(g.Rows, NumberRow{Label: "Other taxes", Amount: t.OtherTaxes, Line: "f1040:23"})
		}
		groups = append(groups, g)
	}
	// Payments: the rows add up to line 33 (25d + 26 + 32).
	pay := NumberGroup{ID: "payments", Title: "Payments", Total: t.Payments}
	if t.Withheld != 0 {
		pay.Rows = append(pay.Rows, row("Withheld", "25d"))
	}
	if t.Estimated != 0 {
		pay.Rows = append(pay.Rows, row("Estimated payments", "26"))
	}
	if v := a.line(refundableKey(a.y26())); v != 0 {
		pay.Rows = append(pay.Rows, row("Refundable credits and other payments", refundableKey(a.y26())))
	}
	groups = append(groups, pay)
	for i := range groups {
		if groups[i].Rows == nil {
			groups[i].Rows = []NumberRow{}
		}
	}
	return groups
}

// deductionNumbers is the deduction group of "Your numbers": the deduction
// used (the standard deduction plus 2026's cash gifts of line 12f, or
// itemizing), the other choice shown to compare, then the deductions taken on
// top of either (the tips, overtime, car loan interest and senior deductions
// of Schedule 1-A, and the qualified business income deduction). The rows
// that count add up to line 14.
func (a *assembler) deductionNumbers() NumberGroup {
	m := a.meterValues()
	ded := NumberGroup{ID: "deduction", Title: "Deduction", Total: a.line("14"), Rows: []NumberRow{}}
	less := money(m.Difference) + " less"
	if m.Used == "itemized" {
		ded.Rows = append(ded.Rows, NumberRow{Label: "Itemized", Amount: m.Itemized, Line: "f1040:12e", Note: "used"},
			NumberRow{Label: "Standard", Amount: m.StandardTotal, Line: "f1040:12e", Note: less, Compare: true})
	} else {
		ded.Rows = append(ded.Rows, NumberRow{Label: "Standard", Amount: m.Standard, Line: "f1040:12e"})
		if m.HasCashGifts && m.CashGifts > 0 {
			ded.Rows = append(ded.Rows, NumberRow{Label: "Cash gifts, line 12f", Amount: m.CashGifts, Line: "f1040:12f"})
		}
		ded.Rows[len(ded.Rows)-1].Note = "used"
		if m.Itemized > 0 {
			ded.Rows = append(ded.Rows, NumberRow{Label: "Itemizing", Amount: m.Itemized, Line: "f1040sa:" + a.scheduleATotalKey(), Note: less, Compare: true})
		}
	}
	// the 2026 form swaps lines 13a and 13b
	s1a, qbi := "13a", "13b"
	if !a.y26() {
		s1a, qbi = "13b", "13a"
	}
	add := func(label, key string) {
		v := a.line(key)
		if v == 0 {
			return
		}
		r := NumberRow{Label: label, Amount: v, Line: "f1040:" + key}
		if ln := a.lines[r.Line]; ln != nil {
			r.Estimate, r.Question = ln.Estimate, ln.Question
		}
		ded.Rows = append(ded.Rows, r)
	}
	add(a.schedule1AWords(), s1a)
	add("Qualified business income deduction", qbi)
	return ded
}

// schedule1AWords names the Schedule 1-A deductions a return takes: "Senior
// deduction", "Tips and overtime deductions".
func (a *assembler) schedule1AWords() string {
	key := "44"
	if !a.y26() {
		key = "38"
	}
	var names []string
	if f := a.calc.Form("f1040s1a"); f != nil {
		for _, in := range f.Explain[key].Inputs {
			if in.Cents == 0 {
				continue
			}
			switch in.Label {
			case "Tips":
				names = append(names, "tips")
			case "Overtime":
				names = append(names, "overtime")
			case "Car loan interest":
				names = append(names, "car loan interest")
			case "Seniors":
				names = append(names, "senior")
			}
		}
	}
	switch len(names) {
	case 0:
		return "Tips, overtime, car loan interest and senior deductions"
	case 1:
		return capFirst(names[0]) + " deduction"
	}
	return capFirst(joinWords(names)) + " deductions"
}

// refundableKey is the line of the refundable credits and other payments
// that line 33 adds: 2026 splits line 32 into 32a to 32c (32c counts).
func refundableKey(y26 bool) string {
	if y26 {
		return "32c"
	}
	return "32"
}

func (a *assembler) scheduleATotalKey() string {
	if a.y26() {
		return "18"
	}
	return "17"
}

// workpaper builds the summary of every amount with its source and line,
// and the tie-out (final-ux 3.5).
func (a *assembler) workpaper() Workpaper {
	wp := Workpaper{Groups: []WorkpaperGroup{}, TieOut: []TieOut{}, TiesOut: true}
	linesOf := map[string][]string{}
	for _, ref := range a.order {
		if !strings.HasPrefix(ref, "f1040:") && !a.isAttached(ref) {
			continue
		}
		for _, s := range a.lines[ref].Trace {
			linesOf[s] = append(linesOf[s], ref)
		}
	}
	tags := map[string]BoxDestination{}
	for _, b := range a.res.Boxes {
		if b.Src != "" {
			tags[b.Src] = b
		}
	}
	groups := map[string]*WorkpaperGroup{}
	var order []string
	srcs := make([]string, 0, len(a.res.Sources))
	for s := range a.res.Sources {
		srcs = append(srcs, s)
	}
	sort.Slice(srcs, func(i, j int) bool {
		x, y := a.res.Sources[srcs[i]], a.res.Sources[srcs[j]]
		if gx, gy := topicOrder(x), topicOrder(y); gx != gy {
			return gx < gy
		}
		if x.DocumentID != y.DocumentID {
			return x.DocumentID < y.DocumentID
		}
		return naturalLess(x.Field, y.Field)
	})
	for _, s := range srcs {
		src := a.res.Sources[s]
		// a sum is listed through its parts; plan moves belong to the plan
		if src.Cents == 0 || src.Kind == "plan" || src.Kind == "sum" {
			continue
		}
		id, title := topicOf(src)
		g := groups[id]
		if g == nil {
			g = &WorkpaperGroup{ID: id, Title: title, Rows: []WorkpaperRow{}}
			groups[id] = g
			order = append(order, id)
		}
		where := src.Document
		if src.Box != "" {
			where += " · box " + src.Box
		}
		row := WorkpaperRow{Src: s, Label: src.Label, Source: where, DocumentID: src.DocumentID, Cents: src.Cents,
			Lines: append([]string{}, linesOf[s]...), Used: a.used[s], Estimate: src.Estimate, Question: src.Question}
		if b, ok := tags[s]; ok {
			row.Tag, row.Why = b.Tag, b.Why
		} else if len(row.Lines) > 0 {
			row.Tag = "→ " + refWords(row.Lines[0])
		}
		if !row.Used && row.Why == "" {
			if a.unused[s] {
				row.Why = "not used: the form it goes on doesn't count"
			} else {
				row.Why = "not used on this return"
			}
		}
		g.Rows = append(g.Rows, row)
	}
	for _, id := range order {
		wp.Groups = append(wp.Groups, *groups[id])
	}
	if a.run.Base != nil {
		// The tie-out checks how your return's documents and answers reach
		// its lines; a plan's what-if facts and moves change lines without a
		// document, so a plan has none.
		return wp
	}
	// Tie-out: every line that amounts are sent to must equal those amounts
	// added with their cents and rounded once. Amounts that reach a line
	// through a schedule are rounded column by column there, so each of them
	// may move the total by up to a dollar.
	type sum struct {
		cents   int64
		rows    int
		through int
	}
	sums := map[string]*sum{}
	var lineOrder []string
	for i, b := range a.res.Boxes {
		if b.Form == "" || b.Line == "" || b.Adds == 0 || !b.Used {
			continue
		}
		owner := ""
		if i < len(a.work.Boxes) {
			owner = a.work.Boxes[i].Owner
		}
		ref := a.boxLineRef(b.Form, b.Line, owner)
		// only lines of forms in the return; line 12f is capped ($1,000 or
		// $2,000), so its gifts don't add up to it
		if !a.isAttached(ref) || ref == "f1040:12f" {
			continue
		}
		s := sums[ref]
		if s == nil {
			s = &sum{}
			sums[ref] = s
			lineOrder = append(lineOrder, ref)
		}
		s.cents += b.Adds
		s.rows++
		if strings.Contains(b.Tag, "through") {
			s.through++
		}
	}
	if ref, cents, rows, ok := a.salesTieOut(); ok {
		sums[ref] = &sum{cents: cents, rows: rows, through: rows}
		lineOrder = append(lineOrder, ref)
	}
	sort.SliceStable(lineOrder, func(i, j int) bool { return a.refLess(lineOrder[i], lineOrder[j]) })
	var marks []string
	for _, ref := range lineOrder {
		ln := a.lines[ref]
		if ln == nil {
			continue
		}
		s := sums[ref]
		number := refWords(ref)
		form, key, _ := strings.Cut(ref, ":")
		if id, owner, ok := strings.Cut(form, "@"); ok {
			// a per-person form: "Schedule C (Lee) 1"
			id, _, _ = strings.Cut(id, "#")
			if tab := formTab(id); tab != "" {
				number = tab + " (" + a.personName(owner) + ") " + lineNumberOr(key)
			}
		}
		t := TieOut{Line: ref, Number: number, Label: ln.Label, Sources: roundDollars(s.cents), Value: ln.Value}
		diff := t.Sources - t.Value
		if diff < 0 {
			diff = -diff
		}
		t.OK = diff <= int64(s.through)
		amounts := plural(s.rows, "amount", "amounts")
		switch {
		case t.OK && diff == 0:
			t.Words = fmt.Sprintf("%s: %s from %s ✓", ln.Label, num(ln.Value), amounts)
			marks = append(marks, t.Number+" ✓")
		case t.OK:
			t.Words = fmt.Sprintf("%s: %s from %s ✓ (the schedule rounds each column, so the total moves by %s)", ln.Label, num(ln.Value), amounts, money(diff))
			marks = append(marks, t.Number+" ✓")
		default:
			ex := a.explain[ref]
			t.Words = fmt.Sprintf("%s: the %s add up to %s but the line is %s. %s", ln.Label, amounts, num(t.Sources), num(t.Value), ex.Formula)
			marks = append(marks, t.Number+" differs")
			wp.TiesOut = false
		}
		wp.TieOut = append(wp.TieOut, t)
	}
	if len(marks) > 0 {
		wp.Words = "Ties out: " + strings.Join(marks, " ")
		if !wp.TiesOut {
			wp.Words = "Tie-out: " + strings.Join(marks, " ")
		}
	}
	return wp
}

// salesTieOut adds up what reaches Form 1040 line 7a (2025: line 7) through
// Schedule D: each sale's proceeds less its cost, and the capital gain
// distributions (final-ux 3.5: "Ties out: ... 7a ✓"). The sales boxes have no
// line of their own, so the tie-out of the other lines misses them. It is
// made only when nothing else reaches Schedule D (a carryover, a loss limited
// to $3,000, a gain from another form, an adjustment of a sale), so the sum
// must be the line, give or take a dollar per amount for the columns
// Schedule D rounds.
func (a *assembler) salesTieOut() (ref string, cents int64, rows int, ok bool) {
	key := "7a"
	if !a.y26() {
		key = "7"
	}
	ref = "f1040:" + key
	sd := a.calc.Form("f1040sd")
	if a.lines[ref] == nil || sd == nil || !a.isAttached("f1040sd:1") {
		return "", 0, 0, false
	}
	for _, k := range []string{"4", "5", "6", "11", "12", "14", "21"} {
		if sd.Lines[k] != 0 {
			return "", 0, 0, false
		}
	}
	tag := "→ " + key + " through Schedule D"
	for _, b := range a.res.Boxes {
		if !b.Used || !strings.Contains(b.Tag, tag) {
			continue
		}
		switch {
		case b.Line != "":
			cents += b.Adds // capital gain distributions, sent to a Schedule D line
		case strings.HasSuffix(b.Field, ".proceeds"):
			cents += b.Cents
		case strings.HasSuffix(b.Field, ".costBasis"):
			cents -= b.Cents
		default:
			return "", 0, 0, false // an adjustment or another amount of a sale
		}
		rows++
	}
	return ref, cents, rows, rows > 0
}

// boxLineRef is the line of the form instance an amount is sent to. On a
// per-person form it is the owner's copy: a 1099-NEC sent to "f1040sc:1"
// reaches "f1040sc@taxpayer:1".
func (a *assembler) boxLineRef(form, line, owner string) string {
	ref := form + ":" + line
	if _, ok := a.lines[ref]; ok || a.graph == nil {
		return ref
	}
	refs := a.graph.resolve(ref, nil)
	for _, r := range refs {
		if a.graph.nodes[r].f.Owner == owner {
			return r
		}
	}
	if len(refs) == 1 {
		return refs[0]
	}
	return ref
}

func (a *assembler) isAttached(ref string) bool {
	form := ref[:strings.Index(ref, ":")]
	for _, f := range a.calc.Forms {
		if formRef(f) == form {
			return true
		}
	}
	return false
}

// refWords writes a line reference for people: "f1040:2b" -> "2b",
// "f1040sb:1" -> "Schedule B 1".
func refWords(ref string) string {
	i := strings.Index(ref, ":")
	if i < 0 {
		return ref
	}
	form, key := ref[:i], ref[i+1:]
	if form == "f1040" {
		return key
	}
	id := form
	if j := strings.IndexAny(id, "#@"); j >= 0 {
		id = id[:j]
	}
	if t := formTab(id); t != "" {
		return t + " " + lineNumberOr(key)
	}
	return ref
}

func lineNumberOr(key string) string {
	if n := lineNumber(key); n != "" {
		return n
	}
	return key
}

// topicOf names the workpaper group of a source (by kind of money).
func topicOf(s Source) (string, string) {
	switch s.Kind {
	case model.KindW2:
		return "work", "Work"
	case model.Kind1099INT, model.Kind1099DIV, model.Kind1099B, model.KindComposite, model.Kind1099DA, model.Kind1099OID:
		return "investments", "Investments"
	case model.Kind1099R, model.KindSSA1099:
		return "retirement", "Retirement and Social Security"
	case model.Kind1098, model.Kind1098VLI:
		return "home", "Home and car"
	case model.Kind1098T, model.Kind1098E:
		return "school", "School"
	case model.Kind1099SA, model.Kind5498SA:
		return "health", "Health"
	case model.Kind1099G:
		return "government", "Government"
	case model.Kind1099NEC, model.Kind1099MISC, model.Kind1099K:
		return "selfEmployed", "Self-employed"
	case model.KindW2G:
		return "other", "Other documents"
	case "section":
		return "details", "Details"
	case "paystub":
		return "work", "Work"
	case "prior", "lastyear":
		return "lastYear", "Last year"
	case "whatif":
		return "whatIf", "What if (this plan only)"
	}
	return "other", "Other"
}

func topicOrder(s Source) int {
	id, _ := topicOf(s)
	for i, t := range []string{"work", "investments", "retirement", "home", "school", "health", "government", "selfEmployed", "other", "details", "lastYear", "whatIf"} {
		if t == id {
			return i
		}
	}
	return 99
}

// changes compares this year with last year (final-ux 3.6 "Changes from").
func (a *assembler) changes() *YearChanges {
	prior := a.run.Data.Prior
	last := a.work.LastYear
	if prior == nil && !last.AGI.Known && !last.TotalTax.Known {
		return nil
	}
	ch := &YearChanges{From: a.run.Year - 1, Rows: []ChangeRow{}}
	t := a.res.Totals
	type pair struct {
		id, label, line string
		last, this      int64
		reason          string
	}
	var pairs []pair
	if prior != nil && prior.Kind == "return" && a.priorResult != nil {
		pt := a.priorResult.Summary
		pl := a.priorResult.Form("f1040")
		get := func(k string) int64 {
			if pl == nil {
				return 0
			}
			return pl.Lines[k]
		}
		for _, k := range []struct{ id, label, key string }{{"wages", "Wages", "1z"}, {"interest", "Taxable interest", "2b"},
			{"dividends", "Ordinary dividends", "3b"}, {"ira", "IRA payouts, taxable", "4b"}, {"pensions", "Pensions, taxable", "5b"},
			{"socialSecurity", "Social Security, taxable", "6b"}, {"gains", "Capital gain or loss", "7a"}, {"other", "Other income", "8"},
			{"adjustments", "Adjustments", "10"}} {
			pairs = append(pairs, pair{k.id, k.label, "f1040:" + k.key, get(k.key), a.line(k.key), ""})
		}
		pairs = append(pairs,
			pair{"agi", "Adjusted gross income", "f1040:11a", pt.AGI, t.AGI, ""},
			pair{"deduction", "Deductions", "f1040:14", get("14"), a.line("14"), ""},
			pair{"taxable", "Taxable income", "f1040:15", pt.TaxableIncome, t.TaxableIncome, ""},
			pair{"totalTax", "Total tax", "f1040:" + a.totalTaxKey(), pt.TotalTax, t.TotalTax, ""},
			pair{"payments", "Paid during the year", "f1040:33", pt.Payments, t.Payments, ""},
		)
	} else {
		// only "Last year in 8 numbers": compare the two that are totals
		ch.Short = true
		if last.AGI.Known {
			pairs = append(pairs, pair{"agi", "Adjusted gross income", "f1040:11a", roundDollars(last.AGI.Cents), t.AGI, ""})
		}
		if last.TotalTax.Known {
			pairs = append(pairs, pair{"totalTax", "Total tax", "f1040:" + a.totalTaxKey(), roundDollars(last.TotalTax.Cents), t.TotalTax, ""})
		}
	}
	for _, p := range pairs {
		d := p.this - p.last
		if d == 0 {
			continue
		}
		ad := d
		if ad < 0 {
			ad = -ad
		}
		pct := 0.0
		if p.last != 0 {
			pct = float64(d) / math.Abs(float64(p.last))
		}
		if ad < 500 || (p.last != 0 && math.Abs(pct) < 0.10) {
			continue
		}
		dir := "up"
		if d < 0 {
			dir = "down"
		}
		reason := fmt.Sprintf("%s %s from %s", dir, money(ad), num(p.last))
		ch.Rows = append(ch.Rows, ChangeRow{ID: p.id, Label: p.label, Line: p.line, Last: p.last, This: p.this, Change: d, Percent: pct, Reason: reason})
	}
	return ch
}

// tablesLine is the footer's dated sources line for a year.
func tablesLine(year int) TablesLine {
	t := TablesLine{Year: year, Status: "final", Checked: checkedDate().Format(time.DateOnly)}
	switch year {
	case 2025:
		t.Amounts = "2025 tax amounts published by the IRS (Revenue Procedure 2024-40, changed by Public Law 119-21)"
	case 2026:
		t.Amounts = "2026 tax amounts published by the IRS (Revenue Procedure 2025-32, Notice 2025-67)"
	default:
		t.Status, t.Estimated = "estimate", true
		t.Amounts = fmt.Sprintf("%d amounts are SerieX estimates until the IRS publishes them", year)
	}
	t.Forms = formsStatusWords(year)
	t.Text = fmt.Sprintf("%s · %s · checked %s", t.Amounts, t.Forms, dateWords(checkedDate()))
	return t
}

package strategies

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"seriextax/internal/apperr"
	"seriextax/internal/calc"
	"seriextax/internal/engine"
	"seriextax/internal/model"
	"seriextax/internal/workpaper"
)

// S14 · Compare filing jointly and separately, and head of household when
// allowed (final-ux 6). No controls: both ways are figured with the same
// calculator, on your return with the plan's "what if" facts; the card
// changes nothing in the plan (a plan is one return), and "Use on the
// return" ("Did it?") sets the filing status that costs less in Details.
//
// Params: none ({}).
//
// The separate returns come from the workpaper's split (each spouse's own
// items, joint items as Details > Joint items says, half each by default)
// and follow the rules the card states: when one spouse itemizes the other
// must too (Internal Revenue Code 63(c)(6)(A)), so the two returns either
// both take the standard deduction or both itemize, whichever costs less;
// each child is claimed on the return that saves the most (parents filing
// separately choose who claims a child they both could; other dependents
// stay on the taxpayer's return); the calculator applies the separate-return
// rules (no tips, overtime or senior deduction, no education credits, the
// earned income credit only after living apart). A married taxpayer who
// lived apart from the spouse all year and paid more than half the cost of
// the home of a child who lived there more than half the year is also tried
// as head of household. Community property states split income by state
// rules SerieX doesn't cover (finding P09): the card says so.
type s14Params struct{}

func init() {
	engine.RegisterSeparateTax(func(ctx context.Context, run *engine.Run) (int64, int64, error) {
		cmp, err := compareFiling(ctx, run)
		if err != nil {
			return 0, 0, err
		}
		if cmp == nil || len(cmp.separate.returns) != 2 {
			return 0, 0, fmt.Errorf("the separate returns could not be compared")
		}
		return cmp.separate.returns[0].tax, cmp.separate.returns[1].tax, nil
	})
	Register(Def{
		Type:   "s14",
		Title:  "Compare filing jointly and separately",
		Search: []string{"filing status", "married", "jointly", "joint", "separately", "separate", "mfs", "mfj", "head of household"},
		Offers: s14Offers,
		Apply:  s14Apply,
	})
}

// s14ChildRelations are the relationships that can make a qualifying child
// (Internal Revenue Code 152(c)(2)), the dependents parents filing
// separately may choose to claim on either return.
var s14ChildRelations = map[string]bool{
	"son": true, "daughter": true, "stepson": true, "stepdaughter": true, "fosterChild": true,
	"brother": true, "sister": true, "halfBrother": true, "halfSister": true, "stepbrother": true,
	"stepsister": true, "grandchild": true, "niece": true, "nephew": true,
}

// filingReturn is one return of a way to file.
type filingReturn struct {
	person    string // "taxpayer", "spouse", or "" for the joint return
	status    string // "mfj", "mfs" or "hoh"
	tax       int64  // total tax less refundable credits
	deduction string // "standard" or "itemized"
	claims    []string
}

// filingWay is one way to file: the joint return, or two returns.
type filingWay struct {
	status  string // "mfj", "mfs" or "hoh" (the taxpayer as head of household)
	tax     int64  // all its returns together
	returns []filingReturn
	// itemizeBoth: the separate returns both itemize because one of them
	// must (the spouse "itemizes" on the other's return).
	itemizeBoth bool
	// assign says which return claims each child (dependent id -> "taxpayer"
	// or "spouse").
	assign map[string]string
}

// filingComparison compares the ways a married couple can file.
type filingComparison struct {
	current  string // the return's filing status
	ways     []filingWay
	best     filingWay
	joint    filingWay
	separate filingWay
	notes    []string
}

// way finds a way by status.
func (c *filingComparison) way(status string) (filingWay, bool) {
	for _, w := range c.ways {
		if w.status == status {
			return w, true
		}
	}
	return filingWay{}, false
}

func s14NetTax(r *calc.Result) int64 { return r.Summary.TotalTax - r.Summary.RefundableCredits }

// s14StandardOnly is a separate return that takes the standard deduction: its
// itemized deductions are left out, except the cash gifts line 12f counts.
func s14StandardOnly(in calc.Input) calc.Input {
	c := engine.CloneInput(in)
	ch := c.Itemized.Charity
	c.Itemized = calc.ItemizedItems{Charity: calc.CharityItems{Cash50: ch.Cash50, NotForLine12f: ch.NotForLine12f}}
	c.SpouseItemizes = false
	return c
}

// s14Married reports whether the return can compare filing jointly and
// separately: a spouse in People and a joint or separate return.
func s14Married(e *Env) bool {
	return e.Data().People.Spouse != nil && e.Run.Work.Separate != nil && (e.Status == "mfj" || e.Status == "mfs" || e.Status == "hoh") && s14HasSpousesFacts(e.Run)
}

// On a separate return the household may hold only this filer's papers.
// Missing spouse facts cannot be treated as a spouse with no income.
func s14HasSpousesFacts(run *engine.Run) bool {
	if run.Input.FilingStatus == "mfj" || run.Data.Sections.Profile.SpouseNoIncome {
		return true
	}
	for _, d := range run.Data.Documents {
		if d.Owner == model.PersonSpouse {
			return true
		}
	}
	for _, b := range run.Data.Sections.Business.Businesses {
		if b.Owner == model.PersonSpouse {
			return true
		}
	}
	return false
}

// compareFiling figures the ways the couple of a run can file. It returns
// nil when the run isn't a married couple's joint or separate return.
func compareFiling(ctx context.Context, run *engine.Run) (*filingComparison, error) {
	if run == nil || run.Work == nil || run.Work.Separate == nil || run.Data == nil || run.Data.People.Spouse == nil {
		return nil, nil
	}
	status := run.Input.FilingStatus
	if (status != "mfj" && status != "mfs" && status != "hoh") || !s14HasSpousesFacts(run) {
		return nil, nil
	}
	cmp := &filingComparison{current: status}
	for _, n := range run.Work.Separate.Notes {
		if !strings.HasPrefix(n.Message, "Every dependent is claimed on the taxpayer's separate return") {
			cmp.notes = append(cmp.notes, n.Message)
		}
	}
	compute := func(ins ...calc.Input) ([]*calc.Result, error) {
		res, errs := run.ComputeMany(ctx, ins)
		for _, err := range errs {
			if err != nil {
				return nil, err
			}
		}
		return res, nil
	}

	// the joint return: the run itself, or the household's data figured jointly
	joint := run.Calc
	if status != "mfj" {
		d := *run.Data
		d.Sections.Profile.FilingStatus = "mfj"
		d.Sections.Profile.Dependents = append([]model.DependentYear(nil), d.Sections.Profile.Dependents...)
		for i := range d.Sections.Profile.Dependents {
			if d.Sections.Profile.Dependents[i].ClaimedBySpouse {
				d.Sections.Profile.Dependents[i].NotClaimed = false
			}
		}
		w, err := workpaper.Build(d)
		if err != nil {
			return nil, err
		}
		res, err := compute(w.Input)
		if err != nil {
			return nil, err
		}
		joint = res[0]
	}
	jw := filingWay{status: "mfj", tax: s14NetTax(joint), returns: []filingReturn{{status: "mfj", tax: s14NetTax(joint), deduction: joint.Summary.DeductionKind}}}
	cmp.joint = jw
	cmp.ways = append(cmp.ways, jw)

	// the separate returns: every split of the children, each way of the
	// itemizing rule
	var kids []string
	for _, dep := range run.Data.People.Dependents {
		if s14ChildRelations[dep.Relationship] && s14Movable(run, dep.ID) {
			kids = append(kids, dep.ID)
		}
	}
	splits := s14Splits(kids)
	type cand struct {
		assign map[string]string
		tp, sp calc.Input
	}
	var cands []cand
	var ins []calc.Input
	for _, a := range splits {
		sep := run.Work.SeparateReturns(a)
		if sep == nil {
			return nil, nil
		}
		cands = append(cands, cand{assign: a, tp: sep.Taxpayer, sp: sep.Spouse})
		ins = append(ins, sep.Taxpayer, sep.Spouse)
	}
	auto, err := compute(ins...)
	if err != nil {
		return nil, err
	}
	best := filingWay{status: "mfs"}
	found := false
	consider := func(c cand, tp, sp *calc.Result, both bool) {
		w := filingWay{status: "mfs", tax: s14NetTax(tp) + s14NetTax(sp), itemizeBoth: both, assign: c.assign,
			returns: []filingReturn{
				{person: model.PersonTaxpayer, status: "mfs", tax: s14NetTax(tp), deduction: tp.Summary.DeductionKind, claims: s14Claims(c.tp)},
				{person: model.PersonSpouse, status: "mfs", tax: s14NetTax(sp), deduction: sp.Summary.DeductionKind, claims: s14Claims(c.sp)},
			}}
		// a lower tax wins; on a tie, the split that moves fewer children
		if !found || w.tax < best.tax || (w.tax == best.tax && s14Moved(w.assign) < s14Moved(best.assign)) {
			best = w
			found = true
		}
	}
	var mixed []int
	for i, c := range cands {
		tp, sp := auto[2*i], auto[2*i+1]
		if tp.Summary.DeductionKind == sp.Summary.DeductionKind {
			consider(c, tp, sp, false)
			continue
		}
		mixed = append(mixed, i)
	}
	if len(mixed) > 0 {
		// one itemizes and the other doesn't: the law makes both itemize, or
		// both can take the standard deduction
		var more []calc.Input
		for _, i := range mixed {
			c := cands[i]
			tpI, spI := engine.CloneInput(c.tp), engine.CloneInput(c.sp)
			tpI.SpouseItemizes, spI.SpouseItemizes = true, true
			more = append(more, tpI, spI, s14StandardOnly(c.tp), s14StandardOnly(c.sp))
		}
		res, err := compute(more...)
		if err != nil {
			return nil, err
		}
		for j, i := range mixed {
			c := cands[i]
			consider(c, res[4*j], res[4*j+1], true)
			if res[4*j+2].Summary.DeductionKind == "standard" && res[4*j+3].Summary.DeductionKind == "standard" {
				consider(c, res[4*j+2], res[4*j+3], false)
			}
		}
	}
	if found {
		cmp.separate = best
		cmp.ways = append(cmp.ways, best)
	}

	// head of household for the taxpayer, when the household's answers allow it
	if hw, ok, err := s14HeadOfHousehold(run, kids, compute); err != nil {
		return nil, err
	} else if ok {
		cmp.ways = append(cmp.ways, hw)
	}
	cmp.best = cmp.ways[0]
	for _, w := range cmp.ways[1:] {
		if w.tax < cmp.best.tax {
			cmp.best = w
		}
	}
	return cmp, nil
}

// s14HeadOfHousehold tries the taxpayer as head of household and the spouse
// filing separately: a married person "considered unmarried" (lived apart
// from the spouse the last 6 months of the year, paid more than half the
// cost of keeping up the home, which was the main home of their child for
// more than half the year). The household's answers cover the taxpayer only:
// lived apart all year, paid over half the home's cost, and a child who lived
// with them more than 6 months.
func s14HeadOfHousehold(run *engine.Run, kids []string, compute func(...calc.Input) ([]*calc.Result, error)) (filingWay, bool, error) {
	pr := run.Data.Sections.Profile
	if (!pr.LivedApartAllYear && !pr.LivedApartLast6Months) || pr.PaidOverHalfHomeCost == nil || !*pr.PaidOverHalfHomeCost {
		return filingWay{}, false, nil
	}
	assign := map[string]string{}
	home := false
	for _, k := range kids {
		assign[k] = model.PersonSpouse
		for _, dy := range pr.Dependents {
			if dy.Person == k && dy.MonthsLivedWithYou > 6 && !dy.NotClaimed {
				assign[k] = model.PersonTaxpayer
				home = true
			}
		}
	}
	if !home {
		return filingWay{}, false, nil
	}
	sep := run.Work.SeparateReturns(assign)
	if sep == nil {
		return filingWay{}, false, nil
	}
	tp := engine.CloneInput(sep.Taxpayer)
	tp.FilingStatus = "hoh"
	tp.Spouse = nil
	tp.SpouseItemizes, tp.SpouseNoIncomeNotFiling = false, false
	res, err := compute(tp, sep.Spouse)
	if err != nil {
		return filingWay{}, false, err
	}
	w := filingWay{status: "hoh", tax: s14NetTax(res[0]) + s14NetTax(res[1]), assign: assign, returns: []filingReturn{
		{person: model.PersonTaxpayer, status: "hoh", tax: s14NetTax(res[0]), deduction: res[0].Summary.DeductionKind, claims: s14Claims(tp)},
		{person: model.PersonSpouse, status: "mfs", tax: s14NetTax(res[1]), deduction: res[1].Summary.DeductionKind, claims: s14Claims(sep.Spouse)},
	}}
	return w, true, nil
}

// s14Splits are the ways to split the children between the two separate
// returns: every way for up to 4, else all on one return, all on the other,
// and each child alone on the spouse's.
func s14Splits(kids []string) []map[string]string {
	if len(kids) <= 4 {
		var out []map[string]string
		for mask := 0; mask < 1<<len(kids); mask++ {
			a := map[string]string{}
			for i, k := range kids {
				a[k] = model.PersonTaxpayer
				if mask&(1<<i) != 0 {
					a[k] = model.PersonSpouse
				}
			}
			out = append(out, a)
		}
		return out
	}
	all := func(p string) map[string]string {
		a := map[string]string{}
		for _, k := range kids {
			a[k] = p
		}
		return a
	}
	out := []map[string]string{all(model.PersonTaxpayer), all(model.PersonSpouse)}
	for _, k := range kids {
		a := all(model.PersonTaxpayer)
		a[k] = model.PersonSpouse
		out = append(out, a)
	}
	return out
}

// s14Claims are the first names of the dependents a return claims.
func s14Claims(in calc.Input) []string {
	var out []string
	for _, d := range in.Dependents {
		if n := strings.TrimSpace(d.Name); n != "" {
			out = append(out, n)
		}
	}
	return out
}

// s14Moved counts the children a split puts on the spouse's return.
func s14Moved(assign map[string]string) int {
	n := 0
	for _, who := range assign {
		if who == model.PersonSpouse {
			n++
		}
	}
	return n
}

// s14Movable reports whether a child may go on either separate return: claimed
// this year, and not under a Form 8332 release (finding P06).
func s14Movable(run *engine.Run, id string) bool {
	for _, dy := range run.Data.Sections.Profile.Dependents {
		if dy.Person == id {
			return (!dy.NotClaimed || dy.ClaimedBySpouse) && dy.Custody == ""
		}
	}
	return true
}

// ---------------------------------------------------------------------------
// The card

func s14Offers(e *Env) []Offer {
	if !s14Married(e) {
		return []Offer{{Title: "Compare filing jointly and separately", Fit: "doesntFit", Why: notMarriedWords(e)}}
	}
	return []Offer{{Title: "Compare filing jointly and separately", Params: s14Params{}, Fit: "fits", FilingTime: true}}
}

func notMarriedWords(e *Env) string {
	if e.Data().People.Spouse == nil {
		return "Filing jointly or separately is for married couples, and People has no spouse."
	}
	if !s14HasSpousesFacts(e.Run) {
		return "Add your spouse's income and deductions to compare both returns, or confirm in Details that your spouse had no income. Missing papers are not counted as zero income."
	}
	return fmt.Sprintf("Filing jointly or separately is for married couples; this return files as %s (Details, People and filing status).", filingStatusWords(e.Status))
}

func filingStatusWords(st string) string {
	switch st {
	case "mfj":
		return "married filing jointly"
	case "mfs":
		return "married filing separately"
	case "hoh":
		return "head of household"
	case "qss":
		return "qualifying surviving spouse"
	}
	return "single"
}

// s14Rules are the rules the card says (final-ux 6).
const s14Rules = "Rules: if one of you itemizes, the other must too; the tips, overtime and senior deductions need a joint return; education credits aren't allowed when filing separately; community property states aren't covered."

func s14Apply(st *Stack, it *Item) error {
	e := st.Env
	var p s14Params
	if err := DecodeParams(it, &p); err != nil {
		return err
	}
	it.Card.Title = "Compare filing jointly and separately"
	it.Card.Description = "SerieX figures your return both ways with the same calculator: one joint return, or a separate return for each of you."
	it.Short = "Filing status"
	it.Words = "Compare filing jointly and separately"
	d := &it.Card.Details
	d.WhatHappens = "Nothing changes in the plan: SerieX figures the joint return and the separate returns side by side. Each of you reports your own income and deductions on a separate return; joint items are split as Details (Joint items) says, half each unless you change it; each child is claimed on the return that saves the most."
	d.MoneyMoves = "Nothing moves until you file. Filing separately, each of you pays your own tax or gets your own refund, and each signs only your own return."
	d.Watch = "When one of you itemizes, the other must too. The tips, overtime and senior deductions need a joint return; education credits aren't allowed when filing separately; the earned income credit needs a joint return unless you lived apart the last 6 months of the year. A joint return can be changed to separate returns only until the due date. SerieX prepares one return per household: filing separately, it prepares the taxpayer's return, and the spouse's needs a household file of its own."
	d.WorthItWhen = "One of you has large medical costs or other deductions that shrink with income, or you each want to answer only for your own return."
	d.Rules = []engine.RuleLink{
		{Text: "Married people may file one joint return or two separate returns; a married person who lived apart from the spouse the last 6 months of the year and kept up the home of a child may file as head of household",
			Source: fmt.Sprintf("Publication 501 (%d), Filing Status", min(e.Year, 2025)), URL: "https://www.irs.gov/pub/irs-pdf/p501.pdf", Checked: e.Checked},
		{Text: "Married filing separately: if one spouse itemizes the other must; credits and deductions not allowed on separate returns",
			Source: "Publication 504, Divorced or Separated Individuals; Internal Revenue Code 63(c)(6)(A)", URL: "https://www.irs.gov/pub/irs-pdf/p504.pdf", Checked: e.Checked},
		{Text: "Community property states (Arizona, California, Idaho, Louisiana, Nevada, New Mexico, Texas, Washington, Wisconsin) split income between separate returns by state rules",
			Source: "Publication 555, Community Property", URL: "https://www.irs.gov/pub/irs-pdf/p555.pdf", Checked: e.Checked},
	}
	if !s14Married(e) {
		it.Card.Fit = engine.Fit{State: "doesntFit", Reason: notMarriedWords(e)}
		return nil
	}
	it.Card.Fit = engine.Fit{State: "fits"}
	it.Card.Room = s14Rules
	it.Card.Deadline = e.Deadline(e.FileDate(), "when you file")
	it.Card.How = "Both ways are figured below. Use on the return sets the filing status that costs less in Details."
	it.Card.FilingTime = true
	chosen := ""
	it.DidIt = &DidItWrite{
		Section: model.SectionProfile,
		Choice:  true,
		What: func(int64) string {
			return "Filing status: " + filingStatusWords(chosen) + " (People and filing status)"
		},
		Add: func(e *Env, saved json.RawMessage, _ int64, _ time.Time, _ string) (any, error) {
			cmp, err := compareFiling(context.Background(), e.Base)
			if err != nil {
				return nil, err
			}
			if cmp == nil {
				return nil, apperr.Validation("strategy", "%s", notMarriedWords(e))
			}
			if cmp.best.status == cmp.current {
				return nil, apperr.Conflict("Your return already files as %s, which costs the least.", filingStatusWords(cmp.current))
			}
			var pr model.Profile
			if err := decodeSection(saved, &pr, "profile"); err != nil {
				return nil, err
			}
			chosen = cmp.best.status
			pr.FilingStatus = chosen
			for i := range pr.Dependents {
				dy := &pr.Dependents[i]
				if owner, ok := cmp.best.assign[dy.Person]; ok {
					dy.ClaimedBySpouse = owner == model.PersonSpouse
					dy.NotClaimed = dy.ClaimedBySpouse
				} else if chosen == "mfj" && dy.ClaimedBySpouse {
					dy.NotClaimed, dy.ClaimedBySpouse = false, false
				}
			}
			switch chosen {
			case "mfs":
				// the spouse itemizing makes the taxpayer's separate return itemize
				pr.SpouseItemizes = cmp.best.returns[1].deduction == "itemized"
			case "hoh":
				if pr.QualifyingPerson == "" {
					for _, dep := range e.Data().People.Dependents {
						if cmp.best.assign[dep.ID] == model.PersonTaxpayer && pr.QualifyingPerson == "" {
							pr.QualifyingPerson = dep.ID
						}
					}
				}
			}
			return pr, nil
		},
	}
	it.Follow = s14Follow
	it.Finish = s14Finish
	return nil
}

// wayWords describes one way to file: "Separate returns: Harold $24,277 +
// Maria $7,415 = $31,692 (both take the standard deduction; Harold claims
// Leo and Sofia)".
func wayWords(e *Env, w filingWay) string {
	if w.status == "mfj" {
		return fmt.Sprintf("Joint return: %s", s14TaxWords(w.tax))
	}
	var parts, claims []string
	deds := map[string]bool{}
	for _, r := range w.returns {
		label := s14Name(e, r.person)
		if r.status == "hoh" {
			label += " as head of household"
		}
		parts = append(parts, fmt.Sprintf("%s %s", label, s14TaxWords(r.tax)))
		deds[r.deduction] = true
		if len(r.claims) > 0 {
			claims = append(claims, fmt.Sprintf("%s claims %s", s14Name(e, r.person), JoinWords(r.claims)))
		}
	}
	title := "Separate returns"
	if w.status == "hoh" {
		title = "Head of household and a separate return"
	}
	s := fmt.Sprintf("%s: %s = %s", title, strings.Join(parts, " + "), s14TaxWords(w.tax))
	var notes []string
	switch {
	case len(deds) == 1 && deds["itemized"] && w.itemizeBoth:
		notes = append(notes, "both itemize, because one of you must when the other does")
	case len(deds) == 1 && deds["itemized"]:
		notes = append(notes, "both itemize")
	case len(deds) == 1:
		notes = append(notes, "both take the standard deduction")
	}
	notes = append(notes, claims...)
	if len(notes) > 0 {
		s += " (" + strings.Join(notes, "; ") + ")"
	}
	return s
}

func s14Name(e *Env, person string) string {
	if p := e.person(person); p != nil && strings.TrimSpace(p.FirstName) != "" {
		return p.FirstName
	}
	if person == model.PersonSpouse {
		return "Your spouse"
	}
	return "You"
}

func s14TaxWords(tax int64) string {
	if tax < 0 {
		return "−" + Money(-tax)
	}
	return Money(tax)
}

// s14Headline says the comparison in one sentence: "Filing separately
// costs $540 more for this household."
func s14Headline(cmp *filingComparison) string {
	sep, okSep := cmp.way("mfs")
	j := cmp.joint
	if cmp.best.status == "hoh" {
		return fmt.Sprintf("Head of household with a separate return saves %s for this household", Money(j.tax-cmp.best.tax))
	}
	if !okSep {
		return "Only the joint return could be figured"
	}
	switch d := sep.tax - j.tax; {
	case d > 0 && cmp.current == "mfs":
		return fmt.Sprintf("Filing jointly would save %s for this household", Money(d))
	case d > 0:
		return fmt.Sprintf("Filing separately costs %s more for this household", Money(d))
	case d < 0:
		return fmt.Sprintf("Filing separately saves %s for this household", Money(-d))
	}
	return "Filing jointly and separately come to the same tax"
}

// s14Finish figures the comparison on the plan's start (your return with
// the plan's "what if" facts) and writes the card.
func s14Finish(f *Finished) error {
	c := f.Card
	e := f.Env
	if !s14Married(e) {
		return nil
	}
	cmp, err := compareFiling(f.Context(), e.Run)
	if err != nil {
		return err
	}
	if cmp == nil {
		return nil
	}
	c.Headline = s14Headline(cmp)
	var ws []string
	for _, w := range cmp.ways {
		ws = append(ws, wayWords(e, w))
	}
	c.How = strings.Join(ws, ". ") + ". Each amount is the total tax less refundable credits."
	c.FilingTime = cmp.best.status != cmp.current
	if c.FilingTime {
		c.How += fmt.Sprintf(" Use on the return to file as %s.", filingStatusWords(cmp.best.status))
	} else {
		c.How += fmt.Sprintf(" Your return already files as %s, the way that costs the least.", filingStatusWords(cmp.current))
	}
	words := fmt.Sprintf("joint %s · separate %s", s14TaxWords(cmp.joint.tax), s14TaxWords(cmp.separate.tax))
	if h, ok := cmp.way("hoh"); ok {
		words += fmt.Sprintf(" · head of household %s", s14TaxWords(h.tax))
	}
	c.InPlan.Words, c.OnItsOwn.Words = words, words
	c.Compare = c.Headline + "."
	if f.Before != f.Start {
		c.Compare += " Compared on your return without the plan's other moves, which aren't split between two returns."
	}
	if len(e.Data().People.Dependents) > 0 && cmp.separate.tax > 0 {
		c.Compare += " Each child is claimed on the separate return that saves the most; you choose who claims each child."
	}
	for _, n := range cmp.notes {
		if strings.Contains(n, "state rules that SerieX doesn't cover") {
			c.Notice = strings.SplitN(n, " The comparison", 2)[0]
		}
		if !strings.Contains(c.Details.Watch, n) {
			c.Details.Watch += " " + n
		}
	}
	return nil
}

// s14Follow says whether the return files the way that costs the least.
func s14Follow(e *Env) engine.FollowItem {
	fi := engine.FollowItem{Title: "Filing status", State: "open"}
	cmp, err := compareFiling(context.Background(), e.Base)
	if err != nil || cmp == nil {
		fi.Words = "Filing status: the comparison couldn't be figured"
		return fi
	}
	head := s14Headline(cmp)
	if cmp.best.status == cmp.current {
		fi.State = "done"
		fi.Words = fmt.Sprintf("Filing status: your return files as %s · %s ✓", filingStatusWords(cmp.current), s14LowerFirst(head))
		return fi
	}
	fi.DidIt = true
	fi.Words = fmt.Sprintf("Filing status: your return files as %s · %s", filingStatusWords(cmp.current), s14LowerFirst(head))
	return fi
}

func s14LowerFirst(s string) string {
	if s == "" {
		return s
	}
	return strings.ToLower(s[:1]) + s[1:]
}

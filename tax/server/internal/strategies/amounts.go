package strategies

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
	"sync"

	"seriextax/internal/calc"
	"seriextax/internal/engine"
	"seriextax/internal/taxdata"
)

// Limit is one amount a strategy uses, with its source and status. Amounts
// come from the year's tax tables (package taxdata and the forms' amount
// lists in package calc), so a card always says the same number as the
// return; the few that no table holds are in ownLimits below, with sources.
type Limit struct {
	Dollars int64
	Status  string // "final", "draft", "derived" or "estimate"
	Title   string // the source document's title: "Notice 2025-67, 2026 retirement plan and IRA limits"
	URL     string
	At      string // the place in the document: "p. 1"
	Note    string
}

// Estimated reports whether the amount is a SerieX estimate (2027).
func (l Limit) Estimated() bool { return l.Status == "estimate" }

// Words writes "$24,500", or "$25,500 est." for an estimate.
func (l Limit) Words() string {
	if l.Estimated() {
		return Money(l.Dollars) + " est."
	}
	return Money(l.Dollars)
}

// Source is the document and place, for a card's Rules and sources.
func (l Limit) Source() string {
	switch {
	case l.Title != "" && l.At != "":
		return l.Title + ", " + l.At
	case l.Title != "":
		return l.Title
	}
	return l.At
}

// Rule is the limit as a dated rule of a card's Details.
func (l Limit) Rule(text string, checked string) engine.RuleLink {
	if l.Estimated() {
		text += " (SerieX estimate: the IRS hasn't published it yet)"
	}
	return engine.RuleLink{Text: text, Source: l.Source(), URL: l.URL, Checked: checked}
}

// Phase is a phase-out range with the limit's source.
type Phase struct {
	Start, Width int64 // dollars
	Limit
}

// End is where the phase-out is complete.
func (p Phase) End() int64 { return p.Start + p.Width }

// Amounts are the limits of one tax year the strategies use.
type Amounts struct {
	Year int
	TD   *taxdata.Year

	// Workplace plans (IRC 402(g), 414(v)): the elective deferral limit
	// (also the separate 457(b) limit), the catch-up at 50 or older, the
	// catch-up at ages 60 to 63, and the prior-year Social Security wages
	// above which catch-up money must be Roth.
	Deferral, CatchUp50, CatchUp6063, RothCatchUpWages Limit
	// Self-employed plans: the annual additions limit (IRC 415(c)).
	AnnualAdditions Limit
	// IRAs: the contribution limit and the catch-up at 50 or older; the
	// deduction phase-outs for people covered at work; the Roth IRA
	// contribution phase-out.
	IRA, IRACatchUp                                             Limit
	IRACoveredSingle, IRACoveredJoint, IRASpouseCovered, IRAMFS Phase
	RothSingle, RothJoint, RothMFS                              Phase
	// Health savings accounts (IRC 223(b)): self-only and family limits and
	// the catch-up at 55 or older.
	HSASelf, HSAFamily, HSACatchUp Limit
	// The 3.8% tax on investment income starts above these (by status).
	NIIT map[string]int64
	// Giving from an IRA at 70½ or older (IRC 408(d)(8)).
	QCD Limit
}

var amountsCache sync.Map // year -> *Amounts

// AmountsFor returns the limits of a tax year.
func AmountsFor(year int) (*Amounts, error) {
	if a, ok := amountsCache.Load(year); ok {
		return a.(*Amounts), nil
	}
	a, err := loadAmounts(year)
	if err != nil {
		return nil, err
	}
	amountsCache.Store(year, a)
	return a, nil
}

func fromMeta(m taxdata.Meta, dollars int64) Limit {
	return Limit{Dollars: dollars, Status: string(m.Status), Title: m.Title, URL: m.URL, At: plainAt(m.At), Note: m.Note}
}

// fromEntry reads a calculator amount's source, a link and the place in it
// ("https://www.irs.gov/pub/irs-drop/n-25-67.pdf, pp. 4-5; IRC 408A(c)(3)",
// "https://uscode.house.gov/... sec. 408A(c)(3)"): the link, the place in
// plain words, and the document's title from the link when the entry has
// none ("Notice 2025-67"; "Internal Revenue Code section 408A(c)(3)", linked
// to that section).
func fromEntry(e taxdata.Entry, dollars int64) Limit {
	url, at := splitSource(e.Source)
	title := e.Title
	if title == "" {
		title, url, at = sourceTitle(url, at)
	} else if l := codeLink(url, at); l != "" {
		url = l
	}
	return Limit{Dollars: dollars, Status: string(e.Status), Title: title, URL: url, At: plainAt(at), Note: e.Note}
}

// codeLink links a place in the Internal Revenue Code ("sec. 402(g)(4)") to
// its section on uscode.house.gov ("" for other links).
func codeLink(url, at string) string {
	if !strings.Contains(url, "uscode.house.gov") {
		return ""
	}
	m := reSection.FindStringSubmatch(at)
	if m == nil {
		return ""
	}
	base := m[1]
	if i := strings.Index(base, "("); i > 0 {
		base = base[:i]
	}
	return "https://uscode.house.gov/view.xhtml?req=granuleid:USC-prelim-title26-section" + base
}

// splitSource splits a source into its link (up to the first space, comma or
// semicolon) and the place in the document after it.
func splitSource(src string) (url, at string) {
	src = strings.TrimSpace(src)
	if !strings.HasPrefix(src, "http") {
		return "", src
	}
	i := strings.IndexAny(src, " ,;")
	if i < 0 {
		return src, ""
	}
	return src[:i], strings.TrimSpace(strings.TrimLeft(src[i:], " ,;"))
}

var (
	reDocFile = regexp.MustCompile(`/(n|rp)-(\d\d)-(\d+)\.pdf$`)
	reSection = regexp.MustCompile(`^sec(?:tion|\.)\s+([0-9A-Za-z()]+)`)
)

// sourceTitle names the document of a link the calculator cites without a
// title: an IRS notice or revenue procedure by its number, the Internal
// Revenue Code by its section, with a link to that section.
func sourceTitle(url, at string) (title, link, place string) {
	if m := reDocFile.FindStringSubmatch(url); m != nil {
		kind := "Notice"
		if m[1] == "rp" {
			kind = "Revenue Procedure"
		}
		return fmt.Sprintf("%s 20%s-%s", kind, m[2], m[3]), url, at
	}
	if strings.Contains(url, "uscode.house.gov") {
		if m := reSection.FindStringSubmatch(at); m != nil {
			return "Internal Revenue Code section " + m[1], codeLink(url, at), strings.TrimSpace(strings.TrimLeft(strings.TrimPrefix(at, m[0]), " ,;"))
		}
		return "Internal Revenue Code", url, at
	}
	return "", url, at
}

// plainAt spells out the short forms a source's place may use: "pp. 4-5;
// Internal Revenue Code section 408A(c)(3)", "section 402(g)(4)".
func plainAt(at string) string {
	at = strings.ReplaceAll(at, "IRC ", "Internal Revenue Code section ")
	if strings.HasPrefix(at, "sec. ") {
		at = "section " + at[len("sec. "):]
	}
	return strings.ReplaceAll(at, " sec. ", " section ")
}

func loadAmounts(year int) (*Amounts, error) {
	td, err := taxdata.For(year)
	if err != nil {
		return nil, err
	}
	a := &Amounts{Year: year, TD: td, NIIT: map[string]int64{}}
	ad := td.Adjustments
	a.IRA = fromMeta(ad.IRALimit.Meta, ad.IRALimit.Value.Dollars())
	a.IRACatchUp = fromMeta(ad.IRACatchUp.Meta, ad.IRACatchUp.Value.Dollars())
	po := ad.IRAPhaseOut.Value
	ph := func(r taxdata.PhaseRange) Phase {
		return Phase{Start: r.Start.Dollars(), Width: r.Width.Dollars(), Limit: fromMeta(ad.IRAPhaseOut.Meta, 0)}
	}
	a.IRACoveredSingle, a.IRACoveredJoint, a.IRASpouseCovered, a.IRAMFS = ph(po.CoveredSingle), ph(po.CoveredJoint), ph(po.SpouseCovered), ph(po.MFS)

	entries := map[string]taxdata.Entry{}
	se, err := calc.SelfEmploymentAmounts(year)
	if err != nil {
		return nil, err
	}
	fa, err := calc.FormAmounts(year)
	if err != nil {
		return nil, err
	}
	for _, list := range [][]taxdata.Entry{se, fa, calc.PaymentsEntries(year)} {
		for _, e := range list {
			entries[e.Path] = e
		}
	}
	num := func(path string) (Limit, error) {
		e, ok := entries[path]
		if !ok {
			return Limit{}, fmt.Errorf("strategies: the %d tax tables have no %s", year, path)
		}
		var v json.Number
		if err := json.Unmarshal(e.Value, &v); err != nil {
			return Limit{}, fmt.Errorf("strategies: %s: %w", path, err)
		}
		f, err := v.Float64()
		if err != nil {
			return Limit{}, fmt.Errorf("strategies: %s: %w", path, err)
		}
		return fromEntry(e, int64(f)), nil
	}
	for path, dst := range map[string]*Limit{
		"selfEmployment.deferralLimit": &a.Deferral, "selfEmployment.catchUp": &a.CatchUp50,
		"selfEmployment.catchUp60to63": &a.CatchUp6063, "selfEmployment.annualAdditions": &a.AnnualAdditions,
		"forms.qcd.limit": &a.QCD,
	} {
		if *dst, err = num(path); err != nil {
			return nil, err
		}
	}
	var hsa struct {
		SelfOnly  int64 `json:"selfOnly"`
		Family    int64 `json:"family"`
		CatchUp55 int64 `json:"catchUp55"`
	}
	if e, ok := entries["hsa.limits"]; ok && json.Unmarshal(e.Value, &hsa) == nil {
		a.HSASelf, a.HSAFamily, a.HSACatchUp = fromEntry(e, hsa.SelfOnly), fromEntry(e, hsa.Family), fromEntry(e, hsa.CatchUp55)
	} else {
		return nil, fmt.Errorf("strategies: the %d tax tables have no health savings account limits", year)
	}
	var roth map[string]struct{ Start, Width int64 }
	if e, ok := entries["forms.roth.phaseOut"]; ok && json.Unmarshal(e.Value, &roth) == nil {
		rp := func(k string) Phase {
			return Phase{Start: roth[k].Start, Width: roth[k].Width, Limit: fromEntry(e, 0)}
		}
		a.RothSingle, a.RothJoint, a.RothMFS = rp("Single"), rp("Joint"), rp("MFS")
	} else {
		return nil, fmt.Errorf("strategies: the %d tax tables have no Roth IRA phase-out", year)
	}
	if e, ok := entries["forms.niit.threshold"]; !ok || json.Unmarshal(e.Value, &a.NIIT) != nil {
		return nil, fmt.Errorf("strategies: the %d tax tables have no 3.8%% tax threshold", year)
	}
	own, ok := ownLimits[year]
	if !ok {
		return nil, fmt.Errorf("strategies: no Roth catch-up wage threshold for %d", year)
	}
	a.RothCatchUpWages = own.rothCatchUpWages
	return a, nil
}

// ownLimits are the amounts no tax table of the calculator holds yet, with
// the sources the research recorded (research/tax/planning.final.json,
// planning.retirement.roth_catchup_wage_threshold): the prior-year Social
// Security wages from the plan's employer above which every catch-up dollar
// must be Roth money (IRC 414(v)(7)(A); Treas. Reg. 1.414(v)-2).
var ownLimits = map[int]struct{ rothCatchUpWages Limit }{
	2025: {Limit{Dollars: 145000, Status: "final", Title: "Notice 2024-80, 2025 retirement plan limits", URL: "https://www.irs.gov/pub/irs-drop/n-24-80.pdf", At: "p. 2",
		Note: "Notice 2023-62 sec. IV let plans keep catch-ups before tax through 2025."}},
	2026: {Limit{Dollars: 150000, Status: "final", Title: "Notice 2025-67, 2026 retirement plan and IRA limits", URL: "https://www.irs.gov/pub/irs-drop/n-25-67.pdf", At: "p. 2"}},
	2027: {Limit{Dollars: 155000, Status: "estimate", Title: "Internal Revenue Code section 414(v)(7)(E)", URL: "https://uscode.house.gov/view.xhtml?req=granuleid:USC-prelim-title26-section414",
		At: "indexing of the $145,000 base", Note: "SerieX estimate: $145,000 times the CPI-U of July-September 2026 over July-September 2023, the increase rounded down to $5,000. The IRS hadn't published it on Nov 1, 2026."}},
}

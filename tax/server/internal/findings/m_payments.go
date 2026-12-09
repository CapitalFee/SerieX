package findings

import (
	"encoding/json"
	"fmt"

	"seriextax/internal/calc"
	"seriextax/internal/engine"
	"seriextax/internal/taxdata"
	"seriextax/internal/workpaper"
)

// The M group: paying the tax on time (final-ux 5, M01 to M03).
func init() {
	Register(Group{ID: "M", Codes: []string{"M01", "M02", "M03"}, Find: payments})
}

func payments(c *Context) {
	m01Penalty(c)
	m02LastYear(c)
	m03PastDue(c)
}

// safeHarbor is the estimated tax rule of the year (Internal Revenue Code
// section 6654) as the calculator's Form 2210 uses it (calc.PaymentsEntries,
// "estimatedTax.safeHarbor"): 90% of this year's tax, and no penalty when the
// tax less withholding is under $1,000.
type safeHarbor struct {
	CurrentYear taxdata.Rate `json:"currentYear"`
	Minimum     int64        `json:"minimum"`
}

func safeHarborOf(year int) (safeHarbor, bool) {
	for _, e := range calc.PaymentsEntries(year) {
		if e.Path != "estimatedTax.safeHarbor" {
			continue
		}
		var h safeHarbor
		if err := json.Unmarshal(e.Value, &h); err == nil && h.Minimum > 0 && h.CurrentYear.Den > 0 {
			return h, true
		}
	}
	return safeHarbor{}, false
}

// lastYearKnown reports whether last year's adjusted gross income and total
// tax are both known (typed in "Last year in 8 numbers" or figured from last
// year's return in the file).
func lastYearKnown(ly workpaper.LastYear) bool { return ly.AGI.Known && ly.TotalTax.Known }

// notFullYear reports whether last year is marked as not a full-year return
// (or no return was filed): the safe amount is then 90% of this year's tax,
// whatever last year's numbers were (Internal Revenue Code section
// 6654(d)(1)(B)).
func notFullYear(ly workpaper.LastYear) bool { return ly.FullYearReturn != nil && !*ly.FullYearReturn }

// M01 (check): a penalty for paying too little during the year is likely.
// The calculator's Form 2210 figures it when it knows the safe amount: last
// year's tax, or no full-year return last year. It is on Form 1040 line 38
// (after any waiver asked for), and the worksheet lines ws.es.* say what was
// paid and what the safe amount is.
func m01Penalty(c *Context) {
	ly := c.Work.LastYear
	if !lastYearKnown(ly) && !notFullYear(ly) {
		return // M02 asks for the 2 numbers first
	}
	penalty, _ := c.Line("f1040:38")
	if penalty <= 0 && notFullYear(ly) && c.Input.PaymentForms.Prior == nil {
		// last year's facts didn't reach the calculator (the workpaper
		// sends them with last year's numbers only): it figured the penalty
		// with 90% of this year's tax, the rule that applies, and left it
		// off line 38
		most, _ := c.Line("f1040:ws.es.penalty")
		penalty = afterWaiver(c.Input.PaymentForms.Estimated, most)
	}
	if penalty <= 0 {
		return
	}
	safe, ok := c.Line("f1040:ws.es.required")
	if !ok {
		return
	}
	withheld, _ := c.Line("f1040:ws.es.withheld")
	estimated, _ := c.Line("f1040:ws.es.estimated")
	why := fmt.Sprintf("Payments reach %s; the safe amount is %s", Money(withheld+estimated), Money(safe))
	if f := c.Form("f1040"); f != nil && f.Text["ws.es.rule"] != "" {
		why += " (" + f.Text["ws.es.rule"] + ")"
	}
	c.Add(engine.Finding{
		ID: ID("M01", "penalty"), Code: "M01", Kind: Check,
		Title:   "You may owe a penalty for paying too little during the year.",
		Why:     why + ".",
		Next:    "see ways to avoid the penalty for paying too little during the year",
		AtStake: penalty,
		Buttons: []engine.FindingButton{Open("See ways to fix", PlanTarget(""))},
	})
}

// afterWaiver is a penalty less the waiver the household asks for (Form 2210
// box A for all of it, box B for a part, rounded to dollars as the
// calculator rounds it).
func afterWaiver(est calc.EstimatedTax, penalty int64) int64 {
	switch est.Waiver {
	case "all":
		return 0
	case "part":
		return max(penalty-(est.WaiverAmount.Cents+50)/100, 0)
	}
	return penalty
}

// M02 (check): last year's adjusted gross income or total tax is missing,
// and they decide whether a penalty applies: this year's tax less withholding
// is $1,000 or more, and what is paid during the year is under 90% of this
// year's tax (only then does the safe amount from last year's tax matter).
// The amount at stake is the most the penalty can be (the calculator's
// worksheet line ws.es.penalty, figured with 90% of this year's tax).
func m02LastYear(c *Context) {
	ly := c.Work.LastYear
	if lastYearKnown(ly) || ly.FullYearReturn != nil && !*ly.FullYearReturn {
		return
	}
	h, ok := safeHarborOf(c.Year)
	if !ok {
		return
	}
	tax, ok := c.Line("f1040:ws.es.tax")
	if !ok {
		return
	}
	withheld, _ := c.Line("f1040:ws.es.withheld")
	estimated, _ := c.Line("f1040:ws.es.estimated")
	if tax < h.Minimum || tax-withheld < h.Minimum || withheld+estimated >= h.CurrentYear.Mul(tax) {
		return
	}
	prior := c.Year - 1
	title := fmt.Sprintf("Add 2 numbers from your %d return.", prior)
	why := "They decide the penalty-free amount."
	field := "prior.agi"
	label := "Add them"
	switch {
	case ly.AGI.Known:
		title = fmt.Sprintf("Add your %d total tax.", prior)
		why, field, label = "It decides the penalty-free amount.", "prior.totalTax", "Add it"
	case ly.TotalTax.Known:
		title = fmt.Sprintf("Add your %d adjusted gross income.", prior)
		why, label = "It decides the penalty-free amount.", "Add it"
	}
	most, _ := c.Line("f1040:ws.es.penalty")
	c.Add(engine.Finding{
		ID: ID("M02", "lastYear"), Code: "M02", Kind: Check, Title: title, Why: why, AtStake: most,
		Buttons: []engine.FindingButton{Open(label, TopicTarget(workpaper.TopicLastYear, field))},
	})
}

// M03 (check): a return past its due date that isn't marked as filed. The
// due date is the filing package's: Apr 15 of the next year, or Oct 15 when
// the household asked for more time (Form 4868), moved off weekends and
// holidays.
func m03PastDue(c *Context) {
	if !c.isReturn() || c.Plan() || c.Data.Sections.Print.Filed != nil {
		return
	}
	if !c.Today().After(c.dueDate()) {
		return
	}
	c.Add(engine.Finding{
		ID: ID("M03", "pastDue"), Code: "M03", Kind: Check,
		Title:   "This return is past its due date.",
		Why:     "The IRS may charge penalties and interest for filing or paying late. SerieX doesn't work them out.",
		Next:    fmt.Sprintf("file the %d return, or mark it as filed", c.Year),
		Buttons: []engine.FindingButton{Action(ButtonMarkFiled, "Mark as filed", PrintTarget())},
	})
}

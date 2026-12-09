package findings

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"seriextax/internal/calc"
	"seriextax/internal/engine"
	"seriextax/internal/taxdata"
)

// The T group: other taxes and choices on the return (final-ux 5, T01 to
// T04).
func init() {
	Register(Group{ID: "T", Codes: []string{"T01", "T02", "T03", "T04"}, Find: taxes})
}

func taxes(c *Context) {
	t01ExtraTaxes(c)
	t02MinimumTax(c)
	t03Separate(c)
	t04Carryover(c)
}

// otherTaxRate reads a rate of the calculator's amounts of Forms 6251, 8959,
// 8960, 8606 and 5329 (calc.FormAmounts: "forms.niit.rate",
// "forms.addlMedicare.rate", "forms.excess.rate", "forms.rmd.rate"), with
// the law's rate when the list has none.
func otherTaxRate(year int, path string, law taxdata.Rate) taxdata.Rate {
	entries, err := calc.FormAmounts(year)
	if err != nil {
		return law
	}
	for _, e := range entries {
		if e.Path != path {
			continue
		}
		var r taxdata.Rate
		if json.Unmarshal(e.Value, &r) == nil && r.Den > 0 && r.Num > 0 {
			return r
		}
	}
	return law
}

// ---------------------------------------------------------------------------
// T01 (note): the 3.8% tax on net investment income (Form 8960) or the 0.9%
// Additional Medicare Tax (Form 8959) applies.

func t01ExtraTaxes(c *Context) {
	if f := c.Form("f8960"); f != nil && f.Lines["17"] > 0 {
		rate := otherTaxRate(c.Year, "forms.niit.rate", taxdata.NewRate(38, 1000))
		c.Add(engine.Finding{
			ID: ID("T01", "investmentIncome"), Code: "T01", Kind: Note,
			Title: fmt.Sprintf("The %s tax on investment income adds %s, because your income is %s over %s.",
				Percent(rate.Float()), Money(f.Lines["17"]), Money(f.Lines["15"]), Money(f.Lines["14"])),
			Buttons: []engine.FindingButton{Explain(lineRef(f, "17"))},
		})
	}
	f := c.Form("f8959")
	if f == nil {
		return
	}
	var tax int64
	line := "f1040s2:11"
	if s2 := c.Form("f1040s2"); s2 != nil {
		tax = s2.Lines["11"]
		if c.Year >= 2026 {
			tax += s2.Lines["17b"]
			if s2.Lines["11"] == 0 {
				line = "f1040s2:17b"
			}
		}
	}
	if tax <= 0 {
		return
	}
	// what is over the threshold: wages (line 6), self-employment income
	// (2025 line 12, 2026 line 17) and railroad retirement compensation
	// (2025 line 16, 2026 line 10)
	seOver, rrtaOver := "12", "16"
	if c.Year >= 2026 {
		seOver, rrtaOver = "17", "10"
	}
	over := f.Lines["6"] + f.Lines[seOver] + f.Lines[rrtaOver]
	what := "wages"
	switch {
	case f.Lines[seOver] > 0 && f.Lines["6"] > 0:
		what = "wages and self-employment income"
	case f.Lines[seOver] > 0:
		what = "self-employment income"
	case f.Lines[rrtaOver] > 0 && f.Lines["6"] == 0:
		what = "railroad retirement pay"
	}
	rate := otherTaxRate(c.Year, "forms.addlMedicare.rate", taxdata.NewRate(9, 1000))
	title := fmt.Sprintf("The %s extra Medicare tax adds %s, because your %s are %s over %s.", Percent(rate.Float()), Money(tax), what, Money(over), Money(f.Lines["5"]))
	if over <= 0 || f.Lines["5"] <= 0 {
		title = fmt.Sprintf("The %s extra Medicare tax adds %s.", Percent(rate.Float()), Money(tax))
	}
	if what == "self-employment income" || what == "railroad retirement pay" {
		title = strings.Replace(title, " are ", " is ", 1)
	}
	c.Add(engine.Finding{
		ID: ID("T01", "medicare"), Code: "T01", Kind: Note, Title: title,
		Buttons: []engine.FindingButton{Explain(line)},
	})
}

// ---------------------------------------------------------------------------
// T02 (note): the alternative minimum tax applies (Form 6251 line 11).

func t02MinimumTax(c *Context) {
	f := c.Form("f6251")
	if f == nil || f.Lines["11"] <= 0 {
		return
	}
	c.Add(engine.Finding{
		ID: ID("T02", "amt"), Code: "T02", Kind: Note,
		Title:   fmt.Sprintf("The alternative minimum tax adds %s (Form 6251 is included).", Money(f.Lines["11"])),
		Buttons: []engine.FindingButton{Explain(lineRef(f, "11"))},
	})
}

// ---------------------------------------------------------------------------
// T03 (note, or save when separate returns cost less): filing jointly
// compared with filing separately. Both separate returns come from the
// workpaper's joint split (each joint item half each unless Joint items says
// otherwise) and run through the same calculator (engine Run.Separate,
// cached). It is left out in a community property state, where separate
// returns split income by state rules SerieX doesn't cover (finding P09),
// and in a plan whose moves change the return: its separate returns would
// need the moves too.

func t03Separate(c *Context) {
	if c.Plan() && engine.InputKey(c.Input) != engine.InputKey(c.Work.Input) {
		return
	}
	if communityProperty[strings.ToUpper(strings.TrimSpace(c.Data.Sections.Profile.Address.State))] != "" {
		return
	}
	cmp, err := c.Run.Separate(context.Background())
	if err != nil || cmp == nil {
		return
	}
	f := engine.Finding{
		ID: ID("T03", "separate"), Code: "T03", Kind: Note, Title: cmp.Words,
		Buttons: []engine.FindingButton{Open("See both", StrategyTarget("s14"))},
	}
	if cmp.Difference < 0 {
		f.Kind, f.AtStake = Save, -cmp.Difference
		f.Next = "see whether filing separately suits you"
		f.Buttons = append(f.Buttons, NotForUs())
	}
	c.Add(f)
}

// ---------------------------------------------------------------------------
// T04 (note): capital losses carry to next year (the calculator's Capital
// Loss Carryover Worksheet, Schedule D "ws.cloc.8" and "ws.cloc.13").

func t04Carryover(c *Context) {
	f := c.Form("f1040sd")
	if f == nil {
		return
	}
	short, long := f.Lines["ws.cloc.8"], f.Lines["ws.cloc.13"]
	if short <= 0 && long <= 0 {
		return
	}
	next := c.Year + 1
	var title string
	switch {
	case short > 0 && long > 0:
		title = fmt.Sprintf("%s of losses carries to %d: %s short term and %s long term.", Money(short+long), next, Money(short), Money(long))
	case short > 0:
		title = fmt.Sprintf("%s of losses carries to %d, all short term.", Money(short), next)
	default:
		title = fmt.Sprintf("%s of losses carries to %d, all long term.", Money(long), next)
	}
	c.Add(engine.Finding{
		ID: ID("T04", "carryover"), Code: "T04", Kind: Note, Title: title,
		Buttons: []engine.FindingButton{Explain(lineRef(f, "21"))},
	})
}

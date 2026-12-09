package strategies

import (
	"strings"
	"testing"
	"time"

	"seriextax/internal/calc"
	"seriextax/internal/engine"
)

// TestS09Bunching: the design's card on the Ferrante household (final-ux 6
// S09): next year's $1,700 of gifts given in 2026 raise line 12f from $1,700
// to the $2,000 limit ($66 less tax at 22%), and 2027 (a copy of 2026 with
// the 2027 amounts) loses its $1,700 of cash gifts ($374 more tax). Both
// years agree with calculator runs by hand.
func TestS09Bunching(t *testing.T) {
	fx := newFixture(t, nil)
	base := fx.base(t)
	res := fx.evaluate(t, plan(strategy("b", "s09", map[string]any{})))
	c := card(t, res, "b")
	if c.Title != "Give 2027's gifts in 2026" || c.Group != "giving" || c.Fit.State != "fits" || control(t, c, "amount").Value != 1700 {
		t.Fatalf("card %q %+v", c.Title, c.Fit)
	}
	tw := c.TwoYears
	if tw == nil {
		t.Fatal("no two years on the card")
	}
	if tw.This != -66 || tw.Next != 374 || tw.Both != 308 || tw.WorthIt || !tw.Estimated || tw.Years[0] != 2026 || tw.Years[1] != 2027 ||
		tw.Assumes != "2027 assumes: the same income, investments and gifts as 2026." {
		t.Errorf("two years %+v", tw)
	}
	if !strings.HasPrefix(tw.Words, "Saves $66 now (your cash gift deduction rises from $1,700 to the $2,000 limit); costs about $374 in 2027 (no gifts left to deduct). Not worth it over two years: costs $308 more. Itemizing would still lose: $") ||
		!strings.HasSuffix(tw.Words, " against $34,200.") {
		t.Errorf("words %q", tw.Words)
	}
	if c.Headline != "Saves $66 now, costs about $374 in 2027: not worth it over two years" {
		t.Errorf("headline %q", c.Headline)
	}
	if len(c.InPlan.Cash) != 1 || c.InPlan.Cash[0].Words != "$1,700 by Dec 31, 2026" {
		t.Errorf("cash %+v", c.InPlan.Cash)
	}
	// by hand: this year with $1,700 more cash gifts; 2027 a copy without its cash gifts
	in := engine.CloneInput(base.Input)
	in.Itemized.Charity.Cash50.Cents += 170000
	hand, err := calc.Compute(in)
	if err != nil {
		t.Fatal(err)
	}
	if got := TotalTax(hand) - TotalTax(base.Calc); got != tw.This || got != c.InPlan.Tax {
		t.Errorf("this year by hand %d, card %d", got, tw.This)
	}
	n := engine.CloneInput(base.Input)
	n.Year = 2027
	n0, err := calc.Compute(n)
	if err != nil {
		t.Fatal(err)
	}
	n.Itemized.Charity.Cash50.Cents -= 170000
	n1, err := calc.Compute(n)
	if err != nil {
		t.Fatal(err)
	}
	if got := TotalTax(n1) - TotalTax(n0); got != tw.Next {
		t.Errorf("2027 by hand %d, card %d", got, tw.Next)
	}
	// the catalog doesn't suggest it: it costs more over two years
	for _, e := range fx.catalog(t).Suggested {
		if e.Type == "s09" {
			t.Errorf("bunching suggested: %+v", e)
		}
	}
	// off, it stays to compare with its own numbers
	offRes := fx.evaluate(t, plan(off(strategy("b", "s09", map[string]any{}))))
	if o := card(t, offRes, "b"); o.TwoYears == nil || o.TwoYears.Both != 308 || o.Headline != c.Headline || o.InPlan.Tax != 0 {
		t.Errorf("off card %+v %q", o.TwoYears, o.Headline)
	}
	// through a donor-advised fund line 12f doesn't count it: no saving now
	daf := card(t, fx.evaluate(t, plan(strategy("b", "s09", map[string]any{"donorAdvised": true}))), "b")
	if daf.InPlan.Tax != 0 || daf.TwoYears == nil || !strings.Contains(daf.TwoYears.Words, "(gifts to a donor-advised fund count only when you itemize)") ||
		!strings.Contains(daf.How, "donor-advised fund") {
		t.Errorf("donor-advised fund: tax %d %+v %q", daf.InPlan.Tax, daf.TwoYears, daf.How)
	}
	waterfallAddsUp(t, res)
}

// TestS09WinsWithBills: with more deductions this year (the property tax
// bill paid early above it), two years of gifts make itemizing win in 2026;
// stacked on the bill card, the two-year numbers are measured on top of it
// in both years.
func TestS09WinsWithBills(t *testing.T) {
	d := ferrante()
	d.sections["planning"] = strings.Replace(d.sections["planning"], `"unpaidBills":[]`,
		`"unpaidBills":[{"kind":"propertyTax","description":"Rest of the 2026-27 property tax bill","amount":280000,"dueDate":"2027-02-15"}]`, 1)
	fx := newFixture(t, d)
	res := fx.evaluate(t, plan(strategy("p", "s12", map[string]any{}), strategy("b", "s09", map[string]any{})))
	p, b := card(t, res, "p"), card(t, res, "b")
	if p.TwoYears == nil || b.TwoYears == nil {
		t.Fatalf("two years: %+v %+v", p.TwoYears, b.TwoYears)
	}
	if !strings.Contains(b.TwoYears.Words, "itemizing wins: $") || b.InPlan.Tax >= -66 {
		t.Errorf("bunching on top of the bill: %d %q", b.InPlan.Tax, b.TwoYears.Words)
	}
	// the two cards add up to the plan in 2026, and their 2027 parts to the
	// plan's 2027 change figured by hand
	if p.InPlan.Tax+b.InPlan.Tax != res.Result.TaxChange {
		t.Errorf("cards %d + %d, plan %d", p.InPlan.Tax, b.InPlan.Tax, res.Result.TaxChange)
	}
	n := engine.CloneInput(fx.base(t).Input)
	n.Year = 2027
	n0, _ := calc.Compute(n)
	n.Itemized.Charity.Cash50.Cents -= 170000
	n.Itemized.RealEstateTax.Cents -= 280000
	n1, _ := calc.Compute(n)
	if got := TotalTax(n1) - TotalTax(n0); got != p.TwoYears.Next+b.TwoYears.Next {
		t.Errorf("2027 by hand %d, cards %d + %d", got, p.TwoYears.Next, b.TwoYears.Next)
	}
	waterfallAddsUp(t, res)
}

// TestS09OwnNextYear: when the household has started 2027, the card measures
// next year on 2027's own data, with the gifts planned each year when 2027
// has none yet.
func TestS09OwnNextYear(t *testing.T) {
	fx := newFixture(t, nil)
	if _, err := fx.eng.StartNextYear(fx.ctx, fx.h, 2026, engine.NextYearRequest{RaisePercent: 3}); err != nil {
		t.Fatal(err)
	}
	c := card(t, fx.evaluate(t, plan(strategy("b", "s09", map[string]any{}))), "b")
	tw := c.TwoYears
	if tw == nil || tw.Assumes != "2027 assumes the gifts you plan each year ($1,700, Planning details)." || tw.Next <= 0 || !tw.Estimated {
		t.Errorf("own 2027: %+v", tw)
	}
	r27, err := fx.eng.Prepare(fx.ctx, fx.h, 2027, nil)
	if err != nil {
		t.Fatal(err)
	}
	n := engine.CloneInput(r27.Input)
	n.Itemized.Charity.Cash50 = calc.Dollars(1700)
	n0, _ := calc.Compute(n)
	n.Itemized.Charity.Cash50 = calc.Dollars(0)
	n1, _ := calc.Compute(n)
	if got := TotalTax(n1) - TotalTax(n0); got != tw.Next {
		t.Errorf("2027 by hand %d, card %d", got, tw.Next)
	}
}

// TestS09Fit: no planned gifts, after the year, and a 2027 plan (2028 can't
// be figured, so the card says so).
func TestS09Fit(t *testing.T) {
	d := ferrante()
	d.sections["planning"] = strings.Replace(d.sections["planning"], `"plannedGifts":170000`, `"plannedGifts":0`, 1)
	c := card(t, newFixture(t, d).evaluate(t, plan(strategy("b", "s09", map[string]any{"amount": 500}))), "b")
	if c.Fit.State != "doesntFit" || c.Fit.Reason != "Add the gifts to charity you plan each year in Planning details to try this." || c.InPlan.Tax != 0 || c.TwoYears != nil {
		t.Errorf("no planned gifts: %+v %d", c.Fit, c.InPlan.Tax)
	}
	late := newFixture(t, nil).at(time.Date(2027, time.January, 2, 9, 0, 0, 0, time.Local))
	c = card(t, late.evaluate(t, plan(strategy("b", "s09", map[string]any{}))), "b")
	if c.Fit.State != "tooLate" || c.InPlan.Tax != 0 {
		t.Errorf("too late: %+v", c.Fit)
	}
	fx := newFixture(t, nil)
	if _, err := fx.eng.StartNextYear(fx.ctx, fx.h, 2026, engine.NextYearRequest{RaisePercent: 3}); err != nil {
		t.Fatal(err)
	}
	// starting 2027 copies Planning details, with the gifts planned each year
	if sec, err := fx.h.Section(fx.ctx, 2027, "planning"); err != nil || !strings.Contains(string(sec.Data), `"plannedGifts":170000`) {
		t.Fatalf("2027 planning details: %v %s", err, sec.Data)
	}
	res, err := Evaluate(fx.ctx, fx.eng, fx.h, 2027, engine.PlanRequest{Name: "2027", Plan: plan(strategy("b", "s09", map[string]any{}))})
	if err != nil {
		t.Fatal(err)
	}
	c = card(t, res, "b")
	if c.Title != "Give 2028's gifts in 2027" || c.TwoYears == nil || c.TwoYears.Missing != "SerieX can't figure 2028 yet, so only 2027 is shown." || c.TwoYears.Next != 0 || c.TwoYears.WorthIt {
		t.Errorf("2027 plan: %q %+v", c.Title, c.TwoYears)
	}
	// without 2028 the catalog can't weigh it, so it isn't suggested
	cat27, err := Catalog(fx.ctx, fx.eng, fx.h, 2027)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range cat27.Suggested {
		if e.Type == "s09" || e.Type == "s12" || e.Type == "s13" {
			t.Errorf("2027 suggests a timing move: %+v", e)
		}
	}
}

package strategies

import (
	"strings"
	"testing"

	"seriextax/internal/engine"
)

// withDecemberGift adds a cash gift planned for Dec 20 to the fixture.
func withDecemberGift(d *fxData, cents string) *fxData {
	d.sections["charity"] = strings.Replace(d.sections["charity"], `"gifts": [`,
		`"gifts": [{"id":"g9","organization":"Oregon Food Bank","date":"2026-12-20","kind":"cash","amount":`+cents+`},`, 1)
	return d
}

// TestS10StockWhenItemizing: on a return that itemizes, $3,000 of the S&P
// 500 fund given instead of the December cash gift keeps the deduction, adds
// a Form 8283 row, and $1,227 of gain is never taxed.
func TestS10StockWhenItemizing(t *testing.T) {
	fx := newFixture(t, withDecemberGift(withInvestments(itemizing(ferrante())), "300000"))
	base := fx.base(t)
	if !itemizes(base.Calc) {
		t.Fatal("the fixture should itemize")
	}
	res := fx.evaluate(t, plan(strategy("s", "s10", map[string]any{})))
	c := card(t, res, "s")
	if c.Fit.State != "fits" || c.Group != "giving" || control(t, c, "amount").Value != 3000 || c.InPlan.Tax != 0 || len(c.InPlan.Cash) != 0 {
		t.Fatalf("card %+v %+v", c.Fit, c.InPlan)
	}
	// the S&P 500 fund: $88,500 worth, $36,200 of gain; $3,000 of it carries $1,227 of gain
	if !contains(c.Room, "Room: $3,000 of cash gifts still to come in 2026; $88,500 of investments held more than a year that gained (Planning details).",
		"The stock given cost $1,773, so $1,227 of gain is never taxed.") {
		t.Errorf("room %q", c.Room)
	}
	if !contains(c.How, "move $3,000 of shares straight to the charity by Dec 31, 2026", "part of S&P 500 Index Fund ($1,227 of its $36,200 gain, long term)") {
		t.Errorf("how %q", c.How)
	}
	yr, err := fx.eng.Year(fx.ctx, fx.h, fx.year, &engine.PlanRequest{Plan: plan(strategy("s", "s10", map[string]any{}))})
	if err != nil {
		t.Fatal(err)
	}
	if linesOf(yr, "f1040sa:11") != linesOf(base.Result, "f1040sa:11")-3000 || linesOf(yr, "f1040sa:12") != linesOf(base.Result, "f1040sa:12")+3000 {
		t.Errorf("Schedule A lines 11 and 12: %d %d (were %d %d)", linesOf(yr, "f1040sa:11"), linesOf(yr, "f1040sa:12"),
			linesOf(base.Result, "f1040sa:11"), linesOf(base.Result, "f1040sa:12"))
	}
	f8283 := false
	for _, f := range yr.Forms {
		f8283 = f8283 || f.ID == "f8283"
	}
	if !f8283 {
		t.Error("no Form 8283 for the gift of stock")
	}
	waterfallAddsUp(t, res)
}

// TestS10StandardDeduction: on the Ferrante return (standard deduction with
// line 12f) the catalog says it doesn't fit, with the cost in the design's
// words; in a plan with a gift still to come the card shows that cost.
func TestS10StandardDeduction(t *testing.T) {
	fx := newFixture(t, withInvestments(ferrante()))
	var s10 *engine.CatalogEntry
	cat := fx.catalog(t)
	for i, e := range cat.DoesntFit {
		if e.Type == "s10" {
			s10 = &cat.DoesntFit[i]
		}
	}
	if s10 == nil || s10.Fit.Reason != "You don't itemize, and the deduction for people who don't itemize counts only cash. Giving stock instead of cash would cost about $374." {
		t.Errorf("catalog: %+v", s10)
	}
	// the gifts in Details were given already: nothing left to replace
	c := card(t, fx.evaluate(t, plan(strategy("s", "s10", map[string]any{}))), "s")
	if c.Fit.State != "doesntFit" || !strings.HasPrefix(c.Fit.Reason, "No cash gifts are left to give in 2026") || c.InPlan.Tax != 0 {
		t.Errorf("no gifts to come: %+v %d", c.Fit, c.InPlan.Tax)
	}
	// a $1,000 gift to come: cash gifts $2,700, line 12f capped at $2,000;
	// as stock, line 12f falls to $1,700: it costs 22% of $300
	fx2 := newFixture(t, withDecemberGift(withInvestments(ferrante()), "100000"))
	c = card(t, fx2.evaluate(t, plan(strategy("s", "s10", map[string]any{}))), "s")
	if c.Fit.State != "fits" || !strings.HasPrefix(c.Fit.Reason, "You don't itemize") || c.InPlan.Tax != 66 || c.Headline != "Costs $66 in 2026" {
		t.Errorf("standard deduction: %+v tax %d %q", c.Fit, c.InPlan.Tax, c.Headline)
	}
	// after bunching above it, the stock can replace next year's gifts too
	b := fx2.evaluate(t, plan(strategy("b", "s09", map[string]any{}), strategy("s", "s10", map[string]any{})))
	if v := control(t, card(t, b, "s"), "amount").Max; v != 2700 {
		t.Errorf("with bunching above, room %d", v)
	}
	waterfallAddsUp(t, b)
	mustFail(t, func() error {
		_, err := Evaluate(fx.ctx, fx.eng, fx.h, fx.year, engine.PlanRequest{Plan: plan(strategy("s", "s10", map[string]any{"holding": "nope"}))})
		return err
	}(), "scenario.strategies.0.params.holding")
	mustFail(t, func() error {
		_, err := Evaluate(fx.ctx, fx.eng, fx.h, fx.year, engine.PlanRequest{Plan: plan(strategy("s", "s10", map[string]any{"holding": "emerging"}))})
		return err
	}(), "scenario.strategies.0.params.holding")
}

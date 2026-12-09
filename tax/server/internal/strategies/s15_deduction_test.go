package strategies

import (
	"encoding/json"
	"testing"

	"seriextax/internal/engine"
	"seriextax/internal/model"
)

// TestDeductionStandardWins: the Ferrante return takes the standard
// deduction with cash gifts; the card says so in the deduction meter's own
// words, and "Itemize anyway" costs what the calculator says.
func TestDeductionStandardWins(t *testing.T) {
	fx := newFixture(t, nil)
	base := fx.base(t)
	in := engine.CloneInput(base.Input)
	in.Itemized.ElectItemize = true
	cost := TotalTax(compute(t, in)) - TotalTax(base.Calc)
	if cost <= 0 {
		t.Fatalf("itemizing anyway should cost tax: %d", cost)
	}
	c := card(t, fx.evaluate(t, plan(strategy("d", "s15", map[string]any{}))), "d")
	if c.Title != "Itemize or take the standard deduction" || c.Fit.State != "fits" || c.Group != "filing" || c.FilingTime ||
		c.Headline != "The standard deduction with cash gifts wins by $3,561" || c.Room != base.Result.Meter.Words+"." {
		t.Errorf("card %q headline %q room %q (meter %q)", c.Title, c.Headline, c.Room, base.Result.Meter.Words)
	}
	if c.Compare != "Your return takes the standard deduction with cash gifts ($33,900): it is $3,561 more than your itemized deductions ($30,339). Itemizing anyway would cost $"+Num(cost)+" more tax." {
		t.Errorf("compare %q", c.Compare)
	}
	ch := control(t, c, "choice")
	if ch.Kind != "choice" || ch.Text != "auto" || len(ch.Options) != 2 || ch.Options[1].Value != "itemize" || ch.Options[1].Words != "Costs $"+Num(cost)+" more tax in 2026." {
		t.Errorf("choice %+v", ch)
	}
	if c.InPlan.Tax != 0 {
		t.Errorf("automatic changes nothing: %+v", c.InPlan)
	}

	// itemize anyway: the cost, then "Use on the return" sets the choice
	p := plan(strategy("d", "s15", map[string]any{"choice": "itemize"}))
	c = card(t, fx.evaluate(t, p), "d")
	if c.InPlan.Tax != cost || c.Headline != "Costs $"+Num(cost)+" in 2026" || !c.FilingTime ||
		c.Compare != "Itemizing anyway costs $"+Num(cost)+": your itemized deductions ($30,339) are $3,561 less than the standard deduction with cash gifts ($33,900)." {
		t.Errorf("itemize anyway: tax %d headline %q compare %q", c.InPlan.Tax, c.Headline, c.Compare)
	}
	sid := fx.save(t, "State return", p)
	out, err := DidIt(fx.ctx, fx.eng, fx.h, fx.year, sid, engine.DidItRequest{Strategy: "d"})
	if err != nil {
		t.Fatal(err)
	}
	if out.Words != "Set in Details: Deduction: itemize anyway (Choices on the return) (From plan State return, added Nov 1, 2026)" {
		t.Errorf("did it %q", out.Words)
	}
	sec, err := fx.h.Section(fx.ctx, fx.year, model.SectionProfile)
	if err != nil {
		t.Fatal(err)
	}
	var pr model.Profile
	if err := json.Unmarshal(sec.Data, &pr); err != nil {
		t.Fatal(err)
	}
	now := fx.base(t)
	if pr.Deduction != "itemize" || now.Calc.Summary.DeductionKind != "itemized" || TotalTax(now.Calc) != TotalTax(base.Calc)+cost {
		t.Errorf("after: choice %q deduction %s tax %d", pr.Deduction, now.Calc.Summary.DeductionKind, TotalTax(now.Calc))
	}
	fu, err := FollowUp(fx.ctx, fx.eng, fx.h, fx.year, sid)
	if err != nil {
		t.Fatal(err)
	}
	if len(fu.Items) != 1 || fu.Items[0].State != "done" || fu.Items[0].Words != "Deduction: the plan itemizes anyway · your return does too ✓" {
		t.Errorf("follow-up %+v", fu.Items)
	}
	_, err = Evaluate(fx.ctx, fx.eng, fx.h, fx.year, engine.PlanRequest{Plan: plan(strategy("a", "s15", map[string]any{"choice": "standard"}))})
	mustFail(t, err, "scenario.strategies.0.params.choice")
}

// TestDeductionItemizingWins: the Lee return itemizes; with nothing to
// itemize the young family's card says so.
func TestDeductionItemizingWins(t *testing.T) {
	fx := newFixture(t, lee())
	base := fx.base(t)
	c := card(t, fx.evaluate(t, plan(strategy("d", "s15", map[string]any{}))), "d")
	if c.Headline != "Itemizing wins by $16,800" || c.Room != base.Result.Meter.Words+"." || control(t, c, "choice").Options[1].Words != "Itemizing already wins: no change." ||
		c.Compare != "Your return itemizes: your itemized deductions ($49,000) are $16,800 more than the standard deduction ($32,200)." {
		t.Errorf("headline %q room %q compare %q", c.Headline, c.Room, c.Compare)
	}
	young := newFixture(t, youngFamily())
	y := card(t, young.evaluate(t, plan(strategy("d", "s15", map[string]any{}))), "d")
	if control(t, y, "choice").Options[1].Words != "There is nothing to itemize." {
		t.Errorf("nothing to itemize: %+v", control(t, y, "choice").Options)
	}
}

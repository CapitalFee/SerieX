package strategies

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"seriextax/internal/calc"
	"seriextax/internal/engine"
	"seriextax/internal/model"
)

// withPayment is your return with an estimated payment made by hand.
func withPayment(t *testing.T, in calc.Input, date string, cents int64) *calc.Result {
	t.Helper()
	in = engine.CloneInput(in)
	in.PaymentForms.Estimated.Payments = append(in.PaymentForms.Estimated.Payments, calc.DatedPayment{Date: date, Amount: calc.Amount{Cents: cents}})
	in.Payments.Estimated.Cents += cents
	r, err := calc.Compute(in)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

// TestEstimatedPayment: the card starts at the 2026 Form 1040-ES voucher for
// Jan 15, 2027; the payment lowers the penalty only from the day it is
// paid, less than withholding the same money would, and the card's money
// moves agree with the same payment made by hand.
func TestEstimatedPayment(t *testing.T) {
	fx := newFixture(t, owes())
	base := fx.base(t)
	before := Penalty(base.Calc)
	voucher := Line(base.Calc, "f1040", "ws.es.voucher.4")
	if before <= 0 || voucher <= 0 {
		t.Fatalf("penalty %d voucher %d", before, voucher)
	}
	res := fx.evaluate(t, plan(strategy("p", "s17", map[string]any{})))
	c := card(t, res, "p")
	amt := control(t, c, "amount")
	date := control(t, c, "date")
	if c.Title != "Make an estimated payment" || c.Fit.State != "fits" || !c.FilingTime || amt.Value != voucher || date.Text != "2027-01-15" ||
		c.Start != "We started at the Form 1040-ES voucher for Jan 15, 2027: what is still due by then. Slide to change." {
		t.Errorf("card %q fit %+v amount %+v date %+v start %q", c.Title, c.Fit, amt, date, c.Start)
	}
	if len(date.Options) != 1 || date.Options[0].Value != "2027-01-15" || date.Options[0].Label != "Jan 15, 2027 (fourth payment)" {
		t.Errorf("date options %+v", date.Options)
	}
	if d := c.Deadline; d == nil || d.Date != "2027-01-15" || d.DaysLeft != 75 || d.Words != "Jan 15, 2027, the fourth estimated payment date · 75 days left" {
		t.Errorf("deadline %+v", d)
	}
	if c.How != "Pay $"+Num(voucher)+" to the IRS by Jan 15, 2027: online at IRS.gov/payments (choose estimated tax for 2026), or by mail with the 2026 Form 1040-ES voucher 4 (Print and file, Payments)." {
		t.Errorf("how %q", c.How)
	}
	hand := withPayment(t, base.Input, "2027-01-15", voucher*100)
	m := c.InPlan
	after := Penalty(hand)
	if m.Tax != 0 || m.Refund != Net(hand)-Net(base.Calc) || m.Refund != voucher+before-after || len(m.Cash) != 1 || m.Cash[0].Amount != voucher || m.Cash[0].By != "2027-01-15" {
		t.Errorf("money moves %+v; by hand refund %+d penalty %d", m, Net(hand)-Net(base.Calc), after)
	}
	// paid in January, it stops the penalty from growing only from then on
	if after <= 0 || after >= before {
		t.Errorf("a January payment should lower the penalty, not end it: %d to %d", before, after)
	}
	w := withExtraWithholding(t, base.Input, voucher*100)
	if c.Headline != "Lowers the penalty by $"+Num(before-after) ||
		!contains(c.Compare, "In this plan it lowers the penalty for paying too little by $"+Num(before-after)+" (to $"+Num(after)+").",
			"Withholding the same $"+Num(voucher)+" from Harold's last 4 paychecks instead", "would lower the penalty by $"+Num(before-Penalty(w))+":", payingNotice) {
		t.Errorf("headline %q compare %q", c.Headline, c.Compare)
	}
	if Penalty(w) >= after {
		t.Errorf("withholding the same money should lower the penalty more: %d against %d", Penalty(w), after)
	}
	if !contains(m.Words, "tax $0", "refund +$"+Num(m.Refund), "cash $"+Num(voucher)+" by Jan 15, 2027", "penalty −$"+Num(before-after)) {
		t.Errorf("money words %q", m.Words)
	}
	if len(res.Result.Cash) != 1 || res.Result.Cash[0].Words != "$"+Num(voucher)+" by Jan 15, 2027" {
		t.Errorf("result cash %+v", res.Result.Cash)
	}
	// the engine's run of the plan has the payment on line 26 and Form 2210
	yr, err := fx.eng.Year(fx.ctx, fx.h, fx.year, &engine.PlanRequest{Name: "Max savings", Plan: plan(strategy("p", "s17", map[string]any{}))})
	if err != nil {
		t.Fatal(err)
	}
	if linesOf(yr, "f1040:26") != voucher || linesOf(yr, "f1040:38") != after {
		t.Errorf("line 26 %d, line 38 %d", linesOf(yr, "f1040:26"), linesOf(yr, "f1040:38"))
	}

	// an earlier date lowers it more: a December payment
	dec := card(t, fx.evaluate(t, plan(strategy("p", "s17", map[string]any{"amount": voucher, "date": "2026-12-01"}))), "p")
	if Penalty(withPayment(t, base.Input, "2026-12-01", voucher*100)) != before-(dec.InPlan.Refund-voucher) || dec.InPlan.Refund <= m.Refund {
		t.Errorf("a December payment: %+v", dec.InPlan)
	}
}

// TestEstimatedPaymentDates: dates outside the year's estimated payments are
// refused; a date that has passed is too late; after Jan 15, 2027 the
// strategy is too late for 2026.
func TestEstimatedPaymentDates(t *testing.T) {
	fx := newFixture(t, owes())
	try := func(params map[string]any) error {
		_, err := Evaluate(fx.ctx, fx.eng, fx.h, fx.year, engine.PlanRequest{Plan: plan(strategy("a", "s17", params))})
		return err
	}
	mustFail(t, try(map[string]any{"date": "2027-02-01"}), "scenario.strategies.0.params.date")
	mustFail(t, try(map[string]any{"date": "2025-12-31"}), "scenario.strategies.0.params.date")
	mustFail(t, try(map[string]any{"date": "Jan 15"}), "scenario.strategies.0.params.date")
	mustFail(t, try(map[string]any{"amount": -1}), "scenario.strategies.0.params.amount")
	past := card(t, fx.evaluate(t, plan(strategy("p", "s17", map[string]any{"amount": 1000, "date": "2026-10-01"}))), "p")
	if past.Fit.State != "tooLate" || past.Fit.Reason != "Too late for this date: Oct 1, 2026 has passed. Choose a date from today to Jan 15, 2027." || past.InPlan.Refund != 0 || len(past.InPlan.Cash) != 0 {
		t.Errorf("a date that passed: %+v %+v", past.Fit, past.InPlan)
	}
	late := newFixture(t, owes()).at(time.Date(2027, time.February, 20, 9, 0, 0, 0, time.Local))
	env, err := NewEnv(late.base(t), late.base(t), engine.PlanBand{})
	if err != nil {
		t.Fatal(err)
	}
	if o := s17Offers(env); len(o) != 1 || o[0].Fit != "tooLate" || !strings.HasPrefix(o[0].Why, "Too late for 2026, try it for 2027. The last estimated payment date was Jan 15, 2027; pay what you owe with the return, by Apr 15, 2027.") {
		t.Errorf("after the last date: %+v", o)
	}
	// no penalty and a refund: nothing is needed
	ok := newFixture(t, nil)
	envOK, err := NewEnv(ok.base(t), ok.base(t), engine.PlanBand{})
	if err != nil {
		t.Fatal(err)
	}
	if o := s17Offers(envOK); o[0].Fit != "doesntFit" || !strings.HasPrefix(o[0].Why, "No penalty expected") {
		t.Errorf("no need: %+v", o)
	}
}

// TestEstimatedPaymentDidIt: "Did it? Add to my return" writes the payment
// into Details as paid, only for the planned amount; the plan then counts it
// once, and the follow-up says it is done.
func TestEstimatedPaymentDidIt(t *testing.T) {
	fx := newFixture(t, owes()).at(time.Date(2027, time.January, 10, 9, 0, 0, 0, time.Local))
	base := fx.base(t)
	voucher := Line(base.Calc, "f1040", "ws.es.voucher.4")
	sid := fx.save(t, "Max savings", plan(strategy("p", "s17", map[string]any{"amount": voucher})))
	if _, err := DidIt(fx.ctx, fx.eng, fx.h, fx.year, sid, engine.DidItRequest{Strategy: "p", Amount: voucher + 500}); err == nil {
		t.Fatal("a different amount than the plan's was added")
	} else {
		mustFail(t, err, "amount")
	}
	out, err := DidIt(fx.ctx, fx.eng, fx.h, fx.year, sid, engine.DidItRequest{Strategy: "p", Date: "2027-01-10"})
	if err != nil {
		t.Fatal(err)
	}
	if out.Section != model.SectionEstimates || out.Words != "Added to Details: $"+Num(voucher)+" estimated tax payment for 2026 (From plan Max savings, added Jan 10, 2027)" {
		t.Errorf("did it: %+v", out)
	}
	sec, err := fx.h.Section(fx.ctx, fx.year, model.SectionEstimates)
	if err != nil {
		t.Fatal(err)
	}
	var est model.Estimates
	if err := json.Unmarshal(sec.Data, &est); err != nil {
		t.Fatal(err)
	}
	if len(est.Payments) != 1 || est.Payments[0] != (model.EstimatedPayment{Date: "2027-01-10", Amount: model.Cents(voucher * 100), Status: "paid", PaidBy: "joint"}) {
		t.Errorf("estimates %+v", est)
	}
	// your return has the payment; the plan counts it once
	now := fx.base(t)
	res, err := Evaluate(fx.ctx, fx.eng, fx.h, fx.year, engine.PlanRequest{Scenario: sid})
	if err != nil {
		t.Fatal(err)
	}
	c := card(t, res, "p")
	if c.Fit.Reason != "Done: Details shows $"+Num(voucher)+" paid on Jan 10, 2027 (Estimated payments), so this step adds nothing more." || c.InPlan.Refund != 0 || len(c.InPlan.Cash) != 0 ||
		c.DidIt != "Added Jan 10, 2027" || Line(now.Calc, "f1040", "26") != voucher || res.Result.AtFiling.Amount != now.Result.ResultBox.Amount {
		t.Errorf("after did it: fit %+v did %q money %+v line 26 %d", c.Fit, c.DidIt, c.InPlan, Line(now.Calc, "f1040", "26"))
	}
	fu, err := FollowUp(fx.ctx, fx.eng, fx.h, fx.year, sid)
	if err != nil {
		t.Fatal(err)
	}
	if len(fu.Items) != 1 || fu.Items[0].State != "done" || fu.Items[0].DidIt ||
		!strings.HasPrefix(fu.Items[0].Words, "Estimated payment: planned $"+Num(voucher)+" by Jan 15, 2027 · Details shows $"+Num(voucher)+" paid, the last on Jan 10, 2027 · done ✓") {
		t.Errorf("follow-up %+v", fu.Items)
	}
	// a second "Did it?" has nothing left to add
	if _, err := DidIt(fx.ctx, fx.eng, fx.h, fx.year, sid, engine.DidItRequest{Strategy: "p"}); err == nil {
		t.Error("the payment was added twice")
	}
}

// TestEstimatedPaymentPlanningYear: 2027 vouchers wait for the 2027 Form
// 1040-ES, and the dates are the ones worked out for 2027.
func TestEstimatedPaymentPlanningYear(t *testing.T) {
	fx := newFixture(t, owes())
	if _, err := fx.eng.StartNextYear(fx.ctx, fx.h, 2026, engine.NextYearRequest{RaisePercent: 3}); err != nil {
		t.Fatal(err)
	}
	res, err := Evaluate(fx.ctx, fx.eng, fx.h, 2027, engine.PlanRequest{Name: "2027 idea", Plan: plan(strategy("p", "s17", map[string]any{"amount": 2000}))})
	if err != nil {
		t.Fatal(err)
	}
	c := card(t, res, "p")
	if !strings.Contains(c.How, "a 2027 Form 1040-ES voucher (waiting for the 2027 Form 1040-ES; the IRS usually posts it in January)") || control(t, c, "date").Text != "2027-04-15" ||
		len(control(t, c, "date").Options) != 4 || !strings.Contains(c.Details.Watch, "the 2027 Form 1040-ES isn't out yet") {
		t.Errorf("2027 card: how %q date %+v", c.How, control(t, c, "date"))
	}
	found := false
	for _, r := range c.Details.Rules {
		found = found || (strings.HasPrefix(r.Text, "Estimated payments for 2027 are due Apr 15, 2027, Jun 15, 2027, Sep 15, 2027 and Jan 18, 2028") && strings.HasSuffix(r.Text, "(worked out from the weekend and holiday rule: the IRS hasn't published them yet)"))
	}
	if !found {
		t.Errorf("rules %+v", c.Details.Rules)
	}
}

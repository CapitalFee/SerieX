package strategies

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"seriextax/internal/engine"
)

// The Roth conversion starts at the room left in the current bracket, is
// shown as a cost, raises lines 4a and 4b by the amount, and needs the IRA
// balance from Planning details.
func TestS06Conversion(t *testing.T) {
	fx := newFixture(t, nil)
	base := fx.base(t)
	res := fx.evaluate(t, plan(strategy("c", "s06", map[string]any{"person": "taxpayer"})))
	c := card(t, res, "c")
	room := base.Calc.Summary.Bracket.Room
	if amt := control(t, c, "amount"); amt.Value != room || amt.Max != 120000 || c.Start != "We started at the room left in the 22% bracket. Slide to change." {
		t.Errorf("start: %+v %q (room in the bracket %d)", amt, c.Start, room)
	}
	if c.InPlan.Tax <= 0 || c.Headline != SavesWords(c.InPlan.Tax, 2026) || c.Deadline.Date != "2026-12-31" {
		t.Errorf("cost %+v %q", c.InPlan, c.Headline)
	}
	yr, err := fx.eng.Year(fx.ctx, fx.h, fx.year, &engine.PlanRequest{Plan: plan(strategy("c", "s06", map[string]any{"person": "taxpayer", "amount": 20000}))})
	if err != nil {
		t.Fatal(err)
	}
	if got, was := linesOf(yr, "f1040:4b"), linesOf(base.Result, "f1040:4b"); got != was+20000 {
		t.Errorf("line 4b %d, was %d", got, was)
	}
	if linesOf(yr, "f8606@taxpayer:16") != 20000 {
		t.Errorf("Form 8606 line 16 %d", linesOf(yr, "f8606@taxpayer:16"))
	}
	// Harold is 62: no Medicare premium warning yet; the 5-year wait always
	if strings.Contains(c.Details.Watch, "Medicare") || !strings.Contains(c.Details.Watch, "5-year wait") {
		t.Errorf("watch %q", c.Details.Watch)
	}
	// without the balance in Planning details it doesn't fit, and says what to add
	d := ferrante()
	d.sections["planning"] = strings.Replace(d.sections["planning"], `{"person":"taxpayer","kind":"traditionalIra","balance":12000000},`, ``, 1)
	fx2 := newFixture(t, d)
	if c2 := card(t, fx2.evaluate(t, plan(strategy("c", "s06", map[string]any{"person": "taxpayer", "amount": 20000}))), "c"); c2.Fit.State != "doesntFit" ||
		c2.Fit.Reason != "Add the value of Harold's traditional IRAs on Dec 31, 2025 in Planning details to try this." || c2.InPlan.Tax != 0 {
		t.Errorf("no balance: %+v", c2.Fit)
	}
}

// A "what if" fact: its card, its amount control in cents, and its step first
// in the waterfall.
func TestS19WhatIf(t *testing.T) {
	fx := newFixture(t, nil)
	res := fx.evaluate(t, plan(strategy("k", "s01", map[string]any{"person": "taxpayer"}),
		strategy("w", "s19", map[string]any{"kind": "wages", "person": "taxpayer", "amount": 500000, "label": "December bonus", "date": "2026-12-15"})))
	w := card(t, res, "w")
	if !w.WhatIf || w.Title != "What if: December bonus" || w.Headline != "Adds $1,100 to your 2026 tax" || w.InPlan.Tax != 1100 || w.Group != "whatif" {
		t.Errorf("what-if card %+v", w)
	}
	amt := control(t, w, "amount")
	if !amt.Cents || amt.Value != 5000 {
		t.Errorf("amount control %+v", amt)
	}
	if !strings.Contains(w.Details.WhatHappens, "$5,000 of more pay (a raise or a bonus) as if it happened on Dec 15, 2026") {
		t.Errorf("what happens %q", w.Details.WhatHappens)
	}
	if res.Waterfall[0].Strategy != "w" || res.Waterfall[0].Saving != -1100 || res.Waterfall[1].Strategy != "k" {
		t.Errorf("waterfall %+v", res.Waterfall)
	}
	waterfallAddsUp(t, res)
	// the 401(k) card works on the facts with the bonus
	if k := card(t, res, "k"); k.InPlan.Tax != -3190 {
		t.Errorf("401(k) with the bonus: %d", k.InPlan.Tax)
	}
}

// The plan follow-up says what a card left at its starting amount planned,
// also once its move is too late: the card as the plan stood before the year
// began, read against today's papers. A conversion that was made shows done.
func TestFollowUpAsPlanned(t *testing.T) {
	fx := newFixture(t, nil)
	sid := fx.save(t, "Max savings", plan(strategy("k", "s01", map[string]any{"person": "taxpayer"}), strategy("h", "s04", map[string]any{"person": "spouse"}),
		strategy("i", "s03", map[string]any{"person": "spouse"}), strategy("c", "s06", map[string]any{"person": "taxpayer"})))
	words := func(day time.Time) []string {
		t.Helper()
		f := fx.at(day)
		fu, err := FollowUp(f.ctx, f.eng, f.h, 2026, sid)
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, it := range fu.Items {
			out = append(out, it.State+": "+it.Words)
		}
		return out
	}
	estimate := "open: 401(k): planned +$14,500 · Harold's W-2 box 12 D shows $10,000 · still an estimate: check box 12 when the real W-2 comes"
	want := map[string][]string{
		"Nov 1": {estimate, "open: Health savings account (Maria): add $4,750 by Apr 15, 2027", "open: IRA (Maria): add $8,600 by Apr 15, 2027",
			"open: Roth conversion: planned $23,178 by Dec 31, 2026"},
		"Feb 20": {estimate, "open: Health savings account (Maria): add $4,750 by Apr 15, 2027", "open: IRA (Maria): add $8,600 by Apr 15, 2027",
			"notYet: Roth conversion: planned $23,178 · the 1099-R payouts moved to a Roth IRA show $0 · not done yet"},
		"Apr 20": {estimate, "notYet: Health savings account (Maria): planned $4,750 · the deadline (Apr 15, 2027) passed",
			"notYet: IRA (Maria): planned $8,600 · the deadline (Apr 15, 2027) passed",
			"notYet: Roth conversion: planned $23,178 · the 1099-R payouts moved to a Roth IRA show $0 · not done yet"},
	}
	for name, day := range map[string]time.Time{"Nov 1": designDay, "Feb 20": time.Date(2027, 2, 20, 9, 0, 0, 0, time.Local), "Apr 20": time.Date(2027, 4, 20, 9, 0, 0, 0, time.Local)} {
		if got := words(day); strings.Join(got, "\n") != strings.Join(want[name], "\n") {
			t.Errorf("%s:\n%s\nwant\n%s", name, strings.Join(got, "\n"), strings.Join(want[name], "\n"))
		}
	}
	// Harold converts the planned $23,178 (a 1099-R moved to a Roth IRA);
	// his return then has no room left in the 22% bracket, but the plan
	// still planned $23,178 and the follow-up counts it done
	if _, err := fx.h.AddDocument(fx.ctx, 2026, "1099r", "1099-R Meridian IRA", "taxpayer", json.RawMessage(`{"status":"paper","issuerName":"Meridian Brokerage",
		"box1":2317800,"box2a":2317800,"taxableNotDetermined":true,"box7":["7"],"iraSepSimple":true,"convertedToRoth":2317800,"afterTaxMoney":"no"}`)); err != nil {
		t.Fatal(err)
	}
	feb := time.Date(2027, 2, 20, 9, 0, 0, 0, time.Local)
	if b := fx.at(feb).base(t).Calc; Line(b, "f8606", "18") != 23178 || b.Summary.Bracket.Room != 0 {
		t.Fatalf("the conversion on the return: Form 8606 line 18 %d, room in the bracket %d", Line(b, "f8606", "18"), b.Summary.Bracket.Room)
	}
	if got := words(feb)[3]; got != "done: Roth conversion: planned $23,178 · the 1099-R payouts moved to a Roth IRA show $23,178 · done ✓" {
		t.Errorf("after the conversion: %s", got)
	}
}

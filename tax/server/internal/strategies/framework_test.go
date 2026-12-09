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

// maxSavings is the design's plan for the Ferrante household: Harold's
// 401(k), the HSA, Maria's traditional IRA, the Roth conversion kept off to
// compare, and a "what if" December bonus.
func maxSavings() *model.Scenario {
	return plan(
		strategy("s1", "s01", map[string]any{"person": "taxpayer"}),
		strategy("s2", "s04", map[string]any{"person": "spouse"}),
		strategy("s3", "s03", map[string]any{"person": "spouse"}),
		off(strategy("s4", "s06", map[string]any{"person": "taxpayer", "amount": 20000})),
	)
}

// TestFerranteMaxSavings checks the design's plan on the Ferrante household
// with real calculator runs, and S01's numbers against a calculator run of
// the same change made by hand.
func TestFerranteMaxSavings(t *testing.T) {
	fx := newFixture(t, nil)
	res := fx.evaluate(t, maxSavings())
	base := fx.base(t)

	// S01: the design's card, with the payroll method's numbers (follow-up of
	// the withholding track: $1,166.08 is left of each $4,004 paycheck, and
	// the paychecks withhold $3,148.32 less, not the design's 22% guesses)
	c := card(t, res, "s1")
	if c.Title != "Put more into Harold's 401(k)" || c.Fit.State != "fits" || !c.Enabled || c.Group != "retirement" {
		t.Errorf("S01 card: %q %+v", c.Title, c.Fit)
	}
	if !contains(c.Room, "Room: $24,500 limit − $10,000 already = $14,500 before tax.",
		"Harold's $11,250 catch-up (ages 60 to 63) must go in as Roth money, because Harold's 2025 Social Security wages from Brightline Logistics ($158,400) were over $150,000; Roth money doesn't lower 2026 tax.") {
		t.Errorf("S01 room: %q", c.Room)
	}
	if c.How != "Ask Brightline Logistics payroll to add $3,625 to each of Harold's last 4 paychecks (Nov 6 to Dec 18)." {
		t.Errorf("S01 how: %q", c.How)
	}
	if c.Start != "We started at all the room left. Slide to change." {
		t.Errorf("S01 start: %q", c.Start)
	}
	if d := c.Deadline; d == nil || d.Date != "2026-11-06" || d.DaysLeft != 5 || d.Passed || !strings.HasSuffix(d.Words, "· 5 days left") {
		t.Errorf("S01 deadline: %+v", d)
	}
	amt := control(t, c, "amount")
	if amt.Value != 14500 || amt.Max != 14500 || amt.Step != 100 {
		t.Errorf("S01 amount control: %+v", amt)
	}
	if roth := control(t, c, "roth"); roth.Max != 4664 || roth.Value != 0 {
		t.Errorf("S01 Roth control (take-home left after the 401(k) money, 4 x $1,166.08): %+v", roth)
	}
	m := c.InPlan
	if m.Tax != -3190 || m.Withholding != -3148 || m.TakeHome != -11352 || m.Refund != 42 || len(m.Cash) != 0 {
		t.Errorf("S01 money moves: %+v", m)
	}
	if !contains(m.Words, "tax −$3,190", "Harold's paychecks withhold $3,148 less", "refund +$42", "take-home −$11,352",
		"$2,837.92 from each of 4 paychecks, leaving $1,166.08 of Harold's $4,004", "no cash needed") {
		t.Errorf("S01 money words: %q", m.Words)
	}
	if c.Headline != "Saves $3,190 in tax" || c.Compare != "In this plan it saves $3,190. On its own it also saves $3,190." {
		t.Errorf("S01 headline %q compare %q", c.Headline, c.Compare)
	}
	// the same change by hand: box 1 less $14,500, box 2 less the $3,148.32
	// the payroll method takes off the last 4 paychecks, box 12 D $14,500 more
	in := engine.CloneInput(base.Input)
	done := false
	for i := range in.W2s {
		if in.W2s[i].Employer == "Brightline Logistics" {
			in.W2s[i].Wages.Cents -= 14500_00
			in.W2s[i].FedWithheld.Cents -= 3148_32
			in.W2s[i].Box12 = append(in.W2s[i].Box12, calc.Box12{Code: "D", Amount: calc.Amount{Cents: 14500_00}})
			done = true
		}
	}
	if !done {
		t.Fatal("no Brightline W-2 in the input")
	}
	hand, err := calc.Compute(in)
	if err != nil {
		t.Fatal(err)
	}
	if got := TotalTax(hand) - TotalTax(base.Calc); got != m.Tax {
		t.Errorf("by hand the tax changes by %d, the card says %d", got, m.Tax)
	}
	if got := Net(hand) - Net(base.Calc); got != m.Refund {
		t.Errorf("by hand the refund changes by %d, the card says %d", got, m.Refund)
	}

	// the result column and the waterfall
	waterfallAddsUp(t, res)
	var cardSum int64
	for _, x := range res.Cards {
		if x.Enabled {
			cardSum += x.InPlan.Tax
		}
	}
	if cardSum != res.Result.TaxChange {
		t.Errorf("cards add up to %d, the plan changes the tax by %d", cardSum, res.Result.TaxChange)
	}
	r := res.Result
	if r.Sentence != "Why the refund grows less than the tax falls: Harold's last 4 paychecks withhold about $3,148 less, so that part reaches you in pay." {
		t.Errorf("sentence: %q", r.Sentence)
	}
	if r.TakeHome != -11352 || r.TakeHomeWords != "$11,352 less take-home ($14,500 more into Harold's 401(k))" {
		t.Errorf("take-home: %d %q", r.TakeHome, r.TakeHomeWords)
	}
	hsa := card(t, res, "s2").InPlan.Cash[0].Amount
	ira := card(t, res, "s3").InPlan.Cash[0].Amount
	if len(r.Cash) != 1 || r.Cash[0].By != "2027-04-15" || r.Cash[0].Amount != hsa+ira || r.Cash[0].Words != "$"+Num(hsa+ira)+" by Apr 15, 2027" {
		t.Errorf("cash: %+v", r.Cash)
	}
	if !strings.HasPrefix(r.AtFiling.Headline, "Refund with this plan $") || r.AtFiling.Plan != "Max savings" {
		t.Errorf("at filing: %+v", r.AtFiling)
	}
	if want := Money(-r.TaxChange) + " less"; !strings.HasSuffix(r.TaxWords, want) {
		t.Errorf("tax words %q, want ... %s", r.TaxWords, want)
	}

	// the engine's own run of the same plan has the same numbers and names the moves
	yr, err := fx.eng.Year(fx.ctx, fx.h, fx.year, &engine.PlanRequest{Name: "Max savings", Plan: maxSavings()})
	if err != nil {
		t.Fatal(err)
	}
	if yr.Totals.TotalTax != r.TotalTax || yr.Key != res.Key || len(yr.Plan.Moves) != 3 || yr.Plan.Moves[0].Words != "Extra before tax $14,500" {
		t.Errorf("engine run: tax %d key %s moves %+v (plan: %d %s)", yr.Totals.TotalTax, yr.Key, yr.Plan.Moves, r.TotalTax, res.Key)
	}
	src, ok := yr.Sources["plan:s1"]
	if !ok || src.Kind != "plan" || src.Strategy != "s1" || src.Label != "Put more into Harold's 401(k)" {
		t.Errorf("source of the 401(k) move: %+v", src)
	}
	traced := false
	for _, f := range yr.Forms {
		for _, ln := range f.Lines {
			if ln.Ref == "f1040:1a" {
				for _, tr := range ln.Trace {
					traced = traced || tr == "plan:s1"
				}
				if ln.Was == nil || *ln.Was != linesOf(base.Result, "f1040:1a") || ln.Value != *ln.Was-14500 {
					t.Errorf("line 1a %d was %v", ln.Value, ln.Was)
				}
			}
		}
	}
	if !traced {
		t.Error("line 1a doesn't trace to the 401(k) move")
	}

	// the off card stays to compare and counts nothing
	off := card(t, res, "s4")
	if off.Enabled || off.InPlan.Tax != 0 || off.OnItsOwn.Tax <= 0 || !strings.HasSuffix(off.Headline, " · kept to compare") {
		t.Errorf("off card: %+v %q", off.InPlan, off.Headline)
	}
}

func linesOf(res *engine.YearResult, ref string) int64 {
	for _, f := range res.Forms {
		for _, ln := range f.Lines {
			if ln.Ref == ref {
				return ln.Value
			}
		}
	}
	return 0
}

// TestStackOrder checks that cards are measured on top of the cards above
// them: the same moves in another order give the same total, split another
// way, and a card says why it saves a different amount on its own.
func TestStackOrder(t *testing.T) {
	fx := newFixture(t, nil)
	a := fx.evaluate(t, plan(strategy("k", "s01", map[string]any{"person": "taxpayer"}), strategy("c", "s06", map[string]any{"person": "taxpayer", "amount": 20000})))
	b := fx.evaluate(t, plan(strategy("c", "s06", map[string]any{"person": "taxpayer", "amount": 20000}), strategy("k", "s01", map[string]any{"person": "taxpayer"})))
	waterfallAddsUp(t, a)
	waterfallAddsUp(t, b)
	if a.Result.TaxChange != b.Result.TaxChange || a.Key != b.Key && a.Result.TotalTax != b.Result.TotalTax {
		t.Errorf("order changes the total: %d against %d", a.Result.TaxChange, b.Result.TaxChange)
	}
	conv := card(t, a, "c")
	if conv.InPlan.Tax == conv.OnItsOwn.Tax {
		t.Fatalf("the conversion costs the same in the plan as alone (%d): the fixture should cross the 3.8%% line", conv.InPlan.Tax)
	}
	if conv.Headline != SavesWords(conv.InPlan.Tax, 2026) || !strings.HasPrefix(conv.Headline, "Costs $") {
		t.Errorf("conversion headline %q", conv.Headline)
	}
	if !contains(conv.Compare, "In this plan it costs $", "On its own it costs $", "because the moves above it keep income under the $250,000 line where the 3.8% tax starts") {
		t.Errorf("conversion compare %q", conv.Compare)
	}
	if card(t, b, "c").InPlan.Tax != conv.OnItsOwn.Tax {
		t.Errorf("first in the stack, the conversion should cost what it costs alone")
	}
	if !contains(conv.Details.Watch, "5-year wait", "Pay the tax from savings") {
		t.Errorf("conversion watch %q", conv.Details.Watch)
	}
}

// TestSliderStops checks stops found by calculator runs: the 3.8% tax line,
// where it reaches all the investment income, and the bracket edge of a Roth
// conversion are placed on the first dollar where the return changes, and
// become quick picks on the dollar before.
func TestSliderStops(t *testing.T) {
	fx := newFixture(t, nil)
	res := fx.evaluate(t, plan(strategy("c", "s06", map[string]any{"person": "taxpayer", "amount": 30000})))
	ctl := control(t, card(t, res, "c"), "amount")
	base := fx.base(t)
	var niit, full, bracket *engine.Stop
	for i, s := range ctl.Stops {
		switch {
		case strings.Contains(s.Label, "3.8% tax on investment income starts"):
			niit = &ctl.Stops[i]
		case strings.Contains(s.Label, "3.8% tax reaches all the investment income"):
			full = &ctl.Stops[i]
		case s.Kind == "bracket" && bracket == nil:
			bracket = &ctl.Stops[i]
		}
	}
	if niit == nil || bracket == nil || full == nil {
		t.Fatalf("stops %+v", ctl.Stops)
	}
	// by hand: adjusted gross income is $242,251, so the first dollar over
	// $250,000 comes with a conversion of $7,750; ordinary taxable income is
	// $188,222 and the 22% bracket ends at $211,400, so $23,178 fills it and
	// $23,179 reaches 24%
	if agi := base.Calc.Summary.AGI; agi != 242251 || niit.Amount != 250000-agi+1 || niit.Amount != 7750 {
		t.Errorf("the 3.8%% stop is at %d (income %d)", niit.Amount, agi)
	}
	if room := base.Calc.Summary.Bracket.Room; room != 23178 || bracket.Amount != room+1 || bracket.Label != "23,179: into the 24% bracket" {
		t.Errorf("the bracket stop is %+v (room in the bracket %d)", *bracket, room)
	}
	// the calculator agrees: one step below the stop there is no 3.8% tax, at the stop there is
	at := func(x int64) *calc.Result {
		in := engine.CloneInput(base.Input)
		in.Retirement = append(in.Retirement, calc.Retirement{Owner: calc.Taxpayer, Gross: calc.Dollars(x), Taxable: calc.Dollars(x), Codes: "7", IRA: true})
		in.OtherTaxForms.Payouts = append(in.OtherTaxForms.Payouts, calc.PayoutFacts{Index: len(in.Retirement) - 1, ConvertedToRoth: calc.Dollars(x)})
		r, err := calc.Compute(in)
		if err != nil {
			t.Fatal(err)
		}
		return r
	}
	// the calculator agrees, to the dollar: one dollar below each stop the
	// return is of the old kind, at the stop of the new one
	if a, b := at(niit.Amount-1), at(niit.Amount); a.Summary.AGI != 250000 || Line(a, "f8960", "16") != 0 || Line(b, "f8960", "16") != 1 {
		t.Errorf("the 3.8%% stop at %d is not where income passes $250,000", niit.Amount)
	}
	if at(bracket.Amount-1).Summary.Bracket.Rate != 0.22 || at(bracket.Amount).Summary.Bracket.Rate != 0.24 {
		t.Errorf("the bracket stop at %d is not the bracket edge", bracket.Amount)
	}
	if a, b := at(full.Amount-1), at(full.Amount); Line(a, "f8960", "15") >= Line(a, "f8960", "12") || Line(b, "f8960", "15") < Line(b, "f8960", "12") {
		t.Errorf("the stop at %d is not where the 3.8%% tax reaches all the investment income", full.Amount)
	}
	picks := map[string]int64{}
	for _, q := range ctl.QuickPicks {
		picks[q.Label] = q.Amount
	}
	if picks["Up to the 3.8% tax"] != 7749 || picks["Top of the 22% bracket"] != 23178 {
		t.Errorf("quick picks %+v (stops %d and %d)", ctl.QuickPicks, niit.Amount, bracket.Amount)
	}
	// the card left at its start begins at the same top of the bracket
	if c := card(t, fx.evaluate(t, plan(strategy("c", "s06", map[string]any{"person": "taxpayer"}))), "c"); control(t, c, "amount").Value != 23178 {
		t.Errorf("the conversion starts at %d", control(t, c, "amount").Value)
	}
	// stretches cover the slider and cost more past the 3.8% line, until the
	// 3.8% tax reaches all the investment income
	if len(ctl.Stretches) < 3 || ctl.Stretches[0].From != 0 || ctl.Stretches[len(ctl.Stretches)-1].To != ctl.Max {
		t.Errorf("stretches %+v", ctl.Stretches)
	}
	var before, after int64
	for _, s := range ctl.Stretches {
		if s.CentsPerDollar >= 0 {
			t.Errorf("a conversion stretch saves money: %+v", s)
		}
		if s.To == full.Amount {
			before = s.CentsPerDollar
		}
		if s.From == full.Amount {
			after = s.CentsPerDollar
		}
	}
	// 27.8 cents a dollar (24% and 3.8%) up to the stop, 24 cents after it
	if before != -28 || after != -24 {
		t.Errorf("the stretches don't split where the 3.8%% tax stops growing: %+v (stop %d)", ctl.Stretches, full.Amount)
	}

	// S01 with a take-home floor of $1,500: the design's "keeps $1,500" stop,
	// figured with the payroll method ($3,240.04 a paycheck, not the design's
	// 12,840 from a 22% guess), and the card starts there
	d := ferrante()
	d.sections["planning"] = strings.Replace(d.sections["planning"], `"takeHomeFloor":0`, `"takeHomeFloor":150000`, 1)
	fx2 := newFixture(t, d)
	k := card(t, fx2.evaluate(t, plan(strategy("k", "s01", map[string]any{"person": "taxpayer"}))), "k")
	amt := control(t, k, "amount")
	carry := false
	for _, s := range amt.Stops {
		carry = carry || (s.Kind == "carry" && s.Amount == 12960 && s.Label == "12,960: keeps $1,500 a paycheck")
	}
	if !carry || amt.Value != 12960 || k.Start != "We started at what Harold's paychecks can carry, keeping $1,500 a paycheck. Slide to change." {
		t.Errorf("carry stop: %+v value %d start %q", amt.Stops, amt.Value, k.Start)
	}
	// $12,960 is $3,240 a paycheck; withholding falls too, so take-home pay
	// falls $2,503.97 and $1,500.03 is left
	if !strings.Contains(k.InPlan.Words, "$2,503.97 from each of 4 paychecks, leaving $1,500.03 of Harold's $4,004") || k.How != "Ask Brightline Logistics payroll to add $3,240 to each of Harold's last 4 paychecks (Nov 6 to Dec 18)." {
		t.Errorf("carry words: %q", k.InPlan.Words)
	}
}

// TestPlansFollowTheLatestPapers: a saved plan asks for $14,500; Harold's W-2
// estimate then shows $12,500 already in his 401(k), so the step is lowered
// to the $12,000 left and says so.
func TestPlansFollowTheLatestPapers(t *testing.T) {
	fx := newFixture(t, nil)
	sid := fx.save(t, "Max savings", plan(strategy("k", "s01", map[string]any{"person": "taxpayer", "amount": 14500})))
	docs, err := fx.h.Documents(fx.ctx, 2026)
	if err != nil {
		t.Fatal(err)
	}
	for _, d := range docs {
		if d.Label != "W-2 Brightline Logistics" {
			continue
		}
		body := strings.Replace(string(d.Data), `"box12":[{"code":"D","amount":1000000`, `"box12":[{"code":"D","amount":1250000`, 1)
		if body == string(d.Data) {
			t.Fatalf("W-2 body: %s", d.Data)
		}
		if _, err := fx.h.UpdateDocument(fx.ctx, 2026, d.ID, d.Rev, nil, nil, nil, json.RawMessage(body)); err != nil {
			t.Fatal(err)
		}
	}
	res, err := Evaluate(fx.ctx, fx.eng, fx.h, fx.year, engine.PlanRequest{Scenario: sid})
	if err != nil {
		t.Fatal(err)
	}
	k := card(t, res, "k")
	if k.Adjusted != "Room left is now $12,000 (from Harold's W-2 estimate), so this step was lowered to $12,000." || control(t, k, "amount").Value != 12000 {
		t.Errorf("adjusted %q value %d", k.Adjusted, control(t, k, "amount").Value)
	}
	if res.Plan.Name != "Max savings" || res.Plan.ID != sid {
		t.Errorf("plan band %+v", res.Plan)
	}
}

// TestTooLate: after Harold's last paycheck the 401(k) card is too late and
// counts nothing; after the year only the choices still open on the return
// stay in the catalog's groups.
func TestTooLate(t *testing.T) {
	fx := newFixture(t, nil).at(time.Date(2026, time.December, 20, 9, 0, 0, 0, time.Local))
	res := fx.evaluate(t, plan(strategy("k", "s01", map[string]any{"person": "taxpayer", "amount": 14500})))
	k := card(t, res, "k")
	if k.Fit.State != "tooLate" || k.Fit.Reason != "Too late for 2026, try it for 2027. The last 2026 paycheck has passed." || k.InPlan.Tax != 0 || res.Result.TaxChange != 0 {
		t.Errorf("too late: %+v tax %d", k.Fit, k.InPlan.Tax)
	}
	ended := newFixture(t, nil).at(time.Date(2027, time.February, 20, 9, 0, 0, 0, time.Local))
	cat := ended.catalog(t)
	if !cat.YearEnded {
		t.Error("the year should have ended")
	}
	for _, g := range cat.Groups {
		for _, e := range g.Entries {
			if !e.FilingTime && e.Type != "s19" && e.Fit.State != "doesntFit" {
				t.Errorf("in-year move %s still offered after the year: %+v", e.Type, e.Fit)
			}
		}
	}
	late := map[string]bool{}
	for _, e := range cat.DoesntFit {
		if e.Fit.State == "tooLate" {
			late[e.Type] = true
		}
	}
	if !late["s01"] || !late["s06"] {
		t.Errorf("too-late moves: %v", late)
	}
}

// TestCatalog checks the groups of decision 6, "Suggested for you" ranked with
// "up to" amounts from calculator runs, and "Doesn't fit you" with reasons.
func TestCatalog(t *testing.T) {
	fx := newFixture(t, nil)
	cat := fx.catalog(t)
	var ids []string
	for _, g := range cat.Groups {
		ids = append(ids, g.ID)
		for _, e := range g.Entries {
			if GroupOf(e.Type) != g.ID {
				t.Errorf("%s is in group %s", e.Type, g.ID)
			}
		}
	}
	// decision 6's groups in order, each one that has a registered strategy
	// (the strategy files of tracks B7b and B7c add theirs)
	var want []string
	for _, g := range Groups {
		for _, typ := range g.Types {
			if Lookup(typ) != nil {
				want = append(want, g.ID)
				break
			}
		}
	}
	if got := strings.Join(ids, ","); got != strings.Join(want, ",") || !strings.Contains(got, "retirement,health") || !strings.HasSuffix(got, "whatif") {
		t.Errorf("groups %v, want %v", ids, want)
	}
	if len(cat.Suggested) < 2 || cat.Suggested[0].Fit.UpTo < cat.Suggested[1].Fit.UpTo {
		t.Fatalf("suggested %+v", cat.Suggested)
	}
	for _, e := range cat.Suggested {
		if !e.Optimizer || e.Fit.UpTo <= 0 || e.Fit.Reason != "Up to "+Money(e.Fit.UpTo)+" less tax." || len(e.Params) == 0 {
			t.Errorf("suggested entry %+v", e)
		}
	}
	harold := false
	for _, e := range cat.Suggested {
		harold = harold || (e.Type == "s01" && e.Person == "taxpayer" && e.Fit.UpTo == 3190)
	}
	if !harold {
		t.Errorf("Harold's 401(k) up to $3,190 isn't suggested: %+v", cat.Suggested)
	}
	var ira *engine.CatalogEntry
	for i, e := range cat.DoesntFit {
		if e.Type == "s03" && e.Person == "spouse" {
			ira = &cat.DoesntFit[i]
		}
	}
	if ira == nil || !strings.HasPrefix(ira.Fit.Reason, "No deduction at your income: both of you have a workplace plan and your income is over $149,000.") {
		t.Errorf("the IRA doesn't-fit reason: %+v", ira)
	}
	for _, e := range append(append([]engine.CatalogEntry{}, cat.Suggested...), cat.DoesntFit...) {
		if (e.Type == "s02" || e.Type == "s06" || e.Type == "s19") && e.Fit.State == "suggested" {
			t.Errorf("%s is never suggested", e.Type)
		}
	}
}

// TestEveryStrategy runs every registered strategy's catalog offers through
// Evaluate alone, as a plan of one card: no error, a waterfall that adds up,
// and the engine's own run of the same plan. A new strategy file is checked
// as soon as it registers.
func TestEveryStrategy(t *testing.T) {
	for name, d := range map[string]*fxData{"Ferrante": ferrante(), "freelancer": freelancer()} {
		fx := newFixture(t, d)
		base := fx.base(t)
		env, err := NewEnv(base, base, engine.PlanBand{})
		if err != nil {
			t.Fatal(err)
		}
		for _, typ := range Types() {
			for i, o := range Lookup(typ).Offers(env) {
				p := plan(model.Strategy{ID: "x", Type: typ, Enabled: true, Params: Encode(o.Params)})
				if o.Params == nil {
					p.Strategies[0].Params = json.RawMessage("{}")
				}
				res, err := Evaluate(fx.ctx, fx.eng, fx.h, fx.year, engine.PlanRequest{Name: "Test", Plan: p})
				if err != nil {
					t.Errorf("%s %s offer %d: %v", name, typ, i, err)
					continue
				}
				waterfallAddsUp(t, res)
				c := card(t, res, "x")
				if c.Title == "" || c.Fit.State == "" || c.Group != GroupOf(typ) || c.InPlan.Words == "" {
					t.Errorf("%s %s offer %d: card %+v", name, typ, i, c)
				}
				if (c.Fit.State == "doesntFit" || c.Fit.State == "tooLate") && typ != WhatIfType && c.InPlan.Tax != 0 {
					t.Errorf("%s %s offer %d doesn't fit but changes the tax by %d", name, typ, i, c.InPlan.Tax)
				}
			}
		}
	}
}

// TestInvalidParams checks plain refusals with their paths.
func TestInvalidParams(t *testing.T) {
	fx := newFixture(t, nil)
	try := func(s model.Strategy) error {
		_, err := Evaluate(fx.ctx, fx.eng, fx.h, fx.year, engine.PlanRequest{Plan: plan(s)})
		return err
	}
	mustFail(t, try(strategy("a", "s01", map[string]any{"person": "taxpayer", "amonut": 5})), "scenario.strategies.0.params.amonut")
	mustFail(t, try(strategy("a", "s01", map[string]any{"amount": -5})), "scenario.strategies.0.params.amount")
	mustFail(t, try(strategy("a", "s01", map[string]any{"amount": "lots"})), "scenario.strategies.0.params.amount")
	mustFail(t, try(strategy("a", "s04", map[string]any{"route": "mail"})), "scenario.strategies.0.params.route")
	mustFail(t, try(strategy("a", "s02", map[string]any{"share": 120})), "scenario.strategies.0.params.share")
	mustFail(t, try(strategy("a", "s19", map[string]any{"kind": "lottery", "amount": 100})), "scenario.strategies.0.params.kind")
	mustFail(t, try(strategy("a", "s19", map[string]any{"kind": "wages", "amount": -100})), "scenario.strategies.0.params.amount")
	mustFail(t, try(strategy("a", "unknown", map[string]any{})), "scenario.strategies.0.type")
	mustFail(t, try(strategy("a", "s01", map[string]any{"person": "leo"})), "scenario.strategies.0.params.person")
	if _, err := Evaluate(fx.ctx, fx.eng, fx.h, fx.year, engine.PlanRequest{Plan: plan(strategy("a", "s01", nil), strategy("a", "s04", nil))}); err == nil {
		t.Error("two strategies with one id")
	}
	for _, typ := range []string{"s07", "s08", "s09", "s10", "s11", "s12", "s13", "s14", "s15", "s16", "s17", "s18"} {
		if Lookup(typ) != nil {
			continue
		}
		if err := try(strategy("a", typ, map[string]any{})); !engine.IsNotBuilt(err) {
			t.Errorf("%s not built yet: %v", typ, err)
		}
		// off, a strategy not built yet stays in the plan as a card that says so
		res := fx.evaluate(t, plan(off(strategy("a", typ, map[string]any{}))))
		if c := card(t, res, "a"); c.Fit.State != "doesntFit" || !strings.Contains(c.Fit.Reason, "being built") {
			t.Errorf("%s off: %+v", typ, c.Fit)
		}
		break
	}
	// a spouse's "what if" on a household without a spouse
	single := newFixture(t, freelancer())
	_, err := Evaluate(single.ctx, single.eng, single.h, 2026, engine.PlanRequest{Plan: plan(strategy("w", "s19", map[string]any{"kind": "wages", "person": "spouse", "amount": 100000}))})
	mustFail(t, err, "scenario.strategies.0.params.person")
}

// TestSpeed measures a plan of five cards: the first answer with every
// slider's stops, then a slider drag that figures one card's stops.
func TestSpeed(t *testing.T) {
	fx := newFixture(t, nil)
	p := maxSavings()
	p.Strategies = append(p.Strategies, strategy("w", "s19", map[string]any{"kind": "wages", "amount": 500000, "label": "December bonus"}))
	start := time.Now()
	res := fx.evaluate(t, p)
	first := time.Since(start)
	p.Strategies[0].Params = Encode(map[string]any{"person": "taxpayer", "amount": 12000})
	start = time.Now()
	res2, err := Evaluate(fx.ctx, fx.eng, fx.h, fx.year, engine.PlanRequest{Name: "Max savings", Plan: p, Card: "s1"})
	if err != nil {
		t.Fatal(err)
	}
	drag := time.Since(start)
	t.Logf("first answer %v (%.1f ms in Evaluate), slider drag %v (%.1f ms)", first, res.Millis, drag, res2.Millis)
	if len(control(t, card(t, res2, "s2"), "amount").Stops) != 0 || len(control(t, card(t, res2, "s1"), "amount").Stops) == 0 {
		t.Error("a drag figures the stops of the dragged card only")
	}
	if drag > 2*time.Second {
		t.Errorf("a slider drag took %v", drag)
	}
}

// TestPlanningYear: a 2027 planning year started from 2026 uses the 2027
// limits, with "est." where the IRS hasn't published them.
func TestPlanningYear(t *testing.T) {
	fx := newFixture(t, nil)
	if _, err := fx.eng.StartNextYear(fx.ctx, fx.h, 2026, engine.NextYearRequest{RaisePercent: 3}); err != nil {
		t.Fatal(err)
	}
	res, err := Evaluate(fx.ctx, fx.eng, fx.h, 2027, engine.PlanRequest{Name: "2027 idea", Plan: plan(strategy("k", "s01", map[string]any{"person": "taxpayer"}))})
	if err != nil {
		t.Fatal(err)
	}
	k := card(t, res, "k")
	if !strings.Contains(k.Room, "Room: $25,500 est. limit") || k.Deadline == nil || k.Deadline.Date != "2027-12-31" || k.InPlan.Tax >= 0 {
		t.Errorf("2027 card: room %q deadline %+v tax %d", k.Room, k.Deadline, k.InPlan.Tax)
	}
	found := false
	for _, r := range k.Details.Rules {
		found = found || strings.Contains(r.Text, "(SerieX estimate: the IRS hasn't published it yet)")
	}
	if !found {
		t.Errorf("rules %+v", k.Details.Rules)
	}
	waterfallAddsUp(t, res)
	cat, err := Catalog(fx.ctx, fx.eng, fx.h, 2027)
	if err != nil || cat.Year != 2027 || cat.YearEnded {
		t.Errorf("2027 catalog: %+v %v", cat, err)
	}
}

// TooLateReason reads every reason TooLateWords wrote back, so finding L02
// can word a too-late move its own way.
func TestTooLateReason(t *testing.T) {
	e := &Env{Year: 2026}
	for _, what := range []string{"the last 2026 paycheck has passed", "IRA money for 2026 could go in until Apr 15, 2027",
		"a sale for 2026 had to be made by Dec 31", "the last estimated payment date was Jan 15, 2027; pay what you owe with the return, by Apr 15, 2027"} {
		w := TooLateWords(e, what)
		if !strings.HasPrefix(w, "Too late for 2026, try it for 2027. ") {
			t.Errorf("words %q", w)
		}
		if r, more := TooLateReason(w); r != what || more != "" {
			t.Errorf("%q read back as %q / %q", w, r, more)
		}
	}
	if r, more := TooLateReason(TooLateWords(e, "the last 2026 paycheck has passed") + " Directly, money for 2026 can still go in until Apr 15, 2027."); r != "the last 2026 paycheck has passed" ||
		more != "Directly, money for 2026 can still go in until Apr 15, 2027." {
		t.Errorf("with more: %q / %q", r, more)
	}
	for _, w := range []string{TooLateWords(e, ""), "Too late for this date: Oct 1, 2026 has passed.", ""} {
		if r, more := TooLateReason(w); r != "" || more != "" {
			t.Errorf("%q: %q / %q", w, r, more)
		}
	}
}

package planning

import (
	"context"
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"

	"seriextax/internal/apperr"
	"seriextax/internal/calc"
	"seriextax/internal/engine"
	"seriextax/internal/model"
	"seriextax/internal/strategies"
)

// designLimits are the limits of final-ux 7's picture.
const designLimits = `{"goal":"tax","cash":8000,"keepPerPaycheck":1000,"plannedGifts":1700,"sellAtLoss":true,"sellAtGain":false,"leaveAlone":[]}`

// checkAnswer checks an answer against the engine's own run of its plan:
// the saving, the bottom line, the steps adding up, and the plan's body.
func checkAnswer(t *testing.T, fx *fixture, a *engine.OptimizeAnswer) {
	t.Helper()
	base := fx.base(t)
	yr, err := fx.eng.Year(fx.ctx, fx.h, fx.year, &engine.PlanRequest{Name: a.Name, Plan: &a.Plan})
	if err != nil {
		t.Fatalf("the engine can't figure the answer's plan: %v", err)
	}
	if a.Kind != "twoYears" {
		saved := yearCost(base.Calc) - (yr.Totals.TotalTax + penalty(yearCalc(t, fx, &a.Plan)))
		if saved != a.Saving {
			t.Errorf("%s: the engine's run saves %d, the answer says %d", a.Kind, saved, a.Saving)
		}
	}
	if !reflect.DeepEqual(yr.ResultBox, a.AtFiling) {
		t.Errorf("%s: at filing %+v, the engine says %+v", a.Kind, a.AtFiling, yr.ResultBox)
	}
	var sum int64
	for _, s := range a.Steps {
		sum += s.Saving
	}
	if sum != a.Saving {
		t.Errorf("%s: steps add up to %d, the answer saves %d", a.Kind, sum, a.Saving)
	}
	if len(a.Plan.Strategies) != len(a.Steps) {
		t.Fatalf("%s: %d strategies for %d steps", a.Kind, len(a.Plan.Strategies), len(a.Steps))
	}
	for i, s := range a.Plan.Strategies {
		if !s.Enabled || s.Type != a.Steps[i].Type {
			t.Errorf("%s: strategy %d %+v for step %+v", a.Kind, i, s, a.Steps[i])
		}
	}
	if !strings.HasPrefix(a.Plan.Notes, "Suggested by Find the best plan on Nov 1, 2026 (") {
		t.Errorf("%s: notes %q", a.Kind, a.Plan.Notes)
	}
}

func yearCalc(t *testing.T, fx *fixture, p *model.Scenario) *calc.Result {
	t.Helper()
	r, err := fx.eng.Prepare(fx.ctx, fx.h, fx.year, &engine.PlanRequest{Name: "check", Plan: p})
	if err != nil {
		t.Fatal(err)
	}
	return r.Calc
}

// TestOptimizeFerrante is final-ux 7 on the Ferrante household with the
// design's limits: Simple is Harold's 401(k) and the losses ($5,188, the
// design's number); Most for 2026 adds at least the HSA (the design's plan
// saves $6,013), within the $8,000 of cash. Maria's W-2 has no pay stub, so
// her 403(b) can't be checked against "keep at least $1,000 a paycheck" and
// is left out with what to add. Over two years, taking all $18,400 of
// losses saves more: what this year can't use carries to 2027.
func TestOptimizeFerrante(t *testing.T) {
	if strategies.Lookup("s07") == nil {
		t.Skip("S07 isn't built in this tree")
	}
	fx := newFixture(t, nil)
	job := fx.optimize(t, designLimits)
	if job.State != "done" || job.Tried == 0 || job.Total != job.Tried || job.Notice != Notice {
		t.Fatalf("job %s tried %d of %d notice %q", job.State, job.Tried, job.Total, job.Notice)
	}
	if len(job.Answers) != 3 {
		t.Fatalf("%d answers: %+v", len(job.Answers), job.Answers)
	}
	harold := engine.AnswerStep{Type: "s01", Person: "taxpayer", Title: "Put more into Harold's 401(k)", Amount: 14500, Saving: 3190, Words: "Harold's 401(k) +$14,500 (−$3,190)"}
	hsa := engine.AnswerStep{Type: "s04", Person: "spouse", Title: "Fill up the health savings account (HSA)", Amount: 3750, Saving: 825, Words: "HSA +$3,750 by Apr 15 (−$825)"}
	a := &job.Answers[0]
	if a.Kind != "simple" || len(a.Merged) != 0 || a.Title != "Simple · 2 steps" || len(a.Steps) != 2 {
		t.Fatalf("simple %s %q merged %v steps %+v", a.Kind, a.Title, a.Merged, a.Steps)
	}
	if a.Steps[0] != harold || a.Steps[1].Type != "s07" || a.Steps[1].Saving != 1998 || !strings.HasPrefix(a.Steps[1].Words, "Losses +$") {
		t.Errorf("simple steps %+v", a.Steps)
	}
	if a.Saving != 5188 || a.TakeHome != -11352 || len(a.Cash) != 0 || !strings.HasPrefix(a.Words, "saves $5,188 · refund $") ||
		!strings.HasSuffix(a.Words, " · take-home −$11,352 · cash $0") || a.Name != "Suggested, Nov 1" {
		t.Errorf("simple saves %d take-home %d cash %+v words %q name %q", a.Saving, a.TakeHome, a.Cash, a.Words, a.Name)
	}
	if !strings.HasPrefix(a.AtFiling.Headline, "Refund with this plan $") || a.AtFiling.Plan != "Suggested, Nov 1" {
		t.Errorf("at filing %+v", a.AtFiling)
	}
	// Most for 2026: the three steps of the design's plan in greedy order
	// (others may follow, such as after-tax IRA money that makes part of
	// Maria's IRA payout tax-free), within the cash limit
	m := &job.Answers[1]
	if m.Kind != "most" || len(m.Steps) < 3 || m.Steps[0] != harold || m.Steps[1].Type != "s07" || m.Steps[1].Saving != 1998 || m.Steps[2] != hsa || m.Saving < 6013 ||
		m.Title != fmt.Sprintf("Most for 2026 · %d steps", len(m.Steps)) {
		t.Errorf("most %q %+v saves %d", m.Title, m.Steps, m.Saving)
	}
	cashOf := func(a *engine.OptimizeAnswer) int64 {
		var c int64
		for _, x := range a.Cash {
			c += x.Amount
		}
		return c
	}
	if c := cashOf(m); c < 3750 || c > 8000 || !strings.Contains(m.Words, "cash $") {
		t.Errorf("most cash %+v words %q", m.Cash, m.Words)
	}
	two := &job.Answers[2]
	if two.Kind != "twoYears" || len(two.Steps) < 3 || two.Steps[0] != harold || two.Steps[1].Type != "s07" || two.Steps[1].Amount != 18400 ||
		!strings.Contains(two.Words, " over 2026 and 2027 · ") || cashOf(two) > 8000 {
		t.Errorf("two years %q %+v %q", two.Title, two.Steps, two.Words)
	}
	for i := range job.Answers {
		checkAnswer(t, fx, &job.Answers[i])
	}
	if !strings.HasPrefix(job.Message, "Tried ") || !strings.HasSuffix(job.Message, "Three plans worth a look:") {
		t.Errorf("message %q", job.Message)
	}
	for _, c := range []struct{ typ, title, why string }{
		{"s01", "Maria's 403(b)", "needs Maria's latest pay stub (Documents, Maria's W-2, Estimate from a pay stub), so the search can keep at least $1,000 a paycheck"},
		{"s02", "Roth or traditional", "never suggested (Roth money raises this year's tax; its payoff comes in later years)"},
		{"s03", "Harold's traditional IRA", "no deduction at your income: both of you have a workplace plan and your income is over $149,000. A Roth IRA is allowed; it starts to shrink $749 above your income."},
		{"s06", "Roth conversion", "never suggested (its payoff comes in later years)"},
		{"s08", "0%", "your taxable income ($207,351) is above where the 0% rate ends ($98,900)."},
		{"s09", "gifts", "saves nothing over two years: it only moves tax from one year to the other"},
		{"s12", "property tax", "doesn't lower your 2026 tax"},
		{"s13", "income", "only you know how much is possible, so the search doesn't pick an amount: try it in a plan with your own amount"},
		// Separate returns must both itemize or both take the standard
		// deduction (Publication 501). The former mixed-method comparison
		// understated their combined tax by $219.
		{"s14", "Filing separately", "costs $1,489 more"},
		{"s15", "Itemizing anyway", "never suggested (SerieX already takes the larger deduction)"},
	} {
		l := leftOutOf(job, c.typ, c.title)
		if l == nil || l.Why != c.why {
			t.Errorf("left out %s %s: %+v, want %q", c.typ, c.title, l, c.why)
		}
	}
	for _, typ := range []string{"s16", "s17"} {
		if l := leftOutOf(job, typ, ""); l == nil || !strings.HasPrefix(l.Why, "no penalty expected") {
			t.Errorf("left out %s: %+v", typ, l)
		}
	}
	// a strategy's own reason keeps the capital of a name
	for _, l := range job.LeftOut {
		if strings.HasPrefix(l.Why, "serieX") {
			t.Errorf("a name lost its capital: %+v", l)
		}
	}
	// every strategy type is either used or said why not
	said := map[string]bool{"s01": true, "s04": true, "s07": true, "s19": true}
	for _, l := range job.LeftOut {
		said[l.Type] = true
		if l.Why == "" || l.Title == "" {
			t.Errorf("left out without words: %+v", l)
		}
	}
	for n := 1; n <= 19; n++ {
		if typ := fmt.Sprintf("s%02d", n); !said[typ] {
			t.Errorf("%s is neither used nor left out", typ)
		}
	}
}

// TestOptimizeSameAnswer checks the same inputs give the same answer.
func TestOptimizeSameAnswer(t *testing.T) {
	fx := newFixture(t, withMariaStub(ferrante()))
	a := fx.optimize(t, designLimits)
	// a fresh engine: nothing comes from a cache
	fx2 := *fx
	fx2.eng = engine.New(fx.mgr, engine.Options{Now: func() time.Time { return designDay }})
	b := fx2.optimize(t, designLimits)
	ja, _ := json.Marshal(struct {
		A any
		L any
	}{a.Answers, a.LeftOut})
	jb, _ := json.Marshal(struct {
		A any
		L any
	}{b.Answers, b.LeftOut})
	if string(ja) != string(jb) {
		t.Errorf("two searches differ:\n%s\n%s", ja, jb)
	}
	// The five-second limit permits different amounts of work under CPU
	// contention. Progress is checked independently from the complete plan
	// answers and exclusion reasons, which must remain identical.
	for _, job := range []*engine.OptimizeJob{a, b} {
		if job.Tried <= 0 || job.Total != job.Tried || job.Notice != Notice {
			t.Errorf("invalid completed progress: tried %d of %d, notice %q", job.Tried, job.Total, job.Notice)
		}
		for i := range job.Answers {
			checkAnswer(t, fx, &job.Answers[i])
		}
	}
}

// Independently enumerate the two legal deduction methods for both spouses
// and all four child allocations. This does not call the S14 comparison
// implementation whose result the optimizer reports.
func TestOptimizeSeparateReasonUsesLegalDeductionPair(t *testing.T) {
	fx := newFixture(t, nil)
	run := fx.base(t)
	legal, mixed := int64(1<<62), int64(1<<62)
	compute := func(in calc.Input) int64 {
		t.Helper()
		r, err := calc.Compute(in)
		if err != nil {
			t.Fatal(err)
		}
		return r.Summary.TotalTax - r.Summary.RefundableCredits
	}
	standard := func(in calc.Input) calc.Input {
		in = engine.CloneInput(in)
		gifts := in.Itemized.Charity
		in.Itemized = calc.ItemizedItems{Charity: calc.CharityItems{Cash50: gifts.Cash50, NotForLine12f: gifts.NotForLine12f}}
		in.SpouseItemizes = false
		return in
	}
	itemized := func(in calc.Input) calc.Input {
		in = engine.CloneInput(in)
		in.Itemized.ElectItemize = true
		in.SpouseItemizes = true
		return in
	}
	for mask := 0; mask < 4; mask++ {
		claims := map[string]string{"leo": "taxpayer", "sofia": "taxpayer"}
		if mask&1 != 0 {
			claims["leo"] = "spouse"
		}
		if mask&2 != 0 {
			claims["sofia"] = "spouse"
		}
		pair := run.Work.SeparateReturns(claims)
		if pair == nil {
			t.Fatal("missing separate-return workpaper")
		}
		legal = min(legal, compute(standard(pair.Taxpayer))+compute(standard(pair.Spouse)), compute(itemized(pair.Taxpayer))+compute(itemized(pair.Spouse)))
		mixed = min(mixed, compute(pair.Taxpayer)+compute(pair.Spouse))
	}
	comparison, err := run.Separate(fx.ctx)
	if err != nil {
		t.Fatal(err)
	}
	if comparison == nil || legal != 32421 || mixed != 32202 || comparison.Joint != 30932 || comparison.Separate != legal || comparison.Difference != 1489 {
		t.Fatalf("legal separate pair %d, illegal mixed pair %d, comparison %+v", legal, mixed, comparison)
	}
}

func TestOptimizeFinalProgressIncludesAnswerRuns(t *testing.T) {
	fx := newFixture(t, nil)
	req, err := ReadRequest([]byte(designLimits))
	if err != nil {
		t.Fatal(err)
	}
	last := 0
	b, err := newBuilder(fx.ctx, fx.eng, fx.h, fx.year, req, RunOptions{Progress: func(tried, total int) {
		last = tried
		if tried > total {
			t.Errorf("tried %d of %d", tried, total)
		}
	}}, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	before := b.s.tried
	for _, candidate := range b.s.cands {
		if candidate.typ == "s01" && candidate.person == "taxpayer" {
			b.results = map[string][]pick{"most": {{candidate.idx, candidate.max}}}
			break
		}
	}
	if len(b.results) == 0 {
		t.Fatal("workplace retirement strategy missing from real Ferrante search")
	}
	job, err := b.finish(0, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(job.Answers) == 0 || last <= before {
		t.Fatal("answer did not evaluate the previously unvisited plan")
	}
	if job.Tried != last || job.Total != last {
		t.Fatalf("final count moved backwards: tried %d of %d after progress reported %d", job.Tried, job.Total, last)
	}
	for i := range job.Answers {
		checkAnswer(t, fx, &job.Answers[i])
	}
}

// TestOptimizePaychecks: with Maria's pay stub her 403(b) joins, at what her
// paychecks can carry keeping $1,000 each (final-ux 7: "Maria's 403(b)
// +$3,940, what her paychecks carry"): Most for 2026 is Harold's 401(k), the
// losses, her 403(b) and the HSA.
func TestOptimizePaychecks(t *testing.T) {
	fx := newFixture(t, withMariaStub(ferrante()))
	job := fx.optimize(t, designLimits)
	simple, most := answerOf(job, "simple"), answerOf(job, "most")
	if simple == nil || most == nil || simple == most {
		t.Fatalf("answers %+v", job.Answers)
	}
	var maria *engine.AnswerStep
	hasHSA := false
	for i, s := range most.Steps {
		if s.Type == "s01" && s.Person == "spouse" {
			maria = &most.Steps[i]
		}
		hasHSA = hasHSA || s.Type == "s04"
	}
	if maria == nil || !hasHSA || most.Steps[0].Type != "s01" || most.Steps[0].Person != "taxpayer" || most.Saving <= simple.Saving {
		t.Fatalf("most %+v saves %d (simple %d)", most.Steps, most.Saving, simple.Saving)
	}
	for i := range job.Answers {
		checkAnswer(t, fx, &job.Answers[i])
	}
	// Maria's amount is the card's "What Maria's paychecks can carry"
	ev, err := strategies.Evaluate(fx.ctx, fx.eng, fx.h, fx.year, engine.PlanRequest{Name: "x", Plan: plan(strategy("m", "s01", map[string]any{"person": "spouse"}))})
	if err != nil {
		t.Fatal(err)
	}
	carry := int64(-1)
	for _, q := range ev.Cards[0].Controls[0].QuickPicks {
		if q.Label == "What Maria's paychecks can carry" {
			carry = q.Amount
		}
	}
	if m := *maria; m.Amount != carry || m.Words != fmt.Sprintf("Maria's 403(b) +%s, what Maria's paychecks can carry (−%s)", money(carry), money(m.Saving)) {
		t.Errorf("Maria's step %+v, her paychecks can carry %d", m, carry)
	}
	// every paycheck keeps at least $1,000
	floorKept(t, fx, &most.Plan, 1000_00)
}

// floorKept checks that every changed paycheck of a plan keeps the floor.
func floorKept(t *testing.T, fx *fixture, p *model.Scenario, floor int64) {
	t.Helper()
	pr, err := prepare(fx.ctx, fx.eng, fx.h, fx.year, &engine.PlanRequest{Name: "x", Plan: p})
	if err != nil {
		t.Fatal(err)
	}
	_, items, _, err := applyMoves(fx.ctx, fx.eng, fx.h, fx.year, pr)
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	for _, it := range items {
		for _, pe := range it.Payroll {
			n++
			if !pe.TakeHomeKnown || pe.NoStub || pe.After < floor {
				t.Errorf("%s leaves %d cents a paycheck (known %v, no stub %v), under %d", it.ID, pe.After, pe.TakeHomeKnown, pe.NoStub, floor)
			}
		}
	}
	if n == 0 {
		t.Error("no paycheck changes to check")
	}
}

// TestOptimizeLimits checks each limit of the dialog.
func TestOptimizeLimits(t *testing.T) {
	fx := newFixture(t, nil)
	stepOf := func(job *engine.OptimizeJob, typ string) *engine.AnswerStep {
		for _, a := range job.Answers {
			for i := range a.Steps {
				if a.Steps[i].Type == typ {
					return &a.Steps[i]
				}
			}
		}
		return nil
	}

	// no cash: the HSA, which needs $3,750 by Apr 15, is left out
	job := fx.optimize(t, `{"cash":0}`)
	if stepOf(job, "s04") != nil {
		t.Errorf("an HSA step with no cash: %+v", job.Answers)
	}
	if l := leftOutOf(job, "s04", "health savings"); l == nil || l.Why != "needs more cash than the $0 you could set aside" {
		t.Errorf("HSA left out: %+v", l)
	}
	for _, a := range job.Answers {
		if len(a.Cash) != 0 {
			t.Errorf("cash in %s: %+v", a.Kind, a.Cash)
		}
	}

	// $2,000 of cash: the HSA takes exactly the cash there is
	job = fx.optimize(t, `{"cash":2000}`)
	if s := stepOf(job, "s04"); s == nil || s.Amount != 2000 || s.Saving != 440 || s.Words != "HSA +$2,000 by Apr 15 (−$440)" {
		t.Errorf("HSA with $2,000 of cash: %+v", s)
	}

	// keep $2,000 a paycheck: Harold's 401(k) stops where his paychecks keep
	// $2,000, to the dollar
	job = fx.optimize(t, `{"keepPerPaycheck":2000}`)
	s := stepOf(job, "s01")
	if s == nil || s.Amount >= 14500 || s.Amount <= 0 {
		t.Fatalf("401(k) keeping $2,000 a paycheck: %+v", s)
	}
	for _, a := range job.Answers {
		floorKept(t, fx, &a.Plan, 2000_00)
	}
	base := fx.base(t)
	env, err := strategies.NewEnv(base, base, engine.PlanBand{})
	if err != nil {
		t.Fatal(err)
	}
	after := func(x int64) int64 {
		st := strategies.NewStack(env)
		it := &strategies.Item{ID: "k", Type: "s01", Enabled: true, Params: strategies.Encode(map[string]any{"person": "taxpayer", "amount": x}), Def: strategies.Lookup("s01")}
		if err := it.Def.Apply(st, it); err != nil {
			t.Fatal(err)
		}
		return it.Payroll[0].After
	}
	if after(s.Amount) < 2000_00 || after(s.Amount+1) >= 2000_00 {
		t.Errorf("at %d the paychecks keep %d, one dollar more keeps %d", s.Amount, after(s.Amount), after(s.Amount+1))
	}

	// leave retirement alone
	job = fx.optimize(t, `{"leaveAlone":["retirement"]}`)
	if stepOf(job, "s01") != nil || stepOf(job, "s04") == nil {
		t.Errorf("retirement left alone: %+v", job.Answers)
	}
	if l := leftOutOf(job, "s01", "Harold's 401(k)"); l == nil || l.Why != "left alone, as you asked (retirement)" {
		t.Errorf("left out %+v", l)
	}
	// leave the health account alone
	job = fx.optimize(t, `{"leaveAlone":["health"]}`)
	if stepOf(job, "s04") != nil || stepOf(job, "s01") == nil {
		t.Errorf("health left alone: %+v", job.Answers)
	}
	// least tax without changing paychecks
	job = fx.optimize(t, `{"goal":"keepPaychecks"}`)
	if stepOf(job, "s01") != nil || stepOf(job, "s04") == nil {
		t.Errorf("keep paychecks: %+v", job.Answers)
	}
	if l := leftOutOf(job, "s01", "Harold's 401(k)"); l == nil || l.Why != "it changes paychecks, and you asked for the least tax without changing them" {
		t.Errorf("left out %+v", l)
	}
	// selling at a loss isn't OK: no losses taken
	job = fx.optimize(t, `{"sellAtLoss":false}`)
	if stepOf(job, "s07") != nil {
		t.Errorf("losses taken although selling at a loss isn't OK: %+v", job.Answers)
	}
	if l := leftOutOf(job, "s07", ""); strategies.Lookup("s07") != nil && (l == nil || l.Why != "you said selling at a loss isn't OK") {
		t.Errorf("left out %+v", l)
	}
	// no gifts planned: a giving move has nothing to give
	job = fx.optimize(t, `{"plannedGifts":0}`)
	if strategies.Lookup("s09") != nil {
		if l := leftOutOf(job, "s09", ""); l == nil || l.Why != "no gifts planned (gifts you plan anyway: $0)" {
			t.Errorf("left out %+v", l)
		}
	}
	// one plan: no cash and investments left alone leave Harold's 401(k)
	// alone in every answer, which are then merged
	job = fx.optimize(t, `{"cash":0,"leaveAlone":["investments"]}`)
	if len(job.Answers) != 1 || job.Answers[0].Kind != "simple" || !reflect.DeepEqual(job.Answers[0].Merged, []string{"most", "twoYears"}) ||
		!strings.HasSuffix(job.Message, "One plan worth a look (the most for 2026 answer was the same and the two-year answer was the same):") {
		t.Errorf("merged: %+v %q", job.Answers, job.Message)
	}

	// everything left alone: no plan (paying a bill early doesn't lower this
	// return's tax, and moving income needs the household's own amount)
	job = fx.optimize(t, `{"leaveAlone":["retirement","health","investments","giving","withholding"]}`)
	if len(job.Answers) != 0 || !strings.HasSuffix(job.Message, "No plan beat your current one within these limits. Try more cash, or allow more kinds of strategies.") {
		t.Errorf("nothing allowed: %d answers, %q", len(job.Answers), job.Message)
	}
}

// TestOptimizePenalty: a household that pays too little during the year
// ($60,000 more of capital gain distributions with nothing withheld, and a
// 2025 tax high enough that the 110% rule doesn't protect it). The paying
// strategies (S16, S17) change no tax, only the penalty, so they come last
// and only while a penalty is left (final-ux 7): after Harold's 401(k) his
// paychecks can carry only $166 more withholding, which still lowers it.
func TestOptimizePenalty(t *testing.T) {
	if strategies.Lookup("s16") == nil || strategies.Lookup("s17") == nil {
		t.Skip("S16 and S17 aren't built in this tree")
	}
	d := ferrante()
	d.sections["prior"] = `{"agi": 30000000, "totalTax": 4500000, "fullYearReturn": true, "itemized": false}`
	d.docs[2].data = strings.Replace(d.docs[2].data, `"box2a":391820`, `"box2a":6391820`, 1)
	fx := newFixture(t, d)
	if p := penalty(fx.base(t).Calc); p <= 0 {
		t.Fatalf("the household has no penalty to lower (%d)", p)
	}
	job := fx.optimize(t, designLimits)
	most := answerOf(job, "most")
	if most == nil {
		t.Fatalf("answers %+v", job.Answers)
	}
	last := most.Steps[len(most.Steps)-1]
	if last.Type != "s16" || last.Person != "taxpayer" || last.Saving <= 0 || !strings.Contains(last.Words, " a paycheck (−$") {
		t.Errorf("most %+v", most.Steps)
	}
	for _, a := range job.Answers {
		for i, s := range a.Steps {
			if (s.Type == "s16" || s.Type == "s17") && i != len(a.Steps)-1 {
				t.Errorf("%s: a paying move before other moves: %+v", a.Kind, a.Steps)
			}
		}
	}
	for i := range job.Answers {
		checkAnswer(t, fx, &job.Answers[i])
	}
	floorKept(t, fx, &most.Plan, 1000_00)
	// the estimated payment is left out for the cash it needs, or because the
	// W-4 change lowers the penalty more within the limits
	if l := leftOutOf(job, "s17", ""); l == nil || (!strings.HasPrefix(l.Why, "the penalty is left: paying it down needs more cash than the $8,000") &&
		l.Why != "the plans above save more within your limits") {
		t.Errorf("estimated payment left out: %+v", l)
	}
}

// TestOptimizeRefusals checks the limits the search can't use.
func TestOptimizeRefusals(t *testing.T) {
	for body, field := range map[string]string{
		`{"goal":"most"}`:                      "goal",
		`{"cash":-1}`:                          "cash",
		`{"keepPerPaycheck":-5}`:               "keepPerPaycheck",
		`{"plannedGifts":-1}`:                  "plannedGifts",
		`{"cash":100000001}`:                   "cash",
		`{"leaveAlone":["taxes"]}`:             "leaveAlone.0",
		`{"leaveAlone":["giving","giving"]}`:   "leaveAlone.1",
		`{"cash":"8000"}`:                      "cash",
		`{"sellAtLoss":"yes"}`:                 "sellAtLoss",
		`{"leaveAlone":"retirement"}`:          "leaveAlone",
		`{"goal":"tax","keepPerPaycheck":1.5}`: "keepPerPaycheck",
	} {
		_, err := ReadRequest([]byte(body))
		mustFail(t, err, field)
	}
	if _, err := ReadRequest([]byte(`[1]`)); apperr.As(err) == nil || apperr.As(err).Status != 400 {
		t.Errorf("not an object: %v", err)
	}
	r, err := ReadRequest([]byte(`{"cash":0,"keepPerPaycheck":null}`))
	if err != nil || !r.Given["cash"] || r.Given["keepPerPaycheck"] || r.Given["plannedGifts"] {
		t.Errorf("given %v %v", r.Given, err)
	}
}

// TestOptimizeDefaults: a limit left out takes Planning details or the
// dialog's default.
func TestOptimizeDefaults(t *testing.T) {
	fx := newFixture(t, nil)
	base := fx.base(t)
	env, err := strategies.NewEnv(base, base, engine.PlanBand{})
	if err != nil {
		t.Fatal(err)
	}
	r, _ := ReadRequest([]byte(`{}`))
	l := r.limits(env)
	if l.Goal != "tax" || l.Cash != -1 || l.Floor != 1000_00 || l.Gifts != 1700 || !l.SellAtLoss || l.SellAtGain || len(l.LeaveAlone) != 0 {
		t.Errorf("defaults %+v", l)
	}
	r, _ = ReadRequest([]byte(designLimits))
	l = r.limits(env)
	if l.Cash != 8000 || l.Floor != 1000_00 || l.Gifts != 1700 || !l.SellAtLoss || l.SellAtGain {
		t.Errorf("design limits %+v", l)
	}
}

// TestOptimizeStop: a search stopped before it starts, or out of time,
// answers with what it found so far.
func TestOptimizeStop(t *testing.T) {
	fx := newFixture(t, nil)
	req, _ := ReadRequest([]byte(designLimits))
	ctx, cancel := context.WithCancel(fx.ctx)
	cancel()
	job, err := Optimize(ctx, fx.eng, fx.h, fx.year, req, RunOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if job.State != "stopped" || len(job.Answers) != 0 || !strings.HasPrefix(job.Message, "Stopped after less than a second, with ") ||
		!strings.HasSuffix(job.Message, "No plan found so far beats your current one.") {
		t.Errorf("stopped at once: %s %q", job.State, job.Message)
	}
	// out of time: the 5-second budget, here a nanosecond
	job, err = Optimize(fx.ctx, fx.eng, fx.h, fx.year, req, RunOptions{Budget: time.Nanosecond})
	if err != nil {
		t.Fatal(err)
	}
	if job.State != "stopped" || !strings.HasPrefix(job.Message, "Stopped after ") {
		t.Errorf("out of time: %s %q", job.State, job.Message)
	}
	// a search that may try only a few combinations keeps the best of them
	job, err = Optimize(fx.ctx, fx.eng, fx.h, fx.year, req, RunOptions{MaxEvals: 20})
	if err != nil {
		t.Fatal(err)
	}
	if job.State != "done" || job.Tried < 20 {
		t.Errorf("few combinations: %s tried %d", job.State, job.Tried)
	}
	for i := range job.Answers {
		checkAnswer(t, fx, &job.Answers[i])
	}
}

// TestJobs runs searches as the HTTP routes do: in the background, with
// progress, Stop, and one job per household and year.
func TestJobs(t *testing.T) {
	fx := newFixture(t, nil)
	js := JobsFor(fx.eng)
	if JobsFor(fx.eng) != js {
		t.Fatal("one job list per engine")
	}
	req, _ := ReadRequest([]byte(designLimits))
	j, err := js.Start(fx.ctx, fx.h, fx.year, req)
	if err != nil {
		t.Fatal(err)
	}
	if j.State != "running" || !reJobID.MatchString(j.ID) || j.Message != "Trying combinations…" || j.Answers == nil || j.LeftOut == nil {
		t.Fatalf("started: %+v", j)
	}
	done := wait(t, js, fx, j.ID)
	if done.State != "done" || len(done.Answers) == 0 || done.ID != j.ID {
		t.Fatalf("finished: %s %d answers %q", done.State, len(done.Answers), done.Message)
	}
	// Stop on a finished job returns it as it is
	st, err := js.Stop(fx.h, fx.year, j.ID)
	if err != nil || st.State != "done" || len(st.Answers) != len(done.Answers) {
		t.Errorf("stop after the end: %v %+v", err, st)
	}
	// a new search replaces the one before
	j2, err := js.Start(fx.ctx, fx.h, fx.year, req)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := js.Job(fx.h, fx.year, j.ID); apperr.As(err) == nil || apperr.As(err).Status != 404 {
		t.Errorf("the replaced job: %v", err)
	}
	// Stop keeps the best found so far
	st, err = js.Stop(fx.h, fx.year, j2.ID)
	if err != nil {
		t.Fatal(err)
	}
	switch st.State {
	case "stopped":
		if !strings.HasPrefix(st.Message, "Stopped after ") {
			t.Errorf("stopped: %q", st.Message)
		}
	case "done":
	default:
		t.Errorf("after Stop: %+v", st)
	}
	for i := range st.Answers {
		checkAnswer(t, fx, &st.Answers[i])
	}
	// other households, years and ids
	for _, c := range []struct {
		year int
		id   string
	}{{fx.year, "0123456789abcdef"}, {fx.year, "../../x"}, {2025, j2.ID}} {
		if _, err := js.Job(fx.h, c.year, c.id); apperr.As(err) == nil || apperr.As(err).Status != 404 {
			t.Errorf("job %d %q: %v", c.year, c.id, err)
		}
	}
	// a request the search can't use is refused before a job starts
	bad, _ := ReadRequest([]byte(`{}`))
	bad.Goal = "fast"
	if _, err := js.Start(fx.ctx, fx.h, fx.year, bad); apperr.As(err) == nil || apperr.As(err).Field != "goal" {
		t.Errorf("bad goal: %v", err)
	}
}

func wait(t *testing.T, js *Jobs, fx *fixture, id string) *engine.OptimizeJob {
	t.Helper()
	deadline := time.Now().Add(2 * time.Minute)
	for {
		j, err := js.Job(fx.h, fx.year, id)
		if err != nil {
			t.Fatal(err)
		}
		if j.State != "running" {
			return j
		}
		if j.Tried > j.Total {
			t.Errorf("tried %d of %d", j.Tried, j.Total)
		}
		if time.Now().After(deadline) {
			t.Fatalf("the search is still running: %+v", j)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

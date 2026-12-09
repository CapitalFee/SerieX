package planning

import (
	"fmt"
	"strconv"
	"strings"
	"testing"

	"seriextax/internal/apperr"
	"seriextax/internal/calc"
	"seriextax/internal/engine"
	"seriextax/internal/strategies"
	"seriextax/internal/taxdata"
)

// TestCompare is final-ux 8.2 with two plans: Max savings (Harold's 401(k)
// and the HSA) and Roth idea (the same plus a $20,000 Roth conversion).
func TestCompare(t *testing.T) {
	fx := newFixture(t, nil)
	max := fx.save(t, "Max savings", maxSavings())
	roth := fx.save(t, "Roth idea", plan(strategy("s1", "s01", map[string]any{"person": "taxpayer"}), strategy("s2", "s04", map[string]any{"person": "spouse"}),
		strategy("s3", "s06", map[string]any{"person": "spouse", "amount": 20000})))
	// Max savings is the chosen plan ★
	sec, err := fx.h.Section(fx.ctx, fx.year, "planning")
	if err != nil {
		t.Fatal(err)
	}
	data := strings.Replace(string(sec.Data), `"chosenPlan":""`, `"chosenPlan":"`+itoa(max)+`"`, 1)
	if _, err := fx.h.PutSection(fx.ctx, fx.year, "planning", sec.Rev, []byte(data)); err != nil {
		t.Fatal(err)
	}
	res, err := Compare(fx.ctx, fx.eng, fx.h, fx.year, engine.CompareRequest{Plans: []int64{max, roth}})
	if err != nil {
		t.Fatal(err)
	}
	base := fx.base(t)
	runs := []*engine.Run{base}
	for _, id := range []int64{max, roth} {
		r, err := fx.eng.Prepare(fx.ctx, fx.h, fx.year, &engine.PlanRequest{Scenario: id})
		if err != nil {
			t.Fatal(err)
		}
		runs = append(runs, r)
	}
	if len(res.Columns) != 3 || res.Columns[0].Label != "Your return" || res.Columns[0].Plan != nil || res.Columns[1].Label != "Max savings ★" ||
		res.Columns[1].Words != "2 steps" || res.Columns[2].Words != "Max savings + Roth conversion" || res.Columns[2].Key != runs[2].Result.Key {
		t.Errorf("columns %+v", res.Columns)
	}
	if res.Best != 1 {
		t.Errorf("best column %d", res.Best)
	}
	rows := map[string]engine.CompareRow{}
	for _, r := range res.Rows {
		rows[r.ID] = r
	}
	if len(res.Rows) != 5 || res.Rows[0].ID != "atFiling" || res.Rows[4].ID != "penalty" {
		t.Errorf("rows %+v", res.Rows)
	}
	for i, r := range runs {
		if c := rows["tax"].Cells[i]; c.Value != r.Calc.Summary.TotalTax || c.Change != r.Calc.Summary.TotalTax-base.Calc.Summary.TotalTax {
			t.Errorf("tax cell %d %+v, run %d", i, c, r.Calc.Summary.TotalTax)
		}
		if c := rows["atFiling"].Cells[i]; c.Value != net(r.Calc) {
			t.Errorf("at filing cell %d %+v", i, c)
		}
	}
	want := map[string][]string{
		"atFiling": {"Refund $1,668", "Refund $2,535", "You owe $1,865"},
		"tax":      {"$30,932", "$26,917 ▼4,015 best", "$31,317 ▲385"},
		"takeHome": {"—", "−$11,352", "−$11,352"},
		"cash":     {"—", "$3,750 by Apr 15", "$3,750 by Apr 15"},
		"penalty":  {"no", "no", "no"},
	}
	for id, ws := range want {
		for i, w := range ws {
			if got := rows[id].Cells[i].Words; got != w {
				t.Errorf("%s cell %d %q, want %q", id, i, got, w)
			}
		}
	}
	if !rows["tax"].Cells[1].Best || rows["tax"].Cells[0].Best {
		t.Error("best said in the wrong cell")
	}
	if res.Note != "\"Best\" means the lowest total tax this year. A Roth conversion can pay off in later years, which this table can't show." {
		t.Errorf("note %q", res.Note)
	}
	var refs []string
	for _, l := range res.Lines {
		refs = append(refs, l.Ref)
		if len(l.Values) != 3 {
			t.Errorf("line %s values %v", l.Ref, l.Values)
		}
	}
	if got := strings.Join(refs, " "); got != "f1040:1a f1040:4a f1040:4b f1040:9 f1040:10 f1040:11a f1040:15 f1040:16 f1040:24a f1040:25a f1040:25d f1040:34 f1040:37" {
		t.Errorf("lines that differ: %s", got)
	}
	if l := res.Lines[0]; l.Number != "1a" || l.Values[0] != 214880 || l.Values[1] != 200380 || l.Values[2] != 200380 {
		t.Errorf("line 1a %+v", l)
	}
	// "Show all lines": the lines that don't differ too, and the repeated ones
	all, err := Compare(fx.ctx, fx.eng, fx.h, fx.year, engine.CompareRequest{Plans: []int64{max, roth}, AllLines: true})
	if err != nil {
		t.Fatal(err)
	}
	has := map[string]bool{}
	for _, l := range all.Lines {
		has[l.Ref] = true
	}
	for _, ref := range []string{"f1040:2b", "f1040:3b", "f1040:1z", "f1040:11b", "f1040:24c", "f1040:33"} {
		if !has[ref] {
			t.Errorf("all lines lacks %s", ref)
		}
	}
	// your return alone
	one, err := Compare(fx.ctx, fx.eng, fx.h, fx.year, engine.CompareRequest{})
	if err != nil || len(one.Columns) != 1 || len(one.Lines) != 0 || one.Rows[1].Cells[0].Words != "$30,932" {
		t.Errorf("your return alone: %v %+v", err, one)
	}
	// refusals
	for _, c := range []struct {
		plans  []int64
		status int
		field  string
	}{
		{[]int64{max, roth, 3, 4, 5}, 400, "plans"},
		{[]int64{max, max}, 400, "plans.1"},
		{[]int64{0}, 400, "plans.0"},
		{[]int64{999}, 404, ""},
	} {
		_, err := Compare(fx.ctx, fx.eng, fx.h, fx.year, engine.CompareRequest{Plans: c.plans})
		if ae := apperr.As(err); ae == nil || ae.Status != c.status || ae.Field != c.field {
			t.Errorf("plans %v: %v", c.plans, err)
		}
	}
}

func itoa(n int64) string { return strconv.FormatInt(n, 10) }

// TestIncomeSits is final-ux 8.4 on the Ferrante return.
func TestIncomeSits(t *testing.T) {
	fx := newFixture(t, nil)
	base := fx.base(t)
	res, err := IncomeSits(fx.ctx, fx.eng, fx.h, fx.year, engine.PlanRequest{})
	if err != nil {
		t.Fatal(err)
	}
	b := base.Calc.Summary.Bracket
	if res.Plan != nil || res.Sentence != "Regular taxable income of "+money(b.OrdinaryIncome)+" fills the brackets; "+money(b.PreferentialIncome)+" of dividends and gains sits on top at 15%." {
		t.Errorf("sentence %q", res.Sentence)
	}
	if res.GainsSentence != "Dividends and gains pay 0% only up to $98,900 of taxable income, so yours pay 15%." {
		t.Errorf("gains %q", res.GainsSentence)
	}
	want := []engine.BracketRow{
		{Rate: 0.32, Label: "32% and up", From: 403550, State: "above"},
		{Rate: 0.24, Label: "24%", From: 211400, To: 403550, State: "above", Words: "starts " + money(211400-b.OrdinaryIncome) + " above your regular income"},
		{Rate: 0.22, Label: "22%", From: 100800, To: 211400, Filled: b.OrdinaryIncome - 100800, State: "here", Words: "you are here"},
		{Rate: 0.12, Label: "12%", From: 24800, To: 100800, Filled: 76000, State: "full", Words: "full"},
		{Rate: 0.10, Label: "10%", From: 0, To: 24800, Filled: 24800, State: "full", Words: "full"},
	}
	if len(res.Brackets) != len(want) {
		t.Fatalf("brackets %+v", res.Brackets)
	}
	for i := range want {
		if res.Brackets[i] != want[i] {
			t.Errorf("bracket %d %+v, want %+v", i, res.Brackets[i], want[i])
		}
	}
	agi := base.Calc.Summary.AGI
	wantTh := []struct{ id, words string }{
		{"niit", "starts " + money(250000-agi) + " above your income (adjusted gross income over $250,000)"},
		{"addlMedicare", "after $21,120 more wages (Medicare wages over $250,000)"},
		{"roth", "after " + money(242000-agi) + " more income (from $242,000)"},
		{"childCredit", "after " + money(400000-agi) + " more income (over $400,000)"},
	}
	if len(res.Thresholds) != len(wantTh) {
		t.Fatalf("thresholds %+v", res.Thresholds)
	}
	for i, w := range wantTh {
		th := res.Thresholds[i]
		if th.ID != w.id || th.Words != w.words || th.Rule == "" || th.Name == "" {
			t.Errorf("threshold %d %+v, want %s %q", i, th, w.id, w.words)
		}
	}
	if th := res.Thresholds[2]; th.Distance != 242000-agi || !strings.Contains(th.Rule, "Notice 2025-67") {
		t.Errorf("Roth threshold %+v", th)
	}
	// a plan moves the income: Harold's 401(k) takes $14,500 off
	sid := fx.save(t, "Max savings", maxSavings())
	pl, err := IncomeSits(fx.ctx, fx.eng, fx.h, fx.year, engine.PlanRequest{Scenario: sid})
	if err != nil {
		t.Fatal(err)
	}
	if pl.Plan == nil || pl.Plan.ID != sid || pl.Brackets[2].Filled != b.OrdinaryIncome-100800-14500-3750 {
		t.Errorf("plan: %+v %+v", pl.Plan, pl.Brackets[2])
	}
	planAGI := agi - 14500 - 3750
	for _, th := range pl.Thresholds {
		if th.ID == "roth" && (th.Distance != 242000-planAGI || th.Words != "after "+money(242000-planAGI)+" more income (from $242,000)") {
			t.Errorf("the plan's Roth line: %+v", th)
		}
	}
}

// TestIncomeSitsRetiree: a single retiree whose Social Security is partly
// taxed is told when more of it will be.
func TestIncomeSitsRetiree(t *testing.T) {
	d := &fxData{
		people: `{"taxpayer":{"firstName":"Rosa","lastName":"Ortiz","birthDate":"1958-04-02","idKind":"ssn"},"dependents":[]}`,
		now:    designDay,
		sections: map[string]string{
			"profile": `{"married": false, "filingStatus": "single",
			 "address": {"street":"12 Elm St","apt":"","city":"Salem","state":"OR","zip":"97301","country":"","province":"","postalCode":""},
			 "dependents": [], "digitalAssets": false, "deduction": "auto"}`,
		},
		docs: []fxDoc{
			{"ssa1099", "SSA-1099", "taxpayer", `{"status":"paper","box3":3000000,"box5":3000000}`},
			{"1099r", "1099-R Harbor IRA", "taxpayer", `{"status":"paper","issuerName":"Harbor IRA","issuerTin":"91-1111111","box1":1000000,"box2a":1000000,"box7":["7"],"iraSepSimple":true}`},
			{"1099int", "1099-INT Coastal", "taxpayer", `{"status":"paper","issuerName":"Coastal Credit Union","issuerTin":"92-2222222","box1":100000}`},
		},
	}
	fx := newFixture(t, d)
	res, err := IncomeSits(fx.ctx, fx.eng, fx.h, fx.year, engine.PlanRequest{})
	if err != nil {
		t.Fatal(err)
	}
	var ss *engine.Threshold
	for i := range res.Thresholds {
		if res.Thresholds[i].ID == "socialSecurity" {
			ss = &res.Thresholds[i]
		}
	}
	// provisional income: $11,000 of other income plus half of $30,000 =
	// $26,000, over the $25,000 base: up to 85% is taxed from $34,000
	if ss == nil || ss.Distance != 8000 || ss.Words != "more of it is taxed after $8,000 more income (up to 85% over $34,000)" {
		t.Errorf("Social Security threshold %+v in %+v", ss, res.Thresholds)
	}
}

// TestIncomeSitsEducation: a family whose education credit (the American
// opportunity credit for Leo) starts to shrink a little above its income is
// told where, found by running the calculator; one whose credit is already
// shrinking is told how fast.
func TestIncomeSitsEducation(t *testing.T) {
	family := func(haroldWages int64) *fxData {
		d := ferrante()
		d.docs[0] = fxDoc{"w2", "W-2 Brightline Logistics", "taxpayer", fmt.Sprintf(`{"status":"paper","issuerName":"Brightline Logistics","issuerTin":"12-3456789",
		  "box1":%d,"box2":900000,"box3":%d,"box4":496000,"box5":%d,"box6":116000,"box12":[{"code":"D","amount":500000}],"retirementPlan":true}`, haroldWages, haroldWages, haroldWages)}
		d.sections["education"] = `{"students":[{"person":"leo","institutions":[{"name":"State University","address":"100 College Avenue, Salem, OR 97301","ein":"93-6000123","received1098T":true,"received1098TBox7PriorYear":false}],
		  "aotcClaimedFourYears":false,"halfTime":true,"completedFirstFourYears":false,"felonyDrugConviction":false,"tuitionAndFees":0,"courseMaterials":0,"taxFreeAid":0,"credit":"auto"}]}`
		return d
	}
	educationOf := func(t *testing.T, fx *fixture) *engine.Threshold {
		t.Helper()
		res, err := IncomeSits(fx.ctx, fx.eng, fx.h, fx.year, engine.PlanRequest{})
		if err != nil {
			t.Fatal(err)
		}
		for i := range res.Thresholds {
			if res.Thresholds[i].ID == "education" {
				return &res.Thresholds[i]
			}
		}
		t.Fatalf("no education threshold in %+v", res.Thresholds)
		return nil
	}

	// $65,000 of wages for Harold: income a little under where the credit
	// starts to shrink ($160,000 on a joint return)
	fx := newFixture(t, family(6500000))
	base := fx.base(t)
	value := func(x int64) int64 {
		r, err := base.Alt(func(in *calc.Input) { addOtherIncome(in, x) })
		if err != nil {
			t.Fatal(err)
		}
		return strategies.Line(r, "f8863", "7") + strategies.Line(r, "f8863", "18")
	}
	credit := value(0)
	if credit != 2500 || base.Calc.Summary.AGI >= 160000 {
		t.Fatalf("credit %d at an income of %d", credit, base.Calc.Summary.AGI)
	}
	ed := educationOf(t, fx)
	// the credit holds up to the distance and shrinks right after it
	if ed.Distance <= 0 || value(ed.Distance-50) < credit || value(ed.Distance) >= credit {
		t.Errorf("education threshold %+v: credit %d, %d before, %d at it", ed, credit, value(ed.Distance-50), value(ed.Distance))
	}
	if ed.Words != fmt.Sprintf("after about %s more income (adjusted gross income over about %s)", money(ed.Distance), money(base.Calc.Summary.AGI+ed.Distance)) {
		t.Errorf("words %q", ed.Words)
	}

	// $80,000: the credit is already shrinking, $125 for each $1,000
	fx = newFixture(t, family(8000000))
	if ed := educationOf(t, fx); ed.Distance != 0 || ed.Words != "shrinking: each $1,000 more income takes about $125 off" {
		t.Errorf("shrinking: %+v", ed)
	}
}

// TestIncomeSitsMinimumTax: the alternative minimum tax is listed when it
// comes close (here through stock option spreads, Form 6251 line 2i) and
// when it applies.
func TestIncomeSitsMinimumTax(t *testing.T) {
	fx := newFixture(t, nil)
	base := fx.base(t)
	td, err := taxdata.For(2026)
	if err != nil {
		t.Fatal(err)
	}
	runWith := func(spread int64) *engine.Run {
		in := engine.CloneInput(base.Input)
		in.OtherTaxForms.AMT.ISOSpread = calc.Amount{Cents: spread * 100}
		res, err := fx.eng.Compute(in)
		if err != nil {
			t.Fatal(err)
		}
		r := *base
		r.Input, r.Calc = in, res
		return &r
	}
	gapAt := func(spread int64) (int64, int64) {
		r := runWith(spread)
		tmt, _ := strategies.LineOf(r.Calc, "f6251", "", "9")
		reg, _ := strategies.LineOf(r.Calc, "f6251", "", "10")
		return reg - tmt, strategies.Line(r.Calc, "f6251", "11")
	}
	// the spread where the tentative minimum tax comes within $500
	lo, hi := int64(0), int64(400000)
	for hi-lo > 100 {
		m := (lo + hi) / 2
		if gap, _ := gapAt(m); gap > 500 {
			lo = m
		} else {
			hi = m
		}
	}
	gap, amt := gapAt(hi)
	if gap <= 0 || gap > 500 || amt != 0 {
		t.Fatalf("no close spread found: gap %d, minimum tax %d at %d", gap, amt, hi)
	}
	amtOf := func(r *engine.Run) *engine.Threshold {
		ths, err := thresholds(fx.ctx, r, td)
		if err != nil {
			t.Fatal(err)
		}
		for i := range ths {
			if ths[i].ID == "amt" {
				return &ths[i]
			}
		}
		return nil
	}
	if th := amtOf(runWith(hi)); th == nil || th.Distance != gap || th.Words != "close: the tentative minimum tax (Form 6251 line 9) is "+money(gap)+" below your regular tax" {
		t.Errorf("close: %+v (gap %d)", th, gap)
	}
	_, amt = gapAt(hi + 20000)
	if th := amtOf(runWith(hi + 20000)); amt <= 0 || th == nil || th.Words != "applies: it adds "+money(amt)+" (Form 6251)" {
		t.Errorf("applies: %+v (minimum tax %d)", th, amt)
	}
	if th := amtOf(base); th != nil {
		t.Errorf("the Ferrante return is far from the minimum tax: %+v", th)
	}
}

// TestNextThousand is "What the next $1,000 costs" on the Ferrante return:
// 22% now, 25.8% once the 3.8% tax starts.
func TestNextThousand(t *testing.T) {
	fx := newFixture(t, nil)
	base := fx.base(t)
	res, err := NextThousand(fx.ctx, fx.eng, fx.h, fx.year, "", engine.PlanRequest{})
	if err != nil {
		t.Fatal(err)
	}
	if res.Kind != "wages" || res.Step != 1000 || len(res.Points) != NextPoints {
		t.Fatalf("kind %s step %d points %d", res.Kind, res.Step, len(res.Points))
	}
	if p := res.Points[0]; p.Extra != 0 || p.Tax != 220 || p.Rate != 0.22 {
		t.Errorf("first point %+v", p)
	}
	// a point checked against two calculator runs made by hand
	k := 12
	tax := func(x int64) int64 {
		r, err := base.Alt(func(in *calc.Input) {
			in.W2s[0].Wages.Cents += x * 100
			in.W2s[0].SSWages.Cents += x * 100
			in.W2s[0].MedicareWages.Cents += x * 100
		})
		if err != nil {
			t.Fatal(err)
		}
		return r.Summary.TotalTax - r.Summary.RefundableCredits
	}
	if got := tax(13000) - tax(12000); res.Points[k].Tax != got || res.Points[k].Rate != float64(got)/1000 {
		t.Errorf("point %d %+v, by hand %d", k, res.Points[k], got)
	}
	if res.Points[k].Tax != 258 {
		t.Errorf("past the 3.8%% line the next $1,000 costs %d", res.Points[k].Tax)
	}
	if !strings.HasPrefix(res.Words, "Tax on the next $1,000 of wages: $220 now (22%); $258 (25.8%) after $9,000 more, as the 3.8% tax on investment income starts") {
		t.Errorf("words %q", res.Words)
	}
	for _, kind := range []string{"ira", "longTermGains", "deductions"} {
		r, err := NextThousand(fx.ctx, fx.eng, fx.h, fx.year, kind, engine.PlanRequest{})
		if err != nil {
			t.Fatal(err)
		}
		if r.Kind != kind || len(r.Points) != NextPoints {
			t.Errorf("%s: %d points", kind, len(r.Points))
		}
		first := map[string]int64{"ira": 220, "longTermGains": 150, "deductions": 220}[kind]
		if r.Points[0].Tax != first {
			t.Errorf("%s: the first $1,000 %d, want %d", kind, r.Points[0].Tax, first)
		}
	}
	if _, err := NextThousand(fx.ctx, fx.eng, fx.h, fx.year, "bonus", engine.PlanRequest{}); apperr.As(err) == nil || apperr.As(err).Field != "kind" {
		t.Errorf("unknown kind: %v", err)
	}
	// a plan: the 401(k) moves income down, so the 3.8% line is further away
	sid := fx.save(t, "Max savings", maxSavings())
	pl, err := NextThousand(fx.ctx, fx.eng, fx.h, fx.year, "wages", engine.PlanRequest{Scenario: sid})
	if err != nil {
		t.Fatal(err)
	}
	if pl.Points[12].Tax != 220 {
		t.Errorf("in the plan the 13th $1,000 costs %d", pl.Points[12].Tax)
	}
}

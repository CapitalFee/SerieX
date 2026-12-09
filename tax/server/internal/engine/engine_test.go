package engine

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"seriextax/internal/calc"
	"seriextax/internal/model"
	"seriextax/internal/store"
)

// fixedNow pins "today" to the design's planning date, Nov 1, 2026.
func fixedNow() time.Time { return time.Date(2026, time.November, 1, 10, 0, 0, 0, time.Local) }

func newEngine(mgr *store.Manager) *Engine { return New(mgr, Options{Now: fixedNow}) }

func line(t *testing.T, res *YearResult, ref string) *Line {
	t.Helper()
	for i := range res.Forms {
		for j := range res.Forms[i].Lines {
			if res.Forms[i].Lines[j].Ref == ref {
				return &res.Forms[i].Lines[j]
			}
		}
	}
	t.Fatalf("no line %s", ref)
	return nil
}

func TestFerranteResult(t *testing.T) {
	mgr := newStore(t)
	h := newFerrante(t, mgr)
	e := newEngine(mgr)
	res, err := e.Year(context.Background(), h, 2026, nil)
	if err != nil {
		t.Fatal(err)
	}
	harold := docID(t, h, 2026, "W-2 Brightline Logistics")
	maria := docID(t, h, 2026, "W-2 Lakeview School District")
	meridian := docID(t, h, 2026, "Meridian Brokerage statement")
	harbor := docID(t, h, 2026, "1098 Harbor Bank")

	if res.Year != 2026 || res.Kind != "return" || res.Layout != "2026" || res.Today != "2026-11-01" || res.Plan != nil {
		t.Errorf("header: year %d kind %q layout %q today %q plan %v", res.Year, res.Kind, res.Layout, res.Today, res.Plan)
	}
	tot := res.Totals

	// the plain summary adds up and every row explains a real line
	rows := map[string]SummaryRow{}
	for _, r := range res.Summary {
		rows[r.ID] = r
		if r.Line == "" {
			if r.Amount != 0 {
				t.Errorf("summary row %s has %d but no line", r.ID, r.Amount)
			}
			continue
		}
		if line(t, res, r.Line).Value < 0 {
			t.Errorf("summary row %s explains a negative line", r.ID)
		}
	}
	if rows["totalIncome"].Amount-rows["adjustments"].Amount != rows["agi"].Amount {
		t.Errorf("total income %d − adjustments %d ≠ AGI %d", rows["totalIncome"].Amount, rows["adjustments"].Amount, rows["agi"].Amount)
	}
	if rows["agi"].Amount-rows["deductions"].Amount != rows["taxableIncome"].Amount {
		t.Errorf("AGI − deductions ≠ taxable income")
	}
	if rows["tax"].Amount-rows["credits"].Amount+rows["otherTaxes"].Amount != rows["totalTax"].Amount {
		t.Errorf("tax − credits + other taxes ≠ total tax")
	}
	if rows["paid"].Amount-rows["totalTax"].Amount != rows["result"].Amount || rows["result"].Label != "Refund so far" {
		t.Errorf("paid %d − total tax %d vs result %+v", rows["paid"].Amount, rows["totalTax"].Amount, rows["result"])
	}
	if rows["totalTax"].Tag != "24a" || rows["totalTax"].Line != "f1040:24a" {
		t.Errorf("total tax row tag %q line %q", rows["totalTax"].Tag, rows["totalTax"].Line)
	}
	wantWords := map[string]string{
		"totalIncome": "wages, interest, dividends, IRA payout, gains",
		"adjustments": "teacher costs",
		"agi":         "many limits use this number",
		"credits":     "child tax credit (Sofia) and credit for other dependents",
		"paid":        "withheld from pay $31,800 and from the IRA payout $800",
		"result":      "“so far”: Harold's W-2 is an estimate and 1 question is open",
	}
	for id, w := range wantWords {
		if rows[id].Words != w {
			t.Errorf("summary %s words %q, want %q", id, rows[id].Words, w)
		}
	}
	if !strings.HasPrefix(rows["tax"].Words, "22% on regular income; 15% on $") {
		t.Errorf("tax words %q", rows["tax"].Words)
	}
	if !strings.HasPrefix(rows["deductions"].Words, "standard $32,200 + cash gifts $1,700; $") {
		t.Errorf("deduction words %q", rows["deductions"].Words)
	}

	// result box (final-ux 2.2)
	b := res.ResultBox
	if b.State != "refund" || b.Amount != tot.Overpaid || b.Headline != "Refund so far "+money(tot.Overpaid) || !b.Estimate || !b.SoFar {
		t.Errorf("result box %+v", b)
	}
	if b.Second != "Total tax "+money(tot.TotalTax) ||
		b.Hover != fmt.Sprintf("Total tax %s · paid during the year $32,600 · difference: refund %s. “So far” because Harold's W-2 is an estimate and 1 question is open.", money(tot.TotalTax), money(tot.Overpaid)) {
		t.Errorf("result box words %q / %q", b.Second, b.Hover)
	}
	if res.Status.Estimates != 1 || res.Status.Questions != 1 || res.Status.Expected != 0 || len(res.Status.Items) != 2 {
		t.Errorf("status %+v", res.Status)
	}

	// traces, families and flags (final-ux 4.1)
	l1a := line(t, res, "f1040:1a")
	if want := []string{fmt.Sprintf("doc:%d:box1", harold), fmt.Sprintf("doc:%d:box1", maria)}; !sameSet(l1a.Trace, want) {
		t.Errorf("1a trace %v, want %v", l1a.Trace, want)
	}
	if l1a.Family != FamilyWages || !l1a.Estimate || l1a.Value != 214880 {
		t.Errorf("1a %+v", l1a)
	}
	if l1a.Explain.Math != "W-2 box 1, Brightline Logistics (Harold) 152,000.00 + W-2 box 1, Lakeview School District (Maria) 62,880.00 = 214,880" &&
		!strings.HasSuffix(l1a.Explain.Math, "= 214,880") {
		t.Errorf("1a math %q", l1a.Explain.Math)
	}
	l2b := line(t, res, "f1040:2b")
	if want := []string{fmt.Sprintf("doc:%d:int.box1", meridian), fmt.Sprintf("doc:%d:int.box3", meridian)}; !sameSet(l2b.Trace, want) || l2b.Family != FamilyInterest {
		t.Errorf("2b trace %v family %s", l2b.Trace, l2b.Family)
	}
	if l := line(t, res, "f1040:4b"); l.Question != fmt.Sprintf("question:doc:%d:taxable", meridian) || l.Family != FamilyRetirement {
		t.Errorf("4b question %q family %s", l.Question, l.Family)
	}
	if l := line(t, res, "f1040:7a"); l.Family != FamilySales || len(l.Trace) != 3 {
		t.Errorf("7a family %s trace %v", l.Family, l.Trace)
	}
	l9 := line(t, res, "f1040:9")
	if l9.Family != FamilyOther || l9.Estimate || l9.Question != "" || len(l9.Families) != 5 {
		t.Errorf("9 family %s estimate %v question %q families %v", l9.Family, l9.Estimate, l9.Question, l9.Families)
	}
	for _, f := range l9.Families {
		if f.Family == FamilySales && f.Cents != 892244 {
			t.Errorf("sales share of line 9 is %d cents, want the gains 892,244 (proceeds less cost plus distributions)", f.Cents)
		}
	}
	if l := line(t, res, "f1040:25d"); l.Family != FamilyPaid || l.Explain.Math != "Line 25a 31,800 + Line 25b 800 = 32,600" {
		t.Errorf("25d family %s math %q", l.Family, l.Explain.Math)
	}
	if l := line(t, res, "f1040:11a"); !slices.Contains(l.Explain.UsedOn, "f1040:11b") || l.Explain.Math == "" {
		t.Errorf("11a used on %v math %q", l.Explain.UsedOn, l.Explain.Math)
	}
	if l := line(t, res, "f1040:16"); l.Explain.Sheet != "qdcg" || l.Explain.Change == "" {
		t.Errorf("16 sheet %q change %q", l.Explain.Sheet, l.Explain.Change)
	}
	// every Src a line names is in Sources
	for _, f := range res.Forms {
		for _, l := range f.Lines {
			for _, s := range l.Trace {
				if _, ok := res.Sources[s]; !ok {
					t.Errorf("%s traces %s, which is not in sources", l.Ref, s)
				}
			}
		}
	}

	// box destinations (final-ux 4.1 rule 3)
	boxes := map[string]BoxDestination{}
	for _, bd := range res.Boxes {
		boxes[fmt.Sprintf("%d:%s", bd.DocumentID, bd.Field)] = bd
	}
	check := func(key string, used bool, tag, why string) {
		t.Helper()
		bd, ok := boxes[key]
		if !ok {
			t.Errorf("no box %s", key)
			return
		}
		if bd.Used != used || bd.Tag != tag || bd.Why != why {
			t.Errorf("box %s: used %v tag %q why %q; want %v %q %q", key, bd.Used, bd.Tag, bd.Why, used, tag, why)
		}
	}
	check(fmt.Sprintf("%d:box1", harold), true, "→ 1a", "")
	check(fmt.Sprintf("%d:box2", maria), true, "→ 25a", "")
	check(fmt.Sprintf("%d:states.0.stateTax", harold), false, "→ Schedule A 5a", "not used: the standard deduction is larger")
	check(fmt.Sprintf("%d:box1", harbor), false, "→ Schedule A 8a", "not used: the standard deduction is larger")
	if bd := boxes[fmt.Sprintf("%d:div.box3", meridian)]; bd.Used || !strings.HasPrefix(bd.Why, "Not taxed") || bd.Tag != bd.Why {
		t.Errorf("1099-DIV box 3: %+v", bd)
	}
	check(fmt.Sprintf("%d:div.box2a", meridian), true, "→ 7a through Schedule D", "")
	check(fmt.Sprintf("%d:b.sales.0.costBasis", meridian), true, "→ 7a through Schedule D", "")
	check(fmt.Sprintf("%d:int.box3", meridian), true, "→ 2b", "")

	// workpaper tie-out
	wp := res.Workpaper
	// every line the boxes go to ties out (which lines depends on where the workpaper sends each amount)
	if !wp.TiesOut || !strings.HasPrefix(wp.Words, "Ties out: 1a ✓ 2b ✓ 3a ✓ 3b ✓ 7a ✓ 25a ✓ 25b ✓") || !strings.Contains(wp.Words, "Schedule D 13 ✓") {
		t.Errorf("tie-out %q (ties out %v): %+v", wp.Words, wp.TiesOut, wp.TieOut)
	}
	if len(wp.Groups) == 0 || wp.Groups[0].ID != "work" {
		t.Errorf("workpaper groups %+v", wp.Groups)
	}

	// deduction meter (2026 has line 12f)
	m := res.Meter
	if m.Used != "standard" || m.Standard != 32200 || m.CashGifts != 1700 || m.StandardTotal != 33900 || !m.HasCashGifts ||
		m.Difference != 33900-m.Itemized || m.Choice != "auto" {
		t.Errorf("meter %+v", m)
	}
	if want := fmt.Sprintf("Standard deduction $32,200 + cash gifts for people who don't itemize $1,700 = $33,900, used · itemizing %s (%s less)", money(m.Itemized), money(m.Difference)); m.Words != want {
		t.Errorf("meter words %q, want %q", m.Words, want)
	}

	// forms: included, unused and not needed, with reasons
	states := map[string]FormState{}
	for _, fs := range res.AllForms {
		states[fs.ID] = fs
	}
	for id, st := range map[string]string{"f1040": "included", "f1040s1": "included", "f1040sb": "included", "f1040sd": "included",
		"f1040s8": "included", "f1040sa": "unused", "f8949": "notNeeded", "f8889": "notNeeded"} {
		if states[id].State != st {
			t.Errorf("%s is %q, want %q", id, states[id].State, st)
		}
	}
	if !strings.Contains(states["f8949"].Reason, "straight to Schedule D") || !strings.Contains(states["f1040sa"].Reason, "is larger than itemizing") {
		t.Errorf("reasons: %q / %q", states["f8949"].Reason, states["f1040sa"].Reason)
	}
	foundA := false
	for _, u := range res.Unused {
		if u.Reason == "" {
			t.Errorf("unused %s has no reason", u.ID)
		}
		foundA = foundA || u.ID == "f1040sa"
	}
	if !foundA {
		t.Errorf("Schedule A is not among the unused forms: %d unused", len(res.Unused))
	}
	for _, f := range res.Forms {
		if f.Revision != "2026dft" || !f.Draft || f.Why == "" || f.Tab == "" {
			t.Errorf("form %s: revision %q draft %v why %q tab %q", f.ID, f.Revision, f.Draft, f.Why, f.Tab)
		}
	}
	var qdcg *Worksheet
	for i := range res.Worksheets {
		if res.Worksheets[i].ID == "qdcg" {
			qdcg = &res.Worksheets[i]
		}
	}
	if qdcg == nil || len(qdcg.Lines) < 10 || !strings.HasPrefix(qdcg.Note, "2025 worksheet with 2026 amounts") {
		t.Errorf("qualified dividends worksheet %+v", qdcg)
	}
	if res.Tables.Text != "2026 tax amounts published by the IRS (Revenue Procedure 2025-32, Notice 2025-67) · forms: IRS drafts · checked Nov 1, 2026" {
		t.Errorf("tables line %q", res.Tables.Text)
	}
	if !slices.Contains(res.Pending, "findings") || len(res.Findings) != 0 || res.Counts.Words != "No findings" {
		t.Errorf("pending %v findings %v counts %+v", res.Pending, res.Findings, res.Counts)
	}
	// numbers: income rows and the deduction comparison
	if res.Numbers[0].ID != "income" || res.Numbers[0].Total != tot.TotalIncome || len(res.Numbers[0].Rows) != 5 {
		t.Errorf("your numbers income %+v", res.Numbers[0])
	}
	// lists are never null in JSON
	raw, _ := json.Marshal(res)
	for _, k := range []string{`"forms":null`, `"lines":null`, `"trace":null`, `"boxes":null`, `"summary":null`, `"findings":null`, `"inputs":null`, `"usedOn":null`, `"items":null`} {
		if strings.Contains(string(raw), k) {
			t.Errorf("JSON has %s", k)
		}
	}
}

func sameSet(a, b []string) bool {
	x, y := slices.Clone(a), slices.Clone(b)
	sort.Strings(x)
	sort.Strings(y)
	return slices.Equal(x, y)
}

func TestCacheAndKeys(t *testing.T) {
	mgr := newStore(t)
	h := newFerrante(t, mgr)
	e := newEngine(mgr)
	ctx := context.Background()
	first, err := e.Year(ctx, h, 2026, nil)
	if err != nil {
		t.Fatal(err)
	}
	again, err := e.Year(ctx, h, 2026, nil)
	if err != nil {
		t.Fatal(err)
	}
	if first.Cached || !again.Cached || first.Key != again.Key || e.Stats().Runs != 1 || e.Stats().RunHits != 1 {
		t.Fatalf("cache: first %v again %v keys %s %s stats %+v", first.Cached, again.Cached, first.Key, again.Key, e.Stats())
	}
	// a saved change makes a new key and a new run
	id := docID(t, h, 2026, "W-2 Lakeview School District")
	d, err := h.Document(ctx, 2026, id)
	if err != nil {
		t.Fatal(err)
	}
	var w2 model.FormW2
	if err := json.Unmarshal(d.Data, &w2); err != nil {
		t.Fatal(err)
	}
	w2.Wages += 124000 // $1,240 more, as in final-ux 3.4
	raw, _ := json.Marshal(w2)
	if _, err := h.UpdateDocument(ctx, 2026, id, d.Rev, nil, nil, nil, raw); err != nil {
		t.Fatal(err)
	}
	changed, err := e.Year(ctx, h, 2026, nil)
	if err != nil {
		t.Fatal(err)
	}
	if changed.Cached || changed.Key == first.Key || e.Stats().Runs != 2 {
		t.Fatalf("after a change: cached %v key %s stats %+v", changed.Cached, changed.Key, e.Stats())
	}
	if changed.Totals.TotalIncome != first.Totals.TotalIncome+1240 {
		t.Errorf("total income %d after a $1,240 raise, was %d", changed.Totals.TotalIncome, first.Totals.TotalIncome)
	}
	// the calculator cache is keyed by input: the same input is figured once
	before := e.Stats()
	r1, err := e.Compute(changed.input(t, e, h))
	if err != nil {
		t.Fatal(err)
	}
	if e.Stats().Calcs != before.Calcs || e.Stats().CalcHits != before.CalcHits+1 || r1.Summary.TotalTax != changed.Totals.TotalTax {
		t.Errorf("calculator cache: before %+v after %+v", before, e.Stats())
	}
}

// input returns the calculator input of a result's run.
func (r *YearResult) input(t *testing.T, e *Engine, h *store.Household) calc.Input {
	t.Helper()
	run, err := e.Prepare(context.Background(), h, r.Year, nil)
	if err != nil {
		t.Fatal(err)
	}
	return run.Input
}

// TestRunSpeed measures one whole uncached run (store read, workpaper,
// calculator with its marginal-rate run, assembly): it must stay well under
// 50 ms (final-ux 4.1 rule 6).
func TestRunSpeed(t *testing.T) {
	mgr := newStore(t)
	h := newFerrante(t, mgr)
	ctx := context.Background()
	// warm the lazily loaded tables (forms catalog, tax data)
	if _, err := newEngine(mgr).Year(ctx, h, 2026, nil); err != nil {
		t.Fatal(err)
	}
	const n = 40
	ms := make([]float64, 0, n)
	for i := 0; i < n; i++ {
		e := newEngine(mgr) // a fresh engine: nothing cached
		start := time.Now()
		res, err := e.Year(ctx, h, 2026, nil)
		if err != nil {
			t.Fatal(err)
		}
		ms = append(ms, float64(time.Since(start).Microseconds())/1000)
		if res.Cached {
			t.Fatal("a fresh engine served from a cache")
		}
	}
	sort.Float64s(ms)
	median, p95, worst := ms[n/2], ms[n*95/100], ms[n-1]
	t.Logf("one uncached run of the Ferrante 2026 return: median %.2f ms, 95th percentile %.2f ms, slowest %.2f ms (%d runs)", median, p95, worst, n)
	// The median is the run time; the slowest runs measure the machine too:
	// "go test ./..." runs every package's tests at once, next to other
	// work, and a busy machine can pause any run for tens of milliseconds.
	if median >= 50 {
		t.Errorf("median %.2f ms is not under 50 ms", median)
	}
	// a cached answer
	e := newEngine(mgr)
	if _, err := e.Year(ctx, h, 2026, nil); err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	if _, err := e.Year(ctx, h, 2026, nil); err != nil {
		t.Fatal(err)
	}
	t.Logf("a cached answer: %.3f ms", float64(time.Since(start).Microseconds())/1000)
}

func TestConcurrentRequestsShareOneRun(t *testing.T) {
	mgr := newStore(t)
	h := newFerrante(t, mgr)
	e := newEngine(mgr)
	var wg sync.WaitGroup
	keys := make([]string, 32)
	errs := make([]error, 32)
	for i := range keys {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			res, err := e.Year(context.Background(), h, 2026, nil)
			if err == nil {
				keys[i] = res.Key
			}
			errs[i] = err
		}(i)
	}
	wg.Wait()
	for i, err := range errs {
		if err != nil {
			t.Fatalf("request %d: %v", i, err)
		}
		if keys[i] != keys[0] {
			t.Fatalf("request %d got key %s, want %s", i, keys[i], keys[0])
		}
	}
	if s := e.Stats(); s.Runs != 1 {
		t.Errorf("%d concurrent requests made %d runs, want 1", len(keys), s.Runs)
	}
}

func TestPlans(t *testing.T) {
	mgr := newStore(t)
	h := newFerrante(t, mgr)
	e := newEngine(mgr)
	ctx := context.Background()
	base, err := e.Year(ctx, h, 2026, nil)
	if err != nil {
		t.Fatal(err)
	}
	// a "what if" fact goes through the workpaper, inside the plan only
	whatIf := &model.Scenario{Strategies: []model.Strategy{{ID: "w1", Type: StrategyWhatIf, Enabled: true,
		Params: json.RawMessage(`{"kind":"income","person":"taxpayer","amount":500000,"label":"December bonus"}`)}}}
	planRes, err := e.Year(ctx, h, 2026, &PlanRequest{Name: "Bonus idea", Plan: whatIf})
	if err != nil {
		t.Fatal(err)
	}
	if planRes.Plan == nil || planRes.Plan.Name != "Bonus idea" || !planRes.Plan.Unsaved || planRes.Plan.Band != "PLAN · Bonus idea — a what-if, not your return." {
		t.Fatalf("plan band %+v", planRes.Plan)
	}
	if planRes.Totals.TotalIncome != base.Totals.TotalIncome+5000 {
		t.Errorf("plan total income %d, want %d", planRes.Totals.TotalIncome, base.Totals.TotalIncome+5000)
	}
	l9 := line(t, planRes, "f1040:9")
	if l9.Was == nil || *l9.Was != base.Totals.TotalIncome {
		t.Errorf("line 9 was %v, want %d", l9.Was, base.Totals.TotalIncome)
	}
	// in a plan the math names what changed the line (final-ux 3.6)
	if want := fmt.Sprintf("%s + 5,000 (December bonus) = %s", num(base.Totals.TotalIncome), num(base.Totals.TotalIncome+5000)); l9.Explain.Math != want {
		t.Errorf("line 9 math %q, want %q", l9.Explain.Math, want)
	}
	if l := line(t, planRes, "f1040:1a"); l.Was != nil {
		t.Errorf("line 1a did not change but has was %d", *l.Was)
	}
	if !strings.Contains(planRes.ResultBox.Headline, "with this plan") || planRes.ResultBox.SoFar || planRes.ResultBox.Plan != "Bonus idea" {
		t.Errorf("plan result box %+v", planRes.ResultBox)
	}
	if again, _ := e.Year(ctx, h, 2026, nil); again.Totals.TotalIncome != base.Totals.TotalIncome {
		t.Error("the plan changed your return")
	}
	// a saved plan with a strategy needs the strategies track
	s01 := &model.Scenario{Strategies: []model.Strategy{{ID: "s1", Type: "s01", Enabled: true, Params: json.RawMessage(`{"person":"taxpayer","amount":14500}`)}}}
	raw, _ := json.Marshal(s01)
	saved, err := h.AddScenario(ctx, 2026, "Max savings", raw)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.Year(ctx, h, 2026, &PlanRequest{Scenario: saved.ID}); !IsNotBuilt(err) {
		t.Fatalf("a strategy without the strategies track: %v, want not built", err)
	}
	// with a plan hook (as the strategies track registers), moves apply in
	// stack order and changed amounts carry their strategy
	RegisterPlan(func(base *Run, plan *model.Scenario) (calc.Input, []Move, error) {
		in := CloneInput(base.Input)
		for i := range in.W2s {
			if in.W2s[i].Owner == calc.Taxpayer {
				in.W2s[i].Wages = calc.Amount{Cents: in.W2s[i].Wages.Cents - 1450000, Src: "plan:s1"}
			}
		}
		return in, []Move{{ID: "s1", Type: "s01", Title: "Put more into Harold's 401(k)", Words: "Extra before tax $14,500"}}, nil
	})
	t.Cleanup(func() { RegisterPlan(nil) })
	withHook, err := e.Year(ctx, h, 2026, &PlanRequest{Scenario: saved.ID})
	if err != nil {
		t.Fatal(err)
	}
	if withHook.Totals.TotalIncome != base.Totals.TotalIncome-14500 || len(withHook.Plan.Moves) != 1 || withHook.Plan.Name != "Max savings" || withHook.Plan.Unsaved {
		t.Errorf("plan with hook: income %d moves %+v band %+v", withHook.Totals.TotalIncome, withHook.Plan.Moves, withHook.Plan)
	}
	if src := withHook.Sources["plan:s1"]; src.Kind != "plan" || src.Label != "Put more into Harold's 401(k)" || src.Strategy != "s1" {
		t.Errorf("plan source %+v", src)
	}
	if l := line(t, withHook, "f1040:1a"); l.Was == nil || *l.Was != 214880 || !slices.Contains(l.Trace, "plan:s1") {
		t.Errorf("1a in the plan: %+v", l)
	}
	l1a := line(t, withHook, "f1040:1a")
	if l1a.Explain.Math != "214,880 − 14,500 (Put more into Harold's 401(k)) = 200,380" {
		t.Errorf("1a math in the plan: %q", l1a.Explain.Math)
	}
	named := false
	for _, in := range l1a.Explain.Inputs {
		if in.Src == "plan:s1" && strings.HasSuffix(in.Label, "(Put more into Harold's 401(k))") && in.Cents == 13750000 {
			named = true
		}
	}
	if !named {
		t.Errorf("1a inputs don't name the move: %+v", l1a.Explain.Inputs)
	}
	if src := withHook.Sources["plan:s1"]; src.Cents != 0 || src.Note == "" {
		t.Errorf("a move's source carries one amount for several: %+v", src)
	}
}

func TestComputeManyKeepsOrder(t *testing.T) {
	mgr := newStore(t)
	h := newFerrante(t, mgr)
	e := newEngine(mgr)
	run, err := e.Prepare(context.Background(), h, 2026, nil)
	if err != nil {
		t.Fatal(err)
	}
	var changes []func(in *calc.Input)
	for i := 0; i < 40; i++ {
		extra := int64(i) * 100000 // $1,000 steps, as the next-$1,000 chart
		changes = append(changes, func(in *calc.Input) {
			in.Income.Line8 = append(in.Income.Line8, calc.LineAmount{Line: "8z", Amount: calc.Amount{Cents: extra}, Type: "Test income"})
		})
	}
	res, errs := run.AltMany(context.Background(), changes)
	for i, r := range res {
		if errs[i] != nil {
			t.Fatal(errs[i])
		}
		if r.Summary.TotalIncome != run.Calc.Summary.TotalIncome+int64(i)*1000 {
			t.Fatalf("result %d has total income %d", i, r.Summary.TotalIncome)
		}
		if i > 0 && r.Summary.TotalTax < res[i-1].Summary.TotalTax {
			t.Fatalf("tax went down with more income at %d", i)
		}
	}
	if run.Input.Income.Line8 != nil {
		t.Error("the run's own input was changed")
	}
	// the same inputs again come from the cache
	before := e.Stats().Calcs
	run.AltMany(context.Background(), changes)
	if e.Stats().Calcs != before {
		t.Errorf("repeated inputs ran the calculator %d more times", e.Stats().Calcs-before)
	}
}

func TestCloneInputIsIndependent(t *testing.T) {
	in := calc.Input{Year: 2026, FilingStatus: "mfj", Spouse: &calc.Person{Name: "Maria"},
		W2s: []calc.W2{{Owner: calc.Taxpayer, Wages: calc.Dollars(100), Box12: []calc.Box12{{Code: "D", Amount: calc.Dollars(10)}}}}}
	out := CloneInput(in)
	out.Spouse.Name = "changed"
	out.W2s[0].Wages.Cents = 1
	out.W2s[0].Box12[0].Code = "E"
	if in.Spouse.Name != "Maria" || in.W2s[0].Wages.Cents != 10000 || in.W2s[0].Box12[0].Code != "D" {
		t.Errorf("the copy shares memory with the original: %+v", in)
	}
	if InputKey(in) == InputKey(out) || InputKey(in) != InputKey(CloneInput(in)) {
		t.Error("input keys do not follow the input")
	}
}

func TestFilingSeparatelyComparison(t *testing.T) {
	mgr := newStore(t)
	h := newFerrante(t, mgr)
	e := newEngine(mgr)
	run, err := e.Prepare(context.Background(), h, 2026, nil)
	if err != nil {
		t.Fatal(err)
	}
	c, err := run.Separate(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if c == nil {
		t.Fatal("no comparison for a joint return")
	}
	if c.Joint != run.Calc.Summary.TotalTax-run.Calc.Summary.RefundableCredits || c.Separate != c.Taxpayer+c.Spouse || c.Difference != c.Separate-c.Joint {
		t.Errorf("comparison %+v", c)
	}
	// the words follow the sign of the difference (which side wins depends on
	// the workpaper's split and the 2026 rules, not on the engine)
	switch {
	case c.Difference > 0 && c.Words != "Filing jointly saves "+money(c.Difference)+" compared with filing separately.",
		c.Difference < 0 && c.Words != "Filing separately saves "+money(-c.Difference)+" compared with filing jointly.":
		t.Errorf("words %q for a difference of %d", c.Words, c.Difference)
	}
	// both separate returns hold the household's wages between them
	if c.Taxpayer <= 0 || c.Spouse <= 0 {
		t.Errorf("separate returns %+v", c)
	}
	t.Logf("%s (joint %d, separate %d + %d)", c.Words, c.Joint, c.Taxpayer, c.Spouse)
}

func TestLastYearNumbersAndFiled(t *testing.T) {
	mgr := newStore(t)
	h := newFerrante(t, mgr)
	ctx := context.Background()
	if _, err := h.PutSection(ctx, 2026, "prior", 0, json.RawMessage(`{"agi":20000000,"totalTax":2500000,"charityCarryovers":[],"iraBasis":[]}`)); err != nil {
		t.Fatal(err)
	}
	if _, err := h.PutSection(ctx, 2026, "print", 0, json.RawMessage(`{"filed":{"date":"2027-04-10","method":"mail","note":""},"history":[],"reopened":[]}`)); err != nil {
		t.Fatal(err)
	}
	res, err := newEngine(mgr).Year(ctx, h, 2026, nil)
	if err != nil {
		t.Fatal(err)
	}
	ch := res.Changes
	if ch == nil || !ch.Short || ch.From != 2025 || len(ch.Rows) != 2 {
		t.Fatalf("changes %+v", ch)
	}
	if r := ch.Rows[0]; r.ID != "agi" || r.Last != 200000 || r.This != res.Totals.AGI || r.Reason != "up "+money(res.Totals.AGI-200000)+" from 200,000" {
		t.Errorf("AGI change %+v", r)
	}
	b := res.ResultBox
	if res.Filed != "2027-04-10" || b.SoFar || b.Headline != "Refund "+money(res.Totals.Overpaid)+" · Filed Apr 10, 2027" {
		t.Errorf("filed result box %+v", b)
	}
}

// TestEmptyHouseholdFigures: a household with nothing entered yet still gets
// a result (the Return step's empty state shows the form with zeros).
func TestEmptyHouseholdFigures(t *testing.T) {
	mgr := newStore(t)
	ctx := context.Background()
	for _, y := range []int{2025, 2026, 2027} {
		kind := "return"
		if y == 2027 {
			kind = "planning"
		}
		id, err := mgr.Create(ctx, "Empty household", y, kind)
		if err != nil {
			t.Fatal(err)
		}
		h, _ := mgr.Open(id)
		res, err := newEngine(mgr).Year(ctx, h, y, nil)
		if err != nil {
			t.Fatalf("%d: %v", y, err)
		}
		want := "Nothing to pay or get back"
		if y == 2027 {
			want = "Expected: nothing to pay or get back est."
		}
		if res.ResultBox.Headline != want || res.ResultBox.State != "even" || len(res.Forms) != 1 || len(res.Summary) != 11 || res.Workpaper.TieOut == nil {
			t.Errorf("%d: %q forms %d summary %d", y, res.ResultBox.Headline, len(res.Forms), len(res.Summary))
		}
	}
}

// BenchmarkRun measures one whole uncached run of the Ferrante 2026 return
// (go test -bench Run -run xxx ./internal/engine/).
func BenchmarkRun(b *testing.B) {
	mgr := newStore(b)
	h := newFerrante(b, mgr)
	ctx := context.Background()
	if _, err := newEngine(mgr).Year(ctx, h, 2026, nil); err != nil {
		b.Fatal(err)
	}
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := newEngine(mgr).Year(ctx, h, 2026, nil); err != nil {
			b.Fatal(err)
		}
	}
}

// BenchmarkRunCached measures an answer from the cache.
func BenchmarkRunCached(b *testing.B) {
	mgr := newStore(b)
	h := newFerrante(b, mgr)
	e := newEngine(mgr)
	ctx := context.Background()
	if _, err := e.Year(ctx, h, 2026, nil); err != nil {
		b.Fatal(err)
	}
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := e.Year(ctx, h, 2026, nil); err != nil {
			b.Fatal(err)
		}
	}
}

// Test2025Layout: a 2025 return uses the final 2025 forms and their line
// numbers (total tax is line 24, not 24a; no line 12f).
func Test2025Layout(t *testing.T) {
	mgr := newStore(t)
	ctx := context.Background()
	id, err := mgr.Create(ctx, "Okafor household", 2025, "return")
	if err != nil {
		t.Fatal(err)
	}
	h, _ := mgr.Open(id)
	if _, err := h.PutSection(ctx, 0, "people", 0, json.RawMessage(`{"taxpayer":{"firstName":"Ada","lastName":"Okafor","birthDate":"1988-02-01","idKind":"ssn"},"spouse":null,"dependents":[]}`)); err != nil {
		t.Fatal(err)
	}
	if _, err := h.PutSection(ctx, 2025, "profile", 0, json.RawMessage(`{"married":false,"filingStatus":"single"}`)); err != nil {
		t.Fatal(err)
	}
	if _, err := h.AddDocument(ctx, 2025, "w2", "W-2 Harbor Clinic", "taxpayer", json.RawMessage(`{"status":"paper","issuerName":"Harbor Clinic","box1":5825040,"box2":610000,"box3":5825040,"box4":361153,"box5":5825040,"box6":84463}`)); err != nil {
		t.Fatal(err)
	}
	res, err := newEngine(mgr).Year(ctx, h, 2025, nil)
	if err != nil {
		t.Fatal(err)
	}
	if res.Layout != "2025" || res.Meter.HasCashGifts || res.Meter.Words != fmt.Sprintf("Standard deduction %s, used · itemizing $0 (%s less)", money(res.Meter.Standard), money(res.Meter.Standard)) {
		t.Errorf("2025 layout %q meter %+v", res.Layout, res.Meter)
	}
	for _, r := range res.Summary {
		if r.ID == "totalTax" && (r.Tag != "24" || r.Line != "f1040:24") {
			t.Errorf("2025 total tax row %+v", r)
		}
	}
	if f := res.Forms[0]; f.Revision != "2025" || f.Draft {
		t.Errorf("2025 Form 1040 revision %q draft %v", f.Revision, f.Draft)
	}
	if !strings.HasPrefix(res.Tables.Text, "2025 tax amounts published by the IRS") || !strings.Contains(res.Tables.Text, "forms: final") {
		t.Errorf("2025 tables %q", res.Tables.Text)
	}
	if res.ResultBox.State != "refund" || res.ResultBox.SoFar || res.ResultBox.Headline != "Refund "+money(res.Totals.Overpaid) {
		t.Errorf("2025 result box %+v", res.ResultBox)
	}
}

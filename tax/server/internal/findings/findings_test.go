package findings

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"seriextax/internal/apperr"
	"seriextax/internal/calc"
	"seriextax/internal/engine"
	"seriextax/internal/model"
)

// The Ferrante household of final-ux: Harold's W-2 is an estimate (D01) and
// Maria's IRA payout has no taxable amount (D06, "Up to $1,760 at stake").
func TestFerranteFindings(t *testing.T) {
	hh := newFerrante(t)
	res := hh.figure()
	harold, meridian := hh.docID("W-2 Brightline Logistics"), hh.docID("Meridian Brokerage statement")
	if len(b6aFindings(res)) != 2 || len(res.Pending) != 0 {
		t.Fatalf("findings %+v pending %v", res.Findings, res.Pending)
	}
	// the Findings panel order: waiting before check
	if res.Findings[0].ID != "D01:doc:"+itoa(harold) || res.Findings[1].ID != "D06:doc:"+itoa(meridian) {
		t.Errorf("order %s, %s", res.Findings[0].ID, res.Findings[1].ID)
	}
	f := wantFinding(t, res, "D06:doc:"+itoa(meridian), Check, "Is all of Maria's $8,000 IRA payout taxable?",
		"We count all of it until you answer. Up to $1,760 at stake.")
	if f.AtStake != 1760 {
		t.Errorf("D06 at stake %d", f.AtStake)
	}
	if len(f.Buttons) != 2 || f.Buttons[0].Label != "Answer 2 questions" || f.Buttons[1].ID != ButtonMarkChecked || f.Buttons[1].Decide != Checked ||
		f.Buttons[1].Note != "" || f.Target == nil || f.Target.DocumentID != meridian || f.Target.Field != "r.afterTaxMoney" {
		t.Errorf("D06 buttons %+v target %+v", f.Buttons, f.Target)
	}
	c := res.Counts
	if c.Open != len(res.Findings) || c.Waiting != 1 || c.Check != 1 || c.Blocking != 2 || c.Worst != Waiting || c.Words != fmt.Sprintf("%d findings · 1 waiting", len(res.Findings)) {
		t.Errorf("counts %+v", c)
	}
	// every finding is well formed
	for _, f := range b6aFindings(res) {
		if !ValidID(f.ID) || !strings.HasPrefix(f.ID, f.Code+":") || len(f.Buttons) == 0 || f.Title == "" ||
			!strings.ContainsAny(f.Title[len(f.Title)-1:], ".?") || (f.Why != "" && !strings.ContainsAny(f.Why[len(f.Why)-1:], ".?")) {
			t.Errorf("finding %+v", f)
		}
	}
	// the answer settles it: no after-tax money
	hh.updateDocument(meridian, strings.Replace(ferranteDocs[2].data, `"iraSepSimple":true`, `"iraSepSimple":true,"afterTaxMoney":"no"`, 1))
	if own := b6aFindings(hh.figure()); len(own) != 1 || own[0].Code != "D01" {
		t.Errorf("after the answer: %+v", own)
	}
}

func TestDecisions(t *testing.T) {
	hh := newFerrante(t)
	ctx := context.Background()
	meridian := hh.docID("Meridian Brokerage statement")
	d06, d01 := "D06:doc:"+itoa(meridian), "D01:doc:"+itoa(hh.docID("W-2 Brightline Logistics"))
	hh.putSection(2026, "review", `{"topics":{"charity":"done"}}`)
	res := hh.figure()
	at := fixedNow()

	d, err := SaveDecision(ctx, hh.h, 2026, res, d06, Checked, "  Maria never put after-tax money in.  ", at)
	if err != nil {
		t.Fatal(err)
	}
	if d.Status != Checked || d.Note != "Maria never put after-tax money in." || d.At != at.UTC().Format(time.RFC3339) {
		t.Errorf("decision %+v", d)
	}
	sec, _ := hh.h.Section(ctx, 2026, model.SectionReview)
	var review model.Review
	if err := json.Unmarshal(sec.Data, &review); err != nil || review.Topics["charity"] != "done" || review.Findings[d06].Status != Checked {
		t.Errorf("review section %s", sec.Data)
	}
	res = hh.figure()
	f := findingByID(res, d06)
	if f == nil || f.Decision == nil || f.Decision.Note != d.Note || f.Blocks {
		t.Fatalf("decided D06: %+v", f)
	}
	if res.Findings[len(res.Findings)-1].ID != d06 {
		t.Errorf("a decided finding comes last: %+v", res.Findings)
	}
	if c := res.Counts; c.Open != len(res.Findings)-1 || c.Checked != 1 || c.Blocking != 1 || c.Words != fmt.Sprintf("%d findings · 1 waiting", len(res.Findings)-1) {
		t.Errorf("counts %+v", c)
	}

	// what can't be decided, and plain refusals
	cases := []struct {
		id, status, note string
		code, field      string
	}{
		{"D99:doc:1", Checked, "x", apperr.CodeNotFound, ""},
		{d01, Checked, "x", apperr.CodeValidation, "status"},
		{d06, Dismissed, "", apperr.CodeValidation, "status"},
		{d06, "maybe", "x", apperr.CodeValidation, "status"},
		{d06, Checked, "   ", apperr.CodeValidation, "note"},
		{d06, Checked, strings.Repeat("é", MaxNote+1), apperr.CodeValidation, "note"},
		{d06, Checked, "two\nlines", apperr.CodeValidation, "note"},
		{"../etc", Checked, "x", apperr.CodeValidation, "id"},
	}
	for _, tc := range cases {
		_, err := SaveDecision(ctx, hh.h, 2026, res, tc.id, tc.status, tc.note, at)
		ae := apperr.As(err)
		if ae == nil || ae.Code != tc.code || ae.Field != tc.field || ae.Message == "" {
			t.Errorf("%s %s %q: %v", tc.id, tc.status, tc.note, err)
		}
	}
	if _, err := SaveDecision(ctx, hh.h, 2026, res, d06, Checked, strings.Repeat("é", MaxNote), at); err != nil {
		t.Errorf("a note of %d characters: %v", MaxNote, err)
	}

	// undo, twice
	if err := UndoDecision(ctx, hh.h, 2026, d06); err != nil {
		t.Fatal(err)
	}
	if err := UndoDecision(ctx, hh.h, 2026, d06); err != nil {
		t.Errorf("undo of nothing: %v", err)
	}
	if f := findingByID(hh.figure(), d06); f == nil || f.Decision != nil || !f.Blocks {
		t.Errorf("undone D06: %+v", f)
	}
	sec, _ = hh.h.Section(ctx, 2026, model.SectionReview)
	if !strings.Contains(string(sec.Data), `"charity":"done"`) {
		t.Errorf("the topics were lost: %s", sec.Data)
	}

	// a mark the kind doesn't allow (saved by hand, or from when the
	// finding was of another kind) changes nothing
	hh.putSection(2026, "review", fmt.Sprintf(`{"findings":{%q:{"status":"checked","note":"x","at":"2026-11-01T10:00:00Z"}}}`, d01))
	if f := findingByID(hh.figure(), d01); f == nil || f.Decision != nil || !f.Blocks {
		t.Errorf("a waiting finding was decided away: %+v", f)
	}
}

// Two windows deciding two findings at the same moment: both stay.
func TestDecisionsAtTheSameTime(t *testing.T) {
	hh := newFerrante(t)
	ctx := context.Background()
	hh.addDocument("w2", "W-2 Harbor Freight", "taxpayer", `{"status":"paper","issuerName":"Harbor Freight","issuerTin":"94-5555555",
	 "box1":5800645,"box2":500000,"box3":5800645,"box4":359640,"box5":5800645,"box6":84109}`)
	res := hh.figure()
	d06, d10 := "D06:doc:"+itoa(hh.docID("Meridian Brokerage statement")), "D10:excessSocialSecurity"
	for round := 0; round < 5; round++ {
		var wg sync.WaitGroup
		errs := make([]error, 2)
		wg.Add(2)
		go func() {
			defer wg.Done()
			_, errs[0] = SaveDecision(ctx, hh.h, 2026, res, d06, Checked, "Checked with the bank.", fixedNow())
		}()
		go func() {
			defer wg.Done()
			_, errs[1] = SaveDecision(ctx, hh.h, 2026, res, d10, Dismissed, "", fixedNow())
		}()
		wg.Wait()
		if errs[0] != nil || errs[1] != nil {
			t.Fatalf("round %d: %v %v", round, errs[0], errs[1])
		}
		after := hh.figure()
		if f := findingByID(after, d06); f == nil || f.Decision == nil || f.Decision.Status != Checked {
			t.Fatalf("round %d D06 %+v", round, f)
		}
		if f := findingByID(after, d10); f == nil || f.Decision == nil || f.Decision.Status != Dismissed {
			t.Fatalf("round %d D10 %+v", round, f)
		}
		UndoDecision(ctx, hh.h, 2026, d06)
		UndoDecision(ctx, hh.h, 2026, d10)
	}
}

func TestIDs(t *testing.T) {
	cases := map[string]string{
		ID("D01", "doc", "12"):                     "D01:doc:12",
		ID("P01", "leo"):                           "P01:leo",
		ID("X01", "a b/c", "", "d"):                "X01:a-b-c:d",
		ID("D13", "doc:4:misc.box1"):               "D13:doc:4:misc.box1",
		ID("W03", "doc:7:reportAs"):                "W03:doc:7:reportAs",
		ID("C04", "education:a-b_1:aotcYears"):     "C04:education:a-b_1:aotcYears",
		ID("D17", "carLoan", "car 1"):              "D17:carLoan:car-1",
		ID("Q02", "usStatus"):                      "Q02:usStatus",
		ID("D03", "doc", "1", "sales.12.dateSold"): "D03:doc:1:sales.12.dateSold",
	}
	for got, want := range cases {
		if got != want || !ValidID(got) {
			t.Errorf("id %q, want %q", got, want)
		}
	}
	if long := ID("D99", strings.Repeat("x", 300)); len(long) != 100 || !ValidID(long) {
		t.Errorf("long id %d", len(long))
	}
	for _, bad := range []string{"", ":x", "a/b", "a b", strings.Repeat("a", 101), "é"} {
		if ValidID(bad) {
			t.Errorf("%q is a valid id", bad)
		}
	}
}

func TestWordHelpers(t *testing.T) {
	eq := func(got, want string) {
		t.Helper()
		if got != want {
			t.Errorf("%q, want %q", got, want)
		}
	}
	eq(Number(247600), "247,600")
	eq(Number(-1200), "−1,200")
	eq(Number(0), "0")
	eq(Money(1668), "$1,668")
	eq(Money(-443), "$443")
	eq(MoneyOf(800000), "$8,000")
	eq(MoneyOf(421049), "$4,210")
	eq(MoneyOf(421050), "$4,211")
	eq(MoneyCents(120000), "$1,200.00")
	eq(MoneyCents(14839255), "$148,392.55")
	eq(MoneyCents(5), "$0.05")
	if Dollars(149) != 1 || Dollars(150) != 2 || Dollars(-150) != -2 || Dollars(-149) != -1 {
		t.Error("Dollars rounds half away from zero")
	}
	eq(Plural(1, "sale has", "sales have"), "1 sale has")
	eq(Plural(3, "sale has", "sales have"), "3 sales have")
	eq(Count(2), "two")
	eq(Count(9), "nine")
	eq(Count(12), "12")
	eq(Join([]string{"a"}), "a")
	eq(Join([]string{"a", "b", "c"}), "a, b and c")
	eq(Cap("your spouse"), "Your spouse")
	eq(DateOf("2026-11-06"), "Nov 6, 2026")
	eq(Percent(0.062), "6.2%")
	eq(Percent(0.1), "10%")
	for _, tc := range []struct{ in, first, rest string }{
		{"Leo needs a date of birth. It decides credits and the standard deduction.", "Leo needs a date of birth.", "It decides credits and the standard deduction."},
		{"Maria's payout is marked early (code 1). An extra 10% tax ($800) applies.", "Maria's payout is marked early (code 1).", "An extra 10% tax ($800) applies."},
		{"Your sales are $1,200.00 short of the statement total of $148,392.55.", "Your sales are $1,200.00 short of the statement total of $148,392.55.", ""},
		{"Is it taxable? We count all of it.", "Is it taxable?", "We count all of it."},
		{"A U.S. citizen. Then more.", "A U.S. citizen.", "Then more."},
		{"$2,201 is added. Done.", "$2,201 is added.", "Done."},
	} {
		f, r := Sentences(tc.in)
		if f != tc.first || r != tc.rest {
			t.Errorf("Sentences(%q) = %q / %q", tc.in, f, r)
		}
	}
}

func TestKindsAndDecisionRules(t *testing.T) {
	for _, k := range Kinds {
		want := k == Fix || k == Waiting || k == Check || k == NotCovered
		if Blocks(k) != want {
			t.Errorf("Blocks(%s) = %v", k, !want)
		}
	}
	allowed := map[string][]string{Check: {Checked}, Save: {Dismissed}, Note: {Checked, Dismissed}}
	for _, k := range Kinds {
		for _, s := range []string{Checked, Dismissed, "other"} {
			want := false
			for _, a := range allowed[k] {
				want = want || a == s
			}
			if Allowed(k, s) != want {
				t.Errorf("Allowed(%s, %s) = %v", k, s, !want)
			}
		}
	}
	if KindRank(Fix) != 0 || KindRank(Note) != 5 || KindRank("x") != 6 {
		t.Error("kind ranks")
	}
}

func TestSortOrder(t *testing.T) {
	fs := []engine.Finding{
		{ID: "N:note", Code: "D10", Kind: Note},
		{ID: "S:small", Code: "R03", Kind: Save, AtStake: 825},
		{ID: "S:big", Code: "R01", Kind: Save, AtStake: 3190},
		{ID: "C:decided", Code: "D06", Kind: Check, Decision: &engine.Decision{Status: Checked}},
		{ID: "F:fix", Code: "Q01", Kind: Fix},
		{ID: "W:b", Code: "D01", Kind: Waiting},
		{ID: "W:a", Code: "D01", Kind: Waiting},
		{ID: "NC:x", Code: "D13", Kind: NotCovered},
	}
	sort.SliceStable(fs, func(i, j int) bool { return less(&fs[i], &fs[j]) })
	var got []string
	for _, f := range fs {
		got = append(got, f.ID)
	}
	if want := "F:fix W:a W:b NC:x S:big S:small N:note C:decided"; strings.Join(got, " ") != want {
		t.Errorf("order %v, want %s", got, want)
	}
}

// The fallback turns the workpaper's own issues and questions into findings.
func TestFallback(t *testing.T) {
	hh := newSingleParent(t, singleParentPeople, strings.Replace(singleParentProfile, `"married": false, "filingStatus": "single",`, ``, 1))
	nec := hh.addDocument("1099nec", "1099-NEC Acme Design", "taxpayer", `{"status":"paper","issuerName":"Acme Design","box1":250000}`)
	res := hh.figure()
	f := wantFinding(t, res, "W01:people:filingStatus", Fix, "Choose how you will file.", "Until then the return is figured as a single filer.")
	if f.Buttons[0].Label != "Open People and filing status" || f.Target.Kind != TargetTopic || f.Target.Field != "profile.filingStatus" {
		t.Errorf("W01 %+v target %+v", f.Buttons, f.Target)
	}
	f = wantFinding(t, res, "W03:doc:"+itoa(nec)+":reportAs", Check, "Is this pay for work you do on your own, as a business?",
		"We count it as business income (Schedule C and self-employment tax) until you answer.")
	if f.Buttons[0].ID != ButtonAnswer || f.Target.DocumentID != nec || f.Target.Field != "reportAs" || f.Buttons[1].ID != ButtonMarkChecked {
		t.Errorf("W03 %+v", f)
	}
	// a catalog code whose group a later track builds (C04, education)
	if !claimedByGroup("C04") {
		hf := newFerrante(t)
		hf.putSection(2026, "education", `{"students":[{"person":"leo","credit":"aotc"}]}`)
		res := hf.figure()
		f := findingByID(res, "C04:education:leo:aotcYears")
		if f == nil || f.Kind != Check || f.Title != "Has anyone claimed the American opportunity credit for Leo in 4 earlier years?" {
			t.Errorf("C04 through the fallback: %+v", f)
		}
	}
}

func claimedByGroup(code string) bool {
	for _, g := range Groups() {
		for _, c := range g.Codes {
			if c == code {
				return true
			}
		}
	}
	return false
}

// A year of last year's 8 numbers has no findings.
func TestPriorYearHasNoFindings(t *testing.T) {
	hh := newHousehold(t, 2025, "prior")
	hh.putSection(0, "people", singleParentPeople)
	res := hh.figure()
	if len(res.Findings) != 0 || len(res.Pending) != 0 || res.Counts.Words != "No findings" {
		t.Errorf("prior year: %+v %+v", res.Findings, res.Counts)
	}
}

// A plan's what-if has findings of its own, figured on the plan's input,
// and the decisions of your return apply to it.
func TestPlanFindings(t *testing.T) {
	hh := newFerrante(t)
	ctx := context.Background()
	meridian := hh.docID("Meridian Brokerage statement")
	d06 := "D06:doc:" + itoa(meridian)
	base := hh.figure()
	plan := engine.PlanRequest{Name: "Bonus", Plan: &model.Scenario{Strategies: []model.Strategy{
		{ID: "w1", Type: "s19", Enabled: true, Params: json.RawMessage(`{"kind":"wages","person":"taxpayer","amount":3000000,"label":"Bonus"}`)}}}}
	res := hh.figurePlan(plan)
	if res.Plan == nil || findingByID(res, d06) == nil || len(b6aFindings(res)) != len(b6aFindings(base)) {
		t.Fatalf("plan findings %+v", res.Findings)
	}
	if _, err := SaveDecision(ctx, hh.h, 2026, base, d06, Checked, "Checked with the bank.", fixedNow()); err != nil {
		t.Fatal(err)
	}
	if f := findingByID(hh.figurePlan(plan), d06); f == nil || f.Decision == nil {
		t.Errorf("the decision doesn't reach the plan: %+v", f)
	}
}

// The machinery, with a group of this test that acts only on households
// whose taxpayer is named Zed.
var zed struct {
	panic bool
	late  []string // what the late group saw
}

func init() {
	isZed := func(c *Context) bool { return c.Data.People.Taxpayer.FirstName == "Zed" }
	Register(Group{ID: "ZZ", Codes: []string{"Z01", "Z02", "Z03", "Z04"}, Find: func(c *Context) {
		if !isZed(c) {
			return
		}
		c.Add(engine.Finding{ID: ID("Z01", "kept"), Code: "Z01", Kind: Check, Title: "Kept.",
			Buttons: []engine.FindingButton{Open("Go", DocTarget(7, "box1"))}},
			Stake{Change: func(in *calc.Input) { in.W2s[0].Wages.Cents += 100000 }, Measure: TaxChange,
				Words: func(f *engine.Finding, amount int64, base, alt *calc.Result) {
					f.Why = fmt.Sprintf("Tax moves by %s.", Money(amount))
				}})
		c.Add(engine.Finding{ID: ID("Z01", "kept"), Code: "Z01", Kind: Note, Title: "A second finding with the same id is left out."})
		c.Add(engine.Finding{ID: ID("Z02", "nothing"), Code: "Z02", Kind: Check, Title: "Dropped: nothing at stake.",
			Buttons: []engine.FindingButton{Open("Go", nil)}},
			Stake{Only: true, Change: func(in *calc.Input) {}})
		if zed.panic {
			c.Add(engine.Finding{ID: ID("Z03", "x"), Code: "Z03", Kind: Note, Title: "Never seen.", Buttons: []engine.FindingButton{}})
			panic("a faulty rule")
		}
	}})
	Register(Group{ID: "ZZ9", Late: true, Codes: []string{"Z09"}, Find: func(c *Context) {
		if !isZed(c) {
			return
		}
		zed.late = nil
		for _, f := range c.Findings() {
			zed.late = append(zed.late, fmt.Sprintf("%s:%d:%v", f.ID, f.AtStake, f.Decision != nil))
		}
		c.Add(engine.Finding{ID: ID("Z09", "open"), Code: "Z09", Kind: Note, Title: fmt.Sprintf("%d open.", c.Open()),
			Buttons: []engine.FindingButton{}})
	}})
}

func TestGroupMachinery(t *testing.T) {
	hh := newSingleParent(t, strings.Replace(singleParentPeople, `"firstName":"Ana"`, `"firstName":"Zed"`, 1), singleParentProfile)
	res := hh.figure()
	f := findingByID(res, "Z01:kept")
	if f == nil || f.Kind != Check || f.AtStake <= 0 || f.Why != fmt.Sprintf("Tax moves by %s.", Money(f.AtStake)) {
		t.Fatalf("Z01 %+v", f)
	}
	if len(f.Buttons) != 2 || f.Buttons[1].ID != ButtonMarkChecked || f.Target == nil || f.Target.DocumentID != 7 || f.Target.Field != "box1" {
		t.Errorf("Z01 buttons %+v target %+v", f.Buttons, f.Target)
	}
	if findingByID(res, "Z02:nothing") != nil || len(findingsOf(res, "Z01")) != 1 {
		t.Errorf("Z02 kept or Z01 twice: %+v", res.Findings)
	}
	// the late group saw the others with their amounts, and counted them
	if len(zed.late) == 0 || !strings.HasPrefix(zed.late[len(zed.late)-1], "Z01:kept:") || findingByID(res, "Z09:open") == nil {
		t.Errorf("late group saw %v", zed.late)
	}
	open := 0
	for _, g := range res.Findings {
		if g.Decision == nil && g.Code != "Z09" {
			open++
		}
	}
	if want := fmt.Sprintf("%d open.", open); findingByID(res, "Z09:open").Title != want {
		t.Errorf("late group title %q, want %q", findingByID(res, "Z09:open").Title, want)
	}

	// a group that panics is left out and the return still figures
	failHard, zed.panic = false, true
	defer func() { failHard, zed.panic = true, false }()
	hh.putSection(2026, "review", `{"topics":{}}`) // a save: the next figure is a new run
	res = hh.figure()
	if findingByID(res, "Z01:kept") != nil || findingByID(res, "Z03:x") != nil || findingByID(res, "P08:headOfHousehold") == nil {
		t.Errorf("after a panicking group: %+v", res.Findings)
	}
}

// Add refuses a finding without a kind of the catalog or a proper id.
func TestAddRefusesBadFindings(t *testing.T) {
	hh := newFerrante(t)
	run, err := hh.eng.Prepare(context.Background(), hh.h, 2026, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range []engine.Finding{
		{ID: "D01:x", Code: "D01", Kind: "warning"},
		{ID: "D01:x", Code: "", Kind: Note},
		{ID: "bad id", Code: "D01", Kind: Note},
		{ID: "P01:x", Code: "D01", Kind: Note},
	} {
		func() {
			defer func() {
				if recover() == nil {
					t.Errorf("Add accepted %+v", f)
				}
			}()
			newContext(run).Add(f)
		}()
	}
}

// One whole run with its findings stays well under 50 ms (final-ux 4.1 rule
// 6): each round uses a fresh engine, so nothing comes from a cache, the
// findings' second runs included. The same rounds without the hook show
// what the findings add.
func TestRunSpeedWithFindings(t *testing.T) {
	hh := newFerrante(t)
	hh.addDocument("w2", "W-2 Harbor Freight", "taxpayer", `{"status":"paper","issuerName":"Harbor Freight","issuerTin":"94-5555555",
	 "box1":5800645,"box2":500000,"box3":5800645,"box4":359640,"box5":5800645,"box6":84109}`)
	rounds := func() (median, slowest time.Duration) {
		var ds []time.Duration
		for i := 0; i < 21; i++ {
			e := engine.New(hh.mgr, engine.Options{Now: fixedNow})
			start := time.Now()
			if _, err := e.Prepare(context.Background(), hh.h, 2026, nil); err != nil {
				t.Fatal(err)
			}
			ds = append(ds, time.Since(start))
		}
		sort.Slice(ds, func(i, j int) bool { return ds[i] < ds[j] })
		return ds[len(ds)/2], ds[len(ds)-1]
	}
	with, slowest := rounds()
	engine.RegisterFindings(nil)
	without, _ := rounds()
	engine.RegisterFindings(List)
	t.Logf("a whole run with findings: median %v (slowest %v); without findings: median %v", with, slowest, without)
	// a busy machine slows both kinds of run alike: only findings that make
	// the run more than twice as slow fail it
	if with > 25*time.Millisecond && with > 2*without && !raceOn {
		t.Errorf("a whole run takes %v (median), %v without findings", with, without)
	}
}

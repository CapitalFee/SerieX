package engine

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"seriextax/internal/model"
	"seriextax/internal/store"
)

// Tests for the second review of the engine: the bottom line traces to the
// tax, "Your numbers" counts lines 13a and 13b, and the parts final-ux's
// screens need (last year's boxes, the separate-filing comparison).

// anyLine finds a line of a form or a worksheet.
func anyLine(t *testing.T, res *YearResult, ref string) *Line {
	t.Helper()
	for i := range res.Worksheets {
		for j := range res.Worksheets[i].Lines {
			if res.Worksheets[i].Lines[j].Ref == ref {
				return &res.Worksheets[i].Lines[j]
			}
		}
	}
	return line(t, res, ref)
}

func hasLine(res *YearResult, ref string) bool {
	for _, f := range res.Forms {
		for _, l := range f.Lines {
			if l.Ref == ref {
				return true
			}
		}
	}
	return false
}

// TestBottomLineTraces: the refund (34, 35a) and the amount owed (37) trace to
// everything behind the total tax, not only to the payments, and the total
// tax line lists them under "Also used on" (final-ux 4.1 rules 2 and 6).
func TestBottomLineTraces(t *testing.T) {
	mgr := newStore(t)
	e := newEngine(mgr)
	ctx := context.Background()
	check := func(name string, res *YearResult, srcs ...string) {
		t.Helper()
		total := "f1040:24c"
		if res.Layout == "2025" {
			total = "f1040:24"
		}
		used := line(t, res, total).Explain.UsedOn
		found := false
		for _, ref := range []string{"f1040:34", "f1040:35a", "f1040:37"} {
			if !hasLine(res, ref) || line(t, res, ref).Value == 0 {
				continue
			}
			found = true
			traceHas(t, name, res, ref, "", srcs...)
			if ref != "f1040:35a" && !containsString(used, ref) {
				t.Errorf("%s: %s is not under %s's Also used on %v", name, ref, total, used)
			}
			ex := line(t, res, ref).Explain
			hasTotal := false
			for _, in := range ex.Inputs {
				if in.Line == total {
					hasTotal = true
				}
			}
			// the math shows when both amounts are there (a total tax of 0 leaves one)
			if ref != "f1040:35a" && (!hasTotal || (ex.Math == "" && line(t, res, total).Value != 0)) {
				t.Errorf("%s %s: inputs %+v math %q", name, ref, ex.Inputs, ex.Math)
			}
		}
		if !found {
			t.Errorf("%s: no refund or amount owed", name)
		}
	}
	doc := func(h *store.Household, year int, label, field string) string {
		return fmt.Sprintf("doc:%d:%s", docID(t, h, year, label), field)
	}
	figure := func(f fixture) (*store.Household, *YearResult) {
		t.Helper()
		h := f.save(t, mgr)
		res, err := e.Year(ctx, h, f.year, nil)
		if err != nil {
			t.Fatalf("%s: %v", f.name, err)
		}
		return h, res
	}

	fh := newFerrante(t, mgr)
	fr, err := e.Year(ctx, fh, 2026, nil)
	if err != nil {
		t.Fatal(err)
	}
	check("Ferrante", fr, doc(fh, 2026, "W-2 Brightline Logistics", "box1"), doc(fh, 2026, "W-2 Lakeview School District", "box1"),
		doc(fh, 2026, "Meridian Brokerage statement", "div.box1a"), doc(fh, 2026, "Meridian Brokerage statement", "b.sales.0.proceeds"),
		doc(fh, 2026, "W-2 Brightline Logistics", "box2"))
	ph, pr := figure(freelancer)
	check("Park", pr, doc(ph, 2026, "1099-NEC Acme", "box1"), doc(ph, 2026, "1099-K PayFast", "box1a"),
		"section:business:businesses.0.grossReceipts", "section:estimates:payments.0.amount")
	rh, rr := figure(retirees)
	check("Ames", rr, doc(rh, 2026, "SSA-1099 Walt", "box5"), doc(rh, 2026, "1099-R Harbor IRA", "box4"))
	vh, vr := figure(amt)
	check("Vance", vr, doc(vh, 2026, "1099-INT Muni Fund", "box9"), doc(vh, 2026, "W-2 Northwind", "box1"))
	dh, dr := figure(headOfHousehold)
	check("Diaz", dr, doc(dh, 2026, "W-2 Corner Market", "box1"))

	// a 2025 return: the refund against line 24
	o := fixture{name: "Okafor household", year: 2025,
		people:   `{"taxpayer":{"firstName":"Ada","lastName":"Okafor","birthDate":"1988-02-01","idKind":"ssn"},"dependents":[]}`,
		sections: map[string]string{"profile": `{"married":false,"filingStatus":"single"}`},
		docs: []fixtureDoc{{"w2", "W-2 Harbor Clinic", "taxpayer", `{"status":"paper","issuerName":"Harbor Clinic","box1":5825040,"box2":610000,
			"box3":5825040,"box4":361153,"box5":5825040,"box6":84463}`}}}
	oh, or := figure(o)
	check("Okafor 2025", or, doc(oh, 2025, "W-2 Harbor Clinic", "box1"), doc(oh, 2025, "W-2 Harbor Clinic", "box2"))

	// the head of household's credits take all the tax: line 22 comes to 0,
	// and still shows under lines 18 and 21
	if v := line(t, dr, "f1040:22").Value; v != 0 {
		t.Fatalf("Diaz line 22 is %d, the test needs 0", v)
	}
	for _, ref := range []string{"f1040:18", "f1040:21"} {
		if used := line(t, dr, ref).Explain.UsedOn; !containsString(used, "f1040:22") {
			t.Errorf("Diaz %s Also used on %v lacks line 22", ref, used)
		}
	}
}

// TestDeductionNumbers: "Your numbers" counts the deductions of lines 13a and
// 13b, so its deduction total is line 14 (final-ux 3.5).
func TestDeductionNumbers(t *testing.T) {
	mgr := newStore(t)
	e := newEngine(mgr)
	ctx := context.Background()
	for _, c := range []struct {
		f           fixture
		label, line string
	}{
		{retirees, "Senior deduction", "f1040:13a"},                      // both over 65: Schedule 1-A
		{freelancer, "Qualified business income deduction", "f1040:13b"}, // Schedule C profit
	} {
		res, err := e.Year(ctx, c.f.save(t, mgr), 2026, nil)
		if err != nil {
			t.Fatal(err)
		}
		groups := numbersAddUp(t, c.f.name, res)
		v := line(t, res, c.line).Value
		found := false
		for _, r := range groups["deduction"].Rows {
			if r.Line == c.line && r.Label == c.label && r.Amount == v && !r.Compare {
				found = true
			}
		}
		if v == 0 || !found {
			t.Errorf("%s: no %s row of %d: %+v", c.f.name, c.label, v, groups["deduction"].Rows)
		}
		var summary int64
		for _, r := range res.Summary {
			if r.ID == "deductions" {
				summary = r.Amount
			}
		}
		if summary != groups["deduction"].Total {
			t.Errorf("%s: plain summary deductions %d, Your numbers %d", c.f.name, summary, groups["deduction"].Total)
		}
	}
}

// TestLine16CountsDividendsOnce: the qualified dividends (1099-DIV box 1b)
// are part of the ordinary dividends (box 1a), so line 16's stacked bar
// counts them once.
func TestLine16CountsDividendsOnce(t *testing.T) {
	mgr := newStore(t)
	h := newFerrante(t, mgr)
	res, err := newEngine(mgr).Year(context.Background(), h, 2026, nil)
	if err != nil {
		t.Fatal(err)
	}
	ln := line(t, res, "f1040:16")
	if !containsString(ln.Trace, fmt.Sprintf("doc:%d:div.box1b", docID(t, h, 2026, "Meridian Brokerage statement"))) {
		t.Errorf("line 16 should still light box 1b: %v", ln.Trace)
	}
	for _, s := range ln.Families {
		if s.Family == FamilyDividends && s.Cents >= 1284763+1120644 {
			t.Errorf("line 16 counts the qualified dividends twice: %+v", ln.Families)
		}
	}
	if len(ln.Families) == 0 {
		t.Errorf("line 16 has no stacked bar")
	}
}

// TestEstimatedTaxTraces: the estimated tax lines (Form 2210's worksheet on
// Form 1040, and Form 1040-ES) trace to what they use, and the Schedule C
// lines of a per-person form tie out.
func TestEstimatedTaxTraces(t *testing.T) {
	mgr := newStore(t)
	e := newEngine(mgr)
	ctx := context.Background()
	h := freelancer.save(t, mgr)
	res, err := e.Year(ctx, h, 2026, nil)
	if err != nil {
		t.Fatal(err)
	}
	nec := fmt.Sprintf("doc:%d:box1", docID(t, h, 2026, "1099-NEC Acme"))
	for _, ws := range res.Worksheets {
		if ws.ID != "es" {
			continue
		}
		for _, ln := range ws.Lines {
			if ln.Value == 0 || strings.HasPrefix(ln.Key, "ws.es.due.") || ln.Key == "ws.es.withheld" {
				continue // dates, and no tax withheld
			}
			if len(ln.Trace) == 0 {
				t.Errorf("%s (%d) has no trace", ln.Ref, ln.Value)
			}
		}
	}
	for _, ref := range []string{"f1040:ws.es.tax", "f1040:ws.es.required", "f1040:ws.es.short"} {
		if ln := anyLine(t, res, ref); ln.Value != 0 && !containsString(ln.Trace, nec) {
			t.Errorf("%s doesn't reach the 1099-NEC: %v", ref, ln.Trace)
		}
	}
	for _, f := range res.Forms {
		if f.ID != "f1040es" {
			continue
		}
		for _, ln := range f.Lines {
			// 2a is the standard deduction, figured from people facts only
			if ln.Value != 0 && len(ln.Trace) == 0 && ln.Key != "12b" && ln.Key != "2a" {
				t.Errorf("Form 1040-ES %s (%d) has no trace", ln.Key, ln.Value)
			}
		}
	}
	// the per-person Schedule C ties out: "Schedule C (Lee) 1 ✓"
	tied := false
	for _, to := range res.Workpaper.TieOut {
		if to.Line == "f1040sc@taxpayer:1" && to.OK && to.Number == "Schedule C (Lee) 1" {
			tied = true
		}
	}
	if !tied || !strings.Contains(res.Workpaper.Words, "Schedule C (Lee) 1 ✓") {
		t.Errorf("Schedule C line 1 doesn't tie out: %q %+v", res.Workpaper.Words, res.Workpaper.TieOut)
	}
}

// TestPlanningYearNeverSoFar: a planning year's result box says "Expected",
// never "so far", even with estimates in it.
func TestPlanningYearNeverSoFar(t *testing.T) {
	mgr := newStore(t)
	h := newFerrante(t, mgr)
	e := newEngine(mgr)
	ctx := context.Background()
	if _, err := e.StartNextYear(ctx, h, 2026, NextYearRequest{RaisePercent: 3}); err != nil {
		t.Fatal(err)
	}
	res, err := e.Year(ctx, h, 2027, nil)
	if err != nil {
		t.Fatal(err)
	}
	b := res.ResultBox
	if res.Status.Estimates+res.Status.Expected == 0 {
		t.Fatalf("2027 should hold estimates: %+v", res.Status)
	}
	if b.SoFar || !b.Estimate || !b.Planning || strings.Contains(b.Hover, "So far") || strings.Contains(b.Headline, "so far") {
		t.Errorf("planning result box %+v", b)
	}
}

// TestPriorYearHasOnlyItsNumbers: a year filed elsewhere shows its two key
// numbers, never an empty return's forms and totals.
func TestPriorYearHasOnlyItsNumbers(t *testing.T) {
	mgr := newStore(t)
	h := newFerrante(t, mgr)
	ctx := context.Background()
	if _, err := h.AddYear(ctx, 2025, "prior"); err != nil {
		t.Fatal(err)
	}
	if _, err := h.PutSection(ctx, 2026, "prior", 0, json.RawMessage(`{"agi":23410000,"totalTax":2930000,"charityCarryovers":[],"iraBasis":[]}`)); err != nil {
		t.Fatal(err)
	}
	res, err := newEngine(mgr).Year(ctx, h, 2025, nil)
	if err != nil {
		t.Fatal(err)
	}
	if (res.Totals != Totals{AGI: 234100, TotalTax: 29300}) || res.ResultBox.TotalTax != 29300 || res.ResultBox.State != "prior" {
		t.Errorf("prior totals %+v box %+v", res.Totals, res.ResultBox)
	}
	if len(res.Forms)+len(res.Unused)+len(res.Worksheets)+len(res.Summary)+len(res.Numbers)+len(res.AllForms) != 0 || res.Separate != nil {
		t.Errorf("a year filed elsewhere shows an empty return: forms %d summary %d numbers %d", len(res.Forms), len(res.Summary), len(res.Numbers))
	}
	if box := res.Box(); box.Totals.Deduction != 0 || box.Totals.TotalTax != 29300 {
		t.Errorf("prior year box totals %+v", box.Totals)
	}
}

// TestLastYearDocs: with last year's return in the file, each document shows
// last year's boxes ("last year 152,000.00 · up 3.0%"), the empty ones too.
func TestLastYearDocs(t *testing.T) {
	mgr := newStore(t)
	h := newFerrante(t, mgr)
	e := newEngine(mgr)
	ctx := context.Background()
	if _, err := e.StartNextYear(ctx, h, 2026, NextYearRequest{RaisePercent: 3}); err != nil {
		t.Fatal(err)
	}
	res, err := e.Year(ctx, h, 2027, nil)
	if err != nil {
		t.Fatal(err)
	}
	last := docID(t, h, 2026, "W-2 Brightline Logistics")
	var doc *LastYearDocument
	for i := range res.LastYearDocs {
		if res.LastYearDocs[i].LastYearDocumentID == last {
			doc = &res.LastYearDocs[i]
		}
	}
	if doc == nil || doc.Year != 2026 || doc.Label != "W-2 Brightline Logistics" {
		t.Fatalf("no last year's W-2: %+v", res.LastYearDocs)
	}
	var box1, d *LastYearBox
	for i := range doc.Boxes {
		switch doc.Boxes[i].Field {
		case "box1":
			box1 = &doc.Boxes[i]
		case "box12.0.amount":
			d = &doc.Boxes[i]
		}
	}
	if box1 == nil || box1.Cents != 15200000 || box1.ThisField != "box1" || box1.Box != "1" {
		t.Fatalf("box 1 %+v", box1)
	}
	want := "last year 152,000.00"
	if box1.ThisCents != 0 {
		want += " · " + changeWords(box1.Cents, box1.ThisCents)
	}
	if box1.Words != want {
		t.Errorf("box 1 words %q, want %q", box1.Words, want)
	}
	if d == nil || d.Box != "12 D" || d.Cents != 1000000 {
		t.Errorf("box 12 D %+v", d)
	}
	for _, c := range []struct {
		last, this int64
		want       string
	}{{14630000, 15200000, "up 3.9%"}, {15200000, 15200000, "same"}, {10000, 8800, "down 12.0%"}, {100000000, 100000001, "up less than 0.1%"}, {5000, 0, ""}} {
		if got := changeWords(c.last, c.this); got != c.want {
			t.Errorf("changeWords(%d, %d) = %q, want %q", c.last, c.this, got, c.want)
		}
	}
	// without last year's return in the file there is nothing to pair
	fr, err := e.Year(ctx, h, 2026, nil)
	if err != nil {
		t.Fatal(err)
	}
	if fr.LastYearDocs == nil || len(fr.LastYearDocs) != 0 {
		t.Errorf("2026 has no last year in the file: %+v", fr.LastYearDocs)
	}
}

// TestSeparateOnTheResult: your joint return carries the separate-filing
// comparison in Details' words; a plan and a single filer don't.
func TestSeparateOnTheResult(t *testing.T) {
	mgr := newStore(t)
	h := newFerrante(t, mgr)
	e := newEngine(mgr)
	ctx := context.Background()
	res, err := e.Year(ctx, h, 2026, nil)
	if err != nil {
		t.Fatal(err)
	}
	c := res.Separate
	if c == nil || c.Separate != c.Taxpayer+c.Spouse || c.Difference != c.Separate-c.Joint {
		t.Fatalf("separate %+v", c)
	}
	want := fmt.Sprintf("Joint saves %s compared with separate", money(c.Difference))
	if c.Difference < 0 {
		want = fmt.Sprintf("Separate saves %s compared with joint", money(-c.Difference))
	}
	if c.Short != want {
		t.Errorf("short %q, want %q", c.Short, want)
	}
	run, err := e.Prepare(ctx, h, 2026, nil)
	if err != nil {
		t.Fatal(err)
	}
	if direct, err := run.Separate(ctx); err != nil || *direct != *c {
		t.Errorf("Run.Separate %+v, the result %+v (%v)", direct, c, err)
	}
	whatIf := &model.Scenario{Strategies: []model.Strategy{{ID: "w1", Type: StrategyWhatIf, Enabled: true,
		Params: json.RawMessage(`{"kind":"income","person":"taxpayer","amount":500000,"label":"December bonus"}`)}}}
	plan, err := e.Year(ctx, h, 2026, &PlanRequest{Plan: whatIf, Name: "What if"})
	if err != nil {
		t.Fatal(err)
	}
	if plan.Separate != nil {
		t.Errorf("a plan carries the comparison: %+v", plan.Separate)
	}
	single, err := e.Year(ctx, freelancer.save(t, mgr), 2026, nil)
	if err != nil {
		t.Fatal(err)
	}
	if single.Separate != nil {
		t.Errorf("a single filer carries the comparison: %+v", single.Separate)
	}
}

// TestHomeLeavesOutDocumentsNotNeeded: a 5498-SA ("Not needed to file",
// final-ux 3.4) doesn't count in Home's "Documents 5 of 5".
func TestHomeLeavesOutDocumentsNotNeeded(t *testing.T) {
	mgr := newStore(t)
	h := newFerrante(t, mgr)
	ctx := context.Background()
	if _, err := h.AddDocument(ctx, 2026, "5498sa", "5498-SA HSA Bank", "spouse",
		json.RawMessage(`{"status":"paper","issuerName":"HSA Bank","box2":375000,"box5":1210000,"accountType":"hsa"}`)); err != nil {
		t.Fatal(err)
	}
	home, err := newEngine(mgr).Home(ctx, h)
	if err != nil {
		t.Fatal(err)
	}
	if c := home.Cards[0]; c.Year != 2026 || c.Documents != "Documents 5 of 5 · 1 estimate" {
		t.Errorf("2026 card documents %q", c.Documents)
	}
}

// TestSalesTieOut: what reaches line 7a through Schedule D (each sale's
// proceeds less cost, and the capital gain distributions) ties out, and a
// loss limited to $3,000 isn't tied out as if it were a mistake.
func TestSalesTieOut(t *testing.T) {
	mgr := newStore(t)
	e := newEngine(mgr)
	ctx := context.Background()
	fr, err := e.Year(ctx, newFerrante(t, mgr), 2026, nil)
	if err != nil {
		t.Fatal(err)
	}
	var row *TieOut
	for i := range fr.Workpaper.TieOut {
		if fr.Workpaper.TieOut[i].Line == "f1040:7a" {
			row = &fr.Workpaper.TieOut[i]
		}
	}
	// 148,392.55 − 143,388.31 + 3,918.20; Schedule D rounds its columns
	if row == nil || !row.OK || row.Sources != 8922 || row.Value != line(t, fr, "f1040:7a").Value || !strings.Contains(fr.Workpaper.Words, " 7a ✓") {
		t.Errorf("7a tie-out %+v in %q", row, fr.Workpaper.Words)
	}
	loss := fixture{name: "Loss household", year: 2026,
		people:   `{"taxpayer":{"firstName":"Ada","lastName":"Okafor","birthDate":"1988-02-01","idKind":"ssn"},"dependents":[]}`,
		sections: map[string]string{"profile": `{"married":false,"filingStatus":"single"}`},
		docs: []fixtureDoc{
			{"w2", "W-2 Harbor Clinic", "taxpayer", `{"status":"paper","issuerName":"Harbor Clinic","box1":5825040,"box2":610000}`},
			{"1099b", "1099-B Meridian", "taxpayer", `{"status":"paper","issuerName":"Meridian","sales":[{"form8949Box":"D","description":"Funds","term":"long",
				"proceeds":1000000,"costBasis":2000000,"basisReported":true,"summary":true}]}`},
		}}
	lr, err := e.Year(ctx, loss.save(t, mgr), 2026, nil)
	if err != nil {
		t.Fatal(err)
	}
	if v := line(t, lr, "f1040:7a").Value; v != -3000 {
		t.Fatalf("the loss on line 7a is %d, the test needs the $3,000 limit", v)
	}
	if !lr.Workpaper.TiesOut || strings.Contains(lr.Workpaper.Words, "7a") {
		t.Errorf("a limited loss is tied out: %q", lr.Workpaper.Words)
	}
}

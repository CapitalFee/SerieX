package printing

import (
	"encoding/json"
	"os"
	"strings"
	"testing"

	"seriextax/internal/apperr"
	"seriextax/internal/engine"
	"seriextax/internal/model"
)

func reportPlan(t *testing.T, f *fixture) int64 {
	t.Helper()
	body, err := json.Marshal(model.Scenario{Strategies: []model.Strategy{{ID: "retirement", Type: "s01", Enabled: true, Params: json.RawMessage(`{"person":"taxpayer","amount":14500}`)}}})
	if err != nil {
		t.Fatal(err)
	}
	s, err := f.h.AddScenario(f.ctx, f.year, "Max savings", body)
	if err != nil {
		t.Fatal(err)
	}
	f.put(f.year, "planning", `{"chosenPlan":"`+num(s.ID)+`"}`)
	return s.ID
}

// Read the real PDF with an independent reader and compare it with the
// calculator result; also prove that saving the report adds the copy log.
func TestPlanningReport(t *testing.T) {
	requirePoppler(t)
	f := newFixture(t, nov1)
	sid := reportPlan(t, f)
	before, err := f.eng.Prepare(f.ctx, f.h, f.year, &engine.PlanRequest{Scenario: sid})
	if err != nil {
		t.Fatal(err)
	}
	fl, err := f.p.Report(f.ctx, f.h, f.year, engine.ReportRequest{Note: "Review these steps together.", ByPerson: true})
	if err != nil {
		t.Fatal(err)
	}
	if fl.ID != FileReport || fl.Copy != CopyReport || fl.Identity || fl.Pages < 3 {
		t.Fatalf("report %+v", fl)
	}
	if fl.Name != "Ferrante household 2026 tax plan - Max savings - PLAN.pdf" {
		t.Errorf("name %q", fl.Name)
	}
	text := pdfText(t, fl.PDF, 0, 0)
	for _, want := range []string{"Your 2026 tax plan: Max savings", "1. At a glance", "2. Each step explained", "4. Plans compared", "5. This year and next", "6. Where your income sits", "7. What this plan leaves out", "8. Assumptions, estimates, sources and dates", money(before.Result.Totals.TotalTax), "Review these steps together.", "Not tax advice", "grouped by person"} {
		if !strings.Contains(text, want) {
			t.Errorf("report text lacks %q", want)
		}
	}
	for page := 1; page <= fl.Pages; page++ {
		if !strings.Contains(pdfText(t, fl.PDF, page, page), "Not tax advice") {
			t.Errorf("page %d missing footer", page)
		}
	}
	if got := pdfInfoPages(t, fl.PDF); got != fl.Pages {
		t.Errorf("pages %d want %d", got, fl.Pages)
	}
	copies, err := f.p.Copies(f.ctx, f.h, f.year)
	if err != nil {
		t.Fatal(err)
	}
	if len(copies) != 1 || copies[0].Copy != CopyReport || copies[0].Plan != "Max savings" {
		t.Errorf("saved report %+v", copies)
	}
	if out := os.Getenv("SXT_REPORT_TEST_PDF"); out != "" {
		if err := os.WriteFile(out, fl.PDF, 0600); err != nil {
			t.Fatal(err)
		}
	}
}

func TestPlanningReportOptions(t *testing.T) {
	requirePoppler(t)
	f := newFixture(t, nov1)
	_, err := f.p.Report(f.ctx, f.h, f.year, engine.ReportRequest{})
	if ae := apperr.As(err); ae == nil || ae.Field != "plan" {
		t.Fatalf("no plan: %v", err)
	}
	sid := reportPlan(t, f)
	for _, req := range []engine.ReportRequest{{Plan: -1}, {Plan: sid, Sections: []string{"unknown"}}, {Plan: sid, Note: strings.Repeat("x", 10001)}} {
		if _, err := f.p.Report(f.ctx, f.h, f.year, req); apperr.As(err) == nil {
			t.Fatalf("invalid request accepted: %+v, %v", req, err)
		}
	}
	fl, err := f.p.Report(f.ctx, f.h, f.year, engine.ReportRequest{Plan: sid, Sections: []string{"atGlance"}})
	if err != nil {
		t.Fatal(err)
	}
	text := pdfText(t, fl.PDF, 0, 0)
	if !strings.Contains(text, "1. At a glance") || strings.Contains(text, "2. Each step explained") {
		t.Fatalf("selected sections ignored: %s", text)
	}
}

func TestToDoUsesHomesSteps(t *testing.T) {
	requirePoppler(t)
	f := newFixture(t, nov1)
	reportPlan(t, f)
	home, err := f.eng.Home(f.ctx, f.h)
	if err != nil {
		t.Fatal(err)
	}
	for _, part := range home.Pending {
		if part == "planSteps" {
			t.Fatal("chosen plan steps are still missing")
		}
	}
	fl, err := f.p.ToDo(f.ctx, f.h, f.year)
	if err != nil {
		t.Fatal(err)
	}
	text := pdfText(t, fl.PDF, 0, 0)
	found := false
	for _, s := range home.ComingUp.Steps {
		// Compare normalized whitespace because PDF lines wrap.
		if !strings.Contains(strings.Join(strings.Fields(text), " "), strings.Join(strings.Fields(s.Text), " ")) {
			t.Errorf("to-do list lacks Home step %q", s.Text)
		}
		if s.Strategy == "retirement" {
			found = true
		}
	}
	if !found {
		t.Fatal("Home has no step from the chosen retirement strategy")
	}
}

func TestPlanningReportFor2027(t *testing.T) {
	requirePoppler(t)
	f := newFixture(t, nov1)
	if _, err := f.eng.StartNextYear(f.ctx, f.h, 2026, engine.NextYearRequest{}); err != nil {
		t.Fatal(err)
	}
	plan, err := f.h.AddScenario(f.ctx, 2027, "2027 plan", json.RawMessage(`{"strategies":[],"notes":""}`))
	if err != nil {
		t.Fatal(err)
	}
	fl, err := f.p.Report(f.ctx, f.h, 2027, engine.ReportRequest{Plan: plan.ID})
	if err != nil {
		t.Fatal(err)
	}
	text := pdfText(t, fl.PDF, 0, 0)
	for _, want := range []string{"Your 2027 tax plan: 2027 plan", "2028", "estimates", "Not tax advice"} {
		if !strings.Contains(text, want) {
			t.Errorf("planning-year report lacks %q", want)
		}
	}
	if fl.Identity || fl.Copy != CopyReport {
		t.Fatalf("2027 report %+v", fl)
	}
}

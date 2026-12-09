package api

// Real HTTP requests to the planning routes of track B8 (Find the best plan,
// Compare, Two years, Where your income sits, What the next $1,000 costs),
// through the real router and request guard, on the sample household (the
// Ferrante household of final-ux, built through the API by
// POST /api/households/sample).

import (
	"fmt"
	"regexp"
	"strings"
	"testing"
	"time"

	"seriextax/internal/engine"
	"seriextax/internal/planning"
)

var reJob = regexp.MustCompile(`^[0-9a-f]{16}$`)

func TestPlanningRoutes(t *testing.T) {
	s := newEngServer(t)
	// Exercise a completed search even when race instrumentation slows the calculator.
	planning.JobsFor(s.engine).Budget = time.Minute
	var hh struct{ ID string }
	s.expect(s.call("POST", "/api/households/sample", map[string]any{}), 201, &hh)
	y := "/api/h/" + hh.ID + "/y/2026"
	var base engine.YearResult
	s.expect(s.call("GET", y+"/result", nil), 200, &base)

	// Find the best plan with the limits of final-ux 7's picture
	limits := map[string]any{"goal": "tax", "cash": 8000, "keepPerPaycheck": 1000, "plannedGifts": 1700, "sellAtLoss": true, "sellAtGain": false,
		"leaveAlone": []string{}}
	var job engine.OptimizeJob
	s.expect(s.call("POST", y+"/optimize", limits), 202, &job)
	if job.State != "running" || !reJob.MatchString(job.ID) || job.Answers == nil || job.LeftOut == nil {
		t.Fatalf("started: %+v", job)
	}
	done := s.waitJob(y, job.ID)
	if done.State != "done" || len(done.Answers) == 0 || !strings.HasPrefix(done.Message, "Tried ") || done.Tried != done.Total ||
		done.Notice != "Suggestions, not tax advice. It can't know everything about your life: check each step before you act." {
		t.Fatalf("finished: %s %q %d of %d", done.State, done.Message, done.Tried, done.Total)
	}
	a := done.Answers[0]
	if a.Name != "Suggested, Nov 1" || len(a.Steps) == 0 || a.Steps[0].Type != "s01" || a.Steps[0].Amount != 14500 || a.Saving <= 0 {
		t.Fatalf("first answer %+v", a)
	}
	// "Use this plan": save the answer's body as a plan, and the plan's
	// return says what the answer said
	var sc struct{ ID int64 }
	s.expect(s.call("POST", y+"/scenarios", map[string]any{"name": a.Name, "data": a.Plan}), 201, &sc)
	var pr engine.YearResult
	s.expect(s.call("GET", fmt.Sprintf("%s/result?plan=%d", y, sc.ID), nil), 200, &pr)
	if pr.Totals.TotalTax != base.Totals.TotalTax-a.Saving || pr.ResultBox.Amount != a.AtFiling.Amount || pr.ResultBox.State != a.AtFiling.State {
		t.Errorf("saved answer: tax %d (your return %d, saves %d), at filing %+v against %+v", pr.Totals.TotalTax, base.Totals.TotalTax, a.Saving, pr.ResultBox, a.AtFiling)
	}
	// Stop after the end keeps the answers; the job can be read again
	var st engine.OptimizeJob
	s.expect(s.call("POST", y+"/optimize/"+job.ID+"/stop", map[string]any{}), 200, &st)
	if st.State != "done" || len(st.Answers) != len(done.Answers) {
		t.Errorf("stop after the end: %s %d answers", st.State, len(st.Answers))
	}
	// a new search replaces the one before; Stop keeps what it found so far
	var j2 engine.OptimizeJob
	s.expect(s.call("POST", y+"/optimize", map[string]any{"goal": "keepPaychecks"}), 202, &j2)
	s.expectError(s.call("GET", y+"/optimize/"+job.ID, nil), 404, "not_found", "")
	s.expect(s.call("POST", y+"/optimize/"+j2.ID+"/stop", map[string]any{}), 200, &st)
	if st.State != "stopped" && st.State != "done" {
		t.Errorf("after Stop: %+v", st)
	}
	for _, ans := range st.Answers {
		for _, step := range ans.Steps {
			if step.Type == "s01" {
				t.Errorf("a paycheck change with goal keepPaychecks: %+v", step)
			}
		}
	}
	// refusals
	s.expectError(s.call("POST", y+"/optimize", map[string]any{"goal": "fast"}), 400, "validation", "goal")
	s.expectError(s.call("POST", y+"/optimize", map[string]any{"cash": -1}), 400, "validation", "cash")
	s.expectError(s.call("POST", y+"/optimize", map[string]any{"leaveAlone": []string{"taxes"}}), 400, "validation", "leaveAlone.0")
	s.expectError(s.call("POST", y+"/optimize", map[string]any{"keepPerPaycheck": "1000"}), 400, "validation", "keepPerPaycheck")
	s.expectError(s.call("GET", y+"/optimize/0123456789abcdef", nil), 404, "not_found", "")
	s.expectError(s.call("POST", y+"/optimize/nope/stop", map[string]any{}), 404, "not_found", "")
	s.expectError(s.call("GET", "/api/h/"+hh.ID+"/y/2024/optimize/"+j2.ID, nil), 404, "not_found", "")

	// Compare your return with the saved plan
	var cmp engine.CompareResult
	s.expect(s.call("POST", y+"/compare", map[string]any{"plans": []int64{sc.ID}, "allLines": false}), 200, &cmp)
	if len(cmp.Columns) != 2 || cmp.Columns[0].Label != "Your return" || cmp.Columns[1].Label != a.Name || cmp.Best != 1 || len(cmp.Rows) != 5 {
		t.Fatalf("compare: %+v", cmp)
	}
	if c := cmp.Rows[1].Cells[1]; c.Value != pr.Totals.TotalTax || c.Change != -a.Saving || !c.Best || !strings.HasSuffix(c.Words, " best") {
		t.Errorf("compare tax cell %+v", c)
	}
	if len(cmp.Lines) == 0 || cmp.Lines[0].Ref != "f1040:1a" {
		t.Errorf("compare lines %+v", cmp.Lines)
	}
	s.expectError(s.call("POST", y+"/compare", map[string]any{"plans": []int64{1, 2, 3, 4, 5}}), 400, "validation", "plans")
	s.expectError(s.call("POST", y+"/compare", map[string]any{"plans": []int64{sc.ID, sc.ID}}), 400, "validation", "plans.1")
	s.expectError(s.call("POST", y+"/compare", map[string]any{"plans": []int64{9999}}), 404, "not_found", "")

	// Two years, of the plan and of your return
	var ty engine.TwoYearsResult
	s.expect(s.call("POST", y+"/two-years", map[string]any{"scenario": sc.ID}), 200, &ty)
	if len(ty.Years) != 2 || ty.Years[1] != 2027 || !ty.Estimated || len(ty.Rows) != 4 || ty.Plan.ID != sc.ID || ty.Moves == nil || ty.Deductions == nil ||
		!strings.HasPrefix(ty.Assumes, "2027 assumes: the same income, investments and gifts as 2026, and Harold's 401(k) back at $10,000") {
		t.Errorf("two years: %+v", ty)
	}
	if ty.Rows[2].This != pr.Totals.TotalTax {
		t.Errorf("two years: 2026 with the moves %d, the plan's tax %d", ty.Rows[2].This, pr.Totals.TotalTax)
	}
	s.expect(s.call("POST", y+"/two-years", map[string]any{}), 200, &ty)
	if ty.Plan.Name != "Your return" || ty.Rows[2].This != base.Totals.TotalTax {
		t.Errorf("two years of your return: %+v", ty.Rows)
	}
	s.expectError(s.call("POST", y+"/two-years", map[string]any{"scenario": 9999}), 404, "not_found", "")

	// Where your income sits
	var is engine.IncomeSits
	s.expect(s.call("POST", y+"/income-sits", map[string]any{}), 200, &is)
	var ids []string
	for _, th := range is.Thresholds {
		ids = append(ids, th.ID)
	}
	if is.Plan != nil || len(is.Brackets) != 5 || is.Brackets[2].State != "here" || strings.Join(ids, " ") != "niit addlMedicare roth childCredit" ||
		!strings.HasPrefix(is.Sentence, "Regular taxable income of ") {
		t.Errorf("income sits: %+v", is)
	}
	s.expect(s.call("POST", y+"/income-sits", map[string]any{"scenario": sc.ID}), 200, &is)
	if is.Plan == nil || is.Plan.ID != sc.ID {
		t.Errorf("income sits with the plan: %+v", is.Plan)
	}

	// What the next $1,000 costs
	var nt engine.NextThousand
	s.expect(s.call("POST", y+"/next-1000?kind=ira", map[string]any{}), 200, &nt)
	if nt.Kind != "ira" || nt.Step != 1000 || len(nt.Points) != 40 || nt.Points[0].Tax != 220 || !strings.HasPrefix(nt.Words, "Tax on the next $1,000 of IRA money: $220 now (22%)") {
		t.Errorf("next $1,000: %+v", nt)
	}
	s.expect(s.call("POST", y+"/next-1000", map[string]any{"scenario": sc.ID}), 200, &nt)
	if nt.Kind != "wages" || len(nt.Points) != 40 {
		t.Errorf("next $1,000 of wages in the plan: %+v", nt)
	}
	s.expectError(s.call("POST", y+"/next-1000?kind=bonus", map[string]any{}), 400, "validation", "kind")

	// lists are never null in the answers
	for _, path := range []string{y + "/optimize/" + j2.ID} {
		r := s.call("GET", path, nil)
		if strings.Contains(string(r.body), "null") {
			t.Errorf("%s holds null: %s", path, r.body)
		}
	}
}

// waitJob polls a search until it isn't running any more.
func (s *engServer) waitJob(y, id string) engine.OptimizeJob {
	s.t.Helper()
	deadline := time.Now().Add(2 * time.Minute)
	for {
		var j engine.OptimizeJob
		s.expect(s.call("GET", y+"/optimize/"+id, nil), 200, &j)
		if j.State != "running" {
			return j
		}
		if j.Tried > j.Total || !strings.HasPrefix(j.Message, "Trying combinations…") {
			s.t.Errorf("progress %d of %d %q", j.Tried, j.Total, j.Message)
		}
		if time.Now().After(deadline) {
			s.t.Fatalf("the search is still running: %+v", j)
		}
		time.Sleep(25 * time.Millisecond)
	}
}

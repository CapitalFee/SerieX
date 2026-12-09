package engine

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"seriextax/internal/model"
)

// TestPlanEmptiedLinesAndTieOut: a what-if that turns the refund into an
// amount owed keeps lines 34 and 35a, empty, with their old values (struck
// through on screen), and a plan has no tie-out to fail.
func TestPlanEmptiedLinesAndTieOut(t *testing.T) {
	mgr := newStore(t)
	h := newFerrante(t, mgr)
	e := newEngine(mgr)
	ctx := context.Background()
	base, err := e.Year(ctx, h, 2026, nil)
	if err != nil {
		t.Fatal(err)
	}
	refund := line(t, base, "f1040:34").Value
	if refund <= 0 || !base.Workpaper.TiesOut {
		t.Fatalf("your return: refund %d, ties out %v", refund, base.Workpaper.TiesOut)
	}
	bonus := &model.Scenario{Strategies: []model.Strategy{{ID: "w1", Type: StrategyWhatIf, Enabled: true,
		Params: json.RawMessage(`{"kind":"wages","person":"taxpayer","amount":2000000,"label":"Bonus"}`)}}}
	res, err := e.Year(ctx, h, 2026, &PlanRequest{Name: "Bonus", Plan: bonus})
	if err != nil {
		t.Fatal(err)
	}
	if res.Totals.Owed <= 0 {
		t.Fatalf("the plan should owe: %+v", res.ResultBox)
	}
	for _, ref := range []string{"f1040:34", "f1040:35a"} {
		ln := line(t, res, ref)
		if ln.Value != 0 || ln.Was == nil || *ln.Was != refund || len(ln.Trace) != 0 || !strings.Contains(ln.Explain.Formula, "Empty with this plan") {
			t.Errorf("%s in the plan: %+v", ref, ln)
		}
	}
	// paper order: 34 comes before 37 on Form 1040
	var keys []string
	for _, f := range res.Forms {
		if f.ID == "f1040" {
			for _, ln := range f.Lines {
				keys = append(keys, ln.Key)
			}
		}
	}
	at := func(k string) int {
		for i, x := range keys {
			if x == k {
				return i
			}
		}
		return -1
	}
	if !(at("33") < at("34") && at("34") < at("35a") && at("35a") < at("37")) {
		t.Errorf("Form 1040 lines out of paper order: %v", keys)
	}
	if !res.Workpaper.TiesOut || len(res.Workpaper.TieOut) != 0 || res.Workpaper.Words != "" {
		t.Errorf("a plan's workpaper has a tie-out: %+v", res.Workpaper.TieOut)
	}
}

// TestFindingsHookFailure: a findings rule that fails or panics keeps the
// numbers, says so in a note, and lists findings as pending.
func TestFindingsHookFailure(t *testing.T) {
	mgr := newStore(t)
	h := newFerrante(t, mgr)
	e := newEngine(mgr)
	ctx := context.Background()
	t.Cleanup(func() { RegisterFindings(nil) })
	for i, fn := range []FindingsFunc{
		func(*Run) ([]Finding, error) { return nil, errors.New("rule D07 couldn't read box 12") },
		func(*Run) ([]Finding, error) { panic("index out of range") },
	} {
		RegisterFindings(fn)
		// a save makes a new cache key, so the hook runs again
		sec, err := h.Section(ctx, 2026, "review")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := h.PutSection(ctx, 2026, "review", sec.Rev, json.RawMessage(fmt.Sprintf(`{"topics":{"charity":%q},"findings":{}}`, []string{"open", "done"}[i]))); err != nil {
			t.Fatal(err)
		}
		res, err := e.Year(ctx, h, 2026, nil)
		if err != nil {
			t.Fatalf("hook %d: %v", i, err)
		}
		if res.Totals.TotalIncome == 0 || len(res.Findings) != 0 || !containsString(res.Pending, "findings") {
			t.Errorf("hook %d: income %d findings %d pending %v", i, res.Totals.TotalIncome, len(res.Findings), res.Pending)
		}
		var note bool
		for _, n := range res.Notes {
			if strings.Contains(n.Message, "couldn't check this return for findings") {
				note = true
			}
		}
		if !note {
			t.Errorf("hook %d: no note in %+v", i, res.Notes)
		}
	}
}

// TestFlightPanic: requests waiting on a run that panics get an error, never
// a nil run.
func TestFlightPanic(t *testing.T) {
	var f flight[*Run]
	started := make(chan struct{})
	release := make(chan struct{})
	done := make(chan error, 1)
	go func() {
		defer func() { recover() }()
		f.do("k", func() (*Run, error) {
			close(started)
			<-release
			panic("boom")
		})
	}()
	<-started
	go func() {
		run, err, shared := f.do("k", func() (*Run, error) { return &Run{}, nil })
		if !shared || run != nil || err == nil {
			done <- fmt.Errorf("the waiting request got run %v, error %v, shared %v", run, err, shared)
			return
		}
		done <- nil
	}()
	// let the second request start waiting on the first, then make the
	// first one panic
	time.Sleep(100 * time.Millisecond)
	close(release)
	if err := <-done; err != nil {
		t.Error(err)
	}
}

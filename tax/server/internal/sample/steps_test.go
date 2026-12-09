package sample_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync/atomic"
	"testing"

	"seriextax/internal/model"
	"seriextax/internal/sample"
	"seriextax/internal/store"
)

// stepMode switches the test step below: 0 does nothing (every other test of
// this package), 1 saves a plan and makes it the chosen plan, 2 fails.
var stepMode atomic.Int32

func init() {
	sample.AddStep(sample.Step{Name: "the test plan", Run: func(ctx context.Context, b *sample.Builder) error {
		switch stepMode.Load() {
		case 1:
			if b.Document("harold-w2") == 0 || b.Document("meridian") == 0 || b.Document("nothing") != 0 {
				return fmt.Errorf("document ids: %d %d", b.Document("harold-w2"), b.Document("meridian"))
			}
			var plan store.Scenario
			if err := b.Do(ctx, "POST", b.YearPath(sample.Year, "/scenarios"),
				map[string]any{"name": "Test plan", "data": model.Scenario{Strategies: []model.Strategy{}}}, &plan); err != nil {
				return err
			}
			var sec store.Section
			if err := b.Do(ctx, "GET", b.YearPath(sample.Year, "/sections/planning"), nil, &sec); err != nil {
				return err
			}
			var pl model.Planning
			if err := json.Unmarshal(sec.Data, &pl); err != nil {
				return err
			}
			pl.ChosenPlan = fmt.Sprint(plan.ID)
			return b.PutSection(ctx, sample.Year, "planning", pl)
		case 2:
			return errors.New("the plan could not be saved")
		}
		return nil
	}})
}

func TestLaterSteps(t *testing.T) {
	mgr, h := inProcess(t)
	ctx := context.Background()
	reg := sample.NewRegistry(mgr.Dir())
	c := sample.InProcess(h)

	stepMode.Store(1)
	t.Cleanup(func() { stepMode.Store(0) })
	hh, _, err := sample.Ensure(ctx, c, reg)
	if err != nil {
		t.Fatal(err)
	}
	check := func(when string) {
		t.Helper()
		var plans []store.Scenario
		if err := c.Do(ctx, "GET", "/api/h/"+hh.ID+"/y/2026/scenarios", nil, &plans); err != nil {
			t.Fatal(err)
		}
		var sec store.Section
		if err := c.Do(ctx, "GET", "/api/h/"+hh.ID+"/y/2026/sections/planning", nil, &sec); err != nil {
			t.Fatal(err)
		}
		var pl model.Planning
		if err := json.Unmarshal(sec.Data, &pl); err != nil {
			t.Fatal(err)
		}
		// The sample's own plan (plan.go) is saved first; the test step's
		// plan comes after it and becomes the chosen plan.
		if len(plans) != 2 || plans[0].Name != sample.PlanName || plans[1].Name != "Test plan" ||
			pl.ChosenPlan != fmt.Sprint(plans[1].ID) || pl.PlannedGifts != 1_700_00 {
			t.Errorf("%s: plans %+v, chosen %q, planned gifts %d", when, plans, pl.ChosenPlan, pl.PlannedGifts)
		}
	}
	check("built")
	if _, err := sample.Reset(ctx, c, reg, hh.ID); err != nil {
		t.Fatal(err)
	}
	check("started over")

	// A failing step stops the build, names the step, and leaves nothing.
	stepMode.Store(2)
	_, err = sample.Build(ctx, c)
	if err == nil || !strings.Contains(err.Error(), "the test plan: the plan could not be saved") {
		t.Fatalf("Build with a failing step: %v", err)
	}
	if list, _ := mgr.List(ctx); len(list) != 1 || list[0].ID != hh.ID {
		t.Errorf("households after the failed build: %+v", list)
	}
}

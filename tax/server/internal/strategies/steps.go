package strategies

import (
	"context"
	"strings"

	"seriextax/internal/engine"
	"seriextax/internal/model"
)

func init() { engine.RegisterSteps(planSteps) }

// planSteps uses the same evaluated cards as Plan and the planning report.
// A strategy's stable id survives amount changes and reordering, so checking
// a Home step never marks a different strategy done.
func planSteps(base *engine.Run, plan *model.Scenario) ([]engine.PlanStep, error) {
	eng := base.Engine()
	h, err := eng.Manager().Open(base.Household)
	if err != nil {
		return nil, err
	}
	ev, err := Evaluate(context.Background(), eng, h, base.Year, engine.PlanRequest{Plan: plan, Card: "-"})
	if err != nil {
		return nil, err
	}
	steps := []engine.PlanStep{}
	for _, card := range ev.Cards {
		if !card.Enabled || card.WhatIf || card.How == "" || card.Fit.State == "doesntFit" {
			continue
		}
		s := engine.PlanStep{ID: "plan:" + card.ID + ":1", Strategy: card.ID, Text: card.How, More: card.Details.Watch, Target: &engine.Target{Kind: "strategy", Strategy: card.ID}}
		if card.Deadline != nil {
			s.Date = card.Deadline.Date
			s.When = strings.Split(card.Deadline.Words, " · ")[0]
		}
		steps = append(steps, s)
	}
	return steps, nil
}

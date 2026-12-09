package engine

import (
	"context"
	"seriextax/internal/store"
)

// ToDo is the dated Home checklist for a specific year. Keeping it here
// lets its printed copy and the screen share both words and stable step ids.
func (e *Engine) ToDo(ctx context.Context, h *store.Household, year int) (*ComingUp, error) {
	run, err := e.Prepare(ctx, h, year, nil)
	if err != nil {
		return nil, err
	}
	return e.comingUp(ctx, h, run, func(string) {})
}

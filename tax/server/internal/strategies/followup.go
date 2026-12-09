package strategies

import (
	"context"

	"seriextax/internal/engine"
	"seriextax/internal/store"
)

// FollowUp compares a plan (usually the chosen plan ★) with the real papers
// (final-ux 8.5, Return > Plan follow-up): "401(k): planned +$14,500 ·
// Harold's W-2 box 12 D shows $24,500 · done ✓"; "Health savings account:
// add $3,750 by Apr 15, 2027 · [Did it? Add to my return]". Each enabled
// card whose strategy follows up adds one item; "what if" facts are not moves
// and are not followed up.
//
// The planned amount of a move that is too late today is the one its card
// had while the move could still be made: the follow-up reads that card from
// the plan as it stood before the year began (Env.Planned), so a card left at
// its starting amount still says what the plan meant to do, not $0. Its
// Follow is then called with today's Env, which holds the real papers.
func FollowUp(ctx context.Context, eng *engine.Engine, h *store.Household, year int, sid int64) (*engine.FollowUp, error) {
	ev, err := prepared(ctx, eng, h, year, engine.PlanRequest{Scenario: sid})
	if err != nil {
		return nil, err
	}
	out := &engine.FollowUp{Plan: ev.band, Items: []engine.FollowItem{}}
	var planned map[string]*Item
	for _, it := range ev.items {
		if !it.Enabled || it.Def == nil || it.Follow == nil {
			continue
		}
		src := it
		if it.Card.Fit.State == "tooLate" {
			if planned == nil {
				planned = ev.asPlanned()
			}
			if p := planned[it.ID]; p != nil && p.Follow != nil {
				src = p
			}
		}
		fi := src.Follow(ev.env)
		if fi.Strategy == "" {
			fi.Strategy = it.ID
		}
		if fi.Title == "" {
			fi.Title = it.Card.Title
		}
		if fi.DidIt {
			// once added from this plan, the step is done
			if at, ok := it.DidIt.Added(ev.env, ev.band.Name); ok {
				fi.DidIt = false
				fi.State = "done"
				fi.Words += " · added " + DateWords(at) + " ✓"
			}
		}
		out.Items = append(out.Items, fi)
	}
	return out, nil
}

// asPlanned applies the plan's moves in stack order on the plan as it stood
// before the year began (Env.Planned): each item then holds the card its move
// had while it could still be made. An item that can't be figured that way
// is left out (the follow-up keeps today's card for it).
func (ev *evaluation) asPlanned() map[string]*Item {
	e := ev.env.Planned()
	st := NewStack(e)
	out := map[string]*Item{}
	for _, it := range ev.items {
		if !it.Enabled || it.Def == nil || it.Type == WhatIfType {
			continue
		}
		cp := freshItem(it)
		if err := it.Def.Apply(st, cp); err != nil {
			return out
		}
		out[it.ID] = cp
	}
	return out
}

// FollowState words a follow-up comparison of a planned amount with what
// the papers show: done when they show at least the plan, partly when they
// show some, not yet when nothing.
func FollowState(planned, actual int64) (state, mark string) {
	switch {
	case planned > 0 && actual >= planned:
		return "done", "done ✓"
	case actual > 0:
		return "partly", "partly done"
	}
	return "notYet", "not done yet"
}

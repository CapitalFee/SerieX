package planning

import (
	"context"
	"fmt"
	"strings"

	"seriextax/internal/apperr"
	"seriextax/internal/calc"
	"seriextax/internal/engine"
	"seriextax/internal/model"
	"seriextax/internal/store"
	"seriextax/internal/strategies"
)

// prepared is the return a planning view reads: your return, or a plan's
// what-if on top of it.
type prepared struct {
	base *engine.Run         // your return
	run  *engine.Run         // the plan's what-if; your return when no plan is asked for
	band *engine.PlanBand    // the plan's band; nil for your return
	req  *engine.PlanRequest // the plan asked for; nil for your return
}

// isReturn reports whether a request asks for your return: no request, or
// one that names neither a saved plan nor an edited body ({}).
func isReturn(req *engine.PlanRequest) bool {
	return req == nil || (req.Scenario == 0 && req.Plan == nil)
}

// prepare figures (or takes from the engine's cache) your return and, when
// the request names a plan, the plan's what-if.
func prepare(ctx context.Context, eng *engine.Engine, h *store.Household, year int, req *engine.PlanRequest) (*prepared, error) {
	if req != nil && req.Scenario < 0 {
		return nil, apperr.Validation("scenario", "%d is not a valid plan number.", req.Scenario)
	}
	base, err := eng.Prepare(ctx, h, year, nil)
	if err != nil {
		return nil, err
	}
	p := &prepared{base: base, run: base}
	if isReturn(req) {
		return p, nil
	}
	r := *req
	r.Card = ""
	run, err := eng.Prepare(ctx, h, year, &r)
	if err != nil {
		return nil, err
	}
	p.run, p.req = run, &r
	if run.Result != nil && run.Result.Plan != nil {
		b := *run.Result.Plan
		p.band = &b
	}
	return p, nil
}

// applyMoves re-applies a plan's moves the way the engine's plan hook does
// (strategies.Apply): on your return with the plan's "what if" facts, in
// stack order. It keeps the applied items, so a view sees each move (its
// card, its next-year hook), and the environment they were applied in.
func applyMoves(ctx context.Context, eng *engine.Engine, h *store.Household, year int, p *prepared) (*strategies.Env, []*strategies.Item, calc.Input, error) {
	body := p.run.Plan
	start := p.base
	if body != nil {
		facts := &model.Scenario{Strategies: []model.Strategy{}}
		for _, s := range body.Strategies {
			if s.Enabled && s.Type == strategies.WhatIfType {
				facts.Strategies = append(facts.Strategies, s)
			}
		}
		if len(facts.Strategies) > 0 {
			name := ""
			if p.band != nil {
				name = p.band.Name
			}
			r, err := eng.Prepare(ctx, h, year, &engine.PlanRequest{Name: name, Plan: facts})
			if err != nil {
				return nil, nil, calc.Input{}, err
			}
			start = r
		}
	}
	band := engine.PlanBand{}
	if p.band != nil {
		band = *p.band
	}
	env, err := strategies.NewEnv(start, p.base, band)
	if err != nil {
		return nil, nil, calc.Input{}, err
	}
	st := strategies.NewStack(env)
	var items []*strategies.Item
	if body != nil {
		for i, s := range body.Strategies {
			if !s.Enabled || s.Type == strategies.WhatIfType {
				continue
			}
			def := strategies.Lookup(s.Type)
			if def == nil {
				return nil, nil, calc.Input{}, &engine.ErrNotBuilt{What: fmt.Sprintf("The strategy %s", s.Type)}
			}
			it := &strategies.Item{Index: i, ID: s.ID, Type: s.Type, Enabled: true, Params: s.Params, Def: def}
			if err := safeApply(def, st, it); err != nil {
				return nil, nil, calc.Input{}, err
			}
			items = append(items, it)
		}
	}
	return env, items, st.In, nil
}

// standardWithGifts is the standard deduction and the cash gifts line 12f
// adds to it (2026 on), also when itemizing wins: line 12e's explanation
// then holds what the standard deduction with line 12f would have been (the
// engine's deduction meter reads it the same way).
func standardWithGifts(res *calc.Result) (std, gifts int64) {
	s := res.Summary
	std = s.StandardDeduction
	if s.DeductionKind != "itemized" {
		return std, strategies.Line(res, "f1040", "12f")
	}
	if f := res.Form("f1040"); f != nil {
		if ex, ok := f.Explain["12e"]; ok {
			for _, in := range ex.Inputs {
				if in.Line == "f1040:ws.std" && in.Cents/100 > std {
					gifts = in.Cents/100 - std
				}
			}
		}
	}
	return std, gifts
}

// noStops is a card id no strategy of a plan can have (ids start with a
// letter or digit): strategies.Evaluate then figures no slider stops, which
// the views that only read a plan's money moves don't need (engine.PlanRequest
// Card limits the stop runs to the card it names).
const noStops = "-"

// penalty is the penalty for paying too little during the year a result
// shows, counted the way the paying strategies (S16, S17) count it: Form
// 1040 line 38, or the most it can be while last year's tax is unknown.
func penalty(res *calc.Result) int64 { return strategies.Penalty(res) }

// yearCost is what a plan tries to lower in one year: the total tax plus the
// penalty for paying too little (the penalty is what S16 and S17 lower).
func yearCost(res *calc.Result) int64 { return strategies.TotalTax(res) + penalty(res) }

// net is the bottom line: a refund (positive) or an amount owed (negative).
func net(res *calc.Result) int64 { return strategies.Net(res) }

// Word helpers (final-ux 1.3): the strategies package's, so cards and the
// planning views write money and dates the same way.
var (
	money     = strategies.Money
	num       = strategies.Num
	signed    = strategies.Signed
	dateWords = strategies.DateWords
	plural    = strategies.Plural
	joinWords = strategies.JoinWords
	capFirst  = strategies.CapFirst
	rateWords = strategies.RateWords
)

// atFilingWords writes a bottom line as Compare and the answers show it:
// "Refund $4,491", "You owe $443" or "Nothing to pay or get back".
func atFilingWords(n int64) string {
	switch {
	case n > 0:
		return "Refund " + money(n)
	case n < 0:
		return "You owe " + money(-n)
	}
	return "Nothing to pay or get back"
}

// refundWordsLower is atFilingWords inside a sentence: "refund $3,666".
func refundWordsLower(n int64) string {
	switch {
	case n > 0:
		return "refund " + money(n)
	case n < 0:
		return "you owe " + money(-n)
	}
	return "nothing to pay or get back"
}

// thisYearWords names the year in sentences: "2026".
func yearWords(y int) string { return fmt.Sprint(y) }

// plainError is an error's message for the screens, without the strategy
// row the strategies package puts in front ("Strategies, row 1: ...").
func plainError(err error) string {
	msg := err.Error()
	if ae := apperr.As(err); ae != nil {
		msg = ae.Message
	}
	if i := strings.Index(msg, ": "); i > 0 && strings.HasPrefix(msg, "Strategies, row") {
		msg = msg[i+2:]
	}
	return capFirst(strings.TrimSpace(msg))
}

// person words a filer of the return for a list: "Harold", "Maria".
func personName(env *strategies.Env, p string) string {
	if p == "" {
		return ""
	}
	return env.Name(p)
}

// statusName is the filing status in words.
func statusName(s string) string {
	switch s {
	case "mfj":
		return "joint return"
	case "mfs":
		return "married filing separately"
	case "hoh":
		return "head of household"
	case "qss":
		return "qualifying surviving spouse"
	}
	return "single"
}

// enabledMoves counts a plan's enabled strategies and its "what if" facts.
func enabledMoves(p *model.Scenario) (moves, whatIfs int) {
	if p == nil {
		return 0, 0
	}
	for _, s := range p.Strategies {
		switch {
		case !s.Enabled:
		case s.Type == strategies.WhatIfType:
			whatIfs++
		default:
			moves++
		}
	}
	return moves, whatIfs
}

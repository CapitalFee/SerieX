package engine

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"time"

	"seriextax/internal/apperr"
	"seriextax/internal/calc"
	"seriextax/internal/model"
	"seriextax/internal/store"
	"seriextax/internal/workpaper"
)

// Run is one figured year: the saved data, the workpaper, the calculator
// result and the assembled YearResult. Runs are cached and shared by every
// request with the same inputs: callers must not change anything in them.
type Run struct {
	Household string
	Year      int
	Kind      string    // the year's kind
	Today     time.Time // local date the run was figured for
	Key       string
	Data      *workpaper.YearData
	Work      *workpaper.Result
	Input     calc.Input   // the input that was computed (a plan's moves applied)
	Calc      *calc.Result // the calculator result of Input
	Base      *Run         // in a plan's what-if: the run of your return
	Plan      *model.Scenario
	Result    *YearResult

	e *Engine
	// lastYearNumbers: in a "prior" year (last year filed elsewhere), its
	// key numbers as typed in the next year's "Last year in 8 numbers".
	lastYearNumbers *model.Prior
}

// Engine returns the engine that figured the run.
func (r *Run) Engine() *Engine { return r.e }

// Compute runs the calculator (cached by input).
func (r *Run) Compute(in calc.Input) (*calc.Result, error) { return r.e.Compute(in) }

// ComputeMany runs inputs in parallel (cached by input).
func (r *Run) ComputeMany(ctx context.Context, ins []calc.Input) ([]*calc.Result, []error) {
	return r.e.ComputeMany(ctx, ins)
}

// Alt figures the run's input with one change, for "the amount at stake"
// and other second runs. The run's own input is not touched.
func (r *Run) Alt(change func(in *calc.Input)) (*calc.Result, error) {
	in := CloneInput(r.Input)
	change(&in)
	return r.e.Compute(in)
}

// AltMany figures several changed copies of the run's input in parallel.
func (r *Run) AltMany(ctx context.Context, changes []func(in *calc.Input)) ([]*calc.Result, []error) {
	ins := make([]calc.Input, len(changes))
	for i, ch := range changes {
		ins[i] = CloneInput(r.Input)
		ch(&ins[i])
	}
	return r.e.ComputeMany(ctx, ins)
}

// Year returns the result of a year: your return (plan nil) or a plan's
// what-if. The result is shared: callers must not change it.
func (e *Engine) Year(ctx context.Context, h *store.Household, year int, plan *PlanRequest) (*YearResult, error) {
	run, cached, err := e.prepare(ctx, h, year, plan)
	if err != nil {
		return nil, err
	}
	res := *run.Result
	res.Cached = cached
	return &res, nil
}

// Prepare figures (or takes from the cache) the run of a year, for the
// tracks that build on it (findings, strategies, planning, printing).
func (e *Engine) Prepare(ctx context.Context, h *store.Household, year int, plan *PlanRequest) (*Run, error) {
	run, _, err := e.prepare(ctx, h, year, plan)
	return run, err
}

func (e *Engine) today() time.Time {
	n := e.opts.Now()
	return time.Date(n.Year(), n.Month(), n.Day(), 0, 0, 0, 0, time.Local)
}

func (e *Engine) prepare(ctx context.Context, h *store.Household, year int, plan *PlanRequest) (*Run, bool, error) {
	seq, err := h.ChangeSeq(ctx)
	if err != nil {
		return nil, false, err
	}
	today := e.today()
	var body *model.Scenario
	var band *PlanBand
	planKey := ""
	if plan != nil {
		body, band, err = e.planBody(ctx, h, year, plan)
		if err != nil {
			return nil, false, err
		}
		b, _ := json.Marshal(body)
		sum := sha256.Sum256(append(b, band.Name...))
		planKey = fmt.Sprintf("plan:%d:%s", band.ID, hex.EncodeToString(sum[:12]))
	}
	key := fmt.Sprintf("%s|%d|%d|%s|%s", h.ID, year, seq, today.Format(time.DateOnly), planKey)
	if run, ok := e.runs.get(key); ok {
		e.count(func(s *Stats) { s.RunHits++ })
		return run, true, nil
	}
	// The run is shared by every request waiting on it: it must not stop
	// when the first request's browser goes away.
	work := context.WithoutCancel(ctx)
	run, err, shared := e.flights.do(key, func() (*Run, error) {
		if run, ok := e.runs.get(key); ok {
			return run, nil
		}
		start := time.Now()
		var run *Run
		var err error
		if plan == nil {
			run, err = e.figure(work, h, year, today)
		} else {
			var base *Run
			base, _, err = e.prepare(work, h, year, nil)
			if err == nil {
				run, err = e.figurePlan(work, base, body, band)
			}
		}
		if err != nil {
			return nil, err
		}
		run.Key = key
		run.Result.Key = shortKey(key)
		ms := float64(time.Since(start).Microseconds()) / 1000
		run.Result.Millis = ms
		run.Result.Computed = time.Now().UTC().Format(time.RFC3339)
		e.count(func(s *Stats) {
			s.Runs++
			s.LastMs = ms
			if ms > s.SlowestMs {
				s.SlowestMs = ms
			}
		})
		e.runs.put(key, run)
		return run, nil
	})
	if err != nil {
		return nil, false, err
	}
	return run, shared, nil
}

func shortKey(key string) string {
	sum := sha256.Sum256([]byte(key))
	return hex.EncodeToString(sum[:10])
}

// figure runs your return.
func (e *Engine) figure(ctx context.Context, h *store.Household, year int, today time.Time) (*Run, error) {
	data, err := e.load(ctx, h, year, today)
	if err != nil {
		return nil, err
	}
	work, err := workpaper.Build(*data)
	if err != nil {
		return nil, buildError(err)
	}
	run := &Run{Household: h.ID, Year: year, Kind: data.Kind, Today: today, Data: data, Work: work, Input: work.Input, e: e}
	if data.Kind == store.KindPrior {
		// a year filed elsewhere has only its key numbers, typed in the next
		// year's "Last year in 8 numbers"
		if sec, err := h.Section(ctx, year+1, model.SectionPrior); err == nil {
			var p model.Prior
			if decodeInto(sec.Data, &p, model.SectionPrior) == nil {
				run.lastYearNumbers = &p
			}
		}
	}
	return e.finish(ctx, run)
}

// figurePlan runs a plan on top of your return.
func (e *Engine) figurePlan(ctx context.Context, base *Run, body *model.Scenario, band *PlanBand) (*Run, error) {
	// "What if" facts (strategy S19) change the facts, so they go through the
	// workpaper again; the other moves change the calculator input, on top of
	// your return with those facts.
	whatIf, others, err := splitWhatIf(body)
	if err != nil {
		return nil, err
	}
	band.Moves = []Move{}
	start := base
	if len(whatIf) > 0 {
		d := *base.Data
		d.WhatIf = whatIf
		work, err := workpaper.Build(d)
		if err != nil {
			return nil, buildError(err)
		}
		factsBand := *band
		facts := &Run{Household: base.Household, Year: base.Year, Kind: base.Kind, Today: base.Today, Data: &d, Work: work,
			Input: work.Input, Base: base, Plan: body, Result: &YearResult{Plan: &factsBand}, e: e}
		if start, err = e.finish(ctx, facts); err != nil {
			return nil, err
		}
		if others == 0 {
			return start, nil
		}
	}
	if others == 0 {
		// a plan with every strategy off is your return under the band
		run := &Run{Household: base.Household, Year: base.Year, Kind: base.Kind, Today: base.Today, Data: base.Data, Work: base.Work,
			Input: base.Input, Base: base, Plan: body, Result: &YearResult{Plan: band}, e: e}
		return e.finish(ctx, run)
	}
	apply := planHook()
	if apply == nil {
		return nil, &ErrNotBuilt{What: "Figuring plans with strategies"}
	}
	in, moves, err := apply(start, body)
	if err != nil {
		return nil, err
	}
	if moves != nil {
		band.Moves = moves
	}
	run := &Run{Household: base.Household, Year: base.Year, Kind: base.Kind, Today: base.Today, Data: start.Data, Work: start.Work,
		Input: in, Base: base, Plan: body, Result: &YearResult{Plan: band}, e: e}
	return e.finish(ctx, run)
}

// splitWhatIf takes the "what if" facts out of a plan: the enabled S19
// strategies, whose params are workpaper.WhatIf facts. It also counts the
// other enabled strategies.
func splitWhatIf(body *model.Scenario) ([]workpaper.WhatIf, int, error) {
	var facts []workpaper.WhatIf
	others := 0
	for i, s := range body.Strategies {
		if !s.Enabled {
			continue
		}
		if s.Type != StrategyWhatIf {
			others++
			continue
		}
		var f workpaper.WhatIf
		if len(s.Params) > 0 && string(s.Params) != "null" {
			if err := json.Unmarshal(s.Params, &f); err != nil {
				return nil, 0, apperr.Validation(fmt.Sprintf("strategies.%d.params", i), "This \"What if\" fact could not be read.")
			}
		}
		facts = append(facts, f)
	}
	return facts, others, nil
}

// StrategyWhatIf is the strategy type of a "what if" fact (final-ux 6, S19).
// Strategy types are the final-ux ids in lowercase, "s01" to "s19" (the
// model refuses a type that starts with a capital letter).
const StrategyWhatIf = "s19"

// finish runs the calculator and assembles the result.
func (e *Engine) finish(ctx context.Context, run *Run) (*Run, error) {
	res, err := e.Compute(run.Input)
	if err != nil {
		return nil, buildError(err)
	}
	run.Calc = res
	if run.Result == nil {
		run.Result = &YearResult{}
	}
	if err := assemble(ctx, run); err != nil {
		return nil, err
	}
	return run, nil
}

// buildError turns a workpaper or calculator input error into a plain 400
// answer; other errors stay internal.
func buildError(err error) error {
	var vf interface{ ValidationField() string }
	if ae := apperr.As(err); ae != nil {
		return ae
	}
	if asValidation(err, &vf) {
		return apperr.Validation(vf.ValidationField(), "The return could not be figured: %s", err.Error())
	}
	return err
}

func asValidation(err error, target *interface{ ValidationField() string }) bool {
	for e := err; e != nil; {
		if v, ok := e.(interface{ ValidationField() string }); ok {
			*target = v
			return true
		}
		u, ok := e.(interface{ Unwrap() error })
		if !ok {
			return false
		}
		e = u.Unwrap()
	}
	return false
}

// planBody returns the plan to figure: the edited body, or the saved plan.
func (e *Engine) planBody(ctx context.Context, h *store.Household, year int, req *PlanRequest) (*model.Scenario, *PlanBand, error) {
	band := &PlanBand{ID: req.Scenario, Name: req.Name}
	var body *model.Scenario
	if req.Scenario > 0 {
		s, err := h.Scenario(ctx, year, req.Scenario)
		if err != nil {
			return nil, nil, err
		}
		band.Name = s.Name
		if req.Plan == nil {
			body = &model.Scenario{}
			if err := json.Unmarshal(s.Data, body); err != nil {
				return nil, nil, apperr.Conflict("This plan could not be read. Open it and save it again.")
			}
		}
	}
	if req.Plan != nil {
		data, err := json.Marshal(req.Plan)
		if err != nil {
			return nil, nil, apperr.Validation("plan", "The plan could not be read.")
		}
		if err := (model.Validator{}).Scenario(year, data); err != nil {
			var vf interface{ ValidationField() string }
			if asValidation(err, &vf) {
				// The path names the body as the model and the strategies
				// track do ("scenario.strategies.0.type", and the strategies'
				// own "scenario.strategies.0.params.amount"), although the
				// request sends it as "plan" (CONTRACT-2.md section 4).
				return nil, nil, apperr.Invalid(vf.ValidationField(), "%s", err.Error())
			}
			return nil, nil, apperr.Invalid("plan", "%s", err.Error())
		}
		body = req.Plan
		band.Unsaved = true
	}
	if body == nil {
		return nil, nil, apperr.Validation("scenario", "Say which plan to figure: a saved plan or an edited one.")
	}
	if band.Name == "" {
		band.Name = "Unsaved plan"
	}
	if p, err := h.Section(ctx, year, model.SectionPlanning); err == nil && len(p.Data) > 0 && band.ID > 0 {
		var pl model.Planning
		if json.Unmarshal(p.Data, &pl) == nil && pl.ChosenPlan == fmt.Sprint(band.ID) {
			band.Chosen = true
		}
	}
	star := ""
	if band.Chosen {
		star = " ★"
	}
	band.Band = fmt.Sprintf("PLAN · %s%s — a what-if, not your return.", band.Name, star)
	return body, band, nil
}

// SeparateComparison compares filing jointly with filing separately
// (final-ux 6 S14, finding T03): the two separate returns come from the
// workpaper's joint split (each joint item half each unless the household
// said otherwise) and run through the same calculator, cached.
type SeparateComparison struct {
	Joint      int64  `json:"joint"`      // total tax less refundable credits, filing jointly
	Taxpayer   int64  `json:"taxpayer"`   // the same on the taxpayer's separate return
	Spouse     int64  `json:"spouse"`     // the same on the spouse's separate return
	Separate   int64  `json:"separate"`   // both separate returns
	Difference int64  `json:"difference"` // separate less joint: positive when filing jointly saves
	Words      string `json:"words"`      // "Filing jointly saves $1,140 compared with filing separately."
	// Short is the same in Details' words (final-ux 3.5, Choices on the
	// return): "Joint saves $1,140 compared with separate".
	Short string `json:"short"`
}

// Separate figures both separate returns of a married couple filing jointly.
// It returns nil when the run is not a joint return or the workpaper has no
// separate split.
func (r *Run) Separate(ctx context.Context) (*SeparateComparison, error) {
	if r.Work == nil || r.Work.Separate == nil || r.Input.FilingStatus != "mfj" {
		return nil, nil
	}
	res, errs := r.e.ComputeMany(ctx, []calc.Input{r.Work.Separate.Taxpayer, r.Work.Separate.Spouse})
	for _, err := range errs {
		if err != nil {
			return nil, buildError(err)
		}
	}
	net := func(c *calc.Result) int64 { return c.Summary.TotalTax - c.Summary.RefundableCredits }
	c := &SeparateComparison{Joint: net(r.Calc), Taxpayer: net(res[0]), Spouse: net(res[1])}
	if fn := separateTaxHook(); fn != nil {
		var err error
		c.Taxpayer, c.Spouse, err = fn(ctx, r)
		if err != nil {
			return nil, err
		}
	}
	c.Separate = c.Taxpayer + c.Spouse
	c.Difference = c.Separate - c.Joint
	switch {
	case c.Difference > 0:
		c.Words = fmt.Sprintf("Filing jointly saves %s compared with filing separately.", money(c.Difference))
		c.Short = fmt.Sprintf("Joint saves %s compared with separate", money(c.Difference))
	case c.Difference < 0:
		c.Words = fmt.Sprintf("Filing separately saves %s compared with filing jointly.", money(-c.Difference))
		c.Short = fmt.Sprintf("Separate saves %s compared with joint", money(-c.Difference))
	default:
		c.Words = "Filing jointly and filing separately come to the same tax."
		c.Short = "Joint and separate come to the same tax"
	}
	return c, nil
}

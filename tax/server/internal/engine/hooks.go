package engine

import (
	"sync"

	"seriextax/internal/calc"
	"seriextax/internal/model"
)

// Other tracks plug into the engine from their init functions, so the engine
// never imports them:
//
//	// internal/findings/findings.go (findings track)
//	func init() { engine.RegisterFindings(List) }
//
//	// internal/strategies/apply.go (strategies track)
//	func init() { engine.RegisterPlan(Apply) }
//
// Their packages are linked into the server by the route file each track
// owns in internal/api (engine_findings.go imports findings, engine_plans.go
// imports strategies), so the init functions run before the first request.

// FindingsFunc lists the findings of a run: r.Result holds everything
// assembled so far (forms, lines, sources, boxes, status); r.Alt and
// r.AltMany figure "the amount at stake" with a second run. Decisions
// ("Checked", "Not for us") are in r.Data.Sections.Review.Findings; the
// function sets Finding.Decision from them.
type FindingsFunc func(r *Run) ([]Finding, error)

// PlanFunc applies a plan to your return: base is the run of your return
// (its input already holds the plan's "what if" facts when the plan has any),
// plan is the plan body. It returns the calculator input with every enabled
// move applied in stack order, and the moves it applied. A strategy it cannot
// apply is an error with a plain message. Amounts a move changes carry the
// source key "plan:<strategy id>" so explanations name the strategy.
type PlanFunc func(base *Run, plan *model.Scenario) (calc.Input, []Move, error)

var hooks struct {
	sync.RWMutex
	findings FindingsFunc
	plan     PlanFunc
}

// RegisterFindings sets the findings hook (call it from init).
func RegisterFindings(fn FindingsFunc) {
	hooks.Lock()
	defer hooks.Unlock()
	hooks.findings = fn
}

// RegisterPlan sets the plan hook (call it from init).
func RegisterPlan(fn PlanFunc) {
	hooks.Lock()
	defer hooks.Unlock()
	hooks.plan = fn
}

func findingsHook() FindingsFunc {
	hooks.RLock()
	defer hooks.RUnlock()
	return hooks.findings
}

func planHook() PlanFunc {
	hooks.RLock()
	defer hooks.RUnlock()
	return hooks.plan
}

// StepsFunc lists the dated steps of a plan's moves for Home's "Coming up"
// and the to-do list (strategies track): what to do and by when ("Ask
// Brightline payroll to add $3,625 to each of Harold's last 4 paychecks
// (401(k))", before Nov 6). base is your return's run, plan the chosen plan.
// Each step has a stable id "plan:<strategy id>:<n>", Date (YYYY-MM-DD),
// When ("Before Nov 6"), Text, More, Strategy and Target; the engine fills
// Year, Kind, DaysLeft and Done.
type StepsFunc func(base *Run, plan *model.Scenario) ([]PlanStep, error)

var stepsFn struct {
	sync.RWMutex
	fn StepsFunc
}

// RegisterSteps sets the plan steps hook (call it from init).
func RegisterSteps(fn StepsFunc) {
	stepsFn.Lock()
	defer stepsFn.Unlock()
	stepsFn.fn = fn
}

func stepsHook() StepsFunc {
	stepsFn.RLock()
	defer stepsFn.RUnlock()
	return stepsFn.fn
}

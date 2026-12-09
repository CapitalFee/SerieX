package printing

import (
	"context"
	"fmt"
	"sync"
	"time"

	"seriextax/internal/apperr"
	"seriextax/internal/calc"
	"seriextax/internal/engine"
	"seriextax/internal/forms"
	"seriextax/internal/identity"
	"seriextax/internal/model"
	"seriextax/internal/store"
)

// Printer makes the Print and file step of the households of one store.
type Printer struct {
	eng *engine.Engine
	ids *identity.Store // the remembered identity numbers ("Remember these on this computer")

	fitMu sync.Mutex
	fits  map[string]*fitReport // the filler's report of the IRS file, by run key (see checks.go)
	order []string
}

// New returns the printer of an engine's store. ids is the identity store of
// the same data folder (identity.For(mgr.Dir())).
func New(eng *engine.Engine, ids *identity.Store) *Printer {
	return &Printer{eng: eng, ids: ids, fits: map[string]*fitReport{}}
}

// File is one produced PDF.
type File struct {
	ID       string // "irs", "yours", "payments", "extension", "corrected", "report"
	Copy     string // "draft", "final", "plan" or "report"
	Name     string // the file name of final-ux 9.3
	PDF      []byte
	Pages    int
	Identity bool // identity numbers are printed in it (a final copy)
}

// File ids (PrintFile.ID).
const (
	FileIRS       = "irs"
	FileYours     = "yours"
	FilePayments  = "payments"
	FileExtension = "extension"
	FileReport    = "report"
	FileCorrected = "corrected"
)

// Copy kinds.
const (
	CopyDraft  = "draft"
	CopyFinal  = "final"
	CopyPlan   = "plan"
	CopyReport = "report"
)

// What is printed (PrintPackage.What).
const (
	WhatReturn    = "return"
	WhatPlan      = "plan"
	WhatExtension = "extension"
)

// job is one print: the run it prints and what it needs about the household.
type job struct {
	p     *Printer
	ctx   context.Context
	h     *store.Household
	year  int
	what  string
	run   *engine.Run // the run printed: your return, or a plan's what-if
	base  *engine.Run // your return (the same as run unless a plan is printed)
	hh    *household
	today time.Time
	plan  *engine.PlanBand // the plan of a plan copy
}

// newJob prepares the run of a print: your return, or the saved plan planID.
func (p *Printer) newJob(ctx context.Context, h *store.Household, year int, what string, planID int64) (*job, error) {
	switch what {
	case "":
		what = WhatReturn
	case WhatReturn, WhatExtension:
	case WhatPlan:
		if planID <= 0 {
			return nil, apperr.Validation("plan", "Choose the plan to print.")
		}
	default:
		return nil, apperr.Validation("what", "Choose what to print: your return, a plan, or more time to file.")
	}
	base, err := p.eng.Prepare(ctx, h, year, nil)
	if err != nil {
		return nil, err
	}
	name, err := h.Name(ctx)
	if err != nil {
		return nil, err
	}
	j := &job{p: p, ctx: ctx, h: h, year: year, what: what, run: base, base: base, today: base.Today}
	if what == WhatPlan {
		run, err := p.eng.Prepare(ctx, h, year, &engine.PlanRequest{Scenario: planID})
		if err != nil {
			return nil, err
		}
		j.run, j.plan = run, run.Result.Plan
	}
	j.hh = newHousehold(name, j.run)
	return j, nil
}

// print is the print section of the year as the run read it.
func (j *job) print() model.Print { return j.base.Data.Sections.Print }

// forms are the run's form instances in return order, split into the forms of
// the return and the forms that go in their own files (1040-V, 1040-ES, 4868).
func (j *job) forms() (attached []*calc.Form, own map[string][]*calc.Form) {
	own = map[string][]*calc.Form{}
	for _, f := range j.run.Calc.Forms {
		if info, ok := forms.Info(f.ID); ok && !info.Attached {
			own[f.ID] = append(own[f.ID], f)
			continue
		}
		attached = append(attached, f)
	}
	return attached, own
}

// view returns the assembled view of a form instance (its "why" and lines).
func (j *job) view(f *calc.Form) *engine.FormView {
	for i := range j.run.Result.Forms {
		v := &j.run.Result.Forms[i]
		if v.ID == f.ID && v.Copy == f.Copy && v.Owner == f.Owner {
			return v
		}
	}
	return nil
}

// line is a Form 1040 line of the run (0 when empty).
func (j *job) line(key string) int64 {
	if f := j.run.Calc.Form("f1040"); f != nil {
		return f.Lines[key]
	}
	return 0
}

// text is a text value of Form 1040 (the calculator puts worksheet texts there).
func (j *job) text(key string) string {
	if f := j.run.Calc.Form("f1040"); f != nil {
		return f.Text[key]
	}
	return ""
}

// totalTaxKey is the total tax line of the year's Form 1040.
func (j *job) totalTaxKey() string {
	if j.run.Calc.Layout == "2025" {
		return "24"
	}
	return "24a"
}

// planningYear reports a year that is planned only: no return forms print.
func (j *job) planningYear() bool { return j.base.Kind == "planning" }

// priorYear reports a year that holds only last year's numbers.
func (j *job) priorYear() bool { return j.base.Kind == "prior" }

// revision returns the year's revision of a form, or nil and why there is none.
func (j *job) revision(form string) (*forms.Revision, string) {
	r, err := forms.Lookup(j.year, form)
	if err != nil {
		return nil, err.Error()
	}
	return r, ""
}

// formTitle is a form's title: "Schedule B (Form 1040)".
func formTitle(id string) string {
	if info, ok := forms.Info(id); ok {
		return info.Title
	}
	return id
}

// tabName is a form's short name: "Schedule B".
func tabName(id string) string {
	t := formTitle(id)
	if len(t) > len(" (Form 1040)") && t[len(t)-len(" (Form 1040)"):] == " (Form 1040)" {
		return t[:len(t)-len(" (Form 1040)")]
	}
	return t
}

// formWithSequence names a form with its attachment sequence: "Schedule B (08)".
func formWithSequence(id string) string {
	info, ok := forms.Info(id)
	if !ok || info.Sequence == "" {
		return tabName(id)
	}
	return fmt.Sprintf("%s (%s)", tabName(id), info.Sequence)
}

// ReportFunc makes the planning report (track B9b, report*.go).
type ReportFunc func(ctx context.Context, p *Printer, h *store.Household, year int, req engine.ReportRequest) (*File, error)

var report struct {
	sync.RWMutex
	fn ReportFunc
}

// registerReport plugs in the planning report (call it from init in report.go).
func registerReport(fn ReportFunc) {
	report.Lock()
	defer report.Unlock()
	report.fn = fn
}

// Report makes the planning report (final-ux 9.7) with the function the
// planning-report track registers; until then it answers "not built".
func (p *Printer) Report(ctx context.Context, h *store.Household, year int, req engine.ReportRequest) (*File, error) {
	report.RLock()
	fn := report.fn
	report.RUnlock()
	if fn == nil {
		return nil, &engine.ErrNotBuilt{What: "The planning report"}
	}
	return fn(ctx, p, h, year, req)
}

// Engine is the engine the printer prints from (for the planning report).
func (p *Printer) Engine() *engine.Engine { return p.eng }

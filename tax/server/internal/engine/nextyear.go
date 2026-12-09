package engine

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"reflect"
	"strconv"

	"seriextax/internal/apperr"
	"seriextax/internal/appinfo"
	"seriextax/internal/model"
	"seriextax/internal/store"
	"seriextax/internal/workpaper"
)

// D10 Start next year from this year (final-ux 10). The workpaper decides
// what carries over (workpaper.StartNextYear: the situation, last year's
// numbers and carryovers figured from this year's return, the documents to
// expect, optionally this year's amounts as estimates and the chosen plan's
// ongoing moves); the engine saves it. Nothing in this year changes.

// NextYearRequest is the "Start next year" dialog.
type NextYearRequest struct {
	// RaisePercent: copy this year's document amounts as estimates raised by
	// this percent (3 means 3%); ignored with Blank.
	RaisePercent float64 `json:"raisePercent"`
	// Blank: expect the same documents without amounts.
	Blank bool `json:"blank"`
	// CopyPlan: copy the ongoing moves of the chosen plan.
	CopyPlan bool `json:"copyPlan"`
}

// NextYearResult says what was set up.
type NextYearResult struct {
	Year      int      `json:"year"`
	Kind      string   `json:"kind"`
	Copied    []string `json:"copied"` // what was copied, in words
	Estimates int      `json:"estimates"`
	Expected  int      `json:"expected"`
	Plan      int64    `json:"plan,omitempty"` // the copied plan
	Notes     []string `json:"notes"`          // "2027 tax amounts are estimates ("est.") until the IRS publishes them."
}

// ongoing are the strategies whose moves usually repeat each year (the
// workplace plan, Roth or traditional, IRA, HSA, self-employed plan,
// withholding and the dependent care account).
var ongoing = map[string]bool{"s01": true, "s02": true, "s03": true, "s04": true, "s05": true, "s16": true, "s18": true}

// StartNextYear sets up year+1 from year. When a step fails, the new year is
// removed again, so a failed start leaves the household as it was.
func (e *Engine) StartNextYear(ctx context.Context, h *store.Household, year int, req NextYearRequest) (res *NextYearResult, err error) {
	next := year + 1
	if req.RaisePercent < -50 || req.RaisePercent > 50 || math.IsNaN(req.RaisePercent) {
		return nil, apperr.Validation("raisePercent", "Use a raise between -50%% and 50%%.")
	}
	if !appinfo.Supported(next) {
		return nil, apperr.Validation("year", "SerieX Tax doesn't work with %d yet.", next)
	}
	if ok, err := h.HasYear(ctx, next); err != nil {
		return nil, err
	} else if ok {
		return nil, apperr.Conflict("This household already has a %d tax year.", next)
	}
	run, err := e.Prepare(ctx, h, year, nil)
	if err != nil {
		return nil, err
	}
	opt := workpaper.NextYearOptions{Today: run.Today.Format("2006-01-02"), Estimates: !req.Blank, RaisePercent: req.RaisePercent,
		Ongoing: func(s model.Strategy) bool { return ongoing[s.Type] }}
	var chosen *store.Scenario
	if req.CopyPlan && run.Data.Sections.Planning.ChosenPlan != "" {
		if id, perr := strconv.ParseInt(run.Data.Sections.Planning.ChosenPlan, 10, 64); perr == nil {
			if s, serr := h.Scenario(ctx, year, id); serr == nil {
				var body model.Scenario
				if json.Unmarshal(s.Data, &body) == nil {
					opt.Plan, chosen = &body, &s
				}
			}
		}
	}
	ny, err := workpaper.StartNextYear(*run.Data, run.Calc, opt)
	if err != nil {
		return nil, apperr.Validation("year", "%d couldn't be set up: %s", next, err.Error())
	}
	kind := ny.Kind
	if appinfo.PlanningOnly(next) {
		kind = store.KindPlanning
	}
	if _, err := h.AddYear(ctx, next, kind); err != nil {
		return nil, err
	}
	defer func() {
		if err != nil {
			if derr := h.DeleteYear(context.WithoutCancel(ctx), next); derr != nil {
				err = fmt.Errorf("%w (and the half set-up %d year could not be removed: %v)", err, next, derr)
			}
		}
	}()
	out := &NextYearResult{Year: next, Kind: kind, Copied: append([]string{}, ny.Copied...), Notes: append([]string{}, ny.Notes...)}
	for _, name := range sectionOrder {
		body, ok := ny.Sections[name]
		if !ok {
			continue
		}
		if err := putSection(ctx, h, next, name, body); err != nil {
			return nil, err
		}
	}
	for _, d := range ny.Documents {
		raw, err := json.Marshal(withLists(d.Data))
		if err != nil {
			return nil, err
		}
		status := baseOf(d.Data).Status
		if _, err := h.AddDocument(ctx, next, d.Kind, d.Label, d.Owner, raw); err != nil {
			if ae := apperr.As(err); ae == nil || ae.Code != apperr.CodeInvalid {
				return nil, err
			}
			// a box this year's form has and next year's doesn't: expect the
			// document without amounts
			exp, _ := json.Marshal(withLists(expectedDocument(d.Data, d.Kind)))
			if _, err := h.AddDocument(ctx, next, d.Kind, d.Label, d.Owner, exp); err != nil {
				return nil, err
			}
			status = model.StatusExpected
			out.Notes = append(out.Notes, fmt.Sprintf("%s is expected without amounts: its %d form is different.", d.Label, next))
		}
		if status == model.StatusEstimate {
			out.Estimates++
		} else {
			out.Expected++
		}
	}
	if ny.Plan != nil && len(ny.Plan.Strategies) > 0 && chosen != nil {
		raw, err := json.Marshal(ny.Plan)
		if err != nil {
			return nil, err
		}
		s, err := h.AddScenario(ctx, next, chosen.Name, raw)
		if err != nil {
			return nil, err
		}
		out.Plan = s.ID
		if err := setChosenPlan(ctx, h, next, s.ID); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// sectionOrder saves the next year's sections in a fixed order.
var sectionOrder = []string{model.SectionProfile, model.SectionPrior, model.SectionIncome, model.SectionAdjustments, model.SectionItemized,
	model.SectionCharity, model.SectionBusiness, model.SectionEstimates, model.SectionHSA, model.SectionIRA, model.SectionEducation,
	model.SectionChildcare, model.SectionPrint, model.SectionReview, model.SectionPlanning}

// putSection saves a whole section over whatever is saved (by its current rev).
func putSection(ctx context.Context, h *store.Household, year int, name string, body any) error {
	raw, err := json.Marshal(withLists(body))
	if err != nil {
		return err
	}
	sec, err := h.Section(ctx, year, name)
	if err != nil {
		return err
	}
	_, err = h.PutSection(ctx, year, name, sec.Rev, raw)
	return err
}

// setChosenPlan makes a plan the year's chosen plan ★.
func setChosenPlan(ctx context.Context, h *store.Household, year int, id int64) error {
	sec, err := h.Section(ctx, year, model.SectionPlanning)
	if err != nil {
		return err
	}
	var pl model.Planning
	if err := decodeInto(sec.Data, &pl, model.SectionPlanning); err != nil {
		return err
	}
	pl.ChosenPlan = strconv.FormatInt(id, 10)
	raw, err := json.Marshal(withLists(&pl))
	if err != nil {
		return err
	}
	_, err = h.PutSection(ctx, year, model.SectionPlanning, sec.Rev, raw)
	return err
}

// expectedDocument keeps who issues a document and nothing else.
func expectedDocument(body any, kind string) any {
	b := newDocument(kind)
	if b == nil {
		return body
	}
	v := reflect.ValueOf(b).Elem()
	src := reflect.ValueOf(body)
	for src.Kind() == reflect.Pointer {
		src = src.Elem()
	}
	for _, name := range []string{"IssuerName", "IssuerTIN", "Form", "FormName"} {
		if f := src.FieldByName(name); f.IsValid() && f.Kind() == reflect.String {
			if dst := v.FieldByName(name); dst.IsValid() && dst.CanSet() {
				dst.SetString(f.String())
			}
		}
	}
	if f := v.FieldByName("DocBase"); f.IsValid() && f.CanSet() {
		f.Set(reflect.ValueOf(model.DocBase{Status: model.StatusExpected, Origin: "typed", TaxpayerShare: baseOf(body).TaxpayerShare}))
	}
	return b
}

// baseOf returns a document body's common fields.
func baseOf(body any) model.DocBase {
	v := reflect.ValueOf(body)
	for v.Kind() == reflect.Pointer {
		v = v.Elem()
	}
	if v.Kind() == reflect.Struct {
		if f := v.FieldByName("DocBase"); f.IsValid() {
			if b, ok := f.Interface().(model.DocBase); ok {
				return b
			}
		}
	}
	return model.DocBase{}
}

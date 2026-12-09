package findings

// Test helpers of the groups of track B6b (M, R, C, T, X, L, N), next to
// track B6a's helpers_test.go. Every result comes from the real calculator
// through a real engine and a real store.

import (
	"context"
	"strings"
	"testing"
	"time"

	"seriextax/internal/engine"
)

// b6aFindings are the findings of track B6a's groups (P, Q, D) and the
// workpaper's own codes (W): B6a's tests count only these, so the groups
// added later don't change what they check.
func b6aFindings(res *engine.YearResult) []engine.Finding {
	var out []engine.Finding
	for _, f := range res.Findings {
		switch f.Code[:1] {
		case "P", "Q", "D", "W":
			out = append(out, f)
		}
	}
	return out
}

// day is a day of the calendar at 10 in the morning, local time.
func day(y int, m time.Month, d int) time.Time { return time.Date(y, m, d, 10, 0, 0, 0, time.Local) }

// figureOn figures your return of the household's year with today set to a
// day (a fresh engine, so nothing comes from the cache of another day).
func (hh *household) figureOn(today time.Time) *engine.YearResult {
	hh.t.Helper()
	e := engine.New(hh.mgr, engine.Options{Now: func() time.Time { return today }})
	res, err := e.Year(context.Background(), hh.h, hh.year, nil)
	if err != nil {
		hh.t.Fatalf("figure %d on %s: %v", hh.year, today.Format(time.DateOnly), err)
	}
	return res
}

// figurePlanOn figures a plan's what-if with today set to a day.
func (hh *household) figurePlanOn(today time.Time, req engine.PlanRequest) *engine.YearResult {
	hh.t.Helper()
	e := engine.New(hh.mgr, engine.Options{Now: func() time.Time { return today }})
	res, err := e.Year(context.Background(), hh.h, hh.year, &req)
	if err != nil {
		hh.t.Fatalf("figure plan on %s: %v", today.Format(time.DateOnly), err)
	}
	return res
}

// noButtons are the codes of final-ux 5 whose findings have no button.
var noButtons = map[string]bool{"R07": true, "X02": true, "X03": true, "N00": true}

// wellFormed checks every finding of the B6b codes in a result: a stable id
// made from its code, a kind of the catalog, blocking by kind, a title and a
// why that end a sentence, buttons (except the codes that have none) and the
// main button's target on the finding.
func wellFormed(t testing.TB, res *engine.YearResult) {
	t.Helper()
	for _, f := range res.Findings {
		if !strings.ContainsAny(f.Code[:1], "MRCTXLN") {
			continue
		}
		bad := !ValidID(f.ID) || !strings.HasPrefix(f.ID, f.Code+":") || !validKind(f.Kind) || f.Title == "" ||
			!strings.ContainsAny(f.Title[len(f.Title)-1:], ".?") || (f.Why != "" && !strings.ContainsAny(f.Why[len(f.Why)-1:], ".?")) ||
			f.Blocks != (Blocks(f.Kind) && f.Decision == nil) || strings.Contains(f.Title+f.Why, "  ") ||
			strings.Contains(strings.ToLower(f.Title+" "+f.Why), "simply") || strings.Contains(f.Title+f.Why, "!")
		if !noButtons[f.Code] && f.Code != "L02" && len(f.Buttons) == 0 {
			bad = true
		}
		if noButtons[f.Code] && len(f.Buttons) != 0 {
			bad = true
		}
		for _, b := range f.Buttons {
			if b.ID == "" || b.Label == "" {
				bad = true
			}
		}
		if len(f.Buttons) > 0 && f.Buttons[0].Target != nil && (f.Target == nil || *f.Target != *f.Buttons[0].Target) {
			bad = true
		}
		if bad {
			t.Errorf("badly formed finding %+v", f)
		}
	}
}

// button returns a finding's button with an id (nil when absent).
func button(f *engine.Finding, id string) *engine.FindingButton {
	for i := range f.Buttons {
		if f.Buttons[i].ID == id {
			return &f.Buttons[i]
		}
	}
	return nil
}

// codesOf lists the codes of a result's findings, in order.
func codesOf(res *engine.YearResult) string {
	var cs []string
	for _, f := range res.Findings {
		cs = append(cs, f.ID)
	}
	return strings.Join(cs, " ")
}

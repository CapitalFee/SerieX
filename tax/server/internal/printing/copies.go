package printing

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"

	"seriextax/internal/apperr"
	"seriextax/internal/engine"
	"seriextax/internal/model"
	"seriextax/internal/store"
	"seriextax/internal/workpaper"
)

// The saved-copies log (final-ux 9.6) is the year's print section, history:
// every PDF saved, with its date, kind, plan, totals and pages. A copy is out
// of date when the return (or its plan) changed after it was saved: its
// totals no longer match, or a document, a Details topic or the people
// changed since.

// maxHistory is the most rows the log keeps (the model's limit); the oldest go.
const maxHistory = 500

// updatePrint changes the year's print section with fn, which returns false
// when nothing changed. A save that lost a race with another window is tried
// again on the newer section.
func updatePrint(ctx context.Context, h *store.Household, year int, fn func(pr *model.Print) bool) error {
	for attempt := 0; ; attempt++ {
		sec, err := h.Section(ctx, year, model.SectionPrint)
		if err != nil {
			return err
		}
		var pr model.Print
		if len(sec.Data) > 0 && string(sec.Data) != "null" {
			if err := json.Unmarshal(sec.Data, &pr); err != nil {
				return apperr.Conflict("The saved printing choices of %d could not be read. Restore a backup, or open Print and file and save again.", year)
			}
		}
		if !fn(&pr) {
			return nil
		}
		fillLists(&pr)
		data, err := json.Marshal(pr)
		if err != nil {
			return err
		}
		_, err = h.PutSection(ctx, year, model.SectionPrint, sec.Rev, data)
		if ae := apperr.As(err); ae != nil && ae.Code == apperr.CodeConflict && ae.Field == "rev" && attempt < 4 {
			continue
		}
		return err
	}
}

// fillLists writes empty lists instead of null, as the screens save them.
func fillLists(pr *model.Print) {
	if pr.History == nil {
		pr.History = []model.PrintRecord{}
	}
	if pr.Reopened == nil {
		pr.Reopened = []model.Reopening{}
	}
}

// logCopy adds a row to the saved-copies log.
func logCopy(ctx context.Context, h *store.Household, year int, rec model.PrintRecord) error {
	return updatePrint(ctx, h, year, func(pr *model.Print) bool {
		pr.History = append(pr.History, rec)
		if n := len(pr.History); n > maxHistory {
			pr.History = append([]model.PrintRecord(nil), pr.History[n-maxHistory:]...)
		}
		return true
	})
}

// record is the log row of a saved file.
func (j *job) record(f *File, now time.Time) model.PrintRecord {
	t := j.run.Result.Totals
	rec := model.PrintRecord{At: store.FormatTime(now), Copy: f.Copy, FileName: f.Name, Pages: f.Pages,
		TotalTax: model.Cents(t.TotalTax * 100), Refund: model.Cents(t.Overpaid * 100), Owed: model.Cents(t.Owed * 100)}
	if j.plan != nil && j.plan.ID > 0 {
		rec.ScenarioID = strconv.FormatInt(j.plan.ID, 10)
	}
	return rec
}

// totals is what a saved copy shows of a return: total tax, refund (line 34)
// and amount owed (line 37), in whole dollars.
type totals struct{ tax, refund, owed int64 }

func totalsOf(t engine.Totals) totals { return totals{t.TotalTax, t.Overpaid, t.Owed} }

func totalsOfRecord(r model.PrintRecord) totals {
	return totals{dollarsOf(int64(r.TotalTax)), dollarsOf(int64(r.Refund)), dollarsOf(int64(r.Owed))}
}

// moved says how the bottom line moved: "Line 34 went from $1,668 to $1,712".
func (j *job) moved(was, now totals) (string, []engine.ChangeRow) {
	var rows []engine.ChangeRow
	row := func(id, label, line string, a, b int64) {
		if a != b {
			rows = append(rows, engine.ChangeRow{ID: id, Label: label, Line: "f1040:" + line, Last: a, This: b, Change: b - a})
		}
	}
	tk := j.totalTaxKey()
	row("totalTax", "Total tax", tk, was.tax, now.tax)
	row("refund", "Amount overpaid (your refund)", "34", was.refund, now.refund)
	row("owed", "Amount you owe", "37", was.owed, now.owed)
	var words string
	switch {
	case was.refund > 0 && now.refund > 0 && was.refund != now.refund:
		words = fmt.Sprintf("Line 34 went from %s to %s", money(was.refund), money(now.refund))
	case was.owed > 0 && now.owed > 0 && was.owed != now.owed:
		words = fmt.Sprintf("Line 37 went from %s to %s", money(was.owed), money(now.owed))
	case was.refund > 0 && now.owed > 0:
		words = fmt.Sprintf("The refund of %s became %s to pay (line 37)", money(was.refund), money(now.owed))
	case was.owed > 0 && now.refund > 0:
		words = fmt.Sprintf("The %s to pay became a refund of %s (line 34)", money(was.owed), money(now.refund))
	case was.refund != now.refund || was.owed != now.owed:
		words = "The refund or amount owed changed"
	case was.tax != now.tax:
		words = fmt.Sprintf("Total tax went from %s to %s", money(was.tax), money(now.tax))
	}
	return words, rows
}

// change is something the household changed after a copy was saved.
type change struct {
	at    time.Time
	words string // "Maria's W-2 was corrected"
}

// changesSince lists the documents, Details topics and people changed after
// t: what can change a printed return. Plan copies also count their plan and
// the planning details.
func (j *job) changesSince(t time.Time, planID string) []change {
	var out []change
	b, err := j.h.Bundle(j.ctx, j.year)
	if err != nil {
		return nil
	}
	after := func(s string) (time.Time, bool) {
		u, err := time.Parse(time.RFC3339, s)
		return u, err == nil && u.After(t)
	}
	if ppl, err := j.h.Section(j.ctx, 0, model.SectionPeople); err == nil {
		if u, ok := after(ppl.UpdatedAt); ok {
			out = append(out, change{u, "People and dependents changed"})
		}
	}
	titles := map[string]string{}
	for _, si := range model.Catalog().Sections {
		titles[si.Name] = si.Title
	}
	for name, sec := range b.Sections {
		switch name {
		case model.SectionPrint, model.SectionReview:
			continue
		case model.SectionPlanning:
			if planID == "" {
				continue
			}
		}
		if u, ok := after(sec.UpdatedAt); ok {
			out = append(out, change{u, "Details: " + nameOr(titles[name], name) + " changed"})
		}
	}
	for _, d := range b.Documents {
		if u, ok := after(d.CreatedAt); ok {
			out = append(out, change{u, j.docName(d) + " was added"})
			continue
		}
		if u, ok := after(d.UpdatedAt); ok {
			verb := " changed"
			if corrected(d) {
				verb = " was corrected"
			}
			out = append(out, change{u, j.docName(d) + verb})
		}
	}
	if planID != "" {
		for _, s := range b.Scenarios {
			if strconv.FormatInt(s.ID, 10) == planID {
				if u, ok := after(s.UpdatedAt); ok {
					out = append(out, change{u, "The plan " + s.Name + " changed"})
				}
			}
		}
	}
	return out
}

// docName names a document in a sentence: "Maria's W-2", "the 1098 from
// Harbor Bank".
func (j *job) docName(d store.Document) string {
	form := d.Kind
	for _, k := range model.Catalog().Kinds {
		if k.Kind == d.Kind {
			form = strings.TrimPrefix(k.Form, "Form ")
		}
	}
	switch d.Owner {
	case model.PersonTaxpayer, model.PersonSpouse:
		return possessive(upperFirst(j.hh.first(d.Owner))) + " " + form
	}
	if l := strings.TrimSpace(d.Label); l != "" {
		return "The " + l
	}
	return "A " + form
}

// corrected reports a document marked CORRECTED.
func corrected(d store.Document) bool {
	var issuer struct {
		Corrected bool `json:"corrected"`
	}
	return json.Unmarshal(d.Data, &issuer) == nil && issuer.Corrected
}

// changeWords sums up the changes: the one change, or how many.
func changeWords(cs []change) string {
	switch len(cs) {
	case 0:
		return ""
	case 1:
		return cs[0].words
	}
	return fmt.Sprintf("%d changes since: %s, and more", len(cs), lowerFirst(cs[0].words))
}

// Copies returns the saved-copies log, newest first, each marked out of date
// when the return or its plan changed since.
func (p *Printer) Copies(ctx context.Context, h *store.Household, year int) ([]engine.SavedCopy, error) {
	j, err := p.newJob(ctx, h, year, WhatReturn, 0)
	if err != nil {
		return nil, err
	}
	return j.copies(), nil
}

func (j *job) copies() []engine.SavedCopy {
	hist := j.print().History
	out := make([]engine.SavedCopy, 0, len(hist))
	plans := map[string]*engine.Run{}
	planName := map[string]string{}
	if b, err := j.h.Bundle(j.ctx, j.year); err == nil {
		for _, s := range b.Scenarios {
			planName[strconv.FormatInt(s.ID, 10)] = s.Name
		}
	}
	for i := len(hist) - 1; i >= 0; i-- {
		r := hist[i]
		c := engine.SavedCopy{At: r.At, Copy: r.Copy, FileName: r.FileName, Pages: r.Pages,
			TotalTax: dollarsOf(int64(r.TotalTax)), Refund: dollarsOf(int64(r.Refund)), Owed: dollarsOf(int64(r.Owed))}
		at, err := time.Parse(time.RFC3339, r.At)
		if err != nil {
			out = append(out, c)
			continue
		}
		now := totalsOf(j.base.Result.Totals)
		if r.ScenarioID != "" {
			c.Plan = planName[r.ScenarioID]
			run, ok := plans[r.ScenarioID]
			if !ok {
				run = j.planRun(r.ScenarioID)
				plans[r.ScenarioID] = run
			}
			switch {
			case c.Plan == "":
				c.OutOfDate, c.Reason = true, "The plan was deleted."
				out = append(out, c)
				continue
			case run == nil:
				// the plan can't be figured in this version: nothing to compare
				out = append(out, c)
				continue
			}
			now = totalsOf(run.Result.Totals)
		}
		words, _ := j.moved(totalsOfRecord(r), now)
		cs := j.changesSince(at, r.ScenarioID)
		switch {
		case words != "" && len(cs) > 0:
			c.OutOfDate, c.Reason = true, words+" ("+lowerFirst(changeWords(cs))+")."
		case words != "":
			c.OutOfDate, c.Reason = true, words+"."
		case len(cs) > 0:
			c.OutOfDate, c.Reason = true, changeWords(cs)+" after this copy was saved."
		}
		out = append(out, c)
	}
	return out
}

// planRun figures a saved plan for the log (nil when it can't be figured).
func (j *job) planRun(id string) *engine.Run {
	n, err := strconv.ParseInt(id, 10, 64)
	if err != nil {
		return nil
	}
	run, err := j.p.eng.Prepare(j.ctx, j.h, j.year, &engine.PlanRequest{Scenario: n})
	if err != nil {
		return nil
	}
	return run
}

// changedSince says the return changed after its last final copy (final-ux
// 3.8): "Your return changed after you saved the final copy on Apr 2, 2027.
// Line 34 went from $1,668 to $1,712 (Maria's W-2 was corrected)."
func (j *job) changedSince() *engine.ChangedSince {
	hist := j.print().History
	for i := len(hist) - 1; i >= 0; i-- {
		r := hist[i]
		if r.Copy != CopyFinal || r.ScenarioID != "" {
			continue
		}
		at, err := time.Parse(time.RFC3339, r.At)
		if err != nil {
			return nil
		}
		words, rows := j.moved(totalsOfRecord(r), totalsOf(j.base.Result.Totals))
		cs := j.changesSince(at, "")
		if words == "" && len(cs) == 0 {
			return nil
		}
		w := fmt.Sprintf("Your return changed after you saved the final copy on %s.", dateWords(at.In(time.Local)))
		switch {
		case words != "" && len(cs) > 0:
			w += " " + words + " (" + lowerFirst(changeWords(cs)) + ")."
		case words != "":
			w += " " + words + "."
		default:
			w += " " + changeWords(cs) + "; the totals are the same. Save a new final copy so the pages match your return."
		}
		if rows == nil {
			rows = []engine.ChangeRow{}
		}
		return &engine.ChangedSince{Saved: r.At, Words: w, Lines: rows}
	}
	return nil
}

// stepWords are the Print and file step's words in the step bar: "Draft saved
// Nov 1", "Final saved Apr 2", "Filed Apr 10".
func (j *job) stepWords() string {
	pr := j.print()
	if pr.Filed != nil && pr.Filed.Date != "" {
		return "Filed " + shortDateWords(day(pr.Filed.Date))
	}
	for i := len(pr.History) - 1; i >= 0; i-- {
		r := pr.History[i]
		at, err := time.Parse(time.RFC3339, r.At)
		if err != nil || r.ScenarioID != "" {
			continue
		}
		switch r.Copy {
		case CopyFinal:
			return "Final saved " + shortDateWords(at.In(time.Local))
		case CopyDraft:
			return "Draft saved " + shortDateWords(at.In(time.Local))
		}
	}
	return ""
}

// documentsOf lists the year's documents as the workpaper decoded them.
func (j *job) documentsOf(kind string) []workpaper.Document {
	var out []workpaper.Document
	for _, d := range j.base.Data.Documents {
		if d.Kind == kind {
			out = append(out, d)
		}
	}
	return out
}

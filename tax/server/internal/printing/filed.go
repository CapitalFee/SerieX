package printing

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"seriextax/internal/apperr"
	"seriextax/internal/calc"
	"seriextax/internal/engine"
	"seriextax/internal/forms"
	"seriextax/internal/model"
	"seriextax/internal/store"
)

// Mark as filed and Reopen (D7, final-ux 3.8 and 9.6).
//
// Marking a year as filed keeps every amount of the return as filed in the
// print section (Filed.Lines, "f1040.34" -> cents of whole dollars; a later
// copy of a form is "f8949-1.p1.row3.h", a person's form "f8889-spouse.13"),
// and the year becomes read-only: the year's status is "filed" and the engine
// shows "Refund $1,668 · Filed Apr 10, 2027".
//
// Reopening asks why. SerieX keeps what was filed (Filed.Lines, the method and
// the note) and shows the corrected figures next to it; the filing date moves
// into Filed.Lines under the key "filedOn" (YYYYMMDD) and Filed.Date is
// cleared, so the year is no longer filed (the engine and the screens read the
// date) and can be changed again. Marking it as filed again replaces the
// record.

// Year statuses this package sets (store.Year.Status).
const (
	StatusFiled    = "filed"
	StatusReopened = "reopened"
)

// filedOnKey keeps the filing date of a reopened year in Filed.Lines.
const filedOnKey = "filedOn"

// maxFiledLines is the model's limit on Filed.Lines.
const maxFiledLines = 5000

// filedKey is the key of a line in Filed.Lines: "f1040.34", "f8949-1.p1.row3.h",
// "f8889-spouse.13".
func filedKey(f *calc.Form, key string) string {
	id := f.ID
	if f.Copy > 0 {
		id += "-" + strconv.Itoa(f.Copy)
	}
	if f.Owner != "" {
		id += "-" + f.Owner
	}
	return id + "." + key
}

// snapshot is every amount of the return's attached forms, as filed.
func (j *job) snapshot() map[string]model.Cents {
	out := map[string]model.Cents{}
	attached, _ := j.forms()
	for _, f := range attached {
		for k, v := range f.Lines {
			if strings.HasPrefix(k, "ws.") {
				continue
			}
			out[filedKey(f, k)] = model.Cents(v * 100)
		}
	}
	// A return with a thousand sales keeps Form 8949's totals and the rest of
	// the return, not each sale's row (the corrected figures compare lines).
	if len(out) > maxFiledLines-1 {
		for k := range out {
			if strings.HasPrefix(k, "f8949") && strings.Contains(k, ".row") {
				delete(out, k)
			}
		}
	}
	if len(out) > maxFiledLines-1 {
		keys := make([]string, 0, len(out))
		for k := range out {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys[maxFiledLines-1:] {
			delete(out, k)
		}
	}
	return out
}

// MarkFiled records that the return was filed (D7) and makes the year
// read-only.
func (p *Printer) MarkFiled(ctx context.Context, h *store.Household, year int, req engine.FiledRequest) (*store.Year, error) {
	j, err := p.newJob(ctx, h, year, WhatReturn, 0)
	if err != nil {
		return nil, err
	}
	switch {
	case j.planningYear():
		return nil, apperr.Conflict("%d is a planning year: there is no return to mark as filed.", year)
	case j.priorYear():
		return nil, apperr.Conflict("%d holds only last year's numbers, filed elsewhere.", year)
	}
	if pr := j.print(); pr.Filed != nil && pr.Filed.Date != "" {
		return nil, apperr.Conflict("The %d return is already marked as filed on %s. Reopen it first to change it.", year, dateWords(day(pr.Filed.Date)))
	}
	d, err := time.ParseInLocation(time.DateOnly, strings.TrimSpace(req.Date), time.Local)
	switch {
	case strings.TrimSpace(req.Date) == "":
		return nil, apperr.Validation("date", "Say when you filed.")
	case err != nil:
		return nil, apperr.Validation("date", "Type the date you filed, such as 2027-04-10.")
	case dayOf(d).After(dayOf(j.p.eng.Now())):
		return nil, apperr.Validation("date", "The date you filed can't be after today.")
	case d.Year() <= year:
		return nil, apperr.Validation("date", "A %d return can be filed from Jan 1, %d.", year, year+1)
	}
	switch req.Method {
	case "mail", "service", "other":
	case "":
		return nil, apperr.Validation("method", "Say how you filed.")
	default:
		return nil, apperr.Validation("method", "Choose how you filed: by mail, through a filing service or a tax professional, or another way.")
	}
	note := strings.TrimSpace(req.Note)
	if utf8.RuneCountInString(note) > 200 || strings.ContainsAny(note, "\r\n\x00") {
		return nil, apperr.Validation("note", "Keep the note to one line of 200 characters at most.")
	}
	lines := j.snapshot()
	err = updatePrint(ctx, h, year, func(pr *model.Print) bool {
		pr.Filed = &model.Filed{Date: d.Format(time.DateOnly), Method: req.Method, Note: note, Lines: lines}
		return true
	})
	if err != nil {
		return nil, err
	}
	status := StatusFiled
	y, err := h.UpdateYear(ctx, year, nil, &status)
	if err != nil {
		return nil, err
	}
	return &y, nil
}

// Reopen opens a filed year again, keeping what was filed (D7).
func (p *Printer) Reopen(ctx context.Context, h *store.Household, year int, req engine.ReopenRequest) (*store.Year, error) {
	j, err := p.newJob(ctx, h, year, WhatReturn, 0)
	if err != nil {
		return nil, err
	}
	pr := j.print()
	if pr.Filed == nil || pr.Filed.Date == "" {
		return nil, apperr.Conflict("The %d return isn't marked as filed, so there is nothing to reopen.", year)
	}
	reason := strings.TrimSpace(req.Reason)
	switch {
	case reason == "":
		return nil, apperr.Validation("reason", "Say why you reopen the return, for example \"Maria got a corrected W-2\".")
	case utf8.RuneCountInString(reason) > 200 || strings.ContainsAny(reason, "\r\n\x00"):
		return nil, apperr.Validation("reason", "Keep the reason to one line of 200 characters at most.")
	}
	now := time.Now() // a real time, like the store's own
	err = updatePrint(ctx, h, year, func(pr *model.Print) bool {
		if pr.Filed == nil || pr.Filed.Date == "" {
			return false
		}
		f := *pr.Filed
		lines := make(map[string]model.Cents, len(f.Lines)+1)
		for k, v := range f.Lines {
			lines[k] = v
		}
		if d := day(f.Date); !d.IsZero() {
			lines[filedOnKey] = model.Cents(d.Year()*10000 + int(d.Month())*100 + d.Day())
		}
		f.Lines, f.Date = lines, ""
		pr.Filed = &f
		pr.Reopened = append(pr.Reopened, model.Reopening{At: store.FormatTime(now), Reason: reason})
		return true
	})
	if err != nil {
		return nil, err
	}
	status := StatusReopened
	y, err := h.UpdateYear(ctx, year, nil, &status)
	if err != nil {
		return nil, err
	}
	return &y, nil
}

// reopenWords is what Reopen says (final-ux 3.8).
const reopenWords = "If you already filed, a change needs an amended return (Form 1040-X), which SerieX can't make yet. " +
	"SerieX keeps what you filed and shows the corrected figures next to it."

// filedOn is the filing date of a reopened year.
func filedOn(f *model.Filed) string {
	if f == nil {
		return ""
	}
	if f.Date != "" {
		return f.Date
	}
	v := int(f.Lines[filedOnKey])
	if v < 19000101 {
		return ""
	}
	return fmt.Sprintf("%04d-%02d-%02d", v/10000, v/100%100, v%100)
}

// reopened describes a reopened year with each line that changed since it
// was filed; nil when the year was never filed or is filed now.
func (j *job) reopened() *engine.Reopened {
	pr := j.print()
	if pr.Filed == nil || pr.Filed.Date != "" || len(pr.Reopened) == 0 {
		return nil
	}
	last := pr.Reopened[len(pr.Reopened)-1]
	return &engine.Reopened{Filed: filedOn(pr.Filed), Method: pr.Filed.Method, At: last.At, Reason: last.Reason,
		Words: reopenWords, Lines: j.corrections(pr.Filed)}
}

// corrections lists each line whose amount differs from the return as filed,
// in the return's order: as filed (Last), corrected (This) and the change.
func (j *job) corrections(f *model.Filed) []engine.ChangeRow {
	out := []engine.ChangeRow{}
	now := map[string]int64{}
	labels := map[string]string{}
	refs := map[string]string{}
	var order []string
	attached, _ := j.forms()
	for _, cf := range attached {
		v := j.view(cf)
		keys := make([]string, 0, len(cf.Lines))
		if v != nil {
			for _, ln := range v.Lines {
				keys = append(keys, ln.Key)
				labels[filedKey(cf, ln.Key)] = lineLabel(cf.ID, ln)
				refs[filedKey(cf, ln.Key)] = ln.Ref
			}
		}
		for k := range cf.Lines {
			if !strings.HasPrefix(k, "ws.") && !contains(keys, k) {
				keys = append(keys, k)
			}
		}
		for _, k := range keys {
			fk := filedKey(cf, k)
			if _, seen := now[fk]; !seen {
				order = append(order, fk)
			}
			now[fk] = cf.Lines[k]
		}
	}
	// lines the filed return had that are gone now come after, in key order
	var gone []string
	for k := range f.Lines {
		if _, ok := now[k]; !ok && k != filedOnKey && strings.Contains(k, ".") {
			gone = append(gone, k)
		}
	}
	sort.Strings(gone)
	for _, k := range append(order, gone...) {
		was := dollarsOf(int64(f.Lines[k]))
		is := now[k]
		if was == is {
			continue
		}
		label := labels[k]
		if label == "" {
			label = filedLabel(k)
		}
		ref := refs[k]
		if ref == "" {
			ref = strings.Replace(k, ".", ":", 1)
		}
		out = append(out, engine.ChangeRow{ID: k, Label: label, Line: ref, Last: was, This: is, Change: is - was})
	}
	return out
}

// lineLabel names a line for the corrected figures: "Form 1040 line 34:
// Amount overpaid".
func lineLabel(form string, ln engine.Line) string {
	what := ln.Label
	if what == "" {
		what = ln.Printed
	}
	num := ln.Number
	if num == "" {
		num = ln.Key
	}
	return fmt.Sprintf("%s line %s: %s", tabName(form), num, what)
}

// filedLabel names a line known only by its Filed.Lines key.
func filedLabel(k string) string {
	form, key, _ := strings.Cut(k, ".")
	id := form
	if i := strings.Index(form, "-"); i > 0 {
		id = form[:i]
	}
	if _, ok := forms.Info(id); ok {
		return tabName(id) + " line " + key
	}
	return k
}

// untickRemember unticks "Remember these on this computer" in every year of a
// household whose numbers were forgotten.
func untickRemember(h *store.Household) error {
	ctx := context.Background()
	years, err := h.Years(ctx)
	if err != nil {
		return err
	}
	for _, y := range years {
		if err := updatePrint(ctx, h, y.Year, func(pr *model.Print) bool {
			if !pr.RememberIdentity {
				return false
			}
			pr.RememberIdentity = false
			return true
		}); err != nil {
			return err
		}
	}
	return nil
}

// FiledYear reports whether a tax year is marked as filed, and since when: a
// filed year is read-only until it is reopened. The household's write routes
// call it through the API's refuseFiled guard.
func FiledYear(ctx context.Context, h *store.Household, year int) (string, error) {
	sec, err := h.Section(ctx, year, model.SectionPrint)
	if err != nil {
		if ae := apperr.As(err); ae != nil && ae.Code == apperr.CodeNotFound {
			return "", nil
		}
		return "", err
	}
	if len(sec.Data) == 0 || string(sec.Data) == "null" {
		return "", nil
	}
	var pr struct {
		Filed *struct {
			Date string `json:"date"`
		} `json:"filed"`
	}
	if err := json.Unmarshal(sec.Data, &pr); err != nil || pr.Filed == nil {
		return "", nil
	}
	return pr.Filed.Date, nil
}

// RefuseFiled is the read-only rule of a filed year (final-ux 3.8): a change
// to its documents or its Details is refused with a plain message until the
// year is reopened. Plans, finding decisions and the planning details stay
// open: they never change the return.
func RefuseFiled(ctx context.Context, h *store.Household, year int, section string) error {
	switch section {
	case model.SectionPlanning, model.SectionReview:
		return nil
	}
	date, err := FiledYear(ctx, h, year)
	if err != nil || date == "" {
		return err
	}
	return apperr.Conflict("The %d return was filed on %s, so it is read-only. Reopen it in Print and file to change it.", year, dateWords(day(date)))
}

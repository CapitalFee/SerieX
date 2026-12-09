package printing

import (
	"context"
	"fmt"
	"strings"
	"time"

	"seriextax/internal/engine"
	"seriextax/internal/filing"
	"seriextax/internal/forms"
	"seriextax/internal/model"
	"seriextax/internal/store"
)

// Package is the Print and file step (final-ux 3.8): what can print, in what
// order and why, the checks before a final copy, the files with their names
// and pages, the saved copies, the due dates, the vouchers, the identity
// numbers the forms print, and the filed or reopened state.
//
// what is "return" (default), "plan" (with planID) or "extension".
func (p *Printer) Package(ctx context.Context, h *store.Household, year int, what string, planID int64) (*engine.PrintPackage, error) {
	j, err := p.newJob(ctx, h, year, what, planID)
	if err != nil {
		return nil, err
	}
	pk := &engine.PrintPackage{What: j.what, Plan: j.plan, Forms: []engine.PackageForm{}, Checks: []engine.PrintCheck{},
		Files: []engine.PrintFile{}, Copies: j.copies(), Planning: j.planningYear(), Notice: noEfile,
		StepWords: j.stepWords(), Dates: j.dates(), Identity: []engine.IdentityAsk{}}
	pr := j.print()
	if pr.Filed != nil && pr.Filed.Date != "" {
		f := *pr.Filed
		f.Lines = map[string]model.Cents{} // the snapshot stays on the server: corrected figures come from it
		pk.Filed = &f
	}
	switch {
	case j.priorYear():
		pk.Message = fmt.Sprintf("%d holds only last year's numbers, filed elsewhere, so there is nothing to print.", year)
		return pk, nil
	case j.planningYear():
		pk.Message = fmt.Sprintf("%d is a planning year. Return forms print for 2025 and 2026.", year)
		for _, id := range []string{FileIRS, FileYours, FilePayments} {
			pk.Files = append(pk.Files, engine.PrintFile{ID: id, Title: fileTitle(id), Needed: false, Identity: id != FilePayments,
				Words: pk.Message})
		}
		pk.Files = append(pk.Files, j.reportRow())
		return pk, nil
	}
	if len(j.base.Data.Documents) == 0 && j.base.Result.Totals.TotalIncome == 0 && j.what == WhatReturn {
		pk.Message = "Add documents first."
	}
	pk.Forms = j.packageForms()
	pk.Checks = j.checks()
	failed := 0
	for _, c := range pk.Checks {
		if !c.OK {
			failed++
		}
	}
	pk.ToDo = failed
	pk.FinalReady = failed == 0 && j.what != WhatPlan
	rec, _ := p.remembered(h.ID)
	if j.what != WhatPlan {
		pk.Identity = j.asks(rec)
	}
	files, err := j.fileRows(pk.FinalReady)
	if err != nil {
		return nil, err
	}
	pk.Files = files
	if j.what == WhatReturn {
		pk.Changed = j.changedSince()
		pk.Vouchers = j.voucherInfo()
		pk.Reopened = j.reopened()
	}
	return pk, nil
}

// fileTitle is a file's title in the step (final-ux 9.3).
func fileTitle(id string) string {
	switch id {
	case FileIRS:
		return "Mail to the IRS"
	case FileYours:
		return "Your copy"
	case FilePayments:
		return "Payments"
	case FileReport:
		return "Planning report"
	case FileExtension:
		return "More time to file (Form 4868)"
	case FileCorrected:
		return "Corrected figures"
	}
	return id
}

// packageForms lists the forms of the return in the IRS order, with why each
// is included (final-ux 9.1). Every form the return needs is required.
func (j *job) packageForms() []engine.PackageForm {
	out := []engine.PackageForm{}
	attached, _ := j.forms()
	index := map[string]int{}
	for _, f := range attached {
		in := j.instance(f, nil)
		rev, _ := j.revision(f.ID)
		pages := 1
		if rev != nil {
			pages = len(pagesFor(in, rev))
		}
		if i, ok := index[f.ID]; ok {
			out[i].Copies++
			out[i].Pages += pages
			continue
		}
		info, _ := forms.Info(f.ID)
		pf := engine.PackageForm{ID: f.ID, Title: info.Title, Sequence: info.Sequence, Copies: 1, Pages: pages, Required: true,
			Draft: rev != nil && rev.Draft(), StandIn: rev == nil}
		if v := j.view(f); v != nil {
			pf.Why = v.Why
		}
		index[f.ID] = len(out)
		out = append(out, pf)
	}
	return out
}

// pagesFor are the pages of a form instance to print: its usual pages, but a
// Form 8949 copy prints only the parts that hold sales (short-term sales are
// on page 1, long-term on page 2).
func pagesFor(in forms.Instance, rev *forms.Revision) []int {
	if len(in.Pages) > 0 {
		return in.Pages
	}
	if in.Form != "f8949" {
		return rev.PrintPages
	}
	used := map[int]bool{}
	mark := func(key string) {
		if f, ok := rev.Field(key); ok && (strings.HasPrefix(key, "p1.") || strings.HasPrefix(key, "p2.")) {
			used[f.Page] = true
		}
	}
	for k := range in.Lines {
		mark(k)
	}
	for k, v := range in.Text {
		if v != "" && k != "p2.name" && k != "p2.ssn" {
			mark(k)
		}
	}
	for k, on := range in.Checks {
		if on {
			mark(k)
		}
	}
	var out []int
	for _, p := range rev.PrintPages {
		if used[p] {
			out = append(out, p)
		}
	}
	if len(out) == 0 {
		return rev.PrintPages
	}
	return out
}

// dates are the due dates the step shows: filing, the extension's date, the
// date for people abroad, and this year's estimated payments still ahead.
func (j *job) dates() []engine.DueDate {
	out := []engine.DueDate{}
	dd, err := filing.Dates(j.year)
	if err != nil {
		return out
	}
	add := func(d filing.Due) {
		out = append(out, engine.DueDate{Kind: d.Kind, Label: d.Label, Date: d.Date.Format(time.DateOnly), Status: string(d.Status), Words: j.dueWords(d)})
	}
	for _, d := range dd.Estimates {
		if daysLeft(j.today, d.Date.Time) >= 0 {
			add(d)
		}
	}
	add(dd.File)
	add(dd.Abroad)
	add(dd.Extended)
	return out
}

// fileRows are the files of the step (final-ux 9.3), each with its pages,
// contents and the name it is saved under.
func (j *job) fileRows(finalReady bool) ([]engine.PrintFile, error) {
	copy := CopyDraft
	if finalReady {
		copy = CopyFinal
	}
	name := func(file, copy string) string { return fileName(j.hh.name, j.year, file, copy, j.planName(), j.today) }
	switch j.what {
	case WhatPlan:
		forms, err := j.irsPages(nil)
		if err != nil {
			return nil, err
		}
		return []engine.PrintFile{
			{ID: FileIRS, Title: "Forms with this plan (practice copy)", Pages: forms, Needed: true, FileName: name(FileIRS, CopyPlan),
				Contents: "The forms as they would be with the plan " + j.planName() + ", marked \"" + planStamp(j.planName()) + "\" on every page."},
			j.reportRow(),
		}, nil
	case WhatExtension:
		f, err := j.extension()
		if err != nil {
			return nil, err
		}
		return []engine.PrintFile{{ID: FileExtension, Title: fileTitle(FileExtension), Pages: 1, Needed: true, Identity: true,
			FileName: name(FileExtension, copy), Contents: "Form 4868, page 1: the application for more time to file.", Words: j.extensionWords(f)}}, nil
	}
	n := j.draftNumbers()
	irs, err := j.irsPages(n)
	if err != nil {
		return nil, err
	}
	attached, _ := j.forms()
	var order []string
	for _, f := range attached {
		if w := formWithSequence(f.ID); !contains(order, w) {
			order = append(order, w)
		}
	}
	contents := "Only the forms, in the IRS order: " + strings.Join(order, " · ")
	if sts := j.statements(n); len(sts) > 0 {
		contents += fmt.Sprintf(" · then %s", plural(len(sts), "statement", "statements"))
	}
	yours, err := j.yoursPages(n, irs)
	if err != nil {
		return nil, err
	}
	pm, err := j.payments(n, nil)
	if err != nil {
		return nil, err
	}
	rows := []engine.PrintFile{
		{ID: FileIRS, Title: fileTitle(FileIRS), Pages: irs, Contents: contents, FileName: name(FileIRS, copy), Needed: true, Identity: true},
		{ID: FileYours, Title: fileTitle(FileYours), Pages: yours, Needed: true, Identity: true, FileName: name(FileYours, copy),
			Contents: "How to sign, attach and mail; the same forms marked \"Your copy · don't mail\"; the worksheets; the summary of every amount with its source."},
		{ID: FilePayments, Title: fileTitle(FilePayments), Pages: pm.pages(j.year), Needed: pm.needed(), Identity: true, FileName: name(FilePayments, copy),
			Contents: "Form 1040-V when you owe; the Form 1040-ES vouchers still ahead.", Words: strings.Join(pm.words, " ")},
		j.reportRow(),
	}
	if r := j.reopened(); r != nil {
		rows = append(rows, engine.PrintFile{ID: FileCorrected, Title: fileTitle(FileCorrected), Pages: 1, Needed: true,
			FileName: name(FileCorrected, CopyFinal), Contents: "Each line that changed since you filed: as filed, corrected, and the change.",
			Words: fmt.Sprintf("%s changed since you filed.", upperFirst(plural(len(r.Lines), "line", "lines")))})
	}
	return rows, nil
}

// reportRow is the planning report's file (track B9b makes it).
func (j *job) reportRow() engine.PrintFile {
	plan, name := j.chosenPlan()
	row := engine.PrintFile{ID: FileReport, Title: fileTitle(FileReport), Needed: plan > 0, Contents: "What to do and when, each step explained, and what the plan leaves out."}
	if plan > 0 {
		row.Title = "Planning report · " + name
		row.FileName = reportFileName(j.hh.name, j.year, name)
	} else {
		row.Words = "Choose a plan first: the report follows your chosen plan."
	}
	return row
}

// chosenPlan is the household's chosen plan of the year (or the plan printed).
func (j *job) chosenPlan() (int64, string) {
	if j.plan != nil && j.plan.ID > 0 {
		return j.plan.ID, j.plan.Name
	}
	b, err := j.h.Bundle(j.ctx, j.year)
	if err != nil {
		return 0, ""
	}
	chosen := j.base.Data.Sections.Planning.ChosenPlan
	for _, s := range b.Scenarios {
		if fmt.Sprint(s.ID) == chosen {
			return s.ID, s.Name
		}
	}
	return 0, ""
}

// draftNumbers are the numbers a draft prints: the last 4 digits of the
// remembered ones.
func (j *job) draftNumbers() *numbers {
	rec, _ := j.p.remembered(j.h.ID)
	return fromRecord(rec, true)
}

// irsPages counts the pages of the IRS file: the forms (a stand-in page for a
// form the IRS hasn't posted) and the statements.
func (j *job) irsPages(n *numbers) (int, error) {
	attached, _ := j.forms()
	pages := 0
	for _, f := range attached {
		rev, _ := j.revision(f.ID)
		if rev == nil {
			pages++
			continue
		}
		pages += len(pagesFor(j.instance(f, nil), rev))
	}
	if sts := j.statements(n); len(sts) > 0 {
		res, err := j.statementsDoc(sts, n, j.pageOptions(CopyDraft, "", ""))
		if err != nil {
			return 0, err
		}
		pages += res.Pages
	}
	return pages, nil
}

// yoursPages counts the pages of Your copy: Read me first, the IRS file, the
// worksheets and the summary of every amount.
func (j *job) yoursPages(n *numbers, irs int) (int, error) {
	o := j.pageOptions(CopyDraft, "", "")
	total := irs
	readme, err := j.readMeDoc(CopyDraft, n, len(j.statements(n)) > 0, yoursContents(1, irs, 1, 1, true, true), o)
	if err != nil {
		return 0, err
	}
	total += readme.Pages
	if ws, err := j.worksheetsDoc(o); err != nil {
		return 0, err
	} else if ws != nil {
		total += ws.Pages
	}
	sum, err := j.summaryDoc(o)
	if err != nil {
		return 0, err
	}
	return total + sum.Pages, nil
}

// yoursContents is the "In this file" list of Read me first.
func yoursContents(readme, irs, worksheets, summary int, hasWorksheets, hasStatements bool) []string {
	span := func(from, n int) string {
		if n <= 1 {
			return fmt.Sprintf("Page %d", from)
		}
		return fmt.Sprintf("Pages %d to %d", from, from+n-1)
	}
	at := 1
	out := []string{span(at, readme) + ": this page."}
	at += readme
	forms := span(at, irs) + ": the forms you mail, in the same order, each marked \"Your copy · don't mail\""
	if hasStatements {
		forms += ", with the statements"
	}
	out = append(out, forms+".")
	at += irs
	if hasWorksheets {
		out = append(out, span(at, worksheets)+": the filled IRS worksheets.")
		at += worksheets
	}
	out = append(out, span(at, summary)+": the summary of every amount, with where it came from.")
	return out
}

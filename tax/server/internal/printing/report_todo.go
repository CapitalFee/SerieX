package printing

import (
	"context"
	"fmt"

	"seriextax/internal/pages"
	"seriextax/internal/store"
)

// ToDo prints the exact dated checklist shown on Home, including completed
// steps, document arrivals, estimated payments and filing dates.
func (p *Printer) ToDo(ctx context.Context, h *store.Household, year int) (*File, error) {
	j, err := p.newJob(ctx, h, year, WhatReturn, 0)
	if err != nil {
		return nil, err
	}
	cu, err := p.eng.ToDo(ctx, h, year)
	if err != nil {
		return nil, err
	}
	o := j.pageOptions(CopyReport, "What to do and when · "+dateWords(j.today), "")
	o.Title = fmt.Sprintf("%s %d to-do list", j.hh.name, year)
	d := pages.New(o)
	d.Heading(1, "What to do and when")
	d.Small(pages.T(cu.Title + " · made " + dateWords(j.today)))
	checks := []pages.CheckItem{}
	for _, s := range cu.Steps {
		checks = append(checks, pages.CheckItem{Lead: s.When + ":", Text: s.Text, Done: s.Done != ""})
	}
	if len(checks) == 0 {
		d.Paragraph(pages.T("There are no steps to do for this year."))
	} else {
		d.Checklist(checks...)
	}
	d.Callout(pages.Neutral, "Not tax advice", pages.T(notTaxAdvice))
	r, err := d.Render()
	if err != nil {
		return nil, err
	}
	return &File{ID: "todo", Copy: CopyReport, Name: fmt.Sprintf("%s %d to-do list.pdf", cleanName(j.hh.name), year), PDF: r.PDF, Pages: r.Pages}, nil
}

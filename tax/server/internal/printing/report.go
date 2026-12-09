package printing

import (
	"context"
	"fmt"
	"sort"
	"strings"

	"seriextax/internal/apperr"
	"seriextax/internal/engine"
	"seriextax/internal/pages"
	"seriextax/internal/planning"
	"seriextax/internal/store"
	"seriextax/internal/strategies"
)

var reportSections = []string{"atGlance", "steps", "investments", "compare", "twoYears", "income", "leftOut", "sources"}

func init() { registerReport(makeReport) }

// makeReport takes every figure from the same engine and planning views as the
// screens. It never reads the identity store, and records only the saved copy's
// date, plan, totals and page count in the household file.
func makeReport(ctx context.Context, p *Printer, h *store.Household, year int, req engine.ReportRequest) (*File, error) {
	if req.Plan < 0 {
		return nil, apperr.Validation("plan", "Choose a saved plan.")
	}
	if len(req.Note) > 10000 {
		return nil, apperr.Validation("note", "Keep the note to 10,000 characters or fewer.")
	}
	want := map[string]bool{}
	for _, id := range req.Sections {
		known := false
		for _, allowed := range reportSections {
			known = known || id == allowed
		}
		if !known {
			return nil, apperr.Validation("sections", "%q is not a planning report section.", id)
		}
		want[id] = true
	}
	if len(want) == 0 {
		for _, id := range reportSections {
			want[id] = true
		}
	}
	base, err := p.newJob(ctx, h, year, WhatReturn, 0)
	if err != nil {
		return nil, err
	}
	if req.Plan == 0 {
		req.Plan, _ = base.chosenPlan()
	}
	if req.Plan == 0 {
		return nil, apperr.Validation("plan", "Choose a plan first: the report follows your chosen plan.")
	}
	j, err := p.newJob(ctx, h, year, WhatPlan, req.Plan)
	if err != nil {
		return nil, err
	}
	pr := engine.PlanRequest{Scenario: req.Plan}
	ev, err := strategies.Evaluate(ctx, p.eng, h, year, pr)
	if err != nil {
		return nil, err
	}
	o := j.pageOptions(CopyPlan, j.planName()+" · "+dateWords(j.today), "")
	o.Title = fmt.Sprintf("%s %d tax plan - %s - PLAN", j.hh.name, year, j.planName())
	o.Subject = "Planning report: what to do and when, and what it saves"
	d := pages.New(o)
	d.Heading(1, fmt.Sprintf("Your %d tax plan: %s", year, j.planName()))
	d.Small(pages.T("Made " + dateWords(j.today) + " from your return as it is today. A what-if, not your return."))
	if strings.TrimSpace(req.Note) != "" {
		d.Callout(pages.Neutral, "A note for your household", pages.T(req.Note))
	}
	if want["atGlance"] {
		d.Heading(2, "1. At a glance")
		cash, cashWords := int64(0), []string{}
		for _, c := range ev.Result.Cash {
			cash += c.Amount
			cashWords = append(cashWords, c.Words)
		}
		d.Tiles(pages.Tile{Label: fmt.Sprintf("Your %d tax", year), Value: money(ev.Result.TotalTax), Detail: ev.Result.TaxWords, Tone: pages.Plan},
			pages.Tile{Label: "At filing", Value: ev.Result.AtFiling.Headline, Detail: ev.Result.AtFilingWords, Tone: pages.Plan},
			pages.Tile{Label: "Cash needed", Value: money(cash), Detail: strings.Join(cashWords, "; "), Tone: pages.Owe})
		d.Paragraph(pages.T(ev.Result.TakeHomeWords))
		if ev.Result.Sentence != "" {
			d.Paragraph(pages.T(ev.Result.Sentence))
		}
		d.Heading(3, "What to do and when")
		var steps []pages.CheckItem
		for _, c := range ev.Cards {
			if !c.Enabled || c.WhatIf {
				continue
			}
			when := ""
			if c.Deadline != nil {
				when = c.Deadline.Words + ":"
			}
			steps = append(steps, pages.CheckItem{Lead: when, Text: c.How, Done: c.DidIt != ""})
		}
		d.Checklist(steps...)
	}
	if want["steps"] {
		d.Heading(2, "2. Each step explained")
		cards := append([]engine.Card(nil), ev.Cards...)
		if req.ByPerson {
			d.Small(pages.T("Steps are grouped by person. Tax, refund and cash totals describe the whole household; joint tax is not divided between people."))
			sort.SliceStable(cards, func(i, j int) bool { return cards[i].Person < cards[j].Person })
		}
		for _, c := range cards {
			if !c.Enabled {
				continue
			}
			d.Heading(3, c.Title+" · "+c.Headline)
			d.Paragraph(pages.T(c.Description))
			d.Paragraph(pages.T(c.Details.WhatHappens))
			d.Paragraph(pages.T(c.Compare))
			d.Paragraph(pages.T(c.Room))
			d.Paragraph(pages.T(c.InPlan.Words))
			d.Paragraph(pages.T(c.Details.MoneyMoves))
			if c.TwoYears != nil {
				d.Paragraph(pages.T(c.TwoYears.Words))
			}
			if c.Fit.Reason != "" {
				d.Paragraph(pages.T(c.Fit.Reason))
			}
			if c.Adjusted != "" {
				d.Paragraph(pages.T(c.Adjusted))
			}
			if c.Details.Watch != "" {
				d.Callout(pages.Neutral, "What to watch", pages.T(c.Details.Watch))
			}
			d.Small(pages.T("Worth it when: " + c.Details.WorthItWhen))
			for _, r := range c.Details.Rules {
				d.Small(pages.T(r.Text + " · " + r.Source + " · " + r.URL + " · checked " + r.Checked))
			}
		}
	}
	if want["investments"] {
		losses := map[string]bool{}
		for _, c := range ev.Cards {
			if c.Enabled && c.Type == "s07" {
				losses["plan:"+c.ID] = true
			}
		}
		t := pages.Table{Columns: []pages.Column{{Header: "Investment", Flex: 2}, {Header: "Held", Flex: 1}, {Header: "Sale value", Width: 80, Align: pages.Right}, {Header: "Cost", Width: 80, Align: pages.Right}, {Header: "Loss", Width: 80, Align: pages.Right}}}
		for _, s := range j.run.Input.Sales {
			if !losses[s.Proceeds.Src] {
				continue
			}
			term := "Short term"
			if s.LongTerm {
				term = "Long term"
			}
			t.Rows = append(t.Rows, pages.R(s.Description, term, centsWords(s.Proceeds.Cents), centsWords(s.Basis.Cents), centsWords(s.Proceeds.Cents-s.Basis.Cents)))
		}
		if len(t.Rows) > 0 {
			d.Heading(2, "3. Investments to sell")
			d.Table(t)
			d.Callout(pages.Neutral, "The 30-day rule", pages.T("Buying the same or nearly the same investment 30 days before or after the sale, in any account, an individual retirement account or your spouse's account, can cancel the loss. Tax effect only. This isn't advice about which investments to buy or sell."))
		}
	}
	if want["compare"] {
		ids := []int64{req.Plan}
		seen := map[int64]bool{req.Plan: true}
		for _, id := range req.Compare {
			if !seen[id] {
				ids = append(ids, id)
				seen[id] = true
			}
		}
		cmp, err := planning.Compare(ctx, p.eng, h, year, engine.CompareRequest{Plans: ids})
		if err != nil {
			return nil, err
		}
		d.Heading(2, "4. Plans compared")
		t := pages.Table{Columns: []pages.Column{{Header: "What it is", Flex: 1.5}}}
		for _, c := range cmp.Columns {
			t.Columns = append(t.Columns, pages.Column{Header: c.Label, Flex: 1, Align: pages.Right})
		}
		for _, r := range cmp.Rows {
			cells := []string{r.Label}
			for _, c := range r.Cells {
				cells = append(cells, c.Words)
			}
			t.Rows = append(t.Rows, pages.R(cells...))
		}
		for _, r := range cmp.Lines {
			cells := []string{r.Number + " " + r.Label}
			for _, v := range r.Values {
				cells = append(cells, lineAmount(v))
			}
			t.Rows = append(t.Rows, pages.R(cells...))
		}
		d.Table(t)
		d.Small(pages.T(cmp.Note))
	}
	if want["twoYears"] {
		d.Heading(2, "5. This year and next")
		if year >= 2027 {
			d.Paragraph(pages.T("SerieX can't figure 2028 yet, so only 2027 is shown."))
		} else {
			two, err := planning.TwoYears(ctx, p.eng, h, year, pr)
			if err != nil {
				return nil, err
			}
			d.Small(pages.T(two.Note + " " + two.Assumes))
			t := pages.Table{Columns: []pages.Column{{Header: "What it is", Flex: 2}, {Header: fmt.Sprint(year), Flex: 1, Align: pages.Right}, {Header: fmt.Sprint(year + 1), Flex: 1, Align: pages.Right}, {Header: "Both years", Flex: 1, Align: pages.Right}}}
			for _, r := range two.Rows {
				t.Rows = append(t.Rows, pages.R(r.Label, r.ThisWords, r.NextWords, r.BothWords))
			}
			d.Table(t)
			d.Paragraph(pages.T(two.Sentence))
		}
	}
	if want["income"] {
		inc, err := planning.IncomeSits(ctx, p.eng, h, year, pr)
		if err != nil {
			return nil, err
		}
		d.Heading(2, "6. Where your income sits")
		d.Paragraph(pages.T(inc.Sentence))
		d.Paragraph(pages.T(inc.GainsSentence))
		t := pages.Table{Columns: []pages.Column{{Header: "Tax rate", Width: 70}, {Header: "Income in this bracket", Width: 120, Align: pages.Right}, {Header: "Where you are", Flex: 1}}}
		for _, b := range inc.Brackets {
			t.Rows = append(t.Rows, pages.R(b.Label, money(b.Filled), b.Words))
		}
		d.Table(t)
		for _, th := range inc.Thresholds {
			d.Paragraph(pages.B(th.Name+": "), pages.T(th.Words))
			d.Small(pages.T(th.Rule))
		}
	}
	if want["leftOut"] {
		d.Heading(2, "7. What this plan leaves out")
		d.Bullets(pages.Items("State and local income tax returns.", "Medicare premiums two years later; a change in income can change those premiums.", "Investment risk, transaction costs and future law changes.", "The payoff in later years of a Roth conversion or a Roth contribution.")...)
		for _, f := range j.run.Result.Findings {
			if f.Decision == nil {
				d.Paragraph(pages.B(f.Kind+": "+f.Title), pages.T(" "+f.Why))
			}
		}
		for _, n := range j.run.Result.Notes {
			d.Paragraph(pages.T(n.Message))
		}
	}
	if want["sources"] {
		d.Heading(2, "8. Assumptions, estimates, sources and dates")
		d.Paragraph(pages.T(j.run.Result.Tables.Text))
		for _, s := range j.run.Result.Status.Items {
			d.Paragraph(pages.B(s.Title+": "), pages.T(s.Assumption))
		}
		for _, what := range ev.Pending {
			d.Paragraph(pages.T("Not covered: " + what))
		}
		tables, err := engine.Tables(year)
		if err != nil {
			return nil, err
		}
		for _, source := range tables.Sources {
			d.Small(pages.T(source.Title + " · " + source.URL))
		}
		d.Callout(pages.Neutral, "Not tax advice", pages.T(notTaxAdvice+" A report saved before the plan changes keeps its date's numbers. Check every step before you act."))
	}
	rendered, err := d.Render()
	if err != nil {
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	f := &File{ID: FileReport, Copy: CopyReport, Name: reportFileName(j.hh.name, year, j.planName()), PDF: rendered.PDF, Pages: rendered.Pages}
	if err := logCopy(ctx, h, year, j.record(f, p.eng.Now())); err != nil {
		return nil, err
	}
	return f, nil
}

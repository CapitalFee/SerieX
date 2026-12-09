package printing

import (
	"fmt"
	"regexp"
	"strings"

	"seriextax/internal/calc"
	"seriextax/internal/engine"
	"seriextax/internal/forms"
	"seriextax/internal/pages"
)

// SerieX's own pages of the files: the filled worksheets and the summary of
// every amount (Your copy), stand-in pages for forms the IRS hasn't posted,
// and the corrected figures of a reopened year. They are laid out by
// internal/pages, with the same marks as the forms they go with.

// planStamp is the stamp of a plan copy (decision 1: purple).
func planStamp(plan string) string { return "PLAN · NOT FOR FILING · " + plan }

// pageOptions are the options of SerieX's pages in a file: the header names
// the household and what the file is, every page carries the not-tax-advice
// notice, and a draft or plan copy gets its stamp across every page.
func (j *job) pageOptions(copy, right, note string) pages.Options {
	o := pages.Options{
		Title:       fmt.Sprintf("%s %d", j.hh.name, j.year),
		Subject:     fmt.Sprintf("%d federal return", j.year),
		Author:      "SerieX Tax",
		Keywords:    fmt.Sprintf("SerieX Tax, %d, Form 1040", j.year),
		Created:     j.p.eng.Now(),
		HeaderLeft:  fmt.Sprintf("%s · %d return", j.hh.name, j.year),
		HeaderRight: right,
		FooterNote:  notTaxAdvice,
		MarginNote:  note,
	}
	switch copy {
	case CopyDraft:
		o.Stamp = forms.DefaultStampText
		o.StampColor = pages.DraftRed
	case CopyPlan:
		o.Stamp = planStamp(j.planName())
		o.StampColor = pages.PlanPurple
		o.HeaderLeft = fmt.Sprintf("%s · %d plan copy · %s", j.hh.name, j.year, j.planName())
	}
	return o
}

// planName is the name of the plan printed ("" for your return).
func (j *job) planName() string {
	if j.plan == nil {
		return ""
	}
	return j.plan.Name
}

// worksheetsDoc lays out the filled IRS worksheets of the return, line by
// line (Your copy).
func (j *job) worksheetsDoc(o pages.Options) (*pages.Result, error) {
	ws := j.run.Result.Worksheets
	if len(ws) == 0 {
		return nil, nil
	}
	d := pages.New(o)
	d.Heading(1, "The worksheets behind your return")
	d.Small(pages.T("The IRS worksheets SerieX filled to figure lines of your forms. Keep them with your copy; they are not mailed."))
	for _, w := range ws {
		rule := w.Rule
		if w.Note != "" {
			rule = strings.TrimSpace(rule + " " + w.Note)
		}
		// The caption belongs to the table's first rows, so a worksheet's
		// title and source cannot be left at the bottom of the prior page.
		caption := w.Title
		if rule != "" {
			caption += "\n" + rule
		}
		t := pages.Table{Caption: caption, Columns: []pages.Column{{Header: "Line", Width: 40}, {Header: "What it is", Flex: 1}, {Header: "Amount", Width: 80, Align: pages.Right}}}
		for _, ln := range w.Lines {
			label := ln.Label
			if label == "" {
				label = ln.Printed
			}
			number := ln.Number
			if !printedWorksheetLine.MatchString(number) {
				number = ""
			}
			t.Rows = append(t.Rows, pages.R(number, label, lineAmount(ln.Value)))
		}
		if len(t.Rows) > 0 {
			d.Table(t)
		}
	}
	return d.Render()
}

// Internal worksheet keys are not printed line numbers. Their full plain
// labels remain in the wide description column.
var printedWorksheetLine = regexp.MustCompile(`^(?:[0-9]{1,3}[a-z]?|[A-Za-z])$`)

// summaryDoc lays out the summary of every amount with its source (Your copy,
// final-ux 9.3): the plain summary, then each amount by topic with where it
// came from and where it went, and the tie-out of Form 1040.
func (j *job) summaryDoc(o pages.Options) (*pages.Result, error) {
	res := j.run.Result
	d := pages.New(o)
	d.Heading(1, "Every amount on your return, and where it came from")
	d.Small(pages.T("Forms use whole dollars. SerieX adds the cents first and rounds only each line's total, as the IRS instructions allow."))
	if len(res.Summary) > 0 {
		t := pages.Table{Caption: "Your return in plain words", Columns: []pages.Column{
			{Header: "", Width: 14, Align: pages.Center}, {Header: "What it is", Flex: 1.2}, {Header: "Line", Width: 38},
			{Header: "Amount", Width: 76, Align: pages.Right}, {Header: "Made of", Flex: 2},
		}}
		for _, r := range res.Summary {
			tag := r.Tag
			if tag == "" {
				if form, key, ok := strings.Cut(r.Line, ":"); ok && form == "f1040" {
					tag = key
				}
			}
			t.Rows = append(t.Rows, pages.R(r.Op, r.Label, tag, money(r.Amount), r.Words))
		}
		d.Table(t)
	}
	for _, g := range res.Workpaper.Groups {
		if len(g.Rows) == 0 {
			continue
		}
		t := pages.Table{Caption: g.Title, Columns: []pages.Column{
			{Header: "Amount", Flex: 1.2}, {Header: "Where it came from", Flex: 1.4},
			{Header: "Dollars and cents", Width: 82, Align: pages.Right}, {Header: "Goes to", Flex: 1.3},
		}}
		for _, r := range g.Rows {
			to := r.Tag
			if !r.Used && r.Why != "" && !strings.Contains(r.Tag, r.Why) {
				to = strings.Trim(r.Tag+" · "+r.Why, " ·")
			}
			label := r.Label
			if r.Estimate {
				label += " (estimate)"
			}
			t.Rows = append(t.Rows, pages.R(label, r.Source, centsWords(r.Cents), to))
		}
		d.Table(t)
	}
	if len(res.Workpaper.TieOut) > 0 {
		t := pages.Table{Caption: "Tie-out: each Form 1040 line against the amounts that feed it", Columns: []pages.Column{
			{Header: "Line", Width: 112}, {Header: "What it is", Flex: 1}, {Header: "From the amounts", Width: 86, Align: pages.Right},
			{Header: "On the line", Width: 74, Align: pages.Right}, {Header: "", Flex: 1.4},
		}}
		for _, r := range res.Workpaper.TieOut {
			t.Rows = append(t.Rows, pages.R(r.Number, r.Label, num(r.Sources), num(r.Value), r.Words))
		}
		d.Table(t)
		if res.Workpaper.Words != "" {
			d.Small(pages.T(res.Workpaper.Words))
		}
	}
	return d.Render()
}

// standInDoc is the page a draft or plan copy prints for a form the IRS
// hasn't posted for the year (final-ux 9.1): the lines SerieX figured, for
// checking. A final copy waits for the real form.
func (j *job) standInDoc(f *calc.Form, why string, o pages.Options) (*pages.Result, error) {
	title := formTitle(f.ID)
	o.HeaderRight = "Stand-in page · not an IRS form"
	d := pages.New(o)
	d.Heading(1, "Not an IRS form: "+tabName(f.ID)+" figures for checking")
	d.Paragraph(pages.T(fmt.Sprintf("%s. These are the lines SerieX figured, with the line numbers of the latest form SerieX has. A final copy waits for the real form.",
		upperFirst(strings.TrimSuffix(why, ".")))))
	t := pages.Table{Caption: title, Columns: []pages.Column{{Header: "Line", Width: 50}, {Header: "What it is", Flex: 1}, {Header: "Amount", Width: 80, Align: pages.Right}}}
	if v := j.view(f); v != nil {
		for _, ln := range v.Lines {
			label := ln.Label
			if label == "" {
				label = ln.Printed
			}
			t.Rows = append(t.Rows, pages.R(nameOr(ln.Number, ln.Key), label, lineAmount(ln.Value)))
		}
	}
	if len(t.Rows) == 0 {
		t.Rows = append(t.Rows, pages.R("", "No amounts on this form.", ""))
	}
	d.Table(t)
	return d.Render()
}

// correctedDoc is the page of a reopened year (final-ux 9.6): each line that
// changed, as filed and corrected, and what SerieX can't do yet.
func (j *job) correctedDoc(r *engine.Reopened, o pages.Options) (*pages.Result, error) {
	o.HeaderRight = "Corrected figures · " + dateWords(j.today)
	d := pages.New(o)
	d.Heading(1, "Corrected figures, not an IRS form")
	filed := "You filed this return"
	if r.Filed != "" {
		filed = "You filed this return on " + dateWords(day(r.Filed))
	}
	reason := ""
	if r.Reason != "" {
		reason = " You reopened it because: " + strings.TrimSuffix(r.Reason, ".") + "."
	}
	if len(r.Lines) == 0 {
		d.Paragraph(pages.T(filed + "." + reason + " No line has changed since."))
	} else {
		d.Paragraph(pages.T(filed + "." + reason + " These lines changed since:"))
		t := pages.Table{Columns: []pages.Column{
			{Header: "Line", Flex: 1.6}, {Header: "As filed", Width: 76, Align: pages.Right},
			{Header: "Corrected", Width: 76, Align: pages.Right}, {Header: "Change", Width: 70, Align: pages.Right},
		}}
		for _, c := range r.Lines {
			t.Rows = append(t.Rows, pages.R(c.Label, lineAmount(c.Last), lineAmount(c.This), signedChange(c.Change)))
		}
		d.Table(t)
	}
	d.Callout(pages.Owe, "SerieX can't make Form 1040-X yet.",
		pages.T("Use these figures with the IRS form or a tax professional. SerieX keeps the return you filed as it was."))
	return d.Render()
}

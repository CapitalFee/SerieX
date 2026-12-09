package printing

import (
	"fmt"
	"strings"

	"seriextax/internal/filing"
	"seriextax/internal/model"
	"seriextax/internal/pages"
)

// "Read me first" is page 1 of Your copy and never part of the IRS file
// (final-ux 9.5): how to check, sign, attach, put in order and mail the
// return, and by when. The attach list comes from the documents (Copy B of
// every W-2; W-2G and 1099-R when tax was withheld), the mailing address from
// the year's instructions by state and by whether a payment is enclosed, the
// due date from the filing package with how sure it is.

// attachPapers lists the papers that go with the return, as the filing
// package's attach rules take them.
func (j *job) attachPapers() []filing.Paper {
	var out []filing.Paper
	usable := func(b model.DocBase) bool {
		return b.Status == model.StatusPaper || b.Status == model.StatusEstimate || b.Status == ""
	}
	for _, d := range j.base.Data.Documents {
		id := fmt.Sprint(d.ID)
		switch body := d.Data.(type) {
		case *model.FormW2:
			if usable(body.DocBase) {
				out = append(out, filing.Paper{ID: id, Kind: filing.PaperW2, Label: "W-2 from " + nameOr(strings.TrimSpace(body.IssuerName), d.Label)})
			}
		case *model.FormW2G:
			if usable(body.DocBase) {
				out = append(out, filing.Paper{ID: id, Kind: filing.PaperW2G, Label: "W-2G from " + nameOr(strings.TrimSpace(body.IssuerName), d.Label),
					Withheld: body.FederalWithheld > 0})
			}
		case *model.Form1099R:
			if usable(body.DocBase) {
				out = append(out, filing.Paper{ID: id, Kind: filing.Paper1099R, Label: "1099-R from " + nameOr(strings.TrimSpace(body.IssuerName), d.Label),
					Withheld: body.FederalWithheld > 0})
			}
		case *model.CompositeStatement:
			if usable(body.DocBase) && body.R != nil {
				out = append(out, filing.Paper{ID: id, Kind: filing.Paper1099R,
					Label:    "1099-R page of the " + nameOr(strings.TrimSpace(body.IssuerName), d.Label) + " statement",
					Withheld: body.R.FederalWithheld > 0})
			}
		}
	}
	return out
}

// attachSentence writes step 3 of Read me first.
func (j *job) attachSentence() (string, string) {
	rules, _ := filing.AttachRules(j.year)
	att, err := filing.Attachments(j.year, j.attachPapers())
	if err != nil || len(att) == 0 {
		return "Nothing needs attaching: there is no W-2, and no form shows federal tax withheld.", ""
	}
	var w2, others []string
	for _, a := range att {
		switch a.Paper.Kind {
		case filing.PaperW2:
			w2 = append(w2, strings.TrimPrefix(a.Paper.Label, "W-2 from "))
		default:
			s := a.Paper.Label
			if !strings.Contains(s, " page of the ") {
				s = "Copy " + a.Copy + " of the " + s
			} else {
				s = "the " + s
			}
			if a.Rule.OnlyWithheld {
				s += " (federal tax was withheld from it)"
			}
			others = append(others, s)
		}
	}
	var parts []string
	switch len(w2) {
	case 0:
	case 1:
		parts = append(parts, "Copy B of the W-2 from "+w2[0])
	default:
		parts = append(parts, "Copy B of the W-2s from "+joinAnd(w2))
	}
	parts = append(parts, others...)
	// "the W-2s from A and B, and the 1099-R page of ...": a comma keeps the
	// groups apart when one of them has its own "and".
	if len(parts) > 1 && strings.Contains(strings.Join(parts[:len(parts)-1], " "), " and ") {
		return strings.Join(parts[:len(parts)-1], ", ") + ", and " + parts[len(parts)-1] + ".", rules.Where.Text
	}
	return joinAnd(parts) + ".", rules.Where.Text
}

// orderSentence writes step 4: the forms in the order the IRS wants them.
func (j *job) orderSentence(withStatements bool) string {
	var names []string
	attached, _ := j.forms()
	for _, f := range attached {
		n := tabName(f.ID)
		if !contains(names, n) {
			names = append(names, n)
		}
	}
	s := strings.Join(names, ", ")
	if withStatements {
		s += ", then the attached statements"
	}
	return s + "."
}

// mailingParagraphs write step 5: where to mail the return, from the year's
// instructions, with and without a payment.
func (j *job) mailingParagraphs() []pages.Span {
	place := j.hh.place()
	if place == "" {
		return []pages.Span{pages.B("Add your home address"), pages.T(" in People and dependents: it picks the IRS address to mail the return to.")}
	}
	owe := j.line("37") > 0
	m, err := filing.MailingAddress(j.year, place, false)
	if err != nil {
		return []pages.Span{pages.B("Mail them"), pages.T(" to the address in \"Where Do You File?\" of the Form 1040 instructions for your state.")}
	}
	where := fmt.Sprintf(" to the address for %s in \"Where Do You File?\" of the %d Form 1040 instructions", m.PlaceName, j.year)
	if owe {
		where += ", when you pay online"
	}
	spans := []pages.Span{pages.B("Mail them"), pages.T(where + ":\n" + m.Address.String() + "\n")}
	src := "Source: " + m.Source.Title
	if m.Source.Page > 0 {
		src += fmt.Sprintf(", page %d", m.Source.Page)
	}
	src += "."
	if m.Note != "" {
		src += " " + m.Note
	}
	if owe {
		if pay, err := filing.MailingAddress(j.year, place, true); err == nil {
			spans = append(spans, pages.T("With a check or money order and Form 1040-V, mail everything to:\n"+pay.Address.String()+"\n"))
		}
	} else {
		src += " The address differs when a payment is enclosed."
	}
	return append(spans, pages.T(src))
}

// dueSentence writes step 6: by when, and how the refund comes or how to pay.
func (j *job) dueSentence(n *numbers) []pages.Span {
	dd, err := filing.Dates(j.year)
	by := "File by the due date."
	due := "the due date"
	if err == nil {
		due = dateWords(dd.File.Date.Time)
		by = "File by " + due + "."
		if s := dueStatus(dd.File); s != "" {
			by = "File by " + due + " (" + s + ")."
		}
	}
	spans := []pages.Span{pages.B(by)}
	refund, applied, owed := j.line("35a"), j.line("36"), j.line("37")
	switch {
	case refund > 0:
		how := "by a paper check mailed to your address"
		if j.wantsDeposit() {
			how = "by direct deposit"
			if n != nil && n.bank != nil {
				how += " to the " + n.bank.Type + " account ending " + lastFour(n.bank.Account)
			} else if n != nil && n.masked {
				how += " to the account you type when you save the final copy"
			}
		}
		s := fmt.Sprintf(" Your refund of %s comes %s.", money(refund), how)
		if applied > 0 {
			s = fmt.Sprintf(" Your refund of %s comes %s; %s goes to your %d estimated tax.", money(refund), how, money(applied), j.year+1)
		}
		spans = append(spans, pages.T(s))
	case applied > 0:
		spans = append(spans, pages.T(fmt.Sprintf(" The %s you overpaid goes to your %d estimated tax.", money(applied), j.year+1)))
	case owed > 0:
		spans = append(spans, pages.T(fmt.Sprintf(" You owe %s: pay it by %s, online at IRS.gov/payments or with Form 1040-V and a check (in the Payments file).", money(owed), due)))
	default:
		spans = append(spans, pages.T(" Nothing to pay or get back."))
	}
	return spans
}

// readMeDoc lays out Read me first. contents lists what the rest of the file
// holds, with its pages.
func (j *job) readMeDoc(copy string, n *numbers, withStatements bool, contents []string, o pages.Options) (*pages.Result, error) {
	o.HeaderRight = "Your copy"
	d := pages.New(o)
	d.Heading(1, "Read me first")
	d.Callout(pages.Owe, "This page is not an IRS form: don't mail it.",
		pages.T(fmt.Sprintf("It tells you how to sign, attach and mail your %d return. Keep it with your copy.", j.year)))
	if copy == CopyDraft {
		d.Callout(pages.Neutral, "This draft is for checking.",
			pages.T("Come back for the final copy once the IRS forms are final and nothing is left to replace or answer."))
	}
	sign := " Sign it yourself."
	if j.hh.joint() {
		sign = " Both of you sign."
	}
	attach, where := j.attachSentence()
	attachLead := "Attach to the front of page 1:"
	if strings.HasPrefix(attach, "Nothing") {
		attachLead = "Attachments:"
	}
	items := []pages.Item{
		{pages.B("Check every page."), pages.T(" You are responsible for the return you file.")},
		{pages.B("Sign and date Form 1040, page 2, in ink."), pages.T(sign)},
		{pages.B(attachLead), pages.T(" " + attach)},
		{pages.B("Keep the pages in this order:"), pages.T(" " + j.orderSentence(withStatements))},
		pages.Item(j.mailingParagraphs()),
		pages.Item(j.dueSentence(n)),
	}
	d.Numbered(items...)
	if where != "" && !strings.HasPrefix(attach, "Nothing") {
		d.Small(pages.T(where))
	}
	d.Paragraph(pages.T("SerieX doesn't file electronically: to file online, copy these numbers into a filing service. Your state return is separate."))
	if len(contents) > 0 {
		d.Heading(3, "In this file")
		d.Bullets(pages.Items(contents...)...)
	}
	t := j.run.Result.Totals
	rows := []pages.KeyValue{
		{Key: fmt.Sprintf("Total tax (Form 1040, line %s)", j.totalTaxKey()), Value: money(t.TotalTax)},
		{Key: "Paid during the year (line 33)", Value: money(t.Payments)},
	}
	switch {
	case t.Overpaid > 0:
		rows = append(rows, pages.KeyValue{Key: "Refund (line 34)", Value: money(t.Overpaid), Bold: true, Line: true})
	case t.Owed > 0:
		rows = append(rows, pages.KeyValue{Key: "You owe (line 37)", Value: money(t.Owed), Bold: true, Line: true})
	default:
		rows = append(rows, pages.KeyValue{Key: "Nothing to pay or get back", Value: "$0", Bold: true, Line: true})
	}
	d.Heading(3, fmt.Sprintf("Your %d return at a glance", j.year))
	d.KeyValues(pages.KeyValues{ValueAlign: pages.Right, Leaders: true, Rows: rows})
	return d.Render()
}

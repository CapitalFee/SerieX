package printing

import (
	"context"
	"fmt"
	"log"
	"net/http"
	"strings"
	"time"

	"seriextax/internal/apperr"
	"seriextax/internal/calc"
	"seriextax/internal/engine"
	"seriextax/internal/forms"
	"seriextax/internal/identity"
	"seriextax/internal/model"
	"seriextax/internal/pages"
	"seriextax/internal/store"
)

// The files of final-ux 9.3, made from one run:
//
//	irs        Mail to the IRS: Form 1040 and the attached forms in order, then the statements
//	yours      Your copy: Read me first, the same forms marked "Your copy · don't mail",
//	           the worksheets, the summary of every amount
//	payments   Form 1040-V when you owe, the Form 1040-ES vouchers still ahead
//	extension  Form 4868
//	corrected  Corrected figures of a reopened year
//
// and the plan copy (the forms of a plan, stamped "PLAN · NOT FOR FILING").
// A draft has "DRAFT — NOT FOR FILING" on every page and a margin note with
// the date and the open findings; a final copy adds nothing to the form pages.
// Values are drawn into the pages: no copy has fields to edit.

// Save makes one file of the package and adds it to the saved-copies log. A
// final copy needs every check of final-ux 9.2 (409 with the first one that
// fails); its identity numbers come from the request or from the numbers
// remembered on this computer, and are remembered or forgotten as asked.
func (p *Printer) Save(ctx context.Context, h *store.Household, year int, req engine.SaveRequest) (*File, error) {
	j, err := p.saveJob(ctx, h, year, req)
	if err != nil {
		return nil, err
	}
	var n *numbers
	var remember *pendingRemember
	switch req.Copy {
	case CopyFinal:
		// Corrected figures are SerieX's own page, not a return: no check
		// applies to them, and they print no identity number.
		if req.File == FileCorrected {
			break
		}
		if f := firstFailed(j.checks()); f != nil {
			e := apperr.Conflict("A final copy isn't possible yet: %s", f.Words)
			e.Field = f.ID
			return nil, e
		}
		if req.Identity != nil {
			nums, rec, err := j.fromRequest(req.Identity)
			if err != nil {
				return nil, err
			}
			n, remember = nums, &pendingRemember{rec: rec, keep: req.Remember}
		} else {
			rec, _ := p.remembered(h.ID)
			n = fromRecord(rec, false)
		}
	case CopyDraft:
		n = j.draftNumbers()
	}
	f, err := j.build(req.File, req.Copy, n, req.Vouchers)
	if err != nil {
		return nil, err
	}
	if remember != nil {
		if err := j.remember(remember.rec, remember.keep); err != nil {
			return nil, err
		}
	}
	if req.File == FilePayments && req.Vouchers != nil {
		choice, amounts, err := j.nextYearChoice(req.Vouchers)
		if err == nil {
			err = updatePrint(ctx, h, year, func(pr *model.Print) bool {
				pr.Vouchers.Choice = choice
				if choice == "chosen" {
					pr.Vouchers.Amount1, pr.Vouchers.Amount2 = model.Cents(amounts[0]*100), model.Cents(amounts[1]*100)
					pr.Vouchers.Amount3, pr.Vouchers.Amount4 = model.Cents(amounts[2]*100), model.Cents(amounts[3]*100)
				}
				return true
			})
		}
		if err != nil {
			return nil, err
		}
	}
	// The log's times are real times, like the store's own: "out of date"
	// compares them with when documents and details were saved.
	if err := logCopy(ctx, h, year, j.record(f, time.Now())); err != nil {
		return nil, err
	}
	return f, nil
}

// pendingRemember is a record typed in a save, and whether to remember it
// once the file is made.
type pendingRemember struct {
	rec  *identity.Record
	keep bool
}

// doc is one document of a file, with its pages.
type doc struct {
	forms.Document
	pages int
}

// join puts the documents of a file together.
func (j *job) join(docs []doc, meta forms.Meta) ([]byte, int, error) {
	pages := 0
	for _, d := range docs {
		pages += d.pages
	}
	if len(docs) == 1 {
		return docs[0].PDF, pages, nil
	}
	list := make([]forms.Document, len(docs))
	for i, d := range docs {
		list[i] = d.Document
	}
	pdf, err := forms.Merge(j.ctx, list, meta)
	if err != nil {
		return nil, 0, pdfError(err)
	}
	return pdf, pages, nil
}

// Preview makes the file a save would make, as a draft (or a plan copy)
// without identity numbers beyond the last 4 digits remembered, for the
// page pictures of the step. It saves nothing.
func (p *Printer) Preview(ctx context.Context, h *store.Household, year int, req engine.SaveRequest) (*File, error) {
	if req.Copy == "" || req.Copy == CopyFinal {
		req.Copy = CopyDraft
	}
	req.Identity = nil
	j, err := p.saveJob(ctx, h, year, req)
	if err != nil {
		return nil, err
	}
	var n *numbers
	if req.Copy == CopyDraft {
		n = j.draftNumbers()
	}
	return j.build(req.File, req.Copy, n, req.Vouchers)
}

// saveJob checks a save request and prepares its run.
func (p *Printer) saveJob(ctx context.Context, h *store.Household, year int, req engine.SaveRequest) (*job, error) {
	switch req.File {
	case FileIRS, FileYours, FilePayments, FileExtension, FileCorrected:
	case FileReport:
		return nil, apperr.Validation("file", "The planning report is saved with \"Save planning report\".")
	case "":
		return nil, apperr.Validation("file", "Say which file to save.")
	default:
		return nil, apperr.Validation("file", "%q is not a file of the Print and file step.", req.File)
	}
	what := WhatReturn
	switch req.Copy {
	case CopyDraft, CopyFinal:
		if req.Plan != 0 {
			return nil, apperr.Validation("plan", "A plan prints as a plan copy only.")
		}
	case CopyPlan:
		if req.File != FileIRS {
			return nil, apperr.Validation("file", "A plan prints its forms only, as a practice copy.")
		}
		what = WhatPlan
	case "":
		return nil, apperr.Validation("copy", "Choose a draft or a final copy.")
	default:
		return nil, apperr.Validation("copy", "Choose a draft, a final copy or a plan copy.")
	}
	if req.File == FileExtension {
		what = WhatExtension
	}
	j, err := p.newJob(ctx, h, year, what, req.Plan)
	if err != nil {
		return nil, err
	}
	switch {
	case j.priorYear():
		return nil, apperr.Conflict("%d holds only last year's numbers, filed elsewhere, so there is nothing to print.", year)
	case j.planningYear():
		return nil, apperr.Conflict("%d is a planning year. Return forms print for 2025 and 2026.", year)
	case req.File == FileCorrected && j.reopened() == nil:
		return nil, apperr.Conflict("Corrected figures are for a filed return that was reopened.")
	}
	// A filed year keeps the copy that was filed: a new copy to mail, or an
	// extension, needs the year reopened first. Your copy and the payment
	// vouchers still print.
	if pr := j.print(); req.Copy == CopyFinal && pr.Filed != nil && pr.Filed.Date != "" && (req.File == FileIRS || req.File == FileExtension) {
		return nil, apperr.Conflict("The %d return is marked as filed on %s. Reopen it to print a new final copy.", year, dateWords(day(pr.Filed.Date)))
	}
	return j, nil
}

// draftNote is the margin note of a draft: the date and the open findings.
func (j *job) draftNote() string {
	note := "Draft of " + dateWords(j.today)
	c := j.run.Result.Counts
	switch {
	case contains(j.run.Result.Pending, "findings"):
		note += " · findings not checked yet"
	case c.Open == 0:
		note += " · no findings open"
	default:
		note += " · " + c.Words
	}
	return note
}

// marks are the stamp and margin note of a copy.
func (j *job) marks(copy, file string) (forms.Options, string) {
	var o forms.Options
	note := ""
	switch copy {
	case CopyDraft:
		o.Draft = true
		note = j.draftNote()
	case CopyPlan:
		o.Draft = true
		o.StampText = planStamp(j.planName())
		o.StampColor = forms.PlanPurple
		note = fmt.Sprintf("Plan copy · %s · a what-if, not your return", dateWords(j.today))
	}
	if file == FileYours {
		note = strings.TrimSuffix("Your copy · don't mail · "+note, " · ")
	}
	o.MarginNote = note
	return o, note
}

// build makes one file.
func (j *job) build(file, copy string, n *numbers, vouchers *engine.VoucherChoice) (*File, error) {
	name := fileName(j.hh.name, j.year, file, copy, j.planName(), j.today)
	f := &File{ID: file, Copy: copy, Name: name, Identity: copy == CopyFinal && n.any()}
	opt, note := j.marks(copy, file)
	opt.Meta = forms.Meta{Title: strings.TrimSuffix(name, ".pdf"), Author: "SerieX Tax",
		Subject: fmt.Sprintf("%d Form 1040 · %s", j.year, j.hh.name), Keywords: "SerieX Tax", Created: j.p.eng.Now()}
	var docs []doc
	var err error
	switch file {
	case FileIRS:
		docs, err = j.irsDocs(copy, n, opt, note, 0, 0)
	case FileYours:
		docs, err = j.yoursDocs(copy, n, opt, note)
	case FilePayments:
		docs, err = j.paymentDocs(n, vouchers, opt)
	case FileExtension:
		docs, err = j.extensionDocs(n, opt)
	case FileCorrected:
		var res *pages.Result
		if res, err = j.correctedDoc(j.reopened(), j.pageOptions(CopyFinal, "", "")); err == nil {
			docs = []doc{{forms.Document{PDF: res.PDF}, res.Pages}}
		}
	}
	if err != nil {
		return nil, err
	}
	if len(docs) == 0 {
		return nil, apperr.Conflict("Nothing to print in %s.", fileTitle(file))
	}
	if f.PDF, f.Pages, err = j.join(docs, opt.Meta); err != nil {
		return nil, err
	}
	return f, nil
}

// formPart is a run of form instances that print one after another, or a
// stand-in page for a form the IRS hasn't posted.
type formPart struct {
	ins     []forms.Instance
	standIn *calc.Form
	why     string
}

// formParts splits the return's forms around the forms the year has no IRS
// version of.
func (j *job) formParts(n *numbers) []formPart {
	attached, _ := j.forms()
	var parts []formPart
	for _, f := range attached {
		if _, why := j.revision(f.ID); why != "" {
			parts = append(parts, formPart{standIn: f, why: why})
			continue
		}
		in := j.instance(f, n)
		if rev, err := forms.Lookup(j.year, f.ID); err == nil {
			if f.ID == "f8949" {
				in.Pages = pagesFor(in, rev)
			}
		}
		if len(parts) == 0 || parts[len(parts)-1].standIn != nil {
			parts = append(parts, formPart{})
		}
		last := &parts[len(parts)-1]
		last.ins = append(last.ins, in)
	}
	return parts
}

// irsDocs are the forms of the return in order (stand-in pages where a form
// is missing) and the statements. first and total number SerieX's pages
// inside a bigger file (Your copy); 0 numbers them on their own.
func (j *job) irsDocs(copy string, n *numbers, opt forms.Options, note string, first, total int) ([]doc, error) {
	if copy == CopyFinal {
		for _, part := range j.formParts(n) {
			if part.standIn != nil {
				return nil, apperr.Conflict("A final copy waits for the IRS to post %s for %d.", formTitle(part.standIn.ID), j.year)
			}
		}
	}
	var docs []doc
	po := j.pageOptions(copy, "", note)
	for _, part := range j.formParts(n) {
		if part.standIn != nil {
			res, err := j.standInDoc(part.standIn, part.why, po)
			if err != nil {
				return nil, err
			}
			docs = append(docs, doc{forms.Document{Title: tabName(part.standIn.ID) + " (stand-in page)", PDF: res.PDF}, res.Pages})
			continue
		}
		res, err := forms.Assemble(j.ctx, j.year, part.ins, opt)
		if err != nil {
			return nil, pdfError(err)
		}
		title := ""
		if len(part.ins) == 1 {
			title = formTitle(part.ins[0].Form)
		}
		docs = append(docs, doc{forms.Document{Title: title, PDF: res.PDF}, res.Pages})
	}
	if sts := j.statements(n); len(sts) > 0 {
		so := po
		so.FirstPage, so.TotalPages = first, total
		res, err := j.statementsDoc(sts, n, so)
		if err != nil {
			return nil, err
		}
		docs = append(docs, doc{forms.Document{Title: "Statements", PDF: res.PDF}, res.Pages})
	}
	return docs, nil
}

// yoursDocs is Your copy: Read me first, the forms with the margin note, the
// worksheets and the summary of every amount, numbered as one file.
func (j *job) yoursDocs(copy string, n *numbers, opt forms.Options, note string) ([]doc, error) {
	po := j.pageOptions(copy, "Your copy", note)
	hasStatements := len(j.statements(n)) > 0
	// First lay out SerieX's pages to count them, then number them as part of
	// the whole file.
	irsCount, err := j.irsPages(n)
	if err != nil {
		return nil, err
	}
	ws, err := j.worksheetsDoc(po)
	if err != nil {
		return nil, err
	}
	sum, err := j.summaryDoc(po)
	if err != nil {
		return nil, err
	}
	wsPages := 0
	if ws != nil {
		wsPages = ws.Pages
	}
	readme, err := j.readMeDoc(copy, n, hasStatements, yoursContents(1, irsCount, wsPages, sum.Pages, ws != nil, hasStatements), po)
	if err != nil {
		return nil, err
	}
	total := readme.Pages + irsCount + wsPages + sum.Pages
	number := func(first int) pages.Options {
		o := po
		o.FirstPage, o.TotalPages = first, total
		return o
	}
	if readme, err = j.readMeDoc(copy, n, hasStatements, yoursContents(readme.Pages, irsCount, wsPages, sum.Pages, ws != nil, hasStatements), number(1)); err != nil {
		return nil, err
	}
	stFirst := readme.Pages + irsCount - j.statementPages(n) + 1
	forms_, err := j.irsDocs(copy, n, opt, note, stFirst, total)
	if err != nil {
		return nil, err
	}
	docs := []doc{{forms.Document{Title: "Read me first", PDF: readme.PDF}, readme.Pages}}
	docs = append(docs, forms_...)
	at := readme.Pages + irsCount + 1
	if ws != nil {
		if ws, err = j.worksheetsDoc(number(at)); err != nil {
			return nil, err
		}
		docs = append(docs, doc{forms.Document{Title: "Worksheets", PDF: ws.PDF}, ws.Pages})
		at += ws.Pages
	}
	if sum, err = j.summaryDoc(number(at)); err != nil {
		return nil, err
	}
	docs = append(docs, doc{forms.Document{Title: "Every amount and its source", PDF: sum.PDF}, sum.Pages})
	return docs, nil
}

// statementPages counts the pages of the statements.
func (j *job) statementPages(n *numbers) int {
	sts := j.statements(n)
	if len(sts) == 0 {
		return 0
	}
	res, err := j.statementsDoc(sts, n, j.pageOptions(CopyDraft, "", ""))
	if err != nil {
		return 0
	}
	return res.Pages
}

// paymentDocs is the Payments file.
func (j *job) paymentDocs(n *numbers, choice *engine.VoucherChoice, opt forms.Options) ([]doc, error) {
	pm, err := j.payments(n, choice)
	if err != nil {
		return nil, err
	}
	if !pm.needed() {
		return nil, apperr.Conflict("No payment voucher is needed: %s", strings.Join(pm.words, " "))
	}
	var docs []doc
	if len(pm.thisYear) > 0 {
		res, err := forms.Assemble(j.ctx, j.year, pm.thisYear, opt)
		if err != nil {
			return nil, pdfError(err)
		}
		docs = append(docs, doc{forms.Document{Title: fmt.Sprintf("%d payments", j.year), PDF: res.PDF}, res.Pages})
	}
	if pm.next != nil {
		res, err := pm.nextRev.Fill(j.ctx, *pm.next, opt)
		if err != nil {
			return nil, pdfError(err)
		}
		docs = append(docs, doc{forms.Document{Title: fmt.Sprintf("Form 1040-ES for %d", j.year+1), PDF: res.PDF}, res.Pages})
	}
	return docs, nil
}

// extensionDocs is the Extension file: Form 4868, page 1.
func (j *job) extensionDocs(n *numbers, opt forms.Options) ([]doc, error) {
	f, err := j.extension()
	if err != nil {
		return nil, err
	}
	if _, why := j.revision("f4868"); why != "" {
		return nil, apperr.Conflict("%s.", upperFirst(why))
	}
	res, err := forms.Assemble(j.ctx, j.year, []forms.Instance{j.instance(f, n)}, opt)
	if err != nil {
		return nil, pdfError(err)
	}
	return []doc{{forms.Document{Title: "Form 4868", PDF: res.PDF}, res.Pages}}, nil
}

// pdfError is a PDF that couldn't be made (final-ux 3.10: "The PDF couldn't be
// made: <reason>. Nothing was saved."). The reason comes from the PDF
// library or the field maps, never from the values printed.
func pdfError(err error) error {
	log.Printf("print: the PDF couldn't be made: %v", err)
	return apperr.New(http.StatusInternalServerError, apperr.CodeInternal, "The PDF couldn't be made: %s. Nothing was saved.", strings.TrimSuffix(err.Error(), "."))
}

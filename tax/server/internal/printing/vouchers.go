package printing

import (
	"fmt"
	"time"

	"seriextax/internal/apperr"
	"seriextax/internal/calc"
	"seriextax/internal/engine"
	"seriextax/internal/filing"
	"seriextax/internal/forms"
	"seriextax/internal/model"
)

// The Payments file (final-ux 9.3 and 9.4): Form 1040-V when the return
// shows an amount owed, this year's Form 1040-ES vouchers whose due date is
// still ahead, and next year's vouchers as the household chose them (none,
// the safe amount in four parts, or amounts it chooses). Each year's
// vouchers need that year's Form 1040-ES; only the voucher pages print, and
// a voucher whose date has passed stays empty.

// vouchers fills the name, number and address of each 1040-ES voucher that
// has an amount (a past voucher on the same page stays empty).
func (j *job) vouchers(x fill, n *numbers) {
	for k := 1; k <= 4; k++ {
		pre := fmt.Sprintf("voucher%d.", k)
		if x.in.Lines[pre+"amount"] <= 0 {
			continue
		}
		j.nameAndAddress(x, pre)
		x.text(pre+"ssn", n.ssnOf(model.PersonTaxpayer))
		if j.hh.joint() {
			x.text(pre+"spouse.ssn", n.ssnOf(model.PersonSpouse))
		}
	}
}

// voucherPages are the pages of a Form 1040-ES revision that hold the
// vouchers with an amount.
func voucherPages(rev *forms.Revision, in forms.Instance) []int {
	var pages []int
	for k := 1; k <= 4; k++ {
		key := fmt.Sprintf("voucher%d.amount", k)
		if in.Lines[key] <= 0 {
			continue
		}
		if f, ok := rev.Field(key); ok && !containsInt(pages, f.Page) {
			pages = append(pages, f.Page)
		}
	}
	return pages
}

func containsInt(list []int, v int) bool {
	for _, x := range list {
		if x == v {
			return true
		}
	}
	return false
}

// dueStatus is how sure a due date of the filing package is, and words for
// it ("" when final).
func dueStatus(d filing.Due) string {
	switch d.Status {
	case filing.Draft:
		return "the date is from the " + d.Source.Title
	case filing.PriorYear:
		return "the date is from last year's IRS document; check it again when this year's is published"
	case filing.Derived:
		return "the date is worked out from the law (" + d.Rule.At + "); the IRS hasn't printed it yet"
	}
	return ""
}

// dueWords writes a due date with the days left and, when it isn't final, how
// sure it is.
func (j *job) dueWords(d filing.Due) string {
	w := daysLeftWords(j.today, d.Date.Time)
	if s := dueStatus(d); s != "" {
		w += " · " + s
	}
	return w
}

// nextYearChoice is the voucher choice of a save: the request's, else the
// one saved in the print section.
func (j *job) nextYearChoice(req *engine.VoucherChoice) (string, [4]int64, error) {
	saved := j.print().Vouchers
	var amounts [4]int64
	if req == nil {
		choice := saved.Choice
		if choice == "" {
			choice = "safe"
		}
		for k, c := range []model.Cents{saved.Amount1, saved.Amount2, saved.Amount3, saved.Amount4} {
			amounts[k] = dollarsOf(int64(c))
		}
		return choice, amounts, nil
	}
	switch req.Kind {
	case "none", "safe":
		return req.Kind, amounts, nil
	case "chosen":
	default:
		return "", amounts, apperr.Validation("vouchers.kind", "Choose the vouchers: none, the safe amount, or amounts you choose.")
	}
	rows := j.nextYearRows([4]int64{})
	var ahead []int
	for _, r := range rows {
		if r.Ahead {
			ahead = append(ahead, r.N)
		}
	}
	if len(req.Amounts) != len(ahead) {
		return "", amounts, apperr.Validation("vouchers.amounts", "Give one amount for each of the %d vouchers still ahead.", len(ahead))
	}
	for i, n := range ahead {
		a := req.Amounts[i]
		if a < 0 || a > 100_000_000 {
			return "", amounts, apperr.Validation(fmt.Sprintf("vouchers.amounts.%d", i), "An amount must be zero or more, in whole dollars.")
		}
		amounts[n-1] = a
	}
	return "chosen", amounts, nil
}

// nextYearRows are next year's four installments: the safe amount the
// calculator worked out, the chosen amount, the due date and whether it is
// still ahead.
func (j *job) nextYearRows(chosen [4]int64) []engine.VoucherRow {
	next := j.year + 1
	dd, err := filing.Dates(next)
	rows := make([]engine.VoucherRow, 0, 4)
	for k := 1; k <= 4; k++ {
		r := engine.VoucherRow{N: k, Amount: j.line(fmt.Sprintf("ws.es.next.voucher.%d", k)), Chosen: chosen[k-1]}
		var due time.Time
		if err == nil {
			d := dd.Estimates[k-1]
			due, r.Status = d.Date.Time, string(d.Status)
			r.Words = j.dueWords(d)
		} else if t := day(j.text(fmt.Sprintf("ws.es.next.due.%d", k))); !t.IsZero() {
			due, r.Status = t, string(filing.Derived)
			r.Words = daysLeftWords(j.today, t)
		}
		if !due.IsZero() {
			r.Due = due.Format(time.DateOnly)
			r.Ahead = daysLeft(j.today, due) >= 0
		}
		rows = append(rows, r)
	}
	return rows
}

// thisYearRows are this year's installments still ahead, with what to pay.
func (j *job) thisYearRows() []engine.VoucherRow {
	dd, err := filing.Dates(j.year)
	rows := []engine.VoucherRow{}
	f := j.run.Calc.Form("f1040")
	if f == nil {
		return rows
	}
	for k := 1; k <= 4; k++ {
		amount, ok := f.Lines[fmt.Sprintf("ws.es.voucher.%d", k)]
		if !ok {
			continue // the date has passed
		}
		r := engine.VoucherRow{N: k, Amount: amount, Ahead: true, Due: f.Text[fmt.Sprintf("ws.es.due.%d", k)]}
		if err == nil {
			d := dd.Estimates[k-1]
			r.Due, r.Status, r.Words = d.Date.Format(time.DateOnly), string(d.Status), j.dueWords(d)
		}
		rows = append(rows, r)
	}
	return rows
}

// voucherInfo is what the screen needs to choose the vouchers.
func (j *job) voucherInfo() *engine.VoucherInfo {
	if j.planningYear() || j.priorYear() || j.what == WhatPlan {
		return nil
	}
	choice, chosen, _ := j.nextYearChoice(nil)
	next := j.year + 1
	v := &engine.VoucherInfo{Choice: choice, ThisYear: j.thisYearRows(), NextYear: next, Next: j.nextYearRows(chosen),
		Applied: j.line("36"), Rule: j.text("ws.es.next.rule")}
	_, err := forms.Lookup(next, "f1040es")
	v.FormOut = err == nil
	v.Words = j.nextYearWords(v, choice, chosen)
	return v
}

// nextYearWords sums up next year's vouchers.
func (j *job) nextYearWords(v *engine.VoucherInfo, choice string, chosen [4]int64) string {
	next := j.year + 1
	if !v.FormOut {
		return fmt.Sprintf("Waiting for the %d Form 1040-ES; the IRS usually posts it in January.", next)
	}
	var due []string
	var total int64
	for _, r := range v.Next {
		a := r.Amount
		if choice == "chosen" {
			a = r.Chosen
		}
		if r.Ahead && a > 0 && choice != "none" {
			due = append(due, fmt.Sprintf("%s by %s", money(a), dateWords(day(r.Due))))
			total += a
		}
	}
	switch {
	case choice == "none":
		return fmt.Sprintf("%d estimated vouchers: none chosen.", next)
	case len(due) == 0 && choice == "safe":
		return fmt.Sprintf("%d estimated vouchers: none needed. Your withholding covers the safe amount (%s).", next, v.Rule)
	case len(due) == 0:
		return fmt.Sprintf("%d estimated vouchers: none (no amount chosen for a date still ahead).", next)
	}
	return fmt.Sprintf("%d estimated vouchers: %s.", next, joinAnd(due))
}

// payments is what the Payments file holds: the forms and the words of its
// row in the package.
type payments struct {
	thisYear []forms.Instance // Form 1040-V and this year's Form 1040-ES (the voucher pages)
	next     *forms.Instance  // next year's Form 1040-ES vouchers
	nextRev  *forms.Revision
	words    []string
}

// payments gathers the Payments file of a print.
func (j *job) payments(n *numbers, req *engine.VoucherChoice) (*payments, error) {
	_, own := j.forms()
	out := &payments{}
	owed := j.line("37")
	dd, derr := filing.Dates(j.year)
	if v := own["f1040v"]; len(v) > 0 {
		in := j.instance(v[0], n)
		out.thisYear = append(out.thisYear, in)
		due := "the due date"
		if derr == nil {
			due = dateWords(dd.File.Date.Time)
		}
		out.words = append(out.words, fmt.Sprintf("Form 1040-V for the %s you owe, due %s. You can pay online at IRS.gov/payments instead; then don't mail a voucher.",
			money(in.Lines["3"]), due))
	} else if owed > 0 {
		out.words = append(out.words, "No Form 1040-V: you chose to pay online.")
	} else if j.line("34") > 0 {
		out.words = append(out.words, "Payments: none needed (a refund).")
	} else {
		out.words = append(out.words, "Payments: none needed.")
	}
	if es := own["f1040es"]; len(es) > 0 {
		in := j.instance(es[0], n)
		if rev, err := forms.Lookup(j.year, "f1040es"); err == nil {
			in.Pages = voucherPages(rev, in)
		}
		if len(in.Pages) > 0 {
			out.thisYear = append(out.thisYear, in)
			var due []string
			for _, r := range j.thisYearRows() {
				if r.Amount > 0 {
					due = append(due, fmt.Sprintf("voucher %d, %s by %s", r.N, money(r.Amount), dateWords(day(r.Due))))
				}
			}
			out.words = append(out.words, fmt.Sprintf("%d estimated tax still ahead: %s.", j.year, joinAnd(due)))
		}
	}
	choice, chosen, err := j.nextYearChoice(req)
	if err != nil {
		return nil, err
	}
	info := j.voucherInfo()
	if info == nil {
		return out, nil
	}
	info.Choice = choice
	for i := range info.Next {
		info.Next[i].Chosen = chosen[i]
	}
	out.words = append(out.words, j.nextYearWords(info, choice, chosen))
	if !info.FormOut || choice == "none" {
		return out, nil
	}
	rev, err := forms.Lookup(j.year+1, "f1040es")
	if err != nil {
		return out, nil
	}
	in := forms.Instance{Form: "f1040es", Lines: map[string]int64{}, Text: map[string]string{}, Checks: map[string]bool{}}
	for _, r := range info.Next {
		a := r.Amount
		if choice == "chosen" {
			a = r.Chosen
		}
		if r.Ahead && a > 0 {
			in.Lines[fmt.Sprintf("voucher%d.amount", r.N)] = a
		}
	}
	if len(in.Lines) == 0 {
		return out, nil
	}
	j.vouchers(fill{in: &in, rev: rev}, n)
	in.Pages = voucherPages(rev, in)
	out.next, out.nextRev = &in, rev
	return out, nil
}

// needed reports whether the Payments file has anything to print.
func (pm *payments) needed() bool { return len(pm.thisYear) > 0 || pm.next != nil }

// pages is the number of pages the Payments file prints.
func (pm *payments) pages(year int) int {
	n := 0
	for _, in := range pm.thisYear {
		if rev, err := forms.Lookup(year, in.Form); err == nil {
			if len(in.Pages) > 0 {
				n += len(in.Pages)
			} else {
				n += len(rev.PrintPages)
			}
		}
	}
	if pm.next != nil {
		n += len(pm.next.Pages)
	}
	return n
}

// extension is Form 4868 of the return: the calculator's when the household
// asked for it in Details, else figured for this file (the same return with
// the extension asked for).
func (j *job) extension() (*calc.Form, error) {
	_, own := j.forms()
	if f := own["f4868"]; len(f) > 0 {
		return f[0], nil
	}
	ext := j.print().Extension
	res, err := j.run.Alt(func(in *calc.Input) {
		in.PaymentForms.Extension.Request = true
		in.PaymentForms.Extension.OutOfCountry = ext.OutOfCountry
		if ext.Paying > 0 {
			in.PaymentForms.Extension.Paying = &calc.Amount{Cents: int64(ext.Paying)}
		}
	})
	if err != nil {
		return nil, err
	}
	if f := res.Form("f4868"); f != nil {
		return f, nil
	}
	return nil, apperr.Conflict("Form 4868 could not be figured for this return.")
}

// extensionWords is the Extension file's row: when to file it, where to mail
// it, and that it gives more time to file, not to pay (final-ux 9.6).
func (j *job) extensionWords(f *calc.Form) string {
	dd, err := filing.Dates(j.year)
	if err != nil {
		return "An extension gives more time to file, not to pay."
	}
	file := dateWords(dd.File.Date.Time)
	w := fmt.Sprintf("File it by %s. An extension gives more time to file, not to pay: interest and penalties run on tax not paid by %s. The extended date is %s.",
		file, shortDateWords(dd.File.Date.Time), dateWords(dd.Extended.Date.Time))
	if s := dueStatus(dd.Extended); s != "" {
		w += " (Dates " + s + ".)"
	}
	if place := j.hh.place(); place != "" {
		paying := f != nil && f.Lines["7"] > 0
		if m, err := filing.ExtensionAddress(j.year, place, paying); err == nil {
			w += " Mail it to: " + m.Address.OneLine() + "."
			if m.Note != "" {
				w += " " + m.Note
			}
		}
	}
	return w
}

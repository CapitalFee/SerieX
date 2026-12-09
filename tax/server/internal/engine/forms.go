package engine

import (
	"fmt"
	"sort"
	"sync"
	"time"

	"seriextax/internal/filing"
	"seriextax/internal/forms"
)

// extraForms are forms the calculator attaches that the forms catalog does
// not list in this version (Schedule EIC has no IRS field map yet).
var extraForms = []forms.FormInfo{
	{ID: "f1040sei", Title: "Schedule EIC (Form 1040)", Name: "Earned Income Credit", Sequence: "43", Attached: true},
}

// formInfo describes a form: from the forms catalog, else from extraForms.
func formInfo(id string) (forms.FormInfo, bool) {
	if info, ok := forms.Info(id); ok {
		return info, true
	}
	for _, info := range extraForms {
		if info.ID == id {
			return info, true
		}
	}
	return forms.FormInfo{}, false
}

// knownForms lists every form: Form 1040, the attached forms in the order of
// their attachment sequence numbers, then the forms kept apart (1040-V,
// 1040-ES, 4868).
func knownForms() []forms.FormInfo {
	all := append(forms.Known(), extraForms...)
	sort.SliceStable(all, func(i, j int) bool {
		if all[i].Attached != all[j].Attached {
			return all[i].Attached
		}
		return seqOrder(all[i]) < seqOrder(all[j])
	})
	return all
}

// seqOrder turns an attachment sequence number into a sort key: "" (Form
// 1040) first, "12" before "12A" before "17".
func seqOrder(info forms.FormInfo) int {
	if !info.Attached || info.Sequence == "" {
		return -1
	}
	n, rest := leadingNumber(info.Sequence)
	if n < 0 {
		return 1 << 20
	}
	k := n * 10
	if rest != "" {
		k += int(rest[0]-'A') + 1
	}
	return k
}

// fileOf is the file a form is printed in (final-ux 9.1, 9.3): "return"
// for the forms mailed with the return, "payments" for Form 1040-V and the
// Form 1040-ES vouchers, "extension" for Form 4868.
func fileOf(id string) string {
	switch id {
	case "f1040v", "f1040es":
		return "payments"
	case "f4868":
		return "extension"
	}
	return "return"
}

// formTab is the short name of a form id: "f1040sb" -> "Schedule B".
func formTab(id string) string {
	info, ok := formInfo(id)
	if !ok {
		return ""
	}
	return tabName(info.Title)
}

var checked = sync.OnceValue(func() time.Time {
	// the date the filing facts and sources were last checked against irs.gov
	if d, err := filing.Checked(); err == nil && !d.IsZero() {
		return d.Time
	}
	return time.Date(2026, time.November, 1, 0, 0, 0, 0, time.Local)
})

// checkedDate is when the year's sources were last checked.
func checkedDate() time.Time { return checked() }

// formsStatusWords says whether the year's IRS forms are final, drafts or
// not out (a planning year).
func formsStatusWords(year int) string {
	entries, err := forms.ForYear(year)
	if err != nil {
		return "forms: unknown"
	}
	drafts, finals, missing := 0, 0, 0
	for _, e := range entries {
		switch {
		case e.Missing != "":
			missing++
		case e.Status == "draft":
			drafts++
		default:
			finals++
		}
	}
	switch {
	case finals == 0 && drafts == 0:
		return "no IRS forms yet: planning only"
	case drafts > 0:
		return "forms: IRS drafts"
	}
	return "forms: final"
}

// whyIncluded says why the return includes a form ("Why it's included").
func whyIncluded(id string, a *assembler) string {
	switch id {
	case "f1040":
		return "The return itself."
	case "f1040s1":
		return "It lists the income and adjustments that Form 1040 lines 8 and 10 add up."
	case "f1040s1a":
		return "It figures the deductions for tips, overtime, car loan interest or people 65 and older."
	case "f1040s2":
		return "It lists the other taxes on the return."
	case "f1040s3":
		return "It lists the other credits and payments."
	case "f1040sa":
		return "Itemized deductions are larger than the standard deduction (or itemizing was chosen)."
	case "f1040sb":
		return "Needed because interest or ordinary dividends are over $1,500."
	case "f1040sd":
		return "Needed for sales of investments and capital gain distributions."
	case "f8949":
		return "It lists the sales that can't go straight to Schedule D."
	case "f1040s8":
		return "It figures the child tax credit and the credit for other dependents."
	case "f1040sc":
		return "It figures the profit of a business you run on your own."
	case "f1040sse":
		return "It figures the Social Security and Medicare tax on self-employment profit."
	case "f8889":
		return "Needed because money went into or out of a health savings account."
	case "f8606":
		return "Needed for after-tax IRA money or a Roth conversion."
	case "f5329":
		return "It figures an extra tax on a retirement or health savings account."
	case "f6251":
		return "The alternative minimum tax applies."
	case "f8959":
		return "Wages are over the 0.9% extra Medicare tax threshold."
	case "f8960":
		return "Income is over where the 3.8% tax on investment income starts."
	case "f2441":
		return "It figures the credit for child and dependent care."
	case "f8863":
		return "It figures the education credits."
	case "f8880":
		return "It figures the saver's credit."
	case "f8283":
		return "Gifts of items to charity are over $500."
	case "f2210":
		return "It figures the penalty for paying too little during the year."
	case "f8995", "f8995a":
		return "It figures the qualified business income deduction."
	case "f1040sei":
		return "It lists the children who qualify for the earned income credit."
	case "f1040v":
		return "The payment voucher, in the Payments file when you owe; never stapled to the return."
	case "f1040es":
		return "Next year's estimated tax vouchers, in the Payments file; not attached to the return."
	case "f4868":
		return "The extension request, in its own file."
	}
	if info, ok := formInfo(id); ok {
		return info.Name + "."
	}
	return ""
}

// unusedReason says why a figured form does not count.
func unusedReason(id string, a *assembler) string {
	if id == "f1040sa" {
		m := a.meterValues()
		if m.HasCashGifts && m.CashGifts > 0 {
			return fmt.Sprintf("Not used: the standard deduction plus cash gifts (%s) is larger than itemizing (%s).", money(m.StandardTotal), money(m.Itemized))
		}
		return fmt.Sprintf("Not used: the standard deduction (%s) is larger than itemizing (%s).", money(m.StandardTotal), money(m.Itemized))
	}
	return "Figured, but it doesn't change this return."
}

// unusedReasonShort is the reason on a box that lands on an unused form.
func unusedReasonShort(id string, a *assembler) string {
	if id == "f1040sa" {
		return "not used: the standard deduction is larger"
	}
	return "not used: the form it goes on doesn't count"
}

// notNeeded says why a form is not part of the return.
func notNeeded(id string, a *assembler) string {
	switch id {
	case "f1040s1":
		return "Not needed: no other income or adjustments."
	case "f1040s1a":
		return "Not needed: no tips, overtime, car loan interest or extra deduction for people 65 or older."
	case "f1040s2":
		return "Not needed: no other taxes."
	case "f1040s3":
		return "Not needed: no other credits or payments."
	case "f1040sa":
		return "Not needed: nothing to itemize."
	case "f1040sb":
		return "Not needed: taxable interest and ordinary dividends are each $1,500 or less."
	case "f1040sd":
		return "Not needed: no sales of investments that need it."
	case "f8949":
		if a.calc.Form("f1040sd") != nil {
			return "Not needed: every sale was reported with its cost and needs no changes, so it goes straight to Schedule D line 1a or 8a."
		}
		return "Not needed: no sales."
	case "f1040s8":
		return "Not needed: no child tax credit or credit for other dependents."
	case "f1040sc", "f1040sse", "f8995", "f8995a":
		return "Not needed: no self-employment income."
	case "f8889":
		return "Not needed: no health savings account money in or out."
	case "f8606":
		return "Not needed: no after-tax IRA money or Roth conversion."
	case "f5329":
		return "Not needed: no extra tax on a retirement or health savings account."
	case "f6251":
		return "Not needed: the alternative minimum tax doesn't apply."
	case "f8959":
		return "Not needed: wages are under the 0.9% extra Medicare tax threshold."
	case "f8960":
		return "Not needed: income is under where the 3.8% tax on investment income starts."
	case "f2441":
		return "Not needed: no child or dependent care costs."
	case "f8863":
		return "Not needed: no education credit on this return."
	case "f8880":
		return "Not needed: the saver's credit doesn't apply."
	case "f8283":
		return "Not needed: no gifts of items over $500 while itemizing."
	case "f2210":
		return "Not needed: no penalty for paying too little is expected."
	case "f1040sei":
		return "Not needed: no earned income credit with a qualifying child."
	}
	return "Not needed for this return."
}

// allForms lists every form a return can attach, with its state ("All forms").
func (a *assembler) allForms() {
	included := map[string]bool{}
	for _, f := range a.calc.Forms {
		included[f.ID] = true
	}
	unused := map[string]bool{}
	for _, f := range a.calc.Unused {
		unused[f.ID] = true
	}
	out := []FormState{}
	for _, info := range knownForms() {
		if !info.Attached {
			continue
		}
		s := FormState{ID: info.ID, Title: info.Title, Tab: tabName(info.Title)}
		switch {
		case included[info.ID]:
			s.State, s.Reason = "included", whyIncluded(info.ID, a)
		case unused[info.ID]:
			s.State, s.Reason = "unused", unusedReason(info.ID, a)
		default:
			s.State, s.Reason = "notNeeded", notNeeded(info.ID, a)
		}
		out = append(out, s)
	}
	a.res.AllForms = out
}

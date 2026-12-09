package calc

import (
	"fmt"
	"strings"
)

// Schedule 2 Part II input lines use the 2025 numbers; the 2026 draft moved
// them (fields-G1: Schedule 2 table).
var sched2Move2026 = map[string]string{
	"5": "16a", "6": "16b", "8": "5", "9": "17a", "14": "7", "15": "8", "16": "9", "19": "10", "20": "12",
	"17a": "13a", "17b": "13b", "17c": "13c", "17d": "13d", "17e": "13e", "17f": "13f", "17g": "13g", "17h": "13h",
	"17i": "13i", "17j": "13j", "17k": "13k", "17l": "13l", "17m": "13m", "17n": "13n", "17o": "13o", "17z": "13z",
	"17p": "19a", "17q": "19b",
}

// schedule2PartII fills the other taxes of Schedule 2 and Form 1040 lines
// 23 and 24.
func (r *ret) schedule2PartII() {
	s := r.s2
	y26 := r.y26()
	amts, types := lineInputs(r.in.OtherTaxes.Lines)
	ref := func(line string) string { return r.fref("Schedule 2", "line "+line) }
	v := r.s2v // keyed by the line printed on this year's form
	set := func(line string, d int64, e Explain) int64 {
		if d == 0 {
			return 0
		}
		v[line] += d
		r.put(s, line, v[line], e)
		return d
	}
	key := func(l2025 string) string {
		if y26 {
			if k, ok := sched2Move2026[l2025]; ok {
				return k
			}
		}
		return l2025
	}
	entered := func(l2025, label string) {
		if a, ok := amts[l2025]; ok && a.Cents != 0 {
			k := key(l2025)
			set(k, dollars(a.Cents), ex(label, "Amount figured on its own form and entered.", ref(k), in(label, a)))
			if t := types[l2025]; t != "" {
				r.text(s, k+".type", t)
			}
		}
	}

	set("4", r.seTax, ex("Self-employment tax", "From Schedule SE line 12.", ref("4")))
	entered("5", "Social security and Medicare tax on unreported tip income (Form 4137)")
	entered("6", "Uncollected social security and Medicare tax on wages (Form 8919)")

	// The 10% additional tax on early distributions. With distribution code 1
	// and no exception, it goes straight on Schedule 2 without Form 5329.
	early := r.form5329Tax
	if !r.form5329Filed {
		var base int64
		var ins []ExplainInput
		for _, d := range r.in.Retirement {
			codes := strings.ToUpper(d.Codes)
			if !hasCode(codes, "1") || d.EarlyException {
				if hasCode(codes, "1") && d.EarlyException && !hasModule(SlotOtherTaxes) {
					r.note(NoteUnsupported, "f5329", "", fmt.Sprintf("The distribution from %s qualifies for an exception to the 10%% additional tax; claiming it needs Form 5329, which is not figured yet, so no additional tax is charged.", d.Payer))
				}
				continue
			}
			taxable := d.Taxable.Cents
			if d.IRA || (d.TaxableNotDetermined && taxable == 0) {
				taxable = d.Gross.Cents
			}
			rolled := d.RolledOver.Cents
			taxable = max0(taxable - rolled - d.QCD.Cents)
			base += taxable
			ins = append(ins, in("Taxable early distribution, "+d.Payer, Amount{Cents: taxable, Src: d.Gross.Src}))
		}
		if base > 0 {
			early = mul(dollars(base), r.td.EarlyDistribution.Rate.Value)
			k := key("8")
			r.check(s, k+".no_5329", true)
			set(k, early, ex("Additional tax on early distributions", "10% of the taxable part of distributions before age 59½ with code 1 in box 7 (no Form 5329 needed).", r.iref("Instructions for Schedule 2, line 8 (2026: line 5)"), ins...))
			early = 0
		}
	}
	if early != 0 {
		set(key("8"), early, ex("Additional tax on IRAs and other tax-favored accounts", "From Form 5329.", ref(key("8"))))
	}
	if y26 && r.form5329Excess != 0 {
		set("18", r.form5329Excess, ex("Additional tax on excess contributions or accumulations", "From Form 5329.", ref("18")))
	} else if r.form5329Excess != 0 {
		set("8", r.form5329Excess, ex("Additional tax on excess contributions or accumulations", "From Form 5329.", ref("8")))
	}
	entered("9", "Household employment taxes (Schedule H)")
	if y26 {
		set("11", r.addlMedicareSE, ex("Additional Medicare Tax on self-employment income", "From Form 8959.", ref("11")))
		set("17b", r.addlMedicareWages, ex("Additional Medicare Tax on Medicare wages and RRTA compensation", "From Form 8959.", ref("17b")))
	} else {
		set("11", r.addlMedicareWages+r.addlMedicareSE, ex("Additional Medicare Tax", "From Form 8959 line 18.", ref("11")))
	}
	set(r.pick("12", "6"), r.niit, ex("Net investment income tax", "From Form 8960 line 17.", ref(r.pick("12", "6"))))

	// Uncollected social security and Medicare tax on tips and group-term life
	// insurance: W-2 box 12 codes A, B, M and N.
	var unc int64
	var uncIn []ExplainInput
	for _, w := range r.in.W2s {
		for _, b := range w.Box12 {
			switch strings.ToUpper(b.Code) {
			case "A", "B", "M", "N":
				unc += b.Amount.Cents
				uncIn = append(uncIn, in("W-2 box 12 code "+b.Code+", "+w.Employer, b.Amount))
			}
		}
	}
	set(r.pick("13", "17c"), dollars(unc), ex("Uncollected social security and Medicare tax on tips or group-term life insurance", "Form W-2 box 12 codes A, B, M and N.", ref(r.pick("13", "17c")), uncIn...))
	entered("14", "Interest on tax due on installment income from certain residential lots and timeshares")
	entered("15", "Interest on the deferred tax on gain from certain installment sales")
	entered("16", "Recapture of low-income housing credit")
	for _, l := range []string{"17a", "17b", "17e", "17f", "17g", "17h", "17i", "17j", "17k", "17l", "17m", "17n", "17o", "17z", "17p", "17q"} {
		entered(l, "Other additional tax (line "+key(l)+")")
	}
	entered("17c", "Additional tax on HSA distributions")
	entered("17d", "Additional tax on an HSA because you did not remain eligible")
	set(key("17c"), r.hsaExtraTax, ex("Additional tax on HSA distributions", "From Form 8889 Part II.", ref(key("17c"))))
	set(key("17d"), r.hsaTestingTax, ex("Additional tax on an HSA because you did not remain eligible", "From Form 8889 Part III.", ref(key("17d"))))
	entered("19", "Recapture of net EPE from Form 4255")
	entered("20", "Section 965 net tax liability installment (not added to the total)")

	var total int64
	if y26 {
		var l14 int64
		for _, k := range []string{"13a", "13b", "13c", "13d", "13e", "13f", "13g", "13h", "13i", "13j", "13k", "13l", "13m", "13n", "13o", "13z"} {
			l14 += v[k]
		}
		if l14 != 0 {
			r.put(s, "14", l14, ex("Total additional income taxes", "Add lines 13a through 13z.", ref("14")))
		}
		l15 := v["4"] + v["5"] + v["6"] + v["7"] + v["8"] + v["9"] + v["10"] + v["11"] + l14
		if l15 != 0 {
			r.put(s, "15", l15, ex("Additional income taxes", "Add lines 4 through 11 and line 14.", ref("15")))
		}
		v["16c"] = v["16a"] + v["16b"]
		if v["16c"] != 0 {
			r.put(s, "16c", v["16c"], ex("Total additional social security and Medicare tax", "Add lines 16a and 16b.", ref("16c")))
		}
		l17d := v["17a"] + v["17b"] + v["17c"]
		if l17d != 0 {
			r.put(s, "17d", l17d, ex("Total other employment taxes", "Add lines 17a through 17c.", ref("17d")))
		}
		l19c := v["19a"] + v["19b"]
		if l19c != 0 {
			r.put(s, "19c", l19c, ex("Interest from Form 8621", "Add lines 19a and 19b.", ref("19c")))
		}
		l20 := v["16c"] + l17d + v["18"] + l19c
		if l20 != 0 {
			r.put(s, "20", l20, ex("Additional employment and other taxes", "Add lines 16c, 17d, 18 and 19c.", ref("20")))
		}
		total = l15 + l20
	} else {
		v["7"] = v["5"] + v["6"]
		if v["7"] != 0 {
			r.put(s, "7", v["7"], ex("Total additional social security and Medicare tax", "Add lines 5 and 6.", ref("7")))
		}
		var l18 int64
		for _, k := range []string{"17a", "17b", "17c", "17d", "17e", "17f", "17g", "17h", "17i", "17j", "17k", "17l", "17m", "17n", "17o", "17p", "17q", "17z"} {
			l18 += v[k]
		}
		if l18 != 0 {
			r.put(s, "18", l18, ex("Total additional taxes", "Add lines 17a through 17z.", ref("18")))
		}
		total = v["4"] + v["7"] + v["8"] + v["9"] + v["11"] + v["12"] + v["13"] + v["14"] + v["15"] + v["16"] + l18 + v["19"]
	}
	if total != 0 {
		r.put(s, "21", total, ex("Total other taxes", r.pick("Add lines 4, 7 through 16, 18 and 19.", "Add lines 15 and 20."), ref("21")))
		r.attach(s)
		r.l23 = r.put(r.f1040, "23", total, ex("Other taxes, including self-employment tax", "Schedule 2 line 21.", r.fref("Form 1040", "line 23"), ln("Schedule 2 line 21", "f1040s2:21", total)))
	}
	r.l24 = r.l22 + r.l23
	r.put(r.f1040, r.pick("24", "24a"), r.l24, ex("Total tax", "Add lines 22 and 23.", r.fref("Form 1040", "line "+r.pick("24", "24a")), ln("Line 22", "f1040:22", r.l22), ln("Line 23", "f1040:23", r.l23)))
	if y26 {
		if a := r.in.OtherTaxes.Form1062; a.Cents != 0 {
			r.l24b = r.put(r.f1040, "24b", dollars(a.Cents), ex("Amount from Form 1062, line 15", "Entered as figured on Form 1062.", r.fref("Form 1040", "line 24b"), in("Form 1062", a)))
		}
		r.put(r.f1040, "24c", r.l24+r.l24b, ex("Total tax", "Add lines 24a and 24b.", r.fref("Form 1040", "line 24c")))
	}
	if !hasModule(SlotOtherTaxes) {
		r.otherTaxNotes()
	}
}

// otherTaxNotes flags the taxes of later forms that may apply.
func (r *ret) otherTaxNotes() {
	var medWages int64
	for _, w := range r.in.W2s {
		medWages += w.MedicareWages.Cents
	}
	if dollars(medWages) > 200000 {
		r.note(NoteUnsupported, "f8959", "", "Medicare wages are over $200,000: the Additional Medicare Tax (Form 8959) may apply, and so may the credit for the extra Medicare tax withheld; neither is figured yet.")
	}
	threshold := map[string]int64{"single": 200000, "mfj": 250000, "mfs": 125000, "hoh": 200000, "qss": 250000}[r.st]
	invest := r.l2b + r.l3b + max0(r.l7a)
	if r.agi > threshold && invest > 0 {
		r.note(NoteUnsupported, "f8960", "", fmt.Sprintf("Income is over $%d with investment income: the net investment income tax (Form 8960) may apply but is not figured yet.", threshold))
	}
}

// payments fills lines 25-26 and Schedule 3 Part II (it runs before the
// earned income credit and the additional child tax credit, which need it).
func (r *ret) payments() {
	f := r.f1040
	ref := func(line string) string { return r.fref("Form 1040", "line "+line) }
	var w2, w1099 int64
	var w2In, w1099In []ExplainInput
	for _, w := range r.in.W2s {
		w2 += w.FedWithheld.Cents
		w2In = append(w2In, in("W-2 box 2, "+w.Employer, w.FedWithheld))
	}
	add := func(label string, a Amount) {
		if a.Cents != 0 {
			w1099 += a.Cents
			w1099In = append(w1099In, in(label, a))
		}
	}
	for _, x := range r.in.Interest {
		add("1099-INT box 4, "+x.Payer, x.FedWithheld)
	}
	for _, x := range r.in.Dividends {
		add("1099-DIV box 4, "+x.Payer, x.FedWithheld)
	}
	for _, x := range r.in.Retirement {
		add("1099-R box 4, "+x.Payer, x.FedWithheld)
	}
	for _, x := range r.in.Unemployment {
		add("1099-G box 4, "+r.name(x.Owner), x.FedWithheld)
	}
	for _, x := range r.in.SocialSecurity {
		add("SSA-1099 box 6, "+r.name(x.Owner), x.FedWithheld)
	}
	for _, x := range r.in.Sales {
		add("1099-B box 4, "+x.Description, x.FedWithheld)
	}
	for _, x := range r.withheld1099 {
		add(x.Label, Amount{Cents: x.Cents, Src: x.Src})
	}
	if w2 != 0 {
		r.l25a = r.put(f, "25a", dollars(w2), ex("Federal income tax withheld on Forms W-2", "Box 2 of every Form W-2.", ref("25a"), w2In...))
	}
	if w1099 != 0 {
		r.l25b = r.put(f, "25b", dollars(w1099), ex("Federal income tax withheld on Forms 1099", "Box 4 of Forms 1099 (box 6 of Form SSA-1099).", ref("25b"), w1099In...))
	}
	other := dollars(r.in.Payments.OtherWithholding.Cents) + r.addlMedicareWithheld
	if other != 0 {
		r.l25c = r.put(f, "25c", other, ex("Federal income tax withheld on other forms", "Forms W-2G and others, plus Additional Medicare Tax withheld (Form 8959 line 24).", ref("25c"), in("Other withholding", r.in.Payments.OtherWithholding)))
	}
	r.put(f, "25d", r.l25a+r.l25b+r.l25c, ex("Total federal income tax withheld", "Add lines 25a through 25c.", ref("25d")))
	if est := r.in.Payments.Estimated; est.Cents != 0 {
		r.l26 = r.put(f, "26", dollars(est.Cents), ex("Estimated tax payments", "Estimated tax paid for the year and last year's overpayment applied to it.", ref("26"), in("Estimated payments", est)))
		r.text(f, "26.former_spouse_ssn", r.in.Payments.FormerSpouseSSN)
	}

	// Schedule 3 Part II.
	s := r.s3
	sref := func(line string) string { return r.fref("Schedule 3", "line "+line) }
	amts, types := lineInputs(r.in.Payments.Lines)
	v := r.s3v
	entered := func(line, label string) int64 {
		a, ok := amts[line]
		if !ok || a.Cents == 0 {
			return 0
		}
		v[line] = r.put(s, line, dollars(a.Cents), ex(label, "Amount figured on its own form and entered.", sref(line), in(label, a)))
		return v[line]
	}
	l9 := entered("9", "Net premium tax credit (Form 8962)")
	var l10 int64
	if a := r.in.Payments.ExtensionPayment; a.Cents != 0 {
		l10 = r.put(s, "10", dollars(a.Cents), ex("Amount paid with the request for an extension", "Paid with Form 4868 or by electronic payment.", sref("10"), in("Extension payment", a)))
	}
	r.excessSS = r.excessSocialSecurity()
	l12 := entered("12", "Credit for federal tax on fuels (Form 4136)")
	var l14 int64
	for _, k := range []string{"13a", "13b", "13c", "13d", "13e", "13z"} {
		if k == "13e" && !r.y26() {
			continue
		}
		l14 += entered(k, map[string]string{"13a": "Form 2439", "13b": "Section 1341 credit", "13c": "Net elective payment election amount", "13d": "Deferred amount of net 965 tax liability", "13e": "Section 1062 applicable net tax liability", "13z": "Other refundable credits"}[k])
	}
	r.text(s, "13z.type", types["13z"])
	if l14 != 0 {
		r.put(s, "14", l14, ex("Total other payments or refundable credits", "Add lines 13a through 13z.", sref("14")))
	}
	l15 := l9 + l10 + r.excessSS + l12 + l14
	if l15 != 0 {
		r.put(s, "15", l15, ex("Other payments and refundable credits", "Add lines 9 through 12 and 14.", sref("15")))
		r.attach(s)
		r.l31 = l15
	}
}

// excessSocialSecurity is Schedule 3 line 11: per person, social security
// tax withheld by more than one employer over the yearly maximum. Tax one
// employer withheld over the maximum is not counted (the employer refunds it)
// (2025 Instructions for Form 1040, Schedule 3 line 11, p. 117).
func (r *ret) excessSocialSecurity() int64 {
	p := r.td.Payroll
	maxTax := p.SSRate.Value.Mul(int64(p.SSWageBase.Value)) // cents
	var credit int64
	var ins []ExplainInput
	for _, o := range []Owner{Taxpayer, Spouse} {
		var capped int64
		employers := r.ssByEmployer(o) // one cap per employer (excess_ss.go)
		n := len(employers)
		for _, e := range employers {
			capped += min64(e.cents, maxTax)
			ins = append(ins, e.inputs...)
			if e.cents > maxTax {
				r.note(NoteAssumption, "f1040s3", "11", fmt.Sprintf("%s withheld more social security tax than the yearly maximum; ask that employer to refund the excess (it is not a credit on the return).", e.name))
			}
		}
		if n > 1 && capped > maxTax {
			credit += capped - maxTax
		}
	}
	if credit == 0 {
		return 0
	}
	return r.put(r.s3, "11", dollars(credit), ex("Excess social security tax withheld", fmt.Sprintf("For each person with more than one employer: social security tax withheld (at most %s per employer) over the yearly maximum of %s.", centsText(maxTax), centsText(maxTax)), r.iref("Instructions for Form 1040, Schedule 3 line 11"), ins...))
}

func centsText(c int64) string { return fmt.Sprintf("$%d.%02d", c/100, c%100) }

// refundOrOwed fills lines 27a-37.
func (r *ret) refundOrOwed() {
	f := r.f1040
	if !hasModule(SlotRefundableCredits) && r.l1z+max0(r.businessIncome) > 0 && r.agi < 70000 && r.st != "mfs" {
		r.note(NoteUnsupported, "f1040", "27a", "The earned income credit may apply to this return but is not figured yet.")
	}
	ref := func(line string) string { return r.fref("Form 1040", "line "+line) }
	if r.eic != 0 {
		r.l27a = r.put(f, "27a", r.eic, ex("Earned income credit", "From the earned income credit worksheets.", ref("27a"), r.eicIn...))
	}
	if r.refundableAOTC != 0 {
		r.l29 = r.put(f, "29", r.refundableAOTC, ex("Refundable American opportunity credit", "From Form 8863 line 8.", ref("29"), ln("Form 8863 line 8", "f8863:8", r.refundableAOTC)))
	}
	if a := r.in.Payments.AdoptionCredit; a.Cents != 0 {
		r.l30 = r.put(f, "30", dollars(a.Cents), ex("Refundable adoption credit", "From Form 8839 line 13.", ref("30"), in("Form 8839", a)))
	}
	if r.l31 != 0 {
		r.put(f, "31", r.l31, ex("Amount from Schedule 3, line 15", "Other payments and refundable credits.", ref("31"), ln("Schedule 3 line 15", "f1040s3:15", r.l31)))
	}
	r.l32 = r.l27a + r.l28 + r.l29 + r.l30 + r.l31
	r.put(f, r.pick("32", "32a"), r.l32, ex("Total other payments and refundable credits", "Add lines 27a, 28, 29, 30 and 31.", ref(r.pick("32", "32a"))))
	refundable := r.l32
	if r.y26() {
		r.put(f, "32c", r.l32-r.l32b, ex("Payments and refundable credits after Schedule 3-A", "Line 32a less line 32b (Schedule 3-A is a proposed rule and is not applied).", ref("32c")))
		refundable = r.l32 - r.l32b
	}
	r.l33 = r.put(f, "33", r.l25a+r.l25b+r.l25c+r.l26+refundable, ex("Total payments", r.pick("Add lines 25d, 26 and 32.", "Add lines 25d, 26 and 32c."), ref("33")))
	total := r.l24 + r.l24b
	if r.l33 > total {
		r.l34 = r.put(f, "34", r.l33-total, ex("Amount overpaid", "Line 33 less the total tax.", ref("34")))
		applied := min64(dollars(r.in.Payments.AppliedToNextYear.Cents), r.l34)
		if applied > 0 {
			r.l36 = r.put(f, "36", applied, ex("Overpayment applied to next year's estimated tax", "The part of line 34 you choose to apply.", ref("36")))
		}
		r.l35a = r.put(f, "35a", r.l34-r.l36, ex("Refund", "Line 34 less line 36.", ref("35a")))
		r.check(f, "35a.form_8888", r.in.Payments.Form8888)
	} else if total > r.l33 {
		r.l37 = r.put(f, "37", total-r.l33, ex("Amount you owe", "The total tax less line 33.", ref("37")))
	}
}

// finish writes what is left once every line is known.
func (r *ret) finish() {
	if r.penalty != 0 {
		// The penalty is added to the amount owed, or taken from the refund
		// (2025 Instructions for Form 1040, line 38).
		f := r.f1040
		r.l38 = r.put(f, "38", r.penalty, ex("Estimated tax penalty", "From Form 2210.", r.fref("Form 1040", "line 38")))
		switch {
		case r.l37 > 0:
			r.l37 += r.l38
			r.put(f, "37", r.l37, ex("Amount you owe", "The total tax less line 33, plus the estimated tax penalty on line 38.", r.fref("Form 1040", "line 37")))
		case r.l34 > r.l38:
			r.l34 -= r.l38
			r.l35a = max0(r.l34 - r.l36)
			r.put(f, "34", r.l34, ex("Amount overpaid", "Line 33 less the total tax, less the estimated tax penalty on line 38.", r.fref("Form 1040", "line 34")))
			r.put(f, "35a", r.l35a, ex("Refund", "Line 34 less line 36.", r.fref("Form 1040", "line 35a")))
		default:
			owed := r.l38 - r.l34
			for _, k := range []string{"34", "35a", "36"} {
				delete(f.Lines, k)
				delete(f.Explain, k)
			}
			r.l34, r.l35a, r.l36 = 0, 0, 0
			r.l37 = r.put(f, "37", owed, ex("Amount you owe", "The estimated tax penalty on line 38 less the overpayment.", r.fref("Form 1040", "line 37")))
		}
	}
	r.carryoverToNextYear()
	r.filingStatusBoxes()
}

func (r *ret) filingStatusBoxes() {
	r.check(r.f1040, "filing_status."+r.st, true)
	if r.st == "mfs" && r.in.LivedApartAllYear {
		r.check(r.f1040, "lived_apart_from_spouse", true)
	}
}

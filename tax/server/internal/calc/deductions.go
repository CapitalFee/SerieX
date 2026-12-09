package calc

import (
	"fmt"

	"seriextax/internal/taxdata"
)

// deductions fills lines 12a-15: the standard deduction (or Schedule A), the
// 2026 charitable deduction for people who do not itemize (12f), the
// Schedule 1-A deduction, the qualified business income deduction (slot) and
// taxable income.
func (r *ret) deductions() {
	f := r.f1040
	r.stdDed = r.standardDeduction()
	markA := len(r.notes)
	itemized := r.scheduleA() // before the 2026 overall limit
	notesA := append([]Note(nil), r.notes[markA:]...)
	r.notes = r.notes[:markA]
	r.itemized = itemized

	l12f := r.nonItemizerCharity()
	stdTotal := r.stdDed + l12f

	// The qualified business income deduction depends on the choice, so each
	// branch runs the QBI slot with its own taxable income before QBI.
	type branch struct {
		ded, qbi, ti int64
		forms        []*Form
		notes        []Note
	}
	runQBI := func(tiBefore int64) (int64, []*Form, []Note) {
		if !hasModule(SlotQBI) {
			return 0, nil, nil
		}
		markF, markN := len(r.forms), len(r.notes)
		r.tiBeforeQBI = max0(tiBefore)
		r.qbi = 0
		r.run(SlotQBI)
		forms := append([]*Form(nil), r.forms[markF:]...)
		notes := append([]Note(nil), r.notes[markN:]...)
		r.forms, r.notes = r.forms[:markF], r.notes[:markN]
		return r.qbi, forms, notes
	}
	var std, itm branch
	std.ded = stdTotal
	std.qbi, std.forms, std.notes = runQBI(r.agi - stdTotal - r.s1aTotal)
	std.ti = max0(r.agi - std.ded - r.s1aTotal - std.qbi)

	itm.qbi, itm.forms, itm.notes = runQBI(r.agi - itemized - r.s1aTotal)
	itm.ded = r.overallLimit(itemized, itm.qbi)
	itm.ti = max0(r.agi - itm.ded - r.s1aTotal - itm.qbi)
	r.itemized = itm.ded

	forced := r.st == taxdata.MFS && r.in.SpouseItemizes
	elect := r.in.Itemized.ElectItemize
	r.itemizing = itemized > 0 && (forced || elect || itm.ti < std.ti)
	chosen := std
	if r.itemizing {
		// Schedule A's notes matter only when it is used.
		r.notes = append(r.notes, notesA...)
		chosen = itm
		r.attach(r.sa)
		r.check(r.sa, r.pick("18", "19"), elect && itm.ded < stdTotal)
		r.l12e = r.put(f, "12e", itm.ded, ex("Itemized deductions", "Schedule A total; it is more than the standard deduction"+map[bool]string{true: " (or itemizing is required or chosen)", false: ""}[forced || elect]+".", r.fref("Form 1040", "line 12e"),
			ln("Schedule A total", "f1040sa:"+r.pick("17", "18"), itm.ded), ln("Standard deduction for comparison", "f1040:ws.std", stdTotal)))
		if forced {
			r.note(NoteAssumption, "f1040", "12e", "Married filing separately and the spouse itemizes, so this return must itemize too.")
		}
	} else {
		r.l12e = r.put(f, "12e", r.stdDed, ex("Standard deduction", "The standard deduction for the filing status, age and blindness; it is more than the itemized deductions.", r.fref("Form 1040", "line 12e"),
			ln("Standard deduction", "f1040:ws.std", r.stdDed), ln("Itemized deductions for comparison", "", itemized)))
		if l12f > 0 {
			r.l12f = r.put(f, "12f", l12f, ex("Charitable deduction for people who do not itemize", "Cash gifts to qualified charities (not donor-advised funds or supporting organizations), up to $1,000 ($2,000 on a joint return).", r.fref("Form 1040", "line 12f"), in("Cash gifts that count", Amount{Cents: r.in.Itemized.Charity.Cash50.Cents - r.in.Itemized.Charity.NotForLine12f.Cents})))
		}
	}
	r.put(f, "ws.std", r.stdDed, ex("Standard deduction", "Basic amount plus the amounts for age 65 or blindness (or the dependent worksheet).", r.iref("Instructions for Form 1040, line 12e")))
	r.forms = append(r.forms, chosen.forms...)
	r.notes = append(r.notes, chosen.notes...)
	r.qbi = chosen.qbi

	if r.s1aTotal != 0 {
		r.put(f, r.pick("13b", "13a"), r.s1aTotal, ex("Additional deductions from Schedule 1-A", "Schedule 1-A total (tips, overtime, car loan interest, seniors).", r.fref("Form 1040", "line "+r.pick("13b", "13a")), ln("Schedule 1-A", "f1040s1a:"+r.pick("38", "44"), r.s1aTotal)))
	}
	if r.qbi != 0 {
		r.put(f, r.pick("13a", "13b"), r.qbi, ex("Qualified business income deduction", "From Form 8995 or Form 8995-A.", r.fref("Form 1040", "line "+r.pick("13a", "13b"))))
	}
	r.l14 = r.l12e + r.l12f + r.s1aTotal + r.qbi
	r.put(f, "14", r.l14, ex("Total deductions", r.pick("Add lines 12e, 13a and 13b.", "Add lines 12e, 12f, 13a and 13b."), r.fref("Form 1040", "line 14"),
		ln("Line 12e", "f1040:12e", r.l12e), ln("Line 12f", "f1040:12f", r.l12f), ln("Schedule 1-A", "", r.s1aTotal), ln("Qualified business income", "", r.qbi)))
	r.ti = r.put(f, "15", max0(r.agi-r.l14), ex("Taxable income", "Line 11b less line 14; if zero or less, 0.", r.fref("Form 1040", "line 15"), ln("Line 11b", "f1040:11b", r.agi), ln("Line 14", "f1040:14", -r.l14)))
	r.kiddieTaxNote()
}

// standardDeduction figures line 12e's standard deduction with the boxes on
// lines 12a-12d and, for dependents, the Standard Deduction Worksheet for
// Dependents (2025 Instructions for Form 1040, p. 35).
func (r *ret) standardDeduction() int64 {
	f := r.f1040
	sd := r.td.Standard
	st := r.st
	r.check(f, "12a.you", r.in.TaxpayerCanBeClaimed)
	r.check(f, "12a.spouse", r.joint() && r.in.SpouseCanBeClaimed)
	if st == taxdata.MFS && r.in.SpouseItemizes {
		r.check(f, "12b", true)
		r.note(NoteAssumption, "f1040", "12b", "Married filing separately and the spouse itemizes: the standard deduction is zero.")
		return 0
	}
	if r.in.DualStatusAlien {
		r.check(f, "12c", true)
		r.note(NoteAssumption, "f1040", "12c", "A dual-status alien gets no standard deduction.")
		return 0
	}
	cut := sd.Age65BornBefore.Value
	boxes := 0
	tick := func(key string, on bool) {
		if on {
			r.check(f, key, true)
			boxes++
		}
	}
	tick("12d.you_born_before", r.counts65(&r.in.Taxpayer, cut))
	tick("12d.you_blind", r.in.Taxpayer.Blind)
	spouseBoxes := st == taxdata.MFJ || (st == taxdata.MFS && r.in.SpouseNoIncomeNotFiling)
	if spouseBoxes && r.in.Spouse != nil {
		tick("12d.spouse_born_before", r.counts65(r.in.Spouse, cut))
		tick("12d.spouse_blind", r.in.Spouse.Blind)
	}
	basic := usd(sd.Basic.Value.For(st))
	extra := usd(sd.Additional.Value.For(st))
	if !(r.in.TaxpayerCanBeClaimed || (r.joint() && r.in.SpouseCanBeClaimed)) {
		return basic + int64(boxes)*extra
	}
	// Standard Deduction Worksheet for Dependents.
	wref := r.iref("Instructions for Form 1040, Standard Deduction Worksheet for Dependents (p. 35)")
	earned := r.l1z + r.s1v["3"] + r.s1v["6"] + r.s1v["8r"] + r.s1v["8t"] + r.s1v["8u"] - r.seDeduction
	min := usd(sd.DependentMinimum.Value)
	addon := usd(sd.DependentEarnedIncomeAddOn.Value)
	r.put(f, "ws.stddep.1", int64(boxes), ex("Boxes checked for age 65 and blindness", "Count of the line 12d boxes.", wref))
	r.put(f, "ws.stddep.earned", earned, ex("Earned income", "Form 1040 line 1z plus Schedule 1 lines 3, 6, 8r, 8t and 8u, less Schedule 1 line 15.", wref,
		ln("Line 1z", "f1040:1z", r.l1z), ln("Schedule 1 line 3", "f1040s1:3", r.s1v["3"]), ln("Schedule 1 line 6", "f1040s1:6", r.s1v["6"]),
		ln("Schedule 1 line 8r", "f1040s1:8r", r.s1v["8r"]), ln("Schedule 1 line 8t", "f1040s1:8t", r.s1v["8t"]), ln("Schedule 1 line 8u", "f1040s1:8u", r.s1v["8u"]),
		ln("Schedule 1 line 15", "f1040s1:15", -r.seDeduction)))
	l2 := min
	if earned > min-addon {
		l2 = earned + addon
	}
	r.put(f, "ws.stddep.2", l2, ex("Earned income test", fmt.Sprintf("If earned income is more than $%d, earned income plus $%d; otherwise $%d.", min-addon, addon, min), wref))
	r.put(f, "ws.stddep.3", basic, ex("Basic standard deduction", "The amount for the filing status.", wref))
	l4a := r.put(f, "ws.stddep.4a", min64(l2, basic), ex("Dependent's basic standard deduction", "The smaller of line 2 or line 3.", wref))
	if boxes == 0 {
		return l4a
	}
	l4b := r.put(f, "ws.stddep.4b", int64(boxes)*extra, ex("Amount for age 65 and blindness", fmt.Sprintf("Line 1 times $%d.", extra), wref))
	return r.put(f, "ws.stddep.4c", l4a+l4b, ex("Standard deduction", "Add lines 4a and 4b.", wref))
}

// nonItemizerCharity is the 2026 charitable deduction for people who take the
// standard deduction (Form 1040 line 12f, IRC 170(p)).
func (r *ret) nonItemizerCharity() int64 {
	lim := usd(r.td.Itemized.NonItemizerCharity.Value.For(r.st))
	if lim == 0 {
		return 0
	}
	ch := r.in.Itemized.Charity
	cash := max0(dollars(ch.Cash50.Cents - ch.NotForLine12f.Cents))
	// The 60% of AGI limit on cash gifts still applies.
	return min64(cash, lim, mul(max0(r.agi), r.td.Itemized.CharityLimits.Value.Cash))
}

// kiddieTaxNote flags Form 8615 (tax at the parent's rate), which SerieX Tax
// does not figure.
func (r *ret) kiddieTaxNote() {
	if !r.in.TaxpayerCanBeClaimed || r.joint() {
		return
	}
	if age := r.ageAtYearEnd(r.in.Taxpayer.BirthDate); r.in.Taxpayer.BirthDate == "" || age >= 24 {
		return
	}
	unearned := r.l2b + r.l3b + max0(r.l7a) + r.l4b + r.l5b + r.l6b + r.s1v["7"]
	if limit := usd(r.td.Kiddie.UnearnedIncomeThreshold.Value); unearned > limit && r.ti > 0 {
		r.note(NoteUnsupported, "f1040", "16", fmt.Sprintf("Unearned income of $%d is more than $%d: Form 8615 (tax on a child's unearned income at the parent's rate) may apply. SerieX Tax does not figure it; the tax shown uses the child's own rates.", unearned, limit))
	}
}

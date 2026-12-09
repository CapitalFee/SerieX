package calc

import (
	"fmt"
	"time"

	"seriextax/internal/taxdata"
)

// adjustments fills Schedule 1 Part II, taxable social security (6b), total
// income (9), line 10 and the adjusted gross income (11a, 11b). The IRA
// deduction and taxable social security depend on each other; they follow
// Pub. 590-A Appendix B: social security figured without the IRA deduction
// sets the IRA income limit, then social security is figured again with it.
func (r *ret) adjustments() {
	r.incomeTotals()
	s := r.s1
	ref := func(line string) string { return r.fref("Schedule 1", "line "+line) }

	// Line 11: educator expenses, per eligible educator.
	limit := usd(r.td.Adjustments.EducatorLimit.Value)
	var educ int64
	var educIn []ExplainInput
	for _, e := range r.in.Adjustments.Educator {
		d := dollars(e.Amount.Cents)
		allowed := min64(d, limit)
		educ += allowed
		educIn = append(educIn, in("Educator expenses, "+r.name(e.Owner), e.Amount))
		if d > limit {
			msg := fmt.Sprintf("Educator expenses of %s are over the $%d limit; $%d is not deductible on Schedule 1.", r.name(e.Owner), limit, d-limit)
			if r.y26() {
				msg += " The excess can be an itemized deduction (Schedule A line 17k)."
			}
			r.note(NoteLimit, "f1040s1", "11", msg)
		}
	}
	if educ != 0 {
		r.s1v["11"] = r.put(s, "11", educ, ex("Educator expenses", fmt.Sprintf("Each eligible educator's expenses, up to $%d per educator.", limit), r.iref("Instructions for Form 1040, Schedule 1 line 11"), educIn...))
	}
	set := func(line string, d int64, e Explain) {
		if d != 0 {
			r.s1v[line] = r.put(s, line, d, e)
		}
	}
	ai := r.in.Adjustments
	set("12", dollars(ai.Line12.Cents), ex("Business expenses of reservists, performing artists and fee-basis officials", "From Form 2106.", ref("12"), in("Form 2106", ai.Line12)))
	set("13", r.hsaDeduction, ex("Health savings account deduction", "From Form 8889 line 13.", ref("13")))
	set("14", dollars(ai.MovingArmedForces.Cents), ex("Moving expenses (Armed Forces and, from 2026, the intelligence community)", "From Form 3903.", ref("14"), in("Form 3903", ai.MovingArmedForces)))
	r.check(s, "14.storage_only", ai.StorageOnly && ai.MovingArmedForces.Cents != 0)
	set("15", r.seDeduction, ex("Deductible part of self-employment tax", "From Schedule SE line 13.", ref("15")))
	set("16", r.seRetirement, ex("Self-employed SEP, SIMPLE and qualified plans", "Contributions for yourself, up to the self-employed limit.", ref("16")))
	set("17", r.seHealth, ex("Self-employed health insurance deduction", "Premiums up to the business's earned income.", ref("17")))
	var pen int64
	var penIn []ExplainInput
	for _, x := range r.in.Interest {
		if x.EarlyWithdrawalPenalty.Cents != 0 {
			pen += x.EarlyWithdrawalPenalty.Cents
			penIn = append(penIn, in("1099-INT box 2, "+x.Payer, x.EarlyWithdrawalPenalty))
		}
	}
	set("18", dollars(pen), ex("Penalty on early withdrawal of savings", "Form 1099-INT box 2.", ref("18"), penIn...))

	var alimony int64
	var alimonyIn []ExplainInput
	cutoff := r.td.Adjustments.AlimonyCutoff.Value.Time
	for _, a := range ai.AlimonyPaid {
		d, _ := time.Parse(time.DateOnly, a.AgreementDate)
		if d.After(cutoff) {
			r.note(NoteLimit, "f1040s1", "19a", "Alimony paid under an agreement made after 2018 is not deductible.")
			continue
		}
		alimony += a.Amount.Cents
		alimonyIn = append(alimonyIn, in("Alimony paid", a.Amount))
		if s.Text["19b"] == "" {
			r.text(s, "19b", a.RecipientSSN)
			r.text(s, "19c", usDate(a.AgreementDate))
		}
	}
	set("19a", dollars(alimony), ex("Alimony paid", "Alimony under agreements made on or before December 31, 2018.", ref("19a"), alimonyIn...))
	set("23", dollars(ai.ArcherMSA.Cents), ex("Archer MSA deduction", "From Form 8853.", ref("23"), in("Form 8853", ai.ArcherMSA)))
	var l25 int64
	var otherIn []ExplainInput
	for _, x := range ai.Other {
		key := x.Line
		if !validLine24(key) {
			r.note(NoteUnsupported, "f1040s1", x.Line, fmt.Sprintf("Schedule 1 has no line %q in Part II; the amount is left out.", x.Line))
			continue
		}
		r.s1v[key] += dollars(x.Amount.Cents)
		r.put(s, key, r.s1v[key], ex("Other adjustment", "Amount entered.", ref(key), in(x.Type, x.Amount)))
		if key == "24z" {
			r.text(s, "24z.type", x.Type)
		}
		l25 += dollars(x.Amount.Cents)
		otherIn = append(otherIn, in(key, x.Amount))
	}
	set("25", l25, ex("Total other adjustments", "Add lines 24a through 24z.", ref("25"), otherIn...))

	// Adjustments other than the IRA and student loan deductions.
	base := r.s1v["11"] + r.s1v["12"] + r.s1v["13"] + r.s1v["14"] + r.s1v["15"] + r.s1v["16"] + r.s1v["17"] + r.s1v["18"] + r.s1v["19a"] + r.s1v["23"] + r.s1v["25"]
	incomeNoSS := r.l1z + r.l2b + r.l3b + r.l4b + r.l5b + r.l7a + r.l8

	// IRA deduction (line 20).
	ira := r.iraDeduction(incomeNoSS, base)
	if ira != 0 {
		r.s1v["20"] = ira
	}
	r.check(s, "20.mfs_lived_apart", r.st == taxdata.MFS && r.in.LivedApartAllYear && ira != 0)
	// Form 8606 settles the taxable IRA amount once the deduction is known
	// (slot SlotIRADeduction); the social security worksheet uses it.
	if hasModule(SlotIRADeduction) {
		r.run(SlotIRADeduction)
		incomeNoSS = r.l1z + r.l2b + r.l3b + r.l4b + r.l5b + r.l7a + r.l8
	}

	// Taxable social security (line 6b) with lines 11-20, 23 and 25.
	if len(r.in.SocialSecurity) > 0 {
		r.l6b = r.taxableSocialSecurity(incomeNoSS, base+ira, "ws.ssb", true)
		r.put(r.f1040, "6b", r.l6b, ex("Taxable social security benefits", "Line 18 of the Social Security Benefits Worksheet.", r.iref("Instructions for Form 1040, Social Security Benefits Worksheet (p. 32)"), ln("Worksheet line 18", "f1040:ws.ssb.18", r.l6b)))
		if r.st == taxdata.MFS && r.in.LivedApartAllYear {
			r.check(r.f1040, "6d", true)
		}
	}
	r.totalIncome()

	// Student loan interest (line 21).
	sli := r.studentLoanInterest(base + ira)
	if sli != 0 {
		r.s1v["21"] = r.put(s, "21", sli, ex("Student loan interest deduction", "Line 9 of the Student Loan Interest Deduction Worksheet.", r.iref("Instructions for Form 1040, Student Loan Interest Deduction Worksheet (p. 99)"), ln("Worksheet line 9", "f1040:ws.sli.9", sli)))
	}

	l26 := base + ira + sli
	if l26 != 0 || r.anyLine(s, "11", "12", "13", "14", "15", "16", "17", "18", "19a", "20", "21", "23", "25") {
		r.s1v["26"] = r.put(s, "26", l26, ex("Adjustments to income", "Add lines 11 through 23 and 25.", ref("26"),
			ln("Lines 11-19a, 23 and 25", "", base), ln("Line 20 IRA deduction", "f1040s1:20", ira), ln("Line 21 student loan interest", "f1040s1:21", sli)))
		r.attach(s)
		r.l10 = r.put(r.f1040, "10", l26, ex("Adjustments to income", "Schedule 1 line 26.", r.fref("Form 1040", "line 10"), ln("Schedule 1 line 26", "f1040s1:26", l26)))
	}
	r.agi = r.put(r.f1040, "11a", r.l9-r.l10, ex("Adjusted gross income", "Line 9 less line 10.", r.fref("Form 1040", "line 11a"), ln("Line 9", "f1040:9", r.l9), ln("Line 10", "f1040:10", -r.l10)))
	r.put(r.f1040, "11b", r.agi, ex("Adjusted gross income", "The amount from line 11a.", r.fref("Form 1040", "line 11b"), ln("Line 11a", "f1040:11a", r.agi)))
}

func validLine24(l string) bool {
	switch l {
	case "24a", "24b", "24c", "24d", "24e", "24f", "24g", "24h", "24i", "24j", "24k", "24z":
		return true
	}
	return false
}

// taxableSocialSecurity runs the Social Security Benefits Worksheet. adj is
// the Schedule 1 adjustments the worksheet counts (lines 11-20, 23, 25). When
// write is false only the result is returned (the Appendix B first pass).
func (r *ret) taxableSocialSecurity(incomeNoSS, adj int64, prefix string, write bool) int64 {
	ssd := r.td.SocialSecurity
	f := r.f1040
	wref := r.iref("Instructions for Form 1040, Social Security Benefits Worksheet (p. 32)")
	put := func(line string, v int64, label, formula string, inputs ...ExplainInput) int64 {
		if write {
			r.put(f, prefix+"."+line, v, ex(label, formula, wref, inputs...))
		}
		return v
	}
	if r.ssBenefitsNegative {
		return 0
	}
	l1 := put("1", dollars(r.ssNetCents), "Net social security benefits", "Box 5 of all Forms SSA-1099 and RRB-1099.")
	l2 := put("2", mul(l1, ssd.FirstRate.Value), "Half of the benefits", "Line 1 times 50%.")
	l3 := put("3", incomeNoSS, "Other income", "Form 1040 lines 1z, 2b, 3b, 4b, 5b, 7a and 8.",
		ln("Line 1z", "f1040:1z", r.l1z), ln("Line 2b", "f1040:2b", r.l2b), ln("Line 3b", "f1040:3b", r.l3b), ln("Line 4b", "f1040:4b", r.l4b),
		ln("Line 5b", "f1040:5b", r.l5b), ln("Line 7a", "f1040:7a", r.l7a), ln("Line 8", "f1040:8", r.l8))
	l4 := put("4", r.l2a, "Tax-exempt interest", "Form 1040 line 2a.")
	l5 := put("5", l2+l3+l4, "Income that decides the taxable part", "Add lines 2, 3 and 4.")
	l6 := put("6", adj, "Adjustments", "Schedule 1 lines 11 through 20, 23 and 25.")
	if l6 >= l5 {
		put("7", 0, "Income after adjustments", "Line 6 is not less than line 5, so none of the benefits are taxable.")
		return put("18", 0, "Taxable social security benefits", "None are taxable.")
	}
	l7 := put("7", l5-l6, "Income after adjustments", "Line 5 less line 6.")
	var l16 int64
	if r.st == taxdata.MFS && !r.in.LivedApartAllYear {
		l16 = put("16", mul(l7, ssd.SecondRate.Value), "Married filing separately, lived with the spouse", "Lines 8-15 are skipped: line 7 times 85%.")
	} else {
		l8 := put("8", usd(ssd.Base.Value.For(r.st)), "Base amount", "$32,000 if married filing jointly; $25,000 otherwise.")
		if l8 >= l7 {
			return put("18", 0, "Taxable social security benefits", "Line 8 is not less than line 7, so none of the benefits are taxable.")
		}
		l9 := put("9", l7-l8, "Income over the base amount", "Line 7 less line 8.")
		l10 := put("10", usd(ssd.SecondTier.Value.For(r.st)), "Second tier", "$12,000 if married filing jointly; $9,000 otherwise.")
		l11 := put("11", max0(l9-l10), "Income over both amounts", "Line 9 less line 10, not below zero.")
		l12 := put("12", min64(l9, l10), "Income in the 50% zone", "The smaller of line 9 or line 10.")
		l13 := put("13", mul(l12, ssd.FirstRate.Value), "Half of line 12", "Line 12 times 50%.")
		l14 := put("14", min64(l2, l13), "Taxable at up to 50%", "The smaller of line 2 or line 13.")
		l15 := put("15", mul(l11, ssd.SecondRate.Value), "Taxable at 85%", "Line 11 times 85%.")
		l16 = put("16", l14+l15, "Taxable before the cap", "Add lines 14 and 15.")
	}
	l17 := put("17", mul(l1, ssd.SecondRate.Value), "85% of the benefits", "Line 1 times 85%.")
	return put("18", min64(l16, l17), "Taxable social security benefits", "The smaller of line 16 or line 17.")
}

// iraDeduction figures Schedule 1 line 20 per person with the IRA Deduction
// Worksheet (2025 Instructions for Form 1040, pp. 97-98) and Pub. 590-A.
func (r *ret) iraDeduction(incomeNoSS, base int64) int64 {
	if len(r.in.Adjustments.IRA) == 0 {
		return 0
	}
	adj := r.td.Adjustments
	contrib := map[Owner]IRAContribution{}
	for _, c := range r.in.Adjustments.IRA {
		o := c.Owner
		if o == "" {
			o = Taxpayer
		}
		x := contrib[o]
		x.Owner = o
		x.Traditional.Cents += c.Traditional.Cents
		x.Roth.Cents += c.Roth.Cents
		if x.Traditional.Src == "" {
			x.Traditional.Src = c.Traditional.Src
		}
		contrib[o] = x
	}
	covered := func(o Owner) bool {
		p := r.person(o)
		if p != nil && p.CoveredByPlan {
			return true
		}
		if o == Spouse && r.st != taxdata.MFJ {
			return false
		}
		for _, w := range r.in.W2s {
			if w.RetirementPlan && ownerOf(w.Owner) == o {
				return true
			}
		}
		return false
	}
	youCov := covered(Taxpayer)
	spCov := r.in.Spouse != nil && covered(Spouse)
	if r.st != taxdata.MFJ && r.st != taxdata.MFS {
		spCov = false
	}
	// Compensation (worksheet lines 8-10, with Pub. 590-A's spousal rule).
	comp := map[Owner]int64{}
	for _, w := range r.in.W2s {
		comp[ownerOf(w.Owner)] += w.Wages.Cents
		for _, b := range w.Box12 {
			if b.Code == "Q" {
				comp[ownerOf(w.Owner)] += b.Amount.Cents
			}
		}
	}
	comp[Taxpayer] += int64(r.s1v["2a"]) * 100
	seCut := (r.seDeduction + r.seRetirement) * 100
	var busTotal int64
	for _, v := range r.businessEarned {
		busTotal += max0(v)
	}
	for o, v := range r.businessEarned {
		if v > 0 {
			share := v * 100
			if busTotal > 0 && seCut > 0 {
				share -= mulFrac(seCut, v, busTotal)
			}
			comp[o] += max0(share)
		}
	}
	// MAGI (worksheet lines 3-5), with taxable social security figured
	// without the IRA deduction when there are benefits.
	needMAGI := youCov || spCov
	var magi int64
	if needMAGI {
		ss := int64(0)
		if len(r.in.SocialSecurity) > 0 {
			ss = r.taxableSocialSecurity(incomeNoSS, base, "ws.ira_ssb", false)
			r.put(r.f1040, "ws.ira.ssb", ss, ex("Taxable social security for the IRA income limit", "Social Security Benefits Worksheet figured without the IRA and student loan deductions (Pub. 590-A Appendix B, Worksheet 1).", "Pub. 590-A (2025), Appendix B"))
		}
		magi = incomeNoSS + ss - base
		r.put(r.f1040, "ws.ira.5", magi, ex("Income for the IRA limit", "Form 1040 line 9 less Schedule 1 lines 11 through 19a, 23 and 25.", r.iref("Instructions for Form 1040, IRA Deduction Worksheet line 5"), ln("Income", "", incomeNoSS+ss), ln("Adjustments", "", -base)))
	}
	po := adj.IRAPhaseOut.Value
	var total int64
	var allIn []ExplainInput
	for _, o := range []Owner{Taxpayer, Spouse} {
		c, ok := contrib[o]
		if !ok || c.Traditional.Cents <= 0 {
			continue
		}
		p := r.person(o)
		limit := usd(adj.IRALimit.Value)
		if p != nil && r.ageAtYearEnd(p.BirthDate) >= 50 {
			limit += usd(adj.IRACatchUp.Value)
		}
		col := "you"
		if o == Spouse {
			col = "spouse"
		}
		amount := limit
		var rng taxdata.PhaseRange
		phase := false
		mine, other := youCov, spCov
		if o == Spouse {
			mine, other = spCov, youCov
		}
		switch {
		case r.st == taxdata.MFS && !r.in.LivedApartAllYear && (mine || other):
			rng, phase = po.MFS, true
		case (r.st == taxdata.MFJ || r.st == taxdata.QSS) && mine:
			rng, phase = po.CoveredJoint, true
		case r.st == taxdata.MFJ && other:
			rng, phase = po.SpouseCovered, true
		case mine:
			rng, phase = po.CoveredSingle, true
		}
		wref := r.iref("Instructions for Form 1040, IRA Deduction Worksheet (pp. 97-98)")
		if phase {
			end := usd(rng.End())
			width := usd(rng.Width)
			l6 := end - magi
			switch {
			case l6 <= 0:
				amount = 0
				r.note(NoteLimit, "f1040s1", "20", fmt.Sprintf("Income is above the limit for a deductible IRA contribution for %s ($%d), so it is not deductible; it can stay in the IRA as a nondeductible contribution (Form 8606).", r.name(o), end))
			case l6 < width:
				// line 6 times limit/width, raised to the next $10, at least $200.
				num, den := l6*limit, width*10
				amount = (num + den - 1) / den * 10
				if amount < 200 {
					amount = 200
				}
				r.note(NoteLimit, "f1040s1", "20", fmt.Sprintf("The IRA deduction of %s is reduced to $%d because income is inside the phase-out range.", r.name(o), amount))
			}
			r.put(r.f1040, "ws.ira."+col+".2", end, ex("End of the phase-out range", "From the worksheet table for the filing status and plan coverage.", wref))
			r.put(r.f1040, "ws.ira."+col+".6", max0(l6), ex("Room below the end of the range", "Line 2 less line 5.", wref))
		}
		compLimit := comp[o]
		if r.st == taxdata.MFJ {
			oo := Spouse
			if o == Spouse {
				oo = Taxpayer
			}
			if comp[o] < comp[oo] {
				oc := contrib[oo]
				compLimit += max0(comp[oo] - oc.Traditional.Cents - oc.Roth.Cents)
			}
		}
		l7 := amount
		contribD := min64(dollars(c.Traditional.Cents), limit)
		ded := min64(l7, dollars(compLimit), contribD)
		ded = max0(ded)
		r.put(r.f1040, "ws.ira."+col+".7", l7, ex("Most that can be deducted", "The contribution limit, reduced in the phase-out range.", wref))
		r.put(r.f1040, "ws.ira."+col+".10", dollars(compLimit), ex("Compensation", "Wages, alimony and self-employment income (for a lower-earning spouse, plus the other spouse's compensation less their IRA contributions).", "Pub. 590-A (2025), Worksheet 1-2 line 5"))
		r.put(r.f1040, "ws.ira."+col+".12", ded, ex("IRA deduction", "The smallest of the limit (line 7), compensation and the traditional IRA contributions.", wref, in("Traditional IRA contributions", c.Traditional)))
		if dollars(c.Traditional.Cents) > ded {
			r.note(NoteLimit, "f1040s1", "20", fmt.Sprintf("$%d of the traditional IRA contributions of %s is not deductible; it is a nondeductible contribution (Form 8606) or must be withdrawn if over the limit.", dollars(c.Traditional.Cents)-ded, r.name(o)))
		}
		total += ded
		allIn = append(allIn, ln("IRA deduction, "+r.name(o), "f1040:ws.ira."+col+".12", ded))
	}
	if total != 0 {
		r.put(r.s1, "20", total, ex("IRA deduction", "Total of the IRA Deduction Worksheet results.", r.fref("Schedule 1", "line 20"), allIn...))
	}
	return total
}

func ownerOf(o Owner) Owner {
	if o == Spouse {
		return Spouse
	}
	return Taxpayer
}

// studentLoanInterest runs the Student Loan Interest Deduction Worksheet.
func (r *ret) studentLoanInterest(adj int64) int64 {
	paid := r.in.Adjustments.StudentLoanInterest
	if paid.Cents <= 0 {
		return 0
	}
	if r.st == taxdata.MFS {
		r.note(NoteLimit, "f1040s1", "21", "Student loan interest is not deductible when married filing separately.")
		return 0
	}
	if r.in.TaxpayerCanBeClaimed || (r.joint() && r.in.SpouseCanBeClaimed) {
		r.note(NoteLimit, "f1040s1", "21", "Student loan interest is not deductible when someone can claim you (or your spouse) as a dependent.")
		return 0
	}
	a := r.td.Adjustments
	f := r.f1040
	wref := r.iref("Instructions for Form 1040, Student Loan Interest Deduction Worksheet (p. 99)")
	l1 := r.put(f, "ws.sli.1", min64(dollars(paid.Cents), usd(a.StudentLoanMax.Value)), ex("Interest paid, up to the limit", fmt.Sprintf("Interest paid on qualified student loans, at most $%d.", usd(a.StudentLoanMax.Value)), wref, in("Form 1098-E interest", paid)))
	l2 := r.put(f, "ws.sli.2", r.l9, ex("Total income", "Form 1040 line 9.", wref))
	l3 := r.put(f, "ws.sli.3", adj, ex("Other adjustments", "Schedule 1 lines 11 through 20, 23 and 25.", wref))
	l4 := r.put(f, "ws.sli.4", l2-l3, ex("Income for the limit", "Line 2 less line 3.", wref))
	rng := a.StudentLoanPhaseOut.Value.Single
	if r.joint() {
		rng = a.StudentLoanPhaseOut.Value.Joint
	}
	l5 := r.put(f, "ws.sli.5", usd(rng.Start), ex("Start of the phase-out", "From the worksheet for the filing status.", wref))
	if l4 <= l5 {
		return r.put(f, "ws.sli.9", l1, ex("Student loan interest deduction", "Income is not over line 5, so line 1 is deductible.", wref))
	}
	l6 := r.put(f, "ws.sli.6", l4-l5, ex("Income over the start", "Line 4 less line 5.", wref))
	ratio := ratio3(l6, usd(rng.Width))
	r.put(f, "ws.sli.7", ratio, ex("Phase-out share, in thousandths", fmt.Sprintf("Line 6 divided by $%d, rounded to three decimals (at most 1.000), written in thousandths.", usd(rng.Width)), wref))
	l8 := r.put(f, "ws.sli.8", mulFrac(l1, ratio, 1000), ex("Reduction", "Line 1 times line 7.", wref))
	l9 := r.put(f, "ws.sli.9", max0(l1-l8), ex("Student loan interest deduction", "Line 1 less line 8.", wref))
	if l8 > 0 {
		r.note(NoteLimit, "f1040s1", "21", fmt.Sprintf("The student loan interest deduction is reduced by $%d because income is inside the phase-out range.", l8))
	}
	return l9
}

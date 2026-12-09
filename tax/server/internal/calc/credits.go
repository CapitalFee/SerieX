package calc

import (
	"fmt"
	"strings"
)

// lineInputs collects LineAmount inputs by lower-case line key.
func lineInputs(items []LineAmount) (map[string]Amount, map[string]string) {
	amts, types := map[string]Amount{}, map[string]string{}
	for _, x := range items {
		k := strings.ToLower(strings.TrimSpace(x.Line))
		a := amts[k]
		a.Cents += x.Amount.Cents
		if a.Src == "" {
			a.Src = x.Amount.Src
		}
		amts[k] = a
		if x.Type != "" {
			if types[k] != "" {
				types[k] += "; "
			}
			types[k] += x.Type
		}
	}
	return amts, types
}

// schedule2PartI fills Schedule 2 lines 1a-3 and Form 1040 lines 17 and 18.
func (r *ret) schedule2PartI() {
	s := r.s2
	amts, types := lineInputs(r.in.OtherTaxes.Lines)
	ref := func(line string) string { return r.fref("Schedule 2", "line "+line) }
	var z int64
	var parts []ExplainInput
	for _, k := range []string{"1a", "1b", "1c", "1d", "1e", "1f", "1y"} {
		if a, ok := amts[k]; ok && a.Cents != 0 {
			d := dollars(a.Cents)
			z += r.put(s, k, d, ex("Additional tax", "Amount figured on its own form and entered.", ref(k), in(k, a)))
			parts = append(parts, ln("Line "+k, "f1040s2:"+k, d))
		}
	}
	r.text(s, "1y.type", types["1y"])
	if z != 0 {
		r.put(s, "1z", z, ex("Total additions to tax", "Add lines 1a through 1y.", ref("1z"), parts...))
	}
	r.s2v["1z"] = z
	if r.amt != 0 {
		r.put(s, "2", r.amt, ex("Alternative minimum tax", "From Form 6251 line 11.", ref("2")))
	} else if !hasModule(SlotAMT) {
		r.amtNote()
	}
	l3 := z + r.amt
	if l3 != 0 {
		r.put(s, "3", l3, ex("Additional taxes", "Add lines 1z and 2.", ref("3")))
		r.attach(s)
		r.l17 = r.put(r.f1040, "17", l3, ex("Amount from Schedule 2, line 3", "Additional taxes and the alternative minimum tax.", r.fref("Form 1040", "line 17"), ln("Schedule 2 line 3", "f1040s2:3", l3)))
	}
	r.l18 = r.put(r.f1040, "18", r.l16+r.l17, ex("Tax before credits", "Add lines 16 and 17.", r.fref("Form 1040", "line 18"), ln("Line 16", "f1040:16", r.l16), ln("Line 17", "f1040:17", r.l17)))
}

// amtNote flags returns where the alternative minimum tax may apply, since
// Form 6251 is not figured in this phase.
func (r *ret) amtNote() {
	var pab int64
	for _, x := range r.in.Interest {
		pab += x.PrivateActivity.Cents
	}
	for _, x := range r.in.Dividends {
		pab += x.PrivateActivity.Cents
	}
	salt := r.sa.Lines["5e"]
	if pab > 0 || (r.itemizing && salt > 10000 && r.agi > 200000) || r.agi > 500000 {
		r.note(NoteUnsupported, "f6251", "", "The alternative minimum tax (Form 6251) may apply to this return but is not figured yet.")
	}
}

// nonrefundableCredits takes the Schedule 3 Part I credits and the child tax
// credit in the order their credit limit worksheets set (each is limited by
// the tax left after the credits before it), then fills Form 1040 lines 19-22.
func (r *ret) nonrefundableCredits() {
	s := r.s3
	amts, types := lineInputs(r.in.Credits.Lines)
	ref := func(line string) string { return r.fref("Schedule 3", "line "+line) }
	left := r.l18
	vals := map[string]int64{}
	take := func(line string, want int64, label, formula string, inputs ...ExplainInput) int64 {
		if want <= 0 {
			return 0
		}
		got := min64(want, max0(left))
		if got < want {
			r.note(NoteLimit, "f1040s3", line, fmt.Sprintf("%s is limited to the tax left: $%d of $%d.", label, got, want))
		}
		left -= got
		vals[line] = got
		r.put(s, line, got, ex(label, formula, ref(line), inputs...))
		return got
	}
	input := func(line, label string) {
		if r.y26() && line == "5b" {
			if a, ok := amts[line]; ok && a.Cents != 0 {
				r.note(NoteUnsupported, "f1040s3", "5b", "The energy efficient home improvement credit ended after 2025; line 5b is reserved on the 2026 form.")
			}
			return
		}
		if a, ok := amts[line]; ok && a.Cents != 0 {
			take(line, dollars(a.Cents), label, "Credit figured on its own form and entered.", in(label, a))
		}
	}

	input("6l", "Amount on Form 8978, line 14")
	r.foreignTaxCredit(take)
	r.creditLimit = left
	r.run(SlotChildCareCredit)
	take("2", r.childCareCredit, "Credit for child and dependent care expenses", "From Form 2441 line 11.", ln("Form 2441 line 11", "f2441:11", r.childCareCredit))
	input("6d", "Credit for the elderly or disabled")
	r.creditLimit = left
	r.run(SlotEducationCredit)
	take("3", r.educationCredit, "Education credits", "From Form 8863 line 19.", ln("Form 8863 line 19", "f8863:19", r.educationCredit))
	r.creditLimit = left
	r.run(SlotSaversCredit)
	take("4", r.saversCredit, "Retirement savings contributions credit", "From Form 8880 line 12.", ln("Form 8880 line 12", "f8880:12", r.saversCredit))
	input("5b", "Energy efficient home improvement credit")
	input("6m", "Credit for previously owned clean vehicles")
	input("6f", "Clean vehicle credit")

	// Child tax credit and credit for other dependents (Form 1040 line 19).
	clwB := int64(0)
	for _, k := range []string{"5a", "6c", "6g", "6h"} {
		clwB += max0(dollars(amts[k].Cents))
	}
	r.l19 = r.childTaxCredit(left, clwB)
	left -= r.l19

	input("6g", "Mortgage interest credit")
	input("6c", "Adoption credit")
	input("6h", "District of Columbia first-time homebuyer credit")
	input("5a", "Residential clean energy credit")
	for _, k := range []string{"6a", "6b", "6i", "6j", "6k", "6z"} {
		input(k, map[string]string{"6a": "General business credit", "6b": "Credit for prior year minimum tax", "6i": "Qualified electric vehicle credit",
			"6j": "Alternative fuel vehicle refueling property credit", "6k": "Credit to holders of tax credit bonds", "6z": "Other nonrefundable credits"}[k])
	}
	r.text(s, "6z.type", types["6z"])
	var l7 int64
	for _, k := range []string{"6a", "6b", "6c", "6d", "6f", "6g", "6h", "6i", "6j", "6k", "6l", "6m", "6z"} {
		l7 += vals[k]
	}
	if l7 != 0 {
		r.put(s, "7", l7, ex("Total other nonrefundable credits", "Add lines 6a through 6z.", ref("7")))
	}
	l8 := vals["1"] + vals["2"] + vals["3"] + vals["4"] + vals["5a"] + vals["5b"] + l7
	r.s3v["8"] = l8
	if l8 != 0 {
		r.put(s, "8", l8, ex("Nonrefundable credits", r.pick("Add lines 1 through 4, 5a, 5b and 7.", "Add lines 1 through 4, 5a and 7."), ref("8")))
		r.attach(s)
		r.l20 = r.put(r.f1040, "20", l8, ex("Amount from Schedule 3, line 8", "Other nonrefundable credits.", r.fref("Form 1040", "line 20"), ln("Schedule 3 line 8", "f1040s3:8", l8)))
	}
	r.l21 = r.put(r.f1040, "21", r.l19+r.l20, ex("Total nonrefundable credits", "Add lines 19 and 20.", r.fref("Form 1040", "line 21")))
	r.l22 = r.put(r.f1040, "22", max0(r.l18-r.l21), ex("Tax after credits", "Line 18 less line 21; if zero or less, 0.", r.fref("Form 1040", "line 22"), ln("Line 18", "f1040:18", r.l18), ln("Line 21", "f1040:21", -r.l21)))
}

// foreignTaxCredit claims foreign tax shown on Forms 1099 without Form 1116
// when it is not over $300 ($600 on a joint return) (IRC 904(j)).
func (r *ret) foreignTaxCredit(take func(string, int64, string, string, ...ExplainInput) int64) {
	c := r.in.Credits
	if c.ForeignTaxCredit1116.Cents > 0 {
		take("1", dollars(c.ForeignTaxCredit1116.Cents), "Foreign tax credit", "From Form 1116 (figured elsewhere).", in("Form 1116", c.ForeignTaxCredit1116))
		return
	}
	if r.foreignTaxCents == 0 || c.NoForeignTaxCredit {
		return
	}
	limit := usd(r.td.ForeignTax.NoFormLimit.Value.For(r.st))
	tax := dollars(r.foreignTaxCents)
	if tax > limit {
		r.note(NoteUnsupported, "f1040s3", "1", fmt.Sprintf("Foreign tax of $%d is over $%d, so the credit needs Form 1116, which SerieX Tax does not figure; no credit is taken. Enter a credit figured on Form 1116 to claim it.", tax, limit))
		return
	}
	regular := r.l16 + r.s2v["1z"]
	take("1", min64(tax, regular), "Foreign tax credit", fmt.Sprintf("Foreign tax shown on Forms 1099-INT and 1099-DIV, claimed without Form 1116 because it is not over $%d; at most the regular tax.", limit),
		ExplainInput{Label: "Foreign tax on Forms 1099", Cents: r.foreignTaxCents})
}

// childTaxCredit fills Schedule 8812 Part I and Credit Limit Worksheet A and
// returns Form 1040 line 19. clwB is Schedule 3 lines 5a, 6c, 6g and 6h, the
// credits Credit Limit Worksheet B takes before the child tax credit.
func (r *ret) childTaxCredit(left, clwB int64) int64 {
	cc := r.td.ChildCredit
	f := r.s8
	ref := func(line string) string { return r.fref("Schedule 8812", "line "+line) }
	// The child tax credit needs a valid SSN for the filer; on a joint return
	// one spouse is enough if the other has an SSN or ITIN (IRC 24(h)(7)).
	// The $500 credit needs an SSN or ITIN for the filer (and spouse).
	tp, sp := &r.in.Taxpayer, r.in.Spouse
	tin := func(p *Person) bool { return p != nil && (p.ValidSSN || p.HasITIN) }
	filerSSN := tp.ValidSSN
	filerTIN := tin(tp)
	if r.joint() {
		filerSSN = (tp.ValidSSN || (sp != nil && sp.ValidSSN)) && tin(tp) && tin(sp)
		filerTIN = tin(tp) && tin(sp)
	}
	var kids, others int64
	for _, d := range r.in.Dependents {
		if !d.CitizenOrResident {
			r.note(NoteLimit, "f1040s8", "", fmt.Sprintf("%s is not a U.S. citizen, national or resident alien, so no child tax credit or credit for other dependents is allowed for them.", depName(d)))
			continue
		}
		age := r.ageAtYearEnd(d.BirthDate)
		young := d.BirthDate != "" && age < cc.AgeLimit.Value
		switch {
		case d.QualifyingChild && young && d.ValidSSN && filerSSN:
			kids++
		case d.HasTIN || d.ValidSSN:
			if !filerTIN {
				continue
			}
			others++
			if d.QualifyingChild && young && !filerSSN {
				r.note(NoteLimit, "f1040s8", "4", fmt.Sprintf("%s counts for the $500 credit for other dependents, not the child tax credit, because the return does not have the social security number the child tax credit requires for the filer.", depName(d)))
			} else if d.QualifyingChild && young && !d.ValidSSN {
				r.note(NoteLimit, "f1040s8", "4", fmt.Sprintf("%s has no social security number valid for work, so they count for the $500 credit for other dependents instead of the child tax credit.", depName(d)))
			}
		default:
			r.note(NoteLimit, "f1040s8", "6", fmt.Sprintf("%s has no SSN, ITIN or ATIN, so no credit is allowed for them.", depName(d)))
		}
	}
	r.ctcChildren, r.ctcOther = kids, others
	r.markDependents()
	if kids == 0 && others == 0 {
		return 0
	}
	r.attach(f)
	l1 := r.put(f, "1", r.agi, ex("Adjusted gross income", "Form 1040 line "+r.pick("11a", "11b")+".", ref("1"), ln("Adjusted gross income", "f1040:11b", r.agi)))
	r.put(f, "2d", 0, ex("Excluded income", "Puerto Rico income and Forms 2555 and 4563 exclusions (none here).", ref("2d")))
	l3 := r.put(f, "3", l1, ex("Modified adjusted gross income", "Add lines 1 and 2d.", ref("3")))
	r.put(f, "4", kids, ex("Qualifying children under 17 with a valid SSN", "Count of dependents who qualify for the child tax credit.", ref("4")))
	l5 := r.put(f, "5", kids*usd(cc.PerChild.Value), ex("Child tax credit before limits", fmt.Sprintf("Line 4 times $%d.", usd(cc.PerChild.Value)), ref("5")))
	r.put(f, "6", others, ex("Other dependents", "Dependents who qualify for the credit for other dependents.", ref("6")))
	l7 := r.put(f, "7", others*usd(cc.PerOtherDependent.Value), ex("Credit for other dependents before limits", fmt.Sprintf("Line 6 times $%d.", usd(cc.PerOtherDependent.Value)), ref("7")))
	l8 := r.put(f, "8", l5+l7, ex("Total before the income limit", "Add lines 5 and 7.", ref("8")))
	l9 := r.put(f, "9", usd(cc.Threshold.Value.For(r.st)), ex("Income limit", "$400,000 if married filing jointly; $200,000 otherwise.", ref("9")))
	steps := cc.PhaseOut.Value.Steps((l3 - l9) * 100)
	r.put(f, "10", steps*usd(cc.PhaseOut.Value.Step), ex("Income over the limit, rounded up to $1,000", "Line 3 less line 9; if more than zero and not a multiple of $1,000, raised to the next $1,000.", ref("10")))
	l11 := r.put(f, "11", steps*usd(cc.PhaseOut.Value.PerStep), ex("Reduction", "Line 10 times 5%.", ref("11")))
	if l8 <= l11 {
		r.check(f, "12.no", true)
		r.note(NoteLimit, "f1040s8", "12", "Income is too high for the child tax credit and the credit for other dependents.")
		return 0
	}
	r.check(f, "12.yes", true)
	l12 := r.put(f, "12", l8-l11, ex("Credit after the income limit", "Line 8 less line 11.", ref("12")))
	r.ctcLine12 = l12
	if l11 > 0 {
		r.note(NoteLimit, "f1040s8", "11", fmt.Sprintf("The child tax credit is reduced by $%d because income is over $%d.", l11, l9))
	}

	// Credit Limit Worksheet A.
	wref := r.iref("Instructions for Schedule 8812, Credit Limit Worksheet A")
	w1 := r.put(f, "ws.clwa.1", r.l18, ex("Tax before credits", "Form 1040 line 18.", wref))
	w2 := r.put(f, "ws.clwa.2", r.l18-left, ex("Credits taken before this one", r.pick("Schedule 3 lines 1, 2, 3, 4, 5b, 6d, 6f, 6l and 6m.", "Schedule 3 lines 1, 2, 3, 4, 6d, 6f, 6l and 6m."), wref))
	w3 := r.put(f, "ws.clwa.3", w1-w2, ex("Tax left", "Line 1 less line 2.", wref))
	var w4 int64
	if clwB > 0 && kids > 0 {
		w4 = r.put(f, "ws.clwa.4", clwB, ex("Credit Limit Worksheet B amount", "Schedule 3 lines 5a, 6c, 6g and 6h (Credit Limit Worksheet B line 15): these credits use the tax before the child tax credit.", r.iref("Instructions for Schedule 8812, Credit Limit Worksheet B")))
	}
	w5 := r.put(f, "ws.clwa.5", max0(w3-w4), ex("Credit limit", "Line 3 less line 4.", wref))
	l13 := r.put(f, "13", w5, ex("Credit limit from Credit Limit Worksheet A", "The tax this credit can use.", ref("13"), ln("Worksheet line 5", "f1040s8:ws.clwa.5", w5)))
	l14 := r.put(f, "14", min64(l12, l13), ex("Child tax credit and credit for other dependents", "The smaller of line 12 or line 13.", ref("14")))
	r.ctcLine14 = l14
	return r.put(r.f1040, "19", l14, ex("Child tax credit or credit for other dependents", "Schedule 8812 line 14.", r.fref("Form 1040", "line 19"), ln("Schedule 8812 line 14", "f1040s8:14", l14)))
}

// markDependents ticks the dependents' credit boxes on Form 1040 (the first
// four rows; more need a statement).
func (r *ret) markDependents() {
	cc := r.td.ChildCredit
	if len(r.in.Dependents) > 4 {
		r.check(r.f1040, "dependents.more_than_four", true)
	}
	for i, d := range r.in.Dependents {
		if i >= 4 {
			break
		}
		young := d.BirthDate != "" && r.ageAtYearEnd(d.BirthDate) < cc.AgeLimit.Value
		key := fmt.Sprintf("dependents.%d.", i+1)
		if !d.CitizenOrResident {
			continue
		}
		if d.QualifyingChild && young && d.ValidSSN && r.ctcChildren > 0 {
			r.check(r.f1040, key+"ctc", true)
		} else if d.HasTIN || d.ValidSSN {
			r.check(r.f1040, key+"odc", true)
		}
	}
}

func depName(d Dependent) string {
	if d.Name != "" {
		return d.Name
	}
	return "A dependent"
}

// additionalChildTaxCredit fills Schedule 8812 Part II and Form 1040 line 28
// (it needs line 27a and Schedule 3 line 11).
func (r *ret) additionalChildTaxCredit() {
	if r.ctcChildren == 0 || r.ctcLine12 <= r.ctcLine14 {
		return
	}
	if r.in.Credits.DeclineACTC {
		if r.y26() {
			r.note(NoteUnsupported, "f1040", "28", "The 2026 Form 1040 has no box to decline the additional child tax credit (the choice moves to Schedule 3-A, which is not supported), so the credit is claimed.")
		} else {
			r.check(r.f1040, "28.decline_actc", true)
			r.note(NoteAssumption, "f1040", "28", "The additional child tax credit is not claimed, as chosen (Form 1040 line 28 box).")
			return
		}
	}
	cc := r.td.ChildCredit
	f := r.s8
	ref := func(line string) string { return r.fref("Schedule 8812", "line "+line) }
	l16a := r.put(f, "16a", r.ctcLine12-r.ctcLine14, ex("Credit not used against tax", "Line 12 less line 14.", ref("16a")))
	perKid := usd(cc.RefundableMax.Value)
	r.put(f, "16b.count", r.ctcChildren, ex("Qualifying children", "Line 4.", ref("16b")))
	l16b := r.put(f, "16b", r.ctcChildren*perKid, ex("Most that can be refunded", fmt.Sprintf("Qualifying children times $%d.", perKid), ref("16b")))
	l17 := r.put(f, "17", min64(l16a, l16b), ex("Refundable credit before the earned income test", "The smaller of line 16a or line 16b.", ref("17")))
	earned := r.earnedIncomeCTC()
	earnedIn := []ExplainInput{ln("Earned income", "f1040s8:ws.eiw.7", earned)}
	if r.earnedIncomeEIC != 0 {
		earnedIn = r.earnedIncomeEICIn // the earned income credit worksheets supplied it
	}
	l18a := r.put(f, "18a", earned, ex("Earned income", "From the Earned Income Worksheet (or the earned income credit worksheets).", ref("18a"), earnedIn...))
	var combat int64
	for _, w := range r.in.W2s {
		for _, b := range w.Box12 {
			if b.Code == "Q" {
				combat += b.Amount.Cents
			}
		}
	}
	if combat != 0 {
		r.put(f, "18b", dollars(combat), ex("Nontaxable combat pay", "W-2 box 12 code Q.", ref("18b")))
	}
	floor := usd(cc.EarnedIncomeFloor.Value)
	var l19 int64
	if l18a > floor {
		r.check(f, "19.yes", true)
		l19 = r.put(f, "19", l18a-floor, ex("Earned income over the floor", fmt.Sprintf("Line 18a less $%d.", floor), ref("19")))
	} else {
		r.check(f, "19.no", true)
	}
	l20 := r.put(f, "20", mul(l19, cc.EarnedIncomeRate.Value), ex("15% of the earned income over the floor", "Line 19 times 15%.", ref("20")))
	threeKids := int64(cc.AltMinimumChildren.Value) * perKid
	var l27 int64
	switch {
	case l16b < threeKids:
		r.check(f, "20.next.no", true)
		l27 = min64(l17, l20)
	case l20 >= l17:
		r.check(f, "20.next.yes", true)
		l27 = l17
	default:
		r.check(f, "20.next.yes", true)
		// Part II-B: three or more qualifying children.
		var ss, med int64
		for _, w := range r.in.W2s {
			ss += w.SSTax.Cents
			med += w.MedicareTax.Cents
		}
		l21 := dollars(ss+med) + r.addlMedicareWages + r.addlMedicareSE/2 - r.addlMedicareWithheld
		r.put(f, "21", l21, ex("Social security and Medicare taxes withheld", "W-2 boxes 4 and 6 (with the Additional Medicare Tax and RRTA Tax Worksheet when it applies).", ref("21"), ExplainInput{Label: "W-2 boxes 4 and 6", Cents: ss + med}))
		l22 := r.seDeduction
		if r.y26() {
			l22 += r.s2v["16c"] + r.s2v["17c"]
		} else {
			l22 += r.s2v["5"] + r.s2v["6"] + r.s2v["13"]
		}
		r.put(f, "22", l22, ex("Other social security and Medicare taxes", r.pick("Schedule 1 line 15 plus Schedule 2 lines 5, 6 and 13.", "Schedule 1 line 15 plus Schedule 2 lines 16c and 17c."), ref("22")))
		l23 := r.put(f, "23", l21+l22, ex("Total", "Add lines 21 and 22.", ref("23")))
		// Line 27a is written later (refundOrOwed); r.eic is its amount.
		var in24 []ExplainInput
		if r.eic != 0 {
			in24 = append(in24, ln("Form 1040 line 27a", "f1040:27a", r.eic))
		}
		if r.excessSS != 0 {
			in24 = append(in24, ln("Schedule 3 line 11", "f1040s3:11", r.excessSS))
		}
		l24 := r.put(f, "24", r.eic+r.excessSS, ex("Earned income credit and excess social security", "Form 1040 line 27a plus Schedule 3 line 11.", ref("24"), in24...))
		l25 := r.put(f, "25", max0(l23-l24), ex("Line 23 less line 24", "Line 23 less line 24; if zero or less, 0.", ref("25"), ln("Line 23", "f1040s8:23", l23), ln("Line 24", "f1040s8:24", -l24)))
		l26 := r.put(f, "26", max64(l20, l25), ex("Larger of line 20 or line 25", "The larger of line 20 or line 25.", ref("26"), ln("Line 20", "f1040s8:20", l20), ln("Line 25", "f1040s8:25", l25)))
		l27 = min64(l17, l26)
	}
	r.l28 = r.put(f, "27", l27, ex("Additional child tax credit", "The smaller of line 17 and the earned income amount (line 20, or line 26 with three or more children).", ref("27")))
	if r.l28 != 0 {
		r.put(r.f1040, "28", r.l28, ex("Additional child tax credit", "Schedule 8812 line 27.", r.fref("Form 1040", "line 28"), ln("Schedule 8812 line 27", "f1040s8:27", r.l28)))
	}
	if r.l28 < l16a {
		r.note(NoteLimit, "f1040s8", "27", fmt.Sprintf("$%d of the child tax credit could not be used: it was more than the tax and over the refundable limit.", l16a-r.l28))
	}
}

// earnedIncomeCTC is Schedule 8812 line 18a: the earned income credit
// worksheets' amount when that module ran, otherwise the Earned Income
// Worksheet (2025 Instructions for Schedule 8812, p. 8).
func (r *ret) earnedIncomeCTC() int64 {
	if r.earnedIncomeEIC != 0 {
		return r.earnedIncomeEIC
	}
	f := r.s8
	wref := r.iref("Instructions for Schedule 8812, Earned Income Worksheet")
	var combat int64
	for _, w := range r.in.W2s {
		for _, b := range w.Box12 {
			if b.Code == "Q" {
				combat += b.Amount.Cents
			}
		}
	}
	w1 := r.put(f, "ws.eiw.1a", r.l1z, ex("Wages and earned income", "Form 1040 line 1z.", wref))
	w1b := r.put(f, "ws.eiw.1b", dollars(combat), ex("Nontaxable combat pay", "W-2 box 12 code Q.", wref))
	w2 := r.put(f, "ws.eiw.2b", r.businessIncome, ex("Net self-employment earnings", "Schedule C line 31 and K-1 box 14 code A.", wref))
	w3 := r.put(f, "ws.eiw.3", w1+w1b+w2, ex("Total", "Add lines 1a through 2e.", wref))
	if w3 <= 0 {
		return r.put(f, "ws.eiw.7", 0, ex("Earned income", "Line 3 is zero or less.", wref))
	}
	w4 := r.put(f, "ws.eiw.4", -r.s1v["8s"], ex("Medicaid waiver payments excluded", "Nontaxable Medicaid waiver payments on Schedule 1 line 8s.", wref))
	w5 := r.put(f, "ws.eiw.5", r.seDeduction, ex("Deductible part of self-employment tax", "Schedule 1 line 15.", wref))
	return r.put(f, "ws.eiw.7", max0(w3-(w4+w5)), ex("Earned income", "Line 3 less lines 4 and 5.", wref))
}

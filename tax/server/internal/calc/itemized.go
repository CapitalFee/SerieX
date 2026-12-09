package calc

import (
	"fmt"
	"strings"

	"seriextax/internal/taxdata"
)

// scheduleA figures Schedule A and returns the total before the 2026 overall
// limit (2025: line 17; 2026: lines 4 + 7 + 10 + 15 + 16 + 17z). The form is
// attached only if itemizing wins.
func (r *ret) scheduleA() int64 {
	it := r.in.Itemized
	td := r.td.Itemized
	f := r.sa
	st := r.st
	agi := r.agi
	y26 := r.y26()
	ref := func(line string) string { return r.fref("Schedule A", "line "+line) }

	// Medical and dental expenses.
	var l4 int64
	if it.Medical.Cents != 0 {
		l1 := r.put(f, "1", dollars(it.Medical.Cents), ex("Medical and dental expenses", "Unreimbursed medical and dental expenses paid this year.", ref("1"), in("Medical expenses", it.Medical)))
		l2 := r.put(f, "2", agi, ex("Adjusted gross income", "Form 1040 line 11b.", ref("2"), ln("Form 1040 line 11b", "f1040:11b", agi)))
		l3 := r.put(f, "3", mul(l2, td.MedicalFloor.Value), ex("7.5% of adjusted gross income", "Line 2 times 7.5%; only expenses above this count.", ref("3")))
		l4 = r.put(f, "4", max0(l1-l3), ex("Deductible medical and dental expenses", "Line 1 less line 3, not below zero.", ref("4")))
	}

	// Taxes you paid.
	var l5a int64
	if it.UseSalesTax {
		r.check(f, "5a.sales_tax", true)
		l5a = r.put(f, "5a", dollars(it.SalesTax.Cents), ex("General sales taxes", "Sales taxes chosen instead of income taxes.", ref("5a"), in("Sales taxes", it.SalesTax)))
	} else if it.StateLocalIncomeTax.Cents != 0 {
		l5a = r.put(f, "5a", dollars(it.StateLocalIncomeTax.Cents), ex("State and local income taxes", "Income taxes withheld or paid during the year.", ref("5a"), in("State and local income taxes", it.StateLocalIncomeTax)))
	}
	l5b := r.putIf(f, "5b", it.RealEstateTax, "State and local real estate taxes", "Taxes on property you own that is not used in business.", ref("5b"))
	l5c := r.putIf(f, "5c", it.PersonalPropertyTax, "State and local personal property taxes", "Taxes based on the value of personal property, charged yearly.", ref("5c"))
	var l5e, l7 int64
	if l5a != 0 || l5b != 0 || l5c != 0 || it.OtherTaxes.Cents != 0 {
		l5d := r.put(f, "5d", l5a+l5b+l5c, ex("Total state and local taxes", "Add lines 5a through 5c.", ref("5d")))
		l5e = r.saltLimit(l5d)
		l6 := r.putIf(f, "6", it.OtherTaxes, "Other taxes", "Taxes not subject to the limit, such as foreign income taxes not taken as a credit.", ref("6"))
		r.text(f, "6.type", it.OtherTaxesType)
		l7 = r.put(f, "7", l5e+l6, ex("Total taxes", "Add lines 5e and 6.", ref("7")))
	}

	// Interest you paid.
	l10 := r.mortgageInterest()

	// Gifts to charity.
	charity := r.charity()

	// Casualty and theft losses from a declared disaster.
	casualtyLine := r.pick("15", "16")
	lCas := r.putIf(f, casualtyLine, it.Casualty, "Casualty and theft losses from a declared disaster", "From Form 4684 line 18.", ref(casualtyLine))

	// Other itemized deductions.
	winnings := r.s1v["8b"]
	gamb := dollars(it.GamblingLosses.Cents)
	var lOther int64
	if y26 {
		var z int64
		if gamb != 0 {
			allowed := min64(mul(gamb, td.GamblingLossShare.Value), winnings)
			z += r.put(f, "17a", allowed, ex("Deductible gambling losses", "90% of gambling losses, but not more than gambling winnings (Schedule 1 line 8b).", ref("17a"), in("Gambling losses", it.GamblingLosses), ln("Gambling winnings", "f1040s1:8b", winnings)))
			if allowed < gamb {
				r.note(NoteLimit, "f1040sa", "17a", fmt.Sprintf("Only $%d of $%d gambling losses is deductible: from 2026 only 90%% of losses count, and never more than winnings.", allowed, gamb))
			}
		}
		for _, o := range it.Other {
			k := strings.ToLower(o.Line)
			if k < "17b" || k > "17j" || len(k) != 3 {
				r.note(NoteUnsupported, "f1040sa", o.Line, fmt.Sprintf("2026 Schedule A has no other-deduction line %q (use 17b-17j); the amount is left out.", o.Line))
				continue
			}
			z += r.put(f, k, dollars(o.Amount.Cents), ex(o.Type, "Amount entered.", ref(k), in(o.Type, o.Amount)))
		}
		// Educator expenses above the Schedule 1 limit (2026 and later).
		var excess int64
		lim := usd(r.td.Adjustments.EducatorLimit.Value)
		for _, e := range r.in.Adjustments.Educator {
			excess += max0(dollars(e.Amount.Cents) - lim)
		}
		if excess > 0 {
			z += r.put(f, "17k", excess, ex("Educator expenses not on Schedule 1", "Qualified educator expenses above the Schedule 1 limit.", ref("17k")))
		}
		if z != 0 {
			lOther = r.put(f, "17z", z, ex("Total other itemized deductions", "Add lines 17a through 17k.", ref("17z")))
		}
	} else {
		var types []string
		var total int64
		var ins []ExplainInput
		if gamb != 0 {
			allowed := min64(gamb, winnings)
			total += allowed
			types = append(types, fmt.Sprintf("Gambling losses %d", allowed))
			ins = append(ins, in("Gambling losses", it.GamblingLosses), ln("Gambling winnings", "f1040s1:8b", winnings))
			if allowed < gamb {
				r.note(NoteLimit, "f1040sa", "16", fmt.Sprintf("Gambling losses are deductible only up to winnings: $%d of $%d.", allowed, gamb))
			}
		}
		for _, o := range it.Other {
			d := dollars(o.Amount.Cents)
			total += d
			types = append(types, fmt.Sprintf("%s %d", o.Type, d))
			ins = append(ins, in(o.Type, o.Amount))
		}
		if total != 0 {
			r.text(f, "16.type", strings.Join(types, "; "))
			lOther = r.put(f, "16", total, ex("Other itemized deductions", "From the list in the instructions.", ref("16"), ins...))
		}
	}

	total := l4 + l7 + l10 + charity + lCas + lOther
	parts := []ExplainInput{ln("Medical (line 4)", "f1040sa:4", l4), ln("Taxes (line 7)", "f1040sa:7", l7), ln("Interest (line 10)", "f1040sa:10", l10),
		ln("Gifts to charity", "f1040sa:"+r.pick("14", "15"), charity), ln("Casualty losses", "f1040sa:"+casualtyLine, lCas), ln("Other", "f1040sa:"+r.pick("16", "17z"), lOther)}
	if !y26 {
		r.put(f, "17", total, ex("Total itemized deductions", "Add lines 4 through 16.", ref("17"), parts...))
	}
	if st == taxdata.MFS && total > 0 && !r.in.SpouseItemizes {
		r.note(NoteReview, "f1040sa", "", "Married filing separately: if one spouse itemizes, the other must itemize too (their standard deduction is zero).")
	}
	return total
}

// saltLimit runs the State and Local Tax Deduction Worksheet (2025
// Instructions for Schedule A, p. 7; the 2026 draft keeps the same rule with
// the 2026 amounts) and sets line 5e.
func (r *ret) saltLimit(l5d int64) int64 {
	td := r.td.Itemized
	f := r.sa
	mfs := r.st == taxdata.MFS
	floor := usd(td.SALTFloor.Value)
	if mfs {
		floor /= 2
	}
	ref := r.fref("Schedule A", "line 5e")
	wref := r.iref("Instructions for Schedule A, State and Local Tax Deduction Worksheet (p. 7)")
	if l5d <= floor {
		return r.put(f, "5e", l5d, ex("State and local taxes after the limit", fmt.Sprintf("Line 5d is not more than $%d, so all of it counts.", floor), ref, ln("Line 5d", "f1040sa:5d", l5d)))
	}
	cap := usd(td.SALTCap.Value)
	w1 := r.put(f, "ws.salt.1", cap, ex("Limit", fmt.Sprintf("$%d (the full amount even if married filing separately).", cap), wref))
	w4 := r.put(f, "ws.salt.4", r.agi, ex("Modified adjusted gross income", "Form 1040 line 11b (no excluded foreign or territory income here).", wref, ln("Form 1040 line 11b", "f1040:11b", r.agi)))
	w5 := r.put(f, "ws.salt.5", usd(td.SALTThreshold.Value.For(r.st)), ex("Phase-down start", "The amount for the filing status ($250,000-level amount if married filing separately).", wref))
	w9 := w1
	if w4 > w5 {
		w6 := r.put(f, "ws.salt.6", w4-w5, ex("Income over the start", "Line 4 less line 5.", wref))
		w7 := r.put(f, "ws.salt.7", mul(w6, td.SALTPhaseDownRate.Value), ex("Phase-down", "Line 6 times 30%.", wref))
		w8 := r.put(f, "ws.salt.8", w1-w7, ex("Limit after the phase-down", "Line 1 less line 7.", wref))
		w9 = max64(w8, usd(td.SALTFloor.Value))
	}
	r.put(f, "ws.salt.9", w9, ex("Limit, not below the floor", fmt.Sprintf("The larger of line 8 or $%d.", usd(td.SALTFloor.Value)), wref))
	limit := w9
	how := "the limit on line 9"
	if mfs {
		limit = w9 / 2
		how = "half the limit on line 9 (married filing separately)"
	}
	l5e := min64(limit, l5d)
	if l5e < l5d {
		r.note(NoteLimit, "f1040sa", "5e", fmt.Sprintf("State and local taxes are limited to $%d; $%d paid is not deductible.", l5e, l5d-l5e))
	}
	return r.put(f, "5e", l5e, ex("State and local taxes after the limit", "The smaller of line 5d or "+how+".", ref, ln("Line 5d", "f1040sa:5d", l5d), ln("Worksheet line 9", "f1040sa:ws.salt.9", w9)))
}

// mortgageInterest fills lines 8-10 with the home mortgage interest limit of
// Pub. 936 Table 1 and, from 2026, mortgage insurance premiums (line 8d).
func (r *ret) mortgageInterest() int64 {
	it := r.in.Itemized
	td := r.td.Itemized
	f := r.sa
	ref := func(line string) string { return r.fref("Schedule A", "line "+line) }
	var c1098, cOther, prem int64
	var balG, balP, balN, interestAll int64
	var ins1098, insOther, insPrem []ExplainInput
	notHome := false
	for _, m := range it.Mortgages {
		if m.NotForHome {
			notHome = true
			r.note(NoteLimit, "f1040sa", "8", fmt.Sprintf("Interest on the %s loan is not home mortgage interest because the money was not used to buy, build or improve the home.", m.Lender))
			continue
		}
		c1098 += m.Interest.Cents + m.Points.Cents
		cOther += m.InterestNotOn1098.Cents
		prem += m.Insurance.Cents
		ins1098 = append(ins1098, in("Form 1098 box 1, "+m.Lender, m.Interest))
		if m.Points.Cents != 0 {
			ins1098 = append(ins1098, in("Form 1098 box 6 points, "+m.Lender, m.Points))
		}
		if m.InterestNotOn1098.Cents != 0 {
			insOther = append(insOther, in("Interest not on Form 1098, "+m.Lender, m.InterestNotOn1098))
			r.text(f, "8b.payee", m.PayeeText)
		}
		if m.Insurance.Cents != 0 {
			insPrem = append(insPrem, in("Form 1098 box 5, "+m.Lender, m.Insurance))
		}
		bal := dollars(m.AverageBalance.Cents)
		switch m.Category {
		case "grandfathered":
			balG += bal
		case "pre2018":
			balP += bal
		default:
			balN += bal
		}
		interestAll += m.Interest.Cents + m.Points.Cents + m.InterestNotOn1098.Cents
	}
	r.check(f, "8.not_all_used_for_home", notHome)
	cPoints := it.PointsNotOn1098.Cents
	interestAll += cPoints

	// Pub. 936 Table 1, when balances were given.
	ratio := int64(1000)
	if balG+balP+balN > 0 {
		wref := "Pub. 936 (2025), Table 1 (p. 14)"
		old := usd(td.MortgageLimitOld.Value.For(r.st))
		lim := usd(td.MortgageLimit.Value.For(r.st))
		w6 := min64(max64(balG, old), balG+balP)
		w11 := w6
		if balN > 0 && w6 < lim {
			w11 = min64(max64(w6, lim), w6+balN)
		}
		w12 := balG + balP + balN
		r.put(f, "ws.mortgage.11", w11, ex("Qualified loan limit", fmt.Sprintf("Older loans up to $%d plus loans after December 15, 2017 up to $%d in all.", old, lim), wref))
		r.put(f, "ws.mortgage.12", w12, ex("Average balance of all home loans", "Add the average balances.", wref))
		if w11 < w12 {
			ratio = ratio3(w11, w12)
			r.put(f, "ws.mortgage.13", dollars(interestAll), ex("Interest on those loans", "All interest and points paid on the loans.", wref))
			r.put(f, "ws.mortgage.14", ratio, ex("Deductible share, in thousandths", "Line 11 divided by line 12, rounded to three decimals.", wref))
			ded := mulFrac(dollars(interestAll), ratio, 1000)
			r.put(f, "ws.mortgage.15", ded, ex("Deductible home mortgage interest", "Line 13 times line 14.", wref))
			r.note(NoteLimit, "f1040sa", "8a", fmt.Sprintf("Home loans average $%d, more than the $%d limit, so only %d.%03d of the interest ($%d) is deductible.", w12, w11, ratio/1000, ratio%1000, ded))
		}
	}
	l8a := r.put(f, "8a", mulFrac(dollars(c1098), ratio, 1000), ex("Home mortgage interest and points on Form 1098", "Form 1098 boxes 1 and 6, limited by Pub. 936 when the loans are over the limit.", ref("8a"), ins1098...))
	var l8b, l8c, l8d int64
	if cOther != 0 {
		l8b = r.put(f, "8b", mulFrac(dollars(cOther), ratio, 1000), ex("Home mortgage interest not on Form 1098", "Interest paid to a person, limited like line 8a.", ref("8b"), insOther...))
	}
	if cPoints != 0 {
		l8c = r.put(f, "8c", mulFrac(dollars(cPoints), ratio, 1000), ex("Points not on Form 1098", "Deductible points not reported on Form 1098.", ref("8c"), in("Points", it.PointsNotOn1098)))
	}
	if prem != 0 {
		if !td.MortgageInsurance.Value.Deductible {
			r.note(NoteLimit, "f1040sa", "8d", "Mortgage insurance premiums are not deductible for 2025 (line 8d is reserved); they are deductible again from 2026.")
		} else {
			l8d = r.mortgageInsurance(dollars(prem), insPrem)
		}
	}
	if l8a == 0 && l8b == 0 && l8c == 0 && l8d == 0 && it.InvestmentInterest.Cents == 0 {
		delete(f.Lines, "8a")
		delete(f.Explain, "8a")
		return 0
	}
	l8e := r.put(f, "8e", l8a+l8b+l8c+l8d, ex("Total home mortgage interest", r.pick("Add lines 8a through 8c.", "Add lines 8a through 8d."), ref("8e")))
	l9 := r.putIf(f, "9", it.InvestmentInterest, "Investment interest", "From Form 4952 (figured elsewhere).", ref("9"))
	return r.put(f, "10", l8e+l9, ex("Total interest", "Add lines 8e and 9.", ref("10")))
}

// mortgageInsurance runs the mortgage insurance premiums worksheet (rebuilt
// from IRC 163(h)(3)(E) and the 2021 Schedule A instructions until the 2026
// worksheet is published) and sets line 8d.
func (r *ret) mortgageInsurance(premiums int64, ins []ExplainInput) int64 {
	mi := r.td.Itemized.MortgageInsurance.Value
	f := r.sa
	wref := "Mortgage insurance premiums worksheet (2021 Instructions for Schedule A, p. A-10), with IRC 163(h)(3)(E)"
	ref := r.fref("Schedule A", "line 8d")
	threshold := usd(mi.Threshold.For(r.st))
	step := usd(mi.Step.For(r.st))
	r.put(f, "ws.mip.1", premiums, ex("Mortgage insurance premiums", "Form 1098 box 5 for contracts issued after 2006.", wref, ins...))
	if r.agi <= threshold {
		return r.put(f, "8d", premiums, ex("Mortgage insurance premiums", fmt.Sprintf("Adjusted gross income is not over $%d, so all premiums count.", threshold), ref, ins...))
	}
	excess := r.agi - threshold
	steps := (excess + step - 1) / step
	r.put(f, "ws.mip.4", steps*step, ex("Income over the start, rounded up", fmt.Sprintf("Line 2 less $%d, raised to the next multiple of $%d.", threshold, step), wref))
	// Each step removes 10%; at 10 steps nothing is left.
	share := min64(steps*mi.RatePerStep.Num*1000/mi.RatePerStep.Den, 1000)
	r.put(f, "ws.mip.5", share, ex("Share removed, in thousandths", "Line 4 divided by ten steps, at most 1.000.", wref))
	cut := mulFrac(premiums, share, 1000)
	r.put(f, "ws.mip.6", cut, ex("Reduction", "Line 1 times line 5.", wref))
	ded := max0(premiums - cut)
	r.note(NoteLimit, "f1040sa", "8d", fmt.Sprintf("Mortgage insurance premiums are reduced to $%d because income is over $%d.", ded, threshold))
	return r.put(f, "8d", ded, ex("Mortgage insurance premiums after the phase-out", "Line 1 less line 6.", ref))
}

// charity fills the charity lines and returns their total (2025 line 14;
// 2026 line 15). Current-year gifts follow Pub. 526 (2025) Worksheet 2; from
// 2026 the 0.5% floor applies to them (IRC 170(b)(1)(I)), and the cash limit
// no longer crowds out gifts to other organizations up to 10% of income.
func (r *ret) charity() int64 {
	ch := r.in.Itemized.Charity
	lim := r.td.Itemized.CharityLimits.Value
	f := r.sa
	y26 := r.y26()
	agi := max0(r.agi)
	ref := func(line string) string { return r.fref("Schedule A", "line "+line) }
	wref := "Pub. 526 (2025), Worksheet 2, Applying the Deduction Limits (pp. 27-28)"
	d := func(a Amount) int64 { return max0(dollars(a.Cents)) }
	cash50, non50, cg50 := d(ch.Cash50), d(ch.Noncash50), d(ch.CapGain50)
	cash30, non30, cg20 := d(ch.Cash30), d(ch.Noncash30), d(ch.CapGain20)
	carry := [5]int64{d(ch.CarryCash60), d(ch.CarryNoncash50), d(ch.Carry30), d(ch.CarryCapGain30), d(ch.CarryCapGain20)}
	if cash50+non50+cg50+cash30+non30+cg20 == 0 && carry == [5]int64{} {
		return 0
	}
	pct := func(rt taxdata.Rate) int64 { return mul(agi, rt) }
	l6, l7, l8, l9, l10 := cg20, cash30+non30, cg50, non50, cash50
	// Cash to 50% organizations: 60% limit.
	l13 := min64(l10, pct(lim.Cash))
	// Noncash to 50% organizations: 50% limit less the cash allowed.
	l17 := min64(l9, max0(pct(lim.Noncash)-l13))
	// Gifts to other organizations: 30% limit, and 50% less the gifts to 50%
	// organizations (from 2026, cash gifts up to 10% of income do not count).
	l20 := l8 + l9 + l10
	if !lim.CashCarveOut.IsZero() {
		l20 -= min64(l13, pct(lim.CashCarveOut))
	}
	l24 := min64(max0(pct(lim.Noncash)-l20), pct(lim.ThirtyPercent), l7)
	// Capital gain property to 50% organizations: 30% limit.
	l30 := min64(l8, max0(pct(lim.Noncash)-(l9+l10)), pct(lim.CapitalGain))
	// Capital gain property to other organizations: 20% limit.
	l40 := max0(min64(pct(lim.Noncash)-(l13+l17+l24+l30), pct(lim.ThirtyPercent)-l24, pct(lim.CapitalGain)-l30, pct(lim.CapitalGainOther), l6))
	l52 := l13 + l17 + l24 + l30 + l40
	for k, v := range map[string]int64{"13": l13, "17": l17, "24": l24, "30": l30, "40": l40, "52": l52} {
		r.put(f, "ws.charity."+k, v, ex(map[string]string{
			"13": "Cash to 50% organizations allowed (60% limit)", "17": "Noncash gifts to 50% organizations allowed (50% limit)",
			"24": "Gifts to other organizations allowed (30% limit)", "30": "Capital gain property to 50% organizations allowed (30% limit)",
			"40": "Capital gain property to other organizations allowed (20% limit)", "52": "Current-year gifts allowed after the limits"}[k],
			"Worksheet line "+k+".", wref))
	}
	cur := [5]int64{l10, l9, l7, l8, l6}
	allowed := [5]int64{l13, l17, l24, l30, l40}

	// Carryovers from earlier years, after this year's gifts of the same kind.
	half := pct(lim.Noncash)
	c0 := min64(carry[0], max0(pct(lim.Cash)-l13))
	c1 := min64(carry[1], max0(half-l13-c0-l17))
	c3 := min64(carry[3], max0(pct(lim.CapitalGain)-l30), max0(half-(l13+c0+l17+c1+l30)))
	c2 := min64(carry[2], max0(pct(lim.ThirtyPercent)-l24), max0(half-(l13+c0+l17+c1+l30+c3)-l24))
	c4 := min64(carry[4], max0(pct(lim.CapitalGainOther)-l40), max0(pct(lim.ThirtyPercent)-l24-c2-l40), max0(pct(lim.CapitalGain)-l30-c3-l40), max0(half-(l13+c0+l17+c1+l24+c2+l30+c3)-l40))
	carryUsed := [5]int64{c0, c1, c2, c3, c4}
	carryTotal := c0 + c1 + c2 + c3 + c4
	if carry[1]+carry[2]+carry[3]+carry[4] > 0 {
		r.note(NoteReview, "f1040sa", r.pick("13", "14"), "Charity carryovers other than cash were applied after this year's gifts of the same kind with a simplified order; check them against Pub. 526 (Carryovers).")
	}

	// From 2026, the floor of 0.5% of income on this year's gifts, used up by
	// the 20% gifts first, then 30% capital gain, 30%, 50% noncash, cash.
	floorLost := [5]int64{}
	afterFloor := l52
	if !r.td.Itemized.CharityFloor.Value.IsZero() {
		floor := pct(r.td.Itemized.CharityFloor.Value)
		left := floor
		for _, i := range []int{4, 3, 2, 1, 0} {
			take := min64(left, allowed[i])
			floorLost[i] = take
			left -= take
		}
		afterFloor = max0(l52 - floor)
		r.put(f, "ws.charity.floor", floor, ex("Floor: 0.5% of adjusted gross income", "Gifts count only above this amount (IRC 170(b)(1)(I)).", "IRC 170(b)(1)(I), added by Public Law 119-21 sec. 70425"))
		if floor > 0 && l52 > 0 {
			r.note(NoteLimit, "f1040sa", "13", fmt.Sprintf("From 2026 gifts to charity count only above 0.5%% of income: $%d of this year's gifts is not deductible.", min64(floor, l52)))
		}
	}
	if (cash50+non50+cg50 > half) && y26 && non50+cg50 > 0 && cash50 > 0 {
		r.note(NoteReview, "f1040sa", "13", "Gifts to 50% organizations are over half of income with both cash and property; the 2026 law changed how those limits interact and the IRS worksheet is not published yet. Check the result when it is.")
	}

	var total int64
	if y26 {
		r.put(f, "11", cash50+cash30, ex("Gifts by cash or check", "Cash gifts made this year.", ref("11"), in("Cash to 50% organizations", ch.Cash50), in("Cash to other organizations", ch.Cash30)))
		r.put(f, "12", non50+cg50+non30+cg20, ex("Gifts other than by cash or check", "Property given this year, at the value the rules allow.", ref("12"), in("Property to 50% organizations", ch.Noncash50), in("Capital gain property to 50% organizations", ch.CapGain50), in("Property to other organizations", ch.Noncash30), in("Capital gain property to other organizations", ch.CapGain20)))
		l13 := r.put(f, "13", afterFloor, ex("Allowed gifts after the limits and the 0.5% floor", "Line 6 of the Charitable Contribution Limitation Worksheet (rebuilt from the law until the IRS publishes it): this year's gifts after the percentage limits, less 0.5% of income.", ref("13"), ln("Gifts allowed after the limits", "f1040sa:ws.charity.52", l52)))
		var l14 int64
		if carryTotal != 0 {
			l14 = r.put(f, "14", carryTotal, ex("Carryover from prior years", "Earlier gifts carried over, within this year's remaining limits.", ref("14")))
		}
		total = r.put(f, "15", l13+l14, ex("Total gifts to charity", "Add lines 13 and 14.", ref("15")))
	} else {
		cashPart := l13 + min64(cash30, l24)
		r.put(f, "11", cashPart, ex("Gifts by cash or check", "Cash gifts allowed after the percentage limits.", ref("11"), in("Cash to 50% organizations", ch.Cash50), in("Cash to other organizations", ch.Cash30)))
		r.put(f, "12", l52-cashPart, ex("Gifts other than by cash or check", "Property gifts allowed after the percentage limits.", ref("12")))
		if carryTotal != 0 {
			r.put(f, "13", carryTotal, ex("Carryover from prior year", "Earlier gifts carried over, within this year's remaining limits.", ref("13")))
		}
		total = r.put(f, "14", l52+carryTotal, ex("Total gifts to charity", "Add lines 11 through 13.", ref("14")))
	}

	// Carryover to next year, by limit. Amounts lost to the 2026 floor carry
	// over only in a year with a percentage-limit carryover (IRC 170(d)(1)(C)).
	next := [5]int64{}
	limited := false
	for i := range next {
		next[i] = (cur[i] - allowed[i]) + (carry[i] - carryUsed[i])
		if cur[i] > allowed[i] {
			limited = true
		}
	}
	if limited {
		for i := range next {
			next[i] += floorLost[i]
		}
	}
	names := []string{"cash60", "noncash50", "thirty", "capgain30", "capgain20"}
	var nextTotal int64
	for i, n := range next {
		if n > 0 {
			r.put(f, "ws.charity.next."+names[i], n, ex("Charity carryover to next year ("+names[i]+")", "Gifts over this year's limits carry over up to five years.", "Pub. 526 (2025), Carryovers"))
			nextTotal += n
		}
	}
	if nextTotal > 0 {
		r.note(NoteLimit, "f1040sa", r.pick("11", "13"), fmt.Sprintf("$%d of gifts to charity is over this year's limits and carries over to next year.", nextTotal))
	}
	if non50+cg50+non30+cg20 > 500 {
		r.note(NoteReview, "f8283", "", "Noncash gifts over $500 need Form 8283 (and a qualified appraisal for items over $5,000); SerieX Tax does not fill Form 8283 yet.")
	}
	return total
}

// overallLimit applies the 2026 limit on itemized deductions (IRC 68 as
// rewritten by Public Law 119-21) and sets Schedule A line 18. The IRS
// worksheet is not published; this rebuilds it from the law. The factor is
// the law's 2/37 unless the input asks for the 5.4% of the published IRS
// worksheets (reconciled deductions research, decision D2).
func (r *ret) overallLimit(total, qbi int64) int64 {
	td := r.td.Itemized
	f := r.sa
	if !td.OverallLimitApplies.Value {
		return total
	}
	ref := r.fref("Schedule A", "line 18")
	measure := r.agi - r.s1aTotal - qbi
	screen := usd(td.OverallLimitStart.Value.MFS)
	yesNo(r, f, "18", measure > screen)
	start := usd(td.OverallLimitStart.Value.For(r.st))
	if measure <= start || total <= 0 {
		return r.put(f, "18", total, ex("Total itemized deductions", "Add lines 4, 7, 10, 15, 16 and 17z; income is below the start of the 37% bracket, so there is no reduction.", ref,
			ln("Form 1040 line 11b less lines 13a and 13b", "", measure)))
	}
	wref := "Itemized Deductions Worksheet, rebuilt from IRC 68 (the 2026 Instructions for Schedule A are not published)"
	w1 := r.put(f, "ws.itemized.1", total, ex("Itemized deductions before the limit", "Schedule A lines 4, 7, 10, 15, 16 and 17z.", wref))
	w4 := r.put(f, "ws.itemized.4", measure, ex("Income for the limit", "Form 1040 line 11b less lines 13a and 13b.", wref))
	w5 := r.put(f, "ws.itemized.5", start, ex("Start of the 37% bracket", "The amount for the filing status.", wref))
	w6 := r.put(f, "ws.itemized.6", w4-w5, ex("Income in the 37% bracket", "Line 4 less line 5.", wref))
	w7 := r.put(f, "ws.itemized.7", min64(w1, w6), ex("Amount the limit applies to", "The smaller of line 1 or line 6.", wref))
	factor, how := td.OverallLimitFactor.Value, "Line 7 times 2/37, the factor in the law (the IRS worksheets published so far print 5.4%)."
	if r.in.ItemizedLimitWorksheetFactor {
		factor, how = td.OverallLimitWorksheetFactor.Value, "Line 7 times 5.4%, the factor the published IRS worksheets print (the law says 2/37)."
	}
	w8 := r.put(f, "ws.itemized.8", mul(w7, factor), ex("Reduction", how, wref))
	l18 := r.put(f, "18", w1-w8, ex("Total itemized deductions", "Line 1 less line 8 of the Itemized Deductions Worksheet.", ref, ln("Worksheet line 9", "f1040sa:ws.itemized.9", w1-w8)))
	r.put(f, "ws.itemized.9", l18, ex("Itemized deductions after the limit", "Line 1 less line 8.", wref))
	other := mul(w7, td.OverallLimitWorksheetFactor.Value)
	otherName := "the 5.4% of the IRS worksheets"
	if r.in.ItemizedLimitWorksheetFactor {
		other, otherName = mul(w7, td.OverallLimitFactor.Value), "the law's 2/37"
	}
	r.note(NoteLimit, "f1040sa", "18", fmt.Sprintf("Itemized deductions are cut by $%d because income reaches the 37%% bracket (the 2026 limit). With %s the cut would be $%d; the final 2026 Schedule A instructions will settle which factor applies.", w8, otherName, other))
	return l18
}

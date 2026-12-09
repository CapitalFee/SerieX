package calc

import (
	"fmt"
)

// scheduleSE fills one Schedule SE per person with net earnings from
// self-employment or church employee income (SlotSelfEmployment) and sets
// r.seTax (Schedule 2 line 4) and r.seDeduction (Schedule 1 line 15). All of
// a person's businesses are combined, so a loss in one lowers the profit of
// another; statutory employee pay is left out (its social security and
// Medicare taxes were withheld). A person whose net earnings are under $400
// owes no self-employment tax: the schedule is figured but not attached, so
// the screens can show why. The optional methods of Part II are not used.
func scheduleSE(r *ret) error {
	st := r.se
	if st == nil {
		return nil
	}
	church := map[Owner]int64{}
	churchIn := map[Owner][]ExplainInput{}
	for _, c := range r.in.SelfEmployment.ChurchEmployeeIncome {
		o := ownerOf(c.Owner)
		church[o] += c.Amount.Cents
		churchIn[o] = append(churchIn[o], in("Church employee income, "+r.name(o), c.Amount))
	}
	for _, o := range []Owner{Taxpayer, Spouse} {
		has := false
		var profit int64
		var ins []ExplainInput
		for _, b := range st.businesses {
			if b.owner == o && b.seSubject() {
				has = true
				profit += b.profit
				ins = append(ins, ln("Schedule C line 31, "+b.label(), seLineRef(b.form, "31"), b.profit))
			}
		}
		if !has && church[o] == 0 {
			continue
		}
		p := &sePerson{owner: o, profit: profit}
		st.people = append(st.people, p)
		r.scheduleSEForm(p, has, ins, church[o], churchIn[o])
	}
	for _, p := range st.people {
		if p.filed {
			r.seTax += p.l12
			r.seDeduction += p.l13
		}
	}
	return nil
}

func (r *ret) scheduleSEForm(p *sePerson, hasBusiness bool, profitIn []ExplainInput, churchCents int64, churchIn []ExplainInput) {
	am := r.se.am
	o := p.owner
	f := r.formCopy("f1040sse", 0, string(o))
	p.form = f
	ref := func(line string) string { return r.fref("Schedule SE", "line "+line) }
	who := r.name(o)

	var l3 int64
	if hasBusiness {
		l2 := r.put(f, "2", p.profit, ex("Net profit or loss from Schedule C", "Line 31 of every Schedule C of "+who+" subject to self-employment tax (not statutory employee pay), combined.", ref("2"), profitIn...))
		l3 = r.put(f, "3", l2, ex("Net farm and nonfarm profit", "Combine lines 1a, 1b and 2 (no farm income here).", ref("3"), ln("Line 2", seLineRef(f, "2"), l2)))
	}
	var l4a int64
	if hasBusiness {
		factor := am.NetEarningsFactor.Value
		if l3 > 0 {
			l4a = r.put(f, "4a", mul(l3, factor), ex("Net earnings from self-employment", "Line 3 times "+sePct(factor)+".", ref("4a"), ln("Line 3", seLineRef(f, "3"), l3)))
		} else {
			l4a = r.put(f, "4a", l3, ex("Net earnings from self-employment", "Line 3 is not more than zero, so the amount from line 3.", ref("4a"), ln("Line 3", seLineRef(f, "3"), l3)))
		}
	}
	p.l4a = l4a
	l4c := l4a
	minNE := usd(am.MinNetEarnings.Value)
	churchFiles := churchCents >= int64(am.ChurchMinimum.Value)
	switch {
	case hasBusiness:
		if l4c < minNE && churchFiles {
			l4c = 0
		}
		r.put(f, "4c", l4c, ex("Net earnings from self-employment", fmt.Sprintf("Combine lines 4a and 4b (no optional method). Under %s means no self-employment tax, unless there is church employee income (then 0).", seUSD(minNE)), ref("4c"), ln("Line 4a", seLineRef(f, "4a"), l4a)))
	case churchFiles:
		r.put(f, "4c", 0, ex("Net earnings from self-employment", "The only income subject to the tax is church employee income: lines 1 through 4b are skipped and line 4c is 0.", r.seInstr("Schedule SE", "You Have Only Church Employee Income Subject to SE Tax")))
	}
	p.l4c = l4c
	if l4c < minNE && !churchFiles {
		p.filed = false
		switch {
		case !hasBusiness:
		case l3 <= 0:
			r.note(NoteLimit, "f1040sse", "4c", fmt.Sprintf("The businesses of %s had no net profit, so no self-employment tax is due.", who))
		default:
			r.note(NoteLimit, "f1040sse", "4c", fmt.Sprintf("Net earnings from self-employment of %s are %s, under %s, so no self-employment tax is due and Schedule SE is not needed.", who, seUSD(l4a), seUSD(minNE)))
		}
		return
	}
	var l5b int64
	if churchCents != 0 {
		l5a := r.put(f, "5a", dollars(churchCents), ex("Church employee income", "Wages from a church or church organization that elected out of social security and Medicare taxes.", ref("5a"), churchIn...))
		l5b = mul(l5a, am.NetEarningsFactor.Value)
		floor := usd(am.ChurchFloor.Value)
		formula := fmt.Sprintf("Line 5a times %s; under %s counts as 0.", sePct(am.NetEarningsFactor.Value), seUSD(floor))
		if l5b < floor {
			l5b = 0
		}
		r.put(f, "5b", l5b, ex("Church employee income subject to the tax", formula, ref("5b"), ln("Line 5a", seLineRef(f, "5a"), l5a)))
	}
	l6 := r.put(f, "6", l4c+l5b, ex("Self-employment income", "Add lines 4c and 5b.", ref("6"), ln("Line 4c", seLineRef(f, "4c"), l4c), ln("Line 5b", seLineRef(f, "5b"), l5b)))
	p.l6 = l6

	base := usd(r.td.Payroll.SSWageBase.Value)
	r.put(f, "ws.se.7", base, ex("Maximum earnings subject to social security tax", fmt.Sprintf("The %d social security wage base, printed on line 7.", r.year), ref("7")))
	var ss int64
	var ssIn []ExplainInput
	for _, w := range r.in.W2s {
		if ownerOf(w.Owner) != o || w.SSWages.Cents+w.SSTips.Cents == 0 {
			continue
		}
		ss += w.SSWages.Cents + w.SSTips.Cents
		ssIn = append(ssIn, in("W-2 boxes 3 and 7, "+w.Employer, Amount{Cents: w.SSWages.Cents + w.SSTips.Cents, Src: firstSrc(w.SSWages, w.SSTips)}))
	}
	// Railroad retirement (tier 1) compensation counts too (line 8a); the
	// RRTA compensation of Form 8959 is that pay, compared with the same base.
	for _, x := range r.in.OtherTaxForms.Medicare.RRTA {
		if ownerOf(x.Owner) == o && x.Compensation.Cents > 0 {
			ss += x.Compensation.Cents
			ssIn = append(ssIn, in("Railroad retirement (tier 1) compensation, "+who, x.Compensation))
		}
	}
	var l10 int64
	if ss != 0 {
		// At or over the wage base the form says to skip lines 8b through 10.
		l8a := r.put(f, "8a", dollars(ss), ex("Social security wages and tips", fmt.Sprintf("Boxes 3 and 7 of every Form W-2 of %s, and railroad retirement (tier 1) compensation. If %s or more, lines 8b through 10 are skipped.", who, seUSD(base)), ref("8a"), ssIn...))
		if l8a < base {
			r.put(f, "8d", l8a, ex("Wages subject to social security tax", "Add lines 8a, 8b and 8c (no Form 4137 or 8919 amounts here).", ref("8d"), ln("Line 8a", seLineRef(f, "8a"), l8a)))
			l9 := r.put(f, "9", base-l8a, ex("Room left under the wage base", "Line 7 less line 8d.", ref("9"), ln("Line 7", seLineRef(f, "ws.se.7"), base), ln("Line 8d", seLineRef(f, "8d"), -l8a)))
			l10 = r.put(f, "10", mul(min64(l6, l9), am.SSRate.Value), ex("Social security part", "The smaller of line 6 or line 9, times "+sePct(am.SSRate.Value)+".", ref("10"), ln("Line 6", seLineRef(f, "6"), l6), ln("Line 9", seLineRef(f, "9"), l9)))
		}
	} else {
		l9 := r.put(f, "9", base, ex("Room left under the wage base", "Line 7 less line 8d (no social security wages).", ref("9"), ln("Line 7", seLineRef(f, "ws.se.7"), base)))
		l10 = r.put(f, "10", mul(min64(l6, l9), am.SSRate.Value), ex("Social security part", "The smaller of line 6 or line 9, times "+sePct(am.SSRate.Value)+".", ref("10"), ln("Line 6", seLineRef(f, "6"), l6), ln("Line 9", seLineRef(f, "9"), l9)))
	}
	if (r.in.Income.TipsNotOnW2.Cents != 0 || r.in.Income.Form8919Wages.Cents != 0) && dollars(ss) < base {
		r.note(NoteUnsupported, "f1040sse", "8b", "Schedule SE lines 8b and 8c (tips on Form 4137 and wages on Form 8919) are left empty: SerieX Tax does not figure those forms, so the social security part of self-employment tax may be too high when the wage base is reached.")
	}
	l11 := r.put(f, "11", mul(l6, am.MedicareRate.Value), ex("Medicare part", "Line 6 times "+sePct(am.MedicareRate.Value)+" (no limit).", ref("11"), ln("Line 6", seLineRef(f, "6"), l6)))
	p.l12 = r.put(f, "12", l10+l11, ex("Self-employment tax", "Add lines 10 and 11; it goes on Schedule 2 line 4.", ref("12"), ln("Line 10", seLineRef(f, "10"), l10), ln("Line 11", seLineRef(f, "11"), l11)))
	p.l13 = r.put(f, "13", mul(p.l12, am.DeductibleShare.Value), ex("Deduction for one-half of self-employment tax", "Line 12 times "+sePct(am.DeductibleShare.Value)+"; it goes on Schedule 1 line 15.", ref("13"), ln("Line 12", seLineRef(f, "12"), p.l12)))
	p.filed = true
	r.attach(f)
}

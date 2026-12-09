package calc

import (
	"fmt"

	"seriextax/internal/taxdata"
)

// Schedule 1-A: the 2025-2028 deductions for qualified tips, qualified
// overtime, car loan interest and seniors. The 2025 form and the 2026 draft
// number their lines differently (the 2026 draft adds per-employer tables),
// so each part is figured once and written with the year's line numbers.

type tipEmployer struct {
	name, ein string
	w2, f4137 Amount
	larger    int64
}

type tipBusiness struct {
	b         BusinessTips
	netIncome int64 // column (v): net profit less other allocable deductions, not below zero
	total     int64 // column (xii)
	counted   int64 // column (xiii)
}

func (r *ret) schedule1A() {
	t := r.td.Schedule1A
	f := r.s1a
	st := r.st
	magi := r.agi
	y26 := r.y26()
	key := func(k25, k26 string) string { return r.pick(k25, k26) }
	ref := func(k25, k26 string) string { return r.fref("Schedule 1-A", "line "+key(k25, k26)) }
	mfs := st == taxdata.MFS
	valid := func(o Owner) bool {
		p := r.person(ownerOf(o))
		return p != nil && p.ValidSSN
	}

	// Part II, qualified tips.
	var emps []tipEmployer
	var busi []tipBusiness
	for _, w := range r.in.W2s {
		if w.QualifiedTips.Cents == 0 && w.TipsForm4137.Cents == 0 {
			continue
		}
		if mfs {
			r.note(NoteLimit, "f1040s1a", "", "The deduction for qualified tips needs a joint return when you are married; it is not allowed when married filing separately.")
			continue
		}
		if !valid(w.Owner) {
			r.note(NoteLimit, "f1040s1a", "", fmt.Sprintf("Tips of %s do not count for the tips deduction without a social security number valid for work.", r.name(w.Owner)))
			continue
		}
		e := tipEmployer{name: w.Employer, ein: w.EIN, w2: w.QualifiedTips, f4137: w.TipsForm4137}
		e.larger = max64(dollars(w.QualifiedTips.Cents), dollars(w.TipsForm4137.Cents))
		emps = append(emps, e)
	}
	for _, b := range r.in.Schedule1A.BusinessTips {
		if mfs || !valid(b.Owner) {
			continue
		}
		x := tipBusiness{b: b}
		x.netIncome = max0(dollars(b.NetProfit.Cents) - dollars(b.OtherDeductions.Cents))
		for _, tp := range b.Tips {
			x.total += dollars(tp.Amount.Cents)
		}
		x.counted = min64(x.netIncome, x.total)
		busi = append(busi, x)
	}
	var tipsDed int64
	if len(emps) > 0 || len(busi) > 0 {
		var empTotal, busTotal int64
		for _, e := range emps {
			empTotal += e.larger
		}
		for _, b := range busi {
			busTotal += b.counted
		}
		if y26 {
			if len(emps) > 5 || len(busi) > 5 {
				r.note(NoteAssumption, "f1040s1a", "4a", "Schedule 1-A has five rows for employers and five for businesses; the rest belong on an attached statement and are counted in the totals.")
			}
			for i, e := range emps {
				if i >= 5 {
					break
				}
				row := fmt.Sprintf("4%c", 'a'+i)
				r.text(f, row+".i", e.name)
				r.text(f, row+".ii", e.ein)
				r.put(f, row+".iii", dollars(e.w2.Cents), ex("Qualified tips in Form W-2 box 12 code TP", "From the employer's Form W-2.", ref("", row), in("W-2 code TP", e.w2)))
				r.put(f, row+".iv", dollars(e.f4137.Cents), ex("Qualified tips on Form 4137", "Form 4137 line 1 column (c) for this employer.", ref("", row), in("Form 4137", e.f4137)))
				r.put(f, row+".v", e.larger, ex("Qualified tips from this employer", "The larger of column (iii) or column (iv).", ref("", row)))
			}
			r.put(f, "5", empTotal, ex("Qualified tips as an employee", "Add lines 4a through 4e, column (v).", ref("", "5")))
			for i, b := range busi {
				if i >= 5 {
					break
				}
				row := fmt.Sprintf("6%c", 'a'+i)
				r.text(f, row+".i", b.b.Business)
				r.text(f, row+".ii", b.b.EIN)
				r.put(f, row+".iii", dollars(b.b.NetProfit.Cents), ex("Net profit of the business", "Schedule C line 31 (or Schedule E or F).", ref("", row), in("Net profit", b.b.NetProfit)))
				r.put(f, row+".iv", dollars(b.b.OtherDeductions.Cents), ex("Other allocable deductions", "Deductible part of SE tax, SE retirement and SE health insurance for this business.", ref("", row), in("Other deductions", b.b.OtherDeductions)))
				r.put(f, row+".v", b.netIncome, ex("Net income of the business", "Column (iii) less column (iv), not below zero.", ref("", row)))
				for j, tp := range b.b.Tips {
					if j >= 3 {
						break
					}
					tinCol, amtCol := []string{"vi", "viii", "x"}[j], []string{"vii", "ix", "xi"}[j]
					amt := dollars(tp.Amount.Cents)
					if j == 2 {
						for _, more := range b.b.Tips[3:] {
							amt += dollars(more.Amount.Cents)
						}
					}
					r.text(f, row+"."+tinCol, tp.PayerTIN)
					r.put(f, row+"."+amtCol, amt, ex("Qualified tips on a Form 1099", "Form 1099-NEC box 1b, 1099-MISC box 13a or 1099-K box 1c.", ref("", row), in("Form 1099 tips", tp.Amount)))
				}
				r.put(f, row+".xii", b.total, ex("Total qualified tips of the business", "Add columns (vii), (ix) and (xi).", ref("", row)))
				r.put(f, row+".xiii", b.counted, ex("Tips that count", "The smaller of column (v) or column (xii).", ref("", row)))
			}
			r.put(f, "7", busTotal, ex("Qualified tips from businesses", "Add lines 6a through 6e, column (xiii).", ref("", "7")))
		} else {
			if len(emps) == 1 {
				e := emps[0]
				r.put(f, "4a", dollars(e.w2.Cents), ex("Qualified tips on Form W-2", "Box 7 or the employer's statement of qualified tips.", ref("4a", ""), in("W-2 qualified tips", e.w2)))
				r.put(f, "4b", dollars(e.f4137.Cents), ex("Qualified tips on Form 4137", "Form 4137 line 1, row A, column (c).", ref("4b", ""), in("Form 4137", e.f4137)))
			}
			if len(emps) > 0 {
				r.put(f, "4c", empTotal, ex("Qualified tips as an employee", "One employer: the larger of line 4a or 4b. More than one: the Qualified Tips From More Than One Employer Worksheet (the larger amount for each employer, added).", r.iref("Instructions for Schedule 1-A, line 4c")))
			}
			if len(busi) > 0 {
				r.put(f, "5", busTotal, ex("Qualified tips from a trade or business", "For each business, its tips up to its net income (Multiple Trades or Businesses Worksheet).", r.iref("Instructions for Schedule 1-A, line 5")))
			}
		}
		l6 := r.put(f, key("6", "8"), empTotal+busTotal, ex("Total qualified tips", "Employee tips plus business tips.", ref("6", "8")))
		capTips := usd(t.TipsMax.Value)
		l7 := r.put(f, key("7", "9"), min64(l6, capTips), ex("Qualified tips up to the limit", fmt.Sprintf("The smaller of the total or $%d (one limit per return).", capTips), ref("7", "9")))
		tipsDed = r.stepPhaseOut(f, l7, magi, usd(t.TipsThreshold.Value.For(st)), t.TipsPhaseOut.Value,
			[6]string{key("8", "10"), key("9", "11"), key("10", "12"), key("11", "13"), key("12", "14"), key("13", "15")}, "Qualified tips deduction")
	}

	// Part III, qualified overtime.
	var otW2, ot1099 int64
	type otRow struct {
		name, ein, tin string
		a              Amount
	}
	var otEmp, otPay []otRow
	for _, w := range r.in.W2s {
		if w.QualifiedOvertime.Cents == 0 {
			continue
		}
		if mfs {
			r.note(NoteLimit, "f1040s1a", "", "The deduction for qualified overtime needs a joint return when you are married; it is not allowed when married filing separately.")
			continue
		}
		if !valid(w.Owner) {
			r.note(NoteLimit, "f1040s1a", "", fmt.Sprintf("Overtime of %s does not count without a social security number valid for work.", r.name(w.Owner)))
			continue
		}
		otW2 += dollars(w.QualifiedOvertime.Cents)
		otEmp = append(otEmp, otRow{name: w.Employer, ein: w.EIN, a: w.QualifiedOvertime})
	}
	for _, o := range r.in.Schedule1A.Overtime1099 {
		if mfs || !valid(o.Owner) {
			continue
		}
		ot1099 += dollars(o.Amount.Cents)
		otPay = append(otPay, otRow{name: o.Business, ein: o.EIN, tin: o.PayerTIN, a: o.Amount})
	}
	var otDed int64
	if len(otEmp) > 0 || len(otPay) > 0 {
		if y26 {
			for i, o := range otEmp {
				if i >= 5 {
					break
				}
				row := fmt.Sprintf("16%c", 'a'+i)
				r.text(f, row+".i", o.name)
				r.text(f, row+".ii", o.ein)
				r.put(f, row+".iii", dollars(o.a.Cents), ex("Qualified overtime in Form W-2 box 12 code TT", "From the employer's Form W-2.", ref("", row), in("W-2 code TT", o.a)))
			}
			r.put(f, "17", otW2, ex("Qualified overtime as an employee", "Add lines 16a through 16e, column (iii).", ref("", "17")))
			for i, o := range otPay {
				if i >= 5 {
					break
				}
				row := fmt.Sprintf("18%c", 'a'+i)
				r.text(f, row+".i", o.name)
				r.text(f, row+".ii", o.ein)
				r.text(f, row+".iii", o.tin)
				r.put(f, row+".iv", dollars(o.a.Cents), ex("Qualified overtime on Form 1099-NEC or 1099-MISC", "Form 1099-NEC box 1d or 1099-MISC box 14.", ref("", row), in("Form 1099 overtime", o.a)))
			}
			r.put(f, "19", ot1099, ex("Qualified overtime on Forms 1099", "Add lines 18a through 18e, column (iv).", ref("", "19")))
			if len(otEmp) > 5 || len(otPay) > 5 {
				r.note(NoteAssumption, "f1040s1a", "16a", "More than five overtime rows: the rest belong on an attached statement and are counted in the totals.")
			}
		} else {
			var ins []ExplainInput
			for _, o := range otEmp {
				ins = append(ins, in("Qualified overtime, "+o.name, o.a))
			}
			r.put(f, "14a", otW2, ex("Qualified overtime on Forms W-2", "The overtime premium the Fair Labor Standards Act requires, from the employer's statement.", ref("14a", ""), ins...))
			if ot1099 != 0 {
				r.put(f, "14b", ot1099, ex("Qualified overtime on Forms 1099", "Form 1099-NEC box 1 or 1099-MISC box 3.", ref("14b", "")))
			}
		}
		l14c := r.put(f, key("14c", "20"), otW2+ot1099, ex("Total qualified overtime", "Employee overtime plus overtime on Forms 1099.", ref("14c", "20")))
		capOT := usd(t.OvertimeMax.Value.For(st))
		l15 := r.put(f, key("15", "21"), min64(l14c, capOT), ex("Qualified overtime up to the limit", fmt.Sprintf("The smaller of the total or $%d ($25,000 on a joint return).", capOT), ref("15", "21")))
		otDed = r.stepPhaseOut(f, l15, magi, usd(t.OvertimeThreshold.Value.For(st)), t.OvertimePhaseOut.Value,
			[6]string{key("16", "22"), key("17", "23"), key("18", "24"), key("19", "25"), key("20", "26"), key("21", "27")}, "Qualified overtime compensation deduction")
	}

	// Part IV, car loan interest (married filing separately may claim it).
	var carDed int64
	if len(r.in.Schedule1A.CarLoans) > 0 {
		var total int64
		for i, c := range r.in.Schedule1A.CarLoans {
			counted := max0(dollars(c.Interest.Cents) - dollars(c.BusinessPart.Cents))
			if !c.OriginalUse || !c.USAssembly {
				r.note(NoteLimit, "f1040s1a", "", fmt.Sprintf("Car loan interest for VIN %s does not qualify: the vehicle must be new (original use starting with you) and assembled in the United States.", c.VIN))
				counted = 0
			}
			total += counted
			if i < 2 {
				row := key(fmt.Sprintf("22%c", 'a'+i), fmt.Sprintf("28%c", 'a'+i))
				r.text(f, row+".i", c.VIN)
				if c.BusinessPart.Cents != 0 {
					r.put(f, row+".ii", dollars(c.BusinessPart.Cents), ex("Interest deducted on Schedule C, E or F", "The business part of the loan interest.", ref(row, row), in("Business part", c.BusinessPart)))
				}
				r.put(f, row+".iii", counted, ex("Interest for Schedule 1-A", "Interest paid less the part deducted on Schedule C, E or F.", ref(row, row), in("Interest paid", c.Interest)))
				if y26 {
					yesNo(r, f, row+".1", c.OriginalUse)
					yesNo(r, f, row+".2", c.USAssembly)
				}
			}
		}
		if len(r.in.Schedule1A.CarLoans) > 2 {
			r.note(NoteAssumption, "f1040s1a", "", "Schedule 1-A has room for two vehicles; the others belong on an attached statement and are counted in the total.")
		}
		l23 := r.put(f, key("23", "29"), total, ex("Total car loan interest", "Add column (iii) of the vehicle rows.", ref("23", "29")))
		capCar := usd(t.CarLoanMax.Value)
		l24 := r.put(f, key("24", "30"), min64(l23, capCar), ex("Car loan interest up to the limit", fmt.Sprintf("The smaller of the total or $%d.", capCar), ref("24", "30")))
		carDed = r.stepPhaseOut(f, l24, magi, usd(t.CarLoanThreshold.Value.For(st)), t.CarLoanPhaseOut.Value,
			[6]string{key("25", "31"), key("26", "32"), key("27", "33"), key("28", "34"), key("29", "35"), key("30", "36")}, "Qualified passenger vehicle loan interest deduction")
	}

	// Part V, enhanced deduction for seniors.
	cut := t.SeniorBornBefore.Value
	youQ := r.in.Taxpayer.ValidSSN && r.counts65(&r.in.Taxpayer, cut)
	spQ := r.joint() && r.in.Spouse != nil && r.in.Spouse.ValidSSN && r.counts65(r.in.Spouse, cut)
	var senDed int64
	if mfs && (r.counts65(&r.in.Taxpayer, cut)) {
		r.note(NoteLimit, "f1040s1a", "", "The senior deduction needs a joint return when you are married; it is not allowed when married filing separately.")
	}
	if !mfs && (youQ || spQ) {
		amt := usd(t.SeniorAmount.Value)
		l31 := r.put(f, key("31", "37"), magi, ex("Modified adjusted gross income", "From line 3.", ref("31", "37")))
		l32 := r.put(f, key("32", "38"), usd(t.SeniorThreshold.Value.For(st)), ex("Phase-out start", "$150,000 on a joint return; $75,000 otherwise.", ref("32", "38")))
		per := amt
		if l31 > l32 {
			l33 := r.put(f, key("33", "39"), l31-l32, ex("Income over the start", fmt.Sprintf("Line %s less line %s.", key("31", "37"), key("32", "38")), ref("33", "39")))
			l34 := r.put(f, key("34", "40"), mul(l33, t.SeniorRate.Value), ex("Reduction", fmt.Sprintf("Line %s times 6%%.", key("33", "39")), ref("34", "40")))
			per = max0(amt - l34)
			r.note(NoteLimit, "f1040s1a", key("35", "41"), fmt.Sprintf("The senior deduction is reduced to $%d per person because income is over $%d.", per, l32))
		}
		r.put(f, key("35", "41"), per, ex("Senior deduction per person", fmt.Sprintf("$%d less line %s, not below zero.", amt, key("34", "40")), ref("35", "41")))
		var a, b int64
		if youQ {
			a = r.put(f, key("36a", "42a"), per, ex("Your senior deduction", "You have a valid SSN and are 65 or older at the end of the year.", ref("36a", "42a")))
		}
		if spQ {
			b = r.put(f, key("36b", "42b"), per, ex("Spouse's senior deduction", "Joint return; your spouse has a valid SSN and is 65 or older at the end of the year.", ref("36b", "42b")))
		}
		senDed = r.put(f, key("37", "43"), a+b, ex("Enhanced deduction for seniors", fmt.Sprintf("Add lines %s and %s.", key("36a", "42a"), key("36b", "42b")), ref("37", "43")))
	}

	total := tipsDed + otDed + carDed + senDed
	if total == 0 {
		return
	}
	r.attach(f)
	r.put(f, "1", magi, ex("Adjusted gross income", "Form 1040 line 11b.", ref("1", "1"), ln("Form 1040 line 11b", "f1040:11b", magi)))
	r.put(f, "2e", 0, ex("Excluded income", "Puerto Rico income and Forms 2555 and 4563 exclusions (none here).", ref("2e", "2e")))
	r.put(f, "3", magi, ex("Modified adjusted gross income", "Add lines 1 and 2e.", ref("3", "3")))
	r.s1aTotal = r.put(f, key("38", "44"), total, ex("Additional deductions", "Add the tips, overtime, car loan interest and senior deductions.", ref("38", "44"),
		ln("Tips", "", tipsDed), ln("Overtime", "", otDed), ln("Car loan interest", "", carDed), ln("Seniors", "", senDed)))
}

// stepPhaseOut writes the six phase-out lines shared by tips, overtime and
// car loan interest: MAGI, threshold, excess, steps, reduction, result.
func (r *ret) stepPhaseOut(f *Form, amount, magi, threshold int64, p taxdata.PhaseStep, keys [6]string, label string) int64 {
	ref := func(k string) string { return r.fref("Schedule 1-A", "line "+k) }
	r.put(f, keys[0], magi, ex("Modified adjusted gross income", "From line 3.", ref(keys[0])))
	r.put(f, keys[1], threshold, ex("Phase-out start", "The amount for the filing status.", ref(keys[1])))
	if magi <= threshold {
		return r.put(f, keys[5], amount, ex(label, "Income is not over the start, so there is no reduction.", ref(keys[5])))
	}
	excess := r.put(f, keys[2], magi-threshold, ex("Income over the start", "Modified adjusted gross income (line 3) less the start.", ref(keys[2])))
	steps := p.Steps(excess * 100)
	how := "rounded down to a whole number"
	if p.Round == "up" {
		how = "rounded up to the next whole number"
	}
	r.put(f, keys[3], steps, ex("Steps of $1,000", "The excess divided by $1,000, "+how+".", ref(keys[3])))
	cut := r.put(f, keys[4], steps*usd(p.PerStep), ex("Reduction", fmt.Sprintf("Steps times $%d.", usd(p.PerStep)), ref(keys[4])))
	res := max0(amount - cut)
	if cut > 0 {
		r.note(NoteLimit, "f1040s1a", keys[5], fmt.Sprintf("%s reduced by $%d because income is over $%d.", label, min64(cut, amount), threshold))
	}
	return r.put(f, keys[5], res, ex(label, "The amount less the reduction, not below zero.", ref(keys[5])))
}

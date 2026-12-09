package calc

import (
	"fmt"
	"strings"
)

func init() { register(SlotOtherTaxes, "f8959", form8959) }

// employerMedicareCutoff: employers withhold the Additional Medicare Tax on
// wages they pay over $200,000 in the year, whatever the filing status
// (Instructions for Form 8959); a single W-2 over it means filing the form.
const employerMedicareCutoff = 200000

// form8959 figures the Additional Medicare Tax: 0.9% of Medicare wages, RRTA
// compensation and self-employment income over the threshold for the filing
// status (wages lower the self-employment threshold; RRTA compensation is
// measured alone), and the Additional Medicare Tax withheld (line 24, which
// the core adds to Form 1040 line 25c). The 2026 draft moves RRTA to Part II
// and self-employment income to Part IV, and splits the total between
// Schedule 2 lines 17b and 11.
func form8959(r *ret) error {
	ot := r.otherTax()
	m := r.in.OtherTaxForms.Medicare
	threshold := ot.MedicareAddlThreshold.V.For(r.st)
	rate := ot.MedicareAddlRate.V
	y26 := r.y26()
	f := r.form("f8959")
	ref := func(line string) string { return r.fref("Form 8959", "line "+line) }
	iref := func(what string) string { return r.formInstr("Form 8959", what) }
	key := func(l2025, l2026 string) string { return r.pick(l2025, l2026) }
	ratePct := pctText(rate)

	// Part I: Medicare wages.
	var box5, box6 int64
	var in5, in6 []ExplainInput
	mustFile := false
	for _, w := range r.in.W2s {
		if w.MedicareWages.Cents != 0 {
			box5 += w.MedicareWages.Cents
			in5 = append(in5, in("W-2 box 5, "+w.Employer, w.MedicareWages))
		}
		if dollars(w.MedicareWages.Cents) > employerMedicareCutoff {
			mustFile = true
		}
		if w.MedicareTax.Cents != 0 {
			box6 += w.MedicareTax.Cents
			in6 = append(in6, in("W-2 box 6, "+w.Employer, w.MedicareTax))
		}
		for _, b := range w.Box12 {
			switch strings.ToUpper(b.Code) {
			case "B", "N": // uncollected Medicare tax on tips and group-term life insurance
				box6 += b.Amount.Cents
				in6 = append(in6, in("W-2 box 12 code "+strings.ToUpper(b.Code)+", "+w.Employer, b.Amount))
			}
		}
	}
	tips := m.UnreportedTips
	tipsLabel := "Form 4137 line 6"
	if tips.Cents == 0 {
		tips = r.in.Income.TipsNotOnW2
		tipsLabel = "Tips not reported to the employer (Form 1040 line 1c)"
	}
	wages8919 := r.in.Income.Form8919Wages
	l1 := dollars(box5)
	l2 := dollars(tips.Cents)
	l3 := dollars(wages8919.Cents)
	l4 := l1 + l2 + l3

	// Part II (2026) or III (2025): RRTA compensation.
	var rrta, rrtaWithheld int64
	var rrtaIn, rrtaWIn []ExplainInput
	for _, x := range m.RRTA {
		rrta += x.Compensation.Cents
		rrtaWithheld += x.AddlWithheld.Cents
		if x.Compensation.Cents != 0 {
			rrtaIn = append(rrtaIn, in("Railroad retirement (RRTA) compensation, "+r.name(ownerOf(x.Owner)), x.Compensation))
		}
		if x.AddlWithheld.Cents != 0 {
			rrtaWIn = append(rrtaWIn, in("Additional Medicare Tax withheld on railroad retirement (RRTA) compensation, "+r.name(ownerOf(x.Owner)), x.AddlWithheld))
		}
		if dollars(x.Compensation.Cents) > employerMedicareCutoff {
			mustFile = true
		}
	}
	rc := dollars(rrta)

	// Self-employment income: Schedule SE line 6 of each person; a loss
	// counts as zero.
	var se int64
	var seIn []ExplainInput
	for _, s := range r.forms {
		if s.ID != "f1040sse" || !r.attached[s] {
			continue
		}
		if v := s.Lines["6"]; v > 0 {
			se += v
			seIn = append(seIn, ln("Schedule SE line 6, "+r.name(ownerOf(Owner(s.Owner))), "f1040sse:6", v))
		}
	}

	if l4+se > threshold || rc > threshold {
		mustFile = true
	}
	if !mustFile {
		return nil
	}
	r.attach(f)

	r.put(f, "1", l1, ex("Medicare wages and tips", "Box 5 of every Form W-2 (both spouses on a joint return).", ref("1"), in5...))
	if l2 != 0 {
		r.put(f, "2", l2, ex("Unreported tips", "Tips subject to Medicare tax from Form 4137 line 6.", ref("2"), in(tipsLabel, tips)))
	}
	if l3 != 0 {
		r.put(f, "3", l3, ex("Wages from Form 8919", "Form 8919 line 6.", ref("3"), in("Form 8919 wages", wages8919)))
	}
	r.put(f, "4", l4, ex("Total Medicare wages", "Add lines 1 through 3.", ref("4"), ln("Line 1", "f8959:1", l1), ln("Line 2", "f8959:2", l2), ln("Line 3", "f8959:3", l3)))
	r.put(f, "5", threshold, ex("Threshold", fmt.Sprintf("%s for the filing status ($250,000 joint, $125,000 separate, $200,000 for everyone else).", dollarsText(threshold)), ref("5")))
	l6 := r.put(f, "6", max0(l4-threshold), ex("Medicare wages over the threshold", "Line 4 less line 5, not below zero.", ref("6"), ln("Line 4", "f8959:4", l4), ln("Line 5", "f8959:5", -threshold)))
	l7 := r.put(f, "7", mul(l6, rate), ex("Additional Medicare Tax on Medicare wages", "Line 6 times "+ratePct+".", ref("7"), ln("Line 6", "f8959:6", l6)))

	var rrtaTax int64
	if rc != 0 {
		c, t, over, tax := key("14", "8"), key("15", "9"), key("16", "10"), key("17", "11")
		r.put(f, c, rc, ex("Railroad retirement (RRTA) compensation and tips", "Form W-2 box 14a (2025: box 14) of both spouses.", ref(c), rrtaIn...))
		r.put(f, t, threshold, ex("Threshold", "The same threshold as line 5; railroad retirement (RRTA) compensation is measured on its own.", ref(t)))
		o := r.put(f, over, max0(rc-threshold), ex("Railroad retirement (RRTA) compensation over the threshold", fmt.Sprintf("Line %s less line %s, not below zero.", c, t), ref(over), ln("Line "+c, "f8959:"+c, rc), ln("Line "+t, "f8959:"+t, -threshold)))
		rrtaTax = r.put(f, tax, mul(o, rate), ex("Additional Medicare Tax on railroad retirement (RRTA) compensation", fmt.Sprintf("Line %s times %s.", over, ratePct), ref(tax), ln("Line "+over, "f8959:"+over, o)))
	}
	if y26 {
		r.put(f, "12", l7+rrtaTax, ex("Additional Medicare Tax on Medicare wages and railroad retirement (RRTA) compensation", "Add lines 7 and 11; also on Schedule 2 line 17b.", ref("12"), ln("Line 7", "f8959:7", l7), ln("Line 11", "f8959:11", rrtaTax)))
	}

	var seTax int64
	if se != 0 {
		inc, t, wl, room, over, tax := key("8", "13"), key("9", "14"), key("10", "15"), key("11", "16"), key("12", "17"), key("13", "18")
		r.put(f, inc, se, ex("Self-employment income", "Schedule SE line 6 of each spouse; a loss counts as zero.", ref(inc), seIn...))
		r.put(f, t, threshold, ex("Threshold", "The same threshold as line 5.", ref(t)))
		r.put(f, wl, l4, ex("Medicare wages", "The amount from line 4.", ref(wl), ln("Line 4", "f8959:4", l4)))
		rm := r.put(f, room, max0(threshold-l4), ex("Threshold left for self-employment income", fmt.Sprintf("Line %s less line %s, not below zero: wages use the threshold first.", t, wl), ref(room), ln("Line "+t, "f8959:"+t, threshold), ln("Line "+wl, "f8959:"+wl, -l4)))
		o := r.put(f, over, max0(se-rm), ex("Self-employment income over the threshold", fmt.Sprintf("Line %s less line %s, not below zero.", inc, room), ref(over), ln("Line "+inc, "f8959:"+inc, se), ln("Line "+room, "f8959:"+room, -rm)))
		seTax = r.put(f, tax, mul(o, rate), ex("Additional Medicare Tax on self-employment income", fmt.Sprintf("Line %s times %s.", over, ratePct), ref(tax), ln("Line "+over, "f8959:"+over, o)))
	}
	if !y26 {
		r.put(f, "18", l7+seTax+rrtaTax, ex("Total Additional Medicare Tax", "Add lines 7, 13 and 17; also on Schedule 2 line 11.", ref("18"),
			ln("Line 7", "f8959:7", l7), ln("Line 13", "f8959:13", seTax), ln("Line 17", "f8959:17", rrtaTax)))
	}

	// Part V: withholding reconciliation.
	var l22, l23 int64
	if l1 != 0 || rc != 0 {
		l19 := r.put(f, "19", dollars(box6), ex("Medicare tax withheld", "Box 6 of every Form W-2, plus uncollected Medicare tax in box 12 codes B and N.", ref("19"), in6...))
		r.put(f, "20", l1, ex("Medicare wages", "The amount from line 1.", ref("20"), ln("Line 1", "f8959:1", l1)))
		l21 := r.put(f, "21", mul(l1, ot.MedicareRate.V), ex("Regular Medicare tax on those wages", "Line 20 times "+pctText(ot.MedicareRate.V)+".", ref("21"), ln("Line 20", "f8959:20", l1)))
		l22 = r.put(f, "22", max0(l19-l21), ex("Additional Medicare Tax withheld on Medicare wages", "Line 19 less line 21, not below zero.", ref("22"), ln("Line 19", "f8959:19", l19), ln("Line 21", "f8959:21", -l21)))
		if rrtaWithheld != 0 {
			l23 = r.put(f, "23", dollars(rrtaWithheld), ex("Additional Medicare Tax withheld on railroad retirement (RRTA) compensation", "Form W-2 box 14a.", ref("23"), rrtaWIn...))
		}
		r.put(f, "24", l22+l23, ex("Total Additional Medicare Tax withheld", "Add lines 22 and 23; it goes on Form 1040 line 25c with the income tax withheld.", iref("Line 24"), ln("Line 22", "f8959:22", l22), ln("Line 23", "f8959:23", l23)))
	}

	r.addlMedicareWages = l7 + rrtaTax
	r.addlMedicareSE = seTax
	r.addlMedicareWithheld = l22 + l23
	if len(m.RRTA) > 0 {
		r.note(NoteUnsupported, "f1040s3", "11", "Railroad retirement (tier 1) tax is not counted for the excess social security credit on Schedule 3 line 11; figure it on the worksheet in the Form 1040 instructions if two employers withheld it.")
	}
	return nil
}

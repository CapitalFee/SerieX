package calc

import (
	"fmt"

	"seriextax/internal/taxdata"
)

func init() { register(SlotAMT, "f6251", form6251) }

// amtPart1Lines are the Part I adjustment lines in form order.
var amtPart1Lines = []string{"2a", "2b", "2c", "2d", "2e", "2f", "2g", "2h", "2i", "2j", "2k", "2l", "2m", "2n", "2o", "2p", "2q", "2r", "2s", "2t", "3"}

// amtGains is Schedule D refigured for the AMT (Instructions for Form 6251,
// "Lines 13, 14, and 15"): the regular amounts plus the AMT gain
// differences. The 28% rate gain and unrecaptured section 1250 gain stay as
// figured for the regular tax.
type amtGains struct {
	st, lt, net    int64 // AMT Schedule D lines 7, 15 and 16
	line7a         int64 // the AMT amount for Form 1040 line 7a (losses limited)
	ncg            int64 // AMT net capital gain
	refigured      bool  // the AMT differs from the regular Schedule D
	schedD         bool  // a Schedule D (regular or AMT) exists
	sdtw           bool  // the AMT Schedule D Tax Worksheet applies
	r28, u1250     int64 // Schedule D lines 18 and 19
	f4952g, f4952e int64
}

// amtSchedD returns Schedule D refigured for the AMT, or with refigure false
// the regular amounts (the Who Must File test made without lines 2c through
// 3, which hold the AMT gain differences on line 2k).
func (r *ret) amtSchedD(refigure bool) amtGains {
	a := r.in.OtherTaxForms.AMT
	cg := r.in.CapitalGains
	g := amtGains{r28: r.sdLine18, u1250: r.sdLine19, f4952g: dollars(cg.Form4952Line4g.Cents), f4952e: dollars(cg.Form4952Line4e.Cents)}
	var dST, dLT int64
	if refigure {
		dST, dLT = dollars(a.GainShortTerm.Cents), dollars(a.GainLongTerm.Cents)
	}
	g.refigured = dST != 0 || dLT != 0
	g.schedD = r.schedDRequired || g.refigured
	if r.schedDRequired {
		g.st, g.lt = r.sdLine7+dST, r.sdLine15+dLT
	} else {
		// Without Schedule D, line 7a holds only capital gain distributions
		// (long-term gain).
		g.st, g.lt = dST, r.capGainDist+dLT
	}
	g.net = g.st + g.lt
	g.line7a = g.net
	if g.net < 0 {
		g.line7a = max64(g.net, -usd(r.td.CapitalGains.LossLimit.Value.For(r.st)))
	}
	if g.lt > 0 && g.net > 0 {
		g.ncg = min64(g.lt, g.net)
	}
	g.sdtw = g.schedD && ((g.r28 > 0 || g.u1250 > 0) && g.lt > 0 && g.net > 0) || cg.Form4952
	return g
}

// amtFormula is the 26%/28% tax on an amount (Form 6251 lines 7, 18, 39).
func (r *ret) amtFormula(x int64) int64 {
	ot := r.otherTax()
	if x <= 0 {
		return 0
	}
	if x <= ot.AMTBreakpoint.V.For(r.st) {
		return mul(x, ot.AMTLowRate.V)
	}
	return mul(x, ot.AMTHighRate.V) - ot.AMTSubtraction.V.For(r.st)
}

func (r *ret) amtFormulaText() string {
	ot := r.otherTax()
	return fmt.Sprintf("26%% of the amount up to %s; above it, 28%% less %s.", dollarsText(ot.AMTBreakpoint.V.For(r.st)), dollarsText(ot.AMTSubtraction.V.For(r.st)))
}

// form6251 figures the alternative minimum tax (Form 6251, Parts I to III)
// and sets r.amt (Schedule 2 line 2). It runs right after line 16, before
// Schedule 2 Part I and the credits, so it figures Schedule 2 line 1z and
// Schedule 3 line 1 the way the core will. The form is attached when it
// applies (Instructions for Form 6251, Who Must File); otherwise its lines
// stay for comparison, as an unused form.
func form6251(r *ret) error {
	ot := r.otherTax()
	a := r.in.OtherTaxForms.AMT
	f := r.form("f6251")
	ref := func(line string) string { return r.fref("Form 6251", "line "+line) }
	iref := func(what string) string { return r.formInstr("Form 6251", what) }
	amts, types := lineInputs(a.Lines)
	entered := func(line string) int64 { return dollars(amts[line].Cents) }
	lines := map[string]int64{}
	put := func(line string, v int64, e Explain) int64 {
		lines[line] = v
		if v == 0 {
			return 0
		}
		return r.put(f, line, v, e)
	}

	// Part I: alternative minimum taxable income.
	seniorKey := r.pick("37", "43")
	senior := r.s1a.Lines[seniorKey]
	l1a := r.put(f, "1a", r.l14-senior, ex("Deductions other than the senior deduction", fmt.Sprintf("Form 1040 line 14 less Schedule 1-A line %s (the senior deduction is added back for the alternative minimum tax).", seniorKey), ref("1a"),
		ln("Form 1040 line 14", "f1040:14", r.l14), ln("Schedule 1-A line "+seniorKey, "f1040s1a:"+seniorKey, -senior)))
	l1b := r.put(f, "1b", r.agi-l1a, ex("Income after those deductions", "Form 1040 line 11b less line 1a (may be negative).", ref("1b"), ln("Form 1040 line 11b", "f1040:11b", r.agi), ln("Line 1a", "f6251:1a", -l1a)))

	if r.itemizing {
		put("2a", r.sa.Lines["7"], ex("Taxes", "The taxes deducted on Schedule A line 7, which the alternative minimum tax does not allow.", iref("Line 2a"), ln("Schedule A line 7", "f1040sa:7", r.sa.Lines["7"])))
	} else {
		put("2a", r.l12e, ex("Standard deduction", "The standard deduction on Form 1040 line 12e, which the alternative minimum tax does not allow.", iref("Line 2a"), ln("Form 1040 line 12e", "f1040:12e", r.l12e)))
	}
	refunds := r.s1v["1"] + dollars(a.OtherTaxRefunds.Cents)
	put("2b", -refunds, ex("Tax refunds", "State and local income tax refund on Schedule 1 line 1, and refunds of other taxes on line 8z, subtracted (the taxes were not deducted for the alternative minimum tax).", iref("Line 2b"),
		ln("Schedule 1 line 1", "f1040s1:1", r.s1v["1"]), in("Other tax refunds on Schedule 1 line 8z", a.OtherTaxRefunds)))
	for _, k := range []string{"2c", "2d"} {
		put(k, entered(k), ex(amtEnteredLines[k], "Amount figured for the alternative minimum tax and entered.", iref("Line "+k), in(amtEnteredLines[k], amts[k])))
	}
	put("2e", -r.s1v["8a"], ex("Net operating loss deduction", "Schedule 1 line 8a, as a positive amount.", ref("2e"), ln("Schedule 1 line 8a", "f1040s1:8a", r.s1v["8a"])))
	var pab int64
	var pabIn []ExplainInput
	for _, x := range r.in.Interest {
		if x.PrivateActivity.Cents != 0 {
			pab += x.PrivateActivity.Cents
			pabIn = append(pabIn, in("1099-INT box 9, "+x.Payer, x.PrivateActivity))
		}
	}
	for _, x := range r.in.Dividends {
		if x.PrivateActivity.Cents != 0 {
			pab += x.PrivateActivity.Cents
			pabIn = append(pabIn, in("1099-DIV box 13, "+x.Payer, x.PrivateActivity))
		}
	}
	put("2g", dollars(pab), ex("Interest from specified private activity bonds", "Form 1099-INT box 9 and Form 1099-DIV box 13: tax-exempt for the regular tax but taxed for the alternative minimum tax.", iref("Line 2g"), pabIn...))
	put("2h", mul(dollars(a.QSBSExcludedGain.Cents), ot.AMTQSBSRate.V), ex("Qualified small business stock", "7% of the section 1202 gain excluded on stock acquired before September 28, 2010.", iref("Line 2h"), in("Excluded section 1202 gain", a.QSBSExcludedGain)))
	put("2i", dollars(a.ISOSpread.Cents), ex("Exercise of incentive stock options", "Value of the shares at exercise less the price paid, for options exercised and not sold this year.", iref("Line 2i"), in("Incentive stock option spread", a.ISOSpread)))
	put("2j", entered("2j"), ex(amtEnteredLines["2j"], "Amount from Schedule K-1 (Form 1041) and entered.", iref("Line 2j"), in(amtEnteredLines["2j"], amts["2j"])))
	g := r.amtSchedD(true)
	capital := g.line7a - r.l7a
	if !g.refigured {
		capital = 0
	}
	put("2k", capital+entered("2k"), ex("Disposition of property", "Gain or loss for the alternative minimum tax less the regular gain or loss: Schedule D refigured for the alternative minimum tax (its Form 1040 line 7a amount less line 7a) plus other dispositions entered (Forms 4797 and 4684, disqualifying dispositions).", iref("Line 2k"),
		ExplainInput{Label: "Schedule D refigured for the alternative minimum tax, less the regular Schedule D", Cents: capital * 100}, in("Other dispositions", amts["2k"])))
	for _, k := range []string{"2l", "2m", "2n", "2o", "2p", "2q", "2r", "2s", "2t"} {
		put(k, entered(k), ex(amtEnteredLines[k], "Amount figured for the alternative minimum tax and entered.", iref("Line "+k), in(amtEnteredLines[k], amts[k])))
	}
	l3 := entered("3")
	l3In := []ExplainInput{in(amtEnteredLines["3"], amts["3"])}
	how3 := "Other adjustments figured for the alternative minimum tax and entered."
	if cut := r.sa.Lines["ws.itemized.8"]; r.itemizing && cut > 0 {
		// IRC 56(b)(1)(E): the limit on itemized deductions (section 68)
		// does not apply for the AMT, so its reduction comes back off.
		l3 -= cut
		l3In = append(l3In, ln("Limit on itemized deductions taken back (Schedule A worksheet line 8)", "f1040sa:ws.itemized.8", -cut))
		how3 = "Adjustments entered, less the 2026 reduction of itemized deductions: section 68 does not apply for the alternative minimum tax (IRC 56(b)(1)(E))."
		r.note(NoteReview, "f6251", "3", fmt.Sprintf("The 2026 limit on itemized deductions does not apply for the alternative minimum tax, so its %s reduction is taken back on line 3; the 2026 Instructions for Form 6251, not yet published, may name another line.", dollarsText(cut)))
	}
	put("3", l3, ex("Other adjustments", how3, iref("Line 3"), l3In...))

	// Line 2f: the alternative tax net operating loss deduction is limited
	// to 90% of the alternative minimum taxable income figured without it.
	sumAdj := func() int64 {
		var s int64
		for _, k := range amtPart1Lines {
			s += lines[k]
		}
		return s
	}
	if l2f := entered("2f"); l2f != 0 {
		without := l1b + sumAdj()
		limit := mulFrac(max0(without), 9, 10)
		if -l2f > limit {
			r.note(NoteLimit, "f6251", "2f", fmt.Sprintf("The alternative tax net operating loss deduction is limited to 90%% of the alternative minimum taxable income figured without it: %s of %s.", dollarsText(limit), dollarsText(-l2f)))
			l2f = -limit
		}
		put("2f", l2f, ex(amtEnteredLines["2f"], "Amount figured for the alternative minimum tax and entered, at most 90% of the alternative minimum taxable income figured without it.", iref("Line 2f"), in(amtEnteredLines["2f"], amts["2f"])))
	}
	for _, k := range amtPart1Lines {
		if t := types[k]; t != "" {
			r.text(f, k+".type", t)
		}
	}

	pre := l1b + sumAdj()
	preIn := []ExplainInput{ln("Line 1b", "f6251:1b", l1b)}
	for _, k := range amtPart1Lines {
		if v := lines[k]; v != 0 {
			preIn = append(preIn, ln("Line "+k, "f6251:"+k, v))
		}
	}
	l10, ftc, ftc1116 := r.amtLine10()
	res := r.amtFigure(f, pre, preIn, g, true)
	l7 := res.l7

	// Line 8: AMT foreign tax credit, needed only when line 7 is over line 10.
	var l8 int64
	if l7 > l10 && ftc > 0 {
		l8 = ftc
		how := "The foreign tax credit was claimed without Form 1116, so the alternative minimum tax foreign tax credit is the same (Schedule 3 line 1)."
		ins := []ExplainInput{ExplainInput{Label: "Foreign tax credit (Schedule 3 line 1)", Cents: ftc * 100}}
		if ftc1116 {
			if a.ForeignTaxCredit.Cents > 0 {
				l8 = dollars(a.ForeignTaxCredit.Cents)
				how = "From a Form 1116 figured for the alternative minimum tax elsewhere, and entered."
				ins = []ExplainInput{in("Alternative minimum tax foreign tax credit (its own Form 1116)", a.ForeignTaxCredit)}
			} else {
				how = "The regular foreign tax credit from Form 1116, used because no amount from a Form 1116 for the alternative minimum tax was entered."
				r.note(NoteReview, "f6251", "8", "The foreign tax credit came from Form 1116, so the alternative minimum tax foreign tax credit needs its own Form 1116; SerieX used the regular credit. Enter that amount to replace it.")
			}
		}
		l8 = r.put(f, "8", min64(l8, l7), ex("Alternative minimum tax foreign tax credit", how+" At most line 7.", iref("Line 8"), ins...))
	}
	l9 := r.put(f, "9", l7-l8, ex("Tentative minimum tax", "Line 7 less line 8.", ref("9"), ln("Line 7", "f6251:7", l7), ln("Line 8", "f6251:8", -l8)))
	r.put(f, "10", l10, ex("Regular tax", "Form 1040 line 16 plus Schedule 2 line 1z, less the foreign tax credit (Schedule 3 line 1) and any Form 8978 credit; not below zero.", ref("10"),
		ln("Form 1040 line 16", "f1040:16", r.l16), ExplainInput{Label: "Foreign tax credit", Cents: -ftc * 100}))
	amt := max0(l9 - l10)
	r.put(f, "11", amt, ex("Alternative minimum tax", "Line 9 less line 10, not below zero; it goes on Schedule 2 line 2.", ref("11"), ln("Line 9", "f6251:9", l9), ln("Line 10", "f6251:10", -l10)))

	// Who must attach Form 6251 (Instructions for Form 6251, Who Must File):
	// line 7 over line 10, even when the foreign tax credit on line 8 leaves
	// no tax (item 1); negative adjustments on lines 2c through 3 without
	// which line 7 would be over line 10 (item 4); or a credit the tentative
	// minimum tax limits (items 2 and 3).
	attach := l7 > l10
	reason := ""
	if attach && amt == 0 {
		reason = "line 7 (the tentative minimum tax before the foreign tax credit) is more than line 10 (the regular tax); the foreign tax credit on line 8 leaves no alternative minimum tax"
	}
	if !attach {
		var neg int64
		for _, k := range amtPart1Lines[2:] { // lines 2c through 3
			neg += lines[k]
		}
		if neg < 0 && r.amtFigure(f, pre-neg, nil, r.amtSchedD(false), false).l7 > l10 {
			attach, reason = true, "the adjustments on lines 2c through 3 are negative and, without them, line 7 would be more than line 10"
		}
	}
	cr, _ := lineInputs(r.in.Credits.Lines)
	for k, name := range map[string]string{"6a": "the general business credit", "6b": "the credit for prior year minimum tax (Form 8801)", "6i": "the qualified electric vehicle credit (Form 8834)", "6j": "the alternative fuel vehicle refueling property credit (Form 8911)"} {
		if cr[k].Cents > 0 {
			if !attach {
				attach, reason = true, "the return claims "+name
			}
			r.note(NoteReview, "f6251", "9", fmt.Sprintf("The return claims %s, which the tentative minimum tax (Form 6251 line 9) can limit; SerieX takes the credit as entered without refiguring that limit.", name))
		}
	}
	if attach {
		r.attach(f)
		r.amt = amt
	} else {
		// Kept for comparison only when it says something: a taxable excess
		// on line 6, or an adjustment on lines 2c through 3 (such as private
		// activity bond interest, so that box shows where it went).
		useful := res.l6 > 0
		for _, k := range amtPart1Lines[2:] {
			useful = useful || lines[k] != 0
		}
		if !useful {
			r.dropForm(f)
		}
	}
	if amt > 0 {
		r.note(NoteLimit, "f6251", "11", fmt.Sprintf("The alternative minimum tax adds %s: the tentative minimum tax (%s) is more than the regular tax (%s). Form 6251 is included.", dollarsText(amt), dollarsText(l9), dollarsText(l10)))
	} else if attach && reason != "" {
		r.note(NoteAssumption, "f6251", "", "Form 6251 is included because "+reason+".")
	}
	return nil
}

// amtLine10 figures Form 6251 line 10 and the foreign tax credit the core
// will take on Schedule 3 line 1 (credits.go foreignTaxCredit): it is not
// known yet, because the AMT comes before the credits.
func (r *ret) amtLine10() (l10, ftc int64, via1116 bool) {
	ot, _ := lineInputs(r.in.OtherTaxes.Lines)
	var z int64 // Schedule 2 line 1z
	for _, k := range []string{"1a", "1b", "1c", "1d", "1e", "1f", "1y"} {
		z += dollars(ot[k].Cents)
	}
	cr, _ := lineInputs(r.in.Credits.Lines)
	f8978 := max0(dollars(cr["6l"].Cents))
	regular := r.l16 + z
	room := max0(regular - f8978)
	c := r.in.Credits
	switch {
	case c.ForeignTaxCredit1116.Cents > 0:
		ftc, via1116 = min64(dollars(c.ForeignTaxCredit1116.Cents), room), true
	case r.foreignTaxCents != 0 && !c.NoForeignTaxCredit:
		if tax := dollars(r.foreignTaxCents); tax <= usd(r.td.ForeignTax.NoFormLimit.Value.For(r.st)) {
			ftc = min64(tax, regular, room)
		}
	}
	return max0(regular - ftc - f8978), ftc, via1116
}

type amtResult struct{ l4, l5, l6, l7 int64 }

// amtFigure runs lines 4 to 7 (and Part III) from the total of lines 1b to
// 3 (preIn lists them for line 4's explanation). With write false it only
// returns the result (the Who Must File test).
func (r *ret) amtFigure(f *Form, pre int64, preIn []ExplainInput, g amtGains, write bool) amtResult {
	ot := r.otherTax()
	st := r.st
	ref := func(line string) string { return r.fref("Form 6251", "line "+line) }
	iref := func(what string) string { return r.formInstr("Form 6251", what) }
	put := func(line string, v int64, e Explain) int64 {
		if write {
			r.put(f, line, v, e)
		}
		return v
	}
	l4 := pre
	exemption := ot.AMTExemption.V.For(st)
	start := ot.AMTPhaseOutStart.V.For(st)
	rate := ot.AMTPhaseOutRate.V
	how4 := "Combine lines 1b through 3."
	if st == taxdata.MFS {
		// IRC 55(d)(2), last sentence: above the point where a separate
		// return's exemption is gone, add the lesser of the add-back rate
		// times the excess or the exemption.
		zero := start + mulFrac(exemption, rate.Den, rate.Num)
		addRate := ot.AMTMFSAddBackRate.V
		if r.y26() && r.in.OtherTaxForms.AMT.MFSAddBack25 {
			addRate = taxdata.NewRate(25, 100)
		}
		if pre > zero {
			add := min64(mul(pre-zero, addRate), exemption)
			l4 = pre + add
			how4 = fmt.Sprintf("Combine lines 1b through 3 (%s), plus %s: married filing separately with income over %s adds %s of the excess, at most %s.", dollarsText(pre), dollarsText(add), dollarsText(zero), pctText(addRate), dollarsText(exemption))
			preIn = append(append([]ExplainInput(nil), preIn...), ExplainInput{Label: "Separate-return addition", Cents: add * 100})
			if write && r.y26() {
				r.note(NoteReview, "f6251", "4", fmt.Sprintf("The separate-return addition to line 4 uses %s of the excess, SerieX's reading of Public Law 119-21; the 2026 Instructions for Form 6251 are not out to confirm it.", pctText(addRate)))
			}
		}
	}
	put("4", l4, ex("Alternative minimum taxable income", how4, iref("Line 4"), preIn...))
	l5 := exemption
	var in5 []ExplainInput
	if l4 > start {
		wref := iref("Exemption Worksheet (line 5)")
		wput := func(line string, v int64, label, formula string, inputs ...ExplainInput) int64 {
			return put("ws.exemption."+line, v, ex(label, formula, wref, inputs...))
		}
		w := func(k string, v int64) ExplainInput { return ln("Worksheet line "+k, "f6251:ws.exemption."+k, v) }
		w1 := wput("1", exemption, "Exemption for the filing status", "The full exemption amount.")
		w2 := wput("2", l4, "Alternative minimum taxable income", "Form 6251 line 4.", ln("Form 6251 line 4", "f6251:4", l4))
		w3 := wput("3", start, "Phase-out start", "Where the exemption starts to shrink.")
		w4 := wput("4", max0(w2-w3), "Income over the phase-out start", "Line 2 less line 3, not below zero.", w("2", w2), w("3", -w3))
		w5 := wput("5", mul(w4, rate), "Reduction", "Line 4 times "+pctText(rate)+".", w("4", w4))
		l5 = wput("6", max0(w1-w5), "Exemption", "Line 1 less line 5, not below zero.", w("1", w1), w("5", -w5))
		in5 = []ExplainInput{w("6", l5)}
	}
	put("5", l5, ex("Exemption", fmt.Sprintf("%s for the filing status, less %s of line 4 over %s.", dollarsText(exemption), pctText(rate), dollarsText(start)), iref("Line 5"), in5...))
	l6 := put("6", max0(l4-l5), ex("Taxable excess", "Line 4 less line 5, not below zero.", ref("6"), ln("Line 4", "f6251:4", l4), ln("Line 5", "f6251:5", -l5)))
	var l7 int64
	part3 := r.qualifiedDivs > 0 || (!r.schedDRequired && r.capGainDist > 0) || (g.lt > 0 && g.net > 0)
	switch {
	case l6 <= 0:
		l7 = 0
	case part3:
		l40 := r.amtPart3(f, l6, g, write)
		l7 = put("7", l40, ex("Tentative minimum tax before the foreign tax credit", "From Part III (line 40): qualified dividends and capital gains keep their 0%, 15% and 20% rates.", ref("7"), ln("Line 40", "f6251:40", l40)))
	default:
		l7 = put("7", r.amtFormula(l6), ex("Tentative minimum tax before the foreign tax credit", r.amtFormulaText(), ref("7"), ln("Line 6", "f6251:6", l6)))
	}
	return amtResult{l4: l4, l5: l5, l6: l6, l7: l7}
}

// amtPart3 runs Part III (lines 12-40) and returns line 40.
func (r *ret) amtPart3(f *Form, l12 int64, g amtGains, write bool) int64 {
	st := r.st
	cg := r.td.CapitalGains
	ref := func(line string) string { return r.fref("Form 6251", "line "+line) }
	put := func(line string, v int64, label, formula string, inputs ...ExplainInput) int64 {
		if write {
			r.put(f, line, v, ex(label, formula, ref(line), inputs...))
		}
		return v
	}
	L := func(k string, v int64) ExplainInput { return ln("Line "+k, "f6251:"+k, v) }
	put("12", l12, "Taxable excess", "The amount from line 6.", ln("Line 6", "f6251:6", l12))

	// AMT versions of the capital gain worksheets, lines 2-4 or 2-13.
	var l13, l15 int64
	wsName := "Qualified Dividends and Capital Gain Tax Worksheet line 4"
	gainNote := ""
	if g.refigured {
		gainNote = ", refigured for the alternative minimum tax"
	}
	var s10 int64
	var in13 []ExplainInput
	if g.sdtw {
		s2, s3, s4 := r.qualifiedDivs, g.f4952g, g.f4952e
		s5 := max0(s3 - s4)
		s6 := max0(s2 - s5)
		s7 := max0(min64(g.lt, g.net))
		s8 := min64(s3, s4)
		s9 := max0(s7 - s8)
		s10 = s6 + s9
		s12 := min64(s9, g.r28+g.u1250)
		l13 = s10 - s12
		wsName = "Schedule D Tax Worksheet line 13"
		in13 = []ExplainInput{{Label: "Schedule D Tax Worksheet line 10" + gainNote, Cents: s10 * 100}, {Label: "Schedule D Tax Worksheet line 12" + gainNote, Cents: -s12 * 100}}
	} else {
		l13 = r.qualifiedDivs + g.ncg
		in13 = []ExplainInput{ln("Qualified dividends (Form 1040 line 3a)", "f1040:3a", r.qualifiedDivs), {Label: "Net capital gain" + gainNote, Cents: g.ncg * 100}}
	}
	put("13", l13, "Qualified dividends and net capital gain", "From the "+wsName+gainNote+".", in13...)
	l14 := put("14", g.u1250, "Unrecaptured section 1250 gain", "Schedule D line 19.", ln("Schedule D line 19", "f1040sd:19", g.u1250))
	if g.sdtw {
		l15 = min64(l13+l14, s10)
		put("15", l15, "Gain taxed at capital gain rates", "The smaller of lines 13 plus 14 or line 10 of the Schedule D Tax Worksheet.",
			L("13", l13), L("14", l14), ExplainInput{Label: "Schedule D Tax Worksheet line 10" + gainNote, Cents: s10 * 100})
	} else {
		l15 = put("15", l13, "Gain taxed at capital gain rates", "The amount from line 13 (no Schedule D Tax Worksheet).", L("13", l13))
	}
	l16 := put("16", min64(l12, l15), "Amount taxed at capital gain rates", "The smaller of line 12 or line 15.", L("12", l12), L("15", l15))
	l17 := put("17", l12-l16, "Taxed at the alternative minimum tax rates", "Line 12 less line 16.", L("12", l12), L("16", -l16))
	l18 := put("18", r.amtFormula(l17), "Tax on line 17", r.amtFormulaText(), L("17", l17))
	l19 := put("19", usd(cg.ZeroRateMax.Value.For(st)), "Top of the 0% band", "The amount for the filing status.")
	reg5, reg21, ref5, ref21 := r.regularCGLines()
	l20 := put("20", reg5, "Ordinary taxable income for the regular tax", "Line 5 of the Qualified Dividends and Capital Gain Tax Worksheet, line 14 of the Schedule D Tax Worksheet, or Form 1040 line 15 when neither was used.",
		ln("Regular tax worksheet amount", ref5, reg5))
	l21 := put("21", max0(l19-l20), "Room in the 0% band", "Line 19 less line 20, not below zero.", L("19", l19), L("20", -l20))
	l22 := put("22", min64(l12, l13), "Qualified dividends and gains within the taxable excess", "The smaller of line 12 or line 13.", L("12", l12), L("13", l13))
	l23 := put("23", min64(l21, l22), "Taxed at 0%", "The smaller of line 21 or line 22.", L("21", l21), L("22", l22))
	l24 := put("24", l22-l23, "Gains above the 0% band", "Line 22 less line 23.", L("22", l22), L("23", -l23))
	l25 := put("25", usd(cg.FifteenRateMax.Value.For(st)), "Top of the 15% band", "The amount for the filing status.")
	l26 := put("26", l21, "Room in the 0% band", "The amount from line 21.", L("21", l21))
	l27 := put("27", reg21, "Ordinary income for the regular tax", "Line 5 of the Qualified Dividends and Capital Gain Tax Worksheet, line 21 of the Schedule D Tax Worksheet, or Form 1040 line 15 when neither was used.",
		ln("Regular tax worksheet amount", ref21, reg21))
	l28 := put("28", l26+l27, "Income below the gains", "Line 26 plus line 27.", L("26", l26), L("27", l27))
	l29 := put("29", max0(l25-l28), "Room in the 15% band", "Line 25 less line 28, not below zero.", L("25", l25), L("28", -l28))
	l30 := put("30", min64(l24, l29), "Taxed at 15%", "The smaller of line 24 or line 29.", L("24", l24), L("29", l29))
	l31 := put("31", mul(l30, cg.Rates.Value.Fifteen), "Tax at 15%", "Line 30 times 15%.", L("30", l30))
	l32 := put("32", l23+l30, "Gains taxed at 0% and 15%", "Line 23 plus line 30.", L("23", l23), L("30", l30))
	var l34, l37 int64
	if l32 != l12 {
		l33 := put("33", l22-l32, "Taxed at 20%", "Line 22 less line 32.", L("22", l22), L("32", -l32))
		l34 = put("34", mul(l33, cg.Rates.Value.Twenty), "Tax at 20%", "Line 33 times 20%.", L("33", l33))
		if l14 != 0 {
			l35 := put("35", l17+l32+l33, "Amounts taxed so far", "Add lines 17, 32 and 33.", L("17", l17), L("32", l32), L("33", l33))
			l36 := put("36", l12-l35, "Taxed at 25%", "Line 12 less line 35.", L("12", l12), L("35", -l35))
			l37 = put("37", mul(l36, cg.Rates.Value.Unrecaptured1250), "Tax at 25%", "Line 36 times 25%.", L("36", l36))
		}
	}
	l38 := put("38", l18+l31+l34+l37, "Total", "Add lines 18, 31, 34 and 37.", L("18", l18), L("31", l31), L("34", l34), L("37", l37))
	l39 := put("39", r.amtFormula(l12), "Tax on line 12 at the alternative minimum tax rates", r.amtFormulaText(), L("12", l12))
	return put("40", min64(l38, l39), "Tentative minimum tax", "The smaller of line 38 or line 39; also on line 7.", L("38", l38), L("39", l39))
}

// regularCGLines returns the regular-tax amounts Part III lines 20 and 27
// take, with the lines they come from: line 5 of the Qualified Dividends and
// Capital Gain Tax Worksheet (both), or lines 14 and 21 of the Schedule D Tax
// Worksheet, or Form 1040 line 15 when neither worksheet was used.
func (r *ret) regularCGLines() (l20, l27 int64, ref20, ref27 string) {
	switch r.taxMethod {
	case MethodQDCG:
		v := r.f1040.Lines["ws.qdcg.5"]
		return v, v, "f1040:ws.qdcg.5", "f1040:ws.qdcg.5"
	case MethodSDTW:
		f, id := r.sd, "f1040sd"
		if !r.schedDRequired {
			f, id = r.f1040, "f1040"
		}
		return f.Lines["ws.sdtw.14"], f.Lines["ws.sdtw.21"], id + ":ws.sdtw.14", id + ":ws.sdtw.21"
	}
	return max0(r.ti), max0(r.ti), "f1040:15", "f1040:15"
}

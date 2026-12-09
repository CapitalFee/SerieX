package calc

import (
	"fmt"
	"strings"
)

func init() { register(SlotOtherTaxes, "f8960", form8960) }

// form8960 figures the net investment income tax: 3.8% of the smaller of net
// investment income or the modified adjusted gross income over the threshold
// for the filing status (IRC 1411). Modified adjusted gross income is the
// adjusted gross income (SerieX has no Form 2555 or controlled foreign
// corporations). Distributions from IRAs and workplace plans, wages,
// unemployment, social security, income from a business the household works
// in and income counted for self-employment tax are not investment income
// (niitBusinessOut). From 2026 the deductions on lines
// 9a-9c are cut by their share of the limit on itemized deductions (the
// draft instructions' Lines 9 and 10 Section 68 Limitation Worksheet).
func form8960(r *ret) error {
	ot := r.otherTax()
	n := r.in.OtherTaxForms.NIIT
	threshold := ot.NIITThreshold.V.For(r.st)
	magi := r.agi
	if magi <= threshold {
		// No tax and no form (Instructions for Form 8960, Who Must File).
		return nil
	}
	f := r.form("f8960")
	ref := func(line string) string { return r.fref("Form 8960", "line "+line) }
	iref := func(what string) string { return r.formInstr("Form 8960", what) }
	amts, types := lineInputs(n.Lines)
	entered := func(line string) (int64, bool) {
		a, ok := amts[line]
		return dollars(a.Cents), ok
	}
	put := func(line string, v int64, e Explain) int64 {
		if v == 0 {
			return 0
		}
		return r.put(f, line, v, e)
	}

	// Part I: investment income.
	l1 := put("1", r.l2b, ex("Taxable interest", "Form 1040 line 2b.", ref("1"), ln("Form 1040 line 2b", "f1040:2b", r.l2b)))
	l2 := put("2", r.l3b, ex("Ordinary dividends", "Form 1040 line 3b.", ref("2"), ln("Form 1040 line 3b", "f1040:3b", r.l3b)))
	var annuity int64
	var annIn []ExplainInput
	for _, d := range r.in.Retirement {
		// Payments from an annuity bought outside a retirement plan (code D).
		if classifyPayout(d) != payoutPlan || !hasCode(d.Codes, "D") {
			continue
		}
		taxable := d.Taxable.Cents
		if d.TaxableNotDetermined && taxable == 0 {
			taxable = d.Gross.Cents
		}
		taxable = max0(taxable - rolledOver(d))
		annuity += taxable
		annIn = append(annIn, in("1099-R box 2a (code D), "+d.Payer, Amount{Cents: taxable, Src: d.Taxable.Src}))
	}
	l3 := put("3", dollars(annuity), ex("Annuities", "Taxable part of payments from annuities bought outside a retirement plan (Form 1099-R code D); IRA and plan payouts are not investment income.", iref("Line 3"), annIn...))

	l4a := r.s1v["3"] + r.s1v["5"] + r.s1v["6"]
	put("4a", l4a, ex("Rental real estate, royalties, partnerships, S corporations, trusts, trades or businesses", "Schedule 1 lines 3, 5 and 6.", ref("4a"),
		ln("Schedule 1 line 3", "f1040s1:3", r.s1v["3"]), ln("Schedule 1 line 5", "f1040s1:5", r.s1v["5"]), ln("Schedule 1 line 6", "f1040s1:6", r.s1v["6"])))
	l4b, own4b := entered("4b")
	how4b, in4b := "Amount figured for the household and entered.", []ExplainInput{in(niitEnteredLines["4b"], amts["4b"])}
	if !own4b {
		l4b, how4b, in4b = r.niitBusinessOut()
	}
	put("4b", l4b, ex("Adjustment for business income or loss that is not investment income", how4b, iref("Line 4b"), in4b...))
	l4c := put("4c", l4a+l4b, ex("Business and rental income that is investment income", "Combine lines 4a and 4b.", ref("4c"), ln("Line 4a", "f8960:4a", l4a), ln("Line 4b", "f8960:4b", l4b)))

	l5a := put("5a", r.l7a+r.s1v["4"], ex("Net gain or loss from disposition of property", "Form 1040 line 7a plus Schedule 1 line 4.", ref("5a"),
		ln("Form 1040 line 7a", "f1040:7a", r.l7a), ln("Schedule 1 line 4", "f1040s1:4", r.s1v["4"])))
	l5b, own5b := entered("5b")
	if r.s1v["4"] != 0 && !own5b {
		r.note(NoteReview, "f8960", "5b", fmt.Sprintf("The %s on Schedule 1 line 4 (Form 4797) counts as investment income. If the property was used in a business the household works in, enter the adjustment for Form 8960 line 5b.", dollarsText(r.s1v["4"])))
	}
	put("5b", l5b, ex("Net gain or loss from property not subject to the tax", "Amount figured for the household and entered (for example property used in a business the household works in).", iref("Line 5b"), in(niitEnteredLines["5b"], amts["5b"])))
	l5c, _ := entered("5c")
	put("5c", l5c, ex("Adjustment from partnership interests and S corporation stock", "Amount figured for the household and entered.", iref("Line 5c"), in(niitEnteredLines["5c"], amts["5c"])))
	l5d := put("5d", l5a+l5b+l5c, ex("Gains and losses that are investment income", "Combine lines 5a through 5c.", ref("5d"), ln("Line 5a", "f8960:5a", l5a), ln("Line 5b", "f8960:5b", l5b), ln("Line 5c", "f8960:5c", l5c)))
	l6, _ := entered("6")
	put("6", l6, ex("Adjustments for certain foreign corporations", "Amount figured for the household and entered.", iref("Line 6"), in(niitEnteredLines["6"], amts["6"])))
	l7, _ := entered("7")
	put("7", l7, ex("Other modifications to investment income", "Amount figured for the household and entered.", iref("Line 7"), in(niitEnteredLines["7"], amts["7"])))
	r.text(f, "7.type", types["7"])
	l8 := l1 + l2 + l3 + l4c + l5d + l6 + l7
	r.put(f, "8", l8, ex("Total investment income", "Combine lines 1, 2, 3, 4c, 5d, 6 and 7.", ref("8"),
		ln("Line 1", "f8960:1", l1), ln("Line 2", "f8960:2", l2), ln("Line 3", "f8960:3", l3), ln("Line 4c", "f8960:4c", l4c), ln("Line 5d", "f8960:5d", l5d), ln("Line 6", "f8960:6", l6), ln("Line 7", "f8960:7", l7)))

	// Part II: deductions, only those allowed in figuring taxable income.
	var l9a, l9b int64
	l9c, _ := entered("9c")
	if r.itemizing {
		l9a = r.sa.Lines["9"]
		if n.OwnStateTaxShare {
			l9b = dollars(n.StateTaxShare.Cents)
		} else {
			l9b = r.niitStateTaxShare(l8)
		}
	} else {
		if n.OwnStateTaxShare && n.StateTaxShare.Cents != 0 {
			r.note(NoteAssumption, "f8960", "9b", "State and local income taxes can lower investment income only when they are deducted on Schedule A; this return takes the standard deduction, so line 9b is zero.")
		}
		if l9c != 0 && r.y26() {
			r.note(NoteAssumption, "f8960", "9c", "Line 9c holds itemized deductions; this return takes the standard deduction, so line 9c is zero.")
			l9c = 0
		}
	}
	l10, _ := entered("10")
	in10 := []ExplainInput{in(niitEnteredLines["10"], amts["10"])}
	how9b := "State and local income taxes deducted on Schedule A (their share of line 5e after the state and local tax limit), times investment income over adjusted gross income (line 8 / Form 1040 line 11b), a reasonable method the instructions allow."
	var in9b []ExplainInput
	if n.OwnStateTaxShare {
		how9b = "The household's own reasonable allocation of state, local and foreign income taxes to investment income."
		in9b = append(in9b, in("Taxes allocated by the household", n.StateTaxShare))
	} else {
		in9b = append(in9b, ln("Schedule A line 5e", "f1040sa:5e", r.sa.Lines["5e"]), ln("Line 8", "f8960:8", l8), ln("Form 1040 line 11b", "f1040:11b", r.agi))
	}
	if r.y26() && r.itemizing && r.sa.Lines["ws.itemized.8"] > 0 && l9a+l9b+l9c > 0 {
		var cut68 int64
		l9a, l9b, l9c, cut68 = r.niitSection68(f, l9a, l9b, l9c, ex("", how9b, "", in9b...))
		if _, cut := f.Lines["ws.niit68.13"]; cut {
			// The worksheet replaces lines 9a to 9c: the reduced taxes go on
			// line 9b, the other reduced deductions on line 10.
			how9b = "The taxes allocable to investment income (Section 68 Limitation Worksheet line 4) less their share of the 2026 limit on itemized deductions: worksheet line 13."
			in9b = []ExplainInput{ln("Section 68 Limitation Worksheet line 13", "f8960:ws.niit68.13", l9b)}
			l10 += cut68
			in10 = append(in10, ln("Section 68 Limitation Worksheet line 14 (the other investment deductions after the limit)", "f8960:ws.niit68.14", cut68))
		}
	}
	put("9a", l9a, ex("Investment interest expenses", "The investment interest deducted on Schedule A line 9.", iref("Line 9a"), ln("Schedule A line 9", "f1040sa:9", r.sa.Lines["9"])))
	put("9b", l9b, ex("State, local and foreign income tax", how9b, iref("Line 9b"), in9b...))
	put("9c", l9c, ex("Miscellaneous investment expenses", "Amount entered (from 2026, real estate taxes on land held for investment).", iref("Line 9c"), in(niitEnteredLines["9c"], amts["9c"])))
	l9d := put("9d", l9a+l9b+l9c, ex("Investment deductions", "Add lines 9a, 9b and 9c.", ref("9d"), ln("Line 9a", "f8960:9a", l9a), ln("Line 9b", "f8960:9b", l9b), ln("Line 9c", "f8960:9c", l9c)))
	put("10", l10, ex("Additional modifications", "Amounts entered, plus (from 2026) the deductions the Section 68 Limitation Worksheet moves here.", iref("Line 10"), in10...))
	l11 := put("11", l9d+l10, ex("Total deductions and modifications", "Add lines 9d and 10.", ref("11"), ln("Line 9d", "f8960:9d", l9d), ln("Line 10", "f8960:10", l10)))
	l12 := r.put(f, "12", max0(l8-l11), ex("Net investment income", "Line 8 less line 11, not below zero.", ref("12"), ln("Line 8", "f8960:8", l8), ln("Line 11", "f8960:11", -l11)))

	// Part III: tax.
	r.put(f, "13", magi, ex("Modified adjusted gross income", "Form 1040 line 11b (SerieX has no foreign earned income exclusion or foreign corporation adjustments).", iref("Line 13"), ln("Form 1040 line 11b", "f1040:11b", magi)))
	r.put(f, "14", threshold, ex("Threshold", fmt.Sprintf("%s for the filing status ($250,000 joint or qualifying surviving spouse, $125,000 separate, $200,000 single or head of household; not indexed).", dollarsText(threshold)), ref("14")))
	l15 := r.put(f, "15", max0(magi-threshold), ex("Income over the threshold", "Line 13 less line 14, not below zero.", ref("15"), ln("Line 13", "f8960:13", magi), ln("Line 14", "f8960:14", -threshold)))
	l16 := r.put(f, "16", min64(l12, l15), ex("Amount taxed", "The smaller of line 12 or line 15.", ref("16"), ln("Line 12", "f8960:12", l12), ln("Line 15", "f8960:15", l15)))
	tax := r.put(f, "17", mul(l16, ot.NIITRate.V), ex("Net investment income tax", "Line 16 times "+pctText(ot.NIITRate.V)+".", ref("17"), ln("Line 16", "f8960:16", l16)))

	r.attach(f)
	r.niit = tax
	return nil
}

// niitBusinessOut is SerieX's default for Form 8960 line 4b: the Schedule C
// and Schedule F income or loss that is not investment income, as a negative
// amount (a loss is added back), with the formula in words and the inputs
// (Instructions for Form 8960, Line 4b and "Special Rule for Self-employed
// Individuals"). Taken out are a business the owner materially participates
// in (Schedule C line G yes, or not answered), which is not a passive
// activity; statutory employee pay, which is pay for work as an employee;
// and a passive business (line G no) whose income counts in self-employment
// income that the 2.9% Medicare part of self-employment tax applies to (IRC
// 1411(c)(6)). A passive business stays investment income only when its
// owner owes no self-employment tax on it (net earnings under $400). Farm
// income (Schedule 1 line 6, entered as figured) is treated as from a farm
// the household works in.
func (r *ret) niitBusinessOut() (int64, string, []ExplainInput) {
	var out int64
	var ins []ExplainInput
	var kept []string
	if r.se == nil {
		// No Schedule C details (the module was replaced): all of line 3.
		if v := r.s1v["3"]; v != 0 {
			out += v
			ins = append(ins, ln("Schedule 1 line 3", "f1040s1:3", v))
		}
	} else {
		for _, b := range r.se.businesses {
			passive := !b.in.Statutory && b.in.MateriallyParticipated != nil && !*b.in.MateriallyParticipated
			if passive && !r.seTaxedBusinesses(b.owner) {
				kept = append(kept, b.label())
				continue
			}
			label := "Schedule C line 31, " + b.label()
			switch {
			case b.in.Statutory:
				label += " (statutory employee pay)"
			case passive:
				label += " (passive, but counted in self-employment income)"
			}
			out += b.profit
			ins = append(ins, ln(label, seLineRef(b.form, "31"), b.profit))
		}
	}
	if v := r.s1v["6"]; v != 0 {
		out += v
		ins = append(ins, ln("Schedule 1 line 6 (farm income or loss)", "f1040s1:6", v))
	}
	how := "Takes out the Schedule C and Schedule F income or loss that is not investment income (a loss is added back): a business the household materially participates in (Schedule C line G yes, or not answered), statutory employee pay, and business income counted in self-employment income, which the 2.9% Medicare part of self-employment tax applies to (IRC 1411(c)(6))."
	if len(kept) > 0 {
		names := strings.Join(kept, ", ")
		how += " Left in investment income: " + names + " (passive, with no self-employment tax on it)."
		r.note(NoteAssumption, "f8960", "4b", fmt.Sprintf("Schedule C line G says no one in the household materially participates in %s, and no self-employment tax applies to its income, so its income or loss stays in investment income on Form 8960.", names))
	}
	return -out, how, ins
}

// seTaxedBusinesses reports whether a person's Schedule C income counts in
// self-employment income that self-employment tax applies to: the person's
// Schedule SE is filed and its line 4c is above zero.
func (r *ret) seTaxedBusinesses(o Owner) bool {
	if r.se == nil {
		return false
	}
	for _, p := range r.se.people {
		if p.owner == o && p.filed && p.form != nil && p.form.Lines["4c"] > 0 {
			return true
		}
	}
	return false
}

// niitStateTaxShare is SerieX's default for Form 8960 line 9b: the state and
// local income taxes deducted on Schedule A (their share of line 5e after the
// state and local tax limit; sales taxes never count) times investment
// income over adjusted gross income, the ratio rounded to three decimals.
func (r *ret) niitStateTaxShare(l8 int64) int64 {
	if r.in.Itemized.UseSalesTax || l8 <= 0 || r.agi <= 0 {
		return 0
	}
	sa := r.sa.Lines
	l5a, l5d, l5e := sa["5a"], sa["5d"], sa["5e"]
	if l5a <= 0 || l5d <= 0 {
		return 0
	}
	income := mulFrac(l5e, l5a, l5d)
	return mulFrac(income, ratio3(l8, r.agi), 1000)
}

// niitSection68 runs the 2026 draft Lines 9 and 10 Section 68 Limitation
// Worksheet (Instructions for Form 8960, PDF p. 21) with the factor the
// return uses for Schedule A (the law's 2/37, or 5.4% with the input switch),
// so both cuts agree. how9b explains line 9b before the limit (worksheet line
// 4). It returns lines 9a, 9b and 9c after the worksheet and the amount that
// goes on line 10: the worksheet puts the reduced taxes on line 9 and the
// other reduced deductions on line 10.
func (r *ret) niitSection68(f *Form, l9a, l9b, l9c int64, how9b Explain) (a, b, c, to10 int64) {
	td := r.td.Itemized
	wref := r.formInstr("Form 8960", "Lines 9 and 10 Section 68 Limitation Worksheet")
	put := func(line string, v int64, label, formula string, inputs ...ExplainInput) int64 {
		return r.put(f, "ws.niit68."+line, v, ex(label, formula, wref, inputs...))
	}
	w := func(line string, v int64) ExplainInput { return ln("Worksheet line "+line, "f8960:ws.niit68."+line, v) }
	sa := r.sa.Lines
	w1 := put("1", r.ti+r.l12e, "Taxable income plus itemized deductions", "Form 1040 line 15 plus the itemized deductions allowed (Schedule A).", ln("Form 1040 line 15", "f1040:15", r.ti), ln("Itemized deductions", "f1040:12e", r.l12e))
	w2 := put("2", usd(td.OverallLimitStart.Value.For(r.st)), "Start of the 37% bracket", "The amount for the filing status.")
	w3 := put("3", max0(w1-w2), "Income in the 37% bracket", "Line 1 less line 2, not below zero.", w("1", w1), w("2", -w2))
	if w3 == 0 {
		return l9a, l9b, l9c, 0
	}
	w4 := put("4", l9b, "Taxes allocable to investment income", "Line 9b before the limit: "+how9b.Formula, how9b.Inputs...)
	amts, _ := lineInputs(r.in.OtherTaxForms.NIIT.Lines)
	w5 := put("5e", l9a+l9c, "Other deductions allocable to investment income", "Lines 9a and 9c before the limit.", ln("Schedule A line 9 (investment interest)", "f1040sa:9", l9a), in(niitEnteredLines["9c"], amts["9c"]))
	w6 := put("6", w4+w5, "Deductions allocable to investment income", "Add lines 4 and 5e.", w("4", w4), w("5e", w5))
	w7 := put("7", sa["ws.itemized.1"], "Itemized deductions before the limit", "Schedule A before the 2026 limit.", ln("Itemized Deductions Worksheet line 1", "f1040sa:ws.itemized.1", sa["ws.itemized.1"]))
	w8 := put("8", min64(w3, w7), "Amount the limit applies to", "The smaller of line 3 or line 7.", w("3", w3), w("7", w7))
	factor, how := td.OverallLimitFactor.Value, "Line 8 times 2/37, the factor in the law (the draft worksheet prints 5.4%), as on Schedule A."
	if r.in.ItemizedLimitWorksheetFactor {
		factor, how = td.OverallLimitWorksheetFactor.Value, "Line 8 times 5.4%, as the draft worksheet prints and as on Schedule A."
	}
	w9 := put("9", mul(w8, factor), "Total reduction of itemized deductions", how, w("8", w8))
	ratio := int64(0)
	if w7 > 0 {
		ratio = ratio3(w6, w7)
	}
	put("10", ratio, "Investment share of itemized deductions, in thousandths", "Line 6 divided by line 7, rounded to three decimals (1.000 at most), written in thousandths.", w("6", w6), w("7", w7))
	w11 := put("11", mulFrac(w9, ratio, 1000), "Reduction allocable to investment deductions", "Line 9 times line 10.", w("9", w9))
	w12 := put("12", max0(w6-w11), "Investment deductions after the limit", "Line 6 less line 11.", w("6", w6), w("11", -w11))
	w13 := w12
	if w6 > 0 {
		w13 = mulFrac(w12, w4, w6)
	}
	w13 = put("13", w13, "Taxes after the limit (to line 9b)", "The part of line 12 that is taxes: line 12 times line 4 over line 6.", w("12", w12), w("4", w4), w("6", w6))
	w14 := put("14", w12-w13, "Other deductions after the limit (to line 10)", "Line 12 less line 13.", w("12", w12), w("13", -w13))
	put("15", w13+w14, "Check", "Add lines 13 and 14; equals line 12.", w("13", w13), w("14", w14))
	r.note(NoteLimit, "f8960", "9b", fmt.Sprintf("From 2026 the limit on itemized deductions also cuts the deductions that lower investment income, by %s; the draft worksheet sends the reduced taxes to line 9b and the other reduced deductions to line 10.", dollarsText(w11)))
	return 0, w13, 0, w14
}

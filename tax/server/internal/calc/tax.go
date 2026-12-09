package calc

import (
	"fmt"

	"seriextax/internal/taxdata"
)

// Tax methods for line 16 (Summary.TaxMethod).
const (
	MethodNone      = "no tax"
	MethodTable     = "Tax Table"
	MethodWorksheet = "Tax Computation Worksheet"
	MethodQDCG      = "Qualified Dividends and Capital Gain Tax Worksheet"
	MethodSDTW      = "Schedule D Tax Worksheet"
)

// exactTax is the rate-schedule tax on x cents, in hundredths of a cent, so
// no rounding happens before the caller rounds the line (bracket rates are
// whole percents; the loader checks that).
func exactTax(rows []taxdata.Bracket, xCents int64) int64 {
	if xCents <= 0 {
		return 0
	}
	i := 0
	for j := range rows {
		if int64(rows[j].Over) < xCents {
			i = j
		}
	}
	row := rows[i]
	pct := row.Rate.Num * (100 / row.Rate.Den)
	return int64(row.BaseTax)*100 + (xCents-int64(row.Over))*pct
}

// roundHundredths rounds hundredths of a cent to whole dollars, half up.
func roundHundredths(h int64) int64 { return (h + 5000) / 10000 }

// taxTableRow returns the Tax Table row (at least lo, less than hi) for a
// taxable income under the cutoff: $5 and $10 rows at the bottom, $25 rows to
// $3,000, then $50 rows (2025 Instructions for Form 1040, pp. 68-79).
func taxTableRow(ti int64) (lo, hi int64) {
	switch {
	case ti < 5:
		return 0, 5
	case ti < 15:
		return 5, 15
	case ti < 25:
		return 15, 25
	case ti < 3000:
		lo = ti / 25 * 25
		return lo, lo + 25
	}
	lo = ti / 50 * 50
	return lo, lo + 50
}

// RegularTax is the tax on taxable income at ordinary rates the way the
// return figures it: the Tax Table below the cutoff (the exact tax at the
// row's midpoint, rounded to the dollar) and the Tax Computation Worksheet
// (the rate schedule, rounded) at or above it.
func RegularTax(y *taxdata.Year, status string, ti int64) int64 {
	if ti <= 0 {
		return 0
	}
	rows := y.Ordinary.Brackets.Value.For(status)
	if ti < usd(y.Ordinary.TaxTableCutoff.Value) {
		lo, hi := taxTableRow(ti)
		return roundHundredths(exactTax(rows, (lo+hi)*50))
	}
	return roundHundredths(exactTax(rows, ti*100))
}

func (r *ret) regTax(ti int64) int64 { return RegularTax(r.td, r.st, ti) }

func (r *ret) regMethod(ti int64) string {
	switch {
	case ti <= 0:
		return MethodNone
	case ti < usd(r.td.Ordinary.TaxTableCutoff.Value):
		return MethodTable
	}
	return MethodWorksheet
}

// tax fills line 16 with the method the instructions require (2025
// Instructions for Form 1040, line 16, p. 36).
func (r *ret) tax() {
	f := r.f1040
	ti := r.ti
	cg := r.in.CapitalGains
	ref := r.fref("Form 1040", "line 16")
	useSDTW := r.schedDRequired && ((r.sdLine18 > 0 || r.sdLine19 > 0) && r.sdLine15 > 0 && r.sdLine16 > 0) || cg.Form4952
	useQDCG := r.qualifiedDivs > 0 || (!r.schedDRequired && r.capGainDist > 0) || (r.schedDRequired && r.sdLine15 > 0 && r.sdLine16 > 0)
	switch {
	case ti <= 0:
		r.taxMethod = MethodNone
		r.l16 = 0
	case useSDTW:
		r.taxMethod = MethodSDTW
		r.l16 = r.scheduleDTaxWorksheet()
	case useQDCG:
		r.taxMethod = MethodQDCG
		r.l16 = r.qdcgWorksheet()
	default:
		r.taxMethod = r.regMethod(ti)
		r.l16 = r.regTax(ti)
	}
	how := map[string]string{
		MethodNone:      "Taxable income is zero.",
		MethodTable:     "From the Tax Table: the tax at the middle of the taxable income row, rounded to the dollar.",
		MethodWorksheet: "From the Tax Computation Worksheet: taxable income times the bracket rate, less the subtraction amount, rounded.",
		MethodQDCG:      "From the Qualified Dividends and Capital Gain Tax Worksheet (line 25): qualified dividends and net capital gain are taxed at 0%, 15% or 20%.",
		MethodSDTW:      "From the Schedule D Tax Worksheet (line 47): capital gains taxed at 0/15/20% and at up to 25% and 28%.",
	}[r.taxMethod]
	r.put(f, "16", r.l16, ex("Tax", how, ref, ln("Taxable income (line 15)", "f1040:15", ti)))
	if r.taxMethod == MethodTable || r.taxMethod == MethodWorksheet {
		r.put(f, "ws.tax.regular", r.l16, ex("Tax on taxable income", how, r.taxRef()))
	}
}

func (r *ret) taxRef() string {
	if r.year == 2025 {
		return "2025 Instructions for Form 1040, Tax Table (pp. 68-79) and Tax Computation Worksheet (p. 80)"
	}
	if r.year == 2026 {
		return "2026 Publication 1040 (IRS draft), Tax Table and Tax Computation Worksheet"
	}
	return fmt.Sprintf("%d planning: the 2026 Tax Table method with estimated %d brackets", r.year, r.year)
}

// qdcgWorksheet runs the Qualified Dividends and Capital Gain Tax Worksheet
// (2025 Instructions for Form 1040, p. 38) and returns line 25.
func (r *ret) qdcgWorksheet() int64 {
	f := r.f1040
	cg := r.td.CapitalGains
	st := r.st
	wref := r.iref("Instructions for Form 1040, Qualified Dividends and Capital Gain Tax Worksheet (p. 38)")
	put := func(line string, v int64, label, formula string, inputs ...ExplainInput) int64 {
		return r.put(f, "ws.qdcg."+line, v, ex(label, formula, wref, inputs...))
	}
	l1 := put("1", r.ti, "Taxable income", "Form 1040 line 15.", ln("Line 15", "f1040:15", r.ti))
	l2 := put("2", r.qualifiedDivs, "Qualified dividends", "Form 1040 line 3a.", ln("Line 3a", "f1040:3a", r.qualifiedDivs))
	l3 := put("3", max0(r.netCapitalGain), "Net capital gain", "With Schedule D, the smaller of lines 15 and 16 (0 if either is a loss); without it, line 7a.")
	l4 := put("4", l2+l3, "Income taxed at capital gain rates", "Add lines 2 and 3.")
	l5 := put("5", max0(l1-l4), "Ordinary income", "Line 1 less line 4, not below zero.")
	l6 := put("6", usd(cg.ZeroRateMax.Value.For(st)), "Top of the 0% band", "The amount for the filing status.")
	l7 := put("7", min64(l1, l6), "Smaller of line 1 or line 6", "")
	l8 := put("8", min64(l5, l7), "Smaller of line 5 or line 7", "")
	l9 := put("9", l7-l8, "Taxed at 0%", "Line 7 less line 8.")
	l10 := put("10", min64(l1, l4), "Smaller of line 1 or line 4", "")
	l11 := put("11", l9, "Amount from line 9", "")
	l12 := put("12", l10-l11, "Line 10 less line 11", "")
	l13 := put("13", usd(cg.FifteenRateMax.Value.For(st)), "Top of the 15% band", "The amount for the filing status.")
	l14 := put("14", min64(l1, l13), "Smaller of line 1 or line 13", "")
	l15 := put("15", l5+l9, "Line 5 plus line 9", "")
	l16 := put("16", max0(l14-l15), "Line 14 less line 15, not below zero", "")
	l17 := put("17", min64(l12, l16), "Taxed at 15%", "The smaller of line 12 or line 16.")
	l18 := put("18", mul(l17, cg.Rates.Value.Fifteen), "Tax at 15%", "Line 17 times 15%.")
	l19 := put("19", l9+l17, "Line 9 plus line 17", "")
	l20 := put("20", l10-l19, "Taxed at 20%", "Line 10 less line 19.")
	l21 := put("21", mul(l20, cg.Rates.Value.Twenty), "Tax at 20%", "Line 20 times 20%.")
	l22 := put("22", r.regTax(l5), "Tax on line 5", "Tax Table or Tax Computation Worksheet on the ordinary income.")
	l23 := put("23", l18+l21+l22, "Total", "Add lines 18, 21 and 22.")
	l24 := put("24", r.regTax(l1), "Tax on all taxable income at ordinary rates", "Tax Table or Tax Computation Worksheet on line 1.")
	return put("25", min64(l23, l24), "Tax", "The smaller of line 23 or line 24.")
}

// scheduleDTaxWorksheet runs the Schedule D Tax Worksheet (2025 Instructions
// for Schedule D, pp. 15-16) and returns line 47.
func (r *ret) scheduleDTaxWorksheet() int64 {
	f := r.sd
	if !r.schedDRequired {
		f = r.f1040
	}
	cg := r.td.CapitalGains
	st := r.st
	wref := r.iref("Instructions for Schedule D, Schedule D Tax Worksheet (pp. 15-16)")
	put := func(line string, v int64, label, formula string) int64 {
		return r.put(f, "ws.sdtw."+line, v, ex(label, formula, wref))
	}
	in4952 := r.in.CapitalGains
	l1 := put("1", r.ti, "Taxable income", "Form 1040 line 15.")
	l2 := put("2", r.qualifiedDivs, "Qualified dividends", "Form 1040 line 3a.")
	l3 := put("3", dollars(in4952.Form4952Line4g.Cents), "Form 4952 line 4g", "Qualified dividends and capital gain elected as investment income.")
	l4 := put("4", dollars(in4952.Form4952Line4e.Cents), "Form 4952 line 4e", "Net capital gain from investment property.")
	l5 := put("5", max0(l3-l4), "Line 3 less line 4, not below zero", "")
	l6 := put("6", max0(l2-l5), "Line 2 less line 5, not below zero", "")
	l7 := put("7", max0(min64(r.sdLine15, r.sdLine16)), "Smaller of Schedule D line 15 or 16", "")
	l8 := put("8", min64(l3, l4), "Smaller of line 3 or line 4", "")
	l9 := put("9", max0(l7-l8), "Line 7 less line 8, not below zero", "")
	l10 := put("10", l6+l9, "Line 6 plus line 9", "")
	l11 := put("11", r.sdLine18+r.sdLine19, "Schedule D lines 18 and 19", "28% rate gain plus unrecaptured section 1250 gain.")
	l12 := put("12", min64(l9, l11), "Smaller of line 9 or line 11", "")
	l13 := put("13", l10-l12, "Gain taxed at 0/15/20%", "Line 10 less line 12.")
	l14 := put("14", max0(l1-l13), "Line 1 less line 13, not below zero", "")
	l15 := put("15", usd(cg.ZeroRateMax.Value.For(st)), "Top of the 0% band", "The amount for the filing status.")
	l16 := put("16", min64(l1, l15), "Smaller of line 1 or line 15", "")
	l17 := put("17", min64(l14, l16), "Smaller of line 14 or line 16", "")
	l18 := put("18", max0(l1-l10), "Line 1 less line 10, not below zero", "")
	l19 := put("19", min64(l1, usd(cg.SDTWLine19.Value.For(st))), "Smaller of line 1 or the top of the 24% bracket", "")
	l20 := put("20", min64(l14, l19), "Smaller of line 14 or line 19", "")
	l21 := put("21", max64(l18, l20), "Taxed at ordinary rates", "The larger of line 18 or line 20.")
	l22 := put("22", l16-l17, "Taxed at 0%", "Line 16 less line 17.")
	var l31, l34, l40, l43 int64
	if l1 != l16 {
		l23 := put("23", min64(l1, l13), "Smaller of line 1 or line 13", "")
		l24 := put("24", l22, "Amount from line 22", "")
		l25 := put("25", max0(l23-l24), "Line 23 less line 24, not below zero", "")
		l26 := put("26", usd(cg.FifteenRateMax.Value.For(st)), "Top of the 15% band", "The amount for the filing status.")
		l27 := put("27", min64(l1, l26), "Smaller of line 1 or line 26", "")
		l28 := put("28", l21+l22, "Line 21 plus line 22", "")
		l29 := put("29", max0(l27-l28), "Line 27 less line 28, not below zero", "")
		l30 := put("30", min64(l25, l29), "Taxed at 15%", "The smaller of line 25 or line 29.")
		l31 = put("31", mul(l30, cg.Rates.Value.Fifteen), "Tax at 15%", "Line 30 times 15%.")
		l32 := put("32", l24+l30, "Line 24 plus line 30", "")
		if l1 != l32 {
			l33 := put("33", l23-l32, "Taxed at 20%", "Line 23 less line 32.")
			l34 = put("34", mul(l33, cg.Rates.Value.Twenty), "Tax at 20%", "Line 33 times 20%.")
			var l39 int64
			if r.sdLine19 > 0 {
				l35 := put("35", min64(l9, r.sdLine19), "Smaller of line 9 or Schedule D line 19", "")
				l36 := put("36", l10+l21, "Line 10 plus line 21", "")
				l37 := put("37", l1, "Amount from line 1", "")
				l38 := put("38", max0(l36-l37), "Line 36 less line 37, not below zero", "")
				l39 = put("39", max0(l35-l38), "Taxed at 25%", "Line 35 less line 38, not below zero.")
				l40 = put("40", mul(l39, cg.Rates.Value.Unrecaptured1250), "Tax at 25%", "Line 39 times 25%.")
			}
			if r.sdLine18 > 0 {
				l41 := put("41", l21+l22+l30+l33+l39, "Lines 21, 22, 30, 33 and 39", "")
				l42 := put("42", l1-l41, "Taxed at 28%", "Line 1 less line 41.")
				l43 = put("43", mul(l42, cg.Rates.Value.Collectibles), "Tax at 28%", "Line 42 times 28%.")
			}
		}
	}
	l44 := put("44", r.regTax(l21), "Tax on line 21", "Tax Table or Tax Computation Worksheet on the ordinary income.")
	l45 := put("45", l31+l34+l40+l43+l44, "Total", "Add lines 31, 34, 40, 43 and 44.")
	l46 := put("46", r.regTax(l1), "Tax on all taxable income at ordinary rates", "Tax Table or Tax Computation Worksheet on line 1.")
	return put("47", min64(l45, l46), "Tax", "The smaller of line 45 or line 46.")
}

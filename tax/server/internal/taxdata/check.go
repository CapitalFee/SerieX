package taxdata

import (
	"errors"
	"fmt"
	"strings"
)

// check verifies the relations the law fixes between values, so a mistyped
// amount fails at start-up instead of producing a wrong return.
func check(y *Year) error {
	var errs []string
	fail := func(format string, a ...any) { errs = append(errs, fmt.Sprintf(format, a...)) }

	br := y.Ordinary.Brackets.Value
	for _, st := range Statuses {
		rows := br.For(st)
		if err := checkBrackets(rows); err != nil {
			fail("ordinary.brackets.%s: %v", st, err)
		}
	}
	if !sameBrackets(br.QSS, br.MFJ) {
		fail("ordinary.brackets: qss must use the mfj schedule (IRC 1(j)(2)(A))")
	}
	if y.Ordinary.TaxTableCutoff.Value <= 0 {
		fail("ordinary.taxTableCutoff must be positive")
	}

	b := y.Standard.Basic.Value
	if b.MFJ != 2*b.Single || b.QSS != b.MFJ || b.MFS != b.Single {
		fail("standard.basic: mfj and qss must be twice single and mfs equal to single (IRC 63(c)(2))")
	}
	a := y.Standard.Additional.Value
	if a.HOH != a.Single || a.MFS != a.MFJ || a.QSS != a.MFJ || a.Single <= a.MFJ {
		fail("standard.additional: single and hoh share the unmarried amount; mfj, mfs and qss the married amount (IRC 63(f))")
	}

	cg := y.CapitalGains
	for _, st := range Statuses {
		if cg.ZeroRateMax.Value.For(st) >= cg.FifteenRateMax.Value.For(st) {
			fail("capitalGains: the 0%% band must end below the 15%% band for %s", st)
		}
		top24, ok := bracketEnd(br.For(st), NewRate(24, 100))
		if !ok || top24 != cg.SDTWLine19.Value.For(st) {
			fail("capitalGains.sdtwLine19.%s must equal the top of the 24%% bracket (%s)", st, top24)
		}
	}
	if cg.ZeroRateMax.Value.QSS != cg.ZeroRateMax.Value.MFJ || cg.FifteenRateMax.Value.QSS != cg.FifteenRateMax.Value.MFJ {
		fail("capitalGains: qss uses the mfj breakpoints")
	}

	for name, p := range map[string]PhaseStep{
		"schedule1A.tipsPhaseOut":     y.Schedule1A.TipsPhaseOut.Value,
		"schedule1A.overtimePhaseOut": y.Schedule1A.OvertimePhaseOut.Value,
		"schedule1A.carLoanPhaseOut":  y.Schedule1A.CarLoanPhaseOut.Value,
		"childCredit.phaseOut":        y.ChildCredit.PhaseOut.Value,
	} {
		if p.Step <= 0 || p.PerStep <= 0 || (p.Round != "up" && p.Round != "down") {
			fail("%s: step and perStep must be positive and round must be up or down", name)
		}
	}

	it := y.Itemized
	if it.OverallLimitApplies.Value {
		for _, st := range Statuses {
			start, ok := bracketStart(br.For(st), NewRate(37, 100))
			if !ok || start != it.OverallLimitStart.Value.For(st) {
				fail("itemized.overallLimitStart.%s must equal the start of the 37%% bracket (%s)", st, start)
			}
		}
		if it.OverallLimitFactor.Value != NewRate(2, 37) || it.OverallLimitWorksheetFactor.Value.IsZero() {
			fail("itemized: the overall limit factor of the law is 2/37 (IRC 68(a)) and the worksheet factor must be set")
		}
	}
	mi := it.MortgageInsurance.Value
	if mi.Deductible && (mi.Step.Other <= 0 || mi.Step.MFS <= 0 || mi.RatePerStep.IsZero()) {
		fail("itemized.mortgageInsurance: a deductible year needs its phase-out step and rate")
	}

	ira := y.Adjustments.IRAPhaseOut.Value
	for name, r := range map[string]PhaseRange{"coveredSingle": ira.CoveredSingle, "coveredJoint": ira.CoveredJoint, "spouseCovered": ira.SpouseCovered, "mfs": ira.MFS} {
		if r.Width <= 0 {
			fail("adjustments.iraPhaseOut.%s: width must be positive", name)
		}
	}
	sl := y.Adjustments.StudentLoanPhaseOut.Value
	if sl.Single.Width <= 0 || sl.Joint.Width <= 0 {
		fail("adjustments.studentLoanPhaseOut: widths must be positive")
	}

	if y.ChildCredit.AgeLimit.Value <= 0 || y.ChildCredit.AltMinimumChildren.Value <= 0 {
		fail("childCredit: ageLimit and altMinimumChildren must be positive")
	}
	if len(errs) > 0 {
		return errors.New(strings.Join(errs, "; "))
	}
	return nil
}

// checkBrackets verifies a rate schedule: it starts at 0 with no base tax, the
// thresholds rise, the rates are whole percents, and each base tax equals the
// previous base tax plus its rate times the bracket width, to the cent.
func checkBrackets(rows []Bracket) error {
	if len(rows) == 0 {
		return errors.New("no rows")
	}
	if rows[0].Over != 0 || rows[0].BaseTax != 0 {
		return errors.New("the first row must start at 0 with no base tax")
	}
	for i, r := range rows {
		if r.Rate.Den == 0 || 100%r.Rate.Den != 0 {
			return fmt.Errorf("row %d: rate %s is not a whole percent", i+1, r.Rate)
		}
		if i == 0 {
			continue
		}
		p := rows[i-1]
		if r.Over <= p.Over || r.Rate.Float() <= p.Rate.Float() {
			return fmt.Errorf("row %d: thresholds and rates must rise", i+1)
		}
		width := int64(r.Over - p.Over)
		if (width*p.Rate.Num)%p.Rate.Den != 0 {
			return fmt.Errorf("row %d: the bracket tax is not a whole number of cents", i+1)
		}
		if want := p.BaseTax + Money(width*p.Rate.Num/p.Rate.Den); want != r.BaseTax {
			return fmt.Errorf("row %d (over %s): base tax %s differs from the recomputed %s", i+1, r.Over, r.BaseTax, want)
		}
	}
	return nil
}

func sameBrackets(a, b []Bracket) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// bracketStart returns where the bracket with the given rate starts.
func bracketStart(rows []Bracket, rate Rate) (Money, bool) {
	for _, r := range rows {
		if r.Rate == rate {
			return r.Over, true
		}
	}
	return 0, false
}

// bracketEnd returns where the bracket with the given rate ends.
func bracketEnd(rows []Bracket, rate Rate) (Money, bool) {
	for i, r := range rows {
		if r.Rate == rate && i+1 < len(rows) {
			return rows[i+1].Over, true
		}
	}
	return 0, false
}

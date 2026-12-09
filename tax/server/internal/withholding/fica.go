package withholding

// socialSecurity returns the employee's Social Security tax on wages paid
// after ytd wages of the calendar year: 6.2% of the part that stays under the
// wage base (Publication 15, section 9).
func (t *tables) socialSecurity(wages, ytd int64) int64 {
	base := t.ssWageBase.v
	taxable := clamp(ytd+wages, 0, base) - clamp(ytd, 0, base)
	return pct(taxable, t.ssRate.v)
}

// medicare returns the employee's Medicare tax on wages paid after ytd wages
// of the calendar year: 1.45% of every dollar, plus the 0.9% Additional
// Medicare Tax the employer withholds on the part of the year's wages over
// $200,000, whatever the filing status (Publication 15, section 9).
func (t *tables) medicare(wages, ytd int64) (regular, additional int64) {
	thr := t.addlThreshold.v
	over := func(x int64) int64 { return max(0, x-thr) }
	return pct(wages, t.medicareRate.v), pct(over(ytd+wages)-over(ytd), t.addlRate.v)
}

// ssTaxYTD and medicareTaxYTD estimate the year-to-date taxes when the pay
// stub does not show them (as if every paycheck were taxed in turn, the
// totals are the rates applied to the year-to-date wages).
func (t *tables) ssTaxYTD(ytd int64) int64 { return t.socialSecurity(ytd, 0) }

func (t *tables) medicareTaxYTD(ytd int64) int64 {
	r, a := t.medicare(ytd, 0)
	return r + a
}

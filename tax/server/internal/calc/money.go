package calc

import "seriextax/internal/taxdata"

// Rounding follows the 2025 Instructions for Form 1040, "Rounding Off to
// Whole Dollars" (p. 23): amounts added for one line keep their cents and
// only the line total is rounded, half up. Losses round away from zero
// (a $2.50 loss is $3), a design choice: the IRS does not say.

// dollars rounds cents to whole dollars, half away from zero.
func dollars(cents int64) int64 {
	if cents >= 0 {
		return (cents + 50) / 100
	}
	return -((-cents + 50) / 100)
}

// sumCents adds input amounts.
func sumCents(as ...Amount) int64 {
	var t int64
	for _, a := range as {
		t += a.Cents
	}
	return t
}

// mul returns whole dollars times a rate, rounded half away from zero.
func mul(d int64, r taxdata.Rate) int64 { return r.Mul(d) }

// mulFrac returns d * num / den rounded half away from zero.
func mulFrac(d, num, den int64) int64 { return taxdata.MulDiv(d, num, den) }

func max0(v int64) int64 {
	if v < 0 {
		return 0
	}
	return v
}

func min64(a int64, b ...int64) int64 {
	for _, v := range b {
		if v < a {
			a = v
		}
	}
	return a
}

func max64(a int64, b ...int64) int64 {
	for _, v := range b {
		if v > a {
			a = v
		}
	}
	return a
}

// usd is a whole-dollar value of a taxdata amount (the tables are whole
// dollars except base taxes, which are not used through this helper).
func usd(m taxdata.Money) int64 { return dollars(int64(m)) }

// ratio returns num/den rounded to three decimals as thousandths (0.833 ->
// 833), capped at 1.000, the way the IRS worksheets round their ratios.
func ratio3(num, den int64) int64 {
	if den <= 0 || num >= den {
		return 1000
	}
	if num <= 0 {
		return 0
	}
	return taxdata.MulDiv(num, 1000, den)
}

package calc

func (r *ret) summary() Summary {
	s := Summary{
		TotalIncome:        r.l9,
		AGI:                r.agi,
		DeductionKind:      "standard",
		Deduction:          r.l12e + r.l12f,
		StandardDeduction:  r.stdDed,
		ItemizedDeductions: r.itemized,
		OtherDeductions:    r.s1aTotal + r.qbi,
		TaxableIncome:      r.ti,
		Tax:                r.l16,
		TaxMethod:          r.taxMethod,
		Credits:            r.l21,
		OtherTaxes:         r.l23,
		TotalTax:           r.l24 + r.l24b,
		Payments:           r.l33,
		RefundableCredits:  r.l32 - r.l32b,
		Overpaid:           r.l34,
		Refund:             r.l35a,
		AppliedToNextYear:  r.l36,
		AmountOwed:         r.l37,
	}
	if r.itemizing {
		s.DeductionKind = "itemized"
	}
	if r.agi > 0 {
		s.EffectiveRate = float64(s.TotalTax) / float64(r.agi)
	}
	s.Bracket = r.bracketPosition()
	return s
}

// bracketPosition finds the bracket of the last dollar of ordinary taxable
// income and the capital gain band of the last preferential dollar.
func (r *ret) bracketPosition() BracketPosition {
	var b BracketPosition
	if r.ti <= 0 {
		return b
	}
	pref := int64(0)
	if r.taxMethod == MethodQDCG || r.taxMethod == MethodSDTW {
		pref = min64(r.ti, r.qualifiedDivs+max0(r.netCapitalGain))
	}
	b.PreferentialIncome = pref
	b.OrdinaryIncome = r.ti - pref
	rows := r.td.Ordinary.Brackets.Value.For(r.st)
	for i, row := range rows {
		over := usd(row.Over)
		if b.OrdinaryIncome > over || i == 0 {
			b.Rate = row.Rate.Float()
			b.From = over
			b.To = 0
			if i+1 < len(rows) {
				b.To = usd(rows[i+1].Over)
			}
		}
	}
	if b.To > 0 {
		b.Room = max0(b.To - b.OrdinaryIncome)
	}
	if pref > 0 {
		cg := r.td.CapitalGains
		switch {
		case r.ti <= usd(cg.ZeroRateMax.Value.For(r.st)):
			b.CapitalGainRate = 0
		case r.ti <= usd(cg.FifteenRateMax.Value.For(r.st)):
			b.CapitalGainRate = cg.Rates.Value.Fifteen.Float()
		default:
			b.CapitalGainRate = cg.Rates.Value.Twenty.Float()
		}
	}
	return b
}

// Marginal is the result of MarginalRate.
type Marginal struct {
	Extra int64 `json:"extra"` // dollars of ordinary income added
	// Before and After are the total tax less refundable credits, without
	// and with the extra income.
	Before int64   `json:"before"`
	After  int64   `json:"after"`
	Rate   float64 `json:"rate"` // (After - Before) / Extra
}

// MarginalRate recomputes the return with extra dollars of ordinary income
// (added as other income on Schedule 1 line 8z, so earned-income rules and
// self-employment tax do not change) and returns the change in tax less
// refundable credits per dollar. Phase-outs, social security taxation and
// bracket changes all show up in the rate.
func MarginalRate(in Input, extra int64) (*Marginal, error) {
	base, err := compute(in)
	if err != nil {
		return nil, err
	}
	return marginalRate(in, base, extra)
}

// marginalRate reuses an already computed base return.
func marginalRate(in Input, base *Result, extra int64) (*Marginal, error) {
	if extra == 0 {
		extra = 1000
	}
	more := in
	more.Income.Line8 = append(append([]LineAmount(nil), in.Income.Line8...), LineAmount{Line: "8z", Amount: Dollars(extra), Type: "Marginal rate test income"})
	after, err := compute(more)
	if err != nil {
		return nil, err
	}
	net := func(res *Result) int64 { return res.Summary.TotalTax - res.Summary.RefundableCredits }
	m := &Marginal{Extra: extra, Before: net(base), After: net(after)}
	m.Rate = float64(m.After-m.Before) / float64(extra)
	return m, nil
}

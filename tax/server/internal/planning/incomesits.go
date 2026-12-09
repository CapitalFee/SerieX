package planning

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"

	"seriextax/internal/calc"
	"seriextax/internal/engine"
	"seriextax/internal/store"
	"seriextax/internal/strategies"
	"seriextax/internal/taxdata"
)

// IncomeSits is "Where your income sits" with the thresholds near you
// (final-ux 8.4), for your return or a plan: how full each tax bracket is,
// where dividends and gains sit on top, and the limits the household's
// income comes within reach of, by name, with how far away each is.
func IncomeSits(ctx context.Context, eng *engine.Engine, h *store.Household, year int, req engine.PlanRequest) (*engine.IncomeSits, error) {
	p, err := prepare(ctx, eng, h, year, &req)
	if err != nil {
		return nil, err
	}
	td, err := taxdata.For(year)
	if err != nil {
		return nil, err
	}
	res, in := p.run.Calc, p.run.Input
	out := &engine.IncomeSits{Plan: p.band, Brackets: []engine.BracketRow{}, Thresholds: []engine.Threshold{}}
	out.Brackets, out.Sentence = brackets(td, in.FilingStatus, res)
	out.GainsSentence = gainsSentence(td, in.FilingStatus, res)
	ths, err := thresholds(ctx, p.run, td)
	if err != nil {
		return nil, err
	}
	out.Thresholds = ths
	return out, nil
}

// brackets are the year's tax brackets for the filing status, top first:
// the ones the regular taxable income fills, the one it sits in ("you are
// here"), the next one up ("starts $24,178 above your regular income"), and
// the rest in one row ("32% and up").
func brackets(td *taxdata.Year, status string, res *calc.Result) ([]engine.BracketRow, string) {
	bs := td.Ordinary.Brackets.Value.For(status)
	ord := res.Summary.Bracket.OrdinaryIncome
	here := 0
	for i, b := range bs {
		if ord > b.Over.Dollars() || i == 0 {
			here = i
		}
	}
	var rows []engine.BracketRow
	for i := 0; i < len(bs); i++ {
		from := bs[i].Over.Dollars()
		var to int64
		if i+1 < len(bs) {
			to = bs[i+1].Over.Dollars()
		}
		r := engine.BracketRow{Rate: bs[i].Rate.Float(), Label: rateWords(bs[i].Rate.Float()), From: from, To: to}
		switch {
		case i < here:
			r.State, r.Filled, r.Words = "full", to-from, "full"
		case i == here:
			r.State, r.Filled, r.Words = "here", max(0, ord-from), "you are here"
		case i == here+1:
			r.State, r.Words = "above", fmt.Sprintf("starts %s above your regular income", money(from-ord))
		default:
			// the rest go in one row: "32% and up"
			r.State, r.Label, r.To = "above", rateWords(bs[i].Rate.Float())+" and up", 0
			rows = append(rows, r)
			i = len(bs)
			continue
		}
		rows = append(rows, r)
	}
	// top first
	for i, j := 0, len(rows)-1; i < j; i, j = i+1, j-1 {
		rows[i], rows[j] = rows[j], rows[i]
	}
	s := res.Summary
	pref := s.Bracket.PreferentialIncome
	var sentence string
	switch {
	case s.TaxableIncome <= 0:
		sentence = "There is no taxable income, so nothing reaches the brackets."
	case pref > 0 && ord > 0:
		sentence = fmt.Sprintf("Regular taxable income of %s fills the brackets; %s of dividends and gains sits on top%s.", money(ord), money(pref), gainsRateWords(td, status, res))
	case pref > 0:
		sentence = fmt.Sprintf("All %s of taxable income is dividends and gains%s.", money(pref), gainsRateWords(td, status, res))
	default:
		sentence = fmt.Sprintf("Taxable income of %s fills the brackets up to the %s bracket.", money(ord), rateWords(s.Bracket.Rate))
	}
	return rows, sentence
}

// gainsRateWords says the rate dividends and gains pay: " at 15%", or the
// split when part of them fits under the 0% limit.
func gainsRateWords(td *taxdata.Year, status string, res *calc.Result) string {
	s := res.Summary
	pref := s.Bracket.PreferentialIncome
	zero := td.CapitalGains.ZeroRateMax.Value.For(status).Dollars()
	ord := s.Bracket.OrdinaryIncome
	if ord < zero && s.TaxableIncome > zero {
		atZero := min(pref, zero-ord)
		return fmt.Sprintf(": %s of it at 0%% and %s at %s", money(atZero), money(pref-atZero), rateWords(s.Bracket.CapitalGainRate))
	}
	return " at " + rateWords(s.Bracket.CapitalGainRate)
}

// gainsSentence says where the 0% rate on dividends and gains ends: "Dividends
// and gains pay 0% only up to $98,900 of taxable income, so yours pay 15%."
func gainsSentence(td *taxdata.Year, status string, res *calc.Result) string {
	s := res.Summary
	if s.Bracket.PreferentialIncome <= 0 {
		return ""
	}
	zero := td.CapitalGains.ZeroRateMax.Value.For(status).Dollars()
	switch {
	case s.TaxableIncome <= zero:
		return fmt.Sprintf("Dividends and gains pay 0%% up to %s of taxable income, so yours pay 0%%.", money(zero))
	case s.Bracket.OrdinaryIncome < zero:
		return fmt.Sprintf("Dividends and gains pay 0%% only up to %s of taxable income, so part of yours pays 0%% and the rest %s.", money(zero), rateWords(s.Bracket.CapitalGainRate))
	}
	return fmt.Sprintf("Dividends and gains pay 0%% only up to %s of taxable income, so yours pay %s.", money(zero), rateWords(s.Bracket.CapitalGainRate))
}

// reach is how far above the income a threshold may be and still be listed:
// $25,000, or three quarters of the adjusted gross income when that is more.
func reach(agi int64) int64 { return max(25000, agi*3/4) }

// thresholds are the limits near the household's income (final-ux 8.4), in
// a fixed order: taxes that start, then amounts that shrink. Each is listed
// when it applies to the household and comes within reach.
func thresholds(ctx context.Context, run *engine.Run, td *taxdata.Year) ([]engine.Threshold, error) {
	res, in := run.Calc, run.Input
	s := res.Summary
	st := in.FilingStatus
	agi := s.AGI
	far := reach(agi)
	am, err := strategies.AmountsFor(run.Year)
	if err != nil {
		return nil, err
	}
	forms, err := formAmounts(run.Year)
	if err != nil {
		return nil, err
	}
	var out []engine.Threshold
	add := func(t engine.Threshold) { out = append(out, t) }

	// the 3.8% tax on investment income (Form 8960)
	invest := strategies.Line(res, "f1040", "2b") + strategies.Line(res, "f1040", "3b") + max(0, capitalGain(res))
	if t := am.NIIT[st]; t > 0 && invest > 0 {
		d := t - agi
		th := engine.Threshold{ID: "niit", Name: "3.8% tax on investment income", Distance: max(d, 0),
			Rule: fmt.Sprintf("Internal Revenue Code 1411: 3.8%% of investment income above %s of modified adjusted gross income on a %s, not indexed (Form 8960)", money(t), statusName(st))}
		switch {
		case d > 0 && d <= far:
			th.Words = fmt.Sprintf("starts %s above your income (adjusted gross income over %s)", money(d), money(t))
			add(th)
		case d <= 0:
			th.Words = fmt.Sprintf("applies: your adjusted gross income is %s over %s, so it adds %s", money(-d), money(t), money(strategies.Line(res, "f8960", "17")))
			add(th)
		}
	}
	// the 0.9% extra Medicare tax (Form 8959)
	if t := forms.status("forms.addlMedicare.threshold", st); t > 0 {
		mw := medicareWages(in, res)
		if mw > 0 {
			d := t - mw
			th := engine.Threshold{ID: "addlMedicare", Name: "0.9% extra Medicare tax", Distance: max(d, 0),
				Rule: fmt.Sprintf("Internal Revenue Code 3101(b)(2): 0.9%% of Medicare wages and self-employment income above %s on a %s, not indexed (Form 8959)", money(t), statusName(st))}
			switch {
			case d > 0 && d <= far:
				th.Words = fmt.Sprintf("after %s more wages (Medicare wages over %s)", money(d), money(t))
				add(th)
			case d <= 0:
				th.Words = fmt.Sprintf("applies: Medicare wages are %s over %s", money(-d), money(t))
				add(th)
			}
		}
	}
	// the alternative minimum tax (Form 6251): it applies, or the tentative
	// minimum tax comes close to the regular tax (the calculator keeps the
	// form to compare when it doesn't apply)
	amtRule := "Internal Revenue Code 55: the tentative minimum tax over the regular tax is added to the tax (Form 6251)"
	if amt := strategies.Line(res, "f6251", "11"); amt > 0 {
		add(engine.Threshold{ID: "amt", Name: "Alternative minimum tax", Words: fmt.Sprintf("applies: it adds %s (Form 6251)", money(amt)), Rule: amtRule})
	} else if tmt, ok := strategies.LineOf(res, "f6251", "", "9"); ok && tmt > 0 {
		reg, _ := strategies.LineOf(res, "f6251", "", "10")
		if gap := reg - tmt; gap > 0 && gap <= max(1000, reg/20) {
			add(engine.Threshold{ID: "amt", Name: "Alternative minimum tax", Distance: gap, Rule: amtRule,
				Words: fmt.Sprintf("close: the tentative minimum tax (Form 6251 line 9) is %s below your regular tax", money(gap))})
		}
	}
	// Social Security becoming taxable
	if ss := socialSecurity(in); ss > 0 {
		base := td.SocialSecurity.Base.Value.For(st).Dollars()
		// the tax tables hold the step between the two base amounts
		// (Social Security Benefits Worksheet line 10: $9,000, joint $12,000)
		second := base + td.SocialSecurity.SecondTier.Value.For(st).Dollars()
		prov := agi - strategies.Line(res, "f1040", "6b") + strategies.Line(res, "f1040", "2a") + ss/2
		th := engine.Threshold{ID: "socialSecurity", Name: "Social Security becoming taxable",
			Rule: fmt.Sprintf("Internal Revenue Code 86: up to 50%% of benefits are taxed above %s of income plus half the benefits, up to 85%% above %s (%s)", money(base), money(second), metaSource(td.SocialSecurity.Base.Meta))}
		switch {
		case prov < base && base-prov <= far:
			th.Distance = base - prov
			th.Words = fmt.Sprintf("starts after %s more income (income plus half your benefits over %s)", money(base-prov), money(base))
			add(th)
		case prov >= base && prov < second:
			th.Distance = second - prov
			th.Words = fmt.Sprintf("more of it is taxed after %s more income (up to 85%% over %s)", money(second-prov), money(second))
			add(th)
		}
	}
	// Roth IRA contributions
	if comp := compensation(in, res); comp > 0 {
		ph := am.RothSingle
		switch st {
		case "mfj", "qss":
			ph = am.RothJoint
		case "mfs":
			ph = am.RothMFS
		}
		if ph.Width > 0 {
			d := ph.Start - agi
			th := engine.Threshold{ID: "roth", Name: "Roth IRA contributions shrink", Distance: max(d, 0),
				Rule: fmt.Sprintf("Roth IRA contributions shrink from %s to %s of modified adjusted gross income on a %s (%s)", money(ph.Start), money(ph.End()), statusName(st), limitSource(ph.Limit))}
			switch {
			case d > 0 && d <= far:
				th.Words = fmt.Sprintf("after %s more income (from %s)", money(d), money(ph.Start))
				add(th)
			case d <= 0 && agi < ph.End():
				th.Words = fmt.Sprintf("shrinking: your income is %s into the %s to %s range; none are allowed above it", money(-d), money(ph.Start), money(ph.End()))
				add(th)
			}
		}
	}
	// the child tax credit and the credit for other dependents
	if strategies.Line(res, "f1040", "19") > 0 {
		t := td.ChildCredit.Threshold.Value.For(st).Dollars()
		d := t - agi
		ps := td.ChildCredit.PhaseOut.Value
		th := engine.Threshold{ID: "childCredit", Name: "Child tax credit shrinks", Distance: max(d, 0),
			Rule: fmt.Sprintf("The child tax credit and the credit for other dependents fall %s for each %s of income over %s on a %s (%s)", money(ps.PerStep.Dollars()), money(ps.Step.Dollars()), money(t), statusName(st), metaSource(td.ChildCredit.Threshold.Meta))}
		switch {
		case d > 0 && d <= far:
			th.Words = fmt.Sprintf("after %s more income (over %s)", money(d), money(t))
			add(th)
		case d <= 0:
			th.Words = fmt.Sprintf("shrinking: your income is %s over %s (%s less for each %s)", money(-d), money(t), money(ps.PerStep.Dollars()), money(ps.Step.Dollars()))
			add(th)
		}
	}
	// credits whose limits only the calculator holds: found by running it
	found, err := calcThresholds(ctx, run, far)
	if err != nil {
		return nil, err
	}
	out = append(out, found...)
	// the 2025-2028 deductions of Schedule 1-A
	for _, d := range []struct {
		id, name, which string
		limit           taxdata.Param[taxdata.JointOther]
	}{
		{"tips", "Deduction for tips shrinks", "tips", td.Schedule1A.TipsThreshold},
		{"overtime", "Deduction for overtime shrinks", "overtime", td.Schedule1A.OvertimeThreshold},
		{"carLoan", "Deduction for car loan interest shrinks", "carLoan", td.Schedule1A.CarLoanThreshold},
		{"senior", "Deduction for people 65 or older shrinks", "senior", td.Schedule1A.SeniorThreshold},
	} {
		if schedule1A(res, d.which) <= 0 {
			continue
		}
		t := d.limit.Value.For(st).Dollars()
		dist := t - agi
		th := engine.Threshold{ID: d.id, Name: d.name, Distance: max(dist, 0),
			Rule: fmt.Sprintf("Schedule 1-A: the deduction shrinks above %s of modified adjusted gross income on a %s (%s)", money(t), statusName(st), metaSource(d.limit.Meta))}
		switch {
		case dist > 0 && dist <= far:
			th.Words = fmt.Sprintf("after %s more income (over %s)", money(dist), money(t))
			out = append(out, th)
		case dist <= 0:
			th.Words = fmt.Sprintf("shrinking: your income is %s over %s", money(-dist), money(t))
			out = append(out, th)
		}
	}
	itm := td.Itemized
	if s.DeductionKind == "itemized" {
		// the state and local tax limit shrinks with income (2025 on)
		if saltCap := itm.SALTCap.Value.Dollars(); saltCap > 0 {
			t := itm.SALTThreshold.Value.For(st).Dollars()
			if sa := strategies.Line(res, "f1040sa", "5d"); t > 0 && sa > itm.SALTFloor.Value.Dollars() {
				dist := t - agi
				th := engine.Threshold{ID: "salt", Name: "State and local tax limit shrinks", Distance: max(dist, 0),
					Rule: fmt.Sprintf("The %s limit on state and local taxes falls by %s of income over %s, to no less than %s (%s)", money(saltCap),
						rateWords(itm.SALTPhaseDownRate.Value.Float()), money(t), money(itm.SALTFloor.Value.Dollars()), metaSource(itm.SALTThreshold.Meta))}
				switch {
				case dist > 0 && dist <= far:
					th.Words = fmt.Sprintf("after %s more income (over %s)", money(dist), money(t))
					out = append(out, th)
				case dist <= 0:
					th.Words = fmt.Sprintf("shrinking: your income is %s over %s", money(-dist), money(t))
					out = append(out, th)
				}
			}
		}
		// itemized deductions are limited in the top bracket (2026 on)
		if itm.OverallLimitApplies.Value {
			t := itm.OverallLimitStart.Value.For(st).Dollars()
			dist := t - s.TaxableIncome
			th := engine.Threshold{ID: "itemizedLimit", Name: "Itemized deductions limit in the top bracket", Distance: max(dist, 0),
				Rule: fmt.Sprintf("From 2026, itemized deductions are cut by 2/37 of the smaller of them or the income in the 37%% bracket (over %s of taxable income) (%s)", money(t), metaSource(itm.OverallLimitStart.Meta))}
			switch {
			case dist > 0 && dist <= far:
				th.Words = fmt.Sprintf("after %s more taxable income (over %s)", money(dist), money(t))
				out = append(out, th)
			case dist <= 0:
				th.Words = fmt.Sprintf("applies: taxable income is %s over %s", money(-dist), money(t))
				out = append(out, th)
			}
		}
	}
	// the 0% rate on dividends and gains
	if s.Bracket.PreferentialIncome > 0 {
		t := td.CapitalGains.ZeroRateMax.Value.For(st).Dollars()
		if dist := t - s.TaxableIncome; dist > 0 && dist <= far {
			out = append(out, engine.Threshold{ID: "zeroGains", Name: "0% rate on dividends and gains ends", Distance: dist,
				Words: fmt.Sprintf("after %s more taxable income (over %s)", money(dist), money(t)),
				Rule:  fmt.Sprintf("Qualified dividends and long-term gains pay 0%% up to %s of taxable income on a %s (%s)", money(t), statusName(st), metaSource(td.CapitalGains.ZeroRateMax.Meta))})
		}
	}
	if out == nil {
		out = []engine.Threshold{}
	}
	return out, nil
}

// calcThresholds finds, by running the calculator with more income, where
// the credits whose limits only the calculator holds start to shrink: the
// education credits (Form 8863) and the saver's credit (Form 8880).
func calcThresholds(ctx context.Context, run *engine.Run, far int64) ([]engine.Threshold, error) {
	res := run.Calc
	type probe struct {
		id, name, rule string
		value          func(*calc.Result) int64
	}
	var probes []probe
	if v := strategies.Line(res, "f8863", "7") + strategies.Line(res, "f8863", "18"); v > 0 {
		probes = append(probes, probe{"education", "Education credits shrink", "The American opportunity and lifetime learning credits shrink over an income range (Form 8863)",
			func(r *calc.Result) int64 {
				return strategies.Line(r, "f8863", "7") + strategies.Line(r, "f8863", "18")
			}})
	}
	if v := strategies.Line(res, "f8880", "10"); v > 0 {
		probes = append(probes, probe{"savers", "Saver's credit steps down", "The saver's credit rate steps down from 50% to 20% to 10% to none as income rises (Form 8880)",
			func(r *calc.Result) int64 { return strategies.Line(r, "f8880", "10") }})
	}
	out := []engine.Threshold{}
	if len(probes) == 0 {
		return out, nil
	}
	results := make([]*engine.Threshold, len(probes))
	errs := make([]error, len(probes))
	var wg sync.WaitGroup
	for i, pr := range probes {
		wg.Add(1)
		go func(i int, pr probe) {
			defer wg.Done()
			at := func(x int64) (int64, error) {
				r, err := run.Alt(func(in *calc.Input) { addOtherIncome(in, x) })
				if err != nil {
					return 0, err
				}
				return pr.value(r), nil
			}
			v0 := pr.value(res)
			vFar, err := at(far)
			if err != nil {
				errs[i] = err
				return
			}
			if vFar >= v0 {
				return
			}
			// already shrinking: the next $1,000 takes some of it off
			if v1, err := at(1000); err != nil {
				errs[i] = err
				return
			} else if v1 < v0 {
				results[i] = &engine.Threshold{ID: pr.id, Name: pr.name, Rule: pr.rule,
					Words: fmt.Sprintf("shrinking: each $1,000 more income takes about %s off", money(v0-v1))}
				return
			}
			lo, hi := int64(0), far
			for hi-lo > 50 {
				m := (lo + hi) / 2 / 50 * 50
				if m <= lo {
					m = lo + 50
				}
				v, err := at(m)
				if err != nil {
					errs[i] = err
					return
				}
				if v < v0 {
					hi = m
				} else {
					lo = m
				}
			}
			results[i] = &engine.Threshold{ID: pr.id, Name: pr.name, Distance: hi, Rule: pr.rule,
				Words: fmt.Sprintf("after about %s more income (adjusted gross income over about %s)", money(hi), money(res.Summary.AGI+hi))}
		}(i, pr)
	}
	wg.Wait()
	for i := range probes {
		if errs[i] != nil {
			return nil, errs[i]
		}
		if results[i] != nil {
			out = append(out, *results[i])
		}
	}
	return out, nil
}

// addOtherIncome adds other income (Schedule 1 line 8z), which raises the
// adjusted gross income dollar for dollar.
func addOtherIncome(in *calc.Input, dollars int64) {
	if dollars == 0 {
		return
	}
	in.Income.Line8 = append(in.Income.Line8, calc.LineAmount{Line: "8z", Amount: calc.Amount{Cents: dollars * 100, Src: "planning:more"}, Type: "More income (planning)"})
}

// capitalGain is Form 1040 line 7 (2026: 7a).
func capitalGain(res *calc.Result) int64 {
	if v, ok := strategies.LineOf(res, "f1040", "", "7a"); ok {
		return v
	}
	return strategies.Line(res, "f1040", "7")
}

// medicareWages are the Medicare wages of every W-2 plus self-employment
// earnings, what the 0.9% extra Medicare tax is figured on.
func medicareWages(in calc.Input, res *calc.Result) int64 {
	var c int64
	for _, w := range in.W2s {
		c += w.MedicareWages.Cents
	}
	se := int64(0)
	for _, f := range res.FormsOf("f1040sse") {
		se += max(0, f.Lines["6"])
	}
	return strategies.Dollars(c) + se
}

// compensation is pay that can back an IRA contribution: wages and net
// self-employment earnings.
func compensation(in calc.Input, res *calc.Result) int64 {
	var c int64
	for _, w := range in.W2s {
		c += w.Wages.Cents
	}
	se := int64(0)
	for _, f := range res.FormsOf("f1040sse") {
		se += max(0, f.Lines["6"])
	}
	return strategies.Dollars(c) + se
}

// socialSecurity is the year's Social Security benefits (box 5 of every
// SSA-1099), in dollars.
func socialSecurity(in calc.Input) int64 {
	var c int64
	for _, s := range in.SocialSecurity {
		c += s.Net.Cents
		if s.Net.Cents == 0 {
			c += s.Paid.Cents - s.Repaid.Cents
		}
	}
	return strategies.Dollars(c)
}

// schedule1A is one deduction of Schedule 1-A (its line differs between the
// 2025 and 2026 layouts).
func schedule1A(res *calc.Result, which string) int64 {
	keys := map[string][2]string{"tips": {"13", "15"}, "overtime": {"21", "27"}, "carLoan": {"30", "36"}, "senior": {"37", "43"}}
	k, ok := keys[which]
	if !ok {
		return 0
	}
	key := k[1]
	if res.Layout == "2025" {
		key = k[0]
	}
	return strategies.Line(res, "f1040s1a", key)
}

// metaSource names a tax table amount's source: "Rev. Proc. 2025-32, ...,
// sec. 4.05(1) (PDF p. 14)".
func metaSource(m taxdata.Meta) string {
	switch {
	case m.Title != "" && m.At != "":
		return m.Title + ", " + m.At
	case m.Title != "":
		return m.Title
	}
	return m.Source()
}

// limitSource names a strategies limit's source document; a limit from the
// calculator's amount lists carries only the address, whose title the tax
// tables' source list has.
func limitSource(l strategies.Limit) string {
	title := l.Title
	if title == "" && l.URL != "" {
		for _, d := range taxdata.Sources() {
			if d.URL == l.URL {
				title = d.Title
			}
		}
	}
	switch {
	case title != "" && l.At != "":
		return title + ", " + l.At
	case title != "":
		return title
	case l.URL != "" && l.At != "":
		return l.URL + ", " + l.At
	}
	return l.URL
}

// formAmountsOf are the calculator's own amount lists of a year, by path.
type formAmountsOf map[string]taxdata.Entry

var formAmountsCache sync.Map // year -> formAmountsOf

func formAmounts(year int) (formAmountsOf, error) {
	if v, ok := formAmountsCache.Load(year); ok {
		return v.(formAmountsOf), nil
	}
	list, err := calc.FormAmounts(year)
	if err != nil {
		return nil, err
	}
	m := formAmountsOf{}
	for _, e := range list {
		m[e.Path] = e
	}
	formAmountsCache.Store(year, m)
	return m, nil
}

// status reads a by-status amount ("forms.niit.threshold") for a filing
// status, in dollars (0 when the year has none).
func (f formAmountsOf) status(path, status string) int64 {
	e, ok := f[path]
	if !ok {
		return 0
	}
	var m map[string]int64
	if json.Unmarshal(e.Value, &m) != nil {
		return 0
	}
	return m[strings.ToLower(status)]
}

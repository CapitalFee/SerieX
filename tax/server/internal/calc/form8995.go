package calc

import (
	"fmt"
	"strconv"
	"strings"

	"seriextax/internal/taxdata"
)

// qbiDeduction (SlotQBI) figures the qualified business income deduction:
// Form 8995 when taxable income before the deduction is at or below the
// threshold, Form 8995-A above it (with the wage and property limit, the
// phase-in, and specified service businesses). It sets r.qbi. The core runs
// it once for each deduction choice (standard and itemized), so it only
// reads state and adds its own forms.
//
// Qualified business income of a business is its Schedule C net profit
// (statutory employee pay included) less the deductions attributable to it:
// its share of the deductible half of self-employment tax and of the
// self-employed retirement deduction, its health insurance deduction, and
// the part of the Schedule 1-A tips deduction that comes from its tips
// (2025 and 2026 Instructions for Form 8995, "Determining Your Qualified
// Business Income"; IRC 199A(c)(4)(D)).
func qbiDeduction(r *ret) error {
	am, err := seAmountsFor(r.year)
	if err != nil {
		return &InputError{Field: "year", Msg: err.Error()}
	}
	var bs []*seBusiness
	if r.se != nil {
		bs = r.se.businesses
	}
	var reitC int64
	var reitIn []ExplainInput
	for _, d := range r.in.Dividends {
		if d.Section199A.Cents != 0 {
			reitC += d.Section199A.Cents
			reitIn = append(reitIn, in("1099-DIV box 5, "+d.Payer, d.Section199A))
		}
	}
	se := r.in.SelfEmployment
	if len(bs) == 0 && reitC == 0 && se.QBILossCarryforward.Cents == 0 && se.REITLossCarryforward.Cents == 0 {
		return nil
	}
	q := &qbiCalc{r: r, am: am, ti: r.tiBeforeQBI, reit: dollars(reitC), reitIn: reitIn,
		cf: dollars(se.QBILossCarryforward.Cents), reitCF: dollars(se.REITLossCarryforward.Cents)}
	q.threshold = usd(am.QBIThreshold.Value.For(r.st))
	q.width = usd(am.QBIPhaseIn.Value.For(r.st))
	q.capital = r.qualifiedDivs + max0(r.netCapitalGain)

	// The tips deduction of Schedule 1-A, shared among the tips that counted.
	s1a := r.s1a
	tipsDed, tipsTotal := s1a.Lines[r.pick("13", "15")], s1a.Lines[r.pick("6", "8")]
	for _, b := range bs {
		qb := &qbiBusiness{b: b}
		if b.tipsListed && tipsTotal > 0 {
			b.tipsDed = taxdata.MulDiv(tipsDed, b.tipsCounted, tipsTotal)
		}
		qb.qbi = b.profit - b.seDed - b.health - b.retire - b.tipsDed
		q.bs = append(q.bs, qb)
	}
	if q.ti <= q.threshold {
		r.qbi = q.form8995()
	} else {
		r.qbi = q.form8995A()
	}
	return nil
}

type qbiCalc struct {
	r                *ret
	am               *seAmounts
	ti               int64 // taxable income before the deduction
	threshold, width int64
	capital          int64 // net capital gain plus qualified dividends
	reit, cf, reitCF int64 // REIT dividends; loss carryforwards as positive amounts
	reitIn           []ExplainInput
	bs               []*qbiBusiness
}

type qbiBusiness struct {
	b   *seBusiness
	qbi int64 // before the specified service percentage and loss netting
}

// explainQBI is the explanation of a business's qualified business income.
// Each deduction points to the line of the owner or the business it comes
// from (the owner's Schedule SE line 13, the business's health insurance
// worksheet, the owner's retirement worksheet), not to the joint total.
func (q *qbiCalc) explainQBI(qb *qbiBusiness, ref string) Explain {
	b := qb.b
	inputs := []ExplainInput{ln("Schedule C line 31", seLineRef(b.form, "31"), b.profit)}
	if b.seDed != 0 {
		if p := q.r.se.person(b.owner); p != nil && p.form != nil {
			label := "Share of the deductible part of self-employment tax"
			if p.l4c != p.l6 {
				label += " figured on net earnings (line 13 times line 4c divided by line 6; not the part on church employee income)"
			}
			inputs = append(inputs, ln(label, seLineRef(p.form, "13"), -b.seDed))
		}
	}
	if b.health != 0 && b.healthKey != "" {
		inputs = append(inputs, ln("Health insurance deduction", "f1040s1:"+b.healthKey, -b.health))
	}
	if b.retire != 0 {
		inputs = append(inputs, ln("Share of the self-employed retirement deduction", "f1040s1:ws.serp."+seCol(b.owner)+".deducted", -b.retire))
	}
	if b.tipsDed != 0 {
		inputs = append(inputs, ln("Share of the tips deducted on Schedule 1-A", "f1040s1a:"+q.r.pick("13", "15"), -b.tipsDed))
	}
	return ex("Qualified business income, "+b.label(),
		"Schedule C line 31 less the deductions attributable to the business: its share of the deductible half of self-employment tax and of the self-employed retirement deduction, its health insurance deduction and its share of the tips deducted on Schedule 1-A.",
		ref, inputs...)
}

// explainColumn is the explanation of Form 8995-A line 2 for a business:
// its qualified business income (explainQBI), then only the applicable
// percentage of a specified service business (Schedule A), and less its
// share of the other businesses' losses, or, for a business with a loss,
// with the loss moved to the businesses with income (Schedule C). The
// inputs add up to the line.
func (q *qbiCalc) explainColumn(qb *qbiBusiness, f *Form, col string, pct, loss, final int64, sstb bool, ref string) Explain {
	e := q.explainQBI(qb, ref)
	if final == qb.qbi {
		return e
	}
	var how []string
	if sstb && pct != qb.qbi {
		e.Inputs = append(e.Inputs, in("Part a specified service business does not count (Schedule A of Form 8995-A)", Amount{Cents: (pct - qb.qbi) * 100}))
		how = append(how, "only the applicable percentage of a specified service business counts (Schedule A)")
	}
	k := "ws.8995ac." + col + "."
	switch {
	case pct < 0:
		e.Inputs = append(e.Inputs, ln("Loss shared among the businesses with income (Schedule C of Form 8995-A)", seLineRef(f, k+"qbi"), -pct))
		how = append(how, "a loss is shared among the businesses with income, so this business counts as 0 (Schedule C)")
	case loss > 0:
		e.Inputs = append(e.Inputs, ln("Share of the losses of other businesses (Schedule C of Form 8995-A)", seLineRef(f, k+"loss"), -loss))
		how = append(how, "less its share of the losses (Schedule C)")
	}
	e.Formula = strings.TrimSuffix(e.Formula, ".") + "; then " + strings.Join(how, "; ") + "."
	return e
}

// tiInputs lists what taxable income before the deduction is figured from:
// adjusted gross income less the Schedule 1-A deductions and less the
// deduction of the run (standard, with line 12f, or itemized before the 2026
// limit). When that is below zero the line is 0 and the deduction is left
// out.
func (q *qbiCalc) tiInputs() []ExplainInput {
	r := q.r
	ins := []ExplainInput{ln("Adjusted gross income (Form 1040 line 11a)", "f1040:11a", r.agi)}
	if r.s1aTotal != 0 {
		ins = append(ins, ln("Schedule 1-A deductions", "f1040s1a:"+r.pick("38", "44"), -r.s1aTotal))
	}
	if q.ti > 0 {
		ins = append(ins, in("Standard deduction (with line 12f) or itemized deductions before the 2026 limit", Amount{Cents: -(r.agi - r.s1aTotal - q.ti) * 100}))
	}
	return ins
}

// activeQBI adds the qualified business income of the businesses in which
// the owner materially participates (unanswered counts as yes), for the
// minimum deduction from 2026.
func (q *qbiCalc) activeQBI(amount func(*qbiBusiness) int64) (int64, bool) {
	var sum int64
	assumed := false
	for _, qb := range q.bs {
		mp := qb.b.in.MateriallyParticipated
		if mp != nil && !*mp {
			continue
		}
		if mp == nil {
			assumed = true
		}
		sum += amount(qb)
	}
	return sum, assumed
}

// minimum figures the minimum deduction for active qualified business
// income (from 2026): the minimum when the deduction before it is smaller
// and active qualified business income reaches the floor.
func (q *qbiCalc) minimum(before int64, amount func(*qbiBusiness) int64) (int64, string) {
	minDed := usd(q.am.QBIMinDeduction.Value)
	if minDed == 0 || before >= minDed {
		return 0, ""
	}
	active, assumed := q.activeQBI(amount)
	floor := usd(q.am.QBIMinActiveQBI.Value)
	if active < floor {
		return 0, ""
	}
	if assumed {
		q.r.note(NoteAssumption, q.form(), "", "The minimum qualified business income deduction needs material participation in the business (Schedule C line G); it is not answered, so participation is assumed.")
	}
	return minDed, fmt.Sprintf("Active qualified business income is %s, at least %s, and the deduction before the minimum is under %s, so %s.", seUSD(active), seUSD(floor), seUSD(minDed), seUSD(minDed))
}

func (q *qbiCalc) form() string {
	if q.ti <= q.threshold {
		return "f8995"
	}
	return "f8995a"
}

// form8995 fills Form 8995 and returns the deduction.
func (q *qbiCalc) form8995() int64 {
	r, am := q.r, q.am
	f := r.formCopy("f8995", 0, "")
	ref := func(line string) string { return r.fref("Form 8995", "line "+line) }
	rate := am.QBIRate.Value
	rows := []string{"1i", "1ii", "1iii", "1iv", "1v"}
	var l2 int64
	var rowIn []ExplainInput
	anyQBI := false
	for i, qb := range q.bs {
		l2 += qb.qbi
		anyQBI = anyQBI || qb.qbi != 0
		if len(q.bs) <= 5 || i < 4 {
			k := rows[i]
			r.text(f, k+".a", qb.b.label())
			r.text(f, k+".b", qb.b.in.EIN)
			r.put(f, k+".c", qb.qbi, q.explainQBI(qb, ref("1(c)")))
			rowIn = append(rowIn, ln(qb.b.label(), seLineRef(f, k+".c"), qb.qbi))
		}
	}
	if len(q.bs) > 5 {
		var rest int64
		for _, qb := range q.bs[4:] {
			rest += qb.qbi
		}
		r.text(f, "1v.a", fmt.Sprintf("%d other businesses (see attached statement)", len(q.bs)-4))
		r.put(f, "1v.c", rest, ex("Qualified business income of the other businesses", "Added on an attached statement (Form 8995 has five rows).", r.seInstr("Form 8995", "line 2")))
		rowIn = append(rowIn, ln("Other businesses", seLineRef(f, "1v.c"), rest))
		r.note(NoteAssumption, "f8995", "2", "Form 8995 has five business rows; the others are combined in the last row and need an attached statement.")
	}
	if len(q.bs) > 0 {
		r.put(f, "2", l2, ex("Total qualified business income or loss", "Combine lines 1i through 1v, column (c).", ref("2"), rowIn...))
	}
	l3 := -q.cf
	if l3 != 0 {
		cf := r.in.SelfEmployment.QBILossCarryforward
		r.put(f, "3", l3, ex("Qualified business net loss carryforward from last year", "Last year's Form 8995 line 16 (2026 form: line 18), entered as a loss.", ref("3"), in("Loss carryforward", Amount{Cents: -cf.Cents, Src: cf.Src})))
	}
	l4 := r.put(f, "4", max0(l2+l3), ex("Total qualified business income", "Combine lines 2 and 3; if zero or less, 0.", ref("4"), ln("Line 2", "f8995:2", l2), ln("Line 3", "f8995:3", l3)))
	l5 := r.put(f, "5", mul(l4, rate), ex("Qualified business income component", "Line 4 times "+sePct(rate)+".", ref("5"), ln("Line 4", "f8995:4", l4)))
	l6, l7, _, l9 := q.reitLines(f, "Form 8995", "6", "7", "8", "9")
	l10 := r.put(f, "10", l5+l9, ex("Deduction before the income limitation", "Add lines 5 and 9.", ref("10"), ln("Line 5", "f8995:5", l5), ln("Line 9", "f8995:9", l9)))
	l11 := r.put(f, "11", q.ti, ex("Taxable income before the qualified business income deduction", "Form 1040 line 11a less the standard deduction or itemized deductions (before the 2026 limit on itemized deductions), line 12f and the Schedule 1-A deductions; not below zero.", r.seInstr("Form 8995", "line 11"), q.tiInputs()...))
	l12 := r.put(f, "12", q.capital, ex("Net capital gain plus qualified dividends", "Form 1040 line 3a plus the net capital gain (the smaller of Schedule D lines 15 and 16, or line 7a without Schedule D; nothing when zero or less).", r.seInstr("Form 8995", "line 12"),
		ln("Qualified dividends", "f1040:3a", r.qualifiedDivs), ln("Net capital gain", "", max0(r.netCapitalGain))))
	l13 := r.put(f, "13", max0(l11-l12), ex("Income for the limitation", "Line 11 less line 12; if zero or less, 0.", ref("13"), ln("Line 11", "f8995:11", l11), ln("Line 12", "f8995:12", -l12)))
	l14 := r.put(f, "14", mul(l13, rate), ex("Income limitation", "Line 13 times "+sePct(rate)+".", ref("14"), ln("Line 13", "f8995:13", l13)))
	l15 := min64(l10, l14)
	if l14 < l10 {
		r.note(NoteLimit, "f8995", "15", fmt.Sprintf("The qualified business income deduction is limited to %s of taxable income less net capital gain and qualified dividends: %s instead of %s.", sePct(rate), seUSD(l14), seUSD(l10)))
	}
	ded := l15
	if r.y26() {
		r.put(f, "15", l15, ex("Deduction before the minimum deduction", "The smaller of line 10 or line 14.", ref("15"), ln("Line 10", "f8995:10", l10), ln("Line 14", "f8995:14", l14)))
		var l16 int64
		if m, why := q.minimum(l15, func(qb *qbiBusiness) int64 { return qb.qbi }); m > 0 {
			l16 = r.put(f, "16", m, ex("Minimum deduction for active qualified business income", why, r.seInstr("Form 8995", "lines 16 and 17")))
			ded = m
		}
		inputs := []ExplainInput{ln("Line 15", "f8995:15", l15)}
		if l16 != 0 {
			inputs = append(inputs, ln("Line 16", "f8995:16", l16))
		}
		r.put(f, "17", ded, ex("Qualified business income deduction", "The larger of line 15 or line 16; it goes on Form 1040 line 13b.", ref("17"), inputs...))
		q.carryforwards(f, "18", ref("18"), "19", l2+l3, l6+l7)
	} else {
		r.put(f, "15", l15, ex("Qualified business income deduction", "The smaller of line 10 or line 14; it goes on Form 1040 line 13a.", ref("15"), ln("Line 10", "f8995:10", l10), ln("Line 14", "f8995:14", l14)))
		q.carryforwards(f, "16", ref("16"), "17", l2+l3, l6+l7)
	}
	// A form with nothing on it (no qualified business income or loss, no
	// carryforward, no REIT dividends) is figured but not attached.
	if anyQBI || l3 != 0 || l6 != 0 || l7 != 0 || ded != 0 {
		r.attach(f)
	} else {
		r.note(NoteLimit, "f8995", "", "Qualified business income is $0 (each business's net profit less the deductions attributable to it), so there is no qualified business income deduction and Form 8995 is not needed.")
	}
	return ded
}

// reitLines fills the REIT dividend lines (Form 8995 lines 6-9, Form
// 8995-A lines 28-31) and returns them.
func (q *qbiCalc) reitLines(f *Form, form, k6, k7, k8, k9 string) (l6, l7, l8, l9 int64) {
	r := q.r
	ref := func(line string) string { return r.fref(form, "line "+line) }
	rate := q.am.QBIRate.Value
	if q.reit != 0 {
		l6 = r.put(f, k6, q.reit, ex("Qualified real estate investment trust dividends", "Form 1099-DIV box 5 (no publicly traded partnership income here).", ref(k6), q.reitIn...))
	}
	if q.reitCF != 0 {
		l7 = r.put(f, k7, -q.reitCF, ex("Real estate investment trust dividends and publicly traded partnership loss carryforward from last year", "Last year's carryforward, entered as a loss.", ref(k7), in("Loss carryforward", Amount{Cents: -r.in.SelfEmployment.REITLossCarryforward.Cents, Src: r.in.SelfEmployment.REITLossCarryforward.Src})))
	}
	if l6 != 0 || l7 != 0 {
		l8 = r.put(f, k8, max0(l6+l7), ex("Total qualified real estate investment trust dividends and publicly traded partnership income", "Combine the two lines above; if zero or less, 0.", ref(k8), ln("Real estate investment trust dividends", seLineRef(f, k6), l6), ln("Carryforward", seLineRef(f, k7), l7)))
		l9 = r.put(f, k9, mul(l8, rate), ex("Real estate investment trust and publicly traded partnership component", "The line above times "+sePct(rate)+".", ref(k9), ln("Total", seLineRef(f, k8), l8)))
	}
	return
}

// carryforwards fills the loss carryforward lines (losses to next year,
// kept negative; the form prints the parentheses).
func (q *qbiCalc) carryforwards(f *Form, kQBI, refQBI, kREIT string, qbiTotal, reitTotal int64) {
	r := q.r
	form := "Form 8995"
	if f.ID == "f8995a" {
		form = "Form 8995-A"
	}
	if qbiTotal < 0 {
		r.put(f, kQBI, qbiTotal, ex("Qualified business loss carryforward", "The total qualified business loss and last year's carryforward, carried to next year.", refQBI))
		r.note(NoteLimit, f.ID, kQBI, fmt.Sprintf("A qualified business loss of %s carries to %d and lowers that year's qualified business income.", seUSD(-qbiTotal), r.year+1))
	}
	if reitTotal < 0 {
		r.put(f, kREIT, reitTotal, ex("Real estate investment trust dividends and publicly traded partnership loss carryforward", "Carried to next year.", r.fref(form, "line "+kREIT)))
	}
}

// form8995A fills Form 8995-A (three businesses per copy) and returns the
// deduction. Above the threshold each business's deduction is limited by
// its W-2 wages and property (UBIA), phased in over the phase-in range; a
// specified service business counts only in part inside the range and not
// at all above it (Schedule A of Form 8995-A); losses are shared among the
// profitable businesses (Schedule C of Form 8995-A).
func (q *qbiCalc) form8995A() int64 {
	r, am := q.r, q.am
	rate := am.QBIRate.Value
	ref := func(line string) string { return r.fref("Form 8995-A", "line "+line) }
	end := q.threshold + q.width
	above := q.ti >= end
	// The phase-in fraction (line 22 / line 23) in hundredths of a percent,
	// the precision line 24 prints.
	var phase int64 = 10000
	if !above {
		phase = taxdata.MulDiv(q.ti-q.threshold, 10000, q.width)
	}
	type col struct {
		qb                *qbiBusiness
		f                 *Form
		key               string // "A", "B" or "C"
		qbi, wages, ubia  int64
		qbiPct            int64 // after the specified service percentage, before the losses are shared
		sstb, sstbUnknown bool
		loss              int64 // loss of other businesses taken on (Schedule C of Form 8995-A)
		noLimits          bool  // W-2 wages and property left out: no qualified business income after the losses
	}
	var cols []*col
	for i, qb := range q.bs {
		c := &col{qb: qb, key: string(rune('A' + i%3))}
		c.f = r.formCopy("f8995a", i/3, "")
		b := qb.b
		c.qbi, c.ubia = qb.qbi, dollars(b.in.UBIA.Cents)
		if b.in.W2Wages != nil {
			c.wages = dollars(b.in.W2Wages.Cents)
		} else {
			c.wages = dollars(b.in.Expenses.Wages.Cents)
			if c.wages != 0 {
				r.note(NoteAssumption, "f8995a", "4", fmt.Sprintf("The W-2 wages of %s for the qualified business income limit are taken from Schedule C line 26.", b.label()))
			}
		}
		ss := b.in.SpecifiedService
		c.sstb = ss != nil && *ss
		c.sstbUnknown = ss == nil
		if c.sstbUnknown && qb.qbi > 0 {
			r.note(NoteReview, "f8995a", "1"+c.key+".b", fmt.Sprintf("Is %s a specified service business (health, law, accounting, consulting, performing arts, athletics, financial services and the like)? Above %s of taxable income it changes the deduction; it is treated as not one.", b.label(), seUSD(q.threshold)))
		}
		if c.sstb {
			// Schedule A of Form 8995-A: the applicable percentage.
			app := 10000 - phase
			k := "ws.8995aa." + c.key + "."
			wref := r.fref("Schedule A (Form 8995-A)", "lines 5-13")
			r.put(c.f, k+"pct", app, ex("Applicable percentage, in hundredths of a percent", "100% less the phase-in percentage (taxable income over the threshold divided by the phase-in range); 0 above the range.", wref))
			c.qbi = taxdata.MulDiv(c.qbi, app, 10000)
			c.wages = taxdata.MulDiv(c.wages, app, 10000)
			c.ubia = taxdata.MulDiv(c.ubia, app, 10000)
			r.put(c.f, k+"qbi", c.qbi, ex("Qualified business income that counts", "Qualified business income times the applicable percentage.", wref))
			r.put(c.f, k+"wages", c.wages, ex("W-2 wages that count", "W-2 wages times the applicable percentage.", wref))
			r.put(c.f, k+"ubia", c.ubia, ex("Unadjusted basis of qualified property that counts", "Unadjusted basis of qualified property times the applicable percentage.", wref))
			if above {
				r.note(NoteLimit, "f8995a", "2", fmt.Sprintf("%s is a specified service business and taxable income is %s or more, so it gives no qualified business income deduction.", seCap(b.label()), seUSD(end)))
			} else {
				r.note(NoteUnsupported, "f8995a", "2", fmt.Sprintf("Schedule A (Form 8995-A) is needed for %s, a specified service business inside the phase-in range; SerieX Tax figures it but does not print it in this version.", b.label()))
			}
		}
		c.qbiPct = c.qbi
		cols = append(cols, c)
	}

	// Schedule C of Form 8995-A: a loss (and last year's carryforward) is
	// shared among the businesses with income, in proportion to it.
	loss := q.cf
	var pos int64
	for _, c := range cols {
		if c.qbi < 0 {
			loss += -c.qbi
		} else {
			pos += c.qbi
		}
	}
	netTotal := pos - loss
	if loss > 0 && len(cols) > 0 {
		share := min64(loss, pos)
		left := share
		var posCols []*col
		for _, c := range cols {
			if c.qbi > 0 {
				posCols = append(posCols, c)
			}
		}
		for i, c := range posCols {
			v := left
			if i < len(posCols)-1 {
				v = taxdata.MulDiv(share, c.qbi, pos)
			}
			c.loss = v
			left -= v
		}
		for _, c := range cols {
			k := "ws.8995ac." + c.key + "."
			wref := r.fref("Schedule C (Form 8995-A)", "Part I")
			if c.qbi < 0 {
				r.put(c.f, k+"qbi", c.qbi, ex("Qualified business loss", "Shared among the businesses with income; this business counts as 0.", wref))
				c.qbi = 0
			} else if c.loss > 0 {
				r.put(c.f, k+"loss", -c.loss, ex("Share of the losses", "The losses (and last year's carryforward) times this business's share of the qualified business income.", wref))
				c.qbi -= c.loss
			}
		}
		r.note(NoteUnsupported, "f8995a", "2", "Schedule C (Form 8995-A), which shares the qualified business losses among the businesses with income, is figured but not printed in this version.")
	}
	// A business whose qualified business income is zero or less after the
	// losses are shared brings no W-2 wages or property (Instructions for Form
	// 8995-A, Schedule C line 1 column (c), and lines 4 and 7).
	for _, c := range cols {
		if c.qbi <= 0 && (c.wages != 0 || c.ubia != 0) {
			c.wages, c.ubia, c.noLimits = 0, 0, true
		}
	}

	var l16 int64
	var partIIIUsed = map[*Form]bool{}
	for _, c := range cols {
		f, k := c.f, c.key
		b := c.qb.b
		r.text(f, "1"+k+".a", b.label())
		r.check(f, "1"+k+".b", c.sstb)
		r.text(f, "1"+k+".d", b.in.EIN)
		key := func(line string) string { return line + "." + k }
		l2 := r.put(f, key("2"), c.qbi, q.explainColumn(c.qb, c.f, k, c.qbiPct, c.loss, c.qbi, c.sstb, ref("2")))
		l3 := r.put(f, key("3"), mul(l2, rate), ex("20% of qualified business income", "Line 2 times "+sePct(rate)+".", ref("3"), ln("Line 2", seLineRef(f, key("2")), l2)))
		wagesEx := ex("W-2 wages of the business", "W-2 wages paid by the business (Schedule C line 26 when not given), times the applicable percentage for a specified service business.", ref("4"),
			ln("Schedule C line 26", seLineRef(b.form, "26"), b.form.Lines["26"]))
		if b.in.W2Wages != nil {
			wagesEx.Inputs = []ExplainInput{in("W-2 wages paid", *b.in.W2Wages)}
		}
		propEx := ex("Unadjusted basis of qualified property", "Cost of depreciable property still in its depreciation period, as entered (times the applicable percentage for a specified service business).", ref("7"), in("Unadjusted basis of qualified property", b.in.UBIA))
		if c.noLimits {
			wagesEx = ex("W-2 wages of the business", "0: the business's qualified business income on line 2 is zero or less after the losses are shared, so its W-2 wages do not count (Instructions for Form 8995-A, Schedule C).", ref("4"), ln("Line 2", seLineRef(f, key("2")), l2))
			propEx = ex("Unadjusted basis of qualified property", "0: the business's qualified business income on line 2 is zero or less after the losses are shared, so its property does not count (Instructions for Form 8995-A, Schedule C).", ref("7"), ln("Line 2", seLineRef(f, key("2")), l2))
		}
		l4 := r.put(f, key("4"), c.wages, wagesEx)
		l5 := r.put(f, key("5"), mul(l4, am.QBIWageRate.Value), ex("50% of W-2 wages", "Line 4 times "+sePct(am.QBIWageRate.Value)+".", ref("5"), ln("Line 4", seLineRef(f, key("4")), l4)))
		l6 := r.put(f, key("6"), mul(l4, am.QBIWagePartRate.Value), ex("25% of W-2 wages", "Line 4 times "+sePct(am.QBIWagePartRate.Value)+".", ref("6"), ln("Line 4", seLineRef(f, key("4")), l4)))
		l7 := r.put(f, key("7"), c.ubia, propEx)
		l8 := r.put(f, key("8"), mul(l7, am.QBIPropertyRate.Value), ex("2.5% of the property's unadjusted basis", "Line 7 times "+sePct(am.QBIPropertyRate.Value)+".", ref("8"), ln("Line 7", seLineRef(f, key("7")), l7)))
		l9 := r.put(f, key("9"), l6+l8, ex("25% of W-2 wages plus 2.5% of the property's unadjusted basis", "Add lines 6 and 8.", ref("9"), ln("Line 6", seLineRef(f, key("6")), l6), ln("Line 8", seLineRef(f, key("8")), l8)))
		l10 := r.put(f, key("10"), max64(l5, l9), ex("Wage and property amount", "The larger of line 5 or line 9.", ref("10"), ln("Line 5", seLineRef(f, key("5")), l5), ln("Line 9", seLineRef(f, key("9")), l9)))
		l11 := r.put(f, key("11"), min64(l3, l10), ex("W-2 wage and property limitation", "The smaller of line 3 or line 10.", ref("11"), ln("Line 3", seLineRef(f, key("3")), l3), ln("Line 10", seLineRef(f, key("10")), l10)))
		var l12 int64
		if !above && l10 < l3 {
			// Part III, phased-in reduction.
			partIIIUsed[f] = true
			l17 := r.put(f, key("17"), l3, ex("Line 3", "The amount from line 3.", ref("17"), ln("Line 3", seLineRef(f, key("3")), l3)))
			l18 := r.put(f, key("18"), l10, ex("Line 10", "The amount from line 10.", ref("18"), ln("Line 10", seLineRef(f, key("10")), l10)))
			l19 := r.put(f, key("19"), l17-l18, ex("Line 17 less line 18", "Subtract line 18 from line 17.", ref("19"), ln("Line 17", seLineRef(f, key("17")), l17), ln("Line 18", seLineRef(f, key("18")), -l18)))
			l25 := r.put(f, key("25"), taxdata.MulDiv(l19, phase, 10000), ex("Total phase-in reduction", "Line 19 times the phase-in percentage on line 24.", ref("25"), ln("Line 19", seLineRef(f, key("19")), l19)))
			l12 = r.put(f, key("26"), l17-l25, ex("Qualified business income after the phase-in reduction", "Line 17 less line 25.", ref("26"), ln("Line 17", seLineRef(f, key("17")), l17), ln("Line 25", seLineRef(f, key("25")), -l25)))
			r.put(f, key("12"), l12, ex("Phased-in reduction", "From line 26.", ref("12"), ln("Line 26", seLineRef(f, key("26")), l12)))
		}
		l13 := r.put(f, key("13"), max64(l11, l12), ex("Deduction before the patron reduction", "The larger of line 11 or line 12.", ref("13"), ln("Line 11", seLineRef(f, key("11")), l11), ln("Line 12", seLineRef(f, key("12")), l12)))
		l15 := r.put(f, key("15"), l13, ex("Qualified business income component", "Line 13 less line 14 (no cooperative patron reduction).", ref("15"), ln("Line 13", seLineRef(f, key("13")), l13)))
		l16 += l15
	}
	for f := range partIIIUsed {
		r.put(f, "20", q.ti, ex("Taxable income before the qualified business income deduction", "From Form 8995-A line 33.", ref("20"), ln("Line 33", "f8995a:33", q.ti)))
		r.put(f, "21", q.threshold, ex("Threshold", seUSD(q.threshold)+" for the filing status.", ref("21")))
		r.put(f, "22", q.ti-q.threshold, ex("Taxable income over the threshold", "Line 20 less line 21.", ref("22"), ln("Line 20", seLineRef(f, "20"), q.ti), ln("Line 21", seLineRef(f, "21"), -q.threshold)))
		r.put(f, "23", q.width, ex("Phase-in range", seUSD(q.width)+" for the filing status.", ref("23")))
		r.text(f, "24", sePct10000(phase))
	}

	// Part IV, on the first copy.
	f := r.formCopy("f8995a", 0, "")
	var colIn []ExplainInput
	for _, c := range cols {
		colIn = append(colIn, ln(c.qb.b.label(), seLineRef(c.f, "15."+c.key), c.f.Lines["15."+c.key]))
	}
	if len(cols) > 0 {
		r.put(f, "16.A", l16, ex("Total qualified business income component", "Add all amounts on line 15.", ref("16"), colIn...))
	}
	l27 := r.put(f, "27", l16, ex("Total qualified business income component", "From line 16.", ref("27"), ln("Line 16", seLineRef(f, "16.A"), l16)))
	l28, l29, _, l31 := q.reitLines(f, "Form 8995-A", "28", "29", "30", "31")
	l32 := r.put(f, "32", l27+l31, ex("Deduction before the income limitation", "Add lines 27 and 31.", ref("32"), ln("Line 27", "f8995a:27", l27), ln("Line 31", "f8995a:31", l31)))
	l33 := r.put(f, "33", q.ti, ex("Taxable income before the qualified business income deduction", "Form 1040 line 11a less the standard deduction or itemized deductions (before the 2026 limit), line 12f and the Schedule 1-A deductions; not below zero.", r.seInstr("Form 8995", "line 11"), q.tiInputs()...))
	l34 := r.put(f, "34", q.capital, ex("Net capital gain plus qualified dividends", "Form 1040 line 3a plus the net capital gain (nothing when zero or less).", r.seInstr("Form 8995", "line 12"), ln("Qualified dividends", "f1040:3a", r.qualifiedDivs), ln("Net capital gain", "", max0(r.netCapitalGain))))
	l35 := r.put(f, "35", max0(l33-l34), ex("Income for the limitation", "Line 33 less line 34; if zero or less, 0.", ref("35"), ln("Line 33", "f8995a:33", l33), ln("Line 34", "f8995a:34", -l34)))
	l36 := r.put(f, "36", mul(l35, rate), ex("Income limitation", "Line 35 times "+sePct(rate)+".", ref("36"), ln("Line 35", "f8995a:35", l35)))
	l37 := r.put(f, "37", min64(l32, l36), ex("Deduction before the cooperative deduction", "The smaller of line 32 or line 36.", ref("37"), ln("Line 32", "f8995a:32", l32), ln("Line 36", "f8995a:36", l36)))
	if l36 < l32 {
		r.note(NoteLimit, "f8995a", "37", fmt.Sprintf("The qualified business income deduction is limited to %s of taxable income less net capital gain and qualified dividends: %s instead of %s.", sePct(rate), seUSD(l36), seUSD(l32)))
	}
	l39 := l37 // line 38, the cooperative deduction of IRC 199A(g), is not covered
	ded := l39
	if r.y26() {
		r.put(f, "39", l39, ex("Deduction before the minimum deduction", "Add lines 37 and 38.", ref("39"), ln("Line 37", "f8995a:37", l37)))
		amount := func(qb *qbiBusiness) int64 {
			for _, c := range cols {
				if c.qb == qb {
					return c.qbiPct
				}
			}
			return 0
		}
		var l40 int64
		if m, why := q.minimum(l39, amount); m > 0 {
			l40 = r.put(f, "40", m, ex("Minimum deduction for active qualified business income", why, r.seInstr("Form 8995", "lines 16 and 17")))
			ded = m
		}
		inputs := []ExplainInput{ln("Line 39", "f8995a:39", l39)}
		if l40 != 0 {
			inputs = append(inputs, ln("Line 40", "f8995a:40", l40))
		}
		r.put(f, "41", ded, ex("Qualified business income deduction", "The larger of line 39 or line 40; it goes on Form 1040 line 13b.", ref("41"), inputs...))
		q.carryforwards(f, "ws.8995ac.carryforward", r.fref("Schedule C (Form 8995-A)", "Part I"), "42", min(netTotal, 0), l28+l29)
	} else {
		r.put(f, "39", l39, ex("Qualified business income deduction", "Add lines 37 and 38; it goes on Form 1040 line 13a.", ref("39"), ln("Line 37", "f8995a:37", l37)))
		q.carryforwards(f, "ws.8995ac.carryforward", r.fref("Schedule C (Form 8995-A)", "Part I"), "40", min(netTotal, 0), l28+l29)
	}
	// The copies are attached only when the form has something on it: a
	// business whose qualified business income counts (a specified service
	// business above the phase-in range has none), a loss or carryforward,
	// REIT dividends or a deduction.
	attach := ded != 0 || loss > 0 || l28 != 0 || l29 != 0
	for _, c := range cols {
		attach = attach || c.qbiPct != 0
	}
	if attach {
		for _, c := range cols {
			r.attach(c.f)
		}
		r.attach(f)
	} else {
		r.note(NoteLimit, "f8995a", "", "No business has qualified business income that counts, so there is no qualified business income deduction and Form 8995-A is not needed.")
	}
	return ded
}

// sePct10000 writes hundredths of a percent as the percent line 24 prints:
// 5000 -> "50", 8390 -> "83.9", 3733 -> "37.33".
func sePct10000(v int64) string {
	s := strconv.FormatInt(v/100, 10)
	if frac := v % 100; frac != 0 {
		if frac%10 == 0 {
			s += "." + strconv.FormatInt(frac/10, 10)
		} else {
			s += fmt.Sprintf(".%02d", frac)
		}
	}
	return s
}

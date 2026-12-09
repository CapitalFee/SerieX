package calc

import (
	"fmt"
	"strings"
	"time"

	"seriextax/internal/taxdata"
)

func init() {
	register(SlotRetirementIncome, "f8606", form8606Income)
	register(SlotIRADeduction, "f8606", form8606Settle)
}

// Form 8606 (nondeductible IRAs) decides the taxable part of IRA payouts
// (Form 1040 line 4b) with after-tax money: the pro-rata rule over all
// traditional, SEP and SIMPLE IRAs (Part I), Roth conversions (Part II) and
// Roth IRA payouts that are not qualified (Part III). It runs in two steps:
//
//   - SlotRetirementIncome, before the IRA deduction is known: when this
//     year's traditional contributions may not be deductible because of the
//     income limits and there are payouts, the taxable part comes from Pub.
//     590-B Worksheet 1-1, which counts every contribution as basis; it sets
//     the IRA deduction's income limit.
//   - SlotIRADeduction, right after the deduction: line 1 (nondeductible
//     contributions) is known, the form is completed by the Pub. 590-B steps
//     and written, and line 4b changes only when Form 8606 line 5 is below
//     the worksheet's nontaxable part (Pub. 590-B (2025), chapter 1,
//     "Reporting your nontaxable distribution on Form 8606", step 4).
//
// It also replaces the core's taxable IRA amount for every IRA payout:
// qualified charitable distributions count only from age 70 1/2 and up to the
// yearly limit, a one-time HSA funding distribution is not taxed, and a
// contribution taken back with its earnings by the due date (codes 8 and P,
// from traditional and Roth IRAs alike) is taxed on its earnings only, in the
// year the contribution was for (Instructions for Form 8606, "Return of IRA
// Contributions"): this year with code 8, last year with code P.

// iraPayout is one IRA payout of a person.
type iraPayout struct {
	i         int // position in Input.Retirement
	d         Retirement
	px        PayoutFacts
	kind      payoutKind
	rolled    int64 // cents
	net       int64 // traditional: the part on line 7 (or taxed outside it); cents
	inherited bool  // code 4: an inherited IRA, outside the person's own basis
	returned  bool  // codes 8 and P: a contribution taken back by the due date
	qualified bool  // Roth: a qualified distribution
	early     bool  // Roth: code J
}

// returnedThisYear reports a contribution for this year taken back with its
// earnings by the due date (code 8; code P is last year's).
func (p iraPayout) returnedThisYear() bool { return p.returned && hasCode(p.d.Codes, "8") }

// iraCalc is one person's IRA year and Form 8606.
type iraCalc struct {
	owner Owner
	facts IRAFacts
	pays  []iraPayout

	// Amounts in cents.
	tradGross, qcd, qcdAllowed, hfd, converted int64

	dist          int64 // Form 8606 line 7 before rounding
	outside       int64 // taxable traditional payouts outside line 7 (inherited IRAs)
	returnedTax   int64 // taxable earnings on returned contributions (code 8)
	rothGross     int64
	rothNonqual   int64 // Form 8606 line 19 before rounding
	rothEarlyPart int64 // the code J part of line 19
	tradContrib   int64 // this year's contributions (Input.Adjustments.IRA)
	rothContrib   int64
	tradSrc       string // a source of the traditional contributions, for the traces
	rothSrc       string // a source of the Roth contributions
	// This year's contributions taken back with their earnings by the due
	// date, which count as never made: the larger of the amount entered
	// (IRAFacts) and what code 8 Forms 1099-R show (box 1 less box 2a).
	tradReturned, rothReturned       int64
	tradReturnedSrc, rothReturnedSrc string

	worksheet bool // Pub. 590-B Worksheet 1-1 decides the taxable part
	partI     bool
	partII    bool
	partIII   bool
	linesSet  bool // lines 6-12 were figured (not left blank)
	capped    bool // lines 11-12 were held to line 5 (ratio rounding)

	// Form 8606 lines in whole dollars; ratio is line 10 in thousandths.
	l1, l2, l3, l4, l5, l6, l7, l8, l9, ratio, l11, l12, l13, l14, l15a, l15c int64

	l16, l17, l18 int64

	l19, l20, l21, l22, l23, l24, l25a, l25c int64

	// ws holds Worksheet 1-1 lines 1-11 (ws[7] is its ratio in thousandths).
	ws [12]int64

	taxableCents int64 // what goes on line 4b for this person
	plain        bool  // no Form 8606 math: the taxable part is in cents
}

// tradKept and rothKept are this year's contributions that count (cents): a
// contribution taken back with its earnings by the due date is treated as
// never made (Instructions for Form 8606, "Return of IRA Contributions";
// Instructions for Form 5329, lines 15 and 23).
func (c *iraCalc) tradKept() int64 { return max0(c.tradContrib - c.tradReturned) }
func (c *iraCalc) rothKept() int64 { return max0(c.rothContrib - c.rothReturned) }

// keptIn lists this year's contributions of one kind for an explanation, with
// the part taken back by the due date as a negative amount.
func keptIn(label string, contrib, returned int64, src, returnedSrc string) []ExplainInput {
	ins := []ExplainInput{{Label: label, Cents: contrib, Src: src}}
	if back := min64(returned, contrib); back > 0 {
		ins = append(ins, ExplainInput{Label: "Taken back with its earnings by the due date (entered, or box 1 less box 2a of a code 8 Form 1099-R)", Cents: -back, Src: returnedSrc})
	}
	return ins
}

// iraPlan figures every person's IRA payouts and Form 8606 without writing
// anything. final says the IRA deduction is known (the second step).
func (r *ret) iraPlan(final bool) map[Owner]*iraCalc {
	out := map[Owner]*iraCalc{}
	get := func(o Owner) *iraCalc {
		c := out[o]
		if c == nil {
			c = &iraCalc{owner: o, facts: r.iraFacts(o)}
			out[o] = c
		}
		return c
	}
	for i, d := range r.in.Retirement {
		kind := classifyPayout(d)
		if kind == payoutPlan {
			continue
		}
		c := get(ownerOf(d.Owner))
		codes := strings.ToUpper(d.Codes)
		p := iraPayout{i: i, d: d, px: r.payoutFacts(i), kind: kind, rolled: rolledOver(d)}
		p.returned = hasCode(codes, "8") || hasCode(codes, "P")
		if p.returned {
			// A contribution taken back by the due date, from a traditional
			// IRA or a Roth IRA (codes J8 and JP): not on Form 8606 (lines 7
			// and 19); its earnings in box 2a are income this year with code
			// 8, last year with code P.
			if kind == payoutRoth {
				c.rothGross += d.Gross.Cents
				p.early = hasCode(codes, "J")
			} else {
				c.tradGross += d.Gross.Cents
			}
			if p.returnedThisYear() {
				// Box 1 less the earnings is the contribution taken back.
				earnings := max0(d.Taxable.Cents)
				c.returnedTax += earnings
				back, src := max0(d.Gross.Cents-earnings), &c.tradReturnedSrc
				if kind == payoutRoth {
					c.rothReturned += back
					src = &c.rothReturnedSrc
				} else {
					c.tradReturned += back
				}
				if *src == "" {
					*src = d.Gross.Src
				}
			}
			c.pays = append(c.pays, p)
			continue
		}
		if kind == payoutRoth {
			c.rothGross += d.Gross.Cents
			p.qualified = hasCode(codes, "Q") || (hasCode(codes, "T") && c.facts.FirstRothYear != 0 && c.facts.FirstRothYear <= r.year-5)
			p.early = hasCode(codes, "J")
			if !p.qualified {
				nq := max0(d.Gross.Cents - p.rolled)
				c.rothNonqual += nq
				if p.early {
					c.rothEarlyPart += nq
				}
			}
			c.pays = append(c.pays, p)
			continue
		}
		c.tradGross += d.Gross.Cents
		p.inherited = hasCode(codes, "4")
		c.qcd += d.QCD.Cents
		c.hfd += p.px.HSAFunding.Cents
		c.converted += p.px.ConvertedToRoth.Cents
		p.net = max0(d.Gross.Cents - p.rolled - d.QCD.Cents - p.px.HSAFunding.Cents - p.px.ConvertedToRoth.Cents)
		if p.inherited {
			c.outside += p.net
		} else {
			c.dist += p.net
		}
		c.pays = append(c.pays, p)
	}
	for _, x := range r.in.Adjustments.IRA {
		c := get(ownerOf(x.Owner))
		c.tradContrib += x.Traditional.Cents
		c.rothContrib += x.Roth.Cents
		if c.tradSrc == "" {
			c.tradSrc = x.Traditional.Src
		}
		if c.rothSrc == "" {
			c.rothSrc = x.Roth.Src
		}
	}
	for _, x := range r.in.OtherTaxForms.IRAs {
		get(ownerOf(x.Owner))
	}
	for _, c := range out {
		// What was entered as taken back, when more than the Forms 1099-R
		// show (for example a return made next year, by the due date).
		if a := c.facts.ExcessTraditionalWithdrawn; a.Cents > c.tradReturned {
			c.tradReturned, c.tradReturnedSrc = a.Cents, a.Src
		}
		if a := c.facts.ExcessRothWithdrawn; a.Cents > c.rothReturned {
			c.rothReturned, c.rothReturnedSrc = a.Cents, a.Src
		}
	}
	for _, c := range out {
		r.figure8606(c, final)
	}
	return out
}

// qcdAllowed is the part of a person's qualified charitable distributions
// that counts: the owner must be 70 1/2 by the end of the year (the date of
// each gift is not entered) and the total stays within the yearly limit.
func (r *ret) qcdAllowed(c *iraCalc) int64 {
	if c.qcd <= 0 {
		return 0
	}
	p := r.person(c.owner)
	if p == nil || !reachedAgeBy(p.BirthDate, 70, 6, time.Date(r.year, 12, 31, 0, 0, 0, 0, time.UTC)) {
		return 0
	}
	return min64(c.qcd, r.otherTax().QCDLimit.V*100)
}

// iraIncomeLimited reports whether a person's IRA deduction can shrink with
// income (the person, or on a joint or separate return the spouse, is
// covered by a workplace plan), the same test the core's IRA deduction uses.
func (r *ret) iraIncomeLimited(o Owner) bool {
	covered := func(x Owner) bool {
		p := r.person(x)
		if p != nil && p.CoveredByPlan {
			return true
		}
		if x == Spouse && r.st != taxdata.MFJ {
			return false
		}
		for _, w := range r.in.W2s {
			if w.RetirementPlan && ownerOf(w.Owner) == x {
				return true
			}
		}
		return false
	}
	you := covered(Taxpayer)
	sp := r.in.Spouse != nil && covered(Spouse)
	if r.st != taxdata.MFJ && r.st != taxdata.MFS {
		sp = false
	}
	mine, other := you, sp
	if o == Spouse {
		mine, other = sp, you
	}
	switch {
	case r.st == taxdata.MFS && !r.in.LivedApartAllYear && (mine || other):
		return true
	case (r.st == taxdata.MFJ || r.st == taxdata.QSS) && mine:
		return true
	case r.st == taxdata.MFJ && other:
		return true
	}
	return mine
}

// iraColumn is the person's column key in the core's IRA worksheet lines.
func iraColumn(o Owner) string {
	if o == Spouse {
		return "spouse"
	}
	return "you"
}

// iraLimit is the person's IRA contribution limit for the year (with the
// catch-up from age 50), as the core's IRA deduction figures it.
func (r *ret) iraLimit(o Owner) int64 {
	adj := r.td.Adjustments
	limit := usd(adj.IRALimit.Value)
	if p := r.person(o); p != nil && r.ageAtYearEnd(p.BirthDate) >= 50 {
		limit += usd(adj.IRACatchUp.Value)
	}
	return limit
}

// figure8606 fills c's Form 8606 lines and its taxable amount.
func (r *ret) figure8606(c *iraCalc, final bool) {
	o := c.owner
	c.qcdAllowed = r.qcdAllowed(c)
	// A gift the rules do not allow as a charitable distribution is an
	// ordinary payout.
	c.dist += c.qcd - c.qcdAllowed

	// Line 1: nondeductible contributions. Before the deduction is known it
	// is zero (Worksheet 1-1 covers the case where it matters); after, it is
	// the smaller of IRA Deduction Worksheet lines 10 and 11 less line 12
	// (Instructions for Form 8606, line 1).
	if final && c.tradKept() > 0 {
		col := iraColumn(o)
		comp := r.f1040.Lines["ws.ira."+col+".10"]
		ded := r.f1040.Lines["ws.ira."+col+".12"]
		l11 := min64(dollars(c.tradKept()), r.iraLimit(o))
		c.l1 = max0(min64(comp, l11) - ded)
	}
	c.l2 = dollars(c.facts.Basis.Cents)
	c.l3 = c.l1 + c.l2
	c.l7 = dollars(c.dist)
	c.l8 = dollars(c.converted)
	hasPayout := c.l7 > 0 || c.l8 > 0
	c.partI = c.l1 > 0 || (hasPayout && c.l2 > 0)
	c.partII = c.l8 > 0
	c.worksheet = c.tradKept() > 0 && hasPayout && r.iraIncomeLimited(o)

	if c.worksheet {
		// Pub. 590-B (2025) Worksheet 1-1, with every contribution for the
		// year counted as basis. Line 5 here leaves out qualified charitable
		// and HSA funding distributions, which Form 8606 line 7 also leaves
		// out.
		w := &c.ws
		w[1] = c.l2
		w[2] = dollars(c.tradKept())
		w[3] = w[1] + w[2]
		w[4] = dollars(c.facts.YearEndValue.Cents)
		w[5] = c.l7 + c.l8
		w[6] = w[4] + w[5]
		w[7] = ratio3(w[3], w[6])
		// The rounded ratio can carry the nontaxable part a few dollars past
		// the basis; it never exceeds it.
		w[8] = min64(mulFrac(w[5], w[7], 1000), w[3])
		w[9] = w[5] - w[8]
		if w[5] > 0 {
			w[10] = mulFrac(w[9], c.l8, w[5])
		}
		w[11] = w[9] - w[10]
		c.partI = c.partI || w[3] > 0
	}

	switch {
	case !c.partI:
		// No basis: every payout on line 7 is taxable; a conversion is
		// taxable in full on Part II.
		c.l16, c.l17, c.l18 = c.l8, 0, c.l8
		c.plain = true
	case c.worksheet && !final:
		c.l15a, c.l15c = c.ws[11], c.ws[11]
		c.l16, c.l17, c.l18 = c.l8, c.l8-c.ws[10], c.ws[10]
	default:
		c.l4 = 0
		if after := dollars(c.facts.ContributionsAfterYearEnd.Cents); after > 0 && c.l1 > 0 {
			// Contributions made during the year count as the nondeductible
			// ones first, so as much basis as possible is used this year
			// (Instructions for Form 8606, line 4, allows either order).
			total := dollars(c.tradKept())
			c.l4 = max0(c.l1 - (total - min64(after, total)))
		}
		c.l5 = c.l3 - c.l4
		if !hasPayout {
			c.l14 = c.l3
			break
		}
		if c.worksheet && c.l5 >= c.ws[8] {
			// Pub. 590-B steps 5-8: lines 6-12 stay blank and the worksheet's
			// amounts are used.
			c.l13 = c.ws[8]
			c.l14 = c.l3 - c.l13
			c.l15a, c.l15c = c.ws[11], c.ws[11]
			c.l16 = c.l8
			c.l17 = c.l8 - c.ws[10]
			c.l18 = c.ws[10]
			break
		}
		c.linesSet = true
		c.l6 = dollars(c.facts.YearEndValue.Cents)
		c.l9 = c.l6 + c.l7 + c.l8
		c.ratio = ratio3(c.l5, c.l9)
		c.l11 = mulFrac(c.l8, c.ratio, 1000)
		c.l12 = mulFrac(c.l7, c.ratio, 1000)
		if c.l11+c.l12 > c.l5 {
			// The ratio is rounded to three decimals, which can carry the
			// nontaxable part a few dollars past the basis that can come
			// out; it is held to that basis (line 5), as exact arithmetic
			// would be.
			c.l11 = min64(c.l11, c.l5)
			c.l12 = c.l5 - c.l11
			c.capped = true
		}
		c.l13 = c.l11 + c.l12
		c.l14 = c.l3 - c.l13
		c.l15a = c.l7 - c.l12
		c.l15c = c.l15a
		c.l16, c.l17, c.l18 = c.l8, c.l11, c.l8-c.l11
	}

	// Part III: Roth IRA payouts that are not qualified.
	c.l19 = dollars(c.rothNonqual)
	if c.l19 > 0 {
		c.partIII = true
		room := max0(10000 - dollars(c.facts.FirstHomeUsed.Cents))
		c.l20 = min64(dollars(c.facts.FirstHomeExpenses.Cents), room, c.l19)
		c.l21 = max0(c.l19 - c.l20)
		c.l22 = dollars(c.facts.RothBasis.Cents + c.rothKept())
		if c.l21 > 0 {
			c.l23 = max0(c.l21 - c.l22)
			if c.l23 > 0 {
				c.l24 = dollars(c.facts.RothConversionBasis.Cents) + c.l16
				c.l25a = max0(c.l23 - c.l24)
				c.l25c = c.l25a
			}
		}
	}

	// Line 4b for the person.
	taxable := c.outside + c.returnedTax
	if c.plain {
		taxable += c.dist + c.converted
	} else {
		taxable += (c.l15c + c.l18) * 100
	}
	c.taxableCents = taxable + c.l25c*100
}

// needed reports whether the person must file Form 8606 (Instructions for
// Form 8606, Who Must File): nondeductible contributions, traditional IRA
// payouts with basis, a conversion, or a Roth IRA payout that is not
// qualified.
func (c *iraCalc) needed() bool {
	return c.l1 > 0 || ((c.l7 > 0 || c.l8 > 0) && c.l3 > 0) || c.partII || c.partIII
}

// form8606Income is the first step: it checks the input, figures the
// provisional taxable IRA amount and replaces the core's line 4b amount.
func form8606Income(r *ret) error {
	if err := r.validOtherTaxForms(); err != nil {
		return err
	}
	plan := r.iraPlan(false)
	r.setIRATaxable(plan, false)
	return nil
}

// form8606Settle is the second step, run once the IRA deduction is known: it
// completes Form 8606 for each person, attaches the forms the return needs
// and settles line 4b.
func form8606Settle(r *ret) error {
	plan := r.iraPlan(true)
	for _, o := range r.owners() {
		if c := plan[o]; c != nil {
			r.write8606(c)
		}
	}
	r.setIRATaxable(plan, true)
	return nil
}

// setIRATaxable puts the taxable IRA amount on line 4b (through
// r.taxableIRACents before the core writes line 4b, and directly in the
// second step), with line 4a and its check boxes.
func (r *ret) setIRATaxable(plan map[Owner]*iraCalc, final bool) {
	var taxable, gross, hfd int64
	var ins, grossIn []ExplainInput
	// Line 4a shows the total even when all of it is taxable after a
	// rollover, a Roth IRA payout, a conversion, after-tax money, a
	// contribution taken back, or a charitable or HSA funding distribution
	// (Instructions for Form 1040, lines 4a and 4b, exceptions 1 to 4).
	total := false
	for _, o := range r.owners() {
		c := plan[o]
		if c == nil {
			continue
		}
		taxable += c.taxableCents
		gross += c.tradGross + c.rothGross
		hfd += c.hfd
		total = total || c.rothGross > 0 || c.converted > 0 || (c.l3 > 0 && c.tradGross > 0) || c.qcdAllowed > 0 || c.hfd > 0
		who := r.name(o)
		for _, p := range c.pays {
			total = total || p.rolled > 0 || p.returned
			ins = append(ins, in("1099-R box 1, "+p.d.Payer, p.d.Gross))
			grossIn = append(grossIn, in("1099-R box 1, "+p.d.Payer, p.d.Gross))
			if p.rolled > 0 {
				ins = append(ins, in("Rolled over, "+p.d.Payer, Amount{Cents: -p.rolled, Src: p.d.RolledOver.Src}))
			}
			if p.px.ConvertedToRoth.Cents > 0 {
				ins = append(ins, in("Converted to a Roth IRA (Form 8606 line 16), "+p.d.Payer, Amount{Cents: -p.px.ConvertedToRoth.Cents, Src: p.px.ConvertedToRoth.Src}))
			}
			if p.px.HSAFunding.Cents > 0 {
				ins = append(ins, in("Moved to an HSA (HSA funding distribution), "+p.d.Payer, Amount{Cents: -p.px.HSAFunding.Cents, Src: p.px.HSAFunding.Src}))
			}
			switch {
			case p.returnedThisYear():
				ins = append(ins, in("Contribution taken back by the due date, taxed on its earnings only (box 2a), "+p.d.Payer, Amount{Cents: -(p.d.Gross.Cents - max0(p.d.Taxable.Cents)), Src: p.d.Taxable.Src}))
			case p.returned:
				ins = append(ins, in("Last year's contribution taken back (code P; its earnings belong on last year's return), "+p.d.Payer, Amount{Cents: -p.d.Gross.Cents, Src: p.d.Gross.Src}))
			}
		}
		if c.qcdAllowed > 0 {
			ins = append(ins, ExplainInput{Label: "Qualified charitable distributions, " + who, Cents: -c.qcdAllowed})
		}
		if !c.plain && c.needed() {
			ins = append(ins, ln("Taxable traditional IRA payouts (Form 8606 line 15c), "+who, "f8606:15c", c.l15c), ln("Taxable conversions (Form 8606 line 18), "+who, "f8606:18", c.l18))
		}
		if c.partIII {
			ins = append(ins, ln("Taxable Roth IRA payouts (Form 8606 line 25c), "+who, "f8606:25c", c.l25c))
		}
	}
	f := r.f1040
	ref := r.iref("Instructions for Form 1040, lines 4a and 4b")
	if gross != 0 && (taxable != gross || total) && r.l4a == 0 {
		r.l4a = r.put(f, "4a", dollars(gross), ex("IRA distributions", "Total of Form 1099-R box 1 for IRAs (Roth IRAs too). It is shown when part of it is not taxed, or when the payouts include a rollover, a Roth IRA payout, a conversion, after-tax money, a contribution taken back, or a charitable or HSA funding distribution (exceptions 1 to 4).", ref, grossIn...))
	}
	if hfd > 0 {
		r.check(f, "4c.other", true)
		r.text(f, "4c.other_text", "HFD")
	}
	r.taxableIRACents = taxable
	r.iraIn = ins
	if !final {
		return
	}
	if gross != 0 && taxable == gross && !total && r.l4a != 0 {
		// Fully taxable after all, with none of the exceptions: line 4b
		// alone (Instructions for Form 1040, lines 4a and 4b).
		delete(f.Lines, "4a")
		delete(f.Explain, "4a")
		r.l4a = 0
	}
	if d := dollars(taxable); d != r.l4b || f.Lines["4b"] != d {
		r.l4b = r.put(f, "4b", d, ex("Taxable IRA distributions", "IRA distributions less rollovers, qualified charitable distributions, HSA funding, the after-tax part figured on Form 8606, and contributions taken back by the due date (only their earnings are taxed).", ref, ins...))
	}
}

// write8606 writes a person's Form 8606 and attaches it when the person must
// file it (Instructions for Form 8606, Who Must File), and adds the notes.
func (r *ret) write8606(c *iraCalc) {
	o := c.owner
	who := r.name(o)
	if c.qcd > c.qcdAllowed {
		r.note(NoteLimit, "f1040", "4b", fmt.Sprintf("%s of the qualified charitable distributions of %s is taxed: a charitable distribution must come from an IRA owner 70 1/2 or older, up to %s a year.", dollarsText(dollars(c.qcd-c.qcdAllowed)), who, dollarsText(r.otherTax().QCDLimit.V)))
	}
	for _, p := range c.pays {
		if p.returned && !p.returnedThisYear() {
			r.note(NoteAssumption, "f1040", "4b", fmt.Sprintf("The 1099-R from %s (code P) returns an excess contribution whose earnings are taxed in the year before; SerieX leaves them out of this year.", p.d.Payer))
		}
		if p.inherited && p.kind == payoutTraditional {
			r.note(NoteAssumption, "f8606", "", fmt.Sprintf("The 1099-R from %s (code 4) is from an inherited IRA. Its basis is kept apart from %s's own IRAs; SerieX taxes it in full (the person who died had no after-tax money in it).", p.d.Payer, who))
		}
		if p.kind == payoutRoth && !p.qualified && !p.returned && hasCode(strings.ToUpper(p.d.Codes), "T") && c.facts.FirstRothYear == 0 {
			r.note(NoteReview, "f8606", "19", fmt.Sprintf("The Roth IRA payout from %s (code T) is treated as not qualified because the year of %s's first Roth IRA contribution or conversion is not entered. From the fifth year after that year, such a payout is tax-free; enter the year from your records.", p.d.Payer, who))
		}
	}
	if c.l25c > 0 && c.facts.RothBasis.Cents == 0 && c.facts.RothConversionBasis.Cents == 0 && c.rothKept() == 0 && c.l16 == 0 {
		r.note(NoteReview, "f8606", "22", fmt.Sprintf("All of %s's Roth IRA payouts are taxed as earnings (Form 8606 line 25c) because no Roth contributions or conversions not yet taken out are entered (lines 22 and 24). Only the earnings are taxed: enter those amounts from your records.", who))
	}
	if !c.needed() {
		return
	}
	f := r.formCopy("f8606", 0, string(o))
	r.attach(f)
	// The payouts behind lines 7, 8, 16 and 19, with their document boxes.
	var distIn, convIn, rothIn []ExplainInput
	for _, p := range c.pays {
		switch {
		case p.kind == payoutRoth && !p.qualified && !p.returned:
			rothIn = append(rothIn, in("Roth IRA payout less rollovers, "+p.d.Payer, Amount{Cents: max0(p.d.Gross.Cents - p.rolled), Src: p.d.Gross.Src}))
		case p.kind == payoutTraditional && !p.returned && !p.inherited:
			if p.net > 0 {
				distIn = append(distIn, in("Payout less rollovers, charity, HSA funding and conversion, "+p.d.Payer, Amount{Cents: p.net, Src: p.d.Gross.Src}))
			}
			if p.px.ConvertedToRoth.Cents > 0 {
				convIn = append(convIn, in("Converted to a Roth IRA, "+p.d.Payer, p.px.ConvertedToRoth))
			}
		}
	}
	if c.qcd > c.qcdAllowed {
		distIn = append(distIn, ExplainInput{Label: "Charitable gifts that do not qualify as charitable distributions", Cents: c.qcd - c.qcdAllowed})
	}
	line := func(k string, v int64) ExplainInput { return ln("Line "+k, "f8606:"+k, v) }
	ref := func(line string) string { return r.fref("Form 8606", "line "+line) }
	put := func(line string, v int64, label, formula string, inputs ...ExplainInput) int64 {
		return r.put(f, line, v, ex(label, formula, ref(line), inputs...))
	}
	if c.partI {
		col := iraColumn(o)
		in1 := append(keptIn("Traditional IRA contributions", c.tradContrib, c.tradReturned, c.tradSrc, c.tradReturnedSrc),
			ln("IRA deduction of "+who, "f1040:ws.ira."+col+".12", -r.f1040.Lines["ws.ira."+col+".12"]))
		put("1", c.l1, "Nondeductible contributions", "The smaller of compensation or the traditional IRA contributions (up to the limit; those taken back by the due date do not count), less the IRA deduction (IRA Deduction Worksheet lines 10 and 11 less line 12).", in1...)
		put("2", c.l2, "Basis in traditional IRAs", "After-tax money from last year's Form 8606 line 14.", in("Basis at the end of last year", c.facts.Basis))
		put("3", c.l3, "Total basis", "Add lines 1 and 2.", line("1", c.l1), line("2", c.l2))
		if c.l7 == 0 && c.l8 == 0 {
			put("14", c.l14, "Basis carried to next year", "No payout or conversion this year: the amount from line 3.", line("3", c.l3))
		} else {
			put("4", c.l4, "Contributions made after the year ended", "The nondeductible contributions on line 1 made from January 1 to April 15 of next year (this year's contributions are treated as the nondeductible ones first).", in("Contributions made after December 31", c.facts.ContributionsAfterYearEnd))
			put("5", c.l5, "Basis that can come out this year", "Line 3 less line 4.", line("3", c.l3), line("4", -c.l4))
			if c.linesSet {
				put("6", c.l6, "Value of all traditional IRAs on December 31", "Including SEP and SIMPLE IRAs and outstanding rollovers.", in("Year-end value", c.facts.YearEndValue))
				put("7", c.l7, "Distributions from traditional IRAs", "Payouts less rollovers, conversions, qualified charitable and HSA funding distributions and returned contributions.", distIn...)
				put("8", c.l8, "Amount converted to Roth IRAs", "Also on line 16.", convIn...)
				put("9", c.l9, "Total", "Add lines 6, 7 and 8.", line("6", c.l6), line("7", c.l7), line("8", c.l8))
				whole, frac := c.ratio/1000, c.ratio%1000
				r.text(f, "10.whole", fmt.Sprint(whole))
				r.text(f, "10.decimal", fmt.Sprintf("%03d", frac))
				put("ws.ratio", c.ratio, "Nontaxable share, in thousandths", "Line 5 divided by line 9, rounded to three decimals (1.000 at most); line 10 of the form.")
				how11, how12 := "Line 8 times line 10.", "Line 7 times line 10."
				if c.capped {
					how11 += " Lines 11 and 12 together are held to line 5 (the rounded ratio would go past it)."
					how12 += " Lines 11 and 12 together are held to line 5 (the rounded ratio would go past it)."
				}
				put("11", c.l11, "Nontaxable part of the conversion", how11, line("8", c.l8))
				put("12", c.l12, "Nontaxable part of the other distributions", how12, line("7", c.l7))
			}
			// On the Pub. 590-B path (line 5 at least Worksheet 1-1 line 8),
			// lines 6 to 12 stay blank (step 5), line 13 takes worksheet line
			// 8 (step 6) and line 15a worksheet line 11, which is its line 9
			// when nothing was converted (step 8).
			ws := !c.linesSet && c.worksheet
			how13, in13 := "Add lines 11 and 12.", []ExplainInput{line("11", c.l11), line("12", c.l12)}
			how15a, in15a := "Line 7 less line 12.", []ExplainInput{line("7", c.l7), line("12", -c.l12)}
			if ws {
				how13 = "Line 8 of Pub. 590-B Worksheet 1-1 (lines 6-12 stay blank because line 5 is at least that amount)."
				in13 = []ExplainInput{ln("Worksheet 1-1 line 8", "f8606:ws.590b.8", c.ws[8])}
				how15a = "Line 11 of Pub. 590-B Worksheet 1-1 (the taxable part of the payouts other than conversions; its line 9 when nothing was converted)."
				in15a = []ExplainInput{ln("Worksheet 1-1 line 11", "f8606:ws.590b.11", c.ws[11])}
			}
			put("13", c.l13, "Nontaxable part of all distributions", how13, in13...)
			put("14", c.l14, "Basis carried to next year", "Line 3 less line 13.", line("3", c.l3), line("13", -c.l13))
			if c.l7 > 0 {
				put("15a", c.l15a, "Taxable part of the distributions", how15a, in15a...)
				put("15c", c.l15c, "Taxable amount", "Line 15a less line 15b (no qualified disaster distributions); it goes on Form 1040 line 4b.", line("15a", c.l15a))
			}
		}
		if c.worksheet {
			wref := "Pub. 590-B (2025), Worksheet 1-1 (contributions that may not be deductible)"
			w := func(i int) ExplainInput {
				return ln(fmt.Sprintf("Worksheet line %d", i), fmt.Sprintf("f8606:ws.590b.%d", i), c.ws[i])
			}
			rows := []struct {
				label, how string
				inputs     []ExplainInput
			}{
				{},
				{"Basis at the end of last year", "Last year's Form 8606 line 14.", []ExplainInput{in("Basis at the end of last year", c.facts.Basis)}},
				{"Contributions for the year", "Every traditional IRA contribution for the year, deductible or not (not those taken back by the due date).", keptIn("Traditional IRA contributions", c.tradContrib, c.tradReturned, c.tradSrc, c.tradReturnedSrc)},
				{"Add lines 1 and 2", "Line 1 plus line 2.", []ExplainInput{w(1), w(2)}},
				{"Value of traditional IRAs on December 31", "Including SEP and SIMPLE IRAs and outstanding rollovers.", []ExplainInput{in("Year-end value", c.facts.YearEndValue)}},
				{"Distributions and conversions", "The year's traditional IRA payouts (less rollovers, charitable and HSA funding distributions and contributions taken back) plus the amounts converted.", append(append([]ExplainInput(nil), distIn...), convIn...)},
				{"Add lines 4 and 5", "Line 4 plus line 5.", []ExplainInput{w(4), w(5)}},
				{"Nontaxable share, in thousandths", "Line 3 divided by line 6, rounded to three decimals (1.000 at most).", []ExplainInput{w(3), w(6)}},
				{"Nontaxable part", "Line 5 times line 7 (never more than line 3).", []ExplainInput{w(5), w(7)}},
				{"Taxable part before conversions", "Line 5 less line 8.", []ExplainInput{w(5), ln("Worksheet line 8", "f8606:ws.590b.8", -c.ws[8])}},
				{"Taxable part of the conversions", "Line 9 times the conversions (Form 8606 line 16) over line 5.", []ExplainInput{w(9), line("16", c.l16), w(5)}},
				{"Taxable part of the other distributions", "Line 9 less line 10.", []ExplainInput{w(9), ln("Worksheet line 10", "f8606:ws.590b.10", -c.ws[10])}},
			}
			for i := 1; i <= 11; i++ {
				r.put(f, fmt.Sprintf("ws.590b.%d", i), c.ws[i], ex(rows[i].label, rows[i].how+" Pub. 590-B Worksheet 1-1 line "+fmt.Sprint(i)+".", wref, rows[i].inputs...))
			}
		}
		if c.l7+c.l8 > 0 && c.l3 > 0 && c.facts.YearEndValue.Cents == 0 {
			// Zero and a blank value look the same, so the note fits both: an
			// empty account is right after a back-door Roth conversion.
			r.note(NoteReview, "f8606", "6", fmt.Sprintf("Form 8606 counts %s's traditional IRAs as empty on December 31 (no year-end value is entered), which makes more of this year's payouts tax-free. If they held money then, enter the value from the December statement.", who))
		}
	}
	if c.partII {
		put("16", c.l16, "Amount converted", "The net amount converted from traditional IRAs to Roth IRAs.", convIn...)
		how17, in17 := "Line 11 (the after-tax part of the conversion).", []ExplainInput{line("11", c.l11)}
		if !c.partI {
			how17, in17 = "No after-tax money in traditional IRAs: zero.", nil
		} else if !c.linesSet && c.worksheet {
			how17, in17 = "The conversion's share of line 8 of Pub. 590-B Worksheet 1-1.", []ExplainInput{ln("Worksheet 1-1 line 8", "f8606:ws.590b.8", c.ws[8])}
		}
		put("17", c.l17, "Basis in the conversion", how17, in17...)
		put("18", c.l18, "Taxable conversion", "Line 16 less line 17; it goes on Form 1040 line 4b.", line("16", c.l16), line("17", -c.l17))
	}
	if c.partIII {
		put("19", c.l19, "Roth IRA distributions that are not qualified", "Codes J and T payouts (T only before the 5-year period is met), less rollovers; contributions taken back by the due date (codes J8 and JP) are left out.", rothIn...)
		if c.l20 != 0 {
			put("20", c.l20, "First-time homebuyer expenses", "At most $10,000 for life, less what was used before.", in("First-time homebuyer expenses", c.facts.FirstHomeExpenses))
		}
		put("21", c.l21, "Payouts less first-home expenses", "Line 19 less line 20, not below zero.", line("19", c.l19), line("20", -c.l20))
		in22 := append([]ExplainInput{in("Roth contribution basis at the end of last year", c.facts.RothBasis)},
			keptIn("Roth contributions for the year", c.rothContrib, c.rothReturned, c.rothSrc, c.rothReturnedSrc)...)
		put("22", c.l22, "Basis in Roth IRA contributions", "Regular Roth contributions not taken out before, plus this year's (not those taken back by the due date, which count as never made).", in22...)
		if c.l21 > 0 {
			put("23", c.l23, "Payouts beyond regular contributions", "Line 21 less line 22, not below zero: what comes out of conversions and earnings.", line("21", c.l21), line("22", -c.l22))
			if c.l23 > 0 {
				put("24", c.l24, "Basis in conversions and rollovers", "Conversions not taken out before, plus this year's (line 16).", in("Conversion basis at the end of last year", c.facts.RothConversionBasis), line("16", c.l16))
				put("25a", c.l25a, "Earnings taken out", "Line 23 less line 24, not below zero.", line("23", c.l23), line("24", -c.l24))
				put("25c", c.l25c, "Taxable amount", "Line 25a less line 25b (no qualified disaster distributions); it goes on Form 1040 line 4b.", line("25a", c.l25a))
			}
		}
	}
}

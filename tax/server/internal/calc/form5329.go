package calc

import (
	"fmt"
	"sort"
	"strings"
	"time"

	"seriextax/internal/taxdata"
)

func init() { register(SlotOtherTaxes, "f5329", form5329) }

// form5329 figures Form 5329 for each person: the 10% additional tax on early
// distributions with its exceptions (25% for SIMPLE IRA payouts in the first
// two years; Part I), the 6% tax on excess contributions to traditional IRAs,
// Roth IRAs and health savings accounts (Parts III, IV and VII), and the tax
// on a missed required minimum distribution (25%, or 10% when corrected in
// time; Part IX). It sets r.form5329Tax (Schedule 2 line 8; 2026 line 5),
// r.form5329Excess (2025 line 8; 2026 line 18) and r.form5329Filed. When the
// only issue is 10% of the whole taxable part of code-1 payouts, no Form
// 5329 is needed: the core's shortcut puts the tax straight on Schedule 2
// and checks its box (Instructions for Form 5329, Who Must File). Education and ABLE
// accounts (Parts II, V, VIII), Archer MSAs (Part VI) and Trump accounts
// (2026 Parts X and XI) are not covered.
func form5329(r *ret) error {
	plan := r.iraPlan(true)
	ot := r.otherTax()
	medicalRoom := max0(r.in.Itemized.Medical.Cents - mul(r.agi, r.td.Itemized.MedicalFloor.Value)*100)
	var tax, excise int64
	var forms []*Form
	// shortcut: the core's shortcut figures the same tax. Every form needed
	// holds only 10% of code 1 payouts, and every code 1 payout the shortcut
	// counts, including those Part I leaves out, has the amount the shortcut
	// takes.
	shortcut := true
	for _, o := range r.owners() {
		c := plan[o]
		if c == nil {
			c = &iraCalc{owner: o, facts: r.iraFacts(o)}
		}
		f := r.formCopy("f5329", 0, string(o))
		t, e, filed, plain, matches := r.figure5329(f, c, ot, &medicalRoom)
		shortcut = shortcut && matches
		if !filed {
			r.dropForm(f)
			continue
		}
		forms = append(forms, f)
		shortcut = shortcut && plain
		tax += t
		excise += e
	}
	if shortcut {
		// The core figures the same 10% without the form.
		for _, f := range forms {
			r.dropForm(f)
		}
		return nil
	}
	// Form 5329 carries the tax for everyone, which stops the shortcut, even
	// when no form has a line: part of a code 1 payout is then not income
	// (a conversion, an HSA funding distribution, after-tax money or a
	// contribution taken back), and the 10% tax does not apply to it.
	for _, f := range forms {
		r.attach(f)
	}
	r.form5329Filed = true
	r.form5329Tax += tax
	r.form5329Excess += excise
	return nil
}

// earlyItem is one payout's part in Part I (cents).
type earlyItem struct {
	label  string
	src    string
	base   int64 // included in income and subject to the tax
	except int64
	code   string
	simple bool // SIMPLE IRA in the first two years (25%)
	// plain: a code-1 payout taxed in full whose taxable part is the one
	// the core's shortcut figures (box 1 for IRAs, box 2a otherwise, less
	// rollovers and charitable distributions).
	plain bool
}

// shortcutBase is what the core's shortcut (othertaxes.go, Schedule 2 without
// Form 5329) takes from a payout, in cents, and whether it counts the payout
// at all: a code 1 payout without a marked exception, box 1 for IRAs (box 2a
// otherwise) less rollovers and charitable distributions.
func shortcutBase(d Retirement) (int64, bool) {
	if !hasCode(d.Codes, "1") || d.EarlyException {
		return 0, false
	}
	base := d.Taxable.Cents
	if d.IRA || (d.TaxableNotDetermined && base == 0) {
		base = d.Gross.Cents
	}
	return max0(base - d.RolledOver.Cents - d.QCD.Cents), true
}

// figure5329 fills one person's Form 5329. plain reports that the form is
// needed only for 10% of code-1 payouts the core's shortcut figures alike;
// matches, that every code 1 payout of the person the shortcut counts has
// the amount it takes, including payouts that are not on line 1.
func (r *ret) figure5329(f *Form, c *iraCalc, ot *otherTaxYear, medicalRoom *int64) (tax, excise int64, filed, plain, matches bool) {
	o := c.owner
	who := r.name(o)
	p := r.person(o)
	ref := func(line string) string { return r.fref("Form 5329", "line "+line) }
	iref := func(what string) string { return r.formInstr("Form 5329", what) }
	put := func(line string, v int64, label, formula, rule string, inputs ...ExplainInput) int64 {
		return r.put(f, line, v, ex(label, formula, rule, inputs...))
	}
	lim := ot.EarlyLimits.V
	birth := ""
	if p != nil {
		birth = p.BirthDate
	}
	// 59 1/2 by January 1: every payout of the year came after that age, so
	// a payout marked early is coded wrongly (exception 12).
	over59 := reachedAgeBy(birth, 59, 6, time.Date(r.year, 1, 1, 0, 0, 0, 0, time.UTC))

	// Part I: early distributions.
	var items []earlyItem
	firstHomeRoom := max0(lim.FirstHome*100 - c.facts.FirstHomeUsed.Cents - c.l20*100)
	capped := map[string]int64{"23": lim.Emergency * 100, "22": lim.DomesticAbuse * 100, "24": lim.LongTermCare * 100}
	unknownCode := false
	applyException := func(it *earlyItem, code string, amount int64, payer string, ira bool) {
		if ira && exceptionPlanOnlyNoted[code] {
			r.note(NoteReview, "f5329", "2", fmt.Sprintf("Exception %s applies only to workplace plans, so it does not cover the IRA payout from %s; the 10%% tax is charged until another exception is chosen.", code, payer))
			return
		}
		amount = min64(amount, it.base)
		switch code {
		case "09":
			amount = min64(amount, firstHomeRoom)
			firstHomeRoom -= amount
		case "19":
			if amount > lim.BirthAdoption*100 {
				r.note(NoteLimit, "f5329", "2", fmt.Sprintf("Exception 19 covers up to %s per child; SerieX applied it once to the payout from %s.", dollarsText(lim.BirthAdoption), payer))
				amount = lim.BirthAdoption * 100
			}
		case "05":
			amount = min64(amount, *medicalRoom)
			*medicalRoom -= amount
		case "22", "23", "24":
			amount = min64(amount, capped[code])
			capped[code] -= amount
		}
		it.except, it.code = amount, code
	}
	matches = true
	for i, d := range r.in.Retirement {
		if ownerOf(d.Owner) != o {
			continue
		}
		codes := strings.ToUpper(d.Codes)
		kind := classifyPayout(d)
		core, counted := shortcutBase(d)
		if kind == payoutRoth || !(hasCode(codes, "1") || hasCode(codes, "S")) {
			// Roth IRA payouts are figured below from Form 8606 Part III.
			matches = matches && !counted
			continue
		}
		px := r.payoutFacts(i)
		it := earlyItem{label: "1099-R, " + d.Payer, src: d.Gross.Src, simple: hasCode(codes, "S")}
		switch {
		case kind == payoutPlan:
			taxable := d.Taxable.Cents
			if d.TaxableNotDetermined && taxable == 0 {
				taxable = d.Gross.Cents
			}
			it.base = max0(taxable - rolledOver(d) - min64(d.PSOExclusion.Cents, 300000))
		case hasCode(codes, "8") || hasCode(codes, "P"):
			// Earnings on a contribution taken back by the due date
			// (exception 21); with code P they belong to last year.
			it.label, it.src = "Earnings on a contribution taken back by the due date (box 2a), "+d.Payer, d.Taxable.Src
			if hasCode(codes, "8") {
				it.base = max0(d.Taxable.Cents)
			}
			if it.base > 0 {
				it.except, it.code = it.base, "21"
			}
		default:
			// A charitable gift that is not a qualified charitable
			// distribution (before 70 1/2, or over the limit) is an ordinary
			// payout, as Form 8606 counts it.
			qcd := d.QCD.Cents
			if c.qcd > 0 && c.qcdAllowed < c.qcd {
				qcd = mulFrac(qcd, c.qcdAllowed, c.qcd)
			}
			net := max0(d.Gross.Cents - rolledOver(d) - qcd - px.HSAFunding.Cents - px.ConvertedToRoth.Cents)
			if c.plain || c.l7 == 0 {
				it.base = net
			} else {
				it.base = mulFrac(net, c.l15c, c.l7)
			}
		}
		matches = matches && (!counted || core == it.base)
		if it.base <= 0 {
			continue
		}
		it.plain = counted && !it.simple && core == it.base
		switch {
		case it.code != "":
		case px.ExceptionCode != "":
			amount := it.base
			if px.ExceptionAmount.Cents > 0 {
				amount = px.ExceptionAmount.Cents
			}
			applyException(&it, px.ExceptionCode, amount, d.Payer, kind != payoutPlan)
		case over59:
			it.except, it.code = it.base, "12"
			r.note(NoteAssumption, "f5329", "2", fmt.Sprintf("The payout from %s is marked early, but %s was 59 1/2 or older all year: exception 12 (wrongly coded early distribution) applies.", d.Payer, who))
		case d.EarlyException:
			it.except = it.base
			unknownCode = true
		}
		items = append(items, it)
	}
	// A Roth IRA contribution taken back before 59 1/2 by the due date (codes
	// J8): its earnings, income this year, go on line 1 and, under exception
	// 21, on line 2 (Instructions for Form 5329, line 23). With codes JP they
	// belong to last year.
	for _, p := range c.pays {
		if p.kind == payoutRoth && p.early && p.returnedThisYear() {
			if e := max0(p.d.Taxable.Cents); e > 0 {
				items = append(items, earlyItem{label: "Earnings on a Roth IRA contribution taken back by the due date (box 2a), " + p.d.Payer, src: p.d.Taxable.Src, base: e, except: e, code: "21"})
			}
		}
	}
	// Roth IRA payouts before 59 1/2 (code J). Form 8606 Part III works on
	// the year's Roth payouts together, so each code J payout takes its share
	// (by its amount among the payouts that are not qualified) of the taxable
	// part (line 25c), of the first-home amount (line 20, exception 09) and of
	// the recapture of recent conversions. The exception entered for the
	// payout covers its taxable part and recapture, as for any other payout
	// (Instructions for Form 5329, lines 1 and 2).
	if c.rothEarlyPart > 0 && c.rothNonqual > 0 {
		taxed := (c.l25c + r.rothRecapture(c)) * 100
		home := c.l20 * 100
		// part is a payout's share of v; the shares of all code J payouts
		// add up to v times their part of line 19.
		var before int64
		part := func(v, upTo int64) int64 {
			return mulFrac(v, upTo, c.rothNonqual) - mulFrac(v, before, c.rothNonqual)
		}
		for _, p := range c.pays {
			if p.kind != payoutRoth || p.qualified || !p.early || p.returned {
				continue
			}
			upTo := before + max0(p.d.Gross.Cents-p.rolled)
			homePart, taxedPart := part(home, upTo), part(taxed, upTo)
			before = upTo
			if homePart > 0 {
				it := earlyItem{label: "Roth IRA payout for a first home (Form 8606 line 20), " + p.d.Payer, src: p.d.Gross.Src, base: homePart, except: homePart, code: "09"}
				if over59 {
					it.code = "12"
				}
				items = append(items, it)
			}
			if taxedPart <= 0 {
				continue
			}
			it := earlyItem{label: "Roth IRA payout before 59 1/2 (its share of Form 8606 line 25c and of the recapture of recent conversions), " + p.d.Payer, src: p.d.Gross.Src, base: taxedPart}
			switch {
			case p.px.ExceptionCode != "":
				amount := it.base
				if p.px.ExceptionAmount.Cents > 0 {
					amount = p.px.ExceptionAmount.Cents
				}
				applyException(&it, p.px.ExceptionCode, amount, p.d.Payer, true)
			case over59:
				it.except, it.code = it.base, "12"
				r.note(NoteAssumption, "f5329", "2", fmt.Sprintf("The Roth IRA payout from %s is marked early (code J), but %s was 59 1/2 or older all year: exception 12 (wrongly coded early distribution) applies.", p.d.Payer, who))
			case p.d.EarlyException:
				it.except = it.base
				unknownCode = true
			}
			items = append(items, it)
		}
	}
	var l1c, l2c, simpleSubject int64
	var in1, in2 []ExplainInput
	codes := map[string]bool{}
	plain = len(items) > 0
	for _, it := range items {
		plain = plain && it.plain && it.except == 0
		l1c += it.base
		in1 = append(in1, ExplainInput{Label: it.label, Cents: it.base, Src: it.src})
		if it.except > 0 {
			l2c += it.except
			in2 = append(in2, ExplainInput{Label: it.label + exceptionLabel(it.code), Cents: it.except, Src: it.src})
			if it.code != "" {
				codes[it.code] = true
			}
		}
		if it.simple {
			simpleSubject += it.base - it.except
		}
	}
	if l1c > 0 {
		filed = true
		l1 := put("1", dollars(l1c), "Early distributions included in income", "The taxable part of payouts before age 59 1/2 (box 7 codes 1 and S; Roth IRA payouts with code J: Form 8606 line 25c, first-home amount and recapture), and the earnings on contributions taken back by the due date.", iref("Line 1"), in1...)
		l2 := min64(dollars(l2c), l1)
		if l2 > 0 {
			put("2", l2, "Early distributions not subject to the tax", "The parts covered by an exception.", iref("Line 2"), in2...)
			switch len(codes) {
			case 0:
			case 1:
				for k := range codes {
					r.text(f, "2.exception", k)
				}
			default:
				r.text(f, "2.exception", "99")
			}
			if unknownCode {
				if len(codes) > 0 {
					r.text(f, "2.exception", "99")
				}
				r.note(NoteReview, "f5329", "2", fmt.Sprintf("An exception to the 10%% tax was marked for %s without its number; choose it (01 to 24) so Form 5329 line 2 shows it.", who))
			}
		}
		l3 := put("3", l1-l2, "Amount subject to the additional tax", "Line 1 less line 2.", ref("3"), ln("Line 1", "f5329:1", l1), ln("Line 2", "f5329:2", -l2))
		simple := min64(dollars(simpleSubject), l3)
		l4 := dollars(mulRate((l3-simple)*100, r.td.EarlyDistribution.Rate.Value) + mulRate(simple*100, ot.SimpleEarlyRate.V))
		how := "Line 3 times 10%."
		if simple > 0 {
			how = fmt.Sprintf("10%% of line 3, but 25%% of the %s from a SIMPLE IRA in its first two years (code S).", dollarsText(simple))
		}
		tax = put("4", l4, "Additional tax on early distributions", how, iref("Line 4"), ln("Line 3", "f5329:3", l3))
	}

	// Part III: excess contributions to traditional IRAs. Contributions taken
	// back with their earnings by the due date count as never made (lines 15
	// and 23).
	comp := r.iraCompensation(o)
	tradLimit := min64(comp, r.iraLimit(o))
	trad, roth := dollars(c.tradKept()), dollars(c.rothKept())
	l9 := dollars(c.facts.PriorExcessTraditional.Cents)
	l15 := max0(trad - tradLimit)
	if l9 > 0 || l15 > 0 {
		filed = true
		plain = false
		put("9", l9, "Excess contributions from last year", "Line 16 of last year's Form 5329.", ref("9"), in("Last year's excess", c.facts.PriorExcessTraditional))
		l10 := put("10", max0(tradLimit-trad-roth), "Room left this year", fmt.Sprintf("The traditional IRA limit (%s: the smaller of compensation or the yearly limit) less this year's traditional and Roth contributions.", dollarsText(tradLimit)), iref("Line 10"))
		taxableDist := c.l15c
		if c.plain {
			taxableDist = dollars(c.dist)
		}
		l11 := put("11", taxableDist, "Traditional IRA distributions included in income", "Taxable traditional IRA payouts this year (not conversions).", iref("Line 11"))
		l12 := put("12", dollars(c.facts.PriorExcessTraditionalWithdrawn.Cents), "Earlier excess contributions taken out this year", "Entered.", iref("Line 12"), in("Earlier excess taken out", c.facts.PriorExcessTraditionalWithdrawn))
		l13 := put("13", l10+l11+l12, "Amounts that absorb last year's excess", "Add lines 10, 11 and 12.", ref("13"), ln("Line 10", "f5329:10", l10), ln("Line 11", "f5329:11", l11), ln("Line 12", "f5329:12", l12))
		l14 := put("14", max0(l9-l13), "Excess still left from earlier years", "Line 9 less line 13, not below zero.", ref("14"), ln("Line 9", "f5329:9", l9), ln("Line 13", "f5329:13", -l13))
		put("15", l15, "Excess contributions for this year", fmt.Sprintf("Traditional IRA contributions (%s, not counting those taken back with their earnings by the due date) over the limit (%s).", dollarsText(trad), dollarsText(tradLimit)), iref("Line 15"),
			keptIn("Traditional IRA contributions", c.tradContrib, c.tradReturned, c.tradSrc, c.tradReturnedSrc)...)
		l16 := put("16", l14+l15, "Total excess contributions", "Add lines 14 and 15.", ref("16"), ln("Line 14", "f5329:14", l14), ln("Line 15", "f5329:15", l15))
		value := c.facts.YearEndValue.Cents + c.facts.ContributionsAfterYearEnd.Cents
		excise += put("17", r.excessTax(l16, value, ot), "Additional tax on traditional IRA excess", "6% of the smaller of line 16 or the traditional IRAs' value on December 31 (with this year's contributions made later).", ref("17"), in("Traditional IRA value", c.facts.YearEndValue))
	}

	// Part IV: excess contributions to Roth IRAs.
	rothLimit := r.rothLimit(o, comp, trad)
	l18 := dollars(c.facts.PriorExcessRoth.Cents)
	l23 := max0(roth - rothLimit)
	if l18 > 0 || l23 > 0 {
		filed = true
		plain = false
		put("18", l18, "Excess Roth contributions from last year", "Line 24 of last year's Form 5329.", ref("18"), in("Last year's excess", c.facts.PriorExcessRoth))
		l19 := put("19", max0(rothLimit-roth), "Room left this year", fmt.Sprintf("The Roth IRA limit (%s, after the income limit and traditional contributions) less this year's Roth contributions.", dollarsText(rothLimit)), iref("Line 19"))
		var rothOut int64
		var outIn []ExplainInput
		for _, pay := range c.pays {
			// Contributions taken back by the due date are not on Form 8606
			// line 19.
			if pay.kind == payoutRoth && !pay.returned {
				rothOut += max0(pay.d.Gross.Cents - pay.rolled)
				outIn = append(outIn, in("Roth IRA payout less rollovers, "+pay.d.Payer, Amount{Cents: max0(pay.d.Gross.Cents - pay.rolled), Src: pay.d.Gross.Src}))
			}
		}
		l20 := put("20", dollars(rothOut), "Roth IRA distributions this year", "Form 8606 line 19 plus qualified distributions.", iref("Line 20"), outIn...)
		l21 := put("21", l19+l20, "Amounts that absorb last year's excess", "Add lines 19 and 20.", ref("21"), ln("Line 19", "f5329:19", l19), ln("Line 20", "f5329:20", l20))
		l22 := put("22", max0(l18-l21), "Excess still left from earlier years", "Line 18 less line 21, not below zero.", ref("22"), ln("Line 18", "f5329:18", l18), ln("Line 21", "f5329:21", -l21))
		put("23", l23, "Excess Roth contributions for this year", fmt.Sprintf("Roth IRA contributions (%s, not counting those taken back with their earnings by the due date) over the limit (%s).", dollarsText(roth), dollarsText(rothLimit)), iref("Line 23"),
			keptIn("Roth IRA contributions", c.rothContrib, c.rothReturned, c.rothSrc, c.rothReturnedSrc)...)
		l24 := put("24", l22+l23, "Total excess Roth contributions", "Add lines 22 and 23.", ref("24"), ln("Line 22", "f5329:22", l22), ln("Line 23", "f5329:23", l23))
		excise += put("25", r.excessTax(l24, c.facts.RothValue.Cents, ot), "Additional tax on Roth IRA excess", "6% of the smaller of line 24 or the Roth IRAs' value on December 31 (with this year's contributions made later).", ref("25"), in("Roth IRA value", c.facts.RothValue))
	}

	// Part VII: excess contributions to health savings accounts, from the
	// person's Form 8889.
	var h2, h8, h11, h12, h16 int64
	has8889 := false
	for _, x := range r.forms {
		if x.ID == "f8889" && r.attached[x] && ownerOf(Owner(x.Owner)) == o {
			has8889 = true
			h2 += x.Lines["2"]
			h8 += x.Lines["8"]
			h11 += x.Lines["11"]
			h12 += x.Lines["12"]
			h16 += x.Lines["16"]
		}
	}
	l42 := dollars(c.facts.PriorExcessHSA.Cents)
	var l47 int64
	if has8889 {
		l47 = max0(max0(h2-h12) + max0(h11-h8) - dollars(c.facts.ExcessHSAWithdrawn.Cents))
	}
	if l42 > 0 || l47 > 0 {
		filed = true
		plain = false
		put("42", l42, "Excess HSA contributions from last year", "Line 48 of last year's Form 5329.", ref("42"), in("Last year's excess", c.facts.PriorExcessHSA))
		var l43, l44 int64
		if has8889 {
			var in43 []ExplainInput
			if h12 > h2 {
				in43 = []ExplainInput{ln("Form 8889 line 12", "f8889:12", h12), ln("Form 8889 line 2", "f8889:2", -h2)}
			}
			l43 = put("43", max0(h12-h2), "Room left this year", "Form 8889 line 12 less line 2, when contributions are below the limit.", iref("Line 43"), in43...)
			l44 = put("44", h16, "HSA distributions", "Form 8889 line 16.", ref("44"), ln("Form 8889 line 16", "f8889:16", h16))
		}
		l45 := put("45", l43+l44, "Amounts that absorb last year's excess", "Add lines 43 and 44.", ref("45"), ln("Line 43", "f5329:43", l43), ln("Line 44", "f5329:44", l44))
		l46 := put("46", max0(l42-l45), "Excess still left from earlier years", "Line 42 less line 45, not below zero.", ref("46"), ln("Line 42", "f5329:42", l42), ln("Line 45", "f5329:45", -l45))
		// The parts of line 47 that apply, so the inputs add up to it.
		var in47 []ExplainInput
		if h2 > h12 {
			in47 = append(in47, ln("Form 8889 line 2", "f8889:2", h2), ln("Form 8889 line 12", "f8889:12", -h12))
		}
		if h11 > h8 {
			in47 = append(in47, ln("Employer contributions (Form 8889 line 11)", "f8889:11", h11), ln("Form 8889 line 8", "f8889:8", -h8))
		}
		if w := c.facts.ExcessHSAWithdrawn; w.Cents != 0 {
			in47 = append(in47, in("Excess taken out with its earnings by the due date", Amount{Cents: -w.Cents, Src: w.Src}))
		}
		put("47", l47, "Excess HSA contributions for this year", "Form 8889 line 2 over line 12, plus employer contributions over the limit, less any excess taken out with its earnings by the due date.", iref("Line 47"), in47...)
		l48 := put("48", l46+l47, "Total excess HSA contributions", "Add lines 46 and 47.", ref("48"), ln("Line 46", "f5329:46", l46), ln("Line 47", "f5329:47", l47))
		excise += put("49", r.excessTax(l48, c.facts.HSAValue.Cents, ot), "Additional tax on HSA excess", "6% of the smaller of line 48 or the HSAs' value on December 31 (with this year's contributions made later).", ref("49"), in("HSA value", c.facts.HSAValue))
	}
	if l9 > 0 && tradLimit > trad+roth {
		r.note(NoteReview, "f5329", "10", fmt.Sprintf("Last year's excess traditional IRA contribution of %s can be deducted this year within the room left (Form 5329 line 10); SerieX does not add it to the IRA deduction.", who))
	}

	// Part IX: a required minimum distribution not taken.
	if t := r.missedRMD(f, c, ot, birth, &filed); t > 0 {
		excise += t
		plain = false
	}
	return tax, excise, filed, plain, matches
}

func exceptionLabel(code string) string {
	if code == "" {
		return " (exception number not given)"
	}
	return " (exception " + code + ")"
}

// excessTax is 6% of the excess, but not more than 6% of the account's value
// at the end of the year when it is entered (zero means not entered).
func (r *ret) excessTax(excess, valueCents int64, ot *otherTaxYear) int64 {
	base := excess
	if valueCents > 0 {
		base = min64(excess, dollars(valueCents))
	}
	return mul(base, ot.ExcessRate.V)
}

// rothRecapture is the part of a person's Roth IRA payouts that comes from
// the taxed part of conversions of the last five years (Form 5329 line 1;
// Instructions for Form 5329, "Recapture amount"): payouts come from regular
// contributions first, then from conversions oldest first, the taxed part of
// each before the rest.
func (r *ret) rothRecapture(c *iraCalc) int64 {
	left := min64(c.l23, c.l24)
	if left <= 0 {
		return 0
	}
	type block struct {
		year              int
		taxable, nontaxed int64
	}
	var blocks []block
	listed := int64(0)
	for _, x := range c.facts.Conversions {
		listed += dollars(x.Taxable.Cents + x.Nontaxable.Cents)
	}
	if older := dollars(c.facts.RothConversionBasis.Cents) - listed; older > 0 {
		// Conversion basis not listed by year is treated as older than five
		// years; its taxed part is not known, so all of it counts as taxed.
		blocks = append(blocks, block{year: 0, taxable: older})
		if len(c.facts.Conversions) == 0 && left > 0 {
			r.note(NoteReview, "f5329", "1", fmt.Sprintf("Part of %s's early Roth IRA payout comes from converted money. If any conversion was in %d to %d, the 10%% tax also applies to its taxed part; list the conversions by year to check.", r.name(c.owner), r.year-4, r.year))
		}
	}
	conv := append([]ConversionYear(nil), c.facts.Conversions...)
	sort.SliceStable(conv, func(i, j int) bool { return conv[i].Year < conv[j].Year })
	for _, x := range conv {
		blocks = append(blocks, block{year: x.Year, taxable: dollars(x.Taxable.Cents), nontaxed: dollars(x.Nontaxable.Cents)})
	}
	blocks = append(blocks, block{year: r.year, taxable: c.l18, nontaxed: c.l17})
	var recapture int64
	for _, b := range blocks {
		if left <= 0 {
			break
		}
		t := min64(left, b.taxable)
		left -= t
		if b.year >= r.year-4 {
			recapture += t
		}
		left -= min64(left, b.nontaxed)
	}
	return recapture
}

// iraCompensation is a person's compensation for the IRA limit (wages, box
// 12 code Q, alimony, and self-employment earnings less their share of the
// deductible self-employment tax and retirement contributions), with the
// joint return rule that adds the other spouse's compensation less their own
// contributions; the core's IRA deduction counts it the same way.
func (r *ret) iraCompensation(o Owner) int64 {
	comp := map[Owner]int64{}
	for _, w := range r.in.W2s {
		comp[ownerOf(w.Owner)] += w.Wages.Cents
		for _, b := range w.Box12 {
			if b.Code == "Q" {
				comp[ownerOf(w.Owner)] += b.Amount.Cents
			}
		}
	}
	comp[Taxpayer] += r.s1v["2a"] * 100
	seCut := (r.seDeduction + r.seRetirement) * 100
	var busTotal int64
	for _, v := range r.businessEarned {
		busTotal += max0(v)
	}
	for ow, v := range r.businessEarned {
		if v > 0 {
			share := v * 100
			if busTotal > 0 && seCut > 0 {
				share -= mulFrac(seCut, v, busTotal)
			}
			comp[ow] += max0(share)
		}
	}
	total := comp[o]
	if r.st == taxdata.MFJ {
		other := Spouse
		if o == Spouse {
			other = Taxpayer
		}
		if comp[o] < comp[other] {
			var oc int64
			for _, x := range r.in.Adjustments.IRA {
				if ownerOf(x.Owner) == other {
					oc += x.Traditional.Cents + x.Roth.Cents
				}
			}
			total += max0(comp[other] - oc)
		}
	}
	return dollars(total)
}

// rothLimit is a person's Roth IRA contribution limit: the yearly limit (or
// compensation, if smaller) reduced over the income range for the filing
// status, and never more than what the traditional contributions leave. The
// reduction is figured exactly and rounded down to $10, and the limit is at
// least $200 until it is gone (IRC 408A(c)(3)(A) with 219(g)(2)(B) and (C);
// Pub. 590-A's Worksheet 2-2 rounds its ratio and can be $10 off). The income
// is the adjusted gross income without conversion income and with the IRA
// and student loan deductions added back (Pub. 590-A, Worksheet 2-1).
func (r *ret) rothLimit(o Owner, comp, tradContrib int64) int64 {
	rr := r.otherTax().RothPhaseOut.V
	rng := rr.Single
	switch {
	case r.st == taxdata.MFJ || r.st == taxdata.QSS:
		rng = rr.Joint
	case r.st == taxdata.MFS && !r.in.LivedApartAllYear:
		rng = rr.MFS
	}
	var conversions int64
	for _, c := range r.iraPlan(true) {
		conversions += c.l18
	}
	magi := r.agi - conversions + r.s1v["20"] + r.s1v["21"]
	most := min64(r.iraLimit(o), comp)
	limit := most
	if over := magi - rng.Start; over > 0 {
		if over >= rng.Width {
			limit = 0
		} else {
			// Whole dollars and positive, so integer division rounds down.
			cut := most * over / rng.Width / 10 * 10
			limit = max64(most-cut, 200)
		}
	}
	return max0(min64(limit, most-tradContrib))
}

// missedRMD fills Part IX when a person's required minimum distribution from
// traditional IRAs was not taken in full. The first required distribution
// can wait until April 1 of the next year, so it counts in the year it is
// due; workplace plans figure their own required distributions and are not
// covered here.
func (r *ret) missedRMD(f *Form, c *iraCalc, ot *otherTaxYear, birth string, filed *bool) int64 {
	who := r.name(c.owner)
	var required int64 // cents
	var rmd RMD
	ok := false
	if birth != "" {
		var err error
		rmd, ok, err = RequiredDistribution(r.year, birth, c.facts.PriorYearEndValue.Cents)
		if err != nil {
			ok = false
		}
	}
	switch {
	case c.facts.RequiredDistribution.Cents > 0:
		required = c.facts.RequiredDistribution.Cents
	case ok && rmd.FirstYear && rmd.Required > 0:
		r.note(NoteAssumption, "f5329", "52b", fmt.Sprintf("%s's first required withdrawal from traditional IRAs (%s for %d) can wait until April 1, %d; SerieX counts it then. Later ones are due each December 31.", capFirst(who), moneyText(rmd.Required), r.year, r.year+1))
	case ok:
		required = rmd.Required
	}
	required += c.facts.DeferredFirstRMD.Cents
	if required <= 0 {
		return 0
	}
	var taken int64
	var takenIn []ExplainInput
	for _, p := range c.pays {
		codes := strings.ToUpper(p.d.Codes)
		if p.kind != payoutTraditional || p.returned || p.inherited || hasCode(codes, "G") || hasCode(codes, "H") {
			continue
		}
		taken += p.d.Gross.Cents
		takenIn = append(takenIn, in("1099-R box 1, "+p.d.Payer, p.d.Gross))
	}
	if taken >= required {
		return 0
	}
	*filed = true
	reqD, takenD := dollars(required), dollars(taken)
	ref := func(line string) string { return r.fref("Form 5329", "line "+line) }
	iref := r.formInstr("Form 5329", "Part IX")
	how := "The balance on December 31 of last year divided by the Uniform Lifetime Table divisor"
	if ok {
		how += fmt.Sprintf(" (%s / %d.%d at age %d)", moneyText(rmd.Balance), rmd.Divisor/10, rmd.Divisor%10, rmd.Age)
	}
	if c.facts.RequiredDistribution.Cents > 0 {
		how = "The amount the IRA custodian figured"
	}
	if c.facts.DeferredFirstRMD.Cents > 0 {
		how += ", plus last year's first required distribution put off to April 1"
	}
	how += "."
	rate, rq, tk, tx := ot.RMDRate.V, "52b", "53b", "54b"
	if c.facts.RMDCorrected {
		rate, rq, tk, tx = ot.RMDRateFixed.V, "52a", "53a", "54a"
	}
	r.put(f, rq, reqD, ex("Minimum required distribution", how, iref, in("Balance on December 31 of last year", c.facts.PriorYearEndValue), in("Custodian's figure", c.facts.RequiredDistribution), in("First distribution put off", c.facts.DeferredFirstRMD)))
	r.put(f, tk, takenD, ex("Amount distributed", "Payouts from traditional IRAs this year (not direct rollovers or returned contributions).", ref(tk), takenIn...))
	t := r.put(f, tx, mul(reqD-takenD, rate), ex("Tax on the amount not taken", fmt.Sprintf("Line %s less line %s, times %s (10%% when the missed amount is taken within the correction window).", rq, tk, pctText(rate)), iref,
		ln("Line "+rq, "f5329:"+rq, reqD), ln("Line "+tk, "f5329:"+tk, -takenD)))
	r.put(f, "55", t, ex("Additional tax on excess accumulation", "Add lines 54a and 54b.", ref("55"), ln("Line "+tx, "f5329:"+tx, t)))
	return t
}

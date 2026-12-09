package calc

import (
	"fmt"
	"sort"
	"strings"
	"time"

	"seriextax/internal/taxdata"
)

// Form 2441, Child and Dependent Care Expenses: the employer dependent care
// benefits a household may exclude (Part III, the taxable rest goes on Form
// 1040 line 1e) and the credit for care expenses (Part II, Schedule 3 line 2).
// Part III comes first because excluded benefits shrink the expenses the
// credit can use.
//
// Part III needs each filer's earned income, which subtracts the deductible
// part of their self-employment tax (Schedule SE line 13). Schedule SE runs
// after SlotOtherIncome, so when someone has self-employment earnings Part
// III waits for SlotAdjustments; line 1e is written only after that slot.

func init() {
	register(SlotOtherIncome, "f2441", func(r *ret) error { return r.form2441Benefits(false) })
	register(SlotAdjustments, "f2441", func(r *ret) error { return r.form2441Benefits(true) })
	register(SlotChildCareCredit, "f2441", (*ret).form2441Credit)
}

// careAmounts are the Form 2441 amounts of a tax year. None is indexed for
// inflation: IRC 21(c) (expense limits), 21(d)(2) (deemed earned income),
// 21(b)(1)(A) (age 13) and 129(a)(2)(A) as amended by Public Law 119-21 sec.
// 70404 (the exclusion: $7,500 from 2026).
type careAmounts struct {
	limitOne, limitTwo      int64 // lines 3 and 27
	exclusion, exclusionMFS int64 // line 21
	deemedOne, deemedTwo    int64 // a month, for a student or disabled spouse
	childAge                int   // a qualifying child is under this age
}

func careFor(year int) careAmounts {
	a := careAmounts{limitOne: 3000, limitTwo: 6000, exclusion: 5000, exclusionMFS: 2500, deemedOne: 250, deemedTwo: 500, childAge: 13}
	if year >= 2026 {
		a.exclusion, a.exclusionMFS = 7500, 3750
	}
	return a
}

// careRate is the line 8 decimal in hundredths (35 for 0.35). Through 2025:
// 35% less 1 point for each $2,000 or part of AGI over $15,000, not below 20%
// (the 2025 Form 2441 line 8 table). From 2026 (IRC 21(a)(2) as amended by
// Public Law 119-21 sec. 70405): 50% less 1 point for each $2,000 or part over
// $15,000, not below 35%; then 1 point for each $2,000 ($4,000 joint) or part
// over $75,000 ($150,000 joint), not below 20% (the 2026 draft "Phaseout
// Schedule"). A qualifying surviving spouse uses the $75,000 column.
func careRate(year int, st string, agi int64) int64 {
	steps := func(over, step int64) int64 {
		if agi <= over {
			return 0
		}
		return (agi - over + step - 1) / step
	}
	if year <= 2025 {
		return max64(20, 35-steps(15000, 2000))
	}
	rate := max64(35, 50-steps(15000, 2000))
	start, step := int64(75000), int64(2000)
	if st == taxdata.MFJ {
		start, step = 150000, 4000
	}
	if agi > start {
		rate = max64(20, rate-steps(start, step))
	}
	return rate
}

func careRateRef(year int) string {
	if year <= 2025 {
		return fmt.Sprintf("%d Form 2441, line 8 table", year)
	}
	if year == 2026 {
		return "2026 Instructions for Form 2441 (IRS draft), 2026 Phaseout Schedule (Internal Revenue Code 21(a)(2))"
	}
	return fmt.Sprintf("Internal Revenue Code 21(a)(2) (the 2026 Phaseout Schedule, fixed by law for %d)", year)
}

// careQual is a qualifying person as the form lists them.
type careQual struct {
	p        CarePerson
	name     string
	cents    int64 // expenses
	dollars  int64 // expenses, rounded for its line 2 row
	disabled bool  // column (c): over age 12 and disabled
}

func (c careQual) label() string {
	if c.name != "" {
		return c.name
	}
	return "Qualifying person"
}

// carePersons returns the qualifying persons in input order and notes the
// ones that do not qualify.
func (r *ret) carePersons() []careQual {
	amt := careFor(r.year)
	var out []careQual
	for _, p := range r.in.CreditForms.ChildCare.Persons {
		q := careQual{p: p, name: fullName(p.FirstName, p.LastName), cents: max0(p.Expenses.Cents)}
		q.dollars = dollars(q.cents)
		age, known := r.birthYearAge(p.BirthDate)
		switch {
		case p.Disabled:
			q.disabled = !known || age > 12
		case !known:
			r.note(NoteReview, "f2441", "2", fmt.Sprintf("%s has no date of birth, so SerieX can't tell whether they were under %d; they are left off Form 2441.", q.label(), amt.childAge))
			continue
		case age > amt.childAge:
			r.note(NoteLimit, "f2441", "2", fmt.Sprintf("%s was %d or older for all of %d and was not disabled, so care for them doesn't count for Form 2441.", q.label(), amt.childAge, r.year))
			continue
		case age == amt.childAge && q.cents > 0:
			r.note(NoteAssumption, "f2441", "2", fmt.Sprintf("%s turned %d in %d: only care before the birthday counts. SerieX uses the expenses as entered.", q.label(), amt.childAge, r.year))
		}
		out = append(out, q)
	}
	return out
}

// careBenefits returns the dependent care benefits for line 12 by owner, in
// cents, and their explanation inputs. Amounts in W-2 box 10 above the plan's
// limit are already wages in box 1, so they are left out (2025 Instructions
// for Form 2441, line 12).
func (r *ret) careBenefits() (map[Owner]int64, []ExplainInput) {
	cc := r.in.CreditForms.ChildCare
	capC := careFor(r.year).exclusion * 100
	if cc.PlanLimit.Cents > 0 {
		capC = min64(capC, cc.PlanLimit.Cents)
	}
	by := map[Owner]int64{}
	var ins []ExplainInput
	for _, w := range r.in.W2s {
		if w.DependentCare.Cents <= 0 {
			continue
		}
		b := min64(w.DependentCare.Cents, capC)
		by[ownerOf(w.Owner)] += b
		ins = append(ins, in("W-2 box 10, "+w.Employer, Amount{Cents: b, Src: w.DependentCare.Src}))
		if w.DependentCare.Cents > capC {
			r.note(NoteAssumption, "f2441", "12", fmt.Sprintf("The W-2 from %s shows %s of dependent care benefits; the %s above the plan's limit of %s is already in box 1 as wages, so it is left off line 12.",
				w.Employer, dollarText(dollars(w.DependentCare.Cents)), dollarText(dollars(w.DependentCare.Cents-capC)), dollarText(dollars(capC))))
		}
	}
	if a := cc.SelfEmployedBenefits; a.Cents > 0 {
		by[Taxpayer] += a.Cents
		ins = append(ins, in("Benefits from your own business's plan", a))
	}
	return by, ins
}

// careEarned is each filer's earned income for Form 2441 in cents: Form 1040
// line 1z, plus net earnings from self-employment less the deductible part of
// self-employment tax (the filer's Schedule SE line 3 less line 13), plus
// statutory employee pay (Schedule C line 1), plus nontaxable combat pay,
// which only raises a limit here and so is always counted (2025 Instructions
// for Form 2441, lines 4 and 5). Lines 1b-1h have no owner in Input and count
// as the taxpayer's. taxable is line 26 by owner; lines 18 and 19 leave the
// benefits out, lines 4 and 5 keep them.
func (r *ret) careEarned(o Owner, taxable map[Owner]int64) (int64, []ExplainInput) {
	var c int64
	var ins []ExplainInput
	for _, w := range r.in.W2s {
		if ownerOf(w.Owner) != o {
			continue
		}
		c += w.Wages.Cents
		ins = append(ins, in("W-2 box 1, "+w.Employer, w.Wages))
		for _, b := range w.Box12 {
			if b.Code == "Q" && b.Amount.Cents != 0 {
				c += b.Amount.Cents
				ins = append(ins, in("Nontaxable combat pay (W-2 box 12 code Q), "+w.Employer, b.Amount))
			}
		}
	}
	if o == Taxpayer {
		oi := r.in.Income
		for _, x := range []struct {
			label string
			a     Amount
		}{{"Household employee wages (line 1b)", oi.HouseholdWages}, {"Tip income (line 1c)", oi.TipsNotOnW2}, {"Medicaid waiver payments (line 1d)", oi.MedicaidWaiver},
			{"Adoption benefits (line 1f)", oi.AdoptionBenefits}, {"Wages from Form 8919 (line 1g)", oi.Form8919Wages}, {"Other earned income (line 1h)", oi.OtherEarned}} {
			if x.a.Cents != 0 {
				c += x.a.Cents
				ins = append(ins, in(x.label, x.a))
			}
		}
	}
	if t := taxable[o]; t != 0 {
		c += t * 100
		x := ExplainInput{Label: "Taxable dependent care benefits (line 1e)", Cents: t * 100, Line: "f1040:1e"}
		if t != r.dependentCareIncome {
			// Only part of line 1e: no reference to the whole line.
			x = ExplainInput{Label: "Taxable dependent care benefits (part of line 1e), " + r.name(o) + ", split in proportion to the benefits on line 12", Cents: t * 100}
		}
		ins = append(ins, x)
	}
	if se := r.businessEarned[o]; se != 0 {
		x := ExplainInput{Label: "Net earnings from self-employment, " + r.name(o), Cents: se * 100}
		var ded int64
		if p := r.seFiler(o); p != nil {
			x.Line = seLineRef(p.form, "3")
			if p.filed {
				ded = p.l13
			}
		}
		c += (se - ded) * 100
		ins = append(ins, x)
		if ded != 0 {
			ins = append(ins, ExplainInput{Label: "Deductible part of self-employment tax, " + r.name(o), Cents: -ded * 100, Line: seLineRef(r.seFiler(o).form, "13")})
		}
	}
	if pay, payIn := r.statutoryIns(o); pay != 0 {
		c += pay * 100
		ins = append(ins, payIn...)
	}
	return c, ins
}

// seFiler is a filer's Schedule SE figures, or nil without one. Each filer's
// earned income subtracts the deductible part of their own self-employment
// tax, Schedule SE line 13 (Schedule 1 line 15 adds both spouses').
func (r *ret) seFiler(o Owner) *sePerson {
	if r.se == nil {
		return nil
	}
	return r.se.person(o)
}

// statutoryIns is a filer's statutory employee pay, line 1 of each Schedule
// C filed as a statutory employee (r.statutoryPay), with one input per
// schedule. It is earned income for Form 2441 (2025 instructions, lines 4
// and 5, item 3) and for the earned income credit (Worksheet B line 3),
// though it is on neither Form 1040 line 1z nor Schedule SE.
func (r *ret) statutoryIns(o Owner) (int64, []ExplainInput) {
	if r.se == nil {
		return 0, nil
	}
	var pay int64
	var ins []ExplainInput
	for _, b := range r.se.businesses {
		if b.owner == o && b.in.Statutory {
			if v := b.form.Lines["1"]; v != 0 {
				pay += v
				ins = append(ins, ln("Statutory employee pay (Schedule C line 1), "+b.label(), seLineRef(b.form, "1"), v))
			}
		}
	}
	return pay, ins
}

// careDeemed raises a joint filer's earned income for the months they were a
// full-time student or disabled: at least $250 a month ($500 with two or more
// qualifying persons). Without monthly figures, actual earned income is taken
// as spread evenly over the year, so each such month counts the larger of the
// deemed amount and a twelfth of the year (2025 Instructions for Form 2441,
// "If You or Your Spouse Was a Student or Disabled").
func (r *ret) careDeemed(earned map[Owner]int64, two bool) (map[Owner]int64, bool) {
	out := map[Owner]int64{Taxpayer: earned[Taxpayer], Spouse: earned[Spouse]}
	if !r.joint() {
		return out, false
	}
	amt := careFor(r.year)
	per := amt.deemedOne * 100
	if two {
		per = amt.deemedTwo * 100
	}
	months := map[Owner]int{}
	for _, o := range []Owner{Taxpayer, Spouse} {
		months[o] = min(max(r.facts(o).CareDeemedMonths, 0), 12)
	}
	if months[Taxpayer]+months[Spouse] > 12 {
		// Only one spouse can use a month: the lower earner first.
		first, second := Taxpayer, Spouse
		if earned[Spouse] < earned[Taxpayer] {
			first, second = Spouse, Taxpayer
		}
		months[second] = 12 - months[first]
		r.note(NoteAssumption, "f2441", "5", "Both of you were students or disabled in more months than the year has; only one of you can use a month, so the months go first to the one who earned less.")
	}
	used := false
	for _, o := range []Owner{Taxpayer, Spouse} {
		if m := int64(months[o]); m > 0 {
			raised := earned[o] + m*max0(per-earned[o]/12)
			if raised > earned[o] {
				out[o] = raised
				used = true
			}
		}
	}
	return out, used
}

// careDeemedIn is a filer's earned income inputs plus, when the deemed
// income rule raised them, the amount it added.
func (r *ret) careDeemedIn(ins map[Owner][]ExplainInput, earned, deemed map[Owner]int64, o Owner) []ExplainInput {
	out := ins[o]
	if add := deemed[o] - earned[o]; add > 0 {
		out = append(append([]ExplainInput(nil), out...), ExplainInput{Label: "Deemed earned income for months as a full-time student or disabled, " + r.name(o), Cents: add})
	}
	return out
}

// form2441Benefits fills Part III and sets the taxable benefits for line 1e.
// It runs in SlotOtherIncome when nobody has self-employment earnings and in
// SlotAdjustments (after Schedule SE) otherwise.
func (r *ret) form2441Benefits(afterSE bool) error {
	selfEmployed := false
	for _, v := range r.businessEarned {
		if v != 0 {
			selfEmployed = true
		}
	}
	if selfEmployed != afterSE {
		return nil
	}
	if err := r.validateChildCare(); err != nil {
		return err
	}
	cc := r.in.CreditForms.ChildCare
	by, benefitIn := r.careBenefits()
	if by[Taxpayer]+by[Spouse] == 0 && cc.GracePeriodCarryover.Cents <= 0 {
		return nil
	}
	amt := careFor(r.year)
	f := r.form("f2441")
	ref := func(line string) string { return r.fref("Form 2441", "line "+line) }
	iref := func(line string) string { return r.draftRef("Instructions for Form 2441, line " + line) }
	mfs := r.st == taxdata.MFS
	persons := r.carePersons()

	l12 := r.put(f, "12", dollars(by[Taxpayer]+by[Spouse]), ex("Dependent care benefits received", "W-2 box 10 (up to the plan's limit) and benefits from your own business's plan.", iref("12"), benefitIn...))
	l13 := r.put(f, "13", dollars(max0(cc.GracePeriodCarryover.Cents)), ex("Last year's plan money used in this year's grace period", "Amount carried over and used during the grace period.", iref("13"), in("Grace period carryover", cc.GracePeriodCarryover)))
	l14 := -dollars(max0(cc.Forfeited.Cents))
	if l14 != 0 {
		r.put(f, "14", l14, ex("Plan money forfeited or carried to next year", "Entered as a subtraction; the form prints the parentheses.", iref("14"), in("Forfeited or carried forward", cc.Forfeited)))
	}
	l15 := r.put(f, "15", l12+l13+l14, ex("Benefits for the year", "Combine lines 12 through 14.", ref("15"), ln("Line 12", "f2441:12", l12), ln("Line 13", "f2441:13", l13), ln("Line 14", "f2441:14", l14)))
	var expC int64
	var expIn []ExplainInput
	for _, q := range persons {
		expC += q.cents
		expIn = append(expIn, in("Care expenses for "+q.label(), q.p.Expenses))
	}
	if a := cc.IncurredNotPaid; a.Cents > 0 {
		expC += a.Cents
		expIn = append(expIn, in("Care expenses not paid by year end", a))
	}
	l16 := r.put(f, "16", dollars(expC), ex("Qualified expenses incurred this year", "Care expenses for the qualifying persons incurred this year, whenever paid.", iref("16"), expIn...))
	l17 := r.put(f, "17", min64(l15, l16), ex("Benefits that paid for care", "The smaller of line 15 or line 16.", ref("17"), ln("Line 15", "f2441:15", l15), ln("Line 16", "f2441:16", l16)))

	earned := map[Owner]int64{}
	earnIn := map[Owner][]ExplainInput{}
	for _, o := range []Owner{Taxpayer, Spouse} {
		earned[o], earnIn[o] = r.careEarned(o, nil)
	}
	deemed, usedDeemed := r.careDeemed(earned, len(persons) >= 2)
	l18 := r.put(f, "18", dollars(deemed[Taxpayer]), ex("Your earned income", "Wages and other earned income (Form 1040 lines 1a-1d and 1f-1h), net earnings from self-employment less the deductible part of self-employment tax, statutory employee pay and nontaxable combat pay; dependent care benefits are left out.", iref("18"), r.careDeemedIn(earnIn, earned, deemed, Taxpayer)...))
	var l19 int64
	switch {
	case r.joint():
		l19 = r.put(f, "19", dollars(deemed[Spouse]), ex("Your spouse's earned income", "Figured the same way as line 18.", iref("19"), r.careDeemedIn(earnIn, earned, deemed, Spouse)...))
	case mfs && !cc.MFSUnmarried:
		l19 = r.put(f, "19", dollars(max0(cc.SpouseEarnedIncome.Cents)), ex("Your spouse's earned income", "Married filing separately and not treated as unmarried: the spouse's earned income.", iref("19"), in("Spouse's earned income", cc.SpouseEarnedIncome)))
		if cc.SpouseEarnedIncome.Cents <= 0 {
			r.note(NoteReview, "f2441", "19", "Married filing separately: line 19 needs your spouse's earned income. None was entered, so none of the dependent care benefits are excluded.")
		}
	default:
		l19 = r.put(f, "19", l18, ex("Earned income", "The amount from line 18.", ref("19"), ln("Line 18", "f2441:18", l18)))
	}
	l20 := r.put(f, "20", max0(min64(l17, l18, l19)), ex("Benefits limited by earned income", "The smallest of line 17, 18 or 19; if zero or less, 0.", ref("20"), ln("Line 17", "f2441:17", l17), ln("Line 18", "f2441:18", l18), ln("Line 19", "f2441:19", l19)))
	limit := amt.exclusion
	formula21 := "The most the law lets you exclude: " + dollarText(limit) + "."
	if mfs && !cc.MFSUnmarried {
		limit = amt.exclusionMFS
		formula21 = "The most the law lets you exclude when married filing separately with your spouse's earned income on line 19: " + dollarText(limit) + "."
	}
	if p := cc.PlanLimit; p.Cents > 0 && dollars(p.Cents) < limit {
		formula21 = fmt.Sprintf("Your plan's limit of %s, which is less than the law's %s.", dollarText(dollars(p.Cents)), dollarText(limit))
		limit = dollars(p.Cents)
	}
	l21 := r.put(f, "21", limit, ex("Most you can exclude", formula21, iref("21")))
	l22 := dollars(max0(cc.SelfEmployedBenefits.Cents))
	yesNo(r, f, "22", l22 > 0)
	if l22 > 0 {
		r.put(f, "22", l22, ex("Benefits from your own business's plan", "Benefits on line 12 from your sole proprietorship or partnership.", iref("22"), in("Benefits from your own business's plan", cc.SelfEmployedBenefits)))
	}
	l23 := r.put(f, "23", l15-l22, ex("Benefits from an employer", "Line 15 less line 22.", ref("23"), ln("Line 15", "f2441:15", l15), ln("Line 22", "f2441:22", -l22)))
	l24 := min64(l20, l21, l22)
	if l22 > 0 {
		r.put(f, "24", l24, ex("Deductible benefits", "The smallest of line 20, 21 or 22. They belong with the business's expenses (Schedule C line 14).", iref("24"), ln("Line 20", "f2441:20", l20), ln("Line 21", "f2441:21", l21), ln("Line 22", "f2441:22", l22)))
		r.note(NoteReview, "f2441", "24", fmt.Sprintf("%s of dependent care benefits from your own business's plan is deductible (Form 2441 line 24). Include it in the business's expenses; SerieX doesn't move it there.", dollarText(l24)))
	}
	l25 := min64(l20, l21)
	if l22 > 0 {
		l25 = max0(l25 - l24)
	}
	in25 := []ExplainInput{ln("Line 20", "f2441:20", l20), ln("Line 21", "f2441:21", l21)}
	if l22 > 0 {
		in25 = append(in25, ln("Line 24", "f2441:24", -l24))
	}
	r.put(f, "25", l25, ex("Excluded benefits", map[bool]string{true: "The smaller of line 20 or line 21, less line 24.", false: "The smaller of line 20 or line 21."}[l22 > 0], ref("25"), in25...))
	l26 := r.put(f, "26", max0(l23-l25), ex("Taxable benefits", "Line 23 less line 25; if zero or less, 0. Goes on Form 1040 line 1e.", ref("26"), ln("Line 23", "f2441:23", l23), ln("Line 25", "f2441:25", -l25)))
	r.dependentCareIncome = l26
	if l26 > 0 {
		r.note(NoteLimit, "f2441", "26", fmt.Sprintf("%s of your dependent care benefits is taxable (line 1e).", dollarText(l26)))
	}
	if usedDeemed {
		r.check(f, "box_B", true)
	}
	// Part I lists the providers for the exclusion too.
	r.careProviders(f)
	if len(persons) == 0 && len(cc.Providers) == 0 {
		r.text(f, r.pick("1.row1.a", "1a.provider1"), "none")
	}
	r.attach(f)
	return nil
}

// form2441Credit fills Part II (and Part III lines 27-31 when there are
// benefits) and sets the credit for Schedule 3 line 2.
func (r *ret) form2441Credit() error {
	if err := r.validateChildCare(); err != nil {
		return err
	}
	cc := r.in.CreditForms.ChildCare
	persons := r.carePersons()
	var expTotal int64
	for _, q := range persons {
		expTotal += q.dollars
	}
	if len(persons) == 0 && cc.PriorYear.ExpensesPaid.Cents <= 0 {
		return nil
	}
	f := r.form("f2441")
	if r.st == taxdata.MFS && !cc.MFSUnmarried {
		if expTotal > 0 {
			r.note(NoteLimit, "f2441", "A", "The child and dependent care credit isn't allowed when married filing separately, unless you lived apart from your spouse the last 6 months and kept up the qualifying person's home (Form 2441 line A).")
		}
		return nil
	}
	amt := careFor(r.year)
	ref := func(line string) string { return r.fref("Form 2441", "line "+line) }
	iref := func(line string) string { return r.draftRef("Instructions for Form 2441, line " + line) }
	r.check(f, "box_A", r.st == taxdata.MFS)
	two := len(persons) >= 2
	limit := amt.limitOne
	if two {
		limit = amt.limitTwo
	}
	r.careProviders(f)

	// Line 3, after Part III when there are benefits. Column (d) of line 2
	// leaves out the benefits shown on line 28.
	benefits := f.Lines["12"]+f.Lines["13"] > 0
	l24, l25 := f.Lines["24"], f.Lines["25"]
	var used int64
	if benefits {
		used = l24 + l25
	}
	rows := r.careRows(f, persons, used)
	var l3 int64
	if benefits {
		r.put(f, "27", limit, ex("Expense limit", fmt.Sprintf("%s with one qualifying person, %s with two or more.", dollarText(amt.limitOne), dollarText(amt.limitTwo)), ref("27")))
		r.put(f, "28", used, ex("Benefits excluded or deducted", "Add lines 24 and 25.", ref("28"), ln("Line 24", "f2441:24", l24), ln("Line 25", "f2441:25", l25)))
		l29 := r.put(f, "29", max0(limit-used), ex("Expense limit left", "Line 27 less line 28; if zero or less, no credit for this year's expenses.", ref("29"), ln("Line 27", "f2441:27", limit), ln("Line 28", "f2441:28", -used)))
		l30 := r.put(f, "30", max0(expTotal-used), ex("Expenses not paid with benefits", "Add column (d) of line 2: this year's care expenses less the benefits on line 28.", ref("30"), rows...))
		l3 = r.put(f, "31", min64(l29, l30), ex("Expenses for the credit", "The smaller of line 29 or line 30.", ref("31"), ln("Line 29", "f2441:29", l29), ln("Line 30", "f2441:30", l30)))
		if used >= limit && expTotal > 0 {
			r.note(NoteLimit, "f2441", "29", fmt.Sprintf("Your excluded dependent care benefits (%s) use up the %s expense limit, so no credit is left for this year's care expenses.", dollarText(used), dollarText(limit)))
		}
		r.put(f, "3", l3, ex("Expenses for the credit", "From line 31.", ref("3"), ln("Line 31", "f2441:31", l3)))
	} else {
		l3 = r.put(f, "3", min64(expTotal, limit), ex("Expenses for the credit", fmt.Sprintf("Add column (d) of line 2, at most %s with one qualifying person or %s with two or more.", dollarText(amt.limitOne), dollarText(amt.limitTwo)), ref("3"), rows...))
	}

	// Earned income, with the taxable benefits of line 1e.
	taxable := r.careTaxableByOwner(f)
	earned := map[Owner]int64{}
	earnIn := map[Owner][]ExplainInput{}
	for _, o := range []Owner{Taxpayer, Spouse} {
		earned[o], earnIn[o] = r.careEarned(o, taxable)
	}
	deemed, usedDeemed := r.careDeemed(earned, two)
	l4 := r.put(f, "4", dollars(deemed[Taxpayer]), ex("Your earned income", "Wages and other earned income (Form 1040 line 1z), net earnings from self-employment less the deductible part of self-employment tax, statutory employee pay and nontaxable combat pay.", iref("4"), r.careDeemedIn(earnIn, earned, deemed, Taxpayer)...))
	l5 := l4
	if r.joint() {
		l5 = r.put(f, "5", dollars(deemed[Spouse]), ex("Your spouse's earned income", "Figured the same way as line 4.", iref("5"), r.careDeemedIn(earnIn, earned, deemed, Spouse)...))
	} else {
		r.put(f, "5", l4, ex("Earned income", "The amount from line 4.", ref("5"), ln("Line 4", "f2441:4", l4)))
	}
	if usedDeemed {
		r.check(f, "box_B", true)
	}
	l6 := r.put(f, "6", max0(min64(l3, l4, l5)), ex("Expenses the credit uses", "The smallest of line 3, 4 or 5; if zero or less, 0.", ref("6"), ln("Line 3", "f2441:3", l3), ln("Line 4", "f2441:4", l4), ln("Line 5", "f2441:5", l5)))
	l7 := r.put(f, "7", r.agi, ex("Adjusted gross income", "Form 1040 line 11a.", ref("7"), ln("Adjusted gross income", "f1040:11a", r.agi)))
	rate := careRate(r.year, r.st, l7)
	r.put(f, "8", rate, ex("Credit rate, in hundredths", fmt.Sprintf("The decimal for line 7: 0.%02d.", rate), careRateRef(r.year)))
	l9a := r.put(f, "9a", mulFrac(l6, rate, 100), ex("Credit before the tax limit", fmt.Sprintf("Line 6 times 0.%02d.", rate), ref("9a"), ln("Line 6", "f2441:6", l6)))
	l9b := r.carePriorYear(f)
	l9c := r.put(f, "9c", l9a+l9b, ex("Credit for this year's and last year's expenses", "Add lines 9a and 9b.", ref("9c"), ln("Line 9a", "f2441:9a", l9a), ln("Line 9b", "f2441:9b", l9b)))

	// Credit Limit Worksheet (line 10).
	wref := r.draftRef("Instructions for Form 2441, Credit Limit Worksheet")
	w1 := r.put(f, "ws.clw.1", r.l18, ex("Tax before credits", "Form 1040 line 18.", wref, ln("Form 1040 line 18", "f1040:18", r.l18)))
	w2 := r.put(f, "ws.clw.2", r.l18-r.creditLimit, ex("Credits taken before this one", "Schedule 3 lines 1 and 6l.", wref, r.s3Lines("1", "6l")...))
	clw := []ExplainInput{ln("Worksheet line 1", "f2441:ws.clw.1", w1), ln("Worksheet line 2", "f2441:ws.clw.2", -w2)}
	l10 := r.put(f, "10", max0(w1-w2), ex("Tax this credit can use", "Credit Limit Worksheet line 3: line 1 less line 2; if zero or less, no credit.", wref, clw...))
	r.put(f, "ws.clw.3", l10, ex("Tax left", "Line 1 less line 2.", wref, clw...))
	l11 := r.put(f, "11", min64(l9c, l10), ex("Credit for child and dependent care expenses", "The smaller of line 9c or line 10. Goes on Schedule 3 line 2.", ref("11"), ln("Line 9c", "f2441:9c", l9c), ln("Line 10", "f2441:10", l10)))
	if l11 < l9c {
		r.note(NoteLimit, "f2441", "11", fmt.Sprintf("The child and dependent care credit is limited to the tax: %s of %s.", dollarText(l11), dollarText(l9c)))
	}
	r.childCareCredit = l11
	if l11 > 0 {
		r.attach(f)
		if len(cc.Providers) == 0 {
			r.note(NoteReview, "f2441", "1", "Form 2441 needs each care provider's name, address and identifying number (Part I). Without them the IRS can refuse the credit.")
		}
	}
	return nil
}

// careTaxableByOwner splits line 26 between the filers in proportion to
// their benefits on line 12.
func (r *ret) careTaxableByOwner(f *Form) map[Owner]int64 {
	l26 := f.Lines["26"]
	if l26 == 0 {
		return nil
	}
	by, _ := r.careBenefits()
	total := by[Taxpayer] + by[Spouse]
	if total <= 0 || !r.joint() {
		return map[Owner]int64{Taxpayer: l26}
	}
	t := mulFrac(l26, by[Taxpayer], total)
	return map[Owner]int64{Taxpayer: t, Spouse: l26 - t}
}

// careRows writes line 2: three rows, the persons with the largest expenses
// first when there are more (the rest go on an attached statement). Column
// (d) leaves out the benefits shown on line 28.
func (r *ret) careRows(f *Form, persons []careQual, used int64) []ExplainInput {
	rows := append([]careQual(nil), persons...)
	if len(rows) > 3 {
		sort.SliceStable(rows, func(i, j int) bool { return rows[i].dollars > rows[j].dollars })
		r.check(f, "2.more_than_three", true)
		r.note(NoteAssumption, "f2441", "2", fmt.Sprintf("Form 2441 has room for 3 qualifying persons; the other %d go on an attached statement and are counted in the totals.", len(rows)-3))
	}
	left := used
	var out []ExplainInput
	for i, q := range rows {
		d := q.dollars
		take := min64(d, left)
		left -= take
		if i >= 3 {
			out = append(out, ExplainInput{Label: "Column (d), " + q.label() + " (attached statement)", Cents: (d - take) * 100})
			continue
		}
		key := fmt.Sprintf("2.row%d.", i+1)
		r.text(f, key+"a.first", q.p.FirstName)
		r.text(f, key+"a.last", q.p.LastName)
		r.text(f, fmt.Sprintf("ws.ref.person%d", i+1), q.p.ID)
		r.check(f, key+"c", q.disabled)
		formula := "Qualified expenses incurred and paid this year for this person."
		if take > 0 {
			formula = fmt.Sprintf("Qualified expenses incurred and paid this year for this person, less %s paid with the benefits on line 28.", dollarText(take))
		}
		r.put(f, key+"d", d-take, ex("Expenses for "+q.label(), formula, r.fref("Form 2441", "line 2"), in("Care expenses for "+q.label(), q.p.Expenses)))
		out = append(out, ln("Column (d), "+q.label(), "f2441:"+key+"d", d-take))
	}
	return out
}

// careProviders writes Part I: the three highest paid providers when there
// are more (the rest go on an attached statement).
func (r *ret) careProviders(f *Form) {
	provs := append([]CareProvider(nil), r.in.CreditForms.ChildCare.Providers...)
	if len(provs) > 3 {
		sort.SliceStable(provs, func(i, j int) bool { return provs[i].Paid.Cents > provs[j].Paid.Cents })
		r.check(f, "1.more_than_three", true)
		r.note(NoteAssumption, "f2441", "1", fmt.Sprintf("Form 2441 has room for 3 care providers; the other %d go on an attached statement.", len(provs)-3))
	}
	for i, p := range provs {
		if i >= 3 {
			break
		}
		n := i + 1
		key := func(col string) string {
			if r.y26() {
				return fmt.Sprintf("1%s.provider%d", col, n)
			}
			return fmt.Sprintf("1.row%d.%s", n, col)
		}
		r.text(f, key("a"), p.Name)
		r.text(f, key("b"), p.Address)
		tin := p.TIN
		if p.TaxExempt {
			tin = "Tax-Exempt"
		}
		r.text(f, key("c"), tin)
		r.text(f, fmt.Sprintf("ws.ref.provider%d", n), p.ID)
		yesNo(r, f, key("d"), p.HouseholdEmployee)
		r.put(f, key("e"), dollars(max0(p.Paid.Cents)), ex("Amount paid to "+p.Name, "Paid to this provider this year, including amounts the employer paid to a third party.", r.fref("Form 2441", "line 1"), in("Paid to "+p.Name, p.Paid)))
	}
}

// carePriorYear is line 9b: Worksheet A for last year's expenses paid this
// year, at last year's rate.
func (r *ret) carePriorYear(f *Form) int64 {
	py := r.in.CreditForms.ChildCare.PriorYear
	if py.ExpensesPaid.Cents <= 0 {
		r.put(f, "9b", 0, ex("Credit for last year's expenses paid this year", "No such expenses.", r.fref("Form 2441", "line 9b")))
		return 0
	}
	last := r.year - 1
	amt := careFor(last)
	wref := r.draftRef(fmt.Sprintf("Instructions for Form 2441, Worksheet A (%d expenses paid in %d)", last, r.year))
	w1 := r.put(f, "ws.wsa.1", dollars(py.Line3.Cents), ex(fmt.Sprintf("%d Form 2441 line 3", last), "Last year's expenses for the credit.", wref, in("Last year's line 3", py.Line3)))
	w2 := r.put(f, "ws.wsa.2", dollars(py.ExpensesPaid.Cents), ex(fmt.Sprintf("%d expenses paid in %d", last, r.year), "Last year's qualified expenses paid this year.", wref, in("Last year's expenses paid this year", py.ExpensesPaid)))
	w3 := r.put(f, "ws.wsa.3", w1+w2, ex("Total", "Add lines 1 and 2.", wref, ln("Worksheet A line 1", "f2441:ws.wsa.1", w1), ln("Worksheet A line 2", "f2441:ws.wsa.2", w2)))
	w4 := amt.limitOne
	if py.TwoOrMore {
		w4 = amt.limitTwo
	}
	r.put(f, "ws.wsa.4", w4, ex("Last year's expense limit", fmt.Sprintf("%s with one qualifying person, %s with two or more.", dollarText(amt.limitOne), dollarText(amt.limitTwo)), wref))
	w5 := r.put(f, "ws.wsa.5", dollars(py.Benefits.Cents), ex("Last year's benefits excluded or deducted", fmt.Sprintf("%d Form 2441 lines 24 and 25.", last), wref, in("Last year's benefits", py.Benefits)))
	w6 := r.put(f, "ws.wsa.6", w4-w5, ex("Limit left", "Line 4 less line 5.", wref, ln("Worksheet A line 4", "f2441:ws.wsa.4", w4), ln("Worksheet A line 5", "f2441:ws.wsa.5", -w5)))
	w7 := r.put(f, "ws.wsa.7", dollars(py.EarnedIncome.Cents), ex("Last year's earned income", "The smaller of your and your spouse's earned income last year.", wref, in("Last year's earned income", py.EarnedIncome)))
	w8 := r.put(f, "ws.wsa.8", min64(w3, w6, w7), ex("Smallest", "The smallest of lines 3, 6 and 7.", wref, ln("Worksheet A line 3", "f2441:ws.wsa.3", w3), ln("Worksheet A line 6", "f2441:ws.wsa.6", w6), ln("Worksheet A line 7", "f2441:ws.wsa.7", w7)))
	w9 := r.put(f, "ws.wsa.9", dollars(py.Line6.Cents), ex(fmt.Sprintf("%d Form 2441 line 6", last), "The expenses last year's credit was figured on.", wref, in("Last year's line 6", py.Line6)))
	w10 := r.put(f, "ws.wsa.10", max0(w8-w9), ex("Expenses not yet used", "Line 8 less line 9; if zero or less, no credit for last year's expenses.", wref, ln("Worksheet A line 8", "f2441:ws.wsa.8", w8), ln("Worksheet A line 9", "f2441:ws.wsa.9", -w9)))
	if w10 == 0 {
		r.put(f, "9b", 0, ex("Credit for last year's expenses paid this year", "Worksheet A line 10 is zero.", wref))
		return 0
	}
	w11 := r.put(f, "ws.wsa.11", dollars(py.AGI.Cents), ex(fmt.Sprintf("%d adjusted gross income", last), "Last year's Form 1040 line 11.", wref, in("Last year's adjusted gross income", py.AGI)))
	rate := careRate(last, r.st, w11)
	r.put(f, "ws.wsa.12", rate, ex("Last year's credit rate, in hundredths", fmt.Sprintf("The decimal for last year's income: 0.%02d.", rate), careRateRef(last)))
	w13 := r.put(f, "ws.wsa.13", mulFrac(w10, rate, 100), ex("Credit for last year's expenses", fmt.Sprintf("Line 10 times 0.%02d.", rate), wref, ln("Worksheet A line 10", "f2441:ws.wsa.10", w10)))
	r.note(NoteAssumption, "f2441", "9b", fmt.Sprintf("Line 9b includes %s for %d care expenses paid in %d. Attach Worksheet A, or a statement with the same facts.", dollarText(w13), last, r.year))
	return r.put(f, "9b", w13, ex("Credit for last year's expenses paid this year", "Worksheet A line 13.", wref, ln("Worksheet A line 13", "f2441:ws.wsa.13", w13)))
}

func (r *ret) validateChildCare() error {
	cc := r.in.CreditForms.ChildCare
	for i, p := range cc.Persons {
		if err := checkDate(fmt.Sprintf("creditForms.childCare.persons[%d].birthDate", i), p.BirthDate); err != nil {
			return err
		}
		if p.Expenses.Cents < 0 {
			return &InputError{Field: fmt.Sprintf("creditForms.childCare.persons[%d].expenses", i), Msg: "cannot be negative"}
		}
	}
	for i, p := range cc.Providers {
		if p.Paid.Cents < 0 {
			return &InputError{Field: fmt.Sprintf("creditForms.childCare.providers[%d].paid", i), Msg: "cannot be negative"}
		}
	}
	for field, a := range map[string]Amount{"selfEmployedBenefits": cc.SelfEmployedBenefits, "gracePeriodCarryover": cc.GracePeriodCarryover, "forfeited": cc.Forfeited,
		"planLimit": cc.PlanLimit, "incurredNotPaid": cc.IncurredNotPaid, "spouseEarnedIncome": cc.SpouseEarnedIncome, "priorYear.expensesPaid": cc.PriorYear.ExpensesPaid} {
		if a.Cents < 0 {
			return &InputError{Field: "creditForms.childCare." + field, Msg: "cannot be negative"}
		}
	}
	return nil
}

// ---------------------------------------------------------------------------
// The inputs of the credit forms (the one field these forms add to Input) and
// the Form 2441 inputs.

// CreditForms holds the inputs of the credits figured on their own forms:
// the child and dependent care credit and dependent care benefits (Form
// 2441, form2441.go), the education credits (Form 8863, form8863.go), the
// saver's credit (Form 8880, form8880.go) and the earned income credit (Form
// 1040 line 27a with Schedule EIC, eic.go). Facts the rest of Input already
// has (wages, W-2 boxes 10 and 12, IRA contributions, Forms 1099-R, birth
// dates, Social Security number status) are read from there.
type CreditForms struct {
	// Taxpayer and Spouse are facts about the filers that only these credits
	// use. Spouse facts count only on a joint return.
	Taxpayer  FilerFacts `json:"taxpayer"`
	Spouse    FilerFacts `json:"spouse"`
	ChildCare ChildCare  `json:"childCare"`
	Education Education  `json:"education"`
	Savers    Savers     `json:"savers"`
	EIC       EIC        `json:"eic"`
}

// FilerFacts are facts about the taxpayer or the spouse.
type FilerFacts struct {
	// FullTimeStudent: enrolled full time at a school, or in a full-time
	// on-farm training course, during some part of 5 calendar months of the
	// year. A student gets no saver's credit, and a young student may get no
	// refundable American opportunity credit.
	FullTimeStudent bool `json:"fullTimeStudent,omitempty"`
	// CareDeemedMonths: months the person was a full-time student or was not
	// able to care for themselves. On a joint return Form 2441 treats such a
	// spouse as earning at least $250 a month ($500 with two or more
	// qualifying persons).
	CareDeemedMonths int `json:"careDeemedMonths,omitempty"`
	// EarnedHalfOfSupport: the person's earned income was at least half of
	// their own support. With NoParentAlive it decides whether a filer under
	// 24 can take part of the American opportunity credit as a refund.
	EarnedHalfOfSupport bool `json:"earnedHalfOfSupport,omitempty"`
	// NoParentAlive: neither of the person's parents was alive at the end of
	// the year.
	NoParentAlive bool `json:"noParentAlive,omitempty"`
	// QualifyingChildOfAnother: the person could be the qualifying child of
	// another taxpayer, which rules out the earned income credit.
	QualifyingChildOfAnother bool `json:"qualifyingChildOfAnother,omitempty"`
}

// ChildCare holds the Form 2441 inputs. Dependent care benefits paid by an
// employer are read from W-2 box 10.
type ChildCare struct {
	Providers []CareProvider `json:"providers,omitempty"` // Part I
	Persons   []CarePerson   `json:"persons,omitempty"`   // the qualifying persons (Part II line 2)
	// SelfEmployedBenefits: dependent care benefits from your own sole
	// proprietorship or partnership plan (Schedule K-1 box 13 code O). They go
	// on lines 12 and 22.
	SelfEmployedBenefits Amount `json:"selfEmployedBenefits"`
	GracePeriodCarryover Amount `json:"gracePeriodCarryover"` // line 13: last year's plan money used in this year's grace period
	Forfeited            Amount `json:"forfeited"`            // line 14: plan money forfeited or carried to next year (a positive amount)
	// PlanLimit: the most the employer's plan lets you exclude, when it is
	// less than the law's amount (line 21). Zero means the law's amount.
	PlanLimit Amount `json:"planLimit"`
	// IncurredNotPaid: care expenses for this year not paid by its end; they
	// count on line 16 only.
	IncurredNotPaid Amount `json:"incurredNotPaid"`
	// MFSUnmarried: married filing separately but treated as unmarried for
	// this credit (lived apart from the spouse the last 6 months, paid more
	// than half the cost of the home that was the qualifying person's main
	// home for more than half the year). Line A.
	MFSUnmarried bool `json:"mfsUnmarried,omitempty"`
	// SpouseEarnedIncome: married filing separately and not treated as
	// unmarried: the spouse's earned income, for line 19.
	SpouseEarnedIncome Amount        `json:"spouseEarnedIncome"`
	PriorYear          CarePriorYear `json:"priorYear"` // Worksheet A, line 9b
}

// CareProvider is a person or organization that provided the care.
type CareProvider struct {
	ID      string `json:"id,omitempty"` // opaque reference, echoed in the form's "ws." text
	Name    string `json:"name"`
	Address string `json:"address,omitempty"`
	// TIN is the provider's SSN, ITIN or EIN; TaxExempt prints "Tax-Exempt"
	// instead.
	TIN               string `json:"tin,omitempty"`
	TaxExempt         bool   `json:"taxExempt,omitempty"`
	HouseholdEmployee bool   `json:"householdEmployee,omitempty"`
	Paid              Amount `json:"paid"` // column (e): paid to the provider this year, including amounts the employer paid to a third party
}

// CarePerson is a qualifying person: a dependent child under 13, or a spouse
// or dependent who could not care for themselves and lived with you more than
// half the year.
type CarePerson struct {
	ID        string `json:"id,omitempty"` // opaque reference, echoed in the form's "ws." text
	FirstName string `json:"firstName,omitempty"`
	LastName  string `json:"lastName,omitempty"`
	BirthDate string `json:"birthDate,omitempty"` // YYYY-MM-DD
	// Disabled: not physically or mentally able to care for themselves.
	Disabled bool `json:"disabled,omitempty"`
	// Expenses: qualified expenses incurred and paid this year for this
	// person, including those paid with dependent care benefits. For a child
	// who turned 13, only the expenses before the birthday.
	Expenses Amount `json:"expenses"`
}

// CarePriorYear holds the last-year amounts Worksheet A uses for last year's
// care expenses paid this year (line 9b).
type CarePriorYear struct {
	ExpensesPaid Amount `json:"expensesPaid"` // last year's qualified expenses paid this year
	Line3        Amount `json:"line3"`        // last year's Form 2441 line 3
	Line6        Amount `json:"line6"`        // last year's Form 2441 line 6
	Benefits     Amount `json:"benefits"`     // last year's Form 2441 lines 24 and 25
	AGI          Amount `json:"agi"`          // last year's adjusted gross income
	// EarnedIncome: last year's earned income, the smaller of the two
	// spouses' on a joint return.
	EarnedIncome Amount `json:"earnedIncome"`
	TwoOrMore    bool   `json:"twoOrMore,omitempty"` // two or more qualifying persons last year
}

// ---------------------------------------------------------------------------
// Helpers shared by Forms 2441, 8863 and 8880 and the earned income credit.

// facts returns the credit facts of a filer.
func (r *ret) facts(o Owner) FilerFacts {
	if o == Spouse {
		if !r.joint() {
			return FilerFacts{}
		}
		return r.in.CreditForms.Spouse
	}
	return r.in.CreditForms.Taxpayer
}

// draftRef names instructions for which the IRS has posted a 2026 draft
// ("2026 Instructions for Form 2441 (IRS draft), line 8"); 2027 planning uses
// the 2026 draft.
func (r *ret) draftRef(what string) string {
	switch {
	case r.year == 2025:
		return "2025 " + what
	case r.year == 2026:
		return "2026 " + what + " (IRS draft)"
	}
	return fmt.Sprintf("2026 %s (IRS draft; assumed unchanged for %d)", what, r.year)
}

// fullName joins a first and last name.
func fullName(first, last string) string {
	return strings.TrimSpace(strings.TrimSpace(first) + " " + strings.TrimSpace(last))
}

// birthYearAge is the age reached by December 31, counting birthdays (the
// child age tests of Rev. Rul. 2003-72); ok is false when the date is missing.
func (r *ret) birthYearAge(birth string) (age int, ok bool) {
	b, err := time.Parse(time.DateOnly, birth)
	if err != nil {
		return 0, false
	}
	return r.year - b.Year(), true
}

// checkDate validates an optional YYYY-MM-DD input.
func checkDate(field, d string) error {
	if d == "" {
		return nil
	}
	if _, err := time.Parse(time.DateOnly, d); err != nil {
		return &InputError{Field: field, Msg: fmt.Sprintf("invalid date %q (use YYYY-MM-DD)", d)}
	}
	return nil
}

// dollarText writes whole dollars with thousands separators: 12345 -> "$12,345".
func dollarText(d int64) string {
	neg := d < 0
	if neg {
		d = -d
	}
	s := fmt.Sprintf("%d", d)
	for i := len(s) - 3; i > 0; i -= 3 {
		s = s[:i] + "," + s[i:]
	}
	if neg {
		return "-$" + s
	}
	return "$" + s
}

// s3Lines lists Schedule 3 lines as explanation inputs: the credits a
// credit limit worksheet subtracts.
func (r *ret) s3Lines(keys ...string) []ExplainInput {
	var out []ExplainInput
	for _, k := range keys {
		if v := r.s3.Lines[k]; v != 0 {
			out = append(out, ln("Schedule 3 line "+k, "f1040s3:"+k, v))
		}
	}
	return out
}

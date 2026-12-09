package calc

import (
	"fmt"
	"strings"
	"time"
)

// Form 8889, Health Savings Accounts, one per person with an account:
//   - Part I: the deduction (Schedule 1 line 13) from the monthly limit with
//     the last-month rule, the catch-up at 55, employer contributions (W-2
//     box 12 code W), an IRA funding distribution, the family limit spouses
//     share, and the part of last year's excess that this year's room absorbs;
//   - Part II: taxable distributions (Schedule 1 line 8f) and the additional
//     20% tax (Schedule 2), with the rules for an account whose owner died
//     (hsaDistributions);
//   - Part III: income and the additional 10% tax for leaving a testing
//     period.
//
// Excess employer contributions, the earnings on excess contributions taken
// out, and the earnings of an inherited account after the date of death are
// other income (Schedule 1 line 8z). The 6% excise tax on excess
// contributions belongs to Form 5329 (Part VII), which reads lines 2, 8, 11,
// 12 and 16 of this form; last year's excess and this year's excess taken
// out by the due date are Form 5329 facts (OtherTaxForms.IRAs), and line 13
// reads the first.
//
// Form 1040 gets two worksheet lines (whole dollars) for each person with an
// account of their own: ws.hsa.<owner>.room, the limit left for direct
// contributions, and ws.hsa.<owner>.excess, the contributions over the limit
// not taken out yet (the 6% tax applies to them).
//
// The whole form is figured in SlotAdjustments: it runs before the income
// totals and line 13 are written, and nothing earlier reads Form 8889.
func init() { register(SlotAdjustments, "f8889", form8889) }

// How a Form 1099-SA is reported: its box 3 code and, for a payout after the
// owner's death, who received the account.
const (
	hsaOwn       = iota // the person's own account
	hsaSpouse           // code 4 to the surviving spouse, who became the owner: reported like the spouse's own
	hsaInherited        // code 4 to another person, in the year of death
	hsaEstate           // code 4 to the estate, on the decedent's final return
	hsaLater            // code 6, another person after the year of death: not on Form 8889
)

// hsaForm is one person's Form 8889.
type hsaForm struct {
	owner    Owner
	in       *HSAPerson
	form     *Form
	onReturn bool  // false for the spouse's account on a separate return (used only to share the family limit)
	kinds    []int // how each distribution is reported (hsaOwn and so on)
	assumed  []bool
	// partI: the person has an account of their own; an entry that only
	// reports accounts received from someone other than a spouse skips Part
	// I ("Death of HSA account beneficiary").
	partI bool

	known     bool // the coverage months were entered
	eligible  [12]bool
	family    [12]bool
	age55     bool
	age65     bool // 65 or older all year
	turns65   bool // reaches 65 during the year
	lastMonth bool // eligible on December 1: the last-month rule applies
	full      int64

	chart, familyChart  int64 // Line 3 Limitation Chart totals
	monthlyLimit        int64 // the chart total divided by 12
	familyMonths, elMos int

	// Lines, whole dollars.
	l2, l3, l4, l5, l6, l7, l8, l9, l10, l11, l12, l13   int64
	familyPart, otherPart                                int64 // line 5 split into the family months and the rest
	shared                                               bool
	share                                                int64 // basis points of the family part, when shared
	absorbed                                             int64 // last year's excess deducted this year
	l14a, l14b, l14c, l15, l16, l17b, l18, l19, l20, l21 int64

	ownExcess, employerExcess, employerIncome int64
	excessLeft                                int64 // excess contributions not taken out: the 6% tax applies
	room                                      int64
	in9                                       []ExplainInput
}

func (r *ret) ref8889(what string) string {
	switch {
	case r.year == 2025:
		return "2025 Instructions for Form 8889, " + what
	case r.year == 2026:
		return "2026 Instructions for Form 8889 (IRS draft, Jul 21, 2026), " + what
	}
	return fmt.Sprintf("2026 Instructions for Form 8889 (IRS draft), used for %d planning, %s", r.year, what)
}

func form8889(r *ret) error {
	st, err := r.payForms()
	if err != nil {
		return err
	}
	people := r.in.PaymentForms.HSA
	married := r.st == "mfj" || r.st == "mfs"
	byOwner := map[Owner]*hsaForm{}
	for i := range people {
		p := &people[i]
		o := ownerOf(p.Owner)
		byOwner[o] = &hsaForm{owner: o, in: p, onReturn: o == Taxpayer || r.st == "mfj"}
	}
	// Employer contributions (W-2 box 12 code W) need Form 8889 even when no
	// account facts were given; the coverage is then assumed, with a note.
	for _, o := range []Owner{Taxpayer, Spouse} {
		if byOwner[o] == nil && r.hsaCodeW(o) {
			byOwner[o] = &hsaForm{owner: o, in: &HSAPerson{Owner: o}, onReturn: true}
		}
	}
	if len(byOwner) == 0 {
		return nil
	}
	py, err := paymentsFor(r.year)
	if err != nil {
		return err
	}
	for _, h := range byOwner {
		for _, d := range h.in.Distributions {
			k, a := r.hsaKind(d)
			h.kinds = append(h.kinds, k)
			h.assumed = append(h.assumed, a)
		}
		h.partI = r.hsaPartI(h)
	}
	// Eligibility month by month first, for both spouses: when both are
	// eligible and either has family coverage, both are treated as having
	// only the family coverage.
	for _, o := range []Owner{Taxpayer, Spouse} {
		if h := byOwner[o]; h != nil {
			r.hsaMonths(h)
		}
	}
	if t, s := byOwner[Taxpayer], byOwner[Spouse]; married && t != nil && s != nil {
		for m := 0; m < 12; m++ {
			if t.eligible[m] && s.eligible[m] && (t.family[m] || s.family[m]) {
				t.family[m], s.family[m] = true, true
			}
		}
	}
	for _, o := range []Owner{Taxpayer, Spouse} {
		if h := byOwner[o]; h != nil {
			r.hsaLimit(h, py.HSA.Value, married, byOwner[otherOwner(o)])
			st.hsa = append(st.hsa, h)
		}
	}
	r.hsaShare(byOwner[Taxpayer], byOwner[Spouse])
	if t := byOwner[Taxpayer]; r.st == "mfs" && byOwner[Spouse] == nil && t != nil && t.familyPart > 0 {
		r.note(NoteAssumption, "f8889", "6", "On a separate return, a family limit is shared with a spouse who also has a health savings account; SerieX assumed your spouse has none, so the whole family limit is yours.")
	}
	for _, h := range st.hsa {
		if !h.onReturn {
			continue
		}
		h.l8 = h.l6 + h.l7
		h.l12 = max0(h.l8 - h.l11)
		if h.required() {
			r.hsaWrite(h, py)
		}
		r.hsaAfterDeath(h)
		h.room = max0(h.l12 - h.l2 - h.absorbed)
		if h.partI && (h.required() || h.elMos > 0) {
			who := r.name(h.owner)
			r.put(r.f1040, "ws.hsa."+string(h.owner)+".room", h.room, ex(fmt.Sprintf("Health savings account room left, %s", who),
				"The limit left for direct contributions (Form 8889 line 12) less the contributions made for the year and last year's excess it absorbs; contributions count until the April due date.", r.ref8889("Line 13")))
			r.put(r.f1040, "ws.hsa."+string(h.owner)+".excess", h.excessLeft, ex(fmt.Sprintf("Health savings account contributions over the limit, %s", who),
				"Form 8889 line 2 less line 12, plus employer contributions over line 8 less line 10, less the excess already taken out by the due date: what still owes the 6% tax unless it is taken out.", r.ref8889("Excess Contributions You Make and Excess Employer Contributions")))
		}
	}
	return nil
}

func otherOwner(o Owner) Owner {
	if o == Spouse {
		return Taxpayer
	}
	return Spouse
}

// hsaCodeW reports employer contributions (W-2 box 12 code W) for a person.
func (r *ret) hsaCodeW(o Owner) bool {
	for _, w := range r.in.W2s {
		if ownerOf(w.Owner) != o {
			continue
		}
		for _, b := range w.Box12 {
			if strings.EqualFold(strings.TrimSpace(b.Code), "W") && b.Amount.Cents > 0 {
				return true
			}
		}
	}
	return false
}

// diedThisYear reports a person on this return who died during the year.
func (r *ret) diedThisYear(o Owner) bool {
	p := r.person(o)
	return p != nil && p.DeathDate != ""
}

// hsaKind tells how a Form 1099-SA is reported (Instructions for Forms
// 1099-SA and 5498-SA, box 3 and Death of Account Holder; Instructions for
// Form 8889, Death of Account Beneficiary). assumed is true when a code 4
// payout does not say who received the account: the surviving spouse is
// assumed when someone on this married return died during the year,
// another person otherwise.
func (r *ret) hsaKind(d HSADistribution) (kind int, assumed bool) {
	switch d.Code {
	case "6":
		return hsaLater, false
	case "4":
	default:
		return hsaOwn, false
	}
	switch d.Beneficiary {
	case BeneficiarySpouse:
		return hsaSpouse, false
	case BeneficiaryOther:
		return hsaInherited, false
	case BeneficiaryEstate:
		return hsaEstate, false
	}
	if (r.st == "mfj" || r.st == "mfs") && (r.diedThisYear(Taxpayer) || r.diedThisYear(Spouse)) {
		return hsaSpouse, true
	}
	return hsaInherited, true
}

// hsaPartI reports that the person has an account of their own, so Part I
// applies: anything other than payouts of accounts received from someone
// other than a spouse.
func (r *ret) hsaPartI(h *hsaForm) bool {
	p := h.in
	if len(p.Distributions) == 0 {
		return true
	}
	for _, k := range h.kinds {
		if k == hsaOwn || k == hsaSpouse {
			return true
		}
	}
	for _, a := range []Amount{p.Contributions, p.FundingDistribution, p.ArcherMSA, p.EmployerForLastYear, p.EmployerAfterYear, p.LastMonthRuleIncome, p.FundingDistributionIncome} {
		if a.Cents != 0 {
			return true
		}
	}
	for _, c := range p.Coverage {
		if c == CoverageSelf || c == CoverageFamily {
			return true
		}
	}
	return h.onReturn && r.hsaCodeW(h.owner)
}

// hsaMonths works out the months the person was an eligible individual and
// the coverage on the first day of each.
func (r *ret) hsaMonths(h *hsaForm) {
	if p := r.person(h.owner); p != nil && p.BirthDate != "" {
		h.age55 = r.ageAtYearEnd(p.BirthDate) >= 55
		if b, err := time.Parse(time.DateOnly, p.BirthDate); err == nil {
			// A person is 65 from the day before the 65th birthday, as in the
			// core's other age-65 tests.
			at65 := b.AddDate(65, 0, -1)
			h.age65 = !at65.After(payDay(r.year, time.January, 1))
			h.turns65 = !h.age65 && !at65.After(payDay(r.year, time.December, 31))
		}
	}
	h.known = len(h.in.Coverage) == 12
	if !h.partI {
		return
	}
	dependent := (h.owner == Taxpayer && r.in.TaxpayerCanBeClaimed) || (h.owner == Spouse && r.in.SpouseCanBeClaimed)
	var medicare time.Time
	if h.in.MedicareStart != "" {
		medicare, _ = payParseDay(h.in.MedicareStart)
	}
	for m := 0; m < 12; m++ {
		c := CoverageSelf // assumed when the months are not entered
		if h.known {
			c = h.in.Coverage[m]
		}
		first := payDay(r.year, time.Month(m+1), 1)
		onMedicare := !medicare.IsZero() && !first.Before(medicare)
		h.eligible[m] = (c == CoverageSelf || c == CoverageFamily) && !onMedicare && !dependent
		h.family[m] = h.eligible[m] && c == CoverageFamily
	}
}

// required reports money in or out of the account, or testing-period
// income: the form must then be filed. A payout after the year of death
// (code 6) is not on the form.
func (h *hsaForm) required() bool {
	p := h.in
	if h.l2 != 0 || h.l9 != 0 || h.l10 != 0 || p.LastMonthRuleIncome.Cents != 0 || p.FundingDistributionIncome.Cents != 0 {
		return true
	}
	for _, k := range h.kinds {
		if k != hsaLater {
			return true
		}
	}
	return false
}

// hsaLimit figures Part I through line 5, line 7 and lines 9 to 11; line 6
// waits for the family limit to be shared.
func (r *ret) hsaLimit(h *hsaForm, lim hsaLimits, married bool, spouse *hsaForm) {
	// Employer contributions (line 9): W-2 box 12 code W with the Employer
	// Contribution Worksheet. The spouse's W-2s are on the spouse's own
	// return when filing separately.
	var w int64
	if h.onReturn {
		for _, x := range r.in.W2s {
			if ownerOf(x.Owner) != h.owner {
				continue
			}
			for _, b := range x.Box12 {
				if strings.EqualFold(strings.TrimSpace(b.Code), "W") {
					w += b.Amount.Cents
					h.in9 = append(h.in9, in("W-2 box 12 code W, "+x.Employer, b.Amount))
				}
			}
		}
	}
	if a := h.in.EmployerForLastYear; a.Cents != 0 {
		w -= a.Cents
		h.in9 = append(h.in9, in("Less employer contributions for last year in the W-2", Amount{Cents: -a.Cents, Src: a.Src}))
	}
	if a := h.in.EmployerAfterYear; a.Cents != 0 {
		w += a.Cents
		h.in9 = append(h.in9, in("Employer contributions for this year made next year", a))
	}
	h.l9 = max0(dollars(w))
	h.l10 = dollars(h.in.FundingDistribution.Cents)
	h.l11 = h.l9 + h.l10
	h.l2 = dollars(h.in.Contributions.Cents)

	// Line 3: the Line 3 Limitation Chart, month by month. A self-only month
	// includes the catch-up at 55; a family month includes it only for an
	// unmarried person (a married person's goes on line 7).
	monthly := func(fam bool) int64 {
		switch {
		case fam && !married && h.age55:
			return lim.Family + lim.CatchUp
		case fam:
			return lim.Family
		case h.age55:
			return lim.SelfOnly + lim.CatchUp
		}
		return lim.SelfOnly
	}
	for m := 0; m < 12; m++ {
		if !h.eligible[m] {
			continue
		}
		h.elMos++
		a := monthly(h.family[m])
		h.chart += a
		if h.family[m] {
			h.familyMonths++
			h.familyChart += a
		}
	}
	who := r.name(h.owner)
	if h.onReturn && h.partI && !h.known && h.required() {
		assumed := "self-only coverage all year"
		if h.familyMonths > 0 && spouse != nil {
			assumed = fmt.Sprintf("coverage all year, family coverage in the months %s has family coverage (it covers both spouses)", r.name(spouse.owner))
		}
		r.note(NoteAssumption, "f8889", "3", fmt.Sprintf("The months of high-deductible health plan coverage for %s's health savings account are not entered, so SerieX assumed %s. Add the coverage in Details.", who, assumed))
	}
	if h.onReturn && h.required() && ((h.owner == Taxpayer && r.in.TaxpayerCanBeClaimed) || (h.owner == Spouse && r.in.SpouseCanBeClaimed)) {
		r.note(NoteLimit, "f8889", "13", fmt.Sprintf("%s can be claimed as someone's dependent, so health savings account contributions can't be deducted.", who))
	}
	h.monthlyLimit = mulFrac(h.chart, 1, 12)
	h.lastMonth = h.eligible[11]
	h.l3 = h.monthlyLimit
	if h.lastMonth {
		// Eligible on December 1: treated as eligible all year with
		// December's coverage; with a change of coverage, the larger of
		// that and the month-by-month limit.
		h.full = monthly(h.family[11])
		h.l3 = max64(h.full, h.monthlyLimit)
	}
	h.l4 = dollars(h.in.ArcherMSA.Cents)
	h.l5 = max0(h.l3 - h.l4)
	// The family part of line 5 (Step 1 of the line 6 instructions): the
	// limit for the months of family coverage, less the same line 4.
	switch {
	case h.lastMonth && h.family[11]:
		h.familyPart = h.l5
	case h.lastMonth && h.full > h.monthlyLimit:
		h.familyPart = 0 // treated as self-only all year
	default:
		h.familyPart = min64(max0(mulFrac(h.familyChart, 1, 12)-h.l4), h.l5)
	}
	h.otherPart = h.l5 - h.familyPart
	h.l6 = h.l5
	// Line 7: a married person's catch-up at 55, for the months of family
	// coverage (not shared between spouses).
	if married && h.age55 && h.familyMonths > 0 {
		months := int64(h.familyMonths)
		if h.lastMonth && h.family[11] {
			months = 12
		}
		h.l7 = mulFrac(lim.CatchUp*months, 1, 12)
	}
}

// hsaShare divides the family limit between spouses who both have an
// account and family coverage (line 6): equally unless they agree otherwise.
// With no stated share on a joint return, the division moves so that neither
// spouse is over the limit while the other has room.
func (r *ret) hsaShare(t, s *hsaForm) {
	if t == nil || s == nil || t.familyPart <= 0 || s.familyPart <= 0 {
		return
	}
	bt, stated := int64(5000), false
	switch {
	case t.in.FamilyShare != nil:
		bt, stated = int64(*t.in.FamilyShare)*100, true
		if s.in.FamilyShare != nil && *t.in.FamilyShare+*s.in.FamilyShare != 100 {
			r.note(NoteAssumption, "f8889", "6", fmt.Sprintf("The shares of the family limit don't add up to 100%%; %s's share of %d%% was used and %s gets the rest.", r.name(Taxpayer), *t.in.FamilyShare, r.name(Spouse)))
		}
	case s.in.FamilyShare != nil:
		bt, stated = 10000-int64(*s.in.FamilyShare)*100, true
	}
	alloc := func(h *hsaForm, bp int64) int64 { return mulFrac(h.familyPart, bp, 10000) }
	over := func(h *hsaForm, bp int64) int64 { return h.l2 + h.l9 + h.l10 - (alloc(h, bp) + h.otherPart + h.l7) }
	if !stated && r.st == "mfj" {
		et, es := over(t, bt), over(s, 10000-bt)
		switch {
		case et > 0 && es < 0:
			bt += min64(ceilDiv(et*10000, t.familyPart), (-es*10000)/s.familyPart, 10000-bt)
		case es > 0 && et < 0:
			bt -= min64(ceilDiv(es*10000, s.familyPart), (-et*10000)/t.familyPart, bt)
		}
	}
	t.shared, s.shared = true, true
	t.share, s.share = bt, 10000-bt
	t.l6 = alloc(t, bt) + t.otherPart
	s.l6 = alloc(s, 10000-bt) + s.otherPart
}

func ceilDiv(a, b int64) int64 {
	if b <= 0 {
		return 0
	}
	return (a + b - 1) / b
}

// hsaWrite writes the person's form and adds its amounts to the return.
func (r *ret) hsaWrite(h *hsaForm, py *paymentsYear) {
	h.form = r.formCopy("f8889", 0, string(h.owner))
	f := h.form
	p := h.in
	who := r.name(h.owner)
	lim := py.HSA.Value
	ref := func(line string) string { return r.fref("Form 8889", "line "+line) }
	l := func(line string) string { return payLineRef(f, line) }

	facts := r.iraFacts(h.owner) // the Form 5329 facts of the person
	if h.partI {
		r.check(f, "1.family", h.familyMonths > 0 && (h.family[11] || 2*h.familyMonths >= h.elMos))
		r.check(f, "1.self_only", h.elMos > 0 && !f.Checks["1.family"])
		r.put(f, "2", h.l2, ex("HSA contributions you made", "Contributions made directly for the year (not through payroll), including those made by the April due date of next year.", ref("2"), in("Contributions made directly, "+who, p.Contributions)))

		// Line 3, explained.
		wref := r.ref8889("Line 3 and the Line 3 Limitation Chart and Worksheet")
		var why string
		switch {
		case !h.known:
			why = fmt.Sprintf("%s's coverage months are not entered, so SerieX assumed coverage all year: %s.", who, payMoney(h.l3))
			if h.familyMonths > 0 {
				why += fmt.Sprintf(" %s has family coverage, and family coverage counts for both spouses.", r.name(otherOwner(h.owner)))
			}
		case h.elMos == 0:
			why = fmt.Sprintf("%s was not an eligible individual in any month (no high-deductible health plan, Medicare, or claimed as a dependent), so the limit is 0.", who)
		case h.lastMonth && h.monthlyLimit > h.full:
			why = fmt.Sprintf("%s was covered on December 1, but month by month the limit (%s) is more than the full-year amount for December's %s coverage (%s), so it is used.", who, payMoney(h.monthlyLimit), coverageWord(h.family[11]), payMoney(h.full))
		case h.lastMonth && h.elMos == 12 && h.full == h.monthlyLimit:
			why = fmt.Sprintf("%s had %s coverage all year: %s.", who, coverageWord(h.family[11]), payMoney(h.l3))
		case h.lastMonth:
			why = fmt.Sprintf("%s was an eligible individual on December 1, so the last-month rule treats December's %s coverage as covering the whole year: %s.", who, coverageWord(h.family[11]), payMoney(h.full))
			if h.full > h.monthlyLimit {
				why += fmt.Sprintf(" Month by month it would be %s.", payMoney(h.monthlyLimit))
				r.note(NoteReview, "f8889", "3", fmt.Sprintf("%s's limit uses the last-month rule: %s of it depends on staying covered by a high-deductible health plan through December %d. Otherwise that part becomes income next year, plus a 10%% tax.", who, payMoney(h.full-h.monthlyLimit), r.year+1))
			}
		default:
			why = fmt.Sprintf("%s was not covered on December 1, so the limit is figured month by month: %s for %d eligible months, divided by 12.", who, payMoney(h.chart), h.elMos)
		}
		if h.age55 && h.chart > 0 && (h.familyMonths < h.elMos || !(r.st == "mfj" || r.st == "mfs")) {
			why += fmt.Sprintf(" It includes the %s catch-up for people 55 or older.", payMoney(lim.CatchUp))
		}
		r.put(f, "3", h.l3, ex("Contribution limit", why, wref))
		r.put(f, "ws.chart", h.chart, ex("Line 3 Limitation Chart total", "The limit of each eligible month added up: the self-only or family amount, plus the catch-up where it applies.", wref))
		if h.l4 != 0 {
			r.put(f, "4", h.l4, ex("Archer MSA contributions", "Contributions to Archer MSAs for the year (Form 8853 lines 1 and 2).", ref("4"), in("Archer MSA contributions", p.ArcherMSA)))
		}
		r.put(f, "5", h.l5, ex("Limit less Archer MSA contributions", "Line 3 less line 4; if zero or less, 0.", ref("5"), ln("Line 3", l("3"), h.l3), ln("Line 4", l("4"), -h.l4)))
		if h.shared {
			r.put(f, "6", h.l6, ex("Your share of the family limit", fmt.Sprintf("Both spouses have a health savings account and family coverage, so they share the family limit for the months of family coverage (%s): %s's share is %s%%%s.",
				payMoney(h.familyPart), who, bpPercent(h.share), plusOther(h.otherPart)), r.ref8889("Line 6")))
		} else {
			r.put(f, "6", h.l6, ex("Contribution limit", "The amount from line 5.", ref("6"), ln("Line 5", l("5"), h.l5)))
		}
		if h.l7 != 0 {
			r.put(f, "7", h.l7, ex("Additional contribution amount (age 55 or older)", fmt.Sprintf("%s is 55 or older and married with family coverage: %s for each month of family coverage, divided by 12.", who, payMoney(lim.CatchUp)), r.ref8889("Line 7 and the Additional Contribution Amount Worksheet")))
		}
		r.put(f, "8", h.l8, ex("Total limit", "Add lines 6 and 7.", ref("8"), ln("Line 6", l("6"), h.l6), ln("Line 7", l("7"), h.l7)))
		if h.l9 != 0 {
			r.put(f, "9", h.l9, ex("Employer contributions", "Form W-2 box 12 code W (payroll contributions count as the employer's), adjusted by the Employer Contribution Worksheet.", r.ref8889("Line 9 and the Employer Contribution Worksheet"), h.in9...))
		}
		if h.l10 != 0 {
			r.put(f, "10", h.l10, ex("Qualified HSA funding distribution", "Money moved from an IRA straight to the account.", ref("10"), in("IRA to HSA transfer", p.FundingDistribution)))
		}
		if h.l11 != 0 {
			r.put(f, "11", h.l11, ex("Employer contributions and funding distribution", "Add lines 9 and 10.", ref("11"), ln("Line 9", l("9"), h.l9), ln("Line 10", l("10"), h.l10)))
		}
		r.put(f, "12", h.l12, ex("Limit left for your own contributions", "Line 8 less line 11; if zero or less, 0.", ref("12"), ln("Line 8", l("8"), h.l8), ln("Line 11", l("11"), -h.l11)))
	}

	// Part II comes before line 13: last year's excess is reduced by this
	// year's taxable distributions before this year's room absorbs it.
	r.hsaDistributions(h, py)

	if h.partI {
		// Line 13: the smaller of lines 2 and 12, plus the part of last
		// year's excess that this year's unused limit absorbs (Instructions
		// for Form 5329, line 43).
		h.l13 = min64(h.l2, h.l12)
		formula := "The smaller of line 2 or line 12."
		inputs := []ExplainInput{ln("Line 2", l("2"), h.l2), ln("Line 12", l("12"), h.l12)}
		if prior := dollars(facts.PriorExcessHSA.Cents); prior > 0 {
			h.absorbed = min64(max0(h.l12-h.l2), max0(prior-h.l16))
			inputs = append(inputs, in("Last year's excess contributions (last year's Form 5329)", facts.PriorExcessHSA))
			if h.absorbed > 0 {
				h.l13 += h.absorbed
				formula = fmt.Sprintf("The smaller of line 2 or line 12, plus %s of last year's excess contributions that this year's unused limit absorbs (Instructions for Form 5329, line 43).", payMoney(h.absorbed))
			}
		}
		r.put(f, "13", h.l13, ex("HSA deduction", formula, r.ref8889("Line 13"), inputs...))
	}

	// Contributions over the limit (Line 13 instructions). The employer's
	// part is income unless the employer already put it in W-2 box 1.
	h.employerExcess = max0(h.l9 - max0(h.l8-h.l10))
	h.ownExcess = max0(h.l2 - h.l12)
	if h.employerExcess > 0 && !p.ExcessEmployerInWages {
		h.employerIncome = h.employerExcess
	}
	h.excessLeft = max0(h.ownExcess + h.employerExcess - dollars(facts.ExcessHSAWithdrawn.Cents))
	if h.excessLeft > 0 {
		dd, _ := payDatesFor(r.year)
		r.note(NoteReview, "f8889", "13", fmt.Sprintf("%s's health savings account got %s more than the %d limit. Take it out with its earnings by %s (or the extended due date), or a 6%% tax applies each year it stays (Form 5329).",
			who, payMoney(h.excessLeft), r.year, payMustDay(dd.Return).Format("Jan 2, 2006")))
	}
	if h.employerIncome > 0 {
		r.addOtherIncome(h.employerIncome, "Excess employer HSA contributions", ln("Employer HSA contributions over the limit, "+who, l("9"), h.employerIncome))
	}

	// Part III.
	h.l18 = dollars(p.LastMonthRuleIncome.Cents)
	h.l19 = dollars(p.FundingDistributionIncome.Cents)
	h.l20 = h.l18 + h.l19
	if h.l20 != 0 {
		if h.l18 != 0 {
			r.put(f, "18", h.l18, ex("Last-month rule", "Contributions allowed only by the last-month rule, now income because coverage ended during the testing period.", r.ref8889("Line 18"), in("Last-month rule income", p.LastMonthRuleIncome)))
		}
		if h.l19 != 0 {
			r.put(f, "19", h.l19, ex("Qualified HSA funding distribution", "An IRA funding distribution, now income because coverage ended during its testing period.", r.ref8889("Line 19"), in("Funding distribution income", p.FundingDistributionIncome)))
		}
		r.put(f, "20", h.l20, ex("Total income", "Add lines 18 and 19; it goes on Schedule 1 line 8f.", ref("20"), ln("Line 18", l("18"), h.l18), ln("Line 19", l("19"), h.l19)))
		h.l21 = mul(h.l20, py.HSATesting.Value)
		r.put(f, "21", h.l21, ex("Additional tax", "Line 20 times 10%; it goes on Schedule 2.", ref("21"), ln("Line 20", l("20"), h.l20)))
	}

	r.attach(f)
	r.hsaDeduction += h.l13
	r.hsaIncome += h.l16 + h.l20
	r.hsaExtraTax += h.l17b
	r.hsaTestingTax += h.l21
}

func coverageWord(family bool) string {
	if family {
		return "family"
	}
	return "self-only"
}

// hsaDistributions fills Part II. A payout after the owner's death follows
// who received the account (Instructions for Form 8889, Death of Account
// Beneficiary; IRC 223(f)(8)):
//   - the surviving spouse becomes the owner, so the payout is reported
//     like the spouse's own, and the 20% tax applies unless the spouse is 65
//     or older or disabled;
//   - for another person, the account's value on the date of death (box 4)
//     goes on line 14a and the decedent's medical costs that person paid
//     within a year on line 15; no 20% tax; the earnings since the death
//     (box 1 over box 4) are other income;
//   - for the estate, on the decedent's final return, the value on the date
//     of death goes on line 14a with no 20% tax; the earnings since belong to
//     the estate.
//
// Code 6 payouts are not on the form (hsaAfterDeath).
func (r *ret) hsaDistributions(h *hsaForm, py *paymentsYear) {
	f := h.form
	who := r.name(h.owner)
	ref := func(line string) string { return r.fref("Form 8889", "line "+line) }
	l := func(line string) string { return payLineRef(f, line) }
	var gross, out, medical, taxableNoExc, earnings, afterDeath int64
	var in14a, in14b, in15, earnIn, afterIn []ExplainInput
	exceptAll := h.age65 || h.in.Disabled
	excepted, inherited, estate, listed := false, false, false, false
	for i, d := range h.in.Distributions {
		kind := h.kinds[i]
		if kind == hsaLater {
			continue
		}
		listed = true
		payer := ""
		if d.Payer != "" {
			payer = ", " + d.Payer
		}
		g, label := d.Gross, "Form 1099-SA box 1"+payer
		back := d.RolledOver.Cents
		if d.Code == "2" {
			back = g.Cents // excess contributions taken out by the due date
		}
		med := d.Medical.Cents
		death := kind == hsaInherited || kind == hsaEstate
		if death {
			// The account stopped being an HSA on the date of death: its
			// value then is income, whatever was paid out this year.
			back = 0
			if d.RolledOver.Cents != 0 {
				r.note(NoteReview, "f8889", "14b", fmt.Sprintf("Only a surviving spouse can roll over an inherited health savings account, so the %s entered as rolled over for %s doesn't reduce the income.", payMoney(dollars(d.RolledOver.Cents)), who))
			}
			if d.DeathValue.Cents > 0 {
				g, label = d.DeathValue, "Form 1099-SA box 4, value on the date of death"+payer
				switch e := d.Gross.Cents - d.DeathValue.Cents; {
				case e > 0 && kind == hsaInherited:
					afterDeath += e
					afterIn = append(afterIn, ExplainInput{Label: "Form 1099-SA box 1 over box 4, earned after the date of death" + payer, Cents: e, Src: d.Gross.Src})
				case e > 0:
					r.note(NoteReview, "f8889", "14a", fmt.Sprintf("The %s the account earned after the date of death is the estate's income (Form 1041), not this return's.", payMoney(dollars(e))))
				case e < 0:
					r.note(NoteReview, "f8889", "14a", fmt.Sprintf("Only part of the account was paid out this year, but its whole value on the date of death (%s) is income this year. What it earns after that date is income when it is paid out.", payMoney(dollars(d.DeathValue.Cents))))
				}
			} else {
				r.note(NoteReview, "f8889", "14a", fmt.Sprintf("The Form 1099-SA%s is a payout after the owner's death: enter its box 4 (the value on the date of death), which is the income. SerieX used box 1 until then.", payer))
			}
		}
		switch {
		case kind == hsaInherited:
			inherited = true
		case kind == hsaEstate:
			estate = true
			if med != 0 {
				r.note(NoteReview, "f8889", "15", fmt.Sprintf("Medical costs paid after the death don't reduce the value of an account that went to the estate. If the estate paid the decedent's medical costs within a year, they can be deducted on Schedule A of %s's final return instead.", who))
			}
			med = 0
		}
		if h.assumed[i] {
			what := "the surviving spouse, who now owns it, so it is reported like the spouse's own account"
			if kind == hsaInherited {
				what = "someone other than a spouse, so its value on the date of death is income"
			}
			r.note(NoteAssumption, "f8889", "14a", fmt.Sprintf("The Form 1099-SA%s (code 4) doesn't say who received the account after its owner died. SerieX assumed %s. Choose who received it in Details.", payer, what))
		}
		gross += g.Cents
		in14a = append(in14a, in(label, g))
		if back != 0 {
			out += back
			in14b = append(in14b, in(label+", rolled over or excess taken out", Amount{Cents: back, Src: g.Src}))
		}
		net := max0(g.Cents - back)
		medical += med
		if med != 0 {
			what := "Qualified medical costs paid with it"
			if death {
				what = "The decedent's medical costs paid within a year after the death"
			}
			in15 = append(in15, in(what, d.Medical))
		}
		if taxable := net - min64(med, net); taxable > 0 {
			if exceptAll || d.Code == "3" || death {
				excepted = true
			} else {
				taxableNoExc += taxable
			}
		}
		if d.EarningsOnExcess.Cents != 0 {
			earnings += d.EarningsOnExcess.Cents
			earnIn = append(earnIn, in("Form 1099-SA box 2, earnings on excess contributions, "+who, d.EarningsOnExcess))
		}
	}
	if !listed {
		return
	}
	switch {
	case inherited && h.partI:
		r.note(NoteUnsupported, "f8889", "", fmt.Sprintf("%s has a health savings account of their own and one received after its owner died. The IRS wants a separate Form 8889 marked \"statement\" for each account, and one Form 8889 that adds them up. SerieX makes only the one that adds them up; make the statements by hand.", who))
	case inherited || estate:
		msg := fmt.Sprintf("Write \"Death of HSA account beneficiary\" across the top of %s's Form 8889.", who)
		if !h.partI {
			msg += " Part I stays empty."
		}
		r.note(NoteReview, "f8889", "", msg)
	}
	h.l14a = dollars(gross)
	h.l14b = dollars(out)
	h.l14c = h.l14a - h.l14b
	h.l15 = dollars(medical)
	h.l16 = max0(h.l14c - h.l15)
	formula14a := "Box 1 of every Form 1099-SA from a health savings account."
	formula15 := "Medical costs paid with the distributions, not reimbursed otherwise, and incurred after the account was set up."
	if inherited || estate {
		formula14a = "Box 1 of every Form 1099-SA from a health savings account; for an account received after its owner died by someone other than the spouse, its value on the date of death (box 4) instead."
	}
	if inherited {
		formula15 += " For an account received from someone other than a spouse: the decedent's medical costs paid within a year after the death."
	}
	r.put(f, "14a", h.l14a, ex("Total HSA distributions", formula14a, r.ref8889("Line 14a and Death of Account Beneficiary"), in14a...))
	if h.l14b != 0 {
		r.put(f, "14b", h.l14b, ex("Distributions rolled over, and excess contributions taken out", "Amounts put back into an HSA within 60 days, and excess contributions (with their earnings) withdrawn by the due date.", r.ref8889("Line 14b"), in14b...))
	}
	r.put(f, "14c", h.l14c, ex("Distributions less line 14b", "Line 14a less line 14b.", ref("14c"), ln("Line 14a", l("14a"), h.l14a), ln("Line 14b", l("14b"), -h.l14b)))
	r.put(f, "15", h.l15, ex("Qualified medical expenses paid with HSA distributions", formula15, r.ref8889("Line 15"), in15...))
	r.put(f, "16", h.l16, ex("Taxable HSA distributions", "Line 14c less line 15; if zero or less, 0. It goes on Schedule 1 line 8f.", ref("16"), ln("Line 14c", l("14c"), h.l14c), ln("Line 15", l("15"), -h.l15)))
	if h.l16 > 0 {
		base := min64(dollars(taxableNoExc), h.l16)
		r.check(f, "17a", excepted || base < h.l16)
		if base > 0 {
			h.l17b = mul(base, py.HSAExtra.Value)
			why := "20% of the taxable distributions."
			if base < h.l16 {
				why = fmt.Sprintf("20%% of the %s of taxable distributions that meet no exception (made after the owner turned 65, became disabled or died).", payMoney(base))
			}
			r.put(f, "17b", h.l17b, ex("Additional 20% tax", why, r.ref8889("Lines 17a and 17b"), ln("Line 16", l("16"), h.l16)))
			if h.turns65 {
				r.note(NoteReview, "f8889", "17b", fmt.Sprintf("%s turns 65 this year: distributions made before then owe the 20%% tax and those after don't. SerieX charged it on all of them; check the dates.", who))
			}
		}
	}
	if earnings != 0 {
		r.addOtherIncome(dollars(earnings), "Earnings on excess HSA contributions taken out", earnIn...)
	}
	if afterDeath != 0 {
		r.addOtherIncome(dollars(afterDeath), hsaAfterDeathKind, afterIn...)
	}
}

// hsaAfterDeathKind is the Schedule 1 line 8z kind of what an inherited
// account earned after its owner's death.
const hsaAfterDeathKind = "Earnings of an inherited HSA after the date of death"

// hsaAfterDeath reports code 6 payouts: an account received from someone
// other than a spouse stopped being an HSA on the date of death and its
// value then was income for the year of death, so only what it earned since
// (box 1 over box 4) is income now, on Schedule 1 line 8z.
func (r *ret) hsaAfterDeath(h *hsaForm) {
	who := r.name(h.owner)
	var earnings int64
	var earnIn []ExplainInput
	for i, d := range h.in.Distributions {
		if h.kinds[i] != hsaLater {
			continue
		}
		payer := ""
		if d.Payer != "" {
			payer = ", " + d.Payer
		}
		if d.DeathValue.Cents <= 0 {
			r.note(NoteReview, "f8889", "", fmt.Sprintf("The Form 1099-SA%s (code 6) pays %s %s from an account received from someone who died in an earlier year. Enter its box 4 (the value on the date of death): only what the account earned after that date is income this year, and SerieX leaves it out until then.", payer, who, payMoney(dollars(d.Gross.Cents))))
			continue
		}
		r.note(NoteReview, "f8889", "", fmt.Sprintf("The inherited health savings account%s was worth %s on the date of death. That value was income for the year of death: check that it is on that year's return, or correct that return. Only what it earned since is income this year.", payer, payMoney(dollars(d.DeathValue.Cents))))
		if e := d.Gross.Cents - d.DeathValue.Cents; e > 0 {
			earnings += e
			earnIn = append(earnIn, ExplainInput{Label: "Form 1099-SA box 1 over box 4, earned after the date of death" + payer, Cents: e, Src: d.Gross.Src})
		}
	}
	if earnings != 0 {
		r.addOtherIncome(dollars(earnings), hsaAfterDeathKind, earnIn...)
	}
}

// addOtherIncome adds an amount to Schedule 1 line 8z (other income) with
// its kind, keeping what was entered there already.
func (r *ret) addOtherIncome(d int64, kind string, inputs ...ExplainInput) {
	if d == 0 {
		return
	}
	s := r.s1
	prev := s.Explain["8z"]
	r.s1v["8z"] += d
	ins := append(append([]ExplainInput(nil), prev.Inputs...), inputs...)
	formula := kind + "."
	if len(prev.Inputs) > 0 {
		formula = "Other income entered, plus " + strings.ToLower(kind[:1]) + kind[1:] + "."
	}
	r.put(s, "8z", r.s1v["8z"], ex("Other income", formula, r.fref("Schedule 1", "line 8z"), ins...))
	if t := s.Text["8z.type"]; t != "" {
		s.Text["8z.type"] = t + "; " + kind
	} else {
		s.Text["8z.type"] = kind
	}
}

func bpPercent(bp int64) string {
	if bp%100 == 0 {
		return fmt.Sprint(bp / 100)
	}
	return fmt.Sprintf("%d.%02d", bp/100, bp%100)
}

func plusOther(other int64) string {
	if other == 0 {
		return ""
	}
	return fmt.Sprintf(", plus %s for months of self-only coverage", payMoney(other))
}

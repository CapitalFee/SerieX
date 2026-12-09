package calc

import (
	"fmt"
	"strings"
	"time"

	"seriextax/internal/taxdata"
)

// The earned income credit (Form 1040 line 27a, with Schedule EIC when a
// qualifying child is claimed). It follows the steps of the 2025
// Instructions for Form 1040, lines 27a-27c (pp. 40-48): the income and
// Social Security number tests, the investment income limit, the qualifying
// child tests or the rules for filers without one, earned income, and
// Worksheet A or B with the EIC Table. The IRS has not published 2026
// instructions; the rules have not changed, only the amounts.

func init() { register(SlotRefundableCredits, "eic", (*ret).earnedIncomeCredit) }

// eicRelationships are the relationships that pass the qualifying child test
// (a son, daughter, stepchild, foster child, sibling or a descendant of one),
// with the words Schedule EIC line 5 prints.
var eicRelationships = map[string]string{
	"son": "Son", "daughter": "Daughter", "child": "Child", "stepchild": "Stepchild", "stepson": "Stepson", "stepdaughter": "Stepdaughter",
	"fosterchild": "Foster child", "brother": "Brother", "sister": "Sister", "halfbrother": "Half brother", "halfsister": "Half sister",
	"stepbrother": "Stepbrother", "stepsister": "Stepsister", "grandchild": "Grandchild", "niece": "Niece", "nephew": "Nephew",
}

// eicNoEarnedMessage explains line 27c for a self-employed filer whose total
// earned income is not above zero (Worksheet B line 4b).
const eicNoEarnedMessage = "Total earned income (earned income credit Worksheet B line 4b) is $0 or less, so no earned income credit."

// eicKid is a child who meets the qualifying child tests.
type eicKid struct {
	c        EICChild
	name     string
	age      int
	younger  bool // younger than the filer (or either spouse on a joint return)
	under19  bool // under 19 at year end and younger: Schedule EIC skips lines 4a and 4b
	relation string
}

func (r *ret) earnedIncomeCredit() error {
	if err := r.validateEIC(); err != nil {
		return err
	}
	y, ok := eicFor(r.year)
	if !ok {
		return nil
	}
	ec := r.in.CreditForms.EIC
	f := r.f1040
	ref := r.iref("Instructions for Form 1040, lines 27a-27c")
	joint := r.joint()
	tp, sp := &r.in.Taxpayer, r.in.Spouse
	if ec.MainHomeInUS {
		r.check(f, "main_home_in_us", true)
	}
	if (r.st == taxdata.MFS && (ec.LivedApartLast6Months || ec.LegallySeparated)) || (r.st == taxdata.HOH && ec.MarriedHOH) {
		r.check(f, "lived_apart_from_spouse", true)
	}
	// The credit needs earned income; without any, none of the steps apply
	// (and line 27c stays empty). A self-employed filer still goes through
	// them: Worksheet B says to check line 27c when its total earned income
	// (line 4b) is zero or less, for example when a business loss is larger
	// than the wages.
	earnedAmount := r.eicEarnedAmount()
	if earnedAmount <= 0 && !r.eicSelfEmployed() {
		return nil
	}
	_, endMost := y.bounds(3, joint)
	inPlay := r.agi < endMost && earnedAmount > 0 // children notes only matter when the credit can apply
	stop := func(box bool, msg string) error {
		if box {
			r.check(f, "27c", true)
		}
		if msg != "" {
			r.note(NoteLimit, "f1040", "27a", msg)
		}
		return nil
	}
	if ec.NotClaimed {
		return stop(true, "The earned income credit is not claimed, as chosen (Form 1040 line 27c).")
	}
	if r.st == taxdata.MFS && !(ec.LivedApartLast6Months || ec.LegallySeparated) {
		// Married filing separately: only under the separated spouse rule. Say
		// so when the income would otherwise allow the credit.
		if _, end := y.bounds(eicValidSSN(r.eicKids(false)), false); earnedAmount > 0 && r.agi < end && earnedAmount < end {
			r.note(NoteLimit, "f1040", "27a", fmt.Sprintf(eicMFSMessage, r.year))
		}
		return nil
	}

	kids := r.eicKids(inPlay)
	n := eicValidSSN(kids)
	start, end := y.bounds(n, joint)
	// A child without a valid SSN is still listed on Schedule EIC, but only
	// when the credit is taken (2025 Instructions for Form 1040, p. 40).
	listed := false
	defer func() {
		if inPlay {
			r.eicNoSSNNotes(kids, listed)
		}
	}()
	r.eicChildrenHint(y)

	// Step 1.
	if r.agi >= end {
		return nil
	}
	r.put(f, "ws.eic.children", int64(n), ex("Qualifying children with a valid Social Security number", "Children who meet the qualifying child tests and have a Social Security number valid for work, issued by the due date (3 or more count as 3).", ref))
	var noSSN []string
	if !tp.ValidSSN {
		noSSN = append(noSSN, r.name(Taxpayer))
	}
	if joint && (sp == nil || !sp.ValidSSN) {
		noSSN = append(noSSN, r.name(Spouse))
	}
	if len(noSSN) > 0 {
		if earnedAmount <= 0 {
			// Finding C07's words say the credit may apply; it can't.
			return stop(true, eicNoEarnedMessage)
		}
		return stop(true, fmt.Sprintf("You may qualify for the earned income credit, but %s needs a Social Security number that allows work, issued by the due date.", strings.Join(noSSN, " and ")))
	}
	if r.s1v["8d"] != 0 {
		return stop(false, "The earned income credit isn't allowed when foreign earned income is excluded (Form 2555).")
	}
	if r.in.DualStatusAlien {
		return stop(true, "The earned income credit isn't allowed to someone who was a nonresident alien for part of the year, unless they chose to be treated as a resident for the whole year.")
	}

	// Step 2: investment income.
	inv, invIn := r.eicInvestmentIncome()
	r.put(f, "ws.eic.inv", inv, ex("Investment income", "Form 1040 lines 2a, 2b, 3b and 7a (a gain only), plus net rents and royalties and income from renting personal property.", ref, invIn...))
	if inv > y.investLimit {
		return stop(false, fmt.Sprintf("Investment income of %s is over the %s limit, so no earned income credit.", dollarText(inv), dollarText(y.investLimit)))
	}

	// Steps 3 and 4.
	if len(kids) > 0 && !joint {
		if r.facts(Taxpayer).QualifyingChildOfAnother {
			return stop(true, "You could be another person's qualifying child, so you can't take the earned income credit.")
		}
	}
	if n == 0 {
		// No qualifying child with a valid SSN: the rules for filers without
		// a qualifying child (a child without one still goes on Schedule EIC).
		// Step 4 question 1 stops only a married filer with no qualifying child
		// at all: one whose qualifying child lacks a valid SSN still meets the
		// separated spouse rule (Step 3 questions 3 to 6) and may claim the
		// credit for no children (Publication 596, Rule 3).
		if len(kids) == 0 && (r.st == taxdata.MFS || (r.st == taxdata.HOH && ec.MarriedHOH)) {
			return stop(false, "Without a qualifying child, the earned income credit isn't allowed to a married person filing separately or as head of household.")
		}
		without := "Without a qualifying child"
		if len(kids) > 0 {
			without = "Without a qualifying child who has a valid Social Security number"
		}
		if !r.eicAgeOK(tp) && !(joint && r.eicAgeOK(sp)) {
			return stop(false, fmt.Sprintf("%s, the earned income credit needs you (or your spouse) to be at least 25 and under 65 at the end of %d.", without, r.year))
		}
		if !ec.MainHomeInUS {
			return stop(true, without+", the earned income credit needs your main home to be in the United States for more than half the year.")
		}
		if !joint {
			if r.facts(Taxpayer).QualifyingChildOfAnother {
				return stop(true, "You could be another person's qualifying child, so you can't take the earned income credit.")
			}
			if r.in.TaxpayerCanBeClaimed {
				return stop(false, "Someone can claim you as a dependent, so you can't take the earned income credit.")
			}
		}
	}

	// Step 5: earned income.
	earned, worksheetB := r.eicEarned(ref)
	if earned <= 0 {
		// Only a self-employed filer gets here (Worksheet B line 4b).
		return stop(worksheetB, eicNoEarnedMessage)
	}
	if earned >= end {
		// Worksheet B (line 5) says to check line 27c here; Step 5 doesn't.
		return stop(worksheetB, fmt.Sprintf("Earned income of %s is at or above the %s limit, so no earned income credit.", dollarText(earned), dollarText(end)))
	}

	// Worksheet A or B, Parts 5 and 6.
	ws := "ws.eica."
	lines := [4]string{"1", "2", "3", "5"}
	from := ln("Step 5 line 5", "f1040:ws.eics5.5", earned)
	if worksheetB {
		ws = "ws.eicb."
		lines = [4]string{"6", "7", "8", "10"}
		from = ln("Worksheet B line 4b", "f1040:ws.eicb.4b", earned)
	}
	wref := r.iref("Instructions for Form 1040, Worksheet " + map[bool]string{true: "B", false: "A"}[worksheetB] + "—EIC—Line 27a")
	tref := y.source
	if y.note != "" {
		tref += "; " + y.note
	}
	column := fmt.Sprintf("%s and %d qualifying %s with a valid Social Security number", map[bool]string{true: "married filing jointly", false: "single, head of household, qualifying surviving spouse or married filing separately under the special rule"}[joint], n, map[bool]string{true: "child", false: "children"}[n == 1])
	if n >= 3 {
		column = map[bool]string{true: "married filing jointly", false: "single, head of household, qualifying surviving spouse or married filing separately under the special rule"}[joint] + " and 3 or more qualifying children with a valid Social Security number"
	}
	w1 := r.put(f, ws+lines[0], earned, ex("Earned income", "From Step 5"+map[bool]string{true: " and Worksheet B Part 4", false: ""}[worksheetB]+".", wref, from))
	credit := r.put(f, ws+lines[1], y.tableCredit(w1, n, joint), ex("Credit for the earned income", "The EIC Table amount for line "+lines[0]+", in the column for "+column+".", tref, ln("Line "+lines[0], "f1040:"+ws+lines[0], w1)))
	if credit == 0 {
		return stop(true, "")
	}
	w3 := r.put(f, ws+lines[2], r.agi, ex("Adjusted gross income", "Form 1040 line 11b.", wref, ln("Adjusted gross income", "f1040:11b", r.agi)))
	inLast := []ExplainInput{ln("Line "+lines[1], "f1040:"+ws+lines[1], credit)}
	if w3 != w1 && w3 >= start {
		w5 := r.put(f, ws+lines[3], y.tableCredit(w3, n, joint), ex("Credit for the adjusted gross income", fmt.Sprintf("Adjusted gross income differs from earned income and is not below %s, so it is looked up too.", dollarText(start)), tref, ln("Line "+lines[2], "f1040:"+ws+lines[2], w3)))
		credit = min64(credit, w5)
		inLast = append(inLast, ln("Line "+lines[3], "f1040:"+ws+lines[3], w5))
	}
	last := map[bool]string{true: "11", false: "6"}[worksheetB]
	r.eic = r.put(f, ws+last, credit, ex("Earned income credit", "The smaller of the two table amounts (or the first, when adjusted gross income doesn't need a look-up).", wref, inLast...))
	r.eicIn = []ExplainInput{ln("Earned income credit Worksheet "+map[bool]string{true: "B", false: "A"}[worksheetB]+" line "+last, "f1040:"+ws+last, credit)}
	if y.status == taxdata.Estimate {
		r.note(NoteEstimate, "f1040", "27a", fmt.Sprintf("The %d earned income credit uses SerieX estimates of the %d amounts; the IRS has not published them.", r.year, r.year))
	}
	// Schedule 8812 line 18a takes earned income from these worksheets
	// (Worksheet B line 4b, or Step 5), plus nontaxable combat pay not chosen
	// for this credit (2025 Instructions for Schedule 8812, Earned Income
	// Chart).
	var combat int64
	var combatSrc string
	for _, w := range r.in.W2s {
		for _, b := range w.Box12 {
			if b.Code == "Q" {
				combat += b.Amount.Cents
				if combatSrc == "" {
					combatSrc = b.Amount.Src
				}
			}
		}
	}
	extra := max0(dollars(combat) - r.l1i)
	r.earnedIncomeEIC = earned + extra
	r.earnedIncomeEICIn = []ExplainInput{ln("Earned income credit "+map[bool]string{true: "Worksheet B line 4b", false: "Step 5 line 5"}[worksheetB], from.Line, earned)}
	if extra > 0 {
		r.earnedIncomeEICIn = append(r.earnedIncomeEICIn, ExplainInput{Label: "Nontaxable combat pay not chosen for the earned income credit (W-2 box 12 code Q)", Cents: extra * 100, Src: combatSrc})
	}
	if len(kids) > 0 {
		r.scheduleEIC(kids)
		listed = true
	}
	return nil
}

// eicMFSMessage explains why a married person filing separately gets no
// earned income credit (the separated spouse rule, Publication 596 Rule 3);
// %d is the year.
const eicMFSMessage = "The earned income credit isn't allowed when married filing separately, unless a qualifying child lived with you for more than half of %d and you lived apart from your spouse for the last 6 months of the year (or are legally separated and didn't live together at the end of the year)."

// eicValidSSN counts the qualifying children with a valid SSN, the number the
// credit is figured for.
func eicValidSSN(kids []eicKid) int {
	n := 0
	for _, k := range kids {
		if k.c.ValidSSN {
			n++
		}
	}
	return n
}

// eicNoSSNNotes says which qualifying children don't count because they have
// no valid SSN, and that Schedule EIC still lists them when it is attached.
func (r *ret) eicNoSSNNotes(kids []eicKid, listed bool) {
	for _, k := range kids {
		if k.c.ValidSSN {
			continue
		}
		msg := fmt.Sprintf("%s has no Social Security number valid for work, so they don't count for the earned income credit.", k.name)
		if listed {
			msg = fmt.Sprintf("%s has no Social Security number valid for work, so they don't count for the earned income credit; they are still listed on Schedule EIC.", k.name)
		}
		r.note(NoteLimit, "f1040", "27a", msg)
	}
}

// eicChildrenHint notes a credit that may apply when no children are given
// for it but the return's dependents include possible qualifying children:
// the credit needs facts the dependents don't carry (months lived with you in
// the United States, student or disabled), so it isn't guessed.
func (r *ret) eicChildrenHint(y eicYear) {
	if len(r.in.CreditForms.EIC.Children) > 0 {
		return
	}
	count := 0
	for _, d := range r.in.Dependents {
		if age, ok := r.birthYearAge(d.BirthDate); ok && d.QualifyingChild && age < 24 {
			count++
		}
	}
	if count == 0 {
		return
	}
	if _, end := y.bounds(count, r.joint()); r.agi >= end || r.eicEarnedAmount() >= end || r.eicEarnedAmount() <= 0 {
		return
	}
	who := fmt.Sprintf("%d children on this return could be qualifying children", count)
	if count == 1 {
		who = "1 child on this return could be a qualifying child"
	}
	r.note(NoteReview, "f1040", "27a", fmt.Sprintf("The earned income credit may apply: %s. To figure it, add how many months each child lived with you in the United States.", who))
}

// eicKids returns the children who meet the qualifying child tests, noting
// why the others don't (only when the credit can apply).
func (r *ret) eicKids(notes bool) []eicKid {
	tpBirth, _ := time.Parse(time.DateOnly, r.in.Taxpayer.BirthDate)
	var spBirth time.Time
	if r.joint() && r.in.Spouse != nil {
		spBirth, _ = time.Parse(time.DateOnly, r.in.Spouse.BirthDate)
	}
	note := func(msg string) {
		if notes {
			r.note(NoteLimit, "f1040", "27a", msg)
		}
	}
	var out []eicKid
	for _, c := range r.in.CreditForms.EIC.Children {
		name := fullName(c.FirstName, c.LastName)
		if name == "" {
			name = "A child"
		}
		rel, ok := eicRelationships[strings.ToLower(strings.TrimSpace(c.Relationship))]
		if !ok {
			note(fmt.Sprintf("%s isn't a qualifying child for the earned income credit: only a son, daughter, stepchild, foster child, brother, sister (including half and step) or a descendant of one can be.", name))
			continue
		}
		b, err := time.Parse(time.DateOnly, c.BirthDate)
		if err != nil {
			note(fmt.Sprintf("%s needs a date of birth for the earned income credit.", name))
			continue
		}
		age := r.year - b.Year()
		// Younger than the filer, or than either spouse on a joint return; an
		// unknown filer birth date doesn't block it.
		younger := tpBirth.IsZero() || b.After(tpBirth) || (!spBirth.IsZero() && b.After(spBirth))
		k := eicKid{c: c, name: name, age: age, younger: younger, relation: rel, under19: age < 19 && younger}
		switch {
		case !(k.under19 || (age < 24 && c.FullTimeStudent && younger) || c.Disabled):
			note(fmt.Sprintf("%s doesn't meet the age test for the earned income credit: under 19, or under 24 and a full-time student (and younger than you), or permanently and totally disabled.", name))
			continue
		case c.MonthsInUS < 7:
			note(fmt.Sprintf("%s didn't live with you in the United States for more than half of %d, so they aren't a qualifying child for the earned income credit.", name, r.year))
			continue
		case c.FiledJointReturn:
			note(fmt.Sprintf("%s files a joint return, so they aren't a qualifying child for the earned income credit.", name))
			continue
		case c.MarriedNotDependent:
			note(fmt.Sprintf("%s was married at the end of the year and isn't your dependent, so they aren't a qualifying child for the earned income credit.", name))
			continue
		}
		// A child without a valid SSN is noted by eicNoSSNNotes once it is
		// known whether Schedule EIC is attached.
		out = append(out, k)
	}
	return out
}

// eicAgeOK is the age test for a filer without a qualifying child: at least
// 25 and under 65 at year end, which the instructions write as born after
// December 31 of 65 years before and before January 2 of 24 years before
// (2025: after December 31, 1960 and before January 2, 2001).
func (r *ret) eicAgeOK(p *Person) bool {
	if p == nil {
		return false
	}
	b, err := time.Parse(time.DateOnly, p.BirthDate)
	if err != nil {
		return false
	}
	after := time.Date(r.year-65, time.December, 31, 0, 0, 0, 0, time.UTC)
	before := time.Date(r.year-24, time.January, 2, 0, 0, 0, 0, time.UTC)
	return b.After(after) && b.Before(before)
}

// eicInvestmentIncome is Step 2: Form 1040 lines 2a, 2b, 3b and 7a when a
// gain, plus, from Publication 596 Worksheet 1, net rents and royalties
// (Schedule 1 line 5 when a profit) and income from renting personal property
// less its expenses (Schedule 1 lines 8l and 24b).
func (r *ret) eicInvestmentIncome() (int64, []ExplainInput) {
	inv := r.l2a + r.l2b + r.l3b + max0(r.l7a)
	ins := []ExplainInput{ln("Tax-exempt interest", "f1040:2a", r.l2a), ln("Taxable interest", "f1040:2b", r.l2b),
		ln("Ordinary dividends", "f1040:3b", r.l3b), ln("Capital gain (a gain only)", "f1040:7a", max0(r.l7a))}
	if v := r.s1v["5"]; v > 0 {
		inv += v
		ins = append(ins, ln("Rents and royalties (Schedule 1 line 5)", "f1040s1:5", v))
		r.note(NoteAssumption, "f1040", "27a", "For the earned income credit's investment income limit, all of Schedule 1 line 5 counts as rents and royalties (Publication 596 Worksheet 1). Rent from a business would not count.")
	}
	if v := max0(r.s1v["8l"] - r.s1v["24b"]); v > 0 {
		inv += v
		ins = append(ins, ln("Income from renting personal property (Schedule 1 line 8l)", "f1040s1:8l", r.s1v["8l"]))
		if e := r.s1v["24b"]; e != 0 {
			ins = append(ins, ln("Expenses of renting personal property (Schedule 1 line 24b)", "f1040s1:24b", -e))
		}
	}
	return inv, ins
}

// eicEarnedAmount is the earned income eicEarned writes out, without the
// worksheet lines.
func (r *ret) eicEarnedAmount() int64 {
	e := r.l1z + r.l1i
	if !r.in.CreditForms.EIC.IncludeMedicaidWaiver {
		e += r.s1v["8s"] // kept negative
	}
	for _, v := range r.businessEarned {
		e += v
	}
	pay, _ := r.eicStatutory()
	return e - r.seDeduction + pay
}

// eicSelfEmployed reports whether Step 5 question 2 sends the filer to
// Worksheet B: net earnings from self-employment (profit or loss), or a
// Schedule C filed as a statutory employee.
func (r *ret) eicSelfEmployed() bool {
	for _, v := range r.businessEarned {
		if v != 0 {
			return true
		}
	}
	pay, _ := r.eicStatutory()
	return pay != 0
}

// eicStatutory is the statutory employee pay of Worksheet B line 3, both
// spouses' on a joint return.
func (r *ret) eicStatutory() (int64, []ExplainInput) {
	pay, ins := r.statutoryIns(Taxpayer)
	if r.joint() {
		p, more := r.statutoryIns(Spouse)
		pay += p
		ins = append(ins, more...)
	}
	return pay, ins
}

// eicEarned is Step 5 and, for the self-employed and statutory employees,
// Worksheet B Parts 1 to 4. It returns earned income and whether Worksheet B
// is used.
func (r *ret) eicEarned(ref string) (int64, bool) {
	f := r.f1040
	l1 := r.put(f, "ws.eics5.1", r.l1z, ex("Wages and other earned income", "Form 1040 line 1z.", ref, ln("Line 1z", "f1040:1z", r.l1z)))
	var l2 int64
	if !r.in.CreditForms.EIC.IncludeMedicaidWaiver {
		l2 = -r.s1v["8s"]
	}
	var in2 []ExplainInput
	if l2 != 0 {
		in2 = append(in2, ln("Medicaid waiver payments (Schedule 1 line 8s)", "f1040s1:8s", l2))
	}
	r.put(f, "ws.eics5.2", l2, ex("Medicaid waiver payments left out", "Nontaxable Medicaid waiver payments subtracted on Schedule 1 line 8s, unless you choose to count them as earned income.", ref, in2...))
	l3 := r.put(f, "ws.eics5.3", l1-l2, ex("Earned income before combat pay", "Line 1 less line 2.", ref, ln("Line 1", "f1040:ws.eics5.1", l1), ln("Line 2", "f1040:ws.eics5.2", -l2)))
	l4 := r.put(f, "ws.eics5.4", r.l1i, ex("Nontaxable combat pay you chose to count", "Form 1040 line 1i.", ref, ln("Line 1i", "f1040:1i", r.l1i)))
	step5 := r.put(f, "ws.eics5.5", l3+l4, ex("Earned income", "Add lines 3 and 4.", ref, ln("Line 3", "f1040:ws.eics5.3", l3), ln("Line 4", "f1040:ws.eics5.4", l4)))
	if !r.eicSelfEmployed() {
		return step5, false
	}
	wref := r.iref("Instructions for Form 1040, Worksheet B—EIC—Line 27a")
	var total int64
	var totalIn []ExplainInput
	// Line 1a is each filer's Schedule SE line 3; line 2c is Schedule C line
	// 31 of each business subject to self-employment tax. Both add up to
	// r.businessEarned.
	var se int64
	var seIn, scIn []ExplainInput
	for _, o := range []Owner{Taxpayer, Spouse} {
		if v := r.businessEarned[o]; v != 0 {
			se += v
			x := ExplainInput{Label: "Schedule SE line 3, " + r.name(o), Cents: v * 100}
			if p := r.seFiler(o); p != nil {
				x.Line = seLineRef(p.form, "3")
			}
			seIn = append(seIn, x)
		}
	}
	if r.se != nil {
		for _, b := range r.se.businesses {
			if b.seSubject() && b.profit != 0 {
				scIn = append(scIn, ln("Schedule C line 31, "+b.label(), seLineRef(b.form, "31"), b.profit))
			}
		}
	}
	if len(scIn) == 0 {
		scIn = seIn
	}
	switch {
	case len(seIn) == 0:
	case r.seDeduction != 0:
		a := r.put(f, "ws.eicb.1a", se, ex("Net earnings from self-employment", "Schedule SE line 3, both spouses on a joint return.", wref, seIn...))
		d := r.put(f, "ws.eicb.1d", r.seDeduction, ex("Deductible part of self-employment tax", "Schedule SE line 13.", wref, ln("Schedule 1 line 15", "f1040s1:15", r.seDeduction)))
		part := r.put(f, "ws.eicb.1e", a-d, ex("Self-employment earned income", "Line 1c less line 1d.", wref, ln("Line 1a", "f1040:ws.eicb.1a", a), ln("Line 1d", "f1040:ws.eicb.1d", -d)))
		total += part
		totalIn = append(totalIn, ln("Line 1e", "f1040:ws.eicb.1e", part))
	default:
		part := r.put(f, "ws.eicb.2c", se, ex("Self-employment profit or loss", "Schedule C line 31 (and Schedule F line 34) when Schedule SE isn't required.", wref, scIn...))
		total += part
		totalIn = append(totalIn, ln("Line 2c", "f1040:ws.eicb.2c", part))
	}
	if pay, payIn := r.eicStatutory(); pay != 0 {
		l3 := r.put(f, "ws.eicb.3", pay, ex("Statutory employee pay", "Schedule C line 1 of each business filed as a statutory employee, both spouses' on a joint return.", wref, payIn...))
		total += l3
		totalIn = append(totalIn, ln("Line 3", "f1040:ws.eicb.3", l3))
	}
	r.put(f, "ws.eicb.4a", step5, ex("Earned income from Step 5", "Step 5 line 5.", wref, ln("Step 5 line 5", "f1040:ws.eics5.5", step5)))
	return r.put(f, "ws.eicb.4b", total+step5, ex("Total earned income", "Combine lines 1e, 2c, 3 and 4a.", wref, append(totalIn, ln("Line 4a", "f1040:ws.eicb.4a", step5))...)), true
}

// scheduleEIC lists up to three qualifying children (Schedule EIC,
// Attachment Sequence No. 43). The forms package does not hold Schedule EIC
// yet; its keys follow the research naming: "1.child1.first", "3.child1"
// (year of birth), "4a.child1.yes", "5.child1" (relationship), "6.child1"
// (months lived with you in the United States).
func (r *ret) scheduleEIC(kids []eicKid) {
	f := r.form("f1040sei")
	f.seq = 430
	ref := r.fref("Schedule EIC", "lines 1-6")
	for i, k := range kids {
		if i >= 3 {
			r.note(NoteAssumption, "f1040sei", "", "Schedule EIC has room for three children, and more than three don't raise the credit; only the first three are listed.")
			break
		}
		col := fmt.Sprintf("child%d", i+1)
		r.text(f, "1."+col+".first", k.c.FirstName)
		r.text(f, "1."+col+".last", k.c.LastName)
		r.text(f, "ws.ref."+col, k.c.ID)
		r.put(f, "3."+col, int64(r.year-k.age), ex("Year of birth, "+k.name, "The child's year of birth.", ref))
		if !k.under19 {
			student := k.c.FullTimeStudent && k.age < 24 && k.younger
			yesNo(r, f, "4a."+col, student)
			if !student {
				yesNo(r, f, "4b."+col, k.c.Disabled)
			}
		}
		r.text(f, "5."+col, k.relation)
		r.put(f, "6."+col, int64(min(k.c.MonthsInUS, 12)), ex("Months lived with you in the United States, "+k.name, "Months the child lived with you in the United States (12 for a child born or who died during the year whose home was yours more than half the time alive).", ref))
	}
	r.attach(f)
}

func (r *ret) validateEIC() error {
	for i, c := range r.in.CreditForms.EIC.Children {
		field := fmt.Sprintf("creditForms.eic.children[%d]", i)
		if err := checkDate(field+".birthDate", c.BirthDate); err != nil {
			return err
		}
		if c.MonthsInUS < 0 || c.MonthsInUS > 12 {
			return &InputError{Field: field + ".monthsInUS", Msg: "must be 0 to 12"}
		}
	}
	return nil
}

// ---------------------------------------------------------------------------
// The earned income credit inputs.

// EIC holds the earned income credit inputs.
type EIC struct {
	// Children who may be qualifying children. They need not be dependents
	// on this return: a child of divorced parents counts for the parent the
	// child lived with even when the other parent claims the child.
	Children []EICChild `json:"children,omitempty"`
	// MainHomeInUS: the filer's main home (and the spouse's on a joint
	// return) was in the United States for more than half the year.
	MainHomeInUS bool `json:"mainHomeInUS,omitempty"`
	// LivedApartLast6Months and LegallySeparated (by a written agreement or
	// decree, not living in the same household at year end): the special
	// rule that lets a married person filing separately take the credit.
	LivedApartLast6Months bool `json:"livedApartLast6Months,omitempty"`
	LegallySeparated      bool `json:"legallySeparated,omitempty"`
	// MarriedHOH: head of household as a married person treated as unmarried.
	MarriedHOH bool `json:"marriedHOH,omitempty"`
	// IncludeMedicaidWaiver: count nontaxable Medicaid waiver payments
	// (Schedule 1 line 8s) as earned income.
	IncludeMedicaidWaiver bool `json:"includeMedicaidWaiver,omitempty"`
	// NotClaimed: do not claim the credit (Form 1040 line 27c).
	NotClaimed bool `json:"notClaimed,omitempty"`
}

// EICChild is a child who may be a qualifying child for the earned income
// credit.
type EICChild struct {
	ID        string `json:"id,omitempty"` // opaque reference, echoed in the form's "ws." text
	FirstName string `json:"firstName,omitempty"`
	LastName  string `json:"lastName,omitempty"`
	BirthDate string `json:"birthDate"` // YYYY-MM-DD
	// Relationship to the filer, as in the household's relationship list
	// ("son", "daughter", "stepson", "stepdaughter", "fosterChild",
	// "brother", "sister", "halfBrother", "halfSister", "stepbrother",
	// "stepsister", "grandchild", "niece", "nephew"; others do not qualify).
	Relationship string `json:"relationship"`
	// MonthsInUS: months the child lived with you in the United States. For a
	// child born or who died during the year, 12 when your home was the
	// child's home for more than half the time the child was alive.
	MonthsInUS      int  `json:"monthsInUS"`
	FullTimeStudent bool `json:"fullTimeStudent,omitempty"`
	Disabled        bool `json:"disabled,omitempty"` // permanently and totally disabled
	ValidSSN        bool `json:"validSSN,omitempty"` // a Social Security number valid for work, issued by the due date
	// MarriedNotDependent: married at the end of the year and you cannot
	// claim the child as a dependent.
	MarriedNotDependent bool `json:"marriedNotDependent,omitempty"`
	// FiledJointReturn: the child files a joint return, other than only to
	// claim a refund of tax withheld or paid.
	FiledJointReturn bool `json:"filedJointReturn,omitempty"`
}

// ---------------------------------------------------------------------------
// The earned income credit amounts and the EIC Table. The rates are fixed by
// IRC 32(b)(1); the dollar amounts are indexed each year (IRC 32(j)). The
// IRS prints a table in $50 rows instead of the formula, and returns must
// use the table, so the credit comes from tableCredit, which rebuilds the
// table exactly (see its comment).

// eicCreditRate and eicPhaseRate are by number of qualifying children (0, 1,
// 2, 3 or more).
var (
	eicCreditRate = [4]taxdata.Rate{{Num: 765, Den: 10000}, {Num: 34, Den: 100}, {Num: 40, Den: 100}, {Num: 45, Den: 100}}
	eicPhaseRate  = [4]taxdata.Rate{{Num: 765, Den: 10000}, {Num: 1598, Den: 10000}, {Num: 2106, Den: 10000}, {Num: 2106, Den: 10000}}
)

// eicYear holds a year's amounts by number of qualifying children: the
// earned income where the credit reaches its maximum, the maximum, where the
// phase-out starts and where it ends ("other" is single, head of household,
// qualifying surviving spouse and married filing separately under the
// separated spouse rule), and the investment income limit.
type eicYear struct {
	earned, max            [4]int64
	startOther, startJoint [4]int64
	endOther, endJoint     [4]int64
	investLimit            int64
	status                 taxdata.Status
	source, note           string
}

func eicFor(year int) (eicYear, bool) {
	switch year {
	case 2025:
		return eicYear{
			earned: [4]int64{8490, 12730, 17880, 17880}, max: [4]int64{649, 4328, 7152, 8046},
			startOther: [4]int64{10620, 23350, 23350, 23350}, startJoint: [4]int64{17730, 30470, 30470, 30470},
			endOther: [4]int64{19104, 50434, 57310, 61555}, endJoint: [4]int64{26214, 57554, 64430, 68675},
			investLimit: 11950, status: taxdata.Final,
			source: "Rev. Proc. 2024-40 sec. 2.06 (PDF pp. 8-9) and the 2025 EIC Table (2025 Instructions for Form 1040, pp. 49-60)",
		}, true
	case 2026:
		return eicYear{
			earned: [4]int64{8680, 13020, 18290, 18290}, max: [4]int64{664, 4427, 7316, 8231},
			startOther: [4]int64{10860, 23890, 23890, 23890}, startJoint: [4]int64{18140, 31160, 31160, 31160},
			endOther: [4]int64{19540, 51593, 58629, 62974}, endJoint: [4]int64{26820, 58863, 65899, 70244},
			investLimit: 12200, status: taxdata.Final,
			source: "Rev. Proc. 2025-32 sec. 4.06 (PDF pp. 14-15); the 2026 EIC Table is not published yet, so SerieX builds it the way the 2025 table is built",
		}, true
	case 2027:
		return eicYear{
			earned: [4]int64{8960, 13440, 18870, 18870}, max: [4]int64{685, 4570, 7548, 8492},
			startOther: [4]int64{11210, 24650, 24650, 24650}, startJoint: [4]int64{18720, 32150, 32150, 32150},
			endOther: [4]int64{20164, 53248, 60490, 64973}, endJoint: [4]int64{27674, 60748, 67990, 72473},
			investLimit: 12600, status: taxdata.Estimate,
			source: "Internal Revenue Code 32(b) and 32(j)",
			note:   "the 2027 amounts are SerieX estimates: the 1995 base amounts indexed with the chained consumer price index through August 2026 (central values), the maximums and end points worked out the way the law says; the IRS has not published them",
		}, true
	}
	return eicYear{}, false
}

func (y eicYear) bounds(kids int, joint bool) (start, end int64) {
	k := min(max(kids, 0), 3)
	if joint {
		return y.startJoint[k], y.endJoint[k]
	}
	return y.startOther[k], y.endOther[k]
}

// tableCredit is the EIC Table amount for a looked-up amount (earned income
// or AGI, whole dollars). The IRS does not publish how the table is made;
// this rule reproduces every one of the 10,984 amounts and 8 footnote rows of
// the 2025 table (credits research, section 6.4, checked again here):
//
//   - rows are [1, 50), [50, 100), [100, 150) and so on; the row holding the
//     end of the phase-out is cut there;
//   - a row's value is the credit at its middle (first row $25; a cut row
//     halfway to the end), rounded half up: the rate times the middle while
//     the whole row is below the maximum's earned income amount, else the
//     maximum; then, unless the row holds the phase-out start inside it or
//     its middle is not past the start, the smaller of that and the maximum
//     less the phase-out rate times (middle less start), never below zero.
func (y eicYear) tableCredit(amount int64, kids int, joint bool) int64 {
	k := min(max(kids, 0), 3)
	start, end := y.bounds(k, joint)
	if amount < 1 || amount >= end {
		return 0
	}
	lo, hi := amount/50*50, amount/50*50+50
	if amount < 50 {
		lo = 1
	}
	cut := hi > end
	// m2 is twice the row's middle, so a cut row's half dollar stays exact.
	m2 := 2*lo + 50
	switch {
	case lo == 1:
		m2 = 50
	case cut:
		m2 = lo + end
	}
	cr, pr := eicCreditRate[k], eicPhaseRate[k]
	phaseIn := y.max[k]
	if hi <= y.earned[k] {
		phaseIn = mulFrac(m2, cr.Num, 2*cr.Den)
	}
	if (lo < start && start < hi) || m2 <= 2*start {
		return phaseIn
	}
	// max - rate x (middle - start), in units of 1/(2 x rate denominator).
	num := 2*pr.Den*y.max[k] - pr.Num*(m2-2*start)
	if num <= 0 {
		return 0
	}
	return min64(phaseIn, mulFrac(num, 1, 2*pr.Den))
}

// ---------------------------------------------------------------------------
// 2026 Schedule 3-A, "Federal Public Benefit", and Form 1040 line 32b. The
// 2026 draft Form 1040 says to attach Schedule 3-A whenever line 27a, 28, 29
// or 30 has an amount, and the schedule can move part of those refundable
// credits to line 32b. It rests on proposed regulations (REG-119882-25, 91 FR
// 53812, August 20, 2026) that apply only once final; none were final on
// November 1, 2026 (credits research, section 9 and reconciliation C5). So
// SerieX leaves Schedule 3-A and line 32b empty, and the note below is
// finding D16 of the final design, in its exact words: the note on Form 1040
// line 32b is the signal for it.

// D16Message is the text of finding D16 (final design, section 5).
const D16Message = "Line 32b rests on a proposed IRS rule that isn't final. SerieX leaves it empty until it is."

func init() { register(SlotAfterReturn, "f1040s3a", (*ret).schedule3ANote) }

func (r *ret) schedule3ANote() error {
	if !r.y26() {
		return nil
	}
	if r.l27a > 0 || r.l28 > 0 || r.l29 > 0 || r.l30 > 0 {
		r.note(NoteAssumption, "f1040", "32b", D16Message)
	}
	return nil
}

// D16Applies reports whether a computed return carries finding D16: a 2026
// or later return that claims the earned income credit, the additional child
// tax credit, the refundable American opportunity credit or the refundable
// adoption credit, where Schedule 3-A would apply if its rule were final.
func (res *Result) D16Applies() bool {
	for _, n := range res.Notes {
		if n.Form == "f1040" && n.Line == "32b" && n.Message == D16Message {
			return true
		}
	}
	return false
}

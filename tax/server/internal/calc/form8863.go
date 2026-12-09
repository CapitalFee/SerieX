package calc

import (
	"fmt"
	"strings"
	"time"

	"seriextax/internal/taxdata"
)

// Form 8863, Education Credits: the American opportunity credit (100% of the
// first $2,000 and 25% of the next $2,000 of each eligible student's
// expenses, 40% of it refundable on Form 1040 line 29) and the lifetime
// learning credit (20% of up to $10,000 of expenses per return). Both phase
// out between $80,000 and $90,000 of modified adjusted gross income
// ($160,000-$180,000 on a joint return). These amounts are fixed by law (IRC
// 25A(b), (c), (d) and (i)), so they are the same in 2025, 2026 and 2027.
// From 2026 the claimant (one spouse on a joint return) and a dependent
// student need a Social Security number valid for work (IRC 25A(g)(1) as
// amended by Public Law 119-21 sec. 70606).
//
// Page 2 (Part III) is one per student: copy 0 of the form holds page 1 and
// the first student, copy n holds only page 2 for student n+1 (print page 2
// of those copies only).

func init() { register(SlotEducationCredit, "f8863", (*ret).form8863) }

const (
	aotcFull   = 2000 // expenses credited at 100%
	aotcMax    = 4000 // most expenses per student (line 27)
	llcMax     = 10000
	aotcRefund = 40 // percent refundable (line 8)
	llcRate    = 20 // percent (line 12)
)

// eduLimits are lines 2 and 5 (13 and 16): where the phase-out ends and its
// width.
func eduLimits(st string) (end, width int64) {
	if st == taxdata.MFJ {
		return 180000, 20000
	}
	return 90000, 10000
}

type eduStudent struct {
	s           Student
	copy        int
	aotc        bool   // takes the American opportunity credit
	stop        string // the Part III question that sent the student to line 31
	aotcC, llcC int64  // adjusted qualified expenses, cents
	l30, l31    int64  // the student's Part III amounts
}

// eduAmounts are a student's line 30 (American opportunity credit) or line 31
// (lifetime learning credit expenses).
func (x *eduStudent) amounts() {
	x.l30, x.l31 = 0, 0
	if x.aotc {
		l27 := min64(dollars(x.aotcC), aotcMax)
		if l28 := max0(l27 - aotcFull); l28 == 0 {
			x.l30 = l27
		} else {
			x.l30 = aotcFull + mulFrac(l28, 25, 100)
		}
		return
	}
	x.l31 = dollars(x.llcC)
}

func (r *ret) form8863() error {
	ed := r.in.CreditForms.Education
	if len(ed.Students) == 0 {
		return nil
	}
	if err := r.validateEducation(); err != nil {
		return err
	}
	switch {
	case r.st == taxdata.MFS:
		r.note(NoteLimit, "f8863", "", "Education credits aren't available when married filing separately.")
		return nil
	case (r.in.TaxpayerCanBeClaimed || (r.joint() && r.in.SpouseCanBeClaimed)) && !ed.NotClaimedByAnother:
		r.note(NoteLimit, "f8863", "", "Someone can claim you as a dependent, so education credits go on their return, not yours. If they don't claim you, say so and the credit can go here.")
		return nil
	case r.in.DualStatusAlien:
		r.note(NoteLimit, "f8863", "", "Education credits aren't available to someone who was a nonresident alien for part of the year (unless they chose to be treated as a resident).")
		return nil
	}
	tp, sp := &r.in.Taxpayer, r.in.Spouse
	tin := func(p *Person) bool { return p != nil && (p.ValidSSN || p.HasITIN) }
	if r.y26() {
		// The claimant needs a valid SSN; one spouse is enough on a joint return.
		if !tp.ValidSSN && !(r.joint() && sp != nil && sp.ValidSSN) {
			r.note(NoteLimit, "f8863", "", fmt.Sprintf("From 2026 the education credits need a Social Security number valid for work for you (or your spouse on a joint return), issued by the due date. The %d return has none, so no education credit is taken.", r.year))
			return nil
		}
	}
	filerTIN := tin(tp) && (!r.joint() || tin(sp))

	// Part III for each student.
	var studs []eduStudent
	for _, s := range ed.Students {
		name := s.Name
		if name == "" {
			name = "A student"
		}
		credit := strings.ToLower(strings.TrimSpace(s.Credit))
		if credit == "none" {
			continue
		}
		// The student's identifying number.
		switch {
		case r.y26() && s.Dependent && !s.ValidSSN:
			r.note(NoteLimit, "f8863", "21", fmt.Sprintf("%s has no Social Security number valid for work, which a dependent student needs for an education credit from 2026.", name))
			continue
		case !r.y26() && s.Dependent && !s.ValidSSN && !s.HasTIN:
			r.note(NoteLimit, "f8863", "21", fmt.Sprintf("%s has no Social Security number, individual taxpayer identification number or adoption taxpayer identification number issued by the due date, so no education credit is allowed for them.", name))
			continue
		case !r.y26() && !s.Dependent && !tin(r.person(ownerOf(s.Owner))):
			r.note(NoteLimit, "f8863", "21", fmt.Sprintf("%s has no Social Security number or individual taxpayer identification number issued by the due date, so no education credit is allowed for them.", name))
			continue
		}
		x := eduStudent{s: s}
		x.aotcC = max0(s.TuitionAndFees.Cents + s.CourseMaterials.Cents - s.TaxFreeAid.Cents - s.Refunds.Cents)
		x.llcC = max0(s.TuitionAndFees.Cents - s.TaxFreeAid.Cents - s.Refunds.Cents)
		switch {
		case s.AOTCClaimed4Years:
			x.stop = "23"
		case !s.HalfTime:
			x.stop = "24"
		case s.Completed4Years:
			x.stop = "25"
		case s.FelonyDrug:
			x.stop = "26"
		}
		x.aotc = x.stop == "" && credit != "llc"
		if x.aotc && !r.y26() && !filerTIN {
			x.aotc = false
			r.note(NoteLimit, "f8863", "", fmt.Sprintf("The American opportunity credit needs a Social Security number or individual taxpayer identification number for %s, issued by the due date; %s gets the lifetime learning credit instead.", map[bool]string{true: "each of you", false: "you"}[r.joint()], name))
		}
		if credit == "aotc" && !x.aotc && x.stop != "" {
			r.note(NoteLimit, "f8863", x.stop, fmt.Sprintf("%s doesn't qualify for the American opportunity credit (Form 8863 line %s), so the lifetime learning credit is used instead.", name, x.stop))
		}
		if credit == "llc" && x.stop == "" && (r.y26() || filerTIN) {
			r.note(NoteReview, "f8863", "31", fmt.Sprintf("%s qualifies for the American opportunity credit, which is always at least as large, but the lifetime learning credit was chosen.", name))
		}
		x.amounts()
		if x.l30 == 0 && x.l31 == 0 {
			r.note(NoteLimit, "f8863", "", fmt.Sprintf("%s has no education expenses left after tax-free help and refunds, so no education credit is figured for them.", name))
			continue
		}
		x.copy = len(studs)
		studs = append(studs, x)
	}
	if len(studs) == 0 {
		return nil
	}
	var l1, l10 int64
	for i := range studs {
		r.eduPartIII(&studs[i])
		l1 += studs[i].l30
		l10 += studs[i].l31
	}

	// Part I, the American opportunity credit.
	f := r.form("f8863")
	ref := func(line string) string { return r.fref("Form 8863", "line "+line) }
	end, width := eduLimits(r.st)
	magiLine := r.pick("11b", "11a")
	limits := func(lEnd, lMAGI, lLeft, lWidth, lRatio string) (ratio int64, ok bool) {
		r.put(f, lEnd, end, ex("Income limit", "$180,000 if married filing jointly; $90,000 otherwise.", ref(lEnd)))
		magi := r.put(f, lMAGI, r.agi, ex("Modified adjusted gross income", "Form 1040 line "+magiLine+" (no foreign income exclusions are used here).", ref(lMAGI), ln("Adjusted gross income", "f1040:"+magiLine, r.agi)))
		left := r.put(f, lLeft, end-magi, ex("Income below the limit", fmt.Sprintf("Line %s less line %s; if zero or less, no education credit.", lEnd, lMAGI), ref(lLeft),
			ln("Line "+lEnd, "f8863:"+lEnd, end), ln("Line "+lMAGI, "f8863:"+lMAGI, -magi)))
		if left <= 0 {
			return 0, false
		}
		r.put(f, lWidth, width, ex("Phase-out range", "$20,000 if married filing jointly; $10,000 otherwise.", ref(lWidth)))
		ratio = ratio3(left, width)
		r.put(f, "ws.ratio."+lRatio, ratio, ex("Share of the credit kept, in thousandths", fmt.Sprintf("Line %s divided by line %s, rounded to three decimals, at most 1.000.", lLeft, lWidth), ref(lRatio),
			ln("Line "+lLeft, "f8863:"+lLeft, left), ln("Line "+lWidth, "f8863:"+lWidth, width)))
		// The digit before the printed decimal point (1 or 0) and the three
		// after it: 0.500 prints as 0 and 500.
		r.text(f, lRatio+".whole", fmt.Sprint(ratio/1000))
		r.text(f, lRatio+".decimals", fmt.Sprintf("%03d", ratio%1000))
		return ratio, true
	}
	var l7, l8, l9 int64
	if l1 > 0 {
		r.put(f, "1", l1, ex("American opportunity credit before the income limit", "Add line 30 of every student's Part III.", ref("1"), studentLines(studs, "30")...))
		ratio, ok := limits("2", "3", "4", "5", "6")
		if !ok {
			r.noteEduIncome(end)
			return nil
		}
		l7 = r.put(f, "7", mulFrac(l1, ratio, 1000), ex("American opportunity credit after the income limit", "Line 1 times line 6.", ref("7"), ln("Line 1", "f8863:1", l1), ln("Line 6, in thousandths", "f8863:ws.ratio.6", ratio)))
		formula9 := "Line 7 less line 8."
		if r.aotcRefundBlocked() {
			r.check(f, "7.under_24", true)
			formula9 = "The amount from line 7: the line 7 box is checked, so line 8 is skipped."
			r.note(NoteLimit, "f8863", "7", "You were under 24 at the end of the year and can't take the American opportunity credit as a refund (Form 8863 line 7 box), so all of it is nonrefundable. If your earned income was at least half of your support, or neither parent was alive at year end, the refundable part is allowed.")
		} else {
			l8 = r.put(f, "8", mulFrac(l7, aotcRefund, 100), ex("Refundable American opportunity credit", "Line 7 times 40%. Goes on Form 1040 line 29.", ref("8"), ln("Line 7", "f8863:7", l7)))
		}
		l9 = r.put(f, "9", l7-l8, ex("Nonrefundable American opportunity credit", formula9, ref("9"), ln("Line 7", "f8863:7", l7), ln("Line 8", "f8863:8", -l8)))
	} else {
		r.put(f, "9", 0, ex("Nonrefundable American opportunity credit", "No student takes the American opportunity credit.", ref("9")))
	}

	// Part II, the lifetime learning credit.
	var l18 int64
	if l10 > 0 {
		r.put(f, "10", l10, ex("Lifetime learning credit expenses", "Add line 31 of every student's Part III.", ref("10"), studentLines(studs, "31")...))
		l11 := r.put(f, "11", min64(l10, llcMax), ex("Expenses that count", "The smaller of line 10 or "+dollarText(llcMax)+".", ref("11"), ln("Line 10", "f8863:10", l10)))
		l12 := r.put(f, "12", mulFrac(l11, llcRate, 100), ex("Lifetime learning credit before the income limit", "Line 11 times 20%.", ref("12"), ln("Line 11", "f8863:11", l11)))
		in18 := []ExplainInput{ln("Line 12", "f8863:12", l12)}
		if ratio, ok := limits("13", "14", "15", "16", "17"); ok {
			l18 = mulFrac(l12, ratio, 1000)
			in18 = append(in18, ln("Line 17, in thousandths", "f8863:ws.ratio.17", ratio))
		} else if l1 == 0 {
			r.noteEduIncome(end)
		}
		r.put(f, "18", l18, ex("Lifetime learning credit after the income limit", "Line 12 times line 17 (zero when line 15 is zero or less).", ref("18"), in18...))
	} else {
		r.put(f, "18", 0, ex("Lifetime learning credit after the income limit", "No student takes the lifetime learning credit.", ref("18")))
	}

	// Credit Limit Worksheet (line 19).
	wref := r.draftRef("Instructions for Form 8863, Credit Limit Worksheet")
	w1 := r.put(f, "ws.clw.1", l18, ex("Lifetime learning credit", "Form 8863 line 18.", wref, ln("Line 18", "f8863:18", l18)))
	w2 := r.put(f, "ws.clw.2", l9, ex("Nonrefundable American opportunity credit", "Form 8863 line 9.", wref, ln("Line 9", "f8863:9", l9)))
	w3 := r.put(f, "ws.clw.3", w1+w2, ex("Nonrefundable education credits", "Add lines 1 and 2.", wref, ln("Worksheet line 1", "f8863:ws.clw.1", w1), ln("Worksheet line 2", "f8863:ws.clw.2", w2)))
	w4 := r.put(f, "ws.clw.4", r.l18, ex("Tax before credits", "Form 1040 line 18.", wref, ln("Form 1040 line 18", "f1040:18", r.l18)))
	w5 := r.put(f, "ws.clw.5", r.l18-r.creditLimit, ex("Credits taken before this one", "Schedule 3 lines 1, 2, 6d and 6l.", wref, r.s3Lines("1", "2", "6d", "6l")...))
	w6 := r.put(f, "ws.clw.6", w4-w5, ex("Tax left", "Line 4 less line 5.", wref, ln("Worksheet line 4", "f8863:ws.clw.4", w4), ln("Worksheet line 5", "f8863:ws.clw.5", -w5)))
	in19 := []ExplainInput{ln("Worksheet line 3", "f8863:ws.clw.3", w3), ln("Worksheet line 6", "f8863:ws.clw.6", w6)}
	l19 := r.put(f, "19", min64(w3, max0(w6)), ex("Nonrefundable education credits", "Credit Limit Worksheet line 7: the smaller of line 3 or line 6. Goes on Schedule 3 line 3.", wref, in19...))
	r.put(f, "ws.clw.7", l19, ex("Credit allowed", "The smaller of line 3 or line 6.", wref, in19...))
	if l19 < w3 {
		r.note(NoteLimit, "f8863", "19", fmt.Sprintf("The nonrefundable education credits are limited to the tax left: %s of %s.", dollarText(l19), dollarText(w3)))
	}
	r.educationCredit = l19
	r.refundableAOTC = l8
	if l19 > 0 || l8 > 0 {
		for _, x := range studs {
			r.attach(r.formCopy("f8863", x.copy, ""))
		}
	}
	return nil
}

func (r *ret) noteEduIncome(end int64) {
	r.note(NoteLimit, "f8863", "4", fmt.Sprintf("Education credits aren't available: your income (%s) is over the %s limit%s.",
		dollarText(r.agi), dollarText(end), map[bool]string{true: " for a joint return", false: ""}[r.st == taxdata.MFJ]))
}

// eduPartIII fills one student's Part III (the amounts are x.l30 and x.l31).
func (r *ret) eduPartIII(x *eduStudent) {
	f := r.formCopy("f8863", x.copy, "")
	s := x.s
	ref := func(line string) string { return r.fref("Form 8863", "line "+line) }
	aref := r.draftRef("Instructions for Form 8863, Adjusted Qualified Education Expenses Worksheet")
	r.text(f, "20", s.Name)
	r.text(f, "ws.ref.student", s.ID)
	for k, sc := range s.Institutions {
		if k >= 2 {
			r.note(NoteAssumption, "f8863", "22", fmt.Sprintf("%s attended more than two schools; the others go on an extra page 2 filled in through line 22.", s.Name))
			break
		}
		col := []string{"22a", "22b"}[k]
		r.text(f, col+".name", sc.Name)
		r.text(f, col+".1.address", sc.Address)
		yesNo(r, f, col+".2", sc.Received1098T)
		yesNo(r, f, col+".3", sc.Prior1098TBox7)
		if digits := digitsOf(sc.EIN); len(digits) == 9 {
			for d := 0; d < 9; d++ {
				r.text(f, fmt.Sprintf("%s.4.digit%d", col, d+1), digits[d:d+1])
			}
		}
	}
	// Lines 23-26, answered until one sends the student to line 31.
	answers := []struct {
		line string
		yes  bool
		stop bool // the answer that ends the American opportunity questions
	}{{"23", s.AOTCClaimed4Years, s.AOTCClaimed4Years}, {"24", s.HalfTime, !s.HalfTime}, {"25", s.Completed4Years, s.Completed4Years}, {"26", s.FelonyDrug, s.FelonyDrug}}
	for _, a := range answers {
		yesNo(r, f, a.line, a.yes)
		if a.stop {
			break
		}
	}
	total := s.TuitionAndFees.Cents + s.CourseMaterials.Cents
	expIn := []ExplainInput{in("Tuition and required fees", s.TuitionAndFees)}
	if !x.aotc {
		total = s.TuitionAndFees.Cents
	} else if s.CourseMaterials.Cents != 0 {
		expIn = append(expIn, in("Books, supplies and equipment for courses", s.CourseMaterials))
	}
	adj := s.TaxFreeAid.Cents + s.Refunds.Cents
	aq1 := r.put(f, "ws.aqee.1", dollars(total), ex("Qualified education expenses paid", map[bool]string{true: "Tuition, required fees and course materials paid this year for academic periods that begin this year or by the end of March next year.", false: "Tuition and required fees (including materials that must be paid to the school) paid this year for academic periods that begin this year or by the end of March next year."}[x.aotc], aref, expIn...))
	aq3 := r.put(f, "ws.aqee.3", dollars(adj), ex("Tax-free help and refunds", "Tax-free scholarships and grants, other tax-free educational help, and refunds of these expenses.", aref, in("Tax-free educational help", s.TaxFreeAid), in("Refunds", s.Refunds)))
	if x.aotc {
		adjD := r.put(f, "ws.aqee.4", dollars(x.aotcC), ex("Adjusted qualified education expenses", "Line 1 less line 3; if zero or less, 0.", aref, ln("Worksheet line 1", ref8863(x.copy, "ws.aqee.1"), aq1), ln("Worksheet line 3", ref8863(x.copy, "ws.aqee.3"), -aq3)))
		l27 := r.put(f, "27", min64(adjD, aotcMax), ex("Adjusted qualified education expenses", "From the worksheet, at most "+dollarText(aotcMax)+".", ref("27"), ln("Worksheet line 4", ref8863(x.copy, "ws.aqee.4"), adjD)))
		l28 := r.put(f, "28", max0(l27-aotcFull), ex("Expenses over $2,000", "Line 27 less $2,000; if zero or less, 0.", ref("28"), ln("Line 27", ref8863(x.copy, "27"), l27)))
		l29 := r.put(f, "29", mulFrac(l28, 25, 100), ex("25% of the expenses over $2,000", "Line 28 times 25%.", ref("29"), ln("Line 28", ref8863(x.copy, "28"), l28)))
		if l28 == 0 {
			r.put(f, "30", x.l30, ex("American opportunity credit for this student", "Line 28 is zero, so the amount from line 27.", ref("30"), ln("Line 27", ref8863(x.copy, "27"), l27)))
		} else {
			r.put(f, "30", x.l30, ex("American opportunity credit for this student", "$2,000 plus line 29.", ref("30"), ln("Line 29", ref8863(x.copy, "29"), l29)))
		}
		if !hasEIN(s.Institutions) {
			r.note(NoteReview, "f8863", "22", fmt.Sprintf("The American opportunity credit for %s needs the school's employer identification number (line 22(4)).", s.Name))
		}
	} else {
		adjD := r.put(f, "ws.aqee.4", dollars(x.llcC), ex("Adjusted qualified education expenses", "Line 1 less line 3; if zero or less, 0.", aref, ln("Worksheet line 1", ref8863(x.copy, "ws.aqee.1"), aq1), ln("Worksheet line 3", ref8863(x.copy, "ws.aqee.3"), -aq3)))
		r.put(f, "31", x.l31, ex("Lifetime learning credit expenses for this student", "Adjusted qualified education expenses from the worksheet.", ref("31"), ln("Worksheet line 4", ref8863(x.copy, "ws.aqee.4"), adjD)))
	}
	if !received1098T(s.Institutions) {
		r.note(NoteReview, "f8863", "22", fmt.Sprintf("No Form 1098-T is marked as received for %s. The credit generally needs one, unless the school isn't required to send it.", s.Name))
	}
}

// aotcRefundBlocked applies the line 7 test to the taxpayer: under 24 at
// year end, not filing jointly, a parent alive, and either under 18, or 18
// with earned income under half of support, or 19 to 23, a full-time student
// with earned income under half of support (2025 Instructions for Form 8863,
// line 7).
func (r *ret) aotcRefundBlocked() bool {
	if r.joint() {
		return false
	}
	age, ok := r.kiddieTaxAge(r.in.Taxpayer.BirthDate)
	if !ok || age >= 24 {
		return false
	}
	ff := r.in.CreditForms.Taxpayer
	if ff.NoParentAlive {
		return false
	}
	switch {
	case age < 18:
		return true
	case age == 18:
		return !ff.EarnedHalfOfSupport
	}
	return ff.FullTimeStudent && !ff.EarnedHalfOfSupport
}

// kiddieTaxAge is the age at year end for the line 7 test. IRC 25A(i) denies
// the refundable part to a child to whom IRC 1(g) (the tax on a child's
// investment income) applies, and ages there count from the day before the
// birthday: someone born on January 1 reaches the age at the end of the
// year before. ok is false when the date is missing.
func (r *ret) kiddieTaxAge(birth string) (age int, ok bool) {
	b, err := time.Parse(time.DateOnly, birth)
	if err != nil {
		return 0, false
	}
	age = r.year - b.Year()
	if b.Month() == time.January && b.Day() == 1 {
		age++
	}
	return age, true
}

// studentLines lists line 30 or 31 of every student's Part III. A student on
// copy n of the form is referenced as "f8863#n:30" (copy 0 as "f8863:30").
func studentLines(studs []eduStudent, line string) []ExplainInput {
	var out []ExplainInput
	for _, x := range studs {
		v := x.l30
		if line == "31" {
			v = x.l31
		}
		if v == 0 {
			continue
		}
		out = append(out, ln("Line "+line+", "+x.s.Name, ref8863(x.copy, line), v))
	}
	return out
}

// ref8863 is the reference of a line on copy n of Form 8863 ("f8863:30",
// "f8863#1:30").
func ref8863(copy int, key string) string {
	if copy > 0 {
		return fmt.Sprintf("f8863#%d:%s", copy, key)
	}
	return "f8863:" + key
}

func digitsOf(s string) string {
	var b strings.Builder
	for _, c := range s {
		if c >= '0' && c <= '9' {
			b.WriteRune(c)
		}
	}
	return b.String()
}

func hasEIN(schools []School) bool {
	for _, sc := range schools {
		if len(digitsOf(sc.EIN)) == 9 {
			return true
		}
	}
	return false
}

func received1098T(schools []School) bool {
	for _, sc := range schools {
		if sc.Received1098T {
			return true
		}
	}
	return false
}

func (r *ret) validateEducation() error {
	for i, s := range r.in.CreditForms.Education.Students {
		field := fmt.Sprintf("creditForms.education.students[%d]", i)
		switch s.Owner {
		case "", Taxpayer:
		case Spouse:
			if !r.joint() {
				return &InputError{Field: field + ".owner", Msg: "only a joint return includes the spouse's items"}
			}
		default:
			return &InputError{Field: field + ".owner", Msg: fmt.Sprintf("unknown owner %q (use taxpayer or spouse)", s.Owner)}
		}
		if s.Dependent && s.Owner != "" {
			return &InputError{Field: field + ".dependent", Msg: "a student is either one of the filers (owner) or a dependent, not both"}
		}
		switch strings.ToLower(strings.TrimSpace(s.Credit)) {
		case "", "auto", "aotc", "llc", "none":
		default:
			return &InputError{Field: field + ".credit", Msg: fmt.Sprintf("unknown credit %q (use auto, aotc, llc or none)", s.Credit)}
		}
		for k, a := range map[string]Amount{"tuitionAndFees": s.TuitionAndFees, "courseMaterials": s.CourseMaterials, "taxFreeAid": s.TaxFreeAid, "refunds": s.Refunds} {
			if a.Cents < 0 {
				return &InputError{Field: field + "." + k, Msg: "cannot be negative"}
			}
		}
	}
	return nil
}

// ---------------------------------------------------------------------------
// The Form 8863 inputs.

// Education holds the Form 8863 inputs.
type Education struct {
	Students []Student `json:"students,omitempty"`
	// NotClaimedByAnother: someone could claim you as a dependent (Form 1040
	// line 12a) but does not. The education credits are blocked only when
	// someone actually claims you.
	NotClaimedByAnother bool `json:"notClaimedByAnother,omitempty"`
}

// Student is one student whose expenses this return pays (Part III).
type Student struct {
	ID   string `json:"id,omitempty"` // opaque reference, echoed in the form's "ws." text
	Name string `json:"name"`
	// Owner is "taxpayer" or "spouse" when the student is one of the filers;
	// Dependent marks a dependent student, whose numbers are ValidSSN and
	// HasTIN below.
	Owner     Owner `json:"owner,omitempty"`
	Dependent bool  `json:"dependent,omitempty"`
	ValidSSN  bool  `json:"validSSN,omitempty"` // a Social Security number valid for work, issued by the due date (the 2026 rule)
	HasTIN    bool  `json:"hasTIN,omitempty"`   // an SSN, ITIN or ATIN issued by the due date (the 2025 rule)
	// Credit: "auto" or empty (the American opportunity credit when the
	// student qualifies, else the lifetime learning credit), "aotc", "llc"
	// or "none".
	Credit string `json:"credit,omitempty"`
	// The Part III questions.
	AOTCClaimed4Years bool `json:"aotcClaimed4Years,omitempty"` // line 23: claimed for 4 earlier years
	HalfTime          bool `json:"halfTime,omitempty"`          // line 24: at least half time in a degree program
	Completed4Years   bool `json:"completed4Years,omitempty"`   // line 25: first 4 years done before this year
	FelonyDrug        bool `json:"felonyDrug,omitempty"`        // line 26: felony drug conviction
	// Expenses paid this year for academic periods that begin this year or in
	// the first 3 months of next year.
	TuitionAndFees  Amount `json:"tuitionAndFees"`  // tuition and required fees, including materials that must be paid to the school
	CourseMaterials Amount `json:"courseMaterials"` // other books, supplies and equipment a course needs (American opportunity credit only)
	TaxFreeAid      Amount `json:"taxFreeAid"`      // tax-free scholarships, Pell grants, employer and veterans' educational help
	Refunds         Amount `json:"refunds"`         // refunds of those expenses received this year or before filing
	// Institutions: the schools (line 22, two per page).
	Institutions []School `json:"institutions,omitempty"`
}

// School is one educational institution of a student.
type School struct {
	Name          string `json:"name"`
	Address       string `json:"address,omitempty"`
	EIN           string `json:"ein,omitempty"`
	Received1098T bool   `json:"received1098T,omitempty"` // a Form 1098-T for this year
	// Prior1098TBox7: a Form 1098-T for last year with box 7 checked.
	Prior1098TBox7 bool `json:"prior1098TBox7,omitempty"`
}

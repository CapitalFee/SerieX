package calc

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"seriextax/internal/model"
	"seriextax/internal/taxdata"
)

// InputError is a problem with the calculator input; Field is the path of
// the bad value, such as "w2s[1].owner".
type InputError struct {
	Field string
	Msg   string
}

func (e *InputError) Error() string { return e.Field + ": " + e.Msg }

// ValidationField returns the field path (the same method the model's
// validation errors have).
func (e *InputError) ValidationField() string { return e.Field }

// Compute figures the return for one tax year: Form 1040 and the schedules
// it needs, the summary, and notes on assumptions and limits.
func Compute(in Input) (*Result, error) {
	res, err := compute(in)
	if err != nil {
		return nil, err
	}
	m, err := marginalRate(in, res, 1000)
	if err == nil {
		res.Summary.MarginalRate = m.Rate
	}
	return res, nil
}

// compute runs the whole return once, without the marginal rate.
func compute(in Input) (*Result, error) {
	td, err := taxdata.For(in.Year)
	if err != nil {
		return nil, &InputError{Field: "year", Msg: err.Error()}
	}
	r := &ret{in: &in, td: td, year: in.Year, st: in.FilingStatus}
	if err := r.validate(); err != nil {
		return nil, err
	}
	r.start()

	// The fixed order of the return. Later forms plug in through the slots
	// (see slots.go) at the places marked "slot".
	r.wages()
	r.interestAndDividends()
	r.capitalGains()
	r.retirementIncome()
	r.run(SlotRetirementIncome) // Form 8606
	r.socialSecurityGross()
	r.schedule1Income()
	r.run(SlotBusinessIncome) // Schedule C
	r.run(SlotOtherIncome)    // Form 2441 Part III, Form 8889 Part II
	r.run(SlotSelfEmployment) // Schedule SE
	r.run(SlotAdjustments)    // Form 8889, self-employed retirement and health insurance
	r.adjustments()           // Schedule 1 Part II, taxable social security, AGI
	r.schedule1A()
	r.deductions() // standard or itemized, line 12f, slot QBI, taxable income
	r.tax()
	r.run(SlotAMT) // Form 6251
	r.schedule2PartI()
	r.nonrefundableCredits() // Schedule 3 Part I with the credit slots, Schedule 8812 Part I
	r.run(SlotOtherTaxes)    // Forms 8959, 8960, 5329, 8889 Part III
	r.schedule2PartII()
	r.payments()
	r.run(SlotRefundableCredits) // earned income credit
	r.additionalChildTaxCredit()
	r.refundOrOwed()
	r.run(SlotPenalty) // Form 2210
	r.finish()
	r.run(SlotAfterReturn) // Form 8283, Form 1040-ES
	if r.err != nil {
		return nil, r.err
	}
	return r.result(), nil
}

// ret is the return being computed. Amounts are whole dollars unless a name
// ends in Cents.
type ret struct {
	in   *Input
	td   *taxdata.Year
	year int
	st   string // filing status
	err  error  // first error from a slot

	forms    []*Form
	attached map[*Form]bool
	notes    []Note

	f1040, s1, s1a, s2, s3, sa, sb, sd, s8 *Form

	// Form 1040 page 1
	l1a, l1b, l1c, l1d, l1e, l1f, l1g, l1h, l1i, l1z int64
	l2a, l2b, l3a, l3b                               int64
	l4a, l4b, l5a, l5b                               int64
	l6a, l6b                                         int64
	iraIn                                            []ExplainInput
	l7a                                              int64
	l8, l9, l10, agi                                 int64
	// deductions and tax
	stdDed, itemized, l12e, l12f, s1aTotal, qbi, l14, ti int64
	itemizing                                            bool
	l16, l17, l18, l19, l20, l21, l22, l23, l24          int64
	l24b                                                 int64
	taxMethod                                            string
	// payments
	l25a, l25b, l25c, l26, l27a, l28, l29, l30, l31, l32, l32b, l33 int64
	l34, l35a, l36, l37, l38                                        int64

	// Schedule 1 values (2025 line numbers; the same on the 2026 draft).
	s1v map[string]int64

	// Values that later forms read or set through the slots.
	ssNetCents           int64 // SSA-1099 box 5 total
	ssBenefitsNegative   bool
	taxableIRACents      int64 // before the 8606 slot may replace it
	qualifiedDivs        int64 // line 3a
	capGainDist          int64 // Form 1099-DIV box 2a total
	schedDRequired       bool
	sdLine15             int64
	sdLine16             int64
	sdLine18             int64
	sdLine19             int64
	sdLine7              int64
	netCapitalGain       int64 // for the tax worksheets: smaller of Schedule D 15 and 16, or line 7a without Schedule D
	businessIncome       int64 // Schedule 1 line 3 (Schedule C slot)
	businessEarned       map[Owner]int64
	farmOptional         int64
	seTax                int64 // Schedule 2 line 4 (Schedule SE slot)
	seDeduction          int64 // Schedule 1 line 15
	hsaDeduction         int64 // Schedule 1 line 13
	seRetirement         int64 // Schedule 1 line 16
	seHealth             int64 // Schedule 1 line 17
	dependentCareIncome  int64 // Form 1040 line 1e (Form 2441 slot)
	hsaIncome            int64 // Schedule 1 line 8f (Form 8889 slot)
	tiBeforeQBI          int64 // set while the QBI slot runs
	amt                  int64 // Schedule 2 line 2 (Form 6251 slot)
	creditLimit          int64 // remaining tax for the credit slots
	childCareCredit      int64 // Schedule 3 line 2
	educationCredit      int64 // Schedule 3 line 3
	saversCredit         int64 // Schedule 3 line 4
	refundableAOTC       int64 // Form 1040 line 29
	addlMedicareWages    int64 // Form 8959 tax on wages and RRTA (Schedule 2 line 11; 2026 line 17b)
	addlMedicareSE       int64 // Form 8959 tax on self-employment income
	addlMedicareWithheld int64 // Form 8959 line 24 (Form 1040 line 25c)
	niit                 int64 // Schedule 2 line 12 (2026 line 6)
	form5329Tax          int64 // Schedule 2 line 8 (2026 line 5)
	form5329Excess       int64 // 2026 Schedule 2 line 18 (excess contributions)
	form5329Filed        bool
	hsaExtraTax          int64 // Schedule 2 line 17c (2026 13c)
	hsaTestingTax        int64 // Schedule 2 line 17d (2026 13d)
	eic                  int64 // Form 1040 line 27a
	earnedIncomeEIC      int64 // earned income from the EIC worksheets, when that slot ran
	penalty              int64 // Form 1040 line 38 (Form 2210 slot)

	// The earned income credit slot also sets the lines behind r.eic and
	// earnedIncomeEIC, for the explanations of line 27a and Schedule 8812
	// line 18a.
	eicIn, earnedIncomeEICIn []ExplainInput

	// Self-employment (selfemployed.go): the modules' shared state, and tax
	// withheld on Forms 1099 with no other input, which line 25b adds.
	se           *seState
	withheld1099 []ExplainInput

	// pay is shared by the modules of Forms 8889, 2210, 1040-ES, 4868, 1040-V
	// and 8283 (paymentforms.go).
	pay *payState

	// Schedule 2 and 3 values (2025 line numbers).
	s2v, s3v map[string]int64
	// Schedule 8812
	ctcLine12, ctcLine14, ctcChildren, ctcOther int64
	excessSS                                    int64 // Schedule 3 line 11
	foreignTaxCents                             int64
}

func (r *ret) start() {
	r.attached = map[*Form]bool{}
	r.s1v, r.s2v, r.s3v = map[string]int64{}, map[string]int64{}, map[string]int64{}
	r.businessEarned = map[Owner]int64{}
	r.f1040 = r.form("f1040")
	r.attached[r.f1040] = true
	r.s1 = r.form("f1040s1")
	r.s1a = r.form("f1040s1a")
	r.s2 = r.form("f1040s2")
	r.s3 = r.form("f1040s3")
	r.sa = r.form("f1040sa")
	r.sb = r.form("f1040sb")
	r.sd = r.form("f1040sd")
	r.s8 = r.form("f1040s8")
	if r.td.Standard.Basic.Status == taxdata.Estimate {
		r.note(NoteEstimate, "", "", fmt.Sprintf("Tax year %d is a planning year: the IRS has not published its inflation amounts, so brackets, the standard deduction and other indexed amounts are SerieX estimates.", r.year))
	}
}

// y26 reports whether the 2026 form layout applies (2026 drafts; 2027 planning).
func (r *ret) y26() bool { return r.year >= 2026 }

// pick returns the 2025 or the 2026 line key.
func (r *ret) pick(k2025, k2026 string) string {
	if r.y26() {
		return k2026
	}
	return k2025
}

func (r *ret) joint() bool { return r.st == taxdata.MFJ }

// form returns copy 0 of a form, creating it.
func (r *ret) form(id string) *Form { return r.formCopy(id, 0, "") }

// formCopy returns one instance of a form, creating it on first use.
// Instances are attached to the return only through attach.
func (r *ret) formCopy(id string, copy int, owner string) *Form {
	for _, f := range r.forms {
		if f.ID == id && f.Copy == copy && f.Owner == owner {
			return f
		}
	}
	f := newForm(id, copy, owner)
	r.forms = append(r.forms, f)
	return f
}

func (r *ret) attach(f *Form) { r.attached[f] = true }

// put sets a line and its explanation, and returns the value.
func (r *ret) put(f *Form, key string, v int64, e Explain) int64 {
	if key == "" {
		return v
	}
	if f.ID == "f1040" && f.Copy == 0 && f.Owner == "" {
		if typed, ok := r.in.Overrides["f1040:"+key]; ok {
			v = typed
			r.typedState(key, v)
		}
	}
	f.Lines[key] = v
	f.Explain[key] = e
	return v
}

func (r *ret) check(f *Form, key string, on bool) {
	if on {
		f.Checks[key] = true
	}
}

func (r *ret) text(f *Form, key, s string) {
	if s != "" {
		f.Text[key] = s
	}
}

func (r *ret) note(kind, form, line, msg string) {
	for _, n := range r.notes {
		if n.Kind == kind && n.Form == form && n.Line == line && n.Message == msg {
			return
		}
	}
	r.notes = append(r.notes, Note{Kind: kind, Form: form, Line: line, Message: msg})
}

// ex builds an explanation.
func ex(label, formula, ref string, inputs ...ExplainInput) Explain {
	return Explain{Label: label, Formula: formula, Ref: ref, Inputs: inputs}
}

// in is an input amount used by a line.
func in(label string, a Amount) ExplainInput {
	return ExplainInput{Label: label, Cents: a.Cents, Src: a.Src}
}

// ln is another line used by a line ("f1040:11a").
func ln(label, line string, d int64) ExplainInput {
	return ExplainInput{Label: label, Cents: d * 100, Line: line}
}

// fref names a form line for the year: "2026 Form 1040 (IRS draft), line 9".
func (r *ret) fref(form, line string) string {
	switch {
	case r.year == 2025:
		return fmt.Sprintf("2025 %s, %s", form, line)
	case r.year == 2026:
		return fmt.Sprintf("2026 %s (IRS draft), %s", form, line)
	}
	return fmt.Sprintf("%d planning, laid out like the 2026 %s draft, %s", r.year, form, line)
}

// iref names an instruction: the 2025 instructions are the latest published.
func (r *ret) iref(what string) string {
	if r.year == 2025 {
		return "2025 " + what
	}
	return "2025 " + what + " (the latest published; assumed unchanged for " + strconv.Itoa(r.year) + ")"
}

// ageAtYearEnd returns the age reached by Dec 31: the child tax credit and
// the IRA catch-up count birthdays (Rev. Rul. 2003-72). The age-65 tests,
// where a person turns 65 the day before the birthday, use the born-before
// dates instead.
func (r *ret) ageAtYearEnd(birth string) int {
	b, err := time.Parse(time.DateOnly, birth)
	if err != nil {
		return 0
	}
	return r.year - b.Year()
}

// bornBefore reports a birth date before the cutoff (false when unknown).
func bornBefore(birth string, cutoff taxdata.Date) bool {
	b, err := time.Parse(time.DateOnly, birth)
	if err != nil {
		return false
	}
	return b.Before(cutoff.Time)
}

// counts65 applies the age-65 test, including the rule for someone who died
// during the year (65 or older only if 65 at death).
func (r *ret) counts65(p *Person, cutoff taxdata.Date) bool {
	if p == nil || !bornBefore(p.BirthDate, cutoff) {
		return false
	}
	if p.DeathDate == "" {
		return true
	}
	b, err1 := time.Parse(time.DateOnly, p.BirthDate)
	d, err2 := time.Parse(time.DateOnly, p.DeathDate)
	if err1 != nil || err2 != nil {
		return true
	}
	// Turns 65 the day before the 65th birthday.
	turns65 := b.AddDate(65, 0, -1)
	return !d.Before(turns65)
}

func (r *ret) person(o Owner) *Person {
	if o == Spouse {
		return r.in.Spouse
	}
	return &r.in.Taxpayer
}

func (r *ret) name(o Owner) string {
	p := r.person(o)
	if p != nil && p.Name != "" {
		return p.Name
	}
	if o == Spouse {
		return "spouse"
	}
	return "taxpayer"
}

func (r *ret) validate() error {
	for ref, dollars := range r.in.Overrides {
		if !model.SupportsTypeOver(r.year, ref) {
			return &InputError{Field: "overrides." + ref, Msg: "this line cannot be typed over safely; edit its source instead"}
		}
		if dollars > 1_000_000_000_000 || dollars < 0 {
			return &InputError{Field: "overrides." + ref, Msg: "the typed amount is outside the allowed range"}
		}
	}
	switch r.st {
	case taxdata.Single, taxdata.MFJ, taxdata.MFS, taxdata.HOH, taxdata.QSS:
	default:
		return &InputError{Field: "filingStatus", Msg: fmt.Sprintf("unknown filing status %q (use single, mfj, mfs, hoh or qss)", r.st)}
	}
	if r.st == taxdata.MFJ && r.in.Spouse == nil {
		return &InputError{Field: "spouse", Msg: "a joint return needs the spouse"}
	}
	dates := map[string]string{"taxpayer.birthDate": r.in.Taxpayer.BirthDate, "taxpayer.deathDate": r.in.Taxpayer.DeathDate}
	if r.in.Spouse != nil {
		dates["spouse.birthDate"] = r.in.Spouse.BirthDate
		dates["spouse.deathDate"] = r.in.Spouse.DeathDate
	}
	for i, d := range r.in.Dependents {
		dates[fmt.Sprintf("dependents[%d].birthDate", i)] = d.BirthDate
	}
	for i, a := range r.in.Adjustments.AlimonyPaid {
		if a.AgreementDate == "" {
			return &InputError{Field: fmt.Sprintf("adjustments.alimonyPaid[%d].agreementDate", i), Msg: "the date of the divorce or separation agreement is required"}
		}
		dates[fmt.Sprintf("adjustments.alimonyPaid[%d].agreementDate", i)] = a.AgreementDate
	}
	dates["income.alimonyDate"] = r.in.Income.AlimonyDate
	for field, d := range dates {
		if d == "" {
			continue
		}
		if _, err := time.Parse(time.DateOnly, d); err != nil {
			return &InputError{Field: field, Msg: fmt.Sprintf("invalid date %q (use YYYY-MM-DD)", d)}
		}
	}
	if r.in.Income.AlimonyReceived.Cents != 0 && r.in.Income.AlimonyDate == "" {
		return &InputError{Field: "income.alimonyDate", Msg: "the date of the divorce or separation agreement is required"}
	}
	owners := map[string]Owner{}
	for i, w := range r.in.W2s {
		owners[fmt.Sprintf("w2s[%d].owner", i)] = w.Owner
		for field, a := range map[string]Amount{"wages": w.Wages, "fedWithheld": w.FedWithheld, "ssTax": w.SSTax, "medicareTax": w.MedicareTax} {
			if a.Cents < 0 {
				return &InputError{Field: fmt.Sprintf("w2s[%d].%s", i, field), Msg: "cannot be negative"}
			}
		}
	}
	for i, x := range r.in.Interest {
		owners[fmt.Sprintf("interest[%d].owner", i)] = x.Owner
	}
	for i, x := range r.in.Dividends {
		owners[fmt.Sprintf("dividends[%d].owner", i)] = x.Owner
	}
	for i, x := range r.in.Sales {
		owners[fmt.Sprintf("sales[%d].owner", i)] = x.Owner
		if x.Box != "" && !strings.Contains("ABCGHIDEFJKL", x.Box) || len(x.Box) > 1 {
			return &InputError{Field: fmt.Sprintf("sales[%d].box", i), Msg: fmt.Sprintf("unknown Form 8949 box %q", x.Box)}
		}
		if x.Box != "" && strings.Contains("DEFJKL", x.Box) != x.LongTerm {
			return &InputError{Field: fmt.Sprintf("sales[%d].box", i), Msg: "the box does not match the holding period"}
		}
	}
	for i, x := range r.in.Retirement {
		owners[fmt.Sprintf("retirement[%d].owner", i)] = x.Owner
	}
	for i, x := range r.in.SocialSecurity {
		owners[fmt.Sprintf("socialSecurity[%d].owner", i)] = x.Owner
	}
	for i, x := range r.in.Unemployment {
		owners[fmt.Sprintf("unemployment[%d].owner", i)] = x.Owner
	}
	for i, x := range r.in.Adjustments.Educator {
		owners[fmt.Sprintf("adjustments.educator[%d].owner", i)] = x.Owner
	}
	for i, x := range r.in.Adjustments.IRA {
		owners[fmt.Sprintf("adjustments.ira[%d].owner", i)] = x.Owner
	}
	for i, x := range r.in.Schedule1A.BusinessTips {
		owners[fmt.Sprintf("schedule1A.businessTips[%d].owner", i)] = x.Owner
	}
	for i, x := range r.in.Schedule1A.Overtime1099 {
		owners[fmt.Sprintf("schedule1A.overtime1099[%d].owner", i)] = x.Owner
	}
	for field, o := range owners {
		switch o {
		case Taxpayer, "":
		case Spouse:
			if r.st != taxdata.MFJ {
				return &InputError{Field: field, Msg: "only a joint return includes the spouse's items"}
			}
		default:
			return &InputError{Field: field, Msg: fmt.Sprintf("unknown owner %q (use taxpayer or spouse)", o)}
		}
	}
	return nil
}

// result assembles the attached forms in attachment order.
func (r *ret) result() *Result {
	var forms []*Form
	unused := []*Form{}
	for _, f := range r.forms {
		switch {
		case r.attached[f]:
			forms = append(forms, f)
		case len(f.Lines) > 0:
			unused = append(unused, f)
		}
	}
	sortForms(forms)
	sortForms(unused)
	layout := "2025"
	if r.y26() {
		layout = "2026"
	}
	res := &Result{Year: r.year, Layout: layout, DataStatus: r.td.Summary, Forms: forms, Unused: unused, Notes: r.notes}
	if res.Notes == nil {
		res.Notes = []Note{}
	}
	res.Summary = r.summary()
	return res
}

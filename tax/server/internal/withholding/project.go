package withholding

import (
	"fmt"
	"strings"
	"time"
)

// DefaultFloor is the take-home pay each paycheck keeps in "what the paychecks
// can carry" unless the person changes it in Planning details ($1,000).
const DefaultFloor int64 = 1000_00

// Retirement plan kinds, for the W-2 box 12 codes.
const (
	Plan401k = "401k" // codes D (before tax) and AA (Roth)
	Plan403b = "403b" // codes E and BB
	Plan457b = "457b" // codes G and EE (a governmental plan)
)

// PayStub holds the year-to-date amounts of a person's most recent pay stub,
// with the JSON names of the household file's pay stub. Amounts are cents.
type PayStub struct {
	PayDate              string `json:"payDate"`   // YYYY-MM-DD
	Frequency            string `json:"frequency"` // weekly, biweekly, semimonthly or monthly
	YTDGross             int64  `json:"ytdGross"`
	YTDFederalTax        int64  `json:"ytdFederalTax"`
	YTDSocialSecurityTax int64  `json:"ytdSocialSecurityTax"` // 0 when not typed: worked out
	YTDMedicareTax       int64  `json:"ytdMedicareTax"`       // 0 when not typed: worked out
	YTDRetirement        int64  `json:"ytdRetirement"`        // before-tax 401(k), 403(b) or 457(b) money
	YTDRoth              int64  `json:"ytdRoth"`              // Roth 401(k), 403(b) or 457(b) money
	// YTDBenefits is before-tax health, dental and vision coverage, flexible
	// spending, health savings account and dependent care money taken through
	// a cafeteria plan: no income tax, Social Security or Medicare tax on it.
	YTDBenefits      int64 `json:"ytdBenefits"`
	YTDHSA           int64 `json:"ytdHsa"`           // the part of YTDBenefits that went to a health savings account
	YTDDependentCare int64 `json:"ytdDependentCare"` // the part of YTDBenefits that went to a dependent care account
	TakeHome         int64 `json:"takeHome"`         // take-home pay on this stub; 0 when not typed
	PaychecksSoFar   int   `json:"paychecksSoFar"`   // typed by the person; 0 = counted from the pay date
	PaychecksLeft    int   `json:"paychecksLeft"`    // used only when PaychecksSoFar is typed
	// JobStarted is the date of the job's first paycheck this year when the
	// job started during the year (YYYY-MM-DD; "" when it ran all year), so
	// the paychecks so far are counted from it and the average paycheck isn't
	// spread over paydays the job never had. Typed paychecks so far win.
	JobStarted string `json:"jobStarted,omitempty"`
	// PayDays are the two days of the month that twice-a-month pay falls on,
	// the earlier first (31 means the last day of the month); empty means the
	// 15th and the last day, and the steps say that it is assumed.
	PayDays []int `json:"payDays,omitempty"`
}

// Input is a pay stub plus what else the projection needs.
type Input struct {
	PayStub
	// RetirementPlan is the plan of YTDRetirement and YTDRoth: "401k" (the
	// default), "403b" or "457b".
	RetirementPlan string `json:"retirementPlan"`
	// FilingStatus is the return's filing status ("single", "mfj", "mfs",
	// "hoh" or "qss"). When the Form W-4 is unknown, the calibration tries the
	// Form W-4 settings that go with it; "" tries them all.
	FilingStatus string `json:"filingStatus"`
	// W4 is the person's Form W-4 when known; nil when unknown, and then the
	// pay stub calibrates it.
	W4 *W4 `json:"w4"`
	// PaidEarlyAtNewYear says the employer pays a paycheck due on a weekend or
	// a holiday at the start of January on the last business day of December
	// (it then counts in December's year).
	PaidEarlyAtNewYear bool `json:"paidEarlyAtNewYear"`
}

// Paycheck holds the amounts of one paycheck (cents).
type Paycheck struct {
	Date          string `json:"date,omitempty"` // YYYY-MM-DD; "" for the average paycheck or typed counts
	Gross         int64  `json:"gross"`
	Retirement    int64  `json:"retirement"` // before tax
	Roth          int64  `json:"roth"`
	Benefits      int64  `json:"benefits"` // before tax, cafeteria plan (includes the next two)
	HSA           int64  `json:"hsa"`
	DependentCare int64  `json:"dependentCare"`
	// FederalWages is the pay federal income tax is figured on: gross pay minus
	// before-tax retirement money and benefits.
	FederalWages int64 `json:"federalWages"`
	// SocialSecurityWages is gross pay minus before-tax benefits (Medicare
	// wages are the same; the Social Security wage base is applied in the tax).
	SocialSecurityWages   int64 `json:"socialSecurityWages"`
	FederalTax            int64 `json:"federalTax"`
	SocialSecurityTax     int64 `json:"socialSecurityTax"`
	MedicareTax           int64 `json:"medicareTax"`           // with any Additional Medicare Tax
	AdditionalMedicareTax int64 `json:"additionalMedicareTax"` // part of MedicareTax
	TakeHome              int64 `json:"takeHome"`              // 0 when the stub's take-home pay is unknown
}

// W2 holds projected W-2 boxes (cents).
type W2 struct {
	Box1  int64   `json:"box1"`  // wages, tips, other compensation
	Box2  int64   `json:"box2"`  // federal income tax withheld
	Box3  int64   `json:"box3"`  // Social Security wages (up to the wage base)
	Box4  int64   `json:"box4"`  // Social Security tax withheld
	Box5  int64   `json:"box5"`  // Medicare wages and tips
	Box6  int64   `json:"box6"`  // Medicare tax withheld, with Additional Medicare Tax
	Box10 int64   `json:"box10"` // dependent care benefits
	Box12 []Box12 `json:"box12"`
}

// Box12 is one code of W-2 box 12.
type Box12 struct {
	Code   string `json:"code"`
	Amount int64  `json:"amount"`
}

// Code returns the amount of a box 12 code (0 when absent).
func (w W2) Code(code string) int64 {
	for _, b := range w.Box12 {
		if b.Code == code {
			return b.Amount
		}
	}
	return 0
}

// W4Fit says which Form W-4 settings the paychecks left use and how they were
// found.
type W4Fit struct {
	// Known is true when the person typed the Form W-4.
	Known bool `json:"known"`
	// Settings are used for every paycheck left.
	Settings W4 `json:"settings"`
	// StubPerPaycheck is the federal tax of an average paycheck on the stub.
	StubPerPaycheck int64 `json:"stubPerPaycheck"`
	// MethodPerPaycheck is what the method withholds with the filing status and
	// step 2 box alone (with the typed Form W-4 when known).
	MethodPerPaycheck int64 `json:"methodPerPaycheck"`
	// Adjustment is StubPerPaycheck minus MethodPerPaycheck for an unknown
	// Form W-4: positive becomes extra withholding (step 4(c)), negative
	// becomes credits (step 3).
	Adjustment int64 `json:"adjustment"`
	// Tried lists the settings tried, in the order tried (empty when known).
	Tried []W4Try `json:"tried"`
	// Worksheet is Worksheet 1A for an average paycheck with Settings.
	Worksheet Worksheet `json:"worksheet"`
}

// W4Try is one Form W-4 setting tried by the calibration.
type W4Try struct {
	FilingStatus      string `json:"filingStatus"`
	Step2             bool   `json:"step2"`
	MethodPerPaycheck int64  `json:"methodPerPaycheck"`
	Adjustment        int64  `json:"adjustment"`
}

// Step is one step of an explanation in plain words.
type Step struct {
	Key  string `json:"key"`
	Text string `json:"text"`
}

// Projection is a pay stub projected to December 31.
type Projection struct {
	Year           int        `json:"year"`
	Tables         TablesInfo `json:"tables"`
	Frequency      string     `json:"frequency"`
	PeriodsPerYear int        `json:"periodsPerYear"`
	PayDate        string     `json:"payDate"`
	// FirstPayDate is the year's first paycheck ("" when the counts were typed).
	FirstPayDate   string `json:"firstPayDate,omitempty"`
	PaychecksSoFar int    `json:"paychecksSoFar"`
	PaychecksLeft  int    `json:"paychecksLeft"`
	// PaidSince counts the paychecks after the stub that were already paid
	// on the day of AsOf (0 for the projection Project returns); they are no
	// longer among the paychecks left, and the W-2 counts them as projected.
	PaidSince int `json:"paidSince,omitempty"`
	// PayDatesLeft are the pay dates left (empty when the counts were typed).
	PayDatesLeft []string `json:"payDatesLeft"`
	// Average is the average paycheck so far; each paycheck left repeats it.
	Average Paycheck `json:"average"`
	// Paychecks are the paychecks left, in order (Social Security and
	// Medicare tax can change from one to the next near the limits).
	Paychecks []Paycheck `json:"paychecks"`
	// Gross is the projected gross pay for the year.
	Gross         int64    `json:"gross"`
	W2            W2       `json:"w2"`
	W4            W4Fit    `json:"w4"`
	TakeHomeKnown bool     `json:"takeHomeKnown"`
	Steps         []Step   `json:"steps"`
	Notes         []string `json:"notes"`
	Sources       []Cite   `json:"sources"`

	in    Input
	t     *tables
	ytdSS int64 // Social Security (and Medicare) wages so far, with the paychecks paid since the stub
	// paid are the paychecks after the stub already paid on the day of AsOf,
	// as projected; the W-2 adds them before the paychecks left.
	paid []Paycheck
}

// AsOf returns the projection as it stands on a later day (YYYY-MM-DD): the
// paychecks paid on or before that day count as paid, as projected, and only
// the ones after it are left. Change and CanCarry then change only those;
// PaychecksLeft, PayDatesLeft and Paychecks list them and PaidSince counts
// the others. The projected W-2 still counts every paycheck of the year, so
// W2 stays the same. A projection whose counts were typed has no pay dates
// and comes back as it is, as does one with no paycheck paid by that day.
// The projection itself is never changed.
func (p *Projection) AsOf(day string) (*Projection, error) {
	if p == nil || p.t == nil {
		return nil, errNoStub()
	}
	d, err := time.Parse(dateLayout, day)
	if err != nil {
		return nil, inputErr("day", "Enter the day as YYYY-MM-DD.")
	}
	k := 0
	for k < len(p.PayDatesLeft) && k < len(p.Paychecks) {
		pd, err := time.Parse(dateLayout, p.PayDatesLeft[k])
		if err != nil || pd.After(d) {
			break
		}
		k++
	}
	if k == 0 {
		return p, nil
	}
	c := *p
	c.paid = append(append([]Paycheck(nil), p.paid...), p.Paychecks[:k]...)
	c.PaidSince = p.PaidSince + k
	c.PaychecksLeft = p.PaychecksLeft - k
	c.PayDatesLeft = append([]string{}, p.PayDatesLeft[k:]...)
	c.Paychecks = append([]Paycheck{}, p.Paychecks[k:]...)
	for _, x := range p.Paychecks[:k] {
		c.ytdSS += x.SocialSecurityWages
	}
	return &c, nil
}

// Project projects a pay stub to December 31 of its year: the paychecks left,
// the W-2 boxes, and the Form W-4 settings that reproduce the stub's federal
// tax. The pay date's year must have tables (Years).
func Project(in Input) (*Projection, error) {
	pay, err := in.validate()
	if err != nil {
		return nil, err
	}
	year := pay.Year()
	t, err := tablesFor(year)
	if err != nil {
		return nil, inputErr("payDate", "%s", err.Error())
	}
	p := &Projection{
		Year: year, Tables: t.info(), Frequency: in.Frequency, PeriodsPerYear: PeriodsPerYear(in.Frequency),
		PayDate: in.PayDate, PayDatesLeft: []string{}, Notes: []string{}, TakeHomeKnown: in.TakeHome > 0,
		in: in, t: t,
	}
	var cal payCalendar
	typed := in.PaychecksSoFar > 0
	if typed {
		p.PaychecksSoFar, p.PaychecksLeft = in.PaychecksSoFar, in.PaychecksLeft
	} else {
		opt := calendarOptions{early: in.PaidEarlyAtNewYear}
		if in.JobStarted != "" {
			opt.start, _ = time.Parse(dateLayout, in.JobStarted) // checked by validate
		}
		if len(in.PayDays) == 2 {
			opt.days = [2]int{in.PayDays[0], in.PayDays[1]}
		}
		cal = buildCalendarWith(pay, in.Frequency, opt)
		p.PaychecksSoFar, p.PaychecksLeft = cal.soFar, len(cal.left)
		p.FirstPayDate = cal.first.Format(dateLayout)
		for _, d := range cal.left {
			p.PayDatesLeft = append(p.PayDatesLeft, d.Format(dateLayout))
		}
	}

	// The average paycheck so far stands for each paycheck left.
	n := int64(p.PaychecksSoFar)
	avg := func(v int64) int64 { return divRound(v, n) }
	a := Paycheck{
		Gross: avg(in.YTDGross), Retirement: avg(in.YTDRetirement), Roth: avg(in.YTDRoth),
		Benefits: avg(in.YTDBenefits), HSA: avg(in.YTDHSA), DependentCare: avg(in.YTDDependentCare),
	}
	a.FederalWages = max(0, a.Gross-a.Retirement-a.Benefits)
	a.SocialSecurityWages = max(0, a.Gross-a.Benefits)
	stubFed := avg(in.YTDFederalTax)
	p.W4 = p.fitW4(a.FederalWages, stubFed)

	// The stub's own paycheck, taxed at its place in the year: the base for
	// take-home pay differences.
	p.ytdSS = in.YTDGross - in.YTDBenefits
	before := p.ytdSS - a.SocialSecurityWages
	a.FederalTax = stubFed
	a.SocialSecurityTax = t.socialSecurity(a.SocialSecurityWages, before)
	reg, addl := t.medicare(a.SocialSecurityWages, before)
	a.MedicareTax, a.AdditionalMedicareTax = reg+addl, addl
	a.TakeHome = in.TakeHome
	p.Average = a

	p.Paychecks = p.simulate(nil)
	p.Gross = in.YTDGross
	for _, c := range p.Paychecks {
		p.Gross += c.Gross
	}
	p.W2 = p.w2(p.Paychecks)
	p.Sources = p.sources(!typed)

	p.Steps = append(p.Steps, Step{"payPeriods", fmt.Sprintf("Paid %s: %d pay periods a year (Publication 15-T, Table 3).", frequencyWords(in.Frequency), p.PeriodsPerYear)})
	if typed {
		p.Steps = append(p.Steps, Step{"count", fmt.Sprintf("You typed %s so far and %d left, so SerieX doesn't list the dates.", plural(p.PaychecksSoFar, "paycheck"), p.PaychecksLeft)})
	} else {
		words := cal.countWords(pay, in.Frequency, p.PeriodsPerYear)
		if in.JobStarted == "" && p.PaychecksSoFar > 1 {
			words += fmt.Sprintf(" If the job started later in %d, type the paychecks so far and left from the pay stub, or the average paycheck comes out too small.", year)
		}
		p.Steps = append(p.Steps, Step{"count", words})
		p.Notes = append(p.Notes, cal.notes(year)...)
	}
	p.Steps = append(p.Steps, p.averageStep(), p.federalStep())
	p.Steps = append(p.Steps, Step{"worksheet", "Worksheet 1A for one paycheck: " + p.W4.Worksheet.describe()})
	p.Steps = append(p.Steps, p.socialSecurityStep(), p.medicareStep(), p.w2Step())
	p.Notes = append(p.Notes, p.projectionNotes()...)
	return p, nil
}

// validate checks the input and returns the pay date.
func (in Input) validate() (time.Time, error) {
	pay, err := time.Parse(dateLayout, in.PayDate)
	if err != nil {
		return time.Time{}, inputErr("payDate", "Enter the pay date shown on the pay stub.")
	}
	periods := PeriodsPerYear(in.Frequency)
	if periods == 0 {
		return time.Time{}, inputErr("frequency", "%s", frequencyMessage)
	}
	amounts := []struct {
		key, label string
		v          int64
	}{
		{"ytdGross", "gross pay", in.YTDGross},
		{"ytdFederalTax", "federal income tax", in.YTDFederalTax},
		{"ytdSocialSecurityTax", "Social Security tax", in.YTDSocialSecurityTax},
		{"ytdMedicareTax", "Medicare tax", in.YTDMedicareTax},
		{"ytdRetirement", "before-tax retirement money", in.YTDRetirement},
		{"ytdRoth", "Roth money", in.YTDRoth},
		{"ytdBenefits", "before-tax benefits", in.YTDBenefits},
		{"ytdHsa", "health savings account money", in.YTDHSA},
		{"ytdDependentCare", "dependent care account money", in.YTDDependentCare},
		{"takeHome", "take-home pay", in.TakeHome},
	}
	for _, a := range amounts {
		if a.v < 0 {
			return time.Time{}, inputErr(a.key, "The %s can't be negative.", a.label)
		}
		if a.v > maxAmount {
			return time.Time{}, inputErr(a.key, "The %s is too large.", a.label)
		}
	}
	if in.YTDGross == 0 {
		return time.Time{}, inputErr("ytdGross", "Enter the gross pay so far this year from the pay stub.")
	}
	if in.YTDRetirement+in.YTDBenefits > in.YTDGross {
		return time.Time{}, inputErr("ytdRetirement", "Before-tax retirement money and benefits can't add up to more than the gross pay.")
	}
	if in.YTDRetirement+in.YTDBenefits+in.YTDRoth+in.YTDFederalTax > in.YTDGross {
		return time.Time{}, inputErr("ytdFederalTax", "The amounts taken out of the pay can't add up to more than the gross pay.")
	}
	if in.YTDHSA+in.YTDDependentCare > in.YTDBenefits {
		return time.Time{}, inputErr("ytdBenefits", "Health savings account and dependent care money are part of the before-tax benefits, so the benefits must be at least their total.")
	}
	if in.PaychecksSoFar < 0 {
		return time.Time{}, inputErr("paychecksSoFar", "The number of paychecks so far can't be negative.")
	}
	if in.PaychecksSoFar > 0 {
		if in.PaychecksLeft < 0 {
			return time.Time{}, inputErr("paychecksLeft", "The number of paychecks left can't be negative.")
		}
		if in.PaychecksSoFar+in.PaychecksLeft > periods+1 {
			return time.Time{}, inputErr("paychecksLeft", "Pay %s makes at most %d paychecks in a year.", frequencyWords(in.Frequency), periods+1)
		}
	}
	if in.JobStarted != "" {
		start, err := time.Parse(dateLayout, in.JobStarted)
		switch {
		case err != nil:
			return time.Time{}, inputErr("jobStarted", "Enter the date of the job's first paycheck this year.")
		case start.Year() != pay.Year():
			return time.Time{}, inputErr("jobStarted", "The job's first paycheck must be in %d, the year of the pay stub. A job that started before %d ran all year: leave it empty.", pay.Year(), pay.Year())
		case start.After(pay):
			return time.Time{}, inputErr("jobStarted", "The job's first paycheck can't come after the pay stub's date.")
		}
	}
	if len(in.PayDays) > 0 {
		d := in.PayDays
		if in.Frequency != Semimonthly {
			return time.Time{}, inputErr("payDays", "Pay days of the month are only for pay twice a month.")
		}
		if len(d) != 2 || d[0] < 1 || d[1] > 31 || d[0] >= d[1] || d[1]-d[0] < 7 {
			return time.Time{}, inputErr("payDays", "Give the two days of the month you are paid, the earlier first (for example 1 and 15, or 15 and 31 for the last day).")
		}
	}
	switch in.RetirementPlan {
	case "", Plan401k, Plan403b, Plan457b:
	default:
		return time.Time{}, inputErr("retirementPlan", "Choose the retirement plan: 401(k), 403(b) or 457(b).")
	}
	switch in.FilingStatus {
	case "", "single", "mfj", "mfs", "hoh", "qss":
	default:
		return time.Time{}, inputErr("filingStatus", "Choose a filing status: single, married filing jointly, married filing separately, head of household or qualifying surviving spouse.")
	}
	if in.W4 != nil {
		if err := in.W4.validate("w4"); err != nil {
			return time.Time{}, err
		}
	}
	return pay, nil
}

// w4Candidate is a filing status and step 2 box the calibration tries.
type w4Candidate struct {
	status string
	step2  bool
}

// candidates are the Form W-4 settings tried for a return's filing status, in
// the order that wins a tie.
func candidates(filing string) []w4Candidate {
	switch filing {
	case "mfj", "qss":
		return []w4Candidate{{W4MFJ, false}, {W4MFJ, true}}
	case "single", "mfs":
		return []w4Candidate{{W4Single, false}, {W4Single, true}}
	case "hoh":
		// Many heads of household never changed a Form W-4 that says single.
		return []w4Candidate{{W4HOH, false}, {W4HOH, true}, {W4Single, false}, {W4Single, true}}
	}
	return []w4Candidate{{W4Single, false}, {W4MFJ, false}, {W4HOH, false}, {W4Single, true}, {W4MFJ, true}, {W4HOH, true}}
}

// fitW4 finds the Form W-4 settings for the paychecks left. A typed Form W-4
// is used as it is. Otherwise every candidate's withholding on an average
// paycheck is compared with the stub's, the closest wins, and the difference
// becomes extra withholding (step 4(c)) or credits (step 3), so the method
// gives exactly the stub's average.
func (p *Projection) fitW4(wages, stub int64) W4Fit {
	periods := p.PeriodsPerYear
	if p.in.W4 != nil {
		ws := p.t.worksheet(*p.in.W4, periods, wages)
		return W4Fit{Known: true, Settings: *p.in.W4, StubPerPaycheck: stub, MethodPerPaycheck: ws.Withhold, Tried: []W4Try{}, Worksheet: ws}
	}
	var tried []W4Try
	best := -1
	for _, c := range candidates(p.in.FilingStatus) {
		got := p.t.withhold(W4{FilingStatus: c.status, Step2: c.step2}, periods, wages)
		tried = append(tried, W4Try{FilingStatus: c.status, Step2: c.step2, MethodPerPaycheck: got, Adjustment: stub - got})
		if best < 0 || abs64(stub-got) < abs64(tried[best].Adjustment) {
			best = len(tried) - 1
		}
	}
	b := tried[best]
	w := W4{FilingStatus: b.FilingStatus, Step2: b.Step2}
	if b.Adjustment >= 0 {
		w.ExtraWithholding = b.Adjustment
	} else {
		w.Dependents = -b.Adjustment * int64(periods)
	}
	return W4Fit{Settings: w, StubPerPaycheck: stub, MethodPerPaycheck: b.MethodPerPaycheck, Adjustment: b.Adjustment,
		Tried: tried, Worksheet: p.t.worksheet(w, periods, wages)}
}

// simulate figures each paycheck left with the changes applied to every one of
// them (nil: as projected). Validation of the changes is the caller's.
func (p *Projection) simulate(changes []Change) []Paycheck {
	t, a := p.t, p.Average
	var d Paycheck
	var extra int64
	for _, c := range changes {
		switch c.Kind {
		case KindRetirement:
			d.Retirement += c.Amount
		case KindRoth:
			d.Roth += c.Amount
		case KindHSA:
			d.HSA += c.Amount
			d.Benefits += c.Amount
		case KindDependentCare:
			d.DependentCare += c.Amount
			d.Benefits += c.Amount
		case KindExtraWithholding:
			extra += c.Amount
		}
	}
	ytd := p.ytdSS
	out := make([]Paycheck, p.PaychecksLeft)
	for i := range out {
		c := a
		c.Retirement += d.Retirement
		c.Roth += d.Roth
		c.Benefits += d.Benefits
		c.HSA += d.HSA
		c.DependentCare += d.DependentCare
		c.FederalWages = max(0, c.Gross-c.Retirement-c.Benefits)
		c.SocialSecurityWages = max(0, c.Gross-c.Benefits)
		c.FederalTax = max(0, t.withhold(p.W4.Settings, p.PeriodsPerYear, c.FederalWages)+extra)
		c.SocialSecurityTax = t.socialSecurity(c.SocialSecurityWages, ytd)
		reg, addl := t.medicare(c.SocialSecurityWages, ytd)
		c.MedicareTax, c.AdditionalMedicareTax = reg+addl, addl
		ytd += c.SocialSecurityWages
		c.TakeHome = 0
		if p.TakeHomeKnown {
			c.TakeHome = a.TakeHome -
				(c.Retirement - a.Retirement) - (c.Roth - a.Roth) - (c.Benefits - a.Benefits) -
				(c.FederalTax - a.FederalTax) - (c.SocialSecurityTax - a.SocialSecurityTax) - (c.MedicareTax - a.MedicareTax)
		}
		c.Date = ""
		if i < len(p.PayDatesLeft) {
			c.Date = p.PayDatesLeft[i]
		}
		out[i] = c
	}
	return out
}

// retirementCodes returns the W-2 box 12 codes of the plan: before tax, Roth.
func (in Input) retirementCodes() (string, string) {
	switch in.RetirementPlan {
	case Plan403b:
		return "E", "BB"
	case Plan457b:
		return "G", "EE"
	}
	return "D", "AA"
}

func (in Input) planName() string {
	switch in.RetirementPlan {
	case Plan403b:
		return "403(b)"
	case Plan457b:
		return "457(b)"
	}
	return "401(k)"
}

// w2 adds the paychecks left to the year-to-date amounts (after the
// paychecks paid since the stub, when the projection is seen from a later
// day).
func (p *Projection) w2(left []Paycheck) W2 {
	in, t := p.in, p.t
	stub := p.ytdSS // Social Security wages on the stub
	for _, c := range p.paid {
		stub -= c.SocialSecurityWages
	}
	w := W2{
		Box1:  in.YTDGross - in.YTDRetirement - in.YTDBenefits,
		Box2:  in.YTDFederalTax,
		Box4:  in.YTDSocialSecurityTax,
		Box6:  in.YTDMedicareTax,
		Box10: in.YTDDependentCare,
		Box12: []Box12{},
	}
	if w.Box4 == 0 {
		w.Box4 = t.ssTaxYTD(stub)
	}
	if w.Box6 == 0 {
		w.Box6 = t.medicareTaxYTD(stub)
	}
	ss := stub
	ret, roth, hsa := in.YTDRetirement, in.YTDRoth, in.YTDHSA
	for _, c := range append(append([]Paycheck(nil), p.paid...), left...) {
		w.Box1 += c.FederalWages
		w.Box2 += c.FederalTax
		w.Box4 += c.SocialSecurityTax
		w.Box6 += c.MedicareTax
		w.Box10 += c.DependentCare
		ss += c.SocialSecurityWages
		ret += c.Retirement
		roth += c.Roth
		hsa += c.HSA
	}
	w.Box3 = min(ss, t.ssWageBase.v)
	w.Box5 = ss
	pre, after := in.retirementCodes()
	for _, b := range []Box12{{pre, ret}, {after, roth}, {"W", hsa}} {
		if b.Amount > 0 {
			w.Box12 = append(w.Box12, b)
		}
	}
	return w
}

// sources lists what the projection relies on.
func (p *Projection) sources(dates bool) []Cite {
	t := p.t
	out := t.cites()
	out = append(out,
		Cite{What: "Before-tax 401(k), 403(b) and 457(b) money: no federal income tax withholding, but Social Security and Medicare tax", Status: Final, Source: t.rules["retirement"]},
		Cite{What: "Health savings account money through a cafeteria plan: no income tax withholding, Social Security or Medicare tax", Status: Final, Source: t.rules["hsa"]},
		Cite{What: "Dependent care account money: no income tax withholding, Social Security or Medicare tax, up to the yearly exclusion", Status: Final, Source: t.rules["dependentCare"]},
		Cite{What: "W-2 boxes 1 to 6, 10 and 12", Status: Final, Source: t.rules["w2"]},
	)
	if dates {
		out = append(out, Cite{What: "Bank holidays, for pay dates on a weekend or holiday", Status: Final, Source: t.rules["holidays"]})
	}
	return out
}

// ---------------------------------------------------------------------------
// explanations

func (p *Projection) averageStep() Step {
	a, in := p.Average, p.in
	s := fmt.Sprintf("Each paycheck so far averaged %s of gross pay (%s ÷ %d)", money(a.Gross), money(in.YTDGross), p.PaychecksSoFar)
	var parts []string
	if a.Retirement > 0 {
		parts = append(parts, fmt.Sprintf("%s of before-tax %s money", money(a.Retirement), in.planName()))
	}
	if a.Roth > 0 {
		parts = append(parts, fmt.Sprintf("%s of Roth %s money", money(a.Roth), in.planName()))
	}
	if a.Benefits > 0 {
		parts = append(parts, fmt.Sprintf("%s of before-tax benefits", money(a.Benefits)))
	}
	parts = append(parts, fmt.Sprintf("%s of federal income tax", money(p.W4.StubPerPaycheck)))
	s += ", with " + listWords(parts) + ". "
	if p.PaychecksLeft == 0 {
		return Step{"average", s + "No paychecks are left, so the year-to-date amounts are the W-2."}
	}
	return Step{"average", s + "SerieX expects each paycheck left to be the same."}
}

func (p *Projection) federalStep() Step {
	f := p.W4
	if f.Known {
		s := fmt.Sprintf("Federal income tax: with the Form W-4 you typed, %s, the percentage method in Publication 15-T withholds %s a paycheck; the stub averages %s. The paychecks left use your Form W-4.",
			w4Words(f.Settings.FilingStatus, f.Settings.Step2), money(f.MethodPerPaycheck), money(f.StubPerPaycheck))
		return Step{"federal", s}
	}
	var tried []string
	for _, t := range f.Tried {
		tried = append(tried, fmt.Sprintf("%s withholds %s", w4Words(t.FilingStatus, t.Step2), money(t.MethodPerPaycheck)))
	}
	s := fmt.Sprintf("Federal income tax: the stub averages %s a paycheck. The Form W-4 isn't known, so SerieX tried the settings that fit the return with the percentage method in Publication 15-T (Worksheet 1A): %s. The closest is %s",
		money(f.StubPerPaycheck), strings.Join(tried, "; "), w4Words(f.Settings.FilingStatus, f.Settings.Step2))
	switch {
	case f.Adjustment > 0:
		s += fmt.Sprintf(", %s less than the stub, so SerieX counts the difference as extra withholding in Step 4(c).", money(f.Adjustment))
	case f.Adjustment < 0:
		s += fmt.Sprintf(", %s more than the stub, so SerieX counts the difference as credits in Step 3 (%s a year).", money(-f.Adjustment), money(f.Settings.Dependents))
	default:
		s += ", which gives exactly the stub's amount."
	}
	if f.Adjustment != 0 {
		s += fmt.Sprintf(" With these settings the method gives the stub's %s.", money(f.Worksheet.Withhold))
	}
	if p.PaychecksLeft > 0 {
		s += " The paychecks left use the same settings."
	}
	return Step{"federal", s}
}

func (p *Projection) socialSecurityStep() Step {
	t, a := p.t, p.Average
	s := fmt.Sprintf("Social Security tax: %s of the pay, %s of a %s paycheck, on wages up to %s in %d.",
		rate(t.ssRate.v), money(pct(a.SocialSecurityWages, t.ssRate.v)), money(a.SocialSecurityWages), wholeMoney(t.ssWageBase.v), p.Year)
	base := t.ssWageBase.v
	switch {
	case p.ytdSS >= base:
		s += fmt.Sprintf(" Social Security wages so far (%s) already reach that limit, so the paychecks left withhold none.", money(p.ytdSS))
	case p.W2.Box5 > base:
		for i, c := range p.Paychecks {
			if c.SocialSecurityTax < pct(c.SocialSecurityWages, t.ssRate.v) {
				when := p.paycheckName(i)
				s += fmt.Sprintf(" The year's Social Security wages reach the limit with %s: it withholds %s, and the paychecks after it withhold none.", when, money(c.SocialSecurityTax))
				break
			}
		}
	default:
		s += fmt.Sprintf(" The year's Social Security wages come to %s, under the limit.", money(p.W2.Box5))
	}
	return Step{"socialSecurity", s}
}

func (p *Projection) medicareStep() Step {
	t, a := p.t, p.Average
	reg := pct(a.SocialSecurityWages, t.medicareRate.v)
	s := fmt.Sprintf("Medicare tax: %s of the pay, %s a paycheck. The employer also withholds %s Additional Medicare Tax on the year's wages over %s.",
		rate(t.medicareRate.v), money(reg), rate(t.addlRate.v), wholeMoney(t.addlThreshold.v))
	thr := t.addlThreshold.v
	var addl int64
	first := -1
	for i, c := range p.Paychecks {
		addl += c.AdditionalMedicareTax
		if c.AdditionalMedicareTax > 0 && first < 0 {
			first = i
		}
	}
	switch {
	case p.W2.Box5 <= thr:
		s += fmt.Sprintf(" The year's Medicare wages (%s) stay under it.", money(p.W2.Box5))
	case p.ytdSS > thr:
		s += fmt.Sprintf(" Medicare wages so far (%s) are already over it, so the paychecks left withhold %s of it in all.", money(p.ytdSS), money(addl))
	case first >= 0:
		s += fmt.Sprintf(" The year's Medicare wages pass it with %s; from then on the paychecks withhold %s of it in all.", p.paycheckName(first), money(addl))
	}
	return Step{"medicare", s}
}

// paycheckName is "the paycheck of Nov 13" or "paycheck 3 of those left".
func (p *Projection) paycheckName(i int) string {
	if i < len(p.PayDatesLeft) {
		d, _ := time.Parse(dateLayout, p.PayDatesLeft[i])
		return "the paycheck of " + shortDate(d)
	}
	return fmt.Sprintf("paycheck %d of those left", i+1)
}

func (p *Projection) w2Step() Step {
	w, in := p.W2, p.in
	pre, after := in.retirementCodes()
	var minus []string
	if r := w.Code(pre); r > 0 {
		minus = append(minus, fmt.Sprintf("%s of before-tax %s money", money(r), in.planName()))
	}
	ben := in.YTDBenefits
	for _, c := range p.Paychecks {
		ben += c.Benefits
	}
	if ben > 0 {
		minus = append(minus, fmt.Sprintf("%s of before-tax benefits", money(ben)))
	}
	box1 := fmt.Sprintf("box 1 %s", money(w.Box1))
	if len(minus) > 0 {
		box1 += fmt.Sprintf(" (gross pay %s, minus %s)", money(p.Gross), listWords(minus))
	}
	parts := []string{box1, "box 2 " + money(w.Box2)}
	box3 := "box 3 " + money(w.Box3)
	if w.Box3 < w.Box5 {
		box3 += " (Social Security wages stop at the limit)"
	}
	parts = append(parts, box3, "box 4 "+money(w.Box4), "box 5 "+money(w.Box5), "box 6 "+money(w.Box6))
	if w.Box10 > 0 {
		parts = append(parts, "box 10 "+money(w.Box10)+" (dependent care benefits)")
	}
	words := map[string]string{
		pre: "before-tax " + in.planName() + " money", after: "Roth " + in.planName() + " money",
		"W": "health savings account money through the employer",
	}
	for _, b := range w.Box12 {
		parts = append(parts, fmt.Sprintf("box 12 code %s %s (%s)", b.Code, money(b.Amount), words[b.Code]))
	}
	return Step{"w2", fmt.Sprintf("Projected W-2 for %d: %s.", p.Year, listWords(parts))}
}

// projectionNotes are the cautions the screens show with the estimate.
func (p *Projection) projectionNotes() []string {
	var out []string
	in, t := p.in, p.t
	if p.PaychecksLeft > 0 {
		out = append(out, "The paychecks left are expected to match the average paycheck so far. A bonus, a raise or unpaid time off this year makes the estimate less exact; the real W-2 replaces it.")
	}
	if t.status() == Estimate && t.fedNote != "" {
		out = append(out, t.fedNote)
	}
	if f := p.W4; f.Known && abs64(f.StubPerPaycheck-f.MethodPerPaycheck) > 100 {
		out = append(out, fmt.Sprintf("With the Form W-4 you typed, the method withholds %s a paycheck, but the stub averages %s. A bonus, a new Form W-4 during the year or a change in pay can explain it; box 2 uses your Form W-4 for the paychecks left.",
			money(f.MethodPerPaycheck), money(f.StubPerPaycheck)))
	}
	if in.YTDSocialSecurityTax > 0 {
		if want := t.ssTaxYTD(p.ytdSS); abs64(want-in.YTDSocialSecurityTax) > max(500, want/200) {
			out = append(out, fmt.Sprintf("The stub's Social Security tax (%s) differs from %s of the Social Security wages so far (%s). Some before-tax benefits may not lower Social Security wages; boxes 3 and 4 may differ.",
				money(in.YTDSocialSecurityTax), rate(t.ssRate.v), money(want)))
		}
	}
	if in.YTDMedicareTax > 0 {
		if want := t.medicareTaxYTD(p.ytdSS); abs64(want-in.YTDMedicareTax) > max(500, want/200) {
			out = append(out, fmt.Sprintf("The stub's Medicare tax (%s) differs from the Medicare tax on the wages so far (%s); box 6 may differ.",
				money(in.YTDMedicareTax), money(want)))
		}
	}
	_, addl := t.medicare(p.ytdSS, 0)
	for _, c := range p.Paychecks {
		addl += c.AdditionalMedicareTax
	}
	if addl > 0 {
		out = append(out, "Additional Medicare Tax withheld counts as a payment on the return (Form 8959). The tax itself depends on the filing status: it starts at $250,000 of wages for a joint return, $125,000 when married filing separately and $200,000 otherwise.")
	}
	if p.W2.Code("W") > 0 {
		out = append(out, "Box 12 code W also includes what the employer puts into the health savings account; the pay stub shows only the employee's part.")
	}
	return out
}

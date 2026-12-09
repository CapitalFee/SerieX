package strategies

import (
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"

	"seriextax/internal/calc"
	"seriextax/internal/engine"
	"seriextax/internal/filing"
	"seriextax/internal/model"
	"seriextax/internal/withholding"
	"seriextax/internal/workpaper"
)

// Env is what every strategy reads about the year: the run the plan starts
// from (your return, plus the plan's "what if" facts when it has any), your
// return itself, today, the plan, the year's limits and due dates. It is
// shared by the cards of one evaluation and never changed by them.
type Env struct {
	Year  int
	Kind  string    // the year's kind: "return" or "planning"
	Today time.Time // the day days-left counts start from
	// Status is the return's filing status ("single", "mfj", "mfs", "hoh", "qss").
	Status string
	// Run is the run the plan's moves start from; Base is your return (the
	// same run when the plan has no "what if" facts).
	Run, Base *engine.Run
	// Plan is the plan being figured (its name goes into the notes that "Did
	// it? Add to my return" writes).
	Plan    engine.PlanBand
	Amounts *Amounts
	Dates   filing.YearDates
	// Checked is the day the sources were last checked (YYYY-MM-DD).
	Checked string
	// AsPlanned is set on the copy Planned makes for the plan follow-up:
	// the plan as it stood before the year began, when every move could
	// still be made. A strategy then measures its room against the papers
	// the plan was made from where they are still in the file (the pay stub
	// rather than a real W-2 that kept it, your return without the Roth
	// conversions its papers show).
	AsPlanned bool

	w2s *w2Cache
}

// w2Cache keeps each filer's W-2s for one Env (their pay stubs seen from
// Today), so the many Apply calls of an evaluation read them once.
type w2Cache struct {
	sync.Mutex
	by map[string][]W2Doc
}

// Planned is the plan's environment as it stood before the year began (Dec
// 31 of the year before): every in-year move could still be made, every
// pay stub's paychecks after its pay date were still ahead, and nothing was
// too late. The plan follow-up (FollowUp) reads the planned amount of a
// move that is too late today from it, so a card left at its starting
// amount still says what the plan meant to do.
func (e *Env) Planned() *Env {
	c := *e
	c.Today = Day(e.Year-1, time.December, 31)
	c.AsPlanned = true
	c.w2s = &w2Cache{}
	return &c
}

// NewEnv builds the environment of a plan from the run its moves start from
// (start) and your return (base, which may be start itself).
func NewEnv(start, base *engine.Run, plan engine.PlanBand) (*Env, error) {
	if start == nil || start.Calc == nil || start.Data == nil || start.Work == nil {
		return nil, fmt.Errorf("strategies: the plan has no figured return to start from")
	}
	if base == nil {
		base = start
	}
	am, err := AmountsFor(start.Year)
	if err != nil {
		return nil, err
	}
	e := &Env{Year: start.Year, Kind: start.Kind, Today: start.Today, Status: start.Input.FilingStatus, Run: start, Base: base,
		Plan: plan, Amounts: am, Checked: checkedDate(), w2s: &w2Cache{}}
	if d, err := filing.Dates(start.Year); err == nil {
		e.Dates = d
	}
	return e, nil
}

var checked = sync.OnceValue(func() string {
	if d, err := filing.Checked(); err == nil && !d.IsZero() {
		return d.Format(time.DateOnly)
	}
	return "2026-11-01"
})

func checkedDate() string { return checked() }

// Data is the start run's saved data (documents, sections, people).
func (e *Env) Data() *workpaper.YearData { return e.Run.Data }

// Work is the start run's workpaper (sources, facts).
func (e *Env) Work() *workpaper.Result { return e.Run.Work }

// Calc is the start run's calculator result.
func (e *Env) Calc() *calc.Result { return e.Run.Calc }

// Joint reports a married-filing-jointly return.
func (e *Env) Joint() bool { return e.Status == "mfj" }

// Persons are the filers whose own items are on this return: the taxpayer,
// and the spouse on a joint return.
func (e *Env) Persons() []string {
	if e.Joint() && e.Data().People.Spouse != nil {
		return []string{model.PersonTaxpayer, model.PersonSpouse}
	}
	return []string{model.PersonTaxpayer}
}

// ValidPerson reports whether p is a filer of this return.
func (e *Env) ValidPerson(p string) bool {
	for _, q := range e.Persons() {
		if q == p {
			return true
		}
	}
	return false
}

func (e *Env) person(p string) *model.Person {
	ppl := &e.Data().People
	if p == model.PersonSpouse {
		return ppl.Spouse
	}
	return &ppl.Taxpayer
}

// Name is how a sentence names a filer: the first name on a return with two
// filers, "you" on a return with one ("Harold", "you").
func (e *Env) Name(p string) string {
	if len(e.Persons()) == 1 {
		return "you"
	}
	if x := e.person(p); x != nil && strings.TrimSpace(x.FirstName) != "" {
		return strings.TrimSpace(x.FirstName)
	}
	if p == model.PersonSpouse {
		return "your spouse"
	}
	return "you"
}

// Possessive is "Harold's" or "your".
func (e *Env) Possessive(p string) string {
	n := e.Name(p)
	switch n {
	case "you":
		return "your"
	case "your spouse":
		return "your spouse's"
	}
	return n + "'s"
}

// Age is the age a filer reaches by December 31 of the year (0 when the date
// of birth is unknown).
func (e *Env) Age(p string) int {
	x := e.person(p)
	if x == nil {
		return 0
	}
	b := ParseDate(x.BirthDate)
	if b.IsZero() {
		return 0
	}
	return e.Year - b.Year()
}

// AgeOn is a filer's age on a day, in whole years (0 when unknown).
func (e *Env) AgeOn(p string, day time.Time) float64 {
	x := e.person(p)
	if x == nil {
		return 0
	}
	b := ParseDate(x.BirthDate)
	if b.IsZero() {
		return 0
	}
	years := day.Year() - b.Year()
	if day.Month() < b.Month() || (day.Month() == b.Month() && day.Day() < b.Day()) {
		years--
	}
	// half years for the 59½ and 70½ rules
	half := b.AddDate(years, 6, 0)
	if !day.Before(half) {
		return float64(years) + 0.5
	}
	return float64(years)
}

// YearEnd is December 31 of the year.
func (e *Env) YearEnd() time.Time { return Day(e.Year, time.December, 31) }

// YearEnded reports whether today is after the year: in-year moves are too
// late, and only the choices still open on the return remain.
func (e *Env) YearEnded() bool { return e.Today.After(e.YearEnd()) }

// FileDate is the day the return is due (Apr 15 of the next year, moved off
// a weekend or holiday), from the filing package.
func (e *Env) FileDate() time.Time {
	if d := e.Dates.File.Date; !d.IsZero() {
		return Day(d.Year(), d.Month(), d.Day())
	}
	return Day(e.Year+1, time.April, 15)
}

// ExtendedDate is the last day to file with an extension (Oct 15 of the next
// year, moved off a weekend or holiday), from the filing package.
func (e *Env) ExtendedDate() time.Time {
	if d := e.Dates.Extended.Date; !d.IsZero() {
		return Day(d.Year(), d.Month(), d.Day())
	}
	return Day(e.Year+1, time.October, 15)
}

// FileDateDraft reports whether the due date comes only from a draft form
// (the filing package's status; build brief decision on filing dates).
func (e *Env) FileDateDraft() bool { return e.Dates.File.Status == filing.Draft }

// Deadline builds a card's deadline: the date, days left from today, and the
// words ("Nov 6, before his next paycheck · 5 days left"). what is said after
// the date ("before Harold's next paycheck"); "" says the date alone.
func (e *Env) Deadline(date time.Time, what string) *engine.Deadline {
	left := DaysBetween(e.Today, date)
	d := &engine.Deadline{Date: date.Format(time.DateOnly), DaysLeft: max(left, 0), Passed: left < 0}
	when := DateWords(date)
	if date.Year() == e.Today.Year() {
		when = ShortDate(date)
	}
	if what != "" {
		when += ", " + what
	}
	if d.Passed {
		d.Words = when + " · passed"
	} else {
		d.Words = when + " · " + DaysLeftWords(left)
	}
	return d
}

// Floor is the take-home pay each paycheck keeps (Planning details; $1,000
// unless changed), in cents.
func (e *Env) Floor() int64 {
	if f := int64(e.Data().Sections.Planning.TakeHomeFloor); f > 0 {
		return f
	}
	return withholding.DefaultFloor
}

// W2Doc is one W-2 of a filer, as the strategies read it.
type W2Doc struct {
	ID       int64
	Label    string
	Employer string
	EIN      string
	Estimate bool // an estimate (from a pay stub, last year or rough numbers)
	Body     *model.FormW2
	// Plan is the workplace plan of its retirement money: "401k", "403b" or
	// "457b" (from the box 12 codes), "" when box 13 isn't checked and no
	// code shows a plan.
	Plan string
	// Paychecks is the projection of its pay stub to December 31 as it
	// stands today (nil without a pay stub): the paychecks paid since the
	// stub count as paid, so PaychecksLeft, PayDatesLeft and Paychecks are
	// the ones still ahead, and a change reaches only those
	// (withholding.Projection.AsOf). PayDatesLeft is empty when the person
	// typed the paychecks so far and left on the pay stub: then
	// PaychecksLeft is the count typed. PaycheckError says why a pay stub
	// couldn't be projected.
	Paychecks     *withholding.Projection
	PaycheckError string
	// Stub is the same projection as of the pay stub's date (every paycheck
	// after it still ahead): what the plan was made from, for the plan
	// follow-up. LastPay is the year's last pay date it counts (YYYY-MM-DD;
	// the stub's own date when none are left after it, "" when the counts
	// were typed or there is no pay stub).
	Stub    *withholding.Projection
	LastPay string
}

// W2s lists a filer's W-2s in document order, each pay stub seen from Today.
func (e *Env) W2s(p string) []W2Doc {
	if c := e.w2s; c != nil {
		c.Lock()
		defer c.Unlock()
		if c.by == nil {
			c.by = map[string][]W2Doc{}
		}
		if ws, ok := c.by[p]; ok {
			return ws
		}
		ws := e.w2sOf(p)
		c.by[p] = ws
		return ws
	}
	return e.w2sOf(p)
}

func (e *Env) w2sOf(p string) []W2Doc {
	var out []W2Doc
	for _, d := range e.Data().Documents {
		if d.Kind != model.KindW2 || d.Owner != p {
			continue
		}
		w, ok := d.Data.(*model.FormW2)
		if !ok || w.Status == model.StatusExpected || w.Status == model.StatusNotComing {
			continue
		}
		doc := W2Doc{ID: d.ID, Label: d.Label, Employer: strings.TrimSpace(w.IssuerName), EIN: w.IssuerTIN,
			Estimate: w.Status == model.StatusEstimate, Body: w, Plan: w2Plan(w)}
		if doc.Employer == "" {
			doc.Employer = "the employer"
		}
		for _, pf := range e.Work().Facts.Paychecks {
			if pf.DocumentID != d.ID {
				continue
			}
			doc.Stub, doc.Paychecks, doc.PaycheckError = pf.Projection, pf.Projection, pf.Error
			if s := pf.Projection; s != nil {
				if n := len(s.PayDatesLeft); n > 0 {
					doc.LastPay = s.PayDatesLeft[n-1]
				} else if s.PaychecksSoFar > 0 && s.PaychecksLeft == 0 {
					doc.LastPay = s.PayDate
				}
				if now, err := s.AsOf(e.Today.Format(time.DateOnly)); err == nil {
					doc.Paychecks = now
				}
			}
		}
		out = append(out, doc)
	}
	return out
}

// PayDeadline is the deadline of a change to the paychecks of a W-2 (S01,
// S02 and S04 through payroll; whose is "Harold's"): before the next
// paycheck after today, to use all that are left; before the last paycheck of
// the year when the pay dates are unknown (no pay stub, or paychecks typed on
// the pay stub); after the last paycheck, its date, passed. tooLate reports
// that no paycheck of the year is left.
func (e *Env) PayDeadline(w W2Doc, whose string) (d *engine.Deadline, tooLate bool) {
	proj := w.Paychecks
	last := fmt.Sprintf("%s last paycheck of %d", whose, e.Year)
	if proj != nil && proj.PaychecksLeft == 0 || e.YearEnded() {
		date, what := e.YearEnd(), "before "+last
		if t := ParseDate(w.LastPay); !t.IsZero() {
			date, what = t, last
		}
		when := DateWords(date)
		if date.Year() == e.Today.Year() {
			when = ShortDate(date)
		}
		return &engine.Deadline{Date: date.Format(time.DateOnly), Passed: true, Words: when + ", " + what + " · passed"}, true
	}
	switch {
	case proj != nil && len(proj.PayDatesLeft) > 0:
		return e.Deadline(ParseDate(proj.PayDatesLeft[0]), fmt.Sprintf("before %s next paycheck (later means fewer paychecks)", whose)), false
	}
	return e.Deadline(e.YearEnd(), "before "+last), false
}

// TypedPaychecks says, for a pay stub whose paychecks were typed (no pay
// dates), that its count is as of the stub's date: "Harold's pay stub of Oct
// 23 counts 4 paychecks left; add a newer pay stub if some were paid
// since." ("" when the dates are known or there is no pay stub).
func (e *Env) TypedPaychecks(w W2Doc, whose string) string {
	p := w.Paychecks
	if p == nil || len(p.PayDatesLeft) > 0 || p.PaychecksLeft == 0 {
		return ""
	}
	return fmt.Sprintf("%s pay stub of %s counts %s left; add a newer pay stub if some were paid since.", CapFirst(whose),
		ShortDate(ParseDate(p.PayDate)), Plural(p.PaychecksLeft, "paycheck", "paychecks"))
}

// w2Plan says which workplace plan a W-2 shows.
func w2Plan(w *model.FormW2) string {
	plan := ""
	for _, c := range w.Codes {
		switch strings.ToUpper(strings.TrimSpace(c.Code)) {
		case "D", "AA":
			plan = withholding.Plan401k
		case "E", "BB":
			if plan == "" {
				plan = withholding.Plan403b
			}
		case "G", "EE":
			if plan == "" {
				plan = withholding.Plan457b
			}
		}
	}
	if plan == "" && w.RetirementPlan {
		plan = withholding.Plan401k
	}
	return plan
}

// PlanName writes "401(k)", "403(b)" or "457(b)".
func PlanName(plan string) string {
	switch plan {
	case withholding.Plan403b:
		return "403(b)"
	case withholding.Plan457b:
		return "457(b)"
	}
	return "401(k)"
}

// PriorWages is last year's Social Security wages (W-2 box 3) from an
// employer, for the Roth catch-up rule: from Planning details, else from last
// year's W-2 when last year's return is in the file. Known is false when
// neither has it.
type PriorWages struct {
	Cents int64
	Known bool
	From  string // "Planning details" or "the 2025 W-2"
}

// PriorSocialSecurityWages finds last year's box 3 from one employer.
func (e *Env) PriorSocialSecurityWages(p, employer, ein string) PriorWages {
	same := func(name, id string) bool {
		if ein != "" && id != "" {
			return normEIN(id) == normEIN(ein)
		}
		return strings.EqualFold(strings.TrimSpace(name), strings.TrimSpace(employer))
	}
	for _, w := range e.Data().Sections.Planning.PriorSocialSecurityWages {
		if w.Person == p && same(w.Employer, w.EmployerEIN) {
			return PriorWages{Cents: int64(w.Amount), Known: true, From: "Planning details"}
		}
	}
	if pr := e.Data().Prior; pr != nil {
		for _, d := range pr.Documents {
			if d.Kind != model.KindW2 || d.Owner != p {
				continue
			}
			if w, ok := d.Data.(*model.FormW2); ok && w.Status != model.StatusExpected && same(w.IssuerName, w.IssuerTIN) {
				return PriorWages{Cents: int64(w.SocialSecurityWages), Known: true, From: fmt.Sprintf("the %d W-2", pr.Year)}
			}
		}
	}
	return PriorWages{}
}

func normEIN(s string) string { return strings.ReplaceAll(strings.TrimSpace(s), "-", "") }

// Balance is a retirement account's value on December 31 of last year from
// Planning details (kind "traditionalIra", "rothIra" or "workplacePlan").
func (e *Env) Balance(p, kind string) (int64, bool) {
	var total int64
	found := false
	for _, b := range e.Data().Sections.Planning.RetirementBalances {
		if b.Person == p && b.Kind == kind {
			total += int64(b.Balance)
			found = true
		}
	}
	return total, found
}

// Line returns a line of the first instance of a form in a calculator
// result (0 when absent).
func Line(res *calc.Result, form, key string) int64 {
	if res == nil {
		return 0
	}
	for _, f := range res.Forms {
		if f.ID == form {
			return f.Lines[key]
		}
	}
	return 0
}

// LineOf returns a line of a form instance of one owner, attached or figured
// only for comparison (0 when absent).
func LineOf(res *calc.Result, form, owner, key string) (int64, bool) {
	if res == nil {
		return 0, false
	}
	for _, list := range [][]*calc.Form{res.Forms, res.Unused} {
		for _, f := range list {
			if f.ID == form && (owner == "" || f.Owner == owner || (f.Owner == "" && owner == model.PersonTaxpayer)) {
				v, ok := f.Lines[key]
				return v, ok
			}
		}
	}
	return 0, false
}

// Net is the bottom line of a result: the refund (positive) or the amount
// owed (negative).
func Net(res *calc.Result) int64 {
	if res == nil {
		return 0
	}
	return res.Summary.Overpaid - res.Summary.AmountOwed
}

// TotalTax is the total tax of a result (Form 1040 line 24; 2026: 24c), the
// amount plans compare, as the result box does. Refundable credits count at
// filing (Net), not in the total tax.
func TotalTax(res *calc.Result) int64 {
	if res == nil {
		return 0
	}
	return res.Summary.TotalTax
}

// Penalty is the penalty for paying too little during the year (Form 2210)
// that a result shows: Form 1040 line 38; or, when last year's tax isn't
// known and the calculator keeps the penalty off line 38, the most it can be
// (the worksheet line ws.es.penalty). A penalty the household asks the IRS
// to waive in full (Form 2210 box A) counts as none. Paying moves (S16, S17)
// change it without changing the total tax.
func Penalty(res *calc.Result) int64 {
	if res == nil {
		return 0
	}
	if p := Line(res, "f1040", "38"); p > 0 {
		return p
	}
	for _, f := range res.Forms {
		if f.ID == "f2210" && f.Checks["part2.box_A"] {
			return 0
		}
	}
	return max(0, Line(res, "f1040", "ws.es.penalty"))
}

// sortedKeys returns a map's keys in order.
func sortedKeys[V any](m map[string]V) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

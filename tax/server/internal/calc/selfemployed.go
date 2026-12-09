package calc

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"seriextax/internal/taxdata"
)

// Self-employment: Schedule C, Schedule SE, Forms 8995 and 8995-A, and
// Schedule 1 lines 16 (self-employed retirement plans, Publication 560) and
// 17 (self-employed health insurance, Form 7206 method). The modules run in
// this order, each in its slot (slots.go):
//
//	SlotBusinessIncome  scheduleC                  one Schedule C per business: Schedule 1 line 3
//	SlotSelfEmployment  scheduleSE                 one Schedule SE per person: Schedule 2 line 4, Schedule 1 line 15
//	SlotAdjustments     selfEmployedAdjustments    Schedule 1 lines 16 and 17, then the business tips of Schedule 1-A
//	SlotQBI             qbiDeduction               Form 8995 or 8995-A: Form 1040 line 13a (2026: 13b)
//
// The deductions depend on each other in one direction only, so a fixed
// order settles them without going round: self-employment tax (on net
// profit) -> its deductible half -> the retirement plan limit (net profit
// less that half) -> the health insurance limit (net profit less lines 15 and
// 16) -> the business tips of Schedule 1-A (net profit less all three) ->
// qualified business income (net profit less all of them and the tips
// deducted). None of the later amounts feeds back into an earlier one: the
// health insurance deduction does not lower self-employment tax, and the
// qualified business income deduction does not lower adjusted gross income.
// (The one real loop, with the premium tax credit for Marketplace coverage,
// is outside SerieX Tax.)
//
// A fifth function, seTraceCoreLines (SlotAfterReturn), changes no amount: it
// lists this module's lines as the inputs of the core's lines that take them
// (Schedule 1 lines 3, 15, 16 and 17, Schedule 2 line 4, Form 1040 line 13a or
// 13b), which the core writes with a formula in words only, so traces from
// Form 1040 reach the Schedules C and SE and the documents behind them.

func init() {
	register(SlotBusinessIncome, "f1040sc", scheduleC)
	register(SlotSelfEmployment, "f1040sse", scheduleSE)
	register(SlotAdjustments, "f1040s1", selfEmployedAdjustments)
	register(SlotQBI, "f8995", qbiDeduction)
	register(SlotAfterReturn, "f1040sc", seTraceCoreLines)
}

// seTraceCoreLines fills the inputs of the core's lines that add up this
// module's lines, when the core listed none (it never replaces inputs the
// core gives). Each input names the line it comes from, per business or per
// person, so the inputs add up to the line.
func seTraceCoreLines(r *ret) error {
	st := r.se
	if st == nil {
		return nil
	}
	fill := func(f *Form, key string, inputs []ExplainInput) {
		e, ok := f.Explain[key]
		if !ok || len(e.Inputs) > 0 || len(inputs) == 0 {
			return
		}
		e.Inputs = inputs
		f.Explain[key] = e
	}
	var l3, l15, l16, l17, l4 []ExplainInput
	for _, b := range st.businesses {
		if r.attached[b.form] {
			l3 = append(l3, ln("Schedule C line 31, "+b.label(), seLineRef(b.form, "31"), b.profit))
		}
		if b.health != 0 && b.healthKey != "" {
			l17 = append(l17, ln("Health insurance deduction, "+b.label(), "f1040s1:"+b.healthKey, b.health))
		}
	}
	for _, p := range st.people {
		if p.filed {
			l15 = append(l15, ln("Schedule SE line 13, "+r.name(p.owner), seLineRef(p.form, "13"), p.l13))
			l4 = append(l4, ln("Schedule SE line 12, "+r.name(p.owner), seLineRef(p.form, "12"), p.l12))
		}
	}
	for _, sr := range st.retirement {
		if sr.deducted != 0 {
			l16 = append(l16, ln("Self-employed retirement plans, "+r.name(sr.owner), "f1040s1:ws.serp."+seCol(sr.owner)+".deducted", sr.deducted))
		}
	}
	fill(r.s1, "3", l3)
	fill(r.s1, "15", l15)
	fill(r.s1, "16", l16)
	fill(r.s1, "17", l17)
	fill(r.s2, "4", l4)
	if r.qbi != 0 {
		for _, f := range r.forms {
			if f.Copy != 0 || !r.attached[f] {
				continue
			}
			switch f.ID {
			case "f8995":
				k := r.pick("15", "17")
				fill(r.f1040, r.pick("13a", "13b"), []ExplainInput{ln("Form 8995 line "+k, seLineRef(f, k), r.qbi)})
			case "f8995a":
				k := r.pick("39", "41")
				fill(r.f1040, r.pick("13a", "13b"), []ExplainInput{ln("Form 8995-A line "+k, seLineRef(f, k), r.qbi)})
			}
		}
	}
	return nil
}

// SelfEmploymentItems are the inputs of Schedule C, Schedule SE, Forms 8995
// and 8995-A, and Schedule 1 lines 16 and 17.
type SelfEmploymentItems struct {
	// Businesses: one Schedule C each, in the order given.
	Businesses []Business `json:"businesses,omitempty"`
	// Retirement: contributions to self-employed retirement plans, checked
	// against the Publication 560 limits (Schedule 1 line 16).
	Retirement []SERetirementContribution `json:"retirement,omitempty"`
	// ChurchEmployeeIncome: wages from a church that elected out of social
	// security and Medicare taxes (Schedule SE line 5a), per person. The W-2
	// stays in Input.W2s.
	ChurchEmployeeIncome []PersonAmount `json:"churchEmployeeIncome,omitempty"`
	// QBILossCarryforward: last year's qualified business net loss
	// carryforward (Form 8995 line 3), entered as a positive amount.
	QBILossCarryforward Amount `json:"qbiLossCarryforward"`
	// REITLossCarryforward: last year's qualified REIT dividends and PTP
	// loss carryforward (Form 8995 line 7), entered as a positive amount.
	REITLossCarryforward Amount `json:"reitLossCarryforward"`
	// Withheld1099: federal income tax withheld on Forms 1099 that have no
	// other place in Input, such as box 4 of Forms 1099-NEC, 1099-MISC and
	// 1099-K, business or not. It goes on Form 1040 line 25b.
	Withheld1099 []FormWithholding `json:"withheld1099,omitempty"`
}

// Business is one sole proprietorship (Schedule C).
type Business struct {
	ID          string          `json:"id,omitempty"` // the caller's id; not used in the computation
	Owner       Owner           `json:"owner"`
	Name        string          `json:"name,omitempty"`        // line C, business name
	Description string          `json:"description,omitempty"` // line A, principal business or profession
	Code        string          `json:"code,omitempty"`        // line B, six-digit principal business code
	EIN         string          `json:"ein,omitempty"`         // line D
	Address     BusinessAddress `json:"address"`               // line E
	// AccountingMethod is "cash", "accrual" or "other" (line F).
	AccountingMethod      string `json:"accountingMethod,omitempty"`
	AccountingMethodOther string `json:"accountingMethodOther,omitempty"`
	// MateriallyParticipated is line G; nil when not answered (the
	// calculator then assumes yes and says so where it matters).
	MateriallyParticipated *bool `json:"materiallyParticipated,omitempty"`
	StartedThisYear        bool  `json:"startedThisYear,omitempty"`      // line H
	Payments1099Required   *bool `json:"payments1099Required,omitempty"` // line I
	Filed1099s             *bool `json:"filed1099s,omitempty"`           // line J
	// Statutory: the business holds a statutory employee's pay (Form W-2
	// box 13, "Statutory employee"). Its receipts are W-2 box 1; it owes no
	// self-employment tax and backs no self-employed retirement plan or
	// health insurance deduction. Keep that W-2 in Input.W2s with box 1
	// (Wages) left at zero, so its withholding and social security wages
	// count but its pay is not also on Form 1040 line 1a.
	Statutory bool `json:"statutory,omitempty"`
	// SpecifiedService: a specified service trade or business (health, law,
	// accounting, consulting, performing arts, athletics, financial services
	// and the like). It matters only above the qualified business income
	// threshold; nil when not answered (treated as no, with a note).
	SpecifiedService *bool `json:"specifiedService,omitempty"`

	Receipts      []Receipt        `json:"receipts,omitempty"`  // line 1
	Returns       Amount           `json:"returns"`             // line 2
	OtherIncome   Amount           `json:"otherIncome"`         // line 6
	Inventory     *Inventory       `json:"inventory,omitempty"` // Part III
	Expenses      BusinessExpenses `json:"expenses"`
	OtherExpenses []OtherExpense   `json:"otherExpenses,omitempty"` // Part V
	Vehicles      []Vehicle        `json:"vehicles,omitempty"`      // line 9 and Part IV
	HomeOffice    *HomeOffice      `json:"homeOffice,omitempty"`    // line 30, simplified method
	// AtRisk is "all" or "some" (line 32, for a loss).
	AtRisk string `json:"atRisk,omitempty"`
	// HealthInsurance: premiums for health insurance (medical, dental,
	// vision, Medicare) set up under this business for you, your spouse and
	// dependents, for the months no one could join a subsidized employer
	// plan (Schedule 1 line 17). Long-term care premiums are not covered.
	HealthInsurance Amount `json:"healthInsurance"`
	// W2Wages and UBIA are Form 8995-A lines 4 and 7, used only above the
	// qualified business income threshold. W2Wages nil means the wages on
	// line 26.
	W2Wages *Amount `json:"w2Wages,omitempty"`
	UBIA    Amount  `json:"ubia"`
	// Tips: qualified tips on Forms 1099 (1099-NEC box 1b, 1099-MISC box
	// 13a, 1099-K box 1c). The calculator lists the business on Schedule 1-A
	// Part II with its net profit and allocable deductions, so do not also
	// put it in Schedule1A.BusinessTips.
	Tips []PayerTip `json:"tips,omitempty"`
}

// BusinessAddress is Schedule C line E.
type BusinessAddress struct {
	Street string `json:"street,omitempty"`
	Apt    string `json:"apt,omitempty"`
	City   string `json:"city,omitempty"`
	State  string `json:"state,omitempty"`
	ZIP    string `json:"zip,omitempty"`
}

// Receipt is one amount of gross receipts (Schedule C line 1).
type Receipt struct {
	// Form is "1099-NEC", "1099-MISC", "1099-K", "W-2" (a statutory
	// employee's box 1) or "" for income not on a form.
	Form   string `json:"form,omitempty"`
	Payer  string `json:"payer,omitempty"`
	Amount Amount `json:"amount"`
}

// Inventory is Schedule C Part III (cost of goods sold).
type Inventory struct {
	// Method is "cost", "lower" (lower of cost or market) or "other" (line 33).
	Method           string `json:"method,omitempty"`
	ValuationChanged *bool  `json:"valuationChanged,omitempty"` // line 34
	Beginning        Amount `json:"beginning"`                  // line 35
	Purchases        Amount `json:"purchases"`                  // line 36
	Labor            Amount `json:"labor"`                      // line 37
	Materials        Amount `json:"materials"`                  // line 38
	OtherCosts       Amount `json:"otherCosts"`                 // line 39
	Ending           Amount `json:"ending"`                     // line 41
}

// BusinessExpenses are the expense lines of Schedule C Part II, other than
// car and truck expenses (line 9, from Vehicles) and business use of the
// home (line 30).
type BusinessExpenses struct {
	Advertising      Amount `json:"advertising"`      // line 8
	Commissions      Amount `json:"commissions"`      // line 10
	ContractLabor    Amount `json:"contractLabor"`    // line 11
	Depletion        Amount `json:"depletion"`        // line 12
	Depreciation     Amount `json:"depreciation"`     // line 13, figured on Form 4562
	EmployeeBenefits Amount `json:"employeeBenefits"` // line 14
	Insurance        Amount `json:"insurance"`        // line 15, other than health
	MortgageInterest Amount `json:"mortgageInterest"` // line 16a
	// VehicleLoanInterest is line 16b from 2026; on the 2025 form it is
	// part of line 16b, other interest.
	VehicleLoanInterest Amount `json:"vehicleLoanInterest"`
	OtherInterest       Amount `json:"otherInterest"`   // line 16c (2025: 16b)
	Legal               Amount `json:"legal"`           // line 17
	Office              Amount `json:"office"`          // line 18
	PensionPlans        Amount `json:"pensionPlans"`    // line 19, plans for employees
	RentVehicles        Amount `json:"rentVehicles"`    // line 20a
	RentProperty        Amount `json:"rentProperty"`    // line 20b
	Repairs             Amount `json:"repairs"`         // line 21
	Supplies            Amount `json:"supplies"`        // line 22
	TaxesLicenses       Amount `json:"taxesLicenses"`   // line 23
	Travel              Amount `json:"travel"`          // line 24a
	Meals               Amount `json:"meals"`           // what was paid; line 24b is the deductible 50%
	Utilities           Amount `json:"utilities"`       // line 25
	Wages               Amount `json:"wages"`           // line 26
	EnergyBuildings     Amount `json:"energyBuildings"` // line 27a, figured on Form 7205
}

// OtherExpense is one row of Schedule C Part V.
type OtherExpense struct {
	Description string `json:"description"`
	Amount      Amount `json:"amount"`
}

// Vehicle is a car or truck used in the business (line 9, Part IV).
type Vehicle struct {
	Description     string `json:"description,omitempty"`
	PlacedInService string `json:"placedInService,omitempty"` // YYYY-MM-DD, line 43
	BusinessMiles   int64  `json:"businessMiles"`             // line 44a
	// BusinessMilesLate: of the business miles, those driven in the year's
	// later mileage rate period (2026: from July 1, at 76 cents). Nil when
	// not known: the miles are then spread evenly over the days of the year.
	BusinessMilesLate *int64 `json:"businessMilesLate,omitempty"`
	CommutingMiles    int64  `json:"commutingMiles"` // line 44b
	OtherMiles        int64  `json:"otherMiles"`     // line 44c
	// Method is "mileage" (the standard mileage rate, the default) or
	// "actual" (ActualExpenses).
	Method string `json:"method,omitempty"`
	// ActualExpenses: the business part of gasoline, oil, repairs,
	// insurance and the like (method "actual"). Depreciation goes on line
	// 13, loan interest on 16b and lease payments on 20a.
	ActualExpenses Amount `json:"actualExpenses"`
	// ParkingTolls: business parking fees and tolls (either method).
	ParkingTolls     Amount `json:"parkingTolls"`
	AvailableOffDuty *bool  `json:"availableOffDuty,omitempty"` // line 45
	AnotherVehicle   *bool  `json:"anotherVehicle,omitempty"`   // line 46
	Evidence         *bool  `json:"evidence,omitempty"`         // line 47a
	EvidenceWritten  *bool  `json:"evidenceWritten,omitempty"`  // line 47b
}

// HomeOffice is business use of the home by the simplified method.
type HomeOffice struct {
	HomeSquareFeet     int64 `json:"homeSquareFeet"`     // line 30 (a)
	BusinessSquareFeet int64 `json:"businessSquareFeet"` // line 30 (b)
	// Months: months with 15 days or more of business use, counted at the
	// end of the year; 0 means all 12.
	Months int `json:"months,omitempty"`
	// ByMonth: the square feet used for business in each month, January
	// first (0 for a month with less than 15 days of use), when the area
	// changed during the year. It replaces BusinessSquareFeet and Months in
	// the computation.
	ByMonth []int64 `json:"byMonth,omitempty"`
}

// monthly returns the business square feet of each month.
func (h *HomeOffice) monthly() [12]int64 {
	var m [12]int64
	if len(h.ByMonth) > 0 {
		copy(m[:], h.ByMonth)
		return m
	}
	n := h.Months
	if n == 0 {
		n = 12
	}
	for i := 12 - n; i < 12; i++ {
		m[i] = h.BusinessSquareFeet
	}
	return m
}

// SERetirementContribution is what one person put into a self-employed
// retirement plan for the year (Schedule 1 line 16).
type SERetirementContribution struct {
	Owner Owner `json:"owner"`
	// Plan is "sep", "solo401k" or "simple".
	Plan string `json:"plan"`
	// Amount is the total put in. When Deferral, CatchUp and Employer are
	// all zero it is split the most favorable way: elective deferrals first,
	// then catch-up, then employer contributions, none of it Roth.
	Amount Amount `json:"amount"`
	// The parts, when known: elective deferrals and catch-up (solo 401(k)
	// and SIMPLE IRA), the Roth part of both (not deductible), and employer
	// contributions (SEP; profit sharing or match).
	Deferral Amount `json:"deferral"`
	CatchUp  Amount `json:"catchUp"`
	Roth     Amount `json:"roth"`
	Employer Amount `json:"employer"`
	// PlanRate is the plan's rate for employer contributions; nil means the
	// most allowed, 25%.
	PlanRate *taxdata.Rate `json:"planRate,omitempty"`
	// SimpleGeneralLimits (SIMPLE IRA only): the general SIMPLE limits
	// apply, because the business had more than 25 employees who earned
	// $5,000 or more last year and did not elect the higher limits. Left
	// false, the higher limits of a business with 25 or fewer such employees
	// apply, as for a self-employed person's own plan (IRC 408(p)(2)(E)(i)).
	SimpleGeneralLimits bool `json:"simpleGeneralLimits,omitempty"`
}

// FormWithholding is federal income tax withheld on one Form 1099.
type FormWithholding struct {
	Form   string `json:"form"` // "1099-NEC", "1099-MISC", "1099-K", ...
	Payer  string `json:"payer,omitempty"`
	Amount Amount `json:"amount"`
}

// seState is the self-employment part of a return being computed: what the
// Schedule C module found, kept for the modules that run later. It is nil
// when the Schedule C module did not run (a test that replaces it).
type seState struct {
	am         *seAmounts
	businesses []*seBusiness
	people     []*sePerson // taxpayer first; people with a business or church income
	retirement []*seRetire // Publication 560 results per person
}

type seBusiness struct {
	in     *Business
	idx    int // index in Input.SelfEmployment.Businesses
	owner  Owner
	form   *Form // its Schedule C
	gross  int64 // line 7
	profit int64 // line 31
	// Amounts attributable to the business (dollars): its share of its
	// owner's deductible part of self-employment tax and retirement plan
	// deduction (by net profit, Treas. Reg. 1.199A-3(b)(1)(vi)), its health
	// insurance deduction, and the part of the Schedule 1-A tips deduction
	// that comes from its tips.
	seDed, retire, health, tipsDed int64
	healthKey                      string // the Schedule 1 worksheet line of its health insurance deduction
	tips, tipsCounted              int64  // Schedule 1-A columns (xii) and (xiii)
	tipsListed                     bool   // listed on Schedule 1-A Part II
}

// seSubject reports whether the business's profit is subject to
// self-employment tax (everything but statutory employee pay).
func (b *seBusiness) seSubject() bool { return !b.in.Statutory }

// label names the business in explanations and notes.
func (b *seBusiness) label() string {
	switch {
	case b.in.Name != "":
		return b.in.Name
	case b.in.Description != "":
		return b.in.Description
	case b.in.Statutory:
		return "statutory employee pay"
	}
	return "business " + strconv.Itoa(b.idx+1)
}

type sePerson struct {
	owner  Owner
	form   *Form // Schedule SE
	profit int64 // line 2: the person's businesses subject to self-employment tax, combined
	l4a    int64
	l4c    int64 // net earnings from self-employment (0 with church employee income only)
	l6     int64 // self-employment income (Form 8959 line 8 reads it)
	l12    int64 // self-employment tax
	l13    int64 // deductible part
	filed  bool  // Schedule SE is attached
}

// businessL13 is the part of line 13 that comes from the person's
// businesses: line 13 times line 4c divided by line 6. The rest comes from
// church employee income (line 5b), which is wages, not a business, so it is
// not attributable to any business's qualified business income (Treas. Reg.
// 1.199A-3(b)(1)(vi): only to the extent the business's income was used to
// figure the deduction).
func (p *sePerson) businessL13() int64 {
	if !p.filed || p.l4c <= 0 || p.l6 <= 0 {
		return 0
	}
	return taxdata.MulDiv(p.l13, p.l4c, p.l6)
}

// seIncome is Schedule SE line 6 of a person (0 without a Schedule SE), for
// Form 8959 Part II.
func (r *ret) seIncome(o Owner) int64 {
	if r.se == nil {
		return 0
	}
	for _, p := range r.se.people {
		if p.owner == o && p.filed {
			return p.l6
		}
	}
	return 0
}

// statutoryPay is a person's statutory employee pay: line 1 of the
// Schedules C with the statutory employee box checked. It is earned income
// (earned income credit Worksheet B line 3, Schedule 8812 Earned Income
// Worksheet line 2a, Form 2441, IRA compensation) though it is on neither
// Form 1040 line 1a nor Schedule SE, and not in r.businessEarned.
func (r *ret) statutoryPay(o Owner) int64 {
	if r.se == nil {
		return 0
	}
	var pay int64
	for _, b := range r.se.businesses {
		if b.owner == o && b.in.Statutory {
			pay += b.form.Lines["1"]
		}
	}
	return pay
}

func (st *seState) person(o Owner) *sePerson {
	for _, p := range st.people {
		if p.owner == o {
			return p
		}
	}
	return nil
}

// seLineRef names a line of a form instance for an explanation:
// "f1040sc@taxpayer:31", "f1040sc#1@spouse:31" (the spouse's second
// Schedule C), "f8995a#1:2.A". The core's plain "form:key" stays the
// reference of an instance with no copy number and no owner.
func seLineRef(f *Form, key string) string {
	var b strings.Builder
	b.WriteString(f.ID)
	if f.Copy > 0 {
		b.WriteString("#" + strconv.Itoa(f.Copy))
	}
	if f.Owner != "" {
		b.WriteString("@" + f.Owner)
	}
	b.WriteString(":" + key)
	return b.String()
}

// seCol is the worksheet column of a person: "you" or "spouse", as in the
// core's IRA worksheet keys.
func seCol(o Owner) string {
	if o == Spouse {
		return "spouse"
	}
	return "you"
}

// scRef names a Schedule C line: the 2026 Schedule C is final (the core's
// fref says "IRS draft" for every 2026 form).
func (r *ret) scRef(line string) string {
	if r.year <= 2026 {
		return fmt.Sprintf("%d Schedule C, %s", r.year, line)
	}
	return fmt.Sprintf("%d planning, laid out like the 2026 Schedule C, %s", r.year, line)
}

// seInstr names an instruction that has a 2026 IRS draft: the Instructions
// for Schedule C, Schedule SE and Form 8995.
func (r *ret) seInstr(doc, what string) string {
	switch {
	case r.year == 2025:
		return "2025 Instructions for " + doc + ", " + what
	case r.year == 2026:
		return "2026 Instructions for " + doc + " (IRS draft), " + what
	}
	return "2026 Instructions for " + doc + " (IRS draft; assumed unchanged for " + strconv.Itoa(r.year) + "), " + what
}

// pubRef names Publication 560 (2025), the latest published.
func (r *ret) pubRef(what string) string {
	if r.year == 2025 {
		return "Publication 560 (2025), " + what
	}
	return fmt.Sprintf("Publication 560 (2025), %s, with the %d limits (the latest published edition)", what, r.year)
}

// f7206Ref names Form 7206 (2025), the latest published.
func (r *ret) f7206Ref(what string) string {
	if r.year == 2025 {
		return "2025 Form 7206, " + what
	}
	return "2025 Form 7206, " + what + " (the latest published; assumed unchanged for " + strconv.Itoa(r.year) + ")"
}

// seUSD writes whole dollars with thousands separators, as the notes and
// formulas print them: "$12,000", "-$2,000".
func seUSD(d int64) string {
	if d < 0 {
		return "-$" + seCommas(-d)
	}
	return "$" + seCommas(d)
}

// seCap starts a sentence with a name or label: "taxpayer has" becomes
// "Taxpayer has" (names given in the input start with a capital already).
func seCap(s string) string {
	if s == "" || s[0] < 'a' || s[0] > 'z' {
		return s
	}
	return strings.ToUpper(s[:1]) + s[1:]
}

// seRateDollars returns cents times a rate, rounded once to whole dollars.
func seRateDollars(cents int64, rt taxdata.Rate) int64 {
	if rt.Den == 0 {
		return 0
	}
	return taxdata.MulDiv(cents, rt.Num, rt.Den*100)
}

type seNamedAmount struct {
	name string
	a    Amount
}

func seYesNo(r *ret, f *Form, key string, v *bool) {
	if v != nil {
		yesNo(r, f, key, *v)
	}
}

func seDigits(s string) string {
	var b strings.Builder
	for _, c := range s {
		if c >= '0' && c <= '9' {
			b.WriteRune(c)
		}
	}
	return b.String()
}

// validateSE checks the self-employment input; errors carry the field path.
func (r *ret) validateSE() error {
	se := r.in.SelfEmployment
	owner := func(field string, o Owner) error {
		switch o {
		case Taxpayer, "":
			return nil
		case Spouse:
			if r.st != taxdata.MFJ {
				return &InputError{Field: field, Msg: "only a joint return includes the spouse's items"}
			}
			return nil
		}
		return &InputError{Field: field, Msg: fmt.Sprintf("unknown owner %q (use taxpayer or spouse)", o)}
	}
	nonNeg := func(field string, a Amount) error {
		if a.Cents < 0 {
			return &InputError{Field: field, Msg: "cannot be negative"}
		}
		return nil
	}
	oneOf := func(field, v string, allowed ...string) error {
		for _, a := range allowed {
			if v == a {
				return nil
			}
		}
		return &InputError{Field: field, Msg: fmt.Sprintf("unknown value %q (use %s)", v, strings.Join(allowed[1:], ", "))}
	}
	date := func(field, v string) error {
		if v == "" {
			return nil
		}
		if _, err := time.Parse(time.DateOnly, v); err != nil {
			return &InputError{Field: field, Msg: fmt.Sprintf("invalid date %q (use YYYY-MM-DD)", v)}
		}
		return nil
	}
	for i := range se.Businesses {
		b := &se.Businesses[i]
		p := fmt.Sprintf("selfEmployment.businesses[%d]", i)
		if err := owner(p+".owner", b.Owner); err != nil {
			return err
		}
		if err := oneOf(p+".accountingMethod", b.AccountingMethod, "", "cash", "accrual", "other"); err != nil {
			return err
		}
		if err := oneOf(p+".atRisk", b.AtRisk, "", "all", "some"); err != nil {
			return err
		}
		for j, x := range b.Receipts {
			f := fmt.Sprintf("%s.receipts[%d]", p, j)
			if err := oneOf(f+".form", x.Form, "", "1099-NEC", "1099-MISC", "1099-K", "W-2"); err != nil {
				return err
			}
			if err := nonNeg(f+".amount", x.Amount); err != nil {
				return err
			}
			if (x.Form == "W-2") != b.Statutory {
				if b.Statutory {
					return &InputError{Field: f + ".form", Msg: "a statutory employee's Schedule C holds only W-2 box 1 pay; self-employment income needs its own Schedule C"}
				}
				return &InputError{Field: f + ".form", Msg: "W-2 pay belongs on a Schedule C only for a statutory employee (mark the business statutory)"}
			}
			if x.Form == "W-2" && x.Amount.Src != "" {
				for k, w := range r.in.W2s {
					if w.Wages.Src == x.Amount.Src && w.Wages.Cents != 0 {
						return &InputError{Field: fmt.Sprintf("w2s[%d].wages", k), Msg: "a statutory employee's W-2 box 1 goes on Schedule C only; leave it out of the W-2 wages so it is not counted twice"}
					}
				}
			}
		}
		e := b.Expenses
		amounts := []seNamedAmount{
			{"returns", b.Returns}, {"healthInsurance", b.HealthInsurance}, {"ubia", b.UBIA},
			{"expenses.advertising", e.Advertising}, {"expenses.commissions", e.Commissions},
			{"expenses.contractLabor", e.ContractLabor}, {"expenses.depletion", e.Depletion},
			{"expenses.depreciation", e.Depreciation}, {"expenses.employeeBenefits", e.EmployeeBenefits},
			{"expenses.insurance", e.Insurance}, {"expenses.mortgageInterest", e.MortgageInterest},
			{"expenses.vehicleLoanInterest", e.VehicleLoanInterest}, {"expenses.otherInterest", e.OtherInterest},
			{"expenses.legal", e.Legal}, {"expenses.office", e.Office}, {"expenses.pensionPlans", e.PensionPlans},
			{"expenses.rentVehicles", e.RentVehicles}, {"expenses.rentProperty", e.RentProperty},
			{"expenses.repairs", e.Repairs}, {"expenses.supplies", e.Supplies},
			{"expenses.taxesLicenses", e.TaxesLicenses}, {"expenses.travel", e.Travel},
			{"expenses.meals", e.Meals}, {"expenses.utilities", e.Utilities}, {"expenses.wages", e.Wages},
			{"expenses.energyBuildings", e.EnergyBuildings},
		}
		if b.W2Wages != nil {
			amounts = append(amounts, seNamedAmount{"w2Wages", *b.W2Wages})
		}
		if inv := b.Inventory; inv != nil {
			if err := oneOf(p+".inventory.method", inv.Method, "", "cost", "lower", "other"); err != nil {
				return err
			}
			amounts = append(amounts, seNamedAmount{"inventory.beginning", inv.Beginning}, seNamedAmount{"inventory.purchases", inv.Purchases},
				seNamedAmount{"inventory.labor", inv.Labor}, seNamedAmount{"inventory.materials", inv.Materials},
				seNamedAmount{"inventory.otherCosts", inv.OtherCosts}, seNamedAmount{"inventory.ending", inv.Ending})
		}
		for _, a := range amounts {
			if err := nonNeg(p+"."+a.name, a.a); err != nil {
				return err
			}
		}
		for j, x := range b.OtherExpenses {
			if err := nonNeg(fmt.Sprintf("%s.otherExpenses[%d].amount", p, j), x.Amount); err != nil {
				return err
			}
		}
		for j, x := range b.Tips {
			if b.Statutory {
				return &InputError{Field: fmt.Sprintf("%s.tips[%d]", p, j), Msg: "tips reported on a Form 1099 belong to a business, not to statutory employee pay"}
			}
			if err := nonNeg(fmt.Sprintf("%s.tips[%d].amount", p, j), x.Amount); err != nil {
				return err
			}
		}
		for j, v := range b.Vehicles {
			f := fmt.Sprintf("%s.vehicles[%d]", p, j)
			if err := oneOf(f+".method", v.Method, "", "mileage", "actual"); err != nil {
				return err
			}
			if err := date(f+".placedInService", v.PlacedInService); err != nil {
				return err
			}
			if v.BusinessMiles < 0 || v.CommutingMiles < 0 || v.OtherMiles < 0 {
				return &InputError{Field: f + ".businessMiles", Msg: "miles cannot be negative"}
			}
			if v.BusinessMilesLate != nil && (*v.BusinessMilesLate < 0 || *v.BusinessMilesLate > v.BusinessMiles) {
				return &InputError{Field: f + ".businessMilesLate", Msg: "must be between 0 and the business miles"}
			}
			if err := nonNeg(f+".actualExpenses", v.ActualExpenses); err != nil {
				return err
			}
			if err := nonNeg(f+".parkingTolls", v.ParkingTolls); err != nil {
				return err
			}
		}
		if h := b.HomeOffice; h != nil {
			f := p + ".homeOffice"
			switch {
			case h.BusinessSquareFeet < 0 || h.HomeSquareFeet < 0:
				return &InputError{Field: f + ".businessSquareFeet", Msg: "square feet cannot be negative"}
			case h.HomeSquareFeet > 0 && h.BusinessSquareFeet > h.HomeSquareFeet:
				return &InputError{Field: f + ".businessSquareFeet", Msg: "the business part cannot be larger than the home"}
			case h.Months < 0 || h.Months > 12:
				return &InputError{Field: f + ".months", Msg: "must be between 0 and 12"}
			case len(h.ByMonth) != 0 && len(h.ByMonth) != 12:
				return &InputError{Field: f + ".byMonth", Msg: "give the square feet of all 12 months"}
			}
			for j, v := range h.ByMonth {
				if v < 0 || (h.HomeSquareFeet > 0 && v > h.HomeSquareFeet) {
					return &InputError{Field: fmt.Sprintf("%s.byMonth[%d]", f, j), Msg: "must be between 0 and the home's square feet"}
				}
			}
		}
	}
	for i, c := range se.Retirement {
		p := fmt.Sprintf("selfEmployment.retirement[%d]", i)
		if err := owner(p+".owner", c.Owner); err != nil {
			return err
		}
		switch c.Plan {
		case "sep", "solo401k", "simple":
		default:
			return &InputError{Field: p + ".plan", Msg: fmt.Sprintf("unknown plan %q (use sep, solo401k or simple)", c.Plan)}
		}
		for _, a := range []seNamedAmount{{"amount", c.Amount}, {"deferral", c.Deferral}, {"catchUp", c.CatchUp}, {"roth", c.Roth}, {"employer", c.Employer}} {
			if err := nonNeg(p+"."+a.name, a.a); err != nil {
				return err
			}
		}
		parts := c.Deferral.Cents + c.CatchUp.Cents + c.Employer.Cents
		switch {
		case c.Plan == "sep" && (c.Deferral.Cents != 0 || c.CatchUp.Cents != 0 || c.Roth.Cents != 0):
			return &InputError{Field: p + ".deferral", Msg: "a SEP takes employer contributions only"}
		case parts != 0 && c.Amount.Cents != 0 && parts != c.Amount.Cents:
			return &InputError{Field: p + ".amount", Msg: "the amount must equal the deferral, catch-up and employer parts added"}
		case c.Roth.Cents > c.Deferral.Cents+c.CatchUp.Cents && parts != 0:
			return &InputError{Field: p + ".roth", Msg: "the Roth part cannot be more than the deferral and catch-up"}
		case c.Roth.Cents != 0 && parts == 0:
			return &InputError{Field: p + ".roth", Msg: "give the deferral and catch-up parts along with the Roth part"}
		case c.PlanRate != nil && (c.PlanRate.Num <= 0 || c.PlanRate.Den <= 0 || c.PlanRate.Num*4 > c.PlanRate.Den):
			return &InputError{Field: p + ".planRate", Msg: "the plan rate must be more than 0 and at most 25%"}
		case c.SimpleGeneralLimits && c.Plan != "simple":
			return &InputError{Field: p + ".simpleGeneralLimits", Msg: "applies only to a SIMPLE IRA"}
		}
	}
	for i, c := range se.ChurchEmployeeIncome {
		p := fmt.Sprintf("selfEmployment.churchEmployeeIncome[%d]", i)
		if err := owner(p+".owner", c.Owner); err != nil {
			return err
		}
		if err := nonNeg(p+".amount", c.Amount); err != nil {
			return err
		}
	}
	for i, w := range se.Withheld1099 {
		if err := nonNeg(fmt.Sprintf("selfEmployment.withheld1099[%d].amount", i), w.Amount); err != nil {
			return err
		}
	}
	if err := nonNeg("selfEmployment.qbiLossCarryforward", se.QBILossCarryforward); err != nil {
		return err
	}
	return nonNeg("selfEmployment.reitLossCarryforward", se.REITLossCarryforward)
}

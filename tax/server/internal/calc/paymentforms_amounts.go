package calc

import (
	"encoding/json"
	"fmt"
	"time"

	"seriextax/internal/taxdata"
)

// The amounts and dates of Forms 8889, 2210 and 1040-ES for each tax year,
// each with its source and status (the taxdata statuses). They live here,
// next to the form modules that use them; PaymentsEntries lists them for the
// tables-and-sources screen.

// payParam is one value with its source and status.
type payParam[T any] struct {
	Value  T
	Status taxdata.Status
	Source string // address plus page or section
	Title  string // the document
	Note   string // how an estimate was made
}

// hsaLimits are the Form 8889 contribution limits, in whole dollars.
type hsaLimits struct {
	SelfOnly int64 `json:"selfOnly"`
	Family   int64 `json:"family"`
	CatchUp  int64 `json:"catchUp55"` // for a person 55 or older at the end of the year
}

// paySafeHarbor are the estimated tax rules of IRC 6654(d)(1) and (e)(1).
type paySafeHarbor struct {
	CurrentYear   taxdata.Rate `json:"currentYear"`   // 90% of this year's tax
	PriorYear     taxdata.Rate `json:"priorYear"`     // 100% of last year's tax
	PriorYearHigh taxdata.Rate `json:"priorYearHigh"` // 110% when last year's AGI was over HighAGI
	HighAGI       int64        `json:"highAGI"`       // 150,000
	HighAGIMFS    int64        `json:"highAGIMFS"`    // 75,000 when this year's status is married filing separately
	Minimum       int64        `json:"minimum"`       // no penalty when the tax less withholding is under $1,000
}

// payRatePeriod is one rate period of the Form 2210 penalty worksheet: the
// days after From through To carry Rate, divided by Divisor (365, or 366 in
// a leap year).
type payRatePeriod struct {
	From    string         `json:"from"` // the worksheet's computation starting date
	To      string         `json:"to"`   // last day of the period
	Rate    taxdata.Rate   `json:"rate"`
	Divisor int64          `json:"divisor"`
	Status  taxdata.Status `json:"status"`
}

// payDates are the due dates of one tax year (YYYY-MM-DD).
type payDates struct {
	Installments [4]string `json:"installments"` // the four estimated tax payments
	Return       string    `json:"return"`
	Extended     string    `json:"extended"`
	// SkipFourth: filing the return and paying the whole balance by this date
	// takes the place of the January installment.
	SkipFourth string `json:"skipFourth"`
}

// paymentsYear holds one tax year's amounts.
type paymentsYear struct {
	HSA         payParam[hsaLimits]
	HSAExtra    payParam[taxdata.Rate] // 20% of taxable distributions
	HSATesting  payParam[taxdata.Rate] // 10% of testing-period income
	SafeHarbor  payParam[paySafeHarbor]
	RatePeriods payParam[[]payRatePeriod]
	// DueDates as published; payDueDates works them out from the weekend and
	// holiday rule, and the tests check that the two agree.
	DueDates payParam[payDates]
}

func payRate(num, den int64) taxdata.Rate { return taxdata.NewRate(num, den) }

const (
	payRP2425   = "https://www.irs.gov/pub/irs-drop/rp-24-25.pdf"
	payRP2519   = "https://www.irs.gov/pub/irs-drop/rp-25-19.pdf"
	payRP2624   = "https://www.irs.gov/pub/irs-drop/rp-26-24.pdf"
	payIRC223   = "https://uscode.house.gov/view.xhtml?req=granuleid:USC-prelim-title26-section223"
	payIRC6654  = "https://uscode.house.gov/view.xhtml?req=granuleid:USC-prelim-title26-section6654"
	payIRC6621  = "https://uscode.house.gov/view.xhtml?req=granuleid:USC-prelim-title26-section6621"
	payIRC7503  = "https://uscode.house.gov/view.xhtml?req=granuleid:USC-prelim-title26-section7503"
	payI2210_25 = "https://www.irs.gov/pub/irs-prior/i2210--2025.pdf"
	payF2210_26 = "https://www.irs.gov/pub/irs-dft/f2210--dft.pdf"
	payRates    = "https://www.irs.gov/payments/quarterly-interest-rates"
	payES25     = "https://www.irs.gov/pub/irs-prior/f1040es--2025.pdf"
	payES26     = "https://www.irs.gov/pub/irs-pdf/f1040es.pdf"
	payI8889_25 = "https://www.irs.gov/pub/irs-prior/i8889--2025.pdf"
	payI8889_26 = "https://www.irs.gov/pub/irs-dft/i8889--dft.pdf"
	payF4868_25 = "https://www.irs.gov/pub/irs-prior/f4868--2025.pdf"
	payF4868_26 = "https://www.irs.gov/pub/irs-dft/f4868--dft.pdf"
)

// payHarbor is the rule of IRC 6654, the same every year.
func payHarbor(status taxdata.Status, source, title string) payParam[paySafeHarbor] {
	return payParam[paySafeHarbor]{
		Value: paySafeHarbor{CurrentYear: payRate(9, 10), PriorYear: payRate(1, 1), PriorYearHigh: payRate(11, 10),
			HighAGI: 150000, HighAGIMFS: 75000, Minimum: 1000},
		Status: status, Source: source, Title: title,
	}
}

// payPeriods lays out the four rate periods of a tax year's worksheet: April
// 16 to June 30, July 1 to September 30, October 1 to December 31, and
// January 1 to April 15 of the next year (one period at the first-quarter
// rate, IRC 6621(b)(2)(B)).
func payPeriods(year int, rates [4]taxdata.Rate, statuses [4]taxdata.Status) []payRatePeriod {
	y, n := fmt.Sprint(year), fmt.Sprint(year+1)
	div := func(y int) int64 {
		if payDay(y, time.December, 31).YearDay() == 366 {
			return 366
		}
		return 365
	}
	return []payRatePeriod{
		{From: y + "-04-15", To: y + "-06-30", Rate: rates[0], Divisor: div(year), Status: statuses[0]},
		{From: y + "-06-30", To: y + "-09-30", Rate: rates[1], Divisor: div(year), Status: statuses[1]},
		{From: y + "-09-30", To: y + "-12-31", Rate: rates[2], Divisor: div(year), Status: statuses[2]},
		{From: y + "-12-31", To: n + "-04-15", Rate: rates[3], Divisor: div(year + 1), Status: statuses[3]},
	}
}

var paymentsYears = map[int]*paymentsYear{
	2025: {
		HSA: payParam[hsaLimits]{Value: hsaLimits{SelfOnly: 4300, Family: 8550, CatchUp: 1000}, Status: taxdata.Final,
			Source: payRP2425 + ", sec. 2.01(1); IRC 223(b)(3) for the $1,000 catch-up", Title: "Revenue Procedure 2024-25"},
		HSAExtra: payParam[taxdata.Rate]{Value: payRate(20, 100), Status: taxdata.Final,
			Source: payIRC223 + ", subsection (f)(4); " + payI8889_25 + ", Additional 20% Tax", Title: "Internal Revenue Code section 223"},
		HSATesting: payParam[taxdata.Rate]{Value: payRate(10, 100), Status: taxdata.Final,
			Source: payIRC223 + ", subsection (b)(8)(B); " + payI8889_25 + ", Part III", Title: "Internal Revenue Code section 223"},
		SafeHarbor: payHarbor(taxdata.Final, payI2210_25+", p. 1 Who Must Pay the Underpayment Penalty, p. 3 Line 8", "2025 Instructions for Form 2210"),
		RatePeriods: payParam[[]payRatePeriod]{
			Value: payPeriods(2025, [4]taxdata.Rate{payRate(7, 100), payRate(7, 100), payRate(7, 100), payRate(7, 100)},
				[4]taxdata.Status{taxdata.Final, taxdata.Final, taxdata.Final, taxdata.Final}),
			Status: taxdata.Final, Source: payI2210_25 + ", p. 7, Worksheet for Form 2210, Part III, Section B (7% in all four periods, divided by 365)",
			Title: "2025 Instructions for Form 2210",
		},
		DueDates: payParam[payDates]{
			Value: payDates{Installments: [4]string{"2025-04-15", "2025-06-16", "2025-09-15", "2026-01-15"},
				Return: "2026-04-15", Extended: "2026-10-15", SkipFourth: "2026-02-02"},
			Status: taxdata.Final, Source: payES25 + ", p. 3 Payment Due Dates (June 15, 2025 was a Sunday); " + payF4868_25 + ", p. 2",
			Title: "2025 Form 1040-ES and Form 4868",
		},
	},
	2026: {
		HSA: payParam[hsaLimits]{Value: hsaLimits{SelfOnly: 4400, Family: 8750, CatchUp: 1000}, Status: taxdata.Final,
			Source: payRP2519 + ", sec. 2.01(1); IRC 223(b)(3) for the $1,000 catch-up", Title: "Revenue Procedure 2025-19"},
		HSAExtra: payParam[taxdata.Rate]{Value: payRate(20, 100), Status: taxdata.Final,
			Source: payIRC223 + ", subsection (f)(4); " + payI8889_26 + ", Additional 20% Tax (PDF p. 10)", Title: "Internal Revenue Code section 223"},
		HSATesting: payParam[taxdata.Rate]{Value: payRate(10, 100), Status: taxdata.Final,
			Source: payIRC223 + ", subsection (b)(8)(B); " + payI8889_26 + ", Testing period", Title: "Internal Revenue Code section 223"},
		SafeHarbor: payHarbor(taxdata.Final, payF2210_26+", lines 4-9; "+payES26+", p. 1 General Rule and Special Rules",
			"2026 Form 2210 (IRS draft) and 2026 Form 1040-ES"),
		RatePeriods: payParam[[]payRatePeriod]{
			Value: payPeriods(2026, [4]taxdata.Rate{payRate(6, 100), payRate(7, 100), payRate(7, 100), payRate(8, 100)},
				[4]taxdata.Status{taxdata.Final, taxdata.Final, taxdata.Final, taxdata.Estimate}),
			Status: taxdata.Estimate,
			Source: payRates + " (Revenue Rulings 2026-5, 2026-10 and 2026-15: 6%, 7% and 7%); January 1 to April 15, 2027 takes the first-quarter 2027 rate (" + payIRC6621 + ", subsection (b)(2)(B))",
			Title:  "IRS quarterly interest rates",
			Note:   "January 1 to April 15, 2027 is an estimate: 8%, the October 2026 federal short-term rate (Revenue Ruling 2026-21, 4.67%, 4.56% compounded daily, rounded to 5%) plus 3 points (IRC 6621(a)(2)). The IRS announces the rate in November 2026.",
		},
		DueDates: payParam[payDates]{
			Value: payDates{Installments: [4]string{"2026-04-15", "2026-06-15", "2026-09-15", "2027-01-15"},
				Return: "2027-04-15", Extended: "2027-10-15", SkipFourth: "2027-02-01"},
			Status: taxdata.Final, Source: payES26 + ", p. 5 Payment Due Dates; " + payF4868_26 + ", When To File Form 4868",
			Title: "2026 Form 1040-ES and Form 4868 (IRS draft)",
		},
	},
	2027: {
		HSA: payParam[hsaLimits]{Value: hsaLimits{SelfOnly: 4500, Family: 9000, CatchUp: 1000}, Status: taxdata.Final,
			Source: payRP2624 + ", sec. 3.01(1); IRC 223(b)(3) for the $1,000 catch-up", Title: "Revenue Procedure 2026-24"},
		HSAExtra: payParam[taxdata.Rate]{Value: payRate(20, 100), Status: taxdata.Final,
			Source: payIRC223 + ", subsection (f)(4) (not indexed)", Title: "Internal Revenue Code section 223"},
		HSATesting: payParam[taxdata.Rate]{Value: payRate(10, 100), Status: taxdata.Final,
			Source: payIRC223 + ", subsection (b)(8)(B) (not indexed)", Title: "Internal Revenue Code section 223"},
		SafeHarbor: payHarbor(taxdata.Final, payIRC6654+", subsections (d)(1)(B)-(C) and (e)(1)", "Internal Revenue Code section 6654"),
		RatePeriods: payParam[[]payRatePeriod]{
			Value: payPeriods(2027, [4]taxdata.Rate{payRate(8, 100), payRate(8, 100), payRate(8, 100), payRate(8, 100)},
				[4]taxdata.Status{taxdata.Estimate, taxdata.Estimate, taxdata.Estimate, taxdata.Estimate}),
			Status: taxdata.Estimate,
			Source: payIRC6621 + " (rate periods as in the printed worksheet; 2028 is a leap year, so the last period divides by 366)",
			Title:  "Internal Revenue Code section 6621",
			Note:   "Estimate: the 8% estimated for January to March 2027, carried forward; the IRS sets each quarter's rate a few weeks before it starts.",
		},
		DueDates: payParam[payDates]{
			Value: payDates{Installments: [4]string{"2027-04-15", "2027-06-15", "2027-09-15", "2028-01-18"},
				Return: "2028-04-18", Extended: "2028-10-16", SkipFourth: "2028-01-31"},
			Status: taxdata.Derived,
			Source: payIRC7503 + " (January 15, 2028 is a Saturday and January 17 is Martin Luther King Jr. Day; April 15, 2028 is a Saturday and Emancipation Day is observed Monday, April 17)",
			Title:  "Internal Revenue Code section 7503",
			Note:   "Worked out by the weekend and holiday rule; check them against the 2027 Form 1040-ES and Form 4868 when the IRS posts them.",
		},
	},
}

// paymentsFor returns a year's amounts.
func paymentsFor(year int) (*paymentsYear, error) {
	p, ok := paymentsYears[year]
	if !ok {
		return nil, fmt.Errorf("SerieX Tax has no estimated tax or health savings account amounts for tax year %d", year)
	}
	return p, nil
}

// PaymentsEntries lists a year's amounts of Forms 8889, 2210 and 1040-ES in
// the shape of taxdata.Entry, so the tables-and-sources screen can show them
// with the year's other amounts. It is nil for a year without them.
func PaymentsEntries(year int) []taxdata.Entry {
	p, err := paymentsFor(year)
	if err != nil {
		return nil
	}
	var out []taxdata.Entry
	add := func(path string, value any, status taxdata.Status, source, title, note string) {
		raw, err := json.Marshal(value)
		if err != nil {
			raw = []byte("null")
		}
		out = append(out, taxdata.Entry{Path: path, Status: status, Source: source, Title: title, Note: note, Value: raw})
	}
	add("hsa.limits", p.HSA.Value, p.HSA.Status, p.HSA.Source, p.HSA.Title, p.HSA.Note)
	add("hsa.additionalTaxOnDistributions", p.HSAExtra.Value, p.HSAExtra.Status, p.HSAExtra.Source, p.HSAExtra.Title, p.HSAExtra.Note)
	add("hsa.testingPeriodTax", p.HSATesting.Value, p.HSATesting.Status, p.HSATesting.Source, p.HSATesting.Title, p.HSATesting.Note)
	add("estimatedTax.safeHarbor", p.SafeHarbor.Value, p.SafeHarbor.Status, p.SafeHarbor.Source, p.SafeHarbor.Title, p.SafeHarbor.Note)
	add("estimatedTax.penaltyRatePeriods", p.RatePeriods.Value, p.RatePeriods.Status, p.RatePeriods.Source, p.RatePeriods.Title, p.RatePeriods.Note)
	add("estimatedTax.dueDates", p.DueDates.Value, p.DueDates.Status, p.DueDates.Source, p.DueDates.Title, p.DueDates.Note)
	return out
}

// ---------------------------------------------------------------------------
// Due dates. IRC 7503 moves a date that falls on a Saturday, Sunday or legal
// holiday to the next day that is none of these; a legal holiday includes a
// legal holiday in the District of Columbia.

func payDay(y int, m time.Month, d int) time.Time { return time.Date(y, m, d, 0, 0, 0, 0, time.UTC) }

// payParseDay reads YYYY-MM-DD.
func payParseDay(s string) (time.Time, error) { return time.Parse(time.DateOnly, s) }

// payMustDay reads a built-in date.
func payMustDay(s string) time.Time {
	t, err := payParseDay(s)
	if err != nil {
		panic(fmt.Sprintf("calc: bad built-in date %q", s))
	}
	return t
}

// payNthWeekday is the n-th given weekday of a month (n = -1 for the last).
func payNthWeekday(y int, m time.Month, wd time.Weekday, n int) time.Time {
	if n < 0 {
		t := payDay(y, m+1, 1).AddDate(0, 0, -1)
		for t.Weekday() != wd {
			t = t.AddDate(0, 0, -1)
		}
		return t
	}
	t := payDay(y, m, 1)
	for t.Weekday() != wd {
		t = t.AddDate(0, 0, 1)
	}
	return t.AddDate(0, 0, 7*(n-1))
}

// payObserved moves a holiday that falls on a weekend to the day it is
// observed (Saturday to Friday, Sunday to Monday).
func payObserved(t time.Time) time.Time {
	switch t.Weekday() {
	case time.Saturday:
		return t.AddDate(0, 0, -1)
	case time.Sunday:
		return t.AddDate(0, 0, 1)
	}
	return t
}

// dcHolidays are the legal holidays observed in the District of Columbia in
// a calendar year: the federal holidays of 5 U.S.C. 6103 (with Inauguration
// Day every fourth year) and DC Emancipation Day, April 16.
func dcHolidays(year int) map[time.Time]bool {
	h := map[time.Time]bool{}
	for _, y := range []int{year, year + 1} { // New Year's Day on a Saturday is observed on December 31
		for _, t := range []time.Time{
			payObserved(payDay(y, time.January, 1)),
			payNthWeekday(y, time.January, time.Monday, 3),  // Martin Luther King Jr. Day
			payNthWeekday(y, time.February, time.Monday, 3), // Washington's Birthday
			payObserved(payDay(y, time.April, 16)),          // DC Emancipation Day
			payNthWeekday(y, time.May, time.Monday, -1),     // Memorial Day
			payObserved(payDay(y, time.June, 19)),           // Juneteenth
			payObserved(payDay(y, time.July, 4)),
			payNthWeekday(y, time.September, time.Monday, 1), // Labor Day
			payNthWeekday(y, time.October, time.Monday, 2),   // Columbus Day
			payObserved(payDay(y, time.November, 11)),
			payNthWeekday(y, time.November, time.Thursday, 4), // Thanksgiving
			payObserved(payDay(y, time.December, 25)),
		} {
			if t.Year() == year {
				h[t] = true
			}
		}
		if (y-1965)%4 == 0 { // Inauguration Day, January 20 (Monday the 21st when it is a Sunday)
			t := payDay(y, time.January, 20)
			if t.Weekday() == time.Sunday {
				t = t.AddDate(0, 0, 1)
			}
			if t.Year() == year {
				h[t] = true
			}
		}
	}
	return h
}

// payBusinessDay applies IRC 7503 to a due date.
func payBusinessDay(t time.Time) time.Time {
	hol := dcHolidays(t.Year())
	for t.Weekday() == time.Saturday || t.Weekday() == time.Sunday || hol[t] {
		t = t.AddDate(0, 0, 1)
		if t.Month() == time.January && t.Day() == 1 {
			hol = dcHolidays(t.Year())
		}
	}
	return t
}

// payDueDates works out a tax year's due dates from the rule: the estimated
// tax installments (April 15, June 15, September 15 and January 15 of the
// next year), the return (April 15), the extended return (October 15) and
// the date by which filing and paying in full takes the place of the January
// installment (January 31).
func payDueDates(year int) payDates {
	f := func(t time.Time) string { return payBusinessDay(t).Format(time.DateOnly) }
	return payDates{
		Installments: [4]string{f(payDay(year, 4, 15)), f(payDay(year, 6, 15)), f(payDay(year, 9, 15)), f(payDay(year+1, 1, 15))},
		Return:       f(payDay(year+1, 4, 15)),
		Extended:     f(payDay(year+1, 10, 15)),
		SkipFourth:   f(payDay(year+1, 1, 31)),
	}
}

// payDatesFor returns the published dates of a supported year, or the dates
// worked out by the rule for another year (status "derived"), such as the
// year after the last supported one for next year's vouchers.
func payDatesFor(year int) (payDates, taxdata.Status) {
	if p, ok := paymentsYears[year]; ok {
		return p.DueDates.Value, p.DueDates.Status
	}
	return payDueDates(year), taxdata.Derived
}

// payNominal are the dates printed in the Form 2210 column headings (April
// 15, June 15, September 15 and January 15); a payment made by a due date
// moved past a weekend or holiday counts as made on them.
func payNominal(year int) [4]time.Time {
	return [4]time.Time{payDay(year, 4, 15), payDay(year, 6, 15), payDay(year, 9, 15), payDay(year+1, 1, 15)}
}

// payDays counts the days after a through b (b - a), the way the Form 2210
// worksheet counts them.
func payDays(a, b time.Time) int64 { return int64(b.Sub(a).Hours() / 24) }

package model

import (
	"errors"
	"fmt"
	"time"
)

// Pay frequencies of a pay stub (the same names as SerieX Payroll).
const (
	FreqWeekly      = "weekly"
	FreqBiweekly    = "biweekly"
	FreqSemimonthly = "semimonthly" // the 15th and the last day of each month
	FreqMonthly     = "monthly"
)

// PayStub holds the year-to-date amounts of a person's most recent pay stub,
// from which a W-2 is estimated before the real one arrives.
type PayStub struct {
	PayDate              string `json:"payDate"`
	Frequency            string `json:"frequency"`
	YTDGross             Cents  `json:"ytdGross"`
	YTDFederalTax        Cents  `json:"ytdFederalTax"`
	YTDSocialSecurityTax Cents  `json:"ytdSocialSecurityTax"`
	YTDMedicareTax       Cents  `json:"ytdMedicareTax"`
	YTDRetirement        Cents  `json:"ytdRetirement"`  // before-tax 401(k), 403(b) or 457(b) money
	YTDRoth              Cents  `json:"ytdRoth"`        // Roth 401(k), 403(b) or 457(b) money
	YTDBenefits          Cents  `json:"ytdBenefits"`    // before-tax health, dental, vision, FSA and HSA money (cafeteria plan)
	YTDHSA               Cents  `json:"ytdHsa"`         // the part of YTDBenefits that went to an HSA
	TakeHome             Cents  `json:"takeHome"`       // take-home pay on this stub
	PaychecksSoFar       int    `json:"paychecksSoFar"` // typed by the person; 0 = worked out from the pay date
	PaychecksLeft        int    `json:"paychecksLeft"`  // used only when PaychecksSoFar is typed
}

// PayStubProjection is a W-2 projected to December 31 from a pay stub. Every
// year-to-date amount grows in proportion to the paychecks of the whole year.
// Boxes 3 and 4 grow past the Social Security wage limit of the year, which
// this package does not know: callers cap them with CapSocialSecurity.
type PayStubProjection struct {
	PaychecksSoFar int      `json:"paychecksSoFar"`
	PaychecksLeft  int      `json:"paychecksLeft"`
	NextPayDates   []string `json:"nextPayDates"` // empty when the counts were typed
	PerPaycheck    Cents    `json:"perPaycheck"`  // average gross pay per paycheck so far
	Gross          Cents    `json:"gross"`
	Box1           Cents    `json:"box1"` // gross minus before-tax retirement and benefits
	Box2           Cents    `json:"box2"`
	Box3           Cents    `json:"box3"` // until CapSocialSecurity, before the Social Security wage limit
	Box4           Cents    `json:"box4"` // until CapSocialSecurity, before the Social Security wage limit
	Box5           Cents    `json:"box5"`
	Box6           Cents    `json:"box6"`
	Retirement     Cents    `json:"retirement"` // box 12 code D, E or G
	Roth           Cents    `json:"roth"`       // box 12 code AA, BB or EE
	HSA            Cents    `json:"hsa"`        // box 12 code W
}

// SocialSecurityRate is the employee's Social Security tax rate in basis
// points (6.2%, IRC 3101(a)); it is the same every year.
const SocialSecurityRate = 620

// CapSocialSecurity limits box 3 to the year's Social Security wage base
// (for example $184,500 for 2026, from the tax tables) and box 4 to the tax
// on it. Each employer withholds up to the limit, so each W-2 is capped on
// its own.
func (p *PayStubProjection) CapSocialSecurity(wageBase Cents) {
	if wageBase <= 0 || wageBase > maxCents {
		return
	}
	p.Box3 = min(p.Box3, wageBase)
	p.Box4 = min(p.Box4, scaleCents(wageBase, SocialSecurityRate, 10000))
}

const dateLayout = "2006-01-02"

// maxPaychecks bounds typed paycheck counts (a weekly payroll has 53 at most).
const maxPaychecks = 60

// ProjectPayStub projects a W-2 for the tax year from a pay stub. The pay
// date must be in that year. For weekly and every-two-weeks pay the
// paychecks are counted on the calendar from the pay date; twice a month
// means the 15th and the last day of each month; monthly pay falls on the
// pay date's day of each month. Typed counts (PaychecksSoFar) win. Amounts
// must be from zero to the validator's largest amount, so nothing overflows.
func ProjectPayStub(year int, s PayStub) (*PayStubProjection, error) {
	pay, err := time.Parse(dateLayout, s.PayDate)
	if err != nil {
		return nil, errors.New("Enter the pay date shown on the pay stub (YYYY-MM-DD).")
	}
	if pay.Year() != year {
		return nil, fmt.Errorf("The pay stub must be from %d to estimate the %d W-2.", year, year)
	}
	for _, v := range []Cents{s.YTDGross, s.YTDFederalTax, s.YTDSocialSecurityTax, s.YTDMedicareTax,
		s.YTDRetirement, s.YTDRoth, s.YTDBenefits, s.YTDHSA, s.TakeHome} {
		if v < 0 || v > maxCents {
			return nil, errors.New("The pay stub amounts must be zero or more, and not impossibly large.")
		}
	}
	if s.PaychecksSoFar < 0 || s.PaychecksSoFar > maxPaychecks || s.PaychecksLeft < 0 || s.PaychecksLeft > maxPaychecks {
		return nil, fmt.Errorf("The numbers of paychecks must be from 0 to %d.", maxPaychecks)
	}
	soFar, next, err := payCalendar(pay, s.Frequency)
	if err != nil {
		return nil, err
	}
	left := len(next)
	p := &PayStubProjection{NextPayDates: []string{}}
	if s.PaychecksSoFar > 0 {
		soFar, left = s.PaychecksSoFar, s.PaychecksLeft
	} else {
		for _, d := range next {
			p.NextPayDates = append(p.NextPayDates, d.Format(dateLayout))
		}
	}
	total := soFar + left
	grow := func(v Cents) Cents { return scaleCents(v, total, soFar) }

	p.PaychecksSoFar, p.PaychecksLeft = soFar, left
	p.PerPaycheck = scaleCents(s.YTDGross, 1, soFar)
	p.Gross = grow(s.YTDGross)
	p.Retirement = grow(s.YTDRetirement)
	p.Roth = grow(s.YTDRoth)
	p.HSA = grow(s.YTDHSA)
	benefits := grow(s.YTDBenefits)
	p.Box1 = max(p.Gross-p.Retirement-benefits, 0)
	p.Box3 = max(p.Gross-benefits, 0)
	p.Box5 = p.Box3
	p.Box2 = grow(s.YTDFederalTax)
	p.Box4 = grow(s.YTDSocialSecurityTax)
	p.Box6 = grow(s.YTDMedicareTax)
	return p, nil
}

// payCalendar counts the paychecks from January 1 through the pay date and
// lists the pay dates left in the year.
func payCalendar(pay time.Time, freq string) (int, []time.Time, error) {
	year := pay.Year()
	var next []time.Time
	switch freq {
	case FreqWeekly, FreqBiweekly:
		step := 7
		if freq == FreqBiweekly {
			step = 14
		}
		first := pay
		for first.AddDate(0, 0, -step).Year() == year {
			first = first.AddDate(0, 0, -step)
		}
		soFar := int(pay.Sub(first).Hours()/24)/step + 1
		for d := pay.AddDate(0, 0, step); d.Year() == year; d = d.AddDate(0, 0, step) {
			next = append(next, d)
		}
		return soFar, next, nil
	case FreqSemimonthly:
		soFar := 2*(int(pay.Month())-1) + 1
		if pay.Day() > 15 {
			soFar++
		}
		for m := pay.Month(); m <= time.December; m++ {
			for _, d := range []time.Time{
				time.Date(year, m, 15, 0, 0, 0, 0, time.UTC),
				time.Date(year, m+1, 0, 0, 0, 0, 0, time.UTC), // last day of month m
			} {
				if d.After(pay) && !sameHalf(d, pay) {
					next = append(next, d)
				}
			}
		}
		return soFar, next, nil
	case FreqMonthly:
		for m := pay.Month() + 1; m <= time.December; m++ {
			day := min(pay.Day(), time.Date(year, m+1, 0, 0, 0, 0, 0, time.UTC).Day())
			next = append(next, time.Date(year, m, day, 0, 0, 0, 0, time.UTC))
		}
		return int(pay.Month()), next, nil
	}
	return 0, nil, errors.New("Choose how often you are paid: every week, every 2 weeks, twice a month or every month.")
}

// sameHalf reports whether two dates fall in the same half of the same month
// (days 1-15 or 16 to the end), for pay twice a month.
func sameHalf(a, b time.Time) bool {
	return a.Month() == b.Month() && (a.Day() <= 15) == (b.Day() <= 15)
}

// scaleCents returns v * num / den rounded to the nearest cent, halves away
// from zero.
func scaleCents(v Cents, num, den int) Cents {
	if den <= 0 {
		return v
	}
	n, d := int64(v)*int64(num), int64(den)
	if n >= 0 {
		return Cents((2*n + d) / (2 * d))
	}
	return -Cents((-2*n + d) / (2 * d))
}

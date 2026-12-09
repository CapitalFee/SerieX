package calc

import (
	"fmt"
	"time"
)

// Required minimum distributions from traditional IRAs (Pub. 590-B (2025),
// chapter 1 and Appendix B; Treas. Reg. 1.401(a)(9)-2 and -9). Roth IRAs have
// none while the owner is alive (IRC 408A(c)(4)). Inherited IRAs and the
// joint table for a spouse more than 10 years younger are not covered.

// uniformLifetime is the Uniform Lifetime Table (Pub. 590-B (2025) Appendix B
// Table III; Treas. Reg. 1.401(a)(9)-9(c)) in tenths: age 75 divides by 24.6.
// 120 stands for 120 and older.
var uniformLifetime = map[int]int64{
	72: 274, 73: 265, 74: 255, 75: 246, 76: 237, 77: 229, 78: 220, 79: 211, 80: 202,
	81: 194, 82: 185, 83: 177, 84: 168, 85: 160, 86: 152, 87: 144, 88: 137, 89: 129,
	90: 122, 91: 115, 92: 108, 93: 101, 94: 95, 95: 89, 96: 84, 97: 78, 98: 73,
	99: 68, 100: 64, 101: 60, 102: 56, 103: 52, 104: 49, 105: 46, 106: 43,
	107: 41, 108: 39, 109: 37, 110: 35, 111: 34, 112: 33, 113: 31, 114: 30,
	115: 29, 116: 28, 117: 27, 118: 25, 119: 23, 120: 20,
}

// RMDStart is the first year a person born on birthDate must take a required
// distribution: the year they reach the applicable age (70 1/2 for those born
// before July 1, 1949; 72 for July 1, 1949 to 1950; 73 for 1951 to 1959, with
// 1959 following the proposed regulation; 75 from 1960). The first one may
// wait until April 1 of the next year; later ones are due by December 31.
func RMDStart(birthDate string) (int, error) {
	b, err := time.Parse(time.DateOnly, birthDate)
	if err != nil {
		return 0, fmt.Errorf("invalid birth date %q", birthDate)
	}
	switch {
	case b.Before(time.Date(1949, 7, 1, 0, 0, 0, 0, time.UTC)):
		// 70 1/2: the year of the date six months after the 70th birthday.
		return b.AddDate(70, 6, 0).Year(), nil
	case b.Year() <= 1950:
		return b.Year() + 72, nil
	case b.Year() <= 1959:
		return b.Year() + 73, nil
	}
	return b.Year() + 75, nil
}

// RMD is a required minimum distribution for one year.
type RMD struct {
	Year     int   `json:"year"`
	Age      int   `json:"age"`      // age reached in the year
	Divisor  int64 `json:"divisor"`  // Uniform Lifetime Table divisor, in tenths
	Balance  int64 `json:"balance"`  // traditional IRA balance on Dec 31 of the year before, cents
	Required int64 `json:"required"` // cents
	// FirstYear: the year the person reaches the applicable age; this
	// distribution may wait until April 1 of the next year.
	FirstYear bool `json:"firstYear"`
}

// RequiredDistribution figures the required minimum distribution from
// traditional IRAs for a year: the balance on December 31 of the year before
// divided by the Uniform Lifetime Table divisor for the age reached in the
// year (Pub. 590-B (2025), chapter 1, "Figuring the Owner's Required Minimum
// Distribution"). ok is false before the first required year.
func RequiredDistribution(year int, birthDate string, priorYearEndCents int64) (rmd RMD, ok bool, err error) {
	start, err := RMDStart(birthDate)
	if err != nil {
		return RMD{}, false, err
	}
	if year < start {
		return RMD{}, false, nil
	}
	b, _ := time.Parse(time.DateOnly, birthDate)
	age := year - b.Year()
	key := age
	if key > 120 {
		key = 120
	}
	div, found := uniformLifetime[key]
	if !found {
		// Only people born before July 1, 1949 can reach their first year
		// below 72; by 2025 they are 76 or older.
		return RMD{}, false, fmt.Errorf("no Uniform Lifetime Table divisor for age %d", age)
	}
	req := int64(0)
	if priorYearEndCents > 0 {
		req = (priorYearEndCents*10 + div/2) / div
	}
	return RMD{Year: year, Age: age, Divisor: div, Balance: priorYearEndCents, Required: req, FirstYear: year == start}, true, nil
}

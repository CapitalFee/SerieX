package calc

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"seriextax/internal/taxdata"
)

// The due dates worked out by the weekend and holiday rule (IRC 7503) match
// the published ones: 2025 Form 1040-ES p. 3 (June 15, 2025 was a Sunday),
// 2026 Form 1040-ES p. 5, the Forms 4868, and the 2027 dates of the filing
// research; plus known moves of other years.
func TestPaymentDueDatesRule(t *testing.T) {
	for _, year := range []int{2025, 2026, 2027} {
		p, err := paymentsFor(year)
		if err != nil {
			t.Fatal(err)
		}
		if got := payDueDates(year); got != p.DueDates.Value {
			t.Errorf("%d: rule gives %+v, published %+v", year, got, p.DueDates.Value)
		}
	}
	// April 16, 2022 (Emancipation Day) was a Saturday, observed Friday the
	// 15th, so 2021 returns were due Monday, April 18, 2022.
	if got := payDueDates(2021).Return; got != "2022-04-18" {
		t.Errorf("2021 return due %s, want 2022-04-18", got)
	}
	// 2028: January 15, 2029 is Martin Luther King Jr. Day (third Monday),
	// so the fourth installment is due Tuesday the 16th; April 15, 2028 is a
	// Saturday and Emancipation Day is observed Monday the 17th; April 16,
	// 2029 (a Monday) is Emancipation Day, so 2028 returns are due the 17th.
	d := payDueDates(2028)
	if d.Installments != [4]string{"2028-04-18", "2028-06-15", "2028-09-15", "2029-01-16"} || d.Return != "2029-04-17" {
		t.Errorf("2028 dates %+v", d)
	}
	if _, st := payDatesFor(2028); st != taxdata.Derived {
		t.Errorf("2028 status %s", st)
	}
	// Holidays observed on a weekday: July 4, 2026 is a Saturday (observed
	// Friday the 3rd); New Year's Day 2022 was a Saturday (observed Friday,
	// December 31, 2021).
	if !dcHolidays(2026)[payDay(2026, time.July, 3)] || dcHolidays(2026)[payDay(2026, time.July, 4)] {
		t.Error("July 4, 2026 observance")
	}
	if !dcHolidays(2021)[payDay(2021, time.December, 31)] {
		t.Error("New Year's Day 2022 observed on December 31, 2021")
	}
	if got := payBusinessDay(payDay(2029, time.January, 20)); !got.Equal(payDay(2029, time.January, 22)) {
		t.Errorf("Saturday Inauguration Day 2029 moves to %s", got.Format(time.DateOnly))
	}
	if payDays(payDay(2025, 4, 15), payDay(2025, 6, 15)) != 61 || payDays(payDay(2026, 1, 15), payDay(2026, 4, 15)) != 90 {
		t.Error("day counts")
	}
}

// The amounts match the research (deductions and othertaxes final files)
// and every value cites a source; the rate periods follow the printed
// worksheet.
func TestPaymentsAmounts(t *testing.T) {
	want := map[int]hsaLimits{2025: {4300, 8550, 1000}, 2026: {4400, 8750, 1000}, 2027: {4500, 9000, 1000}}
	rates := map[int][4]string{2025: {"0.07", "0.07", "0.07", "0.07"}, 2026: {"0.06", "0.07", "0.07", "0.08"}, 2027: {"0.08", "0.08", "0.08", "0.08"}}
	for year, lim := range want {
		p, err := paymentsFor(year)
		if err != nil {
			t.Fatal(err)
		}
		if p.HSA.Value != lim {
			t.Errorf("%d HSA %+v", year, p.HSA.Value)
		}
		if p.HSAExtra.Value.String() != "0.2" || p.HSATesting.Value.String() != "0.1" {
			t.Errorf("%d HSA rates", year)
		}
		sh := p.SafeHarbor.Value
		if sh.CurrentYear.String() != "0.9" || sh.PriorYear.String() != "1" || sh.PriorYearHigh.String() != "1.1" || sh.HighAGI != 150000 || sh.HighAGIMFS != 75000 || sh.Minimum != 1000 {
			t.Errorf("%d safe harbor %+v", year, sh)
		}
		rp := p.RatePeriods.Value
		if len(rp) != 4 {
			t.Fatalf("%d: %d rate periods", year, len(rp))
		}
		for i, x := range rp {
			if x.Rate.String() != rates[year][i] {
				t.Errorf("%d period %d rate %s", year, i, x.Rate)
			}
			if i > 0 && x.From != rp[i-1].To {
				t.Errorf("%d periods not contiguous", year)
			}
		}
		if rp[0].From != payDay(year, 4, 15).Format(time.DateOnly) || rp[3].To != payDay(year+1, 4, 15).Format(time.DateOnly) {
			t.Errorf("%d periods %+v", year, rp)
		}
		div := int64(365)
		if year+1 == 2028 {
			div = 366
		}
		if rp[3].Divisor != div || rp[0].Divisor != 365 {
			t.Errorf("%d divisors %d %d", year, rp[0].Divisor, rp[3].Divisor)
		}
		entries := PaymentsEntries(year)
		if len(entries) != 6 {
			t.Fatalf("%d: %d entries", year, len(entries))
		}
		for _, e := range entries {
			if !strings.HasPrefix(e.Source, "https://") || e.Title == "" || e.Status == "" || !json.Valid(e.Value) {
				t.Errorf("%d %s: incomplete entry %+v", year, e.Path, e)
			}
			if e.Status == taxdata.Estimate && e.Note == "" {
				t.Errorf("%d %s: an estimate must say how it was made", year, e.Path)
			}
		}
	}
	// 2026 January to April 2027 is an estimate; the first three periods are
	// published.
	p, _ := paymentsFor(2026)
	if p.RatePeriods.Value[2].Status != taxdata.Final || p.RatePeriods.Value[3].Status != taxdata.Estimate {
		t.Error("2026 rate period statuses")
	}
	if PaymentsEntries(2024) != nil {
		t.Error("2024 has no amounts")
	}
}

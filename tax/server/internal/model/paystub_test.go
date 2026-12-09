package model

import (
	"reflect"
	"testing"
)

// The pay stub of the final screen design (section 3.4, "Estimate this W-2
// from a pay stub"): paid every 2 weeks, stub dated Friday October 23, 2026,
// year-to-date gross $137,076.92, federal tax $20,561.54, 401(k) $8,461.54,
// take-home $4,004.00. The design shows "Paychecks left in 2026: 4 (Nov 6 to
// Dec 18)" and "Projected W-2: box 1 ≈ 152,000 · box 2 ≈ 24,300 · box 3 ≈
// 162,000 · code D ≈ 10,000".
func TestProjectPayStubFinalDesignExample(t *testing.T) {
	p, err := ProjectPayStub(2026, PayStub{
		PayDate: "2026-10-23", Frequency: FreqBiweekly,
		YTDGross: 13707692, YTDFederalTax: 2056154, YTDRetirement: 846154, TakeHome: 400400,
	})
	if err != nil {
		t.Fatal(err)
	}
	// 22 paychecks so far (January 2 to October 23), 4 left.
	// gross: 13,707,692 x 26 / 22 = 16,199,999.6 -> 16,200,000 ($162,000.00)
	// 401(k): 846,154 x 26 / 22 = 1,000,000.18 -> 1,000,000 ($10,000.00)
	// federal: 2,056,154 x 26 / 22 = 2,430,000.18 -> 2,430,000 ($24,300.00)
	// box 1: 16,200,000 - 1,000,000 = 15,200,000 ($152,000.00)
	// boxes 3 and 5: 16,200,000 ($162,000.00): 401(k) money is taxed for them
	// per paycheck: 13,707,692 / 22 = 623,076.9 -> 623,077
	want := PayStubProjection{PaychecksSoFar: 22, PaychecksLeft: 4,
		NextPayDates: []string{"2026-11-06", "2026-11-20", "2026-12-04", "2026-12-18"}, PerPaycheck: 623077,
		Gross: 16200000, Box1: 15200000, Box2: 2430000, Box3: 16200000, Box5: 16200000, Retirement: 1000000}
	if !reflect.DeepEqual(*p, want) {
		t.Fatalf("projection = %+v\nwant         %+v", *p, want)
	}
}

// The pay stub of proposal A (section 6.2), kept because its gross has odd
// cents: year-to-date gross $117,107.76, federal tax $16,753.85, 401(k)
// $8,461.54, projected to "box 1 ≈ 128,400 · box 2 ≈ 19,800 · code D ≈
// 10,000".
func TestProjectPayStubDesignExample(t *testing.T) {
	p, err := ProjectPayStub(2026, PayStub{
		PayDate: "2026-10-23", Frequency: FreqBiweekly,
		YTDGross: 11710776, YTDFederalTax: 1675385, YTDRetirement: 846154, TakeHome: 398000,
	})
	if err != nil {
		t.Fatal(err)
	}
	// Fridays every 14 days back from October 23 reach January 2 (day 2 of
	// the year): (296 - 2) / 14 + 1 = 22 paychecks so far.
	if p.PaychecksSoFar != 22 || p.PaychecksLeft != 4 {
		t.Fatalf("paychecks so far/left = %d/%d, want 22/4", p.PaychecksSoFar, p.PaychecksLeft)
	}
	if want := []string{"2026-11-06", "2026-11-20", "2026-12-04", "2026-12-18"}; !reflect.DeepEqual(p.NextPayDates, want) {
		t.Fatalf("next pay dates = %v, want %v", p.NextPayDates, want)
	}
	// gross: 11,710,776 x 26 / 22 = 13,840,008 exactly ($138,400.08)
	// 401(k): 846,154 x 26 / 22 = 1,000,000.18 -> 1,000,000 ($10,000.00)
	// federal: 1,675,385 x 26 / 22 = 1,980,000.45 -> 1,980,000 ($19,800.00)
	// box 1: 13,840,008 - 1,000,000 = 12,840,008 ($128,400.08, "about 128,400")
	// per paycheck: 11,710,776 / 22 = 532,308 ($5,323.08)
	want := PayStubProjection{PaychecksSoFar: 22, PaychecksLeft: 4, NextPayDates: p.NextPayDates, PerPaycheck: 532308,
		Gross: 13840008, Box1: 12840008, Box2: 1980000, Box3: 13840008, Box5: 13840008, Retirement: 1000000}
	if !reflect.DeepEqual(*p, want) {
		t.Fatalf("projection = %+v\nwant         %+v", *p, want)
	}
}

func TestProjectPayStubCalendars(t *testing.T) {
	cases := []struct {
		name        string
		year        int
		date, freq  string
		soFar, left int
		first, last string // first and last pay dates left
	}{
		// 2026-01-02 is a Friday: Fridays run to December 25 (day 359), so 52 a year
		{"weekly, second paycheck", 2026, "2026-01-09", FreqWeekly, 2, 50, "2026-01-16", "2026-12-25"},
		// 2027-01-01 is a Friday: every 2 weeks from day 1 to day 365 makes 27 paychecks
		{"every 2 weeks, a 27-paycheck year", 2027, "2027-01-15", FreqBiweekly, 2, 25, "2027-01-29", "2027-12-31"},
		{"every 2 weeks, last paycheck", 2026, "2026-12-18", FreqBiweekly, 26, 0, "", ""},
		// twice a month: the 15th and the last day
		{"twice a month, on the 15th", 2026, "2026-10-15", FreqSemimonthly, 19, 5, "2026-10-31", "2026-12-31"},
		{"twice a month, paid a day early", 2026, "2026-10-14", FreqSemimonthly, 19, 5, "2026-10-31", "2026-12-31"},
		{"twice a month, end of month paid early", 2026, "2026-10-30", FreqSemimonthly, 20, 4, "2026-11-15", "2026-12-31"},
		{"monthly", 2026, "2026-10-23", FreqMonthly, 10, 2, "2026-11-23", "2026-12-23"},
		// January 31 monthly: later months end earlier (February 28, April 30...)
		{"monthly, end of January", 2026, "2026-01-31", FreqMonthly, 1, 11, "2026-02-28", "2026-12-31"},
	}
	for _, c := range cases {
		p, err := ProjectPayStub(c.year, PayStub{PayDate: c.date, Frequency: c.freq, YTDGross: 100000})
		if err != nil {
			t.Errorf("%s: %v", c.name, err)
			continue
		}
		if p.PaychecksSoFar != c.soFar || p.PaychecksLeft != c.left {
			t.Errorf("%s: so far/left = %d/%d, want %d/%d", c.name, p.PaychecksSoFar, p.PaychecksLeft, c.soFar, c.left)
		}
		if len(p.NextPayDates) != c.left {
			t.Errorf("%s: %d dates for %d paychecks left", c.name, len(p.NextPayDates), c.left)
		}
		if c.left > 0 && (p.NextPayDates[0] != c.first || p.NextPayDates[len(p.NextPayDates)-1] != c.last) {
			t.Errorf("%s: dates %v, want %s to %s", c.name, p.NextPayDates, c.first, c.last)
		}
	}
	// monthly from January 31: February 28 and April 30, not March 3 or May 1
	p, _ := ProjectPayStub(2026, PayStub{PayDate: "2026-01-31", Frequency: FreqMonthly})
	if p.NextPayDates[0] != "2026-02-28" || p.NextPayDates[2] != "2026-04-30" {
		t.Errorf("monthly dates = %v", p.NextPayDates)
	}
}

func TestProjectPayStubAmounts(t *testing.T) {
	// typed counts: 10 so far, 10 left, so every amount doubles.
	// gross 200,000; before-tax benefits 20,000; 401(k) 10,000; HSA 4,000
	// box 1 = 200,000 - 10,000 - 20,000 = 170,000
	// boxes 3 and 5 = 200,000 - 20,000 = 180,000 (401(k) money is taxed for Social Security and Medicare)
	p, err := ProjectPayStub(2026, PayStub{PayDate: "2026-06-30", Frequency: FreqSemimonthly,
		YTDGross: 100000, YTDBenefits: 10000, YTDRetirement: 5000, YTDHSA: 2000, YTDRoth: 3000,
		YTDFederalTax: 9000, YTDSocialSecurityTax: 5580, YTDMedicareTax: 1305,
		PaychecksSoFar: 10, PaychecksLeft: 10})
	if err != nil {
		t.Fatal(err)
	}
	want := PayStubProjection{PaychecksSoFar: 10, PaychecksLeft: 10, NextPayDates: []string{}, PerPaycheck: 10000,
		Gross: 200000, Box1: 170000, Box2: 18000, Box3: 180000, Box4: 11160, Box5: 180000, Box6: 2610,
		Retirement: 10000, Roth: 6000, HSA: 4000}
	if !reflect.DeepEqual(*p, want) {
		t.Fatalf("projection = %+v\nwant         %+v", *p, want)
	}
	// the last paycheck of the year, typed: nothing is added
	p, _ = ProjectPayStub(2026, PayStub{PayDate: "2026-12-31", Frequency: FreqMonthly, YTDGross: 1200000, PaychecksSoFar: 12})
	if p.Gross != 1200000 || p.PaychecksLeft != 0 {
		t.Fatalf("last paycheck: %+v", p)
	}
}

func TestProjectPayStubErrors(t *testing.T) {
	cases := map[string]PayStub{
		"stub from another year":  {PayDate: "2025-10-23", Frequency: FreqBiweekly},
		"no date":                 {Frequency: FreqBiweekly},
		"impossible date":         {PayDate: "2026-02-30", Frequency: FreqBiweekly},
		"unknown frequency":       {PayDate: "2026-10-23", Frequency: "daily"},
		"negative paychecks left": {PayDate: "2026-10-23", Frequency: FreqBiweekly, PaychecksSoFar: 5, PaychecksLeft: -1},
		"negative gross":          {PayDate: "2026-10-23", Frequency: FreqBiweekly, YTDGross: -1},
		// $10 quadrillion, which the validator refuses too: it used to overflow
		"impossibly large gross": {PayDate: "2026-10-23", Frequency: FreqBiweekly, YTDGross: 1_000_000_000_000_000_000},
		"impossibly large tax":   {PayDate: "2026-10-23", Frequency: FreqBiweekly, YTDSocialSecurityTax: maxCents + 1},
		"too many paychecks":     {PayDate: "2026-10-23", Frequency: FreqBiweekly, PaychecksSoFar: 61},
		"negative paychecks":     {PayDate: "2026-10-23", Frequency: FreqBiweekly, PaychecksSoFar: -2},
	}
	for name, s := range cases {
		if _, err := ProjectPayStub(2026, s); err == nil {
			t.Errorf("%s: no error", name)
		}
	}
	// the largest amounts the validator allows project without overflowing
	p, err := ProjectPayStub(2026, PayStub{PayDate: "2026-01-02", Frequency: FreqWeekly, YTDGross: maxCents})
	if err != nil || p.Gross <= 0 || p.Gross != scaleCents(maxCents, 52, 1) {
		t.Fatalf("largest stub: %+v, %v", p, err)
	}
}

// Boxes 3 and 4 stop at the Social Security wage limit. The probe of the
// review: by October 23, 2026 the year-to-date gross is $250,000 and the
// Social Security tax $11,439.00, the most for 2026 (6.2% of the $184,500
// wage base). Projected without the cap, box 4 would be $13,518.82.
func TestCapSocialSecurity(t *testing.T) {
	p, err := ProjectPayStub(2026, PayStub{PayDate: "2026-10-23", Frequency: FreqBiweekly,
		YTDGross: 25000000, YTDSocialSecurityTax: 1143900, YTDMedicareTax: 362500})
	if err != nil {
		t.Fatal(err)
	}
	// 1,143,900 x 26 / 22 = 1,351,881.8 -> 1,351,882
	if p.Box4 != 1351882 || p.Box3 != 29545455 {
		t.Fatalf("before the cap: box 3 = %d, box 4 = %d", p.Box3, p.Box4)
	}
	p.CapSocialSecurity(18450000)
	// box 3: $184,500; box 4: 18,450,000 x 6.2% = 1,143,900 ($11,439.00)
	if p.Box3 != 18450000 || p.Box4 != 1143900 {
		t.Fatalf("after the cap: box 3 = %d, box 4 = %d", p.Box3, p.Box4)
	}
	// Medicare has no wage limit: boxes 5 and 6 keep growing
	if p.Box5 != 29545455 || p.Box6 != 428409 {
		t.Fatalf("Medicare boxes changed: box 5 = %d, box 6 = %d", p.Box5, p.Box6)
	}
	// below the limit nothing changes; no wage base leaves the boxes alone
	q := PayStubProjection{Box3: 9000000, Box4: 558000}
	q.CapSocialSecurity(18450000)
	q.CapSocialSecurity(0)
	if q.Box3 != 9000000 || q.Box4 != 558000 {
		t.Fatalf("below the limit: %+v", q)
	}
}

func TestScaleCentsRoundsHalvesAwayFromZero(t *testing.T) {
	cases := []struct {
		v        Cents
		num, den int
		want     Cents
	}{
		{5, 1, 2, 3}, {-5, 1, 2, -3}, {4, 1, 3, 1}, {5, 1, 3, 2}, {-5, 1, 3, -2}, {7, 0, 3, 0}, {7, 3, 0, 7},
		{846154, 26, 22, 1000000}, {1675385, 26, 22, 1980000},
	}
	for _, c := range cases {
		if got := scaleCents(c.v, c.num, c.den); got != c.want {
			t.Errorf("scaleCents(%d, %d, %d) = %d, want %d", c.v, c.num, c.den, got, c.want)
		}
	}
}

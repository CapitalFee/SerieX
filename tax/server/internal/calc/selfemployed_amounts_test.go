package calc

import (
	"encoding/json"
	"strings"
	"testing"

	"seriextax/internal/taxdata"
)

// Every self-employment amount has a known source, a status and, for an
// estimate, how it was made; 2025 and 2026 have no estimates; the listing
// for the tax tables screen covers every amount of every year.
func TestSelfEmploymentAmounts(t *testing.T) {
	for _, y := range []int{2025, 2026, 2027} {
		a, err := seAmountsFor(y)
		if err != nil {
			t.Fatal(err)
		}
		n := 0
		err = walkSEAmounts(a, func(name string, m taxdata.Meta, v any) error {
			n++
			if _, ok := seSource(m.Doc); !ok {
				t.Errorf("%d %s: unknown source %q", y, name, m.Doc)
			}
			switch m.Status {
			case taxdata.Final, taxdata.Draft, taxdata.Derived:
				if m.Note != "" {
					t.Errorf("%d %s: a note without an estimate", y, name)
				}
			case taxdata.Estimate:
				if y != 2027 || strings.TrimSpace(m.Note) == "" {
					t.Errorf("%d %s: estimate without a note, or outside 2027", y, name)
				}
			default:
				t.Errorf("%d %s: status %q", y, name, m.Status)
			}
			if strings.TrimSpace(m.At) == "" {
				t.Errorf("%d %s: the page or section is missing", y, name)
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
		entries, err := SelfEmploymentAmounts(y)
		if err != nil {
			t.Fatal(err)
		}
		if len(entries) != n || n < 25 {
			t.Errorf("%d: %d entries for %d amounts", y, len(entries), n)
		}
		for _, e := range entries {
			if !strings.HasPrefix(e.Path, "selfEmployment.") || !strings.HasPrefix(e.Source, "https://") || e.Title == "" || !json.Valid(e.Value) {
				t.Errorf("%d: bad entry %+v", y, e)
			}
		}
		// Mileage periods cover the year without gaps.
		ps := a.MileageRates.Value
		if ps[0].From != seYear(y)+"-01-01" || ps[len(ps)-1].To != seYear(y)+"-12-31" {
			t.Errorf("%d: mileage periods %+v", y, ps)
		}
	}
	for _, sd := range seSources {
		if sd.Title == "" || !strings.HasPrefix(sd.URL, "https://www.irs.gov/") {
			t.Errorf("bad source %+v", sd)
		}
	}
	if _, err := SelfEmploymentAmounts(2024); err == nil {
		t.Error("2024 should be refused")
	}

	// Spot checks against the reconciled research (deductions, othertaxes
	// and planning .final.json).
	a25, _ := seAmountsFor(2025)
	a26, _ := seAmountsFor(2026)
	a27, _ := seAmountsFor(2027)
	checks := []struct {
		name      string
		got, want int64
	}{
		{"2025 QBI threshold single", usd(a25.QBIThreshold.Value.Single), 197300},
		{"2025 QBI threshold mfj", usd(a25.QBIThreshold.Value.MFJ), 394600},
		{"2026 QBI threshold mfs", usd(a26.QBIThreshold.Value.MFS), 201775},
		{"2026 QBI phase-in mfj", usd(a26.QBIPhaseIn.Value.MFJ), 150000},
		{"2025 QBI phase-in single", usd(a25.QBIPhaseIn.Value.Single), 50000},
		{"2027 QBI threshold mfj", usd(a27.QBIThreshold.Value.MFJ), 416600},
		{"2026 minimum deduction", usd(a26.QBIMinDeduction.Value), 400},
		{"2026 minimum active QBI", usd(a26.QBIMinActiveQBI.Value), 1000},
		{"2025 minimum deduction", usd(a25.QBIMinDeduction.Value), 0},
		{"2026 annual additions", usd(a26.AnnualAdditions.Value), 72000},
		{"2026 compensation limit", usd(a26.CompensationLimit.Value), 360000},
		{"2025 deferral limit", usd(a25.DeferralLimit.Value), 23500},
		{"2026 catch-up", usd(a26.CatchUp.Value), 8000},
		{"2026 catch-up 60-63", usd(a26.CatchUp60to63.Value), 11250},
		{"2026 SIMPLE deferral", usd(a26.SimpleDeferral.Value), 17000},
		{"2025 SIMPLE deferral, 25 or fewer employees", usd(a25.SimpleDeferralSmallEmployer.Value), 17600},
		{"2026 SIMPLE deferral, 25 or fewer employees", usd(a26.SimpleDeferralSmallEmployer.Value), 18100},
		{"2027 SIMPLE deferral, 25 or fewer employees", usd(a27.SimpleDeferralSmallEmployer.Value), 19100},
		{"2025 SIMPLE catch-up, 25 or fewer employees", usd(a25.SimpleCatchUpSmallEmployer.Value), 3850},
		{"2026 SIMPLE catch-up, 25 or fewer employees", usd(a26.SimpleCatchUpSmallEmployer.Value), 3850},
		{"2026 SIMPLE catch-up", usd(a26.SimpleCatchUp.Value), 4000},
		{"2025 SIMPLE catch-up 60-63", usd(a25.SimpleCatchUp6063.Value), 5250},
		{"2027 deferral limit", usd(a27.DeferralLimit.Value), 25500},
		{"church minimum (cents)", int64(a26.ChurchMinimum.Value), 10828},
		{"home office rate", usd(a26.HomeOfficeRate.Value), 5},
		{"home office area", int64(a26.HomeOfficeArea.Value), 300},
	}
	for _, c := range checks {
		if c.got != c.want {
			t.Errorf("%s = %d, want %d", c.name, c.got, c.want)
		}
	}
	if r := a26.MileageRates.Value; len(r) != 2 || r[0].Rate.String() != "0.725" || r[1].Rate.String() != "0.76" || r[1].From != "2026-07-01" {
		t.Errorf("2026 mileage %+v", r)
	}
	if r := a25.MileageRates.Value; len(r) != 1 || r[0].Rate.String() != "0.7" {
		t.Errorf("2025 mileage %+v", r)
	}
	if a27.MileageRates.Status != taxdata.Estimate || a27.QBIThreshold.Status != taxdata.Estimate || a27.QBIPhaseIn.Status != taxdata.Final ||
		a27.SimpleDeferralSmallEmployer.Status != taxdata.Estimate || a27.SimpleCatchUpSmallEmployer.Status != taxdata.Estimate {
		t.Error("2027 statuses")
	}
	if a25.SimpleDeferralSmallEmployer.Status != taxdata.Final || a26.SimpleCatchUpSmallEmployer.Status != taxdata.Final || a26.SimpleDeferralSmallEmployer.Doc != "n-25-67" {
		t.Error("2025 and 2026 SIMPLE limits for 25 or fewer employees: status or source")
	}
	if a26.NetEarningsFactor.Value.String() != "0.9235" || a26.SSRate.Value.String() != "0.124" || a26.MedicareRate.Value.String() != "0.029" {
		t.Error("Schedule SE rates")
	}
}

func seYear(y int) string {
	b, _ := json.Marshal(y)
	return string(b)
}

package taxdata

import (
	"reflect"
	"strings"
	"testing"
)

// Every year the app covers must load, and every value must have a status, a
// known source with its page or section, and (for estimates) a note on how it
// was made. The loader enforces this; the test proves it holds for the files.
func TestEveryYearHasEveryValue(t *testing.T) {
	want := []int{2025, 2026, 2027}
	if got := Years(); !reflect.DeepEqual(got, want) {
		t.Fatalf("years = %v, want %v", got, want)
	}
	for _, yr := range want {
		y, err := For(yr)
		if err != nil {
			t.Fatalf("%d: %v", yr, err)
		}
		n := 0
		walk(reflect.ValueOf(y).Elem(), "", func(p string, m *Meta, v reflect.Value) {
			n++
			if m.URL == "" || !strings.HasPrefix(m.URL, "https://") || m.At == "" {
				t.Errorf("%d %s: source not resolved (%q, %q)", yr, p, m.URL, m.At)
			}
			if m.Status == Estimate && yr != 2027 {
				t.Errorf("%d %s: only 2027 may hold estimates", yr, p)
			}
			checkComplete(t, yr, p, v)
		})
		if n < 55 {
			t.Errorf("%d: only %d values", yr, n)
		}
		if len(y.Entries()) != n {
			t.Errorf("%d: Entries lists %d values, want %d", yr, len(y.Entries()), n)
		}
	}
}

// Every document in sources.json is cited by at least one value.
func TestEverySourceIsCited(t *testing.T) {
	cited := map[string]bool{}
	for _, yr := range Years() {
		y, _ := For(yr)
		walk(reflect.ValueOf(y).Elem(), "", func(_ string, m *Meta, _ reflect.Value) { cited[m.Doc] = true })
	}
	for id := range Sources() {
		if !cited[id] {
			t.Errorf("source %q is not cited by any value", id)
		}
	}
}

// checkComplete fails when a per-filing-status table misses a status or holds
// an empty schedule, or when an amount that must be positive is zero.
func checkComplete(t *testing.T, yr int, p string, v reflect.Value) {
	t.Helper()
	switch val := v.Interface().(type) {
	case ByStatus[Money]:
		for _, st := range Statuses {
			if _, ok := val.Get(st); !ok {
				t.Errorf("%d %s: no %s", yr, p, st)
			}
		}
	case ByStatus[[]Bracket]:
		for _, st := range Statuses {
			if rows := val.For(st); len(rows) != 7 {
				t.Errorf("%d %s.%s: %d brackets, want 7", yr, p, st, len(rows))
			}
		}
	case Money:
		if val <= 0 && !strings.Contains(p, "Threshold") {
			t.Errorf("%d %s: amount %s must be positive", yr, p, val)
		}
	case JointOther:
		if p != "itemized.nonItemizerCharity" && (val.Joint <= 0 || val.Other <= 0) {
			t.Errorf("%d %s: both amounts must be positive", yr, p)
		}
	}
}

// Spot values against the revenue procedures and forms they cite.
func TestPublishedAmounts(t *testing.T) {
	y25, _ := For(2025)
	y26, _ := For(2026)
	y27, _ := For(2027)

	// 2025 standard deduction as raised by Public Law 119-21 (Rev. Proc. 2025-32 sec. 3.01).
	if b := y25.Standard.Basic.Value; b.Single != 1575000 || b.MFJ != 3150000 || b.HOH != 2362500 {
		t.Errorf("2025 basic standard deduction = %+v", b)
	}
	// Rev. Proc. 2025-32 sec. 4.14.
	if b := y26.Standard.Basic.Value; b.Single != 1610000 || b.MFJ != 3220000 || b.HOH != 2415000 {
		t.Errorf("2026 basic standard deduction = %+v", b)
	}
	if a := y26.Standard.Additional.Value; a.Single != 205000 || a.MFJ != 165000 {
		t.Errorf("2026 additional amounts = %+v", a)
	}
	// Rev. Proc. 2025-32 sec. 4.01, Table 1: single 22% bracket starts at 50,400, base 5,800.
	if r := y26.Ordinary.Brackets.Value.Single[2]; r.Over != 5040000 || r.BaseTax != 580000 || r.Rate != NewRate(22, 100) {
		t.Errorf("2026 single 22%% row = %+v", r)
	}
	// Rev. Proc. 2024-40 sec. 2.01, Table 3: 2025 mfs 37% over 375,800 with base 101,077.25
	// (the 2025 Tax Computation Worksheet agrees: 37% x 375,800 - 37,968.75 = 101,077.25).
	if r := y25.Ordinary.Brackets.Value.MFS[6]; r.Over != 37580000 || r.BaseTax != 10107725 {
		t.Errorf("2025 mfs 37%% row = %+v", r)
	}
	if v := y26.CapitalGains.FifteenRateMax.Value.MFS; v != 30685000 {
		t.Errorf("2026 mfs 15%% breakpoint = %s", v)
	}
	if v := y25.Itemized.SALTCap.Value; v != 4000000 || y26.Itemized.SALTCap.Value != 4040000 || y27.Itemized.SALTCap.Value != 4080400 {
		t.Errorf("SALT caps = %s / %s / %s", v, y26.Itemized.SALTCap.Value, y27.Itemized.SALTCap.Value)
	}
	if y25.Itemized.OverallLimitApplies.Value || !y26.Itemized.OverallLimitApplies.Value {
		t.Error("the overall itemized limit applies from 2026 only")
	}
	if y25.Itemized.MortgageInsurance.Value.Deductible || !y26.Itemized.MortgageInsurance.Value.Deductible {
		t.Error("mortgage insurance is deductible from 2026 only")
	}
	if v := y26.ChildCredit.PerChild.Value; v != 220000 || y26.ChildCredit.RefundableMax.Value != 170000 {
		t.Errorf("2026 child tax credit = %s / %s", v, y26.ChildCredit.RefundableMax.Value)
	}
	if v := y27.Payroll.SSWageBase.Value; v != 19230000 || y27.Payroll.SSWageBase.Status != Final {
		t.Errorf("2027 wage base = %s (%s)", v, y27.Payroll.SSWageBase.Status)
	}
	if y27.Standard.Basic.Status != Estimate || y26.CapitalGains.SDTWLine19.Status != Derived || y26.Ordinary.TaxTableCutoff.Status != Draft {
		t.Error("statuses of 2027 estimates, 2026 derived and 2026 draft values are wrong")
	}
	if got := y26.Itemized.OverallLimitFactor.Value; got != NewRate(2, 37) || got.String() != "2/37" {
		t.Errorf("overall limit factor = %s", got)
	}
	if got := y26.Itemized.OverallLimitWorksheetFactor.Value; got.String() != "0.054" {
		t.Errorf("worksheet factor = %s", got)
	}
	// The reconciled 2027 IRA estimate (deductions.final.json): covered single starts at 83,000.
	if got := y27.Adjustments.IRAPhaseOut.Value.CoveredSingle.Start; got != 8300000 {
		t.Errorf("2027 IRA phase-out start = %s", got)
	}
}

func TestStrictLoading(t *testing.T) {
	good, err := dataFS.ReadFile("data/2026.json")
	if err != nil {
		t.Fatal(err)
	}
	cases := map[string]string{
		"unknown key":      strings.Replace(string(good), `"summary"`, `"summery"`, 1),
		"missing status":   strings.Replace(string(good), `"single": 16100, `, ``, 1),
		"unknown source":   strings.Replace(string(good), `"doc": "rp-25-32"`, `"doc": "rp-99-99"`, 1),
		"three decimals":   strings.Replace(string(good), `"baseTax": 5800}`, `"baseTax": 5800.125}`, 1),
		"broken base tax":  strings.Replace(string(good), `"baseTax": 5800}`, `"baseTax": 5801}`, 1),
		"bad status value": strings.Replace(string(good), `"status": "final"`, `"status": "maybe"`, 1),
	}
	for name, raw := range cases {
		if raw == string(good) {
			t.Fatalf("%s: the test edit did not apply", name)
		}
		if _, err := parseYear([]byte(raw)); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	if _, err := parseYear(good); err != nil {
		t.Fatalf("unchanged 2026 file refused: %v", err)
	}
}

func TestRateAndMoney(t *testing.T) {
	for in, want := range map[string]string{"0.075": "0.075", "0.10": "0.1", "2/37": "2/37", "0.054": "0.054", "1": "1"} {
		r, err := ParseRate(in)
		if err != nil || r.String() != want {
			t.Errorf("ParseRate(%q) = %v, %v", in, r, err)
		}
	}
	// Half away from zero, also for negative amounts.
	if got := NewRate(1, 2).Mul(5); got != 3 {
		t.Errorf("5 x 1/2 = %d", got)
	}
	if got := NewRate(1, 2).Mul(-5); got != -3 {
		t.Errorf("-5 x 1/2 = %d", got)
	}
	if got := NewRate(2, 37).Mul(10000000); got != 540541 {
		t.Errorf("100,000.00 x 2/37 = %d cents", got)
	}
	if c, err := parseCents("192979.25"); err != nil || c != 19297925 {
		t.Errorf("parseCents = %d, %v", c, err)
	}
	if got := MulDiv(1<<62, 3, 4); got != 3<<60 {
		t.Errorf("MulDiv large = %d", got)
	}
}

package strategies

import (
	"testing"
	"time"

	"seriextax/internal/engine"
)

func TestSoftwareMonths(t *testing.T) {
	d := time.Date(2025, 7, 1, 0, 0, 0, 0, time.UTC)
	for year, want := range map[int]int64{2024: 0, 2025: 60000, 2026: 120000, 2027: 120000, 2028: 60000, 2029: 0} {
		if got := softwareAnnual(360000, d, year); got != want {
			t.Errorf("%d = %d cents, want %d", year, got, want)
		}
	}
	var total int64
	for year := 2025; year <= 2028; year++ {
		total += softwareAnnual(123457, d, year)
	}
	if total != 123457 {
		t.Fatalf("over the recovery period: %d", total)
	}
}

func TestScheduleCScenarios(t *testing.T) {
	d := ferrante()
	d.sections["business"] = `{"businesses":[{"id":"studio","owner":"taxpayer","name":"Studio","grossReceipts":6000000,"materiallyParticipated":true,"atRisk":"all"}]}`
	fx := newFixture(t, d)
	base := fx.base(t)
	for _, tc := range []struct {
		typ    string
		params map[string]any
		want   int64
	}{
		{"s22", map[string]any{"wages": 1200, "employerTax": 85, "confirmed": true}, 128500},
		{"s22", map[string]any{"wages": 1200, "confirmed": false}, 0},
		{"s20", map[string]any{"basis": 3600, "share": 50, "placed": "2026-07-01", "confirmed": true}, 30000},
		{"s20", map[string]any{"basis": 3600, "share": 50, "placed": "2026-07-01", "confirmed": false}, 0},
		{"s20", map[string]any{"method": "reviewed", "basis": 3600, "share": 50, "allowance": 1200, "placed": "2026-07-01", "confirmed": true}, 120000},
		{"s21", map[string]any{"kind": "depletion", "allowed": 2000, "confirmed": true}, 200000},
		{"s21", map[string]any{"kind": "idc", "allowed": 2000}, 0},
		{"s21", map[string]any{"kind": "idc", "allowed": 2000, "confirmed": true}, 200000},
	} {
		tc.params["business"] = "studio"
		p := plan(strategy("test", tc.typ, tc.params))
		input, _, err := Apply(base, p)
		if err != nil {
			t.Fatal(err)
		}
		b := input.SelfEmployment.Businesses[0]
		sum := b.Expenses.Depreciation.Cents + b.Expenses.Depletion.Cents + b.Expenses.Wages.Cents + b.Expenses.TaxesLicenses.Cents
		for _, e := range b.OtherExpenses {
			sum += e.Amount.Cents
		}
		if sum != tc.want {
			t.Errorf("%s %v: %d, want %d", tc.typ, tc.params, sum, tc.want)
		}
		res, err := Evaluate(fx.ctx, fx.eng, fx.h, fx.year, engine.PlanRequest{Plan: p})
		if err != nil {
			t.Fatal(err)
		}
		c := card(t, res, "test")
		if c.Fit.State != "fits" || (tc.want > 0 && c.InPlan.Tax == 0) {
			t.Errorf("missing tax effect %+v", c.Fit)
		}
	}
	if b := base.Input.SelfEmployment.Businesses[0]; b.Expenses.Wages.Cents != 0 || b.Expenses.TaxesLicenses.Cents != 0 || b.Expenses.Depreciation.Cents != 0 || b.Expenses.Depletion.Cents != 0 || len(b.OtherExpenses) != 0 {
		t.Fatal("changed the base return")
	}
}

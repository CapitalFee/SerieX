package strategytools

import (
	"strings"
	"testing"
)

func TestFamilyPayCoverage(t *testing.T) {
	for _, tc := range []struct {
		entity, relation, age, fica, futa string
		transfer                          bool
	}{
		{soleOwner, child, "17", "$100.00", "$100.00", true}, {parentPartners, child, "18", "$0.00", "$100.00", false},
		{soleOwner, child, "21", "$0.00", "$0.00", true}, {"C or S corporation", child, "15", "$0.00", "$0.00", false},
		{soleOwner, parent, "66", "$0.00", "$100.00", true}, {soleOwner, "Owner’s grandparent", "70", "$0.00", "$0.00", true},
		{soleOwner, spouse, "49", "$0.00", "$100.00", false}, {otherPartners, parent, "60", "$0.00", "", false},
	} {
		in := Input{Values: map[string]string{"employer": "Test", "worker": "Employee", "entity": tc.entity, "relation": tc.relation, "job": "Filing", "evidence": "Local job listing", "stage": "Work performed and wages paid"}, Rows: []map[string]string{{"date": "2026-06-01", "age": tc.age, "work": "Filed client records", "hours": "5", "rate": "20"}}}
		r, err := Generate("family-pay", 2026, in)
		if err != nil || r.Metrics[1].Value != tc.fica || (tc.futa != "" && r.Metrics[2].Value != tc.futa) || (tc.futa == "" && len(r.Metrics) != 2) || (r.Transfer != nil) != tc.transfer {
			t.Fatalf("%+v: %+v %v", tc, r, err)
		}
		if tc.age == "17" {
			second := map[string]string{"date": "2026-06-02", "age": "18", "work": "Filed client records", "hours": "5", "rate": "20"}
			in.Rows = append(in.Rows, second)
			r, err = Generate("family-pay", 2026, in)
			if err != nil || r.Metrics[0].Value != "$200.00" || r.Metrics[1].Value != "$100.00" || r.Metrics[2].Value != "$200.00" {
				t.Fatal("birthday split", r, err)
			}
			second["date"] = "2026-06-01"
			second["hours"] = "20"
			if _, err = Generate("family-pay", 2026, in); err == nil {
				t.Fatal("overlapping shifts exceeded 24 hours")
			}
		}
	}
}
func TestCorporationCashAndAttribution(t *testing.T) {
	in := Input{Values: map[string]string{"business": "Studio", "earner": corporateEarner, "purpose": "New client contracts", "profit": "100000", "baseline": "28500", "salary": "40000", "salaryBasis": "Comparable roles", "salaryTax": "6500", "payroll": "3000", "overhead": "2000", "payout": "0", "currentRate": "15", "laterRate": "20"}}
	r := result(t, "corporation-comparison", in, "$55,000.00", "$11,550.00", "$8,690.00", "-$3,240.00")
	if r.Metrics[1].Value != "$21,050.00" || r.Metrics[2].Value != "$43,450.00" || r.Metrics[3].Value != "$29,740.00" {
		t.Fatal(r.Metrics)
	}
	in.Values["payout"] = "100"
	r = result(t, "corporation-comparison", in, "$6,517.50")
	if r.Metrics[2].Value != "$0.00" || r.Metrics[3].Value != "$27,567.50" {
		t.Fatal(r.Metrics)
	}
	in.Values["salary"] = "110000"
	if _, err := Generate("corporation-comparison", 2026, in); err == nil {
		t.Fatal("unmodeled net loss")
	}
	in.Values = map[string]string{"business": "Studio", "earner": "Salary or fees already earned personally"}
	r = result(t, "corporation-comparison", in, "personally earned")
	if len(r.Metrics) != 0 {
		t.Fatal("attributed corporate savings to individual earnings")
	}
}
func TestConversionRoutes(t *testing.T) {
	in := Input{Values: map[string]string{"business": "Studio", "route": llcElection, "effective": "2026-06-01", "owner": "Sole owner", "activity": "New contracts", "review": "Owner and accountant"}, Rows: []map[string]string{{"asset": "Machine", "basis": "500", "value": "1300", "debt": "900"}}}
	r := result(t, "corporation-transition", in, "$400.00", "357(c)")
	if !strings.Contains(strings.Join(r.Steps, " "), "75 days") {
		t.Fatal(r.Steps)
	}
	in.Values["route"] = endSElection
	r = result(t, "corporation-transition", in, "S revocation")
	if strings.Contains(strings.Join(r.Lines, " "), "357(c)") {
		t.Fatal("revocation treated as contribution")
	}
	in.Values["effective"] = "2027-01-01"
	if _, err := Generate("corporation-transition", 2026, in); err == nil {
		t.Fatal("wrong year")
	}
}

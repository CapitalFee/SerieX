package calc

import "testing"

// Required minimum distributions: the starting ages of Treas. Reg.
// 1.401(a)(9)-2(b)(2) and the Uniform Lifetime Table (Pub. 590-B (2025)
// Appendix B, Table III), with the othertaxes research examples R1 and R2.
func TestRequiredDistribution(t *testing.T) {
	for birth, want := range map[string]int{
		"1949-03-01": 2019, // 70 1/2 on Sept 1, 2019
		"1949-06-30": 2019, // 70 1/2 on Dec 30, 2019
		"1949-07-01": 2021, // 72
		"1950-12-31": 2022, // 72
		"1951-01-01": 2024, // 73
		"1958-12-31": 2031, // 73
		"1959-06-15": 2032, // 73 (proposed regulation)
		"1960-01-01": 2035, // 75 (research example R2)
	} {
		got, err := RMDStart(birth)
		if err != nil || got != want {
			t.Errorf("RMDStart(%s) = %d, %v; want %d", birth, got, err, want)
		}
	}
	if _, err := RMDStart("1950-13-01"); err == nil {
		t.Error("a bad birth date was accepted")
	}

	// R1: born 1951, 75 in 2026, 500,000 on December 31, 2025: divisor 24.6;
	// 20,325.20.
	r, ok, err := RequiredDistribution(2026, "1951-05-01", 50000000)
	if err != nil || !ok || r.Age != 75 || r.Divisor != 246 || r.Required != 2032520 || r.FirstYear {
		t.Errorf("R1 = %+v, %v, %v", r, ok, err)
	}
	// The first year: born 1953, 73 in 2026 (divisor 26.5): 300,000 / 26.5 =
	// 11,320.75, marked as the first year.
	r, ok, _ = RequiredDistribution(2026, "1953-03-01", 30000000)
	if !ok || !r.FirstYear || r.Divisor != 265 || r.Required != 1132075 {
		t.Errorf("first year = %+v, %v", r, ok)
	}
	// Before the starting year: none (born 1960, R2).
	if _, ok, _ = RequiredDistribution(2026, "1960-01-01", 30000000); ok {
		t.Error("a required distribution before age 75 for someone born in 1960")
	}
	// 120 and older use the last row (2.0).
	r, ok, _ = RequiredDistribution(2026, "1904-01-01", 1000000)
	if !ok || r.Divisor != 20 || r.Required != 500000 {
		t.Errorf("age 122 = %+v, %v", r, ok)
	}
	// The table has every age from 72 to 120.
	for age := 72; age <= 120; age++ {
		if uniformLifetime[age] == 0 {
			t.Errorf("no divisor for age %d", age)
		}
	}
}

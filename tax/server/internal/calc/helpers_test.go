package calc

import (
	"sort"
	"strings"
	"testing"

	"seriextax/internal/taxdata"
)

func mustCompute(t *testing.T, in Input) *Result {
	t.Helper()
	res, err := Compute(in)
	if err != nil {
		t.Fatalf("Compute: %v", err)
	}
	return res
}

// expect checks lines of one form instance; a line the form leaves blank
// counts as 0.
func expect(t *testing.T, res *Result, form string, want map[string]int64) {
	t.Helper()
	f := res.Form(form)
	if f == nil {
		if allZero(want) {
			return
		}
		t.Errorf("%s is not attached; want lines %v", form, want)
		return
	}
	keys := make([]string, 0, len(want))
	for k := range want {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		if got := f.Lines[k]; got != want[k] {
			t.Errorf("%s line %s = %d, want %d", form, k, got, want[k])
		}
	}
}

func allZero(m map[string]int64) bool {
	for _, v := range m {
		if v != 0 {
			return false
		}
	}
	return true
}

func person(birth string) Person { return Person{BirthDate: birth, ValidSSN: true} }

func personP(birth string) *Person { p := person(birth); return &p }

func w2(o Owner, wages int64) W2 {
	return W2{Owner: o, Employer: "Employer of " + string(o), Wages: Dollars(wages)}
}

func child(birth string) Dependent {
	return Dependent{Name: "Child born " + birth, BirthDate: birth, QualifyingChild: true, ValidSSN: true, HasTIN: true, CitizenOrResident: true}
}

func pension(gross int64) Retirement {
	return Retirement{Payer: "Pension plan", Gross: Dollars(gross), Taxable: Dollars(gross), Codes: "7"}
}

func hasNote(res *Result, substr string) bool {
	for _, n := range res.Notes {
		if strings.Contains(n.Message, substr) {
			return true
		}
	}
	return false
}

func attached(res *Result, form string) bool { return res.Form(form) != nil }

func mustYear(t *testing.T, year int) *taxdata.Year {
	t.Helper()
	y, err := taxdata.For(year)
	if err != nil {
		t.Fatal(err)
	}
	return y
}

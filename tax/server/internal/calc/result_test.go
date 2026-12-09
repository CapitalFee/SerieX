package calc

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
)

// Every computed line has an explanation with a label, a formula and the
// form or instruction it comes from; source references on inputs reach the
// explanation; forms come out in attachment order.
func TestExplanationsAndOrder(t *testing.T) {
	for _, h := range households() {
		res := mustCompute(t, h.in)
		last := -1
		for _, f := range res.Forms {
			if f.seq < last {
				t.Errorf("%s: %s out of attachment order", h.name, f.ID)
			}
			last = f.seq
			for k := range f.Lines {
				e, ok := f.Explain[k]
				if !ok || e.Label == "" || e.Ref == "" || (e.Formula == "" && !strings.HasPrefix(k, "ws.")) {
					t.Errorf("%s: %s line %s has no complete explanation: %+v", h.name, f.ID, k, e)
				}
			}
		}
		if res.Forms[0].ID != "f1040" {
			t.Errorf("%s: the first form is %s", h.name, res.Forms[0].ID)
		}
	}
	res := mustCompute(t, Input{Year: 2026, FilingStatus: "single", Taxpayer: person("1980-01-01"),
		W2s: []W2{{Owner: Taxpayer, Employer: "Acme", Wages: Dollars(50000).From("doc:w2-7/box1")}}})
	e := res.Form("f1040").Explain["1a"]
	if len(e.Inputs) != 1 || e.Inputs[0].Src != "doc:w2-7/box1" || e.Inputs[0].Cents != 5000000 {
		t.Errorf("line 1a explanation inputs = %+v", e.Inputs)
	}
	if !strings.Contains(e.Ref, "2026 Form 1040 (IRS draft)") {
		t.Errorf("reference %q", e.Ref)
	}
}

func TestInputErrors(t *testing.T) {
	cases := map[string]Input{
		"year":               {Year: 2024, FilingStatus: "single"},
		"filingStatus":       {Year: 2026, FilingStatus: "married"},
		"spouse":             {Year: 2026, FilingStatus: "mfj"},
		"w2s[0].owner":       {Year: 2026, FilingStatus: "single", W2s: []W2{{Owner: Spouse, Wages: Dollars(1)}}},
		"w2s[0].wages":       {Year: 2026, FilingStatus: "single", W2s: []W2{{Owner: Taxpayer, Wages: Dollars(-1)}}},
		"taxpayer.birthDate": {Year: 2026, FilingStatus: "single", Taxpayer: Person{BirthDate: "1/2/1980"}},
		"sales[0].box":       {Year: 2026, FilingStatus: "single", Sales: []Sale{{Box: "D", Proceeds: Dollars(1)}}},
		"income.alimonyDate": {Year: 2026, FilingStatus: "single", Income: OtherIncome{AlimonyReceived: Dollars(100)}},
	}
	for field, in := range cases {
		_, err := Compute(in)
		var ie *InputError
		if !errors.As(err, &ie) || ie.ValidationField() != field {
			t.Errorf("%s: error %v", field, err)
		}
	}
}

// The result marshals with the camelCase names the screens read.
func TestResultJSON(t *testing.T) {
	res := mustCompute(t, households()[1].in)
	raw, err := json.Marshal(res)
	if err != nil {
		t.Fatal(err)
	}
	var back map[string]any
	if err := json.Unmarshal(raw, &back); err != nil {
		t.Fatal(err)
	}
	for _, k := range []string{"year", "layout", "dataStatus", "forms", "unused", "summary", "notes"} {
		if _, ok := back[k]; !ok {
			t.Errorf("missing %q", k)
		}
	}
	sum := back["summary"].(map[string]any)
	for _, k := range []string{"agi", "taxableIncome", "totalTax", "payments", "refund", "amountOwed", "marginalRate", "effectiveRate", "bracket"} {
		if _, ok := sum[k]; !ok {
			t.Errorf("summary misses %q", k)
		}
	}
	form := back["forms"].([]any)[0].(map[string]any)
	for _, k := range []string{"id", "copy", "lines", "text", "checks", "explain"} {
		if _, ok := form[k]; !ok {
			t.Errorf("form misses %q", k)
		}
	}
	if strings.Contains(string(raw), `"seq"`) {
		t.Error("internal field leaked into JSON")
	}
	if res.Layout != "2025" {
		t.Errorf("layout %q", res.Layout)
	}
}

// The bracket position and rates in the summary.
func TestSummaryBracket(t *testing.T) {
	// 2026 single, wages 80,000: taxable income 63,900 in the 22% bracket
	// (50,400-105,700), 41,800 of room left.
	res := mustCompute(t, Input{Year: 2026, FilingStatus: "single", Taxpayer: person("1990-01-01"), W2s: []W2{w2(Taxpayer, 80000)}})
	b := res.Summary.Bracket
	if b.Rate != 0.22 || b.From != 50400 || b.To != 105700 || b.Room != 41800 || b.OrdinaryIncome != 63900 {
		t.Errorf("bracket = %+v", b)
	}
	if res.Summary.MarginalRate != 0.22 {
		t.Errorf("marginal %v", res.Summary.MarginalRate)
	}
	// Tax: row 63,900-63,950, middle 63,925: 5,800 + 22% x 13,525 = 8,775.50,
	// so 8,776; effective rate 8,776 / 80,000.
	if res.Summary.TotalTax != 8776 || res.Summary.EffectiveRate != 8776.0/80000 {
		t.Errorf("total tax %d, effective %v", res.Summary.TotalTax, res.Summary.EffectiveRate)
	}
	m, err := MarginalRate(Input{Year: 2026, FilingStatus: "single", Taxpayer: person("1990-01-01"), W2s: []W2{w2(Taxpayer, 80000)}}, 10000)
	if err != nil || m.Extra != 10000 || m.After-m.Before != 2200 {
		t.Errorf("marginal on 10,000: %+v %v", m, err)
	}
}

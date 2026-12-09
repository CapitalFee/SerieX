package calc

import (
	"strconv"
	"testing"

	"seriextax/internal/model"
	"seriextax/internal/taxdata"
)

// These checks recompute real returns and check downstream lines, never only
// the number painted onto the overridden line.
func TestPreparerOverridesPropagate(t *testing.T) {
	for _, year := range []int{2025, 2026, 2027} {
		t.Run(strconv.Itoa(year), func(t *testing.T) {
			in := Input{Year: year, FilingStatus: taxdata.Single, Taxpayer: Person{BirthDate: "1980-01-01"}, W2s: []W2{{Owner: Taxpayer, Wages: Dollars(120000), FedWithheld: Dollars(30000)}}}
			base, err := Compute(in)
			if err != nil {
				t.Fatal(err)
			}
			form := base.Form("f1040")
			keys := []string{"16", "18", "21", "22", "25d"}
			for _, key := range keys {
				t.Run(key, func(t *testing.T) {
					value := form.Lines[key] + 1000
					in.Overrides = map[string]int64{"f1040:" + key: value}
					got, err := Compute(in)
					if err != nil {
						t.Fatal(err)
					}
					if got.Form("f1040").Lines[key] != value {
						t.Fatalf("typed line %s = %d, want %d", key, got.Form("f1040").Lines[key], value)
					}
					switch key {
					case "16", "18", "22":
						if got.Summary.TotalTax != base.Summary.TotalTax+1000 || got.Summary.Refund != base.Summary.Refund-1000 {
							t.Fatalf("tax replacement didn't reach total tax/refund: %+v", got.Summary)
						}
					case "21":
						if got.Summary.TotalTax != base.Summary.TotalTax-1000 || got.Summary.Refund != base.Summary.Refund+1000 {
							t.Fatalf("credit replacement didn't reach total tax/refund: %+v", got.Summary)
						}
					case "25d":
						if got.Summary.TotalTax != base.Summary.TotalTax || got.Summary.Payments != base.Summary.Payments+1000 || got.Summary.Refund != base.Summary.Refund+1000 {
							t.Fatalf("payment replacement didn't reach total payments/refund: %+v", got.Summary)
						}
					}
				})
			}
		})
	}
}

func TestPreparerOverrideRefusesUnauditedLines(t *testing.T) {
	for _, ref := range []string{"f1040sb:4", "f1040:ws.tax.regular", "f1040:2b", "f1040#1:16", "f1040@spouse:16", "f1040:1a", "f1040:1z", "f1040:9", "f1040:12e", "f1040:24c"} {
		if model.SupportsTypeOver(2026, ref) {
			t.Errorf("unsafe reference accepted: %s", ref)
		}
		_, err := Compute(Input{Year: 2026, FilingStatus: taxdata.Single, Overrides: map[string]int64{ref: 1000}})
		if err == nil {
			t.Errorf("unpropagated reference accepted: %s", ref)
		}
	}
}

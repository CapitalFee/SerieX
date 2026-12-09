package workpaper

import (
	"strings"
	"testing"

	"seriextax/internal/model"
)

func TestKnownBasisNeedsYearEndValueEvenWhenPayerGivesTaxableAmount(t *testing.T) {
	for _, value := range []string{"", `"yearEndValue":3000000,`, `"yearEndValue":0,"yearEndValueKnown":true,`} {
		h := single2026(rawDoc{id: 1, kind: model.Kind1099R, label: "Retirement", owner: "taxpayer", body: `{"status":"paper","issuerName":"Bank","box1":1000000,"box2a":1000000,"box7":["7"],"iraSepSimple":true}`})
		h.sections[model.SectionPrior] = `{"iraBasis":[{"person":"taxpayer","traditional":1000000}]}`
		h.sections[model.SectionIRA] = `{"people":[{"person":"taxpayer",` + value + `"contributions":[]}]}`
		wp, res := figure(t, h.yearData(t))
		question := false
		for _, q := range wp.Status.Questions {
			if q.Code == "D06" && q.Field == "yearEndValue" {
				question = true
				if !strings.Contains(q.Assumption, "as taxable") {
					t.Errorf("assumption %q", q.Assumption)
				}
			}
		}
		switch value {
		case "":
			if !question {
				t.Error("known basis without a balance silently accepted")
			}
			wantLine(t, res, "f1040", "4b", 10000)
		case `"yearEndValue":3000000,`:
			if question {
				t.Error("positive balance still waiting")
			}
			wantLine(t, res, "f1040", "4b", 7500)
		default:
			if question {
				t.Error("confirmed zero balance still waiting")
			}
			wantLine(t, res, "f1040", "4b", 0)
		}
	}
}

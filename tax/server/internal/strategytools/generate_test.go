package strategytools

import (
	"seriextax/internal/techniques"
	"strings"
	"testing"
)

func house() Input {
	return Input{Values: map[string]string{"use": "Residential rental under GDS", "property": "Example rental", "history": "Purchased for rental", "cost": "500000", "land": "100000", "share": "100", "placed": "2026-07-15", "convention": "Half-year", "bonus": "Regular depreciation only", "usable": "Verified currently usable", "rate": "24", "basisSource": "closing statement", "method": "invoice tracing by owner"}, Rows: []map[string]string{{"asset": "Appliances", "class": "5 years", "cost": "20000", "evidence": "supplier estimate", "reason": "rental appliances", "bonus": "Verified eligible"}}}
}
func result(t *testing.T, id string, in Input, terms ...string) Report {
	t.Helper()
	r, e := Generate(id, 2026, in)
	if e != nil {
		t.Fatal(e)
	}
	s := strings.Join(r.Lines, " ")
	for _, w := range terms {
		if !strings.Contains(s, w) {
			t.Fatalf("missing %q in %s", w, s)
		}
	}
	return r
}
func TestRentalComparisons(t *testing.T) {
	h := house()
	result(t, "cost-segregation", h, "$6,666.67", "$10,333.33", "$3,666.66", "$880.00")
	h.Values["convention"] = "Mid-quarter"
	result(t, "cost-segregation", h, "15.0000%")
	h.Values["bonus"] = "Verified 100% bonus on designated rows"
	h.Values["acquired"] = "2025-01-20"
	result(t, "cost-segregation", h, "100.0000%", "$26,333.33")
	h.Values["acquired"] = "2025-01-19"
	if _, e := Generate("cost-segregation", 2026, h); e == nil {
		t.Fatal("bonus acquisition limit")
	}
	h = house()
	h.Values["history"] = "Converted from personal use"
	h.Values["fmv"] = "300000"
	h.Values["share"] = "50"
	result(t, "cost-segregation", h, "$300,000.00", "$2,500.00")
	h.Rows[0]["cost"] = "310000"
	if _, e := Generate("cost-segregation", 2026, h); e == nil {
		t.Fatal("asset costs exceed basis")
	}
	h = house()
	h.Values["history"] = "Already depreciated in an earlier year"
	h.Values["placed"] = "2022-07-01"
	result(t, "cost-segregation", h, "Form 3115")
	result(t, "cost-segregation", Input{Values: map[string]string{"property": "Personal home", "use": "Personal residence only"}}, "no rental depreciation")
}
func TestActionTools(t *testing.T) {
	r := result(t, "software", Input{Values: map[string]string{"asset": "License", "cost": "3600", "share": "100", "placed": "2026-07-01"}}, "2026 · 6 months · $600.00", "2029 · 6 months · $600.00")
	if r.Transfer == nil || r.Transfer.Type != "s20" {
		t.Fatal("software handoff")
	}
	expense := Input{Values: map[string]string{"employee": "Employee", "employer": "Company", "approver": "Manager", "advance": "100"}, Rows: []map[string]string{{"date": "2026-02-01", "payee": "Hotel", "purpose": "Client meeting", "amount": "120", "share": "50", "proof": "Invoice A"}}}
	result(t, "reimbursement", expense, "repayment due $40.00")
	result(t, "exchange", Input{Values: map[string]string{"property": "A", "intermediary": "B", "transfer": "2026-11-01", "returnDue": "2027-04-15"}}, "2026-12-16", "2027-04-15")
}
func TestGuideLinksAndGenerators(t *testing.T) {
	for _, topic := range techniques.Search("") {
		for _, tool := range topic.Tools {
			if Find(tool) == nil {
				t.Fatalf("%s links to missing tool %s", topic.Title, tool)
			}
		}
	}
	seen := map[string]bool{}
	for _, tool := range Catalog {
		if seen[tool.ID] {
			t.Fatal(tool.ID)
		}
		seen[tool.ID] = true
		sample := func(fields []Field) map[string]string {
			v := map[string]string{}
			for _, f := range fields {
				switch f.Kind {
				case "money", "integer", "percent", "number":
					v[f.Key] = "10"
				case "choice":
					v[f.Key] = f.Choices[0]
				case "date":
					v[f.Key] = "2026-03-01"
				default:
					v[f.Key] = "Example"
				}
			}
			return v
		}
		in := Input{Values: sample(tool.Fields)}
		if len(tool.Columns) > 0 {
			in.Rows = []map[string]string{sample(tool.Columns)}
		}
		switch tool.ID {
		case "corporation-comparison":
			in.Values["profit"] = "100"
		case "cost-segregation":
			in = house()
		case "exchange":
			in.Values["returnDue"] = "2027-04-15"
		case "stock-lots":
			in.Rows[0]["wash"] = "0"
		case "short-rental":
			in.Values["personal"] = "200"
		}
		r, e := Generate(tool.ID, 2026, in)
		if e != nil || len(r.Steps) == 0 || len(r.Sources) == 0 || len(r.Lines) == 0 {
			t.Errorf("%s: %v, %+v", tool.ID, e, r)
		}
	}
}

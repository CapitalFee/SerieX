package workpaper

import (
	"encoding/json"
	"strings"
	"testing"

	"seriextax/internal/calc"
	"seriextax/internal/model"
)

// TestStartNextYear sets up 2027 from the Ferrante 2026 return (final-ux 10):
// every section and document it makes is a body the app accepts for 2027, and
// the 2027 year figures.
func TestStartNextYear(t *testing.T) {
	d := ferrante().yearData(t)
	_, res := figure(t, d)
	plan := &model.Scenario{Strategies: []model.Strategy{
		{ID: "s1", Type: "workplaceRetirement", Enabled: true, Params: json.RawMessage(`{"person":"taxpayer","extra":1450000}`)},
		{ID: "s2", Type: "harvestLosses", Enabled: true, Params: json.RawMessage(`{"amount":1192200}`)},
		{ID: "s3", Type: "rothConversion", Enabled: false, Params: json.RawMessage(`{"amount":2000000}`)},
	}}
	n, err := StartNextYear(d, res, NextYearOptions{Today: "2026-11-01", Estimates: true, RaisePercent: 3, Plan: plan,
		Ongoing: func(s model.Strategy) bool { return s.Type == "workplaceRetirement" }})
	if err != nil {
		t.Fatal(err)
	}
	if n.Year != 2027 || n.Kind != "planning" {
		t.Fatalf("year %d %q", n.Year, n.Kind)
	}
	var v model.Validator
	secs := map[string]json.RawMessage{}
	for name, body := range n.Sections {
		raw := mustJSON(t, body)
		if err := v.Section(2027, name, raw); err != nil {
			t.Errorf("section %s isn't valid for 2027: %v\n%s", name, err, raw)
		}
		secs[name] = raw
	}
	var docs []RawDocument
	for i, doc := range n.Documents {
		raw := mustJSON(t, doc.Data)
		if err := v.Document(2027, doc.Kind, raw); err != nil {
			t.Errorf("document %s isn't valid for 2027: %v\n%s", doc.Label, err, raw)
		}
		docs = append(docs, RawDocument{ID: int64(i + 1), Kind: doc.Kind, Label: doc.Label, Owner: doc.Owner, Sort: doc.Sort, Data: raw})
	}
	if len(n.Documents) != 7 {
		t.Fatalf("documents: %d", len(n.Documents))
	}
	pr := n.Sections[model.SectionProfile].(*model.Profile)
	if pr.FilingStatus != "mfj" || pr.DigitalAssets != nil || pr.You.USStatus != nil || pr.Address.City != "Portland" || len(pr.Dependents) != 2 {
		t.Errorf("profile: %+v", pr)
	}
	prior := n.Sections[model.SectionPrior].(*model.Prior)
	// The total tax carried is the one the penalty-free amount uses (here the
	// same as line 24c: no refundable credits).
	if base, _ := line(res, "f1040", "ws.es.next.base"); prior.TotalTax != model.Cents(base*100) || base != res.Summary.TotalTax {
		t.Errorf("prior total tax %d, tax for the penalty %d, line 24c %d", prior.TotalTax, base, res.Summary.TotalTax)
	}
	if prior.AGI != model.Cents(res.Summary.AGI*100) || prior.FullYearReturn == nil || !*prior.FullYearReturn ||
		prior.Itemized == nil || *prior.Itemized || prior.StandardDeduction != 3220000 {
		t.Errorf("prior: %+v", prior)
	}
	pl := n.Sections[model.SectionPlanning].(*model.Planning)
	if len(pl.PriorSocialSecurityWages) != 2 || pl.PriorSocialSecurityWages[0].Amount != 16200000 || pl.PriorSocialSecurityWages[0].Employer != "Brightline Logistics" {
		t.Errorf("last year's Social Security wages: %+v", pl.PriorSocialSecurityWages)
	}
	if pl.PlannedGifts != 170000 {
		t.Errorf("planned gifts: %d", pl.PlannedGifts)
	}
	byLabel := map[string]any{}
	for _, doc := range n.Documents {
		byLabel[doc.Label] = doc.Data
	}
	w := byLabel["W-2 Brightline"].(*model.FormW2)
	if w.Status != model.StatusEstimate || w.Estimate == nil || w.Estimate.Method != "lastYear" || w.Estimate.RaisePercent != 3 || w.PayStub != nil {
		t.Errorf("Harold's W-2: %+v", w)
	}
	if w.Wages != 15656000 || w.FederalWithheld != 2502900 || len(w.Codes) != 2 || w.Codes[0].Amount != 1030000 {
		t.Errorf("Harold's amounts raised 3%%: %d %d %+v", w.Wages, w.FederalWithheld, w.Codes)
	}
	c := byLabel["Meridian statement"].(*model.CompositeStatement)
	if c.Status != model.StatusEstimate || c.INT == nil || c.INT.Interest != 220820 || c.B == nil || len(c.B.Sales) != 0 || c.B.StatementProceeds != 0 {
		t.Errorf("the brokerage statement: %+v %+v", c.INT, c.B)
	}
	if tt := byLabel["1098-T State University"].(*model.Form1098T); tt.Status != model.StatusExpected {
		t.Errorf("the expected 1098-T: %+v", tt)
	}
	if n.Plan == nil || len(n.Plan.Strategies) != 1 || n.Plan.Strategies[0].ID != "s1" {
		t.Errorf("plan: %+v", n.Plan)
	}
	if len(n.Copied) < 5 || !strings.HasPrefix(n.Copied[0], "People and dependents") {
		t.Errorf("copied: %v", n.Copied)
	}
	// The new year figures with the copied data.
	people := mustJSON(t, d.People)
	nd, err := Decode(2027, n.Kind, "2026-11-01", people, secs, docs)
	if err != nil {
		t.Fatal(err)
	}
	wp, r27 := figure(t, nd)
	if r27.Year != 2027 || len(wp.Status.Estimates) != 6 { // every document but the expected 1098-T
		t.Errorf("2027: %d estimates: %s", len(wp.Status.Estimates), dump(wp.Status.Estimates))
	}
	if wp.LastYear.From != "typed" || wp.LastYear.AGI.Cents != int64(prior.AGI) {
		t.Errorf("2027's last year: %+v", wp.LastYear)
	}
	if v, _ := line(r27, "f1040", "1a"); v != 221326 { // 156,560 + 64,766.40 (62,880 raised 3%), rounded
		t.Errorf("2027 wages %d", v)
	}

	// Blank: every document is expected, with no amounts.
	n, err = StartNextYear(d, res, NextYearOptions{Today: "2026-11-01"})
	if err != nil {
		t.Fatal(err)
	}
	for _, doc := range n.Documents {
		raw := mustJSON(t, doc.Data)
		if err := v.Document(2027, doc.Kind, raw); err != nil {
			t.Errorf("blank %s: %v", doc.Label, err)
		}
		if !strings.Contains(string(raw), `"status":"expected"`) {
			t.Errorf("blank %s isn't expected: %s", doc.Label, raw)
		}
	}
	if _, err := StartNextYear(YearData{Year: 2027}, &calc.Result{Year: 2027}, NextYearOptions{}); err == nil {
		t.Errorf("2028 isn't a year SerieX Tax covers")
	}
}

// TestNextYearFrom2025: a 2025 W-2's qualified tips and overtime move to the
// 2026 W-2's box 12 codes TP and TT, and boxes 2026 forms don't have go.
func TestNextYearFrom2025(t *testing.T) {
	h := ana2025()
	h.docs[0].body = strings.Replace(h.docs[0].body, `"retirementPlan":false,`, `"retirementPlan":false,"qualifiedTips":120000,"qualifiedOvertime":50000,`, 1)
	d := h.yearData(t)
	_, res := figure(t, d)
	n, err := StartNextYear(d, res, NextYearOptions{Today: "2026-02-01", Estimates: true, RaisePercent: 0})
	if err != nil {
		t.Fatal(err)
	}
	if n.Kind != "return" {
		t.Errorf("2026 kind %q", n.Kind)
	}
	w := n.Documents[0].Data.(*model.FormW2)
	codes := map[string]model.Cents{}
	for _, c := range w.Codes {
		codes[c.Code] = c.Amount
	}
	if w.QualifiedTips != 0 || w.QualifiedOvertime != 0 || codes["TP"] != 120000 || codes["TT"] != 50000 {
		t.Errorf("tips and overtime: %+v %v", w, codes)
	}
	if err := (model.Validator{}).Document(2026, model.KindW2, mustJSON(t, w)); err != nil {
		t.Errorf("2026 W-2: %v", err)
	}
	prior := n.Sections[model.SectionPrior].(*model.Prior)
	if prior.LongTermLossCarryover != -900000 || prior.Itemized == nil || !*prior.Itemized || prior.SALTBeforeLimit != 1800000 || prior.StateIncomeTaxDeducted != 1200000 {
		t.Errorf("prior: %+v", prior)
	}
	if es, ok := n.Sections[model.SectionEstimates].(*model.Estimates); !ok || es.AppliedFromPriorYear != 50000 {
		t.Errorf("refund applied: %+v", n.Sections[model.SectionEstimates])
	}
	// The 1099-B held only sales, which aren't carried: it is expected, not an
	// estimate with no amounts; the 1099-INT keeps its amount as an estimate.
	for _, doc := range n.Documents {
		switch x := doc.Data.(type) {
		case *model.Form1099B:
			if x.Status != model.StatusExpected || len(x.Sales) != 0 {
				t.Errorf("1099-B carried as %q with %d sales", x.Status, len(x.Sales))
			}
		case *model.Form1099INT:
			if x.Status != model.StatusEstimate || x.Interest != 11800 {
				t.Errorf("1099-INT carried as %q with %d", x.Status, x.Interest)
			}
		}
	}
}

package engine

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"seriextax/internal/apperr"
	"seriextax/internal/model"
)

func TestStartNextYear(t *testing.T) {
	mgr := newStore(t)
	h := newFerrante(t, mgr)
	e := newEngine(mgr)
	ctx := context.Background()
	this, err := e.Year(ctx, h, 2026, nil)
	if err != nil {
		t.Fatal(err)
	}
	res, err := e.StartNextYear(ctx, h, 2026, NextYearRequest{RaisePercent: 3})
	if err != nil {
		t.Fatal(err)
	}
	if res.Year != 2027 || res.Kind != "planning" || res.Estimates != 5 || res.Expected != 0 || !strings.Contains(strings.Join(res.Notes, " "), "2027 tax amounts are estimates") {
		t.Fatalf("next year %+v", res)
	}
	y, err := h.Year(ctx, 2027)
	if err != nil || y.Kind != "planning" {
		t.Fatalf("2027 year %+v %v", y, err)
	}
	// last year's numbers come from the 2026 return
	sec, _ := h.Section(ctx, 2027, model.SectionPrior)
	var prior model.Prior
	if err := json.Unmarshal(sec.Data, &prior); err != nil {
		t.Fatal(err)
	}
	if prior.AGI != model.Cents(this.Totals.AGI*100) || prior.TotalTax != model.Cents(this.Totals.TotalTax*100) || prior.Itemized == nil || *prior.Itemized {
		t.Errorf("prior %+v", prior)
	}
	prof, _ := h.Section(ctx, 2027, model.SectionProfile)
	var p model.Profile
	json.Unmarshal(prof.Data, &p)
	if p.FilingStatus != "mfj" || p.Address.City != "Portland" || len(p.Dependents) != 2 || p.DigitalAssets != nil {
		t.Errorf("profile %+v", p)
	}
	// documents: amounts raised 3% as estimates; sales are this year's only
	docs, _ := h.Documents(ctx, 2027)
	found := 0
	for _, d := range docs {
		var base model.DocBase
		json.Unmarshal(d.Data, &base)
		switch d.Label {
		case "W-2 Brightline Logistics":
			var w model.FormW2
			json.Unmarshal(d.Data, &w)
			if w.Status != "estimate" || w.Estimate == nil || w.Estimate.Method != "lastYear" || w.Estimate.RaisePercent != 3 ||
				w.Wages != 15656000 || w.PayStub != nil || w.IssuerName != "Brightline Logistics" {
				t.Errorf("Harold's 2027 W-2 %+v", w)
			}
			found++
		case "Meridian Brokerage statement":
			var c model.CompositeStatement
			json.Unmarshal(d.Data, &c)
			if c.Status != "estimate" || c.B == nil || len(c.B.Sales) != 0 || c.DIV == nil || c.DIV.OrdinaryDividends != 1323306 {
				t.Errorf("Meridian 2027 %+v", c)
			}
			found++
		case "1098-T State University":
			if base.Status != "estimate" {
				t.Errorf("1098-T status %q", base.Status)
			}
			found++
		}
	}
	if found != 3 {
		t.Errorf("found %d of 3 copied documents in %d", found, len(docs))
	}
	// the planning year figures, with estimated amounts
	next, err := e.Year(ctx, h, 2027, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !next.ResultBox.Planning || !strings.HasSuffix(next.ResultBox.Headline, " est.") || !next.Tables.Estimated {
		t.Errorf("2027 result box %+v tables %+v", next.ResultBox, next.Tables)
	}
	if next.Changes == nil || next.Changes.From != 2026 || next.Changes.Short {
		t.Errorf("2027 changes %+v", next.Changes)
	}
	// a second start is refused, and 2026 did not change
	if _, err := e.StartNextYear(ctx, h, 2026, NextYearRequest{}); apperr.As(err) == nil || apperr.As(err).Status != 409 {
		t.Errorf("second start: %v", err)
	}
	again, _ := e.Year(ctx, h, 2026, nil)
	if again.Totals != this.Totals {
		t.Error("starting next year changed this year")
	}
}

func TestStartNextYearBlankAndBadRaise(t *testing.T) {
	mgr := newStore(t)
	h := newFerrante(t, mgr)
	e := newEngine(mgr)
	ctx := context.Background()
	if _, err := e.StartNextYear(ctx, h, 2026, NextYearRequest{RaisePercent: 80}); apperr.As(err) == nil || apperr.As(err).Field != "raisePercent" {
		t.Errorf("raise of 80%%: %v", err)
	}
	if ok, _ := h.HasYear(ctx, 2027); ok {
		t.Fatal("a refused start left a year behind")
	}
	res, err := e.StartNextYear(ctx, h, 2026, NextYearRequest{Blank: true})
	if err != nil {
		t.Fatal(err)
	}
	if res.Estimates != 0 || res.Expected != 5 {
		t.Errorf("blank start %+v", res)
	}
	docs, _ := h.Documents(ctx, 2027)
	for _, d := range docs {
		var base model.DocBase
		json.Unmarshal(d.Data, &base)
		if base.Status != "expected" || strings.Contains(string(d.Data), `"box1":1`) {
			t.Errorf("blank document %s: %s", d.Label, d.Data)
		}
	}
}

func TestRoughNumbers(t *testing.T) {
	mgr := newStore(t)
	ctx := context.Background()
	id, err := mgr.Create(ctx, "Okafor household", 2026, "return")
	if err != nil {
		t.Fatal(err)
	}
	h, _ := mgr.Open(id)
	if _, err := h.PutSection(ctx, 0, "people", 0, json.RawMessage(ferrantePeople)); err != nil {
		t.Fatal(err)
	}
	if _, err := h.PutSection(ctx, 2026, "profile", 0, json.RawMessage(ferranteProfile)); err != nil {
		t.Fatal(err)
	}
	e := newEngine(mgr)
	empty, err := e.RoughNumbers(ctx, h, 2026, false)
	if err != nil || empty.From != "" {
		t.Fatalf("no rough numbers yet: %+v %v", empty, err)
	}
	rn := RoughNumbers{Wages: []PersonDollars{{"taxpayer", 152000}, {"spouse", 62880}}, Withheld: 32600, Interest: 2950, Dividends: 12848,
		Gains: 8922, Retirement: 8000, Mortgage: 8400, Taxes: 21100, CashGifts: 1700}
	res, err := e.SaveRoughNumbers(ctx, h, 2026, rn)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Words) != 9 || res.Words[0] != "Rough wages · Harold $152,000" || res.Words[4] != "Rough gains or losses $8,922" {
		t.Errorf("rough result words %q", res.Words)
	}
	// the wages and the withholding split between the two W-2s by wages
	if res.Box.Totals.Withheld != 32600 || res.Box.Status.Estimates < 2 {
		t.Errorf("withheld %d, estimates %d", res.Box.Totals.Withheld, res.Box.Status.Estimates)
	}
	saved, _ := h.Documents(ctx, 2026)
	if len(saved) != 7 {
		t.Fatalf("%d documents saved, want 7", len(saved))
	}
	for _, d := range saved {
		var base model.DocBase
		json.Unmarshal(d.Data, &base)
		if base.Status != "estimate" || base.Estimate == nil || base.Estimate.Method != "rough" || !strings.HasPrefix(d.Label, "Rough ") {
			t.Errorf("document %q: %s", d.Label, d.Data)
		}
		if d.Kind == "w2" {
			var w model.FormW2
			json.Unmarshal(d.Data, &w)
			if d.Owner == "taxpayer" && (w.Wages != 15200000 || w.FederalWithheld != 2306000 || w.SocialSecurityWages != 15200000 || w.MedicareTax != 220400) {
				t.Errorf("Harold's rough W-2 %+v", w)
			}
		}
	}
	got, err := e.RoughNumbers(ctx, h, 2026, false)
	if err != nil {
		t.Fatal(err)
	}
	if got.From != "rough" || got.Withheld != 32600 || got.Interest != 2950 || got.Gains != 8922 || got.Taxes != 21100 || got.CashGifts != 1700 || len(got.Wages) != 2 {
		t.Errorf("read back %+v", got)
	}
	// saving again replaces: interest cleared removes its document
	rn.Interest = 0
	rn.Withheld = 30000
	if _, err := e.SaveRoughNumbers(ctx, h, 2026, rn); err != nil {
		t.Fatal(err)
	}
	docs, _ := h.Documents(ctx, 2026)
	kinds := map[string]int{}
	for _, d := range docs {
		kinds[d.Kind]++
	}
	if kinds["1099int"] != 0 || kinds["w2"] != 2 || len(docs) != 6 {
		t.Errorf("documents after a second save: %v", kinds)
	}
	if got, _ := e.RoughNumbers(ctx, h, 2026, false); got.Withheld != 30000 {
		t.Errorf("withheld after resave %d", got.Withheld)
	}
	var verr *apperr.Error
	if _, err := e.SaveRoughNumbers(ctx, h, 2026, RoughNumbers{Wages: []PersonDollars{{"leo", 100}}}); !errors.As(err, &verr) || verr.Field != "wages.0.person" {
		t.Errorf("wages for a dependent: %v", err)
	}
}

func TestPayStubEstimate(t *testing.T) {
	mgr := newStore(t)
	h := newFerrante(t, mgr)
	e := newEngine(mgr)
	// Harold's stub from final-ux 3.4
	req := PayStubRequest{Person: "taxpayer", Stub: model.PayStub{PayDate: "2026-10-23", Frequency: "biweekly", YTDGross: 13707692,
		YTDFederalTax: 2056154, YTDRetirement: 846154, TakeHome: 400400}}
	est, err := e.PayStubEstimate(context.Background(), h, 2026, req)
	if err != nil {
		t.Fatal(err)
	}
	if est.PaychecksLeft != 4 || est.LeftWords != "Paychecks left in 2026: 4 (Nov 6 to Dec 18)" {
		t.Errorf("paychecks left %d %q", est.PaychecksLeft, est.LeftWords)
	}
	if r := roundDollars(est.W2.Box1); r < 151900 || r > 152100 {
		t.Errorf("box 1 %d, want about 152,000", r)
	}
	if !strings.HasPrefix(est.W2Words, "Projected W-2: box 1 ≈ 152,0") || !strings.Contains(est.W2Words, "code D ≈ 10,000") {
		t.Errorf("projected words %q", est.W2Words)
	}
	if est.Floor != 100000 || est.CarryPerCheck <= 0 || est.CarryWords == "" || len(est.Steps) == 0 {
		t.Errorf("carry %d %q floor %d steps %d", est.CarryPerCheck, est.CarryWords, est.Floor, len(est.Steps))
	}
	if _, err := e.PayStubEstimate(context.Background(), h, 2026, PayStubRequest{Person: "leo"}); apperr.As(err) == nil {
		t.Error("a pay stub for a dependent was accepted")
	}
	bad := req
	bad.Stub.PayDate = "2025-10-23"
	if _, err := e.PayStubEstimate(context.Background(), h, 2026, bad); apperr.As(err) == nil || apperr.As(err).Field != "stub.payDate" {
		t.Errorf("a 2025 pay date for 2026: %v", err)
	}
}

func TestTaxTables(t *testing.T) {
	t26, err := Tables(2026)
	if err != nil {
		t.Fatal(err)
	}
	// final-ux 3.9, word for word
	if t26.Status != "final" || t26.Header != "2026 · amounts final (Revenue Procedure 2025-32, Notice 2025-67, Revenue Procedure 2025-19) · forms: IRS drafts · checked Nov 1, 2026" || len(t26.Entries) < 50 || len(t26.Sources) < 5 || len(t26.Paychecks) == 0 {
		t.Errorf("2026 tables: %q, %d entries, %d sources, %d paycheck amounts", t26.Header, len(t26.Entries), len(t26.Sources), len(t26.Paychecks))
	}
	for _, en := range t26.Entries {
		if en.Source == "" || en.Status == "" || en.Label == "" {
			t.Errorf("entry %+v", en)
			break
		}
	}
	// the health savings account limits come with their source
	var hsa bool
	for _, en := range t26.Entries {
		if en.Path == "hsa.limits" && en.Title == "Revenue Procedure 2025-19" && en.Label == "Health savings accounts: contribution limits" {
			hsa = true
		}
	}
	var rp bool
	for _, s := range t26.Sources {
		if s.Title == "Revenue Procedure 2025-19" && s.URL == "https://www.irs.gov/pub/irs-drop/rp-25-19.pdf" {
			rp = true
		}
	}
	if !hsa || !rp {
		t.Errorf("2026 HSA limits listed %v, Revenue Procedure 2025-19 listed %v", hsa, rp)
	}
	t27, err := Tables(2027)
	if err != nil {
		t.Fatal(err)
	}
	if t27.Status != "estimate" || t27.Header != "2027 · The IRS hasn't published most 2027 amounts (checked Nov 1, 2026). SerieX uses estimates made from the 2026 amounts, marked est. everywhere. Already published: HSA limits (Revenue Procedure 2026-24)." {
		t.Errorf("2027 tables %q %q", t27.Status, t27.Header)
	}
	if _, err := Tables(2024); apperr.As(err) == nil || apperr.As(err).Status != 404 {
		t.Errorf("2024: %v", err)
	}
}

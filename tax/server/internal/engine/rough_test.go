package engine

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"seriextax/internal/apperr"
	"seriextax/internal/model"
)

// TestRoughNumbersKeepRealDetails: rough numbers replace only the rows they
// wrote. A real state income tax in Details and a real estimated payment
// dated December 31 stay whatever the dialog sends.
func TestRoughNumbersKeepRealDetails(t *testing.T) {
	mgr := newStore(t)
	h := newFerrante(t, mgr)
	e := newEngine(mgr)
	ctx := context.Background()
	put := func(name, data string) {
		t.Helper()
		sec, err := h.Section(ctx, 2026, name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := h.PutSection(ctx, 2026, name, sec.Rev, json.RawMessage(data)); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
	}
	put("itemized", `{"stateIncomeTax":400000,"other":[]}`)
	put("estimates", `{"payments":[{"date":"2026-12-31","amount":300000,"status":"paid","paidBy":"joint"}]}`)
	sections := func() (model.Itemized, model.Estimates) {
		t.Helper()
		var it model.Itemized
		var es model.Estimates
		s1, _ := h.Section(ctx, 2026, "itemized")
		s2, _ := h.Section(ctx, 2026, "estimates")
		json.Unmarshal(s1.Data, &it)
		json.Unmarshal(s2.Data, &es)
		return it, es
	}

	rn, err := e.RoughNumbers(ctx, h, 2026, false)
	if err != nil {
		t.Fatal(err)
	}
	if rn.Taxes != 0 || rn.Estimated != 0 || rn.From != "" || rn.DetailsTaxes != 4000 || rn.DetailsEstimated != 3000 {
		t.Errorf("before any rough numbers: %+v", rn)
	}
	// the reviewer's case: only interest typed
	if _, err := e.SaveRoughNumbers(ctx, h, 2026, RoughNumbers{Interest: 100}); err != nil {
		t.Fatal(err)
	}
	it, es := sections()
	if it.StateIncomeTax != 400000 || len(es.Payments) != 1 || es.Payments[0].Amount != 300000 || es.Payments[0].Status != "paid" {
		t.Fatalf("real details changed: itemized %+v estimates %+v", it, es)
	}

	// rough taxes and an estimated payment go into their own rows
	res, err := e.SaveRoughNumbers(ctx, h, 2026, RoughNumbers{Interest: 100, Taxes: 2000, Estimated: 500})
	if err != nil {
		t.Fatal(err)
	}
	it, es = sections()
	if it.StateIncomeTax != 400000 || len(es.Payments) != 2 {
		t.Fatalf("after rough taxes: itemized %+v estimates %+v", it, es)
	}
	var rough model.EstimatedPayment
	for _, p := range es.Payments {
		if p.Status == "planned" {
			rough = p
		}
	}
	if rough.Date != "2026-12-31" || rough.Amount != 50000 || rough.PaidBy != "joint" {
		t.Errorf("rough payment %+v", rough)
	}
	if !strings.Contains(strings.Join(res.Words, "|"), "Rough property tax and state income tax $2,000") ||
		!strings.Contains(strings.Join(res.Words, "|"), "Rough estimated tax paid $500") {
		t.Errorf("words %q", res.Words)
	}
	// the rough 1098 holds the taxes, marked rough
	docs, _ := h.Documents(ctx, 2026)
	var found bool
	for _, d := range docs {
		if d.Label == "Rough property tax and state income tax" {
			var b model.Form1098
			json.Unmarshal(d.Data, &b)
			found = b.PropertyTax == 200000 && b.Interest == 0 && b.Status == model.StatusEstimate && b.Estimate != nil && b.Estimate.Method == "rough"
		}
	}
	if !found {
		t.Errorf("no rough 1098 with the taxes")
	}
	got, err := e.RoughNumbers(ctx, h, 2026, false)
	if err != nil {
		t.Fatal(err)
	}
	if got.From != "rough" || got.Taxes != 2000 || got.Estimated != 500 || got.DetailsTaxes != 4000 || got.DetailsEstimated != 3000 || got.Interest != 100 {
		t.Errorf("read back %+v", got)
	}
	// the rough payment counts as an estimate ("so far")
	if !res.Box.ResultBox.SoFar || res.Box.Status.Estimates < 2 {
		t.Errorf("rough numbers aren't estimates: %+v", res.Box.Status)
	}
	// clearing the rough boxes removes only the rough rows
	if _, err := e.SaveRoughNumbers(ctx, h, 2026, RoughNumbers{}); err != nil {
		t.Fatal(err)
	}
	it, es = sections()
	if it.StateIncomeTax != 400000 || len(es.Payments) != 1 || es.Payments[0].Status != "paid" {
		t.Errorf("after clearing: itemized %+v estimates %+v", it, es)
	}
	docs, _ = h.Documents(ctx, 2026)
	for _, d := range docs {
		if strings.HasPrefix(d.Label, "Rough") {
			t.Errorf("rough document left: %s", d.Label)
		}
	}
	if len(docs) != len(ferranteDocs) {
		t.Errorf("%d documents, want the %d real ones", len(docs), len(ferranteDocs))
	}
}

// TestRoughNumbersRefusedWritesNothing: a refused box writes nothing (the
// wages before it included) and answers with the dialog's own field; tax
// withheld without wages goes on the rough retirement payout; rough wages next
// to a real W-2 say so.
func TestRoughNumbersRefusedWritesNothing(t *testing.T) {
	mgr := newStore(t)
	h := newFerrante(t, mgr)
	e := newEngine(mgr)
	ctx := context.Background()
	count := func() int {
		t.Helper()
		ds, err := h.Documents(ctx, 2026)
		if err != nil {
			t.Fatal(err)
		}
		return len(ds)
	}
	before := count()
	for _, c := range []struct {
		rn    RoughNumbers
		field string
	}{
		{RoughNumbers{Wages: []PersonDollars{{"spouse", 50000}}, Interest: -5}, "interest"},
		{RoughNumbers{Wages: []PersonDollars{{"spouse", 50000}}, CashGifts: -1}, "cashGifts"},
		{RoughNumbers{Wages: []PersonDollars{{"spouse", -1}}}, "wages.0.amount"},
		{RoughNumbers{Wages: []PersonDollars{{"spouse", 100}, {"spouse", 200}}}, "wages.1.person"},
		{RoughNumbers{Interest: 100, Business: -3000}, "business"},
		{RoughNumbers{Interest: 100, Withheld: 900}, "withheld"},
	} {
		_, err := e.SaveRoughNumbers(ctx, h, 2026, c.rn)
		ae := apperr.As(err)
		if ae == nil || ae.Field != c.field || ae.Status != 400 {
			t.Errorf("%+v: %v, want a 400 for field %q", c.rn, err, c.field)
		}
		if n := count(); n != before {
			t.Errorf("%+v was refused but wrote %d documents", c.rn, n-before)
		}
	}
	// withheld tax without wages goes on the rough retirement payout
	res, err := e.SaveRoughNumbers(ctx, h, 2026, RoughNumbers{Retirement: 20000, Withheld: 2000})
	if err != nil {
		t.Fatal(err)
	}
	rn, err := e.RoughNumbers(ctx, h, 2026, false)
	if err != nil || rn.Withheld != 2000 || rn.Retirement != 20000 {
		t.Errorf("withheld without wages: %+v %v", rn, err)
	}
	if len(res.Notes) != 1 || !strings.Contains(res.Notes[0], "Rough retirement payouts counts on top of Meridian Brokerage statement") {
		t.Errorf("notes %q", res.Notes)
	}
	// rough wages next to Harold's real W-2 say so
	res, err = e.SaveRoughNumbers(ctx, h, 2026, RoughNumbers{Wages: []PersonDollars{{"taxpayer", 1000}}})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Notes) != 1 || res.Notes[0] != "Rough wages · Harold counts on top of W-2 Brightline Logistics, already entered. Clear the rough amount if it is the same money." {
		t.Errorf("notes %q", res.Notes)
	}
}

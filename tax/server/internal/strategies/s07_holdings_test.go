package strategies

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"seriextax/internal/engine"
	"seriextax/internal/model"
)

// TestB7bOffers runs every catalog offer of S07 to S13 alone through
// Evaluate on households that reach their different fits: the Ferrante
// household with investments, bills and a gift to come; the same itemizing;
// the retirees; the freelancer. No errors, no null lists in the JSON, a
// waterfall that adds up, and a card that doesn't fit changes nothing.
func TestB7bOffers(t *testing.T) {
	fixtures := map[string]*fxData{
		"Ferrante":  withDecemberGift(withBill(withInvestments(ferrante()), propertyBill), "100000"),
		"itemizing": withDecemberGift(withBill(withInvestments(itemizing(ferrante())), propertyBill), "300000"),
		"retirees":  retirees(),
		"freelancer": func() *fxData {
			d := freelancer()
			d.sections["planning"] = strings.Replace(d.sections["planning"], `"plannedGifts":0`, `"plannedGifts":50000`, 1)
			return d
		}(),
	}
	for name, d := range fixtures {
		fx := newFixture(t, d)
		env := mustEnv(t, fx)
		if _, err := fx.eng.Prepare(fx.ctx, fx.h, fx.year, nil); err != nil {
			t.Fatal(err)
		}
		cat := fx.catalog(t)
		listed := map[string]bool{}
		for _, g := range cat.Groups {
			for _, e := range g.Entries {
				listed[e.Type] = true
			}
		}
		for _, typ := range []string{"s07", "s08", "s09", "s10", "s11", "s12", "s13"} {
			if !listed[typ] {
				t.Errorf("%s: %s isn't in the catalog's groups", name, typ)
			}
			for i, o := range Lookup(typ).Offers(env) {
				p := plan(model.Strategy{ID: "x", Type: typ, Enabled: true, Params: Encode(o.Params)})
				res, err := Evaluate(fx.ctx, fx.eng, fx.h, fx.year, engine.PlanRequest{Name: "Test", Plan: p})
				if err != nil {
					t.Errorf("%s %s offer %d: %v", name, typ, i, err)
					continue
				}
				waterfallAddsUp(t, res)
				c := card(t, res, "x")
				if c.Fit.State != o.Fit && !(o.Fit == "fits" && c.Fit.State == "fits") && !(o.Fit == "doesntFit" && typ == "s10" && c.Fit.State == "fits") {
					t.Errorf("%s %s offer %d: the catalog says %s (%s), the card %s (%s)", name, typ, i, o.Fit, o.Why, c.Fit.State, c.Fit.Reason)
				}
				if (c.Fit.State == "doesntFit" || c.Fit.State == "tooLate") && (c.InPlan.Tax != 0 || c.How != "" || c.TwoYears != nil || len(c.InPlan.Cash) != 0) {
					t.Errorf("%s %s offer %d doesn't fit but moves: %+v %q", name, typ, i, c.InPlan, c.How)
				}
				if c.Fit.State == "fits" && (c.How == "" || c.Room == "" || c.Deadline == nil || len(c.Details.Rules) == 0 || c.Details.WhatHappens == "" ||
					c.Details.MoneyMoves == "" || c.Details.Watch == "" || c.Details.WorthItWhen == "") {
					t.Errorf("%s %s offer %d: card parts missing: %+v", name, typ, i, c)
				}
				b, _ := json.Marshal(res)
				if strings.Contains(string(b), "null") {
					t.Errorf("%s %s offer %d: a null in %s", name, typ, i, firstNullIn(b))
				}
				for _, r := range c.Details.Rules {
					if r.Text == "" || r.Source == "" || r.URL == "" || r.Checked == "" {
						t.Errorf("%s %s: rule without its source %+v", name, typ, r)
					}
				}
			}
		}
	}
}

func firstNullIn(b []byte) string {
	s := string(b)
	i := strings.Index(s, "null")
	return s[max(0, i-80):min(len(s), i+10)]
}

// TestB7bFollowUps: before Dec 31 the in-year moves are open with what to do;
// after the year the papers show what was done.
func TestB7bFollowUps(t *testing.T) {
	fx := newFixture(t, withDecemberGift(withInvestments(ferrante()), "100000"))
	sid := fx.save(t, "Max savings", plan(strategy("l", "s07", map[string]any{"amount": 11000}), strategy("b", "s09", map[string]any{})))
	fu, err := FollowUp(fx.ctx, fx.eng, fx.h, fx.year, sid)
	if err != nil {
		t.Fatal(err)
	}
	words := map[string]engine.FollowItem{}
	for _, it := range fu.Items {
		words[it.Strategy] = it
	}
	if l := words["l"]; l.State != "open" || l.Words != "Losses: sell investments with $11,000 of losses by Dec 31, 2026" {
		t.Errorf("losses before Dec 31: %+v", l)
	}
	if b := words["b"]; b.State != "open" || b.Words != "Gifts given early: give $1,700 of 2027's gifts by Dec 31, 2026" {
		t.Errorf("gifts before Dec 31: %+v", b)
	}
	// February 2027: the 1099-B shows $9,300 of losses; Details show $4,400 of cash gifts
	if _, err := fx.h.AddDocument(fx.ctx, 2026, "1099b", "1099-B Meridian Brokerage (2)", "joint", json.RawMessage(`{"status":"paper","issuerName":"Meridian Brokerage",
	 "sales":[{"form8949Box":"D","description":"Total International Index Fund","term":"long","proceeds":3300000,"costBasis":4230000,"basisReported":true}],
	 "statementProceeds":3300000,"statementCostBasis":4230000}`)); err != nil {
		t.Fatal(err)
	}
	sec, err := fx.h.Section(fx.ctx, 2026, "charity")
	if err != nil {
		t.Fatal(err)
	}
	body := strings.Replace(string(sec.Data), `"gifts":[`, `"gifts":[{"id":"g10","organization":"Oregon Food Bank","date":"2026-12-28","kind":"cash","amount":170000},`, 1)
	if body == string(sec.Data) {
		t.Fatalf("charity section %s", sec.Data)
	}
	if _, err := fx.h.PutSection(fx.ctx, 2026, "charity", sec.Rev, json.RawMessage(body)); err != nil {
		t.Fatal(err)
	}
	later := fx.at(time.Date(2027, time.February, 20, 9, 0, 0, 0, time.Local))
	fu, err = FollowUp(later.ctx, later.eng, later.h, later.year, sid)
	if err != nil {
		t.Fatal(err)
	}
	for _, it := range fu.Items {
		words[it.Strategy] = it
	}
	if l := words["l"]; l.State != "partly" || l.Words != "Losses: planned $11,000 · the 1099-B shows $9,300 · partly done" {
		t.Errorf("losses after the year: %+v", l)
	}
	if b := words["b"]; b.State != "done" || b.Words != "Gifts given early: planned $1,700 more · Details show $4,400 of cash gifts for 2026 · done ✓" {
		t.Errorf("gifts after the year: %+v", b)
	}
}

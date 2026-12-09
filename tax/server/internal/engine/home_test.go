package engine

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"seriextax/internal/apperr"
	"seriextax/internal/model"
)

// TestHome: the household overview of final-ux 3.3 for the Ferrantes, with
// last year filed elsewhere and a chosen plan.
func TestHome(t *testing.T) {
	mgr := newStore(t)
	h := newFerrante(t, mgr)
	e := newEngine(mgr)
	ctx := context.Background()
	if _, err := h.AddYear(ctx, 2025, "prior"); err != nil {
		t.Fatal(err)
	}
	if _, err := h.PutSection(ctx, 2026, "prior", 0, json.RawMessage(`{"agi":23410000,"totalTax":2930000,"itemized":false,
		"iraBasis":[{"person":"spouse","traditional":0,"rothContributions":0,"rothConversions":0}],"charityCarryovers":[]}`)); err != nil {
		t.Fatal(err)
	}
	home, err := e.Home(ctx, h)
	if err != nil {
		t.Fatal(err)
	}
	if home.Headline != "60 days left to make changes for 2026" || home.Start {
		t.Errorf("headline %q start %v", home.Headline, home.Start)
	}
	if len(home.Cards) != 3 {
		t.Fatalf("cards %+v", home.Cards)
	}
	c26, c27, c25 := home.Cards[0], home.Cards[1], home.Cards[2]
	if c26.Year != 2026 || c26.Title != "2026 return · in progress" || c26.State != "inProgress" || c26.Box == nil ||
		!strings.HasPrefix(c26.Box.ResultBox.Headline, "Refund so far $") || c26.Documents != "Documents 5 of 5 · 1 estimate" ||
		c26.Button.Action != "open" || c26.Button.Step != "return" || c26.Button.Label != "Continue: Return →" {
		t.Errorf("2026 card %+v", c26)
	}
	if c27.Year != 2027 || c27.Title != "2027 · planning only, est." || c27.State != "notSetUp" || c27.Body != "Not set up yet" ||
		c27.Button.Label != "Start 2027 from 2026…" || c27.Button.Action != "startNextYear" || c27.Button.Year != 2026 {
		t.Errorf("2027 card %+v", c27)
	}
	if c25.Year != 2025 || c25.Title != "2025 · last year" || c25.State != "prior" || c25.Body != "8 numbers from the return filed elsewhere" ||
		c25.Box == nil || c25.Box.ResultBox.State != "prior" || c25.Box.ResultBox.Second != "Total tax $29,300" {
		t.Errorf("2025 card %+v / %+v", c25, c25.Box)
	}
	// findings aren't built yet: Needs you comes from the status items
	if !containsString(home.Pending, "findings") || len(home.NeedsYou) != 2 || home.NeedsYou[0].Kind != "waiting" || home.NeedsYou[1].Kind != "check" {
		t.Errorf("pending %v needs you %+v", home.Pending, home.NeedsYou)
	}
	if home.Next == nil || home.Next.From != "status" || home.Next.Button != "Answer" || home.Next.Target == nil || home.Next.Target.Kind != "document" {
		t.Errorf("next %+v", home.Next)
	}
	ids := map[string]PlanStep{}
	for _, s := range home.ComingUp.Steps {
		ids[s.ID] = s
	}
	harold := docID(t, h, 2026, "W-2 Brightline Logistics")
	rep := ids[fmt.Sprintf("replace:doc:%d", harold)]
	if rep.When != "Early Feb" || rep.Date != "2027-02-01" || rep.Text != "Harold's W-2: replace the estimate with the real form" || rep.DaysLeft != 92 {
		t.Errorf("replace step %+v", rep)
	}
	if es := ids["estimate:2026:4"]; es.Date != "2027-01-15" || es.When != "Jan 15, 2027" || es.Kind != "payment" || es.Text == "" {
		t.Errorf("estimated payment step %+v", es)
	}
	if f := ids["file:2026"]; f.Date != "2027-04-15" || f.Text != "File the 2026 return" || f.Kind != "filing" {
		t.Errorf("filing step %+v", f)
	}
	if home.ComingUp.Title != "Coming up" || home.ComingUp.Year != 2026 {
		t.Errorf("coming up %+v", home.ComingUp)
	}
	for i := 1; i < len(home.ComingUp.Steps); i++ {
		if home.ComingUp.Steps[i-1].Date > home.ComingUp.Steps[i].Date {
			t.Errorf("steps out of date order: %+v", home.ComingUp.Steps)
		}
	}

	// mark a step done, then undo it
	marked, err := e.MarkStep(ctx, h, 2026, "file:2026", true)
	if err != nil {
		t.Fatal(err)
	}
	var done string
	for _, s := range marked.ComingUp.Steps {
		if s.ID == "file:2026" {
			done = s.Done
		}
	}
	if done != "2026-11-01" {
		t.Errorf("marked step done %q", done)
	}
	unmarked, err := e.MarkStep(ctx, h, 2026, "file:2026", false)
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range unmarked.ComingUp.Steps {
		if s.ID == "file:2026" && s.Done != "" {
			t.Errorf("step still done after undo")
		}
	}
	if _, err := e.MarkStep(ctx, h, 2026, "Bad Id!", true); apperr.As(err) == nil || apperr.As(err).Field != "sid" {
		t.Errorf("a bad step id: %v", err)
	}

	// a chosen plan of "what if" facts gives the card its plan line; one
	// with strategies waits for the strategies track
	bonus := `{"notes":"","strategies":[{"id":"w1","type":"s19","enabled":true,"params":{"kind":"wages","person":"taxpayer","amount":100000,"label":"Bonus"}}]}`
	sc, err := h.AddScenario(ctx, 2026, "Bonus", json.RawMessage(bonus))
	if err != nil {
		t.Fatal(err)
	}
	choose := func(id int64) {
		t.Helper()
		sec, _ := h.Section(ctx, 2026, model.SectionPlanning)
		raw := fmt.Sprintf(`{"chosenPlan":"%d","takeHomeFloor":0,"investments":[],"retirementBalances":[],"priorSocialSecurityWages":[],"plannedGifts":0,"unpaidBills":[],"stepsDone":{}}`, id)
		if _, err := h.PutSection(ctx, 2026, model.SectionPlanning, sec.Rev, json.RawMessage(raw)); err != nil {
			t.Fatal(err)
		}
	}
	choose(sc.ID)
	home, err = e.Home(ctx, h)
	if err != nil {
		t.Fatal(err)
	}
	if p := home.Cards[0].Plan; !strings.HasPrefix(p, "With Bonus ★: ") || home.ComingUp.Plan != "Bonus ★" ||
		home.ComingUp.Title != "Coming up · from your chosen plan, Bonus ★" || containsString(home.Pending, "plans") {
		t.Errorf("plan line %q, coming up %q %q, pending %v", p, home.ComingUp.Plan, home.ComingUp.Title, home.Pending)
	}
	s01 := `{"notes":"","strategies":[{"id":"s1","type":"s01","enabled":true,"params":{"person":"taxpayer","amount":14500}}]}`
	sc2, err := h.AddScenario(ctx, 2026, "Max savings", json.RawMessage(s01))
	if err != nil {
		t.Fatal(err)
	}
	choose(sc2.ID)
	home, err = e.Home(ctx, h)
	if err != nil {
		t.Fatal(err)
	}
	if home.Cards[0].Plan != "" || !containsString(home.Pending, "plans") || !containsString(home.Pending, "planSteps") {
		t.Errorf("a plan that needs the strategies track: %q pending %v", home.Cards[0].Plan, home.Pending)
	}
}

// TestLastYearNumbers: typed, then figured from last year's return in the
// file.
func TestLastYearNumbers(t *testing.T) {
	mgr := newStore(t)
	h := newFerrante(t, mgr)
	e := newEngine(mgr)
	ctx := context.Background()
	res, err := e.Year(ctx, h, 2026, nil)
	if err != nil {
		t.Fatal(err)
	}
	if ly := res.LastYear; ly.Year != 2025 || ly.From != "" || len(ly.Rows) < 8 || !strings.HasPrefix(ly.Words, "Not filled in yet") {
		t.Errorf("nothing yet: %+v", ly)
	}
	if _, err := h.PutSection(ctx, 2026, "prior", 0, json.RawMessage(`{"agi":23410000,"totalTax":2930000,"itemized":true,"stateIncomeTaxDeducted":1050000,
		"shortTermLossCarryover":-150000,"iraBasis":[{"person":"spouse","traditional":420000,"rothContributions":0,"rothConversions":0}],"charityCarryovers":[]}`)); err != nil {
		t.Fatal(err)
	}
	res, err = e.Year(ctx, h, 2026, nil)
	if err != nil {
		t.Fatal(err)
	}
	rows := map[string]LastYearRow{}
	for _, r := range res.LastYear.Rows {
		rows[r.ID] = r
	}
	if res.LastYear.From != "typed" || rows["agi"].Amount != 234100 || rows["agi"].From != "typed" || rows["agi"].Src != "prior:agi" ||
		rows["totalTax"].Amount != 29300 || rows["shortTermLoss"].Amount != 1500 || rows["longTermLoss"].Known ||
		rows["itemized"].Text != "Yes, and deducted state income tax" || rows["itemized"].Amount != 10500 ||
		rows["iraBasis"].Amount != 4200 || rows["iraBasis"].Person != "spouse" || !strings.HasSuffix(rows["iraBasis"].Label, "Maria") {
		t.Errorf("typed: %+v", res.LastYear)
	}
	if _, ok := res.Sources[rows["agi"].Src]; !ok {
		t.Errorf("the AGI source %s is not in sources", rows["agi"].Src)
	}
	// with last year's return in the file, the numbers come from it
	if _, err := h.AddYear(ctx, 2025, "return"); err != nil {
		t.Fatal(err)
	}
	if _, err := h.PutSection(ctx, 2025, "profile", 0, json.RawMessage(ferranteProfile)); err != nil {
		t.Fatal(err)
	}
	if _, err := h.AddDocument(ctx, 2025, "w2", "W-2 Brightline Logistics", "taxpayer", json.RawMessage(`{"status":"paper","issuerName":"Brightline Logistics",
		"box1":14630000,"box2":2200000,"box3":15840000,"box4":982080,"box5":15840000,"box6":229680,"retirementPlan":true}`)); err != nil {
		t.Fatal(err)
	}
	res, err = e.Year(ctx, h, 2026, nil)
	if err != nil {
		t.Fatal(err)
	}
	rows = map[string]LastYearRow{}
	for _, r := range res.LastYear.Rows {
		rows[r.ID] = r
	}
	if res.LastYear.From != "return" || res.LastYear.Words != "Filled in from your 2025 return in this file." || rows["agi"].From != "return" ||
		!strings.HasPrefix(rows["agi"].Src, "lastyear:f1040:") || rows["agi"].Amount != 146300 {
		t.Errorf("from the return: %+v", res.LastYear)
	}
}

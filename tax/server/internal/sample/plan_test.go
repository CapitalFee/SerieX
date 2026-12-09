package sample_test

// The sample's "Max savings ★" plan (plan.go) through the real HTTP server
// (newServer in ferrante_test.go: the real router behind the request guard,
// the engine with the strategies, "today" Nov 1, 2026), compared with the
// design: the Plan step of final-ux 3.7 and its cards (section 6), the plan's
// column and the "Roth idea" column of Compare (8.2), Home (3.3), and the
// answers of Find the best plan (7). Where a number differs from the design,
// the calculator and the IRS rules are right; the reason is written next to
// it and logged.

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"seriextax/internal/engine"
	"seriextax/internal/model"
	"seriextax/internal/sample"
	"seriextax/internal/store"
)

// The reasons for the numbers that differ from the design.
const (
	// payrollMethod: the design takes Harold's last 4 paychecks to withhold
	// 22% of the $14,500 less ($3,190). Payroll withholds by the percentage
	// method, which figures each paycheck as if the whole year were paid at
	// that rate: the $3,625 a paycheck takes his yearly pay from $151,999.90
	// to $57,749.90, down through the 24%, 22% and 12% rows, so withholding
	// falls by $787.08 a paycheck, $3,148.32 in all (TestMaxSavingsWithholding
	// works it out from Publication 15-T), while the year's tax falls by the
	// full 22%. The refund grows $42 more than the design says.
	payrollMethod = "withholding falls $3,148.32 by the Publication 15-T percentage method, not the design's 22% guess of $3,190"
	// lossStop: the design's gains are $8,922 (the sale's cents added before
	// rounding); Schedule D rounds by column, so the return's are $8,923 and
	// the card's stop "+ $3,000 of other income" is at $11,923.
	lossStop = "the losses that cancel the return's $8,923 of gains (Schedule D rounds by column) and $3,000 of other income"
	// offAlone: an off card is measured on its own, where the $20,000 also
	// brings $428 of the 3.8% tax on investment income; the design shows its
	// cost on top of the three cards above it ($4,400).
	offAlone = "an off card shows its cost on its own; on top of the plan it costs $4,400 (checked in the Roth idea)"
	// whose: the words name whose 401(k) it is.
	whose = "the words name whose 401(k) it is"
)

// diff is one number of the design next to the one the server gives.
type diff struct {
	what         string
	design, want int64
	got          int64
	why          string
}

func checkDiffs(t *testing.T, rows []diff) {
	t.Helper()
	for _, r := range rows {
		if r.got != r.want {
			t.Errorf("%s = %d, want %d (design %d)", r.what, r.got, r.want, r.design)
		}
		if r.design != r.want {
			t.Logf("%-44s design %7d, server %7d: %s", r.what, r.design, r.want, r.why)
		}
	}
}

// words is one sentence of the design next to the one the server gives.
type words struct {
	what, design, want, got, why string
}

func checkWords(t *testing.T, rows []words) {
	t.Helper()
	for _, r := range rows {
		if r.got != r.want {
			t.Errorf("%s = %q, want %q", r.what, r.got, r.want)
		}
		if r.design != r.want {
			t.Logf("%s: design %q, server %q: %s", r.what, r.design, r.want, r.why)
		}
	}
}

// samplePlan builds the sample and returns its paths and its saved plan.
func samplePlan(t *testing.T, s *server) (h, y string, plan store.Scenario) {
	t.Helper()
	var hh store.Summary
	s.want(201, "POST", "/api/households/sample", map[string]any{}, &hh)
	h = "/api/h/" + hh.ID
	y = h + "/y/2026"
	var b bundle
	s.want(200, "GET", y, nil, &b)
	if len(b.Scenarios) != 1 {
		t.Fatalf("%d plans, want 1 (Max savings)", len(b.Scenarios))
	}
	return h, y, b.Scenarios[0]
}

func TestMaxSavingsPlan(t *testing.T) {
	s := newServer(t)
	h, y, plan := samplePlan(t, s)
	id := plan.ID

	t.Run("saved as the chosen plan", func(t *testing.T) {
		if plan.Name != sample.PlanName || sample.PlanName != "Max savings" {
			t.Errorf("plan name %q", plan.Name)
		}
		var sec store.Section
		s.want(200, "GET", y+"/sections/planning", nil, &sec)
		if pl := decode[model.Planning](t, sec.Data); pl.ChosenPlan != fmt.Sprint(id) || pl.PlannedGifts != 1_700_00 || len(pl.Investments) != 4 {
			t.Errorf("planning details: chosen %q (plan %d), planned gifts %d, %d investments", pl.ChosenPlan, id, pl.PlannedGifts, len(pl.Investments))
		}
		// "Max savings ★ · 3 on · 2 off", in the design's stack order, with
		// the params internal/strategies documents.
		body := decode[model.Scenario](t, plan.Data)
		want := []struct {
			id, typ string
			on      bool
			params  string
		}{
			{"harold-401k", "s01", true, `{"amount":14500,"person":"taxpayer"}`},
			{"losses", "s07", true, `{"amount":11923}`},
			{"maria-hsa", "s04", true, `{"amount":3750,"person":"spouse","route":"direct"}`},
			{"gifts-2027", "s09", false, `{"amount":1700}`},
			{"maria-roth", "s06", false, `{"amount":20000,"person":"spouse"}`},
		}
		if len(body.Strategies) != len(want) {
			t.Fatalf("%d strategies, want %d", len(body.Strategies), len(want))
		}
		for i, w := range want {
			st := body.Strategies[i]
			if st.ID != w.id || st.Type != w.typ || st.Enabled != w.on || string(st.Params) != w.params {
				t.Errorf("strategy %d: %s %s on=%v %s, want %+v", i, st.ID, st.Type, st.Enabled, st.Params, w)
			}
		}
	})

	var pr engine.PlanResult
	s.want(200, "POST", y+"/plans/evaluate", map[string]any{"scenario": id}, &pr)

	t.Run("plan step (final-ux 3.7)", func(t *testing.T) {
		band := pr.Plan
		if band.ID != id || band.Name != "Max savings" || !band.Chosen || band.Unsaved ||
			band.Band != "PLAN · Max savings ★ — a what-if, not your return." || len(band.Moves) != 3 {
			t.Errorf("plan band %+v", band)
		}
		if len(pr.Cards) != 5 || len(pr.Pending) != 0 {
			t.Fatalf("%d cards, pending %v", len(pr.Cards), pr.Pending)
		}
		k401, losses, hsa, gifts, roth := pr.Cards[0], pr.Cards[1], pr.Cards[2], pr.Cards[3], pr.Cards[4]
		titles := []string{"Put more into Harold's 401(k)", "Sell investments that lost value", "Fill up the health savings account (HSA)",
			"Give 2027's gifts in 2026", "Move Maria's IRA money to a Roth IRA (Roth conversion)"}
		on := 0
		for i, c := range pr.Cards {
			if c.Title != titles[i] || c.Fit.State != "fits" {
				t.Errorf("card %d: %q, fit %+v", i, c.Title, c.Fit)
			}
			if c.Enabled {
				on++
			}
		}
		if on != 3 || !k401.Enabled || !losses.Enabled || !hsa.Enabled {
			t.Errorf("%d cards on, want the first 3", on)
		}

		// Each card's saving, measured on top of the cards above it, and on
		// its own: the cards don't share a bracket edge, so both agree.
		r := pr.Result
		checkDiffs(t, []diff{
			{"401(k) saving in the plan", 3190, 3190, -k401.InPlan.Tax, ""},
			{"401(k) saving on its own", 3190, 3190, -k401.OnItsOwn.Tax, ""},
			{"losses saving in the plan", 1998, 1998, -losses.InPlan.Tax, ""},
			{"losses saving on its own", 1998, 1998, -losses.OnItsOwn.Tax, ""},
			{"HSA saving in the plan", 825, 825, -hsa.InPlan.Tax, ""},
			{"HSA saving on its own", 825, 825, -hsa.OnItsOwn.Tax, ""},
			{"401(k): refund change", 0, 42, k401.InPlan.Refund, payrollMethod},
			{"401(k): change in withholding", -3190, -3148, k401.InPlan.Withholding, payrollMethod},
			{"401(k): take-home change", -11310, -11352, k401.InPlan.TakeHome, payrollMethod},
			{"losses: refund change", 1998, 1998, losses.InPlan.Refund, ""},
			{"HSA: refund change", 825, 825, hsa.InPlan.Refund, ""},
			{"losses typed", 11922, 11923, control(t, losses, "amount").Value, lossStop},
			{"401(k) typed", 14500, 14500, control(t, k401, "amount").Value, ""},
			{"HSA typed", 3750, 3750, control(t, hsa, "amount").Value, ""},
			{"HSA room", 3750, 3750, control(t, hsa, "amount").Max, ""},
			{"losses slider top", 18400, 18400, control(t, losses, "amount").Max, ""},
			{"Roth conversion, off, on its own", 4400, 4828, roth.OnItsOwn.Tax, offAlone},
			{"plan total tax", 24919, 24919, r.TotalTax, ""},
			{"plan saving", 6013, 6013, -r.TaxChange, ""},
			{"refund with this plan", 4491, 4533, r.AtFiling.Amount, payrollMethod},
			{"take-home change", -11310, -11352, r.TakeHome, payrollMethod},
			{"tax on the next $100", 22, 22, r.TaxOnNext100, ""},
		})
		checkWords(t, []words{
			{"401(k) headline", "Saves $3,190 in tax", "Saves $3,190 in tax", k401.Headline, ""},
			{"401(k) compare", "In this plan it saves $3,190. On its own it also saves $3,190.",
				"In this plan it saves $3,190. On its own it also saves $3,190.", k401.Compare, ""},
			{"401(k) money moves", "tax −$3,190 · his paychecks withhold about $3,190 less · refund +$0 · take-home −$11,310 ($2,828 from each paycheck, leaving about $1,177 of his $4,004; state tax not counted)",
				"tax −$3,190 · Harold's paychecks withhold $3,148 less · refund +$42 · take-home −$11,352 ($2,837.92 from each of 4 paychecks, leaving $1,166.08 of Harold's $4,004; state tax not counted) · no cash needed",
				k401.InPlan.Words, payrollMethod},
			{"losses headline", "Saves $1,998 in tax", "Saves $1,998 in tax", losses.Headline, ""},
			{"HSA headline", "Saves $825 · $3,750 of $3,750 room", "Saves $825 in tax", hsa.Headline,
				"the headline keeps the form \"Saves $X in tax\" (final-ux 1.3); the room is the card's Room line"},
			{"gifts headline (off)", "Saves $66 now, costs about $374 in 2027: not worth it over two years",
				"Saves $66 now, costs about $374 in 2027: not worth it over two years", gifts.Headline, ""},
			{"Roth conversion headline (off)", "Costs $4,400 in 2026 · kept to compare", "Costs $4,828 in 2026 · kept to compare", roth.Headline, offAlone},
			{"at filing", "Refund with this plan $4,491", "Refund with this plan $4,533", r.AtFiling.Headline, payrollMethod},
			{"at filing, against your return", "$2,823 more than your return", "$2,865 more than your return", r.AtFilingWords, payrollMethod},
			{"your 2026 tax", "$24,919 · $6,013 less", "$24,919 · $6,013 less", r.TaxWords, ""},
			{"your paychecks", "$11,310 less take-home ($14,500 more into 401(k))",
				"$11,352 less take-home ($14,500 more into Harold's 401(k))", r.TakeHomeWords, payrollMethod + "; " + whose},
			{"why the refund grows less", "Why the refund grows less than the tax falls: Harold's last 4 paychecks withhold about $3,190 less, so that part reaches you in pay.",
				"Why the refund grows less than the tax falls: Harold's last 4 paychecks withhold about $3,148 less, so that part reaches you in pay.", r.Sentence, payrollMethod},
		})
		// The design's card lines "Refund +$1,998 · no cash needed" and
		// "Refund +$825 · cash $3,750 by Apr 15", in the expanded card's words.
		if losses.InPlan.Words != "tax −$1,998 · refund +$1,998 · no cash needed" || len(losses.InPlan.Cash) != 0 {
			t.Errorf("losses money moves: %q", losses.InPlan.Words)
		}
		// Room: the $8,750 family limit and Maria's $1,000 catch-up, less
		// the $6,000 already in.
		if hsa.InPlan.Words != "tax −$825 · refund +$825 · cash $3,750 by Apr 15, 2027" ||
			!strings.Contains(hsa.Room, "$3,750") || !strings.Contains(hsa.Room, "$8,750 family limit") || !strings.Contains(hsa.Room, "$1,000 catch-up") {
			t.Errorf("HSA money moves %q, room %q", hsa.InPlan.Words, hsa.Room)
		}
		if len(r.Cash) != 1 || r.Cash[0].Amount != 3750 || r.Cash[0].By != "2027-04-15" || r.Cash[0].Words != "$3,750 by Apr 15, 2027" {
			t.Errorf("cash needed %+v, want $3,750 by Apr 15, 2027", r.Cash)
		}

		// The losses sit at the card's own stop and quick pick, worked out
		// by calculator runs from the return: the gains, then $3,000 more.
		var stops []string
		for _, st := range control(t, losses, "amount").Stops {
			stops = append(stops, fmt.Sprintf("%d %s", st.Amount, st.Label))
		}
		if got := strings.Join(stops, " · "); got != "8923 8,923: cancels your gains · 11923 11,923: + $3,000 of other income · 18400 all you have (the rest carries to 2027)" {
			t.Errorf("losses stops: %s", got)
		}
		if q := control(t, losses, "amount").QuickPicks; len(q) == 0 || q[0].Label != "All that lowers 2026 tax" || q[0].Amount != 11923 {
			t.Errorf("losses quick picks: %+v", q)
		}
		// The 401(k) is all the room, which Harold's paychecks can carry
		// (each keeps $1,166.08, above the $1,000 floor).
		if q := control(t, k401, "amount").QuickPicks; len(q) != 2 || q[0].Amount != 14500 || q[1].Amount != 14500 {
			t.Errorf("401(k) quick picks: %+v", q)
		}
		if d := k401.Deadline; d == nil || d.Date != "2026-11-06" || d.DaysLeft != 5 {
			t.Errorf("401(k) deadline %+v, want Nov 6, 5 days left", d)
		}
		if d := losses.Deadline; d == nil || d.Date != "2026-12-31" || d.DaysLeft != 60 {
			t.Errorf("losses deadline %+v, want Dec 31, 60 days left", d)
		}
		if d := hsa.Deadline; d == nil || d.Date != "2027-04-15" || d.DaysLeft != 165 {
			t.Errorf("HSA deadline %+v, want Apr 15, 2027, 165 days left", d)
		}
		// Giving 2027's gifts now: $66 less in 2026 (cash gifts on line 12f
		// rise from $1,700 to the $2,000 limit, at 22%), about $374 more in
		// 2027 ($1,700 of line 12f lost, at 22%).
		if tw := gifts.TwoYears; tw == nil || tw.This != -66 || tw.Next != 374 || tw.Both != 308 || tw.WorthIt {
			t.Errorf("gifts over two years: %+v", tw)
		}

		// The waterfall: 401(k) 3,190 · Losses 1,998 · HSA 825, adding up
		// exactly to the plan's saving.
		var wf []string
		var sum int64
		for _, w := range pr.Waterfall {
			wf = append(wf, fmt.Sprintf("%s %d", w.Label, w.Saving))
			sum += w.Saving
		}
		if got := strings.Join(wf, " · "); got != "Harold's 401(k) 3190 · Losses 1998 · HSA 825" || sum != -r.TaxChange {
			t.Errorf("waterfall %s (adds up to %d, the plan saves %d)", got, sum, -r.TaxChange)
		}
	})

	t.Run("the plan's return (final-ux 8.2, Max savings column)", func(t *testing.T) {
		var res engine.YearResult
		s.want(200, "GET", fmt.Sprintf("%s/result?plan=%d", y, id), nil, &res)
		if res.Plan == nil || res.Plan.ID != id || !res.Plan.Chosen || res.ResultBox.Headline != "Refund with this plan $4,533" ||
			res.ResultBox.Second != "Total tax $24,919" || res.ResultBox.Plan != "Max savings" {
			t.Errorf("plan %+v, result box %+v", res.Plan, res.ResultBox)
		}
		// Each Form 1040 line of the design's Compare column, with your
		// return's value struck through beside it.
		lines := []struct {
			ref          string
			design, want int64
			was          int64 // your return's value; 0 when the line doesn't change
			why          string
		}{
			{"f1040:1a", 200380, 200380, 214880, ""},
			{"f1040:4b", 8000, 8000, 0, ""},
			{"f1040:7a", -3000, -3000, 8923, ""},
			{"f1040:9", 221178, 221178, 247601, ""},
			{"f1040:10", 10100, 10100, 6350, ""},
			{"f1040:11a", 211078, 211078, 241251, ""},
			{"f1040:15", 177178, 177178, 207351, ""},
			{"f1040:16", 27619, 27619, 33632, ""},
			{"f1040:24a", 24919, 24919, 30932, ""},
			// The design prints 25d; its 25a is 29,410 less the IRA payout's $800.
			{"f1040:25a", 28610, 28652, 31800, payrollMethod},
			{"f1040:25d", 29410, 29452, 32600, payrollMethod},
			{"f1040:34", 4491, 4533, 1668, payrollMethod},
			{"f1040s1:13", 9750, 9750, 6000, ""}, // Maria's $6,000 and the $3,750
			{"f1040sd:16", -3000, -3000, 8923, ""},
			{"f1040sd:21", -3000, -3000, 0, ""},
			{"f8889@spouse:13", 9750, 9750, 6000, ""},
		}
		var rows []diff
		for _, c := range lines {
			l := findLine(&res, c.ref)
			if l == nil {
				t.Errorf("%s missing", c.ref)
				continue
			}
			rows = append(rows, diff{c.ref, c.design, c.want, l.Value, c.why})
			switch {
			case c.was != 0 && (l.Was == nil || *l.Was != c.was):
				t.Errorf("%s: your return's value %v, want %d", c.ref, l.Was, c.was)
			case c.was == 0 && l.Was != nil && *l.Was != 0:
				t.Errorf("%s changed from %d, want unchanged", c.ref, *l.Was)
			}
		}
		checkDiffs(t, rows)
		// 25a: $31,800 less the $3,148.32 the 4 paychecks withhold less,
		// rounded once: 28,651.68 → 28,652 (the design's 28,610 is 31,800 −
		// 3,190). Harold's box 2 in the plan is $24,300 − $3,148.32.
		if l := findLine(&res, "f1040:25a"); l == nil || len(l.Explain.Inputs) != 2 ||
			l.Explain.Inputs[0].Cents != 24_300_00-3_148_32 || l.Explain.Inputs[0].Src != "plan:harold-401k" {
			t.Errorf("Harold's W-2 box 2 in the plan, want 21,151.68 from plan:harold-401k: %+v", l)
		}
		// Nothing of the losses carries to 2027: the $11,923 is exactly the
		// gains and the year's $3,000 (Capital Loss Carryover Worksheet,
		// lines 8 and 13: short term and long term).
		for _, key := range []string{"ws.cloc.8", "ws.cloc.13"} {
			if l := worksheetLine(&res, key); l == nil || l.Value != 0 {
				t.Errorf("capital loss carryover %s: %+v, want 0", key, l)
			}
		}
		// The moves are named where they reach the return.
		for ref, src := range map[string]string{"f1040:1a": "plan:harold-401k", "f1040:7a": "plan:losses", "f1040:10": "plan:maria-hsa"} {
			if l := findLine(&res, ref); l == nil || !contains(l.Trace, src) {
				t.Errorf("%s doesn't trace to %s", ref, src)
			}
		}
		if src := res.Sources["plan:harold-401k"]; src.Kind != "plan" || src.Label != "Put more into Harold's 401(k)" {
			t.Errorf("source of the 401(k) move: %+v", src)
		}
	})

	t.Run("compare (final-ux 8.2, Max savings column)", func(t *testing.T) {
		var cmp engine.CompareResult
		s.want(200, "POST", y+"/compare", map[string]any{"plans": []int64{id}}, &cmp)
		if len(cmp.Columns) != 2 || cmp.Columns[0].Label != "Your return" || cmp.Columns[1].Label != "Max savings ★" || cmp.Columns[1].Words != "3 steps" {
			t.Fatalf("columns %+v", cmp.Columns)
		}
		rows := map[string]engine.CompareRow{}
		for _, r := range cmp.Rows {
			rows[r.Label] = r
		}
		cell := func(label string) string {
			if r, ok := rows[label]; ok && len(r.Cells) == 2 {
				return r.Cells[1].Words
			}
			return fmt.Sprintf("no row %q", label)
		}
		checkWords(t, []words{
			{"at filing", "Refund $4,491", "Refund $4,533", cell("At filing"), payrollMethod},
			// "best": the lowest tax of the columns shown; the design's best
			// is its "Suggested" column (see TestFindTheBestPlan).
			{"your 2026 tax", "$24,919 ▼6,013", "$24,919 ▼6,013 best", cell("Your 2026 tax"), "best of these two columns"},
			{"take-home pay in 2026", "−$11,310", "−$11,352", cell("Take-home pay in 2026"), payrollMethod},
			{"cash needed", "$3,750 by Apr 15", "$3,750 by Apr 15", cell("Cash needed"), ""},
			{"penalty for paying too little", "no", "no", cell("Penalty for paying too little"), ""},
		})
	})

	t.Run("Roth idea (final-ux 8.2, Max savings + Roth)", func(t *testing.T) {
		body := decode[model.Scenario](t, plan.Data)
		for i := range body.Strategies {
			if body.Strategies[i].ID == "maria-roth" {
				body.Strategies[i].Enabled = true
			}
		}
		req := map[string]any{"name": "Roth idea", "plan": body}
		var res engine.YearResult
		s.want(200, "POST", y+"/result", req, &res)
		var rows []diff
		for _, c := range []struct {
			ref          string
			design, want int64
			why          string
		}{
			{"f1040:1a", 200380, 200380, ""},
			{"f1040:4b", 28000, 28000, ""},
			{"f1040:7a", -3000, -3000, ""},
			{"f1040:9", 241178, 241178, ""},
			{"f1040:10", 10100, 10100, ""},
			{"f1040:11a", 231078, 231078, ""},
			{"f1040:15", 197178, 197178, ""},
			{"f1040:16", 32019, 32019, ""},
			{"f1040:24a", 29319, 29319, ""},
			{"f1040:25d", 29410, 29452, payrollMethod},
			{"f1040:34", 91, 133, payrollMethod},
		} {
			var got int64 = -1
			if l := findLine(&res, c.ref); l != nil {
				got = l.Value
			}
			rows = append(rows, diff{"Roth idea " + c.ref, c.design, c.want, got, c.why})
		}
		rows = append(rows, diff{"Roth idea saving", 1613, 1613, 30932 - res.Totals.TotalTax, ""})
		checkDiffs(t, rows)

		var pr engine.PlanResult
		s.want(200, "POST", y+"/plans/evaluate", req, &pr)
		roth := pr.Cards[4]
		// The design (final-ux 6, S06): "Costs $4,400 in 2026 in this plan
		// ($4,828 on its own, because the moves above it keep income under
		// the $250,000 line where the 3.8% tax starts)".
		if !roth.Enabled || roth.InPlan.Tax != 4400 || roth.OnItsOwn.Tax != 4828 || roth.Headline != "Costs $4,400 in 2026" ||
			roth.Compare != "In this plan it costs $4,400 in 2026. On its own it costs $4,828 in 2026, because the moves above it keep income under the $250,000 line where the 3.8% tax starts." {
			t.Errorf("Roth conversion card: %q %q %+v", roth.Headline, roth.Compare, roth.InPlan)
		}
	})

	t.Run("home (final-ux 3.3)", func(t *testing.T) {
		var home engine.Home
		s.want(200, "GET", h+"/home", nil, &home)
		var card *engine.YearCard
		for i := range home.Cards {
			if home.Cards[i].Year == 2026 {
				card = &home.Cards[i]
			}
		}
		if card == nil {
			t.Fatalf("no 2026 card: %+v", home.Cards)
		}
		checkWords(t, []words{
			{"2026 card", "With Max savings ★: refund $4,491", "With Max savings ★: refund $4,533", card.Plan, payrollMethod},
			{"coming up", "Coming up · from your chosen plan, Max savings ★", "Coming up · from your chosen plan, Max savings ★", home.ComingUp.Title, ""},
		})
		if home.ComingUp.PlanID != id {
			t.Errorf("coming up follows plan %d, want %d", home.ComingUp.PlanID, id)
		}
		// The plan's dated steps come from the strategies' steps hook: only
		// the cards that are on have steps.
		if contains(home.Pending, "planSteps") {
			t.Logf("Home's plan steps are not built yet (pending %v)", home.Pending)
			return
		}
		planSteps := 0
		for _, st := range home.ComingUp.Steps {
			if st.Kind != "plan" {
				continue
			}
			planSteps++
			if !contains([]string{"harold-401k", "losses", "maria-hsa"}, st.Strategy) || !strings.HasPrefix(st.ID, "plan:"+st.Strategy+":") {
				t.Errorf("plan step %+v isn't one of the cards that are on", st)
			}
		}
		if planSteps == 0 {
			t.Errorf("no plan steps in coming up: %+v", home.ComingUp.Steps)
		}
	})
}

// TestMaxSavingsWithholding works out by hand, from Publication 15-T, what
// Harold's last 4 paychecks withhold less with $3,625 more into his 401(k)
// each, and checks it against the plan: the reason the refund is $4,533 and
// not the design's $4,491.
func TestMaxSavingsWithholding(t *testing.T) {
	// Publication 15-T (2026): Worksheet 1A (p. 10) with the 2026 Percentage
	// Method Tables for Automated Payroll Systems (p. 12), "Married Filing
	// Jointly". With the Form W-4 Step 2 box checked, the rows are the 2026
	// joint brackets (Revenue Procedure 2025-32 section 4.01: 10% to
	// $24,800, 12% to $100,800, 22% to $211,400) at half width, above half
	// the $32,200 standard deduction, and line 1g is 0. Without the box,
	// line 1g takes $12,900 off the yearly pay first.
	type row struct{ over, base, rate int64 } // dollars, dollars, percent
	step2 := []row{{0, 0, 0}, {16_100, 0, 10}, {28_500, 1_240, 12}, {66_500, 5_800, 22}, {121_800, 17_966, 24}, {217_875, 41_024, 32}}
	standard := []row{{0, 0, 0}, {19_300, 0, 10}, {44_100, 2_480, 12}, {120_100, 11_600, 22}, {230_700, 35_932, 24}}
	// The rows follow from the brackets: the Step 2 table starts at half the
	// standard deduction with brackets half as wide (the top of the 24%
	// bracket, $403,550, is halved too); the other starts at $32,200 less line
	// 1g's $12,900. Each base is the one before plus its rate on the row's
	// width.
	tops := []int64{0, 24_800, 100_800, 211_400, 403_550}
	for _, tb := range []struct {
		name         string
		rows         []row
		start, scale int64
	}{{"with the Step 2 box", step2, 16_100, 2}, {"without it", standard, 32_200 - 12_900, 1}} {
		for i := 1; i < len(tb.rows); i++ {
			r, prev := tb.rows[i], tb.rows[i-1]
			if r.over != tb.start+tops[i-1]/tb.scale || (i > 1 && r.base != prev.base+prev.rate*(r.over-prev.over)/100) {
				t.Fatalf("row %d of the table %s: %+v", i, tb.name, r)
			}
		}
	}
	// perPaycheck is Worksheet 1A for one of 26 paychecks of taxable pay
	// (cents): the yearly pay, the table, then back to one paycheck, each
	// rounded to the cent.
	perPaycheck := func(rows []row, line1g, pay int64) int64 {
		year := pay*26 - line1g*100
		r := rows[0]
		for _, x := range rows {
			if year > x.over*100 {
				r = x
			}
		}
		annual := r.base*100 + (r.rate*(year-r.over*100)+50)/100
		return (annual + 13) / 26
	}

	// Harold's pay stub: 22 paychecks so far, $137,076.92 of gross pay,
	// $8,461.54 into the 401(k), $20,561.54 of federal tax withheld.
	gross := int64(137_076_92+11) / 22   // $6,230.77 a paycheck
	k401 := int64(8_461_54+11) / 22      // $384.62
	withheld := int64(20_561_54+11) / 22 // $934.62
	pay := gross - k401                  // $5,846.15 of taxable pay, $151,999.90 a year
	if gross != 6_230_77 || k401 != 384_62 || withheld != 934_62 || pay != 5_846_15 {
		t.Fatalf("average paycheck: %d %d %d %d", gross, k401, withheld, pay)
	}
	// His Form W-4 isn't known, so the setting that comes closest to the
	// stub is used and the difference counted as Step 3 credits: married
	// filing jointly withholds $606.92 without the Step 2 box and $969.77
	// with it, which is $35.15 from the stub's $934.62.
	without, with := perPaycheck(standard, 12_900, pay), perPaycheck(step2, 0, pay)
	if without != 606_92 || with != 969_77 {
		t.Fatalf("Worksheet 1A: %d without the Step 2 box, %d with it", without, with)
	}
	credits := with - withheld // $35.15 a paycheck, $913.90 a year
	after := perPaycheck(step2, 0, pay-3_625_00) - credits
	less := withheld - after
	// $147.54 is withheld from a paycheck with $3,625 more into the 401(k)
	// ($57,749.90 a year: 1,240 + 12% of 29,249.90 = 4,749.99, so 182.69
	// less 35.15): $787.08 less a paycheck, $3,148.32 over the 4.
	if credits != 35_15 || after != 147_54 || less != 787_08 {
		t.Fatalf("Step 3 credits %d, withheld after %d, less %d", credits, after, less)
	}
	t.Logf("each paycheck withholds $%.2f less, not the design's 22%% of $3,625 ($797.50)", float64(less)/100)

	s := newServer(t)
	_, y, plan := samplePlan(t, s)
	var pr engine.PlanResult
	s.want(200, "POST", y+"/plans/evaluate", map[string]any{"scenario": plan.ID}, &pr)
	m := pr.Cards[0].InPlan
	if m.Withholding != -(4*less+50)/100 || m.TakeHome != -(4*(3_625_00-less)+50)/100 {
		t.Errorf("401(k) money moves %+v, want withholding −%d and take-home −%d (cents)", m, 4*less, 4*(3_625_00-less))
	}
	var res engine.YearResult
	s.want(200, "GET", fmt.Sprintf("%s/result?plan=%d", y, plan.ID), nil, &res)
	// Line 25a: Harold's $24,300 less the $3,148.32, and Maria's $7,500,
	// rounded once; the refund is line 33 less the plan's total tax.
	wantA := (24_300_00 - 4*less + 7_500_00 + 50) / 100
	if l := findLine(&res, "f1040:25a"); l == nil || l.Value != wantA {
		t.Errorf("line 25a %+v, want %d", l, wantA)
	}
	if refund := wantA + 800 - 24919; res.ResultBox.Amount != refund || refund != 4533 {
		t.Errorf("refund with this plan %d, want %d", res.ResultBox.Amount, refund)
	}
}

// TestMaxSavingsAfterStartOver: "Start the sample over" puts the plan back as
// it was, chosen, whatever the person did to the plans; and the plan follows
// the papers when Harold's real W-2 replaces the estimate.
func TestMaxSavingsAfterStartOver(t *testing.T) {
	s := newServer(t)
	h, y, plan := samplePlan(t, s)
	hid := strings.TrimPrefix(h, "/api/h/")

	// The person changes the plan, adds one, and makes that one chosen.
	body := decode[model.Scenario](t, plan.Data)
	body.Strategies[0].Params = json.RawMessage(`{"amount":5000,"person":"taxpayer"}`)
	s.want(200, "PUT", fmt.Sprintf("%s/scenarios/%d", y, plan.ID), map[string]any{"rev": plan.Rev, "name": "Mine", "data": body}, nil)
	var other store.Scenario
	s.want(201, "POST", y+"/scenarios", map[string]any{"name": "Other", "data": map[string]any{"strategies": []any{}}}, &other)
	var sec store.Section
	s.want(200, "GET", y+"/sections/planning", nil, &sec)
	pl := decode[model.Planning](t, sec.Data)
	pl.ChosenPlan = fmt.Sprint(other.ID)
	s.want(200, "PUT", y+"/sections/planning", map[string]any{"rev": sec.Rev, "data": pl}, nil)

	var hh store.Summary
	s.want(200, "POST", "/api/households/"+hid+"/sample/reset", map[string]any{}, &hh)
	var b bundle
	s.want(200, "GET", y, nil, &b)
	if len(b.Scenarios) != 1 || b.Scenarios[0].Name != "Max savings" || string(b.Scenarios[0].Data) != string(plan.Data) {
		t.Fatalf("plans after starting over: %+v", b.Scenarios)
	}
	again := b.Scenarios[0]
	if got := decode[model.Planning](t, b.Sections["planning"].Data).ChosenPlan; got != fmt.Sprint(again.ID) {
		t.Errorf("chosen plan %q, want %d", got, again.ID)
	}
	var pr engine.PlanResult
	s.want(200, "POST", y+"/plans/evaluate", map[string]any{"scenario": again.ID}, &pr)
	if pr.Result.TotalTax != 24919 || pr.Result.AtFiling.Amount != 4533 || !pr.Plan.Chosen {
		t.Errorf("after starting over: %+v", pr.Result)
	}
	// "Explore the sample household" again: the same household, one plan.
	s.want(200, "POST", "/api/households/sample", map[string]any{}, &hh)
	s.want(200, "GET", y, nil, &b)
	if hh.ID != hid || len(b.Scenarios) != 1 {
		t.Errorf("household %s, %d plans", hh.ID, len(b.Scenarios))
	}

	// Harold's real W-2 arrives as a new document and the estimate is
	// deleted: the plan names no document, so its 401(k) card finds the new
	// W-2. Without a pay stub the card can't figure what the paychecks
	// withhold less, but the tax it saves is the same.
	var w2 store.Document
	s.want(200, "GET", y+"/documents/"+fmt.Sprint(b.Documents[0].ID), nil, &w2)
	paperW2 := decode[model.FormW2](t, w2.Data)
	paperW2.Status, paperW2.Estimate, paperW2.PayStub = model.StatusPaper, nil, nil
	s.want(204, "DELETE", y+"/documents/"+fmt.Sprint(w2.ID), nil, nil)
	s.want(201, "POST", y+"/documents", map[string]any{"kind": "w2", "label": "W-2 Brightline Logistics", "owner": "taxpayer", "data": paperW2}, nil)
	s.want(200, "POST", y+"/plans/evaluate", map[string]any{"scenario": again.ID}, &pr)
	if c := pr.Cards[0]; c.Title != "Put more into Harold's 401(k)" || c.Fit.State != "fits" || c.InPlan.Tax != -3190 || pr.Result.TotalTax != 24919 {
		t.Errorf("401(k) card with the real W-2: %q %+v %+v, plan tax %d", c.Title, c.Fit, c.InPlan, pr.Result.TotalTax)
	}
}

// noPayStub: the design's fourth step, "Maria's 403(b) +$3,940, what her
// paychecks carry (−$867)", needs Maria's paychecks. The sample's W-2 from
// Lakeview School District is the real paper form, with no pay stub, so the
// search can't keep her take-home pay at the $1,000 floor and leaves the
// step out, saying so. Most for 2026 is then the Max savings plan itself.
// (The design's own refund for it, $4,491, comes out equal to Max savings'
// only because it takes withholding to fall by exactly the tax saved.)
const noPayStub = "Maria's 403(b) is left out: it needs her pay stub, which the sample doesn't have"

// TestFindTheBestPlan runs "Find the best plan" (final-ux 7) on the sample
// through the HTTP API with the design's limits, compares its answers with
// the design and with the sample's plan, uses one ("Use this plan"), and runs
// it again to see the same answers.
func TestFindTheBestPlan(t *testing.T) {
	s := newServer(t)
	_, y, plan := samplePlan(t, s)
	// "Least tax for 2026 · cash 8,000 · keep at least 1,000 a paycheck ·
	// gifts 1,700 · selling at a loss is OK, not at a gain · leave alone:
	// nothing".
	req := map[string]any{"goal": "tax", "cash": 8000, "keepPerPaycheck": 1000, "plannedGifts": 1700,
		"sellAtLoss": true, "sellAtGain": false, "leaveAlone": []string{}}
	job := optimize(t, s, y, req)
	if job.State != "done" || job.Tried == 0 || job.Tried != job.Total || !strings.HasPrefix(job.Message, "Tried ") {
		t.Fatalf("job %s: tried %d of %d, %q", job.State, job.Tried, job.Total, job.Message)
	}
	// The design: "Tried 1,284 combinations in 2 seconds. Two plans worth a
	// look (the two-year answer was the same):". How many combinations are
	// tried is the search's own; the two-year answer differs (below).
	t.Logf("message: %q", job.Message)
	if job.Notice != "Suggestions, not tax advice. It can't know everything about your life: check each step before you act." {
		t.Errorf("notice %q", job.Notice)
	}
	if len(job.Answers) != 3 || job.Answers[0].Kind != "simple" || job.Answers[1].Kind != "most" || job.Answers[2].Kind != "twoYears" {
		t.Fatalf("answers %+v", job.Answers)
	}
	simple, most, two := job.Answers[0], job.Answers[1], job.Answers[2]
	stepWords := func(a engine.OptimizeAnswer) string {
		var w []string
		for _, st := range a.Steps {
			w = append(w, st.Words)
		}
		return strings.Join(w, " · ")
	}
	checkDiffs(t, []diff{
		{"Simple: saving", 5188, 5188, simple.Saving, ""},
		{"Simple: refund", 3666, 3708, simple.AtFiling.Amount, payrollMethod},
		{"Simple: take-home", -11310, -11352, simple.TakeHome, payrollMethod},
		{"Most for 2026: steps", 4, 3, int64(len(most.Steps)), noPayStub},
		{"Most for 2026: saving", 6880, 6013, most.Saving, noPayStub},
		{"Most for 2026: refund", 4491, 4533, most.AtFiling.Amount, payrollMethod + "; " + noPayStub},
		{"Most for 2026: take-home", -14383, -11352, most.TakeHome, payrollMethod + "; " + noPayStub},
	})
	checkWords(t, []words{
		{"Simple", "Simple · 2 steps", "Simple · 2 steps", simple.Title, ""},
		{"Simple, in words", "saves $5,188 · refund $3,666 · take-home −$11,310 · cash $0",
			"saves $5,188 · refund $3,708 · take-home −$11,352 · cash $0", simple.Words, payrollMethod},
		{"Simple, steps", "Harold's 401(k) +$14,500 (−$3,190) · sell investments with $11,922 of losses (−$1,998)",
			"Harold's 401(k) +$14,500 (−$3,190) · Losses +$11,923, all that lowers 2026 tax (−$1,998)", stepWords(simple), lossStop},
		{"Most for 2026", "Most for 2026 · 4 steps", "Most for 2026 · 3 steps", most.Title, noPayStub},
		{"Most for 2026, in words", "saves $6,880 · refund $4,491 · take-home −$14,383 · cash $3,750",
			"saves $6,013 · refund $4,533 · take-home −$11,352 · cash $3,750 by Apr 15", most.Words, noPayStub + "; " + payrollMethod},
		{"Most for 2026, steps", "the two above · HSA +$3,750 by Apr 15 (−$825) · Maria's 403(b) +$3,940, what her paychecks carry (−$867)",
			"Harold's 401(k) +$14,500 (−$3,190) · Losses +$11,923, all that lowers 2026 tax (−$1,998) · HSA +$3,750 by Apr 15 (−$825)", stepWords(most), noPayStub},
	})
	if len(simple.Cash) != 0 || len(most.Cash) != 1 || most.Cash[0].Words != "$3,750 by Apr 15, 2027" {
		t.Errorf("cash: simple %+v, most %+v", simple.Cash, most.Cash)
	}

	// Most for 2026 is the sample's plan: the same moves at the same
	// amounts, so the same numbers.
	moves := func(sc model.Scenario) string {
		var w []string
		for _, st := range sc.Strategies {
			if st.Enabled {
				var p map[string]any
				if err := json.Unmarshal(st.Params, &p); err != nil {
					t.Fatalf("params of %s: %v", st.ID, err)
				}
				if st.Type == "s04" && p["route"] == nil {
					p["route"] = "direct" // the default route (internal/strategies, s04_hsa.go)
				}
				w = append(w, fmt.Sprintf("%s %v %v %v", st.Type, p["person"], p["amount"], p["route"]))
			}
		}
		return strings.Join(w, " · ")
	}
	if got, want := moves(most.Plan), moves(decode[model.Scenario](t, plan.Data)); got != want {
		t.Errorf("Most for 2026: %s; the sample's plan: %s", got, want)
	}

	// The two-year answer takes all $18,400 of losses: the $6,477 past
	// 2026's limit (all long term) carries to 2027, whose return assumes the
	// same $8,923 of long-term gains, so it saves 15% there, $971. The
	// design found the two-year answer the same as Most for 2026; with the
	// carryover counted in 2027 it isn't.
	extra := two.Saving - most.Saving
	if two.Title != "Most over 2026 and 2027 · 3 steps" || two.Saving != 6984 || two.AtFiling.Amount != 4533 || len(two.Merged) != 0 ||
		!strings.Contains(stepWords(two), "Losses +$18,400, all you have (−$2,969)") || extra < 6_477*15/100-1 || extra > 6_477*15/100+1 {
		t.Errorf("two-year answer %q saves %d (%d more than Most for 2026): %s", two.Title, two.Saving, extra, stepWords(two))
	}
	t.Logf("%-44s design merged with Most for 2026, server saves %d over both years: the losses past 2026's limit carry to 2027 ($%d at 15%%)", "Most over 2026 and 2027", two.Saving, extra)

	// Left out, and why.
	why := map[string]string{}
	for _, l := range job.LeftOut {
		why[l.Title] = l.Why
	}
	// The design's words: "Roth conversion: never suggested (its payoff comes
	// in later years) · gains at 0%: taxable income is over $98,900 · ...
	// estimated payment: no penalty expected"; and why Maria's 403(b) isn't
	// a step.
	for title, parts := range map[string][]string{
		"Roth conversion":                      {"never suggested (its payoff comes in later years)"},
		"Take gains while they're taxed at 0%": {"($207,351)", "($98,900)"},
		"Make an estimated payment":            {"no penalty expected"},
		"Put more into Maria's 403(b)":         {"pay stub", "$1,000 a paycheck"},
	} {
		for _, p := range parts {
			if !strings.Contains(why[title], p) {
				t.Errorf("left out %q: %q, want it to say %q", title, why[title], p)
			}
		}
	}
	if _, ok := why["Give 2027's gifts in 2026"]; !ok {
		t.Errorf("giving 2027's gifts now isn't left out: %+v", job.LeftOut)
	}
	// Filing separately is never picked and always compared (design: "costs
	// $1,140 more"). The engine's separate returns and the Plan step's S14
	// card disagree on this household, so only "costs more" is checked here;
	// see the B10b report.
	if w := why["Filing separately"]; !strings.HasPrefix(w, "costs $") || !strings.HasSuffix(w, " more") {
		t.Errorf("left out, filing separately: %q", w)
	} else {
		t.Logf("filing separately: design \"costs $1,140 more\", search %q", w)
	}

	// "Use this plan" saves the answer as a new plan, "Suggested, Nov 1",
	// which isn't the chosen plan; its numbers are Max savings'.
	if most.Name != "Suggested, Nov 1" {
		t.Errorf("answer name %q", most.Name)
	}
	var saved store.Scenario
	s.want(201, "POST", y+"/scenarios", map[string]any{"name": most.Name, "data": most.Plan}, &saved)
	var pr engine.PlanResult
	s.want(200, "POST", y+"/plans/evaluate", map[string]any{"scenario": saved.ID}, &pr)
	if pr.Plan.Chosen || pr.Result.TotalTax != 24919 || pr.Result.AtFiling.Amount != 4533 || pr.Result.TaxWords != "$24,919 · $6,013 less" {
		t.Errorf("the saved suggestion: chosen %v, %+v", pr.Plan.Chosen, pr.Result)
	}

	// The same inputs give the same answers.
	again := optimize(t, s, y, req)
	a, _ := json.Marshal(job.Answers)
	b, _ := json.Marshal(again.Answers)
	if string(a) != string(b) || again.Tried != job.Tried {
		t.Errorf("a second search answered differently:\n%s\n%s", a, b)
	}
}

// optimize starts "Find the best plan" and waits for the job to end (its
// budget is 5 seconds; it gets 60).
func optimize(t *testing.T, s *server, y string, req any) engine.OptimizeJob {
	t.Helper()
	var job engine.OptimizeJob
	s.want(202, "POST", y+"/optimize", req, &job)
	end := time.Now().Add(60 * time.Second)
	for job.State == "running" {
		if time.Now().After(end) {
			t.Fatalf("the search still runs after 60 seconds: tried %d of %d", job.Tried, job.Total)
		}
		time.Sleep(20 * time.Millisecond)
		s.want(200, "GET", y+"/optimize/"+job.ID, nil, &job)
	}
	return job
}

// control returns a card's control by id.
func control(t *testing.T, c engine.Card, id string) engine.Control {
	t.Helper()
	for _, x := range c.Controls {
		if x.ID == id {
			return x
		}
	}
	t.Fatalf("card %s has no control %q", c.ID, id)
	return engine.Control{}
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

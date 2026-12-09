package strategies

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"seriextax/internal/engine"
	"seriextax/internal/model"
	"seriextax/internal/withholding"
)

// Maria's W-2 has no pay stub: her paychecks left are unknown, so the card
// counts the pay left in the year day by day and says take-home pay falls
// by at most the money put in.
func TestS01WithoutAPayStub(t *testing.T) {
	fx := newFixture(t, nil)
	res := fx.evaluate(t, plan(strategy("m", "s01", map[string]any{"person": "spouse"})))
	c := card(t, res, "m")
	// Nov 1 to Dec 31 is 61 days of 365: $65,880 x 61 / 365 = $11,010
	if c.Title != "Put more into Maria's 403(b)" || !strings.Contains(c.Room, "SerieX doesn't know Maria's paychecks left: it counts about $11,010 of pay left in 2026 (W-2 box 5, $65,880, spread over the year, from Nov 1 to Dec 31).") {
		t.Errorf("room %q", c.Room)
	}
	amt := control(t, c, "amount")
	if amt.Max != 11010 || amt.Value != 11010 {
		t.Errorf("amount %+v", amt)
	}
	if d := c.Deadline; d == nil || d.Date != "2026-12-31" || d.Words != "Dec 31, before Maria's last paycheck of 2026 · 60 days left" {
		t.Errorf("deadline %+v", d)
	}
	m := c.InPlan
	if m.Withholding != 0 || m.TakeHome != -11010 || m.Refund != -m.Tax || !strings.Contains(m.Words, "take-home up to −$11,010 (less what the paychecks then withhold less: add a pay stub to see)") {
		t.Errorf("money moves %+v", m)
	}
	if res.Result.TakeHomeWords != "Up to $11,010 less take-home ($11,010 more into Maria's 403(b))" {
		t.Errorf("result take-home %q", res.Result.TakeHomeWords)
	}
	if !strings.Contains(c.How, "Add Maria's latest pay stub") {
		t.Errorf("how %q", c.How)
	}
}

// Roth catch-up money changes take-home pay and box 12 code AA, not the tax;
// with withholding kept the same, the tax saved comes back at filing.
func TestS01RothAndWithholdingSame(t *testing.T) {
	fx := newFixture(t, nil)
	both := card(t, fx.evaluate(t, plan(strategy("k", "s01", map[string]any{"person": "taxpayer", "amount": 14500, "roth": 2000}))), "k")
	only := card(t, fx.evaluate(t, plan(strategy("k", "s01", map[string]any{"person": "taxpayer", "amount": 14500}))), "k")
	if both.InPlan.Tax != only.InPlan.Tax || both.InPlan.TakeHome != only.InPlan.TakeHome-2000 || both.InPlan.Withholding != only.InPlan.Withholding {
		t.Errorf("Roth money: %+v against %+v", both.InPlan, only.InPlan)
	}
	yr, err := fx.eng.Year(fx.ctx, fx.h, fx.year, &engine.PlanRequest{Plan: plan(strategy("k", "s01", map[string]any{"person": "taxpayer", "amount": 14500, "roth": 2000}))})
	if err != nil {
		t.Fatal(err)
	}
	if yr.Plan.Moves[0].Words != "Extra before tax $14,500 and Roth catch-up $2,000" {
		t.Errorf("move words %q", yr.Plan.Moves[0].Words)
	}
	same := card(t, fx.evaluate(t, plan(strategy("k", "s01", map[string]any{"person": "taxpayer", "amount": 14500, "withholding": "same"}))), "k")
	if same.InPlan.Withholding != 0 || same.InPlan.Refund != -same.InPlan.Tax || same.InPlan.TakeHome != -14500 ||
		!strings.Contains(same.InPlan.Words, "Harold's paycheck withholding stays the same") {
		t.Errorf("withholding kept the same: %+v", same.InPlan)
	}
	// the payroll method's numbers, not a rate: the take-home of each changed
	// paycheck is exactly what internal/withholding says
	p, err := withholding.Project(withholding.Input{PayStub: withholding.PayStub{PayDate: "2026-10-23", Frequency: "biweekly",
		YTDGross: 13707692, YTDFederalTax: 2056154, YTDRetirement: 846154, TakeHome: 400400}, FilingStatus: "mfj"})
	if err != nil {
		t.Fatal(err)
	}
	r, err := p.Change(withholding.ChangeRequest{Changes: []withholding.Change{{Kind: withholding.KindRetirement, Amount: 362500}}})
	if err != nil {
		t.Fatal(err)
	}
	if Dollars(r.RestOfYear.TakeHome) != only.InPlan.TakeHome || Dollars(r.RestOfYear.FederalTax) != only.InPlan.Withholding || r.TakeHomeAfter != 116608 {
		t.Errorf("withholding package: take-home %d federal %d after %d; card %+v", r.RestOfYear.TakeHome, r.RestOfYear.FederalTax, r.TakeHomeAfter, only.InPlan)
	}
}

// Harold's pay stub of Oct 23 leaves paychecks on Nov 6, Nov 20, Dec 4 and
// Dec 18. The card counts only the ones still ahead: on Nov 10 three, with
// the deadline moved to Nov 20; on Dec 10 the last one; from Dec 18 (its pay
// day) it is too late, in final-ux's words. The numbers are the payroll
// method's on the paychecks ahead (withholding.Projection.AsOf).
func TestS01PaychecksAhead(t *testing.T) {
	fx := newFixture(t, nil)
	stub, err := withholding.Project(withholding.Input{PayStub: withholding.PayStub{PayDate: "2026-10-23", Frequency: "biweekly",
		YTDGross: 13707692, YTDFederalTax: 2056154, YTDRetirement: 846154, TakeHome: 400400}, FilingStatus: "mfj"})
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		day      time.Time
		n        int
		deadline string
		left     int
		how      string
	}{
		{time.Date(2026, 11, 10, 9, 0, 0, 0, time.Local), 3, "2026-11-20", 10, "to each of Harold's last 3 paychecks (Nov 20 to Dec 18)."},
		{time.Date(2026, 12, 10, 9, 0, 0, 0, time.Local), 1, "2026-12-18", 8, "to Harold's last paycheck (Dec 18)."},
	} {
		f := fx.at(c.day)
		res := f.evaluate(t, plan(strategy("k", "s01", map[string]any{"person": "taxpayer"})))
		k := card(t, res, "k")
		ahead, err := stub.AsOf(c.day.Format(time.DateOnly))
		if err != nil {
			t.Fatal(err)
		}
		carry, err := ahead.CanCarry(withholding.KindRetirement, withholding.DefaultFloor, nil)
		if err != nil {
			t.Fatal(err)
		}
		// $14,500 of room is more than these paychecks carry keeping $1,000
		// each, so the card starts at what they carry
		want := carry.PerPaycheck * int64(c.n) / 100
		r, err := ahead.Change(withholding.ChangeRequest{Changes: []withholding.Change{{Kind: withholding.KindRetirement, Amount: centsEach(want, c.n)}}})
		if err != nil {
			t.Fatal(err)
		}
		amt := control(t, k, "amount")
		if k.Fit.State != "fits" || amt.Value != want || want <= 0 || want >= 14500 {
			t.Errorf("%s: fit %+v amount %d, want %d", c.day.Format("Jan 2"), k.Fit, amt.Value, want)
		}
		if d := k.Deadline; d == nil || d.Date != c.deadline || d.DaysLeft != c.left || d.Passed {
			t.Errorf("%s: deadline %+v", c.day.Format("Jan 2"), k.Deadline)
		}
		if !strings.HasSuffix(k.How, c.how) || !strings.Contains(k.How, CentsMoney(centsEach(want, c.n))) {
			t.Errorf("%s: how %q", c.day.Format("Jan 2"), k.How)
		}
		if k.InPlan.Withholding != Dollars(r.RestOfYear.FederalTax) || k.InPlan.TakeHome != Dollars(r.RestOfYear.TakeHome) || len(k.InPlan.Cash) != 0 {
			t.Errorf("%s: money moves %+v, payroll method %+v", c.day.Format("Jan 2"), k.InPlan, r.RestOfYear)
		}
		if c.n == 1 && (!strings.Contains(k.InPlan.Words, " from the last paycheck, leaving ") ||
			!strings.HasPrefix(res.Result.Sentence, "Why the refund grows less than the tax falls: Harold's last paycheck withholds about $")) {
			t.Errorf("one paycheck left: %q / %q", k.InPlan.Words, res.Result.Sentence)
		}
		waterfallAddsUp(t, res)
	}
	// from the last pay day on it is too late
	for _, day := range []time.Time{time.Date(2026, 12, 18, 9, 0, 0, 0, time.Local), time.Date(2026, 12, 20, 9, 0, 0, 0, time.Local)} {
		k := card(t, fx.at(day).evaluate(t, plan(strategy("k", "s01", map[string]any{"person": "taxpayer", "amount": 5000}))), "k")
		if k.Fit.State != "tooLate" || k.Fit.Reason != "Too late for 2026, try it for 2027. The last 2026 paycheck has passed." || k.InPlan.Tax != 0 ||
			k.Deadline == nil || k.Deadline.Words != "Dec 18, Harold's last paycheck of 2026 · passed" || !k.Deadline.Passed {
			t.Errorf("%s: %+v %+v", day.Format("Jan 2"), k.Fit, k.Deadline)
		}
	}
}

// typedStubs turns every pay stub of a household into one whose paychecks
// so far and left were typed (22 and 4): the projection then has no pay dates.
func typedStubs(d *fxData) *fxData {
	for i, doc := range d.docs {
		if strings.Contains(doc.data, `"payStub":{`) {
			d.docs[i].data = strings.Replace(doc.data, `"frequency":"biweekly",`, `"frequency":"biweekly","paychecksSoFar":22,"paychecksLeft":4,`, 1)
		}
	}
	return d
}

// Paychecks typed on the pay stub have no dates: the catalog, S01, S02 and
// S04 through payroll work from the count, with the deadline at the year's
// last paycheck, and say the count is the pay stub's.
func TestTypedPaychecks(t *testing.T) {
	fx := newFixture(t, typedStubs(withMariaStub(ferrante())))
	cat := fx.catalog(t)
	if len(cat.Suggested) == 0 {
		t.Errorf("catalog %+v", cat)
	}
	p := plan(strategy("k", "s01", map[string]any{"person": "taxpayer"}), strategy("r", "s02", map[string]any{"person": "taxpayer"}),
		strategy("h", "s04", map[string]any{"person": "spouse", "route": "payroll"}))
	res := fx.evaluate(t, p)
	for _, id := range []string{"k", "r", "h"} {
		c := card(t, res, id)
		if c.Fit.State != "fits" || c.Deadline == nil || c.Deadline.Date != "2026-12-31" || c.InPlan.Tax == 0 {
			t.Errorf("%s: %+v %+v tax %d", id, c.Fit, c.Deadline, c.InPlan.Tax)
		}
	}
	if k := card(t, res, "k"); k.How != "Ask Brightline Logistics payroll to add $3,625 to each of Harold's last 4 paychecks." ||
		!strings.Contains(k.Room, "Harold's pay stub of Oct 23 counts 4 paychecks left; add a newer pay stub if some were paid since.") {
		t.Errorf("how %q room %q", k.How, k.Room)
	}
	if h := card(t, res, "h"); !strings.Contains(h.How, "from each of Maria's last 4 paychecks, before tax. Maria's pay stub of Oct 23 counts 4 paychecks left") {
		t.Errorf("how %q", h.How)
	}
	waterfallAddsUp(t, res)
	if _, err := fx.eng.Year(fx.ctx, fx.h, 2026, &engine.PlanRequest{Plan: p}); err != nil {
		t.Errorf("the engine's run of the plan: %v", err)
	}
	if _, err := Catalog(fx.ctx, fx.at(time.Date(2026, 12, 20, 9, 0, 0, 0, time.Local)).eng, fx.h, 2026); err != nil {
		t.Errorf("catalog on Dec 20: %v", err)
	}
}

// A plan made with "+ Add" names Harold's W-2 estimate. When the real W-2
// replaces it as a new document, the step follows the W-2 that took its
// place and says so, and the follow-up compares the plan with the real
// W-2. A step that typed its amount is followed up on that amount.
func TestS01FollowsAReplacedW2(t *testing.T) {
	fx := newFixture(t, nil)
	var params json.RawMessage
	for _, e := range fx.catalog(t).Suggested {
		if e.Type == "s01" && e.Person == "taxpayer" {
			params = e.Params
		}
	}
	if !strings.Contains(string(params), `"document":`) {
		t.Fatalf("catalog params %s", params)
	}
	sid := fx.save(t, "Max savings", plan(model.Strategy{ID: "k", Type: "s01", Enabled: true, Params: params}))
	typed := fx.save(t, "Typed", plan(strategy("k", "s01", map[string]any{"person": "taxpayer", "document": 1, "amount": 14500})))
	docs, err := fx.h.Documents(fx.ctx, 2026)
	if err != nil {
		t.Fatal(err)
	}
	for _, d := range docs {
		if d.Label == "W-2 Brightline Logistics" {
			if err := fx.h.DeleteDocument(fx.ctx, 2026, d.ID); err != nil {
				t.Fatal(err)
			}
		}
	}
	real := `{"status":"paper","issuerName":"Brightline Logistics","issuerTin":"12-3456789","box1":13750000,"box2":2115000,"box3":16200000,"box4":1004400,"box5":16200000,"box6":234900,"box12":[{"code":"D","amount":2450000}],"retirementPlan":true}`
	if _, err := fx.h.AddDocument(fx.ctx, 2026, "w2", "W-2 Brightline Logistics", "taxpayer", json.RawMessage(real)); err != nil {
		t.Fatal(err)
	}
	for _, day := range []time.Time{designDay, time.Date(2027, 2, 20, 9, 0, 0, 0, time.Local)} {
		f := fx.at(day)
		res, err := Evaluate(f.ctx, f.eng, f.h, 2026, engine.PlanRequest{Scenario: sid})
		if err != nil {
			t.Fatalf("%s: %v", day.Format("Jan 2"), err)
		}
		k := card(t, res, "k")
		if !strings.HasPrefix(k.Adjusted, "This step was made for a W-2 that is no longer Harold's W-2 with a workplace plan, so it now uses Harold's W-2 from Brightline Logistics.") {
			t.Errorf("%s: adjusted %q", day.Format("Jan 2"), k.Adjusted)
		}
		if _, err := f.eng.Year(f.ctx, f.h, 2026, &engine.PlanRequest{Scenario: sid}); err != nil {
			t.Errorf("%s: the engine's run: %v", day.Format("Jan 2"), err)
		}
		fu, err := FollowUp(f.ctx, f.eng, f.h, 2026, sid)
		if err != nil {
			t.Fatal(err)
		}
		// no pay stub shows what was going in before the plan: the card
		// left at its start is followed up as all the room before tax
		if len(fu.Items) != 1 || fu.Items[0].Words != "401(k): planned all the room before tax ($24,500 in all) · Harold's W-2 box 12 D shows $24,500 · done ✓" || fu.Items[0].State != "done" {
			t.Errorf("%s: follow-up %+v", day.Format("Jan 2"), fu.Items)
		}
		fu, err = FollowUp(f.ctx, f.eng, f.h, 2026, typed)
		if err != nil {
			t.Fatal(err)
		}
		if fu.Items[0].Words != "401(k): planned +$14,500 · Harold's W-2 box 12 D shows $24,500 · done ✓" {
			t.Errorf("%s: typed follow-up %+v", day.Format("Jan 2"), fu.Items)
		}
	}
	// only the Roth catch-up room is left: the card says so
	k := card(t, fx.evaluate(t, plan(strategy("k", "s01", map[string]any{"person": "taxpayer"}))), "k")
	if k.How != "The room before tax is used up. Ask Brightline Logistics payroll to put up to $11,250 of Roth catch-up money into the 401(k) from the paychecks left in 2026." {
		t.Errorf("how %q", k.How)
	}
	// with less in box 12 than all the room, the follow-up says how much less
	docs, _ = fx.h.Documents(fx.ctx, 2026)
	for _, d := range docs {
		if d.Label == "W-2 Brightline Logistics" {
			body := strings.Replace(string(d.Data), `"amount":2450000`, `"amount":2000000`, 1)
			if _, err := fx.h.UpdateDocument(fx.ctx, 2026, d.ID, d.Rev, nil, nil, nil, json.RawMessage(body)); err != nil {
				t.Fatal(err)
			}
		}
	}
	feb := fx.at(time.Date(2027, 2, 20, 9, 0, 0, 0, time.Local))
	fu, err := FollowUp(feb.ctx, feb.eng, feb.h, 2026, sid)
	if err != nil {
		t.Fatal(err)
	}
	if fu.Items[0].Words != "401(k): planned all the room before tax ($24,500 in all) · Harold's W-2 box 12 D shows $20,000 · $4,500 short of the plan" || fu.Items[0].State != "notYet" {
		t.Errorf("short of the plan: %+v", fu.Items[0])
	}
}

package strategies

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"seriextax/internal/apperr"
	"seriextax/internal/engine"
	"seriextax/internal/model"
	"seriextax/internal/withholding"
)

// withMariaStub gives Maria's W-2 a pay stub of Oct 23, 2026 (every 2 weeks,
// $2,533.85 a paycheck, $115.38 into her 403(b), $1,850 take-home).
func withMariaStub(d *fxData) *fxData {
	for i, doc := range d.docs {
		if doc.label == "W-2 Lakeview School District" {
			d.docs[i].data = `{"status":"estimate","estimate":{"method":"payStub","asOf":"2026-10-23"},
			  "payStub":{"payDate":"2026-10-23","frequency":"biweekly","ytdGross":5574470,"ytdFederalTax":634612,"ytdRetirement":253836,"takeHome":185000},
			  "issuerName":"Lakeview School District","issuerTin":"93-1234567",
			  "box1":6288000,"box2":750000,"box3":6588000,"box4":408456,"box5":6588000,"box6":95526,"box12":[{"code":"E","amount":300000}],"retirementPlan":true}`
		}
	}
	return d
}

// The HSA card: all the room left by Form 8889, directly until Apr 15 (cash)
// or through Maria's payroll, which also saves Social Security and Medicare
// tax by the payroll method's numbers.
func TestS04HealthSavings(t *testing.T) {
	fx := newFixture(t, withMariaStub(ferrante()))
	base := fx.base(t)
	room := Line(base.Calc, "f1040", "ws.hsa.spouse.room")
	if room != 4750 {
		t.Fatalf("room %d (family $8,750 + $1,000 catch-up at 55 or older - $5,000 put in)", room)
	}
	direct := card(t, fx.evaluate(t, plan(strategy("h", "s04", map[string]any{"person": "spouse"}))), "h")
	if control(t, direct, "amount").Value != 4750 || !direct.FilingTime || len(direct.InPlan.Cash) != 1 || direct.InPlan.Refund != -direct.InPlan.Tax {
		t.Errorf("direct: %+v", direct.InPlan)
	}
	route := control(t, direct, "route")
	var words string
	for _, o := range route.Options {
		if o.Value == "payroll" {
			words = o.Words
		}
	}
	// what payroll would save: the payroll method on Maria's 4 paychecks left
	p, err := withholding.Project(withholding.Input{PayStub: withholding.PayStub{PayDate: "2026-10-23", Frequency: "biweekly",
		YTDGross: 5574470, YTDFederalTax: 634612, YTDRetirement: 253836, TakeHome: 185000}, RetirementPlan: withholding.Plan403b, FilingStatus: "mfj"})
	if err != nil {
		t.Fatal(err)
	}
	r, err := p.Change(withholding.ChangeRequest{Changes: []withholding.Change{{Kind: withholding.KindHSA, Amount: centsEach(4750, p.PaychecksLeft)}}})
	if err != nil {
		t.Fatal(err)
	}
	fica := -Dollars(r.RestOfYear.SocialSecurityTax + r.RestOfYear.MedicareTax)
	if want := "Through Maria's payroll it would also save about " + Money(fica) + " of Social Security and Medicare tax."; words != want || fica <= 0 {
		t.Errorf("payroll words %q, want %q", words, want)
	}
	pay := card(t, fx.evaluate(t, plan(strategy("h", "s04", map[string]any{"person": "spouse", "route": "payroll"}))), "h")
	if pay.FilingTime || len(pay.InPlan.Cash) != 0 || pay.InPlan.TakeHome >= 0 || pay.InPlan.Withholding >= 0 || pay.Deadline.Date != "2026-11-06" {
		t.Errorf("payroll: %+v deadline %+v", pay.InPlan, pay.Deadline)
	}
	// through payroll the income tax saved is the same; the refund gives
	// back what the paychecks don't withhold
	if pay.InPlan.Tax != direct.InPlan.Tax {
		t.Errorf("payroll saves %d of income tax, directly %d", pay.InPlan.Tax, direct.InPlan.Tax)
	}
	yr, err := fx.eng.Year(fx.ctx, fx.h, fx.year, &engine.PlanRequest{Plan: plan(strategy("h", "s04", map[string]any{"person": "spouse", "route": "payroll"}))})
	if err != nil {
		t.Fatal(err)
	}
	if got, was := linesOf(yr, "f8889@spouse:9"), linesOf(base.Result, "f8889@spouse:9"); got != was+4750 {
		t.Errorf("Form 8889 line 9 (payroll money) %d, was %d", got, was)
	}
	// no coverage in Details: it doesn't fit
	nohsa := ferrante()
	delete(nohsa.sections, "hsa")
	fx2 := newFixture(t, nohsa)
	if c := card(t, fx2.evaluate(t, plan(strategy("h", "s04", map[string]any{"person": "spouse"}))), "h"); c.Fit.State != "doesntFit" || c.InPlan.Tax != 0 ||
		!strings.Contains(c.Fit.Reason, "No high-deductible health plan coverage for Maria is in Details") {
		t.Errorf("no coverage: %+v", c.Fit)
	}
}

// "Did it? Add to my return" writes the HSA money into Details with the
// plan's note; the card then says when, and the follow-up counts it done.
// The 401(k) follow-up reads Harold's W-2: still an estimate, then the real
// W-2 with box 12 D $24,500.
func TestDidItAndFollowUp(t *testing.T) {
	fx := newFixture(t, nil)
	sid := fx.save(t, "Max savings", plan(strategy("k", "s01", map[string]any{"person": "taxpayer", "amount": 14500}),
		strategy("h", "s04", map[string]any{"person": "spouse"})))
	feb := fx.at(time.Date(2027, time.February, 20, 9, 0, 0, 0, time.Local))

	fu, err := FollowUp(feb.ctx, feb.eng, feb.h, 2026, sid)
	if err != nil {
		t.Fatal(err)
	}
	if len(fu.Items) != 2 || fu.Items[1].Words != "Health savings account (Maria): add $4,750 by Apr 15, 2027" || !fu.Items[1].DidIt || fu.Items[1].State != "open" {
		t.Fatalf("follow-up before: %+v", fu.Items)
	}
	if fu.Items[0].State != "open" || !strings.Contains(fu.Items[0].Words, "401(k): planned +$14,500 · Harold's W-2 box 12 D shows $10,000 · still an estimate") {
		t.Errorf("401(k) follow-up: %+v", fu.Items[0])
	}

	_, err = DidIt(feb.ctx, feb.eng, feb.h, 2026, sid, engine.DidItRequest{Strategy: "k"})
	mustFail(t, err, "strategy")
	_, err = DidIt(feb.ctx, feb.eng, feb.h, 2026, sid, engine.DidItRequest{Strategy: "h", Date: "2027-05-01"})
	mustFail(t, err, "date")
	_, err = DidIt(feb.ctx, feb.eng, feb.h, 2026, sid, engine.DidItRequest{Strategy: "nope"})
	if ae := asNotFound(err); !ae {
		t.Errorf("unknown step: %v", err)
	}
	res, err := DidIt(feb.ctx, feb.eng, feb.h, 2026, sid, engine.DidItRequest{Strategy: "h", Date: "2027-02-18"})
	if err != nil {
		t.Fatal(err)
	}
	if res.Section != "hsa" || res.Words != "Added to Details: $4,750 into Maria's health savings account for 2026 (From plan Max savings, added Feb 20, 2027)" {
		t.Errorf("did it: %+v", res)
	}
	sec, err := feb.h.Section(feb.ctx, 2026, "hsa")
	if err != nil {
		t.Fatal(err)
	}
	var hsa model.HSA
	if err := json.Unmarshal(sec.Data, &hsa); err != nil {
		t.Fatal(err)
	}
	cs := hsa.People[0].Contributions
	if len(cs) != 2 || cs[1].Date != "2027-02-18" || cs[1].Amount != 475000 || cs[1].Note != "From plan Max savings, added Feb 20, 2027" {
		t.Errorf("hsa section %+v", cs)
	}
	if res.Box.Totals.Adjustments <= feb.base(t).Result.Totals.Adjustments-4750 {
		t.Errorf("the return's adjustments didn't grow: %d", res.Box.Totals.Adjustments)
	}
	ev, err := Evaluate(feb.ctx, feb.eng, feb.h, 2026, engine.PlanRequest{Scenario: sid})
	if err != nil {
		t.Fatal(err)
	}
	h := card(t, ev, "h")
	if h.DidIt != "Added Feb 20, 2027" || h.Adjusted != "" || h.InPlan.Tax != 0 {
		t.Errorf("card after did it: didIt %q adjusted %q tax %d", h.DidIt, h.Adjusted, h.InPlan.Tax)
	}
	if k := card(t, ev, "k"); k.Fit.State != "tooLate" {
		t.Errorf("401(k) in February: %+v", k.Fit)
	}

	// the real W-2 arrives, keeping the pay stub: box 12 D $24,500
	docs, _ := feb.h.Documents(feb.ctx, 2026)
	for _, d := range docs {
		if d.Label == "W-2 Brightline Logistics" {
			body := strings.Replace(string(d.Data), `"status":"estimate"`, `"status":"paper"`, 1)
			body = strings.Replace(body, `"box12":[{"code":"D","amount":1000000`, `"box12":[{"code":"D","amount":2450000`, 1)
			if _, err := feb.h.UpdateDocument(feb.ctx, 2026, d.ID, d.Rev, nil, nil, nil, json.RawMessage(body)); err != nil {
				t.Fatal(err)
			}
		}
	}
	fu, err = FollowUp(feb.ctx, feb.eng, feb.h, 2026, sid)
	if err != nil {
		t.Fatal(err)
	}
	if fu.Items[0].Words != "401(k): planned +$14,500 · Harold's W-2 box 12 D shows $24,500 · done ✓" || fu.Items[0].State != "done" {
		t.Errorf("401(k) done: %+v", fu.Items[0])
	}
	if fu.Items[1].State != "done" || fu.Items[1].DidIt || fu.Items[1].Words != "Health savings account: planned $4,750 · added $4,750 on Feb 20, 2027 · done ✓" {
		t.Errorf("HSA done: %+v", fu.Items[1])
	}
	// a filed year can't be changed
	if _, err := feb.h.PutSection(feb.ctx, 2026, "print", 0, json.RawMessage(`{"filed":{"date":"2027-02-19","method":"mail","note":""},"history":[],"reopened":[]}`)); err != nil {
		t.Fatal(err)
	}
	sid2 := feb.save(t, "Other", plan(strategy("i", "s03", map[string]any{"person": "spouse"})))
	if _, err := DidIt(feb.ctx, feb.eng, feb.h, 2026, sid2, engine.DidItRequest{Strategy: "i"}); err == nil || !strings.Contains(err.Error(), "marked as filed") {
		t.Errorf("filed year: %v", err)
	}
}

func asNotFound(err error) bool {
	ae := apperr.As(err)
	return ae != nil && ae.Code == apperr.CodeNotFound
}

// A plan that puts health savings account money in through Maria's
// payroll: after her last paycheck the card is too late and points to the
// direct route, which is still open; when her real W-2 (no pay stub, code W
// $4,750) replaces the estimate, the plan, its result and its follow-up
// still answer, and the follow-up reads code W.
func TestS04PayrollPlansFollowThePapers(t *testing.T) {
	fx := newFixture(t, withMariaStub(ferrante()))
	sid := fx.save(t, "Max savings", plan(strategy("k", "s01", map[string]any{"person": "taxpayer", "amount": 14500}),
		strategy("h", "s04", map[string]any{"person": "spouse", "route": "payroll"})))
	late := "Too late for 2026, try it for 2027. The last 2026 paycheck has passed. Directly, money for 2026 can still go in until Apr 15, 2027."
	for _, day := range []time.Time{time.Date(2026, 12, 20, 9, 0, 0, 0, time.Local), time.Date(2027, 2, 20, 9, 0, 0, 0, time.Local)} {
		f := fx.at(day)
		res, err := Evaluate(f.ctx, f.eng, f.h, 2026, engine.PlanRequest{Scenario: sid})
		if err != nil {
			t.Fatal(err)
		}
		h := card(t, res, "h")
		if h.Fit.State != "tooLate" || h.Fit.Reason != late || h.InPlan.Tax != 0 || h.How != "Choose Directly to put money into Maria's health savings account by Apr 15, 2027." {
			t.Errorf("%s: %+v how %q", day.Format("Jan 2"), h.Fit, h.How)
		}
		if d := card(t, f.evaluate(t, plan(strategy("h", "s04", map[string]any{"person": "spouse"}))), "h"); d.Fit.State != "fits" || d.InPlan.Tax >= 0 {
			t.Errorf("%s: directly %+v", day.Format("Jan 2"), d.Fit)
		}
	}
	feb := fx.at(time.Date(2027, 2, 20, 9, 0, 0, 0, time.Local))
	fu, err := FollowUp(feb.ctx, feb.eng, feb.h, 2026, sid)
	if err != nil {
		t.Fatal(err)
	}
	if fu.Items[1].Words != "Health savings account through payroll: planned $4,750 · Maria's W-2 box 12 W shows $0 · still an estimate: check box 12 W when the real W-2 comes" {
		t.Errorf("follow-up with the estimate: %+v", fu.Items[1])
	}
	paper := func(w string) {
		t.Helper()
		docs, err := feb.h.Documents(feb.ctx, 2026)
		if err != nil {
			t.Fatal(err)
		}
		for _, d := range docs {
			if d.Label == "W-2 Lakeview School District" {
				body := fmt.Sprintf(`{"status":"paper","issuerName":"Lakeview School District","issuerTin":"93-1234567","box1":5813000,"box2":700000,"box3":6113000,"box4":379006,"box5":6113000,"box6":88639,"box12":[{"code":"E","amount":300000},{"code":"W","amount":%s}],"retirementPlan":true}`, w)
				if _, err := feb.h.UpdateDocument(feb.ctx, 2026, d.ID, d.Rev, nil, nil, nil, json.RawMessage(body)); err != nil {
					t.Fatal(err)
				}
			}
		}
	}
	paper("475000")
	res, err := Evaluate(feb.ctx, feb.eng, feb.h, 2026, engine.PlanRequest{Scenario: sid})
	if err != nil {
		t.Fatalf("the plan after the real W-2: %v", err)
	}
	if h := card(t, res, "h"); h.Fit.State != "tooLate" || h.InPlan.Tax != 0 {
		t.Errorf("card after the real W-2: %+v", h.Fit)
	}
	if _, err := feb.eng.Year(feb.ctx, feb.h, 2026, &engine.PlanRequest{Scenario: sid}); err != nil {
		t.Errorf("the engine's run after the real W-2: %v", err)
	}
	fu, err = FollowUp(feb.ctx, feb.eng, feb.h, 2026, sid)
	if err != nil {
		t.Fatal(err)
	}
	// family $8,750 + $1,000 catch-up − $5,000 put in − $4,750 code W = no room left
	if fu.Items[1].Words != "Health savings account through payroll: planned to fill up the account · Maria's W-2 box 12 W shows $4,750 · no room left · done ✓" || fu.Items[1].State != "done" {
		t.Errorf("follow-up with the real W-2: %+v", fu.Items[1])
	}
	paper("200000")
	fu, err = FollowUp(feb.ctx, feb.eng, feb.h, 2026, sid)
	if err != nil {
		t.Fatal(err)
	}
	if fu.Items[1].Words != "Health savings account through payroll: planned to fill up the account · Maria's W-2 box 12 W shows $2,000 · $2,750 of room left (it can still go in directly until Apr 15, 2027)" || fu.Items[1].State != "partly" {
		t.Errorf("follow-up with less code W: %+v", fu.Items[1])
	}
	// a new plan through payroll without a pay stub isn't refused either: its
	// card says what it needs
	nostub := newFixture(t, nil)
	c := card(t, nostub.evaluate(t, plan(strategy("h", "s04", map[string]any{"person": "spouse", "route": "payroll", "amount": 1000}))), "h")
	if c.Fit.State != "doesntFit" || c.InPlan.Tax != 0 || c.Fit.Reason != "Through payroll needs Maria's latest pay stub (Documents, W-2, Estimate from a pay stub) with paychecks left in 2026. Directly, money for 2026 can still go in until Apr 15, 2027." {
		t.Errorf("payroll without a pay stub: %+v", c.Fit)
	}
}

// The room words follow the calculator's Form 8889: the months before
// Medicare, the family limit shared by two accounts, the catch-up beside the
// limit, and 2027's amounts.
func TestS04RoomWords(t *testing.T) {
	d := ferrante()
	d.sections["hsa"] = `{"people":[{"person":"spouse","coverage":["family","family","family","family","family","family","family","family","family","family","family","family"],"medicareStart":"2026-07-01","contributions":[],"fundingDistribution":0}]}`
	c := card(t, newFixture(t, d).evaluate(t, plan(strategy("h", "s04", map[string]any{"person": "spouse"}))), "h")
	// ($8,750 + $1,000) for 6 of 12 months = $4,875
	if c.Room != "Room: $4,875 left for 2026: the $8,750 family limit plus the $1,000 catch-up at 55 or older, for 6 months of high-deductible coverage (Medicare began Jul 1), less W-2 code W and what was already put in." ||
		control(t, c, "amount").Value != 4875 {
		t.Errorf("Medicare from July: %q", c.Room)
	}
	d = ferrante()
	d.sections["hsa"] = `{"people":[{"person":"taxpayer","coverage":["self","self","self","self","self","self","self","self","self","self","self","self"],"medicareStart":"","contributions":[],"fundingDistribution":0},
	 {"person":"spouse","coverage":["family","family","family","family","family","family","family","family","family","family","family","family"],"medicareStart":"","contributions":[],"fundingDistribution":0}]}`
	fx := newFixture(t, d)
	res := fx.evaluate(t, plan(strategy("a", "s04", map[string]any{"person": "taxpayer"}), strategy("b", "s04", map[string]any{"person": "spouse"})))
	// Maria's family coverage makes both family: $8,750 split in half, plus each one's $1,000 catch-up
	if a := card(t, res, "a"); a.Room != "Room: $5,375 left for 2026: Harold's share of the $8,750 family limit (shared with Maria's account) plus the $1,000 catch-up at 55 or older, for 12 months of high-deductible coverage, less W-2 code W and what was already put in." ||
		Line(fx.base(t).Calc, "f1040", "ws.hsa.taxpayer.room") != 5375 {
		t.Errorf("shared: %q", a.Room)
	}
	fx = newFixture(t, nil)
	if _, err := fx.eng.StartNextYear(fx.ctx, fx.h, 2026, engine.NextYearRequest{RaisePercent: 3}); err != nil {
		t.Fatal(err)
	}
	r, err := Evaluate(fx.ctx, fx.eng, fx.h, 2027, engine.PlanRequest{Name: "2027", Plan: plan(strategy("h", "s04", map[string]any{"person": "spouse"}))})
	if err != nil {
		t.Fatal(err)
	}
	if h := card(t, r, "h"); !strings.HasPrefix(h.Room, "Room: $10,000 left for 2027: the $9,000 family limit plus the $1,000 catch-up at 55 or older, for 12 months") {
		t.Errorf("2027: %q", h.Room)
	}
}

// "Did it?" refuses a negative amount in plain words; after the plan is
// renamed, its card keeps the mark and names the plan the entry came from.
func TestDidItAfterARename(t *testing.T) {
	fx := newFixture(t, nil)
	sid := fx.save(t, "Max savings", plan(strategy("h", "s04", map[string]any{"person": "spouse"})))
	feb := fx.at(time.Date(2027, 2, 20, 9, 0, 0, 0, time.Local))
	_, err := DidIt(feb.ctx, feb.eng, feb.h, 2026, sid, engine.DidItRequest{Strategy: "h", Amount: -100})
	if ae := apperr.As(err); ae == nil || ae.Field != "amount" || !strings.Contains(ae.Error(), "can't be negative") {
		t.Errorf("a negative amount: %v", err)
	}
	if _, err := DidIt(feb.ctx, feb.eng, feb.h, 2026, sid, engine.DidItRequest{Strategy: "h"}); err != nil {
		t.Fatal(err)
	}
	s, err := feb.h.Scenario(feb.ctx, 2026, sid)
	if err != nil {
		t.Fatal(err)
	}
	name := "Max savings 2027"
	if _, err := feb.h.UpdateScenario(feb.ctx, 2026, sid, s.Rev, &name, nil, s.Data); err != nil {
		t.Fatal(err)
	}
	ev, err := Evaluate(feb.ctx, feb.eng, feb.h, 2026, engine.PlanRequest{Scenario: sid})
	if err != nil {
		t.Fatal(err)
	}
	if h := card(t, ev, "h"); h.DidIt != "Added Feb 20, 2027 from plan Max savings" || h.Adjusted != "" {
		t.Errorf("after the rename: didIt %q adjusted %q", h.DidIt, h.Adjusted)
	}
	fu, err := FollowUp(feb.ctx, feb.eng, feb.h, 2026, sid)
	if err != nil {
		t.Fatal(err)
	}
	if fu.Items[0].State != "done" || fu.Items[0].DidIt {
		t.Errorf("follow-up after the rename: %+v", fu.Items[0])
	}
}

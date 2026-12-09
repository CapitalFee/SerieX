package strategies

import (
	"testing"

	"seriextax/internal/calc"
	"seriextax/internal/engine"
)

// TestTwoYearWords checks the words of every kind of two-year result.
func TestTwoYearWords(t *testing.T) {
	ty := func(this, next int64) *engine.TwoYears {
		return &engine.TwoYears{Years: []int{2026, 2027}, This: this, Next: next, Both: this + next}
	}
	cases := []struct {
		t        *engine.TwoYears
		ph       TwoYearPhrases
		about    bool
		words, h string
	}{
		{ty(-66, 374), TwoYearPhrases{This: "your cash gift deduction rises from $1,700 to the $2,000 limit", Next: "no gifts left to deduct"}, true,
			"Saves $66 now (your cash gift deduction rises from $1,700 to the $2,000 limit); costs about $374 in 2027 (no gifts left to deduct). Not worth it over two years: costs $308 more.",
			"Saves $66 now, costs about $374 in 2027: not worth it over two years"},
		{ty(-641, 374), TwoYearPhrases{}, false,
			"Saves $641 now; costs $374 in 2027. Worth it over two years: saves $267.",
			"Saves $641 now, costs $374 in 2027: saves $267 over two years"},
		{ty(-200, 0), TwoYearPhrases{Note: "A note."}, true,
			"Saves $200 now; no change in 2027. Over two years it saves $200. A note.",
			"Saves $200 now, no change in 2027: saves $200 over two years"},
		{ty(-500, 500), TwoYearPhrases{}, true,
			"Saves $500 now; costs about $500 in 2027. Over two years it comes out even.",
			"Saves $500 now, costs about $500 in 2027: even over two years"},
		{ty(0, 0), TwoYearPhrases{}, true,
			"No change in tax now; no change in 2027. Over two years it comes out even.",
			"No change in tax in 2026 or 2027"},
		{ty(40, -100), TwoYearPhrases{}, true,
			"Costs $40 now; saves about $100 in 2027. Over two years it saves $60.",
			"Costs $40 now, saves about $100 in 2027: saves $60 over two years"},
	}
	for i, c := range cases {
		if w := twoYearWords(c.t, c.ph, c.about); w != c.words {
			t.Errorf("%d: words %q, want %q", i, w, c.words)
		}
		if h := twoYearHeadline(c.t, c.about); h != c.h {
			t.Errorf("%d: headline %q, want %q", i, h, c.h)
		}
	}
}

// TestTimingStack: three timing cards in one plan are measured on top of
// each other in both years, so their next-year parts add up to the plan's
// next-year change figured by hand, and their this-year parts to the plan's.
func TestTimingStack(t *testing.T) {
	fx := newFixture(t, withBill(ferrante(), propertyBill))
	p := plan(strategy("b", "s09", map[string]any{}), strategy("p", "s12", map[string]any{}),
		strategy("i", "s13", map[string]any{"kind": "bonus", "person": "taxpayer", "amount": 4000}))
	res := fx.evaluate(t, p)
	var this, next int64
	for _, id := range []string{"b", "p", "i"} {
		c := card(t, res, id)
		if c.TwoYears == nil {
			t.Fatalf("card %s has no two years", id)
		}
		this += c.TwoYears.This
		next += c.TwoYears.Next
	}
	if this != res.Result.TaxChange {
		t.Errorf("this year: cards %d, plan %d", this, res.Result.TaxChange)
	}
	base := fx.base(t)
	n := engine.CloneInput(base.Input)
	n.Year = 2027
	n0, err := calc.Compute(n)
	if err != nil {
		t.Fatal(err)
	}
	ny, err := NextYearOf(fx.ctx, mustEnv(t, fx))
	if err != nil {
		t.Fatal(err)
	}
	in := engine.CloneInput(ny.Input)
	// the bonus card's own change to 2027, applied by its item
	env := mustEnv(t, fx)
	st := NewStack(env)
	it := &Item{ID: "i", Type: "s13", Enabled: true, Params: Encode(map[string]any{"kind": "bonus", "person": "taxpayer", "amount": 4000}), Def: Lookup("s13")}
	if err := it.Def.Apply(st, it); err != nil || it.NextYear == nil {
		t.Fatalf("apply: %v", err)
	}
	in.Itemized.Charity.Cash50.Cents -= 170000
	in.Itemized.RealEstateTax.Cents -= 280000
	it.NextYear(&in)
	n1, err := calc.Compute(in)
	if err != nil {
		t.Fatal(err)
	}
	if got := TotalTax(n1) - TotalTax(n0); got != next {
		t.Errorf("2027: cards %d, by hand %d", next, got)
	}
	waterfallAddsUp(t, res)
}

func mustEnv(t testing.TB, fx *fixture) *Env {
	t.Helper()
	b := fx.base(t)
	e, err := NewEnv(b, b, engine.PlanBand{})
	if err != nil {
		t.Fatal(err)
	}
	return e
}

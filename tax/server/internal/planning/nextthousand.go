package planning

import (
	"context"
	"fmt"
	"math"
	"strings"

	"seriextax/internal/apperr"
	"seriextax/internal/calc"
	"seriextax/internal/engine"
	"seriextax/internal/store"
	"seriextax/internal/strategies"
)

// NextPoints is how many points "What the next $1,000 costs" has.
const NextPoints = 40

// NextStep is the dollars between two points: the chart covers the next
// $40,000, far enough to show the thresholds near most households. Every
// point sits on a whole $1,000, so below $100,000 of taxable income each
// one lands on a row of the Tax Table, whose $50 rows set the tax there.
const NextStep = 1000

// nextKinds are the kinds of money the chart can add.
var nextKinds = map[string]string{
	"wages":         "wages",
	"ira":           "IRA money",
	"longTermGains": "long-term gains",
	"deductions":    "deductions",
}

// NextThousand is "What the next $1,000 costs" (final-ux 8.4): the tax on
// the next $1,000 of wages, IRA money or long-term gains (or the tax the next
// $1,000 of deductions saves) at each of about 40 points, figured by running
// the calculator, so hidden rates show (22% now; 25.8% once the 3.8% tax on
// investment income starts). The tax is the total tax less the refundable
// credits, as "Tax on your next $100" counts it.
func NextThousand(ctx context.Context, eng *engine.Engine, h *store.Household, year int, kind string, req engine.PlanRequest) (*engine.NextThousand, error) {
	if kind == "" {
		kind = "wages"
	}
	what, ok := nextKinds[kind]
	if !ok {
		return nil, apperr.Validation("kind", "Choose wages, ira, longTermGains or deductions.")
	}
	p, err := prepare(ctx, eng, h, year, &req)
	if err != nil {
		return nil, err
	}
	run := p.run
	points := NextPoints
	if kind == "deductions" {
		// deductions can't take income below zero
		points = int(min(int64(NextPoints), max(0, (run.Calc.Summary.AGI-NextStep)/NextStep+1)))
	}
	changes := make([]func(*calc.Input), points+1)
	for k := range changes {
		x := int64(k) * NextStep
		changes[k] = func(in *calc.Input) { addMoney(in, kind, x) }
	}
	res, errs := run.AltMany(ctx, changes)
	for _, err := range errs {
		if err != nil {
			return nil, err
		}
	}
	out := &engine.NextThousand{Kind: kind, Step: NextStep, Points: []engine.NextPoint{}}
	for k := 0; k < points; k++ {
		t := netTax(res[k+1]) - netTax(res[k])
		if kind == "deductions" {
			t = -t
		}
		out.Points = append(out.Points, engine.NextPoint{Extra: int64(k) * NextStep, Tax: t, Rate: float64(t) / NextStep})
	}
	out.Words = nextWords(what, kind, out.Points, res)
	return out, nil
}

// netTax is the total tax less the refundable credits.
func netTax(r *calc.Result) int64 { return r.Summary.TotalTax - r.Summary.RefundableCredits }

// addMoney adds dollars of one kind of money to a return.
func addMoney(in *calc.Input, kind string, dollars int64) {
	if dollars == 0 {
		return
	}
	c := dollars * 100
	src := "planning:next1000"
	switch kind {
	case "wages":
		// on the W-2 with the most wages, so no second employer appears
		best := -1
		for i, w := range in.W2s {
			if best < 0 || w.Wages.Cents > in.W2s[best].Wages.Cents {
				best = i
			}
		}
		if best < 0 {
			in.W2s = append(in.W2s, calc.W2{Owner: calc.Taxpayer, Employer: "More wages (planning)"})
			best = len(in.W2s) - 1
		}
		w := &in.W2s[best]
		w.Wages.Cents += c
		w.SSWages.Cents += c
		w.MedicareWages.Cents += c
	case "ira":
		in.Retirement = append(in.Retirement, calc.Retirement{Owner: calc.Taxpayer, Payer: "More IRA money (planning)",
			Gross: calc.Amount{Cents: c, Src: src}, Taxable: calc.Amount{Cents: c, Src: src}, Codes: "7", IRA: true})
	case "longTermGains":
		in.CapitalGains.LongTermOther.Cents += c
		in.CapitalGains.LongTermOther.Src = src
	case "deductions":
		in.Adjustments.Other = append(in.Adjustments.Other, calc.LineAmount{Line: "24z", Amount: calc.Amount{Cents: c, Src: src}, Type: "More deductions (planning)"})
	}
}

// nextWords says what the next $1,000 costs now and where that changes:
// "Tax on the next $1,000 of wages: $220 now (22%); $258 (25.8%) after
// $9,000 more, as the 3.8% tax on investment income starts."
func nextWords(what, kind string, ps []engine.NextPoint, res []*calc.Result) string {
	if len(ps) == 0 {
		return "There is no income left for more deductions to lower."
	}
	lead := "Tax on the next $1,000 of " + what
	if kind == "deductions" {
		lead = "Tax the next $1,000 of deductions saves"
	}
	parts := []string{fmt.Sprintf("%s: %s now (%s)", lead, money(ps[0].Tax), pctWords(ps[0].Rate))}
	last := 0 // the point the words last named
	for k := 1; k < len(ps) && len(parts) < 4; k++ {
		if abs64(ps[k].Tax-ps[last].Tax) <= 2 {
			continue // the Tax Table's rounding, not a new rate
		}
		if k+1 < len(ps) && abs64(ps[k+1].Tax-ps[k].Tax) > 2 {
			continue // a $1,000 that straddles the change: name where the new rate holds
		}
		w := fmt.Sprintf("%s (%s) after %s more", money(ps[k].Tax), pctWords(ps[k].Rate), money(ps[k].Extra))
		// what differs between where the last rate held in full (the end of
		// its $1,000) and where this one does
		if why := whyRate(res[last+1], res[k+1]); why != "" {
			w += ", as " + why
		}
		parts = append(parts, w)
		last = k
	}
	return strings.Join(parts, "; ") + "."
}

// whyRate names what starts between the result at one point (before) and
// the result $1,000 past the next point (b).
func whyRate(before, b *calc.Result) string {
	fa, fb := featuresOf(before), featuresOf(b)
	var ws []string
	if fb.rate != fa.rate {
		ws = append(ws, "the "+rateWords(fb.rate)+" bracket starts")
	}
	if fb.niit && !fa.niit {
		ws = append(ws, "the 3.8% tax on investment income starts")
	}
	if fb.niitFull && !fa.niitFull && fa.niit {
		ws = append(ws, "the 3.8% tax already reaches all your investment income")
	}
	if fb.medicare && !fa.medicare {
		ws = append(ws, "the 0.9% extra Medicare tax starts")
	}
	if fb.amt && !fa.amt {
		ws = append(ws, "the alternative minimum tax starts")
	}
	if fb.gains != fa.gains && fb.gains > fa.gains {
		ws = append(ws, "dividends and gains move to "+rateWords(fb.gains))
	}
	if strategies.Line(b, "f1040", "19") < strategies.Line(before, "f1040", "19") {
		ws = append(ws, "the child tax credit shrinks")
	}
	return joinWords(ws)
}

// features are what can make a dollar cost a different amount of tax.
type features struct {
	rate, gains                   float64
	niit, niitFull, medicare, amt bool
}

func featuresOf(r *calc.Result) features {
	f := features{rate: r.Summary.Bracket.Rate}
	if r.Summary.Bracket.PreferentialIncome > 0 {
		f.gains = r.Summary.Bracket.CapitalGainRate
	}
	f.niit = strategies.Line(r, "f8960", "17") > 0
	// Form 8960 line 16 is the smaller of the net investment income (line
	// 12) and the income over the threshold (line 15): once it is all the
	// investment income, more ordinary income adds no 3.8% tax
	f.niitFull = f.niit && strategies.Line(r, "f8960", "16") >= strategies.Line(r, "f8960", "12")
	// Form 8959 line 7 is the tax on Medicare wages; line 18 is the total
	// (2025) or the tax on self-employment income (2026)
	f.medicare = strategies.Line(r, "f8959", "7") > 0 || strategies.Line(r, "f8959", "18") > 0
	f.amt = strategies.Line(r, "f6251", "11") > 0
	return f
}

// pctWords writes a rate as "22%" or "25.8%".
func pctWords(r float64) string {
	p := math.Round(r*1000) / 10
	if p == math.Trunc(p) {
		return fmt.Sprintf("%d%%", int64(p))
	}
	return fmt.Sprintf("%.1f%%", p)
}

func abs64(v int64) int64 {
	if v < 0 {
		return -v
	}
	return v
}

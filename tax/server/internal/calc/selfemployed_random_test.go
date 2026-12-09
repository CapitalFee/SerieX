package calc

import (
	"context"
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"strings"
	"testing"

	"seriextax/internal/forms"
)

// Many varied self-employed households (a fixed seed, so the run repeats)
// through the whole return: no error, the totals that must agree do, every
// line is explained, and the forms of every tenth return fill the official
// PDFs in strict mode.
func TestSelfEmployedRandomInvariants(t *testing.T) {
	rng := rand.New(rand.NewPCG(2026, 1099))
	amt := func(max int64) Amount {
		if rng.IntN(3) == 0 {
			return Amount{}
		}
		return Cents(rng.Int64N(max * 100))
	}
	pick := func() *bool {
		switch rng.IntN(3) {
		case 0:
			return seYes()
		case 1:
			return seNo()
		}
		return nil
	}
	statuses := []string{"single", "mfj", "mfs", "hoh", "qss"}
	plans := []string{"sep", "solo401k", "simple"}
	seen := map[string]int{}
	defer func() {
		for _, k := range []string{"f8995", "f8995a", "f8995a copy 2", "phase-in", "Form 7206", "tips", "statutory", "simple", "simple general limits", "solo401k", "sep", "loss", "SE under $400", "minimum deduction", "QBI form not needed", "pdf",
			"excess deferral", "church and a business", "loss column with wages"} {
			if seen[k] == 0 {
				t.Errorf("no household reached %q", k)
			}
		}
		t.Logf("paths reached: %v", seen)
	}()
	for i := 0; i < 300; i++ {
		year := 2025 + rng.IntN(3)
		st := statuses[rng.IntN(len(statuses))]
		in := Input{Year: year, FilingStatus: st, Taxpayer: person(fmt.Sprintf("%d-%02d-10", 1945+rng.IntN(60), 1+rng.IntN(12)))}
		owners := []Owner{Taxpayer}
		if st == "mfj" {
			in.Spouse = personP(fmt.Sprintf("%d-04-04", 1945+rng.IntN(60)))
			owners = append(owners, Spouse)
		}
		for _, o := range owners {
			if rng.IntN(2) == 0 {
				w := w2(o, rng.Int64N(250000))
				w.SSWages = Cents(min64(w.Wages.Cents, 18450000))
				w.FedWithheld = amt(30000)
				if rng.IntN(4) == 0 {
					w.Box12 = []Box12{{Code: "D", Amount: amt(30000)}}
				}
				if rng.IntN(6) == 0 {
					w.QualifiedTips = amt(20000)
				}
				in.W2s = append(in.W2s, w)
			}
		}
		se := &in.SelfEmployment
		var premiums, contributions int64
		for j := 0; j < 1+rng.IntN(5); j++ {
			o := owners[rng.IntN(len(owners))]
			var b Business
			if rng.IntN(10) == 0 {
				b = seStatutory(o, fmt.Sprintf("Route %d", j), rng.Int64N(120000))
			} else {
				b = Business{Owner: o, Name: fmt.Sprintf("Business %d", j), MateriallyParticipated: pick(), SpecifiedService: pick(),
					Receipts: []Receipt{{Form: "1099-NEC", Amount: amt(250000)}, {Form: "1099-K", Amount: amt(80000)}, {Amount: amt(20000)}}}
				if rng.IntN(5) == 0 {
					b.Tips = []PayerTip{{PayerTIN: "12-3456789", Amount: amt(15000)}}
				}
				if rng.IntN(3) == 0 {
					b.HealthInsurance = amt(20000)
					premiums += dollars(b.HealthInsurance.Cents)
				}
			}
			b.Returns = amt(2000)
			b.Expenses = BusinessExpenses{Advertising: amt(5000), Supplies: amt(30000), RentProperty: amt(40000), Meals: amt(3000), Wages: amt(60000),
				VehicleLoanInterest: amt(2000), OtherInterest: amt(1000), Depreciation: amt(5000)}
			if rng.IntN(3) == 0 {
				late := rng.Int64N(5000)
				v := Vehicle{BusinessMiles: 5000 + rng.Int64N(20000), ParkingTolls: amt(800)}
				if rng.IntN(2) == 0 {
					v.BusinessMilesLate = &late
				}
				if rng.IntN(4) == 0 {
					v.Method, v.ActualExpenses = "actual", amt(9000)
				}
				b.Vehicles = append(b.Vehicles, v)
			}
			if rng.IntN(3) == 0 {
				b.HomeOffice = &HomeOffice{HomeSquareFeet: 2500, BusinessSquareFeet: rng.Int64N(500), Months: rng.IntN(13)}
			}
			if rng.IntN(5) == 0 {
				b.Inventory = &Inventory{Method: "cost", Beginning: amt(5000), Purchases: amt(20000), Ending: amt(5000)}
			}
			for k := 0; k < rng.IntN(12); k++ {
				b.OtherExpenses = append(b.OtherExpenses, OtherExpense{Description: fmt.Sprintf("Other %d", k), Amount: amt(500)})
			}
			if rng.IntN(3) == 0 {
				w := amt(80000)
				b.W2Wages, b.UBIA = &w, amt(200000)
			}
			se.Businesses = append(se.Businesses, b)
		}
		for _, o := range owners {
			if rng.IntN(3) == 0 {
				c := SERetirementContribution{Owner: o, Plan: plans[rng.IntN(len(plans))], Amount: amt(60000)}
				c.SimpleGeneralLimits = c.Plan == "simple" && rng.IntN(3) == 0
				if c.Plan == "solo401k" && rng.IntN(2) == 0 {
					// The parts, which can go over the deferral limits.
					c.Amount, c.Deferral, c.CatchUp, c.Employer = Amount{}, amt(32000), amt(12000), amt(40000)
					contributions += dollars(c.Deferral.Cents) + dollars(c.CatchUp.Cents) + dollars(c.Employer.Cents)
				}
				contributions += dollars(c.Amount.Cents)
				se.Retirement = append(se.Retirement, c)
			}
		}
		if rng.IntN(15) == 0 {
			se.ChurchEmployeeIncome = []PersonAmount{{Owner: Taxpayer, Amount: amt(20000)}}
		}
		if rng.IntN(8) == 0 {
			in.Dividends = []Dividends{{Owner: Taxpayer, Payer: "REIT fund", Ordinary: Dollars(4000), Qualified: Dollars(1000), Section199A: Dollars(2000)}}
		}
		if rng.IntN(8) == 0 {
			se.QBILossCarryforward, se.REITLossCarryforward = amt(20000), amt(3000)
		}

		res, err := Compute(in)
		if err != nil {
			t.Fatalf("household %d (%d %s): %v", i, year, st, err)
		}
		s1 := seForm(res, "f1040s1", "", 0)
		line := func(f *Form, k string) int64 {
			if f == nil {
				return 0
			}
			return f.Lines[k]
		}
		var l31, l12, l13 int64
		for _, f := range res.Forms {
			switch f.ID {
			case "f1040sc":
				l31 += f.Lines["31"]
			case "f1040sse":
				l12 += f.Lines["12"]
				l13 += f.Lines["13"]
				if f.Lines["12"] != f.Lines["10"]+f.Lines["11"] || f.Lines["13"] != (f.Lines["12"]+1)/2 {
					t.Errorf("household %d: Schedule SE lines 10-13 %v", i, f.Lines)
				}
			}
		}
		if line(s1, "3") != l31 {
			t.Errorf("household %d: Schedule 1 line 3 = %d, Schedules C add to %d", i, line(s1, "3"), l31)
		}
		if line(s1, "15") != l13 || line(res.Form("f1040s2"), "4") != l12 {
			t.Errorf("household %d: SE tax %d / %d against Schedules SE %d / %d", i, line(res.Form("f1040s2"), "4"), line(s1, "15"), l12, l13)
		}
		if h := line(s1, "17"); h < 0 || h > premiums {
			t.Errorf("household %d: health insurance deduction %d with premiums %d", i, h, premiums)
		}
		if r := line(s1, "16"); r < 0 || r > contributions {
			t.Errorf("household %d: retirement deduction %d with contributions %d", i, r, contributions)
		}
		qbiLine := map[bool]string{false: "13a", true: "13b"}[year >= 2026]
		ded := res.Form("f1040").Lines[qbiLine]
		if f := res.Form("f8995"); f != nil {
			k, minDed := "15", int64(0)
			if year >= 2026 {
				k, minDed = "17", f.Lines["16"]
			}
			if ded != f.Lines[k] || ded > max64(f.Lines["14"], minDed) || ded < 0 {
				t.Errorf("household %d: QBI deduction %d against Form 8995 %v", i, ded, f.Lines)
			}
		}
		if f := seForm(res, "f8995a", "", 0); f != nil {
			k := "39"
			if year >= 2026 {
				k = "41"
			}
			if ded != f.Lines[k] || (f.Lines["40"] == 0 && ded > f.Lines["36"]) || ded < 0 {
				t.Errorf("household %d: QBI deduction %d against Form 8995-A %v", i, ded, f.Lines)
			}
		}
		if attached(res, "f8995") && attached(res, "f8995a") {
			t.Errorf("household %d: both Forms 8995 and 8995-A", i)
		}
		for name, ok := range map[string]bool{
			"f8995": attached(res, "f8995"), "f8995a": attached(res, "f8995a"), "f8995a copy 2": seForm(res, "f8995a", "", 1) != nil,
			"phase-in": line(seForm(res, "f8995a", "", 0), "22") > 0, "Form 7206": line(s1, "ws.f7206.1.1")+line(s1, "ws.f7206.2.1")+line(s1, "ws.f7206.3.1") > 0,
			"tips": line(res.Form("f1040s1a"), "6a.xii") > 0, "statutory": func() bool {
				for _, f := range res.Forms {
					if f.Checks["1.statutory_employee"] {
						return true
					}
				}
				return false
			}(),
			"simple":   line(s1, "ws.serp.you.simple_deducted")+line(s1, "ws.serp.spouse.simple_deducted") > 0,
			"solo401k": line(s1, "ws.serp.you.9")+line(s1, "ws.serp.spouse.9") > 0,
			"sep":      line(s1, "16") > 0, "loss": l31 < 0, "SE under $400": seUnused(res, "f1040sse", "taxpayer") != nil,
			"minimum deduction": line(res.Form("f8995"), "16") > 0 && year >= 2026,
			"simple general limits": func() bool {
				for _, c := range se.Retirement {
					if c.SimpleGeneralLimits && c.Amount.Cents > 0 {
						return true
					}
				}
				return false
			}(),
			"QBI form not needed": seUnused(res, "f8995", "") != nil || seUnused(res, "f8995a", "") != nil,
			"excess deferral":     seNote(res, NoteLimit, "is an excess deferral"),
			"church and a business": func() bool {
				f := seForm(res, "f1040sse", "taxpayer", 0)
				return f != nil && f.Lines["4c"] > 0 && f.Lines["5b"] > 0
			}(),
			"loss column with wages": func() bool {
				for _, f := range res.Forms {
					if f.ID == "f8995a" {
						for _, k := range []string{"A", "B", "C"} {
							if strings.HasPrefix(f.Explain["4."+k].Formula, "0: ") || strings.HasPrefix(f.Explain["7."+k].Formula, "0: ") {
								return true
							}
						}
					}
				}
				return false
			}(),
		} {
			if ok {
				seen[name]++
			}
		}
		for _, f := range append(append([]*Form(nil), res.Forms...), res.Unused...) {
			for k := range f.Lines {
				e := f.Explain[k]
				if e.Label == "" || e.Ref == "" || (e.Formula == "" && !strings.HasPrefix(k, "ws.")) {
					t.Errorf("household %d: %s line %s has no complete explanation", i, f.ID, k)
				}
				// The inputs of this module's lines point to lines that exist.
				switch {
				case f.ID == "f1040sc", f.ID == "f1040sse", f.ID == "f8995", f.ID == "f8995a",
					f.ID == "f1040s1" && (strings.HasPrefix(k, "ws.serp.") || strings.HasPrefix(k, "ws.sehi.") || strings.HasPrefix(k, "ws.f7206.")):
					seCheckInputs(t, fmt.Sprintf("household %d", i), res, f, k, false, false)
				}
			}
		}
		// The core's lines fed by this module list what they add up.
		for _, c := range []struct {
			f   *Form
			key string
		}{{s1, "3"}, {s1, "15"}, {s1, "16"}, {s1, "17"}, {res.Form("f1040s2"), "4"}, {res.Form("f1040"), qbiLine}} {
			if c.f != nil && c.f.Lines[c.key] != 0 {
				seCheckInputs(t, fmt.Sprintf("household %d", i), res, c.f, c.key, true, true)
			}
		}
		// SIMPLE IRA: never more deducted than the most a SIMPLE IRA takes;
		// SEP and solo 401(k): never more than the contributions that count
		// (excess deferrals left out) or step 21.
		for _, col := range []string{"you", "spouse"} {
			k := "ws.serp." + col + "."
			if d, m := line(s1, k+"simple_deducted"), line(s1, k+"simple_max"); d > m {
				t.Errorf("household %d: SIMPLE deducted %d over the most %d", i, d, m)
			}
			if d := line(s1, k+"sepk_deducted"); d > line(s1, k+"sepk_pretax") || d > line(s1, k+"21") || d < 0 {
				t.Errorf("household %d: SEP and solo 401(k) deducted %d with %d counted and step 21 %d", i, d, line(s1, k+"sepk_pretax"), line(s1, k+"21"))
			}
			if line(s1, k+"deducted") != 0 {
				seCheckInputs(t, fmt.Sprintf("household %d", i), res, s1, k+"deducted", true, true)
			}
		}
		// The qualified business income of each business, Form 8995-A line 2
		// and taxable income before the deduction list inputs that add up.
		for _, f := range append(append([]*Form(nil), res.Forms...), res.Unused...) {
			switch f.ID {
			case "f8995", "f8995a":
				for k, e := range f.Explain {
					if strings.HasPrefix(e.Label, "Qualified business income, ") || (k == "11" && f.ID == "f8995" || k == "33" && f.ID == "f8995a") && f.Lines[k] > 0 {
						seCheckInputs(t, fmt.Sprintf("household %d", i), res, f, k, true, false)
					}
				}
			}
		}
		// A Form 8995 or 8995-A that is not attached has nothing on it.
		if f := seUnused(res, "f8995", ""); f != nil {
			for _, k := range []string{"1i.c", "1ii.c", "1iii.c", "1iv.c", "1v.c", "3", "6", "7"} {
				if f.Lines[k] != 0 {
					t.Errorf("household %d: unattached Form 8995 has line %s = %d", i, k, f.Lines[k])
				}
			}
		}
		if (seUnused(res, "f8995", "") != nil || seUnused(res, "f8995a", "") != nil) && ded != 0 {
			t.Errorf("household %d: a deduction of %d with an unattached qualified business income form", i, ded)
		}
		if f := res.Form("f8995"); f != nil {
			something := ded != 0 || f.Lines["3"] != 0 || f.Lines["6"] != 0 || f.Lines["7"] != 0
			for _, k := range []string{"1i.c", "1ii.c", "1iii.c", "1iv.c", "1v.c"} {
				something = something || f.Lines[k] != 0
			}
			if !something {
				t.Errorf("household %d: Form 8995 attached with nothing on it", i)
			}
		}
		if _, err := json.Marshal(res); err != nil {
			t.Fatal(err)
		}
		if i%10 == 0 && year <= 2026 {
			var ins []forms.Instance
			for _, f := range res.Forms {
				switch f.ID {
				case "f1040sc", "f1040sse", "f8995", "f8995a", "f1040s1", "f1040s1a":
					ins = append(ins, forms.Instance{Form: f.ID, Copy: f.Copy, Owner: f.Owner, Lines: f.Lines, Text: f.Text, Checks: f.Checks})
				}
			}
			out, err := forms.Assemble(context.Background(), year, ins, forms.Options{Strict: true})
			if err != nil {
				t.Errorf("household %d: filling the PDFs: %v", i, err)
				continue
			}
			seen["pdf"]++
			for _, is := range out.Issues {
				if is.Warning {
					t.Errorf("household %d: %s %s: %s", i, is.Label, is.Key, is.Message)
				}
			}
		}
	}
}

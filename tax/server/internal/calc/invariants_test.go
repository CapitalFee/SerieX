package calc

import (
	"fmt"
	"math/rand/v2"
	"strings"
	"testing"
)

// Many varied households (a fixed seed, so the run repeats) through the whole
// return: no error, and the rules every return must keep.
func TestRandomHouseholdsInvariants(t *testing.T) {
	rng := rand.New(rand.NewPCG(2026, 11))
	amt := func(max int64) Amount {
		if rng.IntN(3) == 0 {
			return Amount{}
		}
		return Cents(rng.Int64N(max * 100))
	}
	statuses := []string{"single", "mfj", "mfs", "hoh", "qss"}
	for i := 0; i < 400; i++ {
		year := 2025 + rng.IntN(3)
		st := statuses[rng.IntN(len(statuses))]
		in := Input{Year: year, FilingStatus: st, Taxpayer: person(fmt.Sprintf("%d-%02d-15", 1940+rng.IntN(70), 1+rng.IntN(12)))}
		in.Taxpayer.Blind = rng.IntN(15) == 0
		in.TaxpayerCanBeClaimed = rng.IntN(12) == 0
		if st == "mfj" {
			in.Spouse = personP(fmt.Sprintf("%d-06-01", 1940+rng.IntN(60)))
		}
		owners := []Owner{Taxpayer}
		if st == "mfj" {
			owners = append(owners, Spouse)
		}
		for j := 0; j < rng.IntN(4); j++ {
			w := w2(owners[rng.IntN(len(owners))], rng.Int64N(400000))
			w.FedWithheld = amt(60000)
			w.SSTax = Cents(min64(w.Wages.Cents*62/1000, 1200000))
			w.MedicareTax = Cents(w.Wages.Cents * 145 / 10000)
			w.RetirementPlan = rng.IntN(2) == 0
			if rng.IntN(5) == 0 {
				w.QualifiedTips = amt(20000)
				w.QualifiedOvertime = amt(15000)
			}
			in.W2s = append(in.W2s, w)
		}
		for j := 0; j < rng.IntN(3); j++ {
			in.Interest = append(in.Interest, Interest{Payer: fmt.Sprintf("Bank %d", j), Interest: amt(5000), TaxExempt: amt(2000), ForeignTax: amt(200)})
			in.Dividends = append(in.Dividends, Dividends{Payer: fmt.Sprintf("Fund %d", j), Ordinary: Cents(8000_00), Qualified: amt(8000), CapitalGain: amt(3000)})
		}
		for j := 0; j < rng.IntN(6); j++ {
			in.Sales = append(in.Sales, Sale{Description: fmt.Sprintf("Lot %d", j), Acquired: "01/02/2020", Sold: "06/01/2026",
				Proceeds: amt(50000), Basis: amt(50000), LongTerm: rng.IntN(2) == 0, Form1099: "B", BasisReported: rng.IntN(2) == 0})
		}
		if rng.IntN(3) == 0 {
			in.Retirement = append(in.Retirement, Retirement{Payer: "IRA", Gross: amt(60000), Codes: []string{"7", "1", "G"}[rng.IntN(3)], IRA: true})
		}
		if rng.IntN(3) == 0 {
			in.SocialSecurity = append(in.SocialSecurity, SocialSecurity{Net: amt(45000)})
		}
		if rng.IntN(4) == 0 {
			in.Adjustments.IRA = []IRAContribution{{Owner: Taxpayer, Traditional: amt(8000)}}
			in.Adjustments.StudentLoanInterest = amt(3000)
		}
		if rng.IntN(2) == 0 {
			in.Itemized = ItemizedItems{Medical: amt(20000), StateLocalIncomeTax: amt(40000), RealEstateTax: amt(20000),
				Mortgages: []Mortgage{{Lender: "Bank", Interest: amt(40000), AverageBalance: amt(1200000), Insurance: amt(2000)}},
				Charity:   CharityItems{Cash50: amt(20000), CapGain50: amt(10000), Cash30: amt(3000)}}
		}
		for j := 0; j < rng.IntN(4); j++ {
			in.Dependents = append(in.Dependents, child(fmt.Sprintf("%d-03-03", 2000+rng.IntN(27))))
		}
		res, err := Compute(in)
		if err != nil {
			t.Fatalf("household %d (%d %s): %v", i, year, st, err)
		}
		s := res.Summary
		f := res.Form("f1040")
		if s.TaxableIncome < 0 || s.Tax < 0 || s.TotalTax < 0 || s.Credits > s.Tax+s.OtherTaxes+f.Lines["17"] {
			t.Errorf("household %d: negative or impossible totals %+v", i, s)
		}
		if s.TaxableIncome != max0(s.AGI-s.Deduction-s.OtherDeductions) {
			t.Errorf("household %d: taxable income %d, AGI %d less deductions %d and %d", i, s.TaxableIncome, s.AGI, s.Deduction, s.OtherDeductions)
		}
		if s.Payments-s.TotalTax != s.Overpaid-s.AmountOwed {
			t.Errorf("household %d: payments and tax do not balance", i)
		}
		if s.Tax > RegularTax(mustYear(t, year), st, s.TaxableIncome) {
			t.Errorf("household %d: tax %d above the tax at ordinary rates", i, s.Tax)
		}
		if f.Lines["22"] != max0(f.Lines["18"]-f.Lines["21"]) {
			t.Errorf("household %d: line 22", i)
		}
		for _, fm := range res.Forms {
			for k := range fm.Lines {
				if e := fm.Explain[k]; e.Label == "" || e.Ref == "" {
					t.Errorf("household %d: %s %s unexplained", i, fm.ID, k)
				}
				if strings.Contains(k, " ") {
					t.Errorf("household %d: bad key %q", i, k)
				}
			}
		}
		if lim := res.Form("f1040sd"); lim != nil && lim.Lines["21"] < -3000 {
			t.Errorf("household %d: capital loss %d over the limit", i, lim.Lines["21"])
		}
	}
}

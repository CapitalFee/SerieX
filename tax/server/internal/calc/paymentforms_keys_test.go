package calc

import (
	"bufio"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// mapKeys reads the line keys of an official form's field map (the forms
// package's tab-separated files), or nil when the file isn't there.
func mapKeys(t *testing.T, rev, form string) map[string]bool {
	t.Helper()
	f, err := os.Open(filepath.Join("..", "forms", "irs", rev, form+".tsv"))
	if err != nil {
		return nil
	}
	defer f.Close()
	keys := map[string]bool{}
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 1<<20), 1<<20)
	header := true
	for sc.Scan() {
		line := sc.Text()
		if strings.HasPrefix(line, "#") || strings.HasPrefix(line, "@") || line == "" {
			continue
		}
		if header { // the column names
			header = false
			continue
		}
		keys[strings.SplitN(line, "\t", 2)[0]] = true
	}
	if err := sc.Err(); err != nil {
		t.Fatal(err)
	}
	return keys
}

// revisionOf is the field map each year's form uses (the forms catalog: the
// 2026 Form 1040-ES is final; Form 8283 Rev. December 2025 serves 2025 and
// 2026; other 2026 forms are IRS drafts).
func revisionOf(year int, form string) string {
	switch {
	case year == 2025 || form == "f8283":
		return "2025"
	case form == "f1040es":
		return "2026"
	}
	return "2026dft"
}

// Every box key the payment-form modules write exists in that year's
// official field map, so each value lands in a box of the PDF.
func TestPaymentFormKeysInFieldMaps(t *testing.T) {
	if mapKeys(t, "2025", "f8889") == nil {
		t.Skip("the forms package's field maps are not next to this package")
	}
	ours := map[string]bool{"f8889": true, "f2210": true, "f1040es": true, "f1040v": true, "f4868": true, "f8283": true, "f1040s1": true, "f1040s2": true}
	for _, year := range []int{2025, 2026} {
		var results []*Result
		// Health savings accounts of both spouses with every part of Form
		// 8889, a late estimated payment (penalty), box E, an extension and a
		// voucher.
		in := Input{Year: year, FilingStatus: "mfj", Taxpayer: person("1966-01-01"), Spouse: personP("1970-01-01"),
			W2s:      []W2{{Owner: Taxpayer, Employer: "Acme", Wages: Dollars(150000), FedWithheld: Dollars(10000), Box12: []Box12{{Code: "W", Amount: Dollars(9000)}}}},
			Interest: []Interest{{Payer: "Bank", Interest: Dollars(5000)}},
			Payments: PaymentItems{Estimated: Dollars(3000)},
			Itemized: ItemizedItems{StateLocalIncomeTax: Dollars(12000), RealEstateTax: Dollars(9000),
				Mortgages: []Mortgage{{Lender: "Bank", Interest: Dollars(15000), AverageBalance: Dollars(400000)}}, Charity: CharityItems{Noncash50: Dollars(5650)}},
			PaymentForms: PaymentForms{
				AsOf:      strconv.Itoa(year) + "-02-01",
				Prior:     &PriorYearTax{Tax: Dollars(15000), AGI: Dollars(140000)},
				Estimated: EstimatedTax{Payments: []DatedPayment{{Date: strconv.Itoa(year+1) + "-01-10", Amount: Dollars(3000)}}},
				Extension: Extension{Request: true, OutOfCountry: true, Disaster: year > 2025},
				HSA: []HSAPerson{
					{Owner: Taxpayer, Coverage: coverage("6", "family", "6", "self"), Contributions: Dollars(1000), FundingDistribution: Dollars(500), ArcherMSA: Dollars(100),
						Distributions:       []HSADistribution{{Gross: Dollars(900), Code: "1", Medical: Dollars(100), RolledOver: Dollars(50)}, {Gross: Dollars(300), Code: "3"}},
						LastMonthRuleIncome: Dollars(700), FundingDistributionIncome: Dollars(300)},
					{Owner: Spouse, Coverage: months("family"), Contributions: Dollars(2000)},
				},
				NoncashGifts: []NoncashGift{
					{Donee: "Goodwill", Description: "Clothing", Date: strconv.Itoa(year) + "-05-01", Acquired: "various", HowAcquired: "Purchase", Cost: Dollars(900), Value: Dollars(650), Method: "Thrift shop value"},
					{Donee: "Charity cars", Description: "2012 sedan, 140,000 miles", Vehicle: true, VIN: "1hgcm82633a004352", SoldByCharity: true, Date: strconv.Itoa(year) + "-07-01", Value: Dollars(5000), Method: "Form 1098-C gross proceeds"},
				},
			}}
		results = append(results, mustCompute(t, in))
		// Box B waiver and the Section A lines of every column.
		in.PaymentForms.Estimated.Waiver = "part"
		in.PaymentForms.Estimated.WaiverAmount = Dollars(5)
		results = append(results, mustCompute(t, in))
		for _, res := range results {
			for _, list := range [][]*Form{res.Forms, res.Unused} {
				for _, f := range list {
					if !ours[f.ID] {
						continue
					}
					keys := mapKeys(t, revisionOf(year, f.ID), f.ID)
					if keys == nil {
						t.Errorf("%d: no field map for %s", year, f.ID)
						continue
					}
					check := func(kind, k string) {
						if !strings.HasPrefix(k, "ws.") && !keys[k] {
							t.Errorf("%d %s: %s key %q is not in the field map", year, f.ID, kind, k)
						}
					}
					for k := range f.Lines {
						check("line", k)
					}
					for k := range f.Text {
						check("text", k)
					}
					for k := range f.Checks {
						check("check", k)
					}
				}
			}
		}
		for _, id := range []string{"f8889", "f2210", "f1040es", "f1040v", "f4868", "f8283"} {
			found := false
			for _, res := range results {
				if res.Form(id) != nil {
					found = true
				}
			}
			if !found {
				t.Errorf("%d: the key check never saw %s", year, id)
			}
		}
	}
}

// checkLineRefs checks that every line the payment forms name in an
// explanation exists, under the name the result's trace gives that form
// instance ("f8889@spouse:12", "f2210:19").
func checkLineRefs(t *testing.T, res *Result) {
	t.Helper()
	have := map[string]bool{}
	var all []*Form
	for _, list := range [][]*Form{res.Forms, res.Unused} {
		for _, f := range list {
			all = append(all, f)
			for k := range f.Lines {
				have[payLineRef(f, k)] = true
			}
		}
	}
	ours := map[string]bool{"f8889": true, "f2210": true, "f1040es": true, "f1040v": true, "f4868": true, "f8283": true}
	for _, f := range all {
		for k, e := range f.Explain {
			if !ours[f.ID] && !strings.HasPrefix(k, "ws.hsa.") && !strings.HasPrefix(k, "ws.es.") {
				continue
			}
			for _, x := range e.Inputs {
				if x.Line != "" && x.Cents != 0 && !have[x.Line] {
					t.Errorf("%s line %s names %s, which is not a line of the result", payLineRef(f, k), k, x.Line)
				}
			}
		}
	}
}

// The lines the payment forms name in their explanations exist, and the
// return lines that Forms 8889 and 2210 feed (written by the core in words)
// list each person's form line, adding up to the line, so the trace reaches
// the documents. A joint 2026 return: both spouses 55 or older with family
// coverage share the family limit (4,375 each, plus 1,000 each on line 7);
// the taxpayer's $900 payout ($100 medical) leaves $800 taxable and $160 of
// 20% tax, and $700 of last-month-rule income adds $70 of 10% tax. Line 13
// = 1,000 + 2,000. Taxable income 148,500 - 32,200 = 116,300, tax 15,010;
// Form 2210 line 9 = 90% of 15,240 = 13,716 against $10,000 withheld, so a
// penalty goes on line 38.
func TestPaymentFormTraceLinks(t *testing.T) {
	in := Input{Year: 2026, FilingStatus: "mfj", Taxpayer: person("1966-01-01"), Spouse: personP("1970-01-01"),
		W2s:      []W2{{Owner: Taxpayer, Employer: "Acme", Wages: Dollars(150000), FedWithheld: Dollars(10000), Box12: []Box12{{Code: "W", Amount: Dollars(2000).From("doc:w2/box12")}}}},
		Payments: PaymentItems{Estimated: Dollars(1000)},
		PaymentForms: PaymentForms{
			Prior:     &PriorYearTax{Tax: Dollars(15000), AGI: Dollars(140000)},
			Estimated: EstimatedTax{Payments: []DatedPayment{{Date: "2026-06-15", Amount: Dollars(1000).From("est:june")}}},
			HSA: []HSAPerson{
				{Owner: Taxpayer, Coverage: months("family"), Contributions: Dollars(1000).From("hsa:direct"), LastMonthRuleIncome: Dollars(700),
					Distributions: []HSADistribution{{Payer: "HSA Bank", Gross: Dollars(900), Code: "1", Medical: Dollars(100)}}},
				{Owner: Spouse, Coverage: months("family"), Contributions: Dollars(2000)},
			}}}
	res := mustCompute(t, in)
	checkLineRefs(t, res)
	expect(t, res, "f1040s1", map[string]int64{"8f": 1500, "13": 3000})
	expect(t, res, "f1040s2", map[string]int64{"13c": 160, "13d": 70})
	expect(t, res, "f1040", map[string]int64{"11a": 148500, "15": 116300, "16": 15010})
	refs := func(f *Form, key string) (out []string, sum int64) {
		for _, x := range f.Explain[key].Inputs {
			out = append(out, x.Line)
			sum += x.Cents
		}
		return out, sum
	}
	s1, s2, f1040 := res.Form("f1040s1"), res.Form("f1040s2"), res.Form("f1040")
	for _, c := range []struct {
		f    *Form
		key  string
		want []string
	}{
		{s1, "13", []string{"f8889@taxpayer:13", "f8889@spouse:13"}},
		{s1, "8f", []string{"f8889@taxpayer:16", "f8889@taxpayer:20"}},
		{s2, "13c", []string{"f8889@taxpayer:17b"}},
		{s2, "13d", []string{"f8889@taxpayer:21"}},
		{f1040, "38", []string{"f2210:19"}},
	} {
		got, sum := refs(c.f, c.key)
		if strings.Join(got, " ") != strings.Join(c.want, " ") || sum != c.f.Lines[c.key]*100 {
			t.Errorf("%s line %s inputs %v (sum %d cents, line %d)", c.f.ID, c.key, got, sum, c.f.Lines[c.key])
		}
	}
	if f1040.Lines["38"] == 0 {
		t.Error("a penalty was expected on line 38")
	}
	// Followed the way the result's trace follows them, the lines reach the
	// documents: the penalty reaches the June payment (through Form 2210
	// line 19, the underpayment of column (b) and its line 11), and the HSA
	// deduction reaches the payroll box and the contributions entered.
	if src := sourcesOf(res, "f1040:38"); !src["est:june"] {
		t.Errorf("line 38 sources %v", src)
	}
	if src := sourcesOf(res, "f1040s1:13"); !src["doc:w2/box12"] || !src["hsa:direct"] {
		t.Errorf("Schedule 1 line 13 sources %v", src)
	}
	// Within each person's Form 8889 the lines name that person's copy.
	if got, _ := refs(hsaForm8889(t, res, Spouse), "12"); strings.Join(got, " ") != "f8889@spouse:8 f8889@spouse:11" {
		t.Errorf("spouse's line 12 inputs %v", got)
	}
	// The same check on the large return of the field-map test, both years.
	for _, year := range []int{2025, 2026} {
		big := Input{Year: year, FilingStatus: "mfj", Taxpayer: person("1966-01-01"), Spouse: personP("1970-01-01"),
			W2s:      []W2{{Owner: Taxpayer, Employer: "Acme", Wages: Dollars(150000), FedWithheld: Dollars(10000), Box12: []Box12{{Code: "W", Amount: Dollars(9000)}}}},
			Payments: PaymentItems{Estimated: Dollars(3000)},
			Itemized: ItemizedItems{StateLocalIncomeTax: Dollars(12000), RealEstateTax: Dollars(9000),
				Mortgages: []Mortgage{{Lender: "Bank", Interest: Dollars(15000), AverageBalance: Dollars(400000)}}, Charity: CharityItems{Noncash50: Dollars(650)}},
			PaymentForms: PaymentForms{
				AsOf:      strconv.Itoa(year) + "-02-01",
				Prior:     &PriorYearTax{Tax: Dollars(15000), AGI: Dollars(140000)},
				Estimated: EstimatedTax{Payments: []DatedPayment{{Date: strconv.Itoa(year+1) + "-01-10", Amount: Dollars(3000)}}, Waiver: "part", WaiverAmount: Dollars(5)},
				Extension: Extension{Request: true},
				HSA: []HSAPerson{
					{Owner: Taxpayer, Coverage: coverage("6", "family", "6", "self"), Contributions: Dollars(1000), FundingDistribution: Dollars(500), ArcherMSA: Dollars(100),
						Distributions: []HSADistribution{{Gross: Dollars(900), Code: "1", Medical: Dollars(100), RolledOver: Dollars(50)}, {Gross: Dollars(300), Code: "3"}}},
					{Owner: Spouse, Coverage: months("family"), Contributions: Dollars(2000),
						Distributions: []HSADistribution{{Gross: Dollars(4000), Code: "4", DeathValue: Dollars(3800), Beneficiary: BeneficiaryOther}}},
				},
				NoncashGifts: []NoncashGift{{Donee: "Goodwill", Description: "Clothing", Date: strconv.Itoa(year) + "-05-01", Value: Dollars(650)}},
			}}
		checkLineRefs(t, mustCompute(t, big))
	}
}

// sourcesOf follows a line's inputs from line to line, as the result's
// trace does, and returns the input sources it reaches.
func sourcesOf(res *Result, ref string) map[string]bool {
	explain := map[string]Explain{}
	for _, list := range [][]*Form{res.Forms, res.Unused} {
		for _, f := range list {
			for k, e := range f.Explain {
				explain[payLineRef(f, k)] = e
			}
		}
	}
	seen, out := map[string]bool{}, map[string]bool{}
	var walk func(string)
	walk = func(r string) {
		if seen[r] {
			return
		}
		seen[r] = true
		for _, x := range explain[r].Inputs {
			if x.Src != "" {
				out[x.Src] = true
			}
			if x.Line != "" {
				walk(x.Line)
			}
		}
	}
	walk(ref)
	return out
}

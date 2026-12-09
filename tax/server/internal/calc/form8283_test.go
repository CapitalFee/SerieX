package calc

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

// Form 8283 Section A: added when the return itemizes and the gifts of
// property are over $500 (the design's finding D15 example, $650 of items).
func TestForm8283SectionA(t *testing.T) {
	gifts := []NoncashGift{
		{Donee: "Goodwill", DoneeAddress: "123 Main St, Portland, OR", Description: "Clothing, good condition", Date: "2026-06-02", Acquired: "various", HowAcquired: "Purchase", Cost: Dollars(1200), Value: Dollars(400), Method: "Thrift shop value"},
		{Donee: "Habitat ReStore", Description: "Oak dresser, used", Date: "2026-09-12", Acquired: "2015-04", HowAcquired: "Purchase", Value: Cents(25000), Method: "Comparable sales"},
	}
	in := Input{Year: 2026, FilingStatus: "single", Taxpayer: person("1975-05-05"),
		W2s:          []W2{{Owner: Taxpayer, Employer: "Acme", Wages: Dollars(100000), FedWithheld: Dollars(14000)}},
		Itemized:     ItemizedItems{StateLocalIncomeTax: Dollars(9000), RealEstateTax: Dollars(6000), Mortgages: []Mortgage{{Lender: "Bank", Interest: Dollars(9000), AverageBalance: Dollars(250000)}}, Charity: CharityItems{Noncash50: Dollars(650)}},
		PaymentForms: PaymentForms{NoncashGifts: gifts}}
	res := mustCompute(t, in)
	if res.Summary.DeductionKind != "itemized" {
		t.Fatalf("the return should itemize: %+v", res.Summary)
	}
	f := res.Form("f8283")
	if f == nil {
		t.Fatal("Form 8283 not attached")
	}
	expect(t, res, "f8283", map[string]int64{"1.rowA.g": 1200, "1.rowA.h": 400, "1.rowB.h": 250})
	if f.Text["1.rowA.a"] != "Goodwill, 123 Main St, Portland, OR" || f.Text["1.rowA.d"] != "06/02/2026" || f.Text["1.rowA.e"] != "Various" ||
		f.Text["1.rowB.e"] != "04/2015" || f.Text["1.rowB.i"] != "Comparable sales" || f.Text["1.rowA.c"] != "Clothing, good condition" {
		t.Errorf("rows %v", f.Text)
	}
	if _, ok := f.Lines["1.rowB.g"]; ok {
		t.Error("no cost given for row B")
	}
	if hasNote(res, "does not fill Form 8283") {
		t.Error("the core's note is replaced")
	}
	// Six gifts: two copies, the second with rows A and B.
	for i := 0; i < 4; i++ {
		in.PaymentForms.NoncashGifts = append(in.PaymentForms.NoncashGifts, NoncashGift{Donee: fmt.Sprintf("Charity %d", i), Description: "Books", Date: "2026-03-01", Value: Dollars(100)})
	}
	in.Itemized.Charity.Noncash50 = Dollars(1050)
	res = mustCompute(t, in)
	copies := res.FormsOf("f8283")
	if len(copies) != 2 || copies[1].Copy != 1 || copies[1].Text["1.rowB.a"] != "Charity 3" || copies[1].Text["1.rowC.a"] != "" {
		t.Errorf("copies %d", len(copies))
	}
	// Over $5,000 and not publicly traded: Section B, not filled (a note);
	// publicly traded stock stays in Section A.
	in.PaymentForms.NoncashGifts = []NoncashGift{
		{Donee: "Art museum", Description: "Painting", Date: "2026-05-05", Value: Dollars(9000)},
		{Donee: "University", Description: "100 shares of Acme Corp", Date: "2026-12-01", Acquired: "2010-01-15", HowAcquired: "Purchase", Value: Dollars(8000), PubliclyTraded: true},
	}
	in.Itemized.Charity = CharityItems{CapGain50: Dollars(17000)}
	res = mustCompute(t, in)
	f = res.Form("f8283")
	if f == nil || f.Text["1.rowA.c"] != "100 shares of Acme Corp" || f.Lines["1.rowA.h"] != 8000 || f.Text["1.rowB.a"] != "" {
		t.Errorf("section A %v", f)
	}
	if !hasNote(res, "needs Form 8283 Section B") {
		t.Error("missing Section B note")
	}
	// Similar items count together across charities (Instructions for Form
	// 8283, Similar Items of Property): books worth $3,000 to one library
	// and $2,500 to another add up to $5,500, so both need Section B; the
	// stock stays in Section A.
	in.PaymentForms.NoncashGifts = []NoncashGift{
		{Donee: "City library", Description: "Old books", Group: "Books", Date: "2026-02-02", Value: Dollars(3000)},
		{Donee: "School library", Description: "Art books", Group: "books ", Date: "2026-03-03", Value: Dollars(2500)},
		{Donee: "University", Description: "100 shares of Acme Corp", Date: "2026-12-01", Value: Dollars(8000), PubliclyTraded: true},
	}
	in.Itemized.Charity = CharityItems{Noncash50: Dollars(5500), CapGain50: Dollars(8000)}
	res = mustCompute(t, in)
	f = res.Form("f8283")
	if f == nil || f.Text["1.rowA.c"] != "100 shares of Acme Corp" || f.Text["1.rowB.a"] != "" {
		t.Errorf("section A %v", f)
	}
	if !hasNote(res, "The gifts of Books add up to $5,500, over $5,000") {
		t.Errorf("missing group note: %v", res.Notes)
	}
	in.PaymentForms.NoncashGifts = []NoncashGift{
		{Donee: "Art museum", Description: "Painting", Date: "2026-05-05", Value: Dollars(9000)},
		{Donee: "University", Description: "100 shares of Acme Corp", Date: "2026-12-01", Acquired: "2010-01-15", HowAcquired: "Purchase", Value: Dollars(8000), PubliclyTraded: true},
	}

	// Totals that differ from Schedule A are flagged.
	in.Itemized.Charity = CharityItems{CapGain50: Dollars(12000)}
	if res = mustCompute(t, in); !hasNote(res, "Schedule A counts $12,000") {
		t.Error("missing mismatch note")
	}
	// Not itemizing: gifts of property don't count, no Form 8283.
	in.Itemized = ItemizedItems{Charity: CharityItems{Noncash50: Dollars(650)}}
	in.PaymentForms.NoncashGifts = gifts
	if res = mustCompute(t, in); attached(res, "f8283") {
		t.Error("no Form 8283 when not itemizing")
	}
}

// The input travels as JSON with camelCase names, and every line the new
// modules write has a complete explanation.
func TestPaymentFormsJSONAndExplanations(t *testing.T) {
	raw := `{"year":2026,"filingStatus":"mfj","taxpayer":{"birthDate":"1966-01-01","validSSN":true},"spouse":{"birthDate":"1968-01-01","validSSN":true},
	"w2s":[{"owner":"taxpayer","employer":"Acme","wages":{"cents":12000000},"fedWithheld":{"cents":900000},"box12":[{"code":"W","amount":{"cents":200000}}]}],
	"payments":{"estimated":{"cents":400000}},
	"paymentForms":{"asOf":"2026-08-01","prior":{"tax":{"cents":1500000},"agi":{"cents":11000000}},
	 "estimated":{"payments":[{"date":"2026-04-15","amount":{"cents":200000}},{"date":"2026-06-15","amount":{"cents":200000}}]},
	 "hsa":[{"owner":"taxpayer","coverage":["family","family","family","family","family","family","family","family","family","family","family","family"],"contributions":{"cents":500000},
	   "distributions":[{"payer":"HSA Bank","gross":{"cents":120000},"code":"1","medical":{"cents":100000}}]}],
	 "extension":{"request":true}}}`
	var in Input
	if err := json.Unmarshal([]byte(raw), &in); err != nil {
		t.Fatal(err)
	}
	res := mustCompute(t, in)
	// Family coverage, 60 and married: line 3 = 8,750, line 7 = 1,000, line
	// 8 = 9,750; payroll 2,000; line 12 = 7,750; line 13 = 5,000; $200
	// taxable after the medical costs, 20% = $40.
	expect(t, res, "f8889", map[string]int64{"3": 8750, "7": 1000, "8": 9750, "9": 2000, "12": 7750, "13": 5000, "16": 200, "17b": 40})
	back, err := json.Marshal(in)
	if err != nil || !strings.Contains(string(back), `"paymentForms":{"hsa":[{"owner":"taxpayer","coverage":["family"`) || !strings.Contains(string(back), `"asOf":"2026-08-01"`) {
		t.Errorf("JSON %s", back)
	}
	for _, list := range [][]*Form{res.Forms, res.Unused} {
		for _, f := range list {
			for k := range f.Lines {
				if e := f.Explain[k]; e.Label == "" || e.Ref == "" || e.Formula == "" {
					t.Errorf("%s %s: incomplete explanation %+v", f.ID, k, e)
				}
			}
		}
	}
}

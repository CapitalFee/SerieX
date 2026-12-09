package workpaper

import (
	"fmt"
	"strings"

	"seriextax/internal/calc"
	"seriextax/internal/model"
)

var whatIfLabels = map[string]string{
	WhatWages: "More pay", WhatIncome: "Other income", WhatInterest: "Interest", WhatDividends: "Dividends",
	WhatQualifiedDivs: "Qualified dividends", WhatShortTermGain: "A short-term sale", WhatLongTermGain: "A long-term sale",
	WhatRetirement: "An IRA payout", WhatSocialSecurity: "Social Security", WhatUnemployment: "Unemployment",
	WhatGift: "A gift to charity", WhatWithholding: "More tax withheld from pay",
}

// whatIf adds a plan's "what if" facts to this run (strategy S19). They are
// marked as what-if in their sources; the household file is never touched.
func (b *builder) whatIf() error {
	for i, f := range b.d.WhatIf {
		label := strings.TrimSpace(f.Label)
		if label == "" {
			label = whatIfLabels[f.Kind]
		}
		if label == "" {
			return fmt.Errorf("workpaper: what-if %d has the unknown kind %q", i, f.Kind)
		}
		person := f.Person
		if person != model.PersonSpouse {
			person = model.PersonTaxpayer
		}
		if person == model.PersonSpouse && b.d.People.Spouse == nil {
			return fmt.Errorf("workpaper: what-if %d is for a spouse, but the household has none", i)
		}
		switch f.Kind {
		case WhatShortTermGain, WhatLongTermGain, WhatIncome:
		default:
			if f.Amount < 0 {
				return fmt.Errorf("workpaper: what-if %d (%s) can't be negative", i, f.Kind)
			}
		}
		if f.Amount == 0 {
			continue
		}
		w := b.whoPerson(person)
		src := fmt.Sprintf("whatif:%d", i)
		fam := map[string]string{
			WhatWages: FamilyWages, WhatInterest: FamilyInterest, WhatDividends: FamilyDividends, WhatQualifiedDivs: FamilyDividends,
			WhatShortTermGain: FamilySales, WhatLongTermGain: FamilySales, WhatRetirement: FamilyRetirement,
			WhatSocialSecurity: FamilyRetirement, WhatWithholding: FamilyPaid,
		}[f.Kind]
		if fam == "" {
			fam = FamilyOther
		}
		b.res.Sources[src] = Source{Src: src, Kind: "whatif", Label: label, Document: "What if", Owner: person, Cents: f.Amount,
			Family: fam, WhatIf: true}
		a := calc.Amount{Cents: f.Amount, Src: src}
		switch f.Kind {
		case WhatWages:
			b.l.w2s = append(b.l.w2s, tagged[calc.W2]{w: w, v: calc.W2{Employer: label, Wages: a, MedicareWages: a}})
		case WhatWithholding:
			b.l.w2s = append(b.l.w2s, tagged[calc.W2]{w: w, v: calc.W2{Employer: label, FedWithheld: a}})
		case WhatIncome:
			b.l.line8 = append(b.l.line8, tagged[calc.LineAmount]{w: w, v: calc.LineAmount{Line: "8z", Amount: a, Type: label}})
		case WhatInterest:
			b.l.interest = append(b.l.interest, tagged[calc.Interest]{w: w, v: calc.Interest{Payer: label, Interest: a}})
		case WhatDividends:
			b.l.dividends = append(b.l.dividends, tagged[calc.Dividends]{w: w, v: calc.Dividends{Payer: label, Ordinary: a}})
		case WhatQualifiedDivs:
			b.l.dividends = append(b.l.dividends, tagged[calc.Dividends]{w: w, v: calc.Dividends{Payer: label, Ordinary: a, Qualified: a}})
		case WhatShortTermGain, WhatLongTermGain:
			long := f.Kind == WhatLongTermGain
			s := calc.Sale{Description: label, Acquired: "VARIOUS", Sold: "VARIOUS", LongTerm: long, Box: map[bool]string{false: "C", true: "F"}[long]}
			if f.Amount > 0 {
				s.Proceeds = a
			} else {
				s.Basis = calc.Amount{Cents: -f.Amount, Src: src}
			}
			b.l.sales = append(b.l.sales, tagged[calc.Sale]{w: w, v: s})
		case WhatRetirement:
			b.l.retirement = append(b.l.retirement, tagged[payout]{w: w, v: payout{R: calc.Retirement{Payer: label, Gross: a, Taxable: a, Codes: "7", IRA: true}}})
		case WhatSocialSecurity:
			b.l.social = append(b.l.social, tagged[calc.SocialSecurity]{w: w, v: calc.SocialSecurity{Net: a}})
		case WhatUnemployment:
			b.l.unemployment = append(b.l.unemployment, tagged[calc.Unemployment]{w: w, v: calc.Unemployment{Compensation: a}})
		case WhatGift:
			b.l.add("charity.cash50", w, a)
		}
	}
	return nil
}

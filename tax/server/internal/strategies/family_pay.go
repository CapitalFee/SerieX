package strategies

import "seriextax/internal/engine"

const familyWagesTitle = "Hire a relative for business work"

func init() {
	Register(Def{Type: "s22", Title: familyWagesTitle, Search: []string{"hire child", "hiring your child", "family payroll", "grandma", "parent", "wages"}, Offers: func(e *Env) []Offer { return businessOffers(e, familyWagesTitle) }, Apply: familyWages})
}

func familyWages(st *Stack, it *Item) error {
	var p struct {
		Business    string `json:"business"`
		Wages       int64  `json:"wages"`
		EmployerTax int64  `json:"employerTax"`
		Confirmed   bool   `json:"confirmed"`
	}
	if err := DecodeParams(it, &p); err != nil {
		return err
	}
	if err := AmountParam(it, "wages", &p.Wages); err != nil {
		return err
	}
	if err := AmountParam(it, "employerTax", &p.EmployerTax); err != nil {
		return err
	}
	b := selectBusiness(st, it, p.Business, familyWagesTitle)
	it.Card.Description = "Project the employer’s federal return for reasonable pay to a relative who is a separate taxpayer. This Schedule C scenario recalculates business profit, self-employment tax and the business-income deduction with your other entries."
	it.Card.How = "Use the family pay record to document duties, hours, market pay and payroll coverage. For a filed-year review use only timely deductible amounts. Compare the worker’s own tax, any benefit changes and the cash cost before deciding."
	it.Card.Notice = "Employer-side estimate only. The worker is outside this return. Review capitalization, wage credits, related-party payment timing and expenses already in the books."
	it.Card.Controls = append(it.Card.Controls,
		engine.Control{ID: "wages", Kind: "amount", Label: "Additional deductible wages after wage credits", Value: p.Wages, Max: 100000000, Step: 1},
		engine.Control{ID: "employerTax", Kind: "amount", Label: "Additional deductible employer payroll taxes", Value: p.EmployerTax, Max: 100000000, Step: 1},
		engine.Control{ID: "confirmed", Kind: "toggle", Label: "The employee is outside this return. I verified business duties, reasonable pay, timing and the incremental deductible amounts.", Value: boolNumber(p.Confirmed)})
	if !p.Confirmed || b == nil {
		it.Card.Room = "Review the employee and allowable business costs to include this deduction."
		return nil
	}
	it.Amount = p.Wages + p.EmployerTax
	it.Words = "Additional family payroll deductions " + Money(it.Amount)
	it.Card.Room = it.Words
	if p.Wages > 0 {
		AddCents(&b.Expenses.Wages, p.Wages*100, it)
	}
	if p.EmployerTax > 0 {
		AddCents(&b.Expenses.TaxesLicenses, p.EmployerTax*100, it)
	}
	return nil
}

package strategies

import (
	"fmt"
	"strings"
	"time"

	"seriextax/internal/calc"
	"seriextax/internal/engine"
)

const softwareTitle = "Recover the cost of business software"
const drillingTitle = "Model deductible oil and gas costs"

func init() {
	Register(Def{Type: "s20", Title: softwareTitle, Search: []string{"depreciation", "software", "amortization", "section 179", "bonus", "license", "36 months"}, Offers: func(e *Env) []Offer { return businessOffers(e, softwareTitle) }, Apply: softwareCost})
	Register(Def{Type: "s21", Title: drillingTitle, Search: []string{"oil", "gas", "working interest", "intangible drilling costs", "IDC", "depletion", "energy"}, Offers: func(e *Env) []Offer { return businessOffers(e, drillingTitle) }, Apply: drillingCost})
}

func businessOptions(in *calc.Input) []engine.Option {
	var list []engine.Option
	for _, b := range in.SelfEmployment.Businesses {
		if b.Statutory || b.ID == "" {
			continue
		}
		name := strings.TrimSpace(b.Name)
		if name == "" {
			name = b.Description
		}
		if name == "" {
			name = b.ID
		}
		list = append(list, engine.Option{Value: b.ID, Label: name})
	}
	return list
}

func businessOffers(e *Env, title string) []Offer {
	o := Offer{Title: title, Fit: "fits", FilingTime: true}
	opts := businessOptions(&e.Run.Input)
	if len(opts) == 0 {
		o.Fit = "doesntFit"
		o.Why = "Enter a sole proprietorship in Details → Self-employment to model this Schedule C expense."
	} else {
		o.Params = map[string]string{"business": opts[0].Value}
	}
	return []Offer{o}
}

func selectBusiness(st *Stack, it *Item, id, title string) *calc.Business {
	opts := businessOptions(&st.In)
	it.Card.Title = title
	it.Short = title
	it.Card.Fit = engine.Fit{State: "fits"}
	it.Card.Controls = append(it.Card.Controls, engine.Control{ID: "business", Kind: "choice", Label: "Schedule C business", Text: id, Options: opts})
	for i := range st.In.SelfEmployment.Businesses {
		b := &st.In.SelfEmployment.Businesses[i]
		if b.ID == id && id != "" && !b.Statutory {
			return b
		}
	}
	it.Card.Fit = engine.Fit{State: "doesntFit", Reason: "Select a current Schedule C business. Check the selection again if the business was removed."}
	return nil
}

type softwareParams struct {
	Business  string `json:"business"`
	Basis     int64  `json:"basis"` // full purchase cost in whole dollars before business allocation
	Share     *int64 `json:"share"`
	Placed    string `json:"placed"`
	Method    string `json:"method"`
	Allowance int64  `json:"allowance"`
	Confirmed bool   `json:"confirmed"`
}

// Differences of cumulative charges allocate the final cent exactly once.
func softwareAnnual(basis int64, placed time.Time, year int) int64 {
	elapsed := (year-placed.Year())*12 - int(placed.Month()) + 1
	before := int64(min(36, max(0, elapsed)))
	after := int64(min(36, max(0, elapsed+12)))
	return (basis*after+18)/36 - (basis*before+18)/36
}

func softwareCost(st *Stack, it *Item) error {
	var p softwareParams
	if err := DecodeParams(it, &p); err != nil {
		return err
	}
	if err := AmountParam(it, "basis", &p.Basis); err != nil {
		return err
	}
	if err := AmountParam(it, "allowance", &p.Allowance); err != nil {
		return err
	}
	share := int64(100)
	if p.Share != nil {
		share = *p.Share
	}
	if share < 0 || share > 100 {
		return InvalidParam(it, "share", "Use a percentage from 0 to 100.")
	}
	method := p.Method
	if method == "" {
		method = "straight"
	}
	if method != "straight" && method != "reviewed" {
		return InvalidParam(it, "method", "Choose 36 months or a reviewed allowance.")
	}
	date := ParseDate(p.Placed)
	if p.Placed != "" && date.IsZero() {
		return InvalidParam(it, "placed", "Enter a valid date.")
	}
	b := selectBusiness(st, it, p.Business, softwareTitle)
	it.Card.Description = "Compare a purchased software license used by a sole proprietorship. Enter its original cost and the portion used for business. Subscription fees, internally developed software and software bundled in a business acquisition have different rules."
	it.Card.How = "Use the invoice, business-use record and first date the software was ready for use. Straight-line recovery assumes unchanged business use, no earlier immediate expensing and continued ownership. For accelerated depreciation, use the allowable amount from your separate Form 4562 calculation after all limits and elections."
	it.Card.Notice = "Planning estimate. Use only incremental deductions missing from the base return. An accelerated allowance models this year only."
	it.Card.Controls = append(it.Card.Controls,
		engine.Control{ID: "method", Kind: "choice", Label: "Recovery method", Text: method, Options: []engine.Option{{Value: "straight", Label: "Straight line over 36 months"}, {Value: "reviewed", Label: "Reviewed Section 179 or bonus allowance for this year"}}},
		engine.Control{ID: "basis", Kind: "amount", Label: "Original purchase cost", Value: p.Basis, Max: 100000000, Step: 1},
		engine.Control{ID: "share", Kind: "percent", Label: "Business use", Value: share, Max: 100, Step: 1},
		engine.Control{ID: "placed", Kind: "date", Label: "First placed in service", Text: p.Placed})
	basis := p.Basis * share // cents of business basis
	if method == "reviewed" {
		it.Card.Controls = append(it.Card.Controls, engine.Control{ID: "allowance", Kind: "amount", Label: "Allowable deduction for this year from your depreciation schedule", Value: p.Allowance, Max: (basis + 99) / 100, Step: 1})
	}
	it.Card.Controls = append(it.Card.Controls, engine.Control{ID: "confirmed", Kind: "toggle", Label: "I checked eligibility, business use and amounts already deducted.", Value: boolNumber(p.Confirmed)})
	it.Card.Room = "Complete the cost, service date and eligibility check to include a deduction."
	if b == nil || !p.Confirmed || date.IsZero() || date.Year() > st.Env.Year {
		return nil
	}
	amount := softwareAnnual(basis, date, st.Env.Year)
	if method == "reviewed" {
		amount = min(basis, p.Allowance*100)
		if amount < p.Allowance*100 {
			it.Card.Notice += " The deduction was limited to the business share of the purchase cost."
		}
	} else if next := softwareAnnual(basis, date, st.Env.Year+1); next > 0 {
		it.NextYear = func(in *calc.Input) {
			for n := range in.SelfEmployment.Businesses {
				if in.SelfEmployment.Businesses[n].ID == p.Business {
					AddCents(&in.SelfEmployment.Businesses[n].Expenses.Depreciation, next, it)
					break
				}
			}
		}
	}
	it.Amount = Dollars(amount)
	it.Words = fmt.Sprintf("Software deduction %s", CentsMoney(amount))
	it.Card.Room = it.Words
	if amount > 0 {
		AddCents(&b.Expenses.Depreciation, amount, it)
	}
	return nil
}

type drillingParams struct {
	Business  string `json:"business"`
	Kind      string `json:"kind"`
	Allowed   int64  `json:"allowed"`
	Confirmed bool   `json:"confirmed"`
}

func drillingCost(st *Stack, it *Item) error {
	var p drillingParams
	if err := DecodeParams(it, &p); err != nil {
		return err
	}
	if err := AmountParam(it, "allowed", &p.Allowed); err != nil {
		return err
	}
	if p.Kind == "" {
		p.Kind = "idc"
	}
	if p.Kind != "idc" && p.Kind != "depletion" {
		return InvalidParam(it, "kind", "Choose drilling costs or depletion.")
	}
	b := selectBusiness(st, it, p.Business, drillingTitle)
	it.Card.Description = "For a direct operating interest reported on Schedule C. Model your incremental allowable drilling-cost election or depletion. A lease purchase, equipment purchase, limited partnership K-1 or royalty check needs a different analysis."
	it.Card.How = "Use the operator’s cost breakdown and your tax schedule. Separate equipment and mineral basis from eligible drilling costs. Check ownership, production, basis, at-risk and passive limits, and alternative minimum tax."
	it.Card.Notice = "Use only a reviewed deduction for this year. This scenario does not calculate depletion limits, recapture, partnership allocations or drilling-cost AMT preferences."
	it.Card.Controls = append(it.Card.Controls, engine.Control{ID: "kind", Kind: "choice", Label: "Type of allowable cost", Text: p.Kind, Options: []engine.Option{{Value: "idc", Label: "Elected intangible drilling costs"}, {Value: "depletion", Label: "Allowable depletion"}}},
		engine.Control{ID: "allowed", Kind: "amount", Label: "Your allowable Schedule C deduction this year", Value: p.Allowed, Max: 100000000, Step: 1},
		engine.Control{ID: "confirmed", Kind: "toggle", Label: "I verified Schedule C treatment, loss limits, no additional AMT adjustment and no prior deduction.", Value: boolNumber(p.Confirmed)})
	if !p.Confirmed || b == nil {
		it.Card.Room = "Confirm the tax treatment to include the deduction."
		return nil
	}
	it.Amount = p.Allowed
	it.Words = "Oil and gas deduction " + Money(p.Allowed)
	it.Card.Room = it.Words
	if p.Allowed == 0 {
		return nil
	}
	if p.Kind == "depletion" {
		AddCents(&b.Expenses.Depletion, p.Allowed*100, it)
	} else {
		b.OtherExpenses = append(b.OtherExpenses, calc.OtherExpense{Description: "Intangible drilling costs", Amount: calc.Amount{Cents: p.Allowed * 100, Src: it.Src()}})
	}
	return nil
}
func boolNumber(v bool) int64 {
	if v {
		return 1
	}
	return 0
}

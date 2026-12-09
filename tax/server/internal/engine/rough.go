package engine

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"seriextax/internal/apperr"
	"seriextax/internal/calc"
	"seriextax/internal/model"
	"seriextax/internal/store"
	"seriextax/internal/taxdata"
	"seriextax/internal/workpaper"
)

// D2 Rough numbers (final-ux 3.4): a few yearly amounts typed in two minutes,
// each saved as an estimate that the real papers replace later.

// RoughNumbers are the boxes of the dialog, in whole dollars.
type RoughNumbers struct {
	Wages          []PersonDollars `json:"wages"`          // per filer ("taxpayer", "spouse")
	Withheld       int64           `json:"withheld"`       // federal tax withheld for the year
	Interest       int64           `json:"interest"`       // taxable interest
	Dividends      int64           `json:"dividends"`      // ordinary dividends
	Gains          int64           `json:"gains"`          // gains (or losses, negative) from sales
	Retirement     int64           `json:"retirement"`     // retirement payouts (taxable)
	SocialSecurity int64           `json:"socialSecurity"` // Social Security benefits
	Business       int64           `json:"business"`       // business profit
	Mortgage       int64           `json:"mortgage"`       // mortgage interest
	Taxes          int64           `json:"taxes"`          // property tax and state income tax
	CashGifts      int64           `json:"cashGifts"`      // cash gifts to charity
	Estimated      int64           `json:"estimated"`      // estimated tax paid
	From           string          `json:"from"`           // in an answer: "rough" (in use), "lastYear" or "" (nothing yet)
	// In an answer: what Details already holds besides the rough numbers
	// (whole dollars). Rough numbers never change these; the dialog shows
	// them so the household doesn't count the same tax twice.
	DetailsTaxes     int64 `json:"detailsTaxes"`     // state and local income or sales tax, real estate and personal property tax
	DetailsEstimated int64 `json:"detailsEstimated"` // estimated payments that are not rough numbers
}

// PersonDollars is an amount of one person.
type PersonDollars struct {
	Person string `json:"person"`
	Amount int64  `json:"amount"`
}

// RoughResult says what saving the rough numbers wrote.
type RoughResult struct {
	Words []string `json:"words"` // one line per estimate: "Rough wages · Harold $152,000"
	// Notes say where a rough number counts on top of a real document already
	// entered: "Rough wages · Harold counts on top of W-2 Brightline
	// Logistics, already entered. Clear the rough amount if it is the same
	// money."
	Notes []string `json:"notes"`
	Box   YearBox  `json:"box"` // the new bottom line
}

// roughMethod marks the documents made from rough numbers.
const roughMethod = "rough"

// roughID is the id of the rough rows in the charity and business sections.
const roughID = "rough"

// RoughNumbers returns the rough numbers in use, or last year's amounts when
// fromLastYear and the household has last year's return.
func (e *Engine) RoughNumbers(ctx context.Context, h *store.Household, year int, fromLastYear bool) (*RoughNumbers, error) {
	if fromLastYear {
		ok, err := h.HasYear(ctx, year-1)
		if err != nil {
			return nil, err
		}
		if !ok {
			return nil, apperr.NotFound("This household has no %d tax year to copy from.", year-1)
		}
		run, err := e.Prepare(ctx, h, year-1, nil)
		if err != nil {
			return nil, err
		}
		return lastYearRough(run), nil
	}
	data, err := e.load(ctx, h, year, e.today())
	if err != nil {
		return nil, err
	}
	rn := &RoughNumbers{Wages: []PersonDollars{}}
	for _, d := range data.Documents {
		est := docEstimate(d.Data)
		if est == nil || est.Method != roughMethod {
			continue
		}
		rn.From = "rough"
		switch b := d.Data.(type) {
		case *model.FormW2:
			rn.Wages = append(rn.Wages, PersonDollars{Person: d.Owner, Amount: roundDollars(int64(b.Wages))})
			rn.Withheld += roundDollars(int64(b.FederalWithheld))
		case *model.Form1099INT:
			rn.Interest += roundDollars(int64(b.Interest))
		case *model.Form1099DIV:
			rn.Dividends += roundDollars(int64(b.OrdinaryDividends))
		case *model.Form1099B:
			for _, s := range b.Sales {
				rn.Gains += roundDollars(int64(s.Proceeds - s.CostBasis))
			}
		case *model.Form1099R:
			// without wages, the withheld tax is on the rough payout
			rn.Retirement += roundDollars(int64(b.Taxable))
			rn.Withheld += roundDollars(int64(b.FederalWithheld))
		case *model.FormSSA1099:
			rn.SocialSecurity += roundDollars(int64(b.NetBenefits))
			rn.Withheld += roundDollars(int64(b.FederalWithheld))
		case *model.Form1098:
			// the rough 1098 also holds "property tax and state income tax"
			// (box 10 goes to Schedule A line 5b; the deduction adds 5a to
			// 5c before its limit, so the split doesn't change it)
			rn.Mortgage += roundDollars(int64(b.Interest))
			rn.Taxes += roundDollars(int64(b.PropertyTax))
		}
	}
	s := data.Sections
	for _, b := range s.Business.Businesses {
		if b.ID == roughID {
			rn.Business = roundDollars(int64(b.GrossReceipts))
			rn.From = "rough"
		}
	}
	for _, g := range s.Charity.Gifts {
		if g.ID == roughID {
			rn.CashGifts = roundDollars(int64(g.Amount))
			rn.From = "rough"
		}
	}
	for _, p := range s.Estimates.Payments {
		if isRoughPayment(p, year) {
			rn.Estimated += roundDollars(int64(p.Amount))
			rn.From = "rough"
		} else {
			rn.DetailsEstimated += roundDollars(int64(p.Amount))
		}
	}
	it := s.Itemized
	income := it.StateIncomeTax
	if it.SalesTaxElect {
		income = it.SalesTax
	}
	rn.DetailsTaxes = roundDollars(int64(income + it.RealEstateTax + it.PersonalPropertyTax))
	return rn, nil
}

// isRoughPayment reports whether an estimated payment is the one rough
// numbers wrote: dated December 31, planned (a rough number counts as an
// estimate), paid by the household as a whole. Every other payment is real
// and is never changed by rough numbers.
func isRoughPayment(p model.EstimatedPayment, year int) bool {
	return p.Date == roughPaymentDate(year) && p.Status == "planned" && (p.PaidBy == model.OwnerJoint || p.PaidBy == model.PersonTaxpayer)
}

// lastYearRough reads the rough numbers off last year's return.
func lastYearRough(run *Run) *RoughNumbers {
	rn := &RoughNumbers{From: "lastYear", Wages: []PersonDollars{}}
	byPerson := map[string]int64{}
	var people []string
	for _, d := range run.Data.Documents {
		if w, ok := d.Data.(*model.FormW2); ok && (w.Status == model.StatusPaper || w.Status == model.StatusEstimate) {
			if _, seen := byPerson[d.Owner]; !seen {
				people = append(people, d.Owner)
			}
			byPerson[d.Owner] += int64(w.Wages)
		}
	}
	for _, p := range people {
		rn.Wages = append(rn.Wages, PersonDollars{Person: p, Amount: roundDollars(byPerson[p])})
	}
	line := func(form, key string) int64 {
		if f := run.Calc.Form(form); f != nil {
			return f.Lines[key]
		}
		return 0
	}
	rn.Withheld = line("f1040", "25d")
	rn.Interest = line("f1040", "2b")
	rn.Dividends = line("f1040", "3b")
	rn.Gains = line("f1040", "7a")
	rn.Retirement = line("f1040", "4b") + line("f1040", "5b")
	rn.SocialSecurity = line("f1040", "6a")
	rn.Business = line("f1040s1", "3")
	rn.Estimated = line("f1040", "26")
	// Schedule A is figured even when the standard deduction wins
	for _, f := range append(append([]*calc.Form{}, run.Calc.Forms...), run.Calc.Unused...) {
		if f.ID != "f1040sa" {
			continue
		}
		rn.Mortgage = f.Lines["8a"] + f.Lines["8b"]
		rn.Taxes = f.Lines["5a"] + f.Lines["5b"] + f.Lines["5c"]
		rn.CashGifts = f.Lines["11"]
	}
	if rn.CashGifts == 0 {
		rn.CashGifts = line("f1040", "12f")
	}
	return rn
}

// docEstimate returns how a document's amounts were estimated (nil for paper).
func docEstimate(body any) *model.Estimate {
	base := baseOf(body)
	if base.Status != model.StatusEstimate {
		return nil
	}
	return base.Estimate
}

// roughPaymentDate is the date of the estimated payment rough numbers write;
// it also marks that payment as the rough one.
func roughPaymentDate(year int) string { return fmt.Sprintf("%d-12-31", year) }

// roughDoc is one estimate document rough numbers write.
type roughDoc struct {
	kind, owner, label string
	raw                json.RawMessage
	amount             int64 // shown in the words; 0 for none
}

// roughSection is one Details section rough numbers change.
type roughSection struct {
	name string
	rev  int64
	raw  json.RawMessage
}

// SaveRoughNumbers writes the rough numbers as estimate documents and
// details, replacing the rough numbers saved before. Real documents and real
// Details amounts are never touched. Every number is checked, and every body
// passes the model's checks, before anything is written: a refused box
// writes nothing.
func (e *Engine) SaveRoughNumbers(ctx context.Context, h *store.Household, year int, rn RoughNumbers) (*RoughResult, error) {
	today := e.today()
	data, err := e.load(ctx, h, year, today)
	if err != nil {
		return nil, err
	}
	if err := checkRough(rn, data); err != nil {
		return nil, err
	}
	joint := data.Sections.Profile.FilingStatus == "mfj" || (data.Sections.Profile.Married != nil && *data.Sections.Profile.Married)
	shared := model.PersonTaxpayer
	if joint {
		shared = model.OwnerJoint
	}
	asOf := today.Format(time.DateOnly)
	if today.Year() != year {
		asOf = fmt.Sprintf("%d-12-31", year)
	}
	est := &model.Estimate{Method: roughMethod, AsOf: asOf}
	base := model.DocBase{Status: model.StatusEstimate, Estimate: est, Origin: "typed"}
	cents := func(d int64) model.Cents { return model.Cents(d * 100) }

	// Every document is made and checked first.
	var docs []roughDoc
	add := func(field, kind, owner, label string, body any, amount int64) error {
		raw, err := json.Marshal(withLists(body))
		if err != nil {
			return err
		}
		if err := (model.Validator{}).Document(year, kind, raw); err != nil {
			return roughRefused(field, err)
		}
		docs = append(docs, roughDoc{kind: kind, owner: owner, label: label, raw: raw, amount: amount})
		return nil
	}

	// Federal tax withheld goes on the rough W-2s, shared by their wages;
	// without wages, on the rough retirement payout, else on the rough
	// Social Security (checkRough makes sure one of them is there).
	var totalWages int64
	var wageDocs int
	for _, w := range rn.Wages {
		if w.Amount > 0 {
			totalWages += w.Amount
			wageDocs++
		}
	}
	var retirementWithheld, ssWithheld int64
	switch {
	case totalWages > 0:
	case rn.Retirement > 0:
		retirementWithheld = rn.Withheld
	default:
		ssWithheld = rn.Withheld
	}
	wageBase, ssRate := payrollRates(year)
	withheldLeft := rn.Withheld
	n := 0
	for i, w := range rn.Wages {
		if w.Amount <= 0 {
			continue
		}
		n++
		share := withheldLeft // the last W-2 takes what is left, so the shares add up
		if n < wageDocs {
			share = rn.Withheld * w.Amount / totalWages
		}
		withheldLeft -= share
		ss := min(w.Amount, wageBase)
		// Medicare tax is 1.45% of all wages (Internal Revenue Code 3101(b)(1))
		body := model.FormW2{DocBase: base, Wages: cents(w.Amount), FederalWithheld: cents(share), SocialSecurityWages: cents(ss),
			SocialSecurityTax: model.Cents(ssRate.Mul(ss * 100)), MedicareWages: cents(w.Amount), MedicareTax: model.Cents(taxdata.MulDiv(w.Amount*100, 145, 10000)),
			Codes: []model.W2Code{}, Other: []model.W2Other{}, TipCodes: []string{}, States: []model.W2State{}}
		if err := add(fmt.Sprintf("wages.%d.amount", i), model.KindW2, w.Person, "Rough wages · "+personFirstName(data, w.Person), body, w.Amount); err != nil {
			return nil, err
		}
	}
	if rn.Interest != 0 {
		body := model.Form1099INT{DocBase: base, Issuer: model.Issuer{IssuerName: "Rough numbers"}, Boxes1099INT: model.Boxes1099INT{Interest: cents(rn.Interest), States: []model.StateTax{}}}
		if err := add("interest", model.Kind1099INT, shared, "Rough interest", body, rn.Interest); err != nil {
			return nil, err
		}
	}
	if rn.Dividends != 0 {
		body := model.Form1099DIV{DocBase: base, Issuer: model.Issuer{IssuerName: "Rough numbers"}, Boxes1099DIV: model.Boxes1099DIV{OrdinaryDividends: cents(rn.Dividends), States: []model.StateTax{}}}
		if err := add("dividends", model.Kind1099DIV, shared, "Rough dividends", body, rn.Dividends); err != nil {
			return nil, err
		}
	}
	if rn.Gains != 0 {
		s := model.Sale{Form8949Box: "D", Description: "Rough gains or losses", Term: "long", DateAcquired: "various", DateSold: "various", BasisReported: true, Summary: true}
		if rn.Gains > 0 {
			s.Proceeds = cents(rn.Gains)
		} else {
			s.CostBasis = cents(-rn.Gains)
		}
		body := model.Form1099B{DocBase: base, Issuer: model.Issuer{IssuerName: "Rough numbers"}, Boxes1099B: model.Boxes1099B{Sales: []model.Sale{s}, States: []model.StateTax{}}}
		if err := add("gains", model.Kind1099B, shared, "Rough gains or losses", body, rn.Gains); err != nil {
			return nil, err
		}
	}
	if rn.Retirement != 0 {
		body := model.Form1099R{DocBase: base, Issuer: model.Issuer{IssuerName: "Rough numbers"}, Boxes1099R: model.Boxes1099R{Gross: cents(rn.Retirement),
			Taxable: cents(rn.Retirement), FederalWithheld: cents(retirementWithheld), Codes: []string{"7"}, IRASEPSIMPLE: true,
			States: []model.StateTaxIncome{}, Locals: []model.LocalTaxIncome{}}}
		if err := add("retirement", model.Kind1099R, model.PersonTaxpayer, "Rough retirement payouts", body, rn.Retirement); err != nil {
			return nil, err
		}
	}
	if rn.SocialSecurity != 0 {
		body := model.FormSSA1099{DocBase: base, BenefitsPaid: cents(rn.SocialSecurity), NetBenefits: cents(rn.SocialSecurity), FederalWithheld: cents(ssWithheld)}
		if err := add("socialSecurity", model.KindSSA1099, model.PersonTaxpayer, "Rough Social Security", body, rn.SocialSecurity); err != nil {
			return nil, err
		}
	}
	var words []string
	if rn.Mortgage != 0 || rn.Taxes != 0 {
		// One rough 1098 holds the mortgage interest and the "property tax and
		// state income tax" box: it is marked rough like every rough
		// document, so a real Details amount is never replaced.
		body := model.Form1098{DocBase: base, Issuer: model.Issuer{IssuerName: "Rough numbers"}, Interest: cents(rn.Mortgage), PropertyTax: cents(rn.Taxes)}
		label, field := "Rough mortgage interest", "mortgage"
		switch {
		case rn.Mortgage == 0:
			label, field = "Rough property tax and state income tax", "taxes"
		case rn.Taxes != 0:
			label = "Rough mortgage interest and taxes"
		}
		if err := add(field, model.Kind1098, shared, label, body, 0); err != nil {
			return nil, err
		}
	}
	secs, err := e.roughSections(ctx, h, year, rn, joint)
	if err != nil {
		return nil, err
	}

	// Everything passed: write it.
	have := map[string]int64{} // the rough documents saved before, by kind and owner
	for _, d := range data.Documents {
		if e := docEstimate(d.Data); e != nil && e.Method == roughMethod {
			have[d.Kind+"|"+d.Owner] = d.ID
		}
	}
	stored, err := h.Documents(ctx, year)
	if err != nil {
		return nil, err
	}
	revs := map[int64]int64{}
	for _, d := range stored {
		revs[d.ID] = d.Rev
	}
	wanted := map[string]bool{}
	for _, d := range docs {
		key := d.kind + "|" + d.owner
		wanted[key] = true
		label, owner := d.label, d.owner
		if id, ok := have[key]; ok {
			if _, err := h.UpdateDocument(ctx, year, id, revs[id], &label, &owner, nil, d.raw); err != nil {
				return nil, err
			}
		} else if _, err := h.AddDocument(ctx, year, d.kind, label, owner, d.raw); err != nil {
			return nil, err
		}
		if d.amount != 0 {
			words = append(words, d.label+" "+signedWords(d.amount))
		}
	}
	// rough documents no longer wanted (the box was cleared) go away
	for key, id := range have {
		if !wanted[key] {
			if err := h.DeleteDocument(ctx, year, id); err != nil {
				return nil, err
			}
		}
	}
	for _, s := range secs {
		if _, err := h.PutSection(ctx, year, s.name, s.rev, s.raw); err != nil {
			return nil, err
		}
	}
	for _, w := range []struct {
		label  string
		amount int64
	}{{"Rough mortgage interest", rn.Mortgage}, {"Rough property tax and state income tax", rn.Taxes},
		{"Rough business profit", rn.Business}, {"Rough cash gifts", rn.CashGifts}, {"Rough estimated tax paid", rn.Estimated}} {
		if w.amount != 0 {
			words = append(words, w.label+" "+signedWords(w.amount))
		}
	}
	res, err := e.Year(ctx, h, year, nil)
	if err != nil {
		return nil, err
	}
	if words == nil {
		words = []string{}
	}
	return &RoughResult{Words: words, Notes: roughNotes(data, docs), Box: res.Box()}, nil
}

// checkRough refuses, before anything is written, a rough number the dialog
// can't save, with the dialog's own field.
func checkRough(rn RoughNumbers, data *workpaper.YearData) error {
	seen := map[string]bool{}
	var wages int64
	for i, w := range rn.Wages {
		field := fmt.Sprintf("wages.%d.person", i)
		switch {
		case w.Person != model.PersonTaxpayer && w.Person != model.PersonSpouse:
			return apperr.Validation(field, "Wages belong to you or your spouse.")
		case w.Person == model.PersonSpouse && data.People.Spouse == nil:
			return apperr.Validation(field, "Add your spouse in People first.")
		case seen[w.Person]:
			return apperr.Validation(field, "Type %s's wages once, for the whole year.", personFirstName(data, w.Person))
		case w.Amount < 0:
			return apperr.Validation(fmt.Sprintf("wages.%d.amount", i), "Wages can't be negative.")
		}
		seen[w.Person] = true
		wages += w.Amount
	}
	for _, f := range []struct {
		field, name string
		v           int64
	}{{"withheld", "Federal tax withheld", rn.Withheld}, {"interest", "Interest", rn.Interest}, {"dividends", "Dividends", rn.Dividends},
		{"retirement", "Retirement payouts", rn.Retirement}, {"socialSecurity", "Social Security", rn.SocialSecurity},
		{"mortgage", "Mortgage interest", rn.Mortgage}, {"taxes", "Property tax and state income tax", rn.Taxes},
		{"cashGifts", "Cash gifts to charity", rn.CashGifts}, {"estimated", "Estimated tax paid", rn.Estimated}} {
		if f.v < 0 {
			return apperr.Validation(f.field, "%s can't be negative.", f.name)
		}
	}
	if rn.Business < 0 {
		return apperr.Validation("business", "Rough numbers take a business profit. Enter a business loss in Details, under Self-employment.")
	}
	if rn.Withheld > 0 && wages == 0 && rn.Retirement == 0 && rn.SocialSecurity == 0 {
		return apperr.Validation("withheld", "Federal tax is withheld from wages, retirement payouts or Social Security. Type the amount it was withheld from too.")
	}
	return nil
}

// roughRefused answers a body the model refuses with the dialog's own field
// (never a document path such as "1099int.box1").
func roughRefused(field string, err error) error {
	var vf interface{ ValidationField() string }
	if asValidation(err, &vf) {
		return apperr.Validation(field, "%s", err.Error())
	}
	return err
}

// roughNotes says where a rough number counts on top of a real document of
// the same kind already entered. Rough numbers are meant to be replaced as
// the papers arrive (final-ux 3.4), so the same money isn't counted twice
// without a word.
func roughNotes(data *workpaper.YearData, docs []roughDoc) []string {
	notes := []string{}
	for _, rd := range docs {
		var real []string
		for _, d := range data.Documents {
			if !sameMoney(rd.kind, d) || (rd.kind == model.KindW2 && d.Owner != rd.owner) {
				continue
			}
			if e := docEstimate(d.Data); e != nil && e.Method == roughMethod {
				continue
			}
			if st := baseOf(d.Data).Status; st == model.StatusPaper || st == model.StatusEstimate {
				real = append(real, d.Label)
			}
		}
		if len(real) > 0 {
			notes = append(notes, fmt.Sprintf("%s counts on top of %s, already entered. Clear the rough amount if it is the same money.", rd.label, joinWords(real)))
		}
	}
	return notes
}

// sameMoney reports whether a real document holds the kind of money of a
// rough document: the same kind, or a brokerage statement with that part
// (interest, dividends, sales, a retirement payout).
func sameMoney(rough string, real workpaper.Document) bool {
	if rough == real.Kind {
		return true
	}
	c, ok := real.Data.(*model.CompositeStatement)
	if !ok {
		return false
	}
	switch rough {
	case model.Kind1099INT:
		return c.INT != nil
	case model.Kind1099DIV:
		return c.DIV != nil
	case model.Kind1099B:
		return c.B != nil || c.DA != nil
	case model.Kind1099R:
		return c.R != nil
	}
	return false
}

// roughSections makes the Details rows of the rough numbers that have no
// document: business profit, cash gifts and estimated payments. Each is its
// own row marked as rough (business and gift id "rough", the planned Dec 31
// payment), and only those rows are ever replaced or removed: real Details
// amounts stay. It checks the changed sections and writes nothing.
func (e *Engine) roughSections(ctx context.Context, h *store.Household, year int, rn RoughNumbers, joint bool) ([]roughSection, error) {
	cents := func(d int64) model.Cents { return model.Cents(d * 100) }
	var out []roughSection
	edit := func(field, name string, body any, change func() bool) error {
		sec, err := h.Section(ctx, year, name)
		if err != nil {
			return err
		}
		if err := decodeInto(sec.Data, body, name); err != nil {
			return err
		}
		if !change() {
			return nil
		}
		raw, err := json.Marshal(withLists(body))
		if err != nil {
			return err
		}
		if err := (model.Validator{}).Section(year, name, raw); err != nil {
			return roughRefused(field, err)
		}
		out = append(out, roughSection{name: name, rev: sec.Rev, raw: raw})
		return nil
	}
	var biz model.Business
	if err := edit("business", model.SectionBusiness, &biz, func() bool {
		var kept []model.BusinessEntry
		found := false
		for _, b := range biz.Businesses {
			if b.ID != roughID {
				kept = append(kept, b)
				continue
			}
			found = true
			if rn.Business != 0 {
				b.GrossReceipts = cents(rn.Business)
				kept = append(kept, b)
			}
		}
		if !found && rn.Business != 0 {
			kept = append(kept, model.BusinessEntry{ID: roughID, Owner: model.PersonTaxpayer, Name: "Rough business profit", GrossReceipts: cents(rn.Business)})
		}
		biz.Businesses = kept
		return found || rn.Business != 0
	}); err != nil {
		return nil, err
	}
	paidBy := model.PersonTaxpayer
	if joint {
		paidBy = model.OwnerJoint
	}
	var ch model.Charity
	if err := edit("cashGifts", model.SectionCharity, &ch, func() bool {
		var kept []model.Gift
		found := false
		for _, g := range ch.Gifts {
			if g.ID != roughID {
				kept = append(kept, g)
				continue
			}
			found = true
			if rn.CashGifts != 0 {
				g.Amount = cents(rn.CashGifts)
				kept = append(kept, g)
			}
		}
		if !found && rn.CashGifts != 0 {
			kept = append(kept, model.Gift{ID: roughID, Organization: "Rough cash gifts", Date: roughPaymentDate(year), Kind: "cash", Amount: cents(rn.CashGifts), PaidBy: paidBy})
		}
		ch.Gifts = kept
		return found || rn.CashGifts != 0
	}); err != nil {
		return nil, err
	}
	var es model.Estimates
	if err := edit("estimated", model.SectionEstimates, &es, func() bool {
		var kept []model.EstimatedPayment
		found := false
		for _, p := range es.Payments {
			if !isRoughPayment(p, year) {
				kept = append(kept, p)
				continue
			}
			if !found && rn.Estimated != 0 {
				p.Amount, p.PaidBy = cents(rn.Estimated), paidBy
				kept = append(kept, p)
			}
			found = true
		}
		if !found && rn.Estimated != 0 {
			kept = append(kept, model.EstimatedPayment{Date: roughPaymentDate(year), Amount: cents(rn.Estimated), Status: "planned", PaidBy: paidBy})
		}
		es.Payments = kept
		return found || rn.Estimated != 0
	}); err != nil {
		return nil, err
	}
	return out, nil
}

// signedWords writes "$152,000", or "−$3,000" for a loss.
func signedWords(d int64) string {
	if d < 0 {
		return "−" + money(-d)
	}
	return money(d)
}

func personFirstName(d *workpaper.YearData, id string) string {
	switch id {
	case model.PersonTaxpayer:
		if d.People.Taxpayer.FirstName != "" {
			return d.People.Taxpayer.FirstName
		}
		return "You"
	case model.PersonSpouse:
		if d.People.Spouse != nil && d.People.Spouse.FirstName != "" {
			return d.People.Spouse.FirstName
		}
		return "Spouse"
	}
	return id
}

// payrollRates returns the Social Security wage base (dollars) and tax rate
// of a year, for the Social Security and Medicare boxes of a rough W-2.
func payrollRates(year int) (int64, taxdata.Rate) {
	td, err := taxdata.For(year)
	if err != nil {
		return 184500, taxdata.NewRate(62, 1000)
	}
	return td.Payroll.SSWageBase.Value.Dollars(), td.Payroll.SSRate.Value
}

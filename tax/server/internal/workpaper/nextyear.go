package workpaper

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math"
	"strings"
	"time"

	"seriextax/internal/appinfo"
	"seriextax/internal/calc"
	"seriextax/internal/model"
)

// NextYearOptions are the choices of "Start next year from this year"
// (final-ux 10, dialog D10).
type NextYearOptions struct {
	// Today dates the estimates ("YYYY-MM-DD"; empty means the real date).
	Today string
	// Estimates copies this year's documents as estimates, raised by
	// RaisePercent (3 means 3%); false copies them as expected documents with
	// no amounts ("blank").
	Estimates    bool
	RaisePercent float64
	// Plan is the chosen plan's body; when set, its ongoing moves are copied.
	Plan *model.Scenario
	// Ongoing says which of the plan's strategies carry into the next year;
	// nil copies every enabled one.
	Ongoing func(model.Strategy) bool
}

// NextYear is the new year's data, ready to save: the year with its kind, the
// sections and the documents (with id 0, their body a pointer to the model
// type), the copied plan, and the lines the dialog shows under "Copied".
type NextYear struct {
	Year      int
	Kind      string
	Sections  map[string]any
	Documents []Document
	Plan      *model.Scenario
	Copied    []string
	Notes     []string
}

// StartNextYear sets up next year from this year's data and its calculator
// result: people stay (everyone a year older), the filing status and the
// situation carry over, last year's numbers and the carryovers are figured
// from this year's return, and every document becomes an estimate or an
// expected document of the same payer. Nothing in this year changes. Every
// carried amount is an estimate, so nothing reaches a final copy without being
// replaced or confirmed.
func StartNextYear(d YearData, res *calc.Result, opt NextYearOptions) (*NextYear, error) {
	ny := d.Year + 1
	if !supportedYear(ny) {
		return nil, fmt.Errorf("workpaper: SerieX Tax doesn't cover the tax year %d yet", ny)
	}
	if res == nil || res.Year != d.Year {
		return nil, fmt.Errorf("workpaper: starting %d needs the figured %d return", ny, d.Year)
	}
	today := opt.Today
	if today == "" {
		today = time.Now().Format(time.DateOnly)
	}
	n := &NextYear{Year: ny, Kind: "return", Sections: map[string]any{}, Documents: []Document{}}
	if appinfo.PlanningOnly(ny) {
		n.Kind = "planning"
	}
	s := d.Sections
	n.Sections[model.SectionProfile] = nextProfile(s.Profile)
	n.Sections[model.SectionPrior] = nextPrior(d, res)
	if a := res.Summary.AppliedToNextYear; a > 0 {
		n.Sections[model.SectionEstimates] = &model.Estimates{AppliedFromPriorYear: model.Cents(a * 100), Payments: []model.EstimatedPayment{}}
	}
	n.Sections[model.SectionPlanning] = nextPlanning(d)
	if hsa := nextHSA(s.HSA); hsa != nil {
		n.Sections[model.SectionHSA] = hsa
	}
	if ira := nextIRA(s.IRA); ira != nil {
		n.Sections[model.SectionIRA] = ira
	}
	if ed := nextEducation(s.Education); ed != nil {
		n.Sections[model.SectionEducation] = ed
	}
	if cc := nextChildcare(s.Childcare, opt); cc != nil {
		n.Sections[model.SectionChildcare] = cc
	}
	if bz := nextBusiness(s.Business); bz != nil {
		n.Sections[model.SectionBusiness] = bz
	}
	expected := 0
	for _, doc := range d.Documents {
		r, err := normalize(doc)
		if err != nil {
			return nil, err
		}
		nd, err := nextDocument(r, ny, today, opt)
		if err != nil {
			n.Notes = append(n.Notes, fmt.Sprintf("The %s from %s couldn't be carried to %d: %v", formShort(r), r.issuer, ny, err))
			continue
		}
		n.Documents = append(n.Documents, nd)
		expected++
	}
	if opt.Plan != nil {
		p := &model.Scenario{Strategies: []model.Strategy{}, Notes: fmt.Sprintf("Copied from %d.", d.Year)}
		for _, st := range opt.Plan.Strategies {
			if !st.Enabled || opt.Ongoing != nil && !opt.Ongoing(st) {
				continue
			}
			c := st
			c.Params = append(json.RawMessage(nil), st.Params...)
			p.Strategies = append(p.Strategies, c)
		}
		n.Plan = p
	}
	n.Copied = []string{
		"People and dependents (everyone a year older)",
		"Filing status",
		fmt.Sprintf("Carryovers figured from %d (capital losses short and long term, charity)", d.Year),
		fmt.Sprintf("Expected documents with their payers (%d)", expected),
		fmt.Sprintf("%d total tax and adjusted gross income, for the safe estimated-payment amount", d.Year),
	}
	if opt.Estimates {
		n.Copied = append(n.Copied, fmt.Sprintf("%d amounts as estimates, raised by %s%%", d.Year, trimFloat(opt.RaisePercent)))
	}
	if n.Plan != nil {
		n.Copied = append(n.Copied, fmt.Sprintf("The ongoing moves of the chosen plan (%d)", len(n.Plan.Strategies)))
	}
	if n.Kind == "planning" {
		n.Notes = append(n.Notes, fmt.Sprintf("%d tax amounts are estimates (\"est.\") until the IRS publishes them.", ny))
	}
	return n, nil
}

func trimFloat(f float64) string {
	s := fmt.Sprintf("%.2f", f)
	s = strings.TrimRight(strings.TrimRight(s, "0"), ".")
	return s
}

// nextProfile carries the situation over; the yes/no questions printed on the
// form are asked again each year.
func nextProfile(p model.Profile) *model.Profile {
	np := p
	np.DigitalAssets = nil
	np.ForeignAccounts, np.FBARRequired, np.ForeignTrust = nil, nil, nil
	np.ForeignCountries = ""
	np.Refund.ApplyToNextYear = 0
	np.You.USStatus, np.Spouse.USStatus = nil, nil
	np.Dependents = append([]model.DependentYear(nil), p.Dependents...)
	if np.Dependents == nil {
		np.Dependents = []model.DependentYear{}
	}
	np.LifeEvents = append([]string{}, p.LifeEvents...)
	np.NotCovered = append([]string{}, p.NotCovered...)
	return &np
}

// nextPrior is next year's "Last year in 8 numbers", figured from this year's
// return. Its total tax is the one the penalty-free amount uses (Form 2210
// line 8, the 1040-ES safe amount): the total tax less the refundable credits
// and the taxes those forms leave out.
func nextPrior(d YearData, res *calc.Result) *model.Prior {
	sum := res.Summary
	yes := true
	itemized := sum.DeductionKind == "itemized"
	tax := sum.TotalTax
	if f := res.Form("f1040"); f != nil {
		if v, ok := f.Lines["ws.es.next.base"]; ok {
			tax = v
		}
	}
	p := &model.Prior{
		AGI: model.Cents(sum.AGI * 100), TotalTax: model.Cents(tax * 100), FullYearReturn: &yes, Itemized: &itemized,
		StandardDeduction: model.Cents(sum.StandardDeduction * 100), ItemizedTotal: model.Cents(sum.ItemizedDeductions * 100),
		CharityCarryovers: []model.CharityCarryover{}, IRABasis: []model.IRABasis{},
		NetOperatingLossCarryover: d.Sections.Prior.NetOperatingLossCarryover,
		CleanEnergyCarryforward:   d.Sections.Prior.CleanEnergyCarryforward,
	}
	if sa := findForm(res, "f1040sa"); sa != nil {
		p.SalesTaxElected = sa.Checks["5a.sales_tax"]
		if !p.SalesTaxElected {
			p.StateIncomeTaxDeducted = model.Cents(sa.Lines["5a"] * 100)
		}
		p.SALTBeforeLimit = model.Cents(sa.Lines["5d"] * 100)
		p.SALTAfterLimit = model.Cents(sa.Lines["5e"] * 100)
		// Each limit's carryover keeps its limit: gifts to other charities
		// (not 50% limit organizations) carry with charity type "other".
		for _, c := range []struct{ key, kind, charity string }{
			{"cash60", "cash", "public"}, {"noncash50", "otherProperty", "public"}, {"thirty", "cash", "other"},
			{"capgain30", "capitalGainProperty", "public"}, {"capgain20", "capitalGainProperty", "other"},
		} {
			if v := sa.Lines["ws.charity.next."+c.key]; v > 0 {
				p.CharityCarryovers = append(p.CharityCarryovers, model.CharityCarryover{FromYear: d.Year, Kind: c.kind, CharityType: c.charity, Amount: model.Cents(v * 100)})
			}
		}
	}
	if sd := res.Form("f1040sd"); sd != nil {
		p.ShortTermLossCarryover = -model.Cents(sd.Lines["ws.cloc.8"] * 100)
		p.LongTermLossCarryover = -model.Cents(sd.Lines["ws.cloc.13"] * 100)
	}
	basis := map[string]model.Cents{}
	for _, f := range res.FormsOf("f8606") {
		if v, ok := f.Lines["14"]; ok {
			person := f.Owner
			if person == "" {
				person = model.PersonTaxpayer
			}
			basis[person] = model.Cents(v * 100)
		}
	}
	for _, ib := range d.Sections.Prior.IRABasis {
		nb := ib
		if v, ok := basis[ib.Person]; ok {
			nb.Traditional = v
			delete(basis, ib.Person)
		}
		p.IRABasis = append(p.IRABasis, nb)
	}
	for _, person := range []string{model.PersonTaxpayer, model.PersonSpouse} {
		if v, ok := basis[person]; ok {
			p.IRABasis = append(p.IRABasis, model.IRABasis{Person: person, Traditional: v})
		}
	}
	return p
}

// nextPlanning carries the planning details that stay true, and sets last
// year's Social Security wages from each employer (for the Roth catch-up
// rule) from this year's W-2s.
func nextPlanning(d YearData) *model.Planning {
	pl := d.Sections.Planning
	np := &model.Planning{
		TakeHomeFloor: pl.TakeHomeFloor, PlannedGifts: pl.PlannedGifts,
		Investments:        append([]model.Holding{}, pl.Investments...),
		RetirementBalances: []model.AccountBalance{}, PriorSocialSecurityWages: []model.PriorWages{},
		UnpaidBills: []model.Bill{}, StepsDone: map[string]string{},
	}
	for _, doc := range d.Documents {
		r, err := normalize(doc)
		if err != nil || !r.counts() {
			continue
		}
		if w, ok := r.body.(*model.FormW2); ok && w.SocialSecurityWages > 0 {
			np.PriorSocialSecurityWages = append(np.PriorSocialSecurityWages, model.PriorWages{
				Person: doc.Owner, Employer: w.IssuerName, EmployerEIN: w.IssuerTIN, Amount: w.SocialSecurityWages,
			})
		}
	}
	return np
}

func nextHSA(h model.HSA) *model.HSA {
	if len(h.People) == 0 {
		return nil
	}
	nh := &model.HSA{}
	for _, p := range h.People {
		nh.People = append(nh.People, model.HSAPerson{Person: p.Person, Coverage: append([]string{}, p.Coverage...),
			MedicareStart: p.MedicareStart, Contributions: []model.Contribution{}})
	}
	return nh
}

func nextIRA(s model.IRA) *model.IRA {
	if len(s.People) == 0 {
		return nil
	}
	ni := &model.IRA{}
	for _, p := range s.People {
		ni.People = append(ni.People, model.IRAPerson{Person: p.Person, Contributions: []model.IRAContribution{}})
	}
	return ni
}

func nextEducation(e model.Education) *model.Education {
	if len(e.Students) == 0 {
		return nil
	}
	ne := &model.Education{}
	for _, s := range e.Students {
		ns := s
		ns.Institutions = append([]model.Institution{}, s.Institutions...)
		ns.TuitionAndFees, ns.CourseMaterials, ns.TaxFreeAid = 0, 0, 0
		ns.HalfTime = nil
		ne.Students = append(ne.Students, ns)
	}
	return ne
}

func nextChildcare(c model.Childcare, opt NextYearOptions) *model.Childcare {
	if len(c.Providers) == 0 && len(c.Persons) == 0 {
		return nil
	}
	nc := &model.Childcare{MFSException: c.MFSException, Providers: []model.Provider{}, Persons: []model.CarePerson{}}
	for _, p := range c.Providers {
		np := p
		np.AmountPaid = raised(p.AmountPaid, opt)
		nc.Providers = append(nc.Providers, np)
	}
	for _, p := range c.Persons {
		nc.Persons = append(nc.Persons, model.CarePerson{Person: p.Person, DisabledOver12: p.DisabledOver12, Amount: raised(p.Amount, opt)})
	}
	return nc
}

func nextBusiness(bz model.Business) *model.Business {
	if len(bz.Businesses) == 0 {
		return nil
	}
	nb := &model.Business{}
	for _, e := range bz.Businesses {
		nb.Businesses = append(nb.Businesses, model.BusinessEntry{
			ID: e.ID, Owner: e.Owner, Name: e.Name, Description: e.Description, Code: e.Code, EIN: e.EIN, Address: e.Address,
			AccountingMethod: e.AccountingMethod, AccountingMethodOther: e.AccountingMethodOther,
			MateriallyParticipated: e.MateriallyParticipated, StatutoryEmployee: e.StatutoryEmployee, AtRisk: e.AtRisk,
			OtherExpenses: []model.ExpenseItem{}, Vehicles: []model.Vehicle{}, HomeOffice: e.HomeOffice, SourceRef: e.SourceRef,
		})
	}
	return nb
}

// raised is an amount carried as an estimate: raised by the percentage, or
// nothing when the new year starts blank.
func raised(c model.Cents, opt NextYearOptions) model.Cents {
	if !opt.Estimates {
		return 0
	}
	return model.Cents(math.Round(float64(c) * (100 + opt.RaisePercent) / 100))
}

// nextDocument carries one document to next year: an estimate raised by the
// percentage when it counted this year and estimates were chosen, otherwise an
// expected document of the same payer with no amounts. Sales are never
// carried (next year's sales are new), nor a pay stub, nor boxes next year's
// form doesn't have.
func nextDocument(r *docRef, ny int, today string, opt NextYearOptions) (Document, error) {
	k := model.Catalog().Kind(r.Kind)
	if k == nil {
		return Document{}, fmt.Errorf("unknown kind %q", r.Kind)
	}
	raw, err := json.Marshal(r.body)
	if err != nil {
		return Document{}, err
	}
	var m map[string]any
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	if err := dec.Decode(&m); err != nil {
		return Document{}, err
	}
	keep := opt.Estimates && r.counts()
	if r.Kind == model.KindNotCovered {
		keep = false
	}
	// A 2025 W-2's qualified tips and overtime become 2026's box 12 codes TP and TT.
	if r.Kind == model.KindW2 && ny >= 2026 && keep {
		for _, c := range []struct{ key, code string }{{"qualifiedTips", "TP"}, {"qualifiedOvertime", "TT"}} {
			if v := jsonCents(m[c.key]); v != 0 {
				rows, _ := m["box12"].([]any)
				m["box12"] = append(rows, map[string]any{"code": c.code, "amount": json.Number(fmt.Sprint(v)), "year": json.Number("0")})
			}
		}
	}
	carryFields(m, k.Fields, ny, keep, opt.RaisePercent)
	if keep && !anyAmount(m, k.Fields) {
		// Nothing left to estimate (a 1099-B's sales aren't carried): the
		// document is expected next year instead.
		return nextDocument(r, ny, today, NextYearOptions{})
	}
	if keep {
		m["status"] = model.StatusEstimate
		m["estimate"] = map[string]any{"method": "lastYear", "asOf": today, "raisePercent": opt.RaisePercent}
	} else {
		m["status"] = model.StatusExpected
		m["estimate"] = nil
	}
	m["origin"] = "typed"
	m["sourceRef"] = ""
	delete(m, "payStub")
	if _, ok := m["corrected"]; ok {
		m["corrected"] = false
	}
	out, err := json.Marshal(m)
	if err != nil {
		return Document{}, err
	}
	if err := (model.Validator{}).Document(ny, r.Kind, out); err != nil {
		if !keep {
			return Document{}, err
		}
		// An estimate the new year's form can't hold is carried as expected.
		return nextDocument(r, ny, today, NextYearOptions{})
	}
	body, err := DecodeDocument(r.Kind, out)
	if err != nil {
		return Document{}, err
	}
	return Document{Kind: r.Kind, Label: r.Label, Owner: r.Owner, Sort: r.Sort, Data: body}, nil
}

// carryFields walks a body along its catalog fields: boxes next year's form
// doesn't have are removed, money is raised (keep) or cleared, rows of amounts
// are kept with their amounts raised or dropped, and sales are dropped.
func carryFields(m map[string]any, fields []model.Field, ny int, keep bool, pct float64) {
	byKey := map[string][]model.Field{}
	for _, f := range fields {
		byKey[f.Key] = append(byKey[f.Key], f)
	}
	for key, defs := range byKey {
		var f *model.Field
		for i := range defs {
			d := defs[i]
			if (d.From == 0 || ny >= d.From) && (d.Until == 0 || ny <= d.Until) {
				f = &defs[i]
				break
			}
		}
		v, present := m[key]
		if !present {
			continue
		}
		if f == nil {
			delete(m, key)
			continue
		}
		switch f.Type {
		case model.TypeMoney, model.TypeLoss:
			c := jsonCents(v)
			if keep {
				c = int64(math.Round(float64(c) * (100 + pct) / 100))
			} else {
				c = 0
			}
			m[key] = json.Number(fmt.Sprint(c))
		case model.TypeRows:
			switch {
			case key == "sales":
				m[key] = []any{}
			case !keep && hasMoney(f.Fields):
				m[key] = []any{} // rows of amounts (box 12 codes, state lines) go with the amounts
			default:
				rows, _ := v.([]any)
				for _, row := range rows {
					if rm, ok := row.(map[string]any); ok {
						carryFields(rm, f.Fields, ny, keep, pct)
					}
				}
			}
		case model.TypeObject:
			if key == "estimate" {
				continue
			}
			if sub, ok := v.(map[string]any); ok {
				carryFields(sub, f.Fields, ny, keep, pct)
			}
		}
		// Money a statement's summary page shows (the sales totals) is cleared
		// with the sales.
		if key == "statementProceeds" || key == "statementCostBasis" {
			m[key] = json.Number("0")
		}
	}
}

// anyAmount reports whether a carried body still holds an amount.
func anyAmount(m map[string]any, fields []model.Field) bool {
	for _, f := range fields {
		v, ok := m[f.Key]
		if !ok {
			continue
		}
		switch f.Type {
		case model.TypeMoney, model.TypeLoss:
			if jsonCents(v) != 0 {
				return true
			}
		case model.TypeRows:
			rows, _ := v.([]any)
			for _, row := range rows {
				if rm, ok := row.(map[string]any); ok && anyAmount(rm, f.Fields) {
					return true
				}
			}
		case model.TypeObject:
			if sub, ok := v.(map[string]any); ok && anyAmount(sub, f.Fields) {
				return true
			}
		}
	}
	return false
}

func hasMoney(fields []model.Field) bool {
	for _, f := range fields {
		if f.Type == model.TypeMoney || f.Type == model.TypeLoss {
			return true
		}
	}
	return false
}

func jsonCents(v any) int64 {
	switch x := v.(type) {
	case json.Number:
		n, err := x.Int64()
		if err == nil {
			return n
		}
		f, _ := x.Float64()
		return int64(math.Round(f))
	case float64:
		return int64(math.Round(x))
	}
	return 0
}

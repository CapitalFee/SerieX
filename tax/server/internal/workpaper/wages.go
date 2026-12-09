package workpaper

import (
	"fmt"
	"strings"

	"seriextax/internal/calc"
	"seriextax/internal/model"
	"seriextax/internal/withholding"
)

// w2Code says what a W-2 box 12 code does on the return.
type w2Code struct {
	why  string // for codes that change nothing on the return
	roth bool   // a Roth contribution (box 12 AA, BB, EE)
	plan bool   // a workplace retirement plan contribution
	room string // the plan whose room the amount sets in Plan ("401(k)")
}

var w2Codes = map[string]w2Code{
	"C":  {why: "Already counted in boxes 1, 3 and 5."},
	"D":  {plan: true, room: "401(k)"},
	"E":  {plan: true, room: "403(b)"},
	"F":  {why: "Left out of box 1 already (a salary reduction SEP).", plan: true},
	"G":  {plan: true, room: "457(b)"},
	"J":  {why: "Sick pay that isn't taxed."},
	"L":  {why: "Business expense reimbursements that aren't taxed."},
	"P":  {why: "Moving expense reimbursements that aren't taxed."},
	"Q":  {why: "Combat pay isn't taxed; it counts only for the earned income credit if you choose."},
	"R":  {why: "Employer money for an Archer MSA (Form 8853, which this version doesn't fill in)."},
	"S":  {why: "Left out of box 1 already (a SIMPLE plan).", plan: true},
	"T":  {why: "Adoption benefits go on Form 8839, which this version doesn't fill in."},
	"V":  {why: "Already counted in box 1."},
	"Y":  {why: "Deferred pay that isn't taxed yet."},
	"Z":  {why: "Already counted in box 1. The extra 20% tax on it isn't figured in this version."},
	"AA": {why: "Roth money: it doesn't lower this year's tax.", roth: true, plan: true},
	"BB": {why: "Roth money: it doesn't lower this year's tax.", roth: true, plan: true},
	"DD": {why: "The cost of health coverage from work isn't taxed."},
	"EE": {why: "Roth money: it doesn't lower this year's tax.", roth: true, plan: true},
	"FF": {why: "Health benefits from a small employer arrangement aren't taxed."},
	"GG": {why: "Already counted in box 1."},
	"HH": {why: "Deferred stock income, counted in a later year."},
	"II": {why: "Medicaid waiver payments left out of income."},
	"TA": {why: "Employer money for a Trump account isn't taxed."},
}

// w2 maps a Form W-2. An estimate whose boxes are still empty but that keeps
// its pay stub uses the pay stub's projection.
func (b *builder) w2(doc *docRef, x *model.FormW2) {
	w := b.docWho(doc)
	person := doc.Owner
	b.payStub(doc, x)
	if doc.estimate() && x.PayStub != nil && x.Wages == 0 && x.FederalWithheld == 0 && x.SocialSecurityWages == 0 {
		b.w2FromStub(doc, x)
		return
	}
	cw := calc.W2{Employer: x.IssuerName, EIN: x.IssuerTIN, RetirementPlan: x.RetirementPlan}
	if x.StatutoryEmployee {
		// A statutory employee's pay goes on Schedule C line 1 (with its
		// check box), where business expenses can be deducted; the W-2 stays
		// for its withholding, with no wages on line 1a.
		b.res.Facts.StatutoryW2s = append(b.res.Facts.StatutoryW2s, doc.ID)
		pay := b.box(doc, "box1", "1", x.Wages, to("f1040sc", "1", FamilyOther))
		b.statutory = append(b.statutory, statW2{doc: doc, employer: x.IssuerName, wages: pay})
	} else {
		cw.Wages = b.box(doc, "box1", "1", x.Wages, to("f1040", "1a", FamilyWages))
	}
	cw.FedWithheld = b.box(doc, "box2", "2", x.FederalWithheld, to("f1040", "25a", FamilyPaid))
	cw.SSWages = b.box(doc, "box3", "3", x.SocialSecurityWages,
		nowhere("Used to check the Social Security tax withheld, and next year's rule for catch-up money."))
	cw.SSTax = b.box(doc, "box4", "4", x.SocialSecurityTax, via("f1040s3", "11", FamilyPaid))
	cw.MedicareWages = b.box(doc, "box5", "5", x.MedicareWages, to("f8959", "1", FamilyOther))
	cw.MedicareTax = b.box(doc, "box6", "6", x.MedicareTax, to("f8959", "19", FamilyPaid))
	cw.SSTips = b.box(doc, "box7", "7", x.SocialSecurityTips, nowhere("Already counted in box 1."))
	cw.AllocatedTips = b.box(doc, "box8", "8", x.AllocatedTips,
		nowhere("Allocated tips count only through Form 4137, which this version doesn't fill in. Enter the tips you must report under Tips and overtime."))
	cw.DependentCare = b.box(doc, "box10", "10", x.DependentCare, to("f2441", "12", FamilyOther))
	b.detail(doc, "box11", "11", x.NonqualifiedPlans, "Already counted in box 1.")
	if cw.DependentCare.Cents != 0 {
		b.res.Facts.DependentCareBenefits = append(b.res.Facts.DependentCareBenefits, PersonAmount{Person: person, DocumentID: doc.ID, Amount: cw.DependentCare})
	}
	if cw.MedicareWages.Cents != 0 || cw.MedicareTax.Cents != 0 {
		b.res.Facts.AdditionalMedicare = append(b.res.Facts.AdditionalMedicare, MedicareWages{DocumentID: doc.ID, Person: person, Wages: cw.MedicareWages, Tax: cw.MedicareTax})
	}
	b.w2Codes(doc, x, &cw, w)
	if u := x.UnreportedTips; u != nil {
		b.unreportedTips(doc, u, &cw, w)
	}
	// 2025 W-2s had no box for qualified tips and overtime; the employer
	// gives them in a separate statement or in box 14.
	if b.year < 2026 {
		if a := b.boxLabeled(doc, "qualifiedTips", "", "Qualified tips (employer's statement)", x.QualifiedTips, via("f1040s1a", "", FamilyOther)); a.Cents != 0 {
			cw.QualifiedTips = a
		}
		if a := b.boxLabeled(doc, "qualifiedOvertime", "", "Qualified overtime premium (employer's statement)", x.QualifiedOvertime, via("f1040s1a", "", FamilyOther)); a.Cents != 0 {
			cw.QualifiedOvertime = a
		}
	}
	for i, o := range x.Other {
		label := "Box 14 " + strings.TrimSpace(o.Label)
		b.addBox(doc, fmt.Sprintf("box14.%d.amount", i), b.pick("14", "14a"), label, o.Amount, "",
			nowhere("Information from your employer; it doesn't change the federal return."))
	}
	b.states(doc, x.States, w)
	b.l.w2s = append(b.l.w2s, tagged[calc.W2]{w: w, v: cw})
}

// w2Codes maps box 12.
func (b *builder) w2Codes(doc *docRef, x *model.FormW2, cw *calc.W2, w who) {
	for i, c := range x.Codes {
		code := strings.ToUpper(strings.TrimSpace(c.Code))
		field := fmt.Sprintf("box12.%d.amount", i)
		label := "Box 12 code " + code + ": " + codeLabel(b.cat, code)
		var a calc.Amount
		switch code {
		case "A", "B", "M", "N":
			a = b.boxLabeled(doc, field, "12 "+code, label, c.Amount, via("f1040s2", "", FamilyOther))
		case "K":
			a = b.boxLabeled(doc, field, "12 "+code, label, c.Amount, via("f1040s2", "", FamilyOther))
			b.l.otherTaxes = append(b.l.otherTaxes, tagged[calc.LineAmount]{w: w, v: calc.LineAmount{Line: "17k", Amount: a, Type: "Excise tax on excess golden parachute payments"}})
		case "H":
			a = b.boxLabeled(doc, field, "12 "+code, label, c.Amount, to("f1040s1", "24f", FamilyOther))
			b.l.adjOther = append(b.l.adjOther, tagged[calc.LineAmount]{w: w, v: calc.LineAmount{Line: "24f", Amount: a, Type: "Contributions to section 501(c)(18)(D) pension plans"}})
		case "W":
			a = b.boxLabeled(doc, field, "12 "+code, label, c.Amount, to("f8889", "9", FamilyOther))
			b.hsaPerson(doc.Owner).Payroll = append(b.hsaPerson(doc.Owner).Payroll, a)
		case "TP":
			a = b.boxLabeled(doc, field, "12 "+code, label, c.Amount, via("f1040s1a", "", FamilyOther))
			cw.QualifiedTips = a
		case "TT":
			a = b.boxLabeled(doc, field, "12 "+code, label, c.Amount, via("f1040s1a", "", FamilyOther))
			cw.QualifiedOvertime = a
		default:
			a = b.boxLabeled(doc, field, "12 "+code, label, c.Amount, nowhere(b.codeWhy(code, doc.Owner)))
		}
		if a.Cents == 0 {
			continue
		}
		cw.Box12 = append(cw.Box12, calc.Box12{Code: code, Amount: a})
		if w2Codes[code].plan {
			b.res.Facts.Deferrals = append(b.res.Facts.Deferrals, Deferral{DocumentID: doc.ID, Person: doc.Owner, Employer: x.IssuerName,
				EmployerEIN: x.IssuerTIN, Code: code, Amount: a, Roth: w2Codes[code].roth})
		}
	}
}

// codeWhy says why a box 12 amount changes nothing on the return
// ("Left out of box 1 already; it sets Harold's 401(k) room in Plan.").
func (b *builder) codeWhy(code, person string) string {
	c := w2Codes[code]
	switch {
	case c.room != "":
		return fmt.Sprintf("Left out of box 1 already; it sets %s %s room in Plan.", b.possessive(person), c.room)
	case c.why != "":
		return c.why
	}
	return "It doesn't change the federal return."
}

func codeLabel(yc *model.YearCatalog, code string) string {
	for _, c := range yc.Lists[model.ListW2Box12] {
		if c.Value == code {
			return c.Label
		}
	}
	return ""
}

// states maps the state and local tax withheld on a W-2 (boxes 17 and 19),
// which count as state and local income tax on Schedule A line 5a.
func (b *builder) states(doc *docRef, states []model.W2State, w who) {
	for i, s := range states {
		b.detail(doc, fmt.Sprintf("states.%d.stateWages", i), "16", s.StateWages, "Used for your state return, which SerieX doesn't prepare.")
		b.l.add("itemized.stateLocalIncomeTax", w, b.box(doc, fmt.Sprintf("states.%d.stateTax", i), "17", s.StateTax, to("f1040sa", "5a", FamilyOther)))
		b.detail(doc, fmt.Sprintf("states.%d.localWages", i), "18", s.LocalWages, "Used for your local return, which SerieX doesn't prepare.")
		b.l.add("itemized.stateLocalIncomeTax", w, b.box(doc, fmt.Sprintf("states.%d.localTax", i), "19", s.LocalTax, to("f1040sa", "5a", FamilyOther)))
	}
}

// payStub projects a W-2's pay stub to December 31 (the paychecks left, the
// take-home pay and what the paychecks can carry, for Plan).
func (b *builder) payStub(doc *docRef, x *model.FormW2) {
	if x.PayStub == nil {
		return
	}
	plan := withholding.Plan401k
	for _, c := range x.Codes {
		switch strings.ToUpper(c.Code) {
		case "E", "BB":
			plan = withholding.Plan403b
		case "G", "EE":
			plan = withholding.Plan457b
		}
	}
	pf := PaycheckFacts{DocumentID: doc.ID, Person: doc.Owner, Employer: x.IssuerName, Plan: plan}
	proj, err := ProjectPayStub(*x.PayStub, plan, b.status)
	if err != nil {
		pf.Error = err.Error()
	} else if proj.Year != b.year {
		pf.Error = fmt.Sprintf("The pay stub is from %d; the %d W-2 needs a %d pay stub.", proj.Year, b.year, b.year)
	} else {
		pf.Projection = proj
	}
	b.res.Facts.Paychecks = append(b.res.Facts.Paychecks, pf)
}

// w2FromStub maps an estimated W-2 whose boxes are still empty from its pay
// stub's projection (dialog D3 fills the boxes; this covers a stub saved alone).
func (b *builder) w2FromStub(doc *docRef, x *model.FormW2) {
	var proj *withholding.Projection
	for _, p := range b.res.Facts.Paychecks {
		if p.DocumentID == doc.ID {
			proj = p.Projection
		}
	}
	w := b.docWho(doc)
	cw := calc.W2{Employer: x.IssuerName, EIN: x.IssuerTIN, RetirementPlan: x.RetirementPlan}
	if proj == nil {
		b.issue("D01", fmt.Sprintf("issue:doc:%d:payStub", doc.ID), doc.Owner, doc.ID, "payStub", "",
			fmt.Sprintf("%s can't be estimated from its pay stub. Check the pay date and the year-to-date amounts.", capFirst(b.docTitle(doc))), nil)
		b.l.w2s = append(b.l.w2s, tagged[calc.W2]{w: w, v: cw})
		return
	}
	stub := func(field, boxNo, label string, cents int64, d dest) calc.Amount {
		if cents == 0 {
			return calc.Amount{}
		}
		src := docSrc(doc.ID, "payStub."+field)
		b.res.Sources[src] = Source{Src: src, DocumentID: doc.ID, Kind: "paystub", Field: "payStub." + field, Box: boxNo,
			Label: label, Document: doc.Label, Form: doc.form, Issuer: doc.issuer, Owner: doc.Owner, Cents: cents,
			Family: d.family, Estimate: true, Note: fmt.Sprintf("Projected to December 31 from the pay stub of %s.", proj.PayDate)}
		b.res.Boxes = append(b.res.Boxes, BoxDestination{DocumentID: doc.ID, Field: "payStub." + field, Box: boxNo, Label: label,
			Cents: cents, Src: src, Form: d.form, Line: d.line, Path: pathText(d.form, d.line), Adds: d.adds(cents, src), Why: d.why,
			Used: d.why == "" && d.form != "", Owner: doc.Owner, Family: d.family, sign: d.sign, kept: cents})
		return calc.Amount{Cents: cents, Src: src}
	}
	p := proj.W2
	cw.Wages = stub("box1", "1", "Wages, tips, other compensation (projected)", p.Box1, to("f1040", "1a", FamilyWages))
	cw.FedWithheld = stub("box2", "2", "Federal income tax withheld (projected)", p.Box2, to("f1040", "25a", FamilyPaid))
	cw.SSWages = stub("box3", "3", "Social security wages (projected)", p.Box3, nowhere("Used to check the Social Security tax withheld."))
	cw.SSTax = stub("box4", "4", "Social security tax withheld (projected)", p.Box4, via("f1040s3", "11", FamilyPaid))
	cw.MedicareWages = stub("box5", "5", "Medicare wages and tips (projected)", p.Box5, to("f8959", "1", FamilyOther))
	cw.MedicareTax = stub("box6", "6", "Medicare tax withheld (projected)", p.Box6, to("f8959", "19", FamilyPaid))
	cw.DependentCare = stub("box10", "10", "Dependent care benefits (projected)", p.Box10, to("f2441", "12", FamilyOther))
	for _, c := range p.Box12 {
		code := c.Code
		a := stub("box12."+code, "12 "+code, "Box 12 code "+code+" (projected)", c.Amount, func() dest {
			if code == "W" {
				return to("f8889", "9", FamilyOther)
			}
			return nowhere(b.codeWhy(code, doc.Owner))
		}())
		if a.Cents == 0 {
			continue
		}
		cw.Box12 = append(cw.Box12, calc.Box12{Code: code, Amount: a})
		if code == "W" {
			b.hsaPerson(doc.Owner).Payroll = append(b.hsaPerson(doc.Owner).Payroll, a)
		}
		if w2Codes[code].plan {
			b.res.Facts.Deferrals = append(b.res.Facts.Deferrals, Deferral{DocumentID: doc.ID, Person: doc.Owner, Employer: x.IssuerName,
				EmployerEIN: x.IssuerTIN, Code: code, Amount: a, Roth: w2Codes[code].roth})
		}
	}
	b.l.w2s = append(b.l.w2s, tagged[calc.W2]{w: w, v: cw})
}

// w2g maps a Form W-2G: winnings are gambling income (Schedule 1 line 8b);
// federal tax withheld goes on Form 1040 line 25c.
func (b *builder) w2g(doc *docRef, x *model.FormW2G) {
	w := b.docWho(doc)
	a := b.box(doc, "box1", "1", x.Winnings, to("f1040s1", "8b", FamilyOther))
	if a.Cents != 0 {
		b.l.line8 = append(b.l.line8, tagged[calc.LineAmount]{w: w, v: calc.LineAmount{Line: "8b", Amount: a, Type: "Gambling"}})
	}
	b.l.add("payments.otherWithholding", w, b.box(doc, "box4", "4", x.FederalWithheld, to("f1040", "25c", FamilyPaid)))
	b.detail(doc, "box7", "7", x.IdenticalWagers, "Information from the payer; it doesn't change the return.")
	b.detail(doc, "box14", "14", x.StateWinnings, "Used for your state return, which SerieX doesn't prepare.")
	b.l.add("itemized.stateLocalIncomeTax", w, b.box(doc, "box15", "15", x.StateWithheld, to("f1040sa", "5a", FamilyOther)))
	b.detail(doc, "box16", "16", x.LocalWinnings, "Used for your local return, which SerieX doesn't prepare.")
	b.l.add("itemized.stateLocalIncomeTax", w, b.box(doc, "box17", "17", x.LocalWithheld, to("f1040sa", "5a", FamilyOther)))
}

// unreportedTips maps the tips not reported to the employer (Form 4137 line
// 1 for this job): they are income on Form 1040 line 1c, and the qualified
// part counts for the tips deduction (Schedule 1-A).
func (b *builder) unreportedTips(doc *docRef, u *model.UnreportedTips, cw *calc.W2, w who) {
	rec := b.box(doc, "unreportedTips.received", "", u.Received, to("f1040", "1c", FamilyWages))
	rep := b.box(doc, "unreportedTips.reported", "", u.Reported, minus("f1040", "1c", FamilyWages))
	under := b.box(doc, "unreportedTips.under20", "", u.Under20, nowhere("Taxed as income; only Social Security and Medicare tax leave it out (Form 4137 line 5)."))
	cw.TipsForm4137 = b.box(doc, "unreportedTips.qualified", "", u.Qualified, via("f1040s1a", "", FamilyOther))
	unreported := rec.Cents - rep.Cents
	if unreported <= 0 {
		return
	}
	b.l.add("income.tipsNotOnW2", w, b.docSum(doc, "unreportedTips.unreported", "Tips not reported to the employer (Form 4137 line 4)",
		rec, calc.Amount{Cents: -rep.Cents, Src: rep.Src}))
	if medicare := unreported - under.Cents; medicare > 0 {
		b.l.add("otherTax.unreportedTips", w, b.docSum(doc, "unreportedTips.medicare", "Unreported tips subject to Medicare tax (Form 4137 line 6)",
			rec, calc.Amount{Cents: -rep.Cents, Src: rep.Src}, calc.Amount{Cents: -under.Cents, Src: under.Src}))
	}
	if !wired["f4137"] {
		b.issue("W06", "issue:pending:f4137", doc.Owner, doc.ID, "unreportedTips", TopicTipsOvertime,
			fmt.Sprintf("Form 4137 isn't figured in this version yet, so the Social Security and Medicare tax on %s of tips not reported to the employer isn't counted.", money(unreported-int64(u.Under20))),
			map[string]int64{"cents": unreported - int64(u.Under20)})
	}
}

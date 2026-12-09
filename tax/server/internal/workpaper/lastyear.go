package workpaper

import (
	"fmt"
	"strings"

	"seriextax/internal/calc"
	"seriextax/internal/model"
)

// lastYear sets last year's key numbers: figured from last year's return when
// the household holds it, else as typed in "Last year in 8 numbers" (the
// year's "prior" section). Numbers the return can't give (the IRA basis while
// Form 8606 isn't figured, a net operating loss) come from what was typed.
func (b *builder) lastYear() {
	ly := LastYear{Year: b.year - 1}
	if p := b.d.Prior; p != nil && p.Kind != "prior" && p.Year == b.year-1 {
		if err := b.lastYearFromReturn(&ly, *p); err != nil {
			b.note(TopicLastYear, "", fmt.Sprintf("Your %d return in this file couldn't be figured (%v), so last year's numbers come from Last year in 8 numbers.", ly.Year, err))
			ly = LastYear{Year: b.year - 1}
		}
	}
	b.lastYearTyped(&ly)
	b.res.LastYear = ly
}

// lastYearFromReturn figures last year's return and reads its numbers.
func (b *builder) lastYearFromReturn(ly *LastYear, p YearData) error {
	p.Prior = nil // last year's own carryovers come from its "prior" section
	p.WhatIf = nil
	wp, err := Build(p)
	if err != nil {
		return err
	}
	res, err := calc.Compute(wp.Input)
	if err != nil {
		return err
	}
	ly.From = "return"
	ly.FilingStatus = wp.Input.FilingStatus
	yes := true
	ly.FullYearReturn = &yes
	f1040 := res.Form("f1040")
	num := func(form *calc.Form, key string, dollars int64) Number {
		id := "f1040"
		if form != nil {
			id = form.ID
		}
		src := "lastyear:" + id + ":" + key
		b.res.Sources[src] = Source{Src: src, Kind: "lastyear", Topic: TopicLastYear, Field: id + ":" + key,
			Label: lastYearLabel(id, key), Document: fmt.Sprintf("Your %d return", ly.Year), Form: FormName(id), Cents: dollars * 100, Family: FamilyOther}
		return Number{Cents: dollars * 100, Src: src, Known: true}
	}
	agiKey := "11a"
	if f1040 != nil {
		if _, ok := f1040.Lines["11a"]; !ok {
			agiKey = "11b"
		}
	}
	ly.AGI = num(f1040, agiKey, res.Summary.AGI)
	taxKey := "24"
	if ly.Year >= 2026 {
		taxKey = "24c"
	}
	ly.TotalTax = num(f1040, taxKey, res.Summary.TotalTax)
	// Form 2210 line 8 and the 1040-ES safe amount use the total tax less the
	// refundable credits and the taxes they leave out, which the calculator
	// works out on every return for next year's safe amount.
	ly.PenaltyTax = ly.TotalTax
	if f1040 != nil {
		if v, ok := f1040.Lines["ws.es.next.base"]; ok && v != res.Summary.TotalTax {
			ly.PenaltyTax = num(f1040, "ws.es.next.base", v)
			if s, ok := b.res.Sources[ly.PenaltyTax.Src]; ok {
				s.Note = fmt.Sprintf("Total tax (line %s) %s less the refundable credits and the taxes Form 2210 leaves out.", taxKey, money(res.Summary.TotalTax*100))
				b.res.Sources[ly.PenaltyTax.Src] = s
			}
		}
	}
	b.priorWork = wp
	if res.Summary.AppliedToNextYear > 0 {
		ly.AppliedToThisYear = num(f1040, "36", res.Summary.AppliedToNextYear)
	}
	if sd := res.Form("f1040sd"); sd != nil {
		if v := sd.Lines["ws.cloc.8"]; v > 0 {
			ly.ShortTermLoss = num(sd, "ws.cloc.8", v)
		}
		if v := sd.Lines["ws.cloc.13"]; v > 0 {
			ly.LongTermLoss = num(sd, "ws.cloc.13", v)
		}
	}
	sa := findForm(res, "f1040sa")
	if sa != nil {
		for _, c := range []struct{ key, kind string }{
			{"cash60", "cash"}, {"noncash50", "otherProperty"}, {"thirty", "thirtyPercent"},
			{"capgain30", "capitalGainProperty"}, {"capgain20", "capitalGainProperty20"},
		} {
			if v := sa.Lines["ws.charity.next."+c.key]; v > 0 {
				n := num(sa, "ws.charity.next."+c.key, v)
				ly.Charity = append(ly.Charity, CharityCarry{FromYear: ly.Year, Kind: c.kind, Amount: calc.Amount{Cents: n.Cents, Src: n.Src}})
			}
		}
	}
	itemized := res.Summary.DeductionKind == "itemized"
	ly.Itemized = &itemized
	ly.StandardDeduction = num(f1040, "ws.standard", res.Summary.StandardDeduction)
	if sa != nil {
		ly.ItemizedTotal = num(sa, map[bool]string{false: "17", true: "ws.total"}[ly.Year >= 2026], res.Summary.ItemizedDeductions)
		salesTax := sa.Checks["5a.sales_tax"]
		deducted := itemized && !salesTax && sa.Lines["5a"] > 0
		ly.StateIncomeTaxDeducted = &deducted
		if v, ok := sa.Lines["5a"]; ok && !salesTax {
			ly.StateIncomeTax = num(sa, "5a", v)
		}
		if v, ok := sa.Lines["5d"]; ok {
			ly.SALTBeforeLimit = num(sa, "5d", v)
		}
		if v, ok := sa.Lines["5e"]; ok {
			ly.SALTAfterLimit = num(sa, "5e", v)
		}
	} else {
		no := false
		ly.StateIncomeTaxDeducted = &no
		ly.ItemizedTotal = Number{Known: true}
		ly.SALTBeforeLimit, ly.SALTAfterLimit = Number{Known: true}, Number{Known: true}
	}
	// After-tax IRA money from Form 8606 line 14, once Form 8606 is figured.
	for _, f := range res.FormsOf("f8606") {
		if v, ok := f.Lines["14"]; ok {
			person := f.Owner
			if person == "" {
				person = model.PersonTaxpayer
			}
			n := num(f, "14", v)
			ly.IRABasis = append(ly.IRABasis, PersonAmount{Person: person, Amount: calc.Amount{Cents: n.Cents, Src: n.Src}})
		}
	}
	return nil
}

// jointTaxShare gives a return filed separately after a joint year the
// filer's share of last year's joint tax, which is what Form 2210 line 8 and
// the 1040-ES safe amount count (Publication 505, "Figuring your share of the
// joint tax"): the joint tax times the tax the filer would have paid on a
// separate return, over the taxes both spouses would have paid on separate
// returns. Both separate taxes are figured from last year's return in the
// file, split the way the separate returns are compared (each joint item by
// its share).
func (b *builder) jointTaxShare() {
	ly := &b.res.LastYear
	pw := b.priorWork
	if pw == nil || pw.Separate == nil || ly.FilingStatus != "mfj" || !ly.PenaltyTax.Known {
		return
	}
	tax := func(in calc.Input) (int64, bool) {
		res, err := calc.Compute(in)
		if err != nil {
			return 0, false
		}
		if f := res.Form("f1040"); f != nil {
			if v, ok := f.Lines["ws.es.next.base"]; ok {
				return v, true
			}
		}
		return res.Summary.TotalTax, true
	}
	tp, ok1 := tax(pw.Separate.Taxpayer)
	sp, ok2 := tax(pw.Separate.Spouse)
	if !ok1 || !ok2 {
		return
	}
	joint := ly.PenaltyTax.Cents / 100
	share := (joint + 1) / 2
	if tp+sp > 0 {
		share = (2*joint*tp + tp + sp) / (2 * (tp + sp)) // rounded to the dollar
	}
	src := "lastyear:f1040:jointshare"
	b.res.Sources[src] = Source{Src: src, Kind: "lastyear", Topic: TopicLastYear, Field: "f1040:jointshare",
		Label:    fmt.Sprintf("%s share of the %d joint tax", capFirst(b.possessive(model.PersonTaxpayer)), ly.Year),
		Document: fmt.Sprintf("Your %d return", ly.Year), Cents: share * 100, Family: FamilyOther,
		Note: fmt.Sprintf("The joint tax %s times %s, the tax %s would have paid filing separately, over %s, both separate taxes (Publication 505).",
			money(joint*100), money(tp*100), b.firstName(model.PersonTaxpayer), money((tp+sp)*100))}
	ly.PenaltyTax = Number{Cents: share * 100, Src: src, Known: true}
	b.note(TopicLastYear, "", fmt.Sprintf("Your %d return was joint, so the underpayment penalty counts %s share of its tax: %s of %s, in proportion to the tax each of you would have paid filing separately (Publication 505).",
		ly.Year, b.possessive(model.PersonTaxpayer), money(share*100), money(joint*100)))
}

func findForm(res *calc.Result, id string) *calc.Form {
	if f := res.Form(id); f != nil {
		return f
	}
	for _, f := range res.Unused {
		if f.ID == id {
			return f
		}
	}
	return nil
}

func lastYearLabel(form, key string) string {
	switch {
	case form == "f1040" && (key == "11a" || key == "11b"):
		return "Adjusted gross income"
	case form == "f1040" && strings.HasPrefix(key, "24"):
		return "Total tax"
	case form == "f1040" && key == "ws.es.next.base":
		return "Tax the underpayment penalty counts (total tax less refundable credits)"
	case form == "f1040" && key == "36":
		return "Refund applied to this year's estimated tax"
	case form == "f1040" && key == "ws.standard":
		return "Standard deduction"
	case key == "ws.cloc.8":
		return "Short-term capital loss carried over"
	case key == "ws.cloc.13":
		return "Long-term capital loss carried over"
	case strings.HasPrefix(key, "ws.charity.next."):
		return "Gifts to charity carried over"
	case form == "f1040sa" && key == "5a":
		return "State and local income taxes deducted (Schedule A line 5a)"
	case form == "f1040sa" && key == "5d":
		return "State and local taxes before the limit (Schedule A line 5d)"
	case form == "f1040sa" && key == "5e":
		return "State and local taxes after the limit (Schedule A line 5e)"
	case form == "f1040sa":
		return "Total itemized deductions"
	case form == "f8606":
		return "After-tax money in traditional IRAs (Form 8606 line 14)"
	}
	return FormName(form) + " " + key
}

// lastYearTyped fills what is still unknown from Last year in 8 numbers.
func (b *builder) lastYearTyped(ly *LastYear) {
	p := b.d.Sections.Prior
	typed := false
	num := func(field, label string, cents int64) Number {
		if cents == 0 {
			return Number{}
		}
		typed = true
		src := "prior:" + field
		fam := FamilyOther
		if strings.Contains(field, "LossCarryover") && !strings.HasPrefix(field, "netOperating") {
			fam = FamilySales
		}
		b.res.Sources[src] = Source{Src: src, Kind: "prior", Section: model.SectionPrior, Topic: TopicLastYear, Field: field,
			Label: label, Document: topicTitle(TopicLastYear), Cents: cents, Family: fam}
		b.answerBox(model.SectionPrior, TopicLastYear, field, label, "", cents, src, fam, priorDest(field, b.year))
		return Number{Cents: cents, Src: src, Known: true}
	}
	abs := func(c model.Cents) int64 {
		if c < 0 {
			return -int64(c)
		}
		return int64(c)
	}
	fromReturn := ly.From == "return"
	if !fromReturn {
		ly.AGI = num("agi", fmt.Sprintf("Adjusted gross income, %d", ly.Year), int64(p.AGI))
		ly.TotalTax = num("totalTax", fmt.Sprintf("Total tax, %d", ly.Year), int64(p.TotalTax))
		ly.PenaltyTax = ly.TotalTax
		ly.FullYearReturn = p.FullYearReturn
		ly.ShortTermLoss = num("shortTermLossCarryover", "Short-term capital loss carried over", abs(p.ShortTermLossCarryover))
		ly.LongTermLoss = num("longTermLossCarryover", "Long-term capital loss carried over", abs(p.LongTermLossCarryover))
		for i, c := range p.CharityCarryovers {
			if c.Amount == 0 {
				continue
			}
			n := num(fmt.Sprintf("charityCarryovers.%d.amount", i), fmt.Sprintf("Gifts to charity carried over from %d", c.FromYear), abs(c.Amount))
			kind := c.Kind
			if c.CharityType == "other" {
				// Gifts to charities that aren't 50% limit organizations keep
				// their 30% (20% for stock) limit.
				kind = map[string]string{"capitalGainProperty": "capitalGainProperty20"}[c.Kind]
				if kind == "" {
					kind = "thirtyPercent"
				}
			}
			ly.Charity = append(ly.Charity, CharityCarry{FromYear: c.FromYear, Kind: kind, Amount: calc.Amount{Cents: n.Cents, Src: n.Src}})
		}
		ly.Itemized = p.Itemized
		if p.Itemized != nil {
			typed = true
			deducted := *p.Itemized && !p.SalesTaxElected
			ly.StateIncomeTaxDeducted = &deducted
		}
		ly.StateIncomeTax = num("stateIncomeTaxDeducted", "State and local income taxes deducted (Schedule A line 5a)", int64(p.StateIncomeTaxDeducted))
		ly.SALTBeforeLimit = num("saltBeforeLimit", "State and local taxes before the limit (Schedule A line 5d)", int64(p.SALTBeforeLimit))
		ly.SALTAfterLimit = num("saltAfterLimit", "State and local taxes after the limit (Schedule A line 5e)", int64(p.SALTAfterLimit))
		ly.ItemizedTotal = num("itemizedTotal", "Total itemized deductions (Schedule A line 17)", int64(p.ItemizedTotal))
		ly.StandardDeduction = num("standardDeduction", "Standard deduction you could have taken", int64(p.StandardDeduction))
		// Without the state and local tax limit applying, 5e equals 5d.
		if ly.SALTBeforeLimit.Known && !ly.SALTAfterLimit.Known {
			ly.SALTAfterLimit = Number{Cents: ly.SALTBeforeLimit.Cents, Src: ly.SALTBeforeLimit.Src, Known: true}
		}
	}
	ly.NetOperatingLoss = num("netOperatingLossCarryover", "Net operating loss carried over", abs(p.NetOperatingLossCarryover))
	if len(ly.IRABasis) == 0 {
		for _, ib := range p.IRABasis {
			if ib.Traditional == 0 {
				continue
			}
			n := num("iraBasis."+ib.Person+".traditional", "After-tax money in traditional IRAs (Form 8606 line 14)", int64(ib.Traditional))
			ly.IRABasis = append(ly.IRABasis, PersonAmount{Person: ib.Person, Amount: calc.Amount{Cents: n.Cents, Src: n.Src}})
		}
	}
	if !fromReturn && typed {
		ly.From = "typed"
	}
}

// carryovers puts last year's carryovers on this year's return: capital
// losses on Schedule D lines 6 and 14, gifts to charity on Schedule A, and a
// net operating loss on Schedule 1 line 8a.
func (b *builder) carryovers() {
	ly := b.res.LastYear
	w := b.returnWho()
	if ly.ShortTermLoss.Cents > 0 {
		b.l.add("capitalGains.shortTermCarryover", w, calc.Amount{Cents: ly.ShortTermLoss.Cents, Src: ly.ShortTermLoss.Src})
	}
	if ly.LongTermLoss.Cents > 0 {
		b.l.add("capitalGains.longTermCarryover", w, calc.Amount{Cents: ly.LongTermLoss.Cents, Src: ly.LongTermLoss.Src})
	}
	for _, c := range ly.Charity {
		name := map[string]string{
			"cash": "charity.carryCash60", "otherProperty": "charity.carryNoncash50", "thirtyPercent": "charity.carry30",
			"capitalGainProperty": "charity.carryCapGain30", "capitalGainProperty20": "charity.carryCapGain20",
		}[c.Kind]
		if name == "" {
			name = "charity.carryCash60"
		}
		b.l.add(name, w, c.Amount)
	}
	if ly.NetOperatingLoss.Cents > 0 {
		// Form 172 distinguishes pre-2018 losses from later losses subject
		// to the 80% limit, and modifies the unused carryover. The single
		// entered balance supplies none of those facts, so it is retained
		// for review rather than deducted in full and used twice next year.
		b.issue("W06", "issue:prior:netOperatingLoss", model.PersonTaxpayer, 0, "prior.netOperatingLossCarryover", TopicLastYear,
			"A net operating loss carryover needs Form 172, which this version doesn't figure. No loss is deducted automatically; have the allowable deduction and unused carryover checked before filing.", nil)
	}
	carried := ly.ShortTermLoss.Cents > 0 || ly.LongTermLoss.Cents > 0 || len(ly.Charity) > 0 || ly.NetOperatingLoss.Cents > 0
	switch {
	case w.owner == model.OwnerJoint && carried:
		b.sepNote("Carryovers from last year are split half and half between the separate returns; the IRS splits a joint carryover by whose loss or gift it was (Pub. 504).")
	case b.status == "mfs" && ly.From == "return" && ly.FilingStatus == "mfj" && (carried || ly.AppliedToThisYear.Cents > 0):
		b.note(TopicLastYear, "", fmt.Sprintf("Your %d joint return's carryovers and the refund it applied to %d count in full on this separate return. The IRS splits a joint carryover by whose loss or gift it was (Pub. 504), and a joint payment as you both agree (Pub. 505).",
			ly.Year, b.year))
	}
}

// returnWho is whose an amount of the return as a whole is (last year's
// carryovers and applied refund, the payment sent with an extension): the
// filer's own, in full, except on a joint return, where it is both of yours
// and is split half each only when the separate returns are compared.
func (b *builder) returnWho() who {
	if b.married && b.status == "mfj" {
		return who{owner: model.OwnerJoint, bp: 5000}
	}
	return whoTaxpayer
}

// priorDest is where a number of Last year in 8 numbers goes.
func priorDest(field string, year int) dest {
	switch {
	case field == "shortTermLossCarryover":
		return minus("f1040sd", "6", FamilySales)
	case field == "longTermLossCarryover":
		return minus("f1040sd", "14", FamilySales)
	case field == "netOperatingLossCarryover":
		return minus("f1040s1", "8a", FamilyOther)
	case strings.HasPrefix(field, "charityCarryovers."):
		line := "14"
		if year < 2026 {
			line = "13"
		}
		return via("f1040sa", line, FamilyOther)
	case strings.HasPrefix(field, "iraBasis."):
		return via("f8606", "2", FamilyRetirement)
	case field == "agi" || field == "totalTax":
		return nowhere("Used for the penalty-free amount (Form 2210) and the estimated tax vouchers.")
	}
	return nowhere("Used to work out how much of a state or local income tax refund is taxable.")
}

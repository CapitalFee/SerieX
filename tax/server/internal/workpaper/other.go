package workpaper

import (
	"fmt"
	"strings"

	"seriextax/internal/calc"
	"seriextax/internal/model"
)

// government maps a Form 1099-G: unemployment (Schedule 1 line 7) and a state
// or local income tax refund, of which only the part that lowered last year's
// tax is income (Schedule 1 line 1).
func (b *builder) government(doc *docRef, x *model.Form1099G) {
	w := b.docWho(doc)
	cu := calc.Unemployment{}
	cu.Compensation = b.box(doc, "box1", "1", x.Unemployment, to("f1040s1", "7", FamilyOther))
	cu.Repaid = b.boxLabeled(doc, "unemploymentRepaid", "", fmt.Sprintf("Unemployment paid back in %d", b.year), x.UnemploymentRepaid, minus("f1040s1", "7", FamilyOther))
	cu.FedWithheld = b.box(doc, "box4", "4", x.FederalWithheld, to("f1040", "25b", FamilyPaid))
	if cu.Compensation.Cents != 0 || cu.Repaid.Cents != 0 || cu.FedWithheld.Cents != 0 {
		b.l.unemployment = append(b.l.unemployment, tagged[calc.Unemployment]{w: w, v: cu})
	}
	b.stateRefund(doc, x, w)
	for _, o := range []struct {
		field, box, typ string
		c               model.Cents
	}{{"box5", "5", "RTAA payments", x.RTAA}, {"box6", "6", "Taxable grants", x.TaxableGrants}} {
		if a := b.box(doc, o.field, o.box, o.c, to("f1040s1", "8z", FamilyOther)); a.Cents != 0 {
			b.l.line8 = append(b.l.line8, tagged[calc.LineAmount]{w: w, v: calc.LineAmount{Line: "8z", Amount: a, Type: o.typ}})
		}
	}
	if a := b.box(doc, "box10", "10", x.FamilyLeave, to("f1040s1", "8z", FamilyOther)); a.Cents != 0 {
		b.l.line8 = append(b.l.line8, tagged[calc.LineAmount]{w: w, v: calc.LineAmount{Line: "8z", Amount: a, Type: "Family leave benefits"}})
		b.note(TopicOtherIncome, doc.Owner, fmt.Sprintf("Family leave benefits from %s (box 10) are counted in full as other income. The part paid for by your own after-tax contributions may not be taxed; check the payer's statement.", doc.issuer))
	}
	for _, o := range []struct {
		field, box string
		c          model.Cents
	}{{"box7", "7", x.Agriculture}, {"box9", "9", x.MarketGain}} {
		if o.c == 0 {
			continue
		}
		b.detail(doc, o.field, o.box, o.c, "Farm income isn't covered in this version.")
		b.issue("D13", fmt.Sprintf("issue:doc:%d:farm", doc.ID), doc.Owner, doc.ID, o.field, "",
			fmt.Sprintf("Farm income isn't covered in this version. The 1099-G from %s shows farm payments. This return leaves them out, so it isn't complete. You can still plan, but don't file from this copy.", doc.issuer), nil)
	}
	b.stateTaxes(doc, "", x.States, b.pick("11", "12"), w)
}

// stateRefund works out the taxable part of a state or local income tax
// refund with the State and Local Income Tax Refund Worksheet of the Schedule
// 1 line 1 instructions (2025 Instructions for Form 1040, p. 90), from last
// year's numbers.
func (b *builder) stateRefund(doc *docRef, x *model.Form1099G, w who) {
	refund := int64(x.StateRefund)
	if refund == 0 {
		return
	}
	ly := b.res.LastYear
	prior := b.year - 1
	label := b.label(doc, "box2")
	src := docSrc(doc.ID, "box2")
	taxedSrc := docSrc(doc.ID, "box2.taxable")
	base := Source{DocumentID: doc.ID, Kind: doc.Kind, Field: "box2", Box: "2", Label: label, Document: doc.Label, Form: doc.form,
		Issuer: doc.issuer, Owner: doc.Owner, Family: FamilyOther, Estimate: doc.estimate()}
	notTaxed := func(why string) {
		b.addBox(doc, "box2", "2", label, x.StateRefund, "", nowhere(why))
	}
	// count lists box 2 with what it adds to Schedule 1 line 1: all of the
	// refund, or the taxable part the worksheet leaves (under its own Src).
	count := func(cents int64, how string) {
		s := base
		s.Note = how
		boxSrc := src
		if cents == refund {
			s.Src, s.Cents = src, refund
			b.res.Sources[src] = s
		} else {
			boxSrc = taxedSrc
			b.derived(taxedSrc, s, cents)
		}
		b.res.Boxes = append(b.res.Boxes, BoxDestination{DocumentID: doc.ID, Field: "box2", Box: "2", Label: label, Cents: refund,
			Src: boxSrc, Form: "f1040s1", Line: "1", Path: pathText("f1040s1", "1"), Adds: cents, Used: true, Owner: doc.Owner,
			Family: FamilyOther, sign: 1, kept: cents})
		b.l.add("income.stateRefund", w, calc.Amount{Cents: cents, Src: boxSrc})
	}
	if x.TradeOrBusiness {
		b.note(TopicSelfEmployment, doc.Owner, fmt.Sprintf("Box 8 of the 1099-G from %s says the refund is business income: it belongs on Schedule C, not Schedule 1.", doc.issuer))
	}
	if x.RefundYear != 0 && x.RefundYear != prior {
		count(refund, fmt.Sprintf("The refund is for %d, not %d, so the worksheet can't be used; all of it is counted.", x.RefundYear, prior))
		b.issue("W04", fmt.Sprintf("issue:doc:%d:refundYear", doc.ID), doc.Owner, doc.ID, "box3", TopicLastYear,
			fmt.Sprintf("The state refund on the 1099-G from %s is for %d. Work out its taxable part with Pub. 525 (Itemized Deduction Recoveries); this return counts all of it.", doc.issuer, x.RefundYear), nil)
		return
	}
	switch {
	case ly.Itemized == nil:
		count(refund, fmt.Sprintf("Counted in full until you say whether you itemized on your %d return.", prior))
		b.question(StatusItem{
			ID: fmt.Sprintf("question:doc:%d:stateRefund", doc.ID), DocumentID: doc.ID, Code: "D11", Kind: doc.Kind, Person: doc.Owner,
			Topic: TopicLastYear, Field: "prior.itemized", Cents: refund,
			Title:      fmt.Sprintf("Did you itemize on your %d return and deduct state income tax?", prior),
			Assumption: "Your state refund is taxable only then. We count all of it until you answer.",
		}, src)
		if s, ok := b.res.Sources[src]; ok {
			s.Question = fmt.Sprintf("question:doc:%d:stateRefund", doc.ID)
			b.res.Sources[src] = s
		}
		return
	case !*ly.Itemized:
		notTaxed(fmt.Sprintf("Not taxed: you didn't itemize on your %d return.", prior))
		return
	case ly.StateIncomeTaxDeducted != nil && !*ly.StateIncomeTaxDeducted:
		notTaxed(fmt.Sprintf("Not taxed: your %d return deducted sales tax, not state income tax.", prior))
		return
	}
	if !ly.ItemizedTotal.Known || !ly.StandardDeduction.Known || !ly.SALTBeforeLimit.Known || !ly.SALTAfterLimit.Known {
		id := fmt.Sprintf("question:doc:%d:stateRefund", doc.ID)
		count(refund, fmt.Sprintf("Counted in full until four numbers from your %d return are added.", prior))
		b.question(StatusItem{
			ID: id, DocumentID: doc.ID, Code: "D11", Kind: doc.Kind, Person: doc.Owner, Topic: TopicLastYear, Field: "prior.itemizedTotal", Cents: refund,
			Title:      fmt.Sprintf("How much of the %s state refund is taxable?", money(refund)),
			Assumption: fmt.Sprintf("We count all of it until you add, from your %d return, the state and local taxes before and after the limit (Schedule A lines 5d and 5e), the total itemized deductions (line 17) and the standard deduction you could have taken.", prior),
		}, src, taxedSrc)
		return
	}
	// The worksheet.
	l1 := refund
	if ly.StateIncomeTax.Known && ly.StateIncomeTax.Cents < l1 {
		l1 = ly.StateIncomeTax.Cents
	}
	l2 := ly.SALTBeforeLimit.Cents - ly.SALTAfterLimit.Cents
	if l2 < 0 {
		l2 = 0
	}
	if l1 <= l2 {
		notTaxed(fmt.Sprintf("Not taxed: the state and local tax limit already kept %s of your %d taxes from being deducted (worksheet line 2).", money(l2), prior))
		return
	}
	l3 := l1 - l2
	l4 := ly.ItemizedTotal.Cents
	l7 := ly.StandardDeduction.Cents
	if l7 >= l4 {
		notTaxed(fmt.Sprintf("Not taxed: your %d itemized deductions (%s) were not more than the standard deduction (%s).", prior, money(l4), money(l7)))
		return
	}
	l8 := l4 - l7
	taxed := l3
	if l8 < taxed {
		taxed = l8
	}
	count(taxed, fmt.Sprintf("State and Local Income Tax Refund Worksheet: refund %s (line 1, at most the state income tax deducted), less %s kept out by the limit (line 2) = %s; itemized deductions over the standard deduction %s (line 8); the smaller, %s, is taxable (line 9).",
		money(l1), money(l2), money(l3), money(l8), money(taxed)))
}

// nonemployee maps a Form 1099-NEC: pay for work done as a business goes on
// Schedule C; other pay is other income (Schedule 1 line 8z).
func (b *builder) nonemployee(doc *docRef, x *model.Form1099NEC) {
	w := b.docWho(doc)
	boxNo := b.pick("1", "1a")
	reportAs := b.reportAs(doc, x.ReportAs, "Is this pay for work you do on your own, as a business?",
		"We count it as business income (Schedule C and self-employment tax) until you answer.", x.Compensation)
	fi := FormIncome{DocumentID: doc.ID, Kind: doc.Kind, Payer: doc.issuer, PayerTIN: issuerTIN(doc), TipCodes: x.TipCodes}
	if reportAs == "other" {
		if a := b.box(doc, "box1", boxNo, x.Compensation, to("f1040s1", "8z", FamilyOther)); a.Cents != 0 {
			b.l.line8 = append(b.l.line8, tagged[calc.LineAmount]{w: w, v: calc.LineAmount{Line: "8z", Amount: a, Type: "Form 1099-NEC, " + doc.issuer}})
		}
	} else {
		fi.Gross = b.box(doc, "box1", boxNo, x.Compensation, to("f1040sc", "1", FamilyOther))
	}
	fi.Tips = b.box(doc, "box1b", "1b", x.CashTips, via("f1040s1a", "", FamilyOther))
	fi.QualifiedTips = b.box(doc, "qualifiedTips", "", x.QualifiedTips, via("f1040s1a", "", FamilyOther))
	fi.Overtime = b.box(doc, "box1d", "1d", x.Overtime, via("f1040s1a", "", FamilyOther))
	if ot := b.box(doc, "qualifiedOvertime", "", x.QualifiedOvertime, via("f1040s1a", "", FamilyOther)); ot.Cents != 0 && fi.Overtime.Cents == 0 {
		fi.Overtime = ot
	}
	if fi.Overtime.Cents != 0 {
		b.l.overtime1099 = append(b.l.overtime1099, tagged[calc.Overtime1099]{w: w, v: calc.Overtime1099{Business: doc.issuer, PayerTIN: x.IssuerTIN, Amount: fi.Overtime}})
	}
	if x.GoldenParachute != 0 {
		b.detail(doc, "box3", "3", x.GoldenParachute, "Excess golden parachute payments aren't covered in this version.")
		b.issue("D13", fmt.Sprintf("issue:doc:%d:parachute", doc.ID), doc.Owner, doc.ID, "box3", "",
			fmt.Sprintf("Golden parachute payments aren't covered in this version. The 1099-NEC from %s shows them in box 3. This return leaves them out, so it isn't complete. You can still plan, but don't file from this copy.", doc.issuer), nil)
	}
	fi.FedWithheld = b.withheld1099(doc, "", x.FederalWithheld, w)
	for i, s := range x.States {
		b.l.add("itemized.stateLocalIncomeTax", w, b.box(doc, fmt.Sprintf("states.%d.tax", i), "5", s.Tax, to("f1040sa", "5a", FamilyOther)))
		b.detail(doc, fmt.Sprintf("states.%d.income", i), "7", s.Income, "Used for your state return, which SerieX doesn't prepare.")
	}
	if reportAs != "other" {
		b.businessIncome(doc, x.BusinessID, fi)
	}
}

// reportAs reads how a 1099 is reported ("business", "other", "personal"),
// raising an open question when it isn't answered; an unanswered form counts
// as business income.
func (b *builder) reportAs(doc *docRef, v, question, assumption string, cents model.Cents) string {
	if v != "" || cents == 0 {
		return v
	}
	b.question(StatusItem{
		ID: fmt.Sprintf("question:doc:%d:reportAs", doc.ID), DocumentID: doc.ID, Code: "W03", Kind: doc.Kind, Person: doc.Owner,
		Field: "reportAs", Cents: int64(cents), Title: question, Assumption: assumption,
	})
	return "business"
}

// withheld1099 maps federal tax withheld on a Form 1099-NEC, 1099-MISC or
// 1099-K, business income or not (Form 1040 line 25b).
func (b *builder) withheld1099(doc *docRef, pre string, cents model.Cents, w who) calc.Amount {
	a := b.box(doc, pre+"box4", "4", cents, to("f1040", "25b", FamilyPaid))
	if a.Cents != 0 {
		form := "1099-MISC"
		if pre == "" {
			form = formShort(doc)
		}
		b.l.withheld1099 = append(b.l.withheld1099, tagged[calc.FormWithholding]{w: w, v: calc.FormWithholding{Form: form, Payer: doc.issuer, Amount: a}})
	}
	return a
}

// miscellaneous maps Form 1099-MISC boxes (alone, or the MISC part of a
// brokerage statement).
func (b *builder) miscellaneous(doc *docRef, x *model.Boxes1099MISC, pre, reportAs, businessID string) {
	w := b.docWho(doc)
	for _, o := range []struct {
		field, box, what string
		c                model.Cents
	}{{"box1", "1", "Rental income", x.Rents}, {"box2", "2", "Royalty income", x.Royalties}} {
		if o.c == 0 {
			continue
		}
		b.detail(doc, pre+o.field, o.box, o.c, o.what+" isn't covered in this version.")
		b.issue("D13", fmt.Sprintf("issue:doc:%d:%s%s", doc.ID, pre, o.field), doc.Owner, doc.ID, pre+o.field, "",
			fmt.Sprintf("%s isn't covered in this version. The 1099-MISC from %s has it in box %s. This return leaves it out, so it isn't complete. You can still plan, but don't file from this copy.", o.what, doc.issuer, o.box), nil)
	}
	fi := FormIncome{DocumentID: doc.ID, Kind: doc.Kind, Payer: doc.issuer, PayerTIN: issuerTIN(doc), TipCodes: x.TipCodes}
	if reportAs == "business" {
		fi.Gross = b.box(doc, pre+"box3", "3", x.OtherIncome, to("f1040sc", "1", FamilyOther))
	} else if a := b.box(doc, pre+"box3", "3", x.OtherIncome, to("f1040s1", "8z", FamilyOther)); a.Cents != 0 {
		b.l.line8 = append(b.l.line8, tagged[calc.LineAmount]{w: w, v: calc.LineAmount{Line: "8z", Amount: a, Type: "Form 1099-MISC, " + doc.issuer}})
	}
	if a := b.box(doc, pre+"box8", "8", x.Substitute, to("f1040s1", "8z", FamilyOther)); a.Cents != 0 {
		b.l.line8 = append(b.l.line8, tagged[calc.LineAmount]{w: w, v: calc.LineAmount{Line: "8z", Amount: a, Type: "Substitute payments in lieu of dividends, " + doc.issuer}})
	}
	if a := b.box(doc, pre+"box15", "15", x.NQDC, to("f1040s1", "8z", FamilyOther)); a.Cents != 0 {
		b.l.line8 = append(b.l.line8, tagged[calc.LineAmount]{w: w, v: calc.LineAmount{Line: "8z", Amount: a, Type: "Nonqualified deferred compensation, " + doc.issuer}})
		b.note(TopicOtherIncome, doc.Owner, "Box 15 of a 1099-MISC is deferred pay that broke the rules of section 409A: it is counted as other income, but the extra 20% tax and interest on it aren't figured in this version.")
	}
	for _, o := range []struct {
		field, box, why string
		c               model.Cents
	}{
		{"box5", "5", "Fishing boat proceeds are self-employment income; this version doesn't figure them.", x.FishingBoat},
		{"box6", "6", "Medical and health care payments are business income of the provider; enter them under Self-employment.", x.Medical},
		{"box9", "9", "Crop insurance proceeds are farm income, which this version doesn't cover.", x.CropInsurance},
		{"box10", "10", "Gross proceeds paid to an attorney: only your taxable part of a settlement is income, so enter it under Other income.", x.Attorney},
		{"box11", "11", "Fish purchased for resale is business information for the buyer.", x.FishPurchased},
		{"box12", "12", "Deferrals under a section 409A plan aren't taxed yet.", x.Section409A},
	} {
		b.detail(doc, pre+o.field, o.box, o.c, o.why)
	}
	fi.Tips = b.box(doc, pre+"box13a", "13a", x.CashTips, via("f1040s1a", "", FamilyOther))
	fi.QualifiedTips = b.box(doc, pre+"qualifiedTips", "", x.QualifiedTips, via("f1040s1a", "", FamilyOther))
	fi.Overtime = b.box(doc, pre+"box14", "14", x.Overtime, via("f1040s1a", "", FamilyOther))
	if ot := b.box(doc, pre+"qualifiedOvertime", "", x.QualifiedOvertime, via("f1040s1a", "", FamilyOther)); ot.Cents != 0 && fi.Overtime.Cents == 0 {
		fi.Overtime = ot
	}
	if fi.Overtime.Cents != 0 {
		b.l.overtime1099 = append(b.l.overtime1099, tagged[calc.Overtime1099]{w: w, v: calc.Overtime1099{Business: doc.issuer, Amount: fi.Overtime}})
	}
	fi.FedWithheld = b.withheld1099(doc, pre, x.FederalWithheld, w)
	for i, s := range x.States {
		b.l.add("itemized.stateLocalIncomeTax", w, b.box(doc, fmt.Sprintf("%sstates.%d.tax", pre, i), "16", s.Tax, to("f1040sa", "5a", FamilyOther)))
		b.detail(doc, fmt.Sprintf("%sstates.%d.income", pre, i), "18", s.Income, "Used for your state return, which SerieX doesn't prepare.")
	}
	if reportAs == "business" {
		b.businessIncome(doc, businessID, fi)
	}
}

// paymentCards maps a Form 1099-K: business receipts go on Schedule C;
// personal items sold at a loss, or payments sent by mistake, go in the entry
// space at the top of Schedule 1 and aren't taxed.
func (b *builder) paymentCards(doc *docRef, x *model.Form1099K) {
	w := b.docWho(doc)
	reportAs := b.reportAs(doc, x.ReportAs, "Was this for a business, or for personal items you sold?",
		"We count it as business income until you answer.", x.Gross)
	fi := FormIncome{DocumentID: doc.ID, Kind: doc.Kind, Payer: doc.issuer, PayerTIN: issuerTIN(doc), TipCodes: x.TipCodes}
	switch reportAs {
	case "personal":
		b.l.add("income.form1099KExcluded", w, b.box(doc, "box1a", "1a", x.Gross, to("f1040s1", "", FamilyOther)))
		b.note(TopicOtherIncome, doc.Owner, fmt.Sprintf("The 1099-K from %s is for personal items sold at a loss or payments sent by mistake: the amount goes in the space at the top of Schedule 1 and isn't taxed. A personal item sold at a gain is a capital gain: enter it under Other income as a sale.", doc.issuer))
	case "other":
		if a := b.box(doc, "box1a", "1a", x.Gross, to("f1040s1", "8z", FamilyOther)); a.Cents != 0 {
			b.l.line8 = append(b.l.line8, tagged[calc.LineAmount]{w: w, v: calc.LineAmount{Line: "8z", Amount: a, Type: "Form 1099-K, " + doc.issuer}})
		}
	default:
		fi.Gross = b.box(doc, "box1a", "1a", x.Gross, to("f1040sc", "1", FamilyOther))
	}
	b.detail(doc, "box1b", "1b", x.CardNotPresent, "Part of box 1a; information only.")
	fi.Tips = b.box(doc, "box1c", "1c", x.CashTips, via("f1040s1a", "", FamilyOther))
	fi.QualifiedTips = b.box(doc, "qualifiedTips", "", x.QualifiedTips, via("f1040s1a", "", FamilyOther))
	fi.FedWithheld = b.withheld1099(doc, "", x.FederalWithheld, w)
	for i, m := range []model.Cents{x.January, x.February, x.March, x.April, x.May, x.June, x.July, x.August, x.September, x.October, x.November, x.December} {
		b.detail(doc, fmt.Sprintf("box5%c", 'a'+i), fmt.Sprintf("5%c", 'a'+i), m, "Part of box 1a by month; information only.")
	}
	b.stateTaxes(doc, "", x.States, "8", w)
	if reportAs == "business" {
		b.businessIncome(doc, x.BusinessID, fi)
	}
}

// mortgage maps a Form 1098 (Schedule A lines 8a and, from 2026, 8d; the real
// estate taxes the lender paid, line 5b).
func (b *builder) mortgage(doc *docRef, x *model.Form1098) {
	w := b.docWho(doc)
	m := calc.Mortgage{Lender: doc.issuer}
	m.Interest = b.box(doc, "box1", "1", x.Interest, to("f1040sa", "8a", FamilyOther))
	m.Points = b.box(doc, "box6", "6", x.Points, to("f1040sa", "8a", FamilyOther))
	if b.year >= 2026 {
		m.Insurance = b.box(doc, "box5", "5", x.Insurance, to("f1040sa", "8d", FamilyOther))
	} else {
		b.detail(doc, "box5", "5", x.Insurance, "Mortgage insurance premiums can't be deducted for 2025.")
	}
	b.detail(doc, "box4", "4", x.RefundedInterest, "A refund of interest is income only if you deducted that interest in an earlier year.")
	// The loan's average balance checks the home mortgage limit (Pub. 936);
	// without one, the principal outstanding on January 1 stands in for it.
	m.AverageBalance = b.box(doc, "averageBalance", "", x.AverageBalance, nowhere("Used to check the home mortgage limit (Pub. 936)."))
	if p := b.box(doc, "box2", "2", x.Principal, nowhere("Used to check the home mortgage limit (Pub. 936).")); m.AverageBalance.Cents == 0 {
		m.AverageBalance = p
	}
	switch {
	case x.OriginationDate == "":
	case x.OriginationDate < "1987-10-14":
		m.Category = "grandfathered"
	case x.OriginationDate <= "2017-12-15":
		m.Category = "pre2018"
	}
	if x.UsedToBuyOrImprove != nil && !*x.UsedToBuyOrImprove {
		m.NotForHome = true
	}
	if x.HomeType == "other" {
		m.NotForHome = true
		b.note(TopicMortgage, doc.Owner, fmt.Sprintf("The loan from %s is for a home that is neither your main home nor your second home, so its interest isn't home mortgage interest.", doc.issuer))
	}
	b.l.mortgages = append(b.l.mortgages, tagged[calc.Mortgage]{w: w, v: m})
	b.l.add("itemized.realEstateTax", w, b.boxLabeled(doc, "propertyTax", "10", "Real estate taxes paid from escrow (box 10)", x.PropertyTax, to("f1040sa", "5b", FamilyOther)))
}

// studentLoan maps a Form 1098-E (Schedule 1 line 21).
func (b *builder) studentLoan(doc *docRef, x *model.Form1098E) {
	b.l.add("adjustments.studentLoanInterest", b.docWho(doc), b.box(doc, "box1", "1", x.Interest, via("f1040s1", "21", FamilyOther)))
}

// tuition maps a Form 1098-T into the student's education facts (Form 8863).
func (b *builder) tuition(doc *docRef, x *model.Form1098T) {
	st := TuitionStatement{DocumentID: doc.ID, School: doc.issuer, SchoolEIN: x.IssuerTIN, NextYearTerm: x.NextYearTerm, HalfTime: x.HalfTime, Graduate: x.Graduate}
	st.Payments = b.box(doc, "box1", "1", x.Payments, via("f8863", "27", FamilyOther))
	st.PriorYearAdjust = b.box(doc, "box4", "4", x.PriorYearAdjustment, nowhere("An adjustment to an earlier year's payments: it can change that year's credit, not this year's."))
	st.Scholarships = b.box(doc, "box5", "5", x.Scholarships, via("f8863", "27", FamilyOther))
	st.PriorYearAidDrop = b.box(doc, "box6", "6", x.PriorYearAidChange, nowhere("A change to an earlier year's grants: it can make part of that year's credit taxable again."))
	b.detail(doc, "box10", "10", x.InsuranceRefund, "Information from the school; it doesn't change the return.")
	student := doc.Owner
	f := b.studentFacts(student)
	f.Statements = append(f.Statements, st)
}

// carLoanStatement maps a Form 1098-VLI (or, for 2025, the lender's own
// statement) into the car loan interest deduction (Schedule 1-A).
func (b *builder) carLoanStatement(doc *docRef, x *model.Form1098VLI) {
	w := b.docWho(doc)
	original, assembled := x.OriginalUseBox, x.USAssemblyBox
	answered := true
	if b.year < 2026 {
		answered = x.OriginalUse != nil && x.AssembledInUS != nil
		original = x.OriginalUse != nil && *x.OriginalUse
		assembled = x.AssembledInUS != nil && *x.AssembledInUS
	}
	b.detail(doc, "box4", "4", x.Principal, "Information from the lender; it doesn't change the return.")
	b.detail(doc, "box5", "5", x.RefundedInterest, "Information from the lender; it doesn't change the return.")
	vin := strings.TrimSpace(x.VIN)
	var skip string
	switch {
	case vin == "" || !answered:
		skip = "Counted once the vehicle identification number and the questions about the car are filled in."
		b.carLoanIssue(doc.ID, doc.Owner, fmt.Sprintf("issue:doc:%d:carLoan", doc.ID), "box2d")
	case x.PersonalUse != nil && !*x.PersonalUse:
		skip = "Only a car used mostly for personal purposes qualifies."
	}
	if skip != "" {
		b.detail(doc, "box1", "1", x.Interest, skip)
		b.addBox(doc, "businessInterest", "", "Part deducted as a business expense", x.BusinessInterest, "", nowhere("Deducted on Schedule C instead."))
		return
	}
	cl := calc.CarLoan{VIN: vin, OriginalUse: original, USAssembly: assembled}
	cl.Interest = b.box(doc, "box1", "1", x.Interest, via("f1040s1a", "", FamilyOther))
	cl.BusinessPart = b.boxLabeled(doc, "businessInterest", "", "Part deducted as a business expense", x.BusinessInterest, nowhere("Deducted on Schedule C instead."))
	b.l.carLoans = append(b.l.carLoans, tagged[calc.CarLoan]{w: w, v: cl})
}

func (b *builder) carLoanIssue(docID int64, person, id, field string) {
	b.issue("D17", id, person, docID, field, TopicCarLoan,
		"Add the vehicle identification number and answer the 2 questions about the car.", nil)
}

// hsaDistribution maps a Form 1099-SA into the person's HSA facts (Form 8889
// Part II), with the open question whether all of it paid medical costs.
func (b *builder) hsaDistribution(doc *docRef, x *model.Form1099SA) {
	if x.AccountType != "" && x.AccountType != "hsa" {
		b.detail(doc, "box1", "1", x.Gross, "Archer and Medicare Advantage MSA payouts go on Form 8853, which this version doesn't cover.")
		b.issue("D13", fmt.Sprintf("issue:doc:%d:msa", doc.ID), doc.Owner, doc.ID, "accountType", "",
			fmt.Sprintf("Archer and Medicare Advantage MSAs (Form 8853) aren't covered in this version. This return leaves the 1099-SA from %s out, so it isn't complete. You can still plan, but don't file from this copy.", doc.issuer), nil)
		return
	}
	d := HSADistribution{DocumentID: doc.ID, Code: x.Code, AccountType: x.AccountType, AllMedical: x.AllMedical}
	d.Gross = b.box(doc, "box1", "1", x.Gross, to("f8889", "14a", FamilyOther))
	d.ExcessEarnings = b.box(doc, "box2", "2", x.ExcessEarnings, nowhere("Part of box 1: earnings on an excess contribution taken out."))
	b.detail(doc, "box4", "4", x.DeathValue, "Information from the trustee; it doesn't change the return.")
	d.MedicalAmount = b.boxLabeled(doc, "medicalAmount", "", "Part used for medical costs", x.MedicalAmount, to("f8889", "15", FamilyOther))
	d.RolledOver = b.boxLabeled(doc, "rolledOver", "", "Rolled over to another HSA", x.RolledOver, to("f8889", "14b", FamilyOther))
	if x.AllMedical == nil && x.Gross != 0 && x.Code != "5" {
		b.question(StatusItem{
			ID: fmt.Sprintf("question:doc:%d:medical", doc.ID), DocumentID: doc.ID, Code: "W05", Kind: doc.Kind, Person: doc.Owner,
			Field: "allMedical", Cents: int64(x.Gross),
			Title:      fmt.Sprintf("Was all of %s %s HSA payout used for medical costs?", b.possessive(doc.Owner), money(int64(x.Gross))),
			Assumption: "Until you answer, it counts as not used for medical costs: taxed, with an extra 20% before age 65.",
		}, d.Gross.Src)
	}
	f := b.hsaPerson(doc.Owner)
	f.Distributions = append(f.Distributions, d)
}

// hsaReport keeps a Form 5498-SA for the checks on Form 8889 line 2. It is
// not needed to file.
func (b *builder) hsaReport(doc *docRef, x *model.Form5498SA) {
	b.detail(doc, "box1", "1", x.ArcherContrib, "Archer MSA contributions aren't covered in this version.")
	a := b.box(doc, "box2", "2", x.Contributions, nowhere("Not needed to file: it checks the contributions on Form 8889 line 2."))
	b.detail(doc, "box3", "3", x.NextYearContrib, fmt.Sprintf("Contributions made in %d for %d: already in box 2.", b.year+1, b.year))
	b.detail(doc, "box4", "4", x.Rollovers, "Rollovers aren't contributions; information only.")
	b.detail(doc, "box5", "5", x.Value, "The account's value at the end of the year; information only.")
	if a.Cents != 0 {
		f := b.hsaPerson(doc.Owner)
		f.Reported = append(f.Reported, a)
	}
}

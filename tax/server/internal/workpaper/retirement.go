package workpaper

import (
	"fmt"
	"strings"
	"time"

	"seriextax/internal/calc"
	"seriextax/internal/model"
)

// retirement maps a Form 1099-R (alone, or the R part of a brokerage
// statement) and the answers about what happened to the money (dialog D4).
func (b *builder) retirement(doc *docRef, x *model.Boxes1099R, pre string) {
	w := b.docWho(doc)
	person := doc.Owner
	codes := strings.ToUpper(strings.Join(x.Codes, ""))
	ira := x.IRASEPSIMPLE
	grossLine, taxLine := "5a", "5b"
	if ira {
		grossLine, taxLine = "4a", "4b"
	}
	// What box 2a adds: a pension's taxable amount is box 2a; an IRA's is
	// figured from box 1, so its box 2a only informs.
	taxDest := to("f1040", taxLine, FamilyRetirement)
	if ira {
		taxDest = via("f1040", taxLine, FamilyRetirement)
	}
	cr := calc.Retirement{Payer: doc.issuer, Codes: codes, IRA: ira, TaxableNotDetermined: x.TaxableNotDetermined}
	cr.Gross = b.box(doc, pre+"box1", "1", x.Gross, to("f1040", grossLine, FamilyRetirement))
	// For an IRA the calculator figures the taxable part from box 1 (less
	// rollovers and gifts to charity, and the after-tax part on Form 8606), so
	// box 2a is kept for reference; a pension uses box 2a.
	cr.Taxable = b.box(doc, pre+"box2a", "2a", x.Taxable, taxDest)
	b.detail(doc, pre+"box3", "3", x.CapitalGain, "The capital gain part of a lump sum matters only for Form 4972, which this version doesn't cover.")
	cr.FedWithheld = b.box(doc, pre+"box4", "4", x.FederalWithheld, to("f1040", "25b", FamilyPaid))
	b.detail(doc, pre+"box5", "5", x.EmployeeContrib, "Your own after-tax contributions: they are left out of the taxable amount in box 2a.")
	b.detail(doc, pre+"box6", "6", x.NUA, "Net unrealized appreciation in employer stock is taxed when the stock is sold.")
	b.detail(doc, pre+"box7d", "7d", x.ExcessEarnings, "Information from the payer; it doesn't change the return.")
	b.detail(doc, pre+"box8", "8", x.Other, "Information from the payer; it doesn't change the return.")
	b.detail(doc, pre+"box9b", "9b", x.TotalEmployeeContrib, "Information from the payer; it doesn't change the return.")
	b.detail(doc, pre+"box10", "10", x.IRR, "Information from the payer; it doesn't change the return.")
	for i, s := range x.States {
		b.l.add("itemized.stateLocalIncomeTax", w, b.box(doc, fmt.Sprintf("%sstates.%d.tax", pre, i), "14", s.Tax, to("f1040sa", "5a", FamilyOther)))
		b.detail(doc, fmt.Sprintf("%sstates.%d.income", pre, i), "16", s.Income, "Used for your state return, which SerieX doesn't prepare.")
	}
	for i, s := range x.Locals {
		b.l.add("itemized.stateLocalIncomeTax", w, b.box(doc, fmt.Sprintf("%slocals.%d.tax", pre, i), "17", s.Tax, to("f1040sa", "5a", FamilyOther)))
		b.detail(doc, fmt.Sprintf("%slocals.%d.income", pre, i), "19", s.Income, "Used for your local return, which SerieX doesn't prepare.")
	}

	// What happened to the money.
	rollDest := minus("f1040", "5b", FamilyRetirement)
	if ira {
		rollDest = via("f1040", "4b", FamilyRetirement)
	}
	cr.RolledOver = b.boxLabeled(doc, pre+"rolledOver", "", "Put back into a plan or IRA within 60 days (rollover)", x.RolledOver, rollDest)
	if ira {
		b.detail(doc, pre+"psoPremiums", "", x.PSOPremiums, "Only a payout from a government retirement plan to a retired public safety officer can leave out insurance premiums.")
	} else {
		cr.PSOExclusion = b.box(doc, pre+"psoPremiums", "", x.PSOPremiums, minus("f1040", "5b", FamilyRetirement))
	}
	if x.QCD != 0 {
		if b.qcdAge(person) {
			cr.QCD = b.boxLabeled(doc, pre+"qcd", "", "Paid straight from the IRA to a charity", x.QCD, via("f1040", "4b", FamilyRetirement))
		} else {
			b.addBox(doc, pre+"qcd", "", "Paid straight from the IRA to a charity", x.QCD, "",
				nowhere(fmt.Sprintf("A gift straight from an IRA counts only from age 70½; %s isn't 70½ in %d.", b.firstName(person), b.year)))
		}
	}
	// A conversion to a Roth IRA comes only from a traditional, SEP or SIMPLE
	// IRA (Roth payouts carry codes J, Q or T).
	traditional := ira && !hasCode(codes, "J") && !hasCode(codes, "Q") && !hasCode(codes, "T")
	var conv calc.Amount
	if traditional {
		conv = b.boxLabeled(doc, pre+"convertedToRoth", "", "Moved into a Roth IRA (conversion)", x.ConvertedToRoth, via("f8606", "16", FamilyRetirement))
	} else {
		b.addBox(doc, pre+"convertedToRoth", "", "Moved into a Roth IRA (conversion)", x.ConvertedToRoth, "",
			nowhere("Only a payout from a traditional, SEP or SIMPLE IRA can be converted to a Roth IRA."))
	}
	// What the payout was used for can't be more than box 1.
	if used := cr.RolledOver.Cents + cr.QCD.Cents + conv.Cents; used > int64(x.Gross) {
		b.issue("W08", fmt.Sprintf("issue:doc:%d:%sused", doc.ID, pre), person, doc.ID, pre+"rolledOver", "",
			fmt.Sprintf("The amounts rolled over, given to charity and converted (%s) are more than the payout from %s (%s). Please check them.", money(used), doc.issuer, money(int64(x.Gross))),
			map[string]int64{"used": used, "gross": int64(x.Gross)})
		conv = calc.Amount{}
		if cr.RolledOver.Cents+cr.QCD.Cents > int64(x.Gross) {
			cr.QCD = calc.Amount{}
		}
		if cr.RolledOver.Cents > int64(x.Gross) {
			cr.RolledOver.Cents = int64(x.Gross)
		}
	}
	pf := calc.PayoutFacts{ConvertedToRoth: conv}

	// Early distribution (code 1, or S from a SIMPLE IRA in its first two years).
	if hasCode(codes, "1") || hasCode(codes, "S") {
		exc := b.boxLabeled(doc, pre+"exceptionAmount", "", "Part covered by an exception to the extra 10% tax", x.ExceptionAmount, via("f5329", "2", FamilyOther))
		taxable := x.Taxable
		if taxable == 0 {
			taxable = x.Gross
		}
		if code := b.exceptionCode(doc, pre, x.ExceptionCode, ira); code != "" {
			pf.ExceptionCode, pf.ExceptionAmount = code, exc
			if x.ExceptionAmount == 0 || x.ExceptionAmount >= taxable {
				cr.EarlyException = true
			}
		}
		b.res.Facts.EarlyDistributions = append(b.res.Facts.EarlyDistributions, EarlyDistribution{
			DocumentID: doc.ID, Person: person, Payer: doc.issuer, Taxable: firstNonZero(cr.Taxable, cr.Gross), Codes: codes, IRA: ira,
			ExceptionCode: x.ExceptionCode, ExceptionAmount: exc,
		})
		if x.ExceptionCode != "" && x.ExceptionAmount > 0 && x.ExceptionAmount < taxable {
			b.note(TopicRetirement, person, fmt.Sprintf("An exception covers %s of the early payout from %s; Form 5329 works out the extra 10%% tax on the rest.", money(int64(x.ExceptionAmount)), doc.issuer))
		}
	} else {
		b.addBox(doc, pre+"exceptionAmount", "", "Part covered by an exception to the extra 10% tax", x.ExceptionAmount, "",
			nowhere("Counts only for an early payout (code 1 or S in box 7)."))
	}
	if ira {
		f := b.iraPerson(person)
		f.Distributions = append(f.Distributions, IRADistribution{
			DocumentID: doc.ID, Gross: cr.Gross, Taxable: cr.Taxable, TaxableNotDetermined: x.TaxableNotDetermined, Codes: codes,
			RolledOver: cr.RolledOver, QCD: cr.QCD, ConvertedToRoth: conv, AfterTaxMoney: x.AfterTaxMoney,
		})
		b.iraQuestion(doc, x, cr, codes)
	} else {
		b.pensionQuestion(doc, x, cr, codes)
	}
	b.l.retirement = append(b.l.retirement, tagged[payout]{w: w, v: payout{R: cr, P: pf}})
}

// pensionQuestion: a pension or annuity payout whose taxable amount isn't
// determined (box 2b) and whose box 2a is empty counts in full until the
// taxable part is entered in box 2a (finding D06). The payer leaves it out
// when it doesn't know the part of the payout that is your own after-tax
// money coming back; the Simplified Method of Publication 575 works it out.
func (b *builder) pensionQuestion(doc *docRef, x *model.Boxes1099R, cr calc.Retirement, codes string) {
	if !x.TaxableNotDetermined || x.Gross == 0 || x.Taxable != 0 {
		return
	}
	for _, c := range []string{"G", "H", "J", "Q", "T"} {
		if hasCode(codes, c) {
			return // a direct rollover or a Roth payout: the calculator settles it
		}
	}
	person := doc.Owner
	b.question(StatusItem{
		ID: fmt.Sprintf("question:doc:%d:taxable", doc.ID), DocumentID: doc.ID, Code: "D06", Kind: doc.Kind, Person: person,
		Field: "box2a", Cents: int64(x.Gross),
		Title: fmt.Sprintf("How much of %s %s pension from %s is taxable?", b.possessive(person), money(int64(x.Gross)), doc.issuer),
		Assumption: "We count all of it until you enter the taxable part in box 2a. If part of what went into the plan was already taxed, " +
			"Publication 575 shows how to work out the taxable part, or ask the payer.",
	}, cr.Gross.Src)
}

// Exceptions to the extra 10% tax that apply only to workplace plans or only
// to IRAs (Instructions for Form 5329, line 2).
var (
	planOnlyExceptions = map[string]bool{"01": true, "06": true, "24": true}
	iraOnlyExceptions  = map[string]bool{"07": true, "08": true, "09": true}
)

// exceptionCode checks an exception chosen for an early payout: "more than one
// exception" is number 12 on Form 5329; one that doesn't apply to this kind of
// plan, or doesn't exist for the year, is reported and left out.
func (b *builder) exceptionCode(doc *docRef, pre, code string, ira bool) string {
	if code == "" {
		return ""
	}
	if code == "99" {
		return "12"
	}
	why := ""
	switch {
	case code == "24" && b.year < 2026:
		why = "exception 24 starts in 2026"
	case planOnlyExceptions[code] && ira:
		why = "exception " + code + " applies only to payouts from a workplace plan, not from an IRA"
	case iraOnlyExceptions[code] && !ira:
		why = "exception " + code + " applies only to payouts from an IRA"
	}
	if why == "" {
		return code
	}
	b.issue("W08", fmt.Sprintf("issue:doc:%d:%sexception", doc.ID, pre), doc.Owner, doc.ID, pre+"exceptionCode", TopicRetirement,
		fmt.Sprintf("The exception chosen for the early payout from %s doesn't fit: %s. The extra 10%% tax is counted until you choose another.", doc.issuer, why), nil)
	return ""
}

func firstNonZero(as ...calc.Amount) calc.Amount {
	for _, a := range as {
		if a.Cents != 0 {
			return a
		}
	}
	return calc.Amount{}
}

// hasCode reports a one-character distribution code among a 1099-R's box 7 codes.
func hasCode(codes, c string) bool { return strings.Contains(codes, c) }

// qcdAge reports whether a person is 70½ or older by December 31 (a gift
// straight from an IRA must be made at 70½ or older; the date of each gift is
// not kept, so the year end is used).
func (b *builder) qcdAge(person string) bool {
	t, err := time.Parse(time.DateOnly, b.birthDate(person))
	if err != nil {
		return true // unknown: finding P01 asks for the date of birth
	}
	return !t.AddDate(70, 6, 0).After(time.Date(b.year, 12, 31, 0, 0, 0, 0, time.UTC))
}

// iraQuestion settles "taxable amount not determined" for an IRA payout
// (finding D06, dialog D4): all of it counts until the household answers
// whether any after-tax money was ever put in.
func (b *builder) iraQuestion(doc *docRef, x *model.Boxes1099R, cr calc.Retirement, codes string) {
	if x.Gross == 0 {
		return
	}
	if hasCode(codes, "G") || hasCode(codes, "H") || hasCode(codes, "Q") {
		return // a direct rollover or a qualified Roth payout: nothing to settle
	}
	person := doc.Owner
	basis := b.iraBasisCents(person)
	value := b.iraValueKnown(person)
	traditional := !hasCode(codes, "J") && !hasCode(codes, "T")
	if traditional && basis > 0 && !value {
		b.question(StatusItem{ID: fmt.Sprintf("question:doc:%d:taxable", doc.ID), DocumentID: doc.ID, Code: "D06", Kind: doc.Kind, Person: person,
			Field: "yearEndValue", Cents: int64(x.Gross), Title: fmt.Sprintf("How much were all of %s traditional IRAs worth on Dec 31, %d?", b.possessive(person), b.year),
			Assumption: "We count the payout as taxable until you add the year-end value. Form 8606 needs it to work out the after-tax part; confirm the value when it is zero."}, cr.Gross.Src, cr.Taxable.Src)
		return
	}
	if !x.TaxableNotDetermined {
		return
	}
	name := b.firstName(person)
	id := fmt.Sprintf("question:doc:%d:taxable", doc.ID)
	item := StatusItem{
		ID: id, DocumentID: doc.ID, Code: "D06", Kind: doc.Kind, Person: person, Field: "afterTaxMoney", Cents: int64(x.Gross),
		Title:      fmt.Sprintf("Is all of %s %s IRA payout taxable?", b.possessive(person), money(int64(x.Gross))),
		Assumption: "We count all of it until you answer.",
	}
	// With last year's after-tax money known, Form 8606 already leaves part
	// of the payout out while the question waits.
	known := fmt.Sprintf("Form 8606 leaves out the after-tax part, using the %s of after-tax money on %s last Form 8606, until you answer.", money(basis), b.possessive(person))
	switch x.AfterTaxMoney {
	case "no":
		return
	case "yes":
		switch {
		case basis > 0 && value:
			b.note(TopicRetirement, person, fmt.Sprintf("%s put after-tax money into a traditional IRA, so Form 8606 works out the part of the payout from %s that isn't taxed.", capFirst(name), doc.issuer))
			return
		case basis > 0:
			item.Title = fmt.Sprintf("How much were all of %s traditional IRAs worth on Dec 31, %d?", b.possessive(person), b.year)
			item.Assumption = fmt.Sprintf("Form 8606 uses the %s of after-tax money with no year-end value until you add it, which can leave too much of the payout out.", money(basis))
		case value:
			item.Title = fmt.Sprintf("How much of %s IRA money was after-tax?", b.possessive(person))
			item.Assumption = fmt.Sprintf("We count all of it until you add %s after-tax total from %s last Form 8606 (line 14).", b.possessive(person), b.possessive(person))
		default:
			item.Title = fmt.Sprintf("How much of %s IRA money was after-tax?", b.possessive(person))
			item.Assumption = fmt.Sprintf("We count all of it until you add %s after-tax total from %s last Form 8606 (line 14) and the value of all %s traditional IRAs on Dec 31, %d.",
				b.possessive(person), b.possessive(person), b.possessive(person), b.year)
		}
	case "unsure":
		item.Assumption = "We count all of it until you know. Look for Form 8606 in past returns, or ask the IRA's bank."
		if basis > 0 {
			item.Assumption = known
		}
	default:
		if basis > 0 {
			item.Assumption = known
		}
	}
	b.question(item, cr.Gross.Src, cr.Taxable.Src)
}

// iraBasisCents is last year's after-tax IRA money of a person (0 when not known).
func (b *builder) iraBasisCents(person string) int64 {
	for _, pa := range b.res.LastYear.IRABasis {
		if pa.Person == person && pa.Amount.Cents > 0 {
			return pa.Amount.Cents
		}
	}
	return 0
}

func (b *builder) iraValueKnown(person string) bool {
	for _, p := range b.d.Sections.IRA.People {
		if p.Person == person && (p.YearEndValue > 0 || p.YearEndValueKnown) {
			return true
		}
	}
	return false
}

// socialSecurity maps a Form SSA-1099. Medicare premiums taken from the
// benefits are medical costs on Schedule A.
func (b *builder) socialSecurity(doc *docRef, x *model.FormSSA1099) {
	w := b.docWho(doc)
	cs := calc.SocialSecurity{}
	if x.NetBenefits == 0 && (x.BenefitsPaid != 0 || x.BenefitsRepaid != 0) {
		// Box 5 is empty: line 6a takes box 3 less box 4, as box 5 would.
		cs.Paid = b.box(doc, "box3", "3", x.BenefitsPaid, to("f1040", "6a", FamilyRetirement))
		cs.Repaid = b.box(doc, "box4", "4", x.BenefitsRepaid, minus("f1040", "6a", FamilyRetirement))
		cs.Net = b.docSum(doc, "box3-box4", "Net benefits (box 3 less box 4)", cs.Paid, calc.Amount{Cents: -cs.Repaid.Cents, Src: cs.Repaid.Src})
		if s, ok := b.res.Sources[cs.Net.Src]; ok && s.Kind == "sum" {
			s.Note = "Box 3 less box 4, as box 5 shows it."
			b.res.Sources[cs.Net.Src] = s
		}
	} else {
		cs.Paid = b.box(doc, "box3", "3", x.BenefitsPaid, nowhere("Box 5 (box 3 less box 4) is what counts."))
		cs.Repaid = b.box(doc, "box4", "4", x.BenefitsRepaid, nowhere("Box 5 (box 3 less box 4) is what counts."))
		cs.Net = b.box(doc, "box5", "5", x.NetBenefits, to("f1040", "6a", FamilyRetirement))
	}
	cs.FedWithheld = b.box(doc, "box6", "6", x.FederalWithheld, to("f1040", "25b", FamilyPaid))
	b.l.add("itemized.medical", w, b.boxLabeled(doc, "medicarePartB", "", "Medicare Part B premiums", x.MedicarePartB, to("f1040sa", "1", FamilyOther)))
	b.l.add("itemized.medical", w, b.boxLabeled(doc, "medicarePartC", "", "Medicare Part C premiums", x.MedicarePartC, to("f1040sa", "1", FamilyOther)))
	b.l.add("itemized.medical", w, b.boxLabeled(doc, "medicarePartD", "", "Medicare Part D premiums", x.MedicarePartD, to("f1040sa", "1", FamilyOther)))
	b.l.social = append(b.l.social, tagged[calc.SocialSecurity]{w: w, v: cs})
}

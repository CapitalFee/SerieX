package workpaper

import (
	"fmt"
	"strings"

	"seriextax/internal/model"
)

// document maps one document. Expected and "not coming" documents count
// nothing: an expected one is listed in Status.Expected.
func (b *builder) document(doc *docRef) error {
	switch doc.status() {
	case model.StatusExpected:
		b.expected(doc)
		return nil
	case model.StatusNotComing:
		return nil
	}
	if doc.Owner == model.PersonSpouse && !b.married {
		b.issue("W02", fmt.Sprintf("issue:doc:%d:owner", doc.ID), model.PersonSpouse, doc.ID, "owner", TopicPeople,
			fmt.Sprintf("The %s from %s belongs to your spouse, but this return isn't a joint or separate return, so it is left out.", formShort(doc), doc.issuer), nil)
	}
	if doc.estimate() {
		b.estimated(doc)
	}
	switch x := doc.body.(type) {
	case *model.FormW2:
		b.w2(doc, x)
	case *model.FormW2G:
		b.w2g(doc, x)
	case *model.Form1099INT:
		b.interest(doc, &x.Boxes1099INT, "")
	case *model.Form1099DIV:
		b.dividends(doc, &x.Boxes1099DIV, "")
	case *model.Form1099OID:
		b.oid(doc, &x.Boxes1099OID, "")
	case *model.Form1099B:
		b.brokerSales(doc, &x.Boxes1099B, "")
	case *model.Form1099DA:
		b.digitalSales(doc, &x.Boxes1099DA, "")
	case *model.CompositeStatement:
		b.composite(doc, x)
	case *model.Form1099R:
		b.retirement(doc, &x.Boxes1099R, "")
	case *model.FormSSA1099:
		b.socialSecurity(doc, x)
	case *model.Form1099G:
		b.government(doc, x)
	case *model.Form1099NEC:
		b.nonemployee(doc, x)
	case *model.Form1099MISC:
		b.miscellaneous(doc, &x.Boxes1099MISC, "", x.ReportAs, x.BusinessID)
	case *model.Form1099K:
		b.paymentCards(doc, x)
	case *model.Form1098:
		b.mortgage(doc, x)
	case *model.Form1098E:
		b.studentLoan(doc, x)
	case *model.Form1098T:
		b.tuition(doc, x)
	case *model.Form1098VLI:
		b.carLoanStatement(doc, x)
	case *model.Form1099SA:
		b.hsaDistribution(doc, x)
	case *model.Form5498SA:
		b.hsaReport(doc, x)
	case *model.FormNotCovered:
		b.notCovered(doc, x)
	}
	return nil
}

// formShort is the form's short name: "W-2", "1099-INT", "brokerage statement".
func formShort(doc *docRef) string {
	switch doc.Kind {
	case model.KindComposite:
		return "brokerage statement"
	case model.KindNotCovered:
		if x, ok := doc.body.(*model.FormNotCovered); ok && x.FormName != "" {
			return x.FormName
		}
		return "form"
	}
	return strings.TrimPrefix(doc.form, "Form ")
}

// title names a document in a sentence: "Harold's W-2", "the 1099-INT from Coastal Credit Union".
func (b *builder) docTitle(doc *docRef) string {
	switch doc.Kind {
	case model.KindW2, model.KindSSA1099:
		return b.possessive(doc.Owner) + " " + formShort(doc)
	}
	if doc.issuer != "" {
		return "the " + formShort(doc) + " from " + doc.issuer
	}
	return b.possessive(doc.Owner) + " " + formShort(doc)
}

// estimated lists an estimate (finding D01).
func (b *builder) estimated(doc *docRef) {
	method := ""
	if doc.base != nil && doc.base.Estimate != nil {
		method = doc.base.Estimate.Method
	}
	words := map[string]string{
		"payStub": "projected from a pay stub", "lastYear": "from last year's form", "rough": "from rough numbers",
		"statement": "projected from a year-to-date statement", "typed": "typed by you",
	}[method]
	b.res.Status.Estimates = append(b.res.Status.Estimates, StatusItem{
		ID: fmt.Sprintf("estimate:doc:%d", doc.ID), DocumentID: doc.ID, Code: "D01", Kind: doc.Kind, Person: doc.Owner,
		Title: capFirst(b.docTitle(doc)) + " is an estimate", Cents: mainAmount(doc), Assumption: words,
	})
}

// expected lists an expected document (finding D02), with last year's amount
// when last year's matching document is in the file.
func (b *builder) expected(doc *docRef) {
	item := StatusItem{
		ID: fmt.Sprintf("expected:doc:%d", doc.ID), DocumentID: doc.ID, Code: "D02", Kind: doc.Kind, Person: doc.Owner,
		Title: "Waiting for " + b.docTitle(doc) + ".",
	}
	if k := kindInfo(b.cat, doc.Kind); k != nil {
		item.Arrives = k.Arrives
	}
	if last := b.lastYearDoc(doc); last != nil {
		item.LastYearDoc = last.ID
		item.LastYearCents = mainAmount(last)
	}
	b.res.Status.Expected = append(b.res.Status.Expected, item)
}

// mainAmount is the amount a document is known by ("Use last year's $118").
func mainAmount(doc *docRef) int64 {
	var c model.Cents
	switch x := doc.body.(type) {
	case *model.FormW2:
		c = x.Wages
	case *model.FormW2G:
		c = x.Winnings
	case *model.Form1099INT:
		c = x.Interest + x.TreasuryInterest
	case *model.Form1099DIV:
		c = x.OrdinaryDividends
	case *model.Form1099OID:
		c = x.OID + x.OtherInterest + x.TreasuryOID
	case *model.Form1099B:
		for _, s := range x.Sales {
			c += s.Proceeds
		}
	case *model.Form1099DA:
		for _, s := range x.Sales {
			c += s.Proceeds
		}
	case *model.CompositeStatement:
		if x.INT != nil {
			c += x.INT.Interest + x.INT.TreasuryInterest
		}
		if x.DIV != nil {
			c += x.DIV.OrdinaryDividends
		}
		if x.OID != nil {
			c += x.OID.OID + x.OID.OtherInterest + x.OID.TreasuryOID
		}
		if x.R != nil {
			c += x.R.Gross
		}
		if x.MISC != nil {
			c += x.MISC.OtherIncome + x.MISC.Rents + x.MISC.Royalties
		}
	case *model.Form1099R:
		c = x.Gross
	case *model.FormSSA1099:
		c = x.NetBenefits
		if c == 0 {
			c = x.BenefitsPaid - x.BenefitsRepaid
		}
	case *model.Form1099G:
		c = x.Unemployment + x.StateRefund
	case *model.Form1099NEC:
		c = x.Compensation
	case *model.Form1099MISC:
		c = x.OtherIncome + x.Rents + x.Royalties
	case *model.Form1099K:
		c = x.Gross
	case *model.Form1098:
		c = x.Interest
	case *model.Form1098E:
		c = x.Interest
	case *model.Form1098T:
		c = x.Payments
	case *model.Form1098VLI:
		c = x.Interest
	case *model.Form1099SA:
		c = x.Gross
	case *model.Form5498SA:
		c = x.Contributions
	}
	return int64(c)
}

// lastYearDoc finds last year's document that matches one of this year: same
// kind and owner, and the same issuer (by identification number when both
// have one, else by name).
func (b *builder) lastYearDoc(doc *docRef) *docRef {
	if b.d.Prior == nil {
		return nil
	}
	tin := issuerTIN(doc)
	name := strings.ToLower(strings.TrimSpace(doc.issuer))
	var byName *docRef
	for i := range b.d.Prior.Documents {
		p, err := normalize(b.d.Prior.Documents[i])
		if err != nil || p.Kind != doc.Kind || p.Owner != doc.Owner {
			continue
		}
		if t := issuerTIN(p); tin != "" && t != "" {
			if t == tin {
				return p
			}
			continue
		}
		if name != "" && strings.ToLower(strings.TrimSpace(p.issuer)) == name && byName == nil {
			byName = p
		}
	}
	return byName
}

func issuerTIN(doc *docRef) string {
	switch x := doc.body.(type) {
	case *model.FormW2:
		return model.Digits(x.IssuerTIN)
	case *model.FormSSA1099:
		return "ssa"
	}
	switch x := doc.body.(type) {
	case *model.Form1099INT:
		return model.Digits(x.IssuerTIN)
	case *model.Form1099DIV:
		return model.Digits(x.IssuerTIN)
	case *model.Form1099B:
		return model.Digits(x.IssuerTIN)
	case *model.CompositeStatement:
		return model.Digits(x.IssuerTIN)
	case *model.Form1099R:
		return model.Digits(x.IssuerTIN)
	case *model.Form1099NEC:
		return model.Digits(x.IssuerTIN)
	case *model.Form1099MISC:
		return model.Digits(x.IssuerTIN)
	case *model.Form1099G:
		return model.Digits(x.IssuerTIN)
	case *model.Form1098:
		return model.Digits(x.IssuerTIN)
	case *model.Form1098E:
		return model.Digits(x.IssuerTIN)
	case *model.Form1098T:
		return model.Digits(x.IssuerTIN)
	case *model.Form1099SA:
		return model.Digits(x.IssuerTIN)
	case *model.Form5498SA:
		return model.Digits(x.IssuerTIN)
	case *model.Form1099K:
		return model.Digits(x.IssuerTIN)
	case *model.Form1099DA:
		return model.Digits(x.IssuerTIN)
	case *model.Form1099OID:
		return model.Digits(x.IssuerTIN)
	case *model.FormW2G:
		return model.Digits(x.IssuerTIN)
	case *model.Form1098VLI:
		return model.Digits(x.IssuerTIN)
	}
	return ""
}

// matchLastYear links each document to last year's matching one.
func (b *builder) matchLastYear() {
	if b.d.Prior == nil {
		return
	}
	for _, doc := range b.docs {
		if last := b.lastYearDoc(doc); last != nil {
			b.res.Matches[doc.ID] = last.ID
		}
	}
}

// notCovered marks a form this version doesn't cover (finding D13): the
// return is not complete.
func (b *builder) notCovered(doc *docRef, x *model.FormNotCovered) {
	name := map[string]string{
		"1099s": "Form 1099-S (sale of a home or land)", "1099c": "Form 1099-C (cancelled debt)",
		"1099q": "Form 1099-Q (education savings plan payout)", "k1": "Schedule K-1",
		"1095a": "Form 1095-A (Marketplace health insurance)", "rrb1099": "Form RRB-1099 (railroad retirement)",
	}[x.Form]
	if name == "" {
		name = x.FormName
		if name == "" {
			name = "This form"
		}
	}
	from := ""
	if x.IssuerName != "" {
		from = " from " + x.IssuerName
	}
	b.issue("D13", fmt.Sprintf("issue:doc:%d:notCovered", doc.ID), doc.Owner, doc.ID, "form", "",
		fmt.Sprintf("%s%s isn't covered in this version. This return leaves it out, so it isn't complete. You can still plan, but don't file from this copy.", name, from), nil)
}

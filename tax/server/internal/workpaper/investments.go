package workpaper

import (
	"fmt"
	"sort"
	"strings"
	"time"

	"seriextax/internal/calc"
	"seriextax/internal/model"
)

// docSum is one calculator amount made of several boxes of a document. A
// single box keeps its own Src; several make a sum Src that lists them.
func (b *builder) docSum(doc *docRef, field, label string, parts ...calc.Amount) calc.Amount {
	var total int64
	var srcs []string
	for _, p := range parts {
		if p.Cents == 0 {
			continue
		}
		total += p.Cents
		srcs = append(srcs, p.Src)
	}
	switch len(srcs) {
	case 0:
		return calc.Amount{}
	case 1:
		return calc.Amount{Cents: total, Src: srcs[0]}
	}
	src := docSrc(doc.ID, field)
	first := b.res.Sources[srcs[0]]
	b.res.Sources[src] = Source{Src: src, DocumentID: doc.ID, Kind: "sum", Field: field, Label: label, Document: doc.Label,
		Form: doc.form, Issuer: doc.issuer, Owner: doc.Owner, Cents: total, Family: first.Family, Estimate: doc.estimate(),
		Parts: srcs, Note: fmt.Sprintf("Added from %d boxes.", len(srcs))}
	return calc.Amount{Cents: total, Src: src}
}

// interest maps Form 1099-INT boxes (alone, or the INT part of a brokerage
// statement when pre is "int.").
func (b *builder) interest(doc *docRef, x *model.Boxes1099INT, pre string) {
	w := b.docWho(doc)
	ci := calc.Interest{Payer: doc.issuer}
	ci.Interest = b.box(doc, pre+"box1", "1", x.Interest, to("f1040", "2b", FamilyInterest))
	ci.EarlyWithdrawalPenalty = b.box(doc, pre+"box2", "2", x.EarlyWithdrawal, to("f1040s1", "18", FamilyOther))
	ci.Treasury = b.box(doc, pre+"box3", "3", x.TreasuryInterest, to("f1040", "2b", FamilyInterest))
	ci.FedWithheld = b.box(doc, pre+"box4", "4", x.FederalWithheld, to("f1040", "25b", FamilyPaid))
	b.detail(doc, pre+"box5", "5", x.InvestmentExpenses, "Investment expenses can't be deducted.")
	ci.ForeignTax = b.box(doc, pre+"box6", "6", x.ForeignTax, via("f1040s3", "1", FamilyOther))
	ci.TaxExempt = b.box(doc, pre+"box8", "8", x.TaxExempt, to("f1040", "2a", FamilyInterest))
	ci.PrivateActivity = b.box(doc, pre+"box9", "9", x.PrivateActivityBond, to("f6251", "2g", FamilyOther))
	b.detail(doc, pre+"box10", "10", x.MarketDiscount,
		"Market discount is taxed when the bond is sold or matures, unless you chose to report it each year, which this version doesn't cover.")
	ci.BondPremium = b.box(doc, pre+"box11", "11", x.BondPremium, minus("f1040", "2b", FamilyInterest))
	ci.BondPremiumTreasury = b.box(doc, pre+"box12", "12", x.TreasuryBondPremium, minus("f1040", "2b", FamilyInterest))
	ci.BondPremiumTaxExempt = b.box(doc, pre+"box13", "13", x.TaxExemptBondPremium, minus("f1040", "2a", FamilyInterest))
	ci.Nominee = b.box(doc, pre+"nominee", "", x.Nominee, minus("f1040", "2b", FamilyInterest))
	ci.AccruedInterest = b.box(doc, pre+"accruedInterest", "", x.AccruedInterest, minus("f1040", "2b", FamilyInterest))
	// The calculator shows boxes 1 and 3 (and boxes 11 and 12) as one amount
	// under one source, so both carry the source of their sum.
	shareSrc(&ci.Interest, &ci.Treasury, b.docSum(doc, pre+"box1+box3", "Interest income and interest on U.S. savings bonds and Treasury obligations", ci.Interest, ci.Treasury))
	shareSrc(&ci.BondPremium, &ci.BondPremiumTreasury, b.docSum(doc, pre+"box11+box12", "Bond premium", ci.BondPremium, ci.BondPremiumTreasury))
	b.stateTaxes(doc, pre, x.States, "17", w)
	b.l.interest = append(b.l.interest, tagged[calc.Interest]{w: w, v: ci})
}

// shareSrc gives two amounts the source of their sum when both have one.
func shareSrc(a, c *calc.Amount, sum calc.Amount) {
	if a.Cents != 0 && c.Cents != 0 {
		a.Src, c.Src = sum.Src, sum.Src
	}
}

// stateTaxes maps the state income tax withheld on a 1099 (Schedule A line 5a).
func (b *builder) stateTaxes(doc *docRef, pre string, states []model.StateTax, boxNo string, w who) {
	for i, s := range states {
		b.l.add("itemized.stateLocalIncomeTax", w, b.box(doc, fmt.Sprintf("%sstates.%d.tax", pre, i), boxNo, s.Tax, to("f1040sa", "5a", FamilyOther)))
	}
}

// dividends maps Form 1099-DIV boxes.
func (b *builder) dividends(doc *docRef, x *model.Boxes1099DIV, pre string) {
	w := b.docWho(doc)
	cd := calc.Dividends{Payer: doc.issuer}
	cd.Ordinary = b.box(doc, pre+"box1a", "1a", x.OrdinaryDividends, to("f1040", "3b", FamilyDividends))
	cd.Nominee = b.box(doc, pre+"nominee", "", x.Nominee, minus("f1040", "3b", FamilyDividends))
	cd.Qualified = b.box(doc, pre+"box1b", "1b", x.QualifiedDividends, to("f1040", "3a", FamilyDividends))
	cd.CapitalGain = b.box(doc, pre+"box2a", "2a", x.CapitalGainDist, to("f1040sd", "13", FamilySales))
	cd.Unrecaptured1250 = b.box(doc, pre+"box2b", "2b", x.Unrecaptured1250, via("f1040sd", "19", FamilySales))
	cd.Section1202 = b.box(doc, pre+"box2c", "2c", x.Section1202, via("f1040sd", "18", FamilySales))
	cd.Collectibles = b.box(doc, pre+"box2d", "2d", x.Collectibles, via("f1040sd", "18", FamilySales))
	b.detail(doc, pre+"box2e", "2e", x.Section897Ordinary, "Section 897 amounts matter only for owners who aren't U.S. persons.")
	b.detail(doc, pre+"box2f", "2f", x.Section897Gain, "Section 897 amounts matter only for owners who aren't U.S. persons.")
	cd.Nondividend = b.box(doc, pre+"box3", "3", x.Nondividend, nowhere("Not taxed: it lowers what the shares cost you."))
	cd.FedWithheld = b.box(doc, pre+"box4", "4", x.FederalWithheld, to("f1040", "25b", FamilyPaid))
	cd.Section199A = b.box(doc, pre+"box5", "5", x.Section199A, via("f8995", "6", FamilyOther))
	b.detail(doc, pre+"box6", "6", x.InvestmentExpenses, "Investment expenses can't be deducted.")
	cd.ForeignTax = b.box(doc, pre+"box7", "7", x.ForeignTax, via("f1040s3", "1", FamilyOther))
	for _, l := range []struct {
		field, box string
		c          model.Cents
	}{{"box9", "9", x.CashLiquidation}, {"box10", "10", x.NoncashLiquidation}} {
		if l.c == 0 {
			continue
		}
		b.detail(doc, pre+l.field, l.box, l.c, "Liquidation distributions aren't covered in this version.")
		b.issue("D13", fmt.Sprintf("issue:doc:%d:%sliquidation", doc.ID, pre), doc.Owner, doc.ID, pre+l.field, "",
			fmt.Sprintf("Liquidation distributions aren't covered in this version. The 1099-DIV from %s shows one in box %s. This return leaves it out, so it isn't complete. You can still plan, but don't file from this copy.", doc.issuer, l.box), nil)
	}
	cd.ExemptInterest = b.box(doc, pre+"box12", "12", x.ExemptInterestDivs, to("f1040", "2a", FamilyInterest))
	cd.PrivateActivity = b.box(doc, pre+"box13", "13", x.PrivateActivityBondDiv, to("f6251", "2g", FamilyOther))
	b.stateTaxes(doc, pre, x.States, "16", w)
	b.l.dividends = append(b.l.dividends, tagged[calc.Dividends]{w: w, v: cd})
}

// oid maps Form 1099-OID: original issue discount and other periodic interest
// are taxable interest; Treasury discount too; tax-exempt discount is line 2a.
func (b *builder) oid(doc *docRef, x *model.Boxes1099OID, pre string) {
	w := b.docWho(doc)
	ci := calc.Interest{Payer: doc.issuer}
	b1 := b.box(doc, pre+"box1", "1", x.OID, to("f1040", "2b", FamilyInterest))
	b2 := b.box(doc, pre+"box2", "2", x.OtherInterest, to("f1040", "2b", FamilyInterest))
	ci.Interest = b.docSum(doc, pre+"box1+box2", "Original issue discount and other periodic interest", b1, b2)
	ci.EarlyWithdrawalPenalty = b.box(doc, pre+"box3", "3", x.EarlyWithdrawal, to("f1040s1", "18", FamilyOther))
	ci.FedWithheld = b.box(doc, pre+"box4", "4", x.FederalWithheld, to("f1040", "25b", FamilyPaid))
	b.detail(doc, pre+"box5", "5", x.MarketDiscount,
		"Market discount is taxed when the bond is sold or matures, unless you chose to report it each year, which this version doesn't cover.")
	b6 := b.box(doc, pre+"box6", "6", x.AcquisitionPremium, minus("f1040", "2b", FamilyInterest))
	ci.Treasury = b.box(doc, pre+"box8", "8", x.TreasuryOID, to("f1040", "2b", FamilyInterest))
	b.detail(doc, pre+"box9", "9", x.InvestmentExpenses, "Investment expenses can't be deducted.")
	b10 := b.box(doc, pre+"box10", "10", x.BondPremium, minus("f1040", "2b", FamilyInterest))
	ci.BondPremium = b.docSum(doc, pre+"box6+box10", "Acquisition premium and bond premium", b6, b10)
	ci.TaxExempt = b.box(doc, pre+"box11", "11", x.TaxExemptOID, to("f1040", "2a", FamilyInterest))
	if ci.Interest.Cents != 0 && ci.Treasury.Cents != 0 {
		all := b.docSum(doc, pre+"box1+box2+box8", "Original issue discount, other periodic interest and Treasury discount", b1, b2, ci.Treasury)
		ci.Interest.Src, ci.Treasury.Src = all.Src, all.Src
	}
	b.stateTaxes(doc, pre, x.States, "14", w)
	b.l.interest = append(b.l.interest, tagged[calc.Interest]{w: w, v: ci})
}

// saleDate turns a household-file date into the Form 8949 form: MM/DD/YYYY,
// VARIOUS or INHERITED.
func saleDate(s string) string {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "":
		return ""
	case "various":
		return "VARIOUS"
	case "inherited":
		return "INHERITED"
	}
	t, err := time.Parse(time.DateOnly, s)
	if err != nil {
		return strings.ToUpper(s)
	}
	return t.Format("01/02/2006")
}

// longTerm decides a sale's holding period: the Form 8949 box when given, the
// broker's term, then the dates (more than one year; an inherited asset is
// always long term). known is false when nothing tells it.
func longTerm(box, term, acquired, sold string) (long, known bool) {
	switch strings.ToUpper(box) {
	case "D", "E", "F", "J", "K", "L":
		return true, true
	case "A", "B", "C", "G", "H", "I":
		return false, true
	}
	switch term {
	case "long":
		return true, true
	case "short":
		return false, true
	}
	if strings.EqualFold(acquired, "inherited") {
		return true, true
	}
	a, err1 := time.Parse(time.DateOnly, acquired)
	s, err2 := time.Parse(time.DateOnly, sold)
	if err1 != nil || err2 != nil {
		return false, false
	}
	return s.After(a.AddDate(1, 0, 0)), true
}

// adjust combines the Form 8949 adjustment codes and amounts of a sale: the
// broker's wash sale loss (code W, added back) and accrued market discount
// (code D, taken out of the gain because it is interest), and the person's own.
func adjust(wash, discount, own model.Cents, ownCodes string) (string, model.Cents) {
	set := map[rune]bool{}
	if wash != 0 {
		set['W'] = true
	}
	if discount != 0 {
		set['D'] = true
	}
	for _, r := range strings.ToUpper(ownCodes) {
		if r >= 'A' && r <= 'Z' {
			set[r] = true
		}
	}
	var codes []string
	for r := range set {
		codes = append(codes, string(r))
	}
	sort.Strings(codes)
	return strings.Join(codes, ""), wash - discount + own
}

// brokerSales maps the sales of a Form 1099-B.
func (b *builder) brokerSales(doc *docRef, x *model.Boxes1099B, pre string) {
	w := b.docWho(doc)
	var rows, noCost int
	var proceeds, basis, noCostProceeds model.Cents
	for i, s := range x.Sales {
		f := fmt.Sprintf("%ssales.%d.", pre, i)
		proceeds += s.Proceeds
		basis += s.CostBasis
		box := strings.ToUpper(strings.TrimSpace(s.Form8949Box))
		if !strings.Contains("ABCDEF", box) || len(box) != 1 {
			box = ""
		}
		long, known := longTerm(box, s.Term, s.DateAcquired, s.DateSold)
		desc := strings.TrimSpace(s.Description)
		if desc == "" {
			desc = fmt.Sprintf("Sales reported by %s", doc.issuer)
		}
		if s.Term == "ordinary" {
			b.ordinarySale(doc, f, desc, s.Proceeds, s.CostBasis, w)
			continue
		}
		rows++
		if !known {
			b.note(TopicOtherIncome, doc.Owner, fmt.Sprintf("The holding period of \"%s\" on the 1099-B from %s isn't known, so it is counted as short term. Enter the dates or the term.", desc, doc.issuer))
		}
		sale := calc.Sale{
			Description: desc, Acquired: saleDate(s.DateAcquired), Sold: saleDate(s.DateSold), LongTerm: long, Box: box,
			Form1099: "B", BasisReported: s.BasisReported && !s.Noncovered, Collectible: s.Collectibles,
		}
		if s.Summary && sale.Acquired == "" {
			sale.Acquired, sale.Sold = "VARIOUS", "VARIOUS"
		}
		sale.Proceeds = b.box(doc, f+"proceeds", "1d", s.Proceeds, to("f8949", "", FamilySales))
		sale.Basis = b.box(doc, f+"costBasis", "1e", s.CostBasis, minus("f8949", "", FamilySales))
		wash := b.box(doc, f+"washSaleLossDisallowed", "1g", s.WashSaleLossDisallowed, to("f8949", "", FamilySales))
		disc := b.box(doc, f+"accruedMarketDiscount", "1f", s.AccruedMarketDiscount, to("f1040", "2b", FamilyInterest))
		own := b.box(doc, f+"adjustment", "", s.Adjustment, to("f8949", "", FamilySales))
		code, amt := adjust(s.WashSaleLossDisallowed, s.AccruedMarketDiscount, s.Adjustment, s.AdjustmentCodes)
		if amt != 0 || code != "" {
			sale.AdjustmentCode = code
			src := b.docSum(doc, f+"adjustments", "Adjustments to gain or loss", wash, calc.Amount{Cents: -disc.Cents, Src: disc.Src}, own).Src
			sale.Adjustment = calc.Amount{Cents: int64(amt), Src: src}
		}
		if s.AccruedMarketDiscount != 0 {
			// Accrued market discount is interest (Form 8949 instructions, code D).
			b.l.interest = append(b.l.interest, tagged[calc.Interest]{w: w, v: calc.Interest{Payer: doc.issuer + " (accrued market discount)", Interest: disc}})
		}
		if s.LossNotAllowed && s.Proceeds < s.CostBasis {
			b.note(TopicOtherIncome, doc.Owner, fmt.Sprintf("Box 7 of the 1099-B from %s says a loss based on the amount in box 1d isn't allowed. Check the sale \"%s\" with its records.", doc.issuer, desc))
		}
		if s.QOF {
			b.l.qofDisposed = true
		}
		b.gainSrc(docSrc(doc.ID, f+"gain"), b.docSource(doc, f+"gain"), &sale)
		sale.FedWithheld = b.box(doc, f+"federalTaxWithheld", "4", s.FederalWithheld, to("f1040", "25b", FamilyPaid))
		if s.Proceeds > 0 && s.CostBasis == 0 && !s.BasisReported {
			noCost++
			noCostProceeds += s.Proceeds
		}
		b.l.sales = append(b.l.sales, tagged[calc.Sale]{w: w, v: sale})
	}
	b.saleChecks(doc, pre, "1099-B", rows, noCost, proceeds, basis, noCostProceeds, x.StatementProceeds, x.StatementCostBasis)
	for _, c := range []struct {
		field, box string
		v          model.Cents
	}{{"box8", "8", x.ClosedContracts}, {"box9", "9", x.OpenContractsPrior}, {"box10", "10", x.OpenContractsYear}, {"box11", "11", x.AggregateContracts}} {
		if c.v == 0 {
			continue
		}
		b.detail(doc, pre+c.field, c.box, c.v, "Section 1256 contracts go on Form 6781, which this version doesn't cover.")
		b.issue("D13", fmt.Sprintf("issue:doc:%d:%s1256", doc.ID, pre), doc.Owner, doc.ID, pre+c.field, "",
			fmt.Sprintf("Section 1256 contracts (Form 6781) aren't covered in this version. The 1099-B from %s shows them in boxes 8 to 11. This return leaves them out, so it isn't complete. You can still plan, but don't file from this copy.", doc.issuer), nil)
	}
	if x.Bartering != 0 {
		b.detail(doc, pre+"box13", "13", x.Bartering, "Bartering income isn't covered in this version.")
		b.issue("D13", fmt.Sprintf("issue:doc:%d:%sbartering", doc.ID, pre), doc.Owner, doc.ID, pre+"box13", "",
			fmt.Sprintf("Bartering income isn't covered in this version. The 1099-B from %s shows it in box 13. This return leaves it out, so it isn't complete. You can still plan, but don't file from this copy.", doc.issuer), nil)
	}
	b.stateTaxes(doc, pre, x.States, "16", w)
}

// ordinarySale maps a sale whose gain or loss the broker marks ordinary (box 2):
// it is other income, not a capital gain.
func (b *builder) ordinarySale(doc *docRef, f, desc string, proceeds, basis model.Cents, w who) {
	p := b.box(doc, f+"proceeds", "1d", proceeds, to("f1040s1", "8z", FamilyOther))
	c := b.box(doc, f+"costBasis", "1e", basis, minus("f1040s1", "8z", FamilyOther))
	gain := b.docSum(doc, f+"gain", "Ordinary gain or loss", p, calc.Amount{Cents: -c.Cents, Src: c.Src})
	if gain.Cents == 0 {
		return
	}
	b.l.line8 = append(b.l.line8, tagged[calc.LineAmount]{w: w, v: calc.LineAmount{Line: "8z", Amount: gain, Type: "Ordinary gain or loss, " + desc}})
}

// saleChecks reports sales without a reported cost (finding D07) and sale
// lines that don't add up to the statement totals (finding D08).
func (b *builder) saleChecks(doc *docRef, pre, form string, rows, noCost int, proceeds, basis, noCostProceeds, stmtProceeds, stmtBasis model.Cents) {
	if noCost > 0 {
		sales := "sales have"
		if noCost == 1 {
			sales = "sale has"
		}
		b.issue("D07", fmt.Sprintf("issue:doc:%d:%snoCost", doc.ID, pre), doc.Owner, doc.ID, pre+"sales", "",
			fmt.Sprintf("%d %s no cost, so the full %s counts as gain.", noCost, sales, money(int64(noCostProceeds))),
			map[string]int64{"sales": int64(noCost), "proceeds": int64(noCostProceeds)})
	}
	if rows == 0 {
		return
	}
	if stmtProceeds != 0 && stmtProceeds != proceeds {
		diff := int64(stmtProceeds - proceeds)
		dir := "short of"
		if diff < 0 {
			dir, diff = "over", -diff
		}
		b.issue("D08", fmt.Sprintf("issue:doc:%d:%stotals", doc.ID, pre), doc.Owner, doc.ID, pre+"statementProceeds", "",
			fmt.Sprintf("Your sales are %s %s the statement total of %s.", centsMoney(diff), dir, centsMoney(int64(stmtProceeds))),
			map[string]int64{"lines": int64(proceeds), "statement": int64(stmtProceeds)})
	}
	if stmtBasis != 0 && stmtBasis != basis {
		diff := int64(stmtBasis - basis)
		dir := "short of"
		if diff < 0 {
			dir, diff = "over", -diff
		}
		b.issue("D08", fmt.Sprintf("issue:doc:%d:%stotalsCost", doc.ID, pre), doc.Owner, doc.ID, pre+"statementCostBasis", "",
			fmt.Sprintf("The costs of your sales are %s %s the statement total of %s.", centsMoney(diff), dir, centsMoney(int64(stmtBasis))),
			map[string]int64{"lines": int64(basis), "statement": int64(stmtBasis)})
	}
}

// centsMoney writes an amount with cents: "$1,200.00".
func centsMoney(c int64) string {
	neg := c < 0
	if neg {
		c = -c
	}
	s := money(c/100*100) + fmt.Sprintf(".%02d", c%100)
	if neg {
		return "−" + s
	}
	return s
}

// digitalSales maps the sales of a Form 1099-DA (Form 8949 boxes G to L).
func (b *builder) digitalSales(doc *docRef, x *model.Boxes1099DA, pre string) {
	w := b.docWho(doc)
	var rows, noCost int
	var proceeds, basis, noCostProceeds model.Cents
	for i, s := range x.Sales {
		f := fmt.Sprintf("%ssales.%d.", pre, i)
		proceeds += s.Proceeds
		basis += s.CostBasis
		box := strings.ToUpper(strings.TrimSpace(s.Form8949Box))
		if !strings.Contains("GHIJKL", box) || len(box) != 1 {
			box = ""
		}
		long, known := longTerm(box, s.Term, s.DateAcquired, s.DateSold)
		desc := strings.TrimSpace(strings.TrimSpace(s.Units + " " + s.AssetName))
		if desc == "" {
			desc = strings.TrimSpace(s.AssetCode)
		}
		if desc == "" {
			desc = fmt.Sprintf("Digital assets sold through %s", doc.issuer)
		}
		if s.Term == "ordinary" {
			b.ordinarySale(doc, f, desc, s.Proceeds, s.CostBasis, w)
			continue
		}
		rows++
		if !known {
			b.note(TopicOtherIncome, doc.Owner, fmt.Sprintf("The holding period of \"%s\" on the 1099-DA from %s isn't known, so it is counted as short term. Enter the dates or the term.", desc, doc.issuer))
		}
		sale := calc.Sale{
			Description: desc, Acquired: saleDate(s.DateAcquired), Sold: saleDate(s.DateSold), LongTerm: long, Box: box,
			Form1099: "DA", BasisReported: s.BasisReported && !s.Noncovered,
		}
		if s.Summary && sale.Acquired == "" {
			sale.Acquired, sale.Sold = "VARIOUS", "VARIOUS"
		}
		sale.Proceeds = b.box(doc, f+"proceeds", "1f", s.Proceeds, to("f8949", "", FamilySales))
		sale.Basis = b.box(doc, f+"costBasis", "1g", s.CostBasis, minus("f8949", "", FamilySales))
		wash := b.box(doc, f+"washSaleLossDisallowed", "1i", s.WashSaleLossDisallowed, to("f8949", "", FamilySales))
		disc := b.box(doc, f+"accruedMarketDiscount", "1h", s.AccruedMarketDiscount, to("f1040", "2b", FamilyInterest))
		own := b.box(doc, f+"adjustment", "", s.Adjustment, to("f8949", "", FamilySales))
		code, amt := adjust(s.WashSaleLossDisallowed, s.AccruedMarketDiscount, s.Adjustment, s.AdjustmentCodes)
		if amt != 0 || code != "" {
			sale.AdjustmentCode = code
			src := b.docSum(doc, f+"adjustments", "Adjustments to gain or loss", wash, calc.Amount{Cents: -disc.Cents, Src: disc.Src}, own).Src
			sale.Adjustment = calc.Amount{Cents: int64(amt), Src: src}
		}
		if s.AccruedMarketDiscount != 0 {
			b.l.interest = append(b.l.interest, tagged[calc.Interest]{w: w, v: calc.Interest{Payer: doc.issuer + " (accrued market discount)", Interest: disc}})
		}
		if s.QOF {
			b.l.qofDisposed = true
		}
		b.gainSrc(docSrc(doc.ID, f+"gain"), b.docSource(doc, f+"gain"), &sale)
		sale.FedWithheld = b.box(doc, f+"federalTaxWithheld", "4", s.FederalWithheld, to("f1040", "25b", FamilyPaid))
		b.detail(doc, f+"nftFirstSales", "11c", s.NFTFirstSales, "Part of the proceeds above: first sales of NFTs, for the broker's records.")
		if s.Proceeds > 0 && s.CostBasis == 0 && !s.BasisReported {
			noCost++
			noCostProceeds += s.Proceeds
		}
		b.l.sales = append(b.l.sales, tagged[calc.Sale]{w: w, v: sale})
	}
	b.saleChecks(doc, pre, "1099-DA", rows, noCost, proceeds, basis, noCostProceeds, x.StatementProceeds, x.StatementCostBasis)
	b.stateTaxes(doc, pre, x.States, "16", w)
}

// composite maps a brokerage statement part by part.
func (b *builder) composite(doc *docRef, x *model.CompositeStatement) {
	if x.INT != nil {
		b.interest(doc, x.INT, "int.")
	}
	if x.DIV != nil {
		b.dividends(doc, x.DIV, "div.")
	}
	if x.OID != nil {
		b.oid(doc, x.OID, "oid.")
	}
	if x.B != nil {
		b.brokerSales(doc, x.B, "b.")
	}
	if x.DA != nil {
		b.digitalSales(doc, x.DA, "da.")
	}
	if x.R != nil {
		// A retirement payout belongs to one person, named in the part.
		rd := *doc
		switch {
		case x.R.Person == model.PersonSpouse || x.R.Person == model.PersonTaxpayer:
			rd.Owner = x.R.Person
		case rd.Owner == model.OwnerJoint:
			rd.Owner = model.PersonTaxpayer
		}
		b.retirement(&rd, &x.R.Boxes1099R, "r.")
	}
	if x.MISC != nil {
		b.miscellaneous(doc, x.MISC, "misc.", "", "")
	}
}

// box8949Of is the Form 8949 box of a sale, derived the way the calculator
// derives it when the sale doesn't name one.
func box8949Of(s *calc.Sale) string {
	if s.Box != "" {
		return strings.ToUpper(s.Box)
	}
	short, long := "C", "F"
	switch strings.ToUpper(s.Form1099) {
	case "B":
		short, long = "B", "E"
		if s.BasisReported {
			short, long = "A", "D"
		}
	case "DA":
		short, long = "H", "K"
		if s.BasisReported {
			short, long = "G", "J"
		}
	}
	if s.LongTerm {
		return long
	}
	return short
}

// gainSrc: a sale with no adjustments in box A, D, G or J goes straight to
// Schedule D line 1a or 8a, where the calculator shows its gain under the
// proceeds' source; the proceeds and the cost then share the source of that
// gain, so both boxes trace to the line.
func (b *builder) gainSrc(src string, base Source, sale *calc.Sale) {
	if sale.Adjustment.Cents != 0 || sale.AdjustmentCode != "" || !strings.Contains("AGDJ", box8949Of(sale)) {
		return
	}
	if sale.Proceeds.Src == "" || sale.Basis.Src == "" {
		return
	}
	base.Src, base.Kind, base.Cents = src, "sum", sale.Proceeds.Cents-sale.Basis.Cents
	base.Parts = []string{sale.Proceeds.Src, sale.Basis.Src}
	base.Label = "Gain or loss, " + sale.Description
	base.Family = FamilySales
	base.Note = "Proceeds less cost."
	b.res.Sources[src] = base
	sale.Proceeds.Src, sale.Basis.Src = src, src
}

// docSource is the common part of a document's sources.
func (b *builder) docSource(doc *docRef, field string) Source {
	return Source{DocumentID: doc.ID, Kind: doc.Kind, Field: field, Document: doc.Label, Form: doc.form, Issuer: doc.issuer,
		Owner: doc.Owner, Family: FamilySales, Estimate: doc.estimate()}
}

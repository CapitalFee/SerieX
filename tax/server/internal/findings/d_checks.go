package findings

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"seriextax/internal/calc"
	"seriextax/internal/engine"
	"seriextax/internal/model"
	"seriextax/internal/workpaper"
)

// The D group's findings about boxes and the amounts they lead to (D03,
// D06 to D12, D14 to D17); d_documents.go registers the group.

// ---------------------------------------------------------------------------
// D03 (fix): a box rule is broken ("Box 1b (qualified dividends) can't be more
// than box 1a. Please check the paper form.").

func d03BoxRules(c *Context) {
	for _, d := range c.Docs() {
		if !d.Counts() {
			continue
		}
		switch x := d.Body.(type) {
		case *model.FormW2:
			w2Rules(c, d, x)
		case *model.Form1099DIV:
			divRules(c, d, &x.Boxes1099DIV, "")
		case *model.Form1099INT:
			intRules(c, d, &x.Boxes1099INT, "")
		case *model.Form1099R:
			rRules(c, d, &x.Boxes1099R, "")
		case *model.Form1099B:
			saleDateRules(c, d, x.Sales, "", "1b", "1c")
		case *model.Form1099DA:
			digitalDateRules(c, d, x.Sales, "")
		case *model.CompositeStatement:
			if x.DIV != nil {
				divRules(c, d, x.DIV, "div.")
			}
			if x.INT != nil {
				intRules(c, d, x.INT, "int.")
			}
			if x.R != nil {
				rRules(c, d, &x.R.Boxes1099R, "r.")
			}
			if x.B != nil {
				saleDateRules(c, d, x.B.Sales, "b.", "1b", "1c")
			}
			if x.DA != nil {
				digitalDateRules(c, d, x.DA.Sales, "da.")
			}
		case *model.FormW2G:
			brokenIf(c, d, "box4", x.FederalWithheld > x.Winnings, "Box 4 (federal income tax withheld) can't be more than box 1.")
		case *model.Form1099SA:
			brokenIf(c, d, "box2", x.ExcessEarnings > x.Gross, "Box 2 (earnings on excess contributions) can't be more than box 1.")
		case *model.Form1099NEC:
			b1 := "box 1"
			if c.Year >= 2026 {
				b1 = "box 1a"
			}
			brokenIf(c, d, "box1b", x.CashTips > x.Compensation, "Box 1b (cash tips) can't be more than "+b1+".")
			brokenIf(c, d, "box1d", x.Overtime > x.Compensation, "Box 1d (overtime compensation) can't be more than "+b1+".")
		case *model.Form1099K:
			brokenIf(c, d, "box1b", x.CardNotPresent > x.Gross, "Box 1b (card not present transactions) can't be more than box 1a.")
			brokenIf(c, d, "box1c", x.CashTips > x.Gross, "Box 1c (cash tips) can't be more than box 1a.")
			months := []model.Cents{x.January, x.February, x.March, x.April, x.May, x.June, x.July, x.August, x.September, x.October, x.November, x.December}
			var sum model.Cents
			any := false
			for _, m := range months {
				sum += m
				any = any || m != 0
			}
			brokenIf(c, d, "box5a", any && sum != x.Gross, "Boxes 5a to 5l (each month) must add up to box 1a.")
		case *model.FormSSA1099:
			brokenIf(c, d, "box5", (x.BenefitsPaid != 0 || x.BenefitsRepaid != 0) && x.NetBenefits != x.BenefitsPaid-x.BenefitsRepaid,
				"Box 5 (net benefits) must be box 3 less box 4.")
		}
	}
}

// brokenIf adds a D03 finding for a box when its rule is broken.
func brokenIf(c *Context, d *Doc, field string, broken bool, words string) {
	if !broken {
		return
	}
	check := "Please check the paper form."
	if d.Estimate() {
		check = "Please check the amounts."
	}
	c.Add(engine.Finding{
		ID: ID("D03", "doc", strconv.FormatInt(d.ID, 10), field), Code: "D03", Kind: Fix,
		Title: words, Why: check,
		Buttons: []engine.FindingButton{Open("Go to the box", DocTarget(d.ID, field))},
	})
}

func w2Rules(c *Context, d *Doc, x *model.FormW2) {
	t := c.Tables()
	if t == nil {
		return
	}
	base := int64(t.Payroll.SSWageBase.Value)
	rate := t.Payroll.SSRate.Value
	ssWages := int64(x.SocialSecurityWages + x.SocialSecurityTips)
	if ssWages > base {
		words := fmt.Sprintf("Box 3 (social security wages) can't be more than %s, the %d limit.", MoneyOf(base), c.Year)
		if x.SocialSecurityTips != 0 {
			words = fmt.Sprintf("Boxes 3 and 7 (social security wages and tips) can't add up to more than %s, the %d limit.", MoneyOf(base), c.Year)
		}
		brokenIf(c, d, "box3", true, words)
	}
	// box 4 is 6.2% of boxes 3 and 7 (a dollar is allowed for rounding)
	if limit := rate.Mul(min(ssWages, base)) + 100; int64(x.SocialSecurityTax) > limit {
		words := fmt.Sprintf("Box 4 (social security tax withheld) can't be more than %s of box 3.", Percent(rate.Float()))
		if x.SocialSecurityTips != 0 {
			words = fmt.Sprintf("Box 4 (social security tax withheld) can't be more than %s of boxes 3 and 7.", Percent(rate.Float()))
		}
		brokenIf(c, d, "box4", true, words)
	}
}

func divRules(c *Context, d *Doc, x *model.Boxes1099DIV, pre string) {
	brokenIf(c, d, pre+"box1b", x.QualifiedDividends > x.OrdinaryDividends, "Box 1b (qualified dividends) can't be more than box 1a.")
	brokenIf(c, d, pre+"box2b", x.Unrecaptured1250 > x.CapitalGainDist, "Box 2b (unrecaptured section 1250 gain) can't be more than box 2a.")
	brokenIf(c, d, pre+"box2c", x.Section1202 > x.CapitalGainDist, "Box 2c (section 1202 gain) can't be more than box 2a.")
	brokenIf(c, d, pre+"box2d", x.Collectibles > x.CapitalGainDist, "Box 2d (collectibles (28%) gain) can't be more than box 2a.")
	brokenIf(c, d, pre+"box2e", x.Section897Ordinary > x.OrdinaryDividends, "Box 2e (section 897 ordinary dividends) can't be more than box 1a.")
	brokenIf(c, d, pre+"box2f", x.Section897Gain > x.CapitalGainDist, "Box 2f (section 897 capital gain) can't be more than box 2a.")
	brokenIf(c, d, pre+"box5", x.Section199A > x.OrdinaryDividends, "Box 5 (section 199A dividends) can't be more than box 1a.")
	brokenIf(c, d, pre+"box13", x.PrivateActivityBondDiv > x.ExemptInterestDivs, "Box 13 (specified private activity bond interest dividends) can't be more than box 12.")
}

func intRules(c *Context, d *Doc, x *model.Boxes1099INT, pre string) {
	brokenIf(c, d, pre+"box9", x.PrivateActivityBond > x.TaxExempt, "Box 9 (specified private activity bond interest) can't be more than box 8.")
}

func rRules(c *Context, d *Doc, x *model.Boxes1099R, pre string) {
	brokenIf(c, d, pre+"box2a", x.Taxable > x.Gross, "Box 2a (taxable amount) can't be more than box 1.")
	brokenIf(c, d, pre+"box3", x.Taxable > 0 && x.CapitalGain > x.Taxable, "Box 3 (capital gain) can't be more than box 2a.")
	brokenIf(c, d, pre+"box4", x.FederalWithheld > x.Gross, "Box 4 (federal income tax withheld) can't be more than box 1.")
	brokenIf(c, d, pre+"box5", x.EmployeeContrib > x.Gross, "Box 5 (employee contributions) can't be more than box 1.")
}

// saleDateRules: a sale can't be sold before it was bought.
func saleDateRules(c *Context, d *Doc, sales []model.Sale, pre, boughtBox, soldBox string) {
	for i, s := range sales {
		dateOrder(c, d, fmt.Sprintf("%ssales.%d.dateSold", pre, i), i, s.DateAcquired, s.DateSold, boughtBox, soldBox)
	}
}

func digitalDateRules(c *Context, d *Doc, sales []model.DigitalSale, pre string) {
	for i, s := range sales {
		dateOrder(c, d, fmt.Sprintf("%ssales.%d.dateSold", pre, i), i, s.DateAcquired, s.DateSold, "1d", "1e")
	}
}

func dateOrder(c *Context, d *Doc, field string, row int, bought, sold, boughtBox, soldBox string) {
	b, err1 := time.Parse(time.DateOnly, bought)
	s, err2 := time.Parse(time.DateOnly, sold)
	if err1 != nil || err2 != nil {
		return
	}
	brokenIf(c, d, field, s.Before(b), fmt.Sprintf("In row %d, box %s (date sold) can't be before box %s (date acquired).", row+1, soldBox, boughtBox))
}

// ---------------------------------------------------------------------------
// D06 (check): a 1099-R's taxable amount is not determined. All of it counts
// until the household answers; the amount at stake is the tax on it. After a
// rollover or a gift straight to charity, the question is about the rest; a
// payout rolled over in full needs no answer. A pension's question is
// answered in box 2a.

func d06TaxableNotDetermined(c *Context) {
	for _, q := range c.Questions("D06") {
		d := c.Doc(q.DocumentID)
		if d == nil {
			continue
		}
		pre := partPrefix(d, "r.")
		gross := docSrc(d.ID, pre+"box1")
		counted := countedPayout(c.Input.Retirement, gross, q.Cents)
		if counted <= 0 {
			continue // nothing of it is counted, so the answer changes nothing
		}
		title := fmt.Sprintf("Is all of %s %s IRA payout taxable?", c.Possessive(q.Person), MoneyOf(q.Cents))
		if counted < q.Cents {
			title = fmt.Sprintf("Is all of the %s left of %s IRA payout taxable?", MoneyOf(counted), c.Possessive(q.Person))
		}
		if strings.HasPrefix(q.Title, "How much") {
			title = q.Title
		}
		assumption := strings.TrimSpace(q.Assumption)
		if assumption == "" {
			assumption = "We count all of it until you answer."
		}
		n := 2
		if c.reached70Half(q.Person) {
			n = 3 // a gift straight to a charity counts only from 70½
		}
		answer := Answer(fmt.Sprintf("Answer %d questions", n), DocTarget(d.ID, pre+"afterTaxMoney"))
		next := fmt.Sprintf("answer %d questions about %s IRA payout", n, c.Possessive(q.Person))
		if q.Field == "box2a" {
			answer = Open("Go to the box", DocTarget(d.ID, pre+"box2a")) // a pension: enter the taxable part
			next = fmt.Sprintf("enter the taxable part of %s pension from %s", c.Possessive(q.Person), d.Issuer)
		}
		if q.Field == "yearEndValue" {
			answer = Answer("Add the year-end value", TopicTarget(workpaper.TopicRetirement, "ira.people"))
			next = "add the December 31 value of all your traditional retirement accounts in Details"
		}
		c.Add(engine.Finding{
			ID: ID("D06", docID(d.ID)...), Code: "D06", Kind: Check, Title: title, Why: assumption, Next: next,
			Buttons: []engine.FindingButton{answer, MarkChecked()},
		}, Stake{
			Change: func(in *calc.Input) {
				for i := range in.Retirement {
					r := &in.Retirement[i]
					if r.Gross.Src != gross {
						continue
					}
					// the other answer at its most: none of it is taxed
					r.RolledOver = calc.Amount{Cents: r.Gross.Cents, Src: r.Gross.Src}
					r.QCD = calc.Amount{}
					for j := range in.OtherTaxForms.Payouts {
						if in.OtherTaxForms.Payouts[j].Index == i {
							in.OtherTaxForms.Payouts[j].ConvertedToRoth = calc.Amount{}
							in.OtherTaxForms.Payouts[j].HSAFunding = calc.Amount{}
						}
					}
				}
			},
			Words: func(f *engine.Finding, amount int64, _, _ *calc.Result) {
				if amount > 0 {
					f.Why = assumption + " Up to " + Money(amount) + " at stake."
				}
			},
		})
	}
}

// countedPayout is the part of a 1099-R payout (box 1 with the Src gross)
// the return counts until its taxable amount is settled, in cents: box 1 less
// what was rolled over or paid straight to a charity, and for a pension less
// a retired public safety officer's insurance premiums (at most $3,000).
func countedPayout(rs []calc.Retirement, gross string, box1 int64) int64 {
	for _, r := range rs {
		if r.Gross.Src == gross {
			return r.Gross.Cents - r.RolledOver.Cents - r.QCD.Cents - min(r.PSOExclusion.Cents, 300000)
		}
	}
	return box1
}

// reached70Half reports whether a person is 70½ or older by December 31.
func (c *Context) reached70Half(person string) bool {
	p := c.Person(person)
	if p == nil {
		return false
	}
	b, err := time.Parse(time.DateOnly, p.BirthDate)
	if err != nil {
		return false
	}
	return !b.AddDate(70, 6, 0).After(time.Date(c.Year, 12, 31, 0, 0, 0, 0, time.UTC))
}

// partPrefix is the field prefix of a brokerage statement's part ("r.",
// "b."), or "" for a form of its own.
func partPrefix(d *Doc, part string) string {
	if d.Kind == model.KindComposite {
		return part
	}
	return ""
}

func docSrc(id int64, field string) string { return "doc:" + strconv.FormatInt(id, 10) + ":" + field }

// ---------------------------------------------------------------------------
// D07 (check): sales without a reported cost count in full as gain.

func d07NoCost(c *Context) {
	for _, is := range c.Issues("D07") {
		d := c.Doc(is.DocumentID)
		if d == nil {
			continue
		}
		pre := strings.TrimSuffix(is.Field, "sales")
		n := int(is.Values["sales"])
		proceeds := is.Values["proceeds"]
		title := fmt.Sprintf("%s no cost, so the full %s counts as gain.", Plural(n, "sale has", "sales have"), MoneyOf(proceeds))
		rows := docSrc(d.ID, pre+"sales.")
		c.Add(engine.Finding{
			ID: ID("D07", "doc", strconv.FormatInt(d.ID, 10), strings.TrimSuffix(pre, ".")), Code: "D07", Kind: Check, Title: title,
			Buttons: []engine.FindingButton{Open("Add costs", DocTarget(d.ID, pre+"sales"))},
		}, Stake{
			Change: func(in *calc.Input) {
				for i := range in.Sales {
					s := &in.Sales[i]
					if strings.HasPrefix(s.Proceeds.Src, rows) && s.Proceeds.Cents > 0 && s.Basis.Cents == 0 && !s.BasisReported {
						s.Basis = calc.Amount{Cents: s.Proceeds.Cents}
					}
				}
			},
			Words: func(f *engine.Finding, amount int64, _, _ *calc.Result) {
				if amount > 0 {
					f.Why = "Up to " + Money(amount) + " at stake."
				}
			},
		})
	}
}

// ---------------------------------------------------------------------------
// D08 (check): the sales typed don't add up to the statement's totals.

func d08StatementTotals(c *Context) {
	for _, is := range c.Issues("D08") {
		d := c.Doc(is.DocumentID)
		if d == nil {
			continue
		}
		cost := strings.HasSuffix(is.Field, "statementCostBasis")
		pre := strings.TrimSuffix(strings.TrimSuffix(is.Field, "statementCostBasis"), "statementProceeds")
		lines, stmt := is.Values["lines"], is.Values["statement"]
		diff := stmt - lines
		dir := "short of"
		if diff < 0 {
			dir, diff = "over", -diff
		}
		title := fmt.Sprintf("Your sales are %s %s the statement total of %s.", MoneyCents(diff), dir, MoneyCents(stmt))
		what := "proceeds"
		if cost {
			title = fmt.Sprintf("The costs of your sales are %s %s the statement total of %s.", MoneyCents(diff), dir, MoneyCents(stmt))
			what = "cost"
		}
		c.Add(engine.Finding{
			ID: ID("D08", "doc", strconv.FormatInt(d.ID, 10), strings.TrimSuffix(pre, "."), what), Code: "D08", Kind: Check, Title: title,
			Buttons: []engine.FindingButton{Open("Open the sales", DocTarget(d.ID, pre+"sales"))},
		})
	}
}

// ---------------------------------------------------------------------------
// D09 (check): a W-2 with box 2 above box 1, or box 1 above box 5.

func d09UnusualW2(c *Context) {
	for _, d := range c.Docs() {
		x, ok := d.Body.(*model.FormW2)
		if !ok || !d.Counts() {
			continue
		}
		right := Decide(ButtonItsRight, "It's right", Checked, "It's right: the W-2 shows these amounts.")
		if x.FederalWithheld > x.Wages {
			c.Add(engine.Finding{
				ID: ID("D09", "doc", strconv.FormatInt(d.ID, 10), "box2"), Code: "D09", Kind: Check,
				Title: "Box 2 (tax withheld) is more than box 1 (wages).", Why: "That's unusual. Please check the W-2.",
				Buttons: []engine.FindingButton{Open("Go to the box", DocTarget(d.ID, "box2")), right},
			})
		}
		if x.MedicareWages > 0 && x.Wages > x.MedicareWages {
			c.Add(engine.Finding{
				ID: ID("D09", "doc", strconv.FormatInt(d.ID, 10), "box1"), Code: "D09", Kind: Check,
				Title: "Box 1 (wages) is more than box 5 (Medicare wages).", Why: "That's unusual. Please check the W-2.",
				Buttons: []engine.FindingButton{Open("Go to the box", DocTarget(d.ID, "box1")), right},
			})
		}
	}
}

// ---------------------------------------------------------------------------
// D10 (note): two or more employers withheld too much Social Security tax;
// the excess is a payment (Schedule 3 line 11).

func d10ExcessSocialSecurity(c *Context) {
	amount, ok := c.Line("f1040s3:11")
	if !ok || amount <= 0 {
		return
	}
	var who []string
	employers := 0
	t := c.Tables()
	for _, p := range []string{model.PersonTaxpayer, model.PersonSpouse} {
		if t == nil {
			break
		}
		n, excess := excessSS(c.Input.W2s, calc.Owner(p), t.Payroll.SSRate.Value.Mul(int64(t.Payroll.SSWageBase.Value)))
		if excess > 0 {
			who = append(who, p)
			employers = n
		}
	}
	by := "by more than one employer"
	switch {
	case len(who) == 1 && !c.Joint():
		by = "by " + Count(employers) + " employers"
	case len(who) == 1:
		by = "by " + c.Possessive(who[0]) + " " + Count(employers) + " employers"
	case len(who) == 2:
		by = "by " + c.Possessive(who[0]) + " and " + c.Possessive(who[1]) + " employers"
	}
	c.Add(engine.Finding{
		ID: ID("D10", "excessSocialSecurity"), Code: "D10", Kind: Note,
		Title:   "Too much Social Security tax was withheld " + by + ".",
		Why:     Money(amount) + " is added to your payments (Schedule 3 line 11).",
		Buttons: []engine.FindingButton{Explain("f1040s3:11")},
	})
}

// excessSS is one person's Social Security tax withheld by more than one
// employer over the year's most (each employer counted up to the most; W-2s
// with the same employer identification number are one employer), as
// Schedule 3 line 11 figures it. It returns the number of employers and the
// excess in cents.
func excessSS(w2s []calc.W2, owner calc.Owner, most int64) (int, int64) {
	byEmployer := map[string]int64{}
	var order []string
	for i, w := range w2s {
		o := w.Owner
		if o == "" {
			o = calc.Taxpayer
		}
		if o != owner || w.SSTax.Cents == 0 {
			continue
		}
		key := "w2:" + strconv.Itoa(i)
		if ein := model.Digits(w.EIN); len(ein) == 9 {
			key = "ein:" + ein
		}
		if _, ok := byEmployer[key]; !ok {
			order = append(order, key)
		}
		byEmployer[key] += w.SSTax.Cents
	}
	var capped int64
	for _, k := range order {
		capped += min(byEmployer[k], most)
	}
	if len(order) < 2 || capped <= most {
		return len(order), 0
	}
	return len(order), capped - most
}

// ---------------------------------------------------------------------------
// D11 (check): a state refund is taxable only when last year's return
// itemized and deducted state income tax.

func d11StateRefund(c *Context) {
	prior := c.Year - 1
	for _, q := range c.Questions("D11") {
		d := c.Doc(q.DocumentID)
		if d == nil {
			continue
		}
		title := fmt.Sprintf("Did you itemize on your %d return and deduct state income tax?", prior)
		why := "Your state refund is taxable only then."
		next := "answer a question about your state refund"
		if q.Field != "prior.itemized" {
			title = fmt.Sprintf("How much of the %s state refund is taxable?", MoneyOf(q.Cents))
			why = fmt.Sprintf("We count all of it until you add 4 numbers from your %d return.", prior)
			next = fmt.Sprintf("add 4 numbers from your %d return about your state refund", prior)
		}
		refund := q.Cents
		c.Add(engine.Finding{
			ID: ID("D11", docID(d.ID)...), Code: "D11", Kind: Check, Title: title, Why: why, Next: next,
			Buttons: []engine.FindingButton{Answer("Answer", TopicTarget(workpaper.TopicLastYear, q.Field))},
		}, Stake{Change: func(in *calc.Input) {
			in.Income.StateRefund.Cents = max(in.Income.StateRefund.Cents-refund, 0)
		}})
	}
}

// ---------------------------------------------------------------------------
// D12 (check): a 1099-R marked early (code 1, or S from a SIMPLE IRA in its
// first two years): the extra tax applies unless an exception fits. It shows
// only while the extra tax applies, with its amount from a second run.

func d12EarlyPayout(c *Context) {
	for _, e := range c.Work.Facts.EarlyDistributions {
		d := c.Doc(e.DocumentID)
		if d == nil {
			continue
		}
		pre := partPrefix(d, "r.")
		code, rate := "1", "10%"
		if !strings.Contains(e.Codes, "1") && strings.Contains(e.Codes, "S") {
			code, rate = "S", "25%"
		}
		// an exception is chosen but leaves part taxed (a part of the payout,
		// or a limited exception such as medical costs over 7.5% of income)
		partial := e.ExceptionCode != ""
		gross := docSrc(d.ID, pre+"box1")
		c.Add(engine.Finding{
			ID: ID("D12", docID(d.ID)...), Code: "D12", Kind: Check,
			Title: fmt.Sprintf("%s payout is marked early (code %s).", Cap(c.Possessive(e.Person)), code),
			Buttons: []engine.FindingButton{
				Open("Choose an exception", DocTarget(d.ID, pre+"exceptionCode")),
				Decide(ButtonNoException, "No exception", Checked, "No exception fits."),
			},
		}, Stake{
			Only:    true,
			Measure: TaxChange,
			Change: func(in *calc.Input) {
				for i := range in.Retirement {
					if in.Retirement[i].Gross.Src != gross {
						continue
					}
					// the other answer: an exception covers all of it
					in.Retirement[i].EarlyException = true
					for j := range in.OtherTaxForms.Payouts {
						if p := &in.OtherTaxForms.Payouts[j]; p.Index == i {
							p.ExceptionCode, p.ExceptionAmount = "", calc.Amount{}
						}
					}
				}
			},
			Words: func(f *engine.Finding, amount int64, _, alt *calc.Result) {
				f.Why = earlyWords(rate, partial, amount, alt != nil)
			},
		})
	}
}

// earlyWords is D12's sentence: the extra tax with its amount when the
// second run could figure it ("An extra 10% tax ($800) applies unless an
// exception fits."), without it when it couldn't.
func earlyWords(rate string, partial bool, amount int64, figured bool) string {
	tax := "An extra " + rate + " tax"
	if figured {
		tax += " (" + Money(amount) + ")"
	}
	if partial {
		return tax + " applies to the part the exception doesn't cover."
	}
	return tax + " applies unless an exception fits."
}

// ---------------------------------------------------------------------------
// D14 (note): gains taxed at up to 25% or 28% send the tax through the
// Schedule D Tax Worksheet.

func d14RateGains(c *Context) {
	if c.Calc.Summary.TaxMethod != calc.MethodSDTW {
		return
	}
	l18, _ := c.Line("f1040sd:18")
	l19, _ := c.Line("f1040sd:19")
	if l18 <= 0 && l19 <= 0 {
		return
	}
	c.Add(engine.Finding{
		ID: ID("D14", "sdtw"), Code: "D14", Kind: Note,
		Title:   "Some gains are taxed at up to 25% or 28%, so the Schedule D Tax Worksheet is used.",
		Buttons: []engine.FindingButton{Explain("f1040:16")},
	})
}

// ---------------------------------------------------------------------------
// D15 (note): gifts of items over $500 while itemizing add Form 8283.

func d15ItemGifts(c *Context) {
	if !c.Attached("f8283") {
		return
	}
	var items, stock int64
	for _, g := range c.Data.Sections.Charity.Gifts {
		switch g.Kind {
		case "items":
			items += int64(g.Amount)
		case "stock":
			stock += int64(g.Amount)
		}
	}
	what, each := "items", "item"
	switch {
	case items > 0 && stock > 0:
		what, each = "items and stock", "gift"
	case stock > 0:
		what, each = "stock", "gift"
	}
	c.Add(engine.Finding{
		ID: ID("D15", "noncash"), Code: "D15", Kind: Note,
		Title:   fmt.Sprintf("Your gifts of %s total %s.", what, MoneyOf(items+stock)),
		Why:     "Form 8283 is added: describe each " + each + ".",
		Buttons: []engine.FindingButton{Open("Describe them", TopicTarget(workpaper.TopicCharity, "charity.gifts"))},
	})
}

// ---------------------------------------------------------------------------
// D16 (note): 2026 Schedule 3-A and line 32b rest on a proposed rule; the
// calculator leaves them empty and says so with a note on line 32b.

func d16Line32b(c *Context) {
	if !c.Calc.D16Applies() {
		return
	}
	title, why := Sentences(calc.D16Message)
	c.Add(engine.Finding{
		ID: ID("D16", "line32b"), Code: "D16", Kind: Note, Title: title, Why: why,
		Buttons: []engine.FindingButton{LearnMore(HelpLine32b)},
	})
}

// ---------------------------------------------------------------------------
// D17 (fix): car loan interest without the vehicle identification number or
// the answers about the car; it isn't deducted until they are in.

func d17CarLoan(c *Context) {
	for _, is := range c.Issues("D17") {
		var vin bool
		var unanswered int
		var id string
		var t *engine.Target
		if is.DocumentID != 0 {
			d := c.Doc(is.DocumentID)
			if d == nil {
				continue
			}
			x, ok := d.Body.(*model.Form1098VLI)
			if !ok {
				continue
			}
			vin = strings.TrimSpace(x.VIN) != ""
			if c.Year < 2026 {
				unanswered = nilCount(x.OriginalUse, x.AssembledInUS)
			}
			id = ID("D17", docID(d.ID)...)
			t = DocTarget(d.ID, "box2d")
			if vin {
				t = DocTarget(d.ID, "originalUse")
			}
		} else {
			i, ok := rowIndex(is.Field, "adjustments.carLoans.")
			loans := c.Data.Sections.Adjustments.CarLoans
			if !ok || i >= len(loans) {
				continue
			}
			l := loans[i]
			vin = strings.TrimSpace(l.VIN) != ""
			unanswered = nilCount(l.OriginalUse, l.AssembledInUS)
			row := l.ID
			if row == "" {
				row = strconv.Itoa(i)
			}
			id = ID("D17", "carLoan", row)
			field := fmt.Sprintf("adjustments.carLoans.%d.vin", i)
			if vin {
				field = fmt.Sprintf("adjustments.carLoans.%d.originalUse", i)
			}
			t = TopicTarget(workpaper.TopicCarLoan, field)
		}
		var title, label string
		questions := "the 2 questions"
		if unanswered == 1 {
			questions = "the question"
		}
		switch {
		case !vin && unanswered > 0:
			title, label = "Add the vehicle identification number and answer "+questions+" about the car.", "Add them"
		case !vin:
			title, label = "Add the vehicle identification number of the car.", "Add it"
		case unanswered > 0:
			title, label = "Answer "+questions+" about the car.", "Answer"
		default:
			continue
		}
		c.Add(engine.Finding{
			ID: id, Code: "D17", Kind: Fix, Title: title,
			Why:     "Its loan interest isn't deducted until then.",
			Buttons: []engine.FindingButton{Open(label, t)},
		})
	}
}

func nilCount(bs ...*bool) int {
	n := 0
	for _, b := range bs {
		if b == nil {
			n++
		}
	}
	return n
}

// rowIndex reads the row number of a field path ("adjustments.carLoans.2.vin" -> 2).
func rowIndex(field, prefix string) (int, bool) {
	rest, ok := strings.CutPrefix(field, prefix)
	if !ok {
		return 0, false
	}
	n, _, _ := strings.Cut(rest, ".")
	i, err := strconv.Atoi(n)
	return i, err == nil && i >= 0
}

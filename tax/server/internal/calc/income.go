package calc

import (
	"fmt"
	"sort"
	"strings"
	"time"
)

// wages fills Form 1040 lines 1a-1d and 1f-1i (1e and 1z come after the
// income slots).
func (r *ret) wages() {
	f := r.f1040
	var box1 []ExplainInput
	var c int64
	for _, w := range r.in.W2s {
		c += w.Wages.Cents
		box1 = append(box1, in(fmt.Sprintf("W-2 box 1, %s (%s)", w.Employer, r.name(w.Owner)), w.Wages))
		if w.AllocatedTips.Cents > 0 {
			r.note(NoteUnsupported, "f1040", "1c", fmt.Sprintf("W-2 from %s shows allocated tips in box 8; they are income only through Form 4137, which SerieX Tax does not figure. Enter the tips you must report as tip income not on a W-2.", w.Employer))
		}
		if w.DependentCare.Cents > 0 && !hasModule(SlotOtherIncome) {
			r.note(NoteAssumption, "f1040", "1e", fmt.Sprintf("W-2 from %s shows dependent care benefits in box 10. Form 2441 is not figured yet, so all of them are treated as tax-free.", w.Employer))
		}
	}
	r.l1a = r.put(f, "1a", dollars(c), ex("Wages from Forms W-2", "Add box 1 of every Form W-2.", r.fref("Form 1040", "line 1a"), box1...))
	oi := r.in.Income
	r.l1b = r.putIf(f, "1b", oi.HouseholdWages, "Household employee wages not on a W-2", "Wages for work in someone's home that no W-2 shows.", r.fref("Form 1040", "line 1b"))
	r.l1c = r.putIf(f, "1c", oi.TipsNotOnW2, "Tip income not on line 1a", "Tips from Form 4137 that are not in W-2 box 1.", r.fref("Form 1040", "line 1c"))
	r.l1d = r.putIf(f, "1d", oi.MedicaidWaiver, "Medicaid waiver payments not on a W-2", "Medicaid waiver payments received for care in your home.", r.fref("Form 1040", "line 1d"))
	r.l1f = r.putIf(f, "1f", oi.AdoptionBenefits, "Employer-provided adoption benefits", "Taxable adoption benefits from Form 8839 line 31.", r.fref("Form 1040", "line 1f"))
	r.l1g = r.putIf(f, "1g", oi.Form8919Wages, "Wages from Form 8919", "Wages from Form 8919 line 6.", r.fref("Form 1040", "line 1g"))
	r.l1h = r.putIf(f, "1h", oi.OtherEarned, "Other earned income", "Other earned income: "+oi.OtherEarnedType+".", r.fref("Form 1040", "line 1h"))
	r.text(f, "1h.type", oi.OtherEarnedType)
	r.l1i = r.putIf(f, "1i", oi.CombatPay, "Nontaxable combat pay election", "Combat pay you choose to count for the earned income credit; it is not added to income.", r.fref("Form 1040", "line 1i"))
}

// putIf sets a line from one input amount when it is not zero.
func (r *ret) putIf(f *Form, key string, a Amount, label, formula, ref string) int64 {
	if a.Cents == 0 {
		return 0
	}
	return r.put(f, key, dollars(a.Cents), ex(label, formula, ref, in(label, a)))
}

type sbRow struct {
	payer string
	cents int64
	src   string
}

// interestAndDividends fills lines 2a, 2b, 3a, 3b and Schedule B.
func (r *ret) interestAndDividends() {
	f := r.f1040
	var intRows, divRows []sbRow
	var exemptIn, qualIn, intIn, divIn []ExplainInput
	var exemptC, qualC, foreignC int64
	adjust := false
	for _, x := range r.in.Interest {
		gross := x.Interest.Cents + x.Treasury.Cents
		if gross != 0 {
			intRows = append(intRows, sbRow{payer: x.Payer, cents: gross, src: firstSrc(x.Interest, x.Treasury)})
		}
		intIn = append(intIn, in("1099-INT boxes 1 and 3, "+x.Payer, Amount{Cents: gross, Src: firstSrc(x.Interest, x.Treasury)}))
		for _, a := range []struct {
			label string
			amt   Amount
		}{{"Nominee distribution", x.Nominee}, {"Accrued interest", x.AccruedInterest}, {"ABP adjustment", Amount{Cents: x.BondPremium.Cents + x.BondPremiumTreasury.Cents, Src: firstSrc(x.BondPremium, x.BondPremiumTreasury)}}} {
			if a.amt.Cents != 0 {
				intRows = append(intRows, sbRow{payer: a.label + " (" + x.Payer + ")", cents: -a.amt.Cents, src: a.amt.Src})
				intIn = append(intIn, in(a.label+", "+x.Payer, Amount{Cents: -a.amt.Cents, Src: a.amt.Src}))
				adjust = true
			}
		}
		if x.SellerFinanced {
			adjust = true
		}
		if e := x.TaxExempt.Cents - x.BondPremiumTaxExempt.Cents; e != 0 {
			exemptC += e
			exemptIn = append(exemptIn, in("1099-INT box 8 less box 13, "+x.Payer, Amount{Cents: e, Src: x.TaxExempt.Src}))
		}
		foreignC += x.ForeignTax.Cents
		if x.PrivateActivity.Cents > 0 && !hasModule(SlotAMT) {
			r.note(NoteUnsupported, "f6251", "", "Private activity bond interest matters only for the alternative minimum tax (Form 6251), which SerieX Tax does not figure yet.")
		}
	}
	for _, x := range r.in.Dividends {
		if x.Ordinary.Cents != 0 {
			divRows = append(divRows, sbRow{payer: x.Payer, cents: x.Ordinary.Cents, src: x.Ordinary.Src})
		}
		divIn = append(divIn, in("1099-DIV box 1a, "+x.Payer, x.Ordinary))
		if x.Nominee.Cents != 0 {
			divRows = append(divRows, sbRow{payer: "Nominee distribution (" + x.Payer + ")", cents: -x.Nominee.Cents, src: x.Nominee.Src})
			divIn = append(divIn, in("Nominee distribution, "+x.Payer, Amount{Cents: -x.Nominee.Cents, Src: x.Nominee.Src}))
			adjust = true
		}
		qualC += x.Qualified.Cents
		if x.Qualified.Cents != 0 {
			qualIn = append(qualIn, in("1099-DIV box 1b, "+x.Payer, x.Qualified))
		}
		if x.ExemptInterest.Cents != 0 {
			exemptC += x.ExemptInterest.Cents
			exemptIn = append(exemptIn, in("1099-DIV box 12, "+x.Payer, x.ExemptInterest))
		}
		foreignC += x.ForeignTax.Cents
		if x.Section199A.Cents > 0 && !hasModule(SlotQBI) {
			r.note(NoteUnsupported, "f8995", "", "Form 1099-DIV box 5 shows section 199A dividends; the qualified business income deduction (Form 8995) is not figured yet, so no deduction is taken for them.")
		}
	}
	r.foreignTaxCents = foreignC

	var intC, divC int64
	for _, x := range intRows {
		intC += x.cents
	}
	for _, x := range divRows {
		divC += x.cents
	}
	fa := r.in.ForeignAccount
	needB := intC > 150000 || divC > 150000 || adjust || fa.HasAccount || fa.ForeignTrust
	if needB {
		r.attach(r.sb)
		intD := r.scheduleBRows("1", intRows, 14)
		r.put(r.sb, "2", intD, ex("Total interest", "Add the amounts on line 1.", r.fref("Schedule B", "line 2")))
		r.l2b = r.put(r.sb, "4", intD, ex("Taxable interest", "Line 2 less excludable savings bond interest (line 3, not used here).", r.fref("Schedule B", "line 4"), ln("Schedule B line 2", "f1040sb:2", intD)))
		r.l3b = r.scheduleBRows("5", divRows, 15)
		r.put(r.sb, "6", r.l3b, ex("Ordinary dividends", "Add the amounts on line 5.", r.fref("Schedule B", "line 6")))
		yesNo(r, r.sb, "7a", fa.HasAccount)
		if fa.HasAccount {
			yesNo(r, r.sb, "7a.fbar_required", fa.FBARRequired)
			r.text(r.sb, "7b.line1", fa.Countries)
		}
		yesNo(r, r.sb, "8", fa.ForeignTrust)
	} else {
		r.l2b = dollars(intC)
		r.l3b = dollars(divC)
	}
	if r.l2b != 0 || len(r.in.Interest) > 0 {
		r.put(f, "2b", r.l2b, ex("Taxable interest", "Total taxable interest from Forms 1099-INT (Schedule B line 4 when Schedule B is needed).", r.fref("Form 1040", "line 2b"), intIn...))
	}
	if r.l3b != 0 || len(r.in.Dividends) > 0 {
		r.put(f, "3b", r.l3b, ex("Ordinary dividends", "Total of Form 1099-DIV box 1a (Schedule B line 6 when Schedule B is needed).", r.fref("Form 1040", "line 3b"), divIn...))
	}
	if exemptC != 0 {
		r.l2a = r.put(f, "2a", dollars(exemptC), ex("Tax-exempt interest", "Tax-exempt interest (1099-INT box 8 less box 13) and exempt-interest dividends (1099-DIV box 12). Not taxed, but it counts for social security.", r.fref("Form 1040", "line 2a"), exemptIn...))
	}
	if qualC != 0 {
		r.l3a = r.put(f, "3a", dollars(qualC), ex("Qualified dividends", "Total of Form 1099-DIV box 1b. Taxed at the capital gain rates.", r.fref("Form 1040", "line 3a"), qualIn...))
	}
	r.qualifiedDivs = r.l3a
}

// scheduleBRows writes the payer rows of Schedule B line 1 or 5 and returns
// their total. Payers beyond the printed rows are combined in the last row,
// as the instructions allow with an attached statement.
func (r *ret) scheduleBRows(line string, rows []sbRow, max int) int64 {
	if len(rows) > max {
		rest := rows[max-1:]
		var c int64
		for _, x := range rest {
			c += x.cents
		}
		rows = append(rows[:max-1:max-1], sbRow{payer: fmt.Sprintf("%d other payers (see attached statement)", len(rest)), cents: c})
		r.note(NoteAssumption, "f1040sb", line, fmt.Sprintf("Schedule B has room for %d payers on line %s; the rest are combined in the last row and need an attached statement.", max, line))
	}
	var total int64
	for i, x := range rows {
		d := dollars(x.cents)
		total += d
		key := fmt.Sprintf("%s.row%d", line, i+1)
		r.text(r.sb, key+".payer", x.payer)
		r.put(r.sb, key+".amount", d, ex(x.payer, "Amount from the payer's form.", r.fref("Schedule B", "line "+line), ExplainInput{Label: x.payer, Cents: x.cents, Src: x.src}))
	}
	return total
}

func yesNo(r *ret, f *Form, key string, yes bool) {
	if yes {
		f.Checks[key+".yes"] = true
	} else {
		f.Checks[key+".no"] = true
	}
}

func firstSrc(as ...Amount) string {
	for _, a := range as {
		if a.Src != "" && a.Cents != 0 {
			return a.Src
		}
	}
	for _, a := range as {
		if a.Src != "" {
			return a.Src
		}
	}
	return ""
}

func hasCode(codes, c string) bool { return strings.Contains(strings.ToUpper(codes), c) }

// retirementIncome fills lines 4a-5c from the Forms 1099-R (Form 8606 can
// replace the taxable IRA amount through its slot).
func (r *ret) retirementIncome() {
	var iraGross, iraTaxable, penGross, penTaxable int64
	var iraIn, penIn []ExplainInput
	iraExc, penExc := false, false
	for _, d := range r.in.Retirement {
		codes := strings.ToUpper(d.Codes)
		rolled := d.RolledOver.Cents
		if (hasCode(codes, "G") || hasCode(codes, "H")) && rolled == 0 {
			rolled = d.Gross.Cents // a direct rollover
		}
		roth := hasCode(codes, "Q") || hasCode(codes, "T") || hasCode(codes, "J")
		// Codes J, Q and T are Roth IRA payouts (lines 4a and 4b) even though
		// their payers leave the IRA/SEP/SIMPLE box empty.
		if d.IRA || roth {
			taxable := d.Gross.Cents
			switch {
			case hasCode(codes, "Q"):
				taxable = 0
				iraExc = true
			case hasCode(codes, "T") || hasCode(codes, "J"):
				taxable = 0
				iraExc = true
				if !hasModule(SlotRetirementIncome) {
					r.note(NoteAssumption, "f1040", "4b", fmt.Sprintf("Roth IRA distribution from %s (code %s): treated as tax-free because contributions come out first. Form 8606 Part III, not figured yet, would confirm it.", d.Payer, d.Codes))
				}
			}
			if rolled > 0 {
				iraExc = true
				r.check(r.f1040, "4c.rollover", true)
			}
			if d.QCD.Cents > 0 {
				iraExc = true
				r.check(r.f1040, "4c.qcd", true)
			}
			taxable = max0(taxable - rolled - d.QCD.Cents)
			iraGross += d.Gross.Cents
			iraTaxable += taxable
			iraIn = append(iraIn, in("1099-R box 1, "+d.Payer, d.Gross))
			if d.QCD.Cents > 0 {
				iraIn = append(iraIn, in("Qualified charitable distribution, "+d.Payer, Amount{Cents: -d.QCD.Cents, Src: d.QCD.Src}))
			}
			if rolled > 0 {
				iraIn = append(iraIn, in("Rolled over, "+d.Payer, Amount{Cents: -rolled, Src: d.RolledOver.Src}))
			}
			continue
		}
		taxable := d.Taxable.Cents
		if roth && hasCode(codes, "Q") {
			taxable = 0
		}
		if d.TaxableNotDetermined && taxable == 0 && !hasCode(codes, "Q") {
			taxable = d.Gross.Cents
			r.note(NoteAssumption, "f1040", "5b", fmt.Sprintf("The 1099-R from %s does not show the taxable amount; the whole distribution is treated as taxable. The Simplified Method (Pub. 575) could lower it.", d.Payer))
		}
		if taxable != d.Gross.Cents || rolled > 0 || d.PSOExclusion.Cents > 0 {
			penExc = true
		}
		if rolled > 0 {
			r.check(r.f1040, "5c.rollover", true)
		}
		pso := min64(d.PSOExclusion.Cents, 300000)
		if pso > 0 {
			r.check(r.f1040, "5c.pso", true)
		}
		taxable = max0(taxable - rolled - pso)
		penGross += d.Gross.Cents
		penTaxable += taxable
		penIn = append(penIn, in("1099-R box 1, "+d.Payer, d.Gross), in("1099-R box 2a, "+d.Payer, d.Taxable))
	}
	r.taxableIRACents = iraTaxable
	ref4 := r.iref("Instructions for Form 1040, lines 4a and 4b")
	if iraGross != 0 && iraExc {
		r.l4a = r.put(r.f1040, "4a", dollars(iraGross), ex("IRA distributions", "Total of Form 1099-R box 1 for IRAs; shown because part is rolled over, given to charity or from a Roth IRA.", ref4, iraIn...))
	}
	if penGross != 0 {
		ref5 := r.iref("Instructions for Form 1040, lines 5a and 5b")
		if penExc {
			r.l5a = r.put(r.f1040, "5a", dollars(penGross), ex("Pensions and annuities", "Total of Form 1099-R box 1 for pensions and annuities.", ref5, penIn...))
		}
		r.l5b = r.put(r.f1040, "5b", dollars(penTaxable), ex("Taxable pensions and annuities", "Taxable amounts (box 2a) less amounts rolled over and the public safety officer exclusion.", ref5, penIn...))
	}
	r.iraIn = iraIn
}

// socialSecurityGross fills line 6a; the taxable part waits for the adjustments.
func (r *ret) socialSecurityGross() {
	var net int64
	var ins []ExplainInput
	for _, s := range r.in.SocialSecurity {
		n := s.Net.Cents
		if n == 0 && (s.Paid.Cents != 0 || s.Repaid.Cents != 0) {
			n = s.Paid.Cents - s.Repaid.Cents // box 5 is box 3 less box 4
		}
		net += n
		ins = append(ins, in("SSA-1099 box 5, "+r.name(s.Owner), Amount{Cents: n, Src: s.Net.Src}))
	}
	r.ssNetCents = net
	if len(r.in.SocialSecurity) == 0 {
		return
	}
	if net < 0 {
		r.ssBenefitsNegative = true
		r.note(NoteUnsupported, "f1040", "6b", "Benefits repaid were more than benefits received, so none are taxable. If the repayment was more than $3,000 for earlier years, a deduction or credit may apply (Pub. 915); SerieX Tax does not figure it.")
		net = 0
	}
	r.l6a = r.put(r.f1040, "6a", dollars(net), ex("Social security benefits", "Total of box 5 (net benefits) of every Form SSA-1099 and RRB-1099.", r.fref("Form 1040", "line 6a"), ins...))
}

// schedule1Income fills Schedule 1 Part I lines entered as amounts.
func (r *ret) schedule1Income() {
	oi := r.in.Income
	s := r.s1
	set := func(line string, d int64, e Explain) {
		if d != 0 {
			r.s1v[line] = r.put(s, line, d, e)
		}
	}
	set("1", dollars(oi.StateRefund.Cents), ex("Taxable refunds of state and local income taxes", "The taxable part of state and local income tax refunds (taxable only if the tax was deducted in an earlier year).", r.fref("Schedule 1", "line 1"), in("Taxable refund", oi.StateRefund)))
	if oi.AlimonyReceived.Cents != 0 {
		agreed, _ := time.Parse(time.DateOnly, oi.AlimonyDate)
		cutoff := r.td.Adjustments.AlimonyCutoff.Value.Time
		if agreed.After(cutoff) {
			r.note(NoteAssumption, "f1040s1", "2a", "Alimony received under an agreement made after 2018 is not taxable, so it is left out.")
		} else {
			set("2a", dollars(oi.AlimonyReceived.Cents), ex("Alimony received", "Alimony under a divorce or separation agreement made on or before December 31, 2018.", r.fref("Schedule 1", "line 2a"), in("Alimony received", oi.AlimonyReceived)))
			r.text(s, "2b", usDate(oi.AlimonyDate))
		}
	}
	set("4", dollars(oi.OtherGains.Cents), ex("Other gains or losses", "Gains or losses from Form 4797, entered as figured.", r.fref("Schedule 1", "line 4"), in("Form 4797", oi.OtherGains)))
	if oi.Rental.Cents != 0 {
		set("5", dollars(oi.Rental.Cents), ex("Rental real estate, royalties, partnerships, S corporations, trusts", "Schedule E result, entered as figured (SerieX Tax does not figure Schedule E).", r.fref("Schedule 1", "line 5"), in("Schedule E", oi.Rental)))
		r.note(NoteUnsupported, "f1040s1", "5", "Schedule E (rentals, partnerships, S corporations) is not figured by SerieX Tax; the amount entered is used as is and Schedule E is not printed.")
	}
	if oi.Farm.Cents != 0 {
		set("6", dollars(oi.Farm.Cents), ex("Farm income or loss", "Schedule F result, entered as figured.", r.fref("Schedule 1", "line 6"), in("Schedule F", oi.Farm)))
		r.note(NoteUnsupported, "f1040s1", "6", "Schedule F (farming) is not figured by SerieX Tax; the amount entered is used as is.")
	}
	var comp, repaid int64
	var uin []ExplainInput
	for _, u := range r.in.Unemployment {
		comp += u.Compensation.Cents
		repaid += u.Repaid.Cents
		uin = append(uin, in("1099-G box 1, "+r.name(u.Owner), u.Compensation))
		if u.Repaid.Cents != 0 {
			uin = append(uin, in("Repaid this year, "+r.name(u.Owner), Amount{Cents: -u.Repaid.Cents, Src: u.Repaid.Src}))
		}
	}
	if comp != 0 {
		set("7", dollars(comp-repaid), ex("Unemployment compensation", "Form 1099-G box 1 less any overpayment of this year's benefits repaid this year.", r.fref("Schedule 1", "line 7"), uin...))
		if repaid != 0 {
			r.check(s, "7.repaid", true)
			r.put(s, "7.repaid_amount", dollars(repaid), ex("Unemployment repaid", "This year's overpayment repaid this year.", r.fref("Schedule 1", "line 7")))
		}
	}
	for _, x := range oi.Line8 {
		line := strings.ToLower(x.Line)
		if !validLine8(line) {
			r.note(NoteUnsupported, "f1040s1", x.Line, fmt.Sprintf("Schedule 1 has no line %q in Part I; the amount is left out.", x.Line))
			continue
		}
		if line == "8f" {
			r.note(NoteUnsupported, "f1040s1", "8f", "Income from Form 8889 comes from the Form 8889 computation; the amount entered on line 8f is left out.")
			continue
		}
		d := dollars(x.Amount.Cents)
		formula := "Amount entered."
		if line8Negative[line] {
			// Entered in the printed parentheses: a subtraction, kept negative.
			if d > 0 {
				d = -d
			}
			formula = "Amount entered; it is subtracted (the form prints the parentheses)."
		}
		r.s1v[line] += d
		r.put(s, line, r.s1v[line], ex(line8Label(line), formula, r.fref("Schedule 1", "line "+line), in(line8Label(line), x.Amount)))
		if line == "8z" {
			t := s.Text["8z.type"]
			if t != "" {
				t += "; "
			}
			s.Text["8z.type"] = t + x.Type
		}
	}
	if oi.Form1099KNote.Cents != 0 {
		r.put(s, "form_1099k_excluded", dollars(oi.Form1099KNote.Cents), ex("Form 1099-K amounts not taxable", "Amounts on Forms 1099-K included in error or for personal items sold at a loss.", r.fref("Schedule 1", "Part I entry space")))
	}
}

var line8Labels = map[string]string{
	"8a": "Net operating loss", "8b": "Gambling", "8c": "Cancellation of debt", "8d": "Foreign earned income exclusion",
	"8e": "Income from Form 8853", "8f": "Income from Form 8889", "8g": "Alaska Permanent Fund dividends", "8h": "Jury duty pay",
	"8i": "Prizes and awards", "8j": "Activity not engaged in for profit income", "8k": "Stock options",
	"8l": "Income from the rental of personal property", "8m": "Olympic and Paralympic medals and prize money",
	"8n": "Section 951(a) inclusion", "8o": "Section 951A(a) inclusion", "8p": "Section 461(l) excess business loss adjustment",
	"8q": "Taxable distributions from an ABLE account", "8r": "Scholarship and fellowship grants not on a W-2",
	"8s": "Nontaxable Medicaid waiver payments included on line 1a or 1d", "8t": "Pension or annuity from a nonqualified deferred compensation plan",
	"8u": "Wages earned while incarcerated", "8v": "Digital assets received as ordinary income", "8z": "Other income",
}

func validLine8(l string) bool { _, ok := line8Labels[l]; return ok }

func line8Label(l string) string { return line8Labels[l] }

// Schedule 1 Part I lines that are subtracted (printed in parentheses);
// their values are kept negative.
var line8Negative = map[string]bool{"8a": true, "8d": true, "8s": true}

// incomeTotals finishes Form 1040 lines 1e, 1z, 4b, 8 and 9 once the income
// slots have run (Schedule 1 line 10 is part of it).
func (r *ret) incomeTotals() {
	f := r.f1040
	if r.dependentCareIncome != 0 {
		r.l1e = r.put(f, "1e", r.dependentCareIncome, ex("Taxable dependent care benefits", "From Form 2441 line 26.", r.fref("Form 1040", "line 1e"), ln("Form 2441 line 26", "f2441:26", r.dependentCareIncome)))
	}
	r.l1z = r.l1a + r.l1b + r.l1c + r.l1d + r.l1e + r.l1f + r.l1g + r.l1h
	r.put(f, "1z", r.l1z, ex("Total wages and earned income", "Add lines 1a through 1h.", r.fref("Form 1040", "line 1z"),
		ln("Line 1a", "f1040:1a", r.l1a), ln("Line 1b", "f1040:1b", r.l1b), ln("Line 1c", "f1040:1c", r.l1c), ln("Line 1d", "f1040:1d", r.l1d),
		ln("Line 1e", "f1040:1e", r.l1e), ln("Line 1f", "f1040:1f", r.l1f), ln("Line 1g", "f1040:1g", r.l1g), ln("Line 1h", "f1040:1h", r.l1h)))

	if r.taxableIRACents != 0 || r.l4a != 0 || len(r.iraIn) > 0 {
		r.l4b = r.put(f, "4b", dollars(r.taxableIRACents), ex("Taxable IRA distributions", "IRA distributions less amounts rolled over, qualified charitable distributions and tax-free Roth amounts (Form 8606 when there is basis).", r.iref("Instructions for Form 1040, lines 4a and 4b"), r.iraIn...))
	}

	// Schedule 1 Part I totals.
	s := r.s1
	if r.businessIncome != 0 {
		r.s1v["3"] = r.put(s, "3", r.businessIncome, ex("Business income or loss", "From Schedule C line 31.", r.fref("Schedule 1", "line 3")))
	}
	if r.hsaIncome != 0 {
		r.s1v["8f"] = r.put(s, "8f", r.hsaIncome, ex("Income from Form 8889", "Taxable health savings account distributions and amounts from Form 8889.", r.fref("Schedule 1", "line 8f")))
	}
	var l9 int64
	var parts []ExplainInput
	keys := make([]string, 0)
	for k := range line8Labels {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		v := r.s1v[k]
		if v == 0 {
			continue
		}
		l9 += v
		parts = append(parts, ln("Line "+k, "f1040s1:"+k, v))
	}
	if l9 != 0 || len(parts) > 0 {
		r.s1v["9"] = r.put(s, "9", l9, ex("Total other income", "Add lines 8a through 8z (lines 8a, 8d and 8s are subtracted).", r.fref("Schedule 1", "line 9"), parts...))
	}
	l10 := r.s1v["1"] + r.s1v["2a"] + r.s1v["3"] + r.s1v["4"] + r.s1v["5"] + r.s1v["6"] + r.s1v["7"] + r.s1v["9"]
	if l10 != 0 || r.anyLine(s, "1", "2a", "3", "4", "5", "6", "7", "9") {
		r.s1v["10"] = r.put(s, "10", l10, ex("Additional income", "Combine lines 1 through 7 and 9.", r.fref("Schedule 1", "line 10"),
			ln("Line 1", "f1040s1:1", r.s1v["1"]), ln("Line 2a", "f1040s1:2a", r.s1v["2a"]), ln("Line 3", "f1040s1:3", r.s1v["3"]),
			ln("Line 4", "f1040s1:4", r.s1v["4"]), ln("Line 5", "f1040s1:5", r.s1v["5"]), ln("Line 6", "f1040s1:6", r.s1v["6"]),
			ln("Line 7", "f1040s1:7", r.s1v["7"]), ln("Line 9", "f1040s1:9", r.s1v["9"])))
		r.attach(s)
		r.l8 = r.put(f, "8", l10, ex("Additional income from Schedule 1", "Schedule 1 line 10.", r.fref("Form 1040", "line 8"), ln("Schedule 1 line 10", "f1040s1:10", l10)))
	}
}

// totalIncome sets line 9 (it needs line 6b, so it runs inside the adjustments).
func (r *ret) totalIncome() {
	r.l9 = r.l1z + r.l2b + r.l3b + r.l4b + r.l5b + r.l6b + r.l7a + r.l8
	r.put(r.f1040, "9", r.l9, ex("Total income", "Add lines 1z, 2b, 3b, 4b, 5b, 6b, 7a and 8.", r.fref("Form 1040", "line 9"),
		ln("Line 1z", "f1040:1z", r.l1z), ln("Line 2b", "f1040:2b", r.l2b), ln("Line 3b", "f1040:3b", r.l3b), ln("Line 4b", "f1040:4b", r.l4b),
		ln("Line 5b", "f1040:5b", r.l5b), ln("Line 6b", "f1040:6b", r.l6b), ln("Line 7a", "f1040:7a", r.l7a), ln("Line 8", "f1040:8", r.l8)))
}

func (r *ret) anyLine(f *Form, keys ...string) bool {
	for _, k := range keys {
		if _, ok := f.Lines[k]; ok {
			return true
		}
	}
	return false
}

// usDate writes YYYY-MM-DD as MM/DD/YYYY.
func usDate(iso string) string {
	t, err := time.Parse(time.DateOnly, iso)
	if err != nil {
		return iso
	}
	return t.Format("01/02/2006")
}

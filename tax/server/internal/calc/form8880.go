package calc

import (
	"fmt"
	"strings"

	"seriextax/internal/taxdata"
)

// Form 8880, Credit for Qualified Retirement Savings Contributions (the
// saver's credit): 50%, 20% or 10%, by adjusted gross income, of up to $2,000
// of each eligible filer's retirement and ABLE account contributions, less
// the distributions received in the testing period (the two years before,
// this year, and next year until the return's due date). From 2027 only a
// designated beneficiary's ABLE account contributions count, up to $2,100
// (IRC 25B(d)(1) and (b) as amended by Public Law 119-21 sec. 70116); the
// retirement contributions get the Saver's Match, which has its own form the
// IRS has not published.

func init() { register(SlotSaversCredit, "f8880", (*ret).form8880) }

// saverYear holds a year's saver's credit amounts: the most adjusted gross
// income for the 50%, 20% and 10% rates (above the last one, nothing).
type saverYear struct {
	joint, hoh, other [3]int64
	cap               int64 // contributions counted per person
	ableOnly          bool
	status            taxdata.Status
	source, note      string
}

func saverFor(year int) (saverYear, bool) {
	switch year {
	case 2025:
		return saverYear{joint: [3]int64{47500, 51000, 79000}, hoh: [3]int64{35625, 38250, 59250}, other: [3]int64{23750, 25500, 39500}, cap: 2000,
			status: taxdata.Final, source: "IRS Notice 2024-80, p. 3, and the 2025 Form 8880 line 9 table"}, true
	case 2026:
		return saverYear{joint: [3]int64{48500, 52500, 80500}, hoh: [3]int64{36375, 39375, 60375}, other: [3]int64{24250, 26250, 40250}, cap: 2000,
			status: taxdata.Final, source: "IRS Notice 2025-67, p. 3, and the 2026 Form 8880 (IRS draft) line 9 table"}, true
	case 2027:
		return saverYear{joint: [3]int64{50000, 54000, 83000}, hoh: [3]int64{37500, 40500, 62250}, other: [3]int64{25000, 27000, 41500}, cap: 2100, ableOnly: true,
			status: taxdata.Estimate, source: "Internal Revenue Code 25B(b) and (d) as amended by Public Law 119-21 sec. 70116",
			note: "the 2027 income amounts are SerieX estimates: the 2026 amounts indexed the way the law says, with the chained consumer price index through August 2026; the IRS has not published them"}, true
	}
	return saverYear{}, false
}

// saverRate is the line 9 decimal in tenths (5 for 0.5).
func (y saverYear) rate(st string, agi int64) int64 {
	t := y.other
	switch st {
	case taxdata.MFJ:
		t = y.joint
	case taxdata.HOH:
		t = y.hoh
	}
	switch {
	case agi <= t[0]:
		return 5
	case agi <= t[1]:
		return 2
	case agi <= t[2]:
		return 1
	}
	return 0
}

// saverDeferralCodes are the W-2 box 12 codes of elective deferrals that
// count on line 2: 401(k), 403(b), SARSEP, 457(b), 501(c)(18)(D), SIMPLE and
// the designated Roth contributions.
var saverDeferralCodes = map[string]bool{"D": true, "E": true, "F": true, "G": true, "H": true, "S": true, "AA": true, "BB": true, "EE": true}

// saverSkipCodes are Form 1099-R box 7 codes of distributions that do not
// reduce the credit: rollovers (G, H), loans treated as distributions (L),
// corrective distributions and returned contributions (8, P, E, N, R),
// nonqualified annuities and exchanges (D, 6), insurance costs and charges (9,
// W), death benefits and inherited accounts (C, 4) and ESOP dividends (U)
// (2025 Form 8880 instructions, line 4).
var saverSkipCodes = "GHL8PENRD69WC4U"

func (r *ret) form8880() error {
	if err := r.validateSavers(); err != nil {
		return err
	}
	y, ok := saverFor(r.year)
	if !ok {
		return nil
	}
	sv := r.in.CreditForms.Savers
	owners := []Owner{Taxpayer}
	if r.joint() {
		owners = append(owners, Spouse)
	}
	items := map[Owner]SaverItems{Taxpayer: sv.Taxpayer, Spouse: sv.Spouse}

	// Lines 1-3 per person.
	type column struct {
		l1, l2           int64 // cents
		l1In, l2In       []ExplainInput
		eligible         bool
		why, hint        string
		retirementIn2027 bool
		codeG            []string // employers whose W-2 box 12 code G is on line 2
	}
	cols := map[Owner]*column{}
	for _, o := range owners {
		c := &column{eligible: true}
		cols[o] = c
		it := items[o]
		if it.ABLE.Cents > 0 {
			c.l1 += it.ABLE.Cents
			c.l1In = append(c.l1In, in("ABLE account contributions, "+r.name(o), it.ABLE))
		}
		var ira, deferrals int64
		var iraIn, defIn []ExplainInput
		for _, x := range r.in.Adjustments.IRA {
			if ownerOf(x.Owner) != o {
				continue
			}
			for _, a := range []struct {
				label string
				amt   Amount
			}{{"Traditional IRA contributions", x.Traditional}, {"Roth IRA contributions", x.Roth}} {
				if a.amt.Cents > 0 {
					ira += a.amt.Cents
					iraIn = append(iraIn, in(a.label+", "+r.name(o), a.amt))
				}
			}
		}
		for _, w := range r.in.W2s {
			if ownerOf(w.Owner) != o {
				continue
			}
			for _, b := range w.Box12 {
				code := strings.ToUpper(strings.TrimSpace(b.Code))
				if saverDeferralCodes[code] && b.Amount.Cents > 0 {
					deferrals += b.Amount.Cents
					defIn = append(defIn, in(fmt.Sprintf("W-2 box 12 code %s, %s", code, w.Employer), b.Amount))
					if code == "G" {
						c.codeG = append(c.codeG, w.Employer)
					}
				}
			}
		}
		if it.OtherDeferrals.Cents > 0 {
			deferrals += it.OtherDeferrals.Cents
			defIn = append(defIn, in("Other elective deferrals and voluntary contributions, "+r.name(o), it.OtherDeferrals))
		}
		if y.ableOnly {
			c.retirementIn2027 = ira+deferrals > 0
		} else {
			c.l1 += ira
			c.l1In = append(c.l1In, iraIn...)
			c.l2 = deferrals
			c.l2In = defIn
		}
		p := r.person(o)
		ff := r.facts(o)
		cutoff := fmt.Sprintf("%d-01-01", r.year-17)
		switch {
		case p != nil && p.BirthDate != "" && p.BirthDate > cutoff:
			c.eligible, c.why = false, fmt.Sprintf("was born after January 1, %d (under 18 at the end of the year)", r.year-17)
		case ((o == Taxpayer && r.in.TaxpayerCanBeClaimed) || (o == Spouse && r.in.SpouseCanBeClaimed)) && !sv.NotClaimedByAnother:
			c.eligible, c.why = false, "can be claimed as someone else's dependent"
			c.hint = " If no one claims them, say so and they count."
		case ff.FullTimeStudent:
			c.eligible, c.why = false, "was a full-time student"
		}
	}
	if y.ableOnly {
		for _, o := range owners {
			if cols[o].retirementIn2027 {
				r.note(NoteUnsupported, "f8880", "1", fmt.Sprintf("From %d, retirement contributions get the Saver's Match, paid into the retirement account, instead of this credit; only ABLE account contributions count on Form 8880. SerieX doesn't figure the Saver's Match yet.", r.year))
			}
		}
	}

	// Line 4: distributions in the testing period. On a joint return both
	// spouses' distributions go in both columns.
	var distTotal int64
	var distIn []ExplainInput
	addDist := func(o Owner) {
		it := items[o]
		if !y.ableOnly {
			for i, d := range r.in.Retirement {
				if ownerOf(d.Owner) != o {
					continue
				}
				codes := strings.ToUpper(d.Codes)
				if strings.ContainsAny(codes, saverSkipCodes) {
					if hasCode(codes, "4") && d.Gross.Cents > 0 {
						r.note(NoteAssumption, "f8880", "4", fmt.Sprintf("The distribution from %s has code 4 (paid after a death) and is left off line 4, as an inherited account's is. If it came from your spouse's account and you treat it as your own, it counts.", d.Payer))
					}
					continue
				}
				if d.Gross.Cents <= 0 {
					continue
				}
				// The parts rolled over or converted to a Roth IRA don't count
				// (2025 Form 8880 instructions, line 4; IRC 25B(d)(2)(A) and
				// (C)(ii)). Each is kept within box 1, so the inputs add up to
				// what counts.
				rolled := min64(max0(d.RolledOver.Cents), d.Gross.Cents)
				conv := r.payoutFacts(i).ConvertedToRoth
				converted := min64(max0(conv.Cents), d.Gross.Cents-rolled)
				distTotal += d.Gross.Cents - rolled - converted
				distIn = append(distIn, in("1099-R box 1, "+d.Payer, d.Gross))
				if rolled > 0 {
					distIn = append(distIn, in("Rolled over, "+d.Payer, Amount{Cents: -rolled, Src: d.RolledOver.Src}))
				}
				if converted > 0 {
					distIn = append(distIn, in("Converted to a Roth IRA, "+d.Payer, Amount{Cents: -converted, Src: conv.Src}))
				}
			}
			if it.OtherDistributions.Cents > 0 {
				distTotal += it.OtherDistributions.Cents
				distIn = append(distIn, in("Retirement distributions in the testing period from other years, "+r.name(o), it.OtherDistributions))
			}
		}
		if it.ABLEDistributions.Cents > 0 {
			distTotal += it.ABLEDistributions.Cents
			distIn = append(distIn, in("ABLE account distributions, "+r.name(o), it.ABLEDistributions))
		}
	}
	for _, o := range owners {
		addDist(o)
	}

	f := r.form("f8880")
	ref := func(line string) string { return r.fref("Form 8880", "line "+line) }
	iref := func(string) string { return r.draftRef("Form 8880 instructions (page 2)") }
	if y.ableOnly {
		iref = func(line string) string {
			return ref(line) + " (the 2027 Form 8880 is not published; ABLE contributions only)"
		}
	}
	// The testing period starts two years before (2025 Form 8880 line 4:
	// "received after 2022").
	period := fmt.Sprintf("Distributions received after %d and before the due date of the %d return", r.year-3, r.year)
	var l7 int64
	var in7 []ExplainInput
	for _, o := range owners {
		c := cols[o]
		col := "you"
		if o == Spouse {
			col = "spouse"
		}
		if c.l1+c.l2 == 0 {
			continue
		}
		if !c.eligible {
			r.note(NoteLimit, "f8880", "", fmt.Sprintf("%s %s, so their contributions don't count for the saver's credit.%s", r.name(o), c.why, c.hint))
			continue
		}
		l1 := r.put(f, "1."+col, dollars(c.l1), ex("IRA and ABLE account contributions", map[bool]string{true: "Contributions to your own ABLE account (from 2027 the only ones that count).", false: "Traditional and Roth IRA contributions for the year (not rollovers) and contributions to your own ABLE account."}[y.ableOnly], iref("1"), c.l1In...))
		l2 := r.put(f, "2."+col, dollars(c.l2), ex("Elective deferrals and voluntary contributions", "Elective deferrals to 401(k), 403(b), governmental 457(b), SIMPLE and similar plans (W-2 box 12 codes D, E, F, G, H, S, AA, BB and EE) and other voluntary employee contributions.", iref("2"), c.l2In...))
		l3 := r.put(f, "3."+col, l1+l2, ex("Contributions", "Add lines 1 and 2.", ref("3"), ln("Line 1", "f8880:1."+col, l1), ln("Line 2", "f8880:2."+col, l2)))
		l4 := r.put(f, "4."+col, dollars(distTotal), ex("Distributions in the testing period", period+" from IRAs, ABLE accounts and retirement plans, without rollovers, Roth conversions, loans and corrective distributions. On a joint return both spouses' amounts go in both columns.", iref("4"), distIn...))
		l5 := r.put(f, "5."+col, max0(l3-l4), ex("Contributions less distributions", "Line 3 less line 4; if zero or less, 0.", ref("5"), ln("Line 3", "f8880:3."+col, l3), ln("Line 4", "f8880:4."+col, -l4)))
		l6 := r.put(f, "6."+col, min64(l5, y.cap), ex("Contributions that count", "The smaller of line 5 or "+dollarText(y.cap)+".", ref("6"), ln("Line 5", "f8880:5."+col, l5)))
		l7 += l6
		in7 = append(in7, ln("Line 6, "+r.name(o), "f8880:6."+col, l6))
	}
	if l7 == 0 {
		return nil
	}
	r.put(f, "7", l7, ex("Contributions that count", "Add line 6 of both columns.", ref("7"), in7...))
	l8 := r.put(f, "8", r.agi, ex("Adjusted gross income", "Form 1040 line 11a.", ref("8"), ln("Adjusted gross income", "f1040:11a", r.agi)))
	rate := y.rate(r.st, l8)
	rateRef := y.source
	if y.note != "" {
		rateRef += "; " + y.note
	}
	r.put(f, "9", rate, ex("Credit rate, in tenths", fmt.Sprintf("The decimal for line 8 and the filing status: 0.%d.", rate), rateRef))
	if rate == 0 {
		r.note(NoteLimit, "f8880", "9", fmt.Sprintf("Income of %s is above the saver's credit limit for the filing status, so no saver's credit.", dollarText(l8)))
		return nil
	}
	l10 := r.put(f, "10", mulFrac(l7, rate, 10), ex("Credit before the tax limit", fmt.Sprintf("Line 7 times 0.%d.", rate), ref("10"), ln("Line 7", "f8880:7", l7)))

	// Credit Limit Worksheet (line 11).
	wref := r.draftRef("Form 8880 instructions, Credit Limit Worksheet")
	w1 := r.put(f, "ws.clw.1", r.l18, ex("Tax before credits", "Form 1040 line 18.", wref, ln("Form 1040 line 18", "f1040:18", r.l18)))
	w2 := r.put(f, "ws.clw.2", r.l18-r.creditLimit, ex("Credits taken before this one", "Schedule 3 lines 1 through 3, 6d and 6l.", wref, r.s3Lines("1", "2", "3", "6d", "6l")...))
	clw := []ExplainInput{ln("Worksheet line 1", "f8880:ws.clw.1", w1), ln("Worksheet line 2", "f8880:ws.clw.2", -w2)}
	l11 := r.put(f, "11", max0(w1-w2), ex("Tax this credit can use", "Credit Limit Worksheet line 3: line 1 less line 2; if zero or less, no credit.", wref, clw...))
	r.put(f, "ws.clw.3", l11, ex("Tax left", "Line 1 less line 2.", wref, clw...))
	l12 := r.put(f, "12", min64(l10, l11), ex("Saver's credit", "The smaller of line 10 or line 11. Goes on Schedule 3 line 4.", ref("12"), ln("Line 10", "f8880:10", l10), ln("Line 11", "f8880:11", l11)))
	if l12 < l10 {
		r.note(NoteLimit, "f8880", "12", fmt.Sprintf("The saver's credit is limited to the tax left: %s of %s.", dollarText(l12), dollarText(l10)))
	}
	r.saversCredit = l12
	if l12 > 0 {
		r.attach(f)
		// Code G is any 457(b) plan's, but only a governmental plan's elective
		// deferrals count (IRC 25B(d)(1)(B)(ii)); the W-2 doesn't say which.
		for _, o := range owners {
			col := map[Owner]string{Taxpayer: "you", Spouse: "spouse"}[o]
			if c := cols[o]; c.eligible && c.l2 > 0 && f.Lines["6."+col] > 0 {
				for _, employer := range c.codeG {
					r.note(NoteReview, "f8880", "2", fmt.Sprintf("SerieX counts W-2 box 12 code G from %s as elective deferrals to a governmental 457(b) plan. If the plan belongs to a tax-exempt employer that isn't a government, or the amount includes employer contributions, it doesn't count and the saver's credit is too high.", employer))
				}
			}
		}
	}
	return nil
}

func (r *ret) validateSavers() error {
	sv := r.in.CreditForms.Savers
	for _, who := range []struct {
		name string
		it   SaverItems
	}{{"taxpayer", sv.Taxpayer}, {"spouse", sv.Spouse}} {
		for field, a := range map[string]Amount{"able": who.it.ABLE, "otherDeferrals": who.it.OtherDeferrals, "ableDistributions": who.it.ABLEDistributions, "otherDistributions": who.it.OtherDistributions} {
			if a.Cents < 0 {
				return &InputError{Field: "creditForms.savers." + who.name + "." + field, Msg: "cannot be negative"}
			}
			if who.name == "spouse" && a.Cents != 0 && !r.joint() {
				return &InputError{Field: "creditForms.savers.spouse." + field, Msg: "only a joint return includes the spouse's items"}
			}
		}
	}
	return nil
}

// ---------------------------------------------------------------------------
// The Form 8880 inputs.

// Savers holds the Form 8880 inputs that are not elsewhere in Input. IRA
// contributions come from Adjustments.IRA, elective deferrals from W-2 box 12
// and this year's distributions from the Forms 1099-R.
type Savers struct {
	Taxpayer SaverItems `json:"taxpayer"`
	Spouse   SaverItems `json:"spouse"`
	// NotClaimedByAnother: someone could claim the filer (or the spouse) as a
	// dependent (Form 1040 line 12a) but does not. Form 8880 refuses only a
	// person who "is claimed as a dependent on someone else's" return.
	NotClaimedByAnother bool `json:"notClaimedByAnother,omitempty"`
}

// SaverItems are one person's saver's credit amounts.
type SaverItems struct {
	ABLE Amount `json:"able"` // contributions to the person's own ABLE account (line 1)
	// OtherDeferrals: elective deferrals and voluntary employee contributions
	// not in W-2 box 12, such as a self-employed person's solo 401(k)
	// deferrals (line 2).
	OtherDeferrals Amount `json:"otherDeferrals"`
	// ABLEDistributions: distributions from the person's ABLE account in the
	// testing period (line 4).
	ABLEDistributions Amount `json:"ableDistributions"`
	// OtherDistributions: IRA and retirement plan distributions in the
	// testing period that are not on this year's Forms 1099-R: those of the
	// two years before, and those of next year before the return's due date.
	// On a joint return every distribution reduces both columns; the form's
	// exception for a year the couple did not file jointly is not applied.
	OtherDistributions Amount `json:"otherDistributions"`
}

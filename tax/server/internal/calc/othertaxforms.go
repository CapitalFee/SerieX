package calc

import (
	"fmt"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"seriextax/internal/taxdata"
)

// OtherTaxForms are the facts Forms 6251, 8959, 8960, 8606 and 5329 need
// beyond the documents and amounts already in Input (Input.OtherTaxForms).
// Every part is optional: an empty value means the household has nothing of
// that kind. The forms also read the rest of Input: W-2 boxes 5 and 6, Forms
// 1099-INT box 9 and 1099-DIV box 13, Forms 1099-R, the IRA contributions in
// Adjustments.IRA, and so on.
type OtherTaxForms struct {
	AMT      AMTItems      `json:"amt"`
	NIIT     NIITItems     `json:"niit"`
	Medicare MedicareItems `json:"medicare"`
	// IRAs holds each person's IRA facts for Forms 8606 and 5329 (at most
	// one entry per person).
	IRAs []IRAFacts `json:"iras,omitempty"`
	// Payouts adds what a Form 1099-R does not show, by position in
	// Input.Retirement.
	Payouts []PayoutFacts `json:"payouts,omitempty"`
}

// AMTItems are the Form 6251 adjustments no document shows.
type AMTItems struct {
	// ISOSpread: incentive stock options exercised and not sold in the same
	// year: value at exercise less the price paid (line 2i; Form 3921 boxes
	// 3 to 5).
	ISOSpread Amount `json:"isoSpread"`
	// GainShortTerm and GainLongTerm: the AMT gain less the regular gain on
	// capital assets sold this year, by holding period, including a
	// different AMT capital loss carryover (negative when the AMT gain is
	// smaller, as for shares from incentive stock options exercised in an
	// earlier year). Schedule D is refigured for the AMT with them: they
	// make the capital part of line 2k and feed Part III.
	GainShortTerm Amount `json:"gainShortTerm"`
	GainLongTerm  Amount `json:"gainLongTerm"`
	// QSBSExcludedGain: section 1202 gain excluded on small business stock
	// acquired before September 28, 2010 and held more than 5 years; 7% of it
	// is line 2h.
	QSBSExcludedGain Amount `json:"qsbsExcludedGain"`
	// OtherTaxRefunds: refunds of personal property, sales, foreign income or
	// real property taxes included on Schedule 1 line 8z (line 2b with the
	// state income tax refund of Schedule 1 line 1).
	OtherTaxRefunds Amount `json:"otherTaxRefunds"`
	// Lines are the other Part I adjustments, figured elsewhere: "2c", "2d",
	// "2f", "2j", "2k" (other than capital assets: Forms 4797 and 4684, and
	// ordinary income from a disqualifying disposition), "2l" to "2t" and
	// "3". Amounts carry the sign the form adds them with (2f and 2s are
	// never positive).
	Lines []LineAmount `json:"lines,omitempty"`
	// ForeignTaxCredit: the AMT foreign tax credit from an AMT Form 1116
	// (line 8), when the regular credit was figured on Form 1116. Without
	// Form 1116 the AMT credit equals Schedule 3 line 1.
	ForeignTaxCredit Amount `json:"foreignTaxCredit"`
	// MFSAddBack25: from 2026, figure the married filing separately addition
	// to line 4 at 25% (the 2025 rate) instead of the 50% that SerieX reads in
	// Public Law 119-21, until the 2026 Instructions for Form 6251 settle it.
	MFSAddBack25 bool `json:"mfsAddBack25,omitempty"`
}

// amtEnteredLines are the Part I lines AMTItems.Lines may hold.
var amtEnteredLines = map[string]string{
	"2c": "Investment interest expense (difference between regular tax and alternative minimum tax)",
	"2d": "Depletion (difference between regular tax and alternative minimum tax)",
	"2f": "Alternative tax net operating loss deduction",
	"2j": "Estates and trusts (Schedule K-1 (Form 1041), box 12, code A)",
	"2k": "Disposition of property (difference between alternative minimum tax and regular tax gain or loss)",
	"2l": "Depreciation on assets placed in service after 1986 (difference)",
	"2m": "Passive activities (difference between alternative minimum tax and regular tax income or loss)",
	"2n": "Loss limitations (difference between alternative minimum tax and regular tax income or loss)",
	"2o": "Circulation costs (difference between regular tax and alternative minimum tax)",
	"2p": "Long-term contracts (difference between alternative minimum tax and regular tax income)",
	"2q": "Mining costs (difference between regular tax and alternative minimum tax)",
	"2r": "Research and experimental costs (difference between regular tax and alternative minimum tax)",
	"2s": "Income from certain installment sales before January 1, 1987",
	"2t": "Intangible drilling costs preference",
	"3":  "Other adjustments, including income-based related adjustments",
}

// NIITItems are the Form 8960 amounts no document shows.
type NIITItems struct {
	// Lines are amounts figured elsewhere for lines "4b", "5b", "5c", "6",
	// "7", "9c" (from 2026, real estate taxes on land held for investment)
	// and "10", with the sign the form adds them with. An amount for line 4b
	// replaces SerieX's default, which takes out the Schedule C and F income
	// that is not investment income: from a business the household works in
	// (Schedule C line G), statutory employee pay, and income counted for
	// self-employment tax.
	Lines []LineAmount `json:"lines,omitempty"`
	// OwnStateTaxShare and StateTaxShare: the state, local and foreign income
	// taxes allocable to investment income (line 9b) by the household's own
	// reasonable method. Otherwise SerieX allocates the deducted state and
	// local income taxes by investment income over adjusted gross income.
	OwnStateTaxShare bool   `json:"ownStateTaxShare,omitempty"`
	StateTaxShare    Amount `json:"stateTaxShare"`
}

var niitEnteredLines = map[string]string{
	"4b": "Adjustment for business income or loss that is not investment income",
	"5b": "Net gain or loss from disposition of property not subject to the tax",
	"5c": "Adjustment from disposition of partnership interest or S corporation stock",
	"6":  "Adjustments to investment income for certain controlled foreign corporations and passive foreign investment companies",
	"7":  "Other modifications to investment income",
	"9c": "Miscellaneous investment expenses",
	"10": "Additional modifications",
}

// MedicareItems are the Form 8959 amounts no Form W-2 box holds.
type MedicareItems struct {
	// UnreportedTips: unreported tips subject to Medicare tax (Form 4137 line
	// 6). Zero means all of Form 1040 line 1c.
	UnreportedTips Amount `json:"unreportedTips"`
	// RRTA: railroad retirement (RRTA) compensation per person.
	RRTA []RRTAItems `json:"rrta,omitempty"`
}

// RRTAItems is one person's RRTA compensation and the Additional Medicare
// Tax withheld on it (Form W-2 box 14a; box 14 in 2025).
type RRTAItems struct {
	Owner        Owner  `json:"owner"`
	Compensation Amount `json:"compensation"`
	AddlWithheld Amount `json:"addlWithheld"`
}

// IRAFacts are one person's IRA facts for Forms 8606 and 5329. Contributions
// for the year come from Input.Adjustments.IRA.
type IRAFacts struct {
	Owner Owner `json:"owner"`
	// Basis: after-tax money in traditional IRAs at the end of last year
	// (last year's Form 8606 line 14; this year's line 2).
	Basis Amount `json:"basis"`
	// ContributionsAfterYearEnd: the part of this year's traditional IRA
	// contributions made from January 1 to April 15 of next year (line 4).
	ContributionsAfterYearEnd Amount `json:"contributionsAfterYearEnd"`
	// YearEndValue: the value of all traditional, SEP and SIMPLE IRAs on
	// December 31 plus outstanding rollovers (line 6).
	YearEndValue Amount `json:"yearEndValue"`
	// RothBasis: regular Roth IRA contributions not yet taken out at the end
	// of last year (line 22 before this year's contributions).
	RothBasis Amount `json:"rothBasis"`
	// RothConversionBasis: conversions and plan rollovers to Roth IRAs not
	// yet taken out at the end of last year (line 24 before this year's
	// conversions).
	RothConversionBasis Amount `json:"rothConversionBasis"`
	// Conversions: the conversions of earlier years still in the Roth IRAs,
	// with the part that was taxed when converted, for the Form 5329 line 1
	// recapture of the last five years. Conversion basis not listed here is
	// treated as older than five years.
	Conversions []ConversionYear `json:"conversions,omitempty"`
	// FirstRothYear: the first year a Roth IRA contribution or conversion was
	// made for the person (0 when not known). From five years on, a code T
	// payout is a qualified, tax-free distribution.
	FirstRothYear int `json:"firstRothYear,omitempty"`
	// FirstHomeExpenses: qualified first-time homebuyer expenses paid with a
	// Roth IRA payout (Form 8606 line 20); FirstHomeUsed: the part of the
	// $10,000 lifetime limit used in earlier years.
	FirstHomeExpenses Amount `json:"firstHomeExpenses"`
	FirstHomeUsed     Amount `json:"firstHomeUsed"`

	// Form 5329 Parts III, IV and VII: excess contributions carried from
	// last year's Form 5329 (lines 9, 18 and 42), excess contributions for
	// this year taken out with their earnings by the due date (they then do
	// not count), prior-year excess traditional contributions taken out this
	// year (line 12), and the year-end values that cap the tax. A Form 1099-R
	// with code 8 (J8 for a Roth IRA) shows a contribution taken back this
	// year (box 1 less box 2a); SerieX uses the larger of that and the amount
	// entered, so enter here the total taken back for this year, including a
	// return made next year by the due date. Contributions taken back count
	// as never made on Forms 8606 and 5329.
	PriorExcessTraditional          Amount `json:"priorExcessTraditional"`
	PriorExcessTraditionalWithdrawn Amount `json:"priorExcessTraditionalWithdrawn"`
	ExcessTraditionalWithdrawn      Amount `json:"excessTraditionalWithdrawn"`
	PriorExcessRoth                 Amount `json:"priorExcessRoth"`
	ExcessRothWithdrawn             Amount `json:"excessRothWithdrawn"`
	RothValue                       Amount `json:"rothValue"` // Roth IRAs on Dec 31, with this year's contributions made later
	PriorExcessHSA                  Amount `json:"priorExcessHSA"`
	ExcessHSAWithdrawn              Amount `json:"excessHSAWithdrawn"`
	HSAValue                        Amount `json:"hsaValue"` // HSAs on Dec 31, with this year's contributions made later

	// Form 5329 Part IX: PriorYearEndValue is the traditional IRAs' value on
	// December 31 of last year, which sets the required distribution;
	// RequiredDistribution is the custodian's figure when known (it replaces
	// SerieX's); DeferredFirstRMD is last year's first required distribution,
	// put off to April 1 of this year; RMDCorrected says a missed amount was
	// taken within the correction window (10% instead of 25%).
	PriorYearEndValue    Amount `json:"priorYearEndValue"`
	RequiredDistribution Amount `json:"requiredDistribution"`
	DeferredFirstRMD     Amount `json:"deferredFirstRMD"`
	RMDCorrected         bool   `json:"rmdCorrected,omitempty"`
}

// ConversionYear is what is left in the Roth IRAs of one earlier year's
// conversions: the part taxed when converted (that year's Form 8606 line 18)
// and the part that was not (line 17).
type ConversionYear struct {
	Year       int    `json:"year"`
	Taxable    Amount `json:"taxable"`
	Nontaxable Amount `json:"nontaxable"`
}

// PayoutFacts adds what a Form 1099-R does not show (Input.Retirement[Index]).
type PayoutFacts struct {
	Index int `json:"index"`
	// ConvertedToRoth: the part of a traditional IRA payout moved into a Roth
	// IRA (Form 8606 lines 8 and 16).
	ConvertedToRoth Amount `json:"convertedToRoth"`
	// HSAFunding: the part moved to a health savings account as the one-time
	// qualified HSA funding distribution (not taxed; "HFD" on line 4c).
	HSAFunding Amount `json:"hsaFunding"`
	// ExceptionCode and ExceptionAmount: the exception to the 10% additional
	// tax (Form 5329 line 2, numbers 01-23, and 24 from 2026) and the part of
	// the payout it covers; zero with a code means all of its taxable part.
	ExceptionCode   string `json:"exceptionCode,omitempty"`
	ExceptionAmount Amount `json:"exceptionAmount"`
}

// Exceptions to the 10% additional tax that apply only to workplace plans or
// only to IRAs (Instructions for Form 5329, line 2). An IRA payout with one of
// the first is refused as an input error.
var (
	exceptionPlanOnly = map[string]bool{"01": true, "06": true, "24": true}
	exceptionIRAOnly  = map[string]bool{"07": true, "08": true, "09": true}
)

// exceptionPlanOnlyNoted are the other exceptions for workplace plans and
// annuity contracts only (section 457 plans, a pre-1986 election, stock
// dividends, investment in an annuity before August 14, 1982, federal phased
// retirement, automatic enrollment withdrawals). The documents let an IRA
// payout carry them, so the return is not refused: Form 5329 leaves them
// out of line 2 for an IRA payout, with a note.
var exceptionPlanOnlyNoted = map[string]bool{"13": true, "14": true, "15": true, "16": true, "17": true, "18": true}

// validOtherTaxForms checks Input.OtherTaxForms; the first form module that
// runs calls it, so a bad value stops the return with its field path.
func (r *ret) validOtherTaxForms() error {
	o := &r.in.OtherTaxForms
	base := "otherTaxForms."
	bad := func(field, format string, a ...any) error {
		return &InputError{Field: base + field, Msg: fmt.Sprintf(format, a...)}
	}
	owner := func(field string, ow Owner) error {
		switch ow {
		case Taxpayer, "":
			return nil
		case Spouse:
			if r.st != taxdata.MFJ {
				return bad(field, "only a joint return includes the spouse's items")
			}
			return nil
		}
		return bad(field, "unknown owner %q (use taxpayer or spouse)", ow)
	}
	nonNeg := func(field string, a Amount) error {
		if a.Cents < 0 {
			return bad(field, "cannot be negative")
		}
		return nil
	}
	seen := map[string]bool{}
	for i, l := range o.AMT.Lines {
		k := strings.ToLower(strings.TrimSpace(l.Line))
		if _, ok := amtEnteredLines[k]; !ok {
			return bad(fmt.Sprintf("amt.lines[%d].line", i), "Form 6251 line %q is figured by SerieX or does not exist; enter lines 2c, 2d, 2f, 2j, 2k, 2l to 2t or 3", l.Line)
		}
		if seen[k] {
			return bad(fmt.Sprintf("amt.lines[%d].line", i), "line %s is listed twice", k)
		}
		seen[k] = true
		if (k == "2f" || k == "2s") && l.Amount.Cents > 0 {
			return bad(fmt.Sprintf("amt.lines[%d].amount", i), "line %s lowers income for the alternative minimum tax: enter it as a negative amount", k)
		}
	}
	for field, a := range map[string]Amount{"amt.isoSpread": o.AMT.ISOSpread, "amt.qsbsExcludedGain": o.AMT.QSBSExcludedGain,
		"amt.otherTaxRefunds": o.AMT.OtherTaxRefunds, "amt.foreignTaxCredit": o.AMT.ForeignTaxCredit,
		"niit.stateTaxShare": o.NIIT.StateTaxShare, "medicare.unreportedTips": o.Medicare.UnreportedTips} {
		if err := nonNeg(field, a); err != nil {
			return err
		}
	}
	seen = map[string]bool{}
	for i, l := range o.NIIT.Lines {
		k := strings.ToLower(strings.TrimSpace(l.Line))
		if _, ok := niitEnteredLines[k]; !ok {
			return bad(fmt.Sprintf("niit.lines[%d].line", i), "Form 8960 line %q is figured by SerieX or does not exist; enter lines 4b, 5b, 5c, 6, 7, 9c or 10", l.Line)
		}
		if seen[k] {
			return bad(fmt.Sprintf("niit.lines[%d].line", i), "line %s is listed twice", k)
		}
		seen[k] = true
		if (k == "9c" || k == "10") && l.Amount.Cents < 0 {
			return bad(fmt.Sprintf("niit.lines[%d].amount", i), "line %s is a deduction: enter it as a positive amount", k)
		}
	}
	for i, x := range o.Medicare.RRTA {
		p := fmt.Sprintf("medicare.rrta[%d].", i)
		if err := owner(p+"owner", x.Owner); err != nil {
			return err
		}
		if err := nonNeg(p+"compensation", x.Compensation); err != nil {
			return err
		}
		if err := nonNeg(p+"addlWithheld", x.AddlWithheld); err != nil {
			return err
		}
	}
	owners := map[Owner]bool{}
	for i, x := range o.IRAs {
		p := fmt.Sprintf("iras[%d].", i)
		if err := owner(p+"owner", x.Owner); err != nil {
			return err
		}
		ow := ownerOf(x.Owner)
		if owners[ow] {
			return bad(p+"owner", "%s has two entries; give each person one", r.name(ow))
		}
		owners[ow] = true
		for field, a := range map[string]Amount{"basis": x.Basis, "contributionsAfterYearEnd": x.ContributionsAfterYearEnd, "yearEndValue": x.YearEndValue,
			"rothBasis": x.RothBasis, "rothConversionBasis": x.RothConversionBasis, "firstHomeExpenses": x.FirstHomeExpenses, "firstHomeUsed": x.FirstHomeUsed,
			"priorExcessTraditional": x.PriorExcessTraditional, "priorExcessTraditionalWithdrawn": x.PriorExcessTraditionalWithdrawn,
			"excessTraditionalWithdrawn": x.ExcessTraditionalWithdrawn, "priorExcessRoth": x.PriorExcessRoth, "excessRothWithdrawn": x.ExcessRothWithdrawn,
			"rothValue": x.RothValue, "priorExcessHSA": x.PriorExcessHSA, "excessHSAWithdrawn": x.ExcessHSAWithdrawn, "hsaValue": x.HSAValue,
			"priorYearEndValue": x.PriorYearEndValue, "requiredDistribution": x.RequiredDistribution, "deferredFirstRMD": x.DeferredFirstRMD} {
			if err := nonNeg(p+field, a); err != nil {
				return err
			}
		}
		if x.FirstHomeUsed.Cents > 1000000 {
			return bad(p+"firstHomeUsed", "the first-home limit is $10,000 for life")
		}
		if x.FirstRothYear != 0 && (x.FirstRothYear < 1998 || x.FirstRothYear > r.year) {
			return bad(p+"firstRothYear", "Roth IRAs started in 1998; the year must be from 1998 to %d", r.year)
		}
		for j, c := range x.Conversions {
			q := fmt.Sprintf("%sconversions[%d].", p, j)
			if c.Year < 1998 || c.Year >= r.year {
				return bad(q+"year", "list conversions of earlier years (1998 to %d); this year's come from the payouts", r.year-1)
			}
			if j > 0 && c.Year <= x.Conversions[j-1].Year {
				return bad(q+"year", "list each year once, oldest first")
			}
			if err := nonNeg(q+"taxable", c.Taxable); err != nil {
				return err
			}
			if err := nonNeg(q+"nontaxable", c.Nontaxable); err != nil {
				return err
			}
		}
	}
	idx := map[int]bool{}
	for i, x := range o.Payouts {
		p := fmt.Sprintf("payouts[%d].", i)
		if x.Index < 0 || x.Index >= len(r.in.Retirement) {
			return bad(p+"index", "there is no Form 1099-R at position %d (the return has %d)", x.Index, len(r.in.Retirement))
		}
		if idx[x.Index] {
			return bad(p+"index", "Form 1099-R %d has two entries", x.Index)
		}
		idx[x.Index] = true
		for field, a := range map[string]Amount{"convertedToRoth": x.ConvertedToRoth, "hsaFunding": x.HSAFunding, "exceptionAmount": x.ExceptionAmount} {
			if err := nonNeg(p+field, a); err != nil {
				return err
			}
		}
		d := r.in.Retirement[x.Index]
		kind := classifyPayout(d)
		if (x.ConvertedToRoth.Cents > 0 || x.HSAFunding.Cents > 0) && kind != payoutTraditional {
			return bad(p+"convertedToRoth", "only a traditional, SEP or SIMPLE IRA payout can be converted to a Roth IRA or moved to an HSA")
		}
		used := rolledOver(d) + d.QCD.Cents + x.ConvertedToRoth.Cents + x.HSAFunding.Cents
		if used > d.Gross.Cents {
			return bad(p+"convertedToRoth", "the amounts rolled over, given to charity, converted and moved to an HSA are more than box 1 (%s)", moneyText(d.Gross.Cents))
		}
		if x.ExceptionCode != "" {
			c := x.ExceptionCode
			n := 0
			if len(c) == 2 {
				fmt.Sscanf(c, "%d", &n)
			}
			maxCode := 23
			if r.y26() {
				maxCode = 24
			}
			if n < 1 || n > maxCode || len(c) != 2 {
				return bad(p+"exceptionCode", "unknown exception number %q (use 01 to %02d from the Instructions for Form 5329)", c, maxCode)
			}
			if exceptionPlanOnly[c] && kind != payoutPlan {
				return bad(p+"exceptionCode", "exception %s applies only to workplace plans, not to IRAs", c)
			}
			if exceptionIRAOnly[c] && kind == payoutPlan {
				return bad(p+"exceptionCode", "exception %s applies only to IRAs", c)
			}
		}
	}
	return nil
}

// iraFacts returns a person's IRA facts (zero when none were entered).
func (r *ret) iraFacts(o Owner) IRAFacts {
	for _, x := range r.in.OtherTaxForms.IRAs {
		if ownerOf(x.Owner) == o {
			return x
		}
	}
	return IRAFacts{Owner: o}
}

// payoutFacts returns the extra facts of Input.Retirement[i].
func (r *ret) payoutFacts(i int) PayoutFacts {
	for _, x := range r.in.OtherTaxForms.Payouts {
		if x.Index == i {
			return x
		}
	}
	return PayoutFacts{Index: i}
}

type payoutKind int

const (
	payoutPlan        payoutKind = iota // pension, annuity or workplace plan (lines 5a and 5b)
	payoutTraditional                   // traditional, SEP or SIMPLE IRA (lines 4a and 4b)
	payoutRoth                          // Roth IRA: codes J, Q and T (lines 4a and 4b)
)

// classifyPayout sorts a Form 1099-R. Codes J, Q and T are used only for
// Roth IRAs, whose payers leave the IRA/SEP/SIMPLE box empty (Instructions
// for Forms 1099-R and 5498, box 7).
func classifyPayout(d Retirement) payoutKind {
	codes := strings.ToUpper(d.Codes)
	switch {
	case hasCode(codes, "J") || hasCode(codes, "Q") || hasCode(codes, "T"):
		return payoutRoth
	case d.IRA:
		return payoutTraditional
	}
	return payoutPlan
}

// rolledOver is the part of a payout rolled over: a direct rollover (code G
// or H) in full unless the entry says less.
func rolledOver(d Retirement) int64 {
	codes := strings.ToUpper(d.Codes)
	if (hasCode(codes, "G") || hasCode(codes, "H")) && d.RolledOver.Cents == 0 {
		return d.Gross.Cents
	}
	return d.RolledOver.Cents
}

// dropForm removes a form instance a module made but does not need, so it
// does not show up as an unused form.
func (r *ret) dropForm(f *Form) {
	for i, x := range r.forms {
		if x == f {
			r.forms = append(r.forms[:i], r.forms[i+1:]...)
			delete(r.attached, f)
			return
		}
	}
}

// owners lists the people of the return.
func (r *ret) owners() []Owner {
	if r.joint() {
		return []Owner{Taxpayer, Spouse}
	}
	return []Owner{Taxpayer}
}

// reachedAgeBy reports whether a person born on birth is at least years and
// months old on the date (false when the birth date is unknown).
func reachedAgeBy(birth string, years, months int, on time.Time) bool {
	b, err := time.Parse(time.DateOnly, birth)
	if err != nil {
		return false
	}
	return !b.AddDate(years, months, 0).After(on)
}

// formInstr names the instructions of a form for the year. The 2026 drafts
// exist for Forms 8606, 5329, 8959 and 8960; for Form 6251 the 2025
// instructions are the latest published.
func (r *ret) formInstr(form, what string) string {
	switch {
	case r.year == 2025:
		return "2025 Instructions for " + form + ", " + what
	case form == "Form 6251":
		return r.iref("Instructions for Form 6251, " + what)
	case r.year == 2026:
		return "2026 Instructions for " + form + " (IRS draft), " + what
	}
	return fmt.Sprintf("2026 Instructions for %s (IRS draft), %s; assumed unchanged for %d", form, what, r.year)
}

// mulRate returns cents times a rate, rounded half away from zero.
func mulRate(cents int64, rt taxdata.Rate) int64 { return rt.Mul(cents) }

// pctText writes a rate as a percent for the explanations ("3.8%", "50%",
// "1.45%"), or as a fraction when it has no short decimal ("2/37").
func pctText(rt taxdata.Rate) string {
	if rt.Den == 0 {
		return "0%"
	}
	n := rt.Num * 1000000 // the percent with four decimals
	if n%rt.Den != 0 {
		return rt.String()
	}
	v := n / rt.Den
	s := fmt.Sprint(v / 10000)
	if frac := v % 10000; frac != 0 {
		s += strings.TrimRight(fmt.Sprintf(".%04d", frac), "0")
	}
	return s + "%"
}

// dollarsText writes whole dollars with thousands separators.
func dollarsText(d int64) string {
	neg := d < 0
	if neg {
		d = -d
	}
	s := fmt.Sprint(d)
	for i := len(s) - 3; i > 0; i -= 3 {
		s = s[:i] + "," + s[i:]
	}
	if neg {
		return "-$" + s
	}
	return "$" + s
}

// moneyText writes cents as dollars and cents with thousands separators
// ("$500,000.00").
func moneyText(c int64) string {
	sign := ""
	if c < 0 {
		sign, c = "-", -c
	}
	return sign + dollarsText(c/100) + fmt.Sprintf(".%02d", c%100)
}

// capFirst starts a sentence with a capital letter (a person's name falls
// back to "taxpayer" or "spouse").
func capFirst(s string) string {
	first, n := utf8.DecodeRuneInString(s)
	if n == 0 {
		return s
	}
	return string(unicode.ToUpper(first)) + s[n:]
}

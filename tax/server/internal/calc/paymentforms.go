package calc

import (
	"fmt"
	"strings"
	"time"
)

// PaymentForms is the input of the forms about money paid in and out during
// the year that have a module of their own: Form 8889 (health savings
// accounts, form8889.go), Forms 2210 and 1040-ES (estimated tax, form2210.go
// and form1040es.go), Form 4868 (more time to file, form4868.go), Form 1040-V
// (payment voucher, form1040v.go) and Form 8283 Section A (gifts of property,
// form8283.go). Their amounts and due dates are in paymentforms_amounts.go.
type PaymentForms struct {
	// HSA holds each person's health savings account facts: one Form 8889
	// per person with an account (Forms 1099-SA, 5498-SA, Details).
	HSA []HSAPerson `json:"hsa,omitempty"`
	// Estimated holds the year's estimated tax payments with their dates.
	Estimated EstimatedTax `json:"estimated"`
	// Prior is last year's return as the estimated tax rules read it ("Last
	// year in 8 numbers"); nil when it is not known.
	Prior *PriorYearTax `json:"prior,omitempty"`
	// Extension is Form 4868.
	Extension Extension `json:"extension"`
	// VoucherAmount is what will be paid with Form 1040-V; nil means the
	// amount owed (Form 1040 line 37).
	VoucherAmount *Amount `json:"voucherAmount,omitempty"`
	// NoncashGifts are gifts of goods or stock, described for Form 8283
	// Section A. Their values must also be in Itemized.Charity by limit.
	NoncashGifts []NoncashGift `json:"noncashGifts,omitempty"`
	// AsOf is the day the return or plan is figured (YYYY-MM-DD). Estimated
	// tax installments due before it are past: no voucher is made for them,
	// and payments dated after it are left out of the voucher amounts. Empty
	// means the return is figured after the year: none of this year's
	// installments is ahead, all of next year's are.
	AsOf string `json:"asOf,omitempty"`
	// FiledDate is the day the return is (or will be) filed with its balance
	// paid (YYYY-MM-DD); empty means by the due date. Filing and paying in
	// full by the end of January takes the place of the January installment.
	FiledDate string `json:"filedDate,omitempty"`
}

// HSAPerson is one person's health savings account facts for the year.
type HSAPerson struct {
	Owner Owner `json:"owner"`
	// Coverage is the high-deductible health plan coverage on the first day
	// of each month, January first: "none", "self" or "family". Empty means
	// not entered; the calculator then assumes self-only coverage all year
	// and says so.
	Coverage []string `json:"coverage,omitempty"`
	// MedicareStart is the day Medicare coverage began (YYYY-MM-DD): from the
	// first month that starts on or after it, no contribution counts.
	MedicareStart string `json:"medicareStart,omitempty"`
	// Disabled (IRC 72(m)(7)): distributions escape the additional 20% tax
	// and leaving a testing period costs nothing.
	Disabled bool `json:"disabled,omitempty"`
	// Contributions made directly for the year, not through payroll (Form
	// 8889 line 2), including those made by the April due date of the next
	// year. Payroll contributions are W-2 box 12 code W.
	Contributions Amount `json:"contributions"`
	// EmployerForLastYear: part of this year's W-2 code W that was for last
	// year; EmployerAfterYear: employer contributions for this year made next
	// year (Employer Contribution Worksheet lines 2 and 4).
	EmployerForLastYear Amount `json:"employerForLastYear"`
	EmployerAfterYear   Amount `json:"employerAfterYear"`
	// ArcherMSA: contributions to Archer MSAs for the year (line 4).
	ArcherMSA Amount `json:"archerMSA"`
	// FundingDistribution: money moved from an IRA to the account (line 10).
	FundingDistribution Amount `json:"fundingDistribution"`
	// FamilyShare: for a married couple who both have an account and family
	// coverage, this person's share of the family limit in percent (line 6).
	// Nil divides it equally, shifted so that neither spouse has an excess
	// while the other has room (the spouses may agree on any division).
	FamilyShare *int `json:"familyShare,omitempty"`
	// ExcessEmployerInWages: the employer already included its contributions
	// over the limit in W-2 box 1, so they are not added to income again.
	// Last year's excess contributions and this year's excess taken out by
	// the due date are Form 5329 facts (OtherTaxForms.IRAs, PriorExcessHSA
	// and ExcessHSAWithdrawn); Form 8889 line 13 reads the first.
	ExcessEmployerInWages bool `json:"excessEmployerInWages,omitempty"`
	// Distributions are the person's Forms 1099-SA from health savings
	// accounts: from their own account, or from one they received when its
	// owner died (HSADistribution.Beneficiary). A payout to the estate of a
	// person on this return, the decedent's final return, goes with that
	// person. Archer and Medicare Advantage MSAs need Form 8853, which is not
	// covered.
	Distributions []HSADistribution `json:"distributions,omitempty"`
	// LastMonthRuleIncome and FundingDistributionIncome are amounts that
	// become income because the person stopped being eligible during a
	// testing period for a reason other than death or disability (Form 8889
	// lines 18 and 19).
	LastMonthRuleIncome       Amount `json:"lastMonthRuleIncome"`
	FundingDistributionIncome Amount `json:"fundingDistributionIncome"`
}

// HSADistribution is one Form 1099-SA.
type HSADistribution struct {
	Payer string `json:"payer,omitempty"`
	Gross Amount `json:"gross"` // box 1
	// EarningsOnExcess (box 2): earnings on excess contributions taken out;
	// they are other income this year.
	EarningsOnExcess Amount `json:"earningsOnExcess"`
	// Code (box 3, Instructions for Forms 1099-SA and 5498-SA): "1" normal,
	// "2" excess contributions, "3" disability, "4" a payout after the
	// owner's death made in the year of death (to any beneficiary, the
	// surviving spouse included) or to the estate later, "5" prohibited
	// transaction, "6" a payout after the year of death to a beneficiary
	// other than the spouse or the estate.
	Code string `json:"code"`
	// DeathValue (box 4): the account's value on the date of death; after
	// the year of death, less the decedent's medical costs paid from it
	// within a year.
	DeathValue Amount `json:"deathValue"`
	// Beneficiary, for a payout after the owner's death (code 4): who
	// received the account, BeneficiarySpouse (the surviving spouse, who
	// becomes its owner), BeneficiaryOther (another person) or
	// BeneficiaryEstate (the decedent's estate). Empty means the surviving
	// spouse when someone on this married return died during the year, and
	// another person otherwise. Code 6 always means another person.
	Beneficiary string `json:"beneficiary,omitempty"`
	// Medical: qualified medical costs paid with it (line 15); for an
	// account received from someone other than a spouse, the decedent's
	// medical costs paid within a year after the death. RolledOver: put
	// back into an HSA within 60 days (line 14b).
	Medical    Amount `json:"medical"`
	RolledOver Amount `json:"rolledOver"`
}

// EstimatedTax holds the year's estimated tax payments.
type EstimatedTax struct {
	// Payments are the estimated tax payments for the year with their dates
	// (paid, or planned in a plan). With AppliedFromPriorYear they add up to
	// Form 1040 line 26 (Payments.Estimated).
	Payments []DatedPayment `json:"payments,omitempty"`
	// AppliedFromPriorYear is last year's overpayment applied to this year;
	// it counts as paid on the first installment date.
	AppliedFromPriorYear Amount `json:"appliedFromPriorYear"`
	// Waiver asks the IRS to waive the penalty: "all" (Form 2210 box A) or
	// "part" (box B, WaiverAmount), for a casualty, a disaster, or retiring
	// at 62 or older or becoming disabled with a reasonable cause.
	Waiver       string `json:"waiver,omitempty"`
	WaiverAmount Amount `json:"waiverAmount"`
	// NextYearWithholding is the federal tax expected to be withheld next
	// year; nil assumes the same as this year.
	NextYearWithholding *Amount `json:"nextYearWithholding,omitempty"`
}

// DatedPayment is one payment with its date (YYYY-MM-DD).
type DatedPayment struct {
	Date   string `json:"date"`
	Amount Amount `json:"amount"`
}

// PriorYearTax is last year's return as the estimated tax rules read it.
type PriorYearTax struct {
	// Tax is last year's tax as Form 2210 line 8 and Form 1040-ES line 12b
	// count it: total tax (Form 1040 line 24) less the social security and
	// Medicare tax on unreported tips and wages, the excise taxes on excess
	// contributions and accumulations, the taxes the 1040-ES instructions say
	// may wait for the return, and the refundable credits. Filing jointly now
	// but not last year: both spouses' taxes added.
	Tax Amount `json:"tax"`
	AGI Amount `json:"agi"` // last year's adjusted gross income
	// NoFullYearReturn: no return was filed for last year, or it covered
	// less than 12 months, so only this year's 90% rule applies.
	NoFullYearReturn bool `json:"noFullYearReturn,omitempty"`
	// Joint: last year's return was a joint return (Form 2210 box E).
	Joint bool `json:"joint,omitempty"`
}

// Extension is Form 4868, more time to file.
type Extension struct {
	Request bool `json:"request,omitempty"` // make Form 4868
	// Paying is the amount sent with Form 4868 (line 7); nil pays the
	// balance due (line 6).
	Paying       *Amount `json:"paying,omitempty"`
	OutOfCountry bool    `json:"outOfCountry,omitempty"` // line 8
	Disaster     bool    `json:"disaster,omitempty"`     // line 10 (from the 2026 form)
}

// NoncashGift is one gift of goods or stock (a Form 8283 Section A row).
type NoncashGift struct {
	Owner        Owner  `json:"owner,omitempty"`
	Donee        string `json:"donee"`
	DoneeAddress string `json:"doneeAddress,omitempty"`
	Description  string `json:"description"` // with its condition; for a vehicle the year, make, model and mileage
	Vehicle      bool   `json:"vehicle,omitempty"`
	VIN          string `json:"vin,omitempty"`
	Date         string `json:"date"`                  // YYYY-MM-DD
	Acquired     string `json:"acquired,omitempty"`    // YYYY-MM-DD, YYYY-MM or "various"
	HowAcquired  string `json:"howAcquired,omitempty"` // purchase, gift, inheritance, exchange
	Cost         Amount `json:"cost"`                  // donor's cost or adjusted basis
	Value        Amount `json:"value"`                 // fair market value, the amount deducted
	Method       string `json:"method,omitempty"`      // how the value was found
	// PubliclyTraded securities and vehicles the charity sold (deduction
	// limited to the gross proceeds on Form 1098-C) go in Section A at any
	// value; other items over $5,000 need Section B and an appraisal.
	PubliclyTraded bool `json:"publiclyTraded,omitempty"`
	SoldByCharity  bool `json:"soldByCharity,omitempty"`
	// Group names a kind of similar items (books, clothing, paintings):
	// gifts with the same group are added up, across every charity, for the
	// $5,000 test of Section B. Empty means an item of its own.
	Group string `json:"group,omitempty"`
}

// Coverage words.
const (
	CoverageNone   = "none"
	CoverageSelf   = "self"
	CoverageFamily = "family"
)

// Beneficiary words: who received a health savings account when its owner
// died.
const (
	BeneficiarySpouse = "spouse"
	BeneficiaryOther  = "other"
	BeneficiaryEstate = "estate"
)

// payNamed is an input amount with its JSON name, for the input check.
type payNamed struct {
	name string
	a    Amount
}

// payState is what the payment-form modules share within one return.
type payState struct {
	err error      // the input check, made once
	hsa []*hsaForm // Form 8889 per person, taxpayer first
}

// The core writes the return lines that Forms 8889 and 2210 feed (Schedule
// 1 lines 8f and 13, Schedule 2 lines 17c and 17d, Form 1040 line 38) in
// words only; payLinks names each person's form line among their inputs so
// the trace reaches the documents behind them. It runs last and fills only
// a line that has no inputs yet.
func init() { register(SlotAfterReturn, "f8889", payLinks) }

func payLinks(r *ret) error {
	link := func(f *Form, key string, ins []ExplainInput) {
		e, ok := f.Explain[key]
		if !ok || len(e.Inputs) > 0 || len(ins) == 0 {
			return
		}
		e.Inputs = ins
		f.Explain[key] = e
	}
	if r.pay != nil {
		var l8f, l13, l17c, l17d []ExplainInput
		add := func(list *[]ExplainInput, h *hsaForm, line string, d int64) {
			if d != 0 {
				*list = append(*list, ln("Form 8889 line "+line+", "+r.name(h.owner), payLineRef(h.form, line), d))
			}
		}
		for _, h := range r.pay.hsa {
			if h.form == nil || !r.attached[h.form] {
				continue
			}
			add(&l8f, h, "16", h.l16)
			add(&l8f, h, "20", h.l20)
			add(&l13, h, "13", h.l13)
			add(&l17c, h, "17b", h.l17b)
			add(&l17d, h, "21", h.l21)
		}
		link(r.s1, "8f", l8f)
		link(r.s1, "13", l13)
		link(r.s2, r.pick("17c", "13c"), l17c)
		link(r.s2, r.pick("17d", "13d"), l17d)
	}
	if r.penalty != 0 {
		link(r.f1040, "38", []ExplainInput{ln("Form 2210 line 19", "f2210:19", r.penalty)})
	}
	return nil
}

// payLineRef names a line of one form instance the way the result's trace
// does: "f8889@spouse:13", "f8283#1:1.rowA.h"; a plain "f2210:19" for a form
// with one copy and no owner.
func payLineRef(f *Form, key string) string {
	ref := f.ID
	if f.Copy > 0 {
		ref += fmt.Sprintf("#%d", f.Copy)
	}
	if f.Owner != "" {
		ref += "@" + f.Owner
	}
	return ref + ":" + key
}

// payMoney writes whole dollars for a sentence: 8750 -> "$8,750".
func payMoney(d int64) string {
	sign := ""
	if d < 0 {
		sign, d = "-", -d
	}
	s := fmt.Sprint(d)
	for i := len(s) - 3; i > 0; i -= 3 {
		s = s[:i] + "," + s[i:]
	}
	return sign + "$" + s
}

// payForms returns the shared state, checking the input the first time.
func (r *ret) payForms() (*payState, error) {
	if r.pay == nil {
		r.pay = &payState{}
		r.pay.err = r.validatePaymentForms()
	}
	return r.pay, r.pay.err
}

// validatePaymentForms checks the PaymentForms input.
func (r *ret) validatePaymentForms() error {
	pf := &r.in.PaymentForms
	bad := func(field, msg string) error { return &InputError{Field: "paymentForms." + field, Msg: msg} }
	date := func(field, s string) error {
		if s == "" {
			return nil
		}
		if _, err := payParseDay(s); err != nil {
			return bad(field, fmt.Sprintf("invalid date %q (use YYYY-MM-DD)", s))
		}
		return nil
	}
	// negative names the first amount below zero, in a fixed order, so the
	// same input always names the same field.
	negative := func(prefix string, amounts []payNamed) error {
		for _, x := range amounts {
			if x.a.Cents < 0 {
				return bad(prefix+"."+x.name, "can't be negative")
			}
		}
		return nil
	}
	for _, d := range []struct{ field, v string }{{"asOf", pf.AsOf}, {"filedDate", pf.FiledDate}} {
		if err := date(d.field, d.v); err != nil {
			return err
		}
	}
	seen := map[Owner]bool{}
	for i, h := range pf.HSA {
		f := fmt.Sprintf("hsa[%d]", i)
		switch h.Owner {
		case Taxpayer, "":
		case Spouse:
			// A separate return may carry the spouse's account only to divide
			// the family limit (Form 8889 line 6).
			if r.st != "mfj" && r.st != "mfs" {
				return bad(f+".owner", "only a married person's return can include the spouse's health savings account")
			}
		default:
			return bad(f+".owner", fmt.Sprintf("unknown owner %q (use taxpayer or spouse)", h.Owner))
		}
		o := ownerOf(h.Owner)
		if seen[o] {
			return bad(f+".owner", "give each person's health savings account once")
		}
		seen[o] = true
		if len(h.Coverage) != 0 && len(h.Coverage) != 12 {
			return bad(f+".coverage", "give the coverage for each of the 12 months")
		}
		for m, c := range h.Coverage {
			switch c {
			case CoverageNone, CoverageSelf, CoverageFamily, "":
			default:
				return bad(fmt.Sprintf("%s.coverage[%d]", f, m), fmt.Sprintf("unknown coverage %q (use none, self or family)", c))
			}
		}
		if err := date(f+".medicareStart", h.MedicareStart); err != nil {
			return err
		}
		if h.FamilyShare != nil && (*h.FamilyShare < 0 || *h.FamilyShare > 100) {
			return bad(f+".familyShare", "the share of the family limit is a percent from 0 to 100")
		}
		if err := negative(f, []payNamed{{"contributions", h.Contributions}, {"employerForLastYear", h.EmployerForLastYear},
			{"employerAfterYear", h.EmployerAfterYear}, {"archerMSA", h.ArcherMSA}, {"fundingDistribution", h.FundingDistribution},
			{"lastMonthRuleIncome", h.LastMonthRuleIncome}, {"fundingDistributionIncome", h.FundingDistributionIncome}}); err != nil {
			return err
		}
		for j, d := range h.Distributions {
			df := fmt.Sprintf("%s.distributions[%d]", f, j)
			switch d.Code {
			case "1", "2", "3", "4", "5", "6", "":
			default:
				return bad(df+".code", fmt.Sprintf("unknown Form 1099-SA distribution code %q (use 1 to 6)", d.Code))
			}
			switch d.Beneficiary {
			case "", BeneficiarySpouse, BeneficiaryOther, BeneficiaryEstate:
			default:
				return bad(df+".beneficiary", fmt.Sprintf("unknown beneficiary %q (use spouse, other or estate)", d.Beneficiary))
			}
			if err := negative(df, []payNamed{{"gross", d.Gross}, {"earningsOnExcess", d.EarningsOnExcess}, {"deathValue", d.DeathValue}, {"medical", d.Medical}, {"rolledOver", d.RolledOver}}); err != nil {
				return err
			}
		}
	}
	for i, p := range pf.Estimated.Payments {
		f := fmt.Sprintf("estimated.payments[%d]", i)
		if p.Date == "" {
			return bad(f+".date", "the date of the payment is required")
		}
		if err := date(f+".date", p.Date); err != nil {
			return err
		}
		if p.Amount.Cents < 0 {
			return bad(f+".amount", "can't be negative")
		}
	}
	if pf.Estimated.AppliedFromPriorYear.Cents < 0 {
		return bad("estimated.appliedFromPriorYear", "can't be negative")
	}
	switch pf.Estimated.Waiver {
	case "", "all", "part":
	default:
		return bad("estimated.waiver", fmt.Sprintf("unknown waiver %q (use all or part)", pf.Estimated.Waiver))
	}
	if pf.Estimated.WaiverAmount.Cents < 0 {
		return bad("estimated.waiverAmount", "can't be negative")
	}
	if p := pf.Prior; p != nil && p.Tax.Cents < 0 {
		return bad("prior.tax", "can't be negative")
	}
	if a := pf.Extension.Paying; a != nil && a.Cents < 0 {
		return bad("extension.paying", "can't be negative")
	}
	if a := pf.VoucherAmount; a != nil && a.Cents < 0 {
		return bad("voucherAmount", "can't be negative")
	}
	for i, g := range pf.NoncashGifts {
		f := fmt.Sprintf("noncashGifts[%d]", i)
		switch g.Owner {
		case Taxpayer, "":
		case Spouse:
			if r.st != "mfj" {
				return bad(f+".owner", "only a joint return includes the spouse's items")
			}
		default:
			return bad(f+".owner", fmt.Sprintf("unknown owner %q (use taxpayer or spouse)", g.Owner))
		}
		if err := date(f+".date", g.Date); err != nil {
			return err
		}
		if a := strings.ToLower(strings.TrimSpace(g.Acquired)); a != "" && a != "various" {
			if _, err := time.Parse("2006-01", a); err != nil {
				if _, err := payParseDay(a); err != nil {
					return bad(f+".acquired", fmt.Sprintf("invalid date %q (use YYYY-MM-DD, YYYY-MM or various)", g.Acquired))
				}
			}
		}
		if err := negative(f, []payNamed{{"cost", g.Cost}, {"value", g.Value}}); err != nil {
			return err
		}
	}
	return nil
}

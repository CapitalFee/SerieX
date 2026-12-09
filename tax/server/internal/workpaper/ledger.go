package workpaper

import (
	"reflect"

	"seriextax/internal/calc"
	"seriextax/internal/model"
)

// who says whose an item is: the taxpayer, the spouse, or both (a joint
// account, a shared mortgage), with the taxpayer's share of a joint item in
// hundredths of a percent (5000 is half).
type who struct {
	owner string
	bp    int64
}

var (
	whoTaxpayer = who{owner: model.PersonTaxpayer}
	whoSpouse   = who{owner: model.PersonSpouse}
)

type tagged[T any] struct {
	w who
	v T
}

// part is one piece of a calculator amount made of several sources.
type part struct {
	w who
	a calc.Amount
}

// depItem is a dependent the household claims.
type depItem struct {
	id  string
	dep calc.Dependent
}

// ledger holds every calculator item with whose it is, so the same facts can
// be assembled into the return as filed and into two separate returns.
type ledger struct {
	taxpayer        calc.Person
	spouse          *calc.Person
	deps            []depItem
	dependentClaims map[string]string

	// Profile facts of each filer, for the separate returns.
	tpCanBeClaimed, spCanBeClaimed bool
	spouseItemizes, dualStatus     bool
	livedApartAllYear              bool
	spouseNoIncome                 bool
	declineACTC, noForeignTax      bool
	credits                        creditLedger
	electItemize                   bool
	useSalesTax                    bool
	itemizedWorksheetFactor        bool
	qofDisposed                    bool
	foreign                        calc.ForeignAccountAnswer
	otherEarnedType                string
	otherTaxesType                 string
	alimonyDate                    string

	w2s          []tagged[calc.W2]
	interest     []tagged[calc.Interest]
	dividends    []tagged[calc.Dividends]
	sales        []tagged[calc.Sale]
	retirement   []tagged[payout]
	social       []tagged[calc.SocialSecurity]
	unemployment []tagged[calc.Unemployment]
	educator     []tagged[calc.PersonAmount]
	ira          []tagged[calc.IRAContribution]
	alimonyPaid  []tagged[calc.AlimonyPayment]
	line8        []tagged[calc.LineAmount]
	adjOther     []tagged[calc.LineAmount]
	itemOther    []tagged[calc.LineAmount]
	mortgages    []tagged[calc.Mortgage]
	carLoans     []tagged[calc.CarLoan]
	overtime1099 []tagged[calc.Overtime1099]
	creditLines  []tagged[calc.LineAmount]
	businesses   []tagged[calc.Business]
	seRetirement []tagged[calc.SERetirementContribution]
	withheld1099 []tagged[calc.FormWithholding]
	iraFacts     []tagged[calc.IRAFacts]
	hsa          []tagged[calc.HSAPerson]
	dated        []tagged[calc.DatedPayment]
	noncash      []tagged[calc.NoncashGift]
	priorTax     *calc.PriorYearTax
	extension    calc.Extension
	asOf, filed  string
	otherTaxes   []tagged[calc.LineAmount]

	// sums are calculator amounts made of several sources, by name.
	sums map[string][]part
}

func newLedger() *ledger { return &ledger{sums: map[string][]part{}} }

func (l *ledger) add(name string, w who, a calc.Amount) {
	if a.Cents == 0 {
		return
	}
	l.sums[name] = append(l.sums[name], part{w: w, a: a})
}

// view is one way to assemble the ledger.
type view int

const (
	// viewReturn is the return as filed: everything on a joint return, the
	// taxpayer's items and share on a separate one, the taxpayer's items and
	// joint items in full otherwise.
	viewReturn view = iota
	viewSepTaxpayer
	viewSepSpouse
)

// take reports how much of an item a view keeps: whole (bp 10000 and not
// forSpouse), a share of a joint item, or nothing. forSpouse says the
// spouse's complement of a share. A joint item that is all the taxpayer's
// (a share of 100%) is nothing on the spouse's separate return, and one that
// is all the spouse's is nothing on the taxpayer's.
func take(w who, status string, v view) (keep bool, bp int64, forSpouse bool) {
	switch v {
	case viewReturn:
		switch status {
		case "mfj":
			return true, 10000, false
		case "mfs", "hoh":
			return take(w, status, viewSepTaxpayer)
		}
		if w.owner == model.PersonSpouse {
			return false, 0, false
		}
		return true, 10000, false
	case viewSepTaxpayer:
		switch {
		case w.owner == model.PersonTaxpayer:
			return true, 10000, false
		case w.owner == model.OwnerJoint && w.bp > 0:
			return true, min(w.bp, 10000), false
		}
		return false, 0, false
	}
	switch {
	case w.owner == model.PersonSpouse, w.owner == model.OwnerJoint && w.bp <= 0:
		return true, 10000, false
	case w.owner == model.OwnerJoint && w.bp < 10000:
		return true, w.bp, true
	}
	return false, 0, false
}

// owner is the calculator owner of an item in a view.
func owner(w who, status string, v view) calc.Owner {
	if v == viewReturn && status == "mfj" && w.owner == model.PersonSpouse {
		return calc.Spouse
	}
	return calc.Taxpayer
}

// pick keeps the items of a view, scaled to their share and with their owner set.
func pick[T any](items []tagged[T], status string, v view, setOwner func(*T, calc.Owner)) []T {
	var out []T
	for _, it := range items {
		keep, bp, sp := take(it.w, status, v)
		if !keep {
			continue
		}
		x := it.v
		if bp != 10000 {
			x = scaled(x, bp, sp)
		}
		if setOwner != nil {
			setOwner(&x, owner(it.w, status, v))
		}
		out = append(out, x)
	}
	return out
}

// sum adds the parts of a named amount a view keeps. One contributing source
// keeps its own Src; several make the sum's Src.
func (l *ledger) sum(name, status string, v view) calc.Amount {
	var total int64
	var srcs []string
	for _, p := range l.sums[name] {
		keep, bp, sp := take(p.w, status, v)
		if !keep {
			continue
		}
		c := p.a.Cents
		if bp != 10000 {
			c = shareOf(c, bp, sp)
		}
		if c == 0 {
			continue
		}
		total += c
		srcs = append(srcs, p.a.Src)
	}
	switch {
	case total == 0 && len(srcs) == 0:
		return calc.Amount{}
	case len(srcs) == 1:
		return calc.Amount{Cents: total, Src: srcs[0]}
	}
	return calc.Amount{Cents: total, Src: "sum:" + name}
}

// input assembles the calculator input of a view. deps says which separate
// return claims each dependent (nil: every dependent on the return as filed,
// and on the taxpayer's separate return).
func (l *ledger) input(year int, status string, v view, deps map[string]string) calc.Input {
	in := calc.Input{Year: year, FilingStatus: status}
	if deps == nil && (status == "mfs" || status == "hoh") {
		deps = l.dependentClaims
	}
	switch v {
	case viewReturn:
		in.Taxpayer = l.taxpayer
		if status == "mfj" || status == "mfs" {
			in.Spouse = l.spouse
		}
		in.TaxpayerCanBeClaimed, in.SpouseCanBeClaimed = l.tpCanBeClaimed, l.spCanBeClaimed
	case viewSepTaxpayer:
		in.FilingStatus = "mfs"
		in.Taxpayer, in.Spouse = l.taxpayer, l.spouse
		in.TaxpayerCanBeClaimed, in.SpouseCanBeClaimed = l.tpCanBeClaimed, l.spCanBeClaimed
	case viewSepSpouse:
		in.FilingStatus = "mfs"
		if l.spouse != nil {
			in.Taxpayer = *l.spouse
		}
		tp := l.taxpayer
		in.Spouse = &tp
		in.TaxpayerCanBeClaimed, in.SpouseCanBeClaimed = l.spCanBeClaimed, l.tpCanBeClaimed
	}
	for _, d := range l.deps {
		claim := true
		if v != viewReturn || status == "mfs" || status == "hoh" {
			want := model.PersonTaxpayer
			if v == viewSepSpouse {
				want = model.PersonSpouse
			}
			got := model.PersonTaxpayer
			if deps != nil && deps[d.id] != "" {
				got = deps[d.id]
			}
			claim = got == want
		}
		if claim {
			in.Dependents = append(in.Dependents, d.dep)
		}
	}
	if in.FilingStatus == "mfs" {
		in.SpouseItemizes = l.spouseItemizes
		in.LivedApartAllYear = l.livedApartAllYear
		in.SpouseNoIncomeNotFiling = l.spouseNoIncome && v != viewSepSpouse
	}
	in.DualStatusAlien = l.dualStatus
	in.ItemizedLimitWorksheetFactor = l.itemizedWorksheetFactor

	st := in.FilingStatus
	if v == viewReturn {
		st = status
	}
	in.W2s = pick(l.w2s, st, v, func(x *calc.W2, o calc.Owner) { x.Owner = o })
	in.Interest = pick(l.interest, st, v, func(x *calc.Interest, o calc.Owner) { x.Owner = o })
	in.Dividends = pick(l.dividends, st, v, func(x *calc.Dividends, o calc.Owner) { x.Owner = o })
	in.Sales = pick(l.sales, st, v, func(x *calc.Sale, o calc.Owner) { x.Owner = o })
	var payouts []calc.PayoutFacts
	for _, it := range l.retirement {
		keep, bp, sp := take(it.w, st, v)
		if !keep {
			continue
		}
		x := it.v
		if bp != 10000 {
			x = scaled(x, bp, sp)
		}
		x.R.Owner = owner(it.w, st, v)
		in.Retirement = append(in.Retirement, x.R)
		if x.P != (calc.PayoutFacts{}) {
			x.P.Index = len(in.Retirement) - 1
			payouts = append(payouts, x.P)
		}
	}
	in.SocialSecurity = pick(l.social, st, v, func(x *calc.SocialSecurity, o calc.Owner) { x.Owner = o })
	in.Unemployment = pick(l.unemployment, st, v, func(x *calc.Unemployment, o calc.Owner) { x.Owner = o })

	sum := func(name string) calc.Amount { return l.sum(name, st, v) }
	in.Income = calc.OtherIncome{
		HouseholdWages: sum("income.householdWages"), TipsNotOnW2: sum("income.tipsNotOnW2"),
		MedicaidWaiver: sum("income.medicaidWaiver"), OtherEarned: sum("income.otherEarned"),
		CombatPay: sum("income.combatPay"), StateRefund: sum("income.stateRefund"),
		AlimonyReceived: sum("income.alimonyReceived"), Form1099KNote: sum("income.form1099KExcluded"),
		Line8: pick(l.line8, st, v, nil),
	}
	if in.Income.OtherEarned.Cents != 0 {
		in.Income.OtherEarnedType = l.otherEarnedType
	}
	if in.Income.AlimonyReceived.Cents != 0 {
		in.Income.AlimonyDate = l.alimonyDate
	}
	in.Adjustments = calc.AdjustmentItems{
		Educator:            pick(l.educator, st, v, func(x *calc.PersonAmount, o calc.Owner) { x.Owner = o }),
		Line12:              sum("adjustments.line12"),
		MovingArmedForces:   sum("adjustments.movingArmedForces"),
		AlimonyPaid:         pick(l.alimonyPaid, st, v, nil),
		IRA:                 pick(l.ira, st, v, func(x *calc.IRAContribution, o calc.Owner) { x.Owner = o }),
		StudentLoanInterest: sum("adjustments.studentLoanInterest"),
		Other:               pick(l.adjOther, st, v, nil),
	}
	in.Schedule1A = calc.Schedule1AItems{
		Overtime1099: pick(l.overtime1099, st, v, func(x *calc.Overtime1099, o calc.Owner) { x.Owner = o }),
		CarLoans:     pick(l.carLoans, st, v, nil),
	}
	in.CapitalGains = calc.CapitalGainItems{
		ShortTermCarryover: sum("capitalGains.shortTermCarryover"),
		LongTermCarryover:  sum("capitalGains.longTermCarryover"),
		QOFDisposed:        l.qofDisposed,
	}
	in.Itemized = calc.ItemizedItems{
		Medical:             sum("itemized.medical"),
		StateLocalIncomeTax: sum("itemized.stateLocalIncomeTax"),
		SalesTax:            sum("itemized.salesTax"),
		UseSalesTax:         l.useSalesTax,
		RealEstateTax:       sum("itemized.realEstateTax"),
		PersonalPropertyTax: sum("itemized.personalPropertyTax"),
		OtherTaxes:          sum("itemized.otherTaxes"),
		Mortgages:           pick(l.mortgages, st, v, nil),
		PointsNotOn1098:     sum("itemized.pointsNotOn1098"),
		InvestmentInterest:  sum("itemized.investmentInterest"),
		Casualty:            sum("itemized.casualty"),
		GamblingLosses:      sum("itemized.gamblingLosses"),
		Other:               pick(l.itemOther, st, v, nil),
		ElectItemize:        l.electItemize,
		Charity: calc.CharityItems{
			Cash50: sum("charity.cash50"), Noncash50: sum("charity.noncash50"), CapGain50: sum("charity.capGain50"),
			Cash30: sum("charity.cash30"), Noncash30: sum("charity.noncash30"), CapGain20: sum("charity.capGain20"),
			NotForLine12f: sum("charity.notForLine12f"),
			CarryCash60:   sum("charity.carryCash60"), CarryNoncash50: sum("charity.carryNoncash50"),
			CarryCapGain30: sum("charity.carryCapGain30"), Carry30: sum("charity.carry30"), CarryCapGain20: sum("charity.carryCapGain20"),
		},
	}
	if in.Itemized.OtherTaxes.Cents != 0 {
		in.Itemized.OtherTaxesType = l.otherTaxesType
	}
	in.Credits = calc.CreditItems{Lines: pick(l.creditLines, st, v, nil), DeclineACTC: l.declineACTC, NoForeignTaxCredit: l.noForeignTax}
	in.CreditForms = l.creditForms(&in, st, v, deps)
	in.OtherTaxes = calc.OtherTaxItems{Lines: pick(l.otherTaxes, st, v, nil)}
	in.Payments = calc.PaymentItems{
		Estimated:         sum("payments.estimated"),
		OtherWithholding:  sum("payments.otherWithholding"),
		AppliedToNextYear: sum("payments.appliedToNextYear"),
		ExtensionPayment:  sum("payments.extensionPayment"),
	}
	in.ForeignAccount = l.foreign
	in.SelfEmployment = calc.SelfEmploymentItems{
		Businesses:   pick(l.businesses, st, v, func(x *calc.Business, o calc.Owner) { x.Owner = o }),
		Retirement:   pick(l.seRetirement, st, v, func(x *calc.SERetirementContribution, o calc.Owner) { x.Owner = o }),
		Withheld1099: pick(l.withheld1099, st, v, nil),
	}
	in.OtherTaxForms = calc.OtherTaxForms{
		Medicare: calc.MedicareItems{UnreportedTips: sum("otherTax.unreportedTips")},
		IRAs:     pick(l.iraFacts, st, v, func(x *calc.IRAFacts, o calc.Owner) { x.Owner = o }),
		Payouts:  payouts,
	}
	in.PaymentForms = calc.PaymentForms{
		HSA:          pick(l.hsa, st, v, func(x *calc.HSAPerson, o calc.Owner) { x.Owner = o }),
		Estimated:    calc.EstimatedTax{Payments: pick(l.dated, st, v, nil), AppliedFromPriorYear: sum("estimated.applied")},
		Prior:        l.priorTax,
		Extension:    l.extension,
		NoncashGifts: pick(l.noncash, st, v, func(x *calc.NoncashGift, o calc.Owner) { x.Owner = o }),
		AsOf:         l.asOf,
		FiledDate:    l.filed,
	}
	return in
}

// payout is a Form 1099-R with what it doesn't show (Forms 8606 and 5329).
type payout struct {
	R calc.Retirement
	P calc.PayoutFacts
}

// separate assembles the two separate returns of a married couple.
func (l *ledger) separate(year int, deps map[string]string) *Separate {
	assign := map[string]string{}
	for _, d := range l.deps {
		who := model.PersonTaxpayer
		if deps != nil && deps[d.id] == model.PersonSpouse {
			who = model.PersonSpouse
		}
		assign[d.id] = who
	}
	return &Separate{
		Taxpayer:   l.input(year, "mfs", viewSepTaxpayer, assign),
		Spouse:     l.input(year, "mfs", viewSepSpouse, assign),
		Dependents: assign,
		Notes:      []Note{},
	}
}

// SeparateReturns splits the household into two separate returns with the
// dependents claimed as deps says (dependent id -> "taxpayer" or "spouse";
// a dependent not named goes on the taxpayer's return). It returns nil when
// the household has no spouse.
func (r *Result) SeparateReturns(deps map[string]string) *Separate {
	if r.Separate == nil || r.ledger == nil {
		return nil
	}
	s := r.ledger.separate(r.Year, deps)
	s.Notes = append(s.Notes, r.Separate.Notes...)
	return s
}

// shareOf is the taxpayer's share of an amount (half away from zero), or the
// spouse's complement, so the two shares always add back to the amount.
func shareOf(c, bp int64, forSpouse bool) int64 {
	n := c * bp
	var tp int64
	if n >= 0 {
		tp = (n + 5000) / 10000
	} else {
		tp = -((-n + 5000) / 10000)
	}
	if forSpouse {
		return c - tp
	}
	return tp
}

var (
	amountType = reflect.TypeOf(calc.Amount{})
	whoType    = reflect.TypeOf(who{})
)

// whoBySrc says whose each source of the ledger is, read from the items that
// carry it, so the return as filed can list each amount with the share it
// keeps. A source no item carries (last year's tax, the extension) is
// everyone's.
func (l *ledger) whoBySrc() map[string]who {
	out := map[string]who{}
	put := func(w who) func(calc.Amount) {
		return func(a calc.Amount) {
			if a.Src == "" || a.Cents == 0 {
				return
			}
			if _, ok := out[a.Src]; !ok {
				out[a.Src] = w
			}
		}
	}
	// Every slice of tagged items: its element is {w who; v T}.
	v := reflect.ValueOf(l).Elem()
	for i := 0; i < v.NumField(); i++ {
		f := v.Field(i)
		if f.Kind() != reflect.Slice {
			continue
		}
		et := f.Type().Elem()
		if et.Kind() != reflect.Struct || et.NumField() != 2 || et.Field(0).Type != whoType {
			continue
		}
		for j := 0; j < f.Len(); j++ {
			el := f.Index(j)
			wv := el.Field(0)
			walkAmounts(el.Field(1), put(who{owner: wv.Field(0).String(), bp: wv.Field(1).Int()}))
		}
	}
	for _, parts := range l.sums {
		for _, p := range parts {
			put(p.w)(p.a)
		}
	}
	// The credit forms' items belong to one person; a dependent's go on the
	// taxpayer's return.
	personWho := func(p string) who {
		if p == model.PersonSpouse {
			return whoSpouse
		}
		return whoTaxpayer
	}
	for _, it := range l.credits.carePersons {
		walkAmounts(reflect.ValueOf(it.v), put(personWho(it.person)))
	}
	for _, it := range l.credits.students {
		walkAmounts(reflect.ValueOf(it.v), put(personWho(it.person)))
	}
	for _, it := range l.credits.children {
		walkAmounts(reflect.ValueOf(it.v), put(personWho(it.person)))
	}
	put(whoTaxpayer)(l.credits.savers.Taxpayer.ABLE)
	put(whoSpouse)(l.credits.savers.Spouse.ABLE)
	return out
}

// walkAmounts calls fn with every calculator amount inside a value.
func walkAmounts(v reflect.Value, fn func(calc.Amount)) {
	switch v.Kind() {
	case reflect.Struct:
		if v.Type() == amountType {
			fn(calc.Amount{Cents: v.FieldByName("Cents").Int(), Src: v.FieldByName("Src").String()})
			return
		}
		for i := 0; i < v.NumField(); i++ {
			if v.Type().Field(i).IsExported() {
				walkAmounts(v.Field(i), fn)
			}
		}
	case reflect.Slice:
		for i := 0; i < v.Len(); i++ {
			walkAmounts(v.Index(i), fn)
		}
	case reflect.Pointer:
		if !v.IsNil() {
			walkAmounts(v.Elem(), fn)
		}
	}
}

// scaled returns a copy of an item with every amount in it scaled to a share.
func scaled[T any](x T, bp int64, forSpouse bool) T {
	v := reflect.ValueOf(&x).Elem()
	scaleValue(v, bp, forSpouse)
	return x
}

func scaleValue(v reflect.Value, bp int64, forSpouse bool) {
	switch v.Kind() {
	case reflect.Struct:
		if v.Type() == amountType {
			c := v.FieldByName("Cents")
			c.SetInt(shareOf(c.Int(), bp, forSpouse))
			return
		}
		for i := 0; i < v.NumField(); i++ {
			if v.Type().Field(i).IsExported() {
				scaleValue(v.Field(i), bp, forSpouse)
			}
		}
	case reflect.Slice:
		if v.IsNil() {
			return
		}
		cp := reflect.MakeSlice(v.Type(), v.Len(), v.Len())
		reflect.Copy(cp, v)
		for i := 0; i < cp.Len(); i++ {
			scaleValue(cp.Index(i), bp, forSpouse)
		}
		v.Set(cp)
	case reflect.Pointer:
		if v.IsNil() {
			return
		}
		cp := reflect.New(v.Type().Elem())
		cp.Elem().Set(v.Elem())
		scaleValue(cp.Elem(), bp, forSpouse)
		v.Set(cp)
	}
}

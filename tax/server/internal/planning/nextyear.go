package planning

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"time"

	"seriextax/internal/apperr"
	"seriextax/internal/calc"
	"seriextax/internal/engine"
	"seriextax/internal/store"
	"seriextax/internal/strategies"
)

// Next year's return, for Two years (final-ux 8.3) and the optimizer's
// "Most over 2026 and 2027" answer. It starts where the timing cards of the
// Plan step start (strategies.NextYearOf, track B7b), so a card's "costs
// about $374 in 2027" and the Two years rows come from the same next year:
// the household's own next year when it has one (with the gifts planned each
// year when that year has no cash gifts yet), otherwise a copy of your
// return labeled "2027 assumes: the same income, investments and gifts as
// 2026". A copy is then moved one year on (rollOn): the year's own dates a
// year later, and what this year leaves to next year (carryovers, after-tax
// IRA money, last year's tax and income) taken from this year's result.
// Either way each year's deduction choice is figured on its own by the
// calculator.
//
// A plan reaches next year in two ways only:
//   - carryovers: what this year's result carries to next year (capital
//     losses short and long term, gifts to charity over the limits, after-tax
//     money in traditional IRAs) changes with the plan, so next year gets the
//     plan's carryovers in place of your return's;
//   - timing moves (S09, S12, S13): their Item.NextYear hook moves amounts
//     out of next year or into it, in stack order.
//
// Every other move counts for this year only: next year has your return's
// facts ("Harold's 401(k) back at $10,000").

// timingTypes are the moves that shift amounts between years (final-ux 8.3
// "Moves that shift amounts between years", and the timing cards S09, S12
// and S13 of final-ux 6).
var timingTypes = map[string]bool{"s09": true, "s12": true, "s13": true}

// isTiming reports whether an applied move shifts amounts between years.
func isTiming(it *strategies.Item) bool { return it.NextYear != nil || timingTypes[it.Type] }

// nextYear is next year's return without any plan.
type nextYear struct {
	Year int
	// Own: the household's own next year; otherwise this year moved on.
	Own  bool
	Kind string // the own year's kind ("return" or "planning")
	// Base is next year's calculator input; From is this year's result whose
	// carryovers Base already holds (your return's).
	Base calc.Input
	From *calc.Result
	// Result is Base figured.
	Result *calc.Result
	// Estimated: next year's tax amounts are SerieX estimates (2027 until
	// the IRS publishes them).
	Estimated bool
	// Gifts says that next year counts the gifts planned each year
	// (NextYearOf's words: "2027 assumes the gifts you plan each year
	// ($1,700, Planning details).").
	Gifts string
}

// loadNextYear figures next year's return for your return's run.
func loadNextYear(ctx context.Context, eng *engine.Engine, h *store.Household, base *engine.Run) (*nextYear, error) {
	ny := base.Year + 1
	env, err := strategies.NewEnv(base, base, engine.PlanBand{})
	if err != nil {
		return nil, err
	}
	start, err := strategies.NextYearOf(ctx, env)
	if err != nil {
		return nil, err
	}
	if start.Missing != "" {
		return nil, apperr.Conflict("SerieX Tax has no %d tax amounts, so it can't look at %d and %d together.", ny, base.Year, ny)
	}
	n := &nextYear{Year: start.Year, Own: start.Own, From: base.Calc, Estimated: start.Estimated, Base: start.Input, Result: start.Calc}
	if tables, err := tablesOf(ny); err == nil {
		n.Estimated = n.Estimated || tables.Status == "estimate"
	}
	if start.Own {
		y, err := h.Year(ctx, ny)
		if err != nil {
			return nil, err
		}
		n.Kind, n.Gifts = y.Kind, start.Assumes
		return n, nil
	}
	if err := rollOn(&n.Base, base.Year, base.Calc); err != nil {
		return nil, err
	}
	if n.Result, err = eng.Compute(n.Base); err != nil {
		return nil, fmt.Errorf("planning: next year from this year: %w", err)
	}
	return n, nil
}

var tablesCache sync.Map // year -> *engine.TaxTables

func tablesOf(year int) (*engine.TaxTables, error) {
	if t, ok := tablesCache.Load(year); ok {
		return t.(*engine.TaxTables), nil
	}
	t, err := engine.Tables(year)
	if err != nil {
		return nil, err
	}
	tablesCache.Store(year, t)
	return t, nil
}

// input is next year's calculator input for a plan whose this-year result is
// this: next year's own facts, the plan's carryovers in place of your
// return's, and what the plan's timing moves do to next year.
func (n *nextYear) input(this *calc.Result, items []*strategies.Item) calc.Input {
	in := engine.CloneInput(n.Base)
	if this != nil && this != n.From {
		addCarryovers(&in, n.From, this)
	}
	for _, it := range items {
		if it.Enabled && it.NextYear != nil {
			it.NextYear(&in)
		}
	}
	return in
}

// carry is one carryover line of this year's result and where next year's
// input holds it.
type carry struct {
	form, key string
	field     func(in *calc.Input) *calc.Amount
}

var carries = []carry{
	{"f1040sd", "ws.cloc.8", func(in *calc.Input) *calc.Amount { return &in.CapitalGains.ShortTermCarryover }},
	{"f1040sd", "ws.cloc.13", func(in *calc.Input) *calc.Amount { return &in.CapitalGains.LongTermCarryover }},
	{"f1040sa", "ws.charity.next.cash60", func(in *calc.Input) *calc.Amount { return &in.Itemized.Charity.CarryCash60 }},
	{"f1040sa", "ws.charity.next.noncash50", func(in *calc.Input) *calc.Amount { return &in.Itemized.Charity.CarryNoncash50 }},
	{"f1040sa", "ws.charity.next.thirty", func(in *calc.Input) *calc.Amount { return &in.Itemized.Charity.Carry30 }},
	{"f1040sa", "ws.charity.next.capgain30", func(in *calc.Input) *calc.Amount { return &in.Itemized.Charity.CarryCapGain30 }},
	{"f1040sa", "ws.charity.next.capgain20", func(in *calc.Input) *calc.Amount { return &in.Itemized.Charity.CarryCapGain20 }},
}

// carryLine reads a carryover line from a form, attached or figured only to
// compare (Schedule A when the standard deduction wins still figures what
// carries over).
func carryLine(res *calc.Result, form, key string) int64 {
	if res == nil {
		return 0
	}
	if v, ok := strategies.LineOf(res, form, "", key); ok {
		return v
	}
	return 0
}

// basisOf is the after-tax money in a filer's traditional IRAs at the end of
// the year (Form 8606 line 14), and whether the result has a Form 8606 for
// the filer.
func basisOf(res *calc.Result, owner calc.Owner) (int64, bool) {
	if res == nil {
		return 0, false
	}
	for _, f := range res.FormsOf("f8606") {
		o := calc.Owner(f.Owner)
		if o == "" {
			o = calc.Taxpayer
		}
		if o == owner {
			v, ok := f.Lines["14"]
			return v, ok
		}
	}
	return 0, false
}

// addCarryovers moves next year's carryovers by what the plan changes:
// this year's plan result against the result the input's carryovers were
// figured from.
func addCarryovers(in *calc.Input, from, this *calc.Result) {
	for _, c := range carries {
		d := carryLine(this, c.form, c.key) - carryLine(from, c.form, c.key)
		if d == 0 {
			continue
		}
		a := c.field(in)
		a.Cents = max(0, a.Cents+d*100)
		a.Src = "plan:carryover"
	}
	for _, o := range []calc.Owner{calc.Taxpayer, calc.Spouse} {
		b1, ok1 := basisOf(this, o)
		b0, ok0 := basisOf(from, o)
		if !ok1 && !ok0 {
			continue
		}
		d := b1 - b0
		if d == 0 {
			continue
		}
		idx := -1
		for i, x := range in.OtherTaxForms.IRAs {
			if x.Owner == o || (x.Owner == "" && o == calc.Taxpayer) {
				idx = i
			}
		}
		if idx < 0 {
			in.OtherTaxForms.IRAs = append(in.OtherTaxForms.IRAs, calc.IRAFacts{Owner: o})
			idx = len(in.OtherTaxForms.IRAs) - 1
		}
		b := &in.OtherTaxForms.IRAs[idx].Basis
		b.Cents = max(0, b.Cents+d*100)
		b.Src = "plan:carryover"
	}
}

// rollForward moves this year's return one year on: the same people, income,
// investments, gifts and payments, with this year's carryovers, IRA basis and
// "last year" numbers (for the safe estimated-payment amount) taken from this
// year's result, and the year's own dates (sales, estimated payments, gifts of
// property) a year later. Everyone is a year older because ages come from
// the birth dates.
func rollForward(in calc.Input, res *calc.Result) (calc.Input, error) {
	out := engine.CloneInput(in)
	out.Year = in.Year + 1
	if err := rollOn(&out, in.Year, res); err != nil {
		return calc.Input{}, err
	}
	return out, nil
}

// rollOn moves a copy of this year's return, already set to next year, one
// year on in place: see rollForward. this is this year.
func rollOn(out *calc.Input, this int, res *calc.Result) error {
	if out.Taxpayer.DeathDate != "" || (out.Spouse != nil && out.Spouse.DeathDate != "") {
		return apperr.Conflict("Two years can't assume %d from %d: someone on the %d return died during the year. Add the %d year to the household to look at it.",
			this+1, this, this, this+1)
	}
	for i := range out.Sales {
		s := &out.Sales[i]
		s.Sold = shiftMDY(s.Sold)
		s.Acquired = shiftMDY(s.Acquired)
	}
	for i := range out.PaymentForms.Estimated.Payments {
		p := &out.PaymentForms.Estimated.Payments[i]
		p.Date = shiftISO(p.Date)
	}
	for i := range out.PaymentForms.NoncashGifts {
		g := &out.PaymentForms.NoncashGifts[i]
		g.Date = shiftISO(g.Date)
		g.Acquired = shiftISO(g.Acquired)
	}
	out.PaymentForms.FiledDate = ""
	out.PaymentForms.Extension = calc.Extension{}
	out.PaymentForms.VoucherAmount = nil
	if res != nil {
		s := res.Summary
		out.PaymentForms.Prior = &calc.PriorYearTax{
			Tax: calc.Amount{Cents: max(0, s.TotalTax-s.RefundableCredits) * 100, Src: "lastyear:f1040:24"},
			AGI: calc.Amount{Cents: s.AGI * 100, Src: "lastyear:f1040:11a"}, Joint: out.FilingStatus == "mfj",
		}
		out.PaymentForms.Estimated.AppliedFromPriorYear = calc.Amount{Cents: s.AppliedToNextYear * 100, Src: "lastyear:f1040:36"}
		out.Payments.AppliedToNextYear = calc.Amount{}
		for _, c := range carries {
			a := c.field(out)
			*a = calc.Amount{Cents: carryLine(res, c.form, c.key) * 100, Src: "lastyear:" + c.form + ":" + c.key}
		}
		for _, o := range []calc.Owner{calc.Taxpayer, calc.Spouse} {
			b, ok := basisOf(res, o)
			if !ok {
				continue
			}
			idx := -1
			for i, x := range out.OtherTaxForms.IRAs {
				if x.Owner == o || (x.Owner == "" && o == calc.Taxpayer) {
					idx = i
				}
			}
			if idx < 0 {
				out.OtherTaxForms.IRAs = append(out.OtherTaxForms.IRAs, calc.IRAFacts{Owner: o})
				idx = len(out.OtherTaxForms.IRAs) - 1
			}
			out.OtherTaxForms.IRAs[idx].Basis = calc.Amount{Cents: b * 100, Src: "lastyear:f8606:14"}
		}
	}
	return nil
}

// shiftISO moves a YYYY-MM-DD date one year on (Feb 29 becomes Feb 28);
// anything else ("various", a month alone) stays.
func shiftISO(s string) string {
	t, err := time.Parse(time.DateOnly, s)
	if err != nil {
		return s
	}
	return addYear(t).Format(time.DateOnly)
}

// shiftMDY moves an MM/DD/YYYY date one year on; "VARIOUS" and "INHERITED"
// stay.
func shiftMDY(s string) string {
	t, err := time.Parse("01/02/2006", s)
	if err != nil {
		return s
	}
	return addYear(t).Format("01/02/2006")
}

func addYear(t time.Time) time.Time {
	n := t.AddDate(1, 0, 0)
	if n.Day() != t.Day() { // Feb 29 rolled into March
		n = time.Date(t.Year()+1, t.Month()+1, 0, 0, 0, 0, 0, time.UTC)
	}
	return n
}

// assumesWords says what next year is made of: "2027 assumes: the same
// income, investments and gifts as 2026, and Harold's 401(k) back at
// $10,000." moves are the plan's applied moves, planIn the plan's input with
// all of them and planRes its result this year; timing moves without a
// next-year hook are named as not figured.
func (n *nextYear) assumesWords(base *engine.Run, planIn *calc.Input, planRes *calc.Result, moves []*strategies.Item, whatIfs int) string {
	this := n.Year - 1
	var back []string
	for _, it := range moves {
		if !isTiming(it) {
			if w := backWords(base, planIn, it); w != "" {
				back = append(back, w)
			}
		}
	}
	var lead string
	if n.Own {
		kind := "planning year"
		if n.Kind == store.KindReturn {
			kind = "return"
		}
		lead = fmt.Sprintf("%d is this household's %d %s, with its documents and details as they are now", n.Year, n.Year, kind)
	} else {
		lead = fmt.Sprintf("%d assumes: the same income, investments and gifts as %d", n.Year, this)
	}
	if len(back) > 0 {
		lead += ", and " + joinWords(back)
	}
	parts := []string{lead + "."}
	if n.Gifts != "" {
		parts = append(parts, n.Gifts)
	}
	if carriesMore(n.From, planRes) {
		parts = append(parts, fmt.Sprintf("What this plan carries to %d (capital losses, gifts over the limits, after-tax IRA money) counts there.", n.Year))
	}
	for _, it := range moves {
		if timingTypes[it.Type] && it.NextYear == nil {
			parts = append(parts, fmt.Sprintf("What %s does to %d isn't figured yet in this version.", lowerFirst(titleOf(it)), n.Year))
		}
	}
	if whatIfs > 0 {
		parts = append(parts, fmt.Sprintf("This plan's \"what if\" facts count for %d only.", this))
	}
	return strings.Join(parts, " ")
}

// backWords says how a move that counts for this year only looks next year:
// "Harold's 401(k) back at $10,000" when the move adds to money the return
// already has (a W-2's box 12, health savings account or traditional IRA
// contributions); "" otherwise (what such a move carries to next year, such
// as losses over the limit, reaches it through the carryovers).
func backWords(base *engine.Run, planIn *calc.Input, it *strategies.Item) string {
	short := it.Short
	if short == "" {
		short = it.Card.Title
	}
	if short == "" || base == nil {
		return ""
	}
	if was, ok := movedFrom(base.Input, planIn, it.Src()); ok && was > 0 {
		return fmt.Sprintf("%s back at %s", short, money(strategies.Dollars(was)))
	}
	return ""
}

// carriesMore reports whether a plan's result carries something different to
// next year than your return's: capital losses, gifts over the limits or
// after-tax IRA money.
func carriesMore(from, this *calc.Result) bool {
	if this == nil || from == nil || this == from {
		return false
	}
	for _, c := range carries {
		if carryLine(this, c.form, c.key) != carryLine(from, c.form, c.key) {
			return true
		}
	}
	for _, o := range []calc.Owner{calc.Taxpayer, calc.Spouse} {
		a, _ := basisOf(this, o)
		b, _ := basisOf(from, o)
		if a != b {
			return true
		}
	}
	return false
}

// movedFrom finds an amount a move changed (its source key) and returns what
// your return has at the same place, in cents.
func movedFrom(base calc.Input, planIn *calc.Input, src string) (int64, bool) {
	if planIn == nil {
		return 0, false
	}
	for i, w := range planIn.W2s {
		if i >= len(base.W2s) {
			break
		}
		for _, b := range w.Box12 {
			if b.Amount.Src != src {
				continue
			}
			var was int64
			for _, x := range base.W2s[i].Box12 {
				if strings.EqualFold(x.Code, b.Code) {
					was += x.Amount.Cents
				}
			}
			return was, true
		}
	}
	for _, h := range planIn.PaymentForms.HSA {
		if h.Contributions.Src != src {
			continue
		}
		for _, b := range base.PaymentForms.HSA {
			if b.Owner == h.Owner {
				return b.Contributions.Cents, true
			}
		}
		return 0, true
	}
	for _, c := range planIn.Adjustments.IRA {
		if c.Traditional.Src != src {
			continue
		}
		for _, b := range base.Adjustments.IRA {
			if b.Owner == c.Owner {
				return b.Traditional.Cents, true
			}
		}
		return 0, true
	}
	return 0, false
}

// titleOf is a move's title for sentences.
func titleOf(it *strategies.Item) string {
	if it.Card.Title != "" {
		return it.Card.Title
	}
	if it.Def != nil {
		return it.Def.Title
	}
	return it.Type
}

// lowerFirst lowers a sentence's first letter for use after a colon or in
// the middle of a sentence, when its first word is a plain word ("No penalty
// expected" becomes "no penalty expected"); a name keeps its capital
// ("SerieX needs ...", "Maria's Medicare began ...").
func lowerFirst(s string) string {
	if s == "" {
		return s
	}
	word := s
	if i := strings.IndexAny(s, " ,:;."); i >= 0 {
		word = s[:i]
	}
	if !plainStarters[strings.ToLower(word)] || word != strings.ToUpper(word[:1])+strings.ToLower(word[1:]) {
		return s
	}
	return strings.ToLower(s[:1]) + s[1:]
}

// plainStarters are first words that are never names.
var plainStarters = map[string]bool{}

func init() {
	for _, w := range strings.Fields(`a all an add after all at because before both by can't change costs directly doesn't each every
		fill for from give if in isn't it its itemizing keep less make more move needs need no none not nothing on only pay put saves
		sell since take the there there's this through too until up use what when with without you your`) {
		plainStarters[w] = true
	}
}

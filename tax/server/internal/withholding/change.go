package withholding

import (
	"fmt"
	"strconv"
)

// Change kinds.
const (
	KindRetirement       = "retirement"       // before-tax 401(k), 403(b) or 457(b) money
	KindHSA              = "hsa"              // health savings account money through payroll (cafeteria plan)
	KindDependentCare    = "dependentCare"    // dependent care account money through payroll
	KindRoth             = "roth"             // Roth 401(k), 403(b) or 457(b) money
	KindExtraWithholding = "extraWithholding" // extra federal income tax withholding, Form W-4 step 4(c)
)

func validKind(k string) bool {
	switch k {
	case KindRetirement, KindHSA, KindDependentCare, KindRoth, KindExtraWithholding:
		return true
	}
	return false
}

// beforeTax reports whether a kind is taken out of the pay before tax.
func beforeTax(k string) bool {
	return k == KindRetirement || k == KindHSA || k == KindDependentCare
}

// Change is a change in every paycheck left: Amount cents more of one kind
// (negative: less).
type Change struct {
	Kind   string `json:"kind"`
	Amount int64  `json:"amount"`
}

// ChangeRequest asks what changes in the paychecks left would do.
type ChangeRequest struct {
	Changes []Change `json:"changes"`
	// Floor is the take-home pay each paycheck keeps in "what the paychecks
	// can carry"; nil means DefaultFloor.
	Floor *int64 `json:"floor"`
}

// Delta is how much amounts move (cents; negative is less).
type Delta struct {
	BeforeTax         int64 `json:"beforeTax"` // retirement, health savings account and dependent care money
	Roth              int64 `json:"roth"`
	FederalTax        int64 `json:"federalTax"` // federal income tax withheld
	SocialSecurityTax int64 `json:"socialSecurityTax"`
	MedicareTax       int64 `json:"medicareTax"`
	TakeHome          int64 `json:"takeHome"`
}

func (d *Delta) add(e Delta) {
	d.BeforeTax += e.BeforeTax
	d.Roth += e.Roth
	d.FederalTax += e.FederalTax
	d.SocialSecurityTax += e.SocialSecurityTax
	d.MedicareTax += e.MedicareTax
	d.TakeHome += e.TakeHome
}

func paycheckDelta(b, a Paycheck) Delta {
	d := Delta{
		BeforeTax:         (a.Retirement - b.Retirement) + (a.Benefits - b.Benefits),
		Roth:              a.Roth - b.Roth,
		FederalTax:        a.FederalTax - b.FederalTax,
		SocialSecurityTax: a.SocialSecurityTax - b.SocialSecurityTax,
		MedicareTax:       a.MedicareTax - b.MedicareTax,
	}
	// Known without the stub's take-home pay: every cent taken out more is a
	// cent less to take home.
	d.TakeHome = -(d.BeforeTax + d.Roth + d.FederalTax + d.SocialSecurityTax + d.MedicareTax)
	return d
}

// Carry is "what the paychecks can carry" for one kind.
type Carry struct {
	Kind  string `json:"kind"`
	Floor int64  `json:"floor"`
	// PerPaycheck is the largest amount of this kind a paycheck (instead of
	// the amount asked for) that keeps every paycheck left at Floor or more.
	PerPaycheck int64 `json:"perPaycheck"`
	RestOfYear  int64 `json:"restOfYear"` // PerPaycheck times the paychecks left
	// TakeHome is the lowest take-home pay of the paychecks left at PerPaycheck.
	TakeHome int64 `json:"takeHome"`
	// LimitedBy says what stops a larger amount: "floor" (less take-home
	// than the floor), "pay" (every dollar of pay that can be set aside before
	// tax is set aside) or "noPaychecks" (none are left this year).
	LimitedBy string `json:"limitedBy"`
}

// ChangeResult says what changes in the paychecks left do.
type ChangeResult struct {
	Year          int      `json:"year"`
	Changes       []Change `json:"changes"`
	PaychecksLeft int      `json:"paychecksLeft"`
	// PerPaycheck is the change in the next paycheck. Even is false when the
	// paychecks left change by different amounts (near the Social Security
	// wage limit or the Additional Medicare Tax threshold); Before and After
	// show each one.
	PerPaycheck Delta      `json:"perPaycheck"`
	Even        bool       `json:"even"`
	RestOfYear  Delta      `json:"restOfYear"`
	Before      []Paycheck `json:"before"`
	After       []Paycheck `json:"after"`
	// Take-home pay of the next paycheck before and after, and the lowest
	// after; known only when the stub's take-home pay was typed.
	TakeHomeKnown  bool  `json:"takeHomeKnown"`
	TakeHomeBefore int64 `json:"takeHomeBefore"`
	TakeHomeAfter  int64 `json:"takeHomeAfter"`
	LowestTakeHome int64 `json:"lowestTakeHome"`
	W2Before       W2    `json:"w2Before"`
	W2After        W2    `json:"w2After"`
	// CanCarry has one entry per kind changed (empty when the take-home pay
	// is unknown).
	CanCarry []Carry `json:"canCarry"`
	// StateTaxCounted is always false: state and local income tax are not
	// counted, and Notes says so.
	StateTaxCounted bool     `json:"stateTaxCounted"`
	Steps           []Step   `json:"steps"`
	Notes           []string `json:"notes"`
}

// stateNote says that state and local income tax are left out, and which way
// they would move: most states also tax pay after before-tax money is taken
// out, so their withholding moves with it and take-home pay moves a little
// less than shown; Roth money and extra federal withholding leave them alone.
func stateNote(changes []Change) string {
	for _, c := range changes {
		if beforeTax(c.Kind) && c.Amount != 0 {
			return "State and local income tax are not counted. Most states also tax pay after before-tax money is taken out, so state tax withheld usually changes too and the take-home pay moves a little less than shown."
		}
	}
	return "State and local income tax are not counted; Roth money and extra federal withholding don't change them."
}

// errNoStub answers a Change or CanCarry on a Projection that Project did
// not make (a zero value, or one decoded from JSON): it has no pay stub and
// no tables behind it.
func errNoStub() error {
	return inputErr("payDate", "Project the pay stub first: this projection has no pay stub behind it.")
}

// Change works out what the changes do when applied to every paycheck left.
func (p *Projection) Change(req ChangeRequest) (*ChangeResult, error) {
	if p == nil || p.t == nil {
		return nil, errNoStub()
	}
	floor := DefaultFloor
	if req.Floor != nil {
		floor = *req.Floor
	}
	if floor < 0 || floor > maxAmount {
		return nil, inputErr("floor", "The take-home pay to keep must be zero or more.")
	}
	if err := p.checkChanges(req.Changes, "changes"); err != nil {
		return nil, err
	}
	changes := append([]Change{}, req.Changes...)
	before := append([]Paycheck{}, p.Paychecks...)
	after := p.simulate(changes)
	r := &ChangeResult{
		Year: p.Year, Changes: changes, PaychecksLeft: p.PaychecksLeft, Even: true,
		Before: before, After: after, TakeHomeKnown: p.TakeHomeKnown,
		W2Before: p.W2, W2After: p.w2(after), CanCarry: []Carry{}, Notes: []string{stateNote(changes)},
	}
	for i := range after {
		d := paycheckDelta(before[i], after[i])
		r.RestOfYear.add(d)
		if i == 0 {
			r.PerPaycheck = d
		} else if d != r.PerPaycheck {
			r.Even = false
		}
	}
	if p.TakeHomeKnown && len(after) > 0 {
		r.TakeHomeBefore, r.TakeHomeAfter = before[0].TakeHome, after[0].TakeHome
		r.LowestTakeHome = after[0].TakeHome
		for _, c := range after {
			r.LowestTakeHome = min(r.LowestTakeHome, c.TakeHome)
		}
		seen := map[string]bool{}
		for _, c := range changes {
			if !seen[c.Kind] {
				seen[c.Kind] = true
				r.CanCarry = append(r.CanCarry, p.canCarry(c.Kind, floor, changes))
			}
		}
	}
	r.Steps = p.changeSteps(r)
	r.Notes = append(r.Notes, p.changeNotes(r, floor)...)
	return r, nil
}

// CanCarry returns what the paychecks can carry for one kind: the largest
// amount a paycheck that keeps the take-home pay of every paycheck left at
// floor or more, with the other changes in place (a change of the same kind
// among them is replaced). It needs the stub's take-home pay.
func (p *Projection) CanCarry(kind string, floor int64, others []Change) (*Carry, error) {
	if p == nil || p.t == nil {
		return nil, errNoStub()
	}
	if !validKind(kind) {
		return nil, inputErr("kind", "Choose what changes in the paychecks.")
	}
	if floor < 0 || floor > maxAmount {
		return nil, inputErr("floor", "The take-home pay to keep must be zero or more.")
	}
	if err := p.checkChanges(others, "changes"); err != nil {
		return nil, err
	}
	if !p.TakeHomeKnown {
		return nil, inputErr("takeHome", "Type the take-home pay on the pay stub to see what the paychecks can carry.")
	}
	c := p.canCarry(kind, floor, others)
	return &c, nil
}

func (p *Projection) canCarry(kind string, floor int64, others []Change) Carry {
	res := Carry{Kind: kind, Floor: floor}
	if p.PaychecksLeft == 0 {
		res.LimitedBy = "noPaychecks"
		return res
	}
	rest := make([]Change, 0, len(others)+1)
	for _, c := range others {
		if c.Kind != kind {
			rest = append(rest, c)
		}
	}
	lowest := func(amount int64) int64 {
		low := int64(0)
		for i, c := range p.simulate(append(rest, Change{kind, amount})) {
			if i == 0 || c.TakeHome < low {
				low = c.TakeHome
			}
		}
		return low
	}
	base := lowest(0)
	var hi int64
	if beforeTax(kind) {
		// No more than the pay left after the other before-tax money.
		hi = maxAmount
		for _, c := range p.simulate(rest) {
			hi = min(hi, c.FederalWages)
		}
	} else {
		// Roth money and extra withholding come out of take-home pay cent
		// for cent.
		hi = max(0, base-floor)
	}
	switch {
	case base < floor:
		res.TakeHome, res.LimitedBy = base, "floor"
		return res
	case lowest(hi) >= floor:
		res.PerPaycheck, res.LimitedBy = hi, "floor"
		if beforeTax(kind) {
			res.LimitedBy = "pay"
		}
	default:
		// Take-home pay falls as the amount grows, so a binary search over
		// cents finds the largest amount that keeps it at the floor.
		lo := int64(0)
		for hi-lo > 1 {
			mid := lo + (hi-lo)/2
			if lowest(mid) >= floor {
				lo = mid
			} else {
				hi = mid
			}
		}
		res.PerPaycheck, res.LimitedBy = lo, "floor"
	}
	res.TakeHome = lowest(res.PerPaycheck)
	res.RestOfYear = res.PerPaycheck * int64(p.PaychecksLeft)
	return res
}

// checkChanges validates changes against the average paycheck: amounts in
// range, and no kind of money below zero or more than the pay.
func (p *Projection) checkChanges(changes []Change, field string) error {
	a := p.Average
	sum := map[string]int64{}
	for i, c := range changes {
		f := field + "." + strconv.Itoa(i)
		if !validKind(c.Kind) {
			return inputErr(f+".kind", "Choose what changes in the paychecks: before-tax retirement money, health savings account money, dependent care account money, Roth money or extra withholding.")
		}
		if abs64(c.Amount) > maxAmount {
			return inputErr(f+".amount", "The amount is too large.")
		}
		sum[c.Kind] += c.Amount
	}
	now := map[string]int64{KindRetirement: a.Retirement, KindHSA: a.HSA, KindDependentCare: a.DependentCare, KindRoth: a.Roth}
	for k, v := range sum {
		if k != KindExtraWithholding && now[k]+v < 0 {
			return inputErr(field, "That takes out less %s than the paychecks put in now (%s a paycheck).", p.kindWords(k), money(now[k]))
		}
	}
	if left := a.Gross - (a.Retirement + sum[KindRetirement]) - (a.Benefits + sum[KindHSA] + sum[KindDependentCare]); left < 0 {
		return inputErr(field, "That's more before-tax money than the pay: a paycheck has %s of pay left after the other before-tax money.", money(max(0, a.FederalWages)))
	}
	// Roth money and extra withholding come out of take-home pay cent for
	// cent, so like before-tax money they can't be more than a paycheck pays:
	// its take-home pay with the other changes (when the stub's take-home
	// pay is unknown, the pay left after before-tax money and taxes).
	if out := max(0, sum[KindRoth]) + max(0, sum[KindExtraWithholding]); out > 0 {
		var others []Change
		for _, c := range changes {
			if c.Kind != KindRoth && c.Kind != KindExtraWithholding {
				others = append(others, c)
			}
		}
		for _, c := range p.simulate(others) {
			pay := c.TakeHome
			if !p.TakeHomeKnown {
				pay = c.Gross - c.Retirement - c.Benefits - c.Roth - c.FederalTax - c.SocialSecurityTax - c.MedicareTax
			}
			if out > pay {
				return inputErr(field, "That's more Roth money and extra withholding than a paycheck can pay: a paycheck has %s of take-home pay with the other changes.", money(max(0, pay)))
			}
		}
	}
	return nil
}

func (p *Projection) kindWords(k string) string {
	switch k {
	case KindRetirement:
		return "before-tax " + p.in.planName() + " money"
	case KindHSA:
		return "health savings account money through payroll"
	case KindDependentCare:
		return "dependent care account money"
	case KindRoth:
		return "Roth " + p.in.planName() + " money"
	case KindExtraWithholding:
		return "extra federal income tax withholding (Form W-4, step 4(c))"
	}
	return k
}

// ---------------------------------------------------------------------------
// explanations

func (p *Projection) changeSteps(r *ChangeResult) []Step {
	var steps []Step
	if p.PaychecksLeft == 0 {
		return []Step{{"none", fmt.Sprintf("No paychecks are left in %d, so a change in pay can start only next year.", p.Year)}}
	}
	each := "each of the " + plural(p.PaychecksLeft, "paycheck") + " left"
	if p.PaychecksLeft == 1 {
		each = "the last paycheck"
	}
	b, a := r.Before[0], r.After[0]
	for _, c := range r.Changes {
		more, lowers, amt := "more", "lowers", c.Amount
		if amt < 0 {
			more, lowers, amt = "less", "raises", -amt
		}
		var s string
		switch c.Kind {
		case KindRetirement:
			s = fmt.Sprintf("Putting %s %s into the %s before tax from %s %s the pay that federal income tax is figured on. Social Security and Medicare tax are still figured on that money.",
				money(amt), more, p.in.planName(), each, lowers)
		case KindHSA:
			s = fmt.Sprintf("Putting %s %s into the health savings account through payroll from %s %s the pay that federal income tax, Social Security tax and Medicare tax are figured on.",
				money(amt), more, each, lowers)
		case KindDependentCare:
			s = fmt.Sprintf("Putting %s %s into the dependent care account from %s %s the pay that federal income tax, Social Security tax and Medicare tax are figured on.",
				money(amt), more, each, lowers)
		case KindRoth:
			s = fmt.Sprintf("Putting %s %s into the %s as Roth money from %s changes no tax: Roth money comes out of take-home pay and doesn't lower this year's tax.",
				money(amt), more, p.in.planName(), each)
		case KindExtraWithholding:
			s = fmt.Sprintf("Asking payroll to withhold %s %s federal income tax from %s (Form W-4, step 4(c)): your total tax stays the same; this only changes when you pay.",
				money(amt), more, each)
		}
		steps = append(steps, Step{"change", s})
	}
	if b.FederalWages != a.FederalWages {
		steps = append(steps, Step{"wages", fmt.Sprintf("The pay federal income tax is figured on goes from %s to %s a paycheck.", money(b.FederalWages), money(a.FederalWages))})
	}
	d := r.PerPaycheck
	switch {
	case d.FederalTax == 0:
		steps = append(steps, Step{"federal", fmt.Sprintf("Federal income tax withheld stays %s a paycheck.", money(b.FederalTax))})
	default:
		how := "with the same Form W-4 settings"
		if p.W4.Known {
			how = "with your Form W-4"
		}
		steps = append(steps, Step{"federal", fmt.Sprintf("Federal income tax withheld goes from %s to %s a paycheck (%s %s), by the percentage method %s.",
			money(b.FederalTax), money(a.FederalTax), money(abs64(d.FederalTax)), lessMore(d.FederalTax), how)})
	}
	y := r.RestOfYear
	switch {
	case d.SocialSecurityTax == 0 && d.MedicareTax == 0 && y.SocialSecurityTax == 0 && y.MedicareTax == 0:
		steps = append(steps, Step{"payroll", "Social Security and Medicare tax don't change."})
	case r.Even:
		steps = append(steps, Step{"payroll", fmt.Sprintf("%s and %s a paycheck.", moveWords("Social Security tax", d.SocialSecurityTax), moveWords("Medicare tax", d.MedicareTax))})
	default:
		steps = append(steps, Step{"payroll", fmt.Sprintf("Over the paychecks left, %s and %s.", moveWords("Social Security tax", y.SocialSecurityTax), moveWords("Medicare tax", y.MedicareTax))})
	}
	var take string
	switch {
	case d.TakeHome == 0:
		take = "Take-home pay doesn't change"
	case d.TakeHome < 0:
		take = fmt.Sprintf("Take-home pay falls by %s a paycheck", money(-d.TakeHome))
	default:
		take = fmt.Sprintf("Take-home pay rises by %s a paycheck", money(d.TakeHome))
	}
	if r.TakeHomeKnown && d.TakeHome != 0 {
		take += fmt.Sprintf(", from %s to %s", money(r.TakeHomeBefore), money(r.TakeHomeAfter))
	}
	steps = append(steps, Step{"takeHome", take + "."})
	if !r.Even {
		steps = append(steps, Step{"uneven", "The paychecks left don't all change by the same amount, because of the Social Security wage limit or the Additional Medicare Tax; each paycheck is listed."})
	}
	var parts []string
	if y.BeforeTax != 0 {
		parts = append(parts, fmt.Sprintf("%s %s set aside before tax", money(abs64(y.BeforeTax)), lessMore(y.BeforeTax)))
	}
	if y.Roth != 0 {
		parts = append(parts, fmt.Sprintf("%s %s Roth money", money(abs64(y.Roth)), lessMore(y.Roth)))
	}
	if y.FederalTax != 0 {
		parts = append(parts, fmt.Sprintf("%s %s federal income tax withheld", money(abs64(y.FederalTax)), lessMore(y.FederalTax)))
	}
	if y.SocialSecurityTax != 0 {
		parts = append(parts, fmt.Sprintf("%s %s Social Security tax", money(abs64(y.SocialSecurityTax)), lessMore(y.SocialSecurityTax)))
	}
	if y.MedicareTax != 0 {
		parts = append(parts, fmt.Sprintf("%s %s Medicare tax", money(abs64(y.MedicareTax)), lessMore(y.MedicareTax)))
	}
	if y.TakeHome != 0 {
		parts = append(parts, fmt.Sprintf("%s %s take-home pay", money(abs64(y.TakeHome)), lessMore(y.TakeHome)))
	}
	if len(parts) == 0 {
		parts = []string{"nothing changes"}
	}
	steps = append(steps, Step{"restOfYear", fmt.Sprintf("For the rest of %d: %s.", p.Year, listWords(parts))})

	wb, wa := r.W2Before, r.W2After
	var w []string
	for _, x := range []struct {
		name   string
		before int64
		after  int64
	}{
		{"box 1", wb.Box1, wa.Box1}, {"box 2", wb.Box2, wa.Box2}, {"box 3", wb.Box3, wa.Box3}, {"box 4", wb.Box4, wa.Box4},
		{"box 5", wb.Box5, wa.Box5}, {"box 6", wb.Box6, wa.Box6}, {"box 10", wb.Box10, wa.Box10},
	} {
		if x.before != x.after {
			w = append(w, fmt.Sprintf("%s from %s to %s", x.name, money(x.before), money(x.after)))
		}
	}
	for _, code := range []string{"D", "E", "G", "AA", "BB", "EE", "W"} {
		if x, y := wb.Code(code), wa.Code(code); x != y {
			w = append(w, fmt.Sprintf("box 12 code %s from %s to %s", code, money(x), money(y)))
		}
	}
	if len(w) > 0 {
		steps = append(steps, Step{"w2", "The projected W-2 changes: " + listWords(w) + "."})
	}
	for _, c := range r.CanCarry {
		switch c.LimitedBy {
		case "floor":
			if c.PerPaycheck == 0 {
				steps = append(steps, Step{"canCarry", fmt.Sprintf("What the paychecks can carry: nothing more of %s, because take-home pay is already under %s.", p.kindWords(c.Kind), money(c.Floor))})
				continue
			}
			steps = append(steps, Step{"canCarry", fmt.Sprintf("What the paychecks can carry: up to %s a paycheck of %s (%s for the %s left) keeps take-home pay at %s or more.",
				money(c.PerPaycheck), p.kindWords(c.Kind), money(c.RestOfYear), plural(p.PaychecksLeft, "paycheck"), money(c.Floor))})
		case "pay":
			steps = append(steps, Step{"canCarry", fmt.Sprintf("What the paychecks can carry: all the pay that can be set aside before tax, %s a paycheck of %s (%s for the %s left), still keeps take-home pay at %s or more.",
				money(c.PerPaycheck), p.kindWords(c.Kind), money(c.RestOfYear), plural(p.PaychecksLeft, "paycheck"), money(c.Floor))})
		}
	}
	return steps
}

func (p *Projection) changeNotes(r *ChangeResult, floor int64) []string {
	var out []string
	if !r.TakeHomeKnown && p.PaychecksLeft > 0 {
		out = append(out, "Type the take-home pay on the pay stub to see the take-home pay after the change and what the paychecks can carry.")
	}
	if r.TakeHomeKnown && p.PaychecksLeft > 0 {
		switch {
		case r.LowestTakeHome < 0:
			out = append(out, "The take-home pay would fall below zero. Payroll can't take out more than the pay.")
		case r.LowestTakeHome < floor:
			out = append(out, fmt.Sprintf("The take-home pay would fall to %s, under the %s each paycheck should keep.", money(r.LowestTakeHome), money(floor)))
		}
	}
	return out
}

func lessMore(d int64) string {
	if d < 0 {
		return "less"
	}
	return "more"
}

// moveWords says how an amount moves: "Medicare tax falls by $0.72".
func moveWords(name string, d int64) string {
	switch {
	case d < 0:
		return fmt.Sprintf("%s falls by %s", name, money(-d))
	case d > 0:
		return fmt.Sprintf("%s rises by %s", name, money(d))
	}
	return name + " doesn't change"
}

package calc

import "fmt"

// Later forms plug into the return at fixed places, the slots below. Each
// later form is one file in this package (for example schedule_se.go) with
// its function(s) registered from that file's init():
//
//	// schedule_se.go
//	func init() { register(SlotSelfEmployment, "f1040sse", scheduleSE) }
//
//	func scheduleSE(r *ret) error {
//		// Read r.businessEarned and the W-2 social security wages, attach one
//		// Schedule SE per person:
//		//	f := r.formCopy("f1040sse", 0, string(Taxpayer)); r.attach(f)
//		//	r.put(f, "12", tax, ex(label, formula, r.fref("Schedule SE", "line 12")))
//		// then set r.seTax (Schedule 2 line 4) and r.seDeduction (Schedule 1
//		// line 15); the core writes those lines.
//		return nil
//	}
//
// The steps for a later agent:
//
//  1. Add the inputs the form needs to Input (input.go), with JSON tags.
//  2. Write the form in its own file: one function per slot it feeds, each
//     reading the values set before its slot and setting the values its slot
//     names (below), adding its own form instances with r.formCopy, r.put and
//     r.attach (line keys from the field maps, worksheet lines as "ws.") and
//     its notes with r.note.
//  3. Register the function(s) in that file's init(). Nothing else in the
//     core changes: compute() calls the slots in the order listed here.
//  4. Add tests next to it, as for the core forms.
//
// Which slot each later form uses:
//
//	Schedule C            SlotBusinessIncome
//	Schedule SE           SlotSelfEmployment
//	Form 8995 / 8995-A    SlotQBI
//	Form 8889             SlotOtherIncome (line 8f), SlotAdjustments (line 13), SlotOtherTaxes (Part III)
//	Form 6251             SlotAMT
//	Form 8960, Form 8959  SlotOtherTaxes
//	Form 2441             SlotOtherIncome (line 1e; SlotAdjustments instead when someone has self-employment earnings), SlotChildCareCredit
//	Form 8863             SlotEducationCredit
//	Form 8880             SlotSaversCredit
//	Earned income credit  SlotRefundableCredits
//	Form 8606             SlotRetirementIncome, SlotIRADeduction
//	Form 5329             SlotOtherTaxes (set r.form5329Filed so the core stops its code-1 shortcut)
//	Form 2210             SlotPenalty
//	Form 8283, 1040-ES    SlotAfterReturn
//	SE retirement and SE health insurance (Schedule 1 lines 16-17): SlotAdjustments
//
// A slot with no module leaves its values at zero; the core notes the
// missing form when the input suggests it applies.
type Slot int

const (
	// SlotRetirementIncome (Form 8606): runs after the Forms 1099-R are read.
	// Reads in.Retirement and the IRA basis it adds to Input; sets
	// r.taxableIRACents (the total taxable IRA amount for line 4b).
	SlotRetirementIncome Slot = iota
	// SlotBusinessIncome (Schedule C, later Schedule F): sets r.businessIncome
	// (Schedule 1 line 3, a loss is negative), r.businessEarned (net earnings
	// per person for Schedule SE and earned income) and r.farmOptional.
	SlotBusinessIncome
	// SlotOtherIncome (Form 2441 Part III, Form 8889 Part II): sets
	// r.dependentCareIncome (line 1e) and r.hsaIncome (Schedule 1 line 8f).
	SlotOtherIncome
	// SlotSelfEmployment (Schedule SE): reads r.businessEarned and the W-2s;
	// sets r.seTax (Schedule 2 line 4) and r.seDeduction (Schedule 1 line 15).
	SlotSelfEmployment
	// SlotAdjustments (Form 8889, self-employed retirement plans, self-employed
	// health insurance): sets r.hsaDeduction (line 13), r.seRetirement (line 16)
	// and r.seHealth (line 17).
	SlotAdjustments
	// SlotIRADeduction (Form 8606, second step): runs inside the adjustments
	// right after the IRA deduction (Schedule 1 line 20) and before taxable
	// social security. It may replace r.taxableIRACents, r.l4b and line 4b
	// (Pub. 590-B Worksheet 1-1: the taxable IRA amount used for the
	// deduction's income limit can differ from Form 8606's final one).
	SlotIRADeduction
	// SlotQBI (Forms 8995 and 8995-A): reads r.tiBeforeQBI (taxable income
	// before the deduction, figured without the 2026 limit on itemized
	// deductions) and r.qualifiedDivs / r.netCapitalGain; sets r.qbi. It runs
	// once for the standard deduction and once for itemized deductions, so it
	// must only read state and set r.qbi (forms it adds for the branch not
	// taken are dropped).
	SlotQBI
	// SlotAMT (Form 6251): runs after line 16; sets r.amt (Schedule 2 line 2).
	SlotAMT
	// SlotChildCareCredit (Form 2441 Part II), SlotEducationCredit (Form 8863)
	// and SlotSaversCredit (Form 8880) run in this order inside the
	// nonrefundable credits. Each reads r.creditLimit (Form 1040 line 18 less
	// the credits taken before it) and sets r.childCareCredit (Schedule 3
	// line 2), r.educationCredit (line 3) and r.refundableAOTC (Form 1040
	// line 29), or r.saversCredit (line 4).
	SlotChildCareCredit
	SlotEducationCredit
	SlotSaversCredit
	// SlotOtherTaxes (Forms 8959, 8960, 5329, 8889 Part III): sets
	// r.addlMedicareWages, r.addlMedicareSE, r.addlMedicareWithheld, r.niit,
	// r.form5329Tax (and r.form5329Filed), r.form5329Excess, r.hsaExtraTax and
	// r.hsaTestingTax.
	SlotOtherTaxes
	// SlotRefundableCredits (earned income credit): runs after the payments;
	// sets r.eic (line 27a) and r.earnedIncomeEIC, with r.eicIn and
	// r.earnedIncomeEICIn, the lines behind them for the explanations of line
	// 27a and Schedule 8812 line 18a.
	SlotRefundableCredits
	// SlotPenalty (Form 2210): runs after line 37; sets r.penalty (line 38).
	SlotPenalty
	// SlotAfterReturn (Form 8283, Form 1040-ES): runs last; adds forms that do
	// not change this return's numbers.
	SlotAfterReturn
	slotCount
)

// Module is one later form's computation.
type Module func(r *ret) error

type module struct {
	form string
	fn   Module
}

var modules [slotCount][]module

// register adds a module to a slot. Call it from init().
func register(s Slot, form string, fn Module) {
	if s < 0 || s >= slotCount || fn == nil {
		panic(fmt.Sprintf("calc: bad module registration for %s", form))
	}
	modules[s] = append(modules[s], module{form: form, fn: fn})
}

// hasModule reports whether a slot has a module (the core leaves values at
// zero and notes the missing form when it has none).
func hasModule(s Slot) bool { return len(modules[s]) > 0 }

// run calls the modules of a slot; the first error stops the return.
func (r *ret) run(s Slot) {
	if r.err != nil {
		return
	}
	for _, m := range modules[s] {
		if err := m.fn(r); err != nil {
			r.err = fmt.Errorf("%s: %w", m.form, err)
			return
		}
	}
}

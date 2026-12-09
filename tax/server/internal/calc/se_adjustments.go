package calc

import (
	"fmt"

	"seriextax/internal/taxdata"
)

// selfEmployedAdjustments (SlotAdjustments) figures, in this order: each
// business's share of its owner's deductible half of self-employment tax
// (only the part figured on the businesses' net earnings, not on church
// employee income); Schedule 1 line 16, self-employed retirement plans
// (r.seRetirement); line 17, self-employed health insurance (r.seHealth);
// and then lists the businesses with qualified tips on Schedule 1-A Part II
// with their net profit less those three deductions.
func selfEmployedAdjustments(r *ret) error {
	st := r.se
	if st == nil || len(st.businesses) == 0 && len(r.in.SelfEmployment.Retirement) == 0 {
		return nil
	}
	for _, p := range st.people {
		seAllocate(p.businessL13(), st.profitable(p.owner), func(b *seBusiness, v int64) { b.seDed = v })
	}
	r.seRetirement = r.selfEmployedRetirement()
	for _, sr := range st.retirement {
		seAllocate(sr.deducted, st.profitable(sr.owner), func(b *seBusiness, v int64) { b.retire = v })
	}
	r.seHealth = r.selfEmployedHealth()
	r.businessTips()
	return nil
}

// profitable lists a person's businesses subject to self-employment tax
// that made a profit: the ones a deduction of that person is attributable to.
func (st *seState) profitable(o Owner) []*seBusiness {
	var out []*seBusiness
	for _, b := range st.businesses {
		if b.owner == o && b.seSubject() && b.profit > 0 {
			out = append(out, b)
		}
	}
	return out
}

// seAllocate splits an amount among businesses in proportion to their profit
// (Treas. Reg. 1.199A-3(b)(1)(vi): by the gross income from each business
// that the deduction was figured on); the last one gets what rounding
// leaves, so the parts add up.
func seAllocate(total int64, bs []*seBusiness, set func(*seBusiness, int64)) {
	var sum int64
	for _, b := range bs {
		sum += b.profit
	}
	left := total
	for i, b := range bs {
		v := left
		if i < len(bs)-1 && sum > 0 {
			v = taxdata.MulDiv(total, b.profit, sum)
		}
		set(b, v)
		left -= v
	}
}

// selfEmployedHealth figures Schedule 1 line 17 for each business with
// health insurance premiums. With one business subject to self-employment
// tax on the return it is the Self-Employed Health Insurance Deduction
// Worksheet (2025 Instructions for Form 1040, p. 94): premiums up to the net
// profit less Schedule 1 lines 15 and 16. With more than one it is Form 7206,
// which takes the business's share of line 15 (by net profit) and its own
// part of line 16.
func (r *ret) selfEmployedHealth() int64 {
	st := r.se
	s := r.s1
	var seCount int
	var allProfits int64
	var profitIn []ExplainInput // Form 7206 line 5
	for _, b := range st.businesses {
		if b.seSubject() {
			seCount++
			if b.profit > 0 {
				allProfits += b.profit
				profitIn = append(profitIn, ln("Schedule C line 31, "+b.label(), seLineRef(b.form, "31"), b.profit))
			}
		}
	}
	var total int64
	for _, b := range st.businesses {
		prem := b.in.HealthInsurance
		if prem.Cents == 0 {
			continue
		}
		name := b.label()
		if !b.seSubject() {
			r.note(NoteLimit, "f1040s1", "17", fmt.Sprintf("Health insurance premiums can't be deducted against statutory employee pay (%s); they can count as medical expenses on Schedule A.", name))
			continue
		}
		n := fmt.Sprint(b.idx + 1)
		l1 := dollars(prem.Cents)
		var ded int64
		if seCount == 1 {
			wref := r.iref("Instructions for Form 1040, Self-Employed Health Insurance Deduction Worksheet (p. 94)")
			k := "ws.sehi." + n + "."
			r.put(s, k+"1", l1, ex("Health insurance premiums", "Premiums for coverage set up under the business, for months no one could join a subsidized employer plan.", wref, in("Health insurance, "+name, prem)))
			l2 := r.put(s, k+"2", b.profit-r.seDeduction-r.seRetirement, ex("Net profit less Schedule 1 lines 15 and 16", "Schedule C line 31 less the deductible part of self-employment tax and self-employed retirement contributions.", wref,
				ln("Schedule C line 31, "+name, seLineRef(b.form, "31"), b.profit), ln("Schedule 1 line 15", "f1040s1:15", -r.seDeduction), ln("Schedule 1 line 16", "f1040s1:16", -r.seRetirement)))
			ded = r.put(s, k+"3", max0(min64(l1, l2)), ex("Self-employed health insurance deduction", "The smaller of line 1 or line 2 (not below zero).", wref,
				ln("Line 1", "f1040s1:"+k+"1", l1), ln("Line 2", "f1040s1:"+k+"2", l2)))
			b.healthKey = k + "3"
		} else {
			k := "ws.f7206." + n + "."
			put := func(line string, v int64, label, formula string, inputs ...ExplainInput) int64 {
				return r.put(s, k+line, v, ex(label, formula, r.f7206Ref("line "+line), inputs...))
			}
			line := func(n string, v int64) ExplainInput { return ln("Line "+n, "f1040s1:"+k+n, v) }
			put("1", l1, "Health insurance premiums", "Premiums for coverage set up under the business, for months no one could join a subsidized employer plan.", in("Health insurance, "+name, prem))
			put("3", l1, "Premiums that count", "Add lines 1 and 2 (no long-term care premiums here).", line("1", l1))
			l4 := put("4", b.profit, "Net profit of the business", "Schedule C line 31 of the business the plan is set up under.", ln("Schedule C line 31, "+name, seLineRef(b.form, "31"), b.profit))
			in14 := []ExplainInput{line("3", l1)}
			if l4 > 0 {
				l5 := put("5", allProfits, "Net profits of all businesses", "Schedule C line 31 of every business subject to self-employment tax that made a profit.", profitIn...)
				put("6", ratio3(l4, l5), "Share of the net profits, in thousandths", "Line 4 divided by line 5, shown to three decimals.", line("4", l4), line("5", l5))
				l7 := put("7", taxdata.MulDiv(r.seDeduction, l4, l5), "Share of the deductible part of self-employment tax", "Schedule 1 line 15 times line 4 divided by line 5.", ln("Schedule 1 line 15", "f1040s1:15", r.seDeduction))
				l8 := put("8", l4-l7, "Line 4 less line 7", "Subtract line 7 from line 4.", line("4", l4), line("7", -l7))
				var in9 []ExplainInput
				if b.retire != 0 {
					in9 = append(in9, ln("Self-employed retirement plan deduction of "+r.name(b.owner)+", this business's share", "f1040s1:ws.serp."+seCol(b.owner)+".deducted", b.retire))
				}
				l9 := put("9", b.retire, "Retirement plan deduction for this business", "The part of Schedule 1 line 16 attributable to this business (the owner's deduction shared by net profit).", in9...)
				l10 := put("10", l8-l9, "Earned income from the business", "Subtract line 9 from line 8.", line("8", l8), line("9", -l9))
				l13 := put("13", l10, "Earned income that limits the deduction", "Line 10 (no S corporation wages or Form 2555 amounts here).", line("10", l10))
				ded = max0(min64(l1, l13))
				in14 = append(in14, line("13", l13))
			}
			put("14", ded, "Self-employed health insurance deduction", "The smaller of line 3 or line 13 (not below zero).", in14...)
			b.healthKey = k + "14"
			r.note(NoteUnsupported, "f1040s1", "17", fmt.Sprintf("Form 7206 is needed for the health insurance of %s because the return has more than one business; SerieX Tax figures the deduction the same way but does not print Form 7206 in this version.", name))
		}
		if b.profit <= 0 {
			r.note(NoteLimit, "f1040s1", "17", fmt.Sprintf("%s had no net profit, so its health insurance premiums can't be deducted on Schedule 1 line 17; they can count as medical expenses on Schedule A.", seCap(name)))
		} else if ded < l1 {
			r.note(NoteLimit, "f1040s1", "17", fmt.Sprintf("Health insurance premiums for %s are deductible only up to the business's earned income: %s of %s. The other %s can count as a medical expense on Schedule A.", name, seUSD(ded), seUSD(l1), seUSD(l1-ded)))
		}
		b.health = ded
		total += ded
	}
	return total
}

// businessTips lists the businesses with qualified tips on Schedule 1-A
// Part II (Input.Schedule1A.BusinessTips, copied first so the caller's
// input is untouched), with their net profit and the deductions allocable
// to them, which limit the tips that count.
func (r *ret) businessTips() {
	st := r.se
	var add []BusinessTips
	for _, b := range st.businesses {
		if len(b.in.Tips) == 0 {
			continue
		}
		other := b.seDed + b.retire + b.health
		bt := BusinessTips{Owner: b.owner, Business: b.label(), EIN: b.in.EIN, NetProfit: Dollars(b.profit), OtherDeductions: Dollars(other), Tips: b.in.Tips}
		add = append(add, bt)
		for _, t := range b.in.Tips {
			b.tips += dollars(t.Amount.Cents)
		}
		p := r.person(b.owner)
		if r.st != taxdata.MFS && p != nil && p.ValidSSN {
			b.tipsListed = true
			b.tipsCounted = min64(max0(b.profit-other), b.tips)
		}
	}
	if len(add) == 0 {
		return
	}
	r.in.Schedule1A.BusinessTips = append(append([]BusinessTips(nil), r.in.Schedule1A.BusinessTips...), add...)
}

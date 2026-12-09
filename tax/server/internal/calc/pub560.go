package calc

import (
	"fmt"

	"seriextax/internal/taxdata"
)

// The Deduction Worksheet for Self-Employed of Publication 560 (2025),
// chapter 5 (blank worksheet p. 39, rate table p. 40): the most a
// self-employed person can contribute to a SEP or a solo 401(k) for
// themselves and deduct on Schedule 1 line 16. A self-employed person's
// compensation is net earnings less the deductible half of self-employment
// tax and less the contribution itself, so the plan rate R becomes
// R / (1 + R): 25% becomes 20%.

// Pub560Input is one person's facts for the worksheet, in whole dollars.
type Pub560Input struct {
	NetProfit   int64        `json:"netProfit"`   // step 1: net profit of the person's businesses subject to self-employment tax
	SEDeduction int64        `json:"seDeduction"` // step 2: the person's deductible part of self-employment tax
	PlanRate    taxdata.Rate `json:"planRate"`    // the plan's rate for employer contributions; zero means 25%
	// Deferrals (step 9) and CatchUp (step 17) are the elective deferrals
	// and catch-up contributions, Roth included; Roth (step 20) is their
	// Roth part. DeferralRoom and CatchUpRoom are the limits left after
	// deferrals to other employers' plans (IRC 402(g) counts them all).
	Deferrals    int64 `json:"deferrals"`
	CatchUp      int64 `json:"catchUp"`
	Roth         int64 `json:"roth"`
	DeferralRoom int64 `json:"deferralRoom"`
	CatchUpRoom  int64 `json:"catchUpRoom"`
}

// Pub560Result is the filled worksheet: Step[1] to Step[21] (steps 9 to 20
// stay zero without elective deferrals), Max is step 21, the most that can
// be deducted, and EmployerMax the part of it employer contributions can
// use (step 13, or step 21 without deferrals).
type Pub560Result struct {
	Step        [22]int64 `json:"step"`
	Max         int64     `json:"max"`
	EmployerMax int64     `json:"employerMax"`
}

// Publication560 fills the worksheet with a tax year's limits.
func Publication560(year int, w Pub560Input) (Pub560Result, error) {
	am, err := seAmountsFor(year)
	if err != nil {
		return Pub560Result{}, err
	}
	return pub560(am, w), nil
}

func pub560(am *seAmounts, w Pub560Input) Pub560Result {
	var s [22]int64
	plan := w.PlanRate
	if plan.IsZero() {
		plan = am.PlanRateMax.Value
	}
	s[1] = w.NetProfit
	s[2] = w.SEDeduction
	s[3] = max0(s[1] - s[2])
	// Step 4, the self-employed rate R / (1 + R), as the exact fraction
	// num / (den + num) (the publication's table rounds it to six places).
	s[5] = taxdata.MulDiv(s[3], plan.Num, plan.Den+plan.Num)
	s[6] = mul(usd(am.CompensationLimit.Value), plan)
	s[7] = min64(s[5], s[6])
	s[8] = usd(am.AnnualAdditions.Value)
	if w.Deferrals <= 0 && w.CatchUp <= 0 {
		s[21] = min64(s[7], s[8])
		return Pub560Result{Step: s, Max: s[21], EmployerMax: s[21]}
	}
	s[9] = max0(min64(w.Deferrals, w.DeferralRoom))
	s[10] = max0(s[8] - s[9])
	s[11] = max0(s[3] - s[9])
	s[12] = mulFrac(s[11], 1, 2)
	s[13] = min64(s[7], s[10], s[12])
	s[14] = max0(s[3] - s[13])
	s[15] = min64(s[9], s[14])
	s[16] = max0(s[14] - s[15])
	if w.CatchUp > 0 {
		s[17] = max0(min64(w.CatchUp, w.CatchUpRoom))
		s[18] = min64(s[16], s[17])
	}
	s[19] = s[13] + s[15] + s[18]
	s[20] = min64(max0(w.Roth), s[9]+s[17])
	s[21] = max0(s[19] - s[20])
	return Pub560Result{Step: s, Max: s[21], EmployerMax: s[13]}
}

// SERetirementLimit is what a computed return says about one self-employed
// person's retirement plan room (strategy S05 reads it).
type SERetirementLimit struct {
	Owner Owner `json:"owner"`
	// NetEarnings is net profit less the deductible half of self-employment
	// tax (worksheet step 3).
	NetEarnings int64 `json:"netEarnings"`
	// SEPMax: the most a SEP (employer contributions only, at 25%) can take
	// and deduct. Solo401kMax: the most for a solo 401(k) with all the
	// elective deferral and catch-up room used, none of it Roth. SimpleMax:
	// a SIMPLE IRA with all the deferral room and the 3% match, at the
	// higher limits of a business with 25 or fewer employees (the general
	// limits when the input's SIMPLE contribution says so).
	SEPMax      int64 `json:"sepMax"`
	Solo401kMax int64 `json:"solo401kMax"`
	SimpleMax   int64 `json:"simpleMax"`
	// DeferralRoom and CatchUpRoom are the elective deferral limits left
	// after deferrals at other jobs (W-2 box 12).
	DeferralRoom int64 `json:"deferralRoom"`
	CatchUpRoom  int64 `json:"catchUpRoom"`
	// Contributed and Deducted: what the return's input put in for the year
	// (Roth included) and the part deducted on Schedule 1 line 16.
	Contributed int64 `json:"contributed"`
	Deducted    int64 `json:"deducted"`
}

// SERetirementLimits returns the retirement plan room of every person with
// net profit from self-employment in a computed return (from the Schedule 1
// worksheet lines "ws.serp.<you|spouse>.*").
func SERetirementLimits(res *Result) []SERetirementLimit {
	var s1 *Form
	for _, f := range append(append([]*Form(nil), res.Forms...), res.Unused...) {
		if f.ID == "f1040s1" {
			s1 = f
			break
		}
	}
	if s1 == nil {
		return nil
	}
	var out []SERetirementLimit
	for _, o := range []Owner{Taxpayer, Spouse} {
		k := "ws.serp." + seCol(o) + "."
		if _, ok := s1.Lines[k+"sep_max"]; !ok {
			continue
		}
		out = append(out, SERetirementLimit{
			Owner: o, NetEarnings: s1.Lines[k+"3"], SEPMax: s1.Lines[k+"sep_max"], Solo401kMax: s1.Lines[k+"k401_max"],
			SimpleMax: s1.Lines[k+"simple_max"], DeferralRoom: s1.Lines[k+"deferral_room"], CatchUpRoom: s1.Lines[k+"catch_up_room"],
			Contributed: s1.Lines[k+"contributed"], Deducted: s1.Lines[k+"deducted"],
		})
	}
	return out
}

// seRetire is one person's self-employed retirement plan figures.
type seRetire struct {
	owner         Owner
	sepKContrib   int64 // SEP and solo 401(k) contributions, Roth included
	sepKPretax    int64 // the same before tax (less Roth)
	simpleContrib int64
	simpleDed     int64
	deducted      int64 // the person's part of Schedule 1 line 16
}

// selfEmployedRetirement figures Schedule 1 line 16: for each person with
// net profit from self-employment, the Publication 560 limits, the room for
// strategy S05, and the deductible part of what was put in.
func (r *ret) selfEmployedRetirement() int64 {
	st := r.se
	contribs := r.in.SelfEmployment.Retirement
	var total int64
	for _, o := range []Owner{Taxpayer, Spouse} {
		p := st.person(o)
		var mine []SERetirementContribution
		for _, c := range contribs {
			if ownerOf(c.Owner) == o {
				mine = append(mine, c)
			}
		}
		if p == nil || p.profit <= 0 {
			if len(mine) > 0 {
				r.note(NoteLimit, "f1040s1", "16", fmt.Sprintf("%s has no net profit from self-employment, so contributions to a self-employed retirement plan cannot be deducted.", seCap(r.name(o))))
			}
			continue
		}
		total += r.personRetirement(p, mine)
	}
	return total
}

func (r *ret) personRetirement(p *sePerson, mine []SERetirementContribution) int64 {
	am := r.se.am
	o := p.owner
	s := r.s1
	k := "ws.serp." + seCol(o) + "."
	wref := r.pubRef("Deduction Worksheet for Self-Employed")
	who := r.name(o)

	// Elective deferral room left after deferrals at other jobs (W-2 box
	// 12 codes D, E, F, H, S, AA and BB count toward one IRC 402(g) limit;
	// what they hold over the limit is catch-up).
	var w2Def int64
	for _, w := range r.in.W2s {
		if ownerOf(w.Owner) != o {
			continue
		}
		for _, b := range w.Box12 {
			switch b.Code {
			case "D", "E", "F", "H", "S", "AA", "BB":
				w2Def += b.Amount.Cents
			}
		}
	}
	w2DefD := dollars(w2Def)
	limit := usd(am.DeferralLimit.Value)
	catchLimit := int64(0)
	age := 0
	if pp := r.person(o); pp != nil {
		age = r.ageAtYearEnd(pp.BirthDate)
	}
	switch {
	case age >= 60 && age <= 63:
		catchLimit = usd(am.CatchUp60to63.Value)
	case age >= 50:
		catchLimit = usd(am.CatchUp.Value)
	}
	room := max0(limit - w2DefD)
	catchRoom := max0(catchLimit - max0(w2DefD-limit))

	// The contributions by kind; an amount given without its parts is split
	// the most favorable way: deferrals, then catch-up, then employer.
	var d, c, e, roth, unsplitK int64
	var simpleD, simpleC, simpleE, simpleRoth, unsplitS int64
	var planRate taxdata.Rate
	var hasSepK, hasSimple bool
	var sepKIn, simpleIn []ExplainInput // what was put in, by plan kind
	planName := map[string]string{"sep": "SEP", "solo401k": "Solo 401(k)", "simple": "SIMPLE IRA"}
	for _, x := range mine {
		if x.PlanRate != nil && planRate.IsZero() {
			planRate = *x.PlanRate
		}
		parts := x.Deferral.Cents + x.CatchUp.Cents + x.Employer.Cents
		var xin []ExplainInput
		if parts == 0 {
			xin = append(xin, in(planName[x.Plan]+" contribution", x.Amount))
		} else {
			for _, a := range []seNamedAmount{{"elective deferrals", x.Deferral}, {"catch-up", x.CatchUp}, {"employer contributions", x.Employer}} {
				if a.a.Cents != 0 {
					xin = append(xin, in(planName[x.Plan]+" "+a.name, a.a))
				}
			}
		}
		if x.Plan == "simple" {
			simpleIn = append(simpleIn, xin...)
		} else {
			sepKIn = append(sepKIn, xin...)
		}
		switch x.Plan {
		case "sep":
			hasSepK = true
			if x.Employer.Cents != 0 {
				e += dollars(x.Employer.Cents)
			} else {
				e += dollars(x.Amount.Cents)
			}
		case "solo401k":
			hasSepK = true
			if parts == 0 {
				unsplitK += dollars(x.Amount.Cents)
			} else {
				d += dollars(x.Deferral.Cents)
				c += dollars(x.CatchUp.Cents)
				e += dollars(x.Employer.Cents)
				roth += dollars(x.Roth.Cents)
			}
		case "simple":
			hasSimple = true
			if parts == 0 {
				unsplitS += dollars(x.Amount.Cents)
			} else {
				simpleD += dollars(x.Deferral.Cents)
				simpleC += dollars(x.CatchUp.Cents)
				simpleE += dollars(x.Employer.Cents)
				simpleRoth += dollars(x.Roth.Cents)
			}
		}
	}
	if unsplitK > 0 {
		more := min64(unsplitK, max0(room-d))
		d += more
		unsplitK -= more
		more = min64(unsplitK, max0(catchRoom-c))
		c += more
		e += unsplitK - more
		r.note(NoteAssumption, "f1040s1", "16", fmt.Sprintf("The solo 401(k) contribution of %s is taken as elective deferrals first, then catch-up, then employer contributions, none of it Roth.", who))
	}
	if hasSepK && hasSimple {
		r.note(NoteReview, "f1040s1", "16", fmt.Sprintf("%s has contributions to a SIMPLE IRA and to another plan. A business that keeps a SIMPLE IRA cannot keep another retirement plan in the same year (Internal Revenue Code section 408(p)(2)(D)).", seCap(who)))
	}

	put := func(key string, v int64, label, formula string, inputs ...ExplainInput) int64 {
		return r.put(s, k+key, v, ex(label, formula, wref, inputs...))
	}
	base := Pub560Input{NetProfit: p.profit, SEDeduction: p.l13, PlanRate: planRate, DeferralRoom: room, CatchUpRoom: catchRoom}
	sr := &seRetire{owner: o}
	r.se.retirement = append(r.se.retirement, sr)

	// Room for strategy S05: a SEP, a solo 401(k) using all the deferral
	// room, and a SIMPLE IRA.
	sepMax := pub560(am, Pub560Input{NetProfit: p.profit, SEDeduction: p.l13, DeferralRoom: room, CatchUpRoom: catchRoom})
	full := base
	full.PlanRate = taxdata.Rate{}
	full.Deferrals, full.CatchUp = room, catchRoom
	k401 := pub560(am, full)
	// SIMPLE IRA: compensation is Schedule SE line 4a (not reduced by half the
	// tax). The limits are the higher ones of a business with 25 or fewer
	// employees, unless a SIMPLE contribution says the general ones apply.
	comp := max0(p.l4a)
	general := false
	for _, x := range mine {
		if x.Plan == "simple" && x.SimpleGeneralLimits {
			general = true
		}
	}
	simpleLimit, simpleCatchLimit := usd(am.SimpleDeferralSmallEmployer.Value), usd(am.SimpleCatchUpSmallEmployer.Value)
	limitWords := seUSD(simpleLimit) + ", the limit for a business with 25 or fewer employees"
	if general {
		simpleLimit, simpleCatchLimit = usd(am.SimpleDeferral.Value), usd(am.SimpleCatchUp.Value)
		limitWords = seUSD(simpleLimit) + ", the general limit for a business with more than 25 employees"
	}
	simpleRoom := min64(simpleLimit, room)
	if simpleRoom < simpleLimit {
		limitWords += ", less deferrals at other jobs"
	}
	simpleCatch := int64(0)
	switch {
	case age >= 60 && age <= 63:
		simpleCatch = usd(am.SimpleCatchUp6063.Value)
	case age >= 50:
		simpleCatch = simpleCatchLimit
	}
	simpleCatch = min64(simpleCatch, catchRoom)
	simpleDefMax := min64(simpleRoom+simpleCatch, comp)
	match := mul(comp, am.SimpleMatchRate.Value)
	simpleMax := simpleDefMax + min64(match, simpleDefMax)
	catchWords := ""
	if simpleCatch > 0 {
		catchWords = " plus " + seUSD(simpleCatch) + " of catch-up"
	}

	put("3", sepMax.Step[3], "Net earnings for the plan", "Step 1 (net profit) less step 2 (the deductible half of self-employment tax).",
		ln("Net profit", seLineRef(p.form, "3"), p.profit), ln("Deductible half of self-employment tax", seLineRef(p.form, "13"), -p.l13))
	put("sep_max", sepMax.Max, "Most for a SEP", "Step 3 times 20% (25% of compensation after the contribution), at most the compensation limit times 25% and the annual additions limit.")
	put("k401_max", k401.Max, "Most for a solo 401(k)", fmt.Sprintf("The worksheet with all the elective deferral room (%s) and catch-up room (%s) used, none of it Roth.", seUSD(room), seUSD(catchRoom)))
	put("simple_max", simpleMax, "Most for a SIMPLE IRA", fmt.Sprintf("Elective deferrals up to the SIMPLE limit (%s)%s, at most compensation (Schedule SE line 4a), plus the employer's match of %s of compensation.", limitWords, catchWords, sePct(am.SimpleMatchRate.Value)),
		ln("Compensation", seLineRef(p.form, "4a"), comp))
	put("deferral_room", room, "Elective deferral room", fmt.Sprintf("The %s limit less %s of deferrals on Forms W-2 (box 12 codes D, E, F, H, S, AA, BB).", seUSD(limit), seUSD(w2DefD)))
	put("catch_up_room", catchRoom, "Catch-up room", fmt.Sprintf("%s at age %d, less W-2 deferrals over the limit.", seUSD(catchLimit), age))

	ref := func(key string) string { return seLineRef(s, k+key) }
	var deductedIn []ExplainInput
	if hasSepK {
		// Elective deferrals and catch-up count only up to the yearly limits,
		// which deferrals at other jobs share (IRC 402(g) and 414(v)):
		// deferrals over the regular limit are catch-up while catch-up room
		// is left, and the rest is an excess deferral, which is not
		// deductible. The Roth part counts first (worksheet step 20).
		elective := d + c
		dOK := min64(elective, room)
		cOK := min64(elective-dOK, catchRoom)
		excess := elective - dOK - cOK
		rothOK := min64(roth, dOK+cOK)
		w := base
		w.Deferrals, w.CatchUp, w.Roth = dOK, cOK, rothOK
		res := pub560(am, w)
		sr.sepKContrib = d + c + e
		sr.sepKPretax = dOK + cOK - rothOK + e
		r.pub560Steps(p, k, wref, res, w.PlanRate, dOK+cOK > 0)

		pretaxIn := append([]ExplainInput(nil), sepKIn...)
		if excess > 0 {
			pretaxIn = append(pretaxIn, in("Elective deferrals over the yearly limit (not deductible)", Amount{Cents: -excess * 100}))
		}
		if rothOK > 0 {
			pretaxIn = append(pretaxIn, ln("Roth part (step 20; not deductible)", ref("20"), -rothOK))
		}
		put("sepk_pretax", sr.sepKPretax, "SEP and solo 401(k) contributions before tax that count", "What was put in, less elective deferrals over the yearly limit and less the Roth part.", pretaxIn...)
		ded := put("sepk_deducted", min64(sr.sepKPretax, res.Max), "SEP and solo 401(k) contributions deducted", "The smaller of the contributions before tax that count or the most that can be deducted (step 21).",
			ln("Contributions before tax that count", ref("sepk_pretax"), sr.sepKPretax), ln("Most that can be deducted (step 21)", ref("21"), res.Max))
		deductedIn = append(deductedIn, ln("SEP and solo 401(k) contributions deducted", ref("sepk_deducted"), ded))
		if excess > 0 {
			limitWords := "the " + seUSD(limit) + " limit"
			if catchLimit > 0 {
				limitWords += fmt.Sprintf(" plus %s of catch-up at age %d", seUSD(catchLimit), age)
			}
			if w2DefD > 0 {
				limitWords += ", less " + seUSD(w2DefD) + " deferred at other jobs"
			}
			r.note(NoteLimit, "f1040s1", "16", fmt.Sprintf("%s put %s of elective deferrals (catch-up included) into the solo 401(k), but the yearly limit left room for %s (%s; Internal Revenue Code section 402(g)). The other %s is an excess deferral and is not deductible. Have the plan pay it back, with its earnings, by April 15, %d; otherwise it is taxed again when it is paid out.",
				seCap(who), seUSD(elective), seUSD(room+catchRoom), limitWords, seUSD(excess), r.year+1))
		}
		if sr.sepKPretax > res.Max {
			lead := seCap(who) + " put"
			if excess > 0 {
				lead = "Apart from the excess deferrals, " + who + " put"
			}
			r.note(NoteLimit, "f1040s1", "16", fmt.Sprintf("%s %s into a SEP or solo 401(k) before tax; the most that can be deducted is %s. The other %s is not deductible and may be an excess contribution (a 10%% excise tax on Form 5330 can apply).", lead, seUSD(sr.sepKPretax), seUSD(res.Max), seUSD(sr.sepKPretax-res.Max)))
		}
		sr.deducted += ded
	}
	if hasSimple {
		if unsplitS > 0 {
			more := min64(unsplitS, max0(simpleRoom-simpleD))
			simpleD += more
			unsplitS -= more
			more = min64(unsplitS, max0(simpleCatch-simpleC))
			simpleC += more
			simpleE += unsplitS - more
		}
		sr.simpleContrib = simpleD + simpleC + simpleE
		defOK := min64(min64(simpleD, simpleRoom)+min64(simpleC, simpleCatch), comp)
		eOK := min64(simpleE, match, defOK)
		sr.simpleDed = max0(defOK-simpleRoth) + eOK
		put("simple_deducted", sr.simpleDed, "SIMPLE IRA contributions deducted", fmt.Sprintf("Elective deferrals up to the SIMPLE limit (%s)%s and compensation, less Roth, plus the match up to %s of compensation and the deferrals.", limitWords, catchWords, sePct(am.SimpleMatchRate.Value)),
			append(append([]ExplainInput(nil), simpleIn...), ln("Most for a SIMPLE IRA", ref("simple_max"), simpleMax))...)
		deductedIn = append(deductedIn, ln("SIMPLE IRA contributions deducted", ref("simple_deducted"), sr.simpleDed))
		if pre := max0(sr.simpleContrib - simpleRoth); pre > sr.simpleDed {
			r.note(NoteLimit, "f1040s1", "16", fmt.Sprintf("%s of the SIMPLE IRA contributions of %s is over the limits and not deductible.", seUSD(pre-sr.simpleDed), who))
		}
		sr.deducted += sr.simpleDed
	}
	put("contributed", sr.sepKContrib+sr.simpleContrib, "Contributions for the year", "What was put into the self-employed retirement plans for the year, Roth included.", append(sepKIn, simpleIn...)...)
	put("deducted", sr.deducted, "Deduction for self-employed retirement plans", "The contributions before tax that count, up to the most that can be deducted, for each kind of plan.", deductedIn...)
	return sr.deducted
}

// pub560Steps puts the steps of the Deduction Worksheet for Self-Employed
// (Publication 560, chapter 5) on Schedule 1 as "ws.serp.<you|spouse>.<step>",
// each with the steps it is figured from. Step 3 is put by the caller; steps
// 9 to 20 only with elective deferrals.
func (r *ret) pub560Steps(p *sePerson, k, wref string, res Pub560Result, plan taxdata.Rate, deferrals bool) {
	am := r.se.am
	s := r.s1
	if plan.IsZero() {
		plan = am.PlanRateMax.Value
	}
	type step struct {
		label, formula string
		from           []int // the steps it is figured from; a negative number is a step subtracted
	}
	steps := [22]step{
		1: {"Net profit", "Net profit of the businesses subject to self-employment tax (Schedule SE line 3).", nil},
		2: {"Deductible part of self-employment tax", "Schedule SE line 13.", nil},
		5: {"Step 3 times the self-employed rate", fmt.Sprintf("Step 3 times %s: the plan rate of %s divided by 1 plus that rate, because the contribution itself lowers the compensation it is figured on.",
			sePct(taxdata.NewRate(plan.Num, plan.Den+plan.Num)), sePct(plan)), []int{3}},
		6:  {"Compensation limit times the plan rate", fmt.Sprintf("%s times %s.", seUSD(usd(am.CompensationLimit.Value)), sePct(plan)), nil},
		7:  {"The smaller of steps 5 and 6", "The smaller of step 5 or step 6.", []int{5, 6}},
		8:  {"Annual additions limit", "The most that can go into the plans for one person this year (Internal Revenue Code section 415(c)).", nil},
		9:  {"Elective deferrals", "Elective deferrals that fit in the room left under the yearly limit after deferrals at other jobs.", nil},
		10: {"Step 8 less step 9", "Subtract step 9 from step 8.", []int{8, -9}},
		11: {"Step 3 less step 9", "Subtract step 9 from step 3.", []int{3, -9}},
		12: {"Half of step 11", "Step 11 times 50%.", []int{11}},
		13: {"Most employer contributions", "The smallest of steps 7, 10 and 12.", []int{7, 10, 12}},
		14: {"Step 3 less step 13", "Subtract step 13 from step 3.", []int{3, -13}},
		15: {"Elective deferrals that count", "The smaller of step 9 or step 14.", []int{9, 14}},
		16: {"Step 14 less step 15", "Subtract step 15 from step 14.", []int{14, -15}},
		17: {"Catch-up contributions", "Elective deferrals over the regular limit at age 50 or older, up to the catch-up room left.", nil},
		18: {"Catch-up that counts", "The smaller of step 16 or step 17.", []int{16, 17}},
		19: {"Add steps 13, 15 and 18", "Add steps 13, 15 and 18.", []int{13, 15, 18}},
		20: {"Roth contributions", "The Roth part of steps 9 and 17, which is not deductible.", nil},
		21: {"Most that can be deducted", "Step 19 less step 20.", []int{19, -20}},
	}
	if !deferrals {
		steps[21] = step{"Most that can be deducted", "The smaller of step 7 or step 8 (no elective deferrals).", []int{7, 8}}
	}
	for i := 1; i <= 21; i++ {
		if i == 3 || i == 4 || (i >= 9 && i <= 20 && !deferrals) {
			continue
		}
		var inputs []ExplainInput
		switch i {
		case 1:
			inputs = append(inputs, ln("Schedule SE line 3", seLineRef(p.form, "3"), p.profit))
		case 2:
			if p.l13 != 0 {
				inputs = append(inputs, ln("Schedule SE line 13", seLineRef(p.form, "13"), p.l13))
			}
		}
		for _, j := range steps[i].from {
			sign := int64(1)
			if j < 0 {
				j, sign = -j, -1
			}
			inputs = append(inputs, ln(fmt.Sprintf("Step %d", j), seLineRef(s, k+fmt.Sprint(j)), sign*res.Step[j]))
		}
		r.put(s, k+fmt.Sprint(i), res.Step[i], ex(steps[i].label, steps[i].formula, wref, inputs...))
	}
}

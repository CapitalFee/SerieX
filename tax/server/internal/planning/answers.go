package planning

import (
	"fmt"
	"math"
	"sort"
	"strings"
	"time"

	"seriextax/internal/engine"
	"seriextax/internal/model"
	"seriextax/internal/strategies"
)

// The three answers of "Find the best plan" (final-ux 7): Simple (at most 2
// steps, the most saving among them), Most for the year, and Most over this
// year and next. Identical answers are merged and the dialog says so.

// search runs the searches, the year's answer first.
func (b *builder) search() {
	s := b.s
	b.results = map[string][]pick{}
	this := objective{kind: "most"}
	two := objective{kind: "twoYears", withNext: true}
	all := len(s.cands) + len(s.paying)
	rules := runRules{obj: this, maxSteps: all}
	if s.next != nil {
		// a timing move must not cost more over the two years, even in the
		// year's own answers (final-ux 7: "bunching: costs more over two
		// years")
		rules.amounts = b.prescreen()
	}
	b.results["most"] = b.run(rules, true)
	simple := rules
	simple.maxSteps = 2
	if s.lim.Goal == "twoYears" && s.next != nil {
		simple.obj, simple.amounts = two, nil
	}
	b.results["simple"] = b.run(simple, false)
	if s.next != nil {
		b.results["twoYears"] = b.run(runRules{obj: two, maxSteps: all}, true)
	}
}

// run is one search: the greedy pass, swaps, exchanges and local
// improvement, then a paying strategy last when a penalty is left.
func (b *builder) run(r runRules, paying bool) []pick {
	s := b.s
	cur := s.greedy(nil, r)
	cur = s.swaps(cur, r)
	cur = s.exchanges(cur, r)
	cur = s.local(cur, r)
	if paying || len(cur) < r.maxSteps {
		cur = s.payingLast(cur, r)
	}
	return cur
}

// prescreen keeps, for each timing move, the amounts that save over this
// year and next together: a move that only shifts tax from one year to the
// other, or costs more over both, isn't a saving for the year's answers.
func (b *builder) prescreen() map[int]map[int64]bool {
	s := b.s
	out := map[int]map[int64]bool{}
	base := s.baseOut
	for _, c := range s.cands {
		if !c.timing {
			continue
		}
		var trials [][]pick
		for _, a := range c.amounts {
			trials = append(trials, []pick{{c.idx, a}})
		}
		outs := s.eval(trials, true)
		s.learn(trials, outs, base)
		ok := map[int64]bool{}
		c.twoYearBest = -1
		for i, o := range outs {
			if !o.ok || !o.hasNext {
				continue
			}
			d := o.cost + o.nextCost - (base.cost + base.nextCost)
			if c.twoYearBest < 0 || d < c.twoYearBest {
				c.twoYearBest = max(d, 0)
			}
			if d < 0 {
				ok[trials[i][0].amount] = true
			}
		}
		if len(ok) == 0 {
			c.twoYears = true
		}
		out[c.idx] = ok
	}
	return out
}

// kindOrder lists the answer kinds in the order the dialog shows them.
func kindOrder(goal string) []string {
	if goal == "twoYears" {
		return []string{"simple", "twoYears", "most"}
	}
	return []string{"simple", "most", "twoYears"}
}

// finish writes the job: the answers, merged when identical, "Left out, and
// why", and the message.
func (b *builder) finish(elapsed time.Duration, nextErr string) (*engine.OptimizeJob, error) {
	started := time.Now()
	s := b.s
	job := &engine.OptimizeJob{State: "done", Tried: s.tried, Total: s.tried, Seconds: math.Round(elapsed.Seconds()*10) / 10,
		Answers: []engine.OptimizeAnswer{}, LeftOut: []engine.LeftOut{}, Notice: Notice}
	if s.halted == "stopped" || s.halted == "time" {
		job.State = "stopped"
	}
	used := map[int]bool{}
	keys := map[string]int{} // plan key -> index in Answers
	var merged []string
	for _, kind := range kindOrder(s.lim.Goal) {
		ps, ok := b.results[kind]
		if !ok || len(ps) == 0 {
			continue
		}
		ans, err := b.answer(kind, ps)
		if err != nil {
			return nil, err
		}
		if ans == nil {
			continue
		}
		k := keyOf(ps)
		if i, dup := keys[k]; dup {
			job.Answers[i].Merged = append(job.Answers[i].Merged, kind)
			merged = append(merged, kind)
			continue
		}
		keys[k] = len(job.Answers)
		job.Answers = append(job.Answers, *ans)
		for _, p := range ps {
			used[p.c] = true
		}
	}
	b.leftOver(used)
	sort.SliceStable(b.left, func(i, j int) bool { return b.left[i].order < b.left[j].order })
	for _, l := range b.left {
		job.LeftOut = append(job.LeftOut, l.out)
	}
	// Building the answer may figure previously unvisited prefixes. Include
	// those real combinations in the final count instead of moving progress
	// backwards when the running job is replaced by its completed snapshot.
	job.Tried, job.Total = s.tried, s.tried
	elapsed += time.Since(started)
	job.Seconds = math.Round(elapsed.Seconds()*10) / 10
	job.Message = b.message(job, merged, elapsed, nextErr)
	return job, nil
}

// answer builds one answer from its plan; nil when it saves nothing.
func (b *builder) answer(kind string, ps []pick) (*engine.OptimizeAnswer, error) {
	s := b.s
	two := kind == "twoYears"
	ob := objective{kind: kind, withNext: two}
	// every prefix of the plan, so each step's saving is measured on top of
	// the steps above it and the steps add up to the plan's saving
	prefixes := make([][]pick, len(ps))
	for i := range ps {
		prefixes[i] = append([]pick(nil), ps[:i+1]...)
	}
	outs := s.eval(prefixes, two)
	for _, o := range outs {
		if !ob.usable(o) {
			return nil, nil // stopped before the plan was figured
		}
	}
	final := outs[len(outs)-1]
	saving := ob.of(s.baseOut) - ob.of(final)
	if saving <= 0 {
		return nil, nil
	}
	ans := &engine.OptimizeAnswer{Kind: kind, Steps: []engine.AnswerStep{}, Saving: saving, Cash: []engine.CashNeed{}, Merged: []string{}, Name: b.name}
	body := &model.Scenario{Strategies: []model.Strategy{}, Notes: fmt.Sprintf("Suggested by Find the best plan on %s (%s).", dateWords(s.base.Today), goalWords(kind, s.env.Year))}
	prev := s.baseOut
	cash := map[string]int64{}
	for i, p := range ps {
		c := s.candOf(p.c)
		it := itemOf(final, c.id)
		step := engine.AnswerStep{Type: c.typ, Person: c.person, Title: c.title, Amount: p.amount, Saving: ob.of(prev) - ob.of(outs[i])}
		if it != nil && it.Card.Title != "" {
			step.Title = it.Card.Title
		}
		step.Words = stepWords(c, p.amount, step.Saving, it)
		ans.Steps = append(ans.Steps, step)
		body.Strategies = append(body.Strategies, model.Strategy{ID: c.id, Type: c.typ, Enabled: true, Params: c.paramsAt(p.amount)})
		if it != nil {
			for _, cn := range it.Cash {
				cash[cn.By] += cn.Amount
			}
		}
		prev = outs[i]
	}
	for _, by := range sortedKeys(cash) {
		ans.Cash = append(ans.Cash, strategies.CashNeed(cash[by], strategies.ParseDate(by)))
	}
	ans.TakeHome = strategies.Dollars(final.take)
	ans.Plan = *body
	// the engine's own run of the plan: the bottom line "Use this plan" shows
	run, err := s.eng.Prepare(b.work, b.h, b.year, &engine.PlanRequest{Name: b.name, Plan: body})
	if err != nil {
		return nil, err
	}
	ans.AtFiling = run.Result.ResultBox
	if engine.InputKey(run.Input) != engine.InputKey(final.in) {
		// a strategy whose moves depend on their order: the engine's run, in
		// the answer's order, is what the plan will show
		cost := yearCost(run.Calc)
		if two {
			cost += final.nextCost
		}
		ans.Saving = ob.of(s.baseOut) - cost
	}
	n := len(ans.Steps)
	ans.Title = fmt.Sprintf("%s · %s", kindTitle(kind, s.env.Year), plural(n, "step", "steps"))
	ans.Words = answerWords(ans, two, s.env.Year, net(run.Calc))
	return ans, nil
}

// itemOf finds a card of a figured plan by its strategy id.
func itemOf(o *outcome, id string) *strategies.Item {
	for _, it := range o.items {
		if it.ID == id {
			return it
		}
	}
	return nil
}

// kindTitle names an answer: "Simple", "Most for 2026", "Most over 2026 and
// 2027".
func kindTitle(kind string, year int) string {
	switch kind {
	case "simple":
		return "Simple"
	case "twoYears":
		return fmt.Sprintf("Most over %d and %d", year, year+1)
	}
	return fmt.Sprintf("Most for %d", year)
}

// goalWords says what an answer was found for, for the plan's notes.
func goalWords(kind string, year int) string {
	switch kind {
	case "simple":
		return "the most saving in at most 2 steps"
	case "twoYears":
		return fmt.Sprintf("least tax over %d and %d", year, year+1)
	}
	return fmt.Sprintf("least tax for %d", year)
}

// stepWords writes one step: "Harold's 401(k) +$14,500 (−$3,190)", "HSA
// +$3,750 by Apr 15 (−$825)", "Maria's 403(b) +$3,940, what her paychecks
// can carry (−$867)".
func stepWords(c *candidate, amount, saving int64, it *strategies.Item) string {
	w := c.short
	if c.with != nil {
		w += " +" + money(amount)
		if c.perPaycheck {
			w += " a paycheck"
		}
		if q := c.quick[amount]; q != "" && q != "all the room" {
			w += ", " + q
		}
	}
	if c.variant != "" {
		w += ", " + c.variant
	}
	if it != nil && len(it.Cash) > 0 {
		w += " by " + strategies.ShortDate(strategies.ParseDate(it.Cash[0].By))
	}
	switch {
	case saving > 0:
		w += " (−" + money(saving) + ")"
	case saving < 0:
		w += " (+" + money(-saving) + ")"
	}
	return w
}

// answerWords is an answer's line: "saves $5,188 · refund $3,666 ·
// take-home −$11,310 · cash $0".
func answerWords(a *engine.OptimizeAnswer, two bool, year int, bottom int64) string {
	saves := "saves " + money(a.Saving)
	if two {
		saves += fmt.Sprintf(" over %d and %d", year, year+1)
	}
	parts := []string{saves, refundWordsLower(bottom)}
	if a.TakeHome == 0 {
		parts = append(parts, "take-home unchanged")
	} else {
		parts = append(parts, "take-home "+signed(a.TakeHome))
	}
	if len(a.Cash) == 0 {
		parts = append(parts, "cash $0")
	} else {
		var cw []string
		for _, c := range a.Cash {
			cw = append(cw, money(c.Amount)+" by "+strategies.ShortDate(strategies.ParseDate(c.By)))
		}
		parts = append(parts, "cash "+joinWords(cw))
	}
	return strings.Join(parts, " · ")
}

// leftOver writes why each candidate no answer uses was left out.
func (b *builder) leftOver(used map[int]bool) {
	s := b.s
	usedIDs, said := map[string]bool{}, map[string]bool{}
	for i := range used {
		usedIDs[s.candOf(i).id] = true
	}
	for _, c := range append(append([]*candidate(nil), s.cands...), s.paying...) {
		// a card's other choices share its line
		if usedIDs[c.id] || said[c.id] {
			continue
		}
		said[c.id] = true
		why := ""
		switch {
		case c.paying && !c.tried:
			why = "no penalty expected"
		case !c.tried:
			why = "not tried: the search stopped first"
		case c.paying && c.bestGain <= 0 && c.refused["cash"] > 0:
			why = fmt.Sprintf("the penalty is left: paying it down needs more cash than the %s you could set aside", money(max(s.lim.Cash, 0)))
		case c.paying && c.bestGain <= 0 && c.refused["floor"] > 0:
			why = fmt.Sprintf("the penalty is left: withholding more would leave less than %s a paycheck", strategies.CentsMoney(s.lim.Floor))
		case c.paying && c.bestGain <= 0:
			why = "doesn't lower the penalty"
		case c.paying:
			why = "the plans above save more within your limits"
		case c.bestGain <= 0 && c.refused["cash"] > 0:
			why = fmt.Sprintf("needs more cash than the %s you could set aside", money(max(s.lim.Cash, 0)))
		case c.bestGain <= 0 && c.refused["floor"] > 0:
			why = fmt.Sprintf("would leave less than %s a paycheck", strategies.CentsMoney(s.lim.Floor))
		case c.bestGain <= 0:
			why = fmt.Sprintf("doesn't lower your %d tax", s.env.Year)
		case c.twoYears && c.twoYearBest == 0:
			why = "saves nothing over two years: it only moves tax from one year to the other"
		case c.twoYears:
			why = "costs more over two years"
		default:
			why = "the plans above save more within your limits"
		}
		b.leave(c.typ, c.title, why)
	}
}

// message is the line above the answers: "Tried 1,284 combinations in 2
// seconds. Two plans worth a look (the two-year answer was the same):".
func (b *builder) message(job *engine.OptimizeJob, merged []string, elapsed time.Duration, nextErr string) string {
	s := b.s
	n := len(job.Answers)
	if job.State == "stopped" {
		lead := fmt.Sprintf("Stopped after %s, with %s tried.", secondsWords(elapsed), plural(job.Tried, "combination", "combinations"))
		switch {
		case n == 0:
			return lead + " No plan found so far beats your current one."
		case n == 1:
			return lead + " This is the best plan found so far."
		}
		return lead + " These are the best plans found so far."
	}
	lead := fmt.Sprintf("Tried %s in %s.", plural(job.Tried, "combination", "combinations"), secondsWords(elapsed))
	if s.next == nil && nextErr != "" {
		lead += " " + nextErr
	}
	if n == 0 {
		return lead + " No plan beat your current one within these limits. Try more cash, or allow more kinds of strategies."
	}
	words := []string{"", "One plan", "Two plans", "Three plans"}[min(n, 3)]
	msg := lead + " " + words + " worth a look"
	if len(merged) > 0 {
		var parts []string
		for _, k := range merged {
			parts = append(parts, "the "+mergedWords(k, s.env.Year)+" answer was the same")
		}
		msg += " (" + joinWords(parts) + ")"
	}
	return msg + ":"
}

func mergedWords(kind string, year int) string {
	switch kind {
	case "simple":
		return "simple"
	case "twoYears":
		return "two-year"
	}
	return fmt.Sprintf("most for %d", year)
}

// secondsWords writes "less than a second", "1 second" or "2 seconds".
func secondsWords(d time.Duration) string {
	if d < time.Second {
		return "less than a second"
	}
	n := int(math.Round(d.Seconds()))
	return plural(n, "second", "seconds")
}

func sortedKeys[V any](m map[string]V) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

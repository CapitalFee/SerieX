package planning

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"seriextax/internal/calc"
	"seriextax/internal/engine"
	"seriextax/internal/strategies"
)

// The search of "Find the best plan" (final-ux 7). It works over whatever
// strategies are registered (package strategies), so a strategy a later
// track adds is tried as soon as it registers with Optimizer set:
//
//   - candidates: every offer of a registered strategy that the optimizer may
//     pick, that fits and whose deadline has not passed, within the
//     household's limits; S02 and S06 are never picked (their Def says so),
//     the filing status is never changed (it is compared and shown as T03),
//     and the paying strategies (S16, S17) are added last and only when a
//     penalty is expected;
//   - amounts: $0, every stop of the card's slider (found by calculator runs,
//     strategies.Evaluate), every $500 between, the slider's top, and the
//     amounts that use exactly the cash left or keep exactly the take-home
//     floor;
//   - a greedy pass (each round adds the card and amount that save the most
//     on top of the cards already chosen), then pairwise swaps (a chosen card
//     for one not chosen, and two chosen amounts moved against each other)
//     and local improvement (each card's amount tried again with the others
//     fixed), within a time budget;
//   - the same inputs always give the same answer: candidates and amounts
//     are tried in a fixed order and ties are broken by it, never by which
//     calculator run finished first.

// Limits are the optimizer's limits in the household's own words.
type Limits struct {
	Goal string // "tax", "twoYears" or "keepPaychecks"
	// Cash is the cash that could be set aside by the deadlines (dollars);
	// -1 means no limit.
	Cash int64
	// Floor is the take-home pay each paycheck keeps (cents).
	Floor int64
	// Gifts are the gifts planned anyway each year (dollars): giving moves
	// never give more than that.
	Gifts      int64
	SellAtLoss bool
	SellAtGain bool
	// LeaveAlone are the groups the search leaves alone: "retirement",
	// "health", "investments", "giving", "withholding".
	LeaveAlone map[string]bool
}

// leaveAloneGroups maps a "Leave alone" choice to the strategy types it
// covers: a catalog group (decision 6 of the build brief), and for
// "withholding" the W-4 change (S16).
func leftAlone(l Limits, typ string) (string, bool) {
	g := strategies.GroupOf(typ)
	for choice := range l.LeaveAlone {
		switch {
		case choice == "withholding" && typ == "s16":
			return choice, true
		case choice != "withholding" && choice == g:
			return choice, true
		}
	}
	return "", false
}

// candidate is one card the search may use: a strategy offer with the
// amounts it tries.
type candidate struct {
	idx    int
	def    *strategies.Def
	typ    string
	id     string // the strategy id in the plan: "s01-taxpayer", "s07"
	person string
	title  string // "Put more into Harold's 401(k)"
	short  string // "Harold's 401(k)"
	group  string
	params json.RawMessage // the offer's params
	// with returns the params with the main amount set; nil when the card has
	// no amount (it is on or off).
	with func(x int64) json.RawMessage
	main string // the params key of the card's slider
	// perPaycheck: the slider's amount is per paycheck ("Extra withholding
	// per paycheck"), so the words say "+$166 a paycheck"
	perPaycheck bool
	max         int64
	amounts     []int64 // ascending, all above 0; a card with no amount has one entry, 0
	quick       map[int64]string
	paying      bool
	timing      bool
	cash        bool // its money needs cash set aside
	payroll     bool // it changes paychecks
	// variant names another choice of the card ("through payroll, before
	// the last paycheck"); cards with the same id are one card's choices,
	// so a plan holds at most one of them.
	variant string

	// what the search learned about it, for "Left out, and why"
	tried    bool
	bestGain int64          // the most it saved alone on your return
	refused  map[string]int // why amounts alone were refused: "cash", "floor", "fit", "room"
	// twoYears: a timing move none of whose amounts saves over this year and
	// next; twoYearBest is the least its best amount adds over the two years
	// (0: it only moves tax from one year to the other).
	twoYears    bool
	twoYearBest int64
}

// paramsAt is the candidate's params with the amount set.
func (c *candidate) paramsAt(x int64) json.RawMessage {
	if c.with == nil {
		return c.params
	}
	return c.with(x)
}

// pick is one card of a plan at one amount.
type pick struct {
	c      int
	amount int64
}

// outcome is a plan the search figured.
type outcome struct {
	key   string
	picks []pick // in the order they were applied (by candidate)
	ok    bool
	why   string // a refused plan: "fit", "room", "cash", "floor", "paychecks" or "error"
	err   error
	items []*strategies.Item
	in    calc.Input
	res   *calc.Result
	cost  int64 // this year's total tax plus penalty
	cash  int64 // dollars
	take  int64 // take-home pay change, cents
	// next year, for the two-year answer
	next     *calc.Result
	nextCost int64
	hasNext  bool
}

// searcher runs the search for one household and year.
type searcher struct {
	ctx  context.Context // ends when Stop is pressed
	work context.Context // the calculator runs: never cut short

	eng      *engine.Engine
	env      *strategies.Env
	base     *engine.Run
	next     *nextYear // nil when next year can't be figured
	lim      Limits
	cands    []*candidate // the main candidates, in a fixed order
	paying   []*candidate // S16, S17: tried last, only with a penalty
	memo     map[string]*outcome
	edges    map[string]int64 // limit edges by limit, card and the other cards
	baseOut  *outcome
	deadline time.Time
	maxEvals int
	halted   string // "" while the search may go on; "stopped", "time" or "evals"

	mu       sync.Mutex
	tried    int
	total    int
	progress func(tried, total int)
}

// halt reports whether the search must stop: Stop was pressed, the time
// budget is spent, or the most combinations a search tries were tried.
func (s *searcher) halt() bool {
	if s.halted != "" {
		return true
	}
	switch {
	case s.ctx.Err() != nil:
		s.halted = "stopped"
	case !s.deadline.IsZero() && time.Now().After(s.deadline):
		s.halted = "time"
	case s.maxEvals > 0 && s.tried >= s.maxEvals:
		s.halted = "evals"
	}
	return s.halted != ""
}

func (s *searcher) count(n int) {
	s.mu.Lock()
	s.tried += n
	if s.tried > s.total {
		s.total = s.tried
	}
	t, tot := s.tried, s.total
	s.mu.Unlock()
	if s.progress != nil {
		s.progress(t, tot)
	}
}

// keyOf is the memo key of a set of picks (order-free: the moves of a plan
// change the return the same way in any order).
func keyOf(ps []pick) string {
	c := append([]pick(nil), ps...)
	sort.Slice(c, func(a, b int) bool { return c[a].c < c[b].c })
	var b strings.Builder
	for i, p := range c {
		if i > 0 {
			b.WriteByte(',')
		}
		b.WriteString(strconv.Itoa(p.c))
		b.WriteByte(':')
		b.WriteString(strconv.FormatInt(p.amount, 10))
	}
	return b.String()
}

// apply builds a plan's moves on your return in the given order, without
// running the calculator, and checks the limits.
func (s *searcher) apply(ps []pick) *outcome {
	o := &outcome{picks: ps, ok: true}
	st := strategies.NewStack(s.env)
	for i, p := range ps {
		c := s.candOf(p.c)
		it := &strategies.Item{Index: i, ID: c.id, Type: c.typ, Enabled: true, Params: c.paramsAt(p.amount), Def: c.def}
		if err := safeApply(c.def, st, it); err != nil {
			o.ok, o.why, o.err = false, "error", err
			return o
		}
		o.items = append(o.items, it)
		switch it.Card.Fit.State {
		case "doesntFit", "tooLate":
			o.ok, o.why = false, "fit"
			return o
		}
		if c.with != nil && it.Amount != p.amount {
			// the card asked for more than the room left after the cards
			// above it: the same plan as a smaller amount
			o.ok, o.why = false, "room"
			return o
		}
		for _, cn := range it.Cash {
			o.cash += cn.Amount
		}
		for _, pe := range it.Payroll {
			o.take += pe.Delta.TakeHome
			if s.lim.Goal == "keepPaychecks" && (pe.Delta.TakeHome != 0 || pe.Delta.FederalTax != 0) {
				o.ok, o.why = false, "paychecks"
				return o
			}
			if pe.NoStub && s.lim.Floor > 0 && pe.Delta.TakeHome != 0 {
				// without a pay stub the paychecks left are unknown, so the
				// take-home pay a paycheck keeps can't be checked
				o.ok, o.why = false, "stub"
				return o
			}
			if pe.TakeHomeKnown && !pe.NoStub && pe.Paychecks > 0 && pe.After < s.lim.Floor {
				o.ok, o.why = false, "floor"
				return o
			}
		}
	}
	if s.lim.Cash >= 0 && o.cash > s.lim.Cash {
		o.ok, o.why = false, "cash"
		return o
	}
	o.in = st.In
	return o
}

// safeApply runs a strategy's Apply and turns a panic of a strategy file
// into an error, so one broken strategy can't stop the search.
func safeApply(d *strategies.Def, st *strategies.Stack, it *strategies.Item) (err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("planning: strategy %s failed: %v", it.Type, r)
		}
	}()
	return d.Apply(st, it)
}

func (s *searcher) candOf(i int) *candidate {
	if i < len(s.cands) {
		return s.cands[i]
	}
	return s.paying[i-len(s.cands)]
}

// eval figures plans (in parallel, cached by input), with next year when
// withNext is set and next year can be figured. Plans figured before come
// from the memo.
func (s *searcher) eval(sols [][]pick, withNext bool) []*outcome {
	out := make([]*outcome, len(sols))
	var todo []*outcome
	seen := map[string]*outcome{}
	for i, ps := range sols {
		k := keyOf(ps)
		if o, ok := s.memo[k]; ok {
			out[i] = o
			continue
		}
		if o, ok := seen[k]; ok {
			out[i] = o
			continue
		}
		canon := append([]pick(nil), ps...)
		sort.Slice(canon, func(a, b int) bool { return canon[a].c < canon[b].c })
		o := s.apply(canon)
		o.key = k
		seen[k] = o
		out[i] = o
		todo = append(todo, o)
	}
	var ins []calc.Input
	var who []*outcome
	for _, o := range todo {
		if o.ok {
			ins, who = append(ins, o.in), append(who, o)
		}
	}
	if len(ins) > 0 {
		// a batch runs to its end even after Stop (Stop is checked between
		// batches), so the answers figured after it can use every plan
		res, errs := s.base.ComputeMany(s.work, ins)
		for i, o := range who {
			if errs[i] != nil {
				o.ok, o.why, o.err = false, "error", errs[i]
				continue
			}
			o.res, o.cost = res[i], yearCost(res[i])
		}
	}
	for _, o := range todo {
		s.memo[o.key] = o
	}
	s.count(len(todo))
	if withNext && s.next != nil {
		s.figureNext(out)
	}
	return out
}

// figureNext figures next year for plans that don't have it yet.
func (s *searcher) figureNext(os []*outcome) {
	var ins []calc.Input
	var who []*outcome
	done := map[*outcome]bool{}
	for _, o := range os {
		if o == nil || !o.ok || o.res == nil || o.hasNext || done[o] {
			continue
		}
		done[o] = true
		ins, who = append(ins, s.next.input(o.res, o.items)), append(who, o)
	}
	if len(ins) == 0 {
		return
	}
	res, errs := s.base.ComputeMany(s.work, ins)
	for i, o := range who {
		if errs[i] != nil {
			o.ok, o.why, o.err = false, "error", errs[i]
			continue
		}
		o.next, o.nextCost, o.hasNext = res[i], strategies.TotalTax(res[i]), true
	}
}

// objective is what a search run lowers.
type objective struct {
	kind     string // "most" (this year) or "twoYears"
	withNext bool
}

func (ob objective) of(o *outcome) int64 {
	if ob.withNext {
		return o.cost + o.nextCost
	}
	return o.cost
}

// usable reports whether an outcome can be compared under the objective.
func (ob objective) usable(o *outcome) bool {
	return o != nil && o.ok && o.res != nil && (!ob.withNext || o.hasNext)
}

// run is one search run's rules: the objective, the most steps, and which
// candidates and amounts it may use.
type runRules struct {
	obj      objective
	maxSteps int
	// amounts limits a candidate's amounts (the timing pre-screen); nil
	// allows every amount of every candidate.
	amounts map[int]map[int64]bool
}

func (r runRules) allowed(c *candidate, amount int64) bool {
	if r.amounts == nil {
		return true
	}
	a, ok := r.amounts[c.idx]
	if !ok {
		return true
	}
	return a[amount]
}

// clash reports whether a plan already holds another choice of the same
// card (the same strategy id).
func (s *searcher) clash(cur []pick, c *candidate) bool {
	for _, p := range cur {
		if p.c != c.idx && s.candOf(p.c).id == c.id {
			return true
		}
	}
	return false
}

func inSol(cur []pick, c int) int {
	for i, p := range cur {
		if p.c == c {
			return i
		}
	}
	return -1
}

func with(cur []pick, p pick) []pick {
	out := make([]pick, 0, len(cur)+1)
	out = append(out, cur...)
	return append(out, p)
}

func replaced(cur []pick, i int, p pick) []pick {
	out := append([]pick(nil), cur...)
	out[i] = p
	return out
}

func removed(cur []pick, i int) []pick {
	out := make([]pick, 0, len(cur))
	out = append(out, cur[:i]...)
	return append(out, cur[i+1:]...)
}

// best returns the trial that lowers the objective the most below the
// current one (ties: fewer dollars moved, then the earlier trial), or -1
// when none does by at least a dollar.
func best(cur *outcome, trials [][]pick, outs []*outcome, ob objective) int {
	bi := -1
	var bv, bd int64
	for i, o := range outs {
		if !ob.usable(o) {
			continue
		}
		v := ob.of(o)
		if v > ob.of(cur)-1 {
			continue
		}
		d := dollarsMoved(trials[i])
		if bi < 0 || v < bv || (v == bv && d < bd) {
			bi, bv, bd = i, v, d
		}
	}
	return bi
}

func dollarsMoved(ps []pick) int64 {
	var d int64
	for _, p := range ps {
		d += p.amount
	}
	return d
}

// greedy adds, round by round, the card and amount that lower the objective
// the most on top of the cards already chosen.
func (s *searcher) greedy(cur []pick, r runRules) []pick {
	for len(cur) < r.maxSteps && !s.halt() {
		curOut := s.eval([][]pick{cur}, r.obj.withNext)[0]
		var trials [][]pick
		for _, c := range s.cands {
			if inSol(cur, c.idx) >= 0 || s.clash(cur, c) {
				continue
			}
			for _, a := range s.amountsFor(cur, c) {
				if r.allowed(c, a) {
					trials = append(trials, with(cur, pick{c.idx, a}))
				}
			}
		}
		if len(trials) == 0 {
			break
		}
		outs := s.eval(trials, r.obj.withNext)
		if len(cur) == 0 {
			s.learn(trials, outs, curOut)
		}
		i := best(curOut, trials, outs, r.obj)
		if i < 0 {
			break
		}
		cur = trials[i]
	}
	return cur
}

// learn records what each candidate did alone on your return, for "Left
// out, and why".
func (s *searcher) learn(trials [][]pick, outs []*outcome, base *outcome) {
	for i, ps := range trials {
		if len(ps) != 1 {
			continue
		}
		c := s.candOf(ps[0].c)
		c.tried = true
		o := outs[i]
		if o == nil {
			continue
		}
		if !o.ok {
			if c.refused == nil {
				c.refused = map[string]int{}
			}
			c.refused[o.why]++
			continue
		}
		if o.res != nil {
			if g := base.cost - o.cost; g > c.bestGain {
				c.bestGain = g
			}
		}
	}
}

// swaps tries each chosen card replaced by a card not chosen, at each of its
// amounts, and keeps the best change while one helps.
func (s *searcher) swaps(cur []pick, r runRules) []pick {
	for round := 0; round < 6 && len(cur) > 0 && !s.halt(); round++ {
		curOut := s.eval([][]pick{cur}, r.obj.withNext)[0]
		var trials [][]pick
		for i := range cur {
			for _, c := range s.cands {
				others := removed(cur, i)
				if inSol(cur, c.idx) >= 0 || s.clash(others, c) {
					continue
				}
				for _, a := range s.amountsFor(others, c) {
					if r.allowed(c, a) {
						trials = append(trials, replaced(cur, i, pick{c.idx, a}))
					}
				}
			}
		}
		if len(trials) == 0 {
			break
		}
		outs := s.eval(trials, r.obj.withNext)
		i := best(curOut, trials, outs, r.obj)
		if i < 0 {
			break
		}
		cur = trials[i]
	}
	return cur
}

// exchanges moves two amounts against each other where two cards share a
// limit that holds one of them back (the cash set aside, the take-home pay a
// paycheck keeps): a card the limit holds below its top gets everything the
// limit lets through after another card is lowered (or taken out).
func (s *searcher) exchanges(cur []pick, r runRules) []pick {
	for round := 0; round < 4 && len(cur) > 0 && !s.halt(); round++ {
		curOut := s.eval([][]pick{cur}, r.obj.withNext)[0]
		var trials [][]pick
		for _, cj := range s.cands {
			j := inSol(cur, cj.idx)
			if cj.with == nil || (j < 0 && len(cur) >= r.maxSteps) || s.clash(cur, cj) {
				continue
			}
			others := cur
			if j >= 0 {
				if cur[j].amount >= cj.max {
					continue
				}
				others = removed(cur, j)
			}
			limit := s.holdsBack(others, cj)
			if limit == "" {
				continue
			}
			for _, p := range cur {
				ci := s.candOf(p.c)
				if p.c == cj.idx || !shares(ci, limit) {
					continue
				}
				lower := []int64{0}
				for _, a := range ci.amounts {
					if a < p.amount && r.allowed(ci, a) {
						lower = append(lower, a)
					}
				}
				for _, lo := range lower {
					rest := others
					if k := inSol(rest, p.c); k >= 0 {
						if lo == 0 {
							rest = removed(rest, k)
						} else {
							rest = replaced(rest, k, pick{p.c, lo})
						}
					}
					a := s.edgeFor(rest, cj, limit)
					if a <= 0 || !r.allowed(cj, a) || (j >= 0 && a <= cur[j].amount) {
						continue
					}
					// keep the stack order: the raised card stays where it was
					t := append([]pick(nil), cur...)
					if k := inSol(t, p.c); k >= 0 {
						if lo == 0 {
							t = removed(t, k)
						} else {
							t[k] = pick{p.c, lo}
						}
					}
					if k := inSol(t, cj.idx); k >= 0 {
						t[k] = pick{cj.idx, a}
					} else {
						t = with(t, pick{cj.idx, a})
					}
					trials = append(trials, t)
				}
			}
		}
		if len(trials) == 0 {
			break
		}
		outs := s.eval(trials, r.obj.withNext)
		i := best(curOut, trials, outs, r.obj)
		if i < 0 {
			break
		}
		cur = trials[i]
	}
	return cur
}

// holdsBack says which limit keeps a card below its top next to the other
// cards: "cash", "floor" or "" when none does.
func (s *searcher) holdsBack(others []pick, c *candidate) string {
	o := s.apply(with(others, pick{c.idx, c.max}))
	switch o.why {
	case "cash", "floor":
		return o.why
	}
	return ""
}

// shares reports whether a card uses a limit.
func shares(c *candidate, limit string) bool {
	switch limit {
	case "cash":
		return c.cash
	case "floor":
		return c.payroll
	}
	return false
}

// local tries each chosen card at each of its amounts (and out of the plan)
// with the others fixed, and keeps the best, pass after pass.
func (s *searcher) local(cur []pick, r runRules) []pick {
	for pass := 0; pass < 4 && !s.halt(); pass++ {
		changed := false
		for i := 0; i < len(cur) && !s.halt(); i++ {
			curOut := s.eval([][]pick{cur}, r.obj.withNext)[0]
			c := s.candOf(cur[i].c)
			trials := [][]pick{removed(cur, i)}
			for _, a := range s.amountsFor(removed(cur, i), c) {
				if a != cur[i].amount && r.allowed(c, a) {
					trials = append(trials, replaced(cur, i, pick{c.idx, a}))
				}
			}
			outs := s.eval(trials, r.obj.withNext)
			j := best(curOut, trials, outs, r.obj)
			if j < 0 {
				continue
			}
			cur = trials[j]
			changed = true
			if j == 0 {
				i-- // a card left the plan: the next one moved into its place
			}
		}
		if !changed {
			break
		}
	}
	return cur
}

// payingLast adds a paying strategy (S16, S17) at the end of the plan when
// the plan still has a penalty for paying too little.
func (s *searcher) payingLast(cur []pick, r runRules) []pick {
	if len(s.paying) == 0 || s.halt() {
		return cur
	}
	curOut := s.eval([][]pick{cur}, r.obj.withNext)[0]
	if !r.obj.usable(curOut) || penalty(curOut.res) <= 0 {
		return cur
	}
	var trials [][]pick
	for _, c := range s.paying {
		if s.clash(cur, c) {
			continue
		}
		for _, a := range s.amountsFor(cur, c) {
			trials = append(trials, with(cur, pick{c.idx, a}))
		}
		// making room: a card that uses the same limit (the cash set aside,
		// the take-home pay a paycheck keeps) a step lower or out of the
		// plan, and the paying move with what the limit then lets through
		if c.with == nil {
			continue
		}
		for _, limit := range []string{"cash", "floor"} {
			if !shares(c, limit) || s.holdsBack(cur, c) != limit {
				continue
			}
			for i, p := range cur {
				ci := s.candOf(p.c)
				if !shares(ci, limit) {
					continue
				}
				lower := []int64{0}
				for _, a := range ci.amounts {
					if a < p.amount && r.allowed(ci, a) {
						lower = append(lower, a)
					}
				}
				for _, lo := range lower {
					rest := removed(cur, i)
					if lo > 0 {
						rest = replaced(cur, i, pick{p.c, lo})
					}
					if a := s.edgeFor(rest, c, limit); a > 0 {
						trials = append(trials, with(rest, pick{c.idx, a}))
					}
				}
			}
		}
	}
	outs := s.eval(trials, r.obj.withNext)
	s.learnPaying(trials, outs, curOut)
	if i := best(curOut, trials, outs, r.obj); i >= 0 {
		return trials[i]
	}
	return cur
}

// learnPaying records what the paying moves did on top of a plan with a
// penalty, for "Left out, and why".
func (s *searcher) learnPaying(trials [][]pick, outs []*outcome, base *outcome) {
	for i, ps := range trials {
		c := s.candOf(ps[len(ps)-1].c)
		c.tried = true
		o := outs[i]
		if o == nil {
			continue
		}
		if !o.ok {
			if c.refused == nil {
				c.refused = map[string]int{}
			}
			c.refused[o.why]++
			continue
		}
		if o.res != nil {
			if g := base.cost - o.cost; g > c.bestGain {
				c.bestGain = g
			}
		}
	}
}

// amountsFor are the amounts a candidate tries next to other cards: its own
// amounts, plus the amount that uses exactly the cash left, the amount that
// keeps exactly the take-home floor, and the most its own room allows after
// the other cards (a 401(k) leaves less pay for extra withholding), when
// those limits cut it short.
func (s *searcher) amountsFor(others []pick, c *candidate) []int64 {
	if c.with == nil {
		return c.amounts
	}
	var extra []int64
	if c.cash && s.lim.Cash >= 0 {
		if x := s.edgeFor(others, c, "cash"); x > 0 {
			extra = append(extra, x)
		}
	}
	if c.payroll && s.lim.Goal != "keepPaychecks" {
		if x := s.edgeFor(others, c, "floor"); x > 0 {
			extra = append(extra, x)
		}
	}
	if len(others) > 0 {
		if x := s.edgeFor(others, c, "room"); x > 0 {
			extra = append(extra, x)
		}
	}
	if len(extra) == 0 {
		return c.amounts
	}
	out := append(append([]int64(nil), c.amounts...), extra...)
	sort.Slice(out, func(a, b int) bool { return out[a] < out[b] })
	return dedupe(out)
}

// edgeFor is edge for one limit, remembered for the same other cards.
func (s *searcher) edgeFor(others []pick, c *candidate, limit string) int64 {
	k := limit + "|" + strconv.Itoa(c.idx) + "|" + keyOf(others)
	if x, ok := s.edges[k]; ok {
		return x
	}
	x := s.edge(others, c, func(o *outcome) bool { return o.why != limit })
	s.edges[k] = x
	return x
}

// edge finds the largest amount of a candidate, to the whole dollar, that a
// limit lets through next to the other cards (holds says the limit let the
// plan through), when the top doesn't pass; 0 when the top passes or nothing
// does. It applies the moves only: no calculator run.
func (s *searcher) edge(others []pick, c *candidate, holds func(*outcome) bool) int64 {
	try := func(x int64) bool {
		o := s.apply(with(others, pick{c.idx, x}))
		return holds(o)
	}
	if try(c.max) {
		return 0
	}
	step := strategies.StepFor(s.env)
	lo, hi := int64(0), c.max
	for hi-lo > step {
		m := (lo + hi) / 2 / step * step
		if m <= lo {
			m = lo + step
		}
		if m >= hi {
			break
		}
		if try(m) {
			lo = m
		} else {
			hi = m
		}
	}
	// whole dollars at the edge: the limit itself may sit between steps
	for d := int64(0); d < step && hi-lo > 1; d++ {
		m := (lo + hi) / 2
		if try(m) {
			lo = m
		} else {
			hi = m
		}
	}
	return lo
}

func dedupe(xs []int64) []int64 {
	out := xs[:0]
	for i, x := range xs {
		if i == 0 || x != xs[i-1] {
			out = append(out, x)
		}
	}
	return out
}

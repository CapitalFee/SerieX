package planning

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log"
	"sort"
	"strings"
	"sync"
	"time"

	"seriextax/internal/apperr"
	"seriextax/internal/engine"
	"seriextax/internal/model"
	"seriextax/internal/store"
	"seriextax/internal/strategies"
)

// "Find the best plan" (final-ux 7): the request, the job that runs the
// search in the background with progress and Stop, and the search's answers.

// Budget is the time a search may take before it stops with the best plans
// found so far (final-ux 7: "within a 5-second budget").
const Budget = 5 * time.Second

// MaxCombinations is the most combinations one search tries, whatever the
// time: a household with many strategies stops here before the budget.
const MaxCombinations = 20000

// Notice is said under every answer (final-ux 7).
const Notice = "Suggestions, not tax advice. It can't know everything about your life: check each step before you act."

// Request is an OptimizeRequest with the fields the client sent: a limit
// left out takes the household's own value (Planning details) or the
// dialog's default.
type Request struct {
	engine.OptimizeRequest
	Given map[string]bool
}

// ReadRequest reads an OptimizeRequest body and notes which fields it holds.
func ReadRequest(body []byte) (Request, error) {
	var r Request
	if len(bytes.TrimSpace(body)) == 0 {
		body = []byte("{}")
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(body, &fields); err != nil {
		return r, apperr.BadRequest("The request is not a JSON object.")
	}
	r.Given = map[string]bool{}
	for k, v := range fields {
		if string(bytes.TrimSpace(v)) != "null" {
			r.Given[k] = true
		}
	}
	if err := json.Unmarshal(body, &r.OptimizeRequest); err != nil {
		var ute *json.UnmarshalTypeError
		if ok := asTypeError(err, &ute); ok {
			return r, apperr.Validation(ute.Field, "%q has the wrong kind of value.", ute.Field)
		}
		return r, apperr.BadRequest("The request could not be read.")
	}
	return r, r.check()
}

func asTypeError(err error, target **json.UnmarshalTypeError) bool {
	if e, ok := err.(*json.UnmarshalTypeError); ok {
		*target = e
		return true
	}
	return false
}

// goals are the answers to "What matters most?".
var goals = map[string]bool{"tax": true, "twoYears": true, "keepPaychecks": true}

// leaveAloneChoices are the groups the dialog can leave alone.
var leaveAloneChoices = map[string]bool{"retirement": true, "health": true, "investments": true, "giving": true, "withholding": true}

// check refuses limits the search can't use.
func (r Request) check() error {
	if r.Goal != "" && !goals[r.Goal] {
		return apperr.Validation("goal", "Choose what matters most: \"tax\" (least tax this year), \"twoYears\" (least tax over this year and next) or \"keepPaychecks\" (least tax without changing paychecks).")
	}
	for _, f := range []struct {
		name string
		v    int64
		what string
	}{{"cash", r.Cash, "Cash you could set aside"}, {"keepPerPaycheck", r.KeepPerPaycheck, "Keep at least per paycheck"}, {"plannedGifts", r.PlannedGifts, "Gifts you plan anyway"}} {
		if f.v < 0 {
			return apperr.Validation(f.name, "%s can't be negative.", f.what)
		}
		if f.v > 100_000_000 {
			return apperr.Validation(f.name, "%s is too large.", f.what)
		}
	}
	seen := map[string]bool{}
	for i, g := range r.LeaveAlone {
		if !leaveAloneChoices[g] {
			return apperr.Validation(fmt.Sprintf("leaveAlone.%d", i), "%q isn't something the search can leave alone: use retirement, health, investments, giving or withholding.", g)
		}
		if seen[g] {
			return apperr.Validation(fmt.Sprintf("leaveAlone.%d", i), "%q is listed twice.", g)
		}
		seen[g] = true
	}
	return nil
}

// limits resolves the request against the household: a limit left out takes
// Planning details (the take-home floor, gifts planned anyway) or the
// dialog's default (no cash limit, selling at a loss OK, not at a gain).
func (r Request) limits(env *strategies.Env) Limits {
	l := Limits{Goal: r.Goal, Cash: -1, Floor: env.Floor(), Gifts: int64(env.Data().Sections.Planning.PlannedGifts) / 100,
		SellAtLoss: true, LeaveAlone: map[string]bool{}}
	if l.Goal == "" {
		l.Goal = "tax"
	}
	if r.Given["cash"] {
		l.Cash = r.Cash
	}
	if r.Given["keepPerPaycheck"] {
		l.Floor = r.KeepPerPaycheck * 100
	}
	if r.Given["plannedGifts"] {
		l.Gifts = r.PlannedGifts
	}
	if r.Given["sellAtLoss"] {
		l.SellAtLoss = r.SellAtLoss
	}
	if r.Given["sellAtGain"] {
		l.SellAtGain = r.SellAtGain
	}
	for _, g := range r.LeaveAlone {
		l.LeaveAlone[g] = true
	}
	return l
}

// RunOptions tune one search.
type RunOptions struct {
	Budget   time.Duration // 0: Budget
	MaxEvals int           // 0: MaxCombinations
	// Progress hears the combinations tried so far and the expected total.
	Progress func(tried, total int)
	// Name is the name "Use this plan" gives the plans ("Suggested, Nov 1").
	Name string
}

// Optimize runs the search for a year and returns the finished job (its id
// is left empty). It stops early when ctx ends (Stop) or the budget is spent,
// and then answers with the best plans found so far.
func Optimize(ctx context.Context, eng *engine.Engine, h *store.Household, year int, req Request, opt RunOptions) (*engine.OptimizeJob, error) {
	start := time.Now()
	b, err := newBuilder(ctx, eng, h, year, req, opt, start)
	if err != nil {
		return nil, err
	}
	b.search()
	return b.finish(time.Since(start), b.nextErr)
}

// newBuilder sets up a search: your return, next year, the candidates.
func newBuilder(ctx context.Context, eng *engine.Engine, h *store.Household, year int, req Request, opt RunOptions, start time.Time) (*builder, error) {
	if err := req.check(); err != nil {
		return nil, err
	}
	if opt.Budget <= 0 {
		opt.Budget = Budget
	}
	if opt.MaxEvals <= 0 {
		opt.MaxEvals = MaxCombinations
	}
	// what the search figures after Stop (the answers) must still be figured
	work := context.WithoutCancel(ctx)
	base, err := eng.Prepare(work, h, year, nil)
	if err != nil {
		return nil, err
	}
	if base.Kind != store.KindReturn && base.Kind != store.KindPlanning {
		return nil, apperr.Conflict("Find the best plan works on a return or a planning year, not on last year's numbers.")
	}
	env, err := strategies.NewEnv(base, base, engine.PlanBand{Name: "Suggested"})
	if err != nil {
		return nil, err
	}
	if opt.Name == "" {
		opt.Name = "Suggested, " + strategies.ShortDate(base.Today)
	}
	s := &searcher{ctx: ctx, work: work, eng: eng, env: env, base: base, lim: req.limits(env), memo: map[string]*outcome{}, edges: map[string]int64{},
		deadline: start.Add(opt.Budget), maxEvals: opt.MaxEvals, progress: opt.Progress}
	nextErr := ""
	if ny, err := loadNextYear(work, eng, h, base); err == nil {
		s.next = ny
	} else {
		nextErr = plainError(err)
	}
	b := &builder{s: s, h: h, year: year, name: opt.Name, work: work, nextErr: nextErr}
	if err := b.candidates(); err != nil {
		return nil, err
	}
	s.total = b.estimate()
	s.count(0)
	s.baseOut = s.eval([][]pick{nil}, s.next != nil)[0]
	if !s.baseOut.ok {
		return nil, fmt.Errorf("planning: your return can't be figured: %v", s.baseOut.err)
	}
	return b, nil
}

// builder holds one search and what it found.
type builder struct {
	s       *searcher
	h       *store.Household
	year    int
	name    string
	work    context.Context
	nextErr string // why next year can't be figured

	left    []leftOut
	results map[string][]pick // answer kind -> plan
	prescan map[int]map[int64]bool
}

// leftOut is one "Left out, and why" line before it is written.
type leftOut struct {
	order int // strategy type order, then offer
	out   engine.LeftOut
}

func (b *builder) leave(typ, title, why string) {
	n := len(b.left)
	b.left = append(b.left, leftOut{order: typeOrder(typ)*1000 + n, out: engine.LeftOut{Type: typ, Title: title, Why: why}})
}

func typeOrder(typ string) int {
	var n int
	fmt.Sscanf(typ, "s%d", &n)
	return n
}

// shortTitles name a strategy type in "Left out, and why" when the line is
// about the type as a whole (final-ux 7's words).
var shortTitles = map[string]string{
	"s01": "Workplace retirement plan", "s02": "Roth or traditional", "s03": "Traditional IRA", "s04": "Health savings account",
	"s05": "Self-employed retirement plan", "s06": "Roth conversion", "s07": "Selling at a loss", "s08": "Gains at 0%",
	"s09": "Bunching gifts", "s10": "Stock instead of cash", "s11": "Giving from an IRA", "s12": "Paying bills early",
	"s13": "Moving income to next year", "s14": "Filing separately", "s15": "Itemizing anyway", "s16": "Withholding",
	"s17": "Estimated payment", "s18": "Dependent care account",
}

func shortTitle(typ string) string {
	if t := shortTitles[typ]; t != "" {
		return t
	}
	if d := strategies.Lookup(typ); d != nil {
		return d.Title
	}
	return typ
}

// candidates turns every registered strategy's offers into candidates, or
// into a "Left out, and why" line.
func (b *builder) candidates() error {
	s := b.s
	env := s.env
	registered := map[string]bool{}
	for _, typ := range strategies.Types() {
		registered[typ] = true
	}
	type pending struct {
		c  *candidate
		it *strategies.Item
	}
	var todo []pending
	for n := 1; n <= 18; n++ {
		typ := fmt.Sprintf("s%02d", n)
		if typ == "s14" {
			b.filingStatusLine()
			continue
		}
		if !registered[typ] {
			b.leave(typ, shortTitle(typ), "being built: this version of SerieX Tax can't try it yet")
			continue
		}
		def := strategies.Lookup(typ)
		if !def.Optimizer {
			b.leave(typ, shortTitle(typ), neverWhy(typ))
			continue
		}
		offers := safeOffers(def, env)
		if len(offers) == 0 {
			continue
		}
		for _, o := range offers {
			title := o.Title
			if title == "" {
				title = def.Title
			}
			if o.Fit == "doesntFit" || o.Fit == "tooLate" {
				b.leave(typ, title, lowerFirst(o.Why))
				continue
			}
			if choice, ok := leftAlone(s.lim, typ); ok {
				b.leave(typ, title, fmt.Sprintf("left alone, as you asked (%s)", leaveAloneWords[choice]))
				continue
			}
			if typ == "s07" && !s.lim.SellAtLoss {
				b.leave(typ, title, "you said selling at a loss isn't OK")
				continue
			}
			if typ == "s08" && !s.lim.SellAtGain {
				b.leave(typ, title, "you said selling at a gain isn't OK")
				continue
			}
			id := typ
			if o.Person != "" {
				id = typ + "-" + o.Person
			}
			params := strategies.Encode(o.Params)
			if o.Params == nil {
				params = json.RawMessage("null")
			}
			first, it, why := b.candidate(def, id, o.Person, title, params, "")
			if first == nil {
				b.leave(typ, title, why)
				continue
			}
			todo = append(todo, pending{first, it})
			// the card's other choices (an HSA through payroll instead of
			// directly), when they change what the move needs (cash set
			// aside or paychecks) or how far it goes (its slider's top)
			for _, v := range choiceVariants(it, params) {
				c, vit, _ := b.candidate(def, id, o.Person, title, v.params, v.label)
				if c != nil && (c.cash != first.cash || c.payroll != first.payroll || c.max != first.max) {
					todo = append(todo, pending{c, vit})
				}
			}
		}
	}
	// These cards need the taxpayer's own reviewed transaction amounts.
	for _, typ := range []string{"s20", "s21", "s22"} {
		b.leave(typ, shortTitle(typ), "add manually after verifying eligibility and the deductible costs")
	}
	// the amounts each card tries: its slider's stops, found by calculator
	// runs as the Plan step finds them, and every $500 between
	stops := make([][]engine.QuickPick, len(todo))
	var wg sync.WaitGroup
	for i, p := range todo {
		if p.c.with == nil {
			continue
		}
		wg.Add(1)
		go func(i int, c *candidate) {
			defer wg.Done()
			stops[i] = b.sliderStops(c)
		}(i, p.c)
	}
	wg.Wait()
	for i, p := range todo {
		c := p.c
		if c.with != nil {
			c.amounts = amountGrid(c.max, p.it.Stops, stops[i])
			for _, q := range stops[i] {
				if q.Label != "" && q.Amount > 0 && q.Amount <= c.max {
					c.quick[q.Amount] = lowerFirst(q.Label)
				}
			}
		}
		if c.paying {
			c.idx = -1
			s.paying = append(s.paying, c)
			continue
		}
		c.idx = len(s.cands)
		s.cands = append(s.cands, c)
	}
	for _, c := range s.paying {
		c.idx = len(s.cands) + indexOf(s.paying, c)
	}
	return nil
}

// candidate applies one offer (or one of its choices) on your return and
// makes it a candidate, or says why it is left out.
func (b *builder) candidate(def *strategies.Def, id, person, title string, params json.RawMessage, variant string) (*candidate, *strategies.Item, string) {
	s := b.s
	env := s.env
	typ := def.Type
	c := &candidate{def: def, typ: typ, id: id, person: person, title: title, group: strategies.GroupOf(typ), params: params,
		paying: def.Paying, timing: timingTypes[typ], quick: map[int64]string{}, variant: variant}
	it := &strategies.Item{ID: id, Type: typ, Enabled: true, Params: params, Def: def}
	if err := safeApply(def, strategies.NewStack(env), it); err != nil {
		return nil, nil, lowerFirst(plainError(err))
	}
	if st := it.Card.Fit.State; st == "doesntFit" || st == "tooLate" {
		return nil, nil, lowerFirst(it.Card.Fit.Reason)
	}
	if it.Card.Title != "" {
		c.title = it.Card.Title
	}
	c.short = it.Short
	if c.short == "" {
		c.short = c.title
	}
	top := it
	if it.Main != "" && it.WithAmount != nil {
		if it.Amount == 0 && it.Max > 0 && !def.Paying {
			// a card that starts at $0 asks for the amount (S13: "Type the
			// amount you could move"): only the household knows it
			return nil, nil, "only you know how much is possible, so the search doesn't pick an amount: try it in a plan with your own amount"
		}
		c.with, c.max, c.main = it.WithAmount, it.Max, it.Main
		for _, ctl := range it.Card.Controls {
			if l := strings.ToLower(ctl.Label); ctl.ID == it.Main && (strings.Contains(l, "per paycheck") || strings.Contains(l, "each paycheck")) {
				c.perPaycheck = true // S16: "Extra withholding per paycheck"
			}
		}
		if c.group == "giving" && c.max > s.lim.Gifts {
			c.max = s.lim.Gifts
		}
		if c.max <= 0 {
			if c.group == "giving" && s.lim.Gifts <= 0 {
				return nil, nil, "no gifts planned (gifts you plan anyway: $0)"
			}
			return nil, nil, "no room left for " + yearWords(env.Year)
		}
		// what its money needs, at the top of its slider
		top = &strategies.Item{ID: id, Type: typ, Enabled: true, Params: c.with(c.max), Def: def}
		if err := safeApply(def, strategies.NewStack(env), top); err != nil {
			return nil, nil, lowerFirst(plainError(err))
		}
	} else {
		c.amounts = []int64{0}
	}
	c.cash, c.payroll = len(top.Cash) > 0, len(top.Payroll) > 0
	if s.lim.Goal == "keepPaychecks" && c.payroll {
		return nil, nil, "it changes paychecks, and you asked for the least tax without changing them"
	}
	for _, pe := range top.Payroll {
		if pe.NoStub && s.lim.Floor > 0 {
			who := env.Possessive(pe.Person)
			return nil, nil, fmt.Sprintf("needs %s latest pay stub (Documents, %s W-2, Estimate from a pay stub), so the search can keep at least %s a paycheck",
				who, who, strategies.CentsMoney(s.lim.Floor))
		}
	}
	return c, it, ""
}

// variant is one other choice of a card: its params and its words.
type variant struct {
	params json.RawMessage
	label  string
}

// choiceVariants are a card's other choices: each option of each "choice"
// control other than the one in use, with the params that pick it.
func choiceVariants(it *strategies.Item, params json.RawMessage) []variant {
	var out []variant
	for _, ctl := range it.Card.Controls {
		if ctl.Kind != "choice" || ctl.ID == it.Main {
			continue
		}
		for _, opt := range ctl.Options {
			if opt.Value == ctl.Text || opt.Value == "" {
				continue
			}
			p, err := setParam(params, ctl.ID, opt.Value)
			if err != nil {
				continue
			}
			out = append(out, variant{params: p, label: lowerFirst(opt.Label)})
			if len(out) >= 4 {
				return out
			}
		}
	}
	return out
}

// setParam sets one key of a params object.
func setParam(params json.RawMessage, key, value string) (json.RawMessage, error) {
	m := map[string]json.RawMessage{}
	if t := bytes.TrimSpace(params); len(t) > 0 && string(t) != "null" {
		if err := json.Unmarshal(params, &m); err != nil {
			return nil, err
		}
	}
	v, err := json.Marshal(value)
	if err != nil {
		return nil, err
	}
	m[key] = v
	return json.Marshal(m)
}

func indexOf(cs []*candidate, c *candidate) int {
	for i, x := range cs {
		if x == c {
			return i
		}
	}
	return -1
}

var leaveAloneWords = map[string]string{"retirement": "retirement", "health": "health account", "investments": "investments",
	"giving": "giving", "withholding": "withholding"}

// neverWhy says why the search never picks a strategy (final-ux 7).
func neverWhy(typ string) string {
	switch typ {
	case "s02":
		return "never suggested (Roth money raises this year's tax; its payoff comes in later years)"
	case "s06":
		return "never suggested (its payoff comes in later years)"
	case "s15":
		return "never suggested (SerieX already takes the larger deduction)"
	}
	return "never suggested by the search"
}

// filingStatusLine compares filing separately (final-ux 7: "filing status is
// never changed by the optimizer; it is always compared and shown as T03").
func (b *builder) filingStatusLine() {
	sep, err := b.s.base.Separate(b.work)
	if err != nil || sep == nil {
		return
	}
	why := ""
	switch {
	case sep.Difference > 0:
		why = fmt.Sprintf("costs %s more", money(sep.Difference))
	case sep.Difference < 0:
		why = fmt.Sprintf("would save %s, but the search never changes the filing status: check the comparison yourself", money(-sep.Difference))
	default:
		why = "comes to the same tax as filing jointly"
	}
	b.leave("s14", shortTitle("s14"), why)
}

// safeOffers lists a strategy's offers; a strategy file that panics offers
// nothing (and is logged), so one broken strategy can't stop the search.
func safeOffers(d *strategies.Def, env *strategies.Env) (out []strategies.Offer) {
	defer func() {
		if r := recover(); r != nil {
			log.Printf("planning: strategy %s offers failed: %v", d.Type, r)
			out = nil
		}
	}()
	return d.Offers(env)
}

// sliderStops figures a card's slider stops and quick picks the way the Plan
// step shows them (a one-card plan through strategies.Evaluate, limited to
// that card's stops).
func (b *builder) sliderStops(c *candidate) []engine.QuickPick {
	p := &model.Scenario{Strategies: []model.Strategy{{ID: c.id, Type: c.typ, Enabled: true, Params: c.params}}}
	res, err := strategies.Evaluate(b.work, b.s.eng, b.h, b.year, engine.PlanRequest{Name: b.name, Plan: p, Card: c.id})
	if err != nil {
		return nil
	}
	var out []engine.QuickPick
	for _, card := range res.Cards {
		if card.ID != c.id {
			continue
		}
		for _, ctl := range card.Controls {
			if ctl.ID != c.main || ctl.Kind != "amount" {
				continue
			}
			for _, st := range ctl.Stops {
				out = append(out, engine.QuickPick{Amount: st.Amount})
			}
			out = append(out, ctl.QuickPicks...)
		}
	}
	return out
}

// amountGrid is a card's amounts: every $500 up to its top, the top, and the
// stops (above 0 and up to the top), ascending.
func amountGrid(top int64, known []engine.Stop, found []engine.QuickPick) []int64 {
	var out []int64
	for x := int64(500); x < top; x += 500 {
		out = append(out, x)
	}
	out = append(out, top)
	for _, st := range known {
		if st.Amount > 0 && st.Amount <= top {
			out = append(out, st.Amount)
		}
	}
	for _, q := range found {
		if q.Amount > 0 && q.Amount <= top {
			out = append(out, q.Amount)
		}
	}
	sort.Slice(out, func(a, b int) bool { return out[a] < out[b] })
	return dedupe(out)
}

// estimate is the number of combinations the search expects to try, for the
// progress line ("640 of 1,284"); the job's total ends at what it tried.
func (b *builder) estimate() int {
	n, a := 0, 0
	for _, c := range b.s.cands {
		n++
		a += len(c.amounts)
	}
	if n == 0 {
		return 1
	}
	steps := min(n, 6)
	per := a*steps - a*steps*(steps-1)/(2*n) + 4*a + 2*a*steps
	runs := 2
	if b.s.next != nil {
		runs = 3
	}
	pay := 0
	for _, c := range b.s.paying {
		pay += len(c.amounts) * runs
	}
	return per*runs + pay + 1
}

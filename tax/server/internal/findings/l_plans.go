package findings

import (
	"fmt"
	"slices"
	"strconv"
	"strings"

	"seriextax/internal/engine"
	"seriextax/internal/model"
	"seriextax/internal/strategies"
)

// The L group: a plan's moves and their timing (final-ux 5, L01 and L02).
// They are made on a plan's what-if, from the plan's own strategies, read
// through track B7a's internal/strategies the way the Plan step reads them:
// every enabled move is applied again in stack order, on the run the moves
// start from, as the engine's plan hook (strategies.Apply) applies them.
func init() {
	Register(Group{ID: "L", Codes: []string{"L01", "L02"}, Find: planMoves})
}

func planMoves(c *Context) {
	if !c.Plan() || c.Run.Plan == nil {
		return
	}
	moves := c.replayPlan()
	l01WashSale(c, moves)
	l02TooLate(c, moves)
}

// planPart is the id part of the plan a finding belongs to ("plan:3"; 0 for
// a plan not saved yet), so the same strategy id in two plans keeps two
// decisions.
func (c *Context) planPart() []string {
	id := int64(0)
	if c.Result.Plan != nil {
		id = c.Result.Plan.ID
	}
	return []string{"plan", strconv.FormatInt(id, 10)}
}

// planMove is one enabled move of a plan, applied again in stack order.
type planMove struct {
	strategy model.Strategy
	item     *strategies.Item // its card: fit, deadline, person
	sold     []string         // the investments of Planning details it sells part of (their ids)
}

// replayPlan applies the plan's enabled moves again in stack order, as the
// engine's plan hook does ("what if" facts are already in the start run),
// and records what each move sells of the investments of Planning details:
// a strategy that sells part of an investment records the value it used with
// Stack.Use under "holding:<id>" (internal/strategies, s07_holdings.go).
func (c *Context) replayPlan() []planMove {
	start := c.planStart()
	if start == nil {
		return nil
	}
	env, err := strategies.NewEnv(start, c.Run.Base, engine.PlanBand{})
	if err != nil {
		return nil
	}
	holdings := c.Data.Sections.Planning.Investments
	used := make([]int64, len(holdings))
	st := strategies.NewStack(env)
	var out []planMove
	for i, s := range c.Run.Plan.Strategies {
		if !s.Enabled || s.Type == engine.StrategyWhatIf {
			continue
		}
		def := strategies.Lookup(s.Type)
		if def == nil {
			continue
		}
		it := &strategies.Item{Index: i, ID: s.ID, Type: s.Type, Enabled: true, Params: s.Params, Def: def}
		if err := def.Apply(st, it); err != nil {
			break // the plan hook stops at a move it can't apply
		}
		m := planMove{strategy: s, item: it}
		for j, h := range holdings {
			if u := st.Used(holdingKey(h.ID)); u > used[j] {
				used[j] = u
				m.sold = append(m.sold, h.ID)
			}
		}
		out = append(out, m)
	}
	return out
}

// holdingKey is the Stack.Use key of an investment of Planning details.
func holdingKey(id string) string { return "holding:" + id }

// planStart is the run the plan's moves start from, as the engine hands it
// to the plan hook: your return, or, when the plan has "what if" facts, your
// return with those facts (the plan run's own workpaper, whose calculator
// result the engine figured just before the moves and keeps in its cache).
func (c *Context) planStart() *engine.Run {
	base := c.Run.Base
	if base == nil || base.Calc == nil {
		return nil
	}
	if c.Work == base.Work {
		return base
	}
	res, err := c.Run.Compute(c.Work.Input)
	if err != nil {
		return nil
	}
	start := *c.Run
	start.Input, start.Calc = c.Work.Input, res
	return &start
}

// ---------------------------------------------------------------------------
// L01 (check): the plan sells an investment at a loss (strategy S07), and
// the same fund is held in another account of the household (an IRA, the
// spouse's account): a buy there within 30 days before or after the sale,
// reinvested dividends included, disallows the loss (Internal Revenue Code
// section 1091; Publication 550). Only the investments the plan's S07 amount
// reaches count. The household file keeps each investment's account but not
// its purchase dates (Planning details), so the finding names the other
// account rather than the date of a buy.

// washSaleDays is the window of the 30-day rule, before and after the sale.
const washSaleDays = 30

func l01WashSale(c *Context, moves []planMove) {
	hs := c.Data.Sections.Planning.Investments
	for _, m := range moves {
		if m.strategy.Type != "s07" {
			continue
		}
		for _, id := range m.sold {
			i := slices.IndexFunc(hs, func(h model.Holding) bool { return h.ID == id })
			if i < 0 {
				continue
			}
			h := hs[i]
			if h.CostBasis <= h.Value || fundKey(h.Description) == "" {
				continue // sold at a gain, or no name to compare
			}
			var others []string
			for _, o := range hs {
				if o.ID == h.ID || fundKey(o.Description) != fundKey(h.Description) || accountKey(o.Account) == accountKey(h.Account) {
					continue
				}
				if name := accountName(o.Account); !slices.Contains(others, name) {
					others = append(others, name)
				}
			}
			if len(others) == 0 {
				continue
			}
			fund := strings.TrimSpace(h.Description)
			holds, buys := "holds", "buys"
			if len(others) > 1 {
				holds, buys = "hold", "buy"
			}
			c.Add(engine.Finding{
				ID: ID("L01", append(c.planPart(), h.ID)...), Code: "L01", Kind: Check,
				Title: fmt.Sprintf("%s also %s %s.", Cap(Join(others)), holds, fund),
				Why: fmt.Sprintf("If %s %s it within %d days before or after a sale at a loss, reinvested dividends included, the loss doesn't count (%d-day rule).",
					Join(others), buys, washSaleDays, washSaleDays),
				Buttons: []engine.FindingButton{Open("Open the strategy", StrategyTarget("s07"))},
			})
		}
	}
}

// fundKey compares fund names: case, spaces and punctuation don't matter.
func fundKey(s string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(s) {
		if r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r > 127 {
			b.WriteRune(r)
		}
	}
	return b.String()
}

func accountKey(s string) string { return fundKey(s) }

// accountName names an account in a sentence ("another account" when it has
// no name).
func accountName(s string) string {
	if s = strings.TrimSpace(s); s != "" {
		return s
	}
	return "another account"
}

// ---------------------------------------------------------------------------
// L02 (note): a move of the plan whose deadline has passed ("Too late for
// 2026: the last 2026 paycheck has passed. Try it for 2027."). Each enabled
// move's strategy says whether its deadline passed (Fit "tooLate", with the
// reason in words).

func l02TooLate(c *Context, moves []planMove) {
	next := c.Year + 1
	nextYear := slices.Contains(model.TaxYears, next)
	for _, m := range moves {
		it := m.item
		if it.Card.Fit.State != "tooLate" {
			continue
		}
		title, why := Sentences(it.Card.Fit.Reason)
		if reason, more := strategies.TooLateReason(it.Card.Fit.Reason); reason != "" {
			// the cards say "Too late for 2026, try it for 2027. <Reason>."
			// (final-ux 3.7); L02 has its own words (final-ux 5)
			title, why = fmt.Sprintf("Too late for %d: %s.", c.Year, reason), more
			if nextYear {
				why = strings.TrimSpace(fmt.Sprintf("Try it for %d. %s", next, more))
			}
		} else if !nextYear {
			why = ""
		}
		if title == "" {
			title = fmt.Sprintf("Too late for %d.", c.Year)
		}
		var buttons []engine.FindingButton
		if nextYear {
			buttons = append(buttons, Action(ButtonTryNextYear, fmt.Sprintf("Try it for %d", next), strategyFor(m.strategy.Type, it.Card.Person)))
		}
		c.Add(engine.Finding{
			ID: ID("L02", append(c.planPart(), m.strategy.ID)...), Code: "L02", Kind: Note,
			Title: title, Why: why, Buttons: buttons,
		})
	}
}

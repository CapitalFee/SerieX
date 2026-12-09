package strategies

import (
	"fmt"
	"strings"

	"seriextax/internal/calc"
	"seriextax/internal/model"
)

// Helpers for the strategies that sell or give investments (S07 losses, S08
// gains at 0%, S10 stock instead of cash, S13 a sale moved), track B7b: the
// investments of Planning details ("each with account, short or long term,
// value and cost"), how much of each the cards above already used, and the
// sales a plan adds.
//
// A card that sells or gives part of an investment records the value it used
// with Stack.Use under "holding:<id>" (in cents), so the cards below it see
// only the rest: a loss or gain is spread evenly over an investment's value.

// holding is one investment of Planning details.
type holding struct {
	model.Holding
	Long bool // held more than a year
}

// gain is the investment's gain today (cents; negative is a loss).
func (h holding) gain() int64 { return int64(h.Value) - int64(h.CostBasis) }

// key is the Stack.Use key of the value the cards above used.
func (h holding) key() string { return "holding:" + h.ID }

// name is the investment's name for a sentence.
func (h holding) name() string {
	if d := strings.TrimSpace(h.Description); d != "" {
		return d
	}
	return "an investment"
}

// termWords is "short term" or "long term".
func (h holding) termWords() string {
	if h.Long {
		return "long term"
	}
	return "short term"
}

// holdingsOf lists the investments of Planning details that have a value.
func holdingsOf(e *Env) []holding {
	var out []holding
	for _, x := range e.Data().Sections.Planning.Investments {
		if x.Value <= 0 && x.CostBasis <= 0 {
			continue
		}
		out = append(out, holding{Holding: x, Long: x.Term == "long"})
	}
	return out
}

// left is what the cards above left of an investment: its value and its
// gain (cents; the gain shrinks with the value used).
func (h holding) left(st *Stack) (value, gain int64) {
	v := int64(h.Value)
	if v <= 0 {
		return 0, 0
	}
	value = max(0, v-st.Used(h.key()))
	return value, mulDiv(h.gain(), value, v)
}

// mulDiv is a×b/c rounded half away from zero.
func mulDiv(a, b, c int64) int64 {
	if c == 0 {
		return 0
	}
	n := a * b
	if (n < 0) != (c < 0) {
		return -((abs64(n) + abs64(c)/2) / abs64(c))
	}
	return (abs64(n) + abs64(c)/2) / abs64(c)
}

func abs64(v int64) int64 {
	if v < 0 {
		return -v
	}
	return v
}

// part is a piece of an investment a card sells or gives.
type part struct {
	h      holding
	value  int64 // cents of value
	gain   int64 // cents of gain (negative: a loss)
	all    bool  // all of what was left of it
	before int64 // its whole gain or loss left before (cents)
}

// take takes up to want cents of gain (want > 0, sign = the sign of the
// investments' gains: a loss is asked as a positive loss with loss = true)
// from investments in order, each up to what the cards above left of it, and
// records the value used. It returns the parts taken.
func take(st *Stack, hs []holding, want int64, loss bool) []part {
	var out []part
	for _, h := range hs {
		if want <= 0 {
			break
		}
		value, gain := h.left(st)
		if value <= 0 {
			continue
		}
		g := gain
		if loss {
			g = -gain
		}
		if g <= 0 {
			continue
		}
		p := part{h: h, before: gain}
		if want >= g {
			p.value, p.gain, p.all = value, gain, true
			want -= g
		} else {
			p.value = mulDiv(value, want, g)
			if loss {
				p.gain = -want
			} else {
				p.gain = want
			}
			want = 0
		}
		st.Use(h.key(), p.value)
		out = append(out, p)
	}
	return out
}

// sell adds the parts to the stack as sales reported on Forms 1099-B with
// their cost (Schedule D lines 1a and 8a), each carrying the item's source.
func sell(st *Stack, it *Item, parts []part) {
	src := it.Src()
	for _, p := range parts {
		st.In.Sales = append(st.In.Sales, calc.Sale{Owner: calc.Taxpayer, Description: p.h.name(), Acquired: "VARIOUS", Sold: "VARIOUS",
			Proceeds: calc.Amount{Cents: p.value, Src: src}, Basis: calc.Amount{Cents: p.value - p.gain, Src: src},
			LongTerm: p.h.Long, Form1099: "B", BasisReported: true})
	}
}

// partsWords lists what a plan sells: "Clean Energy ETF ($4,000, short
// term) and part of Total International Index Fund ($7,922 of its $8,600
// loss, long term)".
func partsWords(parts []part, what string) string {
	var ws []string
	for _, p := range parts {
		g := Dollars(abs64(p.gain))
		if p.all {
			ws = append(ws, fmt.Sprintf("%s (%s, %s)", p.h.name(), Money(g), p.h.termWords()))
			continue
		}
		ws = append(ws, fmt.Sprintf("part of %s (%s of its %s %s, %s)", p.h.name(), Money(g), Money(Dollars(abs64(p.before))), what, p.h.termWords()))
	}
	return JoinWords(ws)
}

// heldElsewhere names the other accounts of Planning details holding an
// investment of the same name (a buy there within 30 days of a loss sale
// cancels the loss).
func heldElsewhere(e *Env, h holding) []string {
	var out []string
	seen := map[string]bool{}
	for _, x := range e.Data().Sections.Planning.Investments {
		if x.ID == h.ID || !strings.EqualFold(strings.TrimSpace(x.Description), strings.TrimSpace(h.Description)) {
			continue
		}
		acct := strings.TrimSpace(x.Account)
		if acct == "" || strings.EqualFold(acct, strings.TrimSpace(h.Account)) || seen[strings.ToLower(acct)] {
			continue
		}
		seen[strings.ToLower(acct)] = true
		out = append(out, acct)
	}
	return out
}

// salesNet is Schedule D line 16 as an input's sales and capital gain
// items make it, in dollars: each sale's columns rounded to dollars (as the
// calculator rounds Form 8949 rows) and the distributions rounded once.
func salesNet(in *calc.Input) int64 {
	var rows, dist int64
	for _, s := range in.Sales {
		rows += Dollars(s.Proceeds.Cents) - Dollars(s.Basis.Cents) + Dollars(s.Adjustment.Cents)
	}
	for _, d := range in.Dividends {
		dist += d.CapitalGain.Cents
	}
	cg := in.CapitalGains
	return rows + Dollars(dist) - Dollars(cg.ShortTermCarryover.Cents) - Dollars(cg.LongTermCarryover.Cents) +
		Dollars(cg.ShortTermOther.Cents) + Dollars(cg.ShortTermK1.Cents) + Dollars(cg.LongTermOther.Cents) + Dollars(cg.LongTermK1.Cents)
}

// netCapitalGain is Schedule D line 16 of the stack so far (dollars;
// negative is a net loss): the start's line 16 (line 7a when the start has
// no Schedule D) plus what the cards above changed in sales and capital gain
// distributions. The calculator rounds each sale and the distributions the
// same way, so the change is exact.
func netCapitalGain(st *Stack) int64 {
	c := st.Env.Calc()
	start := Line(c, "f1040", "7a")
	if attached(c, "f1040sd") {
		start = Line(c, "f1040sd", "16")
	}
	return start + salesNet(&st.In) - salesNet(&st.Env.Run.Input)
}

// lossLimit is the most net capital loss a year deducts from other income
// ($3,000; $1,500 married filing separately), with its source.
func lossLimit(e *Env) Limit {
	p := e.Amounts.TD.CapitalGains.LossLimit
	return fromMeta(p.Meta, p.Value.For(e.Status).Dollars())
}

// realized are the losses and gains of this year's sales on the documents
// (Forms 1099-B and 1099-DA, and sales typed in Details), in cents.
func realized(e *Env) (losses, gains int64) {
	for _, s := range e.Run.Input.Sales {
		if strings.HasPrefix(s.Proceeds.Src, "plan:") || strings.HasPrefix(s.Proceeds.Src, "whatif:") {
			continue
		}
		g := s.Proceeds.Cents - s.Basis.Cents + s.Adjustment.Cents
		if g < 0 {
			losses -= g
		} else {
			gains += g
		}
	}
	return losses, gains
}

// salesPaper names the documents that show sales: "the 1099-B" or "your
// documents".
func salesPaper(e *Env) string {
	for _, d := range e.Data().Documents {
		switch d.Kind {
		case model.Kind1099B, model.KindComposite:
			return "the 1099-B"
		case model.Kind1099DA:
			return "the 1099-DA"
		}
	}
	return "your documents"
}

// howIfFits clears a card's "how" when the card doesn't fit or is too late:
// its reason says why, and there is nothing to do.
func howIfFits(it *Item) {
	if st := it.Card.Fit.State; st == "doesntFit" || st == "tooLate" {
		it.Card.How = ""
	}
}

// plannedAmount is the amount a plan asks for, for its follow-up after the
// deadline (when the card itself applies nothing): the params' amount, or
// the card's starting amount def, at most the room the papers leave.
func plannedAmount(asked *int64, def, room int64) int64 {
	a := def
	if asked != nil {
		a = *asked
	}
	return max(0, min(a, room))
}

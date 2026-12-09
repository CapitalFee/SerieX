package planning

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"

	"seriextax/internal/apperr"
	"seriextax/internal/engine"
	"seriextax/internal/model"
	"seriextax/internal/store"
	"seriextax/internal/strategies"
)

// MaxCompare is the most plans Compare shows next to your return.
const MaxCompare = 4

// Compare is the Compare view (final-ux 8.2): your return in the first
// column and up to four saved plans next to it. Household rows come first
// (at filing, the year's tax, take-home pay, cash needed, the penalty for
// paying too little), then the Form 1040 lines, only those that differ
// unless AllLines ("Show all lines"). Every number comes from the engine's
// runs of the plans and the Plan step's own figures (strategies.Evaluate).
func Compare(ctx context.Context, eng *engine.Engine, h *store.Household, year int, req engine.CompareRequest) (*engine.CompareResult, error) {
	if len(req.Plans) > MaxCompare {
		return nil, apperr.Validation("plans", "Compare shows up to %d plans next to your return.", MaxCompare)
	}
	seen := map[int64]bool{}
	for i, id := range req.Plans {
		if id <= 0 {
			return nil, apperr.Validation(fmt.Sprintf("plans.%d", i), "%d is not a valid plan number.", id)
		}
		if seen[id] {
			return nil, apperr.Validation(fmt.Sprintf("plans.%d", i), "Plan %d is listed twice.", id)
		}
		seen[id] = true
	}
	base, err := eng.Prepare(ctx, h, year, nil)
	if err != nil {
		return nil, err
	}
	cols := []*column{{label: "Your return", words: "—", run: base}}
	for _, id := range req.Plans {
		pr := &engine.PlanRequest{Scenario: id}
		run, err := eng.Prepare(ctx, h, year, pr)
		if err != nil {
			return nil, err
		}
		ev, err := strategies.Evaluate(ctx, eng, h, year, engine.PlanRequest{Scenario: id, Card: noStops})
		if err != nil {
			return nil, err
		}
		band := *run.Result.Plan
		label := band.Name
		if band.Chosen {
			label += " ★"
		}
		cols = append(cols, &column{band: &band, label: label, run: run, eval: ev})
	}
	planWords(cols)
	out := &engine.CompareResult{Year: year, Columns: []engine.CompareColumn{}, Rows: []engine.CompareRow{}, Lines: []engine.CompareLine{}}
	for _, c := range cols {
		out.Columns = append(out.Columns, engine.CompareColumn{Plan: c.band, Label: c.label, Words: c.words, Key: c.run.Result.Key})
	}
	// "best" is the lowest total tax this year (the first column on a tie)
	for i, c := range cols {
		if strategies.TotalTax(c.run.Calc) < strategies.TotalTax(cols[out.Best].run.Calc) {
			out.Best = i
		}
	}
	out.Rows = compareRows(cols, out.Best, year)
	lines, err := compareLines(cols, year, req.AllLines)
	if err != nil {
		return nil, err
	}
	out.Lines = lines
	out.Note = "\"Best\" means the lowest total tax this year."
	for _, c := range cols {
		if c.run.Plan != nil && hasEnabled(c.run.Plan, "s06") {
			out.Note += " A Roth conversion can pay off in later years, which this table can't show."
			break
		}
	}
	return out, nil
}

// column is one column of Compare.
type column struct {
	band  *engine.PlanBand
	label string
	words string
	run   *engine.Run
	eval  *engine.PlanResult // the Plan step's figures; nil for your return
}

func hasEnabled(p *model.Scenario, typ string) bool {
	for _, s := range p.Strategies {
		if s.Enabled && s.Type == typ {
			return true
		}
	}
	return false
}

// planWords says what each plan changes: "3 steps", or "Max savings + Roth
// conversion" when a plan is another plan of the table plus more moves.
func planWords(cols []*column) {
	type move struct{ typ, params string }
	sets := make([]map[move]int, len(cols))
	ids := make([][]model.Strategy, len(cols))
	for i, c := range cols {
		if c.run.Plan == nil {
			continue
		}
		sets[i] = map[move]int{}
		for _, s := range c.run.Plan.Strategies {
			if !s.Enabled {
				continue
			}
			var b bytes.Buffer
			if err := json.Compact(&b, s.Params); err != nil {
				b.Reset()
				b.Write(s.Params)
			}
			sets[i][move{s.Type, b.String()}]++
			ids[i] = append(ids[i], s)
		}
		moves, whatIfs := enabledMoves(c.run.Plan)
		c.words = plural(moves, "step", "steps")
		if whatIfs > 0 {
			c.words += " and " + plural(whatIfs, "what if fact", "what if facts")
		}
		if moves == 0 && whatIfs == 0 {
			c.words = "No strategies on"
		}
	}
	for i, c := range cols {
		if sets[i] == nil {
			continue
		}
		bestJ, bestN := -1, 0
		for j := range cols {
			if j == i || sets[j] == nil || len(sets[j]) == 0 {
				continue
			}
			n, ok := 0, true
			for m, k := range sets[j] {
				if sets[i][m] < k {
					ok = false
					break
				}
				n += k
			}
			total := 0
			for _, k := range sets[i] {
				total += k
			}
			if ok && n < total && n > bestN {
				bestJ, bestN = j, n
			}
		}
		if bestJ < 0 {
			continue
		}
		// the moves this plan adds to the other one, by their short labels
		have := map[move]int{}
		for m, k := range sets[bestJ] {
			have[m] = k
		}
		labels := map[string]string{}
		if c.eval != nil {
			for _, w := range c.eval.Waterfall {
				labels[w.Strategy] = w.Label
			}
			for _, card := range c.eval.Cards {
				if labels[card.ID] == "" {
					labels[card.ID] = card.Title
				}
			}
		}
		var extra []string
		for _, s := range ids[i] {
			var b bytes.Buffer
			if err := json.Compact(&b, s.Params); err != nil {
				b.Reset()
				b.Write(s.Params)
			}
			m := move{s.Type, b.String()}
			if have[m] > 0 {
				have[m]--
				continue
			}
			l := labels[s.ID]
			if l == "" {
				l = shortTitle(s.Type)
			}
			extra = append(extra, l)
		}
		c.words = strings.TrimSuffix(cols[bestJ].label, " ★") + " + " + joinWords(extra)
	}
}

// compareRows are the household rows: at filing, the year's tax, take-home
// pay, cash needed and the penalty for paying too little.
func compareRows(cols []*column, bestCol, year int) []engine.CompareRow {
	base := cols[0].run.Calc
	atFiling := engine.CompareRow{ID: "atFiling", Label: "At filing", Cells: []engine.CompareCell{}}
	tax := engine.CompareRow{ID: "tax", Label: fmt.Sprintf("Your %d tax", year), Cells: []engine.CompareCell{}}
	take := engine.CompareRow{ID: "takeHome", Label: fmt.Sprintf("Take-home pay in %d", year), Cells: []engine.CompareCell{}}
	cash := engine.CompareRow{ID: "cash", Label: "Cash needed", Cells: []engine.CompareCell{}}
	pen := engine.CompareRow{ID: "penalty", Label: "Penalty for paying too little", Cells: []engine.CompareCell{}}
	for i, c := range cols {
		res := c.run.Calc
		n := net(res)
		atFiling.Cells = append(atFiling.Cells, engine.CompareCell{Value: n, Change: n - net(base), Words: atFilingWords(n)})
		t := strategies.TotalTax(res)
		tc := engine.CompareCell{Value: t, Change: t - strategies.TotalTax(base), Words: money(t), Best: i == bestCol}
		switch {
		case tc.Change < 0:
			tc.Words += " ▼" + num(-tc.Change)
		case tc.Change > 0:
			tc.Words += " ▲" + num(tc.Change)
		}
		if tc.Best && len(cols) > 1 {
			tc.Words += " best"
		}
		tax.Cells = append(tax.Cells, tc)
		if c.eval == nil {
			take.Cells = append(take.Cells, engine.CompareCell{Words: "—"})
			cash.Cells = append(cash.Cells, engine.CompareCell{Words: "—"})
		} else {
			th := c.eval.Result.TakeHome
			w := "No change"
			if th != 0 {
				w = signed(th)
			}
			take.Cells = append(take.Cells, engine.CompareCell{Value: th, Change: th, Words: w})
			var total int64
			var parts []string
			for _, cn := range c.eval.Result.Cash {
				total += cn.Amount
				parts = append(parts, money(cn.Amount)+" by "+strategies.ShortDate(strategies.ParseDate(cn.By)))
			}
			w = "None"
			if len(parts) > 0 {
				w = joinWords(parts)
			}
			cash.Cells = append(cash.Cells, engine.CompareCell{Value: total, Change: total, Words: w})
		}
		p := penalty(res)
		w := "no"
		if p > 0 {
			w = money(p)
		}
		pen.Cells = append(pen.Cells, engine.CompareCell{Value: p, Change: p - penalty(base), Words: w})
	}
	return []engine.CompareRow{atFiling, tax, take, cash, pen}
}

// compareLines are the Form 1040 lines in paper order, with each column's
// value; only the lines that differ from your return unless all is set.
func compareLines(cols []*column, year int, all bool) ([]engine.CompareLine, error) {
	type info struct{ number, label string }
	values := make([]map[string]int64, len(cols))
	infos := map[string]info{}
	for i, c := range cols {
		values[i] = map[string]int64{}
		for _, f := range c.run.Result.Forms {
			if f.ID != "f1040" || f.Copy != 0 {
				continue
			}
			for _, ln := range f.Lines {
				if strings.HasPrefix(ln.Key, "ws.") {
					continue
				}
				values[i][ln.Key] = ln.Value
				if _, ok := infos[ln.Key]; !ok {
					label := ln.Label
					if label == "" {
						label = ln.Printed
					}
					infos[ln.Key] = info{ln.Number, label}
				}
			}
		}
	}
	// paper order from the year's printed form; lines the layout lacks last
	order := map[string]int{}
	if fl, err := engine.AllFormLines(year, "f1040"); err == nil {
		for i, l := range fl.Lines {
			order[l.Key] = i
		}
	}
	keys := make([]string, 0, len(infos))
	for k := range infos {
		keys = append(keys, k)
	}
	sort.SliceStable(keys, func(a, b int) bool {
		oa, okA := order[keys[a]]
		ob, okB := order[keys[b]]
		switch {
		case okA && okB:
			return oa < ob
		case okA != okB:
			return okA
		}
		return keys[a] < keys[b]
	})
	valuesOf := func(k string) []int64 {
		vals := make([]int64, len(cols))
		for i := range cols {
			vals[i] = values[i][k]
		}
		return vals
	}
	same := func(a, b []int64) bool {
		for i := range a {
			if a[i] != b[i] {
				return false
			}
		}
		return true
	}
	out := []engine.CompareLine{}
	for _, k := range keys {
		vals := valuesOf(k)
		differ := false
		for _, v := range vals {
			if v != vals[0] {
				differ = true
			}
		}
		if !all && !differ {
			continue
		}
		if !all {
			// a line the form prints again from another line adds nothing
			// when it holds the same amounts in every column
			repeat := false
			for _, o := range repeats[k] {
				if _, ok := infos[o]; ok && same(vals, valuesOf(o)) {
					repeat = true
				}
			}
			if repeat {
				continue
			}
		}
		in := infos[k]
		out = append(out, engine.CompareLine{Ref: "f1040:" + k, Number: in.number, Label: in.label, Values: vals})
	}
	return out, nil
}

// repeats are the Form 1040 lines that carry another line's amount when
// nothing else feeds them: total wages (1z) and wages (1a), the adjusted
// gross income repeated on page 2 (11b), tax before credits (18) and tax
// (16), tax after credits (22) and total tax (24a, 2025: 24), 24c and 24a,
// withholding on W-2s (25a) and all withholding (25d), total payments (33)
// and withholding, the refund (35a) and the amount overpaid (34).
var repeats = map[string][]string{
	"1z": {"1a"}, "11b": {"11a"}, "18": {"16"}, "22": {"24a", "24"}, "24c": {"24a"}, "25a": {"25d"}, "33": {"25d"}, "35a": {"34"},
}

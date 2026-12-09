package strategies

import (
	"context"
	"fmt"
	"sort"
	"strings"

	"seriextax/internal/calc"
	"seriextax/internal/engine"
	"seriextax/internal/store"
)

// Catalog is the left column of the Plan step for a year (final-ux 3.7):
// "Suggested for you" (moves that save money here, ranked, each "up to $X"),
// every strategy by group (decision 6), and "Doesn't fit you" with the reason
// in numbers. A year that has ended keeps only the choices still open on its
// return in the groups; the in-year moves move to "Doesn't fit you" as "Too
// late for 2026, try it for 2027". The "up to" amounts are calculator runs of
// each offer's starting params on your return, in parallel and cached.
func Catalog(ctx context.Context, eng *engine.Engine, h *store.Household, year int) (*engine.StrategyCatalog, error) {
	base, err := eng.Prepare(ctx, h, year, nil)
	if err != nil {
		return nil, err
	}
	env, err := NewEnv(base, base, engine.PlanBand{})
	if err != nil {
		return nil, err
	}
	return catalogOf(ctx, env)
}

type catEntry struct {
	def   *Def
	offer Offer
	entry engine.CatalogEntry
	in    *calc.Input
}

func catalogOf(ctx context.Context, env *Env) (*engine.StrategyCatalog, error) {
	out := &engine.StrategyCatalog{Year: env.Year, Groups: []engine.StrategyGroup{}, Suggested: []engine.CatalogEntry{}, DoesntFit: []engine.CatalogEntry{},
		YearEnded: env.YearEnded()}
	var all []*catEntry
	for _, typ := range Types() {
		def := Lookup(typ)
		for _, o := range def.Offers(env) {
			ce := &catEntry{def: def, offer: o}
			ce.entry = engine.CatalogEntry{Type: typ, Person: o.Person, Title: o.Title, Fit: engine.Fit{State: o.Fit, Reason: o.Why},
				Search: searchWords(def, o), FilingTime: o.FilingTime, Optimizer: def.Optimizer, Paying: def.Paying, Notice: def.Notice}
			if o.Params != nil {
				ce.entry.Params = Encode(o.Params)
			}
			if ce.entry.Fit.State == "" {
				ce.entry.Fit.State = "fits"
			}
			if env.YearEnded() && !o.FilingTime && ce.entry.Fit.State != "doesntFit" && typ != WhatIfType {
				ce.entry.Fit = engine.Fit{State: "tooLate", Reason: TooLateWords(env, "")}
			}
			all = append(all, ce)
		}
	}
	// "up to": each fitting offer alone on your return, at its starting params
	var ins []calc.Input
	var who []*catEntry
	var its []*Item // the offers' items, for the timing moves (track B7b)
	for _, ce := range all {
		if ce.entry.Fit.State != "fits" || ce.def.Type == WhatIfType {
			continue
		}
		it := &Item{Index: 0, ID: "catalog-" + ce.def.Type, Type: ce.def.Type, Enabled: true, Params: ce.entry.Params, Def: ce.def}
		st := NewStack(env)
		if err := ce.def.Apply(st, it); err != nil {
			ce.entry.Fit = engine.Fit{State: "doesntFit", Reason: plainError(err)}
			continue
		}
		if s := it.Card.Fit.State; s == "doesntFit" || s == "tooLate" {
			ce.entry.Fit = engine.Fit{State: s, Reason: it.Card.Fit.Reason}
			continue
		}
		ins, who = append(ins, st.In), append(who, ce)
		its = append(its, it)
	}
	res, errs := env.Run.ComputeMany(ctx, ins)
	for i, ce := range who {
		if errs[i] != nil {
			return nil, errs[i]
		}
		if ce.def.Paying {
			// a paying move (S16, S17) saves no tax: what it can save is the
			// penalty for paying too little during the year
			if avoided := Penalty(env.Calc()) - Penalty(res[i]); avoided > 0 && ce.def.Optimizer {
				ce.entry.Fit = engine.Fit{State: "suggested", Reason: fmt.Sprintf("Up to %s less penalty for paying too little during the year.", Money(avoided)), UpTo: avoided}
			}
			continue
		}
		saved := TotalTax(env.Calc()) - TotalTax(res[i])
		reason := fmt.Sprintf("Up to %s less tax.", Money(saved))
		// a timing move counts both years: suggested only when it saves over
		// the two years together (track B7b, s09_twoyears.go)
		if t, err := catalogTwoYears(ctx, env, its[i], res[i]); err != nil {
			return nil, err
		} else if t != nil {
			saved, reason = 0, catalogTwoYearReason(env, t)
			if t.WorthIt {
				saved = -t.Both
			}
			if t.This != 0 || t.Next != 0 {
				ce.entry.Fit.Reason = t.Words
			}
		}
		if saved > 0 && ce.def.Optimizer {
			ce.entry.Fit = engine.Fit{State: "suggested", Reason: reason, UpTo: saved}
		}
	}
	for _, g := range Groups {
		grp := engine.StrategyGroup{ID: g.ID, Title: g.Title, Entries: []engine.CatalogEntry{}}
		for _, typ := range g.Types {
			for _, ce := range all {
				if ce.def.Type != typ {
					continue
				}
				if out.YearEnded && ce.entry.Fit.State == "tooLate" {
					continue
				}
				grp.Entries = append(grp.Entries, ce.entry)
			}
		}
		if len(grp.Entries) > 0 {
			out.Groups = append(out.Groups, grp)
		}
	}
	for _, ce := range all {
		switch ce.entry.Fit.State {
		case "suggested":
			out.Suggested = append(out.Suggested, ce.entry)
		case "doesntFit", "tooLate":
			out.DoesntFit = append(out.DoesntFit, ce.entry)
		}
	}
	sort.SliceStable(out.Suggested, func(a, b int) bool { return out.Suggested[a].Fit.UpTo > out.Suggested[b].Fit.UpTo })
	return out, nil
}

// searchWords are the plain words the catalog search matches.
func searchWords(def *Def, o Offer) []string {
	seen := map[string]bool{}
	var out []string
	add := func(w string) {
		w = strings.ToLower(strings.TrimSpace(w))
		if w != "" && !seen[w] {
			seen[w] = true
			out = append(out, w)
		}
	}
	for _, w := range def.Search {
		add(w)
	}
	for _, w := range o.Words {
		add(w)
	}
	if out == nil {
		out = []string{}
	}
	return out
}

// TooLateWords says an in-year move's deadline has passed, in final-ux's
// words (3.7 and S01) with the reason after them: "Too late for 2026, try it
// for 2027. The last 2026 paycheck has passed." what is the reason in a few
// lowercase words without a final period ("" leaves it out).
func TooLateWords(e *Env, what string) string {
	s := fmt.Sprintf("Too late for %d, try it for %d.", e.Year, e.Year+1)
	if what = strings.TrimSpace(what); what != "" {
		s += " " + CapFirst(what) + "."
	}
	return s
}

// TooLateReason reads TooLateWords' words back: the reason in the lowercase
// words it was given ("the last 2026 paycheck has passed", without its
// period) and any sentences a card added after it ("Directly, money for
// 2026 can still go in until Apr 15, 2027."). Finding L02 words a too-late
// move its own way (final-ux 5: "Too late for 2026: the last 2026 paycheck
// has passed. Try it for 2027."). Both are "" for words TooLateWords didn't
// write, or that carry no reason.
func TooLateReason(words string) (reason, more string) {
	rest, ok := strings.CutPrefix(strings.TrimSpace(words), "Too late for ")
	if !ok {
		return "", ""
	}
	i := strings.Index(rest, ", try it for ")
	if i < 0 {
		return "", ""
	}
	j := strings.Index(rest[i:], ". ")
	if j < 0 {
		return "", ""
	}
	rest = rest[i+j+2:]
	end := len(rest)
	for k := 0; k+2 < len(rest); k++ {
		if rest[k] == '.' && rest[k+1] == ' ' && rest[k+2] >= 'A' && rest[k+2] <= 'Z' {
			end = k + 1
			break
		}
	}
	reason, more = strings.TrimSuffix(rest[:end], "."), strings.TrimSpace(rest[end:])
	// TooLateWords capitalized the reason's first letter; an acronym ("IRA
	// money...") keeps its capitals
	if len(reason) > 1 && reason[0] >= 'A' && reason[0] <= 'Z' && !(reason[1] >= 'A' && reason[1] <= 'Z') {
		reason = strings.ToLower(reason[:1]) + reason[1:]
	}
	return reason, more
}

// plainError is an error's message for a card.
func plainError(err error) string {
	msg := err.Error()
	if i := strings.Index(msg, ": "); i > 0 && strings.HasPrefix(msg, "Strategies, row") {
		msg = msg[i+2:]
	}
	return CapFirst(msg)
}

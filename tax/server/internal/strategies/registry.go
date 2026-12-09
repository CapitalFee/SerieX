package strategies

import (
	"fmt"
	"regexp"
	"sort"
	"sync"
)

// Def describes one strategy type of final-ux 6. A strategy file fills one
// Def and registers it from its init function (see doc.go).
type Def struct {
	// Type is the final-ux id in lowercase: "s01" to "s22".
	Type string
	// Title names the strategy when no person or business applies, as the
	// catalog lists it: "Sell investments that lost value".
	Title string
	// Search are plain words the catalog search matches besides the title:
	// "401k", "charity", "Roth".
	Search []string
	// Optimizer: "Find the best plan" may pick it (never S02, S06 or S19).
	Optimizer bool
	// Paying: it changes only when tax is paid, not the total tax (S16, S17).
	Paying bool
	// Notice is said on every card and catalog entry of the strategy ("Tax
	// effect only. This isn't advice about which investments to buy or sell.").
	Notice string
	// Offers lists the cards the strategy can make for the year (one per
	// person with a workplace plan, one for the household...), each with its
	// default params and its fit as far as it is known without running the
	// calculator. A strategy that can't apply to the household returns one
	// offer whose fit says why ("doesntFit" with the reason in numbers).
	Offers func(e *Env) []Offer
	// Apply reads one strategy of a plan in stack order and applies it to the
	// stack: it checks the params (refusing a bad one with InvalidParam),
	// works out the room left after the cards above it (Stack.Used), fills
	// the item's card, words and main amount, records its paycheck changes
	// and cash, and changes Stack.In with every changed amount carrying the
	// item's source key (Item.Src). It must not run the calculator: the
	// framework runs it for savings, "on its own" and the slider stops.
	Apply func(st *Stack, it *Item) error
}

// Offer is one card a strategy can make for the year (one catalog entry).
type Offer struct {
	Person string // "taxpayer", "spouse" or "" for the household
	Title  string // "Put more into Harold's 401(k)"
	// Params are the params "+ Add" puts in the plan: the card then starts at
	// its most useful amount.
	Params any
	// Fit is "fits", "doesntFit" or "tooLate" with the reason in numbers.
	// "suggested" and the "up to" amount are worked out by the catalog with a
	// calculator run of Params on your return.
	Fit   string
	Why   string
	Words []string // more search words for this offer (the employer's name)
	// FilingTime: the move can still be made at filing time ("Did it? Add to
	// my return"); in a year that has ended only these stay in the groups.
	FilingTime bool
}

// Group is a catalog group (decision 6 of the build brief).
type Group struct {
	ID    string
	Title string
	Types []string
}

// Groups are the catalog groups in their order. Every count shown is worked
// out from the strategies listed, never typed in.
var Groups = []Group{
	{"retirement", "Retirement", []string{"s01", "s02", "s03", "s05", "s06"}},
	{"health", "Health and family", []string{"s04", "s18"}},
	{"investments", "Investments", []string{"s07", "s08"}},
	{"giving", "Giving", []string{"s09", "s10", "s11"}},
	{"timing", "Timing", []string{"s12", "s13"}},
	{"filing", "Filing and paying", []string{"s14", "s15", "s16", "s17"}},
	{"business", "Business costs", []string{"s20", "s21", "s22"}},
	{"whatif", "What if", []string{"s19"}},
}

// GroupOf returns the catalog group of a strategy type ("" when none).
func GroupOf(typ string) string {
	for _, g := range Groups {
		for _, t := range g.Types {
			if t == typ {
				return g.ID
			}
		}
	}
	return ""
}

var reType = regexp.MustCompile(`^s(0[1-9]|1[0-9]|2[0-2])$`)

var registry struct {
	sync.RWMutex
	defs map[string]*Def
}

// Register adds a strategy type. It is called from the init function of the
// strategy's own file; registering a type twice, a type outside s01 to s22,
// or a Def without Offers or Apply is a programming error and panics.
func Register(d Def) {
	if !reType.MatchString(d.Type) {
		panic(fmt.Sprintf("strategies: %q is not a strategy type (s01 to s22)", d.Type))
	}
	if d.Offers == nil || d.Apply == nil || d.Title == "" {
		panic(fmt.Sprintf("strategies: %s needs a Title, Offers and Apply", d.Type))
	}
	if GroupOf(d.Type) == "" {
		panic(fmt.Sprintf("strategies: %s is in no catalog group", d.Type))
	}
	registry.Lock()
	defer registry.Unlock()
	if registry.defs == nil {
		registry.defs = map[string]*Def{}
	}
	if registry.defs[d.Type] != nil {
		panic(fmt.Sprintf("strategies: %s is registered twice", d.Type))
	}
	registry.defs[d.Type] = &d
}

// Lookup returns the strategy type (nil when it is not built).
func Lookup(typ string) *Def {
	registry.RLock()
	defer registry.RUnlock()
	return registry.defs[typ]
}

// Types lists the registered strategy types in order.
func Types() []string {
	registry.RLock()
	defer registry.RUnlock()
	out := make([]string, 0, len(registry.defs))
	for t := range registry.defs {
		out = append(out, t)
	}
	sort.Strings(out)
	return out
}

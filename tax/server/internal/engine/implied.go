package engine

import (
	"regexp"
	"strings"

	"seriextax/internal/calc"
)

// Some calculator explanations state a sum in words ("Add lines 25a through
// 25c.") without listing the lines as inputs. withImplied reads those
// formulas and adds the lines they name as inputs, so traces, "Also used on"
// and the math in words work for every total.

var (
	reAddLines    = regexp.MustCompile(`(?i)^(?:add|combine) lines (.+?)(?:\.|$)`)
	reLessLine    = regexp.MustCompile(`(?i)^line (\w+) less line (\w+)`)
	reAmountsLine = regexp.MustCompile(`(?i)^add the amounts on line (\w+)`)
	// The refund and the amount owed (Form 1040 lines 34 and 37), in both
	// word orders, with or without the estimated tax penalty of line 38.
	reLessTotal    = regexp.MustCompile(`(?i)^line (\w+) less the total tax(?:, less the estimated tax penalty on line (\w+))?`)
	reTotalLess    = regexp.MustCompile(`(?i)^the total tax less line (\w+)(?:, plus the estimated tax penalty on line (\w+))?`)
	rePenaltyLess  = regexp.MustCompile(`(?i)^the estimated tax penalty on line (\w+) less the overpayment`)
	reLessTotalDed = regexp.MustCompile(`(?i)^line (\w+) less the total deductions`)
)

// totalTaxLine is the Form 1040 line "the total tax" means in a formula: line
// 24c on the 2026 form (24a plus 24b), line 24 on the 2025 form.
func totalTaxLine(f *calc.Form) string {
	if _, ok := f.Lines["24c"]; ok {
		return "24c"
	}
	return "24"
}

// withImplied returns ex with the lines its formula names as inputs, when
// the calculator listed no inputs at all.
func withImplied(f *calc.Form, prefix string, order []string, ex calc.Explain) calc.Explain {
	if len(ex.Inputs) > 0 {
		return ex
	}
	var refs []signedKey
	formula := strings.TrimSpace(ex.Formula)
	switch {
	case reAddLines.MatchString(formula):
		for _, item := range splitItems(reAddLines.FindStringSubmatch(formula)[1]) {
			if from, to, ok := strings.Cut(item, " through "); ok {
				for _, k := range keyRange(order, strings.TrimSpace(from), strings.TrimSpace(to)) {
					refs = append(refs, signedKey{k, 1})
				}
				continue
			}
			refs = append(refs, signedKey{item, 1})
		}
	case reLessTotal.MatchString(formula):
		// "Line 33 less the total tax[, less the estimated tax penalty on line 38]."
		m := reLessTotal.FindStringSubmatch(formula)
		refs = []signedKey{{m[1], 1}, {totalTaxLine(f), -1}}
		if m[2] != "" {
			refs = append(refs, signedKey{m[2], -1})
		}
	case reTotalLess.MatchString(formula):
		// "The total tax less line 33[, plus the estimated tax penalty on line 38]."
		m := reTotalLess.FindStringSubmatch(formula)
		refs = []signedKey{{totalTaxLine(f), 1}, {m[1], -1}}
		if m[2] != "" {
			refs = append(refs, signedKey{m[2], 1})
		}
	case rePenaltyLess.MatchString(formula):
		// "The estimated tax penalty on line 38 less the overpayment." (the
		// overpayment is line 33 less the total tax)
		m := rePenaltyLess.FindStringSubmatch(formula)
		refs = []signedKey{{m[1], 1}, {"33", -1}, {totalTaxLine(f), 1}}
	case reLessTotalDed.MatchString(formula):
		// Form 1040-ES line 3: "Line 1 less the total deductions." (line 2d on
		// the 2026 worksheet, 2c on the 2025 one)
		m := reLessTotalDed.FindStringSubmatch(formula)
		total := "2c"
		if _, ok := f.Lines["2d"]; ok {
			total = "2d"
		}
		refs = []signedKey{{m[1], 1}, {total, -1}}
	case reLessLine.MatchString(formula):
		m := reLessLine.FindStringSubmatch(formula)
		refs = []signedKey{{m[1], 1}, {m[2], -1}}
	case reAmountsLine.MatchString(formula):
		n := reAmountsLine.FindStringSubmatch(formula)[1]
		for _, k := range order {
			if strings.HasPrefix(k, n+".row") && strings.HasSuffix(k, ".amount") {
				refs = append(refs, signedKey{k, 1})
			}
		}
	}
	if len(refs) == 0 {
		return ex
	}
	out := ex
	out.Inputs = nil
	for _, r := range refs {
		v, ok := f.Lines[r.key]
		if !ok {
			continue
		}
		out.Inputs = append(out.Inputs, calc.ExplainInput{Label: "Line " + lineNumberOr(r.key), Cents: v * 100 * r.sign, Line: prefix + ":" + r.key})
	}
	return out
}

type signedKey struct {
	key  string
	sign int64
}

// splitItems splits "27a, 28, 29, 30 and 31" into its items.
func splitItems(s string) []string {
	s = strings.ReplaceAll(s, ", and ", ", ")
	s = strings.ReplaceAll(s, " and ", ", ")
	var out []string
	for _, it := range strings.Split(s, ",") {
		if it = strings.TrimSpace(it); it != "" {
			out = append(out, it)
		}
	}
	return out
}

// keyRange returns the keys from "from" to "to" in the form's paper order.
func keyRange(order []string, from, to string) []string {
	var out []string
	in := false
	for _, k := range order {
		if k == from {
			in = true
		}
		if in && reNumbered.MatchString(k) {
			out = append(out, k)
		}
		if k == to {
			break
		}
	}
	return out
}

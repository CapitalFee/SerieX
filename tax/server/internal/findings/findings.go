// Package findings lists the findings of a figured tax year (final-ux section
// 5): what to fix, what is waiting for a paper, what a person should check,
// what this version doesn't cover, ways to save and notes. Every finding has a
// stable id, a kind, words filled with the household's names and amounts, its
// buttons with the place each one goes to, the amount at stake when a second
// calculator run can figure it, and the household's decision ("Checked" or
// "Not for us"), which is kept in the year's review section by id.
//
// # How it runs
//
// internal/api/engine_findings.go registers List as the engine's findings
// hook (engine.RegisterFindings(findings.List)). The engine calls it at the end
// of every run (your return and every plan's what-if) with everything else of
// the YearResult already assembled. List then:
//
//  1. runs every registered group that is not Late, in the order of their ids;
//  2. turns the workpaper's issues and open questions that no group answers
//     for into findings of their own, in the workpaper's words (fallback.go),
//     so a problem never goes unsaid;
//  3. figures every amount at stake in one batch of second runs, in parallel
//     and cached by input (Run.AltMany), drops the findings that only matter
//     when the other answer changes the money, and fills their words;
//  4. applies the decisions saved in the review section;
//  5. runs the Late groups (N00 "Nothing to fix" looks at what is left open),
//     then applies their decisions too;
//  6. sorts: open findings first, by kind (fix, waiting, check, not covered,
//     save, note), then by money at stake, then by code and id, with the
//     numbers inside an id in number order ("D01:doc:9" before "D01:doc:10").
//
// A year of kind "prior" (last year's 8 numbers only) has no findings. A group
// whose code panics (Find, or a Stake's Change, Measure or Words) is logged
// and left out, and the fallback says the issues it had read; the other
// groups' findings stay.
//
// # Framework files (track B6a)
//
//   - findings.go: kinds, blocking, groups and their registry, List, the
//     decision rules (Allowed), stable ids (ID, ValidID), sorting.
//   - context.go: Context, what a group works with: the run, Add, amounts at
//     stake (Stake), people, documents, lines, tax amounts.
//   - buttons.go: button ids, button and target helpers.
//   - words.go: money, counts, dates, lists and sentence helpers (Cap,
//     Sentences, Plain).
//   - docs.go: documents decoded once per run, with their form names, issuer,
//     identification number, status and the CORRECTED box.
//   - decisions.go: saving and undoing a decision (the PUT and DELETE
//     /findings/{fid}/decision routes call SaveDecision and UndoDecision).
//   - fallback.go: findings for the workpaper's issues and open questions no
//     group answers for (its own codes W01 to W08, and any catalog code whose
//     group doesn't read it).
//
// Group files of track B6a: p_people.go (P01 to P09), q_questions.go (Q01 to
// Q03), d_documents.go and d_checks.go (D01 to D17).
//
// # How a later track adds findings (track B6b)
//
// Findings are registered one file per group, so two tracks never write the
// same file. To add the M group, create m_payments.go (and m_payments_test.go)
// in this package:
//
//	func init() {
//		Register(Group{ID: "M", Codes: []string{"M01", "M02", "M03"}, Find: payments})
//	}
//
//	func payments(c *Context) {
//		if ... {
//			c.Add(engine.Finding{
//				ID:      ID("M01", "penalty"),
//				Code:    "M01",
//				Kind:    Check,
//				Title:   "You may owe a penalty for paying too little during the year.",
//				Why:     "Payments reach $28,400; the safe amount is $31,500 (110% of your 2025 tax).",
//				Buttons: []engine.FindingButton{Open("See ways to fix", PlanTarget(""))},
//			})
//		}
//	}
//
// Rules for a group:
//   - Codes lists every code the group makes. The workpaper raises some
//     catalog codes itself, as issues (Result.Issues) or open questions
//     (Result.Status.Questions): read them with c.Issues(code) and
//     c.Questions(code). Once its own group has read an issue or question, the
//     fallback leaves it to the group, which says it or leaves it out on
//     purpose (c.Skip(codes...) leaves a code's issues out without reading
//     them). An issue of your code that you never read still becomes a
//     fallback finding with the workpaper's words, so nothing goes unsaid.
//     A Late group's codes are always left to it.
//   - C04: the workpaper raises it for a student whose American opportunity
//     credit years aren't known, and the fallback says it while the C group
//     doesn't. The C group lists "C04", reads c.Issues("C04") and keeps the
//     fallback's id, ID("C04", strings.TrimPrefix(is.ID, "issue:")), which is
//     "C04:education:<person>:aotcYears", so a "Mark as checked" saved before
//     the group existed stays on it. The same goes for any code the fallback
//     says today.
//   - Words follow final-ux 5 exactly, filled with names and amounts through
//     the Context helpers (c.Name, c.Possessive, Money, Plural...). Start a
//     sentence that begins with a name with Cap(c.Name(p)): names may begin
//     with a letter of any alphabet ("Élodie", "Жанна"), so never change a
//     first byte (s[:1]) yourself. Words taken from the workpaper go through
//     Plain (short forms spelled out) and Sentences (title and why). The title
//     is the first sentence; Why holds the rest. A finding whose title is a
//     question also fills Next, the action in a few words for Home's "Next for
//     this household" ("answer 2 questions about Maria's IRA payout", lower
//     case, no period; Home adds the amount at stake); Home shows the title
//     of any other finding.
//   - Kinds are the constants Fix, Waiting, Check, NotCovered, Save and Note.
//     Add sets Blocks from the kind, puts the main button's target on the
//     finding when it has none, and gives a Check finding without a deciding
//     button a "Mark as checked" button.
//   - The first button is the main one. Use the helpers of buttons.go: Open,
//     Answer, Explain, LearnMore, MarkChecked, NotForUs, TryInPlan, Decide
//     and Action; targets: DocTarget, TopicTarget, PersonTarget, LineTarget,
//     HelpTarget, StrategyTarget, PlanTarget, PrintTarget.
//   - An amount at stake is a Stake passed to Add: Change makes the other
//     answer on a copy of the run's input, Measure (default MoneyChange) turns
//     the two results into dollars, Only drops the finding when nothing is at
//     stake, Words fills the words once the amount is known (alt is nil when
//     the second run couldn't be figured: word it without the amount). Never
//     call the calculator from a group: List runs every stake in one parallel
//     batch, so a run stays well under 50 ms.
//   - A group that needs every other finding first (N00) sets Late; it reads
//     c.Open() and c.Findings().
//   - Ids come from ID(code, what...): stable across saves (a document id, a
//     person id, a row id), never an amount or a list position that moves.
//
// Test helpers to reuse (helpers_test.go, same package): TestMain registers
// List with the engine and makes a panicking group fail the test; newStore;
// newHousehold(t, year, kind) for an empty household; newFerrante (the
// Ferrante household of final-ux: D01 and D06 "Up to $1,760 at stake");
// newSingleParent (Ana and Mia Ruiz) with singleParentPeople and
// singleParentProfile; on a household: putSection, addDocument,
// updateDocument, docID, figure (your return's YearResult through a real
// engine) and figurePlan; on a result: findingByID, findingsOf (by code),
// wantFinding (id, kind, title, why and blocking) and wantNone; fixedNow (Nov
// 1, 2026) and itoa. To try groups of a test alone, without the registered
// ones, call list(run, groups) on a run from hh.eng.Prepare (framework_test.go
// does). Every test runs the real calculator through the real engine and the
// real store.
package findings

import (
	"fmt"
	"regexp"
	"sort"
	"strings"
	"sync"

	"seriextax/internal/engine"
	"seriextax/internal/store"
)

// Finding kinds (final-ux 5).
const (
	Fix        = "fix"        // wrong or incomplete; blocks a final copy
	Waiting    = "waiting"    // an estimate or an expected paper; normal while planning; blocks a final copy
	Check      = "check"      // probably fine; a person must answer or mark it checked; blocks until done
	NotCovered = "notCovered" // this version doesn't cover it; the return is incomplete; blocks a final copy
	Save       = "save"       // a way to save; never blocks
	Note       = "note"       // information; never blocks
)

// Kinds lists the kinds in the order the Findings panel shows them.
var Kinds = []string{Fix, Waiting, Check, NotCovered, Save, Note}

// KindRank is a kind's place in Kinds (len(Kinds) for an unknown kind).
func KindRank(kind string) int {
	for i, k := range Kinds {
		if k == kind {
			return i
		}
	}
	return len(Kinds)
}

func validKind(kind string) bool { return KindRank(kind) < len(Kinds) }

// Blocks reports whether an open finding of a kind blocks a final copy. A
// finding with a decision never blocks.
func Blocks(kind string) bool {
	switch kind {
	case Fix, Waiting, Check, NotCovered:
		return true
	}
	return false
}

// Decision statuses (model.FindingMark.Status).
const (
	Checked   = "checked"   // "Checked", with a short note
	Dismissed = "dismissed" // "Not for us"
)

// Allowed reports whether a decision status may be saved for a finding of a
// kind: a Check finding can be marked checked, a Save finding can be set aside
// as "Not for us", and a Note can be either. A finding to fix, one that waits
// for a paper and one this version doesn't cover can't be decided away: the
// return isn't right or complete until it is fixed.
func Allowed(kind, status string) bool {
	switch kind {
	case Check:
		return status == Checked
	case Save:
		return status == Dismissed
	case Note:
		return status == Checked || status == Dismissed
	}
	return false
}

// Group is one group of the catalog (one letter of final-ux 5), registered
// from its own file's init function.
type Group struct {
	// ID names the group: "P", "Q", "D", "M", "R", "C", "T", "X", "L", "N".
	ID string
	// Codes are the catalog codes the group makes ("P01" ... "P09"). Workpaper
	// issues and questions with one of these codes are left to the group.
	Codes []string
	// Late groups run after every other group, once the amounts at stake and
	// the decisions are known (N00 "Nothing to fix").
	Late bool
	// Find adds the group's findings to c.
	Find func(c *Context)
}

var registry struct {
	sync.RWMutex
	groups []Group
}

// Register adds a group (call it from init). A second group with the same id
// is a programming error.
func Register(g Group) {
	if g.ID == "" || g.Find == nil {
		panic("findings: a group needs an id and a Find function")
	}
	registry.Lock()
	defer registry.Unlock()
	for _, o := range registry.groups {
		if o.ID == g.ID {
			panic("findings: group " + g.ID + " is registered twice")
		}
	}
	registry.groups = append(registry.groups, g)
	sort.SliceStable(registry.groups, func(i, j int) bool { return registry.groups[i].ID < registry.groups[j].ID })
}

// Groups returns the registered groups in the order they run.
func Groups() []Group {
	registry.RLock()
	defer registry.RUnlock()
	return append([]Group(nil), registry.groups...)
}

// failHard makes a panicking group stop the run (tests set it); in the
// server a panicking group is logged and left out, so one faulty rule never
// takes the whole return down.
var failHard = false

// List is the engine's findings hook. It runs every registered group on the
// run and returns the findings with their amounts at stake and the
// household's decisions, sorted for the Findings panel.
func List(r *engine.Run) ([]engine.Finding, error) { return list(r, Groups()) }

// list runs some groups on a run (List runs every registered one; tests pass
// their own).
func list(r *engine.Run, groups []Group) ([]engine.Finding, error) {
	if r == nil || r.Data == nil || r.Work == nil || r.Calc == nil || r.Kind == store.KindPrior {
		return []engine.Finding{}, nil
	}
	c := newContext(r)
	for _, g := range groups {
		c.claim(g)
	}
	for _, g := range groups {
		if !g.Late {
			c.runGroup(g)
		}
	}
	c.refill = false // the fallback below says the issues of any group left out so far
	c.runGroup(Group{ID: "fallback", Find: fallback})
	c.settleStakes()
	if c.refill {
		// a stake left its group out: the fallback says that group's issues
		c.runGroup(Group{ID: "fallback", Find: fallback})
	}
	c.decide()
	for _, g := range groups {
		if g.Late {
			c.runGroup(g)
		}
	}
	c.settleStakes()
	c.decide()
	return c.sorted(), nil
}

// runGroup runs one group; a group that panics is left out (dropGroup) and
// the run goes on.
func (c *Context) runGroup(g Group) {
	c.group = g.ID
	if !c.safely(g.ID, func() { g.Find(c) }) {
		c.dropGroup(g.ID)
	}
	c.group = ""
}

// sorted returns the findings in the order of the Findings panel.
func (c *Context) sorted() []engine.Finding {
	out := make([]engine.Finding, 0, len(c.items))
	for _, it := range c.items {
		out = append(out, it.f)
	}
	sort.SliceStable(out, func(i, j int) bool { return less(&out[i], &out[j]) })
	return out
}

func less(a, b *engine.Finding) bool {
	if (a.Decision == nil) != (b.Decision == nil) {
		return a.Decision == nil
	}
	if ra, rb := KindRank(a.Kind), KindRank(b.Kind); ra != rb {
		return ra < rb
	}
	if a.AtStake != b.AtStake {
		return a.AtStake > b.AtStake
	}
	if a.Code != b.Code {
		return a.Code < b.Code
	}
	return idLess(a.ID, b.ID)
}

// idLess orders ids the way people read them: the numbers inside compare as
// numbers, so "D01:doc:9" comes before "D01:doc:10". Ids are plain ASCII
// (ValidID).
func idLess(a, b string) bool {
	for a != "" && b != "" {
		da, db := leadingDigits(a), leadingDigits(b)
		if da > 0 && db > 0 {
			na, nb := strings.TrimLeft(a[:da], "0"), strings.TrimLeft(b[:db], "0")
			switch {
			case len(na) != len(nb):
				return len(na) < len(nb)
			case na != nb:
				return na < nb
			case da != db: // the same number: fewer leading zeros first
				return da < db
			}
			a, b = a[da:], b[db:]
			continue
		}
		if a[0] != b[0] {
			return a[0] < b[0]
		}
		a, b = a[1:], b[1:]
	}
	return len(a) < len(b)
}

// leadingDigits counts the digits at the start of s.
func leadingDigits(s string) int {
	n := 0
	for n < len(s) && s[n] >= '0' && s[n] <= '9' {
		n++
	}
	return n
}

// decide applies the saved decisions to the findings that have none yet.
func (c *Context) decide() {
	marks := c.Data.Sections.Review.Findings
	for _, it := range c.items {
		if it.decided {
			continue
		}
		it.decided = true
		m, ok := marks[it.f.ID]
		if !ok || !Allowed(it.f.Kind, m.Status) {
			continue
		}
		it.f.Decision = &engine.Decision{Status: m.Status, Note: m.Note, At: m.At}
		it.f.Blocks = false
	}
}

// reID is the pattern of a key of the review section's findings map (the
// model's map key rule): letters, digits, dots, dashes, colons and
// underscores, 100 characters at most, starting with a letter or digit.
var reID = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.:-]{0,99}$`)

// ValidID reports whether id can be a finding id.
func ValidID(id string) bool { return reID.MatchString(id) }

// ID makes a stable finding id from its code and what it is about, joined by
// colons: ID("D01", "doc", "12") is "D01:doc:12", ID("P01", "leo") is
// "P01:leo". Characters the review section refuses become dashes, and the id
// is cut at 100 characters.
func ID(code string, what ...string) string {
	parts := append([]string{code}, what...)
	var b strings.Builder
	for i, p := range parts {
		if p == "" {
			continue
		}
		if i > 0 && b.Len() > 0 {
			b.WriteByte(':')
		}
		for _, r := range p {
			switch {
			case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '_', r == '.', r == ':', r == '-':
				b.WriteRune(r)
			default:
				b.WriteByte('-')
			}
		}
	}
	id := b.String()
	if len(id) > 100 {
		id = id[:100]
	}
	if id == "" || !ValidID(id) {
		panic(fmt.Sprintf("findings: %q makes no valid id", strings.Join(parts, ":")))
	}
	return id
}

// docID is the id part of a document: "doc:12".
func docID(id int64) []string { return []string{"doc", fmt.Sprint(id)} }

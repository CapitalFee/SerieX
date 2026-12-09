package findings

import (
	"context"
	"fmt"
	"log"
	"strings"
	"time"

	"seriextax/internal/calc"
	"seriextax/internal/engine"
	"seriextax/internal/model"
	"seriextax/internal/store"
	"seriextax/internal/taxdata"
	"seriextax/internal/workpaper"
)

// Context is what a group works with: the figured run and helpers for words,
// people, documents, lines and amounts at stake. One Context serves one run;
// groups run one after another, so it needs no locking. Everything it holds
// belongs to the run, which the engine caches and shares: read it, never
// change it (a Stake's Change gets its own copy of the input).
type Context struct {
	Run    *engine.Run
	Data   *workpaper.YearData
	Work   *workpaper.Result
	Input  calc.Input   // the input the run computed (a plan's moves applied)
	Calc   *calc.Result // its result
	Result *engine.YearResult
	Year   int

	group   string
	items   []*item
	byID    map[string]*item
	claimed map[string]string // code -> the group that makes it
	late    map[string]bool   // codes of Late groups
	read    map[string]string // issues and questions their own group has read -> that group
	refill  bool              // a group was left out after the fallback ran
	docs    []*Doc
	docByID map[int64]*Doc
	deps    map[string]int // dependent id -> index in Input.Dependents (claimed ones)
	tables  *taxdata.Year
}

type item struct {
	f       engine.Finding
	group   string
	stake   *Stake
	settled bool
	decided bool
}

func newContext(r *engine.Run) *Context {
	c := &Context{Run: r, Data: r.Data, Work: r.Work, Input: r.Input, Calc: r.Calc, Result: r.Result, Year: r.Year,
		byID: map[string]*item{}, claimed: map[string]string{}, late: map[string]bool{}, read: map[string]string{}}
	c.loadDocs()
	c.mapDependents()
	if t, err := taxdata.For(r.Year); err == nil {
		c.tables = t
	}
	return c
}

// claim records the codes a group makes (the first group to list a code
// keeps it).
func (c *Context) claim(g Group) {
	for _, code := range g.Codes {
		if _, ok := c.claimed[code]; ok {
			continue
		}
		c.claimed[code] = g.ID
		if g.Late {
			c.late[code] = true
		}
	}
}

// Claimed reports whether a registered group makes findings with this code.
func (c *Context) Claimed(code string) bool {
	_, ok := c.claimed[code]
	return ok
}

// markRead records that the group running has read an issue ("issue") or an
// open question ("question") with one of its own codes: the fallback then
// leaves it to the group, which may also leave it out on purpose.
func (c *Context) markRead(what, code, id string) {
	if g, ok := c.claimed[code]; ok && g == c.group {
		c.read[what+"\x00"+id] = g
	}
}

// handled reports whether the fallback leaves an issue or a question to a
// group: a Late group's code always (it runs after the fallback), another
// group's code once that group has read it. An issue with a code no group
// makes, or that its group never read, becomes a finding of the fallback.
func (c *Context) handled(what, code, id string) bool {
	if code == "" || c.late[code] {
		return true
	}
	return c.read[what+"\x00"+id] != ""
}

// Skip tells the fallback that the group running leaves the issues and open
// questions with these codes (its own) out on purpose: the Q group in a
// planning-only year.
func (c *Context) Skip(codes ...string) {
	for _, code := range codes {
		for _, is := range c.Work.Issues {
			if is.Code == code {
				c.markRead("issue", code, is.ID)
			}
		}
		for _, q := range c.Work.Status.Questions {
			if q.Code == code {
				c.markRead("question", code, q.ID)
			}
		}
	}
}

// Stake is the amount at stake of a finding: the money that changes with the
// other answer, figured by a second calculator run.
type Stake struct {
	// Change turns a copy of the run's input into the input of the other
	// answer.
	Change func(in *calc.Input)
	// Measure turns the run's result and the other answer's result into
	// whole dollars at stake; nil means MoneyChange.
	Measure func(base, alt *calc.Result) int64
	// Only keeps the finding only when something is at stake (the question
	// matters only when the other answer changes the money).
	Only bool
	// Words fills the finding's words once the amount is known. alt is nil
	// when the second run could not be figured (amount is then 0).
	Words func(f *engine.Finding, amount int64, base, alt *calc.Result)
}

// MoneyChange is what the household gets back or owes that changes between
// two results, in dollars (never negative): the refund less the amount owed
// (Form 1040 line 33 less line 24, or 24c from 2026).
func MoneyChange(base, alt *calc.Result) int64 {
	d := (alt.Summary.Payments - alt.Summary.TotalTax) - (base.Summary.Payments - base.Summary.TotalTax)
	if d < 0 {
		d = -d
	}
	return d
}

// TaxChange is the change in total tax between two results, in dollars
// (never negative).
func TaxChange(base, alt *calc.Result) int64 {
	d := alt.Summary.TotalTax - base.Summary.TotalTax
	if d < 0 {
		d = -d
	}
	return d
}

// Add adds a finding. f.ID must be made with ID and be unique: a second
// finding with the same id is left out. f.Code and f.Kind are required. Add
// sets Blocks from the kind, gives the finding the main button's target when
// it has none, and gives a Check finding with no deciding button a "Mark as
// checked" button. A stake, when given, is figured with the others before
// the list is returned.
func (c *Context) Add(f engine.Finding, stake ...Stake) {
	if !validKind(f.Kind) {
		panic(fmt.Sprintf("findings: %s has the unknown kind %q", f.ID, f.Kind))
	}
	if f.Code == "" || !ValidID(f.ID) || !strings.HasPrefix(f.ID, f.Code) {
		panic(fmt.Sprintf("findings: finding %q (code %q) needs an id made with ID", f.ID, f.Code))
	}
	if _, dup := c.byID[f.ID]; dup {
		return
	}
	f.Title = strings.TrimSpace(f.Title)
	f.Why = strings.TrimSpace(f.Why)
	f.Blocks = Blocks(f.Kind)
	f.Decision = nil
	f.AtStake = max(f.AtStake, 0)
	if f.Buttons == nil {
		f.Buttons = []engine.FindingButton{}
	}
	if f.Kind == Check && !hasDecide(f.Buttons) {
		f.Buttons = append(f.Buttons, MarkChecked())
	}
	if f.Target == nil {
		for _, b := range f.Buttons {
			if b.Target != nil {
				t := *b.Target
				f.Target = &t
				break
			}
		}
	}
	it := &item{f: f, group: c.group}
	if len(stake) > 0 && stake[0].Change != nil {
		s := stake[0]
		it.stake = &s
	}
	c.items = append(c.items, it)
	c.byID[f.ID] = it
}

func hasDecide(bs []engine.FindingButton) bool {
	for _, b := range bs {
		if b.Decide != "" {
			return true
		}
	}
	return false
}

// safely runs a group's code (Find, or a Stake's Change, Measure or Words).
// A panic inside it is logged and reported as false, so one faulty rule
// never takes the other findings down; tests set failHard to let it through.
func (c *Context) safely(group string, fn func()) (ok bool) {
	if !failHard {
		defer func() {
			if p := recover(); p != nil {
				log.Printf("findings: group %s failed on %s %d and was left out: %v", group, c.Run.Household, c.Year, p)
				ok = false
			}
		}()
	}
	fn()
	return true
}

// dropGroup leaves out a group that failed half-way: its findings go, and
// the issues and questions it had read go back to the fallback, which says
// them in the workpaper's own words.
func (c *Context) dropGroup(g string) {
	keep := c.items[:0]
	for _, it := range c.items {
		if it.group == g {
			delete(c.byID, it.f.ID)
			continue
		}
		keep = append(keep, it)
	}
	c.items = keep
	for k, by := range c.read {
		if by == g {
			delete(c.read, k)
			c.refill = true
		}
	}
}

// settleStakes figures every stake not figured yet, in one parallel batch of
// cached calculator runs, and drops the findings whose answer changes
// nothing when their stake says Only. A stake whose code panics leaves its
// group out, as a panic in Find does.
func (c *Context) settleStakes() {
	var todo []*item
	var changes []func(in *calc.Input)
	for _, it := range c.items {
		if it.stake != nil && !it.settled {
			it.settled = true
			todo = append(todo, it)
		}
	}
	if len(todo) == 0 {
		return
	}
	stopped := make([]bool, len(todo)) // one slot each: the changes may run at the same time
	for i, it := range todo {
		change, group := it.stake.Change, it.group
		changes = append(changes, func(in *calc.Input) {
			stopped[i] = !c.safely(group, func() { change(in) })
		})
	}
	res, errs := c.Run.AltMany(context.Background(), changes)
	failed := map[string]bool{}
	for i, it := range todo {
		if stopped[i] {
			failed[it.group] = true
		}
	}
	drop := map[*item]bool{}
	for i, it := range todo {
		if failed[it.group] {
			continue
		}
		s := it.stake
		if !c.safely(it.group, func() {
			var alt *calc.Result
			var amount int64
			if errs[i] == nil && res[i] != nil {
				alt = res[i]
				measure := s.Measure
				if measure == nil {
					measure = MoneyChange
				}
				amount = max(measure(c.Calc, alt), 0)
			}
			if s.Only && alt != nil && amount == 0 {
				drop[it] = true
				return
			}
			if amount > 0 {
				it.f.AtStake = amount
			}
			if s.Words != nil {
				s.Words(&it.f, amount, c.Calc, alt)
				it.f.Title = strings.TrimSpace(it.f.Title)
				it.f.Why = strings.TrimSpace(it.f.Why)
			}
		}) {
			failed[it.group] = true
		}
	}
	for g := range failed {
		c.dropGroup(g)
	}
	if len(drop) == 0 {
		return
	}
	keep := c.items[:0]
	for _, it := range c.items {
		if drop[it] {
			delete(c.byID, it.f.ID)
			continue
		}
		keep = append(keep, it)
	}
	c.items = keep
}

// Findings returns the findings added so far, in the order they were added
// (for Late groups: every other finding, with amounts and decisions).
func (c *Context) Findings() []engine.Finding {
	out := make([]engine.Finding, 0, len(c.items))
	for _, it := range c.items {
		out = append(out, it.f)
	}
	return out
}

// Open counts the findings added so far that have no decision.
func (c *Context) Open() int {
	n := 0
	for _, it := range c.items {
		if it.f.Decision == nil {
			n++
		}
	}
	return n
}

// Has reports whether a finding with this id was added.
func (c *Context) Has(id string) bool {
	_, ok := c.byID[id]
	return ok
}

// ---------------------------------------------------------------------------
// The year

// Plan reports whether the run is a plan's what-if (not your return).
func (c *Context) Plan() bool { return c.Run.Base != nil }

// Planning reports whether the year is for planning only (no forms to file).
func (c *Context) Planning() bool { return c.Run.Kind == store.KindPlanning }

// Today is the date the run was figured for.
func (c *Context) Today() time.Time { return c.Run.Today }

// Tables are the year's tax amounts (nil when the year has none).
func (c *Context) Tables() *taxdata.Year { return c.tables }

// Status is the filing status the return uses ("single", "mfj", ...).
func (c *Context) Status() string { return c.Input.FilingStatus }

// Joint reports a joint return.
func (c *Context) Joint() bool { return c.Input.FilingStatus == "mfj" }

// Filers are the people filing the return: the taxpayer, and the spouse on a
// joint return.
func (c *Context) Filers() []string {
	if c.Joint() && c.Data.People.Spouse != nil {
		return []string{model.PersonTaxpayer, model.PersonSpouse}
	}
	return []string{model.PersonTaxpayer}
}

// Issues returns the workpaper's issues with a code. When the code is the
// running group's own, the group now answers for these issues: the fallback
// leaves them to it, and the group says each one or leaves it out on purpose.
func (c *Context) Issues(code string) []workpaper.Issue {
	var out []workpaper.Issue
	for _, is := range c.Work.Issues {
		if is.Code == code {
			out = append(out, is)
			c.markRead("issue", code, is.ID)
		}
	}
	return out
}

// Questions returns the workpaper's open questions with a code; like Issues,
// reading its own code's questions makes the group answer for them.
func (c *Context) Questions(code string) []workpaper.StatusItem {
	var out []workpaper.StatusItem
	for _, q := range c.Work.Status.Questions {
		if q.Code == code {
			out = append(out, q)
			c.markRead("question", code, q.ID)
		}
	}
	return out
}

// Form returns the first attached instance of a form (nil when the return
// doesn't include it).
func (c *Context) Form(id string) *calc.Form { return c.Calc.Form(id) }

// Attached reports whether the return includes a form.
func (c *Context) Attached(id string) bool { return c.Calc.Form(id) != nil }

// Line returns a line of an attached form by reference ("f1040s3:11"; the
// first copy and owner of the form); ok is false when the line is empty.
func (c *Context) Line(ref string) (int64, bool) { return LineOf(c.Calc, ref) }

// LineOf returns a line of a calculator result by reference ("f1040:19").
func LineOf(res *calc.Result, ref string) (int64, bool) {
	if res == nil {
		return 0, false
	}
	form, key, ok := strings.Cut(ref, ":")
	if !ok {
		return 0, false
	}
	f := res.Form(form)
	if f == nil {
		return 0, false
	}
	v, ok := f.Lines[key]
	return v, ok
}

// Decision returns the decision saved for a finding id.
func (c *Context) Decision(id string) (model.FindingMark, bool) {
	m, ok := c.Data.Sections.Review.Findings[id]
	return m, ok
}

// ---------------------------------------------------------------------------
// People

// Name is a person's first name in a sentence: "Harold", "Leo", or "you",
// "your spouse", "a dependent" when the name is not entered; "both of you"
// for a joint owner.
func (c *Context) Name(person string) string {
	p := c.Data.People
	switch person {
	case model.PersonTaxpayer:
		if n := strings.TrimSpace(p.Taxpayer.FirstName); n != "" {
			return n
		}
		return "you"
	case model.PersonSpouse:
		if p.Spouse != nil {
			if n := strings.TrimSpace(p.Spouse.FirstName); n != "" {
				return n
			}
		}
		return "your spouse"
	case model.OwnerJoint, "":
		return "both of you"
	}
	if d := c.Dependent(person); d != nil {
		if n := strings.TrimSpace(d.FirstName); n != "" {
			return n
		}
	}
	return "a dependent"
}

// Possessive is "Harold's", "your" or "your spouse's".
func (c *Context) Possessive(person string) string {
	switch n := c.Name(person); n {
	case "you", "both of you":
		return "your"
	default:
		return n + "'s"
	}
}

// Verb picks the verb form for a person: Verb("leo", "needs", "need") is
// "needs", and "need" for "you".
func (c *Context) Verb(person, one, many string) string {
	if c.Name(person) == "you" || c.Name(person) == "both of you" {
		return many
	}
	return one
}

// Dependent returns a dependent of the household by id (nil when unknown).
func (c *Context) Dependent(id string) *model.Dependent {
	for i := range c.Data.People.Dependents {
		if c.Data.People.Dependents[i].ID == id {
			return &c.Data.People.Dependents[i]
		}
	}
	return nil
}

// DependentYear returns a dependent's facts for the year (nil when not entered).
func (c *Context) DependentYear(id string) *model.DependentYear {
	for i := range c.Data.Sections.Profile.Dependents {
		if c.Data.Sections.Profile.Dependents[i].Person == id {
			return &c.Data.Sections.Profile.Dependents[i]
		}
	}
	return nil
}

// Person returns the taxpayer, the spouse or a dependent's person record
// (nil when unknown).
func (c *Context) Person(id string) *model.Person {
	switch id {
	case model.PersonTaxpayer:
		return &c.Data.People.Taxpayer
	case model.PersonSpouse:
		return c.Data.People.Spouse
	}
	if d := c.Dependent(id); d != nil {
		return &d.Person
	}
	return nil
}

// AgeAtYearEnd is the age a person reaches by December 31 of the tax year;
// ok is false when the date of birth is unknown.
func (c *Context) AgeAtYearEnd(person string) (int, bool) {
	p := c.Person(person)
	if p == nil {
		return 0, false
	}
	t, err := time.Parse(time.DateOnly, p.BirthDate)
	if err != nil {
		return 0, false
	}
	return c.Year - t.Year(), true
}

// ClaimedDependent returns the calculator's entry of a dependent the return
// claims (nil when the dependent isn't claimed). Read it only.
func (c *Context) ClaimedDependent(id string) *calc.Dependent {
	i, ok := c.deps[id]
	if !ok {
		return nil
	}
	return &c.Input.Dependents[i]
}

// DependentIndex is a claimed dependent's index in a calculator input's
// Dependents (ok is false when the dependent isn't claimed).
func (c *Context) DependentIndex(id string) (int, bool) {
	i, ok := c.deps[id]
	return i, ok
}

// mapDependents matches the calculator's dependents with the household's:
// the workpaper keeps the household's order and names each one by first name
// (or "a dependent") with its date of birth.
func (c *Context) mapDependents() {
	c.deps = map[string]int{}
	used := make([]bool, len(c.Input.Dependents))
	for _, d := range c.Data.People.Dependents {
		name := strings.TrimSpace(d.FirstName)
		if name == "" {
			name = "a dependent"
		}
		for i, cd := range c.Input.Dependents {
			if used[i] || cd.Name != name {
				continue
			}
			if cd.BirthDate != "" && cd.BirthDate != d.BirthDate {
				continue
			}
			used[i] = true
			c.deps[d.ID] = i
			break
		}
	}
}

// FilerInput returns the calculator's person of a filer in a calculator
// input (nil for anyone else).
func FilerInput(in *calc.Input, person string) *calc.Person {
	switch person {
	case model.PersonTaxpayer:
		return &in.Taxpayer
	case model.PersonSpouse:
		return in.Spouse
	}
	return nil
}

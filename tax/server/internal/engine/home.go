package engine

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"seriextax/internal/apperr"
	"seriextax/internal/appinfo"
	"seriextax/internal/filing"
	"seriextax/internal/model"
	"seriextax/internal/store"
)

// S3 Home (final-ux 3.3): the household overview. The year cards, "Next for
// this household", "Coming up" (the dated steps of the chosen plan and of the
// year) and "Needs you" (the open findings of every year).

// Home is GET /api/h/{hid}/home.
type Home struct {
	Household string `json:"household"`
	Today     string `json:"today"`
	// Headline: "60 days left to make changes for 2026"; "" when no year is
	// in progress.
	Headline string     `json:"headline"`
	Cards    []YearCard `json:"cards"`
	// Next is "Next for this household": the open finding with the most
	// money at stake, else the next step. Nil when nothing is open.
	Next     *NextStep  `json:"next,omitempty"`
	ComingUp ComingUp   `json:"comingUp"`
	NeedsYou []NeedsYou `json:"needsYou"`
	// Start: a new household with nothing in it yet ("Start here: tell us
	// about your household. About 5 minutes. [Start]").
	Start bool `json:"start"`
	// Pending names the parts not built yet: "findings" (Needs you comes from
	// the status items until then), "plans" (the chosen plan's line),
	// "planSteps" (the chosen plan's steps).
	Pending []string `json:"pending"`
}

// YearCard is one year on Home.
type YearCard struct {
	Year int    `json:"year"`
	Kind string `json:"kind"` // "return", "planning", "prior", or "" for a year not set up
	// Title: "2026 return · in progress", "2027 · planning only, est.",
	// "2025 · last year".
	Title string `json:"title"`
	// State: "inProgress", "filed", "planning", "prior" or "notSetUp".
	State     string     `json:"state"`
	Box       *YearBox   `json:"box,omitempty"`       // the bottom line (nil for a year not set up)
	Body      string     `json:"body,omitempty"`      // "Not set up yet", "8 numbers from the return filed elsewhere"
	Plan      string     `json:"plan,omitempty"`      // "With Max savings ★: refund $4,491"
	Documents string     `json:"documents,omitempty"` // "Documents 5 of 5 · 1 estimate"
	Findings  string     `json:"findings,omitempty"`  // "Findings: 1 waiting, 1 to check, 2 save"
	Button    YearButton `json:"button"`
}

// YearButton is a card's button.
type YearButton struct {
	Label string `json:"label"` // "Continue: Details →", "Start 2027 from 2026…", "Open"
	// Action: "open" (the year at Step), "startNextYear" (D10 from Year-1),
	// "interview" (S2).
	Action string `json:"action"`
	Year   int    `json:"year"`
	Step   string `json:"step,omitempty"` // "documents", "details", "return", "plan" or "print"
}

// NextStep is "Next for this household: …".
type NextStep struct {
	Year   int     `json:"year"`
	Words  string  `json:"words"`  // "Answer 2 questions about Maria's IRA payout (up to $1,760 at stake)."
	Button string  `json:"button"` // "Answer"
	Target *Target `json:"target,omitempty"`
	From   string  `json:"from"` // "finding", "status" or "step"
	ID     string  `json:"id"`   // the finding, status item or step id
}

// ComingUp is the dated to-do list of the year in progress.
type ComingUp struct {
	Year   int    `json:"year"`
	Plan   string `json:"plan"` // "Max savings ★"; "" without a chosen plan
	PlanID int64  `json:"planId,omitempty"`
	Title  string `json:"title"` // "Coming up · from your chosen plan, Max savings ★"
	// Steps in date order; the screen puts steps with the same date on one
	// row ("$3,750 into the HSA; file the 2026 return").
	Steps []PlanStep `json:"steps"`
}

// PlanStep is one dated step. Ids are stable, so "Mark steps done" survives
// a save (planning.stepsDone keeps id -> date).
type PlanStep struct {
	// ID: "replace:doc:12" (an estimate to replace), "expected:doc:12",
	// "estimate:2026:4" (an estimated payment), "file:2026", or the
	// strategies track's "plan:<strategy id>:<n>".
	ID       string  `json:"id"`
	Year     int     `json:"year"`
	Date     string  `json:"date"`     // YYYY-MM-DD it is due by
	When     string  `json:"when"`     // "Before Nov 6", "Jan 15, 2027", "Early Feb"
	DaysLeft int     `json:"daysLeft"` // from today to Date (negative when it has passed)
	Text     string  `json:"text"`     // "Ask Brightline payroll to add $3,625 to each of Harold's last 4 paychecks (401(k))"
	More     string  `json:"more,omitempty"`
	Kind     string  `json:"kind"`               // "plan", "document", "payment" or "filing"
	Strategy string  `json:"strategy,omitempty"` // plan steps: the strategy id in the plan
	Done     string  `json:"done,omitempty"`     // the date it was marked done
	Target   *Target `json:"target,omitempty"`
}

// NeedsYou is one open finding (or, before findings are built, one open
// status item) of a year.
type NeedsYou struct {
	Year    int     `json:"year"`
	Kind    string  `json:"kind"` // "fix", "waiting" or "check"
	Title   string  `json:"title"`
	ID      string  `json:"id"`
	AtStake int64   `json:"atStake,omitempty"`
	Target  *Target `json:"target,omitempty"`
}

// StepRequest is PUT /steps/{sid}: mark a step done.
type StepRequest struct {
	Done bool `json:"done"`
}

// Home figures the household overview.
func (e *Engine) Home(ctx context.Context, h *store.Household) (*Home, error) {
	today := e.today()
	home := &Home{Household: h.ID, Today: today.Format(time.DateOnly), Cards: []YearCard{}, NeedsYou: []NeedsYou{}, Pending: []string{},
		ComingUp: ComingUp{Steps: []PlanStep{}}}
	years, err := h.Years(ctx)
	if err != nil {
		return nil, err
	}
	runs := map[int]*Run{}
	for _, y := range years {
		run, err := e.Prepare(ctx, h, y.Year, nil)
		if err != nil {
			return nil, err
		}
		runs[y.Year] = run
	}
	focus := focusYear(years, runs)
	pend := func(p string) {
		for _, x := range home.Pending {
			if x == p {
				return
			}
		}
		home.Pending = append(home.Pending, p)
	}
	if focus != 0 {
		if r := runs[focus]; r != nil && r.Data.People.Taxpayer.FirstName == "" && len(r.Data.Documents) == 0 {
			home.Start = true
		}
	}

	// cards: the year in progress, the next year (or the card that sets it
	// up), the later years, then the earlier years, newest first
	// (final-ux 3.3: "2026 return · in progress", "2027 · planning only,
	// est.", "2025 · last year")
	var order []int
	for _, y := range years {
		order = append(order, y.Year)
	}
	sort.Ints(order)
	if focus != 0 {
		home.Cards = append(home.Cards, e.yearCard(ctx, h, runs[focus], focus, pend))
		if _, ok := runs[focus+1]; !ok && appinfo.Supported(focus+1) && runs[focus].Kind != store.KindPrior {
			kind := "planning only"
			if !appinfo.PlanningOnly(focus + 1) {
				kind = "return"
			}
			title := fmt.Sprintf("%d · %s", focus+1, kind)
			if tablesLine(focus + 1).Estimated {
				title += ", est."
			}
			home.Cards = append(home.Cards, YearCard{Year: focus + 1, Title: title, State: "notSetUp", Body: "Not set up yet",
				Button: YearButton{Label: fmt.Sprintf("Start %d from %d…", focus+1, focus), Action: "startNextYear", Year: focus}})
		}
		for _, y := range order {
			if y > focus {
				home.Cards = append(home.Cards, e.yearCard(ctx, h, runs[y], focus, pend))
			}
		}
		for i := len(order) - 1; i >= 0; i-- {
			if order[i] < focus {
				home.Cards = append(home.Cards, e.yearCard(ctx, h, runs[order[i]], focus, pend))
			}
		}
	}
	if home.Start {
		home.Cards = []YearCard{{Year: focus, Kind: runs[focus].Kind, Title: "Start here", State: "inProgress",
			Body:   "Tell us about your household. About 5 minutes.",
			Button: YearButton{Label: "Start", Action: "interview", Year: focus}}}
	}

	if r := runs[focus]; r != nil && r.Kind == store.KindReturn && r.Result.Filed == "" {
		home.Headline = daysLeftWords(today, focus)
	}
	if r := runs[focus]; r != nil && r.Kind != store.KindPrior {
		cu, err := e.comingUp(ctx, h, r, pend)
		if err != nil {
			return nil, err
		}
		home.ComingUp = *cu
	}

	// Needs you and Next, from every year that isn't filed
	var bestFinding *Finding
	bestYear := 0
	for _, y := range order {
		r := runs[y]
		if r == nil || r.Kind == store.KindPrior || r.Result.Filed != "" {
			continue
		}
		res := r.Result
		if containsString(res.Pending, "findings") {
			pend("findings")
			for _, it := range res.Status.Items {
				kind := "waiting"
				if it.Kind == "question" {
					kind = "check"
				}
				home.NeedsYou = append(home.NeedsYou, NeedsYou{Year: y, Kind: kind, Title: it.Title, ID: it.ID, Target: statusTarget(it)})
			}
			continue
		}
		for i := range res.Findings {
			f := &res.Findings[i]
			if f.Decision != nil {
				continue
			}
			if f.Kind == "fix" || f.Kind == "waiting" || f.Kind == "check" {
				home.NeedsYou = append(home.NeedsYou, NeedsYou{Year: y, Kind: f.Kind, Title: f.Title, ID: f.ID, AtStake: f.AtStake, Target: f.Target})
			}
			if f.Kind != "note" && (bestFinding == nil || f.AtStake > bestFinding.AtStake) {
				bestFinding, bestYear = f, y
			}
		}
	}
	sort.SliceStable(home.NeedsYou, func(i, j int) bool {
		ri, rj := kindRank(home.NeedsYou[i].Kind), kindRank(home.NeedsYou[j].Kind)
		if ri != rj {
			return ri > rj
		}
		return home.NeedsYou[i].AtStake > home.NeedsYou[j].AtStake
	})
	// "Next for this household" always names one concrete action: the
	// finding with the most money at stake, else an open question, else the
	// next step that asks for something
	if bestFinding != nil {
		home.Next = findingNext(bestYear, bestFinding)
		return home, nil
	}
	for _, n := range home.NeedsYou {
		if n.Kind == "check" || n.Kind == "fix" {
			button := "Open"
			if n.Kind == "check" {
				button = "Answer"
			}
			home.Next = &NextStep{Year: n.Year, Words: n.Title, Button: button, Target: n.Target, From: "status", ID: n.ID}
			return home, nil
		}
	}
	for _, s := range home.ComingUp.Steps {
		if s.Done == "" && s.DaysLeft >= 0 && !strings.HasPrefix(s.Text, "No ") {
			home.Next = &NextStep{Year: s.Year, Words: strings.TrimSuffix(s.Text, ".") + " (" + s.When + ").", Button: "Open", Target: s.Target, From: "step", ID: s.ID}
			break
		}
	}
	return home, nil
}

// focusYear is the year Home is about: the latest return year (not one
// filed elsewhere), else the latest planning year, else the latest year.
func focusYear(years []store.Year, runs map[int]*Run) int {
	pick := 0
	for _, kind := range []string{store.KindReturn, store.KindPlanning, store.KindPrior} {
		for _, y := range years {
			if y.Kind == kind && y.Year > pick {
				pick = y.Year
			}
		}
		if pick != 0 {
			return pick
		}
	}
	return pick
}

// yearCard builds one year's card.
func (e *Engine) yearCard(ctx context.Context, h *store.Household, run *Run, focus int, pend func(string)) YearCard {
	res := run.Result
	box := res.Box()
	c := YearCard{Year: run.Year, Kind: run.Kind, Box: &box}
	switch {
	case run.Kind == store.KindPrior:
		c.Title = fmt.Sprintf("%d · last year", run.Year)
		if run.Year != focus-1 {
			c.Title = fmt.Sprintf("%d · filed elsewhere", run.Year)
		}
		c.State, c.Body = "prior", "8 numbers from the return filed elsewhere"
		c.Button = YearButton{Label: "Open", Action: "open", Year: run.Year, Step: "details"}
		return c
	case res.Filed != "":
		c.Title, c.State = fmt.Sprintf("%d return · filed", run.Year), "filed"
		c.Button = YearButton{Label: "Open", Action: "open", Year: run.Year, Step: "print"}
	case run.Kind == store.KindPlanning:
		c.Title, c.State = fmt.Sprintf("%d · planning only", run.Year), "planning"
		if res.Tables.Estimated {
			c.Title += ", est."
		}
		c.Button = YearButton{Label: "Continue: Plan →", Action: "open", Year: run.Year, Step: "plan"}
	default:
		c.Title, c.State = fmt.Sprintf("%d return · in progress", run.Year), "inProgress"
		label, step := continueStep(run)
		c.Button = YearButton{Label: label, Action: "open", Year: run.Year, Step: step}
	}
	c.Documents = documentWords(run)
	if containsString(res.Pending, "findings") {
		pend("findings")
	} else {
		c.Findings = findingWords(res.Counts)
	}
	if plan := chosenPlan(run); plan > 0 && res.Filed == "" {
		pr, err := e.Prepare(ctx, h, run.Year, &PlanRequest{Scenario: plan})
		switch {
		case IsNotBuilt(err):
			pend("plans")
		case err == nil && pr.Result.Plan != nil:
			c.Plan = fmt.Sprintf("With %s ★: %s", pr.Result.Plan.Name, planBoxWords(pr.Result.ResultBox))
		}
	}
	return c
}

// chosenPlan is the year's chosen plan ★ (0 when none).
func chosenPlan(run *Run) int64 {
	id, err := strconv.ParseInt(run.Data.Sections.Planning.ChosenPlan, 10, 64)
	if err != nil || id <= 0 {
		return 0
	}
	return id
}

// planBoxWords is a plan's bottom line in Home's words: "refund $4,491".
func planBoxWords(b ResultBox) string {
	switch b.State {
	case "refund":
		return "refund " + money(b.Amount)
	case "owe":
		return "you owe " + money(b.Amount)
	}
	return "nothing to pay or get back"
}

// neededToFile reports whether a kind of document is needed to file: a
// 5498-SA comes in May, after the deadline, and is listed as "Not needed to
// file" (final-ux 3.4), so it doesn't count in "Documents 5 of 5".
func neededToFile(kind string) bool {
	info := model.Catalog().Kind(kind)
	return info == nil || info.NeededToFile
}

// documentWords counts the year's documents: "Documents 5 of 5 · 1 estimate".
func documentWords(run *Run) string {
	entered, expected, estimates := 0, 0, 0
	for _, d := range run.Data.Documents {
		if !neededToFile(d.Kind) {
			continue
		}
		switch baseOf(d.Data).Status {
		case model.StatusPaper:
			entered++
		case model.StatusEstimate:
			entered++
			estimates++
		case model.StatusExpected:
			expected++
		}
	}
	if entered+expected == 0 {
		return "No documents yet"
	}
	w := fmt.Sprintf("Documents %d of %d", entered, entered+expected)
	if estimates > 0 {
		w += " · " + plural(estimates, "estimate", "estimates")
	}
	return w
}

// findingWords counts the open findings by kind: "Findings: 1 waiting, 1 to
// check, 2 save".
func findingWords(c FindingCounts) string {
	if c.Open == 0 {
		return "No findings"
	}
	var w []string
	for _, k := range []struct {
		n    int
		word string
	}{{c.Fix, "to fix"}, {c.Waiting, "waiting"}, {c.Check, "to check"}, {c.NotCovered, "not covered"}, {c.Save, "save"}, {c.Note, "note"}} {
		if k.n > 0 {
			word := k.word
			if word == "note" && k.n > 1 {
				word = "notes"
			}
			w = append(w, fmt.Sprintf("%d %s", k.n, word))
		}
	}
	return "Findings: " + strings.Join(w, ", ")
}

// continueStep is where a year in progress continues (final-ux 2.2): the
// first step that still needs something.
func continueStep(run *Run) (label, step string) {
	entered, expected := 0, 0
	for _, d := range run.Data.Documents {
		if !neededToFile(d.Kind) {
			continue
		}
		switch baseOf(d.Data).Status {
		case model.StatusPaper, model.StatusEstimate:
			entered++
		case model.StatusExpected:
			expected++
		}
	}
	open := false
	for _, s := range run.Data.Sections.Review.Topics {
		if s == "open" {
			open = true
		}
	}
	res := run.Result
	switch {
	case entered == 0 && expected == 0:
		return "Add your first document", "documents"
	case expected > 0:
		return "Continue: Documents →", "documents"
	case open:
		return "Continue: Details →", "details"
	case res.Counts.Fix > 0 || res.Status.Questions > 0:
		return "Continue: Return →", "return"
	case chosenPlan(run) == 0:
		return "Continue: Plan →", "plan"
	}
	return "Continue: Print and file →", "print"
}

// daysLeftWords: "60 days left to make changes for 2026", or after the year
// ends, the days left to file it.
func daysLeftWords(today time.Time, year int) string {
	switch {
	case today.Year() == year:
		end := time.Date(year, time.December, 31, 0, 0, 0, 0, today.Location())
		d := int(end.Sub(today).Hours() / 24)
		return plural(d, "day", "days") + " left to make changes for " + strconv.Itoa(year)
	case today.Year() == year+1:
		dates, err := filing.Dates(year)
		if err != nil {
			return ""
		}
		due := dates.File.Date.Time
		d := daysBetween(today, due)
		if d < 0 {
			return ""
		}
		return fmt.Sprintf("%s left to file your %d return (due %s)", plural(d, "day", "days"), year, dateWords(due))
	}
	return ""
}

// daysBetween counts calendar days from a to b.
func daysBetween(a, b time.Time) int {
	a = time.Date(a.Year(), a.Month(), a.Day(), 0, 0, 0, 0, time.UTC)
	b = time.Date(b.Year(), b.Month(), b.Day(), 0, 0, 0, 0, time.UTC)
	return int(b.Sub(a).Hours() / 24)
}

func containsString(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

func kindRank(kind string) int {
	return map[string]int{"fix": 6, "waiting": 5, "check": 4, "notCovered": 3, "save": 2, "note": 1}[kind]
}

// statusTarget is where a status item's button goes.
func statusTarget(it StatusItem) *Target {
	if it.DocumentID > 0 {
		return &Target{Kind: "document", DocumentID: it.DocumentID, Field: it.Field}
	}
	if it.Topic != "" {
		return &Target{Kind: "topic", Topic: it.Topic, Field: it.Field}
	}
	return nil
}

// findingNext is "Next for this household" from a finding.
func findingNext(year int, f *Finding) *NextStep {
	words := f.Next
	if words == "" {
		words = f.Title
	}
	words = strings.TrimSuffix(words, ".")
	if f.AtStake > 0 {
		words += fmt.Sprintf(" (up to %s at stake)", money(f.AtStake))
	}
	n := &NextStep{Year: year, Words: capFirst(words) + ".", Button: "Open", Target: f.Target, From: "finding", ID: f.ID}
	if len(f.Buttons) > 0 {
		n.Button = f.Buttons[0].Label
		if n.Target == nil {
			n.Target = f.Buttons[0].Target
		}
	}
	return n
}

func capFirst(s string) string {
	if s == "" {
		return s
	}
	return strings.ToUpper(s[:1]) + s[1:]
}

// comingUp lists the dated steps of a year: the chosen plan's (strategies
// track), the estimates to replace and the documents to enter, the next
// estimated payment and the filing date.
func (e *Engine) comingUp(ctx context.Context, h *store.Household, run *Run, pend func(string)) (*ComingUp, error) {
	cu := &ComingUp{Year: run.Year, Title: "Coming up", Steps: []PlanStep{}}
	today := run.Today
	add := func(s PlanStep) {
		s.Year = run.Year
		if t := parseDate(s.Date); !t.IsZero() {
			s.DaysLeft = daysBetween(today, t)
		}
		s.Done = run.Data.Sections.Planning.StepsDone[s.ID]
		cu.Steps = append(cu.Steps, s)
	}
	if id := chosenPlan(run); id > 0 && run.Result.Filed == "" {
		if sc, err := h.Scenario(ctx, run.Year, id); err == nil {
			cu.Plan, cu.PlanID = sc.Name+" ★", id
			cu.Title = "Coming up · from your chosen plan, " + cu.Plan
			var body model.Scenario
			if json.Unmarshal(sc.Data, &body) == nil {
				if fn := stepsHook(); fn != nil {
					steps, err := fn(run, &body)
					if err != nil && !IsNotBuilt(err) {
						return nil, err
					}
					for _, s := range steps {
						s.Kind = "plan"
						add(s)
					}
				} else if hasMoves(&body) {
					pend("planSteps")
				}
			}
		}
	}
	if run.Result.Filed == "" && run.Kind == store.KindReturn {
		arrives := arrivalByKind()
		for _, it := range run.Result.Status.Items {
			if it.DocumentID == 0 || (it.Kind != "estimate" && it.Kind != "expected") {
				continue
			}
			date, when := arrivalDate(arrives[it.DocKind], run.Year)
			s := PlanStep{Date: date, When: when, Kind: "document", Target: &Target{Kind: "document", DocumentID: it.DocumentID}}
			if it.Kind == "estimate" {
				s.ID = "replace:doc:" + strconv.FormatInt(it.DocumentID, 10)
				s.Text = strings.TrimSuffix(it.Title, " is an estimate") + ": replace the estimate with the real form"
			} else {
				s.ID = "expected:doc:" + strconv.FormatInt(it.DocumentID, 10)
				s.Text = "Enter " + strings.TrimSuffix(strings.TrimPrefix(it.Title, "Waiting for "), ".") + " when it comes"
			}
			add(s)
		}
		if dates, err := filing.Dates(run.Year); err == nil {
			// the next estimated payment still ahead
			for i, d := range dates.Estimates {
				if d.Date.Time.Before(today) {
					continue
				}
				amount := int64(0)
				if f := run.Calc.Form("f1040"); f != nil {
					amount = f.Lines[fmt.Sprintf("ws.es.voucher.%d", i+1)]
				}
				s := PlanStep{ID: fmt.Sprintf("estimate:%d:%d", run.Year, i+1), Date: d.Date.Time.Format(time.DateOnly), When: dateWords(d.Date.Time), Kind: "payment"}
				if amount > 0 {
					s.Text = fmt.Sprintf("Pay %s of estimated tax for %d (Form 1040-ES voucher %d)", money(amount), run.Year, i+1)
				} else {
					s.Text = "No estimated payment needed"
				}
				add(s)
				break
			}
			add(PlanStep{ID: fmt.Sprintf("file:%d", run.Year), Date: dates.File.Date.Time.Format(time.DateOnly), When: dateWords(dates.File.Date.Time),
				Text: fmt.Sprintf("File the %d return", run.Year), Kind: "filing", Target: &Target{Kind: "print"}})
		}
	}
	sort.SliceStable(cu.Steps, func(i, j int) bool {
		a, b := cu.Steps[i].Date, cu.Steps[j].Date
		if (a == "") != (b == "") {
			return a != ""
		}
		return a < b
	})
	return cu, nil
}

// hasMoves reports whether a plan has an enabled move other than "what if"
// facts (only those have steps).
func hasMoves(p *model.Scenario) bool {
	for _, s := range p.Strategies {
		if s.Enabled && s.Type != StrategyWhatIf {
			return true
		}
	}
	return false
}

// arrivalByKind is when each kind of document usually arrives (the model's
// catalog words).
func arrivalByKind() map[string]string {
	out := map[string]string{}
	for _, k := range model.Catalog().Kinds {
		out[k.Kind] = k.Arrives
	}
	return out
}

// arrivalDate turns "Usually by the end of January." into the date to look
// for the paper: early February (or mid-February) of the next year.
func arrivalDate(words string, year int) (date, when string) {
	switch {
	case strings.Contains(words, "mid-February"):
		return fmt.Sprintf("%d-02-15", year+1), "Mid-Feb"
	case strings.Contains(words, "end of May"):
		return fmt.Sprintf("%d-06-01", year+1), "Early Jun"
	}
	return fmt.Sprintf("%d-02-01", year+1), "Early Feb"
}

var reStepID = regexp.MustCompile(`^[a-z][a-z0-9]*(?:[:._-][a-z0-9]+)*$`)

// MarkStep marks a to-do step done (or not done) in the year's
// planning.stepsDone, then answers the new Home.
func (e *Engine) MarkStep(ctx context.Context, h *store.Household, year int, id string, done bool) (*Home, error) {
	if len(id) > 120 || !reStepID.MatchString(id) {
		return nil, apperr.Validation("sid", "%q is not a step of the to-do list.", id)
	}
	sec, err := h.Section(ctx, year, model.SectionPlanning)
	if err != nil {
		return nil, err
	}
	var pl model.Planning
	if err := decodeInto(sec.Data, &pl, model.SectionPlanning); err != nil {
		return nil, err
	}
	if pl.StepsDone == nil {
		pl.StepsDone = map[string]string{}
	}
	if done {
		pl.StepsDone[id] = e.today().Format(time.DateOnly)
	} else {
		delete(pl.StepsDone, id)
	}
	raw, err := json.Marshal(withLists(&pl))
	if err != nil {
		return nil, err
	}
	if _, err := h.PutSection(ctx, year, model.SectionPlanning, sec.Rev, raw); err != nil {
		return nil, err
	}
	return e.Home(ctx, h)
}

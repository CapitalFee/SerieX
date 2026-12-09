package printing

import (
	"strings"

	"seriextax/internal/calc"
	"seriextax/internal/engine"
	"seriextax/internal/filing"
	"seriextax/internal/model"
)

// household is what the printed pages say about the people of one return:
// names as the forms want them, the address, and the dependents on the return
// in the calculator's order (so names line up with the credit boxes the
// calculator checks).
type household struct {
	name    string // the household's name, "Ferrante household"
	year    int
	people  model.People
	profile model.Profile
	status  string // the return's filing status: single, mfj, mfs, hoh, qss
	deps    []claimed
	others  []model.Dependent // dependents the return does not claim
}

// claimed is a dependent on the return.
type claimed struct {
	model.Dependent
	facts *model.DependentYear // the year's facts (months lived with you, student...); nil when not entered
	calc  calc.Dependent
}

func newHousehold(name string, run *engine.Run) *household {
	d := run.Data
	h := &household{name: name, year: run.Year, people: d.People, profile: d.Sections.Profile, status: run.Input.FilingStatus}
	facts := map[string]*model.DependentYear{}
	for i := range h.profile.Dependents {
		facts[h.profile.Dependents[i].Person] = &h.profile.Dependents[i]
	}
	// The calculator's dependents are the household's, in the same order, less
	// those the return doesn't claim (workpaper.dependents): match them in turn
	// by first name and date of birth.
	next := 0
	used := map[string]bool{}
	for _, cd := range run.Input.Dependents {
		for i := next; i < len(d.People.Dependents); i++ {
			pd := d.People.Dependents[i]
			name := strings.TrimSpace(pd.FirstName)
			if name == "" {
				name = "a dependent"
			}
			if name != cd.Name || (cd.BirthDate != "" && pd.BirthDate != cd.BirthDate) {
				continue
			}
			h.deps = append(h.deps, claimed{Dependent: pd, facts: facts[pd.ID], calc: cd})
			used[pd.ID] = true
			next = i + 1
			break
		}
	}
	for _, pd := range d.People.Dependents {
		if !used[pd.ID] {
			h.others = append(h.others, pd)
		}
	}
	return h
}

// joint reports a joint return.
func (h *household) joint() bool { return h.status == "mfj" }

// spouseOnReturn reports a return that prints the spouse's number: joint, or
// married filing separately.
func (h *household) spouseOnReturn() bool {
	return h.people.Spouse != nil && (h.status == "mfj" || h.status == "mfs")
}

// filers are the people whose names head the return.
func (h *household) filers() []string {
	if h.joint() && h.people.Spouse != nil {
		return []string{model.PersonTaxpayer, model.PersonSpouse}
	}
	return []string{model.PersonTaxpayer}
}

// person returns a person of the household by id ("taxpayer", "spouse" or a
// dependent's id), or nil.
func (h *household) person(id string) *model.Person {
	switch id {
	case model.PersonTaxpayer:
		return &h.people.Taxpayer
	case model.PersonSpouse:
		return h.people.Spouse
	}
	for i := range h.people.Dependents {
		if h.people.Dependents[i].ID == id {
			return &h.people.Dependents[i].Person
		}
	}
	return nil
}

// firstMI is the first name and middle initial: "Harold J".
func (h *household) firstMI(id string) string {
	p := h.person(id)
	if p == nil {
		return ""
	}
	return strings.TrimSpace(strings.TrimSpace(p.FirstName) + " " + strings.Trim(strings.TrimSpace(p.MiddleInitial), "."))
}

// last is the last name with its suffix: "Ferrante Jr".
func (h *household) last(id string) string {
	p := h.person(id)
	if p == nil {
		return ""
	}
	return strings.TrimSpace(strings.TrimSpace(p.LastName) + " " + strings.TrimSpace(p.Suffix))
}

// full is the whole name: "Harold J Ferrante Jr".
func (h *household) full(id string) string {
	return strings.TrimSpace(h.firstMI(id) + " " + h.last(id))
}

// first is the first name for sentences: "Harold", or "you" and "your spouse"
// when no name is entered.
func (h *household) first(id string) string {
	if p := h.person(id); p != nil && strings.TrimSpace(p.FirstName) != "" {
		return strings.TrimSpace(p.FirstName)
	}
	switch id {
	case model.PersonTaxpayer:
		return "you"
	case model.PersonSpouse:
		return "your spouse"
	}
	return "a dependent"
}

// display names a person in a list: the whole name, or the first name words.
func (h *household) display(id string) string {
	if n := h.full(id); n != "" {
		return n
	}
	return upperFirst(h.first(id))
}

// returnNames is the "Name(s) shown on return" of the schedules: "Harold J &
// Maria L Ferrante", or "Harold Ferrante & Maria Lopez" when the last names
// differ.
func (h *household) returnNames() string {
	if !h.joint() || h.people.Spouse == nil {
		return h.full(model.PersonTaxpayer)
	}
	a, b := h.firstMI(model.PersonTaxpayer), h.firstMI(model.PersonSpouse)
	la, lb := h.last(model.PersonTaxpayer), h.last(model.PersonSpouse)
	switch {
	case lb == "" || strings.EqualFold(la, lb):
		return strings.TrimSpace(a + " & " + b + " " + la)
	case la == "":
		return strings.TrimSpace(a + " & " + b + " " + lb)
	}
	return strings.TrimSpace(a+" "+la) + " & " + strings.TrimSpace(b+" "+lb)
}

// sentenceNames names the filers in a sentence: "Harold and Maria", "Harold".
func (h *household) sentenceNames() string {
	var ns []string
	for _, id := range h.filers() {
		ns = append(ns, upperFirst(h.first(id)))
	}
	return joinAnd(ns)
}

// relationship is the relationship of a dependent in words: "Son".
func relationship(code string) string {
	for _, c := range model.Catalog().Lists[model.ListRelationships] {
		if c.Value == code {
			return c.Label
		}
	}
	return upperFirst(code)
}

// place is the filing package's place code of the household's address ("OR",
// filing.Foreign), or "" when there is no address yet.
func (h *household) place() string {
	a := h.profile.Address
	if strings.TrimSpace(a.State) == "" && strings.TrimSpace(a.Country) == "" {
		return ""
	}
	return filing.PlaceOf(a.State, a.Country)
}

// foreign reports an address outside the United States.
func (h *household) foreign() bool { return h.place() == filing.Foreign }

// street is the street address with the apartment, for forms with one line.
func (h *household) street() string {
	a := h.profile.Address
	s := strings.TrimSpace(a.Street)
	if apt := strings.TrimSpace(a.Apt); apt != "" {
		s += " " + apt
	}
	return s
}

// claimedIndex returns the position (1-based) of a dependent on the return, 0
// when the return doesn't claim them.
func (h *household) claimedIndex(id string) int {
	for i, d := range h.deps {
		if d.ID == id {
			return i + 1
		}
	}
	return 0
}

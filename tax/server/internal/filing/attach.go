package filing

import (
	"fmt"
	"maps"
	"slices"
	"strings"
)

// Kinds of papers the attach rules name, written like the document kinds of
// the household file.
const (
	PaperW2    = "w2"
	PaperW2c   = "w2c"
	PaperW2G   = "w2g"
	Paper1099R = "1099r"
	Paper2439  = "2439"
)

// attachKinds is the order of the rules and of the attach list.
var attachKinds = []string{PaperW2, PaperW2c, PaperW2G, Paper1099R, Paper2439}

// kindCleaner lets "W-2" and "1099-R" stand for the kinds w2 and 1099r.
var kindCleaner = strings.NewReplacer("-", "", " ", "")

// AttachRule says which copy of a kind of paper goes with the return.
type AttachRule struct {
	Kind string `json:"kind"` // w2, w2c, w2g, 1099r or 2439
	Form string `json:"form"` // "Form W-2"
	Copy string `json:"copy"` // the copy to attach, "B"
	// OnlyWithheld: attach it only when it shows federal income tax
	// withheld, in box Box.
	OnlyWithheld bool   `json:"onlyWithheld"`
	Box          string `json:"box,omitempty"`
	// With is the kind it travels with: a W-2c goes with the W-2 it corrects.
	With   string   `json:"with,omitempty"`
	Text   string   `json:"text"` // the rule in plain words
	Status Status   `json:"status"`
	Source Source   `json:"source"`
	Also   []Source `json:"also,omitempty"`
}

// Attach holds a tax year's rules for putting the paper return together.
type Attach struct {
	Year  int          `json:"year"`
	Where Note         `json:"where"` // where on the return the papers go
	Order Note         `json:"order"` // the order of the forms behind Form 1040
	Rules []AttachRule `json:"rules"`
	Dont  []Note       `json:"dont"` // what not to attach
}

// AttachRules returns the rules of a tax year (Assemble Your Return in the
// Form 1040 instructions, and the copy each form marks for the return).
func AttachRules(year int) (Attach, error) {
	f, err := loadFacts()
	if err != nil {
		return Attach{}, err
	}
	a, ok := f.attach[year]
	if !ok {
		return Attach{}, yearError{year, f.years}
	}
	a.Rules = slices.Clone(a.Rules)
	for i := range a.Rules {
		a.Rules[i].Also = slices.Clone(a.Rules[i].Also)
	}
	a.Dont = slices.Clone(a.Dont)
	return a, nil
}

// Paper is one paper the household entered, as the attach list needs it.
// The household's document kinds map onto Kind; a brokerage statement whose
// Form 1099-R page shows tax withheld is passed as a 1099r paper.
type Paper struct {
	ID       string `json:"id"`
	Kind     string `json:"kind"`  // w2, w2c, w2g, 1099r or 2439; other kinds are never attached
	Label    string `json:"label"` // how the screens name it, such as "W-2 from Brightline Logistics"
	Withheld bool   `json:"withheld"`
	// Corrects is, for a W-2c, the ID of the W-2 it corrects.
	Corrects string `json:"corrects,omitempty"`
}

// Attachment is one paper to attach to the front of Form 1040, page 1.
type Attachment struct {
	Paper Paper      `json:"paper"`
	Copy  string     `json:"copy"` // "B"
	Why   string     `json:"why"`  // in plain words
	Rule  AttachRule `json:"rule"`
}

// Attachments lists the papers to attach to the front of Form 1040, page 1,
// in this order: each Form W-2 followed by the W-2c forms that correct it,
// W-2c forms whose W-2 isn't listed, then the Forms W-2G, 1099-R and 2439
// that need attaching, each group in the order given. Papers of other kinds
// are never attached.
func Attachments(year int, papers []Paper) ([]Attachment, error) {
	rules, err := AttachRules(year)
	if err != nil {
		return nil, err
	}
	rule := map[string]AttachRule{}
	for _, r := range rules.Rules {
		rule[r.Kind] = r
	}
	kindOf := func(p Paper) string { return kindCleaner.Replace(strings.ToLower(strings.TrimSpace(p.Kind))) }
	var out []Attachment
	add := func(p Paper, kind, why string) {
		r := rule[kind]
		out = append(out, Attachment{Paper: p, Copy: r.Copy, Why: why, Rule: r})
	}
	placed := map[int]bool{}
	for i, p := range papers {
		if kindOf(p) != PaperW2 {
			continue
		}
		add(p, PaperW2, "Every Form W-2 goes with the return.")
		placed[i] = true
		for j, c := range papers {
			if kindOf(c) == PaperW2c && c.Corrects != "" && c.Corrects == p.ID && !placed[j] {
				add(c, PaperW2c, fmt.Sprintf("It corrects %s, so it goes right behind that W-2.", nameOf(p)))
				placed[j] = true
			}
		}
	}
	for i, p := range papers {
		if kindOf(p) == PaperW2c && !placed[i] {
			add(p, PaperW2c, "A corrected W-2 goes with the original W-2 it corrects. Attach Copy B of that original too.")
			placed[i] = true
		}
	}
	for _, kind := range []string{PaperW2G, Paper1099R, Paper2439} {
		for _, p := range papers {
			if kindOf(p) != kind {
				continue
			}
			r := rule[kind]
			switch {
			case !r.OnlyWithheld:
				add(p, kind, fmt.Sprintf("Every %s goes with the return.", r.Form))
			case p.Withheld:
				add(p, kind, fmt.Sprintf("Federal income tax was withheld (box %s).", r.Box))
			}
		}
	}
	return out, nil
}

func nameOf(p Paper) string {
	switch l := strings.TrimSpace(p.Label); {
	case l == "":
		return "its W-2"
	case strings.HasPrefix(strings.ToLower(l), "the "):
		return l
	default:
		return "the " + l
	}
}

type rawAttach struct {
	Years map[string]struct {
		Where rawNote   `json:"where"`
		Order rawNote   `json:"order"`
		Rules []rawRule `json:"rules"`
		Dont  []rawNote `json:"dont"`
	} `json:"years"`
}

type rawRule struct {
	Kind         string `json:"kind"`
	Form         string `json:"form"`
	Copy         string `json:"copy"`
	OnlyWithheld bool   `json:"onlyWithheld"`
	Box          string `json:"box"`
	With         string `json:"with"`
	Text         string `json:"text"`
	cite
	Also []cite `json:"also"`
}

func (f *facts) loadAttach() error {
	var raw rawAttach
	if err := decodeStrict("attach.json", &raw); err != nil {
		return err
	}
	p := &problems{file: "attach.json"}
	f.attach = map[int]Attach{}
	years := yearKeys(raw.Years, p)
	for _, year := range slices.Sorted(maps.Keys(years)) {
		ry := years[year]
		note := func(rn rawNote, where string) Note {
			src, doc := f.source(rn.cite, cite{}, p, where)
			if strings.TrimSpace(rn.Text) == "" || len(rn.Places) > 0 {
				p.add("%s: a note needs its text and applies to every place", where)
			}
			if doc.TaxYear > year {
				p.add("%s: %s is a document for a later year", where, doc.ID)
			}
			return Note{Text: rn.Text, Status: statusIn(doc, year), Source: src}
		}
		a := Attach{Year: year, Where: note(ry.Where, fmt.Sprintf("%d where", year)), Order: note(ry.Order, fmt.Sprintf("%d order", year))}
		seen := map[string]bool{}
		for i, rr := range ry.Rules {
			where := fmt.Sprintf("%d rule %d", year, i+1)
			src, doc := f.source(rr.cite, cite{}, p, where)
			r := AttachRule{Kind: rr.Kind, Form: rr.Form, Copy: rr.Copy, OnlyWithheld: rr.OnlyWithheld, Box: rr.Box,
				With: rr.With, Text: rr.Text, Status: statusIn(doc, year), Source: src}
			switch {
			case !slices.Contains(attachKinds, r.Kind):
				p.add("%s: unknown kind %q", where, r.Kind)
			case seen[r.Kind]:
				p.add("%s: %s has two rules", where, r.Kind)
			}
			seen[r.Kind] = true
			if r.Form == "" || r.Copy == "" || r.Text == "" {
				p.add("%s: the form, the copy and the text are needed", where)
			}
			if r.OnlyWithheld != (r.Box != "") {
				p.add("%s: a rule that depends on tax withheld names its box, and only then", where)
			}
			if r.With != "" && !slices.Contains(attachKinds, r.With) {
				p.add("%s: unknown kind %q to travel with", where, r.With)
			}
			if doc.TaxYear > year {
				p.add("%s: %s is a document for a later year", where, doc.ID)
			}
			for j, c := range rr.Also {
				s, _ := f.source(c, cite{}, p, fmt.Sprintf("%s also %d", where, j+1))
				r.Also = append(r.Also, s)
			}
			a.Rules = append(a.Rules, r)
		}
		for _, k := range attachKinds {
			if !seen[k] {
				p.add("%d: no rule for %s", year, k)
			}
		}
		slices.SortStableFunc(a.Rules, func(x, y AttachRule) int {
			return slices.Index(attachKinds, x.Kind) - slices.Index(attachKinds, y.Kind)
		})
		for i, rn := range ry.Dont {
			a.Dont = append(a.Dont, note(rn, fmt.Sprintf("%d dont %d", year, i+1)))
		}
		f.attach[year] = a
	}
	if len(f.attach) == 0 {
		p.add("no tax years")
	}
	return p.err()
}

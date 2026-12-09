package model

import (
	"strconv"
	"strings"
	"sync"
)

// CatalogData describes every document kind and section for the screens, which
// draw the entry forms from it: each box with its key in the JSON body, its
// printed box number, its label as printed on the paper form, its value type
// and a one-line help. The validator checks bodies against it too, so the
// screens and the checks never disagree.
//
// A field can exist only in some tax years (From/Until); two fields may share
// a key when their years do not overlap (box 1 of the 2025 Form 1099-NEC is
// box 1a in 2026). A label may hold {year}, {prior} or {next}, replaced by the
// tax year, the year before or the year after (ForYear does it).
type CatalogData struct {
	Years    []int               `json:"years"`
	Kinds    []KindInfo          `json:"kinds"`
	Sections []SectionInfo       `json:"sections"`
	Scenario []Field             `json:"scenario"` // the fields of a plan body
	Identity []Field             `json:"identity"` // the fields of an Identity (identity numbers, kept outside the household file)
	Lists    map[string][]Choice `json:"lists"`
}

// KindInfo describes one kind of document.
type KindInfo struct {
	Kind         string   `json:"kind"`
	Form         string   `json:"form"`   // the form's name, as printed: "Form W-2"
	Title        string   `json:"title"`  // the official title: "Wage and Tax Statement"
	Plain        string   `json:"plain"`  // plain words: "Wages from an employer"
	Issuer       string   `json:"issuer"` // who sends it: "Your employer"
	Group        string   `json:"group"`  // "work", "investments", "retirement", "home", "school", "health", "government", "selfEmployed" or "other"
	Owners       []string `json:"owners"` // allowed owners: "taxpayer", "spouse", "joint", "dependent"
	NeededToFile bool     `json:"neededToFile"`
	Arrives      string   `json:"arrives"` // when the paper form usually comes
	Help         string   `json:"help"`
	Fields       []Field  `json:"fields"`
}

// SectionInfo describes one section.
type SectionInfo struct {
	Name   string  `json:"name"`
	Title  string  `json:"title"`
	Level  string  `json:"level"` // "household" (year 0) or "year"
	Help   string  `json:"help"`
	Fields []Field `json:"fields"`
}

// Field describes one box of a document or one entry of a section.
type Field struct {
	Key    string  `json:"key"`             // JSON key in the body (inside a row for row fields; "*" for any key of a map)
	Box    string  `json:"box,omitempty"`   // the printed box number or letter; "" for unnumbered boxes and SerieX questions
	Label  string  `json:"label"`           // as printed on the paper form, or the plain question
	Type   string  `json:"type"`            // one of the Type* constants
	Help   string  `json:"help"`            // one line in plain words
	From   int     `json:"from,omitempty"`  // first tax year that has it (0: every year)
	Until  int     `json:"until,omitempty"` // last tax year that has it (0: every later year)
	List   string  `json:"list,omitempty"`  // code and choice fields: the name of the list in Catalog.Lists
	Max    int     `json:"max,omitempty"`   // rows: most rows; text: most characters; count: largest number
	Signed bool    `json:"signed,omitempty"`
	Paper  bool    `json:"paper"`          // a box printed on the paper form (false: a SerieX question)
	More   bool    `json:"more,omitempty"` // shown under "More boxes" until it has a value
	Fields []Field `json:"fields,omitempty"`
}

// Choice is one entry of a list (a code or a choice). Codes keep the words
// printed on the form in Label and say it plainly in Help.
type Choice struct {
	Value string `json:"value"`
	Label string `json:"label"`
	Help  string `json:"help,omitempty"`
	From  int    `json:"from,omitempty"`
	Until int    `json:"until,omitempty"`
}

// Field types.
const (
	TypeMoney    = "money"    // cents, a JSON integer; zero or more unless Signed
	TypeLoss     = "loss"     // cents, zero or negative (a loss carried over)
	TypeText     = "text"     // one line of text
	TypeNote     = "note"     // longer text, line breaks allowed
	TypeCheck    = "check"    // a check box: true or false
	TypeYesNo    = "yesno"    // a question: true, false or null (not answered)
	TypeDate     = "date"     // "YYYY-MM-DD"
	TypeSaleDate = "saleDate" // a date, "various" or "inherited" (Form 1099-B box 1b, 1c)
	TypeYear     = "year"     // a year such as 2025, or 0
	TypeCount    = "count"    // a whole number, zero or more
	TypeMonths   = "months"   // a number of months, 0 to 12
	TypePercent  = "percent"  // a percentage, 0 to 100 (or -100 to 100 when Signed)
	TypeCode     = "code"     // a code printed on the form, from List
	TypeCodes    = "codes"    // a list of codes from List (Max entries)
	TypeChoice   = "choice"   // a SerieX choice, from List
	TypeChoices  = "choices"  // several SerieX choices from List
	TypeState    = "state"    // a two-letter U.S. state or territory code
	TypeZIP      = "zip"      // 12345 or 12345-6789
	TypeEIN      = "ein"      // 12-3456789
	TypeSSN      = "ssn"      // 123-45-6789 (or an ITIN or ATIN); only in an Identity, never in the household file
	TypeRouting  = "routing"  // a bank routing number (Identity only)
	TypeAccount  = "account"  // a bank account number (Identity only)
	TypePIN5     = "pin5"     // a five-digit PIN
	TypeIPPIN    = "ippin"    // a six-digit Identity Protection PIN (Identity only)
	TypePhone    = "phone"    // a phone number
	TypeEmail    = "email"    // an email address
	TypeVIN      = "vin"      // a vehicle identification number
	TypeNAICS    = "naics"    // a six-digit principal business code
	TypeMCC      = "mcc"      // a four-digit merchant category code
	TypeTTOC     = "ttoc"     // Treasury Tipped Occupation Codes: up to Max three-digit codes
	TypePerson   = "person"   // a person id: "taxpayer", "spouse" or a dependent's id
	TypeID       = "id"       // the id of a row, unique in its list
	TypeRef      = "ref"      // the id of a row elsewhere (a business, a provider)
	TypeCoverage = "coverage" // 12 monthly values from List, January first
	TypeTime     = "time"     // an RFC 3339 time
	TypeRows     = "rows"     // a list of rows (Fields), at most Max
	TypeObject   = "object"   // a group of fields (Fields); null allowed
	TypeMap      = "map"      // an object with free keys; Fields[0] (key "*") describes the values
	TypeRaw      = "raw"      // any JSON object, or null
)

// Every year has its own copy of the boxes. Years before 2026 use the 2025
// layout; 2026 and later use the 2026 layout (2027 is planning only).

// available reports whether the field exists in the tax year.
func (f *Field) available(year int) bool {
	return (f.From == 0 || year >= f.From) && (f.Until == 0 || year <= f.Until)
}

func (c *Choice) available(year int) bool {
	return (c.From == 0 || year >= c.From) && (c.Until == 0 || year <= c.Until)
}

var (
	catalogOnce sync.Once
	catalogData *CatalogData
)

// Catalog returns the description of every document kind and section, for
// every tax year. The result is shared: do not change it.
func Catalog() *CatalogData {
	catalogOnce.Do(func() {
		catalogData = &CatalogData{
			Years:    TaxYears,
			Kinds:    documentKinds(),
			Sections: sectionInfos(),
			Scenario: scenarioFields(),
			Identity: identityFields(),
			Lists:    choiceLists(),
		}
	})
	return catalogData
}

// YearCatalog is the catalog of one tax year: only the fields and codes of
// that year's forms, with the years filled into the labels.
type YearCatalog struct {
	Year     int                 `json:"year"`
	Kinds    []KindInfo          `json:"kinds"`
	Sections []SectionInfo       `json:"sections"`
	Scenario []Field             `json:"scenario"`
	Identity []Field             `json:"identity"`
	Lists    map[string][]Choice `json:"lists"`
}

// ForYear returns the catalog of one tax year.
func (c *CatalogData) ForYear(year int) *YearCatalog {
	yc := &YearCatalog{Year: year, Lists: map[string][]Choice{}}
	for _, k := range c.Kinds {
		k.Fields = fieldsForYear(k.Fields, year)
		k.Owners = append([]string(nil), k.Owners...)
		yc.Kinds = append(yc.Kinds, k)
	}
	for _, s := range c.Sections {
		s.Fields = fieldsForYear(s.Fields, year)
		yc.Sections = append(yc.Sections, s)
	}
	yc.Scenario = fieldsForYear(c.Scenario, year)
	yc.Identity = fieldsForYear(c.Identity, year)
	for name, list := range c.Lists {
		var out []Choice
		for _, ch := range list {
			if ch.available(year) {
				ch.From, ch.Until = 0, 0
				ch.Label = yearLabel(ch.Label, year)
				out = append(out, ch)
			}
		}
		yc.Lists[name] = out
	}
	return yc
}

func fieldsForYear(fields []Field, year int) []Field {
	var out []Field
	for _, f := range fields {
		if !f.available(year) {
			continue
		}
		f.From, f.Until = 0, 0
		f.Label = yearLabel(f.Label, year)
		f.Help = yearLabel(f.Help, year)
		if len(f.Fields) > 0 {
			f.Fields = fieldsForYear(f.Fields, year)
		}
		out = append(out, f)
	}
	return out
}

// yearLabel fills {year}, {prior} and {next} into a label.
func yearLabel(s string, year int) string {
	if !strings.Contains(s, "{") {
		return s
	}
	return strings.NewReplacer(
		"{year}", strconv.Itoa(year),
		"{prior}", strconv.Itoa(year-1),
		"{next}", strconv.Itoa(year+1),
	).Replace(s)
}

// Kind returns the description of a document kind (nil when unknown).
func (c *CatalogData) Kind(kind string) *KindInfo {
	for i := range c.Kinds {
		if c.Kinds[i].Kind == kind {
			return &c.Kinds[i]
		}
	}
	return nil
}

// Section returns the description of a section (nil when unknown).
func (c *CatalogData) Section(name string) *SectionInfo {
	for i := range c.Sections {
		if c.Sections[i].Name == name {
			return &c.Sections[i]
		}
	}
	return nil
}

// DocumentKinds returns every document kind, in catalog order.
func DocumentKinds() []string {
	var out []string
	for _, k := range Catalog().Kinds {
		out = append(out, k.Kind)
	}
	return out
}

// SectionNames returns the section names of one level: "household" (year 0)
// or "year".
func SectionNames(level string) []string {
	var out []string
	for _, s := range Catalog().Sections {
		if s.Level == level {
			out = append(out, s.Name)
		}
	}
	return out
}

// listValue finds a value in a list and reports whether it exists at all and
// whether it exists in the tax year.
func (c *CatalogData) listValue(list, value string, year int) (exists, inYear bool, ch Choice) {
	for _, x := range c.Lists[list] {
		if x.Value == value {
			if x.available(year) {
				return true, true, x
			}
			exists, ch = true, x
		}
	}
	return exists, false, ch
}

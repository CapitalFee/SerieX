package filing

import (
	"maps"
	"slices"
	"strings"
)

// Forms the mailing lookups cover, by their IRS file stems.
const (
	FormF1040   = "f1040"
	FormF4868   = "f4868"
	FormF1040ES = "f1040es"
)

var formNames = map[string]string{FormF1040: "Form 1040", FormF4868: "Form 4868", FormF1040ES: "Form 1040-ES"}

// Alternative codes: the situation an alternative is for.
const (
	AltBonaFideResident = "bonaFideResident" // a bona fide resident of a territory deals with the territory
	AltForeignForms     = "foreignForms"     // Form 2555 or 4563, or a dual-status alien
	AltTerritoryReturn  = "territoryReturn"  // the separate return a territory asks for
	AltTerritoryCopy    = "territoryCopy"    // a copy the territory also needs
)

// Address is a mailing address, one printed line per entry.
type Address []string

// String writes the address on separate lines.
func (a Address) String() string { return strings.Join(a, "\n") }

// OneLine writes the address on one line, for tight spaces.
func (a Address) OneLine() string { return strings.Join(a, ", ") }

// Mailing answers "where do I mail it?" for one form, tax year and place.
type Mailing struct {
	Year        int     `json:"year"`
	Form        string  `json:"form"`     // f1040, f4868 or f1040es
	FormName    string  `json:"formName"` // "Form 1040"
	Place       string  `json:"place"`    // the place code, cleaned up
	PlaceName   string  `json:"placeName"`
	WithPayment bool    `json:"withPayment"`
	Address     Address `json:"address"`
	// OtherAddress is where the form goes in the other case: with a payment
	// when WithPayment is false, without one when it is true. Empty for Form
	// 1040-ES, which always goes with a payment.
	OtherAddress Address `json:"otherAddress,omitempty"`
	// Row is the row of the IRS table that applied, in the IRS's words.
	Row    string `json:"row"`
	Status Status `json:"status"`
	Source Source `json:"source"`
	// Note says in plain words what a status other than final means for
	// this answer, for example "Address from the 2025 instructions; check it
	// again when the 2026 instructions are published."
	Note string `json:"note,omitempty"`
	// Also lists other documents that give the same address.
	Also []Source `json:"also,omitempty"`
	// Notes are the rules printed with the table: P.O. boxes, postage.
	Notes []Note `json:"notes,omitempty"`
	// Alternatives are other places to mail in situations the IRS names
	// (a bona fide resident of a territory files with the territory) and
	// papers that must also go somewhere.
	Alternatives []Alternative `json:"alternatives,omitempty"`
}

// Alternative is another place to mail in a situation the main answer
// doesn't fit (Kind "instead"), or a second paper that also has to go
// somewhere (Kind "also").
type Alternative struct {
	Code    string  `json:"code"` // see the Alt constants
	Kind    string  `json:"kind"`
	When    string  `json:"when"` // the situation and what to do, in plain words
	Address Address `json:"address,omitempty"`
	Status  Status  `json:"status"`
	Source  Source  `json:"source"`
}

// MailingAddress says where to mail the Form 1040 for a tax year from a
// place (see Places), with or without a check or money order enclosed.
func MailingAddress(year int, place string, withPayment bool) (Mailing, error) {
	return lookup(year, FormF1040, place, withPayment)
}

// ExtensionAddress says where to mail Form 4868 for a tax year, with or
// without a payment.
func ExtensionAddress(year int, place string, withPayment bool) (Mailing, error) {
	return lookup(year, FormF4868, place, withPayment)
}

// EstimatedTaxAddress says where to mail the Form 1040-ES vouchers of a tax
// year's estimated tax. A voucher always goes with a payment. Until the IRS
// posts a year's Form 1040-ES, the answer comes from the year before, marked
// prior-year with a note.
func EstimatedTaxAddress(year int, place string) (Mailing, error) {
	return lookup(year, FormF1040ES, place, true)
}

func lookup(year int, form, place string, withPayment bool) (Mailing, error) {
	f, err := loadFacts()
	if err != nil {
		return Mailing{}, err
	}
	uses, ok := f.mail[year]
	if !ok {
		return Mailing{}, yearError{year, f.years}
	}
	p, ok := placeFor(place)
	if !ok {
		return Mailing{}, placeError(place)
	}
	u := uses[form]
	t := u.table
	r := t.byPlace[p.Code]
	m := Mailing{
		Year: year, Form: form, FormName: formNames[form],
		Place: p.Code, PlaceName: p.Name, WithPayment: withPayment,
		Row: r.who, Source: r.src, Status: weaker(u.status, statusIn(r.doc, year)),
		Note: joinSentences(u.note, r.note),
	}
	switch {
	case form == FormF1040ES:
		m.WithPayment = true
		m.Address = slices.Clone(r.pay)
	case withPayment:
		m.Address, m.OtherAddress = slices.Clone(r.pay), slices.Clone(r.noPay)
	default:
		m.Address, m.OtherAddress = slices.Clone(r.noPay), slices.Clone(r.pay)
	}
	for _, a := range u.also {
		if !a.withPaymentOnly || m.WithPayment {
			m.Also = append(m.Also, a.src)
		}
	}
	for _, a := range t.also {
		if slices.Contains(a.places, p.Code) {
			m.Also = append(m.Also, a.src)
		}
	}
	for _, n := range t.notes {
		if n.places == nil || slices.Contains(n.places, p.Code) {
			m.Notes = append(m.Notes, Note{Text: n.text, Status: statusIn(n.doc, year), Source: n.src})
		}
	}
	for _, a := range t.alts {
		if slices.Contains(a.places, p.Code) {
			m.Alternatives = append(m.Alternatives, Alternative{Code: a.code, Kind: a.kind, When: a.when,
				Address: slices.Clone(a.address), Status: statusIn(a.doc, year), Source: a.src})
		}
	}
	// The IRS sends anyone who files Form 2555 or 4563, or is a dual-status
	// alien, to the foreign row, wherever they live.
	if fr := t.foreignRow; fr != nil && fr != r {
		addr := fr.noPay
		if m.WithPayment {
			addr = fr.pay
		}
		m.Alternatives = append(m.Alternatives, Alternative{Code: AltForeignForms, Kind: "instead", When: fr.alsoFor,
			Address: slices.Clone(addr), Status: u.status, Source: fr.src})
	}
	return m, nil
}

func joinSentences(parts ...string) string {
	var out []string
	for _, s := range parts {
		if s = strings.TrimSpace(s); s != "" {
			out = append(out, s)
		}
	}
	return strings.Join(out, " ")
}

// mailUse is the table a tax year uses for one form.
type mailUse struct {
	table  *mailTable
	status Status
	note   string
	also   []mailAlso
}

type mailTable struct {
	id         string
	form       string
	doc        Document
	src        Source
	rows       []*mailRow
	byPlace    map[string]*mailRow
	foreignRow *mailRow // the row the alsoFor situations go to
	notes      []mailNote
	also       []mailAlso
	alts       []mailAlt
}

type mailRow struct {
	places     []string
	who        string
	noPay, pay Address
	alsoFor    string
	doc        Document
	src        Source
	note       string
	borrowed   bool // the table doesn't print this row: it comes from another document
}

type mailNote struct {
	places []string // nil: every place
	text   string
	doc    Document
	src    Source
}

type mailAlso struct {
	places          []string
	withPaymentOnly bool
	src             Source
}

type mailAlt struct {
	places  []string
	code    string
	kind    string
	who     string // the table row it comes from, when the table prints it
	when    string
	address Address
	doc     Document
	src     Source
}

type rawMailing struct {
	Tables map[string]rawTable          `json:"tables"`
	Years  map[string]map[string]rawUse `json:"years"`
}

type rawTable struct {
	Form         string    `json:"form"`
	Doc          string    `json:"doc"`
	At           string    `json:"at"`
	Page         int       `json:"page"`
	Rows         []rawRow  `json:"rows"`
	Notes        []rawNote `json:"notes"`
	Also         []rawAlso `json:"also"`
	Alternatives []rawAlt  `json:"alternatives"`
}

type rawRow struct {
	Places      []string `json:"places"`
	Who         string   `json:"who"`
	NoPayment   []string `json:"noPayment"`
	WithPayment []string `json:"withPayment"`
	AlsoFor     string   `json:"alsoFor"`
	// A row the table doesn't print names the document it comes from, quotes
	// it and says why in Note.
	Doc   string `json:"doc"`
	At    string `json:"at"`
	Page  int    `json:"page"`
	Quote string `json:"quote"`
	Note  string `json:"note"`
}

type rawNote struct {
	Places []string `json:"places"`
	Text   string   `json:"text"`
	cite
}

type rawAlso struct {
	Places          []string `json:"places"`
	WithPaymentOnly bool     `json:"withPaymentOnly"`
	cite
}

type rawAlt struct {
	Places  []string `json:"places"`
	Code    string   `json:"code"`
	Kind    string   `json:"kind"`
	Who     string   `json:"who"`
	When    string   `json:"when"`
	Address []string `json:"address"`
	cite
}

type rawUse struct {
	Table string    `json:"table"`
	Note  string    `json:"note"`
	Also  []rawAlso `json:"also"`
}

func (f *facts) loadMailing() error {
	var raw rawMailing
	if err := decodeStrict("mailing.json", &raw); err != nil {
		return err
	}
	p := &problems{file: "mailing.json"}
	tables := map[string]*mailTable{}
	for _, id := range slices.Sorted(maps.Keys(raw.Tables)) {
		if t := f.mailTable(id, raw.Tables[id], p); t != nil {
			tables[id] = t
		}
	}
	f.mail = map[int]map[string]*mailUse{}
	years := yearKeys(raw.Years, p)
	for _, year := range slices.Sorted(maps.Keys(years)) {
		forms := years[year]
		uses := map[string]*mailUse{}
		for _, form := range slices.Sorted(maps.Keys(formNames)) {
			ru, ok := forms[form]
			where := yearForm(year, form)
			if !ok {
				p.add("%s: missing", where)
				continue
			}
			t := tables[ru.Table]
			if t == nil {
				p.add("%s: unknown table %q", where, ru.Table)
				continue
			}
			if t.form != form {
				p.add("%s: table %q is for %s", where, ru.Table, t.form)
				continue
			}
			u := &mailUse{table: t, status: statusIn(t.doc, year), note: strings.TrimSpace(ru.Note)}
			for _, d := range t.docsUsed() {
				if d.TaxYear > year {
					p.add("%s: table %q cites %s, a document for a later year", where, t.id, d.ID)
				}
			}
			switch {
			case u.status != Final && u.note == "":
				p.add("%s: an address that isn't final needs a note saying what to check", where)
			case u.status == Final && u.note != "":
				p.add("%s: a final address needs no note", where)
			}
			for i, ra := range ru.Also {
				w := where + " also[" + itoa(i) + "]"
				if len(ra.Places) > 0 {
					p.add("%s: also-sources of a year apply to every place", w)
				}
				src, _ := f.source(ra.cite, cite{}, p, w)
				if src.Note == "" {
					p.add("%s: say what the document shows", w)
				}
				u.also = append(u.also, mailAlso{withPaymentOnly: ra.WithPaymentOnly, src: src})
			}
			uses[form] = u
		}
		for form := range forms {
			if _, ok := formNames[form]; !ok {
				p.add("%d: unknown form %q", year, form)
			}
		}
		f.mail[year] = uses
	}
	if len(f.mail) == 0 {
		p.add("no tax years")
	}
	return p.err()
}

// mailTable checks one table and returns it, or nil when it can't be used.
func (f *facts) mailTable(id string, rt rawTable, p *problems) *mailTable {
	where := "table " + id
	if _, ok := formNames[rt.Form]; !ok {
		p.add("%s: unknown form %q", where, rt.Form)
		return nil
	}
	tableCite := cite{Doc: rt.Doc, At: rt.At, Page: rt.Page}
	src, doc := f.source(tableCite, cite{}, p, where)
	t := &mailTable{id: id, form: rt.Form, doc: doc, src: src, byPlace: map[string]*mailRow{}}
	for i, rr := range rt.Rows {
		w := where + " row " + itoa(i+1)
		r := &mailRow{places: rr.Places, who: strings.TrimSpace(rr.Who), noPay: rr.NoPayment, pay: rr.WithPayment,
			alsoFor: strings.TrimSpace(rr.AlsoFor), doc: doc, src: src, note: strings.TrimSpace(rr.Note)}
		if rr.Doc != "" {
			r.borrowed = true
			r.src, r.doc = f.source(cite{Doc: rr.Doc, At: rr.At, Page: rr.Page, Quote: rr.Quote}, cite{}, p, w)
			if r.note == "" || r.src.Quote == "" {
				p.add("%s: a row the table doesn't print needs a quote and a note saying where it comes from", w)
			}
		} else if rr.At != "" || rr.Page != 0 || rr.Quote != "" || r.note != "" {
			p.add("%s: only a row from another document has its own section, page, quote or note", w)
		}
		if r.who == "" {
			p.add("%s: the row's words are missing", w)
		}
		if len(r.places) == 0 {
			p.add("%s: no places", w)
		}
		for _, code := range r.places {
			if _, ok := placeIndex[code]; !ok {
				p.add("%s: unknown place %q", w, code)
				continue
			}
			if other, dup := t.byPlace[code]; dup && other != r {
				p.add("%s: %s is in two rows", w, code)
			}
			t.byPlace[code] = r
		}
		if rt.Form == FormF1040ES {
			if len(r.pay) == 0 || len(r.noPay) > 0 {
				p.add("%s: Form 1040-ES rows have only the address for a payment", w)
			}
		} else if len(r.pay) == 0 || len(r.noPay) == 0 {
			p.add("%s: both addresses, with and without a payment, are needed", w)
		} else if slices.Equal(r.pay, r.noPay) {
			p.add("%s: the two addresses are the same", w)
		}
		cleanLines(r.pay, p, w)
		cleanLines(r.noPay, p, w)
		if r.alsoFor != "" {
			if t.foreignRow != nil || r.borrowed {
				p.add("%s: only one row of the table itself can take the alsoFor situations", w)
			}
			t.foreignRow = r
		}
		t.rows = append(t.rows, r)
	}
	for _, pl := range places {
		if _, ok := t.byPlace[pl.Code]; !ok {
			p.add("%s: no address for %s (%s)", where, pl.Name, pl.Code)
		}
	}
	for i, rn := range rt.Notes {
		w := where + " note " + itoa(i+1)
		s, d := f.source(rn.cite, tableCite, p, w)
		n := mailNote{places: rn.Places, text: strings.TrimSpace(rn.Text), doc: d, src: s}
		if n.text == "" {
			p.add("%s: the text is missing", w)
		}
		checkPlaces(rn.Places, false, p, w)
		t.notes = append(t.notes, n)
	}
	for i, ra := range rt.Also {
		w := where + " also " + itoa(i+1)
		s, _ := f.source(ra.cite, cite{}, p, w)
		if s.Note == "" {
			p.add("%s: say what the document shows", w)
		}
		if ra.WithPaymentOnly {
			p.add("%s: withPaymentOnly is for the also-sources of a year", w)
		}
		checkPlaces(ra.Places, true, p, w)
		t.also = append(t.also, mailAlso{places: ra.Places, src: s})
	}
	for i, ra := range rt.Alternatives {
		w := where + " alternative " + itoa(i+1)
		s, d := f.source(ra.cite, tableCite, p, w)
		a := mailAlt{places: ra.Places, code: ra.Code, kind: ra.Kind, who: strings.TrimSpace(ra.Who),
			when: strings.TrimSpace(ra.When), address: ra.Address, doc: d, src: s}
		switch a.code {
		case AltBonaFideResident, AltTerritoryReturn, AltTerritoryCopy:
		default:
			p.add("%s: unknown code %q", w, a.code)
		}
		switch {
		case a.kind == "instead" && len(a.address) == 0:
			p.add("%s: an alternative address needs the address", w)
		case a.kind != "instead" && a.kind != "also":
			p.add("%s: kind must be instead or also", w)
		}
		if a.when == "" {
			p.add("%s: say when it applies", w)
		}
		if a.who != "" && d.ID != doc.ID {
			p.add("%s: a row's words can only come with the table's own document", w)
		}
		cleanLines(a.address, p, w)
		checkPlaces(ra.Places, true, p, w)
		t.alts = append(t.alts, a)
	}
	return t
}

// docsUsed lists every document a table's answers can cite with a status.
func (t *mailTable) docsUsed() []Document {
	out := []Document{t.doc}
	for _, r := range t.rows {
		out = append(out, r.doc)
	}
	for _, n := range t.notes {
		out = append(out, n.doc)
	}
	for _, a := range t.alts {
		out = append(out, a.doc)
	}
	return out
}

func checkPlaces(codes []string, required bool, p *problems, where string) {
	if required && len(codes) == 0 {
		p.add("%s: no places", where)
	}
	for _, c := range codes {
		if _, ok := placeIndex[c]; !ok {
			p.add("%s: unknown place %q", where, c)
		}
	}
}

func yearForm(year int, form string) string { return itoa(year) + " " + form }

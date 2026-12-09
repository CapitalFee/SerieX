package findings

import (
	"bytes"
	"context"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"sync"
	"unicode"
	"unicode/utf8"

	"github.com/pdfcpu/pdfcpu/pkg/font"

	"seriextax/internal/calc"
	"seriextax/internal/engine"
	"seriextax/internal/forms"
	"seriextax/internal/model"
	"seriextax/internal/workpaper"
)

// The X group: the printed forms (final-ux 5, X01 to X04). These findings
// are about the return to file, so they are made on your return of a year
// to file, not on a plan's what-if or a planning-only year.
//
// X04 reads the lines a preparer typed over (Line.TypedOver, CONTRACT-2
// section 10.4). The engine fills it once the model keeps typed-over amounts
// (review.overrides) and the calculator uses them; until then no line is
// typed over and X04 doesn't show.
func init() {
	Register(Group{ID: "X", Codes: []string{"X01", "X02", "X03", "X04"}, Find: printedForms})
}

func printedForms(c *Context) {
	if c.Plan() || !c.isReturn() {
		return
	}
	x01Fit(c)
	x02Drafts(c)
	x03Statements(c)
	x04TypedOver(c)
}

// ---------------------------------------------------------------------------
// X04 (check): a line was typed over in preparer mode: "Line 16 was typed
// over. Calculated: $33,632. Typed: $33,500. Reason: client's worksheet."
// "Use calculated amount" removes the typed amount (DELETE /overrides/{ref});
// "Mark as checked" keeps it, with a note.

// ButtonUseCalculated removes a typed-over amount (X04): the target line goes
// back to the amount SerieX figures.
const ButtonUseCalculated = "useCalculated"

func x04TypedOver(c *Context) {
	for _, f := range c.Result.Forms {
		for _, l := range f.Lines {
			if l.TypedOver == nil {
				continue
			}
			// "Line 16" (Form 1040), "Schedule 1 line 13"; a line without a
			// printed number by its label, as written ("IRA deduction")
			line, on := "Line "+l.Number, "line "+l.Number
			if f.ID != "f1040" {
				line = f.Tab + " line " + l.Number
				on = line
			}
			if l.Number == "" {
				line = f.Tab + " (" + l.Label + ")"
				on = line
			}
			reason := strings.TrimSpace(l.TypedOver.Reason)
			if reason != "" && !strings.ContainsAny(reason[len(reason)-1:], ".?!") {
				reason += "."
			}
			why := fmt.Sprintf("Calculated: %s. Typed: %s.", Money(l.TypedOver.Figured), Money(l.Value))
			if reason != "" {
				why += " Reason: " + reason
			}
			c.Add(engine.Finding{
				ID: ID("X04", l.Ref), Code: "X04", Kind: Check,
				Title: line + " was typed over.", Why: why,
				Next:    "check the amount typed over on " + on,
				Buttons: []engine.FindingButton{Action(ButtonUseCalculated, "Use calculated amount", LineTarget(l.Ref))},
			})
		}
	}
}

// ---------------------------------------------------------------------------
// X01 (check): a value the forms can't print as entered: text cut to fit its
// box, or characters the forms' standard font lacks (accents outside
// Windows-1252 are dropped, other characters print as "?"). The forms filler
// (internal/forms) says so in its report when it fills the forms, and the
// Print and file step's check "Every amount fits its box" reads that report.
// Filling a form takes 80 ms or more, too slow for every run, so this group
// applies the filler's own rules without filling:
//   - characters outside Windows-1252 (the filler's WinAnsiEncoding);
//   - more characters than a box takes (the field map's maximum length): the
//     filler keeps the first ones;
//   - text that doesn't fit its box even at the filler's smallest font (4
//     points of Helvetica), laid out as the filler lays it out: one line, or
//     wrapped into the lines a multi-line box holds. The box's size, font and
//     line setting come from the blank form (forms.ListFields), read once per
//     form and kept; text that fits on one line of the field map's box at 4
//     points needs no reading at all.
//
// Names and the address, which the Print and file step prints on the forms,
// are tested for their characters.

// fillFont, fillMinSize, fillPad and fillLineSpacing are the forms filler's
// font, its smallest size, its inset on each side of a box and its line
// height (internal/forms appearance.go).
const (
	fillFont        = "Helvetica"
	fillMinSize     = 4.0
	fillPad         = 2.0
	fillLineSpacing = 1.15
)

func x01Fit(c *Context) {
	x01Names(c)
	warmBoxes(c.Year)
	for _, f := range c.Calc.Forms {
		if len(f.Text) == 0 {
			continue
		}
		rev, err := forms.Lookup(c.Year, f.ID)
		if err != nil {
			continue
		}
		keys := make([]string, 0, len(f.Text))
		for key := range f.Text {
			keys = append(keys, key)
		}
		sort.Strings(keys)
		for _, key := range keys {
			v := f.Text[key]
			if strings.HasPrefix(key, "ws.") || !hasLetter(v) {
				continue
			}
			fld, ok := rev.Field(key)
			if !ok || fld.Kind != forms.KindText {
				continue
			}
			printed := v
			if fld.MaxLen > 0 && utf8.RuneCountInString(v) > fld.MaxLen {
				printed = string([]rune(v)[:fld.MaxLen])
				x01TooLong(c, f, key, v, printed)
			}
			enc, lossy := winAnsi(printed)
			if lossy {
				x01Chars(c, f, key, v)
			}
			if fld.MaxLen == 0 && !fitsOneLine(fld, enc) {
				if b, ok := boxOf(rev, fld.Name); ok && b.clipped(enc) {
					x01TooLong(c, f, key, v, "")
				}
			}
		}
	}
}

// fitsOneLine reports text that fits on one line of the field map's box at
// the filler's smallest font: it then fits however the box lays it out.
func fitsOneLine(f *forms.Field, enc []byte) bool {
	one := bytes.ReplaceAll(enc, []byte{'\n'}, []byte{' '})
	w := f.Rect[2] - f.Rect[0]
	return w <= 0 || textWidth(one, fillMinSize) <= w-2*fillPad-0.5
}

// box is what the filler's layout needs of a text box of a blank form.
type box struct {
	w, h, size      float64 // the widget's size and the font size it asks for (0: automatic)
	multiline, comb bool
}

// clipped reports text the filler cuts off in this box (internal/forms
// layoutText): one line shrinks down to 4 points and is then cut; a
// multi-line box wraps the text and shrinks it in quarter points until the
// lines fit, and cuts the lines that still don't.
func (b box) clipped(enc []byte) bool {
	if b.comb {
		return false // comb boxes hold one character a cell; the maximum length covers them
	}
	avail := b.w - 2*fillPad
	if !b.multiline {
		return textWidth(bytes.ReplaceAll(enc, []byte{'\n'}, []byte{' '}), fillMinSize) > avail
	}
	size := b.size
	if size <= 0 {
		size = 12
	}
	slots := func(sz float64) int { return max(1, int(b.h/(sz*fillLineSpacing))) }
	lines := wrapText(enc, size, avail)
	for len(lines) > slots(size) && size > fillMinSize {
		size = max(fillMinSize, size-0.25)
		lines = wrapText(enc, size, avail)
	}
	return len(lines) > slots(size)
}

// wrapText breaks text into lines no wider than avail, a word longer than a
// line split, as the filler does (internal/forms wrap).
func wrapText(b []byte, size, avail float64) [][]byte {
	var lines [][]byte
	for _, para := range bytes.Split(b, []byte{'\n'}) {
		words := bytes.Fields(para)
		var cur []byte
		for _, wd := range words {
			cand := wd
			if len(cur) > 0 {
				cand = append(append(append([]byte{}, cur...), ' '), wd...)
			}
			if textWidth(cand, size) <= avail {
				cur = cand
				continue
			}
			if len(cur) > 0 {
				lines = append(lines, cur)
				cur = nil
			}
			for textWidth(wd, size) > avail && len(wd) > 1 {
				k := len(wd)
				for k > 1 && textWidth(wd[:k], size) > avail {
					k--
				}
				lines = append(lines, wd[:k])
				wd = wd[k:]
			}
			cur = append([]byte{}, wd...)
		}
		if len(cur) > 0 || len(words) == 0 {
			lines = append(lines, cur)
		}
	}
	return lines
}

// The boxes of each blank form, read once with forms.ListFields (a form
// takes 15 to 70 ms to read) and kept for the life of the server, by
// revision id and PDF field name.
var boxes struct {
	sync.Mutex
	byRev  map[string]map[string]box
	flight map[string]*sync.WaitGroup
	warmed map[int]bool
}

// boxOf returns a box of a blank form, reading the form the first time.
func boxOf(rev *forms.Revision, name string) (box, bool) {
	m := loadBoxes(rev)
	b, ok := m[name]
	return b, ok
}

func loadBoxes(rev *forms.Revision) map[string]box {
	id := rev.ID()
	boxes.Lock()
	if m, ok := boxes.byRev[id]; ok {
		boxes.Unlock()
		return m
	}
	if wg, ok := boxes.flight[id]; ok {
		boxes.Unlock()
		wg.Wait()
		boxes.Lock()
		m := boxes.byRev[id]
		boxes.Unlock()
		return m
	}
	if boxes.flight == nil {
		boxes.flight, boxes.byRev = map[string]*sync.WaitGroup{}, map[string]map[string]box{}
	}
	wg := &sync.WaitGroup{}
	wg.Add(1)
	boxes.flight[id] = wg
	boxes.Unlock()

	m := map[string]box{}
	if fields, err := forms.ListFields(context.Background(), rev.PDF()); err == nil {
		for _, f := range fields {
			if f.Type == "text" {
				m[f.Name] = box{w: f.Rect[2] - f.Rect[0], h: f.Rect[3] - f.Rect[1], size: f.FontSize, multiline: f.Multiline, comb: f.Comb}
			}
		}
	}
	boxes.Lock()
	boxes.byRev[id] = m
	delete(boxes.flight, id)
	boxes.Unlock()
	wg.Done()
	return m
}

// textForms are the forms whose text the household types (descriptions,
// names and addresses), read ahead in the background the first time a year
// is figured, so a long text rarely waits for its form to be read.
var textForms = []string{"f8949", "f1040sb", "f8283", "f2441", "f8863", "f1040sc", "f1040s1a", "f8995", "f8995a"}

func warmBoxes(year int) {
	boxes.Lock()
	if boxes.warmed == nil {
		boxes.warmed = map[int]bool{}
	}
	done := boxes.warmed[year]
	boxes.warmed[year] = true
	boxes.Unlock()
	if done {
		return
	}
	go func() {
		for _, id := range textForms {
			if rev, err := forms.Lookup(year, id); err == nil {
				loadBoxes(rev)
			}
		}
	}()
}

// hasLetter reports text with a letter in it (names and descriptions, not
// numbers, dates or identification numbers).
func hasLetter(s string) bool {
	for _, r := range s {
		if unicode.IsLetter(r) {
			return true
		}
	}
	return false
}

// textWidth is the width of Windows-1252 text in the filler's font, in points.
func textWidth(b []byte, size float64) float64 {
	w := charWidths()
	units := 0
	for _, ch := range b {
		units += w[ch]
	}
	return float64(units) * size / 1000
}

// charWidths are the widths of the 256 Windows-1252 codes in the filler's
// font, in glyph units (the filler asks pdfcpu for each the same way).
var charWidths = sync.OnceValue(func() *[256]int {
	var w [256]int
	for ch := range w {
		cw, err := font.CharWidth(context.Background(), fillFont, rune(ch))
		if err != nil {
			cw = 556 // average Helvetica width, as the filler uses
		}
		w[ch] = cw
	}
	return &w
})

// cp1252 are the characters Windows-1252 (the forms' WinAnsiEncoding) has
// from 0x80 to 0x9F.
var cp1252 = map[rune]byte{
	'€': 0x80, '‚': 0x82, 'ƒ': 0x83, '„': 0x84, '…': 0x85, '†': 0x86, '‡': 0x87, 'ˆ': 0x88, '‰': 0x89,
	'Š': 0x8A, '‹': 0x8B, 'Œ': 0x8C, 'Ž': 0x8E, '‘': 0x91, '’': 0x92, '“': 0x93, '”': 0x94, '•': 0x95,
	'–': 0x96, '—': 0x97, '˜': 0x98, '™': 0x99, 'š': 0x9A, '›': 0x9B, 'œ': 0x9C, 'ž': 0x9E, 'Ÿ': 0x9F,
}

// winAnsi encodes s as the filler does (internal/forms toWinAnsi), except
// that a character outside Windows-1252 becomes one "?" (the filler prints
// an accented letter's plain letter, of about the same width). lossy
// reports such a character. Line feeds stay; tabs, returns and no-break
// spaces are spaces; soft hyphens are left out.
func winAnsi(s string) ([]byte, bool) {
	out := make([]byte, 0, len(s))
	lossy := false
	for _, r := range s {
		switch {
		case r == '\n':
			out = append(out, '\n')
		case r == '\t' || r == '\r' || r == 0xA0:
			out = append(out, ' ')
		case r == 0xAD:
			// a soft hyphen prints nothing
		case r >= 0x20 && r <= 0x7E, r >= 0xA0 && r <= 0xFF:
			out = append(out, byte(r))
		default:
			if b, ok := cp1252[r]; ok {
				out = append(out, b)
				continue
			}
			lossy = true
			out = append(out, '?')
		}
	}
	return out, lossy
}

// accentOnly reports text whose characters outside Windows-1252 are all
// accented letters (or accent marks): the filler prints their plain letter.
func accentOnly(s string) bool {
	for _, r := range s {
		if _, lossy := winAnsi(string(r)); !lossy {
			continue
		}
		switch {
		case unicode.Is(unicode.Mn, r):
		case r >= 0x100 && r <= 0x17F, r >= 0x1EA0 && r <= 0x1EF9:
		case strings.ContainsRune("ĲĳƠơƯưǍǎǏǐǑǒǓǔȘșȚț", r):
		default:
			return false
		}
	}
	return true
}

// x01Names tests the names and the address the Print and file step prints.
func x01Names(c *Context) {
	people := []struct {
		id     string
		person *model.Person
	}{{model.PersonTaxpayer, &c.Data.People.Taxpayer}}
	if c.Joint() && c.Data.People.Spouse != nil {
		people = append(people, struct {
			id     string
			person *model.Person
		}{model.PersonSpouse, c.Data.People.Spouse})
	}
	for i := range c.Data.People.Dependents {
		d := &c.Data.People.Dependents[i]
		if c.ClaimedDependent(d.ID) != nil {
			people = append(people, struct {
				id     string
				person *model.Person
			}{d.ID, &d.Person})
		}
	}
	for _, p := range people {
		for _, n := range []struct{ field, value string }{
			{"firstName", p.person.FirstName}, {"middleInitial", p.person.MiddleInitial}, {"lastName", p.person.LastName}, {"suffix", p.person.Suffix},
		} {
			if _, lossy := winAnsi(n.value); !lossy {
				continue
			}
			c.Add(engine.Finding{
				ID: ID("X01", "people", p.id, n.field), Code: "X01", Kind: Check,
				Title:   charsWords(n.value),
				Buttons: []engine.FindingButton{Open("Change it", PersonTarget(p.id, n.field)), okButton()},
			})
		}
	}
	a := c.Data.Sections.Profile.Address
	for _, n := range []struct{ field, value string }{
		{"street", a.Street}, {"apt", a.Apt}, {"city", a.City}, {"province", a.Province}, {"country", a.Country},
	} {
		if _, lossy := winAnsi(n.value); !lossy {
			continue
		}
		c.Add(engine.Finding{
			ID: ID("X01", "address", n.field), Code: "X01", Kind: Check,
			Title:   charsWords(n.value),
			Buttons: []engine.FindingButton{Open("Change it", TopicTarget(workpaper.TopicPeople, "profile.address."+n.field)), okButton()},
		})
	}
}

// charsWords says what the forms do with a value's characters.
func charsWords(v string) string {
	if accentOnly(v) {
		return fmt.Sprintf("An accent in '%s' was dropped; IRS forms take plain letters.", v)
	}
	return fmt.Sprintf("Some characters in '%s' can't be printed on IRS forms and show as '?'.", v)
}

func okButton() engine.FindingButton {
	return Decide(ButtonOK, "OK", Checked, "OK as printed on the forms.")
}

// x01TooLong: text cut to fit its box; shortened is what prints when the
// box takes a number of characters ("" when the end is cut off by the box's
// width).
func x01TooLong(c *Context, f *calc.Form, key, v, shortened string) {
	what, target, id := c.textSource(f, key, v)
	title := fmt.Sprintf("%s is too long for its box on %s, so its end is cut off.", what, c.formTab(f))
	if shortened != "" {
		title = fmt.Sprintf("%s was too long and was shortened to '%s'.", what, shortened)
	}
	c.Add(engine.Finding{
		ID: ID("X01", id...), Code: "X01", Kind: Check, Title: title,
		Buttons: []engine.FindingButton{Open("Change it", target), okButton()},
	})
}

// x01Chars: characters the forms can't print.
func x01Chars(c *Context, f *calc.Form, key, v string) {
	_, target, id := c.textSource(f, key, v)
	id = append(id, "chars")
	c.Add(engine.Finding{
		ID: ID("X01", id...), Code: "X01", Kind: Check, Title: charsWords(v),
		Buttons: []engine.FindingButton{Open("Change it", target), okButton()},
	})
}

// formTab names a form instance as the Return step's tab does ("Form
// 8949", "Schedule B").
func (c *Context) formTab(f *calc.Form) string {
	for _, v := range c.Result.Forms {
		if v.ID == f.ID && v.Copy == f.Copy && v.Owner == f.Owner {
			if v.Tab != "" {
				return v.Tab
			}
			return v.Title
		}
	}
	return f.ID
}

// textSource finds where a printed text value was typed: the words that
// name it, the place "Change it" goes to, and the stable id parts of its
// finding (the source when found, else the form line).
func (c *Context) textSource(f *calc.Form, key, v string) (what string, target *engine.Target, id []string) {
	ref := lineRef(f, key)
	what, target, id = "A value", LineTarget(ref), []string{strings.ReplaceAll(ref, "@", "-")}
	switch f.ID {
	case "f8949":
		what = "A sale's description"
		for _, s := range c.Input.Sales {
			if s.Description != v {
				continue
			}
			if doc, field, ok := splitDocSrc(s.Proceeds.Src); ok && strings.HasSuffix(field, ".proceeds") {
				field = strings.TrimSuffix(field, ".proceeds") + ".description"
				return what, DocTarget(doc, field), []string{"doc", strconv.FormatInt(doc, 10), field}
			}
		}
	case "f1040sb":
		what = "A payer's name"
		for _, d := range c.Docs() {
			if d.Issuer == v {
				return what, DocTarget(d.ID, "issuerName"), []string{"doc", strconv.FormatInt(d.ID, 10), "issuerName"}
			}
		}
	case "f8283":
		what = "A gift's description"
		if strings.HasSuffix(key, "a") {
			what = "A charity's name"
		}
		for i, g := range c.Data.Sections.Charity.Gifts {
			for field, val := range map[string]string{"organization": g.Organization, "description": g.Description, "organizationAddress": g.OrganizationAddress} {
				if val == v {
					fp := fmt.Sprintf("charity.gifts.%d.%s", i, field)
					return what, TopicTarget(workpaper.TopicCharity, fp), []string{"section", fp}
				}
			}
		}
	case "f2441":
		what = "A care provider's name or address"
		for i, p := range c.Data.Sections.Childcare.Providers {
			for field, val := range map[string]string{"name": p.Name, "address": p.Address} {
				if val == v {
					fp := fmt.Sprintf("childcare.providers.%d.%s", i, field)
					return what, TopicTarget(workpaper.TopicChildCare, fp), []string{"section", fp}
				}
			}
		}
	case "f8863":
		what = "A school's name or address"
		for i, s := range c.Data.Sections.Education.Students {
			for j, sc := range s.Institutions {
				for field, val := range map[string]string{"name": sc.Name, "address": sc.Address} {
					if val == v {
						fp := fmt.Sprintf("education.students.%d.institutions.%d.%s", i, j, field)
						return what, TopicTarget(workpaper.TopicEducation, fp), []string{"section", fp}
					}
				}
			}
		}
	default:
		for _, d := range c.Docs() {
			if d.Issuer == v {
				return "A payer's name", DocTarget(d.ID, "issuerName"), []string{"doc", strconv.FormatInt(d.ID, 10), "issuerName"}
			}
		}
	}
	return what, target, id
}

// splitDocSrc reads a document box source key "doc:12:b.sales.0.proceeds".
func splitDocSrc(src string) (int64, string, bool) {
	rest, ok := strings.CutPrefix(src, "doc:")
	if !ok {
		return 0, "", false
	}
	n, field, ok := strings.Cut(rest, ":")
	if !ok {
		return 0, "", false
	}
	id, err := strconv.ParseInt(n, 10, 64)
	return id, field, err == nil
}

// ---------------------------------------------------------------------------
// X02 (note): the final IRS forms of the year aren't in this version: a
// form of the return is an IRS draft, or the IRS hasn't posted it at all.

func x02Drafts(c *Context) {
	for _, f := range c.Result.Forms {
		if f.Draft || f.Missing != "" {
			c.Add(engine.Finding{
				ID: ID("X02", "drafts"), Code: "X02", Kind: Note,
				Title: fmt.Sprintf("Final %d IRS forms aren't out yet.", c.Year),
				Why:   "Drafts can be saved now.",
			})
			return
		}
	}
}

// ---------------------------------------------------------------------------
// X03 (note): a form has no room for everything, so a continuation statement
// goes after the forms. The Print and file step makes the statements for
// more than four dependents, alimony paid to more than one person, Schedule B
// payers beyond its rows, and Form 2441's care providers and qualifying
// persons beyond its three rows. The calculator says which forms combined
// rows (its notes); for a statement the Print and file step doesn't make,
// the finding says to write it.

func x03Statements(c *Context) {
	add := func(id, title, why string) {
		c.Add(engine.Finding{ID: ID("X03", id), Code: "X03", Kind: Note, Title: title, Why: why})
	}
	if len(c.Input.Dependents) > 4 {
		add("dependents", "A statement listing the other dependents is added after the forms.", "")
	}
	alimony := 0
	for _, a := range c.Input.Adjustments.AlimonyPaid {
		if a.Amount.Cents > 0 {
			alimony++
		}
	}
	if alimony > 1 && c.Attached("f1040s1") {
		add("alimony", "A statement listing the other alimony recipients is added after the forms.", "")
	}
	seen := map[string]bool{}
	notes := append([]calc.Note(nil), c.Calc.Notes...)
	sort.SliceStable(notes, func(i, j int) bool { return notes[i].Form+notes[i].Line < notes[j].Form+notes[j].Line })
	for _, n := range notes {
		if !strings.Contains(n.Message, "attached statement") || !c.Attached(n.Form) {
			continue
		}
		key := n.Form + "." + n.Line
		if seen[key] {
			continue
		}
		seen[key] = true
		switch {
		case n.Form == "f1040sb":
			add("payers."+n.Line, "A statement listing the other payers is added after the forms.", "")
		case n.Form == "f2441" && n.Line == "1":
			add("careProviders", "A statement listing the other care providers is added after the forms.", "")
		case n.Form == "f2441" && n.Line == "2":
			add("carePersons", "A statement listing the other qualifying persons is added after the forms.", "")
		default:
			tab := n.Form
			if f := c.Form(n.Form); f != nil {
				tab = c.formTab(f)
			}
			// the calculator's words, with any short form spelled out
			add(key, fmt.Sprintf("%s needs an attached statement that SerieX doesn't make in this version.", tab),
				Plain(strings.TrimSpace(n.Message), c.names()...)+" Write it and put it after the forms.")
		}
	}
}

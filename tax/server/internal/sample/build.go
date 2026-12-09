package sample

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"sort"

	"seriextax/internal/model"
	"seriextax/internal/store"
)

// builder fills one household through the API.
type builder struct {
	c   *Client
	hid string
	// docs holds the ids of the documents saved so far, by the sample's own
	// key ("harold-w2", "meridian"...).
	docs map[string]int64
}

// Step is a part of the sample added by a later track. It runs after the
// people, the years, the sections and the documents are saved.
type Step struct {
	Name string
	Run  func(ctx context.Context, b *Builder) error
}

// Builder is what a Step gets: the household being built and the requests it
// may send.
type Builder struct{ b *builder }

// Household is the id of the household being built.
func (b *Builder) Household() string { return b.b.hid }

// Document returns the id of a document of the sample by its key, 0 when the
// sample has no such document.
func (b *Builder) Document(key string) int64 { return b.b.docs[key] }

// Do sends a request to the API (see Client.Do).
func (b *Builder) Do(ctx context.Context, method, path string, in, out any) error {
	return b.b.c.Do(ctx, method, path, in, out)
}

// YearPath is the API path of a tax year route: YearPath(2026, "/scenarios")
// is "/api/h/<hid>/y/2026/scenarios".
func (b *Builder) YearPath(year int, rest string) string { return b.b.yearPath(year, rest) }

// PutSection saves a whole section of a year (year 0: a household-level
// section) over what it held. To change one field, read the section with
// Do, change it, and save it back.
func (b *Builder) PutSection(ctx context.Context, year int, name string, body any) error {
	return b.b.putSection(ctx, year, name, body)
}

var steps []Step

// AddStep adds a step to every sample household built from now on. Call it
// from an init function of the file that holds the step; steps run in the
// order they were added (the files' name order).
func AddStep(s Step) { steps = append(steps, s) }

func (b *builder) householdPath(rest string) string {
	return "/api/households/" + url.PathEscape(b.hid) + rest
}

func (b *builder) hPath(rest string) string { return "/api/h/" + url.PathEscape(b.hid) + rest }

func (b *builder) yearPath(year int, rest string) string {
	return b.hPath(fmt.Sprintf("/y/%d%s", year, rest))
}

// create makes a new, empty household with the 2026 return year.
func create(ctx context.Context, c *Client) (*builder, error) {
	var s store.Summary
	err := c.Do(ctx, http.MethodPost, "/api/households",
		map[string]any{"name": Name, "year": Year, "yearKind": store.KindReturn}, &s)
	if err != nil {
		return nil, err
	}
	return &builder{c: c, hid: s.ID, docs: map[string]int64{}}, nil
}

// fill saves the sample's contents into a household whose years are the
// sample's years, each still empty: the people, Last year in 8 numbers and
// the 2026 details, the 2026 documents, then the steps of later tracks.
func (b *builder) fill(ctx context.Context) error {
	if err := b.putSection(ctx, 0, model.SectionPeople, people()); err != nil {
		return err
	}
	for _, s := range sections2026() {
		if err := b.putSection(ctx, Year, s.name, s.body); err != nil {
			return err
		}
	}
	if err := b.haroldW2(ctx); err != nil {
		return err
	}
	for _, d := range documents2026() {
		if _, err := b.addDocument(ctx, d); err != nil {
			return err
		}
	}
	for _, s := range steps {
		if err := s.Run(ctx, &Builder{b: b}); err != nil {
			return fmt.Errorf("%s: %w", s.Name, err)
		}
	}
	return nil
}

// sectionPath is the API path of a section (year 0: a household-level section).
func (b *builder) sectionPath(year int, name string) string {
	if year == 0 {
		return b.hPath("/sections/" + name)
	}
	return b.yearPath(year, "/sections/"+name)
}

// putSection saves a section over whatever it held: it reads the rev the
// section was last saved with (0 when never saved) and sends it back.
func (b *builder) putSection(ctx context.Context, year int, name string, body any) error {
	var s store.Section
	if err := b.c.Do(ctx, http.MethodGet, b.sectionPath(year, name), nil, &s); err != nil {
		return err
	}
	return b.c.Do(ctx, http.MethodPut, b.sectionPath(year, name), map[string]any{"rev": s.Rev, "data": body}, nil)
}

func (b *builder) addDocument(ctx context.Context, d document) (store.Document, error) {
	var out store.Document
	err := b.c.Do(ctx, http.MethodPost, b.yearPath(Year, "/documents"),
		map[string]any{"kind": d.kind, "label": d.label, "owner": d.owner, "data": d.body}, &out)
	if err == nil {
		b.docs[d.key] = out.ID
	}
	return out, err
}

// payStubAnswer is the part of the pay stub estimate (POST /paystub-estimate)
// the sample uses: the W-2 to save.
type payStubAnswer struct {
	Body json.RawMessage `json:"body"`
}

// haroldW2 saves Harold's W-2 the way a person does in the Documents step:
// the employer boxes first, then "Estimate this W-2 from a pay stub" (D3) and
// "Use this estimate", which saves the projected W-2 over it. The projection
// follows the payroll method, which rounds each paycheck left to the cent, so
// it comes to box 1 $151,999.98, box 2 $24,300.02 and code D $10,000.02; the
// estimate is kept in whole dollars, as the W-2 of final-ux 3.4 shows it
// (box 1 $152,000.00, box 2 $24,300.00, code D $10,000.00). Every line of the
// return is the same either way.
func (b *builder) haroldW2(ctx context.Context) error {
	doc, err := b.addDocument(ctx, document{key: haroldW2, kind: model.KindW2, label: "W-2 Brightline Logistics",
		owner: model.PersonTaxpayer, body: haroldEmployer()})
	if err != nil {
		return err
	}
	var est payStubAnswer
	err = b.c.Do(ctx, http.MethodPost, b.yearPath(Year, "/paystub-estimate"), map[string]any{
		"person": model.PersonTaxpayer, "document": doc.ID, "stub": haroldStub(), "retirementPlan": "401k",
	}, &est)
	if err != nil {
		return err
	}
	var w2 model.FormW2
	if len(est.Body) == 0 || json.Unmarshal(est.Body, &w2) != nil || w2.Status != model.StatusEstimate || w2.PayStub == nil {
		return fmt.Errorf("the pay stub estimate of Harold's W-2 came back without an estimated W-2")
	}
	for _, c := range []*model.Cents{&w2.Wages, &w2.FederalWithheld, &w2.SocialSecurityWages, &w2.SocialSecurityTax,
		&w2.MedicareWages, &w2.MedicareTax, &w2.DependentCare} {
		*c = wholeDollars(*c)
	}
	for i := range w2.Codes {
		w2.Codes[i].Amount = wholeDollars(w2.Codes[i].Amount)
	}
	return b.c.Do(ctx, http.MethodPut, b.yearPath(Year, fmt.Sprintf("/documents/%d", doc.ID)),
		map[string]any{"rev": doc.Rev, "label": doc.Label, "owner": doc.Owner, "data": w2}, nil)
}

// wholeDollars rounds an amount that is not negative to whole dollars, half
// a dollar up.
func wholeDollars(c model.Cents) model.Cents { return (c + 50) / 100 * 100 }

// sampleYears are the years of the sample with their kinds.
var sampleYears = []store.Year{{Year: LastYear, Kind: store.KindPrior}, {Year: Year, Kind: store.KindReturn}}

// resetYears leaves the household with exactly the sample's years, each
// empty, whatever it held before (the person may have added or removed years,
// or an earlier start over may have stopped halfway). A household always
// keeps one year, so one year stays while the others are removed and made
// again, then that one is made again too.
func (b *builder) resetYears(ctx context.Context) error {
	var have []store.Year
	if err := b.c.Do(ctx, http.MethodGet, b.hPath("/years"), nil, &have); err != nil {
		return err
	}
	if len(have) == 0 {
		return fmt.Errorf("the household has no tax year")
	}
	sort.Slice(have, func(i, j int) bool { return have[i].Year < have[j].Year })
	keep := have[len(have)-1].Year
	for _, y := range have[:len(have)-1] {
		if err := b.deleteYear(ctx, y.Year); err != nil {
			return err
		}
	}
	for _, y := range sampleYears {
		if y.Year != keep {
			if err := b.addYear(ctx, y); err != nil {
				return err
			}
		}
	}
	if err := b.deleteYear(ctx, keep); err != nil {
		return err
	}
	for _, y := range sampleYears {
		if y.Year == keep {
			return b.addYear(ctx, y)
		}
	}
	return nil
}

func (b *builder) deleteYear(ctx context.Context, year int) error {
	return b.c.Do(ctx, http.MethodDelete, b.hPath(fmt.Sprintf("/years/%d", year)), nil, nil)
}

func (b *builder) addYear(ctx context.Context, y store.Year) error {
	return b.c.Do(ctx, http.MethodPost, b.hPath("/years"), map[string]any{"year": y.Year, "kind": y.Kind}, nil)
}

// summary reads the household's summary (HouseholdSummary).
func (b *builder) summary(ctx context.Context) (store.Summary, error) {
	var s store.Summary
	err := b.c.Do(ctx, http.MethodGet, b.householdPath(""), nil, &s)
	return s, err
}

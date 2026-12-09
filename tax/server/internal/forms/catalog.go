package forms

import (
	"embed"
	"errors"
	"fmt"
	"io/fs"
	"path"
	"slices"
	"sort"
	"strings"
	"sync"
)

//go:embed irs/*/*.pdf irs/*/*.tsv
var irsFS embed.FS

// FormInfo describes a form SerieX Tax knows, whatever the tax year.
type FormInfo struct {
	ID    string `json:"id"`    // IRS file stem, e.g. "f1040sd"
	Title string `json:"title"` // e.g. "Schedule D (Form 1040)"
	Name  string `json:"name"`  // e.g. "Capital Gains and Losses"
	// Sequence is the "Attachment Sequence No." printed on the form; empty for Form 1040 itself and
	// for forms that are not attached to the return.
	Sequence string `json:"sequence,omitempty"`
	// Attached is false for forms filed or kept apart from the return (1040-V, 1040-ES, 4868).
	Attached bool `json:"attached"`
}

// knownForms lists every form in the order of a return: Form 1040 first, then by attachment
// sequence number, then the forms that are not attached.
var knownForms = []FormInfo{
	{"f1040", "Form 1040", "U.S. Individual Income Tax Return", "", true},
	{"f1040s1", "Schedule 1 (Form 1040)", "Additional Income and Adjustments to Income", "01", true},
	{"f1040s1a", "Schedule 1-A (Form 1040)", "Additional Deductions", "1A", true},
	{"f1040s2", "Schedule 2 (Form 1040)", "Additional Taxes", "02", true},
	{"f1040s3", "Schedule 3 (Form 1040)", "Additional Credits and Payments", "03", true},
	{"f2210", "Form 2210", "Underpayment of Estimated Tax by Individuals, Estates, and Trusts", "06", true},
	{"f1040sa", "Schedule A (Form 1040)", "Itemized Deductions", "07", true},
	{"f1040sb", "Schedule B (Form 1040)", "Interest and Ordinary Dividends", "08", true},
	{"f1040sc", "Schedule C (Form 1040)", "Profit or Loss From Business", "09", true},
	{"f1040sd", "Schedule D (Form 1040)", "Capital Gains and Losses", "12", true},
	{"f8949", "Form 8949", "Sales and Other Dispositions of Capital Assets", "12A", true},
	{"f1040sse", "Schedule SE (Form 1040)", "Self-Employment Tax", "17", true},
	{"f2441", "Form 2441", "Child and Dependent Care Expenses", "21", true},
	{"f5329", "Form 5329", "Additional Taxes on Qualified Plans (Including IRAs) and Other Tax-Favored Accounts", "29", true},
	{"f6251", "Form 6251", "Alternative Minimum Tax—Individuals", "32", true},
	{"f8283", "Form 8283", "Noncash Charitable Contributions", "36", true},
	{"f1040s8", "Schedule 8812 (Form 1040)", "Credits for Qualifying Children and Other Dependents", "47", true},
	{"f8606", "Form 8606", "Nondeductible IRAs", "48", true},
	{"f8863", "Form 8863", "Education Credits (American Opportunity and Lifetime Learning Credits)", "50", true},
	{"f8889", "Form 8889", "Health Savings Accounts (HSAs)", "52", true},
	{"f8880", "Form 8880", "Credit for Qualified Retirement Savings Contributions", "54", true},
	{"f8995", "Form 8995", "Qualified Business Income Deduction Simplified Computation", "55", true},
	{"f8995a", "Form 8995-A", "Qualified Business Income Deduction", "55A", true},
	{"f8959", "Form 8959", "Additional Medicare Tax", "71", true},
	{"f8960", "Form 8960", "Net Investment Income Tax—Individuals, Estates, and Trusts", "72", true},
	{"f1040v", "Form 1040-V", "Payment Voucher", "", false},
	{"f1040es", "Form 1040-ES", "Estimated Tax for Individuals", "", false},
	{"f4868", "Form 4868", "Application for Automatic Extension of Time To File U.S. Individual Income Tax Return", "", false},
}

// formOrder maps a form id to its position in knownForms.
var formOrder = func() map[string]int {
	m := make(map[string]int, len(knownForms))
	for i, f := range knownForms {
		m[f.ID] = i
	}
	return m
}()

// Known returns every form SerieX Tax knows, in the order of a return.
func Known() []FormInfo { return slices.Clone(knownForms) }

// Info returns what SerieX Tax knows about a form id.
func Info(form string) (FormInfo, bool) {
	i, ok := formOrder[form]
	if !ok {
		return FormInfo{}, false
	}
	return knownForms[i], true
}

// ErrUnknownForm is returned for a form id SerieX Tax does not know.
var ErrUnknownForm = errors.New("unknown form")

// MissingError says that a tax year has no version of a form, final or draft.
type MissingError struct {
	Form  string
	Title string
	Year  int
	// NoForms is true when no IRS form at all is available for the year (a planning year).
	NoForms bool
}

func (e *MissingError) Error() string {
	if e.NoForms && e.Year < firstFormYear {
		return fmt.Sprintf("%s for %d is not available: SerieX Tax doesn't cover the %d tax year", e.Title, e.Year, e.Year)
	}
	if e.NoForms {
		return fmt.Sprintf("%s for %d is not available: the IRS has released no forms for %d yet, so %d can only be planned", e.Title, e.Year, e.Year, e.Year)
	}
	return fmt.Sprintf("%s for %d is not available yet: the IRS has not released it, not even as a draft", e.Title, e.Year)
}

// firstFormYear is the earliest tax year SerieX Tax has forms for: a year with no forms before it is
// not covered, a year after it is still to come (a planning year).
const firstFormYear = 2025

// catalog holds every embedded revision.
type catalog struct {
	revisions []*Revision
	byForm    map[string][]*Revision
	years     map[int]bool // tax years with at least one form
}

var (
	catOnce sync.Once
	cat     *catalog
	catErr  error
)

func loadedCatalog() (*catalog, error) {
	catOnce.Do(func() {
		cat, catErr = loadCatalog(irsFS)
		if catErr != nil {
			catErr = fmt.Errorf("embedded IRS forms: %w", catErr)
		}
	})
	return cat, catErr
}

// loadCatalog reads every field map and its blank form.
func loadCatalog(fsys fs.FS) (*catalog, error) {
	maps, err := fs.Glob(fsys, "irs/*/*.tsv")
	if err != nil {
		return nil, err
	}
	if len(maps) == 0 {
		return nil, errors.New("no field maps")
	}
	var revs []*Revision
	var problems []string
	for _, p := range maps {
		r, err := loadRevision(fsys, p)
		if err != nil {
			problems = append(problems, fmt.Sprintf("%s: %v", p, err))
			continue
		}
		revs = append(revs, r)
	}
	if len(problems) > 0 {
		return nil, errors.New(strings.Join(problems, "; "))
	}
	return newCatalog(revs)
}

func loadRevision(fsys fs.FS, mapPath string) (*Revision, error) {
	data, err := fs.ReadFile(fsys, mapPath)
	if err != nil {
		return nil, err
	}
	r, err := ParseMap(data)
	if err != nil {
		return nil, err
	}
	dir, file := path.Split(mapPath)
	if want := strings.TrimSuffix(file, ".tsv"); r.Form != want {
		return nil, fmt.Errorf("@form is %q but the file is named %s", r.Form, file)
	}
	if want := path.Base(dir); r.Revision != want {
		return nil, fmt.Errorf("@revision is %q but the folder is %s", r.Revision, want)
	}
	if u := r.Unreviewed(); len(u) > 0 {
		return nil, fmt.Errorf("%d keys are not reviewed yet (first %q)", len(u), u[0])
	}
	if r.pdf, err = fs.ReadFile(fsys, strings.TrimSuffix(mapPath, ".tsv")+".pdf"); err != nil {
		return nil, fmt.Errorf("blank form: %w", err)
	}
	return r, nil
}

func newCatalog(revs []*Revision) (*catalog, error) {
	c := &catalog{byForm: map[string][]*Revision{}, years: map[int]bool{}}
	seen := map[string]bool{}
	for _, r := range revs {
		if _, ok := formOrder[r.Form]; !ok {
			return nil, fmt.Errorf("%s: %w", r.ID(), ErrUnknownForm)
		}
		if seen[r.ID()] {
			return nil, fmt.Errorf("%s appears twice", r.ID())
		}
		seen[r.ID()] = true
		c.byForm[r.Form] = append(c.byForm[r.Form], r)
		for _, y := range r.Years {
			c.years[y] = true
		}
	}
	c.revisions = slices.Clone(revs)
	sort.SliceStable(c.revisions, func(i, j int) bool {
		a, b := c.revisions[i], c.revisions[j]
		if a.Form != b.Form {
			return formOrder[a.Form] < formOrder[b.Form]
		}
		return a.Revision < b.Revision
	})
	return c, nil
}

// lookup picks the revision of a form for a tax year: a final revision made for that year, or
// one still current for it (Form 8283 Rev. December 2025 serves 2026 too); else an IRS draft for
// that year. Another year's form is never used.
func (c *catalog) lookup(year int, form string) (*Revision, error) {
	info, ok := Info(form)
	if !ok {
		return nil, fmt.Errorf("%w %q", ErrUnknownForm, form)
	}
	var best *Revision
	better := func(r *Revision) bool {
		if best == nil {
			return true
		}
		if r.Draft() != best.Draft() {
			return !r.Draft()
		}
		if r.TaxYear != best.TaxYear {
			return r.TaxYear > best.TaxYear
		}
		return r.Revision > best.Revision
	}
	for _, r := range c.byForm[form] {
		if slices.Contains(r.Years, year) && better(r) {
			best = r
		}
	}
	if best == nil {
		return nil, &MissingError{Form: form, Title: info.Title, Year: year, NoForms: !c.years[year]}
	}
	return best, nil
}

// Lookup returns the revision of a form that a tax year uses. The error is a *MissingError when
// the year has no version of the form, and wraps ErrUnknownForm for an unknown form id.
func Lookup(year int, form string) (*Revision, error) {
	c, err := loadedCatalog()
	if err != nil {
		return nil, err
	}
	return c.lookup(year, form)
}

// Entry tells which revision of a form a tax year uses, or why it has none.
type Entry struct {
	FormInfo
	Revision string `json:"revision,omitempty"`
	Status   string `json:"status,omitempty"`  // "final" or "draft"; empty when missing
	Missing  string `json:"missing,omitempty"` // plain-English reason when the year has no version
}

// ForYear lists every known form for a tax year, in the order of a return.
func ForYear(year int) ([]Entry, error) {
	c, err := loadedCatalog()
	if err != nil {
		return nil, err
	}
	out := make([]Entry, 0, len(knownForms))
	for _, info := range knownForms {
		e := Entry{FormInfo: info}
		r, err := c.lookup(year, info.ID)
		if err != nil {
			e.Missing = err.Error()
		} else {
			e.Revision, e.Status = r.Revision, r.Status
		}
		out = append(out, e)
	}
	return out, nil
}

// Revisions returns every embedded revision, in the order of a return.
func Revisions() ([]*Revision, error) {
	c, err := loadedCatalog()
	if err != nil {
		return nil, err
	}
	return slices.Clone(c.revisions), nil
}

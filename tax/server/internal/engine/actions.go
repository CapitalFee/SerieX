package engine

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"

	"seriextax/internal/apperr"
	"seriextax/internal/calc"
	"seriextax/internal/forms"
	"seriextax/internal/model"
	"seriextax/internal/store"
	"seriextax/internal/taxdata"
	"seriextax/internal/withholding"
	"seriextax/internal/workpaper"
)

// YearBox is the small view of a year for the frame and Home: the result box,
// the status and the counts, without the forms.
type YearBox struct {
	Household string        `json:"household"`
	Year      int           `json:"year"`
	Kind      string        `json:"kind"`
	Plan      *PlanBand     `json:"plan,omitempty"`
	Key       string        `json:"key"`
	Computed  string        `json:"computed"`
	Today     string        `json:"today"`
	Filed     string        `json:"filed,omitempty"`
	Tables    TablesLine    `json:"tables"`
	ResultBox ResultBox     `json:"resultBox"`
	Status    Status        `json:"status"`
	Totals    Totals        `json:"totals"`
	Counts    FindingCounts `json:"counts"`
	Pending   []string      `json:"pending"`
}

// Box returns the small view of a result.
func (r *YearResult) Box() YearBox {
	return YearBox{Household: r.Household, Year: r.Year, Kind: r.Kind, Plan: r.Plan, Key: r.Key, Computed: r.Computed, Today: r.Today,
		Filed: r.Filed, Tables: r.Tables, ResultBox: r.ResultBox, Status: r.Status, Totals: r.Totals, Counts: r.Counts, Pending: r.Pending}
}

// ---------------------------------------------------------------------------
// D3 Estimate this W-2 from a pay stub (final-ux 3.4)

// PayStubRequest is the pay stub dialog: the person's most recent pay stub.
type PayStubRequest struct {
	Person         string        `json:"person"`             // "taxpayer" or "spouse"
	Document       int64         `json:"document,omitempty"` // the W-2 being estimated, when it exists (its employer boxes are kept)
	Stub           model.PayStub `json:"stub"`               // the model's pay stub (cents)
	RetirementPlan string        `json:"retirementPlan"`     // "401k" (default), "403b" or "457b"
	Floor          int64         `json:"floor"`              // take-home floor per paycheck in cents; 0: the household's (default $1,000)
}

// PayStubEstimate is the projected W-2 and what the paychecks can carry.
type PayStubEstimate struct {
	Year           int        `json:"year"`
	PaychecksSoFar int        `json:"paychecksSoFar"`
	PaychecksLeft  int        `json:"paychecksLeft"`
	PayDatesLeft   []string   `json:"payDatesLeft"`
	LeftWords      string     `json:"leftWords"` // "Paychecks left in 2026: 4 (Nov 6 to Dec 18)"
	W2             W2Estimate `json:"w2"`
	W2Words        string     `json:"w2Words"` // "Projected W-2: box 1 ≈ 152,000 · box 2 ≈ 24,300 · box 3 ≈ 162,000 · code D ≈ 10,000"
	// Body is the W-2 to save ("Use this estimate"): status "estimate", the
	// pay stub, the projected boxes, and the employer boxes of the W-2 being
	// estimated.
	Body          model.FormW2 `json:"body"`
	TakeHome      int64        `json:"takeHome"`      // cents per paycheck left (0 when the stub's take-home is unknown)
	CarryPerCheck int64        `json:"carryPerCheck"` // cents more before tax each paycheck can carry
	CarryWords    string       `json:"carryWords"`    // "The paychecks left can carry about $2,828 more before tax each and keep $1,000."
	Floor         int64        `json:"floor"`         // cents
	Estimated     bool         `json:"estimated"`     // the year's withholding tables are estimates (2027)
	Steps         []string     `json:"steps"`
	Notes         []string     `json:"notes"`
}

// W2Estimate holds projected W-2 boxes in cents, with the model's box keys.
type W2Estimate struct {
	Box1  int64          `json:"box1"`
	Box2  int64          `json:"box2"`
	Box3  int64          `json:"box3"`
	Box4  int64          `json:"box4"`
	Box5  int64          `json:"box5"`
	Box6  int64          `json:"box6"`
	Box10 int64          `json:"box10"`
	Box12 []model.W2Code `json:"box12"`
}

// PayStubEstimate projects a pay stub to December 31 with the withholding
// package (Publication 15-T percentage method, calibrated to the stub).
func (e *Engine) PayStubEstimate(ctx context.Context, h *store.Household, year int, req PayStubRequest) (*PayStubEstimate, error) {
	if req.Person != model.PersonTaxpayer && req.Person != model.PersonSpouse {
		return nil, apperr.Validation("person", "Say whose pay stub it is: you or your spouse.")
	}
	if !strings.HasPrefix(req.Stub.PayDate, fmt.Sprint(year)) {
		return nil, apperr.Validation("stub.payDate", "The pay date must be in %d.", year)
	}
	data, err := e.load(ctx, h, year, e.today())
	if err != nil {
		return nil, err
	}
	status := data.Sections.Profile.FilingStatus
	floor := req.Floor
	if floor <= 0 {
		floor = int64(data.Sections.Planning.TakeHomeFloor)
	}
	if floor <= 0 {
		floor = withholding.DefaultFloor
	}
	var base *model.FormW2
	if req.Document > 0 {
		for _, d := range data.Documents {
			if d.ID != req.Document {
				continue
			}
			w, ok := d.Data.(*model.FormW2)
			if !ok {
				return nil, apperr.Validation("document", "This document is not a W-2.")
			}
			base = w
		}
		if base == nil {
			return nil, apperr.NotFound("This W-2 is not in %d (it may have been deleted).", year)
		}
	}
	est, err := workpaper.EstimateFromPayStub(year, req.Stub, req.RetirementPlan, status, e.today().Format("2006-01-02"), base)
	if err != nil {
		return nil, fieldError("stub", err)
	}
	p := est.Projection
	// the W-2 "Use this estimate" saves: no null lists
	body := *withLists(est.W2).(*model.FormW2)
	out := &PayStubEstimate{Body: body, Year: p.Year, PaychecksSoFar: p.PaychecksSoFar, PaychecksLeft: p.PaychecksLeft,
		PayDatesLeft: append([]string{}, p.PayDatesLeft...), Floor: floor, Estimated: p.Tables.Status == "estimate",
		Steps: []string{}, Notes: append([]string{}, p.Notes...)}
	for _, st := range p.Steps {
		out.Steps = append(out.Steps, st.Text)
	}
	w := p.W2
	out.W2 = W2Estimate{Box1: w.Box1, Box2: w.Box2, Box3: w.Box3, Box4: w.Box4, Box5: w.Box5, Box6: w.Box6, Box10: w.Box10, Box12: []model.W2Code{}}
	for _, b := range w.Box12 {
		out.W2.Box12 = append(out.W2.Box12, model.W2Code{Code: b.Code, Amount: model.Cents(b.Amount)})
	}
	out.LeftWords = fmt.Sprintf("Paychecks left in %d: %d", year, p.PaychecksLeft)
	if n := len(p.PayDatesLeft); n > 0 {
		out.LeftWords += fmt.Sprintf(" (%s to %s)", shortDate(p.PayDatesLeft[0]), shortDate(p.PayDatesLeft[n-1]))
	}
	parts := []string{"box 1 ≈ " + num(roundDollars(w.Box1)), "box 2 ≈ " + num(roundDollars(w.Box2)), "box 3 ≈ " + num(roundDollars(w.Box3))}
	for _, b := range w.Box12 {
		parts = append(parts, "code "+b.Code+" ≈ "+num(roundDollars(b.Amount)))
	}
	out.W2Words = "Projected W-2: " + strings.Join(parts, " · ")
	if p.TakeHomeKnown && len(p.Paychecks) > 0 {
		out.TakeHome = p.Paychecks[0].TakeHome
		if c, err := p.CanCarry(withholding.KindRetirement, floor, nil); err == nil {
			out.CarryPerCheck = c.PerPaycheck
			out.CarryWords = fmt.Sprintf("The paychecks left can carry about %s more before tax each and keep %s.",
				money(roundDollars(c.PerPaycheck)), money(roundDollars(floor)))
		}
	}
	return out, nil
}

// shortDate writes "Nov 6" from YYYY-MM-DD.
func shortDate(s string) string {
	t := parseDate(s)
	if t.IsZero() {
		return s
	}
	return t.Format("Jan 2")
}

// fieldError turns a package's input error (with ValidationField) into a 400
// answer under a field prefix.
func fieldError(prefix string, err error) error {
	var vf interface{ ValidationField() string }
	if asValidation(err, &vf) {
		f := vf.ValidationField()
		if f != "" && prefix != "" {
			f = prefix + "." + f
		} else if f == "" {
			f = prefix
		}
		return apperr.Validation(f, "%s", err.Error())
	}
	return err
}

// ---------------------------------------------------------------------------
// S5 Tax tables and sources (final-ux 3.9)

// TaxTables is every amount the calculator uses for a year, with its source.
type TaxTables struct {
	Year      int           `json:"year"`
	Header    string        `json:"header"` // "2026 · amounts final (Revenue Procedure 2025-32, ...) · forms: IRS drafts · checked Nov 1, 2026"
	Status    string        `json:"status"` // "final" or "estimate"
	Summary   string        `json:"summary"`
	Checked   string        `json:"checked"`
	Forms     string        `json:"forms"`
	Entries   []TableEntry  `json:"entries"`
	Sources   []TableSource `json:"sources"`
	Paychecks []TableEntry  `json:"paychecks"` // the paycheck math's amounts (withholding tables)
}

// TableEntry is one amount with its source.
type TableEntry struct {
	Path   string          `json:"path"`  // "standard.basic"
	Label  string          `json:"label"` // plain words
	Value  json.RawMessage `json:"value"`
	Status string          `json:"status"` // "final", "draft", "derived" or "estimate"
	Source string          `json:"source"` // URL plus page or section
	Title  string          `json:"title"`  // title of the source document
	Note   string          `json:"note,omitempty"`
}

// TableSource is one document the amounts cite.
type TableSource struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	URL   string `json:"url"`
}

// Tables returns the tax tables and sources of a year.
func Tables(year int) (*TaxTables, error) {
	td, err := taxdata.For(year)
	if err != nil {
		return nil, apperr.NotFound("SerieX Tax has no tax amounts for %d.", year)
	}
	line := tablesLine(year)
	t := &TaxTables{Year: year, Status: line.Status, Summary: td.Summary, Checked: line.Checked, Forms: line.Forms,
		Entries: []TableEntry{}, Sources: []TableSource{}, Paychecks: []TableEntry{}}
	// final-ux 3.9: "2026 · amounts final (Revenue Procedure 2025-32, Notice
	// 2025-67, Revenue Procedure 2025-19) · forms: IRS drafts · checked ..."
	t.Header = fmt.Sprintf("%d · amounts final (%s) · %s · checked %s", year, strings.Join(yearProcedures[year], ", "), line.Forms, dateWords(checkedDate()))
	if year > 2026 {
		t.Header = fmt.Sprintf("%d · The IRS hasn't published most %d amounts (checked %s). SerieX uses estimates made from the 2026 amounts, marked est. everywhere.",
			year, year, dateWords(checkedDate()))
		if pub := yearProcedures[year]; len(pub) > 0 {
			t.Header += " Already published: " + strings.Join(pub, ", ") + "."
		}
	}
	cited := map[string]bool{}
	// the calculator's own payment amounts (Form 8889, 2210 and 1040-ES)
	// sit next to the year's tax data
	entries := append(td.Entries(), calc.PaymentsEntries(year)...)
	for _, en := range entries {
		t.Entries = append(t.Entries, TableEntry{Path: en.Path, Label: pathWords(en.Path), Value: en.Value, Status: string(en.Status),
			Source: en.Source, Title: en.Title, Note: en.Note})
		cited[en.Title] = true
	}
	srcs := taxdata.Sources()
	ids := make([]string, 0, len(srcs))
	for id := range srcs {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	listed := map[string]bool{}
	for _, id := range ids {
		s := srcs[id]
		if cited[s.Title] {
			t.Sources = append(t.Sources, TableSource{ID: id, Title: s.Title, URL: s.URL})
			listed[s.Title] = true
		}
	}
	// sources the payment amounts cite that the tax data doesn't list
	for _, en := range entries {
		if listed[en.Title] || en.Title == "" {
			continue
		}
		listed[en.Title] = true
		url, _, _ := strings.Cut(en.Source, ",")
		if !strings.HasPrefix(url, "https://") {
			url = ""
		}
		t.Sources = append(t.Sources, TableSource{ID: sourceID(en.Title), Title: en.Title, URL: strings.TrimSpace(url)})
	}
	if cites, err := withholding.Cites(year); err == nil {
		for _, c := range cites {
			t.Paychecks = append(t.Paychecks, TableEntry{Path: "paychecks", Label: c.What, Value: mustJSON(c.Value), Status: string(c.Status),
				Source: strings.TrimSuffix(c.Source.URL+", "+c.Source.At, ", "), Title: c.Source.Title, Note: c.Note})
		}
	}
	return t, nil
}

// yearProcedures are the IRS publications that set a year's amounts, as the
// tables header names them (final-ux 3.9). For a planning year they are the
// amounts the IRS has already published.
var yearProcedures = map[int][]string{
	2025: {"Revenue Procedure 2024-40, changed by Public Law 119-21", "Notice 2024-80", "Revenue Procedure 2024-25"},
	2026: {"Revenue Procedure 2025-32", "Notice 2025-67", "Revenue Procedure 2025-19"},
	2027: {"HSA limits (Revenue Procedure 2026-24)"},
}

// sourceID makes an id from a source title: "Revenue Procedure 2025-19" ->
// "revenue-procedure-2025-19".
func sourceID(title string) string {
	var b strings.Builder
	dash := false
	for _, r := range strings.ToLower(title) {
		if r >= 'a' && r <= 'z' || r >= '0' && r <= '9' {
			b.WriteRune(r)
			dash = false
		} else if !dash && b.Len() > 0 {
			b.WriteByte('-')
			dash = true
		}
	}
	return strings.TrimSuffix(b.String(), "-")
}

func mustJSON(v any) json.RawMessage {
	b, err := json.Marshal(v)
	if err != nil {
		return json.RawMessage("null")
	}
	return b
}

// pathWords turns a tax data path into plain words: "standard.basic.mfj" ->
// "Standard: basic, married filing jointly".
func pathWords(path string) string {
	words := map[string]string{
		"ordinary": "Tax brackets", "brackets": "rate schedules", "taxTableCutoff": "Tax Table used below",
		"standard": "Standard deduction", "basic": "basic amount", "additional": "extra amount for 65 or older or blind",
		"capitalGains": "Capital gain rates", "kiddie": "Children's investment income", "schedule1A": "Schedule 1-A",
		"itemized": "Itemized deductions", "adjustments": "Adjustments to income", "childCredit": "Child tax credit",
		"socialSecurity": "Social Security benefits", "payroll": "Payroll taxes", "foreignTax": "Foreign tax credit",
		"earlyDistribution": "Early distribution tax",
		"hsa":               "Health savings accounts", "limits": "contribution limits", "additionalTaxOnDistributions": "extra tax on payouts not used for medical costs",
		"testingPeriodTax": "extra tax when coverage ends in the testing period", "estimatedTax": "Estimated tax", "safeHarbor": "safe amount to pay",
		"penaltyRatePeriods": "penalty interest rates by period", "dueDates": "due dates",
		"single": "single", "mfj": "married filing jointly", "mfs": "married filing separately", "hoh": "head of household", "qss": "qualifying surviving spouse",
	}
	parts := strings.Split(path, ".")
	out := make([]string, 0, len(parts))
	for i, p := range parts {
		w, ok := words[p]
		if !ok {
			w = splitCamel(p)
		}
		if i == 0 && len(w) > 0 {
			w = strings.ToUpper(w[:1]) + w[1:]
		}
		out = append(out, w)
	}
	if len(out) == 1 {
		return out[0]
	}
	return out[0] + ": " + strings.Join(out[1:], ", ")
}

// splitCamel writes "zeroRateMax" as "zero rate max".
func splitCamel(s string) string {
	var b strings.Builder
	for i, r := range s {
		if r >= 'A' && r <= 'Z' {
			if i > 0 {
				b.WriteByte(' ')
			}
			b.WriteRune(r + ('a' - 'A'))
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
}

// ---------------------------------------------------------------------------
// "Show all lines" (final-ux 3.6): every printed line of a form for a year,
// including the lines the return leaves empty.

// FormLines are a form's printed lines in paper order.
type FormLines struct {
	Year     int        `json:"year"`
	Form     string     `json:"form"`
	Title    string     `json:"title"`
	Revision string     `json:"revision"` // "2026dft"; for a planning year, the revision whose layout it uses
	Draft    bool       `json:"draft"`
	Missing  string     `json:"missing,omitempty"`
	Lines    []LineStub `json:"lines"`
}

// LineStub is one printed line or box of a form.
type LineStub struct {
	Key     string `json:"key"`
	Number  string `json:"number"`
	Printed string `json:"printed"`
	Kind    string `json:"kind"` // "money", "text", "check", ...
}

// AllFormLines returns the printed lines of a form for a tax year (2027
// planning uses the 2026 layout).
func AllFormLines(year int, form string) (*FormLines, error) {
	info, ok := forms.Info(form)
	if !ok {
		return nil, apperr.NotFound("SerieX Tax doesn't know the form %q.", form)
	}
	rev, missing := revisionFor(year, form)
	if rev == nil {
		return nil, apperr.NotFound("%s", missing)
	}
	out := &FormLines{Year: year, Form: form, Title: info.Title, Revision: rev.Revision, Draft: rev.Draft(), Missing: missing, Lines: []LineStub{}}
	for _, f := range rev.Fields {
		if f.Ignored() || f.Unreviewed() || f.KeepEmpty || f.Placeholder {
			continue
		}
		out.Lines = append(out.Lines, LineStub{Key: f.Key, Number: lineNumber(f.Key), Printed: f.Label, Kind: f.Kind})
	}
	return out, nil
}

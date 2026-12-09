package engine

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"

	"seriextax/internal/apperr"
	"seriextax/internal/model"
	"seriextax/internal/store"
)

// Preparer mode (final-ux 2.5, 3.6, 9.2): "Type over this amount…" in
// Explain with a reason (a hatched corner on the line, finding X04 to check
// it), the Review tabs "Typed over" and "Notes", and a sign-off before a
// final copy. The shapes are fixed here; the parts are built in this order
// (CONTRACT-2 section 10):
//   - the model keeps them in the year's review section: review.overrides
//     (line ref -> {dollars, reason, at}), review.notes (line ref, document
//     "doc:<id>" or "general" -> {text, at}) and review.signOff ({name, note,
//     at});
//   - the calculator uses a typed-over amount instead of the figured one, so
//     the lines that use it follow (calc.Input.Overrides, kept by the core's
//     put), and reports the figured amount;
//   - the engine (this file and internal/api/engine_preparer.go) fills
//     Line.TypedOver, YearResult.TypedOver and YearResult.LineNotes, and its
//     routes save them. Model.SupportsTypeOver lists the audited lines;
//     other amounts must be changed at their source.

// TypedOver marks a line whose amount was typed over (the hatched corner).
type TypedOver struct {
	Figured int64  `json:"figured"` // what SerieX figured, whole dollars
	Reason  string `json:"reason"`  // the preparer's reason (required)
	At      string `json:"at"`      // RFC 3339 time it was typed
}

// TypedOverRow is one row of the "Typed over" tab.
type TypedOverRow struct {
	Line    string `json:"line"`    // "f1040:1a"
	Number  string `json:"number"`  // "1a"
	Label   string `json:"label"`   // plain words
	Value   int64  `json:"value"`   // the typed amount
	Figured int64  `json:"figured"` // what SerieX figured
	Reason  string `json:"reason"`
	At      string `json:"at"`
	Finding string `json:"finding,omitempty"` // its X04 finding id
}

// LineNote is one row of the "Notes" tab: a preparer's note on a line, a
// document or the return.
type LineNote struct {
	Ref  string `json:"ref"` // "f1040:1a", "doc:12" or "general"
	Text string `json:"text"`
	At   string `json:"at"`
}

// OverrideRequest is PUT /overrides/{ref}: type over a line.
type OverrideRequest struct {
	Value  int64  `json:"value"`  // whole dollars
	Reason string `json:"reason"` // required: why the figured amount is wrong
}

// NoteRequest is PUT /notes/{ref}.
type NoteRequest struct {
	Text string `json:"text"`
}

// SignOffRequest is POST /sign-off: the preparer signs off the return
// before a final copy (final-ux 9.2 check 11); documents and details lock.
type SignOffRequest struct {
	Name string `json:"name"`
	Note string `json:"note"`
}

// SignOff is the sign-off as saved ("Signed off by <name>").
type SignOff struct {
	Name  string `json:"name"`
	Note  string `json:"note"`
	At    string `json:"at"`
	Words string `json:"words"` // "Signed off by Dana Lee on Mar 3, 2027"
}

// preparerRows fills the "Typed over" and "Notes" tabs from the saved review.
func (a *assembler) preparerRows() ([]TypedOverRow, []LineNote) {
	rows, notes := []TypedOverRow{}, []LineNote{}
	review := a.run.Data.Sections.Review
	if len(review.Overrides) > 0 {
		input := CloneInput(a.run.Input)
		input.Overrides = nil
		figured, err := a.run.e.Compute(input)
		for ref, override := range review.Overrides {
			line := a.lines[ref]
			if line == nil || err != nil {
				continue
			}
			value := int64(0)
			if form := figured.Form("f1040"); form != nil {
				value = form.Lines[line.Key]
			}
			line.TypedOver = &TypedOver{Figured: value, Reason: override.Reason, At: override.At}
			rows = append(rows, TypedOverRow{Line: ref, Number: line.Number, Label: line.Label, Value: line.Value, Figured: value, Reason: override.Reason, At: override.At})
		}
	}
	for ref, note := range review.Notes {
		notes = append(notes, LineNote{Ref: ref, Text: note.Text, At: note.At})
	}
	sort.Slice(rows, func(i, j int) bool { return naturalLess(rows[i].Line, rows[j].Line) })
	sort.Slice(notes, func(i, j int) bool { return naturalLess(notes[i].Ref, notes[j].Ref) })
	return rows, notes
}

func preparerReview(ctx context.Context, h *store.Household, year int) (store.Section, model.Review, error) {
	section, err := h.Section(ctx, year, model.SectionReview)
	var review model.Review
	if err != nil {
		return section, review, err
	}
	if len(section.Data) > 0 && string(section.Data) != "null" {
		err = json.Unmarshal(section.Data, &review)
	}
	return section, review, err
}

func savePreparerReview(ctx context.Context, h *store.Household, year int, section store.Section, review model.Review) error {
	data, err := json.Marshal(review)
	if err != nil {
		return err
	}
	_, err = h.PutSection(ctx, year, model.SectionReview, section.Rev, data)
	return err
}

func editablePreparer(ctx context.Context, h *store.Household, year int, review model.Review) error {
	y, err := h.Year(ctx, year)
	if err != nil {
		return err
	}
	if y.Kind != store.KindReturn && y.Kind != store.KindPlanning {
		return apperr.Conflict("Open a return or planning year to make this change.")
	}
	section, err := h.Section(ctx, year, model.SectionPrint)
	if err != nil {
		return err
	}
	var print model.Print
	if len(section.Data) > 0 && string(section.Data) != "null" {
		if err = json.Unmarshal(section.Data, &print); err != nil {
			return err
		}
	}
	if print.Filed != nil && print.Filed.Date != "" {
		return apperr.Conflict("Reopen the filed year in Print and file before changing its return.")
	}
	if review.SignOff != nil {
		return apperr.Conflict("This return is signed off. Unlock it for changes before editing documents, Details or typed-over amounts.")
	}
	return nil
}

// TypeOver saves an explicit replacement and recomputes every dependent line.
func (e *Engine) TypeOver(ctx context.Context, h *store.Household, year int, ref string, req OverrideRequest) (*YearResult, error) {
	if !model.SupportsTypeOver(year, ref) {
		return nil, apperr.Validation("ref", "This line cannot be typed over safely. Change its document or Details entry instead.")
	}
	req.Reason = strings.TrimSpace(req.Reason)
	if req.Reason == "" || utf8.RuneCountInString(req.Reason) > 1000 {
		return nil, apperr.Validation("reason", "Enter a reason of 1 to 1,000 characters for typing over this amount.")
	}
	section, review, err := preparerReview(ctx, h, year)
	if err != nil {
		return nil, err
	}
	if err = editablePreparer(ctx, h, year, review); err != nil {
		return nil, err
	}
	if review.Overrides == nil {
		review.Overrides = map[string]model.ReturnOverride{}
	}
	review.PreparerMode = true
	if req.Value > 1_000_000_000_000 || req.Value < -1_000_000_000_000 {
		return nil, apperr.Validation("value", "The typed amount is too large.")
	}
	review.Overrides[ref] = model.ReturnOverride{Dollars: int(req.Value), Reason: req.Reason, At: e.Now().Format("2006-01-02T15:04:05Z07:00")}
	data, _ := json.Marshal(review)
	if err = (model.Validator{}).Section(year, model.SectionReview, data); err != nil {
		return nil, err
	}
	// Prove the proposed replacement can be figured before saving it.
	run, err := e.Prepare(ctx, h, year, nil)
	if err != nil {
		return nil, err
	}
	input := CloneInput(run.Input)
	if input.Overrides == nil {
		input.Overrides = map[string]int64{}
	}
	input.Overrides[ref] = req.Value
	if _, err = e.Compute(input); err != nil {
		return nil, err
	}
	if err = savePreparerReview(ctx, h, year, section, review); err != nil {
		return nil, err
	}
	return e.Year(ctx, h, year, nil)
}

func (e *Engine) UndoTypeOver(ctx context.Context, h *store.Household, year int, ref string) (*YearResult, error) {
	section, review, err := preparerReview(ctx, h, year)
	if err != nil {
		return nil, err
	}
	if err = editablePreparer(ctx, h, year, review); err != nil {
		return nil, err
	}
	delete(review.Overrides, ref)
	if err = savePreparerReview(ctx, h, year, section, review); err != nil {
		return nil, err
	}
	return e.Year(ctx, h, year, nil)
}

func (e *Engine) checkNoteRef(ctx context.Context, h *store.Household, year int, ref string) error {
	if ref == "general" {
		return nil
	}
	if strings.HasPrefix(ref, "doc:") {
		id, err := strconv.ParseInt(strings.TrimPrefix(ref, "doc:"), 10, 64)
		if err != nil || id <= 0 {
			return apperr.Validation("ref", "Choose an existing document for this note.")
		}
		_, err = h.Document(ctx, year, id)
		return err
	}
	result, err := e.Year(ctx, h, year, nil)
	if err != nil {
		return err
	}
	for _, form := range append(append([]FormView{}, result.Forms...), result.Unused...) {
		for _, line := range form.Lines {
			if line.Ref == ref {
				return nil
			}
		}
	}
	return apperr.Validation("ref", "Choose an existing return line, document or general note.")
}

func (e *Engine) SaveNote(ctx context.Context, h *store.Household, year int, ref string, req NoteRequest) (*LineNote, error) {
	req.Text = strings.TrimSpace(req.Text)
	if req.Text == "" || utf8.RuneCountInString(req.Text) > 4000 {
		return nil, apperr.Validation("text", "Enter a note of 1 to 4,000 characters.")
	}
	if err := e.checkNoteRef(ctx, h, year, ref); err != nil {
		return nil, err
	}
	section, review, err := preparerReview(ctx, h, year)
	if err != nil {
		return nil, err
	}
	if review.Notes == nil {
		review.Notes = map[string]model.PreparerNote{}
	}
	note := model.PreparerNote{Text: req.Text, At: e.Now().Format("2006-01-02T15:04:05Z07:00")}
	review.Notes[ref] = note
	if err = savePreparerReview(ctx, h, year, section, review); err != nil {
		return nil, err
	}
	return &LineNote{Ref: ref, Text: note.Text, At: note.At}, nil
}

func (e *Engine) DeleteNote(ctx context.Context, h *store.Household, year int, ref string) error {
	section, review, err := preparerReview(ctx, h, year)
	if err != nil {
		return err
	}
	delete(review.Notes, ref)
	return savePreparerReview(ctx, h, year, section, review)
}

func (e *Engine) SignOffReturn(ctx context.Context, h *store.Household, year int, req SignOffRequest) (*SignOff, error) {
	req.Name = strings.TrimSpace(req.Name)
	req.Note = strings.TrimSpace(req.Note)
	if req.Name == "" || utf8.RuneCountInString(req.Name) > 120 {
		return nil, apperr.Validation("name", "Enter the name of the person signing off (at most 120 characters).")
	}
	if utf8.RuneCountInString(req.Note) > 4000 {
		return nil, apperr.Validation("note", "Keep the sign-off note to 4,000 characters.")
	}
	section, review, err := preparerReview(ctx, h, year)
	if err != nil {
		return nil, err
	}
	if err = editablePreparer(ctx, h, year, review); err != nil {
		return nil, err
	}
	if _, err = e.Year(ctx, h, year, nil); err != nil {
		return nil, err
	}
	now := e.Now()
	review.PreparerMode = true
	review.SignOff = &model.PreparerSignOff{Name: req.Name, Note: req.Note, At: now.Format("2006-01-02T15:04:05Z07:00")}
	if err = savePreparerReview(ctx, h, year, section, review); err != nil {
		return nil, err
	}
	return &SignOff{Name: req.Name, Note: req.Note, At: review.SignOff.At, Words: fmt.Sprintf("Signed off by %s on %s", req.Name, now.Format("Jan 2, 2006"))}, nil
}

func (e *Engine) UndoSignOff(ctx context.Context, h *store.Household, year int) error {
	section, review, err := preparerReview(ctx, h, year)
	if err != nil {
		return err
	}
	review.SignOff = nil
	return savePreparerReview(ctx, h, year, section, review)
}

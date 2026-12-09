package findings

import (
	"context"
	"encoding/json"
	"strings"
	"time"
	"unicode/utf8"

	"seriextax/internal/apperr"
	"seriextax/internal/engine"
	"seriextax/internal/model"
	"seriextax/internal/store"
)

// Decisions ("Checked" with a note, "Not for us") are kept in the year's
// review section, review.findings[<finding id>] = {status, note, at}
// (model.FindingMark), so they stay with the finding as long as its id does.

// MaxNote is the longest note a decision keeps (the review section's limit).
const MaxNote = 200

// SaveDecision checks a decision against the finding it is for (found by id
// in res, the year's result of your return) and saves it. A "checked"
// decision needs a short note. It answers the saved decision.
func SaveDecision(ctx context.Context, h *store.Household, year int, res *engine.YearResult, id, status, note string, at time.Time) (engine.Decision, error) {
	if !ValidID(id) {
		return engine.Decision{}, apperr.Validation("id", "%q is not a finding id.", id)
	}
	var f *engine.Finding
	for i := range res.Findings {
		if res.Findings[i].ID == id {
			f = &res.Findings[i]
			break
		}
	}
	if f == nil {
		return engine.Decision{}, apperr.NotFound("This finding isn't on the %d return any more. Reload the findings.", year)
	}
	switch status {
	case Checked, Dismissed:
	default:
		return engine.Decision{}, apperr.Validation("status", "Choose \"checked\" or \"dismissed\" (not for us).")
	}
	if !Allowed(f.Kind, status) {
		return engine.Decision{}, apperr.Validation("status", "%s", notAllowed(f.Kind, status))
	}
	note = strings.TrimSpace(note)
	if err := checkNote(note); err != nil {
		return engine.Decision{}, err
	}
	if status == Checked && note == "" {
		return engine.Decision{}, apperr.Validation("note", "Write a short note on why this is right.")
	}
	m := model.FindingMark{Status: status, Note: note, At: at.UTC().Format(time.RFC3339)}
	if err := saveMark(ctx, h, year, id, &m); err != nil {
		return engine.Decision{}, err
	}
	return engine.Decision{Status: m.Status, Note: m.Note, At: m.At}, nil
}

// UndoDecision removes the decision saved for a finding id. Undoing a
// finding that has no decision does nothing.
func UndoDecision(ctx context.Context, h *store.Household, year int, id string) error {
	if !ValidID(id) {
		return apperr.Validation("id", "%q is not a finding id.", id)
	}
	return saveMark(ctx, h, year, id, nil)
}

// notAllowed says why a decision can't be saved for a kind of finding.
func notAllowed(kind, status string) string {
	switch kind {
	case Fix:
		return "A finding to fix can't be marked: fix it, and it goes away."
	case Waiting:
		return "This finding waits for a paper form: enter it, or mark it not coming, and it goes away."
	case NotCovered:
		return "This version doesn't cover it, so the return isn't complete; it can't be marked."
	case Check:
		return "A finding to check can be marked as checked, not set aside."
	case Save:
		return "A way to save can be set aside as not for us, not marked as checked."
	}
	return "This finding can't be marked."
}

func checkNote(note string) error {
	if !utf8.ValidString(note) {
		return apperr.Validation("note", "The note contains characters that are not text.")
	}
	if n := utf8.RuneCountInString(note); n > MaxNote {
		return apperr.Validation("note", "The note is too long (%d characters at most).", MaxNote)
	}
	for _, r := range note {
		if r != '\t' && (r < 0x20 || r == 0x7f) {
			return apperr.Validation("note", "The note must be one line of text.")
		}
	}
	return nil
}

// saveMark sets (m not nil) or removes (m nil) a finding's mark in the
// review section, keeping everything else of the section as it is. Another
// window may save the section at the same time: the save is tried again on
// the newer copy.
func saveMark(ctx context.Context, h *store.Household, year int, id string, m *model.FindingMark) error {
	for attempt := 0; ; attempt++ {
		sec, err := h.Section(ctx, year, model.SectionReview)
		if err != nil {
			return err
		}
		body := map[string]json.RawMessage{}
		if len(sec.Data) > 0 && string(sec.Data) != "null" {
			if err := json.Unmarshal(sec.Data, &body); err != nil {
				return apperr.Conflict("The saved review of %d could not be read. Restore a backup, or ask for help.", year)
			}
		}
		marks := map[string]json.RawMessage{}
		if raw, ok := body["findings"]; ok && len(raw) > 0 && string(raw) != "null" {
			if err := json.Unmarshal(raw, &marks); err != nil {
				return apperr.Conflict("The saved review of %d could not be read. Restore a backup, or ask for help.", year)
			}
		}
		if m == nil {
			if _, ok := marks[id]; !ok {
				return nil
			}
			delete(marks, id)
		} else {
			b, err := json.Marshal(m)
			if err != nil {
				return err
			}
			marks[id] = b
		}
		raw, err := json.Marshal(marks)
		if err != nil {
			return err
		}
		body["findings"] = raw
		data, err := json.Marshal(body)
		if err != nil {
			return err
		}
		_, err = h.PutSection(ctx, year, model.SectionReview, sec.Rev, data)
		if err == nil {
			return nil
		}
		if ae := apperr.As(err); ae != nil && ae.Code == apperr.CodeConflict && ae.Field == "rev" && attempt < 4 {
			continue
		}
		return err
	}
}

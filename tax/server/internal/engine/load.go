package engine

import (
	"context"
	"encoding/json"
	"time"

	"seriextax/internal/apperr"
	"seriextax/internal/model"
	"seriextax/internal/store"
	"seriextax/internal/workpaper"
)

// load reads a tax year, the household's people and, when the household
// holds last year as a return, last year too, into the workpaper's input.
func (e *Engine) load(ctx context.Context, h *store.Household, year int, today time.Time) (*workpaper.YearData, error) {
	people, err := h.Section(ctx, 0, model.SectionPeople)
	if err != nil {
		return nil, err
	}
	d, err := decodeYear(ctx, h, year, today, people.Data)
	if err != nil {
		return nil, err
	}
	if py, err := h.Year(ctx, year-1); err == nil && py.Kind == store.KindReturn {
		if d.Prior, err = decodeYear(ctx, h, year-1, today, people.Data); err != nil {
			return nil, err
		}
	} else if err != nil {
		if ae := apperr.As(err); ae == nil || ae.Code != apperr.CodeNotFound {
			return nil, err
		}
	}
	return d, nil
}

// decodeYear reads one year in one read transaction and decodes it.
func decodeYear(ctx context.Context, h *store.Household, year int, today time.Time, people json.RawMessage) (*workpaper.YearData, error) {
	b, err := h.Bundle(ctx, year)
	if err != nil {
		return nil, err
	}
	sections := make(map[string]json.RawMessage, len(b.Sections))
	for name, s := range b.Sections {
		sections[name] = s.Data
	}
	docs := make([]workpaper.RawDocument, 0, len(b.Documents))
	for _, d := range b.Documents {
		docs = append(docs, workpaper.RawDocument{ID: d.ID, Kind: d.Kind, Label: d.Label, Owner: d.Owner, Sort: d.Sort, Data: d.Data})
	}
	yd, err := workpaper.Decode(year, b.Year.Kind, today.Format(time.DateOnly), people, sections, docs)
	if err != nil {
		return nil, apperr.Conflict("The saved %d data could not be read (%s). Open what changed last and save it again, or restore a backup.", year, err.Error())
	}
	return &yd, nil
}

// decodeInto decodes a saved body; an empty (never saved) body leaves dst at
// its zero value.
func decodeInto(data json.RawMessage, dst any, what string) error {
	if len(data) == 0 || string(data) == "null" {
		return nil
	}
	if err := json.Unmarshal(data, dst); err != nil {
		return apperr.Conflict("The saved %s could not be read. Open it and save it again, or restore a backup.", what)
	}
	return nil
}

// newDocument returns an empty body of a document kind (nil when unknown).
func newDocument(kind string) any {
	body, err := workpaper.DecodeDocument(kind, nil)
	if err != nil {
		return nil
	}
	return body
}

package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"reflect"
	"regexp"

	"seriextax/internal/apperr"
	"seriextax/internal/strategytools"
)

// Worksheet IDs originate in the editor, so a retry cannot create a second copy.
var worksheetID = regexp.MustCompile("^[A-Za-z0-9_-]{1,64}$")

type Worksheet struct {
	Generate  bool                  `json:"generate,omitempty"`
	Report    *strategytools.Report `json:"report,omitempty"`
	Origin    string                `json:"origin"`
	ID        string                `json:"id"`
	Name      string                `json:"name"`
	Tool      string                `json:"tool"`
	Rev       int64                 `json:"rev"`
	UpdatedAt string                `json:"updatedAt"`
	Input     strategytools.Input   `json:"input"`
}

func (h *Household) Worksheets(ctx context.Context, year int) ([]Worksheet, error) {
	rows, err := h.db.QueryContext(ctx, "SELECT id,name,tool,origin,rev,updated_at FROM worksheets WHERE year=? ORDER BY updated_at DESC,id", year)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Worksheet{}
	for rows.Next() {
		var w Worksheet
		if err = rows.Scan(&w.ID, &w.Name, &w.Tool, &w.Origin, &w.Rev, &w.UpdatedAt); err != nil {
			return nil, err
		}
		out = append(out, w)
	}
	return out, rows.Err()
}
func (h *Household) Worksheet(ctx context.Context, year int, id string) (Worksheet, error) {
	var w Worksheet
	var data, report []byte
	err := h.db.QueryRowContext(ctx, "SELECT id,name,tool,origin,rev,updated_at,data,report FROM worksheets WHERE year=? AND id=?", year, id).Scan(&w.ID, &w.Name, &w.Tool, &w.Origin, &w.Rev, &w.UpdatedAt, &data, &report)
	if errors.Is(err, sql.ErrNoRows) {
		return w, apperr.NotFound("Worksheet not found in this year.")
	}
	if err != nil {
		return w, err
	}
	if err = json.Unmarshal(data, &w.Input); err != nil {
		return w, err
	}
	if len(report) > 0 {
		err = json.Unmarshal(report, &w.Report)
	}
	return w, err
}

func (h *Household) SaveWorksheet(ctx context.Context, year int, w Worksheet) (Worksheet, error) {
	if !worksheetID.MatchString(w.ID) || w.Rev < 0 {
		return w, apperr.BadRequest("Invalid worksheet identifier or revision.")
	}
	name, err := cleanText("name", "worksheet name", w.Name, 120, true)
	if err != nil {
		return w, err
	}
	w.Name = name
	if len(w.Origin) > 600 {
		return w, apperr.BadRequest("Worksheet source is too long.")
	}
	if err = strategytools.Validate(w.Tool, w.Input, false); err != nil {
		return w, apperr.BadRequest("%s", err)
	}
	if w.Input.Values == nil {
		w.Input.Values = map[string]string{}
	}
	if w.Input.Rows == nil {
		w.Input.Rows = []map[string]string{}
	}
	var snapshot []byte
	w.Report = nil
	if w.Generate {
		doc, e := strategytools.Generate(w.Tool, year, w.Input)
		if e != nil {
			return w, apperr.BadRequest("%s", e)
		}
		w.Report = &doc
		snapshot, err = json.Marshal(doc)
		if err != nil {
			return w, err
		}
	}
	data, err := json.Marshal(w.Input)
	if err != nil {
		return w, err
	}
	err = h.write(ctx, year, func(tx *sql.Tx, now string) error {
		if err := requireYear(ctx, tx, year); err != nil {
			return err
		}
		var rev int64
		var tool string
		e := tx.QueryRowContext(ctx, "SELECT rev,tool FROM worksheets WHERE year=? AND id=?", year, w.ID).Scan(&rev, &tool)
		if e != nil && !errors.Is(e, sql.ErrNoRows) {
			return e
		}
		if rev != w.Rev {
			return apperr.Stale("This worksheet was changed in another window. Reopen it or save a separate copy.")
		}
		if tool != "" && tool != w.Tool {
			return apperr.BadRequest("A saved worksheet cannot change tool type.")
		}
		w.Rev, e = nextRev(ctx, tx)
		if e != nil {
			return e
		}
		w.UpdatedAt = now
		_, e = tx.ExecContext(ctx, `INSERT INTO worksheets(year,id,name,tool,origin,rev,updated_at,data,report) VALUES (?,?,?,?,?,?,?,?,?) ON CONFLICT(year,id) DO UPDATE SET name=excluded.name,origin=excluded.origin,rev=excluded.rev,updated_at=excluded.updated_at,data=excluded.data,report=excluded.report`, year, w.ID, w.Name, w.Tool, w.Origin, w.Rev, now, string(data), string(snapshot))
		return e
	})
	// A client may have lost the HTTP response after a successful commit. A
	// matching retry returns the saved snapshot without touching the household.
	var conflict *apperr.Error
	if errors.As(err, &conflict) && conflict.Field == "rev" {
		saved, readErr := h.Worksheet(ctx, year, w.ID)
		if readErr == nil && saved.Name == w.Name && saved.Origin == w.Origin && saved.Tool == w.Tool && (saved.Report != nil) == w.Generate && reflect.DeepEqual(saved.Input, w.Input) {
			return saved, nil
		}
	}
	return w, err
}

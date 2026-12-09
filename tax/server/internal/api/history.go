package api

import (
	"bytes"
	"encoding/json"
	"net/http"
	"strconv"

	"seriextax/internal/apperr"
	"seriextax/internal/httpx"
	"seriextax/internal/store"
)

// POST /history/restore restores exactly one deleted history row. Validation
// and the original-id conflict check run before any mutation is committed.
func restoreHistory(c *httpx.Ctx) error {
	var req struct {
		Kind   string          `json:"kind"`
		Record json.RawMessage `json:"record"`
	}
	if err := c.Decode(&req); err != nil {
		return err
	}
	decode := func(value any) error {
		d := json.NewDecoder(bytes.NewReader(req.Record))
		d.DisallowUnknownFields()
		if err := d.Decode(value); err != nil {
			return apperr.Validation("record", "Send the original saved item from the history, including its number and tax year.")
		}
		return nil
	}
	switch req.Kind {
	case "document":
		if err := refuseFiled(c, ""); err != nil {
			return err
		}
		var record store.Document
		if err := decode(&record); err != nil {
			return err
		}
		d, err := c.H.RestoreDocument(c.Context(), c.Year, record)
		if err != nil {
			return err
		}
		return c.JSONStatus(http.StatusCreated, d)
	case "plan":
		var record store.Scenario
		if err := decode(&record); err != nil {
			return err
		}
		plan, err := c.H.RestoreScenario(c.Context(), c.Year, record)
		if err != nil {
			return err
		}
		return c.JSONStatus(http.StatusCreated, plan)
	default:
		return apperr.Validation("kind", "Choose the history item to restore: document or plan.")
	}
}

// An omitted revision keeps ordinary deletion backward compatible. A supplied
// revision is mandatory and positive, and is checked atomically by the store.
func conditionalDeleteRev(c *httpx.Ctx) (*int64, error) {
	values, supplied := c.R.URL.Query()["rev"]
	if !supplied {
		return nil, nil
	}
	if len(values) != 1 {
		return nil, apperr.Validation("rev", "Send one revision for the item you last read.")
	}
	rev, err := strconv.ParseInt(values[0], 10, 64)
	if err != nil || rev <= 0 {
		return nil, apperr.Validation("rev", "Send the positive revision of the item you last read.")
	}
	return &rev, nil
}

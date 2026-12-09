package api

import (
	"seriextax/internal/engine"
	"seriextax/internal/httpx"
)

// Preparer mode: typing over an amount, notes and the sign-off (final-ux
// 2.5, 3.6, 9.2), owned by track B5b engine (CONTRACT-2.md section 10).
// The model keeps review.overrides, review.notes and review.signOff. Only
// audited Form 1040 lines can be typed over; all dependent calculations use
// their effective values. The shapes are in internal/engine/preparer.go.

// PUT /api/h/{hid}/y/{year}/overrides/{ref} OverrideRequest -> YearResult
func (r *engineRoutes) typeOver(c *httpx.Ctx) error {
	var req engine.OverrideRequest
	if err := c.Decode(&req); err != nil {
		return err
	}
	result, err := r.e.TypeOver(c.Context(), c.H, c.Year, c.R.PathValue("ref"), req)
	if err != nil {
		return engineError(err)
	}
	return c.JSON(result)
}

// DELETE /api/h/{hid}/y/{year}/overrides/{ref} -> YearResult
func (r *engineRoutes) undoTypeOver(c *httpx.Ctx) error {
	result, err := r.e.UndoTypeOver(c.Context(), c.H, c.Year, c.R.PathValue("ref"))
	if err != nil {
		return engineError(err)
	}
	return c.JSON(result)
}

// PUT /api/h/{hid}/y/{year}/notes/{ref} NoteRequest -> LineNote
func (r *engineRoutes) saveNote(c *httpx.Ctx) error {
	var req engine.NoteRequest
	if err := c.Decode(&req); err != nil {
		return err
	}
	note, err := r.e.SaveNote(c.Context(), c.H, c.Year, c.R.PathValue("ref"), req)
	if err != nil {
		return engineError(err)
	}
	return c.JSON(note)
}

// DELETE /api/h/{hid}/y/{year}/notes/{ref} -> 204
func (r *engineRoutes) deleteNote(c *httpx.Ctx) error {
	if err := r.e.DeleteNote(c.Context(), c.H, c.Year, c.R.PathValue("ref")); err != nil {
		return engineError(err)
	}
	return c.NoContent()
}

// POST /api/h/{hid}/y/{year}/sign-off SignOffRequest -> SignOff
func (r *engineRoutes) signOff(c *httpx.Ctx) error {
	var req engine.SignOffRequest
	if err := c.Decode(&req); err != nil {
		return err
	}
	sign, err := r.e.SignOffReturn(c.Context(), c.H, c.Year, req)
	if err != nil {
		return engineError(err)
	}
	return c.JSON(sign)
}

func (r *engineRoutes) undoSignOff(c *httpx.Ctx) error {
	if err := r.e.UndoSignOff(c.Context(), c.H, c.Year); err != nil {
		return engineError(err)
	}
	return c.NoContent()
}

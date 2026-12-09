package api

import (
	"seriextax/internal/engine"
	"seriextax/internal/findings"
	"seriextax/internal/httpx"
)

// Findings, owned by track B6 findings (CONTRACT-2.md section 6). The
// findings themselves come inside the YearResult: importing the findings
// package here links it into the server, and this init registers its List
// as the engine's findings hook. The two routes save and undo a decision
// ("Checked" with a note, "Not for us") in the year's review section, by the
// finding's stable id.
func init() { engine.RegisterFindings(findings.List) }

// decisionRequest is the body of PUT /findings/{fid}/decision.
type decisionRequest struct {
	Status string `json:"status"` // "checked" or "dismissed"
	Note   string `json:"note"`   // needed with "checked"; 200 characters at most
}

// PUT /api/h/{hid}/y/{year}/findings/{fid}/decision {status, note} -> Decision
//
// The finding must be on the year's return now (404 otherwise), and its kind
// must allow the decision (400 "status": a finding to fix, one waiting for a
// paper and one not covered can't be decided away; a check can be marked
// checked, a way to save set aside, a note either). "checked" needs a note
// (400 "note").
func (r *engineRoutes) findingDecision(c *httpx.Ctx) error {
	fid := c.R.PathValue("fid")
	var req decisionRequest
	if err := c.Decode(&req); err != nil {
		return err
	}
	res, err := r.e.Year(c.Context(), c.H, c.Year, nil)
	if err != nil {
		return engineError(err)
	}
	d, err := findings.SaveDecision(c.Context(), c.H, c.Year, res, fid, req.Status, req.Note, r.e.Now())
	if err != nil {
		return err
	}
	return c.JSON(d)
}

// DELETE /api/h/{hid}/y/{year}/findings/{fid}/decision -> 204
//
// Undoes a decision; undoing a finding that has none is not an error.
func (r *engineRoutes) undoFindingDecision(c *httpx.Ctx) error {
	if err := findings.UndoDecision(c.Context(), c.H, c.Year, c.R.PathValue("fid")); err != nil {
		return err
	}
	return c.NoContent()
}

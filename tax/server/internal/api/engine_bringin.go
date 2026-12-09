package api

import (
	"net/http"
	"seriextax/internal/engine"
	"seriextax/internal/httpx"
)

// D11 Bring in from SerieX Payroll and SerieX Books, owned by track B11
// bring-in (CONTRACT-2.md section 6). They answer 501 "not built yet" until
// B11 fills them; the shapes are in internal/engine/bringin.go.

// GET /api/h/{hid}/y/{year}/bring-in -> BringInSources
func (r *engineRoutes) bringInSources(c *httpx.Ctx) error {
	res, err := r.e.BringInSources(c.Context(), c.H, c.Year)
	if err != nil {
		return engineError(err)
	}
	return c.JSON(res)
}

// POST /api/h/{hid}/y/{year}/bring-in BringInRequest -> 201 BringInResult
func (r *engineRoutes) bringIn(c *httpx.Ctx) error {
	var req engine.BringInRequest
	if err := c.Decode(&req); err != nil {
		return err
	}
	res, err := r.e.BringIn(c.Context(), c.H, c.Year, req, c.Q("force") == "1")
	if err != nil {
		return engineError(err)
	}
	return c.JSONStatus(http.StatusCreated, res)
}

// POST /api/h/{hid}/y/{year}/bring-in/refresh RefreshRequest -> BringInResult
func (r *engineRoutes) refreshBringIn(c *httpx.Ctx) error {
	var req engine.RefreshRequest
	if err := c.Decode(&req); err != nil {
		return err
	}
	res, err := r.e.RefreshBringIn(c.Context(), c.H, c.Year, req, c.Q("force") == "1")
	if err != nil {
		return engineError(err)
	}
	return c.JSON(res)
}

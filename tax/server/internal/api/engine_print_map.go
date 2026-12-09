package api

import (
	"seriextax/internal/engine"
	"seriextax/internal/httpx"
)

// The print preview's "Show where amounts came from", owned by track B9
// printing (CONTRACT-2.md section 6). The shapes are in internal/engine/printmap.go.

// POST /api/h/{hid}/y/{year}/print/preview/map SaveRequest -> PreviewMap
func (r *engineRoutes) printPreviewMap(c *httpx.Ctx) error {
	var req engine.SaveRequest
	if err := c.Decode(&req); err != nil {
		return err
	}
	p, err := r.printer()
	if err != nil {
		return err
	}
	m, err := p.PreviewMap(c.Context(), c.H, c.Year, req)
	if err != nil {
		return engineError(err)
	}
	c.W.Header().Set("Cache-Control", "no-store")
	return c.JSON(m)
}

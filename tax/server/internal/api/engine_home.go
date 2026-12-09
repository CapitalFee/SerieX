package api

import (
	"seriextax/internal/engine"
	"seriextax/internal/httpx"
	"seriextax/internal/sample"
)

// Home, the to-do steps and the sample marker, owned by track B5b engine
// (CONTRACT-2.md section 6).

// GET /api/h/{hid}/sample -> SampleState: whether the household is the
// sample household (its banner and File > Start the Sample Over). Read only:
// unlike POST /api/households/sample, it never makes the sample.
func (r *engineRoutes) sampleState(c *httpx.Ctx) error {
	is, err := sample.NewRegistry(r.mgr.Dir()).Is(c.H.ID)
	if err != nil {
		return err
	}
	return c.JSON(engine.NewSampleState(is))
}

// GET /api/h/{hid}/home -> Home
func (r *engineRoutes) home(c *httpx.Ctx) error {
	home, err := r.e.Home(c.Context(), c.H)
	if err != nil {
		return engineError(err)
	}
	return c.JSON(home)
}

// PUT /api/h/{hid}/y/{year}/steps/{sid} StepRequest -> Home
func (r *engineRoutes) markStep(c *httpx.Ctx) error {
	var req engine.StepRequest
	if err := c.Decode(&req); err != nil {
		return err
	}
	home, err := r.e.MarkStep(c.Context(), c.H, c.Year, c.R.PathValue("sid"), req.Done)
	if err != nil {
		return engineError(err)
	}
	return c.JSON(home)
}

// DELETE /api/h/{hid}/y/{year}/steps/{sid} -> Home (the step is not done)
func (r *engineRoutes) unmarkStep(c *httpx.Ctx) error {
	home, err := r.e.MarkStep(c.Context(), c.H, c.Year, c.R.PathValue("sid"), false)
	if err != nil {
		return engineError(err)
	}
	return c.JSON(home)
}

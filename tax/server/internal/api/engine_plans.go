package api

import (
	"seriextax/internal/engine"
	"seriextax/internal/httpx"
	"seriextax/internal/strategies"
)

// Strategies and plans, owned by track B7 strategies (CONTRACT-2.md section
// 6). Importing package strategies links its strategy files into the server;
// its init function registers the plan hook (engine.RegisterPlan) that
// applies a plan's moves, so POST /result figures plans with strategies too.

// GET /api/h/{hid}/y/{year}/strategies -> StrategyCatalog
func (r *engineRoutes) strategies(c *httpx.Ctx) error {
	cat, err := strategies.Catalog(c.Context(), r.e, c.H, c.Year)
	if err != nil {
		return engineError(err)
	}
	return c.JSON(cat)
}

// POST /api/h/{hid}/y/{year}/plans/evaluate PlanRequest -> PlanResult
// (a slider sends "card" to limit the slider-stop runs to that card).
func (r *engineRoutes) evaluatePlan(c *httpx.Ctx) error {
	var req engine.PlanRequest
	if err := c.Decode(&req); err != nil {
		return err
	}
	res, err := strategies.Evaluate(c.Context(), r.e, c.H, c.Year, req)
	if err != nil {
		return engineError(err)
	}
	return c.JSON(res)
}

// POST /api/h/{hid}/y/{year}/plans/{sid}/did-it DidItRequest -> DidItResult
// ("Did it? Add to my return": a dated entry in Details).
func (r *engineRoutes) didIt(c *httpx.Ctx) error {
	sid, err := c.ID("sid")
	if err != nil {
		return err
	}
	var req engine.DidItRequest
	if err := c.Decode(&req); err != nil {
		return err
	}
	res, err := strategies.DidIt(c.Context(), r.e, c.H, c.Year, sid, req)
	if err != nil {
		return engineError(err)
	}
	return c.JSON(res)
}

// GET /api/h/{hid}/y/{year}/plans/{sid}/follow-up -> FollowUp (final-ux 8.5)
func (r *engineRoutes) followUp(c *httpx.Ctx) error {
	sid, err := c.ID("sid")
	if err != nil {
		return err
	}
	res, err := strategies.FollowUp(c.Context(), r.e, c.H, c.Year, sid)
	if err != nil {
		return engineError(err)
	}
	return c.JSON(res)
}

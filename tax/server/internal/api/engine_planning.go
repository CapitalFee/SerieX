package api

import (
	"net/http"

	"seriextax/internal/engine"
	"seriextax/internal/httpx"
	"seriextax/internal/planning"
)

// Find the best plan, Compare, Two years and the income charts, owned by
// track B8 planning (CONTRACT-2.md section 6; package planning does the
// work). Paths after /api/h/{hid}/y/{year}:
//
//	POST /optimize             OptimizeRequest -> 202 OptimizeJob: the search starts in the background (one job
//	                           per household and year: a new search replaces the one before); a limit left out takes
//	                           Planning details (take-home floor, gifts planned anyway) or the dialog's default (no cash
//	                           limit, selling at a loss OK, not at a gain); 400 at goal, cash, keepPerPaycheck,
//	                           plannedGifts or leaveAlone.<n> for a value it can't use
//	GET  /optimize/{jid}       OptimizeJob: progress while "running", then the answers ("done", "stopped" after Stop or
//	                           the 5-second budget, "failed"); 404 for a job that isn't kept (replaced, or finished more
//	                           than 30 minutes ago)
//	POST /optimize/{jid}/stop  OptimizeJob: stops the search and keeps the best plans found so far
//	POST /compare              CompareRequest -> CompareResult: your return and up to four saved plans; 400 at plans or
//	                           plans.<n>; 404 for an unknown plan
//	POST /two-years            PlanRequest ({} = your return) -> TwoYearsResult; 409 when the next year has no tax amounts
//	POST /income-sits          PlanRequest ({} = your return) -> IncomeSits
//	POST /next-1000?kind=      PlanRequest ({} = your return) -> NextThousand; kind wages (default), ira, longTermGains
//	                           or deductions, else 400 at kind
//
// A plan with a strategy this version doesn't build yet answers 501
// {"code": "not_built"}.

// POST /api/h/{hid}/y/{year}/optimize OptimizeRequest -> 202 OptimizeJob
func (r *engineRoutes) optimize(c *httpx.Ctx) error {
	body, err := httpx.ReadJSONBody(c.R, 0)
	if err != nil {
		return err
	}
	req, err := planning.ReadRequest(body)
	if err != nil {
		return err
	}
	job, err := planning.JobsFor(r.e).Start(c.Context(), c.H, c.Year, req)
	if err != nil {
		return engineError(err)
	}
	return c.JSONStatus(http.StatusAccepted, job)
}

// GET /api/h/{hid}/y/{year}/optimize/{jid} -> OptimizeJob
func (r *engineRoutes) optimizeJob(c *httpx.Ctx) error {
	job, err := planning.JobsFor(r.e).Job(c.H, c.Year, c.R.PathValue("jid"))
	if err != nil {
		return engineError(err)
	}
	return c.JSON(job)
}

// POST /api/h/{hid}/y/{year}/optimize/{jid}/stop -> OptimizeJob
func (r *engineRoutes) stopOptimize(c *httpx.Ctx) error {
	job, err := planning.JobsFor(r.e).Stop(c.H, c.Year, c.R.PathValue("jid"))
	if err != nil {
		return engineError(err)
	}
	return c.JSON(job)
}

// POST /api/h/{hid}/y/{year}/compare CompareRequest -> CompareResult
func (r *engineRoutes) compare(c *httpx.Ctx) error {
	var req engine.CompareRequest
	if err := c.Decode(&req); err != nil {
		return err
	}
	res, err := planning.Compare(c.Context(), r.e, c.H, c.Year, req)
	if err != nil {
		return engineError(err)
	}
	return c.JSON(res)
}

// POST /api/h/{hid}/y/{year}/two-years PlanRequest -> TwoYearsResult
func (r *engineRoutes) twoYears(c *httpx.Ctx) error {
	var req engine.PlanRequest
	if err := c.Decode(&req); err != nil {
		return err
	}
	res, err := planning.TwoYears(c.Context(), r.e, c.H, c.Year, req)
	if err != nil {
		return engineError(err)
	}
	return c.JSON(res)
}

// POST /api/h/{hid}/y/{year}/income-sits PlanRequest -> IncomeSits
func (r *engineRoutes) incomeSits(c *httpx.Ctx) error {
	var req engine.PlanRequest
	if err := c.Decode(&req); err != nil {
		return err
	}
	res, err := planning.IncomeSits(c.Context(), r.e, c.H, c.Year, req)
	if err != nil {
		return engineError(err)
	}
	return c.JSON(res)
}

// POST /api/h/{hid}/y/{year}/next-1000?kind= PlanRequest -> NextThousand
func (r *engineRoutes) nextThousand(c *httpx.Ctx) error {
	var req engine.PlanRequest
	if err := c.Decode(&req); err != nil {
		return err
	}
	res, err := planning.NextThousand(c.Context(), r.e, c.H, c.Year, c.Q("kind"), req)
	if err != nil {
		return engineError(err)
	}
	return c.JSON(res)
}

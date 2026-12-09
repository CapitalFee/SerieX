package api

import (
	"net/http"

	"seriextax/internal/engine"
	"seriextax/internal/httpx"
)

// Year results and the year actions of the engine track (B5b).

func (r *engineRoutes) result(c *httpx.Ctx) error {
	plan, err := planParam(c)
	if err != nil {
		return err
	}
	res, err := r.e.Year(c.Context(), c.H, c.Year, plan)
	if err != nil {
		return engineError(err)
	}
	return c.JSON(res)
}

func (r *engineRoutes) resultOfPlan(c *httpx.Ctx) error {
	var req engine.PlanRequest
	if err := c.Decode(&req); err != nil {
		return err
	}
	res, err := r.e.Year(c.Context(), c.H, c.Year, &req)
	if err != nil {
		return engineError(err)
	}
	return c.JSON(res)
}

func (r *engineRoutes) resultBox(c *httpx.Ctx) error {
	plan, err := planParam(c)
	if err != nil {
		return err
	}
	res, err := r.e.Year(c.Context(), c.H, c.Year, plan)
	if err != nil {
		return engineError(err)
	}
	return c.JSON(res.Box())
}

// yearBoxes answers one YearBox per tax year of the household (Home's cards).
func (r *engineRoutes) yearBoxes(c *httpx.Ctx) error {
	years, err := c.H.Years(c.Context())
	if err != nil {
		return err
	}
	out := make([]engine.YearBox, 0, len(years))
	for _, y := range years {
		res, err := r.e.Year(c.Context(), c.H, y.Year, nil)
		if err != nil {
			return engineError(err)
		}
		out = append(out, res.Box())
	}
	return c.JSON(out)
}

func (r *engineRoutes) payStubEstimate(c *httpx.Ctx) error {
	var req engine.PayStubRequest
	if err := c.Decode(&req); err != nil {
		return err
	}
	est, err := r.e.PayStubEstimate(c.Context(), c.H, c.Year, req)
	if err != nil {
		return engineError(err)
	}
	return c.JSON(est)
}

func (r *engineRoutes) roughNumbers(c *httpx.Ctx) error {
	rn, err := r.e.RoughNumbers(c.Context(), c.H, c.Year, c.Q("from") == "lastYear")
	if err != nil {
		return engineError(err)
	}
	return c.JSON(rn)
}

func (r *engineRoutes) saveRoughNumbers(c *httpx.Ctx) error {
	var req engine.RoughNumbers
	if err := c.Decode(&req); err != nil {
		return err
	}
	res, err := r.e.SaveRoughNumbers(c.Context(), c.H, c.Year, req)
	if err != nil {
		return engineError(err)
	}
	return c.JSON(res)
}

func (r *engineRoutes) nextYear(c *httpx.Ctx) error {
	var req engine.NextYearRequest
	if err := c.Decode(&req); err != nil {
		return err
	}
	res, err := r.e.StartNextYear(c.Context(), c.H, c.Year, req)
	if err != nil {
		return engineError(err)
	}
	return c.JSONStatus(http.StatusCreated, res)
}

func (r *engineRoutes) formLines(w http.ResponseWriter, req *http.Request) error {
	year, err := httpx.YearParam(req, "year")
	if err != nil {
		return err
	}
	fl, err := engine.AllFormLines(year, req.PathValue("form"))
	if err != nil {
		return err
	}
	return httpx.WriteJSON(w, http.StatusOK, fl)
}

func (r *engineRoutes) taxTables(w http.ResponseWriter, req *http.Request) error {
	year, err := httpx.YearParam(req, "year")
	if err != nil {
		return err
	}
	t, err := engine.Tables(year)
	if err != nil {
		return err
	}
	return httpx.WriteJSON(w, http.StatusOK, t)
}

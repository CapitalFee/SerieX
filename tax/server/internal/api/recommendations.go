package api

import (
	"slices"

	"seriextax/internal/apperr"
	"seriextax/internal/httpx"
	"seriextax/internal/recommendations"
)

func (r *engineRoutes) recommendations(c *httpx.Ctx) error {
	out, err := recommendations.ForYear(c.Context(), r.e, c.H, c.Year)
	if err != nil {
		return err
	}
	return c.JSON(out)
}

func (r *engineRoutes) planningAnswer(c *httpx.Ctx) error {
	var req struct {
		Previous string `json:"previous"`
		Answer   string `json:"answer"`
	}
	if err := c.Decode(&req); err != nil {
		return err
	}
	out, err := recommendations.ForYear(c.Context(), r.e, c.H, c.Year)
	if err != nil {
		return err
	}
	id := c.R.PathValue("question")
	for _, q := range out.Questions {
		if q.ID != id {
			continue
		}
		if req.Answer != "" && !slices.Contains(q.Choices, req.Answer) {
			return apperr.BadRequest("Choose one of the available answers.")
		}
		if err := c.H.SetPlanningAnswer(c.Context(), c.Year, id, req.Previous, req.Answer); err != nil {
			return err
		}
		return r.recommendations(c)
	}
	return apperr.BadRequest("This question does not apply to the current household facts. Refresh to see the current questions.")
}

package api

import (
	"net/http"
	"seriextax/internal/apperr"
	"seriextax/internal/httpx"
	"seriextax/internal/store"
	"seriextax/internal/strategytools"
)

func registerStrategyTools(rt *httpx.Router) {
	rt.Handle("GET", "/api/strategy-tools", func(w http.ResponseWriter, r *http.Request) error {
		return httpx.WriteJSON(w, 200, strategytools.Catalog)
	})
	rt.Y("POST", "/strategy-tools/{tool}/generate", func(c *httpx.Ctx) error {
		var in strategytools.Input
		if err := c.Decode(&in); err != nil {
			return err
		}
		report, err := strategytools.Generate(c.R.PathValue("tool"), c.Year, in)
		if err != nil {
			return apperr.BadRequest("%s", err)
		}
		return c.JSON(report)
	})
	rt.Y("GET", "/worksheets", func(c *httpx.Ctx) error {
		v, err := c.H.Worksheets(c.Context(), c.Year)
		if err != nil {
			return err
		}
		return c.JSON(v)
	})
	rt.Y("GET", "/worksheets/{wid}", func(c *httpx.Ctx) error {
		w, err := c.H.Worksheet(c.Context(), c.Year, c.R.PathValue("wid"))
		if err != nil {
			return err
		}
		return c.JSON(w)
	})
	rt.Y("PUT", "/worksheets/{wid}", func(c *httpx.Ctx) error {
		var w store.Worksheet
		if err := c.Decode(&w); err != nil {
			return err
		}
		w.ID = c.R.PathValue("wid")
		saved, err := c.H.SaveWorksheet(c.Context(), c.Year, w)
		if err != nil {
			return err
		}
		return c.JSON(saved)
	})
}

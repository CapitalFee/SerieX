package api

import (
	"encoding/json"
	"net/http"
	"strings"

	"seriextax/internal/apperr"
	"seriextax/internal/httpx"
	"seriextax/internal/store"
)

// requireRev refuses a save that does not say which rev it is based on.
func requireRev(rev *int64, what string) error {
	if rev == nil {
		return apperr.Validation("rev", "Send the rev of the %s you last read (0 when it was never saved).", what)
	}
	return nil
}

// ---------------------------------------------------------------------------
// Sections (household level on /api/h/{hid}, per year on /api/h/{hid}/y/{year})

func getSection(c *httpx.Ctx) error {
	s, err := c.H.Section(c.Context(), c.Year, c.R.PathValue("name"))
	if err != nil {
		return err
	}
	return c.JSON(s)
}

func putSection(c *httpx.Ctx) error {
	if err := refuseFiled(c, c.R.PathValue("name")); err != nil {
		return err
	}
	var req struct {
		Rev  *int64          `json:"rev"`
		Data json.RawMessage `json:"data"`
	}
	if err := c.Decode(&req); err != nil {
		return err
	}
	if err := requireRev(req.Rev, "section"); err != nil {
		return err
	}
	s, err := c.H.PutSection(c.Context(), c.Year, c.R.PathValue("name"), *req.Rev, req.Data)
	if err != nil {
		return err
	}
	return c.JSON(s)
}

// ---------------------------------------------------------------------------
// Tax years

func listYears(c *httpx.Ctx) error {
	ys, err := c.H.Years(c.Context())
	if err != nil {
		return err
	}
	return c.JSON(ys)
}

func addYear(c *httpx.Ctx) error {
	var req struct {
		Year int    `json:"year"`
		Kind string `json:"kind"`
	}
	if err := c.Decode(&req); err != nil {
		return err
	}
	if err := checkYearKind(req.Year, &req.Kind, "kind"); err != nil {
		return err
	}
	y, err := c.H.AddYear(c.Context(), req.Year, req.Kind)
	if err != nil {
		return err
	}
	return c.JSONStatus(http.StatusCreated, y)
}

func updateYear(c *httpx.Ctx) error {
	year, err := httpx.YearParam(c.R, "y")
	if err != nil {
		return err
	}
	var req struct {
		Kind   *string `json:"kind"`
		Status *string `json:"status"`
	}
	if err := c.Decode(&req); err != nil {
		return err
	}
	if req.Kind != nil {
		if _, err := c.H.Year(c.Context(), year); err != nil {
			return err
		}
		if strings.TrimSpace(*req.Kind) == "" {
			return store.CheckYear(year, "", "kind")
		}
		if err := checkYearKind(year, req.Kind, "kind"); err != nil {
			return err
		}
	}
	y, err := c.H.UpdateYear(c.Context(), year, req.Kind, req.Status)
	if err != nil {
		return err
	}
	return c.JSON(y)
}

func deleteYear(c *httpx.Ctx) error {
	year, err := httpx.YearParam(c.R, "y")
	if err != nil {
		return err
	}
	if err := c.H.DeleteYear(c.Context(), year); err != nil {
		return err
	}
	return c.NoContent()
}

func getBundle(c *httpx.Ctx) error {
	b, err := c.H.Bundle(c.Context(), c.Year)
	if err != nil {
		return err
	}
	return c.JSON(b)
}

// ---------------------------------------------------------------------------
// Documents

func listDocuments(c *httpx.Ctx) error {
	ds, err := c.H.Documents(c.Context(), c.Year)
	if err != nil {
		return err
	}
	return c.JSON(ds)
}

func addDocument(c *httpx.Ctx) error {
	if err := refuseFiled(c, ""); err != nil {
		return err
	}
	var req struct {
		Kind  string          `json:"kind"`
		Label string          `json:"label"`
		Owner string          `json:"owner"`
		Data  json.RawMessage `json:"data"`
	}
	if err := c.Decode(&req); err != nil {
		return err
	}
	d, err := c.H.AddDocument(c.Context(), c.Year, req.Kind, req.Label, req.Owner, req.Data)
	if err != nil {
		return err
	}
	return c.JSONStatus(http.StatusCreated, d)
}

func getDocument(c *httpx.Ctx) error {
	id, err := c.ID("did")
	if err != nil {
		return err
	}
	d, err := c.H.Document(c.Context(), c.Year, id)
	if err != nil {
		return err
	}
	return c.JSON(d)
}

func updateDocument(c *httpx.Ctx) error {
	if err := refuseFiled(c, ""); err != nil {
		return err
	}
	id, err := c.ID("did")
	if err != nil {
		return err
	}
	var req struct {
		Rev   *int64          `json:"rev"`
		Label *string         `json:"label"`
		Owner *string         `json:"owner"`
		Sort  *int64          `json:"sort"`
		Data  json.RawMessage `json:"data"`
	}
	if err := c.Decode(&req); err != nil {
		return err
	}
	if err := requireRev(req.Rev, "document"); err != nil {
		return err
	}
	d, err := c.H.UpdateDocument(c.Context(), c.Year, id, *req.Rev, req.Label, req.Owner, req.Sort, req.Data)
	if err != nil {
		return err
	}
	return c.JSON(d)
}

func deleteDocument(c *httpx.Ctx) error {
	if err := refuseFiled(c, ""); err != nil {
		return err
	}
	id, err := c.ID("did")
	if err != nil {
		return err
	}
	rev, err := conditionalDeleteRev(c)
	if err != nil {
		return err
	}
	if rev != nil {
		err = c.H.DeleteDocumentRevision(c.Context(), c.Year, id, *rev)
	} else {
		err = c.H.DeleteDocument(c.Context(), c.Year, id)
	}
	if err != nil {
		return err
	}
	return c.NoContent()
}

// ---------------------------------------------------------------------------
// Scenarios

func listScenarios(c *httpx.Ctx) error {
	ss, err := c.H.Scenarios(c.Context(), c.Year)
	if err != nil {
		return err
	}
	return c.JSON(ss)
}

func addScenario(c *httpx.Ctx) error {
	var req struct {
		Name string          `json:"name"`
		Data json.RawMessage `json:"data"`
	}
	if err := c.Decode(&req); err != nil {
		return err
	}
	s, err := c.H.AddScenario(c.Context(), c.Year, req.Name, req.Data)
	if err != nil {
		return err
	}
	return c.JSONStatus(http.StatusCreated, s)
}

func getScenario(c *httpx.Ctx) error {
	id, err := c.ID("sid")
	if err != nil {
		return err
	}
	s, err := c.H.Scenario(c.Context(), c.Year, id)
	if err != nil {
		return err
	}
	return c.JSON(s)
}

func updateScenario(c *httpx.Ctx) error {
	id, err := c.ID("sid")
	if err != nil {
		return err
	}
	var req struct {
		Rev  *int64          `json:"rev"`
		Name *string         `json:"name"`
		Sort *int64          `json:"sort"`
		Data json.RawMessage `json:"data"`
	}
	if err := c.Decode(&req); err != nil {
		return err
	}
	if err := requireRev(req.Rev, "plan"); err != nil {
		return err
	}
	s, err := c.H.UpdateScenario(c.Context(), c.Year, id, *req.Rev, req.Name, req.Sort, req.Data)
	if err != nil {
		return err
	}
	return c.JSON(s)
}

func deleteScenario(c *httpx.Ctx) error {
	id, err := c.ID("sid")
	if err != nil {
		return err
	}
	rev, err := conditionalDeleteRev(c)
	if err != nil {
		return err
	}
	if rev != nil {
		err = c.H.DeleteScenarioRevision(c.Context(), c.Year, id, *rev)
	} else {
		err = c.H.DeleteScenario(c.Context(), c.Year, id)
	}
	if err != nil {
		return err
	}
	return c.NoContent()
}

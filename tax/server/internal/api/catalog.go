package api

import (
	"encoding/json"
	"net/http"
	"slices"
	"strconv"
	"sync"

	"seriextax/internal/apperr"
	"seriextax/internal/httpx"
	"seriextax/internal/model"
)

// catalog answers GET /api/catalog: every document kind and section, described
// for the screens that draw the entry forms (model.Catalog). With ?year= it
// answers only the boxes and codes of that tax year's forms, with the years
// filled into the labels (model.CatalogData.ForYear).
func catalog(w http.ResponseWriter, r *http.Request) error {
	year := 0
	if s := r.URL.Query().Get("year"); s != "" {
		y, err := strconv.Atoi(s)
		if err != nil {
			return apperr.Validation("year", "%q is not a tax year.", s)
		}
		if !slices.Contains(model.TaxYears, y) {
			return apperr.Validation("year", "SerieX Tax has no forms for %d. Choose one of the tax years %s.", y, yearWords(model.TaxYears))
		}
		year = y
	}
	b, err := catalogJSON(year)
	if err != nil {
		return err
	}
	return httpx.WriteJSON(w, http.StatusOK, b)
}

// catalogs keeps the catalog as JSON by year (0: every year): it never
// changes while the server runs.
var catalogs sync.Map

func catalogJSON(year int) (json.RawMessage, error) {
	if b, ok := catalogs.Load(year); ok {
		return b.(json.RawMessage), nil
	}
	var v any = model.Catalog()
	if year != 0 {
		v = model.Catalog().ForYear(year)
	}
	b, err := json.Marshal(v)
	if err != nil {
		return nil, err
	}
	catalogs.Store(year, json.RawMessage(b))
	return b, nil
}

// yearWords lists years in words: "2025, 2026 and 2027".
func yearWords(years []int) string {
	s := ""
	for i, y := range years {
		switch {
		case i == 0:
		case i == len(years)-1:
			s += " and "
		default:
			s += ", "
		}
		s += strconv.Itoa(y)
	}
	return s
}

package api

import (
	"context"
	"errors"
	"net/http"

	"seriextax/internal/apperr"
	"seriextax/internal/httpx"
	"seriextax/internal/sample"
)

// The sample household, owned by track B10 sample-household (CONTRACT-2.md
// section 6). The Ferrante household is built through the HTTP API (package
// sample): its requests are served in this process by the household routes,
// the pay stub estimate and the identity route, with the same guard,
// validator and store as the browser's.
//
//	POST /api/households/sample              201 HouseholdSummary of a new sample household;
//	                                         200 with the existing one when it is there
//	POST /api/households/{hid}/sample/reset  HouseholdSummary: "Start the sample over"; 404 for an
//	                                         unknown household, 409 for a household that isn't the sample
//
// Both take an empty body (the web client sends {}).

// sampleClient serves the sample's requests in this process.
func (r *engineRoutes) sampleClient() *sample.Client {
	rt := httpx.NewRouter(r.mgr)
	Register(rt, r.mgr)
	rt.Y("POST", "/paystub-estimate", r.payStubEstimate)
	rt.H("DELETE", "/identity", r.forgetIdentity)
	return sample.InProcess(httpx.Guard(rt.Mux, nil))
}

// POST /api/households/sample -> 201 HouseholdSummary (200 when it exists)
func (r *engineRoutes) sampleHousehold(w http.ResponseWriter, req *http.Request) error {
	// The household is built to the end even when the browser goes away,
	// so no half-built sample is left behind.
	ctx := context.WithoutCancel(req.Context())
	s, created, err := sample.Ensure(ctx, r.sampleClient(), sample.NewRegistry(r.mgr.Dir()))
	if err != nil {
		return sampleError(err)
	}
	status := http.StatusOK
	if created {
		status = http.StatusCreated
	}
	return httpx.WriteJSON(w, status, s)
}

// POST /api/households/{hid}/sample/reset -> HouseholdSummary
func (r *engineRoutes) resetSample(w http.ResponseWriter, req *http.Request) error {
	ctx := context.WithoutCancel(req.Context())
	s, err := sample.Reset(ctx, r.sampleClient(), sample.NewRegistry(r.mgr.Dir()), req.PathValue("hid"))
	if err != nil {
		return sampleError(err)
	}
	return httpx.WriteJSON(w, http.StatusOK, s)
}

// sampleError turns what the sample package returns into an answer: the API's
// own error answers pass through (an unknown household is 404), a household
// that isn't the sample is 409, anything else is an internal error.
func sampleError(err error) error {
	if errors.Is(err, sample.ErrNotSample) {
		return apperr.Conflict("This household isn't the sample household, so it can't be started over. Nothing was changed.")
	}
	var ae *sample.APIError
	if errors.As(err, &ae) && ae.Status < 500 {
		e := apperr.New(ae.Status, ae.Code, "%s", ae.Message)
		e.Field = ae.Field
		return e
	}
	return engineError(err)
}

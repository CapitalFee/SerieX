// Package sample builds the sample household of SerieX Tax: the Ferrante
// household that runs through every picture of the final screen design
// (final-ux), so a person can "Explore the sample household" and try anything
// safely (final-ux 3.1), and "Start the sample over" (File menu, final-ux 10).
//
// The sample is built only through the HTTP API, with the same requests the
// browser sends: it creates the household, saves the people, the years, the
// sections and the documents, and estimates Harold's W-2 from his pay stub
// with the pay stub route. Every body therefore passes the request guard, the
// model's validator and the store's rev checks, and the sample never holds
// anything a person could not type in. The sample routes serve those requests
// in the server's own process (InProcess); tests can send them to a running
// server (Remote). The only thing written outside the API is the small file
// that says which household is the sample (registry.go).
//
// Files: sample.go (Ensure, Reset), build.go (the steps, AddStep and the
// Builder a step gets), ferrante.go (the household's data, every amount tied
// to the design), client.go (the API client), registry.go (which household
// is the sample).
//
// A later track adds to the sample from its own file in this package, without
// editing these: an init function calls AddStep with a Step whose Run sends
// its requests through the Builder it gets. Steps run after the documents, in
// the order of their files' names, on every build and every start over. For
// example a plan:
//
//	func init() {
//		AddStep(Step{Name: "the Max savings plan", Run: func(ctx context.Context, b *Builder) error {
//			var plan store.Scenario
//			return b.Do(ctx, "POST", b.YearPath(Year, "/scenarios"), map[string]any{"name": "Max savings", "data": body}, &plan)
//		}})
//	}
package sample

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"sync"

	"seriextax/internal/store"
)

// ErrNotSample is the answer to "Start the sample over" for a household that
// is not the sample: nothing is changed.
var ErrNotSample = errors.New("this household isn't the sample household, so it can't be started over")

// mu keeps two sample requests from building at the same time (two windows
// opening the sample at once must get one household).
var mu sync.Mutex

// Ensure returns the sample household: the one the registry names while it
// is still in the list of households and readable, else a new one built
// through c and recorded in the registry. created reports a new one.
func Ensure(ctx context.Context, c *Client, reg *Registry) (s store.Summary, created bool, err error) {
	mu.Lock()
	defer mu.Unlock()
	id, err := reg.ID()
	if err != nil {
		return store.Summary{}, false, err
	}
	if id != "" {
		b := &builder{c: c, hid: id}
		s, err := b.summary(ctx)
		switch {
		case err == nil && s.Error == "":
			return s, false, nil
		case err != nil && !IsStatus(err, http.StatusNotFound, http.StatusConflict):
			return store.Summary{}, false, err
		}
		// Deleted, or a file that can't be read: make a new sample. A file
		// that can't be read stays in the list with its own message.
	}
	s, err = Build(ctx, c)
	if err != nil {
		return store.Summary{}, false, err
	}
	if err := reg.Set(s.ID); err != nil {
		return store.Summary{}, false, err
	}
	return s, true, nil
}

// Build makes a new Ferrante household through c and returns its summary.
// When a step fails, the half-built household is deleted again.
func Build(ctx context.Context, c *Client) (store.Summary, error) {
	b, err := create(ctx, c)
	if err != nil {
		return store.Summary{}, err
	}
	err = b.addYear(ctx, store.Year{Year: LastYear, Kind: store.KindPrior})
	if err == nil {
		err = b.fill(ctx)
	}
	var s store.Summary
	if err == nil {
		s, err = b.summary(ctx)
	}
	if err != nil {
		if derr := c.Do(ctx, http.MethodDelete, b.householdPath(""), nil, nil); derr != nil {
			err = fmt.Errorf("%w (and the half-built household %s could not be deleted: %v)", err, b.hid, derr)
		}
		return store.Summary{}, fmt.Errorf("build the sample household: %w", err)
	}
	return s, nil
}

// Reset is "Start the sample over": it rebuilds the sample household hid in
// place, so it keeps its id and its backups. Its years are removed and made
// again with the sample's contents, its name is set back, and the identity
// numbers remembered for it on this computer are forgotten. It refuses any
// household the registry does not name as the sample (ErrNotSample).
func Reset(ctx context.Context, c *Client, reg *Registry, hid string) (store.Summary, error) {
	mu.Lock()
	defer mu.Unlock()
	b := &builder{c: c, hid: hid, docs: map[string]int64{}}
	if _, err := b.summary(ctx); err != nil {
		return store.Summary{}, err
	}
	ok, err := reg.Is(hid)
	if err != nil {
		return store.Summary{}, err
	}
	if !ok {
		return store.Summary{}, ErrNotSample
	}
	if err := b.resetYears(ctx); err != nil {
		return store.Summary{}, fmt.Errorf("start the sample over: %w", err)
	}
	if err := c.Do(ctx, http.MethodPatch, b.householdPath(""), map[string]any{"name": Name}, nil); err != nil {
		return store.Summary{}, fmt.Errorf("start the sample over: %w", err)
	}
	// Numbers typed into the sample's "Save final copy" with "Remember" on
	// are forgotten. A server without that part answers 501 or 404: there is
	// nothing to forget then.
	err = c.Do(ctx, http.MethodDelete, b.hPath("/identity"), nil, nil)
	if err != nil && !IsStatus(err, http.StatusNotFound, http.StatusNotImplemented) {
		return store.Summary{}, fmt.Errorf("start the sample over: %w", err)
	}
	if err := b.fill(ctx); err != nil {
		return store.Summary{}, fmt.Errorf("start the sample over: %w", err)
	}
	return b.summary(ctx)
}

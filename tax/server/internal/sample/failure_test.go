package sample_test

import (
	"context"
	"net/http"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"seriextax/internal/api"
	"seriextax/internal/engine"
	"seriextax/internal/httpx"
	"seriextax/internal/model"
	"seriextax/internal/sample"
	"seriextax/internal/store"
)

// failing answers 500, as a full disk would, to the nth request whose method
// and path match; the other requests reach the real routes.
type failing struct {
	h      http.Handler
	method string
	suffix string
	nth    int64
	seen   atomic.Int64
}

func (f *failing) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method == f.method && strings.HasSuffix(r.URL.Path, f.suffix) && f.seen.Add(1) == f.nth {
		httpx.WriteJSON(w, http.StatusInternalServerError, map[string]string{"code": "internal", "error": "There is not enough free disk space to save."})
		return
	}
	f.h.ServeHTTP(w, r)
}

// inProcess returns the store and the real routes behind the guard, as the
// server serves them.
func inProcess(t *testing.T) (*store.Manager, http.Handler) {
	t.Helper()
	mgr, err := store.NewManager(filepath.Join(t.TempDir(), "data"))
	if err != nil {
		t.Fatal(err)
	}
	mgr.SetAutoBackups(false)
	mgr.SetValidator(model.Validator{})
	t.Cleanup(mgr.CloseAll)
	rt := httpx.NewRouter(mgr)
	api.Register(rt, mgr)
	api.RegisterEngine(rt, mgr, engine.New(mgr, engine.Options{Now: func() time.Time { return time.Date(2026, 11, 1, 10, 0, 0, 0, time.Local) }}))
	return mgr, httpx.Guard(rt.Mux, nil)
}

func TestHalfBuiltSampleIsRemoved(t *testing.T) {
	mgr, h := inProcess(t)
	ctx := context.Background()
	// The third document (the Meridian statement) can't be saved.
	c := sample.InProcess(&failing{h: h, method: "POST", suffix: "/y/2026/documents", nth: 3})
	_, err := sample.Build(ctx, c)
	if err == nil || !strings.Contains(err.Error(), "not enough free disk space") {
		t.Fatalf("Build: %v", err)
	}
	list, err := mgr.List(ctx)
	if err != nil || len(list) != 0 {
		t.Fatalf("a half-built household was left: %+v %v", list, err)
	}

	// Ensure records nothing when the build fails, and works the next time.
	reg := sample.NewRegistry(mgr.Dir())
	if _, _, err := sample.Ensure(ctx, sample.InProcess(&failing{h: h, method: "PUT", suffix: "/sections/hsa", nth: 1}), reg); err == nil {
		t.Fatal("Ensure did not report the failed build")
	}
	if id, _ := reg.ID(); id != "" {
		t.Fatalf("the registry names a household that failed to build: %s", id)
	}
	hh, created, err := sample.Ensure(ctx, sample.InProcess(h), reg)
	if err != nil || !created {
		t.Fatalf("Ensure: %v %v", created, err)
	}
	if list, _ := mgr.List(ctx); len(list) != 1 || list[0].ID != hh.ID {
		t.Fatalf("households %+v", list)
	}
}

func TestStartOverStoppedHalfwayCanBeDoneAgain(t *testing.T) {
	mgr, h := inProcess(t)
	ctx := context.Background()
	reg := sample.NewRegistry(mgr.Dir())
	hh, _, err := sample.Ensure(ctx, sample.InProcess(h), reg)
	if err != nil {
		t.Fatal(err)
	}
	// The start over stops after the years were made again and two
	// documents were saved.
	_, err = sample.Reset(ctx, sample.InProcess(&failing{h: h, method: "POST", suffix: "/y/2026/documents", nth: 3}), reg, hh.ID)
	if err == nil {
		t.Fatal("Reset did not report the failure")
	}
	// Doing it again rebuilds the whole sample.
	if _, err := sample.Reset(ctx, sample.InProcess(h), reg, hh.ID); err != nil {
		t.Fatal(err)
	}
	c := sample.InProcess(h)
	var docs []store.Document
	if err := c.Do(ctx, "GET", "/api/h/"+hh.ID+"/y/2026/documents", nil, &docs); err != nil {
		t.Fatal(err)
	}
	var labels []string
	for _, d := range docs {
		labels = append(labels, d.Label)
	}
	if got := strings.Join(labels, ", "); got != "W-2 Brightline Logistics, W-2 Lakeview School District, Meridian Brokerage statement, 1098 Harbor Bank, 1098-T State University, 5498-SA HSA Bank" {
		t.Errorf("documents after starting over: %s", got)
	}
	var box engine.YearBox
	if err := c.Do(ctx, "GET", "/api/h/"+hh.ID+"/y/2026/result/box", nil, &box); err != nil {
		t.Fatal(err)
	}
	if box.ResultBox.Headline != "Refund so far $1,668" {
		t.Errorf("result box %+v", box.ResultBox)
	}
	// Starting over a household that isn't the sample changes nothing.
	var own store.Summary
	if err := c.Do(ctx, "POST", "/api/households", map[string]any{"name": "Own", "year": 2026}, &own); err != nil {
		t.Fatal(err)
	}
	if _, err := sample.Reset(ctx, c, reg, own.ID); err != sample.ErrNotSample {
		t.Errorf("Reset of another household: %v", err)
	}
	if _, err := sample.Reset(ctx, c, reg, "nosuchhous"); !sample.IsStatus(err, http.StatusNotFound) {
		t.Errorf("Reset of an unknown household: %v", err)
	}
}

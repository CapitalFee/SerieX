package planning

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"log"
	"math"
	"regexp"
	"sync"
	"time"

	"seriextax/internal/apperr"
	"seriextax/internal/engine"
	"seriextax/internal/store"
)

// Jobs runs the searches of one engine in the background (final-ux 7): one
// job per household and year, so a new search replaces the one before;
// progress while it runs ("Trying combinations… 640 of 1,284"), Stop, which
// keeps the best plans found so far, and the 5-second budget. Finished jobs
// are kept for 30 minutes, so the dialog can read the answers again.
type Jobs struct {
	eng *engine.Engine
	// Budget and MaxEvals tune the searches (tests); zero takes Budget and
	// MaxCombinations.
	Budget   time.Duration
	MaxEvals int

	mu     sync.Mutex
	byID   map[string]*job
	byYear map[string]string // "<household>|<year>" -> the job id
	keep   time.Duration
}

type job struct {
	id        string
	household string
	year      int
	started   time.Time
	cancel    context.CancelFunc
	done      chan struct{}

	mu       sync.Mutex
	state    engine.OptimizeJob
	finished time.Time
}

var jobsByEngine sync.Map // *engine.Engine -> *Jobs

// JobsFor returns the job list of an engine (made on first use).
func JobsFor(eng *engine.Engine) *Jobs {
	if j, ok := jobsByEngine.Load(eng); ok {
		return j.(*Jobs)
	}
	j, _ := jobsByEngine.LoadOrStore(eng, &Jobs{eng: eng, byID: map[string]*job{}, byYear: map[string]string{}, keep: 30 * time.Minute})
	return j.(*Jobs)
}

// Start starts a search for a household's year and returns the job as it
// starts (state "running"). A search already running for the same year is
// stopped and replaced.
func (js *Jobs) Start(ctx context.Context, h *store.Household, year int, req Request) (*engine.OptimizeJob, error) {
	if err := req.check(); err != nil {
		return nil, err
	}
	// a return that can't be figured answers now, not as a failed job
	base, err := js.eng.Prepare(ctx, h, year, nil)
	if err != nil {
		return nil, err
	}
	if base.Kind != store.KindReturn && base.Kind != store.KindPlanning {
		return nil, apperr.Conflict("Find the best plan works on a return or a planning year, not on last year's numbers.")
	}
	id, err := newJobID()
	if err != nil {
		return nil, err
	}
	jctx, cancel := context.WithCancel(context.WithoutCancel(ctx))
	j := &job{id: id, household: h.ID, year: year, started: time.Now(), cancel: cancel, done: make(chan struct{})}
	j.state = engine.OptimizeJob{ID: id, State: "running", Answers: []engine.OptimizeAnswer{}, LeftOut: []engine.LeftOut{},
		Message: "Trying combinations…", Notice: Notice}
	key := fmt.Sprintf("%s|%d", h.ID, year)
	js.mu.Lock()
	js.purge()
	if old, ok := js.byYear[key]; ok {
		if oj := js.byID[old]; oj != nil {
			oj.cancel()
			delete(js.byID, old)
		}
	}
	js.byID[id], js.byYear[key] = j, id
	js.mu.Unlock()
	go js.run(jctx, j, h, year, req)
	return j.snapshot(), nil
}

// run runs one job's search to the end.
func (js *Jobs) run(ctx context.Context, j *job, h *store.Household, year int, req Request) {
	defer close(j.done)
	defer func() {
		if r := recover(); r != nil {
			log.Printf("planning: the search of %s %d failed: %v", j.household, year, r)
			j.fail("Something went wrong while searching. Please try again.")
		}
	}()
	res, err := Optimize(ctx, js.eng, h, year, req, RunOptions{Budget: js.Budget, MaxEvals: js.MaxEvals, Progress: j.progress})
	if err != nil {
		msg := "Something went wrong while searching. Please try again."
		if ae := apperr.As(err); ae != nil {
			msg = ae.Message
		} else {
			log.Printf("planning: the search of %s %d failed: %v", j.household, year, err)
		}
		j.fail(msg)
		return
	}
	res.ID = j.id
	j.mu.Lock()
	j.state = *res
	j.finished = time.Now()
	j.mu.Unlock()
}

func (j *job) progress(tried, total int) {
	j.mu.Lock()
	defer j.mu.Unlock()
	if j.state.State != "running" {
		return
	}
	j.state.Tried, j.state.Total = tried, max(total, tried)
	j.state.Message = fmt.Sprintf("Trying combinations… %s of %s", num(int64(tried)), num(int64(j.state.Total)))
}

func (j *job) fail(msg string) {
	j.mu.Lock()
	defer j.mu.Unlock()
	j.state.State = "failed"
	j.state.Message = msg
	j.state.Seconds = math.Round(time.Since(j.started).Seconds()*10) / 10
	j.finished = time.Now()
}

// snapshot is the job as the client sees it now.
func (j *job) snapshot() *engine.OptimizeJob {
	j.mu.Lock()
	defer j.mu.Unlock()
	s := j.state
	if s.State == "running" {
		s.Seconds = math.Round(time.Since(j.started).Seconds()*10) / 10
	}
	return &s
}

var reJobID = regexp.MustCompile(`^[0-9a-f]{16}$`)

// find returns a job of a household's year.
func (js *Jobs) find(h *store.Household, year int, id string) (*job, error) {
	js.mu.Lock()
	defer js.mu.Unlock()
	j := js.byID[id]
	if !reJobID.MatchString(id) || j == nil || j.household != h.ID || j.year != year {
		return nil, apperr.NotFound("This search isn't kept any more. Start a new one with Find plans.")
	}
	return j, nil
}

// Job returns a job's progress or answers.
func (js *Jobs) Job(h *store.Household, year int, id string) (*engine.OptimizeJob, error) {
	j, err := js.find(h, year, id)
	if err != nil {
		return nil, err
	}
	return j.snapshot(), nil
}

// Stop stops a running job and returns it with the best plans found so far
// (state "stopped"); a job that has finished is returned as it is.
func (js *Jobs) Stop(h *store.Household, year int, id string) (*engine.OptimizeJob, error) {
	j, err := js.find(h, year, id)
	if err != nil {
		return nil, err
	}
	j.cancel()
	select {
	case <-j.done:
	case <-time.After(10 * time.Second):
	}
	return j.snapshot(), nil
}

// purge forgets jobs that finished long ago (js.mu held).
func (js *Jobs) purge() {
	for id, j := range js.byID {
		j.mu.Lock()
		old := !j.finished.IsZero() && time.Since(j.finished) > js.keep
		j.mu.Unlock()
		if old {
			delete(js.byID, id)
			key := fmt.Sprintf("%s|%d", j.household, j.year)
			if js.byYear[key] == id {
				delete(js.byYear, key)
			}
		}
	}
}

func newJobID() (string, error) {
	b := make([]byte, 8)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

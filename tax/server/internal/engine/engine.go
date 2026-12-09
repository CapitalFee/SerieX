package engine

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"runtime"
	"sync"
	"time"

	"seriextax/internal/calc"
	"seriextax/internal/store"
)

// Options tune an Engine. Zero values pick the defaults.
type Options struct {
	BooksURL   string           // configured local SerieX Books address; empty disables bring-in
	PayrollURL string           // configured local SerieX Payroll address; empty disables bring-in
	Runs       int              // runs (year results) kept in the cache; default 48
	Calcs      int              // calculator results kept in the cache; default 1024
	Workers    int              // calculator runs at the same time; default the number of CPUs
	Now        func() time.Time // the clock (tests); default time.Now
}

// Engine figures year results for the households of one store.
type Engine struct {
	mgr       *store.Manager
	opts      Options
	runs      *lru[*Run]
	calcs     *lru[*calcEntry]
	flights   flight[*Run]
	calcFl    flight[*calc.Result]
	slots     chan struct{}
	bringInMu sync.Mutex // serializes linked imports and their duplicate checks

	statsMu sync.Mutex
	stats   Stats
}

// Stats count what the engine did since it started (for tests and logs).
type Stats struct {
	Runs      int // full runs figured (cache misses)
	RunHits   int // runs served from the cache
	Calcs     int // calculator runs
	CalcHits  int // calculator results served from the cache
	LastMs    float64
	SlowestMs float64
}

type calcEntry struct {
	res *calc.Result
	err error
}

// New returns an engine reading households through mgr.
func New(mgr *store.Manager, opts Options) *Engine {
	if opts.Runs <= 0 {
		opts.Runs = 48
	}
	if opts.Calcs <= 0 {
		opts.Calcs = 1024
	}
	if opts.Workers <= 0 {
		opts.Workers = runtime.GOMAXPROCS(0)
	}
	if opts.Now == nil {
		opts.Now = time.Now
	}
	return &Engine{
		mgr:   mgr,
		opts:  opts,
		runs:  newLRU[*Run](opts.Runs),
		calcs: newLRU[*calcEntry](opts.Calcs),
		slots: make(chan struct{}, opts.Workers),
	}
}

// Manager is the store the engine reads.
func (e *Engine) Manager() *store.Manager { return e.mgr }

// Now is the engine's clock.
func (e *Engine) Now() time.Time { return e.opts.Now() }

// Stats returns the counters so far.
func (e *Engine) Stats() Stats {
	e.statsMu.Lock()
	defer e.statsMu.Unlock()
	return e.stats
}

func (e *Engine) count(fn func(s *Stats)) {
	e.statsMu.Lock()
	fn(&e.stats)
	e.statsMu.Unlock()
}

// InputKey is the cache key of a calculator input: a hash of its JSON.
func InputKey(in calc.Input) string {
	b, err := json.Marshal(in)
	if err != nil {
		// calc.Input holds only plain values; this cannot happen
		panic(fmt.Sprintf("engine: calculator input cannot be encoded: %v", err))
	}
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:16])
}

// Compute runs the calculator on in, or returns the cached result of the same
// input. Results are shared: callers must not change them.
func (e *Engine) Compute(in calc.Input) (*calc.Result, error) {
	key := InputKey(in)
	if c, ok := e.calcs.get(key); ok {
		e.count(func(s *Stats) { s.CalcHits++ })
		return c.res, c.err
	}
	res, err, _ := e.calcFl.do(key, func() (*calc.Result, error) {
		if c, ok := e.calcs.get(key); ok {
			return c.res, c.err
		}
		e.slots <- struct{}{}
		defer func() { <-e.slots }()
		res, err := calc.Compute(in)
		e.count(func(s *Stats) { s.Calcs++ })
		// Input errors are cached too: the same input always fails the same way.
		e.calcs.put(key, &calcEntry{res: res, err: err})
		return res, err
	})
	return res, err
}

// ComputeMany runs every input, in parallel on the engine's workers, and
// returns the results in the same order (an input that fails has a nil
// result and its error). It stops starting new runs when ctx ends.
func (e *Engine) ComputeMany(ctx context.Context, ins []calc.Input) ([]*calc.Result, []error) {
	out := make([]*calc.Result, len(ins))
	errs := make([]error, len(ins))
	var wg sync.WaitGroup
	for i := range ins {
		if err := ctx.Err(); err != nil {
			errs[i] = err
			continue
		}
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			out[i], errs[i] = e.Compute(ins[i])
		}(i)
	}
	wg.Wait()
	return out, errs
}

// CloneInput returns a deep copy of a calculator input, so a change for an
// extra run never touches the input it was made from.
func CloneInput(in calc.Input) calc.Input {
	var out calc.Input
	deepCopy(reflect.ValueOf(&out).Elem(), reflect.ValueOf(in))
	return out
}

func deepCopy(dst, src reflect.Value) {
	switch src.Kind() {
	case reflect.Pointer:
		if src.IsNil() {
			return
		}
		p := reflect.New(src.Elem().Type())
		deepCopy(p.Elem(), src.Elem())
		dst.Set(p)
	case reflect.Struct:
		for i := 0; i < src.NumField(); i++ {
			if dst.Field(i).CanSet() {
				deepCopy(dst.Field(i), src.Field(i))
			}
		}
	case reflect.Slice:
		if src.IsNil() {
			return
		}
		s := reflect.MakeSlice(src.Type(), src.Len(), src.Len())
		for i := 0; i < src.Len(); i++ {
			deepCopy(s.Index(i), src.Index(i))
		}
		dst.Set(s)
	case reflect.Map:
		if src.IsNil() {
			return
		}
		m := reflect.MakeMapWithSize(src.Type(), src.Len())
		for _, k := range src.MapKeys() {
			v := reflect.New(src.Type().Elem()).Elem()
			deepCopy(v, src.MapIndex(k))
			m.SetMapIndex(k, v)
		}
		dst.Set(m)
	default:
		dst.Set(src)
	}
}

// ErrNotBuilt marks a part of version 1 that a later track has not built yet;
// the HTTP layer answers 501 with the message.
type ErrNotBuilt struct{ What string }

func (e *ErrNotBuilt) Error() string {
	return e.What + " is not built yet in this version of SerieX Tax."
}

// IsNotBuilt reports whether err is an ErrNotBuilt.
func IsNotBuilt(err error) bool {
	var nb *ErrNotBuilt
	return errors.As(err, &nb)
}

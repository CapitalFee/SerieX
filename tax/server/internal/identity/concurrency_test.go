package identity

import (
	"bytes"
	"errors"
	"fmt"
	mrand "math/rand/v2"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// variant is ferrante() with Harold's number changed, so concurrent saves
// can be told apart: 123-45-1000, 123-45-1001...
func variant(i int) Record {
	r := ferrante()
	r.Numbers["taxpayer"] = fmt.Sprintf("123-45-%04d", 1000+i)
	return r
}

// whichVariant checks that r is exactly one of the variants and returns which.
func whichVariant(r *Record, n int) (int, bool) {
	for i := range n {
		want := ferranteSaved()
		want.Numbers["taxpayer"] = fmt.Sprintf("12345%04d", 1000+i)
		if dump(r) == dump(want) {
			return i, true
		}
	}
	return 0, false
}

// leftovers lists temporary files left in the data folder or its record folder.
func leftovers(t *testing.T, dir string) []string {
	t.Helper()
	var out []string
	for _, d := range []string{dir, filepath.Join(dir, "identity")} {
		m, err := filepath.Glob(filepath.Join(d, ".*tmp-*"))
		if err != nil {
			t.Fatal(err)
		}
		out = append(out, m...)
	}
	return out
}

// TestConcurrentWrites has many goroutines save one household through one
// store while others read it: every read sees a whole record, and the last
// save wins with nothing left behind.
func TestConcurrentWrites(t *testing.T) {
	s, dir := newStore(t)
	const writers, readers = 32, 6
	start, done := make(chan struct{}), make(chan struct{})
	errs := make(chan error, writers+readers)
	var writing, reading sync.WaitGroup
	for range readers {
		reading.Go(func() {
			<-start
			for {
				select {
				case <-done:
					return
				default:
				}
				r, err := s.Get("h1")
				var nr *NotRemembered
				switch {
				case errors.As(err, &nr) && nr.Reason == ReasonNone:
					// before the first save
				case err != nil:
					errs <- err
					return
				default:
					if _, ok := whichVariant(r, writers); !ok {
						errs <- fmt.Errorf("a read saw a mixed record: %s", dump(r))
						return
					}
				}
			}
		})
	}
	for i := range writers {
		writing.Go(func() {
			<-start
			if err := s.Put("h1", variant(i)); err != nil {
				errs <- err
			}
		})
	}
	close(start)
	writing.Wait()
	close(done)
	reading.Wait()
	close(errs)
	for err := range errs {
		t.Error(err)
	}
	if _, ok := whichVariant(get(t, s, "h1"), writers); !ok {
		t.Fatal("the saved record is none of the ones written")
	}
	if l := leftovers(t, dir); len(l) > 0 {
		t.Fatalf("temporary files left: %v", l)
	}
	entries, _ := os.ReadDir(filepath.Join(dir, "identity"))
	if len(entries) != 1 {
		t.Fatalf("record folder holds %d files", len(entries))
	}
	wantPerm(t, recordFile(dir, "h1"), 0o600)
}

// TestConcurrentStores starts several stores on one new data folder at the
// same moment, as separate processes would (they share no lock). Each first
// save tries to make the key; exactly one key must win, so that every record
// opens afterwards.
func TestConcurrentStores(t *testing.T) { raceFirstSaves(t, 15) }

// TestConcurrentStoresWithoutHardLinks runs the same race as on a file system
// without hard links (FAT, some network drives): there the key file is
// created first and written right after, and the other stores must wait for
// it rather than take it as damaged.
func TestConcurrentStoresWithoutHardLinks(t *testing.T) {
	link = func(oldname, newname string) error {
		return &os.LinkError{Op: "link", Old: oldname, New: newname, Err: errors.ErrUnsupported}
	}
	t.Cleanup(func() { link = os.Link })
	raceFirstSaves(t, 15)
}

func raceFirstSaves(t *testing.T, rounds int) {
	t.Helper()
	for round := range rounds {
		dir := filepath.Join(t.TempDir(), "data")
		const n = 8
		stores := make([]*Store, n)
		for i := range n {
			stores[i] = openStore(t, dir)
		}
		start := make(chan struct{})
		errs := make(chan error, 2*n)
		var wg sync.WaitGroup
		for i := range n {
			wg.Go(func() {
				<-start
				if err := stores[i].Put("h"+strconv.Itoa(i), variant(i)); err != nil {
					errs <- err
				}
				// and all of them save one shared household too
				if err := stores[i].Put("shared", variant(i)); err != nil {
					errs <- err
				}
			})
		}
		close(start)
		wg.Wait()
		close(errs)
		for err := range errs {
			t.Fatalf("round %d: %v", round, err)
		}
		fresh := openStore(t, dir)
		for i := range n {
			if got, ok := whichVariant(get(t, fresh, "h"+strconv.Itoa(i)), n); !ok || got != i {
				t.Fatalf("round %d: household h%d has the wrong record", round, i)
			}
		}
		if _, ok := whichVariant(get(t, fresh, "shared"), n); !ok {
			t.Fatalf("round %d: the shared household is broken", round)
		}
		if l := leftovers(t, dir); len(l) > 0 {
			t.Fatalf("round %d: temporary files left: %v", round, l)
		}
	}
}

// TestConcurrentDeletes has several stores on one data folder, as separate
// processes would (they share no lock), save, read and forget the same
// households at the same time. No save or delete fails: Delete leaves alone
// the temporary file of a save in progress. Every read sees a whole record or
// nothing.
func TestConcurrentDeletes(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "data")
	const nStores, workers = 4, 12
	stores := make([]*Store, nStores)
	for i := range stores {
		stores[i] = openStore(t, dir)
	}
	put(t, stores[0], "h0", variant(0))
	hids := []string{"h0", "h1", "h2"}
	var puts, deletes, reads atomic.Int64
	errs := make(chan error, workers)
	stop := time.Now().Add(1500 * time.Millisecond)
	var wg sync.WaitGroup
	for w := range workers {
		wg.Go(func() {
			s, rng := stores[w%nStores], mrand.New(mrand.NewPCG(uint64(w), 2026))
			for time.Now().Before(stop) {
				hid := hids[rng.IntN(len(hids))]
				switch rng.IntN(3) {
				case 0:
					if err := s.Put(hid, variant(w)); err != nil {
						errs <- fmt.Errorf("saving %s: %w", hid, err)
						return
					}
					puts.Add(1)
				case 1:
					if err := s.Delete(hid); err != nil {
						errs <- fmt.Errorf("forgetting %s: %w", hid, err)
						return
					}
					deletes.Add(1)
				default:
					r, err := s.Get(hid)
					var nr *NotRemembered
					if errors.As(err, &nr) && nr.Reason == ReasonNone {
						continue
					}
					if err != nil {
						errs <- fmt.Errorf("reading %s: %w", hid, err)
						return
					}
					if _, ok := whichVariant(r, workers); !ok {
						errs <- fmt.Errorf("a read of %s saw a mixed record: %s", hid, dump(r))
						return
					}
					reads.Add(1)
				}
			}
		})
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Error(err)
	}
	if puts.Load() < 20 || deletes.Load() < 20 || reads.Load() < 10 {
		t.Fatalf("too little happened: %d saves, %d deletes, %d whole reads", puts.Load(), deletes.Load(), reads.Load())
	}
	t.Logf("%d saves, %d deletes, %d whole reads", puts.Load(), deletes.Load(), reads.Load())
	if l := leftovers(t, dir); len(l) > 0 {
		t.Fatalf("temporary files left: %v", l)
	}
}

// TestConcurrentProcesses runs the same race with real processes: the test
// program starts copies of itself, which wait at a start line and then all
// make their first save in one new data folder.
func TestConcurrentProcesses(t *testing.T) {
	if testing.Short() {
		t.Skip("starts other processes")
	}
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	const rounds, n = 4, 6
	for round := range rounds {
		dir := filepath.Join(t.TempDir(), "data")
		signals := t.TempDir()
		var cmds []*exec.Cmd
		var outs []*bytes.Buffer
		for i := range n {
			cmd := exec.Command(exe, "-test.run=^TestHelperProcess$", "-test.count=1")
			cmd.Env = append(os.Environ(),
				"SXT_IDENTITY_HELPER=1",
				"SXT_IDENTITY_DIR="+dir,
				"SXT_IDENTITY_SIGNALS="+signals,
				"SXT_IDENTITY_INDEX="+strconv.Itoa(i))
			out := new(bytes.Buffer)
			cmd.Stdout, cmd.Stderr = out, out
			if err := cmd.Start(); err != nil {
				t.Fatal(err)
			}
			cmds, outs = append(cmds, cmd), append(outs, out)
		}
		t.Cleanup(func() {
			for _, c := range cmds {
				if c.ProcessState == nil {
					c.Process.Kill() // by its process id; only if the test stopped early
					c.Wait()
				}
			}
		})
		// wait until every helper is at the start line, then start them all
		deadline := time.Now().Add(30 * time.Second)
		for {
			ready, _ := filepath.Glob(filepath.Join(signals, "ready-*"))
			if len(ready) == n {
				break
			}
			if time.Now().After(deadline) {
				t.Fatalf("round %d: only %d of %d helpers started", round, len(ready), n)
			}
			time.Sleep(5 * time.Millisecond)
		}
		writeFile(t, filepath.Join(signals, "go"), nil)
		for i, cmd := range cmds {
			if err := cmd.Wait(); err != nil {
				t.Fatalf("round %d: helper %d: %v\n%s", round, i, err, outs[i])
			}
		}
		fresh := openStore(t, dir)
		for i := range n {
			if got, ok := whichVariant(get(t, fresh, "p"+strconv.Itoa(i)), n); !ok || got != i {
				t.Fatalf("round %d: household p%d has the wrong record", round, i)
			}
		}
		if l := leftovers(t, dir); len(l) > 0 {
			t.Fatalf("round %d: temporary files left: %v", round, l)
		}
	}
}

// TestHelperProcess is one helper of TestConcurrentProcesses; it does nothing
// in a normal test run.
func TestHelperProcess(t *testing.T) {
	if os.Getenv("SXT_IDENTITY_HELPER") != "1" {
		t.Skip("a helper started by TestConcurrentProcesses")
	}
	dir, signals := os.Getenv("SXT_IDENTITY_DIR"), os.Getenv("SXT_IDENTITY_SIGNALS")
	i, err := strconv.Atoi(os.Getenv("SXT_IDENTITY_INDEX"))
	if err != nil {
		t.Fatal(err)
	}
	s := openStore(t, dir)
	writeFile(t, filepath.Join(signals, "ready-"+strconv.Itoa(i)), nil)
	for deadline := time.Now().Add(30 * time.Second); !exists(filepath.Join(signals, "go")); {
		if time.Now().After(deadline) {
			t.Fatal("no start signal")
		}
		time.Sleep(100 * time.Microsecond)
	}
	if err := s.Put("p"+strconv.Itoa(i), variant(i)); err != nil {
		t.Fatal(err)
	}
}

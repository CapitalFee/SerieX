// SerieX Tax server: serves the SerieX Tax web client and the JSON API of
// the household tax files. It needs no other app to run; it only knows where
// SerieX Books and SerieX Payroll run, for the apps button.
package main

import (
	"context"
	"errors"
	"flag"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"time"

	"seriextax/internal/api"
	"seriextax/internal/appinfo"
	"seriextax/internal/assistant"
	"seriextax/internal/engine"
	"seriextax/internal/httpx"
	"seriextax/internal/model"
	"seriextax/internal/store"
	"seriextax/internal/techniques"
)

func main() {
	// Household finances and remembered identity numbers are private:
	// everything this process creates is readable only by its user.
	restrictUmask()

	host := flag.String("host", "127.0.0.1", "address to listen on")
	port := flag.Int("port", 8070, "port to listen on")
	dataDir := flag.String("data", "./data", "directory holding the household files (.sxt)")
	webDir := flag.String("web", "", "directory with the built web client (default: ../web/dist, ./web or next to the program)")
	booksURL := flag.String("books", envOr("SXT_BOOKS", "http://127.0.0.1:8080"), "address of the SerieX Books server (for the apps button); empty to hide it")
	payrollURL := flag.String("payroll", envOr("SXT_PAYROLL", "http://127.0.0.1:8090"), "address of the SerieX Payroll server (for the apps button); empty to hide it")
	allowHosts := flag.String("allow-host", envOr("SXT_ALLOW_HOST", ""), "extra host names (comma separated) the app may be opened with, besides IP addresses and localhost")
	flag.Parse()

	if !httpx.IsLoopbackHost(*host) {
		log.Printf("WARNING: -host %s lets other computers reach SerieX Tax. Everything travels unencrypted (plain HTTP), "+
			"and SerieX Tax has no sign-in: anyone who can reach this address can read and change every household file, "+
			"including Social Security numbers. Use this only on a network you trust.", *host)
	}

	stopToken := shutdownToken() // read (and removed from the environment) before anything else starts

	// no household file is opened here: the desktop app waits for every
	// SerieX server to answer /api/health before it opens a window
	mgr, err := store.NewManager(*dataDir)
	if err != nil {
		log.Fatalf("data directory: %v", err)
	}

	rt := newRouter(mgr, *booksURL, *payrollURL, httpx.IsLoopbackHost(*host))
	asked, requestStop := context.WithCancel(context.Background())
	defer requestStop()
	registerShutdown(rt, stopToken, requestStop)

	dir := findWebDir(*webDir)
	if dir == "" {
		log.Printf("warning: web client not found; build it with `npm run build` in tax/web (only the API is served)")
	}
	rt.Mux.Handle("/", spa(dir))

	addr := net.JoinHostPort(strings.Trim(*host, "[]"), strconv.Itoa(*port))
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		log.Fatalf("cannot listen on %s: %v", addr, err)
	}
	log.Printf("SerieX Tax %s listening on http://%s (data: %s, SerieX Books: %s, SerieX Payroll: %s)",
		appinfo.Version, addr, mgr.Dir(), orNone(*booksURL), orNone(*payrollURL))
	log.Printf("automatic backups: %s (on the first change of each day and when a household is closed; the last %d of each household are kept)",
		mgr.BackupRoot(), store.KeepAutomatic)
	var extraHosts []string
	for _, h := range strings.Split(*allowHosts, ",") {
		if h = strings.TrimSpace(h); h != "" {
			extraHosts = append(extraHosts, h)
		}
	}
	srv := &http.Server{Handler: logRequests(httpx.Guard(rt.Mux, extraHosts)), ReadHeaderTimeout: 10 * time.Second}

	// On Ctrl+C, SIGTERM or POST /api/shutdown (the desktop app quitting):
	// finish the requests in progress (3 seconds at most), make the "on
	// close" backups of the households that changed, then close the household
	// files, which writes their -wal journal back into the .sxt file. Each
	// step is cut off when it runs late, so the whole stop stays under the 5
	// seconds the desktop app waits before it forces the server to end.
	stop, cancel := signal.NotifyContext(asked, os.Interrupt, syscall.SIGTERM)
	defer cancel()
	go func() {
		ticker := time.NewTicker(time.Minute)
		defer ticker.Stop()
		for {
			select {
			case <-stop.Done():
				return
			case <-ticker.C:
				mgr.CloseIdle()
			}
		}
	}()
	var began time.Time
	finished := make(chan struct{})
	go func() {
		defer close(finished)
		<-stop.Done()
		began = time.Now()
		ctx, done := context.WithTimeout(context.Background(), 3*time.Second)
		defer done()
		if err := srv.Shutdown(ctx); err != nil {
			log.Printf("stopping: requests still running after 3 seconds were cut off: %v", err)
			srv.Close()
		}
	}()
	if err := srv.Serve(ln); !errors.Is(err, http.ErrServerClosed) {
		log.Fatal(err)
	}
	<-finished
	mgr.Shutdown(began.Add(4 * time.Second))
	if !closeWithin(mgr, time.Until(began.Add(4700*time.Millisecond))) {
		// nothing is lost: every saved change is in the -wal file, which
		// SQLite reads back the next time the household is opened
		log.Printf("stopping: some household files were still closing")
	}
	mgr.RemoveTemps()
	log.Printf("SerieX Tax stopped")
}

// newRouter wires the parts of the server together: the model's checks on
// everything saved in a household file, the household routes, the year
// results and everything built on them (the engine), /api/info and
// /api/health. The shutdown route and the web client are added by main.
func newRouter(mgr *store.Manager, booksURL, payrollURL string, local bool) *httpx.Router {
	// unknown section names and document kinds, values of the wrong type and
	// owners a document kind doesn't allow are refused with 400 and the field
	mgr.SetValidator(model.Validator{})
	rt := httpx.NewRouter(mgr)
	api.Register(rt, mgr)
	rt.Handle("GET", "/api/technique-guide", func(w http.ResponseWriter, r *http.Request) error {
		return httpx.WriteJSON(w, 200, techniques.Search(r.URL.Query().Get("q")))
	})
	eng := engine.New(mgr, engine.Options{BooksURL: booksURL, PayrollURL: payrollURL})
	api.RegisterEngine(rt, mgr, eng)
	assistant.Register(rt, mgr, eng, local)
	appinfo.Register(rt, booksURL, payrollURL)
	// health never opens a household file, so it answers at once
	rt.Handle("GET", "/api/health", func(w http.ResponseWriter, r *http.Request) error {
		return httpx.WriteJSON(w, http.StatusOK, map[string]any{"ok": true, "app": appinfo.AppName, "time": time.Now().Format(time.RFC3339)})
	})
	return rt
}

// closeWithin closes every household file, waiting at most d.
func closeWithin(mgr *store.Manager, d time.Duration) bool {
	done := make(chan struct{})
	go func() {
		mgr.CloseAll()
		close(done)
	}()
	t := time.NewTimer(max(d, 0))
	defer t.Stop()
	select {
	case <-done:
		return true
	case <-t.C:
		return false
	}
}

// envOr returns the environment variable name, or def when it is not set (a
// variable set to "" hides the app it names).
func envOr(name, def string) string {
	if v, ok := os.LookupEnv(name); ok {
		return v
	}
	return def
}

func orNone(url string) string {
	if strings.TrimSpace(url) == "" {
		return "none"
	}
	return url
}

// Package httpx is the small HTTP layer every module registers its routes on
// (same design as SerieX Books and SerieX Payroll).
//
// Household routes live under /api/h/{hid}/... and get a *Ctx with the
// household file already opened; tax-year routes live under
// /api/h/{hid}/y/{year}/... and also get the year, answering 404 when the
// household has no such year. Handlers return an error; *apperr.Error values
// become JSON error responses with the right status.
package httpx

import (
	"bytes"
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log"
	"mime"
	"net"
	"net/http"
	"net/url"
	"reflect"
	"strconv"
	"strings"
	"sync"

	"seriextax/internal/apperr"
	"seriextax/internal/store"
)

// Households opens household files (implemented by *store.Manager).
type Households interface {
	Open(id string) (*store.Household, error)
}

// Router wraps http.ServeMux (Go 1.22 method+pattern routing).
type Router struct {
	Mux        *http.ServeMux
	Households Households
	// Auth, when set, is called for every household and tax-year request
	// before its handler; an error (usually apperr.Auth) rejects the request.
	// SerieX Tax has no sign-in yet (it listens on this computer only), so it
	// is nil; the hook is where a household file password would be checked.
	Auth func(r *http.Request, h *store.Household) error
}

func NewRouter(hs Households) *Router {
	return &Router{Mux: http.NewServeMux(), Households: hs}
}

// HandlerFunc is a plain handler that may return an error.
type HandlerFunc func(w http.ResponseWriter, r *http.Request) error

// Handle registers a route that is not about one opened household, e.g.
// rt.Handle("GET", "/api/households", h).
func (rt *Router) Handle(method, pattern string, h HandlerFunc) {
	rt.Mux.HandleFunc(method+" "+pattern, func(w http.ResponseWriter, r *http.Request) {
		defer recoverPanic(w)
		if err := h(w, r); err != nil {
			WriteError(w, err)
		}
	})
}

// uploadPaths are the paths of the routes that take a file as their body (see Upload).
var uploadPaths sync.Map

// Upload registers a route that takes a file as its body (exact path, no
// wildcards): Guard lets it receive application/octet-stream,
// multipart/form-data, or a body without a type (a browser sends a file of
// unknown type that way), without the JSON size limit. The handler applies
// its own limit.
func (rt *Router) Upload(method, path string, h HandlerFunc) {
	uploadPaths.Store(path, true)
	rt.Handle(method, path, h)
}

func isUploadPath(path string) bool {
	_, ok := uploadPaths.Load(path)
	return ok
}

// Ctx is passed to household and tax-year handlers.
type Ctx struct {
	W           http.ResponseWriter
	R           *http.Request
	HouseholdID string
	H           *store.Household
	Year        int // the tax year of a tax-year route (0 on household routes)
}

// H registers a household route. path is relative to /api/h/{hid}, e.g.
// rt.H("GET", "/years", h). Never use "hid" or "year" as a path wildcard name.
func (rt *Router) H(method, path string, h func(c *Ctx) error) {
	rt.Mux.HandleFunc(method+" /api/h/{hid}"+path, func(w http.ResponseWriter, r *http.Request) {
		defer recoverPanic(w)
		c, err := rt.open(w, r)
		if err == nil {
			err = h(c)
		}
		if err != nil {
			WriteError(w, err)
		}
	})
}

// Y registers a tax-year route. path is relative to /api/h/{hid}/y/{year},
// e.g. rt.Y("GET", "/documents", h). The household must have that year.
func (rt *Router) Y(method, path string, h func(c *Ctx) error) {
	rt.Mux.HandleFunc(method+" /api/h/{hid}/y/{year}"+path, func(w http.ResponseWriter, r *http.Request) {
		defer recoverPanic(w)
		c, err := rt.open(w, r)
		if err == nil {
			c.Year, err = YearParam(r, "year")
		}
		if err == nil {
			var ok bool
			if ok, err = c.H.HasYear(r.Context(), c.Year); err == nil && !ok {
				err = apperr.NotFound("This household has no %d tax year.", c.Year)
			}
		}
		if err == nil {
			err = h(c)
		}
		if err != nil {
			WriteError(w, err)
		}
	})
}

// open opens the household of a household or tax-year route.
func (rt *Router) open(w http.ResponseWriter, r *http.Request) (*Ctx, error) {
	hid := r.PathValue("hid")
	h, err := rt.Households.Open(hid)
	if err != nil {
		return nil, OpenError(err)
	}
	if rt.Auth != nil {
		if err := rt.Auth(r, h); err != nil {
			return nil, err
		}
	}
	return &Ctx{W: w, R: r, HouseholdID: hid, H: h}, nil
}

// YearParam reads a tax year path value ({year}).
func YearParam(r *http.Request, name string) (int, error) {
	s := r.PathValue(name)
	n, err := strconv.Atoi(s)
	if err != nil || len(s) != 4 {
		return 0, apperr.BadRequest("%q is not a tax year.", s)
	}
	return n, nil
}

func (c *Ctx) Context() context.Context { return c.R.Context() }

// JSON writes v with status 200.
func (c *Ctx) JSON(v any) error { return WriteJSON(c.W, http.StatusOK, v) }

// JSONStatus writes v with the given status.
func (c *Ctx) JSONStatus(status int, v any) error { return WriteJSON(c.W, status, v) }

// NoContent writes 204.
func (c *Ctx) NoContent() error {
	c.W.WriteHeader(http.StatusNoContent)
	return nil
}

// Decode reads the JSON request body into v (unknown fields are ignored).
func (c *Ctx) Decode(v any) error { return DecodeJSON(c.R, v) }

// idWords names the records of the integer path values in messages.
var idWords = map[string]string{"did": "document", "sid": "plan"}

// ID returns a positive integer path value ({did}, {sid}, ...).
func (c *Ctx) ID(name string) (int64, error) {
	s := c.R.PathValue(name)
	n, err := strconv.ParseInt(s, 10, 64)
	if err != nil || n <= 0 {
		what := idWords[name]
		if what == "" {
			what = "record"
		}
		return 0, apperr.BadRequest("%q is not a valid %s number.", s, what)
	}
	return n, nil
}

// Q returns a query string value.
func (c *Ctx) Q(name string) string { return c.R.URL.Query().Get(name) }

// QInt returns an integer query value (0 when missing or invalid).
func (c *Ctx) QInt(name string) int64 {
	n, _ := strconv.ParseInt(c.R.URL.Query().Get(name), 10, 64)
	return n
}

// QBool is true for "1", "true", "yes".
func (c *Ctx) QBool(name string) bool {
	switch strings.ToLower(c.R.URL.Query().Get(name)) {
	case "1", "true", "yes":
		return true
	}
	return false
}

// Force is true when the client confirmed a Yes/No question (?force=1).
func (c *Ctx) Force() bool { return c.QBool("force") }

// Write runs fn in a write transaction of the household (see store.Household.Write).
func (c *Ctx) Write(fn func(tx *sql.Tx) error) error {
	return c.H.Write(c.Context(), c.Year, fn)
}

// ---------------------------------------------------------------------------

// WriteJSON writes v as the JSON answer. It encodes v first, so a value that
// cannot be encoded gives a proper 500 answer instead of a cut-off body.
func WriteJSON(w http.ResponseWriter, status int, v any) error {
	var buf bytes.Buffer
	if v != nil {
		if err := json.NewEncoder(&buf).Encode(v); err != nil {
			if status < 400 {
				writeInternal(w, "encode answer: "+err.Error())
				return nil
			}
			buf.Reset()
			buf.WriteString(`{"code":"internal","error":"Something went wrong."}` + "\n")
		}
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	if v == nil {
		return nil
	}
	// Once headers are sent the answer cannot be replaced. A disconnected
	// reader is a transport failure, not a second internal-error response.
	_, _ = w.Write(buf.Bytes())
	return nil
}

// MaxJSONBody is the largest JSON request body accepted (see Guard and DecodeJSON).
const MaxJSONBody = 8 << 20

// requireJSON refuses a request body that is not sent as JSON
// (Content-Type: application/json).
func requireJSON(r *http.Request) error {
	mt, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if mt != "application/json" {
		return apperr.New(http.StatusUnsupportedMediaType, apperr.CodeValidation,
			"Send the request as JSON (Content-Type: application/json).")
	}
	return nil
}

// DecodeJSON reads the JSON request body into v (unknown fields are ignored).
// The body must be sent with Content-Type: application/json and be at most
// MaxJSONBody bytes.
func DecodeJSON(r *http.Request, v any) error {
	if r.Body == nil || r.Body == http.NoBody {
		return apperr.BadRequest("The request has no content.")
	}
	if err := requireJSON(r); err != nil {
		return err
	}
	dec := json.NewDecoder(http.MaxBytesReader(nil, r.Body, MaxJSONBody))
	if err := dec.Decode(v); err != nil {
		return BodyError(err)
	}
	return nil
}

// ReadJSONBody returns the raw JSON request body (for handlers that look at
// which fields were sent). Like DecodeJSON it requires Content-Type:
// application/json; bodies larger than limit bytes are refused.
func ReadJSONBody(r *http.Request, limit int64) ([]byte, error) {
	if r.Body == nil || r.Body == http.NoBody {
		return nil, apperr.BadRequest("The request has no content.")
	}
	if err := requireJSON(r); err != nil {
		return nil, err
	}
	if limit <= 0 || limit > MaxJSONBody {
		limit = MaxJSONBody
	}
	b, err := io.ReadAll(http.MaxBytesReader(nil, r.Body, limit))
	if err != nil {
		return nil, BodyError(err)
	}
	return b, nil
}

// BodyError turns an error from reading or decoding a JSON request body into
// a plain message (never the raw Go decoder text).
func BodyError(err error) error {
	var mbe *http.MaxBytesError
	var se *json.SyntaxError
	var te *json.UnmarshalTypeError
	switch {
	case errors.As(err, &mbe):
		limit := mbe.Limit >> 20
		if limit < 1 {
			limit = 1
		}
		return apperr.New(http.StatusRequestEntityTooLarge, apperr.CodeValidation, "The request is too large (%d MB maximum).", limit)
	case errors.Is(err, io.EOF), errors.Is(err, io.ErrUnexpectedEOF):
		return apperr.BadRequest("The request has no content or is incomplete.")
	case errors.As(err, &se):
		return apperr.BadRequest("The request is not valid JSON.")
	case errors.As(err, &te):
		field := te.Field
		if field == "" {
			return apperr.BadRequest("The request contains a value of the wrong kind.")
		}
		return apperr.Validation(field, "The value of %s must be %s.", field, kindWords(te.Type))
	}
	if e := apperr.As(err); e != nil {
		return e
	}
	return apperr.BadRequest("The request could not be read.")
}

// kindWords names the kind of value a request field takes, in plain words
// (never a Go type name).
func kindWords(t reflect.Type) string {
	if t == nil {
		return "another kind of value"
	}
	for t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	switch t.Kind() {
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64,
		reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		return "a whole number"
	case reflect.Float32, reflect.Float64:
		return "a number"
	case reflect.String:
		return "text"
	case reflect.Bool:
		return "true or false"
	case reflect.Slice, reflect.Array:
		return "a list"
	case reflect.Map, reflect.Struct:
		return "an object ({...})"
	}
	return "another kind of value"
}

// OpenError is the answer when a household file could not be opened: "not
// found" when it does not exist, a plain explanation for the known cases,
// otherwise a plain message with a reference (the detail is logged, never sent).
func OpenError(err error) error {
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return apperr.NotFound("This household is not in the list of households (it may have been deleted).")
	case errors.Is(err, store.ErrNotHousehold), errors.Is(err, store.ErrNewerVersion), errors.Is(err, store.ErrReplacing),
		errors.Is(err, store.ErrForeignCode):
		return apperr.Conflict("%s", store.OpenErrorText(err))
	}
	ref := logInternal("open household file: " + err.Error())
	return apperr.Conflict("The household file could not be opened (ref %s). It may be damaged; restore it from a backup.", ref)
}

// WriteError converts err into a JSON error response.
func WriteError(w http.ResponseWriter, err error) {
	if e := apperr.As(err); e != nil {
		status := e.Status
		if status == 0 {
			status = http.StatusBadRequest
		}
		WriteJSON(w, status, e)
		return
	}
	if errors.Is(err, sql.ErrNoRows) {
		WriteJSON(w, http.StatusNotFound, &apperr.Error{Code: apperr.CodeNotFound, Message: "Record not found."})
		return
	}
	msg := err.Error()
	if strings.Contains(msg, "FOREIGN KEY constraint failed") {
		WriteJSON(w, http.StatusConflict, &apperr.Error{Code: apperr.CodeConflict, Message: "This record is used elsewhere and cannot be changed this way."})
		return
	}
	if strings.Contains(msg, "sql: database is closed") {
		// the household was deleted or restored from a backup while this request ran
		WriteJSON(w, http.StatusConflict, &apperr.Error{Code: apperr.CodeConflict,
			Message: "This household was closed while your request ran (it was deleted or restored from a backup). Open it again and repeat what you did."})
		return
	}
	var mbe *http.MaxBytesError
	if errors.As(err, &mbe) {
		WriteError(w, BodyError(err))
		return
	}
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		// The browser gave up on the request (window closed while loading): nobody reads
		// the answer, so do not log it as an internal error.
		WriteJSON(w, 499, &apperr.Error{Code: "canceled", Message: "The request was canceled."})
		return
	}
	writeInternal(w, msg)
}

// logInternal logs detail with a new short reference and returns the reference.
func logInternal(detail string) string {
	b := make([]byte, 3)
	rand.Read(b)
	ref := strings.ToUpper(hex.EncodeToString(b))
	log.Printf("internal error [ref %s]: %s", ref, detail)
	return ref
}

func internalMessage(ref, detail string) string {
	low := strings.ToLower(detail)
	switch {
	case strings.Contains(low, "integer overflow"):
		return fmt.Sprintf("A number is too large to be stored (ref %s).", ref)
	case strings.Contains(low, "no such table"), strings.Contains(low, "no such column"),
		strings.Contains(low, "malformed"), strings.Contains(low, "not a database"):
		return fmt.Sprintf("The household file is damaged or incomplete (ref %s). Restore it from a backup.", ref)
	case strings.Contains(low, "database is locked"), strings.Contains(low, "busy"):
		return fmt.Sprintf("The household file is busy (ref %s). Wait a moment and try again.", ref)
	case strings.Contains(low, "disk is full"), strings.Contains(low, "no space left"):
		return fmt.Sprintf("There is not enough free disk space to save (ref %s). Free some space and try again.", ref)
	}
	return fmt.Sprintf("Something went wrong (ref %s). Try again; if it keeps happening, restart SerieX Tax.", ref)
}

// writeInternal logs an unexpected error with a short reference and sends a
// plain message (never the raw database or Go error) to the client.
func writeInternal(w http.ResponseWriter, detail string) {
	msg := internalMessage(logInternal(detail), detail)
	WriteJSON(w, http.StatusInternalServerError, &apperr.Error{Code: apperr.CodeInternal, Message: msg})
}

func recoverPanic(w http.ResponseWriter) {
	if p := recover(); p != nil {
		writeInternal(w, fmt.Sprintf("panic: %v", p))
	}
}

// ---------------------------------------------------------------------------
// Request guard (cross-site requests, DNS rebinding, framing, body size)

// HostAllowed reports whether a Host header names this server: an IP address
// (any port), "localhost" or a name ending in ".localhost", or one of extra.
// Other names are refused so that a web page whose domain is re-pointed to
// this computer (DNS rebinding) cannot read or change the household files.
func HostAllowed(host string, extra []string) bool {
	h := host
	if hh, _, err := net.SplitHostPort(host); err == nil {
		h = hh
	}
	h = strings.ToLower(strings.TrimSuffix(strings.Trim(h, "[]"), "."))
	if h == "" {
		return false
	}
	if h == "localhost" || strings.HasSuffix(h, ".localhost") || net.ParseIP(h) != nil {
		return true
	}
	for _, x := range extra {
		if strings.EqualFold(strings.TrimSpace(x), h) {
			return true
		}
	}
	return false
}

// FromThisComputer reports whether a request comes from this computer (a
// loopback address). It is false only when the server was started with -host
// to listen on the network and another computer sends the request.
func FromThisComputer(r *http.Request) bool {
	h, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		h = r.RemoteAddr
	}
	ip := net.ParseIP(strings.Trim(h, "[]"))
	return ip != nil && ip.IsLoopback()
}

// IsLoopbackHost reports whether a -host value listens only on this computer
// ("127.0.0.1", "::1", "localhost").
func IsLoopbackHost(host string) bool {
	h := strings.ToLower(strings.Trim(strings.TrimSpace(host), "[]"))
	if h == "localhost" {
		return true
	}
	ip := net.ParseIP(h)
	return ip != nil && ip.IsLoopback()
}

// sameOrigin reports whether an Origin header names the host the request was sent to.
func sameOrigin(origin string, r *http.Request) bool {
	u, err := url.Parse(origin)
	if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") {
		return false
	}
	return strings.EqualFold(u.Host, r.Host)
}

func refuse(w http.ResponseWriter, status int, msg string) {
	WriteJSON(w, status, &apperr.Error{Code: apperr.CodeForbidden, Message: msg})
}

// Guard protects the API from other web pages: it refuses unknown Host names
// (DNS rebinding), every API request sent by another web site, even a read
// (cross-site request forgery: household files hold Social Security
// numbers), and request bodies that are not JSON, except a file sent to a
// route registered with Upload; JSON bodies are limited to MaxJSONBody. It
// also forbids showing the app inside another page's frame. The pages
// themselves may still be opened from a link on another site. Programs
// calling the API directly (no Origin / Sec-Fetch-Site headers) are not
// affected.
func Guard(h http.Handler, extraHosts []string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hd := w.Header()
		hd.Set("X-Frame-Options", "DENY")
		hd.Set("Content-Security-Policy", "frame-ancestors 'none'")
		hd.Set("X-Content-Type-Options", "nosniff")
		hd.Set("Referrer-Policy", "same-origin")
		if !HostAllowed(r.Host, extraHosts) {
			refuse(w, http.StatusForbidden, "This address is not allowed. Open SerieX Tax at http://127.0.0.1 or http://localhost.")
			return
		}
		origin := r.Header.Get("Origin")
		site := strings.ToLower(r.Header.Get("Sec-Fetch-Site"))
		// sent by a page of another web site (a browser sets these headers itself)
		crossSite := (origin != "" && !sameOrigin(origin, r)) || (site != "" && site != "same-origin" && site != "none")
		switch r.Method {
		case http.MethodGet, http.MethodHead, http.MethodOptions:
			if crossSite && strings.HasPrefix(r.URL.Path, "/api/") {
				refuse(w, http.StatusForbidden, "Requests from other web pages are not allowed.")
				return
			}
			h.ServeHTTP(w, r)
			return
		}
		if crossSite {
			refuse(w, http.StatusForbidden, "Requests from other web pages are not allowed.")
			return
		}
		if r.ContentLength != 0 && r.Body != nil && r.Body != http.NoBody {
			ct := r.Header.Get("Content-Type")
			mt, _, _ := mime.ParseMediaType(ct)
			switch {
			case mt == "application/json":
				r.Body = http.MaxBytesReader(w, r.Body, MaxJSONBody)
			case isUploadPath(r.URL.Path) && (mt == "application/octet-stream" || mt == "multipart/form-data" || ct == ""):
				// a file for a route that takes one: the route sets its own limit
			case ct == "" && origin == "" && site == "":
				// a program without a browser that did not set a type (the
				// handlers that read a body still require JSON)
				r.Body = http.MaxBytesReader(w, r.Body, MaxJSONBody)
			default:
				WriteJSON(w, http.StatusUnsupportedMediaType, &apperr.Error{Code: apperr.CodeValidation,
					Message: "Send the request as JSON (Content-Type: application/json), or a household file as application/octet-stream."})
				return
			}
		}
		h.ServeHTTP(w, r)
	})
}

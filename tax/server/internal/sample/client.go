package sample

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
)

// Client sends requests to the SerieX Tax HTTP API: the same JSON requests the
// browser sends, so the sample household passes the same request guard,
// validator, rev checks and store as a household typed in by hand.
type Client struct {
	base string
	send func(*http.Request) (*http.Response, error)
}

// InProcess returns a client whose requests h serves in this process, as if
// they came from a browser on this computer. The sample routes use it with
// the server's own household routes.
func InProcess(h http.Handler) *Client {
	return &Client{base: "http://127.0.0.1", send: func(r *http.Request) (*http.Response, error) {
		r.RemoteAddr = "127.0.0.1:0"
		r.RequestURI = r.URL.RequestURI()
		w := &recorder{header: http.Header{}}
		h.ServeHTTP(w, r)
		if w.status == 0 {
			w.status = http.StatusOK
		}
		return &http.Response{StatusCode: w.status, Header: w.header, Body: io.NopCloser(&w.body), Request: r}, nil
	}}
}

// Remote returns a client for a running server, for example
// Remote("http://127.0.0.1:8070", nil). A nil hc means http.DefaultClient.
func Remote(base string, hc *http.Client) *Client {
	if hc == nil {
		hc = http.DefaultClient
	}
	return &Client{base: strings.TrimRight(base, "/"), send: hc.Do}
}

// recorder keeps the answer of a request served in this process.
type recorder struct {
	header http.Header
	status int
	body   bytes.Buffer
}

func (w *recorder) Header() http.Header { return w.header }

func (w *recorder) WriteHeader(status int) {
	if w.status == 0 {
		w.status = status
	}
}

func (w *recorder) Write(b []byte) (int, error) {
	if w.status == 0 {
		w.status = http.StatusOK
	}
	return w.body.Write(b)
}

// APIError is an error answer of the API: {"code", "error", "field"} with its
// HTTP status.
type APIError struct {
	Method, Path string
	Status       int
	Code         string
	Field        string
	Message      string
}

func (e *APIError) Error() string {
	field := ""
	if e.Field != "" {
		field = " (field " + e.Field + ")"
	}
	return fmt.Sprintf("%s %s answered %d %s%s: %s", e.Method, e.Path, e.Status, e.Code, field, e.Message)
}

// IsStatus reports whether err is an API answer with one of the statuses.
func IsStatus(err error, statuses ...int) bool {
	var ae *APIError
	if !errors.As(err, &ae) {
		return false
	}
	for _, s := range statuses {
		if ae.Status == s {
			return true
		}
	}
	return false
}

// Do sends one request. in, when not nil, is sent as the JSON body; a 2xx
// answer is decoded into out when out is not nil; any other answer is an
// *APIError.
func (c *Client) Do(ctx context.Context, method, path string, in, out any) error {
	var body io.Reader = http.NoBody
	if in != nil {
		b, err := json.Marshal(in)
		if err != nil {
			return fmt.Errorf("%s %s: encode the request: %w", method, path, err)
		}
		body = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.base+path, body)
	if err != nil {
		return fmt.Errorf("%s %s: %w", method, path, err)
	}
	if in != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	req.Header.Set("Accept", "application/json")
	resp, err := c.send(req)
	if err != nil {
		return fmt.Errorf("%s %s: %w", method, path, err)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 64<<20))
	if err != nil {
		return fmt.Errorf("%s %s: read the answer: %w", method, path, err)
	}
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		ae := &APIError{Method: method, Path: path, Status: resp.StatusCode}
		var e struct {
			Code    string `json:"code"`
			Message string `json:"error"`
			Field   string `json:"field"`
		}
		if json.Unmarshal(data, &e) == nil {
			ae.Code, ae.Message, ae.Field = e.Code, e.Message, e.Field
		}
		if ae.Message == "" {
			ae.Message = strings.TrimSpace(string(data))
		}
		return ae
	}
	if out == nil || len(data) == 0 {
		return nil
	}
	if err := json.Unmarshal(data, out); err != nil {
		return fmt.Errorf("%s %s: read the answer: %w", method, path, err)
	}
	return nil
}

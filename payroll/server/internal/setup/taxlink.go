package setup

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"time"
)

var taxURL string

// SetTaxURL configures the companion address before the server starts serving requests.
func SetTaxURL(base string) { taxURL = strings.TrimRight(strings.TrimSpace(base), "/") }
func pingTax(ctx context.Context) bool {
	if taxURL == "" {
		return false
	}
	ctx, cancel := context.WithTimeout(ctx, time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, taxURL+"/api/health", nil)
	if err != nil {
		return false
	}
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.Proxy = nil
	defer transport.CloseIdleConnections()
	res, err := (&http.Client{Timeout: time.Second, Transport: transport}).Do(req)
	if err != nil {
		return false
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return false
	}
	var body struct {
		OK  bool   `json:"ok"`
		App string `json:"app"`
	}
	return json.NewDecoder(http.MaxBytesReader(nil, res.Body, 64<<10)).Decode(&body) == nil && body.OK && strings.Contains(strings.ToLower(body.App), "tax")
}

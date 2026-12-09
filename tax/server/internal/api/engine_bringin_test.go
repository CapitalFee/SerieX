package api

import (
	"seriextax/internal/engine"
	"testing"
)

// These use the actual guarded API, household files and calculator. With no
// source apps configured, bring-in must remain useful and never answer501.
func TestBringInRoutesUnavailableAndValidation(t *testing.T) {
	s := newEngServer(t)
	hid := s.enterFerrante()
	base := "/api/h/" + hid + "/y/2026"
	var sources engine.BringInSources
	s.expect(s.call("GET", base+"/bring-in", nil), 200, &sources)
	if sources.Year != 2026 || sources.Payroll.Reachable || sources.Books.Reachable || sources.Payroll.Message == "" || sources.Books.Message == "" {
		t.Fatalf("sources %+v", sources)
	}
	s.expectError(s.call("POST", base+"/bring-in", map[string]any{}), 400, "validation", "ref")
	s.expectError(s.call("POST", base+"/bring-in", map[string]any{"ref": "payroll:company:1:2025", "person": "taxpayer"}), 400, "validation", "ref")
	s.expectError(s.call("POST", base+"/bring-in", map[string]any{"ref": "payroll:company:1:2026", "person": "joint"}), 400, "validation", "person")
	s.expectError(s.call("POST", base+"/bring-in/refresh", map[string]any{}), 400, "validation", "document")
	s.expectError(s.call("POST", base+"/bring-in/refresh", map[string]any{"document": 99999}), 404, "not_found", "")
	s.expectError(s.call("POST", base+"/bring-in", map[string]any{"ref": "payroll:company:1:2026", "person": "taxpayer"}), 409, "conflict", "")
}

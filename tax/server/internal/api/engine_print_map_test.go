package api

import (
	"testing"
	"time"

	"seriextax/internal/engine"
)

// Drive the map over real HTTP, through the same guarded router as the app.
func TestPrintPreviewMapRoute(t *testing.T) {
	s, _ := newPrintServer(t, time.Date(2026, 11, 1, 10, 0, 0, 0, time.Local))
	hid := s.enterFerrante()
	y := "/api/h/" + hid + "/y/2026"
	req := map[string]any{"file": "irs", "copy": "final", "remember": true,
		"identity": map[string]any{"people": []map[string]any{{"person": "taxpayer", "ssn": "123-45-6789"}}}}
	a := s.call("POST", y+"/print/preview/map", req)
	var m engine.PreviewMap
	s.expect(a, 200, &m)
	if a.header.Get("Cache-Control") != "no-store" || len(m.Pages) < 2 || m.Pages[0].Form != "f1040" {
		t.Fatalf("map response headers %v, pages %+v", a.header, m.Pages)
	}
	found := false
	for _, box := range m.Pages[0].Boxes {
		if box.Ref == "f1040:1a" && box.Text == "214,880" && box.Family == "wages" {
			found = true
		}
	}
	if !found {
		t.Error("wages missing from first page")
	}
	var copies []engine.SavedCopy
	s.expect(s.call("GET", y+"/print/copies", nil), 200, &copies)
	if len(copies) != 0 {
		t.Error("preview map recorded a saved PDF")
	}
	var identity engine.RememberedIdentity
	s.expect(s.call("GET", "/api/h/"+hid+"/identity", nil), 200, &identity)
	if identity.Remembered {
		t.Error("preview map remembered request identity")
	}
	s.expectError(s.call("POST", y+"/print/preview/map", map[string]any{"file": "unknown", "copy": "draft"}), 400, "validation", "file")
}

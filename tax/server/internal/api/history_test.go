package api

import (
	"strconv"
	"testing"
	"time"

	"seriextax/internal/store"
)

// These requests use the actual HTTP server, file store and model validator.
func TestHistoryRestoreRoutes(t *testing.T) {
	s, _ := newPrintServer(t, time.Date(2026, 11, 1, 10, 0, 0, 0, time.Local))
	hid := s.enterFerrante()
	y := "/api/h/" + hid + "/y/2026"
	var docs []store.Document
	s.expect(s.call("GET", y+"/documents", nil), 200, &docs)
	doc := docs[0]
	path := y + "/documents/" + strconv.FormatInt(doc.ID, 10)
	s.expectError(s.call("DELETE", path+"?rev="+strconv.FormatInt(doc.Rev+1, 10), nil), 409, "conflict", "rev")
	s.expectError(s.call("DELETE", path+"?rev=", nil), 400, "validation", "rev")
	s.expectError(s.call("DELETE", path+"?rev=1&rev=2", nil), 400, "validation", "rev")
	s.expect(s.call("DELETE", path+"?rev="+strconv.FormatInt(doc.Rev, 10), nil), 204, nil)
	bad := doc
	bad.Owner = "joint"
	s.expectError(s.call("POST", y+"/history/restore", map[string]any{"kind": "document", "record": bad}), 400, "invalid", "owner")
	var restored store.Document
	s.expect(s.call("POST", y+"/history/restore", map[string]any{"kind": "document", "record": doc}), 201, &restored)
	if restored.ID != doc.ID || restored.Sort != doc.Sort || restored.Rev <= doc.Rev || string(restored.Data) != string(doc.Data) {
		t.Fatalf("restored %+v; original %+v", restored, doc)
	}
	s.expectError(s.call("POST", y+"/history/restore", map[string]any{"kind": "document", "record": doc}), 409, "conflict", "rev")
	s.expectError(s.call("POST", y+"/history/restore", map[string]any{"kind": "other", "record": doc}), 400, "validation", "kind")
	s.expectError(s.call("POST", y+"/history/restore", map[string]any{"kind": "document", "record": map[string]any{"id": doc.ID, "year": 2026, "unknown": "not accepted"}}), 400, "validation", "record")
	var plan store.Scenario
	s.expect(s.call("POST", y+"/scenarios", map[string]any{"name": "History plan", "data": map[string]any{"strategies": []any{}, "notes": ""}}), 201, &plan)
	planPath := y + "/scenarios/" + strconv.FormatInt(plan.ID, 10)
	s.expectError(s.call("DELETE", planPath+"?rev="+strconv.FormatInt(plan.Rev+1, 10), nil), 409, "conflict", "rev")
	s.expect(s.call("DELETE", planPath+"?rev="+strconv.FormatInt(plan.Rev, 10), nil), 204, nil)
	var restoredPlan store.Scenario
	s.expect(s.call("POST", y+"/history/restore", map[string]any{"kind": "plan", "record": plan}), 201, &restoredPlan)
	if restoredPlan.ID != plan.ID || restoredPlan.Rev <= plan.Rev {
		t.Fatalf("restored plan %+v; original %+v", restoredPlan, plan)
	}
}

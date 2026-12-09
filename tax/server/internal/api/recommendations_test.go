package api

import (
	"testing"

	"seriextax/internal/recommendations"
	"seriextax/internal/store"
)

func TestOptionalRecommendationsAndAnswerConflicts(t *testing.T) {
	s := newEngServer(t)
	var hh store.Summary
	s.expect(s.call("POST", "/api/households/sample", map[string]any{}), 201, &hh)
	y := "/api/h/" + hh.ID + "/y/2026"
	var result recommendations.Result
	s.expect(s.call("GET", y+"/recommendations", nil), 200, &result)
	if len(result.Matches) == 0 {
		t.Fatal("sample should have automatic matches before the interview")
	}
	for _, m := range result.Matches {
		if m.Topic.Title == "" || len(m.Topic.Tools) == 0 {
			t.Fatal("unlinked recommendation", m)
		}
	}
	update := func(id, old, v string, code int) {
		s.expect(s.call("PUT", y+"/recommendations/answers/"+id, map[string]string{"previous": old, "answer": v}), code, nil)
	}
	update("activity-business", "", "Yes", 200)
	update("family-role", "", "My parent or grandparent", 200)
	update("family-role", "", "My child", 409)
	update("entity-move", "", "New corporation", 400)
	update("profit-use", "", "Made-up value", 400)
	s.expect(s.call("GET", y+"/recommendations", nil), 200, &result)
	found := false
	for _, m := range result.Matches {
		if m.ID == "family-adult" {
			found = true
		}
	}
	if !found {
		t.Fatal("updated family recommendation missing")
	}
	update("family-role", "My parent or grandparent", "No family role", 200)
	update("activity-business", "Yes", "", 200)
	s.expect(s.call("GET", y+"/recommendations", nil), 200, &result)
	for _, m := range result.Matches {
		if m.ID == "family-adult" || m.ID == "family-child" {
			t.Fatal("recommendation persisted after clearing activity")
		}
	}
}

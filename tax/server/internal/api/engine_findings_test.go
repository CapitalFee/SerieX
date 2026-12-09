package api

// The findings routes through real HTTP requests to the real router, behind
// the request guard (helpers in engine_routes_test.go): the household is
// entered through the API, the findings come inside the year's result, and
// decisions are saved and undone by the finding's stable id.

import (
	"encoding/json"
	"net/url"
	"strings"
	"testing"

	"seriextax/internal/engine"
)

func findingIn(res engine.YearResult, id string) *engine.Finding {
	for i := range res.Findings {
		if res.Findings[i].ID == id {
			return &res.Findings[i]
		}
	}
	return nil
}

func TestFindingDecisionRoutes(t *testing.T) {
	s := newEngServer(t)
	hid := s.enterFerrante()
	y := "/api/h/" + hid + "/y/2026"
	var doc struct{ ID int64 }
	s.expect(s.call("POST", y+"/documents", map[string]any{"kind": "1099r", "label": "1099-R Meridian IRA", "owner": "spouse",
		"data": engRaw(`{"status":"paper","issuerName":"Meridian Brokerage","box1":800000,"taxableNotDetermined":true,"box4":80000,"box7":["7"],"iraSepSimple":true}`)}), 201, &doc)

	var res engine.YearResult
	s.expect(s.call("GET", y+"/result", nil), 200, &res)
	if len(res.Pending) != 0 {
		t.Errorf("pending %v: the findings hook is not registered", res.Pending)
	}
	d06 := "D06:doc:" + jsonNum(doc.ID)
	f := findingIn(res, d06)
	if f == nil || f.Kind != "check" || f.Title != "Is all of Maria's $8,000 IRA payout taxable?" || f.AtStake <= 0 || !f.Blocks ||
		!strings.HasPrefix(f.Why, "We count all of it until you answer. Up to $") {
		t.Fatalf("D06 %+v", f)
	}
	var d01 string
	for _, g := range res.Findings {
		if g.Code == "D01" {
			d01 = g.ID
		}
	}
	open := res.Counts.Open
	if d01 == "" || res.Counts.Fix != 2 || res.Counts.Blocking != 4 || open != len(res.Findings) || !strings.HasSuffix(res.Counts.Words, " findings · 2 to fix") {
		t.Errorf("findings %+v counts %+v", res.Findings, res.Counts)
	}

	// mark it checked: the id travels escaped, as the web client sends it
	path := y + "/findings/" + encodeComponent(d06) + "/decision"
	if !strings.Contains(path, "%3A") {
		t.Fatalf("path %s is not escaped", path)
	}
	var d engine.Decision
	s.expect(s.call("PUT", path, map[string]any{"status": "checked", "note": "Maria never put after-tax money in."}), 200, &d)
	if d.Status != "checked" || d.Note != "Maria never put after-tax money in." || !strings.HasPrefix(d.At, "2026-11-01T") {
		t.Errorf("decision %+v", d)
	}
	s.expect(s.call("GET", y+"/result", nil), 200, &res)
	if f := findingIn(res, d06); f == nil || f.Decision == nil || *f.Decision != d || f.Blocks {
		t.Errorf("decided D06 %+v", f)
	}
	if res.Counts.Checked != 1 || res.Counts.Open != open-1 || res.Counts.Blocking != 3 || !strings.HasSuffix(res.Counts.Words, " findings · 2 to fix") {
		t.Errorf("counts %+v", res.Counts)
	}
	var box engine.YearBox
	s.expect(s.call("GET", y+"/result/box", nil), 200, &box)
	if box.Counts != res.Counts {
		t.Errorf("box counts %+v", box.Counts)
	}
	var sec struct{ Data json.RawMessage }
	s.expect(s.call("GET", y+"/sections/review", nil), 200, &sec)
	if !strings.Contains(string(sec.Data), `"`+d06+`":{"status":"checked","note":"Maria never put after-tax money in.","at":"`+d.At+`"}`) {
		t.Errorf("review section %s", sec.Data)
	}
	// the same id unescaped works too
	s.expect(s.call("PUT", y+"/findings/"+d06+"/decision", map[string]any{"status": "checked", "note": "Asked the bank."}), 200, &d)

	// refusals
	s.expectError(s.call("PUT", y+"/findings/"+encodeComponent(d01)+"/decision", map[string]any{"status": "checked", "note": "x"}), 400, "validation", "status")
	s.expectError(s.call("PUT", y+"/findings/Q01:digitalAssets/decision", map[string]any{"status": "dismissed"}), 400, "validation", "status")
	s.expectError(s.call("PUT", path, map[string]any{"status": "checked", "note": ""}), 400, "validation", "note")
	s.expectError(s.call("PUT", path, map[string]any{"status": "dismissed"}), 400, "validation", "status")
	s.expectError(s.call("PUT", path, map[string]any{"status": "done", "note": "x"}), 400, "validation", "status")
	s.expectError(s.call("PUT", path, map[string]any{"status": "checked", "note": strings.Repeat("x", 201)}), 400, "validation", "note")
	s.expectError(s.call("PUT", y+"/findings/D06:doc:999/decision", map[string]any{"status": "checked", "note": "x"}), 404, "not_found", "")
	s.expectError(s.call("PUT", y+"/findings/a%20b/decision", map[string]any{"status": "checked", "note": "x"}), 400, "validation", "id")
	s.expectError(s.call("PUT", "/api/h/"+hid+"/y/2025/findings/"+encodeComponent(d06)+"/decision", map[string]any{"status": "checked", "note": "x"}), 404, "not_found", "")
	s.expectError(s.call("PUT", "/api/h/nosuchhouse/y/2026/findings/"+encodeComponent(d06)+"/decision", map[string]any{"status": "checked", "note": "x"}), 404, "not_found", "")
	if a := s.call("PUT", path, nil); a.status != 400 {
		t.Errorf("no body: %d %s", a.status, a.body)
	}

	// undo, and undo again
	s.expect(s.call("DELETE", path, nil), 204, nil)
	s.expect(s.call("DELETE", path, nil), 204, nil)
	s.expectError(s.call("DELETE", y+"/findings/a%20b/decision", nil), 400, "validation", "id")
	var undone engine.YearResult // a fresh value: decoding keeps fields the answer leaves out
	s.expect(s.call("GET", y+"/result", nil), 200, &undone)
	if f := findingIn(undone, d06); f == nil || f.Decision != nil || !f.Blocks || undone.Counts.Checked != 0 {
		t.Errorf("undone D06 %+v counts %+v", f, undone.Counts)
	}
}

func jsonNum(n int64) string {
	b, _ := json.Marshal(n)
	return string(b)
}

// encodeComponent escapes a path part the way the web client does
// (encodeURIComponent): a colon becomes %3A.
func encodeComponent(s string) string { return strings.ReplaceAll(url.QueryEscape(s), "+", "%20") }

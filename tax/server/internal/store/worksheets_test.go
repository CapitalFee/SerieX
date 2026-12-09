package store

import (
	"context"
	"path/filepath"
	"testing"

	"seriextax/internal/strategytools"
)

func TestWorksheetSnapshotAndIsolation(t *testing.T) {
	ctx := context.Background()
	m, err := NewManager(filepath.Join(t.TempDir(), "households"))
	if err != nil {
		t.Fatal(err)
	}
	defer m.CloseAll()
	id, err := m.Create(ctx, "Household", 2026, KindReturn)
	if err != nil {
		t.Fatal(err)
	}
	h, err := m.Open(id)
	if err != nil {
		t.Fatal(err)
	}
	w := Worksheet{ID: "tool-1", Tool: "accountable-policy", Name: "Policy draft", Origin: "Accountable reimbursements", Input: strategytools.Input{Values: map[string]string{"employer": "Studio"}}}
	w, err = h.SaveWorksheet(ctx, 2026, w)
	if err != nil {
		t.Fatal(err)
	}
	draft := w
	w.Generate = true
	if _, err = h.SaveWorksheet(ctx, 2026, w); err == nil {
		t.Fatal("generated incomplete policy")
	}
	for k, v := range map[string]string{"effective": "2026-05-01", "employees": "Employees", "expenses": "Travel", "approver": "Treasurer", "submit": "Office"} {
		w.Input.Values[k] = v
	}
	w, err = h.SaveWorksheet(ctx, 2026, w)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = h.SaveWorksheet(ctx, 2026, draft); err == nil {
		t.Fatal("stale worksheet overwrote newer version")
	}
	retry := w
	retry.Rev = 0
	again, err := h.SaveWorksheet(ctx, 2026, retry)
	if err != nil || again.Rev != w.Rev {
		t.Fatal("Retried creation should return original worksheet", err)
	}
	got, err := h.Worksheet(ctx, 2026, w.ID)
	if err != nil || got.Report == nil || got.Report.Title != "Studio accountable reimbursement plan" || got.Origin != w.Origin {
		t.Fatalf("lost report: %+v %v", got, err)
	}
	if _, err = h.Worksheet(ctx, 2025, w.ID); err == nil {
		t.Fatal("year scope")
	}
	backup, err := m.BackUp(ctx, id, ReasonManual)
	if err != nil {
		t.Fatal(err)
	}
	restoredID, err := m.RestoreBackupAsNew(ctx, id, backup.ID, "Restored household")
	if err != nil {
		t.Fatal(err)
	}
	restored, err := m.Open(restoredID)
	if err != nil {
		t.Fatal(err)
	}
	recovered, err := restored.Worksheet(ctx, 2026, w.ID)
	if err != nil || recovered.Report == nil || recovered.Report.Title != got.Report.Title || recovered.Input.Rows == nil {
		t.Fatal("Generated policy did not survive backup and restore", err)
	}
	sheets, err := h.Worksheets(ctx, 2026)
	if err != nil || len(sheets) != 1 {
		t.Fatalf("worksheets: %v %v", sheets, err)
	}
}

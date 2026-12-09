package engine

import (
	"context"
	"encoding/json"
	"testing"

	"seriextax/internal/model"
)

func TestPreparerSavedReturnAndUndo(t *testing.T) {
	ctx := context.Background()
	mgr := newStore(t)
	h := newFerrante(t, mgr)
	e := New(mgr, Options{})
	base, err := e.Year(ctx, h, 2026, nil)
	if err != nil {
		t.Fatal(err)
	}
	value := base.Totals.Tax + 1000
	got, err := e.TypeOver(ctx, h, 2026, "f1040:16", OverrideRequest{Value: value, Reason: "Checked against the corrected statement"})
	if err != nil {
		t.Fatal(err)
	}
	if got.Totals.Tax != value || got.Totals.TotalTax != base.Totals.TotalTax+1000 || got.Totals.Owed-got.Totals.Refund != base.Totals.Owed-base.Totals.Refund+1000 {
		t.Fatalf("downstream return didn't change: %+v", got.Totals)
	}
	if len(got.TypedOver) != 1 || got.TypedOver[0].Figured != base.Totals.Tax || got.TypedOver[0].Value != value {
		t.Fatalf("original/effective amount missing: %+v", got.TypedOver)
	}
	marked := false
	for _, f := range got.Forms {
		for _, line := range f.Lines {
			if line.Ref == "f1040:16" {
				marked = line.TypedOver != nil && line.TypedOver.Reason == "Checked against the corrected statement"
			}
		}
	}
	if !marked {
		t.Fatal("no typed-over mark on the actual form line")
	}
	if _, err = e.TypeOver(ctx, h, 2026, "f1040sb:4", OverrideRequest{Value: 0, Reason: "Unsupported form"}); err == nil {
		t.Fatal("supporting-form replacement accepted without propagation")
	}
	if _, err = e.TypeOver(ctx, h, 2026, "f1040:16", OverrideRequest{Value: 0, Reason: " "}); err == nil {
		t.Fatal("missing reason accepted")
	}
	note, err := e.SaveNote(ctx, h, 2026, "f1040:9", NoteRequest{Text: "Compared with the household's records."})
	if err != nil {
		t.Fatal(err)
	}
	if note.At == "" || note.Ref != "f1040:9" {
		t.Fatalf("note %+v", note)
	}
	if _, err = e.SaveNote(ctx, h, 2026, "doc:999999", NoteRequest{Text: "Not a real document"}); err == nil {
		t.Fatal("note accepted for missing document")
	}
	// Close the real SQLite household and reopen it; no in-memory stand-in.
	id := h.ID
	mgr.CloseAll()
	h, err = mgr.Open(id)
	if err != nil {
		t.Fatal(err)
	}
	got, err = e.Year(ctx, h, 2026, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.TypedOver) != 1 || len(got.LineNotes) != 1 {
		t.Fatalf("preparer records did not survive reopening: %+v / %+v", got.TypedOver, got.LineNotes)
	}
	if err = e.DeleteNote(ctx, h, 2026, "f1040:9"); err != nil {
		t.Fatal(err)
	}
	got, err = e.UndoTypeOver(ctx, h, 2026, "f1040:16")
	if err != nil {
		t.Fatal(err)
	}
	if len(got.TypedOver) != 0 || len(got.LineNotes) != 0 || got.Totals.TotalTax != base.Totals.TotalTax || got.Totals.Refund != base.Totals.Refund {
		t.Fatalf("undo didn't restore the computed return: %+v", got.Totals)
	}
}

func TestPreparerSignOffLocksRealFile(t *testing.T) {
	ctx := context.Background()
	mgr := newStore(t)
	h := newFerrante(t, mgr)
	e := New(mgr, Options{})
	profile, err := h.Section(ctx, 2026, "profile")
	if err != nil {
		t.Fatal(err)
	}
	people, err := h.Section(ctx, 0, "people")
	if err != nil {
		t.Fatal(err)
	}
	docs, err := h.Documents(ctx, 2026)
	if err != nil {
		t.Fatal(err)
	}
	sign, err := e.SignOffReturn(ctx, h, 2026, SignOffRequest{Name: "Dana Lee", Note: "Reviewed all entered papers"})
	if err != nil {
		t.Fatal(err)
	}
	if sign.Name != "Dana Lee" || sign.At == "" || sign.Words == "" {
		t.Fatalf("sign off %+v", sign)
	}
	if _, err = h.PutSection(ctx, 2026, "profile", profile.Rev, profile.Data); err == nil {
		t.Error("signed-off Details could be changed")
	}
	if _, err = h.PutSection(ctx, 0, "people", people.Rev, people.Data); err == nil {
		t.Error("shared people could be changed under signed-off return")
	}
	if _, err = h.AddDocument(ctx, 2026, "1099int", "New paper", "taxpayer", json.RawMessage(`{"status":"paper","box1":10000}`)); err == nil {
		t.Error("document added under sign off")
	}
	if _, err = h.UpdateDocument(ctx, 2026, docs[0].ID, docs[0].Rev, nil, nil, nil, docs[0].Data); err == nil {
		t.Error("document changed under sign off")
	}
	if err = h.DeleteDocument(ctx, 2026, docs[0].ID); err == nil {
		t.Error("document deleted under sign off")
	}
	if _, err = e.TypeOver(ctx, h, 2026, "f1040:16", OverrideRequest{Value: 0, Reason: "Should be locked"}); err == nil {
		t.Error("replacement accepted under sign off")
	}
	print, err := h.Section(ctx, 2026, "print")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = h.PutSection(ctx, 2026, "print", print.Rev, json.RawMessage(`{"extension":{"include":true,"paying":100000}}`)); err == nil {
		t.Error("extension payment changed the signed-off refund")
	}
	if _, err = h.PutSection(ctx, 2026, "print", print.Rev, json.RawMessage(`{"history":[],"vouchers":{"choice":"safe"}}`)); err != nil {
		t.Fatalf("print metadata should remain editable: %v", err)
	}
	if _, err = e.SaveNote(ctx, h, 2026, "general", NoteRequest{Text: "Documents are signed off."}); err != nil {
		t.Fatalf("review note blocked: %v", err)
	}
	if err = e.UndoSignOff(ctx, h, 2026); err != nil {
		t.Fatal(err)
	}
	if _, err = h.PutSection(ctx, 2026, "profile", profile.Rev, profile.Data); err != nil {
		t.Fatalf("unlock didn't allow Details changes: %v", err)
	}
	review, err := h.Section(ctx, 2026, "review")
	if err != nil {
		t.Fatal(err)
	}
	var stored model.Review
	if err = json.Unmarshal(review.Data, &stored); err != nil {
		t.Fatal(err)
	}
	if stored.SignOff != nil || !stored.PreparerMode || len(stored.Notes) != 1 {
		t.Fatalf("unlock lost review records: %+v", stored)
	}
}

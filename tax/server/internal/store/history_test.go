package store

import (
	"encoding/json"
	"strconv"
	"sync"
	"testing"

	"seriextax/internal/apperr"
	"seriextax/internal/model"
)

func TestHistoryRestorePreservesIdentity(t *testing.T) {
	m := newManager(t)
	m.SetValidator(model.Validator{})
	_, h := create(t, m, "History household", 2026, KindReturn)
	d, err := h.AddDocument(ctx, 2026, "w2", "Employer W-2", "taxpayer", json.RawMessage(`{"status":"paper","box1":5000000}`))
	if err != nil {
		t.Fatal(err)
	}
	position := int64(-10)
	d, err = h.UpdateDocument(ctx, 2026, d.ID, d.Rev, nil, nil, &position, d.Data)
	if err != nil {
		t.Fatal(err)
	}
	if err = h.DeleteDocumentRevision(ctx, 2026, d.ID, d.Rev); err != nil {
		t.Fatal(err)
	}
	back, err := h.RestoreDocument(ctx, 2026, d)
	if err != nil {
		t.Fatal(err)
	}
	if back.ID != d.ID || back.Year != d.Year || back.Sort != d.Sort || back.Label != d.Label || back.Owner != d.Owner || back.Kind != d.Kind || string(back.Data) != string(d.Data) || back.CreatedAt != d.CreatedAt || back.Rev <= d.Rev {
		t.Fatalf("restored %+v; original %+v", back, d)
	}
	next, err := h.AddDocument(ctx, 2026, "w2", "Second W-2", "taxpayer", d.Data)
	if err != nil || next.ID <= back.ID {
		t.Fatalf("next id %+v, %v", next, err)
	}
	if _, err = h.AddYear(ctx, 2027, KindPlanning); err != nil {
		t.Fatal(err)
	}
	otherYear := d
	otherYear.Year = 2027
	_, err = h.RestoreDocument(ctx, 2027, otherYear)
	wantErr(t, err, 409, "conflict", "rev")
	unchanged, _ := h.Document(ctx, 2026, back.ID)
	if unchanged.Rev != back.Rev {
		t.Fatal("a restore conflict changed the existing row")
	}

	plan, err := h.AddScenario(ctx, 2026, "Chosen plan", json.RawMessage(`{"strategies":[],"notes":"Keep this note"}`))
	if err != nil {
		t.Fatal(err)
	}
	if _, err = h.PutSection(ctx, 2026, "planning", 0, json.RawMessage(`{"chosenPlan":"`+strconv.FormatInt(plan.ID, 10)+`"}`)); err != nil {
		t.Fatal(err)
	}
	if err = h.DeleteScenarioRevision(ctx, 2026, plan.ID, plan.Rev); err != nil {
		t.Fatal(err)
	}
	restored, err := h.RestoreScenario(ctx, 2026, plan)
	if err != nil {
		t.Fatal(err)
	}
	chosen, _ := h.Section(ctx, 2026, "planning")
	var planning model.Planning
	if err = json.Unmarshal(chosen.Data, &planning); err != nil || planning.ChosenPlan != strconv.FormatInt(restored.ID, 10) || restored.ID != plan.ID || restored.Sort != plan.Sort || restored.Rev <= plan.Rev || restored.CreatedAt != plan.CreatedAt {
		t.Fatalf("restored plan %+v; chosen %s, %v", restored, chosen.Data, err)
	}
}

func TestHistoryRestoreValidationAndLocks(t *testing.T) {
	m := newManager(t)
	m.SetValidator(model.Validator{})
	_, h := create(t, m, "History household", 2026, KindReturn)
	d, err := h.AddDocument(ctx, 2026, "w2", "W-2", "taxpayer", json.RawMessage(`{"status":"paper","box1":5000000}`))
	if err != nil {
		t.Fatal(err)
	}
	if err = h.DeleteDocument(ctx, 2026, d.ID); err != nil {
		t.Fatal(err)
	}
	changeSeq := func() int64 {
		var n int64
		if err := h.DB().QueryRow(`SELECT CAST(value AS INTEGER) FROM meta WHERE key='change_seq'`).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	before := changeSeq()
	for _, mutate := range []func(*Document){
		func(r *Document) { r.ID = 0 },
		func(r *Document) { r.Year = 2025 },
		func(r *Document) { r.Sort = MaxSort + 1 },
		func(r *Document) { r.Kind = "unsupported" },
		func(r *Document) { r.Owner = "joint" },
		func(r *Document) { r.Data = json.RawMessage(`{"status":"paper","ssn":"123456789"}`) },
		func(r *Document) { r.Data = json.RawMessage(`[]`) },
		func(r *Document) { r.CreatedAt = "not a date" },
	} {
		record := d
		mutate(&record)
		if _, err := h.RestoreDocument(ctx, 2026, record); apperr.As(err) == nil {
			t.Fatalf("invalid restore accepted: %+v, %v", record, err)
		}
	}
	if after := changeSeq(); after != before {
		t.Fatalf("validation modified file: change sequence %d -> %d", before, after)
	}
	if _, err := h.Document(ctx, 2026, d.ID); apperr.As(err) == nil {
		t.Fatal("invalid restore inserted a document")
	}
	review, err := h.PutSection(ctx, 2026, "review", 0, json.RawMessage(`{"preparerMode":true,"signOff":{"name":"Reviewer","note":"Checked","at":"2026-11-16T03:00:00Z"}}`))
	if err != nil {
		t.Fatal(err)
	}
	_, err = h.RestoreDocument(ctx, 2026, d)
	wantErr(t, err, 409, "conflict", "")
	if _, err = h.PutSection(ctx, 2026, "review", review.Rev, json.RawMessage(`{"preparerMode":true}`)); err != nil {
		t.Fatal(err)
	}
	if _, err = h.PutSection(ctx, 2026, "print", 0, json.RawMessage(`{"filed":{"date":"2027-04-10","method":"mail"}}`)); err != nil {
		t.Fatal(err)
	}
	_, err = h.RestoreDocument(ctx, 2026, d)
	wantErr(t, err, 409, "conflict", "")
	plan := Scenario{ID: 10, Year: 2026, Name: "Planning after filing", Data: json.RawMessage(`{"strategies":[],"notes":""}`)}
	if _, err = h.RestoreScenario(ctx, 2026, plan); err != nil {
		t.Fatalf("planning should stay open after filing: %v", err)
	}
}

func TestHistoryConditionalDeleteAndConcurrentRestore(t *testing.T) {
	m := newManager(t)
	m.SetValidator(model.Validator{})
	_, h := create(t, m, "History household", 2026, KindReturn)
	d, err := h.AddDocument(ctx, 2026, "w2", "W-2", "taxpayer", json.RawMessage(`{"status":"paper","box1":5000000}`))
	if err != nil {
		t.Fatal(err)
	}
	updated, err := h.UpdateDocument(ctx, 2026, d.ID, d.Rev, nil, nil, nil, json.RawMessage(`{"status":"paper","box1":5500000}`))
	if err != nil {
		t.Fatal(err)
	}
	wantErr(t, h.DeleteDocumentRevision(ctx, 2026, d.ID, d.Rev), 409, "conflict", "rev")
	stored, err := h.Document(ctx, 2026, d.ID)
	if err != nil || stored.Rev != updated.Rev {
		t.Fatalf("stale delete changed document: %+v, %v", stored, err)
	}
	if err = h.DeleteDocumentRevision(ctx, 2026, d.ID, updated.Rev); err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	errs := make(chan error, 2)
	for i := 0; i < 2; i++ {
		wg.Go(func() { _, err := h.RestoreDocument(ctx, 2026, updated); errs <- err })
	}
	wg.Wait()
	close(errs)
	success, conflicts := 0, 0
	for err := range errs {
		if err == nil {
			success++
		} else if e := apperr.As(err); e != nil && e.Status == 409 {
			conflicts++
		} else {
			t.Fatalf("concurrent restore: %v", err)
		}
	}
	rows, err := h.Documents(ctx, 2026)
	if err != nil || success != 1 || conflicts != 1 || len(rows) != 1 || rows[0].ID != d.ID {
		t.Fatalf("restore successes=%d conflicts=%d rows=%+v err=%v", success, conflicts, rows, err)
	}
	plan, err := h.AddScenario(ctx, 2026, "Plan", json.RawMessage(`{"strategies":[],"notes":""}`))
	if err != nil {
		t.Fatal(err)
	}
	newPlan, err := h.UpdateScenario(ctx, 2026, plan.ID, plan.Rev, nil, nil, json.RawMessage(`{"strategies":[],"notes":"Changed elsewhere"}`))
	if err != nil {
		t.Fatal(err)
	}
	wantErr(t, h.DeleteScenarioRevision(ctx, 2026, plan.ID, plan.Rev), 409, "conflict", "rev")
	if err = h.DeleteScenarioRevision(ctx, 2026, plan.ID, newPlan.Rev); err != nil {
		t.Fatal(err)
	}
}

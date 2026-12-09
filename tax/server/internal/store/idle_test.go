package store

import (
	"path/filepath"
	"testing"
	"time"
)

func TestHouseholdCloseReleasesConnections(t *testing.T) {
	m, err := NewManager(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(m.CloseAll)
	m.SetAutoBackups(false)
	id, err := m.Create(ctx, "Closing", 2026, KindReturn)
	if err != nil {
		t.Fatal(err)
	}
	h, err := m.Open(id)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = h.AddDocument(ctx, 2026, "w2", "Saved before closing", "", nil); err != nil {
		t.Fatal(err)
	}
	if err = m.HouseholdClosed(id); err != nil {
		t.Fatal(err)
	}
	m.waitBackground()
	if m.IsOpen(id) {
		t.Fatal("household remains cached after close")
	}
	if err = h.db.Ping(); err == nil {
		t.Fatal("old connection is still open")
	}
	reopened, err := m.Open(id)
	if err != nil {
		t.Fatal(err)
	}
	docs, err := reopened.Documents(ctx, 2026)
	if err != nil || len(docs) != 1 {
		t.Fatalf("saved data after reopen: %+v, %v", docs, err)
	}
}

func TestIdleHouseholdClose(t *testing.T) {
	clock := &testClock{t: time.Date(2026, 11, 2, 9, 0, 0, 0, time.Local)}
	m := newAutoManager(t, filepath.Join(t.TempDir(), "data"), clock)
	id, err := m.Create(ctx, "Idle", 2026, KindReturn)
	if err != nil {
		t.Fatal(err)
	}
	h, err := m.Open(id)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = h.AddDocument(ctx, 2026, "w2", "Retained", "", nil); err != nil {
		t.Fatal(err)
	}
	m.waitBackground()
	clock.set(time.Date(2026, 11, 2, 9, 9, 0, 0, time.Local))
	m.CloseIdle()
	if !m.IsOpen(id) {
		t.Fatal("closed before ten idle minutes")
	}
	if _, err = m.Open(id); err != nil {
		t.Fatal(err)
	}
	clock.set(time.Date(2026, 11, 2, 9, 18, 0, 0, time.Local))
	m.CloseIdle()
	if !m.IsOpen(id) {
		t.Fatal("recently used household was closed")
	}
	clock.set(time.Date(2026, 11, 2, 9, 20, 0, 0, time.Local))
	m.CloseIdle()
	if m.IsOpen(id) {
		t.Fatal("idle household was not closed")
	}
	h, err = m.Open(id)
	if err != nil {
		t.Fatal(err)
	}
	docs, err := h.Documents(ctx, 2026)
	if err != nil || len(docs) != 1 {
		t.Fatalf("idle close lost data: %+v, %v", docs, err)
	}
}

func TestQueuedCloseDoesNotCloseReopenedHousehold(t *testing.T) {
	m, err := NewManager(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(m.CloseAll)
	m.SetAutoBackups(false)
	id, err := m.Create(ctx, "Reopened", 2026, KindReturn)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = m.Open(id); err != nil {
		t.Fatal(err)
	}
	busy := m.busyLock(id)
	busy.Lock()
	if err = m.HouseholdClosed(id); err != nil {
		busy.Unlock()
		t.Fatal(err)
	}
	h, err := m.Open(id)
	busy.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	m.waitBackground()
	if !m.IsOpen(id) {
		t.Fatal("queued close closed the newly reopened household")
	}
	if _, err = h.AddDocument(ctx, 2026, "w2", "New work", "", nil); err != nil {
		t.Fatal(err)
	}
}

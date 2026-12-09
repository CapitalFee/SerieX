package store

import (
	"context"
	"time"
)

// CloseIdle releases cached household connections after ten idle minutes.
// Whole-file operations and writes finish first; any household opened again
// since the sweep's snapshot is kept. The server calls this once a minute.
func (m *Manager) CloseIdle() {
	cutoff := m.now().Add(-10 * time.Minute)
	m.mu.Lock()
	ids := []string{}
	activity := map[string]uint64{}
	for id, used := range m.lastUsed {
		if !used.After(cutoff) {
			ids = append(ids, id)
			activity[id] = m.activity[id]
		}
	}
	m.mu.Unlock()
	for _, id := range ids {
		b := m.busyLock(id)
		if !b.TryLock() {
			continue
		}
		w := m.writeLock(id)
		if !w.TryLock() {
			b.Unlock()
			continue
		}
		m.mu.Lock()
		used, ok := m.lastUsed[id]
		idle := ok && !used.After(cutoff)
		m.mu.Unlock()
		if idle {
			if m.auto.enabled() {
				bk, err := m.autoBackupLocked(context.Background(), id, ReasonOnClose)
				m.reportAuto(id, ReasonOnClose, bk, err)
			}
			m.closeUnchanged(id, activity[id])
		}
		w.Unlock()
		b.Unlock()
	}
}

// A close request must not close a household the user opened again while
// its safety backup was queued or running. Check and remove atomically.
func (m *Manager) closeUnchanged(id string, activity uint64) {
	m.mu.Lock()
	if m.activity[id] != activity {
		m.mu.Unlock()
		return
	}
	h := m.open[id]
	delete(m.open, id)
	delete(m.lastUsed, id)
	m.mu.Unlock()
	if h != nil {
		h.db.Close()
	}
}

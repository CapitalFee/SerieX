package store

// Automatic backups (the SerieX Books rules, final design section 10):
//
//   - "daily": on the first change of each day (local time) a household gets
//     a backup, made in the background right after that change is saved;
//   - "on close": when the household is closed (the web client says so, the
//     household is deleted, or the server stops), if it changed since its
//     newest backup.
//
// A household that did not change since its newest backup is not copied
// again: every write counts in meta.change_seq, and a backup is a copy of the
// file, so its own meta.change_seq and meta.file_uid say what it holds.

import (
	"context"
	"database/sql"
	"errors"
	"log"
	"sort"
	"sync"
	"time"
)

const (
	dayFormat = "2006-01-02"
	// autoRetry is how long a household whose automatic backup failed waits
	// before the next try.
	autoRetry = 10 * time.Minute
)

type autoBackups struct {
	ctx    context.Context // cancelled when the server stops: cuts off backups still running
	cancel context.CancelFunc
	wg     sync.WaitGroup // backups running in the background

	mu       sync.Mutex
	on       bool
	stopping bool
	checked  map[string]string    // household id -> the day whose daily backup was seen to
	failed   map[string]time.Time // household id -> when its last automatic backup failed
	lastErr  map[string]string    // household id -> that failure (logged once)
}

func (a *autoBackups) init() {
	a.ctx, a.cancel = context.WithCancel(context.Background())
	a.on = true
	a.checked = map[string]string{}
	a.failed = map[string]time.Time{}
	a.lastErr = map[string]string{}
}

func (a *autoBackups) enabled() bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.on
}

// SetAutoBackups turns the automatic backups on (the default) or off.
func (m *Manager) SetAutoBackups(on bool) {
	m.auto.mu.Lock()
	m.auto.on = on
	m.auto.mu.Unlock()
}

// noteChange is called after every saved change of household id: the first
// change of a day starts its daily backup.
func (m *Manager) noteChange(id string) {
	now := m.now()
	day := now.Format(dayFormat)
	a := &m.auto
	a.mu.Lock()
	if !a.on || a.stopping || a.checked[id] == day {
		a.mu.Unlock()
		return
	}
	if t, ok := a.failed[id]; ok && now.Sub(t) < autoRetry && now.Sub(t) >= 0 {
		a.mu.Unlock()
		return
	}
	a.checked[id] = day
	a.mu.Unlock()
	m.background(id, ReasonDaily)
}

// HouseholdClosed makes the "on close" backup of household id in the
// background, when it changed since its newest backup (the web client
// closed the household).
func (m *Manager) HouseholdClosed(id string) error {
	if !m.Exists(id) {
		return notFound()
	}
	m.mu.Lock()
	activity := m.activity[id]
	m.mu.Unlock()
	a := &m.auto
	a.mu.Lock()
	if a.stopping {
		a.mu.Unlock()
		return nil
	}
	a.wg.Add(1)
	a.mu.Unlock()
	go func() {
		defer a.wg.Done()
		b := m.busyLock(id)
		b.Lock()
		defer b.Unlock()
		w := m.writeLock(id)
		w.Lock()
		defer w.Unlock()
		if a.enabled() {
			bk, err := m.autoBackupLocked(a.ctx, id, ReasonOnClose)
			m.reportAuto(id, ReasonOnClose, bk, err)
		}
		m.closeUnchanged(id, activity)
	}()
	return nil
}

// background makes the automatic backup reason of household id in the
// background; Shutdown waits for it.
func (m *Manager) background(id, reason string) {
	a := &m.auto
	a.mu.Lock()
	if !a.on || a.stopping {
		a.mu.Unlock()
		return
	}
	a.wg.Add(1)
	a.mu.Unlock()
	go func() {
		defer a.wg.Done()
		b := m.busyLock(id)
		b.Lock()
		bk, err := m.autoBackupLocked(a.ctx, id, reason)
		b.Unlock()
		m.reportAuto(id, reason, bk, err)
	}()
}

// autoBackupLocked makes the automatic backup reason of household id when it
// is due: a daily backup when the household has none from today, either one
// only when it changed since its newest backup. It returns nil when no
// backup was needed. The caller holds busyLock(id).
func (m *Manager) autoBackupLocked(ctx context.Context, id, reason string) (*Backup, error) {
	if !m.Exists(id) {
		return nil, nil // deleted meanwhile
	}
	h, err := m.openHousehold(id, false)
	if err != nil {
		return nil, err
	}
	list, err := m.backupEntries(id)
	if err != nil {
		return nil, err
	}
	if reason == ReasonDaily {
		today := m.now().Format(dayFormat)
		for _, e := range list {
			if e.b.Reason == ReasonDaily && e.t.In(time.Local).Format(dayFormat) == today {
				return nil, nil
			}
		}
	}
	changed, err := m.changedSinceBackup(ctx, h, list)
	if err != nil || !changed {
		return nil, err
	}
	b, err := m.backUp(ctx, id, reason, "")
	if err != nil {
		return nil, err
	}
	return &b, nil
}

// changedSinceBackup reports whether household h changed since its newest
// backup in list. Without a backup it is "changed" unless it was never
// changed at all (a new, empty household needs no backup yet).
func (m *Manager) changedSinceBackup(ctx context.Context, h *Household, list []backupEntry) (bool, error) {
	uid, seq, err := fileMark(ctx, h.db)
	if err != nil {
		return false, err
	}
	if len(list) == 0 {
		return seq > 0, nil
	}
	db, err := openPlain(m.backupPath(h.ID, list[0].b.ID), true)
	if err != nil {
		return true, nil
	}
	defer db.Close()
	buid, bseq, err := fileMark(ctx, db)
	if err != nil {
		return true, nil // the newest backup cannot be read: make a new one
	}
	return buid != uid || bseq != seq, nil
}

// fileMark is what a household file holds as of now: its file identity and
// its count of changes.
func fileMark(ctx context.Context, q Q) (string, int64, error) {
	var uid string
	err := q.QueryRowContext(ctx, `SELECT value FROM meta WHERE key = 'file_uid'`).Scan(&uid)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return "", 0, err
	}
	seq, err := metaInt(ctx, q, "change_seq")
	return uid, seq, err
}

// reportAuto logs an automatic backup, and a failure once until it changes.
func (m *Manager) reportAuto(id, reason string, b *Backup, err error) {
	a := &m.auto
	a.mu.Lock()
	defer a.mu.Unlock()
	if err != nil {
		if msg := err.Error(); a.lastErr[id] != msg {
			log.Printf("automatic backup of %s (%s) failed: %s", id, reason, msg)
			a.lastErr[id] = msg
		}
		a.failed[id] = m.now()
		if reason == ReasonDaily {
			delete(a.checked, id) // try again on a later change
		}
		return
	}
	delete(a.failed, id)
	delete(a.lastErr, id)
	if b != nil {
		log.Printf("automatic backup of %s (%s): %s (%s)", id, reason, b.ID, fmtBytes(b.SizeBytes))
	}
}

// Shutdown ends the automatic backups when the server stops: it waits for
// the backups running in the background, then makes the "on close" backup of
// every open household that changed since its newest backup (they close with
// the server). Whatever is still running at deadline is cut off. Call it
// after the HTTP server stopped and before CloseAll.
func (m *Manager) Shutdown(deadline time.Time) {
	a := &m.auto
	a.mu.Lock()
	on := a.on && !a.stopping
	a.stopping = true
	a.mu.Unlock()
	ctx, cancel := context.WithDeadline(context.Background(), deadline)
	defer cancel()
	stop := context.AfterFunc(ctx, a.cancel)
	defer stop()
	done := make(chan struct{})
	go func() {
		a.wg.Wait()
		close(done)
	}()
	select {
	case <-done:
	case <-ctx.Done():
		log.Printf("stopping: automatic backups still running were cut off")
		return
	}
	if !on {
		return
	}
	m.mu.Lock()
	ids := make([]string, 0, len(m.open))
	for id := range m.open {
		ids = append(ids, id)
	}
	m.mu.Unlock()
	sort.Strings(ids)
	for i, id := range ids {
		if ctx.Err() != nil {
			log.Printf("stopping: no time was left to back up %d household(s)", len(ids)-i)
			return
		}
		b := m.busyLock(id)
		if !b.TryLock() {
			continue // a backup or a restore of it is still running
		}
		bk, err := m.autoBackupLocked(ctx, id, ReasonOnClose)
		b.Unlock()
		m.reportAuto(id, ReasonOnClose, bk, err)
	}
}

// waitBackground waits for the backups running in the background (tests).
func (m *Manager) waitBackground() { m.auto.wg.Wait() }

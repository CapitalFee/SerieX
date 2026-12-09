package store

// Backups: a backup is a consistent copy of a household file (VACUUM INTO)
// in <data>/backups/<id>/, named <id>_<backup id>.sxt. The backup id holds
// the time (UTC) and the reason, so the folder itself is the list of
// backups: it survives a restore of the household from a backup and the
// deletion of the household.
//
// Automatic backups ("daily" and "on close", see autobackup.go) are kept up
// to KeepAutomatic per household; manual backups and the safety backups made
// before a restore are kept until they are deleted.

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"seriextax/internal/apperr"
)

// Backup reasons.
const (
	ReasonDaily         = "daily"          // automatic: the first change of a day
	ReasonOnClose       = "on close"       // automatic: the household was closed after changes
	ReasonManual        = "manual"         // Back up now
	ReasonBeforeRestore = "before restore" // the data just before a backup replaced it
)

// KeepAutomatic is how many automatic backups of a household are kept (the
// SerieX Books rule).
const KeepAutomatic = 14

// automatic reports whether backups of this reason are removed beyond KeepAutomatic.
func automatic(reason string) bool { return reason == ReasonDaily || reason == ReasonOnClose }

// Backup is one backup of a household.
type Backup struct {
	ID        string `json:"id"`
	CreatedAt string `json:"createdAt"`
	SizeBytes int64  `json:"sizeBytes"`
	Reason    string `json:"reason"`
}

// backup ids: 20261101-183005-daily, 20261101-183005-2-before-restore (a
// second backup made within the same second)
var backupIDRe = regexp.MustCompile(`^(\d{8}-\d{6})(?:-(\d{1,4}))?-(daily|on-close|manual|before-restore)$`)

const backupStamp = "20060102-150405"

// reasonTag is how a reason appears in a backup id.
func reasonTag(reason string) string { return strings.ReplaceAll(reason, " ", "-") }

// parseBackupID returns the time, the counter and the reason of a backup id.
func parseBackupID(bid string) (time.Time, int, string, bool) {
	p := backupIDRe.FindStringSubmatch(bid)
	if p == nil {
		return time.Time{}, 0, "", false
	}
	t, err := time.Parse(backupStamp, p[1])
	if err != nil {
		return time.Time{}, 0, "", false
	}
	n := 1
	if p[2] != "" {
		n, _ = strconv.Atoi(p[2])
	}
	return t.UTC(), n, strings.ReplaceAll(p[3], "-", " "), true
}

// BackupDir is the folder holding the backups of household id.
func (m *Manager) BackupDir(id string) string { return filepath.Join(m.BackupRoot(), id) }

// BackupRoot is the folder holding one backup folder per household.
func (m *Manager) BackupRoot() string { return filepath.Join(m.dir, "backups") }

func (m *Manager) backupPath(id, bid string) string {
	return filepath.Join(m.BackupDir(id), id+"_"+bid+Ext)
}

// errNoBackup is the answer for a backup that is not (or no longer) in the folder.
var errNoBackup = apperr.NotFound("This backup is not in the list of backups of this household.")

// Backups lists the backups of household id, newest first.
func (m *Manager) Backups(id string) ([]Backup, error) {
	if !ValidID(id) {
		return nil, notFound()
	}
	list, err := m.backupEntries(id)
	if err != nil {
		return nil, err
	}
	out := []Backup{}
	for _, e := range list {
		out = append(out, e.b)
	}
	return out, nil
}

type backupEntry struct {
	b Backup
	t time.Time
	n int // counter of backups made within the same second
}

// newer orders backups newest first.
func (e backupEntry) newer(o backupEntry) bool {
	if !e.t.Equal(o.t) {
		return e.t.After(o.t)
	}
	return e.n > o.n
}

// backupEntries reads the backup folder of household id, newest first.
func (m *Manager) backupEntries(id string) ([]backupEntry, error) {
	entries, err := os.ReadDir(m.BackupDir(id))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var list []backupEntry
	for _, e := range entries {
		name := e.Name()
		if e.IsDir() || !strings.HasPrefix(name, id+"_") || !strings.HasSuffix(name, Ext) {
			continue
		}
		bid := strings.TrimSuffix(strings.TrimPrefix(name, id+"_"), Ext)
		t, n, reason, ok := parseBackupID(bid)
		if !ok {
			continue
		}
		info, err := e.Info()
		if err != nil || !info.Mode().IsRegular() {
			continue
		}
		list = append(list, backupEntry{Backup{ID: bid, CreatedAt: FormatTime(t), SizeBytes: info.Size(), Reason: reason}, t, n})
	}
	sort.Slice(list, func(i, j int) bool { return list[i].newer(list[j]) })
	return list, nil
}

// BackUp makes a backup of household id in its backup folder.
func (m *Manager) BackUp(ctx context.Context, id, reason string) (Backup, error) {
	switch reason {
	case ReasonManual, ReasonBeforeRestore, ReasonDaily, ReasonOnClose:
	default:
		return Backup{}, fmt.Errorf("unknown backup reason %q", reason)
	}
	b := m.busyLock(id)
	b.Lock()
	defer b.Unlock()
	return m.backUp(ctx, id, reason, "")
}

// backUp makes a backup and removes the oldest automatic backups beyond
// KeepAutomatic, never backup protect (the one being restored). The caller
// holds busyLock(id).
func (m *Manager) backUp(ctx context.Context, id, reason, protect string) (Backup, error) {
	h, err := m.openForCopy(id)
	if err != nil {
		return Backup{}, err
	}
	dir := m.BackupDir(id)
	if err := os.MkdirAll(dir, dirPerm); err != nil {
		return Backup{}, fmt.Errorf("the backup folder %s cannot be created: %w", dir, err)
	}
	if st, err := os.Stat(filepath.Dir(dir)); err == nil {
		tighten(filepath.Dir(dir), st.Mode())
	}
	removeStaleTemps(dir)
	// the new backup must sort as the newest, even when the clock was turned
	// back or several backups are made within one second
	now := m.now().UTC().Truncate(time.Second)
	when, n := now, 1
	if list, err := m.backupEntries(id); err == nil && len(list) > 0 && !list[0].t.Before(now) {
		when, n = list[0].t, list[0].n+1
	}
	bid := when.Format(backupStamp) + "-" + reasonTag(reason)
	if n > 1 {
		bid = fmt.Sprintf("%s-%d-%s", when.Format(backupStamp), n, reasonTag(reason))
	}
	final := m.backupPath(id, bid)
	if _, err := os.Lstat(final); !errors.Is(err, fs.ErrNotExist) {
		return Backup{}, fmt.Errorf("backup %s exists already", final)
	}
	tmp := filepath.Join(dir, "."+filepath.Base(final)+".tmp")
	removeSQLiteFiles(tmp)
	m.trackTemp(tmp)
	defer m.dropTemp(tmp)
	if err := vacuumInto(ctx, h.db, tmp); err != nil {
		return Backup{}, m.diskError(err, "backup")
	}
	if err := os.Rename(tmp, final); err != nil {
		return Backup{}, err
	}
	st, err := os.Stat(final)
	if err != nil {
		return Backup{}, err
	}
	m.prune(id, protect)
	return Backup{ID: bid, CreatedAt: FormatTime(when), SizeBytes: st.Size(), Reason: reason}, nil
}

// prune removes the oldest automatic backups of household id beyond
// KeepAutomatic, except backup protect. Manual and "before restore" backups
// are never removed.
func (m *Manager) prune(id, protect string) {
	list, err := m.Backups(id)
	if err != nil {
		return
	}
	n := 0
	for _, b := range list {
		if !automatic(b.Reason) || b.ID == protect {
			continue
		}
		if n++; n > KeepAutomatic {
			if err := os.Remove(m.backupPath(id, b.ID)); err != nil && !errors.Is(err, fs.ErrNotExist) {
				log.Printf("backup of %s: could not remove the old backup %s: %v", id, b.ID, err)
			}
		}
	}
}

// RestoreBackup replaces household id with its backup bid: it checks the
// backup, makes a safety backup of the current data ("before restore"),
// then swaps the files. From the safety backup to the swap no save can go
// through (it would be in neither file): saves wait, then find the household
// closed and are refused. The restored household gets a new file identity
// and revs above every rev handed out before, so a window still showing the
// replaced data cannot save over the restored data.
func (m *Manager) RestoreBackup(ctx context.Context, id, bid string) error {
	if _, _, _, ok := parseBackupID(bid); !ok {
		return errNoBackup
	}
	b := m.busyLock(id)
	b.Lock()
	defer b.Unlock()
	if _, err := m.openForCopy(id); err != nil {
		return err
	}
	src := m.backupPath(id, bid)
	st, err := os.Stat(src)
	if err != nil || !st.Mode().IsRegular() {
		return errNoBackup
	}
	if free := diskFree(m.dir); free >= 0 && st.Size()*3+(64<<20) > free {
		return apperr.Validation("file", "There is not enough free disk space to restore this backup (%s needed, %s free).",
			fmtBytes(st.Size()*3+(64<<20)), fmtBytes(free))
	}
	tmp, err := m.newTemp("restore")
	if err != nil {
		return err
	}
	defer m.dropTemp(tmp)
	if err := copyFile(src, tmp); err != nil {
		if isNoSpace(err) {
			return apperr.Validation("file", "There is not enough free disk space to restore this backup.")
		}
		return err
	}
	if _, err := CheckFile(ctx, tmp); err != nil {
		return err
	}

	w := m.writeLock(id)
	w.Lock()
	defer w.Unlock()
	h, err := m.openForCopy(id)
	if err != nil {
		return err
	}
	if _, err := m.backUp(ctx, id, ReasonBeforeRestore, bid); err != nil {
		if e := apperr.As(err); e != nil {
			return apperr.Conflict("The current data could not be backed up first, so nothing was changed. %s", e.Message)
		}
		log.Printf("backup of %s before a restore failed: %v", id, err)
		return apperr.Conflict("The current data could not be backed up first, so nothing was changed. Check that there is free disk space and try again.")
	}
	revSeq, err := h.RevSeq(ctx)
	if err != nil {
		return err
	}
	changeSeq, err := h.ChangeSeq(ctx)
	if err != nil {
		return err
	}
	if err := prepareReplacement(ctx, tmp, revSeq, changeSeq); err != nil {
		return err
	}
	return m.replaceLocked(id, tmp)
}

// HasBackups reports whether household id has a backup folder with at least
// one backup (also after the household itself was deleted).
func (m *Manager) HasBackups(id string) bool {
	if !ValidID(id) {
		return false
	}
	list, err := m.backupEntries(id)
	return err == nil && len(list) > 0
}

// RestoreBackupAsNew adds backup bid of household id as a new household and
// returns its id; household id itself is not touched (it may even have been
// deleted). name, when empty, becomes the name stored in the backup followed
// by the date of the backup.
func (m *Manager) RestoreBackupAsNew(ctx context.Context, id, bid, name string) (string, error) {
	when, _, _, ok := parseBackupID(bid)
	if !ok || !ValidID(id) {
		return "", errNoBackup
	}
	f, err := os.Open(m.backupPath(id, bid))
	if err != nil {
		return "", errNoBackup
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil || !st.Mode().IsRegular() {
		return "", errNoBackup
	}
	u, err := m.Receive(ctx, f, st.Size())
	if err != nil {
		return "", err
	}
	if strings.TrimSpace(name) == "" {
		name = u.Name + " " + when.Local().Format("2006-01-02")
		if r := []rune(name); len(r) > 100 {
			name = string(r[:100])
		}
	}
	return m.Install(ctx, u, name)
}

// prepareReplacement readies a checked backup copy to take the place of the
// current household file: a new file identity, revs continuing above revSeq
// (the highest rev of the current file), a change count above changeSeq (so
// the restored data counts as changed for the next automatic backup) and the
// time of the restore as the time of the latest change.
func prepareReplacement(ctx context.Context, path string, revSeq, changeSeq int64) error {
	db, err := openPlain(path, false)
	if err != nil {
		return err
	}
	err = func() error {
		tx, err := db.BeginTx(ctx, nil)
		if err != nil {
			return err
		}
		defer tx.Rollback()
		if err := setFileUID(ctx, tx); err != nil {
			return err
		}
		for key, above := range map[string]int64{"rev_seq": revSeq, "change_seq": changeSeq} {
			if _, err := tx.ExecContext(ctx, `INSERT INTO meta(key, value) VALUES(?, ?)
				ON CONFLICT(key) DO UPDATE SET value = MAX(CAST(value AS INTEGER), CAST(excluded.value AS INTEGER))`,
				key, strconv.FormatInt(above+1, 10)); err != nil {
				return err
			}
		}
		if _, err := tx.ExecContext(ctx, `UPDATE household SET updated_at = ? WHERE id = 1`, Now()); err != nil {
			return err
		}
		return tx.Commit()
	}()
	if cerr := db.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return err
	}
	os.Remove(path + "-wal")
	os.Remove(path + "-shm")
	return nil
}

// ---------------------------------------------------------------------------
// Every household's backups

// HouseholdBackup is a backup in the list of every household's backups.
type HouseholdBackup struct {
	HouseholdID   string `json:"householdId"`
	HouseholdName string `json:"householdName"`
	// HouseholdExists is false for a household that was deleted (its backups
	// are kept and can be restored as a new household).
	HouseholdExists bool `json:"householdExists"`
	Backup
}

// AllBackups lists the backups of every household, also of households that
// were deleted, newest first.
func (m *Manager) AllBackups(ctx context.Context) ([]HouseholdBackup, error) {
	out := []HouseholdBackup{}
	dirs, err := os.ReadDir(m.BackupRoot())
	if errors.Is(err, fs.ErrNotExist) {
		return out, nil
	}
	if err != nil {
		return nil, err
	}
	type item struct {
		hb HouseholdBackup
		e  backupEntry
	}
	var items []item
	for _, d := range dirs {
		id := d.Name()
		if !d.IsDir() || !ValidID(id) {
			continue
		}
		list, err := m.backupEntries(id)
		if err != nil {
			log.Printf("backups of %s cannot be listed: %v", id, err)
			continue
		}
		if len(list) == 0 {
			continue
		}
		exists := m.Exists(id)
		name := m.backupHouseholdName(ctx, id, exists, list)
		for _, e := range list {
			items = append(items, item{HouseholdBackup{HouseholdID: id, HouseholdName: name, HouseholdExists: exists, Backup: e.b}, e})
		}
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
	}
	sort.Slice(items, func(i, j int) bool {
		a, b := items[i], items[j]
		if a.e.newer(b.e) || b.e.newer(a.e) {
			return a.e.newer(b.e)
		}
		return a.hb.HouseholdID < b.hb.HouseholdID
	})
	for _, it := range items {
		out = append(out, it.hb)
	}
	return out, nil
}

// backupHouseholdName is the name shown with the backups of household id: its
// current name, or for a household that was deleted (or cannot be read) the
// name stored in its newest readable backup.
func (m *Manager) backupHouseholdName(ctx context.Context, id string, exists bool, list []backupEntry) string {
	if exists {
		if s, err := m.listed(ctx, id); err == nil && s.Error == "" {
			return s.Name
		}
	}
	for _, e := range list {
		if name, err := m.nameInBackup(ctx, m.backupPath(id, e.b.ID)); err == nil {
			return name
		}
	}
	return id
}

type cachedName struct {
	size int64
	mod  time.Time
	name string
}

// nameInBackup reads the household name stored in a backup file (remembered:
// a backup does not change once made).
func (m *Manager) nameInBackup(ctx context.Context, path string) (string, error) {
	st, err := os.Stat(path)
	if err != nil {
		return "", err
	}
	m.mu.Lock()
	c, ok := m.backupNames[path]
	m.mu.Unlock()
	if ok && c.size == st.Size() && c.mod.Equal(st.ModTime()) {
		return c.name, nil
	}
	if err := checkHeader(path); err != nil {
		return "", err
	}
	db, err := openPlain(path, true)
	if err != nil {
		return "", err
	}
	defer db.Close()
	if _, err := fileVersion(ctx, db); err != nil {
		return "", err
	}
	var name string
	if err := db.QueryRowContext(ctx, `SELECT name FROM household WHERE id = 1`).Scan(&name); err != nil {
		return "", err
	}
	m.mu.Lock()
	m.backupNames[path] = cachedName{size: st.Size(), mod: st.ModTime(), name: name}
	m.mu.Unlock()
	return name, nil
}

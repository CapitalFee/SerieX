// Package store manages household files: one SQLite database per household
// (<data>/<id>.sxt) holding its tax years, sections, documents and scenarios.
// It keeps their JSON bodies without interpreting them; a Validator (see
// validate.go) checks a body before it is saved.
//
// Household finances are private to the user running SerieX Tax: folders
// 0700, files 0600. Identity numbers are kept outside household files.
package store

import (
	"context"
	"crypto/rand"
	"database/sql"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strings"
	"sync"
	"time"

	"seriextax/internal/apperr"

	_ "modernc.org/sqlite"
)

// Ext is the household file extension.
const Ext = ".sxt"

// AppName is stored in meta.app of every household file.
const AppName = "SerieX Tax"

// ApplicationID is stored in the SQLite header of every household file
// (PRAGMA application_id, bytes 68-71): "SXTX". It tells a household file
// apart from other SQLite files (SerieX Books and Payroll files have 0)
// before the file is opened.
const ApplicationID = 0x53585458

const (
	dirPerm  fs.FileMode = 0o700
	filePerm fs.FileMode = 0o600
)

// Errors of Open (the HTTP layer turns them into plain messages).
var (
	ErrNotHousehold = errors.New("not a SerieX Tax household file")
	ErrNewerVersion = errors.New("the household file was made by a newer version of SerieX Tax")
	ErrReplacing    = errors.New("the household file is being restored from a backup")
	// ErrForeignCode: the file holds database code SerieX Tax never creates
	// (a trigger, a view or a virtual table), so another program changed it.
	ErrForeignCode = errors.New("the household file contains database code SerieX Tax never creates")
)

// Q is satisfied by *sql.DB, *sql.Tx and *sql.Conn. Helpers that only read or
// write take a Q so they work both inside and outside a transaction.
// RULE: inside a write transaction always pass the *sql.Tx, never the *sql.DB.
type Q interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

// Manager opens and caches the household files of one data folder.
//
// Locks, always taken in this order: busy (one whole-file operation such as a
// backup or a restore at a time per household), write (one write transaction
// at a time per household), mu (the maps below), then auto.mu or tempMu.
type Manager struct {
	dir string

	mu          sync.Mutex
	open        map[string]*Household
	lastUsed    map[string]time.Time
	activity    map[string]uint64
	locks       map[string]*sync.Mutex // write lock per household
	busy        map[string]*sync.Mutex // whole-file operations per household
	replacing   map[string]bool        // files being swapped by Replace (Open refuses them)
	summaries   map[string]cachedSummary
	backupNames map[string]cachedName // household names read from backup files
	validator   Validator

	fileMu sync.Mutex // choosing new ids and moving files into the data folder

	tempMu sync.Mutex
	temps  map[string]bool // temporary files of this process still in use

	auto autoBackups      // see autobackup.go
	now  func() time.Time // the clock of the backups (tests move it to another day)
}

// NewManager uses dir as the data folder (created when missing). It does not
// open any household file, so the server starts at once whatever the folder holds.
func NewManager(dir string) (*Manager, error) {
	abs, err := filepath.Abs(dir)
	if err != nil {
		return nil, err
	}
	// the SQLite driver reads what follows a "?" in a file name as options
	if strings.Contains(abs, "?") {
		return nil, fmt.Errorf("the data folder %s has a question mark in its path; choose a folder without one", abs)
	}
	if err := os.MkdirAll(abs, dirPerm); err != nil {
		return nil, err
	}
	// a folder made earlier (or by the desktop app) may be readable by others
	if st, err := os.Stat(abs); err == nil {
		tighten(abs, st.Mode())
	}
	m := &Manager{dir: abs, open: map[string]*Household{}, lastUsed: map[string]time.Time{}, activity: map[string]uint64{}, locks: map[string]*sync.Mutex{},
		busy: map[string]*sync.Mutex{}, replacing: map[string]bool{}, summaries: map[string]cachedSummary{},
		backupNames: map[string]cachedName{}, validator: DefaultValidator{}, temps: map[string]bool{}, now: time.Now}
	m.auto.init()
	removeStaleTemps(abs)
	return m, nil
}

// SetValidator sets the checks run on every section, document and scenario
// body before it is saved (nil restores DefaultValidator).
func (m *Manager) SetValidator(v Validator) {
	if v == nil {
		v = DefaultValidator{}
	}
	m.mu.Lock()
	m.validator = v
	m.mu.Unlock()
}

func (m *Manager) currentValidator() Validator {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.validator
}

func (m *Manager) Dir() string { return m.dir }

func (m *Manager) Path(id string) string { return filepath.Join(m.dir, id+Ext) }

// tighten removes the group and other permission bits of a file or folder
// (no-op on Windows, which has no such bits).
func tighten(path string, mode fs.FileMode) {
	if runtime.GOOS == "windows" || mode.Perm()&0o077 == 0 {
		return
	}
	os.Chmod(path, mode.Perm()&^0o077)
}

// tightenFile makes a household file and its -wal and -shm files private (0600).
func tightenFile(path string) {
	for _, p := range []string{path, path + "-wal", path + "-shm"} {
		if st, err := os.Stat(p); err == nil && st.Mode().IsRegular() {
			tighten(p, st.Mode())
		}
	}
}

var idRe = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,63}$`)

// ValidID reports whether id is a legal household id: lowercase letters,
// digits and dashes, safe as a file name. New households get random ids
// (NewID); a file renamed by hand to another legal name still opens.
func ValidID(id string) bool { return idRe.MatchString(id) }

// idChars leaves out l, o, 0 and 1, which are easy to mix up when read aloud.
const idChars = "abcdefghijkmnpqrstuvwxyz23456789"

// NewID returns a random household id: 10 characters (50 bits), starting
// with a letter.
func NewID() string {
	b := make([]byte, 10)
	rand.Read(b)
	for i := range b {
		n := len(idChars)
		if i == 0 {
			n = 24 // letters only
		}
		b[i] = idChars[int(b[i])%n]
	}
	return string(b)
}

// Exists reports whether household file id is in the data folder.
func (m *Manager) Exists(id string) bool {
	if !ValidID(id) {
		return false
	}
	st, err := os.Stat(m.Path(id))
	return err == nil && st.Mode().IsRegular()
}

// newIDLocked returns a random id no household (or backup folder of a
// deleted household) uses. The caller holds fileMu.
func (m *Manager) newIDLocked() string {
	for {
		id := NewID()
		if _, err := os.Lstat(m.Path(id)); !errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if _, err := os.Lstat(m.BackupDir(id)); !errors.Is(err, fs.ErrNotExist) {
			continue
		}
		return id
	}
}

// dsn opens a household file. trusted_schema(0): functions and virtual tables
// named inside the file's own schema are not trusted (a household file can
// come from somebody else). Write transactions start with BEGIN IMMEDIATE.
func dsn(path string) string {
	return path + "?_pragma=foreign_keys(1)&_pragma=journal_mode(WAL)&_pragma=busy_timeout(15000)&_pragma=synchronous(NORMAL)&_pragma=trusted_schema(0)&_txlock=immediate"
}

func openDB(path string) (*sql.DB, error) {
	db, err := sql.Open("sqlite", dsn(path))
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(8)
	db.SetMaxIdleConns(4)
	db.SetConnMaxIdleTime(5 * time.Minute)
	if err := db.Ping(); err != nil {
		db.Close()
		return nil, err
	}
	return db, nil
}

// openPlain opens a file that is not in use by the manager (a temporary copy
// being created, checked or prepared) with a single connection.
func openPlain(path string, readOnly bool) (*sql.DB, error) {
	q := "?_pragma=busy_timeout(5000)&_pragma=trusted_schema(0)&_pragma=foreign_keys(0)"
	if readOnly {
		q += "&_pragma=query_only(1)"
	}
	db, err := sql.Open("sqlite", path+q)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	if err := db.Ping(); err != nil {
		db.Close()
		return nil, err
	}
	return db, nil
}

func (m *Manager) writeLock(id string) *sync.Mutex {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.writeLockLocked(id)
}

func (m *Manager) writeLockLocked(id string) *sync.Mutex {
	l, ok := m.locks[id]
	if !ok {
		l = &sync.Mutex{}
		m.locks[id] = l
	}
	return l
}

// busyLock returns the lock held during whole-file operations of a household
// (backup, restore of a backup, delete).
func (m *Manager) busyLock(id string) *sync.Mutex {
	m.mu.Lock()
	defer m.mu.Unlock()
	l, ok := m.busy[id]
	if !ok {
		l = &sync.Mutex{}
		m.busy[id] = l
	}
	return l
}

// Open returns the (cached) household file id, bringing it up to date first.
// A missing file gives an error wrapping fs.ErrNotExist.
func (m *Manager) Open(id string) (*Household, error) {
	return m.openHousehold(id, true)
}

// Automatic backups do not count as a fresh user opening the household.
func (m *Manager) openHousehold(id string, touch bool) (*Household, error) {
	if !ValidID(id) {
		return nil, fmt.Errorf("invalid household id %q: %w", id, fs.ErrNotExist)
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if h, ok := m.open[id]; ok {
		if touch {
			m.lastUsed[id] = m.now()
			m.activity[id]++
		}
		return h, nil
	}
	if m.replacing[id] {
		return nil, ErrReplacing
	}
	path := m.Path(id)
	if st, err := os.Stat(path); err != nil || !st.Mode().IsRegular() {
		return nil, fmt.Errorf("household file %q not found: %w", id, fs.ErrNotExist)
	}
	tightenFile(path) // copied in by hand, or made by an older version
	// look at the header before SQLite opens it: opening switches the file to
	// write-ahead logging, which would change a file that is not ours
	if err := checkHeader(path); err != nil {
		return nil, err
	}
	// the restore checks, for a file copied into the data folder by hand: a
	// trigger would run on every later save
	if err := refuseForeignCode(context.Background(), id, path); err != nil {
		return nil, err
	}
	db, err := openDB(path)
	if err != nil {
		return nil, err
	}
	if err := migrate(context.Background(), db); err != nil {
		db.Close()
		return nil, err
	}
	h := &Household{ID: id, db: db, lock: m.writeLockLocked(id), m: m}
	m.open[id] = h
	m.lastUsed[id] = m.now()
	if touch {
		m.activity[id]++
	}
	return h, nil
}

// refuseForeignCode answers ErrForeignCode for a household file that holds
// database code SerieX Tax never creates (see ForeignSchemaObject). It looks
// with a short read-only connection, so a refused file is left as it is.
func refuseForeignCode(ctx context.Context, id, path string) error {
	db, err := openPlain(path, true)
	if err != nil {
		return err
	}
	defer db.Close()
	what, err := ForeignSchemaObject(ctx, db)
	if err != nil {
		return err
	}
	if what != "" {
		log.Printf("household %s not opened: it contains a %s", id, what)
		return ErrForeignCode
	}
	return nil
}

// IsOpen reports whether household file id is open (cached).
func (m *Manager) IsOpen(id string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.open[id] != nil
}

// Close closes a household file (no-op when it is not open). Closing the last
// connection writes the -wal journal back into the .sxt file.
func (m *Manager) Close(id string) {
	m.mu.Lock()
	h := m.open[id]
	delete(m.open, id)
	delete(m.lastUsed, id)
	m.mu.Unlock()
	if h != nil {
		h.db.Close()
	}
}

// CloseAll closes every open household file (at shutdown).
func (m *Manager) CloseAll() {
	m.mu.Lock()
	open := m.open
	m.open = map[string]*Household{}
	m.lastUsed = map[string]time.Time{}
	m.mu.Unlock()
	for _, h := range open {
		h.db.Close()
	}
}

// Delete closes household file id and removes it with its -wal and -shm
// files. Its backups are kept, and it is first backed up ("on close") when it
// changed since its newest backup, so it can be restored as it was.
func (m *Manager) Delete(id string) error {
	if !m.Exists(id) {
		return fmt.Errorf("household file %q not found: %w", id, fs.ErrNotExist)
	}
	b := m.busyLock(id)
	b.Lock()
	defer b.Unlock()
	w := m.writeLock(id)
	w.Lock() // let a save that started finish
	defer w.Unlock()
	if m.auto.enabled() {
		_, openErr := m.Open(id)
		bk, err := m.autoBackupLocked(context.Background(), id, ReasonOnClose)
		m.reportAuto(id, ReasonOnClose, bk, err)
		if err != nil && openErr == nil {
			return apperr.Conflict("The household could not be backed up, so it was not deleted. Check the backup folder and try again.")
		}
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if h := m.open[id]; h != nil {
		h.db.Close()
		delete(m.open, id)
	}
	delete(m.summaries, id)
	path := m.Path(id)
	for _, p := range []string{path + "-wal", path + "-shm", path + "-journal"} {
		if err := os.Remove(p); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
	}
	if err := os.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return nil
}

// Replace closes household file id and puts the closed, checked household
// file src in its place (restore of a backup). The file cannot be opened
// while it is swapped, so nobody keeps writing to the old one.
func (m *Manager) Replace(id, src string) error {
	if !ValidID(id) {
		return fmt.Errorf("invalid household id %q", id)
	}
	w := m.writeLock(id)
	w.Lock() // let a save that started finish
	defer w.Unlock()
	return m.replaceLocked(id, src)
}

// replaceLocked is Replace for a caller that holds writeLock(id). A save
// waiting for that lock finds the old file closed and is refused, so it is
// never confirmed and then lost.
func (m *Manager) replaceLocked(id, src string) error {
	m.mu.Lock()
	h := m.open[id]
	delete(m.open, id)
	delete(m.summaries, id)
	m.replacing[id] = true
	m.mu.Unlock()
	defer func() {
		m.mu.Lock()
		delete(m.replacing, id)
		m.mu.Unlock()
	}()
	if h != nil {
		h.db.Close() // waits for the reads that have started
	}
	path := m.Path(id)
	os.Remove(path + "-wal")
	os.Remove(path + "-shm")
	os.Remove(path + "-journal")
	if err := os.Rename(src, path); err != nil {
		return err
	}
	m.forgetTemp(src)
	tightenFile(path)
	return nil
}

// Stat returns the size of a household file including its write-ahead log
// (recent changes not yet copied into the main file) and the time of the
// latest change of either.
func (m *Manager) Stat(id string) (int64, time.Time, error) {
	st, err := os.Stat(m.Path(id))
	if err != nil {
		return 0, time.Time{}, err
	}
	size, mod := st.Size(), st.ModTime()
	if w, err := os.Stat(m.Path(id) + "-wal"); err == nil {
		size += w.Size()
		if w.Size() > 0 && w.ModTime().After(mod) {
			mod = w.ModTime()
		}
	}
	return size, mod, nil
}

// ---------------------------------------------------------------------------
// Temporary files

// tempPrefix starts the names of temporary files in the data folder; List
// ignores them because they do not end in .sxt.
const tempPrefix = ".sxt-"

// newTemp creates an empty private file in the data folder (same file system
// as the households, so it can be renamed into place) and returns its path.
// purpose shows in the name ("copy", "restore", ...). The caller removes it
// with dropTemp, or moves it into place.
func (m *Manager) newTemp(purpose string) (string, error) {
	f, err := os.CreateTemp(m.dir, tempPrefix+purpose+"-*.tmp")
	if err != nil {
		return "", err
	}
	p := f.Name()
	m.trackTemp(p)
	if err := f.Close(); err != nil {
		m.dropTemp(p)
		return "", err
	}
	os.Chmod(p, filePerm)
	return p, nil
}

// trackTemp notes a temporary file of this process, so RemoveTemps can
// remove it if the server stops before the operation using it ends.
func (m *Manager) trackTemp(path string) {
	m.tempMu.Lock()
	m.temps[path] = true
	m.tempMu.Unlock()
}

// forgetTemp: the temporary file at path was moved into place.
func (m *Manager) forgetTemp(path string) {
	m.tempMu.Lock()
	delete(m.temps, path)
	m.tempMu.Unlock()
}

// dropTemp removes a temporary file with its journal files.
func (m *Manager) dropTemp(path string) {
	removeSQLiteFiles(path)
	m.forgetTemp(path)
}

// RemoveTemps removes the temporary files of operations that have not ended
// (an upload or a copy cut off by the server stopping). Call it last when
// the server stops.
func (m *Manager) RemoveTemps() {
	m.tempMu.Lock()
	paths := make([]string, 0, len(m.temps))
	for p := range m.temps {
		paths = append(paths, p)
	}
	m.temps = map[string]bool{}
	m.tempMu.Unlock()
	for _, p := range paths {
		removeSQLiteFiles(p)
	}
}

// removeSQLiteFiles removes a database file with its journal files.
func removeSQLiteFiles(path string) {
	os.Remove(path)
	os.Remove(path + "-wal")
	os.Remove(path + "-shm")
	os.Remove(path + "-journal")
}

// removeStaleTemps removes temporary files older than a day left in dir by a
// server that stopped in the middle of a copy, restore or backup: the data
// folder's .sxt-*.tmp files and the backup folders' .<name>.sxt.tmp files,
// with their journal files. Nothing else is touched.
func removeStaleTemps(dir string) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	for _, e := range entries {
		n := e.Name()
		ours := strings.HasPrefix(n, tempPrefix) || (strings.HasPrefix(n, ".") && strings.Contains(n, Ext+".tmp"))
		if e.IsDir() || !ours || !strings.Contains(n, ".tmp") {
			continue
		}
		if info, err := e.Info(); err == nil && time.Since(info.ModTime()) > 24*time.Hour {
			os.Remove(filepath.Join(dir, n))
		}
	}
}

// install moves a complete, closed household file into the data folder under
// a new random id. It never replaces a file.
func (m *Manager) install(tmp string) (string, error) {
	m.fileMu.Lock()
	defer m.fileMu.Unlock()
	id := m.newIDLocked()
	os.Remove(tmp + "-wal")
	os.Remove(tmp + "-shm")
	os.Remove(tmp + "-journal")
	if err := os.Rename(tmp, m.Path(id)); err != nil {
		return "", err
	}
	m.forgetTemp(tmp)
	tightenFile(m.Path(id))
	return id, nil
}

// ---------------------------------------------------------------------------
// The list of households

// Summary describes one household file (HouseholdSummary in the API).
type Summary struct {
	ID        string     `json:"id"`
	Name      string     `json:"name"`
	Years     []YearKind `json:"years"`
	CreatedAt string     `json:"createdAt"`
	UpdatedAt string     `json:"updatedAt"`
	SizeBytes int64      `json:"sizeBytes"`
	// Error is set (and the other fields are partly empty) when the file
	// could not be read; the list shows it so the user can delete it or
	// restore a backup.
	Error string `json:"error,omitempty"`
}

// YearKind is a tax year of a household in the list.
type YearKind struct {
	Year int    `json:"year"`
	Kind string `json:"kind"`
}

type fileSig struct {
	size, walSize int64
	mod, walMod   time.Time
}

type cachedSummary struct {
	sig fileSig
	s   Summary
}

func (m *Manager) sig(id string) (fileSig, error) {
	st, err := os.Stat(m.Path(id))
	if err != nil {
		return fileSig{}, err
	}
	s := fileSig{size: st.Size(), mod: st.ModTime()}
	if w, err := os.Stat(m.Path(id) + "-wal"); err == nil {
		s.walSize, s.walMod = w.Size(), w.ModTime()
	}
	return s, nil
}

// List describes every household file of the data folder, most recently
// changed first. It does not keep the files open: a file that is not open
// is read once with a short-lived connection and remembered until it changes.
func (m *Manager) List(ctx context.Context) ([]Summary, error) {
	entries, err := os.ReadDir(m.dir)
	if err != nil {
		return nil, err
	}
	out := []Summary{}
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), Ext) {
			continue
		}
		id := strings.TrimSuffix(e.Name(), Ext)
		if !ValidID(id) {
			continue
		}
		s, err := m.listed(ctx, id)
		if errors.Is(err, fs.ErrNotExist) {
			continue // deleted meanwhile
		}
		if err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].UpdatedAt != out[j].UpdatedAt {
			return out[i].UpdatedAt > out[j].UpdatedAt
		}
		if out[i].Name != out[j].Name {
			return out[i].Name < out[j].Name
		}
		return out[i].ID < out[j].ID
	})
	return out, nil
}

// listed returns the summary of one household of the list.
func (m *Manager) listed(ctx context.Context, id string) (Summary, error) {
	m.mu.Lock()
	h := m.open[id]
	m.mu.Unlock()
	if h != nil {
		s, err := h.Summary(ctx)
		if err == nil || errors.Is(err, fs.ErrNotExist) || ctx.Err() != nil {
			return s, err
		}
		// closed meanwhile (deleted or replaced): read it from the file below
	}
	// the file is read while holding mu, so Delete and Replace (which hold it
	// while they remove or swap the file) cannot remove it under the reader:
	// SQLite would create an empty file in its place
	m.mu.Lock()
	defer m.mu.Unlock()
	sig, err := m.sig(id)
	if err != nil {
		return Summary{}, fmt.Errorf("household file %q not found: %w", id, fs.ErrNotExist)
	}
	if c, ok := m.summaries[id]; ok && c.sig == sig {
		return c.s, nil
	}
	if m.replacing[id] {
		return Summary{ID: id, Name: id, Years: []YearKind{}, SizeBytes: sig.size + sig.walSize,
			UpdatedAt: FormatTime(sig.mod), Error: "This household is being restored from a backup."}, nil
	}
	s, err := readSummary(ctx, m.Path(id))
	if ctx.Err() != nil {
		return Summary{}, ctx.Err()
	}
	s.ID = id
	// remember the answer until the file changes, unless the error may pass
	// (a damaged file is read again each time, in case it was a busy moment)
	keep := err == nil || errors.Is(err, ErrNotHousehold) || errors.Is(err, ErrNewerVersion) || errors.Is(err, ErrForeignCode)
	if err != nil {
		s = Summary{ID: id, Name: id, Years: []YearKind{}, UpdatedAt: FormatTime(sig.mod), Error: OpenErrorText(err)}
	}
	// reading may have written the -wal journal back into the file
	if after, err := m.sig(id); err == nil {
		sig = after
	}
	s.SizeBytes = sig.size + sig.walSize
	if keep {
		m.summaries[id] = cachedSummary{sig: sig, s: s}
	}
	return s, nil
}

// OpenErrorText is the plain explanation of an error opening or reading a
// household file.
func OpenErrorText(err error) string {
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return "This household file is no longer there."
	case errors.Is(err, ErrNotHousehold):
		return "SerieX couldn't read this file: it is not a SerieX Tax household file."
	case errors.Is(err, ErrNewerVersion):
		return "This household was made by a newer SerieX Tax. Update SerieX to open it."
	case errors.Is(err, ErrReplacing):
		return "This household is being restored from a backup. Try again in a moment."
	case errors.Is(err, ErrForeignCode):
		return "SerieX couldn't open this file safely: another program changed it. Restore it from a backup."
	}
	return "SerieX couldn't read this file. It may be damaged; restore it from a backup."
}

// readSummary reads the summary of a household file that is not open, with
// a short-lived read-only connection (no migration, nothing kept open).
func readSummary(ctx context.Context, path string) (Summary, error) {
	if err := checkHeader(path); err != nil {
		return Summary{}, err
	}
	db, err := openPlain(path, true)
	if err != nil {
		return Summary{}, err
	}
	defer db.Close()
	if _, err := fileVersion(ctx, db); err != nil {
		return Summary{}, err
	}
	// Open refuses such a file, so the list says so
	if what, err := ForeignSchemaObject(ctx, db); err != nil || what != "" {
		if err != nil {
			return Summary{}, err
		}
		return Summary{}, ErrForeignCode
	}
	return summaryOf(ctx, db)
}

// summaryOf reads the name, dates and years of a household (size and id are
// filled in by the caller).
func summaryOf(ctx context.Context, q Q) (Summary, error) {
	var s Summary
	if err := q.QueryRowContext(ctx, `SELECT name, created_at, updated_at FROM household WHERE id = 1`).
		Scan(&s.Name, &s.CreatedAt, &s.UpdatedAt); err != nil {
		return Summary{}, err
	}
	rows, err := q.QueryContext(ctx, `SELECT year, kind FROM years ORDER BY year`)
	if err != nil {
		return Summary{}, err
	}
	defer rows.Close()
	s.Years = []YearKind{}
	for rows.Next() {
		var y YearKind
		if err := rows.Scan(&y.Year, &y.Kind); err != nil {
			return Summary{}, err
		}
		s.Years = append(s.Years, y)
	}
	return s, rows.Err()
}

// ---------------------------------------------------------------------------
// Small shared helpers

// TimeFormat is the format of every timestamp the store writes: RFC 3339 in
// UTC with milliseconds, always the same width, so timestamps also sort
// correctly as text (two changes within one second keep their order).
const TimeFormat = "2006-01-02T15:04:05.000Z07:00"

// Now is the current timestamp (TimeFormat).
func Now() string { return FormatTime(time.Now()) }

// FormatTime formats t as a store timestamp (TimeFormat, UTC).
func FormatTime(t time.Time) string { return t.UTC().Format(TimeFormat) }

// Today is the local date YYYY-MM-DD.
func Today() string { return time.Now().Format("2006-01-02") }

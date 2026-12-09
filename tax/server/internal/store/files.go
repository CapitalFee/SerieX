package store

import (
	"bufio"
	"bytes"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log"
	"net/http"
	"os"
	"sort"
	"strings"
	"sync"

	"seriextax/internal/apperr"
)

// MaxUploadBytes is the largest household file accepted by a restore (far
// above any real household; free disk space is checked too).
const MaxUploadBytes = 512 << 20

// vacuumInto writes a consistent copy of an open database to path, a new
// empty private file (SQLite would otherwise create it with the default
// permissions). It is a read transaction: other windows keep working.
func vacuumInto(ctx context.Context, db *sql.DB, path string) error {
	f, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE|os.O_TRUNC, filePerm)
	if err != nil {
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	_, err = db.ExecContext(ctx, `VACUUM INTO ?`, path)
	return err
}

// copyFile copies src to dst, a new private file.
func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, filePerm)
	if err != nil {
		return err
	}
	_, err = io.Copy(out, in)
	if cerr := out.Close(); err == nil {
		err = cerr
	}
	return err
}

// notFound is the API answer for a household that is not in the data folder.
func notFound() error {
	return apperr.NotFound("This household is not in the list of households (it may have been deleted).")
}

// openForCopy opens household id for a copy, a download or a backup.
func (m *Manager) openForCopy(id string) (*Household, error) {
	h, err := m.openHousehold(id, false)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, notFound()
	}
	if err != nil {
		return nil, apperr.Conflict("%s", OpenErrorText(err))
	}
	return h, nil
}

// Copy makes a copy of household id under a new id with the given name and
// returns the new id. The copy gets a new file identity.
func (m *Manager) Copy(ctx context.Context, id, name string) (string, error) {
	name, err := CleanName("name", name)
	if err != nil {
		return "", err
	}
	h, err := m.openForCopy(id)
	if err != nil {
		return "", err
	}
	tmp, err := m.newTemp("copy")
	if err != nil {
		return "", err
	}
	defer m.dropTemp(tmp)
	if err := vacuumInto(ctx, h.db, tmp); err != nil {
		return "", m.diskError(err, "copy")
	}
	db, err := openPlain(tmp, false)
	if err != nil {
		return "", err
	}
	now := Now()
	_, err = db.ExecContext(ctx, `UPDATE household SET name = ?, created_at = ?, updated_at = ? WHERE id = 1`, name, now, now)
	if err == nil {
		err = setFileUID(ctx, db)
	}
	if cerr := db.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return "", err
	}
	return m.install(tmp)
}

// DownloadCopy makes a consistent copy of household id in a private
// temporary file, for a download. It returns the copy opened for reading,
// the household name and done, which closes and removes the copy.
func (m *Manager) DownloadCopy(ctx context.Context, id string) (*os.File, string, func(), error) {
	h, err := m.openForCopy(id)
	if err != nil {
		return nil, "", nil, err
	}
	name, err := h.Name(ctx)
	if err != nil {
		return nil, "", nil, err
	}
	tmp, err := m.newTemp("download")
	if err != nil {
		return nil, "", nil, err
	}
	if err := vacuumInto(ctx, h.db, tmp); err != nil {
		m.dropTemp(tmp)
		return nil, "", nil, m.diskError(err, "copy")
	}
	f, err := os.Open(tmp)
	if err != nil {
		m.dropTemp(tmp)
		return nil, "", nil, err
	}
	done := func() {
		f.Close()
		m.dropTemp(tmp)
	}
	return f, name, done, nil
}

// diskError gives a plain message for a copy that failed for lack of disk space.
func (m *Manager) diskError(err error, what string) error {
	if isNoSpace(err) || strings.Contains(strings.ToLower(err.Error()), "disk is full") {
		return apperr.Conflict("There is not enough free disk space to make the %s.", what)
	}
	return fmt.Errorf("%s: %w", what, err)
}

// ---------------------------------------------------------------------------
// Restoring an uploaded household file

// Upload is a household file received for a restore: checked, up to date
// and waiting in a temporary file until Install (or Discard).
type Upload struct {
	m    *Manager
	path string
	// Name is the household name stored in the file.
	Name string
	once sync.Once
}

// Discard removes the temporary file of an upload that is not installed.
func (u *Upload) Discard() {
	u.once.Do(func() { u.m.dropTemp(u.path) })
}

// notHouseholdFile is the answer for an upload that is not a household file.
func notHouseholdFile() error {
	return apperr.Validation("file", "This file is not a SerieX Tax household file or backup.")
}

// Receive reads an uploaded household file (a download or a backup) from r
// into a private temporary file and checks it (CheckFile). size is the
// length announced by the client (-1 when unknown), used to check the free
// disk space before anything is written.
func (m *Manager) Receive(ctx context.Context, r io.Reader, size int64) (*Upload, error) {
	if free := diskFree(m.dir); free >= 0 && size > 0 && size*2+(64<<20) > free {
		return nil, apperr.Validation("file", "There is not enough free disk space to restore this file (%s needed, %s free).",
			fmtBytes(size*2+(64<<20)), fmtBytes(free))
	}
	// a household file starts with the SQLite header: anything else is refused
	// before it is written to disk
	br := bufio.NewReaderSize(r, 64<<10)
	head, err := br.Peek(len(sqliteHeader))
	if err != nil && len(head) == 0 {
		var mbe *http.MaxBytesError
		if errors.As(err, &mbe) {
			return nil, tooLarge()
		}
		if errors.Is(err, io.EOF) {
			return nil, apperr.Validation("file", "Choose the household file to restore (the upload was empty).")
		}
		return nil, apperr.BadRequest("The upload could not be read. Try again.")
	}
	if !bytes.Equal(head, sqliteHeader) {
		return nil, notHouseholdFile()
	}
	tmp, err := m.newTemp("restore")
	if err != nil {
		return nil, err
	}
	u := &Upload{m: m, path: tmp}
	out, err := os.OpenFile(tmp, os.O_WRONLY|os.O_TRUNC, filePerm)
	if err != nil {
		u.Discard()
		return nil, err
	}
	n, err := io.Copy(out, io.LimitReader(br, MaxUploadBytes+1))
	if cerr := out.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		u.Discard()
		var mbe *http.MaxBytesError
		switch {
		case errors.As(err, &mbe):
			return nil, tooLarge()
		case isNoSpace(err):
			return nil, apperr.Validation("file", "There is not enough free disk space to restore this file.")
		case ctx.Err() != nil:
			return nil, ctx.Err()
		}
		return nil, apperr.BadRequest("The uploaded file could not be read. Try again.")
	}
	if n > MaxUploadBytes {
		u.Discard()
		return nil, tooLarge()
	}
	name, err := CheckFile(ctx, tmp)
	if err != nil {
		u.Discard()
		return nil, err
	}
	u.Name = name
	return u, nil
}

func tooLarge() error {
	return apperr.New(http.StatusRequestEntityTooLarge, apperr.CodeValidation,
		"The file is too large to be a household file (%s maximum).", fmtBytes(MaxUploadBytes))
}

// Install adds a received household file to the data folder under a new id
// and returns the id. name, when not empty, replaces the household name
// stored in the file. It never replaces an existing household.
func (m *Manager) Install(ctx context.Context, u *Upload, name string) (string, error) {
	defer u.Discard()
	if strings.TrimSpace(name) == "" {
		name = u.Name
	}
	name, err := CleanName("name", name)
	if err != nil {
		return "", err
	}
	db, err := openPlain(u.path, false)
	if err != nil {
		return "", err
	}
	// restored now: it goes to the top of the list
	_, err = db.ExecContext(ctx, `UPDATE household SET name = ?, updated_at = ? WHERE id = 1`, name, Now())
	if err == nil {
		err = setFileUID(ctx, db)
	}
	if cerr := db.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return "", err
	}
	return m.install(u.path)
}

// ---------------------------------------------------------------------------
// Checking a household file that comes from outside (upload or backup)

// CheckFile checks that the file at path is a complete SerieX Tax household
// file this version can open and returns its household name. It brings the
// file up to date, so call it only on a private copy.
func CheckFile(ctx context.Context, path string) (string, error) {
	if err := checkHeader(path); err != nil {
		if errors.Is(err, ErrNotHousehold) {
			return "", notHouseholdFile()
		}
		return "", err
	}
	db, err := openPlain(path, true)
	if err != nil {
		return "", notHouseholdFile()
	}
	defer db.Close()
	// before anything writes to the file: refuse database code hidden in it
	what, err := ForeignSchemaObject(ctx, db)
	if err != nil {
		return "", notHouseholdFile()
	}
	if what != "" {
		return "", apperr.Validation("file", "This file contains database code that SerieX Tax never creates (a %s). It was changed by another program, so it cannot be restored.", what)
	}
	v, err := fileVersion(ctx, db)
	if errors.Is(err, ErrNewerVersion) {
		return "", apperr.Validation("file", "This household was saved by a newer version of SerieX Tax (file version %d, this version reads up to %d). Update SerieX Tax to restore it.", v, SchemaVersion())
	}
	if err != nil {
		return "", notHouseholdFile()
	}
	var check string
	if err := db.QueryRowContext(ctx, `PRAGMA quick_check`).Scan(&check); err != nil || check != "ok" {
		if check == "" && err != nil {
			check = err.Error()
		}
		// SQLite's report is for the log only: it means nothing to the user
		log.Printf("restore refused: the file failed the database check: %s", strings.ReplaceAll(check, "\n", " / "))
		return "", apperr.Validation("file", "The household file is damaged and cannot be restored. Try another copy or a backup.")
	}
	db.Close()
	missing, err := checkSchema(ctx, path)
	if err != nil {
		return "", err
	}
	if missing != "" {
		return "", apperr.Validation("file", "This household file is damaged or incomplete (%s). It cannot be restored.", missing)
	}
	return checkContent(ctx, path)
}

// checkContent checks the rows of an up-to-date household file: the
// household row, JSON bodies and links between rows. Sections of a year the
// file does not have are removed (they could never be shown).
func checkContent(ctx context.Context, path string) (string, error) {
	db, err := openPlain(path, false)
	if err != nil {
		return "", err
	}
	defer db.Close()
	var name string
	if err := db.QueryRowContext(ctx, `SELECT name FROM household WHERE id = 1`).Scan(&name); err != nil {
		return "", apperr.Validation("file", "This household file is damaged or incomplete (the household is missing). It cannot be restored.")
	}
	for _, t := range []string{"sections", "documents", "scenarios"} {
		var n int
		if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM `+t+` WHERE json_valid(data) = 0 OR json_type(data) <> 'object'`).Scan(&n); err != nil {
			return "", err
		}
		if n > 0 {
			return "", apperr.Validation("file", "This household file is damaged (%d of its %s are not readable). It cannot be restored.", n, t)
		}
	}
	rows, err := db.QueryContext(ctx, `PRAGMA foreign_key_check`)
	if err != nil {
		return "", err
	}
	broken := rows.Next()
	rows.Close()
	if broken {
		return "", apperr.Validation("file", "This household file is damaged (documents or plans of a tax year it does not have). It cannot be restored.")
	}
	if _, err := db.ExecContext(ctx, `DELETE FROM sections WHERE year <> 0 AND year NOT IN (SELECT year FROM years)`); err != nil {
		return "", err
	}
	return name, nil
}

// ForeignSchemaObject reports the first part of a household file's database
// that SerieX Tax never creates and that could run code: a trigger (it
// would change data on every later save), a view or a virtual table. "" when
// there is none. A file that has one was made or changed by another program,
// so it must not be opened.
func ForeignSchemaObject(ctx context.Context, db *sql.DB) (string, error) {
	var typ, name string
	err := db.QueryRowContext(ctx, `SELECT type, name FROM sqlite_master
		WHERE type IN ('trigger', 'view') OR (type = 'table' AND name IN
			(SELECT name FROM pragma_table_list WHERE type = 'virtual'))
		ORDER BY type, name LIMIT 1`).Scan(&typ, &name)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	if typ == "table" {
		typ = "virtual table"
	}
	return fmt.Sprintf("%s %q", typ, name), nil
}

var (
	refMu      sync.Mutex
	refTables  map[string]map[string]bool
	refIndexes map[string]bool
)

// referenceSchema: the tables, columns and indexes of a new household file.
func referenceSchema(ctx context.Context) (map[string]map[string]bool, map[string]bool, error) {
	refMu.Lock()
	defer refMu.Unlock()
	if refTables != nil {
		return refTables, refIndexes, nil
	}
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		return nil, nil, err
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	if err := initFile(ctx, db, nil); err != nil {
		return nil, nil, err
	}
	t, err := schemaTables(ctx, db)
	if err != nil {
		return nil, nil, err
	}
	ix, err := schemaNames(ctx, db, "index")
	if err != nil {
		return nil, nil, err
	}
	refIndexes = map[string]bool{}
	for _, n := range ix {
		refIndexes[n] = true
	}
	refTables = t
	return t, refIndexes, nil
}

// schemaTables returns the tables and columns of a database (sqlite_master).
func schemaTables(ctx context.Context, db *sql.DB) (map[string]map[string]bool, error) {
	names, err := schemaNames(ctx, db, "table")
	if err != nil {
		return nil, err
	}
	out := map[string]map[string]bool{}
	for _, n := range names {
		cols := map[string]bool{}
		crs, err := db.QueryContext(ctx, `SELECT name FROM pragma_table_info(?)`, n)
		if err != nil {
			return nil, err
		}
		for crs.Next() {
			var c string
			if err := crs.Scan(&c); err != nil {
				crs.Close()
				return nil, err
			}
			cols[c] = true
		}
		crs.Close()
		out[n] = cols
	}
	return out, nil
}

// schemaNames lists the objects of one type ("table", "index") of a
// database, leaving out SQLite's own (sqlite_*).
func schemaNames(ctx context.Context, db *sql.DB, typ string) ([]string, error) {
	rows, err := db.QueryContext(ctx, `SELECT name FROM sqlite_master WHERE type = ? AND name NOT LIKE 'sqlite\_%' ESCAPE '\'`, typ)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var names []string
	for rows.Next() {
		var n string
		if err := rows.Scan(&n); err != nil {
			return nil, err
		}
		names = append(names, n)
	}
	return names, rows.Err()
}

// checkSchema brings the household file at path up to date and reports the
// first table or column it lacks ("" when it is complete). Indexes that
// SerieX Tax does not create are removed. Call it only after
// ForeignSchemaObject found nothing: bringing the file up to date writes to it.
func checkSchema(ctx context.Context, path string) (string, error) {
	db, err := openPlain(path, false)
	if err != nil {
		return "", err
	}
	defer db.Close()
	if what, err := ForeignSchemaObject(ctx, db); err != nil || what != "" {
		if err != nil {
			return "", err
		}
		return "it contains a " + what, nil
	}
	if err := migrate(ctx, db); err != nil {
		return "it could not be brought up to date", nil
	}
	ref, refIx, err := referenceSchema(ctx)
	if err != nil {
		return "", err
	}
	have, err := schemaTables(ctx, db)
	if err != nil {
		return "", err
	}
	var tables []string
	for t := range ref {
		tables = append(tables, t)
	}
	sort.Strings(tables)
	for _, t := range tables {
		cols, ok := have[t]
		if !ok {
			return "table " + t + " is missing", nil
		}
		var names []string
		for c := range ref[t] {
			names = append(names, c)
		}
		sort.Strings(names)
		for _, c := range names {
			if !cols[c] {
				return "column " + t + "." + c + " is missing", nil
			}
		}
	}
	ix, err := schemaNames(ctx, db, "index")
	if err != nil {
		return "", err
	}
	for _, n := range ix {
		if !refIx[n] {
			if _, err := db.ExecContext(ctx, `DROP INDEX "`+strings.ReplaceAll(n, `"`, `""`)+`"`); err != nil {
				return "", err
			}
		}
	}
	return "", nil
}

func fmtBytes(n int64) string {
	switch {
	case n >= 1<<30:
		return fmt.Sprintf("%.1f GB", float64(n)/(1<<30))
	case n >= 1<<20:
		return fmt.Sprintf("%.0f MB", float64(n)/(1<<20))
	}
	return fmt.Sprintf("%d KB", (n+1023)/1024)
}

package store

import (
	"context"
	"crypto/rand"
	"database/sql"
	"database/sql/driver"
	_ "embed"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"strconv"
)

//go:embed schema.sql
var schemaSQL string

// migrations bring a household file from one schema version to the next:
// migrations[0] turns version 1 (schema.sql) into version 2, and so on. A new
// file runs them too, right after schema.sql, so old and new files always end
// up with the same tables. To change the schema, append a function here
// (never edit schema.sql or an earlier migration); restore checks compare
// files with the result automatically. Migrations run with foreign keys off,
// so a table other tables refer to can be rebuilt (rebuildTable); the links
// between rows are checked before the upgrade is saved.
var migrations = []func(ctx context.Context, tx *sql.Tx) error{
	// version 2: a tax year can also hold only last year's key numbers
	// (kind "prior"); version 1 allowed only "return" and "planning"
	func(ctx context.Context, tx *sql.Tx) error {
		return rebuildTable(ctx, tx, "years", `(
  year       INTEGER PRIMARY KEY,
  kind       TEXT NOT NULL CHECK (kind IN ('return', 'planning', 'prior')),
  status     TEXT NOT NULL DEFAULT '',
  created_at TEXT NOT NULL,
  updated_at TEXT NOT NULL
)`, "year, kind, status, created_at, updated_at")
	},
	// Version 3 keeps strategy worksheets with the household and its backups.
	func(ctx context.Context, tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `CREATE TABLE worksheets (
          year INTEGER NOT NULL REFERENCES years(year) ON DELETE CASCADE,
          id TEXT NOT NULL, name TEXT NOT NULL, tool TEXT NOT NULL, origin TEXT NOT NULL, rev INTEGER NOT NULL,
          updated_at TEXT NOT NULL, data TEXT NOT NULL, report TEXT NOT NULL, PRIMARY KEY(year,id)
        ) WITHOUT ROWID`)
		return err
	},
	// Version 4 stores optional planning interview answers in the household year.
	func(ctx context.Context, tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `CREATE TABLE planning_answers(
            year INTEGER NOT NULL REFERENCES years(year) ON DELETE CASCADE,
            question TEXT NOT NULL, answer TEXT NOT NULL, PRIMARY KEY(year,question)
        ) WITHOUT ROWID`)
		return err
	},
}

// rebuildTable gives table a new definition (columns and constraints in
// parentheses) and copies cols over, the way SQLite advises for changes
// ALTER TABLE cannot make. Other tables keep referring to it by name. It must
// run with foreign keys off: dropping the old table would otherwise delete
// the rows that refer to it.
func rebuildTable(ctx context.Context, tx *sql.Tx, table, def, cols string) error {
	for _, q := range []string{
		`CREATE TABLE ` + table + `_new ` + def,
		`INSERT INTO ` + table + `_new(` + cols + `) SELECT ` + cols + ` FROM ` + table,
		`DROP TABLE ` + table,
		`ALTER TABLE ` + table + `_new RENAME TO ` + table,
	} {
		if _, err := tx.ExecContext(ctx, q); err != nil {
			return err
		}
	}
	return nil
}

// SchemaVersion is the schema version this build writes (meta.schema_version).
func SchemaVersion() int { return len(migrations) + 1 }

var sqliteHeader = []byte("SQLite format 3\x00")

// checkHeader reads the SQLite header of a file and checks that it is a
// SerieX Tax household file (application id), without opening it with SQLite.
func checkHeader(path string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	head := make([]byte, 100)
	if _, err := io.ReadFull(f, head); err != nil {
		return ErrNotHousehold
	}
	if string(head[:16]) != string(sqliteHeader) || binary.BigEndian.Uint32(head[68:72]) != ApplicationID {
		return ErrNotHousehold
	}
	return nil
}

// fileVersion checks the marks of a household file inside the database
// (meta.app) and returns its schema version.
func fileVersion(ctx context.Context, q Q) (int, error) {
	var app, v string
	if err := q.QueryRowContext(ctx, `SELECT value FROM meta WHERE key = 'app'`).Scan(&app); err != nil || app != AppName {
		return 0, ErrNotHousehold
	}
	if err := q.QueryRowContext(ctx, `SELECT value FROM meta WHERE key = 'schema_version'`).Scan(&v); err != nil {
		return 0, ErrNotHousehold
	}
	n, err := strconv.Atoi(v)
	if err != nil || n < 1 {
		return 0, ErrNotHousehold
	}
	if n > SchemaVersion() {
		return n, ErrNewerVersion
	}
	return n, nil
}

// migrate brings an opened household file up to date. The migrations run on
// one connection with foreign keys off (they cannot be turned off inside a
// transaction), which gets them back on before it is used again.
func migrate(ctx context.Context, db *sql.DB) error {
	v, err := fileVersion(ctx, db)
	if err != nil {
		return err
	}
	if v == SchemaVersion() {
		return nil
	}
	conn, err := db.Conn(ctx)
	if err != nil {
		return err
	}
	defer conn.Close()
	var fk int
	if err := conn.QueryRowContext(ctx, `PRAGMA foreign_keys`).Scan(&fk); err != nil {
		return err
	}
	if fk == 1 {
		if _, err := conn.ExecContext(ctx, `PRAGMA foreign_keys = OFF`); err != nil {
			return err
		}
		defer func() {
			if _, err := conn.ExecContext(context.WithoutCancel(ctx), `PRAGMA foreign_keys = ON`); err != nil {
				// never hand out a connection that skips the checks
				conn.Raw(func(any) error { return driver.ErrBadConn })
			}
		}()
	}
	tx, err := conn.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	// another program may have upgraded the file meanwhile
	if v, err = fileVersion(ctx, tx); err != nil || v == SchemaVersion() {
		return err
	}
	if err := upgrade(ctx, tx, v); err != nil {
		return err
	}
	return tx.Commit()
}

// upgrade runs the migrations after schema version from inside tx (foreign
// keys off) and checks the links between rows afterwards.
func upgrade(ctx context.Context, tx *sql.Tx, from int) error {
	for v := from; v < SchemaVersion(); v++ {
		if err := migrations[v-1](ctx, tx); err != nil {
			return fmt.Errorf("upgrade household file to version %d: %w", v+1, err)
		}
	}
	rows, err := tx.QueryContext(ctx, `PRAGMA foreign_key_check`)
	if err != nil {
		return err
	}
	broken := rows.Next()
	if err := rows.Close(); err != nil {
		return err
	}
	if broken {
		return fmt.Errorf("upgrade household file to version %d: rows refer to missing rows", SchemaVersion())
	}
	_, err = tx.ExecContext(ctx, `UPDATE meta SET value = ? WHERE key = 'schema_version'`, strconv.Itoa(SchemaVersion()))
	return err
}

// initFile turns the empty database db (one connection) into a household
// file of the current version and runs fill in the same transaction.
func initFile(ctx context.Context, db *sql.DB, fill func(tx *sql.Tx) error) error {
	// the application id lives in the file header, outside any table; the
	// migrations need foreign keys off
	if _, err := db.ExecContext(ctx, fmt.Sprintf(`PRAGMA application_id = %d`, ApplicationID)); err != nil {
		return err
	}
	if _, err := db.ExecContext(ctx, `PRAGMA foreign_keys = OFF`); err != nil {
		return err
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, schemaSQL); err != nil {
		return fmt.Errorf("apply schema: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO meta(key, value) VALUES
		('app', ?), ('schema_version', '1'), ('file_uid', ?), ('rev_seq', '0'), ('change_seq', '0')`,
		AppName, NewFileUID()); err != nil {
		return err
	}
	if err := upgrade(ctx, tx, 1); err != nil {
		return err
	}
	if fill != nil {
		if err := fill(tx); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// NewFileUID returns a new random file identity (meta.file_uid). A copy, a
// restored file and a file restored from a backup get a new one, so later
// features (a file password, links to other apps) can tell them apart.
func NewFileUID() string {
	b := make([]byte, 12)
	rand.Read(b)
	return hex.EncodeToString(b)
}

// setFileUID gives a household file a new identity.
func setFileUID(ctx context.Context, q Q) error {
	_, err := q.ExecContext(ctx, `INSERT INTO meta(key, value) VALUES('file_uid', ?)
		ON CONFLICT(key) DO UPDATE SET value = excluded.value`, NewFileUID())
	return err
}

// metaInt reads an integer meta value (0 when missing).
func metaInt(ctx context.Context, q Q, key string) (int64, error) {
	var n int64
	err := q.QueryRowContext(ctx, `SELECT CAST(value AS INTEGER) FROM meta WHERE key = ?`, key).Scan(&n)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, nil
	}
	return n, err
}

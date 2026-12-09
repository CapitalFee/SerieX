-- SerieX Tax household file schema (SQLite), version 1.
-- One file per household (<data>/<id>.sxt) holding its tax years. A new file
-- is made from this script and then brought up to date by the migrations in
-- migrate.go, exactly like an old file, so this script stays at version 1:
-- later changes go into a new migration, never here.
-- The bodies of sections, documents and scenarios are JSON objects the store
-- keeps without interpreting them (internal/model defines and checks them).
-- Conventions:
--   * Timestamps are TEXT RFC3339 UTC with milliseconds (store.TimeFormat).
--   * Sections of year 0 belong to the household (people, ...); the others to
--     a row of years.
--   * rev: every save takes the next number of meta.rev_seq, so a rev is never
--     used twice in a file and only goes up (0 = never saved).
-- No triggers, views or virtual tables: a restored file that has one is
-- refused, because it could run code on later saves.

CREATE TABLE meta (
  key   TEXT PRIMARY KEY,
  value TEXT NOT NULL
);

-- the household (exactly one row)
CREATE TABLE household (
  id         INTEGER PRIMARY KEY CHECK (id = 1),
  name       TEXT NOT NULL,
  created_at TEXT NOT NULL,
  updated_at TEXT NOT NULL
);

-- the tax years of the household: a return to prepare or a year to plan
-- (migration 2 adds "prior": last year's key numbers only)
CREATE TABLE years (
  year       INTEGER PRIMARY KEY,
  kind       TEXT NOT NULL CHECK (kind IN ('return', 'planning')),
  status     TEXT NOT NULL DEFAULT '', -- free text set by the web client ("in progress", "printed final", ...)
  created_at TEXT NOT NULL,
  updated_at TEXT NOT NULL
);

-- named JSON bodies: household level (year 0) and per year (profile, itemized, ...)
CREATE TABLE sections (
  year       INTEGER NOT NULL,
  name       TEXT NOT NULL,
  rev        INTEGER NOT NULL,
  data       TEXT NOT NULL,
  updated_at TEXT NOT NULL,
  PRIMARY KEY (year, name)
) WITHOUT ROWID;

-- tax documents of a year (W-2, 1099s, ...); ids are never reused
CREATE TABLE documents (
  id         INTEGER PRIMARY KEY AUTOINCREMENT,
  year       INTEGER NOT NULL REFERENCES years(year) ON DELETE CASCADE,
  kind       TEXT NOT NULL,
  label      TEXT NOT NULL DEFAULT '',
  owner      TEXT NOT NULL DEFAULT '',
  sort       INTEGER NOT NULL DEFAULT 0,
  rev        INTEGER NOT NULL,
  data       TEXT NOT NULL,
  created_at TEXT NOT NULL,
  updated_at TEXT NOT NULL
);
CREATE INDEX ix_documents_year ON documents(year, sort, id);

-- plans of strategies for a year; ids are never reused
CREATE TABLE scenarios (
  id         INTEGER PRIMARY KEY AUTOINCREMENT,
  year       INTEGER NOT NULL REFERENCES years(year) ON DELETE CASCADE,
  name       TEXT NOT NULL,
  sort       INTEGER NOT NULL DEFAULT 0,
  rev        INTEGER NOT NULL,
  data       TEXT NOT NULL,
  created_at TEXT NOT NULL,
  updated_at TEXT NOT NULL
);
CREATE INDEX ix_scenarios_year ON scenarios(year, sort, id);

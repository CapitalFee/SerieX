package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"sync"

	"seriextax/internal/apperr"
)

// Household is an opened household file. Its methods check their input,
// run the validator on bodies and answer *apperr.Error values the HTTP layer
// sends as they are (not found, stale rev, ...).
type Household struct {
	ID   string
	db   *sql.DB
	lock *sync.Mutex
	m    *Manager
}

// DB is the database of the household, for reads outside the methods below.
// Writes go through Write.
func (h *Household) DB() *sql.DB { return h.db }

// Write runs fn in a write transaction (BEGIN IMMEDIATE), one at a time per
// household, and stamps the household (and tax year year, unless 0) as
// changed. Inside fn use only tx for database access.
func (h *Household) Write(ctx context.Context, year int, fn func(tx *sql.Tx) error) error {
	return h.write(ctx, year, func(tx *sql.Tx, _ string) error { return fn(tx) })
}

// write is Write that hands fn the time of the change, so the records it
// saves carry the same updated_at as the household and the year.
func (h *Household) write(ctx context.Context, year int, fn func(tx *sql.Tx, now string) error) error {
	h.lock.Lock()
	defer h.lock.Unlock()
	tx, err := h.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	now := Now()
	if err := fn(tx, now); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE household SET updated_at = ? WHERE id = 1`, now); err != nil {
		return err
	}
	if year != 0 {
		if _, err := tx.ExecContext(ctx, `UPDATE years SET updated_at = ? WHERE year = ?`, now, year); err != nil {
			return err
		}
	}
	// counts the changes, so an automatic backup can skip a household that
	// did not change since its last backup
	if _, err := tx.ExecContext(ctx, `INSERT INTO meta(key, value) VALUES('change_seq', '1')
		ON CONFLICT(key) DO UPDATE SET value = CAST(value AS INTEGER) + 1`); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	h.m.noteChange(h.ID)
	return nil
}

// nextRev takes the next rev number of the household (see schema.sql).
func nextRev(ctx context.Context, tx *sql.Tx) (int64, error) {
	var rev int64
	err := tx.QueryRowContext(ctx, `INSERT INTO meta(key, value) VALUES('rev_seq', '1')
		ON CONFLICT(key) DO UPDATE SET value = CAST(value AS INTEGER) + 1
		RETURNING CAST(value AS INTEGER)`).Scan(&rev)
	return rev, err
}

// Summary describes the household (HouseholdSummary in the API).
func (h *Household) Summary(ctx context.Context) (Summary, error) {
	size, _, err := h.m.Stat(h.ID)
	if err != nil {
		return Summary{}, fmt.Errorf("household file %q not found: %w", h.ID, fs.ErrNotExist)
	}
	s, err := summaryOf(ctx, h.db)
	if err != nil {
		return Summary{}, err
	}
	s.ID, s.SizeBytes = h.ID, size
	return s, nil
}

// Name is the household name.
func (h *Household) Name(ctx context.Context) (string, error) {
	var n string
	err := h.db.QueryRowContext(ctx, `SELECT name FROM household WHERE id = 1`).Scan(&n)
	return n, err
}

// Rename changes the household name (the file keeps its id).
func (h *Household) Rename(ctx context.Context, name string) error {
	name, err := CleanName("name", name)
	if err != nil {
		return err
	}
	return h.Write(ctx, 0, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `UPDATE household SET name = ? WHERE id = 1`, name)
		return err
	})
}

// ---------------------------------------------------------------------------
// Tax years

// Year is a tax year of a household.
type Year struct {
	Year      int    `json:"year"`
	Kind      string `json:"kind"`
	Status    string `json:"status"`
	CreatedAt string `json:"createdAt"`
	UpdatedAt string `json:"updatedAt"`
}

const yearCols = `year, kind, status, created_at, updated_at`

func scanYear(row interface{ Scan(...any) error }) (Year, error) {
	var y Year
	err := row.Scan(&y.Year, &y.Kind, &y.Status, &y.CreatedAt, &y.UpdatedAt)
	return y, err
}

func noYear(year int) error {
	return apperr.NotFound("This household has no %d tax year.", year)
}

// Years lists the tax years of the household, earliest first.
func (h *Household) Years(ctx context.Context) ([]Year, error) {
	return years(ctx, h.db)
}

func years(ctx context.Context, q Q) ([]Year, error) {
	rows, err := q.QueryContext(ctx, `SELECT `+yearCols+` FROM years ORDER BY year`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Year{}
	for rows.Next() {
		y, err := scanYear(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, y)
	}
	return out, rows.Err()
}

// Year returns one tax year (not found when the household does not have it).
func (h *Household) Year(ctx context.Context, year int) (Year, error) {
	return getYear(ctx, h.db, year)
}

func getYear(ctx context.Context, q Q, year int) (Year, error) {
	y, err := scanYear(q.QueryRowContext(ctx, `SELECT `+yearCols+` FROM years WHERE year = ?`, year))
	if errors.Is(err, sql.ErrNoRows) {
		return Year{}, noYear(year)
	}
	return y, err
}

// HasYear reports whether the household has tax year year.
func (h *Household) HasYear(ctx context.Context, year int) (bool, error) {
	var n int
	err := h.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM years WHERE year = ?`, year).Scan(&n)
	return n > 0, err
}

// AddYear adds an empty tax year.
func (h *Household) AddYear(ctx context.Context, year int, kind string) (Year, error) {
	if err := CheckYear(year, kind, "kind"); err != nil {
		return Year{}, err
	}
	var out Year
	err := h.write(ctx, 0, func(tx *sql.Tx, now string) error {
		var n int
		if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM years WHERE year = ?`, year).Scan(&n); err != nil {
			return err
		}
		if n > 0 {
			return apperr.Conflict("This household already has the %d tax year.", year)
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO years(year, kind, status, created_at, updated_at) VALUES(?,?,'',?,?)`,
			year, kind, now, now); err != nil {
			return err
		}
		out = Year{Year: year, Kind: kind, Status: "", CreatedAt: now, UpdatedAt: now}
		return nil
	})
	return out, err
}

// UpdateYear changes the kind and/or the status of a tax year (nil keeps it).
func (h *Household) UpdateYear(ctx context.Context, year int, kind, status *string) (Year, error) {
	var out Year
	err := h.write(ctx, year, func(tx *sql.Tx, now string) error {
		y, err := getYear(ctx, tx, year)
		if err != nil {
			return err
		}
		if kind != nil {
			if err := CheckYear(year, *kind, "kind"); err != nil {
				return err
			}
			y.Kind = *kind
		}
		if status != nil {
			s, err := cleanText("status", "the status", *status, 100, false)
			if err != nil {
				return err
			}
			y.Status = s
		}
		y.UpdatedAt = now // stamped by write
		if _, err := tx.ExecContext(ctx, `UPDATE years SET kind = ?, status = ? WHERE year = ?`, y.Kind, y.Status, year); err != nil {
			return err
		}
		out = y
		return nil
	})
	return out, err
}

// DeleteYear removes a tax year with its sections, documents and scenarios.
// The last year of a household cannot be removed.
func (h *Household) DeleteYear(ctx context.Context, year int) error {
	return h.Write(ctx, 0, func(tx *sql.Tx) error {
		if _, err := getYear(ctx, tx, year); err != nil {
			return err
		}
		var n int
		if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM years`).Scan(&n); err != nil {
			return err
		}
		if n <= 1 {
			return apperr.Conflict("%d is the only tax year of this household, so it cannot be removed. Add another year first, or delete the household.", year)
		}
		for _, q := range []string{
			`DELETE FROM sections WHERE year = ?`,
			`DELETE FROM documents WHERE year = ?`,
			`DELETE FROM scenarios WHERE year = ?`,
			`DELETE FROM years WHERE year = ?`,
		} {
			if _, err := tx.ExecContext(ctx, q, year); err != nil {
				return err
			}
		}
		return nil
	})
}

// requireYear refuses a change to a tax year the household does not have
// (it may have been removed by another window after the request started).
func requireYear(ctx context.Context, tx *sql.Tx, year int) error {
	if year == 0 {
		return nil
	}
	_, err := getYear(ctx, tx, year)
	return err
}

// ---------------------------------------------------------------------------
// Sections

// Section is a named JSON body of the household (year 0) or of a tax year.
// Rev is 0 and Data null when it was never saved.
type Section struct {
	Name      string          `json:"name"`
	Year      int             `json:"year"`
	Rev       int64           `json:"rev"`
	Data      json.RawMessage `json:"data"`
	UpdatedAt string          `json:"updatedAt"`
}

// Section returns a section (empty, rev 0, when it was never saved).
func (h *Household) Section(ctx context.Context, year int, name string) (Section, error) {
	if err := checkSectionName(name); err != nil {
		return Section{}, err
	}
	return getSection(ctx, h.db, year, name)
}

func getSection(ctx context.Context, q Q, year int, name string) (Section, error) {
	s := Section{Name: name, Year: year}
	var data string
	err := q.QueryRowContext(ctx, `SELECT rev, data, updated_at FROM sections WHERE year = ? AND name = ?`, year, name).
		Scan(&s.Rev, &data, &s.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return s, nil
	}
	if err != nil {
		return Section{}, err
	}
	s.Data = json.RawMessage(data)
	return s, nil
}

// PutSection saves a section. rev must be the rev last read (0 when it was
// never saved); otherwise someone saved it since and the save is refused.
func (h *Household) PutSection(ctx context.Context, year int, name string, rev int64, data json.RawMessage) (Section, error) {
	if err := checkSectionName(name); err != nil {
		return Section{}, err
	}
	data, err := body("section", data, MaxSectionBytes)
	if err != nil {
		return Section{}, err
	}
	if err := h.m.currentValidator().Section(year, name, data); err != nil {
		return Section{}, refused(err)
	}
	var out Section
	err = h.write(ctx, year, func(tx *sql.Tx, now string) error {
		if err := requireYear(ctx, tx, year); err != nil {
			return err
		}
		cur, err := getSection(ctx, tx, year, name)
		if err != nil {
			return err
		}
		if cur.Rev != rev {
			return apperr.Stale("This was changed in another window after you opened it, so your change was not saved. Reload it and make your change again.")
		}
		if err := refuseSignedChange(ctx, tx, year, name, data); err != nil {
			return err
		}
		newRev, err := nextRev(ctx, tx)
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO sections(year, name, rev, data, updated_at) VALUES(?,?,?,?,?)
			ON CONFLICT(year, name) DO UPDATE SET rev = excluded.rev, data = excluded.data, updated_at = excluded.updated_at`,
			year, name, newRev, string(data), now); err != nil {
			return err
		}
		out = Section{Name: name, Year: year, Rev: newRev, Data: data, UpdatedAt: now}
		return nil
	})
	return out, err
}

func sections(ctx context.Context, q Q, year int) (map[string]Section, error) {
	rows, err := q.QueryContext(ctx, `SELECT name, rev, data, updated_at FROM sections WHERE year = ? ORDER BY name`, year)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]Section{}
	for rows.Next() {
		s := Section{Year: year}
		var data string
		if err := rows.Scan(&s.Name, &s.Rev, &data, &s.UpdatedAt); err != nil {
			return nil, err
		}
		s.Data = json.RawMessage(data)
		out[s.Name] = s
	}
	return out, rows.Err()
}

// ---------------------------------------------------------------------------
// Documents

// Document is a tax document of a year (W-2, 1099, ...).
type Document struct {
	ID        int64           `json:"id"`
	Year      int             `json:"year"`
	Kind      string          `json:"kind"`
	Label     string          `json:"label"`
	Owner     string          `json:"owner"`
	Sort      int64           `json:"sort"`
	Rev       int64           `json:"rev"`
	Data      json.RawMessage `json:"data"`
	CreatedAt string          `json:"createdAt"`
	UpdatedAt string          `json:"updatedAt"`
}

const docCols = `id, year, kind, label, owner, sort, rev, data, created_at, updated_at`

func scanDocument(row interface{ Scan(...any) error }) (Document, error) {
	var d Document
	var data string
	if err := row.Scan(&d.ID, &d.Year, &d.Kind, &d.Label, &d.Owner, &d.Sort, &d.Rev, &data, &d.CreatedAt, &d.UpdatedAt); err != nil {
		return Document{}, err
	}
	d.Data = json.RawMessage(data)
	return d, nil
}

func noDocument() error {
	return apperr.NotFound("This document is not in this tax year (it may have been deleted).")
}

// Documents lists the documents of a tax year in their sort order.
func (h *Household) Documents(ctx context.Context, year int) ([]Document, error) {
	return documents(ctx, h.db, year)
}

func documents(ctx context.Context, q Q, year int) ([]Document, error) {
	rows, err := q.QueryContext(ctx, `SELECT `+docCols+` FROM documents WHERE year = ? ORDER BY sort, id`, year)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Document{}
	for rows.Next() {
		d, err := scanDocument(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, rows.Err()
}

// Document returns one document of a tax year.
func (h *Household) Document(ctx context.Context, year int, id int64) (Document, error) {
	return getDocument(ctx, h.db, year, id)
}

func getDocument(ctx context.Context, q Q, year int, id int64) (Document, error) {
	d, err := scanDocument(q.QueryRowContext(ctx, `SELECT `+docCols+` FROM documents WHERE id = ? AND year = ?`, id, year))
	if errors.Is(err, sql.ErrNoRows) {
		return Document{}, noDocument()
	}
	return d, err
}

func cleanLabelOwner(label, owner string) (string, string, error) {
	label, err := cleanText("label", "the label", label, 200, false)
	if err != nil {
		return "", "", err
	}
	owner, err = cleanText("owner", "the owner", owner, 100, false)
	if err != nil {
		return "", "", err
	}
	return label, owner, nil
}

// AddDocument adds a document at the end of the tax year's list. Empty data
// is saved as {}.
func (h *Household) AddDocument(ctx context.Context, year int, kind, label, owner string, data json.RawMessage) (Document, error) {
	if err := checkKind(kind); err != nil {
		return Document{}, err
	}
	label, owner, err := cleanLabelOwner(label, owner)
	if err != nil {
		return Document{}, err
	}
	if data == nil {
		data = json.RawMessage(`{}`)
	}
	data, err = body("document", data, MaxDocumentBytes)
	if err != nil {
		return Document{}, err
	}
	if err := h.m.currentValidator().Document(year, kind, data); err != nil {
		return Document{}, refused(err)
	}
	if err := h.m.checkOwner(kind, owner, data); err != nil {
		return Document{}, err
	}
	var out Document
	err = h.write(ctx, year, func(tx *sql.Tx, now string) error {
		if err := requireYear(ctx, tx, year); err != nil {
			return err
		}
		if err := refuseSignedChange(ctx, tx, year, "", nil); err != nil {
			return err
		}
		rev, err := nextRev(ctx, tx)
		if err != nil {
			return err
		}
		res, err := tx.ExecContext(ctx, `INSERT INTO documents(year, kind, label, owner, sort, rev, data, created_at, updated_at)
			VALUES(?,?,?,?,(SELECT IFNULL(MAX(sort), 0) + 1 FROM documents WHERE year = ?),?,?,?,?)`,
			year, kind, label, owner, year, rev, string(data), now, now)
		if err != nil {
			return err
		}
		id, err := res.LastInsertId()
		if err != nil {
			return err
		}
		out, err = getDocument(ctx, tx, year, id)
		return err
	})
	return out, err
}

// UpdateDocument saves a document. rev must be the rev last read. label,
// owner and sort keep their value when nil; data replaces the whole body.
func (h *Household) UpdateDocument(ctx context.Context, year int, id, rev int64, label, owner *string, sort *int64, data json.RawMessage) (Document, error) {
	if err := checkSort(sort); err != nil {
		return Document{}, err
	}
	data, err := body("document", data, MaxDocumentBytes)
	if err != nil {
		return Document{}, err
	}
	cur, err := h.Document(ctx, year, id)
	if err != nil {
		return Document{}, err
	}
	if err := h.m.currentValidator().Document(year, cur.Kind, data); err != nil {
		return Document{}, refused(err)
	}
	var out Document
	err = h.write(ctx, year, func(tx *sql.Tx, now string) error {
		if err := refuseSignedChange(ctx, tx, year, "", nil); err != nil {
			return err
		}
		d, err := getDocument(ctx, tx, year, id)
		if err != nil {
			return err
		}
		if d.Rev != rev {
			return apperr.Stale("This document was changed in another window after you opened it, so your change was not saved. Reload it and make your change again.")
		}
		l, o := d.Label, d.Owner
		if label != nil {
			l = *label
		}
		if owner != nil {
			o = *owner
		}
		if d.Label, d.Owner, err = cleanLabelOwner(l, o); err != nil {
			return err
		}
		if err := h.m.checkOwner(d.Kind, d.Owner, data); err != nil {
			return err
		}
		if sort != nil {
			d.Sort = *sort
		}
		if d.Rev, err = nextRev(ctx, tx); err != nil {
			return err
		}
		d.Data, d.UpdatedAt = data, now
		if _, err := tx.ExecContext(ctx, `UPDATE documents SET label = ?, owner = ?, sort = ?, rev = ?, data = ?, updated_at = ? WHERE id = ?`,
			d.Label, d.Owner, d.Sort, d.Rev, string(d.Data), d.UpdatedAt, id); err != nil {
			return err
		}
		out = d
		return nil
	})
	return out, err
}

// DeleteDocument removes a document.
func (h *Household) DeleteDocument(ctx context.Context, year int, id int64) error {
	return h.Write(ctx, year, func(tx *sql.Tx) error {
		if err := refuseSignedChange(ctx, tx, year, "", nil); err != nil {
			return err
		}
		res, err := tx.ExecContext(ctx, `DELETE FROM documents WHERE id = ? AND year = ?`, id, year)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return noDocument()
		}
		return nil
	})
}

// ---------------------------------------------------------------------------
// Scenarios

// Scenario is a plan of strategies for a tax year.
type Scenario struct {
	ID        int64           `json:"id"`
	Year      int             `json:"year"`
	Name      string          `json:"name"`
	Sort      int64           `json:"sort"`
	Rev       int64           `json:"rev"`
	Data      json.RawMessage `json:"data"`
	CreatedAt string          `json:"createdAt"`
	UpdatedAt string          `json:"updatedAt"`
}

const scenarioCols = `id, year, name, sort, rev, data, created_at, updated_at`

func scanScenario(row interface{ Scan(...any) error }) (Scenario, error) {
	var s Scenario
	var data string
	if err := row.Scan(&s.ID, &s.Year, &s.Name, &s.Sort, &s.Rev, &data, &s.CreatedAt, &s.UpdatedAt); err != nil {
		return Scenario{}, err
	}
	s.Data = json.RawMessage(data)
	return s, nil
}

func noScenario() error {
	return apperr.NotFound("This plan is not in this tax year (it may have been deleted).")
}

func cleanScenarioName(name string) (string, error) {
	return cleanText("name", "the name of the plan", name, 100, true)
}

// Scenarios lists the scenarios of a tax year in their sort order.
func (h *Household) Scenarios(ctx context.Context, year int) ([]Scenario, error) {
	return scenarios(ctx, h.db, year)
}

func scenarios(ctx context.Context, q Q, year int) ([]Scenario, error) {
	rows, err := q.QueryContext(ctx, `SELECT `+scenarioCols+` FROM scenarios WHERE year = ? ORDER BY sort, id`, year)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Scenario{}
	for rows.Next() {
		s, err := scanScenario(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

// Scenario returns one scenario of a tax year.
func (h *Household) Scenario(ctx context.Context, year int, id int64) (Scenario, error) {
	return getScenario(ctx, h.db, year, id)
}

func getScenario(ctx context.Context, q Q, year int, id int64) (Scenario, error) {
	s, err := scanScenario(q.QueryRowContext(ctx, `SELECT `+scenarioCols+` FROM scenarios WHERE id = ? AND year = ?`, id, year))
	if errors.Is(err, sql.ErrNoRows) {
		return Scenario{}, noScenario()
	}
	return s, err
}

// AddScenario adds a scenario at the end of the tax year's list. Empty data
// is saved as {}.
func (h *Household) AddScenario(ctx context.Context, year int, name string, data json.RawMessage) (Scenario, error) {
	name, err := cleanScenarioName(name)
	if err != nil {
		return Scenario{}, err
	}
	if data == nil {
		data = json.RawMessage(`{}`)
	}
	data, err = body("plan", data, MaxScenarioBytes)
	if err != nil {
		return Scenario{}, err
	}
	if err := h.m.currentValidator().Scenario(year, data); err != nil {
		return Scenario{}, refused(err)
	}
	var out Scenario
	err = h.write(ctx, year, func(tx *sql.Tx, now string) error {
		if err := requireYear(ctx, tx, year); err != nil {
			return err
		}
		rev, err := nextRev(ctx, tx)
		if err != nil {
			return err
		}
		res, err := tx.ExecContext(ctx, `INSERT INTO scenarios(year, name, sort, rev, data, created_at, updated_at)
			VALUES(?,?,(SELECT IFNULL(MAX(sort), 0) + 1 FROM scenarios WHERE year = ?),?,?,?,?)`,
			year, name, year, rev, string(data), now, now)
		if err != nil {
			return err
		}
		id, err := res.LastInsertId()
		if err != nil {
			return err
		}
		out, err = getScenario(ctx, tx, year, id)
		return err
	})
	return out, err
}

// UpdateScenario saves a scenario. rev must be the rev last read. name and
// sort keep their value when nil; data replaces the whole body.
func (h *Household) UpdateScenario(ctx context.Context, year int, id, rev int64, name *string, sort *int64, data json.RawMessage) (Scenario, error) {
	if err := checkSort(sort); err != nil {
		return Scenario{}, err
	}
	data, err := body("plan", data, MaxScenarioBytes)
	if err != nil {
		return Scenario{}, err
	}
	var newName string
	if name != nil {
		if newName, err = cleanScenarioName(*name); err != nil {
			return Scenario{}, err
		}
	}
	if err := h.m.currentValidator().Scenario(year, data); err != nil {
		return Scenario{}, refused(err)
	}
	var out Scenario
	err = h.write(ctx, year, func(tx *sql.Tx, now string) error {
		s, err := getScenario(ctx, tx, year, id)
		if err != nil {
			return err
		}
		if s.Rev != rev {
			return apperr.Stale("This plan was changed in another window after you opened it, so your change was not saved. Reload it and make your change again.")
		}
		if name != nil {
			s.Name = newName
		}
		if sort != nil {
			s.Sort = *sort
		}
		if s.Rev, err = nextRev(ctx, tx); err != nil {
			return err
		}
		s.Data, s.UpdatedAt = data, now
		if _, err := tx.ExecContext(ctx, `UPDATE scenarios SET name = ?, sort = ?, rev = ?, data = ?, updated_at = ? WHERE id = ?`,
			s.Name, s.Sort, s.Rev, string(s.Data), s.UpdatedAt, id); err != nil {
			return err
		}
		out = s
		return nil
	})
	return out, err
}

// DeleteScenario removes a scenario.
func (h *Household) DeleteScenario(ctx context.Context, year int, id int64) error {
	return h.Write(ctx, year, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, `DELETE FROM scenarios WHERE id = ? AND year = ?`, id, year)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return noScenario()
		}
		return nil
	})
}

// ---------------------------------------------------------------------------
// Everything of one year

// YearBundle is a tax year with all its sections, documents and scenarios.
type YearBundle struct {
	Year      Year               `json:"year"`
	Sections  map[string]Section `json:"sections"`
	Documents []Document         `json:"documents"`
	Scenarios []Scenario         `json:"scenarios"`
}

// Bundle reads a whole tax year in one read transaction (a consistent view
// even while another window saves).
func (h *Household) Bundle(ctx context.Context, year int) (YearBundle, error) {
	tx, err := h.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return YearBundle{}, err
	}
	defer tx.Rollback()
	var b YearBundle
	if b.Year, err = getYear(ctx, tx, year); err != nil {
		return YearBundle{}, err
	}
	if b.Sections, err = sections(ctx, tx, year); err != nil {
		return YearBundle{}, err
	}
	if b.Documents, err = documents(ctx, tx, year); err != nil {
		return YearBundle{}, err
	}
	if b.Scenarios, err = scenarios(ctx, tx, year); err != nil {
		return YearBundle{}, err
	}
	return b, nil
}

// RevSeq is the highest rev handed out in the household so far.
func (h *Household) RevSeq(ctx context.Context) (int64, error) {
	return metaInt(ctx, h.db, "rev_seq")
}

// ChangeSeq counts the write transactions of the household so far.
func (h *Household) ChangeSeq(ctx context.Context) (int64, error) {
	return metaInt(ctx, h.db, "change_seq")
}

// ---------------------------------------------------------------------------
// Creating

// Create makes a new household file with its first tax year and returns its
// id. The file is built under a temporary name and appears in the data
// folder only when it is complete.
func (m *Manager) Create(ctx context.Context, name string, year int, kind string) (string, error) {
	name, err := CleanName("name", name)
	if err != nil {
		return "", err
	}
	if err := CheckYear(year, kind, "yearKind"); err != nil {
		return "", err
	}
	tmp, err := m.newTemp("new")
	if err != nil {
		return "", err
	}
	defer m.dropTemp(tmp)
	db, err := openPlain(tmp, false)
	if err != nil {
		return "", err
	}
	now := Now()
	err = initFile(ctx, db, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `INSERT INTO household(id, name, created_at, updated_at) VALUES(1,?,?,?)`, name, now, now); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, `INSERT INTO years(year, kind, status, created_at, updated_at) VALUES(?,?,'',?,?)`, year, kind, now, now)
		return err
	})
	if cerr := db.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return "", err
	}
	return m.install(tmp)
}

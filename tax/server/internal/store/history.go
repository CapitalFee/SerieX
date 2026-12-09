package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"time"

	"seriextax/internal/apperr"
	"seriextax/internal/model"
)

// Restoring a deleted history row preserves its original identity and position
// in one transaction. Revisions always advance. A row still using that identity
// in any year causes a conflict; restoration can never replace an existing row.
func (h *Household) RestoreDocument(ctx context.Context, year int, record Document) (Document, error) {
	if err := checkHistoryRecord(year, record.Year, record.ID, record.Sort); err != nil {
		return Document{}, err
	}
	if err := checkKind(record.Kind); err != nil {
		return Document{}, err
	}
	label, owner, err := cleanLabelOwner(record.Label, record.Owner)
	if err != nil {
		return Document{}, err
	}
	data, err := body("document", record.Data, MaxDocumentBytes)
	if err != nil {
		return Document{}, err
	}
	if err := h.m.currentValidator().Document(year, record.Kind, data); err != nil {
		return Document{}, refused(err)
	}
	if err := h.m.checkOwner(record.Kind, owner, data); err != nil {
		return Document{}, err
	}
	created, err := historyCreatedAt(record.CreatedAt)
	if err != nil {
		return Document{}, err
	}
	var out Document
	err = h.write(ctx, year, func(tx *sql.Tx, now string) error {
		if err := requireYear(ctx, tx, year); err != nil {
			return err
		}
		if err := refuseHistoryFiled(ctx, tx, year); err != nil {
			return err
		}
		if err := refuseSignedChange(ctx, tx, year, "", nil); err != nil {
			return err
		}
		var used int
		if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM documents WHERE id = ?`, record.ID).Scan(&used); err != nil {
			return err
		}
		if used != 0 {
			return apperr.Stale("This document number is in use. Your history was kept and no document was replaced.")
		}
		rev, err := nextRev(ctx, tx)
		if err != nil {
			return err
		}
		if created == "" {
			created = now
		}
		if _, err = tx.ExecContext(ctx, `INSERT INTO documents(id,year,kind,label,owner,sort,rev,data,created_at,updated_at) VALUES(?,?,?,?,?,?,?,?,?,?)`,
			record.ID, year, record.Kind, label, owner, record.Sort, rev, string(data), created, now); err != nil {
			return err
		}
		out, err = getDocument(ctx, tx, year, record.ID)
		return err
	})
	return out, err
}

// RestoreScenario restores a deleted plan without changing any return facts or
// its chosen-plan references. The original plan id makes those links valid again.
func (h *Household) RestoreScenario(ctx context.Context, year int, record Scenario) (Scenario, error) {
	if err := checkHistoryRecord(year, record.Year, record.ID, record.Sort); err != nil {
		return Scenario{}, err
	}
	name, err := cleanScenarioName(record.Name)
	if err != nil {
		return Scenario{}, err
	}
	data, err := body("plan", record.Data, MaxScenarioBytes)
	if err != nil {
		return Scenario{}, err
	}
	if err := h.m.currentValidator().Scenario(year, data); err != nil {
		return Scenario{}, refused(err)
	}
	created, err := historyCreatedAt(record.CreatedAt)
	if err != nil {
		return Scenario{}, err
	}
	var out Scenario
	err = h.write(ctx, year, func(tx *sql.Tx, now string) error {
		if err := requireYear(ctx, tx, year); err != nil {
			return err
		}
		var used int
		if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM scenarios WHERE id = ?`, record.ID).Scan(&used); err != nil {
			return err
		}
		if used != 0 {
			return apperr.Stale("This plan number is in use. Your history was kept and no plan was replaced.")
		}
		rev, err := nextRev(ctx, tx)
		if err != nil {
			return err
		}
		if created == "" {
			created = now
		}
		if _, err = tx.ExecContext(ctx, `INSERT INTO scenarios(id,year,name,sort,rev,data,created_at,updated_at) VALUES(?,?,?,?,?,?,?,?)`,
			record.ID, year, name, record.Sort, rev, string(data), created, now); err != nil {
			return err
		}
		out, err = getScenario(ctx, tx, year, record.ID)
		return err
	})
	return out, err
}

// DeleteDocumentRevision checks the revision and deletes inside the same write
// transaction, so a racing save can never be removed by an older Undo action.
func (h *Household) DeleteDocumentRevision(ctx context.Context, year int, id, rev int64) error {
	if rev <= 0 {
		return apperr.Validation("rev", "Send the positive revision of the document you last read.")
	}
	return h.Write(ctx, year, func(tx *sql.Tx) error {
		if err := refuseHistoryFiled(ctx, tx, year); err != nil {
			return err
		}
		if err := refuseSignedChange(ctx, tx, year, "", nil); err != nil {
			return err
		}
		current, err := getDocument(ctx, tx, year, id)
		if err != nil {
			return err
		}
		if current.Rev != rev {
			return apperr.Stale("This document changed after you last read it, so it was not deleted. Your history was kept.")
		}
		_, err = tx.ExecContext(ctx, `DELETE FROM documents WHERE id = ? AND year = ? AND rev = ?`, id, year, rev)
		return err
	})
}

// DeleteScenarioRevision is the conditional-delete form of DeleteScenario.
func (h *Household) DeleteScenarioRevision(ctx context.Context, year int, id, rev int64) error {
	if rev <= 0 {
		return apperr.Validation("rev", "Send the positive revision of the plan you last read.")
	}
	return h.Write(ctx, year, func(tx *sql.Tx) error {
		current, err := getScenario(ctx, tx, year, id)
		if err != nil {
			return err
		}
		if current.Rev != rev {
			return apperr.Stale("This plan changed after you last read it, so it was not deleted. Your history was kept.")
		}
		_, err = tx.ExecContext(ctx, `DELETE FROM scenarios WHERE id = ? AND year = ? AND rev = ?`, id, year, rev)
		return err
	})
}

func checkHistoryRecord(year, recordYear int, id, sort int64) error {
	if year != recordYear {
		return apperr.Validation("record.year", "Restore this item to its original tax year.")
	}
	if id <= 0 || id > MaxSort {
		return apperr.Validation("record.id", "Send the original positive item number from the history.")
	}
	return checkSort(&sort)
}

func historyCreatedAt(value string) (string, error) {
	if value == "" {
		return "", nil
	}
	t, err := time.Parse(time.RFC3339Nano, value)
	if err != nil {
		return "", apperr.Validation("record.createdAt", "The original item's creation date could not be read.")
	}
	return t.UTC().Format(TimeFormat), nil
}

// Read the filing state inside the mutation's transaction, rather than relying
// on an earlier HTTP check that another request can make stale.
func refuseHistoryFiled(ctx context.Context, q Q, year int) error {
	section, err := getSection(ctx, q, year, model.SectionPrint)
	if err != nil {
		return err
	}
	if len(section.Data) == 0 {
		return nil
	}
	var print model.Print
	if err = json.Unmarshal(section.Data, &print); err != nil {
		return err
	}
	if print.Filed != nil && print.Filed.Date != "" {
		return apperr.Conflict("The %d return is marked as filed. Reopen it before changing documents or Details.", year)
	}
	return nil
}

package store

import (
	"context"
	"database/sql"
	"errors"

	"seriextax/internal/apperr"
)

func (h *Household) PlanningAnswers(ctx context.Context, year int) (map[string]string, error) {
	rows, err := h.db.QueryContext(ctx, "SELECT question,answer FROM planning_answers WHERE year=?", year)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]string{}
	for rows.Next() {
		var k, v string
		if err := rows.Scan(&k, &v); err != nil {
			return nil, err
		}
		out[k] = v
	}
	return out, rows.Err()
}

// Compare only the question being changed, so two windows can answer different
// questions without replacing each other's work.
func (h *Household) SetPlanningAnswer(ctx context.Context, year int, key, previous, value string) error {
	return h.write(ctx, year, func(tx *sql.Tx, _ string) error {
		if err := requireYear(ctx, tx, year); err != nil {
			return err
		}
		var current string
		err := tx.QueryRowContext(ctx, "SELECT answer FROM planning_answers WHERE year=? AND question=?", year, key).Scan(&current)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		if current == value {
			return nil
		}
		if current != previous {
			return apperr.Stale("This answer changed in another window. Review the current answer and try again.")
		}
		if value == "" {
			_, err = tx.ExecContext(ctx, "DELETE FROM planning_answers WHERE year=? AND question=?", year, key)
		} else {
			_, err = tx.ExecContext(ctx, `INSERT INTO planning_answers(year,question,answer) VALUES(?,?,?) ON CONFLICT(year,question) DO UPDATE SET answer=excluded.answer`, year, key, value)
		}
		return err
	})
}

package store

import (
	"context"
	"encoding/json"
	"reflect"

	"seriextax/internal/apperr"
	"seriextax/internal/model"
)

// signedReview is deliberately read inside the same transaction as a change,
// so a racing document save cannot get past a newly saved sign-off.
func refuseSignedChange(ctx context.Context, q Q, year int, section string, newData json.RawMessage) error {
	if section == model.SectionPlanning {
		return nil
	}
	if year == 0 {
		rows, err := q.QueryContext(ctx, `SELECT year,data FROM sections WHERE name = 'review' AND year <> 0`)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var y int
			var raw string
			if err = rows.Scan(&y, &raw); err != nil {
				return err
			}
			var r model.Review
			if json.Unmarshal([]byte(raw), &r) == nil && r.SignOff != nil {
				return apperr.Conflict("The %d return is signed off. Unlock it for changes before editing the household's people.", y)
			}
		}
		return rows.Err()
	}
	old, err := getSection(ctx, q, year, model.SectionReview)
	if err != nil {
		return err
	}
	var previous model.Review
	if len(old.Data) == 0 || string(old.Data) == "null" {
		return nil
	}
	if err = json.Unmarshal(old.Data, &previous); err != nil {
		return err
	}
	if previous.SignOff == nil {
		return nil
	}
	if section == model.SectionPrint && len(newData) > 0 {
		current, err := getSection(ctx, q, year, model.SectionPrint)
		if err != nil {
			return err
		}
		var before, after model.Print
		if len(current.Data) > 0 && string(current.Data) != "null" {
			if err = json.Unmarshal(current.Data, &before); err != nil {
				return err
			}
		}
		if err = json.Unmarshal(newData, &after); err != nil {
			return err
		}
		if before.Extension.Include == after.Extension.Include && before.Extension.Paying == after.Extension.Paying {
			return nil
		}
	}
	if section == model.SectionReview && len(newData) > 0 {
		var next model.Review
		if err = json.Unmarshal(newData, &next); err != nil {
			return err
		}
		// Decisions and notes remain open. Unlock removes only the signature;
		// amounts and the state of the Details topics cannot change with it.
		if reflect.DeepEqual(previous.Overrides, next.Overrides) && reflect.DeepEqual(previous.Topics, next.Topics) && previous.PreparerMode == next.PreparerMode {
			if next.SignOff == nil || reflect.DeepEqual(previous.SignOff, next.SignOff) {
				return nil
			}
		}
	}
	return apperr.Conflict("The %d return is signed off. Unlock it for changes before editing documents, Details or typed-over amounts.", year)
}

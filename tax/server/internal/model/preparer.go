package model

import (
	"strings"
	"time"
)

// ReturnOverride is an explicitly documented replacement of a Form 1040 amount.
// Dollars is whole dollars, unlike the cents in document and Details amounts.
type ReturnOverride struct {
	Dollars int    `json:"dollars"`
	Reason  string `json:"reason"`
	At      string `json:"at"`
}

type PreparerNote struct {
	Text string `json:"text"`
	At   string `json:"at"`
}

type PreparerSignOff struct {
	Name string `json:"name"`
	Note string `json:"note"`
	At   string `json:"at"`
}

// SupportsTypeOver lists the always-calculated Form 1040 money lines whose
// effective values are consumed by every downstream stage. Supporting-form
// amounts are edited at their source until their dependencies are audited.
func SupportsTypeOver(year int, ref string) bool {
	if year < 2025 || year > 2027 || !strings.HasPrefix(ref, "f1040:") {
		return false
	}
	key := strings.TrimPrefix(ref, "f1040:")
	switch key {
	case "16", "18", "21", "22", "25d":
		return true
	}
	return false
}

func checkPreparerReview(year int, r *Review) error {
	if len(r.Overrides) > 32 {
		return refuse("review.overrides", "Keep at most 32 typed-over amounts on one return.")
	}
	for ref, o := range r.Overrides {
		path := "review.overrides." + ref
		if !SupportsTypeOver(year, ref) {
			return refuse(path, "This line cannot be typed over safely. Change its document or Details entry instead.")
		}
		if strings.TrimSpace(o.Reason) == "" {
			return refuse(path+".reason", "Enter why you are typing over this amount.")
		}
		if o.Dollars > 1_000_000_000_000 || o.Dollars < -1_000_000_000_000 {
			return refuse(path+".dollars", "The typed amount is too large.")
		}
		if o.Dollars < 0 {
			return refuse(path+".dollars", "This line cannot be negative.")
		}
		if _, err := time.Parse(time.RFC3339, o.At); err != nil {
			return refuse(path+".at", "Keep the date and time of the typed-over amount.")
		}
	}
	for ref, note := range r.Notes {
		if len(ref) > 120 || strings.TrimSpace(ref) == "" {
			return refuse("review.notes", "Choose a return line, document or general note.")
		}
		if strings.TrimSpace(note.Text) == "" {
			return refuse("review.notes."+ref+".text", "Enter the text of the note.")
		}
		if _, err := time.Parse(time.RFC3339, note.At); err != nil {
			return refuse("review.notes."+ref+".at", "Keep the date and time of the note.")
		}
	}
	if r.SignOff != nil && strings.TrimSpace(r.SignOff.Name) == "" {
		return refuse("review.signOff.name", "Enter the name of the person signing off.")
	}
	if r.SignOff != nil {
		if _, err := time.Parse(time.RFC3339, r.SignOff.At); err != nil {
			return refuse("review.signOff.at", "Keep the date and time of the sign-off.")
		}
	}
	return nil
}

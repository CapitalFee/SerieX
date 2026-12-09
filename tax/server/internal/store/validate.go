package store

import (
	"bytes"
	"encoding/json"
	"errors"
	"regexp"
	"strings"
	"unicode/utf8"

	"seriextax/internal/apperr"
)

// Validator checks the bodies of sections, documents and scenarios before
// they are saved. internal/model provides the real one; until it is wired in
// (Manager.SetValidator), DefaultValidator accepts any body.
//
// An error refuses the save with 400 {"code": "invalid", "error": message,
// "field": path}. The path comes from an error in the chain that has a
// method ValidationField() string (for example "w2.box1"); errors without
// one have no field.
type Validator interface {
	// Section checks a section body before it is saved. year is 0 for household-level sections.
	Section(year int, name string, data json.RawMessage) error
	Document(year int, kind string, data json.RawMessage) error
	Scenario(year int, data json.RawMessage) error
}

// OwnerValidator is implemented by a Validator that also checks the owner the
// store keeps with a document ("taxpayer", "spouse", "joint" or a dependent's
// id) and the rules of the body that depend on it. The store runs it on every
// document it saves, after Document, with the owner the document will have.
// internal/model's Validator implements it; DefaultValidator does not, so
// without it any owner is kept.
type OwnerValidator interface {
	Owner(kind, owner string, data json.RawMessage) error
}

// DefaultValidator accepts every body. The store itself only lets JSON
// objects within the size limits reach a validator, so with this one any
// JSON object up to MaxDocumentBytes (documents) or MaxSectionBytes and
// MaxScenarioBytes (sections, scenarios) is saved.
type DefaultValidator struct{}

func (DefaultValidator) Section(int, string, json.RawMessage) error  { return nil }
func (DefaultValidator) Document(int, string, json.RawMessage) error { return nil }
func (DefaultValidator) Scenario(int, json.RawMessage) error         { return nil }

// Size limits of the bodies (after removing spaces between JSON tokens).
const (
	MaxDocumentBytes = 1 << 20
	MaxSectionBytes  = 4 << 20
	MaxScenarioBytes = 4 << 20
)

// fieldError is how a validator error names the field it is about.
type fieldError interface {
	error
	ValidationField() string
}

// checkOwner runs the validator's owner check, when it has one.
func (m *Manager) checkOwner(kind, owner string, data json.RawMessage) error {
	if ov, ok := m.currentValidator().(OwnerValidator); ok {
		if err := ov.Owner(kind, owner, data); err != nil {
			return refused(err)
		}
	}
	return nil
}

// refused turns a validator error into the API answer.
func refused(err error) error {
	if e := apperr.As(err); e != nil {
		return e
	}
	var fe fieldError
	if errors.As(err, &fe) {
		return apperr.Invalid(fe.ValidationField(), "%s", err.Error())
	}
	return apperr.Invalid("", "%s", err.Error())
}

// body checks that data is one JSON object of at most limit bytes and
// returns it without the spaces between tokens. what names it in messages
// ("section", "document", "scenario").
func body(what string, data json.RawMessage, limit int) (json.RawMessage, error) {
	if len(bytes.TrimSpace(data)) == 0 {
		return nil, apperr.Invalid("data", "Send the %s content (data).", what)
	}
	if !json.Valid(data) {
		return nil, apperr.Invalid("data", "The %s content is not valid JSON.", what)
	}
	var buf bytes.Buffer
	if err := json.Compact(&buf, data); err != nil {
		return nil, apperr.Invalid("data", "The %s content is not valid JSON.", what)
	}
	out := buf.Bytes()
	if len(out) == 0 || out[0] != '{' {
		return nil, apperr.Invalid("data", "The %s content must be a JSON object ({...}).", what)
	}
	if len(out) > limit {
		return nil, apperr.Invalid("data", "The %s content is too large (%d MB maximum).", what, limit>>20)
	}
	return json.RawMessage(out), nil
}

// keyRe: section names and document kinds (they appear in URLs and are
// chosen by internal/model, e.g. "profile", "w2", "1099-int").
var keyRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.-]{0,63}$`)

func checkSectionName(name string) error {
	if !keyRe.MatchString(name) {
		return apperr.Validation("name", "%q is not a valid section name.", name)
	}
	return nil
}

func checkKind(kind string) error {
	if kind == "" {
		return apperr.Validation("kind", "Choose the kind of document.")
	}
	if !keyRe.MatchString(kind) {
		return apperr.Validation("kind", "%q is not a valid kind of document.", kind)
	}
	return nil
}

// cleanText trims s and checks its length (in characters) and that it is
// text: no control characters except tabs.
func cleanText(field, label string, s string, max int, required bool) (string, error) {
	s = strings.TrimSpace(s)
	if s == "" && required {
		return "", apperr.Validation(field, "Enter %s.", label)
	}
	if !utf8.ValidString(s) {
		return "", apperr.Validation(field, "The %s contains characters that are not text.", strings.TrimPrefix(label, "the "))
	}
	if utf8.RuneCountInString(s) > max {
		return "", apperr.Validation(field, "The %s is too long (%d characters maximum).", strings.TrimPrefix(label, "the "), max)
	}
	for _, r := range s {
		if (r < 0x20 && r != '\t') || r == 0x7f {
			return "", apperr.Validation(field, "The %s contains characters that are not text.", strings.TrimPrefix(label, "the "))
		}
	}
	return s, nil
}

// CleanName checks a household name (trimmed, 1 to 100 characters).
func CleanName(field, name string) (string, error) {
	return cleanText(field, "the household name", name, 100, true)
}

// Year kinds.
const (
	KindReturn   = "return"   // a return to prepare
	KindPlanning = "planning" // a year to plan
	KindPrior    = "prior"    // last year's key numbers only (the return was filed elsewhere)
)

// CheckYear checks a tax year number and its kind. field names the kind
// field in messages ("kind", or "yearKind" when a household is created).
func CheckYear(year int, kind, field string) error {
	if year < 2000 || year > 2100 {
		return apperr.Validation("year", "%d is not a tax year SerieX Tax can hold.", year)
	}
	switch kind {
	case KindReturn, KindPlanning, KindPrior:
		return nil
	}
	return apperr.Validation(field, "Choose what %d is: a return to prepare (\"return\"), a year to plan (\"planning\") or last year's numbers (\"prior\").", year)
}

// MaxSort is the largest sort position of a document or plan, either sign:
// the largest whole number a browser keeps exactly. It also keeps "the end
// of the list" (the largest position plus one) far from overflowing.
const MaxSort = 1<<53 - 1

func checkSort(sort *int64) error {
	if sort != nil && (*sort > MaxSort || *sort < -MaxSort) {
		return apperr.Validation("sort", "The sort position is too large.")
	}
	return nil
}

// Package apperr defines the error type every API handler returns. The HTTP
// layer turns it into a JSON body {"error": message, "code": code, "field": field}.
// It uses the same error codes as SerieX Books and SerieX Payroll, plus
// "invalid" for a section, document or scenario body the validator refused.
package apperr

import (
	"errors"
	"fmt"
	"net/http"
)

// Error codes understood by the web client.
const (
	CodeValidation = "validation" // 400: bad input, show message
	CodeInvalid    = "invalid"    // 400: the body of a section, document or scenario was refused; Field is its path (e.g. "w2.box1")
	CodeNotFound   = "not_found"  // 404
	CodeConflict   = "conflict"   // 409: cannot do it (e.g. the year exists already); Field "rev" when the record changed since it was read
	CodeConfirm    = "confirm"    // 409: needs a Yes/No from the user; client retries with ?force=1
	CodeAuth       = "auth"       // 401: login required
	CodeForbidden  = "forbidden"  // 403: the request may not do this
	CodeInternal   = "internal"   // 500
)

type Error struct {
	Status  int    `json:"-"`
	Code    string `json:"code"`
	Message string `json:"error"`
	Field   string `json:"field,omitempty"`
}

func (e *Error) Error() string { return e.Message }

func New(status int, code, format string, args ...any) *Error {
	return &Error{Status: status, Code: code, Message: fmt.Sprintf(format, args...)}
}

// BadRequest is a generic validation failure.
func BadRequest(format string, args ...any) *Error {
	return New(http.StatusBadRequest, CodeValidation, format, args...)
}

// Validation is a validation failure tied to one input field (JSON field name).
func Validation(field, format string, args ...any) *Error {
	e := New(http.StatusBadRequest, CodeValidation, format, args...)
	e.Field = field
	return e
}

// Invalid reports a section, document or scenario body that was refused.
// field is the path of the value inside the body ("" when it is the whole body).
func Invalid(field, format string, args ...any) *Error {
	e := New(http.StatusBadRequest, CodeInvalid, format, args...)
	e.Field = field
	return e
}

func NotFound(format string, args ...any) *Error {
	return New(http.StatusNotFound, CodeNotFound, format, args...)
}

func Conflict(format string, args ...any) *Error {
	return New(http.StatusConflict, CodeConflict, format, args...)
}

// Stale reports a save based on an older copy of a record: the rev sent is
// not the stored one (someone saved it in another window since).
func Stale(format string, args ...any) *Error {
	e := New(http.StatusConflict, CodeConflict, format, args...)
	e.Field = "rev"
	return e
}

// Confirm asks the user a Yes/No question. The client re-sends the same
// request with ?force=1 when the user answers Yes.
func Confirm(format string, args ...any) *Error {
	return New(http.StatusConflict, CodeConfirm, format, args...)
}

// Forbidden: the request may not do this (shown as a message; no login dialog).
func Forbidden(format string, args ...any) *Error {
	return New(http.StatusForbidden, CodeForbidden, format, args...)
}

func Auth(format string, args ...any) *Error {
	return New(http.StatusUnauthorized, CodeAuth, format, args...)
}

// As extracts an *Error from err (or returns nil).
func As(err error) *Error {
	var e *Error
	if errors.As(err, &e) {
		return e
	}
	return nil
}

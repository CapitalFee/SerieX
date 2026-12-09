// Package forms fills the official IRS PDF forms with the values of a return and assembles them
// into one PDF with every value drawn into the pages (the final copy, the only kind the app hands
// out). An editable copy, with the form fields kept, exists for tests and tools.
//
// The blank forms are embedded byte for byte as the IRS publishes them (IRS forms are public
// domain), each with a field map that ties the form's line keys ("1a", "filing_status.mfj",
// "p1.row3.d") to its PDF fields:
//
//	irs/<revision>/<form>.pdf   blank official form
//	irs/<revision>/<form>.tsv   its field map (see fieldmap.go for the format)
//
// A revision folder is "2025" or "2026" for final forms and "2026dft" for IRS drafts.
//
//	catalog.go     which revision of a form a tax year uses, and which forms it is missing
//	fieldmap.go    the field map format
//	assemble.go    Fill and Assemble: line values in, PDF bytes and a report out
//	merge.go       Merge: join finished PDFs (SerieX's own pages, returns, statements)
//	format.go      how amounts, SSNs and comb values are written into their boxes
//	pdffields.go   reading the form field tree of a PDF
//	fill.go        setting text and check box values
//	appearance.go  drawing a value inside its box with the standard Helvetica font
//	flatten.go     final copy: values drawn into the pages, every field removed
//	stamp.go       the DRAFT stamp and the footer line
//	meta.go        document information of the output
//	xfa.go         tooltips and comb geometry from the XFA template of 2025-style forms
//	tools.go       field listing, map checks and key copies for cmd/formtool
//
// PDF objects are read and written with github.com/pdfcpu/pdfcpu, always with a stateless
// configuration: pdfcpu never creates its configuration folder.
package forms

import (
	"time"
)

// Mode selects what kind of PDF is produced.
type Mode int

const (
	// Final draws every value into the page content and removes the form fields. It looks the same
	// in every viewer; use it to print and file.
	Final Mode = iota
	// Editable keeps the form fields, filled, so values can still be changed in a PDF viewer. It is
	// for tests and tools: the app never hands out an editable copy, so a printed return cannot
	// drift from the app.
	Editable
)

// Options controls Fill and Assemble.
type Options struct {
	Mode Mode
	// Draft stamps a large diagonal text across every page even when all forms are final revisions.
	// The stamp is always on when any form in the output is an IRS draft (whose own printed draft
	// marks stay too).
	Draft bool
	// StampText is the stamp's text: DefaultStampText, or for example "PLAN · NOT FOR FILING · Max
	// savings" for a plan copy.
	StampText string
	// StampColor is the stamp's color: DraftRed when zero, PlanPurple for a plan copy.
	StampColor RGB
	// MarginNote is one line of small text printed in the bottom margin of every page, for example
	// "Your copy · don't mail" or the date and open findings of a draft. Empty prints nothing. It
	// sits 20 points above the bottom edge where the form leaves room there (see stamp.go); a note
	// too long for the page is set smaller, down to 5 points, and then cut with an ellipsis.
	MarginNote string
	Meta       Meta
	// Strict turns mapping mistakes (unknown line keys, values of the wrong kind or given twice,
	// values for boxes that must stay empty, conflicting check boxes) and missing forms into errors
	// instead of warnings in the report.
	Strict bool
}

// DefaultStampText is the stamp of a draft copy.
const DefaultStampText = "DRAFT — NOT FOR FILING"

// Instance is one copy of a form in a return, with its values by line key. Keys are the line keys
// of the field map of the revision used for the tax year; keys starting with "ws." are worksheet
// values that no form prints and are ignored.
type Instance struct {
	Form   string            `json:"form"`             // form id, e.g. "f1040", "f8949"
	Copy   int               `json:"copy"`             // order among copies of the same form, 0 for the first
	Owner  string            `json:"owner,omitempty"`  // person a per-person form belongs to, shown in labels
	Lines  map[string]int64  `json:"lines,omitempty"`  // line key -> whole dollars (losses negative)
	Text   map[string]string `json:"text,omitempty"`   // line key -> text as it should print
	Checks map[string]bool   `json:"checks,omitempty"` // line key -> checked
	// Pages are the form pages to print, 1-based (an IRS cover sheet is never counted). Empty means
	// the form's usual pages, for example only page 1 of Form 1040-V.
	Pages []int `json:"pages,omitempty"`
}

// Result is a produced PDF with what went into it.
type Result struct {
	PDF    []byte  `json:"-"`
	Pages  int     `json:"pages"`
	Draft  bool    `json:"draft"` // the stamp is on every page
	Parts  []Part  `json:"parts"`
	Issues []Issue `json:"issues"`
}

// Part tells where one form instance landed in the output.
type Part struct {
	Form      string `json:"form"`
	Copy      int    `json:"copy"`
	Owner     string `json:"owner,omitempty"`
	Label     string `json:"label"`    // e.g. "Form 8949 (2 of 3)"
	Revision  string `json:"revision"` // e.g. "2026dft"
	Status    string `json:"status"`   // "final" or "draft"
	FirstPage int    `json:"firstPage"`
	Pages     int    `json:"pages"`
	Filled    int    `json:"filled"` // boxes filled or checked
}

// Issue is one thing the report tells about a form instance.
type Issue struct {
	Form    string `json:"form"`
	Copy    int    `json:"copy"`
	Label   string `json:"label"`         // the form instance, e.g. "Form 8949 (2 of 3)"
	Key     string `json:"key,omitempty"` // line key
	Box     string `json:"box,omitempty"` // the box's label as printed on the form
	Code    string `json:"code"`
	Message string `json:"message"`
	// Warning is true when the printed form is not exactly what was asked for (a value cut off,
	// replaced characters, a value left out); false for notes such as a smaller font.
	Warning bool `json:"warning"`
}

// Issue codes.
const (
	IssueUnknownKey     = "unknown_key"      // the form has no box with that line key
	IssueWrongKind      = "wrong_kind"       // for example a number for a check box
	IssueTooLong        = "too_long"         // the value was cut off
	IssueFontShrunk     = "font_shrunk"      // printed with a smaller font to fit
	IssueCharsReplaced  = "chars_replaced"   // characters the form font cannot print were replaced
	IssueKeepEmpty      = "keep_empty"       // the box is shaded or reserved on the paper form; not filled
	IssuePreprinted     = "preprinted"       // the amount is printed on the form; not filled
	IssueReadOnly       = "read_only"        // the official field is read-only; filled anyway
	IssuePageNotPrinted = "page_not_printed" // the box is on a page that is not part of the output
	IssueMissingForm    = "missing_form"     // the tax year has no version of the form; left out
	IssueDuplicateKey   = "duplicate_key"    // a line key has both an amount and a text value
	// IssueConflictingChecks: boxes the form says to check only one of are both checked.
	IssueConflictingChecks = "conflicting_checks"
)

// Issues about the whole document rather than one form (Issue.Form is empty): the stamp or the
// margin note has characters the standard font cannot print (IssueCharsReplaced), or the margin
// note was cut to fit the page (IssueTooLong).

// Meta is the document information written into the output.
type Meta struct {
	Title    string // e.g. "2026 Form 1040 - John and Jane Sample"
	Author   string // e.g. the names on the return
	Subject  string // e.g. "U.S. Individual Income Tax Return 2026"
	Keywords string
	Created  time.Time // zero means now
}

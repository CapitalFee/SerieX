package engine

import "seriextax/internal/model"

// Print and file shapes (final-ux 3.8 and 9). The printing track (B9) fills
// them.

// PrintPackage is the Print and file step: the forms, the checks before a
// final copy, the files and the saved copies.
type PrintPackage struct {
	What       string        `json:"what"` // "return", "plan" or "extension"
	Plan       *PlanBand     `json:"plan,omitempty"`
	Forms      []PackageForm `json:"forms"` // in IRS order
	Checks     []PrintCheck  `json:"checks"`
	FinalReady bool          `json:"finalReady"`
	ToDo       int           `json:"toDo"` // failed checks: "Save final copy (2 to do)"
	Files      []PrintFile   `json:"files"`
	Copies     []SavedCopy   `json:"copies"`
	Filed      *model.Filed  `json:"filed,omitempty"`
	Changed    *ChangedSince `json:"changed,omitempty"` // the return changed after a final copy
	Planning   bool          `json:"planning"`          // a planning year: return forms don't print
	Notice     string        `json:"notice"`            // "SerieX doesn't file electronically. ..."
	Message    string        `json:"message,omitempty"` // empty states: "Add documents first."

	// Added by the printing track (B9).
	StepWords string        `json:"stepWords"`          // the step bar's words: "Draft saved Nov 1", "Final saved Apr 2", "Filed Apr 10"
	Dates     []DueDate     `json:"dates"`              // the due dates the step shows, each with how sure it is
	Vouchers  *VoucherInfo  `json:"vouchers,omitempty"` // the estimated tax vouchers (final-ux 9.4); nil when none can print
	Identity  []IdentityAsk `json:"identity"`           // the identity numbers the forms print: the rows of D6
	Reopened  *Reopened     `json:"reopened,omitempty"` // a filed year opened again, with the corrected figures
}

// DueDate is one due date the Print and file step shows. Status is the filing
// package's ("final", "draft", "derived" or "prior-year"): the 2026 filing,
// extended and abroad dates come only from the IRS draft of Form 4868.
type DueDate struct {
	Kind   string `json:"kind"`   // "file", "extended", "abroad", "estimate1" to "estimate4"
	Label  string `json:"label"`  // "File the 2026 return and pay any tax owed"
	Date   string `json:"date"`   // YYYY-MM-DD
	Status string `json:"status"` // "final", "draft", "derived" or "prior-year"
	Words  string `json:"words"`  // "Apr 15, 2027 · 165 days left · from the IRS draft of the 2026 Form 4868"
}

// VoucherInfo is what the estimated tax voucher choice needs (final-ux 9.4).
type VoucherInfo struct {
	Choice   string       `json:"choice"`   // the saved choice: "none", "safe" or "chosen"
	ThisYear []VoucherRow `json:"thisYear"` // this year's installments still ahead, with the amount to pay
	NextYear int          `json:"nextYear"`
	Next     []VoucherRow `json:"next"`    // next year's four installments: the safe amount and the chosen one
	FormOut  bool         `json:"formOut"` // next year's Form 1040-ES is in this version
	Applied  int64        `json:"applied"` // the refund applied to next year (line 36)
	Rule     string       `json:"rule"`    // "110% of your 2026 tax"
	Words    string       `json:"words"`   // "Waiting for the 2027 Form 1040-ES; the IRS usually posts it in January."
}

// VoucherRow is one estimated tax installment.
type VoucherRow struct {
	N      int    `json:"n"`      // 1 to 4
	Due    string `json:"due"`    // YYYY-MM-DD
	Amount int64  `json:"amount"` // this year: what to pay; next year: the safe amount
	Chosen int64  `json:"chosen"` // next year: the amount chosen ("chosen")
	Ahead  bool   `json:"ahead"`  // the due date is still ahead: only those vouchers print
	Status string `json:"status"` // how sure the due date is (DueDate.Status)
	Words  string `json:"words"`  // "Jan 15, 2027 · 75 days left"
}

// IdentityAsk is one identity number the forms print: a row of the Save final
// copy dialog (D6). Key says where it goes in SaveRequest.identity.
type IdentityAsk struct {
	Key        string   `json:"key"` // "ssn:<person>", "ipPin:<person>", "formerSpouse", "alimony:<id>", "mortgagePayee", "careProvider:<id>", "refund"
	Person     string   `json:"person,omitempty"`
	Label      string   `json:"label"`                // "Harold Ferrante", "Alimony recipient: Jane Doe"
	Kind       string   `json:"kind"`                 // "ssn", "ipPin" or "bank"
	Forms      []string `json:"forms"`                // where it prints: "Form 1040", "Schedule 1 line 19b"
	Remembered string   `json:"remembered,omitempty"` // "ending 6789", "Remembered for 2026", "checking account ending 1234"
}

// Reopened is a filed year opened again (D7): what was filed, why it was
// reopened, and each line that changed since (final-ux 9.6).
type Reopened struct {
	Filed  string      `json:"filed"`  // the day it was filed (YYYY-MM-DD)
	Method string      `json:"method"` // "mail", "service" or "other"
	At     string      `json:"at"`     // when it was reopened (RFC 3339)
	Reason string      `json:"reason"`
	Words  string      `json:"words"` // "If you already filed, a change needs an amended return (Form 1040-X), which SerieX can't make yet. ..."
	Lines  []ChangeRow `json:"lines"` // as filed (Last), corrected (This), and the change
}

// PackageForm is one form of the package.
type PackageForm struct {
	ID       string `json:"id"`
	Title    string `json:"title"`
	Sequence string `json:"sequence,omitempty"`
	Copies   int    `json:"copies"`
	Pages    int    `json:"pages"`
	Why      string `json:"why"` // "Why it's included"
	Required bool   `json:"required"`
	Draft    bool   `json:"draft"`
	StandIn  bool   `json:"standIn"` // "Not an IRS form: <form> figures for checking"
}

// PrintCheck is one check before a final copy (final-ux 9.2).
type PrintCheck struct {
	ID    string  `json:"id"` // "finalForms", "nothingToFix", "questions", "estimates", "notPlan", "formQuestions", "people", "notCovered", "fits", "identity", "signOff"
	OK    bool    `json:"ok"`
	Words string  `json:"words"` // "Nothing left to fix." / "1 estimate left: Harold's W-2"
	Fix   *Target `json:"fix,omitempty"`
}

// PrintFile is one file the step saves (final-ux 9.3).
type PrintFile struct {
	ID       string `json:"id"`    // "irs", "yours", "payments", "report", "extension"
	Title    string `json:"title"` // "Mail to the IRS"
	Pages    int    `json:"pages"`
	Contents string `json:"contents"` // "Only the forms, in the IRS order: Form 1040 · Schedule 1 (01) · ..."
	FileName string `json:"fileName"` // "Ferrante household 2026 Form 1040 DRAFT 2026-11-01.pdf"
	Needed   bool   `json:"needed"`
	Words    string `json:"words,omitempty"` // "Payments: none needed (a refund)"
	Identity bool   `json:"identity"`        // a final copy of this file prints identity numbers (B9)
}

// SaveRequest saves one file. Identity numbers travel only in this request
// and go only on the printed forms (final-ux 3.8 D6).
type SaveRequest struct {
	File     string          `json:"file"` // a PrintFile id
	Copy     string          `json:"copy"` // "draft", "final" or "plan"
	Plan     int64           `json:"plan,omitempty"`
	Identity *model.Identity `json:"identity,omitempty"`
	Remember bool            `json:"remember"` // keep the numbers encrypted on this computer
	Vouchers *VoucherChoice  `json:"vouchers,omitempty"`
}

// VoucherChoice picks the estimated tax vouchers (final-ux 9.4).
type VoucherChoice struct {
	Kind    string  `json:"kind"`    // "none", "safe" or "chosen"
	Amounts []int64 `json:"amounts"` // for "chosen": one per voucher still ahead
}

// SavedCopy is one row of the saved-copies log (final-ux 9.6).
type SavedCopy struct {
	At        string `json:"at"`
	Copy      string `json:"copy"` // "draft", "final", "plan" or "report"
	Plan      string `json:"plan,omitempty"`
	FileName  string `json:"fileName"`
	Pages     int    `json:"pages"`
	TotalTax  int64  `json:"totalTax"`
	Refund    int64  `json:"refund"`
	Owed      int64  `json:"owed"`
	OutOfDate bool   `json:"outOfDate"`
	Reason    string `json:"reason,omitempty"` // "Line 34 went from $1,668 to $1,712"
}

// ChangedSince says the return changed after the final copy was saved.
type ChangedSince struct {
	Saved string      `json:"saved"` // when the final copy was saved
	Words string      `json:"words"` // "Your return changed after you saved the final copy on Apr 2, 2027. ..."
	Lines []ChangeRow `json:"lines"`
}

// FiledRequest marks the year as filed (D7).
type FiledRequest struct {
	Date   string `json:"date"`
	Method string `json:"method"` // "mail", "service" or "other"
	Note   string `json:"note"`
}

// ReopenRequest reopens a filed year.
type ReopenRequest struct {
	Reason string `json:"reason"`
}

// ReportRequest saves the planning report (final-ux 9.7).
type ReportRequest struct {
	Plan     int64    `json:"plan"`     // 0: the chosen plan
	Compare  []int64  `json:"compare"`  // plans to compare
	Sections []string `json:"sections"` // empty: all eight
	Note     string   `json:"note"`
	ByPerson bool     `json:"byPerson"`
}

// RememberedIdentity is what the screens may show of remembered numbers:
// only the last four digits.
type RememberedIdentity struct {
	Remembered bool           `json:"remembered"`
	People     []MaskedPerson `json:"people"`
	Refund     string         `json:"refund,omitempty"` // "account ending 1234"

	// Added by the printing track (B9).
	Outside []MaskedOutside `json:"outside"`           // numbers of people outside the household (decision 4)
	SavedAt string          `json:"savedAt,omitempty"` // when they were remembered (RFC 3339)
	Words   string          `json:"words,omitempty"`   // why nothing shows when numbers were remembered but can't be read
}

// MaskedPerson is one person's remembered number, masked.
type MaskedPerson struct {
	Person string `json:"person"`
	SSN    string `json:"ssn"`   // "•••-••-6789"
	IPPIN  bool   `json:"ipPin"` // an Identity Protection PIN is remembered

	// Added by the printing track (B9).
	Name       string `json:"name,omitempty"`       // "Harold Ferrante"
	IPPinWords string `json:"ipPinWords,omitempty"` // "Remembered for 2026": never a digit of the PIN
}

// MaskedOutside is a remembered number of someone outside the household,
// masked (B9).
type MaskedOutside struct {
	Key   string `json:"key"`   // "formerSpouse", "alimony:<id>", "mortgagePayee", "careProvider:<id>"
	Label string `json:"label"` // "Former spouse (estimated tax paid together)"
	SSN   string `json:"ssn"`   // "•••-••-9012"
}

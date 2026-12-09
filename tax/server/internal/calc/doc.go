// Package calc computes a federal individual income tax return for SerieX
// Tax: Form 1040 with Schedules 1, 1-A, 2, 3, A, B, D, Form 8949 and
// Schedule 8812, for tax years 2025, 2026 and 2027 (planning).
//
// Compute takes an Input (the calculator's own line-oriented input; document
// entries are mapped into it by a later layer) and returns a Result: the form
// instances in attachment order, each with whole-dollar Lines, Text, Checks
// and an Explain entry per line (label, formula in plain words, the inputs and
// their source references, and the form or instruction that gives the rule),
// a Summary and Notes (assumptions, limits that applied, inputs it could not
// handle). Forms figured only for comparison (Schedule A when the standard
// deduction is larger) come back in Unused.
//
// Line keys are the keys of the research field maps, so a computed line goes
// to its PDF box with no translation: printed line numbers ("1a", "11b",
// "25c") and dotted keys for other boxes ("filing_status.mfj",
// "p1.row3.h"). Each year uses its own form revision: 2025 the final 2025
// forms, 2026 the IRS drafts, 2027 the 2026 layout. Worksheet lines that no
// form prints start with "ws." ("ws.qdcg.25", "ws.ssb.18") and sit on the
// form they feed. Losses and amounts a form subtracts are negative, also on
// lines where the form prints the parentheses (Schedule D lines 6, 14 and
// 21; Schedule 1 lines 8a, 8d and 8s): the PDF filler prints the number
// without a sign there.
//
// Money is int64 cents on input. A line that adds several amounts adds them
// with their cents and rounds only the total, half up (losses away from
// zero); later lines use the rounded lines, as on the paper return.
//
// Forms figured in later phases (Schedule C, Schedule SE, Forms 8995,
// 8889, 6251, 8960, 8959, 2441, 8863, 8880, the earned income credit, 8606,
// 5329, 2210, 8283, 1040-ES) plug in through the slots described in slots.go:
// each is one function in one file, registered for a fixed place in the
// computation. Until a form has its module, the values it would supply are
// zero and a note says so when the input suggests the form applies.
package calc

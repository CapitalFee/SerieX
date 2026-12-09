// Package printing is the Print and file step (final-ux 3.8 and 9): the
// package of forms with why each is included, the checks before a final copy,
// the files of final-ux 9.3 with their names, the vouchers, SerieX's own pages
// (Read me first, worksheets, the summary of every amount, stand-in pages,
// continuation statements, corrected figures), plan copies, the identity
// numbers of a save, the saved-copies log with "out of date", and marking a
// year as filed or reopening it.
//
// Everything comes from one engine run (engine.Prepare): the form instances
// of the calculator result (run.Calc.Forms), the household's facts
// (run.Data) and the assembled YearResult (forms with "why", worksheets, the
// workpaper, findings, status). The official IRS forms are filled by
// internal/forms, SerieX's own pages are laid out by internal/pages,
// addresses, due dates and attach rules come from internal/filing (with their
// statuses: final, draft, derived or prior-year), and remembered identity
// numbers from internal/identity.
//
// Identity numbers (Social Security numbers, ITINs, identity protection PINs,
// bank numbers, and the numbers of people outside the household) are never
// saved into the household file: they arrive in a save request, or come from
// the encrypted identity store when the household asked SerieX to remember
// them, and go only on the pages of a final copy. A draft shows the last 4
// digits of a remembered number at most; a plan copy shows none. They never
// appear in an error, a log line, a report message or a saved-copies row.
//
// Files of the package:
//
//	printer.go     Printer, one print's run (job), File, the planning report hook
//	people.go      names, address, and the dependents on the return in the calculator's order
//	numbers.go     identity numbers: the save request, the identity store, the D6 rows, Remembered and Forget
//	header.go      the people's boxes of each form: names, numbers, address, dependents, refund, signature
//	package.go     Package: forms, files with names and pages, dates, vouchers, identity rows
//	checks.go      the checks before a final copy (final-ux 9.2) and the filler's fit report
//	names.go       the file names of final-ux 9.3
//	files.go       Save and Preview: Mail to the IRS, Your copy, Payments, Extension, plan copies,
//	               corrected figures
//	readme.go      "Read me first" (final-ux 9.5)
//	ownpages.go    worksheets, the summary of every amount, stand-in pages, corrected figures
//	statements.go  continuation statements (dependents beyond four, alimony recipients,
//	               Schedule B payers, Form 2441 providers and persons)
//	vouchers.go    Form 1040-V, the Form 1040-ES vouchers still ahead (final-ux 9.4), Form 4868
//	copies.go      the saved-copies log, "out of date", ChangedSince, the step's words
//	filed.go       MarkFiled, Reopen, corrected figures, and the read-only rule of a filed
//	               year (FiledYear, RefuseFiled)
//	words.go       money, dates and lists in words
//
// The planning report (final-ux 9.7) belongs to track B9b, in report*.go of
// this package. It plugs in without editing the files above:
//
//	// report.go
//	func init() { registerReport(makeReport) }
//
//	// makeReport is a ReportFunc.
//	func makeReport(ctx context.Context, p *Printer, h *store.Household, year int, req engine.ReportRequest) (*File, error)
//
// and the body of the /print/report handler (internal/api/engine_print.go)
// calls r.printer() and p.Report(...) and answers with writeFile (as
// printSave does). Report answers "not built" until a function is registered.
// The report can reuse p.newJob (the run and the household's names),
// j.pageOptions (header, footer, the not-tax-advice notice, the purple plan
// stamp), the word helpers, reportFileName for its name (the package's
// "report" file row already uses it) and logCopy with copy "report" for the
// saved-copies log.
package printing

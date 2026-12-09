package printing

import (
	"fmt"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// File names (final-ux 9.3):
//
//	Mail to the IRS   Ferrante household 2026 Form 1040 FINAL - mail to IRS.pdf
//	                  Ferrante household 2026 Form 1040 DRAFT 2026-11-01.pdf
//	Your copy         Ferrante household 2026 FINAL - your copy.pdf
//	                  Ferrante household 2026 your copy DRAFT 2026-11-01.pdf
//	Payments          Ferrante household 2026 payment vouchers.pdf
//	                  Ferrante household 2026 payment vouchers DRAFT 2026-11-01.pdf
//	Extension         Ferrante household 2026 Form 4868 extension.pdf
//	                  Ferrante household 2026 Form 4868 extension DRAFT 2026-11-01.pdf
//	Plan copy         Ferrante household 2026 Form 1040 - Max savings - PLAN.pdf
//	Planning report   Ferrante household 2026 tax plan - Max savings - PLAN.pdf
//	Corrected figures Ferrante household 2026 corrected figures 2027-04-20.pdf

// maxFileName keeps a file name inside what the saved-copies log keeps (200
// characters) and what file systems allow.
const maxFileName = 180

// fileName names a file of the package.
func fileName(household string, year int, file, copy, plan string, today time.Time) string {
	base := fmt.Sprintf("%s %d", cleanName(household), year)
	date := today.Format(time.DateOnly)
	plan = cleanName(plan)
	var name string
	switch {
	case file == FileReport:
		name = fmt.Sprintf("%s tax plan - %s - PLAN", base, plan)
	case copy == CopyPlan:
		name = fmt.Sprintf("%s Form 1040 - %s - PLAN", base, plan)
	case file == FileIRS && copy == CopyFinal:
		name = base + " Form 1040 FINAL - mail to IRS"
	case file == FileIRS:
		name = base + " Form 1040 DRAFT " + date
	case file == FileYours && copy == CopyFinal:
		name = base + " FINAL - your copy"
	case file == FileYours:
		name = base + " your copy DRAFT " + date
	case file == FilePayments && copy == CopyFinal:
		name = base + " payment vouchers"
	case file == FilePayments:
		name = base + " payment vouchers DRAFT " + date
	case file == FileExtension && copy == CopyFinal:
		name = base + " Form 4868 extension"
	case file == FileExtension:
		name = base + " Form 4868 extension DRAFT " + date
	case file == FileCorrected:
		name = base + " corrected figures " + date
	default:
		name = base + " " + file
	}
	return shorten(name, maxFileName-len(".pdf")) + ".pdf"
}

// reportFileName is the planning report's file name (for track B9b).
func reportFileName(household string, year int, plan string) string {
	return fileName(household, year, FileReport, CopyReport, plan, time.Time{})
}

// cleanName keeps a household or plan name safe in a file name on every
// system: characters that Windows, macOS or Linux refuse or treat specially
// become a dash, control characters go, spaces are collapsed.
func cleanName(s string) string {
	var b strings.Builder
	for _, r := range s {
		switch {
		case r == utf8.RuneError, unicode.IsControl(r):
			continue
		case strings.ContainsRune(`/\:*?"<>|`, r):
			b.WriteRune('-')
		case unicode.IsSpace(r):
			b.WriteRune(' ')
		default:
			b.WriteRune(r)
		}
	}
	out := strings.Join(strings.Fields(b.String()), " ")
	out = strings.Trim(out, ". ")
	if out == "" {
		out = "Household"
	}
	return out
}

// shorten cuts s to at most n bytes on a character boundary.
func shorten(s string, n int) string {
	if len(s) <= n {
		return s
	}
	for n > 0 && !utf8.RuneStart(s[n]) {
		n--
	}
	return strings.TrimSpace(s[:n])
}

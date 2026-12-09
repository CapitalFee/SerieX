// Package withholding works out paychecks for the Plan step:
//
//   - Project projects a W-2 to December 31 from the most recent pay stub: the
//     paychecks left in the year with their dates, and boxes 1 to 6, 10 and 12;
//   - FederalWithholding is the percentage method for automated payroll systems
//     of IRS Publication 15-T (Worksheet 1A, Form W-4 from 2020 or later);
//   - Projection.Change says what a change in each paycheck left does (more
//     before-tax money into a 401(k), 403(b) or 457(b), a health savings account
//     or a dependent care account through payroll, Roth money, or extra
//     withholding on Form W-4 step 4(c)): federal income tax, Social Security and
//     Medicare tax withheld, take-home pay, the projected W-2, and what the
//     paychecks can carry, meaning the largest amount a paycheck that keeps
//     take-home pay at a floor ($1,000 unless changed) or more.
//
// The person's Form W-4 is usually unknown, so Project calibrates it: it picks
// the Form W-4 settings whose withholding comes closest to the pay stub, then
// adds the difference per paycheck (as extra withholding when the stub withholds
// more, as Step 3 credits when it withholds less), so the method reproduces the
// year-to-date federal tax. Changed paychecks use the same settings.
//
// The tables are embedded JSON, one file per year, copied from SerieX Payroll and
// checked against the publications; every value carries its source and status.
// 2027 reuses the 2026 Publication 15-T tables, marked as an estimate, until the
// IRS publishes the 2027 tables.
//
// Money is int64 cents and rates are hundredths of a percent (6.2% is 620).
// State and local income tax are never counted; results say so.
package withholding

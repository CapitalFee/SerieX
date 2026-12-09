package calc

import (
	"encoding/json"
	"fmt"
	"reflect"
	"strings"

	"seriextax/internal/taxdata"
)

// The amounts Schedule C, Schedule SE, Forms 8995 and 8995-A and the
// Publication 560 worksheet need, per tax year, each with its source and
// status like the values in package taxdata (whose Year type has no place
// for them). The social security wage base comes from taxdata
// (Payroll.SSWageBase). SelfEmploymentAmounts lists them for the tax tables
// and sources screen.

// mileagePeriod is one period of the business standard mileage rate.
type mileagePeriod struct {
	From, To string       // YYYY-MM-DD, inclusive
	Rate     taxdata.Rate // dollars per mile
}

type seAmounts struct {
	// Schedule SE.
	NetEarningsFactor taxdata.Param[taxdata.Rate]  // line 4a, 92.35%
	SSRate            taxdata.Param[taxdata.Rate]  // line 10, 12.4%
	MedicareRate      taxdata.Param[taxdata.Rate]  // line 11, 2.9%
	DeductibleShare   taxdata.Param[taxdata.Rate]  // line 13, 50%
	MinNetEarnings    taxdata.Param[taxdata.Money] // line 4c, $400
	ChurchMinimum     taxdata.Param[taxdata.Money] // church employee income that must be reported, $108.28
	ChurchFloor       taxdata.Param[taxdata.Money] // line 5b, under $100 counts as 0

	// Schedule C.
	MileageRates   taxdata.Param[[]mileagePeriod] // line 9, standard mileage rate
	MealsShare     taxdata.Param[taxdata.Rate]    // line 24b, 50% of business meals
	HomeOfficeRate taxdata.Param[taxdata.Money]   // simplified method, per square foot
	HomeOfficeArea taxdata.Param[int]             // simplified method, most square feet

	// Forms 8995 and 8995-A.
	QBIRate         taxdata.Param[taxdata.Rate]                    // 20%
	QBIThreshold    taxdata.Param[taxdata.ByStatus[taxdata.Money]] // taxable income where the limits start
	QBIPhaseIn      taxdata.Param[taxdata.ByStatus[taxdata.Money]] // width of the phase-in range
	QBIWageRate     taxdata.Param[taxdata.Rate]                    // Form 8995-A line 5, 50%
	QBIWagePartRate taxdata.Param[taxdata.Rate]                    // line 6, 25%
	QBIPropertyRate taxdata.Param[taxdata.Rate]                    // line 8, 2.5%
	QBIMinDeduction taxdata.Param[taxdata.Money]                   // 2026 on: Form 8995 line 16 (0 before)
	QBIMinActiveQBI taxdata.Param[taxdata.Money]                   // active QBI the minimum deduction needs

	// Publication 560, Deduction Worksheet for Self-Employed, and SIMPLE plans.
	PlanRateMax       taxdata.Param[taxdata.Rate]  // most a SEP or profit-sharing plan may contribute, 25%
	AnnualAdditions   taxdata.Param[taxdata.Money] // IRC 415(c)
	CompensationLimit taxdata.Param[taxdata.Money] // IRC 401(a)(17)
	DeferralLimit     taxdata.Param[taxdata.Money] // IRC 402(g)
	CatchUp           taxdata.Param[taxdata.Money] // age 50 or older
	CatchUp60to63     taxdata.Param[taxdata.Money] // ages 60 to 63, instead of CatchUp
	// SIMPLE IRA salary reduction limits. SimpleDeferral and SimpleCatchUp
	// are the general limits (IRC 408(p)(2)(E)(i)(III)), for a business with
	// more than 25 employees that did not elect the higher ones. The
	// SmallEmployer limits are 110% of the 2024 amounts, for a business with
	// 25 or fewer employees who earned $5,000 or more last year (IRC
	// 408(p)(2)(E)(i)(I) and 414(v)(2)(B)(iii), SECURE 2.0 section 117): a
	// self-employed person's own plan has them. SimpleCatchUp6063 is the
	// same for every SIMPLE plan.
	SimpleDeferral              taxdata.Param[taxdata.Money]
	SimpleCatchUp               taxdata.Param[taxdata.Money]
	SimpleDeferralSmallEmployer taxdata.Param[taxdata.Money]
	SimpleCatchUpSmallEmployer  taxdata.Param[taxdata.Money]
	SimpleCatchUp6063           taxdata.Param[taxdata.Money]
	SimpleMatchRate             taxdata.Param[taxdata.Rate] // employer match, at most 3% of compensation
}

// seSources are the documents the self-employment amounts cite that the
// taxdata source list does not have.
var seSources = map[string]taxdata.SourceDoc{
	"n-25-05":        {Title: "Notice 2025-5, 2025 standard mileage rates", URL: "https://www.irs.gov/pub/irs-drop/n-25-05.pdf"},
	"n-26-10":        {Title: "Notice 2026-10, 2026 standard mileage rates", URL: "https://www.irs.gov/pub/irs-drop/n-26-10.pdf"},
	"irb-26-29":      {Title: "Internal Revenue Bulletin 2026-29, Announcement 2026-11 (business mileage rate from July 1, 2026)", URL: "https://www.irs.gov/pub/irs-irbs/irb26-29.pdf"},
	"i1040sc-2025":   {Title: "2025 Instructions for Schedule C (Form 1040)", URL: "https://www.irs.gov/pub/irs-prior/i1040sc--2025.pdf"},
	"i1040sc-2026d":  {Title: "2026 Instructions for Schedule C (Form 1040), IRS draft of October 8, 2026", URL: "https://www.irs.gov/pub/irs-dft/i1040sc--dft.pdf"},
	"rp-13-13":       {Title: "Rev. Proc. 2013-13, simplified method for business use of the home", URL: "https://www.irs.gov/pub/irs-drop/rp-13-13.pdf"},
	"f1040sse-2026d": {Title: "2026 Schedule SE (Form 1040), IRS draft", URL: "https://www.irs.gov/pub/irs-dft/f1040sse--dft.pdf"},
	"i1040sse-2025":  {Title: "2025 Instructions for Schedule SE (Form 1040)", URL: "https://www.irs.gov/pub/irs-prior/i1040sse--2025.pdf"},
	"i1040sse-2026d": {Title: "2026 Instructions for Schedule SE (Form 1040), IRS draft of August 5, 2026", URL: "https://www.irs.gov/pub/irs-dft/i1040sse--dft.pdf"},
	"f8995-2025":     {Title: "2025 Form 8995, Qualified Business Income Deduction Simplified Computation", URL: "https://www.irs.gov/pub/irs-prior/f8995--2025.pdf"},
	"f8995-2026d":    {Title: "2026 Form 8995, IRS draft", URL: "https://www.irs.gov/pub/irs-dft/f8995--dft.pdf"},
	"f8995a-2025":    {Title: "2025 Form 8995-A, Qualified Business Income Deduction", URL: "https://www.irs.gov/pub/irs-prior/f8995a--2025.pdf"},
	"f8995a-2026d":   {Title: "2026 Form 8995-A, IRS draft", URL: "https://www.irs.gov/pub/irs-dft/f8995a--dft.pdf"},
	"p560-2025":      {Title: "Publication 560 (2025), Retirement Plans for Small Business", URL: "https://www.irs.gov/pub/irs-prior/p560--2025.pdf"},
}

func seParam[T any](status taxdata.Status, doc, at string, v T) taxdata.Param[T] {
	return taxdata.Param[T]{Meta: taxdata.Meta{Status: status, Doc: doc, At: at}, Value: v}
}

func seEstimate[T any](doc, at, note string, v T) taxdata.Param[T] {
	return taxdata.Param[T]{Meta: taxdata.Meta{Status: taxdata.Estimate, Doc: doc, At: at, Note: note}, Value: v}
}

func seRate(s string) taxdata.Rate {
	r, err := taxdata.ParseRate(s)
	if err != nil {
		panic(err)
	}
	return r
}

func seMoney(d int64) taxdata.Money { return taxdata.Money(d * 100) }

func seByStatus(single, mfj, mfs, hoh, qss int64) taxdata.ByStatus[taxdata.Money] {
	return taxdata.ByStatus[taxdata.Money]{Single: seMoney(single), MFJ: seMoney(mfj), MFS: seMoney(mfs), HOH: seMoney(hoh), QSS: seMoney(qss)}
}

// The 2027 estimates follow the reconciled research (deductions.final.json
// and planning.final.json): the published index method, which reproduces
// every 2025 and 2026 amount, applied to the price data final on
// 2026-11-01. They are replaced when the IRS publishes the 2027 amounts.
const (
	est2027Retirement = "SerieX estimate (IRC 415(d) method: CPI-U July-September 2026 over the base quarter, increase rounded down to the statutory step); the 2027 retirement-limit notice was not out on 2026-11-01."
	est2027Inflation  = "SerieX estimate (IRC 1(f)(3) method with the chained CPI-U, September 2025 to August 2026); the 2027 inflation revenue procedure was not out on 2026-11-01."
)

var seAmountsByYear = map[int]*seAmounts{
	2025: {
		NetEarningsFactor: seParam(taxdata.Final, "f1040sse-2025", "line 4a", seRate("0.9235")),
		SSRate:            seParam(taxdata.Final, "f1040sse-2025", "line 10", seRate("0.124")),
		MedicareRate:      seParam(taxdata.Final, "f1040sse-2025", "line 11", seRate("0.029")),
		DeductibleShare:   seParam(taxdata.Final, "f1040sse-2025", "line 13", seRate("0.5")),
		MinNetEarnings:    seParam(taxdata.Final, "f1040sse-2025", "line 4c", seMoney(400)),
		ChurchMinimum:     seParam(taxdata.Final, "i1040sse-2025", "Who Must File Schedule SE", taxdata.Money(10828)),
		ChurchFloor:       seParam(taxdata.Final, "f1040sse-2025", "line 5b", seMoney(100)),
		MileageRates:      seParam(taxdata.Final, "n-25-05", "sec. 3, p. 2", []mileagePeriod{{From: "2025-01-01", To: "2025-12-31", Rate: seRate("0.70")}}),
		MealsShare:        seParam(taxdata.Final, "i1040sc-2025", "line 24b (IRC 274(n))", seRate("0.5")),
		HomeOfficeRate:    seParam(taxdata.Final, "rp-13-13", "sec. 4.08, pp. 8-9; 2025 Schedule C instructions, Simplified Method Worksheet", seMoney(5)),
		HomeOfficeArea:    seParam(taxdata.Final, "rp-13-13", "sec. 4.08, pp. 8-9", 300),
		QBIRate:           seParam(taxdata.Final, "f8995-2025", "lines 5, 9 and 14", seRate("0.2")),
		QBIThreshold:      seParam(taxdata.Final, "rp-24-40", "sec. 2.27", seByStatus(197300, 394600, 197300, 197300, 197300)),
		QBIPhaseIn:        seParam(taxdata.Final, "f8995a-2025", "line 23", seByStatus(50000, 100000, 50000, 50000, 50000)),
		QBIWageRate:       seParam(taxdata.Final, "f8995a-2025", "line 5", seRate("0.5")),
		QBIWagePartRate:   seParam(taxdata.Final, "f8995a-2025", "line 6", seRate("0.25")),
		QBIPropertyRate:   seParam(taxdata.Final, "f8995a-2025", "line 8", seRate("0.025")),
		QBIMinDeduction:   seParam(taxdata.Final, "pl-119-21", "sec. 70105(b) (the minimum deduction starts with 2026)", taxdata.Money(0)),
		QBIMinActiveQBI:   seParam(taxdata.Final, "pl-119-21", "sec. 70105(b) (the minimum deduction starts with 2026)", taxdata.Money(0)),
		PlanRateMax:       seParam(taxdata.Final, "p560-2025", "Rate Table for Self-Employed, p. 40 (IRC 404(a)(3))", seRate("0.25")),
		AnnualAdditions:   seParam(taxdata.Final, "n-24-80", "p. 1", seMoney(70000)),
		CompensationLimit: seParam(taxdata.Final, "n-24-80", "p. 2", seMoney(350000)),
		DeferralLimit:     seParam(taxdata.Final, "n-24-80", "p. 1", seMoney(23500)),
		CatchUp:           seParam(taxdata.Final, "n-24-80", "p. 1", seMoney(7500)),
		CatchUp60to63:     seParam(taxdata.Final, "n-24-80", "pp. 1-2", seMoney(11250)),
		SimpleDeferral:    seParam(taxdata.Final, "n-24-80", "p. 2", seMoney(16500)),
		SimpleCatchUp:     seParam(taxdata.Final, "n-24-80", "p. 2", seMoney(3500)),
		// Notice 2024-80 p. 2 prints the higher limits for plans of employers
		// with 25 or fewer employees; Publication 560 (2025) chapter 3 too.
		SimpleDeferralSmallEmployer: seParam(taxdata.Final, "n-24-80", "p. 2 (IRC 408(p)(2)(E)(i)(I))", seMoney(17600)),
		SimpleCatchUpSmallEmployer:  seParam(taxdata.Final, "n-24-80", "p. 2 (IRC 414(v)(2)(B)(iii))", seMoney(3850)),
		SimpleCatchUp6063:           seParam(taxdata.Final, "n-24-80", "p. 2", seMoney(5250)),
		SimpleMatchRate:             seParam(taxdata.Final, "p560-2025", "chapter 3, SIMPLE IRA plan contributions (IRC 408(p)(2)(C)(ii))", seRate("0.03")),
	},
	2026: {
		NetEarningsFactor: seParam(taxdata.Draft, "f1040sse-2026d", "line 4a", seRate("0.9235")),
		SSRate:            seParam(taxdata.Draft, "f1040sse-2026d", "line 10", seRate("0.124")),
		MedicareRate:      seParam(taxdata.Draft, "f1040sse-2026d", "line 11", seRate("0.029")),
		DeductibleShare:   seParam(taxdata.Draft, "f1040sse-2026d", "line 13", seRate("0.5")),
		MinNetEarnings:    seParam(taxdata.Draft, "f1040sse-2026d", "line 4c", seMoney(400)),
		ChurchMinimum:     seParam(taxdata.Draft, "i1040sse-2026d", "Who Must File Schedule SE", taxdata.Money(10828)),
		ChurchFloor:       seParam(taxdata.Draft, "f1040sse-2026d", "line 5b", seMoney(100)),
		MileageRates: seParam(taxdata.Final, "irb-26-29", "Announcement 2026-11, p. 49 (modifies Notice 2026-10 sec. 3 from July 1, 2026)", []mileagePeriod{
			{From: "2026-01-01", To: "2026-06-30", Rate: seRate("0.725")},
			{From: "2026-07-01", To: "2026-12-31", Rate: seRate("0.76")},
		}),
		MealsShare:        seParam(taxdata.Draft, "i1040sc-2026d", "What's New and line 24b (IRC 274(n))", seRate("0.5")),
		HomeOfficeRate:    seParam(taxdata.Final, "rp-13-13", "sec. 4.08, pp. 8-9; 2026 Schedule C instructions draft, Simplified Method Worksheet", seMoney(5)),
		HomeOfficeArea:    seParam(taxdata.Final, "rp-13-13", "sec. 4.08, pp. 8-9", 300),
		QBIRate:           seParam(taxdata.Draft, "f8995-2026d", "lines 5, 9 and 14", seRate("0.2")),
		QBIThreshold:      seParam(taxdata.Final, "rp-25-32", "sec. 4.26", seByStatus(201750, 403500, 201775, 201750, 201750)),
		QBIPhaseIn:        seParam(taxdata.Final, "pl-119-21", "sec. 70105(a) (IRC 199A(b)(3)(B), (d)(3)); 2026 Form 8995-A draft line 23", seByStatus(75000, 150000, 75000, 75000, 75000)),
		QBIWageRate:       seParam(taxdata.Draft, "f8995a-2026d", "line 5", seRate("0.5")),
		QBIWagePartRate:   seParam(taxdata.Draft, "f8995a-2026d", "line 6", seRate("0.25")),
		QBIPropertyRate:   seParam(taxdata.Draft, "f8995a-2026d", "line 8", seRate("0.025")),
		QBIMinDeduction:   seParam(taxdata.Final, "rp-25-32", "sec. 2.12 (IRC 199A(i)(1)(B))", seMoney(400)),
		QBIMinActiveQBI:   seParam(taxdata.Final, "rp-25-32", "sec. 2.12 (IRC 199A(i)(2)(A))", seMoney(1000)),
		PlanRateMax:       seParam(taxdata.Final, "irc", "sec. 404(a)(3)", seRate("0.25")),
		AnnualAdditions:   seParam(taxdata.Final, "n-25-67", "p. 1", seMoney(72000)),
		CompensationLimit: seParam(taxdata.Final, "n-25-67", "p. 2", seMoney(360000)),
		DeferralLimit:     seParam(taxdata.Final, "n-25-67", "p. 1", seMoney(24500)),
		CatchUp:           seParam(taxdata.Final, "n-25-67", "p. 1", seMoney(8000)),
		CatchUp60to63:     seParam(taxdata.Final, "n-25-67", "pp. 1-2", seMoney(11250)),
		SimpleDeferral:    seParam(taxdata.Final, "n-25-67", "p. 2", seMoney(17000)),
		SimpleCatchUp:     seParam(taxdata.Final, "n-25-67", "p. 2", seMoney(4000)),
		// The higher-limit catch-up stays $3,850 in 2026 while the general one
		// rises to $4,000 (Notice 2025-67 p. 2).
		SimpleDeferralSmallEmployer: seParam(taxdata.Final, "n-25-67", "p. 2 (IRC 408(p)(2)(E)(i)(I))", seMoney(18100)),
		SimpleCatchUpSmallEmployer:  seParam(taxdata.Final, "n-25-67", "p. 2 (IRC 414(v)(2)(B)(iii))", seMoney(3850)),
		SimpleCatchUp6063:           seParam(taxdata.Final, "n-25-67", "p. 2", seMoney(5250)),
		SimpleMatchRate:             seParam(taxdata.Final, "irc", "sec. 408(p)(2)(C)(ii)", seRate("0.03")),
	},
	2027: {
		NetEarningsFactor: seParam(taxdata.Final, "irc", "sec. 1402(a)(12)", seRate("0.9235")),
		SSRate:            seParam(taxdata.Final, "irc", "sec. 1401(a)", seRate("0.124")),
		MedicareRate:      seParam(taxdata.Final, "irc", "sec. 1401(b)(1)", seRate("0.029")),
		DeductibleShare:   seParam(taxdata.Final, "irc", "sec. 164(f)", seRate("0.5")),
		MinNetEarnings:    seParam(taxdata.Final, "irc", "sec. 1402(b)(2)", seMoney(400)),
		ChurchMinimum:     seParam(taxdata.Final, "irc", "sec. 1402(j)(2)", taxdata.Money(10828)),
		ChurchFloor:       seParam(taxdata.Final, "irc", "sec. 1402(j)(2)", seMoney(100)),
		MileageRates: seEstimate("irb-26-29", "Announcement 2026-11, p. 49 (latest published rate)",
			"SerieX estimate: the 2027 business mileage rate was not out on 2026-11-01 (the IRS plans the notice for December 2026), so the latest published rate, 76 cents from July 1, 2026, is used.",
			[]mileagePeriod{{From: "2027-01-01", To: "2027-12-31", Rate: seRate("0.76")}}),
		MealsShare:                  seParam(taxdata.Final, "irc", "sec. 274(n)(1)", seRate("0.5")),
		HomeOfficeRate:              seParam(taxdata.Final, "rp-13-13", "sec. 4.08, pp. 8-9 (unchanged until the IRS updates it)", seMoney(5)),
		HomeOfficeArea:              seParam(taxdata.Final, "rp-13-13", "sec. 4.08, pp. 8-9", 300),
		QBIRate:                     seParam(taxdata.Final, "irc", "sec. 199A(a), (b)(2)", seRate("0.2")),
		QBIThreshold:                seEstimate("irc", "sec. 199A(e)(2)", est2027Inflation+" $157,500 base (2017), increase rounded down to $50 ($25 for mfs); joint is twice the single amount.", seByStatus(208300, 416600, 208325, 208300, 208300)),
		QBIPhaseIn:                  seParam(taxdata.Final, "irc", "sec. 199A(b)(3)(B), (d)(3) (not indexed)", seByStatus(75000, 150000, 75000, 75000, 75000)),
		QBIWageRate:                 seParam(taxdata.Final, "irc", "sec. 199A(b)(2)(B)(i)", seRate("0.5")),
		QBIWagePartRate:             seParam(taxdata.Final, "irc", "sec. 199A(b)(2)(B)(ii)", seRate("0.25")),
		QBIPropertyRate:             seParam(taxdata.Final, "irc", "sec. 199A(b)(2)(B)(ii)", seRate("0.025")),
		QBIMinDeduction:             seEstimate("irc", "sec. 199A(i)(1)(B), (i)(3)", est2027Inflation+" $400 base (2025), rounded to the nearest $5.", seMoney(415)),
		QBIMinActiveQBI:             seEstimate("irc", "sec. 199A(i)(2)(A), (i)(3)", est2027Inflation+" $1,000 base (2025), rounded to the nearest $5.", seMoney(1030)),
		PlanRateMax:                 seParam(taxdata.Final, "irc", "sec. 404(a)(3)", seRate("0.25")),
		AnnualAdditions:             seEstimate("irc", "sec. 415(c)(1)(A), (d)", est2027Retirement+" $40,000 base (July-September 2001), step $1,000.", seMoney(75000)),
		CompensationLimit:           seEstimate("irc", "sec. 401(a)(17)(B)", est2027Retirement+" $200,000 base (July-September 2001), step $5,000.", seMoney(375000)),
		DeferralLimit:               seEstimate("irc", "sec. 402(g)(4)", est2027Retirement+" $15,000 base (July-September 2005), step $500.", seMoney(25500)),
		CatchUp:                     seEstimate("irc", "sec. 414(v)(2)(C)(i)", est2027Retirement+" $5,000 base (July-September 2005), step $500.", seMoney(8500)),
		CatchUp60to63:               seEstimate("irc", "sec. 414(v)(2)(E)(i), (C)(i)", est2027Retirement+" $11,250 base (July-September 2024), step $500.", seMoney(11750)),
		SimpleDeferral:              seEstimate("irc", "sec. 408(p)(2)(E)(iii)(I)", est2027Retirement+" $10,000 base (July-September 2004), step $500.", seMoney(17500)),
		SimpleCatchUp:               seEstimate("irc", "sec. 414(v)(2)(C)(i)", est2027Retirement+" $2,500 base (July-September 2005), step $500.", seMoney(4000)),
		SimpleDeferralSmallEmployer: seEstimate("irc", "sec. 408(p)(2)(E)(i)(I), (ii), (iii)(II)", est2027Retirement+" $17,600 base (July-September 2023), step $500.", seMoney(19100)),
		SimpleCatchUpSmallEmployer:  seEstimate("irc", "sec. 414(v)(2)(B)(iii), (C)(ii)", est2027Retirement+" $3,850 base (July-September 2023), step $500.", seMoney(3850)),
		SimpleCatchUp6063:           seEstimate("irc", "sec. 414(v)(2)(E)(ii), (C)(i)", est2027Retirement+" $5,250 base (July-September 2024), step $500.", seMoney(5250)),
		SimpleMatchRate:             seParam(taxdata.Final, "irc", "sec. 408(p)(2)(C)(ii)", seRate("0.03")),
	},
}

// seAmountsFor returns the self-employment amounts of a tax year.
func seAmountsFor(year int) (*seAmounts, error) {
	a, ok := seAmountsByYear[year]
	if !ok {
		return nil, fmt.Errorf("SerieX Tax has no self-employment amounts for tax year %d", year)
	}
	return a, nil
}

// seSource resolves a source id, from the taxdata list or seSources.
func seSource(id string) (taxdata.SourceDoc, bool) {
	if d, ok := seSources[id]; ok {
		return d, true
	}
	d, ok := taxdata.Sources()[id]
	return d, ok
}

// SelfEmploymentAmounts lists the self-employment amounts of a tax year for
// the tax tables and sources screen, in the same shape as taxdata entries
// (paths start with "selfEmployment.").
func SelfEmploymentAmounts(year int) ([]taxdata.Entry, error) {
	a, err := seAmountsFor(year)
	if err != nil {
		return nil, err
	}
	var out []taxdata.Entry
	err = walkSEAmounts(a, func(name string, m taxdata.Meta, v any) error {
		doc, ok := seSource(m.Doc)
		if !ok {
			return fmt.Errorf("selfEmployment.%s: unknown source %q", name, m.Doc)
		}
		raw, err := json.Marshal(seEntryValue(v))
		if err != nil {
			return err
		}
		src := doc.URL
		if m.At != "" {
			src += ", " + m.At
		}
		out = append(out, taxdata.Entry{Path: "selfEmployment." + name, Status: m.Status, Source: src, Title: doc.Title, Note: m.Note, Value: raw})
		return nil
	})
	return out, err
}

// seEntryValue turns mileage periods into plain JSON for the entries.
func seEntryValue(v any) any {
	if ps, ok := v.([]mileagePeriod); ok {
		out := make([]map[string]string, len(ps))
		for i, p := range ps {
			out[i] = map[string]string{"from": p.From, "to": p.To, "dollarsPerMile": p.Rate.String()}
		}
		return out
	}
	return v
}

// walkSEAmounts calls fn for every amount, with its field name in camelCase.
func walkSEAmounts(a *seAmounts, fn func(name string, m taxdata.Meta, v any) error) error {
	rv := reflect.ValueOf(a).Elem()
	rt := rv.Type()
	for i := 0; i < rt.NumField(); i++ {
		f := rt.Field(i)
		if !f.IsExported() {
			continue
		}
		fv := rv.Field(i)
		meta := fv.FieldByName("Meta").Interface().(taxdata.Meta)
		if err := fn(strings.ToLower(f.Name[:1])+f.Name[1:], meta, fv.FieldByName("Value").Interface()); err != nil {
			return err
		}
	}
	return nil
}

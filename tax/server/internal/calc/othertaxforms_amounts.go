package calc

import (
	"encoding/json"
	"fmt"
	"sort"

	"seriextax/internal/taxdata"
)

// The amounts Forms 6251, 8959, 8960, 8606 and 5329 use, per tax year, each
// with its source and status under the rules of the taxdata package (final,
// draft, derived, estimate). Amounts that already live in taxdata (the
// capital gain bands, the IRA contribution limits, the 10% early
// distribution rate, the 2026 limit on itemized deductions) are read from
// there and not repeated here. FormAmounts lists these values for the tax
// tables and sources screen.

// sourced is one amount with where it comes from.
type sourced[T any] struct {
	V      T
	Status taxdata.Status
	Src    string // URL plus page or section
	Note   string // how an estimate or a reading of the law was made
}

// statusAmounts is a whole-dollar amount per filing status.
type statusAmounts struct{ Single, MFJ, MFS, HOH, QSS int64 }

func (s statusAmounts) For(st string) int64 {
	switch st {
	case taxdata.MFJ:
		return s.MFJ
	case taxdata.MFS:
		return s.MFS
	case taxdata.HOH:
		return s.HOH
	case taxdata.QSS:
		return s.QSS
	}
	return s.Single
}

// phaseRange is a phase-out from Start to Start+Width (whole dollars).
type phaseRange struct{ Start, Width int64 }

// rothRanges are the Roth IRA contribution phase-out ranges (IRC 408A(c)(3)).
type rothRanges struct {
	Single phaseRange // single, head of household, separate and lived apart all year
	Joint  phaseRange // joint and qualifying surviving spouse
	MFS    phaseRange // separate and lived with the spouse at any time
}

// earlyLimits are the dollar limits of some exceptions to the 10% tax.
type earlyLimits struct {
	FirstHome     int64 // exception 09, lifetime
	BirthAdoption int64 // exception 19, per child
	Emergency     int64 // exception 23, per year
	DomesticAbuse int64 // exception 22
	LongTermCare  int64 // exception 24 (0 before 2026: no code on the form)
}

type otherTaxYear struct {
	AMTExemption     sourced[statusAmounts]
	AMTPhaseOutStart sourced[statusAmounts]
	AMTPhaseOutRate  sourced[taxdata.Rate]
	AMTBreakpoint    sourced[statusAmounts] // line 6 amount where 28% starts
	AMTSubtraction   sourced[statusAmounts] // subtracted in the 28% formula
	AMTLowRate       sourced[taxdata.Rate]
	AMTHighRate      sourced[taxdata.Rate]
	// AMTMFSAddBackRate is the rate of the married-filing-separately
	// addition to line 4 (IRC 55(d)(2), last sentence). It starts where the
	// separate exemption is fully phased out and stops at the separate
	// exemption amount.
	AMTMFSAddBackRate sourced[taxdata.Rate]
	AMTQSBSRate       sourced[taxdata.Rate] // line 2h

	NIITRate      sourced[taxdata.Rate]
	NIITThreshold sourced[statusAmounts]

	MedicareAddlRate      sourced[taxdata.Rate]
	MedicareAddlThreshold sourced[statusAmounts]
	MedicareRate          sourced[taxdata.Rate] // regular employee Medicare tax (Form 8959 line 21)

	SimpleEarlyRate sourced[taxdata.Rate] // SIMPLE IRA within 2 years
	ExcessRate      sourced[taxdata.Rate] // excess contributions
	RMDRate         sourced[taxdata.Rate] // missed required distribution
	RMDRateFixed    sourced[taxdata.Rate] // corrected within the correction window
	EarlyLimits     sourced[earlyLimits]
	RothPhaseOut    sourced[rothRanges]
	QCDLimit        sourced[int64]
}

const (
	srcRP2440  = "https://www.irs.gov/pub/irs-drop/rp-24-40.pdf"
	srcRP2532  = "https://www.irs.gov/pub/irs-drop/rp-25-32.pdf"
	srcN2480   = "https://www.irs.gov/pub/irs-drop/n-24-80.pdf"
	srcN2567   = "https://www.irs.gov/pub/irs-drop/n-25-67.pdf"
	srcN2633   = "https://www.irs.gov/pub/irs-drop/n-26-33.pdf"
	srcPL11921 = "https://www.congress.gov/119/plaws/publ21/PLAW-119publ21.pdf"
	srcIRC     = "https://uscode.house.gov/us/usc/119-136/t26/"
	srcF6251   = "https://www.irs.gov/pub/irs-prior/f6251--2025.pdf"
	srcF6251D  = "https://www.irs.gov/pub/irs-dft/f6251--dft.pdf"
	srcI6251   = "https://www.irs.gov/pub/irs-prior/i6251--2025.pdf"
	srcI5329   = "https://www.irs.gov/pub/irs-prior/i5329--2025.pdf"
	srcI5329D  = "https://www.irs.gov/pub/irs-dft/i5329--dft.pdf"
	srcP590B   = "https://www.irs.gov/pub/irs-prior/p590b--2025.pdf"

	// est2027 says how the 2027 inflation amounts were estimated (reconciled
	// othertaxes research, section 14.3).
	est2027 = "SerieX estimate: the IRS had not published the 2027 amounts on Nov 1, 2026. The statutory base amount times the chained CPI-U for Sep 2025-Aug 2026 (182.85645, 11 months) over the base year's index, rounded as the law says."
)

func fixedRate(num, den int64, status taxdata.Status, src string) sourced[taxdata.Rate] {
	return sourced[taxdata.Rate]{V: taxdata.NewRate(num, den), Status: status, Src: src}
}

// otherTaxYears holds the amounts by tax year.
var otherTaxYears = map[int]*otherTaxYear{
	2025: {
		AMTExemption:      sourced[statusAmounts]{V: statusAmounts{88100, 137000, 68500, 88100, 137000}, Status: taxdata.Final, Src: srcRP2440 + ", sec. 3.11 (PDF p. 10)"},
		AMTPhaseOutStart:  sourced[statusAmounts]{V: statusAmounts{626350, 1252700, 626350, 626350, 1252700}, Status: taxdata.Final, Src: srcRP2440 + ", sec. 3.11 (PDF p. 11)"},
		AMTPhaseOutRate:   fixedRate(25, 100, taxdata.Final, srcI6251+", p. 9, Exemption Worksheet line 5"),
		AMTBreakpoint:     sourced[statusAmounts]{V: statusAmounts{239100, 239100, 119550, 239100, 239100}, Status: taxdata.Final, Src: srcRP2440 + ", sec. 3.11 (PDF p. 10); 2025 Form 6251 line 7"},
		AMTSubtraction:    sourced[statusAmounts]{V: statusAmounts{4782, 4782, 2391, 4782, 4782}, Status: taxdata.Final, Src: srcF6251 + ", lines 7, 18 and 39"},
		AMTLowRate:        fixedRate(26, 100, taxdata.Final, srcF6251+", line 7; IRC 55(b)(1)(A)"),
		AMTHighRate:       fixedRate(28, 100, taxdata.Final, srcF6251+", line 7; IRC 55(b)(1)(A)"),
		AMTMFSAddBackRate: fixedRate(25, 100, taxdata.Final, srcI6251+", p. 9, Line 4 (example: $920,350 becomes $925,350)"),
		AMTQSBSRate:       fixedRate(7, 100, taxdata.Final, srcI6251+", p. 4, Line 2h; IRC 57(a)(7)"),

		NIITRate:      fixedRate(38, 1000, taxdata.Final, "https://www.irs.gov/pub/irs-prior/f8960--2025.pdf, line 17; IRC 1411(a)(1)"),
		NIITThreshold: sourced[statusAmounts]{V: statusAmounts{200000, 250000, 125000, 200000, 250000}, Status: taxdata.Final, Src: "https://www.irs.gov/pub/irs-prior/i8960--2025.pdf, p. 22, Line 14; IRC 1411(b) (not indexed)"},

		MedicareAddlRate:      fixedRate(9, 1000, taxdata.Final, "https://www.irs.gov/pub/irs-prior/f8959--2025.pdf, lines 7, 13 and 17; IRC 3101(b)(2)"),
		MedicareAddlThreshold: sourced[statusAmounts]{V: statusAmounts{200000, 250000, 125000, 200000, 200000}, Status: taxdata.Final, Src: "https://www.irs.gov/pub/irs-prior/f8959--2025.pdf, line 5; IRC 3101(b)(2) (not indexed)"},
		MedicareRate:          fixedRate(145, 10000, taxdata.Final, "https://www.irs.gov/pub/irs-prior/f8959--2025.pdf, line 21; IRC 3101(b)(1)"),

		SimpleEarlyRate: fixedRate(25, 100, taxdata.Final, srcI5329+", p. 5, Line 4; IRC 72(t)(6)"),
		ExcessRate:      fixedRate(6, 100, taxdata.Final, "https://www.irs.gov/pub/irs-prior/f5329--2025.pdf, lines 17, 25 and 49; IRC 4973(a)"),
		RMDRate:         fixedRate(25, 100, taxdata.Final, srcI5329+", p. 9, Part IX; IRC 4974(a)"),
		RMDRateFixed:    fixedRate(10, 100, taxdata.Final, srcI5329+", p. 9, Reduced tax rate; IRC 4974(e)"),
		EarlyLimits:     sourced[earlyLimits]{V: earlyLimits{FirstHome: 10000, BirthAdoption: 5000, Emergency: 1000, DomesticAbuse: 10300}, Status: taxdata.Final, Src: srcI5329 + ", p. 5 (exceptions 09, 19, 22, 23); " + srcN2480 + ", p. 5 (domestic abuse limit)"},
		RothPhaseOut:    sourced[rothRanges]{V: rothRanges{Single: phaseRange{150000, 15000}, Joint: phaseRange{236000, 10000}, MFS: phaseRange{0, 10000}}, Status: taxdata.Final, Src: srcN2480 + ", pp. 4-5; IRC 408A(c)(3)"},
		QCDLimit:        sourced[int64]{V: 108000, Status: taxdata.Final, Src: srcN2480 + ", p. 5; IRC 408(d)(8)(G)"},
	},
	2026: {
		AMTExemption:     sourced[statusAmounts]{V: statusAmounts{90100, 140200, 70100, 90100, 140200}, Status: taxdata.Final, Src: srcRP2532 + ", sec. 3.10 (PDF p. 16); 2026 Form 6251 (IRS draft) line 5"},
		AMTPhaseOutStart: sourced[statusAmounts]{V: statusAmounts{500000, 1000000, 500000, 500000, 1000000}, Status: taxdata.Final, Src: srcRP2532 + ", sec. 3.10 (PDF p. 17); Public Law 119-21 sec. 70107(b)"},
		AMTPhaseOutRate:  fixedRate(50, 100, taxdata.Final, srcPL11921+", sec. 70107(c), 139 Stat. 163 (IRC 55(d)(2) reads 50% from 2026)"),
		AMTBreakpoint:    sourced[statusAmounts]{V: statusAmounts{244500, 244500, 122250, 244500, 244500}, Status: taxdata.Final, Src: srcRP2532 + ", sec. 3.10 (PDF p. 16); 2026 Form 6251 (IRS draft) line 7"},
		AMTSubtraction:   sourced[statusAmounts]{V: statusAmounts{4890, 4890, 2445, 4890, 4890}, Status: taxdata.Derived, Src: srcF6251D + ", lines 7, 18 and 39", Note: "2% of the breakpoint (28% of the excess over it plus 26% of it); the 2026 draft form prints it."},
		AMTLowRate:       fixedRate(26, 100, taxdata.Final, srcF6251D+", line 7; IRC 55(b)(1)(A)"),
		AMTHighRate:      fixedRate(28, 100, taxdata.Final, srcF6251D+", line 7; IRC 55(b)(1)(A)"),
		AMTMFSAddBackRate: sourced[taxdata.Rate]{V: taxdata.NewRate(50, 100), Status: taxdata.Derived, Src: srcPL11921 + ", sec. 70107(c); 2026 Form 6251 (IRS draft) line 4",
			Note: "Reading of the law: Public Law 119-21 puts 50% in place of 25% throughout IRC 55(d)(2), which holds the separate-return addition. The 2026 Instructions for Form 6251 are not out to confirm it; a switch in the household's Form 6251 facts (mfsAddBack25) uses 25% instead."},
		AMTQSBSRate: fixedRate(7, 100, taxdata.Final, srcPL11921+", sec. 70431(a)(4)(A) (IRC 57(a)(7), stock acquired before Sept. 28, 2010)"),

		NIITRate:      fixedRate(38, 1000, taxdata.Final, "https://www.irs.gov/pub/irs-dft/f8960--dft.pdf, line 17; IRC 1411(a)(1)"),
		NIITThreshold: sourced[statusAmounts]{V: statusAmounts{200000, 250000, 125000, 200000, 250000}, Status: taxdata.Final, Src: "https://www.irs.gov/pub/irs-dft/i8960--dft.pdf, Line 14 (PDF p. 23); IRC 1411(b) (not indexed)"},

		MedicareAddlRate:      fixedRate(9, 1000, taxdata.Final, "https://www.irs.gov/pub/irs-dft/f8959--dft.pdf, lines 7, 11 and 18; IRC 3101(b)(2)"),
		MedicareAddlThreshold: sourced[statusAmounts]{V: statusAmounts{200000, 250000, 125000, 200000, 200000}, Status: taxdata.Final, Src: "https://www.irs.gov/pub/irs-dft/f8959--dft.pdf, line 5; IRC 3101(b)(2) (not indexed)"},
		MedicareRate:          fixedRate(145, 10000, taxdata.Final, "https://www.irs.gov/pub/irs-dft/f8959--dft.pdf, line 21; IRC 3101(b)(1)"),

		SimpleEarlyRate: fixedRate(25, 100, taxdata.Final, srcI5329D+", Line 4 (PDF p. 6); IRC 72(t)(6)"),
		ExcessRate:      fixedRate(6, 100, taxdata.Final, "https://www.irs.gov/pub/irs-dft/f5329--dft.pdf, lines 17, 25 and 49; IRC 4973(a)"),
		RMDRate:         fixedRate(25, 100, taxdata.Final, srcI5329D+", Part IX (PDF p. 10); IRC 4974(a)"),
		RMDRateFixed:    fixedRate(10, 100, taxdata.Final, srcI5329D+", Part IX, Reduced tax rate; IRC 4974(e)"),
		EarlyLimits:     sourced[earlyLimits]{V: earlyLimits{FirstHome: 10000, BirthAdoption: 5000, Emergency: 1000, DomesticAbuse: 10500, LongTermCare: 2600}, Status: taxdata.Final, Src: srcI5329D + ", PDF pp. 5-6 (exceptions 09, 19, 22, 23, 24); " + srcN2567 + ", p. 5 (domestic abuse); " + srcN2633 + ", p. 2 (long-term care)"},
		RothPhaseOut:    sourced[rothRanges]{V: rothRanges{Single: phaseRange{153000, 15000}, Joint: phaseRange{242000, 10000}, MFS: phaseRange{0, 10000}}, Status: taxdata.Final, Src: srcN2567 + ", pp. 4-5; IRC 408A(c)(3)"},
		QCDLimit:        sourced[int64]{V: 111000, Status: taxdata.Final, Src: srcN2567 + ", p. 5; IRC 408(d)(8)(G)"},
	},
	2027: {
		AMTExemption:      sourced[statusAmounts]{V: statusAmounts{93000, 144700, 72350, 93000, 144700}, Status: taxdata.Estimate, Src: srcIRC + " sec. 55(d)(1), (d)(4)(B)", Note: est2027 + " Base $70,300 and $109,400 (2017 index 138.23675), nearest $100; separate returns half the joint amount."},
		AMTPhaseOutStart:  sourced[statusAmounts]{V: statusAmounts{515950, 1031900, 515950, 515950, 1031900}, Status: taxdata.Estimate, Src: srcPL11921 + ", sec. 70107(b) (IRC 55(d)(4)(B))", Note: est2027 + " Base $1,000,000 (2025 index 177.20583), nearest $100; other statuses half the joint amount."},
		AMTPhaseOutRate:   fixedRate(50, 100, taxdata.Final, srcPL11921+", sec. 70107(c) (permanent)"),
		AMTBreakpoint:     sourced[statusAmounts]{V: statusAmounts{252500, 252500, 126250, 252500, 252500}, Status: taxdata.Estimate, Src: srcIRC + " sec. 55(b)(1), (d)(3)", Note: est2027 + " Base $175,000 (2011, converted index 126.7521), nearest $100; separate returns half."},
		AMTSubtraction:    sourced[statusAmounts]{V: statusAmounts{5050, 5050, 2525, 5050, 5050}, Status: taxdata.Estimate, Src: srcIRC + " sec. 55(b)(1)", Note: "2% of the estimated 2027 breakpoint, as on the published forms."},
		AMTLowRate:        fixedRate(26, 100, taxdata.Final, srcIRC+" sec. 55(b)(1)(A)"),
		AMTHighRate:       fixedRate(28, 100, taxdata.Final, srcIRC+" sec. 55(b)(1)(A)"),
		AMTMFSAddBackRate: sourced[taxdata.Rate]{V: taxdata.NewRate(50, 100), Status: taxdata.Derived, Src: srcPL11921 + ", sec. 70107(c)", Note: "Same reading of the law as for 2026."},
		AMTQSBSRate:       fixedRate(7, 100, taxdata.Final, srcPL11921+", sec. 70431(a)(4)(A)"),

		NIITRate:      fixedRate(38, 1000, taxdata.Final, srcIRC+" sec. 1411(a)(1)"),
		NIITThreshold: sourced[statusAmounts]{V: statusAmounts{200000, 250000, 125000, 200000, 250000}, Status: taxdata.Final, Src: srcIRC + " sec. 1411(b) (not indexed)"},

		MedicareAddlRate:      fixedRate(9, 1000, taxdata.Final, srcIRC+" sec. 3101(b)(2), 1401(b)(2)"),
		MedicareAddlThreshold: sourced[statusAmounts]{V: statusAmounts{200000, 250000, 125000, 200000, 200000}, Status: taxdata.Final, Src: srcIRC + " sec. 3101(b)(2) (not indexed)"},
		MedicareRate:          fixedRate(145, 10000, taxdata.Final, srcIRC+" sec. 3101(b)(1)"),

		SimpleEarlyRate: fixedRate(25, 100, taxdata.Final, srcIRC+" sec. 72(t)(6)"),
		ExcessRate:      fixedRate(6, 100, taxdata.Final, srcIRC+" sec. 4973(a)"),
		RMDRate:         fixedRate(25, 100, taxdata.Final, srcIRC+" sec. 4974(a)"),
		RMDRateFixed:    fixedRate(10, 100, taxdata.Final, srcIRC+" sec. 4974(e)"),
		EarlyLimits: sourced[earlyLimits]{V: earlyLimits{FirstHome: 10000, BirthAdoption: 5000, Emergency: 1000, DomesticAbuse: 10900, LongTermCare: 2700}, Status: taxdata.Estimate, Src: srcIRC + " sec. 72(t)(2), (t)(8)",
			Note: est2027 + " Domestic abuse: base $10,000 (2023), nearest $100; long-term care: base $2,500 (2023), increase to the nearest $100. The other limits are fixed by the law."},
		RothPhaseOut: sourced[rothRanges]{V: rothRanges{Single: phaseRange{158000, 15000}, Joint: phaseRange{250000, 10000}, MFS: phaseRange{0, 10000}}, Status: taxdata.Estimate, Src: srcIRC + " sec. 408A(c)(3)",
			Note: est2027 + " Bases $95,000 and $150,000 (2005 index 109.84717), increase to the nearest $1,000; the separate-return range is fixed."},
		QCDLimit: sourced[int64]{V: 114000, Status: taxdata.Estimate, Src: srcIRC + " sec. 408(d)(8)(G)", Note: est2027 + " Base $100,000 (2022 index 159.87925), nearest $1,000."},
	},
}

// otherTax returns the year's amounts (the calculator only runs for years
// taxdata has, and this table must cover each of them; a test checks it).
func (r *ret) otherTax() *otherTaxYear {
	if y, ok := otherTaxYears[r.year]; ok {
		return y
	}
	return otherTaxYears[2027]
}

// FormAmounts lists the amounts Forms 6251, 8959, 8960, 8606 and 5329 use for
// a tax year, with their sources, for the tax tables and sources screen (the
// other amounts are in taxdata.Year.Entries). Paths start with "forms.".
func FormAmounts(year int) ([]taxdata.Entry, error) {
	y, ok := otherTaxYears[year]
	if !ok {
		return nil, fmt.Errorf("SerieX Tax has no form amounts for tax year %d", year)
	}
	var out []taxdata.Entry
	add := func(path string, status taxdata.Status, src, note string, v any) {
		raw, err := json.Marshal(v)
		if err != nil {
			raw = []byte("null")
		}
		out = append(out, taxdata.Entry{Path: "forms." + path, Status: status, Source: src, Note: note, Value: raw})
	}
	addS := func(path string, s sourced[statusAmounts]) {
		add(path, s.Status, s.Src, s.Note, map[string]int64{"single": s.V.Single, "mfj": s.V.MFJ, "mfs": s.V.MFS, "hoh": s.V.HOH, "qss": s.V.QSS})
	}
	addR := func(path string, s sourced[taxdata.Rate]) { add(path, s.Status, s.Src, s.Note, s.V.String()) }
	addS("amt.exemption", y.AMTExemption)
	addS("amt.phaseOutStart", y.AMTPhaseOutStart)
	addR("amt.phaseOutRate", y.AMTPhaseOutRate)
	addS("amt.breakpoint", y.AMTBreakpoint)
	addS("amt.subtraction", y.AMTSubtraction)
	addR("amt.lowRate", y.AMTLowRate)
	addR("amt.highRate", y.AMTHighRate)
	addR("amt.mfsAddBackRate", y.AMTMFSAddBackRate)
	addR("amt.qsbsRate", y.AMTQSBSRate)
	addR("niit.rate", y.NIITRate)
	addS("niit.threshold", y.NIITThreshold)
	addR("addlMedicare.rate", y.MedicareAddlRate)
	addS("addlMedicare.threshold", y.MedicareAddlThreshold)
	addR("addlMedicare.regularRate", y.MedicareRate)
	addR("early.simpleRate", y.SimpleEarlyRate)
	add("early.limits", y.EarlyLimits.Status, y.EarlyLimits.Src, y.EarlyLimits.Note, y.EarlyLimits.V)
	addR("excess.rate", y.ExcessRate)
	addR("rmd.rate", y.RMDRate)
	addR("rmd.correctedRate", y.RMDRateFixed)
	add("roth.phaseOut", y.RothPhaseOut.Status, y.RothPhaseOut.Src, y.RothPhaseOut.Note, y.RothPhaseOut.V)
	add("qcd.limit", y.QCDLimit.Status, y.QCDLimit.Src, y.QCDLimit.Note, y.QCDLimit.V)
	ages := make([]int, 0, len(uniformLifetime))
	for a := range uniformLifetime {
		ages = append(ages, a)
	}
	sort.Ints(ages)
	table := make(map[string]string, len(ages))
	for _, a := range ages {
		d := uniformLifetime[a]
		table[fmt.Sprint(a)] = fmt.Sprintf("%d.%d", d/10, d%10)
	}
	add("rmd.uniformLifetimeTable", taxdata.Final, srcP590B+", Appendix B, Table III (PDF p. 67); Treas. Reg. 1.401(a)(9)-9(c)", "Divisor by the age reached in the year; 120 means 120 and older.", table)
	add("rmd.startAge", taxdata.Final, "https://www.govinfo.gov/content/pkg/FR-2024-07-19/pdf/2024-14542.pdf (T.D. 10001, Treas. Reg. 1.401(a)(9)-2(b)(2)); IRC 401(a)(9)(C)(v)",
		"Born before July 1, 1949: 70 1/2; July 1, 1949 to 1950: 72; 1951 to 1959: 73 (1959 follows the proposed regulation); 1960 or later: 75.", map[string]string{"before 1949-07-01": "70.5", "1949-07-01 to 1950": "72", "1951 to 1959": "73", "1960 or later": "75"})
	return out, nil
}

package calc

import (
	"math"
	"testing"
)

// Realistic households across 2025, 2026 and 2027 and every filing status.
// Every expected number is worked out by hand in the comments from the forms,
// instructions and tax tables (the 2027 amounts are the SerieX estimates in
// taxdata). Rounding: each line is rounded once, half up.
type household struct {
	name     string
	in       Input
	lines    map[string]map[string]int64 // form -> line -> dollars
	marginal float64                     // expected marginal rate; 0 = not checked
	notes    []string                    // substrings that must appear in the notes
	absent   []string                    // forms that must not be attached
}

func TestHouseholds(t *testing.T) {
	for _, h := range households() {
		t.Run(h.name, func(t *testing.T) {
			res := mustCompute(t, h.in)
			for form, want := range h.lines {
				expect(t, res, form, want)
			}
			if h.marginal != 0 && math.Abs(res.Summary.MarginalRate-h.marginal) > 1e-9 {
				t.Errorf("marginal rate %.4f, want %.4f", res.Summary.MarginalRate, h.marginal)
			}
			for _, n := range h.notes {
				if !hasNote(res, n) {
					t.Errorf("missing note %q", n)
				}
			}
			for _, f := range h.absent {
				if attached(res, f) {
					t.Errorf("%s should not be attached", f)
				}
			}
			// Totals agree with the summary.
			s := res.Summary
			if s.Overpaid > 0 && s.AmountOwed > 0 {
				t.Error("both an overpayment and an amount owed")
			}
			if s.Payments-s.TotalTax != s.Overpaid-s.AmountOwed || s.Refund+s.AppliedToNextYear != s.Overpaid {
				t.Errorf("payments %d - total tax %d differs from overpaid %d - owed %d (refund %d, applied %d)", s.Payments, s.TotalTax, s.Overpaid, s.AmountOwed, s.Refund, s.AppliedToNextYear)
			}
		})
	}
}

func households() []household {
	return []household{
		{
			// 2025 single renter. Wages 58,250.40 round to 58,250; interest
			// 412.60 to 413 (no Schedule B: not over $1,500). Line 9 = 58,663.
			// Student loan interest 1,200: income 58,663 is under $85,000, so
			// all of it; line 10 = 1,200; AGI = 57,463. Standard deduction
			// 15,750; taxable income 41,713. Tax Table row 41,700-41,750,
			// middle 41,725: 1,192.50 + 12% x 29,800 = 4,768.50, so 4,769.
			// Withheld 6,100; refund 1,331. Marginal: $1,000 more gives taxable
			// income 42,713, tax 4,889 (middle 42,725: 1,192.50 + 12% x 30,800
			// = 4,888.50): +120, so 12%.
			name: "2025 single renter",
			in: Input{Year: 2025, FilingStatus: "single", Taxpayer: person("1992-06-15"),
				W2s:         []W2{{Owner: Taxpayer, Employer: "Acme", Wages: Cents(5825040), FedWithheld: Dollars(6100), SSTax: Cents(361152), MedicareTax: Cents(84463)}},
				Interest:    []Interest{{Payer: "Credit union", Interest: Cents(41260)}},
				Adjustments: AdjustmentItems{StudentLoanInterest: Dollars(1200)}},
			lines: map[string]map[string]int64{
				"f1040":   {"1a": 58250, "1z": 58250, "2b": 413, "9": 58663, "10": 1200, "11a": 57463, "12e": 15750, "14": 15750, "15": 41713, "16": 4769, "18": 4769, "22": 4769, "24": 4769, "25a": 6100, "33": 6100, "34": 1331, "35a": 1331},
				"f1040s1": {"21": 1200, "26": 1200},
			},
			marginal: 0.12,
			absent:   []string{"f1040sb", "f1040sa", "f1040s2", "f1040s3"},
		},
		{
			// 2025 married filing jointly, two children, homeowners. Wages
			// 96,000 + 52,000 = 148,000; interest 950; ordinary dividends 1,800
			// (qualified 1,500): Schedule B is needed (dividends over $1,500).
			// Line 9 = 150,750 = AGI. Schedule A: taxes 8,900 + 6,300 = 15,200,
			// under the $40,000 limit; mortgage interest 15,800 (balance
			// 420,000, under $750,000); cash gifts 3,000 (under 60% of AGI);
			// total 34,000, more than the 31,500 standard deduction. Taxable
			// income 116,750. Qualified Dividends worksheet: line 5 = 115,250;
			// 0% band ends at 96,700, so line 9 = 0; line 17 = 1,500 (225 at
			// 15%); line 22 = 0.22 x 115,250 - 10,172 = 15,183; line 23 =
			// 15,408; line 24 = 0.22 x 116,750 - 10,172 = 15,513; tax 15,408.
			// Child tax credit 2 x 2,200 = 4,400 (limit 15,408). Tax after
			// credits 11,008. Withheld 13,100; refund 2,092. Marginal: line 5
			// 116,250 gives 15,403 + 225 = 15,628: +220, 22%.
			name: "2025 married couple with children itemizing",
			in: Input{Year: 2025, FilingStatus: "mfj", Taxpayer: person("1984-02-01"), Spouse: personP("1986-07-01"),
				Dependents: []Dependent{child("2014-05-01"), child("2018-11-01")},
				W2s: []W2{
					{Owner: Taxpayer, Employer: "Hospital", Wages: Dollars(96000), FedWithheld: Dollars(9000), RetirementPlan: true},
					{Owner: Spouse, Employer: "School", Wages: Dollars(52000), FedWithheld: Dollars(4100)},
				},
				Interest:  []Interest{{Payer: "Bank", Interest: Dollars(950)}},
				Dividends: []Dividends{{Payer: "Index fund", Ordinary: Dollars(1800), Qualified: Dollars(1500)}},
				Itemized: ItemizedItems{StateLocalIncomeTax: Dollars(8900), RealEstateTax: Dollars(6300),
					Mortgages: []Mortgage{{Lender: "Mortgage Co", Interest: Dollars(15800), AverageBalance: Dollars(420000)}},
					Charity:   CharityItems{Cash50: Dollars(3000)}}},
			lines: map[string]map[string]int64{
				"f1040":   {"1z": 148000, "2b": 950, "3a": 1500, "3b": 1800, "9": 150750, "11a": 150750, "12e": 34000, "15": 116750, "16": 15408, "ws.qdcg.5": 115250, "ws.qdcg.18": 225, "ws.qdcg.22": 15183, "ws.qdcg.24": 15513, "19": 4400, "21": 4400, "22": 11008, "24": 11008, "25a": 13100, "34": 2092},
				"f1040sb": {"2": 950, "4": 950, "6": 1800},
				"f1040sa": {"5d": 15200, "5e": 15200, "7": 15200, "8a": 15800, "10": 15800, "11": 3000, "14": 3000, "17": 34000},
				"f1040s8": {"4": 2, "8": 4400, "12": 4400, "13": 15408, "14": 4400},
			},
			marginal: 0.22,
		},
		{
			// 2025 head of household, one child, restaurant server. Wages
			// 38,500 include 9,600 of qualified tips (box 7). Schedule 1-A: one
			// employer, line 4c = 9,600; under the $25,000 limit and income
			// under $150,000: deduction 9,600 (line 38 to Form 1040 line 13b).
			// Taxable income 38,500 - 23,625 - 9,600 = 5,275; Tax Table row
			// 5,250-5,300, middle 5,275 x 10% = 527.50, so 528. Child tax
			// credit 2,200 limited to 528; Schedule 8812 line 16a = 1,672; line
			// 17 = smaller of 1,672 and 1,700; line 20 = 15% x 36,000 = 5,400;
			// additional child tax credit 1,672. Withheld 1,200; refund 2,872.
			// Marginal: taxable income 6,275 gives tax 628; the credit used
			// rises 100 and the refundable part falls 100: +100, 10%.
			name: "2025 head of household server with tips",
			in: Input{Year: 2025, FilingStatus: "hoh", Taxpayer: person("1990-03-01"), Dependents: []Dependent{child("2016-08-01")},
				W2s: []W2{{Owner: Taxpayer, Employer: "Diner", Wages: Dollars(38500), FedWithheld: Dollars(1200), SSTax: Dollars(2387), MedicareTax: Cents(55825), SSTips: Dollars(9600), QualifiedTips: Dollars(9600)}}},
			lines: map[string]map[string]int64{
				"f1040":    {"11a": 38500, "12e": 23625, "13b": 9600, "14": 33225, "15": 5275, "16": 528, "19": 528, "22": 0, "24": 0, "28": 1672, "32": 1672, "33": 2872, "34": 2872},
				"f1040s1a": {"4a": 9600, "4c": 9600, "7": 9600, "13": 9600, "38": 9600},
				"f1040s8":  {"12": 2200, "14": 528, "16a": 1672, "16b": 1700, "17": 1672, "20": 5400, "27": 1672},
			},
			marginal: 0.10,
			notes:    []string{"earned income credit"},
		},
		{
			// 2025 married filing separately, lived with the spouse, age 67.
			// Wages 30,000; benefits 18,000. Social security worksheet: line 5
			// = 9,000 + 30,000 = 39,000; lived together, so line 16 = 85% x
			// 39,000 = 33,150; line 17 = 85% x 18,000 = 15,300; taxable 15,300.
			// AGI 45,300. Standard deduction 15,750 + 1,600 (65 or older) =
			// 17,350; no senior deduction (needs a joint return). Taxable income
			// 27,950; row 27,950-28,000, middle 27,975: 1,192.50 + 12% x 16,050
			// = 3,118.50, so 3,119. Withheld 2,000; owed 1,119. Marginal: line
			// 6b stays 15,300 (85% cap); taxable income 28,950 gives 3,239:
			// +120, 12%.
			name: "2025 married filing separately with benefits",
			in: Input{Year: 2025, FilingStatus: "mfs", Taxpayer: person("1958-05-20"),
				W2s:            []W2{{Owner: Taxpayer, Employer: "Shop", Wages: Dollars(30000), FedWithheld: Dollars(2000)}},
				SocialSecurity: []SocialSecurity{{Net: Dollars(18000)}}},
			lines: map[string]map[string]int64{
				"f1040": {"6a": 18000, "6b": 15300, "ws.ssb.16": 33150, "ws.ssb.17": 15300, "9": 45300, "12e": 17350, "15": 27950, "16": 3119, "24": 3119, "25a": 2000, "37": 1119},
			},
			marginal: 0.12,
			notes:    []string{"senior deduction needs a joint return"},
			absent:   []string{"f1040s1a"},
		},
		{
			// 2025 qualifying surviving spouse with a child of 13. Wages 88,000
			// (covered by a plan), interest 200; a 3,000 traditional IRA
			// contribution: the qss range starts at $126,000 and income is
			// 88,200, so all 3,000 is deductible. AGI 85,200. Standard deduction
			// 31,500 (itemized 14,000 is less). Taxable income 53,700; the mfj
			// column: row 53,700-53,750, middle 53,725: 2,385 + 12% x 29,875 =
			// 5,970. Child tax credit 2,200 (limit $200,000 for qss). Tax after
			// credits 3,770; withheld 7,000; refund 3,230. Marginal: 12%.
			name: "2025 qualifying surviving spouse",
			in: Input{Year: 2025, FilingStatus: "qss", Taxpayer: person("1978-09-09"), Dependents: []Dependent{child("2012-01-15")},
				W2s:         []W2{{Owner: Taxpayer, Employer: "Utility", Wages: Dollars(88000), FedWithheld: Dollars(7000), RetirementPlan: true}},
				Interest:    []Interest{{Payer: "Bank", Interest: Dollars(200)}},
				Adjustments: AdjustmentItems{IRA: []IRAContribution{{Owner: Taxpayer, Traditional: Dollars(3000)}}},
				Itemized:    ItemizedItems{RealEstateTax: Dollars(5000), Mortgages: []Mortgage{{Lender: "Bank", Interest: Dollars(9000)}}}},
			lines: map[string]map[string]int64{
				"f1040":   {"9": 88200, "10": 3000, "11a": 85200, "12e": 31500, "15": 53700, "16": 5970, "19": 2200, "22": 3770, "24": 3770, "34": 3230},
				"f1040s1": {"20": 3000, "26": 3000},
			},
			marginal: 0.12,
			absent:   []string{"f1040sa"},
		},
		{
			// 2025 dependent student. Wages 6,000, interest 400. Standard
			// deduction for dependents: earned income 6,000 is over $900, so
			// 6,000 + 450 = 6,450 (under 15,750). AGI 6,400; taxable income 0;
			// tax 0; withheld 300 refunded.
			name: "2025 dependent student",
			in: Input{Year: 2025, FilingStatus: "single", Taxpayer: person("2005-10-01"), TaxpayerCanBeClaimed: true,
				W2s:      []W2{{Owner: Taxpayer, Employer: "Campus", Wages: Dollars(6000), FedWithheld: Dollars(300)}},
				Interest: []Interest{{Payer: "Bank", Interest: Dollars(400)}}},
			lines: map[string]map[string]int64{
				"f1040": {"11a": 6400, "12e": 6450, "ws.stddep.2": 6450, "15": 0, "16": 0, "24": 0, "34": 300},
			},
		},
		{
			// 2026 single retiree, 67. Benefits 26,400; IRA distribution
			// 24,000; pension 15,000; interest 1,350. Social security
			// worksheet: line 3 = 40,350; line 5 = 13,200 + 40,350 = 53,550;
			// line 9 = 28,550; line 11 = 19,550; line 14 = smaller of 13,200
			// and 4,500 = 4,500; line 15 = 85% x 19,550 = 16,617.50, so 16,618;
			// line 16 = 21,118; line 17 = 22,440; taxable 21,118. AGI 61,468.
			// Standard deduction 16,100 + 2,050 = 18,150. Senior deduction:
			// income under $75,000, full 6,000 (line 44 to line 13a). Taxable
			// income 37,318; row 37,300-37,350, middle 37,325: 1,240 + 12% x
			// 24,925 = 4,231. Withheld 2,640 + 2,400 + 1,500 = 6,540 (line
			// 25b); refund 2,309. Marginal: $1,000 more adds 850 of taxable
			// benefits; taxable income 39,168 gives 4,453: +222, 22.2%.
			name: "2026 single retiree",
			in: Input{Year: 2026, FilingStatus: "single", Taxpayer: person("1959-03-10"),
				Interest: []Interest{{Payer: "Bank", Interest: Dollars(1350)}},
				Retirement: []Retirement{
					{Payer: "IRA custodian", Gross: Dollars(24000), Taxable: Dollars(24000), Codes: "7", IRA: true, FedWithheld: Dollars(2400)},
					{Payer: "Pension fund", Gross: Dollars(15000), Taxable: Dollars(15000), Codes: "7", FedWithheld: Dollars(1500)},
				},
				SocialSecurity: []SocialSecurity{{Net: Dollars(26400), FedWithheld: Dollars(2640)}}},
			lines: map[string]map[string]int64{
				"f1040":    {"2b": 1350, "4b": 24000, "5b": 15000, "6a": 26400, "6b": 21118, "ws.ssb.15": 16618, "9": 61468, "12e": 18150, "13a": 6000, "14": 24150, "15": 37318, "16": 4231, "24a": 4231, "24c": 4231, "25b": 6540, "33": 6540, "34": 2309},
				"f1040s1a": {"3": 61468, "41": 6000, "42a": 6000, "43": 6000, "44": 6000},
			},
			marginal: 0.222,
		},
		{
			// 2026 married couple, high wages and investments, itemizing.
			// Wages 290,000 + 160,000; interest 3,200 (Schedule B needed);
			// ordinary dividends 9,400 (qualified 8,100) with a 1,600 capital
			// gain distribution. Sales on Forms 1099-B with basis reported:
			// short-term 12,000 - 14,500 = -2,500 (line 1a), long-term 64,000 -
			// 31,000 = 33,000 (line 8a). Schedule D: line 7 = -2,500; line 15 =
			// 33,000 + 1,600 = 34,600; line 16 = 32,100 = line 7a. Line 9 =
			// 450,000 + 3,200 + 9,400 + 32,100 = 494,700 = AGI. Schedule A:
			// taxes 31,000 + 12,600 = 43,600 limited to 40,400 (income under
			// $505,000); mortgage 22,000; cash gifts 12,000 less the 0.5% floor
			// (2,473.50, so 2,474) = 9,526; total 71,926. Line 18: income
			// 494,700 is over $384,350 (Yes box) but not over 768,700, so no
			// cut. Taxable income 422,774. Qualified Dividends worksheet: line 4
			// = 8,100 + 32,100 = 40,200; line 5 = 382,574; line 17 = 40,200
			// (6,030 at 15%); line 22 = 0.24 x 382,574 - 14,804 = 77,013.76
			// (77,014); line 23 = 83,044; line 24 = 0.32 x 422,774 - 47,088 =
			// 88,199.68 (88,200); tax 83,044. Form 8959: Medicare wages 450,000
			// - 250,000 = 200,000 x 0.9% = 1,800 (box 6 is exactly 1.45% of
			// box 5, so nothing extra was withheld). Form 8960: 3,200 + 9,400 +
			// 32,100 = 44,700; the income tax share of line 5e, 40,400 x 31,000
			// / 43,600 = 28,724.77 (28,725), times 44,700 / 494,700 = 0.090 is
			// 2,585.25 (2,585); net investment income 42,115 (less than the
			// 244,700 over the threshold) x 3.8% = 1,600.37 (1,600). Total tax
			// 83,044 + 3,400 = 86,444; withheld 78,000; owed 8,444. Form 6251:
			// 422,774 + taxes 40,400 = 463,174 less the 140,200 exemption =
			// 322,974; Part III gives 74,287 + 6,030 = 80,317, below 83,044, so
			// no AMT. Marginal: taxable income 423,779 (floor 2,479) gives line
			// 5 383,579: 77,255 + 6,030 = 83,285: +241 (the 3.8% and 0.9%
			// taxes do not change).
			name: "2026 married couple investing",
			in: Input{Year: 2026, FilingStatus: "mfj", Taxpayer: person("1979-01-20"), Spouse: personP("1980-04-11"),
				W2s: []W2{
					{Owner: Taxpayer, Employer: "Tech Inc", Wages: Dollars(290000), FedWithheld: Dollars(52000), SSTax: Dollars(11439), MedicareWages: Dollars(290000), MedicareTax: Dollars(4205), RetirementPlan: true},
					{Owner: Spouse, Employer: "Law firm", Wages: Dollars(160000), FedWithheld: Dollars(26000), SSTax: Dollars(9920), MedicareWages: Dollars(160000), MedicareTax: Dollars(2320)},
				},
				Interest:  []Interest{{Payer: "Online bank", Interest: Dollars(3200)}},
				Dividends: []Dividends{{Payer: "Brokerage", Ordinary: Dollars(9400), Qualified: Dollars(8100), CapitalGain: Dollars(1600)}},
				Sales: []Sale{
					{Description: "200 sh ABC", Acquired: "02/03/2026", Sold: "09/15/2026", Proceeds: Dollars(12000), Basis: Dollars(14500), Form1099: "B", BasisReported: true},
					{Description: "300 sh XYZ", Acquired: "05/01/2019", Sold: "09/15/2026", Proceeds: Dollars(64000), Basis: Dollars(31000), LongTerm: true, Form1099: "B", BasisReported: true},
				},
				Itemized: ItemizedItems{StateLocalIncomeTax: Dollars(31000), RealEstateTax: Dollars(12600),
					Mortgages: []Mortgage{{Lender: "Bank", Interest: Dollars(22000), AverageBalance: Dollars(600000)}},
					Charity:   CharityItems{Cash50: Dollars(12000)}}},
			lines: map[string]map[string]int64{
				"f1040":   {"1z": 450000, "2b": 3200, "3a": 8100, "3b": 9400, "7a": 32100, "9": 494700, "11a": 494700, "12e": 71926, "15": 422774, "ws.qdcg.4": 40200, "ws.qdcg.5": 382574, "ws.qdcg.18": 6030, "ws.qdcg.22": 77014, "ws.qdcg.24": 88200, "16": 83044, "23": 3400, "24a": 86444, "25a": 78000, "33": 78000, "37": 8444},
				"f1040sd": {"1a.h": -2500, "7": -2500, "8a.h": 33000, "13": 1600, "15": 34600, "16": 32100},
				"f1040sa": {"5d": 43600, "5e": 40400, "8a": 22000, "10": 22000, "11": 12000, "ws.charity.floor": 2474, "13": 9526, "15": 9526, "18": 71926},
				"f1040sb": {"4": 3200, "6": 9400},
				"f1040s2": {"6": 1600, "17b": 1800, "21": 3400},
				"f8959":   {"1": 450000, "4": 450000, "5": 250000, "6": 200000, "7": 1800, "12": 1800, "19": 6525, "21": 6525, "22": 0, "24": 0},
				"f8960":   {"1": 3200, "2": 9400, "5a": 32100, "8": 44700, "9b": 2585, "12": 42115, "13": 494700, "14": 250000, "15": 244700, "16": 42115, "17": 1600},
			},
			marginal: 0.241,
			absent:   []string{"f6251"},
		},
		{
			// 2026 head of household with tips and overtime, one child of 7.
			// Wages 41,000 include tips of 8,000 (box 12 code TP) and overtime
			// premium of 2,500 (code TT). Schedule 1-A: tips line 5 = 8,000,
			// line 15 = 8,000; overtime line 17 = 2,500, line 27 = 2,500; total
			// line 44 = 10,500 (Form 1040 line 13a). Taxable income 41,000 -
			// 24,150 - 10,500 = 6,350; row 6,350-6,400, middle 6,375 x 10% =
			// 637.50, so 638. Child tax credit limited to 638; line 16a = 1,562;
			// line 20 = 15% x 38,500 = 5,775; additional child tax credit 1,562.
			// Withheld 1,900; refund 3,462 (lines 32a and 32c 1,562).
			name: "2026 head of household with tips and overtime",
			in: Input{Year: 2026, FilingStatus: "hoh", Taxpayer: person("1992-12-03"), Dependents: []Dependent{child("2019-06-30")},
				W2s: []W2{{Owner: Taxpayer, Employer: "Hotel", EIN: "12-3456789", Wages: Dollars(41000), FedWithheld: Dollars(1900), SSTax: Dollars(2542), MedicareTax: Cents(59450),
					QualifiedTips: Dollars(8000), QualifiedOvertime: Dollars(2500), Box12: []Box12{{Code: "TP", Amount: Dollars(8000)}, {Code: "TT", Amount: Dollars(2500)}}}}},
			lines: map[string]map[string]int64{
				"f1040":    {"11a": 41000, "12e": 24150, "13a": 10500, "14": 34650, "15": 6350, "16": 638, "19": 638, "22": 0, "24a": 0, "28": 1562, "32a": 1562, "32c": 1562, "33": 3462, "34": 3462},
				"f1040s1a": {"4a.iii": 8000, "4a.v": 8000, "5": 8000, "9": 8000, "15": 8000, "16a.iii": 2500, "17": 2500, "21": 2500, "27": 2500, "44": 10500},
				"f1040s8":  {"14": 638, "16a": 1562, "17": 1562, "20": 5775, "27": 1562},
			},
			marginal: 0.10,
		},
		{
			// 2026 married filing separately, lived apart all year. Wages
			// 126,000 with a workplace plan. Traditional IRA 7,500: living apart
			// uses the single range ($81,000-$91,000) and income is over it, so
			// nothing is deductible. Student loan interest: not allowed when
			// married filing separately. Schedule A: taxes 9,000 + 7,800 =
			// 16,800; the worksheet limit is 40,400 (income under $252,500),
			// halved to 20,200, so all 16,800 counts; mortgage 6,000; total
			// 22,800 (more than 16,100). Taxable income 103,200; Tax
			// Computation Worksheet: 0.22 x 103,200 - 5,288 = 17,416. Withheld
			// 19,000; refund 1,584. Marginal 22%.
			name: "2026 married filing separately apart",
			in: Input{Year: 2026, FilingStatus: "mfs", Taxpayer: person("1987-08-08"), LivedApartAllYear: true,
				W2s:         []W2{{Owner: Taxpayer, Employer: "Bank", Wages: Dollars(126000), FedWithheld: Dollars(19000), RetirementPlan: true}},
				Adjustments: AdjustmentItems{IRA: []IRAContribution{{Owner: Taxpayer, Traditional: Dollars(7500)}}, StudentLoanInterest: Dollars(2000)},
				Itemized: ItemizedItems{StateLocalIncomeTax: Dollars(9000), RealEstateTax: Dollars(7800),
					Mortgages: []Mortgage{{Lender: "Bank", Interest: Dollars(6000)}}}},
			lines: map[string]map[string]int64{
				"f1040":   {"9": 126000, "10": 0, "11a": 126000, "12e": 22800, "15": 103200, "16": 17416, "24a": 17416, "34": 1584},
				"f1040sa": {"5d": 16800, "ws.salt.9": 40400, "5e": 16800, "8a": 6000, "18": 22800},
			},
			marginal: 0.22,
			notes:    []string{"not deductible when married filing separately", "above the limit for a deductible IRA"},
			absent:   []string{"f1040s1"},
		},
		{
			// 2026 qualifying surviving spouse, 66, with a child of 15. Wages
			// 70,000; benefits 12,000. Social security worksheet (qss uses the
			// $25,000 base): line 5 = 6,000 + 70,000 = 76,000; line 9 = 51,000;
			// line 11 = 42,000; line 14 = 4,500; line 15 = 35,700; line 16 =
			// 40,200; line 17 = 10,200; taxable 10,200. AGI 80,200. Standard
			// deduction 32,200 + 1,650 = 33,850. Senior deduction: income over
			// $75,000 by 5,200; 6% = 312; 5,688. Taxable income 40,662; mfj
			// column, row 40,650-40,700, middle 40,675: 2,480 + 12% x 15,875 =
			// 4,385. Child tax credit 2,200; tax after credits 2,185. Withheld
			// 6,500; refund 4,315. Marginal: benefits stay capped; the senior
			// deduction falls 60; taxable income 41,722 gives 4,511: +126.
			name: "2026 qualifying surviving spouse with benefits",
			in: Input{Year: 2026, FilingStatus: "qss", Taxpayer: person("1960-02-02"), Dependents: []Dependent{child("2011-03-03")},
				W2s:            []W2{{Owner: Taxpayer, Employer: "County", Wages: Dollars(70000), FedWithheld: Dollars(6500)}},
				SocialSecurity: []SocialSecurity{{Net: Dollars(12000)}}},
			lines: map[string]map[string]int64{
				"f1040":    {"6b": 10200, "ws.ssb.8": 25000, "ws.ssb.16": 40200, "9": 80200, "12e": 33850, "13a": 5688, "15": 40662, "16": 4385, "19": 2200, "22": 2185, "34": 4315},
				"f1040s1a": {"39": 5200, "40": 312, "41": 5688, "44": 5688},
			},
			marginal: 0.126,
		},
		{
			// 2027 planning, married couple, two children (estimated 2027
			// amounts). Wages 120,000 (covered by a plan) + 65,000. The spouse's
			// 7,500 traditional IRA: the spouse is not covered but the taxpayer
			// is; the estimated 2027 range starts at $250,000, so all 7,500 is
			// deductible. AGI 177,500. Car loan interest 2,400 (income under
			// $200,000): full. Standard deduction 33,200 (estimate). Taxable
			// income 177,500 - 33,200 - 2,400 = 141,900; estimated 2027 brackets:
			// 11,974 + 22% x 37,850 = 20,301. Child tax credit 2 x 2,300
			// (estimate) = 4,600. Tax after credits 15,701. Withheld 19,500;
			// refund 3,799. Marginal 22%.
			name: "2027 married couple planning",
			in: Input{Year: 2027, FilingStatus: "mfj", Taxpayer: person("1985-04-04"), Spouse: personP("1987-09-09"),
				Dependents: []Dependent{child("2017-02-02"), child("2021-12-12")},
				W2s: []W2{
					{Owner: Taxpayer, Employer: "Factory", Wages: Dollars(120000), FedWithheld: Dollars(14000), RetirementPlan: true},
					{Owner: Spouse, Employer: "Clinic", Wages: Dollars(65000), FedWithheld: Dollars(5500)},
				},
				Adjustments: AdjustmentItems{IRA: []IRAContribution{{Owner: Spouse, Traditional: Dollars(7500)}}},
				Schedule1A:  Schedule1AItems{CarLoans: []CarLoan{{VIN: "5YJ3E1EA7KF000001", Interest: Dollars(2400), OriginalUse: true, USAssembly: true}}}},
			lines: map[string]map[string]int64{
				"f1040":    {"9": 185000, "10": 7500, "11a": 177500, "12e": 33200, "13a": 2400, "14": 35600, "15": 141900, "16": 20301, "19": 4600, "22": 15701, "24a": 15701, "25a": 19500, "34": 3799},
				"f1040s1":  {"20": 7500},
				"f1040s1a": {"29": 2400, "30": 2400, "36": 2400, "44": 2400},
				"f1040s8":  {"5": 4600, "14": 4600},
			},
			marginal: 0.22,
			notes:    []string{"planning year"},
		},
		{
			// 2027 single high earner. Wages 720,000. Schedule A: taxes 52,000 +
			// 14,000 = 66,000; limit 40,804 - 30% x (720,000 - 510,050) is
			// below the $10,000 floor, so 10,000; mortgage 24,000; cash gifts
			// 30,000 less the floor 0.5% x 720,000 = 3,600: 26,400; total
			// 60,400. Overall limit (estimated 37% start 661,375): income in the
			// bracket 58,625; smaller of 60,400 and 58,625 = 58,625; 2/37 of it
			// = 3,168.92 (3,169); line 18 = 57,231. Taxable income 662,769; tax
			// 199,237.75 + 37% x 1,394 = 199,753.53, so 199,754. Form 8959:
			// (720,000 - 200,000) x 0.9% = 4,680; total tax 204,434; withheld
			// 190,000; owed 14,434. Form 6251 (estimated 2027 amounts): 662,769
			// + taxes 10,000 - the 3,169 cut (section 68 does not apply for the
			// AMT) = 669,600; exemption 93,000 - 50% x 153,650 = 16,175; 28% of
			// 653,425 - 5,050 = 177,909, below the regular tax: no AMT.
			// Marginal: floor 3,605, cut 2/37 x 59,625 = 3,222.97 (3,223),
			// taxable income 663,828, tax 199,237.75 + 37% x 2,453 = 200,145.36
			// (200,145): +391, 39.1%.
			name: "2027 single high earner",
			in: Input{Year: 2027, FilingStatus: "single", Taxpayer: person("1975-07-07"),
				W2s: []W2{{Owner: Taxpayer, Employer: "Fund", Wages: Dollars(720000), FedWithheld: Dollars(190000), MedicareWages: Dollars(720000)}},
				Itemized: ItemizedItems{StateLocalIncomeTax: Dollars(52000), RealEstateTax: Dollars(14000),
					Mortgages: []Mortgage{{Lender: "Bank", Interest: Dollars(24000), AverageBalance: Dollars(700000)}},
					Charity:   CharityItems{Cash50: Dollars(30000)}}},
			lines: map[string]map[string]int64{
				"f1040":   {"11a": 720000, "12e": 57231, "15": 662769, "16": 199754, "23": 4680, "24a": 204434, "25a": 190000, "37": 14434},
				"f1040sa": {"5d": 66000, "5e": 10000, "8a": 24000, "13": 26400, "15": 26400, "ws.itemized.1": 60400, "ws.itemized.6": 58625, "ws.itemized.7": 58625, "ws.itemized.8": 3169, "18": 57231},
				"f1040s2": {"17b": 4680, "21": 4680},
				"f8959":   {"1": 720000, "6": 520000, "7": 4680, "12": 4680},
				// Form 8960 goes with every return over the threshold, here
				// with no investment income and no tax.
				"f8960": {"8": 0, "13": 720000, "15": 520000, "17": 0},
			},
			marginal: 0.391,
			notes:    []string{"cut by $3169"},
			absent:   []string{"f6251"},
		},
		{
			// 2027 head of household, child of 14. Wages 92,000; qualified
			// dividends 3,000; long-term gain 5,000 (line 8a). Line 9 = 100,000.
			// Student loan interest 2,500: estimated 2027 range $90,000-$105,000;
			// 10,000 / 15,000 = 0.667; 2,500 x 0.667 = 1,667.50 (1,668);
			// deduction 832. AGI 99,168. Standard deduction 24,950 (estimate);
			// taxable income 74,218. Qualified Dividends worksheet (estimated
			// 0% band to 68,350): line 5 = 66,218; line 9 = 2,132 at 0%; line
			// 17 = 5,868 (880 at 15%); line 22: row 66,200-66,250, middle
			// 66,225: 1,825 + 12% x 47,975 = 7,582; line 23 = 8,462; line 24:
			// row 74,200-74,250, middle 74,225: 7,993 + 22% x 4,575 = 8,999.50
			// (9,000); tax 8,462. Child tax credit 2,300; tax after credits
			// 6,162. Withheld 9,000; refund 2,838.
			name: "2027 head of household with investments",
			in: Input{Year: 2027, FilingStatus: "hoh", Taxpayer: person("1983-10-10"), Dependents: []Dependent{child("2013-05-05")},
				W2s:         []W2{{Owner: Taxpayer, Employer: "Agency", Wages: Dollars(92000), FedWithheld: Dollars(9000)}},
				Dividends:   []Dividends{{Payer: "Fund", Ordinary: Dollars(3000), Qualified: Dollars(3000)}},
				Sales:       []Sale{{Description: "Fund shares", Acquired: "01/01/2018", Sold: "03/03/2027", Proceeds: Dollars(15000), Basis: Dollars(10000), LongTerm: true, Form1099: "B", BasisReported: true}},
				Adjustments: AdjustmentItems{StudentLoanInterest: Dollars(2500)}},
			lines: map[string]map[string]int64{
				"f1040":   {"7a": 5000, "9": 100000, "ws.sli.7": 667, "ws.sli.8": 1668, "ws.sli.9": 832, "11a": 99168, "12e": 24950, "15": 74218, "ws.qdcg.9": 2132, "ws.qdcg.17": 5868, "ws.qdcg.18": 880, "ws.qdcg.22": 7582, "ws.qdcg.24": 9000, "16": 8462, "19": 2300, "22": 6162, "34": 2838},
				"f1040s1": {"21": 832},
				"f1040sd": {"8a.h": 5000, "15": 5000, "16": 5000},
			},
		},
		{
			// 2027 married filing separately. Wages 85,000; standard deduction
			// 16,600 (estimate); taxable income 68,400; estimated 2027 single
			// rates, row 68,400-68,450, middle 68,425: 5,987 + 22% x 16,400 =
			// 9,595. Withheld 9,000; owed 595.
			name: "2027 married filing separately",
			in: Input{Year: 2027, FilingStatus: "mfs", Taxpayer: person("1986-01-01"),
				W2s: []W2{{Owner: Taxpayer, Employer: "Retailer", Wages: Dollars(85000), FedWithheld: Dollars(9000)}}},
			lines: map[string]map[string]int64{
				"f1040": {"12e": 16600, "15": 68400, "16": 9595, "24a": 9595, "37": 595},
			},
		},
		{
			// 2027 qualifying surviving spouse with a child of 12. Wages
			// 140,000; standard deduction 33,200 (estimate); taxable income
			// 106,800; estimated mfj rates: 11,974 + 22% x 2,750 = 12,579. Child
			// tax credit 2,300 (estimate); tax after credits 10,279. Withheld
			// 11,000; refund 721.
			name: "2027 qualifying surviving spouse",
			in: Input{Year: 2027, FilingStatus: "qss", Taxpayer: person("1980-01-01"), Dependents: []Dependent{child("2015-01-01")},
				W2s: []W2{{Owner: Taxpayer, Employer: "Office", Wages: Dollars(140000), FedWithheld: Dollars(11000)}}},
			lines: map[string]map[string]int64{
				"f1040": {"12e": 33200, "15": 106800, "16": 12579, "19": 2300, "22": 10279, "34": 721},
			},
		},
	}
}

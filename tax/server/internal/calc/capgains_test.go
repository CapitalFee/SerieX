package calc

import (
	"fmt"
	"testing"
)

// Form 8949 pages and Schedule D totals: 3 short-term box A sales and 12
// long-term box D sales, all on Form 8949. Box D needs two pages (11 rows
// each), so there are two copies: copy 0 holds Part I (box A) and Part II
// (box D, 11 rows); copy 1 holds Part II with the twelfth sale.
func TestForm8949Pages(t *testing.T) {
	in := Input{Year: 2026, FilingStatus: "single", Taxpayer: person("1975-01-01"), W2s: []W2{w2(Taxpayer, 80000)},
		CapitalGains: CapitalGainItems{ReportAllOn8949: true}}
	// Short-term: gains of 100, 200 and a 300 loss: total -0? 100 + 200 - 300 = 0;
	// with a wash sale adjustment of +50 on the loss (code W): -250, total 50.
	in.Sales = append(in.Sales,
		Sale{Description: "10 sh A", Acquired: "01/10/2026", Sold: "03/01/2026", Proceeds: Dollars(1100), Basis: Dollars(1000), Form1099: "B", BasisReported: true},
		Sale{Description: "10 sh B", Acquired: "01/10/2026", Sold: "03/01/2026", Proceeds: Dollars(1200), Basis: Dollars(1000), Form1099: "B", BasisReported: true},
		Sale{Description: "10 sh C", Acquired: "01/10/2026", Sold: "03/01/2026", Proceeds: Dollars(700), Basis: Dollars(1000), Form1099: "B", BasisReported: true, AdjustmentCode: "W", Adjustment: Dollars(50)},
	)
	// Long-term: twelve sales each with a 1,000 gain (proceeds 3,000, basis 2,000).
	for i := 1; i <= 12; i++ {
		in.Sales = append(in.Sales, Sale{Description: fmt.Sprintf("%d sh L%d", i, i), Acquired: "01/10/2020", Sold: "06/01/2026",
			Proceeds: Dollars(3000), Basis: Dollars(2000), LongTerm: true, Form1099: "B", BasisReported: true})
	}
	res := mustCompute(t, in)
	pages := res.FormsOf("f8949")
	if len(pages) != 2 {
		t.Fatalf("%d copies of Form 8949, want 2", len(pages))
	}
	p0, p1 := pages[0], pages[1]
	if !p0.Checks["p1.box_A"] || !p0.Checks["p2.box_D"] || !p1.Checks["p2.box_D"] || p1.Checks["p1.box_A"] {
		t.Errorf("boxes: %v / %v", p0.Checks, p1.Checks)
	}
	// Part I totals: proceeds 3,000; basis 3,000; adjustments 50; gain 50.
	for k, v := range map[string]int64{"p1.2.d": 3000, "p1.2.e": 3000, "p1.2.g": 50, "p1.2.h": 50, "p1.row3.h": -250, "p1.row3.g": 50,
		"p2.2.d": 33000, "p2.2.e": 22000, "p2.2.h": 11000} {
		if p0.Lines[k] != v {
			t.Errorf("copy 0 %s = %d, want %d", k, p0.Lines[k], v)
		}
	}
	if p0.Text["p1.row3.f"] != "W" || p0.Text["p2.row11.a"] != "11 sh L11" || p1.Text["p2.row1.a"] != "12 sh L12" {
		t.Errorf("row texts: %v / %v", p0.Text["p1.row3.f"], p1.Text["p2.row1.a"])
	}
	if p1.Lines["p2.2.h"] != 1000 {
		t.Errorf("copy 1 total gain = %d", p1.Lines["p2.2.h"])
	}
	// Schedule D: line 1b = Part I totals; line 8b = both Part II pages.
	// Line 7 = 50; line 15 = 12,000; line 16 = 12,050 = Form 1040 line 7a.
	expect(t, res, "f1040sd", map[string]int64{"1b.d": 3000, "1b.e": 3000, "1b.g": 50, "1b.h": 50, "7": 50, "8b.d": 36000, "8b.e": 24000, "8b.h": 12000, "15": 12000, "16": 12050})
	expect(t, res, "f1040", map[string]int64{"7a": 12050})

	// Without ReportAllOn8949 the sales with basis reported and no adjustment
	// go on lines 1a and 8a; only the wash sale stays on Form 8949.
	in.CapitalGains.ReportAllOn8949 = false
	res = mustCompute(t, in)
	expect(t, res, "f1040sd", map[string]int64{"1a.d": 2300, "1a.e": 2000, "1a.h": 300, "1b.h": -250, "8a.h": 12000, "16": 12050})
	if n := len(res.FormsOf("f8949")); n != 1 {
		t.Errorf("%d copies of Form 8949, want 1", n)
	}
}

// A net capital loss is limited to $3,000 and the rest carries over, split
// by the Capital Loss Carryover Worksheet (2025 Instructions for Schedule D).
func TestCapitalLossCarryover(t *testing.T) {
	// 2026 single, wages 50,000; a short-term loss of 5,000 and a long-term
	// loss of 2,000. Line 16 = -7,000; line 21 = -3,000 = line 7a. AGI 47,000;
	// taxable income 30,900. Worksheet for next year: line 1 = 30,900; line 2
	// = 3,000; line 3 = 33,900; line 4 = 3,000; line 5 = 5,000; line 6 = 0;
	// line 8 = 5,000 - 3,000 = 2,000 short-term; line 9 = 2,000; line 10 = 0;
	// line 11 = 0; line 13 = 2,000 long-term.
	res := mustCompute(t, Input{Year: 2026, FilingStatus: "single", Taxpayer: person("1975-01-01"), W2s: []W2{w2(Taxpayer, 50000)},
		Sales: []Sale{
			{Description: "A", Acquired: "02/01/2026", Sold: "05/01/2026", Proceeds: Dollars(5000), Basis: Dollars(10000), Form1099: "B", BasisReported: true},
			{Description: "B", Acquired: "02/01/2020", Sold: "05/01/2026", Proceeds: Dollars(8000), Basis: Dollars(10000), LongTerm: true, Form1099: "B", BasisReported: true},
		}})
	expect(t, res, "f1040sd", map[string]int64{"7": -5000, "15": -2000, "16": -7000, "21": -3000, "ws.cloc.1": 30900, "ws.cloc.4": 3000, "ws.cloc.8": 2000, "ws.cloc.13": 2000})
	expect(t, res, "f1040", map[string]int64{"7a": -3000, "9": 47000, "11a": 47000, "15": 30900})
	// Married filing separately is limited to $1,500.
	res = mustCompute(t, Input{Year: 2026, FilingStatus: "mfs", Taxpayer: person("1975-01-01"), W2s: []W2{w2(Taxpayer, 50000)},
		CapitalGains: CapitalGainItems{ShortTermCarryover: Dollars(4000)}})
	expect(t, res, "f1040sd", map[string]int64{"6": -4000, "7": -4000, "21": -1500})
	expect(t, res, "f1040", map[string]int64{"7a": -1500})
}

// Collectibles (28%) and unrecaptured section 1250 (25%) gain through the
// whole return: Schedule D lines 18 and 19, then the Schedule D Tax Worksheet.
func TestRateGainWorksheetsFullReturn(t *testing.T) {
	// 2026 single, wages 300,000; a long-term collectible gain of 10,000, other
	// long-term gain of 20,000, and a capital gain distribution of 5,000 that
	// is all unrecaptured section 1250 gain (box 2b).
	// Schedule D: line 13 = 5,000; line 15 = 35,000; line 16 = 35,000.
	// 28% worksheet: line 1 = 10,000; line 7 = 10,000 = line 18.
	// 1250 worksheet: line 11 = 5,000; line 13 = 5,000; line 14 = 10,000
	// (collectibles exist); lines 15-16 = 0; line 17 = 0 (not a loss); line
	// 18 = 5,000 = line 19.
	// AGI 335,000; taxable income 318,900. Schedule D Tax Worksheet: line 13 =
	// 35,000 - 15,000 = 20,000; line 21 = 283,900; line 30 = 20,000 (3,000 at
	// 15%); line 39 = 5,000 (1,250 at 25%); line 42 = 318,900 - 308,900 =
	// 10,000 (2,800 at 28%); line 44 = 0.35 x 283,900 - 31,230.75 = 68,134.25
	// (68,134); line 45 = 75,184; line 46 = 0.35 x 318,900 - 31,230.75 =
	// 80,384.25 (80,384); line 47 = 75,184.
	res := mustCompute(t, Input{Year: 2026, FilingStatus: "single", Taxpayer: person("1975-01-01"), W2s: []W2{w2(Taxpayer, 300000)},
		Dividends: []Dividends{{Payer: "REIT", CapitalGain: Dollars(5000), Unrecaptured1250: Dollars(5000)}},
		Sales: []Sale{
			{Description: "Gold coins", Acquired: "03/01/2018", Sold: "04/01/2026", Proceeds: Dollars(25000), Basis: Dollars(15000), LongTerm: true, Collectible: true},
			{Description: "Stock", Acquired: "03/01/2018", Sold: "04/01/2026", Proceeds: Dollars(40000), Basis: Dollars(20000), LongTerm: true, Form1099: "B", BasisReported: true},
		}})
	expect(t, res, "f1040sd", map[string]int64{"13": 5000, "15": 35000, "16": 35000, "ws.r28.1": 10000, "ws.r28.7": 10000, "18": 10000,
		"ws.u1250.11": 5000, "ws.u1250.14": 10000, "ws.u1250.17": 0, "ws.u1250.18": 5000, "19": 5000,
		"ws.sdtw.13": 20000, "ws.sdtw.21": 283900, "ws.sdtw.31": 3000, "ws.sdtw.40": 1250, "ws.sdtw.42": 10000, "ws.sdtw.43": 2800, "ws.sdtw.44": 68134, "ws.sdtw.47": 75184})
	expect(t, res, "f1040", map[string]int64{"15": 318900, "16": 75184})
	if res.Summary.TaxMethod != MethodSDTW {
		t.Errorf("tax method %q", res.Summary.TaxMethod)
	}
	if f := res.Form("f1040sd"); !f.Checks["17.yes"] || !f.Checks["20.no"] {
		t.Errorf("Schedule D boxes: %v", f.Checks)
	}
}

// Capital gain distributions alone need no Schedule D (Exception 1); line 7a
// takes them with the box on line 7b.
func TestCapitalGainDistributionsOnly(t *testing.T) {
	res := mustCompute(t, Input{Year: 2026, FilingStatus: "hoh", Taxpayer: person("1980-01-01"), W2s: []W2{w2(Taxpayer, 69150)},
		Dividends: []Dividends{{Payer: "Fund", Ordinary: Dollars(3000), Qualified: Dollars(3000), CapitalGain: Dollars(2000)}}})
	if attached(res, "f1040sd") {
		t.Error("Schedule D attached")
	}
	if !res.Form("f1040").Checks["7b.sched_d_not_required"] {
		t.Error("7b box not checked")
	}
	// The rates research example C as a whole return: AGI 74,150, taxable
	// income 50,000, tax 5,049 from the Qualified Dividends worksheet.
	expect(t, res, "f1040", map[string]int64{"7a": 2000, "9": 74150, "15": 50000, "16": 5049, "ws.qdcg.9": 5000})
}

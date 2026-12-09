package findings

import (
	"fmt"
	"strings"
	"testing"

	"seriextax/internal/engine"
)

func TestD03BoxRules(t *testing.T) {
	hh := newFerrante(t)
	div := hh.addDocument("1099div", "1099-DIV Vanguard", "joint", `{"status":"paper","issuerName":"Vanguard","box1a":100000,"box1b":150000}`)
	est := hh.addDocument("1099div", "1099-DIV Fidelity", "joint", `{"status":"estimate","issuerName":"Fidelity","box1a":100000,"box1b":100000,"box2a":5000,"box2d":9000}`)
	ret := hh.addDocument("1099r", "1099-R Union Pension", "taxpayer", `{"status":"paper","issuerName":"Union Pension","box1":100000,"box2a":120000,"box7":["7"]}`)
	ssa := hh.addDocument("ssa1099", "SSA-1099 Maria", "spouse", `{"status":"paper","box3":2400000,"box4":0,"box5":2300000}`)
	sale := hh.addDocument("1099b", "1099-B Schwab", "joint", `{"status":"paper","issuerName":"Schwab","sales":[
	 {"description":"10 sh ACME","dateAcquired":"2026-05-01","dateSold":"2026-03-01","proceeds":100000,"costBasis":90000,"basisReported":true,"term":"short"}]}`)
	maria := hh.docID("W-2 Lakeview School District")
	hh.updateDocument(maria, strings.Replace(ferranteDocs[1].data, `"box4":408456`, `"box4":500000`, 1))
	harold := hh.docID("W-2 Brightline Logistics")
	hh.updateDocument(harold, strings.Replace(ferranteDocs[0].data, `"box3":16200000`, `"box3":19000000`, 1))
	res := hh.figure()

	const paper, amounts = "Please check the paper form.", "Please check the amounts."
	f := wantFinding(t, res, "D03:doc:"+itoa(div)+":box1b", Fix, "Box 1b (qualified dividends) can't be more than box 1a.", paper)
	if f.Buttons[0].Label != "Go to the box" || f.Target.DocumentID != div || f.Target.Field != "box1b" {
		t.Errorf("D03 %+v", f)
	}
	wantFinding(t, res, "D03:doc:"+itoa(est)+":box2d", Fix, "Box 2d (collectibles (28%) gain) can't be more than box 2a.", amounts)
	wantFinding(t, res, "D03:doc:"+itoa(ret)+":box2a", Fix, "Box 2a (taxable amount) can't be more than box 1.", paper)
	wantFinding(t, res, "D03:doc:"+itoa(ssa)+":box5", Fix, "Box 5 (net benefits) must be box 3 less box 4.", paper)
	wantFinding(t, res, "D03:doc:"+itoa(sale)+":sales.0.dateSold", Fix, "In row 1, box 1c (date sold) can't be before box 1b (date acquired).", paper)
	wantFinding(t, res, "D03:doc:"+itoa(maria)+":box4", Fix, "Box 4 (social security tax withheld) can't be more than 6.2% of box 3.", paper)
	wantFinding(t, res, "D03:doc:"+itoa(harold)+":box3", Fix, "Box 3 (social security wages) can't be more than $184,500, the 2026 limit.", amounts)
	if n := len(findingsOf(res, "D03")); n != 7 {
		t.Errorf("%d box rules broken, want 7: %+v", n, findingsOf(res, "D03"))
	}

	// the same rule inside a brokerage statement names the part's box
	hh2 := newFerrante(t)
	meridian := hh2.docID("Meridian Brokerage statement")
	hh2.updateDocument(meridian, strings.Replace(ferranteDocs[2].data, `"box1b":1120644`, `"box1b":1384763`, 1))
	f = wantFinding(t, hh2.figure(), "D03:doc:"+itoa(meridian)+":div.box1b", Fix, "Box 1b (qualified dividends) can't be more than box 1a.", paper)
	if f.Target.Field != "div.box1b" {
		t.Errorf("D03 composite target %+v", f.Target)
	}
	wantNone(t, newFerrante(t).figure(), "D03")
}

func TestD06TaxableNotDetermined(t *testing.T) {
	// Ferrante: TestFerranteFindings checks the words and the $1,760 at stake.
	// At 70½ or older a third question asks about a gift straight to charity.
	hh := newFerrante(t)
	hh.putSection(0, "people", strings.Replace(ferrantePeople, `"birthDate":"1966-07-20"`, `"birthDate":"1955-03-01"`, 1))
	meridian := hh.docID("Meridian Brokerage statement")
	f := findingByID(hh.figure(), "D06:doc:"+itoa(meridian))
	if f == nil || f.Buttons[0].Label != "Answer 3 questions" || f.Buttons[0].Target.Field != "r.afterTaxMoney" ||
		f.Next != "answer 3 questions about Maria's IRA payout" {
		t.Fatalf("D06 at 71: %+v", f)
	}
	// answered "no after-tax money": settled
	hh.updateDocument(meridian, strings.Replace(ferranteDocs[2].data, `"iraSepSimple":true`, `"iraSepSimple":true,"afterTaxMoney":"no"`, 1))
	wantNone(t, hh.figure(), "D06")
}

// D06 gives Home's "Next for this household" final-ux 3.3's words ("answer 2
// questions about Maria's IRA payout"; Home adds "(up to $1,760 at stake)").
// Which finding Home names depends on every group, so this checks the words.
func TestD06Next(t *testing.T) {
	hh := newFerrante(t)
	f := findingByID(hh.figure(), "D06:doc:"+itoa(hh.docID("Meridian Brokerage statement")))
	if f == nil || f.Next != "answer 2 questions about Maria's IRA payout" || f.AtStake != 1760 || f.Buttons[0].Label != "Answer 2 questions" {
		t.Fatalf("D06 next %+v", f)
	}
}

// After a rollover the question is about what is left: $3,000 of Maria's
// $8,000 went back into an IRA, so $5,000 counts, and the tax on it is at
// stake (22% bracket: $1,100). Rolled over in full, nothing counts and no
// answer is needed.
func TestD06AfterARollover(t *testing.T) {
	hh := newFerrante(t)
	meridian := hh.docID("Meridian Brokerage statement")
	hh.updateDocument(meridian, strings.Replace(ferranteDocs[2].data, `"iraSepSimple":true`, `"iraSepSimple":true,"rolledOver":300000`, 1))
	f := wantFinding(t, hh.figure(), "D06:doc:"+itoa(meridian), Check, "Is all of the $5,000 left of Maria's IRA payout taxable?",
		"We count all of it until you answer. Up to $1,100 at stake.")
	if f.AtStake != 1100 || f.Buttons[0].Label != "Answer 2 questions" || f.Target.Field != "r.afterTaxMoney" ||
		f.Next != "answer 2 questions about Maria's IRA payout" {
		t.Errorf("D06 after a rollover %+v", f)
	}
	hh.updateDocument(meridian, strings.Replace(ferranteDocs[2].data, `"iraSepSimple":true`, `"iraSepSimple":true,"rolledOver":800000`, 1))
	wantNone(t, hh.figure(), "D06")
}

// A pension whose taxable amount isn't determined is settled in box 2a. The
// amount at stake is what the refund moves by when none of it is taxable.
func TestD06Pension(t *testing.T) {
	hh := newFerrante(t)
	const pension = `{"status":"paper","issuerName":"Union Pension","box1":1200000,"box2a":%d,"taxableNotDetermined":%v,"box7":["7"]}`
	id := hh.addDocument("1099r", "1099-R Union Pension", "taxpayer", fmt.Sprintf(pension, 0, true))
	d06 := "D06:doc:" + itoa(id)
	res := hh.figure()
	f := findingByID(res, d06)
	if f == nil {
		t.Fatalf("no D06 for the pension: %+v", res.Findings)
	}
	wantFinding(t, res, d06, Check, "How much of Harold's $12,000 pension from Union Pension is taxable?",
		"We count all of it until you enter the taxable part in box 2a. If part of what went into the plan was already taxed, "+
			"Publication 575 shows how to work out the taxable part, or ask the payer. Up to "+Money(f.AtStake)+" at stake.")
	if len(f.Buttons) != 2 || f.Buttons[0].ID != ButtonOpen || f.Buttons[0].Label != "Go to the box" ||
		f.Buttons[0].Target.Field != "box2a" || f.Buttons[1].ID != ButtonMarkChecked || f.Target.DocumentID != id ||
		f.Next != "enter the taxable part of Harold's pension from Union Pension" {
		t.Errorf("D06 pension %+v", f)
	}
	// none of it taxable (box 2a empty, nothing left to determine): the
	// refund moves by exactly the amount at stake
	hh.updateDocument(id, fmt.Sprintf(pension, 0, false))
	free := hh.figure()
	back := func(r *engine.YearResult) int64 { return r.Totals.Payments - r.Totals.TotalTax }
	if moved := back(free) - back(res); moved != f.AtStake || moved < 2640 {
		t.Errorf("refund less owed %d -> %d, at stake %d", back(res), back(free), f.AtStake)
	}
	// the taxable part entered: settled, Maria's IRA question stays
	hh.updateDocument(id, fmt.Sprintf(pension, 1100000, true))
	res = hh.figure()
	if findingByID(res, d06) != nil || len(findingsOf(res, "D06")) != 1 {
		t.Errorf("after box 2a: %+v", findingsOf(res, "D06"))
	}
}

func TestD07NoCost(t *testing.T) {
	hh := newFerrante(t)
	id := hh.addDocument("1099b", "1099-B E-Trade", "joint", `{"status":"paper","issuerName":"E-Trade","sales":[
	 {"description":"ACME","dateAcquired":"2020-01-10","dateSold":"2026-03-01","proceeds":150000,"costBasis":0,"term":"long"},
	 {"description":"BETA","dateAcquired":"2019-02-10","dateSold":"2026-04-01","proceeds":171000,"costBasis":0,"term":"long"},
	 {"description":"GAMMA","dateAcquired":"2018-03-10","dateSold":"2026-05-01","proceeds":100000,"costBasis":0,"term":"long"}]}`)
	res := hh.figure()
	f := findingByID(res, "D07:doc:"+itoa(id))
	if f == nil {
		t.Fatalf("no D07: %+v", res.Findings)
	}
	if f.Title != "3 sales have no cost, so the full $4,210 counts as gain." || f.Why != "Up to "+Money(f.AtStake)+" at stake." || f.Kind != Check {
		t.Errorf("D07 %+v", f)
	}
	if f.Buttons[0].Label != "Add costs" || f.Target.Field != "sales" || f.Buttons[len(f.Buttons)-1].ID != ButtonMarkChecked {
		t.Errorf("D07 buttons %+v", f.Buttons)
	}
	// The amount at stake is what entering the costs really changes. Here it
	// is more than 15% of $4,210 ($631.50): this household has no $6,000
	// health savings account deduction (the design's Ferrantes do), so its
	// income is about $247,264 and the $4,210 crosses the $250,000 where the
	// 3.8% tax on investment income starts.
	hh.updateDocument(id, `{"status":"paper","issuerName":"E-Trade","sales":[
	 {"description":"ACME","dateAcquired":"2020-01-10","dateSold":"2026-03-01","proceeds":150000,"costBasis":150000,"term":"long"},
	 {"description":"BETA","dateAcquired":"2019-02-10","dateSold":"2026-04-01","proceeds":171000,"costBasis":171000,"term":"long"},
	 {"description":"GAMMA","dateAcquired":"2018-03-10","dateSold":"2026-05-01","proceeds":100000,"costBasis":100000,"term":"long"}]}`)
	after := hh.figure()
	wantNone(t, after, "D07")
	balance := func(r *engine.YearResult) int64 { return r.Totals.Payments - r.Totals.TotalTax }
	if got := balance(after) - balance(res); got != f.AtStake || got <= 632 {
		t.Errorf("entering the costs changes the money by %d; the finding said %d", got, f.AtStake)
	}
	if after.Totals.AGI > 250000 || after.Totals.AGI+4210 <= 250000 || res.Totals.AGI != after.Totals.AGI+4210 {
		t.Errorf("AGI %d with costs, %d without: the fixture no longer crosses the 3.8%% tax line, revisit this test", after.Totals.AGI, res.Totals.AGI)
	}
}

func TestD08StatementTotals(t *testing.T) {
	hh := newFerrante(t)
	meridian := hh.docID("Meridian Brokerage statement")
	hh.updateDocument(meridian, strings.Replace(ferranteDocs[2].data, `"proceeds":14839255,`, `"proceeds":14719255,`, 1))
	res := hh.figure()
	f := wantFinding(t, res, "D08:doc:"+itoa(meridian)+":b:proceeds", Check, "Your sales are $1,200.00 short of the statement total of $148,392.55.", "")
	if f.Buttons[0].Label != "Open the sales" || f.Target.Field != "b.sales" {
		t.Errorf("D08 %+v", f)
	}
	hh.updateDocument(meridian, strings.Replace(ferranteDocs[2].data, `"statementCostBasis":14338831`, `"statementCostBasis":14238831`, 1))
	wantFinding(t, hh.figure(), "D08:doc:"+itoa(meridian)+":b:cost", Check,
		"The costs of your sales are $1,000.00 over the statement total of $142,388.31.", "")
}

func TestD09UnusualW2(t *testing.T) {
	hh := newFerrante(t)
	maria := hh.docID("W-2 Lakeview School District")
	hh.updateDocument(maria, strings.Replace(strings.Replace(ferranteDocs[1].data, `"box2":750000`, `"box2":7000000`, 1), `"box5":6588000`, `"box5":6000000`, 1))
	res := hh.figure()
	f := wantFinding(t, res, "D09:doc:"+itoa(maria)+":box2", Check, "Box 2 (tax withheld) is more than box 1 (wages).", "That's unusual. Please check the W-2.")
	if len(f.Buttons) != 2 || f.Buttons[0].Target.Field != "box2" || f.Buttons[1].ID != ButtonItsRight || f.Buttons[1].Decide != Checked || f.Buttons[1].Note == "" {
		t.Errorf("D09 buttons %+v", f.Buttons)
	}
	wantFinding(t, res, "D09:doc:"+itoa(maria)+":box1", Check, "Box 1 (wages) is more than box 5 (Medicare wages).", "That's unusual. Please check the W-2.")
	wantNone(t, newFerrante(t).figure(), "D09")
}

func TestD10ExcessSocialSecurity(t *testing.T) {
	hh := newFerrante(t)
	// Brightline withheld $10,044; a second employer $3,596.40: $13,640.40
	// against the 2026 most of 6.2% of $184,500 = $11,439.00.
	hh.addDocument("w2", "W-2 Harbor Freight", "taxpayer", `{"status":"paper","issuerName":"Harbor Freight","issuerTin":"94-5555555",
	 "box1":5800645,"box2":500000,"box3":5800645,"box4":359640,"box5":5800645,"box6":84109}`)
	res := hh.figure()
	f := wantFinding(t, res, "D10:excessSocialSecurity", Note, "Too much Social Security tax was withheld by Harold's two employers.",
		"$2,201 is added to your payments (Schedule 3 line 11).")
	if f.Buttons[0].ID != ButtonExplain || f.Target.Line != "f1040s3:11" {
		t.Errorf("D10 %+v", f)
	}
	// two W-2s from one employer count against one most: no credit
	hh2 := newFerrante(t)
	hh2.addDocument("w2", "W-2 Brightline Logistics (2)", "taxpayer", `{"status":"paper","issuerName":"Brightline Logistics","issuerTin":"12-3456789",
	 "box1":5800645,"box2":500000,"box3":5800645,"box4":359640,"box5":5800645,"box6":84109}`)
	wantNone(t, hh2.figure(), "D10")
}

func TestD11StateRefund(t *testing.T) {
	hh := newFerrante(t)
	id := hh.addDocument("1099g", "1099-G Oregon", "joint", `{"status":"paper","issuerName":"Oregon Department of Revenue","box2":50000,"box3":2025}`)
	res := hh.figure()
	f := wantFinding(t, res, "D11:doc:"+itoa(id), Check, "Did you itemize on your 2025 return and deduct state income tax?", "Your state refund is taxable only then.")
	if f.AtStake != 110 || f.Buttons[0].ID != ButtonAnswer || f.Target.Topic != "lastYear" || f.Target.Field != "prior.itemized" ||
		f.Next != "answer a question about your state refund" {
		t.Errorf("D11 %+v (at stake: 22%% of $500 is $110)", f)
	}
	hh.putSection(2026, "prior", `{"itemized": false}`)
	wantNone(t, hh.figure(), "D11")
}

func TestD12EarlyPayout(t *testing.T) {
	hh := newSingleParent(t, singleParentPeople, singleParentProfile)
	id := hh.addDocument("1099r", "1099-R Fidelity IRA", "taxpayer", `{"status":"paper","issuerName":"Fidelity","box1":800000,"box2a":800000,"box7":["1"],"iraSepSimple":true}`)
	res := hh.figure()
	f := wantFinding(t, res, "D12:doc:"+itoa(id), Check, "Ana's payout is marked early (code 1).", "An extra 10% tax ($800) applies unless an exception fits.")
	if f.AtStake != 800 || f.Buttons[0].Label != "Choose an exception" || f.Buttons[0].Target.Field != "exceptionCode" ||
		f.Buttons[1].ID != ButtonNoException || f.Buttons[1].Decide != Checked || f.Buttons[1].Note != "No exception fits." {
		t.Errorf("D12 %+v", f)
	}
	// an exception for part of it
	hh.updateDocument(id, `{"status":"paper","issuerName":"Fidelity","box1":800000,"box2a":800000,"box7":["1"],"iraSepSimple":true,"exceptionCode":"02","exceptionAmount":300000}`)
	wantFinding(t, hh.figure(), "D12:doc:"+itoa(id), Check, "Ana's payout is marked early (code 1).",
		"An extra 10% tax ($500) applies to the part the exception doesn't cover.")
	// medical costs cover only what is over 7.5% of income: none here
	hh.updateDocument(id, `{"status":"paper","issuerName":"Fidelity","box1":800000,"box2a":800000,"box7":["1"],"iraSepSimple":true,"exceptionCode":"05"}`)
	wantFinding(t, hh.figure(), "D12:doc:"+itoa(id), Check, "Ana's payout is marked early (code 1).",
		"An extra 10% tax ($800) applies to the part the exception doesn't cover.")
	// an exception for all of it
	hh.updateDocument(id, `{"status":"paper","issuerName":"Fidelity","box1":800000,"box2a":800000,"box7":["1"],"iraSepSimple":true,"exceptionCode":"03"}`)
	wantNone(t, hh.figure(), "D12")
	// 59½ or older all year: exception 12 applies by itself (Harold turned
	// 59½ in 2023). Maria turned 59½ on Jan 20, 2026, so a payout of hers
	// marked early may have come before: the extra tax counts until she
	// chooses the exception.
	hm := newFerrante(t)
	meridian := hm.docID("Meridian Brokerage statement")
	early := strings.Replace(ferranteDocs[2].data, `"box7":["7"]`, `"box7":["1"]`, 1)
	hm.updateDocument(meridian, strings.Replace(early, `"person":"spouse"`, `"person":"taxpayer"`, 1))
	wantNone(t, hm.figure(), "D12")
	hm.updateDocument(meridian, early)
	f = findingByID(hm.figure(), "D12:doc:"+itoa(meridian))
	if f == nil || f.Title != "Maria's payout is marked early (code 1)." || f.Buttons[0].Target.Field != "r.exceptionCode" {
		t.Errorf("D12 for Maria: %+v", f)
	}
}

// When the second run can't be figured, D12 names the extra tax without an
// amount instead of "($0)".
func TestD12WordsWithoutASecondRun(t *testing.T) {
	for _, tc := range []struct {
		rate    string
		partial bool
		amount  int64
		figured bool
		want    string
	}{
		{"10%", false, 800, true, "An extra 10% tax ($800) applies unless an exception fits."},
		{"10%", false, 0, false, "An extra 10% tax applies unless an exception fits."},
		{"25%", true, 500, true, "An extra 25% tax ($500) applies to the part the exception doesn't cover."},
		{"10%", true, 0, false, "An extra 10% tax applies to the part the exception doesn't cover."},
	} {
		if got := earlyWords(tc.rate, tc.partial, tc.amount, tc.figured); got != tc.want {
			t.Errorf("earlyWords(%s, %v, %d, %v) = %q, want %q", tc.rate, tc.partial, tc.amount, tc.figured, got, tc.want)
		}
	}
}

func TestD14RateGains(t *testing.T) {
	hh := newFerrante(t)
	hh.addDocument("1099div", "1099-DIV Gold Fund", "joint", `{"status":"paper","issuerName":"Gold Fund","box1a":100000,"box1b":50000,"box2a":300000,"box2d":100000}`)
	f := wantFinding(t, hh.figure(), "D14:sdtw", Note, "Some gains are taxed at up to 25% or 28%, so the Schedule D Tax Worksheet is used.", "")
	if f.Buttons[0].ID != ButtonExplain || f.Target.Line != "f1040:16" {
		t.Errorf("D14 %+v", f)
	}
	wantNone(t, newFerrante(t).figure(), "D14")
}

func TestD15ItemGifts(t *testing.T) {
	hh := newFerrante(t)
	hh.putSection(2026, "profile", strings.Replace(ferranteProfile, `"deduction": "auto"`, `"deduction": "itemize"`, 1))
	hh.putSection(2026, "charity", strings.Replace(ferranteCharity, `"amount":35000`, `"amount":65000`, 1))
	f := wantFinding(t, hh.figure(), "D15:noncash", Note, "Your gifts of items total $650.", "Form 8283 is added: describe each item.")
	if f.Buttons[0].Label != "Describe them" || f.Target.Topic != "charity" {
		t.Errorf("D15 %+v", f)
	}
	// with the standard deduction, item gifts count for nothing: no form
	hh.putSection(2026, "profile", ferranteProfile)
	wantNone(t, hh.figure(), "D15")
}

func TestD16Line32b(t *testing.T) {
	hh := newSingleParent(t, singleParentPeople, singleParentProfile)
	hh.updateDocument(hh.docID("W-2 Rose City Clinic"), `{"status":"paper","issuerName":"Rose City Clinic","issuerTin":"91-1111111","box1":2000000,"box2":50000,
	 "box3":2000000,"box4":124000,"box5":2000000,"box6":29000}`)
	f := wantFinding(t, hh.figure(), "D16:line32b", Note, "Line 32b rests on a proposed IRS rule that isn't final.", "SerieX leaves it empty until it is.")
	if f.Target.Kind != TargetHelp || f.Target.Topic != HelpLine32b {
		t.Errorf("D16 %+v", f)
	}
	wantNone(t, newSingleParent(t, singleParentPeople, singleParentProfile).figure(), "D16")
}

func TestD17CarLoan(t *testing.T) {
	hh := newFerrante(t)
	id := hh.addDocument("1098vli", "1098-VLI Ally", "joint", `{"status":"paper","issuerName":"Ally","box1":150000,"box3a":"2026-02-01","box6":true,"box7":true,"personalUse":true}`)
	hh.putSection(2026, "adjustments", `{"educator": [{"person":"spouse","amount":35000}],
	 "carLoans":[{"id":"car1","lender":"Capital Auto","loanDate":"2026-03-01","interest":90000}]}`)
	res := hh.figure()
	f := wantFinding(t, res, "D17:doc:"+itoa(id), Fix, "Add the vehicle identification number of the car.", "Its loan interest isn't deducted until then.")
	if f.Buttons[0].Label != "Add it" || f.Target.Field != "box2d" {
		t.Errorf("D17 %+v", f)
	}
	f = wantFinding(t, res, "D17:carLoan:car1", Fix, "Add the vehicle identification number and answer the 2 questions about the car.",
		"Its loan interest isn't deducted until then.")
	if f.Buttons[0].Label != "Add them" || f.Target.Kind != TargetTopic || f.Target.Topic != "carLoan" || f.Target.Field != "adjustments.carLoans.0.vin" {
		t.Errorf("D17 row %+v", f)
	}
	hh.putSection(2026, "adjustments", `{"educator": [{"person":"spouse","amount":35000}],
	 "carLoans":[{"id":"car1","vin":"1HGCM82633A004352","lender":"Capital Auto","loanDate":"2026-03-01","interest":90000,"originalUse":true}]}`)
	f = wantFinding(t, hh.figure(), "D17:carLoan:car1", Fix, "Answer the question about the car.", "Its loan interest isn't deducted until then.")
	if f.Buttons[0].Label != "Answer" || f.Target.Field != "adjustments.carLoans.0.originalUse" {
		t.Errorf("D17 row %+v", f)
	}
}

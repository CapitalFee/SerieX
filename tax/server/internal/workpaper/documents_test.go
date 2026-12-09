package workpaper

import (
	"strings"
	"testing"

	"seriextax/internal/model"
)

// single2026 is a single filer with the documents given.
func single2026(docs ...rawDoc) household {
	return household{
		year: 2026, people: `{"taxpayer":{"firstName":"Lena","middleInitial":"","lastName":"Park","suffix":"","birthDate":"1954-02-10","deathDate":"","idKind":"ssn","blind":false,"disabled":false},"spouse":null,"dependents":[]}`,
		sections: map[string]string{model.SectionProfile: `{"married":false,"filingStatus":"single",
			"address":{"street":"5 Oak Ave","apt":"","city":"Eugene","state":"OR","zip":"97401","country":"","province":"","postalCode":""},
			"you":{"occupation":"Retired","student":false,"usStatus":true,"presidentialFund":false,"canBeClaimed":false},
			"digitalAssets":false,"deduction":"auto"}`},
		docs: docs,
	}
}

// TestSalesAndChecks: wash sales and market discount become Form 8949
// adjustments, sales without a cost and statement totals that don't match are
// reported (D07, D08), a sale the broker marks ordinary is other income, and a
// Form 1099-DA answers the digital asset question.
func TestSalesAndChecks(t *testing.T) {
	h := single2026(
		rawDoc{id: 1, kind: model.Kind1099B, label: "1099-B Summit", owner: "taxpayer", body: `{"status":"paper","issuerName":"Summit Brokerage","issuerTin":"94-4444444",
			"sales":[
				{"form8949Box":"A","description":"100 sh XYZ","dateAcquired":"2026-01-05","dateSold":"2026-03-01","proceeds":500000,"costBasis":700000,
					"washSaleLossDisallowed":150000,"term":"short","basisReported":true,"proceedsReported":"gross"},
				{"form8949Box":"E","description":"Old bond","dateAcquired":"2010-01-05","dateSold":"2026-04-01","proceeds":1000000,"costBasis":980000,
					"accruedMarketDiscount":20000,"term":"long","basisReported":false,"noncovered":true,"proceedsReported":"gross"},
				{"form8949Box":"B","description":"Gift shares","dateAcquired":"various","dateSold":"2026-05-01","proceeds":421000,"costBasis":0,
					"term":"short","basisReported":false,"proceedsReported":"gross"},
				{"form8949Box":"","description":"Contingent note","dateAcquired":"2019-01-01","dateSold":"2026-06-01","proceeds":300000,"costBasis":250000,
					"term":"ordinary","basisReported":true,"proceedsReported":"gross"}],
			"statementProceeds":2341000,"statementCostBasis":1930000}`},
		rawDoc{id: 2, kind: model.Kind1099DA, label: "1099-DA Coin", owner: "taxpayer", body: `{"status":"paper","issuerName":"Coin Exchange","issuerTin":"45-6789012",
			"sales":[{"form8949Box":"J","assetCode":"","assetName":"Bitcoin","units":"0.0153","dateAcquired":"2023-06-01","dateSold":"2026-08-14",
				"proceeds":152300,"costBasis":41000,"basisReported":true,"proceedsReported":"gross","term":"long","cashOnly":true}],
			"statementProceeds":152300,"statementCostBasis":41000}`},
	)
	wp, res := figure(t, h.yearData(t))
	sales := wp.Input.Sales
	if len(sales) != 4 {
		t.Fatalf("sales: %s", dump(sales))
	}
	if s := sales[0]; s.AdjustmentCode != "W" || s.Adjustment.Cents != 150000 || s.Box != "A" || s.Acquired != "01/05/2026" {
		t.Errorf("wash sale: %+v", s)
	}
	if s := sales[1]; s.AdjustmentCode != "D" || s.Adjustment.Cents != -20000 || !s.LongTerm || s.BasisReported {
		t.Errorf("market discount sale: %+v", s)
	}
	// The market discount is interest.
	if len(wp.Input.Interest) != 1 || wp.Input.Interest[0].Interest.Cents != 20000 {
		t.Errorf("market discount as interest: %s", dump(wp.Input.Interest))
	}
	if s := sales[2]; s.Basis.Cents != 0 || s.Acquired != "VARIOUS" {
		t.Errorf("sale without a cost: %+v", s)
	}
	if s := sales[3]; s.Form1099 != "DA" || s.Box != "J" || s.Description != "0.0153 Bitcoin" {
		t.Errorf("digital asset sale: %+v", s)
	}
	// The ordinary sale is other income on Schedule 1.
	found := false
	for _, l := range wp.Input.Income.Line8 {
		if l.Line == "8z" && l.Amount.Cents == 50000 && strings.Contains(l.Type, "Contingent note") {
			found = true
		}
	}
	if !found {
		t.Errorf("ordinary sale: %s", dump(wp.Input.Income.Line8))
	}
	if is := hasIssue(wp, "D07"); is == nil || is.Message != "1 sale has no cost, so the full $4,210 counts as gain." {
		t.Errorf("D07: %s", dump(wp.Issues))
	}
	// The four rows add to 22,210 of proceeds against 23,410 typed from the
	// statement: $1,200 short. The costs (19,300) match.
	if is := hasIssue(wp, "D08"); is == nil || !strings.Contains(is.Message, "Your sales are $1,200.00 short of the statement total of $23,410.00.") {
		t.Errorf("D08: %s", dump(wp.Issues))
	}
	if wp.Answers.DigitalAssets == nil || !*wp.Answers.DigitalAssets || !wp.Answers.DigitalAssetsAuto || hasIssue(wp, "Q01") != nil {
		t.Errorf("digital asset question: %+v", wp.Answers)
	}
	// The rows reach Form 8949 and Schedule D.
	if _, ok := line(res, "f8949", "p1.row1.g"); !ok {
		t.Errorf("Form 8949 row with the wash sale adjustment is missing")
	}
	boxes := wp.Resolve(res)
	if bx := findBox(boxes, 1, "sales.0.washSaleLossDisallowed"); bx == nil || !bx.Used || bx.Path != "→ 7a through Schedule D" {
		t.Errorf("wash sale box: %+v", bx)
	}
	if bx := findBox(boxes, 2, "sales.0.costBasis"); bx == nil || !bx.Used || bx.Form != "f1040sd" {
		t.Errorf("digital asset cost: %+v", bx)
	}
}

// TestNotCoveredAndAnswers: forms and boxes this version doesn't cover are
// reported (D13); car loan interest waits for the vehicle number (D17); an
// unanswered 1099-NEC counts as business income (W03) and waits on Schedule C
// (W06); an HSA payout asks whether it paid medical costs (W05); a gift from
// an IRA counts from age 70½; an early payout with an exception.
func TestNotCoveredAndAnswers(t *testing.T) {
	h := single2026(
		rawDoc{id: 1, kind: model.KindNotCovered, label: "1099-S Valley Title", owner: "taxpayer", body: `{"status":"paper","form":"1099s","formName":"","issuerName":"Valley Title Company"}`},
		rawDoc{id: 2, kind: model.Kind1099MISC, label: "1099-MISC Pine Street", owner: "taxpayer", body: `{"status":"paper","issuerName":"Pine Street LLC","box1":1200000,"box3":50000,"box4":10000}`},
		rawDoc{id: 3, kind: model.Kind1098VLI, label: "1098-VLI Harbor Auto", owner: "taxpayer", body: `{"status":"paper","issuerName":"Harbor Auto Finance","box1":312000,"box2d":"","box6":true,"box7":true}`},
		rawDoc{id: 4, kind: model.Kind1099NEC, label: "1099-NEC Rideshare", owner: "taxpayer", body: `{"status":"paper","issuerName":"Rideshare Co","box1":3000000,"box4":30000}`},
		rawDoc{id: 5, kind: model.Kind1099SA, label: "1099-SA HSA Bank", owner: "taxpayer", body: `{"status":"paper","issuerName":"HSA Bank","box1":120000,"box3":"1","accountType":"hsa"}`},
		rawDoc{id: 6, kind: model.Kind1099R, label: "1099-R Pinecone IRA", owner: "taxpayer", body: `{"status":"paper","issuerName":"Pinecone Funds","box1":2000000,"box2a":2000000,
			"taxableNotDetermined":false,"box4":200000,"box7":["7"],"iraSepSimple":true,"qcd":500000,"afterTaxMoney":"no"}`},
		rawDoc{id: 7, kind: model.Kind1099R, label: "1099-R Old 401k", owner: "taxpayer", body: `{"status":"paper","issuerName":"Old Plan","box1":1000000,"box2a":1000000,
			"box7":["1"],"iraSepSimple":false,"exceptionCode":"01","exceptionAmount":0}`},
		rawDoc{id: 8, kind: model.Kind1099K, label: "1099-K Market", owner: "taxpayer", body: `{"status":"paper","issuerName":"Online Market","box1a":80000,"reportAs":"personal"}`},
	)
	wp, res := figure(t, h.yearData(t))
	d13 := 0
	for _, is := range wp.Issues {
		if is.Code == "D13" {
			d13++
		}
	}
	if d13 != 2 { // the 1099-S and the rent on the 1099-MISC
		t.Errorf("D13 issues: %d: %s", d13, dump(wp.Issues))
	}
	if is := hasIssue(wp, "D17"); is == nil || is.DocumentID != 3 {
		t.Errorf("D17: %s", dump(wp.Issues))
	}
	if len(wp.Input.Schedule1A.CarLoans) != 0 {
		t.Errorf("car loan interest without a vehicle number counted: %+v", wp.Input.Schedule1A.CarLoans)
	}
	var q []string
	for _, x := range wp.Status.Questions {
		q = append(q, x.Code)
	}
	if strings.Join(q, ",") != "W03,W05" {
		t.Errorf("questions %v: %s", q, dump(wp.Status.Questions))
	}
	if len(wp.Facts.Businesses) != 1 || len(wp.Facts.Businesses[0].Income) != 1 || wp.Facts.Businesses[0].Income[0].Gross.Cents != 3000000 {
		t.Errorf("business facts: %s", dump(wp.Facts.Businesses))
	}
	// The unanswered 1099-NEC counts as business income: Schedule C, with
	// self-employment tax.
	if bs := wp.Input.SelfEmployment.Businesses; len(bs) != 1 || bs[0].Name != "Work for Rideshare Co" || len(bs[0].Receipts) != 1 || bs[0].Receipts[0].Form != "1099-NEC" {
		t.Errorf("Schedule C input: %s", dump(wp.Input.SelfEmployment.Businesses))
	}
	wantLine(t, res, "f1040sc", "1", 30000)
	if v, _ := line(res, "f1040sse", "12"); v == 0 {
		t.Errorf("no self-employment tax")
	}
	if !srcOn(res, "f1040sc", "1", "doc:4:box1") {
		t.Errorf("Schedule C line 1 doesn't trace to the 1099-NEC")
	}
	// Withholding on the 1099-NEC (300) and 1099-MISC (100) goes on line 25b
	// with the IRA payout's (2,000).
	wantLine(t, res, "f1040", "25b", 2400)
	// Lena is 72: the IRA gift to charity counts.
	if r := wp.Input.Retirement[0]; r.QCD.Cents != 500000 {
		t.Errorf("QCD: %+v", r)
	}
	wantLine(t, res, "f1040", "4b", 15000) // 20,000 less the 5,000 gift
	// The early payout's exception (code 01) covers all of it.
	if r := wp.Input.Retirement[1]; !r.EarlyException {
		t.Errorf("early payout exception: %+v", r)
	}
	if len(wp.Facts.EarlyDistributions) != 1 || wp.Facts.EarlyDistributions[0].ExceptionCode != "01" {
		t.Errorf("early distribution facts: %s", dump(wp.Facts.EarlyDistributions))
	}
	// Personal items sold through an online market: the space at the top of Schedule 1.
	if wp.Input.Income.Form1099KNote.Cents != 80000 {
		t.Errorf("1099-K personal: %+v", wp.Input.Income.Form1099KNote)
	}
	// The 1099-MISC other income is Schedule 1 line 8z.
	wantLine(t, res, "f1040s1", "8z", 500)
	if len(wp.Facts.HSA) != 1 || len(wp.Facts.HSA[0].Distributions) != 1 || wp.Facts.HSA[0].Distributions[0].AllMedical != nil {
		t.Errorf("HSA payout facts: %s", dump(wp.Facts.HSA))
	}
}

// TestEstimatesExpectedAndPlanned: an estimate is listed, an expected document
// counts nothing, a document not coming counts nothing and isn't listed, and
// a planned estimated payment counts as an estimate.
func TestEstimatesExpectedAndPlanned(t *testing.T) {
	h := single2026(
		rawDoc{id: 1, kind: model.Kind1099INT, label: "Rough interest", owner: "taxpayer", body: `{"status":"estimate","estimate":{"method":"rough","asOf":"2026-11-01","raisePercent":0},"issuerName":"Rough interest","box1":295000}`},
		rawDoc{id: 2, kind: model.Kind1099DIV, label: "1099-DIV Vanguard", owner: "taxpayer", body: `{"status":"expected","issuerName":"Vanguard"}`},
		rawDoc{id: 3, kind: model.Kind1099INT, label: "1099-INT Old Bank", owner: "taxpayer", body: `{"status":"notComing","issuerName":"Old Bank"}`},
	)
	h.sections[model.SectionEstimates] = `{"payments":[{"date":"2026-04-15","amount":200000,"status":"paid","paidBy":"taxpayer"},
		{"date":"2027-01-15","amount":200000,"status":"planned","paidBy":"taxpayer"}],"appliedFromPriorYear":30000}`
	wp, res := figure(t, h.yearData(t))
	wantLine(t, res, "f1040", "2b", 2950)
	wantLine(t, res, "f1040", "26", 4300)
	if len(wp.Status.Estimates) != 2 || wp.Status.Estimates[0].Title != "The 1099-INT from Rough interest is an estimate" || wp.Status.Estimates[0].Assumption != "from rough numbers" {
		t.Errorf("estimates: %s", dump(wp.Status.Estimates))
	}
	if !strings.Contains(wp.Status.Estimates[1].Title, "planned, not paid yet") {
		t.Errorf("planned payment: %s", dump(wp.Status.Estimates[1]))
	}
	if len(wp.Status.Expected) != 1 || wp.Status.Expected[0].DocumentID != 2 || wp.Status.Expected[0].Title != "Waiting for the 1099-DIV from Vanguard." {
		t.Errorf("expected: %s", dump(wp.Status.Expected))
	}
	if len(wp.Input.Dividends) != 0 {
		t.Errorf("an expected document counted")
	}
	if len(wp.Facts.EstimatedPayments) != 2 || wp.Facts.EstimatedPayments[1].Status != "planned" {
		t.Errorf("payments: %s", dump(wp.Facts.EstimatedPayments))
	}
	if s := wp.Sources["sum:payments.estimated"]; len(s.Parts) != 3 || s.Cents != 430000 {
		t.Errorf("payments sum: %+v", s)
	}
}

// TestWhatIf: a plan's what-if facts change this run only and are marked.
func TestWhatIf(t *testing.T) {
	d := ferrante().yearData(t)
	d.WhatIf = []WhatIf{
		{Kind: WhatWages, Person: "taxpayer", Amount: 1000000, Label: "December bonus"},
		{Kind: WhatGift, Amount: 30000},
		{Kind: WhatLongTermGain, Amount: -500000, Label: "Sell the fund at a loss"},
	}
	wp, res := figure(t, d)
	wantLine(t, res, "f1040", "1a", 224880)
	if !srcOn(res, "f1040", "1a", "whatif:0") {
		t.Errorf("the bonus isn't traced")
	}
	if s := wp.Sources["whatif:0"]; !s.WhatIf || s.Label != "December bonus" || s.Family != FamilyWages {
		t.Errorf("what-if source: %+v", s)
	}
	if wp.Input.Itemized.Charity.Cash50.Cents != 200000 {
		t.Errorf("gift: %+v", wp.Input.Itemized.Charity.Cash50)
	}
	last := wp.Input.Sales[len(wp.Input.Sales)-1]
	if last.Basis.Cents != 500000 || !last.LongTerm || last.Box != "F" {
		t.Errorf("what-if loss: %+v", last)
	}
	if _, err := Build(YearData{Year: 2026, WhatIf: []WhatIf{{Kind: "lottery", Amount: 1}}}); err == nil {
		t.Errorf("an unknown what-if kind was accepted")
	}
	if _, err := Build(YearData{Year: 2026, WhatIf: []WhatIf{{Kind: WhatWages, Amount: -1}}}); err == nil {
		t.Errorf("a negative raise was accepted")
	}
}

// TestPayStubEstimate is dialog D3's example: Harold's pay stub of Oct 23,
// 2026, paid every two weeks, projects to box 1 ≈ 152,000, box 2 ≈ 24,300,
// box 3 ≈ 162,000 and code D ≈ 10,000.
func TestPayStubEstimate(t *testing.T) {
	stub := model.PayStub{PayDate: "2026-10-23", Frequency: model.FreqBiweekly, YTDGross: 13707692, YTDFederalTax: 2056154,
		YTDRetirement: 846154, TakeHome: 400400}
	base := &model.FormW2{IssuerName: "Brightline Logistics", IssuerTIN: "12-3456789", RetirementPlan: true,
		Codes: []model.W2Code{{Code: "DD", Amount: 1824000}}}
	est, err := EstimateFromPayStub(2026, stub, "401k", "mfj", "2026-11-01", base)
	if err != nil {
		t.Fatal(err)
	}
	w := est.W2
	if w.Status != model.StatusEstimate || w.Estimate == nil || w.Estimate.Method != "payStub" || w.PayStub == nil || w.IssuerName != "Brightline Logistics" {
		t.Fatalf("estimate: %+v", w)
	}
	near := func(name string, got model.Cents, want int64) {
		if abs64(int64(got)-want) > 100 {
			t.Errorf("%s = %d, want about %d", name, got, want)
		}
	}
	near("box 1", w.Wages, 15200000)
	near("box 2", w.FederalWithheld, 2430000)
	near("box 3", w.SocialSecurityWages, 16200000)
	codes := map[string]model.Cents{}
	for _, c := range w.Codes {
		codes[c.Code] = c.Amount
	}
	near("code D", codes["D"], 1000000)
	if codes["DD"] != 1824000 {
		t.Errorf("code DD of the earlier W-2 should stay: %v", codes)
	}
	if est.Projection.PaychecksSoFar != 22 || est.Projection.PaychecksLeft != 4 {
		t.Errorf("paychecks %d so far, %d left", est.Projection.PaychecksSoFar, est.Projection.PaychecksLeft)
	}
	if !strings.HasPrefix(est.Words, "Projected W-2: box 1 ≈ 152,000 · box 2 ≈ 24,300 · box 3 ≈ 162,000 · code D ≈ 10,000") {
		t.Errorf("words: %q", est.Words)
	}
	// The estimate is a body the app can save.
	if err := (model.Validator{}).Document(2026, model.KindW2, mustJSON(t, w)); err != nil {
		t.Errorf("the estimated W-2 isn't valid: %v", err)
	}
	if _, err := EstimateFromPayStub(2025, stub, "401k", "mfj", "", nil); err == nil {
		t.Errorf("a 2026 pay stub estimated a 2025 W-2")
	}
	// A W-2 saved with only its pay stub is estimated from it.
	h := single2026(rawDoc{id: 1, kind: model.KindW2, label: "W-2 New job", owner: "taxpayer", body: `{"status":"estimate",
		"estimate":{"method":"payStub","asOf":"2026-10-23","raisePercent":0},"issuerName":"New Job Inc","retirementPlan":true,
		"payStub":{"payDate":"2026-10-23","frequency":"biweekly","ytdGross":13707692,"ytdFederalTax":2056154,"ytdRetirement":846154,"takeHome":400400}}`})
	wp, res := figure(t, h.yearData(t))
	if v, _ := line(res, "f1040", "1a"); abs64(v-152000) > 1 {
		t.Errorf("line 1a from the pay stub: %d", v)
	}
	if s := wp.Sources["doc:1:payStub.box1"]; s.Kind != "paystub" || !s.Estimate {
		t.Errorf("pay stub source: %+v", s)
	}
}

// TestRoughNumbersInDetails: the rough numbers dialog (D2) saves four of its
// amounts as Details rows, not documents; each is an estimate (D01) until it
// is replaced, also after the rough documents are replaced by real papers.
func TestRoughNumbersInDetails(t *testing.T) {
	roughW2 := `{"status":"estimate","estimate":{"method":"rough","asOf":"2026-11-01","raisePercent":0},"issuerName":"","box1":6000000,"box2":600000,
		"box3":6000000,"box4":372000,"box5":6000000,"box6":87000}`
	h := single2026(rawDoc{id: 1, kind: model.KindW2, label: "Rough wages · Lena", owner: "taxpayer", body: roughW2})
	h.sections[model.SectionBusiness] = `{"businesses":[{"id":"rough","owner":"taxpayer","name":"Rough business profit","grossReceipts":1000000,"otherExpenses":[],"vehicles":[]}]}`
	h.sections[model.SectionCharity] = `{"gifts":[{"id":"rough","organization":"Rough cash gifts","date":"2026-12-31","kind":"cash","amount":100000,"paidBy":"joint"}]}`
	h.sections[model.SectionEstimates] = `{"payments":[{"date":"2026-04-15","amount":50000,"status":"paid","paidBy":"taxpayer"},
		{"date":"2026-12-31","amount":300000,"status":"paid","paidBy":"joint"}],"appliedFromPriorYear":0}`
	h.sections[model.SectionItemized] = `{"stateIncomeTax":500000}`

	ids := func(wp *Result) []string {
		var out []string
		for _, it := range wp.Status.Estimates {
			out = append(out, it.ID)
		}
		return out
	}
	wp, _ := figure(t, h.yearData(t))
	want := []string{"estimate:doc:1", "estimate:section:itemized:stateIncomeTax", "estimate:section:charity:rough",
		"estimate:section:estimates:1", "estimate:section:business:rough"}
	if got := ids(wp); strings.Join(got, " ") != strings.Join(want, " ") {
		t.Fatalf("estimates %v, want %v", got, want)
	}
	byID := map[string]StatusItem{}
	for _, it := range wp.Status.Estimates {
		byID[it.ID] = it
	}
	for id, w := range map[string]struct{ section, field, title string }{
		"estimate:section:business:rough":          {model.SectionBusiness, "businesses.0.grossReceipts", "Rough business profit of $10,000 is an estimate"},
		"estimate:section:charity:rough":           {model.SectionCharity, "gifts.0.amount", "Rough cash gifts of $1,000 are an estimate"},
		"estimate:section:estimates:1":             {model.SectionEstimates, "payments.1.amount", "Rough estimated tax paid of $3,000 is an estimate"},
		"estimate:section:itemized:stateIncomeTax": {model.SectionItemized, "stateIncomeTax", "Rough property tax and state income tax of $5,000 is an estimate"},
	} {
		it := byID[id]
		if it.Code != "D01" || it.Kind != "section" || it.Section != w.section || it.Field != w.field || it.Title != w.title || it.Assumption != "from rough numbers" {
			t.Errorf("%s: %s", id, dump(it))
		}
	}
	for _, src := range []string{"section:business:businesses.0.grossReceipts", "section:charity:gifts.0.amount", "section:estimates:payments.1.amount", "section:itemized:stateIncomeTax"} {
		if !wp.Sources[src].Estimate {
			t.Errorf("%s isn't marked as an estimate", src)
		}
	}
	if wp.Sources["section:estimates:payments.0.amount"].Estimate {
		t.Errorf("a real payment counts as rough")
	}

	// The real W-2 arrives: the rough Details rows are still estimates.
	h.docs[0].body = strings.Replace(roughW2, `"status":"estimate","estimate":{"method":"rough","asOf":"2026-11-01","raisePercent":0},"issuerName":""`,
		`"status":"paper","issuerName":"Willamette Foods"`, 1)
	wp, _ = figure(t, h.yearData(t))
	if got := ids(wp); len(got) != 4 || wp.Status.Count() != 4 {
		t.Errorf("after the real W-2: %v", got)
	}

	// With no rough numbers left, a payment on Dec 31 and the state tax are real.
	h.sections[model.SectionBusiness] = `{"businesses":[]}`
	h.sections[model.SectionCharity] = `{"gifts":[]}`
	wp, _ = figure(t, h.yearData(t))
	if wp.Status.Count() != 0 {
		t.Errorf("no rough numbers: %s", dump(wp.Status))
	}
}

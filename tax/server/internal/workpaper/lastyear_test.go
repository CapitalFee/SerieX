package workpaper

import (
	"fmt"
	"strconv"
	"strings"
	"testing"

	"seriextax/internal/calc"
	"seriextax/internal/model"
)

const anaPeople = `{"taxpayer":{"firstName":"Ana","middleInitial":"","lastName":"Ruiz","suffix":"","birthDate":"1980-04-12","deathDate":"","idKind":"ssn","blind":false,"disabled":false},
	"spouse":null,"dependents":[]}`

const anaProfile = `{"married":false,"filingStatus":"single",
	"address":{"street":"12 Pine St","apt":"","city":"Salem","state":"OR","zip":"97301","country":"","province":"","postalCode":""},
	"you":{"occupation":"Engineer","student":false,USSTATUS"presidentialFund":false,"canBeClaimed":false},
	"digitalAssets":false,"deduction":"auto","refund":{"method":"check","applyToNextYear":%d}}`

// ana2025 is a single filer's full 2025 return: she itemized (state tax and
// mortgage interest), sold at a $12,000 long-term loss, and applied $500 of
// her refund to 2026.
func ana2025() household {
	return household{
		year: 2025, people: anaPeople,
		sections: map[string]string{model.SectionProfile: anaProfileFor(2025, 50000)},
		docs: []rawDoc{
			{id: 1, kind: model.KindW2, label: "W-2 Cascade Labs", owner: "taxpayer", body: `{"status":"paper","issuerName":"Cascade Labs","issuerTin":"91-1111111",
				"box1":15000000,"box2":3000000,"box3":15000000,"box4":930000,"box5":15000000,"box6":217500,"retirementPlan":false,
				"states":[{"state":"OR","employerStateId":"","stateWages":15000000,"stateTax":1200000,"localWages":0,"localTax":0,"locality":""}]}`},
			{id: 2, kind: model.Kind1098, label: "1098 River Bank", owner: "taxpayer", body: `{"status":"paper","issuerName":"River Bank","box1":2500000,
				"box2":40000000,"box3":"2021-05-01","propertyTax":600000,"homeType":"main","usedForHome":true}`},
			{id: 3, kind: model.Kind1099B, label: "1099-B Fund Co", owner: "taxpayer", body: `{"status":"paper","issuerName":"Fund Co","issuerTin":"92-2222222",
				"sales":[{"form8949Box":"D","description":"Index fund","dateAcquired":"2020-01-10","dateSold":"2025-06-02","proceeds":1000000,"costBasis":2200000,
				"term":"long","basisReported":true,"summary":false,"proceedsReported":"gross"}]}`},
			{id: 4, kind: model.Kind1099INT, label: "1099-INT Coastal", owner: "taxpayer", body: `{"status":"paper","issuerName":"Coastal Credit Union","issuerTin":"93-3333333","box1":11800}`},
		},
	}
}

// ana2026 is her 2026 year, with last year's return in the file.
func ana2026(refund string) household {
	return household{
		year: 2026, people: anaPeople,
		sections: map[string]string{model.SectionProfile: anaProfileFor(2026, 0)},
		docs: []rawDoc{
			{id: 11, kind: model.KindW2, label: "W-2 Cascade Labs", owner: "taxpayer", body: `{"status":"paper","issuerName":"Cascade Labs","issuerTin":"91-1111111",
				"box1":15500000,"box2":3000000,"box3":15500000,"box4":961000,"box5":15500000,"box6":224750,"retirementPlan":false}`},
			{id: 12, kind: model.Kind1099G, label: "1099-G Oregon", owner: "taxpayer", body: `{"status":"paper","issuerName":"Oregon Department of Revenue",` + refund + `}`},
			{id: 13, kind: model.Kind1099INT, label: "1099-INT Coastal", owner: "taxpayer", body: `{"status":"expected","issuerName":"Coastal Credit Union","issuerTin":"93-3333333"}`},
		},
		prior: func() *household { p := ana2025(); return &p }(),
	}
}

// TestLastYearFromReturn: with last year's return in the file, last year's
// numbers, the carryovers, the refund applied and the state refund's taxable
// part are all figured from it.
func TestLastYearFromReturn(t *testing.T) {
	wp, res := figure(t, ana2026(`"box2":150000,"box3":2025`).yearData(t))
	ly := wp.LastYear
	if ly.From != "return" || ly.FilingStatus != "single" {
		t.Fatalf("last year from %q (%q)", ly.From, ly.FilingStatus)
	}
	if ly.AGI.Cents != 14711800 || ly.AGI.Src != "lastyear:f1040:11a" { // 150,000 + 118 interest − 3,000 allowed loss
		t.Errorf("last year's AGI: %+v", ly.AGI)
	}
	if ly.LongTermLoss.Cents != 900000 || ly.LongTermLoss.Src != "lastyear:f1040sd:ws.cloc.13" { // 12,000 − 3,000
		t.Errorf("long-term loss carried: %+v", ly.LongTermLoss)
	}
	if ly.AppliedToThisYear.Cents != 50000 {
		t.Errorf("refund applied: %+v", ly.AppliedToThisYear)
	}
	if ly.Itemized == nil || !*ly.Itemized || ly.StateIncomeTaxDeducted == nil || !*ly.StateIncomeTaxDeducted {
		t.Errorf("itemized: %+v %+v", ly.Itemized, ly.StateIncomeTaxDeducted)
	}
	if ly.ItemizedTotal.Cents != 4300000 || ly.StandardDeduction.Cents != 1575000 || ly.SALTBeforeLimit.Cents != 1800000 || ly.SALTAfterLimit.Cents != 1800000 {
		t.Errorf("Schedule A numbers: total %d standard %d 5d %d 5e %d", ly.ItemizedTotal.Cents, ly.StandardDeduction.Cents, ly.SALTBeforeLimit.Cents, ly.SALTAfterLimit.Cents)
	}
	// This year's return uses them.
	wantLine(t, res, "f1040sd", "14", -9000)
	wantLine(t, res, "f1040", "26", 500)
	wantLine(t, res, "f1040s1", "1", 1500) // the whole refund: last year's itemized deductions were far above the standard deduction
	if !srcOn(res, "f1040sd", "14", "lastyear:f1040sd:ws.cloc.13") || !srcOn(res, "f1040", "26", "lastyear:f1040:36") {
		t.Errorf("carryover sources missing")
	}
	if s := wp.Sources["lastyear:f1040sd:ws.cloc.13"]; s.Kind != "lastyear" || s.Topic != TopicLastYear || s.Label != "Long-term capital loss carried over" {
		t.Errorf("source: %+v", s)
	}
	// Documents are linked to last year's, and the expected 1099-INT offers
	// last year's amount (final-ux D02).
	if wp.Matches[11] != 1 || wp.Matches[13] != 4 {
		t.Errorf("matches: %v", wp.Matches)
	}
	if len(wp.Status.Expected) != 1 || wp.Status.Expected[0].LastYearCents != 11800 || wp.Status.Expected[0].LastYearDoc != 4 ||
		wp.Status.Expected[0].Title != "Waiting for the 1099-INT from Coastal Credit Union." {
		t.Errorf("expected: %s", dump(wp.Status.Expected))
	}
	if len(wp.Status.Questions) != 0 {
		t.Errorf("questions: %s", dump(wp.Status.Questions))
	}
}

// TestStateRefundWorksheet runs the State and Local Income Tax Refund
// Worksheet (2025 Instructions for Form 1040, Schedule 1 line 1) from "Last
// year in 8 numbers".
func TestStateRefundWorksheet(t *testing.T) {
	cases := []struct {
		name     string
		prior    string // the 2026 "prior" section
		refund   string // 1099-G boxes 2 and 3
		taxable  int64  // Schedule 1 line 1 (0: none)
		question string // the open question's id suffix, or ""
		why      string // why box 2 isn't taxed, or ""
		issue    string
	}{
		{"last year unknown", `{}`, `"box2":120000,"box3":2025`, 1200, "stateRefund", "", ""},
		{"standard deduction last year", `{"itemized":false}`, `"box2":120000,"box3":2025`, 0, "", "Not taxed: you didn't itemize on your 2025 return.", ""},
		{"sales tax deducted", `{"itemized":true,"salesTaxElected":true}`, `"box2":120000,"box3":2025`, 0, "", "Not taxed: your 2025 return deducted sales tax, not state income tax.", ""},
		{"itemized, amounts missing", `{"itemized":true}`, `"box2":120000,"box3":2025`, 1200, "stateRefund", "", ""},
		// Line 1 1,200; line 2 0; line 3 1,200; line 4 31,800; line 7 31,500; line 8 300; line 9 300.
		{"itemized barely won", `{"itemized":true,"stateIncomeTaxDeducted":900000,"saltBeforeLimit":900000,"saltAfterLimit":900000,
			"itemizedTotal":3180000,"standardDeduction":3150000}`, `"box2":120000,"box3":2025`, 300, "", "", ""},
		// Line 2: 45,000 − 40,000 = 5,000, more than the refund.
		{"limit already kept it out", `{"itemized":true,"stateIncomeTaxDeducted":3000000,"saltBeforeLimit":4500000,"saltAfterLimit":4000000,
			"itemizedTotal":6000000,"standardDeduction":3150000}`, `"box2":120000,"box3":2025`, 0, "", "Not taxed: the state and local tax limit already kept $5,000 of your 2025 taxes from being deducted (worksheet line 2).", ""},
		// Line 1 is capped at the state income tax deducted (800): line 3 800, line 8 4,500, line 9 800.
		{"refund over the tax deducted", `{"itemized":true,"stateIncomeTaxDeducted":80000,"saltBeforeLimit":600000,"saltAfterLimit":600000,
			"itemizedTotal":3600000,"standardDeduction":3150000}`, `"box2":120000,"box3":2025`, 800, "", "", ""},
		{"refund for another year", `{"itemized":false}`, `"box2":120000,"box3":2024`, 1200, "", "", "W04"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			h := ana2026(c.refund)
			h.prior = nil
			h.sections[model.SectionPrior] = c.prior
			wp, res := figure(t, h.yearData(t))
			got, ok := line(res, "f1040s1", "1")
			if c.taxable == 0 && ok && got != 0 || c.taxable != 0 && got != c.taxable {
				t.Errorf("Schedule 1 line 1 = %d (%v), want %d", got, ok, c.taxable)
			}
			if c.question != "" {
				if len(wp.Status.Questions) != 1 || wp.Status.Questions[0].ID != "question:doc:12:"+c.question || wp.Status.Questions[0].Code != "D11" {
					t.Errorf("questions: %s", dump(wp.Status.Questions))
				}
			} else if len(wp.Status.Questions) != 0 {
				t.Errorf("unexpected questions: %s", dump(wp.Status.Questions))
			}
			bx := findBox(wp.Boxes, 12, "box2")
			if bx == nil {
				t.Fatal("box 2 not listed")
			}
			if c.why != "" && (bx.Why != c.why || bx.Used) {
				t.Errorf("box 2: used=%v why=%q", bx.Used, bx.Why)
			}
			if c.why == "" && (!bx.Used || bx.Form != "f1040s1" || bx.Line != "1") {
				t.Errorf("box 2 should go to Schedule 1 line 1: %+v", bx)
			}
			if c.issue != "" && hasIssue(wp, c.issue) == nil {
				t.Errorf("missing %s: %s", c.issue, dump(wp.Issues))
			}
			if c.taxable != 0 && c.taxable != 1200 {
				s := wp.Sources["doc:12:box2.taxable"]
				if s.Cents != c.taxable*100 || !strings.Contains(s.Note, "State and Local Income Tax Refund Worksheet") {
					t.Errorf("taxable part source: %+v", s)
				}
				if !srcOn(res, "f1040s1", "1", "doc:12:box2.taxable") {
					t.Errorf("Schedule 1 line 1 doesn't list the taxable part")
				}
			}
		})
	}
}

// TestLastYearTyped: carryovers typed in "Last year in 8 numbers" reach this
// year's return; charity carryovers keep their kind.
func TestLastYearTyped(t *testing.T) {
	h := ana2026(`"box2":0`)
	h.prior = nil
	h.docs = h.docs[:1]
	h.sections[model.SectionPrior] = `{"agi":14700000,"totalTax":2100000,"fullYearReturn":true,"itemized":true,
		"shortTermLossCarryover":-120000,"longTermLossCarryover":-420000,"netOperatingLossCarryover":-250000,
		"charityCarryovers":[{"fromYear":2025,"kind":"cash","amount":300000},{"fromYear":2021,"kind":"cash","amount":100000},
			{"fromYear":2024,"kind":"otherProperty","amount":50000}],
		"iraBasis":[{"person":"taxpayer","traditional":650000,"rothContributions":0,"rothConversions":0}]}`
	h.sections[model.SectionIRA] = `{"people":[{"person":"taxpayer","contributions":[{"kind":"traditional","date":"2026-03-01","amount":300000,"note":""}],"yearEndValue":4100000,"able":0}]}`
	wp, res := figure(t, h.yearData(t))
	ly := wp.LastYear
	if ly.From != "typed" || ly.ShortTermLoss.Cents != 120000 || ly.LongTermLoss.Cents != 420000 || ly.NetOperatingLoss.Cents != 250000 {
		t.Fatalf("typed numbers: %s", dump(ly))
	}
	if len(ly.Charity) != 3 {
		t.Errorf("charity carryovers: %s", dump(ly.Charity))
	}
	wantLine(t, res, "f1040sd", "6", -1200)
	wantLine(t, res, "f1040sd", "14", -4200)
	if f := res.Form("f1040s1"); f != nil && f.Lines["8a"] != 0 {
		t.Error("unverified net operating loss was deducted automatically")
	}
	if hasIssue(wp, "W06") == nil {
		t.Error("unsupported net operating loss needs a filing-blocking finding")
	}
	if wp.Input.Itemized.Charity.CarryCash60.Cents != 400000 || wp.Input.Itemized.Charity.CarryNoncash50.Cents != 50000 {
		t.Errorf("charity carryovers in the input: %+v", wp.Input.Itemized.Charity)
	}
	if len(ly.IRABasis) != 1 || ly.IRABasis[0].Amount.Cents != 650000 {
		t.Errorf("IRA basis: %s", dump(ly.IRABasis))
	}
	if len(wp.Facts.IRAs) != 1 || wp.Facts.IRAs[0].Basis.Cents != 650000 || wp.Facts.IRAs[0].YearEndValue.Cents != 4100000 {
		t.Errorf("IRA facts: %s", dump(wp.Facts.IRAs))
	}
	if len(wp.Input.Adjustments.IRA) != 1 || wp.Input.Adjustments.IRA[0].Traditional.Cents != 300000 {
		t.Errorf("IRA contribution: %+v", wp.Input.Adjustments.IRA)
	}
	if !srcOn(res, "f1040sd", "14", "prior:longTermLossCarryover") {
		t.Errorf("the carryover's source is missing")
	}
}

// brooks is a head of household with two children, the earned income credit
// and a refundable American opportunity credit, for a year (2025 or 2026),
// with her W-2's withholding.
func brooks(year int, withheld string) household {
	us := ""
	if year >= 2026 {
		us = `"usStatus":true,`
	}
	y := strconv.Itoa(year)
	return household{
		year: year,
		people: `{"taxpayer":{"firstName":"Nia","middleInitial":"","lastName":"Brooks","suffix":"","birthDate":"1990-05-05","deathDate":"","idKind":"ssn","blind":false,"disabled":false},
			"spouse":null,"dependents":[
			{"id":"d-amy","firstName":"Amy","middleInitial":"","lastName":"Brooks","suffix":"","birthDate":"2020-03-01","deathDate":"","idKind":"ssn","blind":false,"disabled":false,"relationship":"daughter","citizenship":"usCitizen"},
			{"id":"d-sam","firstName":"Sam","middleInitial":"","lastName":"Brooks","suffix":"","birthDate":"2006-09-01","deathDate":"","idKind":"ssn","blind":false,"disabled":false,"relationship":"son","citizenship":"usCitizen"}]}`,
		sections: map[string]string{
			model.SectionProfile: `{"married":false,"filingStatus":"hoh","qualifyingPerson":"d-amy",
				"address":{"street":"3 Birch Rd","apt":"","city":"Boise","state":"ID","zip":"83702","country":"","province":"","postalCode":""},
				"you":{"occupation":"Nurse","student":false,` + us + `"presidentialFund":false,"canBeClaimed":false},
				"dependents":[` + depYear("d-amy", 12, false, 0, "true", "") + `,` + depYear("d-sam", 12, true, 0, "true", "") + `],
				"digitalAssets":false,"mainHomeInUs":true,"deduction":"auto"}`,
			model.SectionEducation: `{"students":[{"person":"d-sam","institutions":[{"name":"Boise State University","address":"","ein":"","received1098T":true,"received1098TBox7PriorYear":false}],
				"aotcClaimedFourYears":false,"halfTime":true,"completedFirstFourYears":false,"felonyDrugConviction":false,
				"tuitionAndFees":0,"courseMaterials":0,"taxFreeAid":0,"credit":"auto"}]}`,
		},
		docs: []rawDoc{
			{id: 1, kind: model.KindW2, label: "W-2 St. Luke's", owner: "taxpayer", body: `{"status":"paper","issuerName":"St. Luke's Health","issuerTin":"82-7654321",
				"box1":7500000,` + withheld + `,"box3":7500000,"box4":465000,"box5":7500000,"box6":108750,"retirementPlan":false}`},
			{id: 2, kind: model.Kind1098T, label: "1098-T Boise State", owner: "d-sam", body: `{"status":"paper","issuerName":"Boise State University","issuerTin":"82-0000001",
				"box1":400000,"box8":true}`},
		},
		today: y + "-11-01",
	}
}

// TestPenaltyFreeTax: Form 2210 line 8 (and the 1040-ES safe amount) use
// last year's tax less the refundable credits, not the total tax of line 24;
// starting next year carries that figure. On a return filed separately after
// a joint year, it is the filer's share of the joint tax (Publication 505).
func TestPenaltyFreeTax(t *testing.T) {
	last := brooks(2025, `"box2":200000`)
	lwp, lres := figure(t, last.yearData(t))
	l24, _ := line(lres, "f1040", "24")
	base, _ := line(lres, "f1040", "ws.es.next.base")
	refundable, _ := line(lres, "f1040", "32")
	if refundable == 0 || base != l24-refundable || base <= 0 {
		t.Fatalf("2025: line 24 %d, refundable credits %d, tax for the penalty %d", l24, refundable, base)
	}
	h := brooks(2026, `"box2":0`)
	h.prior = &last
	wp, res := figure(t, h.yearData(t))
	ly := wp.LastYear
	if ly.From != "return" || ly.TotalTax.Cents != l24*100 || ly.PenaltyTax.Cents != base*100 || ly.PenaltyTax.Src != "lastyear:f1040:ws.es.next.base" {
		t.Errorf("last year: total %+v, for the penalty %+v", ly.TotalTax, ly.PenaltyTax)
	}
	if p := wp.Input.PaymentForms.Prior; p == nil || p.Tax.Cents != base*100 || p.Tax.Src != ly.PenaltyTax.Src {
		t.Errorf("prior-year tax in the input: %+v", p)
	}
	if s := wp.Sources[ly.PenaltyTax.Src]; s.Label != "Tax the underpayment penalty counts (total tax less refundable credits)" ||
		!strings.HasPrefix(s.Note, "Total tax (line 24) ") {
		t.Errorf("source: %+v", s)
	}
	// $700 of estimated tax paid on time covers 100% of last year's $625, so
	// no penalty is owed; counting line 24 ($1,625) would add one.
	h.docs[0].body = strings.Replace(h.docs[0].body, `"box1":7500000`, `"box1":12000000`, 1)
	h.today = "2027-03-01"
	h.sections[model.SectionEstimates] = `{"payments":[{"date":"2026-04-15","amount":17500,"status":"paid","paidBy":"taxpayer"},
		{"date":"2026-06-15","amount":17500,"status":"paid","paidBy":"taxpayer"},{"date":"2026-09-15","amount":17500,"status":"paid","paidBy":"taxpayer"},
		{"date":"2027-01-15","amount":17500,"status":"paid","paidBy":"taxpayer"}],"appliedFromPriorYear":0}`
	wp, res = figure(t, h.yearData(t))
	if v, _ := line(res, "f1040", "38"); v != 0 {
		t.Errorf("penalty %d with last year's tax counted as Form 2210 counts it", v)
	}
	in := wp.Input
	control := *in.PaymentForms.Prior
	control.Tax = calc.Amount{Cents: l24 * 100}
	in.PaymentForms.Prior = &control
	if cres, err := calc.Compute(in); err != nil {
		t.Fatal(err)
	} else if v, _ := line(cres, "f1040", "38"); v == 0 {
		t.Errorf("control: no penalty with line 24 as last year's tax")
	}
	// Typed numbers: the total tax typed is the figure.
	typed := brooks(2026, `"box2":0`)
	typed.sections[model.SectionPrior] = `{"agi":4600000,"totalTax":150000,"fullYearReturn":true}`
	twp, _ := figure(t, typed.yearData(t))
	if p := twp.Input.PaymentForms.Prior; p == nil || p.Tax.Cents != 150000 || p.Tax.Src != "prior:totalTax" || twp.LastYear.PenaltyTax != twp.LastYear.TotalTax {
		t.Errorf("typed prior-year tax: %+v", p)
	}
	// Starting 2026 from the 2025 return carries the figure.
	if lwp.LastYear.From != "" {
		t.Errorf("2025 has no last year: %+v", lwp.LastYear)
	}
	if p := nextPrior(last.yearData(t), lres); p.TotalTax != model.Cents(base*100) {
		t.Errorf("next year's prior total tax %d, want %d", p.TotalTax, base*100)
	}
}

// TestJointTaxShare: filing separately after a joint year, the penalty-free
// amount uses the filer's share of last year's joint tax, in proportion to
// the tax each spouse would have paid filing separately (Publication 505).
func TestJointTaxShare(t *testing.T) {
	last := ferrante()
	last.year, last.today = 2025, "2025-11-01"
	last.sections = map[string]string{model.SectionProfile: strings.Replace(strings.Replace(last.sections[model.SectionProfile], `"usStatus":true,`, "", -1), `"usStatus": true,`, "", -1)}
	last.docs = []rawDoc{
		{id: 1, kind: model.KindW2, label: "W-2 Brightline", owner: "taxpayer", body: `{"status":"paper","issuerName":"Brightline Logistics","issuerTin":"12-3456789",
			"box1":14800000,"box2":2300000,"box3":15800000,"box4":979600,"box5":15800000,"box6":229100,"retirementPlan":true}`},
		{id: 2, kind: model.KindW2, label: "W-2 Lakeview", owner: "spouse", body: `{"status":"paper","issuerName":"Lakeview School District","issuerTin":"93-1234567",
			"box1":6100000,"box2":700000,"box3":6400000,"box4":396800,"box5":6400000,"box6":92800,"retirementPlan":true}`},
	}
	lwp, lres := figure(t, last.yearData(t))
	joint, _ := line(lres, "f1040", "ws.es.next.base")
	var taxes [2]int64
	for i, in := range []calc.Input{lwp.Separate.Taxpayer, lwp.Separate.Spouse} {
		r, err := calc.Compute(in)
		if err != nil {
			t.Fatal(err)
		}
		taxes[i], _ = line(r, "f1040", "ws.es.next.base")
	}
	want := (2*joint*taxes[0] + taxes[0] + taxes[1]) / (2 * (taxes[0] + taxes[1]))
	if joint == 0 || want <= 0 || want >= joint {
		t.Fatalf("joint %d, separate %v", joint, taxes)
	}

	h := ferranteSeparately()
	h.sections[model.SectionPrior] = `{}`
	h.prior = &last
	wp, _ := figure(t, h.yearData(t))
	if p := wp.Input.PaymentForms.Prior; p == nil || p.Tax.Cents != want*100 || p.Tax.Src != "lastyear:f1040:jointshare" || !p.Joint {
		t.Errorf("Harold's share of the joint tax: %+v, want %d", p, want)
	}
	if s := wp.Sources["lastyear:f1040:jointshare"]; s.Cents != want*100 || !strings.Contains(s.Note, "Publication 505") {
		t.Errorf("share source: %+v", s)
	}
	if !hasNote(wp, fmt.Sprintf("Your 2025 return was joint, so the underpayment penalty counts Harold's share of its tax: %s of %s, in proportion to the tax each of you would have paid filing separately (Publication 505).",
		money(want*100), money(joint*100))) {
		t.Errorf("notes: %s", dump(wp.Notes))
	}
	// Filing jointly again, the whole joint tax counts.
	h = ferrante()
	h.sections[model.SectionPrior] = `{}`
	h.prior = &last
	wp, _ = figure(t, h.yearData(t))
	if p := wp.Input.PaymentForms.Prior; p == nil || p.Tax.Cents != joint*100 {
		t.Errorf("joint return: %+v, want %d", p, joint)
	}
}

// anaProfileFor is Ana's profile for a year (the citizenship question exists
// from 2026), with the part of the refund applied to next year.
func anaProfileFor(year int, applied int) string {
	s := strings.Replace(anaProfile, "%d", strconv.Itoa(applied), 1)
	us := ""
	if year >= 2026 {
		us = `"usStatus":true,`
	}
	return strings.Replace(s, "USSTATUS", us, 1)
}

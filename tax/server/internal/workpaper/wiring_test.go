package workpaper

import (
	"strings"
	"testing"

	"seriextax/internal/calc"
	"seriextax/internal/model"
)

// TestSelfEmployment: a business of the Details with its Forms 1099, a
// statutory employee's W-2, a car, the simplified home office, health
// insurance and a SEP contribution reach Schedule C, Schedule SE and
// Schedule 1 lines 16 and 17.
func TestSelfEmployment(t *testing.T) {
	h := single2026(
		rawDoc{id: 1, kind: model.Kind1099NEC, label: "1099-NEC Acme", owner: "taxpayer", body: `{"status":"paper","issuerName":"Acme Design","issuerTin":"11-1111111",
			"box1":4000000,"box4":0,"reportAs":"business","businessId":"b-studio"}`},
		rawDoc{id: 2, kind: model.Kind1099K, label: "1099-K Square", owner: "taxpayer", body: `{"status":"paper","issuerName":"Square","box1a":1500000,"box4":50000,"reportAs":"business","businessId":"b-studio"}`},
		rawDoc{id: 3, kind: model.KindW2, label: "W-2 Insurance Co", owner: "taxpayer", body: `{"status":"paper","issuerName":"Insurance Co","issuerTin":"22-2222222",
			"box1":2000000,"box2":200000,"box3":2000000,"box4":124000,"box5":2000000,"box6":29000,"statutoryEmployee":true,"retirementPlan":false}`},
	)
	h.sections[model.SectionBusiness] = `{"businesses":[{"id":"b-studio","owner":"taxpayer","name":"Park Studio","description":"Graphic design","code":"541430",
		"accountingMethod":"cash","materiallyParticipated":true,"grossReceipts":250000,
		"expenses":{"advertising":120000,"supplies":80000,"meals":40000,"office":30000},
		"otherExpenses":[{"description":"Software subscriptions","amount":90000}],
		"vehicles":[{"description":"2021 Subaru","placedInService":"2021-04-01","businessMiles":3000,"commutingMiles":0,"otherMiles":9000,"method":"mileage","parkingTolls":12000}],
		"homeOffice":{"homeSquareFeet":1500,"businessSquareFeet":200},"healthInsurance":600000}]}`
	h.sections[model.SectionAdjustments] = `{"selfEmployedRetirement":[{"person":"taxpayer","plan":"sep","date":"2027-04-01","amount":500000,"note":""}]}`
	wp, res := figure(t, h.yearData(t))
	se := wp.Input.SelfEmployment
	if len(se.Businesses) != 2 {
		t.Fatalf("businesses: %s", dump(se.Businesses))
	}
	studio, stat := se.Businesses[0], se.Businesses[1]
	if studio.Name != "Park Studio" || len(studio.Receipts) != 3 || studio.Expenses.Advertising.Cents != 120000 || studio.Expenses.Meals.Cents != 40000 ||
		len(studio.Vehicles) != 1 || studio.Vehicles[0].BusinessMiles != 3000 || studio.HomeOffice == nil || studio.HealthInsurance.Cents != 600000 {
		t.Errorf("the studio: %s", dump(studio))
	}
	if !stat.Statutory || len(stat.Receipts) != 1 || stat.Receipts[0].Form != "W-2" || stat.Receipts[0].Amount.Cents != 2000000 {
		t.Errorf("the statutory W-2's business: %s", dump(stat))
	}
	// The statutory pay isn't also on line 1a; its withholding counts.
	if v, ok := line(res, "f1040", "1a"); ok && v != 0 {
		t.Errorf("line 1a = %d with only a statutory W-2", v)
	}
	wantLine(t, res, "f1040", "25a", 2000)
	wantLine(t, res, "f1040", "25b", 500) // the 1099-K's withholding
	// Schedule C line 1 of the studio: 40,000 + 15,000 + 2,500.
	if v, _ := line(res, "f1040sc", "1"); v != 57500 && v != 20000 {
		t.Errorf("Schedule C line 1 = %d", v)
	}
	found := false
	for _, f := range res.FormsOf("f1040sc") {
		if f.Lines["1"] == 57500 {
			found = true
		}
	}
	if !found {
		t.Errorf("no Schedule C with receipts of 57,500")
	}
	if v, _ := line(res, "f1040sse", "12"); v == 0 {
		t.Errorf("no self-employment tax")
	}
	if v, _ := line(res, "f1040s1", "16"); v == 0 {
		t.Errorf("no SEP deduction (Schedule 1 line 16)")
	}
	if v, _ := line(res, "f1040s1", "17"); v == 0 {
		t.Errorf("no self-employed health insurance deduction (Schedule 1 line 17)")
	}
	if hasIssue(wp, "W06") != nil && strings.Contains(hasIssue(wp, "W06").Message, "Schedule C") {
		t.Errorf("Schedule C is wired: %s", dump(wp.Issues))
	}
	boxes := wp.Resolve(res)
	if bx := findBox(boxes, 3, "box1"); bx == nil || bx.Form != "f1040sc" || bx.Line != "1" || !bx.Used {
		t.Errorf("statutory box 1: %+v", bx)
	}
}

// TestIRAFacts: after-tax IRA money with the year-end value settles the
// "taxable amount not determined" question through Form 8606, a conversion
// and the exception chosen for an early payout reach Forms 8606 and 5329,
// and payouts that don't fit what the calculator accepts are reported.
func TestIRAFacts(t *testing.T) {
	h := single2026(
		rawDoc{id: 1, kind: model.Kind1099R, label: "1099-R IRA", owner: "taxpayer", body: `{"status":"paper","issuerName":"Pinecone Funds",
			"box1":1000000,"box2a":1000000,"taxableNotDetermined":true,"box7":["7"],"iraSepSimple":true,"afterTaxMoney":"yes","convertedToRoth":400000}`},
		rawDoc{id: 2, kind: model.Kind1099R, label: "1099-R Roth", owner: "taxpayer", body: `{"status":"paper","issuerName":"Roth Co",
			"box1":200000,"box2a":0,"box7":["J"],"iraSepSimple":false,"convertedToRoth":100000}`},
		rawDoc{id: 3, kind: model.Kind1099R, label: "1099-R Early IRA", owner: "taxpayer", body: `{"status":"paper","issuerName":"Early Co",
			"box1":300000,"box2a":300000,"box7":["1"],"iraSepSimple":true,"exceptionCode":"99"}`},
		rawDoc{id: 4, kind: model.Kind1099R, label: "1099-R Early plan", owner: "taxpayer", body: `{"status":"paper","issuerName":"Plan Co",
			"box1":100000,"box2a":100000,"box7":["1"],"iraSepSimple":true,"exceptionCode":"01"}`},
	)
	h.sections[model.SectionPrior] = `{"iraBasis":[{"person":"taxpayer","traditional":800000,"rothContributions":0,"rothConversions":0}]}`
	h.sections[model.SectionIRA] = `{"people":[{"person":"taxpayer","contributions":[{"kind":"traditional","date":"2027-03-15","amount":200000,"note":""}],"yearEndValue":3000000,"able":0}]}`
	wp, res := figure(t, h.yearData(t))
	if len(wp.Status.Questions) != 0 {
		t.Errorf("the D06 question should be settled: %s", dump(wp.Status.Questions))
	}
	f := wp.Input.OtherTaxForms
	if len(f.IRAs) != 1 || f.IRAs[0].Basis.Cents != 800000 || f.IRAs[0].YearEndValue.Cents != 3000000 || f.IRAs[0].ContributionsAfterYearEnd.Cents != 200000 {
		t.Errorf("IRA facts: %s", dump(f.IRAs))
	}
	if len(f.Payouts) != 2 || f.Payouts[0].Index != 0 || f.Payouts[0].ConvertedToRoth.Cents != 400000 || f.Payouts[1].Index != 2 || f.Payouts[1].ExceptionCode != "12" {
		t.Errorf("payouts: %s", dump(f.Payouts))
	}
	// The Roth payout can't be converted; the plan-only exception doesn't fit an IRA.
	if bx := findBox(wp.Boxes, 2, "convertedToRoth"); bx == nil || bx.Src != "" || !strings.Contains(bx.Why, "traditional") {
		t.Errorf("Roth conversion box: %+v", bx)
	}
	if is := hasIssue(wp, "W08"); is == nil || !strings.Contains(is.Message, "exception 01 applies only to payouts from a workplace plan") {
		t.Errorf("W08: %s", dump(wp.Issues))
	}
	// Form 8606 takes the after-tax part out of the taxable IRA payouts.
	if _, ok := line(res, "f8606", "14"); !ok {
		t.Errorf("Form 8606 isn't figured")
	}
	gross, _ := line(res, "f1040", "4a")
	taxable, _ := line(res, "f1040", "4b")
	if gross == 0 || taxable >= gross {
		t.Errorf("4a %d, 4b %d: part of the IRA payouts should be tax-free", gross, taxable)
	}
}

// TestIRAPayoutThrough8606: when Form 8606 figures line 4b, an IRA's box 1
// still shows on line 4a, which adds it, so the lines tie out; the question
// about the payout says what Form 8606 already does with last year's
// after-tax money.
func TestIRAPayoutThrough8606(t *testing.T) {
	payout := func(answer string) household {
		h := single2026(rawDoc{id: 1, kind: model.Kind1099R, label: "1099-R IRA", owner: "taxpayer", body: `{"status":"paper","issuerName":"Pinecone Funds",
			"box1":1000000,"box2a":1000000,"taxableNotDetermined":true,"box4":100000,"box7":["7"],"iraSepSimple":true,"afterTaxMoney":"` + answer + `"}`})
		h.sections[model.SectionPrior] = `{"iraBasis":[{"person":"taxpayer","traditional":1000000,"rothContributions":0,"rothConversions":0}]}`
		h.sections[model.SectionIRA] = `{"people":[{"person":"taxpayer","contributions":[],"yearEndValue":9000000,"able":0}]}`
		return h
	}
	wp, res := figure(t, payout("yes").yearData(t))
	wantLine(t, res, "f1040", "4a", 10000)
	wantLine(t, res, "f1040", "4b", 9000) // $10,000 of $100,000 is after-tax, so $1,000 of the payout isn't taxed
	boxes := wp.Resolve(res)
	if bx := findBox(boxes, 1, "box1"); bx == nil || bx.Form != "f1040" || bx.Line != "4a" || !bx.Used || bx.Adds != 1000000 {
		t.Errorf("box 1: %+v", bx)
	}
	tieOut(t, "resolved", boxes, res)

	// Not answered yet: Form 8606 already uses last year's after-tax money.
	wp, res = figure(t, payout("").yearData(t))
	wantLine(t, res, "f1040", "4b", 9000)
	if len(wp.Status.Questions) != 1 || wp.Status.Questions[0].Assumption != "Form 8606 leaves out the after-tax part, using the $10,000 of after-tax money on Lena's last Form 8606, until you answer." {
		t.Errorf("question: %s", dump(wp.Status.Questions))
	}
	// Yes, without the year-end value: that is what is asked.
	h := payout("yes")
	h.sections[model.SectionIRA] = `{"people":[{"person":"taxpayer","contributions":[],"yearEndValue":0,"able":0}]}`
	wp, _ = figure(t, h.yearData(t))
	if len(wp.Status.Questions) != 1 || wp.Status.Questions[0].Title != "How much were all of Lena's traditional IRAs worth on Dec 31, 2026?" {
		t.Errorf("question: %s", dump(wp.Status.Questions))
	}
}

// TestSocialSecurityWithoutBox5: with box 5 left empty, line 6a takes box 3
// less box 4 and both boxes say so, with a source for the line.
func TestSocialSecurityWithoutBox5(t *testing.T) {
	h := single2026(rawDoc{id: 1, kind: model.KindSSA1099, label: "SSA-1099", owner: "taxpayer", body: `{"status":"paper","box3":3000000,"box4":100000,"box6":300000}`})
	wp, res := figure(t, h.yearData(t))
	wantLine(t, res, "f1040", "6a", 29000)
	if !srcOn(res, "f1040", "6a", "doc:1:box3-box4") {
		t.Errorf("line 6a has no source")
	}
	if s := wp.Sources["doc:1:box3-box4"]; s.Kind != "sum" || s.Cents != 2900000 || s.Note != "Box 3 less box 4, as box 5 shows it." {
		t.Errorf("source: %+v", s)
	}
	boxes := wp.Resolve(res)
	for field, adds := range map[string]int64{"box3": 3000000, "box4": -100000} {
		if bx := findBox(boxes, 1, field); bx == nil || bx.Form != "f1040" || bx.Line != "6a" || !bx.Used || bx.Adds != adds || bx.Why != "" {
			t.Errorf("%s: %+v", field, bx)
		}
	}
	tieOut(t, "resolved", boxes, res)
}

// TestLine12fLimit: cash gifts above line 12f's limit add only up to it, in
// list order; a gift to a donor-advised fund counts only when itemizing.
func TestLine12fLimit(t *testing.T) {
	h := single2026(rawDoc{id: 1, kind: model.KindW2, label: "W-2 Willamette Foods", owner: "taxpayer", body: `{"status":"paper","issuerName":"Willamette Foods","issuerTin":"93-5555555",
		"box1":6000000,"box2":500000,"box3":6000000,"box4":372000,"box5":6000000,"box6":87000,"retirementPlan":false}`})
	h.sections[model.SectionCharity] = `{"gifts":[
		{"id":"g1","organization":"Food bank","date":"2026-03-14","kind":"cash","amount":80000,"paidBy":"taxpayer"},
		{"id":"g2","organization":"Library","date":"2026-05-01","kind":"cash","amount":50000,"paidBy":"taxpayer"},
		{"id":"g3","organization":"Giving Fund","date":"2026-06-01","kind":"cash","amount":30000,"paidBy":"taxpayer","donorAdvisedFund":true}]}`
	wp, res := figure(t, h.yearData(t))
	wantLine(t, res, "f1040", "12f", 1000)
	boxes := wp.Resolve(res)
	for _, c := range []struct {
		field string
		form  string
		used  bool
		adds  int64
	}{{"gifts.0.amount", "f1040", true, 80000}, {"gifts.1.amount", "f1040", true, 20000}, {"gifts.2.amount", "f1040sa", false, 0}} {
		bx := findSectionBox(boxes, model.SectionCharity, c.field)
		if bx == nil || bx.Form != c.form || bx.Used != c.used || bx.Adds != c.adds {
			t.Errorf("%s: %+v", c.field, bx)
		}
	}
	if bx := findSectionBox(boxes, model.SectionCharity, "gifts.2.amount"); bx == nil || bx.Why != "not used: the standard deduction is larger" {
		t.Errorf("gift to a donor-advised fund: %+v", bx)
	}
	tieOut(t, "resolved", boxes, res)
}

// TestUnreportedTips: tips not reported to the employer are income (line 1c),
// their qualified part counts for Schedule 1-A, and Form 8959 sees the tips
// subject to Medicare tax.
func TestUnreportedTips(t *testing.T) {
	h := single2026(rawDoc{id: 1, kind: model.KindW2, label: "W-2 Bistro", owner: "taxpayer", body: `{"status":"paper","issuerName":"Bistro","issuerTin":"33-3333333",
		"box1":3000000,"box2":200000,"box3":3000000,"box4":186000,"box5":3000000,"box6":43500,"box7":800000,"retirementPlan":false,
		"unreportedTips":{"received":1400000,"reported":800000,"under20":50000,"qualified":1300000}}`})
	wp, res := figure(t, h.yearData(t))
	wantLine(t, res, "f1040", "1c", 6000)
	if wp.Input.OtherTaxForms.Medicare.UnreportedTips.Cents != 550000 {
		t.Errorf("Medicare tips: %+v", wp.Input.OtherTaxForms.Medicare)
	}
	if wp.Input.W2s[0].TipsForm4137.Cents != 1300000 {
		t.Errorf("qualified tips on Form 4137: %+v", wp.Input.W2s[0].TipsForm4137)
	}
	if is := hasIssue(wp, "W06"); is == nil || !strings.Contains(is.Message, "Form 4137") {
		t.Errorf("Form 4137 notice: %s", dump(wp.Issues))
	}
}

// TestExtensionPayment: the amount sent with Form 4868 is a payment on the
// return (Schedule 3 line 10, so line 33 and the refund), Form 4868 leaves it
// out of its own line 5, and it is a planned payment until the filing date.
func TestExtensionPayment(t *testing.T) {
	_, plain := figure(t, ferrante().yearData(t))
	h := ferrante()
	h.sections[model.SectionPrint] = `{"extension":{"include":true,"paying":50000,"outOfCountry":false}}`
	wp, res := figure(t, h.yearData(t))
	wantLine(t, res, "f1040s3", "10", 500)
	wantLine(t, res, "f4868", "7", 500)
	if res.Summary.Refund != plain.Summary.Refund+500 {
		t.Errorf("refund %d, want %d + 500", res.Summary.Refund, plain.Summary.Refund)
	}
	l33, _ := line(res, "f1040", "33")
	wantLine(t, res, "f4868", "5", l33-500)
	if !srcOn(res, "f1040s3", "10", "section:print:extension.paying") {
		t.Errorf("Schedule 3 line 10 doesn't trace to the extension payment")
	}
	var item *StatusItem
	for i := range wp.Status.Estimates {
		if wp.Status.Estimates[i].ID == "estimate:section:print:extension" {
			item = &wp.Status.Estimates[i]
		}
	}
	if item == nil || item.Code != "D01" || item.Section != model.SectionPrint || item.Field != "extension.paying" || item.Cents != 50000 ||
		item.Title != "The payment of $500 with the extension request is planned, not paid yet" || item.Assumption != "Counted as paid by Apr 15, 2027." {
		t.Fatalf("extension estimate: %s", dump(wp.Status.Estimates))
	}
	if !wp.Sources["section:print:extension.paying"].Estimate {
		t.Errorf("the extension payment's source isn't an estimate")
	}
	bx := findSectionBox(wp.Resolve(res), model.SectionPrint, "extension.paying")
	if bx == nil || bx.Form != "f1040s3" || bx.Line != "10" || !bx.Used || bx.Adds != 50000 {
		t.Errorf("extension box: %+v", bx)
	}
	// After the filing date, or once the return is filed, it is paid: only
	// the household's own three items are left (Harold's W-2, the 1098-T,
	// Maria's IRA question).
	if wp.Status.Count() != 4 {
		t.Errorf("status before Apr 15, 2027: %s", dump(wp.Status))
	}
	d := h.yearData(t)
	d.Today = "2027-04-16"
	if wp, _ := figure(t, d); wp.Status.Count() != 3 {
		t.Errorf("after Apr 15, 2027: %s", dump(wp.Status))
	}
	h.sections[model.SectionPrint] = `{"extension":{"include":true,"paying":50000,"outOfCountry":false},"filed":{"date":"2026-10-30","method":"mail","note":"","lines":{}}}`
	if wp, _ := figure(t, h.yearData(t)); len(wp.Status.Estimates) != 1 {
		t.Errorf("filed: %s", dump(wp.Status.Estimates))
	}
}

// findSectionBox finds the listed amount of a Details entry.
func findSectionBox(boxes []BoxDestination, section, field string) *BoxDestination {
	for i := range boxes {
		if boxes[i].DocumentID == 0 && boxes[i].Section == section && boxes[i].Field == field {
			return &boxes[i]
		}
	}
	return nil
}

// retiree2026 is a single retiree of 74 with Social Security and a pension.
func retiree2026() household {
	h := single2026(
		rawDoc{id: 1, kind: model.KindSSA1099, label: "SSA-1099", owner: "taxpayer", body: `{"status":"paper","box3":3000000,"box4":0,"box5":3000000,"box6":0}`},
		rawDoc{id: 2, kind: model.Kind1099R, label: "1099-R County pension", owner: "taxpayer", body: `{"status":"paper","issuerName":"County Retirement System","issuerTin":"93-7777777",
			"box1":2000000,"box2a":2000000,"box4":200000,"box7":["7"],"iraSepSimple":false}`},
	)
	h.people = strings.Replace(h.people, `"birthDate":"1954-02-10"`, `"birthDate":"1952-03-01"`, 1)
	return h
}

// TestPlanningBalanceStaysOffTheReturn: last year's IRA balance in Planning
// details is for Plan only (the required withdrawal): it never adds a Form
// 5329 penalty to the return, and it is kept in Facts with its source.
func TestPlanningBalanceStaysOffTheReturn(t *testing.T) {
	_, plain := figure(t, retiree2026().yearData(t))
	h := retiree2026()
	h.sections[model.SectionPlanning] = `{"takeHomeFloor":0,"plannedGifts":0,"retirementBalances":[{"person":"taxpayer","kind":"traditionalIra","balance":20000000}]}`
	wp, res := figure(t, h.yearData(t))
	if res.Summary.TotalTax != plain.Summary.TotalTax {
		t.Errorf("total tax %d with the planning balance, %d without", res.Summary.TotalTax, plain.Summary.TotalTax)
	}
	if f := res.Form("f5329"); f != nil {
		t.Errorf("Form 5329 attached: %v", f.Lines)
	}
	for _, f := range wp.Input.OtherTaxForms.IRAs {
		if f.PriorYearEndValue.Cents != 0 {
			t.Errorf("the planning balance reached the input: %+v", f)
		}
	}
	if len(wp.Facts.IRAs) != 1 || wp.Facts.IRAs[0].PriorYearEndValue.Cents != 20000000 ||
		wp.Facts.IRAs[0].PriorYearEndValue.Src != "section:planning:retirementBalances.0.balance" {
		t.Errorf("IRA facts: %s", dump(wp.Facts.IRAs))
	}
	bx := findSectionBox(wp.Resolve(res), model.SectionPlanning, "retirementBalances.0.balance")
	if bx == nil || bx.Used || bx.Why != "Used only by Plan, for the required withdrawal." {
		t.Errorf("planning balance box: %+v", bx)
	}
	// The control: in the calculator's input, the balance would add Form
	// 5329's tax on a missed required withdrawal, before the year is over.
	in := wp.Input
	in.OtherTaxForms.IRAs = []calc.IRAFacts{{Owner: calc.Taxpayer, PriorYearEndValue: wp.Facts.IRAs[0].PriorYearEndValue}}
	withBalance, err := calc.Compute(in)
	if err != nil {
		t.Fatal(err)
	}
	if withBalance.Summary.TotalTax <= plain.Summary.TotalTax {
		t.Errorf("control: total tax %d with the balance in the input, %d without", withBalance.Summary.TotalTax, plain.Summary.TotalTax)
	}
}

// TestPensionQuestion: a pension whose taxable amount isn't determined counts
// in full until box 2a is filled in (finding D06).
func TestPensionQuestion(t *testing.T) {
	h := retiree2026()
	h.docs[1].body = strings.Replace(h.docs[1].body, `"box2a":2000000,`, `"box2a":0,"taxableNotDetermined":true,`, 1)
	wp, res := figure(t, h.yearData(t))
	wantLine(t, res, "f1040", "5b", 20000)
	if len(wp.Status.Questions) != 1 {
		t.Fatalf("questions: %s", dump(wp.Status.Questions))
	}
	q := wp.Status.Questions[0]
	if q.Code != "D06" || q.ID != "question:doc:2:taxable" || q.Field != "box2a" || q.Cents != 2000000 ||
		q.Title != "How much of Lena's $20,000 pension from County Retirement System is taxable?" || !strings.Contains(q.Assumption, "box 2a") {
		t.Errorf("question: %s", dump(q))
	}
	if wp.Sources["doc:2:box1"].Question != q.ID {
		t.Errorf("box 1 doesn't wait on the question: %+v", wp.Sources["doc:2:box1"])
	}
	// The taxable part entered in box 2a settles it.
	h.docs[1].body = strings.Replace(h.docs[1].body, `"box2a":0,`, `"box2a":1500000,`, 1)
	wp, res = figure(t, h.yearData(t))
	wantLine(t, res, "f1040", "5b", 15000)
	if len(wp.Status.Questions) != 0 {
		t.Errorf("questions after box 2a: %s", dump(wp.Status.Questions))
	}
}

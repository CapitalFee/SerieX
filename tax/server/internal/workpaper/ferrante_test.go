package workpaper

import (
	"strings"
	"testing"

	"seriextax/internal/model"
)

// TestFerranteHousehold maps the design's example household and computes it
// with the real calculator: the result is the design's (final-ux 3.4 to 3.6:
// total tax $30,932, refund $1,668). Total income, adjusted gross income and
// taxable income are $1 above the design's, because Schedule D rounds each
// column (proceeds 148,393 less cost 143,388 = 5,005) where the design added
// the cents first (5,004.24); the tax is the same.
func TestFerranteHousehold(t *testing.T) {
	wp, res := figure(t, ferrante().yearData(t))
	in := wp.Input
	if in.FilingStatus != "mfj" || in.Spouse == nil || in.Spouse.Name != "Maria" || in.Taxpayer.Name != "Harold" {
		t.Fatalf("filers: %+v / %+v", in.Taxpayer, in.Spouse)
	}
	if len(in.Dependents) != 2 || !in.Dependents[0].QualifyingChild || !in.Dependents[1].QualifyingChild {
		t.Fatalf("dependents: %+v", in.Dependents)
	}

	wantLine(t, res, "f1040", "1a", 214880)   // 152,000 + 62,880
	wantLine(t, res, "f1040", "2b", 2950)     // 2,143.88 + 806.12
	wantLine(t, res, "f1040", "3a", 11206)    // 11,206.44
	wantLine(t, res, "f1040", "3b", 12848)    // 12,847.63
	wantLine(t, res, "f1040", "4b", 8000)     // all of Maria's IRA payout until the question is answered
	wantLine(t, res, "f1040", "12e", 32200)   // 2026 standard deduction, joint
	wantLine(t, res, "f1040", "12f", 1700)    // cash gifts 1,200 + 500 (items count only when itemizing)
	wantLine(t, res, "f1040", "19", 2700)     // child tax credit for Sofia and the credit for other dependents for Leo
	wantLine(t, res, "f1040", "25a", 31800)   // 24,300 + 7,500
	wantLine(t, res, "f1040", "25b", 800)     // the IRA payout's withholding
	wantLine(t, res, "f1040", "25d", 32600)   // the design's "Withheld 32,600"
	wantLine(t, res, "f1040s1", "11", 350)    // Maria's educator costs
	wantLine(t, res, "f1040s1", "13", 6000)   // Harold's HSA contributions (Form 8889)
	wantLine(t, res, "f1040", "10", 6350)     // the design's "Adjustments 6,350"
	wantLine(t, res, "f1040", "16", 33632)    // the design's tax
	wantLine(t, res, "f1040", "24a", 30932)   // the design's total tax
	wantLine(t, res, "f1040", "34", 1668)     // the design's refund
	wantLine(t, res, "f1040", "11a", 241251)  // the design shows 241,250: Schedule D rounds by column
	wantLine(t, res, "f1040sd", "13", 3918)   // capital gain distributions
	wantLine(t, res, "f1040sd", "8a.h", 5005) // proceeds 148,393 less cost 143,388, rounded per column
	wantLine(t, res, "f1040sa", "8a", 8400)   // mortgage interest, figured for the comparison
	wantLine(t, res, "f1040sa", "5b", 4250)   // property tax paid by the lender
	wantLine(t, res, "f1040sa", "5a", 16850)  // Oregon tax withheld: 11,200 + 5,650

	// Itemizing loses: the design's meter says "Itemizing 30,344".
	if res.Summary.DeductionKind != "standard" {
		t.Errorf("deduction kind %q", res.Summary.DeductionKind)
	}
	if res.Summary.ItemizedDeductions != 30344 {
		t.Errorf("itemized deductions %d, want 30344 (21,100 taxes + 8,400 interest + 844 gifts after the 0.5%% floor)", res.Summary.ItemizedDeductions)
	}

	// Sources: every input amount names its box.
	for _, c := range []struct {
		form, key, src string
	}{
		{"f1040", "1a", "doc:101:box1"},
		{"f1040", "1a", "doc:102:box1"},
		{"f1040", "2b", "doc:103:int.box1+box3"},
		{"f1040", "3b", "doc:103:div.box1a"},
		{"f1040", "3a", "doc:103:div.box1b"},
		{"f1040", "25a", "doc:101:box2"},
		{"f1040", "25b", "doc:104:box4"},
		{"f1040sa", "5a", "sum:itemized.stateLocalIncomeTax"},
		{"f1040sa", "8a", "doc:105:box1"},
		{"f1040s1", "11", "section:adjustments:educator.0.amount"},
	} {
		if !srcOn(res, c.form, c.key, c.src) {
			t.Errorf("%s line %s does not list %s", c.form, c.key, c.src)
		}
	}
	s := wp.Sources["doc:101:box1"]
	if s.Label != "Wages, tips, other compensation" || s.Box != "1" || !s.Estimate || s.Family != FamilyWages || s.Owner != "taxpayer" || s.Cents != 15200000 || s.Form != "Form W-2" {
		t.Errorf("source of Harold's box 1: %+v", s)
	}
	sum := wp.Sources["doc:103:int.box1+box3"]
	if sum.Kind != "sum" || sum.Cents != 295000 || len(sum.Parts) != 2 || sum.Parts[1] != "doc:103:int.box3" {
		t.Errorf("interest sum source: %+v", sum)
	}
	salt := wp.Sources["sum:itemized.stateLocalIncomeTax"]
	if salt.Cents != 1685000 || len(salt.Parts) != 2 {
		t.Errorf("state tax sum: %+v", salt)
	}

	// Status: Harold's W-2 is an estimate, Leo's 1098-T is expected, and
	// Maria's IRA payout waits on a question (final-ux D01, D02, D06).
	if n := len(wp.Status.Estimates); n != 1 || wp.Status.Estimates[0].ID != "estimate:doc:101" || wp.Status.Estimates[0].Title != "Harold's W-2 is an estimate" {
		t.Errorf("estimates: %s", dump(wp.Status.Estimates))
	}
	if n := len(wp.Status.Expected); n != 1 || wp.Status.Expected[0].Title != "Waiting for the 1098-T from State University." || wp.Status.Expected[0].Arrives == "" {
		t.Errorf("expected: %s", dump(wp.Status.Expected))
	}
	if n := len(wp.Status.Questions); n != 1 {
		t.Fatalf("questions: %s", dump(wp.Status.Questions))
	}
	q := wp.Status.Questions[0]
	if q.ID != "question:doc:104:taxable" || q.Code != "D06" || q.Title != "Is all of Maria's $8,000 IRA payout taxable?" || q.Person != "spouse" {
		t.Errorf("question: %+v", q)
	}
	if wp.Sources["doc:104:box1"].Question != q.ID {
		t.Errorf("the payout's box 1 should wait on the question")
	}
	if wp.Status.Count() != 3 {
		t.Errorf("status count %d", wp.Status.Count())
	}

	// Issues: every question on the form is answered.
	if len(wp.Issues) != 0 {
		t.Errorf("unexpected issues: %s", dump(wp.Issues))
	}
	if f := wp.Input.PaymentForms; len(f.HSA) != 1 || f.HSA[0].Contributions.Cents != 600000 || len(f.HSA[0].Coverage) != 12 || len(f.NoncashGifts) != 1 ||
		f.Prior == nil || f.Prior.Tax.Cents != 2860000 || f.AsOf != "2026-11-01" {
		t.Errorf("payment forms: %s", dump(f))
	}
	if !hasNote(wp, "Leo counts as a qualifying child: a full-time student under 24.") {
		t.Errorf("notes: %s", dump(wp.Notes))
	}
	if wp.Answers.DigitalAssets == nil || *wp.Answers.DigitalAssets || wp.Answers.DigitalAssetsAuto {
		t.Errorf("digital assets answer: %+v", wp.Answers)
	}

	// Facts for the specialist forms and the plans.
	f := wp.Facts
	if len(f.HSA) != 1 || f.HSA[0].Person != "taxpayer" || len(f.HSA[0].Direct) != 1 || f.HSA[0].Direct[0].Amount.Cents != 600000 ||
		len(f.HSA[0].Reported) != 1 || f.HSA[0].Coverage[11] != "family" {
		t.Errorf("HSA facts: %s", dump(f.HSA))
	}
	if len(f.IRAs) != 1 || f.IRAs[0].Person != "spouse" || len(f.IRAs[0].Distributions) != 1 || !f.IRAs[0].CoveredAtWork {
		t.Errorf("IRA facts: %s", dump(f.IRAs))
	}
	if len(f.Deferrals) != 2 || f.Deferrals[0].Code != "D" || f.Deferrals[1].Code != "E" {
		t.Errorf("deferrals: %s", dump(f.Deferrals))
	}
	if len(f.Paychecks) != 1 || f.Paychecks[0].Projection == nil || f.Paychecks[0].Projection.PaychecksLeft != 4 {
		t.Errorf("pay stub projection: %s", dump(f.Paychecks))
	} else if w := f.Paychecks[0].Projection.W2; abs64(w.Box1-15200000) > 100 || w.Box3 != 16200000 || abs64(w.Code("D")-1000000) > 100 || abs64(w.Box2-2430000) > 100 {
		t.Errorf("projected W-2: %+v", w)
	}
	if len(f.NoncashGifts) != 1 || f.NoncashGifts[0].Organization != "Goodwill" {
		t.Errorf("gifts of items: %s", dump(f.NoncashGifts))
	}
	if wp.LastYear.From != "typed" || wp.LastYear.AGI.Cents != 23100000 || wp.LastYear.TotalTax.Cents != 2860000 || wp.LastYear.Itemized == nil || *wp.LastYear.Itemized {
		t.Errorf("last year: %s", dump(wp.LastYear))
	}
}

// TestFerranteResolve checks where each box goes once the return is figured
// (final-ux 4.1): the line, whether that form counts, and why not.
func TestFerranteResolve(t *testing.T) {
	wp, res := figure(t, ferrante().yearData(t))
	boxes := wp.Resolve(res)
	cases := []struct {
		doc         int64
		field       string
		form, line  string
		path        string
		used        bool
		why, alsoOn string
	}{
		{docHaroldW2, "box1", "f1040", "1a", "→ 1a", true, "", ""},
		{docHaroldW2, "box2", "f1040", "25a", "→ 25a", true, "", ""},
		{docMeridian, "int.box1", "f1040", "2b", "→ 2b", true, "", "Schedule B"},
		{docMeridian, "int.box3", "f1040", "2b", "→ 2b", true, "", "Schedule B"},
		{docMeridian, "div.box1b", "f1040", "3a", "→ 3a", true, "", ""},
		{docMeridian, "div.box2a", "f1040sd", "13", "→ 7a through Schedule D", true, "", ""},
		{docMeridian, "b.sales.0.proceeds", "f1040sd", "8a.h", "→ 7a through Schedule D", true, "", ""},
		{docMeridian, "b.sales.0.costBasis", "f1040sd", "8a.h", "→ 7a through Schedule D", true, "", ""},
		{docHarborBank, "box1", "f1040sa", "8a", "→ Schedule A 8a", false, "not used: the standard deduction is larger", ""},
		{docHarborBank, "propertyTax", "f1040sa", "5b", "→ Schedule A 5b", false, "not used: the standard deduction is larger", ""},
		{docMariaW2, "states.0.stateTax", "f1040sa", "5a", "→ Schedule A 5a", false, "not used: the standard deduction is larger", ""},
		{docMariaIRA, "box1", "f1040", "4b", "→ 4b", true, "", ""},
	}
	for _, c := range cases {
		bx := findBox(boxes, c.doc, c.field)
		if bx == nil {
			t.Errorf("no box %d %s", c.doc, c.field)
			continue
		}
		if bx.Form != c.form || bx.Line != c.line || bx.Path != c.path || bx.Used != c.used || bx.Why != c.why {
			t.Errorf("box %d %s: got %s %s %q used=%v why=%q", c.doc, c.field, bx.Form, bx.Line, bx.Path, bx.Used, bx.Why)
		}
		if c.alsoOn != "" && (len(bx.AlsoOn) == 0 || bx.AlsoOn[0] != c.alsoOn) {
			t.Errorf("box %d %s also on %v, want %s", c.doc, c.field, bx.AlsoOn, c.alsoOn)
		}
	}
	// Boxes that go nowhere keep their reason.
	for _, c := range []struct {
		doc   int64
		field string
		why   string
	}{
		{docMeridian, "div.box3", "Not taxed: it lowers what the shares cost you."},
		{docHSABank, "box2", "Not needed to file: it checks the contributions on Form 8889 line 2."},
		{docHaroldW2, "box12.1.amount", "The cost of health coverage from work isn't taxed."},
		{docHaroldW2, "box12.0.amount", "Left out of box 1 already; it sets Harold's 401(k) room in Plan."},
		{docMariaW2, "box12.0.amount", "Left out of box 1 already; it sets Maria's 403(b) room in Plan."},
	} {
		bx := findBox(boxes, c.doc, c.field)
		if bx == nil || bx.Used || bx.Why != c.why || bx.Form != "" {
			t.Errorf("box %d %s: %+v", c.doc, c.field, bx)
		}
	}
	// Not itemizing, the cash gifts count on line 12f (final-ux 3.5: "Cash
	// $1,700 → line 12f, because you don't itemize"); items count only when
	// itemizing.
	for _, c := range []struct {
		field      string
		form, line string
		used       bool
		adds       int64
		why        string
	}{
		{"gifts.0.amount", "f1040", "12f", true, 120000, ""},
		{"gifts.1.amount", "f1040", "12f", true, 50000, ""},
		{"gifts.2.amount", "f1040sa", "12", false, 0, "not used: the standard deduction is larger"},
	} {
		bx := findSectionBox(boxes, model.SectionCharity, c.field)
		if bx == nil || bx.Form != c.form || bx.Line != c.line || bx.Used != c.used || c.used && bx.Adds != c.adds || bx.Why != c.why {
			t.Errorf("gift %s: %+v", c.field, bx)
		}
	}
	if bx := findSectionBox(boxes, model.SectionCharity, "gifts.0.amount"); bx == nil || bx.Path != "→ 12f" {
		t.Errorf("gift path: %+v", bx)
	}
	// Resolve leaves the Result alone.
	if b := findBox(wp.Boxes, docHarborBank, "box1"); b == nil || b.Why != "" || !b.Used {
		t.Errorf("Resolve changed the Result's boxes: %+v", b)
	}
	// Every box with an amount is listed once.
	seen := map[string]bool{}
	for _, b := range wp.Boxes {
		k := b.Field + "@" + string(rune(b.DocumentID))
		if seen[k] {
			t.Errorf("box listed twice: %d %s", b.DocumentID, b.Field)
		}
		seen[k] = true
		if b.Cents == 0 {
			t.Errorf("box without an amount: %+v", b)
		}
	}
}

// TestResolveLines: a box shows the line it is meant for when it reached it
// (a pension's box 2a on 5b, not 5a), the printed line a worksheet feeds
// (student loan interest on Schedule 1 line 21, not the worksheet), a line
// that adds an amount without naming it (line 36), and a real reason when the
// form doesn't apply. No box says a form the calculator figures "isn't
// figured", and none shows a worksheet line.
func TestResolveLines(t *testing.T) {
	type want struct {
		doc             int64
		section, field  string
		form, line, why string
		used            bool
		adds            int64
		checkAdds       bool
	}
	pension := retiree2026()
	pension.docs[1].body = strings.Replace(pension.docs[1].body, `"box2a":2000000,`, `"box2a":1500000,`, 1)
	worker := single2026(
		rawDoc{id: 1, kind: model.KindW2, label: "W-2 Willamette Foods", owner: "taxpayer", body: `{"status":"paper","issuerName":"Willamette Foods","issuerTin":"93-5555555",
			"box1":6000000,"box2":500000,"box3":6000000,"box4":372000,"box5":6000000,"box6":87000,"retirementPlan":false}`},
		rawDoc{id: 2, kind: model.Kind1098E, label: "1098-E Loan Servicer", owner: "taxpayer", body: `{"status":"paper","issuerName":"Loan Servicer","box1":250000}`},
	)
	worker.sections[model.SectionIRA] = `{"people":[{"person":"taxpayer","contributions":[{"kind":"traditional","date":"2026-04-01","amount":700000,"note":""}],"yearEndValue":0,"able":0}]}`
	worker.sections[model.SectionPrior] = `{"iraBasis":[{"person":"taxpayer","traditional":500000,"rothContributions":0,"rothConversions":0}]}`
	applied := ferrante()
	applied.sections[model.SectionProfile] = strings.Replace(applied.sections[model.SectionProfile], `"applyToNextYear":0`, `"applyToNextYear":50000`, 1)
	medicare := "not used: the 0.9% extra Medicare tax (Form 8959) doesn't apply to this return"
	for name, c := range map[string]struct {
		h     household
		wants []want
	}{
		"Ferrante": {ferrante(), []want{
			{doc: docHaroldW2, field: "box5", why: medicare}, {doc: docHaroldW2, field: "box6", why: medicare},
			{doc: docMariaW2, field: "box5", why: medicare}, {doc: docMariaW2, field: "box6", why: medicare},
		}},
		"pension": {pension, []want{
			{doc: 2, field: "box1", form: "f1040", line: "5a", used: true, adds: 2000000, checkAdds: true},
			{doc: 2, field: "box2a", form: "f1040", line: "5b", used: true, adds: 1500000, checkAdds: true},
		}},
		"worker": {worker, []want{
			{doc: 2, field: "box1", form: "f1040s1", line: "21", used: true},
			{section: model.SectionIRA, field: "people.0.contributions.0.amount", form: "f1040s1", line: "20", used: true},
			{section: model.SectionPrior, field: "iraBasis.taxpayer.traditional", why: "not used: Form 8606 isn't needed on this return"},
		}},
		"refund applied": {applied, []want{
			{section: model.SectionProfile, field: "refund.applyToNextYear", form: "f1040", line: "36", used: true, adds: 50000, checkAdds: true},
		}},
	} {
		t.Run(name, func(t *testing.T) {
			wp, res := figure(t, c.h.yearData(t))
			boxes := wp.Resolve(res)
			for _, w := range c.wants {
				var bx *BoxDestination
				if w.section != "" {
					bx = findSectionBox(boxes, w.section, w.field)
				} else {
					bx = findBox(boxes, w.doc, w.field)
				}
				switch {
				case bx == nil:
					t.Errorf("no box %d %s %s", w.doc, w.section, w.field)
				case bx.Used != w.used || bx.Why != w.why || w.form != "" && (bx.Form != w.form || bx.Line != w.line) || w.checkAdds && bx.Adds != w.adds:
					t.Errorf("box %d %s %s: %s %s used=%v adds=%d why=%q", w.doc, w.section, w.field, bx.Form, bx.Line, bx.Used, bx.Adds, bx.Why)
				}
			}
			for _, bx := range boxes {
				if strings.Contains(bx.Why, "isn't figured in this version yet") || strings.HasPrefix(bx.Line, "ws.") {
					t.Errorf("box %d %s %s: line %q, why %q", bx.DocumentID, bx.Section, bx.Field, bx.Line, bx.Why)
				}
			}
		})
	}
}

package workpaper

import (
	"strings"
	"testing"

	"seriextax/internal/calc"
	"seriextax/internal/model"
)

// TestSeparateReturns splits the Ferrante household into two separate returns
// (final-ux 6, S14): each spouse's own documents, joint documents by share,
// and every amount adds back to the joint return to the cent.
func TestSeparateReturns(t *testing.T) {
	h := ferrante()
	// Harold owns 70% of the brokerage account; the mortgage stays half each.
	for i := range h.docs {
		if h.docs[i].id == docMeridian {
			h.docs[i].body = strings.Replace(h.docs[i].body, `"status":"paper",`, `"status":"paper","taxpayerShare":70,`, 1)
		}
	}
	wp, joint := figure(t, h.yearData(t))
	sep := wp.Separate
	if sep == nil {
		t.Fatal("no separate returns for a married couple")
	}
	tp, sp := sep.Taxpayer, sep.Spouse
	if tp.FilingStatus != "mfs" || sp.FilingStatus != "mfs" {
		t.Fatalf("statuses %q %q", tp.FilingStatus, sp.FilingStatus)
	}
	if tp.Taxpayer.Name != "Harold" || sp.Taxpayer.Name != "Maria" || sp.Spouse == nil || sp.Spouse.Name != "Harold" {
		t.Fatalf("filers: %q / %q", tp.Taxpayer.Name, sp.Taxpayer.Name)
	}
	// Wages by owner.
	if len(tp.W2s) != 1 || tp.W2s[0].Wages.Cents != 15200000 || len(sp.W2s) != 1 || sp.W2s[0].Wages.Cents != 6288000 {
		t.Fatalf("W-2s: %+v / %+v", tp.W2s, sp.W2s)
	}
	for _, in := range []calc.Input{tp, sp} {
		for _, w := range in.W2s {
			if w.Owner != calc.Taxpayer {
				t.Errorf("owner %q on a separate return", w.Owner)
			}
		}
	}
	// The joint account splits 70/30; the shares add back to the cent.
	jt := wp.Input
	if got := tp.Interest[0].Interest.Cents + sp.Interest[0].Interest.Cents; got != jt.Interest[0].Interest.Cents {
		t.Errorf("interest shares add to %d, want %d", got, jt.Interest[0].Interest.Cents)
	}
	if tp.Interest[0].Interest.Cents != 150072 { // 70% of 2,143.88 = 1,500.716
		t.Errorf("Harold's interest %d", tp.Interest[0].Interest.Cents)
	}
	if tp.Dividends[0].Ordinary.Cents+sp.Dividends[0].Ordinary.Cents != 1284763 {
		t.Errorf("dividends don't add back")
	}
	if tp.Sales[0].Proceeds.Cents+sp.Sales[0].Proceeds.Cents != 14839255 || tp.Sales[0].Basis.Cents+sp.Sales[0].Basis.Cents != 14338831 {
		t.Errorf("sales don't add back")
	}
	// The mortgage and the property tax are half each by default.
	if tp.Itemized.Mortgages[0].Interest.Cents != 420000 || sp.Itemized.Mortgages[0].Interest.Cents != 420000 {
		t.Errorf("mortgage halves: %d / %d", tp.Itemized.Mortgages[0].Interest.Cents, sp.Itemized.Mortgages[0].Interest.Cents)
	}
	if tp.Itemized.RealEstateTax.Cents+sp.Itemized.RealEstateTax.Cents != 425000 {
		t.Errorf("property tax doesn't add back")
	}
	// State tax withheld follows each W-2.
	if tp.Itemized.StateLocalIncomeTax.Cents != 1120000 || sp.Itemized.StateLocalIncomeTax.Cents != 565000 {
		t.Errorf("state tax: %d / %d", tp.Itemized.StateLocalIncomeTax.Cents, sp.Itemized.StateLocalIncomeTax.Cents)
	}
	// Maria's IRA payout and educator costs are on her return only.
	if len(tp.Retirement) != 0 || len(sp.Retirement) != 1 || len(sp.Adjustments.Educator) != 1 || len(tp.Adjustments.Educator) != 0 {
		t.Errorf("personal items: tp %d/%d sp %d/%d", len(tp.Retirement), len(tp.Adjustments.Educator), len(sp.Retirement), len(sp.Adjustments.Educator))
	}
	// Gifts paid jointly split half each.
	if tp.Itemized.Charity.Cash50.Cents != 85000 || sp.Itemized.Charity.Cash50.Cents != 85000 {
		t.Errorf("cash gifts: %d / %d", tp.Itemized.Charity.Cash50.Cents, sp.Itemized.Charity.Cash50.Cents)
	}
	// Both dependents are claimed on Harold's return by default.
	if len(tp.Dependents) != 2 || len(sp.Dependents) != 0 || sep.Dependents["d-leo"] != model.PersonTaxpayer {
		t.Errorf("dependents: %d / %d %v", len(tp.Dependents), len(sp.Dependents), sep.Dependents)
	}
	if len(sep.Notes) == 0 || !strings.Contains(sep.Notes[0].Message, "only one of you can claim each dependent") {
		t.Errorf("notes: %+v", sep.Notes)
	}
	// Both separate returns compute, and their incomes add up to the joint one.
	rt, err := calc.Compute(tp)
	if err != nil {
		t.Fatalf("Harold's separate return: %v", err)
	}
	rs, err := calc.Compute(sp)
	if err != nil {
		t.Fatalf("Maria's separate return: %v", err)
	}
	wages := func(r *calc.Result) int64 { v, _ := line(r, "f1040", "1a"); return v }
	if wages(rt)+wages(rs) != wages(joint) {
		t.Errorf("wages %d + %d != %d", wages(rt), wages(rs), wages(joint))
	}
	withheld := func(r *calc.Result) int64 { v, _ := line(r, "f1040", "25d"); return v }
	if withheld(rt)+withheld(rs) != withheld(joint) {
		t.Errorf("withholding %d + %d != %d", withheld(rt), withheld(rs), withheld(joint))
	}

	// Another split: Sofia goes on Maria's return.
	other := wp.SeparateReturns(map[string]string{"d-sofia": model.PersonSpouse})
	if len(other.Taxpayer.Dependents) != 1 || len(other.Spouse.Dependents) != 1 || other.Spouse.Dependents[0].Name != "Sofia" {
		t.Errorf("Sofia on Maria's return: %+v / %+v", other.Taxpayer.Dependents, other.Spouse.Dependents)
	}
	if _, err := calc.Compute(other.Spouse); err != nil {
		t.Errorf("Maria with Sofia: %v", err)
	}
}

// TestFilingSeparately: a couple that files separately prints the taxpayer's
// return, with the taxpayer's share of joint items; the spouse's own items are
// on the spouse's return.
func TestFilingSeparately(t *testing.T) {
	h := ferrante()
	h.sections[model.SectionProfile] = strings.Replace(h.sections[model.SectionProfile], `"filingStatus": "mfj"`, `"filingStatus": "mfs"`, 1)
	wp, res := figure(t, h.yearData(t))
	in := wp.Input
	if in.FilingStatus != "mfs" || len(in.W2s) != 1 || in.W2s[0].Employer != "Brightline Logistics" {
		t.Fatalf("separate return: %s %+v", in.FilingStatus, in.W2s)
	}
	if in.Interest[0].Interest.Cents != 107194 { // half of 2,143.88
		t.Errorf("half the joint interest: %d", in.Interest[0].Interest.Cents)
	}
	wantLine(t, res, "f1040", "1a", 152000)
	if wp.Separate == nil || wp.Separate.Spouse.W2s[0].Employer != "Lakeview School District" {
		t.Errorf("the spouse's separate return is missing")
	}
	// Oregon is not a community property state; Washington is.
	if hasIssue(wp, "P09") != nil {
		t.Errorf("P09 in Oregon")
	}
	h.sections[model.SectionProfile] = strings.Replace(h.sections[model.SectionProfile], `"state":"OR"`, `"state":"WA"`, 1)
	wp, _ = figure(t, h.yearData(t))
	if is := hasIssue(wp, "P09"); is == nil || !strings.Contains(is.Message, "Washington") {
		t.Errorf("P09: %s", dump(wp.Issues))
	}
}

// TestSpouseItemsOnSingleReturn: a spouse's document on a return that isn't
// joint or separate is left out and reported.
func TestSpouseItemsOnSingleReturn(t *testing.T) {
	h := ferrante()
	h.sections[model.SectionProfile] = strings.Replace(h.sections[model.SectionProfile], `"filingStatus": "mfj"`, `"filingStatus": "single"`, 1)
	wp, res := figure(t, h.yearData(t))
	if wp.Input.FilingStatus != "single" || wp.Input.Spouse != nil {
		t.Fatalf("single return with a spouse: %+v", wp.Input.Spouse)
	}
	wantLine(t, res, "f1040", "1a", 152000)
	n := 0
	for _, is := range wp.Issues {
		if is.Code == "W02" {
			n++
		}
	}
	if n != 2 { // Maria's W-2 and her 1099-R
		t.Errorf("W02 issues: %d: %s", n, dump(wp.Issues))
	}
	if wp.Separate != nil {
		t.Errorf("separate returns on a single return")
	}
	// Joint documents count in full on the taxpayer's return.
	if wp.Input.Interest[0].Interest.Cents != 214388 {
		t.Errorf("joint interest on a single return: %d", wp.Input.Interest[0].Interest.Cents)
	}
	// Maria's boxes name no line and say why.
	for _, bx := range []*BoxDestination{findBox(wp.Resolve(res), docMariaW2, "box1"), findBox(wp.Boxes, docMariaIRA, "box4")} {
		if bx == nil || bx.Used || bx.Form != "" || bx.Adds != 0 || bx.Why != "It is Maria's, and this return isn't a joint or separate return, so it is left out." {
			t.Errorf("Maria's box on a single return: %+v", bx)
		}
	}
}

// ferranteSeparately is the Ferrante household filing separately: the
// return is Harold's, with his share of the joint items.
func ferranteSeparately() household {
	h := ferrante()
	h.sections[model.SectionProfile] = strings.Replace(h.sections[model.SectionProfile], `"filingStatus": "mfj"`, `"filingStatus": "mfs"`, 1)
	return h
}

// TestSeparateReturnLastYear: last year's carryovers and the refund applied
// to this year are the filer's own numbers, in full on a return filed
// separately; on a joint return only the comparison splits them half each.
func TestSeparateReturnLastYear(t *testing.T) {
	prior := `{"agi":23100000,"totalTax":2860000,"fullYearReturn":true,"itemized":false,
		"shortTermLossCarryover":-1000000,"longTermLossCarryover":0,"charityCarryovers":[],"iraBasis":[]}`
	estimates := `{"payments":[],"appliedFromPriorYear":80000}`

	h := ferrante()
	h.sections[model.SectionPrior], h.sections[model.SectionEstimates] = prior, estimates
	wp, res := figure(t, h.yearData(t))
	wantLine(t, res, "f1040sd", "6", -10000)
	wantLine(t, res, "f1040", "26", 800)
	tp, sp := wp.Separate.Taxpayer, wp.Separate.Spouse
	if tp.CapitalGains.ShortTermCarryover.Cents != 500000 || sp.CapitalGains.ShortTermCarryover.Cents != 500000 {
		t.Errorf("the comparison's carryover halves: %d / %d", tp.CapitalGains.ShortTermCarryover.Cents, sp.CapitalGains.ShortTermCarryover.Cents)
	}
	if tp.Payments.Estimated.Cents != 40000 || sp.Payments.Estimated.Cents != 40000 {
		t.Errorf("the comparison's applied refund halves: %d / %d", tp.Payments.Estimated.Cents, sp.Payments.Estimated.Cents)
	}

	h = ferranteSeparately()
	h.sections[model.SectionPrior], h.sections[model.SectionEstimates] = prior, estimates
	wp, res = figure(t, h.yearData(t))
	wantLine(t, res, "f1040sd", "6", -10000)
	wantLine(t, res, "f1040", "26", 800)
	if s := wp.Sources["prior:shortTermLossCarryover"]; s.Cents != 1000000 || s.Note != "" {
		t.Errorf("carryover source on the separate return: %+v", s)
	}
	for _, bx := range wp.Resolve(res) {
		switch {
		case bx.Section == model.SectionPrior && bx.Field == "shortTermLossCarryover":
			if bx.Adds != -1000000 || !bx.Used {
				t.Errorf("carryover box: %+v", bx)
			}
		case bx.Section == model.SectionEstimates && bx.Field == "appliedFromPriorYear":
			if bx.Adds != 80000 || !bx.Used || bx.Line != "26" {
				t.Errorf("applied refund box: %+v", bx)
			}
		}
	}
}

// TestFilingSeparatelyShares: on a return filed separately each joint amount
// is listed with the share the return keeps, so the lines tie out, and the
// spouse's own amounts say they belong on the spouse's return.
func TestFilingSeparatelyShares(t *testing.T) {
	wp, res := figure(t, ferranteSeparately().yearData(t))
	if s := wp.Sources["doc:103:int.box1"]; s.Cents != 107194 || s.Note != "Half of $2,144, the share on this separate return." {
		t.Errorf("joint interest source: %+v", s)
	}
	if s := wp.Sources["doc:105:box1"]; s.Cents != 420000 {
		t.Errorf("joint mortgage source: %+v", s)
	}
	for _, view := range []struct {
		name  string
		boxes []BoxDestination
	}{{"boxes", wp.Boxes}, {"resolved", wp.Resolve(res)}} {
		if bx := findBox(view.boxes, docMeridian, "int.box1"); bx == nil || bx.Adds != 107194 || bx.Cents != 214388 || !bx.Used {
			t.Errorf("%s: joint interest box: %+v", view.name, bx)
		}
		for _, f := range []struct {
			doc   int64
			field string
		}{{docMariaW2, "box1"}, {docMariaW2, "box2"}, {docMariaIRA, "box1"}} {
			if bx := findBox(view.boxes, f.doc, f.field); bx == nil || bx.Used || bx.Adds != 0 || bx.Form != "" || bx.Line != "" || bx.Path != "" ||
				bx.Why != "It belongs on Maria's separate return." {
				t.Errorf("%s: Maria's %d %s: %+v", view.name, f.doc, f.field, bx)
			}
		}
		if bx := findSectionBox(view.boxes, model.SectionAdjustments, "educator.0.amount"); bx == nil || bx.Used || bx.Form != "" || bx.Why != "It belongs on Maria's separate return." {
			t.Errorf("%s: Maria's educator costs: %+v", view.name, bx)
		}
	}
	// The interest line holds Harold's half: line 2b = 1,072 + 403 (half of box 3).
	wantLine(t, res, "f1040", "2b", 1475)
}

// TestWholeShares: a joint item that is all one spouse's (a share of 100% or
// close to 0%) goes whole on that spouse's separate return and is nothing on
// the other's, so the two separate returns never count it twice.
func TestWholeShares(t *testing.T) {
	for _, c := range []struct {
		share            string
		tpInterest, spIn int64 // the joint account's interest on each separate return (-1: not listed)
		tpTax, spTax     int64 // real estate tax not on a Form 1098
	}{
		{"100", 214388, -1, 900000, 0},
		{"99", 212244, 2144, 891000, 9000},
		{"0.001", -1, 214388, 0, 900000},
	} {
		h := ferrante()
		for i := range h.docs {
			if h.docs[i].id == docMeridian {
				h.docs[i].body = strings.Replace(h.docs[i].body, `"status":"paper",`, `"status":"paper","taxpayerShare":`+c.share+`,`, 1)
			}
		}
		h.sections[model.SectionItemized] = `{"realEstateTax":900000,"taxpayerShare":` + c.share + `}`
		wp, _ := figure(t, h.yearData(t))
		tp, sp := wp.Separate.Taxpayer, wp.Separate.Spouse
		interest := func(in calc.Input) int64 {
			for _, x := range in.Interest {
				if x.Payer == wp.Input.Interest[0].Payer {
					return x.Interest.Cents
				}
			}
			return -1
		}
		if got := interest(tp); got != c.tpInterest {
			t.Errorf("share %s: Harold's interest %d, want %d", c.share, got, c.tpInterest)
		}
		if got := interest(sp); got != c.spIn {
			t.Errorf("share %s: Maria's interest %d, want %d", c.share, got, c.spIn)
		}
		// The lender's property tax (Form 1098) stays half each; the tax typed
		// in Details follows the share.
		if got := tp.Itemized.RealEstateTax.Cents - 212500; got != c.tpTax {
			t.Errorf("share %s: Harold's real estate tax %d, want %d", c.share, got, c.tpTax)
		}
		if got := sp.Itemized.RealEstateTax.Cents - 212500; got != c.spTax {
			t.Errorf("share %s: Maria's real estate tax %d, want %d", c.share, got, c.spTax)
		}
		// Nothing is counted twice: each split adds back to the joint return.
		if got, want := tp.Itemized.RealEstateTax.Cents+sp.Itemized.RealEstateTax.Cents, wp.Input.Itemized.RealEstateTax.Cents; got != want {
			t.Errorf("share %s: real estate tax adds to %d, want %d", c.share, got, want)
		}
		if _, err := calc.Compute(sp); err != nil {
			t.Errorf("share %s: Maria's separate return: %v", c.share, err)
		}
	}
}

// TestSeparateComparisonNotes: a joint return in a community property state
// warns, on the comparison, that the state's rules aren't covered; Form 2441
// of each separate return gets the other spouse's earned income.
func TestSeparateComparisonNotes(t *testing.T) {
	h := ferrante()
	h.sections[model.SectionProfile] = strings.Replace(h.sections[model.SectionProfile], `"state":"OR"`, `"state":"WA"`, 1)
	wp, _ := figure(t, h.yearData(t))
	if hasIssue(wp, "P09") != nil {
		t.Errorf("P09 on a joint return")
	}
	found := false
	for _, n := range wp.Separate.Notes {
		if strings.HasPrefix(n.Message, "In Washington, separate returns split income by state rules that SerieX doesn't cover.") {
			found = true
		}
	}
	if !found {
		t.Errorf("no community property note on the comparison: %s", dump(wp.Separate.Notes))
	}
	if c := wp.Separate.Taxpayer.CreditForms.ChildCare.SpouseEarnedIncome.Cents; c != 6288000 {
		t.Errorf("Harold's separate return: Maria's earned income %d", c)
	}
	if c := wp.Separate.Spouse.CreditForms.ChildCare.SpouseEarnedIncome.Cents; c != 15200000 {
		t.Errorf("Maria's separate return: Harold's earned income %d", c)
	}
}

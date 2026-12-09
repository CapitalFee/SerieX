package engine

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"seriextax/internal/store"
)

// More households of the kinds final-ux names (a freelancer, retirees, a
// return with the alternative minimum tax, a head of household with the
// earned income credit), saved through the real store with the model's
// validator, like the Ferrantes.

type fixtureDoc struct{ kind, label, owner, data string }

type fixture struct {
	name     string
	year     int
	people   string
	sections map[string]string
	docs     []fixtureDoc
}

// save creates the household and saves its sections and documents.
func (f fixture) save(t testing.TB, mgr *store.Manager) *store.Household {
	t.Helper()
	ctx := context.Background()
	id, err := mgr.Create(ctx, f.name, f.year, "return")
	if err != nil {
		t.Fatal(err)
	}
	h, err := mgr.Open(id)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := h.PutSection(ctx, 0, "people", 0, json.RawMessage(f.people)); err != nil {
		t.Fatalf("%s people: %v", f.name, err)
	}
	for name, data := range f.sections {
		if _, err := h.PutSection(ctx, f.year, name, 0, json.RawMessage(data)); err != nil {
			t.Fatalf("%s section %s: %v", f.name, name, err)
		}
	}
	for _, d := range f.docs {
		if _, err := h.AddDocument(ctx, f.year, d.kind, d.label, d.owner, json.RawMessage(d.data)); err != nil {
			t.Fatalf("%s document %s: %v", f.name, d.label, err)
		}
	}
	return h
}

const fixtureAddress = `"address":{"street":"1 Main St","apt":"","city":"Seattle","state":"WA","zip":"98101","country":"","province":"","postalCode":""}`

// freelancer: a single designer with Schedule C income on a 1099-NEC, a
// 1099-K and income on no form, and estimated payments.
var freelancer = fixture{
	name: "Park household", year: 2026,
	people: `{"taxpayer":{"firstName":"Lee","lastName":"Park","birthDate":"1988-04-02","idKind":"ssn"},"dependents":[]}`,
	sections: map[string]string{
		"profile": `{"married":false,"filingStatus":"single",` + fixtureAddress + `,"digitalAssets":false,"deduction":"auto"}`,
		"business": `{"businesses":[{"id":"b1","owner":"taxpayer","name":"Park Design","description":"Graphic design","code":"541430",
			"accountingMethod":"cash","materiallyParticipated":true,"grossReceipts":1000000,
			"expenses":{"supplies":120000,"office":80000,"advertising":50000},"otherExpenses":[],"vehicles":[]}]}`,
		"estimates": `{"payments":[{"date":"2026-04-15","amount":200000,"status":"paid","paidBy":"taxpayer"},
			{"date":"2026-06-15","amount":200000,"status":"paid","paidBy":"taxpayer"}]}`,
	},
	docs: []fixtureDoc{
		{"1099nec", "1099-NEC Acme", "taxpayer", `{"status":"paper","issuerName":"Acme Corp","issuerTin":"91-1111111","box1":4000000,"reportAs":"business","businessId":"b1"}`},
		{"1099k", "1099-K PayFast", "taxpayer", `{"status":"paper","issuerName":"PayFast","issuerTin":"91-2222222","box1a":1200000,"reportAs":"business","businessId":"b1"}`},
	},
}

// retirees: a married couple over 73 with Social Security, an IRA payout
// with tax withheld, interest, and itemized deductions.
var retirees = fixture{
	name: "Ames household", year: 2026,
	people: `{"taxpayer":{"firstName":"Walt","lastName":"Ames","birthDate":"1952-02-10","idKind":"ssn"},
		"spouse":{"firstName":"June","lastName":"Ames","birthDate":"1953-06-30","idKind":"ssn"},"dependents":[]}`,
	sections: map[string]string{
		"profile":  `{"married":true,"filingStatus":"mfj",` + fixtureAddress + `,"digitalAssets":false,"deduction":"auto"}`,
		"itemized": `{"stateIncomeTax":700000,"other":[]}`,
		"charity":  `{"gifts":[{"id":"g1","organization":"Red Cross","date":"2026-05-01","kind":"cash","amount":1600000}]}`,
	},
	docs: []fixtureDoc{
		{"ssa1099", "SSA-1099 Walt", "taxpayer", `{"status":"paper","box3":3000000,"box5":3000000}`},
		{"ssa1099", "SSA-1099 June", "spouse", `{"status":"paper","box3":2000000,"box5":2000000}`},
		{"1099r", "1099-R Harbor IRA", "taxpayer", `{"status":"paper","issuerName":"Harbor Funds","issuerTin":"91-3333333",
			"box1":4000000,"box2a":4000000,"box4":400000,"box7":["7"],"iraSepSimple":true}`},
		{"1099int", "1099-INT Harbor Bank", "joint", `{"status":"paper","issuerName":"Harbor Bank","box1":300000}`},
		{"1098", "1098 Harbor Bank", "joint", `{"status":"paper","issuerName":"Harbor Bank","box1":1400000,"propertyTax":900000}`},
	},
}

// amt: a single filer with private activity bond interest, so the
// alternative minimum tax applies.
var amt = fixture{
	name: "Vance household", year: 2026,
	people: `{"taxpayer":{"firstName":"Ada","lastName":"Vance","birthDate":"1975-01-15","idKind":"ssn"},"dependents":[]}`,
	sections: map[string]string{
		"profile": `{"married":false,"filingStatus":"single",` + fixtureAddress + `,"digitalAssets":false,"deduction":"auto"}`,
	},
	docs: []fixtureDoc{
		{"w2", "W-2 Northwind", "taxpayer", `{"status":"paper","issuerName":"Northwind","issuerTin":"91-4444444",
			"box1":20000000,"box2":3500000,"box3":18450000,"box4":1143900,"box5":20000000,"box6":290000}`},
		{"1099int", "1099-INT Muni Fund", "taxpayer", `{"status":"paper","issuerName":"Muni Fund","box8":30000000,"box9":30000000}`},
	},
}

// headOfHousehold: a single parent with one child, the earned income credit
// and the additional child tax credit.
var headOfHousehold = fixture{
	name: "Diaz household", year: 2026,
	people: `{"taxpayer":{"firstName":"Rosa","lastName":"Diaz","birthDate":"1992-08-08","idKind":"ssn"},
		"dependents":[{"id":"mia","firstName":"Mia","lastName":"Diaz","birthDate":"2018-03-03","idKind":"ssn","relationship":"daughter","citizenship":"usCitizen"}]}`,
	sections: map[string]string{
		"profile": `{"married":false,"filingStatus":"hoh","qualifyingPerson":"mia",` + fixtureAddress + `,
			"dependents":[{"person":"mia","monthsLivedWithYou":12,"livedInUs":true}],"digitalAssets":false,"mainHomeInUs":true,"deduction":"auto"}`,
	},
	docs: []fixtureDoc{
		{"w2", "W-2 Corner Market", "taxpayer", `{"status":"paper","issuerName":"Corner Market","issuerTin":"91-5555555",
			"box1":3100000,"box2":90000,"box3":3100000,"box4":192200,"box5":3100000,"box6":44950}`},
	},
}

// summaryAddsUp checks that the plain summary's rows add up, row by row.
func summaryAddsUp(t *testing.T, name string, res *YearResult) map[string]SummaryRow {
	t.Helper()
	rows := map[string]SummaryRow{}
	for _, r := range res.Summary {
		rows[r.ID] = r
	}
	if rows["totalIncome"].Amount-rows["adjustments"].Amount != rows["agi"].Amount {
		t.Errorf("%s: total income − adjustments ≠ AGI", name)
	}
	if rows["tax"].Amount-rows["credits"].Amount+rows["otherTaxes"].Amount != rows["totalTax"].Amount {
		t.Errorf("%s: tax %d − credits %d + other taxes %d ≠ total tax %d", name, rows["tax"].Amount, rows["credits"].Amount,
			rows["otherTaxes"].Amount, rows["totalTax"].Amount)
	}
	diff := rows["paid"].Amount - rows["totalTax"].Amount
	if (diff > 0 && rows["result"].Amount != diff) || (diff < 0 && rows["result"].Amount != -diff) {
		t.Errorf("%s: paid %d − total tax %d vs result %+v", name, rows["paid"].Amount, rows["totalTax"].Amount, rows["result"])
	}
	return rows
}

// numbersAddUp checks that each group of "Your numbers" adds up to its total
// (the rows shown only to compare left out), and that the deduction group is
// line 14 of the return.
func numbersAddUp(t *testing.T, name string, res *YearResult) map[string]NumberGroup {
	t.Helper()
	groups := map[string]NumberGroup{}
	for _, g := range res.Numbers {
		groups[g.ID] = g
		var sum int64
		for _, r := range g.Rows {
			if !r.Compare {
				sum += r.Amount
			}
		}
		if sum != g.Total {
			t.Errorf("%s: Your numbers %s rows add up to %d, the total is %d: %+v", name, g.ID, sum, g.Total, g.Rows)
		}
	}
	if d, ok := groups["deduction"]; !ok || d.Total != line(t, res, "f1040:14").Value {
		t.Errorf("%s: Your numbers deduction %+v, line 14 %d", name, d, line(t, res, "f1040:14").Value)
	}
	return groups
}

// traceHas checks that a line's trace holds every source key given.
func traceHas(t *testing.T, name string, res *YearResult, ref, family string, srcs ...string) {
	t.Helper()
	ln := line(t, res, ref)
	have := map[string]bool{}
	for _, s := range ln.Trace {
		have[s] = true
		if _, ok := res.Sources[s]; !ok {
			t.Errorf("%s %s: trace key %s is not in sources", name, ref, s)
		}
	}
	for _, s := range srcs {
		if !have[s] {
			t.Errorf("%s %s: trace %v lacks %s", name, ref, ln.Trace, s)
		}
	}
	if len(ln.Trace) == 0 {
		t.Errorf("%s %s (%d): no trace", name, ref, ln.Value)
	}
	if family != "" && ln.Family != family {
		t.Errorf("%s %s: family %q, want %q", name, ref, ln.Family, family)
	}
}

// TestTracesReachTheDocuments follows key lines of five households down to
// the document boxes and Details answers (final-ux 4.1 rule 6), through
// formulas written only in words, per-person forms, worksheets and lump
// amounts.
func TestTracesReachTheDocuments(t *testing.T) {
	mgr := newStore(t)
	e := newEngine(mgr)
	ctx := context.Background()
	figure := func(f fixture) (*store.Household, *YearResult) {
		t.Helper()
		h := f.save(t, mgr)
		res, err := e.Year(ctx, h, f.year, nil)
		if err != nil {
			t.Fatalf("%s: %v", f.name, err)
		}
		return h, res
	}
	doc := func(h *store.Household, label, field string) string {
		return fmt.Sprintf("doc:%d:%s", docID(t, h, 2026, label), field)
	}

	// Ferrante: educator costs and the cash gifts of line 12f
	fh := newFerrante(t, mgr)
	fr, err := e.Year(ctx, fh, 2026, nil)
	if err != nil {
		t.Fatal(err)
	}
	traceHas(t, "Ferrante", fr, "f1040:10", FamilyOther, "section:adjustments:educator.0.amount")
	traceHas(t, "Ferrante", fr, "f1040:12f", FamilyOther, "section:charity:gifts.0.amount", "section:charity:gifts.1.amount")
	if tr := line(t, fr, "f1040:12f").Trace; len(tr) != 2 {
		t.Errorf("12f counts only the cash gifts: %v", tr)
	}
	summaryAddsUp(t, "Ferrante", fr)
	numbersAddUp(t, "Ferrante", fr)

	// freelancer: Schedule C reaches Form 1040 through Schedule 1, Schedule
	// SE and Form 8995, whose formulas name lines only in words
	ph, pr := figure(freelancer)
	nec, k := doc(ph, "1099-NEC Acme", "box1"), doc(ph, "1099-K PayFast", "box1a")
	for _, ref := range []string{"f1040:8", "f1040s1:3", "f1040:10", "f1040:23", "f1040:13b", "f1040s2:4", "f1040sse@taxpayer:12"} {
		traceHas(t, "Park", pr, ref, "", nec, k, "section:business:businesses.0.grossReceipts")
	}
	summaryAddsUp(t, "Park", pr)
	numbersAddUp(t, "Park", pr)

	// retirees: taxable Social Security through its worksheet; itemized
	// deductions through Schedule A
	rh, rr := figure(retirees)
	walt, june := doc(rh, "SSA-1099 Walt", "box5"), doc(rh, "SSA-1099 June", "box5")
	traceHas(t, "Ames", rr, "f1040:6b", FamilyRetirement, walt, june)
	for _, ws := range rr.Worksheets {
		if ws.ID != "ssb" {
			continue
		}
		for _, ln := range ws.Lines {
			// lines 8 and 10 are fixed amounts for the filing status
			if ln.Value != 0 && ln.Key != "ws.ssb.8" && ln.Key != "ws.ssb.10" && len(ln.Trace) == 0 {
				t.Errorf("Ames %s (%d) has no trace", ln.Ref, ln.Value)
			}
		}
	}
	traceHas(t, "Ames", rr, "f1040:12e", FamilyOther, doc(rh, "1098 Harbor Bank", "box1"), doc(rh, "1098 Harbor Bank", "propertyTax"),
		"section:itemized:stateIncomeTax", "section:charity:gifts.0.amount")
	if ln := line(t, rr, "f1040:12e"); containsString(ln.Trace, walt) {
		t.Errorf("itemized deductions trace to Social Security: %v", ln.Trace)
	}
	summaryAddsUp(t, "Ames", rr)
	numbersAddUp(t, "Ames", rr)

	// alternative minimum tax: line 17 traces to the private activity bond
	// interest, and the plain summary counts it in "Other taxes"
	vh, vr := figure(amt)
	traceHas(t, "Vance", vr, "f1040:17", FamilyOther, doc(vh, "1099-INT Muni Fund", "box9"))
	rows := summaryAddsUp(t, "Vance", vr)
	l17 := line(t, vr, "f1040:17").Value
	if l17 == 0 || rows["otherTaxes"].Amount != l17 || rows["otherTaxes"].Tag != "17" || rows["otherTaxes"].Line != "f1040:17" ||
		!strings.Contains(rows["otherTaxes"].Words, "alternative minimum tax") {
		t.Errorf("Vance other taxes row %+v, line 17 %d", rows["otherTaxes"], l17)
	}
	groups := numbersAddUp(t, "Vance", vr)
	if g := groups["otherTaxes"]; g.Total != l17 || len(g.Rows) != 1 || g.Rows[0].Line != "f1040:17" || g.Rows[0].Label != "Alternative minimum tax" {
		t.Errorf("Vance Your numbers other taxes %+v", g)
	}
	if vr.Totals.AdditionalTax != l17 {
		t.Errorf("totals additionalTax %d, line 17 %d", vr.Totals.AdditionalTax, l17)
	}

	// head of household: the earned income credit and the additional child
	// tax credit trace to the wages
	dh, dr := figure(headOfHousehold)
	wages := doc(dh, "W-2 Corner Market", "box1")
	traceHas(t, "Diaz", dr, "f1040:27a", FamilyOther, wages)
	traceHas(t, "Diaz", dr, "f1040:28", FamilyOther, wages)
	summaryAddsUp(t, "Diaz", dr)
	g := numbersAddUp(t, "Diaz", dr)
	// refundable credits are payments (line 32c), counted once
	if g["payments"].Total != dr.Totals.Payments || g["credits"].Total != line(t, dr, "f1040:21").Value {
		t.Errorf("Diaz credits %+v payments %+v", g["credits"], g["payments"])
	}
	// Schedule EIC is in the return with its name, and in All forms
	var sei *FormView
	for i := range dr.Forms {
		if dr.Forms[i].ID == "f1040sei" {
			sei = &dr.Forms[i]
		}
	}
	if sei == nil || sei.Tab != "Schedule EIC" || sei.Why == "" || sei.File != "return" {
		t.Errorf("Schedule EIC view %+v", sei)
	}
	found := false
	for _, s := range dr.AllForms {
		if s.ID == "f1040sei" && s.State == "included" {
			found = true
		}
	}
	if !found {
		t.Errorf("Schedule EIC is missing from All forms")
	}
	// worksheet titles are words, never raw ids
	for _, res := range []*YearResult{fr, pr, rr, vr, dr} {
		for _, ws := range res.Worksheets {
			if strings.HasPrefix(ws.Title, "Worksheet ") {
				t.Errorf("worksheet %s has no title: %q", ws.ID, ws.Title)
			}
		}
		for _, f := range res.Forms {
			want := "return"
			if f.ID == "f1040v" || f.ID == "f1040es" {
				want = "payments"
			}
			if f.File != want {
				t.Errorf("%s file %q, want %q", f.ID, f.File, want)
			}
		}
	}
}

// TestHowTaxIsFigured: line 16's "How it is figured" (final-ux 3.6).
func TestHowTaxIsFigured(t *testing.T) {
	mgr := newStore(t)
	e := newEngine(mgr)
	ctx := context.Background()
	fr, err := e.Year(ctx, newFerrante(t, mgr), 2026, nil)
	if err != nil {
		t.Fatal(err)
	}
	ex := line(t, fr, "f1040:16").Explain
	ws := func(k string) int64 {
		for _, w := range fr.Worksheets {
			for _, l := range w.Lines {
				if l.Key == k {
					return l.Value
				}
			}
		}
		return 0
	}
	want := fmt.Sprintf("Regular rates on %s = %s; 15%% on %s of qualified dividends and long-term gains = %s; total %s. "+
		"Taxable income is $100,000 or more, so the Tax Computation Worksheet is used.",
		money(ws("ws.qdcg.5")), money(ws("ws.qdcg.22")), money(ws("ws.qdcg.17")), money(ws("ws.qdcg.18")), money(ws("ws.qdcg.23")))
	if ex.How != want || ex.Sheet != "qdcg" {
		t.Errorf("Ferrante line 16:\n got %q\nwant %q", ex.How, want)
	}
	pr, err := e.Year(ctx, freelancer.save(t, mgr), 2026, nil)
	if err != nil {
		t.Fatal(err)
	}
	ti := line(t, pr, "f1040:15").Value
	want = fmt.Sprintf("From the Tax Table: the row for taxable income of at least %s but less than %s.", money(ti/50*50), money(ti/50*50+50))
	if got := line(t, pr, "f1040:16").Explain.How; got != want {
		t.Errorf("Park line 16: %q, want %q", got, want)
	}
	if from, to := taxTableRow(2990); from != 2975 || to != 3000 {
		t.Errorf("row of 2,990: %d to %d", from, to)
	}
}

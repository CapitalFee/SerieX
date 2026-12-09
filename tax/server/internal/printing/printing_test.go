package printing

import (
	"encoding/json"
	"errors"
	"os"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"seriextax/internal/apperr"
	"seriextax/internal/engine"
	"seriextax/internal/identity"
	"seriextax/internal/model"
)

// The Print and file step of the Ferrante household: the package, the checks,
// the files and their names, identity numbers, vouchers, plan copies, the
// saved-copies log, filing and reopening. Every file is a real PDF read back
// with poppler.

// TestPackage2026 is the step on Nov 1, 2026, with Harold's W-2 still an
// estimate and the 2026 IRS forms still drafts.
func TestPackage2026(t *testing.T) {
	f := newFixture(t, nov1)
	pk, err := f.p.Package(f.ctx, f.h, 2026, "", 0)
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, fm := range pk.Forms {
		ids = append(ids, fm.ID)
		if !fm.Required || fm.Why == "" || !fm.Draft || fm.StandIn || fm.Pages < 1 {
			t.Errorf("form %+v", fm)
		}
	}
	if got := strings.Join(ids, " "); got != "f1040 f1040s1 f1040sb f1040sd f1040s8" {
		t.Errorf("forms in order: %s", got)
	}
	checks := map[string]engine.PrintCheck{}
	for _, c := range pk.Checks {
		checks[c.ID] = c
	}
	for id, ok := range map[string]bool{"finalForms": false, "nothingToFix": false, "questions": false, "estimates": false,
		"notPlan": true, "people": true, "fits": true, "identity": true} {
		if c, found := checks[id]; !found || c.OK != ok {
			t.Errorf("check %s: %+v", id, c)
		}
	}
	if !strings.Contains(checks["estimates"].Words, "Harold's W-2 is an estimate") || checks["estimates"].Fix == nil || checks["estimates"].Fix.Kind != "document" {
		t.Errorf("estimates check %+v", checks["estimates"])
	}
	if !strings.HasPrefix(checks["finalForms"].Words, "Final 2026 IRS forms: not out yet") {
		t.Errorf("final forms %q", checks["finalForms"].Words)
	}
	if pk.FinalReady || pk.ToDo != countFailed(pk.Checks) || pk.ToDo < 4 {
		t.Errorf("final ready %v, to do %d", pk.FinalReady, pk.ToDo)
	}
	files := map[string]engine.PrintFile{}
	for _, fl := range pk.Files {
		files[fl.ID] = fl
	}
	if fl := files["irs"]; fl.FileName != "Ferrante household 2026 Form 1040 DRAFT 2026-11-01.pdf" || fl.Pages != 9 || !fl.Needed ||
		!strings.Contains(fl.Contents, "Form 1040 · Schedule 1 (01) · Schedule B (08) · Schedule D (12) · Schedule 8812 (47)") {
		t.Errorf("irs file %+v", fl)
	}
	if fl := files["yours"]; fl.FileName != "Ferrante household 2026 your copy DRAFT 2026-11-01.pdf" || fl.Pages <= files["irs"].Pages {
		t.Errorf("your copy %+v", fl)
	}
	if fl := files["payments"]; fl.Needed || !strings.Contains(fl.Words, "none needed (a refund)") ||
		!strings.Contains(fl.Words, "Waiting for the 2027 Form 1040-ES; the IRS usually posts it in January.") {
		t.Errorf("payments %+v", fl)
	}
	if fl := files["report"]; fl.Needed {
		t.Errorf("report without a plan %+v", fl)
	}
	var file engine.DueDate
	for _, d := range pk.Dates {
		if d.Kind == "file" {
			file = d
		}
	}
	if file.Date != "2027-04-15" || file.Status != "draft" || !strings.Contains(file.Words, "Apr 15, 2027 · 165 days left") ||
		!strings.Contains(file.Words, "the date is from the 2026 Form 4868, IRS draft") {
		t.Errorf("filing date %+v", file)
	}
	if v := pk.Vouchers; v == nil || v.FormOut || v.NextYear != 2027 || len(v.Next) != 4 {
		t.Errorf("vouchers %+v", pk.Vouchers)
	}
	var keys []string
	for _, a := range pk.Identity {
		keys = append(keys, a.Key)
	}
	if got := strings.Join(keys, " "); got != "ssn:taxpayer ssn:spouse ssn:leo ssn:sofia ipPin:taxpayer ipPin:spouse refund" {
		t.Errorf("identity rows %s", got)
	}
	if pk.Notice != noEfile || pk.Planning || pk.Message != "" || pk.Filed != nil || pk.Changed != nil {
		t.Errorf("package %+v", pk)
	}
	// The package only reads: nothing is saved.
	if pr := f.printSection(2026); len(pr.History) != 0 {
		t.Errorf("history %+v", pr.History)
	}
}

func countFailed(cs []engine.PrintCheck) int {
	n := 0
	for _, c := range cs {
		if !c.OK {
			n++
		}
	}
	return n
}

// printSection reads the year's print section as saved.
func (f *fixture) printSection(year int) model.Print {
	f.t.Helper()
	sec, err := f.h.Section(f.ctx, year, model.SectionPrint)
	if err != nil {
		f.t.Fatal(err)
	}
	var pr model.Print
	if len(sec.Data) > 0 && string(sec.Data) != "null" {
		if err := json.Unmarshal(sec.Data, &pr); err != nil {
			f.t.Fatal(err)
		}
	}
	return pr
}

// TestDraftFiles2026 saves every file of the 2026 return as a draft and reads
// the PDFs back.
func TestDraftFiles2026(t *testing.T) {
	requirePoppler(t)
	f := newFixture(t, nov1)
	irs, err := f.p.Save(f.ctx, f.h, 2026, engine.SaveRequest{File: "irs", Copy: "draft"})
	if err != nil {
		t.Fatal(err)
	}
	if irs.Name != "Ferrante household 2026 Form 1040 DRAFT 2026-11-01.pdf" || irs.Pages != 9 || pdfInfoPages(t, irs.PDF) != 9 || irs.Identity {
		t.Errorf("irs %s %d pages, identity %v", irs.Name, irs.Pages, irs.Identity)
	}
	text := pdfText(t, irs.PDF, 0, 0)
	for _, want := range []string{"Harold J", "Maria L", "1200 SE Lambert St", "Portland", "97202", "Leo", "Sofia", "Son", "Daughter",
		"Draft of Nov 1, 2026 · findings not checked yet"} {
		if !strings.Contains(text, want) {
			t.Errorf("IRS draft lacks %q", want)
		}
	}
	if strings.Contains(text, "Read me first") || strings.Contains(text, "Your copy") || strings.Contains(text, "NOT FOR FILING") {
		t.Error("the IRS file holds more than the forms, or the stamp's letters are in its text")
	}
	if n := strings.Count(text, "Draft of Nov 1, 2026"); n != 9 {
		t.Errorf("draft note on %d pages, want 9", n)
	}
	yours, err := f.p.Save(f.ctx, f.h, 2026, engine.SaveRequest{File: "yours", Copy: "draft"})
	if err != nil {
		t.Fatal(err)
	}
	if pdfInfoPages(t, yours.PDF) != yours.Pages {
		t.Errorf("your copy says %d pages", yours.Pages)
	}
	first := pdfText(t, yours.PDF, 1, 1)
	for _, want := range []string{"Read me first", "This page is not an IRS form: don't mail it.", "Check every page.",
		"Sign and date Form 1040, page 2, in ink. Both of you sign.",
		"Copy B of the W-2s from Brightline Logistics and Lakeview School District, and the 1099-R page of the Meridian Brokerage",
		"Form 1040, Schedule 1, Schedule B, Schedule D, Schedule 8812.", "Ogden, UT 84201-0002",
		"Address from the 2025 instructions; check it again when the 2026 instructions are published.",
		"File by Apr 15, 2027", "SerieX doesn't file electronically", "Page 1 of " + itoa(yours.Pages)} {
		if !strings.Contains(squeeze(first), squeeze(want)) {
			t.Errorf("Read me first lacks %q", want)
		}
	}
	all := pdfText(t, yours.PDF, 0, 0)
	if n := strings.Count(all, "Your copy · don't mail · Draft of Nov 1, 2026"); n != yours.Pages {
		t.Errorf("margin note on %d of %d pages", n, yours.Pages)
	}
	for _, want := range []string{"The worksheets behind your return", "Qualified Dividends and Capital Gain Tax Worksheet",
		"Every amount on your return, and where it came from", "W-2 · Brightline Logistics · box 1", "$152,000.00", "Tie-out"} {
		if !strings.Contains(all, want) {
			t.Errorf("Your copy lacks %q", want)
		}
	}
	if _, err := f.p.Save(f.ctx, f.h, 2026, engine.SaveRequest{File: "payments", Copy: "draft"}); err == nil {
		t.Error("a payments file with nothing to pay was made")
	} else if ae := apperr.As(err); ae == nil || ae.Code != apperr.CodeConflict || !strings.Contains(ae.Message, "none needed (a refund)") {
		t.Errorf("payments: %v", err)
	}
	ext, err := f.p.Save(f.ctx, f.h, 2026, engine.SaveRequest{File: "extension", Copy: "draft"})
	if err != nil {
		t.Fatal(err)
	}
	et := pdfText(t, ext.PDF, 0, 0)
	if ext.Pages != 1 || ext.Name != "Ferrante household 2026 Form 4868 extension DRAFT 2026-11-01.pdf" || !strings.Contains(et, "4868") ||
		!strings.Contains(et, "Harold J & Maria L Ferrante") || !strings.Contains(et, "1200 SE Lambert St") {
		t.Errorf("extension %s, %d pages:\n%s", ext.Name, ext.Pages, et)
	}
	// Each save is in the log, with the return's totals; a final copy of 2026
	// waits for the final forms.
	pr := f.printSection(2026)
	if len(pr.History) != 3 {
		t.Fatalf("history %+v", pr.History)
	}
	run, _ := f.eng.Prepare(f.ctx, f.h, 2026, nil)
	for _, r := range pr.History {
		if r.Copy != "draft" || r.ScenarioID != "" || int64(r.TotalTax) != run.Result.Totals.TotalTax*100 || int64(r.Refund) != run.Result.Totals.Overpaid*100 {
			t.Errorf("log row %+v", r)
		}
	}
	_, err = f.p.Save(f.ctx, f.h, 2026, engine.SaveRequest{File: "irs", Copy: "final"})
	if ae := apperr.As(err); ae == nil || ae.Status != 409 || ae.Field != "finalForms" {
		t.Errorf("final 2026: %v", err)
	}
}

func itoa(n int) string { return strconv.Itoa(n) }

// squeeze collapses runs of spaces and line breaks, for text that pdftotext
// wraps.
func squeeze(s string) string { return strings.Join(strings.Fields(s), " ") }

// TestFinalCopy2025 saves the final copies of the 2025 return with identity
// numbers typed in the save box, remembers them, saves again from what was
// remembered, and forgets them. No number ever reaches the household file.
func TestFinalCopy2025(t *testing.T) {
	requirePoppler(t)
	noFindings(t)
	f := newFixture2025(t, mar1)
	pk, err := f.p.Package(f.ctx, f.h, 2025, "", 0)
	if err != nil {
		t.Fatal(err)
	}
	if !pk.FinalReady || pk.ToDo != 0 {
		t.Fatalf("final not ready: %+v", pk.Checks)
	}
	irs, err := f.p.Save(f.ctx, f.h, 2025, engine.SaveRequest{File: "irs", Copy: "final", Identity: ferranteIdentity(), Remember: true})
	if err != nil {
		t.Fatal(err)
	}
	if irs.Name != "Ferrante household 2025 Form 1040 FINAL - mail to IRS.pdf" || !irs.Identity {
		t.Errorf("final irs %s identity %v", irs.Name, irs.Identity)
	}
	text := pdfText(t, irs.PDF, 0, 0)
	for _, want := range []string{"1 2 3 4 5 6 7 8 9", "2 3 4 5 6 7 8 9 0", "0 2 1 0 0 0 0 2 1", "4 4 0 0 - 0 5 1 2 - 3 4", "Logistics manager", "Teacher"} {
		if !strings.Contains(text, want) {
			t.Errorf("final copy lacks %q", want)
		}
	}
	if strings.Contains(text, "Draft") || strings.Contains(text, "Your copy") {
		t.Error("a final IRS copy has marks added to its pages")
	}
	// The numbers are remembered, encrypted, outside the household file.
	v, err := f.p.Remembered(f.ctx, f.h)
	if err != nil || !v.Remembered || len(v.People) != 4 || v.People[0].SSN != "•••-••-6789" || v.People[0].IPPinWords != "Remembered for 2026" ||
		v.Refund != "checking account ending 1234" {
		t.Fatalf("remembered %+v, %v", v, err)
	}
	if pr := f.printSection(2025); !pr.RememberIdentity {
		t.Error("the Remember box isn't kept")
	}
	f.noNumbersSaved()
	// A second final copy, without numbers in the request, prints the
	// remembered ones.
	yours, err := f.p.Save(f.ctx, f.h, 2025, engine.SaveRequest{File: "yours", Copy: "final"})
	if err != nil {
		t.Fatal(err)
	}
	yt := pdfText(t, yours.PDF, 0, 0)
	if yours.Name != "Ferrante household 2025 FINAL - your copy.pdf" || !yours.Identity || !strings.Contains(yt, "1 2 3 4 5 6 7 8 9") ||
		!strings.Contains(squeeze(yt), "Your refund of $695 comes by direct deposit to the checking account ending 1234.") {
		t.Errorf("your copy from remembered numbers: %s %v", yours.Name, yours.Identity)
	}
	// A draft shows only the last 4 digits of what is remembered.
	draft, err := f.p.Save(f.ctx, f.h, 2025, engine.SaveRequest{File: "irs", Copy: "draft"})
	if err != nil {
		t.Fatal(err)
	}
	dt := pdfText(t, draft.PDF, 0, 0)
	if strings.Contains(dt, "1 2 3 4 5 6 7 8 9") || !strings.Contains(dt, "X X X X X 6 7 8 9") || strings.Contains(dt, "0 2 1 0 0 0 0 2 1") ||
		strings.Contains(dt, "2 4 6 8 1 0") {
		t.Error("the draft prints more than the last 4 digits")
	}
	// Unticking "Remember" forgets them.
	if _, err := f.p.Save(f.ctx, f.h, 2025, engine.SaveRequest{File: "irs", Copy: "final", Identity: ferranteIdentity(), Remember: false}); err != nil {
		t.Fatal(err)
	}
	if v, _ := f.p.Remembered(f.ctx, f.h); v.Remembered {
		t.Error("numbers still remembered after unticking Remember")
	}
	if pr := f.printSection(2025); pr.RememberIdentity {
		t.Error("the Remember box is still on")
	}
	f.noNumbersSaved()
	// A final copy with no number at all leaves the boxes to write by hand.
	blank, err := f.p.Save(f.ctx, f.h, 2025, engine.SaveRequest{File: "irs", Copy: "final"})
	if err != nil {
		t.Fatal(err)
	}
	if bt := pdfText(t, blank.PDF, 0, 0); strings.Contains(bt, "6 7 8 9") || blank.Identity {
		t.Error("numbers printed without being typed or remembered")
	}
}

// noNumbersSaved checks that no identity number is in the household file.
func (f *fixture) noNumbersSaved() {
	f.t.Helper()
	raw := f.rawFiles()
	file, err := os.ReadFile(f.mgr.Path(f.h.ID))
	if err != nil {
		f.t.Fatal(err)
	}
	for _, n := range []string{"123456789", "123-45-6789", "234567890", "345678901", "456789012", "246810", "021000021", "4400-0512-34", "4400051234"} {
		if strings.Contains(raw, n) || strings.Contains(string(file), n) {
			f.t.Errorf("the household file holds %q", n)
		}
	}
}

// TestIdentityRefused checks the numbers of the save box before anything is
// printed or remembered: each refusal names its box and never repeats the
// number.
func TestIdentityRefused(t *testing.T) {
	noFindings(t)
	f := newFixture2025(t, mar1)
	cases := []struct {
		change func(id *model.Identity)
		field  string
	}{
		{func(id *model.Identity) { id.People[0].SSN = "666-12-3456" }, "identity.people.0.ssn"},
		{func(id *model.Identity) { id.People[1].SSN = id.People[0].SSN }, "identity.people.1.ssn"},
		{func(id *model.Identity) { id.People[2].IPPIN = "135790" }, "identity.people.2.ipPin"},
		{func(id *model.Identity) { id.People[3].Person = "rosa" }, "identity.people.3.person"},
		{func(id *model.Identity) { id.Refund.RoutingNumber = "021000022" }, "identity.refund.routingNumber"},
		{func(id *model.Identity) { id.Refund.AccountType = "" }, "identity.refund.accountType"},
		{func(id *model.Identity) { id.FormerSpouseSSN = "123-45-6789" }, "identity.formerSpouseSsn"},
	}
	for i, c := range cases {
		id := ferranteIdentity()
		c.change(id)
		_, err := f.p.Save(f.ctx, f.h, 2025, engine.SaveRequest{File: "irs", Copy: "final", Identity: id, Remember: true})
		ae := apperr.As(err)
		if ae == nil || ae.Status != 400 || ae.Field != c.field {
			t.Errorf("case %d: %v (field %q)", i, err, fieldOf(err))
			continue
		}
		if regexp.MustCompile(`\d{4,}`).MatchString(ae.Message) {
			t.Errorf("case %d: message repeats a number: %s", i, ae.Message)
		}
	}
	if v, _ := f.p.Remembered(f.ctx, f.h); v.Remembered {
		t.Error("a refused save remembered numbers")
	}
	if pr := f.printSection(2025); len(pr.History) != 0 {
		t.Errorf("a refused save is in the log: %+v", pr.History)
	}
	// Account numbers may have hyphens (decision 5).
	id := ferranteIdentity()
	id.Refund.AccountNumber = "12-345-6789"
	if _, err := f.p.Save(f.ctx, f.h, 2025, engine.SaveRequest{File: "irs", Copy: "final", Identity: id}); err != nil {
		t.Errorf("account with hyphens: %v", err)
	}
}

func fieldOf(err error) string {
	if ae := apperr.As(err); ae != nil {
		return ae.Field
	}
	return ""
}

// owing adds $60,000 of interest to the 2025 return, so the Ferrantes owe
// and next year's estimated tax is needed.
func (f *fixture) owing(year int) {
	f.t.Helper()
	if _, err := f.h.AddDocument(f.ctx, year, "1099int", "1099-INT Coastal Credit Union", "joint",
		json.RawMessage(`{"status":"paper","issuerName":"Coastal Credit Union","box1":6000000}`)); err != nil {
		f.t.Fatal(err)
	}
}

// TestPayments2025 is the Payments file of a return that owes: Form 1040-V and
// next year's Form 1040-ES vouchers (the 2026 form is out), only the vouchers
// still ahead, with the safe amount or amounts chosen.
func TestPayments2025(t *testing.T) {
	requirePoppler(t)
	noFindings(t)
	f := newFixture2025(t, mar1)
	f.owing(2025)
	pk, err := f.p.Package(f.ctx, f.h, 2025, "", 0)
	if err != nil {
		t.Fatal(err)
	}
	run, _ := f.eng.Prepare(f.ctx, f.h, 2025, nil)
	owed := run.Result.Totals.Owed
	if owed <= 0 {
		t.Fatalf("the household doesn't owe: %+v", run.Result.Totals)
	}
	v := pk.Vouchers
	if v == nil || !v.FormOut || v.NextYear != 2026 || len(v.Next) != 4 || len(v.ThisYear) != 0 || v.Choice != "safe" {
		t.Fatalf("vouchers %+v", v)
	}
	var safe []int64
	for _, r := range v.Next {
		if !r.Ahead || r.Amount <= 0 || r.Status != "final" {
			t.Errorf("2026 installment %+v", r)
		}
		safe = append(safe, r.Amount)
	}
	pay, err := f.p.Save(f.ctx, f.h, 2025, engine.SaveRequest{File: "payments", Copy: "final"})
	if err != nil {
		t.Fatal(err)
	}
	text := pdfText(t, pay.PDF, 0, 0)
	if pay.Name != "Ferrante household 2025 payment vouchers.pdf" || pay.Pages != 3 || pdfInfoPages(t, pay.PDF) != 3 {
		t.Errorf("payments %s, %d pages", pay.Name, pay.Pages)
	}
	for _, want := range []string{"1040-V", money(owed)[1:], "Harold J", "1200 SE Lambert St Unit 4", "1040-ES", num(safe[0]), num(safe[3])} {
		if !strings.Contains(text, want) {
			t.Errorf("payments lack %q", want)
		}
	}
	// Amounts you choose: one per voucher still ahead; a zero leaves the
	// voucher empty and its page out when the page has no other voucher.
	chosen, err := f.p.Save(f.ctx, f.h, 2025, engine.SaveRequest{File: "payments", Copy: "final",
		Vouchers: &engine.VoucherChoice{Kind: "chosen", Amounts: []int64{1000, 2000, 3000, 0}}})
	if err != nil {
		t.Fatal(err)
	}
	ct := pdfText(t, chosen.PDF, 0, 0)
	if chosen.Pages != 2 || !strings.Contains(ct, "3,000") || !strings.Contains(ct, "2,000") || !strings.Contains(ct, "1,000") {
		t.Errorf("chosen vouchers: %d pages\n%s", chosen.Pages, ct)
	}
	if pr := f.printSection(2025); pr.Vouchers.Choice != "chosen" || pr.Vouchers.Amount3 != 300000 {
		t.Errorf("voucher choice not kept: %+v", pr.Vouchers)
	}
	_, err = f.p.Save(f.ctx, f.h, 2025, engine.SaveRequest{File: "payments", Copy: "final", Vouchers: &engine.VoucherChoice{Kind: "chosen", Amounts: []int64{1}}})
	if fieldOf(err) != "vouchers.amounts" {
		t.Errorf("wrong number of amounts: %v", err)
	}
	none, err := f.p.Save(f.ctx, f.h, 2025, engine.SaveRequest{File: "payments", Copy: "final", Vouchers: &engine.VoucherChoice{Kind: "none"}})
	if err != nil || none.Pages != 1 || strings.Contains(pdfText(t, none.PDF, 0, 0), "1040-ES") {
		t.Errorf("no vouchers: %v, %d pages", err, none.Pages)
	}
	// Later in the year only the vouchers still ahead print.
	f.now = time.Date(2026, time.July, 1, 9, 0, 0, 0, time.Local)
	late, err := f.p.Save(f.ctx, f.h, 2025, engine.SaveRequest{File: "payments", Copy: "draft", Vouchers: &engine.VoucherChoice{Kind: "safe"}})
	if err != nil {
		t.Fatal(err)
	}
	lt := pdfText(t, late.PDF, 0, 0)
	if !strings.Contains(lt, num(safe[3])) || late.Pages != 3 {
		t.Errorf("July: %d pages", late.Pages)
	}
}

// TestPlanCopy prints a plan's forms as a practice copy: stamped, never with
// identity numbers, named after the plan, never a final copy.
func TestPlanCopy(t *testing.T) {
	requirePoppler(t)
	noFindings(t)
	f := newFixture2025(t, mar1)
	if _, err := f.p.Save(f.ctx, f.h, 2025, engine.SaveRequest{File: "irs", Copy: "final", Identity: ferranteIdentity(), Remember: true}); err != nil {
		t.Fatal(err)
	}
	plan := `{"strategies":[{"id":"w1","type":"s19","enabled":true,"params":{"kind":"wages","person":"taxpayer","amount":1000000,"label":"Bonus"}}],"notes":""}`
	sc, err := f.h.AddScenario(f.ctx, 2025, "Bonus in March", json.RawMessage(plan))
	if err != nil {
		t.Fatal(err)
	}
	pk, err := f.p.Package(f.ctx, f.h, 2025, "plan", sc.ID)
	if err != nil {
		t.Fatal(err)
	}
	if pk.What != "plan" || pk.Plan == nil || pk.Plan.Name != "Bonus in March" || pk.FinalReady || len(pk.Checks) != 1 || pk.Checks[0].ID != "notPlan" ||
		len(pk.Identity) != 0 {
		t.Errorf("plan package %+v", pk)
	}
	if len(pk.Files) != 2 || pk.Files[0].FileName != "Ferrante household 2025 Form 1040 - Bonus in March - PLAN.pdf" {
		t.Errorf("plan files %+v", pk.Files)
	}
	pc, err := f.p.Save(f.ctx, f.h, 2025, engine.SaveRequest{File: "irs", Copy: "plan", Plan: sc.ID})
	if err != nil {
		t.Fatal(err)
	}
	text := pdfText(t, pc.PDF, 0, 0)
	if pc.Name != "Ferrante household 2025 Form 1040 - Bonus in March - PLAN.pdf" || pc.Identity || strings.Contains(text, "6 7 8 9") ||
		!strings.Contains(text, "Plan copy · Mar 1, 2026 · a what-if, not your return") || strings.Contains(text, "NOT FOR FILING") {
		t.Errorf("plan copy %s identity %v", pc.Name, pc.Identity)
	}
	base, _ := f.eng.Prepare(f.ctx, f.h, 2025, nil)
	planRun, _ := f.eng.Prepare(f.ctx, f.h, 2025, &engine.PlanRequest{Scenario: sc.ID})
	if !strings.Contains(text, num(planRun.Result.Totals.TotalIncome)) || planRun.Result.Totals.TotalIncome != base.Result.Totals.TotalIncome+10000 {
		t.Errorf("plan copy doesn't show the plan's income %d", planRun.Result.Totals.TotalIncome)
	}
	for _, bad := range []engine.SaveRequest{
		{File: "irs", Copy: "final", Plan: sc.ID},
		{File: "yours", Copy: "plan", Plan: sc.ID},
		{File: "irs", Copy: "plan"},
	} {
		if _, err := f.p.Save(f.ctx, f.h, 2025, bad); apperr.As(err) == nil || apperr.As(err).Status != 400 {
			t.Errorf("%+v: %v", bad, err)
		}
	}
	pr := f.printSection(2025)
	last := pr.History[len(pr.History)-1]
	if last.Copy != "plan" || last.ScenarioID != itoa(int(sc.ID)) || int64(last.TotalTax) != planRun.Result.Totals.TotalTax*100 {
		t.Errorf("plan log row %+v", last)
	}
}

// TestCopiesOutOfDate: a saved copy goes out of date when the return changes,
// with the reason; a final copy says so in the package (ChangedSince).
func TestCopiesOutOfDate(t *testing.T) {
	noFindings(t)
	f := newFixture2025(t, mar1)
	if _, err := f.p.Save(f.ctx, f.h, 2025, engine.SaveRequest{File: "irs", Copy: "final"}); err != nil {
		t.Fatal(err)
	}
	cs, err := f.p.Copies(f.ctx, f.h, 2025)
	if err != nil || len(cs) != 1 || cs[0].OutOfDate {
		t.Fatalf("fresh copy %+v %v", cs, err)
	}
	time.Sleep(5 * time.Millisecond)
	before, _ := f.eng.Prepare(f.ctx, f.h, 2025, nil)
	f.updateDoc("W-2 Lakeview School District", func(m map[string]any) { m["box1"] = 6120000.0; m["box2"] = 728800.0 })
	after, _ := f.eng.Prepare(f.ctx, f.h, 2025, nil)
	cs, _ = f.p.Copies(f.ctx, f.h, 2025)
	want := "Line 34 went from " + money(before.Result.Totals.Overpaid) + " to " + money(after.Result.Totals.Overpaid) + " (Maria's W-2 changed)."
	if !cs[0].OutOfDate || cs[0].Reason != want {
		t.Errorf("copy %+v, want reason %q", cs[0], want)
	}
	pk, _ := f.p.Package(f.ctx, f.h, 2025, "", 0)
	if pk.Changed == nil || !strings.HasPrefix(pk.Changed.Words, "Your return changed after you saved the final copy on ") ||
		!strings.Contains(pk.Changed.Words, want[:len(want)-1]) || len(pk.Changed.Lines) == 0 {
		t.Errorf("changed %+v", pk.Changed)
	}
	// A change that doesn't move the totals still makes the copy out of date.
	if _, err := f.p.Save(f.ctx, f.h, 2025, engine.SaveRequest{File: "irs", Copy: "final"}); err != nil {
		t.Fatal(err)
	}
	time.Sleep(5 * time.Millisecond)
	f.put(2025, "profile", strings.Replace(ferrante2025Profile, `"Teacher"`, `"High school teacher"`, 1))
	cs, _ = f.p.Copies(f.ctx, f.h, 2025)
	if !cs[0].OutOfDate || cs[0].Reason != "Details: Your situation changed after this copy was saved." && !strings.HasSuffix(cs[0].Reason, "changed after this copy was saved.") {
		t.Errorf("copy after a profile change %+v", cs[0])
	}
	// Plans, finding decisions and the log itself never make a copy out of date.
	if _, err := f.p.Save(f.ctx, f.h, 2025, engine.SaveRequest{File: "irs", Copy: "final"}); err != nil {
		t.Fatal(err)
	}
	time.Sleep(5 * time.Millisecond)
	f.put(2025, "review", `{"topics":{},"findings":{}}`)
	if _, err := f.h.AddScenario(f.ctx, 2025, "Idea", json.RawMessage(`{"strategies":[],"notes":""}`)); err != nil {
		t.Fatal(err)
	}
	cs, _ = f.p.Copies(f.ctx, f.h, 2025)
	if cs[0].OutOfDate {
		t.Errorf("copy out of date after a plan and a review change: %+v", cs[0])
	}
}

// TestFiledAndReopened marks the 2025 return as filed, keeps what was filed,
// makes the year read-only, reopens it and shows the corrected figures.
func TestFiledAndReopened(t *testing.T) {
	requirePoppler(t)
	noFindings(t)
	f := newFixture2025(t, time.Date(2026, time.April, 20, 9, 0, 0, 0, time.Local))
	for _, c := range []struct {
		req   engine.FiledRequest
		field string
	}{
		{engine.FiledRequest{Date: "", Method: "mail"}, "date"},
		{engine.FiledRequest{Date: "2026-04-21", Method: "mail"}, "date"},
		{engine.FiledRequest{Date: "2025-12-31", Method: "mail"}, "date"},
		{engine.FiledRequest{Date: "2026-04-10", Method: "fax"}, "method"},
		{engine.FiledRequest{Date: "2026-04-10", Method: "mail", Note: strings.Repeat("x", 201)}, "note"},
	} {
		if _, err := f.p.MarkFiled(f.ctx, f.h, 2025, c.req); fieldOf(err) != c.field {
			t.Errorf("%+v: %v", c.req, err)
		}
	}
	before, _ := f.eng.Prepare(f.ctx, f.h, 2025, nil)
	y, err := f.p.MarkFiled(f.ctx, f.h, 2025, engine.FiledRequest{Date: "2026-04-10", Method: "mail", Note: "Certified mail 9407"})
	if err != nil || y.Status != StatusFiled {
		t.Fatalf("filed: %+v %v", y, err)
	}
	pr := f.printSection(2025)
	if pr.Filed == nil || pr.Filed.Date != "2026-04-10" || pr.Filed.Lines["f1040.34"] != model.Cents(before.Result.Totals.Overpaid*100) ||
		len(pr.Filed.Lines) < 20 {
		t.Fatalf("filed record %+v", pr.Filed)
	}
	res, _ := f.eng.Year(f.ctx, f.h, 2025, nil)
	if res.Filed != "2026-04-10" || !strings.HasSuffix(res.ResultBox.Headline, "· Filed Apr 10, 2026") {
		t.Errorf("result box %q", res.ResultBox.Headline)
	}
	pk, _ := f.p.Package(f.ctx, f.h, 2025, "", 0)
	if pk.Filed == nil || pk.Filed.Date != "2026-04-10" || pk.StepWords != "Filed Apr 10" || pk.Reopened != nil {
		t.Errorf("filed package %+v", pk)
	}
	if _, err := f.p.MarkFiled(f.ctx, f.h, 2025, engine.FiledRequest{Date: "2026-04-11", Method: "mail"}); apperr.As(err) == nil || apperr.As(err).Status != 409 {
		t.Errorf("filed twice: %v", err)
	}
	// Read-only: documents and details are refused, plans and decisions are not.
	if err := RefuseFiled(f.ctx, f.h, 2025, ""); apperr.As(err) == nil || !strings.Contains(err.Error(), "filed on Apr 10, 2026, so it is read-only") {
		t.Errorf("document change on a filed year: %v", err)
	}
	if err := RefuseFiled(f.ctx, f.h, 2025, model.SectionPlanning); err != nil {
		t.Errorf("planning on a filed year: %v", err)
	}
	if _, err := f.p.Save(f.ctx, f.h, 2025, engine.SaveRequest{File: "irs", Copy: "final"}); apperr.As(err) == nil || apperr.As(err).Status != 409 {
		t.Errorf("a new final copy of a filed year: %v", err)
	}
	// Reopen, change, and see the corrected figures.
	if _, err := f.p.Reopen(f.ctx, f.h, 2025, engine.ReopenRequest{}); fieldOf(err) != "reason" {
		t.Errorf("reopen without a reason: %v", err)
	}
	y, err = f.p.Reopen(f.ctx, f.h, 2025, engine.ReopenRequest{Reason: "Maria got a corrected W-2"})
	if err != nil || y.Status != StatusReopened {
		t.Fatalf("reopen: %+v %v", y, err)
	}
	if err := RefuseFiled(f.ctx, f.h, 2025, ""); err != nil {
		t.Errorf("a reopened year is still read-only: %v", err)
	}
	f.updateDoc("W-2 Lakeview School District", func(m map[string]any) { m["box1"] = 6120000.0; m["box2"] = 728800.0 })
	pk, _ = f.p.Package(f.ctx, f.h, 2025, "", 0)
	r := pk.Reopened
	if r == nil || r.Filed != "2026-04-10" || r.Method != "mail" || r.Reason != "Maria got a corrected W-2" || r.Words != reopenWords || len(r.Lines) == 0 {
		t.Fatalf("reopened %+v", r)
	}
	var wages *engine.ChangeRow
	for i := range r.Lines {
		if r.Lines[i].ID == "f1040.1a" {
			wages = &r.Lines[i]
		}
	}
	if wages == nil || wages.Change != 200 || wages.This-wages.Last != 200 {
		t.Errorf("wages row %+v in %+v", wages, r.Lines)
	}
	res, _ = f.eng.Year(f.ctx, f.h, 2025, nil)
	if res.Filed != "" {
		t.Errorf("a reopened year still shows Filed %q", res.Filed)
	}
	var corrected engine.PrintFile
	for _, fl := range pk.Files {
		if fl.ID == FileCorrected {
			corrected = fl
		}
	}
	if corrected.FileName != "Ferrante household 2025 corrected figures 2026-04-20.pdf" {
		t.Errorf("corrected figures file %+v", corrected)
	}
	cf, err := f.p.Save(f.ctx, f.h, 2025, engine.SaveRequest{File: "corrected", Copy: "final"})
	if err != nil {
		t.Fatal(err)
	}
	ct := squeeze(pdfText(t, cf.PDF, 0, 0))
	for _, want := range []string{"Corrected figures, not an IRS form", "You filed this return on Apr 10, 2026.",
		"You reopened it because: Maria got a corrected W-2.", "Form 1040 line 1a", "+200", "SerieX can't make Form 1040-X yet."} {
		if !strings.Contains(ct, want) {
			t.Errorf("corrected figures lack %q:\n%s", want, ct)
		}
	}
	// Filed again: the record is replaced.
	if _, err := f.p.MarkFiled(f.ctx, f.h, 2025, engine.FiledRequest{Date: "2026-04-20", Method: "service"}); err != nil {
		t.Fatal(err)
	}
	if pr := f.printSection(2025); pr.Filed.Date != "2026-04-20" || len(pr.Reopened) != 1 || pr.Filed.Lines[filedOnKey] != 0 {
		t.Errorf("filed again %+v", pr.Filed)
	}
}

// TestStatements prints the continuation statements: six dependents, alimony
// paid to two people, and Schedule B payers beyond its rows.
func TestStatements(t *testing.T) {
	requirePoppler(t)
	noFindings(t)
	f := newFixture2025(t, mar1)
	f.put(0, "people", `{
	 "taxpayer": {"firstName":"Harold","middleInitial":"J","lastName":"Ferrante","birthDate":"1964-03-12","idKind":"ssn"},
	 "spouse": {"firstName":"Maria","middleInitial":"L","lastName":"Ferrante","birthDate":"1966-07-20","idKind":"ssn"},
	 "dependents": [
	  {"id":"leo","firstName":"Leo","lastName":"Ferrante","birthDate":"2007-05-02","idKind":"ssn","relationship":"son","citizenship":"usCitizen"},
	  {"id":"sofia","firstName":"Sofia","lastName":"Ferrante","birthDate":"2011-09-15","idKind":"ssn","relationship":"daughter","citizenship":"usCitizen"},
	  {"id":"luca","firstName":"Luca","lastName":"Ferrante","birthDate":"2013-01-15","idKind":"ssn","relationship":"son","citizenship":"usCitizen"},
	  {"id":"gia","firstName":"Gia","lastName":"Ferrante","birthDate":"2015-06-01","idKind":"ssn","relationship":"daughter","citizenship":"usCitizen"},
	  {"id":"nina","firstName":"Nina","lastName":"Ferrante","birthDate":"2017-02-11","idKind":"ssn","relationship":"daughter","citizenship":"usCitizen"},
	  {"id":"rosa","firstName":"Rosa","lastName":"Bianchi","birthDate":"1940-08-08","idKind":"ssn","relationship":"parent","citizenship":"usCitizen"}
	 ]}`)
	f.put(2025, "profile", strings.Replace(ferrante2025Profile, `{"person":"sofia","monthsLivedWithYou":12,"livedInUs":true}`,
		`{"person":"sofia","monthsLivedWithYou":12,"livedInUs":true},{"person":"luca","monthsLivedWithYou":12,"livedInUs":true},
		 {"person":"gia","monthsLivedWithYou":12,"livedInUs":true},{"person":"nina","monthsLivedWithYou":12,"livedInUs":true},
		 {"person":"rosa","monthsLivedWithYou":12,"livedInUs":true,"youProvidedSupport":true}`, 1))
	f.put(2025, "adjustments", `{"alimonyPaid":[
	 {"id":"a1","recipient":"Jane Doe","amount":1200000,"agreementDate":"2015-06-01"},
	 {"id":"a2","recipient":"Ann Roe","amount":600000,"agreementDate":"2017-09-01"}]}`)
	for i := 0; i < 16; i++ {
		body := `{"status":"paper","issuerName":"Bank ` + string(rune('A'+i)) + `","box1":` + itoa(10000+i*1000) + `}`
		if _, err := f.h.AddDocument(f.ctx, 2025, "1099int", "1099-INT Bank "+string(rune('A'+i)), "joint", json.RawMessage(body)); err != nil {
			t.Fatal(err)
		}
	}
	id := ferranteIdentity()
	id.People = append(id.People, model.PersonIdentity{Person: "nina", SSN: "567-89-0123"})
	id.Alimony = []model.PayeeSSN{{ID: "a1", SSN: "678-90-1234"}, {ID: "a2", SSN: "789-01-2345"}}
	pk, err := f.p.Package(f.ctx, f.h, 2025, "", 0)
	if err != nil {
		t.Fatal(err)
	}
	var keys []string
	for _, a := range pk.Identity {
		keys = append(keys, a.Key)
	}
	if !strings.Contains(strings.Join(keys, " "), "ssn:rosa") || !strings.Contains(strings.Join(keys, " "), "alimony:a1 alimony:a2") {
		t.Errorf("identity rows %v", keys)
	}
	irs, err := f.p.Save(f.ctx, f.h, 2025, engine.SaveRequest{File: "irs", Copy: "final", Identity: id})
	if err != nil {
		t.Fatal(err)
	}
	text := squeeze(pdfText(t, irs.PDF, 0, 0))
	for _, want := range []string{
		"Statement 1: Form 1040, dependents (continued)", "Nina", "567-89-0123", "Rosa", "Bianchi", "Parent", "___-__-____",
		"Statement 2: Schedule 1, line 19: alimony paid (continued)", "Jane Doe", "678-90-1234", "Ann Roe", "789-01-2345", "$18,000.00",
		"Statement 3: Schedule B, line 1: interest (continued)", "Bank P",
		"Name(s) shown on return Harold J & Maria L Ferrante", "Your social security number 123-45-6789",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("statements lack %q", want)
		}
	}
	// Statements come after the forms.
	if strings.Index(text, "Statement 1:") < strings.LastIndex(text, "Schedule B") && strings.Index(text, "Statement 1:") < strings.Index(text, "Form 8812") {
		t.Error("statements before the forms")
	}
	if pk.Files[0].Pages != irs.Pages {
		t.Errorf("package says %d pages, the file has %d", pk.Files[0].Pages, irs.Pages)
	}
}

// TestFileNames keeps names safe on every system.
func TestFileNames(t *testing.T) {
	d := time.Date(2026, 11, 1, 0, 0, 0, 0, time.Local)
	for _, c := range []struct{ household, file, copy, plan, want string }{
		{"Ferrante household", "irs", "final", "", "Ferrante household 2026 Form 1040 FINAL - mail to IRS.pdf"},
		{"Ferrante household", "irs", "draft", "", "Ferrante household 2026 Form 1040 DRAFT 2026-11-01.pdf"},
		{"Ferrante household", "yours", "final", "", "Ferrante household 2026 FINAL - your copy.pdf"},
		{"Ferrante household", "payments", "final", "", "Ferrante household 2026 payment vouchers.pdf"},
		{"Ferrante household", "extension", "final", "", "Ferrante household 2026 Form 4868 extension.pdf"},
		{"Ferrante household", "irs", "plan", "Max savings", "Ferrante household 2026 Form 1040 - Max savings - PLAN.pdf"},
		{"Ferrante household", "report", "report", "Max savings", "Ferrante household 2026 tax plan - Max savings - PLAN.pdf"},
		{"A/B: \"Smith\" <home>?", "irs", "final", "", "A-B- -Smith- -home-- 2026 Form 1040 FINAL - mail to IRS.pdf"},
		{"  ..  ", "irs", "final", "", "Household 2026 Form 1040 FINAL - mail to IRS.pdf"},
		{"Pérez–Núñez household", "irs", "final", "", "Pérez–Núñez household 2026 Form 1040 FINAL - mail to IRS.pdf"},
	} {
		if got := fileName(c.household, 2026, c.file, c.copy, c.plan, d); got != c.want {
			t.Errorf("%q %s %s: %q, want %q", c.household, c.file, c.copy, got, c.want)
		}
	}
	long := fileName(strings.Repeat("Ω", 300), 2026, "irs", "final", "", d)
	if len(long) > maxFileName || !strings.HasSuffix(long, ".pdf") {
		t.Errorf("long name %d bytes", len(long))
	}
}

// TestPlanningYear: a planning year prints the report only.
func TestPlanningYear(t *testing.T) {
	f := newFixture(t, nov1)
	if _, err := f.h.AddYear(f.ctx, 2027, "planning"); err != nil {
		t.Fatal(err)
	}
	pk, err := f.p.Package(f.ctx, f.h, 2027, "", 0)
	if err != nil {
		t.Fatal(err)
	}
	if !pk.Planning || pk.Message != "2027 is a planning year. Return forms print for 2025 and 2026." || len(pk.Files) != 4 || pk.Files[0].Needed {
		t.Errorf("planning package %+v", pk)
	}
	if _, err := f.p.Save(f.ctx, f.h, 2027, engine.SaveRequest{File: "irs", Copy: "draft"}); apperr.As(err) == nil || apperr.As(err).Status != 409 {
		t.Errorf("printing a planning year: %v", err)
	}
	if _, err := f.p.MarkFiled(f.ctx, f.h, 2027, engine.FiledRequest{Date: "2026-11-01", Method: "mail"}); apperr.As(err) == nil {
		t.Error("a planning year was marked as filed")
	}
}

// TestStandInPage lays out the page a draft prints for a form the IRS hasn't
// posted.
func TestStandInPage(t *testing.T) {
	requirePoppler(t)
	f := newFixture(t, nov1)
	j, err := f.p.newJob(f.ctx, f.h, 2026, WhatReturn, 0)
	if err != nil {
		t.Fatal(err)
	}
	sd := j.run.Calc.Form("f1040sd")
	res, err := j.standInDoc(sd, "Schedule D (Form 1040) for 2026 is not available yet: the IRS has not released it, not even as a draft",
		j.pageOptions(CopyDraft, "", j.draftNote()))
	if err != nil {
		t.Fatal(err)
	}
	text := squeeze(pdfText(t, res.PDF, 0, 0))
	for _, want := range []string{"Not an IRS form: Schedule D figures for checking", "the IRS has not released it",
		"A final copy waits for the real form.", "Stand-in page · not an IRS form"} {
		if !strings.Contains(text, want) {
			t.Errorf("stand-in page lacks %q:\n%s", want, text)
		}
	}
	if !strings.Contains(text, num(sd.Lines["16"])) {
		t.Errorf("stand-in page lacks line 16 (%d)", sd.Lines["16"])
	}
}

// TestForgetAndOutside remembers the numbers of people outside the household
// and forgets everything with Forget.
func TestForgetAndOutside(t *testing.T) {
	noFindings(t)
	f := newFixture2025(t, mar1)
	f.put(2025, "estimates", `{"payments":[{"date":"2025-04-15","amount":100000,"status":"paid","paidBy":"joint"}],"appliedFromPriorYear":0,"jointWithFormerSpouse":true}`)
	id := ferranteIdentity()
	id.FormerSpouseSSN = "567-89-0123"
	if _, err := f.p.Save(f.ctx, f.h, 2025, engine.SaveRequest{File: "irs", Copy: "final", Identity: id, Remember: true}); err != nil {
		t.Fatal(err)
	}
	v, _ := f.p.Remembered(f.ctx, f.h)
	if len(v.Outside) != 1 || v.Outside[0].Key != identity.OutsideFormerSpouse || v.Outside[0].SSN != "•••-••-0123" ||
		v.Outside[0].Label != "Former spouse you made estimated tax payments with" {
		t.Errorf("outside %+v", v.Outside)
	}
	if err := f.p.Forget(f.h); err != nil {
		t.Fatal(err)
	}
	if v, _ := f.p.Remembered(f.ctx, f.h); v.Remembered {
		t.Error("still remembered after Forget")
	}
	if _, err := f.p.ids.Get(f.h.ID); !errors.Is(err, identity.ErrNotRemembered) {
		t.Errorf("store: %v", err)
	}
	if pr := f.printSection(2025); pr.RememberIdentity {
		t.Error("Remember still ticked after Forget")
	}
}

// TestExtensionPackage: the extension's step has its own checks, one file
// with the dates and where to mail it, and asks only the filers' numbers.
func TestExtensionPackage(t *testing.T) {
	f := newFixture(t, nov1)
	pk, err := f.p.Package(f.ctx, f.h, 2026, "extension", 0)
	if err != nil {
		t.Fatal(err)
	}
	var checks []string
	for _, c := range pk.Checks {
		checks = append(checks, c.ID)
	}
	if strings.Join(checks, " ") != "finalForms people identity" || pk.FinalReady {
		t.Errorf("extension checks %v (final ready %v)", checks, pk.FinalReady)
	}
	if len(pk.Files) != 1 || pk.Files[0].ID != "extension" || pk.Files[0].FileName != "Ferrante household 2026 Form 4868 extension DRAFT 2026-11-01.pdf" {
		t.Fatalf("extension files %+v", pk.Files)
	}
	w := pk.Files[0].Words
	for _, want := range []string{"File it by Apr 15, 2027.", "An extension gives more time to file, not to pay", "The extended date is Oct 15, 2027.",
		"the date is from the 2026 Form 4868, IRS draft", "Mail it to: Department of the Treasury, Internal Revenue Service Center, Ogden, UT 84201-0045."} {
		if !strings.Contains(w, want) {
			t.Errorf("extension words lack %q: %s", want, w)
		}
	}
	var keys []string
	for _, a := range pk.Identity {
		keys = append(keys, a.Key+"="+strings.Join(a.Forms, ","))
	}
	if strings.Join(keys, " ") != "ssn:taxpayer=Form 4868 line 2 ssn:spouse=Form 4868 line 3" {
		t.Errorf("extension identity rows %v", keys)
	}
}

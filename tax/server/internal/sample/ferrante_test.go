package sample_test

// The sample household built through a real HTTP server (the real router with
// the household and engine routes behind the request guard, a store in a
// temporary folder with the model's validator), and its 2026 return compared
// with the numbers of the final screen design, final-ux 3.3 to 3.6.

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"seriextax/internal/api"
	"seriextax/internal/engine"
	"seriextax/internal/httpx"
	"seriextax/internal/model"
	"seriextax/internal/sample"
	"seriextax/internal/store"
)

type server struct {
	t   *testing.T
	url string
	mgr *store.Manager
}

// newServer starts the real server on a free port of this computer. "Today"
// is Nov 1, 2026, the date of the design's planning screens.
func newServer(t *testing.T) *server {
	t.Helper()
	mgr, err := store.NewManager(filepath.Join(t.TempDir(), "data"))
	if err != nil {
		t.Fatal(err)
	}
	mgr.SetAutoBackups(false)
	mgr.SetValidator(model.Validator{})
	rt := httpx.NewRouter(mgr)
	api.Register(rt, mgr)
	api.RegisterEngine(rt, mgr, engine.New(mgr, engine.Options{Now: func() time.Time { return time.Date(2026, 11, 1, 10, 0, 0, 0, time.Local) }}))
	srv := httptest.NewServer(httpx.Guard(rt.Mux, nil))
	t.Cleanup(func() {
		srv.Close()
		mgr.CloseAll()
	})
	return &server{t: t, url: srv.URL, mgr: mgr}
}

func (s *server) call(method, path string, body any) (int, []byte) {
	s.t.Helper()
	var rd io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			s.t.Fatal(err)
		}
		rd = bytes.NewReader(b)
	}
	req, err := http.NewRequest(method, s.url+path, rd)
	if err != nil {
		s.t.Fatal(err)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		s.t.Fatal(err)
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	return res.StatusCode, b
}

// want sends a request and decodes the answer, which must have the status.
func (s *server) want(status int, method, path string, body, out any) {
	s.t.Helper()
	got, b := s.call(method, path, body)
	if got != status {
		s.t.Fatalf("%s %s: status %d, want %d: %s", method, path, got, status, b)
	}
	if out != nil {
		if err := json.Unmarshal(b, out); err != nil {
			s.t.Fatalf("%s %s: %v: %s", method, path, err, b)
		}
	}
}

// bundle is GET /api/h/{hid}/y/{year}.
type bundle struct {
	Year      store.Year               `json:"year"`
	Sections  map[string]store.Section `json:"sections"`
	Documents []store.Document         `json:"documents"`
	Scenarios []store.Scenario         `json:"scenarios"`
}

func decode[T any](t *testing.T, data json.RawMessage) T {
	t.Helper()
	var v T
	if err := json.Unmarshal(data, &v); err != nil {
		t.Fatalf("decode %T: %v", v, err)
	}
	return v
}

// findLine returns a line of an included form ("f1040:4b").
func findLine(res *engine.YearResult, ref string) *engine.Line {
	for i := range res.Forms {
		for j := range res.Forms[i].Lines {
			if res.Forms[i].Lines[j].Ref == ref {
				return &res.Forms[i].Lines[j]
			}
		}
	}
	return nil
}

func worksheetLine(res *engine.YearResult, key string) *engine.Line {
	for i := range res.Worksheets {
		for j := range res.Worksheets[i].Lines {
			if res.Worksheets[i].Lines[j].Key == key {
				return &res.Worksheets[i].Lines[j]
			}
		}
	}
	return nil
}

// scheduleD explains the four lines where the design is $1 low. The design
// added the sale's cents before rounding (148,392.55 − 143,388.31 = 5,004.24,
// so 3,918.20 + 5,004.24 = 8,922.44, line 7a 8,922). Schedule D rounds each
// column when it is filled in whole dollars ("If you do round to whole dollars,
// you must round all amounts", 2025 Instructions for Schedule D, p. 9), and its
// column (h) is "column (d) minus column (e)" of the same line (the line 8a
// example on p. 10: "$6,000 ($11,000 − $5,000) in column (h)"). So line 8a is
// (d) 148,393, (e) 143,388, (h) 5,005, and line 16 is 5,005 + 3,918 = 8,923.
// A column (h) of 5,004 beside 148,393 and 143,388 would not add up on the
// printed form. The tax is the same: 15% of 20,129 is 3,019.35 and the
// regular tax on 187,222 is 30,612.84, 33,632.19 in all, $33,632 as the design
// says; so are the total tax and the refund.
const scheduleD = "Schedule D rounds by column: (d) 148,393 − (e) 143,388 = 5,005, not 5,004 from the cents"

func TestSampleMatchesFinalUX(t *testing.T) {
	s := newServer(t)

	// "Explore the sample household" (final-ux 3.1): made once, then the
	// same household every time.
	start := time.Now()
	var hh store.Summary
	s.want(201, "POST", "/api/households/sample", map[string]any{}, &hh)
	built := time.Since(start)
	t.Logf("the sample household was built through the API in %v", built.Round(time.Millisecond))
	if hh.Name != "Ferrante household" || len(hh.Years) != 2 ||
		hh.Years[0] != (store.YearKind{Year: 2025, Kind: "prior"}) || hh.Years[1] != (store.YearKind{Year: 2026, Kind: "return"}) {
		t.Fatalf("summary %+v", hh)
	}
	var again store.Summary
	s.want(200, "POST", "/api/households/sample", nil, &again)
	if again.ID != hh.ID {
		t.Fatalf("a second request made another household: %s, then %s", hh.ID, again.ID)
	}
	h := "/api/h/" + hh.ID
	y := h + "/y/2026"

	t.Run("documents (final-ux 3.4)", func(t *testing.T) { checkDocuments(t, s, y) })
	t.Run("details (final-ux 3.5)", func(t *testing.T) { checkDetails(t, s, h, y) })
	t.Run("pay stub dialog (final-ux 3.4 D3)", func(t *testing.T) {
		var b bundle
		s.want(200, "GET", y, nil, &b)
		var est engine.PayStubEstimate
		s.want(200, "POST", y+"/paystub-estimate", map[string]any{"person": "taxpayer", "document": b.Documents[0].ID,
			"stub": decode[model.FormW2](t, b.Documents[0].Data).PayStub, "retirementPlan": "401k"}, &est)
		if est.LeftWords != "Paychecks left in 2026: 4 (Nov 6 to Dec 18)" || est.PaychecksSoFar != 22 {
			t.Errorf("paychecks: %q, %d so far", est.LeftWords, est.PaychecksSoFar)
		}
		if est.W2Words != "Projected W-2: box 1 ≈ 152,000 · box 2 ≈ 24,300 · box 3 ≈ 162,000 · code D ≈ 10,000" {
			t.Errorf("projected W-2: %q", est.W2Words)
		}
	})

	var res engine.YearResult
	s.want(200, "GET", y+"/result", nil, &res)
	t.Run("return (final-ux 3.4 to 3.6)", func(t *testing.T) { checkReturn(t, &res) })
	t.Run("home (final-ux 3.3)", func(t *testing.T) {
		var boxes []engine.YearBox
		s.want(200, "GET", h+"/boxes", nil, &boxes)
		var y2026 *engine.YearBox
		for i := range boxes {
			if boxes[i].Year == 2026 {
				y2026 = &boxes[i]
			}
		}
		if y2026 == nil || y2026.ResultBox.Headline != "Refund so far $1,668" || y2026.Status.Estimates != 1 || y2026.Status.Questions != 1 {
			t.Fatalf("2026 card: %+v", y2026)
		}
		// "60 days left to make changes for 2026", counted from today.
		today, _ := time.Parse(time.DateOnly, y2026.Today)
		if days := int(time.Date(2026, 12, 31, 0, 0, 0, 0, time.UTC).Sub(today).Hours() / 24); days != 60 {
			t.Errorf("%d days left from %s", days, y2026.Today)
		}
	})
}

func checkDocuments(t *testing.T, s *server, y string) {
	var b bundle
	s.want(200, "GET", y, nil, &b)
	// One plan: Max savings (plan.go, checked in plan_test.go).
	if b.Year.Kind != "return" || len(b.Scenarios) != 1 {
		t.Errorf("year %+v, %d plans", b.Year, len(b.Scenarios))
	}
	want := []struct{ kind, label, owner, status string }{
		{"w2", "W-2 Brightline Logistics", "taxpayer", "estimate"},
		{"w2", "W-2 Lakeview School District", "spouse", "paper"},
		{"composite", "Meridian Brokerage statement", "joint", "paper"},
		{"1098", "1098 Harbor Bank", "joint", "paper"},
		{"1098t", "1098-T State University", "leo", "paper"},
		{"5498sa", "5498-SA HSA Bank", "spouse", "paper"},
	}
	if len(b.Documents) != len(want) {
		t.Fatalf("%d documents, want %d", len(b.Documents), len(want))
	}
	for i, w := range want {
		d := b.Documents[i]
		base := decode[model.DocBase](t, d.Data)
		if d.Kind != w.kind || d.Label != w.label || d.Owner != w.owner || base.Status != w.status {
			t.Errorf("document %d: %s %q %s %s, want %+v", i, d.Kind, d.Label, d.Owner, base.Status, w)
		}
	}

	// Harold's W-2, an estimate from his pay stub, with the boxes of the W-2
	// picture: 1 152,000.00 · 2 24,300.00 · 3 162,000.00 · 4 10,044.00 · 5
	// 162,000.00 · 6 2,349.00 · 12 D 10,000.00 · 13 checked · 17 OR 11,200.00.
	harold := decode[model.FormW2](t, b.Documents[0].Data)
	if harold.Estimate == nil || harold.Estimate.Method != "payStub" || harold.Estimate.AsOf != "2026-10-23" || harold.PayStub == nil {
		t.Errorf("Harold's W-2 estimate: %+v, stub %+v", harold.Estimate, harold.PayStub)
	} else if p := harold.PayStub; p.PayDate != "2026-10-23" || p.Frequency != "biweekly" || p.YTDGross != 137_076_92 ||
		p.YTDFederalTax != 20_561_54 || p.YTDRetirement != 8_461_54 || p.TakeHome != 4_004_00 {
		t.Errorf("Harold's pay stub: %+v", p)
	}
	if harold.IssuerName != "Brightline Logistics" || harold.IssuerTIN != "12-3456789" || !harold.RetirementPlan ||
		harold.Wages != 152_000_00 || harold.FederalWithheld != 24_300_00 || harold.SocialSecurityWages != 162_000_00 ||
		harold.SocialSecurityTax != 10_044_00 || harold.MedicareWages != 162_000_00 || harold.MedicareTax != 2_349_00 ||
		len(harold.Codes) != 1 || harold.Codes[0] != (model.W2Code{Code: "D", Amount: 10_000_00}) ||
		len(harold.States) != 1 || harold.States[0].State != "OR" || harold.States[0].StateTax != 11_200_00 {
		t.Errorf("Harold's W-2: %+v", harold)
	}
	if harold.MedicareWages-harold.Wages != 10_000_00 {
		t.Errorf("box 5 should be $10,000 more than box 1 (the 401(k) money)")
	}

	maria := decode[model.FormW2](t, b.Documents[1].Data)
	if maria.Wages != 62_880_00 || maria.FederalWithheld != 7_500_00 || maria.MedicareWages != 66_880_00 ||
		len(maria.States) != 1 || maria.States[0].StateTax != 5_650_00 {
		t.Errorf("Maria's W-2: %+v", maria)
	}
	// "0.9% extra Medicare tax after $21,120 more wages" (final-ux 8.4).
	if left := 250_000_00 - harold.MedicareWages - maria.MedicareWages; left != 21_120_00 {
		t.Errorf("Medicare wages leave %d below $250,000, want $21,120", left)
	}

	// The Meridian statement: every amount of the picture, and its chips.
	m := decode[model.CompositeStatement](t, b.Documents[2].Data)
	if m.AccountNumber != "4471" || m.DIV == nil || m.INT == nil || m.B == nil || m.R == nil {
		t.Fatalf("Meridian statement: %+v", m)
	}
	if m.DIV.OrdinaryDividends != 12_847_63 || m.DIV.QualifiedDividends != 11_206_44 || m.DIV.CapitalGainDist != 3_918_20 || m.DIV.Nondividend != 412_09 {
		t.Errorf("1099-DIV: %+v", m.DIV)
	}
	if chip := m.DIV.OrdinaryDividends + m.DIV.CapitalGainDist + m.DIV.Nondividend; chip != 17_177_92 {
		t.Errorf("dividends chip %d, want 17,177.92", chip)
	}
	if m.INT.Interest != 2_143_88 || m.INT.TreasuryInterest != 806_12 || m.INT.Interest+m.INT.TreasuryInterest != 2_950_00 {
		t.Errorf("1099-INT: %+v", m.INT)
	}
	if len(m.B.Sales) != 1 || m.B.Sales[0].Proceeds != 148_392_55 || m.B.Sales[0].CostBasis != 143_388_31 ||
		m.B.Sales[0].Form8949Box != "D" || !m.B.Sales[0].BasisReported ||
		m.B.StatementProceeds != 148_392_55 || m.B.StatementCostBasis != 143_388_31 {
		t.Errorf("1099-B: %+v", m.B)
	} else if gain := m.B.Sales[0].Proceeds - m.B.Sales[0].CostBasis; gain != 5_004_24 {
		t.Errorf("gain %d, want 5,004.24", gain)
	}
	if m.R.Person != "spouse" || m.R.Gross != 8_000_00 || !m.R.TaxableNotDetermined || m.R.Taxable != 0 ||
		m.R.FederalWithheld != 800_00 || len(m.R.Codes) != 1 || m.R.Codes[0] != "7" || !m.R.IRASEPSIMPLE {
		t.Errorf("1099-R: %+v", m.R)
	}

	mortgage := decode[model.Form1098](t, b.Documents[3].Data)
	if mortgage.Interest != 8_400_00 || mortgage.PropertyTax != 4_250_00 {
		t.Errorf("1098: %+v", mortgage)
	}
	// "Property tax and state income tax 21,100" (final-ux 3.4 D2).
	if taxes := harold.States[0].StateTax + maria.States[0].StateTax + mortgage.PropertyTax; taxes != 21_100_00 {
		t.Errorf("state and property taxes %d, want 21,100", taxes)
	}
	if hsa := decode[model.Form5498SA](t, b.Documents[5].Data); hsa.Contributions != 6_000_00 {
		t.Errorf("5498-SA: %+v", hsa)
	}
}

func checkDetails(t *testing.T, s *server, h, y string) {
	var b bundle
	s.want(200, "GET", y, nil, &b)
	var p store.Section
	s.want(200, "GET", h+"/sections/people", nil, &p)
	people := decode[model.People](t, p.Data)
	if people.Taxpayer.FirstName != "Harold" || people.Spouse == nil || people.Spouse.FirstName != "Maria" || len(people.Dependents) != 2 ||
		people.Dependents[0].FirstName != "Leo" || people.Dependents[1].FirstName != "Sofia" {
		t.Fatalf("people: %+v", people)
	}
	// Ages on Nov 1, 2026: Harold 62, Maria 60, Leo 19, Sofia 15.
	for _, c := range []struct {
		name, birth string
		age         int
	}{{"Harold", people.Taxpayer.BirthDate, 62}, {"Maria", people.Spouse.BirthDate, 60},
		{"Leo", people.Dependents[0].BirthDate, 19}, {"Sofia", people.Dependents[1].BirthDate, 15}} {
		born, err := time.Parse(time.DateOnly, c.birth)
		if err != nil {
			t.Fatalf("%s's birth date %q", c.name, c.birth)
		}
		age := 2026 - born.Year()
		if time.Date(2026, born.Month(), born.Day(), 0, 0, 0, 0, time.UTC).After(time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)) {
			age--
		}
		if age != c.age {
			t.Errorf("%s is %d on Nov 1, 2026, want %d", c.name, age, c.age)
		}
	}
	prof := decode[model.Profile](t, b.Sections["profile"].Data)
	if prof.FilingStatus != "mfj" || prof.Address.City != "Portland" || prof.Address.State != "OR" || prof.DigitalAssets == nil || *prof.DigitalAssets ||
		prof.You.USStatus == nil || !*prof.You.USStatus || prof.Spouse.USStatus == nil || !*prof.Spouse.USStatus {
		t.Errorf("profile: %+v", prof)
	}

	// Gifts to charity 2,050: cash 1,700 (line 12f) and clothes 350.
	gifts := decode[model.Charity](t, b.Sections["charity"].Data).Gifts
	var cash, items model.Cents
	for _, g := range gifts {
		if g.Kind == "cash" {
			cash += g.Amount
		} else {
			items += g.Amount
		}
	}
	if len(gifts) != 3 || cash != 1_700_00 || items != 350_00 || gifts[0].Organization != "St. Jude's" || gifts[0].Date != "2026-03-14" {
		t.Errorf("gifts: %+v", gifts)
	}
	if adj := decode[model.Adjustments](t, b.Sections["adjustments"].Data); len(adj.Educator) != 1 || adj.Educator[0] != (model.PersonAmount{Person: "spouse", Amount: 350_00}) {
		t.Errorf("educator costs: %+v", adj.Educator)
	}
	hsa := decode[model.HSA](t, b.Sections["hsa"].Data)
	if len(hsa.People) != 1 || hsa.People[0].Person != "spouse" || len(hsa.People[0].Coverage) != 12 || hsa.People[0].Coverage[11] != "family" ||
		len(hsa.People[0].Contributions) != 1 || hsa.People[0].Contributions[0].Amount != 6_000_00 {
		t.Errorf("HSA: %+v", hsa)
	}

	// Last year in 8 numbers (2025).
	prior := decode[model.Prior](t, b.Sections["prior"].Data)
	if prior.AGI != 221_132_00 || prior.TotalTax != 27_735_00 || prior.Itemized == nil || *prior.Itemized ||
		prior.ShortTermLossCarryover != 0 || prior.LongTermLossCarryover != 0 || len(prior.CharityCarryovers) != 0 || len(prior.IRABasis) != 0 {
		t.Errorf("last year in 8 numbers: %+v", prior)
	}
	if _, ok := b.Sections["estimates"]; ok {
		t.Errorf("no estimated payments and no refund applied from 2025")
	}

	// Planning details: room for 401(k), losses up to $18,400, gifts planned.
	pl := decode[model.Planning](t, b.Sections["planning"].Data)
	var losses model.Cents
	for _, x := range pl.Investments {
		if x.Value < x.CostBasis {
			losses += x.CostBasis - x.Value
		}
	}
	if losses != 18_400_00 || pl.PlannedGifts != 1_700_00 || len(pl.PriorSocialSecurityWages) != 2 ||
		pl.PriorSocialSecurityWages[0].Amount != 158_400_00 || pl.PriorSocialSecurityWages[0].Employer != "Brightline Logistics" {
		t.Errorf("planning details: losses %d, %+v", losses, pl)
	}
	rev := decode[model.Review](t, b.Sections["review"].Data)
	open := 0
	for _, id := range []string{"people", "questions", "lastYear", "selfEmployment", "tipsOvertime", "otherIncome", "estimates",
		"charity", "retirementHealth", "educator", "medical", "stateLocalTaxes", "mortgage", "carLoan", "childCare", "education", "planning", "choices"} {
		if rev.Topics[id] == "" || rev.Topics[id] == "open" {
			open++
		}
	}
	if open != 1 || rev.Topics["medical"] != "" {
		t.Errorf("Details topics left: %d, want 1 (medical costs): %v", open, rev.Topics)
	}
}

func checkReturn(t *testing.T, res *engine.YearResult) {
	if res.Year != 2026 || res.Kind != "return" || res.Layout != "2026" || res.Plan != nil {
		t.Fatalf("header %d %s %s", res.Year, res.Kind, res.Layout)
	}

	// The result box, word for word (final-ux 2.2, 3.4).
	rb := res.ResultBox
	if rb.State != "refund" || rb.Amount != 1668 || rb.Headline != "Refund so far $1,668" || rb.Second != "Total tax $30,932" ||
		!rb.SoFar || !rb.Estimate || rb.Paid != 32600 || rb.TotalTax != 30932 {
		t.Errorf("result box %+v", rb)
	}
	if rb.Hover != "Total tax $30,932 · paid during the year $32,600 · difference: refund $1,668. “So far” because Harold's W-2 is an estimate and 1 question is open." {
		t.Errorf("hover %q", rb.Hover)
	}
	if res.Tables.Text != "2026 tax amounts published by the IRS (Revenue Procedure 2025-32, Notice 2025-67) · forms: IRS drafts · checked Nov 1, 2026" {
		t.Errorf("dated sources %q", res.Tables.Text)
	}

	// Every Form 1040 line of the right pane of final-ux 3.4 (and the lines
	// of the other forms the design names), the design's value next to the
	// calculator's. Where they differ, the calculator is right; why is
	// written next to it.
	lines := []struct {
		ref          string
		design, want int64
		why          string
	}{
		{"f1040:1a", 214880, 214880, ""},
		{"f1040:2b", 2950, 2950, ""},
		{"f1040:3a", 11206, 11206, ""},
		{"f1040:3b", 12848, 12848, ""},
		{"f1040:4b", 8000, 8000, ""},
		{"f1040:7a", 8922, 8923, scheduleD},
		{"f1040:9", 247600, 247601, scheduleD},
		{"f1040:10", 6350, 6350, ""},
		{"f1040:11a", 241250, 241251, scheduleD},
		{"f1040:12e", 32200, 32200, ""},
		{"f1040:12f", 1700, 1700, ""},
		{"f1040:14", 33900, 33900, ""},
		{"f1040:15", 207350, 207351, scheduleD},
		{"f1040:16", 33632, 33632, ""},
		{"f1040:19", 2700, 2700, ""},
		{"f1040:21", 2700, 2700, ""},
		{"f1040:22", 30932, 30932, ""},
		{"f1040:24a", 30932, 30932, ""},
		{"f1040:24c", 30932, 30932, ""},
		{"f1040:25a", 31800, 31800, ""},
		{"f1040:25b", 800, 800, ""},
		{"f1040:25d", 32600, 32600, ""},
		{"f1040:33", 32600, 32600, ""},
		{"f1040:34", 1668, 1668, ""},
		{"f1040:35a", 1668, 1668, ""},
		{"f1040s1:11", 350, 350, ""},
		{"f1040s1:13", 6000, 6000, ""},
		{"f1040s1:26", 6350, 6350, ""},
		{"f1040sb:4", 2950, 2950, ""},
		{"f1040sb:6", 12848, 12848, ""},
		{"f1040sd:8a.d", 148393, 148393, ""},
		{"f1040sd:8a.e", 143388, 143388, ""},
		{"f1040sd:8a.h", 5004, 5005, scheduleD},
		{"f1040sd:13", 3918, 3918, ""},
		{"f1040sd:16", 8922, 8923, scheduleD},
		{"f1040s8:5", 2200, 2200, ""}, // Sofia's child tax credit
		{"f1040s8:7", 500, 500, ""},   // Leo's credit for other dependents
		{"f1040s8:14", 2700, 2700, ""},
		{"f8889@spouse:2", 6000, 6000, ""},
		{"f8889@spouse:8", 9750, 9750, ""}, // $8,750 family limit + $1,000 catch-up (Maria, 55 or older)
		{"f8889@spouse:13", 6000, 6000, ""},
	}
	for _, c := range lines {
		l := findLine(res, c.ref)
		if l == nil {
			t.Errorf("%s missing (design %d)", c.ref, c.design)
			continue
		}
		if l.Value != c.want {
			t.Errorf("%s = %d, want %d (design %d)", c.ref, l.Value, c.want, c.design)
		}
		if c.design != c.want {
			t.Logf("%-12s design %7d, return %7d: %s", c.ref, c.design, l.Value, c.why)
		}
	}
	// Line 4a: the design shows "4a IRA payouts 8,000", but a payout that is
	// all taxable goes on line 4b only: "If the distribution from your IRA is
	// fully taxable, enter the total distribution on line 4b; don't make an
	// entry on line 4a" (2025 Instructions for Form 1040, lines 4a and 4b).
	// All $8,000 counts as taxable until the question about it is answered.
	if l := findLine(res, "f1040:4a"); l != nil {
		t.Errorf("line 4a has %d; a fully taxable IRA payout goes on line 4b only", l.Value)
	}
	if l := findLine(res, "f1040:4b"); l == nil || l.Question == "" || l.Family != "retirement" {
		t.Errorf("4b should wait on Maria's question: %+v", l)
	}
	if l := findLine(res, "f1040:1a"); l == nil || !l.Estimate || l.Family != "wages" || len(l.Trace) != 2 {
		t.Errorf("1a: %+v", l)
	}
	if l := findLine(res, "f1040:34"); l == nil || !strings.Contains(l.Explain.Math, "Line 24c 30,932") {
		t.Errorf("line 34 should trace to 24c (final-ux 3.6): %+v", l)
	}

	// Line 16, "How it is figured": regular rates on 187,222 = 30,612.84; 15%
	// on the 20,129 of qualified dividends and gains (the design's 20,128 is
	// the Schedule D dollar again); taxable income is over $100,000.
	tot := res.Totals
	if tot.Bracket.OrdinaryIncome != 187222 || tot.Bracket.PreferentialIncome != 20129 || tot.Bracket.CapitalGainRate != 0.15 ||
		tot.Bracket.Rate != 0.22 || tot.Bracket.Room != 24178 || tot.TaxOnNext100 != 22 {
		t.Errorf("bracket %+v, tax on the next $100 %d", tot.Bracket, tot.TaxOnNext100)
	}
	for key, want := range map[string]int64{"ws.qdcg.4": 20129, "ws.qdcg.5": 187222, "ws.qdcg.9": 0, "ws.qdcg.17": 20129, "ws.qdcg.25": 33632} {
		if l := worksheetLine(res, key); l == nil || l.Value != want {
			t.Errorf("worksheet %s: %+v, want %d", key, l, want)
		}
	}
	if fmt.Sprintf("%.1f%%", tot.ShareOfIncome*100) != "12.5%" {
		t.Errorf("share of income %.4f", tot.ShareOfIncome)
	}
	if tot.Itemized != 30344 || tot.Standard != 32200 || tot.CashGifts != 1700 || tot.DeductionKind != "standard" {
		t.Errorf("deductions %+v", tot)
	}

	// The plain summary (final-ux 3.6).
	summary := []struct {
		id      string
		amount  int64
		words   string
		design  string // the design's words, when they differ
		comment string
	}{
		{"totalIncome", 247601, "wages, interest, dividends, IRA payout, gains", "", scheduleD},
		{"adjustments", 6350, "health savings account, teacher costs", "", ""},
		{"agi", 241251, "many limits use this number", "", scheduleD},
		{"deductions", 33900, "standard $32,200 + cash gifts $1,700; $3,556 more than itemizing", "", ""},
		{"taxableIncome", 207351, "", "", scheduleD},
		{"tax", 33632, "22% on regular income; 15% on $20,129 of dividends and gains", "22% on regular income; 15% on $20,128 of dividends and gains", scheduleD},
		{"credits", 2700, "child tax credit (Sofia) and credit for other dependents", "", ""},
		{"otherTaxes", 0, "$8,749 below where the 3.8% investment income tax starts", "$8,750 below where the 3.8% investment income tax starts", "250,000 − 241,251; " + scheduleD},
		{"totalTax", 30932, "12.5% of total income", "", ""},
		{"paid", 32600, "withheld from pay $31,800 and from the IRA payout $800", "", ""},
		// The design's summary gives only the estimate; its own hover (2.2)
		// gives both reasons, as the return does.
		{"result", 1668, "“so far”: Harold's W-2 is an estimate and 1 question is open", "\"so far\": Harold's W-2 is an estimate", "both reasons, as the design's hover"},
	}
	rows := map[string]engine.SummaryRow{}
	for _, r := range res.Summary {
		rows[r.ID] = r
	}
	for _, c := range summary {
		r, ok := rows[c.id]
		if !ok {
			t.Errorf("summary row %s missing", c.id)
			continue
		}
		if r.Amount != c.amount || r.Words != c.words {
			t.Errorf("summary %s: %d %q, want %d %q", c.id, r.Amount, r.Words, c.amount, c.words)
		}
		if c.design != "" {
			t.Logf("summary %-13s design %q, return %q: %s", c.id, c.design, r.Words, c.comment)
		}
	}
	if rows["result"].Label != "Refund so far" || rows["totalTax"].Tag != "24a" {
		t.Errorf("summary labels: %+v / %+v", rows["result"], rows["totalTax"])
	}

	// The forms of the return, in the IRS order, with their attachment
	// sequence numbers (final-ux 3.6 tabs, 3.8 "Mail to the IRS").
	var tabs []string
	for _, f := range res.Forms {
		tabs = append(tabs, fmt.Sprintf("%s %s", f.ID, f.Sequence))
	}
	if got := strings.Join(tabs, " · "); got != "f1040  · f1040s1 01 · f1040sb 08 · f1040sd 12 · f1040s8 47 · f8889 52" {
		t.Errorf("forms: %s", got)
	}
	states := map[string]engine.FormState{}
	for _, f := range res.AllForms {
		states[f.ID] = f
	}
	// "Schedule A: not used, the standard deduction is larger".
	if a := states["f1040sa"]; a.State != "unused" || !strings.HasPrefix(a.Reason, "Not used") || !strings.Contains(a.Reason, "30,344") {
		t.Errorf("Schedule A: %+v", a)
	}
	if f := states["f8949"]; f.State != "notNeeded" || !strings.Contains(f.Reason, "every sale was reported with its cost and needs no changes") {
		t.Errorf("Form 8949: %+v", f)
	}

	// The deduction meter, word for word (final-ux 3.5).
	if res.Meter.Words != "Standard deduction $32,200 + cash gifts for people who don't itemize $1,700 = $33,900, used · itemizing $30,344 ($3,556 less)" {
		t.Errorf("meter %q", res.Meter.Words)
	}

	// Your numbers (final-ux 3.5).
	numbers := map[string]int64{}
	for _, g := range res.Numbers {
		for _, r := range g.Rows {
			numbers[g.ID+"/"+r.Label] = r.Amount
		}
	}
	for k, want := range map[string]int64{
		"income/Wages": 214880, "income/Interest": 2950, "income/Dividends": 12848, "income/IRA payouts": 8000,
		"income/Capital gain or loss": 8923, // design 8,922: scheduleD
		"adjustments/Health savings":  6000, "adjustments/Educator costs": 350,
		"deduction/Standard": 32200, "deduction/Cash gifts, line 12f": 1700, "deduction/Itemizing": 30344,
		"credits/Credits": 2700, "payments/Withheld": 32600,
	} {
		if got, ok := numbers[k]; !ok || got != want {
			t.Errorf("your numbers %s = %d, want %d", k, got, want)
		}
	}

	// What is still open (final-ux 3.4, 3.6): Harold's W-2 is an estimate,
	// and Maria's IRA payout waits on a question; nothing is expected.
	if res.Status.Estimates != 1 || res.Status.Questions != 1 || res.Status.Expected != 0 || len(res.Status.Items) != 2 {
		t.Fatalf("status %+v", res.Status)
	}
	if it := res.Status.Items[0]; it.Code != "D01" || it.Title != "Harold's W-2 is an estimate" {
		t.Errorf("estimate %+v", it)
	}
	if it := res.Status.Items[1]; it.Code != "D06" || it.Title != "Is all of Maria's $8,000 IRA payout taxable?" ||
		it.Assumption != "We count all of it until you answer." || it.Person != "spouse" {
		t.Errorf("question %+v", it)
	}

	// Where the boxes go (final-ux 3.4, 4.1 rule 3).
	tags := map[string]engine.BoxDestination{}
	for _, b := range res.Boxes {
		if b.DocumentID > 0 {
			tags[fmt.Sprintf("%d:%s", b.DocumentID, b.Field)] = b
		}
	}
	for _, c := range []struct {
		key, tag string
		used     bool
		why      string
	}{
		{"1:box1", "→ 1a", true, ""},
		{"1:box2", "→ 25a", true, ""},
		{"1:states.0.stateTax", "→ Schedule A 5a", false, "not used: the standard deduction is larger"},
		{"3:div.box1a", "→ 3b", true, ""},
		{"3:div.box1b", "→ 3a", true, ""},
		{"3:div.box2a", "→ 7a through Schedule D", true, ""},
		{"3:int.box1", "→ 2b", true, ""},
		{"3:int.box3", "→ 2b", true, ""},
		{"3:r.box4", "→ 25b", true, ""},
		{"4:box1", "→ Schedule A 8a", false, "not used: the standard deduction is larger"},
		{"6:box2", "", false, "Not needed to file"},
	} {
		b, ok := tags[c.key]
		if !ok {
			t.Errorf("box %s missing", c.key)
			continue
		}
		if (c.tag != "" && b.Tag != c.tag) || b.Used != c.used || !strings.HasPrefix(b.Why, c.why) || (c.why == "" && b.Why != "") {
			t.Errorf("box %s: %q used=%v %q, want %q used=%v %q", c.key, b.Tag, b.Used, b.Why, c.tag, c.used, c.why)
		}
	}
	if b := tags["3:div.box3"]; b.Used || !strings.HasPrefix(b.Why, "Not taxed") {
		t.Errorf("nondividend distributions: %+v", b)
	}

	// Last year in 8 numbers reaches the return: the safe amount to pay
	// during 2026 is 90% of this year's tax (27,839), below 110% of 2025's
	// (30,509), and Changes from 2025 has only the 8 numbers to compare.
	if s := res.Sources["prior:agi"]; s.Cents != 221_132_00 {
		t.Errorf("2025 adjusted gross income %+v", s)
	}
	if s := res.Sources["prior:totalTax"]; s.Cents != 27_735_00 {
		t.Errorf("2025 total tax %+v", s)
	}
	if l := worksheetLine(res, "ws.es.required"); l == nil || l.Value != 27839 {
		t.Errorf("safe amount for 2026: %+v", l)
	}
	if c := res.Changes; c == nil || !c.Short || c.From != 2025 {
		t.Errorf("changes from 2025: %+v", c)
	}
	// The room left in Maria's health savings account: $3,750 (R03).
	if l := worksheetLine(res, "ws.hsa.spouse.room"); l == nil || l.Value != 3750 {
		t.Errorf("HSA room left: %+v", l)
	}
}

// TestLastYearIsA2025Return figures the 2025 return the sample's "Last year in
// 8 numbers" come from, entered through the API like any household, and checks
// that its adjusted gross income and total tax are the two numbers saved.
func TestLastYearIsA2025Return(t *testing.T) {
	s := newServer(t)
	var sampleHH store.Summary
	s.want(201, "POST", "/api/households/sample", map[string]any{}, &sampleHH)
	var priorSec store.Section
	s.want(200, "GET", "/api/h/"+sampleHH.ID+"/y/2026/sections/prior", nil, &priorSec)
	saved := decode[model.Prior](t, priorSec.Data)

	var hh store.Summary
	s.want(201, "POST", "/api/households", map[string]any{"name": "Ferrante household 2025", "year": 2025, "yearKind": "return"}, &hh)
	h := "/api/h/" + hh.ID
	y := h + "/y/2025"
	var people store.Section
	s.want(200, "GET", "/api/h/"+sampleHH.ID+"/sections/people", nil, &people)
	s.want(200, "PUT", h+"/sections/people", map[string]any{"rev": 0, "data": people.Data}, nil)
	put := func(name string, body any) {
		t.Helper()
		s.want(200, "PUT", y+"/sections/"+name, map[string]any{"rev": 0, "data": body}, nil)
	}
	put("profile", model.Profile{Married: ptr(true), FilingStatus: "mfj",
		Address:       model.Address{Street: "418 Alder Lane", City: "Portland", State: "OR", ZIP: "97214"},
		DigitalAssets: ptr(false), ForeignAccounts: ptr(false), ForeignTrust: ptr(false), Deduction: "auto",
		Dependents: []model.DependentYear{
			{Person: "leo", MonthsLivedWithYou: 12, LivedInUS: true, Student: true, YouProvidedSupport: ptr(true)},
			{Person: "sofia", MonthsLivedWithYou: 12, LivedInUS: true, YouProvidedSupport: ptr(true)},
		}})
	put("adjustments", model.Adjustments{Educator: []model.PersonAmount{{Person: "spouse", Amount: 300_00}}})
	family := make([]string, 12)
	for i := range family {
		family[i] = "family"
	}
	put("hsa", model.HSA{People: []model.HSAPerson{{Person: "spouse", Coverage: family,
		Contributions: []model.Contribution{{Date: "2025-04-11", Amount: 5_600_00}}}}})
	docs := []map[string]any{
		{"kind": "w2", "label": "W-2 Brightline Logistics", "owner": "taxpayer", "data": model.FormW2{
			DocBase: model.DocBase{Status: "paper"}, IssuerName: "Brightline Logistics", IssuerTIN: "12-3456789",
			Wages: 146_300_00, FederalWithheld: 22_180_00, SocialSecurityWages: 158_400_00, SocialSecurityTax: 9_820_80,
			MedicareWages: 158_400_00, MedicareTax: 2_296_80, Codes: []model.W2Code{{Code: "D", Amount: 12_100_00}}, RetirementPlan: true}},
		{"kind": "w2", "label": "W-2 Lakeview School District", "owner": "spouse", "data": model.FormW2{
			DocBase: model.DocBase{Status: "paper"}, IssuerName: "Lakeview School District", IssuerTIN: "93-1234567",
			Wages: 60_420_00, FederalWithheld: 7_240_00, SocialSecurityWages: 64_420_00, SocialSecurityTax: 3_994_04,
			MedicareWages: 64_420_00, MedicareTax: 934_09, Codes: []model.W2Code{{Code: "E", Amount: 4_000_00}}, RetirementPlan: true}},
		{"kind": "composite", "label": "Meridian Brokerage statement", "owner": "joint", "data": model.CompositeStatement{
			DocBase: model.DocBase{Status: "paper"}, Issuer: model.Issuer{IssuerName: "Meridian Brokerage", AccountNumber: "4471"},
			INT: &model.Boxes1099INT{Interest: 2_780_00},
			DIV: &model.Boxes1099DIV{OrdinaryDividends: 12_160_00, QualifiedDividends: 10_510_00, CapitalGainDist: 3_460_00},
			B: &model.Boxes1099B{Sales: []model.Sale{{Form8949Box: "D", Description: "Long-term sales, cost reported to the IRS",
				DateAcquired: "various", DateSold: "various", Proceeds: 96_412_00, CostBasis: 94_500_00, Term: "long", BasisReported: true, Summary: true}}},
		}},
	}
	for _, d := range docs {
		s.want(201, "POST", y+"/documents", d, nil)
	}
	var res engine.YearResult
	s.want(200, "GET", y+"/result", nil, &res)
	// By hand, with the 2025 amounts (Revenue Procedure 2024-40 as changed by
	// Public Law 119-21): total income 146,300 + 60,420 + 2,780 + 12,160 +
	// (3,460 + 1,912) = 227,032; adjustments 5,600 + 300 = 5,900; adjusted
	// gross income 221,132; less the 31,500 standard deduction, taxable
	// income 189,632, of which 10,510 + 5,372 = 15,882 is taxed at 15%
	// (2,382.30) and 173,750 at the regular rates (2,385 + 8,772 + 16,896 =
	// 28,053); tax 30,435 less 2,700 of child credits (Sofia $2,200, Leo $500)
	// = 27,735, with no other taxes.
	if res.Totals.AGI != 221132 || res.Totals.TotalTax != 27735 || res.Totals.Tax != 30435 || res.Totals.Credits != 2700 || res.Totals.Standard != 31500 {
		t.Errorf("2025 return: %+v", res.Totals)
	}
	if int64(saved.AGI) != res.Totals.AGI*100 || int64(saved.TotalTax) != res.Totals.TotalTax*100 {
		t.Errorf("Last year in 8 numbers %d / %d, the 2025 return %d / %d", saved.AGI, saved.TotalTax, res.Totals.AGI, res.Totals.TotalTax)
	}
	if res.Totals.DeductionKind != "standard" || saved.Itemized == nil || *saved.Itemized {
		t.Errorf("2025 deduction %s, saved itemized %v", res.Totals.DeductionKind, saved.Itemized)
	}
}

func ptr[T any](v T) *T { return &v }

// The sample package builds through a running server too, not only through
// the server's own process.
func TestBuildThroughARemoteServer(t *testing.T) {
	s := newServer(t)
	c := sample.Remote(s.url, nil)
	hh, err := sample.Build(t.Context(), c)
	if err != nil {
		t.Fatal(err)
	}
	var res engine.YearResult
	s.want(200, "GET", "/api/h/"+hh.ID+"/y/2026/result", nil, &res)
	if res.ResultBox.Headline != "Refund so far $1,668" || res.Totals.TotalTax != 30932 {
		t.Errorf("result box %+v", res.ResultBox)
	}
	// Build alone does not make it the sample: only Ensure records it.
	code, body := s.call("POST", "/api/households/"+hh.ID+"/sample/reset", map[string]any{})
	if code != 409 {
		t.Errorf("reset of a household the registry doesn't name: %d %s", code, body)
	}
}

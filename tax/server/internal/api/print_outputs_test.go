package api

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"seriextax/internal/engine"
	"seriextax/internal/httpx"
	"seriextax/internal/identity"
	"seriextax/internal/model"
	"seriextax/internal/printing"
	"seriextax/internal/sample"
	"seriextax/internal/store"
)

// These checks produce real PDFs from real household files. They exercise
// the sample builder used by the app and the calculation/printing pipeline;
// live-server and browser checks remain separate tests.
func TestThreeHouseholdsPrintedOutputs(t *testing.T) {
	ctx := context.Background()
	mgr, err := store.NewManager(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(mgr.CloseAll)
	mgr.SetValidator(model.Validator{})
	mgr.SetAutoBackups(false)
	eng := engine.New(mgr, engine.Options{Now: func() time.Time { return time.Date(2026, 11, 1, 10, 0, 0, 0, time.Local) }})
	rt := httpx.NewRouter(mgr)
	Register(rt, mgr)
	RegisterEngine(rt, mgr, eng)
	sum, err := sample.Build(ctx, sample.InProcess(httpx.Guard(rt.Mux, nil)))
	if err != nil {
		t.Fatal(err)
	}
	ferrante, err := mgr.Open(sum.ID)
	if err != nil {
		t.Fatal(err)
	}
	ids, err := identity.For(mgr.Dir())
	if err != nil {
		t.Fatal(err)
	}
	p := printing.New(eng, ids)
	output := os.Getenv("SXT_REVIEW_PDF_DIR")
	if output == "" {
		output = t.TempDir()
	}
	if err = os.MkdirAll(output, 0700); err != nil {
		t.Fatal(err)
	}
	makeHousehold := func(name, people string, sections map[string]string, docs []struct{ kind, owner, data string }) *store.Household {
		id, err := mgr.Create(ctx, name, 2026, store.KindReturn)
		if err != nil {
			t.Fatal(err)
		}
		h, err := mgr.Open(id)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = h.PutSection(ctx, 0, "people", 0, json.RawMessage(people)); err != nil {
			t.Fatal(err)
		}
		for name, data := range sections {
			if _, err = h.PutSection(ctx, 2026, name, 0, json.RawMessage(data)); err != nil {
				t.Fatal(err)
			}
		}
		for _, doc := range docs {
			if _, err = h.AddDocument(ctx, 2026, doc.kind, doc.kind, doc.owner, json.RawMessage(doc.data)); err != nil {
				t.Fatal(err)
			}
		}
		return h
	}
	address := `"address":{"street":"1 Main St","city":"Seattle","state":"WA","zip":"98101"}`
	freelancer := makeHousehold("Park household", `{"taxpayer":{"firstName":"Lee","lastName":"Park","birthDate":"1988-04-02","idKind":"ssn"},"dependents":[]}`, map[string]string{
		"profile":   `{"married":false,"filingStatus":"single",` + address + `,"digitalAssets":false,"deduction":"auto"}`,
		"business":  `{"businesses":[{"id":"b1","owner":"taxpayer","name":"Park Design","description":"Graphic design","code":"541430","accountingMethod":"cash","materiallyParticipated":true,"grossReceipts":1000000,"expenses":{"supplies":120000,"office":80000,"advertising":50000}}]}`,
		"estimates": `{"payments":[{"date":"2026-04-15","amount":200000,"status":"paid","paidBy":"taxpayer"},{"date":"2026-06-15","amount":200000,"status":"paid","paidBy":"taxpayer"}]}`,
	}, []struct{ kind, owner, data string }{
		{"1099nec", "taxpayer", `{"status":"paper","issuerName":"Acme Corp","issuerTin":"91-1111111","box1":4000000,"reportAs":"business","businessId":"b1"}`},
		{"1099k", "taxpayer", `{"status":"paper","issuerName":"PayFast","issuerTin":"91-2222222","box1a":1200000,"reportAs":"business","businessId":"b1"}`},
	})
	retirees := makeHousehold("Ames household", `{"taxpayer":{"firstName":"Walt","lastName":"Ames","birthDate":"1952-02-10","idKind":"ssn"},"spouse":{"firstName":"June","lastName":"Ames","birthDate":"1953-06-30","idKind":"ssn"},"dependents":[]}`, map[string]string{
		"profile":  `{"married":true,"filingStatus":"mfj",` + address + `,"digitalAssets":false,"deduction":"auto"}`,
		"itemized": `{"stateIncomeTax":700000}`,
		"charity":  `{"gifts":[{"id":"g1","organization":"Red Cross","date":"2026-05-01","kind":"cash","amount":1600000}]}`,
	}, []struct{ kind, owner, data string }{
		{"ssa1099", "taxpayer", `{"status":"paper","box3":3000000,"box5":3000000}`},
		{"ssa1099", "spouse", `{"status":"paper","box3":2000000,"box5":2000000}`},
		{"1099r", "taxpayer", `{"status":"paper","issuerName":"Harbor Funds","issuerTin":"91-3333333","box1":4000000,"box2a":4000000,"box4":400000,"box7":["7"],"iraSepSimple":true}`},
		{"1099int", "joint", `{"status":"paper","issuerName":"Harbor Bank","box1":300000}`},
		{"1098", "joint", `{"status":"paper","issuerName":"Harbor Bank","box1":1400000,"propertyTax":900000}`},
	})
	for _, hh := range []struct {
		name string
		h    *store.Household
	}{{"ferrante", ferrante}, {"freelancer", freelancer}, {"retirees", retirees}} {
		t.Run(hh.name, func(t *testing.T) {
			run, err := eng.Prepare(ctx, hh.h, 2026, nil)
			if err != nil {
				t.Fatal(err)
			}
			if hh.name == "ferrante" && (run.Result.Totals.TotalTax != 30932 || run.Result.Totals.Refund != 1668) {
				t.Fatalf("sample return changed: %+v", run.Result.Totals)
			}
			t.Logf("tax %d refund %d owed %d", run.Result.Totals.TotalTax, run.Result.Totals.Refund, run.Result.Totals.Owed)
			pk, err := p.Package(ctx, hh.h, 2026, "return", 0)
			if err != nil {
				t.Fatal(err)
			}
			save := func(label string, file *printing.File) {
				path := filepath.Join(output, hh.name+"-"+label+".pdf")
				if err := os.WriteFile(path, file.PDF, 0600); err != nil {
					t.Fatal(err)
				}
				text, err := exec.Command("pdftotext", "-layout", path, "-").Output()
				if err != nil {
					t.Fatal(err)
				}
				if !strings.Contains(string(text), "2026") || len(file.PDF) < 500 {
					t.Fatalf("empty or wrong-year PDF %s", path)
				}
				if label == "irs" || label == "yours" {
					amount := strconv.FormatInt(run.Result.Totals.TotalTax, 10)
					comma := amount
					if len(amount) > 3 {
						comma = amount[:len(amount)-3] + "," + amount[len(amount)-3:]
					}
					if !strings.Contains(string(text), amount) && !strings.Contains(string(text), comma) {
						t.Errorf("%s omits total tax %s", path, amount)
					}
				}
				t.Logf("%s: %d pages", path, file.Pages)
			}
			for _, row := range pk.Files {
				if !row.Needed || row.ID == "report" || row.ID == "corrected" {
					continue
				}
				file, err := p.Save(ctx, hh.h, 2026, engine.SaveRequest{File: row.ID, Copy: "draft"})
				if err != nil {
					t.Fatalf("%s: %v", row.ID, err)
				}
				save(row.ID, file)
			}
			if hh.name == "ferrante" {
				planID, err := strconv.ParseInt(run.Data.Sections.Planning.ChosenPlan, 10, 64)
				if err != nil {
					t.Fatal(err)
				}
				planned, err := eng.Prepare(ctx, hh.h, 2026, &engine.PlanRequest{Scenario: planID})
				if err != nil {
					t.Fatal(err)
				}
				if planned.Result.Totals.TotalTax != 24919 || planned.Result.Totals.Refund != 4533 {
					t.Fatalf("sample plan changed: %+v", planned.Result.Totals)
				}
				t.Logf("sample Max savings: tax %d refund %d", planned.Result.Totals.TotalTax, planned.Result.Totals.Refund)
				fl, err := p.Report(ctx, hh.h, 2026, engine.ReportRequest{})
				if err != nil {
					t.Fatal(err)
				}
				save("report", fl)
				fl, err = p.Save(ctx, hh.h, 2026, engine.SaveRequest{File: "irs", Copy: "plan", Plan: planID})
				if err != nil {
					t.Fatal(err)
				}
				save("plan", fl)
			}
		})
	}
}

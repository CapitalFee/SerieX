package engine

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"seriextax/internal/apperr"
	"seriextax/internal/model"
)

func TestBringInUnavailableIsNormal(t *testing.T) {
	mgr := newStore(t)
	h := newFerrante(t, mgr)
	e := newEngine(mgr)
	sources, err := e.BringInSources(context.Background(), h, 2026)
	if err != nil {
		t.Fatal(err)
	}
	if sources.Payroll.Reachable || sources.Books.Reachable || sources.Payroll.Choices == nil || sources.Books.Choices == nil || sources.Payroll.Message == "" || sources.Books.Message == "" {
		t.Fatalf("unavailable sources: %+v", sources)
	}
	_, err = e.BringIn(context.Background(), h, 2026, BringInRequest{Ref: "payroll:company:1:2026", Person: "taxpayer"}, false)
	if ae := apperr.As(err); ae == nil || ae.Code != apperr.CodeConflict {
		t.Fatalf("want source-unavailable conflict, got %v", err)
	}
}

func TestImportReferencesCannotNamePathsOrHosts(t *testing.T) {
	for _, ref := range []string{"https://example.com", "payroll:../../secret:1:2026", "books:company:2025", "payroll:company:0:2026", "payroll:company:1:2026?year=2025", "books:company:2026/../2025"} {
		if _, err := parseImportRef(ref, 2026); err == nil {
			t.Errorf("accepted %s", ref)
		}
	}
	for _, ref := range []string{"payroll:company:17:2026", "books:company:2026"} {
		if _, err := parseImportRef(ref, 2026); err != nil {
			t.Errorf("%s: %v", ref, err)
		}
	}
}

func TestPayrollReplacementRefreshAndDuplicate(t *testing.T) {
	ctx := context.Background()
	mgr := newStore(t)
	h := newFerrante(t, mgr)
	e := newEngine(mgr)
	id := docID(t, h, 2026, "W-2 Brightline Logistics")
	current, err := h.Document(ctx, 2026, id)
	if err != nil {
		t.Fatal(err)
	}
	var source model.FormW2
	if err = json.Unmarshal(current.Data, &source); err != nil {
		t.Fatal(err)
	}
	ref := "payroll:company:17:2026"
	source.SourceRef = ref
	source.Origin = "payroll"
	source.Status = "paper"
	source.Estimate = nil
	source.PayStub = nil
	source.Wages += 10000
	req := BringInRequest{Ref: ref, Person: "taxpayer", Document: id}
	result, err := e.saveImportedPayroll(ctx, h, 2026, req, &source, "Harold", &current, false, false)
	if err != nil {
		t.Fatal(err)
	}
	if result.Document != id {
		t.Fatal("replacement created a second document")
	}
	docs, err := h.Documents(ctx, 2026)
	if err != nil {
		t.Fatal(err)
	}
	if len(docs) != len(ferranteDocs) {
		t.Fatalf("document count %d", len(docs))
	}
	// Importing the same employee again stops before making a source request.
	_, err = e.BringIn(ctx, h, 2026, BringInRequest{Ref: ref, Person: "taxpayer"}, false)
	if ae := apperr.As(err); ae == nil || ae.Code != apperr.CodeConflict || !strings.Contains(ae.Message, "already linked") {
		t.Fatalf("duplicate not blocked: %v", err)
	}
	current, err = h.Document(ctx, 2026, id)
	if err != nil {
		t.Fatal(err)
	}
	source.Wages += 20000
	_, err = e.saveImportedPayroll(ctx, h, 2026, req, &source, "Harold", &current, true, false)
	if ae := apperr.As(err); ae == nil || ae.Code != apperr.CodeConfirm || !strings.Contains(ae.Message, "Box 1") {
		t.Fatalf("want diff confirmation: %v", err)
	}
	after, err := h.Document(ctx, 2026, id)
	if err != nil {
		t.Fatal(err)
	}
	if after.Rev != current.Rev {
		t.Fatal("refresh wrote before confirmation")
	}
	_, err = e.saveImportedPayroll(ctx, h, 2026, req, &source, "Harold", &current, true, true)
	if err != nil {
		t.Fatal(err)
	}
	_, err = e.saveImportedPayroll(ctx, h, 2026, req, &source, "Harold", &current, true, true)
	if ae := apperr.As(err); ae == nil || ae.Field != "rev" {
		t.Fatalf("stale save did not conflict: %v", err)
	}
}

func TestBusinessNetProfitAndLossDoNotDoubleDeduct(t *testing.T) {
	for _, amount := range []model.Cents{1200000, -120000} {
		t.Run(importMoney(amount), func(t *testing.T) {
			ctx := context.Background()
			mgr := newStore(t)
			h := newFerrante(t, mgr)
			e := newEngine(mgr)
			sec, err := h.Section(ctx, 2026, model.SectionBusiness)
			if err != nil {
				t.Fatal(err)
			}
			data := model.Business{}
			result, err := e.saveImportedBusiness(ctx, h, 2026, BringInRequest{Ref: "books:company:2026", Person: "taxpayer"}, sec, &data, -1, "Design studio", amount, false, false)
			if err != nil {
				t.Fatal(err)
			}
			if result.Business == "" || len(data.Businesses) != 1 {
				t.Fatal("no linked business")
			}
			b := data.Businesses[0]
			var got model.Cents
			got = b.GrossReceipts
			for _, x := range b.OtherExpenses {
				got -= x.Amount
			}
			if got != amount {
				t.Fatalf("net %d want %d", got, amount)
			}
			old := b
			old.Expenses.Office = 20000
			old.GrossReceipts = 3000000
			next := importedBusinessBody(old, "books:company:2026", "Design studio", "taxpayer", amount)
			if next.Expenses.Office != 0 {
				t.Fatal("expenses deducted again from net profit")
			}
			nextSection, err := h.Section(ctx, 2026, model.SectionBusiness)
			if err != nil {
				t.Fatal(err)
			}
			_, err = e.saveImportedBusiness(ctx, h, 2026, BringInRequest{Ref: "books:company:2026", Business: b.ID}, nextSection, &data, 0, "Design studio", amount+10000, true, false)
			if ae := apperr.As(err); ae == nil || ae.Code != apperr.CodeConfirm {
				t.Fatalf("no refresh confirmation: %v", err)
			}
		})
	}
}

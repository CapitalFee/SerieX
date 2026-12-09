package printing

import (
	"encoding/json"
	"strings"
	"testing"

	"seriextax/internal/engine"
	"seriextax/internal/forms"
)

// Exercise the real store, calculator, form filler and PDF reader together.
// The map must follow the actual PDF, including Your copy's leading pages.
func TestPreviewMapMatchesPDF(t *testing.T) {
	requirePoppler(t)
	f := newFixture(t, nov1)
	for _, file := range []string{FileIRS, FileYours, FileExtension} {
		t.Run(file, func(t *testing.T) {
			req := engine.SaveRequest{File: file, Copy: CopyFinal, Identity: ferranteIdentity(), Remember: true}
			m, err := f.p.PreviewMap(f.ctx, f.h, f.year, req)
			if err != nil {
				t.Fatal(err)
			}
			pdf, err := f.p.Preview(f.ctx, f.h, f.year, req)
			if err != nil {
				t.Fatal(err)
			}
			if len(m.Pages) != pdf.Pages || len(m.Pages) != pdfInfoPages(t, pdf.PDF) {
				t.Fatalf("map %d pages; preview %d", len(m.Pages), pdf.Pages)
			}
			boxes := 0
			for i, page := range m.Pages {
				if page.Page != i+1 || page.Width <= 0 || page.Height <= 0 || page.Boxes == nil {
					t.Fatalf("invalid page %+v", page)
				}
				for _, box := range page.Boxes {
					boxes++
					if box.X < 0 || box.Y < 0 || box.W <= 0 || box.H <= 0 || box.X+box.W > page.Width || box.Y+box.H > page.Height || box.Ref == "" || box.Family == "" {
						t.Errorf("invalid box on page %d: %+v", i+1, box)
					}
					if box.Ref == "f1040:1a" {
						if box.Text != "214,880" || box.Family != "wages" {
							t.Errorf("wages %+v", box)
						}
						rev, _ := forms.Lookup(f.year, "f1040")
						field, _ := rev.Field("1a")
						if box.X != field.Rect[0] || box.Y != page.Height-field.Rect[3] {
							t.Errorf("wrong coordinate origin: %+v field %+v", box, field.Rect)
						}
						if !strings.Contains(pdfText(t, pdf.PDF, page.Page, page.Page), "214,880") {
							t.Errorf("wage highlight points at a page without wages")
						}
					}
				}
			}
			if boxes == 0 {
				t.Fatal("no amount boxes")
			}
			if file == FileYours && (m.Pages[0].Form != "" || len(m.Pages[0].Boxes) != 0) {
				t.Error("Read me first was mistaken for a Form 1040 page")
			}
			raw, _ := json.Marshal(m)
			for _, secret := range []string{"123456789", "123-45-6789", "246810", "4400-0512-34"} {
				if strings.Contains(string(raw), secret) {
					t.Errorf("preview map contains identity value")
				}
			}
		})
	}
	copies, err := f.p.Copies(f.ctx, f.h, f.year)
	if err != nil || len(copies) != 0 {
		t.Fatalf("preview recorded a save: %+v, %v", copies, err)
	}
	remembered, err := f.p.Remembered(f.ctx, f.h)
	if err != nil || remembered.Remembered {
		t.Fatalf("preview remembered identity: %+v, %v", remembered, err)
	}
}

func TestPreviewMapPaymentVouchersAndPlan(t *testing.T) {
	requirePoppler(t)
	f := newFixture2025(t, mar1)
	req := engine.SaveRequest{File: FilePayments, Copy: CopyDraft, Vouchers: &engine.VoucherChoice{Kind: "chosen", Amounts: []int64{1000, 1200, 1400, 1600}}}
	m, err := f.p.PreviewMap(f.ctx, f.h, f.year, req)
	if err != nil {
		t.Fatal(err)
	}
	pdf, err := f.p.Preview(f.ctx, f.h, f.year, req)
	if err != nil {
		t.Fatal(err)
	}
	if len(m.Pages) != pdfInfoPages(t, pdf.PDF) {
		t.Fatal("voucher page count differs from PDF")
	}
	amounts := map[string]bool{}
	for _, p := range m.Pages {
		if p.Form != "f1040es" {
			t.Errorf("unexpected payment form %q", p.Form)
		}
		for _, b := range p.Boxes {
			if strings.HasPrefix(b.Ref, "f1040es:voucher") && strings.HasSuffix(b.Ref, ".amount") {
				amounts[b.Text] = true
				if b.Family != "paid" {
					t.Errorf("voucher family %q", b.Family)
				}
			}
		}
	}
	for _, amount := range []string{"1,000", "1,200", "1,400", "1,600"} {
		if !amounts[amount] {
			t.Errorf("missing voucher amount %s", amount)
		}
	}
	scenario, err := f.h.AddScenario(f.ctx, f.year, "Practice", json.RawMessage(`{"strategies":[],"notes":""}`))
	if err != nil {
		t.Fatal(err)
	}
	m, err = f.p.PreviewMap(f.ctx, f.h, f.year, engine.SaveRequest{File: FileIRS, Copy: CopyPlan, Plan: scenario.ID})
	if err != nil || len(m.Pages) < 2 || m.Pages[0].Form != "f1040" {
		t.Fatalf("plan map %+v, %v", m, err)
	}
}

package forms

import (
	"bytes"
	"context"
	"strings"
	"testing"
)

// A starter map made from a revision's own PDF and map carries every key over unchanged and
// passes the map check.
func TestStarterMapSameForm(t *testing.T) {
	c := context.Background()
	for _, id := range []string{"f1040sc/2026", "f8949/2026dft", "f1040/2025"} {
		old := revisionByID(t, id)
		hdr := Revision{Form: old.Form, Revision: old.Revision, Title: old.Title, Status: old.Status, TaxYear: old.TaxYear,
			Years: old.Years, Created: old.Created, Source: old.Source, CoverPages: old.CoverPages, PrintPages: old.PrintPages}
		r, rep, err := StarterMap(c, old.PDF(), hdr, old, old.PDF())
		if err != nil {
			t.Fatalf("%s: %v", id, err)
		}
		if rep.Review != 0 || rep.New != 0 || len(rep.Dropped) != 0 {
			t.Errorf("%s: %+v", id, rep)
		}
		var buf bytes.Buffer
		if err := r.WriteMap(&buf); err != nil {
			t.Fatal(err)
		}
		parsed, err := ParseMap(buf.Bytes())
		if err != nil {
			t.Fatalf("%s: starter map does not parse: %v", id, err)
		}
		problems, err := CheckMap(c, parsed, old.PDF())
		if err != nil {
			t.Fatal(err)
		}
		for _, p := range problems {
			t.Errorf("%s: %s", id, p)
		}
		for _, f := range old.Fields {
			if nf, ok := parsed.Field(f.Key); !f.Ignored() && (!ok || nf.Name != f.Name || nf.Kind != f.Kind || nf.CombWidth != f.CombWidth) {
				t.Errorf("%s: key %s not carried over as it was: %+v", id, f.Key, nf)
			}
		}
	}
}

// From the 2025 forms to the 2026 drafts (a real change of revision, with renamed and renumbered
// fields): every key carried over without a "?" is the key the 2026 map really has, and the rest
// are marked for review.
func TestStarterMapNewRevision(t *testing.T) {
	c := context.Background()
	for _, form := range []string{"f1040", "f1040s2", "f1040sa", "f8959", "f2441"} {
		old := revisionByID(t, form+"/2025")
		cur := revisionByID(t, form+"/2026dft")
		r, rep, err := StarterMap(c, cur.PDF(), Revision{Form: form, Revision: "2026dft", Title: cur.Title, Status: StatusDraft, TaxYear: 2026, CoverPages: cur.CoverPages}, old, old.PDF())
		if err != nil {
			t.Fatal(err)
		}
		wrong := 0
		for _, f := range r.Fields {
			if f.Unreviewed() || f.Ignored() {
				continue
			}
			var real *Field
			for _, cf := range cur.Fields {
				if cf.Name == f.Name {
					real = cf
				}
			}
			if real == nil || real.Key != f.Key {
				wrong++
				t.Errorf("%s: field %s carried over as %q, the 2026 map says %v", form, f.Name, f.Key, real)
			}
		}
		if r.Pages != cur.Pages || r.PDFPages != cur.PDFPages || r.SHA256 != cur.SHA256 || r.XFA != cur.XFA {
			t.Errorf("%s: header %d %d %v", form, r.Pages, r.PDFPages, r.XFA)
		}
		t.Logf("%s 2025 -> 2026 draft: %d carried, %d to review, %d new, %d dropped, %d wrong", form, rep.Carried, rep.Review, rep.New, len(rep.Dropped), wrong)
	}
}

// The key copy shows each amount box's own key inside it, without the cover sheet.
func TestKeyCopy(t *testing.T) {
	requirePoppler(t)
	for _, id := range []string{"f1040/2026dft", "f1040sd/2025"} {
		r := revisionByID(t, id)
		b, err := KeyCopy(context.Background(), r, r.PDF())
		if err != nil {
			t.Fatal(err)
		}
		pages := bboxPages(t, writeTemp(t, "keys.pdf", b))
		blank := bboxPages(t, writeTemp(t, "blank.pdf", r.PDF()))
		if len(pages) != r.Pages {
			t.Fatalf("%s: %d pages, want %d", id, len(pages), r.Pages)
		}
		n := 0
		for _, f := range r.Fields {
			if f.Kind != KindAmount || f.Placeholder {
				continue
			}
			// The red key of a check box just left of a box can run into it, so other text may
			// show too.
			got := valueText(pages[f.Page-1].charsIn(f.Rect), blank[f.Page-1+r.CoverPages].charsIn(f.Rect))
			if !strings.Contains(got, f.Key) {
				t.Errorf("%s: box %s shows %q", id, f.Key, got)
			}
			n++
		}
		if n == 0 {
			t.Errorf("%s: no amount boxes checked", id)
		}
	}
}

func revisionByID(t *testing.T, id string) *Revision {
	t.Helper()
	for _, r := range revisions(t) {
		if r.ID() == id {
			return r
		}
	}
	t.Fatalf("no revision %s", id)
	return nil
}

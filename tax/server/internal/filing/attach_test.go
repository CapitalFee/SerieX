package filing

import (
	"slices"
	"testing"
)

func TestAttachRules(t *testing.T) {
	type want struct {
		rules []Status // w2, w2c, w2g, 1099r, 2439
		where Status
		order Status
		dont  []Status
	}
	cases := map[int]want{
		// 2025: the 2025 instructions and forms, all final.
		2025: {[]Status{Final, Final, Final, Final, Final}, Final, Final, []Status{Final, Final, Final, Final}},
		// 2026: the draft Form 1040 margin for W-2, W-2G and 1099-R; the
		// W-2c and 2439 forms are used from year to year; the order still
		// comes from the 2025 instructions.
		2026: {[]Status{Draft, Final, Draft, Draft, Final}, Draft, PriorYear, []Status{PriorYear, PriorYear, Draft, Draft}},
		2027: {[]Status{PriorYear, Final, PriorYear, PriorYear, Final}, PriorYear, PriorYear, []Status{PriorYear, PriorYear, PriorYear, PriorYear}},
	}
	for year, w := range cases {
		a, err := AttachRules(year)
		if err != nil {
			t.Fatal(err)
		}
		var kinds []string
		var statuses []Status
		for _, r := range a.Rules {
			kinds = append(kinds, r.Kind)
			statuses = append(statuses, r.Status)
			if r.Copy != "B" || r.Text == "" || r.Source.URL == "" || r.Source.Quote == "" {
				t.Errorf("%d %s: %+v", year, r.Kind, r)
			}
			withheldOnly := r.Kind == PaperW2G || r.Kind == Paper1099R
			if r.OnlyWithheld != withheldOnly || (withheldOnly && r.Box != "4") {
				t.Errorf("%d %s: only when withheld = %v, box %q", year, r.Kind, r.OnlyWithheld, r.Box)
			}
			if (r.Kind == PaperW2c) != (r.With == PaperW2) {
				t.Errorf("%d %s: travels with %q", year, r.Kind, r.With)
			}
		}
		if !slices.Equal(kinds, attachKinds) || !slices.Equal(statuses, w.rules) {
			t.Errorf("%d: rules %v %v, want %v %v", year, kinds, statuses, attachKinds, w.rules)
		}
		var dont []Status
		for _, n := range a.Dont {
			dont = append(dont, n.Status)
		}
		if a.Where.Status != w.where || a.Order.Status != w.order || !slices.Equal(dont, w.dont) {
			t.Errorf("%d: where %s, order %s, don't %v", year, a.Where.Status, a.Order.Status, dont)
		}
	}
}

// The Ferrante household's papers (final-ux 9.5), plus the cases the rules
// name: a W-2c, a W-2c whose W-2 isn't entered, W-2G and 1099-R with and
// without tax withheld, a Form 2439, and kinds that never go with the return.
func TestAttachments(t *testing.T) {
	papers := []Paper{
		{ID: "d1", Kind: "w2", Label: "W-2 from Brightline Logistics"},
		{ID: "d2", Kind: "1099int", Label: "1099-INT from Cascade Credit Union"},
		{ID: "d3", Kind: "W-2", Label: "W-2 from Lakeview School District"},
		{ID: "d4", Kind: "1099r", Label: "1099-R page of the Meridian statement", Withheld: true},
		{ID: "d5", Kind: "1099-R", Label: "1099-R from Columbia Annuity"},
		{ID: "d6", Kind: "w2g", Label: "W-2G from Spirit Mountain", Withheld: true},
		{ID: "d7", Kind: "w2g", Label: "W-2G from the Oregon Lottery"},
		{ID: "d8", Kind: "w2c", Label: "W-2 from Lakeview School District, corrected", Corrects: "d3"},
		{ID: "d9", Kind: "w2c", Label: "W-2c from Harbor Freight Lines", Corrects: "old"},
		{ID: "d10", Kind: "2439", Label: "Form 2439 from Pinecrest Fund"},
		{ID: "d11", Kind: "ssa1099", Label: "SSA-1099"},
	}
	for _, year := range Years() {
		got, err := Attachments(year, papers)
		if err != nil {
			t.Fatal(err)
		}
		want := []struct{ id, why string }{
			{"d1", "Every Form W-2 goes with the return."},
			{"d3", "Every Form W-2 goes with the return."},
			{"d8", "It corrects the W-2 from Lakeview School District, so it goes right behind that W-2."},
			{"d9", "A corrected W-2 goes with the original W-2 it corrects. Attach Copy B of that original too."},
			{"d6", "Federal income tax was withheld (box 4)."},
			{"d4", "Federal income tax was withheld (box 4)."},
			{"d10", "Every Form 2439 goes with the return."},
		}
		if len(got) != len(want) {
			var ids []string
			for _, a := range got {
				ids = append(ids, a.Paper.ID)
			}
			t.Fatalf("%d: attached %v", year, ids)
		}
		for i, w := range want {
			if got[i].Paper.ID != w.id || got[i].Why != w.why || got[i].Copy != "B" || got[i].Rule.Source.URL == "" {
				t.Errorf("%d #%d: %s %q copy %q, want %s %q", year, i+1, got[i].Paper.ID, got[i].Why, got[i].Copy, w.id, w.why)
			}
		}
	}
	if got, _ := Attachments(2026, nil); len(got) != 0 {
		t.Errorf("no papers: %+v", got)
	}
}

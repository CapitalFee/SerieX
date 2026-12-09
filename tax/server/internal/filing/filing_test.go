package filing

import (
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestFactsLoad(t *testing.T) {
	if _, err := loadFacts(); err != nil {
		t.Fatal(err)
	}
	if got, want := Years(), []int{2025, 2026, 2027}; !slices.Equal(got, want) {
		t.Fatalf("Years() = %v, want %v", got, want)
	}
	if d, err := Checked(); err != nil || d.String() != "2026-11-01" {
		t.Errorf("Checked() = %v, %v", d, err)
	}
	if got := len(Places()); got != 60 {
		t.Errorf("%d places, want 60 (50 states, DC, 5 territories, 3 military codes, foreign)", got)
	}
}

// Every place has an address for every form and year, with its source and a
// known status, and the two payment cases differ.
func TestEveryPlaceHasAddresses(t *testing.T) {
	for _, year := range Years() {
		for _, p := range Places() {
			for _, pay := range []bool{false, true} {
				for _, form := range []string{FormF1040, FormF4868} {
					m, err := lookup(year, form, p.Code, pay)
					if err != nil {
						t.Fatalf("%d %s %s: %v", year, form, p.Code, err)
					}
					checkMailing(t, m)
					if len(m.OtherAddress) == 0 || slices.Equal(m.Address, m.OtherAddress) {
						t.Errorf("%d %s %s: the address with a payment must differ from the one without", year, form, p.Code)
					}
				}
			}
			m, err := EstimatedTaxAddress(year, p.Code)
			if err != nil {
				t.Fatalf("%d estimated tax %s: %v", year, p.Code, err)
			}
			checkMailing(t, m)
			if !m.WithPayment || len(m.OtherAddress) != 0 {
				t.Errorf("%d estimated tax %s: vouchers always go with a payment and have one address", year, p.Code)
			}
		}
	}
}

func checkMailing(t *testing.T, m Mailing) {
	t.Helper()
	where := m.FormName + " " + m.Place
	if len(m.Address) < 3 || m.Row == "" || m.PlaceName == "" {
		t.Errorf("%d %s: incomplete answer %+v", m.Year, where, m)
	}
	if !strings.HasPrefix(m.Source.URL, "https://") || m.Source.Page < 1 || m.Source.At == "" {
		t.Errorf("%d %s: source %+v", m.Year, where, m.Source)
	}
	switch m.Status {
	case Final, Draft, PriorYear:
	default:
		t.Errorf("%d %s: status %q", m.Year, where, m.Status)
	}
	if m.Status != Final && m.Note == "" {
		t.Errorf("%d %s: a %s address needs a note", m.Year, where, m.Status)
	}
	for _, a := range m.Alternatives {
		if a.When == "" || (a.Kind == "instead" && len(a.Address) == 0) || a.Source.URL == "" {
			t.Errorf("%d %s: alternative %+v", m.Year, where, a)
		}
	}
}

// What each year's answers rest on: 2025 on final IRS documents; 2026 on the
// 2025 instructions, the 2026 draft Form 4868 and the final 2026 Form
// 1040-ES; 2027 on the year before. The Northern Mariana Islands rows that
// the forms don't print come from Publication 570 (2025).
func TestStatusesAndNotes(t *testing.T) {
	type want struct {
		status Status
		note   string // the start of the note; "" for none
	}
	cases := map[int]map[string]want{
		2025: {
			FormF1040:   {Final, ""},
			FormF4868:   {Final, ""},
			FormF1040ES: {Final, ""},
		},
		2026: {
			FormF1040:   {PriorYear, "Address from the 2025 instructions; check it again when the 2026 instructions are published."},
			FormF4868:   {Draft, "Address from the 2026 draft of Form 4868; check it again when the final form is published."},
			FormF1040ES: {Final, ""},
		},
		2027: {
			FormF1040:   {PriorYear, "Address from the 2025 instructions; check it again when the 2027 instructions are published."},
			FormF4868:   {PriorYear, "Address from the 2026 draft of Form 4868; check it again when the 2027 form is published."},
			FormF1040ES: {PriorYear, "Waiting for the 2027 Form 1040-ES; the IRS usually posts it in January."},
		},
	}
	for year, forms := range cases {
		for form, w := range forms {
			for _, p := range Places() {
				m, err := lookup(year, form, p.Code, false)
				if err != nil {
					t.Fatal(err)
				}
				borrowed := p.Code == "MP" && form != FormF1040
				wantStatus, wantNote := w.status, w.note
				if borrowed {
					if year > 2025 {
						wantStatus = PriorYear
					}
					if !strings.Contains(m.Note, "doesn't list the Northern Mariana Islands") || m.Source.Doc != "p570-2025" {
						t.Errorf("%d %s MP: the row from Publication 570 must say so: %q, %s", year, form, m.Note, m.Source.Doc)
					}
				}
				if m.Status != wantStatus {
					t.Errorf("%d %s %s: status %s, want %s", year, form, p.Code, m.Status, wantStatus)
				}
				switch {
				case wantNote == "" && !borrowed && m.Note != "":
					t.Errorf("%d %s %s: unexpected note %q", year, form, p.Code, m.Note)
				case wantNote != "" && !strings.HasPrefix(m.Note, wantNote):
					t.Errorf("%d %s %s: note %q, want it to start with %q", year, form, p.Code, m.Note, wantNote)
				}
			}
		}
	}
}

// Spot answers, typed from the IRS pages they cite.
func TestKnownAddresses(t *testing.T) {
	cases := []struct {
		year  int
		form  string
		place string
		pay   bool
		want  string // the address on one line
		page  int
	}{
		{2025, FormF1040, "OR", false, "Department of the Treasury, Internal Revenue Service, Ogden, UT 84201-0002", 126},
		{2025, FormF1040, "OR", true, "Internal Revenue Service, P.O. Box 931000, Louisville, KY 40293-1000", 126},
		{2026, FormF1040, "TX", true, "Internal Revenue Service, P.O. Box 1214, Charlotte, NC 28201-1214", 126},
		{2026, FormF1040, "NY", false, "Department of the Treasury, Internal Revenue Service, Kansas City, MO 64999-0002", 126},
		{2026, FormF1040, "AZ", false, "Department of the Treasury, Internal Revenue Service, Austin, TX 73301-0002", 126},
		{2026, FormF1040, "AZ", true, "Internal Revenue Service, P.O. Box 931000, Louisville, KY 40293-1000", 126},
		{2026, FormF1040, "dc", false, "Department of the Treasury, Internal Revenue Service, Kansas City, MO 64999-0002", 126},
		{2026, FormF1040, "PR", false, "Department of the Treasury, Internal Revenue Service, Austin, TX 73301-0215", 126},
		{2026, FormF1040, "foreign", true, "Internal Revenue Service, P.O. Box 1303, Charlotte, NC 28201-1303", 126},
		{2026, FormF1040, " ae ", false, "Department of the Treasury, Internal Revenue Service, Austin, TX 73301-0215", 126},
		{2025, FormF4868, "FL", true, "Internal Revenue Service, P.O. Box 1302, Charlotte, NC 28201-1302", 4},
		{2026, FormF4868, "FL", false, "Department of the Treasury, Internal Revenue Service Center, Austin, TX 73301-0045", 5},
		{2026, FormF4868, "WA", false, "Department of the Treasury, Internal Revenue Service Center, Ogden, UT 84201-0045", 5},
		{2026, FormF4868, "MA", true, "Internal Revenue Service, P.O. Box 931300, Louisville, KY 40293-1300", 5},
		{2026, FormF4868, "AS", false, "Department of the Treasury, Internal Revenue Service Center, Austin, TX 73301-0215, USA", 5},
		{2026, FormF4868, "MP", true, "Internal Revenue Service, P.O. Box 1303, Charlotte, NC 28201-1303, USA", 22},
		{2025, FormF1040ES, "PA", true, "Internal Revenue Service, P.O. Box 802502, Cincinnati, OH 45280-2502", 5},
		{2026, FormF1040ES, "PA", true, "Internal Revenue Service, P.O. Box 1300, Charlotte, NC 28201-1300", 7},
		{2027, FormF1040ES, "PA", true, "Internal Revenue Service, P.O. Box 1300, Charlotte, NC 28201-1300", 7},
		{2026, FormF1040ES, "OK", true, "Internal Revenue Service, P.O. Box 931100, Louisville, KY 40293-1100", 7},
		{2026, FormF1040ES, "MP", true, "Internal Revenue Service, P.O. Box 1303, Charlotte, NC 28201-1303, USA", 24},
	}
	for _, c := range cases {
		m, err := lookup(c.year, c.form, c.place, c.pay)
		if err != nil {
			t.Fatalf("%+v: %v", c, err)
		}
		if got := m.Address.OneLine(); got != c.want || m.Source.Page != c.page {
			t.Errorf("%d %s %q pay=%v: %q (p. %d), want %q (p. %d)", c.year, c.form, c.place, c.pay, got, m.Source.Page, c.want, c.page)
		}
	}
}

// The "Read me first" page of the Ferrante household's 2026 return names the
// Oregon address, the page it comes from and the other address.
func TestReadMeFirstOregon(t *testing.T) {
	m, err := MailingAddress(2026, PlaceOf("OR", ""), false)
	if err != nil {
		t.Fatal(err)
	}
	if m.Address.String() != "Department of the Treasury\nInternal Revenue Service\nOgden, UT 84201-0002" {
		t.Errorf("address %q", m.Address.String())
	}
	if m.OtherAddress.OneLine() != "Internal Revenue Service, P.O. Box 931000, Louisville, KY 40293-1000" {
		t.Errorf("address with a payment %q", m.OtherAddress.OneLine())
	}
	if m.Source.Title != "2025 Instructions for Form 1040" || m.Source.String() != "https://www.irs.gov/pub/irs-prior/i1040gi--2025.pdf, Where Do You File?, p. 126" {
		t.Errorf("source %q / %q", m.Source.Title, m.Source.String())
	}
	if m.Source.Link() != "https://www.irs.gov/pub/irs-prior/i1040gi--2025.pdf#page=126" {
		t.Errorf("link %q", m.Source.Link())
	}
	if m.Note != "Address from the 2025 instructions; check it again when the 2026 instructions are published." {
		t.Errorf("note %q", m.Note)
	}
	if !strings.Contains(m.Row, "Oregon") || m.PlaceName != "Oregon" {
		t.Errorf("row %q, place %q", m.Row, m.PlaceName)
	}
	// Without a payment the 2026 draft Form 1040-V says nothing about the
	// address; with one it gives the same address.
	if hasDoc(m.Also, "f1040v-2026d") || !hasDoc(m.Also, "irs-where-1040") {
		t.Errorf("also without a payment: %+v", m.Also)
	}
	withPay, _ := MailingAddress(2026, "OR", true)
	if !hasDoc(withPay.Also, "f1040v-2026d") {
		t.Errorf("also with a payment: %+v", withPay.Also)
	}
}

func hasDoc(srcs []Source, doc string) bool {
	return slices.ContainsFunc(srcs, func(s Source) bool { return s.Doc == doc })
}

func TestTerritoriesAndMilitary(t *testing.T) {
	alt := func(m Mailing, code, kind string) *Alternative {
		for i, a := range m.Alternatives {
			if a.Code == code && a.Kind == kind {
				return &m.Alternatives[i]
			}
		}
		return nil
	}
	// A bona fide resident of Guam files with Guam (Publication 570, p. 24).
	gu, _ := MailingAddress(2025, "GU", false)
	if a := alt(gu, AltBonaFideResident, "instead"); a == nil || a.Address.OneLine() != "Department of Revenue and Taxation, Taxpayer Services Division, P.O. Box 23607, GMF, Guam 96921" ||
		a.Source.Page != 24 || a.Status != Final {
		t.Errorf("Guam: %+v", gu.Alternatives)
	}
	if !hasDoc(gu.Also, "p570-2025") || !slices.ContainsFunc(gu.Notes, func(n Note) bool { return strings.Contains(n.Text, "Publication 570") }) {
		t.Errorf("Guam: the Publication 570 pointer and confirmation are missing: %+v %+v", gu.Also, gu.Notes)
	}
	// In 2026 the same alternative rests on the 2025 publication.
	gu26, _ := MailingAddress(2026, "GU", false)
	if a := alt(gu26, AltBonaFideResident, "instead"); a == nil || a.Status != PriorYear {
		t.Errorf("Guam 2026: %+v", gu26.Alternatives)
	}
	// A non-resident with Virgin Islands income also files a copy there.
	vi, _ := MailingAddress(2026, "VI", true)
	if a := alt(vi, AltTerritoryCopy, "also"); a == nil || !strings.Contains(a.When, "Form 8689") {
		t.Errorf("Virgin Islands: %+v", vi.Alternatives)
	}
	// Puerto Rico returns go to Hacienda: one box for refunds, one for the rest.
	pr, _ := MailingAddress(2026, "PR", false)
	var hacienda []string
	for _, a := range pr.Alternatives {
		if a.Code == AltTerritoryReturn {
			hacienda = append(hacienda, a.Address.OneLine())
		}
	}
	if !slices.Equal(hacienda, []string{"Departamento de Hacienda, P.O. Box 9024140, San Juan, PR 00902-6272", "Departamento de Hacienda, P.O. Box 9024140, San Juan, PR 00902-2501"}) {
		t.Errorf("Puerto Rico: %q", hacienda)
	}
	// Estimated tax: the 2026 Form 1040-ES prints the bona fide rows itself.
	es, _ := EstimatedTaxAddress(2026, "VI")
	if a := alt(es, AltBonaFideResident, "instead"); a == nil || a.Address.OneLine() != "Virgin Islands Bureau of Internal Revenue, 6115 Estate Smith Bay, Suite 225, St. Thomas, VI 00802" ||
		a.Source.Doc != "f1040es-2026" {
		t.Errorf("Virgin Islands vouchers: %+v", es.Alternatives)
	}
	if !slices.ContainsFunc(es.Notes, func(n Note) bool { return strings.Contains(n.Text, "self-employment tax") }) {
		t.Errorf("Virgin Islands vouchers: the separate-voucher rule is missing: %+v", es.Notes)
	}
	// APO, FPO and DPO addresses use the foreign row, with a note on DPO.
	ae, _ := MailingAddress(2026, "AE", true)
	fo, _ := MailingAddress(2026, Foreign, true)
	if !slices.Equal(ae.Address, fo.Address) || !slices.ContainsFunc(ae.Notes, func(n Note) bool { return strings.Contains(n.Text, "DPO") }) {
		t.Errorf("Armed Forces Europe: %q, notes %+v", ae.Address, ae.Notes)
	}
}

// Anyone who files Form 2555 or 4563, or is a dual-status alien, mails to the
// foreign row wherever they live.
func TestForeignFormsAlternative(t *testing.T) {
	for _, pay := range []bool{false, true} {
		or, _ := MailingAddress(2026, "OR", pay)
		fo, _ := MailingAddress(2026, Foreign, pay)
		var found bool
		for _, a := range or.Alternatives {
			if a.Code == AltForeignForms {
				found = slices.Equal(a.Address, fo.Address) && strings.Contains(a.When, "Form 2555")
			}
		}
		if !found {
			t.Errorf("pay=%v: Oregon lacks the foreign-forms alternative: %+v", pay, or.Alternatives)
		}
		if slices.ContainsFunc(fo.Alternatives, func(a Alternative) bool { return a.Code == AltForeignForms }) {
			t.Errorf("pay=%v: the foreign row can't point to itself", pay)
		}
	}
	es, _ := EstimatedTaxAddress(2025, "MP")
	if !slices.ContainsFunc(es.Alternatives, func(a Alternative) bool {
		return a.Code == AltForeignForms && a.Address.OneLine() == "Internal Revenue Service, P.O. Box 1303, Charlotte, NC 28201-1303"
	}) {
		t.Errorf("Northern Mariana Islands vouchers: %+v", es.Alternatives)
	}
}

func TestPlaceOf(t *testing.T) {
	cases := []struct{ state, country, want string }{
		{"or", "", "OR"},
		{" TX ", "United States", "TX"},
		{"PR", "usa", "PR"},
		{"ON", "Canada", Foreign},
		{"", "Germany", Foreign},
		{"", "", ""},
	}
	for _, c := range cases {
		if got := PlaceOf(c.state, c.country); got != c.want {
			t.Errorf("PlaceOf(%q, %q) = %q, want %q", c.state, c.country, got, c.want)
		}
	}
}

func TestLookupErrors(t *testing.T) {
	_, err := MailingAddress(2024, "OR", false)
	if !errors.Is(err, ErrYear) || err.Error() != "SerieX Tax has filing facts for 2025, 2026 and 2027, not for 2024" {
		t.Errorf("year 2024: %v", err)
	}
	for _, place := range []string{"XX", "", "Oregon", "US"} {
		if _, err := ExtensionAddress(2026, place, false); !errors.Is(err, ErrPlace) {
			t.Errorf("place %q: %v", place, err)
		}
	}
	if _, err := Dates(2028); !errors.Is(err, ErrYear) {
		t.Errorf("dates 2028: %v", err)
	}
	if _, err := AttachRules(2024); !errors.Is(err, ErrYear) {
		t.Errorf("attach rules 2024: %v", err)
	}
}

// Lookups run from many requests at once; the facts and the holiday table
// load lazily, so this runs under the race detector too.
func TestConcurrentLookups(t *testing.T) {
	done := make(chan error)
	for i := range 16 {
		go func() {
			var err error
			for _, p := range Places() {
				if _, e := MailingAddress(2025+i%3, p.Code, i%2 == 0); e != nil {
					err = e
				}
			}
			if _, e := Dates(2025 + i%3); e != nil {
				err = e
			}
			NextBusinessDay(dateOf(2030+i, time.April, 15))
			done <- err
		}()
	}
	for range 16 {
		if err := <-done; err != nil {
			t.Error(err)
		}
	}
}

// Answers are copies: changing one doesn't change the next.
func TestAnswersAreCopies(t *testing.T) {
	m, _ := MailingAddress(2026, "OR", false)
	m.Address[0] = "changed"
	m.Alternatives[0].Address[0] = "changed"
	again, _ := MailingAddress(2026, "OR", false)
	if again.Address[0] != "Department of the Treasury" || again.Alternatives[0].Address[0] == "changed" {
		t.Error("a lookup handed out the shared facts")
	}
	d, _ := Dates(2027)
	d.File.Skipped[0].Reason = "changed"
	d2, _ := Dates(2027)
	if d2.File.Skipped[0].Reason != "Saturday" {
		t.Error("Dates handed out the shared facts")
	}
	a, _ := AttachRules(2026)
	a.Rules[0].Also[0].Doc = "changed"
	a2, _ := AttachRules(2026)
	if a2.Rules[0].Also[0].Doc == "changed" {
		t.Error("AttachRules handed out the shared facts")
	}
}

func TestJSONNames(t *testing.T) {
	m, _ := MailingAddress(2026, "VI", true)
	raw, err := json.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{`"withPayment":true`, `"otherAddress":[`, `"placeName":"U.S. Virgin Islands"`, `"formName":"Form 1040"`, `"status":"prior-year"`, `"alternatives":[`} {
		if !strings.Contains(string(raw), key) {
			t.Errorf("JSON lacks %s: %s", key, raw)
		}
	}
	d, _ := Dates(2025)
	raw, _ = json.Marshal(d.Estimates[1])
	if !strings.Contains(string(raw), `"date":"2025-06-16"`) || !strings.Contains(string(raw), `"base":"2025-06-15"`) {
		t.Errorf("due date JSON: %s", raw)
	}
}

// Every document in sources.json is cited somewhere, and every cited page
// range reads well.
func TestEveryDocumentIsCited(t *testing.T) {
	used := map[string]bool{}
	for _, s := range allSources(t) {
		used[s.Doc] = true
		if s.ToPage != 0 && !strings.Contains(s.String(), "pp. ") {
			t.Errorf("source %s: %q", s.Doc, s.String())
		}
	}
	docs, err := Documents()
	if err != nil {
		t.Fatal(err)
	}
	for id := range docs {
		if !used[id] {
			t.Errorf("%s is listed in sources.json but nothing cites it", id)
		}
	}
}

// allSources gathers every source an answer can carry.
func allSources(t *testing.T) []Source {
	t.Helper()
	var out []Source
	for _, year := range Years() {
		for _, p := range Places() {
			for _, form := range []string{FormF1040, FormF4868, FormF1040ES} {
				for _, pay := range []bool{false, true} {
					m, err := lookup(year, form, p.Code, pay)
					if err != nil {
						t.Fatal(err)
					}
					out = append(out, m.Source)
					out = append(out, m.Also...)
					for _, n := range m.Notes {
						out = append(out, n.Source)
					}
					for _, a := range m.Alternatives {
						out = append(out, a.Source)
					}
				}
			}
		}
		d, err := Dates(year)
		if err != nil {
			t.Fatal(err)
		}
		for _, due := range d.All() {
			out = append(out, due.Source, due.Rule)
			out = append(out, due.Also...)
			out = append(out, due.MovedBy...)
		}
		for _, n := range d.Notes {
			out = append(out, n.Source)
		}
		a, err := AttachRules(year)
		if err != nil {
			t.Fatal(err)
		}
		out = append(out, a.Where.Source, a.Order.Source)
		for _, r := range a.Rules {
			out = append(out, r.Source)
			out = append(out, r.Also...)
		}
		for _, n := range a.Dont {
			out = append(out, n.Source)
		}
	}
	return out
}

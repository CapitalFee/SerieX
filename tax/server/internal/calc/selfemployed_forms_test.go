package calc

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"seriextax/internal/forms"
)

// The forms the self-employment modules produce fill the official IRS PDFs
// with no mapping mistake: in strict mode every line, text and check box key
// must exist on the year's revision of the form with the right kind, and no
// value may land on a preprinted or shaded box. With poppler installed the
// printed text is read back from the produced file. Set SXT_SE_PDF_DIR to a
// folder to keep the PDFs for looking at them.
func TestSelfEmployedFormsFillThePDFs(t *testing.T) {
	selfEmploymentOnly(t)
	salon := seShop(Taxpayer, "Hair studio", 40000, BusinessExpenses{Supplies: Dollars(4000)})
	salon.EIN = "11-2223333"
	salon.Tips = []PayerTip{{PayerTIN: "12-3456789", Amount: Dollars(6000)}}
	consult := seStatutory(Taxpayer, "Advisors", 150000)
	consult.SpecifiedService = seYes()
	var four []Business
	for i := 0; i < 4; i++ {
		b := seShop(Taxpayer, fmt.Sprintf("Shop %d", i+1), int64(200000+i*20000), BusinessExpenses{Wages: Dollars(30000)})
		b.SpecifiedService = seNo()
		four = append(four, b)
	}
	b2025 := seBakery()
	agency := seStatutory(Taxpayer, "Agency", 300000)
	agencyWages, routeWages := Dollars(100000), Dollars(10000)
	agency.W2Wages, agency.SpecifiedService = &agencyWages, seNo()
	route := seStatutory(Taxpayer, "Old route", 0)
	route.Expenses.Travel, route.SpecifiedService, route.W2Wages, route.UBIA = Dollars(60000), seNo(), &routeWages, Dollars(40000)
	type tc struct {
		name  string
		in    Input
		forms []string
		want  []string // text that must appear in the printed PDF
	}
	cases := []tc{
		{"2026 bakery", Input{Year: 2026, FilingStatus: "single", Taxpayer: person("1975-01-01"), SelfEmployment: SelfEmploymentItems{Businesses: []Business{seBakery()},
			ChurchEmployeeIncome: []PersonAmount{{Owner: Taxpayer, Amount: Dollars(1000)}}}},
			[]string{"f1040sc", "f1040sse", "f8995", "f1040s1", "f1040s2"}, []string{"Rosa's Bakery", "28,203", "25,547", "6,026", "Software subscriptions", "722515"}},
		{"2025 bakery", Input{Year: 2025, FilingStatus: "single", Taxpayer: person("1975-01-01"), SelfEmployment: SelfEmploymentItems{Businesses: []Business{b2025}}},
			[]string{"f1040sc", "f1040sse", "f8995", "f1040s1", "f1040s2"}, []string{"Springfield, IL 62701", "28,508", "5,721"}},
		{"2026 tips", Input{Year: 2026, FilingStatus: "single", Taxpayer: person("1990-01-01"), SelfEmployment: SelfEmploymentItems{Businesses: []Business{salon}}},
			[]string{"f1040sc", "f1040sse", "f8995", "f1040s1", "f1040s1a"}, []string{"Hair studio", "33,456", "27,456"}},
		{"2026 specified service in the phase-in", Input{Year: 2026, FilingStatus: "single", Taxpayer: person("1975-01-01"), W2s: []W2{w2(Taxpayer, 105350)},
			SelfEmployment: SelfEmploymentItems{Businesses: []Business{consult}}},
			[]string{"f1040sc", "f8995a"}, []string{"Advisors", "239,250", "7,500"}},
		{"2026 four businesses", Input{Year: 2026, FilingStatus: "mfj", Taxpayer: person("1975-01-01"), Spouse: personP("1975-01-01"), SelfEmployment: SelfEmploymentItems{Businesses: four,
			Retirement: []SERetirementContribution{{Owner: Taxpayer, Plan: "solo401k", Amount: Dollars(40000)}}}},
			[]string{"f1040sc", "f1040sse", "f8995a", "f1040s1"}, []string{"Shop 4"}},
		{"2025 joint health insurance", Input{Year: 2025, FilingStatus: "mfj", Taxpayer: person("1975-01-01"), Spouse: personP("1977-01-01"),
			SelfEmployment: SelfEmploymentItems{Businesses: []Business{seShop(Taxpayer, "Plumbing", 60000, BusinessExpenses{}), seShop(Spouse, "Bakery", 45000, BusinessExpenses{})}}},
			[]string{"f1040sc", "f1040sse", "f8995"}, []string{"Plumbing", "Bakery"}},
		// Wages over the 2026 base: Schedule SE line 8a = 200,000 with lines
		// 8b to 10 blank; a SIMPLE IRA at its most, 18,100 + 1,385 = 19,485,
		// on Schedule 1 line 16.
		{"2026 wages over the base with a SIMPLE IRA", Input{Year: 2026, FilingStatus: "single", Taxpayer: person("1980-01-01"),
			W2s: []W2{{Owner: Taxpayer, Employer: "Big Co", Wages: Dollars(200000), SSWages: Dollars(184500), SSTips: Dollars(15500)}},
			SelfEmployment: SelfEmploymentItems{Businesses: []Business{seShop(Taxpayer, "Board fees", 50000, BusinessExpenses{})},
				Retirement: []SERetirementContribution{{Owner: Taxpayer, Plan: "simple", Amount: Dollars(19485)}}}},
			[]string{"f1040sc", "f1040sse", "f1040s1"}, []string{"200,000", "19,485", "1,339"}},
		// Form 8995-A with a loss shared from column B to column A: column
		// A's line 2 is 240,000; column B's wages and property do not count.
		{"2026 shared losses", Input{Year: 2026, FilingStatus: "single", Taxpayer: person("1975-01-01"), W2s: []W2{w2(Taxpayer, 26100)},
			SelfEmployment: SelfEmploymentItems{Businesses: []Business{agency, route}}},
			[]string{"f1040sc", "f8995a"}, []string{"Agency", "Old route", "240,000", "48,000"}},
		// Church employee income with a business (2025): Schedule SE lines
		// 5a, 5b and 6, and Form 8995 line 1i(c) of 9,294.
		{"2025 church income and a business", Input{Year: 2025, FilingStatus: "mfj", Taxpayer: person("1980-01-01"), Spouse: personP("1982-01-01"),
			W2s: []W2{{Owner: Taxpayer, Employer: "Grace Church", Wages: Dollars(18000)}, w2(Spouse, 60000)},
			SelfEmployment: SelfEmploymentItems{Businesses: []Business{seShop(Taxpayer, "Bookkeeping", 10000, BusinessExpenses{})},
				ChurchEmployeeIncome: []PersonAmount{{Owner: Taxpayer, Amount: Dollars(18000)}}}},
			[]string{"f1040sc", "f1040sse", "f8995", "f1040s1", "f1040s2"}, []string{"16,623", "25,858", "9,294", "1,859"}},
	}
	_, pdftotextErr := exec.LookPath("pdftotext")
	keep := os.Getenv("SXT_SE_PDF_DIR")
	for _, c := range cases {
		res := mustCompute(t, c.in)
		var ins []forms.Instance
		for _, f := range res.Forms {
			for _, id := range c.forms {
				if f.ID == id {
					ins = append(ins, forms.Instance{Form: f.ID, Copy: f.Copy, Owner: f.Owner, Lines: f.Lines, Text: f.Text, Checks: f.Checks})
				}
			}
		}
		for _, id := range c.forms {
			if res.Form(id) == nil {
				t.Errorf("%s: %s is not attached", c.name, id)
			}
		}
		out, err := forms.Assemble(context.Background(), c.in.Year, ins, forms.Options{Strict: true, MarginNote: "SerieX Tax test"})
		if err != nil {
			t.Errorf("%s: %v", c.name, err)
			continue
		}
		for _, is := range out.Issues {
			if is.Warning {
				t.Errorf("%s: %s %s: %s", c.name, is.Label, is.Key, is.Message)
			}
		}
		if len(out.Parts) != len(ins) || out.Pages < len(ins) {
			t.Errorf("%s: %d parts and %d pages for %d forms", c.name, len(out.Parts), out.Pages, len(ins))
		}
		dir := t.TempDir()
		if keep != "" {
			dir = keep
		}
		path := filepath.Join(dir, strings.ReplaceAll(c.name, " ", "-")+".pdf")
		if err := os.WriteFile(path, out.PDF, 0o600); err != nil {
			t.Fatal(err)
		}
		if pdftotextErr != nil {
			t.Logf("pdftotext not installed: the printed text of %s is not read back", c.name)
			continue
		}
		txt, err := exec.Command("pdftotext", "-layout", path, "-").Output()
		if err != nil {
			t.Fatalf("pdftotext: %v", err)
		}
		// Comb boxes (business code, EIN) print one digit per box, so the
		// text is also compared without spaces.
		flat := strings.Join(strings.Fields(string(txt)), "")
		for _, w := range c.want {
			if !strings.Contains(string(txt), w) && !strings.Contains(flat, strings.ReplaceAll(w, " ", "")) {
				t.Errorf("%s: the printed PDF does not show %q", c.name, w)
			}
		}
	}
}

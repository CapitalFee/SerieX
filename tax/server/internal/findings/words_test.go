package findings

import (
	"fmt"
	"strings"
	"testing"
	"unicode/utf8"

	"seriextax/internal/engine"
)

// Names may start with a letter of any alphabet, stored in more than one
// byte. Cap reads the first letter whole, so a title never holds a broken
// character.
func TestCapReadsTheWholeFirstLetter(t *testing.T) {
	for in, want := range map[string]string{
		"":            "",
		"your spouse": "Your spouse",
		"élodie":      "Élodie",
		"Élodie":      "Élodie",
		"óscar's W-2": "Óscar's W-2",
		"øyvind":      "Øyvind",
		"ñandú":       "Ñandú",
		"жанна":       "Жанна",
		"Жанна":       "Жанна",
		"ελένη":       "Ελένη",
		"ǆemal":       "ǅemal", // a two-letter character takes its title form
		"ǄEMAL":       "ǄEMAL", // already a capital: kept as typed
		"李明":          "李明",    // no capitals in this alphabet
		"$5 more":     "$5 more",
		"1099-R":      "1099-R",
		"\xffbroken":  "\xffbroken", // not a character: left as it is
	} {
		if got := Cap(in); got != want {
			t.Errorf("Cap(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestSentencesStartWithAnyCapital(t *testing.T) {
	for _, tc := range []struct{ in, first, rest string }{
		{"Leo needs a date of birth. Élodie needs one too.", "Leo needs a date of birth.", "Élodie needs one too."},
		{"Is it taxable? Øyvind can answer.", "Is it taxable?", "Øyvind can answer."},
		{"Ask Жанна. Then more.", "Ask Жанна.", "Then more."},
		{"Ask Ángela! Then more.", "Ask Ángela!", "Then more."},
		{"A U.S. citizen. Then more.", "A U.S. citizen.", "Then more."},
		{"Paid 1,200.50 in all. 3 sales.", "Paid 1,200.50 in all.", "3 sales."},
		{"It ends here. é is no capital.", "It ends here. é is no capital.", ""},
		{"One sentence only", "One sentence only", ""},
	} {
		f, r := Sentences(tc.in)
		if f != tc.first || r != tc.rest {
			t.Errorf("Sentences(%q) = %q / %q, want %q / %q", tc.in, f, r, tc.first, tc.rest)
		}
	}
}

// Plain spells out the short forms in words that come from elsewhere
// (final-ux 1.3: no acronym without its words).
func TestPlainSpellsOutShortForms(t *testing.T) {
	for in, want := range map[string]string{
		"Was all of Rosa's $500 HSA payout used for medical costs?":                                              "Was all of Rosa's $500 health savings account payout used for medical costs?",
		"Work out its taxable part with Pub. 525 (Itemized Deduction Recoveries); this return counts all of it.": "Work out its taxable part with Publication 525 (Itemized Deduction Recoveries); this return counts all of it.",
		"HSA payouts are taxed. MSAs aren't covered. Archer MSA money too.":                                      "Health savings account payouts are taxed. Medical savings accounts aren't covered. Archer medical savings account money too.",
		"Your health savings account (HSA) has room.":                                                            "Your health savings account (HSA) has room.",
		"Maria's IRA payout and her W-2 and the 1099-SA.":                                                        "Maria's IRA payout and her W-2 and the 1099-SA.",
		"HSAX and xHSA stay; Pub. A stays.":                                                                      "HSAX and xHSA stay; Pub. A stays.",
		"":                                                                                                       "",
	} {
		if got := Plain(in); got != want {
			t.Errorf("Plain(%q)\n = %q\nwant %q", in, got, want)
		}
	}
	// names are kept: an issuer, a document's label, a person's name
	for _, tc := range []struct {
		in   string
		keep []string
		want string
	}{
		{"The 1099-SA from HSA Bank belongs to your spouse. Its HSA payout is left out.", []string{"HSA Bank"},
			"The 1099-SA from HSA Bank belongs to your spouse. Its health savings account payout is left out."},
		{"HSA Bank sent it. HSA payouts count.", []string{"", "HSA Bank", "1099-SA HSA Bank"},
			"HSA Bank sent it. Health savings account payouts count."},
		{"From MSA Pub. 9 Trust: use Pub. 590-B.", []string{"MSA Pub. 9 Trust"}, "From MSA Pub. 9 Trust: use Publication 590-B."},
		{"Was all of HSA's $500 HSA payout used?", []string{"HSA"}, "Was all of HSA's $500 HSA payout used?"},
	} {
		if got := Plain(tc.in, tc.keep...); got != tc.want {
			t.Errorf("Plain(%q, %q)\n = %q\nwant %q", tc.in, tc.keep, got, tc.want)
		}
	}
	// spelled out first, the title stays one sentence ("Pub. 525" no longer
	// ends it)
	if f, r := Sentences(Plain("Use Pub. 525 to work it out. This return counts all of it.")); f != "Use Publication 525 to work it out." || r != "This return counts all of it." {
		t.Errorf("Sentences(Plain(...)) = %q / %q", f, r)
	}
}

// Ties in the Findings panel keep the numbers inside an id in number order.
func TestTiesInNumberOrder(t *testing.T) {
	for _, tc := range []struct {
		a, b string
		less bool
	}{
		{"D01:doc:9", "D01:doc:10", true},
		{"D01:doc:10", "D01:doc:9", false},
		{"D01:doc:10", "D01:doc:10:payStub", true},
		{"D01:doc:2:payStub", "D01:doc:10", true},
		{"D02:doc:3", "D02:doc:3", false},
		{"P01:leo", "P01:mia", true},
		{"P01:dep2", "P01:dep10", true},
		{"W03:doc:007:reportAs", "W03:doc:7:reportAs", false}, // the same number: fewer zeros first
		{"W03:doc:7:reportAs", "W03:doc:007:reportAs", true},
	} {
		if got := idLess(tc.a, tc.b); got != tc.less {
			t.Errorf("idLess(%q, %q) = %v", tc.a, tc.b, got)
		}
	}
	fs := []engine.Finding{
		{ID: "D02:doc:10", Code: "D02", Kind: Waiting},
		{ID: "D02:doc:9", Code: "D02", Kind: Waiting},
		{ID: "D02:doc:100", Code: "D02", Kind: Waiting},
	}
	c := &Context{}
	for _, f := range fs {
		c.items = append(c.items, &item{f: f})
	}
	var got []string
	for _, f := range c.sorted() {
		got = append(got, f.ID)
	}
	if strings.Join(got, " ") != "D02:doc:9 D02:doc:10 D02:doc:100" {
		t.Errorf("sorted %v", got)
	}
}

// The reviewer's case: names that start with an accented or non-Latin letter
// in the titles that start with a name (P01, P07, D01, D12), on the Ferrante
// household entered with other names, through the real store and engine. No
// finding of any group holds a broken character.
func TestNamesOfAnyAlphabetInFindings(t *testing.T) {
	hh := newFerrante(t)
	people := strings.NewReplacer(`"firstName":"Harold"`, `"firstName":"Óscar"`, `"firstName":"Maria"`, `"firstName":"Ángela"`,
		`"firstName":"Leo"`, `"firstName":"Élodie"`, `"firstName":"Sofia"`, `"firstName":"Жанна"`).Replace(ferrantePeople)
	people = strings.Replace(people, `"birthDate":"2007-05-02",`, ``, 1) // Élodie has no date of birth
	hh.putSection(0, "people", people)
	hh.putSection(2026, "profile", strings.Replace(ferranteProfile, `{"person":"sofia","monthsLivedWithYou":12,"livedInUs":true}`,
		`{"person":"sofia","monthsLivedWithYou":12,"livedInUs":true,"grossIncome":310000}`, 1))
	harold := hh.docID("W-2 Brightline Logistics")
	meridian := hh.docID("Meridian Brokerage statement")
	hh.updateDocument(meridian, strings.Replace(ferranteDocs[2].data, `"box7":["7"]`, `"box7":["1"]`, 1))
	res := hh.figure()
	clean(t, res)
	wantFinding(t, res, "P01:leo", Fix, "Élodie needs a date of birth.", "It decides credits and the standard deduction.")
	wantFinding(t, res, "P07:sofia", Note, "Жанна had $3,100 of income.",
		"If it's investment income, Жанна may need a separate return (Form 8615), which SerieX doesn't prepare.")
	wantFinding(t, res, "D01:doc:"+itoa(harold), Waiting, "Óscar's W-2 is an estimate.", "Replace it when the real one comes (usually early February).")
	if f := findingByID(res, "D12:doc:"+itoa(meridian)); f == nil || f.Title != "Ángela's payout is marked early (code 1)." {
		t.Errorf("D12 for Ángela: %+v", f)
	}
	if f := findingByID(res, "D06:doc:"+itoa(meridian)); f == nil || !strings.HasPrefix(f.Title, "Is all of Ángela's $8,000 IRA payout taxable?") {
		t.Errorf("D06 for Ángela: %+v", f)
	}

	// Жанна must file; Óscar's pay stub can't be projected
	hh.putSection(2026, "profile", strings.Replace(ferranteProfile, `{"person":"sofia","monthsLivedWithYou":12,"livedInUs":true}`,
		`{"person":"sofia","monthsLivedWithYou":12,"livedInUs":true,"grossIncome":1700000}`, 1))
	hh.updateDocument(harold, `{"status":"estimate","estimate":{"method":"payStub","asOf":"2026-10-23"},
	 "payStub":{"payDate":"2026-10-23","frequency":"biweekly","ytdGross":800000,"ytdFederalTax":100000,"ytdRetirement":846154,"takeHome":400400},
	 "issuerName":"Brightline Logistics","issuerTin":"12-3456789","retirementPlan":true}`)
	res = hh.figure()
	clean(t, res)
	wantFinding(t, res, "P07:sofia", Note, "Жанна had $17,000 of income.", "Жанна needs a separate return, which SerieX doesn't prepare.")
	wantFinding(t, res, "D01:doc:"+itoa(harold)+":payStub", Fix, "Óscar's W-2 can't be estimated from its pay stub.",
		"Before-tax retirement money and benefits can't add up to more than the gross pay. Until the pay stub is fixed, this W-2 counts no wages and no tax withheld.")

	// a name typed in small letters still starts its title with a capital
	hh.putSection(0, "people", strings.Replace(people, `"firstName":"Élodie"`, `"firstName":"élodie"`, 1))
	res = hh.figure()
	clean(t, res)
	wantFinding(t, res, "P01:leo", Fix, "Élodie needs a date of birth.", "It decides credits and the standard deduction.")
}

// clean fails when a finding's words hold a broken character.
func clean(t *testing.T, res *engine.YearResult) {
	t.Helper()
	for _, f := range res.Findings {
		words := []string{f.Title, f.Why, f.Next}
		for _, b := range f.Buttons {
			words = append(words, b.Label, b.Note)
		}
		for _, w := range words {
			if !utf8.ValidString(w) || strings.ContainsRune(w, utf8.RuneError) {
				t.Errorf("%s holds a broken character: %q", f.ID, w)
			}
		}
	}
	if !utf8.ValidString(res.Counts.Words) {
		t.Errorf("counts %q", res.Counts.Words)
	}
}

// The fallback's words come from the workpaper: their short forms are spelled
// out (a 1099-SA's open question W05 and a 1099-G for another year's refund,
// W04), and names stay as they are (W02 names the issuer "HSA Bank"), on a
// single parent's return through the real store and engine.
func TestFallbackSpellsOutShortForms(t *testing.T) {
	hh := newSingleParent(t, singleParentPeople, singleParentProfile)
	sa := hh.addDocument("1099sa", "1099-SA Lakeside Bank", "taxpayer", `{"status":"paper","issuerName":"Lakeside Bank","box1":50000,"box3":"1","accountType":"hsa"}`)
	g := hh.addDocument("1099g", "1099-G Oregon", "taxpayer", `{"status":"paper","issuerName":"Oregon Department of Revenue","box2":30000,"box3":2024}`)
	spouse := hh.addDocument("1099sa", "1099-SA HSA Bank", "spouse", `{"status":"paper","issuerName":"HSA Bank","box1":20000,"box3":"1","accountType":"hsa"}`)
	res := hh.figure()
	clean(t, res)
	f := wantFinding(t, res, fmt.Sprintf("W05:doc:%d:medical", sa), Check, "Was all of Ana's $500 health savings account payout used for medical costs?",
		"Until you answer, it counts as not used for medical costs: taxed, with an extra 20% before age 65.")
	if f.Next != "answer a question about the 1099-SA from Lakeside Bank" || f.Buttons[0].ID != ButtonAnswer || f.Target.Field != "allMedical" {
		t.Errorf("W05 next %q buttons %+v target %+v", f.Next, f.Buttons, f.Target)
	}
	wantFinding(t, res, fmt.Sprintf("W04:doc:%d:refundYear", g), Check, "The state refund on the 1099-G from Oregon Department of Revenue is for 2024.",
		"Work out its taxable part with Publication 525 (Itemized Deduction Recoveries); this return counts all of it.")
	wantFinding(t, res, fmt.Sprintf("W02:doc:%d:owner", spouse), Check,
		"The 1099-SA from HSA Bank belongs to your spouse, but this return isn't a joint or separate return, so it is left out.", "")
	for _, f := range res.Findings {
		for _, w := range []string{f.Title, f.Why, f.Next} {
			if strings.Contains(strings.ReplaceAll(w, "HSA Bank", ""), "HSA") || strings.Contains(w, "Pub. ") {
				t.Errorf("%s keeps a short form: %q", f.ID, w)
			}
		}
	}
}

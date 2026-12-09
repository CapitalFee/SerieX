package findings

import (
	"fmt"
	"strings"
	"time"

	"seriextax/internal/calc"
	"seriextax/internal/engine"
	"seriextax/internal/taxdata"
	"seriextax/internal/workpaper"
)

// The C group: deductions and credits (final-ux 5, C01 to C09). The
// workpaper raises C04 itself (an open fact about a student); the group
// words it and keeps it only when the answer changes the money.
func init() {
	Register(Group{ID: "C", Codes: []string{"C01", "C02", "C03", "C04", "C05", "C06", "C07", "C08", "C09"}, Find: credits})
}

func credits(c *Context) {
	c01CloseToItemizing(c)
	c02GiftsNotCounted(c)
	c03EducationBlocked(c)
	c04AOTCYears(c)
	c05SeniorOutOfReach(c)
	c06DeductionsNeedSSN(c)
	c07EarnedIncomeBlocked(c)
	c08CareBenefits(c)
	c09TrumpAccount(c)
}

// ---------------------------------------------------------------------------
// C01 (save): itemizing is within $2,000 of the standard deduction (with the
// cash gifts of line 12f from 2026), so moving deductions into the year might
// make it win: next year's gifts given now, a bill paid early. It needs the
// year still open (gifts and bills count in the year they are paid) and the
// deduction chosen automatically.

// closeToItemizing is how close itemizing must come (final-ux 5).
const closeToItemizing = 2000

func c01CloseToItemizing(c *Context) {
	m := c.Result.Meter
	if m.Used != "standard" || m.Choice == "standard" || m.Itemized <= 0 || c.yearEnded() {
		return
	}
	short := m.StandardTotal - m.Itemized
	if short <= 0 || short > closeToItemizing {
		return
	}
	c.Add(engine.Finding{
		ID: ID("C01", "itemizing"), Code: "C01", Kind: Save,
		Title:   fmt.Sprintf("Itemizing is %s short of the standard deduction.", Money(short)),
		Why:     "Giving next year's gifts now or paying a bill early might help.",
		Buttons: []engine.FindingButton{Open("See two years", PlanTarget("twoYears")), NotForUs()},
	})
}

// ---------------------------------------------------------------------------
// C02 (note): gifts to a donor-advised fund, or gifts of items or stock,
// while taking the standard deduction: from 2026 cash gifts to charities
// count without itemizing (line 12f, up to $1,000, or $2,000 on a joint
// return), but these count only when itemizing.

func c02GiftsNotCounted(c *Context) {
	m := c.Result.Meter
	if !m.HasCashGifts || m.Used != "standard" {
		return
	}
	var daf, items, stock bool
	for _, g := range c.Data.Sections.Charity.Gifts {
		if g.Amount <= 0 {
			continue
		}
		switch {
		case g.DonorAdvisedFund:
			daf = true
		case g.Kind == "items":
			items = true
		case g.Kind == "stock":
			stock = true
		}
	}
	var what []string
	if daf {
		what = append(what, "gifts to a donor-advised fund")
	}
	switch {
	case items && stock:
		what = append(what, "gifts of items or stock")
	case items:
		what = append(what, "gifts of items")
	case stock:
		what = append(what, "gifts of stock")
	}
	if len(what) == 0 {
		return
	}
	limit := int64(0)
	if t := c.Tables(); t != nil {
		limit = t.Itemized.NonItemizerCharity.Value.For(c.Status()).Dollars()
	}
	title := Cap(Join(what)) + " count only when you itemize."
	why := "Cash gifts to charities count up to " + Money(limit) + " (line 12f)."
	button := Open("Explain", TopicTarget(workpaper.TopicCharity, "charity.gifts"))
	if v, ok := c.Line("f1040:12f"); ok && v > 0 {
		button = Explain("f1040:12f")
	}
	c.Add(engine.Finding{
		ID: ID("C02", "gifts"), Code: "C02", Kind: Note, Title: title, Why: why,
		Buttons: []engine.FindingButton{button},
	})
}

// ---------------------------------------------------------------------------
// C03 (note): education credits blocked by income or by filing separately.
// Form 8863 (figured even when it isn't attached) has the income limit on
// line 2 (13 for the lifetime learning credit) and the income on line 3
// (14): at or over the limit no credit is left.

func c03EducationBlocked(c *Context) {
	if len(c.Input.CreditForms.Education.Students) == 0 {
		return
	}
	var title string
	switch f := c.anyForm("f8863"); {
	case c.Status() == "mfs":
		title = "Education credits aren't available when you're married filing separately."
	case f != nil:
		for _, k := range [][2]string{{"2", "3"}, {"13", "14"}} {
			limit, ok1 := f.Lines[k[0]]
			income, ok2 := f.Lines[k[1]]
			if !ok1 || !ok2 || income < limit {
				continue
			}
			title = fmt.Sprintf("Education credits aren't available: your income (%s) is over the %s limit", Money(income), Money(limit))
			if c.Joint() {
				title += " for a joint return"
			}
			title += "."
			break
		}
	}
	if title == "" {
		return
	}
	c.Add(engine.Finding{
		ID: ID("C03", "education"), Code: "C03", Kind: Note, Title: title,
		Buttons: []engine.FindingButton{Open("Explain", TopicTarget(workpaper.TopicEducation, ""))},
	})
}

// ---------------------------------------------------------------------------
// C04 (check): nobody has said whether the American opportunity credit was
// claimed for a student in 4 earlier years (the workpaper's issue). It
// matters only when the answer changes the money: a second run with "yes"
// (the student then gets the lifetime learning credit).

func c04AOTCYears(c *Context) {
	for _, is := range c.Issues("C04") {
		person := is.Person
		name := c.Name(person)
		c.Add(engine.Finding{
			ID: ID("C04", strings.TrimPrefix(is.ID, "issue:")), Code: "C04", Kind: Check,
			Title:   fmt.Sprintf("Has anyone claimed the American opportunity credit for %s in 4 earlier years?", name),
			Next:    fmt.Sprintf("answer a question about %s education credit", c.Possessive(person)),
			Buttons: []engine.FindingButton{Answer("Answer", TopicTarget(workpaper.TopicEducation, is.Field))},
		}, Stake{
			Only: true,
			Change: func(in *calc.Input) {
				for i := range in.CreditForms.Education.Students {
					s := &in.CreditForms.Education.Students[i]
					if s.ID == person || s.ID == "" && s.Name == name {
						s.AOTCClaimed4Years = true
					}
				}
			},
			Words: func(f *engine.Finding, amount int64, _, _ *calc.Result) {
				if amount > 0 {
					f.Why = "Up to " + Money(amount) + " at stake."
				}
			},
		})
	}
}

// ---------------------------------------------------------------------------
// C05 (note): the extra deduction for people 65 or older (Schedule 1-A,
// 2025 to 2028, Public Law 119-21 section 70103) is out of reach:
//   - a filer turns 65 just after it ends (in 2029 or 2030);
//   - a filer 65 or older files separately (it needs a joint return when
//     married);
//   - a filer 65 or older with income past the end of its phase-out.

// seniorLastYear is the last tax year of the extra deduction for people 65
// or older (Internal Revenue Code section 151(d)(5)(C), added by Public Law
// 119-21 section 70103).
const seniorLastYear = 2028

func c05SeniorOutOfReach(c *Context) {
	t := c.Tables()
	if t == nil || c.Year > seniorLastYear {
		return
	}
	for _, p := range c.Filers() {
		age, ok := c.AgeAtYearEnd(p)
		if !ok || age >= 65 {
			continue
		}
		at65 := c.Year + 65 - age
		if at65 <= seniorLastYear || at65 > seniorLastYear+2 {
			continue
		}
		verb := "turns"
		if c.Name(p) == "you" {
			verb = "turn"
		}
		c.Add(engine.Finding{
			ID: ID("C05", p), Code: "C05", Kind: Note,
			Title:   fmt.Sprintf("%s %s 65 in %d, after the extra deduction for people 65 or older ends (2025 to %d).", c.subject(p), verb, at65, seniorLastYear),
			Buttons: []engine.FindingButton{Open("Explain", HelpTarget(HelpSeniorDeduction))},
		})
	}
	senior := false
	for _, p := range c.Filers() {
		if fp := FilerInput(&c.Input, p); fp != nil && fp.ValidSSN {
			if age, ok := c.AgeAtYearEnd(p); ok && age >= 65 {
				senior = true
			}
		}
	}
	if !senior {
		return
	}
	switch {
	case c.Status() == "mfs":
		c.Add(engine.Finding{
			ID: ID("C05", "separate"), Code: "C05", Kind: Note,
			Title:   "The extra deduction for people 65 or older isn't allowed on a separate return.",
			Why:     "This deduction needs a joint return when you're married.",
			Buttons: []engine.FindingButton{Open("Explain", HelpTarget(HelpSeniorDeduction))},
		})
	default:
		// The phase-out: 6% of income over $75,000 ($150,000 joint) comes off
		// the $6,000 per person; past where nothing is left, none of it counts.
		s := t.Schedule1A
		rate := s.SeniorRate.Value
		if rate.IsZero() {
			return
		}
		start := s.SeniorThreshold.Value.For(c.Status()).Dollars()
		end := start + taxdata.MulDiv(s.SeniorAmount.Value.Dollars(), rate.Den, rate.Num)
		income := c.Calc.Summary.AGI
		if income < end {
			return
		}
		c.Add(engine.Finding{
			ID: ID("C05", "income"), Code: "C05", Kind: Note,
			Title:   fmt.Sprintf("The extra deduction for people 65 or older ends at %s of income; yours is %s.", Money(end), Money(income)),
			Why:     fmt.Sprintf("It shrinks by %s of income over %s.", Percent(rate.Float()), Money(start)),
			Buttons: []engine.FindingButton{Open("Explain", HelpTarget(HelpSeniorDeduction))},
		})
	}
}

// ---------------------------------------------------------------------------
// C06 (check): the deductions for tips, overtime and people 65 or older need
// a Social Security number that allows work, issued by the due date, and a
// filer's number is known not to allow work (or there is none). It shows
// only when a number that allows work would change those deductions (a
// second run with one). An unknown number is finding P03.

func c06DeductionsNeedSSN(c *Context) {
	if c.Year > seniorLastYear {
		return
	}
	for _, p := range c.Filers() {
		person := c.Person(p)
		if person == nil || person.IDKind == "" || person.IDKind == "ssn" {
			continue
		}
		c.Add(engine.Finding{
			ID: ID("C06", p), Code: "C06", Kind: Check,
			Title:   "Some deductions need a Social Security number that allows work, issued by the due date.",
			Next:    fmt.Sprintf("answer a question about %s Social Security number", c.Possessive(p)),
			Buttons: []engine.FindingButton{Answer("Answer", PersonTarget(p, "idKind"))},
		}, Stake{
			Only: true,
			Change: func(in *calc.Input) {
				if fp := FilerInput(in, p); fp != nil {
					fp.ValidSSN, fp.HasITIN = true, false
				}
			},
			// kept when one of the deductions grows; the amount at stake is
			// then the money it changes
			Measure: func(base, alt *calc.Result) int64 {
				if len(schedule1AGrows(c.Year, base, alt)) == 0 {
					return 0
				}
				return max(MoneyChange(base, alt), 1)
			},
			Words: func(f *engine.Finding, _ int64, base, alt *calc.Result) {
				if alt == nil {
					return
				}
				f.AtStake = MoneyChange(base, alt)
				grows := schedule1AGrows(c.Year, base, alt)
				switch len(grows) {
				case 0:
				case 1:
					f.Title = fmt.Sprintf("The %s needs a Social Security number that allows work, issued by the due date.", grows[0])
				default:
					f.Title = fmt.Sprintf("The %s need a Social Security number that allows work, issued by the due date.", joinDeductions(grows))
				}
				if f.AtStake > 0 {
					f.Why = "Up to " + Money(f.AtStake) + " at stake."
				}
			},
		})
	}
}

// schedule1AGrows names the Schedule 1-A deductions that are larger in alt.
func schedule1AGrows(year int, base, alt *calc.Result) []string {
	key := func(k25, k26 string) string {
		if year >= 2026 {
			return k26
		}
		return k25
	}
	var out []string
	for _, d := range []struct{ name, line string }{
		{"tips deduction", key("13", "15")},
		{"overtime deduction", key("21", "27")},
		{"deduction for people 65 or older", key("37", "43")},
	} {
		if lineAt(alt, "f1040s1a", d.line) > lineAt(base, "f1040s1a", d.line) {
			out = append(out, d.name)
		}
	}
	return out
}

// joinDeductions writes "tips and overtime deductions".
func joinDeductions(names []string) string {
	short := make([]string, len(names))
	for i, n := range names {
		short[i] = strings.TrimSuffix(n, " deduction")
		if strings.HasPrefix(n, "deduction for") {
			short[i] = "the " + n
		}
	}
	return Join(short) + " deductions"
}

// ---------------------------------------------------------------------------
// C07 (check): the earned income credit may apply, but something the
// household can settle blocks it. Each block is tried with a second run that
// settles it; the finding shows only when that run gives an earned income
// credit (Form 1040 line 27a) or a larger one:
//   - a filer's Social Security number doesn't allow work (or there is none);
//   - a qualifying child's number doesn't allow work, so the child doesn't
//     count;
//   - married filing separately, without having lived apart from the spouse
//     for the last 6 months of the year.

func c07EarnedIncomeBlocked(c *Context) {
	eicMore := func(base, alt *calc.Result) int64 {
		if lineAt(alt, "f1040", "27a") <= lineAt(base, "f1040", "27a") {
			return 0
		}
		return max(MoneyChange(base, alt), 1)
	}
	atStake := func(f *engine.Finding, _ int64, base, alt *calc.Result) {
		if alt == nil {
			return
		}
		f.AtStake = MoneyChange(base, alt)
		if f.AtStake > 0 {
			f.Why = "Up to " + Money(f.AtStake) + " at stake."
		}
	}
	// filers
	var noSSN []string
	for _, p := range c.Filers() {
		if person := c.Person(p); person != nil && person.IDKind != "" && person.IDKind != "ssn" {
			noSSN = append(noSSN, p)
		}
	}
	if len(noSSN) > 0 {
		var names []string
		for _, p := range noSSN {
			names = append(names, c.Name(p))
		}
		need := "needs a Social Security number that allows work"
		if len(names) > 1 {
			need = "need Social Security numbers that allow work"
		} else if names[0] == "you" {
			need = "need a Social Security number that allows work"
		}
		c.Add(engine.Finding{
			ID: ID("C07", strings.Join(noSSN, "-")), Code: "C07", Kind: Check,
			Title:   fmt.Sprintf("You may qualify for the earned income credit, but %s %s.", Join(names), need),
			Next:    fmt.Sprintf("answer a question about %s Social Security number", c.Possessive(noSSN[0])),
			Buttons: []engine.FindingButton{Answer("Answer", PersonTarget(noSSN[0], "idKind"))},
		}, Stake{Only: true, Measure: eicMore, Words: atStake, Change: func(in *calc.Input) {
			for _, p := range noSSN {
				if fp := FilerInput(in, p); fp != nil {
					fp.ValidSSN, fp.HasITIN = true, false
				}
			}
		}})
	}
	// qualifying children
	for _, d := range c.Data.People.Dependents {
		if d.IDKind == "" || d.IDKind == "ssn" {
			continue
		}
		idx := -1
		for i, ch := range c.Input.CreditForms.EIC.Children {
			if ch.ID == d.ID {
				idx = i
			}
		}
		if idx < 0 {
			continue
		}
		name := c.Name(d.ID)
		c.Add(engine.Finding{
			ID: ID("C07", d.ID), Code: "C07", Kind: Check,
			Title:   fmt.Sprintf("You may qualify for a larger earned income credit, but %s needs a Social Security number that allows work.", name),
			Next:    fmt.Sprintf("answer a question about %s Social Security number", c.Possessive(d.ID)),
			Buttons: []engine.FindingButton{Answer("Answer", PersonTarget(d.ID, "idKind"))},
		}, Stake{Only: true, Measure: eicMore, Words: atStake, Change: func(in *calc.Input) {
			if idx < len(in.CreditForms.EIC.Children) {
				in.CreditForms.EIC.Children[idx].ValidSSN = true
			}
		}})
	}
	// married filing separately
	if c.Status() == "mfs" && !c.Input.CreditForms.EIC.LivedApartLast6Months && !c.Input.CreditForms.EIC.LegallySeparated {
		c.Add(engine.Finding{
			ID: ID("C07", "separated"), Code: "C07", Kind: Check,
			Title:   fmt.Sprintf("You may qualify for the earned income credit if you lived apart from your spouse for the last 6 months of %d.", c.Year),
			Next:    "answer whether you lived apart from your spouse",
			Buttons: []engine.FindingButton{Answer("Answer", TopicTarget(workpaper.TopicPeople, "profile.livedApartLast6Months"))},
		}, Stake{Only: true, Measure: eicMore, Words: atStake, Change: func(in *calc.Input) {
			in.CreditForms.EIC.LivedApartLast6Months = true
		}})
	}
}

// ---------------------------------------------------------------------------
// C08 (note): dependent care benefits over the limit ($7,500 from 2026,
// $5,000 before) are taxable: Form 1040 line 1e, from Form 2441.

func c08CareBenefits(c *Context) {
	v, ok := c.Line("f1040:1e")
	if !ok || v <= 0 {
		return
	}
	c.Add(engine.Finding{
		ID: ID("C08", "benefits"), Code: "C08", Kind: Note,
		Title:   fmt.Sprintf("%s of your dependent care benefits is taxable (line 1e).", Money(v)),
		Buttons: []engine.FindingButton{Explain("f1040:1e")},
	})
}

// ---------------------------------------------------------------------------
// C09 (note): a child born in 2025 to 2028 who is a U.S. citizen with a
// Social Security number may get a one-time $1,000 Treasury deposit into a
// Trump account, elected on Form 4547 (Internal Revenue Code section 6434,
// Public Law 119-21 section 70204(d)). It doesn't change Form 1040.

var (
	trumpFirstBirth = time.Date(2025, time.January, 1, 0, 0, 0, 0, time.UTC)
	trumpLastBirth  = time.Date(2028, time.December, 31, 0, 0, 0, 0, time.UTC)
)

func c09TrumpAccount(c *Context) {
	if c.Plan() {
		return
	}
	for _, d := range c.Data.People.Dependents {
		b, err := time.Parse(time.DateOnly, d.BirthDate)
		if err != nil || b.Before(trumpFirstBirth) || b.After(trumpLastBirth) || b.Year() > c.Year {
			continue
		}
		if d.Citizenship != "" && d.Citizenship != "usCitizen" || d.IDKind != "" && d.IDKind != "ssn" {
			continue
		}
		c.Add(engine.Finding{
			ID: ID("C09", d.ID), Code: "C09", Kind: Note,
			Title:   fmt.Sprintf("%s may get a $1,000 Treasury deposit into a Trump account if you elect it on Form 4547.", Cap(c.Name(d.ID))),
			Why:     "It doesn't change your Form 1040, and SerieX doesn't make Form 4547.",
			Buttons: []engine.FindingButton{LearnMore(HelpForm4547)},
		})
	}
}

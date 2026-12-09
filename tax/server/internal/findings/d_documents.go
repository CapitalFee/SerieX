package findings

import (
	"errors"
	"fmt"
	"reflect"
	"sort"
	"strings"

	"seriextax/internal/engine"
	"seriextax/internal/model"
	"seriextax/internal/withholding"
	"seriextax/internal/workpaper"
)

// The D group: the documents and what they say (final-ux 5, D01 to D17).
// This file registers the group and holds the findings about documents as a
// whole (D01, D02, D04, D05, D13); d_checks.go holds the findings about
// their boxes and the amounts they lead to.
func init() {
	Register(Group{ID: "D", Codes: []string{
		"D01", "D02", "D03", "D04", "D05", "D06", "D07", "D08", "D09",
		"D10", "D11", "D12", "D13", "D14", "D15", "D16", "D17",
	}, Find: documents})
}

func documents(c *Context) {
	d01Estimates(c)
	d02Expected(c)
	d03BoxRules(c)
	d04LookAlikes(c)
	d05Corrected(c)
	d06TaxableNotDetermined(c)
	d07NoCost(c)
	d08StatementTotals(c)
	d09UnusualW2(c)
	d10ExcessSocialSecurity(c)
	d11StateRefund(c)
	d12EarlyPayout(c)
	d13NotCovered(c)
	d14RateGains(c)
	d15ItemGifts(c)
	d16Line32b(c)
	d17CarLoan(c)
}

// D01 (waiting): a document is an estimate, or an estimated payment is
// planned, not paid yet. The workpaper's D01 issues come first: an estimated
// W-2 whose boxes are still empty and whose pay stub can't be projected
// counts nothing at all, so it is a finding to fix.
func d01Estimates(c *Context) {
	for _, is := range c.Issues("D01") {
		d01Problem(c, is)
	}
	for _, it := range c.Work.Status.Estimates {
		if it.Code != "D01" {
			continue
		}
		id := ID("D01", strings.TrimPrefix(it.ID, "estimate:"))
		if it.DocumentID == 0 {
			title := strings.TrimSuffix(strings.TrimSpace(it.Title), ".")
			if title == "" {
				title = "An estimated payment is planned, not paid yet"
			}
			field := it.Field
			if strings.HasSuffix(field, ".amount") {
				field = strings.TrimSuffix(field, ".amount") + ".status"
			}
			c.Add(engine.Finding{
				ID: id, Code: "D01", Kind: Waiting, Title: title + ".",
				Why:     "Mark it paid once you make it.",
				Buttons: []engine.FindingButton{Open("Open estimated payments", TopicTarget(workpaper.TopicEstimates, "estimates."+field))},
			})
			continue
		}
		d := c.Doc(it.DocumentID)
		if d == nil {
			continue
		}
		why := "Replace it when the real one comes"
		if w := comes(d.Kind); w != "" {
			why += " (" + w + ")"
		}
		c.Add(engine.Finding{
			ID: id, Code: "D01", Kind: Waiting,
			Title:   Cap(c.DocTitle(d)) + " is an estimate.",
			Why:     why + ".",
			Buttons: []engine.FindingButton{Open(OpenLabel(d), DocTarget(d.ID, ""))},
		})
	}
}

// d01Problem words a D01 issue (fix). For a W-2's pay stub it names the
// problem the projection found, says the W-2 counts nothing until it is
// fixed, and goes to the pay stub box to fix ("payStub.ytdRetirement"). Any
// other D01 issue keeps the workpaper's words.
func d01Problem(c *Context, is workpaper.Issue) {
	title, why := Sentences(Plain(is.Message, c.names()...))
	t := issueTarget(c, is.DocumentID, is.Topic, is.Person, is.Field)
	label := openWords(c, t)
	if d := c.Doc(is.DocumentID); d != nil && is.Field == "payStub" {
		title = Cap(c.DocTitle(d)) + " can't be estimated from its pay stub."
		reason, field := c.payStubProblem(d)
		if reason == "" {
			reason = "Check the pay date and the year-to-date amounts."
		}
		why = reason + " Until the pay stub is fixed, this " + d.Form + " counts no wages and no tax withheld."
		t = DocTarget(d.ID, "payStub")
		if field != "" {
			t = DocTarget(d.ID, "payStub."+field)
		}
		label = OpenLabel(d)
	}
	c.Add(engine.Finding{
		ID: ID("D01", strings.TrimPrefix(is.ID, "issue:")), Code: "D01", Kind: Fix, Title: title, Why: why,
		Buttons: []engine.FindingButton{Open(label, t)},
	})
}

// payStubProblem says why a W-2's pay stub can't be projected, in the plain
// words of the projection's own check, and which pay stub box to fix (""
// when it can't tell).
func (c *Context) payStubProblem(d *Doc) (reason, field string) {
	x, ok := d.Body.(*model.FormW2)
	if !ok || x.PayStub == nil {
		return "", ""
	}
	plan := ""
	for _, p := range c.Work.Facts.Paychecks {
		if p.DocumentID == d.ID {
			reason, plan = strings.TrimSpace(p.Error), p.Plan
		}
	}
	proj, err := workpaper.ProjectPayStub(*x.PayStub, plan, c.Input.FilingStatus)
	var ie *withholding.InputError
	switch {
	case errors.As(err, &ie):
		field = ie.Field
		if reason == "" {
			reason = ie.Message
		}
	case err == nil && proj.Year != c.Year:
		field = "payDate"
	}
	if !payStubFields[field] {
		field = ""
	}
	return reason, field
}

// payStubFields are the boxes of a W-2's pay stub, by their names in the
// household file (model.PayStub).
var payStubFields = func() map[string]bool {
	out := map[string]bool{}
	t := reflect.TypeOf(model.PayStub{})
	for i := 0; i < t.NumField(); i++ {
		if name, _, _ := strings.Cut(t.Field(i).Tag.Get("json"), ","); name != "" && name != "-" {
			out[name] = true
		}
	}
	return out
}()

// D02 (waiting): an expected document is not entered yet.
func d02Expected(c *Context) {
	for _, it := range c.Work.Status.Expected {
		d := c.Doc(it.DocumentID)
		if d == nil {
			continue
		}
		t := DocTarget(d.ID, "")
		buttons := []engine.FindingButton{Open("Enter it", t)}
		if it.LastYearCents > 0 {
			buttons = append(buttons, Action(ButtonUseLastYear, "Use last year's "+MoneyOf(it.LastYearCents), t))
		}
		buttons = append(buttons, Action(ButtonNotComing, "Not coming this year", t))
		why := it.Arrives
		if why == "" {
			why = arrives(d.Kind)
		}
		c.Add(engine.Finding{
			ID: ID("D02", docID(d.ID)...), Code: "D02", Kind: Waiting,
			Title: "Waiting for " + c.DocTitle(d) + ".", Why: why, Buttons: buttons,
		})
	}
}

// D04 (check): a document looks like one already entered: the same kind,
// owner and payer, and the same amounts. The later one carries the finding.
func d04LookAlikes(c *Context) {
	docs := countingDocs(c)
	for j, b := range docs {
		if b.Corrected {
			continue
		}
		mb, wb, ok := keyAmounts(b)
		if !ok || mb == 0 {
			continue
		}
		for _, a := range docs[:j] {
			if a.Kind != b.Kind || a.Owner != b.Owner || a.Corrected || !SameIssuer(a, b) {
				continue
			}
			if ma, wa, ok := keyAmounts(a); !ok || ma != mb || wa != wb {
				continue
			}
			same, named := samePayer[b.Kind]
			if !named {
				same = "same payer, "
			}
			c.Add(engine.Finding{
				ID: ID("D04", docID(b.ID)...), Code: "D04", Kind: Check,
				Title: fmt.Sprintf("This looks like the %s you already entered: %ssame amounts.", b.Form, same),
				Why:   "Keep both?",
				Buttons: []engine.FindingButton{
					Decide(ButtonKeepBoth, "Keep both", Checked, "Kept both: they are two different forms."),
					Action(ButtonDeleteDocument, "Delete this one", DocTarget(b.ID, "")),
				},
				Target: DocTarget(b.ID, ""),
			})
			break
		}
	}
}

// samePayer names who sent a kind of form, in the look-alike words ("same
// payer, " for a kind not listed; nothing for the SSA-1099, which only the
// Social Security Administration sends).
var samePayer = map[string]string{
	model.KindW2: "same employer, ", model.KindSSA1099: "",
	model.Kind1098: "same lender, ", model.Kind1098E: "same lender, ", model.Kind1098VLI: "same lender, ",
	model.Kind1098T: "same school, ", model.Kind1099B: "same broker, ", model.KindComposite: "same broker, ", model.Kind1099DA: "same broker, ",
	model.Kind1099SA: "same custodian, ", model.Kind5498SA: "same custodian, ", model.KindW2G: "same payer, ",
}

// countingDocs are the documents whose amounts count, in the order they were
// entered.
func countingDocs(c *Context) []*Doc {
	var out []*Doc
	for _, d := range c.Docs() {
		if d.Counts() {
			out = append(out, d)
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

// keyAmounts are the amounts two look-alike forms share: the main amount and
// the federal tax withheld, in cents. ok is false for a kind with no amounts.
func keyAmounts(d *Doc) (main, withheld int64, ok bool) {
	c := func(v ...model.Cents) int64 {
		var s int64
		for _, x := range v {
			s += int64(x)
		}
		return s
	}
	switch x := d.Body.(type) {
	case *model.FormW2:
		return c(x.Wages), c(x.FederalWithheld), true
	case *model.Form1099INT:
		return c(x.Interest, x.TreasuryInterest), c(x.FederalWithheld), true
	case *model.Form1099DIV:
		return c(x.OrdinaryDividends, x.CapitalGainDist), c(x.FederalWithheld), true
	case *model.Form1099B:
		return salesSum(x.Sales)
	case *model.Form1099DA:
		var p, w int64
		for _, s := range x.Sales {
			p += int64(s.Proceeds)
			w += int64(s.FederalWithheld)
		}
		return p, w, true
	case *model.CompositeStatement:
		var m, w int64
		if x.INT != nil {
			m += c(x.INT.Interest, x.INT.TreasuryInterest)
			w += c(x.INT.FederalWithheld)
		}
		if x.DIV != nil {
			m += c(x.DIV.OrdinaryDividends, x.DIV.CapitalGainDist)
			w += c(x.DIV.FederalWithheld)
		}
		if x.B != nil {
			p, bw, _ := salesSum(x.B.Sales)
			m, w = m+p, w+bw
		}
		if x.R != nil {
			m += c(x.R.Gross)
			w += c(x.R.FederalWithheld)
		}
		if x.OID != nil {
			m += c(x.OID.OID, x.OID.OtherInterest, x.OID.TreasuryOID)
			w += c(x.OID.FederalWithheld)
		}
		if x.MISC != nil {
			m += c(x.MISC.Rents, x.MISC.Royalties, x.MISC.OtherIncome)
			w += c(x.MISC.FederalWithheld)
		}
		return m, w, true
	case *model.Form1099R:
		return c(x.Gross), c(x.FederalWithheld), true
	case *model.FormSSA1099:
		return c(x.BenefitsPaid, x.NetBenefits), c(x.FederalWithheld), true
	case *model.Form1099G:
		return c(x.Unemployment, x.StateRefund), c(x.FederalWithheld), true
	case *model.Form1099NEC:
		return c(x.Compensation), c(x.FederalWithheld), true
	case *model.Form1099MISC:
		return c(x.Rents, x.Royalties, x.OtherIncome), c(x.FederalWithheld), true
	case *model.Form1099K:
		return c(x.Gross), c(x.FederalWithheld), true
	case *model.Form1098:
		return c(x.Interest, x.PropertyTax), 0, true
	case *model.Form1098E:
		return c(x.Interest), 0, true
	case *model.Form1098T:
		return c(x.Payments), c(x.Scholarships), true
	case *model.Form1099SA:
		return c(x.Gross), 0, true
	case *model.Form5498SA:
		return c(x.Contributions), 0, true
	case *model.Form1099OID:
		return c(x.OID, x.OtherInterest, x.TreasuryOID), c(x.FederalWithheld), true
	case *model.FormW2G:
		return c(x.Winnings), c(x.FederalWithheld), true
	case *model.Form1098VLI:
		return c(x.Interest), 0, true
	}
	return 0, 0, false
}

func salesSum(sales []model.Sale) (proceeds, withheld int64, ok bool) {
	for _, s := range sales {
		proceeds += int64(s.Proceeds)
		withheld += int64(s.FederalWithheld)
	}
	return proceeds, withheld, true
}

// D05 (check): a form marked CORRECTED, entered next to the earlier one from
// the same payer.
func d05Corrected(c *Context) {
	docs := countingDocs(c)
	for j, b := range docs {
		if !b.Corrected {
			continue
		}
		var earlier *Doc
		for _, a := range docs[:j] {
			if a.Kind == b.Kind && a.Owner == b.Owner && SameIssuer(a, b) {
				earlier = a
			}
		}
		if earlier == nil {
			continue
		}
		c.Add(engine.Finding{
			ID: ID("D05", docID(b.ID)...), Code: "D05", Kind: Check,
			Title: fmt.Sprintf("This %s says CORRECTED.", b.Form),
			Why:   fmt.Sprintf("Replace the earlier one from %s?", earlier.Issuer),
			Buttons: []engine.FindingButton{
				Action(ButtonReplace, "Replace", DocTarget(earlier.ID, "")),
				Decide(ButtonKeepBoth, "Keep both", Checked, "Kept both: the corrected form doesn't replace the earlier one."),
			},
			Target: DocTarget(b.ID, ""),
		})
	}
}

// D13 (not covered): a document or a situation this version doesn't cover:
// the return leaves it out, so it isn't complete.
func d13NotCovered(c *Context) {
	const leftOut = "This return leaves it out, so it isn't complete. You can still plan, but don't file from this copy."
	const leftOutMany = "This return leaves them out, so it isn't complete. You can still plan, but don't file from this copy."
	covered := map[string]bool{} // situations a document already reports
	for _, is := range c.Issues("D13") {
		d := c.Doc(is.DocumentID)
		if d == nil {
			continue
		}
		v := notCoveredVariant(d, is)
		covered[v.situation] = true
		why := leftOut
		if v.many {
			why = leftOutMany
		}
		if v.where != "" {
			why = v.where + " " + why
		}
		verb := "isn't"
		if v.many {
			verb = "aren't"
		}
		c.Add(engine.Finding{
			ID: ID("D13", strings.TrimPrefix(is.ID, "issue:")), Code: "D13", Kind: NotCovered,
			Title:   fmt.Sprintf("%s %s covered in this version.", v.what, verb),
			Why:     why,
			Buttons: []engine.FindingButton{LearnMore(HelpNotCovered + "." + v.situation)},
		})
	}
	seen := map[string]bool{}
	for _, s := range c.Data.Sections.Profile.NotCovered {
		w, ok := situations[s]
		if !ok || seen[s] || covered[s] {
			continue
		}
		seen[s] = true
		verb := "isn't"
		if w.many {
			verb = "aren't"
		}
		c.Add(engine.Finding{
			ID: ID("D13", "situation", s), Code: "D13", Kind: NotCovered,
			Title:   fmt.Sprintf("%s %s covered in this version.", w.what, verb),
			Why:     fmt.Sprintf("You said it applies in %d. %s", c.Year, leftOut),
			Buttons: []engine.FindingButton{LearnMore(HelpNotCovered + "." + s)},
		})
	}
}

type notCovered struct {
	what, where, situation string
	many                   bool
}

// situations are the household's situations this version doesn't cover (the
// interview's "Not in this version" box, model list "notCovered").
var situations = map[string]notCovered{
	"rental":             {what: "Rental property and royalties", many: true},
	"farm":               {what: "Farm income"},
	"k1":                 {what: "Income from a partnership, S corporation or trust (Schedule K-1)"},
	"marketplace":        {what: "Marketplace health insurance (Form 1095-A)"},
	"foreign":            {what: "Foreign income"},
	"homeSale":           {what: "Selling your home"},
	"cancelledDebt":      {what: "Cancelled debt"},
	"householdEmployees": {what: "Household employees (Schedule H)", many: true},
}

// notCoveredVariant words a workpaper D13 issue about a document.
func notCoveredVariant(d *Doc, is workpaper.Issue) notCovered {
	what := strings.TrimPrefix(is.ID, fmt.Sprintf("issue:doc:%d:", d.ID))
	from := "The " + d.Form + " from " + d.Issuer
	box := strings.TrimPrefix(is.Field[strings.LastIndex(is.Field, ".")+1:], "box")
	switch {
	case what == "box1" || what == "misc.box1":
		return notCovered{what: "Rental income", where: from + " has rent in box 1.", situation: "rental"}
	case what == "box2" || what == "misc.box2":
		return notCovered{what: "Royalty income", where: from + " has royalties in box 2.", situation: "rental"}
	case strings.HasSuffix(what, "liquidation"):
		return notCovered{what: "Liquidation distributions", where: from + " has one in box " + box + ".", situation: "liquidation", many: true}
	case strings.HasSuffix(what, "1256"):
		return notCovered{what: "Section 1256 contracts (Form 6781)", where: from + " shows them in boxes 8 to 11.", situation: "section1256", many: true}
	case strings.HasSuffix(what, "bartering"):
		return notCovered{what: "Bartering income", where: from + " has it in box 13.", situation: "bartering"}
	case what == "farm":
		return notCovered{what: "Farm income", where: from + " shows farm payments.", situation: "farm"}
	case what == "parachute":
		return notCovered{what: "Golden parachute payments", where: from + " has them in box 3.", situation: "parachute", many: true}
	case what == "msa":
		return notCovered{what: "Archer and Medicare Advantage medical savings accounts", where: from + " reports a payout from one (Form 8853).", situation: "msa", many: true}
	case what == "notCovered":
		x, _ := d.Body.(*model.FormNotCovered)
		sit := map[string]string{"1099s": "homeSale", "1099c": "cancelledDebt", "1099q": "form1099q", "k1": "k1", "1095a": "marketplace", "rrb1099": "railroad"}
		name := "This form"
		s := "otherForm"
		if x != nil {
			if n := notCoveredNames[x.Form]; n != "" {
				name = n
			} else if n := strings.TrimSpace(x.FormName); n != "" {
				name = n
			}
			if v := sit[x.Form]; v != "" {
				s = v
			}
		}
		where := ""
		if d.Issuer != "" && d.Issuer != d.Label {
			where = "It came from " + d.Issuer + "."
		}
		return notCovered{what: name, where: where, situation: s}
	}
	return notCovered{what: "Part of the " + d.Form + " from " + d.Issuer, situation: "other"}
}

// notCoveredNames are the forms this version doesn't cover, in words.
var notCoveredNames = map[string]string{
	"1099s": "Form 1099-S (sale of a home or land)", "1099c": "Form 1099-C (cancelled debt)",
	"1099q": "Form 1099-Q (education savings plan payout)", "k1": "Schedule K-1",
	"1095a": "Form 1095-A (Marketplace health insurance)", "rrb1099": "Form RRB-1099 (railroad retirement)",
}

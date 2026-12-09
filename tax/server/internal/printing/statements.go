package printing

import (
	"fmt"
	"sort"
	"strings"

	"seriextax/internal/calc"
	"seriextax/internal/identity"
	"seriextax/internal/model"
	"seriextax/internal/pages"
)

// Continuation statements (final-ux 9.1, finding X03): what a form has no
// room for goes on a statement after the forms, in the order of the forms it
// supports: dependents beyond the four rows of Form 1040, alimony paid to more
// than one person (Schedule 1 line 19), payers beyond the rows of Schedule B,
// and care providers and qualifying persons beyond the three rows of Form
// 2441. Each statement names the return's filers and their number, as the IRS
// asks of every attached statement.

// statement is one continuation statement before it is laid out.
type statement struct {
	title string // "Form 1040, dependents (continued)"
	intro string
	table pages.Table
	note  string
}

// statements lists the continuation statements the return needs.
func (j *job) statements(n *numbers) []statement {
	var out []statement
	if s := j.dependentsStatement(n); s != nil {
		out = append(out, *s)
	}
	attached, _ := j.forms()
	has := map[string]*calc.Form{}
	for _, f := range attached {
		if has[f.ID] == nil {
			has[f.ID] = f
		}
	}
	if f := has["f1040s1"]; f != nil {
		if s := j.alimonyStatement(n); s != nil {
			out = append(out, *s)
		}
	}
	if f := has["f1040sb"]; f != nil {
		out = append(out, j.scheduleBStatements(f)...)
	}
	if f := has["f2441"]; f != nil {
		out = append(out, j.careStatements(f, n)...)
	}
	return out
}

// numberCell is a number for a statement: as typed for a final copy, the
// last 4 digits on a draft, or a line to write it on by hand.
func numberCell(v string) string {
	if d := digits(v); len(d) == 9 {
		return d[:3] + "-" + d[3:5] + "-" + d[5:]
	}
	if strings.HasPrefix(v, "XXX-XX-") {
		return v
	}
	return "___-__-____"
}

// dependentsStatement lists the dependents beyond the four rows of Form 1040.
func (j *job) dependentsStatement(n *numbers) *statement {
	if len(j.hh.deps) <= 4 {
		return nil
	}
	s := &statement{
		title: "Form 1040, dependents (continued)",
		intro: fmt.Sprintf("Form 1040 has room for four dependents. The return also claims these %s:", plural(len(j.hh.deps)-4, "dependent", "dependents")),
		table: pages.Table{Columns: []pages.Column{
			{Header: "First name", Flex: 1}, {Header: "Last name", Flex: 1},
			{Header: "Social Security number", Width: 104}, {Header: "Relationship", Flex: 1},
			{Header: "Lived with you over half the year", Width: 70, Align: pages.Center},
			{Header: "Child tax credit", Width: 54, Align: pages.Center},
			{Header: "Credit for other dependents", Width: 66, Align: pages.Center},
		}},
	}
	age := j.childCreditAge()
	for _, d := range j.hh.deps[4:] {
		lived := ""
		if d.facts != nil && d.facts.MonthsLivedWithYou > 6 {
			lived = "X"
		}
		ctc, odc := "", ""
		c := d.calc
		young := c.BirthDate != "" && ageAtYearEnd(c.BirthDate, j.year) < age
		switch {
		case !c.CitizenOrResident:
		case c.QualifyingChild && young && c.ValidSSN:
			ctc = "X"
		case c.HasTIN || c.ValidSSN:
			odc = "X"
		}
		s.table.Rows = append(s.table.Rows, pages.R(strings.TrimSpace(d.FirstName+" "+d.MiddleInitial), strings.TrimSpace(d.LastName+" "+d.Suffix),
			numberCell(n.ssnOf(d.ID)), relationship(d.Relationship), lived, ctc, odc))
	}
	s.note = "The credits of these dependents are counted on Schedule 8812 and Form 1040 line 19 with the others."
	return s
}

// childCreditAge is the age under which a child gets the child tax credit (17).
func (j *job) childCreditAge() int { return 17 }

// ageAtYearEnd is a person's age on December 31 of the year.
func ageAtYearEnd(birth string, year int) int {
	b := day(birth)
	if b.IsZero() {
		return 0
	}
	return year - b.Year()
}

// alimonyStatement lists every person alimony was paid to when there are
// more than one (Schedule 1 line 19b has room for one).
func (j *job) alimonyStatement(n *numbers) *statement {
	var pays []model.AlimonyPayment
	for _, a := range j.base.Data.Sections.Adjustments.AlimonyPaid {
		if deductibleAlimony(a) {
			pays = append(pays, a)
		}
	}
	if len(pays) <= 1 {
		return nil
	}
	s := &statement{
		title: "Schedule 1, line 19: alimony paid (continued)",
		intro: "Line 19a is the total paid to these people under agreements made before 2019; line 19b shows the first one's number.",
		table: pages.Table{Columns: []pages.Column{
			{Header: "Paid to", Flex: 1}, {Header: "Social Security number", Width: 110},
			{Header: "Date of the agreement", Width: 90}, {Header: "Amount paid", Width: 80, Align: pages.Right},
		}},
	}
	var total int64
	for _, a := range pays {
		s.table.Rows = append(s.table.Rows, pages.R(nameOr(strings.TrimSpace(a.Recipient), "(name not entered)"),
			numberCell(n.outsideOf(identity.OutsideAlimony+a.ID)), day(a.AgreementDate).Format("01/02/2006"), centsWords(int64(a.Amount))))
		total += int64(a.Amount)
	}
	s.table.Total = []string{"Total (Schedule 1 line 19a)", "", "", centsWords(total)}
	return s
}

// sbRow is one payer row of Schedule B, built as the calculator builds it.
type sbRow struct {
	payer string
	cents int64
}

// scheduleBRows are the payer rows of Schedule B line 1 (interest) or 5
// (dividends), in the calculator's order (calc/income.go).
func scheduleBRows(in calc.Input, line string) []sbRow {
	var rows []sbRow
	if line == "1" {
		for _, x := range in.Interest {
			if g := x.Interest.Cents + x.Treasury.Cents; g != 0 {
				rows = append(rows, sbRow{x.Payer, g})
			}
			for _, a := range []struct {
				label string
				cents int64
			}{{"Nominee distribution", x.Nominee.Cents}, {"Accrued interest", x.AccruedInterest.Cents},
				{"ABP adjustment", x.BondPremium.Cents + x.BondPremiumTreasury.Cents}} {
				if a.cents != 0 {
					rows = append(rows, sbRow{a.label + " (" + x.Payer + ")", -a.cents})
				}
			}
		}
		return rows
	}
	for _, x := range in.Dividends {
		if x.Ordinary.Cents != 0 {
			rows = append(rows, sbRow{x.Payer, x.Ordinary.Cents})
		}
		if x.Nominee.Cents != 0 {
			rows = append(rows, sbRow{"Nominee distribution (" + x.Payer + ")", -x.Nominee.Cents})
		}
	}
	return rows
}

// scheduleBStatements list the payers Schedule B combined in its last row.
func (j *job) scheduleBStatements(f *calc.Form) []statement {
	var out []statement
	for _, part := range []struct {
		line, what string
		max        int
	}{{"1", "interest", 14}, {"5", "ordinary dividends", 15}} {
		rows := scheduleBRows(j.run.Input, part.line)
		if len(rows) <= part.max {
			continue
		}
		rest := rows[part.max-1:]
		s := statement{
			title: fmt.Sprintf("Schedule B, line %s: %s (continued)", part.line, part.what),
			intro: fmt.Sprintf("Schedule B line %s has room for %d payers. Its last row combines these %d:", part.line, part.max, len(rest)),
			table: pages.Table{Columns: []pages.Column{{Header: "Payer", Flex: 1}, {Header: "Amount", Width: 90, Align: pages.Right}}},
		}
		var total int64
		for _, r := range rest {
			s.table.Rows = append(s.table.Rows, pages.R(r.payer, centsWords(r.cents)))
			total += r.cents
		}
		key := fmt.Sprintf("%s.row%d.amount", part.line, part.max)
		s.table.Total = []string{fmt.Sprintf("Total (Schedule B line %s, last row)", part.line), centsWords(total)}
		if got, ok := f.Lines[key]; ok && got != dollarsOf(total) {
			s.note = fmt.Sprintf("The last row of line %s shows %s.", part.line, lineAmount(got))
		}
		out = append(out, s)
	}
	return out
}

// careStatements list the care providers and the qualifying persons that
// Form 2441 has no row for.
func (j *job) careStatements(f *calc.Form, n *numbers) []statement {
	var out []statement
	cc := j.run.Input.CreditForms.ChildCare
	printed := map[string]bool{} // the persons on the form's own rows
	for k, v := range f.Text {
		if strings.HasPrefix(k, "ws.ref.person") {
			printed[v] = true
		}
	}
	if len(cc.Providers) > 3 {
		provs := append([]calc.CareProvider(nil), cc.Providers...)
		sort.SliceStable(provs, func(a, b int) bool { return provs[a].Paid.Cents > provs[b].Paid.Cents })
		s := statement{
			title: "Form 2441, line 1: care providers (continued)",
			intro: fmt.Sprintf("Form 2441 has room for three care providers. The others, %d, are:", len(provs)-3),
			table: pages.Table{Columns: []pages.Column{
				{Header: "Name", Flex: 1}, {Header: "Address", Flex: 1.4}, {Header: "Identifying number", Width: 100},
				{Header: "Household employee", Width: 60, Align: pages.Center}, {Header: "Amount paid", Width: 80, Align: pages.Right},
			}},
		}
		for _, p := range provs[3:] {
			number := p.TIN
			switch {
			case p.TaxExempt:
				number = "Tax-Exempt"
			case number == "":
				number = numberCell(n.outsideOf(identity.OutsideCareProvider + p.ID))
			}
			he := "No"
			if p.HouseholdEmployee {
				he = "Yes"
			}
			s.table.Rows = append(s.table.Rows, pages.R(p.Name, p.Address, number, he, centsWords(p.Paid.Cents)))
		}
		out = append(out, s)
	}
	// Qualifying persons beyond the three rows: the calculator lists them in the
	// explanation of the expenses line, "(attached statement)".
	type extra struct {
		name  string
		cents int64
	}
	var extras []extra
	for _, key := range []string{"30", "3"} {
		for _, in := range f.Explain[key].Inputs {
			if strings.HasSuffix(in.Label, " (attached statement)") {
				extras = append(extras, extra{strings.TrimSuffix(strings.TrimPrefix(in.Label, "Column (d), "), " (attached statement)"), in.Cents})
			}
		}
		if len(extras) > 0 {
			break
		}
	}
	if len(extras) > 0 {
		s := statement{
			title: "Form 2441, line 2: qualifying persons (continued)",
			intro: "Form 2441 has room for three qualifying persons. Their expenses are counted in the totals with these:",
			table: pages.Table{Columns: []pages.Column{
				{Header: "Qualifying person", Flex: 1}, {Header: "Social Security number", Width: 110},
				{Header: "Qualified expenses (column (d))", Width: 120, Align: pages.Right},
			}},
		}
		for _, e := range extras {
			number := "___-__-____"
			for _, p := range cc.Persons {
				if strings.TrimSpace(p.FirstName+" "+p.LastName) == e.name && !printed[p.ID] {
					number = numberCell(n.ssnOf(p.ID))
				}
			}
			s.table.Rows = append(s.table.Rows, pages.R(e.name, number, centsWords(e.cents)))
		}
		out = append(out, s)
	}
	return out
}

// statementsDoc lays out the statements, one after another, each on its own
// page.
func (j *job) statementsDoc(sts []statement, n *numbers, o pages.Options) (*pages.Result, error) {
	if len(sts) == 0 {
		return nil, nil
	}
	o.HeaderRight = "Statements attached to Form 1040"
	o.Title = fmt.Sprintf("%s %d - statements", j.hh.name, j.year)
	d := pages.New(o)
	for i, s := range sts {
		if i > 0 {
			d.PageBreak()
		}
		d.Heading(2, fmt.Sprintf("Statement %d: %s", i+1, s.title))
		d.KeyValues(pages.KeyValues{Rows: []pages.KeyValue{
			{Key: "Name(s) shown on return", Value: j.hh.returnNames()},
			{Key: "Your social security number", Value: numberCell(n.ssnOf(model.PersonTaxpayer))},
			{Key: "Tax year", Value: fmt.Sprint(j.year)},
		}})
		d.Paragraph(pages.T(s.intro))
		d.Table(s.table)
		if s.note != "" {
			d.Small(pages.T(s.note))
		}
		if numberCellsBlank(s.table) {
			d.Small(pages.T("Write the numbers left as ___-__-____ by hand before you mail the return."))
		}
	}
	return d.Render()
}

// numberCellsBlank reports a statement with a number to write by hand.
func numberCellsBlank(t pages.Table) bool {
	for _, r := range t.Rows {
		for _, c := range r.Cells {
			if c == "___-__-____" {
				return true
			}
		}
	}
	return false
}

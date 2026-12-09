package printing

import (
	"fmt"
	"maps"
	"strings"

	"seriextax/internal/calc"
	"seriextax/internal/forms"
	"seriextax/internal/identity"
	"seriextax/internal/model"
)

// The calculator fills the amounts, the computed check boxes and the texts
// it works out; the boxes about the people (names, address, identity numbers,
// dependents, the questions printed on Form 1040, the refund account, the
// designee and the signature area) are filled here, at print time, from the
// household's facts and the numbers of the print. A box the calculator filled
// is never overwritten, and a box the year's form doesn't have is skipped.

// fill is one form instance being filled.
type fill struct {
	in  *forms.Instance
	rev *forms.Revision
}

func (f fill) has(key string) bool {
	if f.rev == nil {
		return false
	}
	_, ok := f.rev.Field(key)
	return ok
}

// text sets a text box when the form has it, the value is not empty, and the
// calculator left it empty.
func (f fill) text(key, value string) {
	value = strings.TrimSpace(value)
	if value == "" || !f.has(key) {
		return
	}
	if _, set := f.in.Text[key]; set {
		return
	}
	if _, set := f.in.Lines[key]; set {
		return
	}
	f.in.Text[key] = value
}

// replace sets a text box even when the calculator filled it.
func (f fill) replace(key, value string) {
	if value = strings.TrimSpace(value); value != "" && f.has(key) {
		f.in.Text[key] = value
	}
}

// check checks a box the form has.
func (f fill) check(key string, on bool) {
	if on && f.has(key) {
		f.in.Checks[key] = true
	}
}

// yesNo checks the "yes" or the "no" box of a question that was answered.
func (f fill) yesNo(yes, no string, answer *bool) {
	if answer == nil || f.in.Checks[yes] || f.in.Checks[no] {
		return
	}
	if *answer {
		f.check(yes, true)
	} else {
		f.check(no, true)
	}
}

// instance turns a form of the calculator result into the forms package's
// instance, with the people's boxes filled. The calculator's maps are shared
// by every request, so they are copied, never changed.
func (j *job) instance(f *calc.Form, n *numbers) forms.Instance {
	in := forms.Instance{Form: f.ID, Copy: f.Copy, Lines: maps.Clone(f.Lines), Text: maps.Clone(f.Text), Checks: maps.Clone(f.Checks)}
	if in.Lines == nil {
		in.Lines = map[string]int64{}
	}
	if in.Text == nil {
		in.Text = map[string]string{}
	}
	if in.Checks == nil {
		in.Checks = map[string]bool{}
	}
	if f.Owner != "" {
		in.Owner = upperFirst(j.hh.first(f.Owner))
	}
	rev, _ := forms.Lookup(j.year, f.ID)
	j.header(fill{in: &in, rev: rev}, f, n)
	return in
}

// header fills the people's boxes of one form.
func (j *job) header(x fill, f *calc.Form, n *numbers) {
	hh := j.hh
	tp := model.PersonTaxpayer
	// The person a per-person form is about: Schedule C and SE, Forms 8606,
	// 5329 and 8889.
	who := tp
	if f.Owner == model.PersonSpouse {
		who = model.PersonSpouse
	}
	switch f.ID {
	case "f1040":
		j.form1040(x, n)
		return
	case "f1040v":
		x.text("1", n.ssnOf(tp))
		if hh.joint() {
			x.text("2", n.ssnOf(model.PersonSpouse))
		}
		j.nameAndAddress(x, "")
		return
	case "f4868":
		x.text("name", hh.returnNames())
		a := hh.profile.Address
		x.text("address.street", hh.street())
		x.text("address.city", a.City)
		x.text("address.state", a.State)
		x.text("address.zip", a.ZIP)
		x.text("2", n.ssnOf(tp))
		if hh.joint() {
			x.text("3", n.ssnOf(model.PersonSpouse))
		}
		return
	case "f1040es":
		j.vouchers(x, n)
		return
	case "f1040sc", "f1040sse", "f8606", "f5329":
		x.text("name", hh.full(who))
		x.text("ssn", n.ssnOf(who))
		return
	case "f8889":
		// IRS Instructions8889: names as shown on the tax return, and the
		// account beneficiary's number (which may be the spouse's).
		x.text("name", hh.returnNames())
		x.text("ssn", n.ssnOf(who))
		return
	case "f8863":
		x.text("name", hh.returnNames())
		x.text("page2.name", hh.returnNames())
		splitNumber(x, "ssn", n.ssnOf(tp))
		splitNumber(x, "page2.ssn", n.ssnOf(tp))
		if student := f.Text["ws.ref.student"]; student != "" {
			splitNumber(x, "21", n.ssnOf(student))
		}
		return
	case "f8949":
		x.text("name", hh.returnNames())
		x.text("ssn", n.ssnOf(tp))
		x.text("p2.name", hh.returnNames())
		x.text("p2.ssn", n.ssnOf(tp))
		return
	case "f2441":
		x.text("name", hh.returnNames())
		x.text("ssn", n.ssnOf(tp))
		j.careNumbers(x, f, n)
		return
	case "f1040s1":
		x.text("name", hh.returnNames())
		x.text("ssn", n.ssnOf(tp))
		j.alimony(x, n)
		return
	case "f1040sa":
		x.text("name", hh.returnNames())
		x.text("ssn", n.ssnOf(tp))
		j.mortgagePayee(x, n)
		return
	}
	x.text("name", hh.returnNames())
	x.text("ssn", n.ssnOf(tp))
}

// splitNumber fills a Social Security number written in three digit boxes
// (Form 8863): "<prefix>.first3", ".mid2", ".last4". A draft's masked number
// fills only the last 4.
func splitNumber(x fill, prefix, number string) {
	d := digits(number)
	switch len(d) {
	case 9:
		x.text(prefix+".first3", d[:3])
		x.text(prefix+".mid2", d[3:5])
		x.text(prefix+".last4", d[5:])
	case 4:
		x.text(prefix+".last4", d)
	}
}

func digits(s string) string {
	var b strings.Builder
	for _, r := range s {
		if r >= '0' && r <= '9' {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// nameAndAddress fills the name and address boxes shared by Form 1040, 1040-V
// and the 1040-ES vouchers, with the key prefix of the box ("" or "voucher1.").
func (j *job) nameAndAddress(x fill, prefix string) {
	hh := j.hh
	x.text(prefix+"name.first_mi", hh.firstMI(model.PersonTaxpayer))
	x.text(prefix+"name.last", hh.last(model.PersonTaxpayer))
	if hh.joint() {
		x.text(prefix+"spouse.first_mi", hh.firstMI(model.PersonSpouse))
		x.text(prefix+"spouse.last", hh.last(model.PersonSpouse))
	}
	a := hh.profile.Address
	if x.has(prefix + "address.apt") {
		x.text(prefix+"address.street", a.Street)
		x.text(prefix+"address.apt", a.Apt)
	} else {
		x.text(prefix+"address.street", hh.street())
	}
	x.text(prefix+"address.city", a.City)
	if hh.foreign() {
		x.text(prefix+"address.foreign_country", a.Country)
		x.text(prefix+"address.foreign_province", a.Province)
		x.text(prefix+"address.foreign_postal", a.PostalCode)
		return
	}
	x.text(prefix+"address.state", a.State)
	x.text(prefix+"address.zip", a.ZIP)
}

// form1040 fills Form 1040's people boxes.
func (j *job) form1040(x fill, n *numbers) {
	hh := j.hh
	p := hh.profile
	tp, sp := model.PersonTaxpayer, model.PersonSpouse
	j.nameAndAddress(x, "")
	x.text("ssn", n.ssnOf(tp))
	if hh.spouseOnReturn() {
		x.text("spouse.ssn", n.ssnOf(sp))
	}
	if hh.status == "mfs" && hh.people.Spouse != nil {
		x.text("filing_status.mfs_spouse_name", hh.full(sp))
	}
	if (hh.status == "hoh" || hh.status == "qss") && p.QualifyingPerson != "" && hh.claimedIndex(p.QualifyingPerson) == 0 &&
		p.QualifyingPerson != tp && p.QualifyingPerson != sp {
		x.text("filing_status.hoh_qss_child_name", hh.full(p.QualifyingPerson))
	}
	if p.TreatSpouseAsResident && hh.people.Spouse != nil {
		x.check("nonresident_spouse", true)
		x.text("nonresident_spouse.name", hh.full(sp))
	}
	if p.MainHomeInUS != nil && *p.MainHomeInUS {
		x.check("main_home_in_us", true)
	}
	x.check("presidential.you", p.You.PresidentialFund)
	if hh.joint() {
		x.check("presidential.spouse", p.Spouse.PresidentialFund)
	}
	x.yesNo("digital_assets.yes", "digital_assets.no", j.base.Work.Answers.DigitalAssets)
	x.yesNo("us_status.you_yes", "us_status.you_no", p.You.USStatus)
	if hh.joint() {
		x.yesNo("us_status.spouse_yes", "us_status.spouse_no", p.Spouse.USStatus)
	}
	if (hh.status == "mfs" || hh.status == "hoh") && p.LivedApartLast6Months {
		x.check("lived_apart_from_spouse", true)
	}
	j.deceased(x)
	for i, d := range hh.deps {
		if i >= 4 {
			break // the others go on a statement (statements.go)
		}
		k := fmt.Sprintf("dependents.%d.", i+1)
		x.text(k+"first_name", strings.TrimSpace(strings.TrimSpace(d.FirstName)+" "+strings.Trim(strings.TrimSpace(d.MiddleInitial), ".")))
		x.text(k+"last_name", strings.TrimSpace(d.LastName+" "+d.Suffix))
		x.text(k+"ssn", n.ssnOf(d.ID))
		x.text(k+"relationship", relationship(d.Relationship))
		if d.facts != nil {
			half := d.facts.MonthsLivedWithYou > 6
			x.check(k+"lived_with_you", half)
			x.check(k+"lived_in_us", half && d.facts.LivedInUS)
			x.check(k+"student", d.facts.Student)
		}
		x.check(k+"disabled", d.Disabled)
	}
	if len(hh.deps) > 4 {
		x.check("dependents.more_than_four", true)
	}
	// Refund by direct deposit: only on a final copy, with the numbers typed or
	// remembered.
	if n != nil && !n.masked && n.bank != nil && j.wantsDeposit() {
		x.text("refund.routing", n.bank.Routing)
		x.text("refund.account", n.bank.Account)
		x.check("refund.type_checking", n.bank.Type == identity.Checking)
		x.check("refund.type_savings", n.bank.Type == identity.Savings)
	}
	if j.base.Data.Sections.Estimates.JointWithFormerSpouse {
		x.text("26.former_spouse_ssn", n.outsideOf(identity.OutsideFormerSpouse))
	}
	if d := p.Designee; d.Allow != nil {
		if *d.Allow {
			x.check("designee.yes", true)
			x.text("designee.name", d.Name)
			x.text("designee.phone", d.Phone)
			x.text("designee.pin", d.PIN)
		} else {
			x.check("designee.no", true)
		}
	}
	x.text("signature.occupation", p.You.Occupation)
	if hh.joint() {
		x.text("signature.spouse_occupation", p.Spouse.Occupation)
	}
	if n != nil && !n.masked {
		x.text("signature.ip_pin", n.ipPin[tp])
		if hh.joint() {
			x.text("signature.spouse_ip_pin", n.ipPin[sp])
		}
	}
	x.text("signature.phone", p.Phone)
	x.text("signature.email", p.Email)
}

// deceased fills the deceased box with the date of death of a filer who died
// during the year.
func (j *job) deceased(x fill) {
	died := false
	for _, id := range j.hh.filers() {
		p := j.hh.person(id)
		if p == nil {
			continue
		}
		d := day(p.DeathDate)
		if d.IsZero() || d.Year() != j.year {
			continue
		}
		died = true
		who := "you"
		if id == model.PersonSpouse {
			who = "spouse"
		}
		x.text("deceased."+who+"_mm", fmt.Sprintf("%02d", int(d.Month())))
		x.text("deceased."+who+"_dd", fmt.Sprintf("%02d", d.Day()))
		x.text("deceased."+who+"_yyyy", fmt.Sprint(d.Year()))
	}
	x.check("deceased", died)
}

// careNumbers fills Form 2441's numbers: each care provider who is a person
// (line 1, column (c)) and each person cared for (line 2, column (b)).
func (j *job) careNumbers(x fill, f *calc.Form, n *numbers) {
	for k := 1; k <= 3; k++ {
		if id := f.Text[fmt.Sprintf("ws.ref.provider%d", k)]; id != "" {
			key := fmt.Sprintf("1.row%d.c", k)
			if j.run.Calc.Layout != "2025" {
				key = fmt.Sprintf("1c.provider%d", k)
			}
			x.text(key, n.outsideOf(identity.OutsideCareProvider+id))
		}
		if person := f.Text[fmt.Sprintf("ws.ref.person%d", k)]; person != "" {
			x.text(fmt.Sprintf("2.row%d.b", k), n.ssnOf(person))
		}
	}
}

// alimony fills Schedule 1 line 19b (the recipient's number) and 19c (the
// date of the agreement) for the first deductible payment; more recipients go
// on a statement.
func (j *job) alimony(x fill, n *numbers) {
	for _, a := range j.base.Data.Sections.Adjustments.AlimonyPaid {
		if !deductibleAlimony(a) {
			continue
		}
		x.text("19b", n.outsideOf(identity.OutsideAlimony+a.ID))
		x.replace("19c", day(a.AgreementDate).Format("01/02/2006"))
		return
	}
}

// mortgagePayee writes Schedule A line 8b: the name, number and address of
// the person or company mortgage interest was paid to without a Form 1098.
func (j *job) mortgagePayee(x fill, n *numbers) {
	pay := j.base.Data.Sections.Itemized.MortgagePayee
	name := strings.TrimSpace(pay.Name)
	if name == "" || x.in.Lines["8b"] == 0 {
		return
	}
	number := strings.TrimSpace(pay.EIN)
	if number == "" {
		number = n.outsideOf(identity.OutsideMortgagePayee)
		if d := digits(number); len(d) == 9 {
			number = d[:3] + "-" + d[3:5] + "-" + d[5:]
		}
	}
	parts := []string{name}
	if number != "" {
		parts = append(parts, number)
	}
	if a := strings.TrimSpace(pay.Address); a != "" {
		parts = append(parts, a)
	}
	x.replace("8b.payee", strings.Join(parts, ", "))
}

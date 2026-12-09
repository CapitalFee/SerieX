package printing

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"

	"seriextax/internal/apperr"
	"seriextax/internal/engine"
	"seriextax/internal/identity"
	"seriextax/internal/model"
	"seriextax/internal/store"
)

// numbers are the identity numbers one print puts on the forms. They live
// only for the request: never in the household file, a log, an error or a
// report message.
type numbers struct {
	masked  bool              // a draft: remembered numbers as "XXX-XX-6789", no PIN, no bank numbers
	ssn     map[string]string // person id -> 9 digits (or the masked shape)
	ipPin   map[string]string // "taxpayer", "spouse" -> 6 digits
	bank    *identity.BankAccount
	outside map[string]string // identity.Outside* key -> 9 digits (or the masked shape)
	typed   bool              // typed in the save request (not remembered)
}

func (n *numbers) any() bool {
	return n != nil && (len(n.ssn) > 0 || len(n.ipPin) > 0 || n.bank != nil || len(n.outside) > 0)
}

// ssnOf returns the number a box prints for a person ("" to write by hand).
func (n *numbers) ssnOf(person string) string {
	if n == nil {
		return ""
	}
	return n.ssn[person]
}

// outsideOf returns the number of someone outside the household.
func (n *numbers) outsideOf(key string) string {
	if n == nil {
		return ""
	}
	return n.outside[key]
}

// maskedNumber writes the last 4 digits of a 9-digit number in the shape the
// forms print it: "XXX-XX-6789".
func maskedNumber(digits string) string {
	if len(digits) < 4 {
		return ""
	}
	return "XXX-XX-" + digits[len(digits)-4:]
}

// screenNumber writes the last 4 digits for the screens: "•••-••-6789".
func screenNumber(digits string) string {
	if len(digits) < 4 {
		return ""
	}
	return "•••-••-" + digits[len(digits)-4:]
}

// fromRecord turns remembered numbers into the numbers of a print: all of
// them for a final copy, the last 4 digits of the Social Security numbers for
// a draft.
func fromRecord(rec *identity.Record, masked bool) *numbers {
	if rec == nil {
		return nil
	}
	n := &numbers{masked: masked, ssn: map[string]string{}, ipPin: map[string]string{}, outside: map[string]string{}}
	for id, d := range rec.Numbers {
		if masked {
			d = maskedNumber(d)
		}
		n.ssn[id] = d
	}
	for k, d := range rec.Outside {
		if masked {
			d = maskedNumber(d)
		}
		n.outside[k] = d
	}
	if !masked {
		for id, p := range rec.PINs {
			n.ipPin[id] = p.PIN
		}
		if rec.Bank != nil {
			b := *rec.Bank
			n.bank = &b
		}
	}
	return n
}

// remembered returns the numbers remembered for a household, nil when none
// are (or they can't be read any more), and why not.
func (p *Printer) remembered(hid string) (*identity.Record, *identity.NotRemembered) {
	if p.ids == nil {
		return nil, &identity.NotRemembered{Reason: identity.ReasonNone}
	}
	rec, err := p.ids.Get(hid)
	if err != nil {
		var nr *identity.NotRemembered
		if errors.As(err, &nr) {
			return nil, nr
		}
		return nil, &identity.NotRemembered{Reason: identity.ReasonNone}
	}
	return rec, nil
}

// rows of the household's details that print a number of someone outside the
// household, by id.
type outsideRows struct {
	alimony   map[string]string // payment id -> recipient's name (agreements before 2019 only)
	providers map[string]string // provider id -> name (providers who are people)
}

func (j *job) outsideRows() outsideRows {
	o := outsideRows{alimony: map[string]string{}, providers: map[string]string{}}
	for _, a := range j.base.Data.Sections.Adjustments.AlimonyPaid {
		if a.ID != "" && deductibleAlimony(a) {
			o.alimony[a.ID] = strings.TrimSpace(a.Recipient)
		}
	}
	for _, pr := range j.base.Data.Sections.Childcare.Providers {
		if pr.ID != "" && strings.TrimSpace(pr.EIN) == "" && !pr.TaxExempt {
			o.providers[pr.ID] = strings.TrimSpace(pr.Name)
		}
	}
	return o
}

// deductibleAlimony reports alimony paid under an agreement made on or before
// December 31, 2018: only that goes on Schedule 1 line 19a with the
// recipient's number on line 19b.
func deductibleAlimony(a model.AlimonyPayment) bool {
	d := day(a.AgreementDate)
	return !d.IsZero() && !d.After(day("2018-12-31")) && a.Amount != 0
}

// fromRequest checks the numbers typed in the save box (D6) and returns them
// as the numbers of the print and as a record to remember. Blank numbers are
// written by hand on the printed form.
func (j *job) fromRequest(id *model.Identity) (*numbers, *identity.Record, error) {
	raw, err := json.Marshal(id)
	if err != nil {
		return nil, nil, apperr.Invalid("identity", "The identity numbers could not be read.")
	}
	if err := model.ValidateIdentity(raw); err != nil {
		return nil, nil, invalid(err, "identity")
	}
	rec := &identity.Record{Numbers: identity.Numbers{}, PINs: identity.PINs{}, Outside: identity.Outside{}}
	n := &numbers{typed: true, ssn: map[string]string{}, ipPin: map[string]string{}, outside: map[string]string{}}
	owner := map[string]string{} // digits -> the field that has them
	for i, pr := range id.People {
		path := fmt.Sprintf("identity.people.%d", i)
		if j.hh.person(pr.Person) == nil {
			return nil, nil, apperr.Invalid(path+".person", "This person isn't in the household any more. Close the box and open it again.")
		}
		if s := strings.TrimSpace(pr.SSN); s != "" {
			d, kind, err := identity.CheckTaxpayerNumber(s)
			if err != nil {
				return nil, nil, apperr.Invalid(path+".ssn", "%s: %s", j.hh.display(pr.Person), messageOf(err))
			}
			if kind == identity.KindATIN && (pr.Person == model.PersonTaxpayer || pr.Person == model.PersonSpouse) {
				return nil, nil, apperr.Invalid(path+".ssn", "%s: an adoption taxpayer identification number (ATIN) is only for a child being adopted. Please check it.", j.hh.display(pr.Person))
			}
			if other, dup := owner[d]; dup {
				return nil, nil, apperr.Invalid(path+".ssn", "%s: this is also the number typed for %s. Two people can't have the same number.", j.hh.display(pr.Person), other)
			}
			owner[d] = j.hh.display(pr.Person)
			rec.Numbers[pr.Person] = d
			n.ssn[pr.Person] = d
		}
		if s := strings.TrimSpace(pr.IPPIN); s != "" {
			if pr.Person != model.PersonTaxpayer && pr.Person != model.PersonSpouse {
				return nil, nil, apperr.Invalid(path+".ipPin", "%s: an Identity Protection PIN goes on the return only for you and your spouse.", j.hh.display(pr.Person))
			}
			d, err := identity.CheckPIN(s)
			if err != nil {
				return nil, nil, apperr.Invalid(path+".ipPin", "%s: %s", j.hh.display(pr.Person), messageOf(err))
			}
			rec.PINs[pr.Person] = identity.PIN{PIN: d}
			n.ipPin[pr.Person] = d
		}
	}
	rows := j.outsideRows()
	outside := func(path, key, value, who string) error {
		s := strings.TrimSpace(value)
		if s == "" {
			return nil
		}
		d, kind, err := identity.CheckTaxpayerNumber(s)
		if err != nil {
			return apperr.Invalid(path, "%s: %s", who, messageOf(err))
		}
		if kind == identity.KindATIN {
			return apperr.Invalid(path, "%s: an adoption taxpayer identification number (ATIN) is only for a child being adopted. Please check it.", who)
		}
		if other, own := owner[d]; own {
			return apperr.Invalid(path, "%s: this is the number typed for %s, who is in your household. Please check it.", who, other)
		}
		rec.Outside[key] = d
		n.outside[key] = d
		return nil
	}
	if err := outside("identity.formerSpouseSsn", identity.OutsideFormerSpouse, id.FormerSpouseSSN, "Former spouse"); err != nil {
		return nil, nil, err
	}
	if err := outside("identity.mortgagePayeeSsn", identity.OutsideMortgagePayee, id.MortgagePayeeSSN, "Person you paid mortgage interest to"); err != nil {
		return nil, nil, err
	}
	for i, a := range id.Alimony {
		path := fmt.Sprintf("identity.alimony.%d", i)
		name, ok := rows.alimony[a.ID]
		if !ok && strings.TrimSpace(a.SSN) != "" {
			return nil, nil, apperr.Invalid(path+".id", "This alimony payment isn't in Details any more. Close the box and open it again.")
		}
		if err := outside(path+".ssn", identity.OutsideAlimony+a.ID, a.SSN, nameOr(name, "Alimony recipient")); err != nil {
			return nil, nil, err
		}
	}
	for i, c := range id.CareProviders {
		path := fmt.Sprintf("identity.careProviders.%d", i)
		name, ok := rows.providers[c.ID]
		if !ok && strings.TrimSpace(c.SSN) != "" {
			return nil, nil, apperr.Invalid(path+".id", "This care provider isn't in Details any more, or has an employer identification number there.")
		}
		if err := outside(path+".ssn", identity.OutsideCareProvider+c.ID, c.SSN, nameOr(name, "Care provider")); err != nil {
			return nil, nil, err
		}
	}
	b := id.Refund
	if routing, account, kind := strings.TrimSpace(b.RoutingNumber), strings.TrimSpace(b.AccountNumber), strings.TrimSpace(b.AccountType); routing != "" || account != "" || kind != "" {
		var bank identity.BankAccount
		switch {
		case routing == "":
			return nil, nil, apperr.Invalid("identity.refund.routingNumber", "Type the routing number too, or leave the bank boxes empty for a paper check.")
		case account == "":
			return nil, nil, apperr.Invalid("identity.refund.accountNumber", "Type the account number too, or leave the bank boxes empty for a paper check.")
		case kind == "":
			return nil, nil, apperr.Invalid("identity.refund.accountType", "Choose checking or savings.")
		}
		if bank.Routing, err = identity.CheckRouting(routing); err != nil {
			return nil, nil, apperr.Invalid("identity.refund.routingNumber", "%s", messageOf(err))
		}
		if bank.Account, err = identity.CheckAccount(account); err != nil {
			return nil, nil, apperr.Invalid("identity.refund.accountNumber", "%s", messageOf(err))
		}
		if bank.Type, err = identity.CheckAccountType(kind); err != nil {
			return nil, nil, apperr.Invalid("identity.refund.accountType", "%s", messageOf(err))
		}
		rec.Bank = &bank
		n.bank = &bank
	}
	return n, rec, nil
}

func nameOr(name, fallback string) string {
	if name != "" {
		return name
	}
	return fallback
}

// messageOf is the plain message of a refused number (it never holds the value).
func messageOf(err error) string {
	var fe *identity.FieldError
	if errors.As(err, &fe) {
		return fe.Message
	}
	return "Please check it."
}

// invalid turns a model refusal into a 400 answer with its field.
func invalid(err error, fallback string) error {
	var vf interface{ ValidationField() string }
	for e := err; e != nil; {
		if v, ok := e.(interface{ ValidationField() string }); ok {
			vf = v
			break
		}
		u, ok := e.(interface{ Unwrap() error })
		if !ok {
			break
		}
		e = u.Unwrap()
	}
	field := fallback
	if vf != nil && vf.ValidationField() != "" {
		field = vf.ValidationField()
	}
	return apperr.Invalid(field, "%s", err.Error())
}

// remember keeps the numbers of a final copy encrypted on this computer, or
// forgets the ones remembered when "Remember these on this computer" is not
// checked. It also keeps the check box's state in the year's print section.
func (j *job) remember(rec *identity.Record, keep bool) error {
	if j.p.ids == nil {
		return nil
	}
	if keep {
		if err := j.p.ids.Put(j.h.ID, *rec); err != nil {
			var fe *identity.FieldError
			if errors.As(err, &fe) {
				return apperr.Invalid("identity", "%s", fe.Message)
			}
			return err
		}
	} else if err := j.p.ids.Delete(j.h.ID); err != nil {
		return err
	}
	return updatePrint(j.ctx, j.h, j.year, func(pr *model.Print) bool {
		if pr.RememberIdentity == keep {
			return false
		}
		pr.RememberIdentity = keep
		return true
	})
}

// asks lists the identity numbers the forms of this return print: the rows of
// the Save final copy dialog (D6), each with what is remembered of it.
func (j *job) asks(rec *identity.Record) []engine.IdentityAsk {
	var out []engine.IdentityAsk
	attached, _ := j.forms()
	has := map[string]bool{}
	for _, f := range attached {
		has[f.ID] = true
	}
	schedules := []string{"Form 1040"}
	for _, f := range attached {
		if f.ID != "f1040" && !contains(schedules, tabName(f.ID)) {
			schedules = append(schedules, tabName(f.ID))
		}
	}
	remembered := func(person string) string {
		if rec != nil && rec.Numbers[person] != "" {
			return "ending " + rec.Numbers[person][len(rec.Numbers[person])-4:]
		}
		return ""
	}
	add := func(a engine.IdentityAsk) {
		if a.Forms == nil {
			a.Forms = []string{}
		}
		out = append(out, a)
	}
	// Form 4868 prints only the filers' numbers (lines 2 and 3).
	if j.what == WhatExtension {
		add(engine.IdentityAsk{Key: "ssn:" + model.PersonTaxpayer, Person: model.PersonTaxpayer, Label: j.hh.display(model.PersonTaxpayer),
			Kind: "ssn", Forms: []string{"Form 4868 line 2"}, Remembered: remembered(model.PersonTaxpayer)})
		if j.hh.joint() {
			add(engine.IdentityAsk{Key: "ssn:" + model.PersonSpouse, Person: model.PersonSpouse, Label: j.hh.display(model.PersonSpouse),
				Kind: "ssn", Forms: []string{"Form 4868 line 3"}, Remembered: remembered(model.PersonSpouse)})
		}
		return out
	}
	add(engine.IdentityAsk{Key: "ssn:" + model.PersonTaxpayer, Person: model.PersonTaxpayer, Label: j.hh.display(model.PersonTaxpayer),
		Kind: "ssn", Forms: schedules, Remembered: remembered(model.PersonTaxpayer)})
	if j.hh.spouseOnReturn() {
		forms := []string{"Form 1040"}
		if j.hh.joint() {
			forms = append(forms, j.ownedForms(model.PersonSpouse)...)
		}
		add(engine.IdentityAsk{Key: "ssn:" + model.PersonSpouse, Person: model.PersonSpouse, Label: j.hh.display(model.PersonSpouse),
			Kind: "ssn", Forms: forms, Remembered: remembered(model.PersonSpouse)})
	}
	seen := map[string]bool{model.PersonTaxpayer: true, model.PersonSpouse: true}
	for i, d := range j.hh.deps {
		where := "Form 1040, dependents"
		if i >= 4 {
			where = "Statement: dependents beyond the four Form 1040 has room for"
		}
		forms := append([]string{where}, j.personForms(d.ID)...)
		add(engine.IdentityAsk{Key: "ssn:" + d.ID, Person: d.ID, Label: j.hh.display(d.ID), Kind: "ssn", Forms: forms, Remembered: remembered(d.ID)})
		seen[d.ID] = true
	}
	// people the forms name besides the filers and the dependents (a person cared
	// for, a student) need their number too
	for _, id := range j.referencedPeople() {
		if !seen[id] && j.hh.person(id) != nil {
			add(engine.IdentityAsk{Key: "ssn:" + id, Person: id, Label: j.hh.display(id), Kind: "ssn", Forms: j.personForms(id), Remembered: remembered(id)})
			seen[id] = true
		}
	}
	for _, id := range j.hh.filers() {
		r := ""
		if rec != nil {
			if p, ok := rec.PINs[id]; ok {
				r = fmt.Sprintf("Remembered for %d", p.Year)
			}
		}
		add(engine.IdentityAsk{Key: "ipPin:" + id, Person: id, Label: j.hh.display(id), Kind: "ipPin",
			Forms: []string{"Form 1040, page 2 (only if the IRS sent one)"}, Remembered: r})
	}
	if j.wantsDeposit() {
		r := ""
		if rec != nil && rec.Bank != nil {
			r = rec.Bank.Type + " account ending " + lastFour(rec.Bank.Account)
		}
		add(engine.IdentityAsk{Key: "refund", Label: "Refund by direct deposit", Kind: "bank", Forms: []string{"Form 1040 lines 35b to 35d"}, Remembered: r})
	}
	outside := func(key, label, form string) {
		r := ""
		if rec != nil && rec.Outside[key] != "" {
			r = "ending " + lastFour(rec.Outside[key])
		}
		add(engine.IdentityAsk{Key: key, Label: label, Kind: "ssn", Forms: []string{form}, Remembered: r})
	}
	if j.base.Data.Sections.Estimates.JointWithFormerSpouse && has["f1040"] {
		outside(identity.OutsideFormerSpouse, "Former spouse you made estimated tax payments with", "Form 1040 line 26")
	}
	rows := j.outsideRows()
	if has["f1040s1"] {
		for _, id := range sortedKeys(rows.alimony) {
			outside(identity.OutsideAlimony+id, "Alimony recipient: "+nameOr(rows.alimony[id], "no name entered"), "Schedule 1 line 19b")
		}
	}
	if it := j.base.Data.Sections.Itemized; has["f1040sa"] && it.MortgageInterest != 0 && strings.TrimSpace(it.MortgagePayee.Name) != "" &&
		strings.TrimSpace(it.MortgagePayee.EIN) == "" {
		outside(identity.OutsideMortgagePayee, "Person you paid mortgage interest to: "+strings.TrimSpace(it.MortgagePayee.Name), "Schedule A line 8b")
	}
	if has["f2441"] {
		for _, id := range sortedKeys(rows.providers) {
			outside(identity.OutsideCareProvider+id, "Care provider: "+nameOr(rows.providers[id], "no name entered"), "Form 2441 line 1")
		}
	}
	return out
}

// wantsDeposit reports a refund the household wants by direct deposit.
func (j *job) wantsDeposit() bool {
	return j.line("35a") > 0 && j.hh.profile.Refund.Method == "deposit"
}

// ownedForms lists the per-person forms of a person ("Form 8889").
func (j *job) ownedForms(person string) []string {
	var out []string
	attached, _ := j.forms()
	for _, f := range attached {
		if f.Owner == person && !contains(out, tabName(f.ID)) {
			out = append(out, tabName(f.ID))
		}
	}
	return out
}

// personForms lists the forms that print a person's number besides Form
// 1040: a person cared for (Form 2441 line 2), a student (Form 8863 line 21).
func (j *job) personForms(person string) []string {
	var out []string
	attached, _ := j.forms()
	for _, f := range attached {
		for k, v := range f.Text {
			if v != person {
				continue
			}
			switch {
			case f.ID == "f2441" && strings.HasPrefix(k, "ws.ref.person") && !contains(out, "Form 2441 line 2"):
				out = append(out, "Form 2441 line 2")
			case f.ID == "f8863" && k == "ws.ref.student" && !contains(out, "Form 8863 line 21"):
				out = append(out, "Form 8863 line 21")
			}
		}
	}
	return out
}

// referencedPeople are the people the forms print a number for besides the
// filers and the dependents on Form 1040.
func (j *job) referencedPeople() []string {
	var out []string
	attached, _ := j.forms()
	for _, f := range attached {
		for k, v := range f.Text {
			if (f.ID == "f2441" && strings.HasPrefix(k, "ws.ref.person")) || (f.ID == "f8863" && k == "ws.ref.student") {
				if !contains(out, v) {
					out = append(out, v)
				}
			}
		}
	}
	sort.Strings(out)
	return out
}

func lastFour(s string) string {
	var b []byte
	for i := 0; i < len(s); i++ {
		if c := s[i]; c >= '0' && c <= '9' || c >= 'A' && c <= 'Z' || c >= 'a' && c <= 'z' {
			b = append(b, c)
		}
	}
	if len(b) <= 4 {
		return string(b[len(b)/2:])
	}
	return string(b[len(b)-4:])
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

func sortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// Remembered returns what the screens may show of a household's remembered
// numbers: the last 4 digits of numbers and accounts, and no digit of an
// identity protection PIN ("Remembered for 2026").
func (p *Printer) Remembered(ctx context.Context, h *store.Household) (*engine.RememberedIdentity, error) {
	names, err := identityNames(ctx, h)
	if err != nil {
		return nil, err
	}
	return p.rememberedView(h, names), nil
}

// identityNames names the people a remembered number belongs to: the
// household's people by id, and the people outside the household by the rows
// of the years' details.
func identityNames(ctx context.Context, h *store.Household) (func(key string) string, error) {
	var people model.People
	if sec, err := h.Section(ctx, 0, model.SectionPeople); err != nil {
		return nil, err
	} else if len(sec.Data) > 0 && string(sec.Data) != "null" {
		_ = json.Unmarshal(sec.Data, &people)
	}
	outside := map[string]string{}
	years, err := h.Years(ctx)
	if err != nil {
		return nil, err
	}
	for _, y := range years {
		var adj model.Adjustments
		if sec, err := h.Section(ctx, y.Year, model.SectionAdjustments); err == nil && len(sec.Data) > 0 {
			_ = json.Unmarshal(sec.Data, &adj)
		}
		for _, a := range adj.AlimonyPaid {
			if a.ID != "" && strings.TrimSpace(a.Recipient) != "" {
				outside[identity.OutsideAlimony+a.ID] = "Alimony recipient: " + strings.TrimSpace(a.Recipient)
			}
		}
		var cc model.Childcare
		if sec, err := h.Section(ctx, y.Year, model.SectionChildcare); err == nil && len(sec.Data) > 0 {
			_ = json.Unmarshal(sec.Data, &cc)
		}
		for _, pr := range cc.Providers {
			if pr.ID != "" && strings.TrimSpace(pr.Name) != "" {
				outside[identity.OutsideCareProvider+pr.ID] = "Care provider: " + strings.TrimSpace(pr.Name)
			}
		}
		var it model.Itemized
		if sec, err := h.Section(ctx, y.Year, model.SectionItemized); err == nil && len(sec.Data) > 0 {
			_ = json.Unmarshal(sec.Data, &it)
		}
		if n := strings.TrimSpace(it.MortgagePayee.Name); n != "" {
			outside[identity.OutsideMortgagePayee] = "Person you paid mortgage interest to: " + n
		}
	}
	hh := &household{people: people}
	return func(key string) string {
		if l, ok := outside[key]; ok {
			return l
		}
		switch {
		case key == identity.OutsideFormerSpouse:
			return "Former spouse you made estimated tax payments with"
		case key == identity.OutsideMortgagePayee:
			return "Person you paid mortgage interest to"
		case strings.HasPrefix(key, identity.OutsideAlimony):
			return "Alimony recipient"
		case strings.HasPrefix(key, identity.OutsideCareProvider):
			return "Care provider"
		}
		if hh.person(key) != nil {
			return hh.display(key)
		}
		return "Someone no longer in the household"
	}, nil
}

func (p *Printer) rememberedView(h *store.Household, names func(key string) string) *engine.RememberedIdentity {
	v := &engine.RememberedIdentity{People: []engine.MaskedPerson{}, Outside: []engine.MaskedOutside{}}
	rec, why := p.remembered(h.ID)
	if rec == nil {
		if why != nil && why.Unreadable() {
			v.Words = "The numbers remembered on this computer can't be read any more (" + why.Reason + "). Type them again when you save a final copy."
		}
		return v
	}
	v.Remembered = true
	v.SavedAt = rec.SavedAt.UTC().Format("2006-01-02T15:04:05Z07:00")
	ids := map[string]bool{}
	for id := range rec.Numbers {
		ids[id] = true
	}
	for id := range rec.PINs {
		ids[id] = true
	}
	order := func(id string) string {
		switch id {
		case model.PersonTaxpayer:
			return "0"
		case model.PersonSpouse:
			return "1"
		}
		return "2" + id
	}
	list := sortedKeys(ids)
	sort.SliceStable(list, func(a, b int) bool { return order(list[a]) < order(list[b]) })
	for _, id := range list {
		mp := engine.MaskedPerson{Person: id, SSN: screenNumber(rec.Numbers[id]), Name: names(id)}
		if pin, ok := rec.PINs[id]; ok {
			mp.IPPIN = true
			mp.IPPinWords = fmt.Sprintf("Remembered for %d", pin.Year)
		}
		v.People = append(v.People, mp)
	}
	if rec.Bank != nil {
		v.Refund = rec.Bank.Type + " account ending " + lastFour(rec.Bank.Account)
	}
	for _, k := range sortedKeys(rec.Outside) {
		v.Outside = append(v.Outside, engine.MaskedOutside{Key: k, Label: names(k), SSN: screenNumber(rec.Outside[k])})
	}
	return v
}

// Forget forgets the numbers remembered for a household and unticks
// "Remember these on this computer" in its years.
func (p *Printer) Forget(h *store.Household) error {
	if p.ids != nil {
		if err := p.ids.Delete(h.ID); err != nil {
			return err
		}
	}
	return untickRemember(h)
}

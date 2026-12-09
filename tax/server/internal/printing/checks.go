package printing

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"

	"seriextax/internal/engine"
	"seriextax/internal/forms"
	"seriextax/internal/model"
)

// The checks before a final copy (final-ux 9.2). Each passes or names its fix.
// A draft is always allowed; a final copy needs every one, and while one
// fails the button reads "Save final copy (2 to do)" and opens the first.
//
//	finalForms     Final 2026 IRS forms are in this version.
//	nothingToFix   Nothing left to fix.
//	questions      Every question answered or marked as checked.
//	estimates      No estimates or expected documents left.
//	notPlan        Printing your return, not a plan.
//	formQuestions  Questions on the form answered.
//	people         Names, address and dependents complete.
//	notCovered     Nothing marked "not covered".
//	fits           Every amount fits its box (the filler's report, finding X01).
//	identity       Social Security numbers typed in the save box, or left blank on purpose to write by hand.
//
// Preparer mode adds check 11: a saved sign-off before the final copy.

// fitReport is what the filler said about the forms of a file: values
// shortened, characters replaced, boxes left empty.
type fitReport struct {
	issues []forms.Issue
	err    error
}

// fitCacheSize is how many reports the printer keeps (one per run).
const fitCacheSize = 16

// fit fills the forms of the IRS file (without identity numbers, which
// always fit their boxes) and keeps the filler's warnings. The report is kept
// by what the forms hold, so a save that changes nothing on them (a decision,
// a plan, the saved-copies log) doesn't fill them again.
func (j *job) fit() *fitReport {
	attached, _ := j.forms()
	var ins []forms.Instance
	for _, f := range attached {
		if _, err := forms.Lookup(j.year, f.ID); err == nil {
			ins = append(ins, j.instance(f, nil))
		}
	}
	b, _ := json.Marshal(ins)
	sum := sha256.Sum256(append(b, byte(j.year), byte(j.year>>8)))
	key := hex.EncodeToString(sum[:16])
	p := j.p
	p.fitMu.Lock()
	if r, ok := p.fits[key]; ok {
		p.fitMu.Unlock()
		return r
	}
	p.fitMu.Unlock()
	r := &fitReport{}
	if len(ins) > 0 {
		res, err := forms.Assemble(j.ctx, j.year, ins, forms.Options{})
		if err != nil {
			r.err = err
		} else {
			for _, is := range res.Issues {
				if is.Warning && is.Code != forms.IssueMissingForm {
					r.issues = append(r.issues, is)
				}
			}
		}
	}
	p.fitMu.Lock()
	if _, ok := p.fits[key]; !ok {
		p.fits[key] = r
		p.order = append(p.order, key)
		if len(p.order) > fitCacheSize {
			delete(p.fits, p.order[0])
			p.order = p.order[1:]
		}
	}
	p.fitMu.Unlock()
	return r
}

// check builds one check.
func check(id string, ok bool, words string, fix *engine.Target) engine.PrintCheck {
	return engine.PrintCheck{ID: id, OK: ok, Words: words, Fix: fix}
}

// checks lists the checks of the package being printed.
func (j *job) checks() []engine.PrintCheck {
	switch j.what {
	case WhatPlan:
		return []engine.PrintCheck{check("notPlan", false,
			fmt.Sprintf("This is the plan %s, a what-if: it prints as a practice copy, never as a final copy.", j.planName()),
			&engine.Target{Kind: "print"})}
	case WhatExtension:
		return []engine.PrintCheck{j.finalFormsCheck([]string{"f4868"}), j.peopleCheck(), j.identityCheck()}
	}
	attached, _ := j.forms()
	var ids []string
	for _, f := range attached {
		if !contains(ids, f.ID) {
			ids = append(ids, f.ID)
		}
	}
	checks := []engine.PrintCheck{
		j.finalFormsCheck(ids),
		j.findingsCheck("nothingToFix", "Nothing left to fix.", "fix"),
		j.questionsCheck(),
		j.estimatesCheck(),
		check("notPlan", true, "Printing your return, not a plan.", nil),
		j.formQuestionsCheck(),
		j.peopleCheck(),
		j.notCoveredCheck(),
		j.fitsCheck(),
		j.identityCheck(),
	}
	review := j.run.Data.Sections.Review
	if review.PreparerMode || len(review.Overrides) > 0 || review.SignOff != nil {
		words := "Sign off the return before saving a final copy."
		ok := review.SignOff != nil
		if ok {
			words = "Signed off by " + review.SignOff.Name + "."
		}
		checks = append(checks, check("signOff", ok, words, &engine.Target{Kind: "print"}))
	}
	return checks
}

// finalFormsCheck: every form of the file is a final IRS form for the year.
func (j *job) finalFormsCheck(ids []string) engine.PrintCheck {
	var drafts, missing []string
	for _, id := range ids {
		r, err := forms.Lookup(j.year, id)
		switch {
		case err != nil:
			missing = append(missing, tabName(id))
		case r.Draft():
			drafts = append(drafts, tabName(id))
		}
	}
	switch {
	case len(missing) > 0:
		return check("finalForms", false, fmt.Sprintf("The IRS hasn't posted %s for %d yet, not even as a draft. A final copy waits for it; drafts print a stand-in page.",
			joinAnd(missing), j.year), &engine.Target{Kind: "help"})
	case len(drafts) > 0:
		return check("finalForms", false, fmt.Sprintf("Final %d IRS forms: not out yet (usually Dec–Jan; they come in an update). %s %s IRS %s.",
			j.year, joinAnd(drafts), map[bool]string{true: "is an", false: "are"}[len(drafts) == 1], map[bool]string{true: "draft", false: "drafts"}[len(drafts) == 1]),
			&engine.Target{Kind: "help"})
	}
	return check("finalForms", true, fmt.Sprintf("Final %d IRS forms are in this version.", j.year), nil)
}

// findingsCheck: no open finding of a kind ("fix", "notCovered").
func (j *job) findingsCheck(id, okWords, kind string) engine.PrintCheck {
	res := j.run.Result
	if contains(res.Pending, "findings") {
		return check(id, false, "The findings aren't checked in this version yet, so a final copy can't be saved.", &engine.Target{Kind: "help"})
	}
	var open []engine.Finding
	for _, f := range res.Findings {
		if f.Kind == kind && f.Decision == nil {
			open = append(open, f)
		}
	}
	if len(open) == 0 {
		return check(id, true, okWords, nil)
	}
	what := map[string][2]string{"fix": {"thing to fix", "things to fix"}, "notCovered": {"item not covered", "items not covered"}}[kind]
	return check(id, false, fmt.Sprintf("%s: %s", upperFirst(plural(len(open), what[0], what[1])), open[0].Title), open[0].Target)
}

// questionsCheck: no open question, and no finding to check that wasn't
// answered or marked as checked.
func (j *job) questionsCheck() engine.PrintCheck {
	st := j.run.Result.Status
	var qs []engine.StatusItem
	for _, it := range st.Items {
		if it.Kind == "question" {
			qs = append(qs, it)
		}
	}
	if len(qs) > 0 {
		return check("questions", false, fmt.Sprintf("%s open: %s", upperFirst(plural(len(qs), "question", "questions")), qs[0].Title), itemTarget(qs[0]))
	}
	if contains(j.run.Result.Pending, "findings") {
		return check("questions", false, "The findings to check aren't figured in this version yet.", &engine.Target{Kind: "help"})
	}
	for _, f := range j.run.Result.Findings {
		if f.Kind == "check" && f.Decision == nil {
			n := 0
			for _, g := range j.run.Result.Findings {
				if g.Kind == "check" && g.Decision == nil {
					n++
				}
			}
			return check("questions", false, fmt.Sprintf("%s to check: %s", upperFirst(plural(n, "finding", "findings")), f.Title), f.Target)
		}
	}
	return check("questions", true, "Every question answered or marked as checked.", nil)
}

// itemTarget is where an estimate, expected document or question is fixed.
func itemTarget(it engine.StatusItem) *engine.Target {
	switch {
	case it.DocumentID != 0:
		return &engine.Target{Kind: "document", DocumentID: it.DocumentID, Field: it.Field}
	case it.Topic != "":
		return &engine.Target{Kind: "topic", Topic: it.Topic, Field: it.Field}
	}
	return &engine.Target{Kind: "help"}
}

// estimatesCheck: no estimate or expected document is used.
func (j *job) estimatesCheck() engine.PrintCheck {
	var est, exp []engine.StatusItem
	for _, it := range j.run.Result.Status.Items {
		switch it.Kind {
		case "estimate":
			est = append(est, it)
		case "expected":
			exp = append(exp, it)
		}
	}
	switch {
	case len(est) > 0:
		return check("estimates", false, fmt.Sprintf("%s left: %s", upperFirst(plural(len(est), "estimate", "estimates")), est[0].Title), itemTarget(est[0]))
	case len(exp) > 0:
		return check("estimates", false, fmt.Sprintf("%s still expected: %s", upperFirst(plural(len(exp), "document", "documents")), exp[0].Title), itemTarget(exp[0]))
	}
	return check("estimates", true, "No estimates or expected documents left.", nil)
}

// formQuestionsCheck: the questions printed on the forms are answered.
func (j *job) formQuestionsCheck() engine.PrintCheck {
	for _, is := range j.base.Work.Issues {
		if is.Code == "Q01" || is.Code == "Q02" {
			return check("formQuestions", false, is.Message, &engine.Target{Kind: "topic", Topic: is.Topic, Field: is.Field})
		}
	}
	p := j.hh.profile
	if j.run.Calc.Form("f1040sb") != nil && (p.ForeignAccounts == nil || p.ForeignTrust == nil) {
		return check("formQuestions", false, "Answer the questions about foreign accounts and foreign trusts on Schedule B.",
			&engine.Target{Kind: "topic", Topic: "questions", Field: "profile.foreignAccounts"})
	}
	return check("formQuestions", true, "Questions on the form answered.", nil)
}

// peopleCheck: names, address and dependents are complete.
func (j *job) peopleCheck() engine.PrintCheck {
	hh := j.hh
	miss := func(words, field string, person string) engine.PrintCheck {
		return check("people", false, words, &engine.Target{Kind: "people", Field: field, Person: person})
	}
	for _, id := range hh.filers() {
		p := hh.person(id)
		if p == nil || strings.TrimSpace(p.FirstName) == "" || strings.TrimSpace(p.LastName) == "" {
			who := "your"
			if id == model.PersonSpouse {
				who = "your spouse's"
			}
			return miss(fmt.Sprintf("Add %s first and last name.", who), "people."+id+".lastName", id)
		}
	}
	if hh.status == "mfs" && hh.people.Spouse != nil && strings.TrimSpace(hh.people.Spouse.LastName) == "" {
		return miss("Add your spouse's name: a separate return prints it.", "people.spouse.lastName", model.PersonSpouse)
	}
	for _, is := range j.base.Work.Issues {
		switch is.Code {
		case "Q03", "P01", "P02":
			return check("people", false, is.Message, &engine.Target{Kind: "people", Field: is.Field, Person: is.Person})
		}
	}
	for _, d := range hh.deps {
		if strings.TrimSpace(d.FirstName) == "" || strings.TrimSpace(d.LastName) == "" {
			return miss("Add the first and last name of every dependent.", "people.dependents."+d.ID+".lastName", d.ID)
		}
	}
	a := hh.profile.Address
	switch {
	case strings.TrimSpace(a.Street) == "" || strings.TrimSpace(a.City) == "":
		return miss("Add your home address. It goes on the form and picks the IRS mailing address.", "profile.address", model.PersonTaxpayer)
	case !hh.foreign() && (strings.TrimSpace(a.State) == "" || strings.TrimSpace(a.ZIP) == ""):
		return miss("Add the state and ZIP code of your address.", "profile.address", model.PersonTaxpayer)
	}
	return check("people", true, "Names, address and dependents complete.", nil)
}

// notCoveredCheck: nothing the return can't handle in this version.
func (j *job) notCoveredCheck() engine.PrintCheck {
	if contains(j.run.Result.Pending, "findings") {
		for _, is := range j.base.Work.Issues {
			if is.Code == "D13" || is.Code == "P06" || is.Code == "P09" {
				return check("notCovered", false, is.Message, &engine.Target{Kind: "topic", Topic: is.Topic, Field: is.Field})
			}
		}
		if len(j.hh.profile.NotCovered) > 0 {
			return check("notCovered", false, "Something you said happened this year isn't covered in this version, so the return isn't complete.",
				&engine.Target{Kind: "topic", Topic: "questions"})
		}
		return check("notCovered", true, "Nothing marked \"not covered\".", nil)
	}
	return j.findingsCheck("notCovered", "Nothing marked \"not covered\".", "notCovered")
}

// fitsCheck: the filler printed every value as given.
func (j *job) fitsCheck() engine.PrintCheck {
	r := j.fit()
	switch {
	case r.err != nil:
		return check("fits", false, "The forms couldn't be filled to check them: "+r.err.Error(), &engine.Target{Kind: "help"})
	case len(r.issues) == 0:
		return check("fits", true, "Every amount fits its box.", nil)
	}
	is := r.issues[0]
	words := fmt.Sprintf("%s on %s: %s", upperFirst(plural(len(r.issues), "box isn't printed exactly as entered", "boxes aren't printed exactly as entered")), is.Label, is.Message)
	if len(r.issues) == 1 {
		words = fmt.Sprintf("%s: %s", is.Label, is.Message)
	}
	var fix *engine.Target
	if is.Key != "" {
		fix = &engine.Target{Kind: "line", Line: is.Form + ":" + is.Key}
	}
	return check("fits", false, words, fix)
}

// identityCheck says how the numbers get on the forms. It never fails: a
// number left blank is written by hand.
func (j *job) identityCheck() engine.PrintCheck {
	rec, _ := j.p.remembered(j.h.ID)
	words := "Social Security numbers: type them in the save box, or leave them blank to write them by hand."
	if rec != nil && len(rec.Numbers) > 0 {
		var missing []string
		for _, a := range j.asks(rec) {
			if a.Kind == "ssn" && a.Person != "" && a.Remembered == "" {
				missing = append(missing, a.Label)
			}
		}
		words = "Social Security numbers: remembered on this computer. You can change them in the save box."
		if len(missing) > 0 {
			words = fmt.Sprintf("Social Security numbers: remembered on this computer, except %s. Type it in the save box, or write it by hand.", joinAnd(missing))
		}
	}
	return check("identity", true, words, nil)
}

// firstFailed is the first check that fails, for the 409 answer of a final
// copy that isn't allowed yet.
func firstFailed(cs []engine.PrintCheck) *engine.PrintCheck {
	for i := range cs {
		if !cs[i].OK {
			return &cs[i]
		}
	}
	return nil
}

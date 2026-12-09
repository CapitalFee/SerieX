package findings

import (
	"fmt"

	"seriextax/internal/engine"
	"seriextax/internal/model"
	"seriextax/internal/workpaper"
)

// The Q group: the questions printed on Form 1040 (final-ux 5, Q01 to Q03).
// A planning-only year has no form to file, so its form questions wait until
// the year is a return.
func init() {
	Register(Group{ID: "Q", Codes: []string{"Q01", "Q02", "Q03"}, Find: questions})
}

func questions(c *Context) {
	if c.Planning() {
		c.Skip("Q01", "Q02", "Q03")
		return
	}
	q01DigitalAssets(c)
	q02Citizenship(c)
	q03Address(c)
}

// Q01 (fix): the digital asset question is unanswered.
func q01DigitalAssets(c *Context) {
	if len(c.Issues("Q01")) == 0 {
		return
	}
	c.Add(engine.Finding{
		ID: ID("Q01", "digitalAssets"), Code: "Q01", Kind: Fix,
		Title:   "Answer the digital asset question on Form 1040.",
		Why:     "Every return must answer it, yes or no.",
		Buttons: []engine.FindingButton{Answer("Answer", TopicTarget(workpaper.TopicQuestions, "profile.digitalAssets"))},
	})
}

// Q02 (fix): the 2026 question about citizenship or permission to work is
// unanswered for a filer. One finding names who still has to answer.
func q02Citizenship(c *Context) {
	missing := map[string]bool{}
	for _, is := range c.Issues("Q02") {
		missing[is.Person] = true
	}
	if len(missing) == 0 {
		return
	}
	field := map[string]string{model.PersonTaxpayer: "profile.you.usStatus", model.PersonSpouse: "profile.spouse.usStatus"}
	first := model.PersonTaxpayer
	if !missing[first] {
		first = model.PersonSpouse
	}
	title := fmt.Sprintf("Answer the new %d question about citizenship or permission to work", c.Year)
	switch {
	case len(missing) > 1:
		title += ", for each of you."
	case c.Joint():
		title += " for " + c.Name(first) + "."
		if c.Name(first) == "you" {
			title = fmt.Sprintf("Answer the new %d question about citizenship or permission to work for yourself.", c.Year)
		}
	default:
		title += "."
	}
	c.Add(engine.Finding{
		ID: ID("Q02", "usStatus"), Code: "Q02", Kind: Fix, Title: title,
		Why:     fmt.Sprintf("The %d form asks it of each person filing.", c.Year),
		Buttons: []engine.FindingButton{Answer("Answer", TopicTarget(workpaper.TopicQuestions, field[first]))},
	})
}

// Q03 (fix): no home address.
func q03Address(c *Context) {
	if len(c.Issues("Q03")) == 0 {
		return
	}
	c.Add(engine.Finding{
		ID: ID("Q03", "address"), Code: "Q03", Kind: Fix,
		Title:   "Add your home address.",
		Why:     "It goes on the form and picks the IRS mailing address.",
		Buttons: []engine.FindingButton{Open("Add it", TopicTarget(workpaper.TopicPeople, "profile.address"))},
	})
}

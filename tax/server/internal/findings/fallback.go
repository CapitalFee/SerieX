package findings

import (
	"sort"
	"strings"

	"seriextax/internal/engine"
	"seriextax/internal/workpaper"
)

// The workpaper reports missing facts as issues and open questions, each
// with the code of the finding it feeds. An issue or a question that no group
// answers for still becomes a finding here, with the workpaper's own words, so
// nothing it finds goes unsaid. These are its own codes, which have no entry
// in final-ux 5 (workpaper.Issue lists them). Plain spells out the short
// forms in those words ("HSA", "Pub. 525"):
//
//	W01  no filing status chosen: figured as single                fix
//	W02  a spouse's document on a return that isn't joint          check
//	W03  is this 1099 pay for a business? (open question)          check
//	W04  a state refund for another year than last year            check
//	W05  was this HSA payout used for medical costs? (question)    check
//	W06  money for a form this version doesn't figure yet          not covered
//	W07  alimony without the date of the agreement (left out)      fix
//	W08  a 1099-R's answers the forms can't take                   fix
//
// A code of the catalog gets the same treatment while no group lists it in
// Group.Codes (a later track's group), when its group never reads an issue
// or question with it (Context.Issues, Context.Questions, Context.Skip), and
// when its group panics and is left out. Such a finding keeps the kind the
// catalog gives the code (a D01 issue is a pay stub that can't be projected:
// a fix), and its id is ID(code, the issue's id without "issue:" or
// "question:"), so a group built later that keeps the same id keeps the
// decisions saved on it.
var fallbackKinds = map[string]string{
	"W01": Fix, "W02": Check, "W03": Check, "W04": Check, "W05": Check, "W06": NotCovered, "W07": Fix, "W08": Fix,
	// catalog codes the workpaper raises itself
	"P01": Fix, "P02": Fix, "P03": Check, "P06": NotCovered, "P09": NotCovered,
	"Q01": Fix, "Q02": Fix, "Q03": Fix,
	"D01": Fix, "D06": Check, "D07": Check, "D08": Check, "D11": Check, "D13": NotCovered, "D17": Fix,
	"C04": Check,
}

func fallback(c *Context) {
	keep := c.names()
	for _, is := range c.Work.Issues {
		if c.handled("issue", is.Code, is.ID) {
			continue
		}
		kind := fallbackKinds[is.Code]
		if kind == "" {
			kind = Check
		}
		title, why := Sentences(Plain(is.Message, keep...))
		t := issueTarget(c, is.DocumentID, is.Topic, is.Person, is.Field)
		c.Add(engine.Finding{
			ID: ID(is.Code, strings.TrimPrefix(is.ID, "issue:")), Code: is.Code, Kind: kind, Title: title, Why: why,
			Next:    questionNext(c, title, t),
			Buttons: []engine.FindingButton{Open(openWords(c, t), t)},
		})
	}
	// Open questions: every question keeps an amount counted on an assumption,
	// so it is a finding to check until it is answered.
	qs := append([]workpaper.StatusItem(nil), c.Work.Status.Questions...)
	sort.SliceStable(qs, func(i, j int) bool { return idLess(qs[i].ID, qs[j].ID) })
	for _, q := range qs {
		if c.handled("question", q.Code, q.ID) {
			continue
		}
		kind := fallbackKinds[q.Code]
		if kind == "" {
			kind = Check
		}
		t := issueTarget(c, q.DocumentID, q.Topic, q.Person, q.Field)
		title, why := Plain(q.Title, keep...), Plain(q.Assumption, keep...)
		c.Add(engine.Finding{
			ID: ID(q.Code, strings.TrimPrefix(q.ID, "question:")), Code: q.Code, Kind: kind, Title: title, Why: why,
			Next:    questionNext(c, title, t),
			Buttons: []engine.FindingButton{Answer("Answer", t)},
		})
	}
}

// names are the names Plain leaves as they are in the workpaper's words:
// every document's issuer and label, and every person's first name ("HSA
// Bank" stays "HSA Bank").
func (c *Context) names() []string {
	var out []string
	for _, d := range c.Docs() {
		out = append(out, d.Issuer, d.Label)
	}
	p := c.Data.People
	out = append(out, p.Taxpayer.FirstName)
	if p.Spouse != nil {
		out = append(out, p.Spouse.FirstName)
	}
	for _, d := range p.Dependents {
		out = append(out, d.FirstName)
	}
	return out
}

// questionNext is Home's "Next for this household" for a finding whose title
// is a question (Finding.Next): "answer a question about the 1099-NEC from
// Acme Design", or "answer a question in Education". Home shows the title
// itself for any other finding, so it is "" then.
func questionNext(c *Context, title string, t *engine.Target) string {
	if !strings.HasSuffix(title, "?") || t == nil {
		return ""
	}
	switch t.Kind {
	case TargetDocument:
		if d := c.Doc(t.DocumentID); d != nil {
			return "answer a question about " + c.DocTitle(d)
		}
	case TargetTopic:
		if n := topicNames[t.Topic]; n != "" {
			return "answer a question in " + n
		}
	case TargetPeople:
		return "answer a question about " + c.Name(t.Person)
	}
	return ""
}

// issueTarget is where an issue or a question is settled: the document box,
// the Details topic, or the person.
func issueTarget(c *Context, docID int64, topic, person, field string) *engine.Target {
	switch {
	case docID != 0:
		return DocTarget(docID, field)
	case topic == workpaper.TopicPeople && strings.HasPrefix(field, "people."):
		return PersonTarget(person, field[strings.LastIndex(field, ".")+1:])
	case topic != "":
		return TopicTarget(topic, field)
	case person != "":
		return PersonTarget(person, "")
	}
	return TopicTarget(workpaper.TopicPeople, field)
}

// openWords is the label of a button that opens a target.
func openWords(c *Context, t *engine.Target) string {
	switch t.Kind {
	case TargetDocument:
		if d := c.Doc(t.DocumentID); d != nil {
			return OpenLabel(d)
		}
		return "Open the document"
	case TargetPeople:
		return "Open People"
	case TargetTopic:
		if n := topicNames[t.Topic]; n != "" {
			return "Open " + n
		}
	}
	return "Open it"
}

// topicNames are the Details topics in a button's words.
var topicNames = map[string]string{
	workpaper.TopicPeople: "People and filing status", workpaper.TopicQuestions: "Questions on the form",
	workpaper.TopicLastYear: "Last year in 8 numbers", workpaper.TopicSelfEmployment: "Self-employment",
	workpaper.TopicTipsOvertime: "Tips and overtime", workpaper.TopicOtherIncome: "Other income",
	workpaper.TopicEstimates: "Estimated payments", workpaper.TopicCharity: "Gifts to charity",
	workpaper.TopicRetirement: "Retirement and health", workpaper.TopicEducator: "Educator costs",
	workpaper.TopicMedical: "Medical costs", workpaper.TopicStateLocal: "State and local taxes",
	workpaper.TopicMortgage: "Mortgage interest", workpaper.TopicCarLoan: "Car loan interest",
	workpaper.TopicChildCare: "Child care", workpaper.TopicEducation: "Education", workpaper.TopicPlanning: "Planning details",
	workpaper.TopicChoices: "Choices on the return", workpaper.TopicJointItems: "Joint items",
}

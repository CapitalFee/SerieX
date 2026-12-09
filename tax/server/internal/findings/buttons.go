package findings

import "seriextax/internal/engine"

// Button ids. The first button of a finding is its main one. A button with
// Decide saves that decision when pressed (PUT /findings/{fid}/decision):
// with a Note the note is saved as it is, without one the screen asks for a
// short note ("Mark as checked"). The other buttons go to their Target or do
// what their id says:
//
//	open            go to the target (document box, Details topic, person, line)
//	answer          open "Answer a question" (D4) at the target
//	explain         open "Explain this line" (P1) for target.line
//	learnMore       open the help article target.topic
//	markChecked     decide "checked", asking for a short note
//	notForUs        decide "dismissed" ("Not for us")
//	keepBoth        decide "checked" with its note (look-alike or CORRECTED forms)
//	itsRight        decide "checked" with its note (an unusual box that is right)
//	noException     decide "checked" with its note (an early payout with no exception)
//	deleteDocument  delete the target document, after asking
//	replace         the CORRECTED form replaces the target document: delete it, after asking
//	useLastYear     make the expected target document an estimate from last
//	                year's matching document (Status item lastYearDoc)
//	notComing       mark the expected target document "not coming this year"
//	tryInPlan       add target.strategy to a plan (track B6b)
const (
	ButtonOpen           = "open"
	ButtonAnswer         = "answer"
	ButtonExplain        = "explain"
	ButtonLearnMore      = "learnMore"
	ButtonMarkChecked    = "markChecked"
	ButtonNotForUs       = "notForUs"
	ButtonKeepBoth       = "keepBoth"
	ButtonItsRight       = "itsRight"
	ButtonNoException    = "noException"
	ButtonDeleteDocument = "deleteDocument"
	ButtonReplace        = "replace"
	ButtonUseLastYear    = "useLastYear"
	ButtonNotComing      = "notComing"
	ButtonTryInPlan      = "tryInPlan"
)

// Target kinds (engine.Target.Kind).
const (
	TargetDocument = "document" // documentId, and field: the box key ("box1b", "div.box1b", "sales")
	TargetTopic    = "topic"    // a Details topic (workpaper Topic* ids), field: "<section>.<path>"
	TargetPeople   = "people"   // person (taxpayer, spouse or a dependent id), field: "birthDate", "idKind", ...
	TargetLine     = "line"     // line: a line reference ("f1040:19", "f1040s3:11")
	TargetHelp     = "help"     // topic: a help article (see the Help* constants)
	TargetStrategy = "strategy" // strategy: a strategy type ("s01")
	TargetPlan     = "plan"     // the Plan step (strategy: a view such as "twoYears", optional)
	TargetPrint    = "print"    // the Print and file step
)

// Help articles that "Learn more" opens (engine.Target.Topic of a help target).
const (
	HelpForm8332          = "form8332"          // a child claimed with the other parent's release (P06)
	HelpForm8615          = "form8615"          // a child's own return and the tax on a child's investment income (P07)
	HelpCommunityProperty = "communityProperty" // separate returns in a community property state (P09)
	HelpLine32b           = "line32b"           // Schedule 3-A and Form 1040 line 32b (D16)
	HelpNotCovered        = "notCovered"        // what this version doesn't cover (D13: "notCovered.<what>")
)

// DocTarget is a document box: field is the box key inside the document
// ("box1b", "div.box1b", "b.sales"), or "" for the document itself.
func DocTarget(id int64, field string) *engine.Target {
	return &engine.Target{Kind: TargetDocument, DocumentID: id, Field: field}
}

// TopicTarget is a Details topic and, when given, the entry inside it
// ("profile.digitalAssets").
func TopicTarget(topic, field string) *engine.Target {
	return &engine.Target{Kind: TargetTopic, Topic: topic, Field: field}
}

// PersonTarget is a person in People and dependents ("leo", "birthDate").
func PersonTarget(person, field string) *engine.Target {
	return &engine.Target{Kind: TargetPeople, Person: person, Field: field}
}

// LineTarget is a line of the return ("f1040:19").
func LineTarget(ref string) *engine.Target { return &engine.Target{Kind: TargetLine, Line: ref} }

// HelpTarget is a help article.
func HelpTarget(topic string) *engine.Target { return &engine.Target{Kind: TargetHelp, Topic: topic} }

// StrategyTarget is a strategy of the catalog ("s01").
func StrategyTarget(strategy string) *engine.Target {
	return &engine.Target{Kind: TargetStrategy, Strategy: strategy}
}

// PlanTarget is the Plan step, or one of its views ("twoYears").
func PlanTarget(view string) *engine.Target { return &engine.Target{Kind: TargetPlan, Strategy: view} }

// PrintTarget is the Print and file step.
func PrintTarget() *engine.Target { return &engine.Target{Kind: TargetPrint} }

// Open goes to a target: "Add it", "Open the W-2", "Go to the box".
func Open(label string, t *engine.Target) engine.FindingButton {
	return engine.FindingButton{ID: ButtonOpen, Label: label, Target: t}
}

// Answer opens the question at a target: "Answer", "Answer 2 questions".
func Answer(label string, t *engine.Target) engine.FindingButton {
	return engine.FindingButton{ID: ButtonAnswer, Label: label, Target: t}
}

// Explain opens "Explain this line" for a line.
func Explain(line string) engine.FindingButton {
	return engine.FindingButton{ID: ButtonExplain, Label: "Explain", Target: LineTarget(line)}
}

// LearnMore opens a help article.
func LearnMore(topic string) engine.FindingButton {
	return engine.FindingButton{ID: ButtonLearnMore, Label: "Learn more", Target: HelpTarget(topic)}
}

// MarkChecked marks the finding checked; the screen asks for a short note.
func MarkChecked() engine.FindingButton {
	return engine.FindingButton{ID: ButtonMarkChecked, Label: "Mark as checked", Decide: Checked}
}

// NotForUs sets a way to save aside ("Not for us").
func NotForUs() engine.FindingButton {
	return engine.FindingButton{ID: ButtonNotForUs, Label: "Not for us", Decide: Dismissed}
}

// TryInPlan adds a strategy to a plan.
func TryInPlan(strategy string) engine.FindingButton {
	return engine.FindingButton{ID: ButtonTryInPlan, Label: "Try it in a plan", Target: StrategyTarget(strategy)}
}

// Decide is a button that saves a decision with a note of its own.
func Decide(id, label, status, note string) engine.FindingButton {
	return engine.FindingButton{ID: id, Label: label, Decide: status, Note: note}
}

// Action is a button that does what its id says to its target
// (deleteDocument, replace, useLastYear, notComing).
func Action(id, label string, t *engine.Target) engine.FindingButton {
	return engine.FindingButton{ID: id, Label: label, Target: t}
}

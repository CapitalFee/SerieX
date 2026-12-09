package findings

import (
	"strings"
	"testing"
)

func TestQ01DigitalAssets(t *testing.T) {
	hh := newFerrante(t)
	hh.putSection(2026, "profile", strings.Replace(ferranteProfile, `"digitalAssets": false, `, ``, 1))
	res := hh.figure()
	f := wantFinding(t, res, "Q01:digitalAssets", Fix, "Answer the digital asset question on Form 1040.", "Every return must answer it, yes or no.")
	if f.Buttons[0].ID != ButtonAnswer || f.Target.Kind != TargetTopic || f.Target.Topic != "questions" || f.Target.Field != "profile.digitalAssets" {
		t.Errorf("Q01 %+v target %+v", f.Buttons, f.Target)
	}
	if res.Counts.Fix != 1 || res.Counts.Worst != Fix || !strings.HasSuffix(res.Counts.Words, "· 1 to fix") {
		t.Errorf("counts %+v", res.Counts)
	}
	// a Form 1099-DA answers it "Yes" by itself
	hh.addDocument("1099da", "1099-DA Coinbase", "taxpayer", `{"status":"paper","issuerName":"Coinbase",
	 "sales":[{"form8949Box":"G","assetName":"Bitcoin","units":"0.01","dateAcquired":"2026-01-10","dateSold":"2026-05-10","proceeds":90000,"costBasis":80000,"basisReported":true,"term":"short"}]}`)
	wantNone(t, hh.figure(), "Q01")
}

func TestQ02Citizenship(t *testing.T) {
	hh := newFerrante(t)
	hh.putSection(2026, "profile", strings.Replace(ferranteProfile, `"you": {"usStatus": true}, "spouse": {"usStatus": true},`, ``, 1))
	f := wantFinding(t, hh.figure(), "Q02:usStatus", Fix, "Answer the new 2026 question about citizenship or permission to work, for each of you.",
		"The 2026 form asks it of each person filing.")
	if f.Target.Field != "profile.you.usStatus" {
		t.Errorf("Q02 target %+v", f.Target)
	}
	hh.putSection(2026, "profile", strings.Replace(ferranteProfile, `"spouse": {"usStatus": true},`, ``, 1))
	f = wantFinding(t, hh.figure(), "Q02:usStatus", Fix, "Answer the new 2026 question about citizenship or permission to work for Maria.",
		"The 2026 form asks it of each person filing.")
	if f.Target.Field != "profile.spouse.usStatus" {
		t.Errorf("Q02 target %+v", f.Target)
	}
	hs := newSingleParent(t, singleParentPeople, strings.Replace(singleParentProfile, `"you": {"usStatus": true}, `, ``, 1))
	wantFinding(t, hs.figure(), "Q02:usStatus", Fix, "Answer the new 2026 question about citizenship or permission to work.",
		"The 2026 form asks it of each person filing.")

	// the 2025 form has no such question
	h25 := newHousehold(t, 2025, "return")
	h25.putSection(0, "people", singleParentPeople)
	h25.putSection(2025, "profile", strings.Replace(singleParentProfile, `"you": {"usStatus": true}, `, ``, 1))
	h25.addDocument("w2", "W-2 Rose City Clinic", "taxpayer", anaW2)
	wantNone(t, h25.figure(), "Q02")
}

func TestQ03Address(t *testing.T) {
	hh := newFerrante(t)
	hh.putSection(2026, "profile", strings.Replace(ferranteProfile,
		`"address": {"street":"1200 SE Lambert St","apt":"","city":"Portland","state":"OR","zip":"97202","country":"","province":"","postalCode":""},`, ``, 1))
	f := wantFinding(t, hh.figure(), "Q03:address", Fix, "Add your home address.", "It goes on the form and picks the IRS mailing address.")
	if f.Buttons[0].Label != "Add it" || f.Target.Field != "profile.address" {
		t.Errorf("Q03 %+v", f.Buttons)
	}
}

// A planning-only year has no form to file: its form questions wait.
func TestQuestionsWaitInAPlanningYear(t *testing.T) {
	hh := newHousehold(t, 2027, "planning")
	hh.putSection(0, "people", singleParentPeople)
	hh.putSection(2027, "profile", `{"married": false, "filingStatus": "single"}`)
	hh.addDocument("w2", "W-2 Rose City Clinic", "taxpayer", strings.Replace(anaW2, `"status":"paper"`, `"status":"estimate"`, 1))
	res := hh.figure()
	wantNone(t, res, "Q01", "Q02", "Q03")
	if len(findingsOf(res, "D01")) != 1 {
		t.Errorf("the estimate of a planning year still waits: %+v", res.Findings)
	}
}

package findings

import (
	"context"
	"strings"
	"testing"

	"seriextax/internal/engine"
)

func TestN00NothingToFix(t *testing.T) {
	// Olivia Park's 2025 return: final forms, enough withheld, every
	// question answered, filed (else it is past its due date: M03)
	hh := newPark(t, 2025, 2600000)
	wantFinding(t, hh.figure(), "M03:pastDue", Check, "This return is past its due date.",
		"The IRS may charge penalties and interest for filing or paying late. SerieX doesn't work them out.")
	hh.putSection(2025, "print", `{"filed":{"date":"2026-04-10","method":"mail","note":""}}`)
	res := hh.figure()
	f := wantFinding(t, res, "N00:nothing", Note, "Nothing to fix.", "Everything we can check looks right.")
	if len(f.Buttons) != 0 || len(res.Findings) != 1 {
		t.Errorf("N00 %+v; findings %s", f, codesOf(res))
	}
	wellFormed(t, res)

	// a note is open: the 2026 forms are drafts (X02); no N00 until it is set
	// aside
	hn := newPark(t, 2026, 2600000)
	r := hn.figure()
	wantNone(t, r, "N00")
	if findingByID(r, "X02:drafts") == nil || len(r.Findings) != 1 {
		t.Fatalf("2026 findings: %s", codesOf(r))
	}
	decide(t, hn, r, "X02:drafts", Dismissed, "")
	r = hn.figure()
	if findingByID(r, "N00:nothing") == nil || findingByID(r, "X02:drafts").Decision == nil {
		t.Errorf("no N00 after X02 is set aside: %s", codesOf(r))
	}
	wellFormed(t, r)
	// undoing the decision opens X02 again
	if err := UndoDecision(context.Background(), hn.h, 2026, "X02:drafts"); err != nil {
		t.Fatal(err)
	}
	wantNone(t, hn.figure(), "N00")

	// a way to save is open: itemizing is close to the standard deduction
	// (C01); no N00 until it is "Not for us"
	hs := newHousehold(t, 2026, "return")
	hs.putSection(0, "people", parkPeople)
	hs.putSection(2026, "profile", strings.Replace(parkProfile, `"digitalAssets": false`, `"digitalAssets": false, "deduction": "auto"`, 1))
	hs.addDocument("w2", "W-2 Cascade Mills", "taxpayer", `{"status":"paper","issuerName":"Cascade Mills","issuerTin":"93-7777777",
	 "box1":15000000,"box2":2600000,"box3":15000000,"box4":930000,"box5":15000000,"box6":217500,
	 "states":[{"state":"OR","employerStateId":"","stateWages":15000000,"stateTax":800000,"localWages":0,"localTax":0,"locality":""}]}`)
	hs.addDocument("1098", "1098 Harbor Bank", "taxpayer", `{"status":"paper","issuerName":"Harbor Bank","box1":700000}`)
	rs := hs.figure()
	decide(t, hs, rs, "X02:drafts", Dismissed, "")
	rs = hs.figure()
	wantNone(t, rs, "N00")
	if c01 := findingByID(rs, "C01:itemizing"); c01 == nil || c01.Kind != Save || len(rs.Findings) != 2 {
		t.Fatalf("findings with a way to save: %s", codesOf(rs))
	}
	decide(t, hs, rs, "C01:itemizing", Dismissed, "")
	if rs = hs.figure(); findingByID(rs, "N00:nothing") == nil {
		t.Errorf("no N00 after C01 is set aside: %s", codesOf(rs))
	}

	// a finding to check is open: no N00 until it is marked checked
	ho := newPark(t, 2026, 500000)
	r = ho.figure()
	decide(t, ho, r, "X02:drafts", Dismissed, "")
	r = ho.figure()
	wantNone(t, r, "N00")
	if findingByID(r, "M02:lastYear") == nil {
		t.Fatalf("no M02: %s", codesOf(r))
	}
	decide(t, ho, r, "M02:lastYear", Checked, "We didn't file in 2025.")
	if r := ho.figure(); findingByID(r, "N00:nothing") == nil {
		t.Errorf("no N00 after the check: %s", codesOf(r))
	}

	// the Ferrantes wait for a W-2
	wantNone(t, newFerrante(t).figure(), "N00")
}

// decide saves a decision on a finding of a result.
func decide(t *testing.T, hh *household, res *engine.YearResult, id, status, note string) {
	t.Helper()
	if _, err := SaveDecision(context.Background(), hh.h, hh.year, res, id, status, note, fixedNow()); err != nil {
		t.Fatalf("decision on %s: %v", id, err)
	}
}

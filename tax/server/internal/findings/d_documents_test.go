package findings

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"seriextax/internal/engine"
)

const coastalINT = `{"status":"paper","issuerName":"Coastal Credit Union","issuerTin":"93-7777777","box1":11800}`

func TestD01Estimates(t *testing.T) {
	hh := newFerrante(t)
	res := hh.figure()
	harold := hh.docID("W-2 Brightline Logistics")
	f := wantFinding(t, res, "D01:doc:"+itoa(harold), Waiting, "Harold's W-2 is an estimate.",
		"Replace it when the real one comes (usually early February).")
	if f.Buttons[0].Label != "Open the W-2" || *f.Target != (engine.Target{Kind: TargetDocument, DocumentID: harold}) {
		t.Errorf("D01 %+v target %+v", f.Buttons, f.Target)
	}
	// a brokerage statement comes later; a planned estimated payment waits too
	meridian := hh.docID("Meridian Brokerage statement")
	var body map[string]any
	doc, _ := hh.h.Document(context.Background(), 2026, meridian)
	json.Unmarshal(doc.Data, &body)
	body["status"] = "estimate"
	b, _ := json.Marshal(body)
	hh.updateDocument(meridian, string(b))
	hh.putSection(2026, "estimates", `{"payments":[{"date":"2027-01-15","amount":200000,"status":"planned","paidBy":"joint"}]}`)
	res = hh.figure()
	wantFinding(t, res, "D01:doc:"+itoa(meridian), Waiting, "The brokerage statement from Meridian Brokerage is an estimate.",
		"Replace it when the real one comes (usually late February).")
	f = wantFinding(t, res, "D01:section:estimates:0", Waiting, "The estimated payment of $2,000 on Jan 15, 2027 is planned, not paid yet.",
		"Mark it paid once you make it.")
	if f.Target.Kind != TargetTopic || f.Target.Topic != "estimates" || f.Target.Field != "estimates.payments.0.status" {
		t.Errorf("D01 payment target %+v", f.Target)
	}
	if res.Counts.Waiting != 3 {
		t.Errorf("counts %+v", res.Counts)
	}
}

// An estimated W-2 whose boxes are still empty and whose pay stub can't be
// projected counts nothing: a finding to fix says why and goes to the pay
// stub box (the workpaper's D01 issue).
func TestD01PayStubProblem(t *testing.T) {
	hh := newFerrante(t)
	harold := hh.docID("W-2 Brightline Logistics")
	const stubOnly = `{"status":"estimate","estimate":{"method":"payStub","asOf":"2026-10-23"},
	 "payStub":{"payDate":"2026-10-23","frequency":"biweekly","ytdGross":%d,"ytdFederalTax":100000,"ytdRetirement":846154,"takeHome":400400},
	 "issuerName":"Brightline Logistics","issuerTin":"12-3456789","retirementPlan":true}`
	hh.updateDocument(harold, fmt.Sprintf(stubOnly, 800000))
	res := hh.figure()
	id := "D01:doc:" + itoa(harold) + ":payStub"
	f := wantFinding(t, res, id, Fix, "Harold's W-2 can't be estimated from its pay stub.",
		"Before-tax retirement money and benefits can't add up to more than the gross pay. Until the pay stub is fixed, this W-2 counts no wages and no tax withheld.")
	want := engine.Target{Kind: TargetDocument, DocumentID: harold, Field: "payStub.ytdRetirement"}
	if len(f.Buttons) != 1 || f.Buttons[0].ID != ButtonOpen || f.Buttons[0].Label != "Open the W-2" || *f.Buttons[0].Target != want || *f.Target != want {
		t.Errorf("D01 pay stub buttons %+v target %+v", f.Buttons, f.Target)
	}
	// the words are true: line 1a holds Maria's wages only
	if got := lineAmount(res, "f1040:1a"); got != 62880 {
		t.Errorf("line 1a %d, want Maria's 62,880 alone", got)
	}
	// a fix comes before the estimate, which still waits, and nothing says it twice
	at := map[string]int{}
	for i, g := range res.Findings {
		at[g.ID] = i
	}
	waiting, ok := at["D01:doc:"+itoa(harold)]
	if !ok || at[id] > waiting || len(findingsOf(res, "D01")) != 2 || res.Counts.Fix < 1 {
		t.Errorf("findings %+v counts %+v", res.Findings, res.Counts)
	}
	for _, g := range res.Findings {
		if g.ID != id && strings.Contains(g.ID, ":payStub") {
			t.Errorf("the pay stub is said twice: %+v", g)
		}
	}

	// a pay stub saved half-typed: no pay date yet, then no gross pay yet
	hh.updateDocument(harold, strings.Replace(fmt.Sprintf(stubOnly, 13707692), `"payDate":"2026-10-23"`, `"payDate":""`, 1))
	f = wantFinding(t, hh.figure(), id, Fix, "Harold's W-2 can't be estimated from its pay stub.",
		"Enter the pay date shown on the pay stub. Until the pay stub is fixed, this W-2 counts no wages and no tax withheld.")
	if f.Target.Field != "payStub.payDate" {
		t.Errorf("D01 pay date target %+v", f.Target)
	}
	hh.updateDocument(harold, strings.Replace(fmt.Sprintf(stubOnly, 0), `"ytdRetirement":846154`, `"ytdRetirement":0`, 1))
	f = wantFinding(t, hh.figure(), id, Fix, "Harold's W-2 can't be estimated from its pay stub.",
		"Enter the gross pay so far this year from the pay stub. Until the pay stub is fixed, this W-2 counts no wages and no tax withheld.")
	if f.Target.Field != "payStub.ytdGross" {
		t.Errorf("D01 gross pay target %+v", f.Target)
	}

	// a pay stub that projects: Harold's wages count, only the estimate waits
	hh.updateDocument(harold, fmt.Sprintf(stubOnly, 13707692))
	res = hh.figure()
	wantNone(t, res, "W01", "W02", "W03", "W04", "W05", "W06", "W07", "W08")
	if findingByID(res, id) != nil || len(findingsOf(res, "D01")) != 1 || lineAmount(res, "f1040:1a") <= 62880 {
		t.Errorf("after the fix: %+v, line 1a %d", findingsOf(res, "D01"), lineAmount(res, "f1040:1a"))
	}
}

// lineAmount is a line's amount in a result ("f1040:1a"; 0 when empty).
func lineAmount(res *engine.YearResult, ref string) int64 {
	for _, f := range res.Forms {
		for _, l := range f.Lines {
			if l.Ref == ref {
				return l.Value
			}
		}
	}
	return 0
}

func TestD02Expected(t *testing.T) {
	hh := newFerrante(t)
	id := hh.addDocument("1099int", "1099-INT Coastal Credit Union", "joint", `{"status":"expected","issuerName":"Coastal Credit Union","issuerTin":"93-7777777"}`)
	res := hh.figure()
	f := wantFinding(t, res, "D02:doc:"+itoa(id), Waiting, "Waiting for the 1099-INT from Coastal Credit Union.", "Usually by the end of January.")
	if len(f.Buttons) != 2 || f.Buttons[0].Label != "Enter it" || f.Buttons[1].ID != ButtonNotComing || f.Buttons[1].Label != "Not coming this year" ||
		f.Buttons[1].Target.DocumentID != id {
		t.Errorf("D02 buttons %+v", f.Buttons)
	}

	// with last year's return in the file, last year's amount is offered
	ctx := context.Background()
	if _, err := hh.h.AddYear(ctx, 2025, "return"); err != nil {
		t.Fatal(err)
	}
	if _, err := hh.h.AddDocument(ctx, 2025, "1099int", "1099-INT Coastal Credit Union", "joint", json.RawMessage(coastalINT)); err != nil {
		t.Fatal(err)
	}
	f = findingByID(hh.figure(), "D02:doc:"+itoa(id))
	if f == nil || len(f.Buttons) != 3 || f.Buttons[1].ID != ButtonUseLastYear || f.Buttons[1].Label != "Use last year's $118" {
		t.Fatalf("D02 with last year: %+v", f)
	}
	// not coming this year: nothing waits
	hh.updateDocument(id, `{"status":"notComing","issuerName":"Coastal Credit Union","issuerTin":"93-7777777"}`)
	wantNone(t, hh.figure(), "D02")
}

func TestD04LookAlike(t *testing.T) {
	hh := newFerrante(t)
	again := hh.addDocument("w2", "W-2 Lakeview School District (2)", "spouse", ferranteDocs[1].data)
	res := hh.figure()
	f := wantFinding(t, res, "D04:doc:"+itoa(again), Check, "This looks like the W-2 you already entered: same employer, same amounts.", "Keep both?")
	if len(f.Buttons) != 2 || f.Buttons[0].ID != ButtonKeepBoth || f.Buttons[0].Decide != Checked || f.Buttons[0].Note == "" ||
		f.Buttons[1].ID != ButtonDeleteDocument || f.Buttons[1].Target.DocumentID != again || f.Target.DocumentID != again {
		t.Errorf("D04 %+v", f)
	}
	if len(findingsOf(res, "D04")) != 1 {
		t.Errorf("only the later copy carries D04: %+v", findingsOf(res, "D04"))
	}
	// different amounts: two forms from one employer are normal
	hh.updateDocument(again, strings.Replace(ferranteDocs[1].data, `"box1":6288000`, `"box1":120000`, 1))
	wantNone(t, hh.figure(), "D04")

	// only the Social Security Administration sends an SSA-1099: no payer words
	const ssa = `{"status":"paper","box3":2400000,"box4":0,"box5":2400000,"box6":0}`
	hh.addDocument("ssa1099", "SSA-1099 Maria", "spouse", ssa)
	second := hh.addDocument("ssa1099", "SSA-1099 Maria (2)", "spouse", ssa)
	wantFinding(t, hh.figure(), "D04:doc:"+itoa(second), Check, "This looks like the SSA-1099 you already entered: same amounts.", "Keep both?")
}

func TestD05Corrected(t *testing.T) {
	hh := newFerrante(t)
	first := hh.addDocument("1099int", "1099-INT Coastal Credit Union", "joint", coastalINT)
	corrected := hh.addDocument("1099int", "1099-INT Coastal Credit Union corrected", "joint",
		`{"status":"paper","issuerName":"Coastal Credit Union","issuerTin":"93-7777777","corrected":true,"box1":12900}`)
	res := hh.figure()
	f := wantFinding(t, res, "D05:doc:"+itoa(corrected), Check, "This 1099-INT says CORRECTED.", "Replace the earlier one from Coastal Credit Union?")
	if f.Buttons[0].ID != ButtonReplace || f.Buttons[0].Target.DocumentID != first || f.Buttons[1].ID != ButtonKeepBoth || f.Target.DocumentID != corrected {
		t.Errorf("D05 %+v", f)
	}
	wantNone(t, res, "D04")
	// a corrected form alone replaces nothing
	hh2 := newFerrante(t)
	hh2.addDocument("1099int", "1099-INT Coastal Credit Union corrected", "joint",
		`{"status":"paper","issuerName":"Coastal Credit Union","issuerTin":"93-7777777","corrected":true,"box1":12900}`)
	wantNone(t, hh2.figure(), "D05")
}

func TestD13NotCovered(t *testing.T) {
	hh := newFerrante(t)
	misc := hh.addDocument("1099misc", "1099-MISC Pine Street", "joint", `{"status":"paper","issuerName":"Pine Street Properties","box1":1500000}`)
	sale := hh.addDocument("notcovered", "1099-S Acme Title", "joint", `{"status":"paper","form":"1099s","issuerName":"Acme Title"}`)
	hh.putSection(2026, "profile", strings.Replace(ferranteProfile, `"deduction": "auto"`, `"deduction": "auto", "notCovered": ["rental", "foreign", "homeSale"]`, 1))
	res := hh.figure()
	const leftOut = "This return leaves it out, so it isn't complete. You can still plan, but don't file from this copy."
	f := wantFinding(t, res, "D13:doc:"+itoa(misc)+":box1", NotCovered, "Rental income isn't covered in this version.",
		"The 1099-MISC from Pine Street Properties has rent in box 1. "+leftOut)
	if f.Target.Kind != TargetHelp || f.Target.Topic != "notCovered.rental" || !f.Blocks {
		t.Errorf("D13 %+v", f)
	}
	wantFinding(t, res, "D13:doc:"+itoa(sale)+":notCovered", NotCovered, "Form 1099-S (sale of a home or land) isn't covered in this version.",
		"It came from Acme Title. "+leftOut)
	wantFinding(t, res, "D13:situation:foreign", NotCovered, "Foreign income isn't covered in this version.", "You said it applies in 2026. "+leftOut)
	// rental and the home sale are already reported by their documents
	if findingByID(res, "D13:situation:rental") != nil || findingByID(res, "D13:situation:homeSale") != nil {
		t.Errorf("a situation a document reports is said twice")
	}
	if res.Counts.NotCovered != 3 {
		t.Errorf("counts %+v", res.Counts)
	}

	// a medical savings account payout, with its short form spelled out
	msa := hh.addDocument("1099sa", "1099-SA Lakeside", "spouse", `{"status":"paper","issuerName":"Lakeside Bank","box1":120000,"box3":"1","accountType":"archerMsa"}`)
	wantFinding(t, hh.figure(), "D13:doc:"+itoa(msa)+":msa", NotCovered, "Archer and Medicare Advantage medical savings accounts aren't covered in this version.",
		"The 1099-SA from Lakeside Bank reports a payout from one (Form 8853). This return leaves them out, so it isn't complete. You can still plan, but don't file from this copy.")
}

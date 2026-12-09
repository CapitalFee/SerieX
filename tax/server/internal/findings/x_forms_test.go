package findings

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"seriextax/internal/engine"
	"seriextax/internal/forms"
)

// fillReport fills one form with the real forms filler and returns its
// warnings by line key, to check that X01 says what the filler does.
func fillReport(t *testing.T, year int, form string, text map[string]string) map[string]string {
	t.Helper()
	res, err := forms.Fill(context.Background(), year, forms.Instance{Form: form, Text: text}, forms.Options{})
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]string{}
	for _, is := range res.Issues {
		if is.Warning {
			out[is.Key] = is.Code
		}
	}
	return out
}

func TestX01TooLong(t *testing.T) {
	hh := newPark(t, 2026, 2600000)
	wide := strings.Repeat("W", 200)
	long := strings.Repeat("MERIDIAN WORLDWIDE MOMENTUM MEGA WAVE ", 5)
	b := hh.addDocument("1099b", "1099-B Summit", "taxpayer", `{"status":"paper","issuerName":"Summit Brokerage","sales":[
	 {"form8949Box":"B","description":"`+long+`","dateAcquired":"2025-01-10","dateSold":"2026-03-02","proceeds":1000000,"costBasis":900000,"term":"short","basisReported":false},
	 {"form8949Box":"B","description":"`+wide+`","dateAcquired":"2025-01-10","dateSold":"2026-03-02","proceeds":1000000,"costBasis":900000,"term":"short","basisReported":false}]}`)
	res := hh.figure()
	id := "X01:doc:" + itoa(b) + ":sales.1.description"
	f := wantFinding(t, res, id, Check, "A sale's description is too long for its box on Form 8949, so its end is cut off.", "")
	if f.Buttons[0].Label != "Change it" || f.Target.Kind != TargetDocument || f.Target.DocumentID != b || f.Target.Field != "sales.1.description" ||
		f.Buttons[1].ID != ButtonOK || f.Buttons[1].Decide != Checked || f.Buttons[1].Note == "" {
		t.Errorf("X01 %+v target %+v", f, f.Target)
	}
	// the first description wraps into the box's lines at a small size: it fits
	if n := len(findingsOf(res, "X01")); n != 1 {
		t.Errorf("%d X01 findings: %s", n, codesOf(res))
	}
	wellFormed(t, res)
	// the forms filler says the same of the two rows
	rep := fillReport(t, 2026, "f8949", map[string]string{"p1.row1.a": long, "p1.row2.a": wide})
	if rep["p1.row2.a"] != forms.IssueTooLong || rep["p1.row1.a"] != "" {
		t.Errorf("filler report %v", rep)
	}
	// "OK" keeps it checked by id
	if _, err := SaveDecision(context.Background(), hh.h, 2026, res, id, Checked, f.Buttons[1].Note, fixedNow()); err != nil {
		t.Fatal(err)
	}
	if f := findingByID(hh.figure(), id); f == nil || f.Decision == nil || f.Blocks {
		t.Errorf("decided X01 %+v", f)
	}
}

func TestX01Characters(t *testing.T) {
	hh := newPark(t, 2026, 2600000)
	hh.putSection(0, "people", strings.Replace(parkPeople, `"lastName":"Park"`, `"lastName":"Nguyễn"`, 1))
	hh.putSection(2026, "profile", strings.Replace(parkProfile, `"city":"Salem"`, `"city":"Łódź Heights"`, 1))
	i1 := hh.addDocument("1099int", "1099-INT Bank", "taxpayer", `{"status":"paper","issuerName":"北京 Savings Bank","box1":200000}`)
	i2 := hh.addDocument("1099int", "1099-INT Dang", "taxpayer", `{"status":"paper","issuerName":"ĐẶNG Credit Union","box1":10000}`)
	res := hh.figure()
	f := wantFinding(t, res, "X01:people:taxpayer:lastName", Check, "An accent in 'Nguyễn' was dropped; IRS forms take plain letters.", "")
	if f.Target.Kind != TargetPeople || f.Target.Person != "taxpayer" || f.Target.Field != "lastName" || f.Buttons[1].ID != ButtonOK {
		t.Errorf("X01 name %+v", f)
	}
	f = wantFinding(t, res, "X01:address:city", Check, "An accent in 'Łódź Heights' was dropped; IRS forms take plain letters.", "")
	if f.Target.Kind != TargetTopic || f.Target.Field != "profile.address.city" {
		t.Errorf("X01 address %+v", f.Target)
	}
	// Schedule B prints the payers' names
	f = wantFinding(t, res, "X01:doc:"+itoa(i1)+":issuerName:chars", Check, "Some characters in '北京 Savings Bank' can't be printed on IRS forms and show as '?'.", "")
	if f.Target.DocumentID != i1 || f.Target.Field != "issuerName" {
		t.Errorf("X01 payer %+v", f.Target)
	}
	wantFinding(t, res, "X01:doc:"+itoa(i2)+":issuerName:chars", Check, "An accent in 'ĐẶNG Credit Union' was dropped; IRS forms take plain letters.", "")
	wellFormed(t, res)
	// the filler replaces the same characters
	rep := fillReport(t, 2026, "f1040sb", map[string]string{"1.row1.payer": "北京 Savings Bank", "1.row2.payer": "Société Générale"})
	if rep["1.row1.payer"] != forms.IssueCharsReplaced || rep["1.row2.payer"] != "" {
		t.Errorf("filler report %v", rep)
	}
	// plain letters, and letters of Windows-1252 such as é, print as typed
	wantNone(t, newPark(t, 2026, 2600000).figure(), "X01")
}

func TestX02Drafts(t *testing.T) {
	res := newFerrante(t).figure()
	f := wantFinding(t, res, "X02:drafts", Note, "Final 2026 IRS forms aren't out yet.", "Drafts can be saved now.")
	if len(f.Buttons) != 0 || f.Blocks {
		t.Errorf("X02 %+v", f)
	}
	// the 2025 forms are final
	wantNone(t, newPark(t, 2025, 2600000).figure(), "X02")
	// a plan's what-if and a planning-only year print no return to file
	hh := newFerrante(t)
	if p := hh.figurePlan(plan1("401k", "s01", `{"person":"taxpayer","amount":1000}`)); len(findingsOf(p, "X02")) != 0 {
		t.Errorf("X02 in a plan")
	}
	hp := newHousehold(t, 2027, "planning")
	hp.putSection(0, "people", parkPeople)
	wantNone(t, hp.figure(), "X02", "X01", "X03")
}

func TestX03Statements(t *testing.T) {
	// five children: Form 1040 has room for four
	var deps, years []string
	for i, name := range []string{"Ava", "Ben", "Cal", "Dee", "Eli"} {
		id := strings.ToLower(name)
		deps = append(deps, fmt.Sprintf(`{"id":%q,"firstName":%q,"lastName":"Ruiz","birthDate":"201%d-01-01","idKind":"ssn","relationship":"son","citizenship":"usCitizen"}`, id, name, i+2))
		years = append(years, fmt.Sprintf(`{"person":%q,"monthsLivedWithYou":12,"livedInUs":true}`, id))
	}
	people := strings.Replace(singleParentPeople, `"dependents": [{"id":"mia"`, `"dependents": [`+strings.Join(deps, ",")+`,{"id":"mia"`, 1)
	profile := strings.Replace(singleParentProfile, `"dependents": [{"person":"mia"`, `"dependents": [`+strings.Join(years, ",")+`,{"person":"mia"`, 1)
	hh := newSingleParent(t, people, profile)
	// 15 banks: Schedule B line 1 has room for 14
	for i := 1; i <= 15; i++ {
		hh.addDocument("1099int", fmt.Sprintf("1099-INT %d", i), "taxpayer", fmt.Sprintf(`{"status":"paper","issuerName":"Bank number %d","box1":20000}`, i))
	}
	res := hh.figure()
	wantFinding(t, res, "X03:dependents", Note, "A statement listing the other dependents is added after the forms.", "")
	wantFinding(t, res, "X03:payers.1", Note, "A statement listing the other payers is added after the forms.", "")
	if len(findingsOf(res, "X03")) != 2 {
		t.Errorf("X03 %s", codesOf(res))
	}
	wellFormed(t, res)
	// four providers of child care: Form 2441 has room for three
	var provs []string
	for i := 1; i <= 4; i++ {
		provs = append(provs, fmt.Sprintf(`{"id":"p%d","name":"Care %d","address":"%d Oak St, Portland, OR","ein":"93-000000%d","taxExempt":false,"amountPaid":100000}`, i, i, i, i))
	}
	ha := newSingleParent(t, singleParentPeople, singleParentProfile)
	ha.putSection(2026, "childcare", `{"providers":[`+strings.Join(provs, ",")+`],"persons":[{"person":"mia","disabledOver12":false,"amount":400000}]}`)
	r := ha.figure()
	wantFinding(t, r, "X03:careProviders", Note, "A statement listing the other care providers is added after the forms.", "")
	wantNone(t, newFerrante(t).figure(), "X03")
	_ = json.Valid
}

// X04 reads Line.TypedOver, which the engine fills once the model keeps
// typed-over amounts and the calculator uses them (CONTRACT-2 section 10.4).
// Until then no real return has one, so this test types over line 16 in a
// copy of a real run's result and lists that run's findings.
func TestX04TypedOver(t *testing.T) {
	hh := newPark(t, 2026, 2600000)
	run, err := hh.eng.Prepare(context.Background(), hh.h, 2026, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(findingsOf(run.Result, "X04")) != 0 {
		t.Fatalf("X04 without a typed-over line")
	}
	typed := *run
	res := *run.Result
	res.Forms = append(res.Forms[:0:0], run.Result.Forms...)
	f1040 := res.Forms[0]
	f1040.Lines = append(f1040.Lines[:0:0], f1040.Lines...)
	figured := int64(0)
	for i := range f1040.Lines {
		if f1040.Lines[i].Key == "16" {
			figured = f1040.Lines[i].Value
			f1040.Lines[i].TypedOver = &engine.TypedOver{Figured: figured, Reason: "client's worksheet", At: "2027-03-01T10:00:00Z"}
			f1040.Lines[i].Value = figured - 132
		}
	}
	if figured == 0 {
		t.Fatal("no line 16")
	}
	res.Forms[0] = f1040
	typed.Result = &res
	fs, err := List(&typed)
	if err != nil {
		t.Fatal(err)
	}
	var f *engine.Finding
	for i := range fs {
		if fs[i].ID == "X04:f1040:16" {
			f = &fs[i]
		}
	}
	want := fmt.Sprintf("Calculated: %s. Typed: %s. Reason: client's worksheet.", Money(figured), Money(figured-132))
	if f == nil || f.Kind != Check || f.Title != "Line 16 was typed over." || f.Why != want || !f.Blocks ||
		f.Buttons[0].ID != ButtonUseCalculated || f.Buttons[0].Label != "Use calculated amount" || f.Target.Line != "f1040:16" ||
		button(f, ButtonMarkChecked) == nil || f.Next != "check the amount typed over on line 16" {
		t.Errorf("X04 %+v", f)
	}

	// a line of another form keeps the form's name as it is written
	hf := newFerrante(t)
	fr, err := hf.eng.Prepare(context.Background(), hf.h, 2026, nil)
	if err != nil {
		t.Fatal(err)
	}
	typed = *fr
	res = *fr.Result
	res.Forms = append(res.Forms[:0:0], fr.Result.Forms...)
	var s1 *engine.Line
	for i := range res.Forms {
		if res.Forms[i].ID != "f1040s1" || len(res.Forms[i].Lines) == 0 {
			continue
		}
		res.Forms[i].Lines = append(res.Forms[i].Lines[:0:0], res.Forms[i].Lines...)
		s1 = &res.Forms[i].Lines[0]
		s1.TypedOver = &engine.TypedOver{Figured: s1.Value, Reason: "From the account statement", At: "2027-03-01T10:00:00Z"}
		s1.Value -= 100
	}
	if s1 == nil {
		t.Fatal("no Schedule 1 on the Ferrantes' return")
	}
	typed.Result = &res
	if fs, err = List(&typed); err != nil {
		t.Fatal(err)
	}
	var g *engine.Finding
	for i := range fs {
		if fs[i].ID == ID("X04", s1.Ref) {
			g = &fs[i]
		}
	}
	if g == nil || g.Title != "Schedule 1 line "+s1.Number+" was typed over." || g.Next != "check the amount typed over on Schedule 1 line "+s1.Number ||
		g.Why != fmt.Sprintf("Calculated: %s. Typed: %s. Reason: From the account statement.", Money(s1.Value+100), Money(s1.Value)) {
		t.Errorf("X04 on Schedule 1 %+v", g)
	}
}

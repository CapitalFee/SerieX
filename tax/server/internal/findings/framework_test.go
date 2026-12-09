package findings

import (
	"context"
	"strings"
	"testing"

	"seriextax/internal/calc"
	"seriextax/internal/engine"
)

// Tests of the framework with groups of their own, run through list on a
// real run (the registered groups are left aside).

// unsettled is a single parent's 2026 return with no filing status chosen
// (the workpaper's issue W01) and a 1099-NEC nobody has said is business pay
// (its open question W03).
func unsettled(t *testing.T) (*engine.Run, string, string) {
	t.Helper()
	hh := newSingleParent(t, singleParentPeople, strings.Replace(singleParentProfile, `"married": false, "filingStatus": "single",`, ``, 1))
	nec := hh.addDocument("1099nec", "1099-NEC Acme Design", "taxpayer", `{"status":"paper","issuerName":"Acme Design","box1":250000}`)
	run, err := hh.eng.Prepare(context.Background(), hh.h, 2026, nil)
	if err != nil {
		t.Fatal(err)
	}
	return run, "W01:people:filingStatus", "W03:doc:" + itoa(nec) + ":reportAs"
}

// kinds runs groups on a run and returns the findings' kinds by id.
func kinds(t *testing.T, run *engine.Run, groups ...Group) map[string]string {
	t.Helper()
	fs, err := list(run, groups)
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]string{}
	for _, f := range fs {
		out[f.ID] = f.Kind
	}
	return out
}

// An issue or a question of a group's own code that the group never reads
// still becomes a finding; once read, it is the group's to say or leave out.
func TestFallbackSaysWhatNoGroupAnswersFor(t *testing.T) {
	run, w01, w03 := unsettled(t)
	codes := []string{"W01", "W03"}
	none := func(*Context) {}

	got := kinds(t, run)
	if got[w01] != Fix || got[w03] != Check {
		t.Fatalf("no group: %v", got)
	}
	// Home's next step: the question names its document; a statement has none
	fs, _ := list(run, nil)
	for _, f := range fs {
		want := map[string]string{w03: "answer a question about the 1099-NEC from Acme Design"}[f.ID]
		if f.Next != want {
			t.Errorf("%s next %q, want %q", f.ID, f.Next, want)
		}
	}
	// the group makes both codes but reads neither: the fallback says them
	got = kinds(t, run, Group{ID: "T", Codes: codes, Find: none})
	if got[w01] != Fix || got[w03] != Check {
		t.Errorf("a group that never reads its codes: %v", got)
	}
	// read by their own group, left out on purpose
	got = kinds(t, run, Group{ID: "T", Codes: codes, Find: func(c *Context) {
		if len(c.Issues("W01")) != 1 || len(c.Questions("W03")) != 1 {
			t.Errorf("issues %v questions %v", c.Issues("W01"), c.Questions("W03"))
		}
	}})
	if _, ok := got[w01]; ok {
		t.Errorf("W01 was read by its group: %v", got)
	}
	if _, ok := got[w03]; ok {
		t.Errorf("W03 was read by its group: %v", got)
	}
	// reading another group's code doesn't take it over
	got = kinds(t, run, Group{ID: "T", Codes: codes, Find: none}, Group{ID: "U", Find: func(c *Context) {
		c.Issues("W01")
		c.Questions("W03")
	}})
	if got[w01] != Fix || got[w03] != Check {
		t.Errorf("read by a group that doesn't make them: %v", got)
	}
	// Skip leaves them out without reading them
	got = kinds(t, run, Group{ID: "T", Codes: codes, Find: func(c *Context) { c.Skip(codes...) }})
	if len(got) != 0 {
		t.Errorf("skipped: %v", got)
	}
	// a Late group runs after the fallback: its codes are left to it
	got = kinds(t, run, Group{ID: "T", Late: true, Codes: codes, Find: none})
	if len(got) != 0 {
		t.Errorf("a late group's codes: %v", got)
	}
}

// A Stake whose Change, Measure or Words panics leaves its group out, as a
// panic in Find does: the other groups' findings and amounts stay, and the
// fallback says the issues the group had read.
func TestStakePanicLeavesItsGroupOut(t *testing.T) {
	run, w01, _ := unsettled(t)
	failHard = false
	defer func() { failHard = true }()
	kept := Group{ID: "K", Codes: []string{"K01"}, Find: func(c *Context) {
		c.Add(engine.Finding{ID: ID("K01", "kept"), Code: "K01", Kind: Note, Title: "Kept."},
			Stake{Change: func(in *calc.Input) { in.W2s[0].Wages.Cents += 100000 },
				Words: func(f *engine.Finding, amount int64, _, _ *calc.Result) { f.Why = "Moves by " + Money(amount) + "." }})
	}}
	for _, where := range []string{"change", "measure", "words"} {
		faulty := Group{ID: "F", Codes: []string{"W01", "F01"}, Find: func(c *Context) {
			c.Issues("W01") // read: the group answers for it, until it is left out
			s := Stake{Change: func(in *calc.Input) {}}
			switch where {
			case "change":
				s.Change = func(in *calc.Input) { panic("a faulty change") }
			case "measure":
				s.Measure = func(_, _ *calc.Result) int64 { panic("a faulty measure") }
			case "words":
				s.Words = func(*engine.Finding, int64, *calc.Result, *calc.Result) { panic("a faulty sentence") }
			}
			c.Add(engine.Finding{ID: ID("F01", "x"), Code: "F01", Kind: Note, Title: "Never seen."}, s)
		}}
		fs, err := list(run, []Group{faulty, kept})
		if err != nil {
			t.Fatal(err)
		}
		var k *engine.Finding
		ids := map[string]bool{}
		for i := range fs {
			ids[fs[i].ID] = true
			if fs[i].ID == "K01:kept" {
				k = &fs[i]
			}
		}
		if ids["F01:x"] || !ids[w01] || k == nil || k.AtStake <= 0 || k.Why != "Moves by "+Money(k.AtStake)+"." {
			t.Errorf("a panic in %s: %+v", where, fs)
		}
	}
}

// A second run that can't be figured keeps the finding (even with Only),
// without an amount, and Words hears of it (alt nil).
func TestStakeWithoutASecondRun(t *testing.T) {
	run, _, _ := unsettled(t)
	heard := false
	fs, err := list(run, []Group{{ID: "S", Codes: []string{"S01"}, Find: func(c *Context) {
		c.Add(engine.Finding{ID: ID("S01", "x"), Code: "S01", Kind: Check, Title: "Kept without an amount."},
			Stake{Only: true, Change: func(in *calc.Input) { in.FilingStatus = "none of them" },
				Words: func(f *engine.Finding, amount int64, _, alt *calc.Result) {
					heard = alt == nil && amount == 0
					f.Why = "No amount."
				}})
	}}})
	if err != nil {
		t.Fatal(err)
	}
	var s *engine.Finding
	for i := range fs {
		if fs[i].ID == "S01:x" {
			s = &fs[i]
		}
	}
	if s == nil || s.AtStake != 0 || s.Why != "No amount." || !heard {
		t.Errorf("findings %+v, words heard alt nil: %v", fs, heard)
	}
}

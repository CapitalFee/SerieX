package withholding

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
)

// The tables load from the embedded files without the testing package in
// production code: a broken file would make this test fail.
func TestTablesLoad(t *testing.T) {
	ensureLoaded()
	if loadErr != nil {
		t.Fatalf("tables: %v", loadErr)
	}
	if got := Years(); !reflect.DeepEqual(got, []int{2025, 2026, 2027}) {
		t.Errorf("years %v", got)
	}
}

// A Projection that Project did not make (a zero value, a nil pointer, or one
// decoded from JSON) answers Change and CanCarry with an error, never a panic.
func TestChangeNeedsAProjectedStub(t *testing.T) {
	req := ChangeRequest{Changes: []Change{{KindRetirement, 100_00}}}
	var decoded Projection
	b, _ := json.Marshal(mustProject(t, harold()))
	if err := json.Unmarshal(b, &decoded); err != nil {
		t.Fatal(err)
	}
	for name, p := range map[string]*Projection{"zero": {}, "nil": nil, "decoded": &decoded} {
		if _, err := p.Change(req); fieldOf(err) != "payDate" || !strings.Contains(err.Error(), "Project the pay stub first") {
			t.Errorf("%s: Change error %v", name, err)
		}
		if _, err := p.CanCarry(KindRetirement, DefaultFloor, nil); fieldOf(err) != "payDate" {
			t.Errorf("%s: CanCarry error %v", name, err)
		}
	}
}

// Roth money and extra withholding come out of take-home pay cent for cent:
// more than a paycheck's take-home pay is refused, as more before-tax money
// than the pay is.
func TestRothNoMoreThanTakeHome(t *testing.T) {
	p := mustProject(t, harold()) // take-home $4,004.00 a paycheck
	if r := mustChange(t, p, ChangeRequest{Changes: []Change{{KindRoth, 4004_00}}}); r.LowestTakeHome != 0 {
		t.Errorf("all the take-home pay as Roth money leaves %d", r.LowestTakeHome)
	}
	for name, ch := range map[string][]Change{
		"Roth":                  {{KindRoth, 4004_01}},
		"extra withholding":     {{KindExtraWithholding, 4100_00}},
		"Roth and withholding":  {{KindRoth, 3000_00}, {KindExtraWithholding, 1100_00}},
		"Roth after before-tax": {{KindRetirement, 3625_00}, {KindRoth, 1200_00}}, // 1,166.08 left after the 401(k) money
	} {
		_, err := p.Change(ChangeRequest{Changes: ch})
		if fieldOf(err) != "changes" || !strings.Contains(err.Error(), "take-home pay") {
			t.Errorf("%s: error %v", name, err)
		}
	}
	if _, err := p.Change(ChangeRequest{Changes: []Change{{KindRetirement, 3625_00}, {KindRoth, 1166_08}}}); err != nil {
		t.Errorf("Roth money up to the take-home pay left: %v", err)
	}
	// Without the stub's take-home pay, the pay left after before-tax money
	// and taxes is the bound: 6,230.77 - 384.62 - 934.62 - 386.31 - 90.35 = 4,434.87.
	in := harold()
	in.TakeHome = 0
	q := mustProject(t, in)
	if _, err := q.Change(ChangeRequest{Changes: []Change{{KindRoth, 4434_87}}}); err != nil {
		t.Errorf("Roth money up to the pay left: %v", err)
	}
	if _, err := q.Change(ChangeRequest{Changes: []Change{{KindRoth, 4434_88}}}); fieldOf(err) != "changes" {
		t.Errorf("Roth money over the pay left: %v", err)
	}
}

// The state tax note points the right way: before-tax money usually lowers
// state tax withheld too, so take-home pay moves a little less than shown.
func TestStateTaxNoteDirection(t *testing.T) {
	p := mustProject(t, harold())
	before := mustChange(t, p, ChangeRequest{Changes: []Change{{KindRetirement, 3625_00}}})
	if !strings.Contains(before.Notes[0], "moves a little less than shown") || strings.Contains(before.Notes[0], "more than shown") {
		t.Errorf("before-tax note: %q", before.Notes[0])
	}
	roth := mustChange(t, p, ChangeRequest{Changes: []Change{{KindRoth, 100_00}, {KindExtraWithholding, 50_00}}})
	if roth.Notes[0] != "State and local income tax are not counted; Roth money and extra federal withholding don't change them." {
		t.Errorf("Roth note: %q", roth.Notes[0])
	}
}

// A job that started during the year counts its paychecks from its first pay
// date. Harold's stub of Oct 23, 2026 from a job that started paying Jun 5:
// Fridays every 2 weeks from Jun 5 to Oct 23 are 11 paychecks (Jul 3 is a
// business day: Independence Day falls on a Saturday and isn't moved), so the
// average gross pay is 137,076.92 / 11 = 12,461.54, not 6,230.77.
func TestJobStartedDuringTheYear(t *testing.T) {
	in := harold()
	in.JobStarted = "2026-06-05"
	p := mustProject(t, in)
	if p.PaychecksSoFar != 11 || p.PaychecksLeft != 4 || p.FirstPayDate != "2026-06-05" || p.Average.Gross != 12461_54 {
		t.Fatalf("so far %d, left %d, first %s, average %d", p.PaychecksSoFar, p.PaychecksLeft, p.FirstPayDate, p.Average.Gross)
	}
	if got := stepText(p.Steps, "count"); !strings.Contains(got, "the job's first paycheck of 2026 was on Jun 5, so this stub is paycheck 11 of the year") ||
		strings.Contains(got, "If the job started later") {
		t.Errorf("count step %q", got)
	}
	// A job that ran all year says how it counted and what to do if it started later.
	full := mustProject(t, harold())
	if got := stepText(full.Steps, "count"); !strings.HasSuffix(got, "If the job started later in 2026, type the paychecks so far and left from the pay stub, or the average paycheck comes out too small.") {
		t.Errorf("full-year count step %q", got)
	}
	// Monthly pay from a job that started in March.
	m := Input{PayStub: PayStub{PayDate: "2026-10-30", Frequency: Monthly, YTDGross: 80000_00, YTDFederalTax: 9000_00, JobStarted: "2026-03-31"}, FilingStatus: "single"}
	mp := mustProject(t, m)
	if mp.PaychecksSoFar != 8 || mp.PaychecksLeft != 2 || !strings.Contains(stepText(mp.Steps, "count"), "The job's first paycheck of 2026 was on Mar 31, so the paydays before it don't count.") {
		t.Errorf("monthly from March: so far %d, left %d, %q", mp.PaychecksSoFar, mp.PaychecksLeft, stepText(mp.Steps, "count"))
	}
	for name, bad := range map[string]string{"not a date": "June 5", "last year": "2025-12-12", "after the stub": "2026-11-06"} {
		in := harold()
		in.JobStarted = bad
		if _, err := Project(in); fieldOf(err) != "jobStarted" {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// Twice-a-month pay on other days than the 15th and the last day. On the 1st
// and the 15th, the stub of Oct 15, 2026 is paycheck 20 (two a month from
// January to October); Nov 1 is a Sunday (paid Friday, Oct 30) and Nov 15 a
// Sunday (paid Friday, Nov 13), then Dec 1 and Dec 15: 4 left.
func TestSemimonthlyPayDays(t *testing.T) {
	in := Input{PayStub: PayStub{PayDate: "2026-10-15", Frequency: Semimonthly, YTDGross: 100000_00, YTDFederalTax: 12000_00, PayDays: []int{1, 15}}, FilingStatus: "single"}
	p := mustProject(t, in)
	want := []string{"2026-10-30", "2026-11-13", "2026-12-01", "2026-12-15"}
	if p.PaychecksSoFar != 20 || !reflect.DeepEqual(p.PayDatesLeft, want) {
		t.Fatalf("so far %d, left %v", p.PaychecksSoFar, p.PayDatesLeft)
	}
	if got := stepText(p.Steps, "count"); !strings.HasPrefix(got, "Pay twice a month is counted on the 1st and the 15th of each month, so the pay stub dated Oct 15, 2026 is paycheck 20 of the year.") {
		t.Errorf("count step %q", got)
	}
	// Unknown pay days: the 15th and the last day, and the step says it is assumed.
	in.PayDays = nil
	q := mustProject(t, in)
	if got := stepText(q.Steps, "count"); !strings.Contains(got, "because the pay days aren't known") || q.PaychecksSoFar != 19 {
		t.Errorf("unknown pay days: so far %d, %q", q.PaychecksSoFar, got)
	}
	for name, bad := range map[string][]int{"one day": {15}, "backwards": {15, 1}, "too close": {10, 12}, "day 32": {15, 32}} {
		in.PayDays = bad
		if _, err := Project(in); fieldOf(err) != "payDays" {
			t.Errorf("%s: %v", name, err)
		}
	}
	weekly := harold()
	weekly.PayDays = []int{1, 15}
	if _, err := Project(weekly); fieldOf(err) != "payDays" {
		t.Errorf("pay days on pay every 2 weeks: %v", err)
	}
	if got := semimonthlyWords([2]int{2, 23}); got != "the 2nd and the 23rd" {
		t.Errorf("words %q", got)
	}
	if got := semimonthlyWords([2]int{11, 31}); got != "the 11th and the last day" {
		t.Errorf("words %q", got)
	}
}

// AsOf sees a projection from a later day: Harold's stub of Oct 23, 2026
// leaves paychecks on Nov 6, Nov 20, Dec 4 and Dec 18. On Nov 6 the first of
// them is paid, as projected: a change reaches only the 3 after it, and the
// W-2 still counts all of them.
func TestAsOf(t *testing.T) {
	p := mustProject(t, harold())
	if q, err := p.AsOf("2026-11-01"); err != nil || q != p {
		t.Errorf("before the next paycheck the projection is the same: %v", err)
	}
	q, err := p.AsOf("2026-11-06")
	if err != nil {
		t.Fatal(err)
	}
	if q.PaidSince != 1 || q.PaychecksLeft != 3 || !reflect.DeepEqual(q.PayDatesLeft, []string{"2026-11-20", "2026-12-04", "2026-12-18"}) ||
		!reflect.DeepEqual(q.W2, p.W2) || !reflect.DeepEqual(q.Paychecks, p.Paychecks[1:]) {
		t.Fatalf("as of Nov 6: paid %d, left %d %v", q.PaidSince, q.PaychecksLeft, q.PayDatesLeft)
	}
	if p.PaychecksLeft != 4 || len(p.PayDatesLeft) != 4 || p.PaidSince != 0 {
		t.Fatal("AsOf changed the projection it was called on")
	}
	none := mustChange(t, q, ChangeRequest{})
	if none.RestOfYear != (Delta{}) || !reflect.DeepEqual(none.W2After, p.W2) {
		t.Errorf("no change: %+v", none.RestOfYear)
	}
	all := mustChange(t, p, ChangeRequest{Changes: []Change{{KindRetirement, 3625_00}}})
	r := mustChange(t, q, ChangeRequest{Changes: []Change{{KindRetirement, 3625_00}}})
	if r.PaychecksLeft != 3 || r.RestOfYear.BeforeTax != 3*3625_00 || r.TakeHomeAfter != 1166_08 || r.PerPaycheck != all.PerPaycheck ||
		r.RestOfYear.FederalTax != 3*all.PerPaycheck.FederalTax || r.W2After.Code("D") != p.W2.Code("D")+3*3625_00 ||
		r.W2After.Box2 != p.W2.Box2+3*all.PerPaycheck.FederalTax {
		t.Errorf("3 paychecks changed: %+v, W-2 code D %d", r.RestOfYear, r.W2After.Code("D"))
	}
	if !strings.Contains(stepText(r.Steps, "change"), "each of the 3 paychecks left") {
		t.Errorf("steps %+v", r.Steps)
	}
	// seen again from Dec 4: the paychecks paid add up
	if q2, err := q.AsOf("2026-12-04"); err != nil || q2.PaidSince != 3 || q2.PaychecksLeft != 1 || !reflect.DeepEqual(q2.W2, p.W2) {
		t.Errorf("as of Dec 4: %+v %v", q2, err)
	}
	// after the last paycheck nothing is left to change
	late, err := p.AsOf("2026-12-18")
	if err != nil {
		t.Fatal(err)
	}
	if late.PaychecksLeft != 0 || len(late.PayDatesLeft) != 0 || !reflect.DeepEqual(late.W2, p.W2) {
		t.Errorf("after the last paycheck: %d left", late.PaychecksLeft)
	}
	if c, err := late.CanCarry(KindRetirement, DefaultFloor, nil); err != nil || c.LimitedBy != "noPaychecks" || c.PerPaycheck != 0 {
		t.Errorf("carry after the last paycheck: %+v %v", c, err)
	}
	if r := mustChange(t, late, ChangeRequest{Changes: []Change{{KindRetirement, 100_00}}}); r.RestOfYear != (Delta{}) || stepText(r.Steps, "none") == "" {
		t.Errorf("change after the last paycheck: %+v", r.RestOfYear)
	}
	// typed counts have no dates: the projection comes back as it is
	typed := harold()
	typed.PaychecksSoFar, typed.PaychecksLeft = 22, 4
	tp := mustProject(t, typed)
	if q, err := tp.AsOf("2026-12-20"); err != nil || q != tp {
		t.Errorf("typed counts: %v", err)
	}
	if _, err := p.AsOf("Dec 4"); fieldOf(err) != "day" {
		t.Errorf("a bad day: %v", err)
	}
	var zero *Projection
	if _, err := zero.AsOf("2026-11-06"); fieldOf(err) != "payDate" {
		t.Errorf("no projection: %v", err)
	}
}

// Near the Social Security wage base ($184,500 in 2026) the paychecks left
// differ; seen from a later day they are the same paychecks, so the
// paychecks paid move the year's Social Security wages forward.
func TestAsOfNearTheWageBase(t *testing.T) {
	in := Input{PayStub: PayStub{PayDate: "2026-10-23", Frequency: Biweekly, YTDGross: 180000_00, YTDFederalTax: 30000_00, TakeHome: 5000_00}, FilingStatus: "single"}
	p := mustProject(t, in)
	if p.Paychecks[0].SocialSecurityTax == p.Paychecks[1].SocialSecurityTax {
		t.Fatalf("the stub should cross the wage base in its next paycheck: %+v", p.Paychecks[:2])
	}
	q, err := p.AsOf("2026-11-06")
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(q.Paychecks, p.Paychecks[1:]) || !reflect.DeepEqual(q.W2, p.W2) {
		t.Fatalf("as of Nov 6: %+v", q.Paychecks)
	}
	if r := mustChange(t, q, ChangeRequest{}); r.RestOfYear != (Delta{}) || !reflect.DeepEqual(r.W2After, p.W2) {
		t.Errorf("no change: %+v", r.RestOfYear)
	}
	// $500 of health savings account money from the paychecks of Nov 20,
	// Dec 4 and Dec 18 only (paycheck $8,181.82; the Nov 6 one was paid as
	// projected, leaving $188,181.82 of Medicare wages): Medicare tax falls
	// 1.45% of $500 = $7.25 on each, and the 0.9% extra Medicare tax above
	// $200,000 falls from $40.91 to $31.91 on Dec 4 (over by $3,545.46
	// instead of $4,545.46) and from $73.64 to $69.14 on Dec 18: $35.25 in
	// all. Social Security wages already passed the base on Nov 6.
	r := mustChange(t, q, ChangeRequest{Changes: []Change{{KindHSA, 500_00}}})
	if r.RestOfYear.MedicareTax != -35_25 || r.RestOfYear.SocialSecurityTax != 0 || r.RestOfYear.BeforeTax != 1500_00 ||
		r.W2After.Box5 != p.W2.Box5-1500_00 || r.W2After.Box6 != p.W2.Box6-35_25 || r.W2After.Code("W") != 1500_00 {
		t.Errorf("rest of the year %+v, W-2 boxes 5 and 6 %d %d", r.RestOfYear, r.W2After.Box5, r.W2After.Box6)
	}
}

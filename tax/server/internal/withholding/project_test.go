package withholding

import (
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"
)

// harold is the design's pay stub (final-ux 3.4 and card S01): Harold Ferrante,
// paid every 2 weeks, stub dated Oct 23, 2026, year to date gross $137,076.92,
// federal tax $20,561.54, 401(k) $8,461.54, take-home $4,004.00, joint return.
func harold() Input {
	return Input{
		PayStub: PayStub{
			PayDate: "2026-10-23", Frequency: Biweekly,
			YTDGross: 137076_92, YTDFederalTax: 20561_54, YTDRetirement: 8461_54, TakeHome: 4004_00,
		},
		FilingStatus: "mfj",
	}
}

func mustProject(t *testing.T, in Input) *Projection {
	t.Helper()
	p, err := Project(in)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func mustChange(t *testing.T, p *Projection, req ChangeRequest) *ChangeResult {
	t.Helper()
	r, err := p.Change(req)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func box12(pairs ...any) []Box12 {
	out := []Box12{}
	for i := 0; i < len(pairs); i += 2 {
		out = append(out, Box12{Code: pairs[i].(string), Amount: int64(pairs[i+1].(int))})
	}
	return out
}

// The design's example, worked by hand.
//
// Paychecks: Fridays every 2 weeks back from Oct 23 reach Jan 2, 2026: 22 so
// far; 4 left (Nov 6, Nov 20, Dec 4, Dec 18), as the design says. The next
// Friday, Jan 1, 2027, is New Year's Day: a note says some employers pay it on
// Dec 31, which would make 5.
//
// Average paycheck: gross 137,076.92 / 22 = 6,230.77; 401(k) 8,461.54 / 22 =
// 384.62; federal tax 20,561.54 / 22 = 934.62; taxable pay 5,846.15.
//
// Projected W-2: box 1 = 162,000.00 - 10,000.02 = 151,999.98 (design "≈ 152,000");
// box 2 = 20,561.54 + 4 x 934.62 = 24,300.02 ("≈ 24,300"); boxes 3 and 5 =
// 137,076.92 + 4 x 6,230.77 = 162,000.00; code D = 8,461.54 + 4 x 384.62 =
// 10,000.02 ("≈ 10,000"); box 4 = 6.2% x 137,076.92 = 8,498.77 + 4 x 386.31 =
// 10,044.01 (the design's W-2 shows 10,044.00); box 6 = 1,987.62 + 4 x 90.35 =
// 2,349.02 (2,349.00).
//
// Form W-4 (2026 tables, 26 pay periods, taxable 5,846.15 x 26 = 151,999.90):
//   - married filing jointly, box 2 not checked: 151,999.90 - 12,900 =
//     139,099.90; 11,600 + 22% x 18,999.90 = 15,779.978; / 26 = 606.92, which
//     would need 327.70 of extra withholding a paycheck;
//   - married filing jointly, box 2 checked: 17,966 + 24% x 30,199.90 =
//     25,213.976; / 26 = 969.77, 35.15 more than the stub.
//
// The checked box fits better, so the settings are "married filing jointly,
// two jobs" with Step 3 credits of 35.15 x 26 = 913.90 a year.
//
// $3,625 more 401(k) money a paycheck: taxable pay 2,221.15 x 26 = 57,749.90;
// 1,240 + 12% x 29,249.90 = 4,749.988; / 26 = 182.69 - 35.15 = 147.54.
// Withholding falls 934.62 - 147.54 = 787.08 a paycheck, Social Security and
// Medicare don't change (401(k) money still counts for them), so take-home
// falls 3,625 - 787.08 = 2,837.92, leaving 4,004.00 - 2,837.92 = 1,166.08.
//
// The design says "about $1,177" and "take-home −$11,310": it took each extra
// dollar at Harold's 22% rate on the return (3,625 x 78% = 2,827.50, leaving
// 1,176.50). The payroll method annualizes one paycheck, so the $94,250 a year
// it removes from Harold's paycheck is taxed at 24%, 22% and then 12% of the
// checkbox table (30,199.90 x 24% + 55,300 x 22% + 8,750.10 x 12% = 20,463.99,
// / 26 = 787.08): withholding falls $10.42 a paycheck less than 22% would, and
// take-home is $1,166.08, $10.42 lower. Over the 4 paychecks withholding falls
// $3,148.32 against the design's $3,190, so take-home falls $11,351.68, and the
// refund grows by the $41.68 difference instead of "+$0".
//
// What the paychecks can carry at $1,000: in the 12% stretch take-home is
// 4,356.0782 - 0.88x, which is 1,000 at x = 3,813.725; with cents rounded,
// 3,813.73 still leaves 1,000.00 and 3,813.74 leaves 999.99. 3,813.73 x 4 =
// 15,254.92 is more than the $14,500 of room, so "all the room" fits, as the
// design's card says.
func TestDesignExampleHarold(t *testing.T) {
	p := mustProject(t, harold())
	if p.PaychecksSoFar != 22 || p.PaychecksLeft != 4 || p.FirstPayDate != "2026-01-02" {
		t.Fatalf("paychecks %d so far from %s, %d left", p.PaychecksSoFar, p.FirstPayDate, p.PaychecksLeft)
	}
	if want := []string{"2026-11-06", "2026-11-20", "2026-12-04", "2026-12-18"}; !reflect.DeepEqual(p.PayDatesLeft, want) {
		t.Fatalf("dates %v, want %v", p.PayDatesLeft, want)
	}
	wantAvg := Paycheck{Gross: 6230_77, Retirement: 384_62, FederalWages: 5846_15, SocialSecurityWages: 6230_77,
		FederalTax: 934_62, SocialSecurityTax: 386_31, MedicareTax: 90_35, TakeHome: 4004_00}
	if p.Average != wantAvg {
		t.Fatalf("average paycheck\n %+v\nwant\n %+v", p.Average, wantAvg)
	}
	wantW2 := W2{Box1: 151999_98, Box2: 24300_02, Box3: 162000_00, Box4: 10044_01, Box5: 162000_00, Box6: 2349_02, Box12: box12("D", 10000_02)}
	if !reflect.DeepEqual(p.W2, wantW2) || p.Gross != 162000_00 {
		t.Fatalf("W-2 %+v (gross %d), want %+v", p.W2, p.Gross, wantW2)
	}
	f := p.W4
	if f.Known || f.Settings != (W4{FilingStatus: W4MFJ, Step2: true, Dependents: 913_90}) ||
		f.StubPerPaycheck != 934_62 || f.MethodPerPaycheck != 969_77 || f.Adjustment != -35_15 || f.Worksheet.Withhold != 934_62 {
		t.Fatalf("W-4 fit %+v", f)
	}
	wantTried := []W4Try{{W4MFJ, false, 606_92, 327_70}, {W4MFJ, true, 969_77, -35_15}}
	if !reflect.DeepEqual(f.Tried, wantTried) {
		t.Fatalf("tried %+v", f.Tried)
	}
	for _, c := range p.Paychecks {
		if c.FederalTax != 934_62 || c.TakeHome != 4004_00 || c.SocialSecurityTax != 386_31 || c.MedicareTax != 90_35 {
			t.Errorf("paycheck %s: %+v", c.Date, c)
		}
	}
	if len(p.Notes) != 2 || !strings.Contains(p.Notes[0], "due Jan 1, 2027, New Year's Day") {
		t.Errorf("notes %q", p.Notes)
	}
	steps := map[string]string{}
	for _, s := range p.Steps {
		steps[s.Key] = s.Text
	}
	wantSteps := map[string]string{
		"average": "Each paycheck so far averaged $6,230.77 of gross pay ($137,076.92 ÷ 22), with $384.62 of before-tax 401(k) money and $934.62 of federal income tax. SerieX expects each paycheck left to be the same.",
		"w2":      "Projected W-2 for 2026: box 1 $151,999.98 (gross pay $162,000.00, minus $10,000.02 of before-tax 401(k) money), box 2 $24,300.02, box 3 $162,000.00, box 4 $10,044.01, box 5 $162,000.00, box 6 $2,349.02 and box 12 code D $10,000.02 (before-tax 401(k) money).",
	}
	for k, want := range wantSteps {
		if steps[k] != want {
			t.Errorf("step %s:\n %q\nwant\n %q", k, steps[k], want)
		}
	}
	for _, k := range []string{"payPeriods", "count", "federal", "worksheet", "socialSecurity", "medicare"} {
		if steps[k] == "" {
			t.Errorf("step %s is missing", k)
		}
	}

	r := mustChange(t, p, ChangeRequest{Changes: []Change{{KindRetirement, 3625_00}}})
	if r.PerPaycheck != (Delta{BeforeTax: 3625_00, FederalTax: -787_08, TakeHome: -2837_92}) || !r.Even {
		t.Fatalf("per paycheck %+v (even %v)", r.PerPaycheck, r.Even)
	}
	if r.RestOfYear != (Delta{BeforeTax: 14500_00, FederalTax: -3148_32, TakeHome: -11351_68}) {
		t.Fatalf("rest of year %+v", r.RestOfYear)
	}
	if r.TakeHomeBefore != 4004_00 || r.TakeHomeAfter != 1166_08 || r.LowestTakeHome != 1166_08 {
		t.Fatalf("take-home %d -> %d (lowest %d)", r.TakeHomeBefore, r.TakeHomeAfter, r.LowestTakeHome)
	}
	wantAfter := W2{Box1: 137499_98, Box2: 21151_70, Box3: 162000_00, Box4: 10044_01, Box5: 162000_00, Box6: 2349_02, Box12: box12("D", 24500_02)}
	if !reflect.DeepEqual(r.W2After, wantAfter) {
		t.Fatalf("W-2 after %+v", r.W2After)
	}
	if want := []Carry{{Kind: KindRetirement, Floor: 1000_00, PerPaycheck: 3813_73, RestOfYear: 15254_92, TakeHome: 1000_00, LimitedBy: "floor"}}; !reflect.DeepEqual(r.CanCarry, want) {
		t.Fatalf("can carry %+v", r.CanCarry)
	}
	if r.StateTaxCounted || len(r.Notes) == 0 || !strings.HasPrefix(r.Notes[0], "State and local income tax are not counted.") {
		t.Fatalf("state tax note missing: %q", r.Notes)
	}
	cs := map[string]string{}
	for _, s := range r.Steps {
		cs[s.Key] = s.Text
	}
	wantChange := map[string]string{
		"change":     "Putting $3,625.00 more into the 401(k) before tax from each of the 4 paychecks left lowers the pay that federal income tax is figured on. Social Security and Medicare tax are still figured on that money.",
		"wages":      "The pay federal income tax is figured on goes from $5,846.15 to $2,221.15 a paycheck.",
		"federal":    "Federal income tax withheld goes from $934.62 to $147.54 a paycheck ($787.08 less), by the percentage method with the same Form W-4 settings.",
		"payroll":    "Social Security and Medicare tax don't change.",
		"takeHome":   "Take-home pay falls by $2,837.92 a paycheck, from $4,004.00 to $1,166.08.",
		"restOfYear": "For the rest of 2026: $14,500.00 more set aside before tax, $3,148.32 less federal income tax withheld and $11,351.68 less take-home pay.",
		"canCarry":   "What the paychecks can carry: up to $3,813.73 a paycheck of before-tax 401(k) money ($15,254.92 for the 4 paychecks left) keeps take-home pay at $1,000.00 or more.",
	}
	for k, want := range wantChange {
		if cs[k] != want {
			t.Errorf("change step %s:\n %q\nwant\n %q", k, cs[k], want)
		}
	}
	// One cent more than the carry breaks the floor.
	over := mustChange(t, p, ChangeRequest{Changes: []Change{{KindRetirement, 3813_74}}})
	if over.LowestTakeHome != 999_99 {
		t.Errorf("one cent over the carry leaves %s", money(over.LowestTakeHome))
	}

	// The same on a typed Form W-4 that says the box isn't checked, with the
	// 327.70 of extra withholding that makes it match the stub: withholding
	// falls only 508.07 a paycheck (the drop stays in the 12% stretch of the
	// joint table: 98.85 + 327.70 = 426.55 after), take-home is 887.07, and the
	// paychecks carry 3,496.68 (4,077.0743 - 0.88x = 1,000 at 3,496.675).
	in := harold()
	in.W4 = &W4{FilingStatus: W4MFJ, ExtraWithholding: 327_70}
	k := mustProject(t, in)
	if !k.W4.Known || k.W4.MethodPerPaycheck != 934_62 || k.W2.Box2 != 24300_02 {
		t.Fatalf("typed W-4: %+v, box 2 %d", k.W4, k.W2.Box2)
	}
	kr := mustChange(t, k, ChangeRequest{Changes: []Change{{KindRetirement, 3625_00}}})
	if kr.PerPaycheck.FederalTax != -508_07 || kr.TakeHomeAfter != 887_07 || kr.CanCarry[0].PerPaycheck != 3496_68 {
		t.Fatalf("typed W-4 change: %+v, take-home %d, carry %+v", kr.PerPaycheck, kr.TakeHomeAfter, kr.CanCarry)
	}
	if !strings.Contains(strings.Join(kr.Notes, " "), "The take-home pay would fall to $887.07, under the $1,000.00 each paycheck should keep.") {
		t.Errorf("notes %q", kr.Notes)
	}
}

// A typed Form W-4 that withholds less than the stub: the paychecks left use
// the Form W-4 and a note says the two differ.
func TestTypedW4ThatDiffersFromTheStub(t *testing.T) {
	in := harold()
	in.W4 = &W4{FilingStatus: W4MFJ}
	p := mustProject(t, in)
	// 606.92 a paycheck: box 2 = 20,561.54 + 4 x 606.92 = 22,989.22; take-home
	// rises by the 327.70 not withheld: 4,331.70.
	if p.W2.Box2 != 22989_22 || p.Paychecks[0].FederalTax != 606_92 || p.Paychecks[0].TakeHome != 4331_70 {
		t.Fatalf("box 2 %d, paycheck %+v", p.W2.Box2, p.Paychecks[0])
	}
	if !strings.Contains(strings.Join(p.Notes, " "), "the method withholds $606.92 a paycheck, but the stub averages $934.62") {
		t.Errorf("notes %q", p.Notes)
	}
}

// With no filing status, all six settings are tried. Single (not checked) and
// married filing jointly (checked) both come within 35.15 below $400,000 of
// annual pay; single comes first in the order, and gives the same change.
func TestUnknownFilingStatusTriesAll(t *testing.T) {
	in := harold()
	in.FilingStatus = ""
	p := mustProject(t, in)
	if len(p.W4.Tried) != 6 || p.W4.Settings != (W4{FilingStatus: W4Single, Dependents: 913_90}) {
		t.Fatalf("fit %+v", p.W4)
	}
	// head of household, not checked: 151,999.90 - 8,600 = 143,399.90; 16,155 +
	// 24% x 22,149.90 = 21,470.976; / 26 = 825.81
	if got := p.W4.Tried[2]; got != (W4Try{W4HOH, false, 825_81, 108_81}) {
		t.Errorf("head of household tried %+v", got)
	}
	r := mustChange(t, p, ChangeRequest{Changes: []Change{{KindRetirement, 3625_00}}})
	if r.PerPaycheck.FederalTax != -787_08 {
		t.Errorf("change %+v", r.PerPaycheck)
	}
}

// Every week, single, 2026, with a health savings account change.
//
// Fridays from Jan 2: the Jun 5 stub is paycheck 23; 29 are left (Jun 12 to
// Dec 25, shown on Thursday Dec 24, Christmas). Pay 1,000.00 a week; the
// method withholds 78.08 (52,000 - 8,600 = 43,400; 1,240 + 12% x 23,500 =
// 4,060; / 52), exactly the stub, so no adjustment. W-2: box 1 = 52 x 1,000;
// box 2 = 52 x 78.08 = 4,060.16; box 4 = 6.2% x 52,000 = 3,224.00; box 6 =
// 1.45% x 52,000 = 754.00.
//
// $50 more to the health savings account through payroll: taxable 950 x 52 =
// 49,400 - 8,600 = 40,800; 1,240 + 12% x 20,900 = 3,748; / 52 = 72.08 (6.00
// less); Social Security 6.2% x 950 = 58.90 (3.10 less); Medicare 1.45% x 950
// = 13.78 (0.72 less); take-home -50 + 6 + 3.10 + 0.72 = -40.18, to 765.24.
// Over 29 paychecks: 1,450 set aside, 174.00 less federal tax, 89.90 less
// Social Security, 20.88 less Medicare, 1,165.22 less take-home.
//
// Take-home 805.42 is under $1,000, so nothing more fits at the default floor;
// at $500 the 12% stretch gives 805.42 - 0.8035x per paycheck: 380.12 leaves
// 500.00 (taxes 32.46, 38.43 and 8.99) and 380.13 leaves 499.99.
func TestWeeklySingleHSA(t *testing.T) {
	p := mustProject(t, Input{
		PayStub:      PayStub{PayDate: "2026-06-05", Frequency: Weekly, YTDGross: 23000_00, YTDFederalTax: 1795_84, TakeHome: 805_42},
		FilingStatus: "single",
	})
	if p.PaychecksSoFar != 23 || p.PaychecksLeft != 29 || p.PayDatesLeft[0] != "2026-06-12" || p.PayDatesLeft[28] != "2026-12-24" {
		t.Fatalf("paychecks %d/%d %v", p.PaychecksSoFar, p.PaychecksLeft, p.PayDatesLeft)
	}
	if p.W4.Settings != (W4{FilingStatus: W4Single}) || p.W4.Adjustment != 0 {
		t.Fatalf("fit %+v", p.W4)
	}
	want := W2{Box1: 52000_00, Box2: 4060_16, Box3: 52000_00, Box4: 3224_00, Box5: 52000_00, Box6: 754_00, Box12: box12()}
	if !reflect.DeepEqual(p.W2, want) {
		t.Fatalf("W-2 %+v", p.W2)
	}
	floor := int64(500_00)
	r := mustChange(t, p, ChangeRequest{Changes: []Change{{KindHSA, 50_00}}, Floor: &floor})
	if r.PerPaycheck != (Delta{BeforeTax: 50_00, FederalTax: -6_00, SocialSecurityTax: -3_10, MedicareTax: -72, TakeHome: -40_18}) || !r.Even {
		t.Fatalf("per paycheck %+v", r.PerPaycheck)
	}
	if r.RestOfYear != (Delta{BeforeTax: 1450_00, FederalTax: -174_00, SocialSecurityTax: -89_90, MedicareTax: -20_88, TakeHome: -1165_22}) {
		t.Fatalf("rest of year %+v", r.RestOfYear)
	}
	if r.TakeHomeAfter != 765_24 {
		t.Fatalf("take-home after %d", r.TakeHomeAfter)
	}
	for key, want := range map[string]string{
		"change":   "Putting $50.00 more into the health savings account through payroll from each of the 29 paychecks left lowers the pay that federal income tax, Social Security tax and Medicare tax are figured on.",
		"payroll":  "Social Security tax falls by $3.10 and Medicare tax falls by $0.72 a paycheck.",
		"takeHome": "Take-home pay falls by $40.18 a paycheck, from $805.42 to $765.24.",
		"canCarry": "What the paychecks can carry: up to $380.12 a paycheck of health savings account money through payroll ($11,023.48 for the 29 paychecks left) keeps take-home pay at $500.00 or more.",
	} {
		if got := stepText(r.Steps, key); got != want {
			t.Errorf("step %s:\n %q\nwant\n %q", key, got, want)
		}
	}
	wantAfter := W2{Box1: 50550_00, Box2: 3886_16, Box3: 50550_00, Box4: 3134_10, Box5: 50550_00, Box6: 733_12, Box12: box12("W", 1450_00)}
	if !reflect.DeepEqual(r.W2After, wantAfter) {
		t.Fatalf("W-2 after %+v", r.W2After)
	}
	if want := []Carry{{Kind: KindHSA, Floor: 500_00, PerPaycheck: 380_12, RestOfYear: 11023_48, TakeHome: 500_00, LimitedBy: "floor"}}; !reflect.DeepEqual(r.CanCarry, want) {
		t.Fatalf("carry %+v", r.CanCarry)
	}
	c, err := p.CanCarry(KindHSA, DefaultFloor, nil)
	if err != nil || c.PerPaycheck != 0 || c.TakeHome != 805_42 || c.LimitedBy != "floor" {
		t.Fatalf("carry at $1,000: %+v, %v", c, err)
	}
}

// Twice a month, head of household, 2026, with a 403(b), before-tax benefits
// and a health savings account.
//
// The Sep 30 stub is paycheck 18; 6 are left: Oct 15, Oct 30 (Oct 31 is a
// Saturday), Nov 13 (Nov 15 is a Sunday), Nov 30, Dec 15, Dec 31. A paycheck:
// gross 3,500, 403(b) 175, benefits 120 (50 to the health savings account);
// taxable 3,205 (x 24 = 76,920); Social Security and Medicare wages 3,380.
//
// Form W-4: head of household, not checked: 76,920 - 8,600 = 68,320; 1,770 +
// 12% x 35,070 = 5,978.40; / 24 = 249.10, 20.00 under the stub's 269.10. The
// others are farther: checked 456.51, single 337.18, single checked 534.49.
// So: head of household with 20.00 of extra withholding.
//
// W-2: box 1 = 24 x 3,205 = 76,920; box 2 = 24 x 269.10 = 6,458.40; boxes 3
// and 5 = 24 x 3,380 = 81,120; box 4 = 6.2% of that = 5,029.44; box 6 = 1.45%
// = 1,176.24; code E = 24 x 175 = 4,200; code W = 24 x 50 = 1,200.
//
// $200 more to the 403(b): taxable 3,005 x 24 = 72,120 - 8,600 = 63,520;
// 1,770 + 12% x 30,270 = 5,402.40; / 24 = 225.10 + 20 = 245.10 (24.00 less);
// take-home 2,400 - 176 = 2,224.
//
// What the paychecks can carry at $1,000: below 1,743.75 of taxable pay the
// 10% row applies: withholding 239.875 - 0.1x, take-home 2,429.225 - 0.9x,
// which is 1,000 at 1,588.0278; 1,588.03 leaves 1,000.00 and 1,588.04 leaves
// 999.99.
func TestSemimonthlyHeadOfHousehold403b(t *testing.T) {
	p := mustProject(t, Input{
		PayStub: PayStub{PayDate: "2026-09-30", Frequency: Semimonthly, YTDGross: 63000_00, YTDFederalTax: 4843_80,
			YTDRetirement: 3150_00, YTDBenefits: 2160_00, YTDHSA: 900_00, TakeHome: 2400_00},
		RetirementPlan: Plan403b, FilingStatus: "hoh",
	})
	if want := []string{"2026-10-15", "2026-10-30", "2026-11-13", "2026-11-30", "2026-12-15", "2026-12-31"}; p.PaychecksSoFar != 18 || !reflect.DeepEqual(p.PayDatesLeft, want) {
		t.Fatalf("paychecks %d, %v", p.PaychecksSoFar, p.PayDatesLeft)
	}
	if p.W4.Settings != (W4{FilingStatus: W4HOH, ExtraWithholding: 20_00}) || p.W4.MethodPerPaycheck != 249_10 {
		t.Fatalf("fit %+v", p.W4)
	}
	wantTried := []W4Try{{W4HOH, false, 249_10, 20_00}, {W4HOH, true, 456_51, -187_41}, {W4Single, false, 337_18, -68_08}, {W4Single, true, 534_49, -265_39}}
	if !reflect.DeepEqual(p.W4.Tried, wantTried) {
		t.Fatalf("tried %+v", p.W4.Tried)
	}
	want := W2{Box1: 76920_00, Box2: 6458_40, Box3: 81120_00, Box4: 5029_44, Box5: 81120_00, Box6: 1176_24, Box12: box12("E", 4200_00, "W", 1200_00)}
	if !reflect.DeepEqual(p.W2, want) {
		t.Fatalf("W-2 %+v", p.W2)
	}
	r := mustChange(t, p, ChangeRequest{Changes: []Change{{KindRetirement, 200_00}}})
	if r.PerPaycheck != (Delta{BeforeTax: 200_00, FederalTax: -24_00, TakeHome: -176_00}) || r.TakeHomeAfter != 2224_00 {
		t.Fatalf("change %+v, take-home %d", r.PerPaycheck, r.TakeHomeAfter)
	}
	if r.W2After.Box1 != 75720_00 || r.W2After.Box2 != 6314_40 || r.W2After.Code("E") != 5400_00 {
		t.Fatalf("W-2 after %+v", r.W2After)
	}
	if want := []Carry{{Kind: KindRetirement, Floor: 1000_00, PerPaycheck: 1588_03, RestOfYear: 9528_18, TakeHome: 1000_00, LimitedBy: "floor"}}; !reflect.DeepEqual(r.CanCarry, want) {
		t.Fatalf("carry %+v", r.CanCarry)
	}

	// $100 more to a dependent care account: taxable 3,105 x 24 = 74,520 - 8,600
	// = 65,920; 1,770 + 12% x 32,670 = 5,690.40; / 24 = 237.10 + 20 = 257.10
	// (12.00 less); Social Security 6.2% x 3,280 = 203.36 (6.20 less); Medicare
	// 1.45% x 3,280 = 47.56 (1.45 less); take-home -100 + 12 + 6.20 + 1.45 =
	// -80.35; box 10 = 6 x 100.
	dc := mustChange(t, p, ChangeRequest{Changes: []Change{{KindDependentCare, 100_00}}})
	if dc.PerPaycheck != (Delta{BeforeTax: 100_00, FederalTax: -12_00, SocialSecurityTax: -6_20, MedicareTax: -1_45, TakeHome: -80_35}) || dc.W2After.Box10 != 600_00 {
		t.Fatalf("dependent care %+v, box 10 %d", dc.PerPaycheck, dc.W2After.Box10)
	}

	// Both moves of a plan at once: 403(b) +200 and health savings account +50.
	// Taxable 2,955 x 24 = 70,920 - 8,600 = 62,320; 1,770 + 12% x 29,070 =
	// 5,258.40; / 24 = 219.10 + 20 = 239.10 (30.00 less); Social Security 6.2% x
	// 3,330 = 206.46 (3.10 less); Medicare 1.45% x 3,330 = 48.29 (0.72 less);
	// take-home -250 + 30 + 3.10 + 0.72 = -216.18.
	both := mustChange(t, p, ChangeRequest{Changes: []Change{{KindRetirement, 200_00}, {KindHSA, 50_00}}})
	if both.PerPaycheck != (Delta{BeforeTax: 250_00, FederalTax: -30_00, SocialSecurityTax: -3_10, MedicareTax: -72, TakeHome: -216_18}) {
		t.Fatalf("both %+v", both.PerPaycheck)
	}
	if len(both.CanCarry) != 2 || both.CanCarry[0].Kind != KindRetirement || both.CanCarry[1].Kind != KindHSA {
		t.Fatalf("carry for both %+v", both.CanCarry)
	}
}

// Every month, joint return, 2025 tables, with extra withholding and Roth
// money.
//
// Jun 30, 2025 is June's last business day, so pay comes on the last day of
// each month: paycheck 6, and 6 left: Jul 31, Aug 29 (Aug 31 is a Sunday),
// Sep 30, Oct 31, Nov 28 (Nov 30 is a Sunday), Dec 31. A paycheck: gross
// 9,000, 401(k) 900, benefits 300; taxable 7,800 (x 12 = 93,600 - 12,900 =
// 80,700; 2,385 + 12% x 39,750 = 7,155; / 12 = 596.25, exactly the stub);
// Social Security and Medicare wages 8,700 a month.
//
// W-2: box 1 = 12 x 7,800 = 93,600; box 2 = 12 x 596.25 = 7,155; boxes 3 and 5
// = 12 x 8,700 = 104,400; box 4 = 6.2% = 6,472.80; box 6 = 1.45% = 1,513.80;
// code D = 12 x 900 = 10,800.
func TestMonthlyJoint2025(t *testing.T) {
	p := mustProject(t, Input{
		PayStub: PayStub{PayDate: "2025-06-30", Frequency: Monthly, YTDGross: 54000_00, YTDFederalTax: 3577_50,
			YTDRetirement: 5400_00, YTDBenefits: 1800_00, TakeHome: 6000_00},
		FilingStatus: "mfj",
	})
	if want := []string{"2025-07-31", "2025-08-29", "2025-09-30", "2025-10-31", "2025-11-28", "2025-12-31"}; p.PaychecksSoFar != 6 || !reflect.DeepEqual(p.PayDatesLeft, want) {
		t.Fatalf("paychecks %d, %v", p.PaychecksSoFar, p.PayDatesLeft)
	}
	if p.Tables.Status != Final || p.W4.Settings != (W4{FilingStatus: W4MFJ}) || p.W4.Tried[1].MethodPerPaycheck != 1017_17 {
		t.Fatalf("tables %+v, fit %+v", p.Tables, p.W4)
	}
	want := W2{Box1: 93600_00, Box2: 7155_00, Box3: 104400_00, Box4: 6472_80, Box5: 104400_00, Box6: 1513_80, Box12: box12("D", 10800_00)}
	if !reflect.DeepEqual(p.W2, want) {
		t.Fatalf("W-2 %+v", p.W2)
	}
	// Ask payroll to withhold $100 more (Form W-4, step 4(c)).
	r := mustChange(t, p, ChangeRequest{Changes: []Change{{KindExtraWithholding, 100_00}}})
	if r.PerPaycheck != (Delta{FederalTax: 100_00, TakeHome: -100_00}) || r.RestOfYear.FederalTax != 600_00 || r.W2After.Box2 != 7755_00 {
		t.Fatalf("extra withholding %+v, %+v", r.PerPaycheck, r.W2After)
	}
	if got := stepText(r.Steps, "change"); got != "Asking payroll to withhold $100.00 more federal income tax from each of the 6 paychecks left (Form W-4, step 4(c)): your total tax stays the same; this only changes when you pay." {
		t.Errorf("change step %q", got)
	}
	// The paychecks can carry take-home pay above the floor: 6,000 - 1,000.
	if want := []Carry{{Kind: KindExtraWithholding, Floor: 1000_00, PerPaycheck: 5000_00, RestOfYear: 30000_00, TakeHome: 1000_00, LimitedBy: "floor"}}; !reflect.DeepEqual(r.CanCarry, want) {
		t.Fatalf("carry %+v", r.CanCarry)
	}
	// Roth money changes no tax; it shows in box 12 code AA.
	roth := mustChange(t, p, ChangeRequest{Changes: []Change{{KindRoth, 200_00}}})
	if roth.PerPaycheck != (Delta{Roth: 200_00, TakeHome: -200_00}) || roth.W2After.Box1 != 93600_00 || roth.W2After.Code("AA") != 1200_00 {
		t.Fatalf("roth %+v, %+v", roth.PerPaycheck, roth.W2After)
	}
}

// Every 2 weeks, single, 2026, a high earner who reaches the Social Security
// wage base and the $200,000 Additional Medicare Tax line in the paychecks left.
//
// The Sep 11 stub is paycheck 19; 7 are left (Sep 25 to Dec 18). Gross 9,000,
// 401(k) 1,000, taxable 8,000 (x 26 = 208,000 - 8,600 = 199,400; 17,966 + 24%
// x 86,200 = 38,654; / 26 = 1,486.69, exactly the stub). Social Security wages
// so far 171,000: Sep 25 pays 558.00 (cumulative 180,000), Oct 9 pays 279.00 on
// the last 4,500 of the 184,500 base, then none. Medicare wages pass 200,000 on
// Nov 6 (207,000: 0.9% x 7,000 = 63.00), then 81.00 a paycheck. Take-home
// 5,800 rises to 6,079, 6,358, then 6,295 and 6,277.
//
// W-2: box 1 = 26 x 8,000 = 208,000; box 2 = 26 x 1,486.69 = 38,653.94; box 3 =
// 184,500; box 4 = 6.2% x 184,500 = 11,439; box 5 = 26 x 9,000 = 234,000;
// box 6 = 1.45% x 234,000 + 0.9% x 34,000 = 3,393 + 306 = 3,699.
//
// $500 more to the health savings account through payroll: withholding 120.00
// less (taxable 7,500: 186,400; 17,966 + 24% x 73,200 = 35,534; / 26 =
// 1,366.69). Social Security wages 8,500: Sep 25 527.00 (31 less), Oct 9 310.00
// on the last 5,000 (31 more), so the year's Social Security tax stays 11,439.
// Medicare 123.25 (7.25 less); the Additional Medicare Tax starts on Nov 6 at
// 205,000 (45.00, 18 less), then 76.50 (4.50 less). Medicare: 3 x -7.25 - 25.25
// - 3 x 11.75 = -82.25. Take-home: -341.75, -403.75, -372.75, -354.75, then
// -368.25 three times: -2,577.75.
func TestBiweeklyWageBaseAndAdditionalMedicare(t *testing.T) {
	p := mustProject(t, Input{
		PayStub: PayStub{PayDate: "2026-09-11", Frequency: Biweekly, YTDGross: 171000_00, YTDFederalTax: 28247_11,
			YTDRetirement: 19000_00, TakeHome: 5800_00},
		FilingStatus: "single",
	})
	if p.PaychecksSoFar != 19 || p.PaychecksLeft != 7 {
		t.Fatalf("paychecks %d/%d", p.PaychecksSoFar, p.PaychecksLeft)
	}
	var ss, med, addl, take []int64
	for _, c := range p.Paychecks {
		ss = append(ss, c.SocialSecurityTax)
		med = append(med, c.MedicareTax)
		addl = append(addl, c.AdditionalMedicareTax)
		take = append(take, c.TakeHome)
	}
	if !reflect.DeepEqual(ss, []int64{558_00, 279_00, 0, 0, 0, 0, 0}) ||
		!reflect.DeepEqual(addl, []int64{0, 0, 0, 63_00, 81_00, 81_00, 81_00}) ||
		!reflect.DeepEqual(med, []int64{130_50, 130_50, 130_50, 193_50, 211_50, 211_50, 211_50}) ||
		!reflect.DeepEqual(take, []int64{5800_00, 6079_00, 6358_00, 6295_00, 6277_00, 6277_00, 6277_00}) {
		t.Fatalf("social security %v\nmedicare %v\nadditional %v\ntake-home %v", ss, med, addl, take)
	}
	want := W2{Box1: 208000_00, Box2: 38653_94, Box3: 184500_00, Box4: 11439_00, Box5: 234000_00, Box6: 3699_00, Box12: box12("D", 26000_00)}
	if !reflect.DeepEqual(p.W2, want) {
		t.Fatalf("W-2 %+v", p.W2)
	}
	steps := map[string]string{}
	for _, s := range p.Steps {
		steps[s.Key] = s.Text
	}
	if !strings.Contains(steps["socialSecurity"], "reach the limit with the paycheck of Oct 9: it withholds $279.00, and the paychecks after it withhold none.") {
		t.Errorf("social security step %q", steps["socialSecurity"])
	}
	if !strings.Contains(steps["medicare"], "pass it with the paycheck of Nov 6; from then on the paychecks withhold $306.00 of it in all.") {
		t.Errorf("medicare step %q", steps["medicare"])
	}
	if !strings.Contains(strings.Join(p.Notes, " "), "Additional Medicare Tax withheld counts as a payment on the return (Form 8959)") {
		t.Errorf("notes %q", p.Notes)
	}

	r := mustChange(t, p, ChangeRequest{Changes: []Change{{KindHSA, 500_00}}})
	if r.Even || r.PerPaycheck != (Delta{BeforeTax: 500_00, FederalTax: -120_00, SocialSecurityTax: -31_00, MedicareTax: -7_25, TakeHome: -341_75}) {
		t.Fatalf("next paycheck %+v (even %v)", r.PerPaycheck, r.Even)
	}
	var takeDelta []int64
	for i := range r.After {
		takeDelta = append(takeDelta, r.After[i].TakeHome-r.Before[i].TakeHome)
	}
	if !reflect.DeepEqual(takeDelta, []int64{-341_75, -403_75, -372_75, -354_75, -368_25, -368_25, -368_25}) {
		t.Fatalf("take-home changes %v", takeDelta)
	}
	if r.RestOfYear != (Delta{BeforeTax: 3500_00, FederalTax: -840_00, SocialSecurityTax: 0, MedicareTax: -82_25, TakeHome: -2577_75}) {
		t.Fatalf("rest of year %+v", r.RestOfYear)
	}
	wantAfter := W2{Box1: 204500_00, Box2: 37813_94, Box3: 184500_00, Box4: 11439_00, Box5: 230500_00, Box6: 3616_75, Box12: box12("D", 26000_00, "W", 3500_00)}
	if !reflect.DeepEqual(r.W2After, wantAfter) {
		t.Fatalf("W-2 after %+v", r.W2After)
	}
	if r.LowestTakeHome != 5458_25 {
		t.Fatalf("lowest take-home %d", r.LowestTakeHome)
	}
	if got := stepText(r.Steps, "payroll"); got != "Over the paychecks left, Social Security tax doesn't change and Medicare tax falls by $82.25." {
		t.Errorf("payroll step %q", got)
	}
	if stepText(r.Steps, "uneven") == "" {
		t.Error("no step says the paychecks change by different amounts")
	}
	// Here the paychecks differ, so check the carry by its definition: at the
	// amount every paycheck keeps $1,000, and one cent more breaks it.
	c := r.CanCarry[0]
	at := mustChange(t, p, ChangeRequest{Changes: []Change{{KindHSA, c.PerPaycheck}}})
	over := mustChange(t, p, ChangeRequest{Changes: []Change{{KindHSA, c.PerPaycheck + 1}}})
	if c.LimitedBy != "floor" || at.LowestTakeHome < 1000_00 || over.LowestTakeHome >= 1000_00 || c.TakeHome != at.LowestTakeHome {
		t.Fatalf("carry %+v: lowest %d at it, %d one cent over", c, at.LowestTakeHome, over.LowestTakeHome)
	}
}

// Counts typed by the person (a job that started in June): no dates.
// Single, 6,000 a month: 72,000 - 8,600 = 63,400; 5,800 + 22% x 5,500 = 7,010;
// / 12 = 584.17. Box 1 = 24,000 + 3 x 6,000 = 42,000; box 2 = 2,336.68 + 3 x
// 584.17 = 4,089.19.
func TestTypedCounts(t *testing.T) {
	p := mustProject(t, Input{
		PayStub: PayStub{PayDate: "2026-09-30", Frequency: Monthly, YTDGross: 24000_00, YTDFederalTax: 2336_68,
			PaychecksSoFar: 4, PaychecksLeft: 3},
		FilingStatus: "single",
	})
	if p.PaychecksSoFar != 4 || p.PaychecksLeft != 3 || len(p.PayDatesLeft) != 0 || p.FirstPayDate != "" {
		t.Fatalf("typed counts: %+v", p)
	}
	if p.W2.Box1 != 42000_00 || p.W2.Box2 != 4089_19 || p.TakeHomeKnown {
		t.Fatalf("W-2 %+v", p.W2)
	}
	if p.Steps[1].Text != "You typed 4 paychecks so far and 3 left, so SerieX doesn't list the dates." {
		t.Errorf("count step %q", p.Steps[1].Text)
	}
	for _, c := range p.Sources {
		if c.Source.Doc == "frb-k8" {
			t.Error("bank holidays cited without dates")
		}
	}
	// Without the take-home pay the change still works out the differences.
	r := mustChange(t, p, ChangeRequest{Changes: []Change{{KindRetirement, 500_00}}})
	if r.TakeHomeKnown || len(r.CanCarry) != 0 || r.PerPaycheck.TakeHome >= 0 || r.TakeHomeAfter != 0 {
		t.Fatalf("change without take-home: %+v", r)
	}
	if !strings.Contains(strings.Join(r.Notes, " "), "Type the take-home pay on the pay stub") {
		t.Errorf("notes %q", r.Notes)
	}
	if _, err := p.CanCarry(KindRetirement, DefaultFloor, nil); fieldOf(err) != "takeHome" {
		t.Errorf("carry without take-home: %v", err)
	}
}

// 2027 uses the 2026 tables, marked as an estimate, and the 2027 wage base.
// Fridays every 2 weeks back from Mar 5, 2027 reach Jan 8: paycheck 5, 21 left
// (Mar 19 to Dec 24). Single, 4,000: 104,000 - 8,600 = 95,400; 5,800 + 22% x
// 37,500 = 14,050; / 26 = 540.38; box 2 = 26 x 540.38 = 14,049.88.
func TestYear2027IsAnEstimate(t *testing.T) {
	p := mustProject(t, Input{
		PayStub:      PayStub{PayDate: "2027-03-05", Frequency: Biweekly, YTDGross: 20000_00, YTDFederalTax: 2701_90},
		FilingStatus: "single",
	})
	if p.Tables.Status != Estimate || p.Tables.FederalFrom != 2026 || !p.W4.Worksheet.Estimate {
		t.Fatalf("tables %+v", p.Tables)
	}
	if p.PaychecksSoFar != 5 || p.PaychecksLeft != 21 || p.PayDatesLeft[20] != "2027-12-24" || p.W2.Box2 != 14049_88 {
		t.Fatalf("2027: %d/%d %v box 2 %d", p.PaychecksSoFar, p.PaychecksLeft, p.PayDatesLeft, p.W2.Box2)
	}
	if !strings.Contains(strings.Join(p.Notes, " "), "Estimate: the IRS hasn't published the 2027 withholding tables") {
		t.Errorf("notes %q", p.Notes)
	}
	for _, s := range p.Steps {
		if s.Key == "socialSecurity" && !strings.Contains(s.Text, "on wages up to $192,300 in 2027") {
			t.Errorf("social security step %q", s.Text)
		}
	}
}

// No paychecks left: nothing can change this year.
func TestNoPaychecksLeft(t *testing.T) {
	in := harold()
	in.PayDate = "2026-12-18"
	in.YTDGross, in.YTDFederalTax, in.YTDRetirement = 162000_00, 24300_00, 10000_00
	p := mustProject(t, in)
	if p.PaychecksSoFar != 26 || p.PaychecksLeft != 0 || p.W2.Box1 != 152000_00 || p.W2.Box2 != 24300_00 {
		t.Fatalf("last paycheck: %+v", p.W2)
	}
	r := mustChange(t, p, ChangeRequest{Changes: []Change{{KindRetirement, 1000_00}}})
	if r.RestOfYear != (Delta{}) || len(r.After) != 0 || len(r.Steps) != 1 || r.Steps[0].Key != "none" {
		t.Fatalf("change with no paychecks: %+v", r)
	}
	c, err := p.CanCarry(KindRetirement, DefaultFloor, nil)
	if err != nil || c.LimitedBy != "noPaychecks" || c.PerPaycheck != 0 {
		t.Fatalf("carry %+v, %v", c, err)
	}
}

// A take-home pay larger than the taxable pay (expense money paid with the
// wages): every dollar of pay can go in before tax, so the pay is the limit.
func TestCarryLimitedByPay(t *testing.T) {
	p := mustProject(t, Input{
		PayStub:      PayStub{PayDate: "2026-06-05", Frequency: Weekly, YTDGross: 23000_00, YTDFederalTax: 1795_84, TakeHome: 2000_00},
		FilingStatus: "single",
	})
	c, err := p.CanCarry(KindRetirement, 0, nil)
	// all 1,000.00 of taxable pay: withholding falls to 0, take-home 2,000 -
	// 1,000 + 78.08 = 1,078.08
	if err != nil || *c != (Carry{Kind: KindRetirement, Floor: 0, PerPaycheck: 1000_00, RestOfYear: 29000_00, TakeHome: 1078_08, LimitedBy: "pay"}) {
		t.Fatalf("carry %+v, %v", c, err)
	}
}

// stepText returns the first step with a key.
func stepText(steps []Step, key string) string {
	for _, s := range steps {
		if s.Key == key {
			return s.Text
		}
	}
	return ""
}

func fieldOf(err error) string {
	var ie *InputError
	if errors.As(err, &ie) {
		return ie.ValidationField()
	}
	return ""
}

func TestProjectErrors(t *testing.T) {
	base := harold()
	cases := []struct {
		name  string
		edit  func(*Input)
		field string
	}{
		{"no pay date", func(in *Input) { in.PayDate = "" }, "payDate"},
		{"year without tables", func(in *Input) { in.PayDate = "2024-10-25" }, "payDate"},
		{"frequency", func(in *Input) { in.Frequency = "daily" }, "frequency"},
		{"no gross pay", func(in *Input) { in.YTDGross = 0 }, "ytdGross"},
		{"negative Roth", func(in *Input) { in.YTDRoth = -1 }, "ytdRoth"},
		{"too large", func(in *Input) { in.YTDGross = maxAmount + 1 }, "ytdGross"},
		{"before-tax over gross", func(in *Input) { in.YTDRetirement = 130000_00; in.YTDBenefits = 10000_00 }, "ytdRetirement"},
		{"deductions over gross", func(in *Input) { in.YTDRoth = 110000_00 }, "ytdFederalTax"},
		{"benefits under their parts", func(in *Input) { in.YTDBenefits = 100_00; in.YTDHSA = 200_00 }, "ytdBenefits"},
		{"negative typed count", func(in *Input) { in.PaychecksSoFar = -1 }, "paychecksSoFar"},
		{"too many paychecks", func(in *Input) { in.PaychecksSoFar = 20; in.PaychecksLeft = 8 }, "paychecksLeft"},
		{"negative paychecks left", func(in *Input) { in.PaychecksSoFar = 20; in.PaychecksLeft = -1 }, "paychecksLeft"},
		{"plan", func(in *Input) { in.RetirementPlan = "401a" }, "retirementPlan"},
		{"filing status", func(in *Input) { in.FilingStatus = "married" }, "filingStatus"},
		{"Form W-4", func(in *Input) { in.W4 = &W4{FilingStatus: "x"} }, "w4.filingStatus"},
	}
	for _, c := range cases {
		in := base
		c.edit(&in)
		_, err := Project(in)
		if fieldOf(err) != c.field {
			t.Errorf("%s: error %v, want field %s", c.name, err, c.field)
		}
	}
	p := mustProject(t, base)
	floorBad := int64(-1)
	changeCases := []struct {
		name  string
		req   ChangeRequest
		field string
	}{
		{"unknown kind", ChangeRequest{Changes: []Change{{"bonus", 100}}}, "changes.0.kind"},
		{"amount too large", ChangeRequest{Changes: []Change{{KindRoth, maxAmount + 1}}}, "changes.0.amount"},
		{"less than now", ChangeRequest{Changes: []Change{{KindRetirement, -500_00}}}, "changes"},
		{"more than the pay", ChangeRequest{Changes: []Change{{KindRetirement, 6000_00}}}, "changes"},
		{"negative floor", ChangeRequest{Floor: &floorBad}, "floor"},
	}
	for _, c := range changeCases {
		if _, err := p.Change(c.req); fieldOf(err) != c.field {
			t.Errorf("%s: error %v, want field %s", c.name, err, c.field)
		}
	}
	if _, err := p.CanCarry("bonus", DefaultFloor, nil); fieldOf(err) != "kind" {
		t.Errorf("carry of an unknown kind: %v", err)
	}
	// No change at all: nothing moves, and the steps say so.
	none := mustChange(t, p, ChangeRequest{})
	if none.RestOfYear != (Delta{}) || stepText(none.Steps, "restOfYear") != "For the rest of 2026: nothing changes." ||
		stepText(none.Steps, "takeHome") != "Take-home pay doesn't change." {
		t.Errorf("empty change: %+v", none.Steps)
	}
	// Taking out less 401(k) money down to zero is allowed.
	r := mustChange(t, p, ChangeRequest{Changes: []Change{{KindRetirement, -384_62}}})
	if r.After[0].Retirement != 0 || r.PerPaycheck.TakeHome <= 0 {
		t.Errorf("less 401(k) money: %+v", r.PerPaycheck)
	}
}

// The JSON the screens get uses camelCase names, and a pay stub saved by the
// household file decodes into Input as it is.
func TestJSON(t *testing.T) {
	var in Input
	raw := `{"payDate":"2026-10-23","frequency":"biweekly","ytdGross":13707692,"ytdFederalTax":2056154,"ytdSocialSecurityTax":0,
		"ytdMedicareTax":0,"ytdRetirement":846154,"ytdRoth":0,"ytdBenefits":0,"ytdHsa":0,"takeHome":400400,"paychecksSoFar":0,
		"paychecksLeft":0,"filingStatus":"mfj"}`
	dec := json.NewDecoder(strings.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&in); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(in, harold()) {
		t.Fatalf("decoded %+v", in)
	}
	p := mustProject(t, in)
	out, err := json.Marshal(p)
	if err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{`"payDatesLeft":["2026-11-06"`, `"w2":{"box1":15199998`, `"stubPerPaycheck":93462`, `"steps":[{"key":"payPeriods"`, `"takeHomeKnown":true`} {
		if !strings.Contains(string(out), key) {
			t.Errorf("JSON lacks %s", key)
		}
	}
}

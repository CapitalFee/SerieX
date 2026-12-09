package withholding

import "fmt"

// Pay frequencies (the same names as SerieX Payroll and the pay stub of the
// household file).
const (
	Weekly      = "weekly"
	Biweekly    = "biweekly"    // every 2 weeks
	Semimonthly = "semimonthly" // twice a month: on PayStub.PayDays, or the 15th and the last day
	Monthly     = "monthly"
)

// PeriodsPerYear returns the pay periods a year of Publication 15-T, Table 3
// (0 for an unknown frequency). Withholding uses these numbers even in a year
// with 27 paydays every 2 weeks.
func PeriodsPerYear(freq string) int {
	switch freq {
	case Weekly:
		return 52
	case Biweekly:
		return 26
	case Semimonthly:
		return 24
	case Monthly:
		return 12
	}
	return 0
}

func frequencyWords(freq string) string {
	switch freq {
	case Weekly:
		return "every week"
	case Biweekly:
		return "every 2 weeks"
	case Semimonthly:
		return "twice a month"
	case Monthly:
		return "every month"
	}
	return freq
}

// W4 is what Form W-4 (2020 or later) says. Amounts are cents.
type W4 struct {
	// FilingStatus is step 1(c): "single" (single or married filing
	// separately), "mfj" (married filing jointly or qualifying surviving
	// spouse) or "hoh" (head of household).
	FilingStatus string `json:"filingStatus"`
	// Step2 is the box in step 2(c), checked when there are two jobs.
	Step2 bool `json:"step2"`
	// Dependents is step 3: credits for the year.
	Dependents int64 `json:"dependents"`
	// OtherIncome is step 4(a): other income for the year.
	OtherIncome int64 `json:"otherIncome"`
	// Deductions is step 4(b): deductions for the year.
	Deductions int64 `json:"deductions"`
	// ExtraWithholding is step 4(c): extra tax to withhold each paycheck.
	ExtraWithholding int64 `json:"extraWithholding"`
}

func (w W4) validate(field string) error {
	switch w.FilingStatus {
	case W4Single, W4MFJ, W4HOH:
	default:
		return inputErr(field+".filingStatus", "Choose the filing status on the Form W-4: single or married filing separately, married filing jointly, or head of household.")
	}
	for _, a := range []struct {
		key   string
		label string
		v     int64
	}{
		{"dependents", "Step 3 (credits)", w.Dependents},
		{"otherIncome", "Step 4(a) (other income)", w.OtherIncome},
		{"deductions", "Step 4(b) (deductions)", w.Deductions},
		{"extraWithholding", "Step 4(c) (extra withholding)", w.ExtraWithholding},
	} {
		if a.v < 0 {
			return inputErr(field+"."+a.key, "The Form W-4 amount in %s can't be negative.", a.label)
		}
		if a.v > maxAmount {
			return inputErr(field+"."+a.key, "The Form W-4 amount in %s is too large.", a.label)
		}
	}
	return nil
}

// w4Words describes the filing status and step 2 box in plain words.
func w4Words(status string, step2 bool) string {
	s := map[string]string{
		W4Single: "Single or married filing separately",
		W4MFJ:    "Married filing jointly",
		W4HOH:    "Head of household",
	}[status]
	if step2 {
		return "“" + s + "” with the box in Step 2 checked (two jobs)"
	}
	return "“" + s + "” with the box in Step 2 not checked"
}

// Worksheet holds the lines of Publication 15-T Worksheet 1A for one paycheck
// with a Form W-4 from 2020 or later. Amounts are cents; lines that can have
// fractions of a cent are rounded to the cent for display only.
type Worksheet struct {
	Year         int    `json:"year"`
	TablesYear   int    `json:"tablesYear"`  // the year of the Publication 15-T tables used
	Wages        int64  `json:"wages"`       // 1a: taxable wages this paycheck
	Periods      int    `json:"periods"`     // 1b: pay periods a year (Table 3)
	AnnualWages  int64  `json:"annualWages"` // 1c
	OtherIncome  int64  `json:"otherIncome"` // 1d: Form W-4 step 4(a)
	Deductions   int64  `json:"deductions"`  // 1f: Form W-4 step 4(b)
	Line1g       int64  `json:"line1g"`      // 1g: 0 when the step 2 box is checked
	Adjusted     int64  `json:"adjusted"`    // 1i: adjusted annual wage amount
	Table        string `json:"table"`       // "standard" or "checkbox"
	FilingStatus string `json:"filingStatus"`
	Over         int64  `json:"over"`         // 2b: column A of the row
	Base         int64  `json:"base"`         // 2c: column C
	Rate         int64  `json:"rate"`         // 2d: column D, hundredths of a percent
	AnnualTax    int64  `json:"annualTax"`    // 2g: tentative annual amount
	Tentative    int64  `json:"tentative"`    // 2h: tentative withholding amount
	Credits      int64  `json:"credits"`      // 3b: Form W-4 step 3 for one paycheck
	AfterCredits int64  `json:"afterCredits"` // 3c
	Extra        int64  `json:"extra"`        // 4a: Form W-4 step 4(c)
	Withhold     int64  `json:"withhold"`     // 4b: federal income tax to withhold
	// Estimate is true when the year's tables are estimates (2027).
	Estimate bool `json:"estimate"`

	// 2h exactly: tentNum / tentDen cents.
	tentNum, tentDen int64
}

// FederalWithholding returns Worksheet 1A of Publication 15-T for one paycheck
// of wages (cents of taxable wages, after before-tax deductions).
func FederalWithholding(year int, freq string, w W4, wages int64) (*Worksheet, error) {
	t, err := tablesFor(year)
	if err != nil {
		return nil, inputErr("year", "%s", err.Error())
	}
	periods := PeriodsPerYear(freq)
	if periods == 0 {
		return nil, inputErr("frequency", "%s", frequencyMessage)
	}
	if err := w.validate("w4"); err != nil {
		return nil, err
	}
	if wages < 0 || wages > maxAmount {
		return nil, inputErr("wages", "Wages must be zero or more, and not more than %s.", money(maxAmount))
	}
	ws := t.worksheet(w, periods, wages)
	return &ws, nil
}

// worksheet figures Worksheet 1A. Every line is kept exact (in fractions of a
// cent) and only line 4b is rounded, to the cent, as payroll systems do;
// Publication 15-T also allows rounding to the dollar, which this does not do.
func (t *tables) worksheet(w W4, periods int, wages int64) Worksheet {
	n := int64(periods)
	ws := Worksheet{
		Year: t.year, TablesYear: t.fedFrom, Wages: wages, Periods: periods, OtherIncome: w.OtherIncome, Deductions: w.Deductions,
		FilingStatus: w.FilingStatus, Extra: w.ExtraWithholding, Estimate: t.fedStatus == Estimate,
	}
	ws.AnnualWages = wages * n
	if !w.Step2 {
		ws.Line1g = t.line1gOther
		if w.FilingStatus == W4MFJ {
			ws.Line1g = t.line1gMFJ
		}
	}
	ws.Adjusted = max(0, ws.AnnualWages+w.OtherIncome-(w.Deductions+ws.Line1g))
	ws.Table = "standard"
	rows := t.standard[w.FilingStatus]
	if w.Step2 {
		ws.Table = "checkbox"
		rows = t.checkbox[w.FilingStatus]
	}
	r := rows[0]
	for _, x := range rows {
		if x.over <= ws.Adjusted {
			r = x
		}
	}
	ws.Over, ws.Base, ws.Rate = r.over, r.base, r.rate
	// 2g in ten-thousandths of a cent: base + (adjusted - over) x rate.
	annual := r.base*10000 + (ws.Adjusted-r.over)*r.rate
	ws.AnnualTax = divRound(annual, 10000)
	ws.tentNum, ws.tentDen = annual, 10000*n
	ws.Tentative = divRound(annual, ws.tentDen)
	ws.Credits = divRound(w.Dependents, n)
	after := max(0, annual-w.Dependents*10000) // 3c times tentDen
	ws.AfterCredits = divRound(after, ws.tentDen)
	ws.Withhold = ws.AfterCredits + w.ExtraWithholding
	return ws
}

// withhold is line 4b alone.
func (t *tables) withhold(w W4, periods int, wages int64) int64 {
	ws := t.worksheet(w, periods, wages)
	return ws.Withhold
}

// describe tells what the worksheet did, in one plain sentence.
func (ws Worksheet) describe() string {
	s := fmt.Sprintf("%s of taxable pay a paycheck is %s a year (times %d paychecks)", money(ws.Wages), money(ws.AnnualWages), ws.Periods)
	if ws.OtherIncome > 0 {
		s += fmt.Sprintf(", plus %s of other income from Step 4(a)", money(ws.OtherIncome))
	}
	if ws.Deductions > 0 || ws.Line1g > 0 {
		parts := []string{}
		if ws.Deductions > 0 {
			parts = append(parts, money(ws.Deductions)+" of deductions from Step 4(b)")
		}
		if ws.Line1g > 0 {
			parts = append(parts, money(ws.Line1g)+" (Worksheet 1A line 1g)")
		}
		s += ", minus " + listWords(parts)
	}
	s += fmt.Sprintf(", leaves %s. The %d table gives %s plus %s of the amount over %s: %s for the year, %s a paycheck",
		money(ws.Adjusted), ws.TablesYear, money(ws.Base), rate(ws.Rate), money(ws.Over), money(ws.AnnualTax), money(ws.Tentative))
	if ws.Credits > 0 {
		s += fmt.Sprintf(", minus %s of Step 3 credits", money(ws.Credits))
	}
	if ws.Extra > 0 {
		s += fmt.Sprintf(", plus %s of extra withholding from Step 4(c)", money(ws.Extra))
	}
	return s + fmt.Sprintf(": %s.", money(ws.Withhold))
}

package calc

import (
	"fmt"
	"strings"
	"time"

	"seriextax/internal/taxdata"
)

// scheduleC fills one Schedule C per business (SlotBusinessIncome): income,
// expenses in the form's groups, car and truck expenses at the standard
// mileage rate (or actual costs), business use of the home by the
// simplified method, cost of goods sold, and statutory employee pay. It sets
// r.businessIncome (Schedule 1 line 3, every Schedule C) and
// r.businessEarned (per person, the Schedules C subject to self-employment
// tax), and passes Forms 1099 withholding on to line 25b.
func scheduleC(r *ret) error {
	if err := r.validateSE(); err != nil {
		return err
	}
	am, err := seAmountsFor(r.year)
	if err != nil {
		return &InputError{Field: "year", Msg: err.Error()}
	}
	st := &seState{am: am}
	r.se = st
	se := &r.in.SelfEmployment
	for _, w := range se.Withheld1099 {
		if w.Amount.Cents != 0 {
			label := strings.TrimSpace(w.Form + " box 4")
			if w.Payer != "" {
				label += ", " + w.Payer
			}
			r.withheld1099 = append(r.withheld1099, in(label, w.Amount))
		}
	}
	copies := map[Owner]int{}
	homeArea := map[Owner]*[12]int64{} // simplified-method square feet already used, per person and month
	for i := range se.Businesses {
		b := &se.Businesses[i]
		o := ownerOf(b.Owner)
		sb := &seBusiness{in: b, idx: i, owner: o}
		sb.form = r.formCopy("f1040sc", copies[o], string(o))
		copies[o]++
		r.attach(sb.form)
		r.scheduleCForm(sb, homeArea)
		st.businesses = append(st.businesses, sb)
	}
	var total int64
	for _, b := range st.businesses {
		total += b.profit
		if b.seSubject() {
			r.businessEarned[b.owner] += b.profit
		}
	}
	r.businessIncome = total
	return nil
}

func (r *ret) scheduleCForm(b *seBusiness, homeArea map[Owner]*[12]int64) {
	f, bi, am := b.form, b.in, r.se.am
	ref := func(line string) string { return r.scRef("line " + line) }
	iref := func(what string) string { return r.seInstr("Schedule C", what) }
	name := b.label()

	// Lines A to J.
	r.text(f, "A", bi.Description)
	r.text(f, "B", seDigits(bi.Code))
	r.text(f, "C", bi.Name)
	r.text(f, "D", bi.EIN)
	ad := bi.Address
	if r.y26() {
		r.text(f, "E.street", ad.Street)
		r.text(f, "E.apt", ad.Apt)
		r.text(f, "E.city", ad.City)
		r.text(f, "E.state", ad.State)
		r.text(f, "E.zip", ad.ZIP)
	} else {
		street := ad.Street
		if ad.Apt != "" {
			street += ", " + ad.Apt
		}
		r.text(f, "E.street", street)
		place := ad.City
		if ad.State != "" {
			place = strings.TrimPrefix(place+", "+ad.State, ", ")
		}
		r.text(f, "E.city_state_zip", strings.TrimSpace(place+" "+ad.ZIP))
	}
	switch bi.AccountingMethod {
	case "cash":
		r.check(f, "F.cash", true)
	case "accrual":
		r.check(f, "F.accrual", true)
	case "other":
		r.check(f, "F.other", true)
		r.text(f, "F.other_specify", bi.AccountingMethodOther)
	}
	seYesNo(r, f, "G", bi.MateriallyParticipated)
	r.check(f, "H", bi.StartedThisYear)
	seYesNo(r, f, "I", bi.Payments1099Required)
	if bi.Payments1099Required != nil && *bi.Payments1099Required {
		seYesNo(r, f, "J", bi.Filed1099s)
	}

	// Part I, income.
	var receipts int64
	var recIn []ExplainInput
	for _, x := range bi.Receipts {
		receipts += x.Amount.Cents
		recIn = append(recIn, in(seReceiptLabel(x), x.Amount))
	}
	formula := "Gross receipts: every Form 1099-NEC, 1099-MISC and 1099-K for the business, plus income not on a form."
	if bi.Statutory {
		formula = "Pay as a statutory employee: Form W-2 box 1 (the statutory employee box in box 13 is checked)."
		r.check(f, "1.statutory_employee", true)
	}
	l1 := r.put(f, "1", dollars(receipts), ex("Gross receipts or sales", formula, ref("1"), recIn...))
	l2 := r.putIf(f, "2", bi.Returns, "Returns and allowances", "Refunds and price reductions given to customers.", ref("2"))
	l3 := r.put(f, "3", l1-l2, ex("Gross receipts less returns", "Line 1 less line 2.", ref("3"), ln("Line 1", seLineRef(f, "1"), l1), ln("Line 2", seLineRef(f, "2"), -l2)))
	l4 := r.costOfGoodsSold(b)
	l5 := r.put(f, "5", l3-l4, ex("Gross profit", "Line 3 less line 4.", ref("5"), ln("Line 3", seLineRef(f, "3"), l3), ln("Line 4", seLineRef(f, "4"), -l4)))
	l6 := r.putIf(f, "6", bi.OtherIncome, "Other business income", "Business income not on line 1, such as interest on receivables, scrap sales and fuel tax refunds.", ref("6"))
	b.gross = r.put(f, "7", l5+l6, ex("Gross income", "Add lines 5 and 6.", ref("7"), ln("Line 5", seLineRef(f, "5"), l5), ln("Line 6", seLineRef(f, "6"), l6)))

	// Part II, expenses.
	e := bi.Expenses
	var exp []ExplainInput
	var l28 int64
	add := func(key string, d int64) {
		if d != 0 {
			l28 += d
			exp = append(exp, ln("Line "+key, seLineRef(f, key), d))
		}
	}
	line := func(key string, a Amount, label, formula string) {
		add(key, r.putIf(f, key, a, label, formula, ref(key)))
	}
	line("8", e.Advertising, "Advertising", "Advertising for the business.")
	add("9", r.carAndTruck(b))
	line("10", e.Commissions, "Commissions and fees", "Commissions and fees paid.")
	line("11", e.ContractLabor, "Contract labor", "Payments to people who are not employees.")
	line("12", e.Depletion, "Depletion", "Depletion of natural resources.")
	line("13", e.Depreciation, "Depreciation and section 179 expense", "Figured on Form 4562 and entered.")
	if e.Depreciation.Cents != 0 {
		r.note(NoteUnsupported, "f1040sc", "13", fmt.Sprintf("Depreciation for %s is figured on Form 4562, which SerieX Tax does not prepare. The amount entered is used; attach Form 4562 to the return.", name))
	}
	line("14", e.EmployeeBenefits, "Employee benefit programs", "Benefit programs for employees, other than pension plans (line 19).")
	line("15", e.Insurance, "Insurance (other than health)", "Business insurance premiums, not health insurance.")
	line("16a", e.MortgageInterest, "Mortgage interest", "Interest on business property mortgages paid to banks and others.")
	if r.y26() {
		line("16b", e.VehicleLoanInterest, "Vehicle loan interest", "The business part of interest on loans for business vehicles.")
		line("16c", e.OtherInterest, "Other interest", "Other business interest.")
	} else if c := e.VehicleLoanInterest.Cents + e.OtherInterest.Cents; c != 0 {
		add("16b", r.put(f, "16b", dollars(c), ex("Other interest", "Other business interest, including the business part of vehicle loan interest.", ref("16b"),
			in("Vehicle loan interest", e.VehicleLoanInterest), in("Other interest", e.OtherInterest))))
	}
	line("17", e.Legal, "Legal and professional services", "Fees for lawyers, accountants and other professionals.")
	line("18", e.Office, "Office expense", "Office supplies and postage.")
	line("19", e.PensionPlans, "Pension and profit-sharing plans", "Contributions for employees (your own go on Schedule 1 line 16).")
	line("20a", e.RentVehicles, "Rent or lease of vehicles, machinery and equipment", "Rent and lease payments.")
	line("20b", e.RentProperty, "Rent or lease of other business property", "Rent for offices, stores and other business property.")
	line("21", e.Repairs, "Repairs and maintenance", "Repairs and upkeep of business property.")
	line("22", e.Supplies, "Supplies", "Supplies not counted in cost of goods sold.")
	line("23", e.TaxesLicenses, "Taxes and licenses", "Business taxes, licenses and fees.")
	line("24a", e.Travel, "Travel", "Business travel away from home.")
	if e.Meals.Cents != 0 {
		share := am.MealsShare.Value
		add("24b", r.put(f, "24b", seRateDollars(e.Meals.Cents, share), ex("Deductible meals", fmt.Sprintf("Business meals paid, times %s.", sePct(share)), iref("line 24b"), in("Business meals paid", e.Meals))))
	}
	line("25", e.Utilities, "Utilities", "Utilities for the business.")
	line("26", e.Wages, "Wages", "Wages paid to employees, less employment credits.")
	line("27a", e.EnergyBuildings, "Energy efficient commercial buildings deduction", "Figured on Form 7205 and entered.")
	if e.EnergyBuildings.Cents != 0 {
		r.note(NoteUnsupported, "f1040sc", "27a", "The energy efficient commercial buildings deduction is figured on Form 7205, which SerieX Tax does not prepare. The amount entered is used; attach Form 7205.")
	}
	add("27b", r.otherExpenses(b))
	l28 = r.put(f, "28", l28, ex("Total expenses before business use of the home", "Add lines 8 through 27b.", ref("28"), exp...))
	l29 := r.put(f, "29", b.gross-l28, ex("Tentative profit or loss", "Line 7 less line 28.", ref("29"), ln("Line 7", seLineRef(f, "7"), b.gross), ln("Line 28", seLineRef(f, "28"), -l28)))
	l30 := r.homeOffice(b, l29, homeArea)
	b.profit = r.put(f, "31", l29-l30, ex("Net profit or loss", "Line 29 less line 30.", ref("31"), ln("Line 29", seLineRef(f, "29"), l29), ln("Line 30", seLineRef(f, "30"), -l30)))

	if b.profit < 0 {
		switch bi.AtRisk {
		case "some":
			r.check(f, "32b", true)
			r.note(NoteUnsupported, "f1040sc", "32b", fmt.Sprintf("Some of the money in %s is not at risk, so its loss may be limited by Form 6198, which SerieX Tax does not prepare. The full loss is used.", name))
		default:
			r.check(f, "32a", true)
			if bi.AtRisk == "" {
				r.note(NoteAssumption, "f1040sc", "32a", fmt.Sprintf("%s has a loss; all the money put into it is assumed to be at risk (line 32a).", seCap(name)))
			}
		}
		if bi.MateriallyParticipated != nil && !*bi.MateriallyParticipated {
			r.note(NoteUnsupported, "f1040sc", "G", fmt.Sprintf("You did not materially participate in %s, so its loss may be a passive loss limited by Form 8582, which SerieX Tax does not prepare. The full loss is used.", name))
		}
	}
}

// seReceiptLabel names one receipt in the line 1 explanation.
func seReceiptLabel(x Receipt) string {
	var s string
	switch x.Form {
	case "W-2":
		s = "Form W-2 box 1"
	case "1099-NEC", "1099-MISC", "1099-K":
		s = "Form " + x.Form
	default:
		s = "Income not on a form"
	}
	if x.Payer != "" {
		s += ", " + x.Payer
	}
	return s
}

// sePct writes a rate as a percent: "50%", "92.35%", "2.5%".
func sePct(rt taxdata.Rate) string {
	return strings.TrimSuffix(strings.TrimRight(fmt.Sprintf("%.4f", rt.Float()*100), "0"), ".") + "%"
}

// costOfGoodsSold fills Part III and returns line 42 (line 4).
func (r *ret) costOfGoodsSold(b *seBusiness) int64 {
	inv := b.in.Inventory
	if inv == nil {
		return 0
	}
	f := b.form
	ref := func(line string) string { return r.scRef("line " + line) }
	switch inv.Method {
	case "cost":
		r.check(f, "33a", true)
	case "lower":
		r.check(f, "33b", true)
	case "other":
		r.check(f, "33c", true)
	}
	seYesNo(r, f, "34", inv.ValuationChanged)
	l35 := r.put(f, "35", dollars(inv.Beginning.Cents), ex("Inventory at beginning of year", "Last year's closing inventory.", ref("35"), in("Beginning inventory", inv.Beginning)))
	l36 := r.putIf(f, "36", inv.Purchases, "Purchases", "Purchases less cost of items withdrawn for personal use.", ref("36"))
	l37 := r.putIf(f, "37", inv.Labor, "Cost of labor", "Labor counted in inventory (not paid to yourself).", ref("37"))
	l38 := r.putIf(f, "38", inv.Materials, "Materials and supplies", "Materials and supplies counted in inventory.", ref("38"))
	l39 := r.putIf(f, "39", inv.OtherCosts, "Other costs", "Other costs counted in inventory.", ref("39"))
	l40 := r.put(f, "40", l35+l36+l37+l38+l39, ex("Inventory and costs", "Add lines 35 through 39.", ref("40"),
		ln("Line 35", seLineRef(f, "35"), l35), ln("Line 36", seLineRef(f, "36"), l36), ln("Line 37", seLineRef(f, "37"), l37),
		ln("Line 38", seLineRef(f, "38"), l38), ln("Line 39", seLineRef(f, "39"), l39)))
	l41 := r.put(f, "41", dollars(inv.Ending.Cents), ex("Inventory at end of year", "Closing inventory.", ref("41"), in("Ending inventory", inv.Ending)))
	l42 := r.put(f, "42", l40-l41, ex("Cost of goods sold", "Line 40 less line 41.", ref("42"), ln("Line 40", seLineRef(f, "40"), l40), ln("Line 41", seLineRef(f, "41"), -l41)))
	return r.put(f, "4", l42, ex("Cost of goods sold", "From line 42.", ref("4"), ln("Line 42", seLineRef(f, "42"), l42)))
}

// otherExpenses fills Part V and returns line 48 (line 27b). The form has
// nine rows; more are combined in the last row with an attached statement.
func (r *ret) otherExpenses(b *seBusiness) int64 {
	rows := b.in.OtherExpenses
	if len(rows) == 0 {
		return 0
	}
	f := b.form
	ref := r.scRef("Part V")
	type row struct {
		desc string
		a    Amount
	}
	var out []row
	for _, x := range rows {
		out = append(out, row{x.Description, x.Amount})
	}
	if len(out) > 9 {
		var c int64
		for _, x := range out[8:] {
			c += x.a.Cents
		}
		out = append(out[:8:8], row{fmt.Sprintf("%d other expenses (see attached statement)", len(rows)-8), Cents(c)})
		r.note(NoteAssumption, "f1040sc", "48", fmt.Sprintf("Schedule C Part V has nine rows; the other expenses of %s are combined in the last row and need an attached statement.", b.label()))
	}
	var total int64
	var ins []ExplainInput
	for i, x := range out {
		k := fmt.Sprintf("partV.row%d", i+1)
		r.text(f, k+".description", x.desc)
		d := r.put(f, k+".amount", dollars(x.a.Cents), ex(x.desc, "Amount of this other expense.", ref, in(x.desc, x.a)))
		total += d
		ins = append(ins, ln(x.desc, seLineRef(f, k+".amount"), d))
	}
	r.put(f, "48", total, ex("Total other expenses", "Add the amounts in Part V.", r.scRef("line 48"), ins...))
	return r.put(f, "27b", total, ex("Other expenses", "From line 48.", r.scRef("line 27b"), ln("Line 48", seLineRef(f, "48"), total)))
}

// carAndTruck figures line 9 for the business's vehicles and fills Part IV
// with the first one. Standard mileage: business miles times the rate of
// each period (2026: 72.5 cents to June 30 and 76 cents from July 1), plus
// parking fees and tolls. Actual costs: the business part entered, plus
// parking fees and tolls. Amounts are added in tenths of a cent and the line
// is rounded once.
func (r *ret) carAndTruck(b *seBusiness) int64 {
	vs := b.in.Vehicles
	if len(vs) == 0 {
		return 0
	}
	f := b.form
	periods := r.se.am.MileageRates.Value
	var mills int64 // tenths of a cent
	var ins []ExplainInput
	for i, v := range vs {
		vname := v.Description
		if vname == "" {
			vname = fmt.Sprintf("vehicle %d", i+1)
		}
		if v.Method == "actual" {
			mills += v.ActualExpenses.Cents * 10
			ins = append(ins, in("Actual costs, business part, "+vname, v.ActualExpenses))
		} else if v.BusinessMiles > 0 {
			split := r.splitMiles(v, periods)
			for j, p := range periods {
				m := split[j]
				if m == 0 {
					continue
				}
				amt := p.Rate.Mul(m * 1000) // tenths of a cent
				mills += amt
				label := fmt.Sprintf("%s: %s business miles at %s cents", vname, seCommas(m), seCentsPerMile(p))
				if len(periods) > 1 {
					label += fmt.Sprintf(" (%s to %s)", seShortDate(p.From), seShortDate(p.To))
				}
				ins = append(ins, ExplainInput{Label: label, Cents: (amt + 5) / 10})
			}
		}
		if v.ParkingTolls.Cents != 0 {
			mills += v.ParkingTolls.Cents * 10
			ins = append(ins, in("Parking fees and tolls, "+vname, v.ParkingTolls))
		}
	}
	formula := "Standard mileage rate times business miles (or the business part of actual costs), plus business parking fees and tolls."
	l9 := r.put(f, "9", (mills+500)/1000, ex("Car and truck expenses", formula, r.seInstr("Schedule C", "line 9"), ins...))

	// Part IV, the first vehicle.
	v := vs[0]
	if t, err := time.Parse(time.DateOnly, v.PlacedInService); err == nil {
		r.text(f, "43.month", t.Format("01"))
		r.text(f, "43.day", t.Format("02"))
		r.text(f, "43.year", t.Format("2006"))
	}
	if v.BusinessMiles+v.CommutingMiles+v.OtherMiles > 0 {
		r.text(f, "44a", fmt.Sprint(v.BusinessMiles))
		r.text(f, "44b", fmt.Sprint(v.CommutingMiles))
		r.text(f, "44c", fmt.Sprint(v.OtherMiles))
	}
	seYesNo(r, f, "45", v.AvailableOffDuty)
	seYesNo(r, f, "46", v.AnotherVehicle)
	seYesNo(r, f, "47a", v.Evidence)
	if v.Evidence != nil && *v.Evidence {
		seYesNo(r, f, "47b", v.EvidenceWritten)
	}
	if len(vs) > 1 {
		r.note(NoteAssumption, "f1040sc", "43", fmt.Sprintf("Schedule C Part IV has room for one vehicle; the other vehicles of %s need an attached statement with the same information.", b.label()))
	}
	mileage := 0
	for _, x := range vs {
		if x.Method != "actual" && x.BusinessMiles > 0 {
			mileage++
		}
	}
	if mileage >= 5 {
		r.note(NoteReview, "f1040sc", "9", fmt.Sprintf("%s uses the standard mileage rate for %d vehicles. The rate can't be used for five or more vehicles used at the same time (fleet operations); then actual costs are required.", seCap(b.label()), mileage))
	}
	return l9
}

// splitMiles divides a vehicle's business miles among the mileage rate
// periods. With two periods the later one gets BusinessMilesLate, or, when
// that is not known, its share of the year's days (noted).
func (r *ret) splitMiles(v Vehicle, periods []mileagePeriod) []int64 {
	out := make([]int64, len(periods))
	if len(periods) == 1 {
		out[0] = v.BusinessMiles
		return out
	}
	last := len(periods) - 1
	var late int64
	if v.BusinessMilesLate != nil {
		late = *v.BusinessMilesLate
	} else {
		from, _ := time.Parse(time.DateOnly, periods[last].From)
		start := time.Date(r.year, 1, 1, 0, 0, 0, 0, time.UTC)
		end := time.Date(r.year+1, 1, 1, 0, 0, 0, 0, time.UTC)
		days := int64(end.Sub(from).Hours() / 24)
		year := int64(end.Sub(start).Hours() / 24)
		late = mulFrac(v.BusinessMiles, days, year)
		r.note(NoteAssumption, "f1040sc", "9", fmt.Sprintf("The business mileage rate changed on %s. The miles driven on each side of that date are not known, so they are spread evenly over the year: %s of %s miles at the later rate.", seLongDate(periods[last].From), seCommas(late), seCommas(v.BusinessMiles)))
	}
	out[last] = late
	out[0] = v.BusinessMiles - late
	return out
}

func seCentsPerMile(p mileagePeriod) string {
	return strings.TrimSuffix(strings.TrimRight(fmt.Sprintf("%.1f", p.Rate.Float()*100), "0"), ".")
}

func seShortDate(iso string) string {
	t, err := time.Parse(time.DateOnly, iso)
	if err != nil {
		return iso
	}
	return t.Format("Jan 2")
}

func seLongDate(iso string) string {
	t, err := time.Parse(time.DateOnly, iso)
	if err != nil {
		return iso
	}
	return t.Format("January 2, 2006")
}

func seCommas(n int64) string {
	s := fmt.Sprint(n)
	neg := strings.HasPrefix(s, "-")
	s = strings.TrimPrefix(s, "-")
	var b strings.Builder
	for i, c := range s {
		if i > 0 && (len(s)-i)%3 == 0 {
			b.WriteByte(',')
		}
		b.WriteRune(c)
	}
	if neg {
		return "-" + b.String()
	}
	return b.String()
}

// homeOffice figures line 30 with the Simplified Method Worksheet (2025
// and 2026 Instructions for Schedule C): the allowable square feet (each
// month at most 300 for all of a person's businesses at home, the months
// averaged over 12 for part-year use) times $5, limited to the tentative
// profit (line 29, as all gross income is taken to come from the business
// use of the home).
func (r *ret) homeOffice(b *seBusiness, l29 int64, used map[Owner]*[12]int64) int64 {
	h := b.in.HomeOffice
	if h == nil {
		return 0
	}
	months := h.monthly()
	var widest int64
	for _, v := range months {
		widest = max64(widest, v)
	}
	if widest <= 0 {
		return 0
	}
	f, am := b.form, r.se.am
	wref := r.seInstr("Schedule C", "Simplified Method Worksheet")
	if h.HomeSquareFeet > 0 {
		r.text(f, "30.a", fmt.Sprint(h.HomeSquareFeet))
	}
	shown := h.BusinessSquareFeet
	if shown == 0 {
		shown = widest
	}
	r.text(f, "30.b", fmt.Sprint(shown))
	maxArea := int64(am.HomeOfficeArea.Value)
	u := used[b.owner]
	if u == nil {
		u = &[12]int64{}
		used[b.owner] = u
	}
	var sum int64   // allowable square feet added over the months
	uniform := true // the same area all year, not cut by another business
	for i, v := range months {
		a := min64(v, max0(maxArea-u[i]))
		if v != months[0] || a != min64(v, maxArea) {
			uniform = false
		}
		u[i] += a
		sum += a
	}
	l1 := r.put(f, "ws.som.1", max0(l29), ex("Gross income limitation", "Schedule C line 29, the tentative profit (all gross income is taken to come from the business use of the home).", wref, ln("Line 29", seLineRef(f, "29"), l29)))
	formula := fmt.Sprintf("The square feet used for business, at most %d for all businesses in the home.", maxArea)
	if !uniform {
		formula = fmt.Sprintf("The average monthly allowable square footage: each month's square feet used for business (at most %d, and 0 for a month with less than 15 days of use), added (%s) and divided by 12.", maxArea, seCommas(sum))
	}
	l4Formula := "Line 2 times line 3c."
	if sum%12 != 0 {
		// The average is not a whole number of square feet: line 2 shows it
		// rounded, and line 4 uses it as figured.
		exact := taxdata.MulDiv(sum, 100, 12)
		avg := fmt.Sprintf("%s.%02d", seCommas(exact/100), exact%100)
		formula += " That is " + avg + " square feet, shown rounded to whole square feet."
		l4Formula = "Line 2 before rounding (" + avg + " square feet) times line 3c."
	}
	l2 := r.put(f, "ws.som.2", mulFrac(sum, 1, 12), ex("Allowable square footage", formula, wref))
	rateD := usd(am.HomeOfficeRate.Value)
	l3c := r.put(f, "ws.som.3c", rateD, ex("Rate per square foot", fmt.Sprintf("%s (line 3a) times 1.0 (line 3b; daycare use is not covered).", seUSD(rateD)), wref))
	l4 := r.put(f, "ws.som.4", mulFrac(sum, rateD, 12), ex("Simplified method amount", l4Formula, wref, ln("Line 2", seLineRef(f, "ws.som.2"), l2), ln("Line 3c", seLineRef(f, "ws.som.3c"), l3c)))
	l5 := max0(min64(l1, l4))
	r.put(f, "ws.som.5", l5, ex("Allowable expenses using the simplified method", "The smaller of line 1 or line 4; not below zero.", wref, ln("Line 1", seLineRef(f, "ws.som.1"), l1), ln("Line 4", seLineRef(f, "ws.som.4"), l4)))
	if l5 < l4 {
		r.note(NoteLimit, "f1040sc", "30", fmt.Sprintf("Business use of the home for %s is limited to the business's tentative profit: %s of the %s figured is lost (the simplified method has no carryover).", b.label(), seUSD(l4-l5), seUSD(l4)))
	}
	return r.put(f, "30", l5, ex("Expenses for business use of the home", "Simplified Method Worksheet line 5.", r.scRef("line 30"), ln("Worksheet line 5", seLineRef(f, "ws.som.5"), l5)))
}

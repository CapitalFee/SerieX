package strategytools

import (
	"fmt"
	"math"
)

// First-year GDS comparison using exact declining-balance formulas before rounding.
// All components must share the building's service date and rental-use percentage.
func rental(r Report, year int, in Input) (Report, error) {
	v := in.Values
	if v["use"] == "Personal residence only" {
		r.line("Personal use produces no rental depreciation.")
		r.Steps = []string{"Keep your home’s purchase and improvement records. If a part is later placed in qualifying income-producing use, establish its basis and service date then."}
		return r, nil
	}
	if v["use"] != "Residential rental under GDS" {
		return r, fmt.Errorf("Confirm residential rental treatment under GDS. Transient lodging, ADS and unresolved mixed use need a separate classification.")
	}
	cost, land := cents(v, "cost"), cents(v, "land")
	if cost <= land || num(v, "share") <= 0 {
		return r, fmt.Errorf("Enter positive rental use and adjusted basis greater than land.")
	}
	basis := cost - land
	placed := day(v["placed"])
	share := num(v, "share") / 100
	if v["history"] == "Converted from personal use" {
		if v["fmv"] == "" || cents(v, "fmv") == 0 {
			return r, fmt.Errorf("Enter the depreciable property’s fair value at conversion, excluding land.")
		}
		basis = min(basis, cents(v, "fmv"))
	}
	r.line("Property %s. Adjusted basis %s, including land %s. Depreciable basis before rental-use allocation %s. Rental-use share %.2f%%.", v["property"], money(cost), money(land), money(basis), share*100)
	r.line("Basis evidence: %s. Preparation and allocation method: %s.", v["basisSource"], v["method"])
	var allocated int64
	for _, row := range in.Rows {
		allocated += cents(row, "cost")
	}
	if allocated > basis {
		return r, fmt.Errorf("Component allocations %s exceed depreciable basis %s. Reconcile to the supported property basis.", money(allocated), money(basis))
	}
	remaining := basis - allocated
	r.line("Component allocation %s plus residual building %s reconciles to %s.", money(allocated), money(remaining), money(basis))
	r.Steps = []string{"Attach acquisition and improvement records, land valuation, dated photographs, floor plans and the cost derivation. Record quantities, labor, indirect costs and the legal rationale for each classification. Retain evidence for the residual building too.", "Review asset lives, business use and GDS eligibility. Apply any election out of bonus depreciation to the entire applicable class of eligible property. The greater-than-40% last-quarter test depends on all applicable property placed in service during the tax year. Land and ordinary building structure stay outside the short-life pools.", "Use a qualified preparer or cost segregation specialist for disputed classifications, engineering estimates, an existing depreciation method, or a formal study. Review passive-loss, at-risk and recapture consequences before entering figures on Form 4562 and Schedule E."}
	if placed.Year() > year || (v["history"] == "Already depreciated in an earlier year" && placed.Year() >= year) {
		return r, fmt.Errorf("The service year must match the worksheet year for a new rental, or be earlier for an existing rental.")
	}
	if v["history"] == "Already depreciated in an earlier year" || placed.Year() < year {
		r.line("Existing rental. Reconcile this component inventory to accumulated depreciation. A look-back study may require Form 3115 and a section 481(a) adjustment. No current-year catch-up amount has been calculated.")
		return r, nil
	}
	if placed.Year() != year {
		return r, fmt.Errorf("Use the tax year the rental was placed in service for a first-year comparison.")
	}
	if len(in.Rows) == 0 {
		return r, fmt.Errorf("Add a supported component to compare first-year depreciation.")
	}
	if v["convention"] == "Undetermined" {
		return r, fmt.Errorf("Resolve the half-year or mid-quarter convention before comparing deductions.")
	}
	bonus := v["bonus"] == "Verified 100% bonus on designated rows"
	if bonus && (v["acquired"] == "" || v["acquired"] < "2025-01-20" || v["acquired"] > v["placed"] || v["history"] != "Purchased for rental") {
		return r, fmt.Errorf("This bonus illustration requires qualifying rental property acquired after January 19, 2025 and by its service date. Review conversion or transition rules separately.")
	}
	buildingRate := (12.5 - float64(placed.Month())) / (27.5 * 12)
	baseline := int64(math.Round(float64(basis) * share * buildingRate))
	revised := int64(math.Round(float64(remaining) * share * buildingRate))
	r.line("Residual building, 27.5-year straight line with the mid-month convention: %s in %d.", money(revised), year)
	for _, row := range in.Rows {
		var life, db float64
		switch row["class"] {
		case "5 years":
			life, db = 5, 2
		case "7 years":
			life, db = 7, 2
		case "15 years":
			life, db = 15, 1.5
		}
		fraction := 0.5
		if v["convention"] == "Mid-quarter" {
			quarter := (int(placed.Month()) - 1) / 3
			fraction = (10.5 - float64(3*quarter)) / 12
		}
		rate := db / life * fraction
		if row["bonus"] == "Verified eligible" && bonus {
			rate = 1
		}
		a := int64(math.Round(float64(cents(row, "cost")) * share * rate))
		revised += a
		r.line("%s · %s · first-year depreciation %s at %.4f%%.", row["asset"], row["class"], money(a), 100*rate)
	}
	delta := revised - baseline
	r.Metrics = []Metric{{"Building only", money(baseline)}, {"With cost segregation", money(revised)}, {"Additional depreciation", money(delta)}}
	r.line("First-year building-only baseline %s. Component method %s. Additional depreciation %s.", money(baseline), money(revised), money(delta))
	if v["usable"] == "Verified currently usable" && v["rate"] != "" {
		taxEffect := money(int64(math.Round(float64(delta) * num(v, "rate") / 100)))
		r.Metrics = append(r.Metrics, Metric{"Illustrative tax reduction", taxEffect})
		r.line("Illustrative current federal tax reduction at %.2f%%: %s. This uses the entered marginal rate and assumes the entire incremental deduction is usable.", num(v, "rate"), taxEffect)
	} else {
		r.line("Current tax savings require a usable deduction and a marginal rate. Suspended losses can defer the benefit.")
	}
	r.line("The baseline assumes all depreciable costs would otherwise remain in the building. Exclude deductions already accounted for when assessing the incremental benefit. Accelerating basis recovery changes its timing. Later deductions decrease and a sale can trigger recapture. This first-year illustration assumes a full calendar tax year, continuing ownership and uniform rental use.")
	return r, nil
}

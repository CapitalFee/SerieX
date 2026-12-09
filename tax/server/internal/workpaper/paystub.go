package workpaper

import (
	"fmt"

	"seriextax/internal/model"
	"seriextax/internal/withholding"
)

// ProjectPayStub projects a household-file pay stub to December 31 with the
// payroll method of internal/withholding: the paychecks left with their dates,
// the W-2 boxes, and the Form W-4 settings that reproduce the stub's federal
// tax. plan is the workplace plan of the stub's retirement money ("401k",
// "403b" or "457b"; "" means a 401(k)), status the return's filing status.
func ProjectPayStub(s model.PayStub, plan, status string) (*withholding.Projection, error) {
	in := withholding.Input{
		PayStub: withholding.PayStub{
			PayDate: s.PayDate, Frequency: s.Frequency,
			YTDGross: int64(s.YTDGross), YTDFederalTax: int64(s.YTDFederalTax),
			YTDSocialSecurityTax: int64(s.YTDSocialSecurityTax), YTDMedicareTax: int64(s.YTDMedicareTax),
			YTDRetirement: int64(s.YTDRetirement), YTDRoth: int64(s.YTDRoth),
			YTDBenefits: int64(s.YTDBenefits), YTDHSA: int64(s.YTDHSA),
			TakeHome: int64(s.TakeHome), PaychecksSoFar: s.PaychecksSoFar, PaychecksLeft: s.PaychecksLeft,
		},
		RetirementPlan: plan,
		FilingStatus:   status,
	}
	return withholding.Project(in)
}

// PayStubEstimate is a W-2 estimated from a pay stub (dialog D3, "Estimate
// this W-2 from a pay stub"): the boxes to save on the W-2, ready to store as
// its body with status "estimate", and the projection behind them.
type PayStubEstimate struct {
	W2         model.FormW2
	Projection *withholding.Projection
	// Words is the projected W-2 in one line, as the dialog shows it:
	// "Projected W-2: box 1 ≈ 152,000 · box 2 ≈ 24,300 · box 3 ≈ 162,000 · code D ≈ 10,000".
	Words string
}

// EstimateFromPayStub projects a pay stub for the tax year and returns the
// W-2 boxes it gives. The employer's name and number, box 13 and the states of
// an existing W-2 (base, may be nil) are kept; the amounts are replaced.
func EstimateFromPayStub(year int, stub model.PayStub, plan, status, today string, base *model.FormW2) (*PayStubEstimate, error) {
	proj, err := ProjectPayStub(stub, plan, status)
	if err != nil {
		return nil, err
	}
	if proj.Year != year {
		return nil, &withholding.InputError{Field: "payDate", Message: fmt.Sprintf("The pay stub must be from %d to estimate the %d W-2.", year, year)}
	}
	var w model.FormW2
	if base != nil {
		w = *base
	}
	s := stub
	w.Status = model.StatusEstimate
	asOf := stub.PayDate
	if today != "" && asOf == "" {
		asOf = today
	}
	w.Estimate = &model.Estimate{Method: "payStub", AsOf: asOf}
	w.PayStub = &s
	p := proj.W2
	w.Wages, w.FederalWithheld = model.Cents(p.Box1), model.Cents(p.Box2)
	w.SocialSecurityWages, w.SocialSecurityTax = model.Cents(p.Box3), model.Cents(p.Box4)
	w.MedicareWages, w.MedicareTax = model.Cents(p.Box5), model.Cents(p.Box6)
	w.DependentCare = model.Cents(p.Box10)
	// The projection gives the codes it knows (retirement money and the HSA);
	// other codes of an earlier version of the W-2 stay as they were.
	projected := map[string]bool{}
	var codes []model.W2Code
	for _, c := range p.Box12 {
		projected[c.Code] = true
		codes = append(codes, model.W2Code{Code: c.Code, Amount: model.Cents(c.Amount)})
	}
	for _, c := range w.Codes {
		if !projected[c.Code] && !isProjectedCode(c.Code) {
			codes = append(codes, c)
		}
	}
	w.Codes = codes
	if w.Codes == nil {
		w.Codes = []model.W2Code{}
	}
	words := fmt.Sprintf("Projected W-2: box 1 ≈ %s · box 2 ≈ %s · box 3 ≈ %s", plain(p.Box1), plain(p.Box2), plain(p.Box3))
	for _, c := range p.Box12 {
		words += fmt.Sprintf(" · code %s ≈ %s", c.Code, plain(c.Amount))
	}
	return &PayStubEstimate{W2: w, Projection: proj, Words: words}, nil
}

// isProjectedCode reports the box 12 codes a pay stub projection decides.
func isProjectedCode(code string) bool {
	switch code {
	case "D", "E", "G", "AA", "BB", "EE", "W":
		return true
	}
	return false
}

// plain writes whole dollars with commas and no sign: 152,000.
func plain(cents int64) string { return money(cents)[1:] }

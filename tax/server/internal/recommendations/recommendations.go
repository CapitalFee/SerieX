// Package recommendations selects planning topics from the base household return
// and optional, year-specific answers. It never changes a tax input.
package recommendations

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"seriextax/internal/engine"
	"seriextax/internal/model"
	"seriextax/internal/store"
	"seriextax/internal/techniques"
)

type Question struct {
	ID       string   `json:"id"`
	Label    string   `json:"label"`
	Choices  []string `json:"choices"`
	Answer   string   `json:"answer,omitempty"`
	Activity bool     `json:"activity,omitempty"`
}
type Match struct {
	ID       string           `json:"id"`
	Reason   string           `json:"reason"`
	Next     string           `json:"next"`
	Topic    techniques.Topic `json:"topic"`
	priority int
}
type Result struct {
	Year       int        `json:"year"`
	Historical bool       `json:"historical"`
	Matches    []Match    `json:"matches"`
	Questions  []Question `json:"questions"`
}

func ForYear(ctx context.Context, e *engine.Engine, h *store.Household, year int) (Result, error) {
	run, err := e.Prepare(ctx, h, year, nil)
	if err != nil {
		return Result{}, err
	}
	a, err := h.PlanningAnswers(ctx, year)
	if err != nil {
		return Result{}, err
	}
	return Evaluate(run, a), nil
}

type advisor struct {
	Result
	answers map[string]string
	topics  map[string]techniques.Topic
}

func (a *advisor) match(level int, id, title, reason, next string) {
	a.Matches = append(a.Matches, Match{ID: id, Topic: a.topics[title], Reason: reason, Next: next, priority: level})
}

func (a *advisor) ask(id, label string, choices ...string) string {
	answer := a.answers[id]
	if !slices.Contains(choices, answer) {
		answer = ""
	}
	a.Questions = append(a.Questions, Question{ID: id, Label: label, Choices: choices, Answer: answer})
	return answer
}

func (a *advisor) activity(id, label string) bool {
	answer := a.ask(id, label, "Yes")
	a.Questions[len(a.Questions)-1].Activity = true
	return answer == "Yes"
}

func Evaluate(run *engine.Run, answers map[string]string) Result {
	a := advisor{Result: Result{Year: run.Year, Historical: run.Today.Year() > run.Year || run.Result.Filed != "", Matches: []Match{}, Questions: []Question{}}, topics: map[string]techniques.Topic{}, answers: answers}
	if run.Kind == store.KindPrior {
		return a.Result
	}
	for _, t := range techniques.Search("") {
		a.topics[t.Title] = t
	}
	a.reconcile(run)
	if !a.Historical {
		var rentPayment, royalty, contractPay, mortgage, tuition bool
		for _, doc := range run.Data.Documents {
			switch v := doc.Data.(type) {
			case *model.Form1099MISC:
				rentPayment = rentPayment || v.Rents > 0
				royalty = royalty || v.Royalties > 0
			case *model.Form1099NEC:
				contractPay = contractPay || v.Compensation > 0
			}
			mortgage = mortgage || doc.Kind == model.Kind1098
			tuition = tuition || doc.Kind == model.Kind1098T
		}

		a.business(run, contractPay)
		a.property(rentPayment, mortgage, royalty)
		a.investmentsAndGiving(run)
		a.incomeAndBenefits(run, tuition)
	}
	slices.SortStableFunc(a.Matches, func(x, y Match) int { return cmp.Compare(y.priority, x.priority) })
	return a.Result
}

// Reconciliation also applies after a year ends or a return is marked filed.
func (a *advisor) reconcile(run *engine.Run) {
	totals := run.Result.Totals
	var wash, homeSale bool
	for _, sale := range run.Input.Sales {
		wash = wash || strings.Contains(sale.AdjustmentCode, "W") || (sale.Form1099 == "B" && sale.Basis.Cents > sale.Proceeds.Cents)
		homeSale = homeSale || strings.Contains(sale.AdjustmentCode, "H")
	}
	if wash {
		a.match(2, "wash", "Wash sales and replacement shares", "The return includes a loss sale or a wash-sale adjustment.", "Check purchases across accounts, spouses and reinvestment dates and reconcile the broker’s adjustments.")
	}
	if homeSale {
		a.match(2, "home-sale", "Sale of a home or installment sale", "A reported sale uses the Form 8949 main-home exclusion code.", "Check ownership and residence dates, prior exclusions and business-use depreciation against the closing records.")
	}
	for _, dividend := range run.Input.Dividends {
		if dividend.Section1202.Cents > 0 {
			a.match(2, "small-business-stock", "Worthless shares, startup stock and options", "A dividend statement reports section 1202 gain.", "Review the issuer's supplemental statement and applicable holding periods before claiming an exclusion.")
			break
		}
	}
	for _, gift := range run.Data.Sections.Charity.Gifts {
		if gift.DonorAdvisedFund {
			a.match(2, "daf-records", "Use a donor-advised fund", "A contribution is marked as a gift to a donor-advised fund.", "Confirm the sponsor's acknowledgment and transfer date. A later grant by the sponsor creates no second personal deduction.")
			break
		}
	}
	if totals.Owed > 0 || totals.Estimated > 0 {
		a.match(2, "payments", "Withholding, estimates and uneven income", fmt.Sprintf("The current calculation shows $%d owed and $%d in estimated payments.", totals.Owed, totals.Estimated), "Reconcile payments and withholding against payment confirmations and review installments and the applicable safe harbor.")
	}

	if a.Historical && len(run.Data.Sections.Charity.Gifts) > 0 {
		a.match(2, "gift-records", "Cash gifts and bunching donations", "The closed year's records contain charitable gifts.", "Match actual gifts to receipts, acknowledgments and any benefits received during the year.")
	}
}

func profitableScheduleC(run *engine.Run) bool {
	for _, f := range run.Calc.Forms {
		if f.ID == "f1040sc" && f.Lines["31"] > 0 {
			return true
		}
	}
	return false
}

func (a *advisor) business(run *engine.Run, contractPay bool) {
	d := run.Data.Sections
	in := run.Input
	totals := run.Result.Totals
	var business, hasOffice, hasMiles, hasStaff bool
	for _, b := range d.Business.Businesses {
		if b.StatutoryEmployee {
			continue
		}
		business = true
		hasMiles = hasMiles || len(b.Vehicles) > 0
		hasOffice = hasOffice || b.HomeOffice != nil
		hasStaff = hasStaff || b.Expenses.Wages > 0
	}
	entity := ""
	if !business {
		business = a.activity("activity-business", "I operate a business this year")
		if business {
			entity = a.ask("business-type", "How is this business currently taxed?", "Sole proprietorship", "Partnership", "S corporation", "C corporation", "Unsure")
		}
	}
	hasChild := false
	for _, person := range run.Data.People.Dependents {
		switch person.Relationship {
		case "son", "daughter", "stepson", "stepdaughter":
			hasChild = true
		}
	}
	if contractPay && !business {
		a.match(2, "contract", "Who earns the income when a business incorporates?", "A Form 1099-NEC records nonemployee compensation and no operating business has been identified.", "Confirm who contracted for and performed the work. Add the business activity if you actually operate one.")
	}
	if business {
		familyPrompt := "Does a relative perform, or have a real opportunity to perform, paid work for this business?"
		if hasChild {
			familyPrompt = "Your profile lists a child. Who has a genuine paid role in the business this year?"
		}
		role := a.ask("family-role", familyPrompt, "My child", "My parent or grandparent", "My spouse", "No family role")
		switch {
		case role == "My child":
			a.match(3, "family-child", "Pay relatives who work in the business", "You identified a real business role for your child.", "Document duties, hours and comparable pay. Compare the employer’s return and the child’s own taxes.")
		case role == "My parent or grandparent" || role == "My spouse":
			a.match(3, "family-adult", "Hire a parent, grandparent or spouse", "You identified a paid business role for a relative: "+role+".", "Identify the employee’s relationship to the actual employer and check payroll treatment.")
		case role == "" && hasChild:
			a.match(1, "family-child", "Pay relatives who work in the business", "Your profile lists a child and an operating business. Their employment has not been established.", "Explore this only if the business has age-appropriate work it needs someone to do.")
		}
		if entity == "C corporation" {
			a.match(2, "owner-pay", "Pay a corporate owner and plan for an exit", "You identified an operating C corporation.", "Check owner compensation, reimbursements and the tax cost of taking cash out.")
		} else {
			retain := a.ask("profit-use", "How would you use profits from future contracts?", "Retain profits for business expansion", "Take most cash home", "Keep the current structure")
			if retain == "Retain profits for business expansion" || retain == "Take most cash home" {
				a.match(3, "corporation", "Compare C corporation salary, dividends and reinvestment", "You identified an operating business and chose: "+retain+".", "Compare cash to the owner now and after a full dividend payout, including reasonable salary and payroll costs.")
				route := a.ask("entity-move", "Is a specific change to C corporation taxation under consideration?", "New corporation", "LLC classification election", "End an S election", "Comparison only")
				if route != "" && route != "Comparison only" {
					a.match(3, "transition", "Move an operating business to C corporation taxation", "You are considering: "+route+".", "Prepare an effective-date checklist and reconcile contracts, basis, debt and opening balances.")
				}
			} else if retain == "" && profitableScheduleC(run) && totals.Bracket.Rate >= .24 && totals.TaxableIncome > 0 {
				a.match(1, "corporation", "Compare C corporation salary, dividends and reinvestment", fmt.Sprintf("Schedule C shows a profit and the return places the last dollar of ordinary income in the %.0f%% bracket.", totals.Bracket.Rate*100), "Check how much profit actually stays in the business before comparing structures.")
			}
		}
		if entity == "S corporation" {
			a.match(2, "s-corp-pay", "S corporation pay and accountable reimbursements", "You identified an operating S corporation.", "Review shareholder services, market compensation and employee reimbursements.")
		}
		if hasStaff {
			a.match(2, "accountable", "Reimburse employees under an accountable plan", "An operating business has recorded wage expense.", "If employees incur business expenses, review the employer’s reimbursement policy and keep expense reports.")
		}
		if hasOffice {
			a.match(2, "office", "Home office, mileage and expense timing", "A business has a home-office entry.", "Compare the qualifying area, use and supported expenses with the worksheet.")
		}
		if hasMiles {
			a.match(2, "mileage", "Home office, mileage and expense timing", "A business has a vehicle record.", "Reconcile business trips, annual mileage and the chosen expense method.")
		}
		asset := a.ask("software", "Did the business acquire a separate software license this year?", "Purchased a license", "Subscriptions only", "No software purchases")
		if asset == "Purchased a license" {
			a.match(3, "software", "Software licenses, subscriptions and development", "You reported buying a separate license for the business.", "Document the service date and business use. Compare recovery methods.")
		}
		if len(in.SelfEmployment.Businesses) > 0 {
			a.match(1, "business-retirement", "IRA and self-employed retirement contributions", "The return includes self-employment activity.", "Check net earnings, existing plan contributions and whether employees must be covered before projecting a contribution.")
		}
	}
}

func (a *advisor) property(rentPayment, mortgage, royalty bool) {
	rentalLead := ""
	if rentPayment {
		rentalLead = "A Form 1099-MISC reports rent."
	} else if mortgage {
		rentalLead = "The file contains a mortgage statement."
	}
	if rentalLead == "" && a.activity("activity-property", "I own property used to produce rental income") {
		rentalLead = "You reported owning rental property."
	}
	if rentalLead != "" {
		use := a.ask("property-use", rentalLead+" How was the property used?", "Residential rental", "Mixed personal and rental use", "Other rental or property", "Personal use only")
		if use == "Residential rental" || use == "Mixed personal and rental use" {
			service := a.ask("rental-service", "When did the home first become available to rent?", "This tax year", "An earlier year", "Still preparing it")
			if service != "Still preparing it" {
				next := "Establish the service date, land allocation and rental use before estimating depreciation."
				if service == "This tax year" {
					next = "Build a supported component inventory and compare first-year depreciation."
				}
				if service == "An earlier year" {
					next = "Reconcile prior depreciation and review whether a change of accounting method is needed."
				}
				a.match(3, "rental", "Rental depreciation, cost segregation and passive losses", rentalLead+" You reported "+strings.ToLower(use)+".", next)
			}
			if a.ask("rental-exit", "Are you considering an exchange of this investment property?", "Considering a replacement property", "Keeping the property") == "Considering a replacement property" {
				a.match(3, "exchange", "Exchange investment real estate", "You identified a rental and a possible replacement property.", "Review eligibility, the intermediary and the identification and completion deadlines before closing.")
			}
		} else if use == "" && rentPayment {
			a.match(1, "rental-class", "Rental depreciation, cost segregation and passive losses", rentalLead+" The kind of property is unconfirmed.", "Identify the property and its personal or business use before allocating depreciation.")
		}
	}
	resourceLead := "You reported an oil or gas investment."
	if royalty {
		resourceLead = "A Form 1099-MISC shows royalty income."
	}
	if royalty || a.activity("activity-minerals", "I hold a direct oil or gas investment") {
		switch a.ask("resource-interest", resourceLead+" Which interest do you hold?", "Mineral royalty", "Direct operating working interest", "Other royalties or investment") {
		case "Direct operating working interest":
			a.match(3, "drilling", "Oil and gas working interests, royalties and drilling costs", resourceLead+" You identified a direct working interest.", "Reconcile the operator statement, liability structure, basis and reviewed drilling costs before modeling the deduction.")
		case "Mineral royalty":
			a.match(2, "depletion", "Oil and gas working interests, royalties and drilling costs", resourceLead+" You identified a mineral royalty.", "Review gross royalty income, production and the depletion calculation. Direct drilling deductions require a qualifying operating interest.")
		}
	}
}

func (a *advisor) investmentsAndGiving(run *engine.Run) {
	d := run.Data.Sections
	in := run.Input
	totals := run.Result.Totals
	giving := len(d.Charity.Gifts) > 0 || d.Planning.PlannedGifts > 0
	if !giving {
		giving = a.activity("activity-giving", "I plan to give to charity this year")
	}
	loss, gain := false, false
	for _, lot := range d.Planning.Investments {
		loss = loss || lot.Value < lot.CostBasis
		gain = gain || lot.Term == "long" && lot.Value > lot.CostBasis
	}
	if loss && a.ask("loss-sale", "Your recorded holdings include a loss. Would selling fit your investment plan?", "Would consider selling", "Keeping these positions") != "Keeping these positions" {
		a.match(2, "loss", "Harvest stock losses and choose tax lots", "A recorded planning holding is worth less than its cost basis.", "Identify the specific taxable lot, current gains and replacement purchases before modeling a sale.")
	}
	if gain && totals.Bracket.PreferentialIncome > 0 && totals.Bracket.CapitalGainRate == 0 {
		a.match(2, "gain", "Harvest gains in a low-income year", "The return places existing preferential income in the 0% federal band and a long-term holding has an unrealized gain.", "Model a specific lot to see how much gain fits before the rate or a credit changes.")
	}
	if in.CapitalGains.ShortTermCarryover.Cents > 0 || in.CapitalGains.LongTermCarryover.Cents > 0 {
		a.match(2, "carry", "Harvest stock losses and choose tax lots", "Prior-year details include a capital loss carryover.", "Apply existing losses in the comparison before deciding whether to sell another lot.")
	}
	if giving {
		a.match(1, "gifts", "Cash gifts and bunching donations", "This household recorded gifts or indicated a giving plan.", "Compare giving in one year with splitting gifts across two, and retain acknowledgments.")
		if gain {
			a.match(2, "appreciated", "Donate appreciated stock or goods", "The file combines charitable giving with a long-term holding worth more than its recorded basis.", "Compare an in-kind gift with a cash gift and verify valuation and holding period.")
		}
		channel := a.ask("giving-method", "How involved do you want to be in directing these charitable gifts?", "Direct gifts", "Recommend grants over time", "Operate a grantmaking charity")
		if channel == "Direct gifts" && len(run.Data.People.Dependents) > 0 && a.ask("gift-benefit", "Did a school or club payment reduce your own family’s fees or include tickets or other benefits?", "Received a benefit", "Unrestricted gifts only") == "Received a benefit" {
			a.match(3, "gift-benefit", "Booster clubs, event tickets and gifts tied to a person", "You identified a payment tied to family costs or benefits.", "Separate fees and the fair value of benefits from any qualifying gift. Check the organization's acknowledgment.")
		}
		if channel == "Recommend grants over time" {
			a.match(3, "daf", "Use a donor-advised fund", "You want to recommend grants over time.", "Compare sponsor costs, transfer dates, deduction limits and control of the donated assets.")
		}
		if channel == "Operate a grantmaking charity" {
			a.match(3, "foundation", "Form and fund a family foundation", "You said you want to operate a grantmaking charity.", "Review governance, grant obligations, self-dealing restrictions and operating costs.")
		}
		iraOwners := map[string]bool{}
		for _, b := range d.Planning.RetirementBalances {
			if b.Kind == "traditionalIra" && b.Balance > 0 {
				iraOwners[b.Person] = true
			}
		}
		for _, dist := range in.Retirement {
			if dist.IRA && dist.Gross.Cents > 0 {
				iraOwners[string(dist.Owner)] = true
			}
		}
		for _, who := range []string{"taxpayer", "spouse"} {
			if !iraOwners[who] {
				continue
			}
			person := &in.Taxpayer
			if who == "spouse" {
				person = in.Spouse
			}
			if person == nil {
				continue
			}
			birth, err := time.Parse(time.DateOnly, person.BirthDate)
			if err == nil && birth.AddDate(70, 6, 0).Year() <= run.Year {
				a.match(2, "qcd", "Give directly from an IRA", "The same filer has an IRA record and reaches age 70½ by year end, and the household has charitable plans.", "Verify age on the payment date, the account and recipient, then arrange a direct custodian transfer.")
				break
			}
		}
	}
}

func (a *advisor) incomeAndBenefits(run *engine.Run, tuition bool) {
	d := run.Data.Sections
	in := run.Input
	totals := run.Result.Totals
	if len(in.W2s) > 0 {
		payrollRet := false
		for _, w := range in.W2s {
			payrollRet = payrollRet || w.RetirementPlan
		}
		if payrollRet || a.ask("work-plan", "Your file has W-2 pay. Did an employer offer a retirement plan this year?", "Workplace plan available", "No workplace plan") == "Workplace plan available" {
			a.match(1, "work-plan", "Workplace retirement, Roth contributions and conversions", "W-2 wages and workplace-plan coverage were recorded or confirmed.", "Review remaining eligible paychecks and contributions across employers before changing deferrals.")
		}
	}
	if len(d.HSA.People) > 0 {
		a.match(2, "hsa", "HSA and dependent care elections", "The file contains HSA coverage or contribution details.", "Check eligible months, Medicare and employer contributions before adding funds.")
	}
	if len(d.Childcare.Persons) > 0 || len(d.Childcare.Providers) > 0 {
		a.match(2, "care", "HSA and dependent care elections", "Dependent-care people or providers are recorded.", "Compare eligible care costs with employer benefits and amounts already used for a credit.")
	}
	if tuition || len(d.Education.Students) > 0 {
		a.match(2, "education", "Education, business-income deduction and other what-ifs", "The household has tuition or student records.", "Reconcile tuition, tax-free aid and education distributions before allocating expenses to a credit.")
	}
	if s := run.Result.Separate; s != nil && s.Difference < 0 {
		a.match(2, "filing-status", "Filing status, itemizing and medical expenses", s.Words, "Check ownership, deductions and community-property rules before choosing a filing status.")
	}
	if d.Itemized.MedicalExpenses+d.Itemized.MedicalInsurance > 0 && totals.Itemized > 0 && totals.Standard > 0 && totals.Itemized <= totals.Standard && totals.Standard-totals.Itemized <= totals.Standard/10 {
		a.match(2, "itemize", "Filing status, itemizing and medical expenses", fmt.Sprintf("Medical costs are recorded and calculated itemized deductions are $%d below the standard deduction.", totals.Standard-totals.Itemized), "Review qualified unreimbursed expenses and compare years before changing when you pay.")
	}
	for _, balance := range d.Planning.RetirementBalances {
		if balance.Kind != "traditionalIra" || balance.Balance <= 0 {
			continue
		}
		for _, prior := range run.Result.LastYear.Rows {
			if prior.ID == "agi" && prior.Known && prior.Amount > totals.AGI && totals.AGI > 0 && totals.Bracket.Room > 0 {
				a.match(2, "roth", "Workplace retirement, Roth contributions and conversions", fmt.Sprintf("A traditional IRA has a recorded balance and projected adjusted gross income is below last year's $%d.", prior.Amount), "Compare a partial Roth conversion with leaving the balance alone. Check IRA basis, required distributions, credits and Medicare premiums.")
				break
			}
		}
		break
	}
}

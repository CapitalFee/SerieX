package strategytools

import (
	"fmt"
	"math"
	"strconv"
	"time"
)

func num(v map[string]string, k string) float64 { x, _ := strconv.ParseFloat(v[k], 64); return x }
func cents(v map[string]string, k string) int64 { return int64(math.Round(num(v, k) * 100)) }
func money(c int64) string {
	if c < 0 {
		return "-" + money(-c)
	}
	dollars := strconv.FormatInt(c/100, 10)
	for i := len(dollars) - 3; i > 0; i -= 3 {
		dollars = dollars[:i] + "," + dollars[i:]
	}
	return fmt.Sprintf("$%s.%02d", dollars, c%100)
}
func day(s string) time.Time  { t, _ := time.Parse(time.DateOnly, s); return t }
func date(t time.Time) string { return t.Format(time.DateOnly) }
func (r *Report) line(format string, args ...any) {
	r.Lines = append(r.Lines, fmt.Sprintf(format, args...))
}

func Generate(id string, year int, in Input) (Report, error) {
	r := Report{}
	if err := Validate(id, in, true); err != nil {
		return r, err
	}
	t := Find(id)
	v := in.Values
	r.Title = t.Title
	r.Sources = t.Sources
	if len(t.Columns) > 0 && len(in.Rows) == 0 && id != "payments" && id != "cost-segregation" && id != "corporation-transition" {
		return r, fmt.Errorf("Add at least one entry.")
	}
	for i, row := range in.Rows {
		if val := row["date"]; val != "" && id != "payments" && id != "short-rental" && day(val).Year() != year {
			return r, fmt.Errorf("Entry %d must fall in the worksheet year %d.", i+1, year)
		}
	}
	switch id {
	case "family-pay":
		return familyPay(r, in)
	case "corporation-comparison":
		return compareCorporation(r, in)
	case "corporation-transition":
		return corporationTransition(r, year, in)
	case "cost-segregation":
		return rental(r, year, in)
	case "accountable-policy":
		r.Title = v["employer"] + " accountable reimbursement plan"
		r.line("Effective %s, %s adopts this policy for %s, subject to the employer’s approval below.", v["effective"], v["employer"], v["employees"])
		r.line("Business connection. The employer will reimburse ordinary and necessary expenses incurred while performing services as an employee. Authorized categories include %s. Personal spending, commuting and amounts paid in place of wages are excluded.", v["expenses"])
		r.line("Employee substantiation. Submit the amount, date, place, business purpose, participants when relevant, and supporting receipts or mileage records to %s within 60 days after the expense. Identify any personal portion, other reimbursements and outstanding advances.", v["submit"])
		r.line("Advances and excess payments. Limit advances to reasonably expected costs within 30 days of the expense. Return any amount exceeding substantiated business costs within 120 days after the expense was paid or incurred.")
		r.line("Review and payroll. %s will review each claim and retain approval and repayment records. Refer unsubstantiated or unreturned amounts to payroll for wage reporting and withholding as applicable. Employees cannot also claim reimbursed costs as their own deduction.", v["approver"])
		r.line("Authorized employer signature ____________________  Title ____________________  Adoption date __________")
		r.Steps = []string{"Review the categories, entity and employee eligibility before adopting. A sole proprietor cannot reimburse themself as an employee under this policy.", "Distribute the signed policy. Use the linked expense report for each claim and reconcile advances against receipts and repayments.", "Record the approved reimbursement and any taxable balance in the appropriate books and payroll period."}
	case "reimbursement":
		var total int64
		for _, row := range in.Rows {
			a := int64(math.Round(float64(cents(row, "amount")) * num(row, "share") / 100))
			total += a
			r.line("%s · %s · %s. Supported amount %s. Evidence: %s.", row["date"], row["payee"], row["purpose"], money(a), row["proof"])
		}
		advance := cents(v, "advance")
		r.line("Employee %s · Employer %s · Reviewer %s", v["employee"], v["employer"], v["approver"])
		r.line("Supported expenses %s. Advance %s. Employer reimbursement due %s. Employee repayment due %s.", money(total), money(advance), money(max(0, total-advance)), money(max(0, advance-total)))
		r.line("Employee certification ____________________  Reviewer approval ____________________  Date __________")
		r.Steps = []string{"Attach evidence and the applicable policy. Check timing, business purpose and duplicate claims.", "Pay or collect the reconciled balance and record the payment date. Employer deductibility, including meal limits, is a separate determination."}
	case "mileage":
		var miles float64
		var extra int64
		for _, row := range in.Rows {
			miles += num(row, "miles")
			extra += cents(row, "parking")
		}
		if num(v, "rate") <= 0 || miles*num(v, "rate") > 1e16 {
			return r, fmt.Errorf("Check the published mileage rate and total trip miles.")
		}
		r.line("%s · %.2f business miles at %.3f cents plus %s parking and tolls = %s.", v["vehicle"], miles, num(v, "rate"), money(extra), money(int64(math.Round(miles*num(v, "rate")))+extra))
		r.Steps = []string{"Verify the IRS rate for the travel dates and the vehicle’s eligibility for the standard mileage method.", "Keep odometer readings and total annual mileage. Exclude commuting and expenses already reimbursed. Attach the trip register to the claim."}
	case "home-office":
		a, total := num(v, "area"), num(v, "total")
		if total <= 0 || a <= 0 || a > total {
			return r, fmt.Errorf("Enter a positive office area no larger than the home.")
		}
		var direct, shared int64
		for _, row := range in.Rows {
			if row["type"] == "Direct office expense" {
				direct += cents(row, "amount")
			} else {
				shared += cents(row, "amount")
			}
		}
		r.line("Office area %.2f%%. Simplified estimate %s. Documented actual expense subtotal %s, comprising %s direct and a %.2f%% share of %s indirect costs.", 100*a/total, money(int64(math.Round(500*min(300, a)))), money(direct+int64(math.Round(float64(shared)*a/total))), money(direct), 100*a/total, money(shared))
		r.Steps = []string{"Confirm an eligible business use and select one method for the year. The simplified estimate assumes $5 per square foot, up to 300 square feet, throughout the year.", "Compute applicable gross-income limits, depreciation, carryovers and any partial-year changes separately before transferring a deduction."}
	case "stock-lots":
		var net int64
		for _, row := range in.Rows {
			buy, sell := day(row["bought"]), day(row["sold"])
			if buy.After(sell) || sell.Year() != year {
				return r, fmt.Errorf("Check purchase and sale dates for %s in %d.", row["lot"], year)
			}
			gain := cents(row, "proceeds") - cents(row, "basis")
			w := cents(row, "wash")
			if w > max(0, -gain) {
				return r, fmt.Errorf("Disallowed loss for %s exceeds its loss.", row["lot"])
			}
			net += gain + w
			r.line("%s · gain/loss %s after reviewed wash adjustment %s.", row["lot"], money(gain+w), money(w))
			if gain < 0 {
				r.line("Check replacement purchases from %s through %s inclusive.", date(sell.AddDate(0, 0, -30)), date(sell.AddDate(0, 0, 30)))
			}
		}
		r.line("Combined gain/loss on the listed lots: %s.", money(net))
		r.Steps = []string{"Match quantities across brokers, spouses, reinvestments and retirement accounts. Determine holding period and basis for each replacement lot.", "Reconcile with Form 1099-B, Form 8949, Schedule D and carryovers. Enter verified eligible sales in the plan."}
	case "gifts":
		var total int64
		for _, row := range in.Rows {
			value, benefit := cents(row, "value"), cents(row, "benefit")
			net := max(0, value-benefit)
			total += net
			r.line("%s · %s · %s less benefits %s = %s before tax limits.", row["date"], row["recipient"], money(value), money(benefit), money(net))
		}
		r.line("Total gift value after benefits, before valuation and deduction limits: %s.", money(total))
		r.Steps = []string{"Verify each recipient’s eligibility and identify cash, appreciated property, donor-advised fund and private-foundation gifts.", "Retain the charity’s acknowledgment for each gift of $250 or more. Review appraisal and Form 8283 requirements for noncash gifts. This register is the donor’s record.", "Compare bunching or an in-kind gift in Plan, using the applicable valuation, income limits and tax year."}
	case "qcd":
		r.line("To %s: I, %s, request that you pay %s directly from my eligible IRA to %s at %s by %s. Please confirm eligibility, payment instructions and completion in writing.", v["custodian"], v["owner"], money(cents(v, "amount")), v["charity"], v["address"], v["date"])
		r.line("Owner signature ____________________  Date __________")
		r.Steps = []string{"Verify age 70½ on the distribution date, qualifying IRA and charity, annual limit and effect of deductible post-70½ contributions.", "Use the custodian’s secure channel for account identifiers. Obtain the acknowledgment and reconcile Form 1099-R. Exclude any amount already treated as a QCD from charitable deductions."}
	case "software":
		basis := int64(math.Round(float64(cents(v, "cost")) * num(v, "share") / 100))
		d := day(v["placed"])
		r.line("Business basis of %s: %s.", v["asset"], money(basis))
		for y := d.Year(); y <= d.Year()+3; y++ {
			before := min(36, max(0, (y-d.Year())*12-int(d.Month())+1))
			after := min(36, max(0, (y-d.Year()+1)*12-int(d.Month())+1))
			if after > before {
				amt := (basis*int64(after)+18)/36 - (basis*int64(before)+18)/36
				r.line("%d · %d months · %s", y, after-before, money(amt))
			}
		}
		if cents(v, "cost")%100 == 0 && num(v, "share") == math.Trunc(num(v, "share")) && cents(v, "cost") <= 10000000000 {
			r.Transfer = &Transfer{Type: "s20", Params: map[string]any{"basis": cents(v, "cost") / 100, "share": int(num(v, "share")), "placed": v["placed"], "method": "straight", "confirmed": false}}
		}
		r.Steps = []string{"Confirm separately purchased software, continued business use and no prior expensing. Compare eligible accelerated recovery separately on Form 4562.", "Open the software strategy in Plan and enter the business, cost, use and service date to calculate the household tax effect."}
	case "drilling":
		var total, idc int64
		for _, row := range in.Rows {
			a := cents(row, "amount")
			total += a
			if row["kind"] == "Verified currently deductible IDC" {
				idc += a
			}
		}
		if total != cents(v, "statement") {
			return r, fmt.Errorf("Allocated costs %s must reconcile to the statement %s.", money(total), money(cents(v, "statement")))
		}
		r.line("Total reconciled %s. Reviewed current intangible drilling costs %s. Other costs %s.", money(total), money(idc), money(total-idc))
		if idc > 0 && idc%100 == 0 && idc <= 10000000000 {
			r.Transfer = &Transfer{Type: "s21", Params: map[string]any{"kind": "idc", "allowed": idc / 100, "confirmed": false}}
		}
		r.Steps = []string{"Retain the operator statement, invoices and ownership agreement. Verify the election, loss limits, AMT treatment and reporting form.", "Enter only the allowable incremental amount in the oil and gas strategy for a direct Schedule C operating interest. Review royalties and K-1 allocations separately."}
	case "exchange":
		start, due := day(v["transfer"]), day(v["returnDue"])
		if !due.After(start) {
			return r, fmt.Errorf("The return due date must be after the transfer.")
		}
		end := start.AddDate(0, 0, 180)
		if due.Before(end) {
			end = due
		}
		r.line("Identify replacement property in writing by %s. Complete the exchange by %s, the earlier of day 180 and the entered return due date.", date(start.AddDate(0, 0, 45)), date(end))
		r.Steps = []string{"Arrange the exchange with the qualified intermediary before disposition. Confirm eligibility, identification rules and any disaster relief.", "Retain signed identification, delivery evidence, exchange agreement and both settlement statements. Review Form 8824."}
	case "contribution":
		n := int64(num(v, "pays"))
		if n < 1 || n > 366 {
			return r, fmt.Errorf("Enter 1 to 366 contribution dates.")
		}
		total := max(0, cents(v, "target")-cents(v, "already"))
		r.line("For %s, allocate %s toward %s by %s. For %d dates, use %s on each of the first %d and %s on the last.", v["person"], money(total), v["plan"], v["deadline"], n, money(total/n), n-1, money(total-(n-1)*(total/n)))
		r.Steps = []string{"Check plan-year rules, eligibility, employer contributions, payroll limits and election deadlines with the administrator.", "Submit the election through the plan or custodian, then check the first paycheck or confirmation against the target. Model the household effect in Plan."}
	case "payments":
		paid := cents(v, "withholding")
		for _, row := range in.Rows {
			paid += cents(row, "amount")
		}
		diff := cents(v, "tax") - paid
		r.line("Projected federal tax %s. Expected withholding plus listed payments %s. Remaining tax %s. Potential overpayment %s.", money(cents(v, "tax")), money(paid), money(max(0, diff)), money(max(0, -diff)))
		r.Steps = []string{"Match each confirmation to the correct taxpayer, tax year and installment. A payment made in January for the prior year belongs with that prior year’s estimate.", "Review installment dates and Form 2210 safe harbors separately. Make any payment through the official channel and record the confirmation."}
	case "short-rental":
		days, personal, meeting := int(num(v, "days")), int(num(v, "personal")), int(num(v, "meetingDays"))
		if days < 1 || days > 366 || meeting < 1 || meeting > days || personal > 366 {
			return r, fmt.Errorf("Check the rental and personal-use day counts.")
		}
		r.line("For %s: %s requests %d days at %s per day for %s. Proposed total %s.", v["home"], v["tenant"], meeting, money(cents(v, "rate")), v["purpose"], money(int64(meeting)*cents(v, "rate")))
		if days < 15 && personal > 14 {
			r.line("The entered counts meet the fewer-than-15 rental days and personal-use day tests for the section 280A(g) illustration. Check actual qualifying use at year end.")
		} else {
			r.line("The entered counts do not demonstrate the short-rental exclusion. Review normal rental reporting and residence-use rules.")
		}
		r.Steps = []string{"Check all rental days, ordinary and necessary business purpose, fair market price and separate legal identity of the payer. A sole proprietor paying themself does not create a separate tenant.", "Attach contemporaneous comparable quotes, signed agreement, agenda, invoice and evidence of actual payment. Confirm the owner’s exclusion and business deductibility independently."}
	case "foundation":
		r.line("Organizing brief for %s. Proposed charitable purpose: %s.", v["name"], v["mission"])
		r.line("Governance: %s. Proposed funding: %s.", v["board"], v["funding"])
		r.line("Conflict policy and grant approvals: %s. Compliance calendar: %s.", v["controls"], v["calendar"])
		r.Steps = []string{"Review state formation requirements, organizing documents, EIN and the applicable IRS exemption application. Confirm classification before claiming a personal gift deduction.", "For each grant, record the recipient, exemption or expenditure-responsibility checks, charitable purpose, amount, board vote, conflicts and evidence of payment.", "Schedule Form 990-PF, investment income tax and qualifying distribution calculations. Review self-dealing and asset valuation before any founder or family transaction."}
	case "action":
		r.line("%s will complete %s by %s.", v["owner"], v["strategy"], v["due"])
		r.line("Action: %s", v["action"])
		r.line("Evidence to retain: %s", v["records"])
		if v["estimate"] != "" {
			r.line("Planning assumptions: %s", v["estimate"])
		}
		if v["followup"] != "" {
			r.line("Confirmation and follow-up: %s", v["followup"])
		}
		r.Steps = []string{"Confirm the facts, applicable tax year and deadline against the linked strategy guidance.", "Complete the documented transaction or election, retain proof and reconcile the final figures to the return."}
	}
	return r, nil
}

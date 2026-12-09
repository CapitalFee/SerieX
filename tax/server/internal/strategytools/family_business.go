package strategytools

import (
	"fmt"
	"math"
)

const (
	soleOwner       = "Individual sole proprietor or individually owned disregarded LLC"
	parentPartners  = "Partnership in which every partner is this employee’s parent"
	otherPartners   = "Other partnership"
	child           = "Owner’s child"
	parent          = "Owner’s parent"
	spouse          = "Owner’s spouse"
	corporateEarner = "Future business earned by the corporation"
	newCorporation  = "Form a new domestic corporation"
	llcElection     = "Elect corporate tax treatment for an eligible LLC"
	endSElection    = "Revoke an existing S election"
)

var familyPayTool = Tool{
	ID: "family-pay", Title: "Family employee pay and time record", Strategies: []string{"s22"},
	Intro: "Prepare one record per employee for paid or proposed business work. Enter one shift per row. Use separate rows when rates change, including overtime. Record the relationship to the actual employer. Grandma may be the owner’s mother or the owner’s grandmother.",
	Fields: []Field{
		field("employer", "Business or employer", "text"), field("worker", "Employee name or initials", "text"),
		choice("entity", "Employer for federal tax", soleOwner, parentPartners, otherPartners, "C or S corporation"),
		choice("relation", "Relationship to the owner", child, parent, spouse, "Owner’s grandparent", "Other relative"),
		field("job", "Business role and reason for hiring", "text"),
		field("evidence", "Comparable pay for these duties and source", "text"),
		choice("stage", "Status of the work", "Proposed pay budget", "Work performed and wages paid"),
	},
	Columns: []Field{
		field("date", "Work date", "date"), field("age", "Employee’s age on the work date", "integer"),
		field("work", "Duties and evidence of work", "text"), field("hours", "Hours on this shift", "number"),
		field("rate", "Hourly pay including any overtime premium ($)", "money"),
	},
	Sources: append(links("businesses/small-businesses-self-employed/family-employees", "publications/p15", "instructions/i1040sc", "publications/p926", "publications/p590a"), "https://www.dol.gov/agencies/whd/youthrules/parents", "https://www.ecfr.gov/current/title-26/section-31.3306(c)(5)-1"),
}

var corporationComparisonTool = Tool{
	ID: "corporation-comparison", Title: "C corporation salary, dividends and retained earnings",
	Intro: "Compare one owner’s existing business with a domestic C corporation earning the same future operating profit. Use estimated federal tax from two individual projections for the baseline and the owner’s salary. Enter incremental taxes attributable to this business. All amounts are annual.",
	Fields: []Field{
		field("business", "Business and proposed activity", "text"),
		choice("earner", "Who earns the income?", corporateEarner, "Salary or fees already earned personally", "Contracts or earning entity unresolved"),
		field("purpose", "Business purpose and how the corporation will earn the income", "text"),
		field("profit", "Profit before owner pay, employer payroll tax and additional corporate costs ($)", "money"),
		field("baseline", "Federal income and employment tax attributable to this business under the current structure ($)", "money"),
		field("salary", "Owner’s reasonable annual salary ($)", "money"),
		field("salaryBasis", "Compensation evidence, or why the owner provides no services", "text"),
		field("salaryTax", "Owner’s incremental federal income and employee payroll taxes on salary ($)", "money"),
		field("payroll", "Corporation’s deductible federal employer payroll taxes ($)", "money"),
		field("overhead", "Additional deductible annual corporate administration costs ($)", "money"),
		field("payout", "Share of after-tax profit distributed this year (%)", "percent"),
		field("currentRate", "Effective federal shareholder tax rate on this year’s dividends, including applicable NIIT (%)", "percent"),
		field("laterRate", "Effective federal shareholder tax rate on later dividends, including applicable NIIT (%)", "percent"),
	},
	Sources: links("businesses/small-businesses-self-employed/forming-a-corporation", "publications/p525", "publications/p542", "instructions/i1120", "instructions/i8995", "taxtopics/tc404", "taxtopics/tc559"),
}

var corporationMoveTool = Tool{
	ID: "corporation-transition", Title: "Moving a business to C corporation taxation",
	Intro: "Build an implementation checklist for a new corporation, an LLC election or an S election revocation. For an actual or deemed property contribution, make a separate inventory for each transferor. Add asset and liability figures from the books and current valuations.",
	Fields: []Field{
		field("business", "Business and current federal classification", "text"), choice("route", "Proposed route", newCorporation, llcElection, endSElection),
		field("effective", "Proposed effective date", "date"), field("owner", "Transferor or shareholder and ownership after the change", "text"),
		field("activity", "Business purpose, customer contracts and cutover arrangements", "text"),
		field("review", "Responsible person and next action", "text"),
	},
	Columns: []Field{
		field("asset", "Property or account and evidence", "text"), field("basis", "Transferor’s adjusted tax basis ($)", "money"),
		field("value", "Fair market value ($)", "money"), field("debt", "Liability assumed, counted once ($)", "money"),
	},
	Sources: links("businesses/small-businesses-self-employed/forming-a-corporation", "forms-pubs/about-form-8832", "pub/irs-pdf/f8832.pdf", "forms-pubs/revoking-a-subchapter-s-election", "instructions/i1120s", "publications/p542", "instructions/i1120"),
}

func familyPay(r Report, in Input) (Report, error) {
	v := in.Values
	entity, rel := v["entity"], v["relation"]
	if entity == parentPartners && rel != child {
		return r, fmt.Errorf("Choose the child relationship when every partner is this employee’s parent.")
	}
	var wages, ficaExempt, futaExempt int64
	hoursByDate := map[string]float64{}
	uncertain := entity == otherPartners && (rel == parent || rel == spouse)
	for i, row := range in.Rows {
		hours, rate, age := num(row, "hours"), cents(row, "rate"), num(row, "age")
		hoursByDate[row["date"]] += hours
		if hours <= 0 || hoursByDate[row["date"]] > 24 || rate == 0 || age > 120 {
			return r, fmt.Errorf("Check entry %d. Enter a valid age, positive pay and up to 24 hours per day for this worker.", i+1)
		}
		pay := int64(math.Round(hours * float64(rate)))
		wages += pay
		childOfEmployer := rel == child && (entity == soleOwner || entity == parentPartners)
		if childOfEmployer && age < 18 {
			ficaExempt += pay
		}
		if childOfEmployer && age < 21 || entity == soleOwner && (rel == parent || rel == spouse) {
			futaExempt += pay
		}
		r.line("%s · %s · %g hours at %s = %s.", row["date"], row["work"], hours, money(rate), money(pay))
	}
	r.Title = v["worker"] + " · family employee pay record"
	r.Metrics = []Metric{{"Gross wages", money(wages)}, {"Wages outside FICA under family rules", money(ficaExempt)}}
	r.line("%s at %s. %s. Role: %s. Market pay evidence: %s.", v["worker"], v["employer"], v["stage"], v["job"], v["evidence"])
	r.line("Of %s gross wages, %s is subject to the ordinary Social Security and Medicare rules before wage bases and other adjustments.", money(wages), money(wages-ficaExempt))
	if uncertain {
		r.line("Review federal unemployment coverage partner by partner. The worksheet leaves FUTA unclassified for this relationship.")
	} else {
		r.Metrics = append(r.Metrics, Metric{"Wages outside FUTA under family rules", money(futaExempt)})
		r.line("Wages subject to ordinary federal unemployment rules before the annual wage base and credits: %s.", money(wages-futaExempt))
	}
	r.Steps = []string{
		"Check employment status, minimum wage, overtime and state requirements. For a minor, verify permitted duties, age, hours and any work permit before the first shift. Use market pay for the work performed.",
		"Set up the employee in Payroll, review federal and state tax settings, collect Form W-4 and complete Form I-9 as applicable. Apply income-tax withholding rules even when a family payroll-tax exception applies.",
		"Keep signed time records, work products, comparable wages, payroll filings, Form W-2 and proof of payment to the employee. Personal care or household chores belong in a separate household-employment review.",
		"Compare the employer’s actual deduction with the employee’s own income and payroll taxes, benefits and cash received. Check timing, wage credits, capitalizable labor and amounts already recorded. A proposed job is a budget until the work and payment support it.",
	}
	if entity == soleOwner && rel != spouse && wages > 0 && wages <= 10_000_000_000 {
		r.Transfer = &Transfer{Type: "s22", Params: map[string]any{"wages": (wages + 50) / 100, "confirmed": false}}
		r.line("The Schedule C scenario starts with gross wages rounded to whole dollars. Review allowable incremental wages and employer taxes before including their effect.")
	}
	return r, nil
}

func percentOf(c int64, rate float64) int64 { return int64(math.Round(float64(c) * rate / 100)) }

func compareCorporation(r Report, in Input) (Report, error) {
	v := in.Values
	if v["earner"] != corporateEarner {
		r.line("Establish who earned the income before comparing tax. A payment direction or corporate bank deposit alone leaves personally earned wages or fees taxable to the individual.")
		r.Steps = []string{"Separate completed personal work, outside employment and existing receivables from prospective business contracts.", "Review the effective date, contracts, client consent, licenses and who controls and performs the new work. Use the corporation comparison only for activity the corporation will earn."}
		return r, nil
	}
	profit, baseline := cents(v, "profit"), cents(v, "baseline")
	salary, payroll, admin, salaryTax := cents(v, "salary"), cents(v, "payroll"), cents(v, "overhead"), cents(v, "salaryTax")
	taxable := profit - salary - payroll - admin
	if taxable < 0 {
		return r, fmt.Errorf("Owner pay, employer taxes and corporate costs exceed profit. This positive-income comparison cannot value a corporate loss.")
	}
	if salary == 0 && (salaryTax != 0 || payroll != 0) {
		return r, fmt.Errorf("Check owner payroll taxes against the salary entered.")
	}
	corpTax := percentOf(taxable, 21)
	afterTax := taxable - corpTax
	dividend := percentOf(afterTax, num(v, "payout"))
	retained := afterTax - dividend
	now := percentOf(dividend, num(v, "currentRate"))
	later := percentOf(retained, num(v, "laterRate"))
	currentTax := corpTax + payroll + salaryTax + now
	r.Metrics = []Metric{{"Current-structure federal taxes", money(baseline)}, {"C corporation and owner taxes now", money(currentTax)}, {"Cash retained by corporation", money(retained)}, {"Taxes after full dividend payout", money(currentTax + later)}}
	r.line("Operating profit %s less salary %s, employer payroll taxes %s and incremental administration %s gives corporate taxable profit %s. At 21%%, regular federal corporate tax is %s.", money(profit), money(salary), money(payroll), money(admin), money(taxable), money(corpTax))
	r.line("The owner receives salary plus dividends of %s before personal taxes, including %s in dividends. Cash to the owner after the entered salary taxes and current dividend tax is %s.", money(salary+dividend), money(dividend), money(salary+dividend-salaryTax-now))
	r.line("Business cash retained %s. A later full dividend of that balance at %g%% adds %s of shareholder tax. Current dividend tax is %s.", money(retained), num(v, "laterRate"), money(later), money(now))
	r.line("Current federal tax difference (existing structure less corporation and owner) %s. After a full payout and the extra administration cost, the projected difference in after-tax cash is %s. A negative difference favors the existing structure.", money(baseline-currentTax), money(baseline-currentTax-later-admin))
	r.Steps = []string{
		"Prepare the baseline on the same operating profit and household facts. Include applicable self-employment or payroll taxes and the qualified business income deduction. For an existing S corporation include both sides of payroll. Use a reasonable owner salary and separately project the owner’s incremental taxes.",
		"This cash illustration assumes a single US individual shareholder, cash equal to taxable profit, deductible costs and dividends covered by earnings and profits. Check holding period, dividend brackets, NIIT and state and local taxes. Re-run with different distribution percentages.",
		"Document the business use of retained cash and a distribution or sale horizon. The full-payout comparison assumes no growth, rate changes beyond those entered, or discounting. Review accumulated earnings and personal holding company taxes, credits, losses and any asset sale separately.",
	}
	return r, nil
}

func corporationTransition(r Report, year int, in Input) (Report, error) {
	v := in.Values
	if day(v["effective"]).Year() != year {
		return r, fmt.Errorf("Choose the worksheet year of the proposed effective date.")
	}
	r.line("%s · proposed effective date %s. Owner or transferor: %s. Follow-up: %s.", v["business"], v["effective"], v["owner"], v["review"])
	r.line("Business purpose and cutover: %s.", v["activity"])
	switch v["route"] {
	case newCorporation:
		r.Steps = append(r.Steps, "Form the state-law entity, issue shares, establish ownership and obtain the required EIN, bank and payroll accounts. Document which future contracts and assets the corporation takes over.")
	case llcElection:
		r.Steps = append(r.Steps, "Confirm the LLC’s current federal classification and eligibility for Form 8832. Check previous classification changes and the 60-month limitation. Ordinarily the effective date may be up to 75 days before filing or up to 12 months afterward. Review deemed contributions and any deemed partnership liquidation.")
	case endSElection:
		r.Steps = append(r.Steps, "Obtain consent from shareholders holding more than half the outstanding shares. File a signed S revocation statement for the intended date. Check the filing deadline, short S and C periods, income allocation, suspended losses, post-termination distributions and the general five-year re-election restriction.")
	}
	var basis, value, debt int64
	for _, row := range in.Rows {
		basis += cents(row, "basis")
		value += cents(row, "value")
		debt += cents(row, "debt")
	}
	if len(in.Rows) > 0 {
		r.line("Inventory totals: adjusted basis %s, fair market value %s, liabilities %s. Net appreciation or decline before transaction rules: %s.", money(basis), money(value), money(debt), money(value-basis))
	}
	if v["route"] != endSElection {
		r.Steps = append(r.Steps, "For an actual or deemed contribution, review section 351 property-for-stock treatment and the transferor group’s control immediately afterward. Services, cash or other property received, liabilities and binding stock dispositions need separate review. Preserve transferor and corporation basis schedules.")
		if debt > basis {
			r.line("Liabilities in this transferor’s inventory exceed basis by %s. Review section 357(c), excluded liabilities and the complete transfer before recognizing any gain.", money(debt-basis))
		}
	} else {
		r.line("An S revocation changes the existing corporation’s federal tax status. Its existing property generally remains in the corporation. Identify any separate asset transfers independently.")
	}
	r.Steps = append(r.Steps, "Set the cutoff for invoices, unbilled work, receivables, payables and payroll. Check consents, licenses, state registration and transfer taxes. Preserve the old and opening books and document any related-party agreements.", "Calendar the applicable final or short-period filings, Form 1120, payroll and estimated taxes. Keep the executed election or formation documents, ownership records and proof of filing.")
	return r, nil
}

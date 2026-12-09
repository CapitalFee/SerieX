// Package strategytools generates planning workpapers from user-supplied facts.
// Generating or saving one does not post a payment or change a filed return.
package strategytools

import (
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"
)

type Field struct {
	Key      string   `json:"key"`
	Label    string   `json:"label"`
	Kind     string   `json:"kind"`
	Choices  []string `json:"choices,omitempty"`
	Required bool     `json:"required,omitempty"`
}
type Tool struct {
	ID         string   `json:"id"`
	Title      string   `json:"title"`
	Intro      string   `json:"intro"`
	Strategies []string `json:"strategies,omitempty"`
	Fields     []Field  `json:"fields"`
	Columns    []Field  `json:"columns,omitempty"`
	Sources    []string `json:"sources"`
}
type Input struct {
	Values map[string]string   `json:"values"`
	Rows   []map[string]string `json:"rows"`
}
type Transfer struct {
	Type   string         `json:"type"`
	Params map[string]any `json:"params"`
}
type Metric struct {
	Label string `json:"label"`
	Value string `json:"value"`
}
type Report struct {
	Metrics  []Metric  `json:"metrics,omitempty"`
	Transfer *Transfer `json:"transfer,omitempty"`
	Title    string    `json:"title"`
	Lines    []string  `json:"lines"`
	Steps    []string  `json:"steps"`
	Sources  []string  `json:"sources"`
}

const irs = "https://www.irs.gov/"

func field(k, label, kind string) Field {
	return Field{Key: k, Label: label, Kind: kind, Required: true}
}
func optional(k, label, kind string) Field { return Field{Key: k, Label: label, Kind: kind} }
func choice(k, label string, values ...string) Field {
	return Field{Key: k, Label: label, Kind: "choice", Choices: values, Required: true}
}
func links(paths ...string) []string {
	out := make([]string, 0, len(paths))
	for _, p := range paths {
		out = append(out, irs+p)
	}
	return out
}

var Catalog = []Tool{
	familyPayTool, corporationComparisonTool, corporationMoveTool,
	{
		ID:    "cost-segregation",
		Title: "Residential rental cost segregation",
		Intro: "Build a component inventory from invoices, plans or a study, and compare qualifying first-year federal depreciation with keeping the entire depreciable basis in the building. Use one service date per worksheet and components eligible for standard GDS rates. Exclude vehicles, listed property subject to special limits and assets requiring ADS. Record invoices or measured quantities for items such as appliances and fencing. Keep structural elements such as walls and ordinary plumbing in the building unless a supported analysis establishes different treatment.",
		Fields: []Field{
			field("property", "Property or project name", "text"),
			choice("use", "Use of property", "Residential rental under GDS", "Personal residence only", "Other or unresolved use"),
			choice("history", "Property history", "Purchased for rental", "Converted from personal use", "Already depreciated in an earlier year"),
			field("placed", "Rental placed in service", "date"),
			field("cost", "Adjusted property basis including land ($)", "money"),
			field("land", "Land included in that basis ($)", "money"),
			optional("fmv", "At conversion, fair value of depreciable property excluding land ($)", "money"),
			field("share", "Rental use of the depreciable property (%)", "percent"),
			choice("convention", "Convention for shorter-lived property", "Half-year", "Mid-quarter", "Undetermined"),
			choice("bonus", "Special depreciation assumption", "Regular depreciation only", "Verified 100% bonus on designated rows"),
			optional("acquired", "Acquisition date for bonus eligibility", "date"),
			choice("usable", "Can the additional loss be used this year?", "Unverified or suspended", "Verified currently usable"),
			optional("rate", "Marginal federal rate if the additional deduction is usable (%)", "percent"),
			field("basisSource", "Basis, land allocation and rental-use evidence", "text"),
			field("method", "Preparer, allocation method and treatment of indirect costs", "text"),
		},
		Columns: []Field{
			field("asset", "Component and location", "text"),
			choice("class", "Supported GDS life", "5 years", "7 years", "15 years"),
			field("cost", "Allocated depreciable basis before rental-use split ($)", "money"),
			field("evidence", "Invoice, measurement or valuation reference", "text"),
			field("reason", "Classification rationale and authority", "text"),
			choice("bonus", "Bonus treatment", "Regular only", "Verified eligible"),
		},
		Sources: links("publications/p527", "publications/p946", "pub/irs-pdf/p5653.pdf", "publications/p925", "instructions/i3115"),
	},
	{
		ID:    "accountable-policy",
		Title: "Accountable reimbursement plan",
		Intro: "Generate an employer policy ready for review, adoption and signature. Use it for employees, including eligible shareholder-employees.",
		Fields: []Field{
			field("employer", "Employer legal name", "text"),
			field("effective", "Effective date", "date"),
			field("employees", "Covered employees or positions", "text"),
			field("expenses", "Authorized business expense categories", "text"),
			field("approver", "Approver or responsible office", "text"),
			field("submit", "Where employees submit claims and receipts", "text"),
		},
		Sources: links("publications/p463", "publications/p15", "businesses/small-businesses-self-employed/s-corporation-compensation-and-medical-insurance-issues"),
	},
	{
		ID:    "reimbursement",
		Title: "Employee expense report and advance reconciliation",
		Intro: "Prepare a dated claim under the employer’s policy and reconcile the approved expenses with advances already paid.",
		Fields: []Field{
			field("employer", "Employer", "text"),
			field("employee", "Employee", "text"),
			field("approver", "Reviewer", "text"),
			field("advance", "Advance received ($)", "money"),
		},
		Columns: []Field{
			field("date", "Expense date", "date"),
			field("payee", "Vendor or destination", "text"),
			field("purpose", "Business purpose", "text"),
			field("amount", "Paid ($)", "money"),
			field("share", "Reimbursable business share (%)", "percent"),
			field("proof", "Receipt or log reference", "text"),
		},
		Sources: links("publications/p463", "publications/p15"),
	},
	{
		ID:    "mileage",
		Title: "Business mileage log",
		Intro: "Log business trips for one vehicle and rate period. Enter the published business mileage rate for that period in cents per mile.",
		Fields: []Field{
			field("vehicle", "Vehicle and driver", "text"),
			field("rate", "Applicable business rate (cents per mile)", "number"),
		},
		Columns: []Field{
			field("date", "Trip date", "date"),
			field("route", "From and to", "text"),
			field("purpose", "Business purpose", "text"),
			field("miles", "Business miles", "number"),
			optional("parking", "Business parking and tolls ($)", "money"),
		},
		Sources: links("tax-professionals/standard-mileage-rates", "publications/p463"),
	},
	{
		ID:         "home-office",
		Title:      "Home office expense allocation",
		Intro:      "Compare the area-based simplified method with an actual-expense subtotal for a qualifying Schedule C office used all year at a constant size.",
		Strategies: []string{"s12"},
		Fields: []Field{
			field("business", "Business and workspace", "text"),
			field("area", "Qualifying office area (sq ft)", "number"),
			field("total", "Total home area (sq ft)", "number"),
			field("eligibility", "Evidence of regular, exclusive and qualifying business use", "text"),
		},
		Columns: []Field{
			field("expense", "Expense and supporting record", "text"),
			choice("type", "Expense scope", "Direct office expense", "Indirect whole-home expense"),
			field("amount", "Annual cost ($)", "money"),
		},
		Sources: links("publications/p587", "instructions/i8829"),
	},
	{
		ID:         "stock-lots",
		Title:      "Stock lot and wash-sale worksheet",
		Intro:      "Compare sale proceeds and basis by lot, record reviewed wash-sale adjustments, and identify the replacement-purchase window.",
		Strategies: []string{"s07", "s08"},
		Fields: []Field{
			field("account", "Taxable brokerage account label", "text"),
		},
		Columns: []Field{
			field("lot", "Security, quantity and lot identifier", "text"),
			field("bought", "Acquired", "date"),
			field("sold", "Sale or proposed trade date", "date"),
			field("proceeds", "Net proceeds ($)", "money"),
			field("basis", "Adjusted basis ($)", "money"),
			field("wash", "Reviewed disallowed loss ($)", "money"),
		},
		Sources: links("publications/p550", "instructions/i8949", "instructions/i1040sd"),
	},
	{
		ID:         "gifts",
		Title:      "Charitable gift and acknowledgment register",
		Intro:      "Document cash and noncash gifts, their value, any donor benefits and the records still needed.",
		Strategies: []string{"s09", "s10", "s15", "s19"},
		Fields: []Field{
			field("donor", "Donor name", "text"),
		},
		Columns: []Field{
			field("date", "Gift date", "date"),
			field("recipient", "Recipient organization", "text"),
			field("gift", "Property or cash description", "text"),
			field("value", "Documented value ($)", "money"),
			field("benefit", "Value received back ($)", "money"),
			field("proof", "Acknowledgment or outstanding evidence", "text"),
		},
		Sources: links("publications/p526", "instructions/i8283", "charities-non-profits/tax-exempt-organization-search"),
	},
	{
		ID:         "qcd",
		Title:      "IRA charitable distribution instruction letter",
		Intro:      "Generate instructions for your IRA custodian to review and process a direct charitable transfer.",
		Strategies: []string{"s11"},
		Fields: []Field{
			field("owner", "IRA owner", "text"),
			field("custodian", "IRA custodian", "text"),
			field("charity", "Eligible charity’s legal name", "text"),
			field("address", "Charity mailing address", "text"),
			field("amount", "Requested transfer ($)", "money"),
			field("date", "Requested payment date", "date"),
		},
		Sources: links("publications/p590b"),
	},
	{
		ID:         "software",
		Title:      "Software recovery schedule",
		Intro:      "Allocate a separately purchased license over 36 months with a constant business-use share. Use the resulting figures in the software strategy.",
		Strategies: []string{"s20"},
		Fields: []Field{
			field("asset", "License and invoice reference", "text"),
			field("cost", "Original purchase cost ($)", "money"),
			field("share", "Business use (%)", "percent"),
			field("placed", "First placed in service", "date"),
		},
		Sources: links("publications/p946", "instructions/i4562"),
	},
	{
		ID:         "drilling",
		Title:      "Oil and gas cost reconciliation",
		Intro:      "Reconcile the operator’s cost statement and separate eligible reviewed deductions from equipment, mineral basis and other costs.",
		Strategies: []string{"s21"},
		Fields: []Field{
			field("interest", "Property and working-interest description", "text"),
			field("statement", "Total costs on your statement ($)", "money"),
		},
		Columns: []Field{
			field("item", "Description and invoice reference", "text"),
			choice("kind", "Cost category", "Verified currently deductible IDC", "Capital equipment", "Mineral rights or leasehold", "Other or pending review"),
			field("amount", "Your allocated cost ($)", "money"),
		},
		Sources: links("pub/irs-pdf/p5652.pdf", "publications/p925", "instructions/i6251", "instructions/i6198"),
	},
	{
		ID:    "exchange",
		Title: "Like-kind exchange deadline planner",
		Intro: "Build a calendar for the written identification and receipt of replacement real property.",
		Fields: []Field{
			field("property", "Relinquished property", "text"),
			field("transfer", "Transfer date", "date"),
			field("returnDue", "Applicable federal return due date, including valid extensions", "date"),
			field("intermediary", "Qualified intermediary or adviser", "text"),
		},
		Sources: links("instructions/i8824", "publications/p544"),
	},
	{
		ID:         "contribution",
		Title:      "Contribution and paycheck election worksheet",
		Intro:      "Spread a reviewed remaining contribution across paydays and prepare an instruction to the plan administrator.",
		Strategies: []string{"s01", "s02", "s03", "s04", "s05", "s18"},
		Fields: []Field{
			field("person", "Participant", "text"),
			field("plan", "Account, plan and contribution type", "text"),
			field("target", "Reviewed total target for the year ($)", "money"),
			field("already", "Amount already credited toward that target ($)", "money"),
			field("pays", "Remaining contribution dates", "integer"),
			field("deadline", "Applicable contribution or election deadline", "date"),
		},
		Sources: links("publications/p560", "publications/p590a", "publications/p969", "publications/p503"),
	},
	{
		ID:         "payments",
		Title:      "Federal tax payment reconciliation",
		Intro:      "Compare projected total federal tax with withholding and documented estimated payments. Estimate the cash still needed.",
		Strategies: []string{"s16", "s17"},
		Fields: []Field{
			field("tax", "Projected total tax ($)", "money"),
			field("withholding", "Expected full-year withholding ($)", "money"),
		},
		Columns: []Field{
			field("date", "Payment date", "date"),
			field("proof", "Payment period and confirmation reference", "text"),
			field("amount", "Payment ($)", "money"),
		},
		Sources: links("publications/p505", "instructions/i2210"),
	},
	{
		ID:    "short-rental",
		Title: "Short-term home rental meeting record",
		Intro: "Document a business rental under the Augusta rule (section 280A(g)), comparable prices and all days rented during the year. Use the rental agreement, invoices and payment evidence to complete the record.",
		Fields: []Field{
			field("home", "Residence and owner", "text"),
			field("tenant", "Renting business", "text"),
			field("purpose", "Business purpose, attendees and agenda", "text"),
			field("days", "All days the home was rented in the tax year", "integer"),
			field("personal", "Personal-use days in the year", "integer"),
			field("meetingDays", "Days for this rental", "integer"),
			field("rate", "Proposed daily rent ($)", "money"),
		},
		Columns: []Field{
			field("venue", "Comparable venue and source", "text"),
			field("date", "Quote date", "date"),
			field("rate", "Comparable daily quote ($)", "money"),
		},
		Sources: links("taxtopics/tc415", "publications/p527", "publications/p334"),
	},
	{
		ID:    "foundation",
		Title: "Family foundation formation and grant docket",
		Intro: "Prepare an organizer’s brief and a grant-review checklist for a proposed family foundation.",
		Fields: []Field{
			field("name", "Proposed foundation", "text"),
			field("mission", "Charitable purpose and beneficiaries", "text"),
			field("board", "Proposed board and responsible officers", "text"),
			field("funding", "Funding sources and proposed gifts", "text"),
			field("controls", "Conflicts, recusals and independent grant approvals", "text"),
			field("calendar", "Annual filing and distribution review dates", "text"),
		},
		Sources: links("charities-non-profits/charitable-organizations/private-foundations", "charities-non-profits/applying-for-tax-exempt-status", "instructions/i990pf", "charities-non-profits/private-foundations/acts-of-self-dealing-by-private-foundation"),
	},

	{
		ID:    "action",
		Title: "Strategy implementation checklist",
		Intro: "Turn a strategy or guide topic into a named action plan with an owner, due date, evidence and follow-up.",
		Fields: []Field{
			field("strategy", "Strategy", "text"),
			optional("estimate", "Planning estimate and assumptions", "text"),
			field("owner", "Person responsible", "text"),
			field("due", "Target date", "date"),
			field("action", "Transaction or election to complete", "text"),
			field("records", "Supporting records and source references", "text"),
			optional("followup", "Follow-up or confirmation", "text"),
		},
		Sources: links("publications/p583"),
	},
}

func init() {
	for i := range Catalog {
		switch Catalog[i].ID {
		case "accountable-policy", "reimbursement":
			Catalog[i].Sources = append(Catalog[i].Sources, "https://www.ecfr.gov/current/title-26/section-1.62-2")
		case "cost-segregation":
			Catalog[i].Sources = append(Catalog[i].Sources, "https://uscode.house.gov/view.xhtml?req=granuleid:USC-prelim-title26-section168&num=0&edition=prelim")
		}
	}
}

func Find(id string) *Tool {
	for i := range Catalog {
		if Catalog[i].ID == id {
			return &Catalog[i]
		}
	}
	return nil
}
func validateFields(fields []Field, values map[string]string, complete bool) error {
	known := map[string]bool{}
	for _, f := range fields {
		known[f.Key] = true
		raw := values[f.Key]
		v := strings.TrimSpace(raw)
		if len(raw) > 2000 {
			return fmt.Errorf("%s is too long.", f.Label)
		}
		if f.Kind != "text" && raw != v {
			return fmt.Errorf("Remove extra spaces from %s.", f.Label)
		}
		if v == "" {
			if complete && f.Required {
				return fmt.Errorf("Enter %s.", f.Label)
			}
			continue
		}
		switch f.Kind {
		case "choice":
			ok := false
			for _, c := range f.Choices {
				if c == v {
					ok = true
					break
				}
			}
			if !ok {
				return fmt.Errorf("Choose a listed value for %s.", f.Label)
			}
		case "date":
			if _, err := time.Parse(time.DateOnly, v); err != nil {
				return fmt.Errorf("Check %s.", f.Label)
			}
		case "money", "percent", "number", "integer":
			n, e := strconv.ParseFloat(v, 64)
			if e != nil || math.IsNaN(n) || math.IsInf(n, 0) || n < 0 || n > 1e10 || f.Kind == "percent" && n > 100 || f.Kind == "integer" && math.Trunc(n) != n {
				return fmt.Errorf("Check the amount for %s.", f.Label)
			}
		}
	}
	for k := range values {
		if !known[k] {
			return fmt.Errorf("Unknown field %q.", k)
		}
	}
	return nil
}
func Validate(id string, in Input, complete bool) error {
	t := Find(id)
	if t == nil {
		return fmt.Errorf("Unknown strategy tool.")
	}
	fields := t.Fields
	if id == "cost-segregation" {
		fields = append([]Field(nil), t.Fields...)
		for i, f := range fields {
			if in.Values["use"] == "Personal residence only" && f.Key != "use" && f.Key != "property" {
				fields[i].Required = false
			}
			if in.Values["history"] == "Already depreciated in an earlier year" && (f.Key == "convention" || f.Key == "bonus" || f.Key == "usable") {
				fields[i].Required = false
			}
		}
	}
	if id == "corporation-comparison" && in.Values["earner"] != corporateEarner {
		fields = append([]Field(nil), t.Fields...)
		for i := range fields {
			fields[i].Required = fields[i].Key == "business" || fields[i].Key == "earner"
		}
	}
	if err := validateFields(fields, in.Values, complete); err != nil {
		return err
	}
	if len(in.Rows) > 200 || len(t.Columns) == 0 && len(in.Rows) > 0 {
		return fmt.Errorf("Use at most 200 entries in a worksheet with a register.")
	}
	for n, row := range in.Rows {
		if err := validateFields(t.Columns, row, complete && !(id == "cost-segregation" && in.Values["use"] == "Personal residence only")); err != nil {
			return fmt.Errorf("Entry %d: %w", n+1, err)
		}
	}
	return nil
}

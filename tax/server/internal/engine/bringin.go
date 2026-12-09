package engine

// D11 Bring in (final-ux 3.4, 3.5, 4.2, 10): W-2 boxes from a SerieX Payroll
// company and employee, and Schedule C profit from a SerieX Books company,
// read only: nothing changes in the other app. The tax server reads the other
// apps at the addresses main.go already has for the apps button (-payroll,
// -books): Payroll's GET /api/companies and GET /api/c/{cid}/forms/w2?year=
// (Social Security numbers masked), Books' GET /api/companies and GET
// /api/c/{cid}/reports/profit_loss for the tax year. A brought-in W-2 keeps
// DocBase.Origin "payroll" and DocBase.SourceRef, and says "Linked to SerieX
// Payroll · Refresh"; a business keeps BusinessEntry.SourceRef. Owner: track
// B11 bring-in (CONTRACT-2 section 2); the routes answer 501 not_built until
// it lands.

// BringInSources is GET /bring-in: what the other apps can give for the year.
type BringInSources struct {
	Year    int        `json:"year"`
	Payroll BringInApp `json:"payroll"`
	Books   BringInApp `json:"books"`
}

// BringInApp is what one app can give.
type BringInApp struct {
	App       string `json:"app"`  // "payroll" or "books"
	Name      string `json:"name"` // "SerieX Payroll"
	Reachable bool   `json:"reachable"`
	// Message says why nothing can be brought in: "SerieX Payroll isn't
	// running. Open it, then try again."
	Message string          `json:"message,omitempty"`
	Choices []BringInChoice `json:"choices"`
}

// BringInChoice is one W-2 or one company's profit that can be brought in.
type BringInChoice struct {
	Company     string `json:"company"` // the other app's company id
	CompanyName string `json:"companyName"`
	Employee    string `json:"employee,omitempty"` // Payroll: the employee id
	Name        string `json:"name"`               // the employee or the company
	// Ref is what the document or business keeps in SourceRef:
	// "payroll:<company>:<employee>:<year>" or "books:<company>:<year>".
	Ref    string `json:"ref"`
	Amount int64  `json:"amount"` // cents: W-2 box 1, or the year's net profit
	Words  string `json:"words"`  // "W-2 box 1 152,000.00 · box 2 24,300.00"
	// Linked is the document already linked to this choice (0 when none);
	// for Books, LinkedBusiness is the business id.
	Linked         int64  `json:"linked,omitempty"`
	LinkedBusiness string `json:"linkedBusiness,omitempty"`
}

// BringInRequest is POST /bring-in.
type BringInRequest struct {
	Ref      string `json:"ref"`                // a choice's ref
	Person   string `json:"person,omitempty"`   // Payroll: whose W-2, "taxpayer" or "spouse"
	Document int64  `json:"document,omitempty"` // replace this W-2 (an estimate or an expected one) instead of adding one
	Business string `json:"business,omitempty"` // Books: the business the profit goes into; empty adds one
}

// RefreshRequest is POST /bring-in/refresh: read a linked document or
// business again.
type RefreshRequest struct {
	Document int64  `json:"document,omitempty"`
	Business string `json:"business,omitempty"`
}

// BringInResult says what was saved.
type BringInResult struct {
	Document int64    `json:"document,omitempty"`
	Business string   `json:"business,omitempty"`
	Words    string   `json:"words"`   // "Brought in Harold's W-2 from SerieX Payroll (Brightline Logistics)."
	Changed  []string `json:"changed"` // on a refresh: "Box 1: 151,600.00 → 152,000.00"
	Box      YearBox  `json:"box"`
}

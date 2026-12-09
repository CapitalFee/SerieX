package calc

import (
	"sort"
)

// Result is a computed return.
type Result struct {
	Year int `json:"year"`
	// Layout is the form revision whose line keys the forms use: "2025" for
	// the 2025 forms, "2026" for the 2026 drafts (also used for 2027 planning).
	Layout string `json:"layout"`
	// DataStatus says how final the year's tax amounts are.
	DataStatus string  `json:"dataStatus"`
	Forms      []*Form `json:"forms"` // in attachment order
	// Unused are forms figured for comparison that the return does not use,
	// such as Schedule A when the standard deduction is larger, so the
	// screens can show where an amount went and why it did not count.
	Unused  []*Form `json:"unused"`
	Summary Summary `json:"summary"`
	Notes   []Note  `json:"notes"`
}

// Form is one instance of a form. Lines are whole dollars (losses negative);
// worksheet lines that no form prints use keys starting with "ws.".
type Form struct {
	ID      string             `json:"id"`              // IRS file stem, e.g. "f1040", "f8949"
	Copy    int                `json:"copy"`            // 0 for the first copy
	Owner   string             `json:"owner,omitempty"` // "taxpayer" or "spouse" for per-person forms
	Lines   map[string]int64   `json:"lines"`
	Text    map[string]string  `json:"text"`
	Checks  map[string]bool    `json:"checks"`
	Explain map[string]Explain `json:"explain"`

	seq int // attachment sequence, for ordering
}

// Explain tells where a line comes from.
type Explain struct {
	Label   string         `json:"label"`
	Formula string         `json:"formula"` // in plain words
	Inputs  []ExplainInput `json:"inputs,omitempty"`
	Ref     string         `json:"ref"` // the form or instruction that gives the rule
}

// ExplainInput is one amount used by a line: an input (with its source
// reference) or another line (Line is "form:key").
type ExplainInput struct {
	Label string `json:"label"`
	Cents int64  `json:"cents"`
	Src   string `json:"src,omitempty"`
	Line  string `json:"line,omitempty"`
}

// Summary is the return at a glance (whole dollars).
type Summary struct {
	TotalIncome        int64  `json:"totalIncome"` // Form 1040 line 9
	AGI                int64  `json:"agi"`         // line 11a
	DeductionKind      string `json:"deductionKind"`
	Deduction          int64  `json:"deduction"` // line 12e, plus 12f from 2026
	StandardDeduction  int64  `json:"standardDeduction"`
	ItemizedDeductions int64  `json:"itemizedDeductions"` // Schedule A total, figured even when not used
	OtherDeductions    int64  `json:"otherDeductions"`    // Schedule 1-A and qualified business income
	TaxableIncome      int64  `json:"taxableIncome"`      // line 15
	Tax                int64  `json:"tax"`                // line 16
	TaxMethod          string `json:"taxMethod"`
	Credits            int64  `json:"credits"`    // line 21, nonrefundable
	OtherTaxes         int64  `json:"otherTaxes"` // line 23
	TotalTax           int64  `json:"totalTax"`   // line 24 (2026: 24c)
	Payments           int64  `json:"payments"`   // line 33
	RefundableCredits  int64  `json:"refundableCredits"`
	Overpaid           int64  `json:"overpaid"`          // line 34
	Refund             int64  `json:"refund"`            // line 35a (line 34 less the part applied to next year)
	AppliedToNextYear  int64  `json:"appliedToNextYear"` // line 36
	AmountOwed         int64  `json:"amountOwed"`        // line 37
	// MarginalRate: extra tax (less refundable credits) on $1,000 more
	// ordinary income, per dollar. EffectiveRate: total tax over AGI.
	MarginalRate  float64         `json:"marginalRate"`
	EffectiveRate float64         `json:"effectiveRate"`
	Bracket       BracketPosition `json:"bracket"`
}

// BracketPosition is where the last dollar of taxable income falls.
type BracketPosition struct {
	OrdinaryIncome int64   `json:"ordinaryIncome"` // taxable income taxed at ordinary rates
	Rate           float64 `json:"rate"`           // rate of the last ordinary dollar
	From           int64   `json:"from"`           // bracket start
	To             int64   `json:"to"`             // bracket end; 0 for the top bracket
	Room           int64   `json:"room"`           // dollars left before the next bracket
	// PreferentialIncome is qualified dividends and net capital gain taxed
	// at 0/15/20%; CapitalGainRate is the rate of its last dollar.
	PreferentialIncome int64   `json:"preferentialIncome"`
	CapitalGainRate    float64 `json:"capitalGainRate"`
}

// Note kinds.
const (
	NoteAssumption  = "assumption"  // the calculator assumed something
	NoteLimit       = "limit"       // a limit or phase-out reduced an amount
	NoteUnsupported = "unsupported" // an input the calculator cannot handle
	NoteReview      = "review"      // the result depends on a rule worth checking
	NoteEstimate    = "estimate"    // the year's amounts are estimates
)

// Note is an assumption, a limit that applied, or an input not handled.
type Note struct {
	Kind    string `json:"kind"`
	Form    string `json:"form,omitempty"`
	Line    string `json:"line,omitempty"`
	Message string `json:"message"`
}

// Attachment sequence numbers printed on the forms (times ten; "12A" is 125),
// so form instances sort in the order the IRS wants them stapled.
var attachmentSeq = map[string]int{
	"f1040": 0, "f1040s1": 10, "f1040s1a": 15, "f1040s2": 20, "f1040s3": 30,
	"f2210": 60, "f1040sa": 70, "f1040sb": 80, "f1040sc": 90, "f1040sd": 120,
	"f8949": 125, "f1040sse": 170, "f2441": 210, "f5329": 290, "f6251": 320,
	"f8283": 360, "f1040s8": 470, "f8606": 480, "f8863": 500, "f8889": 520,
	"f8880": 540, "f8995": 550, "f8995a": 555, "f8959": 710, "f8960": 720,
	// Not attached to the return; listed last.
	"f1040v": 9000, "f1040es": 9100, "f4868": 9200,
}

func newForm(id string, copy int, owner string) *Form {
	seq, ok := attachmentSeq[id]
	if !ok {
		seq = 8000
	}
	return &Form{
		ID: id, Copy: copy, Owner: owner, seq: seq,
		Lines: map[string]int64{}, Text: map[string]string{}, Checks: map[string]bool{}, Explain: map[string]Explain{},
	}
}

func sortForms(forms []*Form) {
	sort.SliceStable(forms, func(i, j int) bool {
		a, b := forms[i], forms[j]
		if a.seq != b.seq {
			return a.seq < b.seq
		}
		if a.ID != b.ID {
			return a.ID < b.ID
		}
		if a.Owner != b.Owner {
			return ownerOrder(a.Owner) < ownerOrder(b.Owner)
		}
		return a.Copy < b.Copy
	})
}

func ownerOrder(o string) int {
	switch o {
	case "":
		return 0
	case string(Taxpayer):
		return 1
	}
	return 2
}

// Form returns the first instance of a form, or nil.
func (r *Result) Form(id string) *Form {
	for _, f := range r.Forms {
		if f.ID == id {
			return f
		}
	}
	return nil
}

// FormsOf returns every instance of a form.
func (r *Result) FormsOf(id string) []*Form {
	var out []*Form
	for _, f := range r.Forms {
		if f.ID == id {
			out = append(out, f)
		}
	}
	return out
}

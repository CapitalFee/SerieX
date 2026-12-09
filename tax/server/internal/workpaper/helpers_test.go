package workpaper

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"seriextax/internal/calc"
	"seriextax/internal/model"
)

// household is a tax year as the store keeps it: the people section, the
// year's sections and its documents, each a JSON body.
type household struct {
	year     int
	kind     string
	today    string
	people   string
	sections map[string]string
	docs     []rawDoc
	prior    *household
}

type rawDoc struct {
	id                 int64
	kind, label, owner string
	body               string
}

// yearData checks every body with the model's validator (so each one is a
// body the app can save) and decodes the year like the engine does.
func (h household) yearData(t *testing.T) YearData {
	t.Helper()
	var v model.Validator
	if err := v.Section(0, model.SectionPeople, json.RawMessage(h.people)); err != nil {
		t.Fatalf("people: %v", err)
	}
	secs := map[string]json.RawMessage{}
	for name, body := range h.sections {
		if err := v.Section(h.year, name, json.RawMessage(body)); err != nil {
			t.Fatalf("section %s (%d): %v", name, h.year, err)
		}
		secs[name] = json.RawMessage(body)
	}
	var docs []RawDocument
	for _, d := range h.docs {
		if err := v.Document(h.year, d.kind, json.RawMessage(d.body)); err != nil {
			t.Fatalf("document %d (%s, %d): %v", d.id, d.kind, h.year, err)
		}
		if err := model.CheckOwner(d.kind, d.owner, json.RawMessage(d.body)); err != nil {
			t.Fatalf("document %d owner: %v", d.id, err)
		}
		docs = append(docs, RawDocument{ID: d.id, Kind: d.kind, Label: d.label, Owner: d.owner, Sort: d.id, Data: json.RawMessage(d.body)})
	}
	kind := h.kind
	if kind == "" {
		kind = "return"
	}
	today := h.today
	if today == "" {
		today = "2026-11-01"
	}
	yd, err := Decode(h.year, kind, today, json.RawMessage(h.people), secs, docs)
	if err != nil {
		t.Fatalf("decode: %v", err)
	}
	if h.prior != nil {
		p := h.prior.yearData(t)
		yd.Prior = &p
	}
	return yd
}

// figure builds the workpaper and computes the return.
func figure(t *testing.T, d YearData) (*Result, *calc.Result) {
	t.Helper()
	wp, err := Build(d)
	if err != nil {
		t.Fatalf("Build: %v", err)
	}
	res, err := calc.Compute(wp.Input)
	if err != nil {
		t.Fatalf("Compute: %v", err)
	}
	return wp, res
}

// line is a form line of a computed return (attached forms first, then the
// unused ones); ok is false when the line is not there.
func line(res *calc.Result, form, key string) (int64, bool) {
	for _, f := range res.Forms {
		if f.ID == form {
			if v, ok := f.Lines[key]; ok {
				return v, true
			}
		}
	}
	for _, f := range res.Unused {
		if f.ID == form {
			if v, ok := f.Lines[key]; ok {
				return v, true
			}
		}
	}
	return 0, false
}

func wantLine(t *testing.T, res *calc.Result, form, key string, want int64) {
	t.Helper()
	got, ok := line(res, form, key)
	if !ok {
		t.Errorf("%s line %s missing, want %d", form, key, want)
		return
	}
	if got != want {
		t.Errorf("%s line %s = %d, want %d", form, key, got, want)
	}
}

func findBox(boxes []BoxDestination, docID int64, field string) *BoxDestination {
	for i := range boxes {
		if boxes[i].DocumentID == docID && boxes[i].Field == field {
			return &boxes[i]
		}
	}
	return nil
}

func hasIssue(r *Result, code string) *Issue {
	for i := range r.Issues {
		if r.Issues[i].Code == code {
			return &r.Issues[i]
		}
	}
	return nil
}

func hasNote(r *Result, part string) bool {
	for _, n := range r.Notes {
		if strings.Contains(n.Message, part) {
			return true
		}
	}
	return false
}

// srcOn reports whether a line's explanation lists an input with the Src.
func srcOn(res *calc.Result, form, key, src string) bool {
	for _, f := range append(append([]*calc.Form{}, res.Forms...), res.Unused...) {
		if f.ID != form {
			continue
		}
		for _, in := range f.Explain[key].Inputs {
			if in.Src == src {
				return true
			}
		}
	}
	return false
}

func dump(v any) string {
	b, _ := json.MarshalIndent(v, "", "  ")
	return string(b)
}

var _ = fmt.Sprintf

// Document ids of the Ferrante household.
const (
	docHaroldW2   = 101
	docMariaW2    = 102
	docMeridian   = 103
	docMariaIRA   = 104
	docHarborBank = 105
	docTuition    = 106
	docHSABank    = 107
)

const ferrantePeople = `{
	"taxpayer": {"firstName":"Harold","middleInitial":"","lastName":"Ferrante","suffix":"","birthDate":"1964-03-02","deathDate":"","idKind":"ssn","blind":false,"disabled":false},
	"spouse": {"firstName":"Maria","middleInitial":"","lastName":"Ferrante","suffix":"","birthDate":"1966-08-19","deathDate":"","idKind":"ssn","blind":false,"disabled":false},
	"dependents": [
		{"id":"d-leo","firstName":"Leo","middleInitial":"","lastName":"Ferrante","suffix":"","birthDate":"2007-05-11","deathDate":"","idKind":"ssn","blind":false,"disabled":false,"relationship":"son","citizenship":"usCitizen"},
		{"id":"d-sofia","firstName":"Sofia","middleInitial":"","lastName":"Ferrante","suffix":"","birthDate":"2011-01-30","deathDate":"","idKind":"ssn","blind":false,"disabled":false,"relationship":"daughter","citizenship":"usCitizen"}
	]}`

// ferrante is the 2026 return of the Ferrante household of the design
// (final-ux: Portland, Oregon, joint return; Harold 62, Maria 60, Leo 19 a
// full-time student, Sofia 15), with the amounts of its pictures.
func ferrante() household {
	return household{
		year:   2026,
		people: ferrantePeople,
		sections: map[string]string{
			model.SectionProfile: `{
				"married": true, "filingStatus": "mfj",
				"address": {"street":"418 Alder Lane","apt":"","city":"Portland","state":"OR","zip":"97214","country":"","province":"","postalCode":""},
				"you": {"occupation":"Logistics manager","student":false,"usStatus":true,"presidentialFund":false,"canBeClaimed":false},
				"spouse": {"occupation":"Teacher","student":false,"usStatus":true,"presidentialFund":true,"canBeClaimed":false},
				"dependents": [
					{"person":"d-leo","notClaimed":false,"monthsLivedWithYou":12,"livedInUs":true,"student":true,"providedOwnSupport":false,"youProvidedSupport":true,"grossIncome":0,"filedJointReturn":false,"custody":""},
					{"person":"d-sofia","notClaimed":false,"monthsLivedWithYou":12,"livedInUs":true,"student":false,"providedOwnSupport":false,"youProvidedSupport":true,"grossIncome":0,"filedJointReturn":false,"custody":""}
				],
				"digitalAssets": false, "mainHomeInUs": true, "deduction": "auto",
				"refund": {"method":"deposit","applyToNextYear":0},
				"lifeEvents": ["employer","bankBrokerage","soldInvestments","retirementPayout","hsa","mortgage","college","charity"]}`,
			model.SectionCharity: `{"gifts":[
				{"id":"g1","organization":"St. Jude's","date":"2026-03-14","kind":"cash","amount":120000,"paidBy":"joint"},
				{"id":"g2","organization":"Food bank","date":"2026-09-28","kind":"cash","amount":50000,"paidBy":"joint"},
				{"id":"g3","organization":"Goodwill","date":"2026-06-02","kind":"items","amount":35000,"description":"Clothes, good condition","howAcquired":"purchase","valueMethod":"Thrift shop value","paidBy":"joint"}]}`,
			model.SectionAdjustments: `{"educator":[{"person":"spouse","amount":35000}]}`,
			model.SectionHSA: `{"people":[{"person":"taxpayer",
				"coverage":["family","family","family","family","family","family","family","family","family","family","family","family"],
				"medicareStart":"","contributions":[{"date":"2026-04-10","amount":600000,"note":""}],"fundingDistribution":0}]}`,
			model.SectionPrior: `{"agi":23100000,"totalTax":2860000,"fullYearReturn":true,"itemized":false,
				"shortTermLossCarryover":0,"longTermLossCarryover":0,"charityCarryovers":[],"iraBasis":[]}`,
			model.SectionPlanning: `{"takeHomeFloor":0,"plannedGifts":170000,
				"priorSocialSecurityWages":[{"person":"taxpayer","employer":"Brightline Logistics","employerEin":"12-3456789","amount":15840000}]}`,
		},
		docs: []rawDoc{
			{id: docHaroldW2, kind: model.KindW2, label: "W-2 Brightline", owner: "taxpayer", body: `{
				"status":"estimate","estimate":{"method":"payStub","asOf":"2026-10-23","raisePercent":0},
				"issuerName":"Brightline Logistics","issuerTin":"12-3456789",
				"box1":15200000,"box2":2430000,"box3":16200000,"box4":1004400,"box5":16200000,"box6":234900,
				"box12":[{"code":"D","amount":1000000,"year":0},{"code":"DD","amount":1824000,"year":0}],"retirementPlan":true,
				"states":[{"state":"OR","employerStateId":"0123456-7","stateWages":15200000,"stateTax":1120000,"localWages":0,"localTax":0,"locality":""}],
				"payStub":{"payDate":"2026-10-23","frequency":"biweekly","ytdGross":13707692,"ytdFederalTax":2056154,"ytdSocialSecurityTax":0,"ytdMedicareTax":0,
					"ytdRetirement":846154,"ytdRoth":0,"ytdBenefits":0,"ytdHsa":0,"takeHome":400400,"paychecksSoFar":0,"paychecksLeft":0}}`},
			{id: docMariaW2, kind: model.KindW2, label: "W-2 Lakeview", owner: "spouse", body: `{
				"status":"paper","issuerName":"Lakeview School District","issuerTin":"93-1234567",
				"box1":6288000,"box2":750000,"box3":6588000,"box4":408456,"box5":6588000,"box6":95526,
				"box12":[{"code":"E","amount":300000,"year":0}],"retirementPlan":true,
				"states":[{"state":"OR","employerStateId":"7654321-0","stateWages":6288000,"stateTax":565000,"localWages":0,"localTax":0,"locality":""}]}`},
			{id: docMeridian, kind: model.KindComposite, label: "Meridian statement", owner: "joint", body: `{
				"status":"paper","issuerName":"Meridian Brokerage","issuerTin":"98-7654321","accountNumber":"4471","corrected":false,
				"int":{"box1":214388,"box2":0,"box3":80612,"box4":0,"box8":0,"fatca":false,"states":[]},
				"div":{"box1a":1284763,"box1b":1120644,"box2a":391820,"box3":41209,"box4":0,"box5":0,"box7":0,"box12":0,"states":[]},
				"b":{"sales":[{"form8949Box":"D","description":"Long-term, cost reported (D)","dateAcquired":"various","dateSold":"various",
					"proceeds":14839255,"costBasis":14338831,"accruedMarketDiscount":0,"washSaleLossDisallowed":0,"term":"long",
					"collectibles":false,"qof":false,"federalTaxWithheld":0,"noncovered":false,"proceedsReported":"gross",
					"lossNotAllowed":false,"basisReported":true,"summary":true,"adjustmentCodes":"","adjustment":0}],
					"statementProceeds":14839255,"statementCostBasis":14338831,"box8":0,"box9":0,"box10":0,"box11":0,"box13":0,"fatca":false,"states":[]},
				"misc":null}`},
			{id: docMariaIRA, kind: model.Kind1099R, label: "1099-R Meridian IRA", owner: "spouse", body: `{
				"status":"paper","issuerName":"Meridian Brokerage","issuerTin":"98-7654321","accountNumber":"IRA-2231",
				"box1":800000,"box2a":800000,"taxableNotDetermined":true,"totalDistribution":false,"box4":80000,
				"box7":["7"],"iraSepSimple":true,"states":[],"afterTaxMoney":""}`},
			{id: docHarborBank, kind: model.Kind1098, label: "1098 Harbor Bank", owner: "joint", body: `{
				"status":"paper","issuerName":"Harbor Bank","box1":840000,"box2":31250000,"box3":"2019-06-14","box5":0,"box6":0,
				"box10":"Property tax 4,250.00","propertyTax":425000,"homeType":"main","usedForHome":true}`},
			{id: docTuition, kind: model.Kind1098T, label: "1098-T State University", owner: "d-leo", body: `{
				"status":"expected","issuerName":"State University","issuerTin":""}`},
			{id: docHSABank, kind: model.Kind5498SA, label: "5498-SA HSA Bank", owner: "taxpayer", body: `{
				"status":"paper","issuerName":"HSA Bank","box2":600000,"box3":0,"box5":1543300,"accountType":"hsa"}`},
		},
	}
}

func abs64(v int64) int64 {
	if v < 0 {
		return -v
	}
	return v
}

func mustJSON(t *testing.T, v any) json.RawMessage {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

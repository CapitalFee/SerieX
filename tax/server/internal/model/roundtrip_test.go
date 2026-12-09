package model

import (
	"bytes"
	"encoding/json"
	"fmt"
	"reflect"
	"testing"
)

// sample is a realistic body: the Ferrante household of the design, with the
// amounts of its pictures (final screen design, sections 3.4 and 3.5, and
// proposal A, sections 6.1 and 6.2).
type sample struct {
	name, kind, section string
	identity            bool
	year                int
	body                string
}

var samples = []sample{
	{name: "people", section: SectionPeople, body: `{
		"taxpayer": {"firstName":"Harold","middleInitial":"J","lastName":"Ferrante","suffix":"","birthDate":"1974-03-02",
			"deathDate":"","idKind":"ssn","blind":false,"disabled":false},
		"spouse": {"firstName":"Maria","middleInitial":"","lastName":"Ferrante","suffix":"","birthDate":"1977-08-19",
			"deathDate":"","idKind":"ssn","blind":false,"disabled":false},
		"dependents": [
			{"id":"d-leo","firstName":"Leo","middleInitial":"","lastName":"Ferrante","suffix":"","birthDate":"2014-05-11",
				"deathDate":"","idKind":"ssn","blind":false,"disabled":false,"relationship":"son","citizenship":"usCitizen"},
			{"id":"d-sofia","firstName":"Sofia","middleInitial":"","lastName":"Ferrante","suffix":"","birthDate":"2017-01-30",
				"deathDate":"","idKind":"ssn","blind":false,"disabled":false,"relationship":"daughter","citizenship":"usCitizen"}
		]}`},
	{name: "profile 2026", section: SectionProfile, year: 2026, body: `{
		"married": true, "filingStatus": "mfj",
		"address": {"street":"418 Alder Lane","apt":"","city":"Portland","state":"OR","zip":"97214","country":"","province":"","postalCode":""},
		"you": {"occupation":"Logistics manager","student":false,"usStatus":true,"presidentialFund":false,"canBeClaimed":false},
		"spouse": {"occupation":"Teacher","student":false,"usStatus":true,"presidentialFund":true,"canBeClaimed":false},
		"dependents": [
			{"person":"d-leo","notClaimed":false,"monthsLivedWithYou":12,"livedInUs":true,"student":false,"providedOwnSupport":false,
				"youProvidedSupport":null,"grossIncome":0,"filedJointReturn":false,"custody":""},
			{"person":"d-sofia","notClaimed":false,"monthsLivedWithYou":12,"livedInUs":true,"student":false,"providedOwnSupport":false,
				"youProvidedSupport":null,"grossIncome":0,"filedJointReturn":false,"custody":""}
		],
		"digitalAssets": false, "mainHomeInUs": true, "deduction": "auto",
		"refund": {"method":"deposit","applyToNextYear":0},
		"designee": {"allow":false,"name":"","phone":"","pin":""},
		"lifeEvents": ["employer","bankBrokerage","soldInvestments","retirementPayout","hsa","mortgage","college","charity"],
		"notCovered": []}`},
	{name: "Harold's W-2 from Brightline", kind: KindW2, year: 2026, body: `{
		"status":"paper","estimate":null,"note":"",
		"issuerName":"Brightline Logistics","issuerTin":"12-3456789","controlNumber":"",
		"box1":12840000,"box2":1980000,"box3":13840000,"box4":858080,"box5":13840000,"box6":200680,
		"box7":0,"box8":0,"box10":0,"box11":0,
		"box12":[{"code":"D","amount":1000000,"year":0},{"code":"DD","amount":1824000,"year":0}],
		"statutoryEmployee":false,"retirementPlan":true,"thirdPartySickPay":false,
		"box14":[],"box14b":[],
		"states":[{"state":"OR","employerStateId":"0123456-7","stateWages":12840000,"stateTax":1027200,"localWages":0,"localTax":0,"locality":""}],
		"payStub":null}`},
	{name: "Maria's W-2 estimated from a pay stub", kind: KindW2, year: 2026, body: `{
		"status":"estimate","estimate":{"method":"payStub","asOf":"2026-10-23","raisePercent":0},"note":"",
		"issuerName":"Lakeview School District","issuerTin":"","controlNumber":"",
		"box1":8640000,"box2":1210000,"box3":8640000,"box4":535680,"box5":8640000,"box6":125280,
		"box12":[],"retirementPlan":true,
		"payStub":{"payDate":"2026-10-23","frequency":"biweekly","ytdGross":7310769,"ytdFederalTax":1023846,
			"ytdSocialSecurityTax":453268,"ytdMedicareTax":106006,"ytdRetirement":0,"ytdRoth":0,"ytdBenefits":0,"ytdHsa":0,
			"takeHome":250000,"paychecksSoFar":0,"paychecksLeft":0}}`},
	{name: "Harold's 2025 W-2 with overtime", kind: KindW2, year: 2025, body: `{
		"status":"paper","issuerName":"Brightline Logistics","issuerTin":"123456789",
		"box1":12100000,"box2":1850000,"box3":13000000,"box4":806000,"box5":13000000,"box6":188500,
		"box12":[{"code":"D","amount":900000,"year":0}],"retirementPlan":true,
		"box14":[{"label":"OT PREMIUM","amount":240000}],"qualifiedOvertime":240000}`},
	{name: "Meridian brokerage statement", kind: KindComposite, year: 2026, body: `{
		"status":"paper","note":"",
		"issuerName":"Meridian Brokerage","issuerTin":"98-7654321","accountNumber":"4471","corrected":false,
		"int":{"box1":214388,"box2":0,"box3":80612,"box4":0,"box8":0,"fatca":false,"states":[]},
		"div":{"box1a":1284763,"box1b":1120644,"box2a":391820,"box3":41209,"box4":0,"box5":0,"box7":2155,"box8":"Various","box12":0,"states":[]},
		"b":{"sales":[{"form8949Box":"D","description":"Long-term, cost reported (D)","dateAcquired":"various","dateSold":"various",
			"proceeds":14839255,"costBasis":14338831,"accruedMarketDiscount":0,"washSaleLossDisallowed":0,"term":"long",
			"collectibles":false,"qof":false,"federalTaxWithheld":0,"noncovered":false,"proceedsReported":"gross",
			"lossNotAllowed":false,"basisReported":true,"summary":true,"adjustmentCodes":"","adjustment":0}],
			"box8":0,"box9":0,"box10":0,"box11":0,"box13":0,"fatca":false,"states":[]},
		"r":{"person":"spouse","box1":800000,"box2a":800000,"taxableNotDetermined":true,"totalDistribution":false,"box4":80000,
			"box7":["7"],"iraSepSimple":true,"states":[{"state":"OR","stateId":"","tax":40000,"income":800000}],"afterTaxMoney":""},
		"misc":null}`},
	{name: "Harold's old 401(k) rolled over", kind: Kind1099R, year: 2026, body: `{
		"status":"paper","issuerName":"Fidelity Plan Services","issuerTin":"04-3523567","accountNumber":"2231",
		"box1":4200000,"box2a":0,"taxableNotDetermined":false,"totalDistribution":true,"box4":0,
		"box7":["G"],"iraSepSimple":false,"states":[],"rolledOver":0,"afterTaxMoney":"no"}`},
	{name: "Harbor Bank mortgage", kind: Kind1098, year: 2026, body: `{
		"status":"paper","issuerName":"Harbor Bank","box1":984200,"box2":31250000,"box3":"2019-06-14","box5":0,"box6":0,
		"box10":"Property tax 4,250.00","propertyTax":425000,"homeType":"main","usedForHome":true}`},
	{name: "tuition statement still expected", kind: Kind1098T, year: 2026, body: `{
		"status":"expected","issuerName":"State University","issuerTin":"","note":"Usually arrives in January"}`},
	{name: "HSA contributions", kind: Kind5498SA, year: 2026, body: `{
		"status":"paper","issuerName":"HSA Bank","box2":698200,"box3":0,"box5":1543300,"accountType":"hsa"}`},
	{name: "a 2026 contractor form with tips", kind: Kind1099NEC, year: 2026, body: `{
		"status":"paper","issuerName":"Rideshare Co","box1":3000000,"box1b":400000,"box1c":["302"],"box1d":0,
		"box4":0,"reportAs":"business","businessId":"b-driving"}`},
	{name: "Social Security", kind: KindSSA1099, year: 2026, body: `{
		"status":"paper","box3":2400000,"box4":0,"box5":2400000,"box6":240000,"medicarePartB":243600,"medicarePartD":0}`},
	{name: "gifts", section: SectionCharity, year: 2026, body: `{"gifts":[
		{"id":"g1","organization":"St. Jude's","date":"2026-03-14","kind":"cash","amount":120000},
		{"id":"g2","organization":"Food bank","date":"2026-09-28","kind":"cash","amount":50000},
		{"id":"g3","organization":"Goodwill","date":"2026-06-02","kind":"items","amount":35000,"description":"Clothes, good condition",
			"howAcquired":"purchase","valueMethod":"Thrift shop value"}]}`},
	{name: "HSA coverage", section: SectionHSA, year: 2026, body: `{"people":[{"person":"taxpayer",
		"coverage":["family","family","family","family","family","family","family","family","family","family","family","family"],
		"medicareStart":"","contributions":[{"date":"2026-04-10","amount":100000,"note":""},{"date":"2027-04-12","amount":275000,"note":"From plan Max savings, added Apr 12, 2027"}],"fundingDistribution":0}]}`},
	{name: "last year", section: SectionPrior, year: 2026, body: `{"agi":23100000,"totalTax":2860000,"fullYearReturn":true,
		"itemized":false,"shortTermLossCarryover":0,"longTermLossCarryover":-180000,
		"charityCarryovers":[],"iraBasis":[{"person":"spouse","traditional":0,"rothContributions":1200000,"rothConversions":0}]}`},
	{name: "Harold's IRA contributions", section: SectionIRA, year: 2026, body: `{"people":[{"person":"taxpayer",
		"contributions":[{"kind":"roth","date":"2026-03-02","amount":750000,"note":""}],"yearEndValue":4200000,"able":0}]}`},
	{name: "crypto sales", kind: Kind1099DA, year: 2026, body: `{
		"status":"paper","origin":"typed","issuerName":"Coin Exchange","issuerTin":"45-6789012",
		"sales":[{"form8949Box":"J","assetCode":"","assetName":"Bitcoin","units":"0.0153","dateAcquired":"2023-06-01","dateSold":"2026-08-14",
			"proceeds":152300,"costBasis":41000,"basisReported":true,"proceedsReported":"gross","term":"long","cashOnly":true,
			"aggregate":"","aggregateTransactions":0,"nftFirstSales":0,"unitsTransferredIn":"","transferInDate":""}],
		"statementProceeds":152300,"statementCostBasis":41000,"states":[]}`},
	{name: "Treasury bond discount", kind: Kind1099OID, year: 2026, body: `{
		"status":"paper","issuerName":"Meridian Brokerage","box1":0,"box2":0,"box8":41250,"box11":0,"box7":"US TREASURY BILL 0% 03/2027"}`},
	{name: "slot machine win", kind: KindW2G, year: 2026, body: `{
		"status":"paper","issuerName":"River Casino","box1":250000,"box2":"2026-07-04","box3":"Slot machine","box4":0,
		"state":"OR","stateId":"","box14":250000,"box15":0}`},
	{name: "car loan 2026", kind: Kind1098VLI, year: 2026, body: `{
		"status":"paper","issuerName":"Harbor Auto Finance","box1":312000,"box2a":2025,"box2b":"Ford","box2c":"Maverick",
		"box2d":"3FTTW8E31PRA00001","box3a":"2025-06-20","box4":2650000,"box6":true,"box7":true,
		"businessInterest":0,"personalUse":true}`},
	{name: "car loan 2025 lender statement", kind: Kind1098VLI, year: 2025, body: `{
		"status":"paper","issuerName":"Harbor Auto Finance","box1":168000,"box2d":"3FTTW8E31PRA00001","box3a":"2025-06-20",
		"originalUse":true,"assembledInUs":true,"personalUse":true}`},
	{name: "home sale form", kind: KindNotCovered, year: 2026, body: `{
		"status":"paper","form":"1099s","formName":"","issuerName":"Valley Title Company","note":"Sold the condo in May"}`},
	{name: "planning details", section: SectionPlanning, year: 2026, body: `{
		"chosenPlan":"plan-max","takeHomeFloor":150000,
		"investments":[{"id":"h1","account":"Meridian 4471","description":"Total International fund","term":"long","value":1840000,"costBasis":3032200}],
		"retirementBalances":[{"person":"spouse","kind":"traditionalIra","balance":9100000}],
		"priorSocialSecurityWages":[{"person":"taxpayer","employer":"Brightline Logistics","employerEin":"12-3456789","amount":15840000}],
		"plannedGifts":170000,"unpaidBills":[{"kind":"propertyTax","description":"Second half","amount":280000,"dueDate":"2027-05-15"}],
		"stepsDone":{"plan-max:s1":"2026-11-04"}}`},
	{name: "Maria's 2025 W-2 from a restaurant job with tips she didn't report", kind: KindW2, year: 2025, body: `{
		"status":"paper","issuerName":"Alder Street Bistro","issuerTin":"93-1234567",
		"box1":3100000,"box2":210000,"box3":3100000,"box4":192200,"box5":3100000,"box6":44950,"box7":900000,"box8":150000,
		"box12":[],"retirementPlan":false,"qualifiedTips":900000,
		"unreportedTips":{"received":1400000,"reported":900000,"under20":12000,"qualified":1400000},"payStub":null}`},
	{name: "a 2025 rideshare form with tips and no tips box", kind: Kind1099NEC, year: 2025, body: `{
		"status":"paper","issuerName":"Rideshare Co","issuerTin":"45-1234567","box1":3000000,"box4":0,
		"reportAs":"business","businessId":"b-driving","qualifiedTips":400000,"qualifiedOvertime":0}`},
	{name: "alimony and a car loan", section: SectionAdjustments, year: 2026, body: `{
		"educator":[{"person":"spouse","amount":35000}],
		"alimonyPaid":[{"id":"a1","recipient":"Dana Ruiz","amount":1200000,"agreementDate":"2016-05-02"}],
		"carLoans":[{"id":"c1","vin":"3FTTW8E31PRA00001","lender":"Harbor Auto Finance","loanDate":"2025-06-20",
			"interest":312000,"businessInterest":0,"originalUse":true,"assembledInUs":true,"personalUse":true}]}`},
	{name: "estimated payments, one shared with a former spouse", section: SectionEstimates, year: 2026, body: `{
		"payments":[{"date":"2026-04-15","amount":150000,"status":"paid","paidBy":"taxpayer"},
			{"date":"2027-01-15","amount":150000,"status":"planned","paidBy":"taxpayer"}],
		"appliedFromPriorYear":0,"jointWithFormerSpouse":true}`},
	{name: "child care", section: SectionChildcare, year: 2026, body: `{
		"providers":[{"id":"p-oaks","name":"Little Oaks Center","address":"40 Elm St, Portland, OR","ein":"94-1234567",
			"taxExempt":false,"householdEmployee":false,"amountPaid":480000},
			{"id":"p-rosa","name":"Rosa Diaz","address":"9 Pine Ave, Portland, OR","ein":"","taxExempt":false,
			"householdEmployee":false,"amountPaid":120000}],
		"persons":[{"person":"d-sofia","disabledOver12":false,"amount":600000}],
		"priorYearExpensesPaid":0,"gracePeriodCarryover":0,"forfeited":0,"mfsException":false}`},
	{name: "printing: vouchers and the filed return", section: SectionPrint, year: 2026, body: `{
		"rememberIdentity":true,"copy":"final",
		"vouchers":{"choice":"chosen","amount1":150000,"amount2":150000,"amount3":150000,"amount4":150000},
		"extension":{"include":false,"paying":0,"outOfCountry":false},
		"history":[{"at":"2027-04-02T10:15:00-07:00","copy":"final","scenarioId":"","fileName":"Ferrante household 2026 Form 1040 FINAL - mail to IRS.pdf",
			"pages":10,"totalTax":3093200,"refund":166800,"owed":0}],
		"filed":{"date":"2027-04-10","method":"mail","note":"Certified mail","lines":{"f1040.11a":24125000,"f1040.24a":3093200,"f1040.34":166800}},
		"reopened":[]}`},
	{name: "identity numbers for a print", identity: true, body: `{
		"people":[{"person":"taxpayer","ssn":"123-45-6789","ipPin":""},{"person":"spouse","ssn":"987-65-4321","ipPin":"654321"},
			{"person":"d-leo","ssn":"","ipPin":""}],
		"formerSpouseSsn":"","alimony":[{"id":"a1","ssn":"234-56-7890"}],"mortgagePayeeSsn":"",
		"careProviders":[{"id":"p-rosa","ssn":"456-78-9012"}],
		"refund":{"routingNumber":"021000021","accountNumber":"4471-0099","accountType":"checking"}}`},
	{name: "plan Max savings", year: 2026, body: `{"strategies":[
		{"id":"s1","type":"workplaceRetirement","enabled":true,"params":{"person":"taxpayer","extra":1450000}},
		{"id":"s2","type":"harvestLosses","enabled":true,"params":{"amount":1192200}},
		{"id":"s3","type":"bunchCharity","enabled":true,"params":{"fromNextYear":600000}},
		{"id":"s4","type":"rothConversion","enabled":false,"params":{"amount":2000000}}],"notes":"Max savings"}`},
}

func (s sample) validate() error {
	var v Validator
	switch {
	case s.kind != "":
		return v.Document(s.year, s.kind, json.RawMessage(s.body))
	case s.section != "":
		return v.Section(s.year, s.section, json.RawMessage(s.body))
	case s.identity:
		return ValidateIdentity(json.RawMessage(s.body))
	}
	return v.Scenario(s.year, json.RawMessage(s.body))
}

func (s sample) value() any {
	switch {
	case s.kind != "":
		return newDocument(s.kind)
	case s.section != "":
		return newSection(s.section)
	case s.identity:
		return &Identity{}
	}
	return &Scenario{}
}

func TestSamplesAreValid(t *testing.T) {
	for _, s := range samples {
		if err := s.validate(); err != nil {
			t.Errorf("%s: %v", s.name, err)
		}
	}
}

func TestSamplesRoundTrip(t *testing.T) {
	for _, s := range samples {
		if err := roundTrip([]byte(s.body), s.value()); err != nil {
			t.Errorf("%s: %v", s.name, err)
		}
	}
	// the typed values hold what was typed
	var w FormW2
	if err := json.Unmarshal([]byte(samples[2].body), &w); err != nil {
		t.Fatal(err)
	}
	if w.Wages != 12840000 || w.FederalWithheld != 1980000 || len(w.Codes) != 2 || w.Codes[0].Code != "D" ||
		w.Codes[0].Amount != 1000000 || !w.RetirementPlan || w.States[0].StateTax != 1027200 {
		t.Fatalf("decoded W-2 = %+v", w)
	}
	var c CompositeStatement
	if err := json.Unmarshal([]byte(samples[5].body), &c); err != nil {
		t.Fatal(err)
	}
	if c.DIV.OrdinaryDividends != 1284763 || c.INT.TreasuryInterest != 80612 || c.B.Sales[0].Proceeds != 14839255 || c.MISC != nil {
		t.Fatalf("decoded composite = %+v", c)
	}
	// Maria's IRA payout inside the joint statement, as the design shows it
	if c.R == nil || c.R.Person != PersonSpouse || c.R.Gross != 800000 || c.R.FederalWithheld != 80000 || !c.R.TaxableNotDetermined {
		t.Fatalf("decoded composite 1099-R part = %+v", c.R)
	}
	if err := CheckOwner(KindComposite, OwnerJoint, json.RawMessage(samples[5].body)); err != nil {
		t.Fatalf("joint Meridian statement: %v", err)
	}
	var sc Scenario
	if err := json.Unmarshal([]byte(samples[len(samples)-1].body), &sc); err != nil {
		t.Fatal(err)
	}
	if len(sc.Strategies) != 4 || sc.Strategies[3].Enabled || string(sc.Strategies[0].Params) != `{"person":"taxpayer","extra":1450000}` {
		t.Fatalf("decoded scenario = %+v", sc)
	}
}

// TestFullBodiesRoundTrip: a body with every field set decodes into its Go
// type and encodes back to the same JSON, in every year.
func TestFullBodiesRoundTrip(t *testing.T) {
	for _, tg := range targets() {
		for _, year := range tg.yearsOf() {
			body := mustJSON(t, fullBody(tg, year))
			v := reflect.New(tg.goType).Interface()
			if err := roundTrip(body, v); err != nil {
				t.Errorf("%s %d: %v", tg.name, year, err)
			}
		}
	}
}

// roundTrip decodes body into v, encodes v again and compares: every value of
// the body must come back unchanged, and fields the body left out must come
// back as zero values.
func roundTrip(body []byte, v any) error {
	dec := json.NewDecoder(bytes.NewReader(body))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		return fmt.Errorf("decode: %w", err)
	}
	again, err := json.Marshal(v)
	if err != nil {
		return fmt.Errorf("encode: %w", err)
	}
	var a, b any
	_ = json.Unmarshal(body, &a)
	_ = json.Unmarshal(again, &b)
	return sameJSON("", a, b)
}

func sameJSON(path string, want, got any) error {
	switch w := want.(type) {
	case map[string]any:
		g, ok := got.(map[string]any)
		if !ok {
			return fmt.Errorf("%s: came back as %v", path, got)
		}
		for k, wv := range w {
			if err := sameJSON(path+"."+k, wv, g[k]); err != nil {
				return err
			}
		}
		for k, gv := range g {
			if _, ok := w[k]; !ok && !zeroJSON(gv) {
				return fmt.Errorf("%s.%s: appeared as %v", path, k, gv)
			}
		}
		return nil
	case []any:
		g, ok := got.([]any)
		if !ok || len(g) != len(w) {
			return fmt.Errorf("%s: %v came back as %v", path, want, got)
		}
		for i := range w {
			if err := sameJSON(fmt.Sprintf("%s.%d", path, i), w[i], g[i]); err != nil {
				return err
			}
		}
		return nil
	}
	if !reflect.DeepEqual(want, got) {
		return fmt.Errorf("%s: %v came back as %v", path, want, got)
	}
	return nil
}

func zeroJSON(v any) bool {
	switch x := v.(type) {
	case nil:
		return true
	case bool:
		return !x
	case float64:
		return x == 0
	case string:
		return x == ""
	case []any:
		return len(x) == 0
	case map[string]any:
		for _, e := range x {
			if !zeroJSON(e) {
				return false
			}
		}
		return true
	}
	return false
}

// Package taxdata holds the federal amounts SerieX Tax needs for each tax year
// (2025, 2026 and 2027): tax brackets, standard deduction, capital gain rate
// breakpoints, phase-outs and limits. They live in embedded JSON files, one per
// year, where every value carries its source (a document from sources.json plus
// the page or section) and a status:
//
//   - final: published by the IRS or written in the law;
//   - draft: shown only on an IRS draft form or publication;
//   - derived: worked out from published amounts by a rule the law states;
//   - estimate: not published yet (2027 inflation amounts); SerieX estimated it
//     and says how in the note.
//
// The files are read strictly: a missing value, an unknown key, a missing
// filing status or an unknown source is an error, so a typo cannot drop a value.
package taxdata

import (
	"bytes"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"path"
	"reflect"
	"sort"
	"strconv"
	"strings"
	"sync"
	"testing"
)

//go:embed data/*.json
var dataFS embed.FS

// Status of a value; see the package comment.
type Status string

const (
	Final    Status = "final"
	Draft    Status = "draft"
	Derived  Status = "derived"
	Estimate Status = "estimate"
)

// Meta is the source and status of one value.
type Meta struct {
	Status Status `json:"status"`
	Doc    string `json:"doc"`
	At     string `json:"at"`
	Note   string `json:"note,omitempty"`
	// Filled from sources.json when the year is loaded.
	URL   string `json:"-"`
	Title string `json:"-"`
}

func (m *Meta) meta() *Meta { return m }

// Source returns "URL, at" for display and explanations.
func (m Meta) Source() string {
	if m.At == "" {
		return m.URL
	}
	return m.URL + ", " + m.At
}

// Param is one value with its source and status.
type Param[T any] struct {
	Meta
	Value T `json:"value"`
}

// Year holds every amount of one tax year.
type Year struct {
	Year int `json:"year"`
	// Summary says in one sentence how final the year's amounts are.
	Summary string `json:"summary"`

	Ordinary          Ordinary          `json:"ordinary"`
	Standard          Standard          `json:"standard"`
	CapitalGains      CapitalGains      `json:"capitalGains"`
	Kiddie            Kiddie            `json:"kiddie"`
	Schedule1A        Schedule1A        `json:"schedule1A"`
	Itemized          Itemized          `json:"itemized"`
	Adjustments       Adjustments       `json:"adjustments"`
	ChildCredit       ChildCredit       `json:"childCredit"`
	SocialSecurity    SocialSecurity    `json:"socialSecurity"`
	Payroll           Payroll           `json:"payroll"`
	ForeignTax        ForeignTax        `json:"foreignTax"`
	EarlyDistribution EarlyDistribution `json:"earlyDistribution"`
}

// Bracket is one row of a rate schedule: income over Over is taxed at Rate,
// and BaseTax is the tax on exactly Over.
type Bracket struct {
	Over    Money `json:"over"`
	Rate    Rate  `json:"rate"`
	BaseTax Money `json:"baseTax"`
}

type Ordinary struct {
	// Brackets are the rate schedules (IRC 1(j)); qss uses the mfj schedule.
	Brackets Param[ByStatus[[]Bracket]] `json:"brackets"`
	// TaxTableCutoff: below it the tax comes from the Tax Table (row midpoint),
	// at or above it from the Tax Computation Worksheet.
	TaxTableCutoff Param[Money] `json:"taxTableCutoff"`
}

type Standard struct {
	Basic      Param[ByStatus[Money]] `json:"basic"`
	Additional Param[ByStatus[Money]] `json:"additional"` // per box: age 65 or blind
	// Dependents: the larger of DependentMinimum or earned income plus
	// DependentEarnedIncomeAddOn, never more than the basic amount.
	DependentMinimum           Param[Money] `json:"dependentMinimum"`
	DependentEarnedIncomeAddOn Param[Money] `json:"dependentEarnedIncomeAddOn"`
	// Age65BornBefore: someone born before this date counts as 65 or older.
	Age65BornBefore Param[Date] `json:"age65BornBefore"`
}

// CGRates are the capital gain rates of IRC 1(h).
type CGRates struct {
	Fifteen          Rate `json:"fifteen"`
	Twenty           Rate `json:"twenty"`
	Unrecaptured1250 Rate `json:"unrecaptured1250"`
	Collectibles     Rate `json:"collectibles"`
}

type CapitalGains struct {
	ZeroRateMax    Param[ByStatus[Money]] `json:"zeroRateMax"`
	FifteenRateMax Param[ByStatus[Money]] `json:"fifteenRateMax"`
	// SDTWLine19 is the Schedule D Tax Worksheet line 19 amount (the top of the
	// 24% bracket).
	SDTWLine19 Param[ByStatus[Money]] `json:"sdtwLine19"`
	Rates      Param[CGRates]         `json:"rates"`
	// LossLimit is the most net capital loss deductible in a year.
	LossLimit Param[MFSOther] `json:"lossLimit"`
}

type Kiddie struct {
	// UnearnedIncomeThreshold: a child with more unearned income may owe tax at
	// the parent's rate (Form 8615).
	UnearnedIncomeThreshold Param[Money] `json:"unearnedIncomeThreshold"`
}

type Schedule1A struct {
	TipsMax           Param[Money]      `json:"tipsMax"`
	TipsThreshold     Param[JointOther] `json:"tipsThreshold"`
	TipsPhaseOut      Param[PhaseStep]  `json:"tipsPhaseOut"`
	OvertimeMax       Param[JointOther] `json:"overtimeMax"`
	OvertimeThreshold Param[JointOther] `json:"overtimeThreshold"`
	OvertimePhaseOut  Param[PhaseStep]  `json:"overtimePhaseOut"`
	CarLoanMax        Param[Money]      `json:"carLoanMax"`
	CarLoanThreshold  Param[JointOther] `json:"carLoanThreshold"`
	CarLoanPhaseOut   Param[PhaseStep]  `json:"carLoanPhaseOut"`
	SeniorAmount      Param[Money]      `json:"seniorAmount"`
	SeniorThreshold   Param[JointOther] `json:"seniorThreshold"`
	SeniorRate        Param[Rate]       `json:"seniorRate"`
	SeniorBornBefore  Param[Date]       `json:"seniorBornBefore"`
}

// MortgageInsurance is the deduction for mortgage insurance premiums and its
// phase-out (Schedule A line 8d).
type MortgageInsurance struct {
	Deductible  bool     `json:"deductible"`
	Threshold   MFSOther `json:"threshold"`
	Step        MFSOther `json:"step"`
	RatePerStep Rate     `json:"ratePerStep"`
}

// CharityLimits are the percentage-of-income limits of IRC 170(b).
type CharityLimits struct {
	Cash             Rate `json:"cash"`             // cash to 50% organizations
	Noncash          Rate `json:"noncash"`          // other gifts to 50% organizations
	ThirtyPercent    Rate `json:"thirtyPercent"`    // gifts to other organizations
	CapitalGain      Rate `json:"capitalGain"`      // capital gain property to 50% organizations
	CapitalGainOther Rate `json:"capitalGainOther"` // capital gain property to other organizations
	// CashCarveOut: from 2026, cash gifts up to this share of income do not
	// reduce the room for gifts to other organizations.
	CashCarveOut Rate `json:"cashCarveOut"`
}

type Itemized struct {
	MedicalFloor Param[Rate] `json:"medicalFloor"`
	// SALTCap and SALTFloor are full amounts; the worksheet halves its result
	// for married filing separately.
	SALTCap            Param[Money]             `json:"saltCap"`
	SALTFloor          Param[Money]             `json:"saltFloor"`
	SALTThreshold      Param[MFSOther]          `json:"saltThreshold"`
	SALTPhaseDownRate  Param[Rate]              `json:"saltPhaseDownRate"`
	MortgageLimit      Param[MFSOther]          `json:"mortgageLimit"`
	MortgageLimitOld   Param[MFSOther]          `json:"mortgageLimitOld"`
	MortgageInsurance  Param[MortgageInsurance] `json:"mortgageInsurance"`
	CharityLimits      Param[CharityLimits]     `json:"charityLimits"`
	CharityFloor       Param[Rate]              `json:"charityFloor"`
	NonItemizerCharity Param[JointOther]        `json:"nonItemizerCharity"`
	// The overall limit on itemized deductions from 2026 (IRC 68): the
	// factor of the law (2/37), used by default, and the 5.4% factor the IRS
	// worksheets published so far print, kept as a switch.
	OverallLimitApplies         Param[bool]            `json:"overallLimitApplies"`
	OverallLimitStart           Param[ByStatus[Money]] `json:"overallLimitStart"`
	OverallLimitFactor          Param[Rate]            `json:"overallLimitFactor"`
	OverallLimitWorksheetFactor Param[Rate]            `json:"overallLimitWorksheetFactor"`
	GamblingLossShare           Param[Rate]            `json:"gamblingLossShare"`
}

// IRAPhaseOut is where the traditional IRA deduction phases out for people
// covered by a workplace retirement plan.
type IRAPhaseOut struct {
	CoveredSingle PhaseRange `json:"coveredSingle"` // single, hoh, mfs who lived apart all year
	CoveredJoint  PhaseRange `json:"coveredJoint"`  // mfj, qss: the contributor is covered
	SpouseCovered PhaseRange `json:"spouseCovered"` // mfj: only the other spouse is covered
	MFS           PhaseRange `json:"mfs"`           // mfs who lived with the spouse
}

// StudentLoanPhaseOut is where the student loan interest deduction phases out.
type StudentLoanPhaseOut struct {
	Single PhaseRange `json:"single"` // single, hoh, qss
	Joint  PhaseRange `json:"joint"`
}

type Adjustments struct {
	EducatorLimit       Param[Money]               `json:"educatorLimit"`
	IRALimit            Param[Money]               `json:"iraLimit"`
	IRACatchUp          Param[Money]               `json:"iraCatchUp"`
	IRAPhaseOut         Param[IRAPhaseOut]         `json:"iraPhaseOut"`
	StudentLoanMax      Param[Money]               `json:"studentLoanMax"`
	StudentLoanPhaseOut Param[StudentLoanPhaseOut] `json:"studentLoanPhaseOut"`
	// AlimonyCutoff: alimony is deductible (and taxable to the recipient) only
	// under agreements signed on or before this date.
	AlimonyCutoff Param[Date] `json:"alimonyCutoff"`
}

type ChildCredit struct {
	PerChild          Param[Money]      `json:"perChild"`
	PerOtherDependent Param[Money]      `json:"perOtherDependent"`
	RefundableMax     Param[Money]      `json:"refundableMax"`
	Threshold         Param[JointOther] `json:"threshold"`
	PhaseOut          Param[PhaseStep]  `json:"phaseOut"`
	EarnedIncomeFloor Param[Money]      `json:"earnedIncomeFloor"`
	EarnedIncomeRate  Param[Rate]       `json:"earnedIncomeRate"`
	// AltMinimumChildren: with this many qualifying children the refundable
	// part may use social security and Medicare taxes paid (Part II-B).
	AltMinimumChildren Param[int] `json:"altMinimumChildren"`
	AgeLimit           Param[int] `json:"ageLimit"` // a qualifying child is under this age at year end
}

type SocialSecurity struct {
	// Base: 32,000 joint, 25,000 others (0 for mfs who lived with the spouse).
	Base Param[JointOther] `json:"base"`
	// SecondTier: 12,000 joint, 9,000 others (the worksheet's line 10).
	SecondTier Param[JointOther] `json:"secondTier"`
	FirstRate  Param[Rate]       `json:"firstRate"`
	SecondRate Param[Rate]       `json:"secondRate"`
}

type Payroll struct {
	SSWageBase Param[Money] `json:"ssWageBase"`
	SSRate     Param[Rate]  `json:"ssRate"`
}

type ForeignTax struct {
	// NoFormLimit: foreign tax up to this amount can be claimed without Form 1116.
	NoFormLimit Param[JointOther] `json:"noFormLimit"`
}

type EarlyDistribution struct {
	Rate Param[Rate] `json:"rate"`
}

// SourceDoc is one entry of sources.json.
type SourceDoc struct {
	Title string `json:"title"`
	URL   string `json:"url"`
}

var (
	loadOnce sync.Once
	loadErr  error
	years    = map[int]*Year{}
	sources  = map[string]SourceDoc{}
)

func init() {
	ensureLoaded()
	if loadErr != nil {
		if testing.Testing() {
			panic(loadErr)
		}
		log.Printf("taxdata: %v", loadErr)
	}
}

func ensureLoaded() { loadOnce.Do(func() { loadErr = loadAll() }) }

func loadAll() error {
	raw, err := dataFS.ReadFile("data/sources.json")
	if err != nil {
		return fmt.Errorf("tax data sources: %w", err)
	}
	if err := decodeInto(raw, &sources, "sources.json"); err != nil {
		return fmt.Errorf("tax data sources: %w", err)
	}
	for id, s := range sources {
		if s.Title == "" || !strings.HasPrefix(s.URL, "https://") {
			return fmt.Errorf("tax data sources: %q needs a title and an https URL", id)
		}
	}
	entries, err := dataFS.ReadDir("data")
	if err != nil {
		return err
	}
	var errs []string
	for _, e := range entries {
		name := e.Name()
		if name == "sources.json" || !strings.HasSuffix(name, ".json") {
			continue
		}
		raw, err := dataFS.ReadFile(path.Join("data", name))
		if err != nil {
			errs = append(errs, err.Error())
			continue
		}
		y, err := parseYear(raw)
		if err != nil {
			errs = append(errs, fmt.Sprintf("data/%s: %v", name, err))
			continue
		}
		if strconv.Itoa(y.Year) != strings.TrimSuffix(name, ".json") {
			errs = append(errs, fmt.Sprintf("data/%s: year %d does not match the file name", name, y.Year))
			continue
		}
		years[y.Year] = y
	}
	if len(errs) > 0 {
		return errors.New("built-in tax data is invalid: " + strings.Join(errs, "; "))
	}
	if len(years) == 0 {
		return errors.New("no built-in tax data found")
	}
	return nil
}

func parseYear(raw []byte) (*Year, error) {
	var y Year
	if err := decodeInto(raw, &y, "year"); err != nil {
		return nil, err
	}
	if y.Year < 2025 || y.Year > 2100 {
		return nil, fmt.Errorf("invalid year %d", y.Year)
	}
	var errs []string
	walk(reflect.ValueOf(&y).Elem(), "", func(p string, m *Meta, _ reflect.Value) {
		switch m.Status {
		case Final, Draft, Derived, Estimate:
		default:
			errs = append(errs, fmt.Sprintf("%s: unknown status %q", p, m.Status))
		}
		doc, ok := sources[m.Doc]
		if !ok {
			errs = append(errs, fmt.Sprintf("%s: unknown source %q", p, m.Doc))
		}
		if strings.TrimSpace(m.At) == "" {
			errs = append(errs, fmt.Sprintf("%s: the page or section of the source is missing", p))
		}
		if m.Status == Estimate && strings.TrimSpace(m.Note) == "" {
			errs = append(errs, fmt.Sprintf("%s: an estimate must say how it was made", p))
		}
		m.URL, m.Title = doc.URL, doc.Title
	})
	if err := check(&y); err != nil {
		errs = append(errs, err.Error())
	}
	if len(errs) > 0 {
		return nil, errors.New(strings.Join(errs, "; "))
	}
	return &y, nil
}

// walk calls fn for every Param in v (a struct), with its dotted JSON path.
func walk(v reflect.Value, prefix string, fn func(path string, m *Meta, value reflect.Value)) {
	t := v.Type()
	for i := 0; i < t.NumField(); i++ {
		f := t.Field(i)
		if !f.IsExported() || f.Type.Kind() != reflect.Struct {
			continue
		}
		name, _, _ := strings.Cut(f.Tag.Get("json"), ",")
		if name == "" || name == "-" {
			continue
		}
		p := name
		if prefix != "" {
			p = prefix + "." + name
		}
		fv := v.Field(i)
		if mp, ok := fv.Addr().Interface().(interface{ meta() *Meta }); ok {
			fn(p, mp.meta(), fv.FieldByName("Value"))
			continue
		}
		walk(fv, p, fn)
	}
}

// For returns the amounts of a tax year. The returned value is shared: callers
// must not change it.
func For(year int) (*Year, error) {
	ensureLoaded()
	if loadErr != nil {
		return nil, loadErr
	}
	y, ok := years[year]
	if !ok {
		return nil, fmt.Errorf("SerieX Tax has no amounts for tax year %d (it covers %s)", year, yearList())
	}
	return y, nil
}

// Years lists the tax years with built-in amounts, ascending.
func Years() []int {
	ensureLoaded()
	out := make([]int, 0, len(years))
	for y := range years {
		out = append(out, y)
	}
	sort.Ints(out)
	return out
}

func yearList() string {
	var s []string
	for _, y := range Years() {
		s = append(s, strconv.Itoa(y))
	}
	return strings.Join(s, ", ")
}

// Sources returns the documents the values cite, by id.
func Sources() map[string]SourceDoc {
	ensureLoaded()
	out := make(map[string]SourceDoc, len(sources))
	for k, v := range sources {
		out[k] = v
	}
	return out
}

// Entry describes one value for the tables-and-sources screen.
type Entry struct {
	Path   string          `json:"path"`
	Status Status          `json:"status"`
	Source string          `json:"source"` // URL plus page or section
	Title  string          `json:"title"`  // title of the source document
	Note   string          `json:"note,omitempty"`
	Value  json.RawMessage `json:"value"`
}

// Entries lists every value of the year in file order.
func (y *Year) Entries() []Entry {
	var out []Entry
	walk(reflect.ValueOf(y).Elem(), "", func(p string, m *Meta, v reflect.Value) {
		raw, err := json.Marshal(v.Interface())
		if err != nil {
			raw = []byte("null")
		}
		out = append(out, Entry{Path: p, Status: m.Status, Source: m.Source(), Title: m.Title, Note: m.Note, Value: raw})
	})
	return out
}

// decodeInto decodes JSON into v (a pointer) strictly: an object decoded into
// a struct must have every field the struct declares (except omitempty and "-")
// and no other key. Types with their own UnmarshalJSON decide for themselves.
func decodeInto(data []byte, v any, where string) error {
	rv := reflect.ValueOf(v)
	if rv.Kind() != reflect.Pointer || rv.IsNil() {
		return errors.New("taxdata: decodeInto needs a pointer")
	}
	return decodeStrict(data, rv.Elem(), where)
}

func decodeStrict(data []byte, v reflect.Value, where string) error {
	data = bytes.TrimSpace(data)
	if u, ok := v.Addr().Interface().(json.Unmarshaler); ok {
		if err := u.UnmarshalJSON(data); err != nil {
			return fmt.Errorf("%s: %w", where, err)
		}
		return nil
	}
	switch v.Kind() {
	case reflect.Struct:
		var obj map[string]json.RawMessage
		if err := json.Unmarshal(data, &obj); err != nil || obj == nil {
			return fmt.Errorf("%s: expected an object", where)
		}
		seen := map[string]bool{}
		if err := decodeFields(obj, v, where, seen); err != nil {
			return err
		}
		var unknown []string
		for k := range obj {
			if !seen[k] {
				unknown = append(unknown, k)
			}
		}
		if len(unknown) > 0 {
			sort.Strings(unknown)
			return fmt.Errorf("%s: unknown key %q", where, unknown[0])
		}
		return nil
	case reflect.Slice:
		var items []json.RawMessage
		if err := json.Unmarshal(data, &items); err != nil || items == nil {
			return fmt.Errorf("%s: expected a list", where)
		}
		s := reflect.MakeSlice(v.Type(), len(items), len(items))
		for i, it := range items {
			if err := decodeStrict(it, s.Index(i), fmt.Sprintf("%s[%d]", where, i)); err != nil {
				return err
			}
		}
		v.Set(s)
		return nil
	case reflect.Map:
		var obj map[string]json.RawMessage
		if err := json.Unmarshal(data, &obj); err != nil || obj == nil {
			return fmt.Errorf("%s: expected an object", where)
		}
		m := reflect.MakeMapWithSize(v.Type(), len(obj))
		for k, raw := range obj {
			ev := reflect.New(v.Type().Elem()).Elem()
			if err := decodeStrict(raw, ev, where+"."+k); err != nil {
				return err
			}
			m.SetMapIndex(reflect.ValueOf(k), ev)
		}
		v.Set(m)
		return nil
	default:
		if string(data) == "null" {
			return fmt.Errorf("%s: a value is required", where)
		}
		if err := json.Unmarshal(data, v.Addr().Interface()); err != nil {
			return fmt.Errorf("%s: %w", where, err)
		}
		return nil
	}
}

func decodeFields(obj map[string]json.RawMessage, v reflect.Value, where string, seen map[string]bool) error {
	t := v.Type()
	for i := 0; i < t.NumField(); i++ {
		f := t.Field(i)
		if !f.IsExported() {
			continue
		}
		name, opt, _ := strings.Cut(f.Tag.Get("json"), ",")
		if name == "-" {
			continue
		}
		if f.Anonymous && name == "" {
			if err := decodeFields(obj, v.Field(i), where, seen); err != nil {
				return err
			}
			continue
		}
		if name == "" {
			name = f.Name
		}
		raw, ok := obj[name]
		if !ok {
			if strings.Contains(opt, "omitempty") {
				continue
			}
			return fmt.Errorf("%s: missing %q", where, name)
		}
		seen[name] = true
		if err := decodeStrict(raw, v.Field(i), where+"."+name); err != nil {
			return err
		}
	}
	return nil
}

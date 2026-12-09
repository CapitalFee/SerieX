package model

import (
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"sort"
	"strings"
	"testing"
)

// web/src/api/model.ts mirrors the Go types. These tests read it and check
// that every Go type used in a JSON body (and the catalog types) has a
// TypeScript interface with exactly its JSON fields and compatible types, and
// that every choice list and constant matches.
//
// The go command does not watch files outside the Go module, so after
// changing only model.ts run these tests with -count=1: a cached pass from
// before the change would otherwise be reported.

const tsPath = "../../../web/src/api/model.ts"

// Go type names whose TypeScript interface has another name.
var tsNames = map[string]string{"Field": "CatalogField", "Choice": "CatalogChoice"}

func tsName(t reflect.Type) string {
	if n, ok := tsNames[t.Name()]; ok {
		return n
	}
	return t.Name()
}

type tsProp struct {
	typ      string
	optional bool
}

type tsInterface struct {
	extends []string
	props   map[string]tsProp
}

type tsFile struct {
	interfaces map[string]*tsInterface
	aliases    map[string]string // alias name -> right-hand side
	consts     map[string][]string
}

var (
	reInterface = regexp.MustCompile(`(?m)^export interface (\w+)(?: extends ([\w, ]+))? \{`)
	reProp      = regexp.MustCompile(`^\s*'?([\w]+)'?(\?)?: (.+);\s*$`)
	reAlias     = regexp.MustCompile(`(?s)export type (\w+) =\s*(.*?);`)
	reConst     = regexp.MustCompile(`(?s)export const (\w+) = \[(.*?)\] as const;`)
	reLiteral   = regexp.MustCompile(`'([^']*)'`)
)

func readTS(t *testing.T) *tsFile {
	t.Helper()
	b, err := os.ReadFile(filepath.FromSlash(tsPath))
	if err != nil {
		t.Fatalf("read %s: %v", tsPath, err)
	}
	src := string(b)
	f := &tsFile{interfaces: map[string]*tsInterface{}, aliases: map[string]string{}, consts: map[string][]string{}}
	for _, m := range reInterface.FindAllStringSubmatchIndex(src, -1) {
		name := src[m[2]:m[3]]
		it := &tsInterface{props: map[string]tsProp{}}
		if m[4] >= 0 {
			for _, e := range strings.Split(src[m[4]:m[5]], ",") {
				it.extends = append(it.extends, strings.TrimSpace(e))
			}
		}
		body := src[m[1]:]
		end := strings.Index(body, "\n}")
		if strings.HasPrefix(body, "}") {
			end = 0
		}
		if end < 0 {
			t.Fatalf("interface %s has no end", name)
		}
		for _, line := range strings.Split(body[:end], "\n") {
			if pm := reProp.FindStringSubmatch(line); pm != nil && !strings.HasPrefix(strings.TrimSpace(line), "/**") && !strings.HasPrefix(strings.TrimSpace(line), "*") {
				it.props[pm[1]] = tsProp{typ: strings.ReplaceAll(pm[3], " ", ""), optional: pm[2] == "?"}
			}
		}
		if f.interfaces[name] != nil {
			t.Fatalf("interface %s is declared twice", name)
		}
		f.interfaces[name] = it
	}
	for _, m := range reAlias.FindAllStringSubmatch(src, -1) {
		f.aliases[m[1]] = strings.Join(strings.Fields(m[2]), " ")
	}
	for _, m := range reConst.FindAllStringSubmatch(src, -1) {
		for _, lit := range reLiteral.FindAllStringSubmatch(m[2], -1) {
			f.consts[m[1]] = append(f.consts[m[1]], lit[1])
		}
	}
	return f
}

// allProps returns the properties of an interface with those it extends.
func (f *tsFile) allProps(t *testing.T, name string) map[string]tsProp {
	t.Helper()
	it := f.interfaces[name]
	if it == nil {
		t.Fatalf("model.ts has no interface %s", name)
	}
	out := map[string]tsProp{}
	for _, e := range it.extends {
		for k, v := range f.allProps(t, e) {
			out[k] = v
		}
	}
	for k, v := range it.props {
		out[k] = v
	}
	return out
}

// literals returns the string literals of an alias made of literals ("" when
// it is not one).
func (f *tsFile) literals(alias string) []string {
	rhs, ok := f.aliases[alias]
	if !ok {
		return nil
	}
	var out []string
	for _, part := range strings.Split(rhs, "|") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		m := reLiteral.FindStringSubmatch(part)
		if m == nil || m[0] != part {
			return nil
		}
		out = append(out, m[1])
	}
	return out
}

// goJSONTypes collects every named struct type reachable from the roots.
func goJSONTypes() []reflect.Type {
	seen := map[reflect.Type]bool{}
	var out []reflect.Type
	var visit func(t reflect.Type)
	visit = func(t reflect.Type) {
		for t.Kind() == reflect.Pointer || t.Kind() == reflect.Slice || t.Kind() == reflect.Map {
			t = t.Elem()
		}
		if t.Kind() != reflect.Struct || t.Name() == "" || seen[t] {
			return
		}
		seen[t] = true
		out = append(out, t)
		for i := 0; i < t.NumField(); i++ {
			visit(t.Field(i).Type)
		}
	}
	for _, k := range DocumentKinds() {
		visit(reflect.TypeOf(newDocument(k)))
	}
	for _, s := range Catalog().Sections {
		visit(reflect.TypeOf(newSection(s.Name)))
	}
	for _, r := range []any{Scenario{}, Identity{}, PayStubProjection{}, CatalogData{}, YearCatalog{}} {
		visit(reflect.TypeOf(r))
	}
	return out
}

func TestTypeScriptMirrorsGoTypes(t *testing.T) {
	ts := readTS(t)
	types := goJSONTypes()
	if len(types) < 60 {
		t.Fatalf("only %d Go types found", len(types))
	}
	for _, gt := range types {
		name := tsName(gt)
		if ts.interfaces[name] == nil {
			t.Errorf("model.ts has no interface %s (Go type %s)", name, gt.Name())
			continue
		}
		props := ts.allProps(t, name)
		goFields := map[string]jsonField{}
		for _, jf := range jsonFields(gt) {
			goFields[jf.name] = jf
			p, ok := props[jf.name]
			if !ok {
				t.Errorf("%s: JSON field %q of the Go type is missing in model.ts", name, jf.name)
				continue
			}
			if p.optional != jf.omitempty {
				t.Errorf("%s.%s: optional in model.ts = %v, but Go omitempty = %v", name, jf.name, p.optional, jf.omitempty)
			}
			if !ts.compatible(jf.typ, p.typ) {
				t.Errorf("%s.%s: model.ts type %q does not fit Go type %s", name, jf.name, p.typ, jf.typ)
			}
		}
		for prop := range props {
			if _, ok := goFields[prop]; !ok {
				t.Errorf("%s: model.ts property %q is not a JSON field of the Go type %s", name, prop, gt.Name())
			}
		}
	}
}

// compatible reports whether a TypeScript type fits a Go type.
func (f *tsFile) compatible(gt reflect.Type, ts string) bool {
	switch {
	case gt == centsType:
		return ts == "Cents"
	case gt == rawType:
		return ts == "Record<string,unknown>|null"
	}
	switch gt.Kind() {
	case reflect.String:
		for _, part := range strings.Split(ts, "|") {
			if part != "string" && !reLiteral.MatchString(part) {
				if _, ok := f.aliases[part]; !ok {
					return false
				}
			}
		}
		return true
	case reflect.Bool:
		return ts == "boolean"
	case reflect.Int, reflect.Float64:
		return ts == "number"
	case reflect.Pointer:
		if gt.Elem().Kind() == reflect.Bool {
			return ts == "boolean|null"
		}
		return ts == tsName(gt.Elem())+"|null"
	case reflect.Slice:
		if !strings.HasSuffix(ts, "[]") {
			return false
		}
		elem := strings.TrimSuffix(ts, "[]")
		if gt.Elem().Kind() == reflect.Struct {
			return elem == tsName(gt.Elem())
		}
		return f.compatible(gt.Elem(), elem)
	case reflect.Map:
		inner, ok := strings.CutPrefix(ts, "Record<string,")
		if !ok || !strings.HasSuffix(inner, ">") {
			return false
		}
		inner = strings.TrimSuffix(inner, ">")
		if gt.Elem().Kind() == reflect.Struct {
			return inner == tsName(gt.Elem())
		}
		return f.compatible(gt.Elem(), inner)
	case reflect.Struct:
		return ts == tsName(gt)
	}
	return false
}

// TypeScript alias -> Go list it must match.
var tsLists = map[string]string{
	"DocStatus": ListDocStatus, "EstimateMethod": ListEstimateMethods, "PayFrequency": ListPayFrequencies,
	"W2Box12Code": ListW2Box12, "R1099DistributionCode": List1099RBox7, "SA1099DistributionCode": List1099SABox3,
	"Form5329Exception": List5329Exceptions, "SaleTerm": ListSaleTerms, "Form8949Box": ListForm8949Boxes,
	"ProceedsReported": ListProceedsReported, "ReportAsWork": ListReportAsWork, "ReportAs": ListReportAs1099K,
	"HSAAccountType": ListAccountTypesHSA, "FilerType1099K": ListFilerTypes1099K,
	"TransactionType1099K": ListTransactions1099K, "HomeType": ListHomeTypes, "AfterTaxMoney": ListAfterTaxMoney,
	"IDKind": ListIDKinds, "Relationship": ListRelationships, "Citizenship": ListCitizenship,
	"FilingStatus": ListFilingStatuses, "DeductionChoice": ListDeductionChoices, "RefundMethod": ListRefundMethods,
	"BankAccountType": ListBankAccountTypes, "Custody": ListCustody, "LifeEvent": ListLifeEvents,
	"NotCoveredItem": ListNotCovered, "EarnedType": ListEarnedTypes, "OtherIncomeType": ListOtherIncomeTypes,
	"AdjustmentType": ListAdjustmentTypes, "ItemizedType": ListItemizedTypes, "SEPlan": ListSEPlans,
	"AccountingMethod": ListAccountingMethods, "InventoryMethod": ListInventoryMethods, "AtRisk": ListAtRisk,
	"VehicleMethod": ListVehicleMethods, "GiftKind": ListGiftKinds, "AcquiredHow": ListAcquiredHow,
	"Coverage": ListCoverage, "CreditChoice": ListCreditChoices, "PaymentStatus": ListPaymentStatus,
	"PaidBy": ListPaidBy, "CarryoverKind": ListCarryoverKinds, "CopyChoice": ListCopyChoices,
	"CopyKind": ListCopyKinds, "FiledMethod": ListFiledMethods, "TopicStatus": ListTopicStatus,
	"FindingStatus": ListFindingStatus, "DocOrigin": ListDocOrigins, "Form8949BoxDA": ListForm8949BoxesDA,
	"Aggregate1099DA": ListAggregate1099DA, "NotCoveredForm": ListNotCoveredForms, "IRAKind": ListIRAKinds,
	"BalanceKind": ListBalanceKinds, "BillKind": ListBillKinds, "VoucherChoice": ListVoucherChoices,
	"CharityType": ListCharityTypes,
}

func TestTypeScriptListsMatch(t *testing.T) {
	ts := readTS(t)
	cat := Catalog()
	covered := map[string]bool{ListStates: true} // states stay plain strings
	for alias, list := range tsLists {
		covered[list] = true
		got := ts.literals(alias)
		if got == nil {
			t.Errorf("model.ts has no literal type %s", alias)
			continue
		}
		var want []string
		seen := map[string]bool{}
		for _, c := range cat.Lists[list] {
			if !seen[c.Value] {
				want = append(want, c.Value)
				seen[c.Value] = true
			}
		}
		sort.Strings(got)
		sort.Strings(want)
		if !reflect.DeepEqual(got, want) {
			t.Errorf("%s = %v, but list %s = %v", alias, got, list, want)
		}
	}
	for list := range cat.Lists {
		if !covered[list] {
			t.Errorf("list %s has no literal type in model.ts", list)
		}
	}
	got := ts.literals("FieldType")
	want := append([]string(nil), knownTypes...)
	sort.Strings(got)
	sort.Strings(want)
	if !reflect.DeepEqual(got, want) {
		t.Errorf("FieldType = %v, want %v", got, want)
	}
}

func TestTypeScriptConstants(t *testing.T) {
	ts := readTS(t)
	if got, want := ts.consts["DOCUMENT_KINDS"], DocumentKinds(); !reflect.DeepEqual(got, want) {
		t.Errorf("DOCUMENT_KINDS = %v, want %v (catalog order)", got, want)
	}
	if got, want := ts.consts["HOUSEHOLD_SECTIONS"], SectionNames("household"); !reflect.DeepEqual(got, want) {
		t.Errorf("HOUSEHOLD_SECTIONS = %v, want %v", got, want)
	}
	if got, want := ts.consts["YEAR_SECTIONS"], SectionNames("year"); !reflect.DeepEqual(got, want) {
		t.Errorf("YEAR_SECTIONS = %v, want %v", got, want)
	}
	// the body type of every kind and section
	byKind := ts.allProps(t, "DocumentDataByKind")
	for _, k := range DocumentKinds() {
		if p, ok := byKind[k]; !ok || p.typ != tsName(reflect.TypeOf(newDocument(k)).Elem()) {
			t.Errorf("DocumentDataByKind[%s] = %q", k, p.typ)
		}
	}
	bySection := ts.allProps(t, "SectionDataByName")
	for _, s := range Catalog().Sections {
		if p, ok := bySection[s.Name]; !ok || p.typ != tsName(reflect.TypeOf(newSection(s.Name)).Elem()) {
			t.Errorf("SectionDataByName[%s] = %q", s.Name, p.typ)
		}
	}
	if len(byKind) != len(DocumentKinds()) || len(bySection) != len(Catalog().Sections) {
		t.Errorf("DocumentDataByKind or SectionDataByName has extra entries")
	}
	// KindInfo.group lists every group the catalog uses
	groups := map[string]bool{}
	for _, g := range reLiteral.FindAllStringSubmatch(ts.interfaces["KindInfo"].props["group"].typ, -1) {
		groups[g[1]] = true
	}
	for _, k := range Catalog().Kinds {
		if !groups[k.Group] {
			t.Errorf("KindInfo.group in model.ts lacks %q", k.Group)
		}
	}
}

// TestTypeScriptHasEveryJSONName is the plain form of the check: every JSON
// field name of every Go type appears as a property name in model.ts.
func TestTypeScriptHasEveryJSONName(t *testing.T) {
	b, err := os.ReadFile(filepath.FromSlash(tsPath))
	if err != nil {
		t.Fatal(err)
	}
	src := string(b)
	for _, gt := range goJSONTypes() {
		for _, jf := range jsonFields(gt) {
			re := regexp.MustCompile(`(?m)^\s*'?` + regexp.QuoteMeta(jf.name) + `'?\??: `)
			if !re.MatchString(src) {
				t.Errorf("JSON field %s.%s does not appear in model.ts", gt.Name(), jf.name)
			}
		}
	}
}

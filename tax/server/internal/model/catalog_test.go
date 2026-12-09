package model

import (
	"encoding/json"
	"reflect"
	"regexp"
	"sort"
	"strings"
	"testing"
)

var knownTypes = []string{
	TypeMoney, TypeLoss, TypeText, TypeNote, TypeCheck, TypeYesNo, TypeDate, TypeSaleDate, TypeYear, TypeCount,
	TypeMonths, TypePercent, TypeCode, TypeCodes, TypeChoice, TypeChoices, TypeState, TypeZIP, TypeEIN,
	TypeSSN, TypeRouting, TypeAccount, TypePIN5, TypeIPPIN, TypePhone, TypeEmail, TypeVIN, TypeNAICS, TypeMCC,
	TypeTTOC, TypePerson, TypeID, TypeRef, TypeCoverage, TypeTime, TypeRows, TypeObject, TypeMap, TypeRaw,
}

func TestCatalogHasTheBriefsKindsAndSections(t *testing.T) {
	// the 16 kinds of the build brief, and the 5 the final screen design adds
	want := []string{"w2", "1099int", "1099div", "1099b", "composite", "1099r", "1099nec", "1099misc", "1099g",
		"ssa1099", "1098", "1098e", "1098t", "1099sa", "5498sa", "1099k",
		"1099da", "1099oid", "w2g", "1098vli", "notcovered"}
	got := DocumentKinds()
	sort.Strings(got)
	sort.Strings(want)
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("kinds = %v, want %v", got, want)
	}
	if h := SectionNames("household"); !reflect.DeepEqual(h, []string{SectionPeople}) {
		t.Fatalf("household sections = %v", h)
	}
	years := SectionNames("year")
	for _, s := range []string{SectionProfile, SectionItemized, SectionCharity, SectionBusiness, SectionEstimates,
		SectionIncome, SectionAdjustments, SectionEducation, SectionChildcare, SectionPrior, SectionPrint, SectionPlanning} {
		found := false
		for _, y := range years {
			found = found || y == s
		}
		if !found {
			t.Errorf("year section %q is missing", s)
		}
	}
	for _, k := range DocumentKinds() {
		if newDocument(k) == nil {
			t.Errorf("kind %q has no Go type", k)
		}
	}
	for _, s := range Catalog().Sections {
		if newSection(s.Name) == nil {
			t.Errorf("section %q has no Go type", s.Name)
		}
	}
}

var placeholderRe = regexp.MustCompile(`\{[a-z]*\}`)

// TestCatalogIsComplete: every box of every kind and every entry of every
// section has a key, a label, a known type and a one-line help, in every year.
func TestCatalogIsComplete(t *testing.T) {
	cat := Catalog()
	types := map[string]bool{}
	for _, ty := range knownTypes {
		types[ty] = true
	}
	var check func(where string, fields []Field, document bool)
	check = func(where string, fields []Field, document bool) {
		for _, f := range fields {
			w := where + "." + f.Key
			if f.Key == "" || f.Label == "" || f.Help == "" {
				t.Errorf("%s: key %q, label %q, help %q must all be set", w, f.Key, f.Label, f.Help)
			}
			if !types[f.Type] {
				t.Errorf("%s: unknown type %q", w, f.Type)
			}
			if strings.ContainsAny(f.Help, "\n") || len(f.Help) > 200 {
				t.Errorf("%s: help must be one short line: %q", w, f.Help)
			}
			for _, p := range placeholderRe.FindAllString(f.Label+f.Help, -1) {
				if p != "{year}" && p != "{prior}" && p != "{next}" {
					t.Errorf("%s: unknown placeholder %s", w, p)
				}
			}
			if f.From != 0 && f.Until != 0 && f.From > f.Until {
				t.Errorf("%s: from %d is after until %d", w, f.From, f.Until)
			}
			if f.Paper && !document {
				t.Errorf("%s: only document boxes are paper boxes", w)
			}
			switch f.Type {
			case TypeCode, TypeCodes, TypeChoice, TypeChoices, TypeCoverage:
				if len(cat.Lists[f.List]) == 0 {
					t.Errorf("%s: list %q does not exist", w, f.List)
				}
			default:
				if f.List != "" {
					t.Errorf("%s: a %s field has no list", w, f.Type)
				}
			}
			switch f.Type {
			case TypeRows:
				if f.Max <= 0 || len(f.Fields) == 0 {
					t.Errorf("%s: rows need a maximum and fields", w)
				}
				check(w, f.Fields, document)
			case TypeObject:
				if len(f.Fields) == 0 {
					t.Errorf("%s: a group needs fields", w)
				}
				check(w, f.Fields, document)
			case TypeMap:
				if len(f.Fields) != 1 || f.Fields[0].Key != "*" {
					t.Errorf("%s: a map needs exactly one value field with key *", w)
				}
				check(w, f.Fields, document)
			default:
				if len(f.Fields) > 0 {
					t.Errorf("%s: a %s field has no fields", w, f.Type)
				}
			}
		}
		// in every year, each key appears once at each level
		for _, year := range append(TaxYears, 2030) {
			seen := map[string]bool{}
			for _, f := range fields {
				if f.available(year) {
					if seen[f.Key] {
						t.Errorf("%s: key %q appears twice in %d", where, f.Key, year)
					}
					seen[f.Key] = true
				}
			}
		}
	}
	groups := map[string]bool{"work": true, "investments": true, "retirement": true, "home": true, "school": true, "health": true,
		"government": true, "selfEmployed": true, "other": true}
	for _, k := range cat.Kinds {
		if k.Form == "" || k.Title == "" || k.Plain == "" || k.Issuer == "" || k.Arrives == "" || k.Help == "" || len(k.Owners) == 0 {
			t.Errorf("kind %s: form, title, plain words, issuer, owners, arrival and help must all be set", k.Kind)
		}
		if !groups[k.Group] {
			t.Errorf("kind %s: unknown group %q", k.Kind, k.Group)
		}
		for _, o := range k.Owners {
			if o != PersonTaxpayer && o != PersonSpouse && o != OwnerJoint && o != "dependent" {
				t.Errorf("kind %s: unknown owner %q", k.Kind, o)
			}
		}
		check(k.Kind, k.Fields, true)
		// every numbered box of the paper form shows its number
		for _, f := range k.Fields {
			if f.Paper && f.Box == "" && !unnumbered[f.Key] {
				t.Errorf("kind %s: paper box %q has no box number", k.Kind, f.Key)
			}
		}
	}
	for _, s := range cat.Sections {
		if s.Title == "" || s.Help == "" || (s.Level != "household" && s.Level != "year") {
			t.Errorf("section %s: title, help and level must be set", s.Name)
		}
		check(s.Name, s.Fields, false)
	}
	check("scenario", cat.Scenario, false)

	// lists: values and labels set, no value twice in one year
	for name, list := range cat.Lists {
		for _, year := range TaxYears {
			seen := map[string]bool{}
			for _, c := range list {
				if c.Value == "" || c.Label == "" {
					t.Errorf("list %s: entry %+v needs a value and a label", name, c)
				}
				if c.available(year) {
					if seen[c.Value] {
						t.Errorf("list %s: %q twice in %d", name, c.Value, year)
					}
					seen[c.Value] = true
				}
			}
		}
	}
}

// TestLargestSalesListsFitInADocument: the most sales rows the catalog allows
// must fit in one document, whose body the store refuses over 1 MB
// (store.MaxDocumentBytes; this package doesn't import the store). Each row
// has every box filled, the longest texts and 12-digit amounts.
func TestLargestSalesListsFitInADocument(t *testing.T) {
	const storeLimit = 1 << 20
	for _, kind := range []string{Kind1099B, Kind1099DA} {
		info := Catalog().Kind(kind)
		var sales Field
		for _, f := range info.Fields {
			if f.Key == "sales" {
				sales = f
			}
		}
		row := longestRow(kind+".sales.0", sales.Fields, 2026)
		rows := make([]any, sales.Max)
		for i := range rows {
			rows[i] = row
		}
		body := fullObject(kind, info.Fields, 2026)
		body["sales"] = rows
		b := mustJSON(t, body)
		if len(b) >= storeLimit {
			t.Errorf("%s: %d rows take %d bytes, over the store's %d", kind, sales.Max, len(b), storeLimit)
		}
		if err := (Validator{}).Document(2026, kind, b); err != nil {
			t.Errorf("%s: %d rows refused: %v", kind, sales.Max, err)
		}
		t.Logf("%s: %d rows with every box filled take %d bytes (%.0f%% of the limit)", kind, sales.Max, len(b), float64(len(b))*100/storeLimit)
		// one row more is refused by the model, before the store's size check
		body["sales"] = append(rows, row)
		err := Validator{}.Document(2026, kind, mustJSON(t, body))
		if got := fieldErr(t, err); got != kind+".sales" {
			t.Errorf("%s: %d rows: field %q (%v)", kind, sales.Max+1, got, err)
		}
	}
}

// longestRow is a full row whose texts have their largest length and whose
// amounts have 12 digits.
func longestRow(path string, fields []Field, year int) map[string]any {
	row := fullObject(path, fields, year)
	for _, f := range fields {
		if !f.available(year) {
			continue
		}
		switch f.Type {
		case TypeText:
			n := f.Max
			if n == 0 {
				n = defaultText
			}
			row[f.Key] = strings.Repeat("W", n)
		case TypeMoney:
			row[f.Key] = 999_999_999_999
		}
	}
	return row
}

// Boxes printed without a number on the paper forms.
var unnumbered = map[string]bool{"issuerName": true, "issuerTin": true, "accountNumber": true, "corrected": true,
	"fatca": true, "pseName": true, "filerType": true, "transactionType": true}

// TestCatalogDescribesEveryField: the catalog and the Go types have exactly
// the same JSON fields, with matching value types, at every level.
func TestCatalogDescribesEveryField(t *testing.T) {
	for _, tg := range targets() {
		compareFields(t, tg.name, tg.goType, tg.fields)
	}
}

func compareFields(t *testing.T, where string, typ reflect.Type, fields []Field) {
	t.Helper()
	goFields := map[string]reflect.Type{}
	for _, jf := range jsonFields(typ) {
		goFields[jf.name] = jf.typ
	}
	byKey := map[string][]Field{}
	for _, f := range fields {
		byKey[f.Key] = append(byKey[f.Key], f)
	}
	for name := range goFields {
		if len(byKey[name]) == 0 {
			t.Errorf("%s: Go field %q is not in the catalog", where, name)
		}
	}
	for key, fs := range byKey {
		gt, ok := goFields[key]
		if !ok {
			t.Errorf("%s: catalog field %q is not in the Go type %s", where, key, typ.Name())
			continue
		}
		for _, f := range fs {
			compareType(t, where+"."+key, gt, f)
		}
	}
}

var (
	centsType = reflect.TypeFor[Cents]()
	rawType   = reflect.TypeFor[json.RawMessage]()
)

func compareType(t *testing.T, where string, gt reflect.Type, f Field) {
	t.Helper()
	bad := func() { t.Errorf("%s: catalog type %s does not fit Go type %s", where, f.Type, gt) }
	switch f.Type {
	case TypeMoney, TypeLoss:
		if gt != centsType {
			bad()
		}
	case TypeCheck:
		if gt.Kind() != reflect.Bool {
			bad()
		}
	case TypeYesNo:
		if gt.Kind() != reflect.Pointer || gt.Elem().Kind() != reflect.Bool {
			bad()
		}
	case TypeYear, TypeCount, TypeMonths:
		if gt.Kind() != reflect.Int {
			bad()
		}
	case TypePercent:
		if gt.Kind() != reflect.Float64 {
			bad()
		}
	case TypeCodes, TypeChoices, TypeTTOC, TypeCoverage:
		if gt.Kind() != reflect.Slice || gt.Elem().Kind() != reflect.String {
			bad()
		}
	case TypeRows:
		if gt.Kind() != reflect.Slice || gt.Elem().Kind() != reflect.Struct {
			bad()
			return
		}
		compareFields(t, where, gt.Elem(), f.Fields)
	case TypeObject:
		st := gt
		if st.Kind() == reflect.Pointer {
			st = st.Elem()
		}
		if st.Kind() != reflect.Struct {
			bad()
			return
		}
		compareFields(t, where, st, f.Fields)
	case TypeMap:
		if gt.Kind() != reflect.Map || gt.Key().Kind() != reflect.String {
			bad()
			return
		}
		compareType(t, where+".*", gt.Elem(), f.Fields[0])
	case TypeRaw:
		if gt != rawType {
			bad()
		}
	default: // every other type is a string
		if gt.Kind() != reflect.String || gt == centsType {
			bad()
		}
	}
}

// jsonField is a JSON field of a Go struct, embedded structs flattened.
type jsonField struct {
	name      string
	typ       reflect.Type
	omitempty bool
}

func jsonFields(typ reflect.Type) []jsonField {
	var out []jsonField
	for i := 0; i < typ.NumField(); i++ {
		sf := typ.Field(i)
		if sf.Anonymous {
			out = append(out, jsonFields(sf.Type)...)
			continue
		}
		if !sf.IsExported() {
			continue
		}
		name, opts, _ := strings.Cut(sf.Tag.Get("json"), ",")
		if name == "-" {
			continue
		}
		if name == "" {
			name = sf.Name
		}
		out = append(out, jsonField{name, sf.Type, strings.Contains(opts, "omitempty")})
	}
	return out
}

// TestPrintTimeDetails: the print-time choices of final-ux 9.2 to 9.4 and the
// "Remember" box of the Save final copy dialog (D6), in the design's words.
func TestPrintTimeDetails(t *testing.T) {
	y26 := Catalog().ForYear(2026)
	section := func(name string) []Field {
		for _, s := range y26.Sections {
			if s.Name == name {
				return s.Fields
			}
		}
		t.Fatalf("no section %s", name)
		return nil
	}
	find := func(fields []Field, path ...string) *Field {
		for i, key := range path {
			var next *Field
			for j := range fields {
				if fields[j].Key == key {
					next = &fields[j]
				}
			}
			if next == nil {
				return nil
			}
			if i == len(path)-1 {
				return next
			}
			fields = next.Fields
		}
		return nil
	}
	printing := section(SectionPrint)
	if f := find(printing, "rememberIdentity"); f == nil ||
		f.Label != "Remember these on this computer (stored encrypted, never inside the household file or its backups)" {
		t.Errorf("rememberIdentity = %+v", f)
	}
	if f := find(printing, "vouchers", "choice"); f == nil || f.List != ListVoucherChoices {
		t.Errorf("vouchers.choice = %+v", f)
	}
	var choices []string
	for _, c := range y26.Lists[ListVoucherChoices] {
		choices = append(choices, c.Label)
	}
	if want := []string{"None", "The safe amount in four parts", "Amounts you choose"}; !reflect.DeepEqual(choices, want) {
		t.Errorf("voucher choices = %q, want %q", choices, want)
	}
	if f := find(printing, "vouchers", "amount1"); f == nil || f.Label != "Voucher 1 amount (due April 15, 2027)" {
		t.Errorf("2026 voucher 1 = %+v", f)
	}
	if f := find(printing, "vouchers", "amount4"); f == nil || f.Label != "Voucher 4 amount (due January 15 of the year after 2027)" {
		t.Errorf("2026 voucher 4 = %+v", f)
	}
	// the refund applied to next year (Form 1040 line 36) stays a choice of the year
	if f := find(section(SectionProfile), "refund", "applyToNextYear"); f == nil || f.Type != TypeMoney {
		t.Errorf("refund.applyToNextYear = %+v", f)
	}
	// identity numbers asked at print time, with the form's words for line 26
	ids := map[string]*Field{}
	for i := range y26.Identity {
		ids[y26.Identity[i].Key] = &y26.Identity[i]
	}
	for _, k := range []string{"people", "formerSpouseSsn", "alimony", "mortgagePayeeSsn", "careProviders", "refund"} {
		if ids[k] == nil {
			t.Errorf("the identity record has no %s", k)
		}
	}
	if f := ids["formerSpouseSsn"]; f != nil && f.Label != "If you made estimated tax payments with your former spouse in 2026, enter their SSN" {
		t.Errorf("formerSpouseSsn label = %q", f.Label)
	}
}

func TestForYear(t *testing.T) {
	cat := Catalog()
	field := func(yc *YearCatalog, kind, key string) *Field {
		for _, k := range yc.Kinds {
			if k.Kind == kind {
				for i := range k.Fields {
					if k.Fields[i].Key == key {
						return &k.Fields[i]
					}
				}
			}
		}
		return nil
	}
	y25, y26, y27 := cat.ForYear(2025), cat.ForYear(2026), cat.ForYear(2027)

	// years filled into the labels, nothing left over
	b, _ := json.Marshal(y26)
	if placeholderRe.Match(b) {
		t.Fatalf("2026 catalog still has a placeholder: %s", placeholderRe.Find(b))
	}
	if f := field(y26, Kind1099B, "box8"); f == nil || f.Label != "Profit or (loss) realized in 2026 on closed contracts" {
		t.Errorf("2026 1099-B box 8 = %+v", f)
	}
	if f := field(y25, Kind1099B, "box9"); f == nil || f.Label != "Unrealized profit or (loss) on open contracts—12/31/2024" {
		t.Errorf("2025 1099-B box 9 = %+v", f)
	}
	if f := field(y27, KindSSA1099, "box3"); f == nil || f.Label != "Benefits Paid in 2027" {
		t.Errorf("2027 SSA-1099 box 3 = %+v", f)
	}
	// the box number of the same key changes with the form
	if f := field(y25, Kind1099NEC, "box1"); f == nil || f.Box != "1" {
		t.Errorf("2025 1099-NEC box1 = %+v", f)
	}
	if f := field(y26, Kind1099NEC, "box1"); f == nil || f.Box != "1a" {
		t.Errorf("2026 1099-NEC box1 = %+v", f)
	}
	if f := field(y26, Kind1099R, "box7"); f == nil || f.Box != "7a" || f.Label != "Dist. code(s)" {
		t.Errorf("2026 1099-R box7 = %+v", f)
	}
	// boxes that exist only in some years
	if field(y25, KindW2, "box14b") != nil || field(y26, KindW2, "box14b") == nil {
		t.Error("W-2 box 14b must exist from 2026 only")
	}
	if field(y25, KindW2, "qualifiedOvertime") == nil || field(y27, KindW2, "qualifiedOvertime") != nil {
		t.Error("the 2025 overtime question must exist in 2025 only")
	}
	if field(y25, Kind1099MISC, "box14") != nil || field(y26, Kind1099MISC, "box14") == nil {
		t.Error("1099-MISC box 14 (overtime) must exist from 2026 only")
	}
	// 1099-K moved its state boxes around in 2026
	states := func(yc *YearCatalog) map[string]string {
		out := map[string]string{}
		for _, f := range field(yc, Kind1099K, "states").Fields {
			out[f.Key] = f.Box
		}
		return out
	}
	if s := states(y25); s["state"] != "6" || s["tax"] != "8" {
		t.Errorf("2025 1099-K state boxes = %v", s)
	}
	if s := states(y26); s["state"] != "8" || s["tax"] != "6" {
		t.Errorf("2026 1099-K state boxes = %v", s)
	}
	// codes by year
	has := func(yc *YearCatalog, list, value string) bool {
		for _, c := range yc.Lists[list] {
			if c.Value == value {
				return true
			}
		}
		return false
	}
	if has(y25, ListW2Box12, "TP") || !has(y26, ListW2Box12, "TP") || !has(y27, ListW2Box12, "TT") {
		t.Error("box 12 codes TP and TT must exist from 2026 only")
	}
	for _, c := range y25.Lists[ListW2Box12] {
		if c.Value == "P" && strings.Contains(c.Label, "intelligence") {
			t.Error("the 2025 code P wording must not mention the intelligence community")
		}
	}
	if !has(y26, List5329Exceptions, "24") || has(y25, List5329Exceptions, "24") {
		t.Error("Form 5329 exception 24 must exist from 2026 only")
	}
	for _, c := range y26.Lists[List1099RBox7] {
		if c.Value == "R" && c.Label != "Recharacterized IRA contribution made for 2025 or a previous year and recharacterized in 2026" {
			t.Errorf("2026 code R = %q", c.Label)
		}
	}
	// the shared catalog keeps its placeholders after ForYear
	for _, f := range cat.Kind(Kind1099B).Fields {
		if f.Key == "box8" && !strings.Contains(f.Label, "{year}") {
			t.Errorf("ForYear changed the shared catalog: %q", f.Label)
		}
	}
}

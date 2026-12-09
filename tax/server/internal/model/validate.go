package model

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"
)

// Validator checks the bodies of sections, documents and scenarios before
// the store saves them. It has the methods of the store's Validator
// interface, plus Owner for the owner kept with each document (the store's
// OwnerValidator). The zero value is ready to use.
//
// A body is checked in two passes. The first walks the JSON against the
// catalog: every key must be a known field, every value must have the field's
// type and format, codes must be on that year's list, and a box that is not on
// that year's form must stay empty. The second decodes the body into its Go
// type and checks the rules that involve several fields or the tax year.
type Validator struct{}

// FieldError is a refused value. Field is the dotted path of the value in
// the body, starting with the document kind or section name and with list
// positions as numbers: "w2.box12.0.code", "people.dependents.1.birthDate".
type FieldError struct {
	Field   string
	Message string
}

func (e *FieldError) Error() string { return e.Message }

// ValidationField returns the path of the refused value (the store answers
// it as "field").
func (e *FieldError) ValidationField() string { return e.Field }

func refuse(path, format string, args ...any) *FieldError {
	return &FieldError{Field: path, Message: fmt.Sprintf(format, args...)}
}

// Supported tax years: years before 2025 are not prepared by SerieX Tax.
const (
	firstTaxYear = 2025
	lastTaxYear  = 2100
)

// now is the clock used to refuse dates in the future (tests may replace it).
var now = time.Now

// Section checks a section body. year is 0 for the household-level section.
func (Validator) Section(year int, name string, data json.RawMessage) error {
	cat := Catalog()
	info := cat.Section(name)
	if info == nil {
		return refuse("name", "SerieX Tax doesn't know the section %q.", name)
	}
	if year == 0 && info.Level != "household" {
		return refuse("name", "The section %q is saved for each tax year, not for the whole household.", name)
	}
	if year != 0 {
		if info.Level == "household" {
			return refuse("name", "The section %q belongs to the whole household, not to one tax year.", name)
		}
		if err := checkTaxYear(year); err != nil {
			return err
		}
	}
	c := &checker{cat: cat, year: year}
	if err := c.object(name, "", data, info.Fields); err != nil {
		return err
	}
	v := newSection(name)
	if err := json.Unmarshal(data, v); err != nil {
		return refuse(name, "The %s details could not be read.", info.Title)
	}
	return checkSection(name, year, v)
}

// Document checks the body of a document of one kind.
func (Validator) Document(year int, kind string, data json.RawMessage) error {
	cat := Catalog()
	info := cat.Kind(kind)
	if info == nil {
		return refuse("kind", "SerieX Tax doesn't know the document kind %q.", kind)
	}
	if err := checkTaxYear(year); err != nil {
		return err
	}
	c := &checker{cat: cat, year: year}
	if err := c.object(kind, "", data, info.Fields); err != nil {
		return err
	}
	v := newDocument(kind)
	if err := json.Unmarshal(data, v); err != nil {
		return refuse(kind, "The %s could not be read.", info.Form)
	}
	return checkDocument(kind, year, v)
}

// Owner checks the owner the store keeps with a document (see CheckOwner).
// The store runs it on every document it saves, after Document.
func (Validator) Owner(kind, owner string, data json.RawMessage) error {
	return CheckOwner(kind, owner, data)
}

// Scenario checks the body of a plan.
func (Validator) Scenario(year int, data json.RawMessage) error {
	if err := checkTaxYear(year); err != nil {
		return err
	}
	cat := Catalog()
	c := &checker{cat: cat, year: year}
	if err := c.object("scenario", "", data, cat.Scenario); err != nil {
		return err
	}
	var s Scenario
	if err := json.Unmarshal(data, &s); err != nil {
		return refuse("scenario", "The plan could not be read.")
	}
	return checkScenario(&s)
}

func checkTaxYear(year int) error {
	if year < firstTaxYear || year > lastTaxYear {
		return refuse("year", "SerieX Tax works with tax years from %d on, not %d.", firstTaxYear, year)
	}
	return nil
}

// ---------------------------------------------------------------------------
// The catalog walk.

type checker struct {
	cat  *CatalogData
	year int
}

// member is one key of a JSON object with its raw value.
type member struct {
	key   string
	value json.RawMessage
}

var errNotObject = errors.New("not an object")

// objectMembers lists the keys of a JSON object in order, keeping each value raw.
func objectMembers(raw json.RawMessage) ([]member, error) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	t, err := dec.Token()
	if err != nil {
		return nil, errNotObject
	}
	if d, ok := t.(json.Delim); !ok || d != '{' {
		return nil, errNotObject
	}
	var out []member
	for dec.More() {
		kt, err := dec.Token()
		if err != nil {
			return nil, errNotObject
		}
		key, ok := kt.(string)
		if !ok {
			return nil, errNotObject
		}
		var v json.RawMessage
		if err := dec.Decode(&v); err != nil {
			return nil, errNotObject
		}
		out = append(out, member{key, v})
	}
	return out, nil
}

func isNull(raw json.RawMessage) bool { return string(bytes.TrimSpace(raw)) == "null" }

// emptyJSON reports whether a value is a zero value: null, false, 0, "", []
// or {}.
func emptyJSON(raw json.RawMessage) bool {
	s := string(bytes.TrimSpace(raw))
	switch s {
	case "null", "false", `""`, "[]", "{}":
		return true
	}
	if f, err := strconv.ParseFloat(s, 64); err == nil {
		return f == 0
	}
	var arr []json.RawMessage
	if json.Unmarshal(raw, &arr) == nil {
		return len(arr) == 0
	}
	if m, err := objectMembers(raw); err == nil {
		return len(m) == 0
	}
	return false
}

func join(path, key string) string {
	if path == "" {
		return key
	}
	return path + "." + key
}

// pickField finds the field of a key for the tax year. When the key exists
// only in other years, it returns that field with inYear false.
func pickField(fields []Field, key string, year int) (f *Field, inYear bool) {
	for i := range fields {
		if fields[i].Key == key {
			if fields[i].available(year) {
				return &fields[i], true
			}
			if f == nil {
				f = &fields[i]
			}
		}
	}
	return f, false
}

// what names a field in messages: "Box 2 (Federal income tax withheld)" for
// a numbered box, the label otherwise, after the row it is in.
func what(f *Field, where string, year int) string {
	name := yearLabel(f.Label, year)
	if f.Box != "" && f.Paper {
		name = "Box " + f.Box + " (" + name + ")"
	}
	if where != "" {
		return where + ": " + name
	}
	return name
}

// notInYear explains that a field is not on the forms of the tax year.
func notInYear(f *Field, where string, year int) string {
	switch {
	case f.From != 0 && year < f.From:
		return fmt.Sprintf("%s is only on the forms for %d and later, not %d.", what(f, where, year), f.From, year)
	case f.Until != 0 && year > f.Until:
		return fmt.Sprintf("%s is only on the forms for %d and earlier, not %d.", what(f, where, year), f.Until, year)
	}
	return fmt.Sprintf("%s is not on the %d form.", what(f, where, year), year)
}

// object checks a JSON object against fields. where names the row it is in
// ("Sales, row 2") for messages.
func (c *checker) object(path, where string, raw json.RawMessage, fields []Field) error {
	members, err := objectMembers(raw)
	if err != nil {
		if where == "" {
			return refuse(path, "The content must be a group of fields ({...}).")
		}
		return refuse(path, "%s must be a group of fields ({...}).", where)
	}
	seen := make(map[string]bool, len(members))
	for _, m := range members {
		p := join(path, m.key)
		if seen[m.key] {
			return refuse(p, "The field %q appears twice.", m.key)
		}
		seen[m.key] = true
		f, inYear := pickField(fields, m.key, c.year)
		if f == nil {
			return refuse(p, "SerieX Tax doesn't know the field %q here.", m.key)
		}
		if !inYear {
			if !emptyJSON(m.value) {
				return refuse(p, "%s", notInYear(f, where, c.year))
			}
			continue
		}
		if err := c.value(p, where, m.value, f); err != nil {
			return err
		}
	}
	return nil
}

const (
	maxCents      = 1_000_000_000_000_000 // ten trillion dollars
	defaultText   = 200
	defaultNote   = 4000
	defaultCount  = 2_000_000_000
	maxMapEntries = 5000
	maxRawBytes   = 256 << 10
)

// value checks one value against its field.
func (c *checker) value(path, where string, raw json.RawMessage, f *Field) error {
	if isNull(raw) {
		return nil
	}
	name := what(f, where, c.year)
	switch f.Type {
	case TypeMoney, TypeLoss:
		v, err := integer(raw)
		if err != nil {
			return refuse(path, "%s must be an amount in cents (a whole number).", name)
		}
		if v > maxCents || v < -maxCents {
			return refuse(path, "%s is too large.", name)
		}
		if f.Type == TypeLoss && v > 0 {
			return refuse(path, "%s is a loss, so enter it as a negative amount.", name)
		}
		if f.Type == TypeMoney && v < 0 && !f.Signed {
			return refuse(path, "%s can't be negative.", name)
		}
	case TypeYear:
		v, err := integer(raw)
		if err != nil || (v != 0 && (v < 1900 || v > 2100)) {
			return refuse(path, "%s must be a year, such as %d.", name, c.year)
		}
	case TypeCount, TypeMonths:
		v, err := integer(raw)
		limit := int64(defaultCount)
		if f.Type == TypeMonths {
			limit = 12
		} else if f.Max > 0 {
			limit = int64(f.Max)
		}
		if err != nil || v < 0 || v > limit {
			return refuse(path, "%s must be a whole number from 0 to %d.", name, limit)
		}
	case TypePercent:
		var v float64
		if err := json.Unmarshal(raw, &v); err != nil || !isNumber(raw) {
			return refuse(path, "%s must be a percentage, as a number.", name)
		}
		low := 0.0
		if f.Signed {
			low = -100
		}
		if v < low || v > 100 {
			return refuse(path, "%s must be a percentage from %g to 100.", name, low)
		}
	case TypeCheck, TypeYesNo:
		var v bool
		if err := json.Unmarshal(raw, &v); err != nil {
			return refuse(path, "%s must be true or false.", name)
		}
	case TypeRows:
		return c.rows(path, raw, f)
	case TypeObject:
		label := f.Label
		if where != "" {
			label = where + ": " + f.Label
		}
		return c.object(path, label, raw, f.Fields)
	case TypeMap:
		return c.mapValue(path, where, raw, f)
	case TypeRaw:
		if _, err := objectMembers(raw); err != nil {
			return refuse(path, "%s must be a group of settings ({...}).", name)
		}
		if len(raw) > maxRawBytes {
			return refuse(path, "%s is too large.", name)
		}
	case TypeCodes, TypeChoices, TypeTTOC, TypeCoverage:
		return c.stringList(path, name, raw, f)
	default:
		var s string
		if err := json.Unmarshal(raw, &s); err != nil {
			return refuse(path, "%s must be text.", name)
		}
		if s == "" {
			return nil
		}
		return c.text(path, name, s, f)
	}
	return nil
}

// integer reads a JSON number that has no fraction or exponent.
func integer(raw json.RawMessage) (int64, error) {
	s := string(bytes.TrimSpace(raw))
	if s == "" || strings.ContainsAny(s, ".eE") || !isNumber(raw) {
		return 0, errors.New("not an integer")
	}
	return strconv.ParseInt(s, 10, 64)
}

func isNumber(raw json.RawMessage) bool {
	s := bytes.TrimSpace(raw)
	return len(s) > 0 && (s[0] == '-' || (s[0] >= '0' && s[0] <= '9'))
}

// text checks a non-empty string field by its type.
func (c *checker) text(path, name, s string, f *Field) error {
	switch f.Type {
	case TypeText, TypeNote:
		limit := f.Max
		if limit == 0 {
			limit = defaultText
			if f.Type == TypeNote {
				limit = defaultNote
			}
		}
		if n := len([]rune(s)); n > limit {
			return refuse(path, "%s is too long (%d characters at most).", name, limit)
		}
		if !plainText(s, f.Type == TypeNote) {
			return refuse(path, "%s contains characters that are not text.", name)
		}
	case TypeDate:
		if !validDate(s) {
			return refuse(path, "%s must be a date written as YYYY-MM-DD.", name)
		}
	case TypeSaleDate:
		if s != "various" && s != "inherited" && !validDate(s) {
			return refuse(path, "%s must be a date written as YYYY-MM-DD, or \"various\" or \"inherited\".", name)
		}
	case TypeTime:
		if _, err := time.Parse(time.RFC3339, s); err != nil {
			return refuse(path, "%s must be a date and time (RFC 3339).", name)
		}
	case TypeCode, TypeChoice:
		return c.listCheck(path, name, s, f)
	case TypeState:
		if exists, _, _ := c.cat.listValue(ListStates, s, c.year); !exists {
			return refuse(path, "%q is not a U.S. state or territory code (two capital letters, such as OR).", s)
		}
	case TypeZIP:
		if !reZIP.MatchString(s) {
			return refuse(path, "%s must be a ZIP code: 12345 or 12345-6789.", name)
		}
	case TypeEIN:
		if !reEIN.MatchString(s) || allZero(s) {
			return refuse(path, "%s must be a 9-digit employer identification number, written as 12-3456789.", name)
		}
	case TypeSSN:
		if !reSSN.MatchString(s) {
			return refuse(path, "%s must be 9 digits, written as 123-45-6789.", name)
		}
		if numberKind(Digits(s)) == "" {
			return refuse(path, "%s is not a valid Social Security number or IRS identification number. Please check it.", name)
		}
	case TypeRouting:
		if msg := routingProblem(s); msg != "" {
			return refuse(path, "%s", msg)
		}
	case TypeAccount:
		if !reAccount.MatchString(s) || strings.Trim(s, "-") == "" {
			return refuse(path, "The account number can have up to 17 letters, digits and hyphens, with no spaces, and at least one letter or digit.")
		}
	case TypePIN5:
		if !rePIN5.MatchString(s) || s == "00000" {
			return refuse(path, "%s must be 5 digits, not all zeros.", name)
		}
	case TypeIPPIN:
		if !reIPPIN.MatchString(s) {
			return refuse(path, "An Identity Protection PIN has 6 digits.")
		}
	case TypePhone:
		if !rePhone.MatchString(s) || len(Digits(s)) < 7 || len(Digits(s)) > 15 {
			return refuse(path, "%s must be a phone number, such as 503-555-0100.", name)
		}
	case TypeEmail:
		if len(s) > 254 || !reEmail.MatchString(s) {
			return refuse(path, "%s must be an email address, such as name@example.com.", name)
		}
	case TypeVIN:
		if !reVIN.MatchString(s) {
			return refuse(path, "A vehicle identification number has 17 letters and digits, without I, O or Q.")
		}
	case TypeNAICS:
		if !reNAICS.MatchString(s) {
			return refuse(path, "%s must be the 6-digit code from the Schedule C instructions.", name)
		}
	case TypeMCC:
		if !reMCC.MatchString(s) {
			return refuse(path, "%s must be a 4-digit code.", name)
		}
	case TypePerson:
		if s == OwnerJoint || !(isFiler(s) || reID.MatchString(s)) {
			return refuse(path, "%s must name one person: \"taxpayer\", \"spouse\" or a dependent's id.", name)
		}
	case TypeID, TypeRef:
		if !reID.MatchString(s) {
			return refuse(path, "%s must be an id of lowercase letters, digits and dashes (32 at most).", name)
		}
	default:
		return refuse(path, "%s has a type SerieX Tax doesn't know (%s).", name, f.Type)
	}
	return nil
}

// listCheck checks a code or choice against its list for the tax year.
func (c *checker) listCheck(path, name, s string, f *Field) error {
	exists, inYear, ch := c.cat.listValue(f.List, s, c.year)
	if inYear {
		return nil
	}
	if exists {
		if ch.From != 0 && c.year < ch.From {
			return refuse(path, "%s: %q is only on the forms for %d and later.", name, s, ch.From)
		}
		return refuse(path, "%s: %q is only on the forms for %d and earlier.", name, s, ch.Until)
	}
	if f.Type == TypeCode {
		return refuse(path, "%s: %q is not a valid code.", name, s)
	}
	var vals []string
	for _, x := range c.cat.Lists[f.List] {
		if x.available(c.year) {
			vals = append(vals, strconv.Quote(x.Value))
		}
	}
	return refuse(path, "%s must be one of %s.", name, strings.Join(vals, ", "))
}

// stringList checks a JSON list of strings: codes, choices, tipped
// occupation codes or 12 monthly coverage values.
func (c *checker) stringList(path, name string, raw json.RawMessage, f *Field) error {
	var items []string
	if err := json.Unmarshal(raw, &items); err != nil {
		return refuse(path, "%s must be a list of codes.", name)
	}
	if f.Type == TypeCoverage {
		if len(items) != 0 && len(items) != 12 {
			return refuse(path, "%s needs one value for each of the 12 months.", name)
		}
	} else if f.Max > 0 && len(items) > f.Max {
		return refuse(path, "%s can have %d entries at most.", name, f.Max)
	}
	seen := map[string]bool{}
	for i, s := range items {
		p := join(path, strconv.Itoa(i))
		switch f.Type {
		case TypeTTOC:
			if !reTTOC.MatchString(s) {
				return refuse(p, "%s: each code has 3 digits, such as 101.", name)
			}
		default:
			if err := c.listCheck(p, name, s, f); err != nil {
				return err
			}
		}
		if f.Type != TypeCoverage {
			if seen[s] {
				return refuse(p, "%s: %q is listed twice.", name, s)
			}
			seen[s] = true
		}
	}
	return nil
}

// rows checks a list of rows; ids (a TypeID field) must be set and unique.
func (c *checker) rows(path string, raw json.RawMessage, f *Field) error {
	var items []json.RawMessage
	if err := json.Unmarshal(raw, &items); err != nil {
		return refuse(path, "%s must be a list.", what(f, "", c.year))
	}
	if f.Max > 0 && len(items) > f.Max {
		return refuse(path, "%s can have %d rows at most.", what(f, "", c.year), f.Max)
	}
	idKey := ""
	for _, sub := range f.Fields {
		if sub.Type == TypeID {
			idKey = sub.Key
		}
	}
	ids := map[string]bool{}
	for i, item := range items {
		p := join(path, strconv.Itoa(i))
		where := fmt.Sprintf("%s, row %d", yearLabel(f.Label, c.year), i+1)
		if err := c.object(p, where, item, f.Fields); err != nil {
			return err
		}
		if idKey == "" {
			continue
		}
		var row map[string]json.RawMessage
		_ = json.Unmarshal(item, &row)
		var id string
		_ = json.Unmarshal(row[idKey], &id)
		if id == "" {
			return refuse(join(p, idKey), "%s needs an id.", where)
		}
		if ids[id] {
			return refuse(join(p, idKey), "%s: the id %q is used twice.", where, id)
		}
		ids[id] = true
	}
	return nil
}

// mapValue checks an object with free keys; Fields[0] describes the values.
func (c *checker) mapValue(path, where string, raw json.RawMessage, f *Field) error {
	members, err := objectMembers(raw)
	if err != nil {
		return refuse(path, "%s must be a group of entries ({...}).", what(f, where, c.year))
	}
	if len(members) > maxMapEntries {
		return refuse(path, "%s has too many entries (%d at most).", what(f, where, c.year), maxMapEntries)
	}
	if len(f.Fields) != 1 {
		return refuse(path, "%s is not described correctly.", what(f, where, c.year))
	}
	seen := map[string]bool{}
	for _, m := range members {
		p := join(path, m.key)
		if seen[m.key] {
			return refuse(p, "The entry %q appears twice.", m.key)
		}
		seen[m.key] = true
		if !reMapKey.MatchString(m.key) {
			return refuse(p, "%q is not a valid key: use letters, digits, dots, dashes, colons or underscores (100 at most).", m.key)
		}
		sub := f.Fields[0]
		sub.Label = yearLabel(f.Label, c.year) + " " + strconv.Quote(m.key)
		if err := c.value(p, where, m.value, &sub); err != nil {
			return err
		}
	}
	return nil
}

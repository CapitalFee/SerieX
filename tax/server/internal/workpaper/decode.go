package workpaper

import (
	"encoding/json"
	"fmt"
	"reflect"

	"seriextax/internal/model"
)

// RawDocument is a document as the store keeps it, before decoding.
type RawDocument struct {
	ID    int64
	Kind  string
	Label string
	Owner string
	Sort  int64
	Data  json.RawMessage
}

// Decode builds a YearData from the bodies the store keeps: the household's
// people section, the year's sections by name and its documents. Sections and
// documents never saved may be missing or null. The plan's what-if facts and
// last year's data are set by the caller afterwards.
func Decode(year int, kind, today string, people json.RawMessage, sections map[string]json.RawMessage, docs []RawDocument) (YearData, error) {
	d := YearData{Year: year, Kind: kind, Today: today}
	if err := decodeInto(people, &d.People); err != nil {
		return d, fmt.Errorf("workpaper: people: %w", err)
	}
	s := &d.Sections
	targets := map[string]any{
		model.SectionProfile: &s.Profile, model.SectionIncome: &s.Income, model.SectionAdjustments: &s.Adjustments,
		model.SectionItemized: &s.Itemized, model.SectionCharity: &s.Charity, model.SectionBusiness: &s.Business,
		model.SectionEstimates: &s.Estimates, model.SectionHSA: &s.HSA, model.SectionIRA: &s.IRA,
		model.SectionEducation: &s.Education, model.SectionChildcare: &s.Childcare, model.SectionPrior: &s.Prior,
		model.SectionPrint: &s.Print, model.SectionReview: &s.Review, model.SectionPlanning: &s.Planning,
	}
	for name, raw := range sections {
		t, ok := targets[name]
		if !ok {
			continue // a household-level section or one this version ignores
		}
		if err := decodeInto(raw, t); err != nil {
			return d, fmt.Errorf("workpaper: section %s: %w", name, err)
		}
	}
	for _, rd := range docs {
		body, err := DecodeDocument(rd.Kind, rd.Data)
		if err != nil {
			return d, fmt.Errorf("workpaper: document %d: %w", rd.ID, err)
		}
		d.Documents = append(d.Documents, Document{ID: rd.ID, Kind: rd.Kind, Label: rd.Label, Owner: rd.Owner, Sort: rd.Sort, Data: body})
	}
	return d, nil
}

func decodeInto(raw json.RawMessage, v any) error {
	if len(raw) == 0 || string(raw) == "null" {
		return nil
	}
	return json.Unmarshal(raw, v)
}

// DecodeDocument decodes a document body into a pointer to its kind's model
// type (*model.FormW2 for "w2"...).
func DecodeDocument(kind string, raw json.RawMessage) (any, error) {
	body := newBody(kind)
	if body == nil {
		return nil, fmt.Errorf("unknown document kind %q", kind)
	}
	if err := decodeInto(raw, body); err != nil {
		return nil, fmt.Errorf("%s: %w", kind, err)
	}
	return body, nil
}

func newBody(kind string) any {
	switch kind {
	case model.KindW2:
		return &model.FormW2{}
	case model.Kind1099INT:
		return &model.Form1099INT{}
	case model.Kind1099DIV:
		return &model.Form1099DIV{}
	case model.Kind1099B:
		return &model.Form1099B{}
	case model.KindComposite:
		return &model.CompositeStatement{}
	case model.Kind1099R:
		return &model.Form1099R{}
	case model.Kind1099NEC:
		return &model.Form1099NEC{}
	case model.Kind1099MISC:
		return &model.Form1099MISC{}
	case model.Kind1099G:
		return &model.Form1099G{}
	case model.KindSSA1099:
		return &model.FormSSA1099{}
	case model.Kind1098:
		return &model.Form1098{}
	case model.Kind1098E:
		return &model.Form1098E{}
	case model.Kind1098T:
		return &model.Form1098T{}
	case model.Kind1099SA:
		return &model.Form1099SA{}
	case model.Kind5498SA:
		return &model.Form5498SA{}
	case model.Kind1099K:
		return &model.Form1099K{}
	case model.Kind1099DA:
		return &model.Form1099DA{}
	case model.Kind1099OID:
		return &model.Form1099OID{}
	case model.KindW2G:
		return &model.FormW2G{}
	case model.Kind1098VLI:
		return &model.Form1098VLI{}
	case model.KindNotCovered:
		return &model.FormNotCovered{}
	}
	return nil
}

// normalize turns a Document's Data into a pointer to its model type and finds
// its common parts (status, issuer).
func normalize(d Document) (*docRef, error) {
	r := &docRef{Document: d}
	want := newBody(d.Kind)
	if want == nil {
		return nil, fmt.Errorf("workpaper: document %d has the unknown kind %q", d.ID, d.Kind)
	}
	switch data := d.Data.(type) {
	case nil:
		r.body = want
	case json.RawMessage:
		if err := decodeInto(data, want); err != nil {
			return nil, fmt.Errorf("workpaper: document %d: %w", d.ID, err)
		}
		r.body = want
	case []byte:
		if err := decodeInto(data, want); err != nil {
			return nil, fmt.Errorf("workpaper: document %d: %w", d.ID, err)
		}
		r.body = want
	default:
		v := reflect.ValueOf(d.Data)
		wt := reflect.TypeOf(want)
		switch {
		case v.Type() == wt:
			if v.IsNil() {
				r.body = want
			} else {
				r.body = d.Data
			}
		case v.Type() == wt.Elem():
			p := reflect.New(wt.Elem())
			p.Elem().Set(v)
			r.body = p.Interface()
		default:
			return nil, fmt.Errorf("workpaper: document %d (%s) holds a %T", d.ID, d.Kind, d.Data)
		}
	}
	switch x := r.body.(type) {
	case *model.FormW2:
		r.base, r.issuer = &x.DocBase, x.IssuerName
	case *model.Form1099INT:
		r.base, r.issuer = &x.DocBase, x.IssuerName
	case *model.Form1099DIV:
		r.base, r.issuer = &x.DocBase, x.IssuerName
	case *model.Form1099B:
		r.base, r.issuer = &x.DocBase, x.IssuerName
	case *model.CompositeStatement:
		r.base, r.issuer = &x.DocBase, x.IssuerName
	case *model.Form1099R:
		r.base, r.issuer = &x.DocBase, x.IssuerName
	case *model.Form1099NEC:
		r.base, r.issuer = &x.DocBase, x.IssuerName
	case *model.Form1099MISC:
		r.base, r.issuer = &x.DocBase, x.IssuerName
	case *model.Form1099G:
		r.base, r.issuer = &x.DocBase, x.IssuerName
	case *model.FormSSA1099:
		r.base, r.issuer = &x.DocBase, "Social Security Administration"
	case *model.Form1098:
		r.base, r.issuer = &x.DocBase, x.IssuerName
	case *model.Form1098E:
		r.base, r.issuer = &x.DocBase, x.IssuerName
	case *model.Form1098T:
		r.base, r.issuer = &x.DocBase, x.IssuerName
	case *model.Form1099SA:
		r.base, r.issuer = &x.DocBase, x.IssuerName
	case *model.Form5498SA:
		r.base, r.issuer = &x.DocBase, x.IssuerName
	case *model.Form1099K:
		r.base, r.issuer = &x.DocBase, x.IssuerName
		if r.issuer == "" {
			r.issuer = x.PSEName
		}
	case *model.Form1099DA:
		r.base, r.issuer = &x.DocBase, x.IssuerName
	case *model.Form1099OID:
		r.base, r.issuer = &x.DocBase, x.IssuerName
	case *model.FormW2G:
		r.base, r.issuer = &x.DocBase, x.IssuerName
	case *model.Form1098VLI:
		r.base, r.issuer = &x.DocBase, x.IssuerName
	case *model.FormNotCovered:
		r.base, r.issuer = &x.DocBase, x.IssuerName
	}
	if r.issuer == "" {
		r.issuer = d.Label
	}
	return r, nil
}

// kindInfo is one kind of the year's catalog.
func kindInfo(yc *model.YearCatalog, kind string) *model.KindInfo {
	for i := range yc.Kinds {
		if yc.Kinds[i].Kind == kind {
			return &yc.Kinds[i]
		}
	}
	return nil
}

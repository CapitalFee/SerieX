package findings

import (
	"encoding/json"
	"reflect"
	"sort"
	"strings"

	"seriextax/internal/model"
	"seriextax/internal/workpaper"
)

// Doc is one document of the year with its decoded body.
type Doc struct {
	ID    int64
	Kind  string
	Label string
	Owner string // "taxpayer", "spouse", "joint" or a dependent's id
	Sort  int64
	// Body is a pointer to the model type of the kind (*model.FormW2, ...).
	Body      any
	Base      *model.DocBase
	Issuer    string // payer, employer, lender or school; the document's label when not entered
	TIN       string // the issuer's identification number, digits only ("" when not entered)
	Corrected bool   // the CORRECTED box is checked
	Form      string // the form's short name: "W-2", "1099-INT", "brokerage statement"
}

// Status is the document's status: "paper", "estimate", "expected" or "notComing".
func (d *Doc) Status() string {
	if d.Base == nil || d.Base.Status == "" {
		return model.StatusPaper
	}
	return d.Base.Status
}

// Counts reports whether the document's amounts count on the return (a paper
// form or an estimate).
func (d *Doc) Counts() bool {
	s := d.Status()
	return s == model.StatusPaper || s == model.StatusEstimate
}

// Estimate reports whether the document is an estimate.
func (d *Doc) Estimate() bool { return d.Status() == model.StatusEstimate }

// loadDocs decodes the year's documents once, in the order of the list.
func (c *Context) loadDocs() {
	c.docByID = map[int64]*Doc{}
	for _, wd := range c.Data.Documents {
		body := decodeBody(wd)
		if body == nil {
			continue
		}
		d := &Doc{ID: wd.ID, Kind: wd.Kind, Label: wd.Label, Owner: wd.Owner, Sort: wd.Sort, Body: body, Form: formShort(wd.Kind, body)}
		d.Base, d.Issuer, d.TIN, d.Corrected = parts(body)
		if strings.TrimSpace(d.Issuer) == "" {
			d.Issuer = wd.Label
		}
		d.Issuer = strings.TrimSpace(d.Issuer)
		c.docs = append(c.docs, d)
		c.docByID[d.ID] = d
	}
	sort.SliceStable(c.docs, func(i, j int) bool {
		if c.docs[i].Sort != c.docs[j].Sort {
			return c.docs[i].Sort < c.docs[j].Sort
		}
		return c.docs[i].ID < c.docs[j].ID
	})
}

// Docs returns the year's documents in the order of the list.
func (c *Context) Docs() []*Doc { return c.docs }

// Doc returns a document by id (nil when unknown).
func (c *Context) Doc(id int64) *Doc { return c.docByID[id] }

// decodeBody turns a document's data into a pointer to its model type: the
// engine hands decoded pointers; tests may hand values or raw JSON.
func decodeBody(d workpaper.Document) any {
	switch data := d.Data.(type) {
	case nil:
		b, _ := workpaper.DecodeDocument(d.Kind, nil)
		return b
	case json.RawMessage:
		b, _ := workpaper.DecodeDocument(d.Kind, data)
		return b
	case []byte:
		b, _ := workpaper.DecodeDocument(d.Kind, data)
		return b
	}
	want, err := workpaper.DecodeDocument(d.Kind, nil)
	if err != nil {
		return nil
	}
	v := reflect.ValueOf(d.Data)
	wt := reflect.TypeOf(want)
	switch {
	case v.Type() == wt:
		if v.IsNil() {
			return want
		}
		return d.Data
	case v.Type() == wt.Elem():
		p := reflect.New(wt.Elem())
		p.Elem().Set(v)
		return p.Interface()
	}
	return nil
}

// parts finds the common parts of a document body.
func parts(body any) (base *model.DocBase, issuer, tin string, corrected bool) {
	iss := func(i model.Issuer) (string, string, bool) {
		return i.IssuerName, model.Digits(i.IssuerTIN), i.Corrected
	}
	switch x := body.(type) {
	case *model.FormW2:
		return &x.DocBase, x.IssuerName, model.Digits(x.IssuerTIN), false
	case *model.FormW2G:
		return &x.DocBase, x.IssuerName, model.Digits(x.IssuerTIN), x.Corrected
	case *model.FormSSA1099:
		return &x.DocBase, "Social Security Administration", "ssa", false
	case *model.FormNotCovered:
		return &x.DocBase, x.IssuerName, "", false
	case *model.Form1099INT:
		issuer, tin, corrected = iss(x.Issuer)
		base = &x.DocBase
	case *model.Form1099DIV:
		issuer, tin, corrected = iss(x.Issuer)
		base = &x.DocBase
	case *model.Form1099B:
		issuer, tin, corrected = iss(x.Issuer)
		base = &x.DocBase
	case *model.CompositeStatement:
		issuer, tin, corrected = iss(x.Issuer)
		base = &x.DocBase
	case *model.Form1099R:
		issuer, tin, corrected = iss(x.Issuer)
		base = &x.DocBase
	case *model.Form1099NEC:
		issuer, tin, corrected = iss(x.Issuer)
		base = &x.DocBase
	case *model.Form1099MISC:
		issuer, tin, corrected = iss(x.Issuer)
		base = &x.DocBase
	case *model.Form1099G:
		issuer, tin, corrected = iss(x.Issuer)
		base = &x.DocBase
	case *model.Form1098:
		issuer, tin, corrected = iss(x.Issuer)
		base = &x.DocBase
	case *model.Form1098E:
		issuer, tin, corrected = iss(x.Issuer)
		base = &x.DocBase
	case *model.Form1098T:
		issuer, tin, corrected = iss(x.Issuer)
		base = &x.DocBase
	case *model.Form1099SA:
		issuer, tin, corrected = iss(x.Issuer)
		base = &x.DocBase
	case *model.Form5498SA:
		issuer, tin, corrected = iss(x.Issuer)
		base = &x.DocBase
	case *model.Form1099K:
		issuer, tin, corrected = iss(x.Issuer)
		if issuer == "" {
			issuer = x.PSEName
		}
		base = &x.DocBase
	case *model.Form1099DA:
		issuer, tin, corrected = iss(x.Issuer)
		base = &x.DocBase
	case *model.Form1099OID:
		issuer, tin, corrected = iss(x.Issuer)
		base = &x.DocBase
	case *model.Form1098VLI:
		issuer, tin, corrected = iss(x.Issuer)
		base = &x.DocBase
	}
	return base, issuer, tin, corrected
}

// formShort is a document kind's short form name: "W-2", "1099-INT",
// "brokerage statement"; a form this version doesn't cover uses its own name.
func formShort(kind string, body any) string {
	switch kind {
	case model.KindComposite:
		return "brokerage statement"
	case model.KindNotCovered:
		if x, ok := body.(*model.FormNotCovered); ok {
			if n := notCoveredForms[x.Form]; n != "" {
				return n
			}
			if n := strings.TrimSpace(x.FormName); n != "" {
				return n
			}
		}
		return "form"
	}
	for _, k := range model.Catalog().Kinds {
		if k.Kind == kind {
			return strings.TrimPrefix(k.Form, "Form ")
		}
	}
	return kind
}

// notCoveredForms are the short names of the forms this version doesn't cover.
var notCoveredForms = map[string]string{
	"1099s": "1099-S", "1099c": "1099-C", "1099q": "1099-Q", "k1": "Schedule K-1", "1095a": "1095-A", "rrb1099": "RRB-1099",
}

// DocTitle names a document in a sentence: "Harold's W-2", "Maria's
// SSA-1099", "the 1099-INT from Coastal Credit Union".
func (c *Context) DocTitle(d *Doc) string {
	switch d.Kind {
	case model.KindW2, model.KindSSA1099:
		return c.Possessive(d.Owner) + " " + d.Form
	}
	if d.Issuer != "" && d.Issuer != d.Label {
		return "the " + d.Form + " from " + d.Issuer
	}
	if d.Label != "" {
		return "the " + d.Form + " “" + d.Label + "”"
	}
	return c.Possessive(d.Owner) + " " + d.Form
}

// OpenLabel is the label of a button that opens a document: "Open the W-2".
func OpenLabel(d *Doc) string { return "Open the " + d.Form }

// SameIssuer reports whether two documents come from the same payer: the same
// identification number when both have one, else the same name.
func SameIssuer(a, b *Doc) bool {
	if a.TIN != "" && b.TIN != "" {
		return a.TIN == b.TIN
	}
	return normName(a.Issuer) != "" && normName(a.Issuer) == normName(b.Issuer)
}

func normName(s string) string { return strings.Join(strings.Fields(strings.ToLower(s)), " ") }

// comes says when the real form usually comes, for an estimate (D01): the
// forms due to you by January 31 usually come early in February, brokerage
// forms (due February 15) late in February, Form 5498-SA in May.
func comes(kind string) string {
	switch kind {
	case model.KindNotCovered, "":
		return ""
	case model.Kind1099B, model.Kind1099DA, model.KindComposite:
		return "usually late February"
	case model.Kind5498SA:
		return "usually in May"
	}
	return "usually early February"
}

// arrives is the catalog's words for when a kind of form usually comes
// ("Usually by the end of January.").
func arrives(kind string) string {
	for _, k := range model.Catalog().Kinds {
		if k.Kind == kind {
			return k.Arrives
		}
	}
	return ""
}

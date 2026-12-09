package forms

import (
	"time"

	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/model"
	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/types"
)

// setInfo replaces the document information of the first form (and its XMP packet, which names
// the blank IRS form) with ours, and keeps pdfcpu from overwriting it when writing.
func setInfo(ctx *model.Context, m Meta) error {
	d := types.Dict{}
	put := func(k, v string) {
		if v != "" {
			d[k] = pdfTextString(v)
		}
	}
	put("Title", m.Title)
	put("Author", m.Author)
	put("Subject", m.Subject)
	put("Keywords", m.Keywords)
	put("Creator", "SerieX Tax")
	put("Producer", "SerieX Tax with pdfcpu "+model.VersionStr)
	ts := m.Created
	if ts.IsZero() {
		ts = time.Now()
	}
	d["CreationDate"] = types.StringLiteral(types.DateString(ts))
	d["ModDate"] = types.StringLiteral(types.DateString(ts))
	ir, err := ctx.IndRefForNewObject(d)
	if err != nil {
		return err
	}
	ctx.Info = ir
	ctx.PreserveInfoDict = true
	ctx.RootDict.Delete("Metadata")
	return nil
}

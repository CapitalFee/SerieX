package forms

import (
	"bytes"
	"context"
	"errors"
	"fmt"

	"github.com/pdfcpu/pdfcpu/pkg/api"
	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu"
	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/model"
)

// Document is a finished PDF to join with others.
type Document struct {
	Title string // bookmark title of the document; empty for none
	PDF   []byte
}

// Merge joins finished PDFs in order, for example a page made by SerieX, a return made by
// Assemble and the statements that support it. A document's own bookmarks stay, under one
// bookmark with its title. The document information is replaced by meta.
func Merge(c context.Context, docs []Document, meta Meta) ([]byte, error) {
	if len(docs) == 0 {
		return nil, errors.New("nothing to merge")
	}
	var dest *model.Context
	var marks []pdfcpu.Bookmark
	page := 1
	for i, doc := range docs {
		name := doc.Title
		if name == "" {
			name = fmt.Sprintf("document %d", i+1)
		}
		ctx, err := api.ReadAndValidate(c, bytes.NewReader(doc.PDF), pdfConf())
		if err != nil {
			return nil, fmt.Errorf("%s: %w", name, err)
		}
		own, err := pdfcpu.Bookmarks(c, ctx)
		if err != nil {
			return nil, fmt.Errorf("%s: bookmarks: %w", name, err)
		}
		own = shiftBookmarks(own, page-1)
		if doc.Title != "" {
			marks = append(marks, pdfcpu.Bookmark{Title: doc.Title, PageFrom: page, Kids: own})
		} else {
			marks = append(marks, own...)
		}
		pages := ctx.PageCount
		if dest == nil {
			dest = ctx
			dest.EnsureVersionForWriting()
		} else if err := pdfcpu.MergeXRefTables(c, name, ctx, dest, false, false); err != nil {
			return nil, fmt.Errorf("%s: join: %w", name, err)
		}
		page += pages
	}
	if len(marks) > 0 {
		if err := pdfcpu.AddBookmarks(c, dest, marks, true); err != nil {
			return nil, fmt.Errorf("bookmarks: %w", err)
		}
	}
	if err := api.OptimizeContext(c, dest); err != nil {
		return nil, fmt.Errorf("optimize: %w", err)
	}
	if err := setInfo(dest, meta); err != nil {
		return nil, err
	}
	var buf bytes.Buffer
	if err := api.WriteContext(c, dest, &buf); err != nil {
		return nil, fmt.Errorf("write: %w", err)
	}
	return buf.Bytes(), nil
}

// shiftBookmarks moves bookmarks (and their children) down by offset pages.
func shiftBookmarks(bms []pdfcpu.Bookmark, offset int) []pdfcpu.Bookmark {
	out := make([]pdfcpu.Bookmark, len(bms))
	for i, b := range bms {
		out[i] = pdfcpu.Bookmark{Title: b.Title, PageFrom: b.PageFrom + offset, Bold: b.Bold, Italic: b.Italic,
			Color: b.Color, Kids: shiftBookmarks(b.Kids, offset)}
	}
	return out
}

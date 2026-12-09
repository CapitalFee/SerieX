package engine

// The print preview's "Show where amounts came from (on screen only)"
// (final-ux 3.8, 9.8) draws the trace colors over the page pictures. The
// printing track (B9) owns this file from now on (it extends it by
// addition) and fills it through POST /print/preview/map
// (internal/api/engine_print_map.go). The browser draws the colors from the
// boxes; it figures nothing itself.

// PreviewMap is where each amount sits on the pages of a preview: the same
// SaveRequest as POST /print/preview gives the same pages.
type PreviewMap struct {
	Pages []PreviewPage `json:"pages"`
}

// PreviewPage is one page of the preview PDF.
type PreviewPage struct {
	Page   int          `json:"page"` // 1-based, as in the PDF
	Form   string       `json:"form"` // the form id of the page ("f1040"); "" for SerieX's own pages
	Copy   int          `json:"copy"`
	Owner  string       `json:"owner,omitempty"`
	Width  float64      `json:"width"` // page size in points (1/72 inch)
	Height float64      `json:"height"`
	Boxes  []PreviewBox `json:"boxes"`
}

// PreviewBox is one filled box: the line it shows, where it is, its family.
type PreviewBox struct {
	Ref    string  `json:"ref"` // the line: "f1040:2b", "f8949#1:p1.row3.h"
	X      float64 `json:"x"`   // from the left edge of the page, points
	Y      float64 `json:"y"`   // from the top edge of the page, points
	W      float64 `json:"w"`
	H      float64 `json:"h"`
	Family string  `json:"family"` // the line's trace family, as in YearResult
	Text   string  `json:"text"`   // what is drawn in the box
}

package forms

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"

	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/types"
)

const (
	stampFont  = "Helvetica-Bold"
	stampFontR = "SxDraftF"
	stampGS    = "SxDraftGS"
)

// RGB is a color, each part from 0 to 255.
type RGB struct{ R, G, B uint8 }

// Stamp colors: drafts are stamped in red, plan copies in the purple of plans (#7c3aed), the same
// colors as the stamps of SerieX's own pages (internal/pages).
var (
	DraftRed   = RGB{0xcc, 0x00, 0x00}
	PlanPurple = RGB{0x7c, 0x3a, 0xed}
)

// ops writes the color as PDF operands: "0.8 0 0".
func (c RGB) ops() string {
	part := func(v uint8) string { return ff(math.Round(float64(v)/255*1000) / 1000) }
	return part(c.R) + " " + part(c.G) + " " + part(c.B)
}

// pageBox returns the visible area of a page.
func (d *doc) pageBox(c context.Context, pageNr int) (*types.Rectangle, error) {
	_, _, inh, err := d.ctx.PageDict(c, pageNr, false)
	if err != nil {
		return nil, err
	}
	switch {
	case inh != nil && inh.CropBox != nil:
		return inh.CropBox, nil
	case inh != nil && inh.MediaBox != nil:
		return inh.MediaBox, nil
	}
	return types.RectForDim(612, 792), nil
}

// stampDraft adds a large diagonal, translucent text across a page, centered. It is wrapped in an
// empty replacement text (/ActualText), as SerieX's own pages do, so that copying or extracting the
// text of the page does not mix the stamp's letters into the form's lines.
func (d *doc) stampDraft(c context.Context, pageNr int, ov *overlay, text string, color RGB) error {
	box, err := d.pageBox(c, pageNr)
	if err != nil {
		return err
	}
	fr, err := d.fontRef(stampFont)
	if err != nil {
		return err
	}
	enc, _ := toWinAnsi(text)
	enc = bytes.ReplaceAll(enc, []byte{'\n'}, []byte{' '})
	unit := 0.0
	for _, ch := range enc {
		unit += float64(charWidth(stampFont, ch)) / 1000
	}
	if unit == 0 {
		return nil
	}
	if color == (RGB{}) {
		color = DraftRed
	}
	w, h := box.Width(), box.Height()
	angle := math.Atan2(h, w)
	size := math.Min(0.5*math.Hypot(w, h)/unit, 200)
	tw := unit * size
	capH := helvCapHeight * size / 1000
	cos, sin := math.Cos(angle), math.Sin(angle)
	cx, cy := box.LL.X+w/2, box.LL.Y+h/2
	// start point that puts the middle of the text on the middle of the page
	x := cx - (tw/2)*cos + (capH/2)*sin
	y := cy - (tw/2)*sin - (capH/2)*cos
	ov.fonts[stampFontR] = fr
	ov.gstates[stampGS] = types.Dict{"Type": types.Name("ExtGState"), "ca": types.Float(0.18), "CA": types.Float(0.35)}
	col := color.ops()
	fmt.Fprintf(&ov.ops, "/Span <</ActualText ()>> BDC q /%s gs %s rg %s RG 1.5 w BT 2 Tr /%s %s Tf %s %s %s %s %s %s Tm %s Tj ET Q EMC\n",
		stampGS, col, col, stampFontR, ff(round2(size)), ff(round4(cos)), ff(round4(sin)), ff(round4(-sin)), ff(round4(cos)),
		ff(round2(x)), ff(round2(y)), hexString(enc))
	return nil
}

// The margin note sits 20 points above the bottom edge, where home printers still print, when the
// form leaves room there (bottoms.go measures the lowest printed mark of every embedded form page).
// Where it doesn't, the note goes as high as the form allows, but no lower than 7 points: the strip
// every form leaves empty (the 2026 draft Form 5329 prints down to 13 points from the bottom), which
// printers with wide margins may cut off on paper.
const (
	noteSize    = 6.5 // points
	noteMinSize = 5.0 // a longer note is cut with an ellipsis instead of shrinking further
	noteTop     = 20.0
	noteBottom  = 7.0
	noteGap     = 2.0 // between the top of the note's capitals and the lowest mark of the form
)

// noteBaseline returns the baseline of the margin note above the bottom of the page, given the
// lowest printed mark of the form page (0 when it is not known).
func noteBaseline(lowest float64) float64 {
	if lowest <= 0 {
		return noteBottom
	}
	capH := helvCapHeight * noteSize / 1000
	return math.Max(noteBottom, math.Min(noteTop, lowest-noteGap-capH))
}

// fitNote returns the note's text and size for an available width: the text shrinks down to
// noteMinSize and is cut with an ellipsis after that.
func fitNote(enc []byte, avail float64) ([]byte, float64) {
	size := noteSize
	if tw := textWidth(enc, size); tw > avail {
		size = math.Max(noteMinSize, size*avail/tw)
	}
	if textWidth(enc, size) <= avail {
		return enc, size
	}
	ell := []byte{0x85} // "…" in WinAnsi
	for n := len(enc) - 1; n > 0; n-- {
		if textWidth(enc[:n], size)+textWidth(ell, size) <= avail {
			return append(append([]byte(nil), enc[:n]...), ell...), size
		}
	}
	return ell, size
}

// marginNote adds one line of small gray text, centered in the bottom margin of a page. lowest is
// the lowest printed mark of the form page, in points above its bottom edge (0 when unknown).
func (d *doc) marginNote(c context.Context, pageNr int, ov *overlay, text string, lowest float64) error {
	box, err := d.pageBox(c, pageNr)
	if err != nil {
		return err
	}
	fr, err := d.fontRef(valueFont)
	if err != nil {
		return err
	}
	enc, _ := toWinAnsi(text)
	enc = bytes.ReplaceAll(enc, []byte{'\n'}, []byte{' '})
	enc, size := fitNote(enc, box.Width()-72)
	x := box.LL.X + (box.Width()-textWidth(enc, size))/2
	ov.fonts[fontResName] = fr
	fmt.Fprintf(&ov.ops, "q BT 0.3 g /%s %s Tf 1 0 0 1 %s %s Tm %s Tj ET Q\n", fontResName, ff(round2(size)),
		ff(round2(x)), ff(round2(box.LL.Y+noteBaseline(lowest))), hexString(enc))
	return nil
}

// noteWidth is the room for the margin note on a US Letter page (stamp.go keeps half an inch at
// each side).
const noteWidth = 612 - 72

// documentIssues reports, before any page is filled, what the stamp and the margin note cannot print
// as given: characters outside the standard font, and a margin note too long for the page. In strict
// mode they are errors.
func documentIssues(opt Options, draft bool, stamp string) ([]Issue, error) {
	var out []Issue
	add := func(code, label, msg string) {
		out = append(out, Issue{Label: label, Code: code, Message: msg, Warning: true})
	}
	if draft {
		if enc, lossy := toWinAnsi(stamp); lossy {
			add(IssueCharsReplaced, "Stamp", "Some characters of the stamp cannot be printed with the standard font, so "+
				strconv.Quote(stamp)+" was printed as "+strconv.Quote(winAnsiString(enc))+".")
		}
	}
	if opt.MarginNote != "" {
		enc, lossy := toWinAnsi(opt.MarginNote)
		if lossy {
			add(IssueCharsReplaced, "Margin note", "Some characters of the margin note cannot be printed with the standard font, so "+
				strconv.Quote(opt.MarginNote)+" was printed as "+strconv.Quote(winAnsiString(enc))+".")
		}
		enc = bytes.ReplaceAll(enc, []byte{'\n'}, []byte{' '})
		if cut, _ := fitNote(enc, noteWidth); len(cut) != len(enc) {
			add(IssueTooLong, "Margin note", "The margin note is too long for the page and was cut to "+strconv.Quote(winAnsiString(cut))+".")
		}
	}
	if opt.Strict && len(out) > 0 {
		msgs := make([]string, len(out))
		for i, is := range out {
			msgs[i] = is.Message
		}
		return nil, errors.New(strings.Join(msgs, " "))
	}
	return out, nil
}

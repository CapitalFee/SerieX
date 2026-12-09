package engine

import (
	"context"
	"fmt"
	"math"
	"regexp"
	"strings"

	"seriextax/internal/workpaper"
)

// LastYearNumbers is "Last year in 8 numbers" as the return uses them
// (final-ux 3.5, 10): filled automatically from last year's return when the
// household has it in this file, otherwise as typed in Details. Each row says
// where its number came from, so the Details topic can show "From your 2025
// return" next to a number it fills itself.
type LastYearNumbers struct {
	Year int `json:"year"` // last year
	// From is "return" (figured from last year's return in this file),
	// "typed" (typed in Last year in 8 numbers) or "" (nothing yet).
	From  string        `json:"from"`
	Words string        `json:"words"` // "Filled in from your 2025 return in this file."
	Rows  []LastYearRow `json:"rows"`
}

// LastYearRow is one of last year's numbers.
type LastYearRow struct {
	// ID: "agi", "totalTax", "appliedToThisYear", "shortTermLoss",
	// "longTermLoss", "charity", "itemized", "iraBasis", "netOperatingLoss".
	ID     string `json:"id"`
	Label  string `json:"label"`            // "Adjusted gross income"
	Amount int64  `json:"amount"`           // whole dollars; 0 when not known
	Known  bool   `json:"known"`            // a number (or an answer) is there
	Text   string `json:"text,omitempty"`   // the itemized row: "Yes, and deducted state income tax"
	Person string `json:"person,omitempty"` // the IRA rows: whose after-tax money
	// Src is the amount's source key ("lastyear:f1040:11a" from last year's
	// return, "prior:agi" as typed); see YearResult.sources.
	Src string `json:"src,omitempty"`
	// From is "return" or "typed" for this row (a return in the file can't
	// give some numbers, such as a net operating loss: those stay typed).
	From string `json:"from,omitempty"`
}

// lastYearNumbers builds the 8 numbers from the workpaper's LastYear.
func (a *assembler) lastYearNumbers() LastYearNumbers {
	ly := a.work.LastYear
	out := LastYearNumbers{Year: ly.Year, From: ly.From, Rows: []LastYearRow{}}
	if out.Year == 0 {
		out.Year = a.run.Year - 1
	}
	switch ly.From {
	case "return":
		out.Words = fmt.Sprintf("Filled in from your %d return in this file.", out.Year)
	case "typed":
		out.Words = fmt.Sprintf("Typed in Last year in 8 numbers. Adding your full %d return fills them in.", out.Year)
	default:
		out.Words = fmt.Sprintf("Not filled in yet. They set the safe estimated payment, carryovers and whether a %d state refund is taxed.", a.run.Year)
	}
	num := func(id, label string, n workpaper.Number) {
		r := LastYearRow{ID: id, Label: label, Known: n.Known, Src: n.Src}
		if n.Known {
			r.Amount = roundDollars(n.Cents)
			r.From = rowFrom(n.Src)
		}
		out.Rows = append(out.Rows, r)
	}
	num("agi", "Adjusted gross income", ly.AGI)
	num("totalTax", "Total tax", ly.TotalTax)
	num("appliedToThisYear", fmt.Sprintf("Refund applied to %d", a.run.Year), ly.AppliedToThisYear)
	num("shortTermLoss", "Capital loss carried over, short term", ly.ShortTermLoss)
	num("longTermLoss", "Capital loss carried over, long term", ly.LongTermLoss)
	charity := LastYearRow{ID: "charity", Label: "Gifts to charity carried over"}
	for _, c := range ly.Charity {
		charity.Amount += roundDollars(c.Amount.Cents)
		charity.Known = true
		if charity.Src == "" {
			charity.Src = c.Amount.Src
			charity.From = rowFrom(c.Amount.Src)
		}
	}
	out.Rows = append(out.Rows, charity)
	itemized := LastYearRow{ID: "itemized", Label: "Did you itemize, and deduct state income tax?"}
	if ly.Itemized != nil {
		itemized.Known = true
		itemized.From = ly.From
		switch {
		case !*ly.Itemized:
			itemized.Text = "No, the standard deduction"
		case ly.StateIncomeTaxDeducted != nil && *ly.StateIncomeTaxDeducted:
			itemized.Text = "Yes, and deducted state income tax"
			if ly.StateIncomeTax.Known {
				itemized.Amount = roundDollars(ly.StateIncomeTax.Cents)
				itemized.Src = ly.StateIncomeTax.Src
			}
		default:
			itemized.Text = "Yes, without state income tax"
		}
	}
	out.Rows = append(out.Rows, itemized)
	if len(ly.IRABasis) == 0 {
		out.Rows = append(out.Rows, LastYearRow{ID: "iraBasis", Label: "After-tax money in traditional IRAs (Form 8606 line 14)"})
	}
	for _, b := range ly.IRABasis {
		out.Rows = append(out.Rows, LastYearRow{ID: "iraBasis", Label: "After-tax money in traditional IRAs (Form 8606 line 14), " + a.personName(b.Person),
			Person: b.Person, Amount: roundDollars(b.Amount.Cents), Known: true, Src: b.Amount.Src, From: rowFrom(b.Amount.Src)})
	}
	if ly.NetOperatingLoss.Known {
		num("netOperatingLoss", "Net operating loss carried over", ly.NetOperatingLoss)
	}
	return out
}

// rowFrom says where one of last year's numbers came from, by its source key.
func rowFrom(src string) string {
	switch {
	case strings.HasPrefix(src, "lastyear:"):
		return "return"
	case strings.HasPrefix(src, "prior:"):
		return "typed"
	}
	return ""
}

// lastYearDocs pairs this year's documents with last year's (the workpaper
// matches them by kind, owner and payer when last year's return is in this
// file), box by box, for "last year 146,300.00 · up 3.9% · Use" (final-ux
// 3.4, 4.2). Boxes empty this year are listed too: they are the ones "Use"
// helps most.
func (a *assembler) lastYearDocs() []LastYearDocument {
	out := []LastYearDocument{}
	if a.priorWork == nil || a.run.Data.Prior == nil || len(a.work.Matches) == 0 {
		return out
	}
	byDoc := func(boxes []workpaper.BoxDestination) map[int64][]workpaper.BoxDestination {
		m := map[int64][]workpaper.BoxDestination{}
		for _, b := range boxes {
			if b.DocumentID != 0 && b.Cents != 0 {
				m[b.DocumentID] = append(m[b.DocumentID], b)
			}
		}
		return m
	}
	last, this := byDoc(a.priorWork.Boxes), byDoc(a.work.Boxes)
	labels := map[int64]string{}
	for _, d := range a.run.Data.Prior.Documents {
		labels[d.ID] = d.Label
	}
	for _, d := range a.run.Data.Documents {
		lastID, ok := a.work.Matches[d.ID]
		if !ok {
			continue
		}
		doc := LastYearDocument{DocumentID: d.ID, LastYearDocumentID: lastID, Year: a.run.Year - 1, Label: labels[lastID], Boxes: []LastYearBox{}}
		for _, lb := range last[lastID] {
			box := LastYearBox{Field: lb.Field, Box: lb.Box, Label: lb.Label, Cents: lb.Cents}
			if tb, ok := sameBox(this[d.ID], lb); ok {
				box.ThisField, box.ThisCents = tb.Field, tb.Cents
			} else if !reListRow.MatchString(lb.Field) {
				box.ThisField = lb.Field
			}
			box.Change = changeWords(lb.Cents, box.ThisCents)
			box.Words = "last year " + centsWords(lb.Cents)
			if box.Change != "" {
				box.Words += " · " + box.Change
			}
			doc.Boxes = append(doc.Boxes, box)
		}
		out = append(out, doc)
	}
	return out
}

// reListRow finds a field that is a row of a list ("box12.0.amount",
// "b.sales.2.proceeds"): its index can differ from year to year.
var reListRow = regexp.MustCompile(`\.\d+\.`)

// sameBox finds this year's amount in the box last year's amount was in: the
// same field and printed box, or for a row of a list, the row with the same
// printed box and code ("12 D").
func sameBox(this []workpaper.BoxDestination, lb workpaper.BoxDestination) (workpaper.BoxDestination, bool) {
	for _, tb := range this {
		if tb.Field == lb.Field && tb.Box == lb.Box {
			return tb, true
		}
	}
	if !reListRow.MatchString(lb.Field) {
		return workpaper.BoxDestination{}, false
	}
	shape := reListRow.ReplaceAllString(lb.Field, ".#.")
	var found []workpaper.BoxDestination
	for _, tb := range this {
		if tb.Box == lb.Box && reListRow.ReplaceAllString(tb.Field, ".#.") == shape {
			found = append(found, tb)
		}
	}
	if len(found) == 1 {
		return found[0], true
	}
	return workpaper.BoxDestination{}, false
}

// changeWords compares this year's amount with last year's: "up 3.9%",
// "down 12.0%", "same"; "" while this year's box is empty.
func changeWords(last, this int64) string {
	switch {
	case this == 0:
		return ""
	case this == last:
		return "same"
	}
	pct := float64(this-last) / math.Abs(float64(last)) * 100
	dir := "up"
	if pct < 0 {
		dir, pct = "down", -pct
	}
	if pct < 0.05 {
		return dir + " less than 0.1%"
	}
	return fmt.Sprintf("%s %.1f%%", dir, pct)
}

// separate is Details' "Joint saves $1,140 compared with separate" (final-ux
// 3.5, Choices on the return): both separate returns of a married couple
// filing jointly, from the workpaper's joint split. Nil when not filing
// jointly, or when a separate return can't be figured.
func (a *assembler) separate(ctx context.Context) *SeparateComparison {
	c, err := a.run.Separate(ctx)
	if err != nil {
		return nil
	}
	return c
}

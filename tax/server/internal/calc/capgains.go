package calc

import (
	"fmt"
	"strings"
)

// Form 8949 boxes, short-term then long-term, in the order the Schedule D
// lines total them: 1b (A, G), 2 (B, H), 3 (C, I), 8b (D, J), 9 (E, K), 10 (F, L).
var (
	shortBoxes = []string{"A", "G", "B", "H", "C", "I"}
	longBoxes  = []string{"D", "J", "E", "K", "F", "L"}
	boxLine    = map[string]string{"A": "1b", "G": "1b", "B": "2", "H": "2", "C": "3", "I": "3", "D": "8b", "J": "8b", "E": "9", "K": "9", "F": "10", "L": "10"}
)

// row8949 is one Form 8949 row in whole dollars.
type row8949 struct {
	sale       *Sale
	d, e, g, h int64
}

type cols struct{ d, e, g, h int64 }

func (c *cols) add(o cols) { c.d += o.d; c.e += o.e; c.g += o.g; c.h += o.h }

// box8949 derives the Form 8949 box of a sale.
func box8949(s *Sale) string {
	if s.Box != "" {
		return strings.ToUpper(s.Box)
	}
	short, long := "C", "F"
	switch strings.ToUpper(s.Form1099) {
	case "B":
		short, long = "B", "E"
		if s.BasisReported {
			short, long = "A", "D"
		}
	case "DA":
		short, long = "H", "K"
		if s.BasisReported {
			short, long = "G", "J"
		}
	}
	if s.LongTerm {
		return long
	}
	return short
}

// capitalGains fills Form 8949, Schedule D and line 7a.
func (r *ret) capitalGains() {
	cg := r.in.CapitalGains
	var capDist, u1250, s1202, coll28 int64
	var distIn []ExplainInput
	for _, d := range r.in.Dividends {
		capDist += d.CapitalGain.Cents
		u1250 += d.Unrecaptured1250.Cents
		s1202 += d.Section1202.Cents
		coll28 += d.Collectibles.Cents
		if d.CapitalGain.Cents != 0 {
			distIn = append(distIn, in("1099-DIV box 2a, "+d.Payer, d.CapitalGain))
		}
	}
	r.capGainDist = dollars(capDist)
	others := cg.ShortTermCarryover.Cents != 0 || cg.LongTermCarryover.Cents != 0 || cg.ShortTermOther.Cents != 0 ||
		cg.ShortTermK1.Cents != 0 || cg.LongTermOther.Cents != 0 || cg.LongTermK1.Cents != 0 || cg.Collectibles28Other.Cents != 0 ||
		cg.Section1202Part.Cents != 0 || cg.Unrecaptured1250Other.Cents != 0 || cg.QOFDisposed
	if len(r.in.Sales) == 0 && !others && u1250 == 0 && s1202 == 0 && coll28 == 0 {
		// Exception 1: only capital gain distributions, no Schedule D.
		if capDist != 0 {
			r.l7a = r.put(r.f1040, "7a", r.capGainDist, ex("Capital gain distributions", "Form 1099-DIV box 2a; Schedule D is not required because these are the only capital gains.", r.iref("Instructions for Form 1040, line 7a, Exception 1"), distIn...))
			r.check(r.f1040, "7b.sched_d_not_required", true)
			r.netCapitalGain = r.l7a
		}
		return
	}
	r.schedDRequired = true
	r.attach(r.sd)
	sd := r.sd
	yesNo(r, sd, "qof", cg.QOFDisposed)

	// Sort the sales into the summary lines (1a, 8a) and the Form 8949 boxes.
	byBox := map[string][]row8949{}
	var sum1a, sum8a cols
	var in1a, in8a []ExplainInput
	var collectibles int64
	for i := range r.in.Sales {
		s := &r.in.Sales[i]
		row := row8949{sale: s, d: dollars(s.Proceeds.Cents), e: dollars(s.Basis.Cents), g: dollars(s.Adjustment.Cents)}
		row.h = row.d - row.e + row.g
		box := box8949(s)
		if s.Collectible && s.LongTerm {
			collectibles += row.h
		}
		summary := !cg.ReportAllOn8949 && s.Adjustment.Cents == 0 && s.AdjustmentCode == "" && strings.Contains("AGDJ", box)
		if summary {
			c := cols{row.d, row.e, 0, row.h}
			if s.LongTerm {
				sum8a.add(c)
				in8a = append(in8a, in(s.Description, Amount{Cents: s.Proceeds.Cents - s.Basis.Cents, Src: s.Proceeds.Src}))
			} else {
				sum1a.add(c)
				in1a = append(in1a, in(s.Description, Amount{Cents: s.Proceeds.Cents - s.Basis.Cents, Src: s.Proceeds.Src}))
			}
			continue
		}
		byBox[box] = append(byBox[box], row)
	}

	// Pages of 11 rows per box; short and long pages share copies.
	type page struct {
		box  string
		rows []row8949
	}
	paginate := func(boxes []string) []page {
		var out []page
		for _, b := range boxes {
			rows := byBox[b]
			for len(rows) > 0 {
				n := min(11, len(rows))
				out = append(out, page{box: b, rows: rows[:n]})
				rows = rows[n:]
			}
		}
		return out
	}
	shortPages, longPages := paginate(shortBoxes), paginate(longBoxes)
	lineTotals := map[string]*cols{}
	for _, l := range []string{"1b", "2", "3", "8b", "9", "10"} {
		lineTotals[l] = &cols{}
	}
	writePage := func(copy int, part string, p page) {
		f := r.formCopy("f8949", copy, "")
		r.attach(f)
		f.Checks[part+".box_"+p.box] = true
		var t cols
		for i, row := range p.rows {
			k := fmt.Sprintf("%s.row%d.", part, i+1)
			s := row.sale
			r.text(f, k+"a", s.Description)
			r.text(f, k+"b", s.Acquired)
			r.text(f, k+"c", s.Sold)
			r.text(f, k+"f", s.AdjustmentCode)
			ref := r.fref("Form 8949", "Part "+map[string]string{"p1": "I", "p2": "II"}[part]+", line 1")
			r.put(f, k+"d", row.d, ex("Proceeds", "Sales price from the broker statement.", ref, in("Proceeds", s.Proceeds)))
			r.put(f, k+"e", row.e, ex("Cost or other basis", "Basis of what was sold.", ref, in("Basis", s.Basis)))
			if row.g != 0 || s.AdjustmentCode != "" {
				r.put(f, k+"g", row.g, ex("Adjustment", "Adjustment to gain or loss for code "+s.AdjustmentCode+".", ref, in("Adjustment", s.Adjustment)))
			}
			r.put(f, k+"h", row.h, ex("Gain or loss", "Column (d) less column (e), combined with column (g).", ref,
				ln("Column (d)", "", row.d), ln("Column (e)", "", -row.e), ln("Column (g)", "", row.g)))
			t.add(cols{row.d, row.e, row.g, row.h})
		}
		ref := r.fref("Form 8949", "line 2")
		r.put(f, part+".2.d", t.d, ex("Total proceeds", "Add column (d).", ref))
		r.put(f, part+".2.e", t.e, ex("Total basis", "Add column (e).", ref))
		if t.g != 0 {
			r.put(f, part+".2.g", t.g, ex("Total adjustments", "Add column (g).", ref))
		}
		r.put(f, part+".2.h", t.h, ex("Total gain or loss", "Add column (h).", ref))
		lineTotals[boxLine[p.box]].add(t)
	}
	for i := 0; i < max(len(shortPages), len(longPages)); i++ {
		if i < len(shortPages) {
			writePage(i, "p1", shortPages[i])
		}
		if i < len(longPages) {
			writePage(i, "p2", longPages[i])
		}
	}

	// Schedule D Part I and II.
	ref := func(line string) string { return r.fref("Schedule D", "line "+line) }
	putCols := func(line string, c cols, what string, inputs []ExplainInput) {
		if c == (cols{}) && inputs == nil {
			return
		}
		r.put(sd, line+".d", c.d, ex("Proceeds, "+what, "Total of column (d).", ref(line)))
		r.put(sd, line+".e", c.e, ex("Cost or other basis, "+what, "Total of column (e).", ref(line)))
		if c.g != 0 {
			r.put(sd, line+".g", c.g, ex("Adjustments, "+what, "Total of column (g).", ref(line)))
		}
		r.put(sd, line+".h", c.h, ex("Gain or loss, "+what, "Column (d) less column (e), combined with column (g).", ref(line), inputs...))
	}
	putCols("1a", sum1a, "short-term sales on Forms 1099 with basis reported and no adjustments", in1a)
	putCols("1b", *lineTotals["1b"], "Form 8949 box A and G pages", nil)
	putCols("2", *lineTotals["2"], "Form 8949 box B and H pages", nil)
	putCols("3", *lineTotals["3"], "Form 8949 box C and I pages", nil)
	l4 := r.putIfCG(sd, "4", cg.ShortTermOther, "Short-term gain or loss from Forms 6252, 4684, 6781 and 8824", ref("4"))
	l5 := r.putIfCG(sd, "5", cg.ShortTermK1, "Net short-term gain or loss from Schedules K-1", ref("5"))
	var l6 int64
	if cg.ShortTermCarryover.Cents != 0 {
		l6 = r.put(sd, "6", -dollars(cg.ShortTermCarryover.Cents), ex("Short-term capital loss carryover", "Line 8 of last year's Capital Loss Carryover Worksheet, entered as a loss.", ref("6"), in("Short-term carryover", cg.ShortTermCarryover)))
	}
	l7 := sum1a.h + lineTotals["1b"].h + lineTotals["2"].h + lineTotals["3"].h + l4 + l5 + l6
	r.put(sd, "7", l7, ex("Net short-term capital gain or loss", "Combine lines 1a through 6 in column (h).", ref("7"),
		ln("Line 1a", "f1040sd:1a.h", sum1a.h), ln("Line 1b", "f1040sd:1b.h", lineTotals["1b"].h), ln("Line 2", "f1040sd:2.h", lineTotals["2"].h),
		ln("Line 3", "f1040sd:3.h", lineTotals["3"].h), ln("Line 4", "f1040sd:4", l4), ln("Line 5", "f1040sd:5", l5), ln("Line 6", "f1040sd:6", l6)))
	putCols("8a", sum8a, "long-term sales on Forms 1099 with basis reported and no adjustments", in8a)
	putCols("8b", *lineTotals["8b"], "Form 8949 box D and J pages", nil)
	putCols("9", *lineTotals["9"], "Form 8949 box E and K pages", nil)
	putCols("10", *lineTotals["10"], "Form 8949 box F and L pages", nil)
	l11 := r.putIfCG(sd, "11", cg.LongTermOther, "Gain from Form 4797 Part I; long-term gain from Forms 2439 and 6252; long-term gain or loss from Forms 4684, 6781 and 8824", ref("11"))
	l12 := r.putIfCG(sd, "12", cg.LongTermK1, "Net long-term gain or loss from Schedules K-1", ref("12"))
	var l13 int64
	if capDist != 0 {
		l13 = r.put(sd, "13", r.capGainDist, ex("Capital gain distributions", "Form 1099-DIV box 2a.", ref("13"), distIn...))
	}
	var l14 int64
	if cg.LongTermCarryover.Cents != 0 {
		l14 = r.put(sd, "14", -dollars(cg.LongTermCarryover.Cents), ex("Long-term capital loss carryover", "Line 13 of last year's Capital Loss Carryover Worksheet, entered as a loss.", ref("14"), in("Long-term carryover", cg.LongTermCarryover)))
	}
	l15 := sum8a.h + lineTotals["8b"].h + lineTotals["9"].h + lineTotals["10"].h + l11 + l12 + l13 + l14
	r.put(sd, "15", l15, ex("Net long-term capital gain or loss", "Combine lines 8a through 14 in column (h).", ref("15"),
		ln("Line 8a", "f1040sd:8a.h", sum8a.h), ln("Line 8b", "f1040sd:8b.h", lineTotals["8b"].h), ln("Line 9", "f1040sd:9.h", lineTotals["9"].h),
		ln("Line 10", "f1040sd:10.h", lineTotals["10"].h), ln("Line 11", "f1040sd:11", l11), ln("Line 12", "f1040sd:12", l12),
		ln("Line 13", "f1040sd:13", l13), ln("Line 14", "f1040sd:14", l14)))
	l16 := l7 + l15
	r.put(sd, "16", l16, ex("Net capital gain or loss", "Combine lines 7 and 15.", ref("16"), ln("Line 7", "f1040sd:7", l7), ln("Line 15", "f1040sd:15", l15)))
	r.sdLine7, r.sdLine15, r.sdLine16 = l7, l15, l16

	bothGains := l15 > 0 && l16 > 0
	if l16 > 0 {
		yesNo(r, sd, "17", bothGains)
	}
	if bothGains {
		// 28% Rate Gain Worksheet (needed with collectibles or section 1202 gain).
		w1 := collectibles
		w2 := dollars(cg.Section1202Part.Cents)
		w34 := dollars(cg.Collectibles28Other.Cents + coll28)
		if w1 != 0 || w2 != 0 || w34 != 0 || s1202 != 0 {
			w5 := l14
			w6 := min64(l7, 0)
			w7 := max0(w1 + w2 + w34 + w5 + w6)
			wref := r.iref("Instructions for Schedule D, 28% Rate Gain Worksheet")
			r.put(sd, "ws.r28.1", w1, ex("Collectibles gain or loss on Form 8949 Part II", "Total column (h) of long-term collectibles sales.", wref))
			r.put(sd, "ws.r28.2", w2, ex("Section 1202 exclusion counted at 28%", "The part of the section 1202 exclusion the worksheet counts.", wref))
			r.put(sd, "ws.r28.3", w34, ex("Other collectibles gain", "Collectibles gain from Form 1099-DIV box 2d, Form 2439 box 1d, K-1s and Forms 4684, 6252, 6781, 8824.", wref))
			r.put(sd, "ws.r28.5", w5, ex("Long-term capital loss carryover", "Schedule D line 14, as a loss.", wref))
			r.put(sd, "ws.r28.6", w6, ex("Short-term loss", "Schedule D line 7 if it is a loss.", wref))
			r.put(sd, "ws.r28.7", w7, ex("28% rate gain", "Combine lines 1 through 6; if zero or less, 0.", wref))
			if s1202 != 0 && cg.Section1202Part.Cents == 0 {
				r.note(NoteReview, "f1040sd", "18", "Form 1099-DIV box 2c shows section 1202 gain; the excluded part that counts on the 28% Rate Gain Worksheet must be entered (SerieX Tax does not figure the exclusion).")
			}
			r.sdLine18 = r.put(sd, "18", w7, ex("28% rate gain", "Line 7 of the 28% Rate Gain Worksheet.", ref("18"), ln("Worksheet line 7", "f1040sd:ws.r28.7", w7)))
		}
		// Unrecaptured Section 1250 Gain Worksheet.
		u11 := dollars(u1250)
		u12 := dollars(cg.Unrecaptured1250Other.Cents)
		if u11 != 0 || u12 != 0 {
			wref := r.iref("Instructions for Schedule D, Unrecaptured Section 1250 Gain Worksheet")
			u13 := u11 + u12
			var u14 int64
			if w1 != 0 || w2 != 0 || w34 != 0 {
				u14 = w1 + w2 + w34
			}
			u15 := min64(l7, 0)
			u16 := l14
			u17 := u14 + u15 + u16
			if u17 < 0 {
				u17 = -u17
			} else {
				u17 = 0
			}
			u18 := max0(u13 - u17)
			r.put(sd, "ws.u1250.11", u11, ex("Unrecaptured section 1250 gain reported to you", "Form 1099-DIV box 2b.", wref))
			r.put(sd, "ws.u1250.12", u12, ex("Other unrecaptured section 1250 gain", "Amount entered for other sales and K-1s.", wref))
			r.put(sd, "ws.u1250.13", u13, ex("Total", "Add lines 9 through 12.", wref))
			r.put(sd, "ws.u1250.14", u14, ex("28% worksheet lines 1-4", "With collectibles or section 1202 gain, the total of lines 1-4 of the 28% Rate Gain Worksheet.", wref))
			r.put(sd, "ws.u1250.15", u15, ex("Short-term loss", "Schedule D line 7 if it is a loss.", wref))
			r.put(sd, "ws.u1250.16", u16, ex("Long-term capital loss carryover", "Schedule D line 14, as a loss.", wref))
			r.put(sd, "ws.u1250.17", u17, ex("Losses to subtract", "Combine lines 14-16; a loss is entered as a positive amount.", wref))
			r.put(sd, "ws.u1250.18", u18, ex("Unrecaptured section 1250 gain", "Line 13 less line 17, not below zero.", wref))
			r.sdLine19 = r.put(sd, "19", u18, ex("Unrecaptured section 1250 gain", "Line 18 of the Unrecaptured Section 1250 Gain Worksheet.", ref("19"), ln("Worksheet line 18", "f1040sd:ws.u1250.18", u18)))
		}
		yesNo(r, sd, "20", r.sdLine18 == 0 && r.sdLine19 == 0 && !cg.Form4952)
	}
	if l16 < 0 {
		limit := usd(r.td.CapitalGains.LossLimit.Value.For(r.st))
		l21 := max64(l16, -limit)
		r.put(sd, "21", l21, ex("Capital loss allowed this year", fmt.Sprintf("The smaller loss of line 16 or $%d ($1,500 if married filing separately); the rest carries over.", limit), ref("21"), ln("Line 16", "f1040sd:16", l16)))
		r.l7a = l21
		if l21 != l16 {
			r.note(NoteLimit, "f1040sd", "21", fmt.Sprintf("Only $%d of the $%d net capital loss is deductible this year; the rest carries over to next year.", -l21, -l16))
		}
	} else {
		r.l7a = l16
	}
	if !bothGains {
		yesNo(r, sd, "22", r.qualifiedDivs > 0)
	}
	r.put(r.f1040, "7a", r.l7a, ex("Capital gain or loss", "Schedule D line 16 if a gain, line 21 if a loss.", r.fref("Form 1040", "line 7a"), ln("Schedule D line 16", "f1040sd:16", l16)))
	if bothGains {
		r.netCapitalGain = min64(l15, l16)
	}
}

func (r *ret) putIfCG(f *Form, key string, a Amount, label, ref string) int64 {
	if a.Cents == 0 {
		return 0
	}
	return r.put(f, key, dollars(a.Cents), ex(label, "Amount entered.", ref, in(label, a)))
}

// carryoverToNextYear fills the Capital Loss Carryover Worksheet for next
// year from this year's return (2025 Instructions for Schedule D, p. 9).
func (r *ret) carryoverToNextYear() {
	l21, ok := r.sd.Lines["21"]
	if !r.schedDRequired || !ok {
		return
	}
	sd := r.sd
	wref := r.iref("Instructions for Schedule D, Capital Loss Carryover Worksheet")
	w1 := r.agi - r.l14 // taxable income, negative when it would be a loss
	w2 := -l21
	w3 := max0(w1 + w2)
	w4 := min64(w2, w3)
	var w5, w6, w8 int64
	if r.sdLine7 < 0 {
		w5 = -r.sdLine7
		w6 = max0(r.sdLine15)
		w8 = max0(w5 - (w4 + w6))
	}
	var w13 int64
	if r.sdLine15 < 0 {
		w9 := -r.sdLine15
		w10 := max0(r.sdLine7)
		w11 := max0(w4 - w5)
		w13 = max0(w9 - (w10 + w11))
	}
	r.put(sd, "ws.cloc.1", w1, ex("Taxable income, a loss if negative", "Form 1040 line 11b less line 14, without the zero floor.", wref))
	r.put(sd, "ws.cloc.4", w4, ex("Loss used against income", "The smaller of the allowed loss (line 21) or taxable income plus that loss.", wref))
	r.put(sd, "ws.cloc.8", w8, ex("Short-term capital loss carryover to next year", "Next year's Schedule D line 6.", wref))
	r.put(sd, "ws.cloc.13", w13, ex("Long-term capital loss carryover to next year", "Next year's Schedule D line 14.", wref))
	if w8 > 0 || w13 > 0 {
		r.note(NoteLimit, "f1040sd", "21", fmt.Sprintf("Capital loss carryover to next year: $%d short-term and $%d long-term.", w8, w13))
	}
}

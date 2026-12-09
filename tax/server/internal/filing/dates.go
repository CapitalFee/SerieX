package filing

import (
	"fmt"
	"maps"
	"slices"
	"time"
)

// Due date kinds.
const (
	DueFile       = "file"
	DueAbroad     = "abroad"
	DueExtended   = "extended"
	DueEstimate1  = "estimate1"
	DueEstimate2  = "estimate2"
	DueEstimate3  = "estimate3"
	DueEstimate4  = "estimate4"
	DueSkipFourth = "skipFourth"
)

// Due is one due date of a tax year.
type Due struct {
	Kind  string `json:"kind"`
	Label string `json:"label"` // what is due, in plain words
	Date  Date   `json:"date"`
	// Base is the day the law names. Date is later when Base is a Saturday,
	// Sunday or legal holiday (Internal Revenue Code section 7503).
	Base    Date   `json:"base"`
	Moved   bool   `json:"moved"`
	Why     string `json:"why,omitempty"` // why the date moved, in one sentence
	Skipped []Skip `json:"skipped,omitempty"`
	Status  Status `json:"status"`
	Source  Source `json:"source"`
	// Also lists other documents that print the same date.
	Also []Source `json:"also,omitempty"`
	// Rule is the law that names the base day.
	Rule Source `json:"rule"`
	// MovedBy cites section 7503 and, when a holiday was passed over, the
	// District of Columbia's list of legal holidays.
	MovedBy []Source `json:"movedBy,omitempty"`
}

// YearDates are the due dates of one tax year.
type YearDates struct {
	Year int `json:"year"`
	// File is the day to file the return and pay what is owed.
	File Due `json:"file"`
	// Abroad: people living and working outside the United States and Puerto
	// Rico, or on military duty there, get two more months without asking;
	// interest still runs from the File date.
	Abroad Due `json:"abroad"`
	// Extended is the last day to file after asking for more time with Form
	// 4868.
	Extended Due `json:"extended"`
	// Estimates are the four Form 1040-ES payments for this tax year; the
	// fourth falls in January of the next year.
	Estimates [4]Due `json:"estimates"`
	// SkipFourth: filing the return and paying everything by this day makes
	// the fourth estimated payment unnecessary.
	SkipFourth Due    `json:"skipFourth"`
	Notes      []Note `json:"notes"`
}

// All lists the year's due dates in date order.
func (y YearDates) All() []Due {
	out := append([]Due{y.File, y.Abroad, y.Extended, y.SkipFourth}, y.Estimates[:]...)
	slices.SortStableFunc(out, func(a, b Due) int { return a.Date.Compare(b.Date.Time) })
	return out
}

// Dates returns the due dates of a tax year.
func Dates(year int) (YearDates, error) {
	f, err := loadFacts()
	if err != nil {
		return YearDates{}, err
	}
	y, ok := f.dates[year]
	if !ok {
		return YearDates{}, yearError{year, f.years}
	}
	// Hand out copies, so callers can't change the shared facts.
	clone := func(d Due) Due {
		d.Skipped, d.Also, d.MovedBy = slices.Clone(d.Skipped), slices.Clone(d.Also), slices.Clone(d.MovedBy)
		return d
	}
	y.File, y.Abroad, y.Extended, y.SkipFourth = clone(y.File), clone(y.Abroad), clone(y.Extended), clone(y.SkipFourth)
	for i := range y.Estimates {
		y.Estimates[i] = clone(y.Estimates[i])
	}
	y.Notes = slices.Clone(y.Notes)
	return y, nil
}

// dueRule is what the law says about one kind of due date.
type dueRule struct {
	kind  string
	month time.Month
	day   int
	next  bool   // the day falls in the year after the tax year
	label string // %d is the tax year
	law   cite
}

var dueRules = map[string]dueRule{
	DueFile: {DueFile, time.April, 15, true, "File the %d return and pay any tax owed",
		cite{Doc: "irc-6072", At: "section 6072(a)"}},
	DueAbroad: {DueAbroad, time.June, 15, true, "File the %d return and pay, if you live outside the United States and Puerto Rico",
		cite{Doc: "reg-1.6081-5", At: "section 1.6081-5(a)(5) and (6)"}},
	DueExtended: {DueExtended, time.October, 15, true, "File the %d return, if Form 4868 gave you more time",
		cite{Doc: "reg-1.6081-4", At: "section 1.6081-4(a)"}},
	DueEstimate1: {DueEstimate1, time.April, 15, false, "First estimated tax payment for %d",
		cite{Doc: "irc-6654", At: "section 6654(c)(2)"}},
	DueEstimate2: {DueEstimate2, time.June, 15, false, "Second estimated tax payment for %d",
		cite{Doc: "irc-6654", At: "section 6654(c)(2)"}},
	DueEstimate3: {DueEstimate3, time.September, 15, false, "Third estimated tax payment for %d",
		cite{Doc: "irc-6654", At: "section 6654(c)(2)"}},
	DueEstimate4: {DueEstimate4, time.January, 15, true, "Fourth estimated tax payment for %d",
		cite{Doc: "irc-6654", At: "section 6654(c)(2)"}},
	DueSkipFourth: {DueSkipFourth, time.January, 31, true, "File the %d return and pay all the tax due by this day, and the fourth estimated payment isn't needed",
		cite{Doc: "irc-6654", At: "section 6654(h)"}},
}

type rawDates struct {
	Years map[string]struct {
		File       rawDue    `json:"file"`
		Abroad     rawDue    `json:"abroad"`
		Extended   rawDue    `json:"extended"`
		Estimates  []rawDue  `json:"estimates"`
		SkipFourth rawDue    `json:"skipFourth"`
		Notes      []rawNote `json:"notes"`
	} `json:"years"`
}

type rawDue struct {
	Date Date `json:"date"`
	cite
	Also []cite `json:"also"`
}

func (f *facts) loadDates() error {
	var raw rawDates
	if err := decodeStrict("dates.json", &raw); err != nil {
		return err
	}
	p := &problems{file: "dates.json"}
	f.dates = map[int]YearDates{}
	years := yearKeys(raw.Years, p)
	for _, year := range slices.Sorted(maps.Keys(years)) {
		ry := years[year]
		y := YearDates{Year: year}
		y.File = f.due(year, DueFile, ry.File, p)
		y.Abroad = f.due(year, DueAbroad, ry.Abroad, p)
		y.Extended = f.due(year, DueExtended, ry.Extended, p)
		if len(ry.Estimates) != 4 {
			p.add("%d: four estimated tax payments are needed, not %d", year, len(ry.Estimates))
		} else {
			for i, kind := range []string{DueEstimate1, DueEstimate2, DueEstimate3, DueEstimate4} {
				y.Estimates[i] = f.due(year, kind, ry.Estimates[i], p)
			}
		}
		y.SkipFourth = f.due(year, DueSkipFourth, ry.SkipFourth, p)
		for i, rn := range ry.Notes {
			where := fmt.Sprintf("%d note %d", year, i+1)
			src, doc := f.source(rn.cite, cite{}, p, where)
			if rn.Text == "" || len(rn.Places) > 0 {
				p.add("%s: a note needs its text and applies to every place", where)
			}
			y.Notes = append(y.Notes, Note{Text: rn.Text, Status: statusIn(doc, year), Source: src})
		}
		f.dates[year] = y
	}
	if len(f.dates) == 0 {
		p.add("no tax years")
	}
	return p.err()
}

// due checks one due date against its rule and the weekend and holiday rule,
// and works out why it moved.
func (f *facts) due(year int, kind string, rd rawDue, p *problems) Due {
	rule := dueRules[kind]
	where := fmt.Sprintf("%d %s", year, kind)
	baseYear := year
	if rule.next {
		baseYear++
	}
	base := dateOf(baseYear, rule.month, rule.day)
	want, skips := nextBusinessDay(base)
	src, doc := f.source(rd.cite, cite{}, p, where)
	lawSrc, _ := f.source(rule.law, cite{}, p, where+" rule")
	d := Due{Kind: kind, Label: fmt.Sprintf(rule.label, year), Date: rd.Date, Base: Date{base},
		Status: statusIn(doc, year), Source: src, Rule: lawSrc}
	switch {
	case rd.Date.IsZero():
		p.add("%s: the date is missing", where)
	case !rd.Date.Equal(want):
		p.add("%s: %s doesn't follow the law and the weekend and holiday rule, which give %s",
			where, rd.Date, want.Format(time.DateOnly))
	}
	if d.Status == PriorYear {
		p.add("%s: a due date must come from a document for its own tax year, or from the law", where)
	}
	for i, c := range rd.Also {
		s, _ := f.source(c, cite{}, p, fmt.Sprintf("%s also %d", where, i+1))
		d.Also = append(d.Also, s)
	}
	if len(skips) > 0 {
		d.Moved = true
		d.Why = whyMoved(want, skips)
		s, _ := f.source(cite{Doc: "irc-7503", At: "section 7503"}, cite{}, p, where+" moved by")
		d.MovedBy = append(d.MovedBy, s)
		for _, sk := range skips {
			d.Skipped = append(d.Skipped, Skip{Date: Date{sk.date}, Reason: sk.reason})
		}
		if slices.ContainsFunc(skips, func(s skip) bool { return s.holiday }) {
			s, _ := f.source(cite{Doc: "dc-28-2701", At: "D.C. Code section 28-2701"}, cite{}, p, where+" moved by")
			d.MovedBy = append(d.MovedBy, s)
		}
	}
	return d
}

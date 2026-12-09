package pages

import (
	"math"
	"sort"
)

// BarChart is a horizontal bar chart: one row per bar, its label on the left and its value text after
// the bar, all on one scale that starts at zero. Markers are dashed lines across every bar at
// threshold values, labeled above the chart.
type BarChart struct {
	Title   string // bold line above the chart (optional)
	Bars    []Bar
	Markers []Marker
	Ticks   []Tick  // scale labels under the chart (optional)
	Max     float64 // end of the scale; 0 = the largest bar, track, marker or tick value
	Note    string  // small print under the chart (optional)
}

// Bar is one row of a bar chart. Most bars run from zero to Value. A bar can also start further along
// the scale (Start), and a light track behind it can show the whole range it could fill (Track), for
// example a tax bracket from $100,800 to $211,400 filled up to the household's income.
type Bar struct {
	Label string
	Start float64
	Value float64
	Track float64
	Text  string // printed after the bar, such as "$3,190" or "you are here"
	Tone  Tone
}

// Marker is a threshold line across a bar chart.
type Marker struct {
	Value float64
	Label string
}

// Tick is a label on a bar chart's scale.
type Tick struct {
	Value float64
	Label string
}

const (
	chartSize   = 9.0
	chartLH     = 12.0
	chartBar    = 9.0
	chartRow    = 17.0
	markSize    = 8.0
	laneH       = 10.5
	tickSize    = 7.5
	tickH       = 13.0
	chartLabelG = 10.0 // gap between the labels and the bars
	chartTextG  = 4.0  // gap between a bar and its text
)

type chart struct {
	keepable
	c           BarChart
	title, cont []run
	labels      [][]run
	texts       [][]run
	marks       [][]byte
	ticks       [][]byte
	note        []run
}

type chartSet struct {
	px0, px1    float64
	max         float64
	labelW      float64
	labels      [][]line
	texts       [][]line
	textW       float64
	rowH        []float64
	title, cont []line
	note        []line
	markX       []float64 // left end of each marker's label
	markLane    []int
	lanes       int
}

func (c *chart) set(l *layouter) *chartSet {
	s := &chartSet{}
	w := l.width()
	s.title = wrap(c.title, bodySize, w)
	s.cont = wrap(c.cont, bodySize, w)
	s.note = wrap(c.note, smallSize, w)

	maxLabel, maxText := 0.0, 0.0
	for i := range c.c.Bars {
		maxLabel = math.Max(maxLabel, runsWidth(c.labels[i], chartSize))
		maxText = math.Max(maxText, runsWidth(c.texts[i], chartSize))
	}
	s.labelW = math.Max(40, math.Min(maxLabel+chartLabelG, 0.36*w))
	if maxText > 0 {
		s.textW = math.Min(maxText+chartTextG+2, 0.3*w)
	}
	if w-s.labelW-s.textW < 80 {
		s.labelW = math.Max(40, w-s.textW-80)
	}
	s.px0 = l.left + s.labelW
	s.px1 = l.right - s.textW

	s.max = c.c.Max
	if s.max <= 0 {
		for _, b := range c.c.Bars {
			s.max = math.Max(s.max, math.Max(b.Value, math.Max(b.Track, b.Start)))
		}
		for _, m := range c.c.Markers {
			s.max = math.Max(s.max, m.Value)
		}
		for _, t := range c.c.Ticks {
			s.max = math.Max(s.max, t.Value)
		}
	}
	if s.max <= 0 {
		s.max = 1
	}
	past := false
	for _, b := range c.c.Bars {
		past = past || math.Max(b.Value, math.Max(b.Track, b.Start)) > s.max
	}
	for _, m := range c.c.Markers {
		past = past || m.Value > s.max
	}
	if past {
		l.warn("Bar chart %q has values past the end of its scale; they were drawn at the end.", c.c.Title)
	}

	for i := range c.c.Bars {
		lines := wrap(c.labels[i], chartSize, s.labelW-chartLabelG)
		texts := wrap(c.texts[i], chartSize, math.Max(1, s.textW-chartTextG-2))
		s.labels = append(s.labels, lines)
		s.texts = append(s.texts, texts)
		n := max(len(lines), len(texts))
		s.rowH = append(s.rowH, math.Max(chartRow, float64(n)*chartLH+5))
	}

	// Marker labels sit in lanes above the bars: left to right, each in the lowest lane where it
	// doesn't touch the label before it.
	order := make([]int, len(c.c.Markers))
	for i := range order {
		order[i] = i
	}
	sort.SliceStable(order, func(a, b int) bool { return c.c.Markers[order[a]].Value < c.c.Markers[order[b]].Value })
	s.markX = make([]float64, len(order))
	s.markLane = make([]int, len(order))
	var laneEnd []float64
	for _, i := range order {
		mw := regular.width(c.marks[i], markSize)
		x := math.Min(math.Max(s.x(c.c.Markers[i].Value)-mw/2, l.left), l.right-mw)
		lane := 0
		for lane < len(laneEnd) && laneEnd[lane]+6 > x {
			lane++
		}
		if lane == len(laneEnd) {
			laneEnd = append(laneEnd, 0)
		}
		laneEnd[lane] = x + mw
		s.markX[i], s.markLane[i] = x, lane
	}
	s.lanes = len(laneEnd)
	return s
}

// x is the page position of value v on the scale.
func (s *chartSet) x(v float64) float64 {
	return s.px0 + math.Min(math.Max(v, 0), s.max)/s.max*(s.px1-s.px0)
}

func (s *chartSet) titleH(cont bool) float64 {
	t := s.title
	if cont {
		t = s.cont
	}
	if len(t) == 0 {
		return 0
	}
	return float64(len(t))*captionLH + captionGap
}

// frameH is the height a chart part needs besides its rows: title, marker lanes and scale.
func (c *chart) frameH(s *chartSet, cont bool) float64 {
	h := s.titleH(cont)
	if s.lanes > 0 {
		h += float64(s.lanes)*laneH + 3
	}
	if len(c.c.Ticks) > 0 {
		h += tickH
	}
	return h
}

func (s *chartSet) noteH() float64 {
	if len(s.note) == 0 {
		return 0
	}
	return 4 + float64(len(s.note))*smallLH
}

func (c *chart) height(s *chartSet) float64 {
	h := c.frameH(s, false) + s.noteH()
	for _, r := range s.rowH {
		h += r
	}
	return h
}

func (c *chart) before() float64 { return 6 }

// lead is the whole chart when it fits on a page. A chart that breaks across pages needs its title,
// scale and first rows.
func (c *chart) lead(l *layouter) float64 {
	s := c.set(l)
	if h := c.height(s); !c.split && h <= l.full()+eps {
		return h
	}
	h := c.frameH(s, false)
	for _, r := range s.rowH[:min(3, len(s.rowH))] {
		h += r
	}
	return math.Min(h, l.full())
}

func (c *chart) place(l *layouter) {
	s := c.set(l)
	tall := c.height(s) > l.full()+eps
	l.start(c.before(), c.lead(l))
	first, cont := 0, false
	for first < len(c.c.Bars) {
		// as many rows as fit on this page; the note goes with the last ones
		avail := l.room() - c.frameH(s, cont)
		last := first
		used := 0.0
		for last < len(c.c.Bars) && used+s.rowH[last] <= avail+eps {
			used += s.rowH[last]
			last++
		}
		if last == len(c.c.Bars) && used+s.noteH() > avail+eps && last-first > 1 {
			last-- // keep the note with at least the last bar
		}
		if n := len(c.c.Bars); last < n && n-last < 2 && last-first > 2 {
			last = n - 2 // and never leave one bar alone on the next page
		}
		if last == first {
			if !l.fresh {
				l.addPage()
				cont = first > 0
				continue
			}
			last = first + 1 // a bar taller than the page: draw it anyway
			l.warn("A bar chart row is taller than the page.")
		}
		if first == 0 && last < len(c.c.Bars) && tall {
			l.warn("Bar chart %q is taller than a page and was split.", c.c.Title)
		}
		c.draw(l, s, first, last, cont)
		first = last
		if first < len(c.c.Bars) {
			l.addPage()
			cont = true
		}
	}
	if len(s.note) > 0 {
		l.take(4)
		t := textBlock{lines: s.note, size: smallSize, lh: smallLH, color: muted, width: l.width()}
		t.draw(l.page, l.left, l.y, 0, len(t.lines))
		l.take(t.height())
	}
	l.end(10)
}

// draw draws bars first to last (not included) with the title, marker lanes and scale.
func (c *chart) draw(l *layouter, s *chartSet, first, last int, cont bool) {
	p := l.page
	title := s.title
	if cont {
		title = s.cont
	}
	if len(title) > 0 {
		tb := textBlock{lines: title, size: bodySize, lh: captionLH, color: ink, width: l.width()}
		tb.draw(p, l.left, l.y, 0, len(title))
		l.take(tb.height() + captionGap)
	}
	lanesTop := l.y
	if s.lanes > 0 {
		l.take(float64(s.lanes)*laneH + 3)
	}
	rowsTop := l.y
	rowsH := 0.0
	for i := first; i < last; i++ {
		rowsH += s.rowH[i]
	}
	rowsBottom := rowsTop - rowsH

	for _, t := range c.c.Ticks {
		x := s.x(t.Value)
		p.dashLine(x, rowsTop, x, rowsBottom, 0.5, track, 0.01, 2, true)
	}
	p.printf("%s 0.6 w %s %s m %s %s l S\n", ruleDark.stroke(), num(s.px0), num(rowsTop), num(s.px0), num(rowsBottom))

	// bars and tracks
	y := rowsTop
	for i := first; i < last; i++ {
		b := c.c.Bars[i]
		mid := y - s.rowH[i]/2
		if b.Track > b.Start {
			p.fillRect(s.x(b.Start), mid-chartBar/2, s.x(b.Track)-s.x(b.Start), chartBar, track)
		}
		if b.Value > b.Start {
			p.fillRect(s.x(b.Start), mid-chartBar/2, s.x(b.Value)-s.x(b.Start), chartBar, b.Tone.colors().strong)
		}
		y -= s.rowH[i]
	}

	// markers: dashed lines from below their labels to the bottom of the bars
	for i, m := range c.c.Markers {
		x := s.x(m.Value)
		base := lanesTop - float64(s.lanes-s.markLane[i])*laneH + 2.5
		p.dashLine(x, base-2, x, rowsBottom, 0.8, inkSoft, 2.5, 1.8, false)
	}
	for i := range c.c.Markers {
		base := lanesTop - float64(s.lanes-s.markLane[i])*laneH + 2.5
		mw := regular.width(c.marks[i], markSize)
		p.fillRect(s.markX[i]-1.5, base-2, mw+3, laneH-1, white)
		p.text(c.marks[i], regular, s.markX[i], base, markSize, inkSoft)
	}

	// labels and value texts
	y = rowsTop
	for i := first; i < last; i++ {
		b := c.c.Bars[i]
		mid := y - s.rowH[i]/2
		lt := textBlock{lines: s.labels[i], size: chartSize, lh: chartLH, color: ink, width: s.labelW - chartLabelG}
		lt.draw(p, l.left, mid+lt.height()/2, 0, len(lt.lines))
		if tl := s.texts[i]; len(tl) > 0 {
			x := s.x(math.Max(b.Value, math.Max(b.Track, b.Start))) + chartTextG
			tt := textBlock{lines: tl, size: chartSize, lh: chartLH, color: ink, width: s.textW}
			top := mid + tt.height()/2
			for k, ln := range tl {
				p.fillRect(x-1.5, top-float64(k+1)*chartLH+1, ln.width+3, chartLH-2, white)
			}
			tt.draw(p, x, top, 0, len(tl))
		}
		y -= s.rowH[i]
	}
	l.take(rowsH)

	if len(c.c.Ticks) > 0 {
		for i, t := range c.c.Ticks {
			tw := regular.width(c.ticks[i], tickSize)
			x := math.Min(math.Max(s.x(t.Value)-tw/2, l.left), l.right-tw)
			p.text(c.ticks[i], regular, x, l.y-9, tickSize, faint)
		}
		l.take(tickH)
	}
}

package taxdata

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"math/bits"
	"strconv"
	"strings"
	"time"
)

// Money is an amount in whole cents. In the data files it is written in dollars
// (12400 or 5578.5); more than two decimals are refused so no amount is rounded
// silently on load.
type Money int64

// Dollars returns the amount in dollars, dropping cents (amounts in the tables
// are whole dollars except a few base taxes).
func (m Money) Dollars() int64 { return int64(m) / 100 }

func (m Money) String() string {
	neg := m < 0
	c := int64(m)
	if neg {
		c = -c
	}
	s := strconv.FormatInt(c/100, 10)
	if c%100 != 0 {
		s += fmt.Sprintf(".%02d", c%100)
	}
	if neg {
		return "-" + s
	}
	return s
}

func (m *Money) UnmarshalJSON(b []byte) error {
	tok := strings.TrimSpace(string(b))
	if tok == "null" || tok == "" || tok[0] == '"' {
		return fmt.Errorf("expected an amount in dollars, got %s", tok)
	}
	c, err := parseCents(tok)
	if err != nil {
		return err
	}
	*m = Money(c)
	return nil
}

func (m Money) MarshalJSON() ([]byte, error) { return []byte(m.String()), nil }

// parseCents reads a decimal dollar amount exactly ("5578.5" -> 557850).
func parseCents(s string) (int64, error) {
	neg := strings.HasPrefix(s, "-")
	s = strings.TrimPrefix(s, "-")
	whole, frac, _ := strings.Cut(s, ".")
	if whole == "" || strings.ContainsAny(s, "eE+") {
		return 0, fmt.Errorf("invalid amount %q", s)
	}
	if len(frac) > 2 {
		return 0, fmt.Errorf("amount %q has more than two decimals", s)
	}
	for len(frac) < 2 {
		frac += "0"
	}
	w, err := strconv.ParseInt(whole, 10, 64)
	if err != nil {
		return 0, fmt.Errorf("invalid amount %q", s)
	}
	f, err := strconv.ParseInt(frac, 10, 64)
	if err != nil {
		return 0, fmt.Errorf("invalid amount %q", s)
	}
	c := w*100 + f
	if neg {
		c = -c
	}
	return c, nil
}

// Rate is an exact fraction such as 22/100 or 2/37. In the data files it is a
// decimal string ("0.075") or a fraction ("2/37").
type Rate struct {
	Num int64
	Den int64
}

// NewRate returns num/den reduced.
func NewRate(num, den int64) Rate {
	if den < 0 {
		num, den = -num, -den
	}
	g := gcd(abs(num), den)
	if g > 1 {
		num, den = num/g, den/g
	}
	return Rate{Num: num, Den: den}
}

// ParseRate reads "0.075", "22", "2/37".
func ParseRate(s string) (Rate, error) {
	s = strings.TrimSpace(s)
	if n, d, ok := strings.Cut(s, "/"); ok {
		num, err1 := strconv.ParseInt(strings.TrimSpace(n), 10, 64)
		den, err2 := strconv.ParseInt(strings.TrimSpace(d), 10, 64)
		if err1 != nil || err2 != nil || den <= 0 {
			return Rate{}, fmt.Errorf("invalid rate %q", s)
		}
		return NewRate(num, den), nil
	}
	neg := strings.HasPrefix(s, "-")
	s2 := strings.TrimPrefix(s, "-")
	whole, frac, _ := strings.Cut(s2, ".")
	if whole == "" || len(frac) > 9 || strings.ContainsAny(s2, "eE+") {
		return Rate{}, fmt.Errorf("invalid rate %q", s)
	}
	den := int64(1)
	for range frac {
		den *= 10
	}
	w, err := strconv.ParseInt(whole, 10, 64)
	if err != nil {
		return Rate{}, fmt.Errorf("invalid rate %q", s)
	}
	var f int64
	if frac != "" {
		if f, err = strconv.ParseInt(frac, 10, 64); err != nil {
			return Rate{}, fmt.Errorf("invalid rate %q", s)
		}
	}
	num := w*den + f
	if neg {
		num = -num
	}
	return NewRate(num, den), nil
}

func (r *Rate) UnmarshalJSON(b []byte) error {
	tok := strings.TrimSpace(string(b))
	if tok == "null" || tok == "" {
		return errors.New("expected a rate")
	}
	if tok[0] == '"' {
		var s string
		if err := json.Unmarshal(b, &s); err != nil {
			return err
		}
		tok = s
	}
	v, err := ParseRate(tok)
	if err != nil {
		return err
	}
	*r = v
	return nil
}

func (r Rate) MarshalJSON() ([]byte, error) { return json.Marshal(r.String()) }

// String writes the rate as a short decimal when it has one ("0.22"), else as
// a fraction ("2/37").
func (r Rate) String() string {
	if r.Den == 0 {
		return "0"
	}
	d := r.Den
	places := 0
	for d%10 == 0 {
		d /= 10
		places++
	}
	for d%2 == 0 || d%5 == 0 {
		if d%2 == 0 {
			d /= 2
		} else {
			d /= 5
		}
		places++
	}
	if d != 1 {
		return fmt.Sprintf("%d/%d", r.Num, r.Den)
	}
	scale := int64(1)
	for i := 0; i < places; i++ {
		scale *= 10
	}
	n := r.Num * (scale / r.Den)
	neg := n < 0
	if neg {
		n = -n
	}
	s := strconv.FormatInt(n/scale, 10)
	if places > 0 {
		s += "." + fmt.Sprintf("%0*d", places, n%scale)
	}
	if neg {
		s = "-" + s
	}
	return s
}

// Float returns the rate as a float, for display only.
func (r Rate) Float() float64 {
	if r.Den == 0 {
		return 0
	}
	return float64(r.Num) / float64(r.Den)
}

// IsZero reports a zero rate (also the zero value).
func (r Rate) IsZero() bool { return r.Num == 0 }

// Mul returns x times the rate, rounded half away from zero, in the unit of x.
func (r Rate) Mul(x int64) int64 {
	if r.Den == 0 {
		return 0
	}
	return MulDiv(x, r.Num, r.Den)
}

// MulDiv returns a*num/den rounded half away from zero. It works in 128 bits,
// so large amounts times fine fractions cannot overflow; den must be positive.
func MulDiv(a, num, den int64) int64 {
	if den <= 0 {
		panic("taxdata: MulDiv with a non-positive divisor")
	}
	neg := (a < 0) != (num < 0)
	hi, lo := bits.Mul64(uint64(abs(a)), uint64(abs(num)))
	var carry uint64
	lo, carry = bits.Add64(lo, uint64(den)/2, 0)
	hi += carry
	if hi >= uint64(den) {
		panic("taxdata: MulDiv overflow")
	}
	q, _ := bits.Div64(hi, lo, uint64(den))
	if q > 1<<63-1 {
		panic("taxdata: MulDiv overflow")
	}
	if neg {
		return -int64(q)
	}
	return int64(q)
}

func abs(v int64) int64 {
	if v < 0 {
		return -v
	}
	return v
}

func gcd(a, b int64) int64 {
	for b != 0 {
		a, b = b, a%b
	}
	return a
}

// Date is a calendar day ("2026-01-02" in the files).
type Date struct{ time.Time }

func (d *Date) UnmarshalJSON(b []byte) error {
	var s string
	if err := json.Unmarshal(b, &s); err != nil {
		return errors.New("expected a date written as YYYY-MM-DD")
	}
	t, err := time.Parse(time.DateOnly, s)
	if err != nil {
		return fmt.Errorf("invalid date %q (use YYYY-MM-DD)", s)
	}
	d.Time = t
	return nil
}

func (d Date) MarshalJSON() ([]byte, error) { return json.Marshal(d.Format(time.DateOnly)) }

func (d Date) String() string { return d.Format(time.DateOnly) }

// FilingStatus keys used in the data files and by the calculator.
const (
	Single = "single"
	MFJ    = "mfj"
	MFS    = "mfs"
	HOH    = "hoh"
	QSS    = "qss"
)

// Statuses lists the five filing statuses in form order.
var Statuses = []string{Single, MFJ, MFS, HOH, QSS}

// ByStatus holds one value per filing status. Every status must be present in
// the data file.
type ByStatus[T any] struct {
	Single T
	MFJ    T
	MFS    T
	HOH    T
	QSS    T
}

// Get returns the value for a filing status key; ok is false for an unknown key.
func (b ByStatus[T]) Get(status string) (v T, ok bool) {
	switch status {
	case Single:
		return b.Single, true
	case MFJ:
		return b.MFJ, true
	case MFS:
		return b.MFS, true
	case HOH:
		return b.HOH, true
	case QSS:
		return b.QSS, true
	}
	return v, false
}

// For returns the value for a filing status key (the zero value for an
// unknown key; callers validate the status first).
func (b ByStatus[T]) For(status string) T {
	v, _ := b.Get(status)
	return v
}

func (b *ByStatus[T]) slots() map[string]*T {
	return map[string]*T{Single: &b.Single, MFJ: &b.MFJ, MFS: &b.MFS, HOH: &b.HOH, QSS: &b.QSS}
}

func (b *ByStatus[T]) UnmarshalJSON(data []byte) error {
	var obj map[string]json.RawMessage
	if err := json.Unmarshal(data, &obj); err != nil || obj == nil {
		return errors.New("expected an object with one entry per filing status")
	}
	slots := b.slots()
	for k := range obj {
		if _, ok := slots[k]; !ok {
			return fmt.Errorf("unknown filing status %q", k)
		}
	}
	for _, st := range Statuses {
		raw, ok := obj[st]
		if !ok {
			return fmt.Errorf("missing filing status %q", st)
		}
		if err := decodeInto(raw, slots[st], st); err != nil {
			return err
		}
	}
	return nil
}

func (b ByStatus[T]) MarshalJSON() ([]byte, error) {
	var buf bytes.Buffer
	buf.WriteByte('{')
	for i, st := range Statuses {
		v, _ := b.Get(st)
		raw, err := json.Marshal(v)
		if err != nil {
			return nil, err
		}
		if i > 0 {
			buf.WriteByte(',')
		}
		fmt.Fprintf(&buf, "%q:%s", st, raw)
	}
	buf.WriteByte('}')
	return buf.Bytes(), nil
}

// JointOther is an amount the law sets for joint returns and for everyone
// else ("$150,000 ($300,000 in the case of a joint return)"). A qualifying
// surviving spouse files no joint return, so the "other" amount applies.
type JointOther struct {
	Joint Money `json:"joint"`
	Other Money `json:"other"`
}

// For picks the amount for a filing status.
func (j JointOther) For(status string) Money {
	if status == MFJ {
		return j.Joint
	}
	return j.Other
}

// MFSOther is an amount with a separate (usually half) figure for married
// filing separately.
type MFSOther struct {
	Other Money `json:"other"`
	MFS   Money `json:"mfs"`
}

// For picks the amount for a filing status.
func (m MFSOther) For(status string) Money {
	if status == MFS {
		return m.MFS
	}
	return m.Other
}

// PhaseStep is a phase-out that removes PerStep for each Step of income over a
// threshold; Round says whether a partial step counts ("up") or not ("down").
type PhaseStep struct {
	Step    Money  `json:"step"`
	PerStep Money  `json:"perStep"`
	Round   string `json:"round"`
}

// Steps returns how many steps an excess (in cents) counts for.
func (p PhaseStep) Steps(excess int64) int64 {
	if excess <= 0 || p.Step <= 0 {
		return 0
	}
	n := excess / int64(p.Step)
	if p.Round == "up" && excess%int64(p.Step) != 0 {
		n++
	}
	return n
}

// PhaseRange is a phase-out that starts at Start and is complete Width later.
type PhaseRange struct {
	Start Money `json:"start"`
	Width Money `json:"width"`
}

// End is where the phase-out is complete.
func (p PhaseRange) End() Money { return p.Start + p.Width }

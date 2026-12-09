package findings

import (
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// Word helpers for findings (final-ux 1.3: plain words, whole dollars on the
// return, cents where an entry is compared with a statement).

// Number writes whole dollars with thousands separators: 247600 -> "247,600".
func Number(d int64) string {
	neg := d < 0
	if neg {
		d = -d
	}
	s := strconv.FormatInt(d, 10)
	var b strings.Builder
	if neg {
		b.WriteString("−")
	}
	for i := range s {
		if i > 0 && (len(s)-i)%3 == 0 {
			b.WriteByte(',')
		}
		b.WriteByte(s[i])
	}
	return b.String()
}

// Money writes whole dollars as "$1,668". It never shows a minus sign: the
// words around it say refund or owe, saves or costs.
func Money(dollars int64) string {
	if dollars < 0 {
		dollars = -dollars
	}
	return "$" + Number(dollars)
}

// Dollars rounds cents to whole dollars, half away from zero, as the forms do.
func Dollars(cents int64) int64 {
	if cents >= 0 {
		return (cents + 50) / 100
	}
	return -((-cents + 50) / 100)
}

// MoneyOf writes cents as whole dollars: 800000 -> "$8,000".
func MoneyOf(cents int64) string { return Money(Dollars(cents)) }

// MoneyCents writes cents with the cents shown: 120000 -> "$1,200.00".
func MoneyCents(cents int64) string {
	if cents < 0 {
		cents = -cents
	}
	return "$" + Number(cents/100) + "." + strconv.FormatInt(100+cents%100, 10)[1:]
}

// Plural writes "1 sale" or "3 sales".
func Plural(n int, one, many string) string {
	if n == 1 {
		return "1 " + one
	}
	return strconv.Itoa(n) + " " + many
}

// Count writes a small count in words ("two" to "nine"; digits from 10, and
// for 0 and 1 too).
func Count(n int) string {
	words := []string{"", "", "two", "three", "four", "five", "six", "seven", "eight", "nine"}
	if n >= 2 && n < len(words) {
		return words[n]
	}
	return strconv.Itoa(n)
}

// Join joins words as "a, b and c".
func Join(ws []string) string {
	switch len(ws) {
	case 0:
		return ""
	case 1:
		return ws[0]
	}
	return strings.Join(ws[:len(ws)-1], ", ") + " and " + ws[len(ws)-1]
}

// Cap starts a sentence with a capital letter. It reads the first letter
// whole, however many bytes it takes, so names such as "Élodie", "Øyvind" or
// "Жанна" keep their letter. A letter that is already a capital stays as it
// is; a letter of an alphabet without capitals ("李") too. A two-letter
// character such as "ǆ" becomes its title form "ǅ", as at the start of a
// sentence.
func Cap(s string) string {
	r, n := utf8.DecodeRuneInString(s)
	if n == 0 || r == utf8.RuneError || unicode.IsUpper(r) || unicode.IsTitle(r) {
		return s
	}
	u := unicode.ToTitle(r)
	if u == r {
		return s
	}
	return string(u) + s[n:]
}

// Date writes "Nov 6, 2026".
func Date(t time.Time) string { return t.Format("Jan 2, 2006") }

// DateOf writes a YYYY-MM-DD date as "Nov 6, 2026" (the text itself when it
// is not a date).
func DateOf(s string) string {
	t, err := time.Parse(time.DateOnly, s)
	if err != nil {
		return s
	}
	return Date(t)
}

// Percent writes a rate as "10%" or "3.8%".
func Percent(rate float64) string {
	p := rate * 100
	if p == float64(int64(p)) {
		return strconv.FormatInt(int64(p), 10) + "%"
	}
	return strconv.FormatFloat(p, 'f', 1, 64) + "%"
}

// Sentences splits a text after its first sentence: the title and the rest.
// Only ". ", "? " and "! " followed by a capital letter of any alphabet
// ("Leo", "Élodie"), a digit or "$" end a sentence. A period inside a number
// ("$1,200.00") never does, nor one after a short form followed by a small
// letter ("a U.S. citizen"). Spell out a short form followed by a capital or
// a number first ("Pub. 525": see Plain).
func Sentences(text string) (first, rest string) {
	text = strings.TrimSpace(text)
	for i := 0; i+2 < len(text); i++ {
		if (text[i] == '.' || text[i] == '?' || text[i] == '!') && text[i+1] == ' ' {
			n, _ := utf8.DecodeRuneInString(text[i+2:])
			if unicode.IsUpper(n) || unicode.IsTitle(n) || n >= '0' && n <= '9' || n == '$' {
				return text[:i+1], strings.TrimSpace(text[i+2:])
			}
		}
	}
	return text, ""
}

// Plain spells out the short forms that words taken from elsewhere (the
// workpaper's issues and open questions) may use, so a finding follows
// final-ux 1.3, "no acronym without its words": "HSA" becomes "health savings
// account", "MSA" "medical savings account" and "Pub. 525" "Publication 525".
// The names in keep (an issuer such as "HSA Bank", a document's label, a
// person's name) are never changed; a short form the words already spell out
// stays as it is; a short form that starts a sentence starts it with a
// capital. Form names (W-2, 1099-SA) and IRA are names, as final-ux 5 uses
// them.
func Plain(s string, keep ...string) string {
	var names [][2]int // where the names of keep are in s
	for _, k := range keep {
		if k = strings.TrimSpace(k); k == "" {
			continue
		}
		for i := 0; ; {
			j := strings.Index(s[i:], k)
			if j < 0 {
				break
			}
			names = append(names, [2]int{i + j, i + j + len(k)})
			i += j + len(k)
		}
	}
	inName := func(m []int) bool {
		for _, n := range names {
			if m[0] < n[1] && n[0] < m[1] {
				return true
			}
		}
		return false
	}
	type edit struct {
		from, to int
		words    string
	}
	var edits []edit
	for _, m := range rePub.FindAllStringIndex(s, -1) {
		if !inName(m) {
			edits = append(edits, edit{m[0], m[0] + len("Pub."), "Publication"})
		}
	}
	lower := strings.ToLower(s)
	for _, sf := range shortForms {
		if strings.Contains(lower, sf.words) {
			continue
		}
		for _, m := range sf.re.FindAllStringIndex(s, -1) {
			if inName(m) {
				continue
			}
			w := sf.words
			if strings.HasSuffix(s[m[0]:m[1]], "s") {
				w += "s"
			}
			if before := strings.TrimRight(s[:m[0]], " "); before == "" || strings.HasSuffix(before, ".") || strings.HasSuffix(before, "?") || strings.HasSuffix(before, "!") {
				w = Cap(w)
			}
			edits = append(edits, edit{m[0], m[1], w})
		}
	}
	if len(edits) == 0 {
		return s
	}
	sort.Slice(edits, func(i, j int) bool { return edits[i].from < edits[j].from })
	var b strings.Builder
	last := 0
	for _, e := range edits {
		b.WriteString(s[last:e.from])
		b.WriteString(e.words)
		last = e.to
	}
	b.WriteString(s[last:])
	return b.String()
}

var (
	rePub = regexp.MustCompile(`\bPub\. \d`)
	// shortForms are the short forms Plain spells out ("HSAs" in the plural).
	shortForms = []struct {
		re    *regexp.Regexp
		words string
	}{
		{regexp.MustCompile(`\bHSAs?\b`), "health savings account"},
		{regexp.MustCompile(`\bMSAs?\b`), "medical savings account"},
	}
)

// Words counts the words of a title (final-ux 5: 12 words or fewer, where the
// catalog's exact words allow).
func Words(s string) int { return len(strings.Fields(s)) }

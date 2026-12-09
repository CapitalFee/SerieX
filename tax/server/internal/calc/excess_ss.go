package calc

import (
	"fmt"
	"strconv"
	"strings"
)

// employerSS is the social security tax one employer withheld from one
// person, over all of that employer's Forms W-2.
type employerSS struct {
	name   string
	cents  int64
	inputs []ExplainInput
}

// ssByEmployer groups a person's Form W-2 box 4 amounts by employer for
// Schedule 3 line 11. The yearly maximum caps what each employer withholds,
// so two W-2s from one employer count as one employer: one cap, and not
// "more than one employer" (2025 Instructions for Form 1040, Schedule 3 line
// 11). W-2s match by employer identification number (box b). Without the
// number a W-2 stands alone; two such W-2s under the same employer name get
// a note, since they may be one employer.
func (r *ret) ssByEmployer(o Owner) []employerSS {
	var out []employerSS
	at := map[string]int{}
	unnumbered := map[string]int{}
	for i, w := range r.in.W2s {
		if ownerOf(w.Owner) != o || w.SSTax.Cents == 0 {
			continue
		}
		name := w.Employer
		if name == "" {
			name = "employer " + strconv.Itoa(i+1)
		}
		key := "w2:" + strconv.Itoa(i)
		if ein := einDigits(w.EIN); ein != "" {
			key = "ein:" + ein
		} else if n := strings.Join(strings.Fields(strings.ToLower(w.Employer)), " "); n != "" {
			unnumbered[n]++
			if unnumbered[n] == 2 {
				r.note(NoteReview, "f1040s3", "11", fmt.Sprintf("Two Forms W-2 of %s from %s have no employer identification number. If they come from the same employer, its social security tax counts against one maximum and gives no credit on Schedule 3 line 11; add box b to check.", r.name(o), w.Employer))
			}
		}
		j, ok := at[key]
		if !ok {
			j = len(out)
			at[key] = j
			out = append(out, employerSS{name: name})
		}
		out[j].cents += w.SSTax.Cents
		out[j].inputs = append(out[j].inputs, in("W-2 box 4, "+name+" ("+r.name(o)+")", w.SSTax))
	}
	return out
}

// einDigits returns the nine digits of an employer identification number, or
// "" when it does not have nine.
func einDigits(ein string) string {
	var b strings.Builder
	for _, c := range ein {
		if c >= '0' && c <= '9' {
			b.WriteRune(c)
		}
	}
	if b.Len() != 9 {
		return ""
	}
	return b.String()
}

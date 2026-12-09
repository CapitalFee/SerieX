package calc

import (
	"errors"
	"sort"
	"strconv"
	"strings"
	"testing"
)

// selfEmploymentOnly runs a test with only the core and the self-employment
// modules in the slots: other tracks' forms (Form 8959, the earned income
// credit, Form 2210, ...) change totals that the hand-worked numbers here
// leave out.
func selfEmploymentOnly(t *testing.T) {
	t.Helper()
	saved := modules
	mine := map[Slot]string{SlotBusinessIncome: "f1040sc", SlotSelfEmployment: "f1040sse", SlotAdjustments: "f1040s1", SlotQBI: "f8995", SlotAfterReturn: "f1040sc"}
	var only [slotCount][]module
	for s := Slot(0); s < slotCount; s++ {
		for _, m := range modules[s] {
			if mine[s] == m.form {
				only[s] = append(only[s], m)
			}
		}
	}
	modules = only
	t.Cleanup(func() { modules = saved })
}

// seForm returns one instance of a form among the attached forms.
func seForm(res *Result, id, owner string, copy int) *Form {
	for _, f := range res.Forms {
		if f.ID == id && f.Owner == owner && f.Copy == copy {
			return f
		}
	}
	return nil
}

// seUnused returns one instance of a form among the forms figured but not
// attached.
func seUnused(res *Result, id, owner string) *Form {
	for _, f := range res.Unused {
		if f.ID == id && f.Owner == owner {
			return f
		}
	}
	return nil
}

// seLines checks lines of a form instance; a blank line counts as 0.
func seLines(t *testing.T, what string, f *Form, want map[string]int64) {
	t.Helper()
	if f == nil {
		t.Errorf("%s: form not found; want %v", what, want)
		return
	}
	keys := make([]string, 0, len(want))
	for k := range want {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		if got := f.Lines[k]; got != want[k] {
			t.Errorf("%s line %s = %d, want %d", what, k, got, want[k])
		}
	}
}

func seText(t *testing.T, what string, f *Form, want map[string]string) {
	t.Helper()
	if f == nil {
		t.Errorf("%s: form not found", what)
		return
	}
	for k, v := range want {
		if got := f.Text[k]; got != v {
			t.Errorf("%s text %s = %q, want %q", what, k, got, v)
		}
	}
}

func seChecks(t *testing.T, what string, f *Form, keys ...string) {
	t.Helper()
	if f == nil {
		t.Errorf("%s: form not found", what)
		return
	}
	for _, k := range keys {
		if !f.Checks[k] {
			t.Errorf("%s: box %s is not checked (checks %v)", what, k, f.Checks)
		}
	}
}

// seField checks that Compute refuses the input at a field path.
func seField(t *testing.T, in Input, field string) {
	t.Helper()
	_, err := Compute(in)
	var ie *InputError
	if !errors.As(err, &ie) || ie.ValidationField() != field {
		t.Errorf("want an input error at %s, got %v", field, err)
	}
}

func seNote(res *Result, kind string, parts ...string) bool {
	for _, n := range res.Notes {
		if kind != "" && n.Kind != kind {
			continue
		}
		ok := true
		for _, p := range parts {
			if !strings.Contains(n.Message, p) {
				ok = false
				break
			}
		}
		if ok {
			return true
		}
	}
	return false
}

// seResolve finds the line an explanation input points to
// ("f1040sc#1@spouse:31", "f1040s1:ws.serp.you.deducted", the format of
// seLineRef) among the attached and the unused forms.
func seResolve(res *Result, ref string) (int64, bool) {
	f, key := seLocate(res, ref)
	if f == nil {
		return 0, false
	}
	v, ok := f.Lines[key]
	return v, ok
}

// seLocate finds the form instance and line key a reference names.
func seLocate(res *Result, ref string) (*Form, string) {
	form, key, ok := strings.Cut(ref, ":")
	if !ok {
		return nil, ""
	}
	owner, cp := "", 0
	if i := strings.Index(form, "@"); i >= 0 {
		form, owner = form[:i], form[i+1:]
	}
	if i := strings.Index(form, "#"); i >= 0 {
		n, err := strconv.Atoi(form[i+1:])
		if err != nil {
			return nil, ""
		}
		form, cp = form[:i], n
	}
	for _, f := range append(append([]*Form(nil), res.Forms...), res.Unused...) {
		if f.ID == form && f.Copy == cp && f.Owner == owner {
			return f, key
		}
	}
	return nil, ""
}

// seReaches reports whether following the inputs of a line, and of the lines
// they name in turn, reaches an input with the source src: the trace the
// screens follow from a form line back to a document box.
func seReaches(res *Result, ref, src string) bool {
	seen := map[string]bool{}
	var walk func(ref string) bool
	walk = func(ref string) bool {
		if seen[ref] {
			return false
		}
		seen[ref] = true
		f, key := seLocate(res, ref)
		if f == nil {
			return false
		}
		for _, x := range f.Explain[key].Inputs {
			if x.Src == src || x.Line != "" && walk(x.Line) {
				return true
			}
		}
		return false
	}
	return walk(ref)
}

// seCheckInputs checks the inputs of one line's explanation: every input
// with an amount that names a line points to a line that exists, and an
// input labeled "Line ..." carries that line's amount (or its negative, for
// a line subtracted). With sum, the inputs also add up to the line; with
// exact, each input names a line and carries exactly its amount.
func seCheckInputs(t *testing.T, what string, res *Result, f *Form, key string, sum, exact bool) {
	t.Helper()
	e := f.Explain[key]
	var total int64
	for _, x := range e.Inputs {
		total += x.Cents
		if x.Line == "" {
			if exact {
				t.Errorf("%s: %s line %s input %q names no line", what, f.ID, key, x.Label)
			}
			continue
		}
		v, ok := seResolve(res, x.Line)
		switch {
		case !ok && (x.Cents != 0 || exact):
			t.Errorf("%s: %s line %s input %q points to %s, which does not exist", what, f.ID, key, x.Label, x.Line)
		case ok && exact && v*100 != x.Cents:
			t.Errorf("%s: %s line %s input %q is %d but %s is %d", what, f.ID, key, x.Label, x.Cents/100, x.Line, v)
		case ok && strings.HasPrefix(x.Label, "Line ") && v*100 != x.Cents && -v*100 != x.Cents:
			t.Errorf("%s: %s line %s input %q is %d but %s is %d", what, f.ID, key, x.Label, x.Cents/100, x.Line, v)
		}
	}
	if sum && (len(e.Inputs) == 0 || total != f.Lines[key]*100) {
		t.Errorf("%s: %s line %s = %d, but its inputs add up to %d (%d inputs)", what, f.ID, key, f.Lines[key], total/100, len(e.Inputs))
	}
}

// seHasInput reports whether a line's explanation lists an input naming ref.
func seHasInput(f *Form, key, ref string) bool {
	for _, x := range f.Explain[key].Inputs {
		if x.Line == ref {
			return true
		}
	}
	return false
}

func seYes() *bool { v := true; return &v }
func seNo() *bool  { v := false; return &v }

// seShop is a business with receipts not on a form and the given expenses.
func seShop(o Owner, name string, receipts int64, ex BusinessExpenses) Business {
	return Business{Owner: o, Name: name, Description: "Consulting", MateriallyParticipated: seYes(),
		Receipts: []Receipt{{Form: "1099-NEC", Payer: "Client of " + name, Amount: Dollars(receipts)}}, Expenses: ex}
}

// seStatutory is statutory employee pay put on its own Schedule C.
func seStatutory(o Owner, name string, pay int64) Business {
	return Business{Owner: o, Name: name, Description: "Insurance sales", Statutory: true, MateriallyParticipated: seYes(),
		Receipts: []Receipt{{Form: "W-2", Payer: name, Amount: Dollars(pay)}}}
}

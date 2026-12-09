package findings

import "seriextax/internal/engine"

// The N group: N00 "Nothing to fix" (final-ux 5, shown when "nothing open").
// It runs late, after every other group, with the amounts at stake and the
// household's decisions known: it shows only when no other finding is open,
// that is when every other finding has a decision ("Checked", "Not for us")
// or there is none. Ways to save and notes count as open too, so a 2026
// return keeps X02 "Final 2026 IRS forms aren't out yet" open, and N00 away,
// until the final forms are out or X02 is set aside.
func init() {
	Register(Group{ID: "N", Codes: []string{"N00"}, Late: true, Find: nothingToFix})
}

func nothingToFix(c *Context) {
	if c.Open() > 0 {
		return
	}
	c.Add(engine.Finding{
		ID: ID("N00", "nothing"), Code: "N00", Kind: Note,
		Title: "Nothing to fix.",
		Why:   "Everything we can check looks right.",
	})
}

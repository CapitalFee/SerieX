package api

import "seriextax/internal/httpx"

// "Print the to-do list" on Home (final-ux 3.3), owned by track B9b
// planning-report (CONTRACT-2.md section 6): the dated checklist of page 1
// of the planning report (final-ux 9.7), alone. It answers 501 "not built
// yet" until B9b fills it.

// POST /api/h/{hid}/y/{year}/print/todo -> application/pdf
func (r *engineRoutes) printToDo(c *httpx.Ctx) error {
	p, err := r.printer()
	if err != nil {
		return err
	}
	f, err := p.ToDo(c.Context(), c.H, c.Year)
	if err != nil {
		return engineError(err)
	}
	return writeFile(c.W, f, false)
}

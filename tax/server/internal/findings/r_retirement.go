package findings

import (
	"fmt"
	"strings"
	"time"

	"seriextax/internal/calc"
	"seriextax/internal/engine"
	"seriextax/internal/filing"
	"seriextax/internal/model"
	"seriextax/internal/strategies"
	"seriextax/internal/taxdata"
)

// The R group: retirement and health savings accounts (final-ux 5, R01 to
// R07).
//
// R01 and R03 are ways to save that a strategy of the Plan step carries out
// (S01, S04). They are made from the strategy's own card (track B7a's
// internal/strategies): its offer for the person, applied the way the Plan
// step applies it (room left, what the paychecks left can pay, the Roth
// catch-up rule, due dates), and the tax it saves is figured by a second
// calculator run of that move. They are shown on your return; a plan shows
// the same moves on its own cards.
func init() {
	Register(Group{ID: "R", Codes: []string{"R01", "R02", "R03", "R04", "R05", "R06", "R07"}, Find: retirement})
}

func retirement(c *Context) {
	env := c.strategyEnv()
	r01Workplace(c, env)
	r02RothCatchUp(c, env)
	r03HSARoom(c, env)
	r04HSAExcess(c)
	r05IRARoom(c, env)
	r06Required(c)
	r07Attach(c)
}

// ---------------------------------------------------------------------------
// R01 (save): room left in a workplace plan, with paychecks left to put it
// in: "Harold can still put $14,500 into the 401(k) before tax for 2026:
// about $3,190 less tax. Ask payroll before Nov 6." The room is the before-tax
// room of the S01 card (the elective deferral limit, plus the catch-up when it
// can go in before tax, less box 12 so far), as far as the paychecks left can
// pay it; the saving is the change in total tax with that much less pay in
// box 1 (and, when withholding follows payroll changes, less withheld).
// Only an estimated W-2 has paychecks left (a real W-2 is the year's last
// word): with a pay stub, until its last pay date; without one, until the
// year ends, the S01 card then counting the pay left in the year. The money
// goes in through payroll, so the words say to ask payroll before the next
// paycheck (or the first one of a year still ahead).

func r01Workplace(c *Context, env *strategies.Env) {
	if c.Plan() || env == nil || strategies.Lookup("s01") == nil {
		return
	}
	for _, o := range strategies.Lookup("s01").Offers(env) {
		if o.Person == "" || o.Fit != "fits" {
			continue
		}
		person := o.Person
		w, ok := w2Doc(env, person, paramsOf(o).Document)
		if !ok || !w.Estimate {
			continue
		}
		// when to ask payroll: before the next paycheck (from the pay stub),
		// before the first one of a year still ahead, or before the last one
		ask := fmt.Sprintf("Ask payroll before the last paycheck of %d.", c.Year)
		switch p := w.Paychecks; {
		case p != nil && p.PaychecksLeft <= 0, p == nil && env.YearEnded():
			continue
		case p != nil && len(p.PayDatesLeft) > 0:
			ask = "Ask payroll before " + strategies.ShortDate(strategies.ParseDate(p.PayDatesLeft[0])) + "."
		case c.Today().Year() < c.Year:
			ask = fmt.Sprintf("Ask payroll before the first paycheck of %d.", c.Year)
		}
		// all the room the paychecks left can pay (the card lowers what it is
		// asked to its room)
		it, in, err := applyOffer(env, "s01", o, &allTheRoom)
		if err != nil || it.Amount <= 0 || it.Card.Fit.State != "fits" {
			continue
		}
		room := it.Amount
		into := "the " + strategies.PlanName(w.Plan)
		if c.Name(person) == "you" {
			into = "your " + strategies.PlanName(w.Plan)
		}
		lead := fmt.Sprintf("%s can still put %s into %s before tax for %d", c.subject(person), Money(room), into, c.Year)
		c.Add(engine.Finding{
			ID: ID("R01", person), Code: "R01", Kind: Save, Title: lead + ".", Why: ask,
			Next:    fmt.Sprintf("put %s more into %s %s through payroll", Money(room), c.Possessive(person), strategies.PlanName(w.Plan)),
			Buttons: []engine.FindingButton{tryInPlanFor("s01", person), NotForUs()},
		}, Stake{
			Only: true, Measure: taxDrop, Change: withInput(in),
			Words: func(f *engine.Finding, amount int64, _, _ *calc.Result) {
				if amount > 0 {
					f.Title = fmt.Sprintf("%s: about %s less tax.", lead, Money(amount))
				}
			},
		})
	}
}

// w2Doc finds a filer's W-2 as the strategies read it.
func w2Doc(env *strategies.Env, person string, id int64) (strategies.W2Doc, bool) {
	for _, w := range env.W2s(person) {
		if w.ID == id || id == 0 && w.Plan != "" {
			return w, true
		}
	}
	return strategies.W2Doc{}, false
}

// ---------------------------------------------------------------------------
// R02 (note): the catch-up must be Roth money, because last year's Social
// Security wages (W-2 box 3) from the employer whose plan takes it were over
// the threshold (Internal Revenue Code section 414(v)(7); $150,000 of 2025
// wages for 2026, Notice 2025-67). From 2026 on, while the year is still
// open; last year's wages come from Planning details or last year's W-2.

func r02RothCatchUp(c *Context, env *strategies.Env) {
	if env == nil || c.Year < 2026 || env.YearEnded() {
		return
	}
	thr := env.Amounts.RothCatchUpWages
	if thr.Dollars <= 0 {
		return
	}
	for _, p := range c.Filers() {
		if env.Age(p) < 50 {
			continue
		}
		for _, w := range env.W2s(p) {
			if w.Plan == "" || w.Body.StatutoryEmployee {
				continue
			}
			prior := env.PriorSocialSecurityWages(p, w.Employer, w.EIN)
			if !prior.Known || prior.Cents <= thr.Dollars*100 {
				continue
			}
			whose := Cap(c.Possessive(p))
			wages := fmt.Sprintf("the %d Social Security wages", c.Year-1)
			if c.Name(p) == "you" {
				wages = fmt.Sprintf("your %d Social Security wages", c.Year-1)
			}
			c.Add(engine.Finding{
				ID: ID("R02", p), Code: "R02", Kind: Note,
				Title: fmt.Sprintf("%s catch-up money must go in as Roth money in %d, because %s from %s were over %s.",
					whose, c.Year, wages, w.Employer, thr.Words()),
				Why:     fmt.Sprintf("It won't lower %d tax.", c.Year),
				Buttons: []engine.FindingButton{Open("Explain", strategyFor("s01", p))},
			})
			break
		}
	}
}

// ---------------------------------------------------------------------------
// R03 (save): room left in a health savings account, which money put in
// directly can fill until the filing deadline: "Your health savings account
// has $3,750 of room left for 2026: about $825 less tax. You can add it until
// Apr 15, 2027." The room is the calculator's own Form 8889 figure; the
// saving comes from a second run with the S04 card's move.

func r03HSARoom(c *Context, env *strategies.Env) {
	if c.Plan() || env == nil || strategies.Lookup("s04") == nil {
		return
	}
	offers := strategies.Lookup("s04").Offers(env)
	accounts := 0
	for _, o := range offers {
		if o.Person != "" {
			accounts++
		}
	}
	for _, o := range offers {
		if o.Person == "" || o.Fit != "fits" {
			continue
		}
		person := o.Person
		room := strategies.Line(c.Calc, "f1040", "ws.hsa."+string(calcOwner(person))+".room")
		if room <= 0 {
			continue
		}
		it, in, err := applyOffer(env, "s04", o, &room)
		if err != nil || it.Amount <= 0 {
			continue
		}
		whose := "Your"
		if accounts > 1 {
			whose = Cap(c.Possessive(person))
		}
		lead := fmt.Sprintf("%s health savings account has %s of room left for %d", whose, Money(room), c.Year)
		c.Add(engine.Finding{
			ID: ID("R03", person), Code: "R03", Kind: Save, Title: lead + ".",
			Why:     fmt.Sprintf("You can add it until %s.", Date(env.FileDate())),
			Next:    fmt.Sprintf("put %s more into the health savings account by %s", Money(room), Date(env.FileDate())),
			Buttons: []engine.FindingButton{tryInPlanFor("s04", person), NotForUs()},
		}, Stake{
			Only: true, Measure: taxDrop, Change: withInput(in),
			Words: func(f *engine.Finding, amount int64, _, _ *calc.Result) {
				if amount > 0 {
					f.Title = fmt.Sprintf("%s: about %s less tax.", lead, Money(amount))
				}
			},
		})
	}
}

func calcOwner(person string) calc.Owner {
	if person == model.PersonSpouse {
		return calc.Spouse
	}
	return calc.Taxpayer
}

// ---------------------------------------------------------------------------
// R04 (check): health savings account contributions over the limit, not
// taken out yet (the calculator's Form 8889 figure ws.hsa.<owner>.excess):
// the 6% tax of Form 5329 applies each year it stays in, unless it is taken
// out with its earnings by the due date of the return (with an extension,
// Internal Revenue Code section 4973(g)).

func r04HSAExcess(c *Context) {
	f1040 := c.Form("f1040")
	if f1040 == nil {
		return
	}
	accounts := 0
	for _, p := range c.Filers() {
		if _, ok := f1040.Lines["ws.hsa."+string(calcOwner(p))+".room"]; ok {
			accounts++
		}
	}
	due := c.dueDate()
	excessRate := Percent(otherTaxRate(c.Year, "forms.excess.rate", taxdata.NewRate(6, 100)).Float())
	for _, p := range c.Filers() {
		excess := f1040.Lines["ws.hsa."+string(calcOwner(p))+".excess"]
		if excess <= 0 {
			continue
		}
		title := fmt.Sprintf("You put %s more into the health savings account than the %d limit.", Money(excess), c.Year)
		if accounts > 1 {
			title = fmt.Sprintf("%s more than the %d limit went into %s health savings account.", Money(excess), c.Year, c.Possessive(p))
		}
		why := fmt.Sprintf("Take it out with its earnings by %s, or a %s tax applies each year.", Date(due), excessRate)
		if c.Today().After(due) {
			why = fmt.Sprintf("It wasn't taken out by %s, so a %s tax applies each year it stays in.", Date(due), excessRate)
		}
		line := ""
		if f := c.ownerForm("f5329", p); f != nil {
			if _, ok := f.Lines["49"]; ok {
				line = lineRef(f, "49")
			}
		}
		if f := c.ownerForm("f8889", p); line == "" && f != nil {
			line = lineRef(f, "13")
		}
		var buttons []engine.FindingButton
		if line != "" {
			buttons = append(buttons, Explain(line))
		}
		next := fmt.Sprintf("take %s and its earnings out of the health savings account by %s", Money(excess), Date(due))
		if c.Today().After(due) {
			next = ""
		}
		c.Add(engine.Finding{ID: ID("R04", p), Code: "R04", Kind: Check, Title: title, Why: why, Next: next, Buttons: buttons})
	}
}

// ---------------------------------------------------------------------------
// R05 (note): room left in an IRA that can't be deducted at this income:
// "Maria can still put up to $8,600 into an IRA for 2026 until Apr 15, 2027.
// At your income it can't be deducted; a Roth IRA is allowed." The room is the
// S03 card's (the limit with the catch-up at 50 or older, as far as the pay
// from work allows, less what is in for the year). One second run with each
// filer's room put in as a traditional IRA contribution shows whose part is
// deducted (the IRA Deduction Worksheet line 12 of each filer, on Form 1040
// "ws.ira.<you|spouse>.12"). When some can be deducted, S03 is a way to save
// in the Plan step instead.

func r05IRARoom(c *Context, env *strategies.Env) {
	if c.Plan() || env == nil || strategies.Lookup("s03") == nil {
		return
	}
	type room struct {
		person  string
		dollars int64
	}
	var rooms []room
	all := strategies.NewStack(env) // every filer's room, as two cards of a plan
	for _, o := range strategies.Lookup("s03").Offers(env) {
		if o.Person == "" || o.Fit == "tooLate" {
			continue
		}
		it, _, err := applyOffer(env, "s03", o, &allTheRoom)
		if err != nil || it.Amount <= 0 || applyOn(all, "s03", o, it.Amount) != nil {
			continue
		}
		rooms = append(rooms, room{o.Person, it.Amount})
	}
	roth := rothAllowed(c, env)
	for _, r := range rooms {
		col := "you"
		if r.person == model.PersonSpouse {
			col = "spouse"
		}
		deduction := "f1040:ws.ira." + col + ".12"
		c.Add(engine.Finding{
			ID: ID("R05", r.person), Code: "R05", Kind: Note,
			Title:   fmt.Sprintf("%s can still put up to %s into an IRA for %d until %s.", c.subject(r.person), Money(r.dollars), c.Year, Date(env.FileDate())),
			Why:     "At your income it can't be deducted; " + roth,
			Buttons: []engine.FindingButton{Open("Explain", strategyFor("s03", r.person))},
		}, Stake{
			// kept only when the second run deducts none of this filer's
			// money (every filer's finding figures the same input once)
			Only: true, Change: withInput(all.In),
			Measure: func(base, alt *calc.Result) int64 {
				a, _ := LineOf(alt, deduction)
				b, _ := LineOf(base, deduction)
				if a > b {
					return 0
				}
				return 1
			},
			Words: func(f *engine.Finding, _ int64, _, _ *calc.Result) { f.AtStake = 0 },
		})
	}
}

// rothAllowed says whether a Roth IRA is allowed at the return's income
// (the Roth IRA phase-out of Internal Revenue Code section 408A(c)(3), on
// adjusted gross income without the IRA and student loan deductions).
func rothAllowed(c *Context, env *strategies.Env) string {
	am := env.Amounts
	ph := am.RothSingle
	switch c.Status() {
	case "mfj", "qss":
		ph = am.RothJoint
	case "mfs":
		ph = am.RothMFS
	}
	magi := c.Calc.Summary.AGI + lineAt(c.Calc, "f1040s1", "20") + lineAt(c.Calc, "f1040s1", "21")
	switch {
	case magi < ph.Start:
		return "a Roth IRA is allowed."
	case magi < ph.End():
		return "a Roth IRA is allowed, but less than the full amount."
	}
	return "a Roth IRA isn't allowed either."
}

// ---------------------------------------------------------------------------
// R06 (check): a required withdrawal from traditional IRAs (Publication
// 590-B; calc.RequiredDistribution with the Uniform Lifetime Table) once the
// owner reaches the age it starts, when last year's balance is known
// (Planning details) or the custodian's figure is. The first one may wait
// until April 1 of the next year. Payouts from traditional IRAs this year
// count toward it (a Roth IRA payout, a rollover or an inherited account's
// payout doesn't).

func r06Required(c *Context) {
	if c.Plan() {
		return
	}
	for _, p := range c.Filers() {
		person := c.Person(p)
		if person == nil || person.BirthDate == "" {
			continue
		}
		// last year's balance (Planning details, kept for Plan and this
		// finding only), and the return's own facts when it has them: the
		// custodian's figure and last year's first withdrawal put off
		var balance, custodian, deferred int64
		for _, f := range c.Work.Facts.IRAs {
			if f.Person == p {
				balance = f.PriorYearEndValue.Cents
			}
		}
		for _, x := range c.Input.OtherTaxForms.IRAs {
			if x.Owner == calcOwner(p) || x.Owner == "" && p == model.PersonTaxpayer {
				custodian, deferred = x.RequiredDistribution.Cents, x.DeferredFirstRMD.Cents
				if balance == 0 {
					balance = x.PriorYearEndValue.Cents
				}
			}
		}
		if balance <= 0 && custodian <= 0 {
			continue
		}
		rmd, ok, err := calc.RequiredDistribution(c.Year, person.BirthDate, balance)
		if err != nil || !ok {
			continue
		}
		required := rmd.Required
		if custodian > 0 {
			required = custodian
		}
		required += deferred
		if required <= 0 {
			continue
		}
		taken := iraPayouts(c, p)
		if taken >= required {
			continue
		}
		by := strategies.Day(c.Year, time.December, 31)
		if rmd.FirstYear && deferred == 0 {
			by = strategies.Day(c.Year+1, time.April, 1)
		}
		who := c.subject(p)
		missed := Percent(otherTaxRate(c.Year, "forms.rmd.rate", taxdata.NewRate(25, 100)).Float())
		fixed := Percent(otherTaxRate(c.Year, "forms.rmd.correctedRate", taxdata.NewRate(10, 100)).Float())
		var title, why string
		switch {
		case c.Today().After(by):
			title = fmt.Sprintf("%s required withdrawal of %s for %d wasn't taken in full by %s.", Cap(c.Possessive(p)), MoneyOf(required), c.Year, Date(by))
			why = fmt.Sprintf("The %s shortfall costs %s (Form 5329), or %s when it is taken out within the correction window.", MoneyOf(required-taken), missed, fixed)
		case taken > 0:
			title = fmt.Sprintf("%s must take at least %s more from the IRA by %s.", who, MoneyOf(required-taken), Date(by))
			why = fmt.Sprintf("The required withdrawal for %d is %s; %s is out so far. A missed amount costs %s of the shortfall.", c.Year, MoneyOf(required), MoneyOf(taken), missed)
		default:
			title = fmt.Sprintf("%s must take at least %s from the IRA by %s.", who, MoneyOf(required), Date(by))
			why = fmt.Sprintf("A missed amount costs %s of the shortfall.", missed)
		}
		if c.Name(p) == "you" {
			title = strings.Replace(title, "from the IRA", "from your IRA", 1)
		}
		c.Add(engine.Finding{
			ID: ID("R06", p), Code: "R06", Kind: Check, Title: title, Why: why,
			Buttons: []engine.FindingButton{Open("Explain", HelpTarget(HelpRequiredWithdrawals))},
		})
	}
}

// iraPayouts is a filer's payouts from traditional IRAs this year that count
// toward the required withdrawal, in cents: box 1 of the IRA Forms 1099-R,
// less what was rolled over; Roth IRA payouts (codes J, Q, T) and direct
// rollovers (G, H) don't count.
func iraPayouts(c *Context, p string) int64 {
	var cents int64
	for _, f := range c.Work.Facts.IRAs {
		if f.Person != p {
			continue
		}
		for _, d := range f.Distributions {
			codes := strings.ToUpper(d.Codes)
			if strings.ContainsAny(codes, "JQTGH") {
				continue
			}
			cents += max(d.Gross.Cents-d.RolledOver.Cents, 0)
		}
	}
	return cents
}

// ---------------------------------------------------------------------------
// R07 (note): a Form 1099-R with federal tax withheld goes with the return
// (the filing package's attach rules: "Attach Form 1099-R if federal income
// tax was withheld", box 4). Only for a return to file. A 1099-R inside a
// brokerage statement has the same words: "Attach the 1099-R from Meridian
// Brokerage to your return: federal tax was withheld from it."

func r07Attach(c *Context) {
	if !c.isReturn() || c.Plan() {
		return
	}
	if a, err := filing.AttachRules(c.Year); err == nil {
		for _, r := range a.Rules {
			if r.Kind == filing.Paper1099R && !r.OnlyWithheld {
				return // every 1099-R goes with the return: nothing to point out
			}
		}
	}
	for _, d := range c.Docs() {
		if !d.Counts() {
			continue
		}
		var withheld model.Cents
		switch x := d.Body.(type) {
		case *model.Form1099R:
			withheld = x.FederalWithheld
		case *model.CompositeStatement:
			if x.R != nil {
				withheld = x.R.FederalWithheld
			}
		default:
			continue
		}
		if withheld <= 0 {
			continue
		}
		c.Add(engine.Finding{
			ID: ID("R07", docID(d.ID)...), Code: "R07", Kind: Note,
			Title: fmt.Sprintf("Attach the 1099-R%s to your return: federal tax was withheld from it.", fromWhom(d.Issuer)),
		})
	}
}

// Package strategies is the Plan step of SerieX Tax (final-ux 3.7, 6, 8.1 and
// 8.5): the strategy catalog, the plans made of strategies in stack order,
// and everything a plan's cards show, figured with the same calculator as the
// return.
//
// # What it does
//
//   - Apply is the engine's plan hook (engine.RegisterPlan, from init in
//     stack.go): it applies every enabled move of a plan to your return in
//     stack order. Every amount a move changes carries the source key
//     "plan:<strategy id>", so the return's explanations name the strategy.
//     "What if" facts (S19) are applied by the engine through the workpaper
//     before the moves.
//   - Evaluate figures one plan's cards and result column: each card's tax,
//     refund, take-home pay, withholding and cash ("money moves"), measured on
//     top of the cards above it, so the cards add up to the plan; "on its
//     own" on your return; slider stops found by calculator runs (bracket
//     edges, the 0% gains limit, where itemizing starts to win, the 3.8% tax
//     line, edges a strategy asks for) and the stretches between them; the
//     waterfall, whose steps add up exactly to the plan's change in tax; the
//     sentence that says why the refund moves less than the tax.
//   - Paycheck moves (S01, S04 through payroll, later S16 and S18) go through
//     internal/withholding: the payroll method gives what the changed
//     paychecks withhold and take home, and what they can carry above the
//     take-home floor of Planning details. Strategies never guess with a
//     tax rate.
//   - Catalog lists the strategies by group (decision 6 of the build brief),
//     "Suggested for you" with "up to $X" from a calculator run of each offer
//     on your return, and "Doesn't fit you" with the reason in numbers. After
//     the year ends only the choices still open on the return stay in the
//     groups; in-year moves read "Too late for 2026, try it for 2027".
//   - DidIt ("Did it? Add to my return") writes a filing-time move into
//     Details as a dated entry noted "From plan Max savings, added Feb 20,
//     2027"; FollowUp compares a plan with the real papers (final-ux 8.5).
//   - Plans follow the latest papers: a card asking for more than the room
//     left is lowered to it and says so (Card.Adjusted).
//
// # Framework files (track B7a)
//
// registry.go (Def, Offer, Register, the groups), stack.go (Item, Stack,
// params helpers, the paycheck changes, the engine hook), env.go (Env: the
// year, the people, W-2s with their pay stub projections, balances, due
// dates), amounts.go (the year's limits with their sources), evaluate.go
// (Evaluate: money moves, comparisons, the result column, the waterfall),
// stops.go (slider stops and stretches), catalog.go, didit.go, followup.go,
// words.go (money and date words). Strategy files: s01_workplace.go,
// s02_roth.go, s03_ira.go, s04_hsa.go, s05_selfemployed.go,
// s06_conversion.go, s19_whatif.go; track B7c: s14_filing.go,
// s15_deduction.go, s16_withholding.go (with the helpers both paying
// strategies use), s17_estimated.go, s18_dependentcare.go.
//
// # Investing, giving and timing (track B7b)
//
// Strategy files s07_lossharvest.go, s08_zerogains.go, s09_bunching.go,
// s10_stockgift.go, s11_iragift.go, s12_billsearly.go and
// s13_incomeshift.go, with shared helpers in s07_holdings.go (the
// investments of Planning details) and s09_giving.go (gifts to charity).
// s09_twoyears.go adds two years to the framework, by addition: a timing
// card (S09, S12, S13) sets Item.NextYear, and Evaluate then fills
// Card.TwoYears with next year's tax without and with the move, measured on
// NextYearOf (the household's next year when it has one, else a copy of
// this year's return labeled "2027 assumes: ..."); the catalog suggests a
// timing move only when it saves over both years. The Two years view and
// the optimizer's two-year goal (track B8) can use the same pieces:
// NextYearOf for next year's start, and Item.NextYear of each enabled timing
// move after Def.Apply (NewEnv, NewStack, Lookup(type).Apply in stack
// order), or Card.TwoYears of the cards Evaluate returns.
//
// # How tracks B7b and B7c add a strategy
//
// One file per strategy, named after it (s07_lossharvest.go, s14_filing.go
// and so on), so two tracks never write the same file. The file registers
// its Def from init and never edits the framework:
//
//	func init() {
//		Register(Def{
//			Type:      "s07",          // the final-ux id in lowercase; its group comes from Groups (decision 6)
//			Title:     "Sell investments that lost value",
//			Search:    []string{"loss", "harvest", "sell"},
//			Optimizer: true,           // false for S02, S06 and S19
//			Notice:    "Tax effect only. This isn't advice about which investments to buy or sell.",
//			Offers:    s07Offers,      // func(e *Env) []Offer: the catalog entries, with default params and fit
//			Apply:     s07Apply,       // func(st *Stack, it *Item) error: one card of a plan, in stack order
//		})
//	}
//
// Params: a struct of the strategy's own, documented in its file, read with
// DecodeParams(it, &p) (unknown keys and wrong types are refused with their
// path "scenario.strategies.<n>.params.<key>"). Amounts are whole dollars as
// *int64 (nil means "start at the most useful amount"), checked with
// AmountParam; a person is checked with PersonParam; any other bad value is
// refused with InvalidParam(it, key, "plain words"). Encode(p) gives the
// params JSON.
//
// Apply must:
//   - fill it.Card (Title, Description, Person, Fit with the reason in
//     numbers, Controls with their values, min and max, Room, How, Start when
//     params left the amount out, Deadline from e.Deadline, Details with the
//     five parts and dated rules from Limit.Rule, FilingTime, Notice) and
//     it.Short (the waterfall label) and it.Words (the move in words);
//   - set it.Main (the params key of the slider), it.Amount (the amount
//     applied), it.Max and it.WithAmount when the card has a slider; add the
//     stops it knows to it.Stops, and stops only the calculator can place to
//     it.Edges (the framework finds the calculator-found ones: bracket edges,
//     the 0% gains limit, itemizing, the 3.8% tax and where it reaches all
//     the investment income, the alternative minimum tax, the 0.9% Medicare
//     tax). Every found stop and edge is placed to the dollar: a found stop's
//     Amount is the first dollar of the new kind ("23,179: into the 24%
//     bracket"), so a quick pick up to it is Amount - 1; an edge's stop is the
//     last dollar where its test holds. it.QuickFromStops turns found stops
//     into quick picks;
//   - work out its room against what the cards above used (st.Used(key) and
//     st.Use(key, dollars) with a key such as "loss:taxpayer"), lower an asked
//     amount to the room with Clamp (that is "plans follow the latest
//     papers"), and apply nothing when it doesn't fit or its deadline passed
//     (Fit "doesntFit" or "tooLate"; TooLateWords(e, "the last 2026 paycheck
//     has passed") writes final-ux's "Too late for 2026, try it for 2027."
//     with the reason after it);
//   - never refuse a saved plan because the papers changed: a document the
//     params name may be deleted or replaced (the real W-2 takes the
//     estimate's place), a pay stub may be gone, the last paycheck may have
//     passed. Follow the latest papers and say so on the card (Card.Adjusted,
//     Fit); refuse with InvalidParam only params that are wrong in
//     themselves (a negative amount, an unknown choice, a person who isn't a
//     filer);
//   - for a change to paychecks, take the deadline from e.PayDeadline(w,
//     whose): before the next paycheck after today, too late only after the
//     last one. W2Doc.Paychecks is the pay stub seen from today
//     (withholding.Projection.AsOf), so its PaychecksLeft, PayDatesLeft and
//     Paychecks are the paychecks still ahead and st.Payroll changes only
//     those; W2Doc.Stub is the same pay stub as of its own date. PayDatesLeft
//     is empty when the person typed the paychecks on the pay stub (never
//     index it without checking); e.TypedPaychecks words that count;
//   - change st.In, the calculator input, with every changed amount carrying
//     it.Src() (AddCents does both), and find a W-2 in it with st.W2Index;
//   - record paycheck changes with st.Payroll (never a guess at a rate), cash
//     with CashNeed(dollars, date) in it.Cash, a filing-time write in it.DidIt
//     (a *DidItWrite) and a follow-up in it.Follow;
//   - not run the calculator, and not depend on e.Plan or e.Base: the engine's
//     hook applies the same Apply without them, and Evaluate checks that both
//     give the same input.
//
// Follow-ups (final-ux 8.5): it.Follow is called by FollowUp with today's
// Env, which holds the real papers. Capture the planned amount (the asked
// amount, or the card's start when params left it out) in the closure. For a
// move that is too late today, FollowUp calls the Follow of the same card
// applied on e.Planned() instead: the plan as it stood before the year began
// (Today Dec 31 of the year before, AsPlanned true), so a card left at its
// start still says what it planned. With e.AsPlanned, measure the room
// against the papers the plan was made from when the move itself shows in
// the papers now (S01 counts a real W-2's box 12 as its pay stub projected
// it; S06 leaves out the conversions the 1099-Rs show). A Follow may run the
// calculator (e.Run.Alt): it runs outside the engine's hook.
//
// A card whose words need more calculator runs than Evaluate makes gets them
// through a hook its track added to the framework by addition, documented
// here by that track: Item.Finish (track B7c, below) and Item.NextYear for
// next year's tax (track B7b, above). Apply itself never runs the calculator.
//
// A card whose words need calculator results sets it.Finish (track B7c):
// Evaluate calls it once the card has its money moves, headline and stops,
// with a *Finished that holds the results before and after the move, the
// move on its own, and Apply and Compute for other versions of the move
// (S14 compares filing ways, S15 prices "itemize anyway", S16 finds where
// the penalty ends, S17 compares a payment with withholding, S18 weighs the
// account against the credit). It changes only the card. A filing-time
// choice with no amount (the filing status, the deduction) sets
// DidItWrite.Choice: "Did it?" ("Use on the return") then asks for no
// amount or date. A paying move (Def.Paying: S16, S17) saves no tax; the
// catalog suggests it by the penalty for paying too little it avoids
// (Penalty), "Up to $234 less penalty for paying too little during the
// year."
//
// Env gives the facts: e.Run (the run the moves start from: Input, Calc,
// Work.Facts, Data.Sections and Documents), e.Persons, e.Name and
// e.Possessive ("Harold", "Harold's", or "you" and "your" on a return with
// one filer), e.Age, e.W2s (each pay stub seen from today, see above),
// e.PayDeadline, e.TypedPaychecks, e.Balance, e.PriorSocialSecurityWages,
// e.Floor, e.FileDate, e.ExtendedDate, e.YearEnded, e.Planned and
// e.AsPlanned (the plan follow-up), e.Amounts (limits with sources and
// status; 2027 estimates say "est."; sources name the document, link to it
// and spell out short forms), and Line / LineOf / Net / TotalTax to read a
// calculator result.
//
// Other tracks read cards the same way the Plan step does: the findings
// (R01, R03 "Try it in a plan") and the optimizer evaluate a plan of one card
// built from an offer's Params (Lookup(type).Offers(env), with NewEnv on the
// run of your return) and read its money moves, controls and stops; the
// optimizer sets a card's amount with Item.WithAmount or by writing the
// params key named by the card's main control.
//
// Tests: put them in the strategy's own _test.go file and reuse the helpers
// of helpers_test.go: newFixture (the Ferrante household of final-ux saved
// through the real store, with a pay stub, an HSA, IRA balances and planning
// details; options add a business or change a section), fx.evaluate(t, plan)
// (a real Evaluate with real calculator runs), fx.catalog(t), plan(...) and
// strategy(id, type, params) to build plan bodies, card(t, res, id) and
// mustFail(t, err, field). TestEveryStrategy in framework_test.go runs every
// registered strategy's offers through Evaluate, so a new file is checked
// for crashes, a waterfall that adds up, and the engine's run of the same
// plan as soon as it is registered.
package strategies

// Package planning is the planning part of the Plan step of SerieX Tax
// (final-ux 7 and 8.2 to 8.4), figured with the same calculator as the
// return, on top of the engine (engine.Prepare, Run.Alt, ComputeMany) and
// the strategies of package strategies:
//
//   - Find the best plan (optimize.go, search.go, answers.go, jobs.go): the
//     household's goal ("least tax this year", "over this year and next",
//     "without changing paychecks") and limits in its own words (cash set
//     aside by the deadlines, take-home pay kept per paycheck, gifts planned
//     anyway, selling at a loss or a gain, groups left alone); candidates
//     from every registered strategy the optimizer may pick
//     (strategies.Def.Optimizer), at $0, every slider stop the Plan step
//     finds and every $500 between, plus the amounts that use exactly the
//     cash left or keep exactly the take-home floor; a greedy pass, pairwise
//     swaps and exchanges, and local improvement; three answers (Simple, at
//     most 2 steps; Most for the year; Most over the year and next), merged
//     when they are the same plan; "Left out, and why" for every strategy
//     no answer uses. The search runs as a background job (Jobs: one per
//     household and year, progress, Stop, a 5-second budget) and gives the
//     same answer for the same inputs: candidates and amounts are tried in a
//     fixed order, ties are broken by it, and a batch of calculator runs is
//     never cut short.
//   - Compare (compare.go): your return and up to four saved plans; the
//     household rows (at filing, the year's tax with "best" said in words,
//     take-home pay, cash needed, the penalty for paying too little), then
//     the Form 1040 lines that differ.
//   - Two years (twoyears.go, nextyear.go): a plan over this year and next,
//     with and without its moves that shift amounts between years (S09,
//     S12, S13), each year's deduction choice figured on its own; next year
//     is the household's own next year when it has one, otherwise this
//     year's return moved one year on ("2027 assumes: ...").
//   - Where your income sits and the thresholds near you (incomesits.go):
//     the brackets, where dividends and gains sit on top, and the limits the
//     income comes within reach of, by name and in dollars.
//   - What the next $1,000 costs (nextthousand.go): the tax on the next
//     $1,000 of wages, IRA money or long-term gains (or the tax the next
//     $1,000 of deductions saves) at 40 points, from calculator runs.
//
// # Strategies the planning views pick up
//
// The optimizer works over strategies.Types(): a strategy a later track
// registers (Def with Offers and Apply) is a candidate as soon as its Def
// says Optimizer, with no change here. What it reads of a strategy:
//
//   - Def.Offers(env): one candidate per offer that fits ("doesntFit" and
//     "tooLate" offers are left out with their Why); the offer's Params are
//     the card's starting point;
//   - Def.Apply on a stack: Item.Card (title, fit, controls; a "choice"
//     control's other options become other choices of the same card when
//     they change what the move needs: cash or paychecks), Item.Main,
//     Item.Max and Item.WithAmount (the amounts tried), Item.Amount (an
//     amount lowered to the room left is refused rather than counted
//     twice), Item.Cash (the cash limit), Item.Payroll (the take-home floor:
//     PayrollEffect.After; a W-2 without a pay stub can't be checked against
//     it, so its payroll moves are left out until a pay stub is added),
//     Item.Short (the words of a step);
//   - Item.NextYear, which timing moves (S09, S12, S13) set: what the move
//     does to next year's return (stack.go of package strategies). Two
//     years and the two-year answer apply it; without it a timing move's
//     effect on next year can't be seen, and Two years says so.
//
// Def.Paying strategies (S16, S17) are tried last, only while a plan still
// has a penalty for paying too little. The optimizer never picks S02, S06 or
// S19 (their Def says so), never changes the filing status (it shows the
// comparison of finding T03 instead) and never gives more than the gifts
// planned anyway (giving group).
//
// # Tests
//
// helpers_test.go saves the Ferrante household of final-ux through the real
// store with the model's validator (the sample household's amounts) and runs
// a real engine on the design's planning day; every test figures real
// returns with the calculator.
package planning

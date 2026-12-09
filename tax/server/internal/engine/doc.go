// Package engine turns a household's saved year into everything the screens
// show: one YearResult per (year, plan), figured on the server, cached by
// input, in well under 50 ms (final-ux 4.1 rule 6).
//
// The pipeline of one run:
//
//	store (people, the year's sections, documents and plans, last year)
//	  └─ load.go: workpaper.YearData
//	       └─ workpaper.Build: calc.Input with a source key on every amount,
//	          the sources, the document boxes, the status and the issues
//	            └─ calc.Compute (cached by input): every form line
//	                 └─ assemble.go and the files next to it: the YearResult
//	                      (forms and lines with their traces, worksheets, box
//	                      destinations, plain summary, result box, deduction
//	                      meter, "Your numbers", workpaper with tie-out)
//	                        └─ the findings hook (findings track)
//
// A plan is your return plus its moves: the plan's "what if" facts go through
// workpaper.Build, then the plan hook (strategies track) changes the
// calculator input in stack order, and the same pipeline runs again with your
// return as its base, so changed lines carry the value they had on your
// return.
//
// Caching: a run is cached by household, year, the household's change counter
// (every save raises it), today's date and the plan body; calculator results
// are cached by a hash of their input, so extra runs (savings per card, slider
// stops, amounts at stake, the next-$1,000 chart) that repeat an input cost
// nothing. ComputeMany runs many inputs in parallel on a fixed number of
// workers.
//
// Other tracks plug in without editing this package: the findings track
// registers a FindingsFunc and the strategies track a PlanFunc from their
// init functions (see hooks.go), and use Prepare, Compute and ComputeMany for
// their own extra runs.
package engine

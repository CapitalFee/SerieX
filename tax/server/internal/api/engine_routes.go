package api

import (
	"net/http"
	"strconv"

	"seriextax/internal/apperr"
	"seriextax/internal/engine"
	"seriextax/internal/httpx"
	"seriextax/internal/store"
)

// The round-2 routes: the year results and everything built on them (see
// CONTRACT-2.md section 6 for the shapes). Paths after /api/h/{hid}/y/{year}
// unless they start with /api.
//
//	B5b engine (engine_result.go)
//	GET    /result[?plan={sid}]                YearResult: your return, or a saved plan's what-if
//	POST   /result                             PlanRequest -> YearResult of a plan (an edited body or a saved plan)
//	GET    /result/box[?plan={sid}]            YearBox: result box, status, totals, counts
//	GET    /api/h/{hid}/boxes                  [YearBox]: one per tax year of the household (Home)
//	POST   /paystub-estimate                   PayStubRequest -> PayStubEstimate (D3)
//	GET    /rough-numbers                      RoughNumbers: the rough numbers in use, or last year's (?from=lastYear) (D2)
//	POST   /rough-numbers                      RoughNumbers -> RoughResult: estimate documents and details written (D2)
//	POST   /next-year                          NextYearRequest -> 201 NextYearResult (D10, final-ux 10)
//	GET    /api/tax-tables/{year}              TaxTables (S5)
//	GET    /api/form-lines/{year}/{form}       FormLines: every printed line of a form ("Show all lines")
//
//	B5b engine (engine_home.go)
//	GET    /api/h/{hid}/home                   Home (S3): year cards, next for this household, coming up, needs you
//	PUT    /steps/{sid}                        StepRequest -> Home (a to-do step marked done)
//	DELETE /steps/{sid}                        Home (the step is not done)
//	GET    /api/h/{hid}/sample                 SampleState: whether this is the sample household (its banner)
//
//	B5b engine, preparer mode (engine_preparer.go)
//	PUT    /overrides/{ref}                    OverrideRequest -> YearResult ("Type over this amount")
//	DELETE /overrides/{ref}                    YearResult
//	PUT    /notes/{ref}                        NoteRequest -> LineNote
//	DELETE /notes/{ref}                        204
//	POST   /sign-off                           SignOffRequest -> SignOff
//	DELETE /sign-off                           204 (unlock for changes)
//
//	B6 findings (engine_findings.go)
//	PUT    /findings/{fid}/decision            {status, note} -> Decision ("Checked" or "Not for us")
//	DELETE /findings/{fid}/decision            204 (undo the decision)
//
//	B7 strategies (engine_plans.go)
//	GET    /strategies                         StrategyCatalog
//	POST   /plans/evaluate                     PlanRequest -> PlanResult
//	POST   /plans/{sid}/did-it                 DidItRequest -> DidItResult
//	GET    /plans/{sid}/follow-up              FollowUp
//
//	B8 planning (engine_planning.go)
//	POST   /optimize                           OptimizeRequest -> 202 OptimizeJob
//	GET    /optimize/{jid}                     OptimizeJob
//	POST   /optimize/{jid}/stop                OptimizeJob
//	POST   /compare                            CompareRequest -> CompareResult
//	POST   /two-years                          PlanRequest -> TwoYearsResult
//	POST   /income-sits                        PlanRequest (empty: your return) -> IncomeSits
//	POST   /next-1000?kind=                    PlanRequest (empty: your return) -> NextThousand
//
//	B9 printing (engine_print.go)
//	GET    /print/package?what=&plan=          PrintPackage
//	POST   /print/save                         SaveRequest -> application/pdf (a download)
//	POST   /print/preview                      SaveRequest -> application/pdf (draft, no identity numbers)
//	GET    /print/copies                       [SavedCopy]
//	POST   /print/filed                        FiledRequest -> Year
//	POST   /print/reopen                       ReopenRequest -> Year
//	POST   /print/report                       ReportRequest -> application/pdf
//	GET    /api/h/{hid}/identity               RememberedIdentity (last four digits only)
//	DELETE /api/h/{hid}/identity               204 (forget the remembered numbers)
//	POST   /print/preview/map                  SaveRequest -> PreviewMap (engine_print_map.go)
//
//	B9b planning report (engine_todo.go)
//	POST   /print/todo                         application/pdf: Home's to-do list
//
//	B11 bring-in (engine_bringin.go)
//	GET    /bring-in                           BringInSources (D11)
//	POST   /bring-in                           BringInRequest -> 201 BringInResult
//	POST   /bring-in/refresh                   RefreshRequest -> BringInResult
//
//	B10 sample household (engine_sample.go)
//	POST   /api/households/sample              201 HouseholdSummary (the Ferrante household)
//	POST   /api/households/{hid}/sample/reset  HouseholdSummary ("Start the sample over")
//
// A part a later track has not built answers 501 {"code": "not_built"}.

// engineRoutes holds what the round-2 handlers need. Each track writes its
// handlers as methods in its own file; a track that needs more state keeps it
// in its own file (a package variable made from r.mgr on first use).
type engineRoutes struct {
	e   *engine.Engine
	mgr *store.Manager
}

// RegisterEngine adds the round-2 routes. Call it in main.go right after
// api.Register:
//
//	eng := engine.New(mgr, engine.Options{})
//	api.RegisterEngine(rt, mgr, eng)
func RegisterEngine(rt *httpx.Router, mgr *store.Manager, e *engine.Engine) {
	r := &engineRoutes{e: e, mgr: mgr}

	// B5b engine
	rt.Y("GET", "/result", r.result)
	rt.Y("POST", "/result", r.resultOfPlan)
	rt.Y("GET", "/result/box", r.resultBox)
	rt.H("GET", "/boxes", r.yearBoxes)
	rt.Y("POST", "/paystub-estimate", r.payStubEstimate)
	rt.Y("GET", "/rough-numbers", r.roughNumbers)
	rt.Y("POST", "/rough-numbers", r.saveRoughNumbers)
	rt.Y("POST", "/next-year", r.nextYear)
	rt.Handle("GET", "/api/tax-tables/{year}", r.taxTables)
	rt.Handle("GET", "/api/form-lines/{year}/{form}", r.formLines)
	rt.H("GET", "/home", r.home)
	rt.Y("PUT", "/steps/{sid}", r.markStep)
	rt.Y("DELETE", "/steps/{sid}", r.unmarkStep)
	rt.H("GET", "/sample", r.sampleState)
	rt.Y("PUT", "/overrides/{ref}", r.typeOver)
	rt.Y("DELETE", "/overrides/{ref}", r.undoTypeOver)
	rt.Y("PUT", "/notes/{ref}", r.saveNote)
	rt.Y("DELETE", "/notes/{ref}", r.deleteNote)
	rt.Y("POST", "/sign-off", r.signOff)
	rt.Y("DELETE", "/sign-off", r.undoSignOff)

	// B6 findings
	rt.Y("PUT", "/findings/{fid}/decision", r.findingDecision)
	rt.Y("DELETE", "/findings/{fid}/decision", r.undoFindingDecision)

	// B7 strategies
	rt.Y("GET", "/strategies", r.strategies)
	rt.Y("GET", "/recommendations", r.recommendations)
	rt.Y("PUT", "/recommendations/answers/{question}", r.planningAnswer)
	rt.Y("POST", "/plans/evaluate", r.evaluatePlan)
	rt.Y("POST", "/plans/{sid}/did-it", r.didIt)
	rt.Y("GET", "/plans/{sid}/follow-up", r.followUp)

	// B8 planning
	rt.Y("POST", "/optimize", r.optimize)
	rt.Y("GET", "/optimize/{jid}", r.optimizeJob)
	rt.Y("POST", "/optimize/{jid}/stop", r.stopOptimize)
	rt.Y("POST", "/compare", r.compare)
	rt.Y("POST", "/two-years", r.twoYears)
	rt.Y("POST", "/income-sits", r.incomeSits)
	rt.Y("POST", "/next-1000", r.nextThousand)

	// B9 printing
	rt.Y("GET", "/print/package", r.printPackage)
	rt.Y("POST", "/print/save", r.printSave)
	rt.Y("POST", "/print/preview", r.printPreview)
	rt.Y("GET", "/print/copies", r.printCopies)
	rt.Y("POST", "/print/filed", r.markFiled)
	rt.Y("POST", "/print/reopen", r.reopenYear)
	rt.Y("POST", "/print/report", r.planningReport)
	rt.H("GET", "/identity", r.rememberedIdentity)
	rt.H("DELETE", "/identity", r.forgetIdentity)
	rt.Y("POST", "/print/preview/map", r.printPreviewMap)

	// B9b planning report
	rt.Y("POST", "/print/todo", r.printToDo)

	// B11 bring-in
	rt.Y("GET", "/bring-in", r.bringInSources)
	rt.Y("POST", "/bring-in", r.bringIn)
	rt.Y("POST", "/bring-in/refresh", r.refreshBringIn)

	// B10 sample household
	rt.Handle("POST", "/api/households/sample", r.sampleHousehold)
	rt.Handle("POST", "/api/households/{hid}/sample/reset", r.resetSample)
}

// notBuilt answers 501 for a part a later track has not built yet.
func notBuilt(what string) error {
	return engineError(&engine.ErrNotBuilt{What: what})
}

// engineError turns engine errors into answers: a part not built yet is
// 501 {"code": "not_built"}; everything else passes through.
func engineError(err error) error {
	if err == nil {
		return nil
	}
	if engine.IsNotBuilt(err) {
		return apperr.New(http.StatusNotImplemented, "not_built", "%s", err.Error())
	}
	return err
}

// planParam reads ?plan={sid}: nil for your return.
func planParam(c *httpx.Ctx) (*engine.PlanRequest, error) {
	s := c.Q("plan")
	if s == "" {
		return nil, nil
	}
	id, err := strconv.ParseInt(s, 10, 64)
	if err != nil || id <= 0 {
		return nil, apperr.Validation("plan", "%q is not a valid plan number.", s)
	}
	return &engine.PlanRequest{Scenario: id}, nil
}

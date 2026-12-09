// React-query hooks and functions for every round-2 route (CONTRACT-2.md section 6): year results,
// plans, planning, findings decisions, print and file, and the year actions.
//
// Query keys (household-partitioned like hooks.ts; invalidate with invalidateAll() after any save):
//   ['result', year, plan]   ['result-box', year, plan]   ['boxes']   ['tax-tables', year]   ['form-lines', year, form]
//   ['rough-numbers', year, from]   ['strategies', year]   ['plan', year, request]
//   ['follow-up', year, sid]   ['optimize', year, jid]   ['compare', year, plans, allLines]
//   ['two-years', year, request]   ['income-sits', year, request]   ['next-1000', year, kind, request]
//   ['print-package', year, what, plan]   ['print-copies', year]   ['identity']
//   ['home']   ['sample']   ['preview-map', year, request]   ['bring-in', year]
//
// Rules the screens rely on:
//   - Old numbers stay on screen while new ones load (placeholderData: keepSameHousehold): never a
//     blank or a spinner over a result (final-ux 3.7, 3.10).
//   - The newest answer wins: a query whose key changed is cancelled (its fetch gets the abort
//     signal), so an older, slower answer can never replace a newer one. Sliders also throttle what
//     they send with useThrottled (about ten requests a second, final-ux 4.1 rule 6).
//   - A part a later track has not built answers 501 with code 'not_built' (isNotBuilt): screens
//     show "This part is being built" instead of an error.
//
// Writes are plain functions (as in hooks.ts): call them, then `await invalidateAll()`.
import { useQuery } from '@tanstack/react-query';
import { useEffect, useRef, useState } from 'react';
import { ApiError, api, getHouseholdId, qs, downloadFileName } from './client';
import { invalidateAll } from './hooks';
import type {
  BringInRequest,
  BringInResult,
  BringInSources,
  CompareRequest,
  CompareResult,
  DidItRequest,
  DidItResult,
  FiledRequest,
  FollowUp,
  FormLines,
  Home,
  IncomeSits,
  LineNote,
  NextThousand,
  NextYearRequest,
  NextYearResult,
  NoteRequest,
  OptimizeJob,
  OptimizeRequest,
  OverrideRequest,
  PayStubEstimate,
  PayStubRequest,
  PlanRequest,
  PlanResult,
  PreviewMap,
  PrintPackage,
  RefreshRequest,
  RememberedIdentity,
  ReopenRequest,
  ReportRequest,
  RoughNumbers,
  RoughResult,
  SampleState,
  SaveRequest,
  SavedCopy,
  SignOff,
  SignOffRequest,
  StepRequest,
  StrategyCatalog,
  TaxTables,
  TwoYearsResult,
  YearBox,
  YearResult,
} from './engine';
import { NOT_BUILT } from './engine';
import type { HouseholdSummary, Year } from './types';

const hasHousehold = () => !!getHouseholdId();
const enc = encodeURIComponent;
/** Saved plan id for "?plan=": null or 0 means your return. */
type PlanId = number | null | undefined;

/**
 * keepPreviousData, but never across households: the query hash starts with the open household id
 * (hooks.ts), so after a household switch a screen waits for the new household's numbers instead of
 * showing the last household's for a moment.
 */
export function keepSameHousehold<T>(previous: T | undefined, previousQuery?: { queryHash: string }): T | undefined {
  const hid = getHouseholdId() ?? '';
  return previousQuery && previousQuery.queryHash.startsWith(hid + '|') ? previous : undefined;
}

/** True when the server says this part is not built yet (HTTP 501, code 'not_built'). */
export function isNotBuilt(e: unknown): boolean {
  return e instanceof ApiError && e.code === NOT_BUILT;
}

/** A value that follows `value` at most once every `ms` milliseconds (the last change always lands). */
export function useThrottled<T>(value: T, ms = 100): T {
  const [out, setOut] = useState(value);
  const last = useRef(0);
  const timer = useRef<ReturnType<typeof setTimeout> | null>(null);
  useEffect(() => {
    const wait = last.current + ms - Date.now();
    if (timer.current) clearTimeout(timer.current);
    if (wait <= 0) {
      last.current = Date.now();
      setOut(value);
      return;
    }
    timer.current = setTimeout(() => {
      last.current = Date.now();
      setOut(value);
    }, wait);
    return () => {
      if (timer.current) clearTimeout(timer.current);
    };
  }, [value, ms]);
  return out;
}

// ---------------------------------------------------------------------------
// Year results (B5b engine)

/** GET /api/h/{hid}/y/{year}/result[?plan=]: your return, or a saved plan's what-if. */
export function useYearResult(year: number | null | undefined, plan?: PlanId) {
  return useQuery({
    queryKey: ['result', year ?? 0, plan ?? 0],
    queryFn: ({ signal }) => api.get<YearResult>(`/y/${year}/result` + qs({ plan: plan || undefined }), { signal }),
    enabled: hasHousehold() && !!year,
    placeholderData: keepSameHousehold,
  });
}

/** POST /api/h/{hid}/y/{year}/result: the what-if of an edited plan that is not saved yet. */
export function usePlanYearResult(year: number | null | undefined, request: PlanRequest | null | undefined) {
  return useQuery({
    queryKey: ['result', year ?? 0, 'edited', request ?? null],
    queryFn: ({ signal }) => api.post<YearResult>(`/y/${year}/result`, request, { signal }),
    enabled: hasHousehold() && !!year && !!request,
    placeholderData: keepSameHousehold,
  });
}

/** GET /api/h/{hid}/y/{year}/result/box: the result box, status, totals and finding counts. */
export function useYearBox(year: number | null | undefined, plan?: PlanId) {
  return useQuery({
    queryKey: ['result-box', year ?? 0, plan ?? 0],
    queryFn: ({ signal }) => api.get<YearBox>(`/y/${year}/result/box` + qs({ plan: plan || undefined }), { signal }),
    enabled: hasHousehold() && !!year,
    placeholderData: keepSameHousehold,
  });
}

/** GET /api/h/{hid}/boxes: one YearBox per tax year of the open household (Home's cards). */
export function useYearBoxes() {
  return useQuery({
    queryKey: ['boxes'],
    queryFn: ({ signal }) => api.get<YearBox[]>('/boxes', { signal }),
    enabled: hasHousehold(),
    placeholderData: keepSameHousehold,
  });
}

/** GET /api/tax-tables/{year}: every amount the calculator uses, with its source (S5). */
export function useTaxTables(year: number | null | undefined) {
  return useQuery({
    queryKey: ['tax-tables', year ?? 0],
    queryFn: ({ signal }) => api.global.get<TaxTables>(`/tax-tables/${year}`, { signal, noPrompt: true }),
    enabled: !!year,
    staleTime: Infinity,
  });
}

/** GET /api/form-lines/{year}/{form}: every printed line of a form, for "Show all lines". */
export function useFormLines(year: number | null | undefined, form: string | null | undefined) {
  return useQuery({
    queryKey: ['form-lines', year ?? 0, form ?? ''],
    queryFn: ({ signal }) => api.global.get<FormLines>(`/form-lines/${year}/${enc(form!)}`, { signal, noPrompt: true }),
    enabled: !!year && !!form,
    staleTime: Infinity,
  });
}

/** POST /api/h/{hid}/y/{year}/paystub-estimate: a W-2 projected from a pay stub (D3). Saves nothing. */
export function estimateFromPayStub(year: number, req: PayStubRequest, signal?: AbortSignal): Promise<PayStubEstimate> {
  return api.post<PayStubEstimate>(`/y/${year}/paystub-estimate`, req, { signal });
}

/** GET /api/h/{hid}/y/{year}/rough-numbers[?from=lastYear]: the rough numbers in use, or last year's (D2). */
export function useRoughNumbers(year: number | null | undefined, fromLastYear = false) {
  return useQuery({
    queryKey: ['rough-numbers', year ?? 0, fromLastYear ? 'lastYear' : ''],
    queryFn: ({ signal }) => api.get<RoughNumbers>(`/y/${year}/rough-numbers` + qs({ from: fromLastYear ? 'lastYear' : undefined }), { signal }),
    enabled: hasHousehold() && !!year,
    retry: false,
  });
}

/** POST /api/h/{hid}/y/{year}/rough-numbers: saves them as estimates (replacing earlier rough numbers). */
export async function saveRoughNumbers(year: number, numbers: RoughNumbers): Promise<RoughResult> {
  const res = await api.post<RoughResult>(`/y/${year}/rough-numbers`, numbers);
  await invalidateAll();
  return res;
}

/** POST /api/h/{hid}/y/{year}/next-year: sets up year + 1 from this year (D10). */
export async function startNextYear(year: number, req: NextYearRequest): Promise<NextYearResult> {
  const res = await api.post<NextYearResult>(`/y/${year}/next-year`, req);
  await invalidateAll();
  return res;
}

// ---------------------------------------------------------------------------
// Findings decisions (B6)

/** PUT /api/h/{hid}/y/{year}/findings/{fid}/decision: "Mark as checked" (with a note) or "Not for us". */
export async function decideFinding(year: number, fid: string, status: 'checked' | 'dismissed', note = ''): Promise<void> {
  await api.put(`/y/${year}/findings/${enc(fid)}/decision`, { status, note });
  await invalidateAll();
}

/** DELETE /api/h/{hid}/y/{year}/findings/{fid}/decision: undoes the decision. */
export async function undoFindingDecision(year: number, fid: string): Promise<void> {
  await api.del(`/y/${year}/findings/${enc(fid)}/decision`);
  await invalidateAll();
}

// ---------------------------------------------------------------------------
// Strategies and plans (B7)

/** GET /api/h/{hid}/y/{year}/strategies: the catalog column of the Plan step. */
export function useStrategies(year: number | null | undefined) {
  return useQuery({
    queryKey: ['strategies', year ?? 0],
    queryFn: ({ signal }) => api.get<StrategyCatalog>(`/y/${year}/strategies`, { signal }),
    enabled: hasHousehold() && !!year,
    placeholderData: keepSameHousehold,
  });
}

/**
 * POST /api/h/{hid}/y/{year}/plans/evaluate: the cards and the result column of a plan. Pass a
 * throttled request while a slider moves: old numbers stay visible and the newest answer wins.
 */
export function usePlan(year: number | null | undefined, request: PlanRequest | null | undefined) {
  return useQuery({
    queryKey: ['plan', year ?? 0, request ?? null],
    queryFn: ({ signal }) => api.post<PlanResult>(`/y/${year}/plans/evaluate`, request, { signal }),
    enabled: hasHousehold() && !!year && !!request,
    placeholderData: keepSameHousehold,
  });
}

/** POST /api/h/{hid}/y/{year}/plans/{sid}/did-it: "Did it? Add to my return". */
export async function didIt(year: number, sid: number, req: DidItRequest): Promise<DidItResult> {
  const res = await api.post<DidItResult>(`/y/${year}/plans/${sid}/did-it`, req);
  await invalidateAll();
  return res;
}

/** GET /api/h/{hid}/y/{year}/plans/{sid}/follow-up: the chosen plan against the real papers (8.5). */
export function useFollowUp(year: number | null | undefined, sid: PlanId) {
  return useQuery({
    queryKey: ['follow-up', year ?? 0, sid ?? 0],
    queryFn: ({ signal }) => api.get<FollowUp>(`/y/${year}/plans/${sid}/follow-up`, { signal }),
    enabled: hasHousehold() && !!year && !!sid,
  });
}

// ---------------------------------------------------------------------------
// Planning (B8)

/** POST /api/h/{hid}/y/{year}/optimize: starts "Find the best plan" (answers 202 with the job). */
export function startOptimize(year: number, req: OptimizeRequest): Promise<OptimizeJob> {
  return api.post<OptimizeJob>(`/y/${year}/optimize`, req);
}

/** POST /api/h/{hid}/y/{year}/optimize/{jid}/stop: keeps the best plan found so far. */
export function stopOptimize(year: number, jid: string): Promise<OptimizeJob> {
  return api.post<OptimizeJob>(`/y/${year}/optimize/${enc(jid)}/stop`, {});
}

/** GET /api/h/{hid}/y/{year}/optimize/{jid}: progress, polled while the job runs. */
export function useOptimizeJob(year: number | null | undefined, jid: string | null | undefined) {
  return useQuery({
    queryKey: ['optimize', year ?? 0, jid ?? ''],
    queryFn: ({ signal }) => api.get<OptimizeJob>(`/y/${year}/optimize/${enc(jid!)}`, { signal }),
    enabled: hasHousehold() && !!year && !!jid,
    refetchInterval: (q) => (q.state.data?.state === 'running' ? 250 : false),
    placeholderData: keepSameHousehold,
  });
}

/** POST /api/h/{hid}/y/{year}/compare: your return and up to four plans (8.2). */
export function useCompare(year: number | null | undefined, req: CompareRequest | null | undefined) {
  return useQuery({
    queryKey: ['compare', year ?? 0, req?.plans ?? [], req?.allLines ?? false],
    queryFn: ({ signal }) => api.post<CompareResult>(`/y/${year}/compare`, req, { signal }),
    enabled: hasHousehold() && !!year && !!req,
    placeholderData: keepSameHousehold,
  });
}

/** POST /api/h/{hid}/y/{year}/two-years: a plan over this year and next (8.3). */
export function useTwoYears(year: number | null | undefined, request: PlanRequest | null | undefined) {
  return useQuery({
    queryKey: ['two-years', year ?? 0, request ?? null],
    queryFn: ({ signal }) => api.post<TwoYearsResult>(`/y/${year}/two-years`, request, { signal }),
    enabled: hasHousehold() && !!year && !!request,
    placeholderData: keepSameHousehold,
  });
}

/** POST /api/h/{hid}/y/{year}/income-sits: where your income sits and the thresholds near you (8.4). */
export function useIncomeSits(year: number | null | undefined, request: PlanRequest = {}) {
  return useQuery({
    queryKey: ['income-sits', year ?? 0, request],
    queryFn: ({ signal }) => api.post<IncomeSits>(`/y/${year}/income-sits`, request, { signal }),
    enabled: hasHousehold() && !!year,
    placeholderData: keepSameHousehold,
  });
}

/** POST /api/h/{hid}/y/{year}/next-1000?kind=: what the next $1,000 costs (8.4). */
export function useNextThousand(year: number | null | undefined, kind: NextThousand['kind'], request: PlanRequest = {}) {
  return useQuery({
    queryKey: ['next-1000', year ?? 0, kind, request],
    queryFn: ({ signal }) => api.post<NextThousand>(`/y/${year}/next-1000` + qs({ kind }), request, { signal }),
    enabled: hasHousehold() && !!year && !!kind,
    placeholderData: keepSameHousehold,
  });
}

// ---------------------------------------------------------------------------
// Print and file (B9)

/** GET /api/h/{hid}/y/{year}/print/package: forms, checks, files and saved copies. */
export function usePrintPackage(year: number | null | undefined, what: 'return' | 'plan' | 'extension' = 'return', plan?: PlanId) {
  return useQuery({
    queryKey: ['print-package', year ?? 0, what, plan ?? 0],
    queryFn: ({ signal }) => api.get<PrintPackage>(`/y/${year}/print/package` + qs({ what, plan: plan || undefined }), { signal }),
    enabled: hasHousehold() && !!year,
  });
}

/** GET /api/h/{hid}/y/{year}/print/copies: the saved-copies log. */
export function usePrintCopies(year: number | null | undefined) {
  return useQuery({
    queryKey: ['print-copies', year ?? 0],
    queryFn: ({ signal }) => api.get<SavedCopy[]>(`/y/${year}/print/copies`, { signal }),
    enabled: hasHousehold() && !!year,
  });
}

/** POSTs a JSON body and hands the PDF answer to the browser as a download; resolves with the file name. */
async function postDownload(path: string, body: unknown, fallbackName: string): Promise<{ fileName: string; pages: number }> {
  const res = await api.post<Response>(path, body, { raw: true });
  const blob = await res.blob();
  const fileName = downloadFileName(res.headers.get('Content-Disposition'), fallbackName);
  const url = URL.createObjectURL(blob);
  const a = document.createElement('a');
  a.href = url;
  a.download = fileName;
  document.body.appendChild(a);
  a.click();
  a.remove();
  setTimeout(() => URL.revokeObjectURL(url), 5000);
  return { fileName, pages: Number(res.headers.get('X-SerieX-Pages') ?? 0) };
}

/** POST /api/h/{hid}/y/{year}/print/save: saves one file (identity numbers travel only here). */
export async function savePrintFile(year: number, req: SaveRequest, fallbackName: string) {
  const out = await postDownload(`/y/${year}/print/save`, req, fallbackName);
  await invalidateAll();
  return out;
}

/** POST /api/h/{hid}/y/{year}/print/preview: the draft PDF bytes, for pdf.js page pictures. */
export async function getPrintPreview(year: number, req: SaveRequest, signal?: AbortSignal): Promise<ArrayBuffer> {
  const res = await api.post<Response>(`/y/${year}/print/preview`, req, { raw: true, signal });
  return res.arrayBuffer();
}

/** POST /api/h/{hid}/y/{year}/print/report: saves the planning report (9.7). */
export function savePlanningReport(year: number, req: ReportRequest, fallbackName: string) {
  return postDownload(`/y/${year}/print/report`, req, fallbackName);
}

/** POST /api/h/{hid}/y/{year}/print/filed: Mark as filed (D7). */
export async function markFiled(year: number, req: FiledRequest): Promise<Year> {
  const y = await api.post<Year>(`/y/${year}/print/filed`, req);
  await invalidateAll();
  return y;
}

/** POST /api/h/{hid}/y/{year}/print/reopen: reopens a filed year (D7). */
export async function reopenYear(year: number, req: ReopenRequest): Promise<Year> {
  const y = await api.post<Year>(`/y/${year}/print/reopen`, req);
  await invalidateAll();
  return y;
}

/** GET /api/h/{hid}/identity: remembered identity numbers, last four digits only. */
export function useRememberedIdentity() {
  return useQuery({
    queryKey: ['identity'],
    queryFn: ({ signal }) => api.get<RememberedIdentity>('/identity', { signal }),
    enabled: hasHousehold(),
  });
}

/** DELETE /api/h/{hid}/identity: forgets the remembered numbers on this computer. */
export async function forgetIdentity(): Promise<void> {
  await api.del('/identity');
  await invalidateAll();
}

// ---------------------------------------------------------------------------
// Sample household (B10)

/** POST /api/households/sample: the Ferrante household (made, or the existing one). */
export function createSampleHousehold(): Promise<HouseholdSummary> {
  return api.global.post<HouseholdSummary>('/households/sample', {}, { noPrompt: true });
}

/** POST /api/households/{hid}/sample/reset: "Start the sample over". */
export async function resetSample(hid: string): Promise<HouseholdSummary> {
  const s = await api.global.post<HouseholdSummary>(`/households/${enc(hid)}/sample/reset`, {}, { noPrompt: true });
  await invalidateAll();
  return s;
}

// ---------------------------------------------------------------------------
// Home and the to-do steps (B5b)

/** GET /api/h/{hid}/home: year cards, next for this household, coming up, needs you (S3). */
export function useHome() {
  return useQuery({
    queryKey: ['home'],
    queryFn: ({ signal }) => api.get<Home>('/home', { signal }),
    enabled: hasHousehold(),
    placeholderData: keepSameHousehold,
  });
}

/** GET /api/h/{hid}/sample: whether the open household is the sample household, for its banner and
 * File > Start the Sample Over (final-ux 3.1). Read only: it never makes the sample. */
export function useSampleState() {
  return useQuery({
    queryKey: ['sample'],
    queryFn: ({ signal }) => api.get<SampleState>('/sample', { signal }),
    enabled: hasHousehold(),
    placeholderData: keepSameHousehold,
  });
}

/** PUT /api/h/{hid}/y/{year}/steps/{sid} ("Mark steps done"), or DELETE to undo; answers the new Home. */
export async function markStepDone(year: number, sid: string, done: boolean): Promise<Home> {
  const home = done
    ? await api.put<Home>(`/y/${year}/steps/${enc(sid)}`, { done: true } satisfies StepRequest)
    : await api.del<Home>(`/y/${year}/steps/${enc(sid)}`);
  await invalidateAll();
  return home;
}

/** POST /api/h/{hid}/y/{year}/print/todo: saves the to-do list as a PDF (B9b). */
export function printToDoList(year: number, fallbackName: string) {
  return postDownload(`/y/${year}/print/todo`, {}, fallbackName);
}

// ---------------------------------------------------------------------------
// Preparer mode (B5b; 501 until the model and the calculator keep typed-over amounts)

/** PUT /api/h/{hid}/y/{year}/overrides/{ref}: "Type over this amount" with its reason. */
export async function typeOverLine(year: number, ref: string, req: OverrideRequest): Promise<YearResult> {
  const res = await api.put<YearResult>(`/y/${year}/overrides/${enc(ref)}`, req);
  await invalidateAll();
  return res;
}

/** DELETE /api/h/{hid}/y/{year}/overrides/{ref}: back to the figured amount. */
export async function undoTypeOver(year: number, ref: string): Promise<YearResult> {
  const res = await api.del<YearResult>(`/y/${year}/overrides/${enc(ref)}`);
  await invalidateAll();
  return res;
}

/** PUT /api/h/{hid}/y/{year}/notes/{ref}: a preparer's note on a line, a document ("doc:12") or "general". */
export async function saveLineNote(year: number, ref: string, req: NoteRequest): Promise<LineNote> {
  const note = await api.put<LineNote>(`/y/${year}/notes/${enc(ref)}`, req);
  await invalidateAll();
  return note;
}

/** DELETE /api/h/{hid}/y/{year}/notes/{ref}. */
export async function deleteLineNote(year: number, ref: string): Promise<void> {
  await api.del(`/y/${year}/notes/${enc(ref)}`);
  await invalidateAll();
}

/** POST /api/h/{hid}/y/{year}/sign-off: "Signed off by <name>" before a final copy. */
export async function signOffReturn(year: number, req: SignOffRequest): Promise<SignOff> {
  const s = await api.post<SignOff>(`/y/${year}/sign-off`, req);
  await invalidateAll();
  return s;
}

/** DELETE /sign-off: explicitly unlocks a preparer's documents and Details. */
export async function undoSignOffReturn(year: number): Promise<void> {
  await api.del(`/y/${year}/sign-off`);
  await invalidateAll();
}

// ---------------------------------------------------------------------------
// Print preview overlay (B9)

/** POST /api/h/{hid}/y/{year}/print/preview/map: where each amount sits on the preview's pages. */
export function usePreviewMap(year: number | null | undefined, req: SaveRequest | null | undefined) {
  return useQuery({
    queryKey: ['preview-map', year ?? 0, req ?? null],
    queryFn: ({ signal }) => api.post<PreviewMap>(`/y/${year}/print/preview/map`, req, { signal }),
    enabled: hasHousehold() && !!year && !!req,
    placeholderData: keepSameHousehold,
  });
}

// ---------------------------------------------------------------------------
// D11 Bring in from SerieX Payroll and SerieX Books (B11)

/** GET /api/h/{hid}/y/{year}/bring-in: what the other apps can give for the year. */
export function useBringInSources(year: number | null | undefined) {
  return useQuery({
    queryKey: ['bring-in', year ?? 0],
    queryFn: ({ signal }) => api.get<BringInSources>(`/y/${year}/bring-in`, { signal }),
    enabled: hasHousehold() && !!year,
  });
}

/** POST /api/h/{hid}/y/{year}/bring-in: brings in a W-2 or a business profit (read only in the other app). */
export async function bringIn(year: number, req: BringInRequest): Promise<BringInResult> {
  const res = await api.post<BringInResult>(`/y/${year}/bring-in`, req);
  await invalidateAll();
  return res;
}

/** POST /api/h/{hid}/y/{year}/bring-in/refresh: reads a linked document or business again. */
export async function refreshBringIn(year: number, req: RefreshRequest): Promise<BringInResult> {
  const res = await api.post<BringInResult>(`/y/${year}/bring-in/refresh`, req);
  await invalidateAll();
  return res;
}

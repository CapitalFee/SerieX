// React-query hooks and write functions for every route of the SerieX Tax API.
//
// Query keys (use them with queryClient.invalidateQueries / setQueryData):
//   global:     ['app-info']  ['households']  ['household', hid]  ['backups', hid]  ['all-backups']
//               ['catalog']  ['catalog', year]
//   household:  ['section', 0, name]  ['years']  ['year', year]  ['section', year, name]
//               ['documents', year]  ['document', year, did]  ['scenarios', year]  ['scenario', year, sid]
//
// The cache is partitioned by household: the query hash includes the open household id, so data of
// one household file is never shown for another one, while the keys above stay as documented.
// Global data (households, backups, app info, the catalog) is fetched from /api/... and works without
// an open household.
//
// Writes do not use useMutation (same as SerieX Books and Payroll): screens call the functions
// below, then `await invalidateAll()` (or set the cache directly), then toast(). Functions that act
// on a household take its id; household data functions act on the open household unless `hid` is given.
import { QueryClient, hashKey, useQueries, useQuery, type QueryKey } from '@tanstack/react-query';
import { api, getHouseholdId, qs } from './client';
import { withHistory } from '@/state/history';
import type {
  CatalogData,
  DocumentDataByKind,
  DocumentKind,
  HouseholdSectionName,
  Scenario as PlanData,
  SectionDataByName,
  YearCatalog,
  YearSectionName,
} from './model';
import type {
  AnyTaxDocument,
  AppInfo,
  Backup,
  Health,
  HouseholdBackup,
  HouseholdSummary,
  NewHousehold,
  Plan,
  ScenarioUpdate,
  Section,
  TaxDocument,
  TaxDocumentUpdate,
  Year,
  YearBundle,
  YearKind,
} from './types';

export const queryClient = new QueryClient({
  defaultOptions: {
    queries: {
      staleTime: 30_000,
      refetchOnWindowFocus: false,
      retry: 0,
      queryKeyHashFn: (key: QueryKey) => (getHouseholdId() ?? '') + '|' + hashKey(key),
    },
  },
});

/**
 * Refresh every open window after a change (called after every save/delete). The catalog is left
 * alone: it only changes with a new SerieX Tax version.
 */
export function invalidateAll(): Promise<void> {
  return queryClient.invalidateQueries({ predicate: (q) => q.queryKey[0] !== 'catalog' });
}

const hasHousehold = () => !!getHouseholdId();
const enc = encodeURIComponent;
/** The household requests go to: the given one, else the open one. */
const hh = (hid?: string) => (hid ? api.for(hid) : api);

// ---------------------------------------------------------------------------
// Server

/** GET /api/health (never opens a household file). */
export function getHealth(): Promise<Health> {
  return api.global.get<Health>('/health', { noPrompt: true });
}

/** GET /api/info: version, the other SerieX apps and the tax years (re-checked every minute). */
export function getAppInfo(): Promise<AppInfo> {
  return api.global.get<AppInfo>('/info', { noPrompt: true });
}

export function useAppInfo() {
  return useQuery({ queryKey: ['app-info'], queryFn: getAppInfo, staleTime: 30_000, refetchInterval: 60_000, retry: 0 });
}

/**
 * GET /api/catalog: every document kind and section, described for the screens that draw the entry
 * forms (box numbers and labels as printed on the paper forms; `from`/`until` say which tax years
 * have a box or code). It only changes with a new SerieX Tax version, so it is read once.
 */
export function getCatalog(signal?: AbortSignal): Promise<CatalogData> {
  return api.global.get<CatalogData>('/catalog', { signal, noPrompt: true });
}

export function useCatalog() {
  return useQuery({ queryKey: ['catalog'], queryFn: ({ signal }) => getCatalog(signal), staleTime: Infinity });
}

/** GET /api/catalog?year=: the catalog of one tax year (only its boxes and codes, the years filled into the labels). */
export function getYearCatalog(year: number, signal?: AbortSignal): Promise<YearCatalog> {
  return api.global.get<YearCatalog>('/catalog' + qs({ year }), { signal, noPrompt: true });
}

export function useYearCatalog(year: number | null | undefined) {
  return useQuery({
    queryKey: ['catalog', year ?? 0],
    queryFn: ({ signal }) => getYearCatalog(year!, signal),
    enabled: !!year,
    staleTime: Infinity,
  });
}

// ---------------------------------------------------------------------------
// Household files

/** GET /api/households: every household, most recently changed first. */
export function useHouseholds() {
  return useQuery({
    queryKey: ['households'],
    queryFn: ({ signal }) => api.global.get<HouseholdSummary[]>('/households', { signal, noPrompt: true }),
  });
}

/** GET /api/households/{hid} */
export function useHouseholdSummary(hid: string | null | undefined) {
  return useQuery({
    queryKey: ['household', hid ?? ''],
    queryFn: ({ signal }) => getHousehold(hid!, signal),
    enabled: !!hid,
  });
}

export function getHousehold(hid: string, signal?: AbortSignal): Promise<HouseholdSummary> {
  return api.global.get<HouseholdSummary>(`/households/${enc(hid)}`, { signal, noPrompt: true });
}

/** POST /api/households: creates the household file with its first year. */
export function createHousehold(body: NewHousehold): Promise<HouseholdSummary> {
  return api.global.post<HouseholdSummary>('/households', body, { noPrompt: true });
}

/** PATCH /api/households/{hid} */
export function renameHousehold(hid: string, name: string): Promise<HouseholdSummary> {
  return api.global.patch<HouseholdSummary>(`/households/${enc(hid)}`, { name }, { noPrompt: true });
}

/** DELETE /api/households/{hid}: closes it and removes the file. */
export function deleteHousehold(hid: string): Promise<void> {
  return api.global.del(`/households/${enc(hid)}`, { noPrompt: true });
}

/** POST /api/households/{hid}/copy */
export function copyHousehold(hid: string, name: string): Promise<HouseholdSummary> {
  return api.global.post<HouseholdSummary>(`/households/${enc(hid)}/copy`, { name }, { noPrompt: true });
}

/** GET /api/households/{hid}/download: saves a consistent copy of the file; resolves with its file name. */
export function downloadHousehold(hid: string, fallbackName: string): Promise<string> {
  return api.global.download(`/households/${enc(hid)}/download`, fallbackName, { noPrompt: true });
}

/** POST /api/households/restore: adds a household from a .sxt file (never overwrites one). */
export function restoreHouseholdFile(file: Blob, name?: string): Promise<HouseholdSummary> {
  return api.global.postFile<HouseholdSummary>('/households/restore' + qs({ name: name?.trim() }), file, { noPrompt: true });
}

/** GET /api/households/{hid}/backups: newest first (automatic and manual ones; also of a deleted household). */
export function useBackups(hid: string | null | undefined) {
  return useQuery({
    queryKey: ['backups', hid ?? ''],
    queryFn: ({ signal }) => api.global.get<Backup[]>(`/households/${enc(hid!)}/backups`, { signal, noPrompt: true }),
    enabled: !!hid,
  });
}

/** GET /api/backups: every household's backups, also of households that were deleted, newest first. */
export function useAllBackups(opts: { enabled?: boolean } = {}) {
  return useQuery({
    queryKey: ['all-backups'],
    queryFn: ({ signal }) => api.global.get<HouseholdBackup[]>('/backups', { signal, noPrompt: true }),
    enabled: opts.enabled ?? true,
  });
}

/** POST /api/households/{hid}/backups: a manual backup in the server's backups folder (kept until deleted). */
export function createBackup(hid: string): Promise<Backup> {
  return api.global.post<Backup>(`/households/${enc(hid)}/backups`, {}, { noPrompt: true });
}

/**
 * POST /api/backups/{hid}/{bid}/restore-as-new: adds the backup as a new household (the default way
 * to restore; the household it was made from is not touched and may even have been deleted). Without
 * a name it is called "<name in the backup> <date of the backup>".
 */
export function restoreBackupAsNew(hid: string, bid: string, name?: string): Promise<HouseholdSummary> {
  const n = name?.trim();
  return api.global.post<HouseholdSummary>(`/backups/${enc(hid)}/${enc(bid)}/restore-as-new`, n ? { name: n } : {}, { noPrompt: true });
}

/** POST /api/households/{hid}/backups/{bid}/restore: in place; a safety backup is made first, then the file is replaced. */
export function restoreBackup(hid: string, bid: string): Promise<HouseholdSummary> {
  return api.global.post<HouseholdSummary>(`/households/${enc(hid)}/backups/${enc(bid)}/restore`, {}, { noPrompt: true });
}

/**
 * POST /api/households/{hid}/backups/close: tells the server the household was closed, so it makes
 * the automatic "on close" backup (in the background, only when the household changed since its
 * newest backup). Never fails: a household that is gone needs no backup.
 */
export async function householdClosed(hid: string): Promise<void> {
  try {
    await api.global.post(`/households/${enc(hid)}/backups/close`, {}, { noPrompt: true });
  } catch {
    /* deleted meanwhile, or the server is stopping (it backs up open households itself then) */
  }
}

// ---------------------------------------------------------------------------
// Household-level sections (year 0: people and other data that does not change by year)

/** GET /api/h/{hid}/sections/{name} */
export function useHouseholdSection<N extends HouseholdSectionName>(name: N) {
  return useQuery({
    queryKey: ['section', 0, name],
    queryFn: ({ signal }) => api.get<Section<SectionDataByName[N]>>(`/sections/${enc(name)}`, { signal }),
    enabled: hasHousehold() && !!name,
  });
}

/** PUT /api/h/{hid}/sections/{name}: `rev` is the rev of the copy being changed (409 when it is old). */
export function saveHouseholdSection<N extends HouseholdSectionName>(name: N, rev: number, data: SectionDataByName[N], hid?: string) {
  return hh(hid).put<Section<SectionDataByName[N]>>(`/sections/${enc(name)}`, { rev, data });
}

// ---------------------------------------------------------------------------
// Years

/** GET /api/h/{hid}/years */
export function useYears() {
  return useQuery({
    queryKey: ['years'],
    queryFn: ({ signal }) => api.get<Year[]>('/years', { signal }),
    enabled: hasHousehold(),
  });
}

export function listYears(hid?: string): Promise<Year[]> {
  return hh(hid).get<Year[]>('/years', { noPrompt: true });
}

/** POST /api/h/{hid}/years: adds an empty year. */
export function addYear(year: number, kind: YearKind, hid?: string): Promise<Year> {
  return hh(hid).post<Year>('/years', { year, kind });
}

/** PATCH /api/h/{hid}/years/{year} */
export function updateYear(year: number, patch: { kind?: YearKind; status?: string }, hid?: string): Promise<Year> {
  return hh(hid).patch<Year>(`/years/${year}`, patch);
}

/** DELETE /api/h/{hid}/years/{year}: removes the year with its documents, sections and plans. */
export function removeYear(year: number, hid?: string): Promise<void> {
  return hh(hid).del(`/years/${year}`);
}

/** GET /api/h/{hid}/y/{year}: the year with all its sections, documents and plans. */
export function useYearBundle(year: number | null | undefined) {
  return useQuery({
    queryKey: ['year', year ?? 0],
    queryFn: ({ signal }) => api.get<YearBundle>(`/y/${year}`, { signal }),
    enabled: hasHousehold() && !!year,
  });
}

/** The bundles of several years at once (same cache entries as useYearBundle), in the order given. */
export function useYearBundles(years: number[]) {
  return useQueries({
    queries: years.map((year) => ({
      queryKey: ['year', year],
      queryFn: ({ signal }: { signal: AbortSignal }) => api.get<YearBundle>(`/y/${year}`, { signal }),
      enabled: hasHousehold() && !!year,
    })),
  });
}

// ---------------------------------------------------------------------------
// Year sections

/** GET /api/h/{hid}/y/{year}/sections/{name} */
export function useSection<N extends YearSectionName>(year: number | null | undefined, name: N) {
  return useQuery({
    queryKey: ['section', year ?? 0, name],
    queryFn: ({ signal }) => api.get<Section<SectionDataByName[N]>>(`/y/${year}/sections/${enc(name)}`, { signal }),
    enabled: hasHousehold() && !!year && !!name,
  });
}

/** PUT /api/h/{hid}/y/{year}/sections/{name}: `rev` is the rev of the copy being changed (409 when it is old). */
export function saveSection<N extends YearSectionName>(year: number, name: N, rev: number, data: SectionDataByName[N], hid?: string) {
  const targetHousehold = hid ?? getHouseholdId() ?? undefined;
  return withHistory({ kind: 'section', year, id: name }, `Details: ${name.replace(/([A-Z])/g, ' $1').toLowerCase()}`, () => hh(targetHousehold).put<Section<SectionDataByName[N]>>(`/y/${year}/sections/${enc(name)}`, { rev, data }), targetHousehold);
}

// ---------------------------------------------------------------------------
// Documents

/** GET /api/h/{hid}/y/{year}/documents: in sort order. */
export function useDocuments(year: number | null | undefined) {
  return useQuery({
    queryKey: ['documents', year ?? 0],
    queryFn: ({ signal }) => api.get<AnyTaxDocument[]>(`/y/${year}/documents`, { signal }),
    enabled: hasHousehold() && !!year,
  });
}

/** GET /api/h/{hid}/y/{year}/documents/{did} */
export function useDocument(year: number | null | undefined, did: number | null | undefined) {
  return useQuery({
    queryKey: ['document', year ?? 0, did ?? 0],
    queryFn: ({ signal }) => api.get<AnyTaxDocument>(`/y/${year}/documents/${did}`, { signal }),
    enabled: hasHousehold() && !!year && !!did,
  });
}

/** POST /api/h/{hid}/y/{year}/documents: the body's type follows the kind. */
export function createDocument<K extends DocumentKind>(
  year: number,
  doc: { kind: K; label: string; owner: string; data: DocumentDataByKind[K] },
  hid?: string,
) {
  const targetHousehold = hid ?? getHouseholdId() ?? undefined;
  return withHistory({ kind: 'document', year, id: 0 }, `Add ${doc.label || doc.kind}`, () => hh(targetHousehold).post<TaxDocument<DocumentDataByKind[K]> & { kind: K }>(`/y/${year}/documents`, doc), targetHousehold);
}

/** PUT /api/h/{hid}/y/{year}/documents/{did} */
export function saveDocument<K extends DocumentKind>(year: number, did: number, doc: TaxDocumentUpdate<DocumentDataByKind[K]>, hid?: string) {
  const targetHousehold = hid ?? getHouseholdId() ?? undefined;
  return withHistory({ kind: 'document', year, id: did }, `Change ${doc.label || 'document'}`, () => hh(targetHousehold).put<TaxDocument<DocumentDataByKind[K]> & { kind: K }>(`/y/${year}/documents/${did}`, doc), targetHousehold);
}

/** DELETE /api/h/{hid}/y/{year}/documents/{did} */
export function deleteDocument(year: number, did: number, hid?: string): Promise<void> {
  const targetHousehold = hid ?? getHouseholdId() ?? undefined;
  return withHistory({ kind: 'document', year, id: did }, 'Remove document', before => hh(targetHousehold).del<void>(`/y/${year}/documents/${did}` + qs({rev:before?.rev})), targetHousehold);
}

// ---------------------------------------------------------------------------
// Scenarios (plans)

/** GET /api/h/{hid}/y/{year}/scenarios */
export function useScenarios(year: number | null | undefined) {
  return useQuery({
    queryKey: ['scenarios', year ?? 0],
    // Plans can be created by a connected local assistant while this window is open.
    refetchOnWindowFocus: 'always',
    queryFn: ({ signal }) => api.get<Plan[]>(`/y/${year}/scenarios`, { signal }),
    enabled: hasHousehold() && !!year,
  });
}

/** GET /api/h/{hid}/y/{year}/scenarios/{sid} */
export function useScenario(year: number | null | undefined, sid: number | null | undefined) {
  return useQuery({
    queryKey: ['scenario', year ?? 0, sid ?? 0],
    queryFn: ({ signal }) => api.get<Plan>(`/y/${year}/scenarios/${sid}`, { signal }),
    enabled: hasHousehold() && !!year && !!sid,
  });
}

/** POST /api/h/{hid}/y/{year}/scenarios */
export function createScenario(year: number, sc: { name: string; data: PlanData }, hid?: string): Promise<Plan> {
  const targetHousehold = hid ?? getHouseholdId() ?? undefined;
  return withHistory({ kind: 'plan', year, id: 0 }, `Add plan: ${sc.name}`, () => hh(targetHousehold).post<Plan>(`/y/${year}/scenarios`, sc), targetHousehold);
}

/** PUT /api/h/{hid}/y/{year}/scenarios/{sid} */
export function saveScenario(year: number, sid: number, sc: ScenarioUpdate<PlanData>, hid?: string): Promise<Plan> {
  const targetHousehold = hid ?? getHouseholdId() ?? undefined;
  return withHistory({ kind: 'plan', year, id: sid }, `Change plan: ${sc.name}`, () => hh(targetHousehold).put<Plan>(`/y/${year}/scenarios/${sid}`, sc), targetHousehold);
}

/** DELETE /api/h/{hid}/y/{year}/scenarios/{sid} */
export function deleteScenario(year: number, sid: number, hid?: string): Promise<void> {
  const targetHousehold = hid ?? getHouseholdId() ?? undefined;
  return withHistory({ kind: 'plan', year, id: sid }, 'Remove plan', before => hh(targetHousehold).del<void>(`/y/${year}/scenarios/${sid}` + qs({rev:before?.rev})), targetHousehold);
}

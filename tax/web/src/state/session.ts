// Session store: which household is open, its summary (name, years, file size) and the current
// tax year (the year switcher; it follows the year tab that is active). Also the "last household"
// (reopened at start) and the recent households list. Storage keys use the prefix "sxt." so the
// SerieX apps never share state. SerieX Tax has no sign-in: household files are private to the
// computer's user account.
import { create } from 'zustand';
import { ApiError, setHouseholdId } from '@/api/client';
import type { HouseholdSummary, YearKind } from '@/api/types';
import { getHousehold, householdClosed, invalidateAll, queryClient } from '@/api/hooks';
import { alertBox } from '@/components/dialogs';
import { checkWindowNavigation, closeAllWindows, forceCloseAllWindows, openWindow, useWindowStore } from '@/windows/windowStore';
import { MAIN_TAX_YEAR, defaultYearKind, hasSteps } from './taxYears';
import { isStepId, type StepId } from './steps';
import { resetSaveState } from './saveState';

// "lastCompany" is the key name the SerieX desktop app reads for every app (with the window title
// "<name> - SerieX Tax") to reopen the same file from its Go menu; for SerieX Tax it holds a household id.
const LAST_KEY = 'sxt.lastCompany';
const RECENT_KEY = 'sxt.recentHouseholds';
const YEARS_KEY = 'sxt.lastYears'; // {householdId: year}
const STEPS_KEY = 'sxt.lastSteps'; // {householdId: {year: step}}
const MAX_RECENT = 8;

/** Product name (caption bar, browser tab, message boxes). */
export const APP_NAME = 'SerieX Tax';

/** One entry of the recent households list (localStorage "sxt.recentHouseholds"). */
export interface RecentHousehold {
  id: string;
  name: string;
}

export interface SessionState {
  householdId: string | null;
  household: HouseholdSummary | null;
  /** Current tax year (year switcher, footer, navigation); null without a household or years. */
  year: number | null;
  /** True while a household is being opened. */
  opening: boolean;
  /** Name of the household being opened, when known ('' otherwise). */
  openingName: string;
  openHousehold(id: string, opts?: { year?: number }): Promise<void>;
  /**
   * Closes the open household without asking. The server is told, so it makes the automatic "on
   * close" backup, unless `notify` is false (the household was just deleted, or a backup is about
   * to replace it, which makes its own safety copy first).
   */
  closeHousehold(opts?: { notify?: boolean }): void;
  /** Reads the summary again (after a rename, a year added or removed, a backup restored). */
  reloadHousehold(): Promise<void>;
  setYear(year: number): void;
}

function lsGet(key: string): string | null {
  try {
    return localStorage.getItem(key);
  } catch {
    return null;
  }
}
function lsSet(key: string, value: string | null) {
  try {
    if (value === null) localStorage.removeItem(key);
    else localStorage.setItem(key, value);
  } catch {
    /* storage unavailable */
  }
}

/** Id of the household that was open last (localStorage "sxt.lastCompany"). */
export function getLastHouseholdId(): string | null {
  return lsGet(LAST_KEY);
}

/** Recently opened households, most recent first. */
export function getRecentHouseholds(): RecentHousehold[] {
  try {
    const v = JSON.parse(lsGet(RECENT_KEY) ?? '[]');
    if (!Array.isArray(v)) return [];
    return v.filter((x): x is RecentHousehold => !!x && typeof x.id === 'string').map((x) => ({ id: x.id, name: typeof x.name === 'string' && x.name ? x.name : x.id }));
  } catch {
    return [];
  }
}

const recentListeners = new Set<() => void>();
/** Subscribe to recent list changes; returns an unsubscribe function. */
export function onRecentHouseholdsChange(fn: () => void): () => void {
  recentListeners.add(fn);
  return () => recentListeners.delete(fn);
}

/** Forget a household (deleted, or its file is gone): the recent list, the last household, its remembered year and steps. */
export function forgetRecentHousehold(id: string) {
  lsSet(RECENT_KEY, JSON.stringify(getRecentHouseholds().filter((r) => r.id !== id)));
  if (getLastHouseholdId() === id) lsSet(LAST_KEY, null);
  const years = rememberedYears();
  if (id in years) {
    delete years[id];
    lsSet(YEARS_KEY, JSON.stringify(years));
  }
  const steps = rememberedSteps();
  if (id in steps) {
    delete steps[id];
    lsSet(STEPS_KEY, JSON.stringify(steps));
  }
  recentListeners.forEach((f) => f());
}

/** Keep the recent list's name of a household up to date (after a rename). */
export function renameRecentHousehold(id: string, name: string) {
  const list = getRecentHouseholds();
  if (!list.some((r) => r.id === id)) return;
  lsSet(RECENT_KEY, JSON.stringify(list.map((r) => (r.id === id ? { id, name } : r))));
  recentListeners.forEach((f) => f());
}

function rememberHousehold(id: string, name: string) {
  lsSet(LAST_KEY, id);
  const list = [{ id, name }, ...getRecentHouseholds().filter((r) => r.id !== id)].slice(0, MAX_RECENT);
  lsSet(RECENT_KEY, JSON.stringify(list));
  recentListeners.forEach((f) => f());
}

function rememberedYears(): Record<string, number> {
  try {
    const v = JSON.parse(lsGet(YEARS_KEY) ?? '{}');
    return v && typeof v === 'object' ? v : {};
  } catch {
    return {};
  }
}

function rememberYear(id: string, year: number) {
  const all = rememberedYears();
  if (all[id] === year) return;
  all[id] = year;
  lsSet(YEARS_KEY, JSON.stringify(all));
}

function rememberedSteps(): Record<string, Record<string, string>> {
  try {
    const v = JSON.parse(lsGet(STEPS_KEY) ?? '{}');
    return v && typeof v === 'object' ? v : {};
  } catch {
    return {};
  }
}

/** The step a year window showed last (it opens there again). */
export function rememberedStep(hid: string, year: number): StepId | undefined {
  const step = rememberedSteps()[hid]?.[String(year)];
  return isStepId(step) ? step : undefined;
}

/** Remember the step a year window shows. */
export function rememberStep(hid: string, year: number, step: StepId) {
  const all = rememberedSteps();
  if (all[hid]?.[String(year)] === step) return;
  all[hid] = { ...(all[hid] ?? {}), [String(year)]: step };
  lsSet(STEPS_KEY, JSON.stringify(all));
}

/**
 * The year to show for a household: the wanted one when the household has it, else the main
 * year (2026), else the newest return year, else the newest planning year, else the newest year
 * (a year of last year's numbers only is shown only when there is nothing else).
 */
export function pickYear(h: HouseholdSummary | null, wanted?: number | null): number | null {
  const years = h?.years ?? [];
  if (!years.length) return null;
  if (wanted && years.some((y) => y.year === wanted)) return wanted;
  if (years.some((y) => y.year === MAIN_TAX_YEAR)) return MAIN_TAX_YEAR;
  const sorted = [...years].sort((a, b) => b.year - a.year);
  return (sorted.find((y) => y.kind === 'return') ?? sorted.find((y) => y.kind === 'planning') ?? sorted[0]).year;
}

/** Browser tab title: "<Household> - SerieX Tax", "SerieX Tax" without a household. */
export function setBrowserTitle(name: string | null) {
  document.title = name ? `${name} - ${APP_NAME}` : APP_NAME;
}

/**
 * After a message box closes over the start screen with nothing focused (a household that did not
 * open at start-up), the keyboard goes to the list of households.
 */
function focusStartScreen() {
  requestAnimationFrame(() => {
    const ae = document.activeElement;
    if (useSession.getState().householdId || (ae && ae !== document.body)) return;
    document.querySelector<HTMLElement>('[data-start-screen] [role="listbox"]')?.focus({ preventScroll: true });
  });
}

let openSeq = 0;

export const useSession = create<SessionState>((set, get) => ({
  householdId: null,
  household: null,
  year: null,
  opening: false,
  openingName: '',

  async openHousehold(id: string, opts = {}) {
    const cur = get();
    if (cur.householdId === id && cur.household) {
      if (opts.year) get().setYear(opts.year);
      return;
    }
    const seq = ++openSeq;
    // Close the household that is open now (windows were already asked to save by the caller).
    if (cur.householdId) get().closeHousehold();
    forceCloseAllWindows();
    const listed = queryClient.getQueryData<HouseholdSummary[]>(['households'])?.find((h) => h.id === id)?.name;
    set({ opening: true, openingName: listed ?? getRecentHouseholds().find((r) => r.id === id)?.name ?? '' });
    try {
      const summary = await getHousehold(id);
      if (seq !== openSeq) return;
      setHouseholdId(summary.id);
      queryClient.clear();
      resetSaveState();
      const year = pickYear(summary, opts.year ?? rememberedYears()[summary.id]);
      set({ householdId: summary.id, household: summary, year, opening: false, openingName: '' });
      if (year) rememberYear(summary.id, year);
      rememberHousehold(summary.id, summary.name || summary.id);
      setBrowserTitle(summary.name || summary.id);
      openWindow('home');
    } catch (e) {
      if (seq !== openSeq) return;
      setHouseholdId(null);
      set({ householdId: null, household: null, year: null, opening: false, openingName: '' });
      if (e instanceof ApiError && (e.status === 404 || e.code === 'not_found')) {
        forgetRecentHousehold(id);
        await alertBox('This household is not in the SerieX Tax data folder anymore. It may have been deleted or moved.', APP_NAME, 'warning');
      } else {
        // 409: the server says why in plain words (made by a newer SerieX Tax, damaged, being restored)
        const known = e instanceof ApiError && e.status === 409;
        await alertBox(`The household could not be opened.\n\n${e instanceof Error ? e.message : String(e)}`, APP_NAME, known ? 'warning' : 'error');
      }
      focusStartScreen();
    }
  },

  closeHousehold(opts = {}) {
    const id = get().householdId;
    forceCloseAllWindows();
    setHouseholdId(null);
    queryClient.clear();
    resetSaveState();
    set({ householdId: null, household: null, year: null });
    setBrowserTitle(null);
    // sent after the household is no longer the open one, so it never counts as an unsaved change
    if (id && opts.notify !== false) void householdClosed(id);
  },

  async reloadHousehold() {
    const id = get().householdId;
    if (!id) return;
    try {
      const summary = await getHousehold(id);
      if (get().householdId !== id) return;
      const year = pickYear(summary, get().year);
      set({ household: summary, year });
      if (year) rememberYear(id, year);
      setBrowserTitle(summary.name || id);
      renameRecentHousehold(id, summary.name || id);
    } catch {
      /* keep the old values; the screen that changed the household reports its own errors */
    }
  },

  setYear(year: number) {
    const { householdId, household } = get();
    if (!householdId || !household?.years.some((y) => y.year === year)) return;
    if (get().year !== year) set({ year });
    rememberYear(householdId, year);
  },
}));

/** Kind of a year of the open household (the default kind for a year it does not have). */
export function yearKindOf(year: number): YearKind {
  return useSession.getState().household?.years.find((y) => y.year === year)?.kind ?? defaultYearKind(year);
}

/** Open another household: asks open windows to save first, then opens it. */
export async function switchHousehold(id: string, opts: { year?: number } = {}): Promise<void> {
  const s = useSession.getState();
  if (s.householdId === id && s.household) {
    if (opts.year) s.setYear(opts.year);
    return;
  }
  if (!(await closeAllWindows())) return;
  await s.openHousehold(id, opts);
}

/** File > Close Household: asks open windows to save, closes the household and forgets it as the last one. */
export async function requestCloseHousehold(): Promise<boolean> {
  if (!(await closeAllWindows())) return false;
  useSession.getState().closeHousehold();
  lsSet(LAST_KEY, null);
  return true;
}

/**
 * Opens (or focuses) the year's tab, on a step when one is given; a year window opened again without
 * a step shows the step it showed last. The year becomes the current year.
 */
export function openYear(year: number, step?: StepId): void {
  const s = useSession.getState();
  if (!s.householdId) return;
  s.setYear(year);
  const kind = yearKindOf(year);
  const existing = useWindowStore.getState().windows.find((w) => w.kind === 'year' && w.props.year === year);
  const isOpen = !!existing;
  // a year of last year's numbers has no steps
  const show = !hasSteps(kind) ? undefined : (step ?? (isOpen ? undefined : rememberedStep(s.householdId, year)));
  const props = show ? { year, kind, step: show } : { year, kind };
  if (existing && show && existing.props.step !== show) {
    const hid = s.householdId;
    void checkWindowNavigation(existing.id).then(ok => {
      if (ok && useSession.getState().householdId === hid) openWindow('year', props);
    });
  } else openWindow('year', props);
}

/** After a change to the open household's years or file: refresh every window and the summary. */
export async function householdChanged(): Promise<void> {
  await Promise.all([invalidateAll(), useSession.getState().reloadHousehold()]);
}

// The current year follows the year tab that becomes active.
useWindowStore.subscribe((st, prev) => {
  if (st.activeId === prev.activeId) return;
  const w = st.windows.find((v) => v.id === st.activeId);
  if (w?.kind === 'year' && typeof w.props.year === 'number') useSession.getState().setYear(w.props.year);
});

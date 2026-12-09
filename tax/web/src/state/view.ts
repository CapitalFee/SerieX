// View choices of the View menu (workspace mode, navigation shown or hidden), the selected bottom
// tab of the left navigation, collapsed navigation and opened or closed navigation groups.
// Persisted per browser in localStorage "sxt.view" (same design as SerieX Books and Payroll, own key
// so the apps never share state).
import { create } from 'zustand';

export type IconBarMode = 'left' | 'hidden';
/** 'one' = Tabs workspace (default), 'multiple' = Floating windows (classic MDI). */
export type WindowMode = 'multiple' | 'one';
/** Bottom tabs of the left navigation: 'shortcuts' = the grouped navigation; 'findings' = the Findings panel; 'windows' = the Open windows panel. */
export type IconBarTab = 'shortcuts' | 'findings' | 'windows';

export interface ViewState {
  textSize: 'normal' | 'large';
  traceColors: boolean;
  setTextSize(size: 'normal' | 'large'): void;
  setTraceColors(on: boolean): void;
  iconBar: IconBarMode;
  windowMode: WindowMode;
  iconBarTab: IconBarTab;
  /** Left navigation shows icons only. */
  navCollapsed: boolean;
  /** Navigation groups the user opened (true) or closed (false). A group not listed is open. */
  navGroups: Record<string, boolean>;
  setIconBar(m: IconBarMode): void;
  setWindowMode(m: WindowMode): void;
  setIconBarTab(t: IconBarTab): void;
  setNavCollapsed(c: boolean): void;
  setNavGroupOpen(id: string, open: boolean): void;
}

const KEY = 'sxt.view';
const VERSION = 1;

type Saved = Partial<Pick<ViewState, 'iconBar' | 'windowMode' | 'iconBarTab' | 'navCollapsed' | 'navGroups' | 'textSize' | 'traceColors'>>;

function load(): Saved {
  try {
    const v = JSON.parse(localStorage.getItem(KEY) ?? '{}');
    const out: Saved = {};
    if (['normal', 'large'].includes(v.textSize)) out.textSize = v.textSize;
    if (typeof v.traceColors === 'boolean') out.traceColors = v.traceColors;
    if (['left', 'hidden'].includes(v.iconBar)) out.iconBar = v.iconBar;
    if (['multiple', 'one'].includes(v.windowMode)) out.windowMode = v.windowMode;
    if (['shortcuts', 'findings', 'windows'].includes(v.iconBarTab)) out.iconBarTab = v.iconBarTab;
    if (typeof v.navCollapsed === 'boolean') out.navCollapsed = v.navCollapsed;
    if (v.navGroups && typeof v.navGroups === 'object') {
      const groups: Record<string, boolean> = {};
      for (const [k, x] of Object.entries(v.navGroups)) if (typeof x === 'boolean') groups[k] = x;
      out.navGroups = groups;
    }
    return out;
  } catch {
    return {};
  }
}

// Only the choices the user made are saved: one never chosen keeps following its default (the
// navigation as icons on screens narrower than 1,280 px).
const chosen: Saved = load();

function save(patch: Saved) {
  Object.assign(chosen, patch);
  try {
    localStorage.setItem(KEY, JSON.stringify({ v: VERSION, ...chosen }));
  } catch {
    /* storage unavailable */
  }
}

export const useView = create<ViewState>((set, get) => ({
  textSize: 'normal',
  traceColors: true,
  setTextSize(textSize) { set({ textSize }); save({ textSize }); },
  setTraceColors(traceColors) { set({ traceColors }); save({ traceColors }); },
  iconBar: 'left',
  windowMode: 'one',
  iconBarTab: 'shortcuts',
  // Until the user chooses, the navigation starts as icons on screens narrower than 1,280 px.
  navCollapsed: typeof window !== 'undefined' && window.innerWidth < 1280,
  navGroups: {},
  ...chosen,
  setIconBar(m) {
    set({ iconBar: m });
    save({ iconBar: m });
  },
  setWindowMode(m) {
    set({ windowMode: m });
    save({ windowMode: m });
  },
  setIconBarTab(t) {
    set({ iconBarTab: t });
    save({ iconBarTab: t });
  },
  setNavCollapsed(c) {
    set({ navCollapsed: c });
    save({ navCollapsed: c });
  },
  setNavGroupOpen(id, open) {
    const navGroups = { ...get().navGroups, [id]: open };
    set({ navGroups });
    save({ navGroups });
  },
}));

/** True in the Tabs workspace (View > Tabs). */
export function isTabsMode(): boolean {
  return useView.getState().windowMode === 'one';
}

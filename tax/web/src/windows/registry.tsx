// Window registry: every window kind -> lazy component, title, default size,
// singleton key and modal flag. Add new standalone windows to kinds.ts and this registry;
// then add their openWindow action in shell/menus.ts. Year steps are lazy components in
// modules/year/YearWindow.tsx. Dialogs inside a step use the shared, focus-trapping showDialog.
import { lazy, type ComponentType, type LazyExoticComponent } from 'react';
import { yearTitle } from '@/state/taxYears';
import { WINDOW_KINDS, type WindowKind } from './kinds';

type Props = Record<string, any>;

export interface WindowDef {
  kind: WindowKind;
  /** Window title (a function when it depends on the props). setTitle() overrides it. */
  title: string | ((props: Props) => string);
  load: () => Promise<{ default: ComponentType<any> }>;
  width: number;
  height: number;
  /** Singleton key: opening a window with the same key focuses the existing one. */
  singleton?: (props: Props) => string;
  minWidth?: number;
  minHeight?: number;
  /** Modal dialog: centered, dims and blocks the rest of the app until closed. */
  modal?: boolean;
  /** Default true. */
  resizable?: boolean;
}

// Default size of the large windows (desktop accounting proportions, same as SerieX Books).
const CENTER = { width: 1150, height: 680 };

/** One window per kind. */
const one = (kind: string) => () => kind;
/** Windows keyed by a fixed list of props (year, household...). */
const by = (kind: string, ...keys: string[]) => (p: Props) => `${kind}:${keys.map((k) => p[k] ?? '').join(':')}`;

export const REGISTRY: Record<WindowKind, WindowDef> = {
  bringIn: { kind: 'bringIn', title: 'Bring in from SerieX', load: () => import('@/modules/households/BringInDialog'), width: 820, height: 630, modal: true, singleton: by('bringIn','year','app','document','business') },
  changeHistory: { kind: 'changeHistory', title: p => `Change history · ${p.year}`, load: () => import('@/modules/review/ChangeHistoryWindow'), width: 800, height: 560, singleton: by('changeHistory','year') },
  preferences: { kind: 'preferences', title: 'Preferences', load: () => import('@/modules/help/PreferencesDialog'), width: 580, height: 390, modal: true, singleton: one('preferences') },
  // ---- household
  home: { kind: 'home', title: 'Home', load: () => import('@/modules/home/HomePage'), width: 1060, height: 680, singleton: one('home') },
  year: {
    kind: 'year',
    // "2026 return" / "2027 planning" (the window follows the kind when it changes)
    title: (p) => (p.year ? yearTitle(p.year, p.kind) : 'Tax year'),
    load: () => import('@/modules/year/YearWindow'),
    ...CENTER,
    minWidth: 520,
    minHeight: 320,
    singleton: by('year', 'year'),
  },
  people: {
    kind: 'people',
    title: 'People and dependents',
    load: () => import('@/modules/home/PeopleWindow'),
    width: 900,
    height: 600,
    singleton: one('people'),
  },
  words: {
    kind: 'words',
    title: 'Words and meanings',
    load: () => import('@/modules/help/WordsWindow'),
    width: 820,
    height: 600,
    singleton: one('words'),
  },
  taxTables: {
    kind: 'taxTables',
    title: 'Tax tables and sources',
    load: () => import('@/modules/sources/TaxTablesWindow'),
    width: 900,
    height: 620,
    singleton: one('taxTables'),
  },
  about: {
    kind: 'about',
    title: (p) => (p.help ? 'SerieX Tax help' : 'About SerieX Tax'),
    load: () => import('@/modules/help/AboutDialog'),
    width: 560,
    height: 520,
    modal: true,
    resizable: false,
    singleton: one('about'),
  },

  // ---- household files
  newHousehold: {
    kind: 'newHousehold',
    title: 'New household',
    load: () => import('@/modules/households/NewHouseholdDialog'),
    width: 600,
    height: 640,
    modal: true,
    singleton: one('newHousehold'),
  },
  openRestore: {
    kind: 'openRestore',
    title: 'Open or restore a household',
    load: () => import('@/modules/households/OpenRestoreDialog'),
    width: 680,
    height: 560,
    modal: true,
    singleton: one('openRestore'),
  },
  backups: {
    kind: 'backups',
    title: (p) => (p.name ? `Backups of ${p.name}` : 'Backups'),
    load: () => import('@/modules/households/BackupsDialog'),
    width: 680,
    height: 500,
    modal: true,
    singleton: by('backups', 'hid'),
  },
  householdInfo: {
    kind: 'householdInfo',
    title: 'Household information',
    load: () => import('@/modules/households/HouseholdInfoDialog'),
    width: 560,
    height: 430,
    modal: true,
    singleton: by('householdInfo', 'hid'),
  },
  addYear: {
    kind: 'addYear',
    title: 'Add a year',
    load: () => import('@/modules/households/AddYearDialog'),
    width: 600,
    height: 640,
    modal: true,
    singleton: by('addYear', 'hid'),
  },
};

/** Registry entry of a kind. */
export function windowDef(kind: WindowKind): WindowDef {
  return REGISTRY[kind];
}

/** Default title of a window of this kind with these props. */
export function defaultTitle(kind: WindowKind, props: Props): string {
  const d = REGISTRY[kind];
  if (!d) return kind;
  return typeof d.title === 'function' ? d.title(props) : d.title;
}

/** Singleton key of a window of this kind with these props. */
export function windowKey(kind: WindowKind, props: Props): string {
  const d = REGISTRY[kind];
  if (d?.singleton) return d.singleton(props);
  return `${kind}:${props.id ?? props.key ?? 'new'}`;
}

const lazyCache = new Map<WindowKind, LazyExoticComponent<ComponentType<any>>>();

/** Lazy component of a kind (created once, so React keeps its state). */
export function windowComponent(kind: WindowKind): LazyExoticComponent<ComponentType<any>> {
  let c = lazyCache.get(kind);
  if (!c) {
    c = lazy(REGISTRY[kind].load);
    lazyCache.set(kind, c);
  }
  return c;
}

/** True when the string is a registered window kind. */
export function isWindowKind(k: string): k is WindowKind {
  return (WINDOW_KINDS as readonly string[]).includes(k);
}

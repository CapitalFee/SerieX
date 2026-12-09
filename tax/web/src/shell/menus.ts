// Menu bar definitions. Labels use '&' before the access key letter.
import type { HouseholdSummary } from '@/api/types';
import { openWindow, closeAllWindows, closeOtherWindows, cascadeWindows, tileWindows, arrangeIcons, focusWindow, type WinState } from '@/windows/windowStore';
import { switchHousehold, requestCloseHousehold, openYear, type RecentHousehold } from '@/state/session';
import { stepDef, type StepId } from '@/state/steps';
import { NOT_ADVICE_NOTICE } from '@/state/notices';
import { msgBox } from '@/components/dialogs';
import { hasSteps, yearTitle } from '@/state/taxYears';
import { useView, type IconBarMode, type WindowMode, type IconBarTab } from '@/state/view';
import { backUpNow, deleteHouseholdFile, makeCopy } from '@/modules/households/actions';
import { switchToApp } from './AppSwitcher';
import { focusGlobalSearch } from './GlobalSearch';
import { invalidateAll } from '@/api/hooks';
import { travelHistory, useHistory, yearHistory } from '@/state/history';

export interface MenuItem {
  /** Text with '&' before the access key letter ('&&' for a literal '&'). */
  label?: string;
  /** Right-aligned shortcut text. */
  shortcut?: string;
  action?: () => void;
  submenu?: MenuItem[];
  disabled?: boolean;
  /** Check mark (or bullet when radio) in the left gutter. */
  checked?: boolean;
  radio?: boolean;
  separator?: boolean;
  hidden?: boolean;
}

export interface TopMenu {
  label: string;
  items: MenuItem[];
}

export interface MenuContext {
  household: HouseholdSummary | null;
  recent: RecentHousehold[];
  /** Current tax year of the open household. */
  year: number | null;
  windows: WinState[];
  activeId: string | null;
  iconBar: IconBarMode;
  windowMode: WindowMode;
  iconBarTab: IconBarTab;
  /** Left navigation shows icons only. */
  navCollapsed?: boolean;
}

export const SEP: MenuItem = { separator: true };

/** Split '&File' into text, access key and the index of the underlined letter. */
export function parseLabel(label: string): { text: string; key: string | null; index: number } {
  let text = '';
  let key: string | null = null;
  let index = -1;
  for (let i = 0; i < label.length; i++) {
    const ch = label[i];
    if (ch === '&' && i + 1 < label.length) {
      if (label[i + 1] === '&') {
        text += '&';
        i++;
        continue;
      }
      if (key === null) {
        key = label[i + 1].toLowerCase();
        index = text.length;
      }
      continue;
    }
    text += ch;
  }
  return { text, key, index };
}

/** Remove hidden items and duplicate / leading / trailing separators. */
export function visibleItems(items: MenuItem[]): MenuItem[] {
  const out: MenuItem[] = [];
  for (const it of items) {
    if (it.hidden) continue;
    if (it.separator) {
      if (!out.length || out[out.length - 1].separator) continue;
    }
    out.push(it);
  }
  while (out.length && out[out.length - 1].separator) out.pop();
  return out;
}

const open = (kind: Parameters<typeof openWindow>[0], props?: Record<string, any>) => () => {
  openWindow(kind, props ?? {});
};

/** Build the menu bar from the current state. */
export function buildMenus(ctx: MenuContext): TopMenu[] {
  const h = ctx.household;
  // Household-only items are disabled when no household is open.
  const c = (it: MenuItem): MenuItem => (h ? it : { ...it, disabled: true });
  const view = useView.getState();
  const ref = h ? { id: h.id, name: h.name, years: h.years } : null;
  const years = [...(h?.years ?? [])].sort((a, b) => b.year - a.year);
  const current = years.find((y) => y.year === ctx.year);
  // The current year when it has steps (a year of last year's numbers has none).
  const stepYear = current && hasSteps(current.kind) ? current : undefined;
  // A step of the current year (the menus of the year's steps).
  const step = (id: StepId, label: string): MenuItem => {
    const s = stepDef(id);
    return c({ label, shortcut: `Alt+${s.num}`, disabled: !h || !stepYear, action: () => stepYear && openYear(stepYear.year, id) });
  };

  const recentItems: MenuItem[] = ctx.recent.length
    ? ctx.recent.map((r, i) => ({
        label: `&${i + 1} ${r.name.replace(/&/g, '&&')}`,
        checked: r.id === h?.id,
        action: () => void switchHousehold(r.id),
      }))
    : [{ label: '(no previous households)', disabled: true }];

  const file: TopMenu = {
    label: '&File',
    items: [
      { label: '&New Household...', action: open('newHousehold') },
      { label: '&Open or Restore...', action: open('openRestore') },
      { label: 'Open Pre&vious Household', submenu: recentItems },
      c({ label: '&Close Household', action: () => void requestCloseHousehold() }),
      SEP,
      // saves "<name> <date>.sxt" where you choose (final screen design, section 10)
      c({ label: '&Back Up Now...', action: () => h && void backUpNow(h.id, h.name) }),
      c({ label: 'Bac&kups...', action: () => h && openWindow('backups', { hid: h.id, name: h.name }) }),
      SEP,
      c({ label: 'Household &Information...', action: () => h && openWindow('householdInfo', { hid: h.id }) }),
      c({ label: 'Make a Co&py...', action: () => ref && void makeCopy(ref) }),
      c({ label: 'Add a &Year...', action: () => h && openWindow('addYear', { hid: h.id }) }),
      SEP,
      c({
        label: stepYear?.kind === 'planning' ? 'Plannin&g Report' : 'Print and &File',
        shortcut: 'Ctrl+P',
        disabled: !h || !stepYear,
        action: () => stepYear && openYear(stepYear.year, 'print'),
      }),
      SEP,
      c({ label: 'D&elete Household...', action: () => ref && void deleteHouseholdFile(ref) }),
      SEP,
      { label: 'Switch to SerieX Book&s...', action: () => void switchToApp('books') },
      { label: 'Switch to SerieX Pay&roll...', action: () => void switchToApp('payroll') },
      SEP,
      { label: '&Preferences...', action: open('preferences') },
    ],
  };

  const edit: TopMenu = {
    label: '&Edit',
    items: [
      c({ label: '&Undo', shortcut: 'Ctrl+Z', disabled: !ctx.year || yearHistory(ctx.year).cursor === 0 || useHistory.getState().busy, action: () => ctx.year && void travelHistory(ctx.year, 'undo', invalidateAll) }),
      c({ label: '&Redo', shortcut: 'Ctrl+Y', disabled: !ctx.year || yearHistory(ctx.year).cursor >= yearHistory(ctx.year).entries.length || useHistory.getState().busy, action: () => ctx.year && void travelHistory(ctx.year, 'redo', invalidateAll) }),
      c({ label: 'Change &History...', action: () => ctx.year && openWindow('changeHistory', {year:ctx.year}) }),
      SEP,
      c({ label: '&Find...', shortcut: 'Ctrl+F', action: focusGlobalSearch }),
    ],
  };

  const viewMenu: TopMenu = {
    label: '&View',
    items: [
      { label: 'Text &Size', submenu: [
        { label: '&Normal', radio: true, checked: view.textSize === 'normal', action: () => view.setTextSize('normal') },
        { label: '&Large', radio: true, checked: view.textSize === 'large', action: () => view.setTextSize('large') },
      ] },
      { label: 'Trace &Colors', checked: view.traceColors, action: () => view.setTraceColors(!view.traceColors) },
      SEP,
      {
        label: 'Open &Window List',
        checked: ctx.iconBar === 'left' && ctx.iconBarTab === 'windows',
        action: () => {
          if (ctx.iconBar === 'left' && ctx.iconBarTab === 'windows') view.setIconBarTab('shortcuts');
          else {
            view.setIconBar('left');
            view.setNavCollapsed(false);
            view.setIconBarTab('windows');
          }
        },
      },
      SEP,
      // Workspace: Tabs (default, windowMode 'one') or Floating windows (classic MDI, 'multiple').
      { label: '&Tabs', radio: true, checked: ctx.windowMode === 'one', action: () => view.setWindowMode('one') },
      { label: '&Floating Windows', radio: true, checked: ctx.windowMode === 'multiple', action: () => view.setWindowMode('multiple') },
      SEP,
      { label: '&Left Navigation', radio: true, checked: ctx.iconBar === 'left', action: () => view.setIconBar('left') },
      { label: '&Hide Navigation', radio: true, checked: ctx.iconBar === 'hidden', action: () => view.setIconBar('hidden') },
      SEP,
      {
        label: '&Collapse Navigation to Icons',
        checked: !!ctx.navCollapsed,
        disabled: ctx.iconBar !== 'left',
        action: () => view.setNavCollapsed(!ctx.navCollapsed),
      },
    ],
  };

  // The year's steps, under the menus of what they hold (final screen design, section 2.3).
  const documents: TopMenu = {
    label: '&Documents',
    items: [
      step('documents', '&Documents'),
      c({ label: '&Add a document...', shortcut: 'Alt+A', disabled: !stepYear, action:()=>{if(stepYear){openYear(stepYear.year,'documents');setTimeout(()=>window.dispatchEvent(new CustomEvent('sxt:add-document',{detail:{year:stepYear.year}})),250);}} }),
      c({ label: 'Bring &In', disabled: !stepYear, submenu: [
        { label: 'W-2 from SerieX &Payroll...', action:()=>stepYear && openWindow('bringIn',{year:stepYear.year,app:'payroll'}) },
        { label: 'Business profit from SerieX &Books...', action:()=>stepYear && openWindow('bringIn',{year:stepYear.year,app:'books'}) },
      ] }),
      step('details', 'D&etails'),
      SEP,
      c({ label: '&People and Dependents', action: open('people') }),
    ],
  };

  const returnMenu: TopMenu = {
    label: '&Return',
    items: [
      step('return', '&Return'),
      c({ label: '&Findings', shortcut: 'F8', disabled: !stepYear, action: () => { if (stepYear) { openYear(stepYear.year, 'return'); setTimeout(() => window.dispatchEvent(new CustomEvent('sxt:findings',{detail:{year:stepYear.year}})),250); } } }),
      SEP,
      c({
        label: '&Switch Year',
        disabled: !h || !years.length,
        submenu: years.map((y) => ({
          label: yearTitle(y.year, y.kind),
          checked: y.year === ctx.year,
          radio: true,
          action: () => openYear(y.year),
        })),
      }),
      c({ label: '&Add a Year...', action: () => h && openWindow('addYear', { hid: h.id }) }),
      c({ label: '&Home', action: open('home') }),
    ],
  };

  const plan: TopMenu = {
    label: '&Plan',
    items: [
      step('plan', '&Strategies'),
      ...([['tools','Strategy &tools'],['guide','Technique &guide'],['optimizer','&Find the best plan...'],['compare','&Compare plans'],['twoYears','&Two years'],['income','Where your &income sits'],['next','Your next $1,000']] as const).map(([id,label]) => c({label, disabled:!stepYear, action:()=>{if(stepYear){openYear(stepYear.year,'plan');setTimeout(()=>window.dispatchEvent(new CustomEvent('sxt:plan-view',{detail:{year:stepYear.year,view:id}})),250);}}})),
      SEP,
      step('print', stepYear?.kind === 'planning' ? 'Plannin&g Report' : 'Print and &File'),
    ],
  };

  const tabsMode = ctx.windowMode === 'one';
  // Tabs workspace: the list follows the tab order; floating: the opening order.
  const docWindows = tabsMode ? [...ctx.windows] : [...ctx.windows].sort((a, b) => Number(a.id.slice(1)) - Number(b.id.slice(1)));
  const activeDoc = ctx.windows.find((w) => w.id === ctx.activeId && !w.modal);
  // Tiling or cascading from the Tabs workspace switches to Floating windows first.
  const floating = (fn: () => void) => () => {
    if (useView.getState().windowMode === 'one') view.setWindowMode('multiple');
    fn();
  };
  const windowMenu: TopMenu = {
    label: 'W&indow',
    items: [
      { label: 'Arrange &Icons', disabled: tabsMode || !ctx.windows.some((w) => w.minimized), action: arrangeIcons },
      { label: 'Close &All', disabled: !ctx.windows.length, action: () => void closeAllWindows() },
      { label: 'Close &Others', disabled: !activeDoc || ctx.windows.filter((w) => !w.modal).length < 2, action: () => activeDoc && void closeOtherWindows(activeDoc.id) },
      SEP,
      { label: 'Tile &Vertically', disabled: !ctx.windows.length, action: floating(() => tileWindows('vertical')) },
      { label: 'Tile &Horizontally', disabled: !ctx.windows.length, action: floating(() => tileWindows('horizontal')) },
      { label: '&Cascade', disabled: !ctx.windows.length, action: floating(cascadeWindows) },
      SEP,
      ...docWindows.map((w, i) => ({
        label: `${i < 9 ? `&${i + 1} ` : ''}${w.title.replace(/&/g, '&&')}`,
        checked: w.id === ctx.activeId,
        action: () => focusWindow(w.id),
      })),
    ],
  };

  const help: TopMenu = {
    label: '&Help',
    items: [
      { label: 'SerieX Tax &Help', shortcut: 'F1', action: open('about', { help: true }) },
      { label: '&Words and Meanings', action: open('words') },
      { label: '&Tax Tables and Sources', action: open('taxTables') },
      { label: '&Keyboard Shortcuts', action: open('about', { help: true, page: 'keys' }) },
      { label: '&Not Tax Advice', action: () => void msgBox({ title: 'Not tax advice', message: NOT_ADVICE_NOTICE, icon: 'info', width: 460 }) },
      SEP,
      { label: '&About SerieX Tax...', action: open('about') },
    ],
  };

  return [file, edit, viewMenu, documents, returnMenu, plan, windowMenu, help];
}

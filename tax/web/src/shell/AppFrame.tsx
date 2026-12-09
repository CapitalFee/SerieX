// Application frame (same design as SerieX Books and Payroll): dark top bar (app mark, apps,
// household and year switchers, global search, help) over the dark-slate left navigation; to its
// right the menu bar, the workspace tab strip (Tabs workspace), the work area and the footer with the
// not-tax-advice notice, the dated sources of the current year and the save state.
// `children` is shown on the empty work area (the start screen).
import { useEffect, useMemo, useState, type ReactNode } from 'react';
import { CalendarDays, House, LayoutGrid, Table2 } from 'lucide-react';
import { useSession, getRecentHouseholds, onRecentHouseholdsChange, openYear } from '@/state/session';
import { yearTitle } from '@/state/taxYears';
import { useView } from '@/state/view';
import { useWindowStore, minimizeWindow, restoreWindow, closeWindow, getTopModal, flashWindow, openWindow } from '@/windows/windowStore';
import { TopBar } from './TopBar';
import { MenuBar } from './MenuBar';
import { buildMenus } from './menus';
import { IconBar } from './IconBar';
import { TabStrip } from './TabStrip';
import { Desktop } from './Desktop';
import { Footer } from './Footer';
import { useGlobalShortcuts } from './shortcuts';
import { GlyphClose, GlyphMin, GlyphRestore } from './glyphs';
import { useHistory } from '@/state/history';

/** Parts of the frame that a modal dialog blocks (a click there flashes the dialog). */
const BLOCKED_AREAS = '.sx-appbar, .sx-nav, .sx-wtabs, .sx-topbar, .sxt-footer';

export function AppFrame({ children }: { children?: ReactNode }) {
  const textSize = useView(s => s.textSize);
  const traceColors = useView(s => s.traceColors);
  const iconBar = useView((s) => s.iconBar);
  const tabsMode = useView((s) => s.windowMode === 'one');
  const modalOpen = useWindowStore((s) => s.windows.some((w) => w.modal));
  const hasHousehold = useSession((s) => !!s.householdId);
  const opening = useSession((s) => s.opening);
  const docCount = useWindowStore((s) => s.windows.filter((w) => !w.modal).length);
  const noDocs = docCount === 0;
  const menus = useMenus();
  useGlobalShortcuts();

  return (
    <div
      className={`sx-frame${modalOpen ? ' sx-modal-open' : ''}${textSize === 'large' ? ' sxt-text-large' : ''}${!traceColors ? ' sxt-no-trace' : ''}`}
      onPointerDownCapture={(e) => {
        const top = getTopModal();
        if (!top) return;
        const t = e.target as Element | null;
        if (t && t.closest(BLOCKED_AREAS)) {
          e.preventDefault();
          e.stopPropagation();
          flashWindow(top.id);
        }
      }}
    >
      <a className="sxt-skip-link" href="#sxt-active-content" onClick={e => { e.preventDefault(); Array.from(document.querySelectorAll<HTMLElement>('[role="tabpanel"][id^="sxt-content-"]')).find(el => el.offsetParent !== null)?.focus(); }}>Skip to step content</a>
      <TopBar />
      <div className="sx-main">
        {iconBar === 'left' && <IconBar />}
        <div className="sx-workcol">
          <MenuBar menus={menus} right={tabsMode ? null : <MdiControls />} disabled={modalOpen} />
          {/* SerieX Tax shows the tab strip only while two or more windows are open (final screen design 2.1) */}
          {tabsMode && hasHousehold && docCount >= 2 && <TabStrip />}
          <div className="sx-body">
            <Desktop>
              {children}
              {hasHousehold && !opening && noDocs && <EmptyWorkspace />}
            </Desktop>
          </div>
          {hasHousehold && <Footer />}
        </div>
      </div>
    </div>
  );
}

/** Builds the menus from the state they depend on (not rebuilt while dragging windows). */
function useMenus() {
  const historyVersion = useHistory(s => s.version);
  const historyBusy = useHistory(s => s.busy);
  const textSize = useView(s => s.textSize);
  const traceColors = useView(s => s.traceColors);
  const household = useSession((s) => s.household);
  const year = useSession((s) => s.year);
  const iconBar = useView((s) => s.iconBar);
  const windowMode = useView((s) => s.windowMode);
  const iconBarTab = useView((s) => s.iconBarTab);
  const navCollapsed = useView((s) => s.navCollapsed);
  const activeId = useWindowStore((s) => s.activeId);
  // Only what the menus show of the windows (titles, dirty, minimized, tab order).
  const winKey = useWindowStore((s) => s.windows.map((w) => `${w.id}|${w.title}|${w.dirty ? 1 : 0}|${w.minimized ? 1 : 0}`).join('\n'));
  const [recentVer, setRecentVer] = useState(0);
  useEffect(() => onRecentHouseholdsChange(() => setRecentVer((v) => v + 1)), []);

  return useMemo(
    () =>
      buildMenus({
        household,
        recent: getRecentHouseholds(),
        year,
        windows: useWindowStore.getState().windows,
        activeId,
        iconBar,
        windowMode,
        iconBarTab,
        navCollapsed,
      }),
    // eslint-disable-next-line react-hooks/exhaustive-deps
    [household, year, iconBar, windowMode, iconBarTab, navCollapsed, activeId, winKey, recentVer, historyVersion, historyBusy, textSize, traceColors],
  );
}

/** Buttons of the maximized floating window, at the right end of the menu bar. */
function MdiControls() {
  const id = useWindowStore((s) => {
    let top: { id: string; z: number } | null = null;
    for (const w of s.windows) if (!w.modal && w.maximized && !w.minimized && (!top || w.z > top.z)) top = w;
    return top?.id ?? null;
  });
  if (!id) return null;
  return (
    <div className="sx-mdi-controls">
      <button type="button" className="sx-wbtn" title="Minimize" tabIndex={-1} onClick={() => minimizeWindow(id)}>
        <GlyphMin />
      </button>
      <button type="button" className="sx-wbtn" title="Restore Down" tabIndex={-1} onClick={() => restoreWindow(id)}>
        <GlyphRestore />
      </button>
      <button type="button" className="sx-wbtn sx-wbtn-close" title="Close" tabIndex={-1} onClick={() => void closeWindow(id)}>
        <GlyphClose />
      </button>
    </div>
  );
}

/** Shown when a household is open but no window is: explains where to start. */
function EmptyWorkspace() {
  const year = useSession((s) => s.year);
  const kind = useSession((s) => s.household?.years.find((y) => y.year === s.year)?.kind);
  return (
    <div className="sx-ws-empty" data-empty-workspace="">
      <div className="sx-ws-empty-card">
        <div className="sx-ws-empty-icon">
          <LayoutGrid size={24} strokeWidth={1.8} />
        </div>
        <h2>Nothing is open right now</h2>
        <p>
          Pick a place to start: Home shows your household and its years; each year has five steps, from Documents to Print and file. Press{' '}
          <kbd>Ctrl</kbd>+<kbd>K</kbd> to search for a year, a step or a command.
        </p>
        <div className="sx-ws-empty-actions">
          <button type="button" className="sx-shell-btn sx-primary" onClick={() => openWindow('home')}>
            <House size={15} />
            Home
          </button>
          {year && (
            <button type="button" className="sx-shell-btn" onClick={() => openYear(year)}>
              <CalendarDays size={15} />
              {yearTitle(year, kind)}
            </button>
          )}
          <button type="button" className="sx-shell-btn" onClick={() => openWindow('taxTables')}>
            <Table2 size={15} />
            Tax tables and sources
          </button>
        </div>
      </div>
    </div>
  );
}

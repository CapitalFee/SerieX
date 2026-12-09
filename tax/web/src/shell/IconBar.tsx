// Left navigation (same design as SerieX Books and Payroll): Home; Years (the household's tax
// years, the current one marked); Household (people, household information, backups); Reference
// (tax tables and sources, words and meanings). Collapsible groups, a collapse-to-icons toggle
// (flyouts show the entries) and three tabs at the bottom (final screen design 2.1): Shortcuts (the
// grouped navigation), Findings (where Payroll has Taxes Due) and Open windows.
import { useMemo, useRef, useState, type ReactNode } from 'react';
import { useShallow } from 'zustand/react/shallow';
import { ChevronDown, AppWindow, ListChecks, Compass, X } from 'lucide-react';
import { openYear, useSession } from '@/state/session';
import { useYearBox, useYearResult } from '@/api/engineHooks';
import { useView, type IconBarTab } from '@/state/view';
import { useWindowStore, focusWindow, closeWindow, type WinState } from '@/windows/windowStore';
import { buildNav, entryMatches, type NavGroup } from './navItems';
import { Popover } from './Popover';
import { kindIcon } from './kindIcons';

/** Active window (kind + props only, so moving windows does not re-render the navigation). */
function useActiveWindow(): WinState | null {
  const a = useWindowStore(
    useShallow((s) => {
      const w = s.windows.find((v) => v.id === s.activeId);
      return { id: w?.id ?? '', kind: w?.kind ?? null, props: w?.props ?? null };
    }),
  );
  return a.kind ? ({ id: a.id, kind: a.kind, props: a.props ?? {} } as WinState) : null;
}

function groupHasActive(g: NavGroup, w: WinState | null): boolean {
  if (!w) return false;
  if (g.kinds?.includes(w.kind)) return true;
  return g.entries.some((e) => entryMatches(e, w));
}

/** The panels of the bottom tabs (Shortcuts is the grouped navigation itself). */
type PanelTab = Exclude<IconBarTab, 'shortcuts'>;
const PANEL_TITLES: Record<PanelTab, string> = { findings: 'Findings', windows: 'Open windows' };

export function IconBar() {
  const year = useSession(s => s.year);
  const box = useYearBox(year);
  const collapsed = useView((s) => s.navCollapsed);
  const tab = useView((s) => s.iconBarTab);
  const setTab = useView((s) => s.setIconBarTab);
  const hasHousehold = useSession((s) => !!s.householdId);
  const windowCount = useWindowStore((s) => s.windows.filter((w) => !w.modal).length);
  const [flyout, setFlyout] = useState<{ tab: PanelTab; anchor: HTMLElement } | null>(null);
  const panelTab: PanelTab | null = tab === 'findings' || tab === 'windows' ? tab : null;
  const showPanel = !collapsed && panelTab;
  const iconSize = collapsed ? 19 : 17;
  // the tab that looks selected: in the collapsed bar, the one whose flyout is open
  const selectedTab: IconBarTab = collapsed ? (flyout?.tab ?? 'shortcuts') : (panelTab ?? 'shortcuts');

  const pickTab = (t: IconBarTab, el: HTMLElement) => {
    if (collapsed) {
      setFlyout((f) => (t === 'shortcuts' || (f && f.tab === t) ? null : { tab: t, anchor: el }));
      return;
    }
    setTab(t === 'shortcuts' || tab === t ? 'shortcuts' : t);
  };

  return (
    <aside className={`sx-nav sx-dimmable${collapsed ? ' sx-nav-collapsed' : ''}`} aria-label="Navigation">
      {showPanel ? (
        <>
          <div className="sx-nav-panelhead">
            <span>{PANEL_TITLES[panelTab]}</span>
            <button type="button" className="sx-nav-iconbtn" title="Back to navigation" onClick={() => setTab('shortcuts')}>
              <X size={15} />
            </button>
          </div>
          <div className="sx-nav-scroll">{panelTab === 'findings' ? <FindingsPanel dark hasHousehold={hasHousehold} /> : <WindowsPanel dark />}</div>
        </>
      ) : (
        <div className="sx-nav-scroll sxt-nav-scroll">
          <NavGroups collapsed={collapsed} disabled={!hasHousehold} />
        </div>
      )}
      <div className="sx-nav-bottom">
        <button
          type="button"
          className={`sx-nav-tab${selectedTab === 'shortcuts' ? ' sx-selected' : ''}`}
          title="Shortcuts"
          aria-pressed={selectedTab === 'shortcuts'}
          data-ib-tab="shortcuts"
          onClick={(e) => pickTab('shortcuts', e.currentTarget)}
        >
          <Compass size={iconSize} strokeWidth={1.9} />
          {!collapsed && <span>Shortcuts</span>}
        </button>
        <button
          type="button"
          className={`sx-nav-tab${selectedTab === 'findings' ? ' sx-selected' : ''}`}
          title="Findings"
          aria-pressed={selectedTab === 'findings'}
          data-ib-tab="findings"
          onClick={(e) => pickTab('findings', e.currentTarget)}
        >
          <ListChecks size={iconSize} strokeWidth={1.9} />
          {!collapsed && <span>Findings {box.data?.counts.open ?? ''}</span>}
        </button>
        <button
          type="button"
          className={`sx-nav-tab${selectedTab === 'windows' ? ' sx-selected' : ''}`}
          title="Open windows"
          aria-pressed={selectedTab === 'windows'}
          data-ib-tab="windows"
          onClick={(e) => pickTab('windows', e.currentTarget)}
        >
          <AppWindow size={iconSize} strokeWidth={1.9} />
          {!collapsed && <span>Open windows</span>}
          {windowCount > 0 && <span className="sx-nav-count">{windowCount}</span>}
        </button>
      </div>
      {collapsed && flyout && (
        <Popover anchor={() => flyout.anchor} placement="right-start" gap={8} onClose={() => setFlyout(null)} className="sx-flyout">
          <div className="sx-pop-title">{PANEL_TITLES[flyout.tab]}</div>
          <div className="sx-pop-list" style={{ padding: 0, minWidth: 280 }}>
            {flyout.tab === 'findings' ? <FindingsPanel hasHousehold={hasHousehold} /> : <WindowsPanel onPick={() => setFlyout(null)} />}
          </div>
        </Popover>
      )}
    </aside>
  );
}

/**
 * Findings of the open household: things to fix, waiting for, to check, not covered, ways to save
 * and notes (final screen design, section 5). They come from the calculator, which is not
 * connected to the screens yet, so the panel says what will appear here.
 */
function FindingsPanel({ dark, hasHousehold }: { dark?: boolean; hasHousehold: boolean }) {
  const year = useSession(s => s.year);
  const result = useYearResult(hasHousehold ? year : null);
  const open = result.data?.findings.filter(f => !f.decision) ?? [];
  return (
    <div className={dark ? 'sx-nav-empty sxt-nav-findings' : 'sx-gsearch-msg sxt-pop-findings'} data-findings-panel="">
      {!hasHousehold ? 'Open a household to see its findings.' : result.isLoading ? 'Reading findings…' : result.error ? (result.error as Error).message : !open.length ? 'Nothing needs checking right now.' : <><p>{result.data?.counts.words}</p>{open.map(f=><button className="sxt-nav-finding" type="button" key={f.id} onClick={()=>{if(year){openYear(year,'return');setTimeout(()=>window.dispatchEvent(new CustomEvent('sxt:findings',{detail:{year,finding:f.id}})),250);}}}><b>{f.kind==='notCovered'?'Not covered':f.kind.charAt(0).toUpperCase()+f.kind.slice(1)}</b><span>{f.title}</span>{f.atStake!==undefined&&<small>Up to ${f.atStake.toLocaleString('en-US')} at stake</small>}</button>)}</>}
    </div>
  );
}

/** The grouped navigation (expanded: collapsible groups; collapsed: icons with flyouts). */
function NavGroups({ collapsed, disabled }: { collapsed: boolean; disabled: boolean }) {
  const navGroups = useView((s) => s.navGroups);
  const setGroupOpen = useView((s) => s.setNavGroupOpen);
  const household = useSession((s) => s.household);
  const year = useSession((s) => s.year);
  const active = useActiveWindow();
  const groups = useMemo(() => buildNav(household), [household]);
  const [fly, setFly] = useState<{ id: string; anchor: HTMLElement; pinned: boolean } | null>(null);
  const timer = useRef<number | undefined>(undefined);
  const isGroupOpen = (g: NavGroup) => navGroups[g.id] ?? true;

  const schedule = (fn: () => void, ms: number) => {
    window.clearTimeout(timer.current);
    timer.current = window.setTimeout(fn, ms);
  };

  if (collapsed) {
    const flyGroup = fly ? groups.find((g) => g.id === fly.id) : null;
    return (
      <>
        {groups.map((g) => {
          const selected = g.open ? groupHasActive(g, active) : false;
          const has = !g.open && groupHasActive(g, active);
          return (
            <div key={g.id} className="sx-nav-group">
              <button
                type="button"
                className={`sx-nav-head${selected ? ' sx-selected' : ''}${has ? ' sx-has-current' : ''}`}
                title={g.label}
                disabled={disabled}
                data-nav-group={g.id}
                aria-haspopup={g.open ? undefined : 'true'}
                onClick={(e) => {
                  if (g.open) {
                    setFly(null);
                    g.open();
                    return;
                  }
                  const el = e.currentTarget;
                  setFly((f) => (f && f.id === g.id && f.pinned ? null : { id: g.id, anchor: el, pinned: true }));
                }}
                onMouseEnter={(e) => {
                  if (g.open || disabled) return;
                  const el = e.currentTarget;
                  schedule(() => setFly((f) => (f && f.pinned && f.id === g.id ? f : { id: g.id, anchor: el, pinned: false })), fly ? 60 : 160);
                }}
                onMouseLeave={() => schedule(() => setFly((f) => (f && !f.pinned ? null : f)), 220)}
              >
                <g.icon size={19} strokeWidth={1.9} />
              </button>
            </div>
          );
        })}
        {fly && flyGroup && (
          <Popover
            key={fly.id}
            anchor={() => fly.anchor}
            placement="right-start"
            gap={6}
            className="sx-flyout"
            onClose={() => setFly(null)}
            onMouseEnter={() => window.clearTimeout(timer.current)}
            onMouseLeave={() => schedule(() => setFly((f) => (f && !f.pinned ? null : f)), 220)}
          >
            <div className="sx-pop-title">{flyGroup.label}</div>
            {flyGroup.entries.map((e) => (
              <button
                key={e.id}
                type="button"
                className={`sx-pop-item${entryMatches(e, active) ? ' sx-checked' : ''}`}
                data-nav-entry={e.id}
                onClick={() => {
                  setFly(null);
                  e.open();
                }}
              >
                <span className="sx-pop-item-text">{e.label}</span>
                {e.year !== undefined && e.year === year && <span className="sx-pop-item-note">current</span>}
              </button>
            ))}
            {!flyGroup.entries.length && <div className="sx-gsearch-msg">Nothing here yet.</div>}
          </Popover>
        )}
      </>
    );
  }

  return (
    <>
      {groups.map((g) => {
        if (g.open) {
          const selected = groupHasActive(g, active);
          return (
            <div key={g.id} className="sx-nav-group">
              <button type="button" className={`sx-nav-head${selected ? ' sx-selected' : ''}`} disabled={disabled} data-nav-group={g.id} onClick={g.open}>
                <g.icon size={17} strokeWidth={1.9} />
                <span className="sx-nav-head-label">{g.label}</span>
              </button>
            </div>
          );
        }
        const isOpen = isGroupOpen(g);
        const has = groupHasActive(g, active);
        return (
          <div key={g.id} className={`sx-nav-group${isOpen ? '' : ' sx-closed'}`}>
            <button
              type="button"
              className={`sx-nav-head${has ? ' sx-has-current' : ''}${!isOpen && has ? ' sx-selected' : ''}`}
              aria-expanded={isOpen}
              disabled={disabled}
              data-nav-group={g.id}
              onClick={() => setGroupOpen(g.id, !isOpen)}
            >
              <g.icon size={17} strokeWidth={1.9} />
              <span className="sx-nav-head-label">{g.label}</span>
              <ChevronDown size={14} className="sx-nav-chev" />
            </button>
            {isOpen && (
              <div className="sx-nav-entries" role="group" aria-label={g.label}>
                {g.entries.map((e) => (
                  <button
                    key={e.id}
                    type="button"
                    className={`sx-nav-entry${entryMatches(e, active) ? ' sx-selected' : ''}`}
                    disabled={disabled}
                    data-nav-entry={e.id}
                    title={e.year !== undefined && e.year === year ? `${e.label} (the current year)` : e.label}
                    onClick={e.open}
                  >
                    <span>{e.label}</span>
                    {e.year !== undefined && e.year === year && <span className="sxt-nav-current" aria-label="current year" />}
                  </button>
                ))}
                {!g.entries.length && !disabled && <div className="sx-nav-empty sxt-nav-none">None yet</div>}
              </div>
            )}
          </div>
        );
      })}
    </>
  );
}

/** Rows of a navigation panel: dark (in the navigation) or light (in a flyout). */
function PanelRow({
  dark,
  selected,
  title,
  onClick,
  children,
  dataAttr,
}: {
  dark?: boolean;
  selected?: boolean;
  title?: string;
  onClick(): void;
  children: ReactNode;
  dataAttr?: Record<string, string>;
}) {
  return (
    <div
      className={dark ? `sx-nav-row${selected ? ' sx-selected' : ''}` : `sx-pop-item${selected ? ' sx-checked' : ''}`}
      title={title}
      role="button"
      tabIndex={0}
      onClick={onClick}
      onKeyDown={(e) => {
        if (e.key === 'Enter' || e.key === ' ') {
          e.preventDefault();
          onClick();
        }
      }}
      {...dataAttr}
    >
      {children}
    </div>
  );
}

/** Open windows, in tab order (click focuses, x closes). */
function WindowsPanel({ dark, onPick }: { dark?: boolean; onPick?: () => void }) {
  const rows = useWindowStore(useShallow((s) => s.windows.map((w) => `${w.id}\u0001${w.title}\u0001${w.minimized ? 1 : 0}\u0001${w.dirty ? 1 : 0}\u0001${w.kind}`)));
  const activeId = useWindowStore((s) => s.activeId);
  if (!rows.length) return dark ? <div className="sx-nav-empty">No windows are open.</div> : <div className="sx-gsearch-msg">No windows are open.</div>;
  return (
    <div>
      {rows.map((r) => {
        const [id, title, min, dirty, kind] = r.split('\u0001');
        const Icon = kindIcon(kind as WinState['kind']);
        return (
          <PanelRow
            key={id}
            dark={dark}
            selected={id === activeId}
            title={title}
            dataAttr={{ 'data-open-window': id }}
            onClick={() => {
              onPick?.();
              focusWindow(id);
            }}
          >
            <Icon size={14} strokeWidth={1.9} style={{ flex: 'none', opacity: 0.8 }} />
            <span className={dark ? 'sx-nav-row-text' : 'sx-pop-item-text'}>{title}</span>
            {dirty === '1' && <span className="sx-nav-row-dot" title="Unsaved changes" />}
            {min === '1' && <span className={dark ? 'sx-nav-row-note' : 'sx-pop-item-note'}>min</span>}
            <button
              type="button"
              className={dark ? 'sx-nav-iconbtn' : 'sx-pop-close'}
              title="Close"
              tabIndex={-1}
              onClick={(e) => {
                e.stopPropagation();
                void closeWindow(id);
              }}
            >
              <X size={13} />
            </button>
          </PanelRow>
        );
      })}
    </div>
  );
}

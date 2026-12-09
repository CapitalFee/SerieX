// Top bar (same design as SerieX Books and Payroll): app mark + "SerieX Tax", app switcher,
// household switcher, year switcher, global search and help. SerieX Tax has no sign-in, so there is
// no user menu. The browser tab title is kept by the session ("<Household> - SerieX Tax").
import { useEffect, useRef, useState } from 'react';
import { Archive, CalendarDays, CalendarPlus, Check, ChevronDown, CircleHelp, DoorClosed, FolderOpen, House, Info, Menu, Save } from 'lucide-react';
import { useYearBundles, useYears } from '@/api/hooks';
import { useSession, APP_NAME, getRecentHouseholds, onRecentHouseholdsChange, switchHousehold, requestCloseHousehold, setBrowserTitle, openYear } from '@/state/session';
import { yearStateWords, yearStatus, yearTitle } from '@/state/taxYears';
import { useView } from '@/state/view';
import { openWindow } from '@/windows/windowStore';
import { backUpNow } from '@/modules/households/actions';
import { AppIcon } from './glyphs';
import { GlobalSearch } from './GlobalSearch';
import { Popover, arrowFocus } from './Popover';
import { AppSwitcher } from './AppSwitcher';

export function TopBar() {
  const iconBar = useView((s) => s.iconBar);
  const collapsed = useView((s) => s.navCollapsed);
  const setCollapsed = useView((s) => s.setNavCollapsed);
  const hasHousehold = useSession((s) => !!s.householdId);
  const name = useSession((s) => s.household?.name || s.householdId || '');

  useEffect(() => {
    setBrowserTitle(name || null);
  }, [name]);

  const navLeft = iconBar === 'left';
  const brandCls = !navLeft ? ' sx-auto' : collapsed ? ' sx-narrow' : '';
  return (
    <header className="sx-appbar sx-dimmable" aria-label="Application bar">
      <div className={`sx-appbar-brand${brandCls}`}>
        {navLeft && (
          <button
            type="button"
            className="sx-appbar-btn sx-appbar-icon"
            title={collapsed ? 'Expand the navigation' : 'Collapse the navigation to icons'}
            aria-label={collapsed ? 'Expand the navigation' : 'Collapse the navigation'}
            aria-pressed={collapsed}
            data-nav-collapse=""
            onClick={() => setCollapsed(!collapsed)}
          >
            <Menu size={19} strokeWidth={2} />
          </button>
        )}
        {!(navLeft && collapsed) && (
          <span className="sx-brand" title={APP_NAME}>
            <AppIcon size={26} />
            <span className="sx-brand-name">
              SerieX <span>Tax</span>
            </span>
          </span>
        )}
      </div>
      <AppSwitcher />
      <HouseholdSwitcher />
      {hasHousehold && <YearSwitcher />}
      <div className="sx-appbar-center">
        <GlobalSearch />
      </div>
      <div className="sx-appbar-right">
        <button type="button" className="sx-appbar-btn sx-appbar-icon" title="Help (F1)" aria-label="Help" onClick={() => openWindow('about', { help: true })}>
          <CircleHelp size={18} strokeWidth={1.9} />
        </button>
      </div>
    </header>
  );
}

/** Household name button; its menu switches to a recent household, opens the start screen or acts on the open household. */
function HouseholdSwitcher() {
  const householdId = useSession((s) => s.householdId);
  const name = useSession((s) => s.household?.name || s.householdId || '');
  const [open, setOpen] = useState(false);
  const [, setVer] = useState(0);
  const btn = useRef<HTMLButtonElement>(null);
  const list = useRef<HTMLDivElement>(null);
  useEffect(() => onRecentHouseholdsChange(() => setVer((v) => v + 1)), []);
  const recent = getRecentHouseholds();
  const run = (fn: () => void) => {
    setOpen(false);
    window.setTimeout(fn, 0);
  };
  return (
    <>
      <button
        ref={btn}
        type="button"
        className={`sx-appbar-btn sx-appbar-company${open ? ' sx-on' : ''}`}
        title={householdId ? `${name} - switch household` : 'Open a household'}
        aria-haspopup="true"
        aria-expanded={open}
        data-household-switcher=""
        onClick={() => setOpen((o) => !o)}
      >
        <House size={16} className="sx-dim" />
        <span className="sx-appbar-company-name">{householdId ? name : 'No household open'}</span>
        <ChevronDown size={14} className="sx-dim" />
      </button>
      {open && (
        <Popover anchor={() => btn.current} placement="below-start" onClose={() => setOpen(false)} role="menu" ariaLabel="Household">
          <div ref={list} className="sx-pop-list" style={{ minWidth: 280 }} onKeyDown={(e) => arrowFocus(e, list.current, '.sx-pop-item')}>
            {recent.length > 0 && <div className="sx-pop-title">Recent households</div>}
            {recent.map((r) => (
              <button
                key={r.id}
                type="button"
                className={`sx-pop-item${r.id === householdId ? ' sx-checked' : ''}`}
                data-recent-household={r.id}
                onClick={() => run(() => void switchHousehold(r.id))}
              >
                {r.id === householdId ? <Check size={15} /> : <House size={15} />}
                <span className="sx-pop-item-text">{r.name}</span>
              </button>
            ))}
            {recent.length > 0 && <div className="sx-pop-sep" />}
            <button type="button" className="sx-pop-item" onClick={() => run(() => void requestCloseHousehold())}>
              <FolderOpen size={15} />
              <span className="sx-pop-item-text">Open or start a household...</span>
            </button>
            {householdId && (
              <>
                <div className="sx-pop-sep" />
                <button type="button" className="sx-pop-item" onClick={() => run(() => openWindow('householdInfo', { hid: householdId }))}>
                  <Info size={15} />
                  <span className="sx-pop-item-text">Household information...</span>
                </button>
                <button type="button" className="sx-pop-item" onClick={() => run(() => void backUpNow(householdId, name))}>
                  <Save size={15} />
                  <span className="sx-pop-item-text">Back up now...</span>
                </button>
                <button type="button" className="sx-pop-item" onClick={() => run(() => openWindow('backups', { hid: householdId, name }))}>
                  <Archive size={15} />
                  <span className="sx-pop-item-text">Backups...</span>
                </button>
                <button type="button" className="sx-pop-item" data-close-household="" onClick={() => run(() => void requestCloseHousehold())}>
                  <DoorClosed size={15} />
                  <span className="sx-pop-item-text">Close household</span>
                </button>
              </>
            )}
          </div>
        </Popover>
      )}
    </>
  );
}

/** Current tax year button; its menu lists the household's years with their state and adds a year. */
function YearSwitcher() {
  const householdId = useSession((s) => s.householdId);
  const year = useSession((s) => s.year);
  const summaryYears = useSession((s) => s.household?.years);
  const years = useYears();
  const [open, setOpen] = useState(false);
  const btn = useRef<HTMLButtonElement>(null);
  const list = useRef<HTMLDivElement>(null);
  const rows = [...(years.data ?? summaryYears?.map((y) => ({ ...y, status: '' })) ?? [])].sort((a, b) => b.year - a.year);
  const current = rows.find((y) => y.year === year);
  const run = (fn: () => void) => {
    setOpen(false);
    window.setTimeout(fn, 0);
  };
  return (
    <>
      <button
        ref={btn}
        type="button"
        className={`sx-appbar-btn sxt-appbar-year${open ? ' sx-on' : ''}`}
        title={current ? `${yearTitle(current.year, current.kind)} - switch year` : 'Pick a tax year'}
        aria-haspopup="true"
        aria-expanded={open}
        data-year-switcher=""
        onClick={() => setOpen((o) => !o)}
      >
        <CalendarDays size={16} className="sx-dim" />
        <span className="sxt-appbar-year-text">{year ?? 'No year'}</span>
        <ChevronDown size={14} className="sx-dim" />
      </button>
      {open && (
        <Popover anchor={() => btn.current} placement="below-start" onClose={() => setOpen(false)} role="menu" ariaLabel="Tax year">
          <div ref={list} className="sx-pop-list" style={{ minWidth: 330 }} onKeyDown={(e) => arrowFocus(e, list.current, '.sx-pop-item')}>
            <div className="sx-pop-title">Tax years of this household</div>
            {rows.length === 0 && <div className="sx-gsearch-msg">This household has no tax years yet.</div>}
            <YearRows rows={rows} year={year} onPick={(y) => run(() => openYear(y))} />
            <div className="sx-pop-sep" />
            <button type="button" className="sx-pop-item" onClick={() => run(() => householdId && openWindow('addYear', { hid: householdId }))}>
              <CalendarPlus size={15} />
              <span className="sx-pop-item-text">Add a year...</span>
            </button>
          </div>
        </Popover>
      )}
    </>
  );
}

/** The year switcher's rows: what each year is and how far it is ("return in progress · IRS draft forms"). */
function YearRows({ rows, year, onPick }: { rows: { year: number; kind: string; status: string }[]; year: number | null; onPick(year: number): void }) {
  const bundles = useYearBundles(rows.map((y) => y.year));
  return (
    <>
      {rows.map((y, i) => (
        <button
          key={y.year}
          type="button"
          className={`sx-pop-item sxt-year-item${y.year === year ? ' sx-checked' : ''}`}
          data-year={y.year}
          onClick={() => onPick(y.year)}
        >
          {y.year === year ? <Check size={15} /> : <CalendarDays size={15} />}
          <span className="sx-pop-item-text">
            <b>{y.year}</b>
            <span className="sxt-year-item-state">{yearStateWords({ ...y, status: yearStatus(y, bundles[i]?.data) })}</span>
          </span>
        </button>
      ))}
    </>
  );
}

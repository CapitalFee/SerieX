// App switcher: the "apps" button in the top bar that moves between SerieX Books, SerieX Payroll
// and SerieX Tax. Books and Payroll open at their own address in the same browser tab (a household
// is not a company, so no company is named); open windows get their usual "save changes?" question
// first. The addresses and whether each app answers come from GET /api/info.
import { useEffect, useRef, useState } from 'react';
import { Check, RefreshCw } from 'lucide-react';
import type { AppInfo } from '@/api/types';
import { getAppInfo, householdClosed, useAppInfo } from '@/api/hooks';
import { alertBox } from '@/components/dialogs';
import { useSession } from '@/state/session';
import { closeAllWindows } from '@/windows/windowStore';
import { AppIcon, BooksAppIcon, PayrollAppIcon } from './glyphs';
import { Popover, arrowFocus } from './Popover';
import '@/styles/appswitcher.css';

export type OtherApp = 'books' | 'payroll';

const APPS: Record<OtherApp, { name: string; blurb: string; url: (i: AppInfo) => string; reachable: (i: AppInfo) => boolean }> = {
  books: { name: 'SerieX Books', blurb: 'Invoices, bills, banking and reports', url: (i) => i.booksUrl, reachable: (i) => i.booksReachable },
  payroll: { name: 'SerieX Payroll', blurb: 'Paychecks, payroll taxes and employees', url: (i) => i.payrollUrl, reachable: (i) => i.payrollReachable },
};

/** The address that opens another SerieX app ("" when not configured). */
function appTarget(base: string): string {
  return base ? `${base.replace(/\/+$/, '')}/` : '';
}

/**
 * Switch to SerieX Books or SerieX Payroll in this tab. Checks that it is running, asks open
 * windows to save their changes (Cancel keeps you here), tells the server the household is closed
 * (so its automatic "on close" backup is made now) and leaves. The household stays the last one,
 * so coming back to SerieX Tax opens it again.
 */
export async function switchToApp(app: OtherApp): Promise<void> {
  const def = APPS[app];
  let info: AppInfo;
  try {
    info = await getAppInfo();
  } catch {
    await alertBox(`The SerieX Tax server did not answer, so ${def.name} could not be opened. Try again in a moment.`, 'Switch app');
    return;
  }
  const url = def.url(info);
  if (!url) {
    await alertBox(`${def.name} is not set up for this server.`, 'Switch app');
    return;
  }
  if (!def.reachable(info)) {
    await alertBox(`${def.name} is not running at ${url}.\n\nStart ${def.name}, then choose it again.`, 'Switch app');
    return;
  }
  if (!(await closeAllWindows())) return;
  // awaited: leaving the page could cancel the notice
  const hid = useSession.getState().householdId;
  if (hid) await householdClosed(hid);
  window.location.assign(appTarget(url));
}

/** Top bar button with the app list. Hidden when neither SerieX Books nor SerieX Payroll has an address. */
export function AppSwitcher() {
  const info = useAppInfo();
  const [open, setOpen] = useState(false);
  const btn = useRef<HTMLButtonElement>(null);
  const list = useRef<HTMLDivElement>(null);

  // Opening the panel puts the keyboard on its first entry so arrows, Enter and Escape work at once.
  useEffect(() => {
    if (!open) return;
    const id = requestAnimationFrame(() => list.current?.querySelector<HTMLElement>('.sx-apps-item')?.focus());
    return () => cancelAnimationFrame(id);
  }, [open]);

  if (info.data && !info.data.booksUrl && !info.data.payrollUrl) return null;
  const checking = info.isFetching && !info.data;

  const toggle = () => {
    setOpen((o) => {
      if (!o) void info.refetch();
      return !o;
    });
  };

  const other = (app: OtherApp) => {
    const def = APPS[app];
    const url = info.data ? def.url(info.data) : '';
    if (info.data && !url) return null;
    const reachable = !!info.data && def.reachable(info.data);
    return (
      <button
        key={app}
        type="button"
        role="menuitem"
        className={`sx-apps-item${reachable ? '' : ' sx-apps-off'}`}
        aria-disabled={!reachable}
        title={reachable ? `Open ${def.name} (${url})` : `${def.name} is not running at ${url}`}
        data-app={app}
        onClick={() => {
          if (!reachable) {
            void info.refetch();
            return;
          }
          // The keyboard goes back to the button first, so it is there again when a "save
          // changes?" question is cancelled or the app turns out not to be running.
          setOpen(false);
          btn.current?.focus();
          window.setTimeout(() => void switchToApp(app), 0);
        }}
      >
        <span className={`sx-apps-tile sx-apps-${app}`}>{app === 'books' ? <BooksAppIcon size={22} /> : <PayrollAppIcon size={22} />}</span>
        <span className="sx-apps-text">
          <b>{def.name}</b>
          <span>{checking ? 'Checking...' : reachable ? def.blurb : `Not running at ${url}`}</span>
        </span>
        {!reachable && !checking && (
          <span className="sx-apps-state sx-apps-retry" title="Check again">
            <RefreshCw size={14} className={info.isFetching ? 'sx-apps-spin' : ''} /> Retry
          </span>
        )}
      </button>
    );
  };

  return (
    <>
      <button
        ref={btn}
        type="button"
        className={`sx-appbar-btn sx-appbar-icon sx-apps-btn${open ? ' sx-on' : ''}`}
        title="Switch app (SerieX Books / SerieX Payroll / SerieX Tax)"
        aria-label="Switch app"
        aria-haspopup="true"
        aria-expanded={open}
        data-app-switcher=""
        onClick={toggle}
        onKeyDown={(e) => {
          if (e.key !== 'ArrowDown') return;
          e.preventDefault();
          if (!open) toggle();
          else list.current?.querySelector<HTMLElement>('.sx-apps-item')?.focus();
        }}
      >
        <AppsGlyph />
      </button>
      {open && (
        <Popover anchor={() => btn.current} placement="below-start" onClose={() => setOpen(false)} role="menu" ariaLabel="Switch app">
          <div ref={list} className="sx-pop-list sx-apps-panel" onKeyDown={(e) => arrowFocus(e, list.current, '.sx-apps-item')}>
            <div className="sx-pop-title">Switch app</div>
            {other('books')}
            {other('payroll')}
            <button
              type="button"
              role="menuitem"
              className="sx-apps-item sx-apps-current"
              aria-current="true"
              data-app="tax"
              onClick={() => {
                // Choosing the app you are in just closes the panel; the keyboard goes back to the button.
                setOpen(false);
                btn.current?.focus();
              }}
            >
              <span className="sx-apps-tile sx-apps-tax">
                <AppIcon size={22} />
              </span>
              <span className="sx-apps-text">
                <b>SerieX Tax</b>
                <span>Federal income tax returns and planning</span>
              </span>
              <span className="sx-apps-state">
                <Check size={15} /> Current
              </span>
            </button>
            {info.isError && <div className="sx-apps-foot">The other apps could not be checked: {(info.error as Error).message}</div>}
            <div className="sx-apps-foot">SerieX Tax{info.data?.version ? ` ${info.data.version}` : ''}</div>
          </div>
        </Popover>
      )}
    </>
  );
}

/** 3 x 3 dots "apps" icon. */
function AppsGlyph() {
  const dots = [];
  for (let r = 0; r < 3; r++) for (let c = 0; c < 3; c++) dots.push(<circle key={`${r}${c}`} cx={4 + c * 6} cy={4 + r * 6} r={1.9} />);
  return (
    <svg width={20} height={20} viewBox="0 0 20 20" fill="currentColor" aria-hidden="true">
      {dots}
    </svg>
  );
}

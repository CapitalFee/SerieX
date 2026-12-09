// About SerieX Tax (Help > About) and the short built-in help (Help > SerieX Tax Help, F1): how a tax
// year works step by step, the keyboard shortcuts, and the product information (version, the other
// SerieX apps, tax years, license and source code, the open household).
import { useEffect, useState } from 'react';
import { BookOpenCheck, Info, Keyboard } from 'lucide-react';
import { useAppInfo } from '@/api/hooks';
import { Badge, Button, SegmentedControl } from '@/components';
import { useOptionalWindow } from '@/windows/WindowContext';
import { useSession, openYear } from '@/state/session';
import { STEPS } from '@/state/steps';
import { NOT_ADVICE_NOTICE, PRIVACY_NOTICE, SCOPE_NOTICE } from '@/state/notices';
import { AppIcon } from '@/shell/glyphs';

export interface AboutDialogProps {
  /** Opened from Help > SerieX Tax Help (F1): start on the help pages. */
  help?: boolean;
  /** Page to show first (Help > Keyboard Shortcuts opens 'keys'). */
  page?: Page;
}

type Page = 'start' | 'keys' | 'about';

// SerieX is free software under the GNU AGPL-3.0-or-later; its source code is public.
const SOURCE_URL = 'https://github.com/CapitalFee/SerieX';
const LICENSE_URL = 'https://github.com/CapitalFee/SerieX/blob/main/LICENSE';

const KEYS: [string, string][] = [
  ['Alt+1 ... Alt+5', 'Go to step 1 to 5 of the current year (Option on a Mac)'],
  ['Ctrl+Enter', 'The main button of the year: "Next: ..." (Cmd+Enter on a Mac)'],
  ['Ctrl+K or /', 'Search years, steps, households and commands'],
  ['Ctrl+F', 'Search (same as Ctrl+K)'],
  ['Ctrl+P', 'The Print and file step of the current year'],
  ['Ctrl+Tab', 'Next window (Shift: previous)'],
  ['Ctrl+F4', 'Close the window'],
  ['Esc', 'Close a dialog or a window (a year window stays open)'],
  ['F1', 'This help'],
];

export default function AboutDialog({ help, page: firstPage }: AboutDialogProps) {
  const win = useOptionalWindow();
  const household = useSession((s) => s.household);
  const year = useSession((s) => s.year);
  const info = useAppInfo().data;
  const [page, setPage] = useState<Page>(firstPage ?? (help ? 'start' : 'about'));

  useEffect(() => {
    win?.setTitle(help ? 'SerieX Tax help' : 'About SerieX Tax');
    setPage(firstPage ?? (help ? 'start' : 'about'));
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [help, firstPage]);

  const app = (url: string | undefined, reachable: boolean | undefined) =>
    url ? (
      <>
        {url}{' '}
        <Badge tone={reachable ? 'success' : 'danger'} dot>
          {reachable ? 'Running' : 'Not reachable'}
        </Badge>
      </>
    ) : (
      'Not set up'
    );

  return (
    <div className="sxt-dlg">
      <div className="sxt-dlg-tabs">
        <SegmentedControl<Page>
          size="sm"
          value={page}
          onChange={setPage}
          aria-label="Help pages"
          options={[
            { value: 'start', label: 'How it works', icon: BookOpenCheck },
            { value: 'keys', label: 'Keyboard', icon: Keyboard },
            { value: 'about', label: 'About', icon: Info },
          ]}
        />
      </div>
      <div className="sxt-dlg-body">
        {page === 'about' && (
          <>
            <div className="sxt-about-head">
              <AppIcon size={44} />
              <div>
                <div className="sxt-about-name">SerieX Tax</div>
                <div className="sxt-muted">Version {info?.version ?? '...'}</div>
              </div>
            </div>
            <p className="sxt-intro">Prepare and plan a household&rsquo;s federal income tax return, and print the official IRS forms.</p>
            <dl className="sxt-kv">
              <dt>Tax years</dt>
              <dd>{info?.taxYears?.length ? info.taxYears.join(', ') : '...'}</dd>
              <dt>SerieX Books</dt>
              <dd>{app(info?.booksUrl, info?.booksReachable)}</dd>
              <dt>SerieX Payroll</dt>
              <dd>{app(info?.payrollUrl, info?.payrollReachable)}</dd>
              <dt>License</dt>
              <dd>
                <span title="Free software under the GNU Affero General Public License, version 3 or any later version">GNU AGPL-3.0-or-later</span>
                {' ('}
                <a className="sx-linkbtn" href={LICENSE_URL} target="_blank" rel="noopener noreferrer">
                  read the license
                </a>
                )
              </dd>
              <dt>Source code</dt>
              <dd>
                <a className="sx-linkbtn" href={SOURCE_URL} target="_blank" rel="noopener noreferrer">
                  github.com/CapitalFee/SerieX
                </a>
              </dd>
              <dt>Household</dt>
              <dd className="sxt-ellipsis" title={household ? `Household file ${household.id}.sxt` : undefined}>
                {household ? household.name : 'No household open'}
              </dd>
            </dl>
            <p className="sxt-notice">{NOT_ADVICE_NOTICE}</p>
          </>
        )}
        {page === 'start' && (
          <div className="sxt-stack">
            <p className="sxt-intro">
              Each tax year of a household has five steps, shown at the top of the year&rsquo;s window. Any step can be opened at any time, and the
              main button of a step leads to the next one. Documents and details build your return; plans let you try changes before acting.
            </p>
            <ol className="sxt-helpsteps">
              {STEPS.map((s) => (
                <li key={s.id}>
                  {household && year ? (
                    <button type="button" className="sx-linkbtn" onClick={() => void win?.close(true).then(() => openYear(year, s.id))}>
                      {s.label}
                    </button>
                  ) : (
                    <b>{s.label}</b>
                  )}
                  : {s.purpose}
                </li>
              ))}
            </ol>
            <p className="sxt-muted sxt-small">{PRIVACY_NOTICE}</p>
            <p className="sxt-muted sxt-small">{SCOPE_NOTICE}</p>
          </div>
        )}
        {page === 'keys' && (
          <table className="sxt-keys">
            <tbody>
              {KEYS.map(([k, v]) => (
                <tr key={k}>
                  <td>
                    <KeyCombo text={k} />
                  </td>
                  <td>{v}</td>
                </tr>
              ))}
            </tbody>
          </table>
        )}
      </div>
      <div className="sxt-dlg-foot">
        <span className="sxt-grow" />
        <Button variant="primary" label="Close" autoFocus onClick={() => void win?.close()} />
      </div>
    </div>
  );
}

/** "Ctrl+K or /" → <kbd>Ctrl</kbd>+<kbd>K</kbd> or <kbd>/</kbd>. */
function KeyCombo({ text }: { text: string }) {
  const parts = text.split(/\s(or|\.\.\.)\s/);
  return (
    <>
      {parts.map((a, i) =>
        i % 2 === 1 ? (
          <span key={i} className="sxt-muted">
            {' '}
            {a}{' '}
          </span>
        ) : (
          <span key={i}>
            {(a === '+' ? ['+'] : a.split('+')).map((k, j) => (
              <span key={j}>
                {j > 0 && '+'}
                <kbd className="sxt-kbd">{k}</kbd>
              </span>
            ))}
          </span>
        ),
      )}
    </>
  );
}

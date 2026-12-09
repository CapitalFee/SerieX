// Start screen (not an MDI window: App shows it on the empty work area while no household is open):
// start a new household, open or restore one, and the list of households with Open and a menu of
// the other actions (back up now, backups, rename, make a copy, add a year, delete). A file the
// server can't open gets its own row with the server's words (final screen design 3.10): a damaged
// one offers its backups, one made by a newer SerieX Tax only says to update.
import { useEffect, useMemo, useRef, useState } from 'react';
import { FolderOpen, House, MoreHorizontal, Plus, Sparkles } from 'lucide-react';
import { ApiError } from '@/api/client';
import type { HouseholdSummary } from '@/api/types';
import { queryClient, useAllBackups, useHouseholds } from '@/api/hooks';
import { createSampleHousehold } from '@/api/engineHooks';
import { Button, EmptyState, SearchBox, Spinner, msgBox, showContextMenu, type MenuItem } from '@/components';
import { fmtBytes, fmtChanged, fmtDateTimeWords } from '@/util/format';
import { AppIcon } from '@/shell/glyphs';
import { switchHousehold } from '@/state/session';
import { NOT_ADVICE_NOTICE, PRIVACY_NOTICE, SCOPE_NOTICE } from '@/state/notices';
import { openWindow } from '@/windows/windowStore';
import { backUpNow, deleteHouseholdFile, makeCopy } from './actions';
import { canDelete, fileProblem } from './fileProblem';
import { YearChips } from './YearChips';

/**
 * The actions of one household (row menu "..." and right click). `name` is the name to show, for
 * a file that can't be opened the one saved in its backups.
 */
export function householdMenu(h: HouseholdSummary, name = h.name || h.id): MenuItem[] {
  const problem = fileProblem(h);
  const backups = () => openWindow('backups', { hid: h.id, name });
  const del = () => void deleteHouseholdFile({ ...h, name });
  if (problem === 'restoring') {
    return [{ label: '&Refresh the list', onClick: () => void queryClient.invalidateQueries({ queryKey: ['households'] }) }];
  }
  // made by a newer SerieX Tax: nothing is wrong with it, so nothing here suggests replacing it
  if (problem === 'newer') {
    return [{ label: 'Bac&kups...', onClick: backups }, { separator: true }, { label: '&Delete...', onClick: del }];
  }
  // a file that can't be read can only go back to a backup or be deleted
  if (problem) {
    return [{ label: '&Restore from a backup...', onClick: backups }, { separator: true }, { label: '&Delete...', onClick: del }];
  }
  return [
    { label: '&Open', onClick: () => void switchHousehold(h.id) },
    { separator: true },
    { label: '&Back up now...', onClick: () => void backUpNow(h.id, h.name) },
    { label: 'Bac&kups...', onClick: () => openWindow('backups', { hid: h.id, name: h.name }) },
    { separator: true },
    { label: '&Rename...', onClick: () => openWindow('householdInfo', { hid: h.id }) },
    { label: 'Make a &copy...', onClick: () => void makeCopy(h) },
    { label: '&Add a year...', onClick: () => openWindow('addYear', { hid: h.id }) },
    { separator: true },
    { label: '&Delete...', onClick: () => void deleteHouseholdFile(h) },
  ];
}

/** "SerieX couldn't read this file. It may be damaged." without the advice the row's link gives. */
function withoutRestoreAdvice(text: string): string {
  return text.replace(/[;.]\s*restore it from a backup\.?\s*$/i, '.');
}

/**
 * The name a row shows. A file that can't be opened is listed under its file name, so it shows the
 * name saved in its newest backup when it has one (`fromBackups`: household id to that name).
 */
function rowName(h: HouseholdSummary, fromBackups: Map<string, string>): string {
  if (h.error && (!h.name || h.name === h.id)) return fromBackups.get(h.id) ?? h.id;
  return h.name || h.id;
}

/** One household of the list; a file that can't be opened says why under its name. */
function HouseholdRow(props: { h: HouseholdSummary; name: string; selected: boolean; onSelect(): void; onOpen(): void }) {
  const { h, name, selected, onSelect, onOpen } = props;
  const problem = fileProblem(h);
  // a newer file and one being restored are fine: they need an update or a moment, not a backup
  const waits = problem === 'newer' || problem === 'restoring';
  return (
    <tr
      data-id={h.id}
      data-problem={problem ?? undefined}
      role="option"
      aria-selected={selected}
      className={selected ? 'sxt-sel' : ''}
      onMouseDown={onSelect}
      onDoubleClick={() => !h.error && onOpen()}
      onContextMenu={(e) => {
        e.preventDefault();
        onSelect();
        showContextMenu(e, householdMenu(h, name));
      }}
    >
      <td>
        <div className="sxt-file-name" title={h.error ? `File ${h.id}.sxt` : undefined}>
          <House size={15} className="sxt-muted" />
          <span>{name}</span>
        </div>
        {problem && (
          <div className={`sxt-file-error${waits ? ' sxt-file-wait' : ''}`} data-file-problem={problem}>
            {waits ? (
              h.error
            ) : (
              <>
                {withoutRestoreAdvice(h.error ?? '')}{' '}
                <button type="button" className="sx-linkbtn" onClick={() => openWindow('backups', { hid: h.id, name })}>
                  Restore from a backup
                </button>
              </>
            )}
          </div>
        )}
      </td>
      <td>
        <YearChips years={h.years} />
      </td>
      <td title={fmtDateTimeWords(h.updatedAt)}>{fmtChanged(h.updatedAt)}</td>
      <td className="sxt-right sxt-num">{fmtBytes(h.sizeBytes)}</td>
      <td className="sxt-right sxt-nowrap">
        <Button size="sm" variant={selected ? 'primary' : 'secondary'} label="Open" onClick={onOpen} disabled={!!h.error} />
        <button
          type="button"
          className="sx-iconbtn sxt-rowmenu"
          title="More actions"
          aria-label={`More actions for ${name}`}
          data-row-menu={h.id}
          onClick={(e) => {
            onSelect();
            const r = e.currentTarget.getBoundingClientRect();
            showContextMenu({ x: r.right - 4, y: r.bottom + 2 }, householdMenu(h, name));
          }}
        >
          <MoreHorizontal size={16} />
        </button>
      </td>
    </tr>
  );
}

export default function StartScreen() {
  const households = useHouseholds();
  const [q, setQ] = useState('');
  const [sel, setSel] = useState<string | null>(null);
  const [sampleBusy, setSampleBusy] = useState(false);
  const listRef = useRef<HTMLDivElement>(null);

  const all = useMemo(() => households.data ?? [], [households.data]);
  // the list of backups is read only when a file can't be opened, for the name saved in its backups
  const backups = useAllBackups({ enabled: all.some((h) => !!h.error) });
  const names = useMemo(() => {
    const m = new Map<string, string>();
    for (const b of backups.data ?? []) if (b.householdName && b.householdName !== b.householdId && !m.has(b.householdId)) m.set(b.householdId, b.householdName);
    return m;
  }, [backups.data]);
  const nameOf = (h: HouseholdSummary) => rowName(h, names);

  const rows = useMemo(() => {
    const term = q.trim().toLowerCase();
    if (!term) return all;
    return all.filter((h) => rowName(h, names).toLowerCase().includes(term) || h.years.some((y) => String(y.year).includes(term)));
  }, [all, q, names]);

  useEffect(() => {
    if (!rows.length) setSel(null);
    else if (!sel || !rows.some((r) => r.id === sel)) setSel(rows[0].id);
  }, [rows, sel]);

  const open = (id: string) => void switchHousehold(id);
  const sample = async () => {
    if (sampleBusy) return;
    setSampleBusy(true);
    try { const h = await createSampleHousehold(); await queryClient.invalidateQueries({ queryKey: ['households'] }); await switchHousehold(h.id, { year: 2026 }); }
    catch (e) { await msgBox({ title: 'Sample household', message: (e as Error).message, icon: 'error' }); }
    finally { setSampleBusy(false); }
  };

  const onListKey = (e: React.KeyboardEvent) => {
    if (!rows.length || e.target !== e.currentTarget) return;
    const i = Math.max(
      0,
      rows.findIndex((r) => r.id === sel),
    );
    if (e.key === 'ArrowDown' || e.key === 'ArrowUp') {
      e.preventDefault();
      const n = rows[Math.max(0, Math.min(rows.length - 1, i + (e.key === 'ArrowDown' ? 1 : -1)))];
      setSel(n.id);
      listRef.current?.querySelector(`[data-id="${CSS.escape(n.id)}"]`)?.scrollIntoView({ block: 'nearest' });
    } else if (e.key === 'Enter' && sel) {
      e.preventDefault();
      if (!rows.find((r) => r.id === sel)?.error) open(sel);
    } else if (e.key === 'Delete' && sel) {
      const h = rows.find((r) => r.id === sel);
      if (h && canDelete(fileProblem(h))) void deleteHouseholdFile({ ...h, name: nameOf(h) });
    }
  };

  return (
    <div className="sxt-welcome" data-start-screen="">
      <div className="sxt-welcome-head">
        <AppIcon size={44} />
        <div>
          <h1 className="sxt-welcome-title">Welcome to SerieX Tax</h1>
          <div className="sxt-muted">
            Prepare your federal return, try ways to pay less tax, and print the official IRS forms. Your data stays on this computer. SerieX
            doesn&rsquo;t file anything with the IRS (Internal Revenue Service) and doesn&rsquo;t prepare state returns.
          </div>
        </div>
      </div>

      <div className="sxt-welcome-actions">
        <button type="button" className="sxt-action-card" data-action="new-household" onClick={() => openWindow('newHousehold')}>
          <span className="sxt-action-icon sxt-tone-violet">
            <Plus size={20} />
          </span>
          <span className="sxt-action-text">
            <b>Start a new household</b>
            <span>A few questions, about 5 minutes. You can change every answer later.</span>
          </span>
        </button>
        <button type="button" className="sxt-action-card" data-action="open-restore" onClick={() => openWindow('openRestore')}>
          <span className="sxt-action-icon sxt-tone-green">
            <FolderOpen size={20} />
          </span>
          <span className="sxt-action-text">
            <b>Open or restore</b>
            <span>Open a household file, or restore a backup.</span>
          </span>
        </button>
        <button type="button" className="sxt-action-card" data-action="sample-household" disabled={sampleBusy} onClick={() => void sample()}>
          <span className="sxt-action-icon sxt-tone-violet"><Sparkles size={20} /></span>
          <span className="sxt-action-text"><b>{sampleBusy ? 'Opening the sample…' : 'Explore the sample household'}</b><span>The Ferrantes: two jobs, investments, a student. Try anything safely.</span></span>
        </button>
      </div>

      <div className="sxt-welcome-listhead">
        <span className="sxt-section-title">Your households</span>
        <span className="sxt-spacer" />
        <SearchBox value={q} onChange={setQ} placeholder="Find a household" width={200} />
      </div>
      <div className="sxt-filelist" ref={listRef} tabIndex={0} role="listbox" aria-label="Households" onKeyDown={onListKey}>
        {households.isLoading ? (
          <div className="sxt-filelist-msg">
            <Spinner label="Loading household files..." />
          </div>
        ) : households.error ? (
          <EmptyState
            compact
            title="SerieX Tax could not reach its server"
            message={
              households.error instanceof ApiError && households.error.code === 'unreachable'
                ? 'Your files are safe. Check that the SerieX Tax server is running, then try again.'
                : `Your files are safe. ${(households.error as Error).message}`
            }
            action={{ label: 'Try again', onClick: () => void households.refetch() }}
          />
        ) : rows.length === 0 ? (
          <EmptyState
            compact
            icon={House}
            title={all.length ? 'No household matches' : 'No households yet'}
            message={all.length ? 'Try another name or year.' : 'Start one, or open a household file or a backup you saved earlier.'}
          />
        ) : (
          <table className="sxt-filetable">
            <thead>
              <tr>
                <th>Household</th>
                <th>Years</th>
                <th>Last changed</th>
                <th className="sxt-right">Size</th>
                <th />
              </tr>
            </thead>
            <tbody>
              {rows.map((h) => (
                <HouseholdRow key={h.id} h={h} name={nameOf(h)} selected={h.id === sel} onSelect={() => setSel(h.id)} onOpen={() => open(h.id)} />
              ))}
            </tbody>
          </table>
        )}
      </div>
      <div className="sxt-welcome-foot">
        <span>
          Not tax advice. SerieX Tax does the math from what you enter and fills official IRS forms.{' '}
          <button
            type="button"
            className="sx-linkbtn"
            onClick={() => void msgBox({ title: 'Not tax advice', message: `${NOT_ADVICE_NOTICE}\n\n${PRIVACY_NOTICE}\n\n${SCOPE_NOTICE}`, icon: 'info', width: 480 })}
          >
            What this means
          </button>
        </span>
      </div>
    </div>
  );
}

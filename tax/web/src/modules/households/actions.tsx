// Actions on household files, shared by the start screen, the top bar, the menus, the search, Home
// and the backup lists: back up now (save "<name> <date>.sxt" where you choose), make a copy,
// delete (type DELETE to confirm; the automatic backups are kept), restore a backup (as a new
// household by default, or in place after a safety copy), remove a year and change a year's kind.
// Each one asks what it must ask, reports the result with a toast and refreshes the screens that
// show households (final screen design, section 10).
import { useEffect, useRef, useState } from 'react';
import { safeFileName } from '@/api/client';
import type { Backup, HouseholdSummary, YearKind } from '@/api/types';
import {
  copyHousehold,
  deleteHousehold,
  downloadHousehold,
  queryClient,
  removeYear,
  restoreBackup,
  restoreBackupAsNew,
  updateYear,
} from '@/api/hooks';
import { ErrorBanner, Field, FormErrorsProvider, TextField, alertBox, msgBox, showDialog, toast, useFormErrors } from '@/components';
import { MsgBoxIcon } from '@/components/dialogs';
import { fmtDateTimeWords, localIso } from '@/util/format';
import { yearPhrase } from '@/state/taxYears';
import { APP_NAME, forgetRecentHousehold, householdChanged, switchHousehold, useSession } from '@/state/session';
import { closeAllWindows, closeWindow, useWindowStore } from '@/windows/windowStore';
import { canDelete, fileProblem, noReplaceText, type FileProblem } from './fileProblem';
import { showFormError } from './formError';

/** What the actions need to know about a household (a row of GET /api/households). */
export type HouseholdRef = Pick<HouseholdSummary, 'id' | 'name'> & Partial<Pick<HouseholdSummary, 'years' | 'error'>>;

/** Longest household name the server accepts. */
const MAX_NAME = 100;

const isOpen = (hid: string) => useSession.getState().householdId === hid;
const message = (e: unknown) => (e instanceof Error ? e.message : String(e));

/** Names of the households in the list (as last read), in lower case. */
function takenNames(): Set<string> {
  const list = queryClient.getQueryData<HouseholdSummary[]>(['households']) ?? [];
  return new Set(list.filter((h) => !h.error).map((h) => h.name.trim().toLowerCase()));
}

/**
 * A name for a new household that no household has yet: "<stem><end>", else "<stem><end> (2)",
 * "(3)"..., with the stem shortened so the whole name fits in 100 characters.
 */
function freeName(stem: string, end: string): string {
  const taken = takenNames();
  const make = (extra: string) => `${stem.slice(0, Math.max(0, MAX_NAME - end.length - extra.length)).trim()}${end}${extra}`.trim();
  let name = make('');
  for (let n = 2; taken.has(name.toLowerCase()) && n < 1000; n++) name = make(` (${n})`);
  return name;
}

/** The hint under a name box when another household has that name already ('' when none has). */
function sameNameHint(name: string): string {
  return takenNames().has(name.trim().toLowerCase()) ? 'Another household has this name. You can keep it, or change it to tell them apart.' : '';
}

/** Refresh the lists of households and backups (and the open household when it is this one). */
async function householdsChanged(hid?: string): Promise<void> {
  await Promise.all([queryClient.invalidateQueries({ queryKey: ['households'] }), queryClient.invalidateQueries({ queryKey: ['all-backups'] })]);
  if (hid) await queryClient.invalidateQueries({ queryKey: ['backups', hid] });
  if (hid && isOpen(hid)) await householdChanged();
}

// ---------------------------------------------------------------------------
// Backups

/** True for the backups SerieX Tax makes by itself (it keeps the newest 14 of a household). */
export function isAutomaticBackup(b: Backup): boolean {
  return b.reason === 'daily' || b.reason === 'on close';
}

/** Why a backup was made, in words. */
export function backupReason(b: Backup): string {
  switch (b.reason) {
    case 'daily':
      return 'Automatic, on the first change of the day';
    case 'on close':
      return 'Automatic, when the household was closed';
    case 'manual':
      return 'Made on request';
    case 'before restore':
      return 'Safety copy made before a restore';
  }
  return 'Backup';
}

/** The date a backup was made, as the server writes it in names ("2026-10-30", local time). */
function backupDay(b: Backup): string {
  const d = new Date(b.createdAt);
  return Number.isNaN(d.getTime()) ? '' : localIso(d);
}

/** "<household name> <date>.sxt": the name of a backup file when the server sends none. */
function backupFileName(name: string): string {
  return `${safeFileName(name, 'Household')} ${localIso(new Date())}.sxt`;
}

/**
 * Back Up Now: saves "<name> <date>.sxt" (a consistent copy of the household file) where you choose:
 * the desktop app asks where, a browser saves it with its downloads. The server names the file;
 * either way the characters a file name can't have become spaces. It restores with Open or
 * restore > A household file.
 */
export async function backUpNow(hid: string, name: string): Promise<boolean> {
  try {
    const file = await downloadHousehold(hid, backupFileName(name));
    toast(`Your backup file "${file}" is ready. Keep it somewhere safe, for example on a USB drive.`, { kind: 'success', duration: 7000 });
    return true;
  } catch (e) {
    await alertBox(`The backup file could not be made.\n\n${message(e)}`, 'Back up now', 'error');
    return false;
  }
}

/** The household a backup belongs to. */
export interface BackupSource {
  hid: string;
  name: string;
  /** False when the household was deleted: its backups only restore as new households. */
  exists: boolean;
  /**
   * Set when its file can't be opened (made by a newer SerieX Tax, damaged...): a restore in place
   * needs a safety copy of the current file first, which can't be made, so its backups only
   * restore as new households too.
   */
  problem?: FileProblem | null;
}

/** Why a backup can't replace its household, or '' when it can. */
function noReplaceReason(s: BackupSource): string {
  if (!s.exists) return 'This household was deleted, so its backups can only be restored as a new household.';
  return noReplaceText(s.problem ?? null);
}

/** What a restore did. */
export interface RestoreResult {
  /** 'new': added as a new household; 'place': the household now holds the backup. */
  mode: 'new' | 'place';
  household: HouseholdSummary;
}

/**
 * Restore a backup: as a new household (the default; nothing is replaced) or in place of its
 * household (a safety copy of the current file is made first; an open household is closed and
 * opened again). After a restore as a new household it offers to open it. Resolves null when
 * nothing was restored.
 */
export async function restoreFromBackup(source: BackupSource, b: Backup): Promise<RestoreResult | null> {
  const result = await showDialog<RestoreResult | null>({
    title: 'Restore a backup',
    width: 560,
    cancelValue: null,
    render: (close) => <RestoreBody source={source} backup={b} onResult={close} />,
  });
  if (!result) return null;
  const when = fmtDateTimeWords(b.createdAt);
  if (result.mode === 'place') {
    toast(`"${result.household.name}" now holds the backup from ${when}. A safety copy of the file before the restore is in its backups.`, {
      kind: 'success',
      duration: 7000,
    });
    return result;
  }
  const answer = await msgBox({
    title: 'Backup restored',
    icon: 'info',
    message: `The backup from ${when} is now the household "${result.household.name}".${source.exists && !source.problem ? ` "${source.name}" was not changed.` : ''}\n\nOpen "${result.household.name}" now?`,
    buttons: ['Open it', 'Not now'],
    defaultButton: 'Open it',
  });
  if (answer === 'Open it') await switchHousehold(result.household.id);
  return result;
}

type RestoreMode = 'new' | 'place';

function RestoreBody({ source, backup: b, onResult }: { source: BackupSource; backup: Backup; onResult: (r: RestoreResult | null) => void }) {
  const [mode, setMode] = useState<RestoreMode>('new');
  // "<name> <date of the backup>", made different from the names in the list. A household whose
  // file can't be opened leaves it empty, so the server uses the name saved in this backup.
  const [name, setName] = useState(() => (source.problem ? '' : freeName(source.name, ` ${backupDay(b)}`)));
  const [busy, setBusy] = useState(false);
  const fe = useFormErrors();
  const nameRef = useRef<HTMLInputElement>(null);
  const open = isOpen(source.hid);
  const when = fmtDateTimeWords(b.createdAt);
  const noReplace = noReplaceReason(source);

  useEffect(() => {
    nameRef.current?.focus();
    nameRef.current?.select();
  }, []);

  const asNew = async () => {
    const n = name.trim();
    if (n.length > MAX_NAME) {
      fe.setErrors({ name: 'The name can have at most 100 characters.' });
      nameRef.current?.focus();
      return;
    }
    setBusy(true);
    try {
      const created = await restoreBackupAsNew(source.hid, b.id, n || undefined);
      await householdsChanged();
      onResult({ mode: 'new', household: created });
    } catch (e) {
      setBusy(false);
      showFormError(fe, e, ['name']);
    }
  };

  const inPlace = async () => {
    const year = useSession.getState().year ?? undefined;
    const wasOpen = isOpen(source.hid);
    if (wasOpen) {
      // its windows are asked to save first (Cancel there keeps everything as it is)
      if (!(await closeAllWindows())) {
        fe.setErrors({}, 'Nothing was restored because a window was not closed. Close it, then try again.');
        return;
      }
      // no "on close" backup: the restore makes its own safety copy of the current file first
      useSession.getState().closeHousehold({ notify: false });
    }
    setBusy(true);
    try {
      const restored = await restoreBackup(source.hid, b.id);
      await householdsChanged(source.hid);
      if (wasOpen) await useSession.getState().openHousehold(source.hid, { year });
      onResult({ mode: 'place', household: restored });
    } catch (e) {
      if (wasOpen) await useSession.getState().openHousehold(source.hid, { year });
      setBusy(false);
      fe.setErrors({}, `The backup could not be restored, so "${source.name}" was not changed. ${message(e)}`);
    }
  };

  const submit = () => {
    fe.clearAll();
    void (mode === 'new' ? asNew() : inPlace());
  };

  return (
    <form
      onSubmit={(e) => {
        e.preventDefault();
        submit();
      }}
    >
      <FormErrorsProvider value={fe}>
        <div className="sxt-dlg-body sxt-restore" data-restore-dialog="">
          <p className="sxt-dlg-text">
            The backup of <b>{source.name}</b> from <b>{when}</b> ({backupReason(b).toLowerCase()}).
          </p>
          <ErrorBanner message={fe.message} />
          <div className="sxt-choice-list" role="radiogroup" aria-label="How to restore the backup">
            <label className={`sxt-choice${mode === 'new' ? ' sxt-on' : ''}`} data-restore-mode="new">
              <input type="radio" name="restore-mode" checked={mode === 'new'} onChange={() => setMode('new')} disabled={busy} />
              <span className="sxt-choice-text">
                <b>As a new household</b>
                <span>The backup is added to your households. Nothing is replaced, so you can compare the two.</span>
              </span>
            </label>
            {mode === 'new' && (
              <div className="sxt-choice-detail">
                <Field
                  label="Name of the new household"
                  hint={
                    name.trim()
                      ? sameNameHint(name) || 'You can change it later.'
                      : 'Leave it empty to use the name saved in the backup, with the date of the backup.'
                  }
                >
                  <TextField ref={nameRef} name="name" value={name} onChange={setName} width={340} maxLength={MAX_NAME} aria-label="Name of the new household" />
                </Field>
              </div>
            )}
            <label className={`sxt-choice${mode === 'place' ? ' sxt-on' : ''}${noReplace ? ' sxt-disabled' : ''}`} data-restore-mode="place">
              <input type="radio" name="restore-mode" checked={mode === 'place'} onChange={() => setMode('place')} disabled={busy || !!noReplace} />
              <span className="sxt-choice-text">
                <b>In place of {source.exists ? `"${source.name}"` : 'the household'}</b>
                <span>{noReplace || 'The household goes back to how it was in the backup.'}</span>
              </span>
            </label>
          </div>
          {mode === 'place' && (
            <div className="sxt-warnbox" role="note">
              Replace &ldquo;{source.name}&rdquo; with the backup from {when}? A safety copy of the current file is made first.
              {open ? ' The household is open now, so it is closed and opened again.' : ''}
            </div>
          )}
        </div>
        <div className="sx-dlg-buttons">
          <button type="submit" className={`sx-btn ${mode === 'place' ? 'sx-btn-danger' : 'sx-btn-primary'}`} disabled={busy} data-restore-submit="">
            {busy ? 'Restoring...' : mode === 'new' ? 'Restore as a new household' : 'Replace with the backup'}
          </button>
          <button type="button" className="sx-btn sx-btn-secondary" onClick={() => onResult(null)} disabled={busy}>
            Cancel
          </button>
        </div>
      </FormErrorsProvider>
    </form>
  );
}

// ---------------------------------------------------------------------------
// Copy and delete

/** Make a Copy: asks for the new household's name, copies the file and offers to open the copy. */
export async function makeCopy(h: HouseholdRef): Promise<HouseholdSummary | null> {
  const copy = await showDialog<HouseholdSummary | null>({
    title: 'Make a copy',
    width: 460,
    cancelValue: null,
    render: (close) => <CopyBody source={h} onResult={close} />,
  });
  if (!copy) return null;
  await householdsChanged();
  toast(`"${copy.name}" was made from "${h.name}".`, {
    kind: 'success',
    action: { label: 'Open it', onClick: () => void switchHousehold(copy.id) },
  });
  return copy;
}

function CopyBody({ source, onResult }: { source: HouseholdRef; onResult: (copy: HouseholdSummary | null) => void }) {
  const [name, setName] = useState(() => freeName(source.name, ' (copy)'));
  const [busy, setBusy] = useState(false);
  const fe = useFormErrors();
  const ref = useRef<HTMLInputElement>(null);
  useEffect(() => {
    ref.current?.focus();
    ref.current?.select();
  }, []);
  const submit = async () => {
    fe.clearAll();
    if (!name.trim()) {
      fe.setErrors({ name: 'Enter a name for the copy.' });
      ref.current?.focus();
      return;
    }
    setBusy(true);
    try {
      onResult(await copyHousehold(source.id, name.trim()));
    } catch (e) {
      setBusy(false);
      showFormError(fe, e, ['name']);
    }
  };
  return (
    <form
      onSubmit={(e) => {
        e.preventDefault();
        void submit();
      }}
    >
      <FormErrorsProvider value={fe}>
        <div className="sxt-dlg-body">
          <p className="sxt-dlg-text">
            The copy gets all the years, documents, details and plans of <b>{source.name}</b>. The two households are separate after that.
          </p>
          <ErrorBanner message={fe.message} />
          <Field label="Name of the copy" hint={sameNameHint(name) || undefined}>
            <TextField ref={ref} name="name" value={name} onChange={setName} width={320} maxLength={MAX_NAME} aria-label="Name of the copy" />
          </Field>
        </div>
        <div className="sx-dlg-buttons">
          <button type="submit" className="sx-btn sx-btn-primary" disabled={busy}>
            {busy ? 'Copying...' : 'Make the copy'}
          </button>
          <button type="button" className="sx-btn sx-btn-secondary" onClick={() => onResult(null)} disabled={busy}>
            Cancel
          </button>
        </div>
      </FormErrorsProvider>
    </form>
  );
}

/** Delete Household: one box that confirms (type DELETE); the open household is closed first. */
export async function deleteHouseholdFile(h: HouseholdRef): Promise<boolean> {
  if (!canDelete(fileProblem(h))) {
    await alertBox(`"${h.name}" is being restored from a backup right now. Try again in a moment.`, 'Delete household', 'info');
    return false;
  }
  const deleted = await showDialog<boolean>({
    title: 'Delete household',
    width: 520,
    cancelValue: false,
    render: (close) => <DeleteBody target={h} onResult={close} />,
  });
  if (deleted) {
    forgetRecentHousehold(h.id);
    await householdsChanged(h.id);
    // a file that can't be opened can't be backed up before it goes: only earlier backups remain
    const kept = fileProblem(h) ? 'Backups made earlier, if it has any, are in Open or restore > A backup.' : 'Its automatic backups are kept in Open or restore > A backup.';
    toast(`"${h.name}" was deleted from this computer. ${kept}`, { kind: 'info', duration: 7000 });
  }
  return deleted;
}

/** "2025, 2026 and 2027" */
function yearList(years: number[]): string {
  const ys = [...years].sort((a, b) => a - b).map(String);
  return ys.length <= 1 ? ys.join('') : `${ys.slice(0, -1).join(', ')} and ${ys[ys.length - 1]}`;
}

/**
 * What deleting removes and what is kept (final screen design, section 10). A file the server
 * can't open can't be backed up first, so it is gone for good: the box says so, and for a file made
 * by a newer SerieX Tax, which is not damaged, it says how to keep it instead.
 */
function deleteText(h: HouseholdRef): string {
  const years = (h.years ?? []).map((y) => y.year);
  switch (fileProblem(h)) {
    case null:
      return `This removes the household file with ${years.length ? `all its years (${yearList(years)})` : 'all its years'}, documents and plans from this computer. Its automatic backups are kept, so you can restore it from Open or Restore.`;
    case 'newer':
      return 'This household was made by a newer SerieX Tax. Nothing is wrong with it, but this version can’t back it up, so once deleted it is gone for good. Only backups made earlier are kept. To keep it, click Cancel and update SerieX.';
    case 'damaged':
      return 'This removes the damaged household file from this computer. SerieX Tax can’t back up a file it can’t read, so the file is gone for good. Its earlier backups, if it has any, are kept in Open or Restore.';
    default:
      return 'This removes the household file that SerieX Tax can’t open from this computer. It can’t be backed up first, so the file is gone for good. Its earlier backups, if it has any, are kept in Open or Restore.';
  }
}

function DeleteBody({ target: h, onResult }: { target: HouseholdRef; onResult: (deleted: boolean) => void }) {
  const open = isOpen(h.id);
  const [typed, setTyped] = useState('');
  const [busy, setBusy] = useState(false);
  const fe = useFormErrors();
  const typedRef = useRef<HTMLInputElement>(null);
  useEffect(() => typedRef.current?.focus(), []);

  const submit = async () => {
    if (typed.trim().toUpperCase() !== 'DELETE') {
      fe.setErrors({ confirm: 'Type the word DELETE to confirm, or click Cancel to keep the household.' });
      typedRef.current?.focus();
      return;
    }
    // the open household: its windows are asked to save first (Cancel there keeps everything)
    if (isOpen(h.id) && !(await closeAllWindows())) {
      fe.setErrors({}, 'The household was not deleted because a window was not closed. Close it, then click Delete household again.');
      return;
    }
    setBusy(true);
    fe.clearAll();
    try {
      // the server makes the household's last automatic backup ("on close") before it removes the file
      await deleteHousehold(h.id);
      if (isOpen(h.id)) useSession.getState().closeHousehold({ notify: false });
      onResult(true);
    } catch (e) {
      setBusy(false);
      showFormError(fe, e);
    }
  };

  return (
    <form
      onSubmit={(e) => {
        e.preventDefault();
        void submit();
      }}
    >
      <FormErrorsProvider value={fe}>
        <div className="sx-msgbox-body">
          <div className="sx-msgbox-icon">
            <MsgBoxIcon icon="warning" />
          </div>
          <div className="sxt-dlg-stack">
            <div className="sx-msgbox-text" data-delete-text="">
              Delete &ldquo;{h.name}&rdquo;?{'\n\n'}
              {deleteText(h)}
              {open ? ' It is open now, so it is closed first.' : ''}
            </div>
            <ErrorBanner message={fe.message} />
            <Field label="To confirm, type the word DELETE">
              <TextField ref={typedRef} name="confirm" value={typed} onChange={setTyped} width={200} aria-label="Type DELETE to confirm" />
            </Field>
          </div>
        </div>
        <div className="sx-dlg-buttons">
          <button type="submit" className="sx-btn sx-btn-danger" disabled={busy}>
            {busy ? 'Deleting...' : 'Delete household'}
          </button>
          <button type="button" className="sx-btn sx-btn-secondary" onClick={() => onResult(false)} disabled={busy}>
            Cancel
          </button>
        </div>
      </FormErrorsProvider>
    </form>
  );
}

// ---------------------------------------------------------------------------
// Years

/** Closes the year's window of the open household, when there is one. */
async function closeYearWindow(year: number): Promise<boolean> {
  const w = useWindowStore.getState().windows.find((v) => v.kind === 'year' && v.props.year === year);
  return w ? closeWindow(w.id) : true;
}

/** Remove a year from a household (with its documents, details and plans), after asking. */
export async function removeTaxYear(hid: string, householdName: string, year: number, kind: YearKind): Promise<boolean> {
  const what = yearPhrase(year, kind);
  const loses = kind === 'prior' ? 'The numbers saved for it are deleted.' : 'Its documents, details and plans are deleted.';
  const answer = await msgBox({
    title: 'Remove a year',
    icon: 'warning',
    message: `Remove ${what} from "${householdName}"?\n\n${loses} The other years stay as they are. If you may want them back, back up the household first.`,
    buttons: [`Remove ${year}`, 'Cancel'],
    defaultButton: 'Cancel',
  });
  if (answer !== `Remove ${year}`) return false;
  if (isOpen(hid) && !(await closeYearWindow(year))) return false;
  try {
    await removeYear(year, hid);
    await householdsChanged(hid);
    const msg = `${what.charAt(0).toUpperCase()}${what.slice(1)} was removed from "${householdName}".`;
    toast(msg, { kind: 'info' });
    return true;
  } catch (e) {
    await alertBox(`The year could not be removed.\n\n${message(e)}`, 'Remove a year', 'error');
    return false;
  }
}

/** What a year is after a change of kind, inside a sentence. */
function kindPhrase(kind: YearKind): string {
  if (kind === 'planning') return 'a planning year';
  if (kind === 'prior') return 'last year’s numbers';
  return 'a return year';
}

/** Turn a return year into a planning year or back. */
export async function setYearKind(hid: string, year: number, kind: YearKind): Promise<boolean> {
  try {
    await updateYear(year, { kind }, hid);
    await householdsChanged(hid);
    toast(`${year} is now ${kindPhrase(kind)}.`, { kind: 'success' });
    return true;
  } catch (e) {
    await alertBox(`The year could not be changed.\n\n${message(e)}`, APP_NAME, 'error');
    return false;
  }
}

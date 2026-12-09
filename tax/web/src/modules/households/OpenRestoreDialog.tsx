// Open or restore a household: add a household file (.sxt) from this computer, for example one
// saved with "Back up now" (it becomes a new household and never replaces one), or go back to a
// backup of any household, also of one that was deleted (as a new household, or in place).
import { useEffect, useMemo, useRef, useState } from 'react';
import { Archive, FileUp, FolderOpen } from 'lucide-react';
import type { Backup, HouseholdBackup } from '@/api/types';
import { queryClient, restoreHouseholdFile, useAllBackups, useHouseholds } from '@/api/hooks';
import { Button, EmptyState, ErrorBanner, Field, FormErrorsProvider, SegmentedControl, Select, Spinner, TextField, useFormErrors } from '@/components';
import { fmtBytes } from '@/util/format';
import { useWindow } from '@/windows/WindowContext';
import { switchHousehold, useSession } from '@/state/session';
import { restoreFromBackup } from './actions';
import { BackupTable } from './BackupTable';
import { fileProblem } from './fileProblem';
import { showFormError } from './formError';

type Mode = 'file' | 'backup';

export interface OpenRestoreDialogProps {
  mode?: Mode;
}

export default function OpenRestoreDialog({ mode: initial }: OpenRestoreDialogProps) {
  const win = useWindow();
  const [mode, setMode] = useState<Mode>(initial ?? 'file');
  useEffect(() => {
    if (initial) setMode(initial);
  }, [initial]);
  return (
    <div className="sxt-dlg">
      <div className="sxt-dlg-tabs">
        <SegmentedControl<Mode>
          size="sm"
          value={mode}
          onChange={setMode}
          aria-label="What to open"
          options={[
            { value: 'file', label: 'A household file', icon: FolderOpen },
            { value: 'backup', label: 'A backup', icon: Archive },
          ]}
        />
      </div>
      {mode === 'file' ? <FilePane onDone={() => void win.close(true)} onCancel={() => void win.close()} /> : <BackupPane onDone={() => void win.close(true)} onCancel={() => void win.close()} />}
    </div>
  );
}

/** Add a household from a .sxt file chosen on this computer. */
function FilePane({ onDone, onCancel }: { onDone(): void; onCancel(): void }) {
  const [file, setFile] = useState<File | null>(null);
  const [name, setName] = useState('');
  const [busy, setBusy] = useState(false);
  const [over, setOver] = useState(false);
  const fe = useFormErrors();
  const input = useRef<HTMLInputElement>(null);

  const pick = (f: File | null | undefined) => {
    fe.clearAll();
    if (!f) return;
    if (!/\.sxt$/i.test(f.name)) {
      fe.setErrors({}, `"${f.name}" is not a SerieX Tax household file. Household files have a name ending in .sxt.`);
      return;
    }
    setFile(f);
  };

  const submit = async () => {
    fe.clearAll();
    if (!file) {
      fe.setErrors({}, 'Choose a household file first.');
      return;
    }
    setBusy(true);
    try {
      const h = await restoreHouseholdFile(file, name.trim() || undefined);
      await queryClient.invalidateQueries({ queryKey: ['households'] });
      onDone();
      await switchHousehold(h.id);
    } catch (e) {
      setBusy(false);
      showFormError(fe, e, ['name']);
    }
  };

  return (
    <form
      className="sxt-dlg-pane"
      onSubmit={(e) => {
        e.preventDefault();
        void submit();
      }}
    >
      <FormErrorsProvider value={fe}>
        <div className="sxt-dlg-body">
          <p className="sxt-intro">
            Choose a household file saved on this computer, for example one saved with <b>Back up now</b>. It is added to your households as a new
            household; no household is replaced.
          </p>
          <ErrorBanner message={fe.message} />
          <div
            className={`sxt-drop${over ? ' sxt-drop-over' : ''}${file ? ' sxt-drop-has' : ''}`}
            onDragOver={(e) => {
              e.preventDefault();
              setOver(true);
            }}
            onDragLeave={() => setOver(false)}
            onDrop={(e) => {
              e.preventDefault();
              setOver(false);
              pick(e.dataTransfer.files?.[0]);
            }}
          >
            <FileUp size={22} />
            <div className="sxt-drop-text">
              {file ? (
                <>
                  <b>{file.name}</b>
                  <span>{fmtBytes(file.size)}</span>
                </>
              ) : (
                <>
                  <b>Drop a household file here</b>
                  <span>or choose it on this computer</span>
                </>
              )}
            </div>
            <Button label={file ? 'Choose another file...' : 'Choose a file...'} onClick={() => input.current?.click()} />
            <input
              ref={input}
              type="file"
              accept=".sxt"
              hidden
              data-household-file=""
              onChange={(e) => {
                pick(e.target.files?.[0]);
                e.target.value = '';
              }}
            />
          </div>
          <Field label="Name in SerieX Tax (optional)" hint="Leave it empty to keep the name saved in the file.">
            <TextField name="name" value={name} onChange={setName} width={340} maxLength={100} aria-label="Name in SerieX Tax" />
          </Field>
        </div>
        <div className="sxt-dlg-foot">
          <span className="sxt-grow" />
          <Button type="submit" variant="primary" label="Add and open" busy={busy} disabled={!file} />
          <Button label="Cancel" onClick={onCancel} disabled={busy} />
        </div>
      </FormErrorsProvider>
    </form>
  );
}

/** One household in the list of every backup (it may have been deleted). */
interface BackupGroup {
  hid: string;
  name: string;
  exists: boolean;
  backups: HouseholdBackup[];
}

/** The backups of GET /api/backups by household, households in the order of their newest backup. */
function groupBackups(list: HouseholdBackup[]): BackupGroup[] {
  const groups = new Map<string, BackupGroup>();
  for (const b of list) {
    let g = groups.get(b.householdId);
    if (!g) {
      g = { hid: b.householdId, name: b.householdName || b.householdId, exists: b.householdExists, backups: [] };
      groups.set(b.householdId, g);
    }
    g.backups.push(b);
  }
  return [...groups.values()];
}

/** Go back to a backup of any household, also of one that was deleted. */
function BackupPane({ onDone, onCancel }: { onDone(): void; onCancel(): void }) {
  const all = useAllBackups();
  const households = useHouseholds();
  const openId = useSession((s) => s.householdId);
  const groups = useMemo(() => groupBackups(all.data ?? []), [all.data]);
  const [hid, setHid] = useState<string>('');
  const [busy, setBusy] = useState<string | null>(null);
  useEffect(() => {
    if (groups.length && !groups.some((g) => g.hid === hid)) setHid(groups.some((g) => g.hid === openId) ? openId! : groups[0].hid);
  }, [groups, hid, openId]);
  const g = groups.find((x) => x.hid === hid);

  const restore = async (b: Backup) => {
    if (!g) return;
    setBusy(b.id);
    const wasOpen = useSession.getState().householdId === g.hid;
    // a household whose file can't be opened is in the list with an error
    const problem = fileProblem(households.data?.find((h) => h.id === g.hid));
    const done = await restoreFromBackup({ hid: g.hid, name: g.name, exists: g.exists, problem }, b);
    setBusy(null);
    if (done?.mode !== 'place') return;
    onDone();
    // the open household was opened again by the restore; any other one opens now
    if (!wasOpen) await switchHousehold(g.hid);
  };

  return (
    <div className="sxt-dlg-pane">
      <div className="sxt-dlg-body">
        <p className="sxt-intro">
          The backups of every household, also of households you deleted. A backup restores as a new household, so nothing is replaced, or in place
          of its household after a safety copy of the current file.
        </p>
        {all.isLoading ? (
          <Spinner center label="Loading backups..." />
        ) : all.error ? (
          <EmptyState
            compact
            title="The backups could not be listed"
            message={(all.error as Error).message}
            action={{ label: 'Try again', onClick: () => void all.refetch() }}
          />
        ) : !groups.length ? (
          <EmptyState
            compact
            icon={Archive}
            title="No backups yet"
            message="SerieX Tax backs up a household by itself on the first change of each day and when you close it after changes. To bring back a household file saved on this computer, choose A household file."
          />
        ) : (
          <>
            <Field label="Household">
              <Select
                value={hid}
                onChange={setHid}
                width={380}
                aria-label="Household"
                data-backup-household=""
                options={groups.map((x) => ({
                  value: x.hid,
                  label: `${x.name}${x.exists ? '' : ' (deleted)'} · ${x.backups.length} backup${x.backups.length === 1 ? '' : 's'}`,
                }))}
              />
            </Field>
            {g && !g.exists && (
              <div className="sxt-note sxt-gap-bottom">This household was deleted. Its backups are kept, and each one restores as a new household.</div>
            )}
            <div className="sxt-filelist sxt-filelist-tall">{g && <BackupTable rows={g.backups} busy={busy} onRestore={(b) => void restore(b)} />}</div>
          </>
        )}
      </div>
      <div className="sxt-dlg-foot">
        <span className="sxt-grow" />
        <Button label="Close" onClick={onCancel} />
      </div>
    </div>
  );
}

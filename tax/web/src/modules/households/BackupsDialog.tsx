// Backups of a household (final screen design, section 10): the automatic backups SerieX Tax makes
// by itself (each day with changes and when the household closes; the newest 14 are kept) and any
// others (made on request, or the safety copy made before a restore), newest first. A backup
// restores as a new household (the default) or in place of the household after a safety copy.
// Back up now saves the household as a file where you choose. A household whose file can't be
// opened says why in its own words: only a damaged one is offered to delete.
import { useState, type ReactNode } from 'react';
import { Archive, HardDriveDownload } from 'lucide-react';
import type { Backup } from '@/api/types';
import { useBackups, useHouseholds } from '@/api/hooks';
import { Button, EmptyState, Spinner } from '@/components';
import { useWindow } from '@/windows/WindowContext';
import { backUpNow, isAutomaticBackup, restoreFromBackup } from './actions';
import { BackupTable } from './BackupTable';
import { fileProblem, type FileProblem } from './fileProblem';

export interface BackupsDialogProps {
  hid: string;
  name?: string;
}

/** The text above the list: what SerieX does by itself, or why the household can't be opened. */
function intro(problem: FileProblem | null, name: ReactNode, error: string, hasBackups: boolean): ReactNode {
  switch (problem) {
    case null:
      return (
        <>
          SerieX Tax backs up {name} by itself each day you make changes and when you close it, and keeps the last 14 automatic backups. A
          backup restores as a new household, so nothing is replaced, or in place of this household after a safety copy of the current file.
        </>
      );
    case 'newer':
      return (
        <>
          {name} was made by a newer SerieX Tax, so this version can&rsquo;t open it or back it up. Update SerieX to open it.
          {hasBackups ? ' A backup made earlier can be restored as a new household meanwhile.' : ''}
        </>
      );
    case 'restoring':
      return <>{name} is being restored from a backup right now. Try again in a moment.</>;
    case 'damaged':
      return (
        <>
          SerieX Tax can&rsquo;t read the file of {name}.{hasBackups ? ' Restore one of its backups as a new household, then delete the damaged file.' : ''}
        </>
      );
    default:
      return (
        <>
          SerieX Tax can&rsquo;t open {name}: {error}
          {hasBackups ? ' A backup can be restored as a new household.' : ''}
        </>
      );
  }
}

/** The empty list: where backups come from, or what is left to do for a household that can't be opened. */
function noBackups(problem: FileProblem | null): { title: string; message: string } {
  switch (problem) {
    case null:
      return { title: 'No backups yet', message: 'The first automatic backup is made on the first change of a day, or when you close the household after a change.' };
    case 'newer':
      return { title: 'No backups', message: 'Update SerieX to open this household.' };
    case 'restoring':
      return { title: 'No backups', message: 'Try again in a moment.' };
    case 'damaged':
      return { title: 'This file has no backups', message: 'There is nothing to restore it from. You can delete it from the list of households.' };
    default:
      return { title: 'This file has no backups', message: 'There is nothing to restore it from.' };
  }
}

export default function BackupsDialog({ hid, name }: BackupsDialogProps) {
  const win = useWindow();
  const backups = useBackups(hid);
  const households = useHouseholds();
  const [busy, setBusy] = useState<string | null>(null);
  const label = name || 'this household';
  const rows = backups.data ?? [];
  const automatic = rows.filter(isAutomaticBackup).length;
  // a household file SerieX can't open can still go back to a backup, but can't be saved as a file
  const listed = households.data?.find((h) => h.id === hid);
  const problem = fileProblem(listed);
  const empty = noBackups(problem);

  const save = async () => {
    setBusy('file');
    await backUpNow(hid, label);
    setBusy(null);
  };

  const restore = async (b: Backup) => {
    setBusy(b.id);
    const done = await restoreFromBackup({ hid, name: label, exists: true, problem }, b);
    setBusy(null);
    // restored in place: the household was replaced (and reopened when it was open), so this list is done
    if (done?.mode === 'place') await win.close(true);
  };

  return (
    <div className="sxt-dlg">
      <div className="sxt-dlg-body">
        <div className="sxt-row sxt-gap-bottom">
          <p className="sxt-intro sxt-flex1" data-backups-intro={problem ?? 'ok'}>
            {intro(problem, <b>{label}</b>, listed?.error ?? '', rows.length > 0)}
          </p>
          {!problem && (
            <Button
              icon={HardDriveDownload}
              label="Back up now..."
              title={`Save "${label}" as a file where you choose`}
              onClick={() => void save()}
              busy={busy === 'file'}
              disabled={!!busy}
              data-backup-now=""
            />
          )}
        </div>
        <div className="sxt-filelist sxt-filelist-tall">
          {backups.isLoading ? (
            <div className="sxt-filelist-msg">
              <Spinner label="Loading backups..." />
            </div>
          ) : backups.error ? (
            <EmptyState
              compact
              title="The backups could not be listed"
              message={(backups.error as Error).message}
              action={{ label: 'Try again', onClick: () => void backups.refetch() }}
            />
          ) : rows.length === 0 ? (
            <EmptyState compact icon={Archive} title={empty.title} message={empty.message} />
          ) : (
            <BackupTable rows={rows} busy={busy} onRestore={(b) => void restore(b)} />
          )}
        </div>
      </div>
      <div className="sxt-dlg-foot">
        <span className="sxt-grow sxt-muted sxt-small">
          {rows.length ? `${rows.length} backup${rows.length === 1 ? '' : 's'}, ${automatic} automatic` : ''}
        </span>
        <Button variant="primary" label="Close" autoFocus onClick={() => void win.close()} />
      </div>
    </div>
  );
}

// A list of backups, newest first, with why each one was made and a Restore button on each row
// (the Backups window and Open or restore > A backup).
import type { Backup } from '@/api/types';
import { Button } from '@/components';
import { fmtBytes, fmtDateTimeWords } from '@/util/format';
import { backupReason } from './actions';

export function BackupTable({ rows, busy, onRestore }: { rows: Backup[]; busy: string | null; onRestore(b: Backup): void }) {
  return (
    <table className="sxt-filetable sxt-backuptable">
      <thead>
        <tr>
          <th>Made</th>
          <th>Why</th>
          <th className="sxt-right">Size</th>
          <th />
        </tr>
      </thead>
      <tbody>
        {rows.map((b) => (
          <tr key={b.id} data-backup={b.id} data-reason={b.reason}>
            <td className="sxt-nowrap">{fmtDateTimeWords(b.createdAt)}</td>
            <td className="sxt-muted">{backupReason(b)}</td>
            <td className="sxt-right sxt-num">{fmtBytes(b.sizeBytes)}</td>
            <td className="sxt-right">
              <Button size="sm" label="Restore..." onClick={() => onRestore(b)} busy={busy === b.id} disabled={!!busy} />
            </td>
          </tr>
        ))}
      </tbody>
    </table>
  );
}

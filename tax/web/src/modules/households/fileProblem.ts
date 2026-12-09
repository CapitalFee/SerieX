// What is wrong with a household file the server could not open: the `error` of its row in
// GET /api/households. The server words each case plainly (OpenErrorText in tax/server/internal/store)
// and the screens show its words, but they also need to know which case it is, because only a
// damaged file can be deleted without losing anything that still works:
//
//   newer      made by a newer SerieX Tax: the file is fine, it needs the newer version to open
//   restoring  a backup is replacing it right now: it opens again in a moment
//   damaged    not a SerieX Tax household file, changed by another program, or damaged
//   other      any other answer: nothing is suggested that could lose the file
//
// The summary has no code for the case yet, so it is told from the server's words.
import type { HouseholdSummary } from '@/api/types';

export type FileProblem = 'newer' | 'restoring' | 'damaged' | 'other';

/** The problem of a household file, or null when it opens. */
export function fileProblem(h: Pick<HouseholdSummary, 'error'> | null | undefined): FileProblem | null {
  const e = h?.error?.trim();
  if (!e) return null;
  if (/\bnewer\b/i.test(e)) return 'newer';
  if (/\bbeing restored\b/i.test(e)) return 'restoring';
  if (/damaged|couldn['’]t (read|open)|could not (read|open)|not a SerieX Tax household file|another program/i.test(e)) return 'damaged';
  return 'other';
}

/** True when deleting the file is the way out (it is damaged): the only case the screens suggest it. */
export function deleteSuggested(p: FileProblem | null): boolean {
  return p === 'damaged';
}

/** True when the file can be deleted at all (not while a backup is replacing it). */
export function canDelete(p: FileProblem | null): boolean {
  return p !== 'restoring';
}

/**
 * Why a backup of a household with this problem can't be restored in place of it, or '' when it
 * can: a restore in place first makes a safety copy of the current file, which needs to open it.
 */
export function noReplaceText(p: FileProblem | null): string {
  switch (p) {
    case null:
      return '';
    case 'newer':
      return 'This household was made by a newer SerieX Tax, so SerieX can’t make the safety copy a restore in place needs. Restore the backup as a new household, or update SerieX to open the household.';
    case 'restoring':
      return 'This household is being restored from a backup right now. Try again in a moment.';
    case 'damaged':
      return 'SerieX Tax can’t read the current file, so it can’t make the safety copy a restore in place needs. Restore the backup as a new household, then delete the damaged file.';
    default:
      return 'SerieX Tax can’t open the current file, so it can’t make the safety copy a restore in place needs. Restore the backup as a new household.';
  }
}

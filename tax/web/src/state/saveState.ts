// Save state of the open household for the footer: "Saving..." while a change is on its way to the
// server, "All saved" once every change arrived, or "Last change not saved" when a change could not
// reach the server or the server failed to save it. Fed by the API client, which reports every
// request that changes data (observeWrites); requests for other households (start screen actions)
// are not counted. A change the server refused because of what was typed (a 4xx answer such as
// "Enter a name") is shown by the screen that sent it and leaves the household as it was saved, so
// it does not change the footer.
import { create } from 'zustand';
import { getHouseholdId, observeWrites, type ApiError } from '@/api/client';

export interface SaveState {
  /** Changes sent and not answered yet. */
  pending: number;
  /** Message of the last change that could not be saved; cleared by the next change that works. */
  error: string | null;
  /** Time (ms) the last change was saved. */
  savedAt: number | null;
}

/** True when a failed change may be lost: the server could not be reached or failed itself. */
function notSaved(e: ApiError): boolean {
  return e.status === 0 || e.status >= 500 || e.code === 'unreachable';
}

export const useSaveState = create<SaveState>(() => ({ pending: 0, error: null, savedAt: null }));

/** Forget the counts (a household was opened or closed). */
export function resetSaveState(): void {
  useSaveState.setState({ pending: 0, error: null, savedAt: null });
}

observeWrites((e) => {
  const hid = getHouseholdId();
  if (!hid || e.household !== hid) return;
  if (e.phase === 'start') {
    useSaveState.setState((s) => ({ pending: s.pending + 1 }));
    return;
  }
  useSaveState.setState((s) => {
    const pending = Math.max(0, s.pending - 1);
    if (!e.error) return { pending, error: null, savedAt: Date.now() };
    return notSaved(e.error) ? { pending, error: e.error.message } : { pending };
  });
});

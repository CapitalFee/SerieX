// Per-household/year undo history. Only validated document, Details and plan bodies enter it;
// print-time identity requests never pass through this module.
import { create } from 'zustand';
import { api, ApiError, getHouseholdId } from '@/api/client';
import { checkWindowNavigation, useWindowStore } from '@/windows/windowStore';

export type HistoryTarget = { kind: 'section' | 'document' | 'plan'; year: number; id: string | number };
type SavedRecord = Record<string, any>;
export interface Change {
  id: string;
  label: string;
  at: string;
  target: HistoryTarget;
  before: SavedRecord | null;
  after: SavedRecord | null;
  beforeResult?: string;
  afterResult?: string;
}
interface Ledger { entries: Change[]; cursor: number }
const ledgers = new Map<string, Ledger>();
let operationTail: Promise<unknown> = Promise.resolve();
let travelling = false;
function serialize<T>(work: () => Promise<T>): Promise<T> {
  const result = operationTail.then(work, work);
  operationTail = result.then(() => undefined, () => undefined);
  return result;
}
const keyFor = (hid: string, year: number) => `sxt.history.${hid}.${year}`;
export const useHistory = create<{ version: number; busy: boolean; error: string | null }>(() => ({ version: 0, busy: false, error: null }));
const bump = () => useHistory.setState(s => ({ version: s.version + 1 }));
function ledger(hid: string, year: number): Ledger {
  const key = keyFor(hid, year);
  let value = ledgers.get(key);
  if (!value) {
    try {
      const saved = JSON.parse(sessionStorage.getItem(key) ?? 'null');
      if (saved && Array.isArray(saved.entries) && Number.isInteger(saved.cursor) && saved.cursor >= 0 && saved.cursor <= saved.entries.length) {
        value = { entries: saved.entries.slice(-50), cursor: Math.min(saved.cursor, 50) };
      }
    } catch { /* session storage is optional */ }
    value ??= { entries: [], cursor: 0 };
    ledgers.set(key, value);
  }
  return value;
}
function persist(hid: string, year: number) {
  try { sessionStorage.setItem(keyFor(hid, year), JSON.stringify(ledger(hid, year))); } catch { /* memory history still works */ }
  bump();
}
export function yearHistory(year: number | null): Ledger {
  const hid = getHouseholdId();
  return hid && year ? ledger(hid, year) : { entries: [], cursor: 0 };
}
const pathFor = (t: HistoryTarget) => `/y/${t.year}/${t.kind === 'section' ? 'sections' : t.kind === 'document' ? 'documents' : 'scenarios'}/${encodeURIComponent(t.id)}`;
const semantic = (t: HistoryTarget, r: SavedRecord | null) => r === null ? null : t.kind === 'section' ? { data: r.data ?? {} } : t.kind === 'document' ? { label: r.label, owner: r.owner, sort: r.sort ?? 0, data: r.data } : { name: r.name, sort: r.sort ?? 0, data: r.data };
function canonical(value: any): any {
  if (Array.isArray(value)) return value.map(canonical);
  if (value && typeof value === 'object') return Object.fromEntries(Object.keys(value).sort().map(k => [k, canonical(value[k])]));
  return value;
}
const same = (t: HistoryTarget, a: SavedRecord | null, b: SavedRecord | null) => JSON.stringify(canonical(semantic(t, a))) === JSON.stringify(canonical(semantic(t, b)));
async function read(hid: string, t: HistoryTarget): Promise<SavedRecord | null> {
  try { return await api.for(hid).get<SavedRecord>(pathFor(t)); }
  catch (e) { if (e instanceof ApiError && e.status === 404) return null; throw e; }
}
async function headline(hid: string, year: number): Promise<string | undefined> {
  try { return (await api.for(hid).get<{ resultBox: { headline: string } }>(`/y/${year}/result/box`)).resultBox.headline; }
  catch { return undefined; }
}

/** Capture the server's current copy before each user save. Failed saves never change history. */
export function withHistory<T extends SavedRecord | void>(target: HistoryTarget, label: string, save: (before: SavedRecord | null) => Promise<T>, household?: string): Promise<T> {
  const hid = household ?? getHouseholdId();
  const capture = !!hid && hid === getHouseholdId();
  return serialize(async () => {
  if (!hid || !capture) return save(null);
  const before = target.id === 0 ? null : await read(hid, target);
  const beforeResult = await headline(hid, target.year);
  const result = await save(before);
  const after = result ? structuredClone(result) : null;
  const actualTarget = { ...target, id: result && target.kind !== 'section' ? result.id : target.id };
  if (same(actualTarget, before, after)) return result;
  const entry: Change = { id: crypto.randomUUID(), label, at: new Date().toISOString(), target: actualTarget, before: structuredClone(before), after, beforeResult, afterResult: await headline(hid, target.year) };
  const l = ledger(hid, target.year);
  l.entries = [...l.entries.slice(0, l.cursor), entry].slice(-50);
  l.cursor = l.entries.length;
  persist(hid, target.year);
  return result;
  });
}

/** Apply only when the server still has the content history expects, using its latest revision. */
async function apply(hid: string, change: Change, redo: boolean) {
  const t = change.target;
  const desired = redo ? change.after : change.before;
  const expected = redo ? change.before : change.after;
  const current = await read(hid, t);
  if (!same(t, current, expected)) throw new ApiError(409, 'conflict', 'This item changed in another window. Your history was kept. Review the current item before trying again.');
  const client = api.for(hid);
  if (!desired) {
    if (t.kind === 'section') {
      await client.put(pathFor(t), { rev: current?.rev ?? 0, data: {} });
    } else if (current) await client.del(pathFor(t) + `?rev=${current.rev}`);
    return;
  }
  if (t.kind === 'section') {
    await client.put(pathFor(t), { rev: current?.rev ?? 0, data: desired.data ?? {} });
  } else if (current) {
    await client.put(pathFor(t), { ...semantic(t, desired), rev: current.rev });
  } else {
    await client.post(`/y/${t.year}/history/restore`, { kind: t.kind, record: desired });
  }
}
export async function travelHistory(year: number, direction: 'undo' | 'redo', refresh: () => Promise<unknown>, toIndex?: number): Promise<void> {
  const hid = getHouseholdId();
  if (!hid || travelling) return;
  travelling = true;
  try {
    const window = useWindowStore.getState().windows.find(w => w.kind === 'year' && w.props.year === year);
    if (window && !(await checkWindowNavigation(window.id))) return;
    if (getHouseholdId() !== hid) return;
    await serialize(async () => {
      useHistory.setState({ busy: true, error: null });
      try {
        const l = ledger(hid, year);
        const stop = direction === 'redo' ? Math.min(l.entries.length, l.cursor + 1) : Math.max(0, Math.min(l.cursor, toIndex ?? l.cursor - 1));
        while (l.cursor !== stop) {
          const index = direction === 'redo' ? l.cursor : l.cursor - 1;
          await apply(hid, l.entries[index], direction === 'redo');
          l.cursor += direction === 'redo' ? 1 : -1;
          persist(hid, year);
        }
        await refresh();
      } catch (e) {
        useHistory.setState({ error: e instanceof Error ? e.message : String(e) });
        await refresh();
      } finally { useHistory.setState({ busy: false }); }
    });
  } finally { travelling = false; }
}

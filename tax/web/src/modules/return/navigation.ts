import type { Target } from '@/api/engine';
import { openYear } from '@/state/session';
import { openWindow } from '@/windows/windowStore';

/** Keep the non-sensitive focus target until the destination's lazy module mounts. */
export function goToTaxTarget(year: number, target?: Target) {
  if (!target) { openYear(year, 'return'); return; }
  if (target.kind === 'people') { openWindow('people', { person: target.person, field: target.field }); return; }
  if (target.kind === 'help') { openWindow('words', { search: target.topic ?? target.field }); return; }
  const step = target.kind === 'document' ? 'documents' : target.kind === 'topic' ? 'details'
    : ['strategy', 'plan'].includes(target.kind) ? 'plan' : target.kind === 'print' ? 'print' : 'return';
  const detail = { year, target };
  try { sessionStorage.setItem('sxt.pendingTarget', JSON.stringify(detail)); } catch { /* Focus still works without storage. */ }
  openYear(year, step);
  window.setTimeout(() => window.dispatchEvent(new CustomEvent('sxt:target', { detail })), 150);
}

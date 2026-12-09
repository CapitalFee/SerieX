// Global keyboard shortcuts (same keys as SerieX Books and Payroll, plus the step keys of SerieX
// Tax). The listener runs in the window bubble phase, after window contents and the UI kit hotkeys:
// a key they handled (defaultPrevented) is left alone.
//   Alt+1 ... Alt+5   go to step 1 to 5 of the current year (Option on a Mac; matched by key
//                     position, so no symbol is typed)
//   Ctrl+K, "/"       search; Ctrl+F also searches (Edit > Find)
//   Ctrl+P            the Print and file step of the current year
//   F1                help; Ctrl+F4 closes the active window; Ctrl+Tab / Ctrl+F6 next window
//   Esc               closes the active window, but never a year window (its steps hold the work)
import { useEffect } from 'react';
import { openYear, useSession, yearKindOf } from '@/state/session';
import { hasSteps } from '@/state/taxYears';
import { STEPS } from '@/state/steps';
import { closeWindow, getActiveWindow, getTopModal, nextWindow, openWindow } from '@/windows/windowStore';
import { focusGlobalSearch } from './GlobalSearch';
import { travelHistory } from '@/state/history';
import { invalidateAll } from '@/api/hooks';

/** Ctrl+letter keys kept for SerieX windows: the browser default is suppressed. */
const RESERVED_CTRL = new Set(['KeyD', 'KeyE', 'KeyH', 'KeyM', 'KeyY', 'KeyQ', 'KeyG', 'KeyS', 'KeyL', 'KeyU']);

/** Frame chrome (bars, navigation, tabs): Escape there never closes the active window. */
const CHROME = '.sx-appbar, .sx-nav, .sx-wtabs, .sx-menubar, .sx-topbar';

function isEditable(t: EventTarget | null): boolean {
  if (!(t instanceof HTMLElement)) return false;
  if (t.isContentEditable) return true;
  const tag = t.tagName;
  if (tag === 'TEXTAREA' || tag === 'SELECT') return true;
  if (tag !== 'INPUT') return false;
  const type = (t as HTMLInputElement).type;
  return !['checkbox', 'radio', 'button', 'submit', 'reset', 'range', 'color', 'file'].includes(type);
}

function isInFrame(t: EventTarget | null): boolean {
  if (!(t instanceof Element)) return true;
  if (t === document.body || t === document.documentElement) return true;
  return !!t.closest('.sx-frame');
}

export function useGlobalShortcuts() {
  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if (e.defaultPrevented || e.isComposing) return;
      // Keys typed in message boxes and popups outside the frame are not ours.
      if (!isInFrame(e.target)) return;
      const session = useSession.getState();
      const active = getActiveWindow();
      const modal = getTopModal();
      const plain = !e.ctrlKey && !e.altKey && !e.metaKey;

      // Esc closes the active window when its content did not use the key; a year window stays open.
      if (e.key === 'Escape' && plain && !e.shiftKey) {
        if (!active || active.kind === 'year') return;
        if (e.target instanceof Element && e.target.closest(CHROME)) return;
        const winEl = e.target instanceof Element ? e.target.closest('[data-window-id]') : null;
        if (winEl && winEl.getAttribute('data-window-id') !== active.id) return;
        e.preventDefault();
        void closeWindow(active.id);
        return;
      }
      // Ctrl+F4 closes the active window.
      if (e.key === 'F4' && e.ctrlKey && !e.altKey && !e.metaKey) {
        e.preventDefault();
        if (active) void closeWindow(active.id);
        return;
      }
      // Ctrl+Tab / Ctrl+F6: next window (Shift: previous).
      if (e.ctrlKey && !e.altKey && !e.metaKey && (e.key === 'Tab' || e.key === 'F6')) {
        e.preventDefault();
        if (!modal) nextWindow(e.shiftKey ? -1 : 1);
        return;
      }
      if (e.key === 'F1' && plain) {
        e.preventDefault();
        if (!modal) openWindow('about', { help: true });
        return;
      }
      // Everything below needs an open household and no modal dialog.
      if (modal || !session.householdId) return;

      // The current year when it has steps (a year of last year's numbers has none).
      const stepYear = session.year && hasSteps(yearKindOf(session.year)) ? session.year : null;
      const control = (e.ctrlKey || e.metaKey) && !e.altKey;
      if (control && !isEditable(e.target) && (e.code === 'KeyZ' || e.code === 'KeyY')) {
        e.preventDefault();
        if (session.year) void travelHistory(session.year, e.code === 'KeyY' || e.shiftKey ? 'redo' : 'undo', invalidateAll);
        return;
      }
      if (e.key === 'F8' && !e.altKey && !e.ctrlKey && !e.metaKey && active?.props.step !== 'return') {
        e.preventDefault();
        if (stepYear) { openYear(stepYear, 'return'); setTimeout(() => window.dispatchEvent(new CustomEvent('sxt:findings',{detail:{year:stepYear}})),250); }
        return;
      }
      if (e.key === 'F6' && plain) {
        const regions = Array.from(document.querySelectorAll<HTMLElement>('[data-window-id] [role="tabpanel"], .sx-nav, .sx-gsearch-input, .sxt-steps')).filter(el => el.offsetParent !== null);
        if (regions.length) { e.preventDefault(); const current = regions.findIndex(el => el.contains(document.activeElement)); regions[(current + (e.shiftKey ? regions.length-1 : 1)) % regions.length]?.focus(); }
        return;
      }

      // Alt+1 ... Alt+5: the steps of the current year.
      if (e.altKey && !e.ctrlKey && !e.metaKey && !e.shiftKey && /^Digit[1-9]$/.test(e.code)) {
        const step = STEPS[Number(e.code.slice(5)) - 1];
        if (step && stepYear) {
          e.preventDefault();
          openYear(stepYear, step.id);
        }
        return;
      }
      // Ctrl+K (Cmd+K) and "/" focus the global search box.
      if ((e.ctrlKey || e.metaKey) && !e.altKey && !e.shiftKey && e.code === 'KeyK') {
        e.preventDefault();
        focusGlobalSearch();
        return;
      }
      if (e.key === '/' && plain && !isEditable(e.target)) {
        e.preventDefault();
        focusGlobalSearch();
        return;
      }
      // Typing in the search box keeps the normal text keys (Ctrl+A selects all...).
      if (e.target instanceof Element && e.target.closest('.sx-gsearch')) return;
      if (control && !e.shiftKey && (e.code === 'KeyF' || e.code === 'KeyP')) {
        e.preventDefault();
        if (e.code === 'KeyF') focusGlobalSearch(); else if (stepYear) openYear(stepYear,'print');
        return;
      }

      if (e.ctrlKey && !e.altKey && !e.metaKey && !e.shiftKey) {
        switch (e.code) {
          case 'KeyF':
            e.preventDefault();
            focusGlobalSearch();
            return;
          case 'KeyP':
            e.preventDefault();
            if (stepYear) openYear(stepYear, 'print');
            return;
          default:
            if (RESERVED_CTRL.has(e.code)) e.preventDefault();
            return;
        }
      }
    };
    window.addEventListener('keydown', onKey);
    return () => window.removeEventListener('keydown', onKey);
  }, []);
}

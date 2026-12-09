// Footer of the work area while a household is open: the not-tax-advice notice, where the current
// year's amounts and forms come from with the date they were checked, and the save state
// ("Saving...", "All saved", or what went wrong with the last change).
import { AlertTriangle, CheckCircle2, Loader2 } from 'lucide-react';
import { msgBox } from '@/components/dialogs';
import { useSession } from '@/state/session';
import { useSaveState } from '@/state/saveState';
import { taxYearFacts } from '@/state/taxYears';
import { NOT_ADVICE_NOTICE } from '@/state/notices';
import { openWindow } from '@/windows/windowStore';
import { useYearBox } from '@/api/engineHooks';

export function Footer() {
  const year = useSession((s) => s.year);
  const facts = taxYearFacts(year);
  const box = useYearBox(year);
  return (
    <footer className="sxt-footer sx-dimmable" aria-label="Notices and save state">
      <div className="sxt-footer-sources">
        <button
          type="button"
          className="sxt-footer-link"
          title="What this means"
          onClick={() => void msgBox({ title: 'Not tax advice', message: NOT_ADVICE_NOTICE, icon: 'info', width: 460 })}
        >
          Not tax advice
        </button>
        {box.data ? <><span className="sxt-footer-sep">·</span><span title={box.data.tables.text}>{box.data.tables.text}</span></> : facts && (
          <>
            <span className="sxt-footer-sep">·</span>
            <span title={facts.about}>{facts.amounts}</span>
            <span className="sxt-footer-sep">·</span>
            <span>{facts.forms}</span>
            <span className="sxt-footer-sep">·</span>
            <span>checked {facts.checked}</span>
          </>
        )}
        <span className="sxt-footer-sep">·</span>
        <button type="button" className="sxt-footer-link" onClick={() => openWindow('taxTables', year ? { year } : {})}>
          Sources
        </button>
      </div>
      <SaveStateText />
    </footer>
  );
}

function SaveStateText() {
  const pending = useSaveState((s) => s.pending);
  const error = useSaveState((s) => s.error);
  if (pending > 0)
    return (
      <span className="sxt-footer-save" aria-live="polite" data-save-state="saving">
        <Loader2 size={13} className="sxt-spin" /> Saving...
      </span>
    );
  if (error)
    return (
      <span className="sxt-footer-save sxt-footer-save-error" aria-live="polite" title={error} data-save-state="error">
        <AlertTriangle size={13} /> Last change not saved
        <span className="sxt-visually-hidden">: {error}</span>
      </span>
    );
  return (
    <span className="sxt-footer-save sxt-footer-save-ok" aria-live="polite" data-save-state="saved">
      <CheckCircle2 size={13} /> All saved
    </span>
  );
}

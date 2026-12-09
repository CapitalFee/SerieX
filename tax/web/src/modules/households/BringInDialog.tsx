import { useEffect, useMemo, useRef, useState } from 'react';
import { useBringInSources, useYearResult } from '@/api/engineHooks';
import { invalidateAll, useDocuments, useHouseholdSection, useSection } from '@/api/hooks';
import { api, getHouseholdId } from '@/api/client';
import type { BringInChoice, BringInResult } from '@/api/engine';
import { Button, EmptyState, ErrorBanner, Field, Select, Spinner, toast } from '@/components';
import { openYear } from '@/state/session';
import { useWindow } from '@/windows/WindowContext';
import './householdFields.css';

export interface BringInDialogProps { year: number; app?: 'payroll' | 'books'; document?: number; business?: string }

/** Reads the other local apps; the tax server chooses their configured addresses. */
export default function BringInDialog({ year, app = 'payroll', document, business }: BringInDialogProps) {
  const win = useWindow();
  const sources = useBringInSources(year);
  const people = useHouseholdSection('people');
  const docs = useDocuments(year);
  const businesses = useSection(year, 'business');
  const result = useYearResult(year);
  const review = useSection(year, 'review');
  const household = useRef(getHouseholdId()).current;
  const locked = !!result.data?.filed || !!review.data?.data?.signOff;
  const [sourceApp, setSourceApp] = useState(app);
  const [ref, setRef] = useState('');
  const [person, setPerson] = useState('taxpayer');
  const [targetDocument, setTargetDocument] = useState(document ? String(document) : '');
  const [targetBusiness, setTargetBusiness] = useState(business ?? '');
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');
  const [saved, setSaved] = useState<BringInResult | null>(null);
  const current = sources.data?.[sourceApp];
  const choices = current?.choices ?? [];
  const choice = choices.find((c) => c.ref === ref);
  const owners = useMemo(() => [{ value: 'taxpayer', label: people.data?.data?.taxpayer?.firstName || 'You' }, ...(people.data?.data?.spouse ? [{ value: 'spouse', label: people.data.data.spouse.firstName || 'Your spouse' }] : [])], [people.data]);
  useEffect(() => { win.setTitle(sourceApp === 'payroll' ? 'Bring in a W-2 from SerieX Payroll' : 'Bring in profit from SerieX Books'); }, [sourceApp]);
  useEffect(() => { if (!choices.some((c) => c.ref === ref)) setRef(choices[0]?.ref ?? ''); }, [choices, ref]);
  const selectedDoc = docs.data?.find((d) => String(d.id) === targetDocument);
  useEffect(() => { const initial = docs.data?.find((d) => d.id === document); if (initial && (initial.owner === 'taxpayer' || initial.owner === 'spouse')) setPerson(initial.owner); }, [document, docs.data]);
  const existingBusiness = businesses.data?.data?.businesses?.find((b) => b.id === targetBusiness);
  const linked = !!(choice?.linked || choice?.linkedBusiness);
  const choose = (c: BringInChoice) => { setRef(c.ref); setSaved(null); setError(''); };
  const save = async () => {
    if (!choice || locked) return;
    if (!household || getHouseholdId() !== household) { setError('This household is no longer open. Close this dialog and open it from the household you want to change.'); return; }
    setBusy(true); setError('');
    try {
      const out = linked
        ? await api.for(household).post<BringInResult>(`/y/${year}/bring-in/refresh`, choice.linked ? { document: choice.linked } : { business: choice.linkedBusiness })
        : await api.for(household).post<BringInResult>(`/y/${year}/bring-in`, { ref: choice.ref, person: existingBusiness?.owner || person, ...(sourceApp === 'payroll' && targetDocument ? { document: Number(targetDocument) } : {}), ...(sourceApp === 'books' && targetBusiness ? { business: targetBusiness } : {}) });
      if (getHouseholdId() === household) await invalidateAll();
      setSaved(out); toast(out.words, { kind: 'success' });
    } catch (e) { setError((e as Error).message); }
    finally { setBusy(false); }
  };
  return <div className="sxt-dlg" data-bring-in=""><div className="sxt-dlg-body sxt-household-fields">
    <p>Bring in amounts from another SerieX app on this computer. Nothing changes in the other app. Review the amounts against the tax papers before filing.</p>
    <ErrorBanner message={error} />
    {locked && <p className="sxt-note">Reopen the year or remove the preparer's sign-off before changing linked amounts.</p>}
    <Field label="Read from"><Select aria-label="Source app" value={sourceApp} onChange={(v) => { setSourceApp(v as 'payroll' | 'books'); setRef(''); setSaved(null); }} options={[{ value: 'payroll', label: 'SerieX Payroll · W-2' }, { value: 'books', label: 'SerieX Books · business profit' }]} width="100%" /></Field>
    {sources.isFetching && <Spinner label="Reading local SerieX sources…" />}
    {sources.error && <ErrorBanner message={(sources.error as Error).message} />}
    {current?.message && <div className="sxt-note" role="status">{current.message}</div>}
    {!sources.isFetching && current?.reachable && !choices.length && <EmptyState compact title="No source amounts found" message={`There are no ${sourceApp === 'payroll' ? 'W-2s' : 'readable business reports'} for ${year}. Check the company and year in ${current.name}, then refresh this list.`} />}
    {choices.length > 0 && <div className="sxt-interview-checklist" role="radiogroup" aria-label="Source to bring in">{choices.map((c) => <label key={c.ref} className="sxt-person-fields" style={{ alignItems: 'flex-start' }}><input type="radio" name="bring-in-source" checked={ref === c.ref} onChange={() => choose(c)} /><span><strong>{c.name}</strong>{sourceApp === 'payroll' && <span> · {c.companyName}</span>}<br /><small>{c.words}</small>{(c.linked || c.linkedBusiness) && <span> · Already linked</span>}</span></label>)}</div>}
    {choice && !linked && <>
      <Field label={sourceApp === 'payroll' ? 'Whose W-2 is this?' : 'Whose business is this?'}><Select aria-label="Owner of source amounts" value={existingBusiness?.owner || person} disabled={!!existingBusiness} onChange={(v) => { setPerson(v); setTargetDocument(''); }} options={owners} width="100%" /></Field>
      {sourceApp === 'payroll' ? <Field label="Where should the W-2 go?"><Select aria-label="W-2 to replace" value={targetDocument} onChange={setTargetDocument} options={[{ value: '', label: 'Add a new W-2' }, ...(docs.data ?? []).filter((d) => d.kind === 'w2' && d.owner === person && (d.data.status === 'expected' || d.data.status === 'estimate')).map((d) => ({ value: String(d.id), label: `Replace ${d.label} · ${d.data.status}` }))]} width="100%" />{selectedDoc && <small>The paper replaces this estimate or expected document.</small>}</Field>
        : <><p className="sxt-interview-note">Use this only for a sole proprietor's business reported on Schedule C. Company net profit already includes its income and expenses. Do not enter the same receipts, Forms 1099, or expenses again. This does not bring in a partnership, S corporation, or rental return.</p><Field label="Where should the profit go?"><Select aria-label="Business to receive profit" value={targetBusiness} onChange={setTargetBusiness} options={[{ value: '', label: 'Add a new business' }, ...(businesses.data?.data?.businesses ?? []).map((b) => ({ value: b.id, label: b.name || b.description || 'Business' }))]} width="100%" /></Field></>}
    </>}
    {linked && <p>This source is already linked. Refresh checks its current amounts, shows any changed boxes for confirmation, and updates the existing entry.</p>}
    {saved && <div className="sxt-interview-note" role="status"><b>{saved.words}</b>{saved.changed.length > 0 && <ul>{saved.changed.map((change, i) => <li key={i}>{change}</li>)}</ul>}<Button label={saved.document ? 'Open Documents' : 'Open business details'} onClick={() => { openYear(year, saved.document ? 'documents' : 'details'); void win.close(true); }} /></div>}
  </div><div className="sxt-dlg-foot"><Button label="Refresh the list" disabled={busy || sources.isFetching} onClick={() => void sources.refetch()} /><span className="sxt-grow" /><Button label={linked ? 'Refresh linked amounts' : 'Bring in selected amounts'} variant="primary" busy={busy} disabled={!choice || locked || !!saved} onClick={() => void save()} /><Button label="Close" disabled={busy} onClick={() => void win.close()} /></div></div>;
}

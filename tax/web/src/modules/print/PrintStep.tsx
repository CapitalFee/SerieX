import { lazy, Suspense, useEffect, useMemo, useState } from 'react';
import { CheckCircle2, CircleAlert, Clock3, FileDown, Printer } from 'lucide-react';
import { useScenarios, useSection, saveSection, invalidateAll } from '@/api/hooks';
import { forgetIdentity, markFiled, reopenYear, savePlanningReport, savePrintFile, signOffReturn, undoSignOffReturn, usePrintPackage, useRememberedIdentity, useYearResult } from '@/api/engineHooks';
import type { PrintFile, PrintPackage, ReportRequest, SaveRequest, Target, VoucherChoice } from '@/api/engine';
import type { Print } from '@/api/model';
import { Button, Spinner, showDialog, confirmBox, toast } from '@/components';
import { openWindow } from '@/windows/windowStore';
import { goToTaxTarget } from '@/modules/return/navigation';
import { localIso } from '@/util/format';
import IdentityDialog from './IdentityDialog';
import './print.css';

const PdfPreview = lazy(() => import('./PdfPreview'));
const money = (n: number) => new Intl.NumberFormat('en-US', { style: 'currency', currency: 'USD', maximumFractionDigits: 0 }).format(n);
const dateWords = (s: string) => { const d = new Date(s.length === 10 ? `${s}T12:00:00` : s); return Number.isNaN(d.getTime()) ? s : d.toLocaleDateString('en-US', { month: 'short', day: 'numeric', year: 'numeric' }); };

/** Print and file never alters return figures. Every readiness check comes from the server. */
export default function PrintStep({ year }: { year: number }) {
  const [what, setWhat] = useState<'return' | 'plan' | 'extension'>('return');
  const [plan, setPlan] = useState(0);
  const [copy, setCopy] = useState<'draft' | 'final'>('draft');
  const [selectedFile, setSelectedFile] = useState('irs');
  const [busy, setBusy] = useState('');
  const [error, setError] = useState('');
  const [saved, setSaved] = useState('');
  const plans = useScenarios(year);
  const planning = useSection(year, 'planning');
  const result = useYearResult(year);
  const packageQuery = usePrintPackage(year, what === 'plan' && !plan ? 'return' : what, what === 'plan' && plan ? plan : undefined);
  const identity = useRememberedIdentity();
  const pk = packageQuery.data;
  const [voucherKind, setVoucherKind] = useState('none');
  const [voucherAmounts, setVoucherAmounts] = useState<string[]>(['0', '0', '0', '0']);

  useEffect(() => {
    const chosen = Number(planning.data?.data?.chosenPlan ?? 0);
    if (!plan && (chosen || plans.data?.length)) setPlan(chosen || plans.data![0].id);
  }, [plan, plans.data, planning.data]);
  useEffect(() => {
    if (pk?.vouchers) {
      setVoucherKind(pk.vouchers.choice || 'none');
      setVoucherAmounts(pk.vouchers.next.map((v) => String(v.chosen)));
    }
  }, [year, pk?.vouchers?.choice, JSON.stringify(pk?.vouchers?.next)]);
  const previewFiles = pk?.files.filter((file) => file.needed && file.id !== 'report') ?? [];
  const preview = previewFiles.find((file) => file.id === selectedFile)?.id ?? previewFiles[0]?.id ?? '';

  const vouchers: VoucherChoice = useMemo(() => ({ kind: voucherKind, amounts: voucherAmounts.filter((_, i) => pk?.vouchers?.next[i]?.ahead).map((v) => Number(v) || 0) }), [voucherKind, voucherAmounts, pk?.vouchers]);
  const previewRequest: SaveRequest | null = useMemo(() => pk?.planning || !preview ? null : ({
    file: preview, copy: what === 'plan' ? 'plan' : preview === 'corrected' ? 'final' : 'draft',
    plan: what === 'plan' ? plan : undefined, remember: false, vouchers,
  }), [pk?.planning, preview, what, plan, vouchers]);

  const navigate = (target?: Target) => {
    goToTaxTarget(year, target);
  };
  const run = async (label: string, fn: () => Promise<void>) => {
    setBusy(label); setError('');
    try { await fn(); } catch (e) { setError((e as Error).message); } finally { setBusy(''); }
  };
  const report = async () => {
    await showDialog<null>({ title: `Save planning report · ${year}`, width: 750, cancelValue: null,
      render: (close) => <ReportDialog year={year} initialPlan={plan} onDone={() => { close(null); void invalidateAll(); }} /> });
  };
  const saveFiles = async (files: PrintFile[]) => {
    if (!pk || !files.length) return;
    if (vouchers.kind === 'chosen' && vouchers.amounts.some((n) => !Number.isInteger(n) || n < 0)) { setError('Enter zero or a positive amount in whole dollars for each estimated payment.'); return; }
    if (copy === 'final' && what !== 'plan' && files.some((f) => f.id !== 'corrected')) {
      if (!pk.finalReady) {
        const first = pk.checks.find((c) => !c.ok);
        setError(first?.words ?? 'Finish the checks before saving a final copy.');
        navigate(first?.fix);
        return;
      }
      const names = await showDialog<string[] | null>({ title: `Save final copy · ${year} ${what === 'extension' ? 'extension' : 'return'}`, width: 800, cancelValue: null,
        render: (close) => <IdentityDialog year={year} rows={pk.identity} files={files} vouchers={vouchers} onDone={close} /> });
      if (names?.length) setSaved(`Saved ${names.map((n) => `'${n}'`).join(' and ')}. These files contain Social Security numbers: keep them somewhere safe. Open them in your PDF reader and print at actual size (100%), not 'fit to page'. Then follow page 1 of your copy to sign and mail.`);
      return;
    }
    await run('Saving files', async () => {
      const names: string[] = [];
      for (const f of files) {
        const out = await savePrintFile(year, { file: f.id, copy: what === 'plan' ? 'plan' : f.id === 'corrected' ? 'final' : copy, plan: what === 'plan' ? plan : undefined, remember: false, vouchers }, f.fileName);
        names.push(out.fileName);
        setSaved(`Saved ${names.map((n) => `'${n}'`).join(' and ')}.`);
      }
      if (what !== 'plan' && copy === 'draft') setSaved((s) => `${s} This draft is for checking. Come back for the final copy once the IRS forms are final and nothing is left to replace or answer.`);
      if (what === 'plan') setSaved((s) => `${s} PLAN · NOT FOR FILING. A plan is a what-if, not your return.`);
    });
  };
  const filedDialog = async () => {
    if (!pk) return;
    await showDialog<null>({ title: pk.filed ? `Reopen ${year}` : `Mark ${year} as filed`, width: 650, cancelValue: null,
      render: (close) => <FilingDialog year={year} filed={!!pk.filed} today={result.data?.today ?? localIso(new Date())} onDone={() => close(null)} /> });
  };

  if (packageQuery.isLoading && !pk) return <Spinner center label="Checking the return and preparing the files…" />;
  if (packageQuery.error && !pk) return <div className="sxt-workspace"><div className="sxt-error" role="alert">{(packageQuery.error as Error).message}</div><Button label="Try again" onClick={() => void packageQuery.refetch()} /></div>;
  if (!pk) return null;
  const needed = pk.files.filter((f) => f.needed && f.id !== 'report');
  return <div className="sxt-workspace sxt-print-step">
    {!pk.planning && <div className="sxt-toolbar sxt-print-choice" role="group" aria-label="What do you want to print?">
      <strong>What do you want to print?</strong>
      {([['return', `My ${year} return, for filing`], ['plan', 'A plan, as a practice copy'], ['extension', 'More time to file']] as const).map(([value, label]) => <label key={value}><input type="radio" name={`print-${year}`} value={value} checked={what === value} disabled={!!busy || (value === 'plan' && !plans.data?.length)} onChange={() => { setWhat(value); setError(''); setSaved(''); }} />{label}</label>)}
      {what === 'plan' && <label>Plan<select value={plan} onChange={(e) => setPlan(Number(e.target.value))}>{plans.data?.map((p) => <option key={p.id} value={p.id}>{p.name}</option>)}</select></label>}
    </div>}
    {pk.plan && <div className="sxt-print-planband">{pk.plan.band}</div>}
    {pk.filed && <div className="sxt-print-notice">Filed {dateWords(pk.filed.date)} · read-only. <Button label="Reopen…" onClick={() => void filedDialog()} /></div>}
    {pk.changed && <div className="sxt-print-warning" role="status">{pk.changed.words}<Button label="See what changed" onClick={() => navigate({ kind: 'line' })} /></div>}
    {pk.reopened && <details className="sxt-print-warning"><summary>Corrected figures · reopened {dateWords(pk.reopened.at)}</summary><p>{pk.reopened.words}</p><p>{pk.reopened.reason}</p><table><thead><tr><th>Line</th><th>As filed</th><th>Corrected</th></tr></thead><tbody>{pk.reopened.lines.map((l) => <tr key={l.id}><td>{l.label}</td><td>{money(l.last)}</td><td>{money(l.this)}</td></tr>)}</tbody></table></details>}
    {error && <div className="sxt-error" role="alert">{error}</div>}
    {saved && <div className="sxt-print-saved" role="status">{saved}</div>}
    {packageQuery.error && <div role="alert" className="sxt-error">The latest checks could not be read: {(packageQuery.error as Error).message}</div>}
    <div className="sxt-print-columns">
      <aside className="sxt-panel sxt-print-checks">
        <h3>Before you print</h3>
        {pk.message && <p>{pk.message}</p>}
        {pk.checks.map((c) => <div className={`sxt-print-checkrow${c.ok ? '' : ' sxt-print-checkrow-open'}`} key={c.id}>
          {c.ok ? <CheckCircle2 size={17} aria-label="Passed" /> : <CircleAlert size={17} aria-label="Still needed" />}
          <span>{c.words}</span>
          {!c.ok && c.fix && <Button small label="Fix" onClick={() => navigate(c.fix)} />}
        </div>)}
        {!pk.planning && <fieldset className="sxt-print-copy"><legend>Copy</legend>
          {what === 'plan' ? <p>Plan copy: PLAN · NOT FOR FILING on every page.</p> : <>
            <label className="sxt-print-check"><input type="radio" name={`copy-${year}`} checked={copy === 'draft'} onChange={() => setCopy('draft')} />Draft: DRAFT on every page</label>
            <label className="sxt-print-check"><input type="radio" name={`copy-${year}`} checked={copy === 'final'} onChange={() => setCopy('final')} />Final, to sign and mail</label>
            {!pk.finalReady && <p className="sxt-print-muted">Still needed: {pk.checks.filter((c) => !c.ok).map((c) => c.words).join(' · ')}</p>}
          </>}
        </fieldset>}
        <div className="sxt-print-dates">{pk.dates.map((d) => <div key={d.kind}><Clock3 size={14} aria-hidden="true" /><span><b>{d.label}</b><br />{d.words}{d.status !== 'final' && <small>Source status: {d.status}</small>}</span></div>)}</div>
        {!pk.planning && identity.data?.remembered && <div className="sxt-print-remembered"><h4>Numbers remembered on this computer</h4>{identity.data.people.map((p) => <p key={p.person}>{p.name ?? p.person}: {p.ssn}{p.ipPin && <> · {p.ipPinWords ?? 'Identity Protection PIN remembered'}</>}</p>)}{identity.data.outside.map((p) => <p key={p.key}>{p.label}: {p.ssn}</p>)}{identity.data.refund && <p>{identity.data.refund}</p>}<Button small label="Forget remembered numbers…" onClick={() => void run('Forgetting numbers', async () => { if (await confirmBox('Forget the identity numbers remembered on this computer? This does not change any PDF already saved.')) await forgetIdentity(); })} /></div>}
        {identity.data?.words && <p className="sxt-print-muted">{identity.data.words}</p>}
      </aside>
      <section className="sxt-panel sxt-print-files">
        <h3>Files to save</h3>
        {pk.files.map((f, i) => <article key={f.id} className={`sxt-print-file${preview === f.id ? ' sxt-print-file-active' : ''}`}>
          <div className="sxt-print-file-title"><FileDown size={18} aria-hidden="true" /><h4>{i + 1} {f.title}</h4>{f.needed && f.pages > 0 && <span>{f.pages} pages</span>}</div>
          <p>{f.contents || f.words}</p>
          {f.contents && f.words && <p className="sxt-print-muted">{f.words}</p>}
          {f.needed && <div className="sxt-toolbar">
            {f.id !== 'report' && <Button small label="Preview" onClick={() => setSelectedFile(f.id)} disabled={!!busy} />}
            <Button small label={f.id === 'report' ? 'Save planning report…' : copy === 'final' && !pk.finalReady && what !== 'plan' ? `Save final copy (${pk.toDo} to do)` : 'Save…'} onClick={() => f.id === 'report' ? void report() : void saveFiles([f])} disabled={!!busy || (what === 'plan' && !plan)} />
          </div>}
        </article>)}
        {needed.length > 0 && <Button variant="primary" icon={Printer} label={what === 'plan' ? 'Save plan PDF…' : copy === 'final' ? pk.finalReady ? 'Save final copy…' : `Save final copy (${pk.toDo} to do)` : 'Save draft PDF…'} busy={!!busy} onClick={() => void saveFiles(needed)} />}
        {!pk.planning && what === 'return' && <details className="sxt-print-forms"><summary>Forms in IRS attachment order ({pk.forms.length})</summary>{pk.forms.map((f) => <div key={f.id} title={f.why}><label><input type="checkbox" checked readOnly disabled={f.required} />{f.title}{f.sequence ? ` (${f.sequence})` : ''}</label><span>{f.pages} pages{f.copies > 1 ? ` · ${f.copies} copies` : ''}{f.draft ? ' · IRS draft' : ''}</span><small>{f.why}</small></div>)}</details>}
        {pk.vouchers && what === 'return' && !pk.planning && <VoucherSettings year={year} info={pk.vouchers} kind={voucherKind} setKind={setVoucherKind} amounts={voucherAmounts} setAmounts={setVoucherAmounts} disabled={!!pk.filed || !!busy} />}
        {what === 'extension' && !pk.planning && <ExtensionSettings year={year} disabled={!!pk.filed || !!busy} />}
        {!pk.planning && what === 'return' && <div className="sxt-print-filing"><Button label={pk.filed ? 'Reopen year…' : 'Mark as filed…'} onClick={() => void filedDialog()} disabled={!!busy} /></div>}
        {!pk.planning && what === 'return' && <SignOffPanel year={year} filed={!!pk.filed} />}
        <h4>Saved copies</h4>
        {!pk.copies.length ? <p className="sxt-print-muted">None yet.</p> : <div className="sxt-print-saved-list">{pk.copies.map((c, i) => <article key={`${c.at}:${i}`}><b>{c.fileName}</b><span>{dateWords(c.at)} · {c.copy}{c.plan ? ` · ${c.plan}` : ''} · {c.pages} pages</span><span>{c.owed > 0 ? `You owe ${money(c.owed)}` : `Refund ${money(c.refund)}`} · total tax {money(c.totalTax)}</span>{c.outOfDate && <span className="sxt-print-old">Out of date · {c.reason}</span>}</article>)}</div>}
      </section>
      {!pk.planning && <Suspense fallback={<Spinner label="Loading the PDF viewer…" />}><PdfPreview year={year} request={previewRequest} version={result.data?.key ?? ''} onLine={(line) => navigate({ kind: 'line', line })} /></Suspense>}
    </div>
    <p className="sxt-print-bottom-notice">{pk.notice}</p>
    <p className="sxt-print-muted">Your state return is separate. Not tax advice.</p>
  </div>;
}

function SignOffPanel({ year, filed }: { year: number; filed: boolean }) {
  const review = useSection(year, 'review');
  const [name, setName] = useState('');
  const [note, setNote] = useState('');
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');
  const data = review.data?.data;
  if (!data?.preparerMode) return null;
  const signOff = data.signOff;
  const save = async (unlock = false) => {
    setError(''); setBusy(true);
    try {
      if (unlock) await undoSignOffReturn(year);
      else { await signOffReturn(year, { name: name.trim(), note: note.trim() }); setName(''); setNote(''); }
    } catch (e) { setError((e as Error).message); } finally { setBusy(false); }
  };
  return <section className="sxt-print-settings" aria-label="Preparer sign-off" id={`sxt-sign-off-${year}`}>
    <h4>Preparer sign-off</h4>
    {error && <p className="sxt-error" role="alert">{error}</p>}
    {signOff ? <><p>Signed off by {signOff.name} on {dateWords(signOff.at)}.</p>{signOff.note && <p>{signOff.note}</p>}<p className="sxt-print-muted">The return is locked for changes. Unlock it before changing documents or details.</p><Button label="Unlock for changes" disabled={filed} busy={busy} onClick={() => void save(true)} /></> : <form onSubmit={(e) => { e.preventDefault(); void save(); }}><p>A final copy in preparer mode needs a sign-off after the return has been checked.</p><label className="sxt-print-field">Preparer name<input required maxLength={120} value={name} disabled={busy || filed} onChange={(e) => setName(e.target.value)} /></label><label className="sxt-print-field">Review note (optional)<textarea maxLength={5000} value={note} disabled={busy || filed} onChange={(e) => setNote(e.target.value)} /></label><Button type="submit" label="Sign off this return" busy={busy} disabled={filed || !name.trim()} /></form>}
  </section>;
}

function VoucherSettings({ year, info, kind, setKind, amounts, setAmounts, disabled }: {
  year: number; info: NonNullable<PrintPackage['vouchers']>; kind: string; setKind: (v: string) => void; amounts: string[]; setAmounts: (v: string[]) => void; disabled: boolean;
}) {
  const print = useSection(year, 'print');
  const profile = useSection(year, 'profile');
  const [applied, setApplied] = useState('');
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');
  useEffect(() => setApplied(String(info.applied)), [info.applied]);
  const save = async () => {
    setBusy(true); setError('');
    try {
      const existing = print.data;
      const data: Print = { rememberIdentity: false, copy: '', vouchers: { choice: 'none', amount1: 0, amount2: 0, amount3: 0, amount4: 0 }, extension: { include: false, paying: 0, outOfCountry: false }, history: [], filed: null, reopened: [], ...existing?.data };
      const dollars = amounts.map(Number);
      if (dollars.some((n) => !Number.isInteger(n) || n < 0) || !Number.isFinite(Number(applied)) || Number(applied) < 0) throw new Error('Enter zero or a positive amount in whole dollars for each voucher. The refund applied to next year may include cents.');
      await saveSection(year, 'print', existing?.rev ?? 0, { ...data, vouchers: { choice: kind as Print['vouchers']['choice'], amount1: Math.round((dollars[0] || 0) * 100), amount2: Math.round((dollars[1] || 0) * 100), amount3: Math.round((dollars[2] || 0) * 100), amount4: Math.round((dollars[3] || 0) * 100) } });
      if (profile.data?.data && Number(applied) !== info.applied) await saveSection(year, 'profile', profile.data.rev, { ...profile.data.data, refund: { ...profile.data.data.refund, applyToNextYear: Math.round(Number(applied) * 100) } });
      await invalidateAll(); toast('Payment voucher choices saved.');
    } catch (e) { setError((e as Error).message); await invalidateAll(); } finally { setBusy(false); }
  };
  return <details className="sxt-print-settings"><summary>Vouchers and payments</summary>
    <p>{info.words}</p><p>{info.rule}</p>
    {info.thisYear.map((v) => <p key={v.n}>Installment {v.n}: {money(v.amount)} · {v.words}</p>)}
    <fieldset disabled={disabled || busy}><legend>{info.nextYear} estimated tax vouchers</legend>
      {[['none', 'None'], ['safe', 'The safe amount in four parts'], ['chosen', 'Amounts you choose']].map(([v, label]) => <label className="sxt-print-check" key={v}><input type="radio" name={`vouchers-${year}`} checked={kind === v} onChange={() => setKind(v)} />{label}</label>)}
      {kind !== 'none' && info.next.map((v, i) => <label className="sxt-print-field" key={v.n}>Installment {v.n} · {v.words}{kind === 'safe' ? <span>{money(v.amount)}</span> : <input aria-label={`Installment ${v.n} amount`} type="number" min="0" step="1" value={amounts[i] ?? '0'} onChange={(e) => setAmounts(amounts.map((n, j) => j === i ? e.target.value : n))} />}</label>)}
      <label className="sxt-print-field">Apply part of your refund to {info.nextYear} estimated tax (line 36)<input type="number" min="0" step="0.01" value={applied} onChange={(e) => setApplied(e.target.value)} /></label>
      <Button label="Save payment choices" busy={busy} onClick={() => void save()} />
    </fieldset>{error && <div className="sxt-error" role="alert">{error}</div>}
    <p className="sxt-print-muted">You can pay online at IRS.gov/payments instead; then don't mail a voucher. Only vouchers whose due date is still ahead print.</p>
  </details>;
}

function ExtensionSettings({ year, disabled }: { year: number; disabled: boolean }) {
  const print = useSection(year, 'print');
  const [paying, setPaying] = useState('0');
  const [abroad, setAbroad] = useState(false);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');
  useEffect(() => { setPaying(String((print.data?.data?.extension?.paying ?? 0) / 100)); setAbroad(print.data?.data?.extension?.outOfCountry ?? false); }, [print.data]);
  const save = async () => {
    setBusy(true); setError('');
    try {
      if (!Number.isFinite(Number(paying)) || Number(paying) < 0) throw new Error('Enter zero or a positive amount to pay.');
      const existing = print.data;
      const data: Print = { rememberIdentity: false, copy: '', vouchers: { choice: 'none', amount1: 0, amount2: 0, amount3: 0, amount4: 0 }, extension: { include: false, paying: 0, outOfCountry: false }, history: [], filed: null, reopened: [], ...existing?.data };
      await saveSection(year, 'print', existing?.rev ?? 0, { ...data, extension: { include: true, paying: Math.round(Number(paying) * 100), outOfCountry: abroad } });
      await invalidateAll(); toast('Extension details saved.');
    } catch (e) { setError((e as Error).message); } finally { setBusy(false); }
  };
  return <div className="sxt-print-settings"><h4>More time to file</h4><p>An extension gives more time to file, not to pay. Interest and penalties run on tax not paid by the payment due date shown on the left.</p>
    <fieldset disabled={disabled || busy}><label className="sxt-print-field">Amount you will pay with Form 4868<input type="number" min="0" step="0.01" value={paying} onChange={(e) => setPaying(e.target.value)} /></label><label className="sxt-print-check"><input type="checkbox" checked={abroad} onChange={(e) => setAbroad(e.target.checked)} />You qualify for the automatic extension for taxpayers abroad</label><Button label="Save extension details" onClick={() => void save()} busy={busy} /></fieldset>{error && <p className="sxt-error" role="alert">{error}</p>}
  </div>;
}

function FilingDialog({ year, filed, today, onDone }: { year: number; filed: boolean; today: string; onDone: () => void }) {
  const [date, setDate] = useState(today);
  const [method, setMethod] = useState('mail');
  const [note, setNote] = useState('');
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');
  const save = async () => {
    setBusy(true); setError('');
    try {
      if (filed) { if (!note.trim()) throw new Error('Enter why you are reopening this year.'); await reopenYear(year, { reason: note.trim() }); }
      else await markFiled(year, { date, method, note });
      onDone();
    } catch (e) { setError((e as Error).message); } finally { setBusy(false); }
  };
  return <form className="sxt-print-dialog" onSubmit={(e) => { e.preventDefault(); void save(); }}>
    {error && <div className="sxt-error" role="alert">{error}</div>}
    {filed ? <><p>If you already filed, a change needs an amended return (Form 1040-X), which SerieX can't make yet. SerieX keeps what you filed and shows the corrected figures next to it.</p><label className="sxt-print-field">Why are you reopening the year?<textarea value={note} required onChange={(e) => setNote(e.target.value)} disabled={busy} /></label></> : <><p>This records how you filed. It doesn't send the return anywhere. The year becomes read-only until you reopen it.</p><label className="sxt-print-field">When did you file?<input type="date" required max={today} value={date} onChange={(e) => setDate(e.target.value)} disabled={busy} /></label><fieldset disabled={busy}><legend>How?</legend>{[['mail', 'I mailed the printed return'], ['service', 'A filing service or a tax professional filed it'], ['other', 'Other']].map(([v, label]) => <label className="sxt-print-check" key={v}><input type="radio" name="filing-method" checked={method === v} onChange={() => setMethod(v)} />{label}</label>)}</fieldset><label className="sxt-print-field">Note (optional)<textarea value={note} onChange={(e) => setNote(e.target.value)} disabled={busy} /></label></>}
    <div className="sx-dlg-buttons"><Button label="Cancel" onClick={onDone} disabled={busy} /><Button type="submit" variant="primary" label={filed ? 'Reopen year' : 'Mark as filed'} busy={busy} /></div>
  </form>;
}

const REPORT_SECTIONS = [['atGlance', 'At a glance and what to do and when'], ['steps', 'Each step explained'], ['investments', 'Investments to sell'], ['compare', 'Plans compared'], ['twoYears', 'This year and next'], ['income', 'Where your income sits'], ['leftOut', 'What this plan leaves out'], ['sources', 'Assumptions, estimates, sources and dates']];
function ReportDialog({ year, initialPlan, onDone }: { year: number; initialPlan: number; onDone: () => void }) {
  const plans = useScenarios(year);
  const [plan, setPlan] = useState(initialPlan);
  const [compare, setCompare] = useState<number[]>([]);
  const [sections, setSections] = useState(REPORT_SECTIONS.map(([id]) => id));
  const [note, setNote] = useState('');
  const [byPerson, setByPerson] = useState(false);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');
  const save = async () => {
    if (!sections.length) { setError('Choose at least one section for the report.'); return; }
    setBusy(true); setError('');
    try {
      const request: ReportRequest = { plan, compare, sections, note, byPerson };
      const out = await savePlanningReport(year, request, `${year} tax plan - PLAN.pdf`);
      await invalidateAll(); toast(`Saved '${out.fileName}'. PLAN · NOT FOR FILING.`); onDone();
    } catch (e) { setError((e as Error).message); } finally { setBusy(false); }
  };
  return <form className="sxt-print-dialog" onSubmit={(e) => { e.preventDefault(); void save(); }}>
    <p>The report is a what-if, not your return. It includes the plan, dated steps and the assumptions behind the figures.</p>
    {error && <div className="sxt-error" role="alert">{error}</div>}
    {!plans.data?.length && <p>Create a plan in the Plan step before making a planning report.</p>}
    <fieldset disabled={busy}><label className="sxt-print-field">Plan<select value={plan} onChange={(e) => setPlan(Number(e.target.value))}><option value={0}>Chosen plan</option>{plans.data?.map((p) => <option key={p.id} value={p.id}>{p.name}</option>)}</select></label>
      <legend>Report options</legend><div className="sxt-print-report-sections">{REPORT_SECTIONS.map(([id, label]) => <label className="sxt-print-check" key={id}><input type="checkbox" checked={sections.includes(id)} onChange={(e) => setSections(e.target.checked ? [...sections, id] : sections.filter((s) => s !== id))} />{label}</label>)}</div>
      <h4>Compare with</h4>{plans.data?.filter((p) => p.id !== plan).map((p) => <label key={p.id} className="sxt-print-check"><input type="checkbox" checked={compare.includes(p.id)} onChange={(e) => setCompare(e.target.checked ? [...compare, p.id] : compare.filter((id) => id !== p.id))} />{p.name}</label>)}
      <label className="sxt-print-check"><input type="checkbox" checked={byPerson} onChange={(e) => setByPerson(e.target.checked)} />Show amounts by person</label>
      <label className="sxt-print-field">Note to the household (optional)<textarea value={note} maxLength={5000} onChange={(e) => setNote(e.target.value)} /></label>
    </fieldset>
    <div className="sx-dlg-buttons"><Button label="Cancel" onClick={onDone} disabled={busy} /><Button type="submit" variant="primary" label="Save planning report…" busy={busy} disabled={!plans.data?.length} /></div>
  </form>;
}

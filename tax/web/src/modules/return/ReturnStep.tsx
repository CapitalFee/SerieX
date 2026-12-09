import { useEffect, useMemo, useRef, useState } from 'react';
import { Button, EmptyState, SidePanel, Spinner, msgBox, promptBox, toast, useHotkeys } from '@/components';
import type { Finding, FindingButton, FormView, Line, Target, YearResult } from '@/api/engine';
import { decideFinding, deleteLineNote, saveLineNote, signOffReturn, typeOverLine, undoFindingDecision, undoTypeOver, useFollowUp, useFormLines, useYearResult } from '@/api/engineHooks';
import { invalidateAll, saveSection, useScenarios, useSection, useYearBundle } from '@/api/hooks';
import { api, getHouseholdId } from '@/api/client';
import type { Review } from '@/api/model';
import type { Section } from '@/api/types';
import { openYear } from '@/state/session';
import { openWindow } from '@/windows/windowStore';
import { goToTaxTarget } from './navigation';
import { formatExplanationInput, formatReturnLine } from './lineFormat';
import './return.css';

const money = (n: number) => new Intl.NumberFormat('en-US', { style: 'currency', currency: 'USD', maximumFractionDigits: 0 }).format(n);
const cents = (n: number) => new Intl.NumberFormat('en-US', { style: 'currency', currency: 'USD' }).format(n / 100);
const KIND_WORDS: Record<string, string> = { fix: '■ Fix', waiting: '◷ Waiting', check: '▲ Please check', notCovered: '○ Not covered', save: '$ Ways to save', note: 'ⓘ Note' };

function getView(): 'summary' | 'form' {
  try { return localStorage.getItem('sxt.returnView') === 'form' ? 'form' : 'summary'; } catch { return 'summary'; }
}

/** The return is read only. A plan changes the view, never the documents. */
export default function ReturnStep({ year }: { year: number }) {
  const [plan, setPlan] = useState(0);
  const result = useYearResult(year, plan);
  const plans = useScenarios(year);
  const bundle = useYearBundle(year);
  const review = useSection(year, 'review');
  const householdId = useRef(getHouseholdId());
  const [view, setView] = useState<'summary' | 'form'>(getView);
  const [formKey, setFormKey] = useState('f1040:0:');
  const [showAll, setShowAll] = useState(false);
  const [panel, setPanel] = useState<'findings' | 'changes' | 'followup' | 'notes'>('findings');
  const [explain, setExplain] = useState<Line | null>(null);
  const [filter, setFilter] = useState('open');
  const [error, setError] = useState('');
  const [busy, setBusy] = useState('');
  const findingIndex = useRef(-1);
  const data = result.data;
  const preparerMode = !!review.data?.data?.preparerMode;
  const forms = data ? [...data.forms, ...data.unused] : [];
  const selectedForm = forms.find((f) => keyOf(f) === formKey) ?? forms[0];
  const allLines = useFormLines(year, selectedForm?.id);
  const chosen = Number(bundle.data?.sections.planning?.data?.chosenPlan || 0);
  const followUp = useFollowUp(panel === 'followup' ? year : null, chosen);
  const openFindings = data?.findings.filter((f) => !f.decision) ?? [];

  function selectLine(ref: string) {
    const found = forms.flatMap((f) => f.lines).find((l) => l.ref === ref)
      ?? data?.worksheets.flatMap((w) => w.lines).find((l) => l.ref === ref);
    if (found) setExplain(found);
  }
  function openLineSource(line: Line) {
    const source = line.trace.map((ref) => data?.sources[ref]).find(Boolean);
    if (!source) { setExplain(line); return; }
    goToTaxTarget(year, source.documentId ? { kind: 'document', documentId: source.documentId, field: source.field }
      : { kind: source.kind === 'plan' ? 'plan' : 'topic', topic: source.topic ?? source.section, field: source.field });
  }
  function nextFinding(reverse = false) {
    if (!openFindings.length) return false;
    setPanel('findings'); setFilter('open');
    findingIndex.current = (findingIndex.current + (reverse ? -1 : 1) + openFindings.length) % openFindings.length;
    const id = openFindings[findingIndex.current].id;
    requestAnimationFrame(() => document.getElementById(`sxt-finding-${year}-${id}`)?.focus());
  }
  useHotkeys({ f8: () => nextFinding(), 'shift+f8': () => nextFinding(true) }, [year, openFindings]);

  useEffect(() => {
    setPlan(0); setExplain(null); setFormKey('f1040:0:'); findingIndex.current = -1;
  }, [year]);
  useEffect(() => {
    const box = plan && data?.plan?.id === plan ? data.resultBox : null;
    window.dispatchEvent(new CustomEvent('sxt:plan-result', { detail: { year, box } }));
    return () => { window.dispatchEvent(new CustomEvent('sxt:plan-result', { detail: { year, box: null } })); };
  }, [year, plan, data?.key]);
  useEffect(() => {
    if (!explain || !data) return;
    const updated = [...data.forms, ...data.unused].flatMap((f) => f.lines).find((l) => l.ref === explain.ref)
      ?? data.worksheets.flatMap((w) => w.lines).find((l) => l.ref === explain.ref);
    if (updated) setExplain(updated);
  }, [data]);
  useEffect(() => {
    function onTarget(e: Event) {
      const d = (e as CustomEvent<{ year: number; target?: Target }>).detail;
      if (d?.year !== year || d.target?.kind !== 'line' || !d.target.line) return;
      selectLine(d.target.line);
      try { sessionStorage.removeItem('sxt.pendingTarget'); } catch { /* No stored state. */ }
    }
    function onFindings(e: Event) {
      const d = (e as CustomEvent<{ year?: number }>).detail;
      if (!d?.year || d.year === year) { setPanel('findings'); nextFinding(); }
    }
    function onView(e: Event) {
      const d = (e as CustomEvent<{ year?: number; view?: 'summary' | 'form' }>).detail;
      if ((!d?.year || d.year === year) && d?.view) changeView(d.view);
    }
    window.addEventListener('sxt:target', onTarget);
    window.addEventListener('sxt:findings', onFindings);
    window.addEventListener('sxt:returnView', onView);
    if (data) {
      try {
        const pending = sessionStorage.getItem('sxt.pendingTarget');
        if (pending) onTarget(new CustomEvent('sxt:target', { detail: JSON.parse(pending) }));
      } catch { /* A previous tab may have cleared the target. */ }
    }
    return () => {
      window.removeEventListener('sxt:target', onTarget);
      window.removeEventListener('sxt:findings', onFindings);
      window.removeEventListener('sxt:returnView', onView);
    };
  }, [year, data]);

  function changeView(v: 'summary' | 'form') {
    setView(v);
    try { localStorage.setItem('sxt.returnView', v); } catch { /* Optional preference. */ }
  }
  async function decide(f: Finding, b: FindingButton) {
    if (b.decide) {
      let note = b.note ?? '';
      if (b.decide === 'checked' && !note.trim()) {
        const answer = await promptBox('What did you check? Add a short note so you can review this decision later.', { title: 'Mark as checked' });
        if (answer === null) return;
        note = answer.trim();
        if (!note) { setError('Add a short note before marking this finding as checked.'); return; }
      }
      setBusy(f.id); setError('');
      try { await decideFinding(year, f.id, b.decide === 'checked' ? 'checked' : 'dismissed', note); }
      catch (e) { setError((e as Error).message); }
      finally { setBusy(''); }
    } else {
      const target = b.target ?? f.target;
      if (target?.kind === 'line' && target.line) selectLine(target.line);
      else if (target) goToTaxTarget(year, target);
      else if (b.id === 'explain' || b.id === 'learnMore') {
        await msgBox({ title: f.title, message: f.why || f.title });
      } else goToTaxTarget(year, { kind: f.kind === 'save' ? 'plan' : 'topic', topic: 'profile' });
    }
  }
  async function undo(f: Finding) {
    setBusy(f.id); setError('');
    try { await undoFindingDecision(year, f.id); } catch (e) { setError((e as Error).message); } finally { setBusy(''); }
  }
  async function setPreparer(on: boolean) {
    const hid = householdId.current;
    if (!hid) return;
    setBusy('mode'); setError('');
    try {
      const latest = await api.for(hid).get<Section<Review>>(`/y/${year}/sections/review`);
      await saveSection(year, 'review', latest.rev, { ...latest.data, topics: latest.data?.topics ?? {}, findings: latest.data?.findings ?? {}, preparerMode: on }, hid);
      await invalidateAll();
    } catch (e) { setError((e as Error).message); }
    finally { setBusy(''); }
  }
  async function signOff() {
    const name = await promptBox('Your name as the person who reviewed this return.', { title: 'Sign off this return' });
    if (name === null) return;
    if (!name.trim()) { setError('Enter your name before signing off.'); return; }
    const note = await promptBox('Add a review note, if needed.', { title: 'Sign off this return' });
    if (note === null) return;
    setBusy('sign-off'); setError('');
    try { await signOffReturn(year, { name: name.trim(), note }); }
    catch (e) { setError((e as Error).message); }
    finally { setBusy(''); }
  }

  if (result.isLoading && !data) return <Spinner center label="Figuring your return…" />;
  if (!data) return <EmptyState title="Your return could not be read" message={(result.error as Error)?.message ?? 'Try again in a moment.'} action={{ label: 'Try again', onClick: () => void result.refetch() }} />;

  const worksheet = data.worksheets.find((w) => `worksheet:${w.id}` === formKey);
  const filtered = data.findings.filter((f) => filter === 'all' || (filter === 'open' ? !f.decision : filter === 'checked' || filter === 'dismissed' ? f.decision?.status === filter : !f.decision && f.kind === filter));
  return (
    <div className="sxt-workspace" data-return-step={year} aria-busy={result.isFetching}>
      <div className="sxt-return-toolbar">
        <label>Showing <select aria-label="Showing return or plan" value={plan} onChange={(e) => { setPlan(Number(e.target.value)); setExplain(null); }}>
          <option value={0}>Your return</option>
          {plans.data?.map((p) => <option key={p.id} value={p.id}>{p.name}{p.id === chosen ? ' ★' : ''}</option>)}
        </select></label>
        <div role="radiogroup" aria-label="Return view" className="sxt-return-toolbar">
          <label><input type="radio" name={`return-view-${year}`} checked={view === 'summary'} onChange={() => changeView('summary')} />Plain summary</label>
          <label><input type="radio" name={`return-view-${year}`} checked={view === 'form'} onChange={() => changeView('form')} />Form 1040 and schedules</label>
        </div>
        <label title="Preparer tools allow a documented change to selected computed Form 1040 lines."><input type="checkbox" checked={preparerMode} disabled={busy === 'mode'} onChange={(e) => void setPreparer(e.target.checked)} />Preparer mode</label>
        {result.isFetching && <span className="sxt-return-caption" role="status">Updating…</span>}
      </div>
      {data.plan && <div className="sxt-return-band"><strong>{data.plan.band}</strong><Button small label="Back to your return" onClick={() => setPlan(0)} /></div>}
      {Object.keys(data.sources).length === 0 && <p className="sxt-note">Add your first document and watch your return fill in. <Button small label="Add a document" onClick={() => openYear(year, 'documents')} /></p>}
      {result.error && <p className="sxt-error" role="alert">These numbers are not up to date: {(result.error as Error).message} <Button small label="Try again" onClick={() => void result.refetch()} /></p>}
      {error && <p className="sxt-error" role="alert">{error}</p>}
      <div className="sxt-return-layout">
        <main className="sxt-return-paper" style={{ opacity: result.error ? .65 : 1 }}>
          {view === 'summary' ? <>
            <div className="sxt-return-label">Plain summary · {year} · {data.plan ? data.plan.name : 'your return'}</div>
            <div className="sxt-return-summary">
              {data.summary.map((row) => <button key={row.id} type="button" className="sxt-return-summary-row" data-total={['agi', 'taxableIncome', 'totalTax', 'result'].includes(row.id)} data-result={row.id === 'result' ? data.resultBox.state : undefined} onClick={() => selectLine(row.line)} title="Explain this line">
                <span aria-hidden="true">{row.op}</span><span>{row.label}{row.tag && <span className="sxt-return-line-tag">{row.tag}</span>}<small>{row.words}</small></span><strong>{money(row.amount)}</strong>
              </button>)}
            </div>
            <p className="sxt-return-caption">Click a line to see how it was figured.</p>
            <section aria-label="Deduction comparison"><h3>Your deduction</h3><p>{data.meter.words}</p>
              <dl className="sxt-kv"><dt>Standard deduction{data.meter.hasCashGifts ? ' and cash gifts' : ''}</dt><dd>{money(data.meter.standardTotal)}</dd><dt>Itemizing</dt><dd>{money(data.meter.itemized)}</dd><dt>Used on your return</dt><dd>{data.meter.used === 'itemized' ? 'Itemized deduction' : 'Standard deduction'}</dd></dl>
              <Button small label="Review deductions" onClick={() => goToTaxTarget(year, { kind: 'topic', topic: 'deductions' })} />
            </section>
            <p className="sxt-return-caption">Forms use whole dollars. SerieX adds the cents first and rounds only the total, as the Internal Revenue Service instructions allow.</p>
          </> : <>
            <div className="sxt-return-tabs" role="tablist" aria-label="Forms and worksheets">
              {data.forms.map((f) => <button key={keyOf(f)} type="button" role="tab" aria-selected={!worksheet && keyOf(selectedForm!) === keyOf(f)} onClick={() => setFormKey(keyOf(f))}>{f.tab}{f.owner ? ` · ${f.owner === 'taxpayer' ? 'You' : 'Spouse'}` : ''}</button>)}
              {data.worksheets.length > 0 && <button type="button" role="tab" aria-selected={!!worksheet} onClick={() => setFormKey(`worksheet:${data.worksheets[0].id}`)}>Worksheets</button>}
            </div>
            <div className="sxt-return-toolbar">
              <label><input type="checkbox" checked={showAll} onChange={(e) => setShowAll(e.target.checked)} />Show all form lines</label>
              <label>All forms<select aria-label="All forms" value={worksheet ? '' : keyOf(selectedForm!)} onChange={(e) => e.target.value && setFormKey(e.target.value)}><option value="">Choose a form</option>{forms.map((f) => <option key={keyOf(f)} value={keyOf(f)}>{f.tab}{f.reason ? ` · not used: ${f.reason}` : ''}{f.owner ? ` · ${f.owner}` : ''}</option>)}</select></label>
            </div>
            {worksheet ? <>
              <label>Worksheet <select value={worksheet.id} onChange={(e) => setFormKey(`worksheet:${e.target.value}`)}>{data.worksheets.map((w) => <option key={w.id} value={w.id}>{w.title}</option>)}</select></label>
              <h2>{worksheet.title}</h2>{worksheet.note && <p className="sxt-note">{worksheet.note}</p>}
              <table className="sxt-return-form-table"><thead><tr><th scope="col">Line</th><th scope="col">Meaning</th><th scope="col">Amount</th></tr></thead><tbody>{worksheet.lines.map((line) => <LineRow key={line.ref} line={line} onClick={() => setExplain(line)} onSource={() => openLineSource(line)} />)}</tbody></table><p className="sxt-return-caption">{worksheet.rule}</p>
            </> : selectedForm && <>
              <h2>{selectedForm.title}</h2><p className="sxt-return-caption">{selectedForm.name} · {year}{selectedForm.draft ? ' · Internal Revenue Service draft' : ''}</p>
              {selectedForm.missing && <p className="sxt-note">{selectedForm.missing}</p>}
              <p>{selectedForm.reason ?? selectedForm.why}</p>
              <FormLinesView form={selectedForm} all={showAll ? allLines.data?.lines : undefined} onExplain={setExplain} onSource={openLineSource} />
              {Object.entries(selectedForm.checks).filter(([, value]) => value).length > 0 && <details><summary>Checked boxes</summary><ul>{Object.entries(selectedForm.checks).filter(([, value]) => value).map(([key]) => <li key={key}>{allLines.data?.lines.find((l) => l.key === key)?.printed || key}</li>)}</ul></details>}
              {Object.entries(selectedForm.text).filter(([, value]) => value).length > 0 && <details><summary>Other information on this form</summary><dl className="sxt-kv">{Object.entries(selectedForm.text).filter(([, value]) => value).map(([key, value]) => <div key={key}><dt>{allLines.data?.lines.find((l) => l.key === key)?.printed || key}</dt><dd>{value}</dd></div>)}</dl></details>}
            </>}
            <details style={{ marginTop: 16 }}><summary>Why other forms are not included</summary>{data.allForms.filter((f) => f.state !== 'included').map((f) => <p key={f.id}><b>{f.tab}:</b> {f.reason}</p>)}</details>
          </>}
          {data.notes.length > 0 && <details style={{ marginTop: 16 }}><summary>Assumptions and limits ({data.notes.length})</summary>{data.notes.map((n, i) => <p key={i}>{n.message}</p>)}</details>}
        </main>
        <aside className="sxt-return-paper sxt-return-findings" aria-label="Review your return">
          <div className="sxt-return-tabs" role="tablist" aria-label="Review panels">
            <button type="button" role="tab" aria-selected={panel === 'findings'} onClick={() => setPanel('findings')}>Findings {data.counts.open}</button>
            <button type="button" role="tab" aria-selected={panel === 'changes'} onClick={() => setPanel('changes')}>Changes from {year - 1}</button>
            {chosen > 0 && <button type="button" role="tab" aria-selected={panel === 'followup'} onClick={() => setPanel('followup')}>Plan follow-up</button>}
            {(preparerMode || data.typedOver.length > 0 || data.lineNotes.length > 0) && <button type="button" role="tab" aria-selected={panel === 'notes'} onClick={() => setPanel('notes')}>Review and notes</button>}
          </div>
          {panel === 'findings' && <>
            <div className="sxt-return-toolbar"><select className="sxt-return-filter" aria-label="Filter findings" value={filter} onChange={(e) => setFilter(e.target.value)}><option value="open">Open findings</option><option value="all">All findings</option>{Object.entries(KIND_WORDS).map(([k, word]) => <option key={k} value={k}>{word}</option>)}<option value="checked">Checked ({data.counts.checked})</option><option value="dismissed">Not for us ({data.counts.dismissed})</option></select><Button small label="Next finding" title="Next finding (F8)" onClick={() => nextFinding()} /></div>
            {filter === 'open' && filtered.length > 0 && <b className="sxt-return-label">Start here</b>}
            {!filtered.length && <p>{filter === 'open' ? 'Nothing to fix. Everything we can check looks right.' : 'No findings in this group.'}</p>}
            {filtered.map((f) => <section key={f.id} id={`sxt-finding-${year}-${f.id}`} tabIndex={-1} className="sxt-return-finding" data-kind={f.kind} data-finding-id={f.id}>
              <div className="sxt-return-kind">{KIND_WORDS[f.kind] ?? f.kind}{f.blocks && !f.decision ? ' · before a final copy' : ''}</div><h3>{f.title}</h3>{f.why && <p>{f.why}</p>}{f.atStake !== undefined && <p><b>Up to {money(f.atStake)} at stake</b></p>}
              {f.decision ? <><p>{f.decision.status === 'checked' ? 'Checked' : 'Not for us'}{f.decision.note ? `: ${f.decision.note}` : ''}</p><Button small label="Undo decision" busy={busy === f.id} onClick={() => void undo(f)} /></> : <div className="sxt-return-finding-actions">{f.buttons.map((b, i) => <Button key={`${b.id}-${i}`} small label={b.label} busy={busy === f.id} onClick={() => void decide(f, b)} />)}</div>}
            </section>)}
            {filter === 'open' && <div className="sxt-return-toolbar"><Button small variant="link" label={`Checked ${data.counts.checked}`} onClick={() => setFilter('checked')} /><Button small variant="link" label={`Not for us ${data.counts.dismissed}`} onClick={() => setFilter('dismissed')} /></div>}
          </>}
          {panel === 'changes' && <>
            {data.changes ? <><p className="sxt-return-caption">{data.changes.short ? `Only the key numbers from ${data.changes.from} are in this household.` : 'Lines that changed by more than 10% and $500.'}</p>{data.changes.rows.length ? data.changes.rows.map((row) => <div key={row.id} className="sxt-return-change"><button type="button" className="sx-linkbtn" onClick={() => selectLine(row.line)}>{row.label}</button><b>{money(row.this)}</b><small>Last year {money(row.last)} · change {money(row.change)}. {row.reason}</small></div>) : <p>No large changes to show.</p>}</> : <><p>Add last year&rsquo;s return or its key numbers to see changes.</p><Button label="Add last year's numbers" onClick={() => goToTaxTarget(year, { kind: 'topic', topic: 'prior' })} /></>}
          </>}
          {panel === 'followup' && <>{followUp.isLoading ? <Spinner label="Reading the chosen plan…" /> : followUp.error ? <p className="sxt-error">{(followUp.error as Error).message}</p> : followUp.data?.items.length ? followUp.data.items.map((it) => <div key={it.strategy} className="sxt-return-change"><b>{it.title}</b><span>{it.state}</span><small>{it.words}</small><Button small label="Review this plan" onClick={() => goToTaxTarget(year, { kind: 'strategy', strategy: it.strategy })} /></div>) : <p>The chosen plan has no steps to follow up yet.</p>}</>}
          {panel === 'notes' && <>
            <h3>Typed over ({data.typedOver.length})</h3>
            {!data.typedOver.length && <p>No computed lines have been typed over.</p>}
            {data.typedOver.map((row) => <p key={row.line}><b>{row.label}</b><br />Figured {money(row.figured)} · typed {money(row.value)}<br />{row.reason}<br /><Button small label="Explain this line" onClick={() => selectLine(row.line)} /></p>)}
            <h3>Notes ({data.lineNotes.length})</h3>{data.lineNotes.map((n) => <p key={n.ref}>{n.ref === 'general' ? <b>General review note</b> : <button type="button" className="sx-linkbtn" onClick={() => selectLine(n.ref)}>{n.ref.replace(':', ' line ')}</button>}<br />{n.text}</p>)}
            {preparerMode && <><Button small label="Add a general review note" onClick={async () => { const text = await promptBox('A note for this return.', { title: 'Review note', defaultValue: data.lineNotes.find((n) => n.ref === 'general')?.text ?? '' }); if (text === null) return; setError(''); try { await saveLineNote(year, 'general', { text }); } catch (e) { setError((e as Error).message); } }} /><h3>Preparer review</h3>
              {review.data?.data?.signOff ? <><p>Signed off by {review.data.data.signOff.name} on {review.data.data.signOff.at.slice(0, 10)}.</p><p>{review.data.data.signOff.note}</p><Button small label="Reopen the preparer review" onClick={async () => { setError(''); try { await api.del(`/y/${year}/sign-off`); await invalidateAll(); } catch (e) { setError((e as Error).message); } }} /></> : <><p>Review open findings and any amounts typed over before saving a final copy.</p><Button small label="Sign off this return…" busy={busy === 'sign-off'} onClick={() => void signOff()} /></>}
            </>}
          </>}
        </aside>
      </div>
      <SidePanel open={!!explain} onClose={() => setExplain(null)} title={explain ? `Explain line ${explain.number || explain.key}` : 'Explain this line'} width={Math.min(520, window.innerWidth - 30)} position="fixed">
        {explain && <ExplainLine year={year} line={explain} result={data} preparer={preparerMode} onLine={selectLine} onWorksheet={(id) => { setView('form'); setFormKey(`worksheet:${id}`); setExplain(null); }} />}
      </SidePanel>
    </div>
  );
}

function keyOf(f: FormView) { return `${f.id}:${f.copy}:${f.owner ?? ''}`; }

function LineRow({ line, onClick, onSource }: { line: Line; onClick(): void; onSource?(): void }) {
  return <tr className="sxt-return-form-row" data-family={line.family} data-estimate={!!line.estimate} data-needs-answer={!!line.question} data-typed-over={!!line.typedOver}>
    <th scope="row">{line.number}</th><td><button type="button" data-line-ref={line.ref} className="sxt-return-line-button" onClick={onClick} aria-label={`Line ${line.number || line.key}, ${line.label}, ${formatReturnLine(line.ref, line.value)}, from ${line.trace.length} amounts. Press Enter to explain.`} title={`${line.label}. Enter or ? explains; O opens the source.`} onKeyDown={(e) => {
      if (['ArrowDown', 'ArrowUp'].includes(e.key)) {
        e.preventDefault(); const buttons = Array.from(e.currentTarget.closest('table')?.querySelectorAll<HTMLButtonElement>('[data-line-ref]') ?? []); const index = buttons.indexOf(e.currentTarget); buttons[(index + (e.key === 'ArrowDown' ? 1 : -1) + buttons.length) % buttons.length]?.focus();
      } else if (e.key === '?' || e.key.toLowerCase() === 's') { e.preventDefault(); onClick(); }
      else if (e.key.toLowerCase() === 'o') { e.preventDefault(); onSource?.(); }
    }}>{line.printed || line.label}{line.estimate && <small>Estimate</small>}{line.question && <small>Needs an answer · the explanation shows the assumption used</small>}{line.typedOver && <small>Typed over</small>}</button></td><td className="sxt-return-value">{line.was !== undefined && <del>{formatReturnLine(line.ref, line.was)}</del>}<strong>{formatReturnLine(line.ref, line.value)}</strong></td>
  </tr>;
}

function FormLinesView({ form, all, onExplain, onSource }: { form: FormView; all?: { key: string; number: string; printed: string; kind: string }[]; onExplain(line: Line): void; onSource(line: Line): void }) {
  const shown = new Set<string>();
  const rows = !all ? form.lines.map((line) => <LineRow key={line.ref} line={line} onClick={() => onExplain(line)} onSource={() => onSource(line)} />) : <>{all.filter((stub) => stub.kind === 'money' || form.lines.some((l) => l.key === stub.key)).map((stub) => {
    const line = form.lines.find((l) => l.key === stub.key); shown.add(stub.key);
    return line ? <LineRow key={line.ref} line={line} onClick={() => onExplain(line)} onSource={() => onSource(line)} /> : <tr key={stub.key} className="sxt-return-form-row"><th scope="row">{stub.number}</th><td>{stub.printed}</td><td aria-label="Blank">—</td></tr>;
  })}{form.lines.filter((line) => !shown.has(line.key)).map((line) => <LineRow key={line.ref} line={line} onClick={() => onExplain(line)} onSource={() => onSource(line)} />)}</>;
  return <table className="sxt-return-form-table"><thead><tr><th scope="col">Line</th><th scope="col">Meaning</th><th scope="col">Amount</th></tr></thead><tbody>{rows}</tbody></table>;
}

function ExplainLine({ year, line, result, preparer, onLine, onWorksheet }: { year: number; line: Line; result: YearResult; preparer: boolean; onLine(ref: string): void; onWorksheet(id: string): void }) {
  const [copyError, setCopyError] = useState('');
  const [editError, setEditError] = useState('');
  const [editing, setEditing] = useState(false);
  const sourceKeys = [...new Set([...line.trace, ...line.explain.inputs.flatMap((input) => input.src ? [input.src] : [])])];
  const sources = sourceKeys.map((key) => result.sources[key]).filter(Boolean);
  const explanation = line.explain;
  const safeKeys = ['16', '18', '21', '22', '25d'];
  const mayOverride = preparer && !result.plan && line.ref.split(':')[0] === 'f1040' && safeKeys.includes(line.key);
  async function typeOver() {
    const amount = await promptBox('Enter the whole-dollar amount to use on this line.', { title: 'Type over this amount', defaultValue: String(line.value) });
    if (amount === null) return;
    if (!/^-?\d+$/.test(amount.trim()) || !Number.isSafeInteger(Number(amount))) { setEditError('Enter a whole-dollar amount.'); return; }
    const reason = await promptBox('Why does this line need a different amount? Your reason is saved with it.', { title: 'Reason for typing over' });
    if (reason === null) return;
    if (!reason.trim()) { setEditError('Add a reason before typing over a computed amount.'); return; }
    setEditing(true); setEditError('');
    try { await typeOverLine(year, line.ref, { value: Number(amount), reason: reason.trim() }); }
    catch (e) { setEditError((e as Error).message); }
    finally { setEditing(false); }
  }
  async function lineNote() {
    const text = await promptBox('A note about this line. Clear the text to remove the note.', { title: 'Line note', defaultValue: result.lineNotes.find((note) => note.ref === line.ref)?.text ?? '' });
    if (text === null) return;
    setEditing(true); setEditError('');
    try { if (text.trim()) await saveLineNote(year, line.ref, { text }); else await deleteLineNote(year, line.ref); }
    catch (e) { setEditError((e as Error).message); }
    finally { setEditing(false); }
  }
  return <div className="sxt-return-explain">
    <div className="sxt-return-toolbar"><h2 style={{ flex: 1, fontSize: 17 }}>{line.label}</h2><strong>{formatReturnLine(line.ref, line.value)}</strong></div>
    <p>{line.printed}</p><h3>How we got it</h3><p>{explanation.formula}</p>{explanation.math && <p>{explanation.math}</p>}
    <dl>{explanation.inputs.map((input, index) => <div key={index} style={{ display: 'contents' }}><dt>{input.line ? <button type="button" className="sx-linkbtn" onClick={() => onLine(input.line!)}>{input.label}</button> : input.label}</dt><dd>{formatExplanationInput(input.line, input.cents)}</dd></div>)}</dl>
    {sources.length > 0 && <><h3>Amounts from your papers and details</h3>{sources.map((source) => <button key={source.src} type="button" className="sxt-return-source" onClick={() => goToTaxTarget(year, source.documentId ? { kind: 'document', documentId: source.documentId, field: source.field } : { kind: source.kind === 'plan' ? 'plan' : 'topic', topic: source.topic ?? source.section, field: source.field })}>
      <strong>{source.document || source.label}</strong> · {source.form || ''}{source.box ? ` box ${source.box}` : ''}<br />{source.label} <span className="sxt-return-value">{cents(source.cents)}</span>{source.estimate ? ' · Estimate' : ''}{source.note && <small>{source.note}</small>}<small>Open the source →</small>
    </button>)}</>}
    {explanation.usedOn.length > 0 && <><h3>Also used on</h3>{explanation.usedOn.map((ref) => <p key={ref}><button type="button" className="sx-linkbtn" onClick={() => onLine(ref)}>{ref.replace(':', ' line ')}</button></p>)}</>}
    {(explanation.change || explanation.how) && <><h3>{explanation.how ? 'How it is figured' : 'Can you change it?'}</h3><p>{explanation.how || explanation.change}</p>{explanation.how && explanation.change && <p>{explanation.change}</p>}<Button small label="Try a strategy in Plan" onClick={() => openYear(year, 'plan')} /></>}
    <h3>Rule</h3><p>{explanation.rule}</p><Button small label="Tax tables and sources" onClick={() => openWindow('taxTables', { year })} />
    {explanation.sheet && <p><Button small label="Open the worksheet" onClick={() => onWorksheet(explanation.sheet!)} /></p>}
    {preparer && !result.plan && <><h3>Preparer tools</h3><p className="sxt-return-caption">Only selected Form 1040 tax, credit and withholding totals can be typed over. Change income, deductions and supporting forms at their source so their limits are figured again.</p>{line.typedOver && <p>Figured {money(line.typedOver.figured)}. Typed over because: {line.typedOver.reason}</p>}<div className="sxt-return-finding-actions">
      {mayOverride && <Button small label="Type over this amount…" busy={editing} onClick={() => void typeOver()} />}
      {line.typedOver && <Button small label="Use calculated amount" busy={editing} onClick={async () => { setEditing(true); setEditError(''); try { await undoTypeOver(year, line.ref); } catch (e) { setEditError((e as Error).message); } finally { setEditing(false); } }} />}
      <Button small label="Add or edit a note…" busy={editing} onClick={() => void lineNote()} /></div>{editError && <p className="sxt-error" role="alert">{editError}</p>}</>}
    <p><Button small label="Copy this explanation" onClick={() => { void navigator.clipboard.writeText(`${line.label}: ${formatReturnLine(line.ref, line.value)}\n${explanation.formula}\n${explanation.math ?? ''}\n${explanation.inputs.map((i) => `${i.label}: ${formatExplanationInput(i.line, i.cents)}`).join('\n')}\nRule: ${explanation.rule}`).then(() => toast('Explanation copied')).catch(() => setCopyError('The explanation could not be copied. You can select and copy its text.')); }} /></p>{copyError && <p role="status">{copyError}</p>}
  </div>;
}

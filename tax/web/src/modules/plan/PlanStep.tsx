import { Recommendations } from './Recommendations';
// Planning changes stay in a plan. Only the explicit "Did it?" action writes to the return.
import { useEffect, useMemo, useRef, useState } from 'react';
import type { Card, CatalogEntry, Control, PlanRequest, PlanResult } from '@/api/engine';
import type { Planning, Scenario, Strategy } from '@/api/model';
import type { Plan } from '@/api/types';
import { ApiError, getHouseholdId } from '@/api/client';
import { createScenario, deleteScenario, invalidateAll, saveScenario, saveSection, useScenarios, useSection } from '@/api/hooks';
import { didIt, usePlan, useStrategies, useThrottled, useYearResult } from '@/api/engineHooks';
import { Button, confirmBox, msgBox, promptBox, showDialog, Spinner, toast } from '@/components';
import { newEntryId } from '@/util/entryId';
import { useOptionalWindow } from '@/windows/WindowContext';
import { openWindow } from '@/windows/windowStore';
import { openYear } from '@/state/session';
import { StrategyTools, type ToolContext, type Transfer } from './StrategyTools';
import { TechniqueGuide } from './TechniqueGuide';
import PlanningViews, { type PlanningView } from './PlanningViews';
import './plan.css';

const money = (n: number) => new Intl.NumberFormat('en-US', { style: 'currency', currency: 'USD', maximumFractionDigits: 0 }).format(n);
const emptyPlan = (): Scenario => ({ strategies: [], notes: '' });
const emptyPlanning = (): Planning => ({ chosenPlan: '', takeHomeFloor: 0, investments: [], retirementBalances: [], priorSocialSecurityWages: [], plannedGifts: 0, unpaidBills: [], stepsDone: {} });
const copy = <T,>(value: T): T => JSON.parse(JSON.stringify(value));
interface Draft { id: number; name: string; body: Scenario; rev: number; dirty: boolean }

function initialDraft(key: string): Draft | null {
  try {
    const d = JSON.parse(sessionStorage.getItem(key) ?? 'null');
    if (!d || typeof d.id !== 'number' || typeof d.name !== 'string' || typeof d.rev !== 'number' || !Array.isArray(d.body?.strategies)) return null;
    // Earlier browser drafts used full UUIDs, which the server could not save.
    for (const strategy of d.body.strategies) {
      if (/^[a-f0-9]{8}(?:-[a-f0-9]{4}){3}-[a-f0-9]{12}$/.test(strategy.id)) strategy.id = strategy.id.replace(/-/g, '');
    }
    return d;
  } catch { return null; }
}

export default function PlanStep({ year, view: requestedView = 'strategies' }: { year: number; view?: PlanningView }) {
  const householdId = getHouseholdId();
  const draftKey = `sxt.planDraft:${householdId}:${year}`;
  const sameHousehold = () => { if (getHouseholdId() !== householdId) throw new Error('The household changed. Open this household again to continue.'); };
  const [draft, setDraft] = useState<Draft>(() => initialDraft(draftKey) ?? { id: 0, name: 'New plan', body: emptyPlan(), rev: 0, dirty: false });
  const [view, setView] = useState<PlanningView>(requestedView);
  const [toolContext, setToolContext] = useState<ToolContext | null>(null);
  const [column, setColumn] = useState('plan');
  const [search, setSearch] = useState('');
  const catalogueSearch = useRef<HTMLInputElement>(null);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');
  const [cardChanged, setCardChanged] = useState('');
  const [deletedPlanName, setDeletedPlanName] = useState('');
  const plans = useScenarios(year);
  const planning = useSection(year, 'planning');
  const catalogue = useStrategies(year);
  const realReturn = useYearResult(year);
  const win = useOptionalWindow();
  const initialized = useRef(!!initialDraft(draftKey));
  const pendingSavedId = useRef(0);
  const latest = useRef(draft);
  latest.current = draft;

  useEffect(() => {
    if (requestedView === 'tools') {
      setView('strategies');
      setToolContext({});
    } else setView(requestedView);
  }, [requestedView]);
  useEffect(() => {
    const listener = (event: Event) => {
      const detail = (event as CustomEvent<{ year: number; view: PlanningView }>).detail;
      if (detail?.year !== year) return;
      if (detail.view === 'tools') setToolContext({});
      else setView(detail.view);
    };
    window.addEventListener('sxt:plan-view', listener);
    return () => window.removeEventListener('sxt:plan-view', listener);
  }, [year]);

  useEffect(() => {
    if (initialized.current || !plans.data || planning.isLoading) return;
    initialized.current = true;
    const first = plans.data.find((p) => String(p.id) === planning.data?.data?.chosenPlan) ?? plans.data[0];
    if (first) setDraft({ id: first.id, name: first.name, body: copy(first.data), rev: first.rev, dirty: false });
  }, [plans.data, planning.isLoading, planning.data]);
  useEffect(() => {
    if (!draft.id) return;
    const saved = plans.data?.find((p) => p.id === draft.id);
    if (draft.dirty) {
      if (!saved && plans.isSuccess && !plans.isFetching && pendingSavedId.current !== draft.id) {
        setDraft((d) => ({ ...d, id: 0, rev: 0 }));
        setError('The saved plan was removed. Your edits are still here. Save them as a new plan.');
      }
      return;
    }
    if (saved) {
      if (pendingSavedId.current === saved.id && saved.rev !== draft.rev) return;
      if (pendingSavedId.current === saved.id) pendingSavedId.current = 0;
      if (saved.rev !== draft.rev && pendingSavedId.current === 0) setDraft({ id: saved.id, name: saved.name, body: copy(saved.data), rev: saved.rev, dirty: false });
    } else if (plans.isSuccess && !plans.isFetching && pendingSavedId.current !== draft.id) {
      const first = plans.data.find((p) => String(p.id) === planning.data?.data?.chosenPlan) ?? plans.data[0];
      setDraft(first ? { id: first.id, name: first.name, body: copy(first.data), rev: first.rev, dirty: false } : { id: 0, name: 'New plan', body: emptyPlan(), rev: 0, dirty: false });
    }
  }, [plans.data, plans.isSuccess, plans.isFetching, planning.data, draft.id, draft.rev, draft.dirty]);

  // Keep a reload from throwing away a tune-up. No identity numbers can enter this shape.
  useEffect(() => {
    if (!initialized.current && !draft.dirty) return;
    try { sessionStorage.setItem(draftKey, JSON.stringify(draft)); } catch { /* Storage may be disabled. Saving the plan remains available. */ }
    win?.setDirty(draft.dirty);
  }, [draft, draftKey, win]);
  useEffect(() => () => { win?.setDirty(false); }, [win]);

  const request = useMemo<PlanRequest>(() => draft.dirty || !draft.id
    ? { scenario: draft.id || undefined, name: draft.name, plan: draft.body, card: cardChanged || undefined }
    : { scenario: draft.id }, [draft, cardChanged]);
  const throttled = useThrottled(request, 100);
  const evaluated = usePlan(year, throttled);
  const result = evaluated.data;
  const stale = evaluated.isFetching || throttled !== request;

  useEffect(() => {
    if (result) window.dispatchEvent(new CustomEvent('sxt:plan-result', { detail: { year, box: result.result.atFiling } }));
    return () => { window.dispatchEvent(new CustomEvent('sxt:plan-result', { detail: { year, box: null } })); };
  }, [result, year]);

  const fail = (e: unknown) => {
    const message = e instanceof Error ? e.message : String(e);
    setError(e instanceof ApiError && e.status === 409 ? `${message} Your changes are still here. Reload the saved plan before trying again.` : message);
  };
  const run = async (fn: () => Promise<unknown>) => {
    setError(''); setBusy(true);
    try { await fn(); } catch (e) { fail(e); } finally { setBusy(false); }
  };
  const editBody = (change: (body: Scenario) => Scenario, card = '') => {
    initialized.current = true;
    setCardChanged(card);
    setDraft((d) => ({ ...d, body: change(d.body), dirty: true }));
  };
  const save = async (asNew = false): Promise<Plan | null> => {
    sameHousehold();
    let name = draft.name.trim();
    if (asNew || !draft.id) {
      const chosen = await promptBox('Name this plan', { title: 'Save plan', defaultValue: asNew ? `${name} copy` : name });
      if (chosen === null) return null;
      name = chosen.trim();
    }
    if (!name) throw new Error('Enter a name for the plan.');
    sameHousehold();
    const saved = asNew || !draft.id
      ? await createScenario(year, { name, data: draft.body }, householdId ?? undefined)
      : await saveScenario(year, draft.id, { name, rev: draft.rev, data: draft.body }, householdId ?? undefined);
    sameHousehold();
    pendingSavedId.current = saved.id;
    setDraft({ id: saved.id, name: saved.name, body: copy(saved.data), rev: saved.rev, dirty: false });
    await invalidateAll();
    toast(`Saved ${saved.name}`);
    return saved;
  };
  const canLeave = async (): Promise<boolean> => {
    if (!latest.current.dirty) return true;
    const answer = await msgBox({ title: 'Save this plan?', message: `${latest.current.name} has unsaved changes.`, buttons: ['Save', 'Discard changes', 'Cancel'], cancelButton: 'Cancel' });
    if (answer === 'Cancel') return false;
    if (answer === 'Save') {
      try { return !!(await save()); } catch (e) { fail(e); return false; }
    }
    return true;
  };
  useEffect(() => {
    win?.setBeforeClose(canLeave);
    return () => win?.setBeforeClose(null);
  });

  const pickPlan = async (plan: Plan | null) => {
    if (plan?.id === draft.id) return;
    if (!(await canLeave())) return;
    sameHousehold();
    pendingSavedId.current = 0;
    initialized.current = true;
    setError(''); setCardChanged('');
    setDraft(plan ? { id: plan.id, name: plan.name, body: copy(plan.data), rev: plan.rev, dirty: false }
      : { id: 0, name: 'New plan', body: emptyPlan(), rev: 0, dirty: false });
    setView('strategies');
  };
  const add = (entry: CatalogEntry) => {
    const params = entry.params && typeof entry.params === 'object' ? copy(entry.params) as Record<string, unknown> : {};
    const strategy: Strategy = { id: newEntryId(), type: entry.type, enabled: true, params };
    editBody((b) => ({ ...b, strategies: [...b.strategies, strategy] }), strategy.id);
    setColumn('plan'); setView('strategies');
  };
  const changeStrategy = (id: string, change: (strategy: Strategy) => Strategy) => editBody((b) => ({ ...b, strategies: b.strategies.map((s) => s.id === id ? change(s) : s) }), id);
  const changeControl = (id: string, control: Control, value: string | number | boolean) => changeStrategy(id, (s) => ({ ...s, params: { ...s.params, [control.id]: control.cents && typeof value === 'number' ? Math.round(value * 100) : value } }));
  const reorder = (id: string, offset: number) => editBody((b) => {
    const strategies = [...b.strategies];
    const index = strategies.findIndex((s) => s.id === id);
    if (index < 0 || index + offset < 0 || index + offset >= strategies.length) return b;
    [strategies[index], strategies[index + offset]] = [strategies[index + offset], strategies[index]];
    return { ...b, strategies };
  });
  const makeChosen = () => run(async () => {
    sameHousehold();
    const saved = draft.dirty || !draft.id ? await save() : plans.data?.find((p) => p.id === draft.id);
    if (!saved) return;
    sameHousehold();
    const section = await planning.refetch();
    if (section.error) throw section.error;
    sameHousehold();
    await saveSection(year, 'planning', section.data?.rev ?? 0, { ...emptyPlanning(), ...section.data?.data, chosenPlan: String(saved.id) }, householdId ?? undefined);
    await invalidateAll(); toast(`${saved.name} is the chosen plan`);
  });
  const removePlan = () => run(async () => {
    const selected = plans.data?.find((p) => p.id === draft.id);
    if (!selected || !(await confirmBox(`Delete ${selected.name}? Your return stays unchanged.`, 'Delete plan'))) return;
    sameHousehold();
    const wasChosen = planning.data?.data?.chosenPlan === String(selected.id);
    if (wasChosen) await saveSection(year, 'planning', planning.data!.rev, { ...emptyPlanning(), ...planning.data!.data, chosenPlan: '' }, householdId ?? undefined);
    sameHousehold();
    await deleteScenario(year, selected.id, householdId ?? undefined);
    sameHousehold();
    setDeletedPlanName(selected.name);
    setDraft({ id: 0, name: 'New plan', body: emptyPlan(), rev: 0, dirty: false });
    await invalidateAll();
  });
  const did = (card: Card) => run(async () => {
    if (draft.dirty || !draft.id) {
      setError('Save this plan before adding a completed step to your return.'); return;
    }
    const date = await showDialog<string | null>({ title: 'Did it? Add to my return', width: 480, cancelValue: null,
      render: (close) => <CompletedStep card={card} today={realReturn.data?.today ?? ''} onDone={close} /> });
    if (date === null) return;
    sameHousehold();
    const saved = await didIt(year, draft.id, { strategy: card.id, date });
    toast(saved.words, { duration: 8000 });
  });
  const matching = (entry: CatalogEntry) => !search.trim() || [entry.type, entry.title, ...entry.search, entry.fit.reason].join(' ').toLowerCase().includes(search.trim().toLowerCase());
  const availableEntry = (type: string) => catalogue.data?.groups.flatMap(g => g.entries)
    .find(entry => entry.type === type && (entry.fit.state === 'fits' || entry.fit.state === 'suggested'));

  function applyWorksheetAmounts(transfer: Transfer) {
    const entry = availableEntry(transfer.type);
    if (!entry) return;
    const existing = draft.body.strategies.find(s => s.id === toolContext?.card && s.type === transfer.type);
    if (existing) {
      changeStrategy(existing.id, s => ({ ...s, params: { ...s.params, ...transfer.params } }));
    } else {
      const defaults = entry.params && typeof entry.params === 'object' ? entry.params : {};
      add({ ...entry, params: { ...defaults, ...transfer.params } });
    }
    setColumn('plan');
    setView('strategies');
    setToolContext(null);
    toast('Worksheet amounts added to the draft plan. Review the business and eligibility on the card.');
  }

  function showStrategy(id: string) {
    setSearch(id);
    setColumn('catalogue');
    setView('strategies');
    requestAnimationFrame(() => catalogueSearch.current?.focus());
  }

  function openCardTools(card: Card, strategy: Strategy) {
    setToolContext({
      title: card.title, strategy: card.type, card: card.id, inputs: strategy.params ?? {},
      seed: {
        estimate: draft.name + ' · ' + card.headline,
        action: card.how || card.description,
        records: card.details.rules.map(rule => [rule.text, rule.url].filter(Boolean).join(' ')).join(' ').slice(0, 1900),
        due: card.deadline?.date ?? '',
      },
    });
  }
  const selectedChosen = String(draft.id) === planning.data?.data?.chosenPlan;

  return <div className="sxt-workspace sxt-plan-page" data-plan-year={year}>
    {toolContext && householdId && <StrategyTools key={householdId+year} household={householdId} year={year} context={toolContext} close={() => setToolContext(null)} transfer={applyWorksheetAmounts} eligible={id => !!availableEntry(id)} />}
    <div className="sxt-toolbar sxt-plan-tabs" aria-label="Saved plans">
      {(plans.data ?? []).map((p) => <Button key={p.id} aria-pressed={p.id === draft.id} label={`${p.name}${String(p.id) === planning.data?.data?.chosenPlan ? ' ★' : ''}${p.id === draft.id && draft.dirty ? ' •' : ''}`} onClick={() => void pickPlan(p).catch(fail)} disabled={busy} />)}
      <Button label="+ New plan" onClick={() => void pickPlan(null).catch(fail)} disabled={busy} />
      <span className="sxt-plan-grow" />
      <Button variant="primary" label="Find the best plan…" onClick={() => setView('optimizer')} />
    </div>
    <div className="sxt-plan-band"><strong>PLAN · {draft.name}{selectedChosen ? ' ★' : ''} — a what-if, not your return.</strong><span>Your return is unchanged.</span><Button small label="Back to your return" onClick={() => openYear(year, 'return')} /></div>
    <div className="sxt-toolbar sxt-plan-tools" aria-label="Plan tools">
      <Button small variant="ghost" label="Strategy tools" onClick={() => setToolContext({})} />
      <Button small variant="ghost" label="Technique guide" aria-pressed={view==='guide'} onClick={()=>setView('guide')}/>
      {([['strategies', 'Strategies'], ['compare', 'Compare'], ['twoYears', 'Two years'], ['income', 'Where your income sits'], ['next', 'What the next $1,000 costs'], ['followUp', 'Plan follow-up']] as [PlanningView, string][]).map(([id, title]) => <Button key={id} small variant="ghost" aria-pressed={view === id} label={title} onClick={() => setView(id)} />)}
      <span className="sxt-plan-grow" />
      <Button small label="Save changes" disabled={busy || (!draft.dirty && !!draft.id) || evaluated.isError || evaluated.isFetching || throttled !== request} onClick={() => void run(() => save())} />
      <Button small label="Save as a new plan" disabled={busy || evaluated.isError || evaluated.isFetching || throttled !== request} onClick={() => void run(() => save(true))} />
    </div>
    {(error || plans.error || catalogue.error || evaluated.error) && <div className="sxt-error" role="alert">{error || (plans.error ?? catalogue.error ?? evaluated.error as Error)?.message}<Button small label="Try again" onClick={() => { setError(''); void plans.refetch(); void catalogue.refetch(); void evaluated.refetch(); }} /></div>}
    {deletedPlanName && <div className="sxt-plan-notice" role="status">Deleted {deletedPlanName}. <Button small label="Open change history to undo…" onClick={() => openWindow('changeHistory', { year })} /></div>}
    {view === 'strategies' && householdId && <Recommendations key={householdId+year} household={householdId} year={year} onTools={setToolContext} onStrategy={showStrategy} />}
    {view === 'guide' ? <TechniqueGuide onTools={setToolContext} catalog={catalogue.data} onSelect={showStrategy}/> : view !== 'strategies' ? <PlanningViews year={year} view={view} request={throttled} selected={draft.id} plans={plans.data ?? []} dirty={draft.dirty} onUsePlan={async (name, body) => {
      if (!(await canLeave())) return;
      await run(async () => {
        sameHousehold();
        const saved = await createScenario(year, { name, data: body }, householdId ?? undefined);
        sameHousehold(); pendingSavedId.current = saved.id;
        setDraft({ id: saved.id, name: saved.name, body: copy(saved.data), rev: saved.rev, dirty: false });
        setView('strategies'); await invalidateAll(); toast(`Saved ${saved.name}`);
      });
    }} onSelect={(id) => { const p = plans.data?.find((v) => v.id === id); if (p) void pickPlan(p).catch(fail); }} onDidIt={(id) => { const card = result?.cards.find((c) => c.id === id); if (card) void did(card); }} /> : <>
      <div className="sxt-plan-mobile-tabs" role="group" aria-label="Plan columns">{[['catalogue', 'Strategies'], ['plan', 'Your plan'], ['result', 'Result']].map(([id, label]) => <Button key={id} label={label} aria-pressed={column === id} onClick={() => setColumn(id)} />)}</div>
      <div className={`sxt-plan-columns sxt-plan-show-${column}`}>
        <aside className="sxt-panel sxt-plan-catalogue">
          <h3>Add a strategy</h3>
          <label className="sxt-plan-field">Search strategies<input ref={catalogueSearch} type="search" value={search} onChange={(e) => setSearch(e.target.value)} placeholder="401k, charity, Roth…" /></label>
          {catalogue.isLoading && <Spinner label="Finding strategies…" />}
          {!!catalogue.data?.suggested.filter(matching).length && <section><h4>Suggested for you</h4>{catalogue.data.suggested.filter(matching).map((entry, i) => <CatalogueRow key={`${entry.type}:${entry.person}:${i}`} entry={entry} onTools={() => setToolContext({ title: entry.title, strategy: entry.type })} onAdd={() => add(entry)} />)}</section>}
          <h4>All strategies</h4>
          {(catalogue.data?.groups ?? []).map((group) => {
            const entries = group.entries.filter(matching);
            return !!entries.length && <details key={group.id} open={!!search || group.id === 'retirement'}><summary>{group.title} ({entries.length})</summary>{entries.map((entry, i) => <CatalogueRow key={`${entry.type}:${entry.person}:${i}`} entry={entry} onTools={() => setToolContext({ title: entry.title, strategy: entry.type })} onAdd={() => add(entry)} />)}</details>;
          })}
          {!!catalogue.data?.doesntFit.filter(matching).length && <details open={search.trim() ? true : undefined}><summary>Doesn't fit you ({catalogue.data.doesntFit.filter(matching).length})</summary>{catalogue.data.doesntFit.filter(matching).map((entry, i) => <CatalogueRow key={`${entry.type}:${entry.person}:${i}`} entry={entry} onTools={() => setToolContext({ title: entry.title, strategy: entry.type })} onAdd={() => add(entry)} />)}</details>}
        </aside>
        <section className="sxt-plan-stack">
          <div className="sxt-plan-stack-heading"><h3>{draft.name}{selectedChosen ? ' ★' : ''} · {draft.body.strategies.filter((s) => s.enabled).length} on · {draft.body.strategies.filter((s) => !s.enabled).length} off</h3><span aria-live="polite">{stale ? 'Figuring…' : draft.dirty ? 'Unsaved plan changes' : draft.id ? 'All saved' : 'Not saved yet'}</span></div>
          <div className="sxt-plan-actions"><Button small label="Rename" onClick={() => void run(async () => { const name = await promptBox('Plan name', { defaultValue: draft.name, title: 'Rename plan' }); if (name?.trim()) setDraft((d) => ({ ...d, name: name.trim(), dirty: true })); })} /><Button small label={selectedChosen ? 'Chosen plan ★' : 'Make chosen plan ★'} onClick={makeChosen} disabled={busy || selectedChosen} /><Button small label="Duplicate" onClick={() => void run(() => save(true))} disabled={busy || evaluated.isError || stale} />{!!draft.id && <Button small variant="danger" label="Delete plan" disabled={busy} onClick={removePlan} />}</div>
          {!result && evaluated.isLoading && <Spinner label="Figuring this plan…" />}
          {!draft.body.strategies.length && <div className="sxt-panel sxt-plan-empty"><h3>Try a way to pay less tax</h3><p>Pick a strategy on the left, tune the amount and watch the result. Your documents and details stay unchanged.</p></div>}
          {(result?.cards ?? []).filter((c) => draft.body.strategies.some((s) => s.id === c.id)).map((card) => {
            const strategy = draft.body.strategies.find((s) => s.id === card.id)!;
            const index = draft.body.strategies.indexOf(strategy);
            return <StrategyCard key={card.id} card={card} strategy={strategy} onTools={() => openCardTools(card, strategy)} stale={stale || evaluated.isError} onLabel={(label) => changeStrategy(card.id, (s) => ({ ...s, params: { ...s.params, label } }))} onControl={(control, value) => changeControl(card.id, control, value)} onToggle={() => changeStrategy(card.id, (s) => ({ ...s, enabled: !s.enabled }))} onMove={(offset) => reorder(card.id, offset)} first={index === 0} last={index === draft.body.strategies.length - 1} onRemove={() => editBody((b) => ({ ...b, strategies: b.strategies.filter((s) => s.id !== card.id) }))} onDidIt={() => void did(card)} busy={busy} />;
          })}
          <label className="sxt-plan-field sxt-panel">Plan notes<textarea rows={3} value={draft.body.notes ?? ''} onChange={(e) => editBody((b) => ({ ...b, notes: e.target.value }))} placeholder="What matters to your household about this plan" /></label>
          <p className="sxt-plan-small">Moves share the same tax brackets. Reordering changes how the total is split. What-if facts are applied before the other strategies.</p>
        </section>
        <aside className={`sxt-panel sxt-plan-result${stale ? ' sxt-plan-working' : ''}`} aria-label="Result with this plan" aria-busy={stale}>
          {result ? <ResultColumn result={result} onView={setView} /> : <p>The result will appear here after the plan is figured.</p>}
        </aside>
      </div>
    </>}
  </div>;
}

function CatalogueRow({ entry, onAdd, onTools }: { entry: CatalogEntry; onAdd: () => void; onTools: () => void }) {
  const unavailable = entry.fit.state === 'doesntFit' || entry.fit.state === 'tooLate';
  return <div className="sxt-plan-catalogue-row"><div><strong>{entry.title}</strong>{entry.fit.upTo !== undefined && <span>Up to {money(entry.fit.upTo)} in tax</span>}{entry.fit.reason && <p>{entry.fit.reason}</p>}{entry.notice && <small>{entry.notice}</small>}</div><Button small label="Tools" onClick={onTools}/><Button small label="+ Add" disabled={unavailable} onClick={onAdd} /></div>;
}

function StrategyCard({ card, strategy, onTools, stale, onControl, onLabel, onToggle, onMove, first, last, onRemove, onDidIt, busy }: { card: Card; strategy: Strategy; onTools: () => void; stale: boolean; onControl: (control: Control, value: string | number | boolean) => void; onLabel: (value: string) => void; onToggle: () => void; onMove: (offset: number) => void; first: boolean; last: boolean; onRemove: () => void; onDidIt: () => void; busy: boolean }) {
  return <article className={`sxt-panel sxt-plan-card${!strategy.enabled ? ' sxt-plan-off' : ''}`} aria-label={card.title} onKeyDown={(e) => { if (e.altKey && ['ArrowUp', 'ArrowDown'].includes(e.key)) { e.preventDefault(); onMove(e.key === 'ArrowUp' ? -1 : 1); } }}>
    <div className="sxt-plan-card-heading"><label><input type="checkbox" checked={strategy.enabled} onChange={onToggle} /><strong>{card.title}</strong></label><strong className={card.inPlan.tax <= 0 ? 'sxt-plan-saving' : 'sxt-plan-cost'}>{card.headline}</strong></div>
    <p>{card.description}</p><Button small label="Open strategy tools" onClick={onTools}/>
    {card.adjusted && <p className="sxt-plan-notice">{card.adjusted}</p>}
    {card.fit.reason && <p>{card.fit.reason}</p>}
    {card.whatIf && <label className="sxt-plan-field">Describe this what-if<input maxLength={80} value={String(strategy.params?.label ?? '')} disabled={!strategy.enabled || busy} onChange={(e) => onLabel(e.target.value)} /></label>}
    <fieldset className="sxt-plan-controls" disabled={!strategy.enabled || busy}><legend className="sxt-plan-sr-only">Settings for {card.title}</legend>{(card.controls ?? []).map((control) => <StrategyControl key={control.id} control={control} params={strategy.params} pending={stale} cardId={card.id} onChange={(value) => onControl(control, value)} />)}</fieldset>
    {card.start && <p className="sxt-plan-small">{card.start}</p>}
    {card.room && <p>{card.room}</p>}{card.how && <p><b>How:</b> {card.how}</p>}{card.deadline && <p><b>Do it by:</b> {card.deadline.words}</p>}
    <p className={stale ? 'sxt-plan-working' : ''}>{card.inPlan.words}</p>
    {card.inPlan.cash.map((c, i) => <p key={i}><b>Cash needed:</b> {c.words}</p>)}
    {card.twoYears && <p className="sxt-plan-notice">{card.twoYears.words}</p>}
    {card.notice && <p className="sxt-plan-small">{card.notice}</p>}
    <details><summary>Details: What happens · Money moves · Watch · Worth it when · Rules and sources</summary><p>{card.compare}</p>{([['What happens', card.details.whatHappens], ['Money moves', card.details.moneyMoves], ['Watch', card.details.watch], ['Worth it when', card.details.worthItWhen]] as const).map(([label, words]) => words && <section key={label}><h4>{label}</h4><p>{words}</p></section>)}<h4>Rules and sources</h4>{card.details.rules.map((rule, i) => <p key={i}>{rule.url ? <a href={rule.url} target="_blank" rel="noreferrer">{rule.text}</a> : rule.text} · {rule.source}{rule.checked ? ` · checked ${rule.checked}` : ''}</p>)}</details>
    <div className="sxt-plan-actions"><Button small label="Move up" disabled={first} onClick={() => onMove(-1)} /><Button small label="Move down" disabled={last} onClick={() => onMove(1)} /><Button small label="Remove" onClick={onRemove} />{card.filingTime && strategy.enabled && <Button small label={card.didIt ?? 'Did it? Add to my return'} disabled={busy || !!card.didIt || stale} onClick={onDidIt} />}</div>
  </article>;
}

function StrategyControl({ control: c, params, pending, cardId, onChange }: { control: Control; params: Strategy['params']; pending: boolean; cardId: string; onChange: (value: string | number | boolean) => void }) {
  const id = `sxt-${cardId}-${c.id}`;
  const raw = params?.[c.id];
  const number = pending && typeof raw === 'number' ? c.cents ? raw / 100 : raw : c.value;
  const text = pending && typeof raw === 'string' ? raw : c.text ?? '';
  if (c.kind === 'choice') return <label className="sxt-plan-field" htmlFor={id}>{c.label}<select id={id} value={text} onChange={(e) => onChange(e.target.value)}>{c.options.map((option) => <option key={option.value} value={option.value}>{option.label}</option>)}</select>{c.options.find((option) => option.value === text)?.words && <small>{c.options.find((option) => option.value === text)?.words}</small>}</label>;
  if (c.kind === 'date') return <label className="sxt-plan-field" htmlFor={id}>{c.label}<input id={id} type="date" value={text} onChange={(e) => onChange(e.target.value)} /></label>;
  if (c.kind === 'toggle') return <label className="sxt-plan-check" htmlFor={id}><input id={id} type="checkbox" checked={typeof raw === 'boolean' ? raw : !!number} onChange={(e) => onChange(e.target.checked)} />{c.label}</label>;
  return <div className="sxt-plan-amount"><label htmlFor={id}>{c.label}</label><div className="sxt-plan-amount-row"><span aria-hidden="true">{c.kind === 'percent' ? '%' : '$'}</span><input id={id} type="number" min={c.min} max={c.max} step={c.cents ? '0.01' : 1} value={number} onChange={(e) => { if (e.target.value !== '' && Number.isFinite(e.target.valueAsNumber)) onChange(e.target.valueAsNumber); }} />{c.quickPicks.map((pick, i) => <Button key={i} small label={pick.label} onClick={() => onChange(pick.amount)} />)}</div><input aria-label={`${c.label} slider`} type="range" min={c.min} max={c.max || c.min} step={c.step || 1} value={number} onChange={(e) => onChange(Number(e.target.value))} />{!!c.stops.length && <div className="sxt-plan-stops">{c.stops.map((stop, i) => <Button key={i} variant="link" small label={`${c.kind === 'percent' ? `${stop.amount}%` : money(stop.amount)}: ${stop.label}`} onClick={() => onChange(stop.amount)} />)}</div>}{!!c.stretches.length && <details className="sxt-plan-small"><summary>What each extra dollar saves</summary><ul>{c.stretches.map((s, i) => <li key={i}>{money(s.from)} to {money(s.to)}: {s.centsPerDollar >= 0 ? `saves ${s.centsPerDollar}` : `costs ${Math.abs(s.centsPerDollar)}`} cents per dollar</li>)}</ul></details>}</div>;
}

function ResultColumn({ result, onView }: { result: PlanResult; onView: (view: PlanningView) => void }) {
  const r = result.result;
  const maxSaving = Math.max(1, ...result.waterfall.map((s) => Math.abs(s.saving)));
  return <><h3>Result</h3><dl className="sxt-plan-result-list"><dt>At filing</dt><dd className={r.atFiling.state === 'owe' ? 'sxt-plan-cost' : 'sxt-plan-saving'}><strong>{r.atFiling.headline}</strong><small>{r.atFilingWords}</small></dd><dt>Your {result.year} tax</dt><dd><strong>{r.taxWords}</strong></dd><dt>Your paychecks</dt><dd>{r.takeHomeWords}</dd><dt>Cash needed</dt><dd>{r.cash.length ? r.cash.map((c, i) => <div key={i}>{c.words}</div>) : 'None'}</dd></dl>{r.sentence && <p>{r.sentence}</p>}<h4>How each step saves</h4><div className="sxt-plan-waterfall" role="img" aria-label="Tax saved by each step. The same amounts are listed in the table below.">{result.waterfall.map((step) => <div key={step.strategy}><span>{step.label}</span><i style={{ width: `${Math.max(1, Math.abs(step.saving) / maxSaving * 100)}%`, background: step.saving < 0 ? '#b45309' : '#7c3aed' }} /><b>{money(step.saving)}</b></div>)}</div><details><summary>Show as a table</summary><table className="sxt-plan-table"><thead><tr><th>Step</th><th>Tax saved</th></tr></thead><tbody>{result.waterfall.map((step) => <tr key={step.strategy}><th>{step.label}</th><td>{money(step.saving)}</td></tr>)}</tbody></table></details><p>Tax on your next $100: {money(r.taxOnNext100)}</p><Button small label="Where your income sits" onClick={() => onView('income')} /><Button small label="Thresholds near you" onClick={() => onView('income')} /><Button small label="What the next $1,000 costs" onClick={() => onView('next')} /></>;
}

function CompletedStep({ card, today, onDone }: { card: Card; today: string; onDone: (date: string | null) => void }) {
  const [date, setDate] = useState(today);
  return <form className="sxt-plan-completed" onSubmit={(e) => { e.preventDefault(); if (date) onDone(date); }}><p><b>{card.title}</b></p><p>This adds the completed step to Details on your real return. Check that the amount in your saved plan is what you actually did.</p><p>{card.controls.filter((c) => c.kind === 'amount').map((c) => `${c.label}: ${money(c.value)}`).join(' · ')}</p><label className="sxt-plan-field">When did you do it?<input autoFocus required type="date" value={date} onChange={(e) => setDate(e.target.value)} /></label><div className="sx-dlg-buttons"><Button label="Cancel" onClick={() => onDone(null)} /><Button variant="primary" type="submit" label="Add to my return" disabled={!date} /></div></form>;
}

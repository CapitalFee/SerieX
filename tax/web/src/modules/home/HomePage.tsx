import { Recommendations } from '../plan/Recommendations';
import { AssistantSharing } from './AssistantSharing';
import { useState } from 'react';
import { ArrowRight, CalendarPlus, Clock3, MoreHorizontal } from 'lucide-react';
import { markStepDone, printToDoList, startNextYear, useHome, useSampleState } from '@/api/engineHooks';
import { useYears } from '@/api/hooks';
import type { YearButton } from '@/api/engine';
import { Button, EmptyState, SidePanel, Spinner, showContextMenu, toast, type MenuItem } from '@/components';
import { openYear, useSession } from '@/state/session';
import { isStepId } from '@/state/steps';
import { taxYearFacts } from '@/state/taxYears';
import { openWindow } from '@/windows/windowStore';
import { removeTaxYear, setYearKind } from '@/modules/households/actions';
import { goToTaxTarget } from '@/modules/return/navigation';
import '@/modules/return/return.css';

/** Every number and suggested next action comes from the household engine. */
export default function HomePage() {
  const household = useSession((s) => s.household);
  const currentYear = useSession((s) => s.year);
  const home = useHome();
  const years = useYears();
  const recommendationYear = years.data?.find(y => y.year === currentYear && y.kind !== 'prior')?.year
    ?? years.data?.find(y => y.kind === 'return')?.year
    ?? years.data?.find(y => y.kind === 'planning')?.year;
  const sample = useSampleState();
  const [error, setError] = useState('');
  const [busy, setBusy] = useState('');
  const [fromYear, setFromYear] = useState<number | null>(null);
  const [raise, setRaise] = useState('0');
  const [blank, setBlank] = useState(false);
  const [copyPlan, setCopyPlan] = useState(true);
  if (!household) return null;
  const data = home.data;

  function yearAction(b: YearButton) {
    if (b.action === 'startNextYear') { setFromYear(b.year); return; }
    if (b.action === 'interview') { openWindow('people'); return; }
    openYear(b.year, isStepId(b.step) ? b.step : undefined);
  }
  function cardMenu(year: number): MenuItem[] {
    const y = years.data?.find((v) => v.year === year);
    if (!y) return [];
    const facts = taxYearFacts(year);
    return [{ label: '&Open', onClick: () => openYear(year) }, { separator: true },
      ...(y.kind === 'planning' ? [{ label: 'Make it a &return year', disabled: facts?.planningOnly, onClick: () => void setYearKind(household!.id, year, 'return') }]
        : y.kind === 'return' ? [{ label: 'Make it a &planning year', onClick: () => void setYearKind(household!.id, year, 'planning') }] : []),
      { label: 'Re&move this year…', onClick: () => void removeTaxYear(household!.id, household!.name, year, y.kind) }];
  }
  async function mark(id: string, year: number, done: boolean) {
    setBusy(id); setError('');
    try { await markStepDone(year, id, done); }
    catch (e) { setError((e as Error).message); }
    finally { setBusy(''); }
  }
  async function nextYear() {
    if (!fromYear) return;
    const amount = Number(raise);
    if (!Number.isFinite(amount) || amount < -50 || amount > 50) { setError('Enter an expected change between −50% and 50%.'); return; }
    setBusy('next-year'); setError('');
    try {
      const next = await startNextYear(fromYear, { raisePercent: amount, blank, copyPlan });
      setFromYear(null); openYear(next.year, 'documents'); toast(`Started ${next.year} for planning`);
    } catch (e) { setError((e as Error).message); }
    finally { setBusy(''); }
  }

  return <div className="sxt-page" data-home=""><div className="sxt-page-inner sxt-home">
    <header className="sxt-home-head"><h1 className="sxt-home-title">{household.name}</h1>{data?.headline && <div className="sxt-daysleft"><Clock3 size={15} /><span>{data.headline}</span></div>}</header>
    <AssistantSharing key={household.id} household={household.id}/>
    {sample.data?.sample && <p className="sxt-note">{sample.data.banner}</p>}
    {error && <p className="sxt-error" role="alert">{error}</p>}
    {home.error && <EmptyState compact title="The household overview could not be read" message={`${(home.error as Error).message}${data ? ' The information below may be out of date.' : ''}`} action={{ label: 'Try again', onClick: () => void home.refetch() }} />}
    {home.isLoading && !data ? <Spinner center label="Reading your household…" /> : data && <>
      {data.start && <section className="sxt-nextbar"><div><b>Start here: tell us about your household.</b><p>About 5 minutes.</p></div><Button variant="primary" label="Start" onClick={() => openWindow('people')} /></section>}
      <div className="sxt-yearcards">
        {data.cards.map((card, i) => <section key={`${card.year}-${card.kind}`} className={`sxt-yearcard${card.year === currentYear ? ' sxt-yearcard-current' : ''}`} data-year-card={card.year} data-kind={card.kind}>
          <div className="sxt-yearcard-head"><h2>{card.title}</h2>{card.state !== 'notSetUp' && <button type="button" className="sx-iconbtn" title={`More actions for ${card.year}`} aria-label={`More actions for ${card.year}`} onClick={(e) => { const r = e.currentTarget.getBoundingClientRect(); showContextMenu({ x: r.right - 4, y: r.bottom + 2 }, cardMenu(card.year)); }}><MoreHorizontal size={16} /></button>}</div>
          {card.body && <p className="sxt-yearcard-text">{card.body}</p>}
          {card.box && <div className="sxt-yearcard-lines"><p style={{ color: card.box.resultBox.state === 'owe' ? '#b45309' : '#15803d', fontSize: 17, fontWeight: 600 }}>{card.box.resultBox.headline}</p><p>{card.box.resultBox.second}</p></div>}
          {card.plan && <p style={{ color: '#5b21b6' }}>{card.plan}</p>}
          {card.documents && <p>{card.documents}</p>}{card.findings && <p>{card.findings}</p>}
          {card.box?.tables && <p className="sxt-small sxt-muted">{card.box.tables.forms} · checked {card.box.tables.checked}</p>}
          <div className="sxt-yearcard-foot"><Button variant={i === 0 ? 'primary' : 'secondary'} label={card.button.label} onClick={() => yearAction(card.button)} data-continue={card.year} icon={ArrowRight} /></div>
        </section>)}
        <button type="button" className="sxt-yearcard sxt-yearcard-add" onClick={() => openWindow('addYear', { hid: household.id })} data-add-year=""><CalendarPlus size={22} /><b>Add a year</b><span>Last year&rsquo;s return or numbers, or next year to plan ahead.</span></button>
      </div>
      {data.next && <div className="sxt-nextbar" data-next-for-household=""><div className="sxt-flex1"><b>Next for this household:</b> {data.next.words}</div><Button label={data.next.button} onClick={() => goToTaxTarget(data.next!.year, data.next!.target)} icon={ArrowRight} data-next-action="" /></div>}
      {recommendationYear && <Recommendations key={household.id + recommendationYear} household={household.id} year={recommendationYear} />}
      <div className="sxt-home-boxes">
        <section className="sxt-homebox" data-coming-up="" aria-label="Coming up"><h2 className="sxt-homebox-title">{data.comingUp.title || 'Coming up'}</h2>
          {data.comingUp.steps.length ? <><div>{data.comingUp.steps.map((step) => <div key={step.id} className="sxt-home-step" data-done={!!step.done}>
            <input type="checkbox" checked={!!step.done} disabled={busy === step.id} aria-label={`Mark ${step.text} ${step.done ? 'not done' : 'done'}`} onChange={(e) => void mark(step.id, step.year, e.target.checked)} />
            <div><b>{step.when}</b><small>{step.done ? `Done ${step.done}` : step.daysLeft < 0 ? `${Math.abs(step.daysLeft)} days past` : `${step.daysLeft} ${step.daysLeft === 1 ? 'day' : 'days'} left`}</small></div>
            <div className="sxt-home-step-text"><button type="button" className="sx-linkbtn" onClick={() => goToTaxTarget(step.year, step.target)}>{step.text}</button>{step.more && <small>{step.more}</small>}</div>
          </div>)}</div><p><Button small label="Print the to-do list" busy={busy === 'todo'} onClick={() => { setBusy('todo'); setError(''); void printToDoList(data.comingUp.year, `${household.name}-${data.comingUp.year}-to-do.pdf`).catch((e) => setError((e as Error).message)).finally(() => setBusy('')); }} /></p></>
            : <p className="sxt-homebox-text">Choose a plan in step 4, Plan, to keep its dated steps here.</p>}
        </section>
        <section className="sxt-homebox" data-needs-you="" aria-label="Needs you"><h2 className="sxt-homebox-title">Needs you</h2>
          {data.needsYou.length ? <ul className="sxt-needs">{data.needsYou.map((item) => <li key={`${item.year}-${item.id}`}><button type="button" className="sxt-needs-item" onClick={() => goToTaxTarget(item.year, item.target)}><span aria-hidden="true">{item.kind === 'fix' ? '■' : item.kind === 'check' ? '▲' : '◷'}</span><span>{item.title}{data.cards.length > 1 ? ` (${item.year})` : ''}</span></button></li>)}</ul> : <p className="sxt-homebox-text">Nothing to fix. Everything we can check looks right.</p>}
          <p><Button small label="Open findings" onClick={() => { const year = data.next?.year || data.comingUp.year || currentYear; if (year) { openYear(year, 'return'); window.setTimeout(() => window.dispatchEvent(new CustomEvent('sxt:findings', { detail: { year } })), 150); } }} /></p>
        </section>
      </div>
    </>}
    <SidePanel open={fromYear !== null} onClose={() => setFromYear(null)} title={fromYear ? `Start ${fromYear + 1} from ${fromYear}` : 'Start next year'} width={470} position="fixed" footer={<><Button label="Cancel" disabled={busy === 'next-year'} onClick={() => setFromYear(null)} /><Button variant="primary" label="Start planning year" busy={busy === 'next-year'} onClick={() => void nextYear()} /></>}>
      <p>People and carryovers come with you. Your existing return stays as it is.</p><p><label><input type="checkbox" checked={blank} onChange={(e) => setBlank(e.target.checked)} /> Expect the same documents, with amounts left blank</label></p>
      {!blank && <p><label>Expected change in income amounts (%) <input type="number" min={-50} max={50} step="0.1" value={raise} onChange={(e) => setRaise(e.target.value)} /></label><small className="sxt-return-caption">Copied amounts are estimates, ready for you to change.</small></p>}
      <p><label><input type="checkbox" checked={copyPlan} onChange={(e) => setCopyPlan(e.target.checked)} /> Copy ongoing moves from the chosen plan</label></p>
      {error && <p className="sxt-error" role="alert">{error}</p>}
    </SidePanel>
  </div></div>;
}

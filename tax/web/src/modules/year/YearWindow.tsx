// A year keeps its five steps in one workspace. All displayed tax amounts come from the engine.
import { lazy, Suspense, useEffect, useMemo, useRef, useState } from 'react';
import { ArrowRight, History } from 'lucide-react';
import type { Year } from '@/api/types';
import type { Prior } from '@/api/model';
import type { Target, ResultBox as ResultBoxData } from '@/api/engine';
import { invalidateAll, saveSection, useDocuments, useScenarios, useSection, useYears } from '@/api/hooks';
import { usePrintPackage, useYearResult } from '@/api/engineHooks';
import { Badge, Button, EmptyState, Spinner, useHotkeys } from '@/components';
import { useWindow } from '@/windows/WindowContext';
import { openWindow } from '@/windows/windowStore';
import { Popover } from '@/shell/Popover';
import { openYear, rememberStep, useSession } from '@/state/session';
import { STEPS, stepDef, stepLabel, stepNext, type StepId } from '@/state/steps';
import { hasSteps, yearLongTitle, yearTitle } from '@/state/taxYears';
import { travelHistory } from '@/state/history';
import { newPrior, PriorNumbersEditor } from '@/modules/households/HouseholdFields';

const DocumentsStep = lazy(() => import('@/modules/documents/DocumentsStep'));
const DetailsStep = lazy(() => import('@/modules/details/DetailsStep'));
const ReturnStep = lazy(() => import('@/modules/return/ReturnStep'));
const PlanStep = lazy(() => import('@/modules/plan/PlanStep'));
const PrintStep = lazy(() => import('@/modules/print/PrintStep'));
const PAGES = { documents: DocumentsStep, details: DetailsStep, return: ReturnStep, plan: PlanStep, print: PrintStep };

export interface YearWindowProps { year: number; step?: StepId; target?: Target }
export default function YearWindow({ year, step, target }: YearWindowProps) {
  const win = useWindow();
  const household = useSession(s => s.household);
  const years = useYears();
  const result = useYearResult(year);
  const printPackage = usePrintPackage(household?.years.find(y => y.year === year)?.kind === 'prior' ? null : year);
  const docs = useDocuments(year);
  const plans = useScenarios(year);
  const review = useSection(year, 'review');
  const label = (s: typeof STEPS[number], kind?: string) => review.data?.data?.preparerMode && s.id === 'details' ? 'Workpaper' : review.data?.data?.preparerMode && s.id === 'print' && kind !== 'planning' ? 'Client delivery' : stepLabel(s, kind);

  const [chip, setChip] = useState<string | null>(null);
  const previousResult = useRef<{ year: number; key: string; headline: string }>();
  const [announcement, setAnnouncement] = useState('');
  const [planBox,setPlanBox] = useState<ResultBoxData|null>(null);
  const y = useMemo(() => years.data?.find(v => v.year === year), [years.data, year]);
  const current = stepDef(step);
  const next = STEPS[current.num];
  const actual = result.data;
  const Page = PAGES[current.id];
  useEffect(()=>{ const update=(e:Event)=>{const detail=(e as CustomEvent<{year:number;box:ResultBoxData|null}>).detail;if(detail.year===year)setPlanBox(detail.box);};window.addEventListener('sxt:plan-result',update);return()=>window.removeEventListener('sxt:plan-result',update);},[year]);
  useEffect(() => { if (y) win.setTitle(yearTitle(year, y.kind)); }, [y?.kind, year]);
  useEffect(() => { if (household && y && hasSteps(y.kind)) rememberStep(household.id, year, current.id); }, [household?.id, y?.kind, year, current.id]);
  useEffect(() => {
    if (!actual) return;
    const old = previousResult.current;
    if (old && old.year === year && old.key !== actual.key && old.headline !== actual.resultBox.headline) setChip(old.headline + ' → ' + actual.resultBox.headline);
    previousResult.current = { year, key: actual.key, headline: actual.resultBox.headline };
    const timer = setTimeout(() => setChip(null), 8000);
    return () => clearTimeout(timer);
  }, [actual?.key, year]);
  useEffect(() => { const timer = setTimeout(() => setAnnouncement(actual?.resultBox.headline ?? ''), 1000); return () => clearTimeout(timer); }, [actual?.resultBox.headline]);
  useEffect(() => {
    if (!target) return;
    const timer = setTimeout(() => window.dispatchEvent(new CustomEvent('sxt:target', { detail: { year, target } })), 250);
    return () => clearTimeout(timer);
  }, [target, year, current.id]);
  const goNext = () => {
    if (current.id === 'documents' && docs.data?.length === 0) { window.dispatchEvent(new CustomEvent('sxt:add-document',{detail:{year}})); return; }
    if (current.id === 'return' && actual && actual.counts.fix > 0) { window.dispatchEvent(new CustomEvent('sxt:findings',{detail:{year}})); return; }
    if (next) openYear(year, next.id);
  };
  useHotkeys({ 'ctrl+enter': (e) => { if (e.target instanceof HTMLTextAreaElement) return false; goNext(); }, 'meta+enter': (e) => { if (e.target instanceof HTMLTextAreaElement) return false; goNext(); } }, [year, next?.id]);
  if (years.isLoading) return <Spinner center label="Loading the year..." />;
  if (years.error || !y) return <EmptyState title="The year could not be read" message={years.error instanceof Error ? years.error.message : `${year} is not in this household.`} action={{label:'Go to Home',onClick:()=>openWindow('home')}} />;
  const docCount = docs.data?.length ?? 0;
  const realDocs = docs.data?.filter(d => d.data.status !== 'expected').length ?? 0;
  const status = (id: StepId) => {
    if (!actual) return '';
    if (id === 'documents') return `${realDocs} of ${docCount}${actual.status.estimates ? ` · ${actual.status.estimates} estimate${actual.status.estimates === 1 ? '' : 's'}` : ''}`;
    if (id === 'details') return actual.status.questions ? `${actual.status.questions} left` : '✓';
    if (id === 'return') return actual.counts.words;
    if (id === 'plan') return plans.data?.length ? `${plans.data.length} plan${plans.data.length === 1 ? '' : 's'}` : 'No plan yet';
    return printPackage.data?.stepWords ?? (actual.filed ? `Filed ${actual.filed}` : '');
  };
  return <div className="sxt-year" data-year-window={year}>
    <div className="sxt-yearbar">
      <nav className="sxt-crumbs" aria-label="Where you are"><button type="button" className="sx-linkbtn" onClick={()=>openWindow('home')}>{household?.name}</button><span aria-hidden="true">›</span><span>{yearLongTitle(year,y.kind)}</span>{hasSteps(y.kind)&&<><span aria-hidden="true">›</span><b>{label(current,y.kind)}</b></>}</nav>
      <span className="sxt-spacer" />
      {hasSteps(y.kind) && <ResultBox year={year} planBox={current.id==='plan'||current.id==='return'?planBox:null} />}
      {next && hasSteps(y.kind) && <Button icon={ArrowRight} variant="primary" label={current.id==='documents'&&docs.data?.length===0?'Add your first document':current.id==='return'&&actual?.counts.fix?`Fix ${actual.counts.fix} thing${actual.counts.fix===1?'':'s'} first`:stepNext(current,y.kind)} onClick={goNext} data-next-step={next.id} />}
    </div>
    {hasSteps(y.kind) && <div className="sxt-steps" role="tablist" aria-label={`Steps of ${yearTitle(year,y.kind)}`}>
      {STEPS.map(s=><button type="button" key={s.id} role="tab" id={`sxt-step-${year}-${s.id}`} aria-controls={`sxt-content-${year}`} aria-selected={s.id===current.id} tabIndex={s.id===current.id?0:-1} className={`sxt-step${s.id===current.id?' sxt-on':''}`} data-step={s.id} title={`${label(s,y.kind)} (Alt+${s.num})`} onKeyDown={e=>{const offset=e.key==='ArrowRight'?1:e.key==='ArrowLeft'?-1:0;if(offset){e.preventDefault();const v=STEPS[(s.num-1+offset+5)%5];openYear(year,v.id);requestAnimationFrame(()=>document.getElementById(`sxt-step-${year}-${v.id}`)?.focus());}}} onClick={()=>openYear(year,s.id)}><span className="sxt-stepnum">{s.num}</span><span className="sxt-step-label">{label(s,y.kind)}<small>{status(s.id)}</small></span></button>)}
    </div>}
    <span className="sxt-visually-hidden" role="status" aria-live="polite">{announcement}</span>
    {chip && <div className="sxt-changechip" role="status">{chip}<Button small label="Undo" onClick={()=>void travelHistory(year,'undo',invalidateAll)}/><button type="button" className="sx-linkbtn" onClick={()=>setChip(null)} aria-label="Dismiss change">×</button></div>}
    <div className="sxt-year-body" id={`sxt-content-${year}`} role="tabpanel" aria-labelledby={hasSteps(y.kind)?`sxt-step-${year}-${current.id}`:undefined} tabIndex={-1}>
      <Suspense fallback={<Spinner center label="Opening the step..." />}>
        {hasSteps(y.kind) ? <Page key={`${year}:${current.id}`} year={year} /> : <PriorYearPage year={year} />}
      </Suspense>
    </div>
    {result.error && <div className="sxt-error" role="alert">The return could not be updated: {(result.error as Error).message}<Button small label="Try again" onClick={()=>void result.refetch()}/></div>}
    <div className="sxt-year-foot"><button type="button" className="sx-linkbtn" onClick={()=>openWindow('changeHistory',{year})}><History size={12}/> Change history</button>{actual?.tables.text}</div>
  </div>;
}

function ResultBox({year,planBox}:{year:number;planBox:ResultBoxData|null}) {
  const q=useYearResult(year);
  const [open,setOpen]=useState(false);
  const btn=useRef<HTMLButtonElement>(null);
  const r=q.data;
  const b=planBox??r?.resultBox;
  return <><button ref={btn} type="button" className={`sxt-resultbox sxt-result-${b?.state??'loading'}${planBox?' sxt-result-plan':''}`} aria-haspopup="dialog" aria-expanded={open} data-result-box="" title={b?.hover} onClick={()=>setOpen(v=>!v)}><span className="sxt-resultbox-main">{b?.headline??'Figuring your return…'}{b?.estimate&&<Badge tone="warning">Estimate</Badge>}</span><span className="sxt-resultbox-sub">{b?.second??'Your numbers stay here as you work'}</span></button>{open&&<Popover anchor={()=>btn.current} placement="below-end" onClose={()=>setOpen(false)} role="dialog" ariaLabel="Plain summary" className="sxt-resultpop"><div className="sxt-resultpop-body"><h3>{planBox?'Plan · a what-if, not your return':`Plain summary of ${year}`}</h3>{planBox?<><p>{b?.headline}</p><p>{b?.second}</p><p>{b?.hover}</p></>:r?.summary.map(row=><div key={row.id} className="sxt-summary-row"><span>{row.op} {row.label}</span><b>{new Intl.NumberFormat('en-US',{style:'currency',currency:'USD',maximumFractionDigits:0}).format(row.amount)}</b></div>)}<Button label="See your return" onClick={()=>{setOpen(false);openYear(year,'return');}}/></div></Popover>}</>;
}

function PriorYearPage({year}:{year:number}) {
  const saved=useSection(year,'prior');
  const [draft,setDraft]=useState<Prior|null>(null);
  const [error,setError]=useState('');
  const [busy,setBusy]=useState(false);
  const win=useWindow();
  const dirty=!!draft;
  useEffect(()=>{win.setDirty(dirty);return()=>win.setDirty(false);},[dirty]);
  useEffect(()=>{win.setBeforeClose(async()=>!dirty||window.confirm('These numbers are not saved. Close anyway?'));return()=>win.setBeforeClose(null);},[dirty]);
  if(saved.isLoading)return <Spinner center label="Reading last year’s numbers..."/>;
  return <div className="sxt-workspace"><h2>Last year in 8 numbers</h2><p>Your {year} return was filed elsewhere. These numbers help with {year+1}: losses and gifts carried over, and payments that avoid a penalty.</p>{error&&<p role="alert" className="sxt-error">{error}</p>}<PriorNumbersEditor value={draft??{...newPrior(),...saved.data?.data}} onChange={setDraft} year={year}/><Button variant="primary" label="Save last year’s numbers" disabled={!draft} busy={busy} onClick={()=>{if(!draft)return;setBusy(true);saveSection(year,'prior',saved.data?.rev??0,draft).then(async()=>{setDraft(null);await invalidateAll();}).catch(e=>setError(e.message)).finally(()=>setBusy(false));}}/></div>;
}

import { useEffect, useMemo, useRef, useState, type ReactNode } from 'react';
import type { NextThousand, OptimizeJob, OptimizeRequest, PlanRequest } from '@/api/engine';
import type { Scenario } from '@/api/model';
import type { Plan } from '@/api/types';
import { getHouseholdId } from '@/api/client';
import { useSection } from '@/api/hooks';
import { startOptimize, stopOptimize, useCompare, useFollowUp, useIncomeSits, useNextThousand, useOptimizeJob, useTwoYears } from '@/api/engineHooks';
import { Button, Spinner } from '@/components';
import { escHtml, printHtml } from '@/util/print';

export type PlanningView = 'strategies' | 'compare' | 'twoYears' | 'income' | 'next' | 'followUp' | 'optimizer' | 'guide' | 'tools';
const money = (n: number) => new Intl.NumberFormat('en-US', { style: 'currency', currency: 'USD', maximumFractionDigits: 0 }).format(n);
const percent = (n: number) => new Intl.NumberFormat('en-US', { style: 'percent', maximumFractionDigits: 2 }).format(n);
type Props = { year: number; view: PlanningView; request: PlanRequest; selected: number; plans: Plan[]; dirty: boolean; onUsePlan: (name: string, body: Scenario) => Promise<void>; onSelect: (id: number) => void; onDidIt: (id: string) => void };

export default function PlanningViews(props: Props) {
  switch (props.view) {
    case 'optimizer': return <Optimizer year={props.year} onUsePlan={props.onUsePlan} />;
    case 'compare': return <Compare {...props} />;
    case 'twoYears': return <TwoYears year={props.year} request={props.request} />;
    case 'income': return <Income year={props.year} request={props.request} />;
    case 'next': return <NextMoney year={props.year} request={props.request} />;
    case 'followUp': return <FollowUp year={props.year} selected={props.selected} dirty={props.dirty} onDidIt={props.onDidIt} />;
    default: return null;
  }
}

function LoadingError({ loading, error, children, retry }: { loading: boolean; error: unknown; children: ReactNode; retry: () => unknown }) {
  return <>{error ? <div role="alert" className="sxt-error">{error instanceof Error ? error.message : String(error)} <Button small label="Try again" onClick={() => void retry()} /></div> : loading ? <Spinner label="Figuring the numbers…" /> : null}{children}</>;
}

function Compare({ year, selected, plans, dirty, onSelect }: Props) {
  const [ids, setIds] = useState<number[]>(() => selected ? [selected] : plans.slice(0, 4).map((p) => p.id));
  const [allLines, setAllLines] = useState(false);
  const area = useRef<HTMLDivElement>(null);
  useEffect(() => setIds((chosen) => chosen.filter((id) => plans.some((p) => p.id === id))), [plans]);
  const request = useMemo(() => ({ plans: ids, allLines }), [ids, allLines]);
  const query = useCompare(year, request);
  const r = query.data;
  return <section className="sxt-panel sxt-plan-view"><div className="sxt-plan-view-heading"><h2>Compare plans · {year}</h2><Button label="Print comparison…" disabled={!r} onClick={() => { if (area.current) void printHtml(`Compare plans · ${year}`, `<h1>Compare plans · ${year}</h1><p>PLAN · NOT FOR FILING</p>${area.current.innerHTML}`); }} /></div><p>Differences are against your return. Choose up to four saved plans.</p>{dirty && <p className="sxt-plan-notice">This view compares saved plans. Save your changes to include them.</p>}<fieldset className="sxt-plan-compare-choices"><legend>Plans to compare</legend>{plans.map((p) => <label key={p.id}><input type="checkbox" checked={ids.includes(p.id)} disabled={!ids.includes(p.id) && ids.length >= 4} onChange={(e) => setIds((chosen) => e.target.checked ? [...chosen, p.id] : chosen.filter((id) => id !== p.id))} />{p.name}</label>)}{!plans.length && <p>Save a plan to compare it with your return.</p>}</fieldset><label className="sxt-plan-check"><input type="checkbox" checked={!allLines} onChange={(e) => setAllLines(!e.target.checked)} />Only lines that differ</label><LoadingError loading={query.isLoading} error={query.error} retry={query.refetch}>{r && <div ref={area} className={`sxt-plan-table-wrap${query.isFetching ? ' sxt-plan-working' : ''}`}><table className="sxt-plan-table"><thead><tr><th scope="col">What changes</th>{r.columns.map((c, i) => <th scope="col" key={i}>{c.plan ? <button className="sx-linkbtn" onClick={() => onSelect(c.plan!.id)}>{c.label}</button> : c.label}<small>{c.words}</small></th>)}</tr></thead><tbody>{r.rows.map((row) => <tr key={row.id}><th scope="row">{row.label}</th>{row.cells.map((cell, i) => <td key={i} className={cell.best ? 'sxt-plan-best' : ''}>{cell.words}{cell.best && <b> · best</b>}</td>)}</tr>)}<tr><th colSpan={r.columns.length + 1}>Form 1040 lines{allLines ? '' : ' that differ'}</th></tr>{r.lines.map((line) => <tr key={line.ref}><th scope="row">{line.number} · {line.label}</th>{line.values.map((value, i) => <td key={i}>{money(value)}</td>)}</tr>)}</tbody></table><p>{r.note}</p></div>}</LoadingError></section>;
}

function TwoYears({ year, request }: { year: number; request: PlanRequest }) {
  const query = useTwoYears(year, request);
  const r = query.data;
  return <section className="sxt-panel sxt-plan-view"><h2>Two years · {year} and {year + 1}</h2><LoadingError loading={query.isLoading} error={query.error} retry={query.refetch}>{r && <div className={query.isFetching ? 'sxt-plan-working' : ''}>{r.note && <p className="sxt-plan-notice">{r.note}</p>}{!!r.moves.length && <><h3>Moves that shift amounts between years</h3><ul className="sxt-plan-timing-list">{r.moves.map((card) => <li key={card.id}><b>{card.title}</b><p>{card.twoYears?.words ?? card.headline}</p></li>)}</ul><p>Open Strategies to change these moves. Each year's deduction is figured on its own.</p></>}<div className="sxt-plan-table-wrap"><table className="sxt-plan-table"><thead><tr><th>What changes</th><th>{r.years[0]}</th><th>{r.years[1]}{r.estimated ? ' (est.)' : ''}</th><th>Both years</th></tr></thead><tbody>{r.rows.map((row) => <tr key={row.id}><th>{row.label}</th><td>{row.thisWords ?? money(row.this)}</td><td>{row.nextWords ?? money(row.next)}</td><td>{row.bothWords ?? (row.id === 'deduction' ? '' : money(row.both))}</td></tr>)}</tbody></table></div><p><b>{r.sentence}</b></p><h3>Deductions each year, with the moves</h3><div className="sxt-plan-deductions" role="img" aria-label="Deduction comparison. The exact amounts appear in the table below.">{r.deductions.map((d, i) => <div key={i}><span>{d.year} · {d.label}</span><meter min={0} max={Math.max(1, ...r.deductions.map((v) => v.amount))} value={d.amount} /><b>{money(d.amount)}{d.used ? ' · used' : ''}</b></div>)}</div><details><summary>Show as a table</summary><table className="sxt-plan-table"><thead><tr><th>Year</th><th>Deduction</th><th>Amount</th><th>Used</th></tr></thead><tbody>{r.deductions.map((d, i) => <tr key={i}><td>{d.year}</td><th>{d.label}</th><td>{money(d.amount)}</td><td>{d.used ? 'Used' : 'Not used'}{d.note ? ` · ${d.note}` : ''}</td></tr>)}</tbody></table></details><p>{r.assumes}</p></div>}</LoadingError></section>;
}

function Income({ year, request }: { year: number; request: PlanRequest }) {
  const query = useIncomeSits(year, request);
  const r = query.data;
  return <section className="sxt-panel sxt-plan-view"><h2>Where your income sits · {year}</h2><LoadingError loading={query.isLoading} error={query.error} retry={query.refetch}>{r && <div className={query.isFetching ? 'sxt-plan-working' : ''}><p>{r.sentence}</p><div className="sxt-plan-brackets" role="img" aria-label="Income in each tax bracket. The same information appears in the table below.">{r.brackets.map((b, i) => <div key={i} className={b.state === 'here' ? 'sxt-plan-current-bracket' : ''}><strong>{b.label}</strong><span>{b.to ? `${money(b.from)} to ${money(b.to)}` : `Over ${money(b.from)}`}</span><meter min={0} max={b.to ? b.to - b.from : Math.max(1, b.filled)} value={b.filled} /><span>{b.words}</span></div>)}</div><details><summary>Show as a table</summary><table className="sxt-plan-table"><thead><tr><th>Rate</th><th>From</th><th>To</th><th>Your income in this bracket</th><th>Where you are</th></tr></thead><tbody>{r.brackets.map((b, i) => <tr key={i}><th>{b.label}</th><td>{money(b.from)}</td><td>{b.to ? money(b.to) : 'No upper limit'}</td><td>{money(b.filled)}</td><td>{b.words}</td></tr>)}</tbody></table></details><p>{r.gainsSentence}</p><h3>Thresholds near you</h3>{r.thresholds.length ? <table className="sxt-plan-table"><thead><tr><th>Threshold</th><th>Where it starts</th></tr></thead><tbody>{r.thresholds.map((t) => <tr key={t.id}><th>{t.name}</th><td>{t.words}<small>{t.rule}</small></td></tr>)}</tbody></table> : <p>No nearby thresholds to show for these amounts.</p>}</div>}</LoadingError></section>;
}

function NextMoney({ year, request }: { year: number; request: PlanRequest }) {
  const [kind, setKind] = useState<NextThousand['kind']>('wages');
  const query = useNextThousand(year, kind, request);
  const r = query.data;
  const maxTax = Math.max(1, ...(r?.points ?? []).map((p) => Math.abs(p.tax)));
  return <section className="sxt-panel sxt-plan-view"><h2>What the next $1,000 costs · {year}</h2><label className="sxt-plan-field">What changes<select value={kind} onChange={(e) => setKind(e.target.value)}><option value="wages">Wages</option><option value="ira">Individual retirement account money</option><option value="longTermGains">Long-term investment gains</option><option value="deductions">Deductions saved</option></select></label><LoadingError loading={query.isLoading} error={query.error} retry={query.refetch}>{r && <div className={query.isFetching ? 'sxt-plan-working' : ''}><p>{r.words}</p><div className="sxt-plan-next-chart" role="img" aria-label="Tax on the next $1,000 at each amount of extra income. The exact amounts appear in the table below.">{r.points.map((p, i) => <div key={i} title={`${money(p.extra)} extra: ${money(p.tax)} ${kind === 'deductions' ? 'saved' : 'tax'} on the next $1,000`}><i style={{ height: `${Math.max(1, Math.abs(p.tax) / maxTax * 100)}%`, background: p.tax < 0 ? '#15803d' : '#7c3aed' }} /><span>{i % 5 === 0 ? money(p.extra) : ''}</span></div>)}</div><p className="sxt-plan-small">Horizontal: extra money before this point. Vertical: tax on the next $1,000{kind === 'deductions' ? ' of deductions saved' : ''}. Each point comes from the same calculator as your return.</p><details open><summary>Show as a table</summary><div className="sxt-plan-table-wrap"><table className="sxt-plan-table"><thead><tr><th>Extra money before this point</th><th>{kind === 'deductions' ? 'Tax saved' : 'Tax'} on the next $1,000</th><th>Share</th></tr></thead><tbody>{r.points.map((p, i) => <tr key={i}><th>{money(p.extra)}</th><td>{money(p.tax)}</td><td>{percent(p.rate)}</td></tr>)}</tbody></table></div></details></div>}</LoadingError></section>;
}

function FollowUp({ year, selected, dirty, onDidIt }: { year: number; selected: number; dirty: boolean; onDidIt: (id: string) => void }) {
  const query = useFollowUp(year, selected || null);
  return <section className="sxt-panel sxt-plan-view"><h2>Plan follow-up · {year}</h2>{!selected ? <p>Save a plan first to compare its steps with the real papers.</p> : <><p>The saved plan against the real papers.</p>{dirty && <p className="sxt-plan-notice">Save your changes before adding a completed step to your return.</p>}<LoadingError loading={query.isLoading} error={query.error} retry={query.refetch}>{query.data && <><h3>{query.data.plan.name}</h3>{query.data.items.length ? <ul className="sxt-plan-timing-list">{query.data.items.map((item) => <li key={item.strategy}><b>{item.title}</b><p>{item.words}</p>{item.didIt && <Button small label="Did it? Add to my return" disabled={dirty} onClick={() => onDidIt(item.strategy)} />}</li>)}</ul> : <p>This plan has no steps to follow up.</p>}</>}</LoadingError></>}</section>;
}

function Optimizer({ year, onUsePlan }: { year: number; onUsePlan: Props['onUsePlan'] }) {
  const storageKey = `sxt.optimizer:${getHouseholdId()}:${year}`;
  const [jobId, setJobId] = useState(() => { try { return sessionStorage.getItem(storageKey) ?? ''; } catch { return ''; } });
  const [lastJob, setLastJob] = useState<OptimizeJob | null>(null);
  const [limits, setLimits] = useState<OptimizeRequest>({ goal: 'tax', cash: 8000, keepPerPaycheck: 1000, plannedGifts: 0, sellAtLoss: true, sellAtGain: false, leaveAlone: [] });
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');
  const [using, setUsing] = useState<number | null>(null);
  const planning = useSection(year, 'planning');
  const initialized = useRef(false);
  const progress = useOptimizeJob(year, jobId || null);
  const job = progress.data?.id === jobId ? progress.data : lastJob;
  const running = busy || job?.state === 'running';
  useEffect(() => {
    if (initialized.current || !planning.data) return;
    initialized.current = true;
    setLimits((v) => ({ ...v, keepPerPaycheck: planning.data.data?.takeHomeFloor ? planning.data.data.takeHomeFloor / 100 : 1000, plannedGifts: (planning.data.data?.plannedGifts ?? 0) / 100 }));
  }, [planning.data]);
  const changeNumber = (key: 'cash' | 'keepPerPaycheck' | 'plannedGifts', value: string) => setLimits((v) => ({ ...v, [key]: Number(value) || 0 }));
  const start = async () => {
    setBusy(true); setError('');
    try {
      const j = await startOptimize(year, limits);
      setLastJob(j); setJobId(j.id);
      try { sessionStorage.setItem(storageKey, j.id); } catch { /* Progress remains available until this window closes. */ }
    } catch (e) { setError(e instanceof Error ? e.message : String(e)); } finally { setBusy(false); }
  };
  const stop = async () => {
    if (!jobId) return;
    setBusy(true); setError('');
    try { const j = await stopOptimize(year, jobId); setLastJob(j); await progress.refetch(); }
    catch (e) { setError(e instanceof Error ? e.message : String(e)); } finally { setBusy(false); }
  };
  return <section className="sxt-panel sxt-plan-view sxt-plan-optimizer"><h2>Find the best plan · {year}</h2><p>SerieX tries the strategies that fit, at several amounts each, within your limits, and shows the plans that save the most. It uses the same calculator as your return. Nothing changes until you choose “Use this plan”.</p><form onSubmit={(e) => { e.preventDefault(); void start(); }}><fieldset disabled={!!running}><legend>What matters most?</legend>{[['tax', `Least tax for ${year}`], ['twoYears', `Least tax over ${year} and ${year + 1} together`], ['keepPaychecks', 'Least tax without changing paychecks']].map(([goal, label]) => <label key={goal} className="sxt-plan-check"><input type="radio" name="sxt-optimize-goal" value={goal} checked={limits.goal === goal} onChange={() => setLimits((v) => ({ ...v, goal }))} />{label}</label>)}<p className="sxt-plan-small">Next year's amounts may use estimates. Two years shows the assumptions.</p></fieldset><fieldset disabled={!!running}><legend>Your limits</legend><div className="sxt-plan-limit-fields">{([['cash', 'Cash you could set aside by the deadlines'], ['keepPerPaycheck', 'Keep at least per paycheck'], ['plannedGifts', 'Gifts you plan anyway, each year']] as const).map(([key, label]) => <label className="sxt-plan-field" key={key}>{label}<input type="number" required min={0} max={100000000} step={1} value={limits[key]} onChange={(e) => changeNumber(key, e.target.value)} /></label>)}</div><label className="sxt-plan-check"><input type="checkbox" checked={limits.sellAtLoss} onChange={(e) => setLimits((v) => ({ ...v, sellAtLoss: e.target.checked }))} />Selling at a loss is OK</label><label className="sxt-plan-check"><input type="checkbox" checked={limits.sellAtGain} onChange={(e) => setLimits((v) => ({ ...v, sellAtGain: e.target.checked }))} />Selling at a gain is OK</label><h4>Leave alone</h4><div className="sxt-plan-leave-alone">{[['retirement', 'Retirement'], ['health', 'Health account'], ['investments', 'Investments'], ['giving', 'Giving'], ['withholding', 'Withholding']].map(([id, label]) => <label className="sxt-plan-check" key={id}><input type="checkbox" checked={limits.leaveAlone.includes(id)} onChange={(e) => setLimits((v) => ({ ...v, leaveAlone: e.target.checked ? [...v.leaveAlone, id] : v.leaveAlone.filter((g) => g !== id) }))} />{label}</label>)}</div></fieldset><div className="sxt-plan-actions"><Button type="submit" variant="primary" label="Find plans" busy={busy} disabled={!!running} />{job?.state === 'running' && <Button label="Stop" disabled={busy} onClick={() => void stop()} />}</div></form>{(error || progress.error) && <div role="alert" className="sxt-error">{error || (progress.error as Error).message}{progress.error && <Button small label="Start a new search" onClick={() => { setJobId(''); setLastJob(null); try { sessionStorage.removeItem(storageKey); } catch { /* The next new search also replaces the old job. */ } }} />}</div>}{job && <div className="sxt-plan-search-results"><div role="status" aria-live="polite"><h3>{job.message}</h3>{job.state === 'running' && <><progress max={Math.max(1, job.total)} value={job.tried} /><p>Trying combinations… {job.tried.toLocaleString()} of {job.total.toLocaleString()}</p></>}</div>{job.answers.map((answer, index) => <article key={index} className="sxt-panel sxt-plan-answer"><div className="sxt-plan-view-heading"><h3>{answer.title}</h3><Button label="Use this plan" disabled={job.state === 'running' || using !== null} busy={using === index} onClick={() => { setUsing(index); void onUsePlan(answer.name, answer.plan).catch((e) => setError(e instanceof Error ? e.message : String(e))).finally(() => setUsing(null)); }} /></div><p><b>{answer.words}</b></p><ul>{answer.steps.map((step, i) => <li key={i}>{step.words}</li>)}</ul>{!!answer.merged.length && <p className="sxt-plan-small">This also gave the same answer for: {answer.merged.map((g) => ({ simple: 'Simple', most: `Most for ${year}`, twoYears: `Most over ${year} and ${year + 1}` }[g] ?? g)).join(', ')}.</p>}</article>)}{!!job.leftOut.length && <details open><summary>Left out, and why</summary><dl className="sxt-plan-left-out">{job.leftOut.map((left, i) => <div key={i}><dt>{left.title}</dt><dd>{left.why}</dd></div>)}</dl></details>}<p>{job.notice}</p></div>}</section>;
}

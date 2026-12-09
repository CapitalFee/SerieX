import { useEffect, useRef, useState } from 'react';
import { useQuery } from '@tanstack/react-query';
import { api } from '@/api/client';
import { newEntryId } from '@/util/entryId';
import { BASE_PRINT_CSS, escHtml, printHtml } from '@/util/print';
import { sourceName } from './TechniqueGuide';

type Values = Record<string, string>;
interface Field {
  key: string;
  label: string;
  kind: string;
  choices?: string[];
  required?: boolean;
}
interface Tool {
  id: string;
  title: string;
  intro: string;
  fields: Field[];
  columns?: Field[];
  strategies?: string[];
  sources: string[];
}
export interface Transfer {
  type: string;
  params: Record<string, unknown>;
}
interface Report {
  metrics?: { label: string; value: string }[];
  title: string;
  lines: string[];
  steps: string[];
  sources: string[];
  transfer?: Transfer;
}
interface Sheet {
  id: string;
  rev: number;
  name: string;
  origin: string;
  tool: string;
  input: { values: Values; rows: Values[] };
  report?: Report;
}
export interface ToolContext {
  title?: string;
  direct?: string;
  related?: string[];
  strategy?: string;
  card?: string;
  seed?: Values;
  inputs?: Record<string, unknown>;
}
interface Props {
  household: string;
  year: number;
  context: ToolContext;
  close: () => void;
  transfer?: (t: Transfer) => void;
  eligible?: (id: string) => boolean;
}

function fieldInput(f: Field, value: string, onChange: (v: string) => void) {
  if (f.kind === 'choice')
    return (
      <select aria-label={f.label} value={value} onChange={(e) => onChange(e.target.value)}>
        <option value="">Choose…</option>
        {f.choices?.map((c) => (
          <option key={c}>{c}</option>
        ))}
      </select>
    );
  const numeric = ['percent', 'money', 'integer', 'number'].includes(f.kind);
  return (
    <input
      type={numeric ? 'number' : f.kind === 'date' ? 'date' : 'text'}
      value={value}
      maxLength={2000}
      min={numeric ? 0 : undefined}
      max={f.kind === 'percent' ? 100 : undefined}
      step={f.kind === 'integer' ? 1 : 'any'}
      onChange={(e) => onChange(e.target.value)}
    />
  );
}
function visibleField(tool: string, key: string, values: Values) {
  if (tool === 'corporation-comparison' && values.earner !== 'Future business earned by the corporation') {
    return key === 'business' || key === 'earner';
  }
  if (tool !== 'cost-segregation') return true;
  if (values.use === 'Personal residence only') return key === 'property' || key === 'use';
  if (
    values.history === 'Already depreciated in an earlier year' &&
    ['acquired', 'bonus', 'convention', 'rate', 'usable'].includes(key)
  )
    return false;
  if (key === 'fmv') return values.history === 'Converted from personal use';
  if (key === 'acquired') return values.bonus === 'Verified 100% bonus on designated rows';
  if (key === 'rate') return values.usable === 'Verified currently usable';
  return true;
}
function fresh(t: Tool, ctx: ToolContext): Sheet {
  const values: Values = {};
  if (t.id === 'action') Object.assign(values, { strategy: ctx.title ?? '', ...ctx.seed });
  if (t.id === 'software' && ctx.strategy === 's20') {
    const p = ctx.inputs ?? {};
    for (const [from, to] of [
      ['basis', 'cost'],
      ['share', 'share'],
      ['placed', 'placed'],
    ])
      if (p[from] != null) values[to] = String(p[from]);
  }
  return {
    id: newEntryId(),
    rev: 0,
    tool: t.id,
    name: t.title,
    origin: ctx.title ?? '',
    input: { values, rows: [] },
  };
}

export function StrategyTools({ household, year, context, close, transfer, eligible }: Props) {
  const client = api.for(household),
    path = '/y/' + year + '/worksheets';
  const catalog = useQuery({
    queryKey: ['strategy-tool-catalog'],
    queryFn: () => api.global.get<Tool[]>('/strategy-tools'),
    staleTime: Infinity,
  });
  const saved = useQuery({
    queryKey: ['strategy-worksheets', household, year],
    queryFn: () => client.get<Sheet[]>(path),
    staleTime: 0,
  });
  const [sheet, setSheet] = useState<Sheet | null>(null),
    [dirty, setDirty] = useState(false),
    [busy, setBusy] = useState(false),
    [error, setError] = useState(''),
    [filter, setFilter] = useState(''),
    [status, setStatus] = useState('');
  const [discard, setDiscard] = useState<null | (() => void)>(null);
  const dialog = useRef<HTMLDialogElement>(null),
    output = useRef<HTMLElement>(null),
    once = useRef(false);
  useEffect(() => {
    const d = dialog.current;
    d?.showModal();
    return () => d?.close();
  }, []);
  useEffect(() => {
    if (catalog.data && context.direct && !once.current) {
      once.current = true;
      const t = catalog.data.find((t) => t.id === context.direct);
      if (t) setSheet(fresh(t, context));
    }
  }, [context, catalog.data]);
  const tool = catalog.data?.find((t) => t.id === sheet?.tool);
  function go(action: () => void) {
    if (busy) return;
    if (dirty) {
      setDiscard(() => action);
    } else action();
  }
  function select(s: Sheet | null) {
    setSheet(s);
    setDirty(false);
    setError('');
    setStatus('');
  }
  function modify(s: Sheet) {
    setSheet({ ...s, report: undefined });
    setDirty(true);
    setError('');
    setStatus('');
  }
  async function reopen(id: string) {
    setBusy(true);
    try {
      select(await client.get<Sheet>(path + '/' + id));
    } catch (e) {
      setError((e as Error).message);
    } finally {
      setBusy(false);
    }
  }
  async function save(generate: boolean, copy = false) {
    if (!sheet) return;
    setBusy(true);
    setError('');
    setStatus('');
    const w = copy ? { ...sheet, id: newEntryId(), name: sheet.name.slice(0, 114) + ' copy', rev: 0 } : sheet;
    try {
      const s = await client.put<Sheet>(path + '/' + w.id, {
        name: w.name,
        origin: w.origin,
        tool: w.tool,
        rev: w.rev,
        input: w.input,
        generate,
      });
      select(s);
      setStatus(generate ? 'Document generated and saved.' : 'Worksheet saved.');
      void saved.refetch();
      if (generate) requestAnimationFrame(() => output.current?.scrollIntoView({ block: 'start' }));
    } catch (e) {
      setError((e as Error).message);
    } finally {
      setBusy(false);
    }
  }
  function exportDocument(print: boolean) {
    if (!sheet?.report || !output.current) return;
    const documentCopy = output.current.cloneNode(true) as HTMLElement;
    documentCopy.querySelectorAll('details').forEach((record) => {
      record.open = true;
    });
    const html = documentCopy.innerHTML;
    if (print) {
      void printHtml(sheet.name, html, '.sx-tool-record{break-inside:avoid}');
      return;
    }
    const blob = new Blob(
      [
        '<!doctype html><html lang="en"><meta charset="utf-8"><title>' +
          escHtml(sheet.name) +
          '</title><style>' +
          BASE_PRINT_CSS +
          'body{max-width:900px;margin:2em auto;line-height:1.5}dt{font-weight:bold}dd{margin:0 0 .5em}</style><body>' +
          html +
          '</body></html>',
      ],
      { type: 'text/html;charset=utf-8' },
    );
    const href = URL.createObjectURL(blob);
    const a = document.createElement('a');
    a.href = href;
    a.download = (sheet.name.replace(/[^\w -]/g, '').slice(0, 80) || 'Worksheet') + '.html';
    a.click();
    setTimeout(() => URL.revokeObjectURL(href), 30000);
  }
  const related = (t: Tool) =>
    context.related?.includes(t.id) ||
    (!!context.strategy && t.strategies?.includes(context.strategy)) ||
    (!!context.title && t.id === 'action');
  const available = (catalog.data ?? []).filter((t) =>
    (t.title + ' ' + t.intro).toLowerCase().includes(filter.trim().toLowerCase()),
  );
  function toolsList(list: Tool[]) {
    return (
      <div className="sxt-tool-list">
        {list.map((t) => (
          <button key={t.id} onClick={() => select(fresh(t, context))}>
            {t.title}
            <small>{t.intro}</small>
          </button>
        ))}
      </div>
    );
  }
  return (
    <dialog
      ref={dialog}
      aria-labelledby="tool-heading"
      className="sxt-tool-dialog"
      onCancel={(e) => {
        e.preventDefault();
        go(close);
      }}
    >
      <header>
        <div>
          <small>Tax planning · {year}</small>
          <h2 id="tool-heading">{tool?.title ?? 'Strategy tools'}</h2>
        </div>
        <button type="button" disabled={busy} onClick={() => go(close)}>
          Close
        </button>
      </header>
      {discard && (
        <div role="alert">
          <p>Discard unsaved worksheet edits?</p>
          <button
            onClick={() => {
              const action = discard;
              setDiscard(null);
              setDirty(false);
              action();
            }}
          >
            Discard edits
          </button>{' '}
          <button autoFocus onClick={() => setDiscard(null)}>
            Keep editing
          </button>
        </div>
      )}
      {error && (
        <p role="alert" className="sxt-error">
          {error}
        </p>
      )}
      {status && <p role="status">{status}</p>}
      {catalog.isError && (
        <p role="alert">
          Tools could not be loaded. <button onClick={() => void catalog.refetch()}>Retry</button>
        </p>
      )}
      {!sheet && (
        <>
          <label className="sxt-plan-field">
            Find a tool
            <input type="search" value={filter} onChange={(e) => setFilter(e.target.value)} />
          </label>
          {saved.isError && (
            <p role="alert">
              Saved worksheets could not be loaded. <button onClick={() => void saved.refetch()}>Retry</button>
            </p>
          )}
          {!!saved.data?.length && (
            <details open>
              <summary>Saved worksheets for {year}</summary>
              <div className="sxt-tool-saved">
                {saved.data
                  .filter((w) => (w.name + ' ' + w.origin).toLowerCase().includes(filter.toLowerCase()))
                  .map((w) => (
                    <button key={w.id} disabled={busy} onClick={() => void reopen(w.id)}>
                      {w.name}
                      {w.origin && <small>{w.origin}</small>}
                    </button>
                  ))}
              </div>
            </details>
          )}
          {context.title && (
            <>
              <h3>Tools for {context.title}</h3>
              {toolsList(available.filter(related))}
            </>
          )}
          <h3>{context.title ? 'Other tools' : 'Available tools'}</h3>
          {catalog.isLoading ? 'Loading tools…' : toolsList(available.filter((t) => !related(t)))}
          {!available.length && !catalog.isLoading && <p>No matching tool.</p>}
        </>
      )}
      {sheet && tool && (
        <>
          <button disabled={busy} onClick={() => go(() => select(null))}>
            ← All tools and saved worksheets
          </button>
          <p>{tool.intro}</p>
          {sheet.origin && <p>Strategy · {sheet.origin}</p>}
          <fieldset disabled={busy} className="sxt-tool-form">
            <legend>Worksheet details</legend>
            <label>
              Worksheet name
              <input
                maxLength={120}
                value={sheet.name}
                onChange={(e) => modify({ ...sheet, name: e.target.value })}
              />
            </label>
            {tool.fields
              .filter((f) => visibleField(tool.id, f.key, sheet.input.values))
              .map((f) => (
                <label key={f.key}>
                  {f.label}
                  {f.required ? '' : ' (optional)'}
                  {fieldInput(f, sheet.input.values[f.key] ?? '', (v) =>
                    modify({ ...sheet, input: { ...sheet.input, values: { ...sheet.input.values, [f.key]: v } } }),
                  )}
                </label>
              ))}
          </fieldset>
          {tool.columns?.length && sheet.input.values.use !== 'Personal residence only' && (
            <fieldset disabled={busy} className="sxt-tool-register">
              <legend>Supporting entries</legend>
              {sheet.input.rows.map((row, i) => (
                <fieldset key={i} className="sxt-tool-form">
                  <legend>Entry {i + 1}</legend>
                  {tool.columns!.map((f) => (
                    <label key={f.key}>
                      {f.label}
                      {fieldInput(f, row[f.key] ?? '', (v) =>
                        modify({
                          ...sheet,
                          input: {
                            ...sheet.input,
                            rows: sheet.input.rows.map((r, j) => (i === j ? { ...r, [f.key]: v } : r)),
                          },
                        }),
                      )}
                    </label>
                  ))}
                  <button
                    onClick={() =>
                      modify({
                        ...sheet,
                        input: { ...sheet.input, rows: sheet.input.rows.filter((_, j) => j !== i) },
                      })
                    }
                  >
                    Remove entry {i + 1}
                  </button>
                </fieldset>
              ))}
              <button
                onClick={() => modify({ ...sheet, input: { ...sheet.input, rows: [...sheet.input.rows, {}] } })}
              >
                Add entry
              </button>
            </fieldset>
          )}
          <div className="sxt-tool-actions">
            <button disabled={busy} onClick={() => void save(true)}>
              Generate and save document
            </button>
            <button disabled={busy} onClick={() => void save(false)}>
              Save draft
            </button>
            {error && sheet.rev > 0 && (
              <button disabled={busy} onClick={() => void save(false, true)}>
                Save separate copy
              </button>
            )}
          </div>
          {sheet.report ? (
            <>
              <article ref={output} className="sxt-tool-output">
                <h2>{sheet.report.title}</h2>
                <p>
                  {sheet.name} · {year}
                  {sheet.origin ? ' · ' + sheet.origin : ''}
                </p>
                {sheet.report.metrics?.length && (
                  <dl className="sxt-tool-metrics">
                    {sheet.report.metrics.map((metric) => (
                      <div key={metric.label}>
                        <dt>{metric.label}</dt>
                        <dd>{metric.value}</dd>
                      </div>
                    ))}
                  </dl>
                )}
                {sheet.report.lines.map((line, i) => (
                  <p key={i}>{line}</p>
                ))}
                <h3>Implementation steps</h3>
                <ol>
                  {sheet.report.steps.map((s) => (
                    <li key={s}>{s}</li>
                  ))}
                </ol>
                <details open>
                  <summary>Worksheet facts and supporting records</summary>
                  <dl>
                    {tool.fields
                      .filter((f) => visibleField(tool.id, f.key, sheet.input.values) && sheet.input.values[f.key])
                      .map((f) => (
                        <div key={f.key}>
                          <dt>{f.label}</dt>
                          <dd>{sheet.input.values[f.key]}</dd>
                        </div>
                      ))}
                  </dl>
                  {sheet.input.values.use !== 'Personal residence only' &&
                    sheet.input.rows.map((row, i) => (
                      <section className="sx-tool-record" key={i}>
                        <h4>Entry {i + 1}</h4>
                        <dl>
                          {tool.columns
                            ?.filter((f) => row[f.key])
                            .map((f) => (
                              <div key={f.key}>
                                <dt>{f.label}</dt>
                                <dd>{row[f.key]}</dd>
                              </div>
                            ))}
                        </dl>
                      </section>
                    ))}
                </details>
                <Sources urls={sheet.report.sources} />
              </article>
              <div className="sxt-tool-actions">
                <button onClick={() => exportDocument(true)}>Print or save PDF</button>
                <button onClick={() => exportDocument(false)}>Download document</button>
                {sheet.report.transfer &&
                  (!transfer ? <small>Open this saved worksheet in Plan to use its amounts in a scenario.</small> : eligible?.(sheet.report.transfer.type) ? (
                    <button onClick={() => transfer(sheet.report!.transfer!)}>
                      Use these amounts in current plan
                    </button>
                  ) : (
                    <small>Add a Schedule C business in Details to use these amounts in a scenario.</small>
                  ))}
              </div>
            </>
          ) : (
            <Sources urls={tool.sources} />
          )}
        </>
      )}
    </dialog>
  );
}
function Sources({ urls }: { urls: string[] }) {
  return (
    <section>
      <h3>Rules and guidance</h3>
      <ul>
        {urls
          .filter((s) => URL.canParse(s) && new URL(s).protocol === 'https:')
          .map((s) => (
            <li key={s}>
              <a href={s} target="_blank" rel="noreferrer">
                {sourceName(s)}
              </a>
            </li>
          ))}
      </ul>
    </section>
  );
}

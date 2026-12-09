import { useEffect, useMemo, useState, type ReactNode } from 'react';
import { ExternalLink } from 'lucide-react';
import { useTaxTables } from '@/api/engineHooks';
import { useAppInfo } from '@/api/hooks';
import type { TableEntry } from '@/api/engine';
import { Badge, EmptyState, SegmentedControl, Spinner } from '@/components';
import { useSession } from '@/state/session';
import { KNOWN_TAX_YEARS, MAIN_TAX_YEAR } from '@/state/taxYears';
import '@/modules/return/return.css';

export interface TaxTablesWindowProps { year?: number; search?: string }
const labels: Record<string, string> = { single: 'Single', joint: 'Married filing jointly', mfj: 'Married filing jointly', mfs: 'Married filing separately', separate: 'Married filing separately', hoh: 'Head of household', head: 'Head of household', widow: 'Qualifying surviving spouse', surviving: 'Qualifying surviving spouse', from: 'From', to: 'Through', rate: 'Rate', base: 'Base amount' };
const words = (key: string) => labels[key] ?? key.replace(/([a-z])([A-Z])/g, '$1 $2').replace(/[_.]/g, ' ').replace(/^./, (s) => s.toUpperCase());

/** Reference data is delivered with its original source and publication status. */
export default function TaxTablesWindow({ year: wanted, search: wantedSearch }: TaxTablesWindowProps) {
  const info = useAppInfo();
  const current = useSession((s) => s.year);
  const years = info.data?.taxYears?.length ? info.data.taxYears : KNOWN_TAX_YEARS;
  const [year, setYear] = useState(wanted ?? current ?? MAIN_TAX_YEAR);
  const [search, setSearch] = useState(wantedSearch ?? '');
  const [section, setSection] = useState<'return' | 'paychecks' | 'sources'>('return');
  const [status, setStatus] = useState('all');
  const tables = useTaxTables(year);
  useEffect(() => { if (wanted) setYear(wanted); }, [wanted]);
  useEffect(() => { if (wantedSearch !== undefined) setSearch(wantedSearch); }, [wantedSearch]);
  const data = tables.data;
  const entries = useMemo(() => (section === 'paychecks' ? data?.paychecks ?? [] : data?.entries ?? []).filter((entry) => {
    const match = `${entry.path} ${entry.label} ${entry.title} ${entry.note ?? ''} ${entry.source}`.toLowerCase().includes(search.toLowerCase());
    return match && (status === 'all' || entry.status === status);
  }), [section, data, search, status]);

  return <div className="sxt-page" data-tax-tables=""><div className="sxt-page-inner">
    <div className="sxt-row sxt-gap-bottom"><h1 className="sxt-home-title sxt-flex1">Tax tables and sources</h1><SegmentedControl value={String(year)} onChange={(v) => setYear(Number(v))} aria-label="Tax year" options={years.map((y) => ({ value: String(y), label: String(y) }))} /></div>
    {tables.isLoading && !data ? <Spinner label="Reading the tax amounts and their sources…" /> : tables.error ? <EmptyState title="The tax tables could not be read" message={(tables.error as Error).message} action={{ label: 'Try again', onClick: () => void tables.refetch() }} /> : data && <>
      <p className="sxt-intro">{data.header}</p><p>{data.summary}</p>
      <div className="sxt-return-tabs" role="tablist" aria-label="Tax reference"><button type="button" role="tab" aria-selected={section === 'return'} onClick={() => setSection('return')}>Return amounts ({data.entries.length})</button><button type="button" role="tab" aria-selected={section === 'paychecks'} onClick={() => setSection('paychecks')}>Paycheck amounts ({data.paychecks.length})</button><button type="button" role="tab" aria-selected={section === 'sources'} onClick={() => setSection('sources')}>Sources ({data.sources.length})</button></div>
      {section === 'sources' ? <ul className="sxt-sources">{data.sources.map((source) => <li key={source.id}>{source.url ? <a href={source.url} target="_blank" rel="noopener noreferrer">{source.title} <ExternalLink size={12} aria-hidden="true" /></a> : source.title}</li>)}</ul> : <>
        <div className="sxt-return-toolbar"><label>Find an amount <input type="search" value={search} onChange={(e) => setSearch(e.target.value)} placeholder="Standard deduction, retirement, child care…" style={{ minWidth: 270 }} /></label><label>Status <select value={status} onChange={(e) => setStatus(e.target.value)}><option value="all">All publication statuses</option><option value="final">Final</option><option value="draft">Draft</option><option value="derived">Worked out from published rules</option><option value="estimate">Estimates</option></select></label><span className="sxt-return-caption">{entries.length} amounts shown</span></div>
        <div style={{ overflowX: 'auto' }}><table className="sxt-tables-grid"><thead><tr><th scope="col">Amount</th><th scope="col">Value</th><th scope="col">Status</th><th scope="col">Source and checked date</th></tr></thead><tbody>{entries.map((entry, i) => <tr key={`${entry.path}-${i}`} id={`tax-amount-${entry.path}`}><th scope="row" style={{ position: 'static', background: 'transparent', fontWeight: 500 }}>{entry.label}<small className="sxt-return-caption" style={{ display: 'block' }}>{entry.path}</small></th><td className="sxt-tables-value"><Value value={entry.value} /></td><td><Badge tone={entry.status === 'estimate' ? 'warning' : entry.status === 'final' ? 'success' : 'info'}>{entry.status === 'estimate' ? 'est.' : entry.status === 'derived' ? 'From rules' : words(entry.status)}</Badge></td><td><EntrySource entry={entry} /><small>Checked {data.checked}</small>{entry.note && <small>{entry.note}</small>}</td></tr>)}</tbody></table></div>
        {!entries.length && <p>No amounts match this search.</p>}
      </>}
    </>}
  </div></div>;
}

function Value({ value }: { value: unknown }): ReactNode {
  if (value === null || value === undefined) return '—';
  if (typeof value === 'number') return value.toLocaleString('en-US', { maximumFractionDigits: 8 });
  if (typeof value === 'boolean') return value ? 'Yes' : 'No';
  if (Array.isArray(value)) return <div>{value.map((item, i) => <div key={i} style={{ marginBottom: 6 }}><Value value={item} /></div>)}</div>;
  if (typeof value === 'object') return <div>{Object.entries(value).map(([key, item]) => <div key={key}><span>{words(key)}: </span><Value value={item} /></div>)}</div>;
  return String(value);
}

function EntrySource({ entry }: { entry: TableEntry }) {
  const url = entry.source.match(/^https?:\/\/[^\s,]+/)?.[0];
  return <><div>{url ? <a href={url} target="_blank" rel="noopener noreferrer">{entry.title || 'Open the source'} <ExternalLink size={11} aria-hidden="true" /></a> : entry.title}</div><small>{url ? entry.source.slice(url.length).replace(/^,\s*/, '') : entry.source}</small></>;
}

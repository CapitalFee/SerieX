import { useState } from 'react';
import { useQuery } from '@tanstack/react-query';
import { api } from '@/api/client';
import type { StrategyCatalog } from '@/api/engine';
import type { ToolContext } from './StrategyTools';
import { Button, Spinner } from '@/components';

interface Topic {
  title: string;
  category: string;
  strategies?: string[];
  rule: string;
  practice: string;
  records: string;
  sources: string[];
  tools?: string[];
}
export function sourceName(url: string) {
  const name = new URL(url).pathname.split('/').pop() ?? '';
  if (url.includes('uscode.house.gov')) return '26 USC §168 · depreciation';
  if (name.includes('31.3306')) return '26 CFR §31.3306(c)(5)-1 · family employment';
  if (name === 'parents') return 'Department of Labor · youth employment';
  if (name === 'whileworking.html') return 'Social Security · working while collecting retirement benefits';
  if (name === 'f8832.pdf') return 'Form 8832 and election instructions';
  if (url.includes('ecfr.gov')) return '26 CFR §1.62-2 · accountable plans';
  if (name === 'p5653.pdf') return 'IRS Cost Segregation Audit Technique Guide';
  if (/^p\d+$/.test(name)) return 'IRS Publication ' + name.slice(1);
  if (/^i\d/.test(name)) return 'IRS instructions ' + name.slice(1).toUpperCase();
  if (/^tc\d+$/.test(name)) return 'IRS Tax Topic ' + name.slice(2);
  if (name === 'booster_club_field_directive_6-27.pdf') return 'IRS booster club guidance';
  if (name === 'p5652.pdf') return 'IRS oil and gas audit guide';
  return name.replace(/[-_]/g, ' ');
}

export function TechniqueGuide({
  catalog,
  onSelect,
  onTools,
}: {
  catalog?: StrategyCatalog;
  onSelect: (id: string) => void;
  onTools: (context: ToolContext) => void;
}) {
  const [query, setQuery] = useState('');
  const [category, setCategory] = useState('');
  const guide = useQuery({
    queryKey: ['tax-technique-guide'],
    queryFn: () => api.global.get<Topic[]>('/technique-guide'),
    staleTime: Infinity,
  });
  const all = guide.data ?? [];
  const matches = all.filter(
    (t) =>
      (!category || t.category === category) &&
      [t.title, t.category, t.rule, t.practice, t.records]
        .join(' ')
        .toLowerCase()
        .includes(query.trim().toLowerCase()),
  );
  const catalogEntries = [...(catalog?.groups.flatMap((g) => g.entries) ?? []), ...(catalog?.doesntFit ?? [])];
  return (
    <section className="sxt-panel sxt-guide">
      <h2>Tax technique guide</h2>
      <div className="sxt-plan-actions">
        <label className="sxt-plan-field">
          Find a technique
          <input
            type="search"
            value={query}
            onChange={(e) => setQuery(e.target.value)}
            placeholder="Stock losses, foundation, software…"
          />
        </label>
        <label className="sxt-plan-field">
          Topic
          <select value={category} onChange={(e) => setCategory(e.target.value)}>
            <option value="">All topics</option>
            {Array.from(new Set(all.map((t) => t.category))).map((c) => (
              <option key={c}>{c}</option>
            ))}
          </select>
        </label>
      </div>
      {guide.isLoading ? (
        <Spinner label="Loading techniques…" />
      ) : guide.isError ? (
        <div role="alert">
          The guide could not be loaded. <Button small label="Try again" onClick={() => void guide.refetch()} />
        </div>
      ) : (
        !matches.length && <p>No matching techniques. Try a different word or topic.</p>
      )}
      {matches.map((t) => (
        <details key={t.title}>
          <summary>{t.title}</summary>
          <dl>
            <dt>Federal rule</dt>
            <dd>{t.rule}</dd>
            <dt>How people use it</dt>
            <dd>{t.practice}</dd>
            <dt>What to document</dt>
            <dd>{t.records}</dd>
          </dl>
          {t.strategies?.map((id) => {
            const entry = catalogEntries.find((x) => x.type === id);
            return (
              entry && (
                <Button key={id} small label={'View strategy · ' + entry.title} onClick={() => onSelect(id)} />
              )
            );
          })}
          {t.tools?.length && (
            <Button
              small
              label="Open strategy tools"
              onClick={() =>
                onTools({
                  title: t.title,
                  related: t.tools,
                  direct: t.tools?.length === 1 ? t.tools[0] : undefined,
                  seed: { action: t.practice, records: t.records + ' ' + t.sources.join(' ') },
                })
              }
            />
          )}
          {!t.tools?.length && !t.strategies?.length && (
            <p>Reference topic. Review the transaction and its filing requirements separately.</p>
          )}
          <p className="sxt-guide-sources">
            {t.sources.map((src) => (
              <a key={src} target="_blank" rel="noreferrer" href={src}>
                {sourceName(src)}
              </a>
            ))}
          </p>
        </details>
      ))}
    </section>
  );
}

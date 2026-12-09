import { useState } from 'react';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import { api } from '@/api/client';
import { Button } from '@/components';
import { StrategyTools, type ToolContext } from './StrategyTools';
import { sourceName } from './TechniqueGuide';
import './plan.css';

interface Question {
  id: string;
  label: string;
  choices: string[];
  answer?: string;
  activity?: boolean;
}
interface Match {
  id: string;
  reason: string;
  next: string;
  topic: {
    title: string;
    rule: string;
    practice: string;
    records: string;
    sources: string[];
    tools: string[];
    strategies?: string[];
  };
}
interface Result {
  year: number;
  historical: boolean;
  matches: Match[];
  questions: Question[];
}
interface Props {
  household: string;
  year: number;
  onTools?: (context: ToolContext) => void;
  onStrategy?: (id: string) => void;
}
const firstTool: Record<string, string> = {
  'family-child': 'family-pay',
  'family-adult': 'family-pay',
  corporation: 'corporation-comparison',
  transition: 'corporation-transition',
  accountable: 'accountable-policy',
  office: 'home-office',
  mileage: 'mileage',
  foundation: 'foundation',
  exchange: 'exchange',
  rental: 'cost-segregation',
};

export function Recommendations({ household, year, onTools, onStrategy }: Props) {
  const cache = useQueryClient();
  const key = ['recommendations', household, year];
  const client = api.for(household);
  const path = '/y/' + year + '/recommendations';
  const list = useQuery({
    queryKey: key,
    queryFn: ({ signal }) => client.get<Result>(path, { signal }),
    staleTime: 0,
  });
  const [all, setAll] = useState(false);
  const [refining, setRefining] = useState(false);
  const [skip, setSkip] = useState<string[]>([]);
  const [editing, setEditing] = useState('');
  const [saving, setSaving] = useState<{ id: string; value: string } | null>(null);
  const busy = saving !== null;
  const [message, setMessage] = useState('');
  const [error, setError] = useState('');
  const [tool, setTool] = useState<ToolContext | null>(null);
  const data = list.data;
  const questions = data?.questions.filter((q) => !q.activity) ?? [];
  const answered = questions.filter((q) => !!q.answer);
  const pending = questions.filter((q) => !q.answer && !skip.includes(q.id));
  const active = questions.find((q) => q.id === editing) ?? pending[0];

  async function answer(q: Question, value: string) {
    setSaving({ id: q.id, value });
    setMessage('');
    setError('');
    try {
      await cache.cancelQueries({ queryKey: key });
      const result = await client.put<Result>(path + '/answers/' + q.id, {
        previous: q.answer ?? '',
        answer: value,
      });
      cache.setQueryData(key, result);
      setEditing('');
      setMessage(value ? 'Answer saved. Recommendations updated.' : 'Answer removed. Recommendations updated.');
    } catch (e) {
      setError((e as Error).message);
      void list.refetch();
    } finally {
      setSaving(null);
    }
  }
  function openTools(m: Match) {
    const ctx = {
      title: m.topic.title,
      related: m.topic.tools,
      direct: firstTool[m.id] ?? (m.topic.tools.length === 1 ? m.topic.tools[0] : undefined),
      seed: { action: m.next, records: m.topic.records },
    };
    (onTools ?? setTool)(ctx);
  }
  return (
    <section className="sxt-panel sxt-advice" aria-label={'Recommendations for ' + year}>
      <header>
        <h2>Recommendations for {year}</h2>
        {!!data?.questions.length && (
          <Button
            small
            label={refining ? 'Close questions' : 'Fine-tune recommendations'}
            aria-expanded={refining}
            onClick={() => setRefining(!refining)}
          />
        )}
      </header>
      {list.isLoading && <p role="status">Checking household facts…</p>}
      {list.isError && (
        <p role="alert">
          Recommendations could not be refreshed. <button onClick={() => void list.refetch()}>Try again</button>
        </p>
      )}
      {error && <p role="alert">{error}</p>}
      {message && <p role="status">{message}</p>}
      {data?.historical && (
        <p>
          This is a past or filed year. Review transactions that actually occurred. Open a planning year to explore
          new activity.
        </p>
      )}
      {data && refining && (
        <section className="sxt-advice-interview" aria-label="Optional planning questions">
          {active ? (
            <fieldset disabled={busy}>
              <legend>{active.label}</legend>
              <div className="sxt-advice-choices">
                {active.choices.map((c) => (
                  <button key={c} aria-pressed={active.answer === c} onClick={() => void answer(active, c)}>
                    {c}
                  </button>
                ))}
              </div>
              <button
                onClick={() => {
                  setSkip([...skip, active.id]);
                  setEditing('');
                }}
              >
                Skip for now
              </button>
              {active.answer && <button onClick={() => void answer(active, '')}>Clear answer</button>}
            </fieldset>
          ) : (
            <p>No more follow-up questions for the facts currently on file.</p>
          )}
          {!!skip.length && <button onClick={() => setSkip([])}>Revisit skipped questions</button>}
          {!!answered.length && (
            <details>
              <summary>Review saved answers ({answered.length})</summary>
              {answered.map((q) => (
                <p key={q.id}>
                  {q.label} <b>{q.answer}</b>{' '}
                  <button disabled={busy} onClick={() => setEditing(q.id)}>
                    Change answer
                  </button>
                </p>
              ))}
            </details>
          )}
          {data.questions.some((q) => q.activity) && (
            <details open={!data.matches.length && !active}>
              <summary>Activities missing from this year’s records</summary>
              {data.questions
                .filter((q) => q.activity)
                .map((q) => (
                  <label key={q.id}>
                    <input
                      type="checkbox"
                      disabled={busy}
                      checked={saving?.id === q.id ? !!saving.value : !!q.answer}
                      onChange={(e) => void answer(q, e.target.checked ? 'Yes' : '')}
                    />{' '}
                    {q.label}
                  </label>
                ))}
            </details>
          )}
        </section>
      )}
      {data?.historical && !data.matches.length && (
        <p>No past transactions need review under these recommendation rules.</p>
      )}
      {data && !data.historical && !data.matches.length && (
        <p>Add income documents and household details, or choose an activity under Fine-tune recommendations.</p>
      )}
      {(all ? data?.matches : data?.matches.slice(0, 3))?.map((m) => (
        <article key={m.id}>
          <h3>{m.topic.title}</h3>
          <p>{m.reason}</p>
          <p>{m.next}</p>
          <div className="sxt-advice-choices">
            <Button small label="Open related tools" onClick={() => openTools(m)} />
            {onStrategy && m.topic.strategies?.length === 1 && (
              <Button small label="View strategy in Plan" onClick={() => onStrategy(m.topic.strategies![0])} />
            )}
          </div>
          <details>
            <summary>Rule, examples and sources</summary>
            <p>{m.topic.rule}</p>
            <p>{m.topic.practice}</p>
            <p>{m.topic.records}</p>
            <ul>
              {m.topic.sources.map((s) => (
                <li key={s}>
                  <a href={s} target="_blank" rel="noreferrer">
                    {sourceName(s)}
                  </a>
                </li>
              ))}
            </ul>
          </details>
        </article>
      ))}
      {data && data.matches.length > 3 && (
        <Button
          small
          label={all ? 'Show fewer recommendations' : `Show all ${data.matches.length} recommendations`}
          onClick={() => setAll(!all)}
        />
      )}
      {tool && <StrategyTools household={household} year={year} context={tool} close={() => setTool(null)} />}
    </section>
  );
}

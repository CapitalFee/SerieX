// Words and meanings (Reference > Words and meanings): every word of the glossary in plain English,
// with a search box. The same explanations show in the "?" tips next to labels.
import { useEffect, useMemo, useState } from 'react';
import { BookText } from 'lucide-react';
import { EmptyState, SearchBox } from '@/components';
import { GLOSSARY } from '@/util/glossary';

export default function WordsWindow({query = '', search = ''}: {query?:string; search?:string}) {
  const [q, setQ] = useState(query || search);
  useEffect(() => setQ(query || search), [query, search]);
  const rows = useMemo(() => {
    const term = q.trim().toLowerCase();
    const sorted = [...GLOSSARY].sort((a, b) => a.term.localeCompare(b.term));
    return term ? sorted.filter((e) => e.term.toLowerCase().includes(term) || e.text.toLowerCase().includes(term)) : sorted;
  }, [q]);
  return (
    <div className="sxt-page" data-words="">
      <div className="sxt-page-inner">
        <div className="sxt-row sxt-gap-bottom">
          <h1 className="sxt-home-title sxt-flex1">Words and meanings</h1>
          <SearchBox value={q} onChange={setQ} placeholder="Find a word" width={220} />
        </div>
        <p className="sxt-intro">The words SerieX Tax uses, in plain English. More words are added as the screens that use them are built.</p>
        {rows.length === 0 ? (
          <EmptyState compact icon={BookText} title="No word matches" message="Try another word." />
        ) : (
          <dl className="sxt-words">
            {rows.map((e) => (
              <div key={e.term} className="sxt-word">
                <dt>{e.term}</dt>
                <dd>{e.text}</dd>
              </div>
            ))}
          </dl>
        )}
      </div>
    </div>
  );
}

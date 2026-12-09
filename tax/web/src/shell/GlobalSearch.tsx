// Global search box in the top bar (same design as SerieX Books and Payroll). Ctrl+K or "/" focuses it.
// While typing, a grouped drop-down shows the tax years and their steps, households and commands.
// Arrow keys + Enter pick a result; Enter with no choice opens the first one.
import { Fragment, useEffect, useMemo, useRef, useState, type ReactNode } from 'react';
import { Search, X, House, CalendarDays, ArrowRight, type LucideIcon } from 'lucide-react';
import { api } from '@/api/client';
import { queryClient } from '@/api/hooks';
import type { HouseholdSummary } from '@/api/types';
import { useSession, openYear, switchHousehold } from '@/state/session';
import { STEPS } from '@/state/steps';
import { hasSteps, yearTitle } from '@/state/taxYears';
import { getActiveWindow, openWindow } from '@/windows/windowStore';
import type { AnyTaxDocument } from '@/api/types';
import type { StrategyCatalog, Target, YearResult } from '@/api/engine';
import { GLOSSARY } from '@/util/glossary';
import { goToTaxTarget } from '@/modules/return/navigation';
import { buildActions } from './navItems';

type GroupId = 'suggested' | 'years' | 'households' | 'actions' | 'documents' | 'lines' | 'strategies' | 'words';

const GROUP_TITLES: Record<GroupId, string> = {
  suggested: 'Quick actions',
  years: 'Years and steps',
  households: 'Households',
  actions: 'Actions',
  documents: 'Documents', lines: 'Return lines', strategies: 'Strategies', words: 'Words and meanings',
};
/** Tie-break order of the groups (best score first, then this order). */
const GROUP_ORDER: GroupId[] = ['suggested', 'documents', 'lines', 'strategies', 'years', 'actions', 'words', 'households'];

interface Hit {
  key: string;
  group: GroupId;
  icon: LucideIcon;
  label: string;
  sub?: string;
  right?: ReactNode;
  score: number;
  run(): void;
}

interface Group {
  id: GroupId;
  hits: Hit[];
}

let inputEl: HTMLInputElement | null = null;

/** Put the keyboard focus in the global search box (Ctrl+K, "/", Edit > Find). */
export function focusGlobalSearch(): void {
  if (!inputEl || inputEl.disabled) return;
  inputEl.focus();
  inputEl.select();
}

// ------------------------------------------------------------------ scoring

const norm = (s: string) => s.toLowerCase().replace(/\s+/g, ' ').trim();

/** How well `text` matches `term` (0 = no match). */
export function matchScore(text: string | null | undefined, term: string): number {
  if (!text) return 0;
  const t = norm(text);
  const q = norm(term);
  if (!q) return 0;
  if (t === q) return 100;
  if (t.startsWith(q)) return 90;
  const i = t.indexOf(q);
  if (i > 0) return /[\s:/(&.,-]/.test(t[i - 1]) ? 75 : 50;
  const words = q.split(' ');
  if (words.length > 1 && words.every((w) => t.includes(w))) return 40;
  return 0;
}

const top = (hits: (Hit | null)[], n: number) =>
  hits
    .filter((h): h is Hit => !!h)
    .sort((a, b) => b.score - a.score)
    .slice(0, n);

/** The open household's years and their steps ("2026 return", "② Documents · 2026 return"). */
function yearHits(term: string): Hit[] {
  const years = [...(useSession.getState().household?.years ?? [])].sort((a, b) => b.year - a.year);
  const hits: (Hit | null)[] = [];
  for (const y of years) {
    const title = yearTitle(y.year, y.kind);
    const ys = matchScore(title, term);
    hits.push(ys > 0 ? { key: `y${y.year}`, group: 'years', icon: CalendarDays, label: title, score: ys, run: () => openYear(y.year) } : null);
    // a year of last year's numbers has no steps
    if (!hasSteps(y.kind)) continue;
    for (const st of STEPS) {
      const s = Math.max(matchScore(st.label, term), matchScore(`${y.year} ${st.label}`, term), matchScore(`step ${st.num}`, term) * 0.9);
      if (s <= 0) continue;
      hits.push({
        key: `y${y.year}:${st.id}`,
        group: 'years',
        icon: CalendarDays,
        label: st.label,
        sub: `${title} · step ${st.num}`,
        // the current year's steps come first
        score: s - (y.year === useSession.getState().year ? 0 : 5),
        run: () => openYear(y.year, st.id),
      });
    }
  }
  return top(hits, 8);
}

/** Run every search for a term; the household list fails on its own without hiding the others. */
async function runSearch(term: string): Promise<Group[]> {
  const groups: Group[] = [];
  const yHits = yearHits(term);
  if (yHits.length) groups.push({ id: 'years', hits: yHits });

  const aHits = top(
    buildActions().map((a) => {
      const s = Math.max(matchScore(a.label, term), matchScore(a.keywords, term) * 0.8);
      return s > 0 ? { key: `x${a.id}`, group: 'actions' as const, icon: a.icon, label: a.label, score: s, run: a.run, right: <ArrowRight size={14} /> } : null;
    }),
    6,
  );
  if (aHits.length) groups.push({ id: 'actions', hits: aHits });

  const year = useSession.getState().year;
  if (year) {
    const target = (to: Target) => goToTaxTarget(year, to);
    const fetched = await Promise.allSettled([
      queryClient.fetchQuery({queryKey:['documents',year],queryFn:()=>api.get<AnyTaxDocument[]>(`/y/${year}/documents`)}),
      queryClient.fetchQuery({queryKey:['result',year,0],queryFn:()=>api.get<YearResult>(`/y/${year}/result`)}),
      queryClient.fetchQuery({queryKey:['strategies',year],queryFn:()=>api.get<StrategyCatalog>(`/y/${year}/strategies`)}),
    ]);
    const documents = fetched[0];
    if(documents.status==='fulfilled') {
      const hits=top(documents.value.map(d=>{const score=Math.max(matchScore(d.label,term),matchScore(d.kind,term));return score?{key:`doc:${d.id}`,group:'documents' as const,icon:CalendarDays,label:d.label||d.kind,sub:`${d.kind} · ${year}`,score,run:()=>target({kind:'document',documentId:d.id})}:null;}),6);
      if(hits.length)groups.push({id:'documents',hits});
    }
    const result=fetched[1];
    if(result.status==='fulfilled') {
      const hits=top(result.value.forms.flatMap(f=>f.lines.map(l=>{const score=Math.max(matchScore(l.label,term),matchScore(l.number,term),matchScore(l.ref,term));return score?{key:l.ref,group:'lines' as const,icon:CalendarDays,label:`${l.number} · ${l.label}`,sub:f.tab,score,run:()=>target({kind:'line',line:l.ref})}:null;})),8);
      if(hits.length)groups.push({id:'lines',hits});
    }
    const strategies=fetched[2];
    if(strategies.status==='fulfilled') {
      const hits=top(strategies.value.groups.flatMap(g=>g.entries.map(s=>{const score=Math.max(matchScore(s.title,term),...s.search.map(t=>matchScore(t,term)));return score?{key:`strategy:${s.type}:${s.person??''}`,group:'strategies' as const,icon:ArrowRight,label:s.title,sub:g.title,score,run:()=>target({kind:'strategy',strategy:s.type,person:s.person})}:null;})),6);
      if(hits.length)groups.push({id:'strategies',hits});
    }
  }
  const words=top(GLOSSARY.map(w=>{const score=Math.max(matchScore(w.term,term),matchScore(w.text,term)*.7);return score?{key:`word:${w.term}`,group:'words' as const,icon:Search,label:w.term,sub:w.text,score,run:()=>openWindow('words',{query:w.term})}:null;}),4);
  if(words.length)groups.push({id:'words',hits:words});

  try {
    const list = await queryClient.fetchQuery({
      queryKey: ['households'],
      queryFn: () => api.global.get<HouseholdSummary[]>('/households', { noPrompt: true }),
      staleTime: 60_000,
    });
    const openId = useSession.getState().householdId;
    const hHits = top(
      (Array.isArray(list) ? list : []).map((h) => {
        const s = matchScore(h.name, term);
        if (s <= 0) return null;
        const years = [...h.years].sort((a, b) => a.year - b.year).map((y) => y.year).join(' · ');
        return {
          key: `h${h.id}`,
          group: 'households' as const,
          icon: House,
          label: h.name,
          sub: [h.id === openId ? 'Open now' : '', years].filter(Boolean).join(' · '),
          score: s * 0.95,
          run: () => void switchHousehold(h.id),
        };
      }),
      5,
    );
    if (hHits.length) groups.push({ id: 'households', hits: hHits });
  } catch {
    /* households not available: the other results still show */
  }

  const best = (g: Group) => g.hits.reduce((m, h) => Math.max(m, h.score), 0);
  return groups.sort((a, b) => best(b) - best(a) || GROUP_ORDER.indexOf(a.id) - GROUP_ORDER.indexOf(b.id));
}

/** What the drop-down shows before anything is typed: the current year and common actions. */
function idleGroups(): Group[] {
  const s = useSession.getState();
  const hits: Hit[] = [];
  const y = s.household?.years.find((v) => v.year === s.year);
  if (y) hits.push({ key: `y${y.year}`, group: 'suggested', icon: CalendarDays, label: yearTitle(y.year, y.kind), score: 0, run: () => openYear(y.year), right: <ArrowRight size={14} /> });
  const wanted = ['home', 'backUp', 'addYear', 'taxTables'];
  const actions = buildActions().filter((a) => wanted.includes(a.id));
  actions.sort((a, b) => wanted.indexOf(a.id) - wanted.indexOf(b.id));
  for (const a of actions) hits.push({ key: `x${a.id}`, group: 'suggested', icon: a.icon, label: a.label, score: 0, run: a.run, right: <ArrowRight size={14} /> });
  return [{ id: 'suggested', hits }];
}

/** Label with the matched part in bold. */
function Highlight({ text, term }: { text: string; term: string }) {
  const q = term.trim();
  if (!q) return <>{text}</>;
  const i = text.toLowerCase().indexOf(q.toLowerCase());
  if (i < 0) return <>{text}</>;
  return (
    <>
      {text.slice(0, i)}
      <mark>{text.slice(i, i + q.length)}</mark>
      {text.slice(i + q.length)}
    </>
  );
}

let searchSeq = 0;

export function GlobalSearch() {
  const householdId = useSession((s) => s.householdId);
  const [q, setQ] = useState('');
  const [focused, setFocused] = useState(false);
  const [open, setOpen] = useState(false);
  const [groups, setGroups] = useState<Group[]>([]);
  const [loading, setLoading] = useState(false);
  const [hl, setHl] = useState(0);
  const ref = useRef<HTMLInputElement>(null);
  const boxRef = useRef<HTMLDivElement>(null);
  const dropRef = useRef<HTMLDivElement>(null);
  const term = q.trim();

  useEffect(() => {
    inputEl = ref.current;
    return () => {
      if (inputEl === ref.current) inputEl = null;
    };
  }, []);

  // Household closed or switched: forget the query.
  useEffect(() => {
    searchSeq++;
    setQ('');
    setOpen(false);
    setGroups([]);
  }, [householdId]);

  useEffect(() => {
    if (!open || !householdId) return;
    if (!term) {
      searchSeq++;
      setLoading(false);
      setGroups(idleGroups());
      setHl(-1);
      return;
    }
    const seq = ++searchSeq;
    setLoading(true);
    const t = window.setTimeout(() => {
      runSearch(term)
        .then((g) => {
          if (seq !== searchSeq) return;
          setGroups(g);
          setHl(0);
        })
        .catch(() => {
          if (seq === searchSeq) setGroups([]);
        })
        .finally(() => {
          if (seq === searchSeq) setLoading(false);
        });
    }, 160);
    return () => window.clearTimeout(t);
  }, [term, open, householdId]);

  const flat = useMemo(() => groups.flatMap((g) => g.hits), [groups]);
  const rowCount = flat.length;

  useEffect(() => {
    if (hl < 0) return;
    dropRef.current?.querySelector(`[data-row="${hl}"]`)?.scrollIntoView({ block: 'nearest' });
  }, [hl]);

  const finish = (fn: () => void) => {
    setOpen(false);
    setQ('');
    ref.current?.blur();
    fn();
  };
  const choose = (i: number) => {
    if (i >= 0 && i < flat.length) finish(flat[i].run);
  };

  const onKeyDown = (e: React.KeyboardEvent<HTMLInputElement>) => {
    switch (e.key) {
      case 'ArrowDown':
        e.preventDefault();
        if (!open) setOpen(true);
        else if (rowCount) setHl((h) => (h + 1 >= rowCount ? 0 : h + 1));
        return;
      case 'ArrowUp':
        e.preventDefault();
        if (rowCount) setHl((h) => (h <= 0 ? rowCount - 1 : h - 1));
        return;
      case 'Enter':
        e.preventDefault();
        if (!open && term) {
          setOpen(true);
          return;
        }
        if (loading && term && hl <= 0) {
          // Results not back yet: wait for them, then open the first one.
          const seq = searchSeq;
          runSearch(term).then((g) => {
            if (seq !== searchSeq) return;
            const first = g[0]?.hits[0];
            if (first) finish(first.run);
          });
          return;
        }
        choose(hl < 0 ? 0 : hl);
        return;
      case 'Escape':
        // Never let Escape reach the window manager (it would close the active window).
        e.preventDefault();
        e.stopPropagation();
        if (open) setOpen(false);
        else if (q) setQ('');
        else {
          // back to the work area: the active window gets the keyboard again
          const id = getActiveWindow()?.id;
          const win = id ? document.querySelector<HTMLElement>(`[data-window-id="${id}"]`) : null;
          if (win) win.focus({ preventScroll: true });
          else ref.current?.blur();
        }
        return;
      case 'Tab':
        setOpen(false);
        return;
      default:
    }
  };

  const disabled = !householdId;
  let row = -1;
  return (
    <div className={`sx-gsearch${focused ? ' sx-focused' : ''}`} ref={boxRef}>
      <div className="sx-gsearch-box" onMouseDown={(e) => e.target === e.currentTarget && e.preventDefault()}>
        <Search size={15} strokeWidth={2.2} />
        <input
          ref={ref}
          type="search"
          className="sx-gsearch-input"
          value={q}
          disabled={disabled}
          placeholder={disabled ? 'Open a household to search' : 'Search documents, lines, strategies and help...'}
          aria-label="Search"
          aria-expanded={open}
          aria-autocomplete="list"
          autoComplete="off"
          spellCheck={false}
          data-global-search=""
          onChange={(e) => {
            setQ(e.target.value);
            setOpen(true);
          }}
          onFocus={() => {
            setFocused(true);
            setOpen(true);
          }}
          onBlur={(e) => {
            if (boxRef.current?.contains(e.relatedTarget as Node | null)) return;
            setFocused(false);
            setOpen(false);
          }}
          onClick={() => setOpen(true)}
          onKeyDown={onKeyDown}
        />
        {q ? (
          <button
            type="button"
            className="sx-gsearch-clear"
            title="Clear"
            tabIndex={-1}
            onMouseDown={(e) => e.preventDefault()}
            onClick={() => {
              setQ('');
              ref.current?.focus();
            }}
          >
            <X size={14} />
          </button>
        ) : (
          !disabled && <span className="sx-kbd">Ctrl K</span>
        )}
      </div>
      {open && focused && !disabled && (
        <div className="sx-gsearch-drop" ref={dropRef} role="listbox" onMouseDown={(e) => e.preventDefault()}>
          {groups.map((g) => (
            <div key={g.id} className="sx-gsearch-group">
              <div className="sx-gsearch-title">{GROUP_TITLES[g.id]}</div>
              {g.hits.map((h) => {
                row++;
                const i = row;
                return (
                  <Fragment key={h.key}>
                    <div
                      className={`sx-gsearch-row${i === hl ? ' sx-hl' : ''}`}
                      role="option"
                      aria-selected={i === hl}
                      data-row={i}
                      data-hit={h.key}
                      onMouseMove={() => i !== hl && setHl(i)}
                      onClick={() => choose(i)}
                    >
                      <span className="sx-gsearch-ico">
                        <h.icon size={15} strokeWidth={2} />
                      </span>
                      <span className="sx-gsearch-main">
                        <span className="sx-gsearch-label">
                          <Highlight text={h.label} term={term} />
                        </span>
                        {h.sub && <span className="sx-gsearch-sub">{h.sub}</span>}
                      </span>
                      {h.right && <span className="sx-gsearch-right">{h.right}</span>}
                    </div>
                  </Fragment>
                );
              })}
            </div>
          ))}
          {term && !loading && !flat.length && <div className="sx-gsearch-msg">No quick matches for "{term}".</div>}
          {term && loading && !flat.length && <div className="sx-gsearch-msg">Searching...</div>}
          {!term && <div className="sx-gsearch-foot">Type a document, a return line, a strategy, a year or what you want to do.</div>}
        </div>
      )}
    </div>
  );
}

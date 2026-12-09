import { useEffect, useMemo, useRef, useState } from 'react';
import type { YearKind, HouseholdSummary, Section } from '@/api/types';
import type { DocumentDataByKind, DocumentKind, LifeEvent, NotCoveredItem, People, Profile } from '@/api/model';
import type { RoughNumbers } from '@/api/engine';
import { api } from '@/api/client';
import { createDocument, createHousehold, queryClient, saveHouseholdSection, saveSection, useAppInfo, useYearCatalog } from '@/api/hooks';
import { Button, Checkbox, ErrorBanner, Field, FormErrorsProvider, MoneyField, TextField, confirmBox, useFormErrors } from '@/components';
import { useWindow } from '@/windows/WindowContext';
import { KNOWN_TAX_YEARS, MAIN_TAX_YEAR, defaultYearKind } from '@/state/taxYears';
import { openYear, switchHousehold } from '@/state/session';
import { KindChoice, YearChoice } from './YearChoice';
import { FilingStatusEditor, PeopleEditor, PriorNumbersEditor, newPeople, newPrior, newProfile } from './HouseholdFields';
import { showFormError } from './formError';

type Start = 'papers' | 'rough' | 'look';
const emptyRough = (): RoughNumbers => ({ wages: [], withheld: 0, interest: 0, dividends: 0, gains: 0, retirement: 0, socialSecurity: 0, business: 0, mortgage: 0, taxes: 0, cashGifts: 0, estimated: 0, from: '', detailsTaxes: 0, detailsEstimated: 0 });
const roughFields: [keyof RoughNumbers, string][] = [['withheld', 'Federal tax withheld'], ['interest', 'Taxable interest'], ['dividends', 'Ordinary dividends'], ['gains', 'Investment gains or losses'], ['retirement', 'Taxable retirement payouts'], ['socialSecurity', 'Social Security benefits'], ['business', 'Business profit'], ['mortgage', 'Mortgage interest'], ['taxes', 'Property and state income taxes'], ['cashGifts', 'Cash gifts to charity'], ['estimated', 'Estimated tax paid']];
const eventKinds: Partial<Record<LifeEvent, DocumentKind[]>> = { employer: ['w2'], freelance: ['1099nec'], unemployment: ['1099g'], socialSecurity: ['ssa1099'], bankBrokerage: ['composite'], soldInvestments: ['1099b'], digitalAssets: ['1099da'], retirementPayout: ['1099r'], hsa: ['1099sa', '5498sa'], mortgage: ['1098'], college: ['1098t'], studentLoan: ['1098e'], gambling: ['w2g'], carLoan: ['1098vli'] };

export default function NewHouseholdDialog() {
  const win = useWindow();
  const info = useAppInfo();
  const years = info.data?.taxYears?.length ? info.data.taxYears : KNOWN_TAX_YEARS;
  const [page, setPage] = useState(0);
  const [name, setName] = useState('');
  const [year, setYear] = useState(MAIN_TAX_YEAR);
  const [kind, setKind] = useState<YearKind>(defaultYearKind(MAIN_TAX_YEAR));
  const [people, setPeople] = useState(newPeople);
  const [profile, setProfile] = useState(newProfile);
  const [prior, setPrior] = useState(newPrior);
  const [includePrior, setIncludePrior] = useState(false);
  const [appliedPrior, setAppliedPrior] = useState(0);
  const [start, setStart] = useState<Start>('papers');
  const [rough, setRough] = useState(emptyRough);
  const [excluded, setExcluded] = useState<string[]>([]);
  const [busy, setBusy] = useState(false);
  const fe = useFormErrors();
  const catalog = useYearCatalog(year);
  const created = useRef<HouseholdSummary | null>(null);
  const completed = useRef(new Set<string>());
  const dirty = useRef(false);
  dirty.current = !!(name || people.taxpayer.firstName || people.taxpayer.lastName);
  useEffect(() => { win.setBeforeClose(async () => !dirty.current || confirmBox(created.current ? 'Close the interview? The household already created is kept. You can finish its details later.' : 'Close without starting the household?', 'New household')); return () => win.setBeforeClose(null); }, []);
  useEffect(() => { win.setDirty(dirty.current); }, [name, people]);
  useEffect(() => { win.setTitle(`Getting started · ${year} · page ${page + 1} of 4`); }, [page, year]);

  const checklist = useMemo(() => {
    const out: { key: string; kind: DocumentKind; owner: string; label: string; arrives: string }[] = [];
    for (const event of profile.lifeEvents) for (const docKind of eventKinds[event] ?? []) {
      if (docKind === '1099b' && profile.lifeEvents.includes('bankBrokerage')) continue;
      const meta = catalog.data?.kinds.find((k) => k.kind === docKind);
      const owners = docKind === 'w2' && profile.married ? ['taxpayer', 'spouse'] : [docKind === '1098t' && people.dependents.length ? people.dependents[0].id : docKind === 'composite' && profile.married ? 'joint' : 'taxpayer'];
      for (const owner of owners) {
        const personName = owner === 'taxpayer' ? people.taxpayer.firstName || 'you' : owner === 'spouse' ? people.spouse?.firstName || 'your spouse' : owner === 'joint' ? 'joint' : people.dependents.find((d) => d.id === owner)?.firstName || 'dependent';
        out.push({ key: `${docKind}-${owner}`, kind: docKind, owner, label: `${meta?.form ?? docKind} · ${personName}`, arrives: meta?.arrives ?? '' });
      }
    }
    return out;
  }, [profile.lifeEvents, profile.married, people, catalog.data]);

  const next = () => {
    fe.clearAll();
    if (page === 0) {
      if (!people.taxpayer.firstName.trim() || !people.taxpayer.lastName.trim()) { fe.setErrors({}, 'Enter your first and last name.'); return; }
      if (profile.married && (!people.spouse?.firstName.trim() || !people.spouse?.lastName.trim())) { fe.setErrors({}, 'Enter your spouse’s first and last name.'); return; }
      if (!name.trim()) setName(`${people.taxpayer.lastName.trim()} household`);
    }
    setPage(Math.min(3, page + 1));
  };
  const submit = async () => {
    fe.clearAll(); setBusy(true);
    try {
      const h = created.current ?? await createHousehold({ name: name.trim() || `${people.taxpayer.lastName.trim()} household`, year, yearKind: kind });
      created.current = h;
      const client = api.for(h.id);
      const savedPeople = await client.get<Section<People>>('/sections/people');
      await saveHouseholdSection('people', savedPeople.rev, people, h.id);
      const savedProfile = await client.get<Section<Profile>>(`/y/${year}/sections/profile`);
      await saveSection(year, 'profile', savedProfile.rev, profile, h.id);
      if (includePrior) {
        const saved = await client.get<Section>(`/y/${year}/sections/prior`);
        await saveSection(year, 'prior', saved.rev, prior, h.id);
        const estimates = await client.get<Section<Record<string, unknown>>>(`/y/${year}/sections/estimates`);
        await client.put(`/y/${year}/sections/estimates`, { rev: estimates.rev, data: { ...(estimates.data ?? {}), appliedFromPriorYear: Math.round(appliedPrior * 100) } });
      }
      if (start === 'rough') await client.post(`/y/${year}/rough-numbers`, rough);
      else for (const entry of checklist.filter((d) => !excluded.includes(d.key))) {
        if (completed.current.has(entry.key)) continue;
        await createDocument(year, { kind: entry.kind, label: entry.label, owner: entry.owner, data: { status: 'expected', origin: 'typed' } as DocumentDataByKind[DocumentKind] }, h.id);
        completed.current.add(entry.key);
      }
      await queryClient.invalidateQueries({ queryKey: ['households'] });
      dirty.current = false; win.setDirty(false);
      await win.close(true);
      await switchHousehold(h.id, { year });
      if (start !== 'look') openYear(year, start === 'rough' ? 'plan' : 'documents');
    } catch (e) { setBusy(false); showFormError(fe, e); }
  };

  const pageTitles = ['Who is in your household?', 'How will you file?', `What happened in ${year}?`, 'Your checklist and how to start'];
  return <form className="sxt-dlg" onSubmit={(e) => { e.preventDefault(); if (page < 3) next(); else void submit(); }}>
    <FormErrorsProvider value={fe}>
      <div className="sxt-dlg-body">
        <div className="sxt-interview-progress" aria-label={`Page ${page + 1} of 4`}>{pageTitles.map((_, i) => <span className={i <= page ? 'sxt-done' : ''} key={i} />)}</div>
        <h2>{pageTitles[page]}</h2><ErrorBanner message={fe.message} />
        {page === 0 && <div className="sxt-household-fields">
          <Field label="Household name"><TextField aria-label="Household name" name="name" value={name} onChange={setName} maxLength={100} width="100%" disabled={!!created.current} placeholder="For example, Ferrante household" /></Field>
          <details><summary>First tax year: {year}</summary><YearChoice name="year" years={years} value={year} onChange={(y) => { setYear(y); setKind(defaultYearKind(y)); }} /><KindChoice name="kind" year={year} value={kind} onChange={setKind} /></details>
          <PeopleEditor people={people} profile={profile} year={year} onPeople={setPeople} onProfile={setProfile} />
        </div>}
        {page === 1 && <FilingStatusEditor people={people} profile={profile} onChange={setProfile} />}
        {page === 2 && <div className="sxt-household-fields">
          <p>Check everything that applies. Not sure? Leave it and add it later.</p>
          <div className="sxt-event-grid">{(catalog.data?.lists.lifeEvents ?? []).map((event) => <Checkbox key={event.value} label={event.value === 'hsa' ? 'Health savings account (1099-SA, 5498-SA)' : event.label} checked={profile.lifeEvents.includes(event.value as LifeEvent)} onChange={(v) => setProfile({ ...profile, lifeEvents: v ? [...profile.lifeEvents, event.value as LifeEvent] : profile.lifeEvents.filter((x) => x !== event.value) })} />)}</div>
          {catalog.isLoading && <p>Reading the questions…</p>}{catalog.error && <ErrorBanner message={(catalog.error as Error).message} />}
          <h3>Not in this version</h3><p>If one applies, you can still plan, but the return here will not be complete.</p>
          <div className="sxt-event-grid">{(catalog.data?.lists.notCovered ?? []).map((event) => <Checkbox key={event.value} label={event.label} checked={profile.notCovered.includes(event.value as NotCoveredItem)} onChange={(v) => setProfile({ ...profile, notCovered: v ? [...profile.notCovered, event.value as NotCoveredItem] : profile.notCovered.filter((x) => x !== event.value) })} />)}</div>
          <p className="sxt-muted">State returns, amending a filed return, and electronic filing are not included.</p>
        </div>}
        {page === 3 && <div className="sxt-household-fields">
          <h3>Papers to expect for {year}</h3><div className="sxt-interview-checklist">{checklist.length ? checklist.map((d) => <label key={d.key}><input type="checkbox" checked={!excluded.includes(d.key)} onChange={(e) => setExcluded(e.target.checked ? excluded.filter((x) => x !== d.key) : [...excluded, d.key])} /><span><b>{d.label}</b>{d.arrives && <small className="sxt-muted"> · {d.arrives}</small>}</span></label>) : <p>You can add papers and estimates whenever you have them.</p>}</div>
          <div className="sxt-interview-note">Your tax data stays in this household file on this computer. Every amount can be changed; plans never change your return. A backup is made each day you work. SerieX Tax prepares the federal return only. It does not file it: print and mail it, or copy the numbers into a filing service. Not tax advice.</div>
          <fieldset className="sxt-person-fields"><legend>How do you want to start?</legend>{([{ id: 'papers', text: 'I have my tax forms' }, { id: 'rough', text: 'Plan now with rough numbers (about 2 minutes)' }, { id: 'look', text: 'Look around first' }] as const).map((s) => <label key={s.id}><input type="radio" name="start" checked={start === s.id} onChange={() => setStart(s.id)} /> {s.text}</label>)}</fieldset>
          {start === 'rough' && <fieldset className="sxt-person-fields"><legend>Rough yearly numbers · estimates</legend><p>Enter annual totals. These estimates will be replaced by your real papers later.</p>{['taxpayer', ...(profile.married ? ['spouse'] : [])].map((person) => <Field key={person} label={`Wages · ${person === 'spouse' ? people.spouse?.firstName || 'your spouse' : people.taxpayer.firstName || 'you'}`}><MoneyField aria-label={`Rough wages: ${person}`} min={0} value={rough.wages.find((w) => w.person === person)?.amount ?? 0} onChange={(v) => setRough({ ...rough, wages: [...rough.wages.filter((w) => w.person !== person), { person, amount: Math.round(v ?? 0) }] })} /></Field>)}{roughFields.map(([key, label]) => <Field label={label} key={key}><MoneyField aria-label={`Rough ${label.toLowerCase()}`} value={Number(rough[key])} min={key === 'gains' || key === 'business' ? undefined : 0} onChange={(v) => setRough({ ...rough, [key]: Math.round(v ?? 0) })} /></Field>)}</fieldset>}
          <Checkbox label={`Enter last year’s key numbers from ${year - 1}`} checked={includePrior} onChange={setIncludePrior} />
          {includePrior && <><PriorNumbersEditor value={prior} onChange={setPrior} married={!!profile.married} year={year - 1} /><Field label="Last year's refund applied to this year's estimated tax"><MoneyField aria-label="Prior refund applied to this year" value={appliedPrior} min={0} onChange={(v) => setAppliedPrior(v ?? 0)} /></Field></>}
          {created.current && <p className="sxt-note">The household has been created. Retry finishes the remaining setup without creating a second household.</p>}
        </div>}
      </div>
      <div className="sxt-dlg-foot"><span className="sxt-muted">Page {page + 1} of 4</span><span className="sxt-grow" />{page > 0 && <Button label="Back" onClick={() => setPage(page - 1)} disabled={busy || !!created.current} />}<Button type="submit" variant="primary" label={page === 3 ? 'Start the household' : page === 2 ? 'Next: checklist' : 'Next'} busy={busy} /><Button label="Cancel" onClick={() => void win.close()} disabled={busy} /></div>
    </FormErrorsProvider>
  </form>;
}

import { useEffect, useRef, useState } from 'react';
import type { People, Profile } from '@/api/model';
import { invalidateAll, saveHouseholdSection, saveSection, useHouseholdSection, useSection } from '@/api/hooks';
import { Button, EmptyState, ErrorBanner, Spinner, confirmBox, toast } from '@/components';
import { useSession } from '@/state/session';
import { useWindow } from '@/windows/WindowContext';
import { FilingStatusEditor, PeopleEditor, newPeople, newProfile } from '@/modules/households/HouseholdFields';

export default function PeopleWindow() {
  const household = useSession((s) => s.household);
  const year = useSession((s) => s.year);
  const source = useHouseholdSection('people');
  const profileSource = useSection(year, 'profile');
  const review = useSection(year, 'review');
  const locked = !!review.data?.data?.signOff;
  const win = useWindow();
  const [people, setPeople] = useState<People>(newPeople);
  const [profile, setProfile] = useState<Profile>(newProfile);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');
  const [dirty, setDirty] = useState(false);
  const revisions = useRef({ people: 0, profile: 0 });
  const initialized = useRef('');
  const dirtyRef = useRef(false);
  dirtyRef.current = dirty;
  useEffect(() => {
    if (!source.data || (year && !profileSource.data)) return;
    const key = `${household?.id}/${year}`;
    if (initialized.current === key && dirtyRef.current) return;
    const base = newProfile();
    setPeople({ ...newPeople(), ...(source.data.data ?? {}), dependents: source.data.data?.dependents ?? [] });
    setProfile({ ...base, ...(profileSource.data?.data ?? {}), you: { ...base.you, ...profileSource.data?.data?.you }, spouse: { ...base.spouse, ...profileSource.data?.data?.spouse }, address: { ...base.address, ...profileSource.data?.data?.address }, dependents: profileSource.data?.data?.dependents ?? [] });
    revisions.current = { people: source.data.rev, profile: profileSource.data?.rev ?? 0 };
    initialized.current = key;
    setDirty(false);
  }, [source.data, profileSource.data, household?.id, year]);
  useEffect(() => { win.setDirty(dirty); }, [dirty]);
  useEffect(() => { win.setBeforeClose(async () => !dirtyRef.current || confirmBox('Close without saving the changes to people?', 'People and dependents')); return () => win.setBeforeClose(null); }, []);
  const save = async () => {
    if (!household || locked) return;
    setBusy(true); setError('');
    try {
      const nextPeople = await saveHouseholdSection('people', revisions.current.people, people, household.id);
      revisions.current.people = nextPeople.rev;
      if (year) {
        const nextProfile = await saveSection(year, 'profile', revisions.current.profile, profile, household.id);
        revisions.current.profile = nextProfile.rev;
      }
      setDirty(false); dirtyRef.current = false; win.setDirty(false);
      await invalidateAll();
      toast('People and dependents saved.', { kind: 'success' });
    } catch (e) { setError((e as Error).message); }
    finally { setBusy(false); }
  };
  if (source.isLoading || (year && profileSource.isLoading)) return <Spinner center label="Reading the people in your household…" />;
  if (source.error || profileSource.error) return <EmptyState title="The people could not be read" message={((source.error || profileSource.error) as Error).message} action={{ label: 'Try again', onClick: () => { void source.refetch(); void profileSource.refetch(); } }} />;
  return <div className="sxt-page" data-people=""><div className="sxt-person-editor"><h1>People and dependents</h1><p className="sxt-muted">{household?.name} · {year}. Names and birth dates are shared by every year. Residence, student answers and filing status below apply to {year}.</p>
    <p>We ask for identity numbers only when you print. Do not enter them here.</p>
    {locked && <p className="sxt-note">This return is signed off. Remove the preparer's sign-off before changing its people or year details.</p>}
    <form onSubmit={(e) => { e.preventDefault(); void save(); }}>
      <ErrorBanner message={error} />
      <fieldset disabled={locked || busy} style={{ border: 0, margin: 0, padding: 0 }}><PeopleEditor people={people} profile={profile} year={year ?? new Date().getFullYear()} onPeople={(p) => { setPeople(p); setDirty(true); }} onProfile={(p) => { setProfile(p); setDirty(true); }} />
      <FilingStatusEditor people={people} profile={profile} onChange={(p) => { setProfile(p); setDirty(true); }} /></fieldset>
      <div className="sxt-person-savebar"><Button type="submit" label="Save people and dependents" variant="primary" busy={busy} disabled={!dirty || locked} /><span aria-live="polite">{dirty ? 'Changes not saved yet' : 'All saved'}</span></div>
    </form>
  </div></div>;
}

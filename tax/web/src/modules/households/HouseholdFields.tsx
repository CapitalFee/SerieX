import { useId } from 'react';
import type { Dependent, DependentYear, Person, People, Prior, Profile, Relationship } from '@/api/model';
import { Button, Checkbox, DateField, Field, FieldRow, MoneyField, NumberField, Select, TextField } from '@/components';
import { newEntryId } from '@/util/entryId';
import './householdFields.css';

export const newPerson = (): Person => ({ firstName: '', middleInitial: '', lastName: '', suffix: '', birthDate: '', deathDate: '', idKind: '', blind: false, disabled: false });
export const newPeople = (): People => ({ taxpayer: newPerson(), spouse: null, dependents: [] });
export const newDependentYear = (person: string): DependentYear => ({ person, notClaimed: false, monthsLivedWithYou: 12, livedInUs: false, student: false, providedOwnSupport: false, youProvidedSupport: null, grossIncome: 0, filedJointReturn: false, custody: '' });
export const newProfile = (): Profile => ({ married: false, filingStatus: 'single', livedApartLast6Months: false, livedApartAllYear: false, spouseItemizes: false, spouseNoIncome: false, paidOverHalfHomeCost: null, qualifyingPerson: '', treatSpouseAsResident: false, dualStatusAlien: false, address: { street: '', apt: '', city: '', state: '', zip: '', country: '', province: '', postalCode: '' }, phone: '', email: '', you: { occupation: '', student: false, usStatus: null, presidentialFund: false, canBeClaimed: false }, spouse: { occupation: '', student: false, usStatus: null, presidentialFund: false, canBeClaimed: false }, dependents: [], digitalAssets: null, mainHomeInUs: null, foreignAccounts: null, fbarRequired: null, foreignCountries: '', foreignTrust: null, deduction: 'auto', declineEic: false, declineActc: false, noForeignTaxCredit: false, refund: { method: 'check', applyToNextYear: 0 }, designee: { allow: false, name: '', phone: '', pin: '' }, lifeEvents: [], notCovered: [] });
export const newPrior = (): Prior => ({ agi: 0, totalTax: 0, fullYearReturn: null, itemized: null, itemizedTotal: 0, standardDeduction: 0, stateIncomeTaxDeducted: 0, saltBeforeLimit: 0, saltAfterLimit: 0, salesTaxElected: false, shortTermLossCarryover: 0, longTermLossCarryover: 0, netOperatingLossCarryover: 0, charityCarryovers: [], iraBasis: [], cleanEnergyCarryforward: 0 });

const relationships: Relationship[] = ['son', 'daughter', 'stepson', 'stepdaughter', 'fosterChild', 'brother', 'sister', 'halfBrother', 'halfSister', 'stepbrother', 'stepsister', 'grandchild', 'niece', 'nephew', 'parent', 'stepparent', 'grandparent', 'aunt', 'uncle', 'sonInLaw', 'daughterInLaw', 'fatherInLaw', 'motherInLaw', 'brotherInLaw', 'sisterInLaw', 'none'];
const words = (s: string) => s.replace(/([a-z])([A-Z])/g, '$1 $2').toLowerCase();
const states = 'AL AK AZ AR CA CO CT DE DC FL GA HI ID IL IN IA KS KY LA ME MD MA MI MN MS MO MT NE NV NH NJ NM NY NC ND OH OK OR PA RI SC SD TN TX UT VT VA WA WV WI WY AS GU MP PR VI'.split(' ');
const idOptions = [
  { value: '', label: 'Not answered yet' },
  { value: 'ssn', label: 'Yes, a Social Security number that allows work' },
  { value: 'ssnNoWork', label: 'A Social Security number that does not allow work' },
  { value: 'itin', label: 'An individual taxpayer identification number from the IRS' },
  { value: 'applied', label: 'Applied, not received yet' },
  { value: 'none', label: 'No identifying number' },
];

function PersonFields({ value, onChange, title, dependent = false }: { value: Person; onChange(p: Person): void; title: string; dependent?: boolean }) {
  const id = useId();
  const set = <K extends keyof Person>(key: K, v: Person[K]) => onChange({ ...value, [key]: v });
  return <fieldset className="sxt-person-fields"><legend>{title}</legend>
    <FieldRow>
      <Field label="First name" htmlFor={`${id}-first`}><TextField id={`${id}-first`} aria-label={`${title}: first name`} value={value.firstName} onChange={(v) => set('firstName', v)} maxLength={40} width={170} /></Field>
      <Field label="Middle initial" htmlFor={`${id}-middle`}><TextField id={`${id}-middle`} aria-label={`${title}: middle initial`} value={value.middleInitial} onChange={(v) => set('middleInitial', v)} maxLength={1} width={65} /></Field>
      <Field label="Last name" htmlFor={`${id}-last`}><TextField id={`${id}-last`} aria-label={`${title}: last name`} value={value.lastName} onChange={(v) => set('lastName', v)} maxLength={60} width={180} /></Field>
    </FieldRow>
    <FieldRow>
      <Field label="Date of birth"><DateField aria-label={`${title}: date of birth`} value={value.birthDate} onChange={(v) => set('birthDate', v)} width={150} /></Field>
      <Field label="Suffix" htmlFor={`${id}-suffix`}><TextField id={`${id}-suffix`} aria-label={`${title}: suffix`} value={value.suffix} onChange={(v) => set('suffix', v)} maxLength={10} width={90} /></Field>
    </FieldRow>
    <Field label="Social Security number that allows work?" hint="Some credits need it. We ask for the number itself only when you print.">
      <Select aria-label={`${title}: identifying number status`} value={value.idKind} onChange={(v) => set('idKind', v as Person['idKind'])} options={dependent ? [...idOptions, { value: 'atin', label: 'An adoption taxpayer identification number' }] : idOptions} width="100%" />
    </Field>
    <Checkbox label="Legally blind (it raises the standard deduction)" checked={value.blind} onChange={(v) => set('blind', v)} />
    <Checkbox label="Permanently and totally disabled" checked={value.disabled} onChange={(v) => set('disabled', v)} />
    <details><summary>More about this person</summary><Field label="Date of death, if applicable"><DateField aria-label={`${title}: date of death`} value={value.deathDate} onChange={(v) => set('deathDate', v)} /></Field></details>
  </fieldset>;
}

/** People are household facts; dependent residence and student answers belong to the selected year. */
export function PeopleEditor({ people, profile, year, onPeople, onProfile }: { people: People; profile: Profile; year: number; onPeople(p: People): void; onProfile(p: Profile): void }) {
  const patchDependent = (i: number, p: Partial<Dependent>) => onPeople({ ...people, dependents: (people.dependents ?? []).map((d, j) => i === j ? { ...d, ...p } : d) });
  const patchYear = (person: string, p: Partial<DependentYear>) => {
    const all = profile.dependents ?? [];
    const row = { ...newDependentYear(person), ...all.find((d) => d.person === person), ...p };
    onProfile({ ...profile, dependents: [...all.filter((d) => d.person !== person), row] });
  };
  return <div className="sxt-household-fields">
    <PersonFields title="You" value={{ ...newPerson(), ...people.taxpayer }} onChange={(taxpayer) => onPeople({ ...people, taxpayer })} />
    <Checkbox label={`Are you married on December 31, ${year}?`} checked={profile.married === true} onChange={(married) => {
      onProfile({ ...profile, married, filingStatus: married ? 'mfj' : 'single' });
      onPeople({ ...people, spouse: married ? people.spouse ?? newPerson() : people.spouse });
    }} />
    <p className="sxt-muted">Answer yes also if your spouse died during the year.</p>
    {profile.married && <PersonFields title="Your spouse" value={{ ...newPerson(), ...people.spouse }} onChange={(spouse) => onPeople({ ...people, spouse })} />}
    <h3>Did anyone else live with you or depend on you in {year}?</h3>
    {(people.dependents ?? []).map((d, i) => {
      const dy = { ...newDependentYear(d.id), ...(profile.dependents ?? []).find((row) => row.person === d.id) };
      return <div className="sxt-dependent-card" key={d.id}>
        <PersonFields title={`Dependent ${i + 1}`} value={{ ...newPerson(), ...d }} dependent onChange={(p) => patchDependent(i, p)} />
        <FieldRow>
          <Field label="Relationship to you"><Select aria-label={`Dependent ${i + 1}: relationship`} value={d.relationship} onChange={(v) => patchDependent(i, { relationship: v as Relationship })} options={[{ value: '', label: 'Choose a relationship' }, ...relationships.map((r) => ({ value: r, label: r === 'none' ? 'Unrelated person' : words(r) }))]} /></Field>
          <Field label="Citizenship or residence"><Select aria-label={`Dependent ${i + 1}: citizenship`} value={d.citizenship} onChange={(v) => patchDependent(i, { citizenship: v as Dependent['citizenship'] })} options={[{ value: '', label: 'Choose' }, { value: 'usCitizen', label: 'U.S. citizen or national' }, { value: 'usResident', label: 'U.S. resident' }, { value: 'canadaMexico', label: 'Resident of Canada or Mexico' }, { value: 'other', label: 'Other' }]} /></Field>
        </FieldRow>
        <Field label={`Months lived with you in ${year}`}><NumberField aria-label={`Dependent ${i + 1}: months lived with you`} value={dy.monthsLivedWithYou} min={0} max={12} nullable={false} onChange={(v) => patchYear(d.id, { monthsLivedWithYou: v ?? 0 })} /></Field>
        <Checkbox label="Lived in the U.S. for more than half the year" checked={dy.livedInUs} onChange={(v) => patchYear(d.id, { livedInUs: v })} />
        <Checkbox label="Full-time student during at least 5 months of the year" checked={dy.student} onChange={(v) => patchYear(d.id, { student: v })} />
        <Checkbox label="Paid more than half of their own support" checked={dy.providedOwnSupport} onChange={(v) => patchYear(d.id, { providedOwnSupport: v })} />
        <Checkbox label="Do not claim this person this year" checked={dy.notClaimed} onChange={(v) => patchYear(d.id, { notClaimed: v })} />
        <Button label="Remove this dependent" variant="link" onClick={() => { onPeople({ ...people, dependents: people.dependents.filter((_, j) => i !== j) }); onProfile({ ...profile, dependents: (profile.dependents ?? []).filter((row) => row.person !== d.id) }); }} />
      </div>;
    })}
    <Button label="Add a dependent" onClick={() => { const id = newEntryId(); onPeople({ ...people, dependents: [...(people.dependents ?? []), { ...newPerson(), id, relationship: '', citizenship: '' }] }); onProfile({ ...profile, dependents: [...(profile.dependents ?? []), newDependentYear(id)] }); }} disabled={(people.dependents ?? []).length >= 30} />
    <Checkbox label="Can someone else claim you as a dependent?" checked={profile.you?.canBeClaimed ?? false} onChange={(v) => onProfile({ ...profile, you: { ...profile.you, canBeClaimed: v } })} />
    {profile.married && <Checkbox label="Can someone else claim your spouse as a dependent?" checked={profile.spouse?.canBeClaimed ?? false} onChange={(v) => onProfile({ ...profile, spouse: { ...profile.spouse, canBeClaimed: v } })} />}
    <Field label="Which state do you live in?" hint="It picks the IRS mailing address. Your state return is separate: SerieX doesn't prepare it."><Select aria-label="State where you live" value={profile.address?.state ?? ''} onChange={(v) => onProfile({ ...profile, address: { ...newProfile().address, ...profile.address, state: v } })} options={[{ value: '', label: 'Choose a state' }, ...states.map((s) => ({ value: s, label: s }))]} /></Field>
  </div>;
}

export function FilingStatusEditor({ people, profile, onChange }: { people: People; profile: Profile; onChange(p: Profile): void }) {
  const eligibleHead = profile.paidOverHalfHomeCost === true && !!profile.qualifyingPerson && (!profile.married || profile.livedApartLast6Months);
  const choices = profile.married ? [{ value: 'mfj', label: 'Married filing jointly' }, { value: 'mfs', label: 'Married filing separately' }] : [{ value: 'single', label: 'Single' }];
  if (eligibleHead || profile.filingStatus === 'hoh') choices.push({ value: 'hoh', label: 'Head of household' });
  if (people.spouse?.deathDate && !profile.married) choices.push({ value: 'qss', label: 'Qualifying surviving spouse' });
  return <div className="sxt-household-fields"><Field label="How will you file?"><Select aria-label="Filing status" value={profile.filingStatus} onChange={(v) => onChange({ ...profile, filingStatus: v as Profile['filingStatus'] })} options={choices} width="100%" /></Field>
    {profile.married && <p>Most married couples pay less filing jointly. SerieX also works out filing separately and tells you if it is better.</p>}
    <details><summary>Help me choose</summary>
      {profile.married && <Checkbox label="We lived apart for the last 6 months of the year" checked={profile.livedApartLast6Months} onChange={(v) => onChange({ ...profile, livedApartLast6Months: v })} />}
      <Checkbox label="I paid more than half the cost of keeping up the home" checked={profile.paidOverHalfHomeCost === true} onChange={(v) => onChange({ ...profile, paidOverHalfHomeCost: v })} />
      <Field label="Qualifying person who lived there"><Select aria-label="Qualifying person for filing status" value={profile.qualifyingPerson} onChange={(v) => onChange({ ...profile, qualifyingPerson: v })} options={[{ value: '', label: 'No qualifying person' }, ...(people.dependents ?? []).map((d) => ({ value: d.id, label: `${d.firstName} ${d.lastName}`.trim() || 'Dependent' }))]} /></Field>
      <p>A qualifying child or relative, home costs, and where you lived determine whether head of household is allowed. Review these facts in Details before printing.</p>
    </details>
  </div>;
}

/** Eight core prior-year facts, with amounts stored in cents like all entry data. */
export function PriorNumbersEditor({ value, onChange, married = false, year }: { value: Prior; onChange(p: Prior): void; married?: boolean; year?: number }) {
  const p = { ...newPrior(), ...value };
  const amount = (key: keyof Prior, label: string, loss = false) => <Field key={key} label={label}><MoneyField aria-label={label} value={Number(p[key] ?? 0) / 100} onChange={(v) => onChange({ ...p, [key]: Math.round((v ?? 0) * 100) })} min={loss ? undefined : 0} /></Field>;
  return <div className="sxt-household-fields"><p>Copy the amounts from your {year ? `${year} ` : ''}return. Leave amounts you do not have blank, then check them before filing.</p>
    {amount('agi', 'Adjusted gross income')}{amount('totalTax', 'Total tax')}
    <Field label="Did that return cover all 12 months?"><Select aria-label="Prior return covered all12 months" value={p.fullYearReturn === null ? '' : p.fullYearReturn ? 'yes' : 'no'} onChange={(v) => onChange({ ...p, fullYearReturn: v === '' ? null : v === 'yes' })} options={[{ value: '', label: 'Not answered yet' }, { value: 'yes', label: 'Yes' }, { value: 'no', label: 'No' }]} /></Field>
    {amount('shortTermLossCarryover', 'Short-term capital loss carried over (enter a loss with a minus sign)', true)}
    {amount('longTermLossCarryover', 'Long-term capital loss carried over (enter a loss with a minus sign)', true)}
    <Checkbox label="You itemized on that return" checked={p.itemized === true} onChange={(v) => onChange({ ...p, itemized: v })} />
    {p.itemized && <>{amount('itemizedTotal', 'Itemized deductions on that return')}{amount('standardDeduction', 'Standard deduction that would have applied')}{amount('stateIncomeTaxDeducted', 'State income tax deducted')}{amount('saltBeforeLimit', 'State and local taxes before the limit')}{amount('saltAfterLimit', 'State and local taxes after the limit')}</>}
    <fieldset className="sxt-person-fields"><legend>Charitable gifts carried over</legend><p>Keep each original year and kind separate. They can have different limits and expiration dates.</p>
      {(p.charityCarryovers ?? []).map((row, index) => <div className="sxt-household-fields" key={index}><FieldRow>
        <Field label="Original gift year"><NumberField aria-label={`Carryover ${index + 1}: original year`} value={row.fromYear} min={1900} max={year ?? new Date().getFullYear() - 1} nullable={false} onChange={(v) => onChange({ ...p, charityCarryovers: p.charityCarryovers.map((r, i) => index === i ? { ...r, fromYear: v ?? 0 } : r) })} /></Field>
        <Field label="Kind of gift"><Select aria-label={`Carryover ${index + 1}: kind`} value={row.kind} options={[{ value: 'cash', label: 'Cash' }, { value: 'capitalGainProperty', label: 'Long-term gain property' }, { value: 'otherProperty', label: 'Other property' }]} onChange={(v) => onChange({ ...p, charityCarryovers: p.charityCarryovers.map((r, i) => index === i ? { ...r, kind: v as typeof row.kind } : r) })} /></Field>
      </FieldRow><Field label="Kind of charity"><Select aria-label={`Carryover ${index + 1}: charity`} value={row.charityType} options={[{ value: 'public', label: 'Public charity' }, { value: 'other', label: 'Other charity' }]} onChange={(v) => onChange({ ...p, charityCarryovers: p.charityCarryovers.map((r, i) => index === i ? { ...r, charityType: v as typeof row.charityType } : r) })} /></Field>
      <Field label="Amount carried over"><MoneyField aria-label={`Carryover ${index + 1}: amount`} min={0} value={row.amount / 100} onChange={(v) => onChange({ ...p, charityCarryovers: p.charityCarryovers.map((r, i) => index === i ? { ...r, amount: Math.round((v ?? 0) * 100) } : r) })} /></Field><Button label="Remove this carryover" variant="link" onClick={() => onChange({ ...p, charityCarryovers: p.charityCarryovers.filter((_, i) => i !== index) })} /></div>)}
      <Button label="Add a gift carried over" onClick={() => onChange({ ...p, charityCarryovers: [...(p.charityCarryovers ?? []), { fromYear: year ?? new Date().getFullYear() - 1, kind: 'cash', charityType: 'public', amount: 0 }] })} />
    </fieldset>
    {['taxpayer', ...(married ? ['spouse'] : [])].map((person) => <Field key={person} label={`After-tax money in traditional retirement accounts · ${person === 'spouse' ? 'your spouse' : 'you'}`} hint="Form 8606 line14. This is the amount already taxed, not the account balance."><MoneyField aria-label={`After-tax retirement money: ${person}`} min={0} value={(p.iraBasis ?? []).find((r) => r.person === person)?.traditional ? (p.iraBasis.find((r) => r.person === person)!.traditional / 100) : 0} onChange={(v) => { const row = (p.iraBasis ?? []).find((r) => r.person === person) ?? { person, traditional: 0, rothContributions: 0, rothConversions: 0 }; onChange({ ...p, iraBasis: [...(p.iraBasis ?? []).filter((r) => r.person !== person), { ...row, traditional: Math.round((v ?? 0) * 100) }] }); }} /></Field>)}
  </div>;
}

import { useState } from 'react';
import { useSection, saveSection, invalidateAll } from '@/api/hooks';
import { savePrintFile } from '@/api/engineHooks';
import type { Identity, PersonId } from '@/api/model';
import type { IdentityAsk, PrintFile, VoucherChoice } from '@/api/engine';
import { Button } from '@/components';

/** Sensitive fields live only in this mounted dialog and in /print/save request bodies. */
export default function IdentityDialog({ year, rows, files, vouchers, onDone }: {
  year: number;
  rows: IdentityAsk[];
  files: PrintFile[];
  vouchers?: VoucherChoice;
  onDone: (names: string[] | null) => void;
}) {
  const profile = useSection(year, 'profile');
  const [values, setValues] = useState<Record<string, string>>({});
  const [remember, setRemember] = useState(false);
  const [useRemembered, setUseRemembered] = useState(false);
  const [blankConfirmed, setBlankConfirmed] = useState(false);
  const [occupation, setOccupation] = useState<Record<string, string>>({});
  const [accountType, setAccountType] = useState<'checking' | 'savings'>('checking');
  const [deposit, setDeposit] = useState(false);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');
  const [savedNames, setSavedNames] = useState<string[]>([]);
  const remembered = rows.some((r) => !!r.remembered);
  const missingRemembered = rows.filter((r) => r.kind === 'ssn' && !r.remembered);
  const canDeposit = rows.some((r) => r.kind === 'bank');
  const set = (key: string, value: string) => setValues((old) => ({ ...old, [key]: value }));
  const clear = () => { setValues({}); setOccupation({}); setError(''); };
  const close = () => { clear(); onDone(savedNames.length ? savedNames : null); };

  const save = async () => {
    if (!blankConfirmed && (useRemembered ? missingRemembered.length > 0 : rows.some((r) => r.kind === 'ssn' && !values[r.key]?.trim()))) {
      setError('Confirm that any blank Social Security number will be written by hand on the printed form.');
      return;
    }
    setError(''); setBusy(true);
    const names = [...savedNames];
    try {
      if (profile.data?.data && Object.keys(occupation).length) {
        const p = profile.data;
        const data = p.data!;
        await saveSection(year, 'profile', p.rev, { ...data,
          you: { ...data.you, occupation: occupation.taxpayer ?? data.you?.occupation ?? '' },
          spouse: { ...data.spouse, occupation: occupation.spouse ?? data.spouse?.occupation ?? '' },
        });
        await invalidateAll();
      }
      let identity: Identity | undefined;
      if (!useRemembered) {
        const people = rows.filter((r) => r.key.startsWith('ssn:')).map((r) => ({
          person: r.person as PersonId, ssn: values[r.key] ?? '', ipPin: values[`ipPin:${r.person}`] ?? '',
        }));
        identity = { people, formerSpouseSsn: values.formerSpouse ?? '', mortgagePayeeSsn: values.mortgagePayee ?? '',
          alimony: rows.filter((r) => r.key.startsWith('alimony:')).map((r) => ({ id: r.key.slice(8), ssn: values[r.key] ?? '' })),
          careProviders: rows.filter((r) => r.key.startsWith('careProvider:')).map((r) => ({ id: r.key.slice(13), ssn: values[r.key] ?? '' })),
          refund: { routingNumber: deposit ? values.routing ?? '' : '', accountNumber: deposit ? values.account ?? '' : '', accountType: deposit ? accountType : '' },
        };
      }
      for (const file of files) {
        if (names.includes(file.fileName)) continue;
        const saved = await savePrintFile(year, { file: file.id, copy: 'final', identity, remember: useRemembered || remember, vouchers }, file.fileName);
        names.push(saved.fileName);
        setSavedNames([...names]);
      }
      clear();
      onDone(names);
    } catch (e) {
      setError((e as Error).message);
    } finally { setBusy(false); }
  };

  return <form className="sxt-print-dialog" autoComplete="off" onSubmit={(e) => { e.preventDefault(); void save(); }}>
    <p>These go only on the printed forms. They aren't needed for planning, and nothing is sent anywhere.</p>
    {error && <div className="sxt-error" role="alert">{error}</div>}
    {savedNames.length > 0 && <p role="status">Saved {savedNames.length} file{savedNames.length === 1 ? '' : 's'}. You can retry the remaining files.</p>}
    {remembered && <label className="sxt-print-check"><input type="checkbox" checked={useRemembered} disabled={busy} onChange={(e) => { setUseRemembered(e.target.checked); setValues({}); }} />Use the numbers remembered on this computer</label>}
    {useRemembered ? <><div className="sxt-print-identity-rows">{rows.filter((r) => r.remembered).map((r) => <div key={r.key}><b>{r.label}</b><span>{r.remembered}</span></div>)}</div>{missingRemembered.length > 0 && <p>Numbers are not remembered for: {missingRemembered.map((r) => r.label).join(', ')}. Turn off “Use the numbers remembered on this computer” to type every number, or write these numbers by hand.</p>}</> : <>
      <div className="sxt-print-identity-rows">{rows.filter((r) => r.kind === 'ssn').map((r) => <div key={r.key}>
        <label>{r.label}<small>{r.forms.join(' · ')}</small><input aria-label={`${r.label} Social Security number`} type="text" inputMode="numeric" maxLength={11} autoComplete="off" spellCheck={false} value={values[r.key] ?? ''} placeholder="___-__-____" onChange={(e) => set(r.key, e.target.value)} disabled={busy} /></label>
        {r.person && ['taxpayer', 'spouse'].includes(r.person) && <label>Occupation<input value={occupation[r.person] ?? (r.person === 'taxpayer' ? profile.data?.data?.you?.occupation : profile.data?.data?.spouse?.occupation) ?? ''} onChange={(e) => setOccupation((old) => ({ ...old, [r.person!]: e.target.value }))} disabled={busy} /></label>}
      </div>)}</div>
      <p>Leave a number blank to write it by hand on the printed form.</p>
      <fieldset><legend>Identity Protection PIN (personal identification number), only if the IRS sent you one</legend>
        {rows.filter((r) => r.kind === 'ipPin').map((r) => <label className="sxt-print-field" key={r.key}>{r.label}<input aria-label={`${r.label} Identity Protection PIN`} type="password" inputMode="numeric" maxLength={6} value={values[r.key] ?? ''} autoComplete="new-password" onChange={(e) => set(r.key, e.target.value)} disabled={busy} /></label>)}
      </fieldset>
      {canDeposit && <fieldset><legend>Refund by direct deposit (optional)</legend>
        <label className="sxt-print-check"><input type="checkbox" checked={deposit} onChange={(e) => setDeposit(e.target.checked)} disabled={busy} />Print bank information</label>
        {deposit && <div className="sxt-print-fieldgrid"><label>Routing number<input inputMode="numeric" maxLength={9} autoComplete="off" value={values.routing ?? ''} onChange={(e) => set('routing', e.target.value)} disabled={busy} /></label><label>Account number<input autoComplete="off" maxLength={17} value={values.account ?? ''} onChange={(e) => set('account', e.target.value)} disabled={busy} /></label><label>Account type<select value={accountType} onChange={(e) => setAccountType(e.target.value as 'checking' | 'savings')} disabled={busy}><option value="checking">Checking</option><option value="savings">Savings</option></select></label></div>}
      </fieldset>}
      <label className="sxt-print-check"><input type="checkbox" checked={remember} onChange={(e) => setRemember(e.target.checked)} disabled={busy} />Remember these on this computer (stored encrypted, never inside the household file or its backups)</label>
    </>}
    <label className="sxt-print-check"><input type="checkbox" checked={blankConfirmed} onChange={(e) => setBlankConfirmed(e.target.checked)} disabled={busy} />I will write any blank Social Security numbers by hand.</label>
    <p>You are responsible for the return you file. Check every page before you sign.</p>
    <div className="sx-dlg-buttons"><Button label="Cancel" onClick={close} disabled={busy} /><Button type="submit" variant="primary" label="Save final copy" busy={busy} /></div>
  </form>;
}

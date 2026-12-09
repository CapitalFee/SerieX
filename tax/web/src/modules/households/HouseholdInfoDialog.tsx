// Household information: rename a household and see its file (years, size, dates), with the other
// file actions one click away (back up now, make a copy, delete).
import { useEffect, useRef, useState } from 'react';
import { renameHousehold, queryClient, useHouseholdSummary } from '@/api/hooks';
import { Button, EmptyState, ErrorBanner, Field, FormErrorsProvider, Spinner, TextField, confirmBox, toast, useFormErrors } from '@/components';
import { fmtBytes, fmtDateTimeWords } from '@/util/format';
import { useWindow } from '@/windows/WindowContext';
import { yearKindWords } from '@/state/taxYears';
import { householdChanged, renameRecentHousehold, useSession } from '@/state/session';
import { backUpNow, deleteHouseholdFile, makeCopy } from './actions';
import { showFormError } from './formError';

export interface HouseholdInfoDialogProps {
  hid: string;
}

export default function HouseholdInfoDialog({ hid }: HouseholdInfoDialogProps) {
  const win = useWindow();
  const summary = useHouseholdSummary(hid);
  const h = summary.data;
  const [name, setName] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);
  const fe = useFormErrors();
  const nameRef = useRef<HTMLInputElement>(null);
  const value = name ?? h?.name ?? '';
  const dirty = !!h && name !== null && name.trim() !== h.name;
  const dirtyRef = useRef(false);
  dirtyRef.current = dirty;

  useEffect(() => {
    if (h && name === null) {
      nameRef.current?.focus();
      nameRef.current?.select();
    }
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [h?.id]);
  useEffect(() => {
    win.setDirty(dirty);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [dirty]);
  useEffect(() => {
    win.setBeforeClose(async () => !dirtyRef.current || confirmBox('The new name is not saved. Close anyway?', 'Household information'));
    return () => win.setBeforeClose(null);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);

  const save = async () => {
    if (!h) return;
    fe.clearAll();
    const n = value.trim();
    if (!n) {
      fe.setErrors({ name: 'Enter a name for the household.' });
      nameRef.current?.focus();
      return;
    }
    if (n === h.name) {
      await win.close(true);
      return;
    }
    setBusy(true);
    try {
      const saved = await renameHousehold(hid, n);
      renameRecentHousehold(hid, saved.name);
      await queryClient.invalidateQueries({ queryKey: ['households'] });
      await queryClient.invalidateQueries({ queryKey: ['household', hid] });
      if (useSession.getState().householdId === hid) await householdChanged();
      toast(`The household is now called "${saved.name}".`, { kind: 'success' });
      win.setDirty(false);
      await win.close(true);
    } catch (e) {
      setBusy(false);
      showFormError(fe, e, ['name']);
    }
  };

  const years = [...(h?.years ?? [])].sort((a, b) => b.year - a.year);
  return (
    <form
      className="sxt-dlg"
      onSubmit={(e) => {
        e.preventDefault();
        void save();
      }}
    >
      <FormErrorsProvider value={fe}>
        <div className="sxt-dlg-body">
          {summary.isLoading ? (
            <Spinner center label="Loading the household..." />
          ) : summary.error || !h ? (
            <EmptyState compact title="The household could not be read" message={(summary.error as Error | null)?.message} />
          ) : (
            <>
              <ErrorBanner message={fe.message} />
              <Field label="Household name">
                <TextField ref={nameRef} name="name" value={value} onChange={setName} width={340} maxLength={100} aria-label="Household name" />
              </Field>
              <dl className="sxt-kv">
                <dt>Tax years</dt>
                <dd>
                  {years.length ? (
                    <ul className="sxt-plainlist">
                      {years.map((y) => (
                        <li key={y.year}>
                          <b>{y.year}</b> · {yearKindWords(y)}
                        </li>
                      ))}
                    </ul>
                  ) : (
                    'None yet'
                  )}
                </dd>
                <dt>File</dt>
                <dd>
                  {h.id}.sxt, {fmtBytes(h.sizeBytes)}
                </dd>
                <dt>Started</dt>
                <dd>{fmtDateTimeWords(h.createdAt)}</dd>
                <dt>Last changed</dt>
                <dd>{fmtDateTimeWords(h.updatedAt)}</dd>
              </dl>
            </>
          )}
        </div>
        <div className="sxt-dlg-foot">
          {h && (
            <span className="sxt-grow sxt-dlg-links">
              <button type="button" className="sx-linkbtn" onClick={() => void backUpNow(h.id, h.name)}>
                Back up now...
              </button>
              <button
                type="button"
                className="sx-linkbtn"
                onClick={() =>
                  void win.close().then((ok) => {
                    if (ok) void makeCopy(h);
                  })
                }
              >
                Make a copy...
              </button>
              <button
                type="button"
                className="sx-linkbtn sxt-danger-link"
                onClick={() =>
                  void win.close().then((ok) => {
                    if (ok) void deleteHouseholdFile(h);
                  })
                }
              >
                Delete...
              </button>
            </span>
          )}
          {!h && <span className="sxt-grow" />}
          <Button type="submit" variant="primary" label="Save" busy={busy} disabled={!h} />
          <Button label="Cancel" onClick={() => void win.close()} disabled={busy} />
        </div>
      </FormErrorsProvider>
    </form>
  );
}

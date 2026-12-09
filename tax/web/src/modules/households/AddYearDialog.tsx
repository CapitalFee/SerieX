// Add a year to a household (the open one or any household of the start screen). The new year starts
// empty; "Start next year from this year" (copying what stays the same) is added later.
import { useEffect, useMemo, useState } from 'react';
import type { YearKind } from '@/api/types';
import { api } from '@/api/client';
import type { NextYearResult } from '@/api/engine';
import { addYear, queryClient, useAppInfo, useHouseholdSummary } from '@/api/hooks';
import { Button, Checkbox, EmptyState, ErrorBanner, Field, FormErrorsProvider, NumberField, Select, Spinner, toast, useFormErrors } from '@/components';
import { useWindow } from '@/windows/WindowContext';
import { KNOWN_TAX_YEARS, MAIN_TAX_YEAR, defaultYearKind, yearPhrase, yearTitle } from '@/state/taxYears';
import { householdChanged, openYear, useSession } from '@/state/session';
import { KindChoice, YearChoice } from './YearChoice';
import { showFormError } from './formError';
import './householdFields.css';

export interface AddYearDialogProps {
  /** The household to add the year to. */
  hid: string;
  /** Start the next year from this year rather than adding an empty year. */
  fromYear?: number;
}

const capitalize = (s: string) => s.charAt(0).toUpperCase() + s.slice(1);

export default function AddYearDialog({ hid, fromYear }: AddYearDialogProps) {
  const win = useWindow();
  const info = useAppInfo();
  const summary = useHouseholdSummary(hid);
  const supported = info.data?.taxYears?.length ? info.data.taxYears : KNOWN_TAX_YEARS;
  const have = useMemo(() => new Map((summary.data?.years ?? []).map((y) => [y.year, `Already in this household (${yearTitle(y.year, y.kind)}).`])), [summary.data]);
  const free = supported.filter((y) => !have.has(y));
  const [year, setYear] = useState<number | null>(null);
  const [kind, setKind] = useState<YearKind>('return');
  const [busy, setBusy] = useState(false);
  const [copy, setCopy] = useState(fromYear !== undefined);
  const [raisePercent, setRaisePercent] = useState(3);
  const [blank, setBlank] = useState(false);
  const [copyPlan, setCopyPlan] = useState(false);
  const previous = summary.data?.years.find((y) => y.year === (year ?? 0) - 1 && y.kind !== 'prior');
  const fe = useFormErrors();

  // First free year: the main year when it is free, else the newest free year.
  useEffect(() => {
    if (!summary.data || (year !== null && free.includes(year))) return;
    const pick = fromYear && free.includes(fromYear + 1) ? fromYear + 1 : free.includes(MAIN_TAX_YEAR) ? MAIN_TAX_YEAR : [...free].sort((a, b) => b - a)[0] ?? null;
    setYear(pick);
    if (pick) setKind(defaultYearKind(pick));
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [summary.data, free.join(',')]);

  const name = summary.data?.name ?? '';
  const submit = async () => {
    if (!year) return;
    fe.clearAll();
    setBusy(true);
    try {
      let result: NextYearResult | undefined;
      if (copy && previous && kind !== 'prior') result = await api.for(hid).post<NextYearResult>(`/y/${previous.year}/next-year`, { raisePercent, blank, copyPlan });
      else await addYear(year, kind, hid);
      // closed before the lists are read again, so the dialog never shows the next free year
      await win.close(true);
      await queryClient.invalidateQueries({ queryKey: ['households'] });
      await queryClient.invalidateQueries({ queryKey: ['household', hid] });
      const isOpen = useSession.getState().householdId === hid;
      if (isOpen) {
        await householdChanged();
        openYear(year);
      } else toast(`${capitalize(yearPhrase(year, kind))} was added to "${name}".`, { kind: 'success' });
      if (result?.notes.length) toast(result.notes.join(' '), { kind: 'info' });
    } catch (e) {
      setBusy(false);
      // the year may have been added meanwhile (another window): read the household's years again
      void queryClient.invalidateQueries({ queryKey: ['household', hid] });
      showFormError(fe, e);
    }
  };

  return (
    <form
      className="sxt-dlg"
      onSubmit={(e) => {
        e.preventDefault();
        void submit();
      }}
    >
      <FormErrorsProvider value={fe}>
        <div className="sxt-dlg-body">
          {summary.isLoading ? (
            <Spinner center label="Loading the household..." />
          ) : summary.error ? (
            <EmptyState compact title="The household could not be read" message={(summary.error as Error).message} />
          ) : (
            <>
              <p className="sxt-intro">
                Add another tax year to <b>{name}</b>. You can start empty or carry the previous year's facts forward.
              </p>
              <ErrorBanner message={fe.message} />
              {free.length === 0 ? (
                <div className="sxt-note">This household already has every year this version supports ({supported.join(', ')}).</div>
              ) : (
                year !== null && (
                  <>
                    <div className="sxt-section-title">Tax year</div>
                    <YearChoice
                      name="year"
                      years={supported}
                      value={year}
                      taken={have}
                      onChange={(y) => {
                        setYear(y);
                        setKind(defaultYearKind(y));
                      }}
                    />
                    <div className="sxt-section-title">What is {year} for?</div>
                    <KindChoice name="kind" year={year} value={kind} onChange={setKind} allowPrior />
                    {previous && kind !== 'prior' && <div className="sxt-household-fields" style={{ marginTop: 18 }}>
                      <Checkbox label={`Start ${year} from ${previous.year}`} checked={copy} onChange={setCopy} />
                      {copy && <>
                        <p>{year} will be set up from {previous.year}. Nothing in {previous.year} changes. People, filing status, carryovers figured from the return, expected papers, and last year's tax and income are copied.</p>
                        <Field label="How should amounts start?"><Select aria-label="How next year amounts start" value={blank ? 'blank' : 'estimate'} onChange={(v) => setBlank(v === 'blank')} options={[{ value: 'estimate', label: `Use ${previous.year} amounts as estimates` }, { value: 'blank', label: 'Expect the same papers without amounts' }]} width="100%" /></Field>
                        {!blank && <Field label="Raise copied document amounts by percent"><NumberField aria-label="Raise copied amounts by percent" value={raisePercent} onChange={(v) => setRaisePercent(v ?? 0)} min={-50} max={50} nullable={false} /></Field>}
                        <Checkbox label="Copy ongoing moves of the chosen plan" checked={copyPlan} onChange={setCopyPlan} />
                        <p className="sxt-muted">Copied amounts are estimates. Replace or confirm them before printing a final return. A planning-only year has no forms for filing.</p>
                      </>}
                    </div>}
                  </>
                )
              )}
            </>
          )}
        </div>
        <div className="sxt-dlg-foot">
          <span className="sxt-grow" />
          <Button type="submit" variant="primary" label={year ? copy && previous ? `Start ${year} from ${previous.year}` : `Add ${year}` : 'Add the year'} busy={busy} disabled={!year || !free.length} />
          <Button label="Cancel" onClick={() => void win.close()} disabled={busy} />
        </div>
      </FormErrorsProvider>
    </form>
  );
}

// Choosing a tax year and what it is for (New household, Add a year): one card per supported year
// with what that year means today, and "Prepare the return" or "Plan only" (Add a year also offers
// "Last year's numbers only" for the year before the main year).
import type { YearKind } from '@/api/types';
import { MAIN_TAX_YEAR, taxYearFacts, yearTitle } from '@/state/taxYears';

/** One line about what a year is for today. */
export function yearPurpose(year: number): string {
  const f = taxYearFacts(year);
  if (!f) return 'This version of the screens does not know this year yet.';
  if (f.planningOnly) return 'Planning only. The IRS hasn’t published the amounts or forms yet, so estimates are used.';
  if (f.formsWord === 'IRS draft forms') return 'The main year: prepare your return and plan. The forms are IRS drafts until the final forms come out.';
  return 'Final amounts and final IRS forms.';
}

export function YearChoice(props: {
  years: number[];
  value: number;
  onChange(year: number): void;
  /** Years that cannot be chosen (already in the household), with the reason shown. */
  taken?: Map<number, string>;
  name: string;
}) {
  return (
    <div className="sxt-choice-list" role="radiogroup" aria-label="Tax year">
      {props.years.map((y) => {
        const taken = props.taken?.get(y);
        const on = y === props.value;
        return (
          <label key={y} className={`sxt-choice${on ? ' sxt-on' : ''}${taken ? ' sxt-disabled' : ''}`} data-year-choice={y}>
            <input type="radio" name={props.name} checked={on} disabled={!!taken} onChange={() => props.onChange(y)} />
            <span className="sxt-choice-text">
              <b>{y}</b>
              <span>{taken ?? yearPurpose(y)}</span>
            </span>
          </label>
        );
      })}
    </div>
  );
}

/** True for a year that can hold last year's numbers only: a year before the main year whose forms are final. */
export function canBePrior(year: number): boolean {
  const f = taxYearFacts(year);
  return !!f && !f.planningOnly && year < MAIN_TAX_YEAR;
}

export function KindChoice(props: {
  year: number;
  value: YearKind;
  onChange(kind: YearKind): void;
  name: string;
  /** Offer "Last year's numbers only" for a year before the main year (Add a year). */
  allowPrior?: boolean;
}) {
  const planningOnly = !!taxYearFacts(props.year)?.planningOnly;
  const options: { kind: YearKind; label: string; text: string }[] = [
    { kind: 'return', label: 'Prepare the return', text: 'Enter the real numbers, check them and print the IRS forms. You can plan in this year too.' },
    { kind: 'planning', label: 'Plan only', text: 'Try numbers and ways to save. Nothing is printed for filing.' },
  ];
  if (props.allowPrior && canBePrior(props.year)) {
    options.push({
      kind: 'prior',
      label: 'Last year’s numbers only',
      text: `Your ${props.year} return was filed elsewhere. Eight numbers from it help with ${props.year + 1}: carryovers and the estimated tax that avoids a penalty.`,
    });
  }
  return (
    <div className={`sxt-choice-list${options.length > 2 ? '' : ' sxt-choice-row'}`} role="radiogroup" aria-label={`What ${props.year} is for`}>
      {options.map((o) => {
        const disabled = o.kind === 'return' && planningOnly;
        const on = props.value === o.kind;
        return (
          <label key={o.kind} className={`sxt-choice${on ? ' sxt-on' : ''}${disabled ? ' sxt-disabled' : ''}`} data-kind-choice={o.kind}>
            <input type="radio" name={props.name} checked={on} disabled={disabled} onChange={() => props.onChange(o.kind)} />
            <span className="sxt-choice-text">
              <b>{o.label}</b>
              <span>{disabled ? `There are no ${props.year} forms yet, so ${yearTitle(props.year, 'planning')} is the only choice.` : o.text}</span>
            </span>
          </label>
        );
      })}
    </div>
  );
}

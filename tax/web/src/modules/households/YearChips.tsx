// The tax years of a household as small chips: "2025 last year", "2026", "2027 planning".
import type { HouseholdYearRef } from '@/api/types';
import { yearTitle } from '@/state/taxYears';

export function YearChips({ years }: { years: HouseholdYearRef[] }) {
  const list = [...years].sort((a, b) => a.year - b.year);
  if (!list.length) return <span className="sxt-muted">No years</span>;
  return (
    <span className="sxt-yearchips">
      {list.map((y) => (
        <span
          key={y.year}
          className={`sxt-yearchip${y.kind === 'planning' ? ' sxt-yearchip-plan' : y.kind === 'prior' ? ' sxt-yearchip-prior' : ''}`}
          title={yearTitle(y.year, y.kind)}
          data-year-chip={y.year}
        >
          {y.year}
          {y.kind === 'planning' && <span> planning</span>}
          {y.kind === 'prior' && <span> last year</span>}
        </span>
      ))}
    </span>
  );
}

// What SerieX Tax knows about each tax year it supports: where the tax amounts come from, which IRS
// forms are used and when that was last checked. Shown in the footer of every year workspace, the
// year switcher, Home and the Tax tables and sources window. Facts checked on Nov 1, 2026 against the
// sources listed with each year (research/tax/rates.md section 0, research/tax/planning.md and the
// final screen design, section 3.9).
import type { YearBundle, YearKind } from '@/api/types';

export interface TaxSource {
  label: string;
  url: string;
}

export interface TaxYearFacts {
  year: number;
  /** The year's forms in a few words, for the year switcher ("final IRS forms", "IRS draft forms"...). */
  formsWord: string;
  /** Where the year's amounts come from, footer wording. */
  amounts: string;
  /** final: published by the IRS; estimate: SerieX Tax estimates until the IRS publishes them. */
  amountsStatus: 'final' | 'estimate';
  /** The year's forms, footer wording. */
  forms: string;
  /** Where the amounts come from, as a value on its own (Tax tables and sources). */
  amountsLabel: string;
  /** The forms, as a value on its own (Tax tables and sources). */
  formsLabel: string;
  /** Date the amounts and forms were last checked against the IRS. */
  checked: string;
  /** No IRS forms exist for the year yet: it can only be used for planning. */
  planningOnly: boolean;
  /** Short explanation for the Tax tables and sources window. */
  about: string;
  /** One sentence for the year's card on Home. */
  summary: string;
  sources: TaxSource[];
}

const CHECKED = 'Nov 1, 2026';
const IRS_DROP = 'https://www.irs.gov/pub/irs-drop/';
const PL_119_21 = 'https://www.congress.gov/119/plaws/publ21/PLAW-119publ21.htm';

const FACTS: TaxYearFacts[] = [
  {
    year: 2025,
    formsWord: 'final IRS forms',
    amounts: '2025 tax amounts: IRS (Revenue Procedure 2024-40, Notice 2024-80) and Public Law 119-21',
    amountsStatus: 'final',
    forms: 'forms: final IRS forms',
    amountsLabel: 'Final: Revenue Procedure 2024-40, Notice 2024-80 and Revenue Procedure 2024-25, as changed by Public Law 119-21',
    formsLabel: 'Final IRS 2025 forms',
    checked: CHECKED,
    planningOnly: false,
    about:
      'The 2025 amounts are final. They come from IRS Revenue Procedure 2024-40 (tax brackets and most amounts), Notice 2024-80 (retirement plan limits) and Revenue Procedure 2024-25 (health savings account limits), as changed by Public Law 119-21 (the 2025 tax law), and from the final 2025 forms and instructions.',
    summary: 'Final amounts and final IRS forms.',
    sources: [
      { label: 'IRS Revenue Procedure 2024-40 (2025 amounts)', url: `${IRS_DROP}rp-24-40.pdf` },
      { label: 'IRS Notice 2024-80 (2025 retirement plan limits)', url: `${IRS_DROP}n-24-80.pdf` },
      { label: 'IRS Revenue Procedure 2024-25 (2025 health savings account limits)', url: `${IRS_DROP}rp-24-25.pdf` },
      { label: 'Public Law 119-21 (the 2025 tax law)', url: PL_119_21 },
      { label: '2025 Instructions for Form 1040', url: 'https://www.irs.gov/pub/irs-pdf/i1040gi.pdf' },
    ],
  },
  {
    year: 2026,
    formsWord: 'IRS draft forms',
    amounts: '2026 tax amounts published by the IRS (Revenue Procedure 2025-32, Notice 2025-67)',
    amountsStatus: 'final',
    forms: 'forms: IRS drafts',
    amountsLabel: 'Final: Revenue Procedure 2025-32, Notice 2025-67 and Revenue Procedure 2025-19',
    formsLabel: 'IRS drafts (Form 1040 draft of Aug 19, 2026); final forms expected December 2026 or January 2027',
    checked: CHECKED,
    planningOnly: false,
    about:
      'The 2026 amounts are final: IRS Revenue Procedure 2025-32 (tax brackets and most amounts), Notice 2025-67 (retirement plan limits) and Revenue Procedure 2025-19 (health savings account limits). Most 2026 forms are still IRS drafts; the final forms are expected in December 2026 or January 2027. Draft forms are only for checking your numbers, never for filing.',
    summary: 'Final amounts; most forms are still IRS drafts until December or January.',
    sources: [
      { label: 'IRS Revenue Procedure 2025-32 (2026 amounts)', url: `${IRS_DROP}rp-25-32.pdf` },
      { label: 'IRS Notice 2025-67 (2026 retirement plan limits)', url: `${IRS_DROP}n-25-67.pdf` },
      { label: 'IRS Revenue Procedure 2025-19 (2026 health savings account limits)', url: `${IRS_DROP}rp-25-19.pdf` },
      { label: '2026 Form 1040, IRS draft of Aug 19, 2026', url: 'https://www.irs.gov/pub/irs-dft/f1040--dft.pdf' },
    ],
  },
  {
    year: 2027,
    formsWord: 'estimated amounts',
    amounts: "2027 amounts: estimates, the IRS hasn't published most of them yet",
    amountsStatus: 'estimate',
    forms: 'no 2027 forms yet',
    amountsLabel: "Estimates made from the 2026 amounts (the IRS hasn't published most 2027 amounts yet)",
    formsLabel: 'None yet; planning uses the 2026 form layout',
    checked: CHECKED,
    planningOnly: true,
    about:
      "The IRS hasn't published most 2027 amounts (checked Nov 1, 2026). SerieX Tax uses estimates made from the 2026 amounts, marked \"est.\" everywhere. Already published: the health savings account limits (Revenue Procedure 2026-24). The tax rates themselves are set by law and stay the same.",
    summary: 'Planning only, with estimated amounts until the IRS publishes them.',
    sources: [
      { label: 'IRS Revenue Procedure 2026-24 (2027 health savings account limits)', url: `${IRS_DROP}rp-26-24.pdf` },
      { label: 'Public Law 119-21 (makes the 2025 tax rates permanent)', url: PL_119_21 },
    ],
  },
];

/** Tax years this version of the screens knows; the server's /api/info lists the years it supports. */
export const KNOWN_TAX_YEARS = FACTS.map((f) => f.year);

/** The main year: preparation and planning (the year a new household starts with). */
export const MAIN_TAX_YEAR = 2026;

/** Facts of a tax year (null for a year this version does not know). */
export function taxYearFacts(year: number | null | undefined): TaxYearFacts | null {
  return FACTS.find((f) => f.year === year) ?? null;
}

/** What a "prior" year holds, in the year switcher and on Home. */
export const PRIOR_YEAR_WORDS = 'last year’s numbers, filed elsewhere';

/**
 * True for a year that has the five steps (a return or a planning year). A "prior" year holds only
 * last year's key numbers, so it has no steps and nothing is printed for it.
 */
export function hasSteps(kind: YearKind | string | undefined): boolean {
  return kind !== 'prior';
}

/** "2026 return" / "2027 planning" / "2025 last year" (window titles, navigation, cards). */
export function yearTitle(year: number, kind: YearKind | string | undefined): string {
  if (kind === 'prior') return `${year} last year`;
  return `${year} ${kind === 'planning' ? 'planning' : 'return'}`;
}

/** "the 2026 return" / "the 2027 planning year" / "2025 (last year's numbers)" (inside sentences). */
export function yearPhrase(year: number, kind: YearKind | string | undefined): string {
  if (kind === 'prior') return `${year} (last year’s numbers)`;
  return kind === 'planning' ? `the ${year} planning year` : `the ${year} return`;
}

/** "2026 Form 1040 return" / "2027 planning" / "2025 · last year's numbers" (the breadcrumb of a year window). */
export function yearLongTitle(year: number, kind: YearKind | string | undefined): string {
  if (kind === 'prior') return `${year} · last year’s numbers`;
  return kind === 'planning' ? `${year} planning` : `${year} Form 1040 return`;
}

/** Kind a new year gets unless the user picks another one: planning when no forms exist yet. */
export function defaultYearKind(year: number): YearKind {
  return taxYearFacts(year)?.planningOnly ? 'planning' : 'return';
}

/** True when anything was entered for a year: a document, a plan or a saved section. */
export function yearStarted(b: Pick<YearBundle, 'documents' | 'scenarios' | 'sections'> | null | undefined): boolean {
  return !!b && (b.documents.length > 0 || b.scenarios.length > 0 || Object.values(b.sections).some((s) => !!s && s.rev > 0));
}

/**
 * A year's status: the one the app saved with the year ("printed draft"...), else "in progress" once
 * anything was entered, else "not started" ('' while the year's data is not known yet).
 */
export function yearStatus(y: { status?: string }, b: Pick<YearBundle, 'documents' | 'scenarios' | 'sections'> | null | undefined): string {
  return y.status?.trim() || (b ? (yearStarted(b) ? 'in progress' : 'not started') : '');
}

/**
 * The year's state in words, for the year switcher: "return in progress · IRS draft forms",
 * "planning only · estimated amounts", "last year's numbers, filed elsewhere".
 */
export function yearStateWords(y: { year: number; kind: YearKind | string; status?: string }): string {
  if (y.kind === 'prior') return PRIOR_YEAR_WORDS;
  const status = y.status?.trim() || 'not started';
  const what = y.kind === 'planning' ? 'planning only' : `return ${status}`;
  return [what, taxYearFacts(y.year)?.formsWord ?? ''].filter(Boolean).join(' · ');
}

/** What a year is, without its status ("return · IRS draft forms", "planning only · estimated amounts"). */
export function yearKindWords(y: { year: number; kind: YearKind | string }): string {
  if (y.kind === 'prior') return PRIOR_YEAR_WORDS;
  return [y.kind === 'planning' ? 'planning only' : 'return', taxYearFacts(y.year)?.formsWord ?? ''].filter(Boolean).join(' · ');
}

// Plain-English explanations of the words SerieX Tax uses, shown by <HelpTip term="..."/> ("?" tooltips)
// next to labels such as "Household", "Planning year" or "Draft forms". Tax terms say where the rule
// comes from. More terms arrive with the screens that use them.
//
//   explain('Household')       → { term: 'Household', text: 'One SerieX Tax file ...' }
//   explain('planning only')   → the "Planning year" entry (aliases are matched too)

/** One glossary entry. */
export interface GlossaryEntry {
  /** Display name of the term ("Household"). */
  term: string;
  /** One or two short sentences in plain English. */
  text: string;
}

const ENTRIES: GlossaryEntry[] = [
  {
    term: 'Household',
    text: 'One SerieX Tax file for the people who file a return together: you, your spouse if you file jointly, and the people you support. It can hold several tax years, and it stays on this computer.',
  },
  {
    term: 'Tax year',
    text: 'The calendar year your income and expenses belong to, January 1 to December 31. You file the return for a tax year in the spring of the next year.',
  },
  {
    term: 'Return year',
    text: 'A tax year you prepare a return for: SerieX Tax checks it and fills in the IRS forms for it. You can plan in it too.',
  },
  {
    term: 'Planning year',
    text: 'A tax year used only to try out numbers and plans, for example next year. No return is printed for it. Years whose IRS forms do not exist yet can only be planning years.',
  },
  {
    term: 'Draft forms',
    text: 'Early versions of next year’s forms that the IRS publishes for software makers. They can still change, and the IRS says: "Do not file draft forms." SerieX Tax prints DRAFT on every page made from them. (IRS cover sheet of each draft form, IRS.gov/DraftForms.)',
  },
  {
    term: 'Estimate',
    text: 'An amount you type in before the real form arrives, for example from a pay stub or last year’s return. It is marked as an estimate until you replace it with the amount on the paper form.',
  },
  {
    term: 'Backup',
    text: 'A copy of a household file that SerieX Tax keeps in its backups folder on this computer. It makes one by itself on each day you make changes and when you close the household, and keeps the last 14. A backup restores as a new household, so nothing is replaced, or in place of the household after a safety copy of the current file. Backups are kept when a household is deleted.',
  },
  {
    term: 'Household file',
    text: 'The file (name ending in .sxt) that holds everything of one household. "Back up now" saves a copy of it where you choose, for example on a USB drive; "Open or restore" adds such a file back to SerieX Tax as a new household.',
  },
  {
    term: 'Last year’s numbers',
    text: 'A year that holds only 8 numbers from a return filed elsewhere, such as the total tax and the losses carried over. They help with the next year: carryovers, and the estimated payments that avoid a penalty. No return is prepared for it.',
  },
];

/** Other words people may use for the same terms (lower case). */
const ALIASES: Record<string, string> = {
  'tax file': 'Household',
  family: 'Household',
  year: 'Tax year',
  'return only': 'Return year',
  return: 'Return year',
  planning: 'Planning year',
  'planning only': 'Planning year',
  'last year': 'Last year’s numbers',
  'prior year': 'Last year’s numbers',
  'irs draft forms': 'Draft forms',
  draft: 'Draft forms',
  estimates: 'Estimate',
  'est.': 'Estimate',
  backups: 'Backup',
  'back up': 'Backup',
  '.sxt': 'Household file',
  sxt: 'Household file',
  'household files': 'Household file',
};

/** Normalizes a term for lookups: lower case, single spaces, no trailing "?" or ":". */
export function glossaryKey(term: string): string {
  return term
    .toLowerCase()
    .replace(/[’']/g, '')
    .replace(/[?:]+$/, '')
    .replace(/\s+/g, ' ')
    .trim();
}

const BY_KEY = new Map<string, GlossaryEntry>();
for (const e of ENTRIES) BY_KEY.set(glossaryKey(e.term), e);
for (const [alias, term] of Object.entries(ALIASES)) {
  const e = BY_KEY.get(glossaryKey(term));
  if (e) BY_KEY.set(glossaryKey(alias), e);
}

/** Every glossary entry, in a stable order (for help pages). */
export const GLOSSARY: readonly GlossaryEntry[] = ENTRIES;

/** The entry for a term or one of its aliases; undefined when unknown. */
export function explain(term: string | null | undefined): GlossaryEntry | undefined {
  if (!term) return undefined;
  const k = glossaryKey(term);
  return BY_KEY.get(k) ?? BY_KEY.get(k.replace(/-/g, ' ')) ?? BY_KEY.get(k.replace(/s$/, ''));
}

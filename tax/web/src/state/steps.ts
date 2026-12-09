// The five steps of a tax year (the step bar of a year window). Every step can be opened at any time;
// the main button of a step leads to the next one. The questions about the people in the household
// are asked when a household starts and kept under Household > People and dependents, so they are
// not a step (final screen design, section 2.2).
export type StepId = 'documents' | 'details' | 'return' | 'plan' | 'print';

export interface StepDef {
  id: StepId;
  /** 1 to 5 (Alt+1 to Alt+5). */
  num: number;
  label: string;
  /** Label in a planning-only year, when it differs (nothing is filed for such a year). */
  planningLabel?: string;
  /** What the step is for, in one sentence. */
  purpose: string;
  /** Text of the main button that leads to the next step ('' on the last step). */
  next: string;
  /** Main button text in a planning-only year, when it differs. */
  planningNext?: string;
}

export const STEPS: readonly StepDef[] = [
  {
    id: 'documents',
    num: 1,
    label: 'Documents',
    purpose: 'Type in your W-2s, 1099s and other tax papers, or start with estimates before the papers arrive.',
    next: 'Next: Details',
  },
  {
    id: 'details',
    num: 2,
    label: 'Details',
    purpose: 'Facts that are on no tax form, such as gifts to charity, child care costs, estimated tax payments and last year’s carryovers.',
    next: 'Next: See your return',
  },
  {
    id: 'return',
    num: 3,
    label: 'Return',
    purpose: 'Your return in plain words and as the IRS forms, line by line, with an explanation of every number and a list of things to fix or check.',
    next: 'Next: Find ways to save',
  },
  {
    id: 'plan',
    num: 4,
    label: 'Plan',
    purpose: 'Ways to pay less tax, tried in plans that never change your real return, with the tax saved by each one.',
    next: 'Next: Print and file',
    planningNext: 'Next: Make the planning report',
  },
  {
    id: 'print',
    num: 5,
    label: 'Print and file',
    planningLabel: 'Report',
    purpose: 'Fill in the official IRS forms in the order the IRS wants and save them as a PDF to sign and mail, with a planning report.',
    next: '',
  },
];

export function stepDef(id: string | null | undefined): StepDef {
  return STEPS.find((s) => s.id === id) ?? STEPS[0];
}

export function isStepId(id: unknown): id is StepId {
  return typeof id === 'string' && STEPS.some((s) => s.id === id);
}

/** A step's name for a year of this kind ("Print and file", or "Report" in a planning-only year). */
export function stepLabel(s: StepDef, kind: string | undefined): string {
  return kind === 'planning' && s.planningLabel ? s.planningLabel : s.label;
}

/** The main button text of a step for a year of this kind. */
export function stepNext(s: StepDef, kind: string | undefined): string {
  return kind === 'planning' && s.planningNext ? s.planningNext : s.next;
}

/** What a planning-only year's last step is for. */
export const PLANNING_REPORT_PURPOSE =
  'A planning report with your numbers, the plan you chose and a dated to-do list. Nothing is printed for filing in a planning-only year.';

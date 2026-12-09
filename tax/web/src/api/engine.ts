// TypeScript mirror of the SerieX Tax engine's JSON (tax/server/internal/engine: types.go, plan.go,
// planning.go, print.go, actions.go, rough.go, nextyear.go, lastyear.go, preparer.go, home.go,
// printmap.go, bringin.go), field for field. A Go test
// (engine/typescript_test.go) checks that every Go type has an interface here with exactly its JSON
// fields, optional exactly where Go omits empty values. Change both sides together.
//
// Conventions (CONTRACT-2.md section 5):
//   - Money is whole dollars (number) unless the field name ends in Cents, or the type says cents
//     (PayStubEstimate, W2Estimate, BoxDestination.cents/adds, Source.cents, ExplainInput.cents).
//   - Lists are never null. Optional fields (?) are left out of the JSON when empty.
//   - Strategy types are the final-ux ids in lowercase: 's01' to 's19'.
//   - Line references are '<form>[#copy][@owner]:<line key>', for example 'f1040:2b' or 'f8949#1:p1.row3.h'.
//   - Every number, color family, line tag, trace and finding comes from the server: the browser
//     computes nothing itself (final-ux 4.1 rule 6).
import type { Filed, FormW2, Identity, PayStub, Scenario, W2Code } from './model';

/** Trace families of final-ux 4.1 (Line.family, Source.family). */
export type TraceFamily = 'wages' | 'interest' | 'dividends' | 'sales' | 'retirement' | 'paid' | 'other';
/** Finding kinds of final-ux 5 (Finding.kind). */
export type FindingKind = 'fix' | 'waiting' | 'check' | 'notCovered' | 'save' | 'note';
/** The error code of a part a later track has not built yet (HTTP 501). */
export const NOT_BUILT = 'not_built';

/** YearResult is everything the screens show about one tax year: your return,
 * or a plan's what-if on top of it. The browser computes nothing itself
 * (final-ux 4.1 rule 6): every number, color family, line tag, trace and
 * finding comes from here. */
export interface YearResult {
  household: string;
  year: number;
  kind: string; // the year's kind: "return", "planning" or "prior"
  /** Plan is set when this is a plan's what-if; null for your return. */
  plan?: PlanBand;
  /** Key identifies the inputs: two results with the same key have the same numbers. Clients compare keys to drop out-of-date answers. */
  key: string;
  computed: string; // RFC 3339 time the numbers were figured
  millis: number; // how long figuring took (load, calculator, assembly)
  cached: boolean; // served from the cache
  today: string; // the date days-left counts start from (YYYY-MM-DD)
  layout: string; // "2025" or "2026": which form revision's line numbers apply
  filed?: string;
  tables: TablesLine;
  resultBox: ResultBox;
  status: Status;
  totals: Totals;
  summary: SummaryRow[];
  forms: FormView[];
  unused: FormView[];
  allForms: FormState[];
  worksheets: Worksheet[];
  sources: Record<string, Source>;
  boxes: BoxDestination[];
  meter: DeductionMeter;
  numbers: NumberGroup[];
  workpaper: Workpaper;
  findings: Finding[];
  counts: FindingCounts;
  changes?: YearChanges;
  // "Last year in 8 numbers" as used, each with where it came from (filled in from last year's
  // return in this file, or typed).
  lastYear: LastYearNumbers;
  // This year's documents paired with last year's, box by box, when last year's return is in this
  // file: "last year 146,300.00 · up 3.9% · Use" (Ctrl+' copies it; final-ux 3.4, 4.2).
  lastYearDocs: LastYearDocument[];
  // Filing jointly against filing separately (Details, Choices on the return: "Joint saves $1,140
  // compared with separate"). Only on your return of a married couple filing jointly.
  separate?: SeparateComparison;
  // Preparer mode's "Typed over" and "Notes" tabs; empty until typed-over amounts are kept.
  typedOver: TypedOverRow[];
  lineNotes: LineNote[];
  notes: Note[];
  /** Pending names the parts this version does not figure yet (for example "findings" before the findings track lands), so screens can say so instead of showing an empty list as if nothing were wrong. */
  pending: string[];
}

/** PlanBand names the plan a what-if result belongs to (the purple band). */
export interface PlanBand {
  id: number; // the saved plan (scenario) id; 0 for an unsaved plan
  name: string; // "Max savings"
  chosen: boolean;
  unsaved: boolean; // figured from edits not saved yet
  band: string; // "PLAN · Max savings — a what-if, not your return."
  moves: Move[]; // the strategies applied, in stack order
}

/** Move is one strategy applied in a plan's what-if. */
export interface Move {
  id: string; // the strategy id inside the plan
  type: string; // "s01" ... "s19" (final-ux ids in lowercase)
  title: string; // "Put more into Harold's 401(k)"
  words: string; // "Extra before tax $14,500"
}

/** TablesLine is the footer's dated sources for the year. */
export interface TablesLine {
  year: number;
  status: string; // "final" or "estimate" (2027 inflation amounts)
  amounts: string; // "2026 tax amounts published by the IRS (Revenue Procedure 2025-32, Notice 2025-67)"
  forms: string; // "forms: IRS drafts", "forms: final", "no IRS forms yet: planning only"
  checked: string; // date the sources were last checked (YYYY-MM-DD)
  text: string; // the whole line: amounts · forms · checked Nov 1, 2026
  estimated: boolean;
}

/** ResultBox is the bottom line in the household bar (final-ux 2.2). */
export interface ResultBox {
  state: string; // "refund", "owe", "even", or "prior" for a year filed elsewhere (its key numbers only)
  amount: number; // never negative: the refund or the amount owed
  headline: string; // "Refund so far $1,668", "You owe $443", "Expected refund $2,229 est.", "Refund with this plan $4,491"
  second: string; // "Total tax $30,932"
  hover: string; // "Total tax $30,932 · paid during the year $32,600 · difference: refund $1,668. ..."
  soFar: boolean; // an estimate, expected document or open question is used
  estimate: boolean; // show the Estimate tag
  totalTax: number;
  paid: number; // paid during the year (line 33)
  planning: boolean; // a planning-only year: amounts are estimates
  filed?: string;
  plan?: string; // the plan's name in a what-if
}

/** Status counts what keeps the return from being final (final-ux 2.2, 9.2). */
export interface Status {
  estimates: number;
  expected: number;
  questions: number;
  items: StatusItem[];
}

/** StatusItem is one estimate, expected document or open question. */
export interface StatusItem {
  id: string; // stable id
  kind: string; // "estimate", "expected" or "question"
  code?: string; // the finding it belongs to: "D01", "D02", "D06", "D11"...
  documentId?: number;
  docKind?: string; // the document kind, or "section"
  topic?: string;
  person?: string;
  field?: string; // the box or entry it is about
  title: string; // "Harold's W-2 is an estimate"
  amount?: number; // dollars
  assumption?: string; // what is counted until the question is answered
  arrives?: string; // when an expected document usually comes
  lastYear?: number; // last year's amount, offered as an estimate (dollars)
  lastYearDoc?: number;
}

/** Totals are the return at a glance (whole dollars). */
export interface Totals {
  totalIncome: number; // Form 1040 line 9
  adjustments: number; // line 10
  agi: number; // line 11a (2025: 11)
  deductionKind: string; // "standard" or "itemized"
  deduction: number; // line 12e plus 12f (2026 on)
  standard: number; // the standard deduction, figured even when not used
  itemized: number; // Schedule A total, figured even when not used
  cashGifts: number; // 2026 line 12f
  otherDeductions: number;
  taxableIncome: number; // line 15
  tax: number; // line 16
  taxMethod: string;
  credits: number; // line 21
  additionalTax: number; // line 17: the alternative minimum tax and the other additions of Schedule 2 Part I
  otherTaxes: number; // line 23
  totalTax: number; // line 24 (2026: 24a plus 24b, the 24c the refund math uses)
  payments: number; // line 33
  withheld: number; // line 25d
  estimated: number; // line 26
  refundableCredits: number;
  overpaid: number; // line 34
  refund: number; // line 35a
  appliedToNextYear: number; // line 36
  owed: number; // line 37
  /** TaxOnNext100 is the tax on the next $100 of ordinary income, in dollars (the marginal rate in dollars, final-ux 1.2). */
  taxOnNext100: number;
  marginalRate: number;
  shareOfIncome: number; // total tax over total income
  bracket: Bracket;
}

/** Bracket is where the last dollar of taxable income falls. */
export interface Bracket {
  ordinaryIncome: number;
  rate: number;
  from: number;
  to: number; // 0 for the top bracket
  room: number;
  preferentialIncome: number; // qualified dividends and net capital gain
  capitalGainRate: number;
}

/** SummaryRow is one row of the plain summary (final-ux 3.6). */
export interface SummaryRow {
  id: string; // "totalIncome", "adjustments", "agi", "deductions", "taxableIncome", "tax", "credits", "otherTaxes", "totalTax", "paid", "result"
  op: string; // "", "+", "−" or "="
  label: string; // "Total income", "Refund so far"
  amount: number; // never negative; Op says how it counts
  words: string; // "wages, interest, dividends, IRA payout, gains"
  line: string; // the line it explains: "f1040:9"
  tag?: string; // the line number shown with it: "24a"
}

/** FormView is one form instance of the return, drawn like the paper. */
export interface FormView {
  id: string; // IRS file stem: "f1040sb"
  copy: number;
  owner?: string; // "taxpayer" or "spouse" on per-person forms
  title: string; // "Schedule B (Form 1040)"
  tab: string; // "Schedule B", or "Form 8949 (page 2 of 3)"
  name: string; // "Interest and Ordinary Dividends"
  sequence?: string;
  revision?: string; // "2026dft"; empty when the IRS has not posted the form
  draft: boolean;
  missing?: string; // why the year has no IRS version of the form
  why: string; // why the return includes it
  // the file the form prints in (final-ux 9.1, 9.3): "return" (mailed with the
  // return), "payments" (Form 1040-V and the Form 1040-ES vouchers, never
  // attached) or "extension" (Form 4868)
  file: string;
  reason?: string; // on an unused form: why it does not count
  lines: Line[]; // in paper order; lines with an amount
  checks: Record<string, boolean>;
  text: Record<string, string>;
}

/** Line is one line of a form or worksheet. */
export interface Line {
  key: string; // the line key: "2b", "p1.row3.h", "ws.qdcg.25"
  ref: string; // form and key: "f1040:2b" ("f8949#1:p1.row3.h" for a later copy)
  number: string; // the printed line number to show: "2b"; "" when the box has none
  printed: string; // the label printed on the form
  label: string; // plain words: "Taxable interest"
  value: number; // whole dollars, losses negative
  was?: number; // in a plan: the value on your return, when different
  family: string; // trace family: wages, interest, dividends, sales, retirement, paid, answer, other
  families?: FamilyShare[]; // when several families feed it (the stacked bar)
  trace: string[]; // Src keys of the amounts that feed it (see Sources)
  estimate?: boolean; // fed by an estimate
  question?: string; // fed by an amount with an open question (its status id)
  typedOver?: TypedOver; // preparer mode: the amount was typed over (the hatched corner)
  explain: Explain;
}

/** FamilyShare is how much of a line's sources come from one family. */
export interface FamilyShare {
  family: string;
  cents: number;
}

/** Explain is "Explain this line" (P1). */
export interface Explain {
  formula: string; // in plain words, from the calculator
  math?: string; // "Line 9 total income 247,600 − line 10 adjustments 6,350 = 241,250"
  inputs: ExplainInput[];
  rule: string; // the form or instruction that gives the rule
  usedOn: string[]; // refs of the lines that use this one
  change?: string; // "Can you change it?"
  how?: string; // line 16: "How it is figured" (the rates on each part, or the Tax Table row)
  sheet?: string; // id of the worksheet that figures it
}

/** ExplainInput is one amount a line uses. */
export interface ExplainInput {
  label: string;
  cents: number;
  src?: string; // an amount from a document box, an answer or a plan move (see Sources)
  line?: string; // another line: "f1040:11a"
}

/** FormState says whether a form is in the return, and why not ("All forms"). */
export interface FormState {
  id: string;
  title: string;
  tab: string;
  state: string; // "included", "unused" (figured, does not count) or "notNeeded"
  reason: string;
}

/** Worksheet is a filled IRS worksheet, line by line. */
export interface Worksheet {
  id: string; // "qdcg", "ssb", "sdtw"...
  form: string; // the form whose line it figures
  title: string;
  rule: string;
  note?: string; // "2025 worksheet with 2026 amounts; ..."
  lines: Line[];
}

/** Source is where one input amount came from: a document box, an answer in
 * Details, or a plan move. */
export interface Source {
  src: string;
  documentId?: number;
  kind: string; // document kind ("w2"), "section" for Details, "plan" for a plan move
  section?: string;
  topic?: string;
  field: string; // the box or field key: "box1", "b.sales.0.proceeds"
  box?: string; // printed box number: "1", "12 D"
  label: string; // printed label or the answer's words
  document: string; // the document's label in the list ("W-2 Brightline")
  form?: string; // the printed form name ("Form 1099-DIV")
  issuer?: string; // the payer, employer, lender or school
  owner?: string;
  cents: number;
  family: string;
  estimate?: boolean;
  whatIf?: boolean; // a plan's "what if" fact
  question?: string; // id of the open question this amount waits on
  note?: string; // how a derived amount was worked out
  parts?: string[]; // a sum's parts (Src keys); traces list the parts
  strategy?: string; // plan moves: the strategy id in the plan
}

/** BoxDestination is where one document box with an amount goes (final-ux 4.1
 * rule 3: "→ Schedule A 8a · not used: the standard deduction is larger"). */
export interface BoxDestination {
  documentId: number;
  field: string;
  box: string;
  label: string;
  cents: number;
  src?: string;
  form?: string; // destination form id; empty when it goes nowhere
  line?: string; // destination line key
  adds: number; // cents it adds to that line (negative for a cost; 0 when it only informs)
  tag: string; // "→ 3b", "→ 7a through Schedule D", "not taxed"
  used: boolean;
  why?: string; // why it does not count
  alsoOn: string[]; // other forms the amount also appears on ("Schedule B")
}

/** DeductionMeter compares the standard deduction with itemizing (final-ux 3.5). */
export interface DeductionMeter {
  standard: number; // the standard deduction (line 12e when used)
  cashGifts: number; // 2026 line 12f, counted only with the standard deduction
  hasCashGifts: boolean; // the year's form has line 12f (2026 on)
  standardTotal: number; // standard plus cash gifts
  itemized: number; // Schedule A total (gifts after the 2026 0.5% floor)
  used: string; // "standard" or "itemized"
  difference: number; // how much larger the used one is
  choice: string; // the household's choice: "auto", "standard" or "itemize"
  words: string;
}

/** NumberGroup is one block of "Your numbers" (final-ux 3.5). */
export interface NumberGroup {
  id: string; // "income", "adjustments", "deduction", "credits", "otherTaxes", "payments"
  title: string; // "Income"
  rows: NumberRow[];
  total: number;
}

/** NumberRow is one row of "Your numbers". */
export interface NumberRow {
  label: string;
  amount: number;
  line: string;
  estimate?: boolean;
  question?: string;
  note?: string; // "used", "$3,556 less"
  /** A row shown only to compare (the deduction not used: "Itemizing 30,344 ($3,556 less)"); it is
   * not added to the group's total. The other rows add up to the total (the deduction group's total
   * is line 14: the deduction used, line 12f, and lines 13a and 13b). */
  compare?: boolean;
}

/** Workpaper is the summary of every amount by topic with its source and
 * line, and the tie-out (final-ux 3.5, printed in Your copy). */
export interface Workpaper {
  groups: WorkpaperGroup[];
  tieOut: TieOut[];
  tiesOut: boolean;
  words: string; // "Ties out: 1a ✓ 2b ✓ 3a ✓"
}

/** WorkpaperGroup is one topic of the workpaper. */
export interface WorkpaperGroup {
  id: string;
  title: string;
  rows: WorkpaperRow[];
}

/** WorkpaperRow is one amount with its source and line. */
export interface WorkpaperRow {
  src: string;
  label: string;
  source: string; // "W-2 · Brightline Logistics · box 1"
  documentId?: number;
  cents: number;
  lines: string[]; // refs of the lines it feeds
  tag: string; // "→ 1a"
  used: boolean;
  why?: string;
  estimate?: boolean;
  question?: string;
}

/** TieOut checks one Form 1040 line against the amounts that feed it. */
export interface TieOut {
  line: string; // "f1040:1a"
  number: string; // "1a"
  label: string;
  sources: number; // the amounts that feed it, added with their cents and rounded
  value: number; // the line
  ok: boolean;
  words: string; // "Wages: 214,880 from 2 amounts ✓" or what differs and why
}

/** Finding is one item of the findings catalog (final-ux 5). The findings
 * track fills them; the engine carries them and their counts. */
export interface Finding {
  id: string; // stable id: code plus what it is about ("D01:doc:12")
  code: string; // "D01"
  kind: string; // "fix", "waiting", "check", "notCovered", "save" or "note"
  title: string;
  why?: string;
  // the action in a few words, for Home's "Next for this household" ("answer 2 questions about
  // Maria's IRA payout"); Home uses the title when it is empty
  next?: string;
  atStake?: number; // dollars at stake, from a second run with the other answer
  blocks: boolean; // blocks a final copy
  buttons: FindingButton[];
  target?: Target; // where the main button puts focus
  decision?: Decision; // "Checked" or "Not for us"
}

/** FindingButton is one button of a finding; the first is the main one. */
export interface FindingButton {
  id: string; // "open", "answer", "tryInPlan", "notForUs", "markChecked", ...
  label: string; // "Open the W-2"
  target?: Target;
  decide?: string; // the decision the button saves: "checked" or "dismissed" (ids: server internal/findings/buttons.go)
  note?: string; // the note saved with it; a "checked" button without one asks for a short note
}

/** Target is a place in the app a button or link goes to. */
export interface Target {
  kind: string; // "document", "topic", "line", "strategy", "print", "people", "plan", "help"
  documentId?: number;
  field?: string;
  topic?: string;
  line?: string;
  strategy?: string;
  person?: string;
}

/** Decision is what the household said about a finding. */
export interface Decision {
  status: string; // "checked" or "dismissed" ("Not for us")
  note: string;
  at: string;
}

/** FindingCounts counts the open findings by kind. */
export interface FindingCounts {
  open: number;
  fix: number;
  waiting: number;
  check: number;
  notCovered: number;
  save: number;
  note: number;
  checked: number;
  dismissed: number;
  blocking: number;
  worst: string; // the worst open kind, "" when none
  words: string; // "4 findings · 1 to fix"
}

/** YearChanges are the lines that moved from last year (final-ux 3.6). */
export interface YearChanges {
  from: number; // last year
  short: boolean; // only "Last year in 8 numbers" is in the file
  rows: ChangeRow[];
}

/** Last year's copy of one of this year's documents (the same kind, owner and payer), from last
 * year's return in this household file. */
export interface LastYearDocument {
  documentId: number; // this year's document
  lastYearDocumentId: number; // last year's
  year: number; // last year
  label: string; // last year's document label
  boxes: LastYearBox[]; // every box of last year's document with an amount, in its order
}

/** One box of last year's document next to this year's. */
export interface LastYearBox {
  field: string; // the box in last year's document ("box1", "div.box1a", "box12.0.amount")
  /** The same box in this year's document: the field "Use" fills. For a row of a list (a box 12
   * code, a sale) it is this year's row with the same box and code; "" when this year has none. */
  thisField: string;
  box: string; // printed box: "1", "12 D"
  label: string; // printed label
  cents: number; // last year's amount: what "Use" copies
  thisCents: number;
  change: string; // "up 3.9%", "down 12.0%", "same"; "" while this year's box is empty
  words: string; // "last year 146,300.00 · up 3.9%"
}

/** Filing jointly against filing separately (final-ux 3.5 and 6 S14, finding T03). Dollars: total
 * tax less refundable credits. */
export interface SeparateComparison {
  joint: number;
  taxpayer: number; // the taxpayer's separate return
  spouse: number; // the spouse's separate return
  separate: number; // both separate returns
  difference: number; // separate less joint: positive when filing jointly saves
  words: string; // "Filing jointly saves $1,140 compared with filing separately."
  short: string; // Details' words: "Joint saves $1,140 compared with separate"
}

/** Whether a household is the sample household (GET /api/h/{hid}/sample; final-ux 3.1). */
export interface SampleState {
  sample: boolean;
  /** "This is the sample household. Changes are kept until you choose File > Start the Sample
   * Over."; "" when not the sample. */
  banner: string;
}

/** ChangeRow is one line that moved more than 10% and $500. */
export interface ChangeRow {
  id: string;
  label: string;
  line: string; // this year's ref
  last: number;
  this: number;
  change: number;
  percent: number;
  reason: string;
}

/** Note is an assumption, a limit that applied, or something the calculator
 * could not handle. */
export interface Note {
  kind: string; // "assumption", "limit", "unsupported", "review", "estimate"
  form?: string;
  line?: string;
  message: string;
}

/** PlanRequest asks for a plan: a saved one by id, or an edited body that is
 * not saved yet (the dirty dot), which wins over the saved one. */
export interface PlanRequest {
  scenario?: number; // saved plan id
  name?: string; // name for an unsaved plan
  plan?: Scenario; // edited body
  /** Card limits slider-stop runs to one card (the one being dragged); empty figures every card's stops. */
  card?: string;
}

/** PlanResult is the Plan step for one plan: its cards in stack order and the
 * result column (final-ux 3.7). */
export interface PlanResult {
  year: number;
  key: string; // the plan's YearResult key: the same key means the same numbers
  plan: PlanBand;
  cards: Card[];
  result: PlanSummary;
  waterfall: WaterfallStep[];
  millis: number;
  pending: string[];
}

/** Card is one strategy in a plan (final-ux 3.7 "One card, expanded"). */
export interface Card {
  id: string; // the strategy id inside the plan
  type: string; // "s01"
  group: string;
  title: string; // "Put more into Harold's 401(k)"
  description: string; // "More of his pay goes into his workplace retirement plan before tax, through payroll."
  person?: string;
  enabled: boolean;
  whatIf: boolean; // s19: a fact changed inside this plan only
  fit: Fit;
  controls: Control[];
  room?: string; // "Room: $24,500 limit − $10,000 already = $14,500 before tax"
  how?: string; // "Ask Brightline payroll to add $3,625 to each of his last 4 paychecks"
  start?: string; // "We started at all the room left. Slide to change."
  deadline?: Deadline;
  inPlan: MoneyMoves; // measured on top of the cards above it
  onItsOwn: MoneyMoves; // measured on your return alone
  headline: string; // "Saves $3,190 in tax", "Costs $4,400 in 2026"
  compare: string; // "In this plan it saves $3,190. On its own it also saves $3,190."
  details: CardDetails;
  filingTime: boolean; // shows "Did it? Add to my return"
  didIt?: string; // when already added: "Added Feb 20, 2027"
  adjusted?: string; // "Room left is now $12,000 (from the real W-2), so this step was lowered to $12,000."
  notice?: string; // "Tax effect only. This isn't advice about which investments to buy or sell."
  twoYears?: TwoYears; // timing cards (S09, S12, S13): this year and the next
}

/** TwoYears is a timing card's effect on this year's tax and the next year's
 * (S09, S12, S13): an enabled card in the plan, an off card on its own.
 * Negative is less tax. */
export interface TwoYears {
  years: number[]; // [2026, 2027]
  this: number; // change in this year's total tax
  next: number; // change in next year's total tax
  both: number; // this + next
  worthIt: boolean; // less tax over the two years together (false when next year can't be figured)
  estimated: boolean; // next year uses SerieX estimates
  assumes?: string; // "2027 assumes: the same income, investments and gifts as 2026."
  words: string; // "Saves $66 now (...); costs about $374 in 2027 (...). Not worth it over two years: costs $308 more."
  missing?: string; // why next year can't be figured
}

/** Fit says where a strategy sits in the catalog and why. */
export interface Fit {
  state: string; // "suggested", "fits", "doesntFit" or "tooLate"
  reason: string; // in numbers: "Your taxable income ($207,350) is above where the 0% rate ends ($98,900)."
  upTo?: number; // "up to $867" in Suggested
}

/** Control is one setting of a card: an amount slider with its typed box, a
 * share, a choice or a date. */
export interface Control {
  id: string; // the params key it sets
  kind: string; // "amount", "percent", "choice", "date" or "toggle"
  label: string;
  value: number; // dollars for "amount", whole percent for "percent"
  text?: string; // the value of a "choice" or "date"
  min: number;
  max: number;
  step: number; // 100, or 50 in the Tax Table range
  stops: Stop[];
  stretches: Stretch[]; // what each extra dollar saves, stretch by stretch
  quickPicks: QuickPick[];
  options: Option[];
  cents?: boolean; // the params key holds cents: write value × 100 (the amount of a "what if" fact, S19)
}

/** Stop is a meaningful point on a slider, found by calculator runs. */
export interface Stop {
  amount: number;
  label: string; // "12,840: keeps $1,500 a paycheck", "all the room before tax"
  kind: string; // "room", "carry", "bracket", "zeroGains", "itemizing", "cancelsGains", "otherIncome", "all", "threshold"
}

/** Stretch is a part of a slider where each extra dollar saves (or costs) the
 * same. */
export interface Stretch {
  from: number;
  to: number;
  centsPerDollar: number; // 22 = each extra dollar saves 22 cents; negative costs
}

/** QuickPick is a button that sets the amount. */
export interface QuickPick {
  label: string; // "What his paychecks can carry"
  amount: number;
}

/** Option is one choice of a "choice" control. */
export interface Option {
  value: string;
  label: string;
  words?: string; // "Through Maria's payroll it would also save about $287 of Social Security and Medicare tax."
}

/** Deadline is a date with the days left, counted from today. */
export interface Deadline {
  date: string; // YYYY-MM-DD
  daysLeft: number;
  passed: boolean;
  words: string; // "Nov 6, before his next paycheck · 5 days left"
}

/** MoneyMoves keeps tax, refund, take-home pay and cash apart (final-ux 1.1
 * principle 7). Signs: Tax is the change in total tax (negative is less tax);
 * Refund is the change at filing (positive is a bigger refund or a smaller
 * amount owed); TakeHome is the change in pay this year (negative is less). */
export interface MoneyMoves {
  tax: number;
  refund: number;
  takeHome: number;
  withholding: number; // change in tax withheld from pay
  cash: CashNeed[];
  words: string; // "tax −$3,190 · his paychecks withhold about $3,190 less · refund +$0 · take-home −$11,310"
}

/** CashNeed is money to set aside, with its date. */
export interface CashNeed {
  amount: number;
  by: string; // YYYY-MM-DD
  words: string; // "$3,750 by Apr 15, 2027"
}

/** CardDetails are the five Details parts of a card (final-ux 6). */
export interface CardDetails {
  whatHappens: string;
  moneyMoves: string;
  watch: string;
  worthItWhen: string;
  rules: RuleLink[];
}

/** RuleLink is a dated rule with its source. */
export interface RuleLink {
  text: string;
  source: string; // "IRS Notice 2025-67, pp. 1–2"
  url?: string;
  checked?: string; // YYYY-MM-DD
}

/** PlanSummary is the result column of the Plan step. */
export interface PlanSummary {
  atFiling: ResultBox; // "Refund $4,491"
  atFilingWords: string; // "$2,823 more than your return"
  totalTax: number;
  taxChange: number; // against your return; negative is less tax
  taxWords: string; // "$24,919 · $6,013 less"
  takeHome: number; // change in take-home pay
  takeHomeWords: string; // "$11,310 less take-home ($14,500 more into 401(k))"
  cash: CashNeed[];
  sentence?: string; // why the refund moves less than the tax
  taxOnNext100: number;
}

/** WaterfallStep is one card's share of the total saving; the steps add up
 * exactly to the plan's change in tax, in stack order. */
export interface WaterfallStep {
  strategy: string;
  label: string;
  saving: number; // positive saves, negative costs
}

/** StrategyCatalog is the left column of the Plan step for a year. */
export interface StrategyCatalog {
  year: number;
  groups: StrategyGroup[];
  suggested: CatalogEntry[];
  doesntFit: CatalogEntry[];
  yearEnded: boolean; // only the choices still open on the return are offered
}

/** StrategyGroup is a group of the catalog with its strategies. */
export interface StrategyGroup {
  id: string; // "retirement", "health", "investments", "giving", "timing", "filing", "whatif"
  title: string;
  entries: CatalogEntry[];
}

/** CatalogEntry is one strategy (for one person, when it is per person). */
export interface CatalogEntry {
  type: string;
  person?: string;
  title: string;
  fit: Fit;
  search: string[]; // plain words search matches: "401k", "charity", "Roth"
  filingTime: boolean;
  optimizer: boolean; // the optimizer may pick it (never S02, S06)
  paying: boolean; // S16, S17: changes only when you pay
  notice?: string;
  params?: unknown; // the settings "+ Add" puts in the plan ({"person": "spouse"})
}

/** DidItRequest adds a filing-time move to the return ("Did it? Add to my return"). */
export interface DidItRequest {
  strategy: string; // the strategy id inside the plan
  date: string; // when it was done (YYYY-MM-DD)
  amount?: number; // dollars, when different from the plan
}

/** DidItResult says what "Did it? Add to my return" wrote. */
export interface DidItResult {
  words: string; // "Added to Details: $3,750 into the health savings account (From plan Max savings, added Feb 20, 2027)"
  section: string; // the section it was written to
  box: YearBox; // your return's new bottom line
}

/** FollowUp compares the chosen plan with the real papers (final-ux 8.5). */
export interface FollowUp {
  plan: PlanBand;
  items: FollowItem[];
}

/** FollowItem is one planned move and what the papers show. */
export interface FollowItem {
  strategy: string;
  title: string;
  planned: number;
  actual: number;
  state: string; // "done", "partly", "notYet", "open"
  words: string; // "401(k): planned +$14,500 · Harold's W-2 box 12 D shows $24,500 · done ✓"
  didIt: boolean; // offers "Did it? Add to my return"
}

/** OptimizeRequest starts "Find the best plan" (final-ux 7). */
export interface OptimizeRequest {
  goal: string; // "tax" (least tax this year), "twoYears" or "keepPaychecks"
  cash: number; // cash you could set aside by the deadlines
  keepPerPaycheck: number; // keep at least this take-home per paycheck
  plannedGifts: number; // gifts planned anyway, each year
  sellAtLoss: boolean;
  sellAtGain: boolean;
  leaveAlone: string[]; // groups: "retirement", "health", "investments", "giving", "withholding"
}

/** OptimizeJob is a running or finished search. */
export interface OptimizeJob {
  id: string;
  state: string; // "running", "done", "stopped" or "failed"
  tried: number;
  total: number;
  seconds: number;
  message: string; // "Tried 1,284 combinations in 2 seconds. Two plans worth a look (the two-year answer was the same):"
  answers: OptimizeAnswer[];
  leftOut: LeftOut[];
  notice: string; // "Suggestions, not tax advice. ..."
}

/** OptimizeAnswer is one plan the search found. */
export interface OptimizeAnswer {
  kind: string; // "simple", "most" (most for the year) or "twoYears"
  title: string; // "Simple · 2 steps"
  steps: AnswerStep[]; // in stack order
  saving: number;
  atFiling: ResultBox;
  takeHome: number;
  cash: CashNeed[];
  words: string; // "saves $5,188 · refund $3,666 · take-home −$11,310 · cash $0"
  plan: Scenario; // the body "Use this plan" saves
  merged: string[]; // other answer kinds that were the same plan
  name: string; // the name "Use this plan" gives it: "Suggested, Nov 1" (B8)
}

/** AnswerStep is one strategy of an answer. */
export interface AnswerStep {
  type: string;
  person?: string;
  title: string;
  amount: number;
  saving: number;
  words: string; // "Harold's 401(k) +$14,500 (−$3,190)"
}

/** LeftOut is a strategy the search did not use, and why. */
export interface LeftOut {
  type: string;
  title: string;
  why: string; // "never suggested (its payoff comes in later years)"
}

/** CompareRequest compares your return with up to four plans (final-ux 8.2). */
export interface CompareRequest {
  plans: number[];
  allLines: boolean; // false: only the lines that differ
}

/** CompareResult is the Compare view. Column 0 is always your return. */
export interface CompareResult {
  year: number;
  columns: CompareColumn[];
  rows: CompareRow[]; // household rows: at filing, tax, take-home, cash, penalty
  lines: CompareLine[]; // Form 1040 lines (only those that differ unless allLines)
  best: number; // column with the lowest total tax this year
  note: string;
}

/** CompareColumn is one column of Compare. */
export interface CompareColumn {
  plan?: PlanBand; // null for your return
  label: string; // "Your return", "Max savings ★"
  words: string; // "3 steps", "Max savings + Roth"
  key: string;
}

/** CompareRow is one household row of Compare. */
export interface CompareRow {
  id: string;
  label: string;
  cells: CompareCell[];
}

/** CompareCell is one value of a household row. */
export interface CompareCell {
  value: number;
  change: number;
  words: string; // "$24,919 ▼6,013", "Refund $4,491"
  best: boolean;
}

/** CompareLine is one form line across the columns. */
export interface CompareLine {
  ref: string;
  number: string;
  label: string;
  values: number[];
}

/** TwoYearsResult is the Two years view (final-ux 8.3). */
export interface TwoYearsResult {
  plan: PlanBand;
  years: number[]; // [2026, 2027]
  estimated: boolean;
  assumes: string; // "2027 assumes: the same income, investments and gifts as 2026, ..."
  moves: Card[]; // the timing cards
  rows: TwoYearRow[];
  sentence: string;
  deductions: DeductionBar[];
  blockSize: number; // one block = $2,000
  note?: string; // "2027 uses SerieX estimates until the IRS publishes its amounts (Tax tables)." (B8)
}

/** TwoYearRow is one row of the two-year table. */
export interface TwoYearRow {
  id: string; // "deduction", "without", "with", "difference"
  label: string;
  this: number;
  next: number;
  both: number;
  words?: string; // "itemized $34,995"
  thisWords?: string; // the cells in words (B8): "itemized $34,995", "$24,919", "−$241"
  nextWords?: string; // "standard $33,200 est."
  bothWords?: string; // "$55,290"; empty where the row has no total
}

/** DeductionBar is one bar of "Deductions each year, with the moves". */
export interface DeductionBar {
  year: number;
  kind: string; // "itemized", "standard"
  label: string;
  amount: number;
  used: boolean;
  note?: string;
}

/** IncomeSits is "Where your income sits" with the thresholds near you
 * (final-ux 8.4). */
export interface IncomeSits {
  plan?: PlanBand;
  sentence: string; // "Regular taxable income of $187,222 fills the brackets; ..."
  brackets: BracketRow[]; // top bracket first
  gainsSentence: string;
  thresholds: Threshold[];
}

/** BracketRow is one tax bracket and how full it is. */
export interface BracketRow {
  rate: number;
  label: string; // "22%", "32% and up"
  from: number;
  to: number; // 0 for the top
  filled: number;
  state: string; // "full", "here", "above"
  words: string; // "you are here", "starts $24,178 above your regular income"
}

/** Threshold is a limit near the household's income. */
export interface Threshold {
  id: string;
  name: string; // "3.8% tax on investment income"
  distance: number;
  words: string; // "starts $8,750 above your income (adjusted gross income over $250,000)"
  rule: string;
}

/** NextThousand is "What the next $1,000 costs": a step chart made from about
 * 40 calculator runs (final-ux 8.4). */
export interface NextThousand {
  kind: string; // "wages", "ira", "longTermGains" or "deductions"
  step: number; // dollars between points ($50 steps in the Tax Table range)
  points: NextPoint[];
  words: string;
}

/** NextPoint is the tax on the next $1,000 at one income. */
export interface NextPoint {
  extra: number; // dollars added before this point
  tax: number; // tax on the next $1,000 here
  rate: number;
}

/** PrintPackage is the Print and file step: the forms, the checks before a
 * final copy, the files and the saved copies. */
export interface PrintPackage {
  what: string; // "return", "plan" or "extension"
  plan?: PlanBand;
  forms: PackageForm[]; // in IRS order
  checks: PrintCheck[];
  finalReady: boolean;
  toDo: number; // failed checks: "Save final copy (2 to do)"
  files: PrintFile[];
  copies: SavedCopy[];
  filed?: Filed;
  changed?: ChangedSince; // the return changed after a final copy
  planning: boolean; // a planning year: return forms don't print
  notice: string; // "SerieX doesn't file electronically. ..."
  message?: string; // empty states: "Add documents first."
  // Added by the printing track (B9).
  stepWords: string; // the step bar's words: "Draft saved Nov 1", "Final saved Apr 2", "Filed Apr 10"
  dates: DueDate[]; // the due dates the step shows, each with how sure it is
  vouchers?: VoucherInfo; // the estimated tax vouchers (final-ux 9.4); absent when none can print
  identity: IdentityAsk[]; // the identity numbers the forms print: the rows of D6
  reopened?: Reopened; // a filed year opened again, with the corrected figures
}

/** DueDate is one due date the Print and file step shows. status is the
 * filing package's ("final", "draft", "derived" or "prior-year"). */
export interface DueDate {
  kind: string; // "file", "extended", "abroad", "estimate1" to "estimate4"
  label: string; // "File the 2026 return and pay any tax owed"
  date: string; // YYYY-MM-DD
  status: string; // "final", "draft", "derived" or "prior-year"
  words: string; // "Apr 15, 2027 · 165 days left · from the IRS draft of the 2026 Form 4868"
}

/** VoucherInfo is what the estimated tax voucher choice needs (final-ux 9.4). */
export interface VoucherInfo {
  choice: string; // the saved choice: "none", "safe" or "chosen"
  thisYear: VoucherRow[]; // this year's installments still ahead, with the amount to pay
  nextYear: number;
  next: VoucherRow[]; // next year's four installments: the safe amount and the chosen one
  formOut: boolean; // next year's Form 1040-ES is in this version
  applied: number; // the refund applied to next year (line 36)
  rule: string; // "110% of your 2026 tax"
  words: string; // "Waiting for the 2027 Form 1040-ES; the IRS usually posts it in January."
}

/** VoucherRow is one estimated tax installment. */
export interface VoucherRow {
  n: number; // 1 to 4
  due: string; // YYYY-MM-DD
  amount: number; // this year: what to pay; next year: the safe amount
  chosen: number; // next year: the amount chosen ("chosen")
  ahead: boolean; // the due date is still ahead: only those vouchers print
  status: string; // how sure the due date is (DueDate.status)
  words: string; // "Jan 15, 2027 · 75 days left"
}

/** IdentityAsk is one identity number the forms print: a row of the Save final
 * copy dialog (D6). key says where it goes in SaveRequest.identity. */
export interface IdentityAsk {
  key: string; // "ssn:<person>", "ipPin:<person>", "formerSpouse", "alimony:<id>", "mortgagePayee", "careProvider:<id>", "refund"
  person?: string;
  label: string; // "Harold Ferrante", "Alimony recipient: Jane Doe"
  kind: string; // "ssn", "ipPin" or "bank"
  forms: string[]; // where it prints: "Form 1040", "Schedule 1 line 19b"
  remembered?: string; // "ending 6789", "Remembered for 2026", "checking account ending 1234"
}

/** Reopened is a filed year opened again (D7): what was filed, why it was
 * reopened, and each line that changed since (final-ux 9.6). */
export interface Reopened {
  filed: string; // the day it was filed (YYYY-MM-DD)
  method: string; // "mail", "service" or "other"
  at: string; // when it was reopened (RFC 3339)
  reason: string;
  words: string; // "If you already filed, a change needs an amended return (Form 1040-X), which SerieX can't make yet. ..."
  lines: ChangeRow[]; // as filed (last), corrected (this), and the change
}

/** PackageForm is one form of the package. */
export interface PackageForm {
  id: string;
  title: string;
  sequence?: string;
  copies: number;
  pages: number;
  why: string; // "Why it's included"
  required: boolean;
  draft: boolean;
  standIn: boolean; // "Not an IRS form: <form> figures for checking"
}

/** PrintCheck is one check before a final copy (final-ux 9.2). */
export interface PrintCheck {
  id: string; // "finalForms", "nothingToFix", "questions", "estimates", "notPlan", "formQuestions", "people", "notCovered", "fits", "identity", "signOff"
  ok: boolean;
  words: string; // "Nothing left to fix." / "1 estimate left: Harold's W-2"
  fix?: Target;
}

/** PrintFile is one file the step saves (final-ux 9.3). */
export interface PrintFile {
  id: string; // "irs", "yours", "payments", "report", "extension"
  title: string; // "Mail to the IRS"
  pages: number;
  contents: string; // "Only the forms, in the IRS order: Form 1040 · Schedule 1 (01) · ..."
  fileName: string; // "Ferrante household 2026 Form 1040 DRAFT 2026-11-01.pdf"
  needed: boolean;
  words?: string; // "Payments: none needed (a refund)"
  identity: boolean; // a final copy of this file prints identity numbers (B9)
}

/** SaveRequest saves one file. Identity numbers travel only in this request
 * and go only on the printed forms (final-ux 3.8 D6). */
export interface SaveRequest {
  file: string; // a PrintFile id
  copy: string; // "draft", "final" or "plan"
  plan?: number;
  identity?: Identity;
  remember: boolean; // keep the numbers encrypted on this computer
  vouchers?: VoucherChoice;
}

/** VoucherChoice picks the estimated tax vouchers (final-ux 9.4). */
export interface VoucherChoice {
  kind: string; // "none", "safe" or "chosen"
  amounts: number[]; // for "chosen": one per voucher still ahead
}

/** SavedCopy is one row of the saved-copies log (final-ux 9.6). */
export interface SavedCopy {
  at: string;
  copy: string; // "draft", "final", "plan" or "report"
  plan?: string;
  fileName: string;
  pages: number;
  totalTax: number;
  refund: number;
  owed: number;
  outOfDate: boolean;
  reason?: string; // "Line 34 went from $1,668 to $1,712"
}

/** ChangedSince says the return changed after the final copy was saved. */
export interface ChangedSince {
  saved: string; // when the final copy was saved
  words: string; // "Your return changed after you saved the final copy on Apr 2, 2027. ..."
  lines: ChangeRow[];
}

/** FiledRequest marks the year as filed (D7). */
export interface FiledRequest {
  date: string;
  method: string; // "mail", "service" or "other"
  note: string;
}

/** ReopenRequest reopens a filed year. */
export interface ReopenRequest {
  reason: string;
}

/** ReportRequest saves the planning report (final-ux 9.7). */
export interface ReportRequest {
  plan: number; // 0: the chosen plan
  compare: number[]; // plans to compare
  sections: string[]; // empty: all eight
  note: string;
  byPerson: boolean;
}

/** RememberedIdentity is what the screens may show of remembered numbers:
 * only the last four digits. */
export interface RememberedIdentity {
  remembered: boolean;
  people: MaskedPerson[];
  refund?: string; // "account ending 1234"
  // Added by the printing track (B9).
  outside: MaskedOutside[]; // numbers of people outside the household (decision 4)
  savedAt?: string; // when they were remembered (RFC 3339)
  words?: string; // why nothing shows when numbers were remembered but can't be read
}

/** MaskedPerson is one person's remembered number, masked. */
export interface MaskedPerson {
  person: string;
  ssn: string; // "•••-••-6789"
  ipPin: boolean; // an Identity Protection PIN is remembered
  // Added by the printing track (B9).
  name?: string; // "Harold Ferrante"
  ipPinWords?: string; // "Remembered for 2026": never a digit of the PIN
}

/** MaskedOutside is a remembered number of someone outside the household,
 * masked (B9). */
export interface MaskedOutside {
  key: string; // "formerSpouse", "alimony:<id>", "mortgagePayee", "careProvider:<id>"
  label: string; // "Former spouse (estimated tax paid together)"
  ssn: string; // "•••-••-9012"
}

/** YearBox is the small view of a year for the frame and Home: the result box,
 * the status and the counts, without the forms. */
export interface YearBox {
  household: string;
  year: number;
  kind: string;
  plan?: PlanBand;
  key: string;
  computed: string;
  today: string;
  filed?: string;
  tables: TablesLine;
  resultBox: ResultBox;
  status: Status;
  totals: Totals;
  counts: FindingCounts;
  pending: string[];
}

/** PayStubRequest is the pay stub dialog: the person's most recent pay stub. */
export interface PayStubRequest {
  person: string; // "taxpayer" or "spouse"
  document?: number; // the W-2 being estimated, when it exists (its employer boxes are kept)
  stub: PayStub; // the model's pay stub (cents)
  retirementPlan: string; // "401k" (default), "403b" or "457b"
  floor: number; // take-home floor per paycheck in cents; 0: the household's (default $1,000)
}

/** PayStubEstimate is the projected W-2 and what the paychecks can carry. */
export interface PayStubEstimate {
  year: number;
  paychecksSoFar: number;
  paychecksLeft: number;
  payDatesLeft: string[];
  leftWords: string; // "Paychecks left in 2026: 4 (Nov 6 to Dec 18)"
  w2: W2Estimate;
  w2Words: string; // "Projected W-2: box 1 ≈ 152,000 · box 2 ≈ 24,300 · box 3 ≈ 162,000 · code D ≈ 10,000"
  /** Body is the W-2 to save ("Use this estimate"): status "estimate", the pay stub, the projected boxes, and the employer boxes of the W-2 being estimated. */
  body: FormW2;
  takeHome: number; // cents per paycheck left (0 when the stub's take-home is unknown)
  carryPerCheck: number; // cents more before tax each paycheck can carry
  carryWords: string; // "The paychecks left can carry about $2,828 more before tax each and keep $1,000."
  floor: number; // cents
  estimated: boolean; // the year's withholding tables are estimates (2027)
  steps: string[];
  notes: string[];
}

/** W2Estimate holds projected W-2 boxes in cents, with the model's box keys. */
export interface W2Estimate {
  box1: number;
  box2: number;
  box3: number;
  box4: number;
  box5: number;
  box6: number;
  box10: number;
  box12: W2Code[];
}

/** TaxTables is every amount the calculator uses for a year, with its source. */
export interface TaxTables {
  year: number;
  header: string; // "2026 · amounts final (Revenue Procedure 2025-32, ...) · forms: IRS drafts · checked Nov 1, 2026"
  status: string; // "final" or "estimate"
  summary: string;
  checked: string;
  forms: string;
  entries: TableEntry[];
  sources: TableSource[];
  paychecks: TableEntry[]; // the paycheck math's amounts (withholding tables)
}

/** TableEntry is one amount with its source. */
export interface TableEntry {
  path: string; // "standard.basic"
  label: string; // plain words
  value: unknown;
  status: string; // "final", "draft", "derived" or "estimate"
  source: string; // URL plus page or section
  title: string; // title of the source document
  note?: string;
}

/** TableSource is one document the amounts cite. */
export interface TableSource {
  id: string;
  title: string;
  url: string;
}

/** FormLines are a form's printed lines in paper order. */
export interface FormLines {
  year: number;
  form: string;
  title: string;
  revision: string; // "2026dft"; for a planning year, the revision whose layout it uses
  draft: boolean;
  missing?: string;
  lines: LineStub[];
}

/** LineStub is one printed line or box of a form. */
export interface LineStub {
  key: string;
  number: string;
  printed: string;
  kind: string; // "money", "text", "check", ...
}

/** RoughNumbers are the boxes of the dialog, in whole dollars. */
export interface RoughNumbers {
  wages: PersonDollars[]; // per filer ("taxpayer", "spouse")
  withheld: number; // federal tax withheld for the year
  interest: number; // taxable interest
  dividends: number; // ordinary dividends
  gains: number; // gains (or losses, negative) from sales
  retirement: number; // retirement payouts (taxable)
  socialSecurity: number; // Social Security benefits
  business: number; // business profit
  mortgage: number; // mortgage interest
  taxes: number; // property tax and state income tax
  cashGifts: number; // cash gifts to charity
  estimated: number; // estimated tax paid
  from: string; // in an answer: "rough" (in use), "lastYear" or "" (nothing yet)
  // In an answer: what Details already holds besides the rough numbers (whole
  // dollars). Rough numbers never change these; show them so the household
  // doesn't count the same tax twice.
  detailsTaxes: number; // state and local income or sales tax, real estate and personal property tax
  detailsEstimated: number; // estimated payments that are not rough numbers
}

/** PersonDollars is an amount of one person. */
export interface PersonDollars {
  person: string;
  amount: number;
}

/** RoughResult says what saving the rough numbers wrote. */
export interface RoughResult {
  words: string[]; // one line per estimate: "Rough wages · Harold $152,000"
  /** Where a rough number counts on top of a real document already entered: "Rough wages · Harold
   * counts on top of W-2 Brightline Logistics, already entered. Clear the rough amount if it is the
   * same money." */
  notes: string[];
  box: YearBox; // the new bottom line
}

/** NextYearRequest is the "Start next year" dialog. */
export interface NextYearRequest {
  /** RaisePercent: copy this year's document amounts as estimates raised by this percent (3 means 3%); ignored with Blank. */
  raisePercent: number;
  /** Blank: expect the same documents without amounts. */
  blank: boolean;
  /** CopyPlan: copy the ongoing moves of the chosen plan. */
  copyPlan: boolean;
}

/** NextYearResult says what was set up. */
export interface NextYearResult {
  year: number;
  kind: string;
  copied: string[]; // what was copied, in words
  estimates: number;
  expected: number;
  plan?: number; // the copied plan
  notes: string[]; // "2027 tax amounts are estimates ("est.") until the IRS publishes them."
}

// ---------------------------------------------------------------------------
// Last year in 8 numbers (engine/lastyear.go)

/** "Last year in 8 numbers" as the return uses them (final-ux 3.5, 10). */
export interface LastYearNumbers {
  year: number; // last year
  from: string; // "return" (figured from last year's return in this file), "typed" or "" (nothing yet)
  words: string; // "Filled in from your 2025 return in this file."
  rows: LastYearRow[];
}

/** One of last year's numbers. */
export interface LastYearRow {
  // "agi", "totalTax", "appliedToThisYear", "shortTermLoss", "longTermLoss", "charity", "itemized",
  // "iraBasis", "netOperatingLoss"
  id: string;
  label: string;
  amount: number; // whole dollars; 0 when not known
  known: boolean;
  text?: string; // the itemized row: "Yes, and deducted state income tax"
  person?: string; // the IRA rows: whose after-tax money
  src?: string; // the amount's source key (see YearResult.sources)
  from?: string; // "return" or "typed" for this row
}

// ---------------------------------------------------------------------------
// Preparer mode (engine/preparer.go; routes answer 501 until typed-over amounts are kept)

/** A line whose amount was typed over (the hatched corner). */
export interface TypedOver {
  figured: number; // what SerieX figured, whole dollars
  reason: string;
  at: string; // RFC 3339
}

/** One row of the "Typed over" tab. */
export interface TypedOverRow {
  line: string; // "f1040:1a"
  number: string;
  label: string;
  value: number; // the typed amount
  figured: number;
  reason: string;
  at: string;
  finding?: string; // its X04 finding id
}

/** One row of the "Notes" tab. */
export interface LineNote {
  ref: string; // "f1040:1a", "doc:12" or "general"
  text: string;
  at: string;
}

/** PUT /overrides/{ref}: type over a line. */
export interface OverrideRequest {
  value: number; // whole dollars
  reason: string; // required
}

/** PUT /notes/{ref}. */
export interface NoteRequest {
  text: string;
}

/** POST /sign-off: the preparer signs off before a final copy (final-ux 9.2 check 11). */
export interface SignOffRequest {
  name: string;
  note: string;
}

/** The sign-off as saved. */
export interface SignOff {
  name: string;
  note: string;
  at: string;
  words: string; // "Signed off by Dana Lee on Mar 3, 2027"
}

// ---------------------------------------------------------------------------
// S3 Home (engine/home.go)

/** GET /api/h/{hid}/home: the household overview (final-ux 3.3). */
export interface Home {
  household: string;
  today: string;
  headline: string; // "60 days left to make changes for 2026"; "" when no year is in progress
  cards: YearCard[];
  next?: NextStep; // "Next for this household"
  comingUp: ComingUp;
  needsYou: NeedsYou[];
  start: boolean; // a new household: show the one "Start here" card
  pending: string[]; // "findings", "plans", "planSteps" while those tracks are being built
}

/** One year on Home. */
export interface YearCard {
  year: number;
  kind: string; // "return", "planning", "prior", or "" for a year not set up
  title: string; // "2026 return · in progress", "2027 · planning only, est.", "2025 · last year"
  state: string; // "inProgress", "filed", "planning", "prior" or "notSetUp"
  box?: YearBox;
  body?: string; // "Not set up yet", "8 numbers from the return filed elsewhere"
  plan?: string; // "With Max savings ★: refund $4,491"
  documents?: string; // "Documents 5 of 5 · 1 estimate"
  findings?: string; // "Findings: 1 waiting, 1 to check, 2 save"
  button: YearButton;
}

/** A year card's button. */
export interface YearButton {
  label: string; // "Continue: Details →", "Start 2027 from 2026…", "Open"
  action: string; // "open" (the year at step), "startNextYear" (D10 from year), "interview" (S2)
  year: number;
  step?: string; // "documents", "details", "return", "plan" or "print"
}

/** "Next for this household: …". */
export interface NextStep {
  year: number;
  words: string; // "Answer 2 questions about Maria's IRA payout (up to $1,760 at stake)."
  button: string; // "Answer"
  target?: Target;
  from: string; // "finding", "status" or "step"
  id: string;
}

/** The dated to-do list of the year in progress. */
export interface ComingUp {
  year: number;
  plan: string; // "Max savings ★"; "" without a chosen plan
  planId?: number;
  title: string; // "Coming up · from your chosen plan, Max savings ★"
  steps: PlanStep[]; // in date order; steps with the same date share a row on screen
}

/** One dated step; ids are stable (planning.stepsDone keeps id -> date). */
export interface PlanStep {
  id: string; // "replace:doc:12", "expected:doc:12", "estimate:2026:4", "file:2026", "plan:<strategy id>:<n>"
  year: number;
  date: string; // YYYY-MM-DD it is due by
  when: string; // "Before Nov 6", "Jan 15, 2027", "Early Feb"
  daysLeft: number; // negative when it has passed
  text: string;
  more?: string;
  kind: string; // "plan", "document", "payment" or "filing"
  strategy?: string;
  done?: string; // the date it was marked done
  target?: Target;
}

/** One open finding (or open status item before findings are built) of a year. */
export interface NeedsYou {
  year: number;
  kind: string; // "fix", "waiting" or "check"
  title: string;
  id: string;
  atStake?: number;
  target?: Target;
}

/** PUT /steps/{sid}: mark a to-do step done. */
export interface StepRequest {
  done: boolean;
}

// ---------------------------------------------------------------------------
// Print preview: "Show where amounts came from" (engine/printmap.go, track B9)

/** Where each amount sits on the preview's pages (POST /print/preview/map). */
export interface PreviewMap {
  pages: PreviewPage[];
}

/** One page of the preview PDF. */
export interface PreviewPage {
  page: number; // 1-based
  form: string; // "f1040"; "" for SerieX's own pages
  copy: number;
  owner?: string;
  width: number; // points
  height: number;
  boxes: PreviewBox[];
}

/** One filled box on a page. */
export interface PreviewBox {
  ref: string; // the line: "f1040:2b"
  x: number; // from the left edge, points
  y: number; // from the top edge, points
  w: number;
  h: number;
  family: string; // the line's trace family
  text: string;
}

// ---------------------------------------------------------------------------
// D11 Bring in from SerieX Payroll and SerieX Books (engine/bringin.go, track B11)

/** GET /bring-in: what the other apps can give for the year. */
export interface BringInSources {
  year: number;
  payroll: BringInApp;
  books: BringInApp;
}

/** What one app can give. */
export interface BringInApp {
  app: string; // "payroll" or "books"
  name: string; // "SerieX Payroll"
  reachable: boolean;
  message?: string; // "SerieX Payroll isn't running. Open it, then try again."
  choices: BringInChoice[];
}

/** One W-2 or one company's profit that can be brought in. */
export interface BringInChoice {
  company: string;
  companyName: string;
  employee?: string;
  name: string;
  ref: string; // "payroll:<company>:<employee>:<year>" or "books:<company>:<year>" (kept in SourceRef)
  amount: number; // cents: W-2 box 1, or the year's net profit
  words: string;
  linked?: number; // the document already linked to it
  linkedBusiness?: string;
}

/** POST /bring-in. */
export interface BringInRequest {
  ref: string;
  person?: string; // Payroll: "taxpayer" or "spouse"
  document?: number; // replace this W-2 (an estimate or an expected one)
  business?: string; // Books: the business the profit goes into
}

/** POST /bring-in/refresh. */
export interface RefreshRequest {
  document?: number;
  business?: string;
}

/** What bringing in saved. */
export interface BringInResult {
  document?: number;
  business?: string;
  words: string;
  changed: string[]; // on a refresh: "Box 1: 151,600.00 → 152,000.00"
  box: YearBox;
}

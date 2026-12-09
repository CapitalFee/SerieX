// Shapes of the SerieX Tax server's JSON (camelCase, as the Go server writes them). Dates are
// ISO 8601 date-times from the server ("2026-11-01T16:12:05Z"). The bodies of sections, documents and
// scenarios are the model's entry data: their types come from '@/api/model' (written with the Go
// model package); the record types here wrap them.
import type { DocumentDataByKind, DocumentKind, Scenario as PlanData, SectionDataByName, YearSectionName } from './model';

/** GET /api/health */
export interface Health {
  ok: boolean;
  app: string;
  time: string;
}

/** GET /api/info: version, the other SerieX apps and the tax years this version supports. */
export interface AppInfo {
  app: string;
  version: string;
  booksUrl: string;
  booksReachable: boolean;
  payrollUrl: string;
  payrollReachable: boolean;
  taxYears: number[];
}

/**
 * "return": the return is prepared and printed for filing; "planning": numbers to plan with only;
 * "prior": last year's key numbers only (that return was filed elsewhere), used by the next year.
 */
export type YearKind = 'return' | 'planning' | 'prior';

/** A tax year as listed in a household summary. */
export interface HouseholdYearRef {
  year: number;
  kind: YearKind;
}

/** One household file (`<id>.sxt`) in the server's data folder. */
export interface HouseholdSummary {
  id: string;
  name: string;
  years: HouseholdYearRef[];
  createdAt: string;
  updatedAt: string;
  sizeBytes: number;
  /** Set (and the other fields partly empty) when the file could not be read; it can be deleted or restored from a backup. */
  error?: string;
}

/** POST /api/households */
export interface NewHousehold {
  name: string;
  year: number;
  yearKind?: YearKind;
}

/** A tax year of the open household. `status` is free text kept by the server ("in progress"...). */
export interface Year {
  year: number;
  kind: YearKind;
  status: string;
  createdAt: string;
  updatedAt: string;
}

/**
 * A saved block of entry data (household-level when year is 0). `rev` goes up on every save; a save
 * with an old rev is refused (409) so two windows never overwrite each other. Never saved: rev 0, data null.
 */
export interface Section<T = unknown> {
  name: string;
  year: number;
  rev: number;
  data: T | null;
  updatedAt: string;
}

/** A tax document of a year (W-2, 1099...). Named TaxDocument so it never hides the browser's Document type. */
export interface TaxDocument<T = unknown> {
  id: number;
  year: number;
  kind: string;
  label: string;
  owner: string;
  sort: number;
  rev: number;
  data: T;
  createdAt: string;
  updatedAt: string;
}

/** PUT .../documents/{did} */
export interface TaxDocumentUpdate<T = unknown> {
  rev: number;
  label: string;
  owner: string;
  sort?: number;
  data: T;
}

/** A plan (a named set of strategies) of a year. */
export interface Scenario<T = unknown> {
  id: number;
  year: number;
  name: string;
  sort: number;
  rev: number;
  data: T;
  createdAt: string;
  updatedAt: string;
}

/** PUT .../scenarios/{sid} */
export interface ScenarioUpdate<T = unknown> {
  rev: number;
  name: string;
  sort?: number;
  data: T;
}

/** A document of any kind, its body typed by its kind (check `kind` to narrow it). */
export type AnyTaxDocument = { [K in DocumentKind]: TaxDocument<DocumentDataByKind[K]> & { kind: K } }[DocumentKind];

/** A plan with its body (strategies in stack order, notes). */
export type Plan = Scenario<PlanData>;

/** GET /api/h/{hid}/y/{year}: everything of one year at once (only the sections saved so far). */
export interface YearBundle {
  year: Year;
  sections: Partial<{ [N in YearSectionName]: Section<SectionDataByName[N]> }>;
  documents: AnyTaxDocument[];
  scenarios: Plan[];
}

/**
 * Why a backup was made: "daily" (automatic, on the first change of a day) and "on close"
 * (automatic, when the household was closed after changes) are the automatic ones, of which the
 * server keeps the newest 14; "manual" (made on request through the API) and "before restore"
 * (the safety copy made before a restore in place) are kept until deleted.
 */
export type BackupReason = 'daily' | 'on close' | 'manual' | 'before restore';

/** A copy of a household file in the server's backups folder (kept when the household is deleted). */
export interface Backup {
  id: string;
  createdAt: string;
  sizeBytes: number;
  reason: BackupReason | (string & {});
}

/** GET /api/backups: a backup in the list of every household's backups, also of deleted households. */
export interface HouseholdBackup extends Backup {
  householdId: string;
  /** The household's name now, or for a deleted household the name saved in its newest backup. */
  householdName: string;
  /** False for a household that was deleted: its backups can only be restored as a new household. */
  householdExists: boolean;
}

/** Mailing address (used by the shared UI kit's AddressBlock). */
export interface Address {
  line1: string;
  line2: string;
  city: string;
  state: string;
  zip: string;
}

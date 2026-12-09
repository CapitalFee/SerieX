// Every MDI window kind (shared by the shell and all modules).
export const WINDOW_KINDS = [
  // household
  'home', 'year', 'people', 'taxTables', 'words', 'about',
  // household files
  'newHousehold', 'openRestore', 'backups', 'householdInfo', 'addYear', 'changeHistory', 'preferences', 'bringIn',
] as const;

export type WindowKind = (typeof WINDOW_KINDS)[number];

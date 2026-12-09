// Household records and their cross-references accept up to 32 lowercase letters, digits, or dashes.
export function newEntryId(): string {
  return crypto.randomUUID().replace(/-/g, '');
}

// Icon of each window kind (workspace tabs, floating window titles, Open windows list).
import { AppWindow, Archive, BookText, CalendarDays, CalendarPlus, FilePlus2, FolderOpen, House, Info, Table2, Users, type LucideIcon } from 'lucide-react';
import type { WindowKind } from '@/windows/kinds';

const ICONS: Partial<Record<WindowKind, LucideIcon>> = {
  home: House,
  year: CalendarDays,
  people: Users,
  taxTables: Table2,
  words: BookText,
  about: Info,
  newHousehold: FilePlus2,
  openRestore: FolderOpen,
  backups: Archive,
  householdInfo: Info,
  addYear: CalendarPlus,
};

/** Icon of a window kind (a generic window icon when none is defined). */
export function kindIcon(kind: WindowKind): LucideIcon {
  return ICONS[kind] ?? AppWindow;
}

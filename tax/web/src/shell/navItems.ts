// Definitions shared by the left navigation and the global search (same design as SerieX Books and
// Payroll): the grouped navigation (Home; the household's years; Household; Reference) and the
// command list of the search box. The steps of a year are not repeated in the navigation: the year
// window's step bar is their map (final screen design, section 2.1).
import {
  Archive,
  BookOpen,
  BookText,
  CalendarDays,
  CalendarPlus,
  CircleHelp,
  Copy,
  DoorClosed,
  FilePlus2,
  FolderOpen,
  House,
  Info,
  Save,
  Table2,
  Trash2,
  Users,
  type LucideIcon,
} from 'lucide-react';
import type { HouseholdSummary } from '@/api/types';
import { openWindow, type WinState } from '@/windows/windowStore';
import type { WindowKind } from '@/windows/kinds';
import { yearTitle } from '@/state/taxYears';
import { openYear, requestCloseHousehold, useSession } from '@/state/session';
import { backUpNow, deleteHouseholdFile, makeCopy } from '@/modules/households/actions';

// ------------------------------------------------------------ navigation

export interface NavEntry {
  id: string;
  label: string;
  /** Window kinds that make this entry look selected when active. */
  kinds: WindowKind[];
  /** Extra test on the active window (e.g. which year it shows). */
  match?: (w: WinState) => boolean;
  /** The year of a year entry (the current year is marked). */
  year?: number;
  open(): void;
}

export interface NavGroup {
  id: string;
  label: string;
  icon: LucideIcon;
  entries: NavEntry[];
  /** Direct link (Home): the group has no entries. */
  open?: () => void;
  /** Kinds (besides the entries') that belong to the group: its icon is tinted when one is active. */
  kinds?: WindowKind[];
}

const win = (kind: WindowKind, props: Record<string, any> = {}) => () => {
  openWindow(kind, props);
};

/** Grouped left navigation for the open household (its years newest first). */
export function buildNav(h: Pick<HouseholdSummary, 'id' | 'name' | 'years'> | null): NavGroup[] {
  const years = [...(h?.years ?? [])].sort((a, b) => b.year - a.year);
  const hid = h?.id ?? '';
  return [
    { id: 'home', label: 'Home', icon: House, entries: [], open: win('home'), kinds: ['home'] },
    {
      id: 'years',
      label: 'Years',
      icon: CalendarDays,
      kinds: ['addYear'],
      entries: years.map<NavEntry>((y) => ({
        id: `year:${y.year}`,
        label: yearTitle(y.year, y.kind),
        kinds: ['year'],
        year: y.year,
        match: (w) => w.props.year === y.year,
        open: () => openYear(y.year),
      })),
    },
    {
      id: 'household',
      label: 'Household',
      icon: Users,
      entries: [
        { id: 'people', label: 'People and dependents', kinds: ['people'], open: win('people') },
        { id: 'householdInfo', label: 'Household information', kinds: ['householdInfo'], open: () => hid && openWindow('householdInfo', { hid }) },
        { id: 'backups', label: 'Backups', kinds: ['backups'], open: () => hid && openWindow('backups', { hid, name: h?.name }) },
      ],
    },
    {
      id: 'reference',
      label: 'Reference',
      icon: BookOpen,
      entries: [
        { id: 'taxTables', label: 'Tax tables and sources', kinds: ['taxTables'], open: win('taxTables') },
        { id: 'words', label: 'Words and meanings', kinds: ['words'], open: win('words') },
      ],
    },
  ];
}

/** True when the navigation entry matches the active window. */
export function entryMatches(e: NavEntry, w: WinState | null): boolean {
  if (!w || !e.kinds.includes(w.kind)) return false;
  return e.match ? e.match(w) : true;
}

// ------------------------------------------------------------ search actions

export interface ActionDef {
  id: string;
  label: string;
  /** Extra words that find the action (lower case). */
  keywords: string;
  icon: LucideIcon;
  run(): void;
}

const act = (id: string, label: string, keywords: string, icon: LucideIcon, run: () => void): ActionDef => ({ id, label, keywords, icon, run });

/** Commands offered by the global search for the open household. */
export function buildActions(): ActionDef[] {
  const h = useSession.getState().household;
  if (!h) return [];
  const ref = { id: h.id, name: h.name, years: h.years };
  return [
    act('home', 'Home', 'home overview household years start page', House, win('home')),
    act('people', 'People and dependents', 'people spouse children dependents family names birth', Users, win('people')),
    act('backUp', 'Back up now', 'backup save copy safety download file export usb sxt', Save, () => void backUpNow(h.id, h.name)),
    act('backups', 'Backups', 'restore backup earlier copy undo automatic', Archive, win('backups', { hid: h.id, name: h.name })),
    act('info', 'Household information', 'rename name household details size', Info, win('householdInfo', { hid: h.id })),
    act('copy', 'Make a copy of this household', 'copy duplicate clone', Copy, () => void makeCopy(ref)),
    act('addYear', 'Add a year', 'add new year 2025 2026 2027 planning return', CalendarPlus, win('addYear', { hid: h.id })),
    act('newHousehold', 'New household', 'new start create household family', FilePlus2, win('newHousehold')),
    act('openRestore', 'Open or restore a household', 'open restore file upload backup sxt', FolderOpen, win('openRestore')),
    act('taxTables', 'Tax tables and sources', 'tax tables amounts sources irs revenue procedure forms draft', Table2, win('taxTables')),
    act('words', 'Words and meanings', 'glossary words meanings terms explain', BookText, win('words')),
    act('help', 'SerieX Tax help', 'help getting started keyboard shortcuts', CircleHelp, win('about', { help: true })),
    act('close', 'Close household', 'close exit start screen', DoorClosed, () => void requestCloseHousehold()),
    act('delete', 'Delete this household', 'delete remove household file', Trash2, () => void deleteHouseholdFile(ref)),
  ];
}

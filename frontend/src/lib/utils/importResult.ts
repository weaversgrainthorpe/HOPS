import { formatCount, countWords } from './formatCount';
/** Response of POST /api/config/import. */
export interface ImportResult {
  success: boolean;
  message: string;
  /** Embedded assets (icons/backgrounds) that could not be written. */
  assetsFailed?: string[];
  /** Auto-match icons was ticked but couldn't run (the cause is in Settings › Logs, never in the answer). */
  iconMatchFailed?: boolean;
  /** Items in the file that were not dashboards and were left out. */
  skipped?: string[] | null;
  /** Folders stored below their smallest open box, made bigger on import (one line each; nothing to do). */
  foldersEnlarged?: string[] | null;
  /** The pre-import backup failed (the import went through anyway). */
  warning?: string;
  /** What another dashboard's file had that HOPS couldn't bring in (one line per kind). */
  notCarried?: string[] | null;
  /** Per imported dashboard, the fields HOPS doesn't recognise: kept, but not used (one line each). */
  unknownFields?: string[] | null;
  /** What was added, replaced, kept alongside (renamed) and skipped. */
  summary?: ImportSummary;
}

/** The stored dashboard an imported one has the same name as. */
export interface ImportClash {
  id: string;
  name: string;
  path: string;
}

/** One dashboard of the file, from POST /api/config/import with preview=true. */
export interface ImportPreviewRow {
  index: number;
  name: string;
  path: string;
  tabs: number;
  clash: ImportClash | null;
  /** Which of its fields HOPS doesn't recognise (they are imported, but not used); absent when none. */
  unknownFields?: string;
  /** Where it will be once added, when its own address is taken or is a HOPS page; and by what. */
  movesTo?: string;
  takenBy?: string;
  /** Its pictures on other sites that will be copied into HOPS as it is imported. */
  copyBackgrounds?: number;
  copyIcons?: number;
}

/**
 * The pictures the import will copy in, counted only for the dashboards not skipped (fix round 2,
 * M8). Without per-dashboard counts (an older answer), the file's own total.
 */
export function copyInFor(p: ImportPreview, choices: readonly (ImportChoice | null)[]): { backgrounds: number; icons: number } {
  if (!p.dashboards.some((d) => d.copyBackgrounds !== undefined || d.copyIcons !== undefined)) {
    return { backgrounds: p.copyIn?.backgrounds ?? 0, icons: p.copyIn?.icons ?? 0 };
  }
  let backgrounds = 0;
  let icons = 0;
  p.dashboards.forEach((d, i) => {
    if (choices[i] === 'skip') return;
    backgrounds += d.copyBackgrounds ?? 0;
    icons += d.copyIcons ?? 0;
  });
  return { backgrounds, icons };
}

/** What an import brings in (the server's countImport: the preview's and the import's are the same). */
export interface ImportCounts {
  dashboards: number;
  tabs: number;
  folders: number;
  /** Every tile, notes included. */
  tiles: number;
  notes: number;
  /** The tiles' icons: Font Awesome (built in), any other icon or picture, and the generic icon. */
  fontAwesome: number;
  otherIcons: number;
  generic: number;
  /** Tiles in the Links folder made from another dashboard's header links. */
  links: number;
}

export interface ImportPreview {
  preview: true;
  format: string;
  /** What kind of file it is: "A Homer file", "A Heimdall database (app.sqlite)", "A HOPS export"… */
  kind?: string;
  counts?: ImportCounts;
  dashboards: ImportPreviewRow[];
  notCarried?: string[] | null;
  /** Pictures on other sites HOPS will copy in as it imports (Task 155/156). */
  copyIn?: { backgrounds?: number; icons?: number } | null;
}

const count = countWords;

/**
 * How many tiles, and how many of them are notes: "8 tiles, 1 of them a note" (THE one wording: Import's
 * preview and Check database's What was checked both use it). tiles counts every tile, notes included.
 */
export function tilesWords(tiles: number, notes: number): string {
  const ofThem = notes ? (notes === 1 ? ', 1 of them a note' : `, ${formatCount(notes)} of them notes`) : '';
  return `${count(tiles, 'tile')}${ofThem}`;
}

/** The preview as the Import dialog says it: what kind of file, what comes in, its icons, what is left out. */
export interface PreviewReading {
  kind: string;
  bringIn: string[];
  icons: string[];
  leaveOut: string[];
  /** "3 backgrounds and 5 icons at web addresses on other sites: HOPS tries once…", or null (Task 195). */
  copyIn: string | null;
  /** How many pictures the import will copy in (for "Importing and copying n pictures into HOPS…"). */
  copyTotal: number;
}

/** The preview's line for the pictures HOPS will copy in from other sites, or null when none. */
export function copyInLine(c: ImportPreview['copyIn']): string | null {
  const parts: string[] = [];
  if (c?.backgrounds) parts.push(count(c.backgrounds, 'background'));
  if (c?.icons) parts.push(count(c.icons, 'icon'));
  if (!parts.length) return null;
  const one = (c?.backgrounds ?? 0) + (c?.icons ?? 0) === 1;
  return `${parts.join(' and ')} ${one ? 'at a web address on another site' : 'at web addresses on other sites'}: HOPS tries once to copy ${one ? 'it' : 'each'} into HOPS, and removes any it can't (listed on Settings › Database › Removed pictures)`;
}

/** What the dialog says while it imports. */
export function importingText(copyTotal: number): string {
  return copyTotal > 0 ? `Importing and copying ${count(copyTotal, 'picture')} into HOPS…` : 'Importing…';
}

/** HOPS's reading of a file, in plain lines (one each), from the dry run. */
export function previewReading(p: ImportPreview, autoMatchIcons = false): PreviewReading {
  const bringIn: string[] = [];
  const icons: string[] = [];
  const names = p.dashboards.map((d) => d.name);
  bringIn.push(`${count(names.length, 'dashboard')}: ${names.join(', ')}`);
  const c = p.counts;
  if (c) {
    bringIn.push(`${count(c.tabs, 'tab')}, ${count(c.folders, 'folder')} and ${tilesWords(c.tiles, c.notes)}`);
    if (c.links) bringIn.push(`${count(c.links, 'link')} from the page's header, as tiles in a Links folder`);
    if (c.fontAwesome) icons.push(`${count(c.fontAwesome, 'icon')} from Font Awesome, which is built into HOPS (they show with no internet)`);
    if (c.otherIcons) icons.push(`${count(c.otherIcons, 'icon')} brought in as they are`);
    if (c.generic) {
      icons.push(
        `${count(c.generic, 'tile')} with the generic icon${autoMatchIcons ? ' (Auto-match icons looks for a better one by its name when you import)' : ''}`
      );
    }
  }
  const copyTotal = (p.copyIn?.backgrounds ?? 0) + (p.copyIn?.icons ?? 0);
  return { kind: p.kind || p.format, bringIn, icons, leaveOut: p.notCarried ?? [], copyIn: copyInLine(p.copyIn), copyTotal };
}

/** add for a new name; replace, keep (both) or skip for a name already used. */
export type ImportChoice = 'add' | 'replace' | 'keep' | 'skip';

export interface ImportSummary {
  added: string[];
  replaced: string[];
  renamed: { from: string; to: string }[];
  skipped: string[];
}

/** A new name starts as Add; a clash starts with no choice, so the admin picks one. */
export function initialChoices(rows: ImportPreviewRow[]): (ImportChoice | null)[] {
  return rows.map((r) => (r.clash ? null : 'add'));
}

/** True when every dashboard has a choice and at least one is not Skip. */
export function choicesReady(rows: ImportPreviewRow[], choices: (ImportChoice | null)[]): boolean {
  return rows.length > 0 && rows.every((_, i) => choices[i] != null) && !allSkipped(choices);
}

/** True when every dashboard has been set to Skip, so nothing would be imported. */
export function allSkipped(choices: (ImportChoice | null)[]): boolean {
  return choices.length > 0 && choices.every((c) => c === 'skip');
}

/** The summary as one line per kind of change (none when nothing changed). */
export function summaryLines(s: ImportSummary): string[] {
  const out: string[] = [];
  if (s.added.length) out.push(`Added: ${s.added.join(', ')}`);
  if (s.replaced.length) out.push(`Replaced: ${s.replaced.join(', ')}`);
  for (const r of s.renamed) out.push(`Kept both: ${r.from}, the new one is "${r.to}"`);
  if (s.skipped.length) out.push(`Skipped: ${s.skipped.join(', ')}`);
  return out;
}

/** The Check these line when Auto-match icons couldn't run (review 3.6c list r5, R5-1): once, in plain words. */
export const ICON_MATCH_FAILED =
  "Auto-match icons didn't run, because HOPS couldn't read its own icons, so the new tiles keep the icons the file gave " +
  'them. To give a tile a better icon: open its dashboard, click the pencil in the top bar, then the tile\'s pencil, and ' +
  "click Edit icon. Settings › Logs says why HOPS couldn't read them.";

/**
 * What an import changed that needs nothing from the admin (a folder made bigger to fit what is in it): shown with the
 * import's success, never as a problem (controller, 2026-12-06, review 3.6c list r5, R5-4: R29 severity).
 */
export function importNotes(r: ImportResult): string[] {
  return [...(r.foldersEnlarged ?? [])];
}

/**
 * The parts of an import that did not fully succeed. Non-empty means the
 * import must be shown as a warning (never as a plain success), so a
 * partially-applied import cannot pass for a complete one.
 */
export function importProblems(r: ImportResult): string[] {
  const out: string[] = [];
  const failed = r.assetsFailed ?? [];
  if (failed.length > 0) {
    out.push(`${countWords(failed.length, 'picture')} from the file couldn't be added: ${failed.join('; ')}`);
  }
  if (r.iconMatchFailed) {
    out.push(ICON_MATCH_FAILED);
  }
  const skipped = r.skipped ?? [];
  if (skipped.length > 0) {
    out.push(`Left out ${countWords(skipped.length, 'thing')} from the file: ${skipped.join('; ')}`);
  }
  // Changed from the file, so shown (never a self-closing success).
  for (const line of r.notCarried ?? []) out.push(line);
  for (const line of r.unknownFields ?? []) out.push(line);
  if (r.warning) {
    out.push(r.warning);
  }
  return out;
}

/** The line above the import's rows: how many dashboards the file has, how many have a name already in use, and what
 * to do. Its own function so its counts over 999 are tested without drawing that many rows (review 3.6c list r3, P13). */
export function importFileDescription(dashboards: readonly { clash: unknown }[]): string {
  const clashes = dashboards.filter((d) => d.clash).length;
  const clash = clashes === 0 ? '' :
    `${clashes === 1 ? 'One has' : `${formatCount(clashes)} have`} the same name as a dashboard you already have. Choose what to do with ${clashes === 1 ? 'it' : 'each'}. `;
  return `${countWords(dashboards.length, 'dashboard')} in this file. ${clash}Choose Skip for any you don't want. Nothing changes until you click Import.`;
}

import { formatCount, countWords } from './formatCount';
import { LOGS_HAVE_REASON } from './reportWhere';
/** Response of POST /api/config/import. */
export interface ImportResult {
  success: boolean;
  message: string;
  /** Each picture of the file that couldn't be added and that the dashboards used, one plain line each (the server
   * words it: name, why, where it was used and what shows there now, what to do; review 3.6c list r10, R10-7; r11,
   * R11-2). */
  assetsFailed?: string[];
  /** Auto-match icons was ticked but couldn't run (the cause is in Settings › Logs, never in the answer). */
  iconMatchFailed?: boolean;
  /** Folders stored below their smallest open box, made bigger on import (one line each; nothing to do). */
  foldersEnlarged?: string[] | null;
  /** Tiles whose size HOPS doesn't know, now Medium (one line each; changed, nothing lost). */
  tilesResized?: string[] | null;
  /** The pre-import backup failed (the import went through anyway). */
  warning?: string;
  /** What another dashboard's file had that HOPS couldn't bring in (one line per kind). */
  notCarried?: string[] | null;
  /** Per imported dashboard, the settings HOPS doesn't know: kept, but nothing uses them (one line each). */
  unknownFields?: string[] | null;
  /** HOPS 2's settings in the file that need nothing (the server's store says which; review 3.6c list r10, R10-2). */
  v2NothingToDo?: string[] | null;
  /** What the other dashboard's file had that couldn't come across and needs nothing (review 3.6c list r15, R15-1). */
  notCarriedNothingToDo?: string[] | null;
  /** Each picture of the file that couldn't be added but that nothing imported shows (the server words it, ending
   * "Nothing to do."; review 3.6c list r11, R11-2; r12, R12-2; r13, R13-8). */
  assetsUnused?: string[] | null;
  /** What was added, replaced, kept alongside (renamed) and skipped; the message says it in words, the one place the
   * dialog shows it (review 3.6c list r9, R9-3). */
  summary?: ImportSummary;
  /** What the conversion of an older file (or another app's) changed that is worth a look (the server words them). */
  changes?: string[] | null;
  /** What the conversion changed that needs nothing (each ends "Nothing to do."). */
  changesNothingToDo?: string[] | null;
  /** The tiles Auto-match icons gave an icon. */
  iconsMatched?: number;
}

/** The stored dashboard an imported one has the same name as. */
export interface ImportClash {
  id: string;
  name: string;
  path: string;
  /** Its revision when the preview read it: a Replace is refused if it changed since. */
  revision?: number;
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
  /** What it will be called and where once added, and why, when its own name or address is taken or is a HOPS page (one sentence). */
  addsAs?: string;
  /** Its pictures on other sites that will be copied into HOPS as it is imported. */
  copyBackgrounds?: number;
  copyIcons?: number;
  /** The tiles Auto-match icons would give an icon (the import's own count). */
  iconsMatched?: number;
}

/** The clash each dashboard had when checked ('' for none), sent with the choices. */
export function importTargets(rows: readonly ImportPreviewRow[]): string[] {
  return rows.map((r) => r.clash?.id ?? '');
}

/** The name the preview showed for each dashboard of the file, sent with the choices. */
export function importNames(rows: readonly ImportPreviewRow[]): string[] {
  return rows.map((r) => r.name);
}

/** The revision of each clash when checked (0 for none), sent with the choices. */
export function importRevisions(rows: readonly ImportPreviewRow[]): number[] {
  return rows.map((r) => r.clash?.revision ?? 0);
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

/** What an import brings in (the server's store.ImportCounts: the preview's and the import's are the same). */
export interface ImportCounts {
  dashboards: number;
  tabs: number;
  folders: number;
  /** Every tile, notes included. */
  tiles: number;
  notes: number;
  /** The tiles' icons: Font Awesome (built in), any other icon or picture, and the plain icon. */
  fontAwesome: number;
  otherIcons: number;
  generic: number;
  /** Tiles in the Links folder made from another dashboard's header links. */
  links: number;
}

export interface ImportPreview {
  preview: true;
  /** What kind of file it is: "A Homer file", "A Heimdall database (app.sqlite)", "A HOPS 3 export"… THE one name,
   * which the import's result leads with too (server importKinds; review 3.6c list r9, R9-4). */
  kind: string;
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
  // Names in double quotes (R7; review 3.6c list r10, R10-10).
  bringIn.push(`${count(names.length, 'dashboard')}: ${names.map((n) => `"${n}"`).join(', ')}`);
  const c = p.counts;
  if (c) {
    bringIn.push(`${count(c.tabs, 'tab')}, ${count(c.folders, 'folder')} and ${tilesWords(c.tiles, c.notes)}`);
    if (c.links) bringIn.push(`${count(c.links, 'link')} from the page's header, as tiles in a Links folder`);
    if (c.fontAwesome) icons.push(`${count(c.fontAwesome, 'icon')} from Font Awesome, which is built into HOPS (they show with no internet)`);
    if (c.otherIcons) icons.push(`${count(c.otherIcons, 'icon')} brought in as they are`);
    if (c.generic) {
      icons.push(
        `${count(c.generic, 'tile')} with the plain icon${autoMatchIcons ? ' (Auto-match icons looks for a better one by its name when you import)' : ''}`
      );
    }
  }
  const matched = p.dashboards.reduce((n, d) => n + (d.iconsMatched ?? 0), 0);
  if (autoMatchIcons && matched > 0) {
    icons.push(`Auto-match icons gives ${count(matched, 'tile')} an icon that matches ${matched === 1 ? 'its name' : 'their names'} when you import`);
  }
  const copyTotal = (p.copyIn?.backgrounds ?? 0) + (p.copyIn?.icons ?? 0);
  return { kind: p.kind, bringIn, icons, leaveOut: p.notCarried ?? [], copyIn: copyInLine(p.copyIn), copyTotal };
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

/** The Check these line when Auto-match icons couldn't run (review 3.6c list r5, R5-1): once, in plain words. */
export const ICON_MATCH_FAILED =
  "Auto-match icons didn't run, because HOPS couldn't read its own icons, so the new tiles keep the icons the file gave " +
  'them. To give a tile a better icon: open its dashboard, click the pencil in the top bar, then the tile\'s pencil, and ' +
  `click Edit icon. ${LOGS_HAVE_REASON}.`;

/*
 * The Import dialog's lines are in three groups, by what each needs from the admin (R29 severity; review 3.6c list r9,
 * R9-1), each under its own heading (app.css .line-group), the same headings the notices use; the server's message
 * counts each group and names its heading:
 * - Check these (importProblems; the amber box): something did not come across or needs the admin: pictures that
 *   couldn't be added, Auto-match icons didn't run, what another file or HOPS 2 had that couldn't come across
 *   (notCarried), and the server's warning.
 * - You may want to look at (importNotes; no colour change): changed, nothing lost, worth a look: tiles whose size
 *   became Medium, folders made bigger.
 * - Nothing to do (importNothingToDo): kept or tidied, nothing the admin sees changed: settings HOPS doesn't know,
 *   kept as they were, HOPS 2's settings that change nothing you see (v2NothingToDo), the other dashboard's notes
 *   that need nothing (notCarriedNothingToDo), and pictures of the file that couldn't be added but that nothing
 *   imported shows (assetsUnused).
 * Every line ends with a full stop (review 3.6c list r9, R9-5).
 */

/**
 * What an import changed that is worth a look, with nothing lost (tiles now Medium, folders made bigger): shown with
 * the import's success, never as a problem (controller, 2026-12-06, review 3.6c list r5, R5-4: R29 severity).
 */
export function importNotes(r: ImportResult): string[] {
  return [...(r.tilesResized ?? []), ...(r.foldersEnlarged ?? []), ...(r.changes ?? [])];
}

/** What an import kept as it was, or couldn't keep with nothing the admin sees changed (settings HOPS doesn't know;
 * HOPS 2's settings and the other dashboard's notes that need nothing; pictures nothing used). */
export function importNothingToDo(r: ImportResult): string[] {
  return [
    ...(r.unknownFields ?? []),
    ...(r.changesNothingToDo ?? []),
    ...(r.v2NothingToDo ?? []),
    ...(r.notCarriedNothingToDo ?? []),
    ...(r.assetsUnused ?? [])
  ];
}

/**
 * The parts of an import that did not fully succeed (Check these). Non-empty means the
 * import must be shown as a warning (never as a plain success), so a
 * partially-applied import cannot pass for a complete one.
 */
export function importProblems(r: ImportResult): string[] {
  const out: string[] = [];
  // One line per picture, as the server words it (review 3.6c list r10, R10-7).
  for (const line of r.assetsFailed ?? []) out.push(line);
  if (r.iconMatchFailed) {
    out.push(ICON_MATCH_FAILED);
  }
  // Changed from the file, so shown (never a self-closing success).
  for (const line of r.notCarried ?? []) out.push(line);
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

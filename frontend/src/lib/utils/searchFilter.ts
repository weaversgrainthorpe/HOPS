import { SEARCH_KINDS, type KindCounts, type SearchKind } from './searchIndex';
import { countWords } from './formatCount';

/**
 * The search dialog's type filter (Task 44): chips for Tabs, Folders and Tiles, each on or off, and
 * All, which turns all three on. At least one stays on: the filter is never empty, so it can never
 * silently hide every result. The choice is remembered per browser (no accounts).
 */
export const KINDS_KEY = 'hops_search_types';

const PLURAL: Record<SearchKind, string> = { tab: 'tabs', folder: 'folders', tile: 'tiles' };
const SINGULAR: Record<SearchKind, string> = { tab: 'tab', folder: 'folder', tile: 'tile' };
/** The chip labels. */
export const KIND_LABEL: Record<SearchKind, string> = { tab: 'Tabs', folder: 'Folders', tile: 'Tiles' };

export const allKinds = (): Set<SearchKind> => new Set(SEARCH_KINDS);
export const allOn = (on: ReadonlySet<SearchKind>): boolean => SEARCH_KINDS.every((k) => on.has(k));

/** The remembered choice; all three when nothing (or nothing usable) is stored, or storage throws. */
export function loadKinds(): Set<SearchKind> {
  try {
    const raw = localStorage.getItem(KINDS_KEY);
    if (raw === null) return allKinds();
    const v: unknown = JSON.parse(raw);
    const on = new Set(SEARCH_KINDS.filter((k) => Array.isArray(v) && v.includes(k)));
    return on.size > 0 ? on : allKinds();
  } catch {
    return allKinds();
  }
}

/** Remember the choice in this browser; when storage is missing or throws it still applies to this search. */
export function saveKinds(on: ReadonlySet<SearchKind>): void {
  try {
    localStorage.setItem(KINDS_KEY, JSON.stringify(SEARCH_KINDS.filter((k) => on.has(k))));
  } catch {
    // nsf: allow The choice isn't remembered in this browser, but it still applies to this search.
  }
}

/** Tick or untick one type. Unticking the last one on is refused (`refused`), and the filter is unchanged. */
export function toggleKind(on: ReadonlySet<SearchKind>, kind: SearchKind): { next: Set<SearchKind>; refused: boolean } {
  const next = new Set(on);
  if (next.has(kind)) {
    if (next.size === 1) return { next, refused: true };
    next.delete(kind);
  } else {
    next.add(kind);
  }
  return { next, refused: false };
}

/** Why the last chip on can't be unticked (its tooltip, and the note after a refused click). */
export function lastKindReason(kind: SearchKind): string {
  return `${KIND_LABEL[kind]} stays on: search needs at least one type. Tick another type first.`;
}

/** "tabs, folders or tiles" / "folders or tiles" / "tiles". */
function orList(words: string[]): string {
  return words.length < 2 ? (words[0] ?? '') : `${words.slice(0, -1).join(', ')} or ${words[words.length - 1]}`;
}
function andList(words: string[]): string {
  return words.length < 2 ? (words[0] ?? '') : `${words.slice(0, -1).join(', ')} and ${words[words.length - 1]}`;
}

/**
 * For the search box's screen-reader description: which types the results are limited to, e.g.
 * "only tabs and tiles are shown", or '' when every type is on.
 */
export function kindFilterNote(on: ReadonlySet<SearchKind>): string {
  if (SEARCH_KINDS.every((k) => on.has(k))) return '';
  return `only ${andList(SEARCH_KINDS.filter((k) => on.has(k)).map((k) => PLURAL[k]))} are shown`;
}

/**
 * The no-results wording. `what`: the types that are on ("tabs, folders or tiles"). `hidden`: what
 * matches under the types that are off, e.g. "1 tab matches (Tabs is off)", or '' when nothing does.
 */
export function noMatchParts(on: ReadonlySet<SearchKind>, counts: KindCounts): { what: string; hidden: string } {
  const what = orList(SEARCH_KINDS.filter((k) => on.has(k)).map((k) => PLURAL[k]));
  const off = SEARCH_KINDS.filter((k) => !on.has(k) && counts[k] > 0);
  if (off.length === 0) return { what, hidden: '' };
  const parts = off.map((k) => countWords(counts[k], SINGULAR[k], PLURAL[k]));
  const verb = off.length === 1 && counts[off[0]] === 1 ? 'matches' : 'match';
  const offNames = andList(off.map((k) => KIND_LABEL[k]));
  return { what, hidden: `${andList(parts)} ${verb} (${offNames} ${off.length === 1 ? 'is' : 'are'} off)` };
}

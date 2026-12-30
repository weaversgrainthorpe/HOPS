import { formatCount } from '#lib/utils/formatCount.ts';
// What an export left out. The server says how many pictures of yours the file uses but couldn't carry, and names
// the first of them, in the X-HOPS-Missing-Assets response header, which the page reads because a download can't
// show a warning of its own.

/** A picture of yours an export couldn't carry: its list, its name (null when HOPS couldn't name it) and why. */
export interface MissingAsset {
  list: 'icons' | 'backgrounds' | null;
  name: string | null;
  reason: string;
}

export const MISSING_ASSETS_HEADER = 'X-HOPS-Missing-Assets';

/**
 * Every picture an export left out, as the server says it: how many, every list they are in, and the first of them
 * by name (the header is kept small for a reverse proxy, so it names a few and counts the rest).
 */
export interface MissingAssets {
  count: number;
  lists: Array<'icons' | 'backgrounds' | null>;
  named: MissingAsset[];
}

const listOf = (l: unknown): 'icons' | 'backgrounds' | null => (l === 'icons' || l === 'backgrounds' ? l : null);

/**
 * The missing pictures the header says (URL-escaped JSON: count, lists, named). A header that can't be read is
 * itself reported as one picture, never taken as "nothing missing".
 */
export function missingAssetsFromHeader(header: string | null): MissingAssets {
  if (!header) return { count: 0, lists: [], named: [] };
  try {
    const all: unknown = JSON.parse(decodeURIComponent(header));
    const a = all as { count?: unknown; lists?: unknown; named?: unknown } | null;
    if (a && typeof a.count === 'number' && Number.isInteger(a.count) && a.count > 0 && Array.isArray(a.lists) && Array.isArray(a.named)) {
      const named = a.named.map((m) => ({
        list: listOf(m?.list),
        name: typeof m?.name === 'string' && m.name.trim() !== '' ? m.name : null,
        reason: typeof m?.reason === 'string' ? m.reason : 'could not be read'
      }));
      const lists = a.lists.length > 0 ? a.lists.map(listOf) : [null];
      return { count: Math.max(a.count, named.length), lists, named };
    }
  } catch {
    // nsf: allow An answer that can't be read is reported below.
  }
  return { count: 1, lists: [null], named: [{ list: null, name: null, reason: "the server's list of left-out pictures couldn't be read" }] };
}

/** One missing picture as the warning names it: the kind of picture and its name in double quotes. */
export function missingAssetLabel(m: MissingAsset): string {
  if (m.name === null) return "a picture HOPS couldn't name";
  const kind = m.list === 'icons' ? 'icon' : m.list === 'backgrounds' ? 'background' : 'picture';
  return `the ${kind} "${m.name}"`;
}

/**
 * The warning for an export that left pictures out, and what to do (naming only the Settings pages they are on), or
 * null when nothing is missing: from the server's header (MissingAssets), or from every missing picture (a list).
 */
export function missingAssetsWarning(missing: MissingAssets | MissingAsset[]): string | null {
  const all: MissingAssets = Array.isArray(missing) ? { count: missing.length, lists: missing.map((m) => m.list), named: missing } : missing;
  if (all.count === 0) return null;
  const n = all.count;
  const shown = all.named.slice(0, 5);
  // The header may name none (names too long to fit it): then the warning only counts them.
  const names = shown.map((m) => `${missingAssetLabel(m)} (${m.reason})`).join('; ');
  const more = shown.length === 0 ? '' : n > shown.length ? `; and ${formatCount(n - shown.length)} more` : '';
  const which = shown.length === 0 ? '' : `: ${names}${more}`;
  const lists = new Set(all.lists);
  const pages =
    lists.size === 1 && lists.has('icons')
      ? 'Settings › Icons'
      : lists.size === 1 && lists.has('backgrounds')
        ? 'Settings › Backgrounds'
        : 'Settings › Icons or Settings › Backgrounds';
  const them = n === 1 ? 'it' : 'them';
  return `Exported, but ${formatCount(n)} ${n === 1 ? "picture couldn't be read and is" : "pictures couldn't be read and are"} not in the file${which}. Everything else is in the file. To put ${them} in, upload ${them} again on ${pages}, then export again.`;
}

export const IMPORT_WARNING_HEADER = 'X-HOPS-Import-Warning';

/**
 * Why the export couldn't be imported back as it is (too big for the import limits), from the
 * URL-escaped header, or null when it can. A header that can't be read still warns.
 */
export function importWarningFromHeader(header: string | null): string | null {
  if (!header) return null;
  try {
    return decodeURIComponent(header);
  } catch {
    return "Exported, but HOPS may not be able to import this file back (the server's warning couldn't be read).";
  }
}

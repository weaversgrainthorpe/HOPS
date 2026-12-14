import { formatCount } from '$lib/utils/formatCount';
// What an export left out. The server names each picture of yours the file uses but couldn't carry in the
// X-HOPS-Missing-Assets response header, which the page reads because a download can't show a warning of its own.

/** A picture of yours an export couldn't carry: its list, its name (null when HOPS couldn't name it) and why. */
export interface MissingAsset {
  list: 'icons' | 'backgrounds' | null;
  name: string | null;
  reason: string;
}

export const MISSING_ASSETS_HEADER = 'X-HOPS-Missing-Assets';

/**
 * The missing pictures named by the header (URL-escaped JSON). A header that can't be read is
 * itself reported as one entry, never taken as "nothing missing".
 */
export function missingAssetsFromHeader(header: string | null): MissingAsset[] {
  if (!header) return [];
  try {
    const list: unknown = JSON.parse(decodeURIComponent(header));
    if (Array.isArray(list)) {
      return list.map((m) => ({
        list: m?.list === 'icons' || m?.list === 'backgrounds' ? m.list : null,
        name: typeof m?.name === 'string' && m.name.trim() !== '' ? m.name : null,
        reason: typeof m?.reason === 'string' ? m.reason : 'could not be read'
      }));
    }
  } catch {
    // nsf: allow An answer that can't be read is reported below.
  }
  return [{ list: null, name: null, reason: "the server's list of left-out pictures couldn't be read" }];
}

/** One missing picture as the warning names it: the kind of picture and its name in double quotes. */
export function missingAssetLabel(m: MissingAsset): string {
  if (m.name === null) return "a picture HOPS couldn't name";
  const kind = m.list === 'icons' ? 'icon' : m.list === 'backgrounds' ? 'background' : 'picture';
  return `the ${kind} "${m.name}"`;
}

/** The warning for an export that left pictures out, and what to do (naming only the Settings pages they are on), or null when nothing is missing. */
export function missingAssetsWarning(missing: MissingAsset[]): string | null {
  if (missing.length === 0) return null;
  const n = missing.length;
  const names = missing.slice(0, 5).map((m) => `${missingAssetLabel(m)} (${m.reason})`).join('; ');
  const more = n > 5 ? `; and ${formatCount(n - 5)} more` : '';
  const lists = new Set(missing.map((m) => m.list));
  const pages =
    lists.size === 1 && lists.has('icons')
      ? 'Settings › Icons'
      : lists.size === 1 && lists.has('backgrounds')
        ? 'Settings › Backgrounds'
        : 'Settings › Icons or Settings › Backgrounds';
  const them = n === 1 ? 'it' : 'them';
  return `Exported, but ${formatCount(n)} ${n === 1 ? "picture couldn't be read and is" : "pictures couldn't be read and are"} not in the file: ${names}${more}. Everything else is in the file. To put ${them} in, upload ${them} again on ${pages}, then export again.`;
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

/**
 * A background's picture is a pointer, as the server sends it (phase 3.2b step 13): a built-in's key
 * ("preset:<file>") or "yours:<id>". This draws one: a built-in by its key, one of yours from the dashboard's
 * `backgrounds` entries as the server sent them. Nothing here is stored or sent: the pointer is held and saved as it
 * is. A background itself is absent ("use what's behind"), or `{ kind: 'colour' | 'picture' | 'slideshow', … }`.
 */
import { getContext, setContext } from 'svelte';
import type { PictureEntry } from '$lib/generated/wire';

const PRESET = 'preset:';
const PRESET_PATH = '/presets/';

/** Where a pointer's entry is looked for, in order: the drawn dashboard's own, then every stored dashboard's. */
export type PictureEntryLists = readonly (readonly PictureEntry[] | undefined)[];

/** The address a picture pointer is drawn from, or '' when this HOPS can't draw it (no entry or no address). */
export function pictureAddress(pointer: string | undefined, lists: PictureEntryLists = []): string {
  const p = (pointer ?? '').trim();
  if (!p) return '';
  let entry: PictureEntry | undefined;
  for (const l of lists) if (!entry) entry = l?.find((e) => e.ref === p);
  if (entry) return entry.address ?? '';
  // A built-in is drawn by its key (one just picked is not in the entries until the next read).
  if (p.startsWith(PRESET)) return `${PRESET_PATH}${p.slice(PRESET.length)}`;
  return '';
}

/**
 * The picture list's choice as a pointer: a built-in by its key. Any other picture (yours, an upload, From
 * address) is refused until phase 3.4 moves the picker over (`refused`), and nothing changes.
 */
export function pickedPicture(address: string): { pointer?: string; refused?: true } {
  const m = /^\/presets\/([^/?]+)$/.exec(address.trim());
  return m ? { pointer: `${PRESET}${m[1]}` } : { refused: true };
}

/**
 * The refusal, in the icon picker's words (with the background screens' one word): what, naming what it is for, and
 * where the usable choices are (R5): the Built-in backgrounds list, and the level's own "none" choice.
 */
export const pickedBackgroundRefusal = (what: string, none: string): string =>
  `HOPS can't save that background for ${what} yet. Pick one from Built-in backgrounds, or choose ${none}.`;

/** The entry lists a component draws from: the drawn dashboard's (the draft while editing), then the stored ones'. */
export function pictureEntryLists(own: readonly PictureEntry[] | undefined, cfg: { dashboards?: unknown[] } | null | undefined): PictureEntryLists {
  const stored = (cfg?.dashboards ?? []).map((d) => (d as { backgrounds?: PictureEntry[] } | null)?.backgrounds);
  return [own, ...stored];
}

const ENTRIES = 'hops.backgroundEntries';

/** Dashboard gives its items and dialogs the dashboard's background entries. */
export function provideBackgroundEntries(get: () => readonly PictureEntry[] | undefined): void {
  setContext(ENTRIES, get);
}

/** The drawn dashboard's background entries (none outside a dashboard). */
export function backgroundEntriesGetter(): () => readonly PictureEntry[] | undefined {
  return getContext<(() => readonly PictureEntry[] | undefined) | undefined>(ENTRIES) ?? (() => undefined);
}

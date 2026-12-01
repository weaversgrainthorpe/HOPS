/**
 * A dashboard's icon is ONE pointer, as the server sends it (phase 3.2b step 12): absent (a tile's default icon; no
 * icon for a note, folder or tab), "none" (No icon), a built-in's key ("mdi:home", "app:plex"), or "yours:<id>" (one
 * of your icons). This draws it: a built-in by its key, one of yours from the dashboard's `icons` entries as the
 * server sent them. Nothing here is stored or sent: the pointer is held and saved as it is.
 */
import { getContext, setContext } from 'svelte';
import type { PictureEntry } from '$lib/generated/wire';
import { DASHBOARD_ICON_PREFIX } from '$lib/utils/iconSuggest';

export const NO_ICON = 'none';
const APP = 'app:';
const YOURS = 'yours:';

export const isYoursIcon = (p: string | undefined): boolean => !!p && p.startsWith(YOURS);
export const isAppIcon = (p: string | undefined): boolean => !!p && p.startsWith(APP);

/**
 * How a pointer is drawn:
 * - `{}`: nothing chosen (the caller's default: a tile's generic icon; nothing on a note, folder or tab);
 * - `{ none: true }`: No icon;
 * - `{ name }`: a set icon, drawn by its name;
 * - `{ address }`: a picture HOPS serves (an app icon by its key; one of yours by its entry);
 * - `{ missing: true }`: a picture this HOPS can't draw (one of yours whose entry has no address, a built-in this
 *   HOPS doesn't have): HOPS's generic icon (its `name`), as before; the pointer is still kept and saved as it is.
 */
export interface DrawnIcon {
  none?: true;
  name?: string;
  address?: string;
  missing?: true;
}
const MISSING: DrawnIcon = { name: 'mdi:application', missing: true };

/** Where a pointer's entry is looked for, in order: the drawn dashboard's own, then every stored dashboard's. */
export type IconEntryLists = readonly (readonly PictureEntry[] | undefined)[];

export function drawnIcon(pointer: string | undefined, lists: IconEntryLists = []): DrawnIcon {
  const p = (pointer ?? '').trim();
  if (!p) return {};
  if (p === NO_ICON) return { none: true };
  if (p.startsWith(YOURS) || p.startsWith(APP)) {
    let entry: PictureEntry | undefined;
    for (const l of lists) if (!entry) entry = l?.find((e) => e.ref === p);
    if (entry) return entry.address ? { address: entry.address } : MISSING;
    // A built-in app icon is drawn by its key (one just picked is not in the entries until the next read).
    if (p.startsWith(APP)) return { address: `${DASHBOARD_ICON_PREFIX}${p.slice(APP.length)}.svg` };
    return MISSING;
  }
  return { name: p };
}

/** Whether a pointer draws an icon (anything but absent and No icon). */
export const hasIcon = (pointer: string | undefined): boolean => {
  const p = (pointer ?? '').trim();
  return p !== '' && p !== NO_ICON;
};

/**
 * What the icon picker's choice is as a pointer: a set icon by its name, a built-in app icon by its key. A picture
 * from the old picker's other lists (your icons, an upload, From address) is refused until phase 3.4 moves the
 * picker over: `refused` is then true and nothing changes.
 */
export function pickedPointer(icon: string | undefined, iconUrl: string | undefined): { pointer: string | undefined; refused?: true } {
  const url = (iconUrl ?? '').trim();
  if (url) {
    const app = new RegExp(`^${DASHBOARD_ICON_PREFIX.replace(/\//g, '\\/')}([^/?]+)\\.svg$`).exec(url);
    return app ? { pointer: `${APP}${app[1]}` } : { pointer: undefined, refused: true };
  }
  const name = (icon ?? '').trim();
  return { pointer: name || undefined };
}

/** The refusal: what, naming what the icon is for, and where the usable choices are (R5). */
export const pickedPictureRefusal = (what: string): string =>
  `HOPS can't save that picture for ${what} yet. Pick one from Built-in icons, or click No icon.`;

/**
 * The entry lists a component draws from: the drawn dashboard's (the context: the draft while editing), then the
 * stored dashboards' (a tile pasted from another dashboard, a report row).
 */
export function entryLists(own: readonly PictureEntry[] | undefined, cfg: { dashboards?: unknown[] } | null | undefined): IconEntryLists {
  const stored = (cfg?.dashboards ?? []).map((d) => (d as { icons?: PictureEntry[] } | null)?.icons);
  return [own, ...stored];
}

// ---- the drawn dashboard's entries, for the components inside it -------------------------------------------------
const ENTRIES = 'hops.iconEntries';

/** Dashboard (and anything that draws a dashboard's items) gives them the dashboard's icon entries. */
export function provideIconEntries(get: () => readonly PictureEntry[] | undefined): void {
  setContext(ENTRIES, get);
}

/** The drawn dashboard's icon entries (none outside a dashboard). */
export function iconEntriesGetter(): () => readonly PictureEntry[] | undefined {
  return getContext<(() => readonly PictureEntry[] | undefined) | undefined>(ENTRIES) ?? (() => undefined);
}

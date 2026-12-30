/**
 * The discovery categories as every page reads them: one shared, server-read list (GET
 * /api/discovery/categories), never a copy kept here. Each page that picks or shows a category
 * calls loadDiscoveryCategories() when it opens, and shows LoadError (with Retry) when that fails:
 * a list that couldn't be read is never shown as an empty one.
 *
 * A category is named by its ref (a built-in's key such as "media", or "yours:<id>"), and its icon is a pointer with
 * its entry (drawn as everywhere else). A stored category that is not in the list (deleted, or from an old file) shows
 * as Other with a note on its row (`categoryShown`); the stored value is never changed until someone chooses.
 */
import { writable } from 'svelte/store';
import { getDiscoveryCategories, type ListedDiscoveryCategory } from '#lib/utils/api.ts';
import type { PictureEntry } from '#lib/generated/wire.ts';
import { errorReason } from '#lib/utils/errors.ts';
import { countWords } from '#lib/utils/formatCount.ts';

/** Other comes first in every discovery Category drop-down, then a separator, then A–Z. */
export const OTHER_CATEGORY = 'other';
export const DISCOVERY_FIRST_CATEGORY_IDS: readonly string[] = [OTHER_CATEGORY];
const OTHER_FALLBACK = { ref: OTHER_CATEGORY, name: 'Other', icon: { ref: 'mdi:application' } as PictureEntry };

export interface DiscoveryCategoryState {
  list: ListedDiscoveryCategory[];
  /** Read at least once (the list is real, not the empty start). */
  loaded: boolean;
  /** Why the last read failed ('' when it didn't). */
  error: string;
  /** Why the uses couldn't be counted ('' when they were; every category's `uses` is then absent). */
  usesError: string;
}

export const discoveryCategories = writable<DiscoveryCategoryState>({ list: [], loaded: false, error: '', usesError: '' });

/** Reads the list again. A failure is kept in the store's `error` (and returned), never thrown. */
export async function loadDiscoveryCategories(): Promise<string> {
  try {
    const r = await getDiscoveryCategories();
    discoveryCategories.set({ list: r.categories, loaded: true, error: '', usesError: r.usesError ?? '' });
    return '';
  } catch (e) {
    const error = errorReason(e);
    discoveryCategories.update((s) => ({ ...s, error }));
    return error;
  }
}

/** The list as CategorySelect takes it ({id, name}). */
export function categoryOptions(list: readonly ListedDiscoveryCategory[]): { id: string; name: string }[] {
  return list.map((c) => ({ id: c.ref, name: c.name }));
}

/** A category's icon as OneIcon draws it: its entry, or none (none chosen, or No icon). */
export function categoryIcon(c: Pick<ListedDiscoveryCategory, 'icon' | 'noIcon'>): PictureEntry | undefined {
  return c.noIcon || !c.icon?.ref ? undefined : c.icon;
}

export interface ShownCategory {
  ref: string;
  name: string;
  /** Its icon (undefined: none). */
  icon: PictureEntry | undefined;
  /** The stored category isn't in the list: shown as Other, with this note. */
  note: string;
}

/** The note on a row whose category no longer exists. The server words it the same (CategoryNote). */
export const goneCategoryNote = () => 'Its category no longer exists, so it is in Other. Choose another to keep it.';

/**
 * The note for a row that can't change its category (a result already added: its tile is on a
 * dashboard): only the first sentence, without "Choose another to keep it."
 */
export const noteWithoutChoice = (note: string) => note.replace(/\s*Choose another to keep it\.$/, '');

/** How a stored category shows: itself, or Other with a note when it isn't in the list. */
export function categoryShown(list: readonly ListedDiscoveryCategory[], ref: string | undefined | null): ShownCategory {
  const want = ref || OTHER_CATEGORY;
  // Until the list is read (or when it couldn't be: the page shows LoadError) a category shows by
  // its stored name, never as a guess and never as "gone".
  if (!list.length) return { ref: want, name: want === OTHER_CATEGORY ? OTHER_FALLBACK.name : want, icon: OTHER_FALLBACK.icon, note: '' };
  const c = list.find((x) => x.ref === want);
  if (c) return { ref: c.ref, name: c.name, icon: categoryIcon(c), note: '' };
  const other = list.find((x) => x.ref === OTHER_CATEGORY);
  return { ref: OTHER_CATEGORY, name: other?.name ?? OTHER_FALLBACK.name, icon: other ? categoryIcon(other) : OTHER_FALLBACK.icon, note: goneCategoryNote() };
}

/**
 * A category row's uses (Settings › Discovery › Detectors): its detectors and the latest scan's results, what a
 * delete would move. Uses not known (undefined): said so.
 */
export function categoryUsesText(u: ListedDiscoveryCategory['uses']): string {
  if (!u) return 'uses unknown';
  return `${countWords(u.detectors, 'detector')} · ${countWords(u.results, 'scan result')}`;
}

/**
 * The discovery categories as every page reads them: one shared, server-read list (GET
 * /api/discovery/categories), never a copy kept here. Each page that picks or shows a category
 * calls loadDiscoveryCategories() when it opens, and shows LoadError (with Retry) when that fails:
 * a list that couldn't be read is never shown as an empty one.
 *
 * A stored category that is not in the list (deleted, or from an old file) shows as Other with a
 * note on its row (`categoryShown`); the stored value is never changed until someone chooses.
 */
import { writable, get } from 'svelte/store';
import { getDiscoveryCategories, type DiscoveryCategoryInfo } from '$lib/utils/api';

/** Other comes first in every discovery Category drop-down, then a separator, then A–Z. */
export const OTHER_CATEGORY = 'other';
export const DISCOVERY_FIRST_CATEGORY_IDS: readonly string[] = [OTHER_CATEGORY];
const OTHER_FALLBACK = { slug: OTHER_CATEGORY, name: 'Other', icon: 'mdi:application' };

export interface DiscoveryCategoryState {
  list: DiscoveryCategoryInfo[];
  /** Read at least once (the list is real, not the empty start). */
  loaded: boolean;
  /** Why the last read failed ('' when it didn't). */
  error: string;
  /** Why the uses couldn't be counted ('' when they were). */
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
    const error = e instanceof Error && e.message ? e.message : 'the request failed';
    discoveryCategories.update((s) => ({ ...s, error }));
    return error;
  }
}

/** The list as CategorySelect takes it ({id, name}). */
export function categoryOptions(list: readonly DiscoveryCategoryInfo[]): { id: string; name: string }[] {
  return list.map((c) => ({ id: c.slug, name: c.name }));
}

export interface ShownCategory {
  slug: string;
  name: string;
  icon: string;
  /** The stored category isn't in the list: shown as Other, with this note. */
  note: string;
}

/** The note on a row whose category no longer exists. The server words it the same (CategoryNote). */
export const goneCategoryNote = (slug: string) =>
  `Its category "${slug}" no longer exists, so it shows as Other. Choose a category to keep it.`;

/**
 * The note for a row that can't change its category (a result already added: its tile is on a
 * dashboard): only the first sentence, without "Choose a category to keep it."
 */
export const noteWithoutChoice = (note: string) => note.replace(/\s*Choose a category to keep it\.$/, '');

/** How a stored category shows: itself, or Other with a note when it isn't in the list. */
export function categoryShown(list: readonly DiscoveryCategoryInfo[], slug: string | undefined | null): ShownCategory {
  const want = slug || OTHER_CATEGORY;
  // Until the list is read (or when it couldn't be: the page shows LoadError) a category shows by
  // its stored name, never as a guess and never as "gone".
  if (!list.length) return { slug: want, name: want === OTHER_CATEGORY ? OTHER_FALLBACK.name : want, icon: OTHER_FALLBACK.icon, note: '' };
  const c = list.find((x) => x.slug === want);
  if (c) return { slug: c.slug, name: c.name, icon: c.icon, note: '' };
  const other = list.find((x) => x.slug === OTHER_CATEGORY) ?? OTHER_FALLBACK;
  return { slug: other.slug, name: other.name, icon: other.icon, note: goneCategoryNote(want) };
}

/** The value a Category drop-down starts on: the stored one when it exists, else Other. */
export function pickableCategory(list: readonly DiscoveryCategoryInfo[], slug: string | undefined | null): string {
  return categoryShown(list, slug).slug;
}

/** The current list, outside a component. */
export const currentDiscoveryCategories = () => get(discoveryCategories).list;

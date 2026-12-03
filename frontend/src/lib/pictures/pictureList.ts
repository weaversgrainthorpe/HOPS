/**
 * The one list of icons and the one list of backgrounds (owner 2026-11-29: "there is only one set of results"),
 * as Settings › Icons, Settings › Backgrounds and both pickers draw it (PictureList.svelte): the words of a row,
 * read from the server's answer as it is sent (generated PictureRow, UsePlace). Nothing here is stored or sent.
 */
import type { PictureRow, PictureUsage, UsePlace } from '$lib/generated/wire';
import type { PictureKind } from '$lib/utils/api';
import type { UsagePart } from '$lib/usage/places';
import { sizeText } from '$lib/backgrounds/backgroundManage';

/** The built-in mark (owner 2026-11-29: each result shows whether it is built in). */
export const BUILT_IN_TAG = 'Built-in';

/** How one of yours came in (owner 2026-11-29: Uploaded / Discovered / From an address), from the row's addedBy. */
const ORIGIN: Record<string, string> = { upload: 'Uploaded', discovery: 'Discovered', address: 'From an address' };

/** A row's mark: Built-in, or for one of yours how it came in. */
export function originTag(row: Pick<PictureRow, 'builtIn' | 'addedBy'>): string {
	if (row.builtIn) return BUILT_IN_TAG;
	return ORIGIN[row.addedBy ?? ''] ?? 'Yours';
}

/** Said on a row whose picture can't be shown: one of yours whose file has gone, a built-in this HOPS doesn't have. */
export const MISSING_TAG = 'File missing';
export const UNKNOWN_TAG = 'Not in this HOPS';

/** Said under a set's own category drop-down (an icon can be in several of its set's categories). */
export const SET_CATEGORY_NOTE = 'An icon can be in more than one category, so these counts can add up to more than All.';

/** The words of each kind, where they differ. */
export const PICTURE_WORDS: Record<PictureKind, { one: string; many: string; list: string; places: string }> = {
	icon: { one: 'icon', many: 'icons', list: 'Icons', places: 'dashboard, tab, folder or tile' },
	background: { one: 'background', many: 'backgrounds', list: 'Backgrounds', places: 'dashboard, tab or folder' }
};

/**
 * The built-in Uploads category of each list, by the server's key (Go: database.BuiltInIconCategories' "uploads",
 * assets.UploadsBackgroundCategory's "uploaded"): listed first wherever a category is chosen, and where a deleted
 * category's contents go unless told otherwise.
 */
export const UPLOADS_CATEGORY: Record<PictureKind, string> = { icon: 'uploads', background: 'uploaded' };

/** The categories each list puts first (Uploads, then Discovered for icons), as every category list does. */
export const FIRST_CATEGORIES: Record<PictureKind, readonly string[]> = { icon: [UPLOADS_CATEGORY.icon, 'found'], background: [UPLOADS_CATEGORY.background] };

/** The built-in category each origin lands in (the server's keys): its tag there would only repeat it. */
const ORIGIN_HOME: Record<string, readonly string[]> = { upload: [UPLOADS_CATEGORY.icon, UPLOADS_CATEGORY.background], discovery: ['found'] };

/**
 * The mark a row shows next to its category, or null when it would only repeat it (never the same words twice): an
 * upload in Uploads, a found icon in Discovered, or any category named like the tag. Built-in is always shown.
 */
export function shownTag(row: Pick<PictureRow, 'builtIn' | 'addedBy' | 'category' | 'categoryName'>): string | null {
	const tag = originTag(row);
	if (row.builtIn) return tag;
	if (ORIGIN_HOME[row.addedBy ?? '']?.includes(row.category)) return null;
	const norm = (s: string) => s.trim().toLowerCase().replace(/s$/, '');
	return norm(row.categoryName) === norm(tag) || norm(row.categoryName) === norm(tag.replace(/ed$/, '')) ? null : tag;
}

/** What a row shows after its name: its category, its mark (where it adds to the category), and Missing / Not in this HOPS / Chosen. */
export function rowParts(row: PictureRow, chosen: boolean): UsagePart[] {
	const parts: UsagePart[] = [];
	if (row.categoryName) parts.push({ text: row.categoryName });
	const tag = shownTag(row);
	if (tag) parts.push({ text: tag, kind: 'tag' });
	if (row.missing) parts.push({ text: MISSING_TAG, kind: 'problem' });
	if (row.unknown) parts.push({ text: UNKNOWN_TAG, kind: 'problem' });
	if (chosen) parts.push({ text: 'Chosen', kind: 'tag' });
	return parts;
}

/** A row's facts (the preview's and Edit…'s line): its mark, its category, its size in pixels and its file's size. */
export function rowFacts(row: PictureRow): string {
	const parts = [originTag(row), row.categoryName];
	if (row.width && row.height) parts.push(`${row.width}×${row.height}`);
	if (row.bytes) parts.push(sizeText(row.bytes));
	return parts.filter((p) => !!p).join(' · ');
}

/**
 * Where an entry is used, from the usage answer: its places, [] when it is used nowhere (the whole of the data was
 * read), or null when that is unknown (no answer yet, or the read failed): never "not used" when unknown.
 */
export function placesOf(usage: PictureUsage | null, ref: string): UsePlace[] | null {
	if (!usage) return null;
	return usage.uses.find((u) => u.ref === ref)?.places ?? [];
}

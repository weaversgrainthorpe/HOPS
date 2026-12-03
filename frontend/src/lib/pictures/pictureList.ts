/**
 * The one list of icons and the one list of backgrounds (owner 2026-11-29: "there is only one set of results"),
 * as Settings › Icons, Settings › Backgrounds and both pickers draw it (PictureList.svelte): the words of a row,
 * read from the server's answer as it is sent (generated PictureRow, UsePlace). Nothing here is stored or sent.
 */
import type { ListSource, PictureAdded, PictureRow, PictureUsage, UsePlace } from '$lib/generated/wire';
import type { PictureKind } from '$lib/utils/api';
import type { UsagePart } from '$lib/usage/places';
import { SIZE_UNREAD, rowSizeText, sizeText } from '$lib/backgrounds/backgroundManage';

/** The built-in mark (owner 2026-11-29: each result shows whether it is built in). */
export const BUILT_IN_TAG = 'Built-in';

/** How one of yours came in (owner 2026-11-29: Uploaded / Discovered / From an address), from the row's addedBy. */
const ORIGIN: Record<string, string> = { upload: 'Uploaded', discovery: 'Discovered', address: 'From an address' };

/**
 * A row's mark: Built-in with its set's name ("Built-in · Dashboard Icons": R3.4 fifth-builder ruling c; the Source
 * list's name for the row's source, never said twice when that is "Built-in" itself), or for one of yours how it came in.
 */
export function originTag(row: Pick<PictureRow, 'builtIn' | 'addedBy'>, setName = ''): string {
	if (row.builtIn) return setName && setName !== BUILT_IN_TAG ? `${BUILT_IN_TAG} · ${setName}` : BUILT_IN_TAG;
	return ORIGIN[row.addedBy ?? ''] ?? 'Yours';
}

/**
 * A built-in row's set name, as the answer's Source list names its source ("Material Design"); undefined for one of
 * yours. The one way every list row, the preview and the icon editor's type-ahead name a built-in's set (ruling c).
 */
export function setNameOf(row: Pick<PictureRow, 'builtIn' | 'source'>, sources: readonly ListSource[] | undefined): string | undefined {
	return row.builtIn ? sources?.find((s) => s.key === row.source)?.label : undefined;
}

/**
 * What an add says (an upload, From address): the one HOPS used when the picture was already there (the server's
 * notice names it), else `added`. The one wording of "already there" (R3.4 review B8).
 */
export function addedText(a: Pick<PictureAdded, 'reused' | 'notice' | 'entry'>, added = `Added as "${a.entry.name ?? ''}"`): string {
	return a.reused ? (a.notice ?? `Already one of yours, as "${a.entry.name ?? ''}"`) : added;
}

/** Said on a row whose picture can't be shown: one of yours whose file has gone, a built-in this HOPS doesn't have. */
export const MISSING_TAG = 'File missing';
export const UNKNOWN_TAG = 'Not in this HOPS';
/** Said on one of yours whose file HOPS couldn't check (it can't be read): neither fine nor missing (R3.4 review S3). */
export const UNCHECKED_TAG = "Couldn't check the file";

/** A set's category of the icons it doesn't categorise (Go: store.OtherSetCategory): listed last (ruling b). */
export const OTHER_SET_CATEGORY = 'Other';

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
export function shownTag(row: Pick<PictureRow, 'builtIn' | 'addedBy' | 'category' | 'categoryName'>, setName = ''): string | null {
	const tag = originTag(row, setName);
	if (row.builtIn) return tag;
	if (ORIGIN_HOME[row.addedBy ?? '']?.includes(row.category)) return null;
	const norm = (s: string) => s.trim().toLowerCase().replace(/s$/, '');
	return norm(row.categoryName) === norm(tag) || norm(row.categoryName) === norm(tag.replace(/ed$/, '')) ? null : tag;
}

/** What else a row's words need: its set's name (a built-in's Source, as the Source list names it), and whether its
 * details line says its sizes (a background's, "2.0 MB, 1920×1080", as before the one list). */
export interface RowWords {
	setName?: string;
	sizes?: boolean;
}

/** What a row shows after its name: its category, its mark (where it adds to the category), and Missing / Not in this HOPS /
 * Couldn't check the file / Chosen. */
export function rowParts(row: PictureRow, chosen: boolean, more: RowWords = {}): UsagePart[] {
	const parts: UsagePart[] = [];
	if (row.categoryName) parts.push({ text: row.categoryName });
	const sizes = more.sizes ? rowSizeText(row) : '';
	if (sizes) parts.push({ text: sizes });
	const tag = shownTag(row, more.setName);
	if (tag) parts.push({ text: tag, kind: 'tag' });
	if (row.missing) parts.push({ text: MISSING_TAG, kind: 'problem' });
	if (row.unknown) parts.push({ text: UNKNOWN_TAG, kind: 'problem' });
	if (row.unchecked) parts.push({ text: UNCHECKED_TAG, kind: 'problem' });
	if (chosen) parts.push({ text: 'Chosen', kind: 'tag' });
	return parts;
}

/** A row's facts (the preview's and Edit…'s line): its mark, its category, its size in pixels and its file's size. */
export function rowFacts(row: PictureRow, more: Pick<RowWords, 'setName'> = {}): string {
	const parts = [originTag(row, more.setName), row.categoryName];
	if (row.width && row.height) parts.push(`${row.width}×${row.height}`);
	else if (row.sizeUnread) parts.push(SIZE_UNREAD);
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

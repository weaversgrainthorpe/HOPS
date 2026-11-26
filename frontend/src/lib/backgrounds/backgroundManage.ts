/**
 * Settings › Backgrounds: the page's logic, kept out of the component so it can be tested on its own.
 * Where a picture is used comes from GET /api/backgrounds/usage, computed by the server from the saved
 * dashboards. Every name here is plain text; nothing is HTML.
 */
import type { ShowTarget } from '$lib/utils/showIt';
import { BACKGROUND_CATEGORIES } from '$lib/constants/backgrounds';
import { sortedCategories } from '$lib/utils/categoryOrder';
import { formatCount } from '$lib/utils/formatCount';

/** One dashboard, tab or folder whose background shows a picture, as the server reports it. */
export interface BackgroundUse {
	kind: 'dashboard' | 'tab' | 'folder';
	id: string;
	name: string;
	dashboardId: string;
	dashboardPath: string;
	dashboard: string;
	tabId?: string;
	tab?: string;
	/** A folder's chain from the tab down to the folder itself, outermost first. */
	folderIds?: string[];
	folders?: string[];
	/** Its background is switched off: the picture is kept but not shown. */
	off?: boolean;
	/** The picture is one of a slideshow's. */
	slideshow?: boolean;
}

/** An uploaded picture's file. */
export interface BackgroundFile {
	bytes: number;
	width?: number;
	height?: number;
	missing?: boolean;
	unreadable?: boolean;
}

export interface BackgroundUsage {
	fetchedAt: string;
	/** Picture URL → the places using it. The whole layout was read, so a URL that is absent is not used. */
	uses: Record<string, BackgroundUse[]>;
	/** Uploaded picture URL → its file. */
	files: Record<string, BackgroundFile>;
	/** The pictures folder couldn't be listed (in words): sizes are unknown. */
	filesError?: string;
}

const KINDS = ['dashboard', 'tab', 'folder'] as const;
const UNREADABLE = 'the server sent an unreadable answer';

const isStrList = (v: unknown) => v === undefined || (Array.isArray(v) && v.every((s) => typeof s === 'string'));

/** One place a picture is used, as the server sends it (the usage read and a refused delete's 409). */
export function isUse(u: unknown): u is BackgroundUse {
	if (!u || typeof u !== 'object') return false;
	const o = u as Record<string, unknown>;
	return (
		typeof o.kind === 'string' &&
		(KINDS as readonly string[]).includes(o.kind) &&
		typeof o.id === 'string' &&
		typeof o.name === 'string' &&
		typeof o.dashboardId === 'string' &&
		typeof o.dashboardPath === 'string' &&
		typeof o.dashboard === 'string' &&
		isStrList(o.folderIds) &&
		isStrList(o.folders)
	);
}

function isFile(f: unknown): f is BackgroundFile {
	return !!f && typeof f === 'object' && typeof (f as Record<string, unknown>).bytes === 'number';
}

/** Checks a usage answer's shape; anything else throws (never read as "not used"). */
export function parseBackgroundUsage(raw: unknown): BackgroundUsage {
	if (!raw || typeof raw !== 'object') throw new Error(UNREADABLE);
	const o = raw as Record<string, unknown>;
	const obj = (v: unknown) => !!v && typeof v === 'object' && !Array.isArray(v);
	if (typeof o.fetchedAt !== 'string' || !obj(o.uses) || !obj(o.files)) throw new Error(UNREADABLE);
	const uses: Record<string, BackgroundUse[]> = {};
	for (const [k, list] of Object.entries(o.uses as Record<string, unknown>)) {
		if (!Array.isArray(list) || !list.every(isUse)) throw new Error(UNREADABLE);
		uses[k] = list;
	}
	const files: Record<string, BackgroundFile> = {};
	for (const [k, f] of Object.entries(o.files as Record<string, unknown>)) {
		if (!isFile(f)) throw new Error(UNREADABLE);
		files[k] = f;
	}
	const out: BackgroundUsage = { fetchedAt: o.fetchedAt, uses, files };
	if (typeof o.filesError === 'string' && o.filesError) out.filesError = o.filesError;
	return out;
}

const named = (s: string | undefined) => (s && s.trim() ? s : '(no name)');

/**
 * A place by name, as the page lists it: "Home", "Home › Media", "Home › Media › Services"
 * (a nested folder names each folder on the way). A switched-off background says so.
 */
export function placeLabel(u: BackgroundUse): string {
	const parts = [named(u.dashboard)];
	if (u.kind !== 'dashboard') parts.push(named(u.tab));
	if (u.kind === 'folder') parts.push(...(u.folders && u.folders.length ? u.folders : [u.name]).map(named));
	return parts.join(' › ') + (u.off ? ' (off)' : '');
}

function count(n: number, word: string): string {
	return `${n} ${word}${n === 1 ? '' : 's'}`;
}

function joinAnd(parts: string[]): string {
	if (parts.length <= 1) return parts.join('');
	return `${parts.slice(0, -1).join(', ')} and ${parts[parts.length - 1]}`;
}

/** "2 dashboards and 1 folder": how many of each kind use the picture. */
export function usageCounts(uses: readonly BackgroundUse[]): string {
	return joinAnd(
		KINDS.map((k) => [k, uses.filter((u) => u.kind === k).length] as const)
			.filter(([, n]) => n > 0)
			.map(([k, n]) => count(n, k))
	);
}

/**
 * The group heading's usage part (Task 46: every place is listed under it, so none is named here):
 * "used by 2 dashboards and 1 folder", or "not used".
 */
export function usedByLine(uses: readonly BackgroundUse[]): string {
	return uses.length === 0 ? 'not used' : `used by ${usageCounts(uses)}`;
}

/**
 * The one-line form for a row: "Not used", "Used by 1 tab: Home › Media", or with several places
 * "Used by 2 dashboards and 1 folder: Home and 2 more" (opening it lists every place).
 */
export function usageShort(uses: readonly BackgroundUse[]): string {
	if (uses.length === 0) return 'Not used';
	const more = uses.length > 1 ? ` and ${uses.length - 1} more` : '';
	return `Used by ${usageCounts(uses)}: ${placeLabel(uses[0])}${more}`;
}

/** Every place, one per line (the row's tooltip). */
export function usageTitle(uses: readonly BackgroundUse[]): string {
	return uses.map(placeLabel).join('\n');
}

/**
 * Where Locate goes: a tab switches to it; a folder opens its chain and is marked (the reports' Locate,
 * showOnDashboard). A dashboard has no tab or folder to show: null, and the caller opens the dashboard.
 */
export function locateTarget(u: BackgroundUse): ShowTarget | null {
	if (u.kind === 'dashboard' || !u.tabId) return null;
	const base = { dashboardId: u.dashboardId, dashboardPath: u.dashboardPath, dashboardName: u.dashboard, tabId: u.tabId };
	if (u.kind === 'tab') return { kind: 'tab', id: u.tabId, folderIds: [], ...base };
	return { kind: 'folder', id: u.id, folderIds: u.folderIds && u.folderIds.length ? [...u.folderIds] : [u.id], ...base };
}

/**
 * What happens to the places using a picture once it is deleted, in plain words: what the renderer does
 * today when a background picture can't be loaded (BackgroundLayer, FolderSurface), and the edit-mode note
 * (BackgroundFailedBadge) that keeps it from being quietly blank.
 */
export function afterDeleteText(uses: readonly BackgroundUse[]): string {
	const shown = uses.filter((u) => !u.off);
	const out: string[] = [];
	const single = shown.filter((u) => !u.slideshow);
	if (single.some((u) => u.kind === 'dashboard')) out.push('A dashboard shows a plain dark background instead.');
	if (single.some((u) => u.kind === 'tab')) out.push("A tab shows a plain colour instead (the tab's colour, if it has one).");
	if (single.some((u) => u.kind === 'folder')) out.push('A folder shows what is behind it.');
	if (shown.some((u) => u.slideshow)) out.push('A slideshow skips it and goes on with its other backgrounds.');
	if (shown.length > 0) out.push(`In edit mode, each of these is marked "Background image couldn't be loaded" until you choose another background.`);
	if (uses.some((u) => u.off)) out.push('A switched-off background keeps pointing at the missing background, and shows that note if you switch it back on.');
	return out.join(' ');
}

/** "1.2 MB, 1920×1080"; what isn't known says so. */
export function fileText(f: BackgroundFile | undefined): string {
	if (!f) return 'Size unknown';
	if (f.missing) return 'File missing';
	const size = sizeText(f.bytes);
	if (f.unreadable || !f.width || !f.height) return `${size}, background size unknown`;
	return `${size}, ${f.width}×${f.height}`;
}

export function sizeText(bytes: number): string {
	if (bytes < 1024) return `${bytes} bytes`;
	if (bytes < 1024 * 1024) return `${Math.round(bytes / 1024)} KB`;
	return `${(bytes / (1024 * 1024)).toFixed(1)} MB`;
}

export type BackgroundSort = 'name' | 'most-used' | 'unused-first' | 'largest';

/**
 * Pictures in the chosen order. A picture whose use (or, for Largest first, size) is unknown (null)
 * goes last, so "unknown" is never shown as "not used". Ties keep the name order.
 */
export function sortBackgrounds<T extends { url: string; name: string }>(
	backgrounds: readonly T[],
	sort: BackgroundSort,
	usesOf: (url: string) => readonly BackgroundUse[] | null,
	bytesOf: (url: string) => number | null = () => null
): T[] {
	const byName = [...backgrounds].sort((a, b) => a.name.localeCompare(b.name, undefined, { sensitivity: 'base' }));
	if (sort === 'name') return byName;
	const rank = (p: T): number => {
		if (sort === 'largest') {
			const b = bytesOf(p.url);
			return b === null ? Number.POSITIVE_INFINITY : -b;
		}
		const u = usesOf(p.url);
		if (!u) return Number.POSITIVE_INFINITY;
		return sort === 'most-used' ? -u.length : u.length === 0 ? 0 : 1;
	};
	return byName.map((p, at) => ({ p, at, r: rank(p) })).sort((a, b) => a.r - b.r || a.at - b.at).map((x) => x.p);
}

/**
 * The Category list's first entries, as on Settings › Icons (lib/utils/categoryOrder): Uploads (id "uploaded"), then a
 * Discovered category if backgrounds ever get one, then a separator and the rest A–Z.
 */
export const BACKGROUND_FIRST_CATEGORY_IDS: readonly string[] = ['uploaded', 'found'];

/** The built-in Uploads background category's id (the server's uploadedBackgroundCategoryID). */
export const UPLOADED_BACKGROUND_CATEGORY = 'uploaded';

/** A background's bigger view on hover (PreviewThumb's largeSize): about 320 px wide, at its own proportions. */
export const BACKGROUND_PREVIEW_SIZE = 320;

/** The background categories HOPS ships (the server's defaultCategories): they can't be renamed or deleted. */
const BUILTIN_BACKGROUND_CATEGORY_IDS: ReadonlySet<string> = new Set([...BACKGROUND_CATEGORIES.map((c) => c.id), UPLOADED_BACKGROUND_CATEGORY]);

export function isBuiltinBackgroundCategory(id: string): boolean {
	return BUILTIN_BACKGROUND_CATEGORY_IDS.has(id);
}

/** Your own background categories (not the built-in ones), in the Category list's order (A–Z). */
export function userBackgroundCategories<T extends { id: string; name: string }>(categories: readonly T[]): T[] {
	return sortedCategories(categories.filter((c) => !isBuiltinBackgroundCategory(c.id)), BACKGROUND_FIRST_CATEGORY_IDS);
}

/** The category a picture is in (a built-in one can be in two). */
const categoriesOf = (p: { category: string; categories?: readonly string[] }) => p.categories ?? [p.category];

/**
 * A picture passes the Category list ('' = any) and the search (any case): its name, its category's
 * name, or the name of a place that uses it ("Media" finds the pictures used on Home › Media), when
 * `uses` is given.
 */
export function matchesBackground(
	p: { name: string; category: string; categories?: readonly string[] },
	category: string,
	query: string,
	categoryName: (id: string) => string,
	uses?: readonly BackgroundUse[] | null
): boolean {
	const cats = categoriesOf(p);
	if (category && !cats.includes(category)) return false;
	const q = query.trim().toLowerCase();
	if (!q) return true;
	return (
		p.name.toLowerCase().includes(q) ||
		cats.some((c) => categoryName(c).toLowerCase().includes(q)) ||
		!!uses?.some((u) => placeLabel(u).toLowerCase().includes(q))
	);
}

/** How many pictures each category holds, across every list given (a picture in two counts in both). */
export function backgroundCategoryCounts(backgrounds: readonly { category: string; categories?: readonly string[] }[]): Map<string, number> {
	const m = new Map<string, number>();
	for (const p of backgrounds) for (const c of new Set(categoriesOf(p))) m.set(c, (m.get(c) ?? 0) + 1);
	return m;
}

/**
 * The bigger picture's line under the name: its pixel size and its file size, "1920×1080 · 2.0 MB".
 * What isn't known yet, or couldn't be found out, says so (never a blank).
 */
export function pictureFactsText(
	dims: { width: number; height: number } | null | undefined,
	bytes: number | 'loading' | 'unknown' | null | undefined
): string {
	const size = dims && dims.width > 0 && dims.height > 0 ? `${dims.width}×${dims.height}` : 'background size unknown';
	const file = typeof bytes === 'number' ? sizeText(bytes) : bytes === 'loading' ? 'file size: checking…' : 'file size unknown';
	return `${size} · ${file}`;
}

/**
 * The built-in pictures, each once: a few are in two categories (the same file), so they are listed once
 * with every category they are in (`categories`), under the first one's name.
 */
export function uniquePresets<T extends { url: string; category: string }>(presets: readonly T[]): Array<T & { categories: string[] }> {
	const byUrl = new Map<string, T & { categories: string[] }>();
	for (const p of presets) {
		const seen = byUrl.get(p.url);
		if (seen) {
			if (!seen.categories.includes(p.category)) seen.categories.push(p.category);
		} else byUrl.set(p.url, { ...p, categories: [p.category] });
	}
	return [...byUrl.values()];
}

/** The picture types an upload may be (the server's own list). */
export const BACKGROUND_UPLOAD_TYPES = ['image/jpeg', 'image/png', 'image/gif', 'image/webp'] as const;

/** Why a chosen file can't be sent, in words, or null. */
export function backgroundTypeProblem(file: { type: string; name: string }): string | null {
	if ((BACKGROUND_UPLOAD_TYPES as readonly string[]).includes(file.type)) return null;
	return "That file isn't a picture HOPS can use. Choose a JPEG, PNG, GIF or WebP picture.";
}

/** What the shared picture search needs to know about where pictures are used. */
export interface BackgroundQuery<T extends { url: string; name: string; category: string; categories?: readonly string[] }> {
	/** Your backgrounds (uploaded, or copied in From address). */
	mine: readonly T[];
	/** The built-in pictures (uniquePresets). */
	presets: readonly T[];
	query: string;
	/** '' = any category. */
	category: string;
	sort: BackgroundSort;
	categoryName: (id: string) => string;
	/** Where a picture is used; null = unknown (the search then matches names and categories only). */
	usesOf: (url: string) => readonly BackgroundUse[] | null;
	bytesOf?: (url: string) => number | null;
}

/**
 * THE picture search (Task 68b): one function behind Settings › Backgrounds and the background picker
 * (both draw the shared BackgroundList, which calls it), so the same query gives the same pictures in
 * the same order in both: Your backgrounds, then the built-in ones, each matched by name, category or
 * a place that uses it (matchesBackground), in the Sort by order.
 */
export function searchBackgrounds<T extends { url: string; name: string; category: string; categories?: readonly string[] }>(
	q: BackgroundQuery<T>
): { yours: T[]; builtIn: T[] } {
	const passes = (p: T) => matchesBackground(p, q.category, q.query, q.categoryName, q.usesOf(p.url));
	return {
		yours: sortBackgrounds(q.mine.filter(passes), q.sort, q.usesOf, q.bytesOf),
		builtIn: sortBackgrounds(q.presets.filter(passes), q.sort, q.usesOf, q.bytesOf)
	};
}

/**
 * A background that is still a web address on another site (Task 155): HOPS copies every such
 * picture into HOPS by itself (on import, and once when it was updated); one it couldn't copy keeps
 * this mark, with why and Retry.
 */
export function isOutsideBackground(url: string): boolean {
	return /^https?:\/\//i.test(url.trim());
}

/** The mark on a background HOPS couldn't copy into HOPS yet. */
export const NOT_COPIED = 'Not copied into HOPS yet';

/**
 * The "Not copied into HOPS yet" list's hint (Task 158): what to do with an address that never copies,
 * true for what each list offers. On Settings › Backgrounds every place has Locate and Edit…; on
 * Settings › Icons only a tile has Edit… (a folder, tab or dashboard is Locate, then changed there), and
 * a Dashboard Icons address is fixed by Retry (HOPS uses its own copy, Task 157). Once nothing uses an
 * address it leaves the list.
 */
export function notCopiedHint(noun: 'background' | 'icon'): string {
	return noun === 'background'
		? 'Retry if the site was only down for a while. If it will never work, use Edit… to pick another background; the address goes from this list once nothing uses it.'
		: 'Click Retry if the site was only down for a while, or if the row says HOPS has its own copy. If the site will never work, pick another icon: click Edit… on a tile, or Locate a folder, tab or dashboard and change its icon there. The address goes from this list once nothing uses it.';
}

/**
 * What the "Not copied into HOPS yet" list on Settings › Icons and Settings › Backgrounds says first
 * (Task 166, owner NE17): HOPS never loads one from another site, so one it couldn't copy shows HOPS's
 * generic icon (an icon) or only the colour behind it (a background) until a copy works, and the address is
 * kept only so Retry can copy it.
 */
export function notCopiedLede(noun: 'background' | 'icon', n: number): string {
	const these = n === 1 ? 'this one' : `these ${formatCount(n)}`;
	const own = noun === 'icon' ? 'icon you add' : 'background';
	const instead =
		noun === 'icon'
			? `${n === 1 ? 'it shows' : 'they show'} HOPS's generic icon`
			: `the places that use ${n === 1 ? 'it' : 'them'} show only their colour`;
	return (
		`HOPS keeps its own copy of every ${own} and never loads one from another site. ` +
		`HOPS couldn't copy ${these}, so ${instead} until a copy works. ` +
		`The web address is kept only so Retry can try again. Each says why it isn't copied yet.`
	);
}

/** The mark's words: "Not copied into HOPS yet: <why>." (just the mark when why isn't known). */
export function notCopiedText(reason?: string | null): string {
	const why = (reason ?? '').trim().replace(/[.\s]+$/, '');
	return why ? `${NOT_COPIED}: ${why}.` : `${NOT_COPIED}.`;
}

/**
 * Said when Retry over several backgrounds or icons stopped at HOPS's limit: one limit per browser on
 * fetches from other sites, shared by Retry, From address and address lookups (follow-up, N1). How
 * many were left (`noun`: "background" or "icon"), then what to do, once, naming the button on that
 * screen.
 */
export function notTriedWords(left: number, noun: 'background' | 'icon', button: 'Retry' | 'Retry all'): string {
	const count = left === 1 ? `1 ${noun} was` : `${formatCount(left)} ${noun}s were`;
	return `This browser has reached HOPS's limit of fetches from other sites a minute (Retry, From address and address lookups count together), so ${count} not tried yet. Wait a minute, then click ${button}.`;
}

/**
 * Settings › Icons: the page's logic, kept out of the component so it can be tested on its own.
 * "Uploaded" icons are the user's own images (an image URL, not built in): the same rule the icon
 * picker's "Your icons" uses (isUploadedIcon). Every name here is plain text; nothing is HTML.
 */
import type { Icon, IconCategory } from '$lib/utils/api';
import { inCategory } from '$lib/utils/categoryOrder';

/** One place that shows an icon, as GET /api/icons/usage reports it. */
export interface IconUse {
	/**
	 * A detector category or detector (Settings › Discovery › Detectors) shows it too (Task 80 C6); so
	 * does an icon category (Settings › Icons) or a
	 * background category (Settings › Backgrounds) whose icon it is (Task 82: a category can have its own icon, optional since Task 87).
	 */
	kind: 'tile' | 'folder' | 'tab' | 'dashboard' | 'detector-category' | 'detector' | 'icon-category' | 'background-category';
	/** The tile's, folder's, tab's or dashboard's own id (for Locate and the tile dialog); a category's slug or id, a detector's id. */
	id?: string;
	name: string;
	dashboardId: string;
	dashboardPath?: string;
	dashboard: string;
	tabId?: string;
	tab?: string;
	folder?: string;
	/** The folders holding a tile or folder (not the folder itself), outermost first. */
	folderIds?: string[];
	folders?: string[];
}

export interface IconUsage {
	fetchedAt: string;
	/** Icon id → the places using it (an empty list = unused). */
	icons: Record<string, IconUse[]>;
	/**
	 * The packaged icons in use: Dashboard Icons by image URL, Iconify icons by name. Only used
	 * icons are keys (the whole layout was read, so absent = not used). Missing = unknown.
	 */
	packaged?: { images: Record<string, IconUse[]>; names: Record<string, IconUse[]> };
}

const KINDS = ['tile', 'folder', 'tab', 'dashboard', 'detector-category', 'detector', 'icon-category', 'background-category'] as const;

/**
 * "Your icons": the picker's special chip and the Settings › Icons section. The same name and words in
 * both places.
 */
export const YOUR_ICONS = {
	name: 'Your icons',
	hint: 'Icons you uploaded or added from a web address, and ones HOPS saved from your devices'
} as const;

/** The built-in Uploads icon category's id: every upload and From address goes into it (Task 95). */
export const UPLOADS_ICON_CATEGORY = 'uploads';

/**
 * THE line under Upload, on Settings › Icons and Settings › Backgrounds and in both pickers (owner
 * ruling Task 95, 2026-11-20): every upload goes into the section's Uploads category, and a picture is
 * moved with its Edit… ("Rename, or move to another category"), which every one of yours has in both
 * places. `section` is where it is listed: "Your icons" or "Backgrounds".
 */
export function uploadsHint(section: string): string {
	return `Uploads go into ${section} › Uploads. To move one to another category, use its Edit…`;
}

/**
 * THE line about the right to use a picture (owner ruling Task 152, 2026-11-24, checklist NE10), said once
 * wherever a user adds a picture of their own (Upload, From address): both icon and background lists, both
 * pickers, the icon editor's Upload. A quiet hint, never a toast, alert or warning colour. Not on built-ins.
 */
export const PICTURE_RIGHTS_HINT = 'Only add pictures you have the right to use. HOPS keeps its own copy.';

/**
 * Where an icon uploaded from a tile, folder or tab dialog goes: the built-in Uploads category (the
 * same name as on Settings › Icons and Backgrounds' "Uploads"). Every message that says so uses this.
 */
export const UPLOADS_PLACE = 'Uploads (Settings › Icons)';

/** A found icon's id starts with this (a page's own icon, saved when a tile is made with it). */
export const FOUND_ICON_ID_PREFIX = 'found-';
/** A picture added From address: its id starts with this (same category and de-duplication as found icons). */
export const ADDRESS_ICON_ID_PREFIX = 'addr-';

export type IconSource = 'Uploaded' | 'Discovered' | 'From an address';

/** Where one of your icons came from: its small source tag. Kept when the icon moves category. */
export function iconSourceTag(icon: Pick<Icon, 'id'>): IconSource {
	if (icon.id.startsWith(FOUND_ICON_ID_PREFIX)) return 'Discovered';
	if (icon.id.startsWith(ADDRESS_ICON_ID_PREFIX)) return 'From an address';
	return 'Uploaded';
}

/**
 * An icon's facts line: where it comes from and its category ("Uploaded · Uploads"), then its size in
 * pixels when known ("· 256×256"). The row's preview pop-up and the Edit icon dialog both show it.
 */
export function iconFactsText(icon: Pick<Icon, 'id'>, categoryName: string, size?: { width: number; height: number } | null): string {
	const parts: string[] = [iconSourceTag(icon), categoryName];
	if (size && size.width > 0 && size.height > 0) parts.push(`${size.width}×${size.height}`);
	return parts.filter((p) => !!p).join(' · ');
}

/** The category each source is filed in by default: its tag says nothing the category doesn't there. */
const SOURCE_HOME: Record<IconSource, string> = { Uploaded: 'uploads', Discovered: 'found', 'From an address': '' };

/**
 * The source tag a row shows next to the category, or null when it would only repeat it: an upload in
 * Uploads, a found icon in Discovered (or any category named like the tag). Kept where it
 * adds something: an upload filed in your own category, a picture From an address among the found ones.
 */
export function shownSourceTag(icon: Pick<Icon, 'id' | 'categoryId'>, categoryName: string): IconSource | null {
	const tag = iconSourceTag(icon);
	if (SOURCE_HOME[tag] === icon.categoryId) return null;
	const norm = (s: string) => s.trim().toLowerCase().replace(/s$/, '');
	return norm(categoryName) === norm(tag) || norm(categoryName) === norm(tag.replace(/ed$/, '')) ? null : tag;
}

/**
 * A default icon name from a picture's web address: its file name without the extension, else the
 * host name, else "Icon".
 */
export function nameFromAddress(address: string): string {
	try {
		const u = new URL(address.trim());
		const file = decodeURIComponent(u.pathname.replace(/\/+$/, '').replace(/^.*\//, ''));
		const base = file.replace(/\.[^.]+$/, '').trim();
		return (base || u.hostname || 'Icon').slice(0, 100);
	} catch {
		return 'Icon';
	}
}

/** The "Your icons" rule (uploaded or found: an image, not a preset), shared so the page and the picker always agree. */
export function isUploadedIcon(icon: Pick<Icon, 'imageUrl' | 'isPreset'>): boolean {
	return !!icon.imageUrl && !icon.isPreset;
}

/** Checks one place's shape as the server sends it (an icon's usage, a database check's finding). */
export function isIconUse(u: unknown): u is IconUse {
	if (!u || typeof u !== 'object') return false;
	const o = u as Record<string, unknown>;
	const optStr = (v: unknown) => v === undefined || typeof v === 'string';
	const optList = (v: unknown) => v === undefined || (Array.isArray(v) && v.every((x) => typeof x === 'string'));
	return (
		typeof o.kind === 'string' &&
		(KINDS as readonly string[]).includes(o.kind) &&
		typeof o.name === 'string' &&
		typeof o.dashboard === 'string' &&
		typeof o.dashboardId === 'string' &&
		optStr(o.id) &&
		optStr(o.dashboardPath) &&
		optStr(o.tabId) &&
		optList(o.folderIds) &&
		optList(o.folders)
	);
}

/** Checks a usage answer's shape; anything else throws (never read as "unused"). */
export function parseUsageResponse(raw: unknown): IconUsage {
	if (!raw || typeof raw !== 'object') throw new Error('the server sent an unreadable answer');
	const o = raw as Record<string, unknown>;
	if (typeof o.fetchedAt !== 'string' || !o.icons || typeof o.icons !== 'object' || Array.isArray(o.icons)) {
		throw new Error('the server sent an unreadable answer');
	}
	const icons = useMap(o.icons);
	if (o.packaged === undefined) return { fetchedAt: o.fetchedAt, icons };
	const p = o.packaged as Record<string, unknown> | null;
	if (!p || typeof p !== 'object' || Array.isArray(p)) throw new Error('the server sent an unreadable answer');
	return { fetchedAt: o.fetchedAt, icons, packaged: { images: useMap(p.images), names: useMap(p.names) } };
}

/** A key → places map from the usage answer; anything else throws. */
function useMap(raw: unknown): Record<string, IconUse[]> {
	if (!raw || typeof raw !== 'object' || Array.isArray(raw)) throw new Error('the server sent an unreadable answer');
	const out: Record<string, IconUse[]> = {};
	for (const [k, list] of Object.entries(raw as Record<string, unknown>)) {
		if (!Array.isArray(list) || !list.every(isIconUse)) throw new Error('the server sent an unreadable answer');
		out[k] = list;
	}
	return out;
}

function count(n: number, word: string): string {
	return `${n} ${word}${n === 1 ? '' : 's'}`;
}

function joinAnd(parts: string[]): string {
	if (parts.length <= 1) return parts.join('');
	return `${parts.slice(0, -1).join(', ')} and ${parts[parts.length - 1]}`;
}

/** "2 tiles and 1 folder": how many of each kind use the icon (none: ''). */
function usageCounts(uses: readonly IconUse[]): string {
	const parts = KINDS.map((k) => [k, uses.filter((u) => u.kind === k).length] as const)
		.filter(([, n]) => n > 0)
		.map(([k, n]) => {
			const cat = CATEGORY_KIND_WORD[k as keyof typeof CATEGORY_KIND_WORD];
			if (cat) return `${n} ${cat} ${n === 1 ? 'category' : 'categories'}`;
			return count(n, k);
		});
	return joinAnd(parts);
}

/** The dashboards an icon is used on, each once, in order. */
function usageDashboards(uses: readonly IconUse[]): string[] {
	const dashboards: string[] = [];
	for (const u of uses) {
		// A Discovery or category place is on no dashboard (its line says where it is).
		if (isSettingsUse(u)) continue;
		const d = u.dashboard || '(unnamed dashboard)';
		if (!dashboards.includes(d)) dashboards.push(d);
	}
	return dashboards;
}

/**
 * The group heading's usage part (Task 46: the places are listed under it, so they aren't named here):
 * "used by 3 tiles", "used by 2 tiles and 1 folder", or "not used".
 */
export function usedByLine(uses: readonly IconUse[]): string {
	return uses.length === 0 ? 'not used' : `used by ${usageCounts(uses)}`;
}

/** "Used by 3 tiles on Home, Media", "Used by 2 tiles and 1 folder on Home", or "Not used". */
export function usageSummary(uses: readonly IconUse[]): string {
	if (uses.length === 0) return 'Not used';
	const dashboards = usageDashboards(uses);
	return `Used by ${usageCounts(uses)}${dashboards.length ? ` on ${dashboards.join(', ')}` : ''}`;
}

/**
 * The one-line form for a row: usageSummary, but with more than two dashboards only the first is
 * named, "Used by 7 tiles on Weavers and 2 more" (the full list goes in usageTitle).
 */
export function usageShort(uses: readonly IconUse[]): string {
	const dashboards = usageDashboards(uses);
	if (dashboards.length <= 2) return usageSummary(uses);
	return `Used by ${usageCounts(uses)} on ${dashboards[0]} and ${dashboards.length - 1} more`;
}

export function usageTitle(uses: readonly IconUse[]): string {
	return uses.map(usePlace).join('\n');
}

/**
 * A name as a row shows it: a name that is just a long hex hash (an upload saved without a name) is
 * cut to its first 8 characters and "…"; any other name as it is. The stored name never changes.
 */
export function shownIconName(name: string): string {
	return /^[0-9a-f]{16,}$/i.test(name) ? `${name.slice(0, 8)}…` : name;
}

export type IconSort = 'name' | 'most-used' | 'unused-first';

/**
 * Your icons in the chosen order (the list is already by name). Most used: the most places first;
 * Not used first: the unused ones, then the rest. An icon whose use is unknown (null) counts as neither
 * used nor unused and goes last, so "unknown" is never shown as "not used". Ties keep the name order.
 */
export function sortIcons<T extends { id: string }>(icons: readonly T[], sort: IconSort, usesOf: (id: string) => readonly IconUse[] | null): T[] {
	return sortByUse(icons, sort, (i) => usesOf(i.id));
}

/** sortIcons for any list (the packaged icons too): `usesOf` gives a row's places, null = unknown. */
export function sortByUse<T>(rows: readonly T[], sort: IconSort, usesOf: (row: T) => readonly IconUse[] | null): T[] {
	if (sort === 'name') return [...rows];
	const rank = (r: T): number => {
		const u = usesOf(r);
		if (!u) return Number.POSITIVE_INFINITY;
		return sort === 'most-used' ? -u.length : u.length === 0 ? 0 : 1;
	};
	return [...rows].map((row, at) => ({ row, at, r: rank(row) })).sort((a, b) => a.r - b.r || a.at - b.at).map((x) => x.row);
}

const KIND_LABEL: Record<IconUse['kind'], string> = {
	tile: 'Tile',
	folder: 'Folder',
	tab: 'Tab',
	dashboard: 'Dashboard',
	'detector-category': 'Detector category',
	detector: 'Detector',
	'icon-category': 'Icon category',
	'background-category': 'Background category'
};

/** The kind word of a category place ("2 icon categories"), as the Manage categories dialogs name it. */
const CATEGORY_KIND_WORD = { 'detector-category': 'detector', 'icon-category': 'icon', 'background-category': 'background' } as const;

/** Where icon categories and background categories are managed (their Locate goes there, Task 82). */
export const ICON_CATEGORIES_PLACE = 'Settings › Icons';
export const BACKGROUND_CATEGORIES_PLACE = 'Settings › Backgrounds';

/** A Discovery place (no dashboard): a detector category or a detector. */
export const isDiscoveryUse = (u: Pick<IconUse, 'kind'>) => u.kind === 'detector-category' || u.kind === 'detector';

/** A place on a Settings page, on no dashboard: a Discovery place, or an icon or background category. */
export const isSettingsUse = (u: Pick<IconUse, 'kind'>) => isDiscoveryUse(u) || u.kind === 'icon-category' || u.kind === 'background-category';

/** Where a detector category or detector is managed (its Locate goes there). */
export const DISCOVERY_PLACE = 'Settings › Discovery › Detectors';

/** One line per place, for the in-use warning: 'Tile "Plex" on Home › Main, in folder "Media"'. */
export function usePlace(u: IconUse): string {
	const name = u.name ? `"${u.name}"` : '(unnamed)';
	if (u.kind === 'dashboard') return `Dashboard ${name}`;
	if (u.kind === 'icon-category') return `${KIND_LABEL[u.kind]} ${name} in ${ICON_CATEGORIES_PLACE}`;
	if (u.kind === 'background-category') return `${KIND_LABEL[u.kind]} ${name} in ${BACKGROUND_CATEGORIES_PLACE}`;
	if (u.kind === 'detector-category' || u.kind === 'detector') return `${KIND_LABEL[u.kind]} ${name} in ${DISCOVERY_PLACE}`;
	const dash = u.dashboard || '(unnamed dashboard)';
	if (u.kind === 'tab') return `Tab ${name} on ${dash}`;
	let s = `${KIND_LABEL[u.kind]} ${name} on ${dash}${u.tab ? ` › ${u.tab}` : ''}`;
	if (u.folder) s += `, in folder "${u.folder}"`;
	return s;
}

/** The words a place is found by in a search: its name and where it is ("Home › Media › Plex"). */
export function useSearchText(u: IconUse): string {
	return [u.name, u.dashboard, u.tab ?? '', ...(u.folders ?? (u.folder ? [u.folder] : []))].join(' › ').toLowerCase();
}

/**
 * Uploaded icons matching the search and the category filter ('' = all). The search (any case) matches
 * an icon's name, or the name or path of a place that uses it ("Media" finds the icons used on
 * Home › Media), when `usesOf` is given.
 */
export function filterIcons(
	icons: readonly Icon[],
	query: string,
	categoryId: string,
	usesOf?: (id: string) => readonly IconUse[] | null
): Icon[] {
	const q = query.trim().toLowerCase();
	return icons
		.filter(isUploadedIcon)
		.filter((i) => inCategory(categoryId, i.categoryId))
		.filter((i) => !q || i.name.toLowerCase().includes(q) || !!usesOf?.(i.id)?.some((u) => useSearchText(u).includes(q)))
		// By name, then id: a total order, so icons with the same name always list the same way.
		.sort((a, b) => a.name.localeCompare(b.name, undefined, { sensitivity: 'base' }) || (a.id < b.id ? -1 : a.id > b.id ? 1 : 0));
}

/** How many icons (any kind) are in each category. */
export function categoryCounts(icons: readonly Icon[]): Map<string, number> {
	const m = new Map<string, number>();
	for (const i of icons) m.set(i.categoryId, (m.get(i.categoryId) ?? 0) + 1);
	return m;
}

/** The user's own categories (not built in), in their order. */
export function userCategories(categories: readonly IconCategory[]): IconCategory[] {
	return categories.filter((c) => !c.isPreset).sort((a, b) => a.order - b.order);
}

/**
 * A file's name as an icon name: no extension, at most 100 characters; `fallback` (e.g. the tile's
 * name) when the file name gives none. The same rule the server applies to an upload with no name.
 */
export function nameFromFile(filename: string, fallback = 'Uploaded icon'): string {
	const base = filename.replace(/^.*[\\/]/, '').replace(/\.[^.]+$/, '').trim();
	return (base || fallback.trim() || 'Uploaded icon').slice(0, 100);
}

/**
 * The name rules the server applies (trimmed, 1–100 characters); null when fine. `what` is the noun
 * ('icon', 'background', 'category'): "The background name can't be empty."
 */
export function nameProblem(name: string, what: 'icon' | 'background' | 'category'): string | null {
	const n = name.trim();
	if (!n) return `The ${what} name can't be empty.`;
	if ([...n].length > 100) return `The ${what} name is too long (at most 100 characters).`;
	return null;
}

/** A new category's id: a slug of its name plus a random suffix (never shown). */
export function newCategoryId(name: string, rand: () => number = Math.random): string {
	const slug = name
		.toLowerCase()
		.normalize('NFKD')
		.replace(/[^a-z0-9]+/g, '-')
		.replace(/^-+|-+$/g, '')
		.slice(0, 40);
	const suffix = Math.floor(rand() * 36 ** 6)
		.toString(36)
		.padStart(6, '0');
	return `${slug || 'category'}-${suffix}`;
}

/** The allowed upload types (the server checks the same list). */
export const ICON_UPLOAD_TYPES = ['image/png', 'image/jpeg', 'image/gif', 'image/webp', 'image/svg+xml'] as const;

const ICON_UPLOAD_TYPE_NAMES: Record<(typeof ICON_UPLOAD_TYPES)[number], string> = {
	'image/png': 'PNG',
	'image/jpeg': 'JPG',
	'image/gif': 'GIF',
	'image/webp': 'WebP',
	'image/svg+xml': 'SVG'
};

/**
 * THE upload types in words ("PNG, JPG, GIF, WebP or SVG"), made from ICON_UPLOAD_TYPES, so every
 * place that names them (the icon picker, Edit tile's icon, Settings › Icons) says the same list.
 */
export const ICON_UPLOAD_KINDS: string = (() => {
	const names = ICON_UPLOAD_TYPES.map((t) => ICON_UPLOAD_TYPE_NAMES[t]);
	return `${names.slice(0, -1).join(', ')} or ${names[names.length - 1]}`;
})();

/** Why a file can't be uploaded before sending it, or null. */
export function uploadTypeProblem(file: Pick<File, 'type' | 'name'>): string | null {
	return (ICON_UPLOAD_TYPES as readonly string[]).includes(file.type)
		? null
		: `Not an image HOPS can use. Use ${ICON_UPLOAD_KINDS}.`;
}

/** What the icon library has to name an image by, as the shared iconLibrary store holds it. */
export interface LibraryForSummary {
	state: 'idle' | 'loading' | 'ok' | 'failed';
	icons: readonly Pick<Icon, 'name' | 'imageUrl' | 'isPreset'>[];
}

/**
 * The editor's one-line description of an image icon (iconUrl): "Uploaded icon: <name>" for one
 * of the user's uploads, "Dashboard icon: <name>" for a packaged one, and what any other address
 * is (a web image, an embedded image, an uploaded background). An upload the library doesn't list
 * says so, and a library that couldn't load says that, never a guess.
 */
export function iconUrlSummary(iconUrl: string, lib: LibraryForSummary): string {
	const u = iconUrl.trim();
	const named = (preset: boolean) => lib.icons.find((i) => i.imageUrl === u && !!i.isPreset === preset)?.name;
	if (/^\/icons\/[^/]+$/.test(u)) {
		const name = named(false);
		if (name) {
			if (u.startsWith(`/icons/${FOUND_ICON_ID_PREFIX}`)) return `Discovered: ${name}`;
			if (u.startsWith(`/icons/${ADDRESS_ICON_ID_PREFIX}`)) return `From an address: ${name}`;
			return `Uploaded icon: ${name}`;
		}
		if (lib.state === 'ok') return 'Uploaded icon (not in Settings › Icons)';
		if (lib.state === 'failed') return "Uploaded icon (its name couldn't be loaded)";
		return 'Uploaded icon';
	}
	const dash = /^\/api\/icons\/dashboard\/([^/]+?)(\.svg)?$/.exec(u);
	if (dash) return `Dashboard icon: ${named(true) ?? dash[1]}`;
	if (/^\/presets\/[^/]+$/.test(u)) return `Built-in background: ${u.slice('/presets/'.length)}`;
	if (/^\/backgrounds\/[^/]+$/.test(u)) return 'Uploaded background';
	if (/^data:image\//i.test(u)) return 'Image embedded in the tile';
	if (/^https?:\/\//i.test(u)) {
		// A picture at another site's address (put in by hand: Task 195 removes the rest): never shown.
		try {
			return `A picture on another site (${new URL(u).host}), not shown`;
		} catch {
			return 'A picture on another site, not shown';
		}
	}
	return `Image: ${u}`;
}

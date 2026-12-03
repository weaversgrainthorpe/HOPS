/**
 * The words of icons and of where pictures are used (Settings › Icons and › Backgrounds, the pickers, the in-use
 * questions), kept out of the components so they can be tested on their own. Every name here is plain text.
 */
import type { UsePlace } from '$lib/generated/wire';

/**
 * One place that shows an icon: the server's place, as sent (generated from store.UsePlace). A tile, folder, tab or
 * dashboard; an icon, background or detector category; a detector; a scan result.
 */
export type IconUse = UsePlace;

const KINDS = ['tile', 'folder', 'tab', 'dashboard', 'detector-category', 'detector', 'icon-category', 'background-category', 'scan-result'] as const;

/**
 * THE way to say where a picture lands (R3.4 review B5): "<category> in Settings › Icons" or "<category> in
 * Settings › Backgrounds". `section` is the page's name: "Icons" or "Backgrounds" (PICTURE_WORDS[kind].list).
 */
export function picturePlace(section: string, category: string): string {
	return `${category} in Settings › ${section}`;
}

/** Where a page's own icon goes (the tile dialog's lookup, Add to HOPS). */
export const DISCOVERED_PLACE = picturePlace('Icons', 'Discovered');

/**
 * THE line under Upload, on Settings › Icons and Settings › Backgrounds and in both pickers (owner
 * ruling Task 95, 2026-11-20; worded by the R3.4 review rulings, B5): every upload goes into the page's
 * Uploads category, and a picture is moved with its Edit… on that page. `section` as for picturePlace.
 */
export function uploadsHint(section: string): string {
	return `Uploads go into ${picturePlace(section, 'Uploads')}. To move one, open Settings › ${section} and use its Edit…`;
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
/** The same for backgrounds: their Uploads category, and the page it is on. */
export const BACKGROUND_UPLOADS_PLACE = 'Uploads (Settings › Backgrounds)';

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
		if (!u.dashboardId) continue;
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

const KIND_LABEL: Record<string, string> = {
	tile: 'Tile',
	folder: 'Folder',
	tab: 'Tab',
	dashboard: 'Dashboard',
	'detector-category': 'Detector category',
	detector: 'Detector',
	'icon-category': 'Icon category',
	'background-category': 'Background category',
	'scan-result': 'Scan result'
};

/** The kind word of a category place ("2 icon categories"), as the Manage categories dialogs name it. */
const CATEGORY_KIND_WORD = { 'detector-category': 'detector', 'icon-category': 'icon', 'background-category': 'background' } as const;

/** Where icon categories and background categories are managed (their Locate goes there, Task 82). */
export const ICON_CATEGORIES_PLACE = 'Settings › Icons';
export const BACKGROUND_CATEGORIES_PLACE = 'Settings › Backgrounds';

/** Where a detector category or detector is managed (its Locate goes there). */
export const DISCOVERY_PLACE = 'Settings › Discovery › Detectors';

/** One line per place, for the in-use warning: 'Tile "Plex" on Home › Main, in folder "Media"'. */
export function usePlace(u: IconUse): string {
	const name = u.name ? `"${u.name}"` : '(unnamed)';
	if (u.kind === 'dashboard') return `Dashboard ${name}`;
	if (u.kind === 'icon-category') return `${KIND_LABEL[u.kind]} ${name} in ${ICON_CATEGORIES_PLACE}`;
	if (u.kind === 'background-category') return `${KIND_LABEL[u.kind]} ${name} in ${BACKGROUND_CATEGORIES_PLACE}`;
	if (u.kind === 'detector-category' || u.kind === 'detector' || u.kind === 'scan-result') return `${KIND_LABEL[u.kind]} ${name} in ${DISCOVERY_PLACE}`;
	const dash = u.dashboard || '(unnamed dashboard)';
	if (u.kind === 'tab') return `Tab ${name} on ${dash}`;
	let s = `${KIND_LABEL[u.kind] ?? 'Place'} ${name} on ${dash}${u.tab ? ` › ${u.tab}` : ''}`;
	const inFolder = u.folders?.[u.folders.length - 1];
	if (inFolder) s += `, in folder "${inFolder}"`;
	return s;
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

/**
 * The editor's one-line description of an image icon (iconUrl) it holds by address (Discovery's detectors and
 * categories, until phase 3.7; a dashboard's icons are pointers, named from their entries): what the address is.
 * `name`: the picture's name, when the caller knows it.
 */
export function iconUrlSummary(iconUrl: string, name = ''): string {
	const u = iconUrl.trim();
	if (/^\/(icons|pictures)\/[^/]+$/.test(u)) return name ? `Your icon: ${name}` : 'One of your icons';
	const dash = /^\/api\/icons\/dashboard\/([^/]+?)(\.svg)?$/.exec(u);
	if (dash) return `Dashboard icon: ${name || dash[1]}`;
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

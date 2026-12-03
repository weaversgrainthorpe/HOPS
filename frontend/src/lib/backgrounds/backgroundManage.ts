/**
 * Background words and checks shared by the screens (Settings › Backgrounds, the background picker, removed pictures,
 * Check database), kept out of the components so they can be tested on their own. The list itself is the server's
 * (rework 3.4: PictureList); every name here is plain text, nothing is HTML.
 */
import type { ShowTarget } from '$lib/utils/showIt';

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

const KINDS = ['dashboard', 'tab', 'folder'] as const;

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

const named = (s: string | undefined) => (s && s.trim() ? s : '(no name)');

/**
 * A place by name, as the page lists it: "Home", "Home › Media", "Home › Media › Services"
 * (a nested folder names each folder on the way). A switched-off background says so.
 *
 * OLD PAIR (R3.4 review B10): over BackgroundUse, still used by InUseDeleteDialog, removed pictures and Check
 * database; the one list uses pictureBackgroundPlace / backgroundPlaceLabel over UsePlace (usage/places.ts). Carried
 * to the phase that moves removed pictures and Check database to UsePlace: delete this pair then.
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
function usageCounts(uses: readonly { kind: string }[]): string {
	return joinAnd(
		KINDS.map((k) => [k, uses.filter((u) => u.kind === k).length] as const)
			.filter(([, n]) => n > 0)
			.map(([k, n]) => count(n, k))
	);
}

/**
 * The group heading's usage part (Task 46: every place is listed under it, so none is named here):
 * "used by 2 dashboards and 1 folder", or "not used". The kinds in the order its places are listed
 * (dashboards, tabs, folders); an icon's line is iconManage's (tiles first).
 */
export function usedByLine<U extends { kind: string }>(uses: readonly U[]): string {
	return uses.length === 0 ? 'not used' : `used by ${usageCounts(uses)}`;
}

/**
 * Where Locate goes: a tab switches to it; a folder opens its chain and is marked (the reports' Locate,
 * showOnDashboard). A dashboard has no tab or folder to show: null, and the caller opens the dashboard.
 *
 * OLD PAIR (R3.4 review B10): over BackgroundUse, still used by InUseDeleteDialog, removed pictures and Check
 * database; the one list uses pictureBackgroundPlace / backgroundPlaceLabel over UsePlace (usage/places.ts). Carried
 * to the phase that moves removed pictures and Check database to UsePlace: delete this pair then.
 */
export function locateTarget(u: BackgroundUse): ShowTarget | null {
	if (u.kind === 'dashboard' || !u.tabId) return null;
	const base = { dashboardId: u.dashboardId, dashboardPath: u.dashboardPath, dashboardName: u.dashboard, tabId: u.tabId };
	if (u.kind === 'tab') return { kind: 'tab', id: u.tabId, folderIds: [], ...base };
	return { kind: 'folder', id: u.id, folderIds: u.folderIds && u.folderIds.length ? [...u.folderIds] : [u.id], ...base };
}

/**
 * What happens to the places using a background once it is deleted anyway, a sentence for each kind of place there
 * is: the delete clears each (store.DeleteBackground: the choice goes, a slideshow loses the picture), so a dashboard
 * is drawn with no background (its theme's), a tab with its dashboard's, a folder with what's behind it.
 */
export function afterDeleteText(uses: readonly { kind: string; slideshow?: boolean }[]): string {
	const single = uses.filter((u) => !u.slideshow);
	const out: string[] = [];
	if (single.some((u) => u.kind === 'dashboard')) out.push("A dashboard shows its theme's plain background instead.");
	if (single.some((u) => u.kind === 'tab')) out.push("A tab shows its dashboard's background instead.");
	if (single.some((u) => u.kind === 'folder')) out.push('A folder shows what is behind it.');
	if (uses.some((u) => u.slideshow)) out.push('A slideshow goes on with its other backgrounds; one with none left shows what is behind it.');
	return out.join(' ');
}

/** "2.0 MB, 1920×1080", a background row's sizes as its details line says them; what isn't known is left out. */
export function rowSizeText(row: { bytes?: number; width?: number; height?: number; sizeUnread?: boolean }): string {
	const parts: string[] = [];
	if (row.bytes) parts.push(sizeText(row.bytes));
	if (row.width && row.height) parts.push(`${row.width}×${row.height}`);
	else if (row.sizeUnread) parts.push(SIZE_UNREAD);
	return parts.join(', ');
}

/** Said in a picture's facts when its size in pixels couldn't be read (it may be damaged; R3.4 review S3). */
export const SIZE_UNREAD = "size in pixels couldn't be read";

export function sizeText(bytes: number): string {
	if (bytes < 1024) return `${bytes} bytes`;
	if (bytes < 1024 * 1024) return `${Math.round(bytes / 1024)} KB`;
	return `${(bytes / (1024 * 1024)).toFixed(1)} MB`;
}

/** A background's bigger view on hover (PreviewThumb's largeSize): about 320 px wide, at its own proportions. */
export const BACKGROUND_PREVIEW_SIZE = 320;

/** The picture types an upload may be (the server's own list). */
export const BACKGROUND_UPLOAD_TYPES = ['image/jpeg', 'image/png', 'image/gif', 'image/webp'] as const;

/** Why a chosen file can't be sent, in words, or null. */
export function backgroundTypeProblem(file: { type: string; name: string }): string | null {
	if ((BACKGROUND_UPLOAD_TYPES as readonly string[]).includes(file.type)) return null;
	return "That file isn't a picture HOPS can use. Choose a JPEG, PNG, GIF or WebP picture.";
}

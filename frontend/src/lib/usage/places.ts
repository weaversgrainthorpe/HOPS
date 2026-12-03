/**
 * The places that use an icon or a background picture, as Settings › Icons and Settings › Backgrounds
 * list them under each one (shared/UsageGroup.svelte): one row per place, laid out like a Duplicates
 * tile row (a picture, the name in bold, where it is in small text) with its own buttons. Every name is
 * plain text; nothing is HTML.
 */
import type { ShowTarget } from '$lib/utils/showIt';
import type { ReportTile, BackgroundPlaceRef } from '$lib/editor/reportActions';
import { DISCOVERY_PLACE, ICON_CATEGORIES_PLACE, BACKGROUND_CATEGORIES_PLACE, type IconUse } from '$lib/icons/iconManage';
import { placeLabel, locateTarget, type BackgroundUse } from '$lib/backgrounds/backgroundManage';
import { manageCategoriesHref } from '$lib/icons/categoryIcon';
import type { UsePlace } from '$lib/generated/wire';

export interface UsagePlace {
	/** Stable across a usage refresh (its kind and id), so a row's open dialog survives one. */
	key: string;
	/** Plus a picture kept in a list (Task 195: one of Your icons or Your backgrounds, removed). */
	kind: string;
	/** In bold. */
	name: string;
	/** In small text under the name. */
	path: string;
	/** The place's own picture (a tile's icon), when it has one to show. */
	icon?: string;
	iconUrl?: string;
	/** A tile: Locate and Edit… are the reports' (ReportRowActions), with the same revision-checked save. */
	tile?: ReportTile;
	/** Where Locate goes (a tab, a folder). */
	locate?: ShowTarget;
	/** A dashboard: Locate opens it (showOnDashboard has nothing on it to mark). */
	dashboardPath?: string;
	/**
	 * A Settings page that manages it (a detector, or a category: its page's Manage categories dialog,
	 * `?manage=categories&category=<id>`): Locate opens it.
	 */
	settingsHref?: string;
	/** Dashboard name, for a failed navigation's message. */
	dashboardName?: string;
	/**
	 * A dashboard, tab or folder on Settings › Backgrounds: Locate, and Edit… for its background, saved
	 * straight to the dashboard with the reports' revision-checked save (PlaceBackgroundActions).
	 */
	background?: BackgroundPlaceRef;
}

/** One part of a group's details line; `tag` is drawn as a small pill, `problem` in the error colour. */
export interface UsagePart {
	text: string;
	kind?: 'tag' | 'problem';
}

/** How many places a group lists before "Show all n". */
export const PLACES_SHOWN = 5;

const named = (s: string | undefined) => (s && s.trim() ? s : '(no name)');

/**
 * One place that uses an icon. A tile is named and found by its path (Dashboard › Tab › Folder…); a
 * folder, tab or dashboard says what it is. Locate and Edit… need the ids the server sends; without
 * them the row has no buttons rather than buttons that go nowhere.
 */
export function iconPlace(u: IconUse, at: number, picture: { icon?: string; iconUrl?: string } = {}): UsagePlace {
	const key = u.id ? `${u.kind}:${u.dashboardId}:${u.id}` : `${u.kind}#${at}`;
	const folders = u.folders ?? [];
	const where = [named(u.dashboard), ...(u.kind === 'dashboard' ? [] : [named(u.tab)]), ...folders.map(named)];
	const ids = !!u.id && u.dashboardPath !== undefined;
	const base = { key, kind: u.kind, name: named(u.name), ...picture };
	switch (u.kind) {
		case 'detector-category':
			return { ...base, path: `Detector category in ${DISCOVERY_PLACE}`, settingsHref: manageCategoriesHref('detector', u.id) };
		case 'detector':
			return { ...base, path: `Detector in ${DISCOVERY_PLACE}`, settingsHref: '/settings/discovery/detectors' };
		case 'scan-result':
			return { ...base, path: `Scan result in Settings › Discovery`, settingsHref: '/settings/discovery' };
		case 'icon-category':
			return { ...base, path: `Icon category in ${ICON_CATEGORIES_PLACE}`, settingsHref: manageCategoriesHref('icon', u.id) };
		case 'background-category':
			return { ...base, path: `Background category in ${BACKGROUND_CATEGORIES_PLACE}`, settingsHref: manageCategoriesHref('background', u.id) };
		case 'dashboard':
			return { ...base, path: 'Dashboard', ...(ids ? { dashboardPath: u.dashboardPath, dashboardName: u.dashboard } : {}) };
		case 'tab':
			return {
				...base,
				path: `Tab on ${where[0]}`,
				...(ids && u.tabId ? { locate: target(u, 'tab', u.tabId, []) } : {})
			};
		case 'folder':
			return {
				...base,
				path: `Folder on ${where.join(' › ')}`,
				...(ids && u.tabId ? { locate: target(u, 'folder', u.id!, [...(u.folderIds ?? []), u.id!]) } : {})
			};
		default:
			return {
				...base,
				path: where.join(' › '),
				...(ids && u.tabId
					? {
							tile: {
								id: u.id!,
								name: u.name,
								dashboardId: u.dashboardId,
								dashboardPath: u.dashboardPath!,
								dashboardName: u.dashboard,
								tabId: u.tabId,
								folderIds: [...(u.folderIds ?? [])]
							}
						}
					: {})
			};
	}
}

function target(u: IconUse, kind: 'tab' | 'folder', id: string, folderIds: string[]): ShowTarget {
	return { kind, id, folderIds, dashboardId: u.dashboardId, dashboardPath: u.dashboardPath!, dashboardName: u.dashboard, tabId: u.tabId! };
}

const BG_KIND: Record<BackgroundUse['kind'], string> = { dashboard: 'Dashboard', tab: 'Tab', folder: 'Folder' };

/**
 * One dashboard, tab or folder whose background shows a picture, by name ("Home", "Home › Media",
 * "Home › Media › Services"); the small line says what it is, and when the picture is one of a
 * slideshow's. Each has Locate and Edit… (its background picker, saved straight to its dashboard), the
 * same for all three kinds (Task 48).
 *
 * OLD PAIR (R3.4 review B10): over BackgroundUse, still used by InUseDeleteDialog, removed pictures and Check
 * database; the one list uses pictureBackgroundPlace / backgroundPlaceLabel over UsePlace (usage/places.ts). Carried
 * to the phase that moves removed pictures and Check database to UsePlace: delete this pair then.
 */
export function backgroundPlace(u: BackgroundUse, at: number): UsagePlace {
	const t = locateTarget(u);
	return {
		key: u.id ? `${u.kind}:${u.dashboardId}:${u.id}` : `${u.kind}#${at}`,
		kind: u.kind,
		name: placeLabel(u),
		path: BG_KIND[u.kind] + (u.slideshow ? ', one of its slideshow backgrounds' : ''),
		...(t ? { locate: t } : { dashboardPath: u.dashboardPath, dashboardName: u.dashboard }),
		background: { kind: u.kind, id: u.id, name: placeLabel(u), dashboardId: u.dashboardId, dashboardName: u.dashboard }
	};
}

const PLACE_KIND: Record<string, string> = { dashboard: 'Dashboard', tab: 'Tab', folder: 'Folder' };

/**
 * One place whose background shows a picture, as the server sends it (the pictures tables): a dashboard, tab or
 * folder by name ("Home", "Home › Media", "Home › Media › Services"), with Locate and Edit… (its background
 * picker), the same for all three kinds (Task 48); a background category is the icon list's place.
 */
export function pictureBackgroundPlace(u: UsePlace, at: number): UsagePlace {
	if (!PLACE_KIND[u.kind]) return iconPlace(u, at);
	const name = backgroundPlaceLabel(u);
	const key = u.id ? `${u.kind}:${u.dashboardId}:${u.id}` : `${u.kind}#${at}`;
	const base = { dashboardId: u.dashboardId, dashboardPath: u.dashboardPath ?? '', dashboardName: u.dashboard };
	const locate: ShowTarget | null =
		u.kind === 'dashboard' || !u.tabId
			? null
			: u.kind === 'tab'
				? { kind: 'tab', id: u.tabId, folderIds: [], tabId: u.tabId, ...base }
				: { kind: 'folder', id: u.id ?? '', folderIds: [...(u.folderIds ?? []), u.id ?? ''], tabId: u.tabId, ...base };
	return {
		key,
		kind: u.kind,
		name,
		path: PLACE_KIND[u.kind] + (u.slideshow ? ', one of its slideshow backgrounds' : ''),
		...(locate ? { locate } : { dashboardPath: u.dashboardPath, dashboardName: u.dashboard }),
		background: { kind: u.kind as 'dashboard' | 'tab' | 'folder', id: u.id ?? '', name, dashboardId: u.dashboardId, dashboardName: u.dashboard }
	};
}

/** A background place by name: its dashboard, then its tab, its folders and the folder itself. */
export function backgroundPlaceLabel(u: UsePlace): string {
	const parts = [named(u.dashboard)];
	if (u.kind === 'tab' || u.kind === 'folder') parts.push(named(u.tab));
	if (u.kind === 'folder') parts.push(...(u.folders ?? []).map(named), named(u.name));
	return parts.join(' › ');
}

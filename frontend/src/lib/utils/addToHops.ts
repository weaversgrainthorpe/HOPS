// "Add to HOPS": the bookmarklet and the /add page's parameter handling. Pure, so unit-tested.
//
// The bookmarklet only OPENS <HOPS>/add with the page's address, title and icon; the query
// parameters only prefill the form. Nothing is created until a signed-in user clicks Add (which
// saves through the normal dashboard save, with CSRF). Every parameter is untrusted text: shown
// as text, capped, and the address and icon must be http(s).
import type { Container, LayoutDashboard } from '$lib/types/layout';

export const NAME_MAX = 100;
export const URL_MAX = 2048;

/**
 * The bookmarklet for a HOPS at `origin`: opens `<origin>/add?url=…&name=…&icon=…` in a new tab,
 * with no opener. The icon is the page's apple-touch-icon, else its rel=icon, else /favicon.ico.
 * No external script, no whitespace. Clicked on a HOPS page itself (HOPS sets window.hopsAdd), it
 * hands the address to that page instead, which opens /add in place, keeping any edit in progress.
 */
export function buildBookmarklet(origin: string): string {
	const target = JSON.stringify(`${origin.replace(/\/+$/, '')}/add?url=`);
	const code =
		'(function(d,l,i,u){' +
		"l=d.querySelector('link[rel~=apple-touch-icon]')||d.querySelector('link[rel~=icon]')," +
		"i=l&&l.href?l.href:location.origin+'/favicon.ico';" +
		`u=${target}+encodeURIComponent(location.href)+'&name='+encodeURIComponent(d.title)+'&icon='+encodeURIComponent(i);` +
		"window.hopsAdd?window.hopsAdd(u):window.open(u,'_blank','noopener')" +
		'})(document)';
	return 'javascript:' + code;
}

/**
 * Where the bookmark goes when it is clicked on a HOPS page (window.hopsAdd): its /add address, opened
 * in place on THIS HOPS (`path`, keeping any edit in progress), never in a new tab (Task 123). A bookmark
 * made at another address (the same HOPS reached at home and away, say) also opens here: `other` names
 * that address, so the page can say which HOPS it adds to. Null when it isn't an /add address.
 */
export function inPlaceAdd(u: string, origin: string): { path: string; other?: string } | null {
	let to: URL;
	try {
		to = new URL(u);
	} catch {
		return null;
	}
	if (to.pathname !== '/add') return null;
	return { path: to.pathname + to.search, ...(to.origin !== origin ? { other: to.origin } : {}) };
}

/** What HOPS says when a bookmark made for `other` adds to the HOPS at `origin` instead. */
export const otherHopsText = (other: string, origin: string) =>
	`This Add to HOPS bookmark was made for ${other}. Clicked here, it adds to this HOPS (${origin}) instead.`;

/** A name as plain text: no control characters, single spaces, trimmed, at most NAME_MAX. */
export function cleanName(raw: string): string {
	// eslint-disable-next-line no-control-regex
	return raw.replace(/[\u0000-\u001f\u007f]/g, ' ').replace(/\s+/g, ' ').trim().slice(0, NAME_MAX).trim();
}

/** `raw` as an http(s) URL string, or null. */
function httpUrl(raw: string): string | null {
	try {
		const u = new URL(raw);
		return u.protocol === 'http:' || u.protocol === 'https:' ? raw : null;
	} catch {
		return null;
	}
}

export interface AddParams {
	url: string;
	name: string;
	iconUrl: string;
	/** Why a parameter was not used, for the page to show. */
	problems: string[];
}

/** The /add query parameters, checked. A refused one is left empty and its reason listed. */
export function parseAddParams(p: URLSearchParams): AddParams {
	const problems: string[] = [];
	const rawUrl = (p.get('url') ?? '').trim();
	let url = '';
	if (rawUrl) {
		if (rawUrl.length > URL_MAX) problems.push(`The page address is too long (over ${URL_MAX} characters), so it wasn't filled in.`);
		else if (!httpUrl(rawUrl)) problems.push("The page address can't be used: only http:// and https:// addresses can be added this way.");
		else url = rawUrl;
	}
	let name = cleanName(p.get('name') ?? '');
	if (!name && url) name = cleanName(new URL(url).hostname);
	const rawIcon = (p.get('icon') ?? '').trim();
	let iconUrl = '';
	if (rawIcon) {
		if (rawIcon.length <= URL_MAX && httpUrl(rawIcon)) iconUrl = rawIcon;
		else problems.push("The page's icon can't be used (not an http:// or https:// image address), so the tile has no icon yet.");
	}
	return { url, name, iconUrl, problems };
}

/** Every folder on tab `tabId` (nested ones too), labelled with its path. */
export function foldersOf(d: LayoutDashboard, tabId: string): { id: string; label: string }[] {
	const tab = d.tabs.find((t) => t.id === tabId);
	const out: { id: string; label: string }[] = [];
	const walk = (c: Container | undefined, path: string[]) => {
		for (const n of Array.isArray(c?.children) ? c!.children : []) {
			if (n?.kind !== 'folder') continue;
			const p = [...path, n.name || 'Unnamed folder'];
			out.push({ id: n.id, label: p.join(' › ') });
			walk(n.content, p);
		}
	};
	walk(tab?.root, []);
	return out;
}

/**
 * Where the destination tree (DestinationTree, audit D5) opens for a remembered place: the rows to expand
 * (the dashboard, the tab and every folder above the chosen one) and the chosen row's key.
 */
export function treePlace(d: LayoutDashboard, tabId: string, folderId?: string): { expanded: string[]; chosen: string } {
	const expanded = [`d:${d.id}`, `t:${d.id}:${tabId}`];
	const tab = d.tabs.find((t) => t.id === tabId);
	if (!tab) return { expanded: [`d:${d.id}`], chosen: '' };
	if (!folderId) return { expanded: [`d:${d.id}`], chosen: `t:${d.id}:${tabId}` };
	const path = (c: Container | undefined, trail: string[]): string[] | null => {
		for (const n of Array.isArray(c?.children) ? c!.children : []) {
			if (n?.kind !== 'folder') continue;
			if (n.id === folderId) return trail;
			const deeper = path(n.content, [...trail, `f:${d.id}:${n.id}`]);
			if (deeper) return deeper;
		}
		return null;
	};
	const above = path(tab.root, []);
	if (!above) return { expanded: [`d:${d.id}`], chosen: `t:${d.id}:${tabId}` };
	return { expanded: [...expanded, ...above], chosen: `f:${d.id}:${folderId}` };
}

// ---------------------------------------------------------------- per-browser memory

const LAST_KEY = 'hops.addToHops.last';

export interface LastTarget {
	dashboardId: string;
	tabId?: string;
	folderId?: string;
}

/** Where this browser last added a page (a convenience; absent or unreadable = none). */
export function readLastTarget(): LastTarget | null {
	try {
		const v = JSON.parse(localStorage.getItem(LAST_KEY) ?? 'null');
		return v && typeof v.dashboardId === 'string' ? (v as LastTarget) : null;
	} catch {
		return null;
	}
}

export function writeLastTarget(t: LastTarget): void {
	try {
		localStorage.setItem(LAST_KEY, JSON.stringify(t));
	} catch {
		/* a per-browser convenience only: the tile was still added */
	}
}

const VIEWED_KEY = 'hops.lastViewedDashboard';

export interface LastViewed {
	dashboardId: string;
	tabId?: string;
}

/** Remember the dashboard (and tab) this browser last showed, for /add's default. A convenience only. */
export function writeLastViewed(v: LastViewed): void {
	try {
		localStorage.setItem(VIEWED_KEY, JSON.stringify(v));
	} catch {
		/* per-browser convenience: /add falls back to the last add target */
	}
}

export function readLastViewed(): LastViewed | null {
	try {
		const v = JSON.parse(localStorage.getItem(VIEWED_KEY) ?? 'null');
		return v && typeof v.dashboardId === 'string' ? (v as LastViewed) : null;
	} catch {
		return null;
	}
}

export interface AddDefault {
	dashboardId: string;
	tabId?: string;
	folderId?: string;
	/** Why this dashboard: it has an open edit (session or parked draft) here, was last viewed, last added to, or is first. */
	reason: 'editing' | 'viewed' | 'last-add' | 'first';
}

/**
 * /add's default target, in order: the dashboard with an edit session or parked draft in this
 * browser; the dashboard last viewed here; the last add target; the first dashboard. Only ids that
 * still exist count. The tab is the one last viewed (or last added to) on that dashboard, if known.
 */
export function resolveAddDefault(o: {
	ids: readonly string[];
	editingId?: string | null;
	lastViewed?: LastViewed | null;
	lastTarget?: LastTarget | null;
}): AddDefault | null {
	const has = (id: string | null | undefined): id is string => !!id && o.ids.includes(id);
	const tabFor = (id: string): Pick<AddDefault, 'tabId' | 'folderId'> => {
		if (o.lastViewed?.dashboardId === id && o.lastViewed.tabId) return { tabId: o.lastViewed.tabId };
		if (o.lastTarget?.dashboardId === id && o.lastTarget.tabId) {
			return { tabId: o.lastTarget.tabId, ...(o.lastTarget.folderId ? { folderId: o.lastTarget.folderId } : {}) };
		}
		return {};
	};
	if (has(o.editingId)) return { dashboardId: o.editingId, ...tabFor(o.editingId), reason: 'editing' };
	if (has(o.lastViewed?.dashboardId)) return { dashboardId: o.lastViewed.dashboardId, ...tabFor(o.lastViewed.dashboardId), reason: 'viewed' };
	if (has(o.lastTarget?.dashboardId)) return { dashboardId: o.lastTarget.dashboardId, ...tabFor(o.lastTarget.dashboardId), reason: 'last-add' };
	return o.ids.length ? { dashboardId: o.ids[0], reason: 'first' } : null;
}

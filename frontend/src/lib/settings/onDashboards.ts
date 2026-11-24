/**
 * Already on your dashboards (Task 142, shown on the row since Task 146): a found link that matches a
 * tile's link on any dashboard stays in the list, marked "Already a tile (n)", and is never ticked for
 * you (it would be a duplicate, not a discovery). Its mark opens to each tile that uses it, with the
 * shared Locate (PlacesList). Both kinds of job use it: a network scan and a check of a file.
 *
 * Links are compared normalised: the scheme and the host in lower case, the usual port dropped, a
 * final slash ignored, the path compared as written. The query and the fragment are ignored.
 */
import type { LayoutDoc } from '$lib/types/layout';
import { eachTile } from '$lib/utils/duplicates';
import type { DiscoveryResult } from '$lib/utils/api';
import type { Place } from '$lib/components/shared/PlacesList.svelte';
import { formatCount } from '$lib/utils/formatCount';

const USUAL_PORT: Record<string, string> = { 'http:': '80', 'https:': '443' };

/** The comparison key of a link, or null when it isn't a web address. */
export function linkKey(raw: string | null | undefined): string | null {
	const s = typeof raw === 'string' ? raw.trim() : '';
	if (!s) return null;
	let u: URL;
	try {
		u = new URL(s);
	} catch {
		return null;
	}
	const scheme = u.protocol.toLowerCase();
	if (scheme !== 'http:' && scheme !== 'https:') return null;
	const host = u.hostname.toLowerCase().replace(/\.$/, '');
	const port = u.port && u.port !== USUAL_PORT[scheme] ? `:${u.port}` : '';
	const path = u.pathname.replace(/\/+$/, '');
	return `${scheme}//${host}${port}${path}`;
}

/** True when two links are the same site (linkKey). */
export function sameLink(a: string | null | undefined, b: string | null | undefined): boolean {
	const ka = linkKey(a);
	return ka !== null && ka === linkKey(b);
}

/** Which of the row's links matched a tile: its address, its link by name (Your domain), the address its proxy forwards to, or another path. */
export type MatchBy = 'address' | 'name' | 'proxy' | 'site' | 'path';

/** Where a tile is: its name, the dashboard it is on, and whether its away link is the one that matched. */
export interface TilePlace {
	tile: string;
	dashboard: string;
	away?: boolean;
	/** Set by rowPlaces: the row's other path that matched (its own link and address need no note). */
	path?: string;
	/** Set by rowPlaces: which of the row's links matched. */
	by?: MatchBy;
	/** Where Locate goes, and the path shown (Dashboard › Tab › Folder…). */
	tileId: string;
	dashboardId: string;
	dashboardPath: string;
	tabId: string;
	tabName: string;
	folders: Array<{ id: string; name: string }>;
}

/** Every tile's link key (its link, and its away link), with where each tile with that link is. */
export function tilePlaces(doc: LayoutDoc | null | undefined): Map<string, TilePlace[]> {
	const out = new Map<string, TilePlace[]>();
	const put = (key: string | null, place: TilePlace) => {
		if (key === null) return;
		const list = out.get(key);
		if (list) list.push(place);
		else out.set(key, [place]);
	};
	eachTile(doc, ({ tile, dashboard, tabId, tabName, folders }) => {
		const name = typeof tile.name === 'string' && tile.name.trim() ? tile.name : tile.url;
		const at = {
			tile: name, dashboard: dashboard.name, tileId: tile.id, dashboardId: dashboard.id, dashboardPath: dashboard.path,
			tabId, tabName, folders
		};
		const key = linkKey(tile.url);
		put(key, at);
		const away = linkKey(typeof tile.awayUrl === 'string' ? tile.awayUrl : '');
		if (away !== null && away !== key) put(away, { ...at, away: true });
	});
	return out;
}

/** A row's links, each with the path note it gets when it is the one that matches ('' for none), and which link it is. */
type RowLink = { url: string; path: string; by: MatchBy };

/**
 * The links a row stands for: its link, its own address (a network row whose link was switched to its
 * name on Your domain keeps its address there), the address its proxy forwards to (a file row: http and
 * https, as the file may not say), the address in the file showing the same app (a file row, Task 160: http
 * and https), its link by name when that is the same app, and its other paths.
 */
export function rowLinks(r: Pick<DiscoveryResult, 'suggestedUrl' | 'rawFingerprint' | 'domainCheck'>): RowLink[] {
	const dc = r.domainCheck;
	const byName = !!dc && dc.outcome === 'same' && !!dc.url;
	// The row's link is its link by name when Your domain switched it to the name.
	const out: RowLink[] = [{ url: r.suggestedUrl, path: '', by: byName && sameLink(r.suggestedUrl, dc!.url) ? 'name' : 'address' }];
	if (dc?.addressUrl) out.push({ url: dc.addressUrl, path: '', by: 'address' });
	if (byName) out.push({ url: dc!.url!, path: '', by: 'name' });
	const behind = r.rawFingerprint?.behind;
	if (Array.isArray(behind))
		for (const b of behind)
			if (typeof b === 'string' && b) out.push({ url: `http://${b}/`, path: '', by: 'proxy' }, { url: `https://${b}/`, path: '', by: 'proxy' });
	const same = r.rawFingerprint?.sameSite;
	if (Array.isArray(same))
		for (const b of same)
			if (typeof b === 'string' && b) out.push({ url: `http://${b}/`, path: '', by: 'site' }, { url: `https://${b}/`, path: '', by: 'site' });
	const paths = r.rawFingerprint?.paths;
	if (Array.isArray(paths))
		for (const p of paths) {
			if (typeof p !== 'string') continue;
			let path = p;
			try {
				path = new URL(p).pathname;
			} catch {
				/* shown as written */
			}
			out.push({ url: p, path, by: 'path' });
		}
	return out;
}

/** The tiles a row is already on (none: it is new). */
export function rowPlaces(r: Pick<DiscoveryResult, 'suggestedUrl' | 'rawFingerprint' | 'domainCheck'>, places: Map<string, TilePlace[]>): TilePlace[] {
	const seen = new Set<string>();
	const out: TilePlace[] = [];
	for (const link of rowLinks(r)) {
		const key = linkKey(link.url);
		if (key === null) continue;
		for (const p of places.get(key) ?? []) {
			// One entry per tile (two tiles of one name on one dashboard are two places).
			const id = `${p.dashboardId}\u0000${p.tileId}`;
			if (!seen.has(id)) {
				seen.add(id);
				out.push({ ...p, by: link.by, ...(link.path ? { path: link.path } : {}) });
			}
		}
	}
	return out;
}

const BY_TEXT: Record<MatchBy, string> = {
	address: 'same address',
	name: 'same name link',
	proxy: 'the address your proxy sends it to',
	site: 'its address in your file',
	path: ''
};

/** How a tile matched, in plain words: "same address", "its away link", "another page of the site (/admin)". */
export function matchText(p: TilePlace): string {
	const notes = [p.away ? 'its away link' : BY_TEXT[p.by ?? 'address'], p.path ? `another page of the site (${p.path})` : ''].filter(Boolean);
	return notes.join(', ');
}

const named = (s: string, fallback: string) => (s && s.trim() ? s : fallback);

/**
 * The row's mark: "Already a tile" with how many, as "Already a tile (2)".
 */
export function alreadyMark(places: TilePlace[]): string {
	return `Already a tile (${formatCount(places.length)})`;
}

/**
 * Each tile a row is already on, for the shared places list (PlacesList, as Settings › HOPS helpers'
 * SSH script tiles list them): its path, Dashboard › Tab › Folder… › Tile, then how it matched after a dash,
 * and the shared Locate (showOnDashboard) to the tile.
 */
export function alreadyPlaces(places: TilePlace[]): Place[] {
	return places.map((p) => {
		const path = [named(p.dashboard, '(unnamed dashboard)'), named(p.tabName, '(unnamed tab)'), ...p.folders.map((f) => named(f.name, 'Untitled folder')), named(p.tile, '(unnamed tile)')];
		return {
			key: `${p.dashboardId}:${p.tileId}`,
			label: `${path.join(' › ')} – ${matchText(p)}`,
			locate: {
				kind: 'tile', id: p.tileId, dashboardId: p.dashboardId, dashboardPath: p.dashboardPath, dashboardName: p.dashboard,
				tabId: p.tabId, folderIds: p.folders.map((f) => f.id)
			}
		};
	});
}

/** The summary's count: "2 are already on your dashboards (left unticked)". */
export function alreadyCountText(n: number): string {
	return `${formatCount(n)} ${n === 1 ? 'is' : 'are'} already on your dashboards (left unticked)`;
}

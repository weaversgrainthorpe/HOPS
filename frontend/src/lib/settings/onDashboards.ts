/**
 * Already on your dashboards (Task 142, shown on the row since Task 146; one rule since Task 164: a tile
 * there has the same web address). A row whose own address (the one HOPS found, never one typed in Edit… or the
 * Tile address box) a tile has is Added: HOPS works that out (linkkey.Key, the same rule) and the row is
 * read-only. Any other row that a tile matches by the row's Tile address as typed (saved or not; controller
 * 2026-12-12: never a read-only dead end), one of its other paths, or a tile's away link stays in the list, marked
 * "Already a tile (n)", and is never ticked for you (it would be a duplicate, not a discovery). Its mark opens
 * to each tile that uses it, with the shared Locate (PlacesList). Both kinds of job use it: a network scan and
 * a check of a file (3.7c review S3: one "same address" rule for Added and Already a tile).
 *
 * Links are compared normalised (linkKey): the scheme and the host in lower case, the usual port dropped, a
 * final slash ignored, the path compared as written. The query and the fragment are ignored.
 */
import type { TreeConfig } from '#lib/types/layout.ts';
import { eachTile } from '#lib/utils/duplicates.ts';
import type { ShownResult } from '#lib/utils/api.ts';
import type { Place } from '#lib/components/shared/PlacesList.svelte';
import { formatCount } from '#lib/utils/formatCount.ts';
import { named } from '#lib/utils/untitled.ts';

/**
 * The one rule, in the owner's words (Task 164), with which mark a row gets (3.7c review S3): said on Sites from
 * a file and on the results page.
 */
export const ALREADY_RULE =
	'A site is already on your dashboards when a tile there has the address HOPS found for it (its row is marked Added), or when a tile there has the address you typed as its Tile address, one of the row\'s Other addresses, or any of these as its away link (its row is marked Already a tile).';

const USUAL_PORT: Record<string, string> = { 'http:': '80', 'https:': '443' };

/**
 * The comparison key of a link, or null when it isn't a web address: THE "same address" rule. Twin of the
 * server's linkkey.Key (backend/internal/linkkey/linkkey.go); shared cases:
 * backend/internal/linkkey/testdata/link_key_cases.json.
 */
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

/** Which of the row's links matched a tile: its Tile address, or another of its paths. */
export type MatchBy = 'address' | 'path';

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
export function tilePlaces(doc: TreeConfig | null | undefined): Map<string, TilePlace[]> {
	const out = new Map<string, TilePlace[]>();
	const put = (key: string | null, place: TilePlace) => {
		if (key === null) return;
		const list = out.get(key);
		if (list) list.push(place);
		else out.set(key, [place]);
	};
	eachTile(doc, ({ tile, dashboard, tabId, tabName, folders }) => {
		const name = typeof tile.name === 'string' && tile.name.trim() ? tile.name : (tile.link?.url ?? '');
		const at = {
			tile: name, dashboard: dashboard.name, tileId: tile.id, dashboardId: dashboard.id, dashboardPath: dashboard.path,
			tabId, tabName, folders
		};
		const key = linkKey(tile.link?.url);
		put(key, at);
		const away = linkKey(typeof tile.link?.awayUrl === 'string' ? tile.link.awayUrl : '');
		if (away !== null && away !== key) put(away, { ...at, away: true });
	});
	return out;
}

/** A row's links, each with the path note it gets when it is the one that matches ('' for none), and which link it is. */
type RowLink = { url: string; path: string; by: MatchBy };

/** The row fields rowLinks reads. */
export type RowForLinks = Pick<ShownResult, 'url'> & { paths?: ShownResult['paths'] };

/**
 * The links a row stands for (Task 164, the owner's one rule for a network scan and a file check alike):
 * "A site is already on your dashboards when a tile there has the same web address." So a row's links
 * are only its own web addresses: the Tile address as shown (`shown`: the one the user typed or picked,
 * else the row's link) and its other addresses (the other pages a path word found on its site). Never the address a proxy forwards
 * to, the address behind a name, or a page that looks like the same app: a tile cares only about the
 * address typed in its own address field.
 */
export function rowLinks(r: RowForLinks, shown?: string): RowLink[] {
	// An emptied Tile address is no address: it matches nothing (the row can't be added until it has one).
	const tileAddress = shown ?? r.url;
	const out: RowLink[] = [{ url: tileAddress, path: '', by: 'address' }];
	const paths = (r.paths ?? []).map((p) => p.url);
	if (paths.length > 0) {
		// A site with several paths (Task 142): its first path, the row's link, is one of them too, so it
		// still counts when another path (or a typed address) is the Tile address. A row with no other
		// paths whose address was changed stands only for the address it now has.
		const all = [r.url, ...paths];
		for (const p of all) {
			let path = p;
			try {
				path = new URL(p).pathname;
			} catch {
				/* nsf: allow An address that isn't a full URL is shown to the user as written. */
			}
			out.push({ url: p, path, by: 'path' });
		}
	}
	return out;
}

/** The tiles a row is already on (none: it is new). `shown` is the row's Tile address as shown (rowLinks). */
export function rowPlaces(r: RowForLinks, places: Map<string, TilePlace[]>, shown?: string): TilePlace[] {
	const seen = new Set<string>();
	const out: TilePlace[] = [];
	for (const link of rowLinks(r, shown)) {
		const key = linkKey(link.url);
		if (key === null) continue;
		for (const p of places.get(key) ?? []) {
			// One entry per tile (two tiles of one name on one dashboard are two places).
			const id = `${p.dashboardId}\u0000${p.tileId}`;
			if (!seen.has(id)) {
				seen.add(id);
				// The Tile address is "same address"; another path says which path, even when it is the
				// row's own link (the user picked another path as the Tile address).
				const path = link.by === 'path' ? link.path : '';
				out.push({ ...p, by: link.by, ...(path ? { path } : {}) });
			}
		}
	}
	return out;
}

const BY_TEXT: Record<MatchBy, string> = {
	address: 'same address',
	path: ''
};

/** How a tile matched, in plain words: "same address", "its away link", "one of the row's Other addresses (/admin)". */
export function matchText(p: TilePlace): string {
	const notes = [p.away ? 'its away link' : BY_TEXT[p.by ?? 'address'], p.path ? `one of the row's Other addresses (${p.path})` : ''].filter(Boolean);
	return notes.join(', ');
}


/**
 * The row's mark: "Already a tile" with how many, as "Already a tile (2)".
 */
export function alreadyMark(places: TilePlace[]): string {
	return `Already a tile (${formatCount(places.length)})`;
}

/**
 * Each tile a row is already on, for the shared places list (PlacesList, as Settings › HOPS helpers'
 * remote script tiles list them): its path, Dashboard › Tab › Folder… › Tile, then how it matched after a dash,
 * and the shared Locate (showOnDashboard) to the tile.
 */
export function alreadyPlaces(places: TilePlace[]): Place[] {
	return places.map((p) => {
		const path = [named(p.dashboard), named(p.tabName), ...p.folders.map((f) => named(f.name)), named(p.tile)];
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

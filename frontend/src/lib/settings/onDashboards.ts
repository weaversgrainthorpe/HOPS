/**
 * Already on your dashboards (Task 142): a found link that matches a tile's link on any dashboard is
 * listed apart, never added by default (it would be a duplicate, not a discovery). Both kinds of job
 * use it: a network scan and a check of a file.
 *
 * Links are compared normalised: the scheme and the host in lower case, the usual port dropped, a
 * final slash ignored, the path compared as written. The query and the fragment are ignored.
 */
import type { LayoutDoc } from '$lib/types/layout';
import { eachTile } from '$lib/utils/duplicates';
import type { DiscoveryResult } from '$lib/utils/api';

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

/** Where a tile is: its name, the dashboard it is on, and whether its away link is the one that matched. */
export interface TilePlace {
	tile: string;
	dashboard: string;
	away?: boolean;
	/** Set by rowPlaces: the row's other path that matched (its own link and address need no note). */
	path?: string;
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
	eachTile(doc, ({ tile, dashboard }) => {
		const name = typeof tile.name === 'string' && tile.name.trim() ? tile.name : tile.url;
		const key = linkKey(tile.url);
		put(key, { tile: name, dashboard: dashboard.name });
		const away = linkKey(typeof tile.awayUrl === 'string' ? tile.awayUrl : '');
		if (away !== null && away !== key) put(away, { tile: name, dashboard: dashboard.name, away: true });
	});
	return out;
}

/** A row's links, each with the path note it gets when it is the one that matches ('' for none). */
type RowLink = { url: string; path: string };

/**
 * The links a row stands for: its link, its own address (a network row whose link was switched to its
 * name on Your domain keeps its address there), the address its proxy forwards to (a file row: http and
 * https, as the file may not say), its link by name when that is the same app, and its other paths.
 */
export function rowLinks(r: Pick<DiscoveryResult, 'suggestedUrl' | 'rawFingerprint' | 'domainCheck'>): RowLink[] {
	const out: RowLink[] = [{ url: r.suggestedUrl, path: '' }];
	const dc = r.domainCheck;
	if (dc?.addressUrl) out.push({ url: dc.addressUrl, path: '' });
	if (dc && dc.outcome === 'same' && dc.url) out.push({ url: dc.url, path: '' });
	const behind = r.rawFingerprint?.behind;
	if (Array.isArray(behind))
		for (const b of behind)
			if (typeof b === 'string' && b) out.push({ url: `http://${b}/`, path: '' }, { url: `https://${b}/`, path: '' });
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
			out.push({ url: p, path });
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
			const id = `${p.tile}\u0000${p.dashboard}`;
			if (!seen.has(id)) {
				seen.add(id);
				out.push(link.path ? { ...p, path: link.path } : p);
			}
		}
	}
	return out;
}

/** "Jellyfin on Media", "Jellyfin on Media (its away link) and 1 more", "NAS admin on Home (at /admin)". */
export function placesText(places: TilePlace[]): string {
	if (places.length === 0) return '';
	const p = places[0];
	const notes = [p.away ? 'its away link' : '', p.path ? `at ${p.path}` : ''].filter(Boolean).join(', ');
	const first = `${p.tile} on ${p.dashboard}${notes ? ` (${notes})` : ''}`;
	return places.length === 1 ? first : `${first} and ${places.length - 1} more`;
}

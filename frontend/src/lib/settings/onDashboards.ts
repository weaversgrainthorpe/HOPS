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

/** Where a tile is: its name, and the dashboard it is on. */
export interface TilePlace {
	tile: string;
	dashboard: string;
}

/** Every tile's link key, with where each tile with that link is. */
export function tilePlaces(doc: LayoutDoc | null | undefined): Map<string, TilePlace[]> {
	const out = new Map<string, TilePlace[]>();
	eachTile(doc, ({ tile, dashboard }) => {
		const key = linkKey(tile.url);
		if (key === null) return;
		const place = { tile: typeof tile.name === 'string' && tile.name.trim() ? tile.name : tile.url, dashboard: dashboard.name };
		const list = out.get(key);
		if (list) list.push(place);
		else out.set(key, [place]);
	});
	return out;
}

/** The links a row was found at: its link, the other paths offered for it, and (a network scan) its
 *  link by name on Your domain when that is the same app. */
export function rowLinks(r: Pick<DiscoveryResult, 'suggestedUrl' | 'rawFingerprint' | 'domainCheck'>): string[] {
	const out = [r.suggestedUrl];
	const paths = r.rawFingerprint?.paths;
	if (Array.isArray(paths)) for (const p of paths) if (typeof p === 'string') out.push(p);
	if (r.domainCheck && r.domainCheck.outcome === 'same' && r.domainCheck.url) out.push(r.domainCheck.url);
	return out;
}

/** The tiles a row is already on (none: it is new). */
export function rowPlaces(r: Pick<DiscoveryResult, 'suggestedUrl' | 'rawFingerprint' | 'domainCheck'>, places: Map<string, TilePlace[]>): TilePlace[] {
	const seen = new Set<string>();
	const out: TilePlace[] = [];
	for (const link of rowLinks(r)) {
		const key = linkKey(link);
		if (key === null) continue;
		for (const p of places.get(key) ?? []) {
			const id = `${p.tile}\u0000${p.dashboard}`;
			if (!seen.has(id)) {
				seen.add(id);
				out.push(p);
			}
		}
	}
	return out;
}

/** "Jellyfin on Media", "Jellyfin on Media and 1 more". */
export function placesText(places: TilePlace[]): string {
	if (places.length === 0) return '';
	const first = `${places[0].tile} on ${places[0].dashboard}`;
	return places.length === 1 ? first : `${first} and ${places.length - 1} more`;
}
